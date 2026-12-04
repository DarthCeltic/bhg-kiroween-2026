package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestPayPalDraftCapabilityAPIRequiresExactLocalConsentAndKeepsDispatchClosed(t *testing.T) {
	manager := &fakePayPalDraftCapabilityManager{}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, nil,
		manager, "127.0.0.1:8788", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("construct capability API handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)

	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8788/api/v1/execution/paypal/draft-capability", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || manager.currentCalls != 1 || manager.grantCalls != 0 {
		t.Fatalf("GET local capability response/calls = %d/%d/%d, want read-only 200/one/zero", response.Code, manager.currentCalls, manager.grantCalls)
	}

	request = capabilityRequest(http.MethodPost, "/api/v1/execution/paypal/draft-capability", `{"confirmed":false}`)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || manager.grantCalls != 0 {
		t.Fatalf("POST unconfirmed local capability response/calls = %d/%d, want 400/zero", response.Code, manager.grantCalls)
	}

	request = capabilityRequest(http.MethodPost, "/api/v1/execution/paypal/draft-capability", `{"confirmed":true}`)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || manager.grantCalls != 1 {
		t.Fatalf("POST confirmed local capability response/calls = %d/%d, want 201/one: %s", response.Code, manager.grantCalls, response.Body.String())
	}
	var granted execution.PayPalDraftCapabilityStatus
	if err := json.Unmarshal(response.Body.Bytes(), &granted); err != nil || !granted.Active || granted.GrantID == "" {
		t.Fatalf("decode granted capability = %#v, %v; want active receipt", granted, err)
	}

	manager.forceGateEvaluatorUnavailable = true
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8788/api/v1/execution/gates", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var unavailableReadiness execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &unavailableReadiness); err != nil {
		t.Fatalf("decode readiness after synthetic gate evaluator failure: %v", err)
	}
	for _, gate := range unavailableReadiness.Gates {
		if gate.Code == "user_capability" && gate.Status != "not_qualified" {
			t.Fatalf("active DTO qualified the gate while the trusted evaluator was unavailable: %#v", gate)
		}
		if gate.Status != "not_qualified" {
			t.Fatalf("unavailable local evaluator changed gate %q to %q", gate.Code, gate.Status)
		}
	}
	if unavailableReadiness.ProviderWritesEnabled || unavailableReadiness.TrustedEvaluatorsConnected {
		t.Fatalf("readiness with unavailable local evaluator enabled writes: %#v", unavailableReadiness)
	}
	manager.forceGateEvaluatorUnavailable = false

	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8788/api/v1/execution/gates", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var readiness execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode readiness after local capability grant: %v", err)
	}
	qualified := 0
	for _, gate := range readiness.Gates {
		if gate.Code == "user_capability" && gate.Status == "qualified" {
			qualified++
			if len(gate.Evidence) != 1 || gate.Evidence[0].GateCode != "user_capability" || gate.Evidence[0].Type != "bhg_user_capability" || gate.Evidence[0].ReceiptID != granted.GrantID {
				t.Errorf("local capability gate evidence = %#v, want exact gate-bound grant receipt", gate.Evidence)
			}
		} else if gate.Status != "not_qualified" {
			t.Errorf("unrelated gate %q status = %q, want not_qualified", gate.Code, gate.Status)
		}
	}
	if qualified != 1 || readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
		t.Fatalf("readiness after local capability grant = %#v, want only user capability qualified with dispatch closed", readiness)
	}

	request = capabilityRequest(http.MethodPost, "/api/v1/execution/paypal/draft-capability/"+granted.GrantID+"/revoke", `{"confirmed":false}`)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || manager.revokeCalls != 0 {
		t.Fatalf("POST unconfirmed capability revoke response/calls = %d/%d, want 400/zero", response.Code, manager.revokeCalls)
	}
	request = capabilityRequest(http.MethodPost, "/api/v1/execution/paypal/draft-capability/"+granted.GrantID+"/revoke", `{"confirmed":true}`)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || manager.revokeCalls != 1 || manager.status.Active {
		t.Fatalf("POST confirmed capability revoke response/calls/state = %d/%d/%v, want 200/one/inactive", response.Code, manager.revokeCalls, manager.status.Active)
	}
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8788/api/v1/execution/gates", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET execution readiness after capability revocation = %d, want 200: %s", response.Code, response.Body.String())
	}
	var revokedReadiness execution.DispatchReadiness
	if err := json.Unmarshal(response.Body.Bytes(), &revokedReadiness); err != nil {
		t.Fatalf("decode readiness after local capability revocation: %v", err)
	}
	if revokedReadiness.ProviderWritesEnabled || revokedReadiness.TrustedEvaluatorsConnected {
		t.Fatalf("readiness after local capability revocation = writes %t/evaluators %t, want both false", revokedReadiness.ProviderWritesEnabled, revokedReadiness.TrustedEvaluatorsConnected)
	}
	capabilityGateFound := false
	for _, gate := range revokedReadiness.Gates {
		if gate.Code != "user_capability" {
			if gate.Status != "not_qualified" {
				t.Errorf("unrelated gate %q after local capability revocation = %q, want not_qualified", gate.Code, gate.Status)
			}
			continue
		}
		capabilityGateFound = true
		if gate.Status != "not_qualified" || gate.CheckedAt != nil || gate.EvidenceSHA256 != "" ||
			!strings.Contains(gate.Reason, "Grant the exact synthetic capability") {
			t.Errorf("user capability gate after revocation = %#v, want closed without active qualification metadata and with the missing-grant reason", gate)
		}
		for _, item := range gate.Evidence {
			if item.GateCode == "user_capability" && item.Type == "bhg_user_capability" {
				t.Errorf("user capability gate after revocation retained active grant receipt %#v", item)
			}
		}
	}
	if !capabilityGateFound {
		t.Fatal("GET execution readiness after local capability revocation omitted the user-capability gate")
	}
}

