-- Per-operation gate evaluations are immutable and hash-linked. A later
-- evaluation supersedes the earlier one by history order; revocations remain
-- separate append-only rows so old evidence is never rewritten.
CREATE TABLE dispatch_gate_receipts (
    gate_receipt_id TEXT PRIMARY KEY CHECK (length(gate_receipt_id) = 36 AND substr(gate_receipt_id, 1, 4) = 'dgr_' AND substr(gate_receipt_id, 5) NOT GLOB '*[^0-9a-f]*'),
    operation_id TEXT NOT NULL REFERENCES operations(operation_id) ON DELETE RESTRICT,
    gate_code TEXT NOT NULL CHECK (gate_code IN (
        'adapter_qualified',
        'provider_permission',
        'approver_authority',
        'user_capability',
        'exact_action_approved',
        'durable_reconciliation_ready'
    )),
    operation_type TEXT NOT NULL CHECK (operation_type = 'invoice.draft.create'),
    environment TEXT NOT NULL CHECK (environment = 'sandbox'),
    account_identity_sha256 TEXT NOT NULL CHECK (length(account_identity_sha256) = 64 AND account_identity_sha256 NOT GLOB '*[^0-9a-f]*'),
    payload_sha256 TEXT NOT NULL CHECK (length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    policy_id TEXT NOT NULL,
    policy_version INTEGER NOT NULL CHECK (policy_version > 0),
    evaluator_id TEXT NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('qualified', 'missing', 'stale', 'contradictory', 'unavailable')),
    reason_sha256 TEXT NOT NULL CHECK (length(reason_sha256) = 64 AND reason_sha256 NOT GLOB '*[^0-9a-f]*'),
    evidence_type TEXT NOT NULL DEFAULT '',
    evidence_receipt_sha256 TEXT NOT NULL DEFAULT '' CHECK (evidence_receipt_sha256 = '' OR (length(evidence_receipt_sha256) = 64 AND evidence_receipt_sha256 NOT GLOB '*[^0-9a-f]*')),
    evidence_sha256 TEXT NOT NULL DEFAULT '' CHECK (evidence_sha256 = '' OR (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*')),
    evidence_checked_at TEXT NOT NULL DEFAULT '',
    evaluated_at TEXT NOT NULL,
    evaluated_at_unix_ns INTEGER NOT NULL CHECK (evaluated_at_unix_ns > 0),
    expires_at TEXT NOT NULL DEFAULT '',
    expires_at_unix_ns INTEGER NOT NULL DEFAULT 0 CHECK (expires_at_unix_ns >= 0),
    receipt_sha256 TEXT NOT NULL CHECK (length(receipt_sha256) = 64 AND receipt_sha256 NOT GLOB '*[^0-9a-f]*'),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    UNIQUE (operation_id, gate_code, history_sequence),
    UNIQUE (gate_receipt_id, gate_code),
    CHECK (outcome <> 'qualified' OR (evidence_type <> '' AND length(evidence_receipt_sha256) = 64 AND length(evidence_sha256) = 64 AND evidence_checked_at <> '' AND expires_at <> '' AND expires_at_unix_ns > evaluated_at_unix_ns)),
    CHECK (
        (gate_code = 'adapter_qualified' AND evaluator_id = 'paypal_adapter_qualification_v1' AND evidence_type = 'paypal_sandbox_adapter_qualification') OR
        (gate_code = 'provider_permission' AND evaluator_id = 'paypal_account_permission_v1' AND evidence_type = 'paypal_connected_account_permission') OR
        (gate_code = 'approver_authority' AND evaluator_id = 'bhg_approver_authority_v1' AND evidence_type = 'bhg_approver_merchant_authority') OR
        (gate_code = 'user_capability' AND evaluator_id = 'bhg_user_capability_v1' AND evidence_type = 'bhg_user_capability') OR
        (gate_code = 'exact_action_approved' AND evaluator_id = 'bhg_exact_action_approval_v1' AND evidence_type = 'bhg_exact_action_approval') OR
        (gate_code = 'durable_reconciliation_ready' AND evaluator_id = 'bhg_durable_reconciliation_v1' AND evidence_type = 'bhg_durable_reconciliation')
    )
);

CREATE INDEX dispatch_gate_receipts_current ON dispatch_gate_receipts(operation_id, gate_code, history_sequence DESC);

ALTER TABLE dispatch_decisions ADD COLUMN decided_at_unix_ns INTEGER NOT NULL DEFAULT 0 CHECK (decided_at_unix_ns >= 0);

CREATE TRIGGER dispatch_gate_receipts_no_update
BEFORE UPDATE ON dispatch_gate_receipts
BEGIN
    SELECT RAISE(ABORT, 'dispatch gate receipts are append-only');
END;

CREATE TRIGGER dispatch_gate_receipts_no_delete
BEFORE DELETE ON dispatch_gate_receipts
BEGIN
    SELECT RAISE(ABORT, 'dispatch gate receipts are retained');
END;

CREATE TABLE dispatch_gate_receipt_revocations (
    revocation_id TEXT PRIMARY KEY CHECK (length(revocation_id) = 37 AND substr(revocation_id, 1, 5) = 'dgrv_' AND substr(revocation_id, 6) NOT GLOB '*[^0-9a-f]*'),
    gate_receipt_id TEXT NOT NULL UNIQUE,
    gate_code TEXT NOT NULL,
    reason TEXT NOT NULL CHECK (reason IN ('stale_approval', 'owner_revoked', 'provider_permission_revoked', 'capability_revoked', 'evidence_stale', 'integrity_failure', 'superseded')),
    invalidated_at TEXT NOT NULL,
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    FOREIGN KEY (gate_receipt_id, gate_code) REFERENCES dispatch_gate_receipts(gate_receipt_id, gate_code) ON DELETE RESTRICT
);

CREATE INDEX dispatch_gate_receipt_revocations_history ON dispatch_gate_receipt_revocations(history_sequence);

CREATE TRIGGER dispatch_gate_receipt_revocations_no_update
BEFORE UPDATE ON dispatch_gate_receipt_revocations
BEGIN
    SELECT RAISE(ABORT, 'dispatch gate receipt revocations are append-only');
END;

CREATE TRIGGER dispatch_gate_receipt_revocations_no_delete
BEFORE DELETE ON dispatch_gate_receipt_revocations
BEGIN
    SELECT RAISE(ABORT, 'dispatch gate receipt revocations are retained');
END;

CREATE TABLE dispatch_decision_gate_receipts (
    decision_id TEXT NOT NULL REFERENCES dispatch_decisions(decision_id) ON DELETE RESTRICT DEFERRABLE INITIALLY DEFERRED,
    gate_code TEXT NOT NULL CHECK (gate_code IN (
        'adapter_qualified',
        'provider_permission',
        'approver_authority',
        'user_capability',
        'exact_action_approved',
        'durable_reconciliation_ready'
    )),
    gate_receipt_id TEXT NOT NULL,
    receipt_sha256 TEXT NOT NULL CHECK (length(receipt_sha256) = 64 AND receipt_sha256 NOT GLOB '*[^0-9a-f]*'),
    PRIMARY KEY (decision_id, gate_code),
    UNIQUE (decision_id, gate_receipt_id),
    FOREIGN KEY (gate_receipt_id, gate_code) REFERENCES dispatch_gate_receipts(gate_receipt_id, gate_code) ON DELETE RESTRICT
);

CREATE TRIGGER dispatch_decision_gate_receipts_no_update
BEFORE UPDATE ON dispatch_decision_gate_receipts
BEGIN
    SELECT RAISE(ABORT, 'dispatch decision gate receipts are immutable');
END;

CREATE TRIGGER dispatch_decision_gate_receipts_no_delete
BEFORE DELETE ON dispatch_decision_gate_receipts
BEGIN
    SELECT RAISE(ABORT, 'dispatch decision gate receipts are retained');
END;

CREATE TRIGGER dispatch_decisions_no_update
BEFORE UPDATE ON dispatch_decisions
BEGIN
    SELECT RAISE(ABORT, 'dispatch decisions are immutable');
END;

CREATE TRIGGER dispatch_decisions_no_delete
BEFORE DELETE ON dispatch_decisions
BEGIN
    SELECT RAISE(ABORT, 'dispatch decisions are retained');
END;

CREATE TRIGGER dispatch_decisions_require_current_gate_receipts
BEFORE INSERT ON dispatch_decisions
WHEN NEW.decision = 'permitted'
BEGIN
    SELECT CASE WHEN (
        SELECT COUNT(DISTINCT gate_code) FROM dispatch_decision_gate_receipts
        WHERE decision_id = NEW.decision_id
    ) <> 6 THEN RAISE(ABORT, 'all six current gate receipts must be linked before dispatch') END;
    SELECT CASE WHEN EXISTS (
        SELECT 1
        FROM dispatch_decision_gate_receipts AS link
        JOIN dispatch_gate_receipts AS receipt
          ON receipt.gate_receipt_id = link.gate_receipt_id AND receipt.gate_code = link.gate_code
        JOIN operations AS operation ON operation.operation_id = NEW.operation_id
        WHERE link.decision_id = NEW.decision_id
          AND (
            link.receipt_sha256 <> receipt.receipt_sha256 OR
            receipt.operation_id <> NEW.operation_id OR
            receipt.operation_type <> operation.operation_type OR
            receipt.environment <> operation.environment OR
            receipt.payload_sha256 <> operation.payload_sha256 OR
            receipt.policy_id <> operation.policy_id OR
            receipt.policy_version <> operation.policy_version OR
            receipt.outcome <> 'qualified' OR
            NEW.decided_at_unix_ns <= 0 OR
            receipt.evaluated_at_unix_ns > NEW.decided_at_unix_ns OR
            receipt.expires_at_unix_ns <= NEW.decided_at_unix_ns OR
            receipt.history_sequence <> (
                SELECT MAX(current.history_sequence) FROM dispatch_gate_receipts AS current
                WHERE current.operation_id = receipt.operation_id AND current.gate_code = receipt.gate_code
            ) OR
            NOT EXISTS (
                SELECT 1 FROM history_events AS event
                WHERE event.sequence = receipt.history_sequence
                  AND event.event_kind = 'dispatch_gate.evaluated'
                  AND event.entity_id = receipt.gate_receipt_id
                  AND event.detail_sha256 = receipt.receipt_sha256
                  AND event.occurred_at = receipt.evaluated_at
            ) OR
            EXISTS (
                SELECT 1 FROM dispatch_gate_receipt_revocations AS revoked
                WHERE revoked.gate_receipt_id = receipt.gate_receipt_id
            ) OR
            NOT EXISTS (
                SELECT 1 FROM operation_gate_state AS state
                WHERE state.operation_id = NEW.operation_id
                  AND state.gate_code = link.gate_code
                  AND state.gate_status = 'passed'
                  AND state.evidence_sha256 = receipt.evidence_sha256
                  AND state.checked_at = receipt.evaluated_at
            )
          )
    ) THEN RAISE(ABORT, 'dispatch gate receipt is stale, revoked, or bound to another operation') END;
END;
