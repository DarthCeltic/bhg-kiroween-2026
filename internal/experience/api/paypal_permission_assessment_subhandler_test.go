package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalPermissionAssessmentGETUsesTrustedPolicyAndKeepsGateClosed(t *testing.T) {
	identityRef := execution.ReceiptReference{
		ReceiptID: "pai_0123456789abcdef0123456789abcdef", EvidenceSHA256: strings.Repeat("a", 64),
		HistorySequence: 1, HistoryEventSHA256: strings.Repeat("b", 64),
	}
	scopeRef := execution.ReceiptReference{
		ReceiptID: "psc_0123456789abcdef0123456789abcdef", EvidenceSHA256: strings.Repeat("c", 64),
		HistorySequence: 2, HistoryEventSHA256: strings.Repeat("d", 64),
	}
	reader := &fakePayPalPermissionAssessmentIdentityLinker{snapshot: execution.PayPalPermissionAssessmentSnapshot{
		Assessment: execution.Assessment{
			Outcome: execution.EvidenceMissing, Reason: "Account-level invoice permission evidence is missing.",
			EvidenceReferences: []execution.ReceiptReference{identityRef, scopeRef},
		},
		EvidenceDependencies: []execution.ReceiptReference{identityRef, scopeRef},
		SourceErrors: []execution.PayPalPermissionAssessmentSourceError{{
			Source: execution.PayPalPermissionSourceMerchantPermission, Code: execution.PayPalPermissionErrorContractMissing,
		}},
	}}
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{paypalIdentity: reader, ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	handler.registerPayPalPermissionAssessmentRoutes(mux)
	before := time.Now().UTC()
	request := httptest.NewRequest(http.MethodGet,
		"http://127.0.0.1:8787/api/v1/execution/paypal/permission-assessment?identity_max_age=8760h&scope_max_age=8760h", nil)
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	after := time.Now().UTC()

	if response.Code != http.StatusOK || authorizer.calls != 1 || reader.assessmentCalls != 1 {
		t.Fatalf("GET PayPal permission assessment status/auth/assessment calls = %d/%d/%d, want 200/1/1; body=%s",
			response.Code, authorizer.calls, reader.assessmentCalls, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("GET PayPal permission assessment headers = %v, want no-store and nosniff", response.Header())
	}
	if reader.policy.ID != execution.FreshnessPolicyID || reader.policy.IdentityMaxAge != paypalPermissionAssessmentPolicyMaxAge ||
		reader.policy.ScopeMaxAge != paypalPermissionAssessmentPolicyMaxAge || reader.policy.PermissionMaxAge != paypalPermissionAssessmentPolicyMaxAge {
		t.Errorf("trusted PayPal assessment policy = %#v, want versioned code-owned ten-minute limits", reader.policy)
	}
	if reader.now.Before(before) || reader.now.After(after) || reader.now.Location() != time.UTC {
		t.Errorf("assessment timestamp = %s, want server UTC time within [%s, %s]", reader.now, before, after)
	}
	if reader.identityOperationCalls != 0 {
		t.Errorf("identity workflow calls = %d, want read-only assessment without provider workflow operations", reader.identityOperationCalls)
	}

	var result execution.PayPalPermissionAssessmentSnapshot
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode permission assessment response: %v", err)
	}
	if result.Assessment.GateCode != execution.ProviderPermissionGateCode ||
		result.Assessment.EvidenceType != execution.ConnectedAccountPermissionEvidenceType ||
		result.Assessment.EvaluatorID != execution.EvaluatorID || result.Assessment.Outcome != execution.EvidenceMissing ||
		result.GateStatus != "not_qualified" || result.ProviderWritesEnabled || result.Assessment.ProviderWritesEnabled || !result.Assessment.ReadOnly {
		t.Fatalf("PayPal permission assessment response = %#v, want redacted missing result, closed gate, and writes disabled", result)
	}
	if len(result.EvidenceDependencies) != 2 || result.EvidenceDependencies[0] != identityRef || result.EvidenceDependencies[1] != scopeRef ||
		len(result.Assessment.EvidenceReferences) != 2 || result.EvidenceDependencies[0] != result.Assessment.EvidenceReferences[0] ||
		result.EvidenceDependencies[1] != result.Assessment.EvidenceReferences[1] {
		t.Errorf("permission assessment dependencies = %#v, want exact verified identity and app-scope references", result.EvidenceDependencies)
	}
	if len(result.SourceErrors) != 1 || result.SourceErrors[0] != (execution.PayPalPermissionAssessmentSourceError{
		Source: execution.PayPalPermissionSourceMerchantPermission, Code: execution.PayPalPermissionErrorContractMissing,
	}) {
		t.Errorf("permission assessment source errors = %#v, want missing account-level permission contract", result.SourceErrors)
	}
}

func TestPayPalPermissionAssessmentGETPreservesStaleAndBlockedEvidenceWithoutOpeningGate(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		outcome execution.Outcome
		source  execution.PayPalPermissionAssessmentSourceError
	}{
		{
			name: "stale prerequisites", outcome: execution.EvidenceStale,
			source: execution.PayPalPermissionAssessmentSourceError{Source: execution.PayPalPermissionSourceAccountIdentity, Code: execution.PayPalPermissionErrorStale},
		},
		{
			name: "quarantined source", outcome: execution.EvidenceUnavailable,
			source: execution.PayPalPermissionAssessmentSourceError{Source: execution.PayPalPermissionSourceExecutionLedger, Code: execution.PayPalPermissionErrorQuarantined},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			ref := execution.ReceiptReference{
				ReceiptID: "pai_0123456789abcdef0123456789abcdef", EvidenceSHA256: strings.Repeat("a", 64),
				HistorySequence: 1, HistoryEventSHA256: strings.Repeat("b", 64),
			}
			reader := &fakePayPalPermissionAssessmentIdentityLinker{snapshot: execution.PayPalPermissionAssessmentSnapshot{
				Assessment: execution.Assessment{Outcome: testCase.outcome, EvidenceReferences: []execution.ReceiptReference{ref}},
				GateStatus: "qualified", EvidenceDependencies: []execution.ReceiptReference{ref},
				SourceErrors: []execution.PayPalPermissionAssessmentSourceError{testCase.source}, ProviderWritesEnabled: true,
			}}
			handler := &Handler{
				paypalIdentity:        reader,
				ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
			}
			mux := http.NewServeMux()
			handler.registerPayPalPermissionAssessmentRoutes(mux)
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/permission-assessment", ""))
			var result execution.PayPalPermissionAssessmentSnapshot
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatalf("decode %s assessment: %v", testCase.name, err)
			}
			if response.Code != http.StatusOK || result.Assessment.Outcome != testCase.outcome ||
				result.GateStatus != "not_qualified" || result.ProviderWritesEnabled || result.Assessment.ProviderWritesEnabled {
				t.Fatalf("GET %s assessment = %d/%#v, want preserved outcome with gate closed", testCase.name, response.Code, result)
			}
			if len(result.SourceErrors) != 1 || result.SourceErrors[0] != testCase.source {
				t.Errorf("GET %s source errors = %#v, want %#v", testCase.name, result.SourceErrors, testCase.source)
			}
		})
	}
}

