package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

var errAgentRuntimeLocalModelUnavailable = errors.New("the selected installed local model is unavailable or changed")

type agentRuntimeGrantRequest struct {
	GrantID string `json:"grant_id"`
}

type agentRuntimeReauthorizeRequest struct {
	ConfirmExactScope bool `json:"confirm_exact_scope"`
}

type agentRuntimeLocalModelReviewRequest struct {
	SessionGrantID string `json:"session_grant_id"`
	ModelName      string `json:"model_name"`
	ModelDigest    string `json:"model_digest"`
}

type agentRuntimeLocalModelReview struct {
	Preview agents.LocalAgentStepPreview `json:"preview"`
	Model   learning.Model               `json:"model"`
}

type agentRuntimeLocalModelGrantRequest struct {
	SessionGrantID     string `json:"session_grant_id"`
	ModelName          string `json:"model_name"`
	ModelDigest        string `json:"model_digest"`
	PacketSHA256       string `json:"packet_sha256"`
	Destination        string `json:"destination"`
	Purpose            string `json:"purpose"`
	ConfirmExactPacket bool   `json:"confirm_exact_packet"`
}

type agentRuntimeLocalModelProposalRequest struct {
	SessionGrantID     string `json:"session_grant_id"`
	InferenceGrantID   string `json:"inference_grant_id"`
	ModelName          string `json:"model_name"`
	ModelDigest        string `json:"model_digest"`
	PacketSHA256       string `json:"packet_sha256"`
	Destination        string `json:"destination"`
	Purpose            string `json:"purpose"`
	ConfirmExactAction bool   `json:"confirm_exact_action"`
}

type agentRuntimeLocalModelGrantRevokeRequest struct {
	SessionGrantID string `json:"session_grant_id"`
}

type agentRuntimeLocalModelGrantReceipt struct {
	Grant   authority.LocalModelGrant    `json:"grant"`
	Preview agents.LocalAgentStepPreview `json:"preview"`
	Model   learning.Model               `json:"model"`
}

type agentSourceReadGrantRequest struct {
	SessionGrantID     string `json:"session_grant_id"`
	ConnectorID        string `json:"connector_id"`
	AccountID          string `json:"account_id"`
	Source             string `json:"source"`
	EventID            string `json:"event_id"`
	PayloadSHA256      string `json:"payload_sha256"`
	SourceRef          string `json:"source_ref,omitempty"`
	SourceSHA256       string `json:"source_sha256,omitempty"`
	MessageRef         string `json:"message_ref,omitempty"`
	StartByte          int    `json:"start_byte,omitempty"`
	EndByte            int    `json:"end_byte,omitempty"`
	PassageSHA256      string `json:"passage_sha256,omitempty"`
	ConfirmExactSource bool   `json:"confirm_exact_source"`
}

type agentSourceReadRequest struct {
	SessionGrantID string `json:"session_grant_id"`
}

