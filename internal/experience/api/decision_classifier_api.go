package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	maxWakeDecisionRequestBytes         = 1 << 10
	maxWakeDecisionCitationExcerptBytes = 4 << 10
	maxWakeDecisionResponseBytes        = 8 << 10
)

type wakeDecisionClassificationRequest struct {
	GrantID string `json:"grant_id"`
}

type wakeDecisionSourceCitation struct {
	SourceID     string `json:"source_id"`
	SourceSHA256 string `json:"source_sha256"`
	Label        string `json:"label"`
	Excerpt      string `json:"excerpt"`
	StartByte    int    `json:"start_byte"`
	EndByte      int    `json:"end_byte"`
}

type wakeDecisionClassificationResponse struct {
	Proposal           learning.DecisionProposal  `json:"proposal"`
	Citation           wakeDecisionSourceCitation `json:"citation"`
	ReviewOnly         bool                       `json:"review_only"`
	Persisted          bool                       `json:"persisted"`
	AuthorityCreated   bool                       `json:"authority_created"`
	ProviderActionable bool                       `json:"provider_actionable"`
}

type wakeDecisionPacketReader func(string) (agentcontext.WakeAnalysisPacket, error)

// classifyWakeDecision returns an exact event-bound fixed-choice proposal to
// the caller. The route must remain owner-verified; this method does not
// mutate the wake, grant, or any retained state.
func (h *Handler) classifyWakeDecision(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.wakes == nil {
		writeModelError(w, http.StatusServiceUnavailable, "wake_analysis_unavailable", "the event source is unavailable for local decision review")
		return
	}
	h.classifyWakeDecisionWithPacketReader(w, r, h.wakes.WakeAnalysisPacket)
}

