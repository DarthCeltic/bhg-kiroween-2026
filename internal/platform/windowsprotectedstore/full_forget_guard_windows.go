//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

// fullForgetReceiptMatchesRecord binds guard release to the exact reviewed
// scope, rewritten-copy counts, and final inventory digest in the v3 journal.
func fullForgetReceiptMatchesRecord(record fullForgetOperationRecord, receipt FullForgetCompletionReceipt) bool {
	if record.State != "complete" || receipt.OperationID != record.Review.OperationID || receipt.Scope != record.Review.Scope ||
		receipt.StoreID != record.Review.StoreID || receipt.StoreRevisionBefore != record.Review.StoreRevision ||
		receipt.StoreRevisionAfter != record.ActiveRevisionAfter || receipt.ItemID != record.Review.ItemID ||
		receipt.ItemSHA256 != record.Review.ItemSHA256 || receipt.InventorySHA256Before != record.Review.InventorySHA256 ||
		receipt.InventorySHA256After != record.InventorySHA256After ||
		receipt.BackupCopiesReviewed != record.Review.BackupCount ||
		receipt.RetainedGenerationsReviewed != record.RetainedGenerationsReviewed ||
		receipt.RetainedGenerationsRewritten != record.RetainedGenerationsRewritten || !receipt.CompletedAt.Equal(record.CompletedAt) {
		return false
	}

	rewrittenBackups := 0
	for _, backup := range record.Backups {
		if backup.TargetWasPresent && backup.TargetAbsent && backup.ReadbackVerified {
			rewrittenBackups++
		}
	}
	if receipt.BackupCopiesRewritten != rewrittenBackups {
		return false
	}
	if rewrittenBackups+record.RetainedGenerationsRewritten == 0 {
		return receipt.InventorySHA256After == receipt.InventorySHA256Before
	}
	return receipt.InventorySHA256After != receipt.InventorySHA256Before
}
