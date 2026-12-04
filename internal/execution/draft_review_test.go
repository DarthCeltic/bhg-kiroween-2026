package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestReserveSyntheticPayPalDraftFreezesExactPreviewWithoutApprovalOrProviderCall(t *testing.T) {
	ledger := seedSyntheticExecutionLedger(t, "", "")
	draft := testDraftInput()
	previewInput := PayPalDraftPreviewInput{
		OperationID: draft.OperationID, InvoiceDate: draft.InvoiceDate, CurrencyCode: draft.CurrencyCode,
		InvoicerGivenName: draft.InvoicerGivenName, InvoicerSurname: draft.InvoicerSurname,
		InvoicerBusinessName: draft.InvoicerBusinessName, InvoicerEmail: draft.InvoicerEmail,
		RecipientGivenName: draft.RecipientGivenName, RecipientSurname: draft.RecipientSurname,
		RecipientEmail: draft.RecipientEmail, Memo: draft.Memo,
		Items: []DraftLineItemPreview{{Name: draft.Items[0].Name, Description: draft.Items[0].Description, Quantity: draft.Items[0].Quantity, UnitAmount: "150.00"}},
	}
	preview, err := BuildPayPalDraftPreview(previewInput)
	if err != nil {
		t.Fatalf("BuildPayPalDraftPreview(synthetic operation): %v", err)
	}
	receipt, err := ledger.reserveSyntheticPayPalDraft(context.Background(), "paypal-sandbox:synthetic-merchant", PayPalDraftReservationRequest{
		Input: previewInput, Evidence: []PayPalDraftEvidenceVersion{{AssertionID: "ast_synthetic", Version: 1}},
		ExpectedPayloadSHA256: preview.PayloadSHA256, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("ReserveSyntheticPayPalDraft(exact preview): %v", err)
	}
	if receipt.OperationID != draft.OperationID || receipt.InvoiceNumber != preview.CandidateInvoiceNo || receipt.PayloadSHA256 != preview.PayloadSHA256 ||
		receipt.AuthorizationStatus != "pending" || receipt.ExecutionStatus != "draft" || !receipt.SyntheticOnlyConfirmed || receipt.ApprovalCreated || receipt.ProviderContacted {
		t.Fatalf("reservation receipt = %#v, want exact local review-only reservation", receipt)
	}
	var payload []byte
	var syntheticOnly, approvals, attempts int
	if err := ledger.db.QueryRow(`SELECT canonical_payload, synthetic_only_confirmed FROM operations WHERE operation_id=?`, receipt.OperationID).Scan(&payload, &syntheticOnly); err != nil {
		t.Fatalf("read reserved synthetic payload: %v", err)
	}
	if string(payload) != string(preview.Payload) || syntheticOnly != 1 {
		t.Fatalf("persisted payload/attestation = %s/%d, want exact preview/1", payload, syntheticOnly)
	}
	if _, err := ledger.db.Exec(`UPDATE operations SET synthetic_only_confirmed=0 WHERE operation_id=?`, receipt.OperationID); err == nil {
		t.Fatal("synthetic-only confirmation was mutable")
	}
	tx, err := ledger.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("begin attestation verification: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifySyntheticDraftReservationAttestation(context.Background(), tx, receipt.OperationID, payload); err != nil {
		t.Fatalf("verify immutable reservation attestation: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approvals WHERE operation_id=?`, receipt.OperationID).Scan(&approvals); err != nil {
		t.Fatalf("count approvals: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, receipt.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count provider attempts: %v", err)
	}
	if approvals != 0 || attempts != 0 {
		t.Fatalf("reservation created approvals/attempts = %d/%d, want 0/0", approvals, attempts)
	}
	review, err := ledger.LoadSyntheticPayPalDraftReview(context.Background(), receipt.OperationID)
	if err != nil {
		t.Fatalf("LoadSyntheticPayPalDraftReview(reserved operation): %v", err)
	}
	action, err := review.OwnerAction()
	if err != nil || action.AccountIdentity != review.AccountReference || action.AccountIdentity == review.accountIdentity ||
		strings.Contains(action.AccountIdentity, "paypal-sandbox:") {
		t.Fatalf("review owner action account = %q (%v); want the redacted reference %q", action.AccountIdentity, err, review.AccountReference)
	}
	if actionDigest, digestErr := action.DigestSHA256(); digestErr != nil || actionDigest == "" {
		t.Fatalf("owner action digest = %q, %v", actionDigest, digestErr)
	}
	if !review.ReadOnly || review.ProviderWritesEnabled || review.CanApprove || review.ApprovalStatus != "not_created" ||
		!review.SyntheticOnlyConfirmed || review.PayloadSHA256 != preview.PayloadSHA256 || string(review.Payload) != string(preview.Payload) ||
		len(review.Evidence) != 1 || review.Evidence[0].AssertionID != "ast_synthetic" || review.Evidence[0].Quote != "Synthetic agreement evidence supports the draft." {
		t.Fatalf("local draft review = %#v, want exact payload, evidence quote, and closed approval", review)
	}
}

func TestLegacyPendingSyntheticReservationWithoutEvidenceSetFailsClosed(t *testing.T) {
	ledger := seedSyntheticExecutionLedger(t, "", "")
	ctx := context.Background()
	input := testDraftInput()
	input.OperationID = "op_cccccccccccccccccccccccccccccccc"
	payload, _, err := marshalPayPalDraft(input)
	if err != nil {
		t.Fatalf("marshal legacy synthetic draft: %v", err)
	}
	payloadDigest := sha256.Sum256(payload)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin legacy reservation fixture: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO operations(
		operation_id, operation_type, canonical_payload, payload_sha256, policy_id, policy_version, environment,
		account_identity, currency_code, currency_exponent, total_minor, authorization_status, execution_status, created_at, updated_at,
		synthetic_only_confirmed
	) VALUES (?, 'invoice.draft.create', ?, ?, 'policy_draft_test', 1, 'sandbox',
		'paypal-sandbox:synthetic-merchant', 'USD', 2, 15000, 'pending', 'draft', ?, ?, 1)`,
		input.OperationID, payload, hex.EncodeToString(payloadDigest[:]), now, now); err != nil {
		t.Fatalf("insert legacy synthetic draft: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO operation_evidence(operation_id, assertion_id, assertion_version)
		VALUES (?, 'ast_synthetic', 1)`, input.OperationID); err != nil {
		t.Fatalf("insert legacy operation evidence: %v", err)
	}
	if _, err := appendLedgerHistory(ctx, tx, "operation.reserved", input.OperationID, syntheticDraftReservationDetailSHA256(payload), now); err != nil {
		t.Fatalf("append legacy payload-only reservation: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit legacy reservation fixture: %v", err)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified {
		t.Fatalf("legacy history chain = (%+v, %v), want valid old history", verification, err)
	}
	if _, err := ledger.LoadSyntheticPayPalDraftReview(ctx, input.OperationID); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("legacy pending draft review = %v, want evidence-set integrity denial", err)
	}
	if _, err := ledger.ListSyntheticOperationEvidenceDependencies(ctx, 10); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("legacy pending impact read = %v, want evidence-set integrity denial", err)
	}
}

