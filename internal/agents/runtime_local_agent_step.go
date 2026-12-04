package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const maxAgentStepProposalBytes = 12 << 10

// LocalAgentStepPacket contains only runtime references, exact approved scopes,
// and event metadata allowed by the session's metadata context/tool pair.
// Event subject, body, external ID, and source content are never included.
type LocalAgentStepPacket struct {
	Schema        string   `json:"schema"`
	SessionID     string   `json:"session_id"`
	WakeID        string   `json:"wake_id"`
	EventID       string   `json:"event_id"`
	AgentID       string   `json:"agent_id"`
	Step          int      `json:"step"`
	ContextScope  []string `json:"context_scope"`
	ToolScope     []string `json:"tool_scope"`
	EventKind     string   `json:"event_kind,omitempty"`
	EventSource   string   `json:"event_source,omitempty"`
	PayloadSHA256 string   `json:"payload_sha256,omitempty"`
}

// LocalAgentStepPreview is an exact, owner-reviewable metadata packet. It is
// generated on demand and never persisted with the runtime session.
type LocalAgentStepPreview struct {
	Packet       LocalAgentStepPacket `json:"packet"`
	PacketJSON   string               `json:"packet_json"`
	PacketSHA256 string               `json:"packet_sha256"`
	PacketBytes  int                  `json:"packet_bytes"`
	Purpose      string               `json:"purpose"`
	Destination  string               `json:"destination"`
}

// LocalAgentStepProposal is an ephemeral, untrusted model response. It is not
// stored in Session and does not advance the deterministic runtime checkpoint.
type LocalAgentStepProposal struct {
	Status       string    `json:"status"`
	SessionID    string    `json:"session_id"`
	WakeID       string    `json:"wake_id"`
	EventID      string    `json:"event_id"`
	PacketSHA256 string    `json:"packet_sha256"`
	ModelName    string    `json:"model_name"`
	ModelDigest  string    `json:"model_digest"`
	Purpose      string    `json:"purpose"`
	Destination  string    `json:"destination"`
	Text         string    `json:"text"`
	ProposedAt   time.Time `json:"proposed_at"`
}

// LocalAgentStepGrantSourceID returns the opaque source binding used by the
// existing local model grant store. It binds one exact runtime session grant
// and event without exposing those identifiers in the grant record.
func LocalAgentStepGrantSourceID(sessionID, sessionGrantID, eventID string) string {
	if sessionID == "" || sessionGrantID == "" || eventID == "" {
		return ""
	}
	input := sessionID + "\x00" + sessionGrantID + "\x00" + eventID
	digest := sha256.Sum256([]byte(input))
	return "agent-runtime:" + hex.EncodeToString(digest[:])
}

