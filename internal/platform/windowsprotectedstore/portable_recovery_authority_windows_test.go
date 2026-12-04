//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func newPortableRehearsalExportFixture(t *testing.T, vaultID string) (*RestoreTransactionService, *PortableRecoveryWorkspace, *portableRehearsalAuthority, string, string) {
	t.Helper()
	ctx := context.Background()
	vaultPath, _, connector, store := openSyntheticBackupSource(t)
	dataRoot := filepath.Dir(vaultPath)
	marker, revision, err := store.Create(ctx, 0, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic portable recovery source",
			Body:  portableRehearsalSourceMarker,
		},
	})
	if err != nil || revision != 1 || len(marker.Versions) != 1 {
		t.Fatalf("create synthetic source marker = item %+v revision %d error %v", marker, revision, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close synthetic source store before exchange setup = %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close synthetic source connector before exchange setup = %v", err)
	}
	databaseKey := bytes.Repeat([]byte{0x4d}, 32)
	t.Cleanup(func() { wipe(databaseKey) })
	if err := writeKeyEnvelope(filepath.Join(vaultPath, keyFileName), databaseKey); err != nil {
		t.Fatalf("write synthetic database key envelope = %v", err)
	}
	activeSHA, _, err := hashRestoreExchangeFile(filepath.Join(vaultPath, databaseFileName), maxRestoreExchangeFileBytes)
	if err != nil {
		t.Fatalf("hash closed synthetic database = %v", err)
	}
	authorityRoot := t.TempDir()
	authority, err := newPortableRehearsalAuthority(authorityRoot)
	if err != nil {
		t.Fatalf("newPortableRehearsalAuthority() error = %v", err)
	}
	if err := authority.initialize(ctx, vaultID, activeSHA, 7); err != nil {
		t.Fatalf("initialize test-only checkpoint = %v", err)
	}
	opener := &Opener{ownerSID: portableRehearsalOwnerID, protector: portableRehearsalProtector{}}
	service, workspace := newPortableRehearsalWorkspace(t, dataRoot, opener, authority, vaultID)
	if err := service.SeedInitialActiveFromCheckpoint(ctx, vaultID); err != nil {
		t.Fatalf("seed exact synthetic source generation = %v", err)
	}
	return service, workspace, authority, dataRoot, authorityRoot
}

func TestPortableRecoveryRegistrationFailureAndCancellationReleaseNoExport(t *testing.T) {
	for _, testCase := range []struct {
		name                     string
		cancelBeforeRegistration bool
	}{
		{name: "authority registration failure"},
		{name: "owner operation canceled before registration", cancelBeforeRegistration: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			vaultID := "portable-register-vault"
			_, workspace, authority, dataRoot, _ := newPortableRehearsalExportFixture(t, vaultID)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if testCase.cancelBeforeRegistration {
				authority.beforeRegistration = cancel
			} else {
				authority.registrationErr = errors.New("synthetic registration failure")
			}
			base, err := authority.FreshCheckpoint(context.Background(), vaultID)
			if err != nil {
				t.Fatalf("read base checkpoint = %v", err)
			}

			export, exportErr := workspace.CreatePortableArchive(ctx)
			if exportErr == nil {
				t.Fatal("portable export succeeded when final registration failed")
			}
			if testCase.cancelBeforeRegistration && !errors.Is(exportErr, ErrRestoreAuthorityUnavailable) {
				t.Fatalf("canceled export error = %v, want ErrRestoreAuthorityUnavailable", exportErr)
			}
			if !testCase.cancelBeforeRegistration && !errors.Is(exportErr, ErrRestoreCheckpointChanged) {
				t.Fatalf("registration failure error = %v, want ErrRestoreCheckpointChanged", exportErr)
			}
			if export.Metadata.ID != "" || len(export.Archive) != 0 || len(export.RecoveryKey) != 0 {
				t.Fatalf("failed final registration released an owner export: metadata=%+v archive=%d key=%d", export.Metadata, len(export.Archive), len(export.RecoveryKey))
			}

			current, checkpointErr := authority.FreshCheckpoint(context.Background(), vaultID)
			state, stateErr := authority.readStateForTest(context.Background())
			if checkpointErr != nil || stateErr != nil || !samePortableRehearsalCheckpoint(current, base) || len(state.History) != 1 || len(state.Pending) != 1 {
				t.Fatalf("failed registration changed freshness state: current=%+v base=%+v history=%d pending=%d errors=%v/%v", current, base, len(state.History), len(state.Pending), checkpointErr, stateErr)
			}
			for _, pending := range state.Pending {
				if pending.Registered || pending.Verified || pending.Committed {
					t.Fatalf("failed registration changed pending export state: %+v", pending)
				}
			}
			stages, globErr := filepath.Glob(filepath.Join(dataRoot, ".bhg-portable-export-*"))
			if globErr != nil || len(stages) != 0 {
				t.Fatalf("failed registration left portable export staging directories %v, glob error %v", stages, globErr)
			}
		})
	}
}

