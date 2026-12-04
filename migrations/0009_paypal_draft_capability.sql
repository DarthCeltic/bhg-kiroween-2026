CREATE TABLE paypal_draft_capability_grants (
    grant_id TEXT PRIMARY KEY CHECK (length(grant_id) = 36 AND substr(grant_id, 1, 4) = 'cap_' AND substr(grant_id, 5) NOT GLOB '*[^0-9a-f]*'),
    capability TEXT NOT NULL CHECK (capability = 'invoice.draft.create'),
    environment TEXT NOT NULL CHECK (environment = 'sandbox'),
    credential_fingerprint_sha256 TEXT NOT NULL CHECK (length(credential_fingerprint_sha256) = 64 AND credential_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    account_fingerprint_sha256 TEXT NOT NULL CHECK (length(account_fingerprint_sha256) = 64 AND account_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    identity_check_id TEXT NOT NULL REFERENCES paypal_account_identity_checks(check_id) ON DELETE RESTRICT,
    identity_evidence_sha256 TEXT NOT NULL CHECK (length(identity_evidence_sha256) = 64 AND identity_evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    granted_at TEXT NOT NULL
);

CREATE INDEX paypal_draft_capability_grants_latest
ON paypal_draft_capability_grants(credential_fingerprint_sha256, account_fingerprint_sha256, granted_at DESC, grant_id DESC);

CREATE TRIGGER paypal_draft_capability_grants_no_update
BEFORE UPDATE ON paypal_draft_capability_grants
BEGIN
    SELECT RAISE(ABORT, 'PayPal draft capability grants are immutable');
END;

CREATE TRIGGER paypal_draft_capability_grants_no_delete
BEFORE DELETE ON paypal_draft_capability_grants
BEGIN
    SELECT RAISE(ABORT, 'PayPal draft capability grants are retained');
END;

CREATE TABLE paypal_draft_capability_revocations (
    revocation_id TEXT PRIMARY KEY CHECK (length(revocation_id) = 36 AND substr(revocation_id, 1, 4) = 'rev_' AND substr(revocation_id, 5) NOT GLOB '*[^0-9a-f]*'),
    grant_id TEXT NOT NULL UNIQUE REFERENCES paypal_draft_capability_grants(grant_id) ON DELETE RESTRICT,
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    history_sequence INTEGER NOT NULL UNIQUE REFERENCES history_events(sequence) ON DELETE RESTRICT,
    revoked_at TEXT NOT NULL
);

CREATE TRIGGER paypal_draft_capability_revocations_no_update
BEFORE UPDATE ON paypal_draft_capability_revocations
BEGIN
    SELECT RAISE(ABORT, 'PayPal draft capability revocations are immutable');
END;

CREATE TRIGGER paypal_draft_capability_revocations_no_delete
BEFORE DELETE ON paypal_draft_capability_revocations
BEGIN
    SELECT RAISE(ABORT, 'PayPal draft capability revocations are retained');
END;
