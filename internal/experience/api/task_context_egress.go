package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const (
	taskContextEgressPurpose = authority.TaskContextEgressPurpose
	// Preserve request outcomes without eviction: once full, new request IDs
	// fail closed so an uncertain earlier ID is never silently reusable.
	maxTaskContextEgressGrantRequestRecords = 256
)

func (h *Handler) bindTaskContextEgressGrant(grantID, sessionGrantID string) {
	if h == nil || grantID == "" || sessionGrantID == "" {
		return
	}
	h.taskContextGrantMu.Lock()
	defer h.taskContextGrantMu.Unlock()
	if h.taskContextGrantRuns == nil {
		h.taskContextGrantRuns = make(map[string]string)
	}
	h.taskContextGrantRuns[grantID] = sessionGrantID
}

func (h *Handler) taskContextEgressGrantSessionGrant(grantID string) (string, bool) {
	if h == nil || grantID == "" {
		return "", false
	}
	h.taskContextGrantMu.Lock()
	defer h.taskContextGrantMu.Unlock()
	value, ok := h.taskContextGrantRuns[grantID]
	return value, ok
}

func (h *Handler) forgetTaskContextEgressGrant(grantID string) {
	if h == nil || grantID == "" {
		return
	}
	h.taskContextGrantMu.Lock()
	defer h.taskContextGrantMu.Unlock()
	delete(h.taskContextGrantRuns, grantID)
}

func (h *Handler) invalidateTaskContextEgressGrant(grantID string) authority.LocalModelGrant {
	if h == nil || h.grants == nil || grantID == "" {
		return authority.LocalModelGrant{}
	}
	grant, err := h.grants.Revoke(grantID)
	if err != nil {
		grant, _ = h.grants.Active(grantID)
		return grant
	}
	h.forgetTaskContextEgressGrant(grantID)
	return grant
}

// invalidateTaskContextEgressGrants revokes grants tied to a session generation
// that is being paused, revoked, completed, or replaced. When the session grant
// remains active, the runtime method also cancels its exact in-flight call.
func (h *Handler) invalidateTaskContextEgressGrants(runtime *agents.Runtime, sessionID, retainGeneration string, revokeThroughRuntime bool) error {
	if h == nil || h.grants == nil || sessionID == "" {
		return nil
	}
	var current agents.Session
	var currentOK bool
	if runtime != nil {
		current, _ = runtime.Get(sessionID)
		currentOK = current.ID != ""
	}
	for _, grant := range h.grants.Overview() {
		if grant.SourceID != taskContextGrantSourceID(sessionID) || grant.Purpose != taskContextEgressPurpose {
			continue
		}
		generation, mapped := h.taskContextEgressGrantSessionGrant(grant.ID)
		if retainGeneration != "" && mapped && generation == retainGeneration {
			continue
		}
		if grant.Status == "revoked" || grant.Status == "expired" {
			h.forgetTaskContextEgressGrant(grant.ID)
			continue
		}
		if revokeThroughRuntime && currentOK && current.Grant.ID != "" && current.Grant.State == agents.GrantActive && mapped && generation == current.Grant.ID {
			if _, err := runtime.RevokeTaskContextInference(sessionID, current.Grant.ID, grant.ID, h.grants); err != nil {
				return err
			}
		} else if _, err := h.grants.Revoke(grant.ID); err != nil {
			return err
		}
		h.forgetTaskContextEgressGrant(grant.ID)
	}
	return nil
}

type taskContextEgressRequest struct {
	TaskID         string                            `json:"task_id"`
	SessionGrantID string                            `json:"session_grant_id"`
	EffectiveDate  string                            `json:"effective_date"`
	SourceIDs      []string                          `json:"source_ids"`
	Assertions     []contextPacketAssertionSelection `json:"assertions"`
	ModelName      string                            `json:"model_name"`
	ModelDigest    string                            `json:"model_digest"`
}

type taskContextEgressGrantRequest struct {
	taskContextEgressRequest
	GrantRequestID         string `json:"grant_request_id"`
	PacketSHA256           string `json:"packet_sha256"`
	DestinationURL         string `json:"destination_url"`
	RuntimeSessionRevision uint64 `json:"runtime_session_revision"`
	RuntimeScopeSHA256     string `json:"runtime_scope_sha256"`
	ConfirmExactPreview    bool   `json:"confirm_exact_preview"`
}

type taskContextEgressGrantRequestBinding struct {
	TaskID                 string
	SessionGrantID         string
	Action                 string
	SourceID               string
	SelectionSHA256        string
	PacketSHA256           string
	RuntimeSessionRevision uint64
	RuntimeScopeSHA256     string
	ModelName              string
	ModelDigest            string
	DestinationURL         string
	Purpose                string
}

type taskContextEgressGrantRequestRecord struct {
	Binding  taskContextEgressGrantRequestBinding
	GrantID  string
	Response taskContextEgressGrantResponse
}

type taskContextEgressInferenceRequest struct {
	taskContextEgressGrantRequest
	GrantID          string `json:"grant_id"`
	ConfirmInference bool   `json:"confirm_inference"`
}

type taskContextEgressPreview struct {
	TaskID                   string                      `json:"task_id"`
	SessionGrantID           string                      `json:"session_grant_id"`
	RuntimeSessionRevision   uint64                      `json:"runtime_session_revision"`
	RuntimeScopeSHA256       string                      `json:"runtime_scope_sha256"`
	TaskState                string                      `json:"task_state"`
	TaskSessionVerified      bool                        `json:"task_session_verified"`
	Packet                   agentcontext.ContextPacket  `json:"packet"`
	ModelName                string                      `json:"model_name"`
	ModelDigest              string                      `json:"model_digest"`
	Destination              string                      `json:"destination"`
	DestinationURL           string                      `json:"destination_url"`
	Purpose                  string                      `json:"purpose"`
	ModelQualificationStatus string                      `json:"model_qualification_status"`
	ContextSent              bool                        `json:"context_sent"`
	InferenceStarted         bool                        `json:"inference_started"`
	Executable               bool                        `json:"executable"`
	ReviewOnly               bool                        `json:"review_only"`
	Disclosure               taskContextEgressDisclosure `json:"disclosure"`
}

type taskContextEgressDisclosure struct {
	TaskSessionBinding    string   `json:"task_session_binding"`
	ContextFields         []string `json:"context_fields"`
	ExcludedFields        []string `json:"excluded_fields"`
	DestinationRetention  string   `json:"destination_retention"`
	BHGRetention          string   `json:"bhg_retention"`
	NetworkRequestMade    bool     `json:"network_request_made"`
	ExactPacketVisible    bool     `json:"exact_packet_visible"`
	ProviderWritesEnabled bool     `json:"provider_writes_enabled"`
}

type taskContextEgressGrantResponse struct {
	GrantRequestID           string                    `json:"grant_request_id"`
	TaskID                   string                    `json:"task_id"`
	SessionGrantID           string                    `json:"session_grant_id"`
	RuntimeSessionRevision   uint64                    `json:"runtime_session_revision"`
	RuntimeScopeSHA256       string                    `json:"runtime_scope_sha256"`
	Grant                    authority.LocalModelGrant `json:"grant"`
	PacketSHA256             string                    `json:"packet_sha256"`
	Destination              string                    `json:"destination"`
	DestinationURL           string                    `json:"destination_url"`
	Purpose                  string                    `json:"purpose"`
	ModelQualificationStatus string                    `json:"model_qualification_status"`
	ConsentRecorded          bool                      `json:"consent_recorded"`
	ContextSent              bool                      `json:"context_sent"`
	InferenceStarted         bool                      `json:"inference_started"`
	Executable               bool                      `json:"executable"`
	GrantRequestReplayed     bool                      `json:"grant_request_replayed,omitempty"`
	Notice                   string                    `json:"notice"`
}

