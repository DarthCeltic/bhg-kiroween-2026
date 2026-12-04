package api

import (
	"encoding/json"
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

func TestPayPalSandboxScopeCheckIsUnavailableWithoutProtectedOwnerSession(t *testing.T) {
	status := execution.PayPalSandboxScopeStatus{
		CheckID: "psc_00000000000000000000000000000000", EvidenceSHA256: strings.Repeat("a", 64),
		CheckedAt: time.Date(2026, time.November, 1, 4, 0, 0, 0, time.UTC), InvoiceRead: true, InvoiceManage: true,
	}
	checker := &fakePayPalScopeChecker{status: status, latest: status}
	handler := newPayPalScopeTestHandler(checker)

	getRequest := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-scopes", nil)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)
	if getResponse.Code != http.StatusOK || checker.calls != 0 || checker.latestCalls != 1 {
		t.Fatalf("GET PayPal scope receipt status/check/latest calls = %d/%d/%d, want 200/0/1", getResponse.Code, checker.calls, checker.latestCalls)
	}
	var snapshot payPalScopeSnapshot
	if err := json.Unmarshal(getResponse.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("json.Unmarshal(PayPal scope snapshot) error = %v, want nil", err)
	}
	if !snapshot.Configured || snapshot.Status == nil || snapshot.Status.CheckID != status.CheckID {
		t.Errorf("GET PayPal scope snapshot = %#v, want the stored receipt for configured credentials", snapshot)
	}

	postRequest := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/sandbox-scopes", `{"confirm_read_only_scope_check":true}`)
	postResponse := httptest.NewRecorder()
	handler.ServeHTTP(postResponse, postRequest)
	if postResponse.Code != http.StatusForbidden || checker.calls != 0 ||
		!strings.Contains(postResponse.Body.String(), "verified packaged broker") {
		t.Errorf("POST PayPal scope check without packaged owner session = %d/%d %s; want blocked before provider access", postResponse.Code, checker.calls, postResponse.Body.String())
	}
}

func TestPayPalSandboxScopeSnapshotDistinguishesConfiguredWithoutReceipt(t *testing.T) {
	checker := &fakePayPalScopeChecker{latestErr: execution.ErrPayPalScopeCheckNotFound}
	handler := newPayPalScopeTestHandler(checker)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-scopes", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var snapshot payPalScopeSnapshot
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("json.Unmarshal(unchecked scope snapshot) error = %v, want nil", err)
	}
	if response.Code != http.StatusOK || !snapshot.Configured || snapshot.Status != nil || checker.calls != 0 || checker.latestCalls != 1 {
		t.Errorf("GET unchecked PayPal scope snapshot status/value/check/latest = %d/%#v/%d/%d, want 200/configured-without-receipt/0/1", response.Code, snapshot, checker.calls, checker.latestCalls)
	}
}

func TestPayPalSandboxScopeCheckRejectsUnknownFieldsBeforeProbe(t *testing.T) {
	checker := &fakePayPalScopeChecker{}
	handler := newPayPalScopeTestHandler(checker)
	request := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/sandbox-scopes", `{"invoice_id":"not-accepted"}`)
	response := httptest.NewRecorder()
	handler.(*closeableHandler).api.checkPayPalSandboxScopes(response, request)
	if response.Code != http.StatusBadRequest || checker.calls != 0 {
		t.Errorf("POST PayPal scope check with an unknown field status/calls = %d/%d, want 400/0; body=%s", response.Code, checker.calls, response.Body.String())
	}
}

func TestPayPalSandboxScopeCheckExplainsMissingConfiguration(t *testing.T) {
	checker := &fakePayPalScopeChecker{err: execution.ErrPayPalNotConfigured}
	handler := newPayPalScopeTestHandler(checker)
	request := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/sandbox-scopes", `{"confirm_read_only_scope_check":true}`)
	response := httptest.NewRecorder()
	handler.(*closeableHandler).api.checkPayPalSandboxScopes(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "protected packaged-broker") || checker.calls != 0 {
		t.Errorf("POST PayPal scope check without a verified packaged owner session = %d/%s/%d, want a fail-closed boundary before credentials are checked", response.Code, response.Body.String(), checker.calls)
	}
}

func TestPayPalSandboxScopeCheckExplainsUnqualifiedIsolation(t *testing.T) {
	checker := &fakePayPalScopeChecker{err: execution.ErrPayPalLocalIsolationNotQualified}
	handler := newPayPalScopeTestHandler(checker)
	request := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/sandbox-scopes", `{"confirm_read_only_scope_check":true}`)
	response := httptest.NewRecorder()
	handler.(*closeableHandler).api.checkPayPalSandboxScopes(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "protected packaged-broker") || checker.calls != 0 {
		t.Errorf("POST PayPal scope check without verified owner session status/body/calls = %d/%s/%d, want no credential use", response.Code, response.Body.String(), checker.calls)
	}
}

func TestPayPalSandboxScopeCheckReportsReceiptStorageFailure(t *testing.T) {
	checker := &fakePayPalScopeChecker{err: execution.ErrLedgerUnavailable}
	handler := newPayPalScopeTestHandler(checker)
	request := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/sandbox-scopes", `{"confirm_read_only_scope_check":true}`)
	response := httptest.NewRecorder()
	handler.(*closeableHandler).api.checkPayPalSandboxScopes(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "protected packaged-broker") || checker.calls != 0 {
		t.Errorf("POST PayPal scope check without owner session status/body/calls = %d/%s/%d, want boundary denial before check", response.Code, response.Body.String(), checker.calls)
	}
}