// registerAgentRuntimeRoutes mounts the synthetic runtime backed by the same
// configured privatepersonal store as protected personal workflows. Every
// route remains behind the packaged owner-verification boundary.
func (h *Handler) registerAgentRuntimeRoutes(mux *http.ServeMux) {
	connectorManager, connectorErr := h.syntheticConnectorManager()
	connectorAPI := connectorLifecycleAPI{manager: connectorManager, initErr: connectorErr}
	register := func(pattern string, handler func(*agents.Runtime) http.HandlerFunc) {
		mux.Handle(pattern, h.agentRuntimeProtected(func(w http.ResponseWriter, r *http.Request) {
			currentRuntime, err := h.agentRuntimeForRequest(r.Context())
			if err != nil {
				writeAgentRuntimeError(w, err)
				return
			}
			handler(currentRuntime)(w, r)
		}))
	}
	register("GET /api/v1/agent-runtime", h.agentRuntimeOverview)
	register("POST /api/v1/agent-runtime/sessions", h.queueAgentRuntimeSession)
	register("GET /api/v1/agent-runtime/sessions/{sessionID}", h.getAgentRuntimeSession)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/start", h.startAgentRuntimeSession)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/advance", h.advanceAgentRuntimeSession)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/pause", h.pauseAgentRuntimeSession)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/resume", h.resumeAgentRuntimeSession)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/cancel", h.cancelAgentRuntimeSession)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/revoke", h.revokeAgentRuntimeSession)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/reauthorize", h.reauthorizeAgentRuntimeSession)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/local-model-preview", h.previewAgentRuntimeLocalModel)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/local-model-grants", h.grantAgentRuntimeLocalModel)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/local-model-proposals", h.proposeAgentRuntimeLocalModel)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/local-model-grants/{grantID}/revoke", h.revokeAgentRuntimeLocalModel)
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/source-read-grants", func(runtime *agents.Runtime) http.HandlerFunc { return h.grantAgentSourceRead(runtime, connectorAPI) })
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/source-read-grants/{sourceGrantID}/read", func(runtime *agents.Runtime) http.HandlerFunc { return h.readAgentSource(runtime, connectorAPI) })
	register("POST /api/v1/agent-runtime/sessions/{sessionID}/source-read-grants/{sourceGrantID}/revoke", func(runtime *agents.Runtime) http.HandlerFunc { return h.revokeAgentSourceRead(runtime, connectorAPI) })
}

func (h *Handler) agentRuntimeForRequest(ctx context.Context) (*agents.Runtime, error) {
	if h == nil || ctx == nil {
		return nil, agents.ErrInvalidRequest
	}
	h.agentRuntimeMu.Lock()
	defer h.agentRuntimeMu.Unlock()
	if h.agentRuntime != nil {
		return h.agentRuntime, nil
	}
	if h.passportStore == nil {
		return nil, agents.ErrRepositoryUnavailable
	}
	repository, ok := h.passportStore.(agents.AgentSessionRepository)
	if !ok {
		return nil, agents.ErrRepositoryUnavailable
	}
	created, err := agents.NewPersistentRuntime(ctx, h.wakes, agents.SyntheticAdapter{}, repository)
	if err != nil {
		return nil, err
	}
	h.agentRuntime = created
	return created, nil
}

func (h *Handler) previewAgentRuntimeLocalModel(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentRuntimeLocalModelReviewRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		provider, ok := h.agentStepModelProvider()
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the fixed loopback local-model runtime is unavailable in this build")
			return
		}
		preview, model, err := h.prepareAgentRuntimeLocalModelReview(r.Context(), runtime, provider, r.PathValue("sessionID"), request.SessionGrantID, request.ModelName, request.ModelDigest)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, agentRuntimeLocalModelReview{Preview: preview, Model: model})
	}
}

func (h *Handler) grantAgentRuntimeLocalModel(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentRuntimeLocalModelGrantRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !request.ConfirmExactPacket || request.Destination != learning.OllamaBaseURL || request.Purpose != authority.AgentRuntimeProposalPurpose {
			writeError(w, http.StatusBadRequest, "confirm the exact packet, model purpose, and fixed local destination before granting one proposal")
			return
		}
		provider, ok := h.agentStepModelProvider()
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the fixed loopback local-model runtime is unavailable in this build")
			return
		}
		preview, model, err := h.prepareAgentRuntimeLocalModelReview(r.Context(), runtime, provider, r.PathValue("sessionID"), request.SessionGrantID, request.ModelName, request.ModelDigest)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		if !strings.EqualFold(request.PacketSHA256, preview.PacketSHA256) || request.Destination != preview.Destination || request.Purpose != preview.Purpose {
			writeAgentRuntimeError(w, agents.ErrInferenceChanged)
			return
		}
		if h.grants == nil {
			writeError(w, http.StatusServiceUnavailable, "the process-session local model grant store is unavailable")
			return
		}
		grant, err := h.grants.GrantForPurposeAtDestination(
			agents.LocalAgentStepGrantSourceID(r.PathValue("sessionID"), request.SessionGrantID, preview.Packet.EventID),
			preview.PacketSHA256, model.Name, model.Digest, preview.Purpose, preview.Destination,
		)
		if err != nil {
			writeAgentRuntimeError(w, agents.ErrInferenceChanged)
			return
		}
		writeJSON(w, http.StatusCreated, agentRuntimeLocalModelGrantReceipt{Grant: grant, Preview: preview, Model: model})
	}
}

