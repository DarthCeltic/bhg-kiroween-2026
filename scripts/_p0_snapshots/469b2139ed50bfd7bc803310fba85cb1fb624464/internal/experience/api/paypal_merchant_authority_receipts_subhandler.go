package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalMerchantAuthorityReceiptsRoute = "GET /api/v1/execution/paypal/merchant-authority-receipts"

var (
	merchantAuthorityReceiptIDPattern    = regexp.MustCompile(`^pmp_[a-f0-9]{32}$`)
	merchantAuthorityRevocationIDPattern = regexp.MustCompile(`^pvr_[a-f0-9]{32}$`)
	merchantAuthorityDigestPattern       = regexp.MustCompile(`^[a-f0-9]{64}$`)
	merchantAuthoritySafeTokenPattern    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

const (
	merchantAuthorityCurrent       = "owner_attested_current"
	merchantAuthorityMissing       = "missing"
	merchantAuthorityStale         = "stale"
	merchantAuthorityRevoked       = "revoked"
	merchantAuthorityDenied        = "denied"
	merchantAuthorityMismatched    = "mismatched"
	merchantAuthorityUnavailable   = "unavailable"
	merchantAuthorityContradictory = "contradictory"
)

// paypalMerchantAuthorityReceiptReader exposes only the read-only assessment
// used to resolve the current linked Sandbox identity and verify its receipt
// history. It cannot write or qualify a dispatch gate.
type paypalMerchantAuthorityReceiptReader interface {
	AssessCurrentPayPalConnectedAccountPermission(
		context.Context,
		execution.FreshnessPolicy,
		time.Time,
	) execution.PayPalPermissionAssessmentSnapshot
}

type merchantAuthorityReceiptResponse struct {
	State                 string                                            `json:"state"`
	CheckedAt             time.Time                                         `json:"checked_at"`
	FreshUntil            *time.Time                                        `json:"fresh_until,omitempty"`
	PermissionReceipt     *execution.ReceiptReference                       `json:"permission_receipt"`
	RevocationReceipt     *execution.ReceiptReference                       `json:"revocation_receipt"`
	EvidenceDependencies  []execution.ReceiptReference                      `json:"evidence_dependencies"`
	SourceErrors          []execution.PayPalPermissionAssessmentSourceError `json:"source_errors"`
	Blockers              []string                                          `json:"blockers"`
	GateStatus            string                                            `json:"gate_status"`
	OwnerAttestationOnly  bool                                              `json:"owner_attestation_only"`
	ProviderRoleVerified  bool                                              `json:"provider_role_verified"`
	ProviderWritesEnabled bool                                              `json:"provider_writes_enabled"`
	ReadOnly              bool                                              `json:"read_only"`
}

// registerPayPalMerchantAuthorityReceiptRoutes adds a no-store GET subhandler
// behind the existing sensitive-owner verification boundary. Root route
// composition calls this explicitly; the owner-controlled router is unchanged
// by this subhandler.
func (h *Handler) registerPayPalMerchantAuthorityReceiptRoutes(mux *http.ServeMux) {
	api := merchantAuthorityReceiptAPI{handler: h, now: time.Now}
	mux.HandleFunc(paypalMerchantAuthorityReceiptsRoute, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !h.requireSensitiveAuthorization(w, r) {
			return
		}
		api.get(w, r)
	})
}

type merchantAuthorityReceiptAPI struct {
	handler *Handler
	now     func() time.Time
}

func (api merchantAuthorityReceiptAPI) get(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		writeJSON(w, http.StatusBadRequest, unavailableMerchantAuthorityReceipts(time.Time{}, merchantAuthorityUnavailable,
			"This receipt read accepts no caller-supplied target, freshness policy, or evidence query."))
		return
	}
	now := api.now
	if now == nil {
		now = time.Now
	}
	checkedAt := now().UTC()
	var reader paypalMerchantAuthorityReceiptReader
	if api.handler != nil {
		reader, _ = api.handler.paypalIdentity.(paypalMerchantAuthorityReceiptReader)
	}
	if nilPayPalAPIConfiguration(reader) {
		writeJSON(w, http.StatusServiceUnavailable, unavailableMerchantAuthorityReceipts(checkedAt,
			merchantAuthorityUnavailable, "The service-owned merchant-authority receipt reader is not connected."))
		return
	}

	snapshot := reader.AssessCurrentPayPalConnectedAccountPermission(
		r.Context(), paypalPermissionAssessmentFreshnessPolicy(), checkedAt,
	)
	response := projectMerchantAuthorityReceiptSnapshot(snapshot, checkedAt)
	writeJSON(w, http.StatusOK, response)
}

