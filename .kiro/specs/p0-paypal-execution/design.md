# P0 PayPal execution design

## Plane boundaries

`experience` renders previews and submits owner commands. `authority` verifies policy and issues/consumes one-use approvals. `evidence` supplies immutable source/assertion versions and blocks stale or conflicting operations. `execution` owns the PayPal client secret, provider host/path allowlist, durable entry decision, transport, outcome state, readback, and receipt creation. The Sandbox client, synthetic HTTP tests, SQLite ledger, migration, process lock, restart recovery, and user-confirmed read-only reconciliation route are implemented. The Workbench connects preview to an explicitly confirmed, synthetic-only local review reservation and separate read-only exact-payload/evidence review. A distinct qualification-only service can perform a tightly bounded Sandbox invoice observation sequence only after exact per-run owner confirmation; it uses its own run receipt and never enters the normal dispatcher or modifies a gate. The trusted approval route and normal provider dispatch callers remain unwired; provider dispatch remains disabled.

## State transition

1. Build a local draft preview. Saving a review requires explicit synthetic-only confirmation, the linked Sandbox identity, and the active BHG-local capability; the preview payload and linked evidence are revalidated and frozen as a local review record. This creates no approval, attempt, or PayPal call.
2. The synthetic attestation is immutable and is bound to the frozen payload by the append-only reservation event. Reservation, future approval, and durable entry recheck the source frontier under the same immediate ledger transaction; matching, oversized, quarantined, or unverifiable frontier state blocks the operation.
3. A future trusted owner-to-merchant approval flow must present and approve the exact merchant, recipient, environment, payload, evidence versions, policy, nonce, and expiry. Local review does not approve an operation.
4. A single SQLite transaction revalidates current authority and evidence, consumes the nonce, inserts the attempt as `may_have_sent`, and commits under the configured durability settings.
5. Only after commit, the execution package obtains a sandbox OAuth token and posts to `/v2/invoicing/invoices` with the reserved request ID.
6. Persist the response observation. Then GET `/v2/invoicing/invoices/{invoice_id}` and compare the approved invoice number, currency, recipient, line items, amounts, and draft state.
7. A match becomes `verified`; a mismatch becomes owner review; a timeout, lost response, response-save failure, or ambiguous status becomes `UNKNOWN` and reconciliation-only.
8. A fresh process marks any unresolved `may_have_sent` attempt `UNKNOWN` and makes it eligible for an explicit owner-triggered read-only reconciliation after account/scope checks. It never contacts PayPal or repeats create automatically during recovery.

## Database and recovery

Use SQLite through `database/sql` with the selected pure-Go driver. Configure WAL, `synchronous=FULL`, foreign keys, and a busy timeout for every connection. The execution ledger stores operation identity, frozen payload/hash, approval and evidence versions, environment/account binding, idempotency key, attempt state, observations, and receipts. Add a process lock and startup epoch before enabling dispatch. Keep a hashed ledger identity and startup high-water mark in the OS user config directory, outside the database directory. Missing, invalid, or epoch-mismatched marker state sets durable restore quarantine and appends a hash-linked event. Do not expose quarantine release until a trusted owner authorization path exists.

This marker detects a database-only rollback, move, or loss of the marker. A restore that also rolls back the OS config directory can reproduce both states and is not detected; full restore remains unsupported in P0. A quarantined ledger stays blocked until an owner-authorized release workflow is implemented and restore qualification is complete.

The first P0 qualification uses synthetic data only. Durable source storage remains blocked for real personal documents until at-rest protection, key ownership, backup, restore, and deletion behavior are implemented and qualified.

## Pending-source scope frontier

The current execution-ledger frontier is synthetic-only. It lists at most 100 pending/failed source rows and exposes metadata, effective project/agreement scope, extraction state, classification version, and tombstone status; it never returns bytes or extracted text. A same-origin Workbench action can copy one process-memory Evidence source into SQLite only after explicit synthetic-only confirmation. In one transaction, the copy preserves the source ID, exact bytes, metadata, exact owner-accepted non-retracted assertion versions, and their exact source spans; append-only history and link receipts bind the source/assertion/span digests. An active owner review hold blocks the copy, replays are idempotent, and a mismatch or missing supersession dependency fails closed. The Workbench response exposes only the source frontier entry, assertion count, and digest. Draft reservation joins only assertion versions with verified synthetic link receipts. This action is a rehearsal: the session importer already decodes accepted text and has no extraction queue, so pending/failed is not a real extractor result. A separately confirmed state-completion event is hash-linked and append-only.

Each scope event stores a unique history sequence and canonical event digest. Frontier listing and classification verify the complete history chain plus event version/supersession order, source digest, event digest, and matching history row before showing or extending classified scope. Draft reservation, approval, and dispatch perform the same verification before trusting classified scope and verify the append-only synthetic source/assertion-link receipts used by the operation. An invalid or missing link rejects the read/write or operation. Draft preview shows exact matching source IDs, scope effects, and next actions; preview and durable reservation/dispatch guards apply the same fail-closed scope rules, including incomplete selected evidence scope. Frontier errors and truncation stay blocked. Real imported documents, real extraction status, and operation dispatch remain out of scope until storage/privacy and workflow qualification are complete.

## Provider request rules

- Base URL is a constant for the sandbox host.
- OAuth uses the sandbox client credentials and is cached only inside the execution client.
- Invoice number is derived from the reserved operation ID and fits PayPal's documented 25-character limit.
- Money is represented as integer minor units until serialization.
- The create method is the only provider write method in the client. No send, payment, reminder, refund, or capture method exists.
- The read-only reconciliation route accepts only a local operation ID and explicit confirmation. The execution service resolves the sole current `unknown` attempt, verifies its account binding against the latest owner-consented identity receipt and current app's invoice-read receipt, and calls only exact invoice search plus one exact-match readback.
- A separate owner-confirmed permission probe searches once using a generated `BHGQ-` synthetic invoice number, with page size 1. It sends no recipient or source data, discards invoice fields, and retains only endpoint-access/collision booleans, a client fingerprint, timestamp, and local digest. This endpoint observation does not qualify connected merchant authority or draft-create permission.
- Operation account binding uses the value `paypal-sandbox:<account-fingerprint-sha256>`; it contains no raw PayPal account identifier. The future reservation/API caller must derive this value inside `execution` from the current linked-account receipt, never accept it from the browser.
- `PayPal-Request-Id` is included as a stable correlation/idempotency key, but no BHG retry guarantee depends on the provider honoring it.