func TestLoadSyntheticPayPalVerifiedResultReviewReturnsReceiptAndHistoricalEvidence(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); err != nil {
		t.Fatalf("dispatch synthetic draft for saved-result review: %v", err)
	}

	review, err := ledger.LoadSyntheticPayPalVerifiedResultReview(context.Background(), reserved.OperationID)
	if err != nil {
		t.Fatalf("LoadSyntheticPayPalVerifiedResultReview(verified operation): %v", err)
	}
	if !review.ReadOnly || review.ProviderWritesEnabled || !review.ReceiptChainVerified || !review.HistoricalSnapshot ||
		!review.SyntheticOnlyConfirmed || review.AuthorizationStatus != "consumed" || review.ExecutionStatus != "verified" ||
		review.OperationID != reserved.OperationID || review.PayloadSHA256 != reserved.PayloadSHA256 ||
		string(review.Payload) != string(reserved.Payload) || review.ReceiptID == "" || !isSHA256Hex(review.ReceiptSHA256) || review.ReceiptCreatedAt == "" {
		t.Fatalf("saved result review = %#v, want read-only verified synthetic result and integrity-checked receipt", review)
	}
	if len(review.Evidence) != 1 || review.Evidence[0].AssertionID != "ast_synthetic" ||
		review.Evidence[0].Version != 1 || review.Evidence[0].Quote != "Synthetic agreement evidence supports the draft." ||
		!isSHA256Hex(review.EvidenceSHA256) {
		t.Fatalf("saved result evidence review = %#v, want exact source quote and evidence digest", review.Evidence)
	}
}

func TestLoadSyntheticPayPalVerifiedResultReviewFailsClosedForIncompleteOrCorruptResults(t *testing.T) {
	t.Run("pending draft is not a result", func(t *testing.T) {
		ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
		if _, err := ledger.LoadSyntheticPayPalVerifiedResultReview(context.Background(), reserved.OperationID); !errors.Is(err, ErrDraftNotReady) {
			t.Fatalf("LoadSyntheticPayPalVerifiedResultReview(pending draft) = %v, want ErrDraftNotReady", err)
		}
	})

	t.Run("corrupt receipt chain hides result", func(t *testing.T) {
		ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
		creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
		if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); err != nil {
			t.Fatalf("dispatch synthetic draft before receipt corruption: %v", err)
		}
		if _, err := ledger.db.Exec(`DROP TRIGGER receipts_no_update`); err != nil {
			t.Fatalf("disable append-only guard for isolated tamper fixture: %v", err)
		}
		if _, err := ledger.db.Exec(`UPDATE receipts SET receipt_sha256=?`, strings.Repeat("0", 64)); err != nil {
			t.Fatalf("corrupt synthetic receipt fixture: %v", err)
		}
		if _, err := ledger.LoadSyntheticPayPalVerifiedResultReview(context.Background(), reserved.OperationID); !errors.Is(err, ErrExecutionReceiptIntegrity) {
			t.Fatalf("LoadSyntheticPayPalVerifiedResultReview(corrupt receipt) = %v, want ErrExecutionReceiptIntegrity", err)
		}
	})
}

