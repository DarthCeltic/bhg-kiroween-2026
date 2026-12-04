package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalMerchantAuthorityReceiptsGETReturnsRedactedOwnerAttestationAndClosedGate(t *testing.T) {
	now := time.Now().UTC()
	identity := merchantAuthorityTestReference("pai_", "a", 1)
	scope := merchantAuthorityTestReference("psc_", "b", 2)
	permission := merchantAuthorityTestReference("pmp_", "c", 3)
	reader := &fakePayPalPermissionAssessmentIdentityLinker{snapshot: merchantAuthorityTestSnapshot(
		now, execution.EvidenceSufficient, []execution.ReceiptReference{identity, scope, permission},
		[]execution.PayPalPermissionAssessmentSourceError{},
	)}
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{paypalIdentity: reader, ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	handler.registerPayPalMerchantAuthorityReceiptRoutes(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/merchant-authority-receipts", ""))

	if response.Code != http.StatusOK || authorizer.calls != 1 || reader.assessmentCalls != 1 {
		t.Fatalf("GET merchant-authority receipts status/auth/read = %d/%d/%d, want 200/1/1; body=%s",
			response.Code, authorizer.calls, reader.assessmentCalls, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("GET merchant-authority receipts headers = %v, want no-store and nosniff", response.Header())
	}
	if reader.policy.ID != execution.FreshnessPolicyID || reader.policy.PermissionMaxAge != paypalPermissionAssessmentPolicyMaxAge {
		t.Errorf("merchant-authority policy = %#v, want code-owned freshness policy", reader.policy)
	}
	if reader.identityOperationCalls != 0 {
		t.Errorf("PayPal identity workflow calls = %d, want no provider workflow or write", reader.identityOperationCalls)
	}

	var result merchantAuthorityReceiptResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode merchant-authority receipt response: %v", err)
	}
	if result.State != merchantAuthorityCurrent || result.PermissionReceipt == nil ||
		result.PermissionReceipt.ReceiptID != permission.ReceiptID || result.RevocationReceipt != nil ||
		len(result.EvidenceDependencies) != 1 || result.EvidenceDependencies[0] != permission ||
		result.GateStatus != "not_qualified" || result.OwnerAttestationOnly != true || result.ProviderRoleVerified ||
		result.ProviderWritesEnabled || !result.ReadOnly || result.CheckedAt != now {
		t.Fatalf("merchant-authority receipt response = %#v, want exact redacted owner receipt and closed gate", result)
	}
	if len(result.Blockers) != 1 || !strings.Contains(result.Blockers[0], "external merchant-role configuration remains unverified") {
		t.Errorf("merchant-authority blockers = %#v, want explicit external role limitation", result.Blockers)
	}
	for _, sensitive := range []string{"account_fingerprint_sha256", "credential_fingerprint_sha256", "client_secret",
		"provider_role_verified\":true", "synthetic private test detail", "synthetic private test blocker"} {
		if strings.Contains(response.Body.String(), sensitive) {
			t.Errorf("merchant-authority response exposed forbidden target/proof material %q: %s", sensitive, response.Body.String())
		}
	}
}

func TestPayPalMerchantAuthorityReceiptsGETClassifiesPartialAndRevokedEvidence(t *testing.T) {
	now := time.Date(2026, time.November, 5, 16, 0, 0, 0, time.UTC)
	identity := merchantAuthorityTestReference("pai_", "a", 1)
	scope := merchantAuthorityTestReference("psc_", "b", 2)
	permission := merchantAuthorityTestReference("pmp_", "c", 3)
	revocation := merchantAuthorityTestReference("pvr_", "d", 4)
	for _, testCase := range []struct {
		name      string
		outcome   execution.Outcome
		refs      []execution.ReceiptReference
		source    []execution.PayPalPermissionAssessmentSourceError
		wantState string
		freshPast bool
	}{
		{
			name: "missing permission receipt", outcome: execution.EvidenceMissing,
			refs:      []execution.ReceiptReference{identity, scope},
			source:    []execution.PayPalPermissionAssessmentSourceError{{Source: execution.PayPalPermissionSourceMerchantPermission, Code: execution.PayPalPermissionErrorReceiptMissing}},
			wantState: merchantAuthorityMissing,
		},
		{
			name: "stale linked permission receipt", outcome: execution.EvidenceStale,
			refs:      []execution.ReceiptReference{identity, scope, permission},
			source:    []execution.PayPalPermissionAssessmentSourceError{{Source: execution.PayPalPermissionSourceMerchantPermission, Code: execution.PayPalPermissionErrorStale}},
			wantState: merchantAuthorityStale, freshPast: true,
		},
		{
			name: "revoked exact owner receipt", outcome: execution.EvidenceRevoked,
			refs:      []execution.ReceiptReference{identity, scope, permission, revocation},
			source:    []execution.PayPalPermissionAssessmentSourceError{{Source: execution.PayPalPermissionSourceMerchantPermission, Code: "revoked"}},
			wantState: merchantAuthorityRevoked,
		},
		{
			name: "denied exact owner receipt", outcome: execution.EvidencePermissionDenied,
			refs:      []execution.ReceiptReference{identity, scope, permission},
			source:    []execution.PayPalPermissionAssessmentSourceError{{Source: execution.PayPalPermissionSourceMerchantPermission, Code: "permission_denied"}},
			wantState: merchantAuthorityDenied,
		},
		{
			name: "wrong target", outcome: execution.EvidenceWrongAccount,
			refs:      []execution.ReceiptReference{identity, scope, permission},
			source:    []execution.PayPalPermissionAssessmentSourceError{{Source: execution.PayPalPermissionSourceCurrentTarget, Code: execution.PayPalPermissionErrorTargetMismatch}},
			wantState: merchantAuthorityMismatched,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			reader := &fakePayPalPermissionAssessmentIdentityLinker{snapshot: merchantAuthorityTestSnapshot(now,
				testCase.outcome, testCase.refs, testCase.source)}
			if testCase.freshPast {
				freshUntil := now.Add(-time.Minute)
				reader.snapshot.Assessment.FreshUntil = &freshUntil
			}
			handler := &Handler{paypalIdentity: reader, ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}
			response := httptest.NewRecorder()
			merchantAuthorityReceiptAPI{handler: handler, now: func() time.Time { return now }}.get(response,
				localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/merchant-authority-receipts", ""))
			var result merchantAuthorityReceiptResponse
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatalf("decode merchant-authority %s response: %v", testCase.name, err)
			}
			if response.Code != http.StatusOK || result.State != testCase.wantState || result.GateStatus != "not_qualified" ||
				result.ProviderWritesEnabled || result.ProviderRoleVerified || !result.ReadOnly {
				t.Fatalf("GET merchant-authority %s = %d/%#v, want %q with closed gate", testCase.name, response.Code, result, testCase.wantState)
			}
			if (result.PermissionReceipt != nil) != hasMerchantAuthorityReference(testCase.refs, "pmp_") ||
				(result.RevocationReceipt != nil) != hasMerchantAuthorityReference(testCase.refs, "pvr_") {
				t.Errorf("GET merchant-authority %s refs = permission %v, revocation %v, want only exact retained references", testCase.name, result.PermissionReceipt, result.RevocationReceipt)
			}
			if testCase.wantState == merchantAuthorityMissing &&
				(!strings.Contains(response.Body.String(), `"permission_receipt":null`) || !strings.Contains(response.Body.String(), `"revocation_receipt":null`)) {
				t.Errorf("GET merchant-authority %s response omitted explicit null receipt fields: %s", testCase.name, response.Body.String())
			}
		})
	}
}

func TestPayPalMerchantAuthorityReceiptsGETFailsClosedOnMalformedReaderOutput(t *testing.T) {
	now := time.Date(2026, time.November, 5, 17, 0, 0, 0, time.UTC)
	identity := merchantAuthorityTestReference("pai_", "a", 1)
	permission := merchantAuthorityTestReference("pmp_", "b", 2)
	valid := merchantAuthorityTestSnapshot(now, execution.EvidenceSufficient,
		[]execution.ReceiptReference{identity, permission}, []execution.PayPalPermissionAssessmentSourceError{})
	for _, testCase := range []struct {
		name   string
		mutate func(*execution.PayPalPermissionAssessmentSnapshot)
	}{
		{name: "gate says qualified", mutate: func(snapshot *execution.PayPalPermissionAssessmentSnapshot) { snapshot.GateStatus = "qualified" }},
		{name: "provider writes enabled", mutate: func(snapshot *execution.PayPalPermissionAssessmentSnapshot) { snapshot.ProviderWritesEnabled = true }},
		{name: "duplicate permission ID", mutate: func(snapshot *execution.PayPalPermissionAssessmentSnapshot) {
			snapshot.Assessment.EvidenceReferences = append(snapshot.Assessment.EvidenceReferences, permission)
		}},
		{name: "malformed permission reference", mutate: func(snapshot *execution.PayPalPermissionAssessmentSnapshot) {
			snapshot.Assessment.EvidenceReferences[1].EvidenceSHA256 = "bad"
		}},
		{name: "request and assessment dependencies disagree", mutate: func(snapshot *execution.PayPalPermissionAssessmentSnapshot) {
			snapshot.EvidenceDependencies = []execution.ReceiptReference{}
		}},
		{name: "unsafe source error", mutate: func(snapshot *execution.PayPalPermissionAssessmentSnapshot) {
			snapshot.SourceErrors = []execution.PayPalPermissionAssessmentSourceError{{Source: "private account details", Code: "bad"}}
		}},
		{name: "sufficient without permission receipt", mutate: func(snapshot *execution.PayPalPermissionAssessmentSnapshot) {
			snapshot.Assessment.EvidenceReferences = []execution.ReceiptReference{identity}
			snapshot.EvidenceDependencies = []execution.ReceiptReference{identity}
		}},
		{name: "revocation without its permission receipt", mutate: func(snapshot *execution.PayPalPermissionAssessmentSnapshot) {
			revocation := merchantAuthorityTestReference("pvr_", "d", 3)
			snapshot.Assessment.Outcome = execution.EvidenceRevoked
			snapshot.Assessment.EvidenceReferences = []execution.ReceiptReference{revocation}
			snapshot.EvidenceDependencies = []execution.ReceiptReference{revocation}
		}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			snapshot := valid
			snapshot.Assessment.EvidenceReferences = append([]execution.ReceiptReference{}, valid.Assessment.EvidenceReferences...)
			snapshot.EvidenceDependencies = append([]execution.ReceiptReference{}, valid.EvidenceDependencies...)
			testCase.mutate(&snapshot)
			result := projectMerchantAuthorityReceiptSnapshot(snapshot, now)
			if result.State != merchantAuthorityContradictory || result.PermissionReceipt != nil || result.RevocationReceipt != nil ||
				len(result.EvidenceDependencies) != 0 || result.GateStatus != "not_qualified" || result.ProviderWritesEnabled || result.ProviderRoleVerified {
				t.Errorf("projectMerchantAuthorityReceiptSnapshot(%s) = %#v, want contradictory with no receipt detail and gate closed", testCase.name, result)
			}
		})
	}
}

