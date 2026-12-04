//go:build windows

package windowsprotectedstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

func TestRestoreCoordinatorRejectsNilAndTypedNilDependencies(t *testing.T) {
	var nilFiles *fakeRestoreFiles
	var nilJournal *fakeRestoreJournal
	var nilCheckpoints *fakeRestoreCheckpointAuthority
	var nilApprovals *fakeRestoreApprovalAuthority
	tests := []struct {
		name   string
		assign func(*RestoreTransactionDependencies)
	}{
		{name: "nil files", assign: func(deps *RestoreTransactionDependencies) { deps.Files = nil }},
		{name: "typed nil files", assign: func(deps *RestoreTransactionDependencies) { deps.Files = nilFiles }},
		{name: "nil journal", assign: func(deps *RestoreTransactionDependencies) { deps.Journal = nil }},
		{name: "typed nil journal", assign: func(deps *RestoreTransactionDependencies) { deps.Journal = nilJournal }},
		{name: "nil checkpoint authority", assign: func(deps *RestoreTransactionDependencies) { deps.Checkpoints = nil }},
		{name: "typed nil checkpoint authority", assign: func(deps *RestoreTransactionDependencies) { deps.Checkpoints = nilCheckpoints }},
		{name: "nil approval authority", assign: func(deps *RestoreTransactionDependencies) { deps.Approvals = nil }},
		{name: "typed nil approval authority", assign: func(deps *RestoreTransactionDependencies) { deps.Approvals = nilApprovals }},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newRestoreFixture(t)
			dependencies := fixture.deps
			testCase.assign(&dependencies)
			coordinator := NewRestoreTransactionCoordinator(dependencies)

			if _, err := coordinator.Activate(context.Background(), fixture.request); !errors.Is(err, ErrRestoreAuthorityUnavailable) {
				t.Errorf("Activate(%s) error = %v, want ErrRestoreAuthorityUnavailable", testCase.name, err)
			}
			if _, err := coordinator.Recover(context.Background()); !errors.Is(err, ErrRestoreAuthorityUnavailable) {
				t.Errorf("Recover(%s) error = %v, want ErrRestoreAuthorityUnavailable", testCase.name, err)
			}
			if fixture.files.exchangeCalls != 0 || fixture.journal.writeCalls != 0 ||
				fixture.checkpoints.freshCalls != 0 || fixture.approvals.consumeCalls != 0 {
				t.Errorf("restore operations with %s performed side effects: exchange=%d journal-write=%d checkpoint=%d approval=%d, want all zero",
					testCase.name, fixture.files.exchangeCalls, fixture.journal.writeCalls, fixture.checkpoints.freshCalls, fixture.approvals.consumeCalls)
			}
		})
	}
}

func TestRestoreCoordinatorRequiresFreshCheckpointAndExactApprovalBeforeActivation(t *testing.T) {
	tests := []struct {
		name        string
		prepare     func(*restoreFixture)
		wantError   error
		wantConsume int
	}{
		{
			name: "missing independent checkpoint authority",
			prepare: func(fixture *restoreFixture) {
				fixture.deps.Checkpoints = nil
			},
			wantError: ErrRestoreAuthorityUnavailable,
		},
		{
			name: "missing owner approval authority",
			prepare: func(fixture *restoreFixture) {
				fixture.deps.Approvals = nil
			},
			wantError: ErrRestoreAuthorityUnavailable,
		},
		{
			name: "stale checkpoint",
			prepare: func(fixture *restoreFixture) {
				fixture.checkpoints.checkpoint.IssuedAt = fixture.now.Add(-10 * time.Minute)
				fixture.checkpoints.checkpoint.ExpiresAt = fixture.now.Add(-9 * time.Minute)
				fixture.refreshCheckpointDigest()
			},
			wantError: ErrRestoreCheckpointStale,
		},
		{
			name: "rollbacked checkpoint sequence",
			prepare: func(fixture *restoreFixture) {
				fixture.checkpoints.checkpoint.Sequence = fixture.files.active.DeletionSequence - 1
				fixture.files.candidate.DeletionSequence = fixture.checkpoints.checkpoint.Sequence
				fixture.refreshCheckpointDigest()
			},
			wantError: ErrRestoreCheckpointRollback,
		},
		{
			name: "candidate omits deletion checkpoint",
			prepare: func(fixture *restoreFixture) {
				fixture.files.candidate.DeletionSequence--
			},
			wantError: ErrRestoreCheckpointRollback,
		},
		{
			name: "prior vault digest changed",
			prepare: func(fixture *restoreFixture) {
				fixture.files.active.SHA256 = strings.Repeat("c", 64)
			},
			wantError: ErrRestoreDigestMismatch,
		},
		{
			name: "candidate differs from selected backup digest",
			prepare: func(fixture *restoreFixture) {
				fixture.files.candidate.SHA256 = strings.Repeat("c", 64)
			},
			wantError: ErrRestoreDigestMismatch,
		},
		{
			name: "checkpoint certifies another vault digest",
			prepare: func(fixture *restoreFixture) {
				fixture.checkpoints.checkpoint.VaultSHA256 = strings.Repeat("c", 64)
				fixture.refreshCheckpointDigest()
			},
			wantError: ErrRestoreDigestMismatch,
		},
		{
			name: "checkpoint proof invalid",
			prepare: func(fixture *restoreFixture) {
				fixture.checkpoints.verifyErr = errors.New("synthetic signature failure")
			},
			wantError: ErrRestoreCheckpointInvalid,
		},
		{
			name: "owner receipt action mismatch",
			prepare: func(fixture *restoreFixture) {
				fixture.approvals.receiptOverride = func(receipt RestoreOwnerApprovalReceipt) RestoreOwnerApprovalReceipt {
					receipt.ActionSHA256 = strings.Repeat("d", 64)
					return receipt
				}
			},
			wantError:   ErrRestoreApprovalInvalid,
			wantConsume: 1,
		},
		{
			name: "owner receipt belongs to another owner",
			prepare: func(fixture *restoreFixture) {
				fixture.approvals.receiptOverride = func(receipt RestoreOwnerApprovalReceipt) RestoreOwnerApprovalReceipt {
					receipt.OwnerID = "owner-synth-other"
					return receipt
				}
			},
			wantError:   ErrRestoreApprovalInvalid,
			wantConsume: 1,
		},
		{
			name: "checkpoint advances before activation lease",
			prepare: func(fixture *restoreFixture) {
				advanced := fixture.checkpoints.checkpoint
				advanced.CheckpointID = "checkpoint-synth-02"
				advanced.Sequence++
				advanced.IssuedAt = fixture.now.Add(-30 * time.Second)
				advanced.ExpiresAt = fixture.now.Add(4 * time.Minute)
				advanced.SHA256 = RestoreDeletionCheckpointDigest(advanced)
				fixture.checkpoints.checkpointAfterFirst = &advanced
			},
			wantError:   ErrRestoreCheckpointChanged,
			wantConsume: 1,
		},
		{
			name: "checkpoint cannot be locked through atomic exchange",
			prepare: func(fixture *restoreFixture) {
				fixture.checkpoints.leaseErr = ErrRestoreAuthorityUnavailable
			},
			wantError:   ErrRestoreAuthorityUnavailable,
			wantConsume: 1,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newRestoreFixture(t)
			testCase.prepare(fixture)
			activeBefore := fixture.files.active
			_, err := fixture.coordinator().Activate(context.Background(), fixture.request)
			if !errors.Is(err, testCase.wantError) {
				t.Fatalf("Activate(%s) error = %v, want %v", testCase.name, err, testCase.wantError)
			}
			if got := fixture.files.exchangeCalls; got != 0 {
				t.Errorf("Activate(%s) exchange calls = %d, want 0", testCase.name, got)
			}
			if got := fixture.journal.writeCalls; got != 0 {
				t.Errorf("Activate(%s) durable journal writes = %d, want 0", testCase.name, got)
			}
			if got := fixture.approvals.consumeCalls; got != testCase.wantConsume {
				t.Errorf("Activate(%s) owner approval consumes = %d, want %d", testCase.name, got, testCase.wantConsume)
			}
			if fixture.files.active != activeBefore {
				t.Errorf("Activate(%s) active vault = %+v, want unchanged preflight vault %+v", testCase.name, fixture.files.active, activeBefore)
			}
		})
	}
}

