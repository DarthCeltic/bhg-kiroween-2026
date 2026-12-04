package context

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxEventBodyBytes = 16 << 10

var (
	ErrInvalidEvent         = errors.New("invalid event")
	ErrEventNotFound        = errors.New("event not found")
	ErrDuplicateEvent       = errors.New("event already received")
	ErrEventConflict        = errors.New("event identity was reused with different content")
	ErrAgentNotFound        = errors.New("agent profile not found")
	ErrInvalidSubscriptions = errors.New("agent subscriptions are invalid")
	ErrWakeNotFound         = errors.New("wake request not found")
	ErrWakeNotQueued        = errors.New("wake request is no longer queued")
	ErrNoWakeSubscribers    = errors.New("no agent profile is subscribed to this wake event")
)

const MaxAgentSubscriptions = 7

const (
	EventKindWatchSourceChanged = "watch.source.changed"
	EventSourceLocalWatch       = "local.watch"
)

const (
	WakeSleeping              = "sleeping"
	WakeQueued                = "wake_queued"
	WakeStateQueued           = "queued_for_runtime"
	WakeStateCancelled        = "cancelled_before_runtime"
	WakeStateReviewRequired   = "completed_review_only"
	WakeSessionInitialized    = "initialized_waiting_for_runtime"
	WakeSessionCancelled      = "cancelled_before_runtime"
	WakeSessionReviewRequired = "analysis_complete_review_required"
	WakeReviewRequired        = "review_required"
)

type EventInput struct {
	Kind       string `json:"kind"`
	Source     string `json:"source"`
	ExternalID string `json:"external_id"`
	Subject    string `json:"subject"`
	Body       string `json:"body"`
}

// SourceReferenceInput queues a wake for an owner-scoped source already held
// by a protected connector store. It deliberately has no subject or body.
type SourceReferenceInput struct {
	SourceRef    string
	SourceSHA256 string
}

// WatchSourceChangedInput identifies one exact digest transition in an
// owner-managed Watch entry. It intentionally has no filename or source text.
type WatchSourceChangedInput struct {
	WatchID           string
	BaselineVersionID string
	BaselineSourceID  string
	BaselineSHA256    string
	CurrentVersionID  string
	CurrentSourceID   string
	CurrentSHA256     string
}

// Event records an untrusted trigger envelope. A wake session stores only an
// event reference and scoped digest; the body is not copied to a runtime.
type Event struct {
	ID                      string    `json:"id"`
	Kind                    string    `json:"kind"`
	Source                  string    `json:"source"`
	ExternalID              string    `json:"external_id,omitempty"`
	Subject                 string    `json:"subject"`
	Body                    string    `json:"body"`
	PayloadHash             string    `json:"payload_sha256"`
	ReferenceOnly           bool      `json:"reference_only,omitempty"`
	ReferencedPayloadSHA256 string    `json:"referenced_payload_sha256,omitempty"`
	ReceivedAt              time.Time `json:"received_at"`
	Trust                   string    `json:"trust"`
}

type Agent struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Subscriptions      []string `json:"subscriptions"`
	ContextScope       string   `json:"context_scope"`
	State              string   `json:"state"`
	CurrentWakeRequest string   `json:"current_wake_request,omitempty"`
}

type WakeRequest struct {
	ID            string        `json:"id"`
	SessionID     string        `json:"session_id"`
	SessionState  string        `json:"session_state"`
	EventID       string        `json:"event_id"`
	AgentID       string        `json:"agent_id"`
	State         string        `json:"state"`
	ContextPolicy string        `json:"context_policy"`
	ContextDigest string        `json:"context_digest"`
	CreatedAt     time.Time     `json:"created_at"`
	CancelledAt   *time.Time    `json:"cancelled_at,omitempty"`
	Analysis      *WakeAnalysis `json:"analysis,omitempty"`
}

type WakeOverview struct {
	Events       []Event       `json:"events"`
	Agents       []Agent       `json:"agents"`
	WakeRequests []WakeRequest `json:"wake_requests"`
	Runtime      string        `json:"runtime"`
}

// RuntimeWakeReference exposes only IDs and queue state to the bounded agent
// runtime. It intentionally contains no event content or analysis payload.
type RuntimeWakeReference struct {
	ID      string `json:"id"`
	EventID string `json:"event_id"`
	AgentID string `json:"agent_id"`
	State   string `json:"state"`
}

