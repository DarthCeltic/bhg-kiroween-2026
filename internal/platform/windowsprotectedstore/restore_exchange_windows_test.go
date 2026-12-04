//go:build windows

package windowsprotectedstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var errInjectedRestoreExchangeCrash = errRestoreExchangeCrashSimulated

func TestFileRestoreExchangeCoordinatorActivatesExactCandidateAndRetainsPriorGeneration(t *testing.T) {
	fixture := newFileRestoreExchangeFixture(t, nil)
	coordinator := NewRestoreTransactionCoordinator(fixture.restore.deps)
	result, err := coordinator.Activate(context.Background(), fixture.restore.request)
	if err != nil {
		t.Fatalf("Activate() error = %v, want nil", err)
	}
	if result.State != restoreJournalCommitted || result.ActiveVault.SHA256 != fixture.candidateSHA {
		t.Fatalf("Activate() result = %+v, want committed exact synthetic candidate", result)
	}
	assertFileRestoreExchangePair(t, fixture, true)
	if got, err := os.ReadFile(filepath.Join(fixture.vaultRoot, restoreExchangeDatabaseName)); err != nil || string(got) != string(fixture.priorDatabase) {
		t.Errorf("fixed-path opener database = %q, error %v; want unchanged prior bytes until opener integration", got, err)
	}
}