func TestRestoreCoordinatorActivationAndJournalReplayAreExactAndSingleUse(t *testing.T) {
	fixture := newRestoreFixture(t)
	result, err := fixture.coordinator().Activate(context.Background(), fixture.request)
	if err != nil {
		t.Fatalf("Activate(exact approved candidate) error = %v, want nil", err)
	}
	if result.State != restoreJournalCommitted || result.ActiveVault.SHA256 != fixture.request.BackupSHA256 ||
		result.ActiveVault.DeletionSequence != fixture.checkpoints.checkpoint.Sequence {
		t.Fatalf("Activate(exact approved candidate) result = %+v, want committed candidate with current deletion checkpoint", result)
	}
	if got := fixture.approvals.consumeCalls; got != 1 {
		t.Fatalf("Activate(exact approved candidate) approval consumes = %d, want 1", got)
	}
	if got := fixture.files.exchangeCalls; got != 1 {
		t.Fatalf("Activate(exact approved candidate) exchanges = %d, want 1", got)
	}
	assertActiveCandidate(t, fixture.files)
	wantTrace := []string{"inspect-active", "fresh-checkpoint", "verify-checkpoint", "consume-approval", "verify-approval", "checkpoint-lease", "journal-write", "atomic-exchange", "journal-write", "inspect-active"}
	if fmt.Sprint(*fixture.trace) != fmt.Sprint(wantTrace) {
		t.Errorf("Activate(exact approved candidate) trace = %v, want %v", *fixture.trace, wantTrace)
	}

	if _, err := fixture.coordinator().Activate(context.Background(), fixture.request); !errors.Is(err, ErrRestoreReplay) {
		t.Fatalf("Activate(replayed transaction) error = %v, want ErrRestoreReplay", err)
	}
	if got := fixture.approvals.consumeCalls; got != 1 {
		t.Errorf("Activate(replayed transaction) approval consumes = %d, want 1", got)
	}
	if got := fixture.files.exchangeCalls; got != 1 {
		t.Errorf("Activate(replayed transaction) exchanges = %d, want 1", got)
	}
}

