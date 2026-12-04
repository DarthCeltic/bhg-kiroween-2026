package agents

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const (
	// StateQueued means the session is created but has not started.
	StateQueued = "queued"
	// StateRunning means one scoped session can run a bounded adapter step.
	StateRunning = "running"
	// StatePaused means the owner paused the session between bounded steps.
	StatePaused = "paused"
	// StateCompleted means the synthetic review steps finished.
	StateCompleted = "completed"
	// StateFailed means an adapter step failed without retaining its output.
	StateFailed = "failed"
	// StateCancelled means cancellation or grant revocation stopped the session.
	StateCancelled = "cancelled"

	// GrantActive means the exact session scope remains approved in this process.
	GrantActive = "active"
	// GrantRevoked means the exact session scope cannot authorize another step.
	GrantRevoked = "revoked"

	// ScopeWakeReference permits only the session's wake/event/profile references.
	ScopeWakeReference = "wake.reference"
	// ScopeEventMetadata permits the event kind, source, and payload digest.
	ScopeEventMetadata = "event.metadata"
	// ScopeSourceContent is a ceiling for the separate exact-source read path;
	// it neither exposes content to a step nor replaces one-time owner consent.
	ScopeSourceContent = "source.content"

	// ToolWakeStatusRead permits a read of session and wake status.
	ToolWakeStatusRead = "wake.status.read"
	// ToolEventMetadataRead permits a read of explicitly granted event metadata.
	ToolEventMetadataRead = "event.metadata.read"
	// ToolSourceContentRead permits requesting a one-use exact-source grant;
	// the tool scope alone does not grant or consume one.
	ToolSourceContentRead = "source.content.read"
	// GmailSourceConnectorID identifies the separately protected Gmail source
	// adapter. Its public account ID is only a stable label, never an account
	// fingerprint.
	GmailSourceConnectorID = "google_gmail"
	// GmailSourceReferenceSource is the metadata-only wake source for Gmail.
	GmailSourceReferenceSource = "gmail.connector"
	// GmailOwnerAccountID is the non-identifying renderer-facing Gmail account
	// label used by exact-source grants.
	GmailOwnerAccountID = "gmail-current-owner-account"
	// MaxSourceReadPassageBytes bounds the exact Gmail passage sent to a source
	// consumer after owner confirmation.
	MaxSourceReadPassageBytes = 4 << 10
	// ToolLocalProposal permits requesting a separately consented local model
	// proposal; the tool scope alone never grants inference consent.
	ToolLocalProposal = "local.model.propose"

	// SessionRetention declares that records last only until process exit.
	SessionRetention = "process_session_only"
	// SessionRecovery declares that records are not restored after restart.
	SessionRecovery = "not_recovered_after_restart"
	// PersistentSessionRetention describes the synthetic private-store candidate.
	PersistentSessionRetention = "privatepersonal_candidate_unqualified"
	// PersistentSessionRecovery describes restart reconstruction in that candidate.
	PersistentSessionRecovery = "restart_recovery_candidate_unqualified"
	// PersistentSessionQualification keeps product-store qualification explicit.
	PersistentSessionQualification = "synthetic_only_unqualified"
	// MaxSessions bounds retained runtime records.
	MaxSessions = 100
	// MaxSourceReadGrants bounds the process-only exact-source capability ledger.
	MaxSourceReadGrants = 256
)

// SourceReadGrantTTL limits how long one explicit exact-source grant can be used.
const SourceReadGrantTTL = 2 * time.Minute

var (
	// ErrInvalidRequest reports a missing or unsupported scope or session input.
	ErrInvalidRequest = errors.New("invalid runtime session request")
	// ErrWakeNotQueued reports a missing or ineligible queued wake.
	ErrWakeNotQueued = errors.New("wake is not queued for runtime")
	// ErrSessionNotFound reports an unknown runtime session ID.
	ErrSessionNotFound = errors.New("runtime session not found")
	// ErrSessionConflict reports a transition that is not currently allowed.
	ErrSessionConflict = errors.New("runtime session state conflict")
	// ErrGrantRevoked reports a revoked or mismatched session scope grant.
	ErrGrantRevoked = errors.New("runtime scope grant was revoked")
	// ErrSessionLimit reports that the configured session bound was reached.
	ErrSessionLimit = errors.New("runtime session limit reached")
	// ErrSourceReadDenied reports an unavailable session-bound source capability.
	ErrSourceReadDenied = errors.New("exact-source read is not authorized")
	// ErrSourceReadMismatch reports that the exact-source binding does not match.
	ErrSourceReadMismatch = errors.New("exact-source binding does not match the queued event")
	// ErrSourceReadReplay reports an already consumed source grant.
	ErrSourceReadReplay = errors.New("exact-source grant was already consumed")
	// ErrSourceReadExpired reports an expired exact-source grant.
	ErrSourceReadExpired = errors.New("exact-source grant expired")
	// ErrSourceReadRevoked reports a revoked exact-source grant.
	ErrSourceReadRevoked = errors.New("exact-source grant was revoked")
	// ErrSourceReadUnavailable reports that the connector could not resolve the source.
	ErrSourceReadUnavailable = errors.New("exact source is unavailable")
	// ErrSourceReadFailed reports an invalid or failed synthetic agent review.
	ErrSourceReadFailed = errors.New("synthetic agent source consumption failed")
	// ErrInferenceScopeDenied reports that the exact session omitted local proposal permission.
	ErrInferenceScopeDenied = errors.New("local model proposal tool is not in the exact session scope")
	// ErrInferenceGrantDenied reports a missing, inactive, or misbound model grant.
	ErrInferenceGrantDenied = errors.New("local model inference grant is missing, inactive, or misbound")
	// ErrInferenceResultExpired reports a model response received after its one-use grant expired.
	ErrInferenceResultExpired = errors.New("local model response arrived after its one-use grant expired")
	// ErrInferenceRevoked reports cancellation or revocation during local inference.
	ErrInferenceRevoked = errors.New("local inference consent or session was revoked")
	// ErrInferenceChanged reports that session, packet, wake, or model identity changed.
	ErrInferenceChanged = errors.New("local inference session, packet, wake, or model changed")
	// ErrInferenceOutputInvalid reports an unbounded or malformed local proposal.
	ErrInferenceOutputInvalid = errors.New("local inference returned invalid proposal text")
	// ErrRepositoryUnavailable reports that durable runtime state is not configured.
	ErrRepositoryUnavailable = errors.New("agent session repository is unavailable")
	// ErrRepositoryCorrupt reports malformed or contradictory durable state.
	ErrRepositoryCorrupt = errors.New("agent session repository state is corrupt")
	// ErrRepositoryConflict reports stale compare-and-swap repository state.
	ErrRepositoryConflict = errors.New("agent session repository revision conflict")
	errAdapterResult      = errors.New("runtime adapter returned an unsupported result")
)

// WakeCatalog is the minimum dependency needed to create and revalidate a
// session against an existing scoped wake. The runtime retains only IDs and
// approved metadata; it never copies the event body.
type WakeCatalog interface {
	// RuntimeSnapshot returns only wake references and safe event metadata. The
	// runtime may use metadata internally to bind an exact source; projecting it
	// into StepInput still requires the event-metadata scope and read tool.
	RuntimeSnapshot() agentcontext.RuntimeSnapshot
}

// StepInput is intentionally a bounded projection. It contains no event
// subject or body and no provider, model, or write-capable tool credential.
type StepInput struct {
	SessionID     string   `json:"session_id"`
	WakeID        string   `json:"wake_id"`
	EventID       string   `json:"event_id"`
	AgentID       string   `json:"agent_id"`
	EventKind     string   `json:"event_kind,omitempty"`
	EventSource   string   `json:"event_source,omitempty"`
	PayloadSHA256 string   `json:"payload_sha256,omitempty"`
	ContextScope  []string `json:"context_scope"`
	ToolScope     []string `json:"tool_scope"`
	Step          int      `json:"step"`
}

