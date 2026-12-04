package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

const (
	passportRestartAcceptanceBasePath    = "/api/v1/acceptance/passport/restart"
	passportRestartAcceptanceTitle       = "BHG synthetic Passport restart acceptance"
	passportRestartAcceptanceBody        = "Owner-reviewed synthetic wording retained across the packaged service restart."
	passportRestartAcceptanceSourceText  = "Synthetic agreement excerpt: The service term is 30 days, with a written notice requirement."
	passportRestartAcceptanceMessageText = "Synthetic review message: The service term is 30 days, with a written notice requirement."
	passportRestartAcceptanceQuote       = "The service term is 30 days,"
)

type passportRestartAcceptanceOptionsRequest struct {
	ConfirmExactAction bool `json:"confirm_exact_action"`
}

type passportRestartAcceptanceCompleteRequest struct {
	CeremonyID         string          `json:"ceremony_id"`
	StoreID            string          `json:"store_id"`
	ExpectedRevision   uint64          `json:"expected_revision"`
	ConfirmExactAction bool            `json:"confirm_exact_action"`
	Assertion          json.RawMessage `json:"assertion"`
}

type passportRestartAcceptanceCancelRequest struct {
	CeremonyID       string `json:"ceremony_id"`
	StoreID          string `json:"store_id"`
	ExpectedRevision uint64 `json:"expected_revision"`
}

type passportRestartAcceptancePayload struct {
	Kind             string                            `json:"kind"`
	Title            string                            `json:"title"`
	Body             string                            `json:"body"`
	StoreID          string                            `json:"store_id"`
	ExpectedRevision uint64                            `json:"expected_revision"`
	Provenance       agentcontext.ContinuityProvenance `json:"provenance"`
}

type passportRestartAcceptanceEvidence struct {
	SourceText  string                            `json:"source_text"`
	MessageText string                            `json:"message_text"`
	Provenance  agentcontext.ContinuityProvenance `json:"provenance"`
}

type passportRestartAcceptanceSnapshot struct {
	StoreID            string                        `json:"store_id"`
	Revision           uint64                        `json:"revision"`
	Items              []agentcontext.ContinuityItem `json:"items"`
	ETag               string                        `json:"etag"`
	Retention          string                        `json:"retention"`
	Recovery           string                        `json:"recovery"`
	VaultQualification string                        `json:"vault_qualification"`
}

type passportRestartAcceptanceStatus struct {
	Available            bool   `json:"available"`
	OwnerSessionRequired bool   `json:"owner_session_required"`
	DataClass            string `json:"data_class"`
	Qualification        string `json:"qualification"`
}

type passportRestartAcceptanceResult struct {
	Snapshot         passportRestartAcceptanceSnapshot `json:"snapshot"`
	PassportActionID string                            `json:"passport_action_id"`
	ActionEvidence   authority.VerifiedActionEvidence  `json:"passport_action_evidence"`
}

// ConfigurePassportRestartAcceptance mounts a fixed synthetic-only Passport
// workflow in a verified installed BHG package while the ordinary protected
// data and provider routes remain gated by their independent qualifications.
func ConfigurePassportRestartAcceptance(handler http.Handler, repository agentcontext.ContinuityRepository, ownerID, packageFamily string) error {
	wrapped, ok := handler.(*closeableHandler)
	if !ok || wrapped.api == nil || repository == nil ||
		strings.TrimSpace(ownerID) == "" || strings.TrimSpace(ownerID) != ownerID ||
		strings.TrimSpace(packageFamily) == "" || strings.TrimSpace(packageFamily) != packageFamily {
		return errors.New("the packaged synthetic Passport restart route requires a service repository, owner, and exact package family")
	}
	if wrapped.api.passportRestartAcceptanceRepository != nil {
		return errors.New("the packaged synthetic Passport restart route is already configured")
	}
	wrapped.api.passportRestartAcceptanceRepository = repository
	wrapped.api.passportRestartAcceptanceOwnerID = ownerID
	wrapped.api.passportRestartAcceptancePackageFamily = packageFamily
	return nil
}

