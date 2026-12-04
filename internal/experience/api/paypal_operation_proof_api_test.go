package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type fakePayPalOperationProofService struct {
	plan             execution.PayPalOperationProofPlan
	action           authority.OwnerAction
	prepareCalls     int
	beginActionCalls int
	runCalls         int
}

type operationProofAPIAssertionVerifier struct{}

func (operationProofAPIAssertionVerifier) VerifyOwnerAssertion(_ context.Context, challenge string, assertion []byte) ([]byte, error) {
	if challenge == "" || string(assertion) != `{"test":"synthetic-owner-assertion"}` {
		return nil, authority.ErrOwnerChallengeRejected
	}
	return []byte("synthetic-operation-proof-credential"), nil
}

type operationProofAPICeremony struct {
	fixedOwnerVerificationWorkflow
	challenges    *authority.OwnerChallengeStore
	beginCalls    int
	completeCalls int
}

func (c *operationProofAPICeremony) BeginOwnerAction(_ context.Context, action authority.OwnerAction) (ownerauth.ActionOptions, error) {
	c.beginCalls++
	challenge, err := c.challenges.Issue(action, 2*time.Minute)
	if err != nil {
		return ownerauth.ActionOptions{}, err
	}
	return ownerauth.ActionOptions{
		CeremonyID: challenge.ID, Action: challenge.Action, ActionSHA256: challenge.ActionSHA256,
		ExpiresAt: challenge.ExpiresAt,
	}, nil
}

func (c *operationProofAPICeremony) CompleteOwnerActionWithCommit(
	ctx context.Context,
	ceremonyID string,
	action authority.OwnerAction,
	assertion []byte,
	commit func(authority.VerifiedOwnerAction) error,
) (authority.VerifiedOwnerAction, error) {
	c.completeCalls++
	proof, err := c.challenges.VerifyAndConsume(ctx, ceremonyID, action, assertion, operationProofAPIAssertionVerifier{})
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	if err := commit(proof); err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	return proof, nil
}

func (c *operationProofAPICeremony) CancelOwnerAction(_ context.Context, ceremonyID string, action authority.OwnerAction) error {
	return c.challenges.Cancel(ceremonyID, action)
}

func (f *fakePayPalOperationProofService) PreparePayPalOperationProof(_ context.Context, _ execution.PayPalQualificationDraftInput) (execution.PayPalOperationProofPlan, error) {
	f.prepareCalls++
	return f.plan, nil
}

func (f *fakePayPalOperationProofService) PayPalOperationProofPlan(runID string) (execution.PayPalOperationProofPlan, error) {
	if runID != f.plan.RunID {
		return execution.PayPalOperationProofPlan{}, execution.ErrPayPalOperationProofExpired
	}
	return f.plan, nil
}

func (f *fakePayPalOperationProofService) PayPalOperationProofOwnerAction(runID string) (authority.OwnerAction, error) {
	f.beginActionCalls++
	if runID != f.plan.RunID {
		return authority.OwnerAction{}, execution.ErrPayPalOperationProofExpired
	}
	return f.action, nil
}

func (f *fakePayPalOperationProofService) RunPayPalOperationProof(_ context.Context, runID string, action authority.OwnerAction, proof authority.VerifiedOwnerAction, issueReadCapability execution.PayPalOperationProofReadCapabilityIssuer) (execution.PayPalOperationProofReceipt, error) {
	f.runCalls++
	if runID != f.plan.RunID || !proof.Matches(action) || action != f.action || issueReadCapability == nil {
		return execution.PayPalOperationProofReceipt{}, execution.ErrPayPalOperationProofConsent
	}
	return execution.PayPalOperationProofReceipt{
		RunID: runID, State: "verified", Environment: "sandbox", OperationID: f.plan.OperationID,
		InvoiceNumber: f.plan.InvoiceNumber, PayloadSHA256: f.plan.PayloadSHA256,
		AccountReference: f.plan.AccountReference, Build: f.plan.Build,
		ReadOnly: true, NormalDispatchEnabled: false, MerchantRoleQualified: false,
		OperationObservation: execution.PayPalOperationProofObservation{
			Status: "observed_for_this_exact_operation_only", Operation: "paypal.sandbox.invoice.draft.create_and_same_id_readback_operation_proof",
			OperationID: f.plan.OperationID, PayloadSHA256: f.plan.PayloadSHA256,
			AccountReference: f.plan.AccountReference, Build: f.plan.Build,
			ObservedAt: time.Now().UTC(), ReusableForOtherOperation: false,
		},
	}, nil
}

