CREATE TABLE source_scope_events (
    scope_event_id TEXT PRIMARY KEY,
    source_id TEXT NOT NULL REFERENCES sources(source_id) ON DELETE RESTRICT,
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    event_sha256 TEXT NOT NULL CHECK (length(event_sha256) = 64 AND event_sha256 NOT GLOB '*[^0-9a-f]*'),
    version INTEGER NOT NULL CHECK (version > 0),
    supersedes_event_id TEXT REFERENCES source_scope_events(scope_event_id) ON DELETE RESTRICT,
    project_id TEXT NOT NULL CHECK (length(project_id) > 0),
    agreement_id TEXT NOT NULL DEFAULT '',
    recorded_at TEXT NOT NULL,
    UNIQUE (source_id, version)
);

CREATE INDEX source_scope_events_latest ON source_scope_events(source_id, version DESC);

CREATE TRIGGER source_scope_events_no_update
BEFORE UPDATE ON source_scope_events
BEGIN
    SELECT RAISE(ABORT, 'source scope events are append-only');
END;

CREATE TRIGGER source_scope_events_no_delete
BEFORE DELETE ON source_scope_events
BEGIN
    SELECT RAISE(ABORT, 'source scope events are retained');
END;