func registerPassportRestartAcceptanceRoutes(mux *http.ServeMux, h *Handler) {
	mux.HandleFunc("GET "+passportRestartAcceptanceBasePath+"/status", h.requireOwnerVerificationManagerFor(h.passportRestartAcceptanceStatus))
	mux.HandleFunc("GET "+passportRestartAcceptanceBasePath+"/readback", h.requireOwnerVerificationManagerFor(h.passportRestartAcceptanceReadback))
	mux.HandleFunc("POST "+passportRestartAcceptanceBasePath+"/options", h.requireOwnerVerificationManagerFor(h.passportRestartAcceptanceOptions))
	mux.HandleFunc("POST "+passportRestartAcceptanceBasePath+"/complete", h.requireOwnerVerificationManagerFor(h.passportRestartAcceptanceComplete))
	mux.HandleFunc("POST "+passportRestartAcceptanceBasePath+"/cancel", h.requireOwnerVerificationManagerFor(h.passportRestartAcceptanceCancel))
}

func (h *Handler) passportRestartAcceptanceStatus(w http.ResponseWriter, r *http.Request) {
	if !h.requirePassportRestartAcceptancePackage(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, passportRestartAcceptanceStatus{
		Available:            h.passportRestartAcceptanceRepository != nil && h.passportRestartAcceptanceOwnerID != "",
		OwnerSessionRequired: true, DataClass: "fixed_synthetic_fixture",
		Qualification: "synthetic_only_unqualified",
	})
}

func (h *Handler) passportRestartAcceptanceReadback(w http.ResponseWriter, r *http.Request) {
	if !h.requirePassportRestartAcceptancePackage(w, r) || !h.requirePassportRestartAcceptanceOwnerSession(w, r) {
		return
	}
	snapshot, err := h.passportRestartAcceptanceRepository.Snapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the synthetic Passport candidate is unavailable or contains unexpected state; BHG did not use a memory fallback")
		return
	}
	writeJSON(w, http.StatusOK, passportRestartAcceptanceSnapshotFrom(snapshot))
}