func TestPortableRecoveryExpiredPendingCheckpointCannotAdvance(t *testing.T) {
	for _, testCase := range []struct {
		name               string
		verifyBeforeExpiry bool
	}{
		{name: "expired before owner readback"},
		{name: "expires after owner readback", verifyBeforeExpiry: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Date(2026, time.November, 17, 12, 0, 0, 0, time.UTC)
			authority, err := newPortableRehearsalAuthority(t.TempDir())
			if err != nil {
				t.Fatalf("newPortableRehearsalAuthority() error = %v", err)
			}
			authority.now = func() time.Time { return now }
			vaultID := "portable-expiry-vault"
			baseDigest := strings.Repeat("a", 64)
			if err := authority.initialize(ctx, vaultID, baseDigest, 7); err != nil {
				t.Fatalf("initialize test-only checkpoint = %v", err)
			}
			base, err := authority.FreshCheckpoint(ctx, vaultID)
			if err != nil {
				t.Fatalf("read base checkpoint = %v", err)
			}
			archiveID := strings.Repeat("b", 32)
			staged, err := authority.PrepareFreshPortableExport(ctx, base, archiveID, strings.Repeat("c", 64))
			if err != nil {
				t.Fatalf("prepare pending checkpoint = %v", err)
			}
			binding := PortableArchiveDeliveryBinding{
				ArchiveID: archiveID, ArchiveSHA256: strings.Repeat("d", 64),
				SnapshotSHA256: staged.VaultSHA256, CheckpointSHA256: staged.SHA256,
				CheckpointSequence: staged.Sequence, SourceVaultSHA256: staged.SourceVaultSHA256,
			}
			if err := authority.RegisterPortableArchiveDelivery(ctx, binding); err != nil {
				t.Fatalf("register exact pending archive = %v", err)
			}
			if testCase.verifyBeforeExpiry {
				if err := authority.VerifyPendingPortableArchiveDelivery(ctx, binding); err != nil {
					t.Fatalf("verify pending archive before expiry = %v", err)
				}
			}

			now = staged.ExpiresAt.Add(time.Second)
			var operationErr error
			if testCase.verifyBeforeExpiry {
				operationErr = authority.CommitPortableArchiveDelivery(ctx, binding)
			} else {
				operationErr = authority.VerifyPendingPortableArchiveDelivery(ctx, binding)
			}
			if !errors.Is(operationErr, ErrRestoreCheckpointChanged) {
				t.Fatalf("expired pending operation error = %v, want ErrRestoreCheckpointChanged", operationErr)
			}
			current, checkpointErr := authority.FreshCheckpoint(ctx, vaultID)
			state, stateErr := authority.readStateForTest(ctx)
			pending, exists := state.Pending[archiveID]
			if checkpointErr != nil || stateErr != nil || !samePortableRehearsalCheckpoint(current, base) ||
				len(state.History) != 1 || !exists || !pending.Registered || pending.Committed ||
				pending.Verified != testCase.verifyBeforeExpiry {
				t.Fatalf("expired pending checkpoint changed authority state: current=%+v base=%+v history=%d pending=%+v exists=%t errors=%v/%v",
					current, base, len(state.History), pending, exists, checkpointErr, stateErr)
			}
		})
	}
}

