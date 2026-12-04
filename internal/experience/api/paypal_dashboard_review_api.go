package api

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type paypalDashboardReviewOptionsRequest struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	ConfirmReview  bool   `json:"confirm_exact_dashboard_review"`
}

type paypalDashboardReviewCompleteRequest struct {
	ArtifactSHA256 string          `json:"artifact_sha256"`
	CeremonyID     string          `json:"ceremony_id"`
	Assertion      json.RawMessage `json:"assertion"`
}

type paypalDashboardReviewOptionsResponse struct {
	Options             any    `json:"options"`
	ArtifactSHA256      string `json:"artifact_sha256"`
	EvidenceClass       string `json:"evidence_class"`
	ProviderOriginProof bool   `json:"provider_origin_proof"`
	DispatchQualified   bool   `json:"dispatch_gate_qualified"`
}

// beginPayPalDashboardSellerAppReview starts a fresh exact owner challenge
// for a digest the owner says identifies the reviewed PayPal dashboard
// artifact. BHG does not ingest or verify the artifact bytes; the receipt is a
// protected local owner observation and never provider-origin role proof.
func (h *Handler) beginPayPalDashboardSellerAppReview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request paypalDashboardReviewOptionsRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReview || !validPayPalDashboardArtifactSHA256(request.ArtifactSHA256) {
		writeError(w, http.StatusBadRequest, "confirm that you reviewed the exact Sandbox seller, REST app, and Invoicing-enabled dashboard evidence; provide its SHA-256 digest")
		return
	}
	workflow, ok := h.paypalIdentity.(PayPalDashboardReviewWorkflow)
	if !ok || nilPayPalAPIConfiguration(workflow) {
		writeError(w, http.StatusServiceUnavailable, "the protected Sandbox dashboard-review receipt workflow is unavailable")
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || nilPayPalAPIConfiguration(ceremony) {
		writeError(w, http.StatusServiceUnavailable, "the protected exact owner-verification ceremony is unavailable")
		return
	}
	action, err := workflow.PreparePayPalDashboardSellerAppReviewAction(r.Context(), request.ArtifactSHA256, paypalPermissionAssessmentFreshnessPolicy())
	if err != nil {
		writePayPalDashboardReviewError(w, err)
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action || options.CeremonyID == "" {
		writeError(w, http.StatusConflict, "a fresh owner-verification challenge for this exact Sandbox dashboard review could not be prepared")
		return
	}
	options.Evidence, err = json.Marshal(struct {
		ArtifactSHA256 string `json:"artifact_sha256"`
		EvidenceClass  string `json:"evidence_class"`
	}{request.ArtifactSHA256, "owner_reviewed_dashboard_artifact"})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the exact dashboard-review action could not be serialized")
		return
	}
	writeJSON(w, http.StatusCreated, paypalDashboardReviewOptionsResponse{
		Options: options, ArtifactSHA256: request.ArtifactSHA256,
		EvidenceClass: "owner_reviewed_dashboard_artifact", ProviderOriginProof: false, DispatchQualified: false,
	})
}

// completePayPalDashboardSellerAppReview stores the immutable owner review
// after the authenticator proves the exact current artifact and linked
// Sandbox identity/scope references. It performs no provider request.
func (h *Handler) completePayPalDashboardSellerAppReview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request paypalDashboardReviewCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	request.CeremonyID = strings.TrimSpace(request.CeremonyID)
	if request.CeremonyID == "" || !validJSONCredential(request.Assertion) || !validPayPalDashboardArtifactSHA256(request.ArtifactSHA256) {
		writeError(w, http.StatusBadRequest, "a current exact dashboard-review challenge, its artifact digest, and WebAuthn assertion are required")
		return
	}
	workflow, ok := h.paypalIdentity.(PayPalDashboardReviewWorkflow)
	if !ok || nilPayPalAPIConfiguration(workflow) {
		writeError(w, http.StatusServiceUnavailable, "the protected Sandbox dashboard-review receipt workflow is unavailable")
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || nilPayPalAPIConfiguration(ceremony) {
		writeError(w, http.StatusServiceUnavailable, "the protected exact owner-verification ceremony is unavailable")
		return
	}
	action, err := workflow.PreparePayPalDashboardSellerAppReviewAction(r.Context(), request.ArtifactSHA256, paypalPermissionAssessmentFreshnessPolicy())
	if err != nil {
		writePayPalDashboardReviewError(w, err)
		return
	}
	var receipt execution.PayPalDashboardSellerAppReviewReceipt
	var recordErr error
	_, err = ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
		receipt, recordErr = workflow.RecordPayPalDashboardSellerAppReview(
			r.Context(), request.ArtifactSHA256, action, proof, paypalPermissionAssessmentFreshnessPolicy(),
		)
		return recordErr
	})
	if err != nil || recordErr != nil {
		if recordErr != nil {
			writePayPalDashboardReviewError(w, recordErr)
			return
		}
		writeError(w, http.StatusConflict, "the dashboard-review challenge was canceled, expired, replayed, or no longer matched current Sandbox identity and app-scope evidence")
		return
	}
	writeJSON(w, http.StatusCreated, receipt)
}

func writePayPalDashboardReviewError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
		writeError(w, http.StatusConflict, "same-user process isolation is not qualified; no dashboard review was recorded")
	case errors.Is(err, execution.ErrPayPalDashboardReviewPrerequisite), errors.Is(err, execution.ErrPayPalMerchantAuthorityPrerequisite),
		errors.Is(err, execution.ErrPayPalAccountIdentityNotFound), errors.Is(err, execution.ErrPayPalScopeCheckNotFound):
		writeError(w, http.StatusConflict, "fresh verified Sandbox Business identity, current Invoicing read scope, and token app identity are required; no review was recorded")
	case errors.Is(err, execution.ErrPayPalDashboardReviewProof), errors.Is(err, execution.ErrPayPalDashboardReviewAction):
		writeError(w, http.StatusConflict, "the exact dashboard artifact action is invalid, stale, or lacks fresh owner verification; no review was recorded")
	case errors.Is(err, execution.ErrLedgerQuarantined), errors.Is(err, execution.ErrExecutionReceiptIntegrity):
		writeError(w, http.StatusConflict, "the protected ledger or receipt history failed integrity checks; no dashboard review was recorded")
	default:
		writeError(w, http.StatusServiceUnavailable, "the protected Sandbox dashboard-review receipt could not be prepared or stored")
	}
}

func validPayPalDashboardArtifactSHA256(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