// classifyWakeDecisionWithPacketReader keeps the production reader fixed to
// WakeCoordinator.WakeAnalysisPacket while giving tests a deterministic way
// to exercise a source change between the pre- and post-inference reads.
func (h *Handler) classifyWakeDecisionWithPacketReader(w http.ResponseWriter, r *http.Request, readPacket wakeDecisionPacketReader) {
	if h == nil || r == nil || readPacket == nil {
		writeModelError(w, http.StatusServiceUnavailable, "wake_analysis_unavailable", "the event source is unavailable for local decision review")
		return
	}
	if !h.wakeAnalysisMu.TryLock() {
		writeModelError(w, http.StatusConflict, "analysis_busy", "another local event review is already running")
		return
	}
	defer h.wakeAnalysisMu.Unlock()

	request, ok := decodeWakeDecisionClassificationRequest(w, r)
	if !ok {
		return
	}
	wakeID := r.PathValue("wakeID")
	if !validWakeDecisionIdentifier(wakeID, 128) || !validWakeDecisionIdentifier(request.GrantID, 128) {
		writeModelError(w, http.StatusBadRequest, "invalid_request", "a valid wake and active event-review grant are required")
		return
	}
	if h.grants == nil || h.models == nil {
		writeModelError(w, http.StatusServiceUnavailable, "review_unavailable", "local event decision review is unavailable in this build")
		return
	}
	adapter, ok := h.models.(learning.DecisionInferenceAdapter)
	if !ok {
		writeModelError(w, http.StatusServiceUnavailable, "review_unavailable", "the configured local model does not provide fixed-choice review")
		return
	}
	grant, ok := h.grants.Active(request.GrantID)
	if !ok {
		writeWakeDecisionGrantError(w, grant)
		return
	}
	if !validWakeDecisionGrant(grant) {
		writeModelError(w, http.StatusForbidden, "grant_mismatch", "the active grant is not an unused fixed-task classifier grant for the fixed local destination")
		return
	}
	if !wakeDecisionDestinationMatches(h.models, grant) {
		_, available := currentLocalModelDestination(h.models)
		if !available {
			writeModelError(w, http.StatusServiceUnavailable, "destination_unavailable", "the fixed local model destination is unavailable")
		} else {
			writeModelError(w, http.StatusConflict, "destination_changed", "the current local destination does not match the owner-reviewed grant")
		}
		return
	}

	packet, err := readPacket(wakeID)
	if err != nil {
		writeWakeDecisionPacketError(w, err)
		return
	}
	if err := validateWakeDecisionPacket(packet, wakeID); err != nil {
		writeWakeDecisionPacketError(w, err)
		return
	}
	if grant.SourceID != packet.Event.ID || !strings.EqualFold(grant.SourceSHA256, packet.SourceSHA256) {
		writeModelError(w, http.StatusConflict, "source_changed", "the grant does not match this exact event source and digest")
		return
	}

	catalog, err := h.models.Scan(r.Context())
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model inventory is unavailable")
		return
	}
	model, ok := findModel(catalog, grant.ModelName, grant.ModelDigest)
	if !catalog.Available || !ok {
		writeModelError(w, http.StatusConflict, "model_unavailable", "the exact model name and digest from the grant are not currently installed")
		return
	}
	if !wakeDecisionDestinationMatches(h.models, grant) {
		writeModelError(w, http.StatusConflict, "destination_changed", "the local destination changed during model verification")
		return
	}
	if !wakeDecisionGrantStillActive(h.grants, grant) {
		current, _ := h.grants.Active(grant.ID)
		writeWakeDecisionGrantError(w, current)
		return
	}
	preInferencePacket, err := readPacket(wakeID)
	if err != nil {
		writeWakeDecisionPacketError(w, err)
		return
	}
	if err := validateWakeDecisionPacket(preInferencePacket, wakeID); err != nil {
		writeWakeDecisionPacketError(w, err)
		return
	}
	if !sameWakeDecisionPacket(packet, preInferencePacket) {
		writeModelError(w, http.StatusConflict, "source_changed", "the event changed while the exact local review was being prepared")
		return
	}

	analysisContext, cancel := context.WithTimeout(r.Context(), wakeAnalysisRequestTimeout)
	h.registerWakeAnalysisCancel(grant.ID, cancel)
	defer func() {
		h.unregisterWakeAnalysisCancel(grant.ID)
		cancel()
	}()
	if r.Context().Err() != nil {
		return
	}
	if !wakeDecisionGrantStillActive(h.grants, grant) {
		current, _ := h.grants.Active(grant.ID)
		writeWakeDecisionGrantError(w, current)
		return
	}
	if !wakeDecisionDestinationMatches(h.models, grant) {
		writeModelError(w, http.StatusConflict, "destination_changed", "the local destination changed before classification started")
		return
	}
	lastPreInferencePacket, err := readPacket(wakeID)
	if err != nil {
		writeWakeDecisionPacketError(w, err)
		return
	}
	if err := validateWakeDecisionPacket(lastPreInferencePacket, wakeID); err != nil {
		writeWakeDecisionPacketError(w, err)
		return
	}
	if !sameWakeDecisionPacket(packet, lastPreInferencePacket) {
		writeModelError(w, http.StatusConflict, "source_changed", "the event changed immediately before classification")
		return
	}

	requestBindingID := wakeDecisionRequestID(wakeID, packet, grant)
	classifier := learning.NewDecisionClassifier(h.grants, adapter)
	proposal, inferenceErr := classifier.Classify(analysisContext, learning.DecisionClassificationRequest{
		RequestID:     requestBindingID,
		TaskID:        learning.DecisionClassificationTaskID,
		ContextID:     packet.Event.ID,
		ContextSHA256: packet.SourceSHA256,
		Context:       packet.Source,
		Choices:       []learning.DecisionChoiceID{learning.DecisionChoiceA, learning.DecisionChoiceB},
		Model:         model,
		Purpose:       grant.Purpose,
		Destination:   grant.Destination,
		GrantID:       grant.ID,
	})
	if r.Context().Err() != nil {
		return
	}

	postInferencePacket, err := readPacket(wakeID)
	if err != nil {
		writeWakeDecisionPacketError(w, err)
		return
	}
	if err := validateWakeDecisionPacket(postInferencePacket, wakeID); err != nil {
		writeWakeDecisionPacketError(w, err)
		return
	}
	if !sameWakeDecisionPacket(packet, postInferencePacket) {
		writeModelError(w, http.StatusConflict, "source_changed", "the event changed during classification; no proposal was returned")
		return
	}
	if !wakeDecisionGrantStillActive(h.grants, grant) {
		current, _ := h.grants.Active(grant.ID)
		writeWakeDecisionGrantError(w, current)
		return
	}
	if !wakeDecisionDestinationMatches(h.models, grant) {
		writeModelError(w, http.StatusConflict, "destination_changed", "the local destination changed during classification; no proposal was returned")
		return
	}
	postCatalog, err := h.models.Scan(r.Context())
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model inventory could not be rechecked after classification")
		return
	}
	if _, ok := findModel(postCatalog, grant.ModelName, grant.ModelDigest); !postCatalog.Available || !ok {
		writeModelError(w, http.StatusConflict, "model_changed", "the exact model identity changed during classification; no proposal was returned")
		return
	}
	if inferenceErr != nil {
		writeDecisionClassifierError(w, inferenceErr, analysisContext)
		return
	}

	citation, err := wakeDecisionCitation(postInferencePacket)
	if err != nil {
		writeModelError(w, http.StatusBadGateway, "citation_unavailable", "the exact event citation could not be bounded safely")
		return
	}
	response := wakeDecisionClassificationResponse{
		Proposal: proposal, Citation: citation, ReviewOnly: true,
		Persisted: false, AuthorityCreated: false, ProviderActionable: false,
	}
	responseBody, err := json.Marshal(response)
	if err != nil || len(responseBody) > maxWakeDecisionResponseBytes {
		writeModelError(w, http.StatusBadGateway, "response_too_large", "the proposal response exceeded its local review bound")
		return
	}

	// Grant revocation uses the same lock. Keep the final active/source checks
	// and response write in that critical section so revocation cannot win
	// between the last check and exposing a proposal.
	h.wakeAnalysisGrantMu.Lock()
	defer h.wakeAnalysisGrantMu.Unlock()
	if r.Context().Err() != nil {
		return
	}
	finalGrant, active := h.grants.Active(grant.ID)
	if !active || !sameWakeAnalysisGrant(finalGrant, grant) {
		writeWakeDecisionGrantError(w, finalGrant)
		return
	}
	if err := analysisContext.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			writeModelError(w, http.StatusGatewayTimeout, "model_timeout", "local fixed-choice review timed out")
		} else {
			writeModelError(w, http.StatusConflict, "classification_cancelled", "local fixed-choice review was cancelled before the proposal response")
		}
		return
	}
	finalPacket, err := readPacket(wakeID)
	if err != nil {
		writeWakeDecisionPacketError(w, err)
		return
	}
	if err := validateWakeDecisionPacket(finalPacket, wakeID); err != nil {
		writeWakeDecisionPacketError(w, err)
		return
	}
	if !sameWakeDecisionPacket(packet, finalPacket) {
		writeModelError(w, http.StatusConflict, "source_changed", "the event changed before the proposal response; no proposal was returned")
		return
	}
	if !wakeDecisionDestinationMatches(h.models, grant) {
		writeModelError(w, http.StatusConflict, "destination_changed", "the local destination changed before the proposal response")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(responseBody)
}

