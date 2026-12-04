package privatepersonal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const agentRuntimeSchemaVersion = 1

var (
	ErrAgentRuntimeConflict error = agentRuntimeConflictError{}
	ErrAgentRuntimeCorrupt  error = agentRuntimeCorruptionError{}
	agentRuntimeStoreMu     sync.Mutex
)

type agentRuntimeConflictError struct{}

func (agentRuntimeConflictError) Error() string { return "agent runtime record changed concurrently" }

func (agentRuntimeConflictError) AgentRuntimeConflict() bool { return true }

type agentRuntimeCorruptionError struct{}

func (agentRuntimeCorruptionError) Error() string { return "agent runtime record is corrupt" }

func (agentRuntimeCorruptionError) AgentRuntimeCorrupt() bool { return true }

// LoadAgentSessions returns the durable synthetic runtime snapshot. Session
// grants are stored revoked with empty IDs; live capability IDs are process-only.
func (s *store) LoadAgentSessions(ctx context.Context) (agents.AgentSessionSnapshot, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return agents.AgentSessionSnapshot{}, err
	}
	agentRuntimeStoreMu.Lock()
	defer agentRuntimeStoreMu.Unlock()
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return agents.AgentSessionSnapshot{}, fmt.Errorf("%w: begin agent session read: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, _, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return agents.AgentSessionSnapshot{}, err
	}
	storeRevision, err := s.ensureAgentRuntimeSchema(ctx, tx, storeID)
	if err != nil {
		return agents.AgentSessionSnapshot{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT session_id, wake_id, session_revision, payload FROM bhg_private_personal_agent_sessions ORDER BY created_at, session_id`)
	if err != nil {
		return agents.AgentSessionSnapshot{}, fmt.Errorf("%w: read agent sessions: %v", ErrUnavailable, err)
	}
	defer rows.Close()
	sessions := make([]agents.Session, 0)
	for rows.Next() {
		var sessionID, wakeID string
		var revision int64
		var payload []byte
		if err := rows.Scan(&sessionID, &wakeID, &revision, &payload); err != nil {
			return agents.AgentSessionSnapshot{}, fmt.Errorf("%w: decode agent row: %v", ErrAgentRuntimeCorrupt, err)
		}
		var session agents.Session
		if err := strictjson.Decode(payload, &session); err != nil {
			return agents.AgentSessionSnapshot{}, fmt.Errorf("%w: decode session payload: %v", ErrAgentRuntimeCorrupt, err)
		}
		if revision <= 0 || session.ID != sessionID || session.WakeID != wakeID || session.PersistenceRevision != uint64(revision) {
			return agents.AgentSessionSnapshot{}, fmt.Errorf("%w: row identity or revision mismatch", ErrAgentRuntimeCorrupt)
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		return agents.AgentSessionSnapshot{}, fmt.Errorf("%w: enumerate agent sessions: %v", ErrUnavailable, err)
	}
	if err := rows.Close(); err != nil {
		return agents.AgentSessionSnapshot{}, fmt.Errorf("%w: close agent session rows: %v", ErrUnavailable, err)
	}
	var expectedSessionCount int64
	if err := tx.QueryRowContext(ctx, `SELECT session_count FROM bhg_private_personal_agent_runtime_meta WHERE singleton = 1`).Scan(&expectedSessionCount); err != nil || expectedSessionCount < 0 || expectedSessionCount != int64(len(sessions)) {
		return agents.AgentSessionSnapshot{}, fmt.Errorf("%w: stored session count does not match metadata", ErrAgentRuntimeCorrupt)
	}
	if err := tx.Commit(); err != nil {
		return agents.AgentSessionSnapshot{}, fmt.Errorf("%w: commit agent session read: %v", ErrUnavailable, err)
	}
	return agents.AgentSessionSnapshot{StoreID: storeID, Revision: storeRevision, Sessions: sessions}, nil
}

// CreateAgentSession inserts one new wake-bound session and rejects duplicate
// session or wake identities. Expected store identity prevents cross-store use.
func (s *store) CreateAgentSession(ctx context.Context, expectedStoreID string, session agents.Session) (agents.AgentRepositoryVersion, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return agents.AgentRepositoryVersion{}, err
	}
	agentRuntimeStoreMu.Lock()
	defer agentRuntimeStoreMu.Unlock()
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return agents.AgentRepositoryVersion{}, fmt.Errorf("%w: begin agent session create: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, _, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return agents.AgentRepositoryVersion{}, err
	}
	if expectedStoreID == "" || expectedStoreID != storeID {
		return agents.AgentRepositoryVersion{}, ErrStoreMismatch
	}
	storeRevision, err := s.ensureAgentRuntimeSchema(ctx, tx, storeID)
	if err != nil {
		return agents.AgentRepositoryVersion{}, err
	}
	const sessionRevision = 1
	payload, err := encodeAgentRuntimeSession(session, sessionRevision)
	if err != nil {
		return agents.AgentRepositoryVersion{}, err
	}
	newStoreRevision := storeRevision + 1
	if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_agent_sessions(session_id, wake_id, session_revision, payload, updated_revision, created_at) VALUES (?, ?, ?, ?, ?, ?)`, session.ID, session.WakeID, sessionRevision, payload, newStoreRevision, session.CreatedAt.UTC().Format(time.RFC3339Nano)); err != nil {
		return agents.AgentRepositoryVersion{}, fmt.Errorf("%w: insert agent session: %v", ErrAgentRuntimeConflict, err)
	}
	if err := s.updateAgentRuntimeRevision(ctx, tx, storeID, storeRevision, newStoreRevision, 1); err != nil {
		return agents.AgentRepositoryVersion{}, err
	}
	if err := tx.Commit(); err != nil {
		return agents.AgentRepositoryVersion{}, fmt.Errorf("%w: commit agent session create: %v", ErrUnavailable, err)
	}
	return agents.AgentRepositoryVersion{SessionRevision: sessionRevision, StoreRevision: newStoreRevision}, nil
}