func TestReserveSyntheticPayPalDraftRejectsMissingConsentAndChangedPreview(t *testing.T) {
	ledger := seedSyntheticExecutionLedger(t, "", "")
	draft := testDraftInput()
	previewInput := PayPalDraftPreviewInput{
		OperationID: draft.OperationID, InvoiceDate: draft.InvoiceDate, CurrencyCode: draft.CurrencyCode,
		InvoicerGivenName: draft.InvoicerGivenName, InvoicerSurname: draft.InvoicerSurname,
		InvoicerBusinessName: draft.InvoicerBusinessName, InvoicerEmail: draft.InvoicerEmail,
		RecipientGivenName: draft.RecipientGivenName, RecipientSurname: draft.RecipientSurname,
		RecipientEmail: draft.RecipientEmail, Memo: draft.Memo,
		Items: []DraftLineItemPreview{{Name: draft.Items[0].Name, Quantity: draft.Items[0].Quantity, UnitAmount: "150.00"}},
	}
	preview, err := BuildPayPalDraftPreview(previewInput)
	if err != nil {
		t.Fatalf("BuildPayPalDraftPreview(synthetic operation): %v", err)
	}
	request := PayPalDraftReservationRequest{
		Input: previewInput, Evidence: []PayPalDraftEvidenceVersion{{AssertionID: "ast_synthetic", Version: 1}},
		ExpectedPayloadSHA256: preview.PayloadSHA256,
	}
	if _, err := ledger.reserveSyntheticPayPalDraft(context.Background(), "paypal-sandbox:synthetic-merchant", request); !errors.Is(err, ErrPayPalDraftReviewConsentRequired) {
		t.Fatalf("reserveSyntheticPayPalDraft(without attestation) error = %v, want explicit-consent rejection", err)
	}
	request.SyntheticOnlyConfirmed = true
	request.Input.Items[0].UnitAmount = "151.00"
	if _, err := ledger.reserveSyntheticPayPalDraft(context.Background(), "paypal-sandbox:synthetic-merchant", request); !errors.Is(err, ErrPayPalDraftReviewPayloadChanged) {
		t.Fatalf("reserveSyntheticPayPalDraft(changed payload) error = %v, want digest mismatch", err)
	}
	var operations int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM operations WHERE policy_id=?`, p0PayPalDraftReviewPolicyID).Scan(&operations); err != nil {
		t.Fatalf("count reserved operations: %v", err)
	}
	if operations != 0 {
		t.Fatalf("failed reservation checks wrote %d operations, want 0", operations)
	}
	if strings.Contains(string(preview.Payload), "send_to_recipient") {
		t.Fatal("synthetic review payload unexpectedly includes an invoice-send field")
	}
}

func TestSyntheticDraftReservationRechecksSourceFrontierInLedgerTransaction(t *testing.T) {
	t.Run("new matching unresolved source blocks the operation", func(t *testing.T) {
		ledger := seedSyntheticExecutionLedger(t, "", "")
		request, _ := makeSyntheticDraftReservationRequest(t)
		source := makeSyntheticSessionSource("src_pending_matching")
		if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "pending", true); err != nil {
			t.Fatalf("ImportSyntheticSessionSource(pending after preview): %v", err)
		}
		if _, err := ledger.reserveSyntheticPayPalDraft(context.Background(), "paypal-sandbox:synthetic-merchant", request); !errors.Is(err, ErrDraftNotReady) {
			t.Fatalf("reserveSyntheticPayPalDraft(matching pending source): %v, want fail-closed source blocker", err)
		}
		var operations int
		if err := ledger.db.QueryRow(`SELECT count(*) FROM operations`).Scan(&operations); err != nil || operations != 0 {
			t.Fatalf("operations after blocked reservation = %d, %v; want none", operations, err)
		}
	})

	t.Run("proofless classification leaves unrelated source unscoped", func(t *testing.T) {
		ledger := seedSyntheticExecutionLedger(t, "", "")
		request, _ := makeSyntheticDraftReservationRequest(t)
		source := makeSyntheticSessionSource("src_pending_classified_other")
		source.ProjectID = ""
		source.AgreementID = ""
		if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "pending", true); err != nil {
			t.Fatalf("ImportSyntheticSessionSource(unscoped pending): %v", err)
		}
		if _, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), source.SourceID, "project-other", ""); err != nil {
			t.Fatalf("ClassifyUnresolvedSourceScope(unrelated project): %v", err)
		}
		if _, err := ledger.reserveSyntheticPayPalDraft(context.Background(), "paypal-sandbox:synthetic-merchant", request); !errors.Is(err, ErrDraftNotReady) {
			t.Fatalf("reserveSyntheticPayPalDraft(after proofless classification): %v, want fail-closed unscoped-source blocker", err)
		}
		var operations int
		if err := ledger.db.QueryRow(`SELECT count(*) FROM operations`).Scan(&operations); err != nil || operations != 0 {
			t.Fatalf("operations after proofless classification reservation attempt = %d, %v; want none", operations, err)
		}
	})
}

func TestSyntheticDraftReservationKeepsMatchingClassificationBlocked(t *testing.T) {
	tests := []struct {
		name        string
		projectID   string
		agreementID string
	}{
		{name: "project-only classification", projectID: "project-synthetic"},
		{name: "exact agreement classification", projectID: "project-synthetic", agreementID: "agreement-synthetic"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ledger := seedSyntheticExecutionLedger(t, "", "")
			request, _ := makeSyntheticDraftReservationRequest(t)
			source := makeSyntheticSessionSource("src_pending_matching_classification")
			source.ProjectID = ""
			source.AgreementID = ""
			if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "pending", true); err != nil {
				t.Fatalf("ImportSyntheticSessionSource(pending): %v", err)
			}
			classified, err := ledger.ClassifyUnresolvedSourceScope(context.Background(), source.SourceID, test.projectID, test.agreementID)
			if err != nil {
				t.Fatalf("ClassifyUnresolvedSourceScope(%q, %q): %v", test.projectID, test.agreementID, err)
			}
			if classified.ExtractionState != "pending" || classified.ProjectID != "" || classified.AgreementID != "" || classified.ScopeProofStatus != "missing" {
				t.Fatalf("ClassifyUnresolvedSourceScope(%q, %q) = %+v, want unscoped pending source without proof", test.projectID, test.agreementID, classified)
			}
			if _, err := ledger.reserveSyntheticPayPalDraft(context.Background(), "paypal-sandbox:synthetic-merchant", request); !errors.Is(err, ErrDraftNotReady) {
				t.Fatalf("reserveSyntheticPayPalDraft(%q classification) = %v, want ErrDraftNotReady", test.name, err)
			}
			var operations, approvals int
			if err := ledger.db.QueryRow(`SELECT count(*) FROM operations`).Scan(&operations); err != nil {
				t.Fatalf("count operations after matching classification: %v", err)
			}
			if err := ledger.db.QueryRow(`SELECT count(*) FROM approvals`).Scan(&approvals); err != nil {
				t.Fatalf("count approvals after matching classification: %v", err)
			}
			if operations != 0 || approvals != 0 {
				t.Fatalf("reservation after matching %q classification persisted %d operations and %d approvals, want 0 and 0", test.name, operations, approvals)
			}
		})
	}
}

func TestUnresolvedSourceImportedAfterReservationBlocksApprovalAndDispatch(t *testing.T) {
	t.Run("before approval", func(t *testing.T) {
		ledger := seedSyntheticExecutionLedger(t, "", "")
		reserved, err := ledger.reserveDraft(context.Background(), draftReservation{
			Input: testDraftInput(), AccountIdentity: "paypal-sandbox:synthetic-merchant",
			PolicyID: "policy_draft_test", PolicyVersion: 1,
			Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
		})
		if err != nil {
			t.Fatalf("reserveDraft(synthetic): %v", err)
		}
		source := makeSyntheticSessionSource("src_pending_before_approval")
		if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "pending", true); err != nil {
			t.Fatalf("ImportSyntheticSessionSource(after reservation): %v", err)
		}
		proof, err := syntheticDraftOwnerProof(context.Background(), ledger, reserved.OperationID)
		if err != nil {
			t.Fatalf("create test-only owner proof before pending source import: %v", err)
		}
		if _, err := ledger.approveDraftWithVerifiedOwnerAction(context.Background(), reserved.OperationID, time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator); !errors.Is(err, ErrDraftNotReady) {
			t.Fatalf("approveDraftWithVerifiedOwnerAction(with new matching pending source): %v, want source blocker", err)
		}
		var approvals int
		if err := ledger.db.QueryRow(`SELECT count(*) FROM approvals WHERE operation_id=?`, reserved.OperationID).Scan(&approvals); err != nil || approvals != 0 {
			t.Fatalf("approval rows after blocked approval = %d, %v; want none", approvals, err)
		}
	})

	t.Run("after approval", func(t *testing.T) {
		ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
		source := makeSyntheticSessionSource("src_pending_after_approval")
		if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "pending", true); err != nil {
			t.Fatalf("ImportSyntheticSessionSource(after approval): %v", err)
		}
		assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "matching_unresolved_source")
		if _, err := ledger.enterDraft(context.Background(), approval.ApprovalID, approval.Nonce, reserved.AccountIdentity, nil); !errors.Is(err, ErrApprovalRejected) {
			t.Fatalf("enterDraft(after matching source revoked approval): %v, want approval rejection", err)
		}
		var attempts int
		if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil || attempts != 0 {
			t.Fatalf("attempt rows after blocked entry = %d, %v; want none", attempts, err)
		}
	})
}

func TestApprovedDraftIsRevokedWhenItsEvidenceBecomesStale(t *testing.T) {
	t.Run("accepted successor assertion", func(t *testing.T) {
		ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
		source, successor := syntheticDraftAmendmentFixture()
		if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(context.Background(), source, []SyntheticSessionAssertion{successor}, "extracted", true); err != nil {
			t.Fatalf("ImportSyntheticSessionSourceWithAssertions(accepted successor): %v", err)
		}

		creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
		assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "supersession")
		if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
			t.Fatalf("dispatchDraft(after accepted successor revoked approval): %v, want approval rejection", err)
		}
		if creator.calls != 0 {
			t.Fatalf("draft creator calls after stale-evidence rejection = %d, want 0", creator.calls)
		}
		assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "supersession")
	})

	t.Run("new matching unresolved source", func(t *testing.T) {
		ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
		source := makeSyntheticSessionSource("src_pending_after_approval")
		if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "pending", true); err != nil {
			t.Fatalf("ImportSyntheticSessionSource(matching pending source): %v", err)
		}

		creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
		assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "matching_unresolved_source")
		if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
			t.Fatalf("dispatchDraft(after matching pending source revoked approval): %v, want approval rejection", err)
		}
		if creator.calls != 0 {
			t.Fatalf("draft creator calls after new-source rejection = %d, want 0", creator.calls)
		}
		assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "matching_unresolved_source")
	})
}

func TestLinkedAmendmentInvalidatesOnlyTheBoundPayPalApproval(t *testing.T) {
	ctx := context.Background()
	ledger, affected, affectedApproval := prepareApprovedSyntheticDraft(t)

	// Establish a second current approval whose evidence belongs to a different
	// project. The amendment below must not revoke it during the ledger-wide
	// freshness sweep.
	unrelatedText := []byte("Synthetic unrelated project supports a rate of 150 USD per hour.")
	unrelatedDigest := sha256.Sum256(unrelatedText)
	unrelatedSHA := hex.EncodeToString(unrelatedDigest[:])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	unrelatedSource := SyntheticSessionSource{
		SourceID: "src_unrelated_project", Filename: "unrelated-agreement.txt", ContentType: "text/plain; charset=utf-8",
		Content: unrelatedText, ByteLength: len(unrelatedText), SHA256: unrelatedSHA,
		ProjectID: "project-unrelated", AgreementID: "agreement-unrelated", CreatedAt: now,
	}
	unrelatedAssertion := SyntheticSessionAssertion{
		AssertionID: "ast_unrelated_project", Version: 1, ProjectID: unrelatedSource.ProjectID, AgreementID: unrelatedSource.AgreementID,
		Predicate: "Hourly rate", Value: "150 USD per hour", ValidFrom: "2026-01-01", OwnerValidation: "accepted_by_owner",
		EvidenceSpanID: "spn_unrelated_project", SpanStartByte: 0, SpanEndByte: len(unrelatedText), SpanQuote: string(unrelatedText),
		SpanCreatedAt: now, SourceID: unrelatedSource.SourceID, SourceSHA256: unrelatedSHA, RecordedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, unrelatedSource, []SyntheticSessionAssertion{unrelatedAssertion}, "extracted", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSourceWithAssertions(unrelated project): %v", err)
	}
	unrelatedInput := testDraftInput()
	unrelatedInput.OperationID = "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	unrelatedReserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: unrelatedInput, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: unrelatedAssertion.AssertionID, Version: unrelatedAssertion.Version}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve unrelated-project draft: %v", err)
	}
	unrelatedProof, err := syntheticDraftOwnerProof(ctx, ledger, unrelatedReserved.OperationID)
	if err != nil {
		t.Fatalf("create exact owner proof for unrelated-project draft: %v", err)
	}
	unrelatedApproval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, unrelatedReserved.OperationID, time.Now().UTC().Add(5*time.Minute), unrelatedProof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve unrelated-project draft: %v", err)
	}

	// Keep a second control in the same project so this test proves that an
	// agreement-scoped amendment does not revoke another agreement's approval.
	sameProjectText := []byte("Synthetic separate agreement supports a rate of 150 USD per hour.")
	sameProjectDigest := sha256.Sum256(sameProjectText)
	sameProjectSHA := hex.EncodeToString(sameProjectDigest[:])
	sameProjectSource := SyntheticSessionSource{
		SourceID: "src_same_project_other_agreement", Filename: "same-project-other-agreement.txt", ContentType: "text/plain; charset=utf-8",
		Content: sameProjectText, ByteLength: len(sameProjectText), SHA256: sameProjectSHA,
		ProjectID: "project-synthetic", AgreementID: "agreement-other", CreatedAt: now,
	}
	sameProjectAssertion := SyntheticSessionAssertion{
		AssertionID: "ast_same_project_other_agreement", Version: 1, ProjectID: sameProjectSource.ProjectID,
		AgreementID: sameProjectSource.AgreementID, Predicate: "Hourly rate", Value: "150 USD per hour",
		ValidFrom: "2026-01-01", OwnerValidation: "accepted_by_owner",
		EvidenceSpanID: "spn_same_project_other_agreement", SpanStartByte: 0, SpanEndByte: len(sameProjectText),
		SpanQuote: string(sameProjectText), SpanCreatedAt: now, SourceID: sameProjectSource.SourceID,
		SourceSHA256: sameProjectSHA, RecordedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, sameProjectSource, []SyntheticSessionAssertion{sameProjectAssertion}, "extracted", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSourceWithAssertions(same project, other agreement): %v", err)
	}
	sameProjectInput := testDraftInput()
	sameProjectInput.OperationID = "op_cccccccccccccccccccccccccccccccc"
	sameProjectReserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: sameProjectInput, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: sameProjectAssertion.AssertionID, Version: sameProjectAssertion.Version}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve same-project other-agreement draft: %v", err)
	}
	sameProjectProof, err := syntheticDraftOwnerProof(ctx, ledger, sameProjectReserved.OperationID)
	if err != nil {
		t.Fatalf("create exact owner proof for same-project other-agreement draft: %v", err)
	}
	sameProjectApproval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, sameProjectReserved.OperationID, time.Now().UTC().Add(5*time.Minute), sameProjectProof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve same-project other-agreement draft: %v", err)
	}
	for _, operationID := range []string{affected.OperationID, unrelatedReserved.OperationID, sameProjectReserved.OperationID} {
		readiness, err := ledger.ReadExactActionApprovalReadiness(ctx, operationID)
		if err != nil || readiness.Status != "current" || !readiness.Current {
			t.Fatalf("ReadExactActionApprovalReadiness(%s before amendment) = %+v, %v; want current", operationID, readiness, err)
		}
	}

	// This exact owner-accepted successor is source-linked and explicitly
	// supersedes the assertion frozen into the affected invoice approval.
	amendmentSource, successor := syntheticDraftAmendmentFixture()
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, amendmentSource, []SyntheticSessionAssertion{successor}, "extracted", true); err != nil {
		t.Fatalf("ImportSyntheticSessionSourceWithAssertions(linked amendment): %v", err)
	}

	assertStaleDraftApprovalRevoked(t, ledger, affected.OperationID, affectedApproval.ApprovalID, "supersession")
	stale, err := ledger.ReadExactActionApprovalReadiness(ctx, affected.OperationID)
	if err != nil || stale.Status != "stale" || stale.Current || stale.ApprovalID != affectedApproval.ApprovalID || stale.ProviderWritesEnabled {
		t.Fatalf("ReadExactActionApprovalReadiness(affected after amendment) = %+v, %v; want stale and non-current", stale, err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: affected.Payload}
	if _, err := ledger.dispatchDraft(ctx, creator, affectedApproval.ApprovalID, affectedApproval.Nonce, affected.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatchDraft(approval bound to superseded assertion) = %v, want approval rejection", err)
	}
	if creator.calls != 0 {
		t.Fatalf("provider create calls for approval bound to superseded assertion = %d, want 0", creator.calls)
	}

	current, err := ledger.ReadExactActionApprovalReadiness(ctx, unrelatedReserved.OperationID)
	if err != nil || current.Status != "current" || !current.Current || current.ApprovalID != unrelatedApproval.ApprovalID || !current.OwnerProofVerified {
		t.Fatalf("ReadExactActionApprovalReadiness(unrelated project after amendment) = %+v, %v; want its original approval current", current, err)
	}
	assertOperationAuthorizationState(t, ledger, unrelatedReserved.OperationID, "approved", "pending")
	var unrelatedInvalidations int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events WHERE entity_id=? AND event_kind LIKE 'approval.invalidated_stale_evidence.%'`, unrelatedApproval.ApprovalID).Scan(&unrelatedInvalidations); err != nil {
		t.Fatalf("count unrelated approval invalidations: %v", err)
	}
	if unrelatedInvalidations != 0 {
		t.Fatalf("unrelated project approval invalidation events = %d, want 0", unrelatedInvalidations)
	}

	sameProjectCurrent, err := ledger.ReadExactActionApprovalReadiness(ctx, sameProjectReserved.OperationID)
	if err != nil || sameProjectCurrent.Status != "current" || !sameProjectCurrent.Current ||
		sameProjectCurrent.ApprovalID != sameProjectApproval.ApprovalID || !sameProjectCurrent.OwnerProofVerified {
		t.Fatalf("ReadExactActionApprovalReadiness(same project, other agreement after amendment) = %+v, %v; want current", sameProjectCurrent, err)
	}
	assertOperationAuthorizationState(t, ledger, sameProjectReserved.OperationID, "approved", "pending")
	var sameProjectInvalidations int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events WHERE entity_id=? AND event_kind LIKE 'approval.invalidated_stale_evidence.%'`, sameProjectApproval.ApprovalID).Scan(&sameProjectInvalidations); err != nil {
		t.Fatalf("count same-project other-agreement approval invalidations: %v", err)
	}
	if sameProjectInvalidations != 0 {
		t.Fatalf("same-project other-agreement approval invalidation events = %d, want 0", sameProjectInvalidations)
	}
}

func TestStaleApprovalInvalidationRollsBackEvidenceMutationOnHistoryFailure(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	if _, err := ledger.db.Exec(`CREATE TRIGGER reject_stale_approval_history
		BEFORE INSERT ON history_events
		WHEN NEW.event_kind LIKE 'approval.invalidated_stale_evidence.%'
		BEGIN SELECT RAISE(ABORT, 'synthetic invalidation history failure'); END`); err != nil {
		t.Fatalf("create synthetic stale-invalidation failure trigger: %v", err)
	}
	source := makeSyntheticSessionSource("src_pending_invalidation_rollback")
	if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "pending", true); err == nil {
		t.Fatal("ImportSyntheticSessionSource succeeded despite a failed stale-approval history append")
	}
	assertOperationAuthorizationState(t, ledger, reserved.OperationID, "approved", "pending")
	var sourceRows, invalidationEvents int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM sources WHERE source_id=?`, source.SourceID).Scan(&sourceRows); err != nil {
		t.Fatalf("count source after failed atomic invalidation: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events WHERE event_kind LIKE 'approval.invalidated_stale_evidence.%' AND entity_id=?`, approval.ApprovalID).Scan(&invalidationEvents); err != nil {
		t.Fatalf("count invalidation events after failed atomic write: %v", err)
	}
	if sourceRows != 0 || invalidationEvents != 0 {
		t.Fatalf("source/invalidation rows after rollback = %d/%d, want 0/0", sourceRows, invalidationEvents)
	}
}