func projectMerchantAuthorityReceiptSnapshot(
	snapshot execution.PayPalPermissionAssessmentSnapshot,
	now time.Time,
) merchantAuthorityReceiptResponse {
	assessment := snapshot.Assessment
	if !validMerchantAuthorityAssessmentEnvelope(snapshot, now) {
		return unavailableMerchantAuthorityReceipts(now, merchantAuthorityContradictory,
			"The local assessment did not satisfy the read-only, closed-gate receipt contract.")
	}
	if !sameMerchantAuthorityReceiptReferences(snapshot.Assessment.EvidenceReferences, snapshot.EvidenceDependencies) {
		return unavailableMerchantAuthorityReceipts(now, merchantAuthorityContradictory,
			"The verified assessment references do not match its retained evidence dependencies.")
	}

	permission, revocation, dependencies, refsValid := merchantAuthorityReferences(assessment.EvidenceReferences)
	sourceErrors, sourceErrorsValid := safeMerchantAuthoritySourceErrors(snapshot.SourceErrors)
	if !refsValid || !sourceErrorsValid {
		return unavailableMerchantAuthorityReceipts(now, merchantAuthorityContradictory,
			"The local receipt references or source status were malformed; no receipt details are displayed.")
	}
	for _, sourceError := range sourceErrors {
		if sourceError.Code == execution.PayPalPermissionErrorIntegrityFailed ||
			sourceError.Code == execution.PayPalPermissionErrorQuarantined {
			return unavailableMerchantAuthorityReceipts(now, merchantAuthorityUnavailable,
				"The retained receipt history is quarantined or failed integrity verification; no receipt details are displayed.")
		}
	}

	state := merchantAuthorityState(assessment.Outcome, permission, revocation)
	if state == merchantAuthorityContradictory || state == merchantAuthorityUnavailable {
		return unavailableMerchantAuthorityReceipts(now, state,
			"The local evidence is unavailable or inconsistent; no receipt details are displayed.")
	}
	return merchantAuthorityReceiptResponse{
		State: state, CheckedAt: assessment.CheckedAt.UTC(), FreshUntil: cloneMerchantAuthorityTime(assessment.FreshUntil),
		PermissionReceipt: permission, RevocationReceipt: revocation, EvidenceDependencies: dependencies,
		SourceErrors: sourceErrors, Blockers: merchantAuthorityBlockers(state), GateStatus: "not_qualified",
		OwnerAttestationOnly: permission != nil, ProviderRoleVerified: false, ProviderWritesEnabled: false, ReadOnly: true,
	}
}

func validMerchantAuthorityAssessmentEnvelope(snapshot execution.PayPalPermissionAssessmentSnapshot, now time.Time) bool {
	assessment := snapshot.Assessment
	if now.IsZero() || assessment.CheckedAt.IsZero() || assessment.CheckedAt.After(now) ||
		assessment.GateCode != execution.ProviderPermissionGateCode ||
		assessment.EvidenceType != execution.ConnectedAccountPermissionEvidenceType ||
		assessment.EvaluatorID != execution.EvaluatorID || !assessment.ReadOnly || assessment.ProviderWritesEnabled ||
		snapshot.GateStatus != "not_qualified" || snapshot.ProviderWritesEnabled {
		return false
	}
	if assessment.EvidenceSHA256 == "" {
		return assessment.Outcome == execution.EvidenceUnavailable
	}
	if !merchantAuthorityDigestPattern.MatchString(assessment.EvidenceSHA256) {
		return false
	}
	if assessment.FreshUntil != nil && assessment.FreshUntil.IsZero() {
		return false
	}
	switch assessment.Outcome {
	case execution.EvidenceSufficient, execution.EvidenceMissing, execution.EvidenceStale,
		execution.EvidenceContradictory, execution.EvidenceWrongAccount, execution.EvidenceWrongCredential,
		execution.EvidenceInsufficientScope, execution.EvidencePermissionDenied, execution.EvidenceRevoked,
		execution.EvidenceUnavailable:
		return true
	default:
		return false
	}
}

func merchantAuthorityReferences(
	references []execution.ReceiptReference,
) (*execution.ReceiptReference, *execution.ReceiptReference, []execution.ReceiptReference, bool) {
	dependencies := make([]execution.ReceiptReference, 0, 2)
	var permission, revocation *execution.ReceiptReference
	for _, reference := range references {
		if !validMerchantAuthorityReceiptReference(reference) {
			return nil, nil, []execution.ReceiptReference{}, false
		}
		switch {
		case merchantAuthorityReceiptIDPattern.MatchString(reference.ReceiptID):
			if permission != nil {
				return nil, nil, []execution.ReceiptReference{}, false
			}
			copy := reference
			permission = &copy
			dependencies = append(dependencies, reference)
		case merchantAuthorityRevocationIDPattern.MatchString(reference.ReceiptID):
			if revocation != nil {
				return nil, nil, []execution.ReceiptReference{}, false
			}
			copy := reference
			revocation = &copy
			dependencies = append(dependencies, reference)
		}
	}
	return permission, revocation, dependencies, true
}

func sameMerchantAuthorityReceiptReferences(left, right []execution.ReceiptReference) bool {
	if len(left) != len(right) {
		return false
	}
	for index, reference := range left {
		if reference != right[index] {
			return false
		}
	}
	return true
}

