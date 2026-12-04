# Decision ledger

## Decided in the supplied candidate plan

- Go core, one binary, SQLite, and a single owner first.
- Loopback HTTP API and separate React/TypeScript UI.
- Draft-only invoice operation for the first PayPal path; send and payment recording are separately gated.
- Six determinence measures reported separately; no aggregate permission score.
- Apache-2.0 for project code. It does not relicense assets, dependencies, or model weights.
- Local, zero-required-fee model route. Ollama is the installed runtime; Qwen3.5 9B Q4_K_M is the current evaluation candidate, not a qualified product recommendation.
- BHG's long-term direction is person.ai. This is a direction, not a delivered capability.

## Owner authorization — 2026-10-31

- Proceed with implementation across all 50 P0 manifest cases, prioritizing the PayPal sandbox draft path.
- Treat this as authorization to build and qualify the cases. It does not mark any case passed without retained evidence and an independent oracle.
- Keep P0 draft-only: invoice sending and payment recording remain separately gated and are not enabled by this authorization.
- The owner adopted requirement index v0.6 on 2026-11-01. The row-level crosswalk, independent oracles, and each case's evidence remain open; adoption does not promote proposed rows or mark cases passed.

## Owner direction — 2026-11-01

- R-028: Apache-2.0 is the chosen license for BHG project code. The R-027 file-level license/rights inventory still gates third-party code intake and external release; this choice does not relicense assets, dependencies, or model weights.
- R-029 platform scope: both portability from day one and Windows-first qualification. Build for portable targets from the start; make no macOS or Linux support claim until each target is qualified.
- R-029 model transport: support both stateless requests and explicitly scoped stateful sessions, with stateless as the default. A stateful session must be purpose-bound, consented, and isolated from other purposes. Detailed R-020 requirements remain proposed until separately reviewed.
- R-030: dual-track the BHG product and Kiroween preparation. PayPal's Sandbox invoice-draft path is the first BHG product vertical. Use the November 11 internal checkpoint for rule, provenance, and submission-readiness review; do not claim contest eligibility from the first Git commit alone.
- R-031: competitor-code intake is case by case. Review exact repositories, commits, paths, rights, notices, provenance, and contest eligibility; there is no blanket reuse permission.
- R-037: reject the proposed MCP exclusion. MCP is included in P0 and must use the same BHG consent, authority, and execution gates. Invoice send and payment recording remain outside P0.
- P0 semantics: meet the strongest applicable industry practice. Use primary authoritative sources, pinned versions and clauses, exact observable contracts, independent oracles, adversarial/failure tests, and narrowly stated evidence claims. See `docs/evidence/p0/2026-11-01-p0-semantics-quality-bar.md`.
- Product order: finish the PayPal draft/readback/reconciliation vertical first, then continue through all remaining P0 semantics and MCP, storage design/qualification, Continuity, agent runtime/connectors, Watch, and later surfaces in dependency order. PayPal draft creation is a provider write and stays disabled until all six gates pass, including durable operation-intent and reconciliation evidence. Its narrowly scoped operation ledger is separate from durable personal-data storage; the high-assurance storage gate must pass before Continuity persists personal data.
- PayPal breadth: build a broad, end-to-end PayPal product surface across the relevant current API families, not only invoice drafting. Draft/readback/reconciliation remains the first workflow; each later action gets its own scope, authority, preview, approval, execution, and reconciliation path. The portfolio inventory in `docs/BACKLOG.md` is a target to evaluate, not a claim that BHG is eligible for every endpoint or should enable every dashboard switch.
- Continue the existing private-repository boundary through the PayPal milestone. Public contest submission and publication remain gated on documented eligibility, rights, secrets, and release review.
- P0-PRIVACY-001: include isolation from an unrelated process running as the same Windows user. Loopback/Origin checks and current-user DPAPI are not enough. Keep the current unpackaged workbench synthetic/session-only with provider dispatch disabled until the package-identity, restricted-IPC, and OS-backed exact-action user-verification path is implemented and qualified. This settles the threat target, not the specific package manifest, broker privilege, recovery policy, requirement mapping, or acceptance result. See `.kiro/specs/p0-local-workbench/` and the dated decision note.
- These supplemental decisions do not change the adopted v0.6 file or adopt the P0 row mappings, oracle set, or test names.