type taskContextEgressInferenceResponse struct {
	TaskID                   string                        `json:"task_id"`
	Session                  taskContextRuntimeReceipt     `json:"session"`
	Receipt                  agents.TaskContextStepReceipt `json:"receipt"`
	TaskState                string                        `json:"task_state"`
	GrantID                  string                        `json:"grant_id"`
	GrantStatus              string                        `json:"grant_status"`
	PacketSHA256             string                        `json:"packet_sha256"`
	PacketBytes              int                           `json:"packet_bytes"`
	ModelName                string                        `json:"model_name"`
	ModelDigest              string                        `json:"model_digest"`
	DestinationURL           string                        `json:"destination_url"`
	Purpose                  string                        `json:"purpose"`
	ModelQualificationStatus string                        `json:"model_qualification_status"`
	InferenceStarted         bool                          `json:"inference_started"`
	ContextSent              bool                          `json:"context_sent"`
	ReviewOnly               bool                          `json:"review_only"`
	Executable               bool                          `json:"executable"`
	Accepted                 bool                          `json:"accepted"`
	Persisted                bool                          `json:"persisted"`
	ReceiptPersisted         bool                          `json:"receipt_persisted"`
	ProviderWritesEnabled    bool                          `json:"provider_writes_enabled"`
	Batch                    learning.ProposalBatch        `json:"batch"`
	Notice                   string                        `json:"notice"`
}

type taskContextRuntimeReceipt struct {
	ID                  string `json:"id"`
	State               string `json:"state"`
	GrantID             string `json:"grant_id"`
	GrantState          string `json:"grant_state"`
	Step                int    `json:"step"`
	InFlightStep        int    `json:"in_flight_step"`
	PersistenceRevision uint64 `json:"persistence_revision"`
}

type taskContextEgressInferenceFailure struct {
	Error            string `json:"error"`
	Code             string `json:"code"`
	GrantID          string `json:"grant_id,omitempty"`
	GrantStatus      string `json:"grant_status,omitempty"`
	GrantConsumed    bool   `json:"grant_consumed"`
	InferenceStarted bool   `json:"inference_started"`
	ContextDelivery  string `json:"context_delivery"`
	ResultRetained   bool   `json:"result_retained"`
}

// registerTaskContextEgressRoutes adds an owner-authenticated, review-only
// context preview, revocable session consent, and one-shot local inference.
// Inference results are returned for the current UI session only.
func (h *Handler) registerTaskContextEgressRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/context/tasks/egress/preview", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.requireSensitiveAuthorizationFor(h.previewTaskContextEgress)(w, r)
	})
	mux.HandleFunc("POST /api/v1/context/tasks/egress/grants", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.requireSensitiveAuthorizationFor(h.grantTaskContextEgress)(w, r)
	})
	mux.HandleFunc("POST /api/v1/context/tasks/egress/grant-requests/{requestID}/readback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.requireSensitiveAuthorizationFor(h.readTaskContextEgressGrantRequest)(w, r)
	})
	mux.HandleFunc("POST /api/v1/context/tasks/egress/inference", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.requireSensitiveAuthorizationFor(h.runTaskContextEgressInference)(w, r)
	})
	mux.HandleFunc("DELETE /api/v1/context/tasks/egress/grants/{grantID}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.requireSensitiveAuthorizationFor(h.revokeTaskContextEgress)(w, r)
	})
}

