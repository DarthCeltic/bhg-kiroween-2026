package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const wakeAnalysisRequestTimeout = 2 * time.Minute

var errWakeAnalysisGrantRevoked = errors.New("local event review grant was revoked before result retention")

type wakeAnalysisPreviewResponse struct {
	WakeID         string `json:"wake_id"`
	EventID        string `json:"event_id"`
	AgentID        string `json:"agent_id"`
	EventKind      string `json:"event_kind"`
	EventSubject   string `json:"event_subject"`
	SourceText     string `json:"source_text"`
	SourceSHA256   string `json:"source_sha256"`
	SourceSizeByte int    `json:"source_size_bytes"`
	Purpose        string `json:"purpose"`
	Destination    string `json:"destination"`
	ReviewOnly     bool   `json:"review_only"`
}

type wakeAnalysisGrantRequest struct {
	SourceSHA256 string `json:"source_sha256"`
	ModelName    string `json:"model_name"`
	ModelDigest  string `json:"model_digest"`
	TaskID       string `json:"task_id,omitempty"`
}

type wakeAnalysisRequest struct {
	GrantID string `json:"grant_id"`
}

type wakeAnalysisResponse struct {
	WakeRequest agentcontext.WakeRequest `json:"wake_request"`
	ReviewOnly  bool                     `json:"review_only"`
}

func (h *Handler) previewWakeAnalysis(w http.ResponseWriter, r *http.Request) {
	destinationURL, available := currentLocalModelDestination(h.models)
	if !available || destinationURL != learning.OllamaBaseURL {
		writeModelError(w, http.StatusServiceUnavailable, "destination_unavailable", "the approved local event-review destination is unavailable; no event content was analyzed")
		return
	}
	packet, err := h.wakes.WakeAnalysisPacket(r.PathValue("wakeID"))
	if err != nil {
		writeWakeAnalysisPacketError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wakeAnalysisPreviewResponse{
		WakeID:         packet.Wake.ID,
		EventID:        packet.Event.ID,
		AgentID:        packet.Wake.AgentID,
		EventKind:      packet.Event.Kind,
		EventSubject:   packet.Event.Subject,
		SourceText:     string(packet.Source),
		SourceSHA256:   packet.SourceSHA256,
		SourceSizeByte: len(packet.Source),
		Purpose:        authority.WakeTriageModelPurpose,
		Destination:    destinationURL,
		ReviewOnly:     true,
	})
}

func (h *Handler) grantWakeAnalysis(w http.ResponseWriter, r *http.Request) {
	var request wakeAnalysisGrantRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	purpose, ok := wakeAnalysisGrantPurpose(request.TaskID)
	if !ok {
		writeError(w, http.StatusBadRequest, "the requested event-review task is not supported")
		return
	}
	packet, err := h.wakes.WakeAnalysisPacket(r.PathValue("wakeID"))
	if err != nil {
		writeWakeAnalysisPacketError(w, err)
		return
	}
	if !strings.EqualFold(packet.SourceSHA256, strings.TrimSpace(request.SourceSHA256)) {
		writeModelError(w, http.StatusConflict, "source_changed", "the event changed after its exact local review packet was shown")
		return
	}
	if h.models == nil {
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model metadata is unavailable")
		return
	}
	destinationURL, available := currentLocalModelDestination(h.models)
	if !available {
		writeModelError(w, http.StatusServiceUnavailable, "destination_unavailable", "the approved local event-review destination is unavailable; prepare a new preview before granting access")
		return
	}
	if destinationURL != learning.OllamaBaseURL {
		writeModelError(w, http.StatusConflict, "destination_changed", "the local event-review destination changed after preview; prepare a new exact preview")
		return
	}
	catalog, err := h.models.Scan(r.Context())
	if err != nil {
		if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
			return
		}
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model metadata is unavailable")
		return
	}
	confirmedDestinationURL, available := currentLocalModelDestination(h.models)
	if !available || confirmedDestinationURL != destinationURL {
		writeModelError(w, http.StatusConflict, "destination_changed", "the local event-review destination changed while granting; prepare a new exact preview")
		return
	}
	model, ok := findModel(catalog, request.ModelName, request.ModelDigest)
	if !ok {
		writeModelError(w, http.StatusConflict, "model_unavailable", "selected local model is no longer installed with that digest")
		return
	}
	grant, err := h.grants.GrantForPurposeAtDestination(packet.Event.ID, packet.SourceSHA256, model.Name, model.Digest, purpose, destinationURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "the local event review grant could not be created")
		return
	}
	writeJSON(w, http.StatusCreated, grant)
}

