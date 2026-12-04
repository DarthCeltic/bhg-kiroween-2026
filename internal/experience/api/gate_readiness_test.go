package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestDispatchReadinessAPIExposesClosedGatesWithoutProviderAccess(t *testing.T) {
	handler := newAuthorizedTestHandler(
		evidence.NewStore(),
		agentcontext.NewWakeCoordinator(),
		authority.NewLocalModelGrantStore(),
		learning.NewOllama(),
		nil,
	)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/gates", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET readiness status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}

	var actual execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &actual); err != nil {
		t.Fatalf("decode readiness: %v", err)
	}
	expected := execution.ReadDispatchReadiness()
	if actual.Operation != expected.Operation || actual.Environment != expected.Environment || actual.ProviderWritesEnabled || actual.TrustedEvaluatorsConnected {
		t.Fatalf("readiness response = %#v, want closed sandbox snapshot %#v", actual, expected)
	}
	if len(actual.Gates) != len(expected.Gates) {
		t.Fatalf("gate count = %d, want %d", len(actual.Gates), len(expected.Gates))
	}
	for index, gate := range actual.Gates {
		if !reflect.DeepEqual(gate, expected.Gates[index]) {
			t.Errorf("gate[%d] = %#v, want %#v", index, gate, expected.Gates[index])
		}
	}
}

func TestDispatchReadinessShowsSandboxCandidateReceiptWithoutQualifyingAdapter(t *testing.T) {
	checkedAt := time.Date(2026, time.November, 2, 15, 30, 0, 0, time.UTC)
	service := &fakePayPalQualification{
		runs: execution.PayPalSandboxQualificationRuns{
			ReadOnly: true,
			Runs: []execution.PayPalSandboxQualificationRunSummary{{
				RunID: "pqr_0123456789abcdef0123456789abcdef", State: "candidate_pass",
				InvoiceNumber: "BHGQ-PRIVATE-INVOICE", PayloadSHA256: strings.Repeat("c", 64),
				AccountReference: "acct-private-reference", InvoiceAPICalls: 6, MaxPossibleDrafts: 2,
				ProviderStateChangeAttempted: true, NormalDispatchEnabled: false, AdapterGate: "not_qualified",
				ReceiptIntegrityVerified: true, Finished: true, UpdatedAt: checkedAt,
			}},
		},
	}
	handler := newQualificationAPITestHandler(t, service)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/gates", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET readiness with a saved adapter candidate status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if service.listRunsCalls != 1 || service.listRunsLimit != 20 || service.readinessCalls != 0 || service.prepareCalls != 0 || service.runCalls != 0 || service.cancelled != "" {
		t.Errorf("readiness qualification calls = list %d/%d, readiness %d, prepare %d, run %d, cancel %q; want one bounded receipt read and no lifecycle calls", service.listRunsCalls, service.listRunsLimit, service.readinessCalls, service.prepareCalls, service.runCalls, service.cancelled)
	}
	var readiness execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode readiness: %v", err)
	}
	if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
		t.Fatalf("candidate receipt enabled dispatch or trusted evaluators: %#v", readiness)
	}
	for _, gate := range readiness.Gates {
		if gate.Status != "not_qualified" {
			t.Errorf("gate %q status = %q, want not_qualified", gate.Code, gate.Status)
		}
		if gate.Code != "adapter_qualified" {
			continue
		}
		if !strings.Contains(gate.Reason, "candidate evidence only") || !strings.Contains(gate.Reason, "does not qualify") {
			t.Errorf("adapter gate reason = %q, want candidate-only boundary", gate.Reason)
		}
		if gate.NextActionOwner != "owner" || gate.ActionTargetID != "paypal-qualification" || !strings.Contains(gate.NextAction, "reconcile") {
			t.Errorf("adapter gate next action = %#v, want owner review and reconciliation of created Sandbox drafts", gate)
		}
		if len(gate.Evidence) != 1 {
			t.Fatalf("adapter gate evidence count = %d, want one candidate observation: %#v", len(gate.Evidence), gate.Evidence)
		}
		evidence := gate.Evidence[0]
		if evidence.Type != "paypal_sandbox_adapter_candidate" || evidence.ReceiptID != service.runs.Runs[0].RunID || evidence.CheckedAt == nil || !evidence.CheckedAt.Equal(checkedAt) || evidence.EvidenceSHA256 != "" {
			t.Errorf("adapter candidate evidence = %#v, want verified receipt reference without mislabelled payload digest", evidence)
		}
		if strings.Contains(response.Body.String(), "BHGQ-PRIVATE-INVOICE") || strings.Contains(response.Body.String(), "acct-private-reference") || strings.Contains(response.Body.String(), service.runs.Runs[0].PayloadSHA256) {
			t.Errorf("readiness exposed invoice, account, or payload data: %s", response.Body.String())
		}
		return
	}
	t.Fatal("readiness omitted adapter qualification gate")
}

