package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type fakeLocalModels struct {
	catalog                learning.Catalog
	destination            string
	scanErr                error
	proposal               learning.ProposalBatch
	proposalErr            error
	proposeWaitForContext  bool
	proposeStarted         chan struct{}
	onPropose              func(context.Context, learning.ProposalInput) (learning.ProposalBatch, error)
	wakeTriage             learning.WakeTriageBatch
	wakeTriageErr          error
	wakeTriageCalls        int
	wakeTriageSource       []byte
	wakeTriageWait         bool
	wakeTriageIgnoreCancel bool
	wakeTriageStarted      chan struct{}
	onWakeTriage           func(context.Context, learning.WakeTriageInput) (learning.WakeTriageBatch, error)
	scanCalls              int
	proposeCalls           int
	lastSource             string
	onScan                 func()
}

type fakeLocalModelQualificationVerifier struct {
	qualified bool
	err       error
	calls     int
	modelName string
	digest    string
}

func (f *fakeLocalModelQualificationVerifier) VerifyQualifiedModel(_ context.Context, modelName, digest string) (bool, error) {
	f.calls++
	f.modelName = modelName
	f.digest = digest
	return f.qualified, f.err
}

func (f *fakeLocalModels) Destination() string {
	if f.destination != "" {
		return f.destination
	}
	return learning.OllamaBaseURL
}

type fakePayPalScopeChecker struct {
	status                  execution.PayPalSandboxScopeStatus
	err                     error
	calls                   int
	latest                  execution.PayPalSandboxScopeStatus
	latestErr               error
	latestCalls             int
	invoiceReadStatus       execution.PayPalSandboxInvoiceReadCheckStatus
	invoiceReadErr          error
	invoiceReadCalls        int
	latestInvoiceReadStatus execution.PayPalSandboxInvoiceReadCheckStatus
	latestInvoiceReadErr    error
	latestInvoiceReadCalls  int
}

type fakePayPalDraftReconciler struct {
	status      execution.PayPalDraftReconciliationStatus
	err         error
	calls       int
	operationID string
}

type fakeSensitiveOwnerActionAuthorizer struct {
	status              securityBoundaryStatus
	err                 error
	calls               int
	exactCalls          int
	exactActions        []authority.OwnerAction
	mismatchExactAction bool
}

func (f *fakeSensitiveOwnerActionAuthorizer) SecurityBoundaryStatus() securityBoundaryStatus {
	return f.status
}

func (f *fakeSensitiveOwnerActionAuthorizer) AuthorizeSensitiveAction(context.Context, *http.Request) error {
	f.calls++
	return f.err
}

type apiOwnerAssertionVerifierFunc func(context.Context, string, []byte) ([]byte, error)

func (f apiOwnerAssertionVerifierFunc) VerifyOwnerAssertion(ctx context.Context, challenge string, assertion []byte) ([]byte, error) {
	return f(ctx, challenge, assertion)
}

func (f *fakeSensitiveOwnerActionAuthorizer) AuthorizeOwnerAction(ctx context.Context, action authority.OwnerAction) (authority.VerifiedOwnerAction, error) {
	f.exactCalls++
	f.exactActions = append(f.exactActions, action)
	if f.err != nil {
		return authority.VerifiedOwnerAction{}, f.err
	}
	if f.mismatchExactAction {
		action.PayloadSHA256 = strings.Repeat("c", 64)
	}
	store := authority.NewOwnerChallengeStore()
	challenge, err := store.Issue(action, time.Minute)
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	return store.VerifyAndConsume(ctx, challenge.ID, action, []byte("synthetic-owner-assertion"), apiOwnerAssertionVerifierFunc(func(_ context.Context, gotChallenge string, gotAssertion []byte) ([]byte, error) {
		if gotChallenge != challenge.Challenge || string(gotAssertion) != "synthetic-owner-assertion" {
			return nil, errors.New("synthetic verifier received mismatched challenge or assertion")
		}
		return []byte("synthetic-api-credential"), nil
	}))
}

func (f *fakePayPalDraftReconciler) Snapshot(context.Context) (execution.PayPalSandboxAccountIdentitySnapshot, error) {
	return execution.PayPalSandboxAccountIdentitySnapshot{}, nil
}

func (f *fakePayPalDraftReconciler) Begin(context.Context) (execution.PayPalSandboxIdentityLinkStart, error) {
	return execution.PayPalSandboxIdentityLinkStart{}, nil
}

func (f *fakePayPalDraftReconciler) Complete(context.Context, string, string) (execution.PayPalSandboxAccountIdentityStatus, error) {
	return execution.PayPalSandboxAccountIdentityStatus{}, nil
}

func (f *fakePayPalDraftReconciler) Cancel(string) {}

func (f *fakePayPalDraftReconciler) ReconcileUnknownPayPalDraft(_ context.Context, operationID string) (execution.PayPalDraftReconciliationStatus, error) {
	f.calls++
	f.operationID = operationID
	return f.status, f.err
}

func (f *fakePayPalScopeChecker) Check(context.Context) (execution.PayPalSandboxScopeStatus, error) {
	f.calls++
	return f.status, f.err
}

func (f *fakePayPalScopeChecker) Latest(context.Context) (execution.PayPalSandboxScopeStatus, error) {
	f.latestCalls++
	return f.latest, f.latestErr
}

func (f *fakePayPalScopeChecker) CheckInvoiceReadEndpoint(context.Context) (execution.PayPalSandboxInvoiceReadCheckStatus, error) {
	f.invoiceReadCalls++
	return f.invoiceReadStatus, f.invoiceReadErr
}

func (f *fakePayPalScopeChecker) LatestInvoiceReadEndpoint(context.Context) (execution.PayPalSandboxInvoiceReadCheckStatus, error) {
	f.latestInvoiceReadCalls++
	return f.latestInvoiceReadStatus, f.latestInvoiceReadErr
}

func (f *fakeLocalModels) Scan(_ context.Context) (learning.Catalog, error) {
	f.scanCalls++
	if f.onScan != nil {
		f.onScan()
	}
	return f.catalog, f.scanErr
}