func decodeWakeDecisionClassificationRequest(w http.ResponseWriter, r *http.Request) (wakeDecisionClassificationRequest, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return wakeDecisionClassificationRequest{}, false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWakeDecisionRequestBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "decision review request exceeds its 1 KiB limit")
		return wakeDecisionClassificationRequest{}, false
	}
	var request wakeDecisionClassificationRequest
	if err := strictjson.Decode(data, &request); err != nil {
		writeError(w, http.StatusBadRequest, "decision review request is invalid or does not match the expected shape")
		return wakeDecisionClassificationRequest{}, false
	}
	return request, true
}

func validWakeDecisionIdentifier(value string, maxLength int) bool {
	if len(value) == 0 || len(value) > maxLength {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || strings.ContainsRune("._:-", char) {
			continue
		}
		return false
	}
	return true
}

func validWakeDecisionGrant(grant authority.LocalModelGrant) bool {
	return grant.ID != "" && grant.Status == "granted" && grant.RevokedAt == nil && grant.ConsumedAt == nil &&
		grant.Purpose == learning.DecisionClassifierPurpose && grant.Destination == learning.OllamaBaseURL
}

func wakeDecisionGrantStillActive(grants *authority.LocalModelGrantStore, expected authority.LocalModelGrant) bool {
	if grants == nil {
		return false
	}
	current, active := grants.Active(expected.ID)
	return active && validWakeDecisionGrant(current) && sameWakeAnalysisGrant(current, expected)
}