func TestDispatchReadinessWithholdsUntrustedSandboxQualificationReceipts(t *testing.T) {
	tests := []struct {
		name        string
		service     *fakePayPalQualification
		wantSummary string
		wantOwner   string
	}{
		{
			name:        "receipt read failure",
			service:     &fakePayPalQualification{runsErr: errors.New("synthetic receipt read failure")},
			wantSummary: "could not be read",
			wantOwner:   "engineering",
		},
		{
			name: "history not declared read-only",
			service: &fakePayPalQualification{runs: execution.PayPalSandboxQualificationRuns{
				Runs: []execution.PayPalSandboxQualificationRunSummary{{RunID: "pqr_0123456789abcdef0123456789abcdef", State: "candidate_pass"}},
			}},
			wantSummary: "did not confirm read-only",
			wantOwner:   "engineering",
		},
		{
			name: "receipt integrity failure",
			service: &fakePayPalQualification{runs: execution.PayPalSandboxQualificationRuns{
				ReadOnly: true,
				Runs: []execution.PayPalSandboxQualificationRunSummary{{
					RunID: "pqr_0123456789abcdef0123456789abcdef", State: "receipt_integrity_failed",
					InvoiceNumber: "BHGQ-PRIVATE-INVOICE", AccountReference: "acct-private-reference",
					ProviderStateChangeAttempted: true, ReceiptIntegrityVerified: false,
				}},
			}},
			wantSummary: "UNKNOWN",
			wantOwner:   "owner",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := newQualificationAPITestHandler(t, tt.service)
			request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/gates", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("GET readiness status = %d, want 200: %s", response.Code, response.Body.String())
			}
			var readiness execution.DispatchReadiness
			if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
				t.Fatalf("decode readiness: %v", err)
			}
			for _, gate := range readiness.Gates {
				if gate.Code != "adapter_qualified" {
					continue
				}
				if gate.Status != "not_qualified" || len(gate.Evidence) != 0 || !strings.Contains(gate.EvidenceSummary, tt.wantSummary) || gate.NextActionOwner != tt.wantOwner {
					t.Errorf("adapter gate after %s = %#v, want closed gate with withheld receipt and owner %q", tt.name, gate, tt.wantOwner)
				}
				if strings.Contains(response.Body.String(), "BHGQ-PRIVATE-INVOICE") || strings.Contains(response.Body.String(), "acct-private-reference") {
					t.Errorf("readiness exposed fields from an untrusted receipt: %s", response.Body.String())
				}
				return
			}
			t.Fatal("readiness omitted adapter qualification gate")
		})
	}
}