func TestPayPalPermissionAssessmentGETExplainsAbsentServiceAndRequiresOwnerVerification(t *testing.T) {
	t.Run("assessment service absent", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalPermissionAssessmentRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/permission-assessment", ""))
		var result execution.PayPalPermissionAssessmentSnapshot
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode unavailable permission assessment: %v", err)
		}
		if response.Code != http.StatusServiceUnavailable || authorizer.calls != 1 || result.Assessment.Outcome != execution.EvidenceUnavailable ||
			result.GateStatus != "not_qualified" || result.ProviderWritesEnabled || result.Assessment.ProviderWritesEnabled || !result.Assessment.ReadOnly {
			t.Fatalf("absent permission assessment service = %d/%#v, want redacted unavailable result with gate closed", response.Code, result)
		}
		if len(result.SourceErrors) != 1 || result.SourceErrors[0] != (execution.PayPalPermissionAssessmentSourceError{
			Source: paypalPermissionAssessmentServiceSource, Code: execution.PayPalPermissionErrorUnavailable,
		}) {
			t.Errorf("absent permission assessment source errors = %#v, want explicit service-unavailable code", result.SourceErrors)
		}
	})

	t.Run("owner verification unavailable", func(t *testing.T) {
		reader := &fakePayPalPermissionAssessmentIdentityLinker{}
		handler := &Handler{
			paypalIdentity:        reader,
			ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: unpackagedDevelopmentSecurityBoundary()},
		}
		mux := http.NewServeMux()
		handler.registerPayPalPermissionAssessmentRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/permission-assessment", ""))
		if response.Code != http.StatusConflict || reader.assessmentCalls != 0 || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("unverified GET PayPal permission assessment = %d/%d %s, want 409 before assessment", response.Code, reader.assessmentCalls, response.Body.String())
		}
	})
}

