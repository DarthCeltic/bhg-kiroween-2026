package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestListSyntheticOperationEvidenceDependenciesIsBoundedReadOnlyAndRedacted(t *testing.T) {
	ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
	before := executionActivityRowCounts(t, ledger)

	snapshot, err := ledger.ListSyntheticOperationEvidenceDependencies(context.Background(), 1)
	if err != nil {
		t.Fatalf("ListSyntheticOperationEvidenceDependencies(): %v", err)
	}
	if !snapshot.ReadOnly || snapshot.Truncated || snapshot.Limit != 1 || len(snapshot.References) != 1 {
		t.Fatalf("dependency snapshot = %#v, want one complete read-only reference", snapshot)
	}
	reference := snapshot.References[0]
	if reference.OperationID != reserved.OperationID || reference.AuthorizationStatus != "approved" || reference.ExecutionStatus != "pending" ||
		reference.AssertionID != "ast_synthetic" || reference.AssertionVersion != 1 || reference.SourceID != "src_synthetic" {
		t.Fatalf("dependency reference = %#v, want the exact persisted synthetic operation and source binding", reference)
	}
	sourceDigest := sha256.Sum256([]byte("Synthetic agreement evidence supports the draft."))
	if reference.SourceSHA256 != hex.EncodeToString(sourceDigest[:]) {
		t.Fatalf("source digest = %q, want the persisted source digest", reference.SourceSHA256)
	}
	after := executionActivityRowCounts(t, ledger)
	if before != after {
		t.Fatalf("read-only dependency query changed execution rows: before=%v after=%v", before, after)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal redacted dependency snapshot: %v", err)
	}
	for _, forbidden := range []string{"canonical_payload", "paypal-sandbox:synthetic-merchant", "jamie@example.test", "quote_text", "Synthetic agreement evidence"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("dependency snapshot exposed %q: %s", forbidden, encoded)
		}
	}
}

func TestListSyntheticOperationEvidenceDependenciesRefusesQuarantineAndUnavailability(t *testing.T) {
	ledger, err := openSyntheticLedger(t.TempDir() + "/execution.db")
	if err != nil {
		t.Fatalf("open synthetic ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	if _, err := ledger.db.Exec("UPDATE runtime_state SET restore_quarantined=1 WHERE id=1"); err != nil {
		t.Fatalf("quarantine synthetic ledger: %v", err)
	}
	if _, err := ledger.ListSyntheticOperationEvidenceDependencies(context.Background(), 1); !errors.Is(err, ErrLedgerQuarantined) {
		t.Fatalf("ListSyntheticOperationEvidenceDependencies(quarantined) error = %v, want ErrLedgerQuarantined", err)
	}
	var unavailable *Ledger
	if _, err := unavailable.ListSyntheticOperationEvidenceDependencies(context.Background(), 1); !errors.Is(err, ErrLedgerUnavailable) {
		t.Fatalf("ListSyntheticOperationEvidenceDependencies(nil) error = %v, want ErrLedgerUnavailable", err)
	}
}

func TestListSyntheticOperationEvidenceDependenciesReportsTruncation(t *testing.T) {
	ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
	const secondOperationID = "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, err := ledger.db.Exec(`INSERT INTO operations (
		operation_id, operation_type, canonical_payload, payload_sha256, policy_id, policy_version,
		environment, account_identity, currency_code, currency_exponent, total_minor,
		authorization_status, execution_status, created_at, updated_at, synthetic_only_confirmed
	) SELECT ?, operation_type, canonical_payload, payload_sha256, policy_id, policy_version,
		environment, account_identity, currency_code, currency_exponent, total_minor,
		'pending', 'draft', created_at, updated_at, synthetic_only_confirmed
	FROM operations WHERE operation_id=?`, secondOperationID, reserved.OperationID); err != nil {
		t.Fatalf("insert second synthetic operation fixture: %v", err)
	}
	if _, err := ledger.db.Exec(`INSERT INTO operation_evidence(operation_id, assertion_id, assertion_version)
		SELECT ?, assertion_id, assertion_version FROM operation_evidence WHERE operation_id=?`, secondOperationID, reserved.OperationID); err != nil {
		t.Fatalf("insert second operation evidence fixture: %v", err)
	}

	snapshot, err := ledger.ListSyntheticOperationEvidenceDependencies(context.Background(), 1)
	if err != nil {
		t.Fatalf("ListSyntheticOperationEvidenceDependencies(limit=1): %v", err)
	}
	if !snapshot.ReadOnly || !snapshot.Truncated || snapshot.Limit != 1 || len(snapshot.References) != 1 {
		t.Fatalf("dependency snapshot = %#v, want one visible reference plus an incomplete marker", snapshot)
	}
}