func TestDispatchReadinessSurfacesIntegrityVerifiedUnknownRunForReconciliation(t *testing.T) {
	checkedAt := time.Date(2026, time.November, 2, 16, 0, 0, 0, time.UTC)
	service := &fakePayPalQualification{
		runs: execution.PayPalSandboxQualificationRuns{
			ReadOnly: true,
			Runs: []execution.PayPalSandboxQualificationRunSummary{{
				RunID: "pqr_0123456789abcdef0123456789abcdef", State: "unknown",
				InvoiceNumber: "BHGQ-PRIVATE-INVOICE", AccountReference: "acct-private-reference",
				ProviderStateChangeAttempted: true, NormalDispatchEnabled: false, AdapterGate: "not_qualified",
				ReceiptIntegrityVerified: true, Finished: false, UpdatedAt: checkedAt,
			}},
		},
	}
	handler := newQualificationAPITestHandler(t, service)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/gates", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET readiness with an interrupted UNKNOWN run status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var readiness execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode readiness: %v", err)
	}
	for _, gate := range readiness.Gates {
		if gate.Code != "adapter_qualified" {
			continue
		}
		if gate.Status != "not_qualified" || len(gate.Evidence) != 1 || gate.NextActionOwner != "owner" || gate.ActionTargetID != "paypal-qualification" || !strings.Contains(gate.NextAction, "reconcile") || !strings.Contains(gate.Reason, "candidate evidence only") {
			t.Errorf("adapter gate for integrity-verified interrupted run = %#v, want visible UNKNOWN evidence and owner reconciliation while closed", gate)
		}
		if strings.Contains(response.Body.String(), "BHGQ-PRIVATE-INVOICE") || strings.Contains(response.Body.String(), "acct-private-reference") {
			t.Errorf("readiness exposed fields from interrupted run: %s", response.Body.String())
		}
		return
	}
	t.Fatal("readiness omitted adapter qualification gate")
}

func TestDispatchReadinessShowsSavedScopeEvidenceWithoutOpeningProviderGate(t *testing.T) {
	checkedAt := time.Date(2026, time.November, 1, 4, 0, 0, 0, time.UTC)
	checker := &fakePayPalScopeChecker{latest: execution.PayPalSandboxScopeStatus{
		CheckID: "psc_00000000000000000000000000000000", CheckedAt: checkedAt,
		InvoiceRead: true, InvoiceManage: true, EvidenceSHA256: strings.Repeat("a", 64),
	}}
	handler := newPayPalScopeTestHandler(checker)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/gates", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET readiness with a saved scope receipt status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if checker.calls != 0 || checker.latestCalls != 1 {
		t.Fatalf("GET readiness provider-check/latest calls = %d/%d, want 0/1", checker.calls, checker.latestCalls)
	}
	var readiness execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode readiness: %v", err)
	}
	if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
		t.Fatalf("scope receipt unexpectedly enabled writes or evaluators: %#v", readiness)
	}
	var providerGate *execution.DispatchGate
	for index := range readiness.Gates {
		gate := &readiness.Gates[index]
		if gate.Status != "not_qualified" {
			t.Errorf("gate %q status = %q, want not_qualified", gate.Code, gate.Status)
		}
		if gate.Code == "provider_permission" {
			providerGate = gate
		}
	}
	if providerGate == nil {
		t.Fatal("readiness omitted the provider-permission gate")
	}
	if !strings.Contains(providerGate.EvidenceSummary, "invoice read present") || !strings.Contains(providerGate.EvidenceSummary, "invoice manage (readwrite) present") || !strings.Contains(providerGate.EvidenceSummary, "do not verify") {
		t.Errorf("provider-permission evidence summary = %q, want saved scopes plus remaining merchant-authority limit", providerGate.EvidenceSummary)
	}
	if providerGate.EvidenceSHA256 != strings.Repeat("a", 64) || providerGate.CheckedAt == nil || !providerGate.CheckedAt.Equal(checkedAt) {
		t.Errorf("provider-permission receipt binding = digest %q checked_at %v, want local digest and exact checked time", providerGate.EvidenceSHA256, providerGate.CheckedAt)
	}
	if len(providerGate.Evidence) != 1 || providerGate.Evidence[0].Type != "paypal_app_scopes" || providerGate.Evidence[0].ReceiptID != checker.latest.CheckID {
		t.Errorf("provider-permission evidence items = %#v, want the separate app-scope receipt", providerGate.Evidence)
	}
}