func TestPortableRecoveryPreparedExportsUseCheckpointCAS(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.November, 17, 12, 0, 0, 0, time.UTC)
	authority, err := newPortableRehearsalAuthority(t.TempDir())
	if err != nil {
		t.Fatalf("newPortableRehearsalAuthority() error = %v", err)
	}
	authority.now = func() time.Time { return now }
	vaultID := "portable-cas-vault"
	baseDigest := strings.Repeat("a", 64)
	if err := authority.initialize(ctx, vaultID, baseDigest, 7); err != nil {
		t.Fatalf("initialize test-only checkpoint = %v", err)
	}
	base, err := authority.FreshCheckpoint(ctx, vaultID)
	if err != nil {
		t.Fatalf("read base checkpoint = %v", err)
	}
	type preparedExport struct {
		checkpoint RestoreDeletionCheckpoint
		binding    PortableArchiveDeliveryBinding
	}
	prepare := func(archiveID, snapshotSHA, archiveSHA string) preparedExport {
		t.Helper()
		checkpoint, err := authority.PrepareFreshPortableExport(ctx, base, archiveID, snapshotSHA)
		if err != nil {
			t.Fatalf("prepare pending archive %s = %v", archiveID, err)
		}
		binding := PortableArchiveDeliveryBinding{
			ArchiveID: archiveID, ArchiveSHA256: archiveSHA,
			SnapshotSHA256: checkpoint.VaultSHA256, CheckpointSHA256: checkpoint.SHA256,
			CheckpointSequence: checkpoint.Sequence, SourceVaultSHA256: checkpoint.SourceVaultSHA256,
		}
		if err := authority.RegisterPortableArchiveDelivery(ctx, binding); err != nil {
			t.Fatalf("register pending archive %s = %v", archiveID, err)
		}
		if err := authority.VerifyPendingPortableArchiveDelivery(ctx, binding); err != nil {
			t.Fatalf("verify pending archive %s = %v", archiveID, err)
		}
		return preparedExport{checkpoint: checkpoint, binding: binding}
	}
	first := prepare(strings.Repeat("1", 32), strings.Repeat("b", 64), strings.Repeat("c", 64))
	concurrent := prepare(strings.Repeat("2", 32), strings.Repeat("d", 64), strings.Repeat("e", 64))

	if err := authority.CommitPortableArchiveDelivery(ctx, first.binding); err != nil {
		t.Fatalf("commit first owner-confirmed archive = %v", err)
	}
	if err := authority.CommitPortableArchiveDelivery(ctx, concurrent.binding); !errors.Is(err, ErrRestoreCheckpointChanged) {
		t.Fatalf("commit concurrently prepared stale archive = %v, want ErrRestoreCheckpointChanged", err)
	}
	if err := authority.CommitPortableArchiveDelivery(ctx, first.binding); err != nil {
		t.Fatalf("retry same committed archive after a lost response = %v", err)
	}
	if err := authority.VerifyPendingPortableArchiveDelivery(ctx, concurrent.binding); !errors.Is(err, ErrRestoreCheckpointChanged) {
		t.Fatalf("verify concurrently prepared archive after first commit = %v, want ErrRestoreCheckpointChanged", err)
	}

	current, checkpointErr := authority.FreshCheckpoint(ctx, vaultID)
	state, stateErr := authority.readStateForTest(ctx)
	firstState, firstExists := state.Pending[first.binding.ArchiveID]
	concurrentState, concurrentExists := state.Pending[concurrent.binding.ArchiveID]
	if checkpointErr != nil || stateErr != nil || !samePortableRehearsalCheckpoint(current, first.checkpoint) ||
		len(state.History) != 2 || !firstExists || !firstState.Committed || !concurrentExists || concurrentState.Committed {
		t.Fatalf("compare-and-swap or retry changed unexpected authority state: current=%+v first=%+v history=%d first=%+v exists=%t concurrent=%+v exists=%t errors=%v/%v",
			current, first.checkpoint, len(state.History), firstState, firstExists, concurrentState, concurrentExists, checkpointErr, stateErr)
	}
}

