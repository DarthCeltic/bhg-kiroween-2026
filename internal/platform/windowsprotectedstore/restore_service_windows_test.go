//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"golang.org/x/sys/windows"
)

func TestOpenerRestoreTransactionServiceRequiresExplicitAuthorities(t *testing.T) {
	fixture := newRestoreFixture(t)
	opener := New("S-1-5-21-111111111-222222222-333333333-1001")
	var nilCheckpoints *fakeRestoreCheckpointAuthority
	var nilApprovals *fakeRestoreApprovalAuthority
	var nilRetention *fakeRestoreRetentionPolicy
	tests := []struct {
		name        string
		checkpoints IndependentDeletionCheckpointAuthority
		approvals   ExactRestoreOwnerApprovalAuthority
		retention   RestoreCandidateRetentionPolicy
	}{
		{name: "both missing"},
		{name: "checkpoint missing", approvals: fixture.approvals, retention: fixture.deps.Retention},
		{name: "approval missing", checkpoints: fixture.checkpoints, retention: fixture.deps.Retention},
		{name: "retention missing", checkpoints: fixture.checkpoints, approvals: fixture.approvals},
		{name: "typed nil checkpoint", checkpoints: nilCheckpoints, approvals: fixture.approvals, retention: fixture.deps.Retention},
		{name: "typed nil approval", checkpoints: fixture.checkpoints, approvals: nilApprovals, retention: fixture.deps.Retention},
		{name: "typed nil retention", checkpoints: fixture.checkpoints, approvals: fixture.approvals, retention: nilRetention},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			service, err := opener.NewRestoreTransactionService(context.Background(), testCase.checkpoints, testCase.approvals, testCase.retention)
			if service != nil || !errors.Is(err, ErrRestoreAuthorityUnavailable) {
				t.Fatalf("NewRestoreTransactionService() = %v, %v; want no service and ErrRestoreAuthorityUnavailable", service, err)
			}
		})
	}
}

func TestOpenerRestoreTransactionServiceRejectsNonLocalServiceBeforeProductSetup(t *testing.T) {
	processUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read process identity: %v", err)
	}
	if processUser.User.Sid.String() == "S-1-5-19" {
		t.Skip("product service construction is exercised only outside the LocalService identity")
	}
	fixture := newRestoreFixture(t)
	opener := New("S-1-5-21-111111111-222222222-333333333-1001")
	service, err := opener.NewRestoreTransactionService(context.Background(), fixture.checkpoints, fixture.approvals, fixture.deps.Retention)
	if service != nil || !errors.Is(err, ErrWrongIdentity) {
		t.Fatalf("NewRestoreTransactionService(ordinary process with synthetic authorities) = %v, %v; want no service and ErrWrongIdentity", service, err)
	}
}