func TestOpenConflictRevokesApprovedDraftWithSpecificReason(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	if _, err := ledger.db.Exec(`INSERT INTO conflicts(conflict_id, agreement_id, predicate_key, status, created_at)
		VALUES ('cnf_stale_draft', 'agreement-synthetic', 'hourly_rate', 'open', ?)`, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("insert open synthetic conflict: %v", err)
	}
	if _, err := ledger.db.Exec(`INSERT INTO conflict_assertions(conflict_id, assertion_id) VALUES ('cnf_stale_draft', 'ast_synthetic')`); err != nil {
		t.Fatalf("bind open synthetic conflict to draft evidence: %v", err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrDraftEvidenceStale) {
		t.Fatalf("dispatchDraft(with open evidence conflict): %v, want stale-evidence refusal", err)
	}
	if creator.calls != 0 {
		t.Fatalf("provider calls after open conflict: %d, want 0", creator.calls)
	}
	assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "open_conflict")
}

func TestEvidenceImportSerializesBeforeConcurrentDispatch(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin immediate evidence mutation transaction: %v", err)
	}
	source := makeSyntheticSessionSource("src_pending_concurrent_invalidation")
	if _, err := importSyntheticSessionSourceTx(ctx, tx, source, "pending"); err != nil {
		_ = tx.Rollback()
		t.Fatalf("insert synthetic source in held transaction: %v", err)
	}
	if err := invalidateStaleApprovedDraftsTx(ctx, tx); err != nil {
		_ = tx.Rollback()
		t.Fatalf("invalidate stale approval in held transaction: %v", err)
	}
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	started := make(chan struct{})
	dispatched := make(chan error, 1)
	go func() {
		close(started)
		_, dispatchErr := ledger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity)
		dispatched <- dispatchErr
	}()
	<-started
	select {
	case dispatchErr := <-dispatched:
		_ = tx.Rollback()
		t.Fatalf("dispatch crossed uncommitted evidence invalidation: %v", dispatchErr)
	case <-time.After(150 * time.Millisecond):
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit evidence plus approval invalidation: %v", err)
	}
	if dispatchErr := <-dispatched; !errors.Is(dispatchErr, ErrApprovalRejected) {
		t.Fatalf("dispatch after committed stale-evidence import = %v, want revoked-approval rejection", dispatchErr)
	}
	if creator.calls != 0 {
		t.Fatalf("provider calls after serialized stale-evidence import = %d, want 0", creator.calls)
	}
	assertStaleDraftApprovalRevoked(t, ledger, reserved.OperationID, approval.ApprovalID, "matching_unresolved_source")
}

