CREATE TABLE runtime_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    startup_epoch INTEGER NOT NULL DEFAULT 0 CHECK (startup_epoch >= 0),
    restore_quarantined INTEGER NOT NULL DEFAULT 0 CHECK (restore_quarantined IN (0, 1)),
    quarantine_reason TEXT NOT NULL DEFAULT '',
    last_startup_at TEXT NOT NULL DEFAULT ''
);

INSERT INTO runtime_state (id) VALUES (1);

CREATE TABLE sources (
    source_id TEXT PRIMARY KEY,
    filename TEXT NOT NULL,
    content_type TEXT NOT NULL,
    raw_bytes BLOB NOT NULL,
    byte_length INTEGER NOT NULL CHECK (byte_length BETWEEN 1 AND 1048576 AND byte_length = length(raw_bytes)),
    sha256 TEXT NOT NULL CHECK (length(sha256) = 64 AND sha256 NOT GLOB '*[^0-9a-f]*'),
    extraction_state TEXT NOT NULL CHECK (extraction_state IN ('pending', 'extracted', 'failed')),
    counterparty_hint TEXT NOT NULL DEFAULT '',
    agreement_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    tombstoned_at TEXT
);

CREATE TABLE source_spans (
    span_id TEXT PRIMARY KEY,
    source_id TEXT NOT NULL REFERENCES sources(source_id) ON DELETE RESTRICT,
    start_byte INTEGER NOT NULL CHECK (start_byte >= 0),
    end_byte INTEGER NOT NULL CHECK (end_byte > start_byte),
    quote_text TEXT NOT NULL CHECK (length(quote_text) > 0),
    created_at TEXT NOT NULL,
    UNIQUE (source_id, start_byte, end_byte)
);

CREATE TABLE source_extraction_events (
    source_id TEXT NOT NULL REFERENCES sources(source_id) ON DELETE RESTRICT,
    version INTEGER NOT NULL CHECK (version > 0),
    previous_state TEXT NOT NULL CHECK (previous_state IN ('pending', 'extracted', 'failed')),
    new_state TEXT NOT NULL CHECK (new_state IN ('pending', 'extracted', 'failed')),
    occurred_at TEXT NOT NULL,
    PRIMARY KEY (source_id, version)
);

CREATE TABLE assertions (
    assertion_id TEXT PRIMARY KEY,
    agreement_id TEXT NOT NULL DEFAULT '',
    predicate TEXT NOT NULL CHECK (length(predicate) > 0),
    predicate_key TEXT NOT NULL CHECK (length(predicate_key) > 0),
    value_text TEXT NOT NULL CHECK (length(value_text) > 0),
    version INTEGER NOT NULL CHECK (version > 0),
    valid_from TEXT NOT NULL DEFAULT '',
    valid_until TEXT NOT NULL DEFAULT '',
    supersedes_assertion_id TEXT REFERENCES assertions(assertion_id) ON DELETE RESTRICT,
    owner_validation TEXT NOT NULL CHECK (owner_validation IN ('accepted_by_owner', 'not_validated')),
    evidence_span_id TEXT NOT NULL REFERENCES source_spans(span_id) ON DELETE RESTRICT,
    source_id TEXT NOT NULL REFERENCES sources(source_id) ON DELETE RESTRICT,
    source_sha256 TEXT NOT NULL CHECK (length(source_sha256) = 64 AND source_sha256 NOT GLOB '*[^0-9a-f]*'),
    recorded_at TEXT NOT NULL,
    UNIQUE (agreement_id, predicate_key, version),
    UNIQUE (assertion_id, version)
);

CREATE TABLE policies (
    policy_id TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    canonical_json BLOB NOT NULL,
    sha256 TEXT NOT NULL CHECK (length(sha256) = 64 AND sha256 NOT GLOB '*[^0-9a-f]*'),
    recorded_at TEXT NOT NULL,
    PRIMARY KEY (policy_id, version)
);

CREATE TABLE conflicts (
    conflict_id TEXT PRIMARY KEY,
    agreement_id TEXT NOT NULL DEFAULT '',
    predicate_key TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('open', 'resolved', 'dismissed')),
    created_at TEXT NOT NULL,
    resolved_at TEXT
);

CREATE TABLE conflict_assertions (
    conflict_id TEXT NOT NULL REFERENCES conflicts(conflict_id) ON DELETE RESTRICT,
    assertion_id TEXT NOT NULL REFERENCES assertions(assertion_id) ON DELETE RESTRICT,
    PRIMARY KEY (conflict_id, assertion_id)
);

