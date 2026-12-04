# Build tasks

This is a working sequence, not a completion claim.

## Foundation complete in the local workspace

- Local Git main branch is connected to the private GitHub remote for the PayPal build.
- Go 1.26+ module and loopback health process.
- Two Vite/React workspace apps with separate folders, ports, and build outputs.
- Kiro steering, spec artifacts, and one formatting hook.
- Synthetic golden-scenario documents.
- 50-row P0 candidate manifest with all rows NOT_TESTED.
- Shared seasonal BHG presentation and reproducible edition preview URLs.

## First product slice now implemented locally

- Session-only exact UTF-8 `.txt`/`.md` import, source digest, and byte-validated passage selection.
- Owner-triggered source-pair review for two imported session snapshots: digest changed/unchanged status plus bounded exact-quote presence review for assertions citing the selected baseline. It does not determine semantic support or verify lineage.
- After a changed pair, an explicit owner-confirmed hold can exclude one exact accepted assertion version from invoice previews; a separate confirmation releases it. The hold and its events are session-only, source-digest-bound, and do not assess semantic support, lineage-wide impact, or approvals.
- Owner-declared predecessor links between imported snapshots, with cycle rejection, explicit confirmation, and visible declare/replace/retract history. These are unverified, process-memory-only owner statements; they do not establish provenance or chronology.
- Owner-requested, bounded preview of direct assertion references across the current owner-declared source path. It returns source-ID paths without source text, leaves lineage unverified, and does not assess semantic support or create holds.
- Explicit owner-accepted assertion with valid-time window, agreement scope, and local hash-linked lineage.
- Synthetic typed-event intake, idempotent deduplication, subscribed-agent matching, and a scoped in-memory session initialized from sleep into the runtime queue.
- Read-only event-kind recipient preview before local routing; show all profile match states, require a preview for the selected kind, and recheck at route time.
- Owner cancellation of a still-queued pre-runtime wake, retaining a visible cancellation receipt and returning the profile to its remaining queued wake or sleep. Exact event replay does not requeue a cancelled request. This does not interrupt a running agent; runtime controls and durable queue state remain future work.
- Read-only execution readiness displays the latest locally saved Sandbox app-scope receipt under the provider-permission blocker, including its booleans, check time, and digest. The GET reads the local ledger only; app scopes do not qualify connected merchant authority, and all six gates remain closed.
- Owner-managed subscriptions for six supported event kinds on each registered profile. Changes apply to future events only; existing queued wakes are preserved, and preferences reset when the core exits.
- Optional changed-snapshot follow-up: prepare a metadata-only `source.snapshot_comparison.changed` event, preview current subscriptions, and explicitly route to opted-in local wake queues. The server derives the event from the changed stored pair; generic client-supplied snapshot events and unchanged pairs are rejected. This does not prove lineage, assess impact, carry source text, or run an agent.
- Commitments workbench and local API boundary.
- Session-only PayPal Sandbox invoice preview with decimal-to-minor-unit parsing, exact canonical request JSON/digest, and current source-span/date checks. Each invoice line links current assertion versions and records the owner's passage-review choice; a literal amount/currency marker check is shown for each linked quote. It cannot establish semantic support, units, authorization, identity, or durable approval, and cannot reserve, approve, or contact PayPal.
- Synthetic-only execution-source rehearsal: explicitly copy a session Evidence source into the persistent execution ledger with the same source ID after an owner synthetic-data confirmation; preview displays exact matching blocker IDs, effective scope, reason, and next action. Classification updates which operation scopes match. Pending/failed/extracted states are simulated, not reported extractor results. Real-source synchronization/classification stays disabled pending storage/privacy qualification.
- A bounded, redacted read-only execution activity endpoint and collapsed PayPal workspace panel show up to 50 newest operation summaries, approval and attempt state, reconciliation observations, and local receipt metadata when present. UNKNOWN and may-have-sent states are marked reconciliation-only; the view exposes no customer payload or provider invoice ID and has no approval, retry, or dispatch controls.
- Focused unit tests cover source validation, span boundaries, assertion scope/history, wake matching/deduplication, and API request guards.
- Continuity now has a compact session-only notes/plans surface backed by a shared-core in-memory store. Creates, appended wording versions, individual removal, and clear-all use the local API; refreshes and other tabs see the same running-core session. Each version can carry an owner-entered topic and inclusive date bounds. A bounded owner-review prompt matches exact normalized topics and overlapping current-version dates without claiming semantic contradiction. Owners can select current wording, review common-pattern masking (including topic text), and request a local JSON packet download; nothing is sent to a service. A core restart clears the store; there is no automatic durable save or secure-erase guarantee.