func TestDispatchReadinessShowsAccountIdentityObservationWithoutPassingPermissionGate(t *testing.T) {
	checkedAt := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	scopeChecker := &fakePayPalScopeChecker{latest: execution.PayPalSandboxScopeStatus{
		CheckID: "psc_00000000000000000000000000000000", CheckedAt: checkedAt,
		InvoiceRead: true, InvoiceManage: true, EvidenceSHA256: strings.Repeat("a", 64),
	}}
	identity := &fakePayPalIdentityLinker{snapshot: execution.PayPalSandboxAccountIdentitySnapshot{
		Configured: true, RedirectConfigured: true,
		Status: &execution.PayPalSandboxAccountIdentityStatus{
			CheckID: "pai_00000000000000000000000000000000", CheckedAt: checkedAt,
			AccountReference: "acct-0123456789abcdef", AccountType: "BUSINESS", VerifiedAccount: true,
			EvidenceSHA256: strings.Repeat("b", 64),
		},
	}}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(),
		scopeChecker, nil, identity, "127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("construct read-only readiness handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/gates", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || scopeChecker.calls != 0 || scopeChecker.latestCalls != 1 || identity.snapshotCalls != 1 || identity.startCalls != 0 || identity.completeCalls != 0 {
		t.Fatalf("readiness GET status/scope checks/snapshots/identity writes = %d/%d/%d/%d/%d/%d; want 200/0/1/1/0/0: %s", response.Code, scopeChecker.calls, scopeChecker.latestCalls, identity.snapshotCalls, identity.startCalls, identity.completeCalls, response.Body.String())
	}
	var readiness execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode readiness: %v", err)
	}
	if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
		t.Fatalf("local receipts enabled dispatch or trusted evaluators: %#v", readiness)
	}
	for _, gate := range readiness.Gates {
		if gate.Status != "not_qualified" {
			t.Errorf("gate %q status = %q, want not_qualified", gate.Code, gate.Status)
		}
		if gate.Code != "provider_permission" {
			continue
		}
		if !strings.Contains(gate.Reason, "no trusted evaluator verifies account-level invoice permission") {
			t.Errorf("provider gate reason = %q, want the remaining account-permission blocker", gate.Reason)
		}
		if gate.NextActionOwner != "engineering" || gate.ActionTargetID != "" || !strings.Contains(gate.NextAction, "trusted account-level permission evaluator") {
			t.Errorf("provider gate next action = %#v, want engineering ownership with no owner link after both observations exist", gate)
		}
		if len(gate.Evidence) != 2 || gate.Evidence[0].Type != "paypal_app_scopes" || gate.Evidence[1].Type != "paypal_account_identity" {
			t.Fatalf("provider gate evidence = %#v, want separate scope and account-identity receipts", gate.Evidence)
		}
		identityEvidence := gate.Evidence[1]
		if identityEvidence.ReceiptID != identity.snapshot.Status.CheckID || identityEvidence.EvidenceSHA256 != strings.Repeat("b", 64) || identityEvidence.CheckedAt == nil ||
			!strings.Contains(identityEvidence.Summary, "BUSINESS") || !strings.Contains(identityEvidence.Summary, "verified-account flag yes") || !strings.Contains(identityEvidence.Summary, "acct-0123456789abcdef") || !strings.Contains(identityEvidence.Summary, "does not establish invoice permission") {
			t.Errorf("account-identity evidence = %#v, want the bounded account observation and its limitation", identityEvidence)
		}
		return
	}
	t.Fatal("readiness omitted provider-permission gate")
}

type evaluatingFakePayPalIdentity struct {
	*fakePayPalIdentityLinker
	evaluationCalls int
	lastPolicy      execution.FreshnessPolicy
	lastEvaluatedAt time.Time
}