func TestPayPalInvoiceReadCheckRequiresExplicitConsentAndReturnsRedactedReadOnlyResult(t *testing.T) {
	status := execution.PayPalSandboxInvoiceReadCheckStatus{
		CheckID: "pir_00000000000000000000000000000000", EvidenceSHA256: strings.Repeat("c", 64),
		CheckedAt:          time.Date(2026, time.November, 1, 15, 0, 0, 0, time.UTC),
		EndpointAccessible: true, ProbeMatchedExistingInvoice: false,
	}
	checker := &fakePayPalScopeChecker{
		invoiceReadStatus:       status,
		latestInvoiceReadStatus: status,
	}
	handler := newPayPalScopeTestHandler(checker)

	getRequest := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/paypal/invoice-read-check", nil)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)
	var snapshot payPalInvoiceReadSnapshot
	if err := json.Unmarshal(getResponse.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("json.Unmarshal(invoice-read snapshot) error = %v, want nil", err)
	}
	if getResponse.Code != http.StatusOK || !snapshot.Configured || snapshot.Status == nil || snapshot.Status.CheckID != status.CheckID || checker.latestInvoiceReadCalls != 1 || checker.invoiceReadCalls != 0 {
		t.Fatalf("GET invoice-read snapshot status/value/latest/check = %d/%#v/%d/%d, want stored receipt with no provider call", getResponse.Code, snapshot, checker.latestInvoiceReadCalls, checker.invoiceReadCalls)
	}

	for _, body := range []string{`{"confirm":false}`, `{"confirm":true,"invoice_id":"private-provider-id"}`} {
		request := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-read-check", body)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("POST invoice-read check body %s status = %d, want 400: %s", body, response.Code, response.Body.String())
		}
	}
	if checker.invoiceReadCalls != 0 {
		t.Fatalf("invoice-read checks without strict explicit confirmation = %d, want 0", checker.invoiceReadCalls)
	}

	request := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-read-check", `{"confirm":true}`)
	request.Header.Set("Origin", "https://attacker.example")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || checker.invoiceReadCalls != 0 {
		t.Fatalf("cross-origin invoice-read check status/calls = %d/%d, want 403/0", response.Code, checker.invoiceReadCalls)
	}

	request = localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-read-check", `{"confirm":true}`)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("POST invoice-read check status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var result payPalInvoiceReadCheckResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("json.Unmarshal(invoice-read result) error = %v, want nil", err)
	}
	if result.Status.CheckID != status.CheckID || !result.Status.EndpointAccessible || result.Status.ProbeMatchedExistingInvoice || !result.ReadOnly || result.ProviderStateChangeAttempted || checker.invoiceReadCalls != 1 {
		t.Errorf("POST invoice-read check result/calls = %#v/%d, want one bounded read-only result and no provider state change", result, checker.invoiceReadCalls)
	}
	for _, privateValue := range []string{"private-provider-id", "customer@example.test", "access_token", "invoice_number"} {
		if strings.Contains(response.Body.String(), privateValue) {
			t.Errorf("POST invoice-read check response = %s, exposed %q", response.Body.String(), privateValue)
		}
	}
}

func TestPayPalInvoiceReadCheckMapsMissingScopeToOwnerActionConflict(t *testing.T) {
	checker := &fakePayPalScopeChecker{invoiceReadErr: execution.ErrPayPalPermissionMissing}
	handler := newPayPalScopeTestHandler(checker)
	request := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-read-check", `{"confirm":true}`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "lacks invoice-read scope") || checker.invoiceReadCalls != 1 {
		t.Errorf("POST invoice-read check with missing OAuth scope status/body/calls = %d/%s/%d, want redacted 409 and one check", response.Code, response.Body.String(), checker.invoiceReadCalls)
	}
}

func TestPayPalInvoiceReadCheckExplainsIncompleteFirstPartyBindingWithoutProviderRequest(t *testing.T) {
	checker := &fakePayPalScopeChecker{invoiceReadErr: execution.ErrPayPalFirstPartyReadBindingIncomplete}
	handler := newPayPalScopeTestHandler(checker)
	request := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-read-check", `{"confirm":true}`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict ||
		!strings.Contains(response.Body.String(), "first-party seller/app review") ||
		!strings.Contains(response.Body.String(), "no invoice request was made") || checker.invoiceReadCalls != 1 {
		t.Errorf("POST invoice-read check with incomplete first-party binding status/body/checks = %d/%s/%d, want redacted 409, no-request explanation, and one checker call", response.Code, response.Body.String(), checker.invoiceReadCalls)
	}
}

func TestPayPalInvoiceReadCheckExplainsUnqualifiedIsolation(t *testing.T) {
	checker := &fakePayPalScopeChecker{invoiceReadErr: execution.ErrPayPalLocalIsolationNotQualified}
	handler := newPayPalScopeTestHandler(checker)
	request := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-read-check", `{"confirm":true}`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "credentials are not loaded") || checker.invoiceReadCalls != 1 {
		t.Errorf("POST invoice-read check without qualified isolation status/body/calls = %d/%s/%d, want a redacted 409 explaining credentials are not loaded", response.Code, response.Body.String(), checker.invoiceReadCalls)
	}
}

func newPayPalScopeTestHandler(checker PayPalScopeChecker) http.Handler {
	return newAuthorizedTestHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), checker)
}

var _ PayPalScopeChecker = (*fakePayPalScopeChecker)(nil)