func TestRestoreApprovalActionDigestBindsExactOwnerVaultBackupAndCheckpoint(t *testing.T) {
	fixture := newRestoreFixture(t)
	prior := fixture.files.active
	candidate := fixture.files.candidate
	checkpoint := fixture.checkpoints.checkpoint
	want := RestoreApprovalActionDigest(fixture.request, prior, candidate, checkpoint)
	if want == "" {
		t.Fatal("RestoreApprovalActionDigest(exact synthetic restore) = empty, want SHA-256")
	}
	tests := []struct {
		name       string
		request    RestoreActivationRequest
		prior      RestoreVaultState
		candidate  RestoreCandidateState
		checkpoint RestoreDeletionCheckpoint
	}{
		{
			name: "owner",
			request: func() RestoreActivationRequest {
				changed := fixture.request
				changed.OwnerID = "owner-synth-other"
				return changed
			}(),
			prior: prior, candidate: candidate, checkpoint: checkpoint,
		},
		{
			name:    "prior vault digest",
			request: fixture.request,
			prior: func() RestoreVaultState {
				changed := prior
				changed.SHA256 = strings.Repeat("c", 64)
				return changed
			}(),
			candidate: candidate, checkpoint: checkpoint,
		},
		{
			name:    "prior vault identity",
			request: fixture.request,
			prior: func() RestoreVaultState {
				changed := prior
				changed.VaultID = "vault-synth-other"
				return changed
			}(),
			candidate: candidate, checkpoint: checkpoint,
		},
		{
			name:    "prior backup identity",
			request: fixture.request,
			prior: func() RestoreVaultState {
				changed := prior
				changed.BackupID = strings.Repeat("4", 32)
				return changed
			}(),
			candidate: candidate, checkpoint: checkpoint,
		},
		{
			name:    "prior key envelope digest",
			request: fixture.request,
			prior: func() RestoreVaultState {
				changed := prior
				changed.KeyEnvelopeSHA256 = strings.Repeat("f", 64)
				return changed
			}(),
			candidate: candidate, checkpoint: checkpoint,
		},
		{
			name:    "prior deletion sequence",
			request: fixture.request,
			prior: func() RestoreVaultState {
				changed := prior
				changed.DeletionSequence++
				return changed
			}(),
			candidate: candidate, checkpoint: checkpoint,
		},
		{
			name:    "candidate key envelope digest",
			request: fixture.request, prior: prior,
			candidate: func() RestoreCandidateState {
				changed := candidate
				changed.KeyEnvelopeSHA256 = strings.Repeat("f", 64)
				return changed
			}(),
			checkpoint: checkpoint,
		},
		{
			name:    "candidate backup identity",
			request: fixture.request, prior: prior,
			candidate: func() RestoreCandidateState {
				changed := candidate
				changed.BackupID = strings.Repeat("4", 32)
				return changed
			}(),
			checkpoint: checkpoint,
		},
		{
			name: "backup and candidate digest",
			request: func() RestoreActivationRequest {
				changed := fixture.request
				changed.BackupSHA256 = strings.Repeat("c", 64)
				return changed
			}(),
			prior: prior,
			candidate: func() RestoreCandidateState {
				changed := candidate
				changed.SHA256 = strings.Repeat("c", 64)
				return changed
			}(),
			checkpoint: checkpoint,
		},
		{
			name:    "checkpoint sequence and digest",
			request: fixture.request,
			prior:   prior,
			candidate: func() RestoreCandidateState {
				changed := candidate
				changed.DeletionSequence++
				return changed
			}(),
			checkpoint: func() RestoreDeletionCheckpoint {
				changed := checkpoint
				changed.Sequence++
				changed.SHA256 = RestoreDeletionCheckpointDigest(changed)
				return changed
			}(),
		},
		{
			name: "retention choice",
			request: func() RestoreActivationRequest {
				changed := fixture.request
				changed.RetentionChoice = ""
				return changed
			}(),
			prior: prior, candidate: candidate, checkpoint: checkpoint,
		},
		{
			name: "retention policy digest",
			request: func() RestoreActivationRequest {
				changed := fixture.request
				changed.RetentionPolicySHA256 = strings.Repeat("e", 64)
				return changed
			}(),
			prior: prior, candidate: candidate, checkpoint: checkpoint,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			got := RestoreApprovalActionDigest(testCase.request, testCase.prior, testCase.candidate, testCase.checkpoint)
			if got == want {
				t.Errorf("RestoreApprovalActionDigest(%s) = %s, want a different digest", testCase.name, got)
			}
		})
	}
}

func TestRestoreActivationRequiresVersionedExplicitRetentionSelection(t *testing.T) {
	fixture := newRestoreFixture(t)
	if err := validateRestoreActivationRequest(fixture.request); err != nil {
		t.Fatalf("valid explicit retention request rejected: %v", err)
	}
	tests := []struct {
		name   string
		mutate func(*RestoreActivationRequest)
	}{
		{name: "missing policy", mutate: func(request *RestoreActivationRequest) { request.RetentionPolicyID = "" }},
		{name: "wrong policy version", mutate: func(request *RestoreActivationRequest) { request.RetentionPolicyVersion++ }},
		{name: "unsupported choice", mutate: func(request *RestoreActivationRequest) { request.RetentionChoice = "discard-displaced-generation" }},
		{name: "missing choice digest", mutate: func(request *RestoreActivationRequest) { request.RetentionPolicySHA256 = "" }},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			request := fixture.request
			testCase.mutate(&request)
			if err := validateRestoreActivationRequest(request); !errors.Is(err, ErrRestoreApprovalInvalid) {
				t.Fatalf("validateRestoreActivationRequest() = %v, want ErrRestoreApprovalInvalid", err)
			}
			if got := RestoreApprovalActionDigest(request, fixture.files.active, fixture.files.candidate, fixture.checkpoints.checkpoint); got != "" {
				t.Fatalf("RestoreApprovalActionDigest() = %q for invalid retention selection; want empty", got)
			}
		})
	}
}

func TestRestoreJournalV3RetainsItsOriginalActionDigestSemantics(t *testing.T) {
	fixture := newRestoreFixture(t)
	request := fixture.request
	request.RetentionPolicyID = ""
	request.RetentionPolicyVersion = 0
	request.RetentionChoice = ""
	request.RetentionPolicySHA256 = ""
	actionDigest := restoreApprovalActionDigestV3(request, fixture.files.active, fixture.files.candidate, fixture.checkpoints.checkpoint)
	journal := restoreTransactionJournal{
		Version: legacyRestoreJournalVersion, State: restoreJournalPrepared, Request: request,
		Prior: fixture.files.active, Candidate: fixture.files.candidate, Checkpoint: fixture.checkpoints.checkpoint,
		ActionSHA256: actionDigest,
		Approval: RestoreOwnerApprovalReceipt{
			ReceiptID: "receipt-synth-v3", ApprovalID: request.ApprovalID, OwnerID: request.OwnerID,
			ActionSHA256: actionDigest, UseCount: 1, ConsumedAt: fixture.now,
			Proof: "synthetic-owner-proof:" + request.OwnerID + ":" + actionDigest,
		},
	}
	encoded, err := json.Marshal(journal)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeRestoreJournal(encoded)
	if err != nil {
		t.Fatalf("decode prior version-3 transaction journal: %v", err)
	}
	if decoded.Version != legacyRestoreJournalVersion || decoded.ActionSHA256 != actionDigest {
		t.Fatalf("decoded legacy journal = version %d, action %s; want unchanged version-3 digest %s", decoded.Version, decoded.ActionSHA256, actionDigest)
	}
}

