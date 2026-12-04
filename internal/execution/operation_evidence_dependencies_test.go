package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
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

func TestListSyntheticOperationEvidenceDependenciesRejectsMissingPendingDraftEvidence(t *testing.T) {
	ledger := seedSyntheticExecutionLedger(t, "", "")
	ctx := context.Background()
	input := testDraftInput()
	reserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant",
		PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve pending synthetic draft: %v", err)
	}
	before, err := ledger.ListSyntheticOperationEvidenceDependencies(ctx, 1)
	if err != nil || len(before.References) != 1 || before.References[0].OperationID != reserved.OperationID {
		t.Fatalf("dependency snapshot before corruption = (%+v, %v), want one exact pending draft", before, err)
	}
	if _, err := ledger.db.ExecContext(ctx, `DELETE FROM operation_evidence WHERE operation_id=?`, reserved.OperationID); err != nil {
		t.Fatalf("remove synthetic pending draft evidence fixture: %v", err)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified {
		t.Fatalf("receipt chain after pending evidence loss = (%+v, %v), want intact chain without approval proof", verification, err)
	}
	if snapshot, err := ledger.ListSyntheticOperationEvidenceDependencies(ctx, 1); !errors.Is(err, ErrExecutionReceiptIntegrity) || len(snapshot.References) != 0 {
		t.Fatalf("dependency snapshot after pending evidence loss = (%+v, %v), want integrity denial and no impact references", snapshot, err)
	}
}