// RuntimeEventMetadata is the explicitly narrow event projection available to
// a runtime session when its exact scope allows metadata inspection.
type RuntimeEventMetadata struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Source      string `json:"source"`
	PayloadHash string `json:"payload_sha256"`
}

// RuntimeSnapshot contains only wake references and explicitly safe event
// metadata. Unlike WakeOverview, it never copies event subject/body, external
// IDs, timestamps, trust fields, or analysis payloads into the runtime.
type RuntimeSnapshot struct {
	WakeReferences []RuntimeWakeReference `json:"wake_references"`
	EventMetadata  []RuntimeEventMetadata `json:"event_metadata"`
}

type WakeReceipt struct {
	Event        Event         `json:"event"`
	WakeRequests []WakeRequest `json:"wake_requests"`
	Duplicate    bool          `json:"duplicate"`
}

type WakeRecipient struct {
	AgentID   string `json:"agent_id"`
	Name      string `json:"name"`
	State     string `json:"state"`
	WillMatch bool   `json:"will_match"`
}

type WakeRecipientPreview struct {
	EventKind string          `json:"event_kind"`
	Profiles  []WakeRecipient `json:"profiles"`
}

type WakeCancellationReceipt struct {
	WakeRequest WakeRequest `json:"wake_request"`
	Changed     bool        `json:"changed"`
}

type WakeCoordinator struct {
	mu        sync.RWMutex
	events    []Event
	agents    map[string]Agent
	wakes     []WakeRequest
	eventKeys map[string]string
}

func NewWakeCoordinator() *WakeCoordinator {
	profiles := []Agent{
		{
			ID:            "commitments-reviewer",
			Name:          "Commitments reviewer",
			Subscriptions: []string{"email.message.received", "agreement.amended"},
			ContextScope:  "commitments; source and agreement context only after runtime and owner scope checks",
			State:         WakeSleeping,
		},
		{
			ID:            "continuity-curator",
			Name:          "Continuity curator",
			Subscriptions: []string{"context.changed", "agent.handoff.received"},
			ContextScope:  "continuity; selected owner context only after runtime and owner scope checks",
			State:         WakeSleeping,
		},
		{
			ID:            "event-triage",
			Name:          "Event triage",
			Subscriptions: []string{"email.message.received", "source.imported"},
			ContextScope:  "event metadata only; message body is not automatically shared",
			State:         WakeSleeping,
		},
	}
	agents := make(map[string]Agent, len(profiles))
	for _, profile := range profiles {
		profile.Subscriptions = append([]string(nil), profile.Subscriptions...)
		agents[profile.ID] = profile
	}
	return &WakeCoordinator{
		agents:    agents,
		eventKeys: make(map[string]string),
	}
}

func (c *WakeCoordinator) Receive(input EventInput) (WakeReceipt, error) {
	input.Kind = strings.TrimSpace(input.Kind)
	input.Source = strings.TrimSpace(input.Source)
	input.ExternalID = strings.TrimSpace(input.ExternalID)
	input.Subject = strings.TrimSpace(input.Subject)
	if !validEventKind(input.Kind) || !validSource(input.Source) || input.Kind == EventKindWatchSourceChanged {
		return WakeReceipt{}, ErrInvalidEvent
	}
	if err := validateEventText(input.ExternalID, 200); err != nil {
		return WakeReceipt{}, err
	}
	if err := validateEventText(input.Subject, 512); err != nil {
		return WakeReceipt{}, err
	}
	if err := validateEventText(input.Body, MaxEventBodyBytes); err != nil {
		return WakeReceipt{}, err
	}
	if len(input.Body) == 0 {
		return WakeReceipt{}, fmt.Errorf("%w: event body is empty", ErrInvalidEvent)
	}
	return c.receive(input, false, "", false)
}

// ReceiveSourceReference queues subscribed agents with only a protected
// connector reference and source digest. The referenced bytes remain in the
// connector store and cannot be passed through local event-model analysis.
func (c *WakeCoordinator) ReceiveSourceReference(input SourceReferenceInput) (WakeReceipt, error) {
	input.SourceRef = strings.TrimSpace(input.SourceRef)
	input.SourceSHA256 = strings.ToLower(strings.TrimSpace(input.SourceSHA256))
	if len(input.SourceRef) == 0 || len(input.SourceRef) > 128 || validateEventText(input.SourceRef, 128) != nil || !validSHA256(input.SourceSHA256) {
		return WakeReceipt{}, ErrInvalidEvent
	}
	return c.receive(EventInput{
		Kind:       "email.message.received",
		Source:     "gmail.connector",
		ExternalID: input.SourceRef,
		Subject:    "A protected Gmail source is available for owner-authorized review",
	}, true, input.SourceSHA256, false)
}