## Owner direction — 2026-11-02

- Portable product architecture: BHG owns the portable evidence, memory, permissions, and activity history. Interfaces and AI hosts provide access to a shared BHG core; platform-specific identity, protected storage, and background execution stay behind host adapters. Every proposed operation identifies its execution host and required owner/device capabilities. A UI on one device does not imply remote approval or execution on another device.
- Provider adapters and external-write credentials stay in the execution plane. A platform host adapter provides only qualified host services such as identity, protected storage, and process execution; it cannot authorize a provider operation. Portable evidence or a capsule carries no executable permission by itself.
- Cross-device views must name the target execution host and the device that must be online or provide owner presence. Remote approval or execution remains unavailable until its pairing, identity, storage, sync, and recovery boundaries qualify independently.

## Protected storage and owner recovery — 2026-11-22

### Threat boundary and current state

BHG's protected assets are the service-owned personal-data vault, its encryption key and provider credentials, the owner-session and exact-action authority, retained source citations and deletion history, and any owner-managed recovery archive. The target adversary includes an unrelated process running as the same Windows user; loopback binding, an Origin check, or current-user DPAPI alone do not establish the required boundary. The Apps/UI are requesters; only the execution plane may hold provider-write credentials. Imported documents and fixtures remain untrusted data.

The present product does **not** qualify that boundary and must remain closed to real personal data:

- `internal/storage/privatepersonal/store.go:6-9,95-103,120-126` labels the package as a candidate, requires `SyntheticOnly`, and rejects a non-synthetic open. The caller supplies an already opened `*sql.DB`; package-level SQLCipher checks do not prove who owns the key or who can reach the service.
- `internal/storage/privatepersonal/credentials.go:82-102` reports `synthetic-only-unqualified`, `Locked=false`, and `RealDataImportAllowed=false`; a successful engine probe is not owner, isolation, backup, recovery, deletion, redaction, or installed-workflow qualification.
- `cmd/bhg/service_windows.go:96-101,152-170,216-239` accepts the portable-recovery owner as an optional capability from the product opener. A missing provider leaves recovery unavailable; protected real-data workflows fail closed when the store is unqualified.
- `cmd/bhg/runtime.go:72-75,343-345` passes that owner capability into the API only when a non-nil provider exists. The first-run adapter in `cmd/bhg/service_no_vault_windows.go:249-278` preserves the optional provider but does not create or qualify one.
- `internal/storage/privatepersonal/restore_preview.go:439-455` requires an owner workflow whose activation consumes single-use approval bound to the exact review digest and fails closed without qualified independent authorities. `internal/protectedstorage/archive/restore_preview.go:8-33` is read-only, reports deletion freshness as not checked, and always returns `ActivationAllowed=false`.

The primary unresolved scenarios are hypotheses to test on a qualified disposable Windows target, not confirmed vulnerabilities:

| Scenario | Required invariant | Present evidence and gap |
|---|---|---|
| An unrelated same-user process reaches the service or renderer bridge | Only the authenticated packaged owner can read or mutate protected data; each action is bound to that owner and exact current evidence | Same-user isolation, installed package identity, IPC ACLs, and OS-backed verification remain unqualified. No real-data access is enabled. |
| A password reset, lost authenticator, or device replacement makes the local key unavailable | Preserve the existing vault; never silently replace it with an empty store or downgrade to an unprotected store; recovery requires the owner's explicit portable key and exact preview | The candidate store has no positive owner/key qualification branch. The installed owner recovery journey has not passed. |
| A prior archive reintroduces data that was deleted later | Do not activate a restore unless an independent monotonic witness proves its deletion/freshness state and the owner approves that exact candidate | Current archive preview has no independent deletion checkpoint and cannot activate. The device and independent remote freshness authorities remain unimplemented or unqualified. |
| A stale or revoked owner session races inspection or initialization | Revalidate the active owner session through the final protected operation; fail closed on expiry or revocation | The no-vault code validates the session around its synthetic inspection/initialization path; this is not Windows identity or same-user isolation qualification (`cmd/bhg/service_no_vault_windows.go:100-218`). |