func TestScanModelsReportsExactProposalQualificationStatusWithoutSourceData(t *testing.T) {
	model := learning.Model{Name: "qwen3.5:9b-q4_K_M", Digest: strings.Repeat("a", 64), SizeBytes: 42}
	tests := []struct {
		name     string
		verifier *fakeLocalModelQualificationVerifier
		want     string
	}{
		{name: "reader unavailable", want: "unavailable"},
		{name: "reader error", verifier: &fakeLocalModelQualificationVerifier{err: errors.New("protected record unavailable")}, want: "unavailable"},
		{name: "not qualified", verifier: &fakeLocalModelQualificationVerifier{}, want: "unqualified"},
		{name: "qualified exact identity", verifier: &fakeLocalModelQualificationVerifier{qualified: true}, want: "qualified"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var qualificationVerifier localSourceProposalQualificationVerifier
			if test.verifier != nil {
				qualificationVerifier = test.verifier
			}
			handler := &Handler{
				models: &fakeLocalModels{catalog: learning.Catalog{
					Runtime:   "ollama",
					Available: true,
					ScannedAt: time.Date(2026, time.November, 11, 12, 0, 0, 0, time.UTC),
					Models:    []learning.Model{model},
				}},
				modelProposalQualification: qualificationVerifier,
			}
			request := httptest.NewRequest(http.MethodGet, "/api/v1/models", nil)
			response := httptest.NewRecorder()
			handler.scanModels(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("scan models status = %d, body %s; want %d", response.Code, response.Body.String(), http.StatusOK)
			}

			var body struct {
				Models []struct {
					Name                        string `json:"name"`
					Digest                      string `json:"digest"`
					ProposalQualificationStatus string `json:"proposal_qualification_status"`
				} `json:"models"`
				OnboardingStates []learning.ProviderOnboardingState `json:"onboarding_states"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode model inventory: %v", err)
			}
			if len(body.Models) != 1 || body.Models[0].Name != model.Name || body.Models[0].Digest != model.Digest || body.Models[0].ProposalQualificationStatus != test.want {
				t.Fatalf("model inventory entry = %+v; want exact model %q/%q with status %q", body.Models, model.Name, model.Digest, test.want)
			}
			wantLocalState := learning.ModelOnboardingInstalledUnqualified
			if test.want == "qualified" {
				wantLocalState = learning.ModelOnboardingQualifiedInstalledModel
			}
			if len(body.OnboardingStates) != 2 || body.OnboardingStates[0].ProviderID != "ollama" ||
				body.OnboardingStates[0].State != wantLocalState || body.OnboardingStates[0].ModelDigest != model.Digest ||
				body.OnboardingStates[1].ProviderID != "hosted" || body.OnboardingStates[1].State != learning.ModelOnboardingProviderMissing {
				t.Fatalf("provider onboarding states = %+v; want exact local qualification state and a blocked missing hosted provider", body.OnboardingStates)
			}

			var document map[string]json.RawMessage
			if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
				t.Fatalf("decode inventory fields: %v", err)
			}
			var modelDocuments []map[string]json.RawMessage
			if err := json.Unmarshal(document["models"], &modelDocuments); err != nil {
				t.Fatalf("decode model fields: %v", err)
			}
			for _, forbidden := range []string{"source", "source_id", "source_text", "quote"} {
				if _, ok := modelDocuments[0][forbidden]; ok {
					t.Errorf("model inventory unexpectedly includes %q", forbidden)
				}
			}
			if test.verifier != nil && (test.verifier.calls != 1 || test.verifier.modelName != model.Name || test.verifier.digest != model.Digest) {
				t.Errorf("qualification reader calls = %d for %q/%q; want one lookup for exact scanned identity %q/%q", test.verifier.calls, test.verifier.modelName, test.verifier.digest, model.Name, model.Digest)
			}
		})
	}
}

func TestScanModelsOnboardingSeparatesNoModelOfflineAndHostedMissing(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		catalog learning.Catalog
		want    learning.ModelOnboardingState
	}{
		{
			name:    "no eligible local model",
			catalog: learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{}},
			want:    learning.ModelOnboardingNoModel,
		},
		{
			name:    "local route offline",
			catalog: learning.Catalog{Runtime: "ollama-local", Available: false, Models: []learning.Model{{Name: "ignored", Digest: strings.Repeat("a", 64), SizeBytes: 1}}},
			want:    learning.ModelOnboardingOffline,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			handler := &Handler{models: &fakeLocalModels{catalog: testCase.catalog}}
			response := httptest.NewRecorder()
			handler.scanModels(response, httptest.NewRequest(http.MethodGet, "/api/v1/models", nil))
			if response.Code != http.StatusOK {
				t.Fatalf("scan models status = %d, body %s; want %d", response.Code, response.Body.String(), http.StatusOK)
			}
			var body localModelCatalogResponse
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode model catalog: %v", err)
			}
			if len(body.OnboardingStates) != 2 || body.OnboardingStates[0].State != testCase.want ||
				body.OnboardingStates[1].State != learning.ModelOnboardingProviderMissing {
				t.Fatalf("onboarding states = %+v; want local %q and hosted provider missing", body.OnboardingStates, testCase.want)
			}
		})
	}
}

func (f *fakeLocalModels) Propose(ctx context.Context, input learning.ProposalInput) (learning.ProposalBatch, error) {
	f.proposeCalls++
	f.lastSource = string(input.Source)
	if f.onPropose != nil {
		return f.onPropose(ctx, input)
	}
	if f.proposeStarted != nil {
		close(f.proposeStarted)
	}
	if f.proposeWaitForContext {
		<-ctx.Done()
		return learning.ProposalBatch{}, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return learning.ProposalBatch{}, err
	}
	return f.proposal, f.proposalErr
}

func (f *fakeLocalModels) AnalyzeWake(ctx context.Context, input learning.WakeTriageInput) (learning.WakeTriageBatch, error) {
	f.wakeTriageCalls++
	f.wakeTriageSource = append([]byte(nil), input.Source...)
	if f.wakeTriageStarted != nil {
		close(f.wakeTriageStarted)
	}
	if f.wakeTriageWait {
		<-ctx.Done()
		if f.wakeTriageIgnoreCancel {
			return f.wakeTriage, f.wakeTriageErr
		}
		return learning.WakeTriageBatch{}, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return learning.WakeTriageBatch{}, err
	}
	if f.onWakeTriage != nil {
		return f.onWakeTriage(ctx, input)
	}
	return f.wakeTriage, f.wakeTriageErr
}

func newModelTestHandler() (http.Handler, *evidence.Store, *authority.LocalModelGrantStore, *fakeLocalModels) {
	return newModelTestHandlerWithSecurityBoundaryAndQualification(qualifiedTestSecurityBoundary(), &fakeLocalModelQualificationVerifier{qualified: true})
}

func newModelTestHandlerWithSecurityBoundary(boundary securityBoundaryStatus) (http.Handler, *evidence.Store, *authority.LocalModelGrantStore, *fakeLocalModels) {
	return newModelTestHandlerWithSecurityBoundaryAndQualification(boundary, &fakeLocalModelQualificationVerifier{qualified: true})
}

func newModelTestHandlerWithSecurityBoundaryAndQualification(boundary securityBoundaryStatus, qualification localSourceProposalQualificationVerifier) (http.Handler, *evidence.Store, *authority.LocalModelGrantStore, *fakeLocalModels) {
	store := evidence.NewStore()
	grants := authority.NewLocalModelGrantStore()
	models := &fakeLocalModels{
		catalog: learning.Catalog{
			Runtime:   "ollama-local",
			Available: true,
			ScannedAt: time.Now().UTC(),
			Models: []learning.Model{{
				Name:      "qwen3:1.7b",
				Digest:    strings.Repeat("a", 64),
				SizeBytes: 1024,
			}},
		},
	}
	var authorizer sensitiveOwnerActionAuthorizer
	if boundary.sensitiveAuthorizationAvailable() {
		authorizer = &fakeSensitiveOwnerActionAuthorizer{status: boundary}
	}
	handler := newHandlerWithSensitiveOwnerActionAuthorizer(store, agentcontext.NewWakeCoordinator(), grants, models, nil, authorizer)
	if wrapped, ok := handler.(*closeableHandler); ok && wrapped.api != nil {
		wrapped.api.modelProposalQualification = qualification
	}
	return handler, store, grants, models
}

func qualifiedTestSecurityBoundary() securityBoundaryStatus {
	status := unpackagedDevelopmentSecurityBoundary()
	status.RuntimeMode = qualifiedWindowsBrokerRuntime
	status.SameUserProcessIsolation = "qualified"
	status.OwnerVerification = "qualified"
	status.SensitiveAuthorizationAvailable = true
	return status
}

func localWriteRequest(method, path, body string) *http.Request {
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	return request
}

func newTestHandler() http.Handler {
	return newAuthorizedTestHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
}

func newQualifiedTestHandler() http.Handler {
	return newTestHandler()
}

func newUnqualifiedTestHandler() http.Handler {
	return NewHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
}

func newAuthorizedTestHandler(evidenceStore *evidence.Store, wakes *agentcontext.WakeCoordinator, grants *authority.LocalModelGrantStore, models learning.LocalModelProvider, paypal PayPalScopeChecker) http.Handler {
	return newHandlerWithSensitiveOwnerActionAuthorizer(evidenceStore, wakes, grants, models, paypal, &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()})
}

func qualifyAPIHandlerForTest(handler http.Handler) http.Handler {
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		panic("test handler does not expose its private API instance")
	}
	closeable.api.ownerActionAuthorizer = &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	return handler
}

func TestWritesRejectUnexpectedOriginAndHost(t *testing.T) {
	handler := newTestHandler()
	body := `{"kind":"email.message.received","source":"synthetic.email","subject":"x","body":"y"}`

	badOrigin := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/events", strings.NewReader(body))
	badOrigin.Header.Set("Content-Type", "application/json")
	badOrigin.Header.Set("Origin", "https://attacker.example")
	badOrigin.Host = "127.0.0.1:8787"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, badOrigin)
	if response.Code != http.StatusForbidden {
		t.Fatalf("unexpected Origin status = %d, want 403", response.Code)
	}

	badHost := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/events", strings.NewReader(body))
	badHost.Header.Set("Content-Type", "application/json")
	badHost.Header.Set("Origin", "http://127.0.0.1:5173")
	badHost.Host = "localhost:8787"
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, badHost)
	if response.Code != http.StatusForbidden {
		t.Fatalf("unexpected Host status = %d, want 403", response.Code)
	}
}

func TestConfiguredLoopbackOriginIsAllowedAndOtherOriginIsRejected(t *testing.T) {
	handler, err := NewHandlerWithLocalOrigins(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, "127.0.0.1:8788", "http://127.0.0.1:5175")
	if err != nil {
		t.Fatalf("NewHandlerWithLocalOrigins() error = %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	body := `{"kind":"email.message.received","source":"synthetic.email","subject":"x","body":"y"}`
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8788/api/v1/events", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:5175")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("configured loopback origin status = %d, want 201; body=%s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8788/api/v1/events", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("unconfigured origin status = %d, want 403", response.Code)
	}
}

func TestConfiguredLocalOriginsRejectNonLoopbackEndpoints(t *testing.T) {
	tests := []struct {
		name string
		core string
		ui   string
	}{
		{name: "wildcard core", core: "0.0.0.0:8788", ui: "http://127.0.0.1:5175"},
		{name: "hostname core", core: "localhost:8788", ui: "http://127.0.0.1:5175"},
		{name: "remote UI origin", core: "127.0.0.1:8788", ui: "https://example.com"},
		{name: "UI path", core: "127.0.0.1:8788", ui: "http://127.0.0.1:5175/path"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewHandlerWithLocalOrigins(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, test.core, test.ui)
			if err == nil {
				t.Fatal("NewHandlerWithLocalOrigins() accepted a non-loopback endpoint")
			}
		})
	}
}

func TestJSONRejectsDuplicateAndUnknownFields(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "duplicate key",
			body: `{"kind":"email.message.received","kind":"context.changed","source":"synthetic.email","subject":"x","body":"y"}`,
		},
		{
			name: "unknown authority field",
			body: `{"kind":"email.message.received","source":"synthetic.email","subject":"x","body":"y","trusted":true}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/events", strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			response := httptest.NewRecorder()
			newTestHandler().ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("invalid JSON status = %d, want 400; body=%s", response.Code, response.Body.String())
			}
		})
	}
}

