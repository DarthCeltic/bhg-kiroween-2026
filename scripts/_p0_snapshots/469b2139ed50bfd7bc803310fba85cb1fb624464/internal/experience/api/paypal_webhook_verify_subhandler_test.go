package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalWebhookVerifySyntheticBody = `{"variant":"valid","confirm_synthetic_only":true}`

func TestPayPalWebhookVerifySyntheticSubhandlerIsOwnerGatedAndReplayAware(t *testing.T) {
	t.Run("unqualified runtime blocks", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookVerifySyntheticRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/signature/verify-synthetic", paypalWebhookVerifySyntheticBody))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") || strings.Contains(response.Body.String(), `"verdict"`) {
			t.Fatalf("POST synthetic webhook verify in unqualified runtime = %d %s, want protected-route 409 with no verdict", response.Code, response.Body.String())
		}
	})

	t.Run("owner verification failure blocks", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), err: errors.New("synthetic owner verification failure")}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookVerifySyntheticRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/signature/verify-synthetic", paypalWebhookVerifySyntheticBody))
		if response.Code != http.StatusConflict || authorizer.calls != 1 || strings.Contains(response.Body.String(), `"verdict"`) {
			t.Fatalf("POST synthetic webhook verify without owner approval = %d %s after %d checks, want 409 and no verdict", response.Code, response.Body.String(), authorizer.calls)
		}
	})

	t.Run("valid fixture then duplicate is refused in process session", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookVerifySyntheticRoutes(mux)
		verify := func() *httptest.ResponseRecorder {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/signature/verify-synthetic", paypalWebhookVerifySyntheticBody))
			return response
		}
		first := verify()
		if first.Code != http.StatusOK {
			t.Fatalf("first POST synthetic webhook verify = %d %s, want 200", first.Code, first.Body.String())
		}
		var firstResult execution.PayPalWebhookVerificationResult
		if err := json.Unmarshal(first.Body.Bytes(), &firstResult); err != nil {
			t.Fatalf("decode first synthetic verification: %v", err)
		}
		if firstResult.Verdict != "verified" || firstResult.Reason != "signature_valid_and_transmission_new" || !firstResult.SyntheticOnly ||
			!firstResult.RawBodyRedacted || firstResult.ExternalProviderContacted || firstResult.ProviderWritesAttempted || firstResult.EventPersisted ||
			firstResult.TimestampPolicy.Qualified || firstResult.ReplayPolicy.Qualified {
			t.Fatalf("first synthetic verification = %+v, want verified, redacted, local, and unqualified time/replay policy", firstResult)
		}
		second := verify()
		var secondResult execution.PayPalWebhookVerificationResult
		if err := json.Unmarshal(second.Body.Bytes(), &secondResult); err != nil {
			t.Fatalf("decode duplicate synthetic verification: %v", err)
		}
		if second.Code != http.StatusOK || secondResult.Verdict != "invalid" || secondResult.Reason != "duplicate_transmission_refused" || authorizer.calls != 2 {
			t.Fatalf("replayed POST = %d %+v after %d owner checks, want duplicate refusal", second.Code, secondResult, authorizer.calls)
		}
		for _, private := range []string{"SYNTHETIC-EVENT-001", "BHG.SYNTHETIC.WEBHOOK.TEST", "SYNTHETIC-TX-0001", "transmission-signature", "fixture_marker"} {
			if strings.Contains(first.Body.String()+second.Body.String(), private) {
				t.Errorf("verification API disclosed %q", private)
			}
		}
	})
}

func TestPayPalWebhookVerifySyntheticSubhandlerExposesOnlyFixedTestVariants(t *testing.T) {
	apiVerifier, err := execution.NewSyntheticPayPalWebhookSignatureVerifier()
	if err != nil {
		t.Fatalf("NewSyntheticPayPalWebhookSignatureVerifier() error = %v, want nil", err)
	}
	api := paypalWebhookVerifySyntheticAPI{verifier: apiVerifier}
	tests := []struct {
		name string
		body string
	}{
		{name: "synthetic confirmation required", body: `{"variant":"valid"}`},
		{name: "arbitrary fixture rejected", body: `{"variant":"send-real-event","confirm_synthetic_only":true}`},
		{name: "caller cannot supply raw body or headers", body: `{"variant":"valid","confirm_synthetic_only":true,"raw_body":"private","headers":{"paypal-cert-url":"https://attacker.invalid"}}`},
		{name: "duplicate request key rejected", body: `{"variant":"valid","variant":"tampered_body","confirm_synthetic_only":true}`},
		{name: "unknown field rejected", body: `{"variant":"valid","confirm_synthetic_only":true,"event":{"private":"content"}}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.verify(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/signature/verify-synthetic", testCase.body))
			if response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), `"verdict"`) {
				t.Fatalf("paypalWebhookVerifySyntheticAPI.verify(%s) = %d %s, want 400 without a verification result", testCase.name, response.Code, response.Body.String())
			}
		})
	}

	tampered := httptest.NewRecorder()
	api.verify(tampered, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/signature/verify-synthetic", `{"variant":"tampered_body","confirm_synthetic_only":true}`))
	var result execution.PayPalWebhookVerificationResult
	if tampered.Code != http.StatusOK || json.Unmarshal(tampered.Body.Bytes(), &result) != nil || result.Verdict != "invalid" || result.Reason != "signature_or_raw_body_mismatch" {
		t.Fatalf("tampered body variant = %d %+v %s, want visible invalid result", tampered.Code, result, tampered.Body.String())
	}
}