func TestRestoreDeletionCheckpointDigestBindsSourceVaultDigest(t *testing.T) {
	fixture := newRestoreFixture(t)
	checkpoint := fixture.checkpoints.checkpoint
	checkpoint.SourceVaultSHA256 = strings.Repeat("c", 64)
	checkpoint.SHA256 = RestoreDeletionCheckpointDigest(checkpoint)
	changedSource := checkpoint
	changedSource.SourceVaultSHA256 = strings.Repeat("d", 64)
	changedSource.SHA256 = RestoreDeletionCheckpointDigest(changedSource)
	if checkpoint.SHA256 == changedSource.SHA256 {
		t.Fatal("RestoreDeletionCheckpointDigest() did not bind SourceVaultSHA256")
	}
}

func TestRestoreCoordinatorRequiresExplicitRetentionPolicy(t *testing.T) {
	fixture := newRestoreFixture(t)
	fixture.deps.Retention = nil
	if _, err := fixture.coordinator().Activate(context.Background(), fixture.request); !errors.Is(err, ErrRestoreAuthorityUnavailable) {
		t.Fatalf("Activate() without a retention policy error = %v, want ErrRestoreAuthorityUnavailable", err)
	}
	if fixture.approvals.consumeCalls != 0 || fixture.files.exchangeCalls != 0 || fixture.journal.writeCalls != 0 {
		t.Fatalf("activation without retention policy consumed approval/exchanged/wrote journal %d/%d/%d times; want 0/0/0",
			fixture.approvals.consumeCalls, fixture.files.exchangeCalls, fixture.journal.writeCalls)
	}
}

func TestRestoreCoordinatorRetentionDenialDoesNotConsumeApprovalOrActivate(t *testing.T) {
	fixture := newRestoreFixture(t)
	fixture.deps.Retention = fakeRestoreRetentionPolicy{err: ErrRestoreAuthorityUnavailable}
	if _, err := fixture.coordinator().Activate(context.Background(), fixture.request); !errors.Is(err, ErrRestoreAuthorityUnavailable) {
		t.Fatalf("Activate() with unavailable retention evidence error = %v, want ErrRestoreAuthorityUnavailable", err)
	}
	if fixture.approvals.consumeCalls != 0 || fixture.checkpoints.leaseCalls != 0 ||
		fixture.files.exchangeCalls != 0 || fixture.journal.writeCalls != 0 {
		t.Fatalf("retention denial side effects = approvals %d, checkpoint leases %d, exchanges %d, journal writes %d; want 0/0/0/0",
			fixture.approvals.consumeCalls, fixture.checkpoints.leaseCalls, fixture.files.exchangeCalls, fixture.journal.writeCalls)
	}
}

func TestRestoreCoordinatorSerializesConcurrentActivationAcrossCoordinatorInstances(t *testing.T) {
	fixture := newRestoreFixture(t)
	first := fixture.coordinator()
	second := fixture.coordinator()
	results := make(chan error, 2)
	var wait sync.WaitGroup
	wait.Add(2)
	for _, coordinator := range []*RestoreTransactionCoordinator{first, second} {
		go func(coordinator *RestoreTransactionCoordinator) {
			defer wait.Done()
			_, err := coordinator.Activate(context.Background(), fixture.request)
			results <- err
		}(coordinator)
	}
	wait.Wait()
	close(results)

	completed := 0
	replayed := 0
	for err := range results {
		switch {
		case err == nil:
			completed++
		case errors.Is(err, ErrRestoreReplay):
			replayed++
		default:
			t.Errorf("concurrent Activate() error = %v, want one success and one ErrRestoreReplay", err)
		}
	}
	if completed != 1 || replayed != 1 {
		t.Errorf("concurrent Activate() outcomes = success %d, replay %d, want one each", completed, replayed)
	}
	if fixture.approvals.consumeCalls != 1 || fixture.files.exchangeCalls != 1 {
		t.Errorf("concurrent activation side effects = consumes %d, exchanges %d, want 1 and 1", fixture.approvals.consumeCalls, fixture.files.exchangeCalls)
	}
}

func TestRestoreCoordinatorRestartRecoversEveryDurableTransition(t *testing.T) {
	tests := []struct {
		name              string
		configure         func(*restoreFixture)
		wantActive        string
		wantRecoveryState string
	}{
		{
			name: "prepared journal write failed before durability",
			configure: func(fixture *restoreFixture) {
				fixture.journal.failWriteCall = 1
				fixture.journal.failWriteMode = "before"
			},
			wantActive:        "prior",
			wantRecoveryState: "no-transaction",
		},
		{
			name: "prepared journal became durable before interruption",
			configure: func(fixture *restoreFixture) {
				fixture.journal.failWriteCall = 1
				fixture.journal.failWriteMode = "after"
			},
			wantActive:        "prior",
			wantRecoveryState: "prior-retained",
		},
		{
			name: "atomic exchange stopped before changing active vault",
			configure: func(fixture *restoreFixture) {
				fixture.files.failExchangeMode = "before"
			},
			wantActive:        "prior",
			wantRecoveryState: "prior-retained",
		},
		{
			name: "atomic exchange completed before interruption",
			configure: func(fixture *restoreFixture) {
				fixture.files.failExchangeMode = "after"
			},
			wantActive:        "candidate",
			wantRecoveryState: restoreJournalCommitted,
		},
		{
			name: "commit journal write failed before durability",
			configure: func(fixture *restoreFixture) {
				fixture.journal.failWriteCall = 2
				fixture.journal.failWriteMode = "before"
			},
			wantActive:        "candidate",
			wantRecoveryState: restoreJournalCommitted,
		},
		{
			name: "commit journal became durable before interruption",
			configure: func(fixture *restoreFixture) {
				fixture.journal.failWriteCall = 2
				fixture.journal.failWriteMode = "after"
			},
			wantActive:        "candidate",
			wantRecoveryState: restoreJournalCommitted,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newRestoreFixture(t)
			testCase.configure(fixture)
			if _, err := fixture.coordinator().Activate(context.Background(), fixture.request); err == nil {
				t.Fatalf("Activate(%s) error = nil, want injected interruption", testCase.name)
			}

			// A new coordinator models a service restart while the injected durable
			// file and journal state remain intact.
			recovered, err := fixture.coordinator().Recover(context.Background())
			if err != nil {
				t.Fatalf("Recover(%s) error = %v, want nil", testCase.name, err)
			}
			if recovered.State != testCase.wantRecoveryState {
				t.Errorf("Recover(%s) state = %q, want %q", testCase.name, recovered.State, testCase.wantRecoveryState)
			}
			switch testCase.wantActive {
			case "prior":
				assertPriorStillActive(t, fixture.files)
			case "candidate":
				assertActiveCandidate(t, fixture.files)
			default:
				t.Fatalf("unknown expected active vault %q", testCase.wantActive)
			}
			if fixture.files.active.SHA256 != fixture.request.ExpectedActiveSHA256 &&
				fixture.files.active.SHA256 != fixture.request.BackupSHA256 {
				t.Errorf("Recover(%s) active digest = %s, want exact prior or approved candidate digest", testCase.name, fixture.files.active.SHA256)
			}
		})
	}
}