// ReceiveWatchSourceChanged queues one metadata-only wake for an exact Watch
// digest transition. It only routes profiles that explicitly subscribed to
// watch.source.changed; generic event intake cannot construct this reference.
func (c *WakeCoordinator) ReceiveWatchSourceChanged(input WatchSourceChangedInput) (WakeReceipt, error) {
	if c == nil {
		return WakeReceipt{}, ErrInvalidEvent
	}
	eventInput, err := watchSourceChangedEventInput(input)
	if err != nil {
		return WakeReceipt{}, err
	}
	return c.receive(eventInput, true, input.CurrentSHA256, true)
}

// FindWatchSourceChanged returns the retained queue state for one exact Watch
// version pair without exposing source text or accepting caller event fields.
func (c *WakeCoordinator) FindWatchSourceChanged(input WatchSourceChangedInput) (WakeReceipt, bool, error) {
	if c == nil {
		return WakeReceipt{}, false, ErrInvalidEvent
	}
	eventInput, err := watchSourceChangedEventInput(input)
	if err != nil {
		return WakeReceipt{}, false, err
	}
	expectedHash := eventPayloadHash(eventInput, input.CurrentSHA256)
	key := eventInput.Source + "\x00" + eventInput.ExternalID

	c.mu.RLock()
	defer c.mu.RUnlock()
	eventID, ok := c.eventKeys[key]
	if !ok {
		return WakeReceipt{}, false, nil
	}
	for _, event := range c.events {
		if event.ID != eventID {
			continue
		}
		if event.PayloadHash != expectedHash {
			return WakeReceipt{}, false, ErrEventConflict
		}
		return WakeReceipt{Event: event, WakeRequests: c.wakesForEvent(eventID), Duplicate: true}, true, nil
	}
	return WakeReceipt{}, false, ErrEventNotFound
}

func (c *WakeCoordinator) receive(input EventInput, referenceOnly bool, referencedPayloadSHA256 string, requireSubscribers bool) (WakeReceipt, error) {
	if input.ExternalID == "" {
		id, err := randomID("evt")
		if err != nil {
			return WakeReceipt{}, err
		}
		input.ExternalID = id
	}
	key := input.Source + "\x00" + input.ExternalID
	payloadHash := eventPayloadHash(input, referencedPayloadSHA256)

	c.mu.Lock()
	defer c.mu.Unlock()
	if eventID, exists := c.eventKeys[key]; exists {
		for _, event := range c.events {
			if event.ID == eventID {
				if event.PayloadHash != payloadHash {
					return WakeReceipt{}, ErrEventConflict
				}
				return WakeReceipt{Event: event, WakeRequests: c.wakesForEvent(eventID), Duplicate: true}, nil
			}
		}
	}
	eventID, err := randomID("evt")
	if err != nil {
		return WakeReceipt{}, err
	}
	event := Event{
		ID:                      eventID,
		Kind:                    input.Kind,
		Source:                  input.Source,
		ExternalID:              input.ExternalID,
		Subject:                 input.Subject,
		Body:                    input.Body,
		PayloadHash:             payloadHash,
		ReferenceOnly:           referenceOnly,
		ReferencedPayloadSHA256: referencedPayloadSHA256,
		ReceivedAt:              time.Now().UTC(),
		Trust:                   "untrusted_event_content",
	}
	if referenceOnly {
		event.Trust = "untrusted_source_reference"
	}
	matching := matchingAgents(c.agents, input.Kind)
	if requireSubscribers && len(matching) == 0 {
		return WakeReceipt{}, ErrNoWakeSubscribers
	}
	created := make([]WakeRequest, 0, len(matching))
	for _, agent := range matching {
		agentID := agent.ID
		wakeID, idErr := randomID("wake")
		if idErr != nil {
			return WakeReceipt{}, idErr
		}
		sessionID, idErr := randomID("ses")
		if idErr != nil {
			return WakeReceipt{}, idErr
		}
		contextMaterial := event.ID + "\n" + event.Kind + "\n" + event.PayloadHash + "\n" + agent.ID + "\n" + agent.ContextScope
		contextDigest := sha256.Sum256([]byte(contextMaterial))
		wake := WakeRequest{
			ID:            wakeID,
			SessionID:     sessionID,
			SessionState:  WakeSessionInitialized,
			EventID:       event.ID,
			AgentID:       agentID,
			State:         WakeStateQueued,
			ContextPolicy: agent.ContextScope,
			ContextDigest: hex.EncodeToString(contextDigest[:]),
			CreatedAt:     event.ReceivedAt,
		}
		created = append(created, wake)
	}
	c.events = append(c.events, event)
	c.eventKeys[key] = eventID
	for _, wake := range created {
		agent := c.agents[wake.AgentID]
		c.wakes = append(c.wakes, wake)
		agent.State = WakeQueued
		agent.CurrentWakeRequest = wake.ID
		c.agents[wake.AgentID] = agent
	}
	return WakeReceipt{Event: event, WakeRequests: created}, nil
}

