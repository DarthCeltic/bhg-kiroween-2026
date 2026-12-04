-- requires-foreign-keys-off
ALTER TABLE sources ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE conflicts ADD COLUMN project_id TEXT NOT NULL DEFAULT '';

CREATE TABLE assertions_project_scoped (
    assertion_id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL DEFAULT '',
    agreement_id TEXT NOT NULL DEFAULT '',
    predicate TEXT NOT NULL CHECK (length(predicate) > 0),
    predicate_key TEXT NOT NULL CHECK (length(predicate_key) > 0),
    value_text TEXT NOT NULL CHECK (length(value_text) > 0),
    version INTEGER NOT NULL CHECK (version > 0),
    valid_from TEXT NOT NULL DEFAULT '',
    valid_until TEXT NOT NULL DEFAULT '',
    supersedes_assertion_id TEXT REFERENCES assertions_project_scoped(assertion_id) ON DELETE RESTRICT,
    owner_validation TEXT NOT NULL CHECK (owner_validation IN ('accepted_by_owner', 'not_validated')),
    evidence_span_id TEXT NOT NULL REFERENCES source_spans(span_id) ON DELETE RESTRICT,
    source_id TEXT NOT NULL REFERENCES sources(source_id) ON DELETE RESTRICT,
    source_sha256 TEXT NOT NULL CHECK (length(source_sha256) = 64 AND source_sha256 NOT GLOB '*[^0-9a-f]*'),
    recorded_at TEXT NOT NULL,
    UNIQUE (project_id, agreement_id, predicate_key, version),
    UNIQUE (assertion_id, version)
);

INSERT INTO assertions_project_scoped (
    assertion_id, project_id, agreement_id, predicate, predicate_key, value_text, version,
    valid_from, valid_until, supersedes_assertion_id, owner_validation, evidence_span_id,
    source_id, source_sha256, recorded_at
)
SELECT assertion_id, '', agreement_id, predicate, predicate_key, value_text, version,
    valid_from, valid_until, supersedes_assertion_id, owner_validation, evidence_span_id,
    source_id, source_sha256, recorded_at
FROM assertions;

DROP TABLE assertions;
ALTER TABLE assertions_project_scoped RENAME TO assertions;

DROP TRIGGER sources_content_immutable;
CREATE TRIGGER sources_content_immutable
BEFORE UPDATE OF source_id, filename, content_type, raw_bytes, byte_length, sha256,
    counterparty_hint, project_id, agreement_id, created_at ON sources
BEGIN
    SELECT RAISE(ABORT, 'source versions are immutable');
END;

CREATE TRIGGER assertions_no_update
BEFORE UPDATE ON assertions
BEGIN
    SELECT RAISE(ABORT, 'assertion versions are immutable');
END;

CREATE TRIGGER assertions_no_delete
BEFORE DELETE ON assertions
BEGIN
    SELECT RAISE(ABORT, 'assertions are retained');
END;

CREATE INDEX sources_by_project_scope ON sources(project_id, agreement_id, extraction_state);
CREATE INDEX assertions_by_scope ON assertions(agreement_id, predicate_key, valid_from, valid_until);
CREATE INDEX assertions_by_project_scope ON assertions(project_id, agreement_id, predicate_key, valid_from, valid_until);
CREATE INDEX conflicts_by_project_scope ON conflicts(project_id, agreement_id, status);
