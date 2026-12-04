package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAmendedSourceRevokesOnlyOverlappingDraftAfterLedgerReopen(t *testing.T) {
	ctx := context.Background()
	ledger, affected, affectedApproval := prepareApprovedSyntheticDraft(t)
	ledgerPath := ledger.path

	// The control uses the same accepted source and owner-approved action type,
	// but its invoice date precedes the amendment's valid-time interval.
	controlInput := testDraftInput()
	controlInput.OperationID = "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	controlInput.InvoiceDate = "2026-10-31"
	control, err := ledger.reserveDraft(ctx, draftReservation{
		Input: controlInput, AccountIdentity: affected.AccountIdentity,
		PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve unchanged-date synthetic control: %v", err)
	}
	controlProof, err := syntheticDraftOwnerProof(ctx, ledger, control.OperationID)
	if err != nil {
		t.Fatalf("create test-only exact owner proof for control: %v", err)
	}
	controlApproval, err := ledger.approveDraftWithVerifiedOwnerAction(
		ctx, control.OperationID, time.Now().UTC().Add(5*time.Minute), controlProof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve exact control draft: %v", err)
	}
	for _, operationID := range []string{affected.OperationID, control.OperationID} {
		readiness, err := ledger.ReadExactActionApprovalReadiness(ctx, operationID)
		if err != nil || readiness.Status != "current" || !readiness.Current {
			t.Fatalf("initial exact approval readiness %s = %+v, %v; want current", operationID, readiness, err)
		}
	}
	affectedGate := DispatchGate{Code: gateExactActionApproved}
	controlGate := DispatchGate{Code: gateExactActionApproved}
	for _, item := range []struct {
		operationID string
		approvalID  string
		gate        *DispatchGate
	}{
		{affected.OperationID, affectedApproval.ApprovalID, &affectedGate},
		{control.OperationID, controlApproval.ApprovalID, &controlGate},
	} {
		if !ledger.ApplyExactActionApprovalGate(ctx, item.operationID, time.Now().UTC(), item.gate) ||
			item.gate.Status != "qualified" || len(item.gate.Evidence) != 1 ||
			item.gate.Evidence[0].ReceiptID != item.approvalID || item.gate.EvidenceSHA256 == "" {
			t.Fatalf("initial exact-action gate %s = %#v; want bound approval receipt", item.operationID, item.gate)
		}
	}
	// Preserve the qualified view that a consumer might still hold after the
	// ledger closes. A fresh ledger read must clear that exact old receipt.
	retainedAffectedGate := affectedGate
	retainedAffectedGate.Evidence = append([]DispatchGateEvidence(nil), affectedGate.Evidence...)

	amendment, successor := syntheticDraftAmendmentFixture()
	content := []byte("Synthetic amendment effective 2026-11-01 through 2026-11-30: hourly rate 175 USD per hour.")
	digest := sha256.Sum256(content)
	amendment.Content = content
	amendment.ByteLength = len(content)
	amendment.SHA256 = hex.EncodeToString(digest[:])
	successor.SpanEndByte = len(content)
	successor.SpanQuote = string(content)
	successor.SourceSHA256 = amendment.SHA256
	successor.ValidFrom = "2026-11-01"
	successor.ValidUntil = "2026-12-01"
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, amendment, []SyntheticSessionAssertion{successor}, "extracted", true); err != nil {
		t.Fatalf("import exact synthetic amendment and successor assertion: %v", err)
	}
	if ledger.ApplyExactActionApprovalGate(ctx, affected.OperationID, time.Now().UTC(), &affectedGate) ||
		affectedGate.Status != "not_qualified" || affectedGate.EvidenceSHA256 != "" ||
		affectedGate.EvidenceSummary != "" || affectedGate.CheckedAt != nil || len(affectedGate.Evidence) != 0 ||
		!strings.Contains(strings.ToLower(affectedGate.Reason), "superseded") {
		t.Fatalf("accepted amendment retained the formerly qualified exact-action gate: %#v", affectedGate)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger after amendment: %v", err)
	}
	reopened, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen ledger after amendment: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })

	assertStaleDraftApprovalRevoked(t, reopened, affected.OperationID, affectedApproval.ApprovalID, "supersession")
	stale, err := reopened.ReadExactActionApprovalReadiness(ctx, affected.OperationID)
	if err != nil || stale.Status != "stale" || stale.Current || stale.ApprovalID != affectedApproval.ApprovalID ||
		len(stale.Blockers) != 1 || !strings.Contains(strings.ToLower(stale.Blockers[0]), "superseded") ||
		!stale.ReadOnly || stale.ProviderWritesEnabled {
		t.Fatalf("reopened amended approval = %+v, %v; want reviewable supersession blocker", stale, err)
	}
	if reopened.ApplyExactActionApprovalGate(ctx, affected.OperationID, time.Now().UTC(), &retainedAffectedGate) ||
		retainedAffectedGate.Status != "not_qualified" || retainedAffectedGate.EvidenceSHA256 != "" ||
		retainedAffectedGate.EvidenceSummary != "" || retainedAffectedGate.CheckedAt != nil ||
		len(retainedAffectedGate.Evidence) != 0 ||
		!strings.Contains(strings.ToLower(retainedAffectedGate.Reason), "superseded") {
		t.Fatalf("reopened ledger retained cached superseded exact-action gate: %#v", retainedAffectedGate)
	}
	current, err := reopened.ReadExactActionApprovalReadiness(ctx, control.OperationID)
	if err != nil || current.Status != "current" || !current.Current ||
		current.ApprovalID != controlApproval.ApprovalID || !current.OwnerProofVerified || len(current.Blockers) != 0 {
		t.Fatalf("reopened earlier-date control = %+v, %v; want unchanged exact authorization", current, err)
	}
	if !reopened.ApplyExactActionApprovalGate(ctx, control.OperationID, time.Now().UTC(), &controlGate) ||
		controlGate.Status != "qualified" || len(controlGate.Evidence) != 1 ||
		controlGate.Evidence[0].ReceiptID != controlApproval.ApprovalID {
		t.Fatalf("reopened earlier-date control gate = %#v; want unchanged exact approval", controlGate)
	}
	assertOperationAuthorizationState(t, reopened, control.OperationID, "approved", "pending")
	var controlInvalidations int
	if err := reopened.db.QueryRow(`SELECT count(*) FROM history_events
		WHERE entity_id=? AND event_kind LIKE 'approval.invalidated_stale_evidence.%'`, controlApproval.ApprovalID).
		Scan(&controlInvalidations); err != nil || controlInvalidations != 0 {
		t.Fatalf("earlier-date control invalidation events = %d, %v; want zero", controlInvalidations, err)
	}

	var mu sync.Mutex
	var routes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		routes = append(routes, r.Method+" "+r.URL.Path)
		mu.Unlock()
		http.Error(w, "unexpected fake PayPal request after amendment", http.StatusInternalServerError)
	}))
	defer server.Close()
	client := &paypalClient{
		clientID: "synthetic-client", clientSecret: "synthetic-secret", baseURL: server.URL,
		httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true,
	}
	if _, err := reopened.dispatchDraft(ctx, client, affectedApproval.ApprovalID, affectedApproval.Nonce, affected.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatch superseded approval after reopen = %v; want denial before fake provider entry", err)
	}
	mu.Lock()
	gotRoutes := append([]string(nil), routes...)
	mu.Unlock()
	if len(gotRoutes) != 0 {
		t.Fatalf("fake PayPal routes after stale dispatch = %v; want zero OAuth, create, and GET", gotRoutes)
	}
	assertStaleDraftApprovalRevoked(t, reopened, affected.OperationID, affectedApproval.ApprovalID, "supersession")
	current, err = reopened.ReadExactActionApprovalReadiness(ctx, control.OperationID)
	if err != nil || !current.Current {
		t.Fatalf("control approval after denied stale dispatch = %+v, %v; want still current", current, err)
	}
	verification, err := reopened.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 2 || verification.ReceiptsChecked != 0 ||
		verification.TerminalAttemptsWithoutReceipts != 0 {
		t.Fatalf("reopened amendment and approval history = %+v, %v; want two exact approvals and no provider attempt", verification, err)
	}
}