func TestListSyntheticOperationEvidenceDependenciesRejectsPartialPendingDraftEvidenceAfterReopen(t *testing.T) {
	ledger := seedSyntheticExecutionLedger(t, "", "")
	ctx := context.Background()
	content := []byte("Synthetic agreement evidence supports the draft.")
	sourceDigest := sha256.Sum256(content)
	sourceSHA := hex.EncodeToString(sourceDigest[:])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var spanCreatedAt string
	if err := ledger.db.QueryRowContext(ctx, `SELECT created_at FROM source_spans WHERE span_id='spn_synthetic'`).Scan(&spanCreatedAt); err != nil {
		t.Fatalf("read existing synthetic span timestamp: %v", err)
	}
	for _, item := range []struct{ id, predicate, value string }{
		{"ast_secondary", "Service category", "Synthetic service"},
		{"ast_replacement", "Delivery window", "Synthetic period"},
	} {
		assertion := SyntheticSessionAssertion{
			AssertionID: item.id, Version: 1, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
			Predicate: item.predicate, Value: item.value, ValidFrom: "2026-01-01",
			OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_synthetic", SpanStartByte: 0,
			SpanEndByte: len(content), SpanQuote: string(content), SpanCreatedAt: spanCreatedAt,
			SourceID: "src_synthetic", SourceSHA256: sourceSHA, RecordedAt: now,
		}
		if _, err := ledger.ImportSyntheticSessionAssertions(ctx, "src_synthetic", []SyntheticSessionAssertion{assertion}, true); err != nil {
			t.Fatalf("import %s: %v", item.id, err)
		}
	}
	reserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: testDraftInput(), AccountIdentity: "paypal-sandbox:synthetic-merchant",
		PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence:               []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}, {AssertionID: "ast_secondary", Version: 1}},
		SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve two-evidence synthetic draft: %v", err)
	}
	path := ledger.path
	if err := ledger.Close(); err != nil {
		t.Fatalf("close synthetic ledger before evidence integrity check: %v", err)
	}
	reopened, err := openSyntheticLedger(path)
	if err != nil {
		t.Fatalf("reopen synthetic ledger: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	before, err := reopened.ListSyntheticOperationEvidenceDependencies(ctx, 10)
	if err != nil || len(before.References) != 2 {
		t.Fatalf("complete two-row dependency snapshot = (%+v, %v), want two rows", before, err)
	}
	if _, err := reopened.db.ExecContext(ctx, `DELETE FROM operation_evidence WHERE operation_id=? AND assertion_id='ast_secondary'`, reserved.OperationID); err != nil {
		t.Fatalf("remove one reserved evidence row: %v", err)
	}
	if snapshot, err := reopened.ListSyntheticOperationEvidenceDependencies(ctx, 10); !errors.Is(err, ErrExecutionReceiptIntegrity) || len(snapshot.References) != 0 {
		t.Fatalf("one surviving evidence row = (%+v, %v), want integrity denial without partial impact", snapshot, err)
	}
	if _, err := reopened.LoadSyntheticPayPalDraftReview(ctx, reserved.OperationID); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("pending draft review after one evidence row was lost = %v, want integrity denial before approval", err)
	}
	if _, err := reopened.db.ExecContext(ctx, `INSERT INTO operation_evidence(operation_id, assertion_id, assertion_version) VALUES (?, 'ast_secondary', 1)`, reserved.OperationID); err != nil {
		t.Fatalf("restore reserved evidence row: %v", err)
	}
	if _, err := reopened.db.ExecContext(ctx, `UPDATE operation_evidence SET assertion_id='ast_replacement' WHERE operation_id=? AND assertion_id='ast_secondary'`, reserved.OperationID); err != nil {
		t.Fatalf("replace one reserved evidence row: %v", err)
	}
	if snapshot, err := reopened.ListSyntheticOperationEvidenceDependencies(ctx, 10); !errors.Is(err, ErrExecutionReceiptIntegrity) || len(snapshot.References) != 0 {
		t.Fatalf("one replaced evidence row = (%+v, %v), want integrity denial without changed impact", snapshot, err)
	}
	if _, err := reopened.db.ExecContext(ctx, `UPDATE operation_evidence SET assertion_id='ast_secondary' WHERE operation_id=? AND assertion_id='ast_replacement'`, reserved.OperationID); err != nil {
		t.Fatalf("restore original evidence identity: %v", err)
	}
	if snapshot, err := reopened.ListSyntheticOperationEvidenceDependencies(ctx, 10); err != nil || len(snapshot.References) != 2 {
		t.Fatalf("restored two-row impact = (%+v, %v), want complete control", snapshot, err)
	}
	newer := testDraftInput()
	newer.OperationID = "op_ffffffffffffffffffffffffffffffff"
	if _, err := reopened.reserveDraft(ctx, draftReservation{
		Input: newer, AccountIdentity: "paypal-sandbox:synthetic-merchant",
		PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	}); err != nil {
		t.Fatalf("reserve newer independent draft: %v", err)
	}
	if snapshot, err := reopened.ListSyntheticOperationEvidenceDependencies(ctx, 1); err != nil || !snapshot.Truncated ||
		len(snapshot.References) != 1 || snapshot.References[0].OperationID != newer.OperationID {
		t.Fatalf("bounded impact before older evidence corruption = (%+v, %v), want newer row and explicit truncation", snapshot, err)
	}
	beforeCounts := executionActivityRowCounts(t, reopened)
	if _, err := reopened.db.ExecContext(ctx, `UPDATE operation_evidence SET assertion_id='ast_replacement' WHERE operation_id=? AND assertion_id='ast_secondary'`, reserved.OperationID); err != nil {
		t.Fatalf("replace one evidence row in older draft outside the bounded result: %v", err)
	}
	if snapshot, err := reopened.ListSyntheticOperationEvidenceDependencies(ctx, 1); !errors.Is(err, ErrExecutionReceiptIntegrity) || len(snapshot.References) != 0 {
		t.Fatalf("older substituted evidence beyond result limit = (%+v, %v), want integrity denial without partial impact", snapshot, err)
	}
	if _, err := reopened.LoadSyntheticPayPalDraftReview(ctx, reserved.OperationID); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("older pending draft review after one evidence row was replaced = %v, want integrity denial before approval", err)
	}
	if afterCounts := executionActivityRowCounts(t, reopened); afterCounts != beforeCounts {
		t.Fatalf("failed bounded impact/review changed approval/provider rows: before=%v after=%v", beforeCounts, afterCounts)
	}
}

