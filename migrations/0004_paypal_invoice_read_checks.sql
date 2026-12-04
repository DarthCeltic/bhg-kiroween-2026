CREATE TABLE paypal_invoice_read_checks (
    check_id TEXT PRIMARY KEY CHECK (length(check_id) = 36 AND substr(check_id, 1, 4) = 'pir_' AND substr(check_id, 5) NOT GLOB '*[^0-9a-f]*'),
    environment TEXT NOT NULL CHECK (environment = 'sandbox'),
    credential_fingerprint_sha256 TEXT NOT NULL CHECK (length(credential_fingerprint_sha256) = 64 AND credential_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
    probe_number_sha256 TEXT NOT NULL CHECK (length(probe_number_sha256) = 64 AND probe_number_sha256 NOT GLOB '*[^0-9a-f]*'),
    endpoint_accessible INTEGER NOT NULL CHECK (endpoint_accessible IN (0, 1)),
    probe_matched_existing_invoice INTEGER NOT NULL CHECK (probe_matched_existing_invoice IN (0, 1)),
    evidence_sha256 TEXT NOT NULL CHECK (length(evidence_sha256) = 64 AND evidence_sha256 NOT GLOB '*[^0-9a-f]*'),
    checked_at TEXT NOT NULL,
    CHECK (probe_matched_existing_invoice = 0 OR endpoint_accessible = 1)
);

CREATE INDEX paypal_invoice_read_checks_latest
ON paypal_invoice_read_checks(credential_fingerprint_sha256, checked_at DESC, check_id DESC);

CREATE TRIGGER paypal_invoice_read_checks_no_update
BEFORE UPDATE ON paypal_invoice_read_checks
BEGIN
    SELECT RAISE(ABORT, 'PayPal invoice read checks are immutable');
END;

CREATE TRIGGER paypal_invoice_read_checks_no_delete
BEFORE DELETE ON paypal_invoice_read_checks
BEGIN
    SELECT RAISE(ABORT, 'PayPal invoice read checks are retained');
END;