func TestPayPalMerchantAuthorityReceiptsGETRequiresOwnerGateAndRejectsQuery(t *testing.T) {
	reader := &fakePayPalPermissionAssessmentIdentityLinker{}
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: unpackagedDevelopmentSecurityBoundary()}
	handler := &Handler{paypalIdentity: reader, ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	handler.registerPayPalMerchantAuthorityReceiptRoutes(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/merchant-authority-receipts", ""))
	if response.Code != http.StatusConflict || reader.assessmentCalls != 0 || !strings.Contains(response.Body.String(), "same-user process isolation") {
		t.Fatalf("unverified merchant-authority receipt read = %d/%d %s, want owner gate denial before ledger read", response.Code, reader.assessmentCalls, response.Body.String())
	}

	authorizer = &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler.ownerActionAuthorizer = authorizer
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/merchant-authority-receipts?account=caller-controlled", ""))
	if response.Code != http.StatusBadRequest || reader.assessmentCalls != 0 {
		t.Fatalf("caller-scoped merchant-authority query = %d/%d, want 400 and no evidence read", response.Code, reader.assessmentCalls)
	}
}

func TestPayPalMerchantAuthorityReceiptsGETUnavailableWhenReaderIsAbsent(t *testing.T) {
	now := time.Now().UTC()
	handler := &Handler{ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}
	response := httptest.NewRecorder()
	merchantAuthorityReceiptAPI{handler: handler, now: func() time.Time { return now }}.get(response,
		localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/merchant-authority-receipts", ""))
	var result merchantAuthorityReceiptResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode unavailable merchant-authority receipt response: %v", err)
	}
	if response.Code != http.StatusServiceUnavailable || result.State != merchantAuthorityUnavailable ||
		result.GateStatus != "not_qualified" || result.ProviderRoleVerified || result.ProviderWritesEnabled ||
		result.PermissionReceipt != nil || result.RevocationReceipt != nil || !result.ReadOnly {
		t.Fatalf("unavailable merchant-authority receipt = %d/%#v, want no references and closed gate", response.Code, result)
	}
}

func TestPayPalMerchantAuthorityReceiptsGETSuppressesReferencesOnHistoryIntegrityFailure(t *testing.T) {
	now := time.Now().UTC()
	permission := merchantAuthorityTestReference("pmp_", "c", 1)
	snapshot := merchantAuthorityTestSnapshot(now, execution.EvidenceUnavailable,
		[]execution.ReceiptReference{permission}, []execution.PayPalPermissionAssessmentSourceError{{
			Source: execution.PayPalPermissionSourceMerchantPermission, Code: execution.PayPalPermissionErrorIntegrityFailed,
		}})
	result := projectMerchantAuthorityReceiptSnapshot(snapshot, now)
	if result.State != merchantAuthorityUnavailable || result.PermissionReceipt != nil || result.RevocationReceipt != nil ||
		len(result.EvidenceDependencies) != 0 || result.GateStatus != "not_qualified" || result.ProviderWritesEnabled {
		t.Errorf("projectMerchantAuthorityReceiptSnapshot(integrity failure) = %#v, want unavailable with references suppressed", result)
	}
}

func merchantAuthorityTestSnapshot(
	now time.Time,
	outcome execution.Outcome,
	references []execution.ReceiptReference,
	sourceErrors []execution.PayPalPermissionAssessmentSourceError,
) execution.PayPalPermissionAssessmentSnapshot {
	freshUntil := now.Add(10 * time.Minute)
	return execution.PayPalPermissionAssessmentSnapshot{
		Assessment: execution.Assessment{
			GateCode: execution.ProviderPermissionGateCode, EvidenceType: execution.ConnectedAccountPermissionEvidenceType,
			EvaluatorID: execution.EvaluatorID, Outcome: outcome, Reason: "synthetic private test detail that must not pass through",
			Blockers: []string{"synthetic private test blocker that must not pass through"}, CheckedAt: now,
			FreshUntil: &freshUntil, EvidenceReferences: append([]execution.ReceiptReference{}, references...),
			EvidenceSHA256: strings.Repeat("e", 64), ReadOnly: true, ProviderWritesEnabled: false,
		},
		GateStatus: "not_qualified", EvidenceDependencies: append([]execution.ReceiptReference{}, references...),
		SourceErrors: append([]execution.PayPalPermissionAssessmentSourceError{}, sourceErrors...), ProviderWritesEnabled: false,
	}
}

func merchantAuthorityTestReference(prefix, digest string, sequence int64) execution.ReceiptReference {
	return execution.ReceiptReference{
		ReceiptID: prefix + strings.Repeat("1", 32), EvidenceSHA256: strings.Repeat(digest, 64),
		HistorySequence: sequence, HistoryEventSHA256: strings.Repeat("f", 64),
	}
}

func hasMerchantAuthorityReference(references []execution.ReceiptReference, prefix string) bool {
	for _, reference := range references {
		if strings.HasPrefix(reference.ReceiptID, prefix) {
			return true
		}
	}
	return false
}
