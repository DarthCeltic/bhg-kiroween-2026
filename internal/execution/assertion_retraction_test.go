package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"
)

func TestSyntheticAssertionRetractionInvalidatesOnlyDependentApprovalAndBlocksReuse(t *testing.T) {
	ctx := context.Background()
	ledger, affected, affectedApproval := prepareApprovedSyntheticDraft(t)

	// Keep an independently approved operation as a control. It has a different
	// project/agreement/assertion and must stay current after the exact retraction.
	unrelatedText := []byte("Synthetic unrelated agreement supports USD 150 per hour.")
	unrelatedDigest := sha256.Sum256(unrelatedText)
	unrelatedSHA := hex.EncodeToString(unrelatedDigest[:])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	unrelatedSource := SyntheticSessionSource{
		SourceID: "src_retraction_unrelated", Filename: "unrelated-agreement.txt", ContentType: "text/plain; charset=utf-8",
		Content: unrelatedText, ByteLength: len(unrelatedText), SHA256: unrelatedSHA,
		ProjectID: "project-unrelated-retraction", AgreementID: "agreement-unrelated-retraction", CreatedAt: now,
	}
	unrelatedAssertion := SyntheticSessionAssertion{
		AssertionID: "ast_retraction_unrelated", Version: 1, ProjectID: unrelatedSource.ProjectID, AgreementID: unrelatedSource.AgreementID,
		Predicate: "Hourly rate", Value: "150 USD per hour", ValidFrom: "2026-01-01", OwnerValidation: "accepted_by_owner",
		EvidenceSpanID: "spn_retraction_unrelated", SpanStartByte: 0, SpanEndByte: len(unrelatedText), SpanQuote: string(unrelatedText),
		SpanCreatedAt: now, SourceID: unrelatedSource.SourceID, SourceSHA256: unrelatedSHA, RecordedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, unrelatedSource, []SyntheticSessionAssertion{unrelatedAssertion}, "extracted", true); err != nil {
		t.Fatalf("import unrelated synthetic evidence: %v", err)
	}
	unrelatedInput := testDraftInput()
	unrelatedOperationID, err := newExecutionID("op")
	if err != nil {
		t.Fatalf("allocate unrelated operation ID: %v", err)
	}
	unrelatedInput.OperationID = unrelatedOperationID
	unrelatedReserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: unrelatedInput, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: unrelatedAssertion.AssertionID, Version: unrelatedAssertion.Version}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve unrelated synthetic draft: %v", err)
	}
	unrelatedProof, err := syntheticDraftOwnerProof(ctx, ledger, unrelatedReserved.OperationID)
	if err != nil {
		t.Fatalf("create unrelated exact owner proof: %v", err)
	}
	unrelatedApproval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, unrelatedReserved.OperationID, time.Now().UTC().Add(5*time.Minute), unrelatedProof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve unrelated synthetic draft: %v", err)
	}
	pendingInput := testDraftInput()
	pendingOperationID, err := newExecutionID("op")
	if err != nil {
		t.Fatalf("allocate pending dependent operation ID: %v", err)
	}
	pendingInput.OperationID = pendingOperationID
	pendingDependent, err := ledger.reserveDraft(ctx, draftReservation{
		Input: pendingInput, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve pending operation citing target assertion: %v", err)
	}

	const sourceText = "Synthetic agreement evidence supports the draft."
	sourceDigest := sha256.Sum256([]byte(sourceText))
	result, err := ledger.RecordSyntheticAssertionRetractionIntent(ctx, SyntheticAssertionRetractionIntent{
		AssertionID: "ast_synthetic", Version: 1, SourceID: "src_synthetic", SourceSHA256: hex.EncodeToString(sourceDigest[:]),
	})
	if err != nil || !result.Tracked || len(result.InvalidatedOperationIDs) != 1 || result.InvalidatedOperationIDs[0] != affected.OperationID ||
		len(result.InvalidatedApprovalIDs) != 1 || result.InvalidatedApprovalIDs[0] != affectedApproval.ApprovalID {
		t.Fatalf("record exact assertion retraction = %+v, %v; want only the dependent operation and approval invalidated", result, err)
	}
	stale, err := ledger.ReadExactActionApprovalReadiness(ctx, affected.OperationID)
	if err != nil || stale.Status != "stale" || stale.Current || stale.ApprovalID != affectedApproval.ApprovalID || stale.ProviderWritesEnabled {
		t.Fatalf("dependent approval readiness after retraction = %+v, %v; want exact approval stale and writes closed", stale, err)
	}
	current, err := ledger.ReadExactActionApprovalReadiness(ctx, unrelatedReserved.OperationID)
	if err != nil || current.Status != "current" || !current.Current || current.ApprovalID != unrelatedApproval.ApprovalID {
		t.Fatalf("unrelated approval readiness after retraction = %+v, %v; want unchanged current approval", current, err)
	}
	if _, err := ledger.LoadSyntheticPayPalDraftReview(ctx, pendingDependent.OperationID); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("load pending draft review after assertion retraction = %v; want fail-closed denial before a fresh approval", err)
	}
	if _, err := syntheticDraftOwnerProof(ctx, ledger, pendingDependent.OperationID); !errors.Is(err, ErrDraftEvidenceStale) {
		t.Fatalf("create fresh owner proof for pending draft after assertion retraction = %v; want stale-evidence denial", err)
	}

	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: affected.Payload}
	if _, err := ledger.dispatchDraft(ctx, creator, affectedApproval.ApprovalID, affectedApproval.Nonce, affected.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatch exact draft after retraction = %v; want stale approval rejection before adapter entry", err)
	}
	if creator.calls != 0 {
		t.Fatalf("provider fake calls after assertion retraction = %d; want zero", creator.calls)
	}

	newInput := testDraftInput()
	newOperationID, err := newExecutionID("op")
	if err != nil {
		t.Fatalf("allocate retraction-replay operation ID: %v", err)
	}
	newInput.OperationID = newOperationID
	if _, err := ledger.reserveDraft(ctx, draftReservation{
		Input: newInput, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	}); !errors.Is(err, ErrDraftEvidenceStale) {
		t.Fatalf("reserve fresh operation with retracted assertion = %v; want evidence-stale denial", err)
	}

	replay, err := ledger.RecordSyntheticAssertionRetractionIntent(ctx, SyntheticAssertionRetractionIntent{
		AssertionID: "ast_synthetic", Version: 1, SourceID: "src_synthetic", SourceSHA256: hex.EncodeToString(sourceDigest[:]),
	})
	if err != nil || !replay.Tracked || len(replay.InvalidatedOperationIDs) != 0 || len(replay.InvalidatedApprovalIDs) != 0 {
		t.Fatalf("replay exact assertion retraction = %+v, %v; want idempotent event with no repeated invalidation", replay, err)
	}
	var retractionEvents, invalidationEvents int
	if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM history_events WHERE event_kind=? AND entity_id=?`,
		assertionRetractionEventKind, assertionRetractionEntityID("ast_synthetic", 1)).Scan(&retractionEvents); err != nil {
		t.Fatalf("count exact assertion retraction events: %v", err)
	}
	if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM history_events WHERE event_kind=? AND entity_id=?`,
		"approval.invalidated_stale_evidence.assertion_retracted", affectedApproval.ApprovalID).Scan(&invalidationEvents); err != nil {
		t.Fatalf("count exact approval invalidation events: %v", err)
	}
	if retractionEvents != 1 || invalidationEvents != 1 {
		t.Fatalf("retraction/invalidation history events = %d/%d; want exactly one of each", retractionEvents, invalidationEvents)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 2 || verification.ReceiptsChecked != 0 {
		t.Fatalf("verify retraction receipt chain = %+v, %v; want two retained approvals and no provider receipt", verification, err)
	}
}