func (identity *evaluatingFakePayPalIdentity) ApplyCurrentPayPalPermissionGate(
	_ context.Context,
	policy execution.FreshnessPolicy,
	now time.Time,
	gate *execution.DispatchGate,
) bool {
	identity.evaluationCalls++
	identity.lastPolicy = policy
	identity.lastEvaluatedAt = now
	return execution.ApplyDispatchGateEvaluation(gate, execution.DispatchGateEvaluation{
		GateCode:    execution.ProviderPermissionGateCode,
		EvaluatorID: "paypal_account_permission_v1",
		Outcome:     execution.DispatchGateEvaluationMissing,
		Reason:      "The trusted provider-permission evaluator found no account-level merchant-permission receipt.",
		Blocker:     "Merchant permission evidence is missing from the verified local ledger.",
		EvaluatedAt: now,
	}, now)
}

func TestDispatchReadinessAppliesTrustedPermissionEvaluatorAndKeepsObservationEvidence(t *testing.T) {
	checkedAt := time.Now().UTC().Add(-time.Minute)
	scopeChecker := &fakePayPalScopeChecker{latest: execution.PayPalSandboxScopeStatus{
		CheckID: "psc_00000000000000000000000000000000", CheckedAt: checkedAt,
		InvoiceRead: true, InvoiceManage: true, EvidenceSHA256: strings.Repeat("a", 64),
	}}
	identity := &evaluatingFakePayPalIdentity{fakePayPalIdentityLinker: &fakePayPalIdentityLinker{
		snapshot: execution.PayPalSandboxAccountIdentitySnapshot{
			Configured: true, RedirectConfigured: true,
			Status: &execution.PayPalSandboxAccountIdentityStatus{
				CheckID: "pai_00000000000000000000000000000000", CheckedAt: checkedAt,
				AccountReference: "acct-0123456789abcdef", AccountType: "BUSINESS", VerifiedAccount: true,
				EvidenceSHA256: strings.Repeat("b", 64),
			},
		},
	}}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(),
		scopeChecker, nil, identity, "127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("construct readiness handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/gates", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || identity.evaluationCalls != 1 {
		t.Fatalf("GET readiness status/evaluator calls = %d/%d, want 200/1: %s", response.Code, identity.evaluationCalls, response.Body.String())
	}
	if identity.lastPolicy.ID != execution.FreshnessPolicyID || identity.lastPolicy.IdentityMaxAge != paypalPermissionAssessmentPolicyMaxAge ||
		identity.lastPolicy.ScopeMaxAge != paypalPermissionAssessmentPolicyMaxAge || identity.lastPolicy.PermissionMaxAge != paypalPermissionAssessmentPolicyMaxAge ||
		identity.lastEvaluatedAt.IsZero() {
		t.Fatalf("permission evaluator policy/time = %#v/%s, want fixed policy and trusted time", identity.lastPolicy, identity.lastEvaluatedAt)
	}
	var readiness execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode readiness: %v", err)
	}
	if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
		t.Fatalf("read-only evaluator enabled provider writes or all evaluators: %#v", readiness)
	}
	for _, gate := range readiness.Gates {
		if gate.Code != execution.ProviderPermissionGateCode {
			continue
		}
		if gate.Status != "not_qualified" || !strings.Contains(gate.Reason, "Merchant permission evidence is missing from the verified local ledger") ||
			!strings.Contains(gate.EvidenceSummary, "invoice read present") || gate.NextActionOwner != "engineering" {
			t.Fatalf("provider-permission gate = %#v, want evaluator blocker, retained observations, and engineering next action", gate)
		}
		if gate.EvidenceSHA256 != "" || gate.CheckedAt != nil || len(gate.Evidence) != 2 ||
			gate.Evidence[0].Type != "paypal_app_scopes" || gate.Evidence[1].Type != "paypal_account_identity" {
			t.Fatalf("provider-permission evidence = %#v, want independent observation receipts without a gate-level qualification receipt", gate)
		}
		return
	}
	t.Fatal("readiness omitted provider-permission gate")
}