func TestPortableRecoveryConfirmationRejectsConcurrentSourceMutation(t *testing.T) {
	ctx := context.Background()
	vaultID := "portable-source-race-vault"
	service, workspace, authority, dataRoot, authorityRoot := newPortableRehearsalExportFixture(t, vaultID)
	baseCheckpoint, err := authority.FreshCheckpoint(ctx, vaultID)
	if err != nil {
		t.Fatalf("read base checkpoint = %v", err)
	}
	export, err := workspace.CreatePortableArchive(ctx)
	if err != nil {
		t.Fatalf("prepare synthetic archive = %v", err)
	}
	defer wipe(export.Archive)
	defer wipe(export.RecoveryKey)
	ownerFiles := t.TempDir()
	archivePath := filepath.Join(ownerFiles, "saved.bhgpr")
	keyPath := filepath.Join(ownerFiles, "saved.key")
	if err := os.WriteFile(archivePath, export.Archive, 0o600); err != nil {
		t.Fatalf("save owner-held synthetic archive = %v", err)
	}
	if err := os.WriteFile(keyPath, export.RecoveryKey, 0o600); err != nil {
		t.Fatalf("save owner-held synthetic recovery key = %v", err)
	}
	savedArchive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("reselect owner-held synthetic archive = %v", err)
	}
	defer wipe(savedArchive)
	savedKey, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("reselect owner-held synthetic recovery key = %v", err)
	}
	defer wipe(savedKey)
	proof, err := workspace.VerifyPortableArchiveDelivery(ctx, export.Metadata.ID, export.Metadata.ArchiveSHA256, savedArchive, savedKey)
	if err != nil {
		t.Fatalf("verify exact saved archive/key pair before source change = %v", err)
	}
	currentBeforeMutation, err := authority.FreshCheckpoint(ctx, vaultID)
	if err != nil || !samePortableRehearsalCheckpoint(currentBeforeMutation, baseCheckpoint) {
		t.Fatalf("saved-pair verification changed current checkpoint: current=%+v base=%+v error=%v", currentBeforeMutation, baseCheckpoint, err)
	}

	activeDirectory := portableRehearsalActiveGenerationDirectory(t, service)
	release, err := service.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		t.Fatalf("acquire exclusive source-generation lease = %v", err)
	}
	databasePath := filepath.Join(activeDirectory, restoreExchangeDatabaseName)
	file, openErr := os.OpenFile(databasePath, os.O_WRONLY|os.O_APPEND, 0)
	if openErr != nil {
		release()
		t.Fatalf("open synthetic source for concurrent mutation = %v", openErr)
	}
	_, writeErr := file.Write([]byte("synthetic-concurrent-source-mutation"))
	closeErr := file.Close()
	release()
	if err := errors.Join(writeErr, closeErr); err != nil {
		t.Fatalf("mutate synthetic source under exclusive lease = %v", err)
	}
	if err := workspace.ConfirmPortableArchiveExport(ctx, proof); err == nil {
		t.Fatal("confirmation succeeded after the source generation changed after saved-pair verification")
	}
	currentAfterMutation, checkpointErr := authority.FreshCheckpoint(ctx, vaultID)
	state, stateErr := authority.readStateForTest(ctx)
	pending, exists := state.Pending[export.Metadata.ID]
	if checkpointErr != nil || stateErr != nil || !samePortableRehearsalCheckpoint(currentAfterMutation, baseCheckpoint) ||
		len(state.History) != 1 || !exists || !pending.Verified || pending.Committed {
		t.Fatalf("concurrent source mutation advanced freshness: current=%+v base=%+v history=%d pending=%+v exists=%t errors=%v/%v",
			currentAfterMutation, baseCheckpoint, len(state.History), pending, exists, checkpointErr, stateErr)
	}
	assertPortableRehearsalKeysAbsent(t, authorityRoot, export.RecoveryKey)
	assertPortableRehearsalKeysAbsent(t, dataRoot, export.RecoveryKey)
}
