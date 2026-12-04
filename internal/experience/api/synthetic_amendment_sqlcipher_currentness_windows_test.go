//go:build windows && cgo && bhg_sqlcipher && bhg_synthetic_integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// TestSQLCipherAPISuccessorAmendmentStalesOnlyDependentApprovalAfterReopen
// drives source import, exact span/accepted assertion, proof-backed scope,
// preview, reservation, and exact approval through the synthetic API. It closes
// and reopens the SQLCipher execution ledger before adding the successor. The
// evidence Store stays in process memory; this is not installed-service or
// protected-personal-store qualification.
func TestSQLCipherAPISuccessorAmendmentStalesOnlyDependentApprovalAfterReopen(t *testing.T) {
	ctx := context.Background()
	testRoot := t.TempDir()
	databaseDirectory := filepath.Join(testRoot, "ledger")
	markerRoot := filepath.Join(testRoot, "markers")
	if err := os.MkdirAll(databaseDirectory, 0o700); err != nil {
		t.Fatalf("create SQLCipher ledger directory: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create SQLCipher marker root: %v", err)
	}
	databasePath := filepath.Join(databaseDirectory, "execution.db")
	key := bytes.Repeat([]byte{0x63}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	ledger := openSyntheticSQLCipherExecutionLedger(t, databasePath, markerRoot, key, false)
	ledgerOpen := true
	store := evidence.NewStore()
	var closeable *closeableHandler
	closeHandler := func(handler http.Handler) {
		if current, ok := handler.(*closeableHandler); ok {
			current.Close()
		}
	}
	handler := newSyntheticSourceToResultHandler(store, ledger)
	var ok bool
	if closeable, ok = handler.(*closeableHandler); !ok || closeable.api == nil {
		t.Fatalf("initial synthetic handler = %T; want closeable API handler", handler)
	}
	t.Cleanup(func() {
		closeHandler(handler)
		if ledgerOpen {
			_ = ledger.Close()
		}
	})
	if _, ok := closeable.api.paypalIdentity.(*syntheticSourceToResultIdentity); !ok {
		t.Fatalf("initial PayPal test identity = %T; want synthetic account-bound identity", closeable.api.paypalIdentity)
	}

	type approvedOperation struct {
		source      evidence.Source
		assertion   evidence.Assertion
		invoiceDate string
		amount      string
		draft       invoiceDraftPreviewRequest
		approval    execution.PayPalDraftApprovalReceipt
		nonce       string
	}
	approvalCount := 0
	makeOperationSource := func(
		filename, text, quote, projectID, agreementID, predicate, value, amount, invoiceDate string,
	) approvedOperation {
		t.Helper()
		bound := createProofClassifiedSyntheticSource(t, handler, filename, text, projectID, agreementID,
			quote, predicate, value, "")
		return approvedOperation{source: bound.source, assertion: bound.assertion, invoiceDate: invoiceDate, amount: amount}
	}

	dependent := makeOperationSource(
		"synthetic-sqlcipher-dependent.txt", "Synthetic agreement. Rate is USD 75.25 per hour.",
		"Rate is USD 75.25 per hour.", "project-sqlcipher-selective", "agreement-sqlcipher-amended",
		"Hourly rate", "USD 75.25 per hour", "75.25", "2026-11-06")
	unrelatedProject := makeOperationSource(
		"synthetic-sqlcipher-unrelated-project.txt", "Synthetic agreement. Rate is USD 42.00 per hour.",
		"Rate is USD 42.00 per hour.", "project-sqlcipher-unrelated", "agreement-sqlcipher-unrelated",
		"Hourly rate", "USD 42.00 per hour", "42.00", "2026-11-06")
	sameProjectOtherAgreement := makeOperationSource(
		"synthetic-sqlcipher-other-agreement.txt", "Synthetic agreement. Rate is USD 12.50 per hour.",
		"Rate is USD 12.50 per hour.", "project-sqlcipher-selective", "agreement-sqlcipher-unaffected",
		"Hourly rate", "USD 12.50 per hour", "12.50", "2026-11-06")
	// Import/classify/extract all synthetic sources before approving any draft.
	// A temporary unscoped pending source correctly blocks and can stale an
	// already approved operation, so per-source approval interleaving would
	// obscure the selective-amendment behavior under test.
	approveOperation := func(operation *approvedOperation) {
		t.Helper()
		draft, _, _, approval, nonce := reserveAndApproveProofClassifiedDraft(
			t, handler, operation.assertion, operation.invoiceDate, operation.amount, approvalCount+1)
		approvalCount++
		operation.draft = draft
		operation.approval = approval
		operation.nonce = nonce
	}
	approveOperation(&dependent)
	approveOperation(&unrelatedProject)
	approveOperation(&sameProjectOtherAgreement)

	assertReadiness := func(active http.Handler, operation approvedOperation, status string) execution.ExactActionApprovalReadiness {
		t.Helper()
		response := apiJSON(t, active, http.MethodGet,
			"/api/v1/execution/operations/"+operation.draft.OperationID+"/approval-readiness", "")
		var readiness execution.ExactActionApprovalReadiness
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &readiness) != nil ||
			readiness.OperationID != operation.draft.OperationID || readiness.ApprovalID != operation.approval.ApprovalID ||
			readiness.Status != status || readiness.Current != (status == "current") || !readiness.OwnerProofVerified ||
			!readiness.ReadOnly || readiness.ProviderWritesEnabled {
			t.Fatalf("approval readiness for %s = %d %+v %s; want %s and writes closed",
				operation.draft.OperationID, response.Code, readiness, response.Body.String(), status)
		}
		return readiness
	}
	listActivity := func() []execution.OperationActivity {
		t.Helper()
		activity, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
		if err != nil {
			t.Fatalf("list SQLCipher operation activity: %v", err)
		}
		return activity
	}
	for _, operation := range []approvedOperation{dependent, unrelatedProject, sameProjectOtherAgreement} {
		assertReadiness(handler, operation, "current")
	}
	unknownFixture, err := execution.FailApprovedSyntheticDraftAfterCreateForIntegrationTest(
		ctx, ledger, unrelatedProject.draft.OperationID, unrelatedProject.approval.ApprovalID, unrelatedProject.nonce, true)
	if err != nil || unknownFixture.OperationID != unrelatedProject.draft.OperationID || unknownFixture.CreateCalls != 1 ||
		unknownFixture.ReadbackCalls != 0 || len(unknownFixture.ProviderInvoiceJSON) == 0 {
		t.Fatalf("synthetic historical UNKNOWN create = %+v, %v; want one lost-response create and retained provider fixture",
			unknownFixture, err)
	}
	unknownActivity := findSyntheticOperationActivity(t, listActivity(), unrelatedProject.draft.OperationID)
	if unknownActivity.ExecutionStatus != "unknown" || unknownActivity.AttemptStatus != "unknown" ||
		unknownActivity.AuthorizationStatus != "consumed" || unknownActivity.ReceiptID != "" {
		t.Fatalf("activity before SQLCipher close for historical operation = %+v; want consumed approval and UNKNOWN without receipt", unknownActivity)
	}

	closeable.Close()
	if err := ledger.Close(); err != nil {
		t.Fatalf("close SQLCipher execution ledger before amendment: %v", err)
	}
	ledgerOpen = false

	ledger = openSyntheticSQLCipherExecutionLedger(t, databasePath, markerRoot, key, true)
	ledgerOpen = true
	handler = newSyntheticSourceToResultHandler(store, ledger)
	closeable, ok = handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatalf("reopened synthetic handler = %T; want closeable API handler", handler)
	}
	if _, ok := closeable.api.paypalIdentity.(*syntheticSourceToResultIdentity); !ok {
		t.Fatalf("reopened PayPal test identity = %T; want synthetic account-bound identity", closeable.api.paypalIdentity)
	}
	for _, operation := range []approvedOperation{dependent, sameProjectOtherAgreement} {
		assertReadiness(handler, operation, "current")
	}
	unknownActivity = findSyntheticOperationActivity(t, listActivity(), unrelatedProject.draft.OperationID)
	if unknownActivity.ExecutionStatus != "unknown" || unknownActivity.AttemptStatus != "unknown" ||
		unknownActivity.AuthorizationStatus != "consumed" || unknownActivity.ReceiptID != "" {
		t.Fatalf("historical UNKNOWN after SQLCipher reopen = %+v; want same unresolved operation and no receipt", unknownActivity)
	}

	const amendmentQuote = "Revised rate is USD 80.00 per hour effective 2026-11-01."
	amendmentText := "Synthetic amended agreement. " + amendmentQuote
	amendmentSource := importWorkflowSource(t, handler, "synthetic-sqlcipher-successor.txt", "", "", amendmentText)
	amendmentSpan := createWorkflowSpan(t, handler, amendmentSource.ID, len(amendmentText))
	amendmentAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: amendmentSpan.ID, ProjectID: dependent.assertion.ProjectID, AgreementID: dependent.assertion.AgreementID,
		Predicate: dependent.assertion.Predicate, Value: "USD 80.00 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		SupersedesAssertionID: dependent.assertion.ID,
	})
	if amendmentAssertion.SupersedesAssertion != dependent.assertion.ID ||
		amendmentAssertion.Version != dependent.assertion.Version+1 ||
		amendmentAssertion.ProjectID != dependent.assertion.ProjectID ||
		amendmentAssertion.AgreementID != dependent.assertion.AgreementID ||
		amendmentAssertion.SourceID != amendmentSource.ID || amendmentAssertion.SourceSHA256 != amendmentSource.SHA256 ||
		amendmentAssertion.EvidenceSpanID != amendmentSpan.ID || amendmentSpan.Quote != amendmentText {
		t.Fatalf("accepted successor/source binding = assertion %+v source %+v span %+v; want exact next version, lineage, digest, and span",
			amendmentAssertion, amendmentSource, amendmentSpan)
	}
	if linked := syncWorkflowSource(t, handler, amendmentSource.ID, "extracted"); linked.AssertionVersionsLinked != 1 || linked.Source.SourceID != amendmentSource.ID ||
		linked.Source.SourceSHA256 != amendmentSource.SHA256 {
		t.Fatalf("sync accepted successor source/assertion = %+v; want exact source digest and one linked assertion", linked)
	}
	if _, err := store.DeclareSourcePredecessor(amendmentSource.ID, dependent.source.ID); err != nil {
		t.Fatalf("declare exact source predecessor for accepted successor: %v", err)
	}

	stale := assertReadiness(handler, dependent, "stale")
	if len(stale.Blockers) == 0 {
		t.Fatalf("stale exact approval readiness = %+v; want a source/assertion blocker", stale)
	}
	assertReadiness(handler, sameProjectOtherAgreement, "current")
	unknownActivity = findSyntheticOperationActivity(t, listActivity(), unrelatedProject.draft.OperationID)
	if unknownActivity.ExecutionStatus != "unknown" || unknownActivity.AttemptStatus != "unknown" ||
		unknownActivity.AuthorizationStatus != "consumed" || unknownActivity.ReceiptID != "" {
		t.Fatalf("historical UNKNOWN after successor amendment = %+v; want unchanged consumed/UNKNOWN state", unknownActivity)
	}

	staleReview := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+dependent.draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if staleReview.Code != http.StatusConflict {
		t.Fatalf("review old amended operation = %d %s; want stale-approval conflict", staleReview.Code, staleReview.Body.String())
	}
	createCalls, readbackCalls, dispatchErr := execution.AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, ledger, dependent.draft.OperationID, dependent.approval.ApprovalID, dependent.nonce, true)
	if !errors.Is(dispatchErr, execution.ErrApprovalRejected) || createCalls != 0 || readbackCalls != 0 {
		t.Fatalf("old exact approval after SQLCipher amendment entered fake adapter: create=%d readback=%d err=%v; want denial before entry",
			createCalls, readbackCalls, dispatchErr)
	}

	activity, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("read activity after exact amendment: %v", err)
	}
	states := make(map[string]execution.OperationActivity, len(activity))
	for _, item := range activity {
		states[item.OperationID] = item
	}
	assertNoProviderResult := func(operation approvedOperation, authorization, status string) {
		t.Helper()
		got := states[operation.draft.OperationID]
		if got.OperationID != operation.draft.OperationID || got.AuthorizationStatus != authorization ||
			got.ExecutionStatus != status || got.AttemptStatus != "" || got.ReceiptID != "" {
			t.Fatalf("operation after amendment %s = %+v; want %s/%s and no attempt/receipt",
				operation.draft.OperationID, got, authorization, status)
		}
	}
	assertNoProviderResult(dependent, "revoked", "blocked")
	assertNoProviderResult(sameProjectOtherAgreement, "approved", "pending")
	unknownActivity = states[unrelatedProject.draft.OperationID]
	if unknownActivity.OperationID != unrelatedProject.draft.OperationID || unknownActivity.AuthorizationStatus != "consumed" ||
		unknownActivity.ExecutionStatus != "unknown" || unknownActivity.AttemptStatus != "unknown" || unknownActivity.ReceiptID != "" {
		t.Fatalf("historical operation before reconciliation = %+v; want consumed UNKNOWN with no result receipt", unknownActivity)
	}

	identity, ok := closeable.api.paypalIdentity.(*syntheticSourceToResultIdentity)
	if !ok {
		t.Fatalf("reopened PayPal test identity before reconciliation = %T; want exact account-bound identity", closeable.api.paypalIdentity)
	}
	reconciler, err := execution.NewSyntheticUnknownDraftReconcilerForIntegrationTest(
		ledger, unrelatedProject.draft.OperationID, unknownFixture.ProviderInvoiceJSON)
	if err != nil {
		t.Fatalf("create read-only reconciler for historical SQLCipher UNKNOWN: %v", err)
	}
	closeable.api.paypalIdentity = &syntheticUnknownRecoveryIdentity{
		syntheticSourceToResultIdentity: identity,
		reconciler:                      reconciler,
	}
	reconcilePath := "/api/v1/execution/operations/" + unrelatedProject.draft.OperationID + "/reconcile"
	reconcileResponse := apiJSON(t, handler, http.MethodPost, reconcilePath, `{"confirm":true}`)
	var reconciliation struct {
		OperationID                  string                                    `json:"operation_id"`
		Status                       execution.PayPalDraftReconciliationStatus `json:"status"`
		ReadOnly                     bool                                      `json:"read_only"`
		ProviderStateChangeAttempted bool                                      `json:"provider_state_change_attempted"`
	}
	if reconcileResponse.Code != http.StatusOK || json.Unmarshal(reconcileResponse.Body.Bytes(), &reconciliation) != nil ||
		reconciliation.OperationID != unrelatedProject.draft.OperationID ||
		reconciliation.Status != execution.PayPalDraftReconciliationVerified || !reconciliation.ReadOnly ||
		reconciliation.ProviderStateChangeAttempted {
		t.Fatalf("read-only reconciliation of historical SQLCipher UNKNOWN = %d %+v %s; want same verified operation and no state change",
			reconcileResponse.Code, reconciliation, reconcileResponse.Body.String())
	}
	searchCalls, readbackCalls := reconciler.ReconciliationCalls()
	if searchCalls != 1 || readbackCalls != 1 || unknownFixture.CreateCalls != 1 {
		t.Fatalf("fake counts after historical UNKNOWN recovery = create=%d search=%d readback=%d; want 1/1/1",
			unknownFixture.CreateCalls, searchCalls, readbackCalls)
	}
	if replay := apiJSON(t, handler, http.MethodPost, reconcilePath, `{"confirm":true}`); replay.Code != http.StatusConflict {
		t.Fatalf("replay exact historical UNKNOWN reconciliation = %d %s; want conflict before another read",
			replay.Code, replay.Body.String())
	}
	searchCalls, readbackCalls = reconciler.ReconciliationCalls()
	if searchCalls != 1 || readbackCalls != 1 || unknownFixture.CreateCalls != 1 {
		t.Fatalf("fake counts after reconciliation replay = create=%d search=%d readback=%d; want unchanged 1/1/1",
			unknownFixture.CreateCalls, searchCalls, readbackCalls)
	}

	activity = listActivity()
	states = make(map[string]execution.OperationActivity, len(activity))
	for _, item := range activity {
		states[item.OperationID] = item
	}
	assertNoProviderResult(dependent, "revoked", "blocked")
	assertNoProviderResult(sameProjectOtherAgreement, "approved", "pending")
	recoveredUnknown := states[unrelatedProject.draft.OperationID]
	if recoveredUnknown.OperationID != unrelatedProject.draft.OperationID || recoveredUnknown.AuthorizationStatus != "consumed" ||
		recoveredUnknown.ExecutionStatus != "verified" || recoveredUnknown.AttemptStatus != "verified" || recoveredUnknown.ReceiptID == "" {
		t.Fatalf("historical operation after read-only recovery = %+v; want verified result on the same consumed operation", recoveredUnknown)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 3 || verification.ReceiptsChecked != 1 {
		t.Fatalf("SQLCipher source/assertion/approval/reconciliation history = %+v, %v; want three approvals and one result receipt",
			verification, err)
	}
	closeable.Close()
	if err := ledger.Close(); err != nil {
		t.Fatalf("close amended SQLCipher execution ledger: %v", err)
	}
	ledgerOpen = false
}