func TestListSyntheticOperationEvidenceDependenciesRejectsHiddenApprovedEvidenceRow(t *testing.T) {
	ledger := seedSyntheticExecutionLedger(t, "", "")
	ctx := context.Background()
	content := []byte("Synthetic agreement evidence supports the draft.")
	sourceDigest := sha256.Sum256(content)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var spanCreatedAt string
	if err := ledger.db.QueryRowContext(ctx, `SELECT created_at FROM source_spans WHERE span_id='spn_synthetic'`).Scan(&spanCreatedAt); err != nil {
		t.Fatalf("read synthetic source span timestamp: %v", err)
	}
	secondary := SyntheticSessionAssertion{
		AssertionID: "ast_secondary", Version: 1, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Service category", Value: "Synthetic service", ValidFrom: "2026-01-01",
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_synthetic", SpanStartByte: 0,
		SpanEndByte: len(content), SpanQuote: string(content), SpanCreatedAt: spanCreatedAt,
		SourceID: "src_synthetic", SourceSHA256: hex.EncodeToString(sourceDigest[:]), RecordedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionAssertions(ctx, "src_synthetic", []SyntheticSessionAssertion{secondary}, true); err != nil {
		t.Fatalf("import second synthetic assertion: %v", err)
	}
	reserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: testDraftInput(), AccountIdentity: "paypal-sandbox:synthetic-merchant",
		PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence:               []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}, {AssertionID: "ast_secondary", Version: 1}},
		SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve two-evidence synthetic draft: %v", err)
	}
	proof, err := syntheticDraftOwnerProof(ctx, ledger, reserved.OperationID)
	if err != nil {
		t.Fatalf("create synthetic owner proof: %v", err)
	}
	if _, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, reserved.OperationID, time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator); err != nil {
		t.Fatalf("approve two-evidence synthetic draft: %v", err)
	}
	before, err := ledger.ListSyntheticOperationEvidenceDependencies(ctx, 10)
	if err != nil || before.Truncated || len(before.References) != 2 {
		t.Fatalf("complete approved evidence snapshot = (%+v, %v), want two references", before, err)
	}
	beforeCounts := executionActivityRowCounts(t, ledger)
	if beforeCounts[1] != 1 || beforeCounts[2] != 0 || beforeCounts[3] != 0 || beforeCounts[4] != 0 {
		t.Fatalf("synthetic approved fixture rows = %v, want one approval and zero provider attempts, observations, or receipts", beforeCounts)
	}
	if _, err := ledger.db.ExecContext(ctx, `INSERT INTO deletion_manifests(manifest_id, manifest_sha256, created_at) VALUES ('manifest_synthetic_hidden_assertion', ?, ?)`, strings.Repeat("a", 64), now); err != nil {
		t.Fatalf("insert synthetic deletion manifest: %v", err)
	}
	if _, err := ledger.db.ExecContext(ctx, `INSERT INTO tombstones(tombstone_id, manifest_id, entity_type, entity_id, disposition, reason_sha256, recorded_at)
		VALUES ('tombstone_synthetic_hidden_assertion', 'manifest_synthetic_hidden_assertion', 'assertion', 'ast_secondary', 'hidden', ?, ?)`, strings.Repeat("b", 64), now); err != nil {
		t.Fatalf("hide one approved evidence row: %v", err)
	}
	path := ledger.path
	if err := ledger.Close(); err != nil {
		t.Fatalf("close synthetic ledger before hidden-evidence read: %v", err)
	}
	reopened, err := openSyntheticLedger(path)
	if err != nil {
		t.Fatalf("reopen synthetic ledger with one hidden evidence row: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	verification, err := reopened.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified {
		t.Fatalf("history after one hidden evidence row = (%+v, %v), want intact retained history", verification, err)
	}
	if snapshot, err := reopened.ListSyntheticOperationEvidenceDependencies(ctx, 10); !errors.Is(err, ErrExecutionReceiptIntegrity) || len(snapshot.References) != 0 {
		t.Fatalf("one hidden approved evidence row = (%+v, %v), want integrity denial without partial impact", snapshot, err)
	}
	if afterCounts := executionActivityRowCounts(t, reopened); afterCounts != beforeCounts {
		t.Fatalf("failed impact read changed approval or provider rows: before=%v after=%v", beforeCounts, afterCounts)
	}
	var authorization, execution string
	if err := reopened.db.QueryRowContext(ctx, `SELECT authorization_status, execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).Scan(&authorization, &execution); err != nil {
		t.Fatalf("read approved draft after failed impact read: %v", err)
	}
	if authorization != "approved" || execution != "pending" {
		t.Fatalf("failed impact read changed draft state to %s/%s, want approved/pending", authorization, execution)
	}
}

func TestListSyntheticOperationEvidenceDependenciesReportsTruncation(t *testing.T) {
	ledger, _, _ := prepareApprovedSyntheticDraft(t)
	const secondOperationID = "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	input := testDraftInput()
	input.OperationID = secondOperationID
	if _, err := ledger.reserveDraft(context.Background(), draftReservation{
		Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant",
		PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	}); err != nil {
		t.Fatalf("reserve second synthetic operation fixture: %v", err)
	}

	snapshot, err := ledger.ListSyntheticOperationEvidenceDependencies(context.Background(), 1)
	if err != nil {
		t.Fatalf("ListSyntheticOperationEvidenceDependencies(limit=1): %v", err)
	}
	if !snapshot.ReadOnly || !snapshot.Truncated || snapshot.Limit != 1 || len(snapshot.References) != 1 {
		t.Fatalf("dependency snapshot = %#v, want one visible reference plus an incomplete marker", snapshot)
	}
}
