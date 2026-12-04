package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
)

type eventEvidencePreviewResponse struct {
	EventID             string `json:"event_id"`
	EventKind           string `json:"event_kind"`
	EventSource         string `json:"event_source"`
	EventSubject        string `json:"event_subject"`
	EventPayloadSHA256  string `json:"event_payload_sha256"`
	BodySHA256          string `json:"body_sha256"`
	BodySizeBytes       int    `json:"body_size_bytes"`
	Body                string `json:"body"`
	Destination         string `json:"destination"`
	Scope               string `json:"scope"`
	Trust               string `json:"trust"`
	SessionOnly         bool   `json:"session_only"`
	ModelPromptPrepared bool   `json:"model_prompt_prepared"`
}

type eventEvidenceImportRequest struct {
	EventPayloadSHA256 string `json:"event_payload_sha256"`
	BodySHA256         string `json:"body_sha256"`
}

type eventEvidenceImportResponse struct {
	Source  evidence.Source `json:"source"`
	Created bool            `json:"created"`
}

func (h *Handler) previewEventAsEvidence(w http.ResponseWriter, r *http.Request) {
	event, ok := h.eventForEvidence(w, r.PathValue("eventID"))
	if !ok {
		return
	}
	if event.ReferenceOnly || event.Kind == "source.snapshot_comparison.changed" {
		writeModelError(w, http.StatusConflict, "event_has_no_source_text", "this event carries a protected source reference only; open the source in its connector instead")
		return
	}
	bodyDigest := sha256.Sum256([]byte(event.Body))
	writeJSON(w, http.StatusOK, eventEvidencePreviewResponse{
		EventID: event.ID, EventKind: event.Kind, EventSource: event.Source, EventSubject: event.Subject,
		EventPayloadSHA256: event.PayloadHash, BodySHA256: hex.EncodeToString(bodyDigest[:]),
		BodySizeBytes: len([]byte(event.Body)), Body: event.Body, Destination: "session-only Evidence",
		Scope: "unclassified; no project or agreement ID", Trust: "untrusted event text",
		SessionOnly: true, ModelPromptPrepared: false,
	})
}

func (h *Handler) importEventAsEvidence(w http.ResponseWriter, r *http.Request) {
	var request eventEvidenceImportRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	event, ok := h.eventForEvidence(w, r.PathValue("eventID"))
	if !ok {
		return
	}
	if event.ReferenceOnly || event.Kind == "source.snapshot_comparison.changed" {
		writeModelError(w, http.StatusConflict, "event_has_no_source_text", "this event carries a protected source reference only; open the source in its connector instead")
		return
	}
	body := []byte(event.Body)
	bodyDigest := sha256.Sum256(body)
	if !strings.EqualFold(strings.TrimSpace(request.EventPayloadSHA256), event.PayloadHash) ||
		!strings.EqualFold(strings.TrimSpace(request.BodySHA256), hex.EncodeToString(bodyDigest[:])) {
		writeModelError(w, http.StatusConflict, "event_changed", "the event no longer matches the exact preview; reopen it before importing")
		return
	}
	if h.evidence == nil {
		writeError(w, http.StatusServiceUnavailable, "session Evidence is unavailable")
		return
	}
	source, created, err := h.evidence.ImportFromEventBodyWithExpectedSourceSHA256(evidence.EventBodyImportInput{
		Data: body, EventID: event.ID, EventPayloadSHA256: event.PayloadHash, ExpectedSourceSHA256: request.BodySHA256,
	})
	if err != nil {
		if errors.Is(err, evidence.ErrSourceDigestMismatch) {
			writeModelError(w, http.StatusConflict, "event_changed", "the event source bytes no longer match the exact preview; reopen it before importing")
			return
		}
		if errors.Is(err, evidence.ErrSourceOriginConflict) {
			writeError(w, http.StatusConflict, "this event is already linked to different evidence bytes; no source was replaced")
			return
		}
		writeStoreError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, eventEvidenceImportResponse{Source: source, Created: created})
}

func (h *Handler) eventForEvidence(w http.ResponseWriter, eventID string) (agentcontext.Event, bool) {
	if h.wakes == nil {
		writeError(w, http.StatusServiceUnavailable, "session event queue is unavailable")
		return agentcontext.Event{}, false
	}
	event, err := h.wakes.EventByID(eventID)
	if errors.Is(err, agentcontext.ErrEventNotFound) {
		writeError(w, http.StatusNotFound, "session event not found")
		return agentcontext.Event{}, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "session event could not be read")
		return agentcontext.Event{}, false
	}
	return event, true
}