func (h *Handler) runTaskContextEgressInference(w http.ResponseWriter, r *http.Request) {
	var request taskContextEgressInferenceRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	request.TaskID = strings.TrimSpace(request.TaskID)
	request.SessionGrantID = strings.TrimSpace(request.SessionGrantID)
	request.ModelName = strings.TrimSpace(request.ModelName)
	request.ModelDigest = strings.TrimSpace(request.ModelDigest)
	request.PacketSHA256 = strings.TrimSpace(request.PacketSHA256)
	request.DestinationURL = strings.TrimSpace(request.DestinationURL)
	request.GrantID = strings.TrimSpace(request.GrantID)
	if !request.ConfirmExactPreview || !request.ConfirmInference || request.SessionGrantID == "" || request.GrantID == "" || len(request.GrantID) > 80 {
		writeTaskContextEgressInferenceFailure(w, http.StatusBadRequest, "exact_confirmation_required", "confirm the exact current packet and explicitly start one local inference", authority.LocalModelGrant{}, false, "not_started")
		return
	}
	if h.grants == nil {
		writeTaskContextEgressInferenceFailure(w, http.StatusServiceUnavailable, "local_inference_unavailable", "the exact session permission or local model runtime is unavailable; no context was sent", authority.LocalModelGrant{}, false, "not_started")
		return
	}

	grant, active := h.grants.Active(request.GrantID)
	if grant.ID == "" || grant.Purpose != taskContextEgressPurpose {
		writeTaskContextEgressInferenceFailure(w, http.StatusNotFound, "grant_not_found", "task-context consent was not found in this session", grant, false, "not_started")
		return
	}
	if !active {
		writeTaskContextInferenceGrantInactive(w, grant)
		return
	}
	boundSessionGrant, bound := h.taskContextEgressGrantSessionGrant(grant.ID)
	if !bound || boundSessionGrant != request.SessionGrantID {
		revoked := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "session_grant_changed", "this consent belongs to a prior task-session grant; prepare a fresh preview and consent", revoked, false, "not_started")
		return
	}
	if !validTaskContextID(request.TaskID) || !validTaskContextDigest(request.PacketSHA256) || !validTaskContextDigest(request.ModelDigest) ||
		grant.SourceID != taskContextGrantSourceID(request.TaskID) || !strings.EqualFold(grant.SourceSHA256, request.PacketSHA256) ||
		grant.ModelName != request.ModelName || !strings.EqualFold(grant.ModelDigest, request.ModelDigest) ||
		grant.Destination != request.DestinationURL || request.DestinationURL != learning.OllamaBaseURL {
		revoked := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "preview_changed", "the submitted packet, model, task, or destination differs from the owner-reviewed one-use consent; review the current exact packet again", revoked, false, "not_started")
		return
	}
	if h.models == nil {
		writeTaskContextEgressInferenceFailure(w, http.StatusServiceUnavailable, "local_inference_unavailable", "the local model runtime is unavailable; no context was sent", grant, false, "not_started")
		return
	}

	preview, status, err := h.buildTaskContextEgressPreview(r.Context(), request.taskContextEgressRequest)
	if err != nil {
		if status == 0 {
			status = http.StatusInternalServerError
			err = errors.New("the exact local context could not be revalidated; no inference was started")
		}
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, status, "preview_revalidation_failed", err.Error(), invalidated, false, "not_started")
		return
	}
	packet := []byte(preview.Packet.PayloadJSON)
	packetDigest := digestTaskContextPacket(packet)
	if len(packet) != preview.Packet.PayloadBytes || !strings.EqualFold(packetDigest, preview.Packet.PayloadSHA256) ||
		!strings.EqualFold(preview.Packet.PayloadSHA256, request.PacketSHA256) || preview.DestinationURL != request.DestinationURL ||
		preview.ModelName != request.ModelName || !strings.EqualFold(preview.ModelDigest, request.ModelDigest) {
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "preview_changed", "the current task packet, model identity, or local destination differs from the exact reviewed preview; no inference was started", invalidated, false, "not_started")
		return
	}
	if len(packet) == 0 || len(packet) > learning.MaxLocalAnalysisBytes {
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusRequestEntityTooLarge, "packet_too_large", "the exact task packet exceeds the 6 KiB local inference limit; no context was sent", invalidated, false, "not_started")
		return
	}

	if destination, ok := currentLocalModelDestination(h.models); !ok || destination != learning.OllamaBaseURL || destination != grant.Destination {
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "destination_changed", "the fixed local Ollama destination changed after consent; no inference was started", invalidated, false, "not_started")
		return
	}
	catalog, err := h.models.Scan(r.Context())
	if err != nil || !catalog.Available || catalog.Runtime != "ollama-local" {
		writeTaskContextEgressInferenceFailure(w, http.StatusServiceUnavailable, "runtime_unavailable", "the fixed loopback Ollama model catalog is unavailable; no inference was started", grant, false, "not_started")
		return
	}
	destination, destinationOK := currentLocalModelDestination(h.models)
	if !destinationOK || destination != learning.OllamaBaseURL || destination != grant.Destination || destination != preview.DestinationURL {
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "destination_changed", "the fixed local Ollama destination changed during model verification; no inference was started", invalidated, false, "not_started")
		return
	}
	model, modelOK := findModel(catalog, preview.ModelName, preview.ModelDigest)
	if !modelOK || !isTaskContextLocalModel(model) {
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "model_changed", "the selected model is unavailable with the exact consented name and digest; no inference was started", invalidated, false, "not_started")
		return
	}
	runtime, _, latestSessionStatus, err := h.loadActiveTaskContextSession(r.Context(), preview.TaskID, request.SessionGrantID)
	if err != nil {
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, latestSessionStatus, "task_changed", err.Error(), invalidated, false, "not_started")
		return
	}
	latestPacket, latestPacketStatus, err := h.compileCurrentTaskContext(r.Context(), request.taskContextEgressRequest)
	if err != nil {
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, latestPacketStatus, "packet_changed", err.Error(), invalidated, false, "not_started")
		return
	}
	if !strings.EqualFold(latestPacket.PayloadSHA256, preview.Packet.PayloadSHA256) || latestPacket.PayloadJSON != preview.Packet.PayloadJSON {
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "packet_changed", "selected source or assertion versions changed during local model verification; review the current packet again", invalidated, false, "not_started")
		return
	}
	preview.Packet = latestPacket
	packet = []byte(latestPacket.PayloadJSON)
	if len(packet) != latestPacket.PayloadBytes || !strings.EqualFold(digestTaskContextPacket(packet), latestPacket.PayloadSHA256) {
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "packet_invalid", "the final exact task packet digest could not be verified; no inference was started", invalidated, false, "not_started")
		return
	}
	if destination, ok := currentLocalModelDestination(h.models); !ok || destination != learning.OllamaBaseURL || destination != grant.Destination {
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "destination_changed", "the fixed local Ollama destination changed during final task verification; no inference was started", invalidated, false, "not_started")
		return
	}
	if !sameTaskContextEgressGrant(grant, request.GrantID, preview) {
		invalidated := h.invalidateTaskContextEgressGrant(grant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "grant_mismatch", "the one-use consent does not match this exact task, packet, model, purpose, or destination; no inference was started", invalidated, false, "not_started")
		return
	}
	currentGrant, active := h.grants.Active(request.GrantID)
	if !active {
		writeTaskContextInferenceGrantInactive(w, currentGrant)
		return
	}
	if !sameTaskContextEgressGrant(currentGrant, request.GrantID, preview) {
		invalidated := h.invalidateTaskContextEgressGrant(currentGrant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "grant_mismatch", "the one-use consent changed during exact task verification; no inference was started", invalidated, false, "not_started")
		return
	}
	if r.Context().Err() != nil {
		writeTaskContextEgressInferenceFailure(w, http.StatusRequestTimeout, "request_cancelled", "the local inference request was cancelled before the runtime could consume the one-use consent", currentGrant, false, "not_started")
		return
	}
	provider, ok := h.models.(agents.TaskContextModelProvider)
	if !ok || provider == nil || provider.Destination() != learning.OllamaBaseURL {
		invalidated := h.invalidateTaskContextEgressGrant(currentGrant.ID)
		writeTaskContextEgressInferenceFailure(w, http.StatusServiceUnavailable, "local_inference_unavailable", "the runtime does not expose the fixed local proposal interface; the one-use consent was invalidated and no context was sent", invalidated, false, "not_started")
		return
	}
	resolvePacket := func(ctx context.Context, sessionID string) (agentcontext.ContextPacket, error) {
		if sessionID != request.TaskID {
			return agentcontext.ContextPacket{}, agents.ErrInferenceChanged
		}
		currentPacket, packetStatus, packetErr := h.compileCurrentTaskContext(ctx, request.taskContextEgressRequest)
		if packetErr != nil {
			if packetStatus == http.StatusRequestEntityTooLarge {
				return agentcontext.ContextPacket{}, learning.ErrSourceTooLarge
			}
			return agentcontext.ContextPacket{}, packetErr
		}
		return currentPacket, nil
	}
	proposal, err := runtime.ProposeTaskContextStep(
		r.Context(), request.TaskID, request.SessionGrantID, request.GrantID,
		preview.Packet.PayloadSHA256, model, h.grants, provider, resolvePacket,
	)
	if err != nil {
		latest, _ := h.grants.Active(request.GrantID)
		if latest.Status == "granted" && latest.ConsumedAt == nil {
			latest = h.invalidateTaskContextEgressGrant(latest.ID)
		}
		if errors.Is(err, agents.ErrInferenceChanged) && !catalogModelStillMatches(r.Context(), h.models, model) {
			inferenceStarted := latest.Status == "consumed" || latest.ConsumedAt != nil
			delivery := "not_started"
			if inferenceStarted {
				delivery = "attempted_unknown"
			}
			writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "model_changed", "the selected model identity changed during inference; BHG discarded the untrusted result", latest, inferenceStarted, delivery)
			return
		}
		writeTaskContextRuntimeInferenceFailure(w, err, latest)
		return
	}
	latest, _ := h.grants.Active(request.GrantID)
	if latest.Status != "consumed" || latest.RevokedAt != nil || !sameTaskContextEgressGrant(latest, request.GrantID, preview) {
		writeTaskContextEgressInferenceFailure(w, http.StatusForbidden, "grant_revoked", "the task-context consent was revoked during inference; BHG discarded the untrusted result", latest, true, "response_received")
		return
	}
	currentSession, err := runtime.Get(request.TaskID)
	if err != nil || currentSession.Grant.ID != request.SessionGrantID || currentSession.Grant.State != agents.GrantActive ||
		currentSession.InFlightStep != 0 || len(currentSession.TaskContextReceipts) == 0 || currentSession.TaskContextReceipts[len(currentSession.TaskContextReceipts)-1] != proposal.Receipt {
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "session_changed", "the task session changed after inference; BHG withheld the untrusted result", latest, true, "response_received")
		return
	}
	writeJSON(w, http.StatusOK, taskContextEgressInferenceResponse{
		TaskID: preview.TaskID,
		Session: taskContextRuntimeReceipt{
			ID: currentSession.ID, State: currentSession.State, GrantID: currentSession.Grant.ID,
			GrantState: currentSession.Grant.State, Step: currentSession.Step,
			InFlightStep: currentSession.InFlightStep, PersistenceRevision: currentSession.PersistenceRevision,
		},
		Receipt: proposal.Receipt, TaskState: currentSession.State, GrantID: latest.ID, GrantStatus: latest.Status,
		PacketSHA256: preview.Packet.PayloadSHA256, PacketBytes: len(packet),
		ModelName: model.Name, ModelDigest: model.Digest, DestinationURL: preview.DestinationURL,
		Purpose: taskContextEgressPurpose, ModelQualificationStatus: "not_qualified",
		InferenceStarted: true, ContextSent: true, ReviewOnly: true, Executable: false,
		Accepted: false, Persisted: false, ReceiptPersisted: true, ProviderWritesEnabled: false, Batch: proposal.Batch,
		Notice: "One exact packet was sent to the consented local runtime. The untrusted proposal is returned only for owner review; BHG persisted only this redacted digest receipt, not the proposal, and did not accept, execute, or send provider writes.",
	})
}

