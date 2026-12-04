-- Source-scope narrowing is backed by an exact accepted assertion proof.
-- Proof rows and invalidations are append-only; the API revalidates each active
-- receipt against the live Evidence store before any scope-dependent decision.
CREATE TABLE source_scope_proof_receipts (
    proof_receipt_id TEXT PRIMARY KEY CHECK (length(proof_receipt_id) = 36 AND substr(proof_receipt_id, 1, 4) = 'ssp_' AND substr(proof_receipt_id, 5) NOT GLOB '*[^0-9a-f]*'),
    scope_event_id TEXT NOT NULL UNIQUE REFERENCES source_scope_events(scope_event_id) ON DELETE RESTRICT,
    classified_source_id TEXT NOT NULL REFERENCES sources(source_id) ON DELETE RESTRICT,
    classified_source_sha256 TEXT NOT NULL CHECK (length(classified_source_sha256) = 64 AND classified_source_sha256 NOT GLOB '*[^0-9a-f]*'),
    evidence_source_id TEXT NOT NULL REFERENCES sources(source_id) ON DELETE RESTRICT,
    evidence_source_sha256 TEXT NOT NULL CHECK (length(evidence_source_sha256) = 64 AND evidence_source_sha256 NOT GLOB '*[^0-9a-f]*'),
    assertion_id TEXT NOT NULL,
    assertion_version INTEGER NOT NULL CHECK (assertion_version > 0),
    assertion_sha256 TEXT NOT NULL CHECK (length(assertion_sha256) = 64 AND assertion_sha256 NOT GLOB '*[^0-9a-f]*'),
    project_id TEXT NOT NULL CHECK (length(project_id) > 0),
    agreement_id TEXT NOT NULL DEFAULT '',
    span_id TEXT NOT NULL REFERENCES source_spans(span_id) ON DELETE RESTRICT,
    span_start_byte INTEGER NOT NULL CHECK (span_start_byte >= 0),
    span_end_byte INTEGER NOT NULL CHECK (span_end_byte > span_start_byte),
    span_sha256 TEXT NOT NULL CHECK (length(span_sha256) = 64 AND span_sha256 NOT GLOB '*[^0-9a-f]*'),
    valid_from TEXT NOT NULL DEFAULT '',
    valid_until TEXT NOT NULL DEFAULT '',
    checked_at TEXT NOT NULL,
    proof_sha256 TEXT NOT NULL CHECK (length(proof_sha256) = 64 AND proof_sha256 NOT GLOB '*[^0-9a-f]*'),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    FOREIGN KEY (assertion_id, assertion_version) REFERENCES assertions(assertion_id, version) ON DELETE RESTRICT
);

CREATE INDEX source_scope_proof_receipts_source ON source_scope_proof_receipts(classified_source_id, history_sequence DESC);
CREATE INDEX source_scope_proof_receipts_assertion ON source_scope_proof_receipts(assertion_id, assertion_version, history_sequence DESC);

CREATE TRIGGER source_scope_proof_receipts_no_update
BEFORE UPDATE ON source_scope_proof_receipts
BEGIN
    SELECT RAISE(ABORT, 'source scope proof receipts are append-only');
END;

CREATE TRIGGER source_scope_proof_receipts_no_delete
BEFORE DELETE ON source_scope_proof_receipts
BEGIN
    SELECT RAISE(ABORT, 'source scope proof receipts are retained');
END;

CREATE TABLE source_scope_proof_invalidations (
    invalidation_id TEXT PRIMARY KEY CHECK (length(invalidation_id) = 36 AND substr(invalidation_id, 1, 4) = 'ssi_' AND substr(invalidation_id, 5) NOT GLOB '*[^0-9a-f]*'),
    proof_receipt_id TEXT NOT NULL UNIQUE REFERENCES source_scope_proof_receipts(proof_receipt_id) ON DELETE RESTRICT,
    reason TEXT NOT NULL CHECK (reason IN ('assertion_missing', 'assertion_mismatch', 'assertion_retracted', 'assertion_held', 'assertion_superseded', 'assertion_not_current', 'assertion_conflict', 'source_missing', 'source_mismatch', 'span_mismatch', 'scope_mismatch', 'evidence_unavailable')),
    invalidated_at TEXT NOT NULL,
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT
);

CREATE INDEX source_scope_proof_invalidations_history ON source_scope_proof_invalidations(history_sequence);

CREATE TRIGGER source_scope_proof_invalidations_no_update
BEFORE UPDATE ON source_scope_proof_invalidations
BEGIN
    SELECT RAISE(ABORT, 'source scope proof invalidations are append-only');
END;

CREATE TRIGGER source_scope_proof_invalidations_no_delete
BEFORE DELETE ON source_scope_proof_invalidations
BEGIN
    SELECT RAISE(ABORT, 'source scope proof invalidations are retained');
END;