func TestSyntheticAssertionRetractionLedgerFailureRollsBackAndKeepsApprovalCurrent(t *testing.T) {
	ctx := context.Background()
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	const sourceText = "Synthetic agreement evidence supports the draft."
	sourceDigest := sha256.Sum256([]byte(sourceText))
	if _, err := ledger.db.ExecContext(ctx, `CREATE TRIGGER reject_assertion_retraction_invalidation
		BEFORE INSERT ON history_events WHEN NEW.event_kind LIKE 'approval.invalidated_stale_evidence.%'
		BEGIN SELECT RAISE(ABORT, 'synthetic invalidation write failure'); END`); err != nil {
		t.Fatalf("install synthetic invalidation failure: %v", err)
	}
	if _, err := ledger.RecordSyntheticAssertionRetractionIntent(ctx, SyntheticAssertionRetractionIntent{
		AssertionID: "ast_synthetic", Version: 1, SourceID: "src_synthetic", SourceSHA256: hex.EncodeToString(sourceDigest[:]),
	}); err == nil {
		t.Fatal("RecordSyntheticAssertionRetractionIntent succeeded despite the invalidation history write failure")
	}
	var retractionEvents, invalidationEvents int
	if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM history_events WHERE event_kind=?`, assertionRetractionEventKind).Scan(&retractionEvents); err != nil {
		t.Fatalf("count retraction events after rollback: %v", err)
	}
	if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM history_events WHERE event_kind=? AND entity_id=?`,
		"approval.invalidated_stale_evidence.assertion_retracted", approval.ApprovalID).Scan(&invalidationEvents); err != nil {
		t.Fatalf("count approval invalidations after rollback: %v", err)
	}
	if retractionEvents != 0 || invalidationEvents != 0 {
		t.Fatalf("retraction/invalidation events after failed transaction = %d/%d; want 0/0", retractionEvents, invalidationEvents)
	}
	readiness, err := ledger.ReadExactActionApprovalReadiness(ctx, reserved.OperationID)
	if err != nil || readiness.Status != "current" || !readiness.Current || readiness.ApprovalID != approval.ApprovalID {
		t.Fatalf("approval readiness after failed retraction transaction = %+v, %v; want unchanged current approval", readiness, err)
	}
	if _, err := ledger.db.ExecContext(ctx, `DROP TRIGGER reject_assertion_retraction_invalidation`); err != nil {
		t.Fatalf("remove synthetic invalidation failure: %v", err)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 1 {
		t.Fatalf("verify receipt history after failed retraction = %+v, %v; want unchanged valid history", verification, err)
	}
}
