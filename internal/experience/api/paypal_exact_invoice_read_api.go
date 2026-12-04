package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type paypalExactInvoiceReadOptionsRequest struct {
	Confirm bool `json:"confirm_exact_invoice_read"`
}

type paypalExactInvoiceReadCompleteRequest struct {
	ActionID   string          `json:"action_id"`
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
}

// beginPayPalExactInvoiceRead starts a one-use owner challenge bound to the
// exact selected invoice ID and the current seller/app/identity/scope receipts.
// It does not make a provider request.
func (h *Handler) beginPayPalExactInvoiceRead(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request paypalExactInvoiceReadOptionsRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	invoiceID := strings.TrimSpace(r.PathValue("invoiceID"))
	if !request.Confirm || invoiceID == "" {
		writeError(w, http.StatusBadRequest, "explicit confirmation for one exact Sandbox invoice ID is required")
		return
	}
	if _, err := h.withPayPalProtectedReadCapability(r.Context(), execution.PayPalProtectedInvoiceRead, invoiceID); err != nil {
		writePayPalExactInvoiceReadError(w, err)
		return
	}
	workflow, ok := h.paypalIdentity.(PayPalExactInvoiceReadWorkflow)
	if !ok || nilPayPalAPIConfiguration(workflow) {
		writeError(w, http.StatusServiceUnavailable, "the protected exact selected-invoice read workflow is not configured; no invoice request was made")
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || nilPayPalAPIConfiguration(ceremony) {
		writeError(w, http.StatusServiceUnavailable, "the protected exact owner-verification ceremony is unavailable")
		return
	}
	action, err := workflow.PreparePayPalExactInvoiceReadAction(r.Context(), invoiceID, paypalPermissionAssessmentFreshnessPolicy())
	if err != nil {
		writePayPalExactInvoiceReadError(w, err)
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action || options.CeremonyID == "" {
		writeError(w, http.StatusConflict, "a fresh owner challenge for this exact invoice ID could not be prepared; no provider request was made")
		return
	}
	invoiceIDSHA := execution.PayPalReadConsentDigest(execution.PayPalProtectedInvoiceRead, invoiceID)
	options.Evidence, err = json.Marshal(struct {
		InvoiceIDConsentSHA256 string `json:"invoice_id_consent_sha256"`
		ReadOnly               bool   `json:"read_only"`
	}{invoiceIDSHA, true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the exact invoice-read action could not be serialized")
		return
	}
	writeJSON(w, http.StatusCreated, options)
}

// completePayPalExactInvoiceRead verifies the exact current challenge and then
// issues a request-scoped service capability for precisely this invoice ID.
// The execution workflow rechecks session, evidence, and owner proof before
// GET, then persists only a redacted receipt.
func (h *Handler) completePayPalExactInvoiceRead(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request paypalExactInvoiceReadCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	invoiceID := strings.TrimSpace(r.PathValue("invoiceID"))
	request.ActionID = strings.TrimSpace(request.ActionID)
	request.CeremonyID = strings.TrimSpace(request.CeremonyID)
	receiptID, receiptOK := execution.PayPalExactInvoiceReadReceiptID(request.ActionID)
	if invoiceID == "" || !receiptOK || request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "a selected invoice ID, current exact challenge, and WebAuthn assertion are required")
		return
	}
	workflow, ok := h.paypalIdentity.(PayPalExactInvoiceReadWorkflow)
	if !ok || nilPayPalAPIConfiguration(workflow) {
		writeError(w, http.StatusServiceUnavailable, "the protected exact selected-invoice read workflow is not configured; no invoice request was made")
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || nilPayPalAPIConfiguration(ceremony) {
		writeError(w, http.StatusServiceUnavailable, "the protected exact owner-verification ceremony is unavailable")
		return
	}
	action, err := workflow.PreparePayPalExactInvoiceReadActionForReceipt(r.Context(), invoiceID, receiptID, paypalPermissionAssessmentFreshnessPolicy())
	if err != nil {
		writePayPalExactInvoiceReadError(w, err)
		return
	}
	if action.ActionID != request.ActionID {
		writeError(w, http.StatusConflict, "the exact invoice-read challenge no longer matches current seller/app evidence; no invoice request was made")
		return
	}
	var receipt execution.PayPalExactInvoiceReadReceipt
	var readErr error
	_, err = ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
		readContext, capabilityErr := h.withPayPalProtectedReadCapability(
			r.Context(), execution.PayPalProtectedInvoiceRead, invoiceID)
		if capabilityErr != nil {
			return capabilityErr
		}
		receipt, readErr = workflow.ReadExactPayPalSandboxInvoice(
			readContext, invoiceID, action, proof, paypalPermissionAssessmentFreshnessPolicy())
		return readErr
	})
	if err != nil || readErr != nil {
		if readErr != nil {
			writePayPalExactInvoiceReadError(w, readErr)
			return
		}
		writeError(w, http.StatusConflict, "the exact invoice-read challenge expired, was replayed, or no longer matched current seller/app evidence; no invoice read was recorded")
		return
	}
	writeJSON(w, http.StatusCreated, receipt)
}

func writePayPalExactInvoiceReadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, execution.ErrPayPalExactInvoiceReadProof), errors.Is(err, execution.ErrPayPalExactInvoiceReadAction),
		errors.Is(err, execution.ErrPayPalDashboardReviewPrerequisite), errors.Is(err, execution.ErrPayPalAccountIdentityNotFound),
		errors.Is(err, execution.ErrPayPalScopeCheckNotFound):
		writeError(w, http.StatusConflict, "current Business seller identity, app invoice-read scope, reviewed app/seller binding, and exact owner challenge are required; no invoice request was made")
	case errors.Is(err, execution.ErrPayPalReadCapabilityUnavailable), errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
		writeError(w, http.StatusConflict, "the packaged broker, current owner session, protected credential, or exact read capability is unavailable; no invoice request was made")
	case errors.Is(err, execution.ErrPayPalCredentialUnavailable), errors.Is(err, execution.ErrPayPalCredentialProviderUnavailable),
		errors.Is(err, execution.ErrPayPalNotConfigured):
		writeError(w, http.StatusConflict, "a qualified service-owned Sandbox credential slot is not configured; no invoice request was made")
	case errors.Is(err, execution.ErrPayPalPermissionMissing):
		writeError(w, http.StatusConflict, "the current Sandbox token lacks the exact invoice-read scope; no invoice result was retained")
	case errors.Is(err, execution.ErrLedgerQuarantined), errors.Is(err, execution.ErrExecutionReceiptIntegrity):
		writeError(w, http.StatusConflict, "protected receipt history is quarantined or failed integrity validation; no read receipt was retained")
	case errors.Is(err, execution.ErrPayPalExactInvoiceReadUnavailable), errors.Is(err, execution.ErrLedgerUnavailable):
		writeError(w, http.StatusServiceUnavailable, "the exact selected-invoice read receipt could not be safely recorded")
	case errors.Is(err, execution.ErrPayPalUnavailable):
		writeError(w, http.StatusBadGateway, "PayPal Sandbox did not return a verifiable exact-ID invoice response; no invoice body was retained")
	default:
		writeError(w, http.StatusServiceUnavailable, "the protected exact selected-invoice read is unavailable")
	}
}
