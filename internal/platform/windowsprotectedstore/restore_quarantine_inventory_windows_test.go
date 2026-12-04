//go:build windows

package windowsprotectedstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestoreQuarantineInventoryRejectsUnregisteredImportArtifacts(t *testing.T) {
	tests := []struct {
		name      string
		artifacts map[string][]byte
	}{
		{
			name: "key published before database",
			artifacts: map[string][]byte{
				restoreCandidatePrefix + strings.Repeat("6", 32) + restoreExchangeCandidateKeySuffix: []byte("synthetic owner-wrapped key"),
			},
		},
		{
			name: "database and key published before candidate registration",
			artifacts: map[string][]byte{
				restoreCandidatePrefix + strings.Repeat("6", 32) + ".db":                             []byte("synthetic unpublished encrypted candidate"),
				restoreCandidatePrefix + strings.Repeat("6", 32) + restoreExchangeCandidateKeySuffix: []byte("synthetic owner-wrapped key"),
			},
		},
		{
			name: "database stage before key stage",
			artifacts: map[string][]byte{
				restoreStagePrefix + strings.Repeat("6", 32) + ".db": []byte("synthetic interrupted import stage"),
			},
		},
		{
			name: "complete stage pair before publication",
			artifacts: map[string][]byte{
				restoreStagePrefix + strings.Repeat("6", 32) + ".db":                             []byte("synthetic interrupted import stage"),
				restoreStagePrefix + strings.Repeat("6", 32) + restoreExchangeCandidateKeySuffix: []byte("synthetic owner-wrapped key stage"),
			},
		},
		{
			name: "tampered unregistered pair remains untouched",
			artifacts: map[string][]byte{
				restoreCandidatePrefix + strings.Repeat("6", 32) + ".db":                             []byte("synthetic tampered encrypted candidate"),
				restoreCandidatePrefix + strings.Repeat("6", 32) + restoreExchangeCandidateKeySuffix: []byte("synthetic owner-wrapped key"),
			},
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFileRestoreExchangeFixture(t, nil)
			siblingID := strings.Repeat("4", 32)
			siblingBytes := []byte("synthetic registered sibling generation")
			siblingPath := filepath.Join(fixture.vaultRoot, restoreExchangeQuarantine, restoreExchangeCandidatePrefix+siblingID+".db")
			if err := os.WriteFile(siblingPath, siblingBytes, 0o600); err != nil {
				t.Fatalf("write synthetic registered sibling %s: %v", siblingID, err)
			}
			if err := fixture.operations.RegisterQuarantinedCandidate(context.Background(), siblingID, RestoreCandidateState{
				VaultID: fixture.restore.request.VaultID, BackupID: siblingID,
				SHA256: restoreExchangeTestSHA(siblingBytes), KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(),
				DeletionSequence: 7,
			}); err != nil {
				t.Fatalf("RegisterQuarantinedCandidate(%s) error = %v, want nil", siblingID, err)
			}

			quarantineDirectory := filepath.Join(fixture.vaultRoot, restoreExchangeQuarantine)
			artifactPaths := make(map[string][]byte, len(testCase.artifacts))
			for name, contents := range testCase.artifacts {
				path := filepath.Join(quarantineDirectory, name)
				if filepath.Dir(path) != quarantineDirectory {
					t.Fatalf("synthetic quarantine artifact path %q escaped quarantine directory", name)
				}
				if err := os.WriteFile(path, contents, 0o600); err != nil {
					t.Fatalf("write interruption-boundary artifact %q: %v", name, err)
				}
				artifactPaths[path] = append([]byte(nil), contents...)
			}

			beforeState, beforeActive, beforeSibling := snapshotRestoreQuarantineTestState(t, fixture, siblingID)
			err := validateRestoreQuarantineStateInventory(quarantineDirectory, beforeState)
			if !errors.Is(err, ErrPartialState) {
				t.Fatalf("validateRestoreQuarantineStateInventory(%s) error = %v, want ErrPartialState", testCase.name, err)
			}
			for path, want := range artifactPaths {
				got, readErr := os.ReadFile(path)
				if readErr != nil || !bytes.Equal(got, want) {
					t.Errorf("quarantine artifact %q after rejected inventory got %q, error %v, want unchanged bytes %q", path, got, readErr, want)
				}
			}
			afterState, afterActive, afterSibling := snapshotRestoreQuarantineTestState(t, fixture, siblingID)
			if afterActive != beforeActive || afterState.ActiveGenerationID != beforeState.ActiveGenerationID ||
				afterState.CandidateGeneration[siblingID] != beforeState.CandidateGeneration[siblingID] || afterSibling != beforeSibling {
				t.Errorf("quarantine inventory rejection changed active/sibling state: active %s -> %s, sibling %s -> %s; want exact preservation",
					beforeActive.DatabaseSHA256, afterActive.DatabaseSHA256, beforeSibling.DatabaseSHA256, afterSibling.DatabaseSHA256)
			}
		})
	}
}