func watchSourceChangedEventInput(input WatchSourceChangedInput) (EventInput, error) {
	if !validOpaqueID(input.WatchID, "watch-") || !validOpaqueID(input.BaselineVersionID, "version-") || !validOpaqueID(input.CurrentVersionID, "version-") ||
		!validOpaqueID(input.BaselineSourceID, "src_") || !validOpaqueID(input.CurrentSourceID, "src_") ||
		input.BaselineVersionID == input.CurrentVersionID || input.BaselineSourceID == input.CurrentSourceID ||
		!validSHA256(input.BaselineSHA256) || !validSHA256(input.CurrentSHA256) ||
		input.BaselineSHA256 != strings.ToLower(input.BaselineSHA256) || input.CurrentSHA256 != strings.ToLower(input.CurrentSHA256) ||
		input.BaselineSHA256 == input.CurrentSHA256 {
		return EventInput{}, ErrInvalidEvent
	}
	payload, err := json.Marshal(struct {
		WatchID           string `json:"watch_id"`
		BaselineVersionID string `json:"baseline_version_id"`
		BaselineSourceID  string `json:"baseline_source_id"`
		BaselineSHA256    string `json:"baseline_sha256"`
		CurrentVersionID  string `json:"current_version_id"`
		CurrentSourceID   string `json:"current_source_id"`
		CurrentSHA256     string `json:"current_sha256"`
	}{
		WatchID: input.WatchID, BaselineVersionID: input.BaselineVersionID,
		BaselineSourceID: input.BaselineSourceID, BaselineSHA256: input.BaselineSHA256,
		CurrentVersionID: input.CurrentVersionID, CurrentSourceID: input.CurrentSourceID,
		CurrentSHA256: input.CurrentSHA256,
	})
	if err != nil {
		return EventInput{}, fmt.Errorf("encode Watch change reference: %w", err)
	}
	keyMaterial := input.WatchID + "\n" + input.CurrentVersionID
	keyDigest := sha256.Sum256([]byte(keyMaterial))
	return EventInput{
		Kind:       EventKindWatchSourceChanged,
		Source:     EventSourceLocalWatch,
		ExternalID: "watch-change:" + hex.EncodeToString(keyDigest[:]),
		Subject:    "A watched source changed by exact digest",
		Body:       string(payload),
	}, nil
}

func validOpaqueID(value, prefix string) bool {
	if !strings.HasPrefix(value, prefix) || len(value) != len(prefix)+32 {
		return false
	}
	_, err := hex.DecodeString(value[len(prefix):])
	return err == nil && value[len(prefix):] == strings.ToLower(value[len(prefix):])
}

func eventPayloadHash(input EventInput, referencedPayloadSHA256 string) string {
	material := input.Kind + "\n" + input.Source + "\n" + input.ExternalID + "\n" + input.Subject + "\n" + input.Body + "\n" + referencedPayloadSHA256
	payloadDigest := sha256.Sum256([]byte(material))
	return hex.EncodeToString(payloadDigest[:])
}

// EventByID returns one immutable session event for an explicit owner review
// or a separately authorized domain handoff. Event bodies remain untrusted.
func (c *WakeCoordinator) EventByID(eventID string) (Event, error) {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" || len(eventID) > 128 {
		return Event{}, ErrEventNotFound
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, event := range c.events {
		if event.ID == eventID {
			return event, nil
		}
	}
	return Event{}, ErrEventNotFound
}