func TestRestoreCoordinatorAtomicExchangeRejectsCandidateChangedAfterReview(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*fakeRestoreFiles)
	}{
		{name: "candidate database digest", mutate: func(files *fakeRestoreFiles) { files.candidate.SHA256 = strings.Repeat("c", 64) }},
		{name: "candidate backup identity", mutate: func(files *fakeRestoreFiles) { files.candidate.BackupID = strings.Repeat("4", 32) }},
		{name: "prior key envelope digest", mutate: func(files *fakeRestoreFiles) { files.active.KeyEnvelopeSHA256 = strings.Repeat("e", 64) }},
		{name: "prior database digest", mutate: func(files *fakeRestoreFiles) { files.active.SHA256 = strings.Repeat("f", 64) }},
		{name: "prior backup identity", mutate: func(files *fakeRestoreFiles) { files.active.BackupID = strings.Repeat("4", 32) }},
		{name: "prior deletion sequence", mutate: func(files *fakeRestoreFiles) { files.active.DeletionSequence++ }},
		{name: "candidate key envelope digest", mutate: func(files *fakeRestoreFiles) { files.candidate.KeyEnvelopeSHA256 = strings.Repeat("f", 64) }},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newRestoreFixture(t)
			fixture.files.mutateBeforeExchange = func() { testCase.mutate(fixture.files) }
			_, err := fixture.coordinator().Activate(context.Background(), fixture.request)
			if !errors.Is(err, ErrRestoreDigestMismatch) {
				t.Fatalf("Activate(after reviewed state changed) error = %v, want ErrRestoreDigestMismatch", err)
			}
			if fixture.files.active.SHA256 == fixture.request.BackupSHA256 {
				t.Errorf("active digest after exact-state rejection = %s, want no candidate publication", fixture.files.active.SHA256)
			}
			if fixture.files.exchangeCalls != 1 || fixture.journal.writeCalls != 1 {
				t.Errorf("Activate(after reviewed state changed) exchange/journal counts = %d/%d, want one compare attempt and one prepared journal", fixture.files.exchangeCalls, fixture.journal.writeCalls)
			}
			if fixture.approvals.consumeCalls != 1 || !fixture.journal.exists {
				t.Errorf("exact-state rejection approval/journal state = consumes %d, journal exists %t; want one consumed approval and durable prepared evidence", fixture.approvals.consumeCalls, fixture.journal.exists)
			}
			writesBeforeRecovery := fixture.journal.writeCalls
			if _, recoveryErr := fixture.coordinator().Recover(context.Background()); !errors.Is(recoveryErr, ErrRestoreStateUnknown) {
				t.Errorf("Recover(after exact-state rejection) error = %v, want ErrRestoreStateUnknown", recoveryErr)
			}
			if fixture.files.exchangeCalls != 1 || fixture.journal.writeCalls != writesBeforeRecovery {
				t.Errorf("recovery after exact-state rejection changed pointer/journal: exchanges %d writes %d; want 1 and %d", fixture.files.exchangeCalls, fixture.journal.writeCalls, writesBeforeRecovery)
			}
			if _, retryErr := fixture.coordinator().Activate(context.Background(), fixture.request); !errors.Is(retryErr, ErrRestoreReplay) {
				t.Errorf("Activate(replay after exact-state rejection) error = %v, want ErrRestoreReplay", retryErr)
			}
			if fixture.approvals.consumeCalls != 1 || fixture.files.exchangeCalls != 1 {
				t.Errorf("replay consumed approval or repeated exchange: approvals %d exchanges %d; want 1 and 1", fixture.approvals.consumeCalls, fixture.files.exchangeCalls)
			}
		})
	}
}

func TestRestoreCoordinatorRecoveryBlocksCandidateWhenDeletionCheckpointAdvanced(t *testing.T) {
	fixture := newRestoreFixture(t)
	if _, err := fixture.coordinator().Activate(context.Background(), fixture.request); err != nil {
		t.Fatalf("Activate(before later deletion checkpoint) error = %v, want nil", err)
	}
	advanced := fixture.checkpoints.checkpoint
	advanced.CheckpointID = "checkpoint-synth-02"
	advanced.VaultSHA256 = strings.Repeat("c", 64)
	advanced.Sequence++
	advanced.IssuedAt = fixture.now.Add(-30 * time.Second)
	advanced.ExpiresAt = fixture.now.Add(4 * time.Minute)
	advanced.SHA256 = RestoreDeletionCheckpointDigest(advanced)
	advanced.Proof = "synthetic-checkpoint-proof:" + advanced.SHA256
	fixture.checkpoints.checkpoint = advanced
	writesBeforeRecovery := fixture.journal.writeCalls

	_, err := fixture.coordinator().Recover(context.Background())
	if !errors.Is(err, ErrRestoreCheckpointChanged) {
		t.Fatalf("Recover(after independent checkpoint advanced) error = %v, want ErrRestoreCheckpointChanged", err)
	}
	assertActiveCandidate(t, fixture.files)
	if fixture.files.exchangeCalls != 1 || fixture.journal.writeCalls != writesBeforeRecovery {
		t.Errorf("Recover(after independent checkpoint advanced) exchanges/journal writes = %d/%d, want unchanged 1/%d", fixture.files.exchangeCalls, fixture.journal.writeCalls, writesBeforeRecovery)
	}
}