func capabilityRequest(method, path, body string) *http.Request {
	request := httptest.NewRequest(method, "http://127.0.0.1:8788"+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	return request
}

type fakePayPalDraftCapabilityManager struct {
	status                        execution.PayPalDraftCapabilityStatus
	currentCalls                  int
	grantCalls                    int
	revokeCalls                   int
	forceGateEvaluatorUnavailable bool
}

func (f *fakePayPalDraftCapabilityManager) Snapshot(context.Context) (execution.PayPalSandboxAccountIdentitySnapshot, error) {
	return execution.PayPalSandboxAccountIdentitySnapshot{}, nil
}

func (f *fakePayPalDraftCapabilityManager) Begin(context.Context) (execution.PayPalSandboxIdentityLinkStart, error) {
	return execution.PayPalSandboxIdentityLinkStart{}, errors.New("not used")
}

func (f *fakePayPalDraftCapabilityManager) Complete(context.Context, string, string) (execution.PayPalSandboxAccountIdentityStatus, error) {
	return execution.PayPalSandboxAccountIdentityStatus{}, errors.New("not used")
}

func (f *fakePayPalDraftCapabilityManager) Cancel(string) {}

func (f *fakePayPalDraftCapabilityManager) CurrentDraftCapability(context.Context) (execution.PayPalDraftCapabilityStatus, error) {
	f.currentCalls++
	return f.status, nil
}

func (f *fakePayPalDraftCapabilityManager) ApplyCurrentDraftCapabilityGate(_ context.Context, now time.Time, gate *execution.DispatchGate) bool {
	outcome := execution.DispatchGateEvaluation{
		GateCode: "user_capability", EvaluatorID: execution.DispatchGateEvaluatorUserCapability,
		Outcome: execution.DispatchGateEvaluationMissing, Reason: "No active synthetic local capability grant exists.",
		Blocker: "Grant the exact synthetic capability before preparing a draft.", EvaluatedAt: now.UTC(),
	}
	if f.forceGateEvaluatorUnavailable {
		outcome.Outcome = execution.DispatchGateEvaluationUnavailable
		outcome.Reason = "The synthetic trusted evaluator is unavailable."
		outcome.Blocker = "Restore the trusted execution evaluator."
	} else if f.status.Active {
		outcome.Outcome = execution.DispatchGateEvaluationQualified
		outcome.Reason = "The synthetic evaluator verified the exact local grant; provider permission remains separate."
		outcome.Evidence = &execution.DispatchGateEvidence{
			GateCode: "user_capability", Type: "bhg_user_capability", Label: "Synthetic local capability grant",
			Summary: "The test evaluator verified the synthetic grant receipt.", ReceiptID: f.status.GrantID,
			EvidenceSHA256: f.status.EvidenceSHA256, CheckedAt: f.status.GrantedAt,
		}
	}
	return execution.ApplyDispatchGateEvaluation(gate, outcome, now)
}

func (f *fakePayPalDraftCapabilityManager) GrantDraftCapability(_ context.Context, confirmed bool) (execution.PayPalDraftCapabilityStatus, error) {
	f.grantCalls++
	if !confirmed {
		return execution.PayPalDraftCapabilityStatus{}, execution.ErrPayPalDraftCapabilityConsentRequired
	}
	now := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	f.status = execution.PayPalDraftCapabilityStatus{
		Configured: true, LinkedAccount: true, Capability: "invoice.draft.create", Environment: "sandbox",
		Active: true, GrantID: "cap_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AccountReference: "acct-1234",
		EvidenceSHA256: strings.Repeat("a", 64), GrantedAt: &now,
	}
	return f.status, nil
}

func (f *fakePayPalDraftCapabilityManager) RevokeDraftCapability(_ context.Context, grantID string, confirmed bool) (execution.PayPalDraftCapabilityStatus, error) {
	f.revokeCalls++
	if !confirmed {
		return execution.PayPalDraftCapabilityStatus{}, execution.ErrPayPalDraftCapabilityConsentRequired
	}
	if grantID != f.status.GrantID {
		return execution.PayPalDraftCapabilityStatus{}, execution.ErrPayPalDraftCapabilityNotFound
	}
	now := time.Date(2026, time.November, 1, 13, 0, 0, 0, time.UTC)
	f.status.Active = false
	f.status.RevokedAt = &now
	return f.status, nil
}
