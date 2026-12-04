package agents

import "context"

// AgentSessionRepository persists synthetic runtime checkpoints in the
// configured privatepersonal store. Implementations must never persist live
// capability IDs; those remain process-local and are revoked on reopen.
type AgentSessionRepository interface {
	LoadAgentSessions(context.Context) (AgentSessionSnapshot, error)
	CreateAgentSession(context.Context, string, Session) (AgentRepositoryVersion, error)
	SaveAgentSession(context.Context, string, uint64, Session) (AgentRepositoryVersion, error)
}

// AgentSessionSnapshot is one consistent read of the stored candidate.
type AgentSessionSnapshot struct {
	StoreID  string    `json:"store_id"`
	Revision uint64    `json:"revision"`
	Sessions []Session `json:"sessions"`
}

// AgentRepositoryVersion reports the new per-session and store revisions.
type AgentRepositoryVersion struct {
	SessionRevision uint64 `json:"session_revision"`
	StoreRevision   uint64 `json:"store_revision"`
}
