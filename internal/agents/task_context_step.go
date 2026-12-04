package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const (
	taskContextPacketPurpose        = "local-agent-task"
	taskContextReviewOnlyStatus     = "task_context_review_only"
	taskContextReviewOnlyDetail     = "A local task-context proposal is ready for owner review; no action or provider write was executed."
	taskContextExpiredFailureCode   = "task_context_result_expired"
	taskContextExpiredReceiptReason = "grant_expired_after_model_response"
	maxTaskContextStepReceipts      = 2
	maxTaskContextProposalCount     = 5
	maxTaskContextProposalText      = 2048
)

// TaskContextPacketResolver rebuilds the currently authorized task packet for
// one persisted session. Implementations should call the canonical context
// compiler with the owner-selected source and assertion references each time.
// It must not return cached packet bytes after the source or assertion changes.
type TaskContextPacketResolver func(context.Context, string) (agentcontext.ContextPacket, error)

// TaskContextModelProvider provides fresh local model identity and one bounded
// proposal call. Destination is required so callers cannot route this purpose
// to a remote or differently configured endpoint.
type TaskContextModelProvider interface {
	learning.LocalModelProvider
	Destination() string
}

// TaskContextStepReceipt is the durable, redacted checkpoint for one exact
// task-context model step. It contains digests and counts only, never packet,
// source, quote, or model proposal text.
type TaskContextStepReceipt struct {
	Step           int       `json:"step"`
	PacketSHA256   string    `json:"packet_sha256"`
	ScopeSHA256    string    `json:"scope_sha256"`
	ModelName      string    `json:"model_name"`
	ModelDigest    string    `json:"model_digest"`
	Destination    string    `json:"destination"`
	Purpose        string    `json:"purpose"`
	ProposalSHA256 string    `json:"proposal_sha256"`
	ProposalBytes  int       `json:"proposal_bytes"`
	ProposalCount  int       `json:"proposal_count"`
	RejectedCount  int       `json:"rejected_count"`
	ProcessedAt    time.Time `json:"processed_at"`
	WithheldReason string    `json:"withheld_reason,omitempty"`
}

// TaskContextStepProposal is returned only after the exact task packet,
// session scope, model and one-use grant survive post-inference validation and
// the redacted receipt is committed. Batch remains ephemeral and untrusted.
type TaskContextStepProposal struct {
	SessionID    string                 `json:"session_id"`
	PacketSHA256 string                 `json:"packet_sha256"`
	ModelName    string                 `json:"model_name"`
	ModelDigest  string                 `json:"model_digest"`
	Destination  string                 `json:"destination"`
	Purpose      string                 `json:"purpose"`
	Batch        learning.ProposalBatch `json:"batch"`
	Receipt      TaskContextStepReceipt `json:"receipt"`
}

// TaskContextEgressGrantSourceID returns the source binding used by the
// existing F11 task-context consent. The packet digest and model identity are
// separate fields in the same grant record.
func TaskContextEgressGrantSourceID(sessionID string) string {
	if sessionID == "" || strings.TrimSpace(sessionID) != sessionID {
		return ""
	}
	return "task-context:" + sessionID
}

