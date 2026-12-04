# Model-oracle adoption writer: design and gate

> **Status update (2026-11-12):** This is a historical design review. Owner has approved the exact 52-case corpus/oracle packet, and the current `bb919420` candidate includes protected adoption challenge and durable writer/readback routes. Do not re-request the same owner decision or follow the earlier “no writer” implementation recommendation on this candidate. The installed protected-storage and owner-authenticated receipt still need qualification/readback; no inference or model qualification is implied.

**Reviewed tree:** `365eed40384add1f67ad4313b75ba76d1bf8f488`
**Review type:** static source and specification review only. No adoption record, inference, test, build, OAuth, mailbox access, or private data was used.

## Current implementation

- `internal/experience/api/model_evaluation_admission.go` defines a reader/verifier interface for a service-owned adoption receipt. It has no write operation.
- `internal/experience/api/handler.go` returns `503` when that verifier is absent. Evaluation start requires the fixed current corpus version and digest, oracle digest, all 52 reviewed cases, a valid receipt, and a successful service verifier call before starting the runner. The handler constructor does not install a production verifier.
- `internal/experience/api/api_routes.go` exposes only the owner-gated adoption status read and evaluation start/list routes. The request's `owner_verified` field cannot establish adoption because evaluation start verifies against the service-owned reader.
- `.kiro/specs/p0-model-and-device-permissions/tasks.md` leaves Owner's independent review and adopt-or-revise decision open; it says the review packet itself is not an adoption record.
- `internal/authority/ownerauth/manager.go` stores owner credentials and two append-only fixed synthetic records in its own SQLite database. Those singleton tables cannot represent a versioned oracle decision or its revocation history. Reusing either would conflate unrelated records.

The evaluator remains blocked: the production verifier is absent, the oracle decision is pending, and the local-model spec's exploratory reports do not qualify a model.

## Proposed write contract after the gates close

1. Owner reviews the exact packet and explicitly chooses adopt, revise, or defer. An adoption action is valid only for the currently published corpus version/SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6`, oracle SHA-256 `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624`, and all 52 cases. A revised corpus or oracle requires a fresh review and different digest binding.
2. A service-owned options endpoint derives those values from `modelqual.CurrentEvaluationPolicy`; it accepts only an explicit confirmation that the exact packet was reviewed. It builds an `authority.OwnerAction` whose payload/evidence digests bind the decision, corpus version and digest, oracle digest, reviewed-case count, and policy version. The broker must display that exact payload before WebAuthn user verification.
3. A completion endpoint accepts only the service-issued ceremony ID and authenticator assertion. It recomputes the same action from the current policy, rejects policy drift, and uses `CompleteOwnerActionWithCommit` so the service persists the exact action and redacted verification evidence. Renderer-supplied `OwnerVerified`, digests, receipt IDs, or decision state never authorize a write.
4. The qualified protected store appends an `adopted` event containing the exact packet binding, action/challenge/credential fingerprints, verification and recording times, a unique receipt ID, the prior receipt digest, and a canonical receipt digest. A separate exact owner action appends a `revoked` event pointing to the currently active receipt. Events are never updated or deleted. The active decision is the latest event only when the full chain verifies and it matches the current fixed policy.
5. Before returning success, the service reads the event back and verifies its sequence, chain, exact policy binding, action proof reference, and active state. Missing, duplicate, partial, stale, mismatched, or unreadable state leaves evaluation disabled. Evaluation start repeats that service-side check immediately before the runner starts. No in-memory fallback is permitted.

This record is only an owner decision about the fixed synthetic evaluation corpus. It remains separate from the per-source model grant, source import, Gmail consent, `RealDataImportAllowed`, and every provider capability.

## Storage/schema gate

Do not implement the persistent writer or wire a fake/in-memory verifier on this tree. `.kiro/steering/architecture.md` requires applicable schema and data-protection gates to close before adding a numbered migration. `.kiro/specs/protected-local-storage/requirements.md` still describes a proposed, unqualified storage architecture; `docs/SCHEMA-GATES.md` does not authorize a new model-adoption table. The existing owner-auth SQLite tables are neither the specified protected product store nor a schema for append-only adoption/revocation events.

Before implementation, Owner and the storage owner must authorize the schema and select the qualified service-owned protected store. The follow-on patch should then add an additive event schema and recorder/readback in that store, wire it in `cmd/bhg/runtime.go`, add the exact WebAuthn options/complete/revoke routes in `internal/experience/api`, and expose the reviewed packet in the Workbench. Focused synthetic coverage should exercise denial, packet drift, duplicate/revoked decisions, failed commit/readback, and reopen verification. Until then, status/start must continue to fail closed, no adoption record is created, and no evaluation begins.
