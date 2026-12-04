//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestFullForgetCoordinatorResumesExactItemAcrossActiveAndManagedBackupCopies(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	journal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	storage := newSyntheticFullForgetStorage()
	itemDigest := syntheticFullForgetDigest("synthetic target payload")
	storage.activeItem = FullForgetItemObservation{Present: true, Version: 3, SHA256: itemDigest}
	storage.backups = []syntheticFullForgetBackup{
		newSyntheticFullForgetBackup("11111111111111111111111111111111", true, itemDigest, "sibling-a"),
		newSyntheticFullForgetBackup("22222222222222222222222222222222", true, syntheticFullForgetDigest("older synthetic target"), "sibling-b"),
		newSyntheticFullForgetBackup("33333333333333333333333333333333", false, "", "sibling-c"),
	}
	ownerSessionID := "synthetic-owner-session-01"
	operationID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	authority := newSyntheticFullForgetApprovalAuthority()
	coordinator, err := newFullForgetCoordinator(storage, authority, journal, false)
	if err != nil {
		t.Fatal(err)
	}
	coordinator.now = func() time.Time { return time.Date(2026, time.November, 18, 16, 0, 0, 0, time.UTC) }
	review, err := coordinator.Review(ctx, operationID, ownerSessionID, "synthetic-continuity-item-01")
	if err != nil {
		t.Fatalf("Review() = %+v, %v; want complete exact synthetic scope", review, err)
	}
	if review.BackupCount != 3 || review.StoreRevision != 7 || !isLocalBackupSHA256(review.InventorySHA256) ||
		!isLocalBackupSHA256(review.ItemSHA256) || review.Scope != fullForgetScope {
		t.Fatalf("review = %+v; want active identity/revision, exact item digest and all three backup refs bound", review)
	}
	approvalID := authority.issue(ownerSessionID, review.ActionSHA256)
	confirmation := FullForgetConfirmation{Review: review, OwnerSessionID: ownerSessionID, ApprovalID: approvalID, ConfirmExactScope: true}
	injected := errors.New("synthetic interruption after active readback")
	coordinator.fault = func(boundary string) error {
		if boundary == "after-active-removed" {
			return injected
		}
		return nil
	}
	if _, err := coordinator.Confirm(ctx, confirmation); !errors.Is(err, injected) {
		t.Fatalf("Confirm() interruption error = %v; want injected interruption after durable active-removal record", err)
	}
	if err := requireNoPendingFullForget(ctx, root); !errors.Is(err, ErrFullForgetPending) {
		t.Fatalf("backup/restore gate with pending full-forget = %v; want blocked", err)
	}
	if storage.activeItem.Present || storage.revision != 8 || authority.consumeCount != 1 {
		t.Fatalf("state after interrupted first phase: active=%+v revision=%d approval_consumes=%d; want active absent, revision 8, exactly one consume", storage.activeItem, storage.revision, authority.consumeCount)
	}
	if !storage.backups[0].target.Present || !storage.backups[1].target.Present || storage.backups[2].target.Present {
		t.Fatalf("backup target states after active-only interruption = %+v/%+v/%+v; want original state preserved until resume", storage.backups[0].target, storage.backups[1].target, storage.backups[2].target)
	}

	reopenedJournal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := newFullForgetCoordinator(storage, authority, reopenedJournal, false)
	if err != nil {
		t.Fatal(err)
	}
	reopened.now = coordinator.now
	verifiedInterruption := errors.New("synthetic interruption after final inventory journaled")
	reopened.fault = func(boundary string) error {
		if boundary == "after-verified" {
			return verifiedInterruption
		}
		return nil
	}
	if _, err := reopened.Resume(ctx, operationID); !errors.Is(err, verifiedInterruption) {
		t.Fatalf("Resume() interruption after verified inventory = %v; want injected interruption before receipt publication", err)
	}
	verifiedRecord, exists, err := readFullForgetOperationRecord(ctx, root, false)
	if err != nil || !exists || verifiedRecord.State != "verified" || !isLocalBackupSHA256(verifiedRecord.InventorySHA256After) || verifiedRecord.ReceiptSHA256 != "" {
		t.Fatalf("journal at verified interruption = %+v exists=%t err=%v; want durable after-digest before completion receipt", verifiedRecord, exists, err)
	}
	reopened.fault = nil
	receipt, err := reopened.Resume(ctx, operationID)
	if err != nil {
		t.Fatalf("Resume() after coordinator reopen = %+v, %v", receipt, err)
	}
	if verifiedRecord.InventorySHA256After != receipt.InventorySHA256After {
		t.Fatalf("verified journal after-digest = %q; completion receipt after-digest = %q; want exact binding", verifiedRecord.InventorySHA256After, receipt.InventorySHA256After)
	}
	if receipt.Scope != fullForgetScope || receipt.StoreRevisionBefore != 7 || receipt.StoreRevisionAfter != 8 ||
		receipt.BackupCopiesReviewed != 3 || receipt.BackupCopiesRewritten != 2 || !receipt.ActiveItemAbsent ||
		!receipt.TargetAbsentFromEveryBackup || !receipt.InventoryComplete || receipt.ExternalCopiesAffected ||
		receipt.SecureErasure || receipt.RollbackProtection || receipt.IndependentFreshnessQualified ||
		!isLocalBackupSHA256(receipt.ReceiptSHA256) {
		t.Fatalf("completion receipt = %+v; want narrow verified logical scope and explicit non-claims", receipt)
	}
	if len(storage.backups) != 3 {
		t.Fatalf("managed backup count after scoped forget = %d; want all unrelated backup containers retained", len(storage.backups))
	}
	for _, backup := range storage.backups {
		if backup.target.Present || len(backup.siblings) != 1 || backup.siblings[0] == "" {
			t.Fatalf("backup %s target/sibling state = %+v/%v; want target absent and unrelated sibling retained", backup.ref.BackupID, backup.target, backup.siblings)
		}
	}
	operation, exists, err := readFullForgetOperationRecord(ctx, root, true)
	if err != nil || !exists {
		t.Fatalf("read completed operation record = exists:%t err:%v; want durable lineage record", exists, err)
	}
	if operation.Backups[2].TargetWasPresent || operation.Backups[2].ReceiptLineageID != operation.Backups[2].Original.ReceiptID || operation.Backups[2].Current != operation.Backups[2].Original {
		t.Fatalf("initially target-absent backup progress = %+v; want persisted original receipt identity as exact lineage", operation.Backups[2])
	}
	if operation.InventorySHA256After != receipt.InventorySHA256After {
		t.Fatalf("completed journal after-digest = %q; completion receipt after-digest = %q; want exact binding", operation.InventorySHA256After, receipt.InventorySHA256After)
	}
	missingInitialLineage := operation
	missingInitialLineage.Backups = append([]fullForgetBackupProgress(nil), operation.Backups...)
	missingInitialLineage.Backups[2].ReceiptLineageID = ""
	missingInitialLineage.IntegritySHA256 = fullForgetRecordDigest(missingInitialLineage)
	if validFullForgetOperationRecord(missingInitialLineage) {
		t.Fatal("operation record with missing original lineage for an initially target-absent backup was accepted")
	}
	changedRewriteLineage := operation
	changedRewriteLineage.Backups = append([]fullForgetBackupProgress(nil), operation.Backups...)
	changedRewriteLineage.Backups[0].ReceiptLineageID = syntheticFullForgetDigest("wrong persisted lineage")
	changedRewriteLineage.IntegritySHA256 = fullForgetRecordDigest(changedRewriteLineage)
	if validFullForgetOperationRecord(changedRewriteLineage) {
		t.Fatal("operation record with a different valid SHA-256 lineage for a rewritten backup was accepted")
	}
	if authority.consumeCount != 1 {
		t.Fatalf("approval consumed %d times; want one use across restart/resume", authority.consumeCount)
	}
	if err := requireNoPendingFullForget(ctx, root); err != nil {
		t.Fatalf("backup/restore gate after valid completion receipt = %v; want open", err)
	}
	retried, err := reopened.Resume(ctx, operationID)
	if err != nil || retried != receipt || authority.consumeCount != 1 {
		t.Fatalf("idempotent Resume() = %+v, %v consumes=%d; want same durable receipt without another approval", retried, err, authority.consumeCount)
	}
	readback, err := readFullForgetCompletionReceipt(ctx, root, operationID)
	if err != nil || readback != receipt {
		t.Fatalf("persisted completion receipt = %+v, %v; want stable exact receipt", readback, err)
	}
}

