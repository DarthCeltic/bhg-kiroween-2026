//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFullForgetGuardRequiresExactJournalAndCompletionReceipt(t *testing.T) {
	t.Run("missing operation journal is allowed", func(t *testing.T) {
		root := newFullForgetGuardTestRoot(t)
		if err := requireNoPendingFullForget(context.Background(), root); err != nil {
			t.Fatalf("requireNoPendingFullForget() error = %v", err)
		}
	})

	t.Run("uncommitted journal stage blocks backup and restore", func(t *testing.T) {
		root := newFullForgetGuardTestRoot(t)
		if err := os.WriteFile(fullForgetStagePath(root), []byte("synthetic staged journal"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := requireNoPendingFullForget(context.Background(), root); !errors.Is(err, ErrFullForgetJournalInvalid) {
			t.Fatalf("requireNoPendingFullForget() error = %v, want ErrFullForgetJournalInvalid", err)
		}
	})

	t.Run("prepared operation blocks backup and restore", func(t *testing.T) {
		root := newFullForgetGuardTestRoot(t)
		record, _ := newFullForgetGuardTestRecord(t, false)
		writeFullForgetGuardTestRecord(t, root, record)
		if err := requireNoPendingFullForget(context.Background(), root); !errors.Is(err, ErrFullForgetPending) {
			t.Fatalf("requireNoPendingFullForget() error = %v, want ErrFullForgetPending", err)
		}
	})

	t.Run("corrupt operation journal fails closed", func(t *testing.T) {
		root := newFullForgetGuardTestRoot(t)
		if err := os.WriteFile(fullForgetRecordPath(root), []byte(`{"unknown":true}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := requireNoPendingFullForget(context.Background(), root); !errors.Is(err, ErrFullForgetJournalInvalid) {
			t.Fatalf("requireNoPendingFullForget() error = %v, want ErrFullForgetJournalInvalid", err)
		}
	})

	t.Run("legacy v2 journal requires owner inventory reverification", func(t *testing.T) {
		root := newFullForgetGuardTestRoot(t)
		record, _ := newFullForgetGuardTestRecord(t, true)
		record.Version = legacyFullForgetRecordVersion
		record.InventorySHA256After = ""
		writeFullForgetGuardTestRecord(t, root, record)
		before, err := os.ReadFile(fullForgetRecordPath(root))
		if err != nil {
			t.Fatal(err)
		}
		if err := requireNoPendingFullForget(context.Background(), root); !errors.Is(err, ErrFullForgetJournalReverificationRequired) {
			t.Fatalf("requireNoPendingFullForget() error = %v, want ErrFullForgetJournalReverificationRequired", err)
		}
		if _, _, err := readFullForgetOperationRecord(context.Background(), root, true); !errors.Is(err, ErrFullForgetJournalReverificationRequired) {
			t.Fatalf("readFullForgetOperationRecord(v2) error = %v, want ErrFullForgetJournalReverificationRequired", err)
		}
		after, err := os.ReadFile(fullForgetRecordPath(root))
		if err != nil || string(after) != string(before) {
			t.Fatalf("legacy v2 journal bytes changed during fail-closed reads: before=%q after=%q err=%v", before, after, err)
		}
	})

	t.Run("legacy v2 staged journal is not published", func(t *testing.T) {
		root := newFullForgetGuardTestRoot(t)
		record, _ := newFullForgetGuardTestRecord(t, false)
		record.Version = legacyFullForgetRecordVersion
		writeFullForgetGuardTestRecord(t, root, record)
		encoded, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fullForgetStagePath(root), encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := recoverFullForgetStage(context.Background(), root); !errors.Is(err, ErrFullForgetJournalReverificationRequired) {
			t.Fatalf("recoverFullForgetStage(v2) error = %v, want ErrFullForgetJournalReverificationRequired", err)
		}
		if _, err := os.Stat(fullForgetStagePath(root)); err != nil {
			t.Fatalf("legacy v2 stage was removed or published: %v", err)
		}
	})

	t.Run("complete journal rejects a receipt bound to another item", func(t *testing.T) {
		root := newFullForgetGuardTestRoot(t)
		record, receipt := newFullForgetGuardTestRecord(t, true)
		receipt.ItemID = "synthetic-other-item"
		receipt.ReceiptSHA256 = fullForgetCompletionReceiptDigest(receipt)
		record.ReceiptSHA256 = receipt.ReceiptSHA256
		record.IntegritySHA256 = fullForgetRecordDigest(record)
		writeFullForgetGuardTestRecord(t, root, record)
		writeFullForgetGuardTestReceipt(t, root, receipt)
		if err := requireNoPendingFullForget(context.Background(), root); !errors.Is(err, ErrFullForgetJournalInvalid) {
			t.Fatalf("requireNoPendingFullForget() error = %v, want ErrFullForgetJournalInvalid", err)
		}
	})

	t.Run("complete journal requires its matching receipt", func(t *testing.T) {
		root := newFullForgetGuardTestRoot(t)
		record, _ := newFullForgetGuardTestRecord(t, true)
		writeFullForgetGuardTestRecord(t, root, record)
		if err := requireNoPendingFullForget(context.Background(), root); !errors.Is(err, ErrFullForgetJournalInvalid) {
			t.Fatalf("requireNoPendingFullForget() error = %v, want ErrFullForgetJournalInvalid", err)
		}
	})

	t.Run("complete journal rejects a backup marked rewritten without new artifact digests", func(t *testing.T) {
		root := newFullForgetGuardTestRoot(t)
		record, receipt := newFullForgetGuardTestRecord(t, true)
		record.Backups = append([]fullForgetBackupProgress(nil), record.Backups...)
		record.Backups[0].Current = record.Backups[0].Original
		record.IntegritySHA256 = fullForgetRecordDigest(record)
		writeFullForgetGuardTestRecord(t, root, record)
		writeFullForgetGuardTestReceipt(t, root, receipt)
		if err := requireNoPendingFullForget(context.Background(), root); !errors.Is(err, ErrFullForgetJournalInvalid) {
			t.Fatalf("requireNoPendingFullForget() error = %v, want ErrFullForgetJournalInvalid", err)
		}
	})

	t.Run("complete journal binds the verified final inventory digest", func(t *testing.T) {
		root := newFullForgetGuardTestRoot(t)
		record, receipt := newFullForgetGuardTestRecord(t, true)
		record.InventorySHA256After = strings.Repeat("6", 64)
		record.IntegritySHA256 = fullForgetRecordDigest(record)
		writeFullForgetGuardTestRecord(t, root, record)
		writeFullForgetGuardTestReceipt(t, root, receipt)
		if err := requireNoPendingFullForget(context.Background(), root); !errors.Is(err, ErrFullForgetJournalInvalid) {
			t.Fatalf("requireNoPendingFullForget() error = %v, want ErrFullForgetJournalInvalid", err)
		}
	})

	t.Run("matching completion receipt allows storage operations", func(t *testing.T) {
		root := newFullForgetGuardTestRoot(t)
		record, receipt := newFullForgetGuardTestRecord(t, true)
		writeFullForgetGuardTestRecord(t, root, record)
		writeFullForgetGuardTestReceipt(t, root, receipt)
		if err := requireNoPendingFullForget(context.Background(), root); err != nil {
			t.Fatalf("requireNoPendingFullForget() error = %v", err)
		}
	})
}

func newFullForgetGuardTestRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "protected-state")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

func newFullForgetGuardTestRecord(t *testing.T, complete bool) (fullForgetOperationRecord, FullForgetCompletionReceipt) {
	t.Helper()
	review := FullForgetReview{
		OperationID: strings.Repeat("1", 32), OwnerSessionSHA256: strings.Repeat("2", 64), StoreID: "synthetic-store",
		StoreRevision: 7, ItemID: "synthetic-item", ItemVersion: 1, ItemSHA256: strings.Repeat("3", 64),
		InventorySHA256: strings.Repeat("4", 64), BackupCount: 2, Scope: fullForgetScope,
	}
	review.ActionSHA256 = fullForgetActionDigest(review)
	createdAt := time.Date(2026, time.November, 20, 14, 0, 0, 0, time.UTC)
	originalRewritten := FullForgetBackupRef{
		BackupID: strings.Repeat("a", 32), CreatedAt: createdAt, SizeBytes: 1024, SHA256: strings.Repeat("a", 64),
		ReceiptID: strings.Repeat("b", 64), ReceiptSHA256: strings.Repeat("c", 64), EngineVersion: "synthetic-sqlcipher-4",
	}
	currentRewritten := originalRewritten
	currentRewritten.SHA256 = strings.Repeat("d", 64)
	currentRewritten.ReceiptID = strings.Repeat("e", 64)
	currentRewritten.ReceiptSHA256 = strings.Repeat("f", 64)
	untouched := FullForgetBackupRef{
		BackupID: strings.Repeat("1", 32), CreatedAt: createdAt.Add(-time.Hour), SizeBytes: 2048, SHA256: strings.Repeat("1", 64),
		ReceiptID: strings.Repeat("2", 64), ReceiptSHA256: strings.Repeat("3", 64), EngineVersion: "synthetic-sqlcipher-4",
	}
	record := fullForgetOperationRecord{
		Version: fullForgetRecordVersion, State: "prepared", Review: review, ApprovalID: "synthetic-approval",
		Backups: []fullForgetBackupProgress{
			{Original: originalRewritten, Current: originalRewritten, ReceiptLineageID: originalRewritten.ReceiptID},
			{Original: untouched, Current: untouched, ReceiptLineageID: untouched.ReceiptID},
		},
	}
	if !complete {
		record.IntegritySHA256 = fullForgetRecordDigest(record)
		return record, FullForgetCompletionReceipt{}
	}

	completedAt := time.Date(2026, time.November, 20, 15, 0, 0, 0, time.UTC)
	receipt := FullForgetCompletionReceipt{
		Version: fullForgetRecordVersion, OperationID: review.OperationID, Scope: review.Scope, StoreID: review.StoreID,
		StoreRevisionBefore: review.StoreRevision, StoreRevisionAfter: review.StoreRevision + 1, ItemID: review.ItemID,
		ItemSHA256: review.ItemSHA256, InventorySHA256Before: review.InventorySHA256, InventorySHA256After: strings.Repeat("5", 64),
		BackupCopiesReviewed: 2, BackupCopiesRewritten: 1,
		ActiveItemAbsent: true, TargetAbsentFromEveryBackup: true, TargetAbsentFromEveryRetainedGeneration: true,
		InventoryComplete: true, CompletedAt: completedAt,
	}
	receipt.ReceiptSHA256 = fullForgetCompletionReceiptDigest(receipt)
	record.State = "complete"
	record.ActiveRemoved = true
	record.ActiveRevisionAfter = receipt.StoreRevisionAfter
	record.Backups[0] = fullForgetBackupProgress{
		Original: originalRewritten, Current: currentRewritten, TargetWasPresent: true, TargetAbsent: true,
		ReadbackVerified: true, ReceiptLineageID: originalRewritten.ReceiptID,
	}
	record.Backups[1].TargetAbsent = true
	record.Backups[1].ReadbackVerified = true
	record.InventorySHA256After = receipt.InventorySHA256After
	record.CompletedAt = completedAt
	record.ReceiptSHA256 = receipt.ReceiptSHA256
	record.IntegritySHA256 = fullForgetRecordDigest(record)
	return record, receipt
}

func writeFullForgetGuardTestRecord(t *testing.T, root string, record fullForgetOperationRecord) {
	t.Helper()
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullForgetRecordPath(root), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeFullForgetGuardTestReceipt(t *testing.T, root string, receipt FullForgetCompletionReceipt) {
	t.Helper()
	encoded, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".bhg-full-forget-receipt-"+receipt.OperationID+".json")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
}