// SaveAgentSession replaces one exact session under both store and row revision
// checks. It does not restore or store live process capabilities.
func (s *store) SaveAgentSession(ctx context.Context, expectedStoreID string, expectedRevision uint64, session agents.Session) (agents.AgentRepositoryVersion, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return agents.AgentRepositoryVersion{}, err
	}
	if expectedRevision == 0 {
		return agents.AgentRepositoryVersion{}, ErrAgentRuntimeConflict
	}
	agentRuntimeStoreMu.Lock()
	defer agentRuntimeStoreMu.Unlock()
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return agents.AgentRepositoryVersion{}, fmt.Errorf("%w: begin agent session save: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, _, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return agents.AgentRepositoryVersion{}, err
	}
	if expectedStoreID == "" || expectedStoreID != storeID {
		return agents.AgentRepositoryVersion{}, ErrStoreMismatch
	}
	storeRevision, err := s.ensureAgentRuntimeSchema(ctx, tx, storeID)
	if err != nil {
		return agents.AgentRepositoryVersion{}, err
	}
	var currentRevision int64
	if err := tx.QueryRowContext(ctx, `SELECT session_revision FROM bhg_private_personal_agent_sessions WHERE session_id = ?`, session.ID).Scan(&currentRevision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return agents.AgentRepositoryVersion{}, ErrAgentRuntimeConflict
		}
		return agents.AgentRepositoryVersion{}, fmt.Errorf("%w: read agent session revision: %v", ErrUnavailable, err)
	}
	if currentRevision <= 0 || uint64(currentRevision) != expectedRevision {
		return agents.AgentRepositoryVersion{}, ErrAgentRuntimeConflict
	}
	newSessionRevision := expectedRevision + 1
	payload, err := encodeAgentRuntimeSession(session, newSessionRevision)
	if err != nil {
		return agents.AgentRepositoryVersion{}, err
	}
	newStoreRevision := storeRevision + 1
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_agent_sessions SET wake_id = ?, session_revision = ?, payload = ?, updated_revision = ? WHERE session_id = ? AND session_revision = ?`, session.WakeID, newSessionRevision, payload, newStoreRevision, session.ID, expectedRevision)
	if err != nil {
		return agents.AgentRepositoryVersion{}, fmt.Errorf("%w: update agent session: %v", ErrUnavailable, err)
	}
	updated, err := result.RowsAffected()
	if err != nil || updated != 1 {
		return agents.AgentRepositoryVersion{}, ErrAgentRuntimeConflict
	}
	if err := s.updateAgentRuntimeRevision(ctx, tx, storeID, storeRevision, newStoreRevision, 0); err != nil {
		return agents.AgentRepositoryVersion{}, err
	}
	if err := tx.Commit(); err != nil {
		return agents.AgentRepositoryVersion{}, fmt.Errorf("%w: commit agent session save: %v", ErrUnavailable, err)
	}
	return agents.AgentRepositoryVersion{SessionRevision: newSessionRevision, StoreRevision: newStoreRevision}, nil
}

func (s *store) ensureAgentRuntimeSchema(ctx context.Context, tx *sql.Tx, storeID string) (uint64, error) {
	var existingTables int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name IN ('bhg_private_personal_agent_runtime_meta','bhg_private_personal_agent_sessions')`).Scan(&existingTables); err != nil {
		return 0, fmt.Errorf("%w: inspect agent runtime schema: %v", ErrAgentRuntimeCorrupt, err)
	}
	if existingTables == 1 {
		return 0, fmt.Errorf("%w: only part of the agent runtime schema exists", ErrAgentRuntimeCorrupt)
	}
	for _, statement := range []string{
		`CREATE TABLE IF NOT EXISTS bhg_private_personal_agent_runtime_meta (singleton INTEGER PRIMARY KEY CHECK (singleton = 1), schema_version INTEGER NOT NULL, store_id TEXT NOT NULL, revision INTEGER NOT NULL CHECK (revision >= 0), session_count INTEGER NOT NULL CHECK (session_count >= 0))`,
		`CREATE TABLE IF NOT EXISTS bhg_private_personal_agent_sessions (session_id TEXT PRIMARY KEY, wake_id TEXT NOT NULL UNIQUE, session_revision INTEGER NOT NULL CHECK (session_revision > 0), payload BLOB NOT NULL, updated_revision INTEGER NOT NULL CHECK (updated_revision > 0), created_at TEXT NOT NULL)`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return 0, fmt.Errorf("%w: create agent runtime schema: %v", ErrUnavailable, err)
		}
	}
	var schemaVersion int
	var storedStoreID string
	var revision int64
	var sessionCount int64
	err := tx.QueryRowContext(ctx, `SELECT schema_version, store_id, revision, session_count FROM bhg_private_personal_agent_runtime_meta WHERE singleton = 1`).Scan(&schemaVersion, &storedStoreID, &revision, &sessionCount)
	if errors.Is(err, sql.ErrNoRows) {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_agent_sessions`).Scan(&count); err != nil || count != 0 {
			return 0, fmt.Errorf("%w: agent session rows have no metadata", ErrAgentRuntimeCorrupt)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_agent_runtime_meta(singleton, schema_version, store_id, revision, session_count) VALUES (1, ?, ?, 0, 0)`, agentRuntimeSchemaVersion, storeID); err != nil {
			return 0, fmt.Errorf("%w: initialize agent runtime metadata: %v", ErrUnavailable, err)
		}
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("%w: read agent runtime metadata: %v", ErrAgentRuntimeCorrupt, err)
	}
	if schemaVersion != agentRuntimeSchemaVersion || storedStoreID != storeID || revision < 0 || sessionCount < 0 {
		return 0, ErrAgentRuntimeCorrupt
	}
	return uint64(revision), nil
}