func validMerchantAuthorityReceiptReference(reference execution.ReceiptReference) bool {
	return reference.ReceiptID != "" &&
		(merchantAuthorityReceiptIDPattern.MatchString(reference.ReceiptID) ||
			merchantAuthorityRevocationIDPattern.MatchString(reference.ReceiptID) ||
			validOtherPayPalReceiptReference(reference.ReceiptID)) &&
		merchantAuthorityDigestPattern.MatchString(reference.EvidenceSHA256) && reference.HistorySequence > 0 &&
		merchantAuthorityDigestPattern.MatchString(reference.HistoryEventSHA256)
}

func validOtherPayPalReceiptReference(receiptID string) bool {
	for _, prefix := range []string{"pai_", "psc_"} {
		if strings.HasPrefix(receiptID, prefix) && len(receiptID) == len(prefix)+32 {
			return strings.Trim(receiptID[len(prefix):], "0123456789abcdef") == ""
		}
	}
	return false
}

func safeMerchantAuthoritySourceErrors(
	input []execution.PayPalPermissionAssessmentSourceError,
) ([]execution.PayPalPermissionAssessmentSourceError, bool) {
	result := make([]execution.PayPalPermissionAssessmentSourceError, 0, len(input))
	for _, sourceError := range input {
		if !merchantAuthoritySafeTokenPattern.MatchString(sourceError.Source) ||
			!merchantAuthoritySafeTokenPattern.MatchString(sourceError.Code) {
			return []execution.PayPalPermissionAssessmentSourceError{}, false
		}
		result = append(result, sourceError)
	}
	return result, true
}

func merchantAuthorityState(
	outcome execution.Outcome,
	permission *execution.ReceiptReference,
	revocation *execution.ReceiptReference,
) string {
	if revocation != nil && permission == nil {
		return merchantAuthorityContradictory
	}
	if outcome == execution.EvidenceUnavailable {
		return merchantAuthorityUnavailable
	}
	if outcome == execution.EvidenceContradictory {
		return merchantAuthorityContradictory
	}
	if outcome == execution.EvidenceWrongAccount || outcome == execution.EvidenceWrongCredential ||
		outcome == execution.EvidenceInsufficientScope {
		return merchantAuthorityMismatched
	}
	if permission != nil && revocation != nil &&
		(outcome == execution.EvidenceRevoked || outcome == execution.EvidenceStale ||
			outcome == execution.EvidenceMissing || outcome == execution.EvidencePermissionDenied) {
		return merchantAuthorityRevoked
	}
	switch outcome {
	case execution.EvidenceSufficient:
		if permission != nil && revocation == nil {
			return merchantAuthorityCurrent
		}
	case execution.EvidenceMissing:
		if permission == nil && revocation == nil {
			return merchantAuthorityMissing
		}
	case execution.EvidenceStale:
		return merchantAuthorityStale
	case execution.EvidenceRevoked:
		if permission != nil && revocation != nil {
			return merchantAuthorityRevoked
		}
	case execution.EvidencePermissionDenied:
		if permission != nil {
			return merchantAuthorityDenied
		}
	}
	return merchantAuthorityContradictory
}

func merchantAuthorityBlockers(state string) []string {
	switch state {
	case merchantAuthorityCurrent:
		return []string{"This is a local owner attestation only. PayPal's external merchant-role configuration remains unverified; the provider-permission gate is not qualified."}
	case merchantAuthorityMissing:
		return []string{"No current account-level owner-attestation receipt is available. App OAuth scopes and account identity do not prove merchant authority."}
	case merchantAuthorityStale:
		return []string{"One or more linked identity, app-scope, or owner-attestation receipts exceed the current freshness policy."}
	case merchantAuthorityRevoked:
		return []string{"The exact owner-attested permission receipt has a retained revocation. Provider permission remains unavailable."}
	case merchantAuthorityDenied:
		return []string{"The exact owner-attested permission state is denied. Provider permission remains unavailable."}
	case merchantAuthorityMismatched:
		return []string{"The retained identity, app scope, or owner-attestation receipt does not match the current target."}
	case merchantAuthorityUnavailable:
		return []string{"A required local evidence source is unavailable. No permission conclusion can be made."}
	default:
		return []string{"The retained receipt evidence is inconsistent. No permission conclusion can be made."}
	}
}

func unavailableMerchantAuthorityReceipts(now time.Time, state, blocker string) merchantAuthorityReceiptResponse {
	checkedAt := now.UTC()
	return merchantAuthorityReceiptResponse{
		State: state, CheckedAt: checkedAt, PermissionReceipt: nil, RevocationReceipt: nil,
		EvidenceDependencies: []execution.ReceiptReference{}, SourceErrors: []execution.PayPalPermissionAssessmentSourceError{},
		Blockers: []string{blocker}, GateStatus: "not_qualified", OwnerAttestationOnly: false,
		ProviderRoleVerified: false, ProviderWritesEnabled: false, ReadOnly: true,
	}
}

func cloneMerchantAuthorityTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := value.UTC()
	return &copy
}