func TestFileRestoreExchangeDiscardsOneExactUnactivatedCandidate(t *testing.T) {
	fixture := newFileRestoreExchangeFixture(t, nil)
	secondID := strings.Repeat("4", 32)
	secondBytes := []byte("synthetic unrelated quarantined candidate")
	secondPath := filepath.Join(fixture.vaultRoot, restoreExchangeQuarantine, restoreExchangeCandidatePrefix+secondID+".db")
	if err := os.WriteFile(secondPath, secondBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fixture.operations.RegisterQuarantinedCandidate(context.Background(), secondID, RestoreCandidateState{
		VaultID: "vault-synth-01", BackupID: secondID, SHA256: restoreExchangeTestSHA(secondBytes),
		KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(), DeletionSequence: 7,
	}); err != nil {
		t.Fatalf("RegisterQuarantinedCandidate(sibling) error = %v", err)
	}
	keyPath := filepath.Join(fixture.vaultRoot, restoreExchangeQuarantine, restoreExchangeCandidatePrefix+fixture.candidateID+restoreExchangeCandidateKeySuffix)
	keyBytes := []byte("synthetic LocalService DPAPI envelope")
	if err := os.WriteFile(keyPath, keyBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fixture.operations.DiscardUnactivatedCandidate(
		context.Background(), fixture.candidateID, fixture.expectedCandidateState(), fixture.candidateSHA,
		restoreExchangeTestKeyEnvelopeSHA(),
	); err != nil {
		t.Fatalf("DiscardUnactivatedCandidate() error = %v", err)
	}
	assertDiscardedCandidateAndPreservedSibling(t, fixture, secondID, secondBytes)
}

func TestFileRestoreExchangeDiscardRecoversEveryDurableDeletionBoundary(t *testing.T) {
	boundaries := []string{
		"after-candidate-discard-intent",
		"after-candidate-discard-database",
		"after-candidate-discard-key",
		"after-candidate-discard-generation-database",
		"after-candidate-discard-generation-key",
		"after-candidate-discard-generation-manifest",
		"after-candidate-discard-generation-directory",
		"after-candidate-discard-pointer",
	}
	for _, boundary := range boundaries {
		t.Run(boundary, func(t *testing.T) {
			fixture := newFileRestoreExchangeFixture(t, nil)
			secondID := strings.Repeat("5", 32)
			secondBytes := []byte("synthetic retained sibling candidate")
			secondPath := filepath.Join(fixture.vaultRoot, restoreExchangeQuarantine, restoreExchangeCandidatePrefix+secondID+".db")
			if err := os.WriteFile(secondPath, secondBytes, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := fixture.operations.RegisterQuarantinedCandidate(context.Background(), secondID, RestoreCandidateState{
				VaultID: "vault-synth-01", BackupID: secondID, SHA256: restoreExchangeTestSHA(secondBytes),
				KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(), DeletionSequence: 7,
			}); err != nil {
				t.Fatalf("RegisterQuarantinedCandidate(sibling) error = %v", err)
			}
			keyBytes := []byte("synthetic LocalService DPAPI envelope")
			keyPath := filepath.Join(fixture.vaultRoot, restoreExchangeQuarantine, restoreExchangeCandidatePrefix+fixture.candidateID+restoreExchangeCandidateKeySuffix)
			if err := os.WriteFile(keyPath, keyBytes, 0o600); err != nil {
				t.Fatal(err)
			}
			fixture.operations.fault = func(actual string) error {
				if actual == boundary {
					return errInjectedRestoreExchangeCrash
				}
				return nil
			}
			err := fixture.operations.DiscardUnactivatedCandidate(
				context.Background(), fixture.candidateID, fixture.expectedCandidateState(), fixture.candidateSHA,
				restoreExchangeTestKeyEnvelopeSHA(),
			)
			if !errors.Is(err, errInjectedRestoreExchangeCrash) {
				t.Fatalf("DiscardUnactivatedCandidate() error = %v, want injected interruption at %s", err, boundary)
			}

			restartedJournal, err := newFileRestoreJournalOperations(fixture.root)
			if err != nil {
				t.Fatal(err)
			}
			restartedOperations, err := newFileRestoreExchangeOperations(fixture.root, restartedJournal, nil)
			if err != nil {
				t.Fatal(err)
			}
			release, err := restartedOperations.acquireSetupLease(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			state, active, err := restartedOperations.loadStateLocked(context.Background())
			release()
			if err != nil {
				t.Fatalf("loadStateLocked() after restart recovery error = %v", err)
			}
			if active.DatabaseSHA256 != fixture.priorSHA || len(state.CandidateGeneration) != 1 || state.CandidateGeneration[secondID] == "" {
				t.Fatalf("recovered state active=%s candidates=%v; want original active and sibling only", active.DatabaseSHA256, state.CandidateGeneration)
			}
			fixture.operations = restartedOperations
			fixture.journal = restartedJournal
			assertDiscardedCandidateAndPreservedSibling(t, fixture, secondID, secondBytes)
		})
	}
}

func TestFileRestoreExchangeDiscardRejectsUnsafeCandidateStateAndInventory(t *testing.T) {
	t.Run("legacy unknown role", func(t *testing.T) {
		fixture := newFileRestoreExchangeFixture(t, nil)
		setFixtureCandidateRole(t, fixture, restoreCandidateRoleUnknown)
		err := fixture.operations.DiscardUnactivatedCandidate(context.Background(), fixture.candidateID, fixture.expectedCandidateState(), fixture.candidateSHA, "")
		if !errors.Is(err, ErrRestoreExchangeCandidate) {
			t.Fatalf("DiscardUnactivatedCandidate() error = %v, want ErrRestoreExchangeCandidate", err)
		}
	})
	t.Run("displaced retained role", func(t *testing.T) {
		fixture := newFileRestoreExchangeFixture(t, nil)
		setFixtureCandidateRole(t, fixture, restoreCandidateRoleDisplaced)
		err := fixture.operations.DiscardUnactivatedCandidate(context.Background(), fixture.candidateID, fixture.expectedCandidateState(), fixture.candidateSHA, "")
		if !errors.Is(err, ErrRestoreExchangeCandidate) {
			t.Fatalf("DiscardUnactivatedCandidate() error = %v, want ErrRestoreExchangeCandidate", err)
		}
	})
	t.Run("changed quarantine digest", func(t *testing.T) {
		fixture := newFileRestoreExchangeFixture(t, nil)
		if err := os.WriteFile(fixture.quarantinePath, []byte("changed synthetic quarantine"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := fixture.operations.DiscardUnactivatedCandidate(context.Background(), fixture.candidateID, fixture.expectedCandidateState(), fixture.candidateSHA, "")
		if !errors.Is(err, ErrRestoreDigestMismatch) {
			t.Fatalf("DiscardUnactivatedCandidate() error = %v, want ErrRestoreDigestMismatch", err)
		}
	})
	t.Run("unknown quarantine entry", func(t *testing.T) {
		fixture := newFileRestoreExchangeFixture(t, nil)
		unknownPath := filepath.Join(fixture.vaultRoot, restoreExchangeQuarantine, "unexpected.tmp")
		if err := os.WriteFile(unknownPath, []byte("synthetic unknown file"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := fixture.operations.DiscardUnactivatedCandidate(context.Background(), fixture.candidateID, fixture.expectedCandidateState(), fixture.candidateSHA, "")
		if err == nil {
			t.Fatal("DiscardUnactivatedCandidate() succeeded with an unknown quarantine entry")
		}
		if got, readErr := os.ReadFile(fixture.quarantinePath); readErr != nil || restoreExchangeTestSHA(got) != fixture.candidateSHA {
			t.Fatalf("candidate quarantine after rejected discard digest=%s, error %v", restoreExchangeTestSHA(got), readErr)
		}
	})
}

func TestResolveActiveVaultPathsBlocksPendingCandidateDiscardUnderSharedLease(t *testing.T) {
	fixture := newFileRestoreExchangeFixture(t, nil)
	fixture.operations.fault = func(boundary string) error {
		if boundary == "after-candidate-discard-intent" {
			return errInjectedRestoreExchangeCrash
		}
		return nil
	}
	if err := fixture.operations.DiscardUnactivatedCandidate(
		context.Background(), fixture.candidateID, fixture.expectedCandidateState(), fixture.candidateSHA, "",
	); !errors.Is(err, errInjectedRestoreExchangeCrash) {
		t.Fatalf("DiscardUnactivatedCandidate() error = %v, want interruption after durable intent", err)
	}
	fixture.operations.fault = nil
	release, err := fixture.journal.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	paths, err := resolveActiveVaultPaths(context.Background(), fixture.root, fixture.journal)
	if !errors.Is(err, ErrRestoreRecoveryRequired) || paths.databasePath != "" || paths.exchanged {
		_ = release()
		t.Fatalf("resolveActiveVaultPaths() with pending discard = %+v, error %v; want fail closed under shared lease", paths, err)
	}
	if readErr := release(); readErr != nil {
		t.Fatal(readErr)
	}
	if got, readErr := os.ReadFile(fixture.quarantinePath); readErr != nil || restoreExchangeTestSHA(got) != fixture.candidateSHA {
		t.Fatalf("read-only resolver changed quarantine candidate digest=%s error=%v", restoreExchangeTestSHA(got), readErr)
	}
	recoverRelease, err := fixture.operations.acquireSetupLease(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	state, active, err := fixture.operations.loadStateLocked(context.Background())
	recoverRelease()
	if err != nil || active.DatabaseSHA256 != fixture.priorSHA || state.CandidateGeneration[fixture.candidateID] != "" {
		t.Fatalf("exclusive restart recovery active=%+v candidates=%v error=%v; want original active and exact discard complete", active, state.CandidateGeneration, err)
	}
}

func setFixtureCandidateRole(t *testing.T, fixture *fileRestoreExchangeFixture, role string) {
	t.Helper()
	release, err := fixture.operations.acquireSetupLease(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	state, _, err := fixture.operations.loadStateLocked(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	state.CandidateRoles[fixture.candidateID] = role
	if err := fixture.operations.writeStateAtomic(context.Background(), state, true); err != nil {
		t.Fatalf("write fixture candidate role %q: %v", role, err)
	}
}

func assertDiscardedCandidateAndPreservedSibling(t *testing.T, fixture *fileRestoreExchangeFixture, siblingID string, siblingBytes []byte) {
	t.Helper()
	release, err := fixture.operations.acquireSetupLease(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	state, active, err := fixture.operations.loadStateLocked(context.Background())
	release()
	if err != nil {
		t.Fatalf("loadStateLocked() after discard = %v", err)
	}
	if _, exists := state.CandidateGeneration[fixture.candidateID]; exists || active.DatabaseSHA256 != fixture.priorSHA {
		t.Fatalf("state after discard retained target or changed active: active=%s candidates=%v", active.DatabaseSHA256, state.CandidateGeneration)
	}
	siblingGenerationID, exists := state.CandidateGeneration[siblingID]
	if !exists || state.CandidateRoles[siblingID] != restoreCandidateRoleQuarantined {
		t.Fatalf("sibling role/pointer after discard = %q/%q; want quarantined sibling", state.CandidateRoles[siblingID], siblingGenerationID)
	}
	sibling, err := fixture.operations.readGeneration(siblingGenerationID)
	if err != nil || sibling.DatabaseSHA256 != restoreExchangeTestSHA(siblingBytes) {
		t.Fatalf("sibling generation = %+v, error %v", sibling, err)
	}
	for _, path := range []string{
		fixture.quarantinePath,
		filepath.Join(fixture.vaultRoot, restoreExchangeQuarantine, restoreExchangeCandidatePrefix+fixture.candidateID+restoreExchangeCandidateKeySuffix),
		fixture.operations.generationPath(fixture.candidateGenerationID),
	} {
		if exists, statErr := restoreExchangeFileExists(path); statErr != nil || exists {
			t.Errorf("discarded target path %q exists=%t, error %v", path, exists, statErr)
		}
	}
	prior, err := os.ReadFile(filepath.Join(fixture.operations.generationPath(state.ActiveGenerationID), restoreExchangeDatabaseName))
	if err != nil || restoreExchangeTestSHA(prior) != fixture.priorSHA {
		t.Errorf("active database digest=%s, error %v; want unchanged prior %s", restoreExchangeTestSHA(prior), err, fixture.priorSHA)
	}
}

func TestFileRestoreExchangeCrashBoundariesReopenToOneExplicitGeneration(t *testing.T) {
	tests := []struct {
		name          string
		boundary      string
		wantCandidate bool
		wantRecovery  string
	}{
		{name: "pointer staging not started", boundary: "before-state-stage-create", wantRecovery: "prior-retained"},
		{name: "stage create interrupted", boundary: "after-state-stage-create", wantRecovery: "prior-retained"},
		{name: "stage write interrupted", boundary: "after-state-stage-write", wantRecovery: "prior-retained"},
		{name: "stage flush interrupted", boundary: "after-state-stage-sync", wantRecovery: "prior-retained"},
		{name: "replacement interrupted before publication", boundary: "before-state-replace", wantRecovery: "prior-retained"},
		{name: "replacement completed before interruption", boundary: "after-state-replace", wantCandidate: true, wantRecovery: restoreJournalCommitted},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFileRestoreExchangeFixture(t, nil)
			fixture.operations.fault = func(boundary string) error {
				if boundary == testCase.boundary {
					return errInjectedRestoreExchangeCrash
				}
				return nil
			}
			if _, err := NewRestoreTransactionCoordinator(fixture.restore.deps).Activate(context.Background(), fixture.restore.request); !errors.Is(err, errInjectedRestoreExchangeCrash) {
				t.Fatalf("Activate() error = %v, want injected interruption at %s", err, testCase.boundary)
			}

			// A new adapter and journal object model a process restart. Any
			// unpublished staging pointer is discarded while the prior complete
			// pointer remains authoritative
			restartedJournal, err := newFileRestoreJournalOperations(fixture.root)
			if err != nil {
				t.Fatal(err)
			}
			restartedOperations, err := newFileRestoreExchangeOperations(fixture.root, restartedJournal, nil)
			if err != nil {
				t.Fatal(err)
			}
			dependencies := fixture.restore.deps
			dependencies.Files = restartedOperations
			dependencies.Journal = restartedJournal
			recovered, err := NewRestoreTransactionCoordinator(dependencies).Recover(context.Background())
			if err != nil {
				t.Fatalf("Recover() after restart error = %v, want nil", err)
			}
			if recovered.State != testCase.wantRecovery {
				t.Errorf("Recover() state = %q, want %q", recovered.State, testCase.wantRecovery)
			}
			fixture.operations = restartedOperations
			fixture.journal = restartedJournal
			assertFileRestoreExchangePair(t, fixture, testCase.wantCandidate)
		})
	}
}

func TestFileRestoreExchangeKeepsQuarantineIDDistinctFromBackupID(t *testing.T) {
	backupID := strings.Repeat("3", 32)
	fixture := newFileRestoreExchangeFixtureWithBackupID(t, nil, backupID)
	candidate, err := inspectRestoreExchangeCandidate(t, fixture, fixture.candidateID)
	if err != nil || candidate.BackupID != backupID || candidate.BackupID == fixture.candidateID {
		t.Fatalf("InspectCandidateVault(quarantine ID distinct from backup ID) = %+v, error %v; want both identities preserved", candidate, err)
	}
	result, err := NewRestoreTransactionCoordinator(fixture.restore.deps).Activate(context.Background(), fixture.restore.request)
	if err != nil || result.State != restoreJournalCommitted || result.ActiveVault.BackupID != backupID {
		t.Fatalf("Activate(candidate ID distinct from backup ID) = %+v, error %v; want exact backup active", result, err)
	}
	assertFileRestoreExchangePair(t, fixture, true)
	lease, err := fixture.journal.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease() }()
	if _, err := resolveActiveVaultPathsForPortableExport(context.Background(), fixture.root, fixture.journal, func() *restoreTransactionJournal {
		encoded, exists, readErr := fixture.journal.ReadJournalWithSharedLease(context.Background())
		if readErr != nil || !exists {
			t.Fatalf("ReadJournalWithSharedLease() = exists %t error %v; want committed journal", exists, readErr)
		}
		journal, decodeErr := decodeRestoreJournal(encoded)
		if decodeErr != nil {
			t.Fatalf("decode committed restore journal: %v", decodeErr)
		}
		return &journal
	}()); err != nil {
		t.Fatalf("resolveActiveVaultPathsForPortableExport() with distinct identities: %v", err)
	}
}

func TestFileRestoreExchangeJournalBoundariesReopenToOneExplicitGeneration(t *testing.T) {
	tests := []struct {
		name          string
		writeCall     int
		mode          string
		wantCandidate bool
		wantRecovery  string
	}{
		{name: "prepared journal failed before durable write", writeCall: 1, mode: "before", wantRecovery: "no-transaction"},
		{name: "prepared journal durable before interruption", writeCall: 1, mode: "after", wantRecovery: "prior-retained"},
		{name: "commit journal failed before durable write", writeCall: 2, mode: "before", wantCandidate: true, wantRecovery: restoreJournalCommitted},
		{name: "commit journal durable before interruption", writeCall: 2, mode: "after", wantCandidate: true, wantRecovery: restoreJournalCommitted},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFileRestoreExchangeFixture(t, nil)
			journal := &faultingFileRestoreJournal{inner: fixture.journal, failWriteCall: testCase.writeCall, failMode: testCase.mode}
			dependencies := fixture.restore.deps
			dependencies.Journal = journal
			if _, err := NewRestoreTransactionCoordinator(dependencies).Activate(context.Background(), fixture.restore.request); !errors.Is(err, errInjectedRestoreExchangeCrash) {
				t.Fatalf("Activate() error = %v, want injected journal interruption", err)
			}

			restartedJournal, err := newFileRestoreJournalOperations(fixture.root)
			if err != nil {
				t.Fatal(err)
			}
			restartedOperations, err := newFileRestoreExchangeOperations(fixture.root, restartedJournal, nil)
			if err != nil {
				t.Fatal(err)
			}
			restartedDependencies := fixture.restore.deps
			restartedDependencies.Files = restartedOperations
			restartedDependencies.Journal = restartedJournal
			recovered, err := NewRestoreTransactionCoordinator(restartedDependencies).Recover(context.Background())
			if err != nil {
				t.Fatalf("Recover() after journal interruption error = %v, want nil", err)
			}
			if recovered.State != testCase.wantRecovery {
				t.Errorf("Recover() state = %q, want %q", recovered.State, testCase.wantRecovery)
			}
			fixture.operations = restartedOperations
			fixture.journal = restartedJournal
			assertFileRestoreExchangePair(t, fixture, testCase.wantCandidate)
		})
	}
}

func TestFileRestoreExchangeRestartBlocksCandidateWhenCheckpointExpiresBeforeRecovery(t *testing.T) {
	fixture := newFileRestoreExchangeFixture(t, nil)
	fixture.operations.fault = func(boundary string) error {
		if boundary == "after-state-replace" {
			return errInjectedRestoreExchangeCrash
		}
		return nil
	}
	if _, err := NewRestoreTransactionCoordinator(fixture.restore.deps).Activate(context.Background(), fixture.restore.request); !errors.Is(err, errInjectedRestoreExchangeCrash) {
		t.Fatalf("Activate(interrupted after pointer replacement) error = %v; want injected crash", err)
	}

	journalBefore, exists, err := readJournalForExchangeTest(t, fixture.journal)
	if err != nil || !exists {
		t.Fatalf("read prepared journal before restart = exists %t, error %v; want durable prepared record", exists, err)
	}
	restartedOperations, restartedJournal := reopenFileRestoreExchange(t, fixture.root)
	fixture.operations = restartedOperations
	fixture.journal = restartedJournal
	dependencies := fixture.restore.deps
	dependencies.Files = restartedOperations
	dependencies.Journal = restartedJournal

	// Simulate the independent authority returning an expired current checkpoint
	// after the crash. Recovery must keep the prepared journal and block the
	// candidate from normal opener resolution.
	fixture.restore.checkpoints.checkpoint.IssuedAt = fixture.restore.now.Add(-10 * time.Minute)
	fixture.restore.checkpoints.checkpoint.ExpiresAt = fixture.restore.now.Add(-time.Minute)
	fixture.restore.refreshCheckpointDigest()
	if _, err := NewRestoreTransactionCoordinator(dependencies).Recover(context.Background()); !errors.Is(err, ErrRestoreCheckpointChanged) || !errors.Is(err, ErrRestoreCheckpointStale) {
		t.Fatalf("Recover(after checkpoint expiry) error = %v; want checkpoint-changed and stale", err)
	}
	assertFileRestoreExchangePair(t, fixture, true)
	journalAfter, exists, err := readJournalForExchangeTest(t, restartedJournal)
	if err != nil || !exists || !bytes.Equal(journalAfter, journalBefore) {
		t.Fatalf("journal after expired-checkpoint refusal exists=%t error=%v unchanged=%t; want original prepared bytes", exists, err, bytes.Equal(journalAfter, journalBefore))
	}
	journal, err := decodeRestoreJournal(journalAfter)
	if err != nil || journal.State != restoreJournalPrepared {
		t.Fatalf("journal after refusal = state %q, error %v; want still prepared", journal.State, err)
	}

	releaseShared, err := restartedJournal.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatalf("acquireSharedLease() for normal resolver check: %v", err)
	}
	paths, resolveErr := resolveActiveVaultPaths(context.Background(), fixture.root, restartedJournal)
	if err := releaseShared(); err != nil {
		t.Errorf("release shared resolver lease: %v", err)
	}
	if !errors.Is(resolveErr, ErrRestoreRecoveryRequired) || paths.exchanged || paths.databasePath != "" || paths.keyPath != "" {
		t.Fatalf("normal opener resolution after stale checkpoint = paths %+v, error %v; want blocked with no selected path", paths, resolveErr)
	}
}

func readJournalForExchangeTest(t *testing.T, journal *fileRestoreJournalOperations) ([]byte, bool, error) {
	t.Helper()
	release, err := journal.AcquireExclusive(context.Background())
	if err != nil {
		return nil, false, err
	}
	defer release()
	return journal.ReadJournal(context.Background())
}

func TestFileRestoreExchangeCancellationBeforePointerPublishRetainsPrior(t *testing.T) {
	var cancel context.CancelFunc
	fixture := newFileRestoreExchangeFixture(t, nil)
	fixture.operations.fault = func(boundary string) error {
		if boundary == "after-state-stage-sync" {
			cancel()
		}
		return nil
	}
	ctx, cancelContext := context.WithCancel(context.Background())
	cancel = cancelContext
	if _, err := NewRestoreTransactionCoordinator(fixture.restore.deps).Activate(ctx, fixture.restore.request); !errors.Is(err, context.Canceled) {
		t.Fatalf("Activate(canceled before pointer publish) error = %v, want context.Canceled", err)
	}
	journal, err := newFileRestoreJournalOperations(fixture.root)
	if err != nil {
		t.Fatal(err)
	}
	operations, err := newFileRestoreExchangeOperations(fixture.root, journal, nil)
	if err != nil {
		t.Fatal(err)
	}
	dependencies := fixture.restore.deps
	dependencies.Files = operations
	dependencies.Journal = journal
	recovered, err := NewRestoreTransactionCoordinator(dependencies).Recover(context.Background())
	if err != nil || recovered.State != "prior-retained" {
		t.Fatalf("Recover() after cancellation = %+v, error %v; want prior-retained", recovered, err)
	}
	fixture.operations = operations
	fixture.journal = journal
	assertFileRestoreExchangePair(t, fixture, false)
}

func TestFileRestoreExchangeRequiresExclusiveWriterStopAndExactCandidate(t *testing.T) {
	fixture := newFileRestoreExchangeFixture(t, nil)
	if err := fixture.operations.ExchangeActiveAndCandidate(context.Background(), fixture.candidateID,
		fixture.expectedPriorState(), fixture.expectedCandidateState()); !errors.Is(err, ErrRestoreExchangeLockRequired) {
		t.Fatalf("ExchangeActiveAndCandidate() without exclusive lease error = %v, want ErrRestoreExchangeLockRequired", err)
	}
	if _, err := fixture.operations.InspectActiveVault(context.Background()); !errors.Is(err, ErrRestoreExchangeLockRequired) {
		t.Fatalf("InspectActiveVault() without exclusive lease error = %v, want ErrRestoreExchangeLockRequired", err)
	}

	releaseShared, err := fixture.journal.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewRestoreTransactionCoordinator(fixture.restore.deps).Activate(context.Background(), fixture.restore.request); !errors.Is(err, ErrRestoreJournalLocked) {
		t.Fatalf("Activate() while a service store holds a shared lease error = %v, want ErrRestoreJournalLocked", err)
	}
	if err := releaseShared(); err != nil {
		t.Fatal(err)
	}
	releaseExclusive, err := fixture.journal.AcquireExclusive(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.operations.ExchangeActiveAndCandidate(context.Background(), fixture.candidateID,
		fixture.expectedPriorState(), fixture.expectedCandidateState()); !errors.Is(err, ErrRestoreApprovalInvalid) {
		t.Fatalf("ExchangeActiveAndCandidate() without a prepared exact approval journal error = %v, want ErrRestoreApprovalInvalid", err)
	}
	releaseExclusive()

	if _, err := inspectRestoreExchangeCandidate(t, fixture, strings.Repeat("9", 32)); !errors.Is(err, ErrRestoreExchangeCandidate) {
		t.Fatalf("InspectCandidateVault(wrong ID) error = %v, want ErrRestoreExchangeCandidate", err)
	}
	assertFileRestoreExchangePair(t, fixture, false)
}

func TestFileRestoreExchangeCandidateReadbackSurvivesRestartAndRejectsTamper(t *testing.T) {
	t.Run("exact candidate metadata survives reopen", func(t *testing.T) {
		fixture := newFileRestoreExchangeFixture(t, nil)
		operations, journal := reopenFileRestoreExchange(t, fixture.root)
		release, err := journal.AcquireExclusive(context.Background())
		if err != nil {
			t.Fatalf("AcquireExclusive() after reopen: %v", err)
		}
		defer release()

		active, err := operations.InspectActiveVault(context.Background())
		if err != nil || active.VaultID != "vault-synth-01" || active.SHA256 != fixture.priorSHA || active.DeletionSequence != 6 {
			t.Fatalf("InspectActiveVault() after reopen = %+v, error %v; want exact prior active", active, err)
		}
		candidate, err := operations.InspectCandidateVault(context.Background(), fixture.candidateID)
		if err != nil || candidate != (RestoreCandidateState{
			VaultID: "vault-synth-01", BackupID: fixture.candidateID, SHA256: fixture.candidateSHA,
			KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(), DeletionSequence: 7,
		}) {
			t.Fatalf("InspectCandidateVault() after reopen = %+v, error %v; want exact registered quarantine metadata", candidate, err)
		}
	})

	tamperCases := []struct {
		name     string
		fileName string
		contents []byte
		wantErr  error
	}{
		{name: "candidate database digest changes", fileName: restoreExchangeDatabaseName, contents: []byte("tampered candidate database"), wantErr: ErrRestoreDigestMismatch},
		{name: "candidate key envelope changes", fileName: restoreExchangeKeyName, contents: []byte("tampered candidate key envelope"), wantErr: ErrRestoreExchangeStateInvalid},
		{name: "candidate manifest changes", fileName: restoreExchangeManifestName, contents: []byte(`{"id":"changed"}`), wantErr: ErrRestoreExchangeStateInvalid},
	}
	for _, testCase := range tamperCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFileRestoreExchangeFixture(t, nil)
			stateLease, err := fixture.journal.AcquireExclusive(context.Background())
			if err != nil {
				t.Fatalf("AcquireExclusive() to capture generation paths: %v", err)
			}
			state, _, err := fixture.operations.loadStateLocked(context.Background())
			stateLease()
			if err != nil {
				t.Fatalf("loadStateLocked() before tamper = %+v, error %v", state, err)
			}
			activeDatabasePath := filepath.Join(fixture.operations.generationPath(state.ActiveGenerationID), restoreExchangeDatabaseName)
			candidateGenerationID := state.CandidateGeneration[fixture.candidateID]
			candidateFilePath := filepath.Join(fixture.operations.generationPath(candidateGenerationID), testCase.fileName)
			if err := os.WriteFile(candidateFilePath, testCase.contents, 0o600); err != nil {
				t.Fatalf("tamper quarantined candidate: %v", err)
			}

			operations, journal := reopenFileRestoreExchange(t, fixture.root)
			release, err := journal.AcquireExclusive(context.Background())
			if err != nil {
				t.Fatalf("AcquireExclusive() after tamper: %v", err)
			}
			_, err = operations.InspectCandidateVault(context.Background(), fixture.candidateID)
			release()
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("InspectCandidateVault() after %s = %v; want %v", testCase.name, err, testCase.wantErr)
			}
			if got, readErr := os.ReadFile(activeDatabasePath); readErr != nil || !bytes.Equal(got, fixture.priorDatabase) {
				t.Errorf("retained prior active generation after candidate tamper = %q, error %v; want intact prior bytes", got, readErr)
			}
			if got, readErr := os.ReadFile(filepath.Join(fixture.vaultRoot, restoreExchangeDatabaseName)); readErr != nil || !bytes.Equal(got, fixture.priorDatabase) {
				t.Errorf("fixed active store after candidate tamper = %q, error %v; want unchanged prior bytes", got, readErr)
			}
		})
	}
}

func TestResolveActiveVaultPathsUsesLegacyStoreOnlyBeforeExchangeInitialization(t *testing.T) {
	root := t.TempDir()
	journal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatalf("newFileRestoreJournalOperations() = %v", err)
	}
	if _, err := resolveActiveVaultPaths(context.Background(), root, journal); !errors.Is(err, ErrRestoreJournalLockRequired) {
		t.Fatalf("resolveActiveVaultPaths() without shared store lease = %v; want ErrRestoreJournalLockRequired", err)
	}
	release, err := journal.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatalf("acquireSharedLease() = %v", err)
	}
	defer release()

	paths, err := resolveActiveVaultPaths(context.Background(), root, journal)
	if err != nil {
		t.Fatalf("resolveActiveVaultPaths() = %v", err)
	}
	if paths.exchanged || paths.vaultRoot != filepath.Join(root, restoreExchangeVaultName) ||
		paths.databasePath != filepath.Join(root, restoreExchangeVaultName, restoreExchangeDatabaseName) ||
		paths.keyPath != filepath.Join(root, restoreExchangeVaultName, restoreExchangeKeyName) {
		t.Fatalf("resolveActiveVaultPaths() = %+v; want legacy fixed-vault paths before exchange initialization", paths)
	}
}

func TestResolveActiveVaultPathsReadsExactPublishedGeneration(t *testing.T) {
	fixture := newFileRestoreExchangeFixture(t, nil)
	release, err := fixture.journal.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatalf("acquireSharedLease() = %v", err)
	}
	defer release()

	paths, err := resolveActiveVaultPaths(context.Background(), fixture.root, fixture.journal)
	if err != nil {
		t.Fatalf("resolveActiveVaultPaths() = %v", err)
	}
	if !paths.exchanged || paths.vaultRoot != fixture.vaultRoot ||
		filepath.Base(filepath.Dir(paths.databasePath)) != filepath.Base(filepath.Dir(paths.keyPath)) {
		t.Fatalf("resolveActiveVaultPaths() = %+v; want the active immutable generation", paths)
	}
	if got, err := os.ReadFile(paths.databasePath); err != nil || !bytes.Equal(got, fixture.priorDatabase) {
		t.Fatalf("active database = %q, error %v; want exact prior synthetic generation", got, err)
	}
	if got, err := os.ReadFile(paths.keyPath); err != nil || string(got) != "synthetic LocalService DPAPI envelope" {
		t.Fatalf("active wrapped key = %q, error %v; want exact prior envelope", got, err)
	}
}

