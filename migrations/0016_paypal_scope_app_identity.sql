ALTER TABLE paypal_scope_checks
ADD COLUMN app_id_fingerprint_sha256 TEXT NOT NULL DEFAULT ''
CHECK (
    app_id_fingerprint_sha256 = '' OR
    (length(app_id_fingerprint_sha256) = 64 AND app_id_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*')
);