func (h *Handler) proposeAgentRuntimeLocalModel(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentRuntimeLocalModelProposalRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !request.ConfirmExactAction || request.InferenceGrantID == "" || request.Destination != learning.OllamaBaseURL || request.Purpose != authority.AgentRuntimeProposalPurpose {
			writeError(w, http.StatusBadRequest, "fresh confirmation is required for the exact one-use grant, model, packet digest, purpose, and local destination")
			return
		}
		provider, ok := h.agentStepModelProvider()
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the fixed loopback local-model runtime is unavailable in this build")
			return
		}
		preview, model, err := h.prepareAgentRuntimeLocalModelReview(r.Context(), runtime, provider, r.PathValue("sessionID"), request.SessionGrantID, request.ModelName, request.ModelDigest)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		if !strings.EqualFold(request.PacketSHA256, preview.PacketSHA256) || request.Destination != preview.Destination || request.Purpose != preview.Purpose {
			writeAgentRuntimeError(w, agents.ErrInferenceChanged)
			return
		}
		if h.grants == nil {
			writeError(w, http.StatusServiceUnavailable, "the process-session local model grant store is unavailable")
			return
		}
		grant, active := h.grants.Active(request.InferenceGrantID)
		if !active || !agentRuntimeLocalModelGrantMatches(grant, r.PathValue("sessionID"), request.SessionGrantID, preview, model) {
			writeAgentRuntimeError(w, agents.ErrInferenceGrantDenied)
			return
		}
		proposal, err := runtime.ProposeLocalAgentStep(r.Context(), r.PathValue("sessionID"), request.SessionGrantID, request.InferenceGrantID, preview.PacketSHA256, model, h.grants, provider)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, proposal)
	}
}

func (h *Handler) revokeAgentRuntimeLocalModel(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentRuntimeLocalModelGrantRevokeRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if h.grants == nil {
			writeError(w, http.StatusServiceUnavailable, "the process-session local model grant store is unavailable")
			return
		}
		grant, err := runtime.RevokeLocalAgentStepInference(r.PathValue("sessionID"), request.SessionGrantID, r.PathValue("grantID"), h.grants)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, grant)
	}
}

func (h *Handler) agentStepModelProvider() (learning.AgentStepModelProvider, bool) {
	provider, ok := h.models.(learning.AgentStepModelProvider)
	return provider, ok && provider != nil && provider.Destination() == learning.OllamaBaseURL
}

func (h *Handler) prepareAgentRuntimeLocalModelReview(ctx context.Context, runtime *agents.Runtime, provider learning.AgentStepModelProvider, sessionID, sessionGrantID, modelName, modelDigest string) (agents.LocalAgentStepPreview, learning.Model, error) {
	if runtime == nil || sessionID == "" || sessionGrantID == "" || modelName == "" || modelDigest == "" {
		return agents.LocalAgentStepPreview{}, learning.Model{}, agents.ErrInvalidRequest
	}
	preview, err := runtime.PreviewLocalAgentStep(sessionID, sessionGrantID)
	if err != nil {
		return agents.LocalAgentStepPreview{}, learning.Model{}, err
	}
	session, err := runtime.Get(sessionID)
	if err != nil {
		return agents.LocalAgentStepPreview{}, learning.Model{}, err
	}
	if !agentRuntimeScopeContains(session.ContextScope, agents.ScopeEventMetadata) ||
		!agentRuntimeScopeContains(session.ToolScope, agents.ToolEventMetadataRead) ||
		!agentRuntimeScopeContains(session.ToolScope, agents.ToolLocalProposal) {
		return agents.LocalAgentStepPreview{}, learning.Model{}, agents.ErrInferenceScopeDenied
	}
	if provider.Destination() != preview.Destination || preview.Destination != learning.OllamaBaseURL {
		return agents.LocalAgentStepPreview{}, learning.Model{}, agents.ErrInferenceChanged
	}
	catalog, err := provider.Scan(ctx)
	if err != nil {
		return agents.LocalAgentStepPreview{}, learning.Model{}, err
	}
	if !catalog.Available || catalog.Runtime != "ollama-local" || catalog.ScannedAt.IsZero() ||
		catalog.ScannedAt.After(time.Now().UTC().Add(5*time.Second)) || time.Since(catalog.ScannedAt) > 10*time.Second {
		return agents.LocalAgentStepPreview{}, learning.Model{}, errAgentRuntimeLocalModelUnavailable
	}
	var selected learning.Model
	matches := 0
	for _, candidate := range catalog.Models {
		if candidate.Name == modelName && strings.EqualFold(candidate.Digest, modelDigest) && candidate.SizeBytes > 0 && !strings.Contains(strings.ToLower(candidate.Name), ":cloud") {
			selected = candidate
			matches++
		}
	}
	if matches != 1 {
		return agents.LocalAgentStepPreview{}, learning.Model{}, errAgentRuntimeLocalModelUnavailable
	}
	return preview, selected, nil
}

