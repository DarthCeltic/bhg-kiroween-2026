//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

const (
	fullForgetCrashChildRootEnv   = "BHG_TEST_FULL_FORGET_CRASH_ROOT"
	fullForgetCrashChildKeyEnv    = "BHG_TEST_FULL_FORGET_CRASH_KEY"
	fullForgetCrashChildTargetEnv = "BHG_TEST_FULL_FORGET_CRASH_TARGET"
	fullForgetCrashChildExitCode  = 87
	fullForgetCrashOperationID    = "cccccccccccccccccccccccccccccccc"
	fullForgetCrashOwnerSessionID = "synthetic-owner-session-process-crash"
)

func TestSQLCipherFullForgetOwnerActionProofIsDurableExactScopeAndOneTime(t *testing.T) {
	ctx := context.Background()
	fixture := newSQLCipherFullForgetFixture(t)
	journal, err := newFileRestoreJournalOperations(fixture.root)
	if err != nil {
		t.Fatal(err)
	}
	protector := &fullForgetSyntheticKeyProtector{ownerSID: "synthetic-full-forget-owner", key: fixture.key}
	storage, err := newSQLCipherFullForgetStorage(&Opener{ownerSID: protector.ownerSID, protector: protector}, fixture.root, journal, false)
	if err != nil {
		t.Fatal(err)
	}
	coordinator, err := newProofBackedFullForgetCoordinator(storage, journal, false)
	if err != nil {
		t.Fatal(err)
	}
	const ownerSessionID = "synthetic-owner-session-durable-proof"
	ownerBindingSHA256 := strings.Repeat("a", 64)
	review, err := coordinator.Review(ctx, "dddddddddddddddddddddddddddddddd", ownerSessionID, fixture.targetID)
	if err != nil {
		t.Fatalf("Review(SQLCipher target) = %+v, %v; want complete synthetic scope", review, err)
	}
	changedScope, err := coordinator.Review(ctx, "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", ownerSessionID, fixture.siblingID)
	if err != nil {
		t.Fatalf("Review(SQLCipher sibling) = %+v, %v; want a second synthetic scope for changed-scope refusal", changedScope, err)
	}
	action := fullForgetOwnerAction(review)
	challengeStore := authority.NewOwnerChallengeStore()
	challenge, err := challengeStore.Issue(action, 5*time.Minute)
	if err != nil {
		t.Fatalf("OwnerChallengeStore.Issue(exact action) = %+v, %v; want synthetic owner challenge", challenge, err)
	}
	proof, err := challengeStore.VerifyAndConsume(ctx, challenge.ID, action, []byte("synthetic-valid-owner-assertion"), syntheticFullForgetOwnerAssertionVerifier{})
	if err != nil || !proof.Matches(action) {
		t.Fatalf("OwnerChallengeStore.VerifyAndConsume(exact action) = %+v, %v; want a minted synthetic proof", proof.Evidence(), err)
	}
	if _, err := coordinator.ConfirmOwnerActionProof(ctx, ownerSessionID, ownerBindingSHA256, changedScope, action, proof); !errors.Is(err, ErrFullForgetApproval) {
		t.Fatalf("ConfirmOwnerActionProof(changed scope) error = %v; want ErrFullForgetApproval", err)
	}
	unchanged, err := inspectFullForgetWithSharedLease(t, ctx, journal, storage, fixture.targetID)
	if err != nil || !unchanged.ActiveItem.Present || unchanged.StoreRevision != review.StoreRevision {
		t.Fatalf("InspectFullForget(after changed-scope refusal) = %+v, %v; want original active item and revision %d", unchanged, err, review.StoreRevision)
	}
	injected := errors.New("synthetic interruption after durable owner approval journal commit")
	coordinator.fault = func(boundary string) error {
		if boundary == "after-prepared" {
			return injected
		}
		return nil
	}
	if _, err := coordinator.ConfirmOwnerActionProof(ctx, ownerSessionID, ownerBindingSHA256, review, action, proof); !errors.Is(err, injected) {
		t.Fatalf("ConfirmOwnerActionProof(after prepared) error = %v; want injected interruption before mutation", err)
	}
	record, exists, err := readFullForgetOperationRecord(ctx, fixture.root, false)
	if err != nil || !exists || record.State != "prepared" || record.OwnerActionEvidence == nil ||
		*record.OwnerActionEvidence != proof.Evidence() || len(record.ApprovalID) != fullForgetApprovalIDByteSize*2 {
		t.Fatalf("readFullForgetOperationRecord(after prepared) = %+v, exists=%t, %v; want durable random approval ID and exact redacted proof evidence", record, exists, err)
	}
	approvalID := record.ApprovalID
	preparedSnapshot, err := inspectFullForgetWithSharedLease(t, ctx, journal, storage, fixture.targetID)
	if err != nil || !preparedSnapshot.ActiveItem.Present || preparedSnapshot.StoreRevision != review.StoreRevision {
		t.Fatalf("InspectFullForget(at prepared checkpoint) = %+v, %v; want no mutation before durable proof commit", preparedSnapshot, err)
	}
	if _, err := coordinator.OperationStatus(ctx, strings.Repeat("b", 64), ""); !errors.Is(err, ErrFullForgetApproval) {
		t.Fatalf("OperationStatus(wrong stable owner) error = %v; want ErrFullForgetApproval", err)
	}
	preparedStatus, err := coordinator.OperationStatus(ctx, ownerBindingSHA256, review.OperationID)
	if err != nil || preparedStatus.State != "prepared" || preparedStatus.Review.OperationID != review.OperationID || preparedStatus.Receipt != nil {
		t.Fatalf("OperationStatus(prepared exact owner) = %+v, %v; want the exact pending operation without a receipt", preparedStatus, err)
	}
	if _, err := coordinator.OperationStatus(ctx, ownerBindingSHA256, changedScope.OperationID); !errors.Is(err, ErrFullForgetApproval) {
		t.Fatalf("OperationStatus(wrong exact operation) error = %v; want ErrFullForgetApproval", err)
	}
	if _, err := coordinator.ConfirmOwnerActionProof(ctx, ownerSessionID, strings.Repeat("b", 64), review, action, proof); !errors.Is(err, ErrFullForgetApproval) {
		t.Fatalf("ConfirmOwnerActionProof(wrong stable owner after prepare) error = %v; want ErrFullForgetApproval", err)
	}

	restartedJournal, err := newFileRestoreJournalOperations(fixture.root)
	if err != nil {
		t.Fatal(err)
	}
	restartedStorage, err := newSQLCipherFullForgetStorage(&Opener{ownerSID: protector.ownerSID, protector: protector}, fixture.root, restartedJournal, false)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := newProofBackedFullForgetCoordinator(restartedStorage, restartedJournal, false)
	if err != nil {
		t.Fatal(err)
	}
	reconciliationChallenge, err := challengeStore.Issue(action, 5*time.Minute)
	if err != nil {
		t.Fatalf("OwnerChallengeStore.Issue(reconciliation exact action) = %+v, %v", reconciliationChallenge, err)
	}
	reconciliationProof, err := challengeStore.VerifyAndConsume(ctx, reconciliationChallenge.ID, action,
		[]byte("synthetic-valid-owner-assertion"), syntheticFullForgetOwnerAssertionVerifier{})
	if err != nil || !reconciliationProof.Matches(action) {
		t.Fatalf("OwnerChallengeStore.VerifyAndConsume(reconciliation exact action) = %+v, %v", reconciliationProof.Evidence(), err)
	}
	if _, err := restarted.Reconcile(ctx, strings.Repeat("b", 64), review.OperationID, action, reconciliationProof); !errors.Is(err, ErrFullForgetApproval) {
		t.Fatalf("Reconcile(wrong stable owner) error = %v; want ErrFullForgetApproval", err)
	}
	if _, err := restarted.Reconcile(ctx, ownerBindingSHA256, changedScope.OperationID, action, reconciliationProof); !errors.Is(err, ErrFullForgetApproval) {
		t.Fatalf("Reconcile(wrong exact operation) error = %v; want ErrFullForgetApproval", err)
	}
	changedAction := action
	changedAction.Operation += ".changed"
	if _, err := restarted.Reconcile(ctx, ownerBindingSHA256, review.OperationID, changedAction, reconciliationProof); !errors.Is(err, ErrFullForgetApproval) {
		t.Fatalf("Reconcile(changed action) error = %v; want ErrFullForgetApproval", err)
	}
	receipt, err := restarted.Reconcile(ctx, ownerBindingSHA256, review.OperationID, action, reconciliationProof)
	if err != nil || !receipt.ActiveItemAbsent || !receipt.TargetAbsentFromEveryBackup || !receipt.InventoryComplete ||
		receipt.SecureErasure || receipt.RollbackProtection || receipt.IndependentFreshnessQualified {
		t.Fatalf("Reconcile(after fresh exact owner proof and journal restart) = %+v, %v; want exact synthetic readback with explicit non-claims", receipt, err)
	}
	if _, err := restarted.Reconcile(ctx, ownerBindingSHA256, review.OperationID, action, reconciliationProof); !errors.Is(err, ErrFullForgetApproval) {
		t.Fatalf("Reconcile(replayed proof) error = %v; want ErrFullForgetApproval", err)
	}
	replay, err := restarted.ConfirmOwnerActionProof(ctx, ownerSessionID, ownerBindingSHA256, review, action, proof)
	if err != nil || replay.ReceiptSHA256 != receipt.ReceiptSHA256 || replay.StoreRevisionAfter != receipt.StoreRevisionAfter {
		t.Fatalf("ConfirmOwnerActionProof(replay same exact proof) = %+v, %v; want the already completed receipt without another mutation", replay, err)
	}
	if _, err := challengeStore.VerifyAndConsume(ctx, challenge.ID, action, []byte("synthetic-valid-owner-assertion"), syntheticFullForgetOwnerAssertionVerifier{}); !errors.Is(err, authority.ErrOwnerChallengeRejected) {
		t.Fatalf("OwnerChallengeStore.VerifyAndConsume(replay challenge) error = %v; want ErrOwnerChallengeRejected", err)
	}
	finalRecord, exists, err := readFullForgetOperationRecord(ctx, fixture.root, false)
	if err != nil || !exists || finalRecord.State != "complete" || finalRecord.ApprovalID != approvalID ||
		finalRecord.OwnerActionEvidence == nil || *finalRecord.OwnerActionEvidence != proof.Evidence() ||
		len(finalRecord.ReconciliationActionEvidence) != 1 || finalRecord.ReconciliationActionEvidence[0] != reconciliationProof.Evidence() {
		t.Fatalf("readFullForgetOperationRecord(after replay) = %+v, exists=%t, %v; want initial and fresh reconciliation evidence bound to the durable operation", finalRecord, exists, err)
	}
	completeStatus, err := restarted.OperationStatus(ctx, ownerBindingSHA256, review.OperationID)
	if err != nil || completeStatus.State != "complete" || completeStatus.Receipt == nil || completeStatus.Receipt.ReceiptSHA256 != receipt.ReceiptSHA256 {
		t.Fatalf("OperationStatus(complete exact owner) = %+v, %v; want the persisted matching receipt", completeStatus, err)
	}
}