CREATE TABLE conflict_operations (
    conflict_id TEXT NOT NULL REFERENCES conflicts(conflict_id) ON DELETE RESTRICT,
    operation_id TEXT NOT NULL REFERENCES operations(operation_id) ON DELETE RESTRICT,
    PRIMARY KEY (conflict_id, operation_id)
);

CREATE TABLE deletion_manifests (
    manifest_id TEXT PRIMARY KEY,
    manifest_sha256 TEXT NOT NULL CHECK (length(manifest_sha256) = 64 AND manifest_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at TEXT NOT NULL
);

CREATE TABLE tombstones (
    tombstone_id TEXT PRIMARY KEY,
    manifest_id TEXT NOT NULL REFERENCES deletion_manifests(manifest_id) ON DELETE RESTRICT,
    entity_type TEXT NOT NULL CHECK (entity_type IN ('source', 'source_span', 'assertion', 'policy', 'operation', 'approval', 'attempt', 'observation', 'receipt')),
    entity_id TEXT NOT NULL,
    disposition TEXT NOT NULL CHECK (disposition IN ('hidden', 'redacted')),
    reason_sha256 TEXT NOT NULL CHECK (length(reason_sha256) = 64 AND reason_sha256 NOT GLOB '*[^0-9a-f]*'),
    recorded_at TEXT NOT NULL,
    UNIQUE (entity_type, entity_id)
);

CREATE TRIGGER deletion_manifests_no_update
BEFORE UPDATE ON deletion_manifests
BEGIN
    SELECT RAISE(ABORT, 'deletion manifests are immutable');
END;

CREATE TRIGGER deletion_manifests_no_delete
BEFORE DELETE ON deletion_manifests
BEGIN
    SELECT RAISE(ABORT, 'deletion manifests are retained');
END;

CREATE TRIGGER tombstones_no_update
BEFORE UPDATE ON tombstones
BEGIN
    SELECT RAISE(ABORT, 'tombstones are immutable');
END;

CREATE TRIGGER tombstones_no_delete
BEFORE DELETE ON tombstones
BEGIN
    SELECT RAISE(ABORT, 'tombstones are retained');
END;

CREATE TABLE operations (
    operation_id TEXT PRIMARY KEY,
    operation_type TEXT NOT NULL CHECK (operation_type = 'invoice.draft.create'),
    canonical_payload BLOB NOT NULL,
    payload_sha256 TEXT NOT NULL CHECK (length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    policy_id TEXT NOT NULL,
    policy_version INTEGER NOT NULL CHECK (policy_version > 0),
    environment TEXT NOT NULL CHECK (environment = 'sandbox'),
    account_identity TEXT NOT NULL CHECK (length(account_identity) > 0),
    currency_code TEXT NOT NULL CHECK (length(currency_code) = 3 AND currency_code = upper(currency_code) AND currency_code NOT GLOB '*[^A-Z]*'),
    currency_exponent INTEGER NOT NULL CHECK (currency_exponent BETWEEN 0 AND 3),
    total_minor INTEGER NOT NULL CHECK (total_minor > 0),
    authorization_status TEXT NOT NULL CHECK (authorization_status IN ('pending', 'approved', 'blocked', 'expired', 'revoked', 'consumed')),
    execution_status TEXT NOT NULL CHECK (execution_status IN ('draft', 'pending', 'blocked', 'may_have_sent', 'unknown', 'observed', 'verified', 'mismatch', 'cancelled', 'failed_definitive')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (policy_id, policy_version) REFERENCES policies(policy_id, version) ON DELETE RESTRICT
);

CREATE TABLE operation_evidence (
    operation_id TEXT NOT NULL REFERENCES operations(operation_id) ON DELETE RESTRICT,
    assertion_id TEXT NOT NULL REFERENCES assertions(assertion_id) ON DELETE RESTRICT,
    assertion_version INTEGER NOT NULL CHECK (assertion_version > 0),
    PRIMARY KEY (operation_id, assertion_id),
    FOREIGN KEY (assertion_id, assertion_version) REFERENCES assertions(assertion_id, version) ON DELETE RESTRICT
);

CREATE TABLE operation_gate_state (
    operation_id TEXT NOT NULL REFERENCES operations(operation_id) ON DELETE RESTRICT,
    gate_code TEXT NOT NULL CHECK (gate_code IN (
        'adapter_qualified',
        'provider_permission',
        'approver_authority',
        'user_capability',
        'exact_action_approved',
        'durable_reconciliation_ready'
    )),
    gate_status TEXT NOT NULL CHECK (gate_status IN ('unknown', 'blocked', 'passed')),
    evidence_sha256 TEXT NOT NULL DEFAULT '' CHECK (evidence_sha256 = '' OR (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*')),
    checked_at TEXT NOT NULL,
    PRIMARY KEY (operation_id, gate_code),
    CHECK (gate_status <> 'passed' OR length(evidence_sha256) = 64)
);

CREATE TABLE approvals (
    approval_id TEXT PRIMARY KEY,
    operation_id TEXT NOT NULL REFERENCES operations(operation_id) ON DELETE RESTRICT,
    operation_type TEXT NOT NULL CHECK (operation_type = 'invoice.draft.create'),
    environment TEXT NOT NULL CHECK (environment = 'sandbox'),
    account_identity TEXT NOT NULL,
    payload_sha256 TEXT NOT NULL CHECK (length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    policy_id TEXT NOT NULL,
    policy_version INTEGER NOT NULL,
    nonce_sha256 TEXT NOT NULL UNIQUE CHECK (length(nonce_sha256) = 64 AND nonce_sha256 NOT GLOB '*[^0-9a-f]*'),
    expires_at TEXT NOT NULL,
    approved_at TEXT NOT NULL,
    FOREIGN KEY (policy_id, policy_version) REFERENCES policies(policy_id, version) ON DELETE RESTRICT
);

CREATE TABLE dispatch_decisions (
    decision_id TEXT PRIMARY KEY,
    operation_id TEXT NOT NULL REFERENCES operations(operation_id) ON DELETE RESTRICT,
    approval_id TEXT NOT NULL UNIQUE REFERENCES approvals(approval_id) ON DELETE RESTRICT,
    decision TEXT NOT NULL CHECK (decision IN ('permitted', 'blocked')),
    reason_digest TEXT NOT NULL CHECK (length(reason_digest) = 64 AND reason_digest NOT GLOB '*[^0-9a-f]*'),
    decided_at TEXT NOT NULL
);

CREATE TABLE approval_consumptions (
    approval_id TEXT PRIMARY KEY REFERENCES approvals(approval_id) ON DELETE RESTRICT,
    decision_id TEXT NOT NULL UNIQUE REFERENCES dispatch_decisions(decision_id) ON DELETE RESTRICT,
    consumed_at TEXT NOT NULL
);

CREATE TABLE execution_attempts (
    attempt_id TEXT PRIMARY KEY,
    operation_id TEXT NOT NULL REFERENCES operations(operation_id) ON DELETE RESTRICT,
    decision_id TEXT NOT NULL UNIQUE REFERENCES dispatch_decisions(decision_id) ON DELETE RESTRICT,
    linearization_sequence INTEGER NOT NULL UNIQUE CHECK (linearization_sequence > 0),
    payload_sha256 TEXT NOT NULL CHECK (length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    provider_request_id TEXT NOT NULL UNIQUE,
    invoice_number TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL CHECK (status IN ('blocked', 'may_have_sent', 'unknown', 'observed', 'verified', 'mismatch', 'failed_definitive')),
    started_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (operation_id)
);

CREATE TABLE provider_observations (
    observation_id TEXT PRIMARY KEY,
    attempt_id TEXT NOT NULL REFERENCES execution_attempts(attempt_id) ON DELETE RESTRICT,
    observation_kind TEXT NOT NULL CHECK (observation_kind IN ('create_response', 'readback', 'search_result')),
    provider_invoice_id TEXT NOT NULL DEFAULT '',
    provider_status TEXT NOT NULL DEFAULT '',
    response_sha256 TEXT NOT NULL CHECK (length(response_sha256) = 64 AND response_sha256 NOT GLOB '*[^0-9a-f]*'),
    observed_at TEXT NOT NULL
);

CREATE TABLE history_events (
    sequence INTEGER PRIMARY KEY CHECK (sequence > 0),
    event_kind TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    detail_sha256 TEXT NOT NULL CHECK (length(detail_sha256) = 64 AND detail_sha256 NOT GLOB '*[^0-9a-f]*'),
    previous_hash TEXT NOT NULL DEFAULT '' CHECK (previous_hash = '' OR (length(previous_hash) = 64 AND previous_hash NOT GLOB '*[^0-9a-f]*')),
    hash TEXT NOT NULL UNIQUE CHECK (length(hash) = 64 AND hash NOT GLOB '*[^0-9a-f]*'),
    occurred_at TEXT NOT NULL
);

CREATE TABLE receipts (
    receipt_id TEXT PRIMARY KEY,
    attempt_id TEXT NOT NULL UNIQUE REFERENCES execution_attempts(attempt_id) ON DELETE RESTRICT,
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    receipt_sha256 TEXT NOT NULL CHECK (length(receipt_sha256) = 64 AND receipt_sha256 NOT GLOB '*[^0-9a-f]*'),
    previous_hash TEXT NOT NULL DEFAULT '' CHECK (previous_hash = '' OR (length(previous_hash) = 64 AND previous_hash NOT GLOB '*[^0-9a-f]*')),
    hash TEXT NOT NULL CHECK (length(hash) = 64 AND hash NOT GLOB '*[^0-9a-f]*'),
    created_at TEXT NOT NULL
);

CREATE INDEX sources_by_agreement ON sources(agreement_id, extraction_state);
CREATE INDEX assertions_by_scope ON assertions(agreement_id, predicate_key, valid_from, valid_until);
CREATE INDEX operations_by_status ON operations(authorization_status, execution_status, created_at);
CREATE INDEX attempts_by_status ON execution_attempts(status, linearization_sequence);
CREATE INDEX observations_by_attempt ON provider_observations(attempt_id, observed_at);

CREATE TRIGGER sources_content_immutable
BEFORE UPDATE OF source_id, filename, content_type, raw_bytes, byte_length, sha256, counterparty_hint, agreement_id, created_at ON sources
BEGIN
    SELECT RAISE(ABORT, 'source versions are immutable');
END;

CREATE TRIGGER sources_extraction_event
AFTER UPDATE OF extraction_state ON sources
WHEN OLD.extraction_state <> NEW.extraction_state
BEGIN
    INSERT INTO source_extraction_events(source_id, version, previous_state, new_state, occurred_at)
    VALUES (
        NEW.source_id,
        COALESCE((SELECT MAX(version) FROM source_extraction_events WHERE source_id = NEW.source_id), 0) + 1,
        OLD.extraction_state,
        NEW.extraction_state,
        strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
    );
END;

CREATE TRIGGER source_extraction_events_no_update
BEFORE UPDATE ON source_extraction_events
BEGIN
    SELECT RAISE(ABORT, 'source extraction events are append-only');
END;

CREATE TRIGGER source_extraction_events_no_delete
BEFORE DELETE ON source_extraction_events
BEGIN
    SELECT RAISE(ABORT, 'source extraction events are retained');
END;

CREATE TRIGGER sources_no_delete
BEFORE DELETE ON sources
BEGIN
    SELECT RAISE(ABORT, 'sources are tombstoned, not deleted');
END;

CREATE TRIGGER source_spans_no_update
BEFORE UPDATE ON source_spans
BEGIN
    SELECT RAISE(ABORT, 'source spans are immutable');
END;

CREATE TRIGGER source_spans_no_delete
BEFORE DELETE ON source_spans
BEGIN
    SELECT RAISE(ABORT, 'source spans are retained');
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

CREATE TRIGGER policies_no_update
BEFORE UPDATE ON policies
BEGIN
    SELECT RAISE(ABORT, 'policy versions are immutable');
END;

CREATE TRIGGER policies_no_delete
BEFORE DELETE ON policies
BEGIN
    SELECT RAISE(ABORT, 'policy versions are retained');
END;

CREATE TRIGGER approvals_no_update
BEFORE UPDATE ON approvals
BEGIN
    SELECT RAISE(ABORT, 'approval envelopes are immutable');
END;

CREATE TRIGGER approvals_no_delete
BEFORE DELETE ON approvals
BEGIN
    SELECT RAISE(ABORT, 'approval envelopes are retained');
END;

CREATE TRIGGER operations_payload_immutable
BEFORE UPDATE OF operation_id, operation_type, canonical_payload, payload_sha256, policy_id, policy_version, environment, account_identity, currency_code, currency_exponent, total_minor, created_at ON operations
BEGIN
    SELECT RAISE(ABORT, 'approved operation payloads are immutable');
END;

CREATE TRIGGER dispatch_requires_six_gates_and_exact_binding
BEFORE INSERT ON dispatch_decisions
WHEN NEW.decision = 'permitted'
BEGIN
    SELECT CASE WHEN (
        SELECT COUNT(*) FROM operation_gate_state
        WHERE operation_id = NEW.operation_id AND gate_status = 'passed'
    ) <> 6 THEN RAISE(ABORT, 'all six dispatch gates must pass') END;
    SELECT CASE WHEN NOT EXISTS (
        SELECT 1 FROM operations AS operation
        JOIN approvals AS approval ON approval.operation_id = operation.operation_id
        WHERE operation.operation_id = NEW.operation_id
          AND approval.approval_id = NEW.approval_id
          AND operation.operation_type = approval.operation_type
          AND operation.environment = approval.environment
          AND operation.account_identity = approval.account_identity
          AND operation.payload_sha256 = approval.payload_sha256
          AND operation.policy_id = approval.policy_id
          AND operation.policy_version = approval.policy_version
    ) THEN RAISE(ABORT, 'approval does not bind the exact operation') END;
END;

CREATE TRIGGER consumption_requires_permitted_decision
BEFORE INSERT ON approval_consumptions
WHEN NOT EXISTS (
    SELECT 1 FROM dispatch_decisions
    WHERE decision_id = NEW.decision_id AND approval_id = NEW.approval_id AND decision = 'permitted'
)
BEGIN
    SELECT RAISE(ABORT, 'only a permitted decision can consume approval');
END;

CREATE TRIGGER attempts_require_consumed_approval
BEFORE INSERT ON execution_attempts
WHEN NOT EXISTS (
    SELECT 1 FROM approval_consumptions WHERE decision_id = NEW.decision_id
)
BEGIN
    SELECT RAISE(ABORT, 'attempt requires a consumed approval');
END;

CREATE TRIGGER attempts_require_frozen_payload
BEFORE INSERT ON execution_attempts
WHEN NOT EXISTS (
    SELECT 1 FROM operations
    WHERE operation_id = NEW.operation_id AND payload_sha256 = NEW.payload_sha256
)
BEGIN
    SELECT RAISE(ABORT, 'attempt payload must match frozen operation');
END;

CREATE TRIGGER operation_authorization_transitions
BEFORE UPDATE OF authorization_status ON operations
WHEN NOT (
    OLD.authorization_status = NEW.authorization_status OR
    (OLD.authorization_status = 'pending' AND NEW.authorization_status IN ('approved', 'blocked', 'expired')) OR
    (OLD.authorization_status = 'approved' AND NEW.authorization_status IN ('consumed', 'blocked', 'expired', 'revoked'))
)
BEGIN
    SELECT RAISE(ABORT, 'invalid authorization state transition');
END;

CREATE TRIGGER operation_execution_transitions
BEFORE UPDATE OF execution_status ON operations
WHEN NOT (
    OLD.execution_status = NEW.execution_status OR
    (OLD.execution_status = 'draft' AND NEW.execution_status IN ('pending', 'blocked', 'cancelled')) OR
    (OLD.execution_status = 'pending' AND NEW.execution_status IN ('blocked', 'may_have_sent', 'cancelled')) OR
    (OLD.execution_status = 'may_have_sent' AND NEW.execution_status IN ('unknown', 'observed', 'failed_definitive')) OR
    (OLD.execution_status = 'unknown' AND NEW.execution_status IN ('observed', 'verified', 'mismatch')) OR
    (OLD.execution_status = 'observed' AND NEW.execution_status IN ('unknown', 'verified', 'mismatch'))
)
BEGIN
    SELECT RAISE(ABORT, 'invalid operation execution state transition');
END;

CREATE TRIGGER attempt_state_transitions
BEFORE UPDATE OF status ON execution_attempts
WHEN NOT (
    OLD.status = NEW.status OR
    (OLD.status = 'may_have_sent' AND NEW.status IN ('unknown', 'observed', 'failed_definitive')) OR
    (OLD.status = 'unknown' AND NEW.status IN ('observed', 'verified', 'mismatch')) OR
    (OLD.status = 'observed' AND NEW.status IN ('unknown', 'verified', 'mismatch'))
)
BEGIN
    SELECT RAISE(ABORT, 'invalid execution attempt state transition');
END;

CREATE TRIGGER history_events_no_update
BEFORE UPDATE ON history_events
BEGIN
    SELECT RAISE(ABORT, 'history events are append-only');
END;

CREATE TRIGGER history_events_no_delete
BEFORE DELETE ON history_events
BEGIN
    SELECT RAISE(ABORT, 'history events are retained');
END;

CREATE TRIGGER observations_no_update
BEFORE UPDATE ON provider_observations
BEGIN
    SELECT RAISE(ABORT, 'provider observations are append-only');
END;

CREATE TRIGGER observations_no_delete
BEFORE DELETE ON provider_observations
BEGIN
    SELECT RAISE(ABORT, 'provider observations are retained');
END;

CREATE TRIGGER receipts_no_update
BEFORE UPDATE ON receipts
BEGIN
    SELECT RAISE(ABORT, 'receipts are append-only');
END;

CREATE TRIGGER receipts_no_delete
BEFORE DELETE ON receipts
BEGIN
    SELECT RAISE(ABORT, 'receipts are retained');
END;

PRAGMA user_version = 1;