func wakeAnalysisGrantPurpose(taskID string) (string, bool) {
	switch taskID {
	case "":
		return authority.WakeTriageModelPurpose, true
	case learning.DecisionClassificationTaskID:
		return learning.DecisionClassifierPurpose, true
	default:
		return "", false
	}
}

func (h *Handler) analyzeWake(w http.ResponseWriter, r *http.Request) {
	if !h.wakeAnalysisMu.TryLock() {
		writeError(w, http.StatusConflict, "another local event review is already running")
		return
	}
	defer h.wakeAnalysisMu.Unlock()
	if h.models == nil {
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local event review is unavailable in this build")
		return
	}
	analyzer, ok := h.models.(learning.LocalWakeAnalyzer)
	if !ok {
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local event review is unavailable in this build")
		return
	}
	var request wakeAnalysisRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	grant, active := h.grants.Active(request.GrantID)
	if !active || grant.Purpose != authority.WakeTriageModelPurpose {
		writeModelError(w, http.StatusForbidden, "grant_inactive", "an active event-specific local review grant is required")
		return
	}
	if !h.checkWakeAnalysisDestination(w, grant) {
		return
	}
	wakeID := r.PathValue("wakeID")
	packet, err := h.wakes.WakeAnalysisPacket(wakeID)
	if err != nil {
		writeWakeAnalysisPacketError(w, err)
		return
	}
	if grant.SourceID != packet.Event.ID || !strings.EqualFold(grant.SourceSHA256, packet.SourceSHA256) {
		writeModelError(w, http.StatusConflict, "source_changed", "the active grant does not match this exact event packet")
		return
	}
	catalog, err := h.models.Scan(r.Context())
	if err != nil {
		if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
			return
		}
		writeModelError(w, http.StatusServiceUnavailable, "runtime_unavailable", "local model runtime is unavailable")
		return
	}
	if !h.checkWakeAnalysisDestination(w, grant) {
		return
	}
	model, ok := findModel(catalog, grant.ModelName, grant.ModelDigest)
	if !ok {
		writeModelError(w, http.StatusConflict, "model_unavailable", "granted local model is unavailable or has changed")
		return
	}
	currentGrant, active := h.grants.Active(request.GrantID)
	if !active || !sameWakeAnalysisGrant(currentGrant, grant) {
		writeModelError(w, http.StatusForbidden, "grant_revoked", "local event review permission is no longer active")
		return
	}
	currentPacket, err := h.wakes.WakeAnalysisPacket(wakeID)
	if err != nil {
		writeWakeAnalysisPacketError(w, err)
		return
	}
	if !strings.EqualFold(currentPacket.SourceSHA256, packet.SourceSHA256) {
		writeModelError(w, http.StatusConflict, "source_changed", "the event no longer matches the consented source digest")
		return
	}

	analysisContext, cancel := context.WithTimeout(r.Context(), wakeAnalysisRequestTimeout)
	h.registerWakeAnalysisCancel(grant.ID, cancel)
	defer func() {
		h.unregisterWakeAnalysisCancel(grant.ID)
		cancel()
	}()
	currentGrant, active = h.grants.Active(request.GrantID)
	if !active || !sameWakeAnalysisGrant(currentGrant, grant) {
		writeModelError(w, http.StatusForbidden, "grant_revoked", "local event review permission is no longer active")
		return
	}
	if !h.checkWakeAnalysisDestination(w, grant) {
		return
	}
	if analysisContext.Err() != nil {
		return
	}
	claimed, err := h.wakes.BeginWakeAnalysis(wakeID, packet.SourceSHA256, model.Name, model.Digest, authority.WakeTriageModelPurpose)
	if err != nil {
		writeWakeAnalysisPacketError(w, err)
		return
	}
	batch, err := analyzer.AnalyzeWake(analysisContext, learning.WakeTriageInput{
		Model:        model,
		SourceID:     claimed.Event.ID,
		SourceSHA256: claimed.SourceSHA256,
		Source:       claimed.Source,
	})
	if r.Context().Err() != nil {
		_, _ = h.wakes.FailWakeAnalysis(wakeID, claimed.SourceSHA256, agentcontext.WakeAnalysisCancelled, "")
		return
	}
	if errors.Is(analysisContext.Err(), context.DeadlineExceeded) {
		_, _ = h.wakes.FailWakeAnalysis(wakeID, claimed.SourceSHA256, agentcontext.WakeAnalysisFailed, "model_timeout")
		writeModelError(w, http.StatusGatewayTimeout, "model_timeout", "local event review timed out")
		return
	}
	if _, active = h.grants.Active(request.GrantID); !active {
		_, _ = h.wakes.FailWakeAnalysis(wakeID, claimed.SourceSHA256, agentcontext.WakeAnalysisFailed, "grant_revoked")
		writeModelError(w, http.StatusForbidden, "grant_revoked", "the grant was revoked during local review and no proposal was retained")
		return
	}
	if !h.checkWakeAnalysisDestination(w, grant) {
		_, _ = h.wakes.FailWakeAnalysis(wakeID, claimed.SourceSHA256, agentcontext.WakeAnalysisFailed, "destination_changed")
		return
	}
	if err != nil {
		code, status, message := wakeAnalysisError(err, analysisContext)
		_, _ = h.wakes.FailWakeAnalysis(wakeID, claimed.SourceSHA256, agentcontext.WakeAnalysisFailed, code)
		if r.Context().Err() == nil {
			writeModelError(w, status, code, message)
		}
		return
	}
	if err := validateWakeTriageBatch(batch, model, claimed); err != nil {
		_, _ = h.wakes.FailWakeAnalysis(wakeID, claimed.SourceSHA256, agentcontext.WakeAnalysisFailed, "schema_mismatch")
		writeModelError(w, http.StatusBadGateway, "schema_mismatch", "local model output failed BHG's exact-source review checks")
		return
	}
	items := make([]agentcontext.WakeAnalysisItem, 0, len(batch.Items))
	for _, item := range batch.Items {
		items = append(items, agentcontext.WakeAnalysisItem{
			Category:  item.Category,
			Quote:     item.Quote,
			StartByte: item.StartByte,
			EndByte:   item.EndByte,
			Status:    "untrusted_proposal",
		})
	}
	completed, err := h.completeWakeAnalysisForGrant(analysisContext, request.GrantID, grant, wakeID, claimed.SourceSHA256, items, batch.Rejected)
	if errors.Is(err, errWakeAnalysisGrantRevoked) {
		_, _ = h.wakes.FailWakeAnalysis(wakeID, claimed.SourceSHA256, agentcontext.WakeAnalysisFailed, "grant_revoked")
		writeModelError(w, http.StatusForbidden, "grant_revoked", "the grant was revoked before local review could be retained")
		return
	}
	if errors.Is(err, context.Canceled) {
		_, _ = h.wakes.FailWakeAnalysis(wakeID, claimed.SourceSHA256, agentcontext.WakeAnalysisCancelled, "")
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		_, _ = h.wakes.FailWakeAnalysis(wakeID, claimed.SourceSHA256, agentcontext.WakeAnalysisFailed, "model_timeout")
		writeModelError(w, http.StatusGatewayTimeout, "model_timeout", "local event review timed out")
		return
	}
	if err != nil {
		if errors.Is(err, agentcontext.ErrWakeAnalysisSourceChanged) {
			_, _ = h.wakes.FailWakeAnalysis(wakeID, claimed.SourceSHA256, agentcontext.WakeAnalysisFailed, "source_changed")
			writeModelError(w, http.StatusConflict, "source_changed", "the event changed before the local review result could be retained; no proposal was saved")
			return
		}
		_, _ = h.wakes.FailWakeAnalysis(wakeID, claimed.SourceSHA256, agentcontext.WakeAnalysisFailed, "result_not_retained")
		writeModelError(w, http.StatusConflict, "result_not_retained", "the wake session changed before BHG could retain this local review; no proposal was saved, so refresh the wake queue before retrying")
		return
	}
	writeJSON(w, http.StatusOK, wakeAnalysisResponse{WakeRequest: completed, ReviewOnly: true})
}