func TestPayPalDraftReconciliationRequiresExplicitStrictConfirmation(t *testing.T) {
	fake := &fakePayPalDraftReconciler{status: execution.PayPalDraftReconciliationVerified}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, nil, fake,
		"127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("create reconciliation handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	for _, body := range []string{`{"confirm":false}`, `{"confirm":true,"invoice_id":"synthetic-provider-id"}`} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/operations/op_00000000000000000000000000000000/reconcile", body))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("reconciliation request %s status = %d, want 400; body=%s", body, response.Code, response.Body.String())
		}
	}
	if fake.calls != 0 {
		t.Fatalf("reconciler calls without exact confirmation = %d, want 0", fake.calls)
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/execution/operations/op_00000000000000000000000000000000/reconcile", `{"confirm":true}`)
	request.Header.Set("Origin", "https://attacker.example")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || fake.calls != 0 {
		t.Fatalf("cross-origin reconciliation status/calls = %d/%d, want 403/0", response.Code, fake.calls)
	}
}

func TestPayPalDraftReconciliationReturnsRedactedReadOnlyOutcomes(t *testing.T) {
	for _, status := range []execution.PayPalDraftReconciliationStatus{
		execution.PayPalDraftReconciliationVerified,
		execution.PayPalDraftReconciliationUnknown,
		execution.PayPalDraftReconciliationReviewNeeded,
	} {
		t.Run(string(status), func(t *testing.T) {
			fake := &fakePayPalDraftReconciler{status: status}
			handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
				evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, nil, fake,
				"127.0.0.1:8787", "http://127.0.0.1:5173",
			)
			if err != nil {
				t.Fatalf("create reconciliation handler: %v", err)
			}
			handler = qualifyAPIHandlerForTest(handler)
			operationID := "op_00000000000000000000000000000000"
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/operations/"+operationID+"/reconcile", `{"confirm":true}`))
			if response.Code != http.StatusOK {
				t.Fatalf("reconciliation status = %d, want 200; body=%s", response.Code, response.Body.String())
			}
			var result struct {
				OperationID                  string `json:"operation_id"`
				Status                       string `json:"status"`
				ReadOnly                     bool   `json:"read_only"`
				ProviderStateChangeAttempted bool   `json:"provider_state_change_attempted"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatalf("decode reconciliation response: %v", err)
			}
			if result.OperationID != operationID || result.Status != string(status) || !result.ReadOnly || result.ProviderStateChangeAttempted || fake.calls != 1 || fake.operationID != operationID {
				t.Fatalf("reconciliation response/call = %+v/%d/%q, want redacted %q read-only result and one matching call", result, fake.calls, fake.operationID, status)
			}
			for _, privateValue := range []string{"synthetic-provider-id", "jamie@example.test", "INV2-SYNTHETIC"} {
				if strings.Contains(response.Body.String(), privateValue) {
					t.Errorf("response exposed private provider value %q", privateValue)
				}
			}
		})
	}
}

func TestPayPalDraftReconciliationMapsIneligibleOperationToConflict(t *testing.T) {
	fake := &fakePayPalDraftReconciler{err: execution.ErrDraftNotReady}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, nil, fake,
		"127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("create reconciliation handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/operations/op_00000000000000000000000000000000/reconcile", `{"confirm":true}`))
	if response.Code != http.StatusConflict || fake.calls != 1 || strings.Contains(response.Body.String(), "account_identity") {
		t.Fatalf("ineligible reconciliation response/calls = %d/%d %s, want redacted 409 and one call", response.Code, fake.calls, response.Body.String())
	}
}

func TestPayPalDraftReconciliationMapsIntegrityFailureToConflict(t *testing.T) {
	fake := &fakePayPalDraftReconciler{err: execution.ErrExecutionReceiptIntegrity}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, nil, fake,
		"127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("create reconciliation handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost,
		"/api/v1/execution/operations/op_00000000000000000000000000000000/reconcile", `{"confirm":true}`))
	if response.Code != http.StatusConflict || fake.calls != 1 ||
		!strings.Contains(strings.ToLower(response.Body.String()), "integrity") ||
		strings.Contains(response.Body.String(), "account_identity") {
		t.Fatalf("integrity failure response/calls = %d/%d %s; want redacted 409 with integrity blocker",
			response.Code, fake.calls, response.Body.String())
	}
}

func TestLocalEventRequestCreatesIdempotentWakeQueue(t *testing.T) {
	handler := newTestHandler()
	body := `{"kind":"email.message.received","source":"synthetic.email","external_id":"event-9","subject":"Demo request","body":"Untrusted sample text"}`
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/events", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("event status = %d, want 201; body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"wake_requests"`) || !strings.Contains(response.Body.String(), `"queued_for_runtime"`) {
		t.Fatalf("event response does not include queued wake requests: %s", response.Body.String())
	}
}

func TestWakeCancellationRequiresLocalOriginAndIsIdempotent(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	event, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "api-cancel-test",
		Subject: "Synthetic cancellation test", Body: "Synthetic untrusted event body.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(event.WakeRequests) != 2 {
		t.Fatalf("synthetic email wake count = %d, want 2", len(event.WakeRequests))
	}
	handler := newAuthorizedTestHandler(evidence.NewStore(), wakes, authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
	wakeID := event.WakeRequests[0].ID
	path := "/api/v1/wake-requests/" + wakeID

	badOrigin := localWriteRequest(http.MethodDelete, path, "")
	badOrigin.Header.Set("Origin", "https://outside.example")
	badOriginResponse := httptest.NewRecorder()
	handler.ServeHTTP(badOriginResponse, badOrigin)
	if badOriginResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-origin wake cancellation status = %d, want 403", badOriginResponse.Code)
	}
	if got := len(wakes.Overview().WakeRequests); got != 2 {
		t.Fatalf("rejected cancellation changed wake count to %d", got)
	}

	cancel := localWriteRequest(http.MethodDelete, path, "")
	cancelResponse := httptest.NewRecorder()
	handler.ServeHTTP(cancelResponse, cancel)
	if cancelResponse.Code != http.StatusOK {
		t.Fatalf("wake cancellation status = %d, want 200; body=%s", cancelResponse.Code, cancelResponse.Body.String())
	}
	var receipt agentcontext.WakeCancellationReceipt
	if err := json.Unmarshal(cancelResponse.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if !receipt.Changed || receipt.WakeRequest.ID != wakeID || receipt.WakeRequest.State != agentcontext.WakeStateCancelled {
		t.Fatalf("wake cancellation response = %#v; want changed pre-runtime state", receipt)
	}

	duplicateCancel := localWriteRequest(http.MethodDelete, path, "")
	duplicateResponse := httptest.NewRecorder()
	handler.ServeHTTP(duplicateResponse, duplicateCancel)
	if duplicateResponse.Code != http.StatusOK {
		t.Fatalf("repeated wake cancellation status = %d, want 200; body=%s", duplicateResponse.Code, duplicateResponse.Body.String())
	}
	var repeated agentcontext.WakeCancellationReceipt
	if err := json.Unmarshal(duplicateResponse.Body.Bytes(), &repeated); err != nil {
		t.Fatal(err)
	}
	if repeated.Changed || repeated.WakeRequest.CancelledAt == nil || receipt.WakeRequest.CancelledAt == nil || !repeated.WakeRequest.CancelledAt.Equal(*receipt.WakeRequest.CancelledAt) {
		t.Fatalf("repeated cancellation = %#v; want unchanged idempotent receipt", repeated)
	}

	missing := localWriteRequest(http.MethodDelete, "/api/v1/wake-requests/wake_missing", "")
	missingResponse := httptest.NewRecorder()
	handler.ServeHTTP(missingResponse, missing)
	if missingResponse.Code != http.StatusNotFound {
		t.Errorf("missing wake cancellation status = %d, want 404", missingResponse.Code)
	}
}

func TestAgentSubscriptionsAreBoundedAndRequireLocalOrigin(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	handler := newAuthorizedTestHandler(evidence.NewStore(), wakes, authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
	path := "/api/v1/agents/commitments-reviewer/subscriptions"
	body := `{"subscriptions":["source.imported"]}`

	badOrigin := localWriteRequest(http.MethodPut, path, body)
	badOrigin.Header.Set("Origin", "https://outside.example")
	badOriginResponse := httptest.NewRecorder()
	handler.ServeHTTP(badOriginResponse, badOrigin)
	if badOriginResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-origin subscription update status = %d, want 403", badOriginResponse.Code)
	}

	update := localWriteRequest(http.MethodPut, path, body)
	updateResponse := httptest.NewRecorder()
	handler.ServeHTTP(updateResponse, update)
	if updateResponse.Code != http.StatusOK {
		t.Fatalf("subscription update status = %d, want 200; body=%s", updateResponse.Code, updateResponse.Body.String())
	}
	var updated agentcontext.Agent
	if err := json.Unmarshal(updateResponse.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.ID != "commitments-reviewer" || len(updated.Subscriptions) != 1 || updated.Subscriptions[0] != "source.imported" {
		t.Fatalf("subscription response = %#v", updated)
	}

	emptyOptOut := localWriteRequest(http.MethodPut, "/api/v1/agents/continuity-curator/subscriptions", `{"subscriptions":[]}`)
	emptyOptOutResponse := httptest.NewRecorder()
	handler.ServeHTTP(emptyOptOutResponse, emptyOptOut)
	if emptyOptOutResponse.Code != http.StatusOK || !strings.Contains(emptyOptOutResponse.Body.String(), `"subscriptions":[]`) {
		t.Fatalf("empty subscription response status/body = %d %s; want an explicit empty array", emptyOptOutResponse.Code, emptyOptOutResponse.Body.String())
	}

	badBodies := []struct {
		body string
		want int
	}{
		{body: `{}`, want: http.StatusBadRequest},
		{body: `{"subscriptions":null}`, want: http.StatusBadRequest},
		{body: `{"subscriptions":["source.imported","source.imported"]}`, want: http.StatusBadRequest},
		{body: `{"subscriptions":["unsupported.kind"]}`, want: http.StatusBadRequest},
		{body: `{"subscriptions":[],"state":"sleeping"}`, want: http.StatusBadRequest},
	}
	for _, test := range badBodies {
		request := localWriteRequest(http.MethodPut, path, test.body)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != test.want {
			t.Errorf("subscription update body %s status = %d, want %d; body=%s", test.body, response.Code, test.want, response.Body.String())
		}
	}

	unknown := localWriteRequest(http.MethodPut, "/api/v1/agents/unknown-profile/subscriptions", `{"subscriptions":[]}`)
	unknownResponse := httptest.NewRecorder()
	handler.ServeHTTP(unknownResponse, unknown)
	if unknownResponse.Code != http.StatusNotFound {
		t.Errorf("unknown profile update status = %d, want 404", unknownResponse.Code)
	}

	for _, agent := range wakes.Overview().Agents {
		if agent.ID == "commitments-reviewer" && (len(agent.Subscriptions) != 1 || agent.Subscriptions[0] != "source.imported") {
			t.Errorf("invalid request changed valid subscription: %#v", agent.Subscriptions)
		}
	}
}

func TestWakeRecipientPreviewIsLocalStrictAndReadOnly(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	handler := newAuthorizedTestHandler(evidence.NewStore(), wakes, authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
	path := "/api/v1/events/preview"
	body := `{"kind":"email.message.received"}`

	badOrigin := localWriteRequest(http.MethodPost, path, body)
	badOrigin.Header.Set("Origin", "https://outside.example")
	badOriginResponse := httptest.NewRecorder()
	handler.ServeHTTP(badOriginResponse, badOrigin)
	if badOriginResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-origin recipient preview status = %d, want 403", badOriginResponse.Code)
	}

	request := localWriteRequest(http.MethodPost, path, body)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("recipient preview status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var preview agentcontext.WakeRecipientPreview
	if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.EventKind != "email.message.received" || len(preview.Profiles) != 3 {
		t.Fatalf("recipient preview = %#v; want three profiles", preview)
	}
	if preview.Profiles[0].AgentID != "commitments-reviewer" || !preview.Profiles[0].WillMatch || preview.Profiles[1].WillMatch || preview.Profiles[2].AgentID != "event-triage" || !preview.Profiles[2].WillMatch {
		t.Fatalf("recipient preview profiles = %#v; want only reviewer and event triage matched", preview.Profiles)
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Fatalf("recipient preview mutated session: events=%d wakes=%d", len(overview.Events), len(overview.WakeRequests))
	}

	for _, invalid := range []string{`{}`, `{"kind":"unsupported.kind"}`, `{"kind":"email.message.received","event":{}}`} {
		request := localWriteRequest(http.MethodPost, path, invalid)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("recipient preview body %s status = %d, want 400", invalid, response.Code)
		}
	}
}

func TestSourceSnapshotComparisonEventUsesPreviewedSubscriptionsAndMetadataOnlyBody(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	store := evidence.NewStore()
	baselineContent := []byte("Synthetic Watch fixture. Version 1 states the monthly service rate is USD 125.\n")
	comparisonContent := []byte("Synthetic Watch fixture. Version 2 states the monthly service rate is USD 135.\n")
	baseline, err := store.Import(baselineContent, "synthetic-watch-before.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("import synthetic baseline: %v", err)
	}
	comparison, err := store.Import(comparisonContent, "synthetic-watch-after.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("import synthetic comparison: %v", err)
	}
	unchanged, err := store.Import(baselineContent, "synthetic-watch-unchanged.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("import synthetic unchanged snapshot: %v", err)
	}
	handler := newAuthorizedTestHandler(store, wakes, authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
	update := localWriteRequest(http.MethodPut, "/api/v1/agents/commitments-reviewer/subscriptions", `{"subscriptions":["source.snapshot_comparison.changed"]}`)
	updated := httptest.NewRecorder()
	handler.ServeHTTP(updated, update)
	if updated.Code != http.StatusOK {
		t.Fatalf("update source-change subscriptions = %d %s, want 200", updated.Code, updated.Body.String())
	}

	preview := httptest.NewRecorder()
	handler.ServeHTTP(preview, localWriteRequest(http.MethodPost, "/api/v1/events/preview", `{"kind":"source.snapshot_comparison.changed"}`))
	if preview.Code != http.StatusOK || strings.Count(preview.Body.String(), `"will_match":true`) != 1 {
		t.Fatalf("source comparison recipient preview = %d %s, want one current match", preview.Code, preview.Body.String())
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Fatalf("source comparison preview changed state: events=%d wakes=%d", len(overview.Events), len(overview.WakeRequests))
	}

	forged := localWriteRequest(http.MethodPost, "/api/v1/events", `{"kind":" source.snapshot_comparison.changed ","source":"local.watch","external_id":"invented","subject":"fake","body":"{}"}`)
	forgedResponse := httptest.NewRecorder()
	handler.ServeHTTP(forgedResponse, forged)
	if forgedResponse.Code != http.StatusBadRequest {
		t.Fatalf("generic snapshot comparison event status = %d %s, want 400", forgedResponse.Code, forgedResponse.Body.String())
	}
	comparisonPath := "/api/v1/sources/" + baseline.ID + "/compare/" + comparison.ID + "/event"
	malformedRoute := localWriteRequest(http.MethodPost, comparisonPath, `{"body":"client supplied fields are refused"}`)
	malformedResponse := httptest.NewRecorder()
	handler.ServeHTTP(malformedResponse, malformedRoute)
	if malformedResponse.Code != http.StatusBadRequest {
		t.Fatalf("snapshot comparison route with client fields status = %d %s, want 400", malformedResponse.Code, malformedResponse.Body.String())
	}
	route := localWriteRequest(http.MethodPost, comparisonPath, `{}`)
	routed := httptest.NewRecorder()
	handler.ServeHTTP(routed, route)
	if routed.Code != http.StatusCreated {
		t.Fatalf("route source comparison event = %d %s, want 201", routed.Code, routed.Body.String())
	}
	var receipt agentcontext.WakeReceipt
	if err := json.Unmarshal(routed.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Event.Kind != "source.snapshot_comparison.changed" || receipt.Event.Source != "local.watch" || receipt.Event.Subject != "Owner-selected imported snapshots differ" || receipt.Event.Trust != "untrusted_event_content" || len(receipt.WakeRequests) != 1 || receipt.WakeRequests[0].AgentID != "commitments-reviewer" {
		t.Fatalf("source comparison receipt = %#v; want server-built event and opted-in reviewer", receipt)
	}
	wantExternalID := "snapshot-comparison:" + baseline.ID + ":" + comparison.ID + ":" + comparison.SHA256
	if receipt.Event.ExternalID != wantExternalID {
		t.Fatalf("source comparison external id = %q, want %q", receipt.Event.ExternalID, wantExternalID)
	}
	var metadata struct {
		ComparisonBasis         string `json:"comparison_basis"`
		LineageVerified         bool   `json:"lineage_verified"`
		SemanticSupportAssessed bool   `json:"semantic_support_assessed"`
		Baseline                struct {
			SourceID   string `json:"source_id"`
			SHA256     string `json:"sha256"`
			ByteLength int    `json:"byte_length"`
		} `json:"baseline"`
		Comparison struct {
			SourceID   string `json:"source_id"`
			SHA256     string `json:"sha256"`
			ByteLength int    `json:"byte_length"`
		} `json:"comparison"`
	}
	if err := json.Unmarshal([]byte(receipt.Event.Body), &metadata); err != nil {
		t.Fatalf("decode server-built comparison metadata: %v", err)
	}
	if metadata.ComparisonBasis != "owner-selected-snapshot-pair" || metadata.LineageVerified || metadata.SemanticSupportAssessed || metadata.Baseline.SourceID != baseline.ID || metadata.Baseline.SHA256 != baseline.SHA256 || metadata.Baseline.ByteLength != baseline.ByteLength || metadata.Comparison.SourceID != comparison.ID || metadata.Comparison.SHA256 != comparison.SHA256 || metadata.Comparison.ByteLength != comparison.ByteLength {
		t.Fatalf("server-built comparison metadata = %#v; want exact pair digests and unverified flags", metadata)
	}
	if !strings.Contains(receipt.Event.Body, `"lineage_verified":false`) || !strings.Contains(receipt.Event.Body, `"semantic_support_assessed":false`) || strings.Contains(receipt.Event.Body, "synthetic-watch-") || strings.Contains(receipt.Event.Body, "monthly service rate") {
		t.Fatalf("comparison event body leaked filenames/source text or omitted explicit limits: %s", receipt.Event.Body)
	}
	wakeJSON, err := json.Marshal(receipt.WakeRequests[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(wakeJSON), baseline.ID) || strings.Contains(string(wakeJSON), baseline.SHA256) || strings.Contains(string(wakeJSON), comparison.ID) || strings.Contains(string(wakeJSON), comparison.SHA256) {
		t.Fatal("wake session copied source metadata instead of carrying an event reference")
	}
	if runtime := wakes.Overview().Runtime; runtime != "not_configured" {
		t.Fatalf("runtime state = %q, want not_configured", runtime)
	}

	replay := localWriteRequest(http.MethodPost, comparisonPath, `{}`)
	replayed := httptest.NewRecorder()
	handler.ServeHTTP(replayed, replay)
	if replayed.Code != http.StatusOK || !strings.Contains(replayed.Body.String(), `"duplicate":true`) {
		t.Fatalf("source comparison replay = %d %s, want idempotent 200 receipt", replayed.Code, replayed.Body.String())
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 1 {
		t.Fatalf("source comparison replay duplicated state: events=%d wakes=%d", len(overview.Events), len(overview.WakeRequests))
	}

	unchangedPath := "/api/v1/sources/" + baseline.ID + "/compare/" + unchanged.ID + "/event"
	unchangedResponse := httptest.NewRecorder()
	handler.ServeHTTP(unchangedResponse, localWriteRequest(http.MethodPost, unchangedPath, `{}`))
	if unchangedResponse.Code != http.StatusConflict {
		t.Fatalf("unchanged source pair event status = %d %s, want 409", unchangedResponse.Code, unchangedResponse.Body.String())
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 1 {
		t.Fatalf("unchanged source pair changed wake state: events=%d wakes=%d", len(overview.Events), len(overview.WakeRequests))
	}
}

func TestEventReplayWithChangedPayloadReturnsConflict(t *testing.T) {
	handler := newTestHandler()
	first := `{"kind":"email.message.received","source":"synthetic.email","external_id":"stable-event-42","subject":"Synthetic notice","body":"The rate is 150."}`
	request := localWriteRequest(http.MethodPost, "/api/v1/events", first)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("initial event status = %d, want 201; body=%s", response.Code, response.Body.String())
	}

	changed := `{"kind":"email.message.received","source":"synthetic.email","external_id":"stable-event-42","subject":"Synthetic notice","body":"The rate is 900."}`
	request = localWriteRequest(http.MethodPost, "/api/v1/events", changed)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("conflicting replay status = %d, want 409; body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "different content") {
		t.Fatalf("conflicting replay response lacks explanation: %s", response.Body.String())
	}
}

func TestWorkbenchEmitsArraysForAnEmptySession(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/workbench", nil)
	response := httptest.NewRecorder()
	newTestHandler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("overview status = %d, want 200", response.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if version, ok := payload["api_contract_version"].(float64); !ok || version != float64(workbenchAPIContractVersion) {
		t.Fatalf("workbench API contract version = %v, want %d", payload["api_contract_version"], workbenchAPIContractVersion)
	}
	securityPayload, ok := payload["security_boundary"].(map[string]any)
	if !ok {
		t.Fatalf("workbench security_boundary = %T, want object", payload["security_boundary"])
	}
	if securityPayload["runtime_mode"] != qualifiedWindowsBrokerRuntime || securityPayload["same_user_process_isolation"] != "qualified" || securityPayload["owner_verification"] != "qualified" || securityPayload["sensitive_authorization_available"] != true || securityPayload["provider_writes_enabled"] != false {
		t.Fatalf("workbench security boundary = %#v, want qualified test boundary with provider writes disabled", securityPayload)
	}
	evidencePayload := payload["evidence"].(map[string]any)
	wakePayload := payload["wakes"].(map[string]any)
	for _, collection := range []struct {
		name string
		data any
	}{
		{name: "sources", data: evidencePayload["sources"]},
		{name: "spans", data: evidencePayload["spans"]},
		{name: "assertions", data: evidencePayload["assertions"]},
		{name: "history", data: evidencePayload["history"]},
		{name: "events", data: wakePayload["events"]},
		{name: "agents", data: wakePayload["agents"]},
		{name: "wake_requests", data: wakePayload["wake_requests"]},
	} {
		if _, ok := collection.data.([]any); !ok {
			t.Errorf("%s should be a JSON array, got %T", collection.name, collection.data)
		}
	}
}

func TestPublicSecurityBoundaryReportsUnqualifiedDevelopment(t *testing.T) {
	response := httptest.NewRecorder()
	newUnqualifiedTestHandler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/security-boundary", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/security-boundary status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var status securityBoundaryStatus
	if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode security boundary: %v", err)
	}
	if status.RuntimeMode != "unpackaged-development" || status.SameUserProcessIsolation != "not_qualified" || status.OwnerVerification != "not_qualified" || status.SensitiveAuthorizationAvailable || status.ProviderWritesEnabled {
		t.Fatalf("GET /api/v1/security-boundary = %#v, want unqualified development with sensitive access and writes disabled", status)
	}
	if status.HostCapabilities.HostOS != runtime.GOOS || status.HostCapabilities.HostArchitecture != runtime.GOARCH ||
		status.HostCapabilities.ExecutionLocation != "current-host" || status.HostCapabilities.CoreOwner != "BHG" ||
		status.HostCapabilities.CoreScope != "shared-local-core" || status.HostCapabilities.DataScope != "synthetic-only" ||
		status.HostCapabilities.RemoteExecution != "not-available" {
		t.Errorf("GET /api/v1/security-boundary host profile = %+v; want the actual host, shared BHG core, synthetic-only data and no remote execution", status.HostCapabilities)
	}
}

func TestSourceToSpanToOwnerAssertionAPI(t *testing.T) {
	handler := newTestHandler()
	sourceBytes := "The rate is USD 150 per hour."
	importRequest := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/sources", strings.NewReader(sourceBytes))
	importRequest.Header.Set("Content-Type", "text/plain; charset=utf-8")
	importRequest.Header.Set("X-BHG-Filename", "agreement.txt")
	importRequest.Header.Set("X-BHG-Project-ID", "project-demo")
	importRequest.Header.Set("X-BHG-Agreement-ID", "agreement-demo")
	importRequest.Header.Set("Origin", "http://127.0.0.1:5173")
	importResponse := httptest.NewRecorder()
	handler.ServeHTTP(importResponse, importRequest)
	if importResponse.Code != http.StatusCreated {
		t.Fatalf("import status = %d, want 201; body=%s", importResponse.Code, importResponse.Body.String())
	}
	var source evidence.Source
	if err := json.Unmarshal(importResponse.Body.Bytes(), &source); err != nil {
		t.Fatal(err)
	}
	if source.ProjectID != "project-demo" || source.AgreementID != "agreement-demo" {
		t.Fatalf("imported source project/agreement = %q/%q, want project-demo/agreement-demo", source.ProjectID, source.AgreementID)
	}
	start := strings.Index(sourceBytes, "USD 150")
	spanJSON, err := json.Marshal(spanRequest{StartByte: start, EndByte: start + len("USD 150")})
	if err != nil {
		t.Fatal(err)
	}
	spanRequestHTTP := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/sources/"+source.ID+"/spans", strings.NewReader(string(spanJSON)))
	spanRequestHTTP.Header.Set("Content-Type", "application/json")
	spanRequestHTTP.Header.Set("Origin", "http://127.0.0.1:5173")
	spanResponse := httptest.NewRecorder()
	handler.ServeHTTP(spanResponse, spanRequestHTTP)
	if spanResponse.Code != http.StatusCreated {
		t.Fatalf("span status = %d, want 201; body=%s", spanResponse.Code, spanResponse.Body.String())
	}
	var span evidence.Span
	if err := json.Unmarshal(spanResponse.Body.Bytes(), &span); err != nil {
		t.Fatal(err)
	}
	if span.Quote != "USD 150" {
		t.Fatalf("span quote = %q", span.Quote)
	}
	assertionJSON, err := json.Marshal(evidence.AssertionInput{
		SpanID:      span.ID,
		ProjectID:   "project-demo",
		AgreementID: "agreement-demo",
		Predicate:   "hourly_rate",
		Value:       "USD 150",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertionRequest := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/assertions", strings.NewReader(string(assertionJSON)))
	assertionRequest.Header.Set("Content-Type", "application/json")
	assertionRequest.Header.Set("Origin", "http://127.0.0.1:5173")
	assertionResponse := httptest.NewRecorder()
	handler.ServeHTTP(assertionResponse, assertionRequest)
	if assertionResponse.Code != http.StatusCreated || !strings.Contains(assertionResponse.Body.String(), `"owner_validation":"accepted_by_owner"`) ||
		!strings.Contains(assertionResponse.Body.String(), `"project_id":"project-demo"`) {
		t.Fatalf("assertion status/body = %d %s", assertionResponse.Code, assertionResponse.Body.String())
	}
}

func TestAssertionHistoryQueryRespectsRecordedAtCutoff(t *testing.T) {
	store := evidence.NewStore()
	source, err := store.Import([]byte("The payment term is net 30."), "agreement.txt", "text/plain; charset=utf-8", "project-demo", "agreement-demo")
	if err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	start := strings.Index("The payment term is net 30.", "net 30")
	span, err := store.CreateSpan(source.ID, start, start+len("net 30"))
	if err != nil {
		t.Fatalf("CreateSpan() error = %v", err)
	}
	assertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-demo", AgreementID: "agreement-demo",
		Predicate: "payment term", Value: "net 30",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion() error = %v", err)
	}
	handler := newAuthorizedTestHandler(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)

	query := assertionKnowledgeQueryRequest{
		ProjectID: "project-demo", AgreementID: "agreement-demo", Predicate: "payment term", ValidDate: "2026-04-01",
		AsKnownAt: assertion.RecordedAt.Add(-time.Nanosecond).Format(time.RFC3339Nano),
	}
	requestBody, err := json.Marshal(query)
	if err != nil {
		t.Fatalf("json.Marshal(query) error = %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/assertions/history/query", string(requestBody)))
	if response.Code != http.StatusOK {
		t.Fatalf("before-record query status = %d; body=%s", response.Code, response.Body.String())
	}
	var result evidence.AssertionKnowledgeResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode before-record result: %v", err)
	}
	if len(result.Assertions) != 0 || result.Assertions == nil || result.Conflict || result.Outcome != evidence.AssertionKnowledgeUnknown || result.DistinctValueCount != 0 {
		t.Fatalf("before-record result = %+v, want an empty non-nil assertion list", result)
	}

	query.AsKnownAt = assertion.RecordedAt.Format(time.RFC3339Nano)
	requestBody, err = json.Marshal(query)
	if err != nil {
		t.Fatalf("json.Marshal(recorded query) error = %v", err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/assertions/history/query", string(requestBody)))
	if response.Code != http.StatusOK {
		t.Fatalf("at-record query status = %d; body=%s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode at-record result: %v", err)
	}
	if len(result.Assertions) != 1 || result.Assertions[0].ID != assertion.ID || result.Outcome != evidence.AssertionKnowledgeSingleValue || result.DistinctValueCount != 1 {
		t.Fatalf("at-record result = %+v, want assertion %q", result, assertion.ID)
	}

	query.AsKnownAt = "not-a-time"
	requestBody, err = json.Marshal(query)
	if err != nil {
		t.Fatalf("json.Marshal(invalid query) error = %v", err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/assertions/history/query", string(requestBody)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid as-known-at status = %d; body=%s, want 400", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/assertions/history/query", `{"project_id":"project-demo","agreement_id":"agreement-demo","predicate":"payment term","valid_date":"2026-04-01","as_known_at":"2026-04-01T00:00:00Z","unexpected":true}`))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("unknown-field query status = %d; body=%s, want 400", response.Code, response.Body.String())
	}
}

func TestModelDiscoveryAndProposalRequireBoundGrant(t *testing.T) {
	handler, store, grants, models := newModelTestHandler()
	sourceBytes := "The rate is not USD 150 per hour. Listed amount: USD 150 per hour."
	source, err := store.Import([]byte(sourceBytes), "sample.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/models", nil))
	if response.Code != http.StatusOK || models.scanCalls != 1 || models.proposeCalls != 0 {
		t.Fatalf("metadata scan status/calls = %d, %d scan, %d proposal", response.Code, models.scanCalls, models.proposeCalls)
	}

	proposalBody := `{"grant_id":"missing"}`
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", proposalBody))
	if response.Code != http.StatusForbidden || models.proposeCalls != 0 {
		t.Fatalf("proposal without grant status/calls = %d, %d; want 403 and no inference", response.Code, models.proposeCalls)
	}

	grantBody, err := json.Marshal(map[string]string{
		"source_id":    source.ID,
		"model_name":   models.catalog.Models[0].Name,
		"model_digest": models.catalog.Models[0].Digest,
	})
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/permissions/model-grants", string(grantBody)))
	if response.Code != http.StatusCreated {
		t.Fatalf("grant status = %d; body=%s", response.Code, response.Body.String())
	}
	var grant authority.LocalModelGrant
	if err := json.Unmarshal(response.Body.Bytes(), &grant); err != nil {
		t.Fatal(err)
	}
	if grant.SourceSHA256 != source.SHA256 || grant.ModelDigest != models.catalog.Models[0].Digest ||
		grant.Purpose != authority.LocalModelPurpose || grant.Destination != learning.OllamaBaseURL || grant.ExpiresAt.IsZero() {
		t.Fatalf("grant binding mismatch: %+v", grant)
	}

	negativeQuote := "The rate is not USD 150 per hour."
	positiveQuote := "Listed amount: USD 150 per hour."
	proposalStart := strings.Index(sourceBytes, negativeQuote)
	positiveProposalStart := strings.Index(sourceBytes, positiveQuote)
	models.proposal = learning.ProposalBatch{Candidates: []learning.Proposal{{
		Predicate: "hourly_rate", Value: "USD 150 per hour", Quote: negativeQuote,
		StartByte: proposalStart, EndByte: proposalStart + len(negativeQuote), SourceID: source.ID, SourceSHA256: source.SHA256,
		ModelName: models.catalog.Models[0].Name, ModelDigest: models.catalog.Models[0].Digest, Status: "untrusted_proposal",
	}, {
		Predicate: "hourly_rate", Value: "USD 999 per hour", Quote: positiveQuote,
		StartByte: positiveProposalStart, EndByte: positiveProposalStart + len(positiveQuote), SourceID: source.ID, SourceSHA256: source.SHA256,
		ModelName: models.catalog.Models[0].Name, ModelDigest: models.catalog.Models[0].Digest, Status: "untrusted_proposal",
	}, {
		Predicate: "hourly_rate", Value: "USD 999 per hour", Quote: "This quote is not in the selected source.",
		SourceID: source.ID, SourceSHA256: source.SHA256,
		ModelName: models.catalog.Models[0].Name, ModelDigest: models.catalog.Models[0].Digest, Status: "untrusted_proposal",
	}}, ModelName: models.catalog.Models[0].Name}
	proposalBody = `{"grant_id":"` + grant.ID + `"}`
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", proposalBody))
	if response.Code != http.StatusOK || models.proposeCalls != 1 || models.lastSource != sourceBytes {
		t.Fatalf("authorized proposal status/calls/source = %d, %d, %q", response.Code, models.proposeCalls, models.lastSource)
	}
	if !strings.Contains(response.Body.String(), `"untrusted_proposal"`) {
		t.Fatalf("proposal is not marked untrusted: %s", response.Body.String())
	}
	var proposalBatch learning.ProposalBatch
	if err := json.Unmarshal(response.Body.Bytes(), &proposalBatch); err != nil {
		t.Fatal(err)
	}
	if len(proposalBatch.Candidates) != 2 || proposalBatch.Rejected != 1 || proposalBatch.Candidates[0].ValueCheckStatus != learning.ValueMarkersDisavowed || proposalBatch.Candidates[1].ValueCheckStatus != learning.ValueMarkersMissing {
		t.Fatalf("API proposal validation = %+v (rejected %d), want two exact candidates with disavowed/missing markers and one rejected quote", proposalBatch.Candidates, proposalBatch.Rejected)
	}
	consumed, active := grants.Active(grant.ID)
	if active || consumed.Status != "consumed" || consumed.ConsumedAt == nil {
		t.Fatalf("proposal grant after one inference = %+v active=%t; want consumed one-use grant", consumed, active)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", proposalBody))
	if response.Code != http.StatusForbidden || models.proposeCalls != 1 {
		t.Fatalf("proposal replay with consumed grant status/calls = %d/%d; want 403 and no second inference", response.Code, models.proposeCalls)
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodDelete, "/api/v1/permissions/model-grants/"+grant.ID, ""))
	if response.Code != http.StatusOK {
		t.Fatalf("revoke status = %d; body=%s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", proposalBody))
	if response.Code != http.StatusForbidden || models.proposeCalls != 1 {
		t.Fatalf("revoked proposal status/calls = %d, %d; want 403 and no additional inference", response.Code, models.proposeCalls)
	}
	if _, ok := grants.Active(grant.ID); ok {
		t.Fatal("revoked grant still active")
	}
}

func TestModelProposalRejectsSourceAndModelDigestDrift(t *testing.T) {
	handler, store, grants, models := newModelTestHandler()
	source, err := store.Import([]byte("synthetic"), "sample.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}
	badSourceGrant, err := grants.GrantForPurposeAtDestination(source.ID, strings.Repeat("b", 64), models.catalog.Models[0].Name, models.catalog.Models[0].Digest, authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+badSourceGrant.ID+`"}`))
	if response.Code != http.StatusConflict || models.proposeCalls != 0 {
		t.Fatalf("source digest drift status/calls = %d, %d", response.Code, models.proposeCalls)
	}

	badModelGrant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, models.catalog.Models[0].Name, strings.Repeat("c", 64), authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+badModelGrant.ID+`"}`))
	if response.Code != http.StatusConflict || models.proposeCalls != 0 {
		t.Fatalf("model digest drift status/calls = %d, %d", response.Code, models.proposeCalls)
	}

	badDestinationGrant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, models.catalog.Models[0].Name, models.catalog.Models[0].Digest, authority.LocalModelPurpose, "http://127.0.0.1:11435")
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+badDestinationGrant.ID+`"}`))
	if response.Code != http.StatusConflict || models.proposeCalls != 0 {
		t.Fatalf("destination drift status/calls = %d, %d; want 409 and no inference", response.Code, models.proposeCalls)
	}
}

func TestModelSensitiveRoutesFailClosedWithoutQualifiedBoundary(t *testing.T) {
	handler, store, grants, models := newModelTestHandlerWithSecurityBoundary(unpackagedDevelopmentSecurityBoundary())
	source, err := store.Import([]byte("Synthetic source for authorization boundary test."), "synthetic.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatalf("Import(synthetic source) error = %v, want nil", err)
	}
	activeGrant, err := grants.Grant(source.ID, source.SHA256, models.catalog.Models[0].Name, models.catalog.Models[0].Digest)
	if err != nil {
		t.Fatalf("LocalModelGrantStore.Grant(synthetic source) error = %v, want nil", err)
	}

	grantBody, err := json.Marshal(grantModelRequest{SourceID: source.ID, ModelName: models.catalog.Models[0].Name, ModelDigest: models.catalog.Models[0].Digest})
	if err != nil {
		t.Fatalf("json.Marshal(model grant request) error = %v, want nil", err)
	}
	grantResponse := httptest.NewRecorder()
	handler.ServeHTTP(grantResponse, localWriteRequest(http.MethodPost, "/api/v1/permissions/model-grants", string(grantBody)))
	if grantResponse.Code != http.StatusConflict || !strings.Contains(grantResponse.Body.String(), "same-user process isolation") {
		t.Fatalf("POST model grant status/body = %d %s, want 409 unavailable authorization", grantResponse.Code, grantResponse.Body.String())
	}

	proposalResponse := httptest.NewRecorder()
	handler.ServeHTTP(proposalResponse, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+activeGrant.ID+`"}`))
	if proposalResponse.Code != http.StatusConflict || models.proposeCalls != 0 {
		t.Fatalf("POST model proposal status/calls = %d/%d, want 409 with no inference", proposalResponse.Code, models.proposeCalls)
	}

	revokeResponse := httptest.NewRecorder()
	handler.ServeHTTP(revokeResponse, localWriteRequest(http.MethodDelete, "/api/v1/permissions/model-grants/"+activeGrant.ID, ""))
	if revokeResponse.Code != http.StatusConflict {
		t.Fatalf("DELETE model grant status = %d, want 409 until owner authorization is qualified", revokeResponse.Code)
	}
	if _, ok := grants.Active(activeGrant.ID); !ok {
		t.Fatal("LocalModelGrantStore.Active(grant) = false after blocked route; want grant unchanged")
	}
}

func TestUnqualifiedLocalModelCannotReceiveGrantOrRunProposal(t *testing.T) {
	qualification := &fakeLocalModelQualificationVerifier{}
	handler, store, grants, models := newModelTestHandlerWithSecurityBoundaryAndQualification(qualifiedTestSecurityBoundary(), qualification)
	source, err := store.Import([]byte("Synthetic amendment changes the rate to USD 90 per hour."), "amendment.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}
	model := models.catalog.Models[0]
	grantBody, err := json.Marshal(grantModelRequest{SourceID: source.ID, ModelName: model.Name, ModelDigest: model.Digest})
	if err != nil {
		t.Fatal(err)
	}
	grantResponse := httptest.NewRecorder()
	handler.ServeHTTP(grantResponse, localWriteRequest(http.MethodPost, "/api/v1/permissions/model-grants", string(grantBody)))
	if grantResponse.Code != http.StatusConflict || !strings.Contains(grantResponse.Body.String(), "model_unqualified") || len(grants.Overview()) != 0 {
		t.Fatalf("unqualified grant status/body/history = %d/%s/%+v; want model_unqualified and no grant", grantResponse.Code, grantResponse.Body.String(), grants.Overview())
	}
	if models.proposeCalls != 0 || qualification.calls != 1 || qualification.modelName != model.Name || qualification.digest != model.Digest {
		t.Fatalf("unqualified grant scans/proposals/qualification = %d/%d/%d (%s %s); want metadata-only digest check and no proposal", models.scanCalls, models.proposeCalls, qualification.calls, qualification.modelName, qualification.digest)
	}

	grant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, model.Name, model.Digest, authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	proposalResponse := httptest.NewRecorder()
	handler.ServeHTTP(proposalResponse, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+grant.ID+`"}`))
	if proposalResponse.Code != http.StatusConflict || !strings.Contains(proposalResponse.Body.String(), "model_unqualified") || models.proposeCalls != 0 {
		t.Fatalf("unqualified proposal status/calls = %d/%d %s; want model_unqualified and no inference", proposalResponse.Code, models.proposeCalls, proposalResponse.Body.String())
	}
	if _, active := grants.Active(grant.ID); !active {
		t.Fatal("unqualified proposal consumed the one-use grant before inference")
	}
}

func TestSourceModelProposalFailsClosedWithoutQualificationReader(t *testing.T) {
	handler, store, grants, models := newModelTestHandlerWithSecurityBoundaryAndQualification(qualifiedTestSecurityBoundary(), nil)
	source, err := store.Import([]byte("Synthetic amendment changes the rate to USD 90 per hour."), "amendment.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}
	model := models.catalog.Models[0]
	grantBody, err := json.Marshal(grantModelRequest{SourceID: source.ID, ModelName: model.Name, ModelDigest: model.Digest})
	if err != nil {
		t.Fatal(err)
	}
	grantResponse := httptest.NewRecorder()
	handler.ServeHTTP(grantResponse, localWriteRequest(http.MethodPost, "/api/v1/permissions/model-grants", string(grantBody)))
	if grantResponse.Code != http.StatusServiceUnavailable || !strings.Contains(grantResponse.Body.String(), "model_qualification_unavailable") || len(grants.Overview()) != 0 {
		t.Fatalf("grant without qualification reader status/history = %d/%+v %s; want unavailable and no grant", grantResponse.Code, grants.Overview(), grantResponse.Body.String())
	}
	grant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, model.Name, model.Digest, authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	proposalResponse := httptest.NewRecorder()
	handler.ServeHTTP(proposalResponse, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+grant.ID+`"}`))
	if proposalResponse.Code != http.StatusServiceUnavailable || !strings.Contains(proposalResponse.Body.String(), "model_qualification_unavailable") || models.proposeCalls != 0 {
		t.Fatalf("proposal without qualification reader status/calls = %d/%d %s; want unavailable and no inference", proposalResponse.Code, models.proposeCalls, proposalResponse.Body.String())
	}
}

func TestModelGrantStillRequiresPerRequestOwnerVerification(t *testing.T) {
	store := evidence.NewStore()
	grants := authority.NewLocalModelGrantStore()
	models := &fakeLocalModels{}
	authorizer := &fakeSensitiveOwnerActionAuthorizer{
		status: qualifiedTestSecurityBoundary(),
		err:    errors.New("synthetic authenticator rejection"),
	}
	handler := newHandlerWithSensitiveOwnerActionAuthorizer(store, agentcontext.NewWakeCoordinator(), grants, models, nil, authorizer)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/permissions/model-grants", `{}`))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "could not be verified") {
		t.Fatalf("POST model grant with rejected owner verification status/body = %d %s, want 409", response.Code, response.Body.String())
	}
	if models.scanCalls != 0 || len(grants.Overview()) != 0 {
		t.Fatalf("model scans/grants after rejected owner verification = %d/%d, want 0/0", models.scanCalls, len(grants.Overview()))
	}
}

func TestModelGrantRevokedDuringPreflightBlocksInference(t *testing.T) {
	handler, store, grants, models := newModelTestHandler()
	source, err := store.Import([]byte("synthetic source"), "sample.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, models.catalog.Models[0].Name, models.catalog.Models[0].Digest, authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	models.onScan = func() {
		models.onScan = nil
		if _, revokeErr := grants.Revoke(grant.ID); revokeErr != nil {
			t.Errorf("revoke grant during model preflight: %v", revokeErr)
		}
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+grant.ID+`"}`))
	if response.Code != http.StatusForbidden || models.proposeCalls != 0 {
		t.Fatalf("proposal after preflight revocation status/calls = %d, %d; want 403 and no inference", response.Code, models.proposeCalls)
	}
}

func TestModelProposalDoesNotReturnResultAfterGrantRevocationDuringInference(t *testing.T) {
	handler, store, grants, models := newModelTestHandler()
	source, err := store.Import([]byte("Synthetic agreement: USD 150 per hour."), "sample.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, models.catalog.Models[0].Name, models.catalog.Models[0].Digest, authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
		if _, revokeErr := grants.Revoke(grant.ID); revokeErr != nil {
			t.Errorf("revoke source/model grant during inference: %v", revokeErr)
		}
		return learning.ProposalBatch{ModelName: models.catalog.Models[0].Name}, nil
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+grant.ID+`"}`))
	if response.Code != http.StatusForbidden || models.proposeCalls != 1 || strings.Contains(response.Body.String(), `"model_name"`) {
		t.Fatalf("proposal after in-flight revocation = %d calls=%d body=%s; want denied without result", response.Code, models.proposeCalls, response.Body.String())
	}
	latest, active := grants.Active(grant.ID)
	if active || latest.Status != "revoked" || latest.RevokedAt == nil {
		t.Fatalf("grant after in-flight revocation = %+v active=%t; want revoked", latest, active)
	}
}