func TestDispatchReadinessDoesNotClaimMissingAppScopeReceiptWhenIdentityExists(t *testing.T) {
	identity := &fakePayPalIdentityLinker{snapshot: execution.PayPalSandboxAccountIdentitySnapshot{
		Configured: true, RedirectConfigured: true,
		Status: &execution.PayPalSandboxAccountIdentityStatus{
			CheckID:          "pai_00000000000000000000000000000000",
			AccountReference: "acct-0123456789abcdef", AccountType: "BUSINESS", VerifiedAccount: true,
			EvidenceSHA256: strings.Repeat("b", 64),
		},
	}}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(),
		&fakePayPalScopeChecker{latestErr: execution.ErrPayPalScopeCheckNotFound}, nil, identity,
		"127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("construct read-only readiness handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/gates", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("readiness status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var readiness execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode readiness: %v", err)
	}
	for _, gate := range readiness.Gates {
		if gate.Code != "provider_permission" {
			continue
		}
		if !strings.Contains(gate.Reason, "no current Sandbox app-scope receipt exists") || strings.Contains(gate.Reason, "app-scope and account-identity receipts are available") {
			t.Errorf("provider gate reason = %q, want missing app-scope and account-level permission blockers", gate.Reason)
		}
		if len(gate.Evidence) != 1 || gate.Evidence[0].Type != "paypal_account_identity" {
			t.Errorf("provider gate evidence = %#v, want only the existing account-identity receipt", gate.Evidence)
		}
		if !strings.Contains(gate.EvidenceSummary, "No saved app-scope receipt exists") {
			t.Errorf("provider gate evidence summary = %q, want the missing app-scope explanation", gate.EvidenceSummary)
		}
		if gate.NextActionOwner != "owner" || gate.ActionTargetID != "paypal-scope-title" {
			t.Errorf("provider gate next action = %#v, want owner directed to app-scope setup", gate)
		}
		return
	}
	t.Fatal("readiness omitted provider-permission gate")
}

func TestDispatchReadinessPointsOwnerToIdentityAfterScopesArePresent(t *testing.T) {
	checkedAt := time.Date(2026, time.November, 1, 16, 0, 0, 0, time.UTC)
	scopeChecker := &fakePayPalScopeChecker{latest: execution.PayPalSandboxScopeStatus{
		CheckID: "psc_00000000000000000000000000000000", CheckedAt: checkedAt,
		InvoiceRead: true, InvoiceManage: true, EvidenceSHA256: strings.Repeat("a", 64),
	}}
	identity := &fakePayPalIdentityLinker{snapshot: execution.PayPalSandboxAccountIdentitySnapshot{
		Configured: true, RedirectConfigured: true,
	}}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(),
		scopeChecker, nil, identity, "127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("construct read-only readiness handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/gates", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || scopeChecker.calls != 0 || scopeChecker.latestCalls != 1 || identity.snapshotCalls != 1 || identity.startCalls != 0 || identity.completeCalls != 0 {
		t.Fatalf("readiness GET status/scope checks/latest/snapshots/identity writes = %d/%d/%d/%d/%d/%d; want 200/0/1/1/0/0: %s", response.Code, scopeChecker.calls, scopeChecker.latestCalls, identity.snapshotCalls, identity.startCalls, identity.completeCalls, response.Body.String())
	}
	var readiness execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode readiness: %v", err)
	}
	for _, gate := range readiness.Gates {
		if gate.Code != "provider_permission" {
			continue
		}
		if gate.Status != "not_qualified" || gate.NextActionOwner != "owner" || gate.ActionTargetID != "paypal-identity-title" || !strings.Contains(gate.NextAction, "owner-consented Sandbox account-identity check") {
			t.Errorf("provider-permission gate next action = %#v, want owner directed to the next consent step while gate remains closed", gate)
		}
		if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
			t.Errorf("read-only owner next step enabled writes/evaluators: %#v", readiness)
		}
		return
	}
	t.Fatal("readiness omitted provider-permission gate")
}

