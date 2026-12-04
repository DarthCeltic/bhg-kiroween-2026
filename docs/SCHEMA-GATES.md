# P0 schema decisions and qualification gates

The supplied database schema is a sketch. The following repairs were carried into migration `0001_initial.sql` as implementation constraints; they are not yet a passing P0 qualification result:

1. Add source extraction state, counterparty hint, and agreement id. Unextracted or failed matching sources block the dependent operation.
2. Add agreement id and superseded-assertion linkage so separate projects do not false-conflict and temporary values override only their valid-time window.
3. Store assertions and policies as immutable integer-versioned rows. Approval references must resolve to immutable versions.
4. Store money as integer minor units with ISO-4217 currency, exponent handling, deterministic rounding, and the exact decimal strings sent to the provider.
5. Remove cascade deletion from evidence history. Use tombstones and a restore-aware deletion manifest.
6. Replace JSON arrays for conflict assertion ids and dependent actions with relation tables.
7. Separate authorization status from execution status; include blocked and may_have_sent states.
8. Enforce a unique nonce per approval, a unique linearization sequence per attempt, and one attempt per dispatch decision.
9. Name owner validation as an owner action; it does not mean the source or claim is objectively true.
10. State that a local digest is not an independently authenticated proof.
11. Configure SQLite WAL, synchronous FULL, foreign keys, and a busy timeout; qualify process-crash and power-loss scopes separately.
12. Link receipts and history events with a previous-hash chain.
13. Decide the at-rest protection, key ownership, backup, and restore threat model before importing real personal documents into durable storage.

## Owner-authorized P0 schema decisions — 2026-10-31

The owner authorized the 50-case P0 build, with the PayPal draft path first. These choices permit a synthetic-data migration for P0; they do not qualify process-crash behavior, power-loss behavior, or storage of real personal documents.

1. `sources` has `extraction_state`, `counterparty_hint`, and project/agreement IDs. The execution ledger checks the unresolved-source frontier at reservation, approval, and dispatch revalidation using the owner's fail-closed scope rule. The Workbench can explicitly mirror a session Evidence source into the ledger for synthetic rehearsal, preserving its source ID, bytes, owner-accepted non-retracted assertion versions, exact source spans, and append-only hash-linked receipts in one transaction. Active owner review holds block the copy. Pending/failed states are simulated because the session importer has no extraction queue. Draft preview lists matching blocker IDs and scope effects, and classification changes which operation scopes are blocked. This is component implementation evidence only: real-source synchronization, privacy/storage qualification, trusted gates, provider dispatch, and P0 acceptance remain open.
2. `assertions` has `agreement_id`, `supersedes_assertion_id`, and valid-time fields. The in-memory session store detects overlapping, different-value assertions in the same scope and predicate, and a draft preview blocks them until a specific prior assertion is explicitly superseded by the owner. Durable conflict/frontier evaluation and its P0 qualification remain open.
3. Assertion and policy rows are immutable and integer-versioned. Approvals reference exact policy versions; operations can link exact assertion versions.
4. Operations store integer minor units, currency, and exponent; the adapter serializes deterministic decimal strings from validated minor units.
5. There are no cascade deletes. The initial schema has append-only tombstone and manifest tables; their owner-facing write and restore behavior remains unimplemented.
6. Conflict-to-assertion and conflict-to-operation links use relation tables.
7. Authorization and execution states are separate constrained fields, including blocked, may-have-sent, unknown, verified, and mismatch states.
8. The schema uniquely hashes each approval nonce, uniquely sequences each attempt, and allows one attempt per dispatch decision.
9. `owner_validation='accepted_by_owner'` records only the owner's action, not objective truth.
10. SHA-256 values are local integrity aids, not independently authenticated proof.
11. The ledger configures WAL, `synchronous=FULL`, foreign keys, and a 5-second busy timeout on every pooled connection. Unit tests inspect four connections. Process-crash and power-loss durability are not qualified.
12. History events and operation receipts carry previous-hash links. Terminal verified, mismatch, and definitive-failure attempts now receive an append-only local receipt in the outcome transaction; UNKNOWN remains unreceipted. A read-only verifier recomputes the full history chain and retained receipt digests and links, rejects orphaned receipt events, and reports older terminal attempts without receipts as gaps without backfilling them. These hashes are local integrity aids, not independently authenticated proof.
13. The P0 execution ledger is restricted to synthetic evaluation data under the Windows owner profile; it relies on inherited user-profile ACLs and volume protection if enabled. BHG provides no encryption or key management. Backup/restore is unsupported. Real personal documents and recipient data remain barred until encryption, key ownership, backup, restore, redaction, and deletion behavior are implemented and qualified. The proposed architecture and ordered tasks are tracked in `.kiro/specs/protected-local-storage/`; the exploratory encrypted-container prototype in `docs/evidence/protected-storage/` does not close this gate or alter the production driver.
14. The user-capability gate is evaluated from an explicit, local, account-bound `invoice.draft.create` grant with append-only revocation. The receipt stores only Sandbox/client/account fingerprints and the identity-receipt link; it is not PayPal merchant permission, approver authority, exact-action approval, or provider-write enablement. At the time of this owner decision, only this gate had a runtime evaluator; the then-current remaining five gates and overall evaluator-complete flag stayed closed. The additive current receipt implementation and qualification boundary are recorded below.