func TestPayPalPermissionAssessmentGETDoesNotMutateExecutionHistoryOrCallPayPal(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	markerRoot := filepath.Join(root, "marker")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create synthetic execution-marker root: %v", err)
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(filepath.Join(root, "db", "ledger.sqlite"), markerRoot)
	if err != nil {
		t.Fatalf("open synthetic execution ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	ownerDigest := sha256.Sum256([]byte("synthetic permission-assessment owner"))
	ownerID := "bhg-owner:" + hex.EncodeToString(ownerDigest[:])
	redirectURI, err := execution.PayPalSandboxIdentityCallbackURL("127.0.0.1:8787")
	if err != nil {
		t.Fatalf("build synthetic local redirect URI: %v", err)
	}
	credentialProvider := &syntheticPermissionAssessmentCredentialProvider{
		ownerID: ownerID, redirectURI: redirectURI,
		clientID: "synthetic-paypal-client-id", clientSecret: "synthetic-paypal-client-secret",
	}
	linker, err := execution.NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
		ledger, ownerID, credentialProvider, redirectURI,
	)
	if err != nil {
		t.Fatalf("construct synthetic service-owned identity linker: %v", err)
	}
	before, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil {
		t.Fatalf("verify synthetic receipt chain before assessment: %v", err)
	}

	handler := &Handler{
		paypalIdentity:        linker,
		ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
	}
	mux := http.NewServeMux()
	handler.registerPayPalPermissionAssessmentRoutes(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/permission-assessment", ""))
	var result execution.PayPalPermissionAssessmentSnapshot
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode actual linker permission assessment: %v", err)
	}
	after, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil {
		t.Fatalf("verify synthetic receipt chain after assessment: %v", err)
	}
	if response.Code != http.StatusOK || result.Assessment.Outcome != execution.EvidenceMissing ||
		result.GateStatus != "not_qualified" || result.ProviderWritesEnabled || result.Assessment.ProviderWritesEnabled {
		t.Fatalf("GET actual linker permission assessment = %d/%#v, want missing and closed without provider writes", response.Code, result)
	}
	if before != after {
		t.Errorf("execution receipt verification changed from %#v to %#v, want read-only history", before, after)
	}
	if credentialProvider.loads != 1 {
		t.Errorf("protected credential reads = %d, want one local current-target resolution", credentialProvider.loads)
	}
	for _, secret := range []string{credentialProvider.clientID, credentialProvider.clientSecret} {
		if strings.Contains(response.Body.String(), secret) {
			t.Errorf("permission assessment response disclosed synthetic credential material %q", secret)
		}
	}
}

type fakePayPalPermissionAssessmentIdentityLinker struct {
	snapshot               execution.PayPalPermissionAssessmentSnapshot
	assessmentCalls        int
	identityOperationCalls int
	policy                 execution.FreshnessPolicy
	now                    time.Time
}

func (f *fakePayPalPermissionAssessmentIdentityLinker) AssessCurrentPayPalConnectedAccountPermission(
	_ context.Context,
	policy execution.FreshnessPolicy,
	now time.Time,
) execution.PayPalPermissionAssessmentSnapshot {
	f.assessmentCalls++
	f.policy = policy
	f.now = now
	return f.snapshot
}

func (f *fakePayPalPermissionAssessmentIdentityLinker) Snapshot(context.Context) (execution.PayPalSandboxAccountIdentitySnapshot, error) {
	f.identityOperationCalls++
	return execution.PayPalSandboxAccountIdentitySnapshot{}, errors.New("unexpected provider identity snapshot call")
}

func (f *fakePayPalPermissionAssessmentIdentityLinker) Begin(context.Context) (execution.PayPalSandboxIdentityLinkStart, error) {
	f.identityOperationCalls++
	return execution.PayPalSandboxIdentityLinkStart{}, errors.New("unexpected provider identity begin call")
}

func (f *fakePayPalPermissionAssessmentIdentityLinker) Complete(context.Context, string, string) (execution.PayPalSandboxAccountIdentityStatus, error) {
	f.identityOperationCalls++
	return execution.PayPalSandboxAccountIdentityStatus{}, errors.New("unexpected provider identity completion call")
}

func (f *fakePayPalPermissionAssessmentIdentityLinker) Cancel(string) {
	f.identityOperationCalls++
}

var _ PayPalIdentityLinker = (*fakePayPalPermissionAssessmentIdentityLinker)(nil)
var _ paypalPermissionAssessmentReader = (*fakePayPalPermissionAssessmentIdentityLinker)(nil)

type syntheticPermissionAssessmentCredentialProvider struct {
	ownerID      string
	redirectURI  string
	clientID     string
	clientSecret string
	loads        int
}

func (provider *syntheticPermissionAssessmentCredentialProvider) LoadPayPalSandboxCredentials(
	_ context.Context,
	ownerID string,
) (execution.PayPalSandboxCredentialMaterial, error) {
	provider.loads++
	if ownerID != provider.ownerID {
		return execution.PayPalSandboxCredentialMaterial{}, errors.New("synthetic owner binding mismatch")
	}
	return execution.NewPayPalSandboxCredentialMaterial(
		provider.ownerID, []byte(provider.clientID), []byte(provider.clientSecret), provider.redirectURI,
	), nil
}

var _ execution.PayPalSandboxCredentialProvider = (*syntheticPermissionAssessmentCredentialProvider)(nil)