func TestDispatchReadinessExplainsUnavailableLocalScopeEvidence(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{name: "credentials absent", err: execution.ErrPayPalNotConfigured, want: "credentials are not configured"},
		{name: "receipt absent", err: execution.ErrPayPalScopeCheckNotFound, want: "No saved app-scope receipt"},
		{name: "quarantined", err: execution.ErrLedgerQuarantined, want: "ledger is quarantined"},
		{name: "ledger unavailable", err: execution.ErrLedgerUnavailable, want: "could not be read"},
		{name: "other read error", err: http.ErrAbortHandler, want: "remains closed"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			checker := &fakePayPalScopeChecker{latestErr: testCase.err}
			handler := newPayPalScopeTestHandler(checker)
			request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/gates", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK || checker.calls != 0 || checker.latestCalls != 1 {
				t.Fatalf("GET readiness status/check/latest = %d/%d/%d, want 200/0/1: %s", response.Code, checker.calls, checker.latestCalls, response.Body.String())
			}
			var readiness execution.DispatchReadiness
			if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
				t.Fatalf("decode readiness: %v", err)
			}
			for _, gate := range readiness.Gates {
				if gate.Code == "provider_permission" {
					if gate.Status != "not_qualified" || !strings.Contains(gate.EvidenceSummary, testCase.want) || gate.EvidenceSHA256 != "" || gate.CheckedAt != nil {
						t.Errorf("provider-permission gate = %#v, want closed gate with safe explanation %q and no receipt metadata", gate, testCase.want)
					}
					if testCase.name == "credentials absent" || testCase.name == "receipt absent" {
						if gate.NextActionOwner != "owner" || gate.ActionTargetID != "paypal-scope-title" {
							t.Errorf("provider-permission next action = %#v, want owner directed to app-scope setup", gate)
						}
					} else if gate.NextActionOwner != "engineering" || gate.ActionTargetID != "" {
						t.Errorf("provider-permission next action = %#v, want engineering ownership without an owner link", gate)
					}
					return
				}
			}
			t.Fatal("readiness omitted the provider-permission gate")
		})
	}
}

func TestDispatchReadinessShowsSyntheticInvoiceReadObservationWithoutQualifyingGate(t *testing.T) {
	checkedAt := time.Date(2026, time.November, 1, 15, 0, 0, 0, time.UTC)
	checker := &fakePayPalScopeChecker{
		latest: execution.PayPalSandboxScopeStatus{
			CheckID: "psc_00000000000000000000000000000000", CheckedAt: checkedAt,
			InvoiceRead: true, InvoiceManage: true, EvidenceSHA256: strings.Repeat("a", 64),
		},
		latestInvoiceReadStatus: execution.PayPalSandboxInvoiceReadCheckStatus{
			CheckID: "pir_00000000000000000000000000000000", CheckedAt: checkedAt,
			EndpointAccessible: true, EvidenceSHA256: strings.Repeat("c", 64),
		},
	}
	handler := newPayPalScopeTestHandler(checker)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/gates", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET readiness with synthetic invoice-read receipt status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var readiness execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode readiness with synthetic invoice-read receipt: %v", err)
	}
	for _, gate := range readiness.Gates {
		if gate.Code != "provider_permission" {
			continue
		}
		if gate.Status != "not_qualified" || readiness.ProviderWritesEnabled {
			t.Fatalf("provider-permission gate/status = %q, provider writes %t; want not qualified and disabled", gate.Status, readiness.ProviderWritesEnabled)
		}
		if len(gate.Evidence) != 2 || gate.Evidence[1].Type != "paypal_invoice_read_endpoint" || gate.Evidence[1].ReceiptID != checker.latestInvoiceReadStatus.CheckID ||
			gate.Evidence[1].EvidenceSHA256 != strings.Repeat("c", 64) || !strings.Contains(gate.Evidence[1].Summary, "does not prove merchant role") {
			t.Errorf("provider-permission evidence = %#v, want a bounded synthetic-search observation and limitation", gate.Evidence)
		}
		return
	}
	t.Fatal("readiness omitted provider-permission gate")
}
