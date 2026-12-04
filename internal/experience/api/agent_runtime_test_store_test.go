package api

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
)

type agentRuntimeTestStore struct {
	PassportPersonalStore
	agents.AgentSessionRepository
}

func newAgentRuntimeTestStore() PassportPersonalStore {
	return agentRuntimeTestStore{AgentSessionRepository: &memoryAgentSessionRepository{
		storeID:  "pp-00000000000000000000000000000001",
		sessions: make(map[string]agents.Session),
	}}
}

type memoryAgentSessionRepository struct {
	mu       sync.Mutex
	storeID  string
	revision uint64
	sessions map[string]agents.Session
}

func (r *memoryAgentSessionRepository) LoadAgentSessions(context.Context) (agents.AgentSessionSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sessions := make([]agents.Session, 0, len(r.sessions))
	for _, session := range r.sessions {
		sessions = append(sessions, cloneAgentRuntimeTestSession(session))
	}
	return agents.AgentSessionSnapshot{StoreID: r.storeID, Revision: r.revision, Sessions: sessions}, nil
}

func (r *memoryAgentSessionRepository) CreateAgentSession(_ context.Context, expectedStoreID string, session agents.Session) (agents.AgentRepositoryVersion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if expectedStoreID != r.storeID || session.ID == "" || session.WakeID == "" {
		return agents.AgentRepositoryVersion{}, errors.New("store identity or session binding mismatch")
	}
	if _, ok := r.sessions[session.ID]; ok {
		return agents.AgentRepositoryVersion{}, agents.ErrRepositoryConflict
	}
	for _, existing := range r.sessions {
		if existing.WakeID == session.WakeID {
			return agents.AgentRepositoryVersion{}, agents.ErrRepositoryConflict
		}
	}
	session.PersistenceRevision = 1
	session = sanitizeAgentRuntimeTestSession(session)
	r.sessions[session.ID] = cloneAgentRuntimeTestSession(session)
	r.revision++
	return agents.AgentRepositoryVersion{SessionRevision: 1, StoreRevision: r.revision}, nil
}

func (r *memoryAgentSessionRepository) SaveAgentSession(_ context.Context, expectedStoreID string, expectedRevision uint64, session agents.Session) (agents.AgentRepositoryVersion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if expectedStoreID != r.storeID {
		return agents.AgentRepositoryVersion{}, agents.ErrRepositoryConflict
	}
	current, ok := r.sessions[session.ID]
	if !ok || current.PersistenceRevision != expectedRevision {
		return agents.AgentRepositoryVersion{}, agents.ErrRepositoryConflict
	}
	session.PersistenceRevision = expectedRevision + 1
	session = sanitizeAgentRuntimeTestSession(session)
	r.sessions[session.ID] = cloneAgentRuntimeTestSession(session)
	r.revision++
	return agents.AgentRepositoryVersion{SessionRevision: session.PersistenceRevision, StoreRevision: r.revision}, nil
}

func sanitizeAgentRuntimeTestSession(session agents.Session) agents.Session {
	session.Grant.ID = ""
	session.Grant.State = agents.GrantRevoked
	if session.Grant.RevokedAt == nil {
		revokedAt := session.UpdatedAt
		session.Grant.RevokedAt = &revokedAt
	}
	if session.SourceRead != nil {
		session.SourceRead.GrantID = ""
	}
	return session
}

func cloneAgentRuntimeTestSession(session agents.Session) agents.Session {
	encoded, _ := json.Marshal(session)
	var clone agents.Session
	_ = json.Unmarshal(encoded, &clone)
	return clone
}

var _ PassportPersonalStore = agentRuntimeTestStore{}
var _ agents.AgentSessionRepository = (*memoryAgentSessionRepository)(nil)