func agentRuntimeScopeContains(scope []string, expected string) bool {
	for _, value := range scope {
		if value == expected {
			return true
		}
	}
	return false
}

func agentRuntimeLocalModelGrantMatches(grant authority.LocalModelGrant, sessionID, sessionGrantID string, preview agents.LocalAgentStepPreview, model learning.Model) bool {
	return grant.ID != "" && grant.Status == "granted" && grant.RevokedAt == nil && grant.ConsumedAt == nil &&
		grant.SourceID == agents.LocalAgentStepGrantSourceID(sessionID, sessionGrantID, preview.Packet.EventID) &&
		strings.EqualFold(grant.SourceSHA256, preview.PacketSHA256) && grant.ModelName == model.Name &&
		strings.EqualFold(grant.ModelDigest, model.Digest) && grant.Destination == preview.Destination && grant.Purpose == preview.Purpose
}

func (h *Handler) reauthorizeAgentRuntimeSession(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentRuntimeReauthorizeRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		session, err := runtime.Reauthorize(r.PathValue("sessionID"), request.ConfirmExactScope)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		if err := h.invalidateTaskContextEgressGrants(runtime, session.ID, session.Grant.ID, false); err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, session)
	}
}

func (h *Handler) agentRuntimeProtected(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.requireSensitiveAuthorization(w, r) {
			return
		}
		next(w, r)
	})
}

func (h *Handler) agentRuntimeOverview(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, runtime.Overview())
	}
}

func (h *Handler) queueAgentRuntimeSession(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agents.QueueRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		session, err := runtime.Queue(request)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, session)
	}
}

func (h *Handler) getAgentRuntimeSession(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, err := runtime.Get(r.PathValue("sessionID"))
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, session)
	}
}

func (h *Handler) startAgentRuntimeSession(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentRuntimeGrantRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		session, err := runtime.Start(r.PathValue("sessionID"), request.GrantID)
		writeAgentRuntimeResponse(w, session, err)
	}
}

func (h *Handler) advanceAgentRuntimeSession(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentRuntimeGrantRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		session, err := runtime.Advance(r.Context(), r.PathValue("sessionID"), request.GrantID)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		if session.State == agents.StateCompleted || session.State == agents.StateFailed || session.State == agents.StateCancelled {
			if err := h.invalidateTaskContextEgressGrants(runtime, session.ID, "", false); err != nil {
				writeAgentRuntimeError(w, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, session)
	}
}

func (h *Handler) pauseAgentRuntimeSession(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentRuntimeGrantRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		session, err := runtime.Pause(r.PathValue("sessionID"), request.GrantID)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		if err := h.invalidateTaskContextEgressGrants(runtime, session.ID, "", true); err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, session)
	}
}

func (h *Handler) resumeAgentRuntimeSession(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentRuntimeGrantRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		session, err := runtime.Resume(r.PathValue("sessionID"), request.GrantID)
		writeAgentRuntimeResponse(w, session, err)
	}
}