// PreviewRecipients reports the current subscription match without retaining
// an event, creating wake requests, or changing profile state. Route handling
// must recheck subscriptions when the owner submits the event.
func (c *WakeCoordinator) PreviewRecipients(kind string) (WakeRecipientPreview, error) {
	kind = strings.TrimSpace(kind)
	if !validEventKind(kind) {
		return WakeRecipientPreview{}, ErrInvalidEvent
	}

	c.mu.RLock()
	defer c.mu.RUnlock()
	profiles := make([]WakeRecipient, 0, len(c.agents))
	for _, agent := range c.agents {
		profiles = append(profiles, WakeRecipient{
			AgentID:   agent.ID,
			Name:      agent.Name,
			State:     agent.State,
			WillMatch: subscribed(agent.Subscriptions, kind),
		})
	}
	sort.Slice(profiles, func(i, j int) bool { return profiles[i].AgentID < profiles[j].AgentID })
	return WakeRecipientPreview{EventKind: kind, Profiles: profiles}, nil
}

func (c *WakeCoordinator) Overview() WakeOverview {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result := WakeOverview{
		Events:       append(make([]Event, 0, len(c.events)), c.events...),
		Agents:       make([]Agent, 0, len(c.agents)),
		WakeRequests: append(make([]WakeRequest, 0, len(c.wakes)), c.wakes...),
		Runtime:      "not_configured",
	}
	for _, agent := range c.agents {
		result.Agents = append(result.Agents, cloneAgent(agent))
	}
	for index := range result.WakeRequests {
		result.WakeRequests[index] = cloneWakeRequest(result.WakeRequests[index])
	}
	sort.Slice(result.Agents, func(i, j int) bool { return result.Agents[i].ID < result.Agents[j].ID })
	sort.Slice(result.Events, func(i, j int) bool { return result.Events[i].ReceivedAt.After(result.Events[j].ReceivedAt) })
	sort.Slice(result.WakeRequests, func(i, j int) bool {
		if result.WakeRequests[i].CreatedAt.Equal(result.WakeRequests[j].CreatedAt) {
			return result.WakeRequests[i].ID < result.WakeRequests[j].ID
		}
		return result.WakeRequests[i].CreatedAt.After(result.WakeRequests[j].CreatedAt)
	})
	return result
}

// RuntimeSnapshot returns only the projections needed by the bounded runtime.
func (c *WakeCoordinator) RuntimeSnapshot() RuntimeSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()

	snapshot := RuntimeSnapshot{
		WakeReferences: make([]RuntimeWakeReference, 0, len(c.wakes)),
		EventMetadata:  make([]RuntimeEventMetadata, 0, len(c.events)),
	}
	for _, wake := range c.wakes {
		snapshot.WakeReferences = append(snapshot.WakeReferences, RuntimeWakeReference{
			ID:      wake.ID,
			EventID: wake.EventID,
			AgentID: wake.AgentID,
			State:   wake.State,
		})
	}
	for _, event := range c.events {
		snapshot.EventMetadata = append(snapshot.EventMetadata, RuntimeEventMetadata{
			ID:          event.ID,
			Kind:        event.Kind,
			Source:      event.Source,
			PayloadHash: event.PayloadHash,
		})
	}
	sort.Slice(snapshot.WakeReferences, func(i, j int) bool {
		return snapshot.WakeReferences[i].ID < snapshot.WakeReferences[j].ID
	})
	sort.Slice(snapshot.EventMetadata, func(i, j int) bool {
		return snapshot.EventMetadata[i].ID < snapshot.EventMetadata[j].ID
	})
	return snapshot
}