func TestRestoreTransactionServiceSeedAndPrepareSyntheticCandidate(t *testing.T) {
	root := t.TempDir()
	vaultRoot := filepath.Join(root, restoreExchangeVaultName)
	for _, directory := range []string{vaultRoot, filepath.Join(vaultRoot, restoreExchangeBackupName), filepath.Join(vaultRoot, restoreExchangeQuarantine)} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	priorDatabase := []byte("synthetic current vault bytes")
	candidateDatabase := []byte("synthetic selected backup bytes")
	candidateID := strings.Repeat("3", 32)
	priorSHA := restoreExchangeTestSHA(priorDatabase)
	candidateSHA := restoreExchangeTestSHA(candidateDatabase)
	for path, contents := range map[string][]byte{
		filepath.Join(vaultRoot, restoreExchangeDatabaseName):                                                 priorDatabase,
		filepath.Join(vaultRoot, restoreExchangeKeyName):                                                      []byte("synthetic protected key envelope"),
		filepath.Join(vaultRoot, restoreExchangeQuarantine, restoreExchangeCandidatePrefix+candidateID+".db"): candidateDatabase,
	} {
		if err := os.WriteFile(path, contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	fixture := newRestoreFixture(t)
	fixture.checkpoints.checkpoint.Sequence = 6
	fixture.checkpoints.checkpoint.CheckpointID = "checkpoint-seed-synth-01"
	fixture.checkpoints.checkpoint.VaultSHA256 = priorSHA
	fixture.refreshCheckpointDigest()
	journal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	files, err := newFileRestoreExchangeOperations(root, journal, nil)
	if err != nil {
		t.Fatal(err)
	}
	dependencies := fixture.deps
	dependencies.Files = files
	dependencies.Journal = journal
	service, err := newRestoreTransactionService(&Opener{}, root, dependencies)
	if err != nil {
		t.Fatalf("newRestoreTransactionService(synthetic dependencies): %v", err)
	}
	if err := service.SeedInitialActiveFromCheckpoint(context.Background(), "vault-synth-01"); err != nil {
		t.Fatalf("SeedInitialActiveFromCheckpoint(synthetic current vault): %v", err)
	}
	activeLease, err := journal.AcquireExclusive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	active, err := files.InspectActiveVault(context.Background())
	activeLease()
	if err != nil || active.SHA256 != priorSHA || active.DeletionSequence != 6 {
		t.Fatalf("InspectActiveVault() after checkpoint-bound seed = %+v, error %v; want exact synthetic active baseline", active, err)
	}

	fixture.checkpoints.checkpoint.Sequence = 7
	fixture.checkpoints.checkpoint.CheckpointID = "checkpoint-candidate-synth-01"
	fixture.checkpoints.checkpoint.VaultSHA256 = candidateSHA
	fixture.refreshCheckpointDigest()
	preview := privatepersonal.LocalRestorePreview{
		QuarantineID: candidateID,
		Backup: privatepersonal.ManagedLocalBackup{
			ID: candidateID, CreatedAt: fixture.now.Add(-time.Hour), SizeBytes: int64(len(candidateDatabase)),
			SHA256: candidateSHA, EngineVersion: "synthetic-sqlcipher-test",
		},
		QuarantinedAt: fixture.now, State: "quarantined", DatabaseIntegrity: "verified-read-only",
		SchemaVersion: 1, StoreRevision: 1, ItemCount: 1, DeletionCheckpointStatus: "not-qualified",
		ActivationAllowed: false, SyntheticOnly: true,
	}
	prepared, err := service.registerPreviewedCandidate(context.Background(), "vault-synth-01", preview)
	if err != nil {
		t.Fatalf("registerPreviewedCandidate(synthetic exact preview): %v", err)
	}
	if prepared.ActivationAllowed || prepared.Prior.SHA256 != priorSHA || prepared.Candidate.SHA256 != candidateSHA || prepared.Checkpoint.Sequence != 7 {
		t.Fatalf("registerPreviewedCandidate() = %+v; want exact candidate and checkpoint with activation disabled", prepared)
	}
	request := fixture.request
	request.CandidateID = candidateID
	request.BackupID = candidateID
	request.BackupSHA256 = candidateSHA
	request.ExpectedActiveSHA256 = priorSHA
	review, err := service.ReviewActivation(context.Background(), request)
	if err != nil {
		t.Fatalf("ReviewActivation(synthetic exact action): %v", err)
	}
	wantAction := RestoreApprovalActionDigest(request, prepared.Prior, prepared.Candidate, prepared.Checkpoint)
	if review.ActionSHA256 != wantAction || review.ActivationAllowed {
		t.Fatalf("ReviewActivation() = %+v; want exact action digest and activation still disabled", review)
	}
	result, err := service.Activate(context.Background(), request)
	if err != nil || result.State != restoreJournalCommitted || result.ActiveVault.SHA256 != candidateSHA {
		t.Fatalf("Activate(synthetic exact approval) = %+v, error %v; want exact candidate committed", result, err)
	}

	reopenedJournal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	reopenedFiles, err := newFileRestoreExchangeOperations(root, reopenedJournal, nil)
	if err != nil {
		t.Fatal(err)
	}
	dependencies.Files = reopenedFiles
	dependencies.Journal = reopenedJournal
	reopenedService, err := newRestoreTransactionService(&Opener{}, root, dependencies)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopenedService.Recover(context.Background())
	if err != nil || recovered.State != restoreJournalCommitted || recovered.ActiveVault.SHA256 != candidateSHA {
		t.Fatalf("Recover() after synthetic service reopen = %+v, error %v; want exact candidate committed", recovered, err)
	}
}

func TestRestoreTransactionServiceDeniesMissingApprovalAndRecoversExchangeFailure(t *testing.T) {
	t.Run("missing exact approval is refused", func(t *testing.T) {
		fixture := newFileRestoreExchangeFixture(t, nil)
		service := newSyntheticRestoreTransactionService(t, fixture)
		request := fixture.restore.request
		request.ApprovalID = ""
		if _, err := service.Activate(context.Background(), request); !errors.Is(err, ErrRestoreApprovalInvalid) {
			t.Fatalf("Activate(without exact owner approval) error = %v; want ErrRestoreApprovalInvalid", err)
		}
		if fixture.restore.approvals.consumeCalls != 0 {
			t.Fatalf("approval authority consumed %d times for malformed request; want zero", fixture.restore.approvals.consumeCalls)
		}
		assertFileRestoreExchangePair(t, fixture, false)
	})

	t.Run("restart recovers injected pointer exchange failure", func(t *testing.T) {
		fixture := newFileRestoreExchangeFixture(t, func(boundary string) error {
			if boundary == "after-state-replace" {
				return errInjectedRestoreExchangeCrash
			}
			return nil
		})
		service := newSyntheticRestoreTransactionService(t, fixture)
		if _, err := service.Activate(context.Background(), fixture.restore.request); !errors.Is(err, errInjectedRestoreExchangeCrash) {
			t.Fatalf("Activate() at state-pointer interruption = %v; want simulated crash", err)
		}
		journal, err := newFileRestoreJournalOperations(fixture.root)
		if err != nil {
			t.Fatal(err)
		}
		files, err := newFileRestoreExchangeOperations(fixture.root, journal, nil)
		if err != nil {
			t.Fatal(err)
		}
		dependencies := fixture.restore.deps
		dependencies.Files = files
		dependencies.Journal = journal
		restarted, err := newRestoreTransactionService(&Opener{}, fixture.root, dependencies)
		if err != nil {
			t.Fatal(err)
		}
		result, err := restarted.Recover(context.Background())
		if err != nil || result.State != restoreJournalCommitted || result.ActiveVault.SHA256 != fixture.candidateSHA {
			t.Fatalf("Recover() after pointer exchange failure = %+v, error %v; want exact candidate committed", result, err)
		}
		assertFileRestoreExchangePair(t, fixture, true)
	})
}

func newSyntheticRestoreTransactionService(t *testing.T, fixture *fileRestoreExchangeFixture) *RestoreTransactionService {
	t.Helper()
	dependencies := fixture.restore.deps
	dependencies.Files = fixture.operations
	dependencies.Journal = fixture.journal
	service, err := newRestoreTransactionService(&Opener{}, fixture.root, dependencies)
	if err != nil {
		t.Fatalf("newRestoreTransactionService(synthetic test dependency injection): %v", err)
	}
	return service
}
