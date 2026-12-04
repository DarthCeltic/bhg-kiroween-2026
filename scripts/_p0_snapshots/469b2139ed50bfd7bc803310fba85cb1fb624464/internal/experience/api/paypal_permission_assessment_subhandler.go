package api

import (
	"context"
	"net/http"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const (
	paypalPermissionAssessmentRoute = "GET /api/v1/execution/paypal/permission-assessment"
	// This pins the tested v1 read-only assessment profile; requests cannot relax these limits.
	paypalPermissionAssessmentPolicyMaxAge  = 10 * time.Minute
	paypalPermissionAssessmentServiceSource = "permission_assessment_service"
)

// paypalPermissionAssessmentReader is the only execution capability exposed
// to this read-only readiness endpoint.
type paypalPermissionAssessmentReader interface {
	AssessCurrentPayPalConnectedAccountPermission(
		context.Context,
		execution.FreshnessPolicy,
		time.Time,
	) execution.PayPalPermissionAssessmentSnapshot
}

type paypalPermissionAssessmentAPI struct {
	handler *Handler
	now     func() time.Time
}

// registerPayPalPermissionAssessmentRoutes mounts a GET route behind the
// existing sensitive-owner verification boundary. Runtime adapters are looked
// up per request because ConfigurePayPalAPI attaches them after route setup.
func (h *Handler) registerPayPalPermissionAssessmentRoutes(mux *http.ServeMux) {
	api := paypalPermissionAssessmentAPI{handler: h, now: time.Now}
	mux.HandleFunc(paypalPermissionAssessmentRoute, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !h.requireSensitiveAuthorization(w, r) {
			return
		}
		api.get(w, r)
	})
}

func (api paypalPermissionAssessmentAPI) get(w http.ResponseWriter, r *http.Request) {
	now := api.now
	if now == nil {
		now = time.Now
	}
	checkedAt := now().UTC()
	var reader paypalPermissionAssessmentReader
	var ok bool
	if api.handler != nil {
		reader, ok = api.handler.paypalIdentity.(paypalPermissionAssessmentReader)
	}
	if !ok || nilPayPalAPIConfiguration(reader) {
		writeJSON(w, http.StatusServiceUnavailable, unavailablePayPalPermissionAssessment(checkedAt))
		return
	}

	snapshot := reader.AssessCurrentPayPalConnectedAccountPermission(
		r.Context(), paypalPermissionAssessmentFreshnessPolicy(), checkedAt,
	)
	writeJSON(w, http.StatusOK, closePayPalPermissionAssessment(snapshot))
}

func paypalPermissionAssessmentFreshnessPolicy() execution.FreshnessPolicy {
	return execution.FreshnessPolicy{
		ID:               execution.FreshnessPolicyID,
		IdentityMaxAge:   paypalPermissionAssessmentPolicyMaxAge,
		ScopeMaxAge:      paypalPermissionAssessmentPolicyMaxAge,
		PermissionMaxAge: paypalPermissionAssessmentPolicyMaxAge,
	}
}

func closePayPalPermissionAssessment(snapshot execution.PayPalPermissionAssessmentSnapshot) execution.PayPalPermissionAssessmentSnapshot {
	snapshot.Assessment.GateCode = execution.ProviderPermissionGateCode
	snapshot.Assessment.EvidenceType = execution.ConnectedAccountPermissionEvidenceType
	snapshot.Assessment.EvaluatorID = execution.EvaluatorID
	snapshot.Assessment.ReadOnly = true
	snapshot.Assessment.ProviderWritesEnabled = false
	if snapshot.Assessment.Blockers == nil {
		snapshot.Assessment.Blockers = []string{}
	}
	if snapshot.Assessment.EvidenceReferences == nil {
		snapshot.Assessment.EvidenceReferences = []execution.ReceiptReference{}
	}
	snapshot.GateStatus = "not_qualified"
	snapshot.EvidenceDependencies = append([]execution.ReceiptReference{}, snapshot.Assessment.EvidenceReferences...)
	if snapshot.SourceErrors == nil {
		snapshot.SourceErrors = []execution.PayPalPermissionAssessmentSourceError{}
	}
	snapshot.ProviderWritesEnabled = false
	return snapshot
}

func unavailablePayPalPermissionAssessment(now time.Time) execution.PayPalPermissionAssessmentSnapshot {
	return execution.PayPalPermissionAssessmentSnapshot{
		Assessment: execution.Assessment{
			GateCode: execution.ProviderPermissionGateCode, EvidenceType: execution.ConnectedAccountPermissionEvidenceType,
			EvaluatorID: execution.EvaluatorID, Outcome: execution.EvidenceUnavailable,
			Reason:             "The service-owned PayPal permission assessment is unavailable.",
			Blockers:           []string{"Connect the service-owned identity linker and trusted assessment implementation before reading permission readiness."},
			CheckedAt:          now.UTC(),
			EvidenceReferences: []execution.ReceiptReference{}, ReadOnly: true, ProviderWritesEnabled: false,
		},
		GateStatus:            "not_qualified",
		EvidenceDependencies:  []execution.ReceiptReference{},
		SourceErrors:          []execution.PayPalPermissionAssessmentSourceError{{Source: paypalPermissionAssessmentServiceSource, Code: execution.PayPalPermissionErrorUnavailable}},
		ProviderWritesEnabled: false,
	}
}