func wakeDecisionDestinationMatches(models learning.LocalModelProvider, grant authority.LocalModelGrant) bool {
	destination, available := currentLocalModelDestination(models)
	return available && destination == learning.OllamaBaseURL && destination == grant.Destination
}

func validateWakeDecisionPacket(packet agentcontext.WakeAnalysisPacket, wakeID string) error {
	if packet.Wake.ID != wakeID || packet.Wake.EventID == "" || packet.Wake.EventID != packet.Event.ID ||
		packet.Wake.State != agentcontext.WakeStateQueued || packet.Wake.SessionState != agentcontext.WakeSessionInitialized ||
		packet.Event.ReferenceOnly || len(packet.Source) == 0 || len(packet.Source) > agentcontext.MaxWakeAnalysisSourceBytes || !utf8.Valid(packet.Source) {
		return agentcontext.ErrWakeAnalysisConflict
	}
	digest := sha256.Sum256(packet.Source)
	if !strings.EqualFold(hex.EncodeToString(digest[:]), packet.SourceSHA256) {
		return agentcontext.ErrWakeAnalysisSourceChanged
	}
	return nil
}

func sameWakeDecisionPacket(expected, current agentcontext.WakeAnalysisPacket) bool {
	return expected.Wake.ID == current.Wake.ID && expected.Event.ID == current.Event.ID &&
		strings.EqualFold(expected.SourceSHA256, current.SourceSHA256) && string(expected.Source) == string(current.Source)
}

func wakeDecisionRequestID(wakeID string, packet agentcontext.WakeAnalysisPacket, grant authority.LocalModelGrant) string {
	binding, _ := json.Marshal(struct {
		WakeID       string `json:"wake_id"`
		TaskID       string `json:"task_id"`
		EventID      string `json:"event_id"`
		SourceSHA256 string `json:"source_sha256"`
		ModelName    string `json:"model_name"`
		ModelDigest  string `json:"model_digest"`
		Purpose      string `json:"purpose"`
		Destination  string `json:"destination"`
		GrantID      string `json:"grant_id"`
	}{wakeID, learning.DecisionClassificationTaskID, packet.Event.ID, packet.SourceSHA256, grant.ModelName, grant.ModelDigest, grant.Purpose, grant.Destination, grant.ID})
	digest := sha256.Sum256(binding)
	return "decision_" + hex.EncodeToString(digest[:])
}

func wakeDecisionCitation(packet agentcontext.WakeAnalysisPacket) (wakeDecisionSourceCitation, error) {
	if len(packet.Source) == 0 || !utf8.Valid(packet.Source) {
		return wakeDecisionSourceCitation{}, errors.New("event source is not valid UTF-8")
	}
	end := len(packet.Source)
	if end > maxWakeDecisionCitationExcerptBytes {
		end = maxWakeDecisionCitationExcerptBytes
		for end > 0 && !utf8.Valid(packet.Source[:end]) {
			end--
		}
	}
	if end == 0 {
		return wakeDecisionSourceCitation{}, errors.New("event source has no UTF-8-safe citation prefix")
	}
	return wakeDecisionSourceCitation{
		SourceID: packet.Event.ID, SourceSHA256: strings.ToLower(packet.SourceSHA256),
		Label:   fmt.Sprintf("Event source citation excerpt · bytes 0–%d of %d", end, len(packet.Source)),
		Excerpt: string(packet.Source[:end]), StartByte: 0, EndByte: end,
	}, nil
}