// ProposeTaskContextStep consumes one existing F11 task-context egress grant
// inside the exact resumable F16 session lifecycle. The packet resolver is
// called before inference and again after it; only a redacted receipt is
// checkpointed. Model output is returned for owner review but never persisted.
func (r *Runtime) ProposeTaskContextStep(
	ctx context.Context,
	sessionID, sessionGrantID, egressGrantID, expectedPacketSHA256 string,
	model learning.Model,
	grants *authority.LocalModelGrantStore,
	models TaskContextModelProvider,
	resolve TaskContextPacketResolver,
) (TaskContextStepProposal, error) {
	if r == nil || r.wakes == nil || ctx == nil || grants == nil || models == nil || resolve == nil ||
		sessionID == "" || sessionGrantID == "" || egressGrantID == "" || !validAgentStepDigest(expectedPacketSHA256) ||
		!validAgentStepModel(model) {
		return TaskContextStepProposal{}, ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return TaskContextStepProposal{}, ErrInferenceRevoked
	}
	if models.Destination() != learning.OllamaBaseURL {
		return TaskContextStepProposal{}, ErrInferenceChanged
	}

	approvedSession, err := r.taskContextSessionSnapshot(sessionID, sessionGrantID)
	if err != nil {
		return TaskContextStepProposal{}, err
	}
	packet, err := resolveTaskContextPacket(ctx, resolve, sessionID, expectedPacketSHA256)
	if err != nil {
		if ctx.Err() != nil {
			return TaskContextStepProposal{}, ErrInferenceRevoked
		}
		return TaskContextStepProposal{}, err
	}
	expectedGrant, ok := activeTaskContextEgressGrant(grants, egressGrantID, sessionID, packet, model)
	if !ok {
		return TaskContextStepProposal{}, ErrInferenceGrantDenied
	}
	if !currentTaskContextModel(ctx, models, model) {
		if ctx.Err() != nil {
			return TaskContextStepProposal{}, ErrInferenceRevoked
		}
		return TaskContextStepProposal{}, ErrInferenceChanged
	}
	if !taskContextGrantActive(grants, expectedGrant) {
		return TaskContextStepProposal{}, ErrInferenceGrantDenied
	}
	// Rebuild after model inventory so a source/assertion edit during scanning
	// is rejected before the runtime reserves or sends the step.
	latestPacket, err := resolveTaskContextPacket(ctx, resolve, sessionID, expectedPacketSHA256)
	if err != nil || latestPacket.PayloadJSON != packet.PayloadJSON {
		if ctx.Err() != nil {
			return TaskContextStepProposal{}, ErrInferenceRevoked
		}
		return TaskContextStepProposal{}, ErrInferenceChanged
	}
	packet = latestPacket

	step, stepSession, stepRevision, stepContext, cancel, err := r.beginTaskContextStep(ctx, approvedSession, sessionGrantID, egressGrantID)
	if err != nil {
		return TaskContextStepProposal{}, err
	}
	reserved := true
	committed := false
	defer func() {
		cancel()
		r.mu.Lock()
		if r.inferenceGrantIDs[sessionID] == egressGrantID {
			delete(r.inferenceGrantIDs, sessionID)
			delete(r.cancels, sessionID)
		}
		r.mu.Unlock()
	}()

	abort := func(cause error) (TaskContextStepProposal, error) {
		if reserved && !committed {
			if clearErr := r.clearTaskContextInFlight(sessionID, step); clearErr != nil {
				return TaskContextStepProposal{}, clearErr
			}
			reserved = false
		}
		return TaskContextStepProposal{}, cause
	}

	packet, err = resolveTaskContextPacket(stepContext, resolve, sessionID, expectedPacketSHA256)
	if err != nil || packet.PayloadJSON != latestPacket.PayloadJSON {
		if stepContext.Err() != nil {
			return abort(ErrInferenceRevoked)
		}
		return abort(ErrInferenceChanged)
	}
	if !currentTaskContextModel(stepContext, models, model) {
		if stepContext.Err() != nil {
			return abort(ErrInferenceRevoked)
		}
		return abort(ErrInferenceChanged)
	}
	currentGrant, ok := activeTaskContextEgressGrant(grants, egressGrantID, sessionID, packet, model)
	if !ok || !sameTaskContextGrant(currentGrant, expectedGrant, "granted") {
		return abort(ErrInferenceGrantDenied)
	}

	// Serialize grant consumption with session pause/revocation. This marks the
	// durable step in-flight before the one-use egress grant can authorize I/O.
	r.mu.Lock()
	currentSession, sessionOK := r.sessions[sessionID]
	if stepContext.Err() != nil || !sessionOK || !taskContextStepSessionCurrent(currentSession, stepSession, sessionGrantID, step, stepRevision) || !wakeMatchesSession(r.wakes, currentSession) {
		r.mu.Unlock()
		return abort(ErrInferenceRevoked)
	}
	if !taskContextGrantActive(grants, expectedGrant) || grants.ConsumeActive(expectedGrant) != nil {
		r.mu.Unlock()
		return abort(ErrInferenceGrantDenied)
	}
	r.mu.Unlock()

	if stepContext.Err() != nil {
		return abort(ErrInferenceRevoked)
	}
	batch, err := models.Propose(stepContext, learning.ProposalInput{
		Model: model, Source: []byte(packet.PayloadJSON),
		SourceID: TaskContextEgressGrantSourceID(sessionID), SourceSHA256: packet.PayloadSHA256,
	})
	if err != nil {
		if stepContext.Err() != nil || !taskContextGrantConsumed(grants, expectedGrant) {
			return abort(ErrInferenceRevoked)
		}
		return abort(fmt.Errorf("task-context proposal failed: %w", err))
	}
	if stepContext.Err() != nil || !taskContextGrantConsumed(grants, expectedGrant) {
		return abort(ErrInferenceRevoked)
	}
	validatedBatch, err := normalizeTaskContextProposalBatch(batch, model, []byte(packet.PayloadJSON), TaskContextEgressGrantSourceID(sessionID), packet.PayloadSHA256)
	if err != nil {
		return abort(ErrInferenceOutputInvalid)
	}
	if models.Destination() != learning.OllamaBaseURL || !currentTaskContextModel(stepContext, models, model) {
		if stepContext.Err() != nil {
			return abort(ErrInferenceRevoked)
		}
		return abort(ErrInferenceChanged)
	}
	currentPacket, err := resolveTaskContextPacket(stepContext, resolve, sessionID, expectedPacketSHA256)
	if err != nil || currentPacket.PayloadJSON != packet.PayloadJSON {
		if stepContext.Err() != nil {
			return abort(ErrInferenceRevoked)
		}
		return abort(ErrInferenceChanged)
	}
	if !taskContextGrantConsumed(grants, expectedGrant) || stepContext.Err() != nil {
		return abort(ErrInferenceRevoked)
	}

	proposalJSON, err := json.Marshal(validatedBatch)
	if err != nil {
		return abort(ErrInferenceOutputInvalid)
	}
	processedAt := time.Now().UTC()
	receipt := TaskContextStepReceipt{
		Step: step, PacketSHA256: packet.PayloadSHA256,
		ScopeSHA256: taskContextScopeDigest(stepSession),
		ModelName:   model.Name, ModelDigest: strings.ToLower(model.Digest),
		Destination: learning.OllamaBaseURL, Purpose: authority.TaskContextEgressPurpose,
		ProposalSHA256: agentStepPacketDigest(proposalJSON), ProposalBytes: len(proposalJSON),
		ProposalCount: len(validatedBatch.Candidates), RejectedCount: validatedBatch.Rejected,
		ProcessedAt: processedAt,
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	currentSession, sessionOK = r.sessions[sessionID]
	if stepContext.Err() != nil || !sessionOK || !taskContextStepSessionCurrent(currentSession, stepSession, sessionGrantID, step, stepRevision) ||
		!wakeMatchesSession(r.wakes, currentSession) || !taskContextGrantConsumed(grants, expectedGrant) {
		if sessionOK && currentSession.InFlightStep == step {
			currentSession.InFlightStep = 0
			currentSession.UpdatedAt = processedAt
			if saveErr := r.saveSessionLocked(&currentSession); saveErr != nil {
				return TaskContextStepProposal{}, saveErr
			}
			r.sessions[sessionID] = cloneSession(currentSession)
		}
		reserved = false
		return TaskContextStepProposal{}, ErrInferenceRevoked
	}
	if packet.PayloadSHA256 != expectedPacketSHA256 || !validActiveSessionScope(currentSession, sessionGrantID) {
		currentSession.InFlightStep = 0
		currentSession.UpdatedAt = processedAt
		if saveErr := r.saveSessionLocked(&currentSession); saveErr != nil {
			return TaskContextStepProposal{}, saveErr
		}
		r.sessions[sessionID] = cloneSession(currentSession)
		reserved = false
		return TaskContextStepProposal{}, ErrInferenceChanged
	}

	commitReceipt := func(expired bool) error {
		candidate := cloneSession(currentSession)
		if expired {
			receipt.WithheldReason = taskContextExpiredReceiptReason
			candidate.State = StateFailed
			candidate.FailureCode = taskContextExpiredFailureCode
		} else {
			receipt.WithheldReason = ""
			if step >= 2 {
				candidate.State = StateCompleted
				candidate.Result = &StepResult{Status: taskContextReviewOnlyStatus, Detail: taskContextReviewOnlyDetail}
			}
		}
		candidate.TaskContextReceipts = append(candidate.TaskContextReceipts, receipt)
		candidate.Step = step
		candidate.InFlightStep = 0
		candidate.UpdatedAt = processedAt
		if err := r.saveSessionLocked(&candidate); err != nil {
			return err
		}
		currentSession = candidate
		return nil
	}
	var receiptCommitCalled bool
	commitErr := grants.CommitConsumed(expectedGrant, func() error {
		receiptCommitCalled = true
		return commitReceipt(false)
	})
	if commitErr != nil && !receiptCommitCalled && errors.Is(commitErr, authority.ErrGrantInactive) {
		commitErr = grants.CommitExpiredConsumptionAudit(expectedGrant, func() error {
			receiptCommitCalled = true
			return commitReceipt(true)
		})
		if commitErr == nil {
			r.sessions[sessionID] = cloneSession(currentSession)
			reserved = false
			committed = true
			return TaskContextStepProposal{}, ErrInferenceResultExpired
		}
		if errors.Is(commitErr, authority.ErrGrantInactive) || errors.Is(commitErr, authority.ErrGrantNotFound) {
			commitErr = ErrInferenceRevoked
		}
	}
	if commitErr != nil {
		if errors.Is(commitErr, authority.ErrGrantNotFound) {
			commitErr = ErrInferenceGrantDenied
		}
		if currentSession.InFlightStep == step {
			currentSession.InFlightStep = 0
			currentSession.UpdatedAt = processedAt
			if saveErr := r.saveSessionLocked(&currentSession); saveErr != nil {
				return TaskContextStepProposal{}, saveErr
			}
			r.sessions[sessionID] = cloneSession(currentSession)
		}
		reserved = false
		return TaskContextStepProposal{}, commitErr
	}
	r.sessions[sessionID] = cloneSession(currentSession)
	reserved = false
	committed = true
	return TaskContextStepProposal{
		SessionID: sessionID, PacketSHA256: packet.PayloadSHA256,
		ModelName: model.Name, ModelDigest: strings.ToLower(model.Digest),
		Destination: learning.OllamaBaseURL, Purpose: authority.TaskContextEgressPurpose,
		Batch: validatedBatch, Receipt: receipt,
	}, nil
}

// RevokeTaskContextInference revokes the exact F11 egress grant and cancels a
// matching in-flight task step. It cannot revoke a grant for another session.
func (r *Runtime) RevokeTaskContextInference(sessionID, sessionGrantID, egressGrantID string, grants *authority.LocalModelGrantStore) (authority.LocalModelGrant, error) {
	if r == nil || grants == nil || sessionID == "" || sessionGrantID == "" || egressGrantID == "" {
		return authority.LocalModelGrant{}, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessions[sessionID]
	if !ok {
		return authority.LocalModelGrant{}, ErrSessionNotFound
	}
	if session.Grant.ID != sessionGrantID || session.Grant.State != GrantActive {
		return authority.LocalModelGrant{}, ErrGrantRevoked
	}
	grant, found := findLocalModelGrant(grants, egressGrantID)
	if !found || grant.SourceID != TaskContextEgressGrantSourceID(sessionID) || grant.Purpose != authority.TaskContextEgressPurpose || grant.Destination != learning.OllamaBaseURL {
		return authority.LocalModelGrant{}, ErrInferenceGrantDenied
	}
	revoked, err := grants.Revoke(egressGrantID)
	if err != nil {
		return authority.LocalModelGrant{}, ErrInferenceGrantDenied
	}
	if r.inferenceGrantIDs[sessionID] == egressGrantID {
		if cancel := r.cancels[sessionID]; cancel != nil {
			cancel()
		}
	}
	return revoked, nil
}

func (r *Runtime) taskContextSessionSnapshot(sessionID, sessionGrantID string) (Session, error) {
	r.mu.RLock()
	session, ok := r.sessions[sessionID]
	if !ok {
		r.mu.RUnlock()
		return Session{}, ErrSessionNotFound
	}
	session = cloneSession(session)
	active := session.Grant.ID == sessionGrantID && validActiveSessionScope(session, sessionGrantID) &&
		session.State == StateRunning && session.InFlightStep == 0 && len(session.TaskContextReceipts) < maxTaskContextStepReceipts &&
		contains(session.ContextScope, ScopeSourceContent) && contains(session.ToolScope, ToolWakeStatusRead) &&
		contains(session.ToolScope, ToolSourceContentRead) && r.cancels[sessionID] == nil
	r.mu.RUnlock()
	if !active {
		if session.Grant.ID != sessionGrantID || session.Grant.State != GrantActive {
			return Session{}, ErrGrantRevoked
		}
		return Session{}, ErrInferenceScopeDenied
	}
	if !wakeMatchesSession(r.wakes, session) {
		return Session{}, ErrWakeNotQueued
	}
	return session, nil
}

func (r *Runtime) beginTaskContextStep(ctx context.Context, approved Session, sessionGrantID, egressGrantID string) (int, Session, uint64, context.Context, context.CancelFunc, error) {
	if err := ctx.Err(); err != nil {
		return 0, Session{}, 0, nil, nil, ErrInferenceRevoked
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessions[approved.ID]
	if !ok {
		return 0, Session{}, 0, nil, nil, ErrSessionNotFound
	}
	if !sameTaskContextSession(session, approved, sessionGrantID) || session.InFlightStep != 0 || r.cancels[session.ID] != nil || !wakeMatchesSession(r.wakes, session) {
		return 0, Session{}, 0, nil, nil, ErrSessionConflict
	}
	step := session.Step + 1
	if step < 1 || step > 2 {
		return 0, Session{}, 0, nil, nil, ErrSessionConflict
	}
	session.InFlightStep = step
	session.UpdatedAt = time.Now().UTC()
	if err := r.saveSessionLocked(&session); err != nil {
		return 0, Session{}, 0, nil, nil, err
	}
	r.sessions[session.ID] = cloneSession(session)
	stepContext, cancel := context.WithCancel(ctx)
	r.cancels[session.ID] = cancel
	r.inferenceGrantIDs[session.ID] = egressGrantID
	return step, cloneSession(session), session.PersistenceRevision, stepContext, cancel, nil
}

func (r *Runtime) clearTaskContextInFlight(sessionID string, step int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	if session.InFlightStep != step {
		return nil
	}
	session.InFlightStep = 0
	session.UpdatedAt = time.Now().UTC()
	if err := r.saveSessionLocked(&session); err != nil {
		return err
	}
	r.sessions[sessionID] = cloneSession(session)
	return nil
}

func taskContextSessionScope(session Session) bool {
	return validActiveSessionScope(session, session.Grant.ID) &&
		contains(session.ContextScope, ScopeWakeReference) && contains(session.ContextScope, ScopeSourceContent) &&
		contains(session.ToolScope, ToolWakeStatusRead) && contains(session.ToolScope, ToolSourceContentRead)
}

func sameTaskContextSession(current, approved Session, sessionGrantID string) bool {
	return current.ID == approved.ID && current.WakeID == approved.WakeID && current.EventID == approved.EventID &&
		current.AgentID == approved.AgentID && current.Step == approved.Step && current.State == StateRunning &&
		current.Grant.ID == sessionGrantID && current.Grant.State == GrantActive && taskContextSessionScope(current) &&
		equalStrings(current.ContextScope, approved.ContextScope) && equalStrings(current.ToolScope, approved.ToolScope) &&
		equalStrings(current.Grant.ContextScope, approved.Grant.ContextScope) && equalStrings(current.Grant.ToolScope, approved.Grant.ToolScope) &&
		taskContextScopeDigest(current) == taskContextScopeDigest(approved) &&
		len(current.TaskContextReceipts) == len(approved.TaskContextReceipts)
}

func taskContextStepSessionCurrent(current, approved Session, sessionGrantID string, step int, persistenceRevision uint64) bool {
	return sameTaskContextSession(current, approved, sessionGrantID) && current.InFlightStep == step &&
		current.PersistenceRevision == persistenceRevision
}

func wakeMatchesSession(wakes WakeCatalog, session Session) bool {
	if wakes == nil {
		return false
	}
	wake, ok := findQueuedWake(wakes.RuntimeSnapshot(), session.WakeID)
	return ok && wake.EventID == session.EventID && wake.AgentID == session.AgentID
}

func resolveTaskContextPacket(ctx context.Context, resolve TaskContextPacketResolver, sessionID, expectedDigest string) (agentcontext.ContextPacket, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.ContextPacket{}, ErrInferenceRevoked
	}
	packet, err := resolve(ctx, sessionID)
	if err != nil || !validTaskContextPacket(packet) || !strings.EqualFold(packet.PayloadSHA256, expectedDigest) {
		return agentcontext.ContextPacket{}, ErrInferenceChanged
	}
	return packet, nil
}

func validTaskContextPacket(packet agentcontext.ContextPacket) bool {
	if packet.SchemaVersion != agentcontext.ContextPacketSchemaVersion || packet.Purpose != taskContextPacketPurpose ||
		packet.PayloadBytes <= 0 || packet.PayloadBytes > learning.MaxLocalAnalysisBytes || packet.PayloadBytes != len(packet.PayloadJSON) ||
		!validAgentStepDigest(packet.PayloadSHA256) || strings.ToLower(packet.PayloadSHA256) != packet.PayloadSHA256 ||
		!json.Valid([]byte(packet.PayloadJSON)) || len(packet.IncludedSourceIDs)+len(packet.IncludedAssertionIDs) == 0 {
		return false
	}
	digest := sha256.Sum256([]byte(packet.PayloadJSON))
	if hex.EncodeToString(digest[:]) != packet.PayloadSHA256 {
		return false
	}
	var payload struct {
		SchemaVersion string `json:"schema_version"`
		Purpose       string `json:"purpose"`
		Sources       []struct {
			ID string `json:"source_id"`
		} `json:"sources"`
		Assertions []struct {
			ID string `json:"assertion_id"`
		} `json:"assertions"`
	}
	if err := json.Unmarshal([]byte(packet.PayloadJSON), &payload); err != nil || payload.SchemaVersion != packet.SchemaVersion || payload.Purpose != packet.Purpose {
		return false
	}
	sourceIDs := make([]string, 0, len(payload.Sources))
	for _, source := range payload.Sources {
		if source.ID == "" {
			return false
		}
		sourceIDs = append(sourceIDs, source.ID)
	}
	assertionIDs := make([]string, 0, len(payload.Assertions))
	for _, assertion := range payload.Assertions {
		if assertion.ID == "" {
			return false
		}
		assertionIDs = append(assertionIDs, assertion.ID)
	}
	return equalSortedStrings(sourceIDs, packet.IncludedSourceIDs) && equalSortedStrings(assertionIDs, packet.IncludedAssertionIDs)
}

func equalSortedStrings(left, right []string) bool {
	left = append([]string(nil), left...)
	right = append([]string(nil), right...)
	sort.Strings(left)
	sort.Strings(right)
	return equalStrings(left, right)
}

func taskContextScopeDigest(session Session) string {
	encoded, _ := json.Marshal(struct {
		ContextScope []string `json:"context_scope"`
		ToolScope    []string `json:"tool_scope"`
	}{ContextScope: session.ContextScope, ToolScope: session.ToolScope})
	return agentStepPacketDigest(encoded)
}

func validTaskContextStepReceipts(receipts []TaskContextStepReceipt, session Session) bool {
	if len(receipts) > maxTaskContextStepReceipts {
		return false
	}
	previousStep := 0
	for _, receipt := range receipts {
		if receipt.Step <= previousStep || receipt.Step > session.Step || receipt.Step > 2 ||
			!validAgentStepDigest(receipt.PacketSHA256) || !lowerHex(receipt.PacketSHA256) ||
			!validAgentStepDigest(receipt.ScopeSHA256) || !lowerHex(receipt.ScopeSHA256) || receipt.ScopeSHA256 != taskContextScopeDigest(session) ||
			receipt.ModelName == "" || !validAgentStepDigest(receipt.ModelDigest) || !lowerHex(receipt.ModelDigest) ||
			receipt.Destination != learning.OllamaBaseURL || receipt.Purpose != authority.TaskContextEgressPurpose ||
			!validAgentStepDigest(receipt.ProposalSHA256) || !lowerHex(receipt.ProposalSHA256) || receipt.ProposalBytes <= 0 ||
			receipt.ProposalCount < 0 || receipt.ProposalCount > maxTaskContextProposalCount ||
			receipt.RejectedCount < 0 || receipt.RejectedCount > maxTaskContextProposalCount || receipt.ProcessedAt.IsZero() ||
			(receipt.WithheldReason != "" && receipt.WithheldReason != taskContextExpiredReceiptReason) {
			return false
		}
		previousStep = receipt.Step
	}
	return true
}

func validTaskContextReviewOnlyResult(session Session, result StepResult) bool {
	if session.State != StateCompleted || session.Step != 2 || result.Status != taskContextReviewOnlyStatus || result.Detail != taskContextReviewOnlyDetail {
		return false
	}
	for _, receipt := range session.TaskContextReceipts {
		if receipt.Step == 2 {
			return true
		}
	}
	return false
}

func activeTaskContextEgressGrant(grants *authority.LocalModelGrantStore, grantID, sessionID string, packet agentcontext.ContextPacket, model learning.Model) (authority.LocalModelGrant, bool) {
	if grants == nil {
		return authority.LocalModelGrant{}, false
	}
	grant, active := grants.Active(grantID)
	return grant, active && sameTaskContextGrant(grant, authority.LocalModelGrant{
		ID: grantID, SourceID: TaskContextEgressGrantSourceID(sessionID), SourceSHA256: packet.PayloadSHA256,
		ModelName: model.Name, ModelDigest: strings.ToLower(model.Digest), Destination: learning.OllamaBaseURL,
		Purpose: authority.TaskContextEgressPurpose, GrantedAt: grant.GrantedAt, ExpiresAt: grant.ExpiresAt,
	}, "granted")
}

func sameTaskContextGrant(current, expected authority.LocalModelGrant, status string) bool {
	return current.ID != "" && current.ID == expected.ID && current.SourceID == expected.SourceID &&
		strings.EqualFold(current.SourceSHA256, expected.SourceSHA256) && current.ModelName == expected.ModelName &&
		strings.EqualFold(current.ModelDigest, expected.ModelDigest) && current.Destination == expected.Destination &&
		current.Purpose == authority.TaskContextEgressPurpose && current.Status == status && current.RevokedAt == nil &&
		current.GrantedAt.Equal(expected.GrantedAt) && current.ExpiresAt.Equal(expected.ExpiresAt)
}

func taskContextGrantActive(grants *authority.LocalModelGrantStore, expected authority.LocalModelGrant) bool {
	if grants == nil {
		return false
	}
	current, active := grants.Active(expected.ID)
	return active && sameTaskContextGrant(current, expected, "granted") && current.ConsumedAt == nil
}

func taskContextGrantConsumed(grants *authority.LocalModelGrantStore, expected authority.LocalModelGrant) bool {
	current, found := findLocalModelGrant(grants, expected.ID)
	return found && sameTaskContextGrant(current, expected, "consumed") && current.ConsumedAt != nil
}

func currentTaskContextModel(ctx context.Context, models TaskContextModelProvider, expected learning.Model) bool {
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

func normalizeTaskContextProposalBatch(batch learning.ProposalBatch, model learning.Model, packet []byte, sourceID, sourceDigest string) (learning.ProposalBatch, error) {
	if batch.ModelName != model.Name || batch.Rejected < 0 || batch.Rejected > maxTaskContextProposalCount || len(batch.Candidates) > maxTaskContextProposalCount {
		return learning.ProposalBatch{}, ErrInferenceOutputInvalid
	}
	validated := learning.ProposalBatch{ModelName: model.Name, Rejected: batch.Rejected, Candidates: make([]learning.Proposal, 0, len(batch.Candidates))}
	for _, candidate := range batch.Candidates {
		if candidate.SourceID != sourceID || !strings.EqualFold(candidate.SourceSHA256, sourceDigest) ||
			candidate.ModelName != model.Name || !strings.EqualFold(candidate.ModelDigest, model.Digest) ||
			candidate.Status != "untrusted_proposal" ||
			!safeTaskContextText(candidate.Predicate, 120) || !safeTaskContextText(candidate.Value, 1000) ||
			!safeTaskContextText(candidate.Quote, maxTaskContextProposalText) || candidate.StartByte < 0 || candidate.EndByte <= candidate.StartByte ||
			candidate.EndByte > len(packet) || !bytes.Equal(packet[candidate.StartByte:candidate.EndByte], []byte(candidate.Quote)) ||
			bytes.Count(packet, []byte(candidate.Quote)) != 1 {
			return learning.ProposalBatch{}, ErrInferenceOutputInvalid
		}
		candidate.SourceSHA256 = sourceDigest
		candidate.ModelDigest = strings.ToLower(model.Digest)
		candidate.ValueCheckStatus = learning.CheckProposalValueMarkersInSource(candidate.Value, candidate.Quote, packet, candidate.StartByte, candidate.EndByte)
		validated.Candidates = append(validated.Candidates, candidate)
	}
	return validated, nil
}

func safeTaskContextText(value string, maxBytes int) bool {
	if value == "" || len(value) > maxBytes || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) && character != '\n' && character != '\t' {
			return false
		}
	}
	return true
}