func TestResolveActiveVaultPathsFailsClosedOnStagedPointerAndPreparedRestore(t *testing.T) {
	t.Run("staged pointer", func(t *testing.T) {
		fixture := newFileRestoreExchangeFixture(t, nil)
		if err := os.WriteFile(fixture.operations.stagePath, []byte(`{"active_generation_id":"staged"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		release, err := fixture.journal.acquireSharedLease(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		if _, err := resolveActiveVaultPaths(context.Background(), fixture.root, fixture.journal); !errors.Is(err, ErrRestoreExchangeStateInvalid) {
			t.Fatalf("resolveActiveVaultPaths() with staged pointer = %v; want ErrRestoreExchangeStateInvalid", err)
		}
	})

	t.Run("prepared journal after pointer publication", func(t *testing.T) {
		fixture := newFileRestoreExchangeFixture(t, nil)
		fixture.operations.fault = func(boundary string) error {
			if boundary == "after-state-replace" {
				return errInjectedRestoreExchangeCrash
			}
			return nil
		}
		if _, err := NewRestoreTransactionCoordinator(fixture.restore.deps).Activate(context.Background(), fixture.restore.request); !errors.Is(err, errInjectedRestoreExchangeCrash) {
			t.Fatalf("Activate() = %v; want interruption after pointer publication", err)
		}
		release, err := fixture.journal.acquireSharedLease(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		if _, err := resolveActiveVaultPaths(context.Background(), fixture.root, fixture.journal); !errors.Is(err, ErrRestoreRecoveryRequired) {
			t.Fatalf("resolveActiveVaultPaths() with prepared journal = %v; want ErrRestoreRecoveryRequired", err)
		}
	})
}

func TestResolveActiveVaultPathsRequiresRestoreRecoveryAfterCommittedExchange(t *testing.T) {
	fixture := newFileRestoreExchangeFixture(t, nil)
	if _, err := NewRestoreTransactionCoordinator(fixture.restore.deps).Activate(context.Background(), fixture.restore.request); err != nil {
		t.Fatalf("Activate() = %v; want committed synthetic restore", err)
	}
	release, err := fixture.journal.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatalf("acquireSharedLease() = %v", err)
	}
	if _, err := resolveActiveVaultPaths(context.Background(), fixture.root, fixture.journal); !errors.Is(err, ErrRestoreRecoveryRequired) {
		t.Fatalf("resolveActiveVaultPaths() with committed journal = %v; want ErrRestoreRecoveryRequired until startup authorities revalidate it", err)
	}
	if err := release(); err != nil {
		t.Fatalf("release shared lease = %v", err)
	}

	if err := os.Remove(fixture.journal.journalPath); err != nil {
		t.Fatalf("remove committed journal to simulate lost recovery receipt: %v", err)
	}
	release, err = fixture.journal.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatalf("acquireSharedLease() after simulated journal loss = %v", err)
	}
	defer release()
	if _, err := resolveActiveVaultPaths(context.Background(), fixture.root, fixture.journal); !errors.Is(err, ErrRestoreRecoveryRequired) {
		t.Fatalf("resolveActiveVaultPaths() with missing committed receipt = %v; want ErrRestoreRecoveryRequired", err)
	}
}

func reopenFileRestoreExchange(t *testing.T, root string) (*FileRestoreExchangeOperations, *fileRestoreJournalOperations) {
	t.Helper()
	journal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatalf("newFileRestoreJournalOperations() after reopen: %v", err)
	}
	operations, err := newFileRestoreExchangeOperations(root, journal, nil)
	if err != nil {
		t.Fatalf("newFileRestoreExchangeOperations() after reopen: %v", err)
	}
	return operations, journal
}

func TestFileRestoreExchangeRegistrationRejectsChangedQuarantineContent(t *testing.T) {
	fixture := newFileRestoreExchangeFixtureUnregistered(t)
	changed := []byte("changed candidate bytes after preview")
	if err := os.WriteFile(fixture.quarantinePath, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	err := fixture.operations.RegisterQuarantinedCandidate(context.Background(), fixture.candidateID, RestoreCandidateState{
		VaultID: fixture.restore.request.VaultID, BackupID: fixture.candidateID, SHA256: fixture.candidateSHA,
		KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(), DeletionSequence: 7,
	})
	if !errors.Is(err, ErrRestoreDigestMismatch) {
		t.Fatalf("RegisterQuarantinedCandidate(changed bytes) error = %v, want ErrRestoreDigestMismatch", err)
	}
	if _, err := inspectRestoreExchangeCandidate(t, fixture, fixture.candidateID); !errors.Is(err, ErrRestoreExchangeCandidate) {
		t.Fatalf("InspectCandidateVault(after mismatch) error = %v, want ErrRestoreExchangeCandidate", err)
	}
}

func TestFileRestoreExchangeCleansInterruptedGenerationArtifactsOnRestart(t *testing.T) {
	tests := []struct {
		name         string
		boundary     string
		wantStageDir bool
	}{
		{name: "partial generation copy", boundary: "after-generation-database-copy", wantStageDir: true},
		{name: "generation published before pointer update", boundary: "after-generation-directory-publish"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFileRestoreExchangeFixtureUnregistered(t)
			fixture.operations.fault = func(boundary string) error {
				if boundary == testCase.boundary {
					return errInjectedRestoreExchangeCrash
				}
				return nil
			}
			registerErr := fixture.operations.RegisterQuarantinedCandidate(context.Background(), fixture.candidateID, RestoreCandidateState{
				VaultID: fixture.restore.request.VaultID, BackupID: fixture.candidateID,
				SHA256: fixture.candidateSHA, KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(), DeletionSequence: 7,
			})
			if !errors.Is(registerErr, errInjectedRestoreExchangeCrash) {
				t.Fatalf("RegisterQuarantinedCandidate() error = %v, want injected interruption at %s", registerErr, testCase.boundary)
			}
			artifacts, err := os.ReadDir(fixture.operations.generationsDir)
			if err != nil || len(artifacts) != 2 {
				t.Fatalf("generation inventory at simulated crash has %d entries, error %v; want active plus one interrupted artifact", len(artifacts), err)
			}
			interrupted := artifacts[0].Name()
			if artifacts[1].Name() < interrupted {
				interrupted = artifacts[1].Name()
			}
			if testCase.wantStageDir && !strings.HasPrefix(interrupted, ".generation-stage-") {
				t.Fatalf("interrupted artifact name = %q, want staged generation", interrupted)
			}
			if !testCase.wantStageDir && !strings.HasPrefix(interrupted, "generation-") {
				t.Fatalf("interrupted artifact name = %q, want published unreferenced generation", interrupted)
			}

			restartedJournal, err := newFileRestoreJournalOperations(fixture.root)
			if err != nil {
				t.Fatal(err)
			}
			restartedOperations, err := newFileRestoreExchangeOperations(fixture.root, restartedJournal, nil)
			if err != nil {
				t.Fatal(err)
			}
			dependencies := fixture.restore.deps
			dependencies.Files = restartedOperations
			dependencies.Journal = restartedJournal
			recovered, err := NewRestoreTransactionCoordinator(dependencies).Recover(context.Background())
			if err != nil || recovered.State != "no-transaction" || recovered.ActiveVault.SHA256 != fixture.priorSHA {
				t.Fatalf("Recover() after orphan cleanup = %+v, error %v; want prior active with no transaction", recovered, err)
			}
			fixture.operations = restartedOperations
			fixture.journal = restartedJournal
			assertOnlyInitialRestoreGeneration(t, fixture)

			if err := restartedOperations.RegisterQuarantinedCandidate(context.Background(), fixture.candidateID, RestoreCandidateState{
				VaultID: fixture.restore.request.VaultID, BackupID: fixture.candidateID,
				SHA256: fixture.candidateSHA, KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(), DeletionSequence: 7,
			}); err != nil {
				t.Fatalf("RegisterQuarantinedCandidate() after cleanup error = %v, want successful retry", err)
			}
			candidate, err := inspectRestoreExchangeCandidate(t, fixture, fixture.candidateID)
			if err != nil || candidate.SHA256 != fixture.candidateSHA {
				t.Fatalf("InspectCandidateVault() after retry = %+v, error %v; want exact captured candidate", candidate, err)
			}
		})
	}
}

func TestFileRestoreExchangeInterruptedInitialSeedReopensToExactLegacyOrFailsClosed(t *testing.T) {
	tests := []struct {
		name          string
		boundary      string
		wantPublished bool
	}{
		{name: "generation stage create", boundary: "after-generation-stage-create"},
		{name: "generation database copy", boundary: "after-generation-database-copy"},
		{name: "generation key copy", boundary: "after-generation-key-copy"},
		{name: "generation manifest flush", boundary: "after-generation-manifest-flush"},
		{name: "generation directory publish", boundary: "after-generation-directory-publish"},
		{name: "before state stage create", boundary: "before-state-stage-create"},
		{name: "state stage create", boundary: "after-state-stage-create"},
		{name: "state stage write", boundary: "after-state-stage-write"},
		{name: "state stage sync", boundary: "after-state-stage-sync"},
		{name: "before state replace", boundary: "before-state-replace"},
		{name: "after state replace", boundary: "after-state-replace", wantPublished: true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			root := t.TempDir()
			vaultRoot := filepath.Join(root, restoreExchangeVaultName)
			for _, directory := range []string{
				vaultRoot,
				filepath.Join(vaultRoot, restoreExchangeBackupName),
				filepath.Join(vaultRoot, restoreExchangeQuarantine),
			} {
				if err := os.Mkdir(directory, 0o700); err != nil {
					t.Fatalf("create synthetic legacy vault directory %q: %v", directory, err)
				}
			}
			priorDatabase := []byte("synthetic prior legacy SQLCipher database")
			priorKey := []byte("synthetic prior LocalService DPAPI envelope")
			for path, contents := range map[string][]byte{
				filepath.Join(vaultRoot, restoreExchangeDatabaseName): priorDatabase,
				filepath.Join(vaultRoot, restoreExchangeKeyName):      priorKey,
			} {
				if err := os.WriteFile(path, contents, 0o600); err != nil {
					t.Fatalf("write synthetic legacy vault file %q: %v", path, err)
				}
			}
			metadata := RestoreVaultState{
				VaultID: "vault-synth-initial", SHA256: restoreExchangeTestSHA(priorDatabase),
				KeyEnvelopeSHA256: restoreExchangeTestSHA(priorKey), DeletionSequence: 3,
			}
			journal, err := newFileRestoreJournalOperations(root)
			if err != nil {
				t.Fatalf("newFileRestoreJournalOperations() = %v", err)
			}
			var faultSeen bool
			operations, err := newFileRestoreExchangeOperations(root, journal, func(boundary string) error {
				if boundary == testCase.boundary {
					faultSeen = true
					return errInjectedRestoreExchangeCrash
				}
				return nil
			})
			if err != nil {
				t.Fatalf("newFileRestoreExchangeOperations() = %v", err)
			}
			if err := operations.SeedInitialActive(context.Background(), metadata); !errors.Is(err, errInjectedRestoreExchangeCrash) {
				t.Fatalf("SeedInitialActive() at %s error = %v, want injected interruption", testCase.boundary, err)
			}
			if !faultSeen {
				t.Fatalf("SeedInitialActive() did not reach injected boundary %s", testCase.boundary)
			}

			restartedOperations, restartedJournal := reopenFileRestoreExchange(t, root)
			release, err := restartedJournal.acquireSharedLease(context.Background())
			if err != nil {
				t.Fatalf("acquire shared lease after initial-seed interruption: %v", err)
			}
			paths, resolveErr := resolveActiveVaultPaths(context.Background(), root, restartedJournal)
			if testCase.wantPublished {
				if resolveErr != nil || !paths.exchanged {
					_ = release()
					t.Fatalf("resolveActiveVaultPaths() after durable initial pointer = %+v, error %v; want one published generation", paths, resolveErr)
				}
				if got, readErr := os.ReadFile(paths.databasePath); readErr != nil || !bytes.Equal(got, priorDatabase) {
					_ = release()
					t.Fatalf("published initial generation database = %q, error %v; want exact legacy bytes", got, readErr)
				}
				if err := release(); err != nil {
					t.Fatalf("release shared lease after published-pointer recovery: %v", err)
				}
				if err := restartedOperations.SeedInitialActive(context.Background(), metadata); !errors.Is(err, ErrRestoreReplay) {
					t.Fatalf("SeedInitialActive() after durable pointer = %v, want ErrRestoreReplay", err)
				}
				assertOneInitialGeneration(t, restartedOperations, restartedJournal, priorDatabase, priorKey)
				return
			}
			if !errors.Is(resolveErr, ErrRestoreExchangeStateInvalid) || paths.exchanged || paths.databasePath != "" || paths.keyPath != "" {
				_ = release()
				t.Fatalf("resolveActiveVaultPaths() after unpublished initial seed = %+v, error %v; want fail-closed with no selected path", paths, resolveErr)
			}
			if err := release(); err != nil {
				t.Fatalf("release shared lease after fail-closed initial-seed read: %v", err)
			}
			if got, readErr := os.ReadFile(filepath.Join(vaultRoot, restoreExchangeDatabaseName)); readErr != nil || !bytes.Equal(got, priorDatabase) {
				t.Fatalf("legacy database after interrupted seed = %q, error %v; want unchanged bytes", got, readErr)
			}
			if got, readErr := os.ReadFile(filepath.Join(vaultRoot, restoreExchangeKeyName)); readErr != nil || !bytes.Equal(got, priorKey) {
				t.Fatalf("legacy key envelope after interrupted seed = %q, error %v; want unchanged bytes", got, readErr)
			}

			if err := restartedOperations.SeedInitialActive(context.Background(), metadata); err != nil {
				t.Fatalf("SeedInitialActive() retry from unchanged legacy vault = %v, want nil", err)
			}
			assertOneInitialGeneration(t, restartedOperations, restartedJournal, priorDatabase, priorKey)
		})
	}
}

func assertOneInitialGeneration(t *testing.T, operations *FileRestoreExchangeOperations, journal *fileRestoreJournalOperations, database, key []byte) {
	t.Helper()
	release, err := journal.acquireSharedLease(context.Background())
	if err != nil {
		t.Fatalf("acquire shared lease to inspect recovered initial generation: %v", err)
	}
	paths, err := resolveActiveVaultPaths(context.Background(), operations.root, journal)
	if err != nil || !paths.exchanged {
		_ = release()
		t.Fatalf("resolveActiveVaultPaths() after initial-seed recovery = %+v, error %v; want one immutable generation", paths, err)
	}
	activeDatabase, databaseErr := os.ReadFile(paths.databasePath)
	activeKey, keyErr := os.ReadFile(paths.keyPath)
	if err := release(); err != nil {
		t.Fatalf("release shared lease after initial-seed recovery: %v", err)
	}
	if databaseErr != nil || !bytes.Equal(activeDatabase, database) {
		t.Errorf("recovered initial generation database = %q, error %v; want exact legacy bytes", activeDatabase, databaseErr)
	}
	if keyErr != nil || !bytes.Equal(activeKey, key) {
		t.Errorf("recovered initial generation key = %q, error %v; want exact legacy envelope", activeKey, keyErr)
	}
	entries, err := os.ReadDir(operations.generationsDir)
	if err != nil || len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "generation-") {
		t.Errorf("generation inventory after initial-seed recovery = %v, error %v; want exactly one complete active generation", entries, err)
	}
	if info, err := os.Lstat(operations.stagePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("staged state pointer after initial-seed recovery info = %v, error %v; want absent", info, err)
	}
}

func TestFileRestoreExchangeUsesTheCapturedExactCandidateAfterSourceChanges(t *testing.T) {
	fixture := newFileRestoreExchangeFixture(t, nil)
	if err := os.WriteFile(fixture.quarantinePath, []byte("later quarantine source mutation"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := NewRestoreTransactionCoordinator(fixture.restore.deps).Activate(context.Background(), fixture.restore.request)
	if err != nil {
		t.Fatalf("Activate(captured exact candidate) error = %v, want nil", err)
	}
	if result.ActiveVault.SHA256 != fixture.candidateSHA {
		t.Errorf("active candidate digest = %s, want captured digest %s", result.ActiveVault.SHA256, fixture.candidateSHA)
	}
	assertFileRestoreExchangePair(t, fixture, true)
}

type fileRestoreExchangeFixture struct {
	root                  string
	vaultRoot             string
	quarantinePath        string
	candidateGenerationID string
	journal               *fileRestoreJournalOperations
	operations            *FileRestoreExchangeOperations
	restore               *restoreFixture
	candidateID           string
	backupID              string
	priorDatabase         []byte
	candidateDatabase     []byte
	priorSHA              string
	candidateSHA          string
}

func newFileRestoreExchangeFixture(t *testing.T, fault restoreExchangeFaultHook) *fileRestoreExchangeFixture {
	return newFileRestoreExchangeFixtureWithBackupID(t, fault, strings.Repeat("2", 32))
}

func newFileRestoreExchangeFixtureWithBackupID(t *testing.T, fault restoreExchangeFaultHook, backupID string) *fileRestoreExchangeFixture {
	t.Helper()
	fixture := newFileRestoreExchangeFixtureUnregistered(t)
	if !restoreBackupIDPattern.MatchString(backupID) {
		t.Fatalf("newFileRestoreExchangeFixtureWithBackupID(%q): invalid backup ID", backupID)
	}
	fixture.restore.request.BackupID = backupID
	fixture.backupID = backupID
	if err := fixture.operations.RegisterQuarantinedCandidate(context.Background(), fixture.candidateID, RestoreCandidateState{
		VaultID: fixture.restore.request.VaultID, BackupID: fixture.backupID, SHA256: fixture.candidateSHA,
		KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(), DeletionSequence: 7,
	}); err != nil {
		t.Fatalf("RegisterQuarantinedCandidate() error = %v", err)
	}
	release, err := fixture.operations.acquireSetupLease(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	state, _, err := fixture.operations.loadStateLocked(context.Background())
	release()
	if err != nil {
		t.Fatalf("loadStateLocked() after candidate registration: %v", err)
	}
	fixture.candidateGenerationID = state.CandidateGeneration[fixture.candidateID]
	fixture.operations.fault = fault
	return fixture
}

func (fixture *fileRestoreExchangeFixture) expectedPriorState() RestoreVaultState {
	return RestoreVaultState{
		VaultID: fixture.restore.request.VaultID, SHA256: fixture.priorSHA,
		KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(), DeletionSequence: 6,
	}
}

func (fixture *fileRestoreExchangeFixture) expectedCandidateState() RestoreCandidateState {
	return RestoreCandidateState{
		VaultID: fixture.restore.request.VaultID, BackupID: fixture.backupID,
		SHA256: fixture.candidateSHA, KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(), DeletionSequence: 7,
	}
}

func newFileRestoreExchangeFixtureUnregistered(t *testing.T) *fileRestoreExchangeFixture {
	t.Helper()
	root := t.TempDir()
	vaultRoot := filepath.Join(root, restoreExchangeVaultName)
	quarantineRoot := filepath.Join(vaultRoot, restoreExchangeQuarantine)
	for _, directory := range []string{vaultRoot, filepath.Join(vaultRoot, restoreExchangeBackupName), quarantineRoot} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	priorDatabase := []byte("synthetic prior encrypted database")
	candidateDatabase := []byte("synthetic selected quarantine snapshot")
	keyEnvelope := []byte("synthetic LocalService DPAPI envelope")
	candidateID := strings.Repeat("2", 32)
	quarantinePath := filepath.Join(quarantineRoot, restoreExchangeCandidatePrefix+candidateID+".db")
	for path, contents := range map[string][]byte{
		filepath.Join(vaultRoot, restoreExchangeDatabaseName): priorDatabase,
		filepath.Join(vaultRoot, restoreExchangeKeyName):      keyEnvelope,
		quarantinePath: candidateDatabase,
	} {
		if err := os.WriteFile(path, contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	priorSHA := restoreExchangeTestSHA(priorDatabase)
	candidateSHA := restoreExchangeTestSHA(candidateDatabase)
	journal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	operations, err := newFileRestoreExchangeOperations(root, journal, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := operations.SeedInitialActive(context.Background(), RestoreVaultState{
		VaultID: "vault-synth-01", SHA256: priorSHA, KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(), DeletionSequence: 6,
	}); err != nil {
		t.Fatalf("SeedInitialActive() error = %v", err)
	}
	restore := newRestoreFixture(t)
	restore.request.CandidateID = candidateID
	restore.request.BackupID = candidateID
	restore.request.ExpectedActiveSHA256 = priorSHA
	restore.request.BackupSHA256 = candidateSHA
	restore.checkpoints.checkpoint.VaultSHA256 = candidateSHA
	restore.refreshCheckpointDigest()
	restore.deps.Files = operations
	restore.deps.Journal = journal
	return &fileRestoreExchangeFixture{
		root:              root,
		vaultRoot:         vaultRoot,
		quarantinePath:    quarantinePath,
		journal:           journal,
		operations:        operations,
		restore:           restore,
		candidateID:       candidateID,
		backupID:          candidateID,
		priorDatabase:     priorDatabase,
		candidateDatabase: candidateDatabase,
		priorSHA:          priorSHA,
		candidateSHA:      candidateSHA,
	}
}

func restoreExchangeTestSHA(contents []byte) string {
	digest := sha256.Sum256(contents)
	return hex.EncodeToString(digest[:])
}

func restoreExchangeTestKeyEnvelopeSHA() string {
	return restoreExchangeTestSHA([]byte("synthetic LocalService DPAPI envelope"))
}

func inspectRestoreExchangeCandidate(t *testing.T, fixture *fileRestoreExchangeFixture, candidateID string) (RestoreCandidateState, error) {
	t.Helper()
	release, err := fixture.journal.AcquireExclusive(context.Background())
	if err != nil {
		return RestoreCandidateState{}, err
	}
	defer release()
	return fixture.operations.InspectCandidateVault(context.Background(), candidateID)
}

type faultingFileRestoreJournal struct {
	inner         *fileRestoreJournalOperations
	failWriteCall int
	failMode      string
	writeCalls    int
}

func (journal *faultingFileRestoreJournal) AcquireExclusive(ctx context.Context) (func(), error) {
	return journal.inner.AcquireExclusive(ctx)
}

func (journal *faultingFileRestoreJournal) ReadJournal(ctx context.Context) ([]byte, bool, error) {
	return journal.inner.ReadJournal(ctx)
}

func (journal *faultingFileRestoreJournal) WriteAtomicAndSync(ctx context.Context, contents []byte) error {
	journal.writeCalls++
	if journal.writeCalls == journal.failWriteCall && journal.failMode == "before" {
		return errInjectedRestoreExchangeCrash
	}
	if err := journal.inner.WriteAtomicAndSync(ctx, contents); err != nil {
		return err
	}
	if journal.writeCalls == journal.failWriteCall && journal.failMode == "after" {
		return errInjectedRestoreExchangeCrash
	}
	return nil
}

func assertFileRestoreExchangePair(t *testing.T, fixture *fileRestoreExchangeFixture, candidateActive bool) {
	t.Helper()
	release, err := fixture.journal.AcquireExclusive(context.Background())
	if err != nil {
		t.Fatalf("AcquireExclusive() for state assertion error = %v", err)
	}
	defer release()
	state, active, err := fixture.operations.loadStateLocked(context.Background())
	if err != nil {
		t.Fatalf("loadStateLocked() error = %v", err)
	}
	candidateGenerationID, exists := state.CandidateGeneration[fixture.candidateID]
	if !exists {
		t.Fatalf("candidate slot %s missing from pointer state %+v", fixture.candidateID, state.CandidateGeneration)
	}
	wantRole := restoreCandidateRoleQuarantined
	if candidateActive {
		wantRole = restoreCandidateRoleDisplaced
	}
	if gotRole := restoreExchangeCandidateRole(state, fixture.candidateID); gotRole != wantRole {
		t.Errorf("candidate role after exchange = %q, want %q", gotRole, wantRole)
	}
	priorOrCandidate, err := fixture.operations.readGeneration(candidateGenerationID)
	if err != nil {
		t.Fatalf("read candidate slot generation error = %v", err)
	}
	wantActiveSHA, wantSlotSHA := fixture.priorSHA, fixture.candidateSHA
	wantActiveDatabase, wantSlotDatabase := fixture.priorDatabase, fixture.candidateDatabase
	if candidateActive {
		wantActiveSHA, wantSlotSHA = fixture.candidateSHA, fixture.priorSHA
		wantActiveDatabase, wantSlotDatabase = fixture.candidateDatabase, fixture.priorDatabase
	}
	if active.DatabaseSHA256 != wantActiveSHA || priorOrCandidate.DatabaseSHA256 != wantSlotSHA {
		t.Errorf("active/retained generation digests = %s/%s, want %s/%s", active.DatabaseSHA256, priorOrCandidate.DatabaseSHA256, wantActiveSHA, wantSlotSHA)
	}
	activeBytes, err := os.ReadFile(filepath.Join(fixture.operations.generationPath(state.ActiveGenerationID), restoreExchangeDatabaseName))
	if err != nil || string(activeBytes) != string(wantActiveDatabase) {
		t.Errorf("active immutable database = %q, error %v; want %q", activeBytes, err, wantActiveDatabase)
	}
	retainedBytes, err := os.ReadFile(filepath.Join(fixture.operations.generationPath(candidateGenerationID), restoreExchangeDatabaseName))
	if err != nil || string(retainedBytes) != string(wantSlotDatabase) {
		t.Errorf("candidate-slot immutable database = %q, error %v; want retained %q", retainedBytes, err, wantSlotDatabase)
	}
	entries, err := os.ReadDir(fixture.operations.generationsDir)
	if err != nil || len(entries) != 2 {
		t.Errorf("immutable generation inventory has %d entries, error %v; want exactly active plus retained prior/candidate", len(entries), err)
	}
	if active.VaultID != "vault-synth-01" || priorOrCandidate.VaultID != "vault-synth-01" || active.KeyEnvelopeSHA256 != priorOrCandidate.KeyEnvelopeSHA256 {
		t.Errorf("active/retained vault or key binding differs: active %+v retained %+v", active, priorOrCandidate)
	}
	wantActiveBackupID, wantRetainedBackupID := "", fixture.backupID
	if candidateActive {
		wantActiveBackupID, wantRetainedBackupID = fixture.backupID, ""
	}
	if active.BackupID != wantActiveBackupID || priorOrCandidate.BackupID != wantRetainedBackupID {
		t.Errorf("active/retained backup identities = %q/%q, want %q/%q", active.BackupID, priorOrCandidate.BackupID, wantActiveBackupID, wantRetainedBackupID)
	}
}

func assertOnlyInitialRestoreGeneration(t *testing.T, fixture *fileRestoreExchangeFixture) {
	t.Helper()
	release, err := fixture.journal.AcquireExclusive(context.Background())
	if err != nil {
		t.Fatalf("AcquireExclusive() for initial generation assertion error = %v", err)
	}
	defer release()
	state, active, err := fixture.operations.loadStateLocked(context.Background())
	if err != nil {
		t.Fatalf("loadStateLocked() after orphan cleanup error = %v", err)
	}
	if active.DatabaseSHA256 != fixture.priorSHA || len(state.CandidateGeneration) != 0 {
		t.Errorf("state after orphan cleanup = active %s, candidates %d; want prior active and zero candidates", active.DatabaseSHA256, len(state.CandidateGeneration))
	}
	entries, err := os.ReadDir(fixture.operations.generationsDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "generation-"+state.ActiveGenerationID {
		t.Errorf("generation inventory after cleanup = %v, error %v; want only active generation", entries, err)
	}
}