func TestRestoreCoordinatorRejectsMalformedJournalAndApprovalReplay(t *testing.T) {
	for _, raw := range []string{
		`{"version":1,"version":1}`,
		`{"version":1,"unknown":true}`,
		`{} {}`,
		`{not-json`,
	} {
		t.Run(fmt.Sprintf("malformed-%d", len(raw)), func(t *testing.T) {
			fixture := newRestoreFixture(t)
			fixture.journal.raw = []byte(raw)
			fixture.journal.exists = true
			_, err := fixture.coordinator().Recover(context.Background())
			if !errors.Is(err, ErrRestoreJournalInvalid) {
				t.Fatalf("Recover(malformed journal %q) error = %v, want ErrRestoreJournalInvalid", raw, err)
			}
			assertPriorStillActive(t, fixture.files)
			if fixture.files.exchangeCalls != 0 || fixture.journal.writeCalls != 0 {
				t.Errorf("Recover(malformed journal) side effects = exchanges %d, journal writes %d, want 0 and 0", fixture.files.exchangeCalls, fixture.journal.writeCalls)
			}
		})
	}

	corruptCandidate := newRestoreFixture(t)
	if _, err := corruptCandidate.coordinator().Activate(context.Background(), corruptCandidate.request); err != nil {
		t.Fatalf("Activate(before journal corruption) error = %v, want nil", err)
	}
	corruptCandidate.journal.raw = []byte(`{"version":1,"version":1}`)
	writesBeforeRecovery := corruptCandidate.journal.writeCalls
	if _, err := corruptCandidate.coordinator().Recover(context.Background()); !errors.Is(err, ErrRestoreJournalInvalid) {
		t.Fatalf("Recover(corrupt journal with candidate active) error = %v, want ErrRestoreJournalInvalid", err)
	}
	assertActiveCandidate(t, corruptCandidate.files)
	if corruptCandidate.journal.writeCalls != writesBeforeRecovery || corruptCandidate.files.exchangeCalls != 1 {
		t.Errorf("Recover(corrupt journal with candidate active) writes/exchanges = %d/%d, want unchanged %d/1", corruptCandidate.journal.writeCalls, corruptCandidate.files.exchangeCalls, writesBeforeRecovery)
	}

	fixture := newRestoreFixture(t)
	first := fixture.coordinator()
	if _, err := first.Activate(context.Background(), fixture.request); err != nil {
		t.Fatalf("Activate(first use) error = %v, want nil", err)
	}
	fixture.files = &fakeRestoreFiles{
		active: RestoreVaultState{
			VaultID:           "vault-synth-01",
			SHA256:            fixture.request.ExpectedActiveSHA256,
			KeyEnvelopeSHA256: strings.Repeat("c", 64),
			DeletionSequence:  6,
		},
		candidate: RestoreCandidateState{
			VaultID:           "vault-synth-01",
			BackupID:          fixture.request.BackupID,
			SHA256:            fixture.request.BackupSHA256,
			KeyEnvelopeSHA256: strings.Repeat("d", 64),
			DeletionSequence:  fixture.checkpoints.checkpoint.Sequence,
		},
	}
	fixture.journal = &fakeRestoreJournal{}
	if _, err := fixture.coordinator().Activate(context.Background(), fixture.request); !errors.Is(err, ErrRestoreReplay) {
		t.Fatalf("Activate(replayed one-use owner approval) error = %v, want ErrRestoreReplay", err)
	}
	if got := fixture.approvals.consumeCalls; got != 2 {
		t.Errorf("approval authority calls after replay attempt = %d, want 2 including the rejected replay", got)
	}
	if fixture.files.exchangeCalls != 0 || fixture.journal.writeCalls != 0 {
		t.Errorf("replayed approval side effects = exchanges %d, journal writes %d, want 0 and 0", fixture.files.exchangeCalls, fixture.journal.writeCalls)
	}
}

type restoreFixture struct {
	now         time.Time
	request     RestoreActivationRequest
	trace       *[]string
	files       *fakeRestoreFiles
	journal     *fakeRestoreJournal
	checkpoints *fakeRestoreCheckpointAuthority
	approvals   *fakeRestoreApprovalAuthority
	deps        RestoreTransactionDependencies
}