func (h *Handler) passportRestartAcceptanceOptions(w http.ResponseWriter, r *http.Request) {
	if !h.requirePassportRestartAcceptancePackage(w, r) {
		return
	}
	var request passportRestartAcceptanceOptionsRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmExactAction {
		writeError(w, http.StatusBadRequest, "review the fixed synthetic Passport item and citation before preparing owner verification")
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || ceremony == nil || h.passportRestartAcceptanceRepository == nil {
		writeError(w, http.StatusServiceUnavailable, "the service-owned synthetic Passport acceptance workflow is unavailable")
		return
	}
	snapshot, err := h.passportRestartAcceptanceRepository.Snapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the synthetic Passport candidate could not be read; no write was attempted")
		return
	}
	if snapshot.Revision != 0 || len(snapshot.Items) != 0 {
		writeError(w, http.StatusConflict, "the fixed synthetic item already exists; read it back instead of creating another")
		return
	}
	action, payload, evidence, err := passportRestartAcceptanceAction(snapshot.StoreID, snapshot.Revision, h.passportRestartAcceptanceOwnerID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the exact synthetic Passport action could not be prepared")
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action {
		writeError(w, http.StatusConflict, "a fresh owner-verification challenge for this exact Passport item could not be prepared")
		return
	}
	options.Payload = payload
	options.Evidence = evidence
	writeJSON(w, http.StatusCreated, options)
}

func (h *Handler) passportRestartAcceptanceComplete(w http.ResponseWriter, r *http.Request) {
	if !h.requirePassportRestartAcceptancePackage(w, r) {
		return
	}
	var request passportRestartAcceptanceCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" || request.StoreID == "" || request.ExpectedRevision != 0 ||
		!request.ConfirmExactAction || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "a fresh challenge, unchanged empty store, reviewed exact action, and WebAuthn assertion are required")
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || ceremony == nil || h.passportRestartAcceptanceRepository == nil {
		writeError(w, http.StatusServiceUnavailable, "the service-owned synthetic Passport acceptance workflow is unavailable")
		return
	}
	action, _, _, err := passportRestartAcceptanceAction(request.StoreID, request.ExpectedRevision, h.passportRestartAcceptanceOwnerID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the exact synthetic Passport action could not be reconstructed")
		return
	}
	var result passportRestartAcceptanceResult
	_, err = ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
		if !proof.Matches(action) || proof.ChallengeID() != request.CeremonyID || !time.Now().Before(proof.ExpiresAt()) {
			return errors.New("owner-action proof does not match the live Passport challenge")
		}
		current, err := h.passportRestartAcceptanceRepository.Snapshot(r.Context())
		if err != nil || current.StoreID != request.StoreID || current.Revision != request.ExpectedRevision || len(current.Items) != 0 {
			return errors.New("the exact synthetic Passport store changed after owner verification began")
		}
		input := passportRestartAcceptanceInput()
		if _, _, err := h.passportRestartAcceptanceRepository.Create(r.Context(), current.StoreID, current.Revision, input); err != nil {
			return err
		}
		after, err := h.passportRestartAcceptanceRepository.Snapshot(r.Context())
		if err != nil || after.StoreID != request.StoreID || after.Revision != 1 || len(after.Items) != 1 ||
			!matchesPassportRestartAcceptanceItem(after.Items[0]) {
			return errors.New("the fixed synthetic Passport save did not pass exact readback")
		}
		result = passportRestartAcceptanceResult{
			Snapshot:         passportRestartAcceptanceSnapshotFrom(after),
			PassportActionID: action.ActionID,
			ActionEvidence:   proof.Evidence(),
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusConflict, "owner verification expired, was replayed, or did not match the unchanged Passport item; refresh before continuing")
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (h *Handler) passportRestartAcceptanceCancel(w http.ResponseWriter, r *http.Request) {
	if !h.requirePassportRestartAcceptancePackage(w, r) {
		return
	}
	var request passportRestartAcceptanceCancelRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" || request.StoreID == "" || request.ExpectedRevision != 0 {
		writeError(w, http.StatusBadRequest, "the current exact synthetic Passport challenge is required")
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || ceremony == nil || h.passportRestartAcceptanceRepository == nil {
		writeError(w, http.StatusServiceUnavailable, "the synthetic Passport cancellation workflow is unavailable")
		return
	}
	action, _, _, err := passportRestartAcceptanceAction(request.StoreID, request.ExpectedRevision, h.passportRestartAcceptanceOwnerID)
	if err != nil || ceremony.CancelOwnerAction(r.Context(), request.CeremonyID, action) != nil {
		writeError(w, http.StatusConflict, "the Passport challenge is no longer available and will expire automatically")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) requirePassportRestartAcceptancePackage(w http.ResponseWriter, r *http.Request) bool {
	client, ok := verifiedtransport.PackagedBrokerPipeClientFromContext(r.Context())
	if !ok || h.passportRestartAcceptancePackageFamily == "" ||
		!strings.EqualFold(client.PackageFamily, h.passportRestartAcceptancePackageFamily) {
		writeError(w, http.StatusForbidden, "the fixed synthetic Passport workflow is available only through the verified installed BHG package")
		return false
	}
	if h.passportRestartAcceptanceRepository == nil || h.passportRestartAcceptanceOwnerID == "" {
		writeError(w, http.StatusServiceUnavailable, "the fixed synthetic Passport store is not configured")
		return false
	}
	return true
}

func (h *Handler) requirePassportRestartAcceptanceOwnerSession(w http.ResponseWriter, r *http.Request) bool {
	if h.ownerSessions == nil {
		writeError(w, http.StatusServiceUnavailable, "service-owned owner sessions are unavailable; Passport data was not read")
		return false
	}
	cookie, err := r.Cookie(ownerSessionCookieName)
	if err != nil || cookie.Value == "" {
		writeError(w, http.StatusUnauthorized, "verify the BHG owner again before recovering the synthetic Passport item")
		return false
	}
	session, err := h.ownerSessions.ResolveOwnerSession(r.Context(), cookie.Value)
	if err != nil || session.OwnerID() != h.passportRestartAcceptanceOwnerID {
		clearOwnerSessionCookie(w)
		writeError(w, http.StatusUnauthorized, "the owner session expired or was revoked; verify again before recovering Passport")
		return false
	}
	return true
}

func passportRestartAcceptanceAction(storeID string, revision uint64, ownerID string) (authority.OwnerAction, json.RawMessage, json.RawMessage, error) {
	if strings.TrimSpace(storeID) == "" || strings.TrimSpace(ownerID) == "" || revision != 0 {
		return authority.OwnerAction{}, nil, nil, errors.New("invalid synthetic Passport store state")
	}
	provenance := passportRestartAcceptanceProvenance()
	payload, err := json.Marshal(passportRestartAcceptancePayload{
		Kind: "note", Title: passportRestartAcceptanceTitle, Body: passportRestartAcceptanceBody,
		StoreID: storeID, ExpectedRevision: revision, Provenance: provenance,
	})
	if err != nil {
		return authority.OwnerAction{}, nil, nil, err
	}
	evidence, err := json.Marshal(passportRestartAcceptanceEvidence{
		SourceText: passportRestartAcceptanceSourceText, MessageText: passportRestartAcceptanceMessageText,
		Provenance: provenance,
	})
	if err != nil {
		return authority.OwnerAction{}, nil, nil, err
	}
	payloadDigest := sha256.Sum256(payload)
	evidenceDigest := sha256.Sum256(evidence)
	action := authority.OwnerAction{
		ActionID: "bhg.synthetic.passport.restart.v1", Operation: "passport.synthetic_item.save",
		AccountIdentity: ownerID,
		PayloadSHA256:   hex.EncodeToString(payloadDigest[:]), EvidenceSHA256: hex.EncodeToString(evidenceDigest[:]),
		PolicyID: "bhg.passport_restart_acceptance.v1", PolicyVersion: 1,
	}
	return action, payload, evidence, nil
}

func passportRestartAcceptanceInput() agentcontext.ContinuityInput {
	provenance := passportRestartAcceptanceProvenance()
	return agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: passportRestartAcceptanceTitle, Body: passportRestartAcceptanceBody, Provenance: &provenance,
		},
	}
}