func TestModelGrantRejectsDestinationDriftDuringMetadataScan(t *testing.T) {
	handler, store, grants, models := newModelTestHandler()
	source, err := store.Import([]byte("Synthetic agreement: USD 150 per hour."), "sample.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}
	models.onScan = func() { models.destination = "http://127.0.0.1:11435" }
	body, err := json.Marshal(grantModelRequest{SourceID: source.ID, ModelName: models.catalog.Models[0].Name, ModelDigest: models.catalog.Models[0].Digest})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/permissions/model-grants", string(body)))
	if response.Code != http.StatusConflict || len(grants.Overview()) != 0 {
		t.Fatalf("grant after destination drift = %d grants=%d body=%s; want conflict and no grant", response.Code, len(grants.Overview()), response.Body.String())
	}
}

func TestModelProposalDoesNotReturnResultAfterDestinationDriftDuringInference(t *testing.T) {
	handler, store, grants, models := newModelTestHandler()
	source, err := store.Import([]byte("Synthetic agreement: USD 150 per hour."), "sample.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, models.catalog.Models[0].Name, models.catalog.Models[0].Digest, authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
		models.destination = "http://127.0.0.1:11435"
		return learning.ProposalBatch{ModelName: models.catalog.Models[0].Name}, nil
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+grant.ID+`"}`))
	if response.Code != http.StatusConflict || models.proposeCalls != 1 || strings.Contains(response.Body.String(), `"model_name"`) {
		t.Fatalf("proposal after destination drift = %d calls=%d body=%s; want denied without result", response.Code, models.proposeCalls, response.Body.String())
	}
	latest, active := grants.Active(grant.ID)
	if active || latest.Status != "revoked" || latest.RevokedAt == nil {
		t.Fatalf("grant after destination drift = %+v active=%t; want revoked", latest, active)
	}
}