func sameWakeAnalysisGrant(current, expected authority.LocalModelGrant) bool {
	return current.ID == expected.ID && current.SourceID == expected.SourceID &&
		strings.EqualFold(current.SourceSHA256, expected.SourceSHA256) &&
		current.ModelName == expected.ModelName && strings.EqualFold(current.ModelDigest, expected.ModelDigest) &&
		current.Destination == expected.Destination && current.Purpose == expected.Purpose
}

func (h *Handler) checkWakeAnalysisDestination(w http.ResponseWriter, grant authority.LocalModelGrant) bool {
	destinationURL, available := currentLocalModelDestination(h.models)
	if available && destinationURL == learning.OllamaBaseURL && destinationURL == grant.Destination {
		return true
	}
	h.cancelWakeAnalysis(grant.ID)
	_, _ = h.grants.Revoke(grant.ID)
	writeModelError(w, http.StatusConflict, "destination_changed", "the approved local event-review destination changed; the grant was revoked before inference")
	return false
}

func (h *Handler) completeWakeAnalysisForGrant(ctx context.Context, grantID string, expected authority.LocalModelGrant, wakeID, sourceSHA256 string, items []agentcontext.WakeAnalysisItem, rejected int) (agentcontext.WakeRequest, error) {
	h.wakeAnalysisGrantMu.Lock()
	defer h.wakeAnalysisGrantMu.Unlock()
	current, active := h.grants.Active(grantID)
	if !active || !sameWakeAnalysisGrant(current, expected) {
		return agentcontext.WakeRequest{}, errWakeAnalysisGrantRevoked
	}
	if err := ctx.Err(); err != nil {
		return agentcontext.WakeRequest{}, err
	}
	return h.wakes.CompleteWakeAnalysis(wakeID, sourceSHA256, items, rejected)
}