func TestRestoreQuarantineDiscardRefusesTamperedRegisteredBytesAndPreservesSibling(t *testing.T) {
	fixture := newFileRestoreExchangeFixture(t, nil)
	siblingID := strings.Repeat("4", 32)
	siblingBytes := []byte("synthetic registered sibling generation")
	siblingPath := filepath.Join(fixture.vaultRoot, restoreExchangeQuarantine, restoreExchangeCandidatePrefix+siblingID+".db")
	if err := os.WriteFile(siblingPath, siblingBytes, 0o600); err != nil {
		t.Fatalf("write synthetic registered sibling %s: %v", siblingID, err)
	}
	if err := fixture.operations.RegisterQuarantinedCandidate(context.Background(), siblingID, RestoreCandidateState{
		VaultID: fixture.restore.request.VaultID, BackupID: siblingID,
		SHA256: restoreExchangeTestSHA(siblingBytes), KeyEnvelopeSHA256: restoreExchangeTestKeyEnvelopeSHA(),
		DeletionSequence: 7,
	}); err != nil {
		t.Fatalf("RegisterQuarantinedCandidate(%s) error = %v, want nil", siblingID, err)
	}
	beforeState, beforeActive, beforeSibling := snapshotRestoreQuarantineTestState(t, fixture, siblingID)

	tampered := []byte("synthetic candidate bytes changed after registration")
	if err := os.WriteFile(fixture.quarantinePath, tampered, 0o600); err != nil {
		t.Fatalf("write tampered synthetic registered candidate: %v", err)
	}
	err := fixture.operations.DiscardUnactivatedCandidate(
		context.Background(), fixture.candidateID, fixture.expectedCandidateState(), fixture.candidateSHA, "",
	)
	if !errors.Is(err, ErrRestoreDigestMismatch) {
		t.Fatalf("DiscardUnactivatedCandidate(tampered registered bytes) error = %v, want ErrRestoreDigestMismatch", err)
	}
	if got, readErr := os.ReadFile(fixture.quarantinePath); readErr != nil || !bytes.Equal(got, tampered) {
		t.Errorf("tampered candidate bytes after refused discard got %q, error %v, want unchanged %q", got, readErr, tampered)
	}
	if got, readErr := os.ReadFile(siblingPath); readErr != nil || !bytes.Equal(got, siblingBytes) {
		t.Errorf("sibling quarantine bytes after refused discard got %q, error %v, want unchanged %q", got, readErr, siblingBytes)
	}
	afterState, afterActive, afterSibling := snapshotRestoreQuarantineTestState(t, fixture, siblingID)
	if afterActive != beforeActive || afterState.ActiveGenerationID != beforeState.ActiveGenerationID ||
		afterState.CandidateGeneration[siblingID] != beforeState.CandidateGeneration[siblingID] || afterSibling != beforeSibling {
		t.Errorf("tamper refusal changed active/sibling state: active %s -> %s, sibling %s -> %s; want exact preservation",
			beforeActive.DatabaseSHA256, afterActive.DatabaseSHA256, beforeSibling.DatabaseSHA256, afterSibling.DatabaseSHA256)
	}
}

func snapshotRestoreQuarantineTestState(
	t *testing.T,
	fixture *fileRestoreExchangeFixture,
	siblingID string,
) (restoreExchangeState, restoreExchangeGeneration, restoreExchangeGeneration) {
	t.Helper()
	release, err := fixture.operations.acquireSetupLease(context.Background())
	if err != nil {
		t.Fatalf("acquire synthetic quarantine state lease: %v", err)
	}
	defer release()
	state, active, err := fixture.operations.loadStateLocked(context.Background())
	if err != nil {
		t.Fatalf("load synthetic quarantine state: %v", err)
	}
	sibling, err := fixture.operations.readGeneration(state.CandidateGeneration[siblingID])
	if err != nil {
		t.Fatalf("read synthetic sibling generation %s: %v", siblingID, err)
	}
	return state, active, sibling
}
