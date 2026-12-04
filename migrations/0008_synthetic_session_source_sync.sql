CREATE TABLE synthetic_session_source_links (
    source_id TEXT PRIMARY KEY REFERENCES sources(source_id) ON DELETE RESTRICT,
    source_sha256 TEXT NOT NULL CHECK (length(source_sha256) = 64 AND source_sha256 NOT GLOB '*[^0-9a-f]*'),
    initial_extraction_state TEXT NOT NULL CHECK (initial_extraction_state IN ('pending', 'failed', 'extracted')),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    event_sha256 TEXT NOT NULL CHECK (length(event_sha256) = 64 AND event_sha256 NOT GLOB '*[^0-9a-f]*'),
    linked_at TEXT NOT NULL,
    synthetic_only INTEGER NOT NULL CHECK (synthetic_only = 1)
);

CREATE TRIGGER synthetic_session_source_links_no_update
BEFORE UPDATE ON synthetic_session_source_links
BEGIN
    SELECT RAISE(ABORT, 'synthetic source links are append-only');
END;

CREATE TRIGGER synthetic_session_source_links_no_delete
BEFORE DELETE ON synthetic_session_source_links
BEGIN
    SELECT RAISE(ABORT, 'synthetic source links are retained');
END;

CREATE TABLE source_extraction_status_events (
    extraction_event_id TEXT PRIMARY KEY,
    source_id TEXT NOT NULL REFERENCES sources(source_id) ON DELETE RESTRICT,
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    event_sha256 TEXT NOT NULL CHECK (length(event_sha256) = 64 AND event_sha256 NOT GLOB '*[^0-9a-f]*'),
    version INTEGER NOT NULL CHECK (version > 0),
    supersedes_event_id TEXT REFERENCES source_extraction_status_events(extraction_event_id) ON DELETE RESTRICT,
    previous_state TEXT NOT NULL CHECK (previous_state IN ('pending', 'failed')),
    new_state TEXT NOT NULL CHECK (new_state = 'extracted'),
    recorded_at TEXT NOT NULL,
    UNIQUE (source_id, version)
);

CREATE INDEX source_extraction_status_events_latest ON source_extraction_status_events(source_id, version DESC);

CREATE TRIGGER source_extraction_status_events_no_update
BEFORE UPDATE ON source_extraction_status_events
BEGIN
    SELECT RAISE(ABORT, 'source extraction status events are append-only');
END;

CREATE TRIGGER source_extraction_status_events_no_delete
BEFORE DELETE ON source_extraction_status_events
BEGIN
    SELECT RAISE(ABORT, 'source extraction status events are retained');
END;
