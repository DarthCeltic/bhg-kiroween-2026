CREATE TABLE synthetic_session_assertion_links (
    assertion_id TEXT NOT NULL,
    assertion_version INTEGER NOT NULL CHECK (assertion_version > 0),
    source_id TEXT NOT NULL REFERENCES synthetic_session_source_links(source_id) ON DELETE RESTRICT,
    source_sha256 TEXT NOT NULL CHECK (length(source_sha256) = 64 AND source_sha256 NOT GLOB '*[^0-9a-f]*'),
    assertion_sha256 TEXT NOT NULL CHECK (length(assertion_sha256) = 64 AND assertion_sha256 NOT GLOB '*[^0-9a-f]*'),
    span_id TEXT NOT NULL REFERENCES source_spans(span_id) ON DELETE RESTRICT,
    span_sha256 TEXT NOT NULL CHECK (length(span_sha256) = 64 AND span_sha256 NOT GLOB '*[^0-9a-f]*'),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    linked_at TEXT NOT NULL,
    PRIMARY KEY (assertion_id, assertion_version),
    FOREIGN KEY (assertion_id, assertion_version) REFERENCES assertions(assertion_id, version) ON DELETE RESTRICT
);

CREATE INDEX synthetic_session_assertion_links_source
ON synthetic_session_assertion_links(source_id, assertion_version, assertion_id);

CREATE TRIGGER synthetic_session_assertion_links_no_update
BEFORE UPDATE ON synthetic_session_assertion_links
BEGIN
    SELECT RAISE(ABORT, 'synthetic session assertion links are immutable');
END;

CREATE TRIGGER synthetic_session_assertion_links_no_delete
BEFORE DELETE ON synthetic_session_assertion_links
BEGIN
    SELECT RAISE(ABORT, 'synthetic session assertion links are retained');
END;