func assertOperationAuthorizationState(t *testing.T, ledger *Ledger, operationID, authorization, execution string) {
	t.Helper()
	var gotAuthorization, gotExecution string
	if err := ledger.db.QueryRow(`SELECT authorization_status, execution_status FROM operations WHERE operation_id=?`, operationID).
		Scan(&gotAuthorization, &gotExecution); err != nil {
		t.Fatalf("read operation state: %v", err)
	}
	if gotAuthorization != authorization || gotExecution != execution {
		t.Fatalf("operation state = %q/%q, want %q/%q", gotAuthorization, gotExecution, authorization, execution)
	}
}

func syntheticDraftAmendmentFixture() (SyntheticSessionSource, SyntheticSessionAssertion) {
	content := []byte("Synthetic amendment: hourly rate changes to 175 USD per hour.")
	digest := sha256.Sum256(content)
	sourceSHA := hex.EncodeToString(digest[:])
	now := time.Now().UTC().Format(time.RFC3339Nano)
	source := SyntheticSessionSource{
		SourceID: "src_synthetic_amendment_after_approval", Filename: "synthetic-amendment.txt",
		ContentType: "text/plain; charset=utf-8", Content: content, ByteLength: len(content), SHA256: sourceSHA,
		ProjectID: "project-synthetic", AgreementID: "agreement-synthetic", CreatedAt: now,
	}
	assertion := SyntheticSessionAssertion{
		AssertionID: "ast_synthetic_successor_after_approval", Version: 2,
		ProjectID: source.ProjectID, AgreementID: source.AgreementID, Predicate: "Hourly rate",
		Value: "175 USD per hour", ValidFrom: "2026-01-01", SupersedesAssertionID: "ast_synthetic",
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_synthetic_successor_after_approval",
		SpanStartByte: 0, SpanEndByte: len(content), SpanQuote: string(content), SpanCreatedAt: now,
		SourceID: source.SourceID, SourceSHA256: sourceSHA, RecordedAt: now,
	}
	return source, assertion
}

