CREATE TABLE paypal_first_party_dashboard_reviews (
    review_id TEXT PRIMARY KEY CHECK (length(review_id) = 36 AND substr(review_id, 1, 4) = 'pda_' AND substr(review_id, 5) NOT GLOB '*[^0-9a-f]*'),
    environment TEXT NOT NULL CHECK (environment = 'sandbox'),
    account_fingerprint_sha256 TEXT NOT NULL CHECK (length(account_fingerprint_sha256) = 64 AND account_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    credential_fingerprint_sha256 TEXT NOT NULL CHECK (length(credential_fingerprint_sha256) = 64 AND credential_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    app_id_fingerprint_sha256 TEXT NOT NULL CHECK (length(app_id_fingerprint_sha256) = 64 AND app_id_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    seller_account_type TEXT NOT NULL CHECK (seller_account_type = 'BUSINESS'),
    invoicing_enabled INTEGER NOT NULL CHECK (invoicing_enabled = 1),
    artifact_sha256 TEXT NOT NULL CHECK (length(artifact_sha256) = 64 AND artifact_sha256 NOT GLOB '*[^0-9a-f]*'),
    identity_check_id TEXT NOT NULL REFERENCES paypal_account_identity_checks(check_id) ON DELETE RESTRICT,
    identity_evidence_sha256 TEXT NOT NULL CHECK (length(identity_evidence_sha256) = 64 AND identity_evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    identity_history_sequence INTEGER NOT NULL REFERENCES history_events(sequence) ON DELETE RESTRICT,
    scope_check_id TEXT NOT NULL REFERENCES paypal_scope_checks(check_id) ON DELETE RESTRICT,
    scope_evidence_sha256 TEXT NOT NULL CHECK (length(scope_evidence_sha256) = 64 AND scope_evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    scope_history_sequence INTEGER NOT NULL REFERENCES history_events(sequence) ON DELETE RESTRICT,
    version INTEGER NOT NULL CHECK (version > 0),
    supersedes_review_id TEXT REFERENCES paypal_first_party_dashboard_reviews(review_id) ON DELETE RESTRICT,
    owner_action_sha256 TEXT NOT NULL CHECK (length(owner_action_sha256) = 64 AND owner_action_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_action_payload_sha256 TEXT NOT NULL CHECK (length(owner_action_payload_sha256) = 64 AND owner_action_payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_action_evidence_sha256 TEXT NOT NULL CHECK (length(owner_action_evidence_sha256) = 64 AND owner_action_evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_challenge_id TEXT NOT NULL UNIQUE CHECK (length(owner_challenge_id) = 32 AND owner_challenge_id NOT GLOB '*[^0-9a-f]*'),
    actor_credential_sha256 TEXT NOT NULL CHECK (length(actor_credential_sha256) = 64 AND actor_credential_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_verified_at TEXT NOT NULL,
    owner_challenge_expires_at TEXT NOT NULL,
    freshness_policy_id TEXT NOT NULL CHECK (freshness_policy_id = 'paypal_account_permission_freshness_v1'),
    permission_max_age_ns INTEGER NOT NULL CHECK (permission_max_age_ns > 0),
    reviewed_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    UNIQUE (environment, account_fingerprint_sha256, credential_fingerprint_sha256, version),
    CHECK (identity_history_sequence > 0 AND scope_history_sequence > 0),
    CHECK (reviewed_at = owner_verified_at)
);

CREATE INDEX paypal_first_party_dashboard_reviews_latest
ON paypal_first_party_dashboard_reviews(environment, account_fingerprint_sha256, credential_fingerprint_sha256, history_sequence DESC);

CREATE TRIGGER paypal_first_party_dashboard_reviews_no_update
BEFORE UPDATE ON paypal_first_party_dashboard_reviews
BEGIN
    SELECT RAISE(ABORT, 'PayPal first-party dashboard reviews are append-only');
END;

CREATE TRIGGER paypal_first_party_dashboard_reviews_no_delete
BEFORE DELETE ON paypal_first_party_dashboard_reviews
BEGIN
    SELECT RAISE(ABORT, 'PayPal first-party dashboard reviews are retained');
END;

CREATE TABLE paypal_first_party_invoice_read_receipts (
    receipt_id TEXT PRIMARY KEY CHECK (length(receipt_id) = 36 AND substr(receipt_id, 1, 4) = 'ppr_' AND substr(receipt_id, 5) NOT GLOB '*[^0-9a-f]*'),
    environment TEXT NOT NULL CHECK (environment = 'sandbox'),
    account_fingerprint_sha256 TEXT NOT NULL CHECK (length(account_fingerprint_sha256) = 64 AND account_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    credential_fingerprint_sha256 TEXT NOT NULL CHECK (length(credential_fingerprint_sha256) = 64 AND credential_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    app_id_fingerprint_sha256 TEXT NOT NULL CHECK (length(app_id_fingerprint_sha256) = 64 AND app_id_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    invoice_id_fingerprint_sha256 TEXT NOT NULL CHECK (length(invoice_id_fingerprint_sha256) = 64 AND invoice_id_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    method TEXT NOT NULL CHECK (method = 'GET'),
    path TEXT NOT NULL CHECK (path = '/v2/invoicing/invoices/{invoice_id}'),
    http_status INTEGER NOT NULL CHECK (http_status BETWEEN 100 AND 599),
    read_only INTEGER NOT NULL CHECK (read_only = 1),
    permission_state TEXT NOT NULL CHECK (permission_state IN ('granted', 'denied')),
    dashboard_review_id TEXT NOT NULL REFERENCES paypal_first_party_dashboard_reviews(review_id) ON DELETE RESTRICT,
    dashboard_evidence_sha256 TEXT NOT NULL CHECK (length(dashboard_evidence_sha256) = 64 AND dashboard_evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    dashboard_history_sequence INTEGER NOT NULL REFERENCES history_events(sequence) ON DELETE RESTRICT,
    identity_check_id TEXT NOT NULL REFERENCES paypal_account_identity_checks(check_id) ON DELETE RESTRICT,
    identity_evidence_sha256 TEXT NOT NULL CHECK (length(identity_evidence_sha256) = 64 AND identity_evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    identity_history_sequence INTEGER NOT NULL REFERENCES history_events(sequence) ON DELETE RESTRICT,
    scope_check_id TEXT NOT NULL REFERENCES paypal_scope_checks(check_id) ON DELETE RESTRICT,
    scope_evidence_sha256 TEXT NOT NULL CHECK (length(scope_evidence_sha256) = 64 AND scope_evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    scope_history_sequence INTEGER NOT NULL REFERENCES history_events(sequence) ON DELETE RESTRICT,
    owner_action_sha256 TEXT NOT NULL CHECK (length(owner_action_sha256) = 64 AND owner_action_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_action_payload_sha256 TEXT NOT NULL CHECK (length(owner_action_payload_sha256) = 64 AND owner_action_payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_action_evidence_sha256 TEXT NOT NULL CHECK (length(owner_action_evidence_sha256) = 64 AND owner_action_evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_challenge_id TEXT NOT NULL UNIQUE CHECK (length(owner_challenge_id) = 32 AND owner_challenge_id NOT GLOB '*[^0-9a-f]*'),
    actor_credential_sha256 TEXT NOT NULL CHECK (length(actor_credential_sha256) = 64 AND actor_credential_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_verified_at TEXT NOT NULL,
    owner_challenge_expires_at TEXT NOT NULL,
    checked_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    CHECK (dashboard_history_sequence < history_sequence),
    CHECK (identity_history_sequence < history_sequence),
    CHECK (scope_history_sequence < history_sequence),
    CHECK ((http_status = 200 AND permission_state = 'granted') OR (http_status <> 200 AND permission_state = 'denied'))
);

CREATE INDEX paypal_first_party_invoice_read_latest
ON paypal_first_party_invoice_read_receipts(environment, account_fingerprint_sha256, credential_fingerprint_sha256, invoice_id_fingerprint_sha256, history_sequence DESC);

CREATE TRIGGER paypal_first_party_invoice_read_receipts_no_update
BEFORE UPDATE ON paypal_first_party_invoice_read_receipts
BEGIN
    SELECT RAISE(ABORT, 'PayPal first-party invoice read receipts are append-only');
END;

CREATE TRIGGER paypal_first_party_invoice_read_receipts_no_delete
BEFORE DELETE ON paypal_first_party_invoice_read_receipts
BEGIN
    SELECT RAISE(ABORT, 'PayPal first-party invoice read receipts are retained');
END;