// PreviewLocalAgentStep builds the exact metadata-only context available to a
// running session that explicitly includes the local proposal tool.
func (r *Runtime) PreviewLocalAgentStep(sessionID, sessionGrantID string) (LocalAgentStepPreview, error) {
	if r == nil || r.wakes == nil {
		return LocalAgentStepPreview{}, ErrInvalidRequest
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, packet, encoded, err := r.localAgentStepPacketLocked(sessionID, sessionGrantID)
	if err != nil {
		return LocalAgentStepPreview{}, err
	}
	digest := sha256.Sum256(encoded)
	return LocalAgentStepPreview{
		Packet:       packet,
		PacketJSON:   string(encoded),
		PacketSHA256: hex.EncodeToString(digest[:]),
		PacketBytes:  len(encoded),
		Purpose:      authority.AgentRuntimeProposalPurpose,
		Destination:  learning.OllamaBaseURL,
	}, nil
}

// ProposeLocalAgentStep consumes one existing purpose-bound local model grant,
// invokes the injected local model provider, and returns output only if the
// session, queued wake, packet, model, and grant remain current. No result is
// added to the session checkpoint.
func (r *Runtime) ProposeLocalAgentStep(
	ctx context.Context,
	sessionID, sessionGrantID, inferenceGrantID, expectedPacketSHA256 string,
	model learning.Model,
	grants *authority.LocalModelGrantStore,
	models learning.AgentStepModelProvider,
) (LocalAgentStepProposal, error) {
	if r == nil || r.wakes == nil || ctx == nil || grants == nil || models == nil ||
		sessionID == "" || sessionGrantID == "" || inferenceGrantID == "" || !validAgentStepDigest(expectedPacketSHA256) {
		return LocalAgentStepProposal{}, ErrInvalidRequest
	}
	if !validAgentStepModel(model) || models.Destination() != learning.OllamaBaseURL {
		return LocalAgentStepProposal{}, ErrInferenceChanged
	}
	preview, err := r.PreviewLocalAgentStep(sessionID, sessionGrantID)
	if err != nil {
		return LocalAgentStepProposal{}, err
	}
	if !strings.EqualFold(preview.PacketSHA256, expectedPacketSHA256) {
		return LocalAgentStepProposal{}, ErrInferenceChanged
	}
	expectedGrant, ok := activeLocalAgentStepGrant(grants, inferenceGrantID, preview, sessionID, sessionGrantID, model)
	if !ok {
		return LocalAgentStepProposal{}, ErrInferenceGrantDenied
	}

	text, err := r.runLocalAgentStep(ctx, sessionID, sessionGrantID, inferenceGrantID, preview, func(stepContext context.Context, packet []byte) (string, error) {
		if err := stepContext.Err(); err != nil {
			return "", err
		}
		if !localAgentStepGrantActive(grants, expectedGrant) {
			return "", ErrInferenceRevoked
		}
		if models.Destination() != learning.OllamaBaseURL || !currentAgentStepModel(stepContext, models, model) {
			return "", ErrInferenceChanged
		}
		// A catalog scan may block while the wake or its exact metadata changes.
		// Recheck the packet before consuming consent or dispatching inference.
		currentPreview, err := r.PreviewLocalAgentStep(sessionID, sessionGrantID)
		if err != nil {
			return "", err
		}
		if currentPreview.PacketSHA256 != preview.PacketSHA256 || !bytes.Equal([]byte(currentPreview.PacketJSON), packet) {
			return "", ErrInferenceChanged
		}
		latestGrant, ok := activeLocalAgentStepGrant(grants, inferenceGrantID, preview, sessionID, sessionGrantID, model)
		if !ok || latestGrant.ID != expectedGrant.ID {
			return "", ErrInferenceRevoked
		}
		if err := grants.ConsumeActive(latestGrant); err != nil {
			return "", ErrInferenceGrantDenied
		}
		if err := stepContext.Err(); err != nil {
			return "", err
		}
		proposal, err := models.ProposeAgentStep(stepContext, model, packet, preview.PacketSHA256)
		if err != nil {
			return "", err
		}
		if stepContext.Err() != nil || !localAgentStepGrantConsumed(grants, expectedGrant) {
			return "", ErrInferenceRevoked
		}
		if models.Destination() != learning.OllamaBaseURL || !currentAgentStepModel(stepContext, models, model) {
			return "", ErrInferenceChanged
		}
		return proposal, nil
	}, func() bool {
		return localAgentStepGrantConsumed(grants, expectedGrant)
	})
	if err != nil {
		return LocalAgentStepProposal{}, err
	}
	return LocalAgentStepProposal{
		Status:       "untrusted_proposal",
		SessionID:    preview.Packet.SessionID,
		WakeID:       preview.Packet.WakeID,
		EventID:      preview.Packet.EventID,
		PacketSHA256: preview.PacketSHA256,
		ModelName:    model.Name,
		ModelDigest:  strings.ToLower(model.Digest),
		Purpose:      preview.Purpose,
		Destination:  preview.Destination,
		Text:         text,
		ProposedAt:   time.Now().UTC(),
	}, nil
}

// RevokeLocalAgentStepInference revokes the existing model grant and cancels
// any in-flight call using that exact grant. It does not alter the session.
func (r *Runtime) RevokeLocalAgentStepInference(sessionID, sessionGrantID, inferenceGrantID string, grants *authority.LocalModelGrantStore) (authority.LocalModelGrant, error) {
	if r == nil || grants == nil || sessionID == "" || sessionGrantID == "" || inferenceGrantID == "" {
		return authority.LocalModelGrant{}, ErrInvalidRequest
	}
	// Serialize revocation against the final result check in runLocalAgentStep.
	// That gives the response boundary a clear order: either it is returned
	// before revocation, or the revoked grant is observed and output discarded.
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessions[sessionID]
	if !ok {
		return authority.LocalModelGrant{}, ErrSessionNotFound
	}
	if session.Grant.ID != sessionGrantID || sessionGrantID == "" {
		return authority.LocalModelGrant{}, ErrGrantRevoked
	}
	expectedSourceID := LocalAgentStepGrantSourceID(session.ID, sessionGrantID, session.EventID)
	grant, found := findLocalModelGrant(grants, inferenceGrantID)
	if !found || grant.SourceID != expectedSourceID || grant.Purpose != authority.AgentRuntimeProposalPurpose {
		return authority.LocalModelGrant{}, ErrInferenceGrantDenied
	}
	revoked, err := grants.Revoke(inferenceGrantID)
	if err != nil {
		return authority.LocalModelGrant{}, ErrInferenceGrantDenied
	}
	if r.inferenceGrantIDs[sessionID] == inferenceGrantID {
		if cancel := r.cancels[sessionID]; cancel != nil {
			cancel()
		}
	}
	return revoked, nil
}

func (r *Runtime) runLocalAgentStep(
	ctx context.Context,
	sessionID, sessionGrantID, inferenceGrantID string,
	preview LocalAgentStepPreview,
	infer func(context.Context, []byte) (string, error),
	stillAuthorized func() bool,
) (string, error) {
	r.mu.Lock()
	_, _, encoded, err := r.localAgentStepPacketLocked(sessionID, sessionGrantID)
	if err != nil {
		r.mu.Unlock()
		return "", err
	}
	if !strings.EqualFold(agentStepPacketDigest(encoded), preview.PacketSHA256) || !bytes.Equal(encoded, []byte(preview.PacketJSON)) {
		r.mu.Unlock()
		return "", ErrInferenceChanged
	}
	if r.cancels[sessionID] != nil {
		r.mu.Unlock()
		return "", ErrSessionConflict
	}
	stepContext, cancel := context.WithCancel(ctx)
	r.cancels[sessionID] = cancel
	r.inferenceGrantIDs[sessionID] = inferenceGrantID
	r.mu.Unlock()

	defer func() {
		cancel()
		r.mu.Lock()
		if r.inferenceGrantIDs[sessionID] == inferenceGrantID {
			delete(r.inferenceGrantIDs, sessionID)
			delete(r.cancels, sessionID)
		}
		r.mu.Unlock()
	}()

	proposal, err := infer(stepContext, append([]byte(nil), encoded...))
	if err != nil {
		if stepContext.Err() != nil {
			return "", ErrInferenceRevoked
		}
		return "", err
	}
	if stepContext.Err() != nil {
		return "", ErrInferenceRevoked
	}
	if !validLocalAgentStepProposal(proposal) {
		return "", ErrInferenceOutputInvalid
	}

	r.mu.RLock()
	defer r.mu.RUnlock()
	currentSession, _, currentEncoded, err := r.localAgentStepPacketLocked(sessionID, sessionGrantID)
	if err != nil {
		return "", err
	}
	if currentSession.State != StateRunning || currentSession.Grant.State != GrantActive ||
		r.inferenceGrantIDs[sessionID] != inferenceGrantID ||
		!strings.EqualFold(agentStepPacketDigest(currentEncoded), preview.PacketSHA256) ||
		!bytes.Equal(currentEncoded, encoded) {
		return "", ErrInferenceChanged
	}
	if stillAuthorized == nil || !stillAuthorized() || stepContext.Err() != nil {
		return "", ErrInferenceRevoked
	}
	return strings.TrimSpace(proposal), nil
}

func (r *Runtime) localAgentStepPacketLocked(sessionID, sessionGrantID string) (Session, LocalAgentStepPacket, []byte, error) {
	session, ok := r.sessions[sessionID]
	if !ok {
		return Session{}, LocalAgentStepPacket{}, nil, ErrSessionNotFound
	}
	if session.Grant.ID != sessionGrantID || sessionGrantID == "" || session.Grant.State != GrantActive {
		return Session{}, LocalAgentStepPacket{}, nil, ErrGrantRevoked
	}
	if session.State != StateRunning || session.InFlightStep != 0 {
		return Session{}, LocalAgentStepPacket{}, nil, ErrSessionConflict
	}
	if !contains(session.ToolScope, ToolLocalProposal) {
		return Session{}, LocalAgentStepPacket{}, nil, ErrInferenceScopeDenied
	}
	snapshot := r.wakes.RuntimeSnapshot()
	wake, ok := findQueuedWake(snapshot, session.WakeID)
	if !ok || wake.EventID != session.EventID || wake.AgentID != session.AgentID {
		return Session{}, LocalAgentStepPacket{}, nil, ErrWakeNotQueued
	}
	packet := LocalAgentStepPacket{
		Schema:       "bhg.agent-runtime.context.v1",
		SessionID:    session.ID,
		WakeID:       session.WakeID,
		EventID:      session.EventID,
		AgentID:      session.AgentID,
		Step:         session.Step + 1,
		ContextScope: append([]string(nil), session.ContextScope...),
		ToolScope:    append([]string(nil), session.ToolScope...),
	}
	if contains(session.ContextScope, ScopeEventMetadata) && contains(session.ToolScope, ToolEventMetadataRead) {
		metadata, exists := uniqueEventMetadata(snapshot, wake.EventID)
		if !exists || metadata.Kind == "" || metadata.Source == "" || len(metadata.PayloadHash) != 64 || !lowerHex(metadata.PayloadHash) {
			return Session{}, LocalAgentStepPacket{}, nil, ErrWakeNotQueued
		}
		packet.EventKind = metadata.Kind
		packet.EventSource = metadata.Source
		packet.PayloadSHA256 = metadata.PayloadHash
	}
	encoded, err := json.Marshal(packet)
	if err != nil {
		return Session{}, LocalAgentStepPacket{}, nil, errors.Join(ErrInvalidRequest, err)
	}
	if len(encoded) == 0 || len(encoded) > learning.MaxLocalAnalysisBytes {
		return Session{}, LocalAgentStepPacket{}, nil, ErrInvalidRequest
	}
	return cloneSession(session), packet, encoded, nil
}

func activeLocalAgentStepGrant(grants *authority.LocalModelGrantStore, grantID string, preview LocalAgentStepPreview, sessionID, sessionGrantID string, model learning.Model) (authority.LocalModelGrant, bool) {
	grant, active := grants.Active(grantID)
	return grant, active && localAgentStepGrantMatches(grant, preview, sessionID, sessionGrantID, model, "granted")
}

func localAgentStepGrantMatches(grant authority.LocalModelGrant, preview LocalAgentStepPreview, sessionID, sessionGrantID string, model learning.Model, status string) bool {
	return grant.ID != "" && grant.Status == status && grant.RevokedAt == nil &&
		grant.SourceID == LocalAgentStepGrantSourceID(sessionID, sessionGrantID, preview.Packet.EventID) &&
		strings.EqualFold(grant.SourceSHA256, preview.PacketSHA256) && grant.ModelName == model.Name &&
		strings.EqualFold(grant.ModelDigest, model.Digest) && grant.Destination == learning.OllamaBaseURL &&
		grant.Purpose == authority.AgentRuntimeProposalPurpose
}

func localAgentStepGrantActive(grants *authority.LocalModelGrantStore, expected authority.LocalModelGrant) bool {
	current, active := grants.Active(expected.ID)
	return active && current.Status == "granted" && current.ID == expected.ID &&
		current.SourceID == expected.SourceID && current.SourceSHA256 == expected.SourceSHA256 &&
		current.ModelName == expected.ModelName && current.ModelDigest == expected.ModelDigest &&
		current.Destination == expected.Destination && current.Purpose == expected.Purpose &&
		current.GrantedAt.Equal(expected.GrantedAt) && current.ExpiresAt.Equal(expected.ExpiresAt) &&
		current.RevokedAt == nil && current.ConsumedAt == nil
}

func localAgentStepGrantConsumed(grants *authority.LocalModelGrantStore, expected authority.LocalModelGrant) bool {
	current, found := findLocalModelGrant(grants, expected.ID)
	return found && current.Status == "consumed" && current.ConsumedAt != nil && current.RevokedAt == nil &&
		current.SourceID == expected.SourceID && current.SourceSHA256 == expected.SourceSHA256 &&
		current.ModelName == expected.ModelName && current.ModelDigest == expected.ModelDigest &&
		current.Destination == expected.Destination && current.Purpose == expected.Purpose
}

func findLocalModelGrant(grants *authority.LocalModelGrantStore, grantID string) (authority.LocalModelGrant, bool) {
	if grants == nil || grantID == "" {
		return authority.LocalModelGrant{}, false
	}
	for _, grant := range grants.Overview() {
		if grant.ID == grantID {
			return grant, true
		}
	}
	return authority.LocalModelGrant{}, false
}

func currentAgentStepModel(ctx context.Context, models learning.AgentStepModelProvider, expected learning.Model) bool {
	if ctx == nil || models == nil || models.Destination() != learning.OllamaBaseURL {
		return false
	}
	catalog, err := models.Scan(ctx)
	if err != nil || !catalog.Available || catalog.Runtime != "ollama-local" || catalog.ScannedAt.IsZero() {
		return false
	}
	now := time.Now().UTC()
	if catalog.ScannedAt.After(now.Add(5*time.Second)) || now.Sub(catalog.ScannedAt) > 10*time.Second {
		return false
	}
	matches := 0
	for _, model := range catalog.Models {
		if model.Name == expected.Name && strings.EqualFold(model.Digest, expected.Digest) && model.SizeBytes == expected.SizeBytes {
			matches++
		}
	}
	return matches == 1
}

func validAgentStepModel(model learning.Model) bool {
	if model.Name == "" || model.SizeBytes <= 0 || strings.Contains(strings.ToLower(model.Name), ":cloud") || len(model.Digest) != 64 {
		return false
	}
	return lowerHex(strings.ToLower(model.Digest))
}

func validAgentStepDigest(value string) bool {
	return len(value) == 64 && lowerHex(strings.ToLower(value))
}

func agentStepPacketDigest(packet []byte) string {
	digest := sha256.Sum256(packet)
	return hex.EncodeToString(digest[:])
}

func validLocalAgentStepProposal(value string) bool {
	if value == "" || len(value) > maxAgentStepProposalBytes || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) && character != '\n' && character != '\t' {
			return false
		}
	}
	return strings.TrimSpace(value) != ""
}