func assertStaleDraftApprovalRevoked(t *testing.T, ledger *Ledger, operationID, approvalID, reason string) {
	t.Helper()
	var authorizationStatus, executionStatus, gateStatus, gateEvidenceSHA string
	if err := ledger.db.QueryRow(`SELECT authorization_status, execution_status FROM operations WHERE operation_id=?`, operationID).
		Scan(&authorizationStatus, &executionStatus); err != nil {
		t.Fatalf("read operation after stale approval invalidation: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT gate_status, evidence_sha256 FROM operation_gate_state WHERE operation_id=? AND gate_code=?`,
		operationID, gateExactActionApproved).Scan(&gateStatus, &gateEvidenceSHA); err != nil {
		t.Fatalf("read exact-action gate after stale approval invalidation: %v", err)
	}
	if authorizationStatus != "revoked" || executionStatus != "blocked" || gateStatus != "blocked" || gateEvidenceSHA != "" {
		t.Fatalf("stale operation/gate state = %s/%s, %s/%q; want revoked/blocked, blocked/empty", authorizationStatus, executionStatus, gateStatus, gateEvidenceSHA)
	}
	var approvalRows, invalidationEvents, decisions, consumptions, attempts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approvals WHERE approval_id=?`, approvalID).Scan(&approvalRows); err != nil {
		t.Fatalf("count immutable approval row: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events WHERE event_kind=? AND entity_id=? AND length(detail_sha256)=64`, "approval.invalidated_stale_evidence."+reason, approvalID).Scan(&invalidationEvents); err != nil {
		t.Fatalf("count stale-evidence invalidation events: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, operationID).Scan(&decisions); err != nil {
		t.Fatalf("count dispatch decisions: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approvalID).Scan(&consumptions); err != nil {
		t.Fatalf("count approval consumptions: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, operationID).Scan(&attempts); err != nil {
		t.Fatalf("count execution attempts: %v", err)
	}
	if approvalRows != 1 || invalidationEvents != 1 || decisions != 0 || consumptions != 0 || attempts != 0 {
		t.Fatalf("approval/invalidation/decision/consumption/attempt rows = %d/%d/%d/%d/%d; want 1/1/0/0/0", approvalRows, invalidationEvents, decisions, consumptions, attempts)
	}
	if _, err := ledger.LoadSyntheticPayPalDraftReview(context.Background(), operationID); !errors.Is(err, ErrDraftEvidenceStale) || !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("LoadSyntheticPayPalDraftReview(revoked approval): %v, want typed stale-approval status", err)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.HistoryEventsChecked == 0 {
		t.Fatalf("VerifyExecutionReceiptChain(after stale approval invalidation) = %+v, %v; want valid retained history", verification, err)
	}
}

func makeSyntheticDraftReservationRequest(t *testing.T) (PayPalDraftReservationRequest, PayPalDraftPreview) {
	t.Helper()
	draft := testDraftInput()
	input := PayPalDraftPreviewInput{
		OperationID: draft.OperationID, InvoiceDate: draft.InvoiceDate, CurrencyCode: draft.CurrencyCode,
		InvoicerGivenName: draft.InvoicerGivenName, InvoicerSurname: draft.InvoicerSurname,
		InvoicerBusinessName: draft.InvoicerBusinessName, InvoicerEmail: draft.InvoicerEmail,
		RecipientGivenName: draft.RecipientGivenName, RecipientSurname: draft.RecipientSurname,
		RecipientEmail: draft.RecipientEmail, Memo: draft.Memo,
		Items: []DraftLineItemPreview{{Name: draft.Items[0].Name, Description: draft.Items[0].Description, Quantity: draft.Items[0].Quantity, UnitAmount: "150.00"}},
	}
	preview, err := BuildPayPalDraftPreview(input)
	if err != nil {
		t.Fatalf("BuildPayPalDraftPreview(synthetic source-frontier case): %v", err)
	}
	return PayPalDraftReservationRequest{
		Input: input, Evidence: []PayPalDraftEvidenceVersion{{AssertionID: "ast_synthetic", Version: 1}},
		ExpectedPayloadSHA256: preview.PayloadSHA256, SyntheticOnlyConfirmed: true,
	}, preview
}