func writeTaskContextRuntimeInferenceFailure(w http.ResponseWriter, err error, grant authority.LocalModelGrant) {
	status, code, message := http.StatusConflict, "task_changed", "the exact task scope, source packet, or active runtime session changed; BHG discarded the result"
	switch {
	case errors.Is(err, agents.ErrInferenceGrantDenied):
		status, code, message = http.StatusForbidden, "grant_revoked", "the one-use task-context grant is missing, consumed, revoked, expired, or no longer matches this session"
	case errors.Is(err, agents.ErrInferenceResultExpired):
		status, code, message = http.StatusGone, "result_expired", "the local model response arrived after the five-minute one-use consent expired; BHG withheld the proposal and retained only its redacted audit receipt"
	case errors.Is(err, agents.ErrInferenceRevoked), errors.Is(err, context.Canceled):
		status, code, message = http.StatusConflict, "task_revoked", "the task or its consent was paused, revoked, or cancelled; BHG discarded the result"
	case errors.Is(err, agents.ErrInferenceScopeDenied):
		status, code, message = http.StatusForbidden, "scope_denied", "the exact task session does not grant the source-content and read-only tool scope required for this action"
	case errors.Is(err, agents.ErrInferenceOutputInvalid):
		status, code, message = http.StatusBadGateway, "invalid_proposal_response", "the local model result did not match the exact packet or proposal bounds; BHG discarded it"
	case errors.Is(err, learning.ErrSourceTooLarge):
		status, code, message = http.StatusRequestEntityTooLarge, "packet_too_large", "the exact task packet exceeds the local inference limit; no proposal was retained"
	case errors.Is(err, learning.ErrModelRequestTimeout), errors.Is(err, context.DeadlineExceeded):
		status, code, message = http.StatusGatewayTimeout, "model_timeout", "local inference timed out; the one-use consent was consumed and delivery is unknown, so BHG retained no proposal"
	case errors.Is(err, learning.ErrRuntimeUnavailable):
		status, code, message = http.StatusServiceUnavailable, "runtime_unavailable", "the fixed local inference runtime is unavailable; BHG retained no proposal"
	case errors.Is(err, agents.ErrInferenceChanged):
		status, code, message = http.StatusConflict, "packet_changed", "the exact task packet, model, destination, or scope changed during inference; BHG discarded the result"
	case errors.Is(err, agents.ErrSessionNotFound), errors.Is(err, agents.ErrSessionConflict), errors.Is(err, agents.ErrGrantRevoked):
		status, code, message = http.StatusConflict, "session_changed", "the exact active task session is no longer available; BHG discarded the result"
	case err != nil:
		status, code, message = taskContextInferenceModelError(err)
	}
	consumed := grant.Status == "consumed" || grant.ConsumedAt != nil
	delivery := "not_started"
	if consumed {
		delivery = "attempted_unknown"
	}
	if errors.Is(err, agents.ErrInferenceResultExpired) {
		delivery = "response_received"
	}
	writeTaskContextEgressInferenceFailure(w, status, code, message, grant, consumed, delivery)
}

func writeTaskContextInferenceGrantInactive(w http.ResponseWriter, grant authority.LocalModelGrant) {
	switch grant.Status {
	case "expired":
		writeTaskContextEgressInferenceFailure(w, http.StatusGone, "grant_expired", "the exact task-context consent expired; prepare a fresh preview and authorize one new run", grant, false, "not_started")
	case "consumed":
		writeTaskContextEgressInferenceFailure(w, http.StatusConflict, "grant_replayed", "this one-use task-context consent was already consumed; its prior delivery outcome remains unknown and it cannot be replayed", grant, false, "attempted_unknown")
	case "revoked":
		writeTaskContextEgressInferenceFailure(w, http.StatusForbidden, "grant_revoked", "this exact task-context consent was revoked before this run", grant, false, "not_started")
	default:
		writeTaskContextEgressInferenceFailure(w, http.StatusForbidden, "grant_inactive", "an active exact task-context consent is required", grant, false, "not_started")
	}
}

func writeTaskContextEgressInferenceFailure(w http.ResponseWriter, status int, code, message string, grant authority.LocalModelGrant, inferenceStarted bool, contextDelivery string) {
	writeJSON(w, status, taskContextEgressInferenceFailure{
		Error: message, Code: code, GrantID: grant.ID, GrantStatus: grant.Status,
		GrantConsumed: grant.ConsumedAt != nil || grant.Status == "consumed", InferenceStarted: inferenceStarted,
		ContextDelivery: contextDelivery, ResultRetained: false,
	})
}

func taskContextInferenceModelError(err error) (int, string, string) {
	switch {
	case errors.Is(err, learning.ErrSourceTooLarge):
		return http.StatusRequestEntityTooLarge, "packet_too_large", "the exact task packet exceeds the local inference limit; the one-use consent was consumed but no result was retained"
	case errors.Is(err, learning.ErrModelRequestTimeout), errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "model_timeout", "local inference timed out; the one-use consent was consumed and context delivery is unknown, so BHG retained no result"
	case errors.Is(err, context.Canceled):
		return http.StatusGatewayTimeout, "request_cancelled", "local inference was cancelled; the one-use consent was consumed and context delivery is unknown, so BHG retained no result"
	case errors.Is(err, learning.ErrRuntimeUnavailable):
		return http.StatusServiceUnavailable, "runtime_unavailable", "the local inference runtime failed; the one-use consent was consumed and BHG retained no result"
	case errors.Is(err, learning.ErrModelOutputSchema), errors.Is(err, learning.ErrModelResponseIncomplete), errors.Is(err, learning.ErrModelResponseTooLarge):
		return http.StatusBadGateway, "invalid_proposal_response", "the local model response was incomplete or outside proposal bounds; the one-use consent was consumed and BHG retained no result"
	default:
		var statusError *learning.HTTPStatusError
		if errors.As(err, &statusError) {
			return http.StatusBadGateway, "runtime_rejected_request", "the local runtime rejected the inference request; the one-use consent was consumed and BHG retained no result"
		}
		return http.StatusBadGateway, "invalid_proposal_response", "the local model did not return a valid proposal batch; the one-use consent was consumed and BHG retained no result"
	}
}

func sameTaskContextEgressGrant(grant authority.LocalModelGrant, grantID string, preview taskContextEgressPreview) bool {
	return grant.ID == grantID && grant.SourceID == taskContextGrantSourceID(preview.TaskID) &&
		strings.EqualFold(grant.SourceSHA256, preview.Packet.PayloadSHA256) && grant.ModelName == preview.ModelName &&
		strings.EqualFold(grant.ModelDigest, preview.ModelDigest) && grant.Destination == preview.DestinationURL &&
		grant.Purpose == taskContextEgressPurpose
}

func digestTaskContextPacket(packet []byte) string {
	digest := sha256.Sum256(packet)
	return hex.EncodeToString(digest[:])
}

func taskContextRuntimeScopeSHA256(session agents.Session) string {
	scopeJSON, _ := json.Marshal(struct {
		ContextScope []string `json:"context_scope"`
		ToolScope    []string `json:"tool_scope"`
	}{
		ContextScope: session.ContextScope,
		ToolScope:    session.ToolScope,
	})
	return digestTaskContextPacket(scopeJSON)
}

func catalogModelStillMatches(ctx context.Context, models learning.LocalModelProvider, expected learning.Model) bool {
	catalog, err := models.Scan(ctx)
	if err != nil || !catalog.Available || catalog.Runtime != "ollama-local" {
		return false
	}
	current, ok := findModel(catalog, expected.Name, expected.Digest)
	if !ok || current.Name != expected.Name || !strings.EqualFold(current.Digest, expected.Digest) {
		return false
	}
	destination, ok := currentLocalModelDestination(models)
	return ok && destination == learning.OllamaBaseURL
}