func (h *Handler) cancelAgentRuntimeSession(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, err := runtime.Cancel(r.PathValue("sessionID"))
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		if err := h.invalidateTaskContextEgressGrants(runtime, session.ID, "", false); err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, session)
	}
}

func (h *Handler) revokeAgentRuntimeSession(runtime *agents.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentRuntimeGrantRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		session, err := runtime.Revoke(r.PathValue("sessionID"), request.GrantID)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		if err := h.invalidateTaskContextEgressGrants(runtime, session.ID, "", false); err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, session)
	}
}

func (h *Handler) grantAgentSourceRead(runtime *agents.Runtime, connectorAPI connectorLifecycleAPI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentSourceReadGrantRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if request.ConnectorID == agents.GmailSourceConnectorID {
			h.grantGmailAgentSourceRead(w, r, runtime, request)
			return
		}
		if !connectorAPI.ready(w) {
			return
		}
		reference := agents.SourceReference{
			ConnectorID:   request.ConnectorID,
			AccountID:     request.AccountID,
			Source:        request.Source,
			EventID:       request.EventID,
			PayloadSHA256: request.PayloadSHA256,
			SourceRef:     request.SourceRef,
			SourceSHA256:  request.SourceSHA256,
			MessageRef:    request.MessageRef,
			StartByte:     request.StartByte,
			EndByte:       request.EndByte,
			PassageSHA256: request.PassageSHA256,
		}
		validate := func(ctx context.Context, exact agents.SourceReference) error {
			return connectorAPI.manager.ValidateSourceReference(ctx, connectorSourceReference(exact))
		}
		grant, err := runtime.GrantSourceRead(r.Context(), r.PathValue("sessionID"), request.SessionGrantID, reference, request.ConfirmExactSource, validate)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, grant)
	}
}

func (h *Handler) readAgentSource(runtime *agents.Runtime, connectorAPI connectorLifecycleAPI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentSourceReadRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		resolve := func(ctx context.Context, reference agents.SourceReference) (agents.SourceDocument, error) {
			if reference.ConnectorID == agents.GmailSourceConnectorID {
				return h.resolveGmailAgentSource(ctx, r, reference)
			}
			if connectorAPI.manager == nil || connectorAPI.initErr != nil {
				return agents.SourceDocument{}, errors.New("synthetic connector unavailable")
			}
			content, err := connectorAPI.manager.ResolveSource(ctx, connectorSourceReference(reference))
			if err != nil {
				return agents.SourceDocument{}, err
			}
			return agents.SourceDocument{
				ConnectorID:   content.ConnectorID,
				AccountID:     content.AccountID,
				Source:        content.Source,
				EventID:       content.EventID,
				PayloadSHA256: content.PayloadSHA256,
				Kind:          content.Kind,
				Subject:       content.Subject,
				Body:          content.Body,
				OccurredAt:    content.OccurredAt,
				Trust:         content.Trust,
			}, nil
		}
		receipt, err := runtime.ReadGrantedSource(r.Context(), r.PathValue("sessionID"), request.SessionGrantID, r.PathValue("sourceGrantID"), resolve)
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, receipt)
	}
}

func (h *Handler) revokeAgentSourceRead(runtime *agents.Runtime, connectorAPI connectorLifecycleAPI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentSourceReadRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		grant, err := runtime.RevokeSourceRead(r.PathValue("sessionID"), request.SessionGrantID, r.PathValue("sourceGrantID"))
		if err != nil {
			writeAgentRuntimeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, grant)
	}
}

func connectorSourceReference(reference agents.SourceReference) connectors.SourceReference {
	return connectors.SourceReference{
		ConnectorID:   reference.ConnectorID,
		AccountID:     reference.AccountID,
		Source:        reference.Source,
		EventID:       reference.EventID,
		PayloadSHA256: reference.PayloadSHA256,
	}
}