The evidence and wake slice remains session-only. A separate synthetic-only SQLite execution ledger now supports draft reservation, exact approval binding, atomic entry, restart quarantine, provider search, and readback reconciliation under synthetic tests. The operation activity API and UI are read-only; no UI/API route can reserve, approve, or dispatch a provider operation, and trusted evaluators for the six gates are not wired. The earlier November 1 OAuth-only check was not retained because the receipt flow did not yet exist; a later user-authorized check through the updated workbench recorded invoice-read and draft-create app scopes in the isolated local ledger. App-scope receipts do not identify the connected merchant or pass the provider-permission gate. No invoice endpoint has been called. There is no qualified agent runtime or live email connector. Local-model proposals require explicit source-specific consent, remain untrusted, and have not been live-qualified for extraction quality. A wake queue entry means the scoped session envelope is initialized and waiting for a qualified runtime; it does not mean an agent ran.

## Full product target

Owner direction is to complete the full BHG capability set in the consolidated candidate plan and its deferred backlog. The backlog is sequenced work, not a list of abandoned features. Design each user-facing capability alongside its service and acceptance evidence. Keep invoice draft creation as the P0 PayPal operation; invoice sending and payment recording require separate operation specs, approval envelopes, capabilities, and qualification after P0.

The Watch roadmap includes the full StaleCatch-inspired source-change loop, expanded for BHG: register and version approved sources; preserve source-to-claim/plan/agent/operation lineage; classify changes and unassessable checks; preview impact; hold affected items and invalidate stale approvals; selectively re-evaluate descendants; trace who received what; and prepare correction drafts that require separate approval. BHG now has a compact manual-review Watch workspace for session-only snapshot inventory, digest comparison, aggregate quote statuses, and changed-pair event preparation; it does not add fetching or persistence. BHG also has manual session-only snapshot comparison, explicitly owner-declared unverified predecessor links, a bounded read-only preview of direct assertion references, and a per-assertion manual review hold tied to a changed pair. These slices do not qualify a source registry, verified provenance, semantic support, graph-wide impact, automatic holds, or approval invalidation. The rest of Watch remains future work until implemented and qualified. See `docs/BACKLOG.md` for the milestone sequence and verification plan.

## Next implementation steps

1. Connect trusted runtime checks for all six plan-defined gates, including current provider permission, approver authority, user capability, adapter qualification, and durable reconciliation evidence.
2. Add a trusted owner-authorized quarantine release flow only after restore qualification defines what can be safely released; full restore remains unsupported until then.
3. Create and verify append-only execution receipts; exercise storage faults, restart windows, and cross-process races under explicit failure tests.
4. Establish a trusted connected-account identity and permission binding; do not treat the retained app-scope receipt as account authorization. After all entry gates are qualified, run the authorized idempotency, duplicate-number, exact-search, draft-create, and readback probes.
5. Extend the preview into durable reservation, exact approval, UNKNOWN, reconciliation, receipt, contradiction, and capability screens through the local API; keep provider credentials and HTTP calls in `internal/execution`.
6. Move evidence, assertions, conflicts, corrections, and tombstones to durable storage after the at-rest protection, key ownership, backup, restore, deletion, and redaction design is qualified.
7. Select and qualify a local agent runtime. Then add runtime-scoped pause/resume/cancel/retry and resumable sessions. Add live email/event connectors separately with scoped consent, cursor replay, deduplication, provenance, and revocation.
8. Benchmark and pin the selected local model on synthetic extraction and adversarial cases; retain license, accuracy, speed, RAM, and disk evidence.
9. Complete the P0 manifest with reviewed row mappings, independent oracles, test mappings, and build hashes. The owner adopted requirement-index v0.6 on 2026-11-01; keep every row `NOT_TESTED` until its own evidence exists.
10. Continue through the full-product roadmap in `docs/BACKLOG.md`, including StaleCatch-inspired source-change look-back in Watch, Continuity/Twin workflows, broader agent and Dream capabilities, multi-device and family use, later PayPal operations, and expanded evaluation.

## Open work

- Contest category and project eligibility review, including pre-existing BHG planning material and supplied artwork.
- Benchmark and pin the local model/runtime after a synthetic extraction evaluation. Qwen3.5 9B prompt-v2 scored 38/58 with 31/55 expected facts and nine unexpected candidates. One Qwen3 14B prompt-v2 run scored 44/58 with 37/55 expected facts and eight unexpected candidates; it used nearly all RTX 3060 VRAM and failed the fixed accuracy policy. Both reports are exploratory; no model is selected or qualified.
- Close PayPal sandbox behavior and access questions.
- Establish P0 test commands and independent oracles before any campaign run.
- Keep the repository private during PayPal development; an owner-reviewed public release is required before PayPal or Kiro submission.
- Confirm or replace the supplied artwork before any public repository or contest submission.
- Produce browser-verified, saved screenshots for the seasonal editions and each major workbench milestone. The Watch workflow was visually reviewed in Kiro's embedded browser, but no standalone screenshot was saved; the native file-picker upload path also remains unverified.