type syntheticFullForgetOwnerAssertionVerifier struct{}

func (syntheticFullForgetOwnerAssertionVerifier) VerifyOwnerAssertion(_ context.Context, challenge string, assertion []byte) ([]byte, error) {
	if challenge == "" || string(assertion) != "synthetic-valid-owner-assertion" {
		return nil, authority.ErrOwnerChallengeRejected
	}
	return []byte("synthetic-owner-credential-id"), nil
}

func TestSQLCipherFullForgetReconcilesAfterAbruptProcessExit(t *testing.T) {
	root := os.Getenv(fullForgetCrashChildRootEnv)
	if root != "" {
		runSQLCipherFullForgetCrashChild(t)
		return
	}

	fixture := newSQLCipherFullForgetFixture(t)
	keyPath := filepath.Join(fixture.root, "synthetic-child-key.bin")
	if err := os.WriteFile(keyPath, fixture.key, 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestSQLCipherFullForgetReconcilesAfterAbruptProcessExit$")
	command.Env = append(os.Environ(),
		fullForgetCrashChildRootEnv+"="+fixture.root,
		fullForgetCrashChildKeyEnv+"="+keyPath,
		fullForgetCrashChildTargetEnv+"="+fixture.targetID,
	)
	output, commandErr := command.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(commandErr, &exitErr) || exitErr.ExitCode() != fullForgetCrashChildExitCode {
		t.Fatalf("full-forget child exit = %v, output %q; want abrupt checkpoint exit code %d", commandErr, output, fullForgetCrashChildExitCode)
	}

	ctx := context.Background()
	journal, err := newFileRestoreJournalOperations(fixture.root)
	if err != nil {
		t.Fatal(err)
	}
	protector := &fullForgetSyntheticKeyProtector{ownerSID: "synthetic-full-forget-owner", key: fixture.key}
	storage, err := newSQLCipherFullForgetStorage(&Opener{ownerSID: protector.ownerSID, protector: protector}, fixture.root, journal, false)
	if err != nil {
		t.Fatal(err)
	}
	coordinator, err := newFullForgetCoordinator(storage, newSyntheticFullForgetApprovalAuthority(), journal, false)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := coordinator.Resume(ctx, fullForgetCrashOperationID)
	if err != nil || !receipt.ActiveItemAbsent || !receipt.TargetAbsentFromEveryBackup ||
		!receipt.InventoryComplete || receipt.BackupCopiesReviewed != 2 || receipt.BackupCopiesRewritten != 2 ||
		receipt.SecureErasure || receipt.RollbackProtection || receipt.IndependentFreshnessQualified {
		t.Fatalf("Resume(after abrupt child-process exit) = %+v, %v; want exact target-free readback and explicit non-claims", receipt, err)
	}

	final, err := inspectFullForgetWithSharedLease(t, ctx, journal, storage, fixture.targetID)
	if err != nil || !final.InventoryComplete || final.ActiveItem.Present || len(final.Backups) != 2 {
		t.Fatalf("InspectFullForget(after abrupt child-process exit) = %+v, %v; want complete target-free inventory", final, err)
	}
	for _, backup := range final.Backups {
		if backup.TargetItem.Present {
			t.Errorf("backup %s still contains target after process-exit resume: %+v", backup.Backup.BackupID, backup.TargetItem)
		}
	}
	assertFullForgetBackupRows(t, fixture, final, fixture.targetID)
}

func runSQLCipherFullForgetCrashChild(t *testing.T) {
	t.Helper()
	root := os.Getenv(fullForgetCrashChildRootEnv)
	keyPath := os.Getenv(fullForgetCrashChildKeyEnv)
	targetID := os.Getenv(fullForgetCrashChildTargetEnv)
	if root == "" || keyPath == "" || !validFullForgetOwnerValue(targetID) {
		t.Fatal("child full-forget fixture environment is incomplete")
	}
	key, err := os.ReadFile(keyPath)
	if err != nil || len(key) != sqlcipher.RequiredKeyBytes {
		t.Fatalf("read synthetic child key = %d bytes, %v; want %d bytes", len(key), err, sqlcipher.RequiredKeyBytes)
	}
	defer wipe(key)
	ctx := context.Background()
	journal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	protector := &fullForgetSyntheticKeyProtector{ownerSID: "synthetic-full-forget-owner", key: key}
	storage, err := newSQLCipherFullForgetStorage(&Opener{ownerSID: protector.ownerSID, protector: protector}, root, journal, false)
	if err != nil {
		t.Fatal(err)
	}
	coordinator, err := newFullForgetCoordinator(storage, newSyntheticFullForgetApprovalAuthority(), journal, false)
	if err != nil {
		t.Fatal(err)
	}
	review, err := coordinator.Review(ctx, fullForgetCrashOperationID, fullForgetCrashOwnerSessionID, targetID)
	if err != nil {
		t.Fatalf("Review(child process) = %+v, %v; want exact synthetic active and backup scope", review, err)
	}
	approvalAuthority := coordinator.approvals.(*syntheticFullForgetApprovalAuthority)
	confirmation := FullForgetConfirmation{
		Review: review, OwnerSessionID: fullForgetCrashOwnerSessionID,
		ApprovalID: approvalAuthority.issue(fullForgetCrashOwnerSessionID, review.ActionSHA256), ConfirmExactScope: true,
	}
	storage.fault = func(boundary string) error {
		if boundary == "after-backup-data-publish" {
			os.Exit(fullForgetCrashChildExitCode)
		}
		return nil
	}
	if _, err := coordinator.Confirm(ctx, confirmation); err != nil {
		t.Fatalf("Confirm(child process) = %v; want process to exit at the injected durable checkpoint", err)
	}
	t.Fatal("Confirm(child process) returned without reaching the abrupt-exit checkpoint")
}

func TestSQLCipherFullForgetRewritesExactBackupItemsAndReconcilesInterruptedPairPublish(t *testing.T) {
	ctx := context.Background()
	fixture := newSQLCipherFullForgetFixture(t)
	journal, err := newFileRestoreJournalOperations(fixture.root)
	if err != nil {
		t.Fatal(err)
	}
	protector := &fullForgetSyntheticKeyProtector{ownerSID: "synthetic-full-forget-owner", key: fixture.key}
	opener := &Opener{ownerSID: protector.ownerSID, protector: protector}
	storage, err := newSQLCipherFullForgetStorage(opener, fixture.root, journal, false)
	if err != nil {
		t.Fatal(err)
	}
	storage.now = func() time.Time { return time.Date(2026, time.November, 18, 17, 30, 0, 0, time.UTC) }
	coordinator, err := newFullForgetCoordinator(storage, newSyntheticFullForgetApprovalAuthority(), journal, false)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := inspectFullForgetWithSharedLease(t, ctx, journal, storage, fixture.targetID)
	if err != nil {
		t.Fatalf("InspectFullForget(initial) = %+v, %v; want complete SQLCipher-backed inventory", initial, err)
	}
	if !initial.InventoryComplete || len(initial.Backups) != 2 || !initial.ActiveItem.Present || initial.StoreID == "" {
		t.Fatalf("initial full-forget snapshot = %+v; want active target and two verified backups", initial)
	}
	if initial.Backups[0].TargetItem.SHA256 == initial.Backups[1].TargetItem.SHA256 {
		t.Fatalf("backup target digests = %s and %s; want distinct historical and current versions", initial.Backups[0].TargetItem.SHA256, initial.Backups[1].TargetItem.SHA256)
	}

	const operationID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const ownerSessionID = "synthetic-owner-session-full-forget"
	review, err := coordinator.Review(ctx, operationID, ownerSessionID, fixture.targetID)
	if err != nil || review.StoreID != initial.StoreID || review.StoreRevision != initial.StoreRevision ||
		review.ItemSHA256 != initial.ActiveItem.SHA256 || review.BackupCount != len(initial.Backups) {
		t.Fatalf("Review() = %+v, %v; want exact active row and complete backup scope", review, err)
	}
	authority := coordinator.approvals.(*syntheticFullForgetApprovalAuthority)
	approvalID := authority.issue(ownerSessionID, review.ActionSHA256)
	confirmation := FullForgetConfirmation{
		Review: review, OwnerSessionID: ownerSessionID, ApprovalID: approvalID, ConfirmExactScope: true,
	}
	injected := errors.New("synthetic interruption after backup data replacement")
	interrupted := false
	storage.fault = func(boundary string) error {
		if boundary == "after-backup-data-publish" && !interrupted {
			interrupted = true
			return injected
		}
		return nil
	}
	if _, err := coordinator.Confirm(ctx, confirmation); !errors.Is(err, injected) || !interrupted {
		t.Fatalf("Confirm(interrupted SQLCipher pair publish) error = %v, hook_fired=%t; want the exact injected interruption", err, interrupted)
	}
	if authority.consumeCount != 1 {
		t.Fatalf("owner approval consumed %d times before reconciliation; want once", authority.consumeCount)
	}
	if err := requireNoPendingFullForget(ctx, fixture.root); !errors.Is(err, ErrFullForgetPending) {
		t.Fatalf("pending-operation gate after interrupted backup rewrite = %v; want pending", err)
	}

	restartedJournal, err := newFileRestoreJournalOperations(fixture.root)
	if err != nil {
		t.Fatal(err)
	}
	restartedStorage, err := newSQLCipherFullForgetStorage(opener, fixture.root, restartedJournal, false)
	if err != nil {
		t.Fatal(err)
	}
	restartedStorage.now = storage.now
	restarted, err := newFullForgetCoordinator(restartedStorage, authority, restartedJournal, false)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := restarted.Resume(ctx, operationID)
	if err != nil {
		t.Fatalf("Resume(after SQLCipher pair interruption) = %+v, %v", receipt, err)
	}
	if !receipt.ActiveItemAbsent || !receipt.TargetAbsentFromEveryBackup || !receipt.InventoryComplete ||
		receipt.BackupCopiesReviewed != 2 || receipt.BackupCopiesRewritten != 2 || receipt.SecureErasure ||
		receipt.RollbackProtection || receipt.IndependentFreshnessQualified || authority.consumeCount != 1 {
		t.Fatalf("completion receipt = %+v, approval_consumes=%d; want exact logical scope, explicit non-claims, one-use approval", receipt, authority.consumeCount)
	}

	final, err := inspectFullForgetWithSharedLease(t, ctx, restartedJournal, restartedStorage, fixture.targetID)
	if err != nil || !final.InventoryComplete || final.StoreID != initial.StoreID || final.StoreRevision != initial.StoreRevision+1 ||
		final.ActiveItem.Present || len(final.Backups) != len(initial.Backups) {
		t.Fatalf("InspectFullForget(final) = %+v, %v; want complete inventory, same store/backup identities, active target absent", final, err)
	}
	finalByID := make(map[string]FullForgetBackupObservation, len(final.Backups))
	for _, backup := range final.Backups {
		if backup.TargetItem.Present {
			t.Errorf("final backup %s still contains target %+v", backup.Backup.BackupID, backup.TargetItem)
		}
		finalByID[backup.Backup.BackupID] = backup
	}
	for _, original := range initial.Backups {
		current, ok := finalByID[original.Backup.BackupID]
		if !ok || current.Backup.BackupID != original.Backup.BackupID || !current.Backup.CreatedAt.Equal(original.Backup.CreatedAt) ||
			current.Backup.ReceiptID == original.Backup.ReceiptID || current.Backup.SHA256 == original.Backup.SHA256 {
			t.Errorf("backup identity after rewrite = %+v, present=%t; want same backup ID/time and new SQLCipher/receipt digest", current.Backup, ok)
		}
	}
	operation, exists, err := readFullForgetOperationRecord(ctx, fixture.root, false)
	if err != nil || !exists || operation.State != "complete" {
		t.Fatalf("durable full-forget operation = %+v, exists=%t, error=%v; want complete operation receipt", operation, exists, err)
	}
	for _, progress := range operation.Backups {
		if progress.ReceiptLineageID != progress.Original.ReceiptID || len(progress.ReceiptLineageID) != 64 {
			t.Errorf("backup %s receipt lineage = %q; want the exact original 64-character receipt identity %q", progress.Original.BackupID, progress.ReceiptLineageID, progress.Original.ReceiptID)
		}
	}
	assertFullForgetBackupRows(t, fixture, final, fixture.targetID)
}

func TestFullForgetBlocksRestoreCoordinatorWhileOperationIsPending(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	journal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	storage := newSyntheticFullForgetStorage()
	itemSHA256 := syntheticFullForgetDigest("pending synthetic item")
	storage.activeItem = FullForgetItemObservation{Present: true, Version: 1, SHA256: itemSHA256}
	storage.backups = []syntheticFullForgetBackup{
		newSyntheticFullForgetBackup("77777777777777777777777777777777", true, itemSHA256, "unrelated sibling"),
	}
	approvals := newSyntheticFullForgetApprovalAuthority()
	fullForget, err := newFullForgetCoordinator(storage, approvals, journal, false)
	if err != nil {
		t.Fatal(err)
	}
	const operationID = "dddddddddddddddddddddddddddddddd"
	const ownerSessionID = "synthetic-owner-session-pending-gate"
	review, err := fullForget.Review(ctx, operationID, ownerSessionID, "synthetic-pending-item")
	if err != nil {
		t.Fatalf("Review() = %+v, %v", review, err)
	}
	approvalID := approvals.issue(ownerSessionID, review.ActionSHA256)
	fullForget.fault = func(boundary string) error {
		if boundary == "after-active-removed" {
			return errors.New("synthetic interruption before backup rewrite")
		}
		return nil
	}
	if _, err := fullForget.Confirm(ctx, FullForgetConfirmation{
		Review: review, OwnerSessionID: ownerSessionID, ApprovalID: approvalID, ConfirmExactScope: true,
	}); err == nil {
		t.Fatal("Confirm(interrupted) succeeded; want an incomplete pending operation")
	}
	if err := journal.requireNoPendingFullForget(ctx); !errors.Is(err, ErrFullForgetPending) {
		t.Fatalf("journal pending full-forget guard = %v; want ErrFullForgetPending", err)
	}

	fixture := newRestoreFixture(t)
	fixture.deps.Journal = journal
	restore := NewRestoreTransactionCoordinator(fixture.deps)
	if _, err := restore.Activate(ctx, fixture.request); !errors.Is(err, ErrFullForgetPending) {
		t.Fatalf("RestoreTransactionCoordinator.Activate(pending full-forget) = %v; want ErrFullForgetPending", err)
	}
	if _, err := restore.Recover(ctx); !errors.Is(err, ErrFullForgetPending) {
		t.Fatalf("RestoreTransactionCoordinator.Recover(pending full-forget) = %v; want ErrFullForgetPending", err)
	}
	if fixture.files.exchangeCalls != 0 || fixture.journal.writeCalls != 0 || fixture.checkpoints.freshCalls != 0 || fixture.approvals.consumeCalls != 0 {
		t.Fatalf("restore crossed pending full-forget boundary: exchange=%d journal-write=%d checkpoint=%d approval=%d",
			fixture.files.exchangeCalls, fixture.journal.writeCalls, fixture.checkpoints.freshCalls, fixture.approvals.consumeCalls)
	}
}

func TestSQLCipherFullForgetRewritesImmutableGenerationsAndResumesAfterPointerPublish(t *testing.T) {
	testSQLCipherFullForgetRewritesImmutableGenerationsAndResumes(t, "after-generation-pointer-publish")
}

func TestSQLCipherFullForgetRewritesImmutableGenerationsAndResumesBeforePointerPublish(t *testing.T) {
	testSQLCipherFullForgetRewritesImmutableGenerationsAndResumes(t, "before-generation-pointer-publish")
}

func testSQLCipherFullForgetRewritesImmutableGenerationsAndResumes(t *testing.T, interruptionBoundary string) {
	ctx := context.Background()
	fixture := newSQLCipherFullForgetFixture(t)
	journal, err := newFileRestoreJournalOperations(fixture.root)
	if err != nil {
		t.Fatal(err)
	}
	exchange, err := newFileRestoreExchangeOperations(fixture.root, journal, nil)
	if err != nil {
		t.Fatal(err)
	}
	databasePath := filepath.Join(fixture.vaultRoot, databaseFileName)
	databaseSHA256, _, err := hashRestoreExchangeFile(databasePath, maxRestoreExchangeFileBytes)
	if err != nil {
		t.Fatalf("hash synthetic SQLCipher active database before generation seed: %v", err)
	}
	keyPath := filepath.Join(fixture.vaultRoot, keyFileName)
	keySHA256, _, err := hashRestoreExchangeFile(keyPath, restoreExchangeKeyEnvelopeLimit)
	if err != nil {
		t.Fatalf("hash synthetic active key envelope: %v", err)
	}
	if err := exchange.SeedInitialActive(ctx, RestoreVaultState{
		VaultID: "synthetic-full-forget-vault", SHA256: databaseSHA256,
		KeyEnvelopeSHA256: keySHA256, DeletionSequence: 1,
	}); err != nil {
		t.Fatalf("SeedInitialActive(actual immutable SQLCipher generation): %v", err)
	}
	const retainedSlotID = "33333333333333333333333333333333"
	const historicalBackupID = "11111111111111111111111111111111"
	historicalPath := filepath.Join(fixture.backupDirectory, localBackupFileName(
		time.Date(2026, time.November, 18, 10, 0, 0, 0, time.UTC), historicalBackupID,
	))
	quarantineDirectory := filepath.Join(fixture.vaultRoot, restoreQuarantineDirectoryName)
	if err := os.Mkdir(quarantineDirectory, 0o700); err != nil {
		t.Fatalf("create synthetic restore quarantine directory: %v", err)
	}
	quarantinePath := filepath.Join(quarantineDirectory, restoreExchangeCandidatePrefix+retainedSlotID+".db")
	historicalSHA256, historicalBytes, err := hashRestoreExchangeFile(historicalPath, maxRestoreExchangeFileBytes)
	if err != nil {
		t.Fatalf("hash synthetic historical backup = %s bytes=%d error=%v", historicalSHA256, historicalBytes, err)
	}
	historicalBytesForFixture, err := os.ReadFile(historicalPath)
	if err != nil || int64(len(historicalBytesForFixture)) != historicalBytes {
		t.Fatalf("read exact synthetic historical backup = %d bytes, expected %d, error=%v", len(historicalBytesForFixture), historicalBytes, err)
	}
	if err := os.WriteFile(quarantinePath, historicalBytesForFixture, 0o600); err != nil {
		t.Fatal(err)
	}
	wipe(historicalBytesForFixture)
	if err := exchange.RegisterQuarantinedCandidate(ctx, retainedSlotID, RestoreCandidateState{
		VaultID: "synthetic-full-forget-vault", BackupID: historicalBackupID,
		SHA256: historicalSHA256, KeyEnvelopeSHA256: keySHA256, DeletionSequence: 1,
	}); err != nil {
		t.Fatalf("RegisterQuarantinedCandidate(synthetic retained generation): %v", err)
	}
	protector := &fullForgetSyntheticKeyProtector{ownerSID: "synthetic-full-forget-owner", key: fixture.key}
	storage, err := newSQLCipherFullForgetStorage(&Opener{ownerSID: protector.ownerSID, protector: protector}, fixture.root, journal, false)
	if err != nil {
		t.Fatal(err)
	}
	coordinator, err := newFullForgetCoordinator(storage, newSyntheticFullForgetApprovalAuthority(), journal, false)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := inspectFullForgetWithSharedLease(t, ctx, journal, storage, fixture.targetID)
	if err != nil || !initial.InventoryComplete || len(initial.RetainedGenerations) != 1 || !initial.RetainedGenerations[0].TargetItem.Present {
		t.Fatalf("InspectFullForget(immutable generation) = %+v, %v; want complete target-bearing retained generation", initial, err)
	}
	const operationID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const ownerSessionID = "synthetic-owner-session-immutable-full-forget"
	review, err := coordinator.Review(ctx, operationID, ownerSessionID, fixture.targetID)
	if err != nil || review.RetainedGenerationCount != 1 || review.RetainedGenerationTargetCount != 1 {
		t.Fatalf("Review(immutable generation) = %+v, %v; want one reviewed and target-bearing retained generation", review, err)
	}
	authority := coordinator.approvals.(*syntheticFullForgetApprovalAuthority)
	confirmation := FullForgetConfirmation{
		Review: review, OwnerSessionID: ownerSessionID,
		ApprovalID: authority.issue(ownerSessionID, review.ActionSHA256), ConfirmExactScope: true,
	}
	injected := errors.New("synthetic interruption at immutable-generation pointer boundary")
	interrupted := false
	storage.fault = func(boundary string) error {
		if boundary == interruptionBoundary && !interrupted {
			interrupted = true
			return injected
		}
		return nil
	}
	if _, err := coordinator.Confirm(ctx, confirmation); !errors.Is(err, injected) || !interrupted {
		t.Fatalf("Confirm(at %s) = %v, injected=%t; want exact interruption", interruptionBoundary, err, interrupted)
	}
	if authority.consumeCount != 1 {
		t.Fatalf("immutable-generation full-forget approval consumed %d times before resume; want once", authority.consumeCount)
	}
	if err := requireNoPendingFullForget(ctx, fixture.root); !errors.Is(err, ErrFullForgetPending) {
		t.Fatalf("pending immutable-generation full-forget guard = %v; want pending", err)
	}

	restartedJournal, err := newFileRestoreJournalOperations(fixture.root)
	if err != nil {
		t.Fatal(err)
	}
	restartedStorage, err := newSQLCipherFullForgetStorage(&Opener{ownerSID: protector.ownerSID, protector: protector}, fixture.root, restartedJournal, false)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := newFullForgetCoordinator(restartedStorage, authority, restartedJournal, false)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := restarted.Resume(ctx, operationID)
	if err != nil {
		t.Fatalf("Resume(after interruption at %s) = %+v, %v", interruptionBoundary, receipt, err)
	}
	if !receipt.ActiveItemAbsent || !receipt.TargetAbsentFromEveryBackup || !receipt.TargetAbsentFromEveryRetainedGeneration ||
		!receipt.InventoryComplete || receipt.RetainedGenerationsReviewed != 1 || receipt.RetainedGenerationsRewritten != 1 ||
		receipt.BackupCopiesReviewed != 2 || receipt.BackupCopiesRewritten != 2 || receipt.SecureErasure ||
		receipt.RollbackProtection || receipt.IndependentFreshnessQualified || authority.consumeCount != 1 {
		t.Fatalf("immutable-generation completion receipt = %+v, approval_consumes=%d; want complete logical readback with explicit non-claims", receipt, authority.consumeCount)
	}
	final, err := inspectFullForgetWithSharedLease(t, ctx, restartedJournal, restartedStorage, fixture.targetID)
	if err != nil || !final.InventoryComplete || final.StoreRevision != initial.StoreRevision+1 ||
		final.ActiveItem.Present || len(final.RetainedGenerations) != 1 || final.RetainedGenerations[0].TargetItem.Present ||
		final.RetainedGenerations[0].Generation.GenerationID == initial.RetainedGenerations[0].Generation.GenerationID {
		t.Fatalf("InspectFullForget(final immutable generations) = %+v, %v; want rewritten target-free retained generation", final, err)
	}
	assertFullForgetBackupRows(t, fixture, final, fixture.targetID)
}

type sqlCipherFullForgetFixture struct {
	root            string
	vaultRoot       string
	backupDirectory string
	targetID        string
	siblingID       string
	key             []byte
	siblingDigests  map[string]string
}

func newSQLCipherFullForgetFixture(t *testing.T) sqlCipherFullForgetFixture {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	vaultRoot := filepath.Join(root, vaultDirectoryName)
	backupDirectory := filepath.Join(vaultRoot, backupDirectoryName)
	if err := os.Mkdir(vaultRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(backupDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{0x6b}, sqlcipher.RequiredKeyBytes)
	connector, err := sqlcipher.NewConnector(filepath.Join(vaultRoot, databaseFileName), key)
	if err != nil {
		t.Fatal(err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatal(err)
	}
	target, revision, err := store.Create(ctx, 0, agentcontext.ContinuityInput{
		Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic target before forget", Body: "Synthetic historical target content.", Topic: "full-forget-target",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sibling, revision, err := store.Create(ctx, revision, agentcontext.ContinuityInput{
		Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic sibling retained", Body: "This unrelated synthetic row must remain byte-identical logically.", Topic: "full-forget-sibling",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	base, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	createdAtOne := time.Date(2026, time.November, 18, 10, 0, 0, 0, time.UTC)
	const backupOneID = "11111111111111111111111111111111"
	backupOne, err := createLocalBackupSnapshot(ctx, connector, backupDirectory, backupOneID, createdAtOne, maxLocalBackupBytes)
	if err != nil {
		t.Fatalf("createLocalBackupSnapshot(historical): %v", err)
	}
	backupOne = persistSyntheticBackupReceipt(t, backupDirectory, backupOne, 0, 0)
	_, revision, err = store.Revise(ctx, base.StoreID, revision, target.ID, agentcontext.ContinuityVersionInput{
		Title: "Synthetic current target", Body: "Synthetic current target version to remove.", Topic: "full-forget-target",
	})
	if err != nil {
		t.Fatal(err)
	}
	createdAtTwo := time.Date(2026, time.November, 18, 11, 0, 0, 0, time.UTC)
	const backupTwoID = "22222222222222222222222222222222"
	backupTwo, err := createLocalBackupSnapshot(ctx, connector, backupDirectory, backupTwoID, createdAtTwo, maxLocalBackupBytes)
	if err != nil {
		t.Fatalf("createLocalBackupSnapshot(current): %v", err)
	}
	backupTwo = persistSyntheticBackupReceipt(t, backupDirectory, backupTwo, 1, backupOne.SizeBytes)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := connector.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writeKeyEnvelope(filepath.Join(vaultRoot, keyFileName), key); err != nil {
		t.Fatal(err)
	}
	if err := ensureNormalDirectory(vaultRoot); err != nil {
		t.Fatal(err)
	}
	activeConnector, err := sqlcipher.OpenReadOnlyConnector(filepath.Join(vaultRoot, databaseFileName), key)
	if err != nil {
		t.Fatal(err)
	}
	siblingDigests := make(map[string]string, 2)
	for _, backup := range []LocalBackupMetadata{backupOne, backupTwo} {
		path := filepath.Join(backupDirectory, localBackupFileName(backup.CreatedAt, backup.ID))
		readConnector, openErr := activeConnector.OpenEncryptedSnapshot(path)
		if openErr != nil {
			t.Fatal(openErr)
		}
		snapshot, readErr := inspectFullForgetDatabase(ctx, readConnector)
		closeErr := readConnector.Close()
		if err := errors.Join(readErr, closeErr); err != nil {
			t.Fatal(err)
		}
		_, count, digestErr := digestContinuitySiblings(snapshot.Items, target.ID)
		if digestErr != nil || count != 1 {
			t.Fatalf("digestContinuitySiblings(%s) count=%d error=%v; want one synthetic sibling", backup.ID, count, digestErr)
		}
		var siblingItem privatepersonal.ContinuityItemDigest
		for _, item := range snapshot.Items {
			if item.ID == sibling.ID {
				siblingItem = item
			}
		}
		if siblingItem.ID == "" {
			t.Fatalf("backup %s lacks synthetic sibling %s", backup.ID, sibling.ID)
		}
		siblingDigests[backup.ID] = siblingItem.SHA256
	}
	if err := activeConnector.Close(); err != nil {
		t.Fatal(err)
	}
	for _, item := range []LocalBackupMetadata{backupOne, backupTwo} {
		if item.Receipt == nil || len(item.Receipt.ReceiptID) != 64 || !validateLocalBackupReceipt(*item.Receipt) {
			t.Fatalf("backup %s receipt = %+v; want valid exact 64-character SHA-256 receipt", item.ID, item.Receipt)
		}
	}
	fixtureKey := append([]byte(nil), key...)
	wipe(key)
	t.Cleanup(func() { wipe(fixtureKey) })
	return sqlCipherFullForgetFixture{
		root: root, vaultRoot: vaultRoot, backupDirectory: backupDirectory,
		targetID: target.ID, siblingID: sibling.ID, key: fixtureKey, siblingDigests: siblingDigests,
	}
}

func inspectFullForgetWithSharedLease(
	t *testing.T,
	ctx context.Context,
	journal *fileRestoreJournalOperations,
	storage FullForgetStorage,
	itemID string,
) (FullForgetStorageSnapshot, error) {
	t.Helper()
	release, err := journal.acquireSharedLease(ctx)
	if err != nil {
		return FullForgetStorageSnapshot{}, err
	}
	snapshot, inspectErr := storage.InspectFullForget(ctx, itemID)
	return snapshot, errors.Join(inspectErr, release())
}

func assertFullForgetBackupRows(t *testing.T, fixture sqlCipherFullForgetFixture, final FullForgetStorageSnapshot, targetID string) {
	t.Helper()
	for _, backup := range final.Backups {
		path := filepath.Join(fixture.backupDirectory, localBackupFileName(backup.Backup.CreatedAt, backup.Backup.BackupID))
		connector, err := sqlcipher.OpenReadOnlyConnector(path, fixture.key)
		if err != nil {
			t.Fatalf("OpenReadOnlyConnector(%s) = %v", backup.Backup.BackupID, err)
		}
		snapshot, readErr := inspectFullForgetDatabase(context.Background(), connector)
		closeErr := connector.Close()
		if err := errors.Join(readErr, closeErr); err != nil {
			t.Fatalf("InspectContinuityDigestSnapshot(%s) = %v", backup.Backup.BackupID, err)
		}
		if findDigestPresent(snapshot.Items, targetID) {
			t.Errorf("SQLCipher backup %s still contains target item %s", backup.Backup.BackupID, targetID)
		}
		sibling, present := findContinuityDigest(snapshot.Items, fixture.siblingID)
		if !present || sibling.SHA256 != fixture.siblingDigests[backup.Backup.BackupID] {
			t.Errorf("SQLCipher backup %s sibling digest = %+v, present=%t; want original sibling digest %s", backup.Backup.BackupID, sibling, present, fixture.siblingDigests[backup.Backup.BackupID])
		}
	}
}

type fullForgetSyntheticKeyProtector struct {
	ownerSID string
	key      []byte
}

func (protector *fullForgetSyntheticKeyProtector) ProtectForOwner(_ context.Context, ownerSID string, key []byte) ([]byte, error) {
	if protector == nil || ownerSID != protector.ownerSID || !bytes.Equal(key, protector.key) {
		return nil, privatepersonal.ErrLocked
	}
	return append([]byte(nil), key...), nil
}

func (protector *fullForgetSyntheticKeyProtector) UnprotectForOwner(_ context.Context, ownerSID string, blob []byte) ([]byte, error) {
	if protector == nil || ownerSID != protector.ownerSID || !bytes.Equal(blob, protector.key) {
		return nil, privatepersonal.ErrLocked
	}
	return append([]byte(nil), blob...), nil
}