func (h *Handler) previewTaskContextEgress(w http.ResponseWriter, r *http.Request) {
	var request taskContextEgressRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	preview, status, err := h.buildTaskContextEgressPreview(r.Context(), request)
	if err != nil {
		if status != 0 {
			writeError(w, status, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "the exact local context preview could not be prepared")
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *Handler) grantTaskContextEgress(w http.ResponseWriter, r *http.Request) {
	var request taskContextEgressGrantRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	request.GrantRequestID = strings.ToLower(strings.TrimSpace(request.GrantRequestID))
	request.TaskID = strings.TrimSpace(request.TaskID)
	request.SessionGrantID = strings.TrimSpace(request.SessionGrantID)
	request.ModelName = strings.TrimSpace(request.ModelName)
	request.ModelDigest = strings.TrimSpace(request.ModelDigest)
	request.PacketSHA256 = strings.TrimSpace(request.PacketSHA256)
	request.DestinationURL = strings.TrimSpace(request.DestinationURL)
	request.RuntimeScopeSHA256 = strings.TrimSpace(request.RuntimeScopeSHA256)
	if !request.ConfirmExactPreview || !validTaskContextDigest(request.GrantRequestID) || !validTaskContextDigest(request.PacketSHA256) ||
		!validTaskContextDigest(request.RuntimeScopeSHA256) || request.RuntimeSessionRevision == 0 || request.DestinationURL == "" {
		writeError(w, http.StatusBadRequest, "a valid exact request ID, packet digest, runtime revision, runtime scope digest, and disclosed destination are required before recording consent")
		return
	}
	if h.grants == nil {
		writeError(w, http.StatusServiceUnavailable, "session-local consent storage is unavailable; no context was sent")
		return
	}
	binding, err := taskContextEgressGrantBindingForRequest(request)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the exact task-context grant binding could not be verified")
		return
	}
	h.taskContextGrantRequestMu.Lock()
	requestExists, requestStatus, requestError := h.taskContextEgressGrantCreationReplayLocked(request.GrantRequestID, binding)
	h.taskContextGrantRequestMu.Unlock()
	if requestExists {
		writeError(w, requestStatus, requestError)
		return
	}
	preview, status, err := h.buildTaskContextEgressPreview(r.Context(), request.taskContextEgressRequest)
	if err != nil {
		if status != 0 {
			writeError(w, status, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "the exact local context preview could not be revalidated")
		return
	}
	if !strings.EqualFold(preview.Packet.PayloadSHA256, request.PacketSHA256) || preview.DestinationURL != request.DestinationURL ||
		preview.RuntimeSessionRevision != request.RuntimeSessionRevision || !strings.EqualFold(preview.RuntimeScopeSHA256, request.RuntimeScopeSHA256) {
		writeError(w, http.StatusConflict, "the task context, runtime revision or scope, model identity, or local destination changed after preview; review the current exact packet again")
		return
	}
	if preview.Packet.PayloadBytes > learning.MaxLocalAnalysisBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "the exact task packet exceeds the 6 KiB local inference limit; no one-use consent was recorded")
		return
	}
	if currentDestination, ok := currentLocalModelDestination(h.models); !ok || currentDestination != preview.DestinationURL || currentDestination != learning.OllamaBaseURL {
		writeError(w, http.StatusConflict, "the local model destination changed before consent could be recorded; prepare a new exact preview")
		return
	}
	h.taskContextGrantRequestMu.Lock()
	if h.taskContextGrantRequests == nil {
		h.taskContextGrantRequests = make(map[string]taskContextEgressGrantRequestRecord)
	}
	requestExists, requestStatus, requestError = h.taskContextEgressGrantCreationReplayLocked(request.GrantRequestID, binding)
	if requestExists {
		h.taskContextGrantRequestMu.Unlock()
		writeError(w, requestStatus, requestError)
		return
	}
	if len(h.taskContextGrantRequests) >= maxTaskContextEgressGrantRequestRecords {
		h.taskContextGrantRequestMu.Unlock()
		writeError(w, http.StatusTooManyRequests, "the session consent recovery ledger is full; no new consent was created")
		return
	}
	h.taskContextGrantRequests[request.GrantRequestID] = taskContextEgressGrantRequestRecord{Binding: binding}
	grant, err := h.grants.GrantForPurposeAtDestination(
		taskContextGrantSourceID(preview.TaskID), preview.Packet.PayloadSHA256, preview.ModelName,
		preview.ModelDigest, taskContextEgressPurpose, preview.DestinationURL,
	)
	if err != nil {
		h.taskContextGrantRequestMu.Unlock()
		writeError(w, http.StatusServiceUnavailable, "the exact consent outcome is unresolved; use readback for this request ID and do not create a replacement")
		return
	}
	consentResponse := taskContextEgressConsentResponse(request.GrantRequestID, preview, grant, false)
	h.taskContextGrantRequests[request.GrantRequestID] = taskContextEgressGrantRequestRecord{
		Binding: binding, GrantID: grant.ID, Response: consentResponse,
	}
	h.taskContextGrantRequestMu.Unlock()
	h.bindTaskContextEgressGrant(grant.ID, preview.SessionGrantID)
	_, currentSession, status, err := h.loadActiveTaskContextSession(r.Context(), preview.TaskID, preview.SessionGrantID)
	if err != nil || currentSession.PersistenceRevision != preview.RuntimeSessionRevision || taskContextRuntimeScopeSHA256(currentSession) != preview.RuntimeScopeSHA256 {
		_, _ = h.grants.Revoke(grant.ID)
		h.forgetTaskContextEgressGrant(grant.ID)
		if status == 0 {
			status = http.StatusConflict
		}
		writeError(w, status, "the exact task session revision or runtime scope changed while consent was being recorded; prepare a fresh preview")
		return
	}
	writeJSON(w, http.StatusCreated, consentResponse)
}