func (s *store) updateAgentRuntimeRevision(ctx context.Context, tx *sql.Tx, storeID string, expected, next uint64, sessionCountDelta int64) error {
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_agent_runtime_meta SET revision = ?, session_count = session_count + ? WHERE singleton = 1 AND store_id = ? AND revision = ?`, next, sessionCountDelta, storeID, expected)
	if err != nil {
		return fmt.Errorf("%w: update agent runtime revision: %v", ErrUnavailable, err)
	}
	updated, err := result.RowsAffected()
	if err != nil || updated != 1 {
		return ErrAgentRuntimeConflict
	}
	return nil
}

func encodeAgentRuntimeSession(session agents.Session, revision uint64) ([]byte, error) {
	if session.ID == "" || session.WakeID == "" || revision == 0 {
		return nil, fmt.Errorf("%w: missing session identity", ErrAgentRuntimeCorrupt)
	}
	copy := session
	copy.PersistenceRevision = revision
	copy.Grant = cloneRuntimeGrant(session.Grant)
	copy.Grant.ID = ""
	copy.Grant.State = agents.GrantRevoked
	if copy.Grant.RevokedAt == nil {
		revokedAt := copy.UpdatedAt
		if revokedAt.IsZero() {
			revokedAt = time.Now().UTC()
		}
		copy.Grant.RevokedAt = &revokedAt
	}
	if copy.SourceRead != nil {
		receipt := *copy.SourceRead
		receipt.GrantID = ""
		copy.SourceRead = &receipt
	}
	return json.Marshal(copy)
}

func cloneRuntimeGrant(grant agents.Grant) agents.Grant {
	grant.ContextScope = append([]string(nil), grant.ContextScope...)
	grant.ToolScope = append([]string(nil), grant.ToolScope...)
	if grant.RevokedAt != nil {
		revokedAt := *grant.RevokedAt
		grant.RevokedAt = &revokedAt
	}
	return grant
}

var _ agents.AgentSessionRepository = (*store)(nil)