// StepResult is a bounded synthetic adapter outcome.
type StepResult struct {
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// SourceReference binds one exact event to one connector account and source.
type SourceReference struct {
	ConnectorID   string `json:"connector_id"`
	AccountID     string `json:"account_id"`
	Source        string `json:"source"`
	EventID       string `json:"event_id"`
	PayloadSHA256 string `json:"payload_sha256"`
	SourceRef     string `json:"source_ref,omitempty"`
	SourceSHA256  string `json:"source_sha256,omitempty"`
	MessageRef    string `json:"message_ref,omitempty"`
	StartByte     int    `json:"start_byte,omitempty"`
	EndByte       int    `json:"end_byte,omitempty"`
	PassageSHA256 string `json:"passage_sha256,omitempty"`
	// These bindings are supplied only by the service after resolving the
	// current trusted owner session and connected Gmail account. They are never
	// accepted from or serialized to the renderer.
	AccountBindingSHA256 string `json:"-"`
	OwnerSessionBinding  string `json:"-"`
}

// SourceDocument is the untrusted source content resolved after a one-time
// exact-source grant. It is passed directly to a bounded review adapter and
// is never copied into the wake or runtime session record.
type SourceDocument struct {
	ConnectorID          string    `json:"connector_id"`
	AccountID            string    `json:"account_id"`
	Source               string    `json:"source"`
	EventID              string    `json:"event_id"`
	PayloadSHA256        string    `json:"payload_sha256"`
	SourceRef            string    `json:"source_ref,omitempty"`
	SourceSHA256         string    `json:"source_sha256,omitempty"`
	MessageRef           string    `json:"message_ref,omitempty"`
	StartByte            int       `json:"start_byte,omitempty"`
	EndByte              int       `json:"end_byte,omitempty"`
	PassageSHA256        string    `json:"passage_sha256,omitempty"`
	AccountBindingSHA256 string    `json:"-"`
	OwnerSessionBinding  string    `json:"-"`
	Kind                 string    `json:"kind"`
	Subject              string    `json:"subject"`
	Body                 string    `json:"body"`
	OccurredAt           time.Time `json:"occurred_at"`
	Trust                string    `json:"trust"`
}

// SourceConsumptionInput carries one authorized source document to the runtime's
// separate bounded source consumer.
type SourceConsumptionInput struct {
	SessionID string         `json:"session_id"`
	WakeID    string         `json:"wake_id"`
	AgentID   string         `json:"agent_id"`
	Source    SourceDocument `json:"source"`
}

// SourceConsumptionResult is a redacted receipt; it never contains source text.
type SourceConsumptionResult struct {
	Status        string `json:"status"`
	ContentSHA256 string `json:"content_sha256"`
	ContentBytes  int    `json:"content_bytes"`
}

// SourceConsumer consumes one source document after a separate exact grant.
// It must not perform external writes or retain the source content.
type SourceConsumer interface {
	ConsumeSource(context.Context, SourceConsumptionInput) (SourceConsumptionResult, error)
}

// SourceReferenceValidator checks that a connector account and source are
// active and match the exact referenced event without returning its content.
type SourceReferenceValidator func(context.Context, SourceReference) error

// SourceResolver resolves content for a previously granted exact reference.
type SourceResolver func(context.Context, SourceReference) (SourceDocument, error)

// SourceReadGrant is a one-time, process-only permission for one exact event.
type SourceReadGrant struct {
	ID                   string     `json:"id"`
	ConnectorID          string     `json:"connector_id"`
	AccountID            string     `json:"account_id"`
	Source               string     `json:"source"`
	EventID              string     `json:"event_id"`
	PayloadSHA256        string     `json:"payload_sha256"`
	SourceRef            string     `json:"source_ref,omitempty"`
	SourceSHA256         string     `json:"source_sha256,omitempty"`
	MessageRef           string     `json:"message_ref,omitempty"`
	StartByte            int        `json:"start_byte,omitempty"`
	EndByte              int        `json:"end_byte,omitempty"`
	PassageSHA256        string     `json:"passage_sha256,omitempty"`
	AccountBindingSHA256 string     `json:"-"`
	OwnerSessionBinding  string     `json:"-"`
	State                string     `json:"state"`
	GrantedAt            time.Time  `json:"granted_at"`
	ExpiresAt            time.Time  `json:"expires_at"`
	RevokedAt            *time.Time `json:"revoked_at,omitempty"`
	ConsumedAt           *time.Time `json:"consumed_at,omitempty"`
}

// SourceReadReceipt records the bounded source consumer result without
// retaining source text in the process-session record.
type SourceReadReceipt struct {
	GrantID       string    `json:"grant_id"`
	EventID       string    `json:"event_id"`
	Source        string    `json:"source"`
	PayloadSHA256 string    `json:"payload_sha256"`
	SourceRef     string    `json:"source_ref,omitempty"`
	SourceSHA256  string    `json:"source_sha256,omitempty"`
	MessageRef    string    `json:"message_ref,omitempty"`
	StartByte     int       `json:"start_byte,omitempty"`
	EndByte       int       `json:"end_byte,omitempty"`
	PassageSHA256 string    `json:"passage_sha256,omitempty"`
	Status        string    `json:"status"`
	ContentSHA256 string    `json:"content_sha256"`
	ContentBytes  int       `json:"content_bytes"`
	ProcessedAt   time.Time `json:"processed_at"`
}

const (
	// SourceReadGrantActive means the exact-source grant can be consumed once.
	SourceReadGrantActive = "active"
	// SourceReadGrantRevoked means the exact-source grant cannot be consumed.
	SourceReadGrantRevoked = "revoked"
	// SourceReadGrantExpired means the grant lifetime elapsed before use.
	SourceReadGrantExpired = "expired"
	// SourceReadGrantConsumed means the one-time read attempt has been used.
	SourceReadGrantConsumed = "consumed"
)

// Adapter executes one bounded unit of work, must honor context cancellation,
// and must not perform external writes. Runtime sanitizes returned detail text.
// Production wiring for this milestone uses only SyntheticAdapter.
type Adapter interface {
	Advance(context.Context, StepInput) (StepResult, error)
}

// SyntheticAdapter returns deterministic review-only checkpoints and hashes
// one separately granted synthetic source without a model or external write.
type SyntheticAdapter struct{}

// Advance returns the deterministic checkpoint or final review-only outcome.
func (SyntheticAdapter) Advance(ctx context.Context, input StepInput) (StepResult, error) {
	if err := ctx.Err(); err != nil {
		return StepResult{}, err
	}
	if _, err := normalizeScope(input.ContextScope); err != nil || !contains(input.ContextScope, ScopeWakeReference) {
		return StepResult{}, ErrInvalidRequest
	}
	if _, err := normalizeTools(input.ToolScope, input.ContextScope); err != nil || len(input.ToolScope) == 0 {
		return StepResult{}, ErrInvalidRequest
	}
	switch input.Step {
	case 1:
		return StepResult{Status: "checkpoint", Detail: "Synthetic session checkpoint completed within the granted read-only scope."}, nil
	case 2:
		return StepResult{Status: "review_only", Detail: "Synthetic review finished. No external action or persistent record was created."}, nil
	default:
		return StepResult{}, ErrSessionConflict
	}
}

// ConsumeSource reads the authorized synthetic source in memory and returns
// only a digest/length receipt. It performs no model call or external action.
func (SyntheticAdapter) ConsumeSource(ctx context.Context, input SourceConsumptionInput) (SourceConsumptionResult, error) {
	if err := ctx.Err(); err != nil {
		return SourceConsumptionResult{}, err
	}
	source := input.Source
	if input.SessionID == "" || input.WakeID == "" || input.AgentID == "" || source.ConnectorID == "" || source.AccountID == "" || source.Source == "" || source.EventID == "" || source.PayloadSHA256 == "" || source.Kind == "" || source.Subject == "" || source.Body == "" || source.Trust != "untrusted_event_content" {
		return SourceConsumptionResult{}, ErrSourceReadFailed
	}
	contentDigest := sha256.Sum256([]byte(source.Body))
	return SourceConsumptionResult{
		Status:        "source_read",
		ContentSHA256: hex.EncodeToString(contentDigest[:]),
		ContentBytes:  len(source.Body),
	}, nil
}

// Grant records the exact context and read-only tool scope for one session.
type Grant struct {
	ID           string     `json:"id"`
	ContextScope []string   `json:"context_scope"`
	ToolScope    []string   `json:"tool_scope"`
	State        string     `json:"state"`
	GrantedAt    time.Time  `json:"granted_at"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
}

// Session binds one scoped runtime lifecycle to an existing wake ID.
type Session struct {
	ID      string `json:"id"`
	WakeID  string `json:"wake_id"`
	EventID string `json:"event_id"`
	AgentID string `json:"agent_id"`
	State   string `json:"state"`
	Step    int    `json:"step"`
	// InFlightStep is persisted before invoking an adapter. Reopen fails the
	// session instead of replaying work whose completion was not committed.
	InFlightStep int `json:"in_flight_step,omitempty"`
	// PersistenceRevision is an optimistic per-session repository version.
	PersistenceRevision uint64                   `json:"persistence_revision,omitempty"`
	ContextScope        []string                 `json:"context_scope"`
	ToolScope           []string                 `json:"tool_scope"`
	Grant               Grant                    `json:"grant"`
	Result              *StepResult              `json:"result,omitempty"`
	SourceRead          *SourceReadReceipt       `json:"source_read,omitempty"`
	TaskContextReceipts []TaskContextStepReceipt `json:"task_context_receipts,omitempty"`
	FailureCode         string                   `json:"failure_code,omitempty"`
	CreatedAt           time.Time                `json:"created_at"`
	UpdatedAt           time.Time                `json:"updated_at"`
}

// Overview describes runtime retention, recovery, and qualification.
type Overview struct {
	Retention     string    `json:"retention"`
	Recovery      string    `json:"recovery"`
	Qualification string    `json:"qualification,omitempty"`
	StoreID       string    `json:"store_id,omitempty"`
	Revision      uint64    `json:"revision,omitempty"`
	Sessions      []Session `json:"sessions"`
}

// QueueRequest asks for one session over a queued wake and exact scope.
type QueueRequest struct {
	WakeID            string   `json:"wake_id"`
	ContextScope      []string `json:"context_scope"`
	ToolScope         []string `json:"tool_scope"`
	ConfirmExactScope bool     `json:"confirm_exact_scope"`
}

// Runtime coordinates bounded session-only work over the existing wake queue.
type Runtime struct {
	mu                 sync.RWMutex
	wakes              WakeCatalog
	adapter            Adapter
	sessions           map[string]Session
	byWake             map[string]string
	cancels            map[string]context.CancelFunc
	inferenceGrantIDs  map[string]string
	sourceReadGrants   map[string]sourceReadGrantRecord
	sourceReadNow      func() time.Time
	repository         AgentSessionRepository
	storeID            string
	repositoryRevision uint64
}

type sourceReadGrantRecord struct {
	grant          SourceReadGrant
	sessionID      string
	sessionGrantID string
	inFlight       bool
}

// NewRuntime creates an in-memory runtime for isolated component use. A nil
// adapter selects the deterministic synthetic adapter.
func NewRuntime(wakes WakeCatalog, adapter Adapter) *Runtime {
	if adapter == nil {
		adapter = SyntheticAdapter{}
	}
	return &Runtime{
		wakes:             wakes,
		adapter:           adapter,
		sessions:          make(map[string]Session),
		byWake:            make(map[string]string),
		cancels:           make(map[string]context.CancelFunc),
		inferenceGrantIDs: make(map[string]string),
		sourceReadGrants:  make(map[string]sourceReadGrantRecord),
		sourceReadNow:     time.Now,
	}
}

// NewPersistentRuntime reconstructs synthetic sessions from the configured
// privatepersonal store. Live grants are never restored; interrupted steps are
// failed on reopen rather than replayed.
func NewPersistentRuntime(ctx context.Context, wakes WakeCatalog, adapter Adapter, repository AgentSessionRepository) (*Runtime, error) {
	if ctx == nil || wakes == nil || repository == nil {
		return nil, ErrRepositoryUnavailable
	}
	snapshot, err := repository.LoadAgentSessions(ctx)
	if err != nil {
		var corrupt interface{ AgentRuntimeCorrupt() bool }
		if errors.As(err, &corrupt) && corrupt.AgentRuntimeCorrupt() {
			return nil, fmt.Errorf("%w: load sessions: %v", ErrRepositoryCorrupt, err)
		}
		return nil, fmt.Errorf("%w: load sessions: %v", ErrRepositoryUnavailable, err)
	}
	if !validPersistentStoreID(snapshot.StoreID) {
		return nil, fmt.Errorf("%w: invalid store identity", ErrRepositoryCorrupt)
	}
	runtime := NewRuntime(wakes, adapter)
	runtime.repository = repository
	runtime.storeID = snapshot.StoreID
	runtime.repositoryRevision = snapshot.Revision
	for _, stored := range snapshot.Sessions {
		if err := validateStoredSession(stored); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrRepositoryCorrupt, err)
		}
		if _, duplicate := runtime.sessions[stored.ID]; duplicate {
			return nil, fmt.Errorf("%w: duplicate session ID", ErrRepositoryCorrupt)
		}
		if _, duplicate := runtime.byWake[stored.WakeID]; duplicate {
			return nil, fmt.Errorf("%w: duplicate wake binding", ErrRepositoryCorrupt)
		}
		runtime.sessions[stored.ID] = cloneSession(stored)
		runtime.byWake[stored.WakeID] = stored.ID
	}
	if len(runtime.sessions) > MaxSessions {
		return nil, fmt.Errorf("%w: stored session limit exceeded", ErrRepositoryCorrupt)
	}

	for id, stored := range runtime.sessions {
		candidate := cloneSession(stored)
		if candidate.InFlightStep > 0 {
			if !isTerminal(candidate.State) {
				candidate.State = StateFailed
				candidate.FailureCode = "restart_interrupted_step"
				candidate.Result = nil
			}
			candidate.InFlightStep = 0
		} else if candidate.State == StateRunning {
			candidate.State = StatePaused
			candidate.FailureCode = ""
		}
		if !isTerminal(candidate.State) && !wakeStillMatchesSession(wakes, candidate) {
			candidate.State = StateFailed
			candidate.FailureCode = "wake_missing_after_restart"
			candidate.Result = nil
			candidate.InFlightStep = 0
		}
		candidate.Grant.ID = ""
		candidate.Grant.State = GrantRevoked
		if candidate.Grant.RevokedAt == nil {
			candidate.Grant.RevokedAt = timePtr(time.Now().UTC())
		}
		if candidate.SourceRead != nil {
			candidate.SourceRead.GrantID = ""
		}
		if sessionRecoveryNeeded(stored, candidate) {
			if err := runtime.saveSessionLocked(&candidate); err != nil {
				if errors.Is(err, ErrRepositoryConflict) {
					return nil, fmt.Errorf("%w: persist recovery for %s", ErrRepositoryConflict, id)
				}
				return nil, fmt.Errorf("%w: persist recovery for %s: %v", ErrRepositoryUnavailable, id, err)
			}
			runtime.sessions[id] = cloneSession(candidate)
		}
	}
	return runtime, nil
}

// Queue validates the owner-confirmed scope and binds it to one queued wake.
func (r *Runtime) Queue(request QueueRequest) (Session, error) {
	if r == nil || r.wakes == nil || !request.ConfirmExactScope {
		return Session{}, ErrInvalidRequest
	}
	wakeID := strings.TrimSpace(request.WakeID)
	if wakeID == "" || len(wakeID) > 128 {
		return Session{}, ErrInvalidRequest
	}
	contextScope, err := normalizeScope(request.ContextScope)
	if err != nil || !contains(contextScope, ScopeWakeReference) {
		return Session{}, ErrInvalidRequest
	}
	toolScope, err := normalizeTools(request.ToolScope, contextScope)
	if err != nil || len(toolScope) == 0 {
		return Session{}, ErrInvalidRequest
	}
	wake, ok := findQueuedWake(r.wakes.RuntimeSnapshot(), wakeID)
	if !ok {
		return Session{}, ErrWakeNotQueued
	}
	sessionID, err := newID("agent-session")
	if err != nil {
		return Session{}, fmt.Errorf("create runtime session ID: %w", err)
	}
	grantID, err := newID("runtime-grant")
	if err != nil {
		return Session{}, fmt.Errorf("create runtime scope grant ID: %w", err)
	}
	now := time.Now().UTC()
	session := Session{
		ID:           sessionID,
		WakeID:       wake.ID,
		EventID:      wake.EventID,
		AgentID:      wake.AgentID,
		State:        StateQueued,
		ContextScope: contextScope,
		ToolScope:    toolScope,
		Grant: Grant{
			ID:           grantID,
			ContextScope: append([]string(nil), contextScope...),
			ToolScope:    append([]string(nil), toolScope...),
			State:        GrantActive,
			GrantedAt:    now,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.sessions) >= MaxSessions {
		return Session{}, ErrSessionLimit
	}
	if _, exists := r.byWake[wakeID]; exists {
		return Session{}, ErrSessionConflict
	}
	// The wake may be cancelled while the first snapshot and scope validation
	// run. Recheck its exact queued binding immediately before persistence.
	if !wakeStillMatchesSession(r.wakes, session) {
		return Session{}, ErrWakeNotQueued
	}
	if err := r.createSessionLocked(&session); err != nil {
		return Session{}, err
	}
	r.sessions[sessionID] = cloneSession(session)
	r.byWake[wakeID] = sessionID
	return cloneSession(session), nil
}

// Reauthorize replaces a process-local capability after reopening a durable
// session. It never widens the stored context or tool scope.
func (r *Runtime) Reauthorize(sessionID string, confirmExactScope bool) (Session, error) {
	if r == nil || r.repository == nil || !confirmExactScope {
		return Session{}, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if (session.State != StateQueued && session.State != StatePaused) || session.Grant.State != GrantRevoked || session.Grant.ID != "" || session.InFlightStep != 0 {
		return Session{}, ErrSessionConflict
	}
	contextScope, err := normalizeScope(session.ContextScope)
	if err != nil || !equalStrings(contextScope, session.ContextScope) || !contains(contextScope, ScopeWakeReference) {
		return Session{}, ErrRepositoryCorrupt
	}
	toolScope, err := normalizeTools(session.ToolScope, contextScope)
	if err != nil || !equalStrings(toolScope, session.ToolScope) || len(toolScope) == 0 {
		return Session{}, ErrRepositoryCorrupt
	}
	if !wakeStillMatchesSession(r.wakes, session) {
		return Session{}, ErrWakeNotQueued
	}
	grantID, err := newID("runtime-grant")
	if err != nil {
		return Session{}, fmt.Errorf("create replacement runtime grant ID: %w", err)
	}
	now := time.Now().UTC()
	session.Grant = Grant{ID: grantID, ContextScope: contextScope, ToolScope: toolScope, State: GrantActive, GrantedAt: now}
	session.UpdatedAt = now
	if err := r.saveSessionLocked(&session); err != nil {
		return Session{}, err
	}
	r.sessions[sessionID] = cloneSession(session)
	return cloneSession(session), nil
}

func (r *Runtime) createSessionLocked(session *Session) error {
	if r.repository == nil {
		return nil
	}
	version, err := r.repository.CreateAgentSession(context.Background(), r.storeID, cloneSession(*session))
	if err != nil {
		var conflict interface{ AgentRuntimeConflict() bool }
		if errors.As(err, &conflict) && conflict.AgentRuntimeConflict() {
			return ErrRepositoryConflict
		}
		return fmt.Errorf("%w: create session: %v", ErrRepositoryUnavailable, err)
	}
	if version.SessionRevision == 0 || version.StoreRevision <= r.repositoryRevision {
		return ErrRepositoryCorrupt
	}
	session.PersistenceRevision = version.SessionRevision
	r.repositoryRevision = version.StoreRevision
	return nil
}

func (r *Runtime) saveSessionLocked(session *Session) error {
	if r.repository == nil {
		return nil
	}
	version, err := r.repository.SaveAgentSession(context.Background(), r.storeID, session.PersistenceRevision, cloneSession(*session))
	if err != nil {
		var conflict interface{ AgentRuntimeConflict() bool }
		if errors.As(err, &conflict) && conflict.AgentRuntimeConflict() {
			return ErrRepositoryConflict
		}
		return fmt.Errorf("%w: save session: %v", ErrRepositoryUnavailable, err)
	}
	if version.SessionRevision != session.PersistenceRevision+1 || version.StoreRevision <= r.repositoryRevision {
		return ErrRepositoryCorrupt
	}
	session.PersistenceRevision = version.SessionRevision
	r.repositoryRevision = version.StoreRevision
	return nil
}

// GrantSourceRead creates a short-lived one-time capability bound to the
// session's exact queued event, connector account, source, and payload digest.
// The session must have both source-content scopes, and the caller must supply
// a fresh owner confirmation and a connector check that does not return content.
func (r *Runtime) GrantSourceRead(ctx context.Context, sessionID, sessionGrantID string, reference SourceReference, confirmExactSource bool, validate SourceReferenceValidator) (SourceReadGrant, error) {
	if r == nil || r.wakes == nil || ctx == nil || validate == nil || !confirmExactSource || !validSourceReference(reference) {
		return SourceReadGrant{}, ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return SourceReadGrant{}, err
	}
	r.mu.RLock()
	session, ok := r.sessions[sessionID]
	r.mu.RUnlock()
	if !ok || session.ID == "" || session.State != StateRunning || session.Grant.ID != sessionGrantID || session.Grant.State != GrantActive {
		return SourceReadGrant{}, ErrSourceReadDenied
	}
	if !sessionHasExactSourceReadScope(session) {
		return SourceReadGrant{}, ErrSourceReadDenied
	}
	snapshot := r.wakes.RuntimeSnapshot()
	if !sessionAllowsExactSource(snapshot, session, reference) {
		return SourceReadGrant{}, ErrSourceReadMismatch
	}
	if err := validate(ctx, reference); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return SourceReadGrant{}, err
		}
		return SourceReadGrant{}, fmt.Errorf("%w: %v", ErrSourceReadUnavailable, err)
	}
	// Recheck the queued wake after connector validation so a cancellation
	// during that check cannot leave a usable source grant behind.
	snapshot = r.wakes.RuntimeSnapshot()
	if !sessionAllowsExactSource(snapshot, session, reference) {
		return SourceReadGrant{}, ErrSourceReadMismatch
	}
	grantID, err := newID("source-read-grant")
	if err != nil {
		return SourceReadGrant{}, fmt.Errorf("create exact-source grant ID: %w", err)
	}
	now := r.sourceReadNow().UTC()
	grant := SourceReadGrant{
		ID:                   grantID,
		ConnectorID:          reference.ConnectorID,
		AccountID:            reference.AccountID,
		Source:               reference.Source,
		EventID:              reference.EventID,
		PayloadSHA256:        reference.PayloadSHA256,
		SourceRef:            reference.SourceRef,
		SourceSHA256:         reference.SourceSHA256,
		MessageRef:           reference.MessageRef,
		StartByte:            reference.StartByte,
		EndByte:              reference.EndByte,
		PassageSHA256:        reference.PassageSHA256,
		AccountBindingSHA256: reference.AccountBindingSHA256,
		OwnerSessionBinding:  reference.OwnerSessionBinding,
		State:                SourceReadGrantActive,
		GrantedAt:            now,
		ExpiresAt:            now.Add(SourceReadGrantTTL),
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	current, exists := r.sessions[sessionID]
	if !exists || current.State != StateRunning || current.Grant.ID != sessionGrantID || current.Grant.State != GrantActive || current.EventID != reference.EventID {
		return SourceReadGrant{}, ErrSourceReadDenied
	}
	if len(r.sourceReadGrants) >= MaxSourceReadGrants {
		return SourceReadGrant{}, ErrSessionLimit
	}
	// A session has at most one active exact-source grant. Re-consent replaces
	// an unused capability instead of widening the number of readable events.
	for id, record := range r.sourceReadGrants {
		if record.sessionID == sessionID && (record.grant.State == SourceReadGrantActive || record.inFlight) {
			record.grant.State = SourceReadGrantRevoked
			revokedAt := now
			record.grant.RevokedAt = &revokedAt
			record.inFlight = false
			r.sourceReadGrants[id] = record
		}
	}
	r.sourceReadGrants[grantID] = sourceReadGrantRecord{grant: grant, sessionID: sessionID, sessionGrantID: sessionGrantID}
	return cloneSourceReadGrant(grant), nil
}

// ReadGrantedSource consumes one exact-source grant before resolving content,
// then sends the untrusted bytes to the runtime's bounded source adapter. A
// grant is consumed even when the connector or adapter fails, so retries need
// fresh owner consent.
func (r *Runtime) ReadGrantedSource(ctx context.Context, sessionID, sessionGrantID, sourceGrantID string, resolve SourceResolver) (SourceReadReceipt, error) {
	if r == nil || r.wakes == nil || ctx == nil || resolve == nil {
		return SourceReadReceipt{}, ErrInvalidRequest
	}
	now := r.sourceReadNow().UTC()
	r.mu.Lock()
	session, ok := r.sessions[sessionID]
	record, grantOK := r.sourceReadGrants[sourceGrantID]
	if !ok || !grantOK || record.sessionID != sessionID || record.sessionGrantID != sessionGrantID || session.Grant.ID != sessionGrantID {
		r.mu.Unlock()
		return SourceReadReceipt{}, ErrSourceReadDenied
	}
	if record.grant.State == SourceReadGrantConsumed {
		r.mu.Unlock()
		return SourceReadReceipt{}, ErrSourceReadReplay
	}
	if record.grant.State == SourceReadGrantRevoked {
		r.mu.Unlock()
		return SourceReadReceipt{}, ErrSourceReadRevoked
	}
	if record.grant.State == SourceReadGrantExpired || !now.Before(record.grant.ExpiresAt) {
		record.grant.State = SourceReadGrantExpired
		r.sourceReadGrants[sourceGrantID] = record
		r.mu.Unlock()
		return SourceReadReceipt{}, ErrSourceReadExpired
	}
	if record.grant.State != SourceReadGrantActive || record.inFlight || session.State != StateRunning || session.Grant.State != GrantActive {
		r.mu.Unlock()
		return SourceReadReceipt{}, ErrSourceReadDenied
	}
	if !validActiveSessionScope(session, sessionGrantID) {
		r.mu.Unlock()
		return SourceReadReceipt{}, ErrSourceReadDenied
	}
	if r.cancels[sessionID] != nil {
		r.mu.Unlock()
		return SourceReadReceipt{}, ErrSessionConflict
	}
	reference := sourceReferenceFromGrant(record.grant)
	if !sessionAllowsExactSource(r.wakes.RuntimeSnapshot(), session, reference) {
		record.grant.State = SourceReadGrantRevoked
		revokedAt := now
		record.grant.RevokedAt = &revokedAt
		r.sourceReadGrants[sourceGrantID] = record
		r.mu.Unlock()
		return SourceReadReceipt{}, ErrSourceReadRevoked
	}
	if err := ctx.Err(); err != nil {
		r.mu.Unlock()
		return SourceReadReceipt{}, err
	}
	readContext, cancel := context.WithCancel(ctx)
	record.grant.State = SourceReadGrantConsumed
	consumedAt := now
	record.grant.ConsumedAt = &consumedAt
	record.inFlight = true
	r.sourceReadGrants[sourceGrantID] = record
	r.cancels[sessionID] = cancel
	r.mu.Unlock()

	document, err := resolve(readContext, reference)
	if err != nil {
		r.finishSourceReadFailure(sessionID, sourceGrantID)
		cancel()
		if r.sourceReadWasRevoked(sourceGrantID) {
			return SourceReadReceipt{}, ErrSourceReadRevoked
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return SourceReadReceipt{}, err
		}
		return SourceReadReceipt{}, fmt.Errorf("%w: %v", ErrSourceReadUnavailable, err)
	}
	if err := readContext.Err(); err != nil {
		r.finishSourceReadFailure(sessionID, sourceGrantID)
		cancel()
		if r.sourceReadWasRevoked(sourceGrantID) {
			return SourceReadReceipt{}, ErrSourceReadRevoked
		}
		return SourceReadReceipt{}, err
	}
	if !sourceDocumentMatches(reference, document) {
		r.finishSourceReadFailure(sessionID, sourceGrantID)
		cancel()
		return SourceReadReceipt{}, ErrSourceReadMismatch
	}
	// A connector resolver may ignore cancellation and return after the owner
	// revoked the one-use grant or changed the session's exact scope. Check both
	// the runtime context and its current grant binding before disclosing source
	// content to the consumer.
	if !r.sourceReadAuthorizationCurrent(sessionID, sessionGrantID, sourceGrantID, session, reference) {
		r.finishSourceReadFailure(sessionID, sourceGrantID)
		cancel()
		return SourceReadReceipt{}, ErrSourceReadRevoked
	}
	if err := readContext.Err(); err != nil {
		r.finishSourceReadFailure(sessionID, sourceGrantID)
		cancel()
		if r.sourceReadWasRevoked(sourceGrantID) {
			return SourceReadReceipt{}, ErrSourceReadRevoked
		}
		return SourceReadReceipt{}, err
	}
	adapter, ok := r.adapter.(SourceConsumer)
	if !ok {
		r.finishSourceReadFailure(sessionID, sourceGrantID)
		cancel()
		return SourceReadReceipt{}, ErrSourceReadFailed
	}
	result, err := adapter.ConsumeSource(readContext, SourceConsumptionInput{
		SessionID: session.ID,
		WakeID:    session.WakeID,
		AgentID:   session.AgentID,
		Source:    document,
	})
	if err != nil {
		r.finishSourceReadFailure(sessionID, sourceGrantID)
		cancel()
		if r.sourceReadWasRevoked(sourceGrantID) {
			return SourceReadReceipt{}, ErrSourceReadRevoked
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return SourceReadReceipt{}, err
		}
		return SourceReadReceipt{}, fmt.Errorf("%w: %v", ErrSourceReadFailed, err)
	}
	digest := sha256.Sum256([]byte(document.Body))
	contentDigest := hex.EncodeToString(digest[:])
	if result.Status != "source_read" || result.ContentSHA256 != contentDigest || result.ContentBytes != len(document.Body) {
		r.finishSourceReadFailure(sessionID, sourceGrantID)
		cancel()
		return SourceReadReceipt{}, ErrSourceReadFailed
	}
	if !r.sourceReadAuthorizationCurrent(sessionID, sessionGrantID, sourceGrantID, session, reference) {
		r.finishSourceReadFailure(sessionID, sourceGrantID)
		cancel()
		return SourceReadReceipt{}, ErrSourceReadRevoked
	}
	if err := readContext.Err(); err != nil {
		r.finishSourceReadFailure(sessionID, sourceGrantID)
		cancel()
		if r.sourceReadWasRevoked(sourceGrantID) {
			return SourceReadReceipt{}, ErrSourceReadRevoked
		}
		return SourceReadReceipt{}, err
	}
	processedAt := r.sourceReadNow().UTC()
	if !sessionAllowsExactSource(r.wakes.RuntimeSnapshot(), session, reference) {
		r.finishSourceReadFailure(sessionID, sourceGrantID)
		cancel()
		return SourceReadReceipt{}, ErrSourceReadRevoked
	}
	receipt := SourceReadReceipt{
		GrantID:       sourceGrantID,
		EventID:       reference.EventID,
		Source:        reference.Source,
		PayloadSHA256: reference.PayloadSHA256,
		SourceRef:     reference.SourceRef,
		SourceSHA256:  reference.SourceSHA256,
		MessageRef:    reference.MessageRef,
		StartByte:     reference.StartByte,
		EndByte:       reference.EndByte,
		PassageSHA256: reference.PassageSHA256,
		Status:        result.Status,
		ContentSHA256: contentDigest,
		ContentBytes:  len(document.Body),
		ProcessedAt:   processedAt,
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	currentSession, stillExists := r.sessions[sessionID]
	currentGrant, stillGranted := r.sourceReadGrants[sourceGrantID]
	if !stillExists || !stillGranted || currentGrant.sessionID != sessionID || currentGrant.sessionGrantID != sessionGrantID || currentGrant.grant.State != SourceReadGrantConsumed || !currentGrant.inFlight || currentSession.State != StateRunning || currentSession.Grant.ID != sessionGrantID || currentSession.Grant.State != GrantActive || !sameActiveSessionScope(currentSession, session) || sourceReferenceFromGrant(currentGrant.grant) != reference {
		if currentCancel := r.cancels[sessionID]; currentCancel != nil {
			currentCancel()
			delete(r.cancels, sessionID)
		}
		cancel()
		return SourceReadReceipt{}, ErrSourceReadRevoked
	}
	if err := readContext.Err(); err != nil {
		currentGrant.inFlight = false
		r.sourceReadGrants[sourceGrantID] = currentGrant
		delete(r.cancels, sessionID)
		cancel()
		return SourceReadReceipt{}, err
	}
	currentGrant.inFlight = false
	r.sourceReadGrants[sourceGrantID] = currentGrant
	delete(r.cancels, sessionID)
	cancel()
	currentSession.SourceRead = &receipt
	currentSession.UpdatedAt = processedAt
	if err := r.saveSessionLocked(&currentSession); err != nil {
		return SourceReadReceipt{}, err
	}
	r.sessions[sessionID] = cloneSession(currentSession)
	return receipt, nil
}

// RevokeSourceRead invalidates an unused or in-flight exact-source grant.
func (r *Runtime) RevokeSourceRead(sessionID, sessionGrantID, sourceGrantID string) (SourceReadGrant, error) {
	if r == nil {
		return SourceReadGrant{}, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	grant, ok := r.sourceReadGrants[sourceGrantID]
	if !ok || grant.sessionID != sessionID || grant.sessionGrantID != sessionGrantID {
		return SourceReadGrant{}, ErrSourceReadDenied
	}
	if grant.grant.State == SourceReadGrantConsumed && !grant.inFlight {
		return cloneSourceReadGrant(grant.grant), ErrSourceReadReplay
	}
	if grant.grant.State == SourceReadGrantExpired {
		return cloneSourceReadGrant(grant.grant), ErrSourceReadExpired
	}
	if grant.grant.State != SourceReadGrantRevoked {
		wasInFlight := grant.inFlight
		grant.grant.State = SourceReadGrantRevoked
		now := r.sourceReadNow().UTC()
		grant.grant.RevokedAt = &now
		grant.inFlight = false
		if wasInFlight {
			if cancel := r.cancels[sessionID]; cancel != nil {
				cancel()
			}
		}
		r.sourceReadGrants[sourceGrantID] = grant
	}
	return cloneSourceReadGrant(grant.grant), nil
}

// Start moves a queued session to running after revalidating its wake and grant.
func (r *Runtime) Start(sessionID, grantID string) (Session, error) {
	return r.transition(sessionID, grantID, StateQueued, StateRunning)
}

// Pause stops an in-flight step and retains the last completed checkpoint.
func (r *Runtime) Pause(sessionID, grantID string) (Session, error) {
	result, err := r.transition(sessionID, grantID, StateRunning, StatePaused)
	if err == nil {
		r.cancelActive(sessionID)
	}
	return result, err
}

// Resume continues a paused session with the same active exact-scope grant.
func (r *Runtime) Resume(sessionID, grantID string) (Session, error) {
	return r.transition(sessionID, grantID, StatePaused, StateRunning)
}

// Cancel revokes the session grant, stops active work, and clears its result.
func (r *Runtime) Cancel(sessionID string) (Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.State == StateCancelled {
		return cloneSession(session), nil
	}
	if isTerminal(session.State) {
		return Session{}, ErrSessionConflict
	}
	revokeGrant(&session)
	markCancelled(&session)
	r.revokeSourceReadGrantsLocked(sessionID)
	if cancel := r.cancels[sessionID]; cancel != nil {
		cancel()
		delete(r.cancels, sessionID)
		delete(r.inferenceGrantIDs, sessionID)
	}
	if err := r.saveSessionLocked(&session); err != nil {
		r.sessions[sessionID] = cloneSession(session)
		return Session{}, err
	}
	r.sessions[sessionID] = cloneSession(session)
	return cloneSession(session), nil
}

// Revoke closes the exact scope grant and cancels any nonterminal work.
func (r *Runtime) Revoke(sessionID, grantID string) (Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.Grant.ID != grantID || grantID == "" {
		return Session{}, ErrGrantRevoked
	}
	if session.Grant.State == GrantRevoked {
		return cloneSession(session), nil
	}
	revokeGrant(&session)
	if !isTerminal(session.State) {
		markCancelled(&session)
	}
	r.revokeSourceReadGrantsLocked(sessionID)
	if cancel := r.cancels[sessionID]; cancel != nil {
		cancel()
		delete(r.cancels, sessionID)
		delete(r.inferenceGrantIDs, sessionID)
	}
	if err := r.saveSessionLocked(&session); err != nil {
		r.sessions[sessionID] = cloneSession(session)
		return Session{}, err
	}
	r.sessions[sessionID] = cloneSession(session)
	return cloneSession(session), nil
}

// Advance executes one deterministic adapter step. Revocation or cancellation
// while the adapter is running cancels its context and discards its result.
func (r *Runtime) Advance(ctx context.Context, sessionID, grantID string) (Session, error) {
	if r == nil || r.wakes == nil || r.adapter == nil || ctx == nil {
		return Session{}, ErrInvalidRequest
	}
	r.mu.Lock()
	session, ok := r.sessions[sessionID]
	if !ok {
		r.mu.Unlock()
		return Session{}, ErrSessionNotFound
	}
	if session.State != StateRunning {
		r.mu.Unlock()
		return Session{}, ErrSessionConflict
	}
	if session.InFlightStep != 0 {
		r.mu.Unlock()
		return Session{}, ErrSessionConflict
	}
	if grantID == "" || session.Grant.ID != grantID || session.Grant.State != GrantActive {
		r.mu.Unlock()
		return Session{}, ErrGrantRevoked
	}
	if r.cancels[sessionID] != nil {
		r.mu.Unlock()
		return Session{}, ErrSessionConflict
	}
	if ctx.Err() != nil {
		revokeGrant(&session)
		markCancelled(&session)
		r.revokeSourceReadGrantsLocked(sessionID)
		if err := r.saveSessionLocked(&session); err != nil {
			r.sessions[sessionID] = cloneSession(session)
			r.mu.Unlock()
			return Session{}, err
		}
		r.sessions[sessionID] = cloneSession(session)
		r.mu.Unlock()
		return cloneSession(session), nil
	}
	wakeID := session.WakeID
	step := session.Step + 1
	input := StepInput{
		SessionID:    session.ID,
		WakeID:       session.WakeID,
		EventID:      session.EventID,
		AgentID:      session.AgentID,
		ContextScope: append([]string(nil), session.ContextScope...),
		ToolScope:    append([]string(nil), session.ToolScope...),
		Step:         step,
	}
	session.InFlightStep = step
	session.UpdatedAt = time.Now().UTC()
	if err := r.saveSessionLocked(&session); err != nil {
		r.mu.Unlock()
		return Session{}, err
	}
	r.sessions[sessionID] = cloneSession(session)
	r.mu.Unlock()

	wakeSnapshot := r.wakes.RuntimeSnapshot()
	wake, ok := findQueuedWake(wakeSnapshot, wakeID)
	if !ok || wake.EventID != input.EventID || wake.AgentID != input.AgentID {
		r.cancelForStaleWake(sessionID, grantID)
		return Session{}, ErrWakeNotQueued
	}
	dispatchMetadata, metadataExists := uniqueEventMetadata(wakeSnapshot, wake.EventID)
	if !metadataExists || dispatchMetadata.Kind == "" || dispatchMetadata.Source == "" || len(dispatchMetadata.PayloadHash) != 64 || !lowerHex(dispatchMetadata.PayloadHash) {
		r.cancelForStaleWake(sessionID, grantID)
		return Session{}, ErrWakeNotQueued
	}
	input.EventKind, input.EventSource, input.PayloadSHA256 = authorizedEventMetadata(wakeSnapshot, wake, input.ContextScope, input.ToolScope)
	stepContext, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	session, ok = r.sessions[sessionID]
	if !ok {
		r.mu.Unlock()
		cancel()
		return Session{}, ErrSessionConflict
	}
	if session.State != StateRunning || session.Grant.ID != grantID || session.Grant.State != GrantActive || r.cancels[sessionID] != nil {
		// The step marker is committed before wake revalidation. If authority
		// changed during that check, the adapter was never dispatched; clear the
		// marker so this cancelled or paused checkpoint cannot look in flight.
		if session.InFlightStep == step {
			session.InFlightStep = 0
			session.UpdatedAt = time.Now().UTC()
			if err := r.saveSessionLocked(&session); err != nil {
				r.sessions[sessionID] = cloneSession(session)
				r.mu.Unlock()
				cancel()
				return Session{}, err
			}
			r.sessions[sessionID] = cloneSession(session)
		}
		r.mu.Unlock()
		cancel()
		return Session{}, ErrSessionConflict
	}
	r.cancels[sessionID] = cancel
	r.mu.Unlock()

	stepResult, err := r.adapter.Advance(stepContext, input)
	contextErr := stepContext.Err()
	cancel()
	if err == nil && contextErr != nil {
		err = contextErr
	}
	if err == nil {
		stepResult, err = normalizeStepResult(step, stepResult)
	}
	// A wake can be cancelled independently while an adapter is running. A
	// result from that now-stale wake or source version must never advance the
	// retained checkpoint.
	wakeSnapshot = r.wakes.RuntimeSnapshot()
	currentWake, wakeStillQueued := findQueuedWake(wakeSnapshot, wakeID)
	wakeIdentityMatches := wakeStillQueued && currentWake.EventID == input.EventID && currentWake.AgentID == input.AgentID
	currentMetadata, currentMetadataExists := uniqueEventMetadata(wakeSnapshot, input.EventID)
	sourceVersionStillCurrent := wakeIdentityMatches && currentMetadataExists &&
		currentMetadata.Kind == dispatchMetadata.Kind && currentMetadata.Source == dispatchMetadata.Source &&
		currentMetadata.PayloadHash == dispatchMetadata.PayloadHash
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok = r.sessions[sessionID]
	if !ok {
		delete(r.cancels, sessionID)
		return Session{}, ErrSessionNotFound
	}
	delete(r.cancels, sessionID)
	if session.State == StateCancelled || session.Grant.State == GrantRevoked || session.State == StatePaused {
		session.InFlightStep = 0
		session.UpdatedAt = time.Now().UTC()
		if err := r.saveSessionLocked(&session); err != nil {
			return Session{}, err
		}
		r.sessions[sessionID] = cloneSession(session)
		return cloneSession(session), nil
	}
	if session.State != StateRunning || session.Grant.ID != grantID || session.Grant.State != GrantActive {
		return Session{}, ErrSessionConflict
	}
	// The caller context can be cancelled after the adapter returns and after
	// contextErr above is sampled, while the wake catalog is being rechecked.
	// Recheck under the session lock immediately before committing this step so
	// that a late cancellation cannot retain a stale checkpoint or result.
	if ctx.Err() != nil {
		revokeGrant(&session)
		markCancelled(&session)
		session.InFlightStep = 0
		r.revokeSourceReadGrantsLocked(sessionID)
		if err := r.saveSessionLocked(&session); err != nil {
			return Session{}, err
		}
		r.sessions[sessionID] = cloneSession(session)
		return cloneSession(session), nil
	}
	if !wakeIdentityMatches {
		revokeGrant(&session)
		markCancelled(&session)
		session.InFlightStep = 0
		r.revokeSourceReadGrantsLocked(sessionID)
		if err := r.saveSessionLocked(&session); err != nil {
			return Session{}, err
		}
		r.sessions[sessionID] = cloneSession(session)
		return cloneSession(session), nil
	}
	if !sourceVersionStillCurrent {
		revokeGrant(&session)
		session.State = StateFailed
		session.FailureCode = "source_version_changed"
		session.Result = nil
		session.InFlightStep = 0
		session.UpdatedAt = time.Now().UTC()
		r.revokeSourceReadGrantsLocked(sessionID)
		if err := r.saveSessionLocked(&session); err != nil {
			return Session{}, err
		}
		r.sessions[sessionID] = cloneSession(session)
		return cloneSession(session), nil
	}
	if err != nil {
		session.InFlightStep = 0
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			revokeGrant(&session)
			markCancelled(&session)
		} else {
			revokeGrant(&session)
			session.State = StateFailed
			session.FailureCode = "synthetic_step_failed"
			session.UpdatedAt = time.Now().UTC()
		}
		r.revokeSourceReadGrantsLocked(sessionID)
		if saveErr := r.saveSessionLocked(&session); saveErr != nil {
			return Session{}, saveErr
		}
		r.sessions[sessionID] = cloneSession(session)
		return cloneSession(session), nil
	}
	session.Step = step
	session.InFlightStep = 0
	session.UpdatedAt = time.Now().UTC()
	if step >= 2 {
		session.State = StateCompleted
		session.Result = &stepResult
		r.revokeSourceReadGrantsLocked(sessionID)
	}
	if err := r.saveSessionLocked(&session); err != nil {
		return Session{}, err
	}
	r.sessions[sessionID] = cloneSession(session)
	return cloneSession(session), nil
}

// Get returns a defensive copy of one runtime session record.
func (r *Runtime) Get(sessionID string) (Session, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, ok := r.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	return cloneSession(session), nil
}

// Overview returns defensive copies and states that restart recovery is unavailable.
func (r *Runtime) Overview() Overview {
	r.mu.RLock()
	defer r.mu.RUnlock()
	sessions := make([]Session, 0, len(r.sessions))
	for _, session := range r.sessions {
		sessions = append(sessions, cloneSession(session))
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].CreatedAt.Before(sessions[j].CreatedAt) })
	if r.repository != nil {
		return Overview{Retention: PersistentSessionRetention, Recovery: PersistentSessionRecovery, Qualification: PersistentSessionQualification, StoreID: r.storeID, Revision: r.repositoryRevision, Sessions: sessions}
	}
	return Overview{Retention: SessionRetention, Recovery: SessionRecovery, Sessions: sessions}
}

func (r *Runtime) transition(sessionID, grantID, from, to string) (Session, error) {
	if r == nil || r.wakes == nil {
		return Session{}, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	if session.Grant.ID != grantID || grantID == "" || session.Grant.State != GrantActive {
		return Session{}, ErrGrantRevoked
	}
	if session.State != from {
		return Session{}, ErrSessionConflict
	}
	// Pause can cancel an adapter context without stopping an adapter that
	// ignores cancellation. Do not resume a session until Advance has returned
	// and cleared its in-flight marker, or the old step could overlap a resumed
	// one and commit against the same checkpoint.
	if to == StateRunning && r.cancels[sessionID] != nil {
		return Session{}, ErrSessionConflict
	}
	if !wakeStillMatchesSession(r.wakes, session) {
		revokeGrant(&session)
		markCancelled(&session)
		r.revokeSourceReadGrantsLocked(sessionID)
		if cancel := r.cancels[sessionID]; cancel != nil {
			cancel()
			delete(r.cancels, sessionID)
			delete(r.inferenceGrantIDs, sessionID)
		}
		if err := r.saveSessionLocked(&session); err != nil {
			r.sessions[sessionID] = cloneSession(session)
			return Session{}, err
		}
		r.sessions[sessionID] = cloneSession(session)
		return Session{}, ErrWakeNotQueued
	}
	session.State = to
	session.UpdatedAt = time.Now().UTC()
	if to == StatePaused {
		r.revokeSourceReadGrantsLocked(sessionID)
	}
	if err := r.saveSessionLocked(&session); err != nil {
		return Session{}, err
	}
	r.sessions[sessionID] = cloneSession(session)
	return cloneSession(session), nil
}

func (r *Runtime) cancelForStaleWake(sessionID, grantID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessions[sessionID]
	if !ok || session.Grant.ID != grantID || session.Grant.State != GrantActive || isTerminal(session.State) {
		return
	}
	revokeGrant(&session)
	markCancelled(&session)
	session.InFlightStep = 0
	r.revokeSourceReadGrantsLocked(sessionID)
	if cancel := r.cancels[sessionID]; cancel != nil {
		cancel()
		delete(r.cancels, sessionID)
		delete(r.inferenceGrantIDs, sessionID)
	}
	if err := r.saveSessionLocked(&session); err != nil {
		r.sessions[sessionID] = cloneSession(session)
		return
	}
	r.sessions[sessionID] = cloneSession(session)
}

func (r *Runtime) cancelActive(sessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cancel := r.cancels[sessionID]; cancel != nil {
		cancel()
	}
}

func (r *Runtime) finishSourceReadFailure(sessionID, grantID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	grant, ok := r.sourceReadGrants[grantID]
	if !ok {
		return
	}
	grant.inFlight = false
	r.sourceReadGrants[grantID] = grant
	if cancel := r.cancels[sessionID]; cancel != nil {
		cancel()
		delete(r.cancels, sessionID)
	}
}

func (r *Runtime) sourceReadWasRevoked(grantID string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	grant, ok := r.sourceReadGrants[grantID]
	return ok && grant.grant.State == SourceReadGrantRevoked
}

func (r *Runtime) sourceReadAuthorizationCurrent(sessionID, sessionGrantID, sourceGrantID string, approved Session, reference SourceReference) bool {
	r.mu.RLock()
	currentSession, sessionOK := r.sessions[sessionID]
	currentGrant, grantOK := r.sourceReadGrants[sourceGrantID]
	valid := sessionOK && grantOK && currentSession.ID == approved.ID && currentSession.WakeID == approved.WakeID &&
		currentSession.EventID == approved.EventID && currentSession.AgentID == approved.AgentID && currentSession.State == StateRunning &&
		currentSession.Grant.ID == sessionGrantID && currentSession.Grant.State == GrantActive && sameActiveSessionScope(currentSession, approved) &&
		currentGrant.sessionID == sessionID && currentGrant.sessionGrantID == sessionGrantID &&
		currentGrant.grant.State == SourceReadGrantConsumed && currentGrant.inFlight && sourceReferenceFromGrant(currentGrant.grant) == reference
	if sessionOK {
		currentSession = cloneSession(currentSession)
	}
	r.mu.RUnlock()
	if !valid || r.wakes == nil {
		return false
	}
	return sessionAllowsExactSource(r.wakes.RuntimeSnapshot(), currentSession, reference)
}

func validActiveSessionScope(session Session, grantID string) bool {
	if grantID == "" || session.Grant.ID != grantID || session.Grant.State != GrantActive {
		return false
	}
	contextScope, err := normalizeScope(session.ContextScope)
	if err != nil || !equalStrings(contextScope, session.ContextScope) || !contains(contextScope, ScopeWakeReference) {
		return false
	}
	toolScope, err := normalizeTools(session.ToolScope, contextScope)
	return err == nil && equalStrings(toolScope, session.ToolScope) &&
		equalStrings(session.Grant.ContextScope, contextScope) && equalStrings(session.Grant.ToolScope, toolScope)
}

func sameActiveSessionScope(current, approved Session) bool {
	return validActiveSessionScope(current, approved.Grant.ID) && current.Grant.State == approved.Grant.State &&
		equalStrings(current.ContextScope, approved.ContextScope) && equalStrings(current.ToolScope, approved.ToolScope) &&
		equalStrings(current.Grant.ContextScope, approved.Grant.ContextScope) && equalStrings(current.Grant.ToolScope, approved.Grant.ToolScope)
}

func (r *Runtime) revokeSourceReadGrantsLocked(sessionID string) {
	now := r.sourceReadNow().UTC()
	for id, grant := range r.sourceReadGrants {
		if grant.sessionID != sessionID || grant.grant.State != SourceReadGrantActive && !grant.inFlight {
			continue
		}
		grant.grant.State = SourceReadGrantRevoked
		revokedAt := now
		grant.grant.RevokedAt = &revokedAt
		grant.inFlight = false
		if cancel := r.cancels[sessionID]; cancel != nil {
			cancel()
		}
		r.sourceReadGrants[id] = grant
	}
}

func findQueuedWake(snapshot agentcontext.RuntimeSnapshot, wakeID string) (agentcontext.RuntimeWakeReference, bool) {
	for _, wake := range snapshot.WakeReferences {
		if wake.ID == wakeID && wake.State == agentcontext.WakeStateQueued {
			return wake, true
		}
	}
	return agentcontext.RuntimeWakeReference{}, false
}

func authorizedEventMetadata(snapshot agentcontext.RuntimeSnapshot, wake agentcontext.RuntimeWakeReference, contextScope, toolScope []string) (string, string, string) {
	if !contains(contextScope, ScopeEventMetadata) || !contains(toolScope, ToolEventMetadataRead) {
		return "", "", ""
	}
	for _, event := range snapshot.EventMetadata {
		if event.ID == wake.EventID {
			return event.Kind, event.Source, event.PayloadHash
		}
	}
	return "", "", ""
}

func sessionAllowsExactSource(snapshot agentcontext.RuntimeSnapshot, session Session, reference SourceReference) bool {
	if session.EventID == "" || reference.EventID != session.EventID || !sessionHasExactSourceReadScope(session) {
		return false
	}
	wake, ok := findQueuedWake(snapshot, session.WakeID)
	if !ok || wake.EventID != session.EventID || wake.AgentID != session.AgentID {
		return false
	}
	metadata, ok := uniqueEventMetadata(snapshot, wake.EventID)
	return ok && metadata.Kind != "" && metadata.Source == reference.Source && metadata.PayloadHash == reference.PayloadSHA256
}

func sessionHasExactSourceReadScope(session Session) bool {
	return contains(session.ContextScope, ScopeWakeReference) &&
		contains(session.ContextScope, ScopeSourceContent) &&
		contains(session.ToolScope, ToolSourceContentRead)
}

// uniqueEventMetadata is an internal exact-binding check. It does not project
// metadata into an agent step; that remains controlled only by the separate
// event.metadata/event.metadata.read scope pair.
func uniqueEventMetadata(snapshot agentcontext.RuntimeSnapshot, eventID string) (agentcontext.RuntimeEventMetadata, bool) {
	var match agentcontext.RuntimeEventMetadata
	matches := 0
	for _, event := range snapshot.EventMetadata {
		if event.ID == eventID {
			match = event
			matches++
		}
	}
	return match, matches == 1
}

func validSourceReference(reference SourceReference) bool {
	if reference.ConnectorID == "" || len(reference.ConnectorID) > 80 || reference.AccountID == "" || len(reference.AccountID) > 128 || reference.Source == "" || len(reference.Source) > 80 || reference.EventID == "" || len(reference.EventID) > 128 || len(reference.PayloadSHA256) != 64 || strings.ToLower(reference.PayloadSHA256) != reference.PayloadSHA256 {
		return false
	}
	if !validLowerSHA256(reference.PayloadSHA256) {
		return false
	}
	if reference.ConnectorID == GmailSourceConnectorID {
		return reference.AccountID == GmailOwnerAccountID && reference.Source == GmailSourceReferenceSource &&
			validReferenceText(reference.SourceRef, 128) && validLowerSHA256(reference.SourceSHA256) &&
			validReferenceText(reference.MessageRef, 128) && reference.StartByte >= 0 && reference.EndByte > reference.StartByte &&
			reference.EndByte-reference.StartByte <= MaxSourceReadPassageBytes && validLowerSHA256(reference.PassageSHA256) &&
			validLowerSHA256(reference.AccountBindingSHA256) && validReferenceText(reference.OwnerSessionBinding, 256)
	}
	return reference.SourceRef == "" && reference.SourceSHA256 == "" && reference.MessageRef == "" && reference.StartByte == 0 &&
		reference.EndByte == 0 && reference.PassageSHA256 == "" && reference.AccountBindingSHA256 == "" && reference.OwnerSessionBinding == ""
}

func sourceReferenceFromGrant(grant SourceReadGrant) SourceReference {
	return SourceReference{
		ConnectorID:          grant.ConnectorID,
		AccountID:            grant.AccountID,
		Source:               grant.Source,
		EventID:              grant.EventID,
		PayloadSHA256:        grant.PayloadSHA256,
		SourceRef:            grant.SourceRef,
		SourceSHA256:         grant.SourceSHA256,
		MessageRef:           grant.MessageRef,
		StartByte:            grant.StartByte,
		EndByte:              grant.EndByte,
		PassageSHA256:        grant.PassageSHA256,
		AccountBindingSHA256: grant.AccountBindingSHA256,
		OwnerSessionBinding:  grant.OwnerSessionBinding,
	}
}

func sourceDocumentMatches(reference SourceReference, document SourceDocument) bool {
	if document.ConnectorID != reference.ConnectorID || document.AccountID != reference.AccountID || document.Source != reference.Source ||
		document.EventID != reference.EventID || document.PayloadSHA256 != reference.PayloadSHA256 || document.Kind == "" ||
		document.Subject == "" || document.Body == "" || document.Trust != "untrusted_event_content" {
		return false
	}
	if reference.ConnectorID != GmailSourceConnectorID {
		return document.SourceRef == "" && document.SourceSHA256 == "" && document.MessageRef == "" && document.StartByte == 0 &&
			document.EndByte == 0 && document.PassageSHA256 == "" && document.AccountBindingSHA256 == "" && document.OwnerSessionBinding == ""
	}
	body := []byte(document.Body)
	digest := sha256.Sum256(body)
	return document.SourceRef == reference.SourceRef && document.SourceSHA256 == reference.SourceSHA256 &&
		document.MessageRef == reference.MessageRef && document.StartByte == reference.StartByte && document.EndByte == reference.EndByte &&
		document.PassageSHA256 == reference.PassageSHA256 && document.AccountBindingSHA256 == reference.AccountBindingSHA256 &&
		document.OwnerSessionBinding == reference.OwnerSessionBinding && document.EndByte-document.StartByte == len(body) &&
		utf8.Valid(body) && hex.EncodeToString(digest[:]) == reference.PassageSHA256
}

func validLowerSHA256(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validReferenceText(value string, limit int) bool {
	if value == "" || len(value) > limit || strings.TrimSpace(value) != value || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func normalizeStepResult(step int, result StepResult) (StepResult, error) {
	switch step {
	case 1:
		if result.Status != "checkpoint" {
			return StepResult{}, errAdapterResult
		}
		return StepResult{Status: "checkpoint", Detail: "Synthetic session checkpoint completed within the granted read-only scope."}, nil
	case 2:
		if result.Status != "review_only" {
			return StepResult{}, errAdapterResult
		}
		return StepResult{Status: "review_only", Detail: "Synthetic review finished. No external action or persistent record was created."}, nil
	default:
		return StepResult{}, errAdapterResult
	}
}

func normalizeScope(values []string) ([]string, error) {
	if len(values) > 3 {
		return nil, ErrInvalidRequest
	}
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != ScopeWakeReference && value != ScopeEventMetadata && value != ScopeSourceContent || seen[value] {
			return nil, ErrInvalidRequest
		}
		seen[value] = true
		result = append(result, value)
	}
	sort.Strings(result)
	return result, nil
}

func normalizeTools(values, contextScope []string) ([]string, error) {
	if len(values) > 4 {
		return nil, ErrInvalidRequest
	}
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != ToolWakeStatusRead && value != ToolEventMetadataRead && value != ToolSourceContentRead && value != ToolLocalProposal || seen[value] {
			return nil, ErrInvalidRequest
		}
		if value == ToolEventMetadataRead && !contains(contextScope, ScopeEventMetadata) {
			return nil, ErrInvalidRequest
		}
		if value == ToolSourceContentRead && !contains(contextScope, ScopeSourceContent) {
			return nil, ErrInvalidRequest
		}
		seen[value] = true
		result = append(result, value)
	}
	sort.Strings(result)
	return result, nil
}

func contains(values []string, value string) bool {
	for _, current := range values {
		if current == value {
			return true
		}
	}
	return false
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func validPersistentStoreID(value string) bool {
	if len(value) != 35 || !strings.HasPrefix(value, "pp-") {
		return false
	}
	for _, char := range value[3:] {
		if char < '0' || char > '9' {
			if char < 'a' || char > 'f' {
				return false
			}
		}
	}
	return true
}

func validSessionState(value string) bool {
	switch value {
	case StateQueued, StateRunning, StatePaused, StateCompleted, StateFailed, StateCancelled:
		return true
	default:
		return false
	}
}

func validateStoredSession(session Session) error {
	if session.ID == "" || len(session.ID) > 128 || session.WakeID == "" || len(session.WakeID) > 128 || session.EventID == "" || session.AgentID == "" {
		return errors.New("missing session or wake identity")
	}
	if !validSessionState(session.State) || session.Step < 0 || session.Step > 2 || session.InFlightStep < 0 || session.InFlightStep > 2 || session.PersistenceRevision == 0 {
		return errors.New("unsupported state or revision")
	}
	if session.FailureCode != "" && session.FailureCode != "synthetic_step_failed" && session.FailureCode != "restart_interrupted_step" && session.FailureCode != "wake_missing_after_restart" && session.FailureCode != "source_version_changed" && session.FailureCode != taskContextExpiredFailureCode {
		return errors.New("unsupported failure code")
	}
	if session.Grant.ID != "" || session.Grant.State != GrantRevoked || session.Grant.RevokedAt == nil {
		return errors.New("persisted session contains a live capability")
	}
	contextScope, err := normalizeScope(session.ContextScope)
	if err != nil || !equalStrings(contextScope, session.ContextScope) || !contains(contextScope, ScopeWakeReference) {
		return errors.New("invalid persisted context scope")
	}
	toolScope, err := normalizeTools(session.ToolScope, contextScope)
	if err != nil || !equalStrings(toolScope, session.ToolScope) || len(toolScope) == 0 {
		return errors.New("invalid persisted tool scope")
	}
	if !equalStrings(session.Grant.ContextScope, contextScope) || !equalStrings(session.Grant.ToolScope, toolScope) {
		return errors.New("persisted grant scope does not match session scope")
	}
	if session.SourceRead != nil && session.SourceRead.GrantID != "" {
		return errors.New("persisted source receipt contains a live capability")
	}
	if !validTaskContextStepReceipts(session.TaskContextReceipts, session) {
		return errors.New("persisted task-context receipts are invalid")
	}
	if session.State == StateCompleted && (session.Step != 2 || session.Result == nil || session.InFlightStep != 0) {
		return errors.New("completed session has an inconsistent result")
	}
	if session.Result != nil {
		if session.Result.Status == taskContextReviewOnlyStatus {
			if !validTaskContextReviewOnlyResult(session, *session.Result) {
				return errors.New("persisted task-context review result is invalid")
			}
		} else {
			normalized, err := normalizeStepResult(session.Step, *session.Result)
			if err != nil || *session.Result != normalized {
				return errors.New("persisted result is not an approved synthetic result")
			}
		}
	}
	if session.Result != nil && !isTerminal(session.State) {
		return errors.New("nonterminal session contains a final result")
	}
	if (session.State == StateFailed) != (session.FailureCode != "") {
		return errors.New("failed state and failure code disagree")
	}
	if session.State == StateQueued && (session.Step != 0 || session.InFlightStep != 0 || session.Result != nil) {
		return errors.New("queued session contains execution output")
	}
	if session.State == StateCancelled && session.Result != nil {
		return errors.New("cancelled session contains a result")
	}
	if !session.CreatedAt.IsZero() && !session.UpdatedAt.IsZero() && session.UpdatedAt.Before(session.CreatedAt) {
		return errors.New("session update predates creation")
	}
	if session.SourceRead != nil && (session.SourceRead.Status != "source_read" || session.SourceRead.EventID != session.EventID || session.SourceRead.Source == "" || len(session.SourceRead.PayloadSHA256) != 64 || !lowerHex(session.SourceRead.PayloadSHA256) || len(session.SourceRead.ContentSHA256) != 64 || !lowerHex(session.SourceRead.ContentSHA256) || session.SourceRead.ContentBytes < 1 || session.SourceRead.ProcessedAt.IsZero()) {
		return errors.New("persisted source receipt does not match the session")
	}
	return nil
}

func lowerHex(value string) bool {
	for _, char := range value {
		if char < '0' || char > '9' {
			if char < 'a' || char > 'f' {
				return false
			}
		}
	}
	return true
}

func sessionRecoveryNeeded(before, after Session) bool {
	if before.State != after.State || before.FailureCode != after.FailureCode || before.InFlightStep != after.InFlightStep ||
		before.Grant.ID != after.Grant.ID || before.Grant.State != after.Grant.State || before.Grant.RevokedAt == nil {
		return true
	}
	return before.SourceRead != nil && after.SourceRead != nil && before.SourceRead.GrantID != after.SourceRead.GrantID
}

// wakeStillMatchesSession rejects a missing, duplicated, or rebound wake before
// a stored scope can be reauthorized or a session can enter running state.
func wakeStillMatchesSession(wakes WakeCatalog, session Session) bool {
	if wakes == nil || session.WakeID == "" || session.EventID == "" || session.AgentID == "" {
		return false
	}
	matches := 0
	for _, wake := range wakes.RuntimeSnapshot().WakeReferences {
		if wake.ID != session.WakeID {
			continue
		}
		matches++
		if wake.State != agentcontext.WakeStateQueued || wake.EventID != session.EventID || wake.AgentID != session.AgentID {
			return false
		}
	}
	return matches == 1
}

func timePtr(value time.Time) *time.Time {
	return &value
}

func cloneSession(session Session) Session {
	session.ContextScope = append([]string(nil), session.ContextScope...)
	session.ToolScope = append([]string(nil), session.ToolScope...)
	session.Grant.ContextScope = append([]string(nil), session.Grant.ContextScope...)
	session.Grant.ToolScope = append([]string(nil), session.Grant.ToolScope...)
	if session.Grant.RevokedAt != nil {
		revokedAt := *session.Grant.RevokedAt
		session.Grant.RevokedAt = &revokedAt
	}
	if session.Result != nil {
		result := *session.Result
		session.Result = &result
	}
	if session.SourceRead != nil {
		receipt := *session.SourceRead
		session.SourceRead = &receipt
	}
	session.TaskContextReceipts = append([]TaskContextStepReceipt(nil), session.TaskContextReceipts...)
	return session
}

func cloneSourceReadGrant(grant SourceReadGrant) SourceReadGrant {
	if grant.RevokedAt != nil {
		revokedAt := *grant.RevokedAt
		grant.RevokedAt = &revokedAt
	}
	if grant.ConsumedAt != nil {
		consumedAt := *grant.ConsumedAt
		grant.ConsumedAt = &consumedAt
	}
	return grant
}

func markCancelled(session *Session) {
	session.State = StateCancelled
	session.FailureCode = ""
	session.Result = nil
	session.UpdatedAt = time.Now().UTC()
}

func revokeGrant(session *Session) {
	now := time.Now().UTC()
	session.Grant.State = GrantRevoked
	session.Grant.RevokedAt = &now
	session.UpdatedAt = now
}

func isTerminal(state string) bool {
	return state == StateCompleted || state == StateFailed || state == StateCancelled
}

func newID(prefix string) (string, error) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw[:])
	return prefix + "_" + hex.EncodeToString(digest[:12]), nil
}