// readTaskContextEgressGrantRequest returns an existing session grant receipt
// for the exact original request binding. It never creates or replaces grants.
func (h *Handler) readTaskContextEgressGrantRequest(w http.ResponseWriter, r *http.Request) {
	var request taskContextEgressGrantRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	pathRequestID := strings.ToLower(strings.TrimSpace(r.PathValue("requestID")))
	request.GrantRequestID = strings.ToLower(strings.TrimSpace(request.GrantRequestID))
	request.TaskID = strings.TrimSpace(request.TaskID)
	request.SessionGrantID = strings.TrimSpace(request.SessionGrantID)
	request.ModelName = strings.TrimSpace(request.ModelName)
	request.ModelDigest = strings.TrimSpace(request.ModelDigest)
	request.PacketSHA256 = strings.TrimSpace(request.PacketSHA256)
	request.DestinationURL = strings.TrimSpace(request.DestinationURL)
	request.RuntimeScopeSHA256 = strings.TrimSpace(request.RuntimeScopeSHA256)
	if !validTaskContextDigest(pathRequestID) || request.GrantRequestID != pathRequestID || !request.ConfirmExactPreview ||
		!validTaskContextDigest(request.PacketSHA256) || request.RuntimeSessionRevision == 0 ||
		!validTaskContextDigest(request.RuntimeScopeSHA256) || request.DestinationURL == "" {
		writeError(w, http.StatusBadRequest, "readback requires the exact original request ID, task/session binding, revision, scope, packet, model, purpose, and destination")
		return
	}
	if h.grants == nil {
		writeError(w, http.StatusServiceUnavailable, "session-local consent storage is unavailable; no replacement grant was created")
		return
	}
	binding, err := taskContextEgressGrantBindingForRequest(request)
	if err != nil {
		writeError(w, http.StatusBadRequest, "the exact original task-context grant binding could not be verified")
		return
	}
	h.taskContextGrantRequestMu.Lock()
	response, status, message, exists := h.taskContextEgressGrantReplayLocked(pathRequestID, binding)
	h.taskContextGrantRequestMu.Unlock()
	if !exists {
		writeError(w, http.StatusNotFound, "no stored outcome exists for this exact request ID; readback created no grant")
		return
	}
	if message != "" {
		writeError(w, status, message)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func taskContextEgressGrantBindingForRequest(request taskContextEgressGrantRequest) (taskContextEgressGrantRequestBinding, error) {
	if !validTaskContextID(request.TaskID) || strings.TrimSpace(request.SessionGrantID) == "" || request.RuntimeSessionRevision == 0 ||
		!validTaskContextDigest(request.RuntimeScopeSHA256) || !validTaskContextDigest(request.PacketSHA256) ||
		!validTaskContextDigest(request.ModelDigest) || strings.TrimSpace(request.DestinationURL) == "" {
		return taskContextEgressGrantRequestBinding{}, errors.New("exact task, runtime revision/scope, packet, model, and destination are required")
	}
	selectionBytes, err := json.Marshal(struct {
		EffectiveDate string                            `json:"effective_date"`
		SourceIDs     []string                          `json:"source_ids"`
		Assertions    []contextPacketAssertionSelection `json:"assertions"`
	}{
		EffectiveDate: request.EffectiveDate,
		SourceIDs:     request.SourceIDs,
		Assertions:    request.Assertions,
	})
	if err != nil {
		return taskContextEgressGrantRequestBinding{}, err
	}
	selectionDigest := sha256.Sum256(selectionBytes)
	return taskContextEgressGrantRequestBinding{
		TaskID: request.TaskID, SessionGrantID: request.SessionGrantID,
		Action: "grant_task_context_egress", SourceID: taskContextGrantSourceID(request.TaskID),
		SelectionSHA256: hex.EncodeToString(selectionDigest[:]), PacketSHA256: request.PacketSHA256,
		RuntimeSessionRevision: request.RuntimeSessionRevision, RuntimeScopeSHA256: request.RuntimeScopeSHA256,
		ModelName: request.ModelName, ModelDigest: request.ModelDigest,
		DestinationURL: request.DestinationURL, Purpose: taskContextEgressPurpose,
	}, nil
}

// taskContextEgressGrantReplayLocked returns the original response for an exact
// request ID/binding. The caller holds taskContextGrantRequestMu.
func (h *Handler) taskContextEgressGrantReplayLocked(requestID string, binding taskContextEgressGrantRequestBinding) (taskContextEgressGrantResponse, int, string, bool) {
	record, exists := h.taskContextGrantRequests[requestID]
	if !exists {
		return taskContextEgressGrantResponse{}, 0, "", false
	}
	if record.Binding != binding {
		return taskContextEgressGrantResponse{}, http.StatusConflict, "this grant request ID is already bound to a different task, runtime grant/revision/scope, action, packet, model, purpose, or destination", true
	}
	grant, found := h.taskContextGrantByID(record.GrantID)
	if !found {
		return taskContextEgressGrantResponse{}, http.StatusServiceUnavailable, "the original session grant outcome is unavailable; no replacement grant was created", true
	}
	response := record.Response
	response.Grant = grant
	response.GrantRequestReplayed = true
	return response, http.StatusOK, "", true
}

// taskContextEgressGrantCreationReplayLocked prevents a repeated creation
// request from returning or allocating a consent. Existing request IDs must
// use the read-only receipt route.
func (h *Handler) taskContextEgressGrantCreationReplayLocked(requestID string, binding taskContextEgressGrantRequestBinding) (bool, int, string) {
	record, exists := h.taskContextGrantRequests[requestID]
	if !exists {
		return false, 0, ""
	}
	if record.Binding != binding {
		return true, http.StatusConflict, "this grant request ID is already bound to a different task, runtime grant/revision/scope, action, packet, model, purpose, or destination"
	}
	return true, http.StatusConflict, "this consent request already has a stored or unresolved outcome; use its read-only readback route and do not replay creation"
}

func (h *Handler) taskContextGrantByID(grantID string) (authority.LocalModelGrant, bool) {
	if h == nil || h.grants == nil || grantID == "" {
		return authority.LocalModelGrant{}, false
	}
	grant, _ := h.grants.Active(grantID)
	return grant, grant.ID == grantID
}

func taskContextEgressConsentResponse(requestID string, preview taskContextEgressPreview, grant authority.LocalModelGrant, replayed bool) taskContextEgressGrantResponse {
	return taskContextEgressGrantResponse{
		GrantRequestID: requestID, TaskID: preview.TaskID, SessionGrantID: preview.SessionGrantID,
		RuntimeSessionRevision: preview.RuntimeSessionRevision, RuntimeScopeSHA256: preview.RuntimeScopeSHA256, Grant: grant,
		PacketSHA256: preview.Packet.PayloadSHA256, Destination: preview.Destination,
		DestinationURL: preview.DestinationURL, Purpose: taskContextEgressPurpose,
		ModelQualificationStatus: "not_qualified", ConsentRecorded: true,
		ContextSent: false, InferenceStarted: false, Executable: false,
		GrantRequestReplayed: replayed,
		Notice:               "This short-lived consent is session-only and permits one inference only after a separate explicit confirmation; no context has been sent.",
	}
}

func (h *Handler) loadActiveTaskContextSession(ctx context.Context, taskID, sessionGrantID string) (*agents.Runtime, agents.Session, int, error) {
	persisted, status, err := h.loadEligibleTaskContextSession(ctx, taskID)
	if err != nil {
		return nil, agents.Session{}, status, err
	}
	if sessionGrantID == "" {
		return nil, agents.Session{}, http.StatusBadRequest, errors.New("the current running session grant is required; reauthorize and refresh the task list")
	}
	runtime, err := h.agentRuntimeForRequest(ctx)
	if err != nil {
		return nil, agents.Session{}, http.StatusServiceUnavailable, errors.New("the shared protected agent runtime is unavailable; no context was read")
	}
	current, err := runtime.Get(taskID)
	if err != nil {
		return nil, agents.Session{}, http.StatusConflict, errors.New("the active runtime session is unavailable; refresh and reauthorize the exact task")
	}
	if current.ID != taskID || current.Grant.ID != sessionGrantID || current.Grant.State != agents.GrantActive {
		return nil, agents.Session{}, http.StatusConflict, errors.New("the task session grant changed; refresh the task list and prepare fresh consent")
	}
	if current.State != agents.StateRunning || current.InFlightStep != 0 {
		return nil, agents.Session{}, http.StatusConflict, errors.New("task-context inference requires one running session with no step already in flight")
	}
	if !agentRuntimeScopeContains(current.ContextScope, agents.ScopeSourceContent) ||
		!agentRuntimeScopeContains(current.ToolScope, agents.ToolSourceContentRead) ||
		!agentRuntimeScopeContains(current.ContextScope, agents.ScopeWakeReference) ||
		!agentRuntimeScopeContains(current.ToolScope, agents.ToolWakeStatusRead) {
		return nil, agents.Session{}, http.StatusForbidden, errors.New("the exact running session must grant source-content context and its read-only source tool before local task inference")
	}
	if current.PersistenceRevision != persisted.PersistenceRevision || current.State != persisted.State ||
		current.WakeID != persisted.WakeID || current.EventID != persisted.EventID || current.AgentID != persisted.AgentID ||
		current.Step != persisted.Step || !sameTaskContextStringLists(current.ContextScope, persisted.ContextScope) ||
		!sameTaskContextStringLists(current.ToolScope, persisted.ToolScope) ||
		!sameTaskContextStringLists(current.Grant.ContextScope, current.ContextScope) ||
		!sameTaskContextStringLists(current.Grant.ToolScope, current.ToolScope) {
		return nil, agents.Session{}, http.StatusConflict, errors.New("persisted task identity or exact context/tool scope changed; review the runtime session again")
	}
	return runtime, current, 0, nil
}

func (h *Handler) revokeTaskContextEgress(w http.ResponseWriter, r *http.Request) {
	grantID := strings.TrimSpace(r.PathValue("grantID"))
	if grantID == "" || len(grantID) > 80 {
		writeError(w, http.StatusBadRequest, "select one exact session consent ID")
		return
	}
	if h.grants == nil {
		writeError(w, http.StatusServiceUnavailable, "session-local consent storage is unavailable")
		return
	}
	grant, active := h.grants.Active(grantID)
	if grant.ID == "" {
		writeError(w, http.StatusNotFound, "task-context consent was not found in this session")
		return
	}
	if grant.Purpose != taskContextEgressPurpose {
		writeError(w, http.StatusNotFound, "task-context consent was not found in this session")
		return
	}
	taskID := strings.TrimPrefix(grant.SourceID, "task-context:")
	if !validTaskContextID(taskID) || grant.SourceID != taskContextGrantSourceID(taskID) {
		writeError(w, http.StatusNotFound, "task-context consent was not found in this session")
		return
	}
	if !active {
		switch grant.Status {
		case "revoked":
			h.forgetTaskContextEgressGrant(grantID)
			writeJSON(w, http.StatusOK, grant)
		case "consumed":
			revoked, err := h.revokeBoundTaskContextGrant(r.Context(), taskID, grant)
			if err != nil {
				writeError(w, http.StatusConflict, "consumed task-context consent could not be cancelled")
				return
			}
			h.forgetTaskContextEgressGrant(grantID)
			writeJSON(w, http.StatusOK, revoked)
		case "expired":
			writeError(w, http.StatusGone, "task-context consent expired; prepare a new preview and authorize only if still needed")
		default:
			writeError(w, http.StatusConflict, "task-context consent is no longer active and cannot be reused")
		}
		return
	}
	revoked, err := h.revokeBoundTaskContextGrant(r.Context(), taskID, grant)
	if err != nil {
		if errors.Is(err, authority.ErrGrantNotFound) {
			writeError(w, http.StatusNotFound, "task-context consent was not found in this session")
			return
		}
		writeError(w, http.StatusConflict, "task-context consent could not be revoked")
		return
	}
	h.forgetTaskContextEgressGrant(grantID)
	writeJSON(w, http.StatusOK, revoked)
}

func (h *Handler) revokeBoundTaskContextGrant(ctx context.Context, taskID string, grant authority.LocalModelGrant) (authority.LocalModelGrant, error) {
	generation, mapped := h.taskContextEgressGrantSessionGrant(grant.ID)
	runtime, runtimeErr := h.agentRuntimeForRequest(ctx)
	if runtimeErr == nil && mapped && generation != "" {
		if session, err := runtime.Get(taskID); err == nil && session.Grant.ID == generation && session.Grant.State == agents.GrantActive {
			return runtime.RevokeTaskContextInference(taskID, generation, grant.ID, h.grants)
		}
	}
	// A paused, revoked, recovered, or replaced runtime generation has already
	// cancelled its work. The store revoke closes any leftover unconsumed grant.
	return h.grants.Revoke(grant.ID)
}

func (h *Handler) buildTaskContextEgressPreview(ctx context.Context, request taskContextEgressRequest) (taskContextEgressPreview, int, error) {
	request.TaskID = strings.TrimSpace(request.TaskID)
	request.SessionGrantID = strings.TrimSpace(request.SessionGrantID)
	request.ModelName = strings.TrimSpace(request.ModelName)
	request.ModelDigest = strings.TrimSpace(request.ModelDigest)
	if !validTaskContextID(request.TaskID) {
		return taskContextEgressPreview{}, http.StatusBadRequest, errors.New("use a task ID containing 1 to 96 letters, digits, dots, underscores, colons, or hyphens")
	}
	if request.ModelName == "" || !validTaskContextDigest(request.ModelDigest) {
		return taskContextEgressPreview{}, http.StatusBadRequest, errors.New("select one installed local model by its exact name and SHA-256 digest")
	}
	if h.evidence == nil {
		return taskContextEgressPreview{}, http.StatusServiceUnavailable, errors.New("session evidence is unavailable; no context was sent")
	}
	_, taskSession, status, err := h.loadActiveTaskContextSession(ctx, request.TaskID, request.SessionGrantID)
	if err != nil {
		return taskContextEgressPreview{}, status, err
	}
	if h.models == nil {
		return taskContextEgressPreview{}, http.StatusServiceUnavailable, errors.New("local model metadata is unavailable; no context was sent")
	}
	destination, ok := currentLocalModelDestination(h.models)
	if !ok || destination != learning.OllamaBaseURL {
		return taskContextEgressPreview{}, http.StatusServiceUnavailable, errors.New("the local destination is unavailable or not the approved loopback Ollama address; no context was sent")
	}
	packet, status, err := h.compileCurrentTaskContext(ctx, request)
	if err != nil {
		return taskContextEgressPreview{}, status, err
	}
	catalog, err := h.models.Scan(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return taskContextEgressPreview{}, http.StatusRequestTimeout, errors.New("the local model metadata check was cancelled; no context was sent")
		}
		return taskContextEgressPreview{}, http.StatusServiceUnavailable, errors.New("the fixed loopback model metadata catalog is unavailable; no context was sent")
	}
	if !catalog.Available || catalog.Runtime != "ollama-local" {
		return taskContextEgressPreview{}, http.StatusServiceUnavailable, errors.New("the fixed loopback Ollama model catalog is unavailable; no context was sent")
	}
	confirmedDestination, available := currentLocalModelDestination(h.models)
	if !available || confirmedDestination != destination || confirmedDestination != learning.OllamaBaseURL {
		return taskContextEgressPreview{}, http.StatusConflict, errors.New("the local destination changed during preview; prepare a new exact preview")
	}
	model, exists := findModel(catalog, request.ModelName, request.ModelDigest)
	if !exists {
		return taskContextEgressPreview{}, http.StatusConflict, errors.New("the selected local model is unavailable with that exact digest; refresh model inventory")
	}
	if !isTaskContextLocalModel(model) {
		return taskContextEgressPreview{}, http.StatusConflict, errors.New("the selected model is not a resident local model; cloud-tagged or unverified models are unavailable for task context")
	}
	currentPacket, currentStatus, currentErr := h.compileCurrentTaskContext(ctx, request)
	if currentErr != nil {
		if ctx.Err() != nil {
			return taskContextEgressPreview{}, http.StatusRequestTimeout, errors.New("the selected context could not be revalidated after model metadata verification; no preview or consent was returned")
		}
		if currentStatus == 0 {
			currentStatus = http.StatusConflict
		}
		return taskContextEgressPreview{}, currentStatus, errors.New("the selected source or owner-accepted assertion changed during model metadata verification; rebuild the exact preview")
	}
	if !strings.EqualFold(currentPacket.PayloadSHA256, packet.PayloadSHA256) || currentPacket.PayloadJSON != packet.PayloadJSON {
		return taskContextEgressPreview{}, http.StatusConflict, errors.New("the selected source or owner-accepted assertion changed during model metadata verification; rebuild the exact preview")
	}
	contextFields := []string{"exact selected source text", "exact selected current owner-accepted assertion passages", "source IDs and SHA-256 digests", "effective date", "task purpose"}
	if len(packet.ExcludedSources) > 0 {
		contextFields = append(contextFields, "metadata for unselected source versions: source ID, filename, content type, byte length, SHA-256 digest, and exclusion reason")
	}
	return taskContextEgressPreview{
		TaskID: request.TaskID, SessionGrantID: request.SessionGrantID,
		RuntimeSessionRevision: taskSession.PersistenceRevision, RuntimeScopeSHA256: taskContextRuntimeScopeSHA256(taskSession),
		TaskState: taskSession.State, TaskSessionVerified: true,
		Packet: packet, ModelName: model.Name, ModelDigest: model.Digest,
		Destination: "Local Ollama runtime at 127.0.0.1:11434", DestinationURL: destination,
		Purpose: "local-agent-task", ModelQualificationStatus: "not_qualified",
		ContextSent: false, InferenceStarted: false, Executable: false, ReviewOnly: true,
		Disclosure: taskContextEgressDisclosure{
			TaskSessionBinding:    "Matched one exact running session, current active grant, wake, and scope in the configured private-personal repository; this check was read-only.",
			ContextFields:         contextFields,
			ExcludedFields:        []string{"unselected source content", "credentials and tokens", "owner authenticator material", "provider account data", "other tasks"},
			DestinationRetention:  "Unknown until the local runtime is separately qualified; this preview sends no context.",
			BHGRetention:          "The packet is returned for this UI session only; this endpoint creates no packet record.",
			NetworkRequestMade:    true,
			ExactPacketVisible:    true,
			ProviderWritesEnabled: false,
		},
	}, 0, nil
}

func isTaskContextLocalModel(model learning.Model) bool {
	return model.Name != "" && !strings.Contains(strings.ToLower(model.Name), ":cloud") &&
		model.SizeBytes > 0 && validTaskContextDigest(model.Digest)
}

func (h *Handler) loadEligibleTaskContextSession(ctx context.Context, taskID string) (agents.Session, int, error) {
	if h.passportStore == nil {
		return agents.Session{}, http.StatusServiceUnavailable, errors.New("the configured private task-session store is unavailable; no context was read")
	}
	repository, ok := h.passportStore.(agents.AgentSessionRepository)
	if !ok {
		return agents.Session{}, http.StatusServiceUnavailable, errors.New("the configured private task-session store cannot verify task identity; no context was read")
	}
	snapshot, err := repository.LoadAgentSessions(ctx)
	if err != nil || snapshot.StoreID == "" || (len(snapshot.Sessions) > 0 && snapshot.Revision == 0) {
		return agents.Session{}, http.StatusServiceUnavailable, errors.New("the private task-session snapshot is unavailable or incomplete; no context was read")
	}
	var match agents.Session
	matches := 0
	seenIDs := make(map[string]struct{}, len(snapshot.Sessions))
	seenWakeIDs := make(map[string]struct{}, len(snapshot.Sessions))
	for _, session := range snapshot.Sessions {
		if session.ID == "" || session.WakeID == "" || session.EventID == "" || session.AgentID == "" ||
			session.PersistenceRevision == 0 || session.InFlightStep != 0 || session.Grant.ID != "" ||
			session.Grant.State != agents.GrantRevoked || session.Grant.RevokedAt == nil ||
			!validTaskContextSessionScopes(session) {
			return agents.Session{}, http.StatusConflict, errors.New("the private task-session snapshot contains incomplete identity, malformed scope, in-flight work, or live grant state; no context was read")
		}
		if _, duplicate := seenIDs[session.ID]; duplicate {
			return agents.Session{}, http.StatusConflict, errors.New("the private task-session snapshot contains a duplicate session ID; no context was read")
		}
		if _, duplicate := seenWakeIDs[session.WakeID]; duplicate {
			return agents.Session{}, http.StatusConflict, errors.New("the private task-session snapshot contains duplicate wake bindings; no context was read")
		}
		seenIDs[session.ID] = struct{}{}
		seenWakeIDs[session.WakeID] = struct{}{}
		if session.ID == taskID {
			match = session
			matches++
		}
	}
	if matches != 1 {
		return agents.Session{}, http.StatusNotFound, errors.New("task ID does not identify one persisted BHG agent session; refresh the agent task list")
	}
	switch match.State {
	case agents.StateQueued, agents.StateRunning, agents.StatePaused:
		return match, 0, nil
	case agents.StateCompleted, agents.StateFailed, agents.StateCancelled:
		return agents.Session{}, http.StatusConflict, errors.New("the persisted task is terminal or cancelled; prepare context only for an active queued, running, or paused task")
	default:
		return agents.Session{}, http.StatusConflict, errors.New("the persisted task has an unsupported state; no context was read")
	}
}

func validTaskContextSessionScopes(session agents.Session) bool {
	if len(session.ContextScope) < 1 || len(session.ContextScope) > 3 || len(session.ToolScope) < 1 || len(session.ToolScope) > 3 ||
		!sameTaskContextStringLists(session.ContextScope, session.Grant.ContextScope) ||
		!sameTaskContextStringLists(session.ToolScope, session.Grant.ToolScope) {
		return false
	}
	seenScopes := make(map[string]struct{}, len(session.ContextScope))
	hasWakeReference := false
	hasEventMetadata := false
	hasSourceContent := false
	for _, scope := range session.ContextScope {
		if scope != agents.ScopeWakeReference && scope != agents.ScopeEventMetadata && scope != agents.ScopeSourceContent {
			return false
		}
		if _, duplicate := seenScopes[scope]; duplicate {
			return false
		}
		seenScopes[scope] = struct{}{}
		hasWakeReference = hasWakeReference || scope == agents.ScopeWakeReference
		hasEventMetadata = hasEventMetadata || scope == agents.ScopeEventMetadata
		hasSourceContent = hasSourceContent || scope == agents.ScopeSourceContent
	}
	if !hasWakeReference {
		return false
	}
	seenTools := make(map[string]struct{}, len(session.ToolScope))
	hasWakeStatus := false
	for _, tool := range session.ToolScope {
		if tool != agents.ToolWakeStatusRead && tool != agents.ToolEventMetadataRead && tool != agents.ToolSourceContentRead {
			return false
		}
		if _, duplicate := seenTools[tool]; duplicate {
			return false
		}
		seenTools[tool] = struct{}{}
		hasWakeStatus = hasWakeStatus || tool == agents.ToolWakeStatusRead
		if tool == agents.ToolEventMetadataRead && !hasEventMetadata {
			return false
		}
		if tool == agents.ToolSourceContentRead && !hasSourceContent {
			return false
		}
	}
	return hasWakeStatus
}

func sameTaskContextStringLists(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func (h *Handler) compileCurrentTaskContext(ctx context.Context, request taskContextEgressRequest) (agentcontext.ContextPacket, int, error) {
	body, err := json.Marshal(contextPacketPreviewRequest{
		Purpose: "local-agent-task", EffectiveDate: request.EffectiveDate,
		SourceIDs: request.SourceIDs, Assertions: request.Assertions,
	})
	if err != nil {
		return agentcontext.ContextPacket{}, http.StatusBadRequest, errors.New("task context selections are invalid")
	}
	internalRequest := httptest.NewRequest(http.MethodPost, "/api/v1/context/preview", strings.NewReader(string(body)))
	internalRequest = internalRequest.WithContext(ctx)
	internalRequest.Header.Set("Content-Type", "application/json")
	internalResponse := httptest.NewRecorder()
	h.previewContextPacket(internalResponse, internalRequest)
	if internalResponse.Code != http.StatusOK {
		var response struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(internalResponse.Body.Bytes(), &response) != nil || response.Error == "" {
			return agentcontext.ContextPacket{}, internalResponse.Code, errors.New("the exact current context packet could not be validated")
		}
		return agentcontext.ContextPacket{}, internalResponse.Code, errors.New(response.Error)
	}
	var packet agentcontext.ContextPacket
	if err := json.Unmarshal(internalResponse.Body.Bytes(), &packet); err != nil ||
		packet.Purpose != "local-agent-task" || packet.SchemaVersion != agentcontext.ContextPacketSchemaVersion ||
		!validTaskContextDigest(packet.PayloadSHA256) || packet.PayloadBytes != len(packet.PayloadJSON) {
		return agentcontext.ContextPacket{}, http.StatusConflict, errors.New("the context compiler returned an incomplete or mismatched packet")
	}
	return packet, 0, nil
}

func taskContextGrantSourceID(taskID string) string {
	return "task-context:" + taskID
}

func validTaskContextID(value string) bool {
	if len(value) == 0 || len(value) > 96 || strings.TrimSpace(value) != value {
		return false
	}
	for _, character := range value {
		if (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') || character == '.' || character == '_' || character == ':' || character == '-' {
			continue
		}
		return false
	}
	return true
}

func validTaskContextDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f') || (character >= 'A' && character <= 'F')) {
			return false
		}
	}
	return true
}
