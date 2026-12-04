ALTER TABLE operations
ADD COLUMN synthetic_only_confirmed INTEGER NOT NULL DEFAULT 0 CHECK (synthetic_only_confirmed IN (0, 1));

INSERT INTO policies(policy_id, version, canonical_json, sha256, recorded_at)
VALUES (
    'p0_paypal_invoice_draft',
    1,
    '{"authorization":"owner_explicit_approval_required","dispatch":"locked_until_all_six_gates_qualified","environment":"sandbox","operation":"invoice.draft.create","synthetic_only":true,"version":1}',
    'b858ca9a0367ccdbf1c1c09abd5423826740a86b1e66710d24c9168934c67b36',
    strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
);

CREATE TRIGGER operations_synthetic_attestation_immutable
BEFORE UPDATE OF synthetic_only_confirmed ON operations
WHEN OLD.synthetic_only_confirmed <> NEW.synthetic_only_confirmed
BEGIN
    SELECT RAISE(ABORT, 'synthetic-only confirmation is immutable');
END;