func newRestoreFixture(t *testing.T) *restoreFixture {
	t.Helper()
	now := time.Date(2026, time.November, 5, 17, 0, 0, 0, time.UTC)
	request := RestoreActivationRequest{
		TransactionID:          "restore-tx-synth-01",
		VaultID:                "vault-synth-01",
		CandidateID:            "11111111111111111111111111111111",
		BackupID:               "22222222222222222222222222222222",
		BackupSHA256:           strings.Repeat("b", 64),
		ExpectedActiveSHA256:   strings.Repeat("a", 64),
		OwnerID:                "owner-synth-01",
		ApprovalID:             "approval-synth-01",
		RetentionPolicyID:      restoreRetentionPolicyID,
		RetentionPolicyVersion: restoreRetentionPolicyVersion,
		RetentionChoice:        RestoreRetentionKeepDisplaced,
		RetentionPolicySHA256:  RestoreRetentionSelectionDigest(restoreRetentionPolicyID, restoreRetentionPolicyVersion, RestoreRetentionKeepDisplaced),
	}
	checkpoint := RestoreDeletionCheckpoint{
		AuthorityID:       "checkpoint-provider-synth-01",
		CheckpointID:      "checkpoint-synth-01",
		VaultID:           request.VaultID,
		Sequence:          7,
		IssuedAt:          now.Add(-time.Minute),
		ExpiresAt:         now.Add(4 * time.Minute),
		VaultSHA256:       request.BackupSHA256,
		SourceVaultSHA256: request.ExpectedActiveSHA256,
	}
	checkpoint.SHA256 = RestoreDeletionCheckpointDigest(checkpoint)
	checkpoint.Proof = "synthetic-checkpoint-proof:" + checkpoint.SHA256
	trace := []string{}
	fixture := &restoreFixture{
		now:     now,
		request: request,
		trace:   &trace,
		files: &fakeRestoreFiles{
			active: RestoreVaultState{
				VaultID:           request.VaultID,
				SHA256:            request.ExpectedActiveSHA256,
				KeyEnvelopeSHA256: strings.Repeat("c", 64),
				DeletionSequence:  6,
			},
			candidate: RestoreCandidateState{
				VaultID:           request.VaultID,
				BackupID:          request.BackupID,
				SHA256:            request.BackupSHA256,
				KeyEnvelopeSHA256: strings.Repeat("d", 64),
				DeletionSequence:  checkpoint.Sequence,
			},
		},
		journal:     &fakeRestoreJournal{trace: &trace},
		checkpoints: &fakeRestoreCheckpointAuthority{providerID: checkpoint.AuthorityID, checkpoint: checkpoint, trace: &trace},
		approvals:   &fakeRestoreApprovalAuthority{used: make(map[string]bool), now: now, trace: &trace},
	}
	fixture.files.trace = &trace
	fixture.deps = RestoreTransactionDependencies{
		Files:       fixture.files,
		Journal:     fixture.journal,
		Checkpoints: fixture.checkpoints,
		Approvals:   fixture.approvals,
		Retention:   fakeRestoreRetentionPolicy{},
		Now:         func() time.Time { return now },
	}
	return fixture
}

func (fixture *restoreFixture) refreshCheckpointDigest() {
	fixture.checkpoints.checkpoint.SHA256 = RestoreDeletionCheckpointDigest(fixture.checkpoints.checkpoint)
	fixture.checkpoints.checkpoint.Proof = "synthetic-checkpoint-proof:" + fixture.checkpoints.checkpoint.SHA256
}

func (fixture *restoreFixture) coordinator() *RestoreTransactionCoordinator {
	fixture.deps.Files = fixture.files
	fixture.deps.Journal = fixture.journal
	return NewRestoreTransactionCoordinator(fixture.deps)
}

type fakeRestoreFiles struct {
	active               RestoreVaultState
	candidate            RestoreCandidateState
	exchangeCalls        int
	failExchangeMode     string
	mutateBeforeExchange func()
	trace                *[]string
}

func (files *fakeRestoreFiles) InspectActiveVault(context.Context) (RestoreVaultState, error) {
	recordRestoreTrace(files.trace, "inspect-active")
	return files.active, nil
}

func (files *fakeRestoreFiles) InspectCandidateVault(_ context.Context, candidateID string) (RestoreCandidateState, error) {
	if candidateID == "" {
		return RestoreCandidateState{}, ErrRestoreStateUnknown
	}
	return files.candidate, nil
}

func (files *fakeRestoreFiles) ExchangeActiveAndCandidate(_ context.Context, candidateID string, expectedPrior RestoreVaultState, expectedCandidate RestoreCandidateState) error {
	files.exchangeCalls++
	recordRestoreTrace(files.trace, "atomic-exchange")
	if files.mutateBeforeExchange != nil {
		files.mutateBeforeExchange()
		files.mutateBeforeExchange = nil
	}
	if candidateID == "" {
		return ErrRestoreStateUnknown
	}
	if files.active != expectedPrior || files.candidate != expectedCandidate {
		return ErrRestoreDigestMismatch
	}
	if files.failExchangeMode == "before" {
		files.failExchangeMode = ""
		return errors.New("synthetic interruption before atomic exchange")
	}
	prior := files.active
	files.active = RestoreVaultState{
		VaultID:           files.candidate.VaultID,
		BackupID:          files.candidate.BackupID,
		SHA256:            files.candidate.SHA256,
		KeyEnvelopeSHA256: files.candidate.KeyEnvelopeSHA256,
		DeletionSequence:  files.candidate.DeletionSequence,
	}
	files.candidate = RestoreCandidateState{
		VaultID:           prior.VaultID,
		BackupID:          prior.BackupID,
		SHA256:            prior.SHA256,
		KeyEnvelopeSHA256: prior.KeyEnvelopeSHA256,
		DeletionSequence:  prior.DeletionSequence,
	}
	if files.failExchangeMode == "after" {
		files.failExchangeMode = ""
		return errors.New("synthetic interruption after atomic exchange")
	}
	return nil
}

type fakeRestoreJournal struct {
	lock          sync.Mutex
	raw           []byte
	exists        bool
	writeCalls    int
	failWriteCall int
	failWriteMode string
	trace         *[]string
}

func (journal *fakeRestoreJournal) AcquireExclusive(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	journal.lock.Lock()
	return journal.lock.Unlock, nil
}

func (journal *fakeRestoreJournal) ReadJournal(context.Context) ([]byte, bool, error) {
	return append([]byte(nil), journal.raw...), journal.exists, nil
}

func (journal *fakeRestoreJournal) WriteAtomicAndSync(_ context.Context, encoded []byte) error {
	journal.writeCalls++
	recordRestoreTrace(journal.trace, "journal-write")
	if journal.writeCalls == journal.failWriteCall && journal.failWriteMode == "before" {
		journal.failWriteMode = ""
		return errors.New("synthetic interruption before durable journal replacement")
	}
	journal.raw = append([]byte(nil), encoded...)
	journal.exists = true
	if journal.writeCalls == journal.failWriteCall && journal.failWriteMode == "after" {
		journal.failWriteMode = ""
		return errors.New("synthetic interruption after durable journal replacement")
	}
	return nil
}

type fakeRestoreCheckpointAuthority struct {
	providerID           string
	checkpoint           RestoreDeletionCheckpoint
	checkpointAfterFirst *RestoreDeletionCheckpoint
	verifyErr            error
	leaseErr             error
	freshCalls           int
	verifyCalls          int
	leaseCalls           int
	trace                *[]string
}

