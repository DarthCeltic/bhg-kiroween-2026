# B model-grant and oracle-adoption seam review

**Code target:** `49b6f19efff02f8885a9fd462b266828cb4f579b`
**Review:** static source/spec inspection only. No inference, network, OAuth, mailbox, credentials, tests, or build. No code change is proposed on this base.

## Finding: proposal grant writer already exists

The exact one-use grant required for a cited source proposal is implemented separately from model-evaluation oracle adoption:

- `POST /api/v1/permissions/model-grants` is owner-verified (`internal/experience/api/api_routes.go`). `Handler.grantModel` resolves the current source and digest, scans for the selected installed model name/digest, fixes the purpose to `propose_source_grounded_terms` and destination to the configured local Ollama loopback, then creates the grant (`internal/experience/api/handler.go`).
- `authority.LocalModelGrantStore` binds source ID/SHA-256, model name/SHA-256, purpose, and destination; grants expire after five minutes and can be consumed once or revoked (`internal/authority/local_model_grants.go`). `cmd/bhg/runtime.go` creates this as an in-process session store, consistent with `.kiro/specs/p0-model-and-device-permissions/requirements.md`, which explicitly makes proposal grants and results process-session only.
- `Handler.proposeTerms` checks the exact active binding, consumes before `Propose`, re-reads source bytes/model/destination/grant after inference, and returns only `untrusted_proposal` results. The `Workbench` requires explicit exact-source consent; its separate review/edit/accept action is needed to record an assertion.
- The fixed `rate-and-scope` sample uses the normal source-import path and creates no grant. Its fresh source ID must be taken from the import receipt; source SHA-256 is `73dbff131a1dc339af21fa63ddc0d8443d6e96448b8aff871ab4b28a3330852d`. This proposal flow does not require or read the 52-case model-quality oracle.

**Result:** no extra durable adoption writer should be added to make a cited source proposal work. That would change the session-only permission contract and conflate source consent with corpus adoption.

## Separate gap: evaluation-oracle adoption has a verifier seam, no production writer

`internal/experience/api/model_evaluation_admission.go` defines only a protected service-owned reader/verifier. `handler.go` fails status/start closed when the verifier is nil and requires the exact corpus digest, oracle digest, all 52 reviewed cases, and a valid owner-verified receipt before starting evaluation. Static search of `cmd/` and `internal/` found no production verifier/writer implementation or adoption route wiring in this candidate. The tests' fake verifier seam is not a production adoption record.

### Safe delta after owner/storage prerequisites

1. Owner independently adopts, revises, or rejects the exact oracle packet. Adoption must identify corpus SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6`, oracle SHA-256 `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624`, and all 52 reviewed cases. A revised packet needs a new digest and review.
2. After protected service storage and owner identity are qualified, add a service-owned adoption recorder/readback behind the existing interface in `model_evaluation_admission.go`, wire it in `cmd/bhg/runtime.go`, and expose a dedicated owner-verified adoption action in `api_routes.go`/`handler.go` and the Workbench. The write must derive the current packet digests server-side and record only the reviewed choice and receipt; renderer-provided `OwnerVerified` fields must never establish adoption.
3. Read the stored receipt back before returning success. Missing, ambiguous, stale, partial, or digest-mismatched readback must leave evaluation unavailable. Keep oracle adoption independent from the per-source grant and do not add a local in-memory fallback.
4. Before enabling evaluation, add focused synthetic tests for owner denial, missing/wrong/partial/stale receipt, failed write/readback, and exact successful readback. Run them only through the named shared capacity guard at the required C: floor.

**Current blockers:** Owner's oracle decision is pending; the service has no production adoption writer; protected storage/owner qualification remains incomplete and `RealDataImportAllowed=false`. Do not create a synthetic adoption receipt or start evaluation to work around these blockers. The separate one-source consent card remains at [the model/Gmail decision card](2026-11-10-builder-b-owner-model-and-gmail-decision-card.md).
