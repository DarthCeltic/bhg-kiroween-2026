CREATE TABLE paypal_merchant_authority_receipts (
    receipt_id TEXT PRIMARY KEY CHECK (length(receipt_id) = 36 AND substr(receipt_id, 1, 4) = 'pmp_' AND substr(receipt_id, 5) NOT GLOB '*[^0-9a-f]*'),
    environment TEXT NOT NULL CHECK (environment IN ('sandbox', 'live')),
    account_fingerprint_sha256 TEXT NOT NULL CHECK (length(account_fingerprint_sha256) = 64 AND account_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    credential_fingerprint_sha256 TEXT NOT NULL CHECK (length(credential_fingerprint_sha256) = 64 AND credential_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    operation TEXT NOT NULL CHECK (operation = 'invoice.draft.create'),
    permission_state TEXT NOT NULL CHECK (permission_state = 'granted'),
    authority_source TEXT NOT NULL CHECK (authority_source = 'verified_owner_action'),
    version INTEGER NOT NULL CHECK (version > 0),
    supersedes_receipt_id TEXT REFERENCES paypal_merchant_authority_receipts(receipt_id) ON DELETE RESTRICT,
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
    freshness_policy_id TEXT NOT NULL CHECK (freshness_policy_id = 'paypal_account_permission_freshness_v1'),
    permission_max_age_ns INTEGER NOT NULL CHECK (permission_max_age_ns > 0),
    checked_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    UNIQUE (environment, account_fingerprint_sha256, credential_fingerprint_sha256, operation, version),
    CHECK (identity_history_sequence > 0 AND scope_history_sequence > 0),
    CHECK (checked_at = owner_verified_at)
);

CREATE INDEX paypal_merchant_authority_latest
ON paypal_merchant_authority_receipts(environment, credential_fingerprint_sha256, operation, history_sequence DESC);

CREATE INDEX paypal_merchant_authority_versions
ON paypal_merchant_authority_receipts(environment, account_fingerprint_sha256, credential_fingerprint_sha256, operation, version DESC);

CREATE TRIGGER paypal_merchant_authority_receipts_no_update
BEFORE UPDATE ON paypal_merchant_authority_receipts
BEGIN
    SELECT RAISE(ABORT, 'PayPal merchant authority receipts are append-only');
END;

CREATE TRIGGER paypal_merchant_authority_receipts_no_delete
BEFORE DELETE ON paypal_merchant_authority_receipts
BEGIN
    SELECT RAISE(ABORT, 'PayPal merchant authority receipts are retained');
END;

CREATE TABLE paypal_merchant_authority_revocations (
    revocation_id TEXT PRIMARY KEY CHECK (length(revocation_id) = 36 AND substr(revocation_id, 1, 4) = 'pvr_' AND substr(revocation_id, 5) NOT GLOB '*[^0-9a-f]*'),
    receipt_id TEXT NOT NULL UNIQUE REFERENCES paypal_merchant_authority_receipts(receipt_id) ON DELETE RESTRICT,
    receipt_evidence_sha256 TEXT NOT NULL CHECK (length(receipt_evidence_sha256) = 64 AND receipt_evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_action_sha256 TEXT NOT NULL CHECK (length(owner_action_sha256) = 64 AND owner_action_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_action_payload_sha256 TEXT NOT NULL CHECK (length(owner_action_payload_sha256) = 64 AND owner_action_payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_action_evidence_sha256 TEXT NOT NULL CHECK (length(owner_action_evidence_sha256) = 64 AND owner_action_evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_challenge_id TEXT NOT NULL UNIQUE CHECK (length(owner_challenge_id) = 32 AND owner_challenge_id NOT GLOB '*[^0-9a-f]*'),
    actor_credential_sha256 TEXT NOT NULL CHECK (length(actor_credential_sha256) = 64 AND actor_credential_sha256 NOT GLOB '*[^0-9a-f]*'),
    owner_verified_at TEXT NOT NULL,
    owner_challenge_expires_at TEXT NOT NULL,
    revoked_at TEXT NOT NULL,
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    CHECK (revoked_at = owner_verified_at)
);

CREATE INDEX paypal_merchant_authority_revocations_receipt
ON paypal_merchant_authority_revocations(receipt_id, history_sequence);

CREATE TRIGGER paypal_merchant_authority_revocations_no_update
BEFORE UPDATE ON paypal_merchant_authority_revocations
BEGIN
    SELECT RAISE(ABORT, 'PayPal merchant authority revocations are append-only');
END;

CREATE TRIGGER paypal_merchant_authority_revocations_no_delete
BEFORE DELETE ON paypal_merchant_authority_revocations
BEGIN
    SELECT RAISE(ABORT, 'PayPal merchant authority revocations are retained');
END;