func TestFullForgetCoordinatorWithholdsResultForIncompleteOrChangedScope(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	journal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	storage := newSyntheticFullForgetStorage()
	storage.activeItem = FullForgetItemObservation{Present: true, Version: 1, SHA256: syntheticFullForgetDigest("target")}
	storage.backups = []syntheticFullForgetBackup{newSyntheticFullForgetBackup("44444444444444444444444444444444", true, storage.activeItem.SHA256, "sibling")}
	authority := newSyntheticFullForgetApprovalAuthority()
	coordinator, err := newFullForgetCoordinator(storage, authority, journal, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := requireNoPendingFullForget(ctx, root); err != nil {
		t.Fatal(err)
	}
	storage.inventoryComplete = false
	storage.inventoryIssue = "synthetic_unavailable_media"
	if _, err := coordinator.Review(ctx, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "synthetic-owner-02", "synthetic-item-02"); !errors.Is(err, ErrFullForgetInventoryIncomplete) {
		t.Fatalf("Review(incomplete inventory) = %v; want no full-forget review", err)
	}
	if authority.consumeCount != 0 {
		t.Fatalf("approval consumed for incomplete inventory %d times; want zero", authority.consumeCount)
	}
	storage.inventoryComplete = true
	storage.inventoryIssue = ""
	review, err := coordinator.Review(ctx, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "synthetic-owner-02", "synthetic-item-02")
	if err != nil {
		t.Fatal(err)
	}
	approvalID := authority.issue("synthetic-owner-02", review.ActionSHA256)
	storage.backups[0].ref.SHA256 = syntheticFullForgetDigest("backup changed after review")
	confirmation := FullForgetConfirmation{Review: review, OwnerSessionID: "synthetic-owner-02", ApprovalID: approvalID, ConfirmExactScope: true}
	if _, err := coordinator.Confirm(ctx, confirmation); !errors.Is(err, ErrFullForgetConflict) {
		t.Fatalf("Confirm(changed backup digest) = %v; want fail-closed scope conflict", err)
	}
	if authority.consumeCount != 0 || !storage.activeItem.Present || !storage.backups[0].target.Present {
		t.Fatalf("changed scope mutated data/approval: consumes=%d active=%+v target=%+v", authority.consumeCount, storage.activeItem, storage.backups[0].target)
	}
	if _, _, err := readFullForgetOperationRecord(ctx, root, false); err != nil {
		t.Fatalf("operation record after changed-scope refusal: %v", err)
	}
}

func TestFullForgetBackupRefAcceptsExactSHA256ReceiptIdentity(t *testing.T) {
	backup := newSyntheticFullForgetBackup("55555555555555555555555555555555", true,
		syntheticFullForgetDigest("target"), "sibling")
	if len(backup.ref.ReceiptID) != sha256.Size*2 || !validFullForgetBackupRef(backup.ref) {
		t.Fatalf("validFullForgetBackupRef(exact receipt SHA-256) = false for %+v; want the full 64-character receipt identity accepted", backup.ref)
	}
	truncated := backup.ref
	truncated.ReceiptID = truncated.ReceiptID[:32]
	if validFullForgetBackupRef(truncated) {
		t.Fatalf("validFullForgetBackupRef(truncated receipt identity) = true for %q; want refusal", truncated.ReceiptID)
	}
	if _, err := fullForgetInventoryDigest([]FullForgetBackupObservation{{Backup: backup.ref, TargetItem: backup.target}}); err != nil {
		t.Fatalf("fullForgetInventoryDigest(exact receipt SHA-256) = %v; want exact receipt identity bound", err)
	}
}

func TestFullForgetCoordinatorRejectsDifferentBackupReceiptLineage(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	journal, err := newFileRestoreJournalOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	storage := newSyntheticFullForgetStorage()
	storage.activeItem = FullForgetItemObservation{Present: true, Version: 1, SHA256: syntheticFullForgetDigest("target")}
	storage.backups = []syntheticFullForgetBackup{
		newSyntheticFullForgetBackup("66666666666666666666666666666666", true, storage.activeItem.SHA256, "sibling"),
	}
	storage.wrongLineage = true
	authority := newSyntheticFullForgetApprovalAuthority()
	coordinator, err := newFullForgetCoordinator(storage, authority, journal, false)
	if err != nil {
		t.Fatal(err)
	}
	ownerSessionID := "synthetic-owner-session-lineage"
	operationID := "cccccccccccccccccccccccccccccccc"
	review, err := coordinator.Review(ctx, operationID, ownerSessionID, "synthetic-target")
	if err != nil {
		t.Fatal(err)
	}
	approvalID := authority.issue(ownerSessionID, review.ActionSHA256)
	confirmation := FullForgetConfirmation{Review: review, OwnerSessionID: ownerSessionID, ApprovalID: approvalID, ConfirmExactScope: true}
	if _, err := coordinator.Confirm(ctx, confirmation); !errors.Is(err, ErrFullForgetConflict) {
		t.Fatalf("Confirm(wrong backup receipt lineage) = %v; want fail-closed lineage conflict", err)
	}
	if authority.consumeCount != 1 || storage.activeItem.Present || storage.revision != review.StoreRevision+1 || storage.backups[0].target.Present {
		t.Fatalf("state after wrong-lineage adapter result: consumes=%d active=%+v revision=%d backup_target=%+v; want pending after one approval, active readback, and rejected receipt lineage", authority.consumeCount, storage.activeItem, storage.revision, storage.backups[0].target)
	}
	if storage.backups[0].lineageID == storage.backups[0].ref.ReceiptID || len(storage.backups[0].lineageID) != sha256.Size*2 || !isLocalBackupSHA256(storage.backups[0].lineageID) {
		t.Fatalf("synthetic wrong-lineage result is %q with receipt %q; want a different valid 64-character SHA-256 lineage", storage.backups[0].lineageID, storage.backups[0].ref.ReceiptID)
	}
	if _, err := readFullForgetCompletionReceipt(ctx, root, operationID); err == nil {
		t.Fatal("completion receipt exists after wrong backup receipt lineage; want no positive result")
	}
	if err := requireNoPendingFullForget(ctx, root); !errors.Is(err, ErrFullForgetPending) {
		t.Fatalf("requireNoPendingFullForget(after wrong receipt lineage) = %v; want pending fail-closed gate", err)
	}
}

type syntheticFullForgetStorage struct {
	mu                sync.Mutex
	storeID           string
	revision          uint64
	activeItem        FullForgetItemObservation
	backups           []syntheticFullForgetBackup
	inventoryComplete bool
	inventoryIssue    string
	wrongLineage      bool
}

type syntheticFullForgetBackup struct {
	ref           FullForgetBackupRef
	target        FullForgetItemObservation
	siblings      []string
	lastOperation string
	lineageID     string
}

func newSyntheticFullForgetStorage() *syntheticFullForgetStorage {
	return &syntheticFullForgetStorage{storeID: "synthetic-store-full-forget-01", revision: 7, inventoryComplete: true}
}

func newSyntheticFullForgetBackup(id string, targetPresent bool, targetSHA string, sibling string) syntheticFullForgetBackup {
	createdAt := time.Date(2026, time.November, 18, 12, 0, 0, 0, time.UTC)
	baseSHA := syntheticFullForgetDigest("ciphertext:" + id)
	receiptID := syntheticFullForgetDigest("receipt:" + id)
	target := FullForgetItemObservation{}
	if targetPresent {
		target = FullForgetItemObservation{Present: true, Version: 1, SHA256: targetSHA}
	}
	return syntheticFullForgetBackup{
		ref: FullForgetBackupRef{
			BackupID: id, CreatedAt: createdAt, SizeBytes: 4096, SHA256: baseSHA,
			ReceiptID: receiptID, ReceiptSHA256: syntheticFullForgetDigest("receipt-bytes:" + id), EngineVersion: "synthetic SQLCipher fixture",
		},
		target:   target,
		siblings: []string{sibling},
	}
}

func (storage *syntheticFullForgetStorage) InspectFullForget(_ context.Context, itemID string) (FullForgetStorageSnapshot, error) {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	if itemID == "" {
		return FullForgetStorageSnapshot{}, ErrFullForgetInvalid
	}
	backups := make([]FullForgetBackupObservation, 0, len(storage.backups))
	for _, backup := range storage.backups {
		backups = append(backups, FullForgetBackupObservation{Backup: backup.ref, TargetItem: backup.target})
	}
	return FullForgetStorageSnapshot{
		StoreID: storage.storeID, StoreRevision: storage.revision, ActiveItem: storage.activeItem,
		InventoryComplete: storage.inventoryComplete, InventoryIssue: storage.inventoryIssue, Backups: backups,
	}, nil
}

func (storage *syntheticFullForgetStorage) RemoveActiveFullForgetItem(_ context.Context, review FullForgetReview) (FullForgetActiveResult, error) {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	if storage.storeID != review.StoreID {
		return FullForgetActiveResult{}, ErrFullForgetConflict
	}
	if !storage.activeItem.Present && storage.revision == review.StoreRevision+1 {
		return FullForgetActiveResult{StoreID: storage.storeID, StoreRevision: storage.revision, TargetAbsent: true, ReadbackVerified: true}, nil
	}
	if storage.revision != review.StoreRevision || !storage.activeItem.Present || storage.activeItem.Version != review.ItemVersion || storage.activeItem.SHA256 != review.ItemSHA256 {
		return FullForgetActiveResult{}, ErrFullForgetConflict
	}
	storage.activeItem = FullForgetItemObservation{}
	storage.revision++
	return FullForgetActiveResult{StoreID: storage.storeID, StoreRevision: storage.revision, TargetAbsent: true, ReadbackVerified: true}, nil
}

func (storage *syntheticFullForgetStorage) RecoverFullForgetStages(context.Context, string) error {
	return nil
}

func (storage *syntheticFullForgetStorage) EnsureFullForgetBackupTargetAbsent(_ context.Context, operationID string, original FullForgetBackupRef, itemID, targetSHA string) (FullForgetBackupRewriteResult, error) {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	if !validLocalBackupID(operationID) || itemID == "" || !isLocalBackupSHA256(targetSHA) {
		return FullForgetBackupRewriteResult{}, ErrFullForgetInvalid
	}
	for index := range storage.backups {
		backup := &storage.backups[index]
		if backup.ref.BackupID != original.BackupID {
			continue
		}
		if backup.lastOperation == operationID && !backup.target.Present {
			return FullForgetBackupRewriteResult{Backup: backup.ref, TargetAbsent: true, ReadbackVerified: true, ReceiptLineageID: backup.lineageID}, nil
		}
		if backup.ref != original || !storage.inventoryComplete {
			return FullForgetBackupRewriteResult{}, ErrFullForgetConflict
		}
		if backup.target.Present {
			backup.target = FullForgetItemObservation{}
			backup.lastOperation = operationID
			backup.ref.SHA256 = syntheticFullForgetDigest(original.SHA256 + ":" + itemID + ":" + targetSHA)
			backup.ref.ReceiptSHA256 = syntheticFullForgetDigest(original.ReceiptSHA256 + ":" + backup.ref.SHA256)
			backup.ref.ReceiptID = syntheticFullForgetDigest(operationID + ":" + original.BackupID)
			backup.lineageID = original.ReceiptID
			if storage.wrongLineage {
				backup.lineageID = syntheticFullForgetDigest("wrong lineage:" + operationID + ":" + original.BackupID)
			}
			return FullForgetBackupRewriteResult{Backup: backup.ref, TargetAbsent: true, ReadbackVerified: true, ReceiptLineageID: backup.lineageID}, nil
		}
		backup.lastOperation = operationID
		backup.lineageID = backup.ref.ReceiptID
		return FullForgetBackupRewriteResult{Backup: backup.ref, TargetAbsent: true, ReadbackVerified: true, ReceiptLineageID: backup.lineageID}, nil
	}
	return FullForgetBackupRewriteResult{}, ErrFullForgetConflict
}

type syntheticFullForgetApprovalAuthority struct {
	mu           sync.Mutex
	issued       map[string]syntheticFullForgetApproval
	consumeCount int
}

type syntheticFullForgetApproval struct {
	ownerSessionID string
	actionSHA256   string
	consumed       bool
}

func newSyntheticFullForgetApprovalAuthority() *syntheticFullForgetApprovalAuthority {
	return &syntheticFullForgetApprovalAuthority{issued: make(map[string]syntheticFullForgetApproval)}
}

func (authority *syntheticFullForgetApprovalAuthority) issue(ownerSessionID, actionSHA256 string) string {
	approvalID := syntheticFullForgetID(ownerSessionID + ":" + actionSHA256)
	authority.issued[approvalID] = syntheticFullForgetApproval{ownerSessionID: ownerSessionID, actionSHA256: actionSHA256}
	return approvalID
}

func (authority *syntheticFullForgetApprovalAuthority) ConsumeExactFullForgetApproval(_ context.Context, ownerSessionID, approvalID, actionSHA256 string) error {
	authority.mu.Lock()
	defer authority.mu.Unlock()
	approval, ok := authority.issued[approvalID]
	if !ok || approval.consumed || approval.ownerSessionID != ownerSessionID || approval.actionSHA256 != actionSHA256 {
		return ErrFullForgetApproval
	}
	approval.consumed = true
	authority.issued[approvalID] = approval
	authority.consumeCount++
	return nil
}

func syntheticFullForgetDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func syntheticFullForgetID(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:16])
}

var _ FullForgetStorage = (*syntheticFullForgetStorage)(nil)
var _ FullForgetOwnerApprovalAuthority = (*syntheticFullForgetApprovalAuthority)(nil)
