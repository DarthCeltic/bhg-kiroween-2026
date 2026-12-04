CREATE TABLE approval_owner_action_proofs (
    approval_id TEXT PRIMARY KEY REFERENCES approvals(approval_id) ON DELETE RESTRICT,
    action_sha256 TEXT NOT NULL CHECK (length(action_sha256) = 64 AND action_sha256 NOT GLOB '*[^0-9a-f]*'),
    challenge_id TEXT NOT NULL UNIQUE CHECK (length(challenge_id) = 32 AND challenge_id NOT GLOB '*[^0-9a-f]*'),
    credential_sha256 TEXT NOT NULL CHECK (length(credential_sha256) = 64 AND credential_sha256 NOT GLOB '*[^0-9a-f]*'),
    verified_at TEXT NOT NULL,
    challenge_expires_at TEXT NOT NULL,
    proof_sha256 TEXT NOT NULL CHECK (length(proof_sha256) = 64 AND proof_sha256 NOT GLOB '*[^0-9a-f]*')
);

CREATE TRIGGER approval_owner_action_proofs_no_update
BEFORE UPDATE ON approval_owner_action_proofs
BEGIN
    SELECT RAISE(ABORT, 'approval owner-action proofs are append-only');
END;

CREATE TRIGGER approval_owner_action_proofs_no_delete
BEFORE DELETE ON approval_owner_action_proofs
BEGIN
    SELECT RAISE(ABORT, 'approval owner-action proofs are append-only');
END;