func TestModelProposalDiscardsResultAfterModelDigestDriftsDuringInference(t *testing.T) {
	handler, store, grants, models := newModelTestHandler()
	source, err := store.Import([]byte("Synthetic agreement: USD 150 per hour."), "sample.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, models.catalog.Models[0].Name, models.catalog.Models[0].Digest, authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	models.proposal = learning.ProposalBatch{ModelName: models.catalog.Models[0].Name, Candidates: []learning.Proposal{{Predicate: "hourly_rate", Value: "USD 150 per hour", Quote: "USD 150 per hour"}}}
	models.onScan = func() {
		if models.scanCalls == 2 {
			models.catalog.Models[0].Digest = strings.Repeat("d", 64)
		}
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+grant.ID+`"}`))
	if response.Code != http.StatusConflict || models.proposeCalls != 1 || models.scanCalls != 2 {
		t.Fatalf("proposal after model digest drift = %d, proposals %d, scans %d, body=%s; want 409 after one fake call and a post-inference scan", response.Code, models.proposeCalls, models.scanCalls, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "hourly_rate") || strings.Contains(response.Body.String(), "USD 150 per hour") {
		t.Fatalf("stale-model proposal leaked candidate/source text: %s", response.Body.String())
	}
}

func TestModelProposalDiscardsResultWhenGrantExpiresDuringInference(t *testing.T) {
	handler, store, _, models := newModelTestHandler()
	closeable := handler.(*closeableHandler)
	now := time.Date(2026, time.November, 10, 18, 0, 0, 0, time.UTC)
	grants := authority.NewLocalModelGrantStoreWithClock(func() time.Time { return now })
	closeable.api.grants = grants
	source, err := store.Import([]byte("Synthetic agreement: USD 150 per hour."), "sample.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, models.catalog.Models[0].Name, models.catalog.Models[0].Digest, authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	models.proposal = learning.ProposalBatch{ModelName: models.catalog.Models[0].Name, Candidates: []learning.Proposal{{Predicate: "hourly_rate", Value: "USD 150 per hour", Quote: "USD 150 per hour"}}}
	models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
		now = grant.ExpiresAt
		return models.proposal, nil
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+grant.ID+`"}`))
	if response.Code != http.StatusForbidden || models.proposeCalls != 1 {
		t.Fatalf("proposal after grant expiry = %d, calls %d, body=%s; want 403 after one fake call", response.Code, models.proposeCalls, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "hourly_rate") || strings.Contains(response.Body.String(), "USD 150 per hour") {
		t.Fatalf("expired-grant proposal leaked candidate/source text: %s", response.Body.String())
	}
}

func TestModelProposalFailuresExposeSafeDistinctCodes(t *testing.T) {
	tests := []struct {
		name        string
		proposalErr error
		wantStatus  int
		wantCode    string
	}{
		{name: "timeout", proposalErr: learning.ErrModelRequestTimeout, wantStatus: http.StatusGatewayTimeout, wantCode: "model_timeout"},
		{name: "runtime unavailable", proposalErr: learning.ErrRuntimeUnavailable, wantStatus: http.StatusServiceUnavailable, wantCode: "runtime_unavailable"},
		{name: "schema mismatch", proposalErr: learning.ErrModelOutputSchema, wantStatus: http.StatusBadGateway, wantCode: "schema_mismatch"},
		{name: "incomplete response", proposalErr: learning.ErrModelResponseIncomplete, wantStatus: http.StatusBadGateway, wantCode: "incomplete_response"},
		{name: "response too large", proposalErr: learning.ErrModelResponseTooLarge, wantStatus: http.StatusBadGateway, wantCode: "response_too_large"},
		{name: "runtime rejection", proposalErr: &learning.HTTPStatusError{StatusCode: http.StatusBadRequest}, wantStatus: http.StatusBadGateway, wantCode: "runtime_rejected_request"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, store, grants, models := newModelTestHandler()
			source, err := store.Import([]byte("Synthetic agreement: USD 150 per hour."), "sample.txt", "text/plain; charset=utf-8", "", "")
			if err != nil {
				t.Fatal(err)
			}
			grant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, models.catalog.Models[0].Name, models.catalog.Models[0].Digest, authority.LocalModelPurpose, learning.OllamaBaseURL)
			if err != nil {
				t.Fatal(err)
			}
			models.proposalErr = test.proposalErr
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+grant.ID+`"}`))
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d: %s", response.Code, test.wantStatus, response.Body.String())
			}
			var payload struct {
				Error     string `json:"error"`
				ErrorCode string `json:"error_code"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.ErrorCode != test.wantCode || payload.Error == "" {
				t.Fatalf("error payload = %+v, want code %q and a safe message", payload, test.wantCode)
			}
			if strings.Contains(payload.Error, "synthetic private response detail") {
				t.Fatalf("response exposed runtime body: %q", payload.Error)
			}
		})
	}
}

func TestModelProposalCancellationDoesNotWriteAnErrorResponse(t *testing.T) {
	handler, store, grants, models := newModelTestHandler()
	source, err := store.Import([]byte("Synthetic agreement: USD 150 per hour."), "sample.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, models.catalog.Models[0].Name, models.catalog.Models[0].Digest, authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	models.proposalErr = context.Canceled
	request := localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+grant.ID+`"}`)
	ctx, cancel := context.WithCancel(request.Context())
	cancel()
	request = request.WithContext(ctx)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Body.Len() != 0 {
		t.Fatalf("canceled request wrote a response: %s", response.Body.String())
	}
	if models.proposeCalls != 0 {
		t.Fatalf("canceled request started model inference %d times", models.proposeCalls)
	}
}

func TestModelProposalCancellationPropagatesIntoRunningProvider(t *testing.T) {
	handler, store, grants, models := newModelTestHandler()
	source, err := store.Import([]byte("Synthetic agreement: USD 150 per hour."), "sample.txt", "text/plain; charset=utf-8", "", "")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := grants.GrantForPurposeAtDestination(source.ID, source.SHA256, models.catalog.Models[0].Name, models.catalog.Models[0].Digest, authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	models.proposeWaitForContext = true
	models.proposeStarted = make(chan struct{})
	request := localWriteRequest(http.MethodPost, "/api/v1/models/proposals", `{"grant_id":"`+grant.ID+`"}`)
	ctx, cancel := context.WithCancel(request.Context())
	defer cancel()
	request = request.WithContext(ctx)
	response := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(response, request)
		close(done)
	}()
	select {
	case <-models.proposeStarted:
	case <-time.After(time.Second):
		t.Fatal("request did not reach the model provider")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("canceled provider request did not return")
	}
	if response.Body.Len() != 0 {
		t.Fatalf("canceled provider request wrote a response: %s", response.Body.String())
	}
	if models.proposeCalls != 1 {
		t.Fatalf("provider call count = %d, want 1 canceled call", models.proposeCalls)
	}
}