// SetAgentSubscriptions updates only future event matching for an existing
// profile. Already queued wake requests and retained events are unchanged.
func (c *WakeCoordinator) SetAgentSubscriptions(agentID string, subscriptions []string) (Agent, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || len(agentID) > 128 {
		return Agent{}, ErrAgentNotFound
	}
	requested := append([]string(nil), subscriptions...)
	if len(requested) > MaxAgentSubscriptions {
		return Agent{}, ErrInvalidSubscriptions
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	agent, ok := c.agents[agentID]
	if !ok {
		return Agent{}, ErrAgentNotFound
	}

	next := make([]string, 0, len(requested))
	seen := make(map[string]bool, len(requested))
	for _, rawKind := range requested {
		kind := strings.TrimSpace(rawKind)
		if !validEventKind(kind) || seen[kind] {
			return Agent{}, ErrInvalidSubscriptions
		}
		seen[kind] = true
		next = append(next, kind)
	}
	sort.Strings(next)

	agent.Subscriptions = next
	c.agents[agentID] = agent
	return cloneAgent(agent), nil
}

// CancelWakeRequest stops a request only while it is waiting in the local
// pre-runtime queue. The cancelled request remains visible in this session.
func (c *WakeCoordinator) CancelWakeRequest(wakeID string) (WakeCancellationReceipt, error) {
	wakeID = strings.TrimSpace(wakeID)
	if wakeID == "" || len(wakeID) > 128 {
		return WakeCancellationReceipt{}, ErrWakeNotFound
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	for index, wake := range c.wakes {
		if wake.ID != wakeID {
			continue
		}
		if wake.State == WakeStateCancelled {
			return WakeCancellationReceipt{WakeRequest: cloneWakeRequest(wake)}, nil
		}
		if wake.State != WakeStateQueued || wake.SessionState != WakeSessionInitialized || (wake.Analysis != nil && wake.Analysis.Status == WakeAnalysisRunning) {
			return WakeCancellationReceipt{}, ErrWakeNotQueued
		}

		cancelledAt := time.Now().UTC()
		wake.State = WakeStateCancelled
		wake.SessionState = WakeSessionCancelled
		wake.CancelledAt = &cancelledAt
		c.wakes[index] = wake

		agent, ok := c.agents[wake.AgentID]
		if ok && agent.CurrentWakeRequest == wake.ID {
			latestQueuedIndex := -1
			for candidateIndex, candidate := range c.wakes {
				if candidate.AgentID != agent.ID || candidate.State != WakeStateQueued {
					continue
				}
				if latestQueuedIndex < 0 || !candidate.CreatedAt.Before(c.wakes[latestQueuedIndex].CreatedAt) {
					latestQueuedIndex = candidateIndex
				}
			}
			if latestQueuedIndex >= 0 {
				agent.State = WakeQueued
				agent.CurrentWakeRequest = c.wakes[latestQueuedIndex].ID
			} else {
				agent.State = WakeSleeping
				agent.CurrentWakeRequest = ""
			}
			c.agents[agent.ID] = agent
		}
		return WakeCancellationReceipt{WakeRequest: cloneWakeRequest(wake), Changed: true}, nil
	}
	return WakeCancellationReceipt{}, ErrWakeNotFound
}

func (c *WakeCoordinator) wakesForEvent(eventID string) []WakeRequest {
	result := make([]WakeRequest, 0)
	for _, wake := range c.wakes {
		if wake.EventID == eventID {
			result = append(result, cloneWakeRequest(wake))
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].AgentID == result[j].AgentID {
			return result[i].ID < result[j].ID
		}
		return result[i].AgentID < result[j].AgentID
	})
	return result
}

func cloneWakeRequest(wake WakeRequest) WakeRequest {
	if wake.CancelledAt != nil {
		cancelledAt := *wake.CancelledAt
		wake.CancelledAt = &cancelledAt
	}
	if wake.Analysis != nil {
		analysis := *wake.Analysis
		analysis.Items = append([]WakeAnalysisItem(nil), wake.Analysis.Items...)
		wake.Analysis = &analysis
	}
	return wake
}

func subscribed(subscriptions []string, kind string) bool {
	for _, subscription := range subscriptions {
		if subscription == kind {
			return true
		}
	}
	return false
}

func matchingAgents(agents map[string]Agent, kind string) []Agent {
	matching := make([]Agent, 0, len(agents))
	for _, agent := range agents {
		if subscribed(agent.Subscriptions, kind) {
			matching = append(matching, agent)
		}
	}
	sort.Slice(matching, func(i, j int) bool { return matching[i].ID < matching[j].ID })
	return matching
}

func cloneAgent(agent Agent) Agent {
	subscriptions := make([]string, len(agent.Subscriptions))
	copy(subscriptions, agent.Subscriptions)
	agent.Subscriptions = subscriptions
	return agent
}

func validEventKind(kind string) bool {
	switch kind {
	case "email.message.received", "agreement.amended", "context.changed", "agent.handoff.received", "source.imported", "source.snapshot_comparison.changed", EventKindWatchSourceChanged:
		return true
	default:
		return false
	}
}

func validSource(source string) bool {
	switch source {
	case "synthetic.email", "local.manual", "local.import", "local.watch":
		return true
	default:
		return false
	}
}

func validateEventText(value string, maxBytes int) error {
	if !utf8.ValidString(value) || len(value) > maxBytes || strings.ContainsRune(value, '\x00') {
		return ErrInvalidEvent
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return ErrInvalidEvent
		}
	}
	return nil
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func randomID(prefix string) (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(value[:]), nil
}