func writeWakeDecisionGrantError(w http.ResponseWriter, grant authority.LocalModelGrant) {
	switch grant.Status {
	case "expired":
		writeModelError(w, http.StatusGone, "grant_expired", "the exact event-review grant has expired")
	case "revoked":
		writeModelError(w, http.StatusForbidden, "grant_revoked", "the event-review grant was revoked and no proposal was returned")
	case "consumed":
		writeModelError(w, http.StatusConflict, "grant_consumed", "the event-review grant has already been used")
	default:
		writeModelError(w, http.StatusForbidden, "grant_inactive", "an active exact fixed-task classifier grant is required")
	}
}

func writeWakeDecisionPacketError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, agentcontext.ErrWakeNotFound):
		writeError(w, http.StatusNotFound, "wake request not found")
	case errors.Is(err, agentcontext.ErrWakeAnalysisReferenceOnly):
		writeModelError(w, http.StatusConflict, "source_reference_only", "this wake contains only a protected source reference and cannot be sent to the local classifier")
	case errors.Is(err, agentcontext.ErrWakeAnalysisSourceTooLarge):
		writeModelError(w, http.StatusRequestEntityTooLarge, "source_too_large", "event exceeds the 6 KiB local analysis packet limit")
	case errors.Is(err, agentcontext.ErrWakeAnalysisSourceChanged):
		writeModelError(w, http.StatusConflict, "source_changed", "the exact event packet digest no longer matches")
	default:
		writeError(w, http.StatusConflict, "wake request is no longer eligible for local decision review")
	}
}

func writeDecisionClassifierError(w http.ResponseWriter, err error, requestContext context.Context) {
	switch {
	case errors.Is(err, learning.ErrDecisionClassifierGrantInactive):
		writeModelError(w, http.StatusForbidden, "grant_inactive", "the exact fixed-task classifier grant is no longer active")
	case errors.Is(err, learning.ErrDecisionClassifierInvalidRequest):
		writeModelError(w, http.StatusBadGateway, "classification_request_invalid", "the bounded fixed-choice request could not be validated")
	case errors.Is(err, learning.ErrDecisionClassifierOutputInvalid):
		writeModelError(w, http.StatusBadGateway, "classification_schema_mismatch", "the local classifier response did not match the fixed-choice schema")
	case errors.Is(err, learning.ErrDecisionClassifierSyntheticOnly):
		writeModelError(w, http.StatusServiceUnavailable, "review_unavailable", "the configured classifier does not support this local review request")
	case errors.Is(err, context.Canceled), errors.Is(requestContext.Err(), context.Canceled):
		return
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, learning.ErrModelRequestTimeout), errors.Is(requestContext.Err(), context.DeadlineExceeded):
		writeModelError(w, http.StatusGatewayTimeout, "model_timeout", "local fixed-choice review timed out")
	case errors.Is(err, learning.ErrModelResidencyMismatch):
		writeModelError(w, http.StatusConflict, "model_changed", "the installed model digest changed during classification")
	case errors.Is(err, learning.ErrModelResponseTooLarge):
		writeModelError(w, http.StatusBadGateway, "response_too_large", "local classifier response exceeded its safety limit")
	case errors.Is(err, learning.ErrModelResponseIncomplete):
		writeModelError(w, http.StatusBadGateway, "incomplete_response", "local classifier response was incomplete")
	case errors.Is(err, learning.ErrRuntimeUnavailable):
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "the fixed local model runtime is unavailable")
	default:
		var statusError *learning.HTTPStatusError
		if errors.As(err, &statusError) {
			writeModelError(w, http.StatusBadGateway, "runtime_rejected_request", "the local runtime rejected the structured classification request")
			return
		}
		writeModelError(w, http.StatusBadGateway, "classification_failed", "the local fixed-choice review could not complete")
	}
}