func (h *Handler) registerWakeAnalysisCancel(grantID string, cancel context.CancelFunc) {
	h.wakeAnalysisCancelMu.Lock()
	defer h.wakeAnalysisCancelMu.Unlock()
	if h.wakeAnalysisCancels == nil {
		h.wakeAnalysisCancels = make(map[string]context.CancelFunc)
	}
	h.wakeAnalysisCancels[grantID] = cancel
}

func (h *Handler) unregisterWakeAnalysisCancel(grantID string) {
	h.wakeAnalysisCancelMu.Lock()
	defer h.wakeAnalysisCancelMu.Unlock()
	delete(h.wakeAnalysisCancels, grantID)
}

func (h *Handler) cancelWakeAnalysis(grantID string) {
	h.wakeAnalysisCancelMu.Lock()
	cancel := h.wakeAnalysisCancels[grantID]
	h.wakeAnalysisCancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func writeWakeAnalysisPacketError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, agentcontext.ErrWakeNotFound):
		writeError(w, http.StatusNotFound, "wake request not found")
	case errors.Is(err, agentcontext.ErrWakeAnalysisReferenceOnly):
		writeModelError(w, http.StatusConflict, "source_reference_only", "this wake contains only a protected source reference; open and review the source separately before granting local analysis")
	case errors.Is(err, agentcontext.ErrWakeAnalysisSourceTooLarge):
		writeModelError(w, http.StatusRequestEntityTooLarge, "source_too_large", "event exceeds the 6 KiB local analysis packet limit")
	default:
		writeError(w, http.StatusConflict, "wake request is no longer eligible for local review")
	}
}