No claim is made about resistance to administrator/kernel control, physical extraction, or a compromised device; those cases have not been qualified. No timeout value, owner lock signal, or unlock ceremony is adopted here. The current candidate reports `Locked=false`, and the installed lock/unlock lifecycle remains an open design and acceptance item rather than an implied feature.

### Owner recovery decisions

- Portable archives use a fresh random 256-bit recovery key per archive. BHG never stores the key; the owner receives a one-time display and keeps it outside the archive. The synthetic implementation reflects this boundary in `internal/protectedstorage/recovery/envelope.go:24-31,51-56,73-110`.
- After restore, require a fresh export and a new key. Rotating the current key does not invalidate an old owner-held archive. An old archive may be rejected only after a newer independent freshness/deletion checkpoint exists and proves it stale.
- Keep local vault keys device-bound. Portable restore does not replace device-local key protection; it is a separate owner workflow and remains unavailable until identity, exact approval, independent freshness, quarantine, and crash-safe activation all qualify.
- Retain seven daily, four weekly, and three monthly verified local snapshots; stop pruning if any inventory entry is missing, unreadable, or invalid. Portable archives remain owner-managed and outside that local rotation.

These owner choices authorize implementation of the recovery flow, not real-data use, archive activation, a deletion guarantee, or a claim that keys can be revoked remotely. Until a service-owned opener supplies qualified key, identity, and freshness authorities and the installed acceptance path passes, BHG keeps real-data import, portable activation, and provider access disabled. The remaining lock lifecycle, device-loss UX, witness outage/disagreement policy, exact owner-signature authority, and installed replay/restart tests still require source work and Windows qualification.

## Defaults being applied

- Windows is the first qualification platform; portability is a day-one design/build requirement.
- modernc.org/sqlite is the candidate pure-Go SQLite driver, pending implementation review.
- Kiro is used for project specs, steering, and hooks; Antigravity may open the same root.
- One repository contains two distinct apps over a shared core.
- Paired-phone/LAN operation remains out of P0.
- MCP protocol/tools are in P0 per R-037; the MCP adapter receives no separate authority or execution credentials.
- The P0 execution gate uses the candidate plan's six separate checks: adapter qualification, connected-account provider permission, approver authority over the account, user capability enablement, exact action approval bound to current evidence, and durable execution/reconciliation readiness. A recorded pass requires gate-specific evidence; the six are not blended into a score.

## Open

- Review and adopt the versioned standards-backed P0 packet, including the 50 existing rows, the semantic revisions, MCP additions, independent oracles, and test mappings. Do not run the mapped suite until that packet is adopted.
- The current exact adoption candidate is `bhg.p0-owner-review.v2.6`, candidate digest `134012c07d0c6721cddb611d906c361b8072945d1f73acb5fb556bd0ab856f13`; packet: `docs/evidence/p0/2026-11-08-owner-review-packet-v2.6.md`. `ADOPT-P0-V2.6` remains open. Its supporting lost-response row is partial, the independent complete-row oracle is missing, `P0-PRIVACY-001` has no direct approved anchor, model-oracle adoption is separate, and all 50 frozen manifest rows remain `NOT_TESTED`. Do not register or run its mapped suite until Owner adopts this exact candidate and the remaining oracle/security decisions are addressed.
- Complete the November 11 Kiroween eligibility/provenance and release-readiness checkpoint. The official rules require a new project built during the submission window, a public GitHub repository, an open-source license, and the root `.kiro` directory. See the official [Kiroween 2026 rules](https://kiroween.devpost.com/rules) and the owner register.
- After the PayPal-first vertical, produce an evidence-backed storage-engine/recovery/backup/deletion recommendation and qualification plan before starting durable Continuity.
- Benchmark the selected local model on synthetic extraction cases and record license, accuracy, speed, RAM, and disk before qualifying it for BHG.
- Verify PayPal sandbox idempotency and search behavior.
- Record a candidate-specific R-031 code-intake disposition before any competitor source is copied.
- Confirm project owner/repository path and rights for supplied artwork.