func TestAmendmentStalesOnlyDependentRowOfMultiEvidenceApprovalAfterReopen(t *testing.T) {
	ctx := context.Background()
	ledger := seedSyntheticExecutionLedger(t, "", "")
	ledgerPath := ledger.path
	now := time.Now().UTC().Format(time.RFC3339Nano)
	terms := makeSyntheticSessionSource("src_multi_evidence_terms")
	terms.Content = []byte("Synthetic payment terms: net 30 days.")
	terms.ByteLength = len(terms.Content)
	termsDigest := sha256.Sum256(terms.Content)
	terms.SHA256 = hex.EncodeToString(termsDigest[:])
	termsAssertion := SyntheticSessionAssertion{
		AssertionID: "ast_multi_evidence_terms", Version: 1,
		ProjectID: terms.ProjectID, AgreementID: terms.AgreementID,
		Predicate: "Payment terms", Value: "Net 30 days", ValidFrom: "2026-01-01",
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_multi_evidence_terms",
		SpanStartByte: 0, SpanEndByte: len(terms.Content), SpanQuote: string(terms.Content),
		SpanCreatedAt: now, SourceID: terms.SourceID, SourceSHA256: terms.SHA256, RecordedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, terms, []SyntheticSessionAssertion{termsAssertion}, "extracted", true); err != nil {
		t.Fatalf("import independent synthetic payment terms: %v", err)
	}
	reserveAndApprove := func(operationID string, evidence []assertionVersion) (reservedDraft, draftApproval) {
		t.Helper()
		input := testDraftInput()
		input.OperationID = operationID
		reserved, err := ledger.reserveDraft(ctx, draftReservation{
			Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant",
			PolicyID: "policy_draft_test", PolicyVersion: 1,
			Evidence: evidence, SyntheticOnlyConfirmed: true,
		})
		if err != nil {
			t.Fatalf("reserve exact synthetic evidence set %s: %v", operationID, err)
		}
		proof, err := syntheticDraftOwnerProof(ctx, ledger, operationID)
		if err != nil {
			t.Fatalf("create exact synthetic owner proof %s: %v", operationID, err)
		}
		approval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, operationID,
			time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator)
		if err != nil {
			t.Fatalf("approve exact synthetic evidence set %s: %v", operationID, err)
		}
		return reserved, approval
	}
	multi, multiApproval := reserveAndApprove("op_dddddddddddddddddddddddddddddddd", []assertionVersion{
		{AssertionID: "ast_synthetic", Version: 1},
		{AssertionID: termsAssertion.AssertionID, Version: termsAssertion.Version},
	})
	control, controlApproval := reserveAndApprove("op_eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", []assertionVersion{
		{AssertionID: termsAssertion.AssertionID, Version: termsAssertion.Version},
	})
	dependencies, err := ledger.ListSyntheticOperationEvidenceDependencies(ctx, 10)
	if err != nil || dependencies.Truncated || len(dependencies.References) != 3 {
		t.Fatalf("pre-amendment evidence dependencies = %+v, %v; want complete two-row draft and one-row control", dependencies, err)
	}

	amendment, successor := syntheticDraftAmendmentFixture()
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, amendment, []SyntheticSessionAssertion{successor}, "extracted", true); err != nil {
		t.Fatalf("import synthetic rate amendment: %v", err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger after one-row amendment: %v", err)
	}
	reopened, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen ledger after one-row amendment: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	assertStaleDraftApprovalRevoked(t, reopened, multi.OperationID, multiApproval.ApprovalID, "supersession")
	stale, err := reopened.ReadExactActionApprovalReadiness(ctx, multi.OperationID)
	if err != nil || stale.Status != "stale" || stale.Current || stale.ApprovalID != multiApproval.ApprovalID ||
		len(stale.Blockers) != 1 || !strings.Contains(strings.ToLower(stale.Blockers[0]), "superseded") ||
		!stale.ReadOnly || stale.ProviderWritesEnabled {
		t.Fatalf("reopened two-row approval = %+v, %v; want reviewable stale reason", stale, err)
	}
	current, err := reopened.ReadExactActionApprovalReadiness(ctx, control.OperationID)
	if err != nil || current.Status != "current" || !current.Current || current.ApprovalID != controlApproval.ApprovalID ||
		!current.OwnerProofVerified || len(current.Blockers) != 0 || current.ProviderWritesEnabled {
		t.Fatalf("reopened independent-row approval = %+v, %v; want current control", current, err)
	}
	var providerCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		providerCalls++
		http.Error(w, "unexpected fake provider entry", http.StatusInternalServerError)
	}))
	defer server.Close()
	client := &paypalClient{clientID: "synthetic-client", clientSecret: "synthetic-secret",
		baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true}
	if _, err := reopened.dispatchDraft(ctx, client, multiApproval.ApprovalID, multiApproval.Nonce, multi.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatch superseded two-row approval = %v; want stale denial", err)
	}
	if providerCalls != 0 {
		t.Fatalf("fake provider calls after two-row amendment = %d; want zero OAuth/create/read", providerCalls)
	}
	assertOperationAuthorizationState(t, reopened, control.OperationID, "approved", "pending")
	verification, err := reopened.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 2 || verification.ReceiptsChecked != 0 {
		t.Fatalf("reopened multi-evidence approval history = %+v, %v; want two retained approvals and no provider receipt", verification, err)
	}
}
