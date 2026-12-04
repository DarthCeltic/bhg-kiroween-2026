package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type fakePayPalQualification struct {
	readiness      execution.PayPalQualificationReadiness
	runs           execution.PayPalSandboxQualificationRuns
	plan           execution.PayPalSandboxQualificationPlan
	result         execution.PayPalSandboxQualificationResult
	prepareErr     error
	runErr         error
	runsErr        error
	readinessCalls int
	listRunsCalls  int
	listRunsLimit  int
	prepareCalls   int
	runCalls       int
	cancelled      string
	confirmation   execution.PayPalSandboxQualificationConfirmation
}

func (f *fakePayPalQualification) Readiness(context.Context) (execution.PayPalQualificationReadiness, error) {
	f.readinessCalls++
	return f.readiness, nil
}

func (f *fakePayPalQualification) ListRuns(_ context.Context, limit int) (execution.PayPalSandboxQualificationRuns, error) {
	f.listRunsCalls++
	f.listRunsLimit = limit
	return f.runs, f.runsErr
}

func (f *fakePayPalQualification) Prepare(_ context.Context, _ execution.PayPalQualificationDraftInput) (execution.PayPalSandboxQualificationPlan, error) {
	f.prepareCalls++
	return f.plan, f.prepareErr
}

func (f *fakePayPalQualification) Run(_ context.Context, runID string, confirmation execution.PayPalSandboxQualificationConfirmation) (execution.PayPalSandboxQualificationResult, error) {
	f.runCalls++
	f.confirmation = confirmation
	if f.result.RunID != "" && runID != f.result.RunID {
		return execution.PayPalSandboxQualificationResult{}, errors.New("unexpected synthetic run id")
	}
	return f.result, f.runErr
}

func (f *fakePayPalQualification) Cancel(runID string) {
	f.cancelled = runID
}