func writeAgentRuntimeResponse(w http.ResponseWriter, session agents.Session, err error) {
	if err != nil {
		writeAgentRuntimeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func writeAgentRuntimeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, agents.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "the exact wake, supported read scope, or required source confirmation is missing")
	case errors.Is(err, agents.ErrWakeNotQueued):
		writeError(w, http.StatusConflict, "the selected wake is no longer queued; refresh Events & Agents before creating a runtime session")
	case errors.Is(err, agents.ErrSessionNotFound):
		writeError(w, http.StatusNotFound, "the runtime session record was not found")
	case errors.Is(err, agents.ErrSessionConflict):
		writeError(w, http.StatusConflict, "the runtime session cannot take that transition; refresh its current state")
	case errors.Is(err, agents.ErrGrantRevoked):
		writeError(w, http.StatusConflict, "the session scope grant is revoked or does not match this session")
	case errors.Is(err, agents.ErrInferenceScopeDenied):
		writeError(w, http.StatusForbidden, "this exact session did not include the local model proposal tool")
	case errors.Is(err, agents.ErrInferenceGrantDenied), errors.Is(err, agents.ErrInferenceRevoked):
		writeError(w, http.StatusConflict, "the one-use local model grant is inactive, revoked, or no longer bound to this session")
	case errors.Is(err, agents.ErrInferenceChanged), errors.Is(err, errAgentRuntimeLocalModelUnavailable):
		writeError(w, http.StatusConflict, "the selected model or exact metadata packet changed; preview it again before granting or proposing")
	case errors.Is(err, agents.ErrInferenceOutputInvalid):
		writeError(w, http.StatusBadGateway, "the local model returned an invalid proposal; no result was retained")
	case errors.Is(err, learning.ErrRuntimeUnavailable):
		writeError(w, http.StatusServiceUnavailable, "the fixed loopback local model runtime is unavailable; no proposal was sent")
	case errors.Is(err, learning.ErrModelNotLocal):
		writeError(w, http.StatusConflict, "the selected model is not an installed local model; review the local model list")
	case errors.Is(err, agents.ErrSessionLimit):
		writeError(w, http.StatusInsufficientStorage, "the bounded agent session store is full; remove an eligible session before continuing")
	case errors.Is(err, agents.ErrRepositoryUnavailable):
		writeError(w, http.StatusServiceUnavailable, "the configured privatepersonal store is unavailable for synthetic agent recovery")
	case errors.Is(err, agents.ErrRepositoryCorrupt):
		writeError(w, http.StatusServiceUnavailable, "stored agent state is invalid; no session was started, and protected-store recovery is required")
	case errors.Is(err, agents.ErrRepositoryConflict):
		writeError(w, http.StatusConflict, "stored agent state changed concurrently; refresh the runtime before retrying")
	case errors.Is(err, agents.ErrSourceReadExpired):
		writeError(w, http.StatusGone, "the exact-source grant expired; review the same event and grant access again")
	case errors.Is(err, agents.ErrSourceReadReplay):
		writeError(w, http.StatusConflict, "the exact-source grant was already used; review and grant the source again")
	case errors.Is(err, agents.ErrSourceReadRevoked):
		writeError(w, http.StatusConflict, "the exact-source grant was revoked before the source read completed")
	case errors.Is(err, agents.ErrSourceReadMismatch):
		writeError(w, http.StatusConflict, "the exact source does not match the selected queued event; refresh the event before granting access")
	case errors.Is(err, agents.ErrSourceReadUnavailable):
		writeError(w, http.StatusConflict, "the exact source is unavailable because connector permission or retained source verification failed; reconnect and review the event")
	case errors.Is(err, agents.ErrSourceReadFailed):
		writeError(w, http.StatusBadGateway, "the synthetic agent could not safely read the exact source; the one-time grant was consumed")
	case errors.Is(err, agents.ErrSourceReadDenied):
		writeError(w, http.StatusConflict, "the running session lacks the source.content context, source.content.read tool, or active exact-source grant; review the exact scope and refresh the agent session")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusRequestTimeout, "the session request was cancelled or expired; no proposal result was retained")
	default:
		writeError(w, http.StatusServiceUnavailable, "the synthetic session runtime is unavailable")
	}
}