func (f *fakePayPalOperationProofService) ListPayPalOperationProofs(context.Context, int) (execution.PayPalOperationProofRuns, error) {
	return execution.PayPalOperationProofRuns{Runs: []execution.PayPalOperationProofReceipt{}, ReadOnly: true}, nil
}

func (f *fakePayPalOperationProofService) ReadPayPalOperationProof(context.Context, string) (execution.PayPalOperationProofReceipt, error) {
	return execution.PayPalOperationProofReceipt{}, nil
}

func (f *fakePayPalOperationProofService) CancelPayPalOperationProof(string) {}

func TestPayPalOperationProofAPIRequiresExactConsentAndFreshOwnerChallenge(t *testing.T) {
	plan := execution.PayPalOperationProofPlan{
		RunID: "pp1_0123456789abcdef0123456789abcdef", OperationID: "op_1123456789abcdef0123456789abcdef",
		InvoiceNumber: "BHGQ-0123456789abcdef", PayloadSHA256: stringsOfA(64),
		Payload:     json.RawMessage(`{"detail":{"invoice_number":"BHGQ-0123456789abcdef"}}`),
		Environment: "sandbox", AccountReference: "paypal-sandbox:" + stringsOfA(64),
		IdentityCheckID: "pai_0123456789abcdef0123456789abcdef", ScopeCheckID: "psc_0123456789abcdef0123456789abcdef",
		InvoiceReadCheckID: "pir_0123456789abcdef0123456789abcdef", ConsentPhrase: "CREATE ONE USD 1.00 SANDBOX DRAFT AND READ BACK THAT SAME ID pp1_0123456789abcdef0123456789abcdef",
		ExpiresAt: time.Now().UTC().Add(time.Minute), ProviderDraftMayRemain: true, MaxPossibleDrafts: 1,
	}
	action := authority.OwnerAction{
		ActionID:  "paypal-sandbox-one-draft-proof:" + plan.RunID,
		Operation: "paypal.sandbox.invoice.draft.create_and_same_id_readback_operation_proof", AccountIdentity: plan.AccountReference,
		PayloadSHA256: plan.PayloadSHA256, EvidenceSHA256: stringsOfB(64), PolicyID: "paypal-sandbox-one-draft-operation-proof", PolicyVersion: 1,
	}
	service := &fakePayPalOperationProofService{plan: plan, action: action}
	ceremony := &operationProofAPICeremony{challenges: authority.NewOwnerChallengeStore()}
	handler := &Handler{
		paypalOperationProof: service, ownerVerification: ceremony,
		ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
	}
	mux := http.NewServeMux()
	// Exercise the handler contract directly. The production route registry
	// separately applies PackagedExactOwnerAction, which supplies the verified
	// broker peer and current owner session required by the post-Create read
	// capability.
	mux.HandleFunc("POST /api/v1/execution/paypal/operation-proofs/plans", handler.preparePayPalOperationProof)
	mux.HandleFunc("POST /api/v1/execution/paypal/operation-proofs/runs/{runID}/owner/options", handler.beginPayPalOperationProof)
	mux.HandleFunc("POST /api/v1/execution/paypal/operation-proofs/runs/{runID}/owner/complete", handler.completePayPalOperationProof)

	prepareBody := `{"confirm_synthetic_accounts":true,"draft":{"invoicer_email":"sb-bhgmerchant71@business.example.com","recipient_email":"sb-bhgbuyer71@personal.example.com"}}`
	prepare := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/execution/paypal/operation-proofs/plans", strings.NewReader(prepareBody))
	prepare.Header.Set("Content-Type", "application/json")
	prepare.Header.Set("Origin", "http://127.0.0.1:5173")
	prepared := httptest.NewRecorder()
	mux.ServeHTTP(prepared, prepare)
	if prepared.Code != http.StatusCreated || service.prepareCalls != 1 || service.runCalls != 0 {
		t.Fatalf("POST operation proof plan = status %d prepare calls %d run calls %d body %s, want one plan, no provider execution", prepared.Code, service.prepareCalls, service.runCalls, prepared.Body)
	}

	badConsent := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/execution/paypal/operation-proofs/runs/"+plan.RunID+"/owner/options", strings.NewReader(`{"confirm_exact_action":true,"consent_phrase":"wrong"}`))
	badConsent.Header.Set("Content-Type", "application/json")
	badConsent.Header.Set("Origin", "http://127.0.0.1:5173")
	badConsentResult := httptest.NewRecorder()
	mux.ServeHTTP(badConsentResult, badConsent)
	if badConsentResult.Code != http.StatusBadRequest || service.runCalls != 0 || ceremony.beginCalls != 0 {
		t.Fatalf("owner options with wrong phrase = status %d provider runs %d owner challenges %d, want rejected before challenge or provider request", badConsentResult.Code, service.runCalls, ceremony.beginCalls)
	}

	optionsBody, _ := json.Marshal(beginPayPalOperationProofRequest{ConfirmExactAction: true, ConsentPhrase: plan.ConsentPhrase})
	optionsRequest := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/execution/paypal/operation-proofs/runs/"+plan.RunID+"/owner/options", bytes.NewReader(optionsBody))
	optionsRequest.Header.Set("Content-Type", "application/json")
	optionsRequest.Header.Set("Origin", "http://127.0.0.1:5173")
	optionsResult := httptest.NewRecorder()
	mux.ServeHTTP(optionsResult, optionsRequest)
	if optionsResult.Code != http.StatusCreated || service.runCalls != 0 || ceremony.beginCalls != 1 {
		t.Fatalf("owner options for exact plan = status %d provider runs %d owner challenges %d body %s, want one challenge and zero provider requests", optionsResult.Code, service.runCalls, ceremony.beginCalls, optionsResult.Body)
	}
	var options ownerauth.ActionOptions
	if err := json.Unmarshal(optionsResult.Body.Bytes(), &options); err != nil {
		t.Fatalf("decode exact owner options response: %v", err)
	}
	if options.Action != action || string(options.Payload) != string(plan.Payload) {
		t.Fatalf("owner options action/payload = %+v/%s, want exact service action and generated payload", options.Action, options.Payload)
	}

	completeBody, _ := json.Marshal(completePayPalOperationProofRequest{
		ActionID: action.ActionID, CeremonyID: options.CeremonyID,
		Assertion: json.RawMessage(`{"test":"synthetic-owner-assertion"}`),
	})
	completeRequest := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/execution/paypal/operation-proofs/runs/"+plan.RunID+"/owner/complete", bytes.NewReader(completeBody))
	completeRequest.Header.Set("Content-Type", "application/json")
	completeRequest.Header.Set("Origin", "http://127.0.0.1:5173")
	completeResult := httptest.NewRecorder()
	mux.ServeHTTP(completeResult, completeRequest)
	if completeResult.Code != http.StatusCreated || service.runCalls != 1 || ceremony.completeCalls != 1 {
		t.Fatalf("complete exact one-draft owner challenge = status %d run calls %d body %s, want one service execution after consent", completeResult.Code, service.runCalls, completeResult.Body)
	}
}