The PayPal dispatch decision also requires all six independently recorded gates named in the candidate plan: `adapter_qualified`, `provider_permission`, `approver_authority`, `user_capability`, `exact_action_approved`, and `durable_reconciliation_ready`. SQLite rejects a permitted decision unless every gate has a passing state and evidence digest. A local evaluator can qualify `user_capability` only while its explicit grant is active; `trusted_evaluators_connected` remains false and provider writes remain disabled.

## Model-policy metadata records — 2026-11-12 (source implementation, unqualified)

The service owner-authentication database now has source definitions for append-only `model_oracle_adoption_events` and `model_qualification_events`. These records contain an exact corpus/oracle/policy binding, model name/digest, evaluation-report digest, a bounded aggregate score, and redacted owner-action proof metadata. They do not contain source bytes, quote text, model output, a source-use grant, or a saved proposal. The API writes only inside the service's exact owner-action commit callback, and model evaluation/proposal admission reads the service-owned record instead of trusting renderer-supplied receipts.

This is not an owner adoption, a model qualification, a new permission grant, or a storage qualification. The code adds tables to the existing pre-provisioned owner-authentication database rather than the PayPal execution schema. No decision record has been created, no inference or qualification run has been performed, and the behavior has not yet passed its guarded focused tests or packaged storage review. Continue to bar real/private source storage and imported-source inference until the protected storage boundary, independent oracle review/adoption, guarded model evaluation, exact owner qualification, and separate source/model/purpose grant all pass.

## Additive six-gate receipt contract — 2026-11-10 (unqualified)

Migration `0015_dispatch_gate_receipts.sql` adds immutable, hash-linked per-operation gate evaluation receipts, append-only revocations, and a six-receipt relation for each permitted dispatch decision. The receipt binds the exact operation ID, type, Sandbox environment, account fingerprint, payload digest, policy version, evaluator, evidence fingerprint, evaluation time, and mandatory expiry. The execution transaction re-reads the latest receipt for each gate, verifies its binding, expiry and revocation state, and commits the six receipt IDs/digests together with the permitted decision before any transport boundary. SQLite also rejects a direct permitted decision insert unless six current receipt links are present.

This is a fail-closed execution contract; its fixture and SQL-guard evidence is synthetic and does not qualify provider evidence, merchant authority, or permission to execute. Fresh exact owner approval and the active history-verified BHG-local grant each append their own operation-bound receipt during approval. Revoking the local grant revokes only receipts that reference that grant and account. This does not change global readiness or qualify provider permission. The other four gate receipts are not produced by the product, no normal dispatch route is added, and `ProviderWritesEnabled` remains false.

Migration `0001_initial.sql`, the process lock, per-connection SQLite settings, startup conversion of unresolved `may_have_sent` attempts to `unknown`, exact draft reservation/approval binding, the `BEGIN IMMEDIATE` entry transaction, fake-transport commit ordering, and exact readback comparison/state persistence now have synthetic tests. The migration is an implementation artifact, not proof that every guarantee passes. Dispatch stays disabled until trusted gate evaluators, restore detection/quarantine, provider search reconciliation, and broader crash/database-failure tests pass. No power-loss guarantee is claimed.