func (authority *fakeRestoreCheckpointAuthority) ProviderID() string {
	return authority.providerID
}

func (authority *fakeRestoreCheckpointAuthority) FreshCheckpoint(_ context.Context, vaultID string) (RestoreDeletionCheckpoint, error) {
	authority.freshCalls++
	recordRestoreTrace(authority.trace, "fresh-checkpoint")
	if vaultID != authority.checkpoint.VaultID {
		return RestoreDeletionCheckpoint{}, ErrRestoreCheckpointInvalid
	}
	checkpoint := authority.checkpoint
	if authority.freshCalls == 1 && authority.checkpointAfterFirst != nil {
		authority.checkpoint = *authority.checkpointAfterFirst
		authority.checkpointAfterFirst = nil
	}
	return checkpoint, nil
}

func (authority *fakeRestoreCheckpointAuthority) VerifyCheckpoint(_ context.Context, checkpoint RestoreDeletionCheckpoint) error {
	authority.verifyCalls++
	recordRestoreTrace(authority.trace, "verify-checkpoint")
	if authority.verifyErr != nil {
		return authority.verifyErr
	}
	if checkpoint.Proof != "synthetic-checkpoint-proof:"+checkpoint.SHA256 || checkpoint.SHA256 != RestoreDeletionCheckpointDigest(checkpoint) {
		return ErrRestoreCheckpointInvalid
	}
	return nil
}

func (authority *fakeRestoreCheckpointAuthority) AcquireActivationLease(_ context.Context, checkpoint RestoreDeletionCheckpoint) (func(), error) {
	authority.leaseCalls++
	recordRestoreTrace(authority.trace, "checkpoint-lease")
	if authority.leaseErr != nil {
		return nil, authority.leaseErr
	}
	if checkpoint.AuthorityID != authority.checkpoint.AuthorityID || checkpoint.CheckpointID != authority.checkpoint.CheckpointID ||
		checkpoint.Sequence != authority.checkpoint.Sequence || checkpoint.SHA256 != authority.checkpoint.SHA256 {
		return nil, ErrRestoreCheckpointChanged
	}
	return func() {}, nil
}

type fakeRestoreApprovalAuthority struct {
	used            map[string]bool
	consumeCalls    int
	verifyCalls     int
	now             time.Time
	receiptOverride func(RestoreOwnerApprovalReceipt) RestoreOwnerApprovalReceipt
	trace           *[]string
}

func (*fakeRestoreApprovalAuthority) RecordVerifiedAuthorization(
	context.Context,
	string,
	authority.OwnerAction,
	authority.VerifiedOwnerAction,
) error {
	return nil
}

func (*fakeRestoreApprovalAuthority) ReadAuthorization(context.Context, string, string) (RestoreOwnerAuthorizationStatus, error) {
	return RestoreOwnerAuthorizationStatus{State: RestoreOwnerAuthorizationNotFound}, nil
}

type fakeRestoreRetentionPolicy struct {
	err error
}

func (policy fakeRestoreRetentionPolicy) ValidateRestoreRetention(_ context.Context, request RestoreActivationRequest, prior RestoreVaultState, candidate RestoreCandidateState) error {
	if err := policy.err; err != nil {
		return err
	}
	if validateRestoreRetentionSelection(request) != nil || prior.VaultID != request.VaultID || candidate.VaultID != request.VaultID ||
		prior.SHA256 != request.ExpectedActiveSHA256 || candidate.BackupID != request.BackupID || candidate.SHA256 != request.BackupSHA256 {
		return ErrRestoreApprovalInvalid
	}
	return nil
}

func (authority *fakeRestoreApprovalAuthority) ConsumeExact(_ context.Context, approvalID, ownerID, actionSHA256 string) (RestoreOwnerApprovalReceipt, error) {
	authority.consumeCalls++
	recordRestoreTrace(authority.trace, "consume-approval")
	if authority.used[approvalID] {
		return RestoreOwnerApprovalReceipt{}, ErrRestoreReplay
	}
	authority.used[approvalID] = true
	receipt := RestoreOwnerApprovalReceipt{
		ReceiptID:    "receipt-synth-01",
		ApprovalID:   approvalID,
		OwnerID:      ownerID,
		ActionSHA256: actionSHA256,
		UseCount:     1,
		ConsumedAt:   authority.now,
		Proof:        "synthetic-owner-proof:" + ownerID + ":" + actionSHA256,
	}
	if authority.receiptOverride != nil {
		receipt = authority.receiptOverride(receipt)
	}
	return receipt, nil
}

func (authority *fakeRestoreApprovalAuthority) VerifyConsumedReceipt(_ context.Context, receipt RestoreOwnerApprovalReceipt) error {
	authority.verifyCalls++
	recordRestoreTrace(authority.trace, "verify-approval")
	if !authority.used[receipt.ApprovalID] || receipt.UseCount != 1 || receipt.Proof != "synthetic-owner-proof:"+receipt.OwnerID+":"+receipt.ActionSHA256 {
		return ErrRestoreApprovalInvalid
	}
	return nil
}

func recordRestoreTrace(trace *[]string, event string) {
	if trace == nil {
		return
	}
	*trace = append(*trace, event)
}

func assertPriorStillActive(t *testing.T, files *fakeRestoreFiles) {
	t.Helper()
	if files.active.SHA256 != strings.Repeat("a", 64) || files.active.DeletionSequence != 6 {
		t.Errorf("active vault after fail-closed restore = %+v, want exact synthetic prior vault", files.active)
	}
}

func assertActiveCandidate(t *testing.T, files *fakeRestoreFiles) {
	t.Helper()
	if files.active.SHA256 != strings.Repeat("b", 64) || files.active.DeletionSequence != 7 ||
		files.candidate.SHA256 != strings.Repeat("a", 64) || files.candidate.DeletionSequence != 6 {
		t.Errorf("active/prior slots after recovery = active %+v, prior-slot %+v, want exact approved candidate and exact prior", files.active, files.candidate)
	}
}
