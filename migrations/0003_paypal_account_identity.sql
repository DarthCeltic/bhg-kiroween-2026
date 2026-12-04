CREATE TABLE paypal_account_identity_checks (
    check_id TEXT PRIMARY KEY CHECK (length(check_id) = 36 AND substr(check_id, 1, 4) = 'pai_' AND substr(check_id, 5) NOT GLOB '*[^0-9a-f]*'),
    environment TEXT NOT NULL CHECK (environment = 'sandbox'),
    credential_fingerprint_sha256 TEXT NOT NULL CHECK (length(credential_fingerprint_sha256) = 64 AND credential_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    account_fingerprint_sha256 TEXT NOT NULL CHECK (length(account_fingerprint_sha256) = 64 AND account_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    account_type TEXT NOT NULL CHECK (account_type IN ('PERSONAL', 'BUSINESS', 'PREMIER')),
    verified_account INTEGER NOT NULL CHECK (verified_account IN (0, 1)),
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    checked_at TEXT NOT NULL
);

CREATE INDEX paypal_account_identity_checks_latest
ON paypal_account_identity_checks(credential_fingerprint_sha256, checked_at DESC, check_id DESC);

CREATE TRIGGER paypal_account_identity_checks_no_update
BEFORE UPDATE ON paypal_account_identity_checks
BEGIN
    SELECT RAISE(ABORT, 'PayPal account identity checks are immutable');
END;

CREATE TRIGGER paypal_account_identity_checks_no_delete
BEFORE DELETE ON paypal_account_identity_checks
BEGIN
    SELECT RAISE(ABORT, 'PayPal account identity checks are retained');
END;
