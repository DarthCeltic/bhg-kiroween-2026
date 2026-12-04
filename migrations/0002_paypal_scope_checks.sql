CREATE TABLE paypal_scope_checks (
    check_id TEXT PRIMARY KEY,
    environment TEXT NOT NULL CHECK (environment = 'sandbox'),
    credential_fingerprint_sha256 TEXT NOT NULL CHECK (length(credential_fingerprint_sha256) = 64 AND credential_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    invoice_read INTEGER NOT NULL CHECK (invoice_read IN (0, 1)),
    draft_create INTEGER NOT NULL CHECK (draft_create IN (0, 1)),
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    checked_at TEXT NOT NULL
);

CREATE INDEX paypal_scope_checks_latest
ON paypal_scope_checks(credential_fingerprint_sha256, checked_at DESC, check_id DESC);

CREATE TRIGGER paypal_scope_checks_no_update
BEFORE UPDATE ON paypal_scope_checks
BEGIN
    SELECT RAISE(ABORT, 'PayPal scope checks are immutable');
END;

CREATE TRIGGER paypal_scope_checks_no_delete
BEFORE DELETE ON paypal_scope_checks
BEGIN
    SELECT RAISE(ABORT, 'PayPal scope checks are retained');
END;