func TestPayPalQualificationAPIRequiresExactRunAndPreservesAmbiguousResult(t *testing.T) {
	service := &fakePayPalQualification{
		readiness: execution.PayPalQualificationReadiness{
			Ready: true, LedgerIntegrityVerified: true, CallbackURL: "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity/callback",
			Blockers: []string{},
		},
		runs: execution.PayPalSandboxQualificationRuns{
			ReadOnly: true,
			Runs: []execution.PayPalSandboxQualificationRunSummary{{
				RunID: "pqr_0123456789abcdef0123456789abcdef", State: "unknown",
				StopReason: "provider_write_may_have_reached_paypal", InvoiceNumber: "BHGQ-0123456789abcdef",
				MaxPossibleDrafts: 2, ProviderStateChangeAttempted: true, NormalDispatchEnabled: false,
				AdapterGate: "not_qualified", ReceiptReference: "paypal-sandbox-qualification:pqr_0123456789abcdef0123456789abcdef",
			}},
		},
		plan: execution.PayPalSandboxQualificationPlan{
			RunID: "pqr_0123456789abcdef0123456789abcdef", ConfirmationPhrase: "RUN SANDBOX QUALIFICATION pqr_0123456789abcdef0123456789abcdef",
			PayloadSHA256: strings.Repeat("a", 64), ProviderDraftMayRemain: true, MaxPossibleDrafts: 2,
		},
		result: execution.PayPalSandboxQualificationResult{
			RunID: "pqr_0123456789abcdef0123456789abcdef", State: "unknown", StopReason: "receipt_persistence_failed_after_run",
			InvoiceAPICalls: 2, ProviderStateChangeAttempted: true, NormalDispatchEnabled: false,
			AdapterGate: "not_qualified", ReceiptPathReference: "paypal-sandbox-qualification:pqr_0123456789abcdef0123456789abcdef",
		},
		runErr: execution.ErrPayPalQualificationReceipt,
	}
	handler := newQualificationAPITestHandler(t, service)

	readinessResponse := httptest.NewRecorder()
	handler.ServeHTTP(readinessResponse, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/paypal/qualification", nil))
	if readinessResponse.Code != http.StatusOK || service.readinessCalls != 1 {
		t.Fatalf("GET PayPal qualification readiness = status %d calls %d, want 200 and one local readiness read", readinessResponse.Code, service.readinessCalls)
	}

	runsResponse := httptest.NewRecorder()
	handler.ServeHTTP(runsResponse, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/paypal/qualification/runs", nil))
	if runsResponse.Code != http.StatusOK || !strings.Contains(runsResponse.Body.String(), `"state":"unknown"`) || !strings.Contains(runsResponse.Body.String(), `"normal_dispatch_enabled":false`) {
		t.Fatalf("GET PayPal qualification run history = status %d body %s, want redacted UNKNOWN history with dispatch disabled", runsResponse.Code, runsResponse.Body.String())
	}

	prepareResponse := httptest.NewRecorder()
	handler.ServeHTTP(prepareResponse, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/qualification/plans", `{"draft":{"invoicer_email":"sb-merchant@business.example.com","recipient_email":"sb-buyer@personal.example.com"}}`))
	if prepareResponse.Code != http.StatusOK || service.prepareCalls != 1 || prepareResponse.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("POST PayPal qualification plan = status %d calls %d Cache-Control %q, want 200, no-store, and one transient plan", prepareResponse.Code, service.prepareCalls, prepareResponse.Header().Get("Cache-Control"))
	}

	confirmationBody := `{"owner_confirmed":true,"run_id":"pqr_0123456789abcdef0123456789abcdef","account_reference":"acct_short","identity_check_id":"pai_0123456789abcdef0123456789abcdef","callback_url":"http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity/callback","payload_sha256":"` + strings.Repeat("a", 64) + `","confirmation_phrase":"RUN SANDBOX QUALIFICATION pqr_0123456789abcdef0123456789abcdef"}`
	runResponse := httptest.NewRecorder()
	handler.ServeHTTP(runResponse, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/qualification/runs/pqr_0123456789abcdef0123456789abcdef", confirmationBody))
	if runResponse.Code != http.StatusOK || service.runCalls != 1 || !service.confirmation.OwnerConfirmed || service.result.State != "unknown" || !strings.Contains(runResponse.Body.String(), "receipt_persistence_failed_after_run") {
		t.Fatalf("POST PayPal qualification run = status %d calls %d body %s, want retained UNKNOWN result and no error masking", runResponse.Code, service.runCalls, runResponse.Body.String())
	}
	if strings.Contains(runResponse.Body.String(), "synthetic-secret") || !strings.Contains(runResponse.Body.String(), `"normal_dispatch_enabled":false`) {
		t.Errorf("POST PayPal qualification run response = %s, want no secret and normal dispatch disabled", runResponse.Body.String())
	}

	cancelResponse := httptest.NewRecorder()
	handler.ServeHTTP(cancelResponse, localWriteRequest(http.MethodDelete, "/api/v1/execution/paypal/qualification/plans/pqr_0123456789abcdef0123456789abcdef", ""))
	if cancelResponse.Code != http.StatusNoContent || service.cancelled != service.plan.RunID {
		t.Errorf("DELETE PayPal qualification plan = status %d cancelled %q, want 204 and exact run id", cancelResponse.Code, service.cancelled)
	}
}

func TestPayPalQualificationAPIRejectsBadOriginBeforePlanRequest(t *testing.T) {
	service := &fakePayPalQualification{}
	handler := newQualificationAPITestHandler(t, service)
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/execution/paypal/qualification/plans", strings.NewReader(`{"draft":{}}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://attacker.example")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || service.prepareCalls != 0 {
		t.Fatalf("POST PayPal qualification from unexpected Origin = status %d prepare calls %d, want 403 and zero plan operations", response.Code, service.prepareCalls)
	}
}

func newQualificationAPITestHandler(t *testing.T, service *fakePayPalQualification) http.Handler {
	t.Helper()
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualification(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		learning.NewOllama(), nil, nil, nil, service, nil,
		"127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualification() error = %v, want nil", err)
	}
	return qualifyAPIHandlerForTest(handler)
}
