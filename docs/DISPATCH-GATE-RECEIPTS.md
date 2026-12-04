# Dispatch gate receipt contract

This is an execution-ledger contract for the synthetic `invoice.draft.create` boundary. It does not enable provider writes or add a product dispatch route.

## Receipt binding

Each evaluation appends a new `dispatch_gate_receipts` row and a corresponding hash-linked `dispatch_gate.evaluated` history event. The receipt binds one operation ID and gate to the operation type, Sandbox environment, account-identity digest, payload digest, policy ID/version, evaluator ID, evidence type/reference digest, evidence digest, evaluation time, and expiry. Neither the account identity nor evidence receipt identifier is duplicated into the receipt. Evaluator and evidence-type pairs are fixed in both code and schema. Qualified receipts require an exact evidence receipt digest, evidence digest, checked time, and mandatory future expiry.

Evaluations are append-only. The receipt with the newest history sequence is authoritative for each operation/gate. A newer blocked, stale, contradictory, or unavailable result supersedes an older qualified result. Expiry and exact operation fields are rechecked in the same SQL transaction that enters the pre-transport boundary.

## Revocation and dispatch consumption

Revocation appends a separate hash-linked row; it never edits or deletes the evaluation. Stale source/approval invalidation revokes the current exact-action approval receipt in the same transaction that blocks the operation. Revoking a BHG-local invoice-draft grant also revokes only per-operation `user_capability` receipts that reference that exact grant and account. Neither path changes global gate readiness.

Before a permitted dispatch decision is inserted, execution loads and verifies the latest receipt for every required gate. It checks the evaluator policy, operation and account binding, evidence digest, history reference, expiry, revocation state, and the mutable gate projection. It then stores all six receipt IDs and digests in `dispatch_decision_gate_receipts`, hashes that set into the decision digest, and inserts the decision and one-use execution attempt in the same transaction. SQLite rejects a permitted decision without six distinct current receipt links, exact operation binding, and a non-expired receipt set. Decisions and their receipt links are immutable thereafter.

## Current qualification boundary

Fresh exact owner approval and a currently active, history-verified BHG-local capability grant have per-operation receipt producers in the approval path. The user-capability receipt expires no later than the exact approval and is revoked when its referenced local grant is revoked. The other four gates remain unqualified and have no per-operation receipt producer, so no normal path can assemble six qualifying receipts. Synthetic fixture helpers are in `_test.go` and produce no provider evidence. No provider route, credentials, PayPal request, invoice send, or payment recording is added here; this contract does not enable provider writes.