func TestPayPalOperationProofRoutesRequireProtectedOwnerPolicies(t *testing.T) {
	want := map[string]apiRoutePolicy{
		"POST /api/v1/execution/paypal/operation-proofs/plans":                       apiRoutePackagedOwnerSessionRead,
		"POST /api/v1/execution/paypal/operation-proofs/runs/{runID}/owner/options":  apiRoutePackagedExactOwnerAction,
		"POST /api/v1/execution/paypal/operation-proofs/runs/{runID}/owner/complete": apiRoutePackagedExactOwnerAction,
		"GET /api/v1/execution/paypal/operation-proofs/runs":                         apiRouteOwnerVerified,
		"GET /api/v1/execution/paypal/operation-proofs/runs/{runID}":                 apiRouteOwnerVerified,
	}
	for _, route := range (&Handler{}).apiRoutes() {
		policy, exists := want[route.pattern]
		if !exists {
			continue
		}
		if route.policy != policy {
			t.Errorf("operation-proof route %q policy = %v, want %v", route.pattern, route.policy, policy)
		}
		delete(want, route.pattern)
	}
	for pattern := range want {
		t.Errorf("operation-proof route %q is missing from the API registry", pattern)
	}
}

func stringsOfA(length int) string { return strings.Repeat("a", length) }

func stringsOfB(length int) string { return strings.Repeat("b", length) }

var _ ownerActionCeremonyWorkflow = (*operationProofAPICeremony)(nil)