func passportRestartAcceptanceProvenance() agentcontext.ContinuityProvenance {
	source := []byte(passportRestartAcceptanceSourceText)
	message := []byte(passportRestartAcceptanceMessageText)
	startByte := 26
	endByte := startByte + len(passportRestartAcceptanceQuote)
	quote := message[startByte:endByte]
	sourceDigest := sha256.Sum256(source)
	messageDigest := sha256.Sum256(message)
	quoteDigest := sha256.Sum256(quote)
	return agentcontext.ContinuityProvenance{
		SourceID: "synth-passport-source-001", SourceKind: "synthetic",
		SourceRef: "synth-passport-agreement-001", MessageRef: "synth-passport-message-001",
		SourceSHA256: hex.EncodeToString(sourceDigest[:]), MessageSHA256: hex.EncodeToString(messageDigest[:]),
		StartByte: startByte, EndByte: endByte, QuoteSHA256: hex.EncodeToString(quoteDigest[:]),
		CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
	}
}

func matchesPassportRestartAcceptanceItem(item agentcontext.ContinuityItem) bool {
	if item.ID == "" || item.Kind != "note" || len(item.Versions) != 1 {
		return false
	}
	version := item.Versions[0]
	return version.Number == 1 && version.Title == passportRestartAcceptanceTitle &&
		version.Body == passportRestartAcceptanceBody && version.Topic == "" &&
		version.ValidFrom == "" && version.ValidUntil == "" && !version.SavedAt.IsZero() &&
		version.Provenance != nil && *version.Provenance == passportRestartAcceptanceProvenance()
}

func passportRestartAcceptanceSnapshotFrom(snapshot agentcontext.ContinuityRepositorySnapshot) passportRestartAcceptanceSnapshot {
	items := append([]agentcontext.ContinuityItem(nil), snapshot.Items...)
	return passportRestartAcceptanceSnapshot{
		StoreID: snapshot.StoreID, Revision: snapshot.Revision, Items: items,
		ETag:               passportItemsETag(snapshot.StoreID, snapshot.Revision),
		Retention:          agentcontext.ContinuityRetentionPersistentCandidate,
		Recovery:           agentcontext.ContinuityRecoveryPersistentCandidate,
		VaultQualification: agentcontext.ContinuityVaultUnqualified,
	}
}