func wakeAnalysisError(err error, requestContext context.Context) (string, int, string) {
	switch {
	case errors.Is(err, learning.ErrSourceTooLarge):
		return "source_too_large", http.StatusRequestEntityTooLarge, "event exceeds the 6 KiB local analysis packet limit"
	case errors.Is(err, learning.ErrSourceDigestMismatch):
		return "source_changed", http.StatusConflict, "event bytes no longer match the consented digest"
	case errors.Is(err, learning.ErrModelNotLocal):
		return "model_unavailable", http.StatusConflict, "selected model is not an installed local model"
	case errors.Is(err, learning.ErrModelResidencyMismatch):
		return "model_unavailable", http.StatusConflict, "the installed model digest changed during this request; no review result was retained"
	case errors.Is(err, learning.ErrModelRequestTimeout), errors.Is(err, context.DeadlineExceeded), errors.Is(requestContext.Err(), context.DeadlineExceeded):
		return "model_timeout", http.StatusGatewayTimeout, "local event review timed out"
	case errors.Is(err, learning.ErrModelResponseIncomplete):
		return "incomplete_response", http.StatusBadGateway, "local model response was incomplete"
	case errors.Is(err, learning.ErrModelResponseTooLarge):
		return "response_too_large", http.StatusBadGateway, "local model response exceeded the safety limit"
	case errors.Is(err, learning.ErrModelOutputSchema):
		return "schema_mismatch", http.StatusBadGateway, "local model output did not match the review schema"
	case errors.Is(err, learning.ErrRuntimeUnavailable):
		return "runtime_unavailable", http.StatusServiceUnavailable, "local model runtime is unavailable"
	default:
		var statusError *learning.HTTPStatusError
		if errors.As(err, &statusError) {
			return "runtime_rejected_request", http.StatusBadGateway, "local model runtime rejected the structured review request"
		}
		return "request_failed", http.StatusBadGateway, "local event review could not complete"
	}
}

func validateWakeTriageBatch(batch learning.WakeTriageBatch, model learning.Model, packet agentcontext.WakeAnalysisPacket) error {
	if len(batch.Items) > 5 || batch.Rejected < 0 || batch.Rejected > 5 || batch.ModelName != model.Name ||
		!strings.EqualFold(batch.ModelDigest, model.Digest) || !strings.EqualFold(batch.SourceSHA256, packet.SourceSHA256) {
		return errors.New("local event review output does not match the selected inputs")
	}
	digest := sha256.Sum256(packet.Source)
	if !strings.EqualFold(hex.EncodeToString(digest[:]), packet.SourceSHA256) {
		return errors.New("local event review packet digest changed")
	}
	seen := make(map[string]struct{}, len(batch.Items))
	for _, item := range batch.Items {
		if !validWakeAnalysisCategory(item.Category) || item.Status != "untrusted_proposal" ||
			item.Quote == "" || len(item.Quote) > 2048 || !utf8.ValidString(item.Quote) ||
			item.StartByte < 0 || item.EndByte <= item.StartByte || item.EndByte > len(packet.Source) ||
			item.EndByte-item.StartByte != len(item.Quote) || item.Quote != string(packet.Source[item.StartByte:item.EndByte]) {
			return errors.New("local event review output failed exact quote validation")
		}
		for _, r := range item.Quote {
			if unicode.IsControl(r) && r != '\n' && r != '\t' {
				return errors.New("local event review quote contains control characters")
			}
		}
		first := bytes.Index(packet.Source, []byte(item.Quote))
		if first < 0 || bytes.Index(packet.Source[first+1:], []byte(item.Quote)) >= 0 {
			return errors.New("local event review quote is ambiguous")
		}
		if _, exists := seen[item.Quote]; exists {
			return errors.New("local event review output repeats a quote")
		}
		seen[item.Quote] = struct{}{}
	}
	return nil
}

func validWakeAnalysisCategory(category string) bool {
	switch category {
	case "request", "deadline", "payment", "question", "other":
		return true
	default:
		return false
	}
}
