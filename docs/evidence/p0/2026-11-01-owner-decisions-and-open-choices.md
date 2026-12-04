# Owner decisions and open choices

Date: 2026-11-01
Status: supplemental owner decisions and engineering review queue
Scope: This document records owner choices made after adoption of requirement index v0.6. It does not alter the adopted index bytes, adopt all proposed requirements wholesale, map manifest rows, or qualify implementation.

## Decisions received and recorded

| ID | Owner choice | Effect and remaining gate |
| --- | --- | --- |
| R-028 | Apache-2.0 is the project-code license. Owner confirmed this in the project conversation on 2026-11-01; docs/DECISIONS.md already records the same choice. | The license choice is settled. R-027's file-level inventory and rights/notice review still gate any third-party code intake and external release. Apache-2.0 covers BHG project code only; it does not relicense artwork, dependencies, or model weights. |
| R-029a | Both: design and build for portability from day one, while qualifying Windows first. | Windows remains the first qualification target. The architecture and build pipeline must keep the other intended platforms viable from the start. Do not claim macOS or Linux support until each OS, release, packaging method, storage/key path, and acceptance suite has been qualified. |
| R-029b | Both transport modes: stateless requests and scoped stateful sessions. | Stateless is the default. Stateful sessions are an explicit opt-in mode, bound to one purpose, model/service identity, source scope, and consent; they must not carry context across purposes. This resolves the R-029 option, but does not adopt every proposed detail in R-020 or establish a qualified remote model route. |
| R-030 | Dual track: continue the BHG product and Kiroween preparation in parallel; the first BHG product vertical is PayPal's Sandbox invoice-draft workflow. | Use the adopted November 11 internal checkpoint for a rules, provenance, and submission-readiness review. Kiroween's official page says projects must be new and built during October 30–December 4, 2026, and requires a public GitHub repository with an open-source license and root `.kiro` directory. BHG's first tracked commit is October 31, while its planning predates the window; the commit alone does not settle eligibility. Keep the repository private under the existing owner direction until the PayPal milestone and do not submit or publish without the applicable release gates. If eligibility is not supportable at the checkpoint, stop contest-specific expansion and keep the product track moving. |
| R-031 | Competitor-code intake is case by case. | Evaluate each proposed repository, commit, file, and copied change separately. Record provenance, exact license and notices, rights to modify/distribute, compatibility, and contest prior-work eligibility. Pattern study is not code clearance; unclear rights mean no intake for that candidate. This policy does not change Apache-2.0 for BHG code or R-027's dependency/asset inventory. |
| R-037 | Reject the proposed MCP exclusion: MCP belongs in P0. | Eight initial synthetic MCP case drafts are prepared at `docs/evidence/p0/2026-11-01-mcp-p0-semantic-drafts.md`. Reconcile them into a versioned P0 candidate and expand coverage for the selected transport. MCP must use the same BHG consent, authority, and execution gates; this does not bring invoice sending or payment recording into P0. The frozen 50-row manifest remains unchanged until a new packet is reviewed and adopted. |
| P0 semantics | Meet the strongest applicable industry practice for each P0 behavior. | Use the quality bar in `docs/evidence/p0/2026-11-01-p0-semantics-quality-bar.md`: primary sources, pinned versions/clauses, exact observable contracts, independent oracles, adversarial/failure tests, and scoped claims. Resolve routine technical semantics using engineering judgment; surface material product or risk tradeoffs with a recommendation. |
| Product/storage sequencing | PayPal draft-only is the first BHG product vertical; storage follows in roadmap order and must meet the same high assurance bar. | Build the PayPal UI and synthetic contract path first. Treat draft creation as a provider write and keep it disabled until all six gates pass, including durable operation-intent and reconciliation evidence. The narrowly scoped operation ledger is separate from the later Continuity vault. Then proceed through the remaining P0 semantics and MCP cases, followed by the storage-engine recommendation and qualification gate before durable Continuity. |

These choices supplement the 2026-11-01 adoption record. The preserved v0.6 index remains byte-for-byte unchanged. Its proposed requirements retain their printed statuses unless separately adopted.

## Remaining owner review gates

| Gate | What remains | Next step |
| --- | --- | --- |
| P0 adoption | Row mappings, standard-backed semantic contracts, independent oracles, test mappings, and the MCP additions are still drafts. | Prepare one versioned packet with source/version traceability and a digest, then bring that concrete packet for owner adoption. Do not mutate the frozen manifest or run the mapped suite first. |
| Kiroween eligibility | Official submission rules and BHG provenance/publication requirements must be evidenced. | Complete the November 11 checkpoint review. The public submission package requires a public GitHub repository; the current private-repo boundary remains in force until its stated condition and separate release gates are met. |
| Per-candidate intake | R-031 permits case-by-case decisions, not blanket competitor-code reuse. | Create a file-level intake record for each candidate before copying any source. |
| Local threat boundary (conditional owner decision) | The local API spec covers browser-origin/session protection, not isolation from another process running as the same OS user. | Keep that limit explicit and test the stated boundary. Surface a concrete owner choice only if P0 needs same-user process isolation beyond the current contract. |
| Durable storage | Engine, recovery, backup, and rollback-resistant deletion design remain to be engineered after the PayPal-first product slice. | Produce one evidence-backed recommendation and a qualification plan; keep personal-data persistence session-only until the full gate passes. |

R-028, R-029, R-030, R-031's intake policy, and R-037 are settled owner choices. The adopted v0.6 index will still show earlier statuses for R-028/R-029/R-037 because that document is immutable; this supplemental record captures the later decisions. R-031 still requires a separate disposition for each candidate file.

## P0 semantic closure queue

Owner has set the quality bar: resolve routine semantics against applicable authoritative standards and first-party specifications, document exact versions and clauses, and use engineering judgment. The cases below are engineering closure work, not a request for Owner to choose every technical detail. A draft is not an adopted requirement mapping. Do not copy a proposed reference into `fixtures/p0-manifest.json` or run the mapped suite until the applicable requirement, row mapping, oracle, and test mapping are adopted.

| Cases | Semantic gap | Standards-based engineering action |
| --- | --- | --- |
| SOURCE-002, RECOVERY-002 | Durability classes are not yet separated. | Specify close/reopen, process-crash, and power-loss behaviors separately; claim only what the selected engine and fault tests establish. |
| SOURCE-007 through SOURCE-009 | Pending-import frontier identity is underspecified. | Define deterministic source identity keys and show when a matching pending/failed import blocks while an unrelated one does not. |
| SOURCE-009, CONFLICT-002 | Agreement identity and project identity are conflated. | Model project identity as a separate typed field; specify missing/ambiguous identity behavior and keep fixture names synthetic. |
| SOURCE-010, TEMPORAL-002 through TEMPORAL-005, CONFLICT-003 | Valid-time, recorded-time, correction, and interval reconstruction need exact semantics. | Use half-open intervals unless a domain rule requires otherwise; define correction/retraction and prior-knowledge queries with boundary tests. |
| CONFLICT-001 through CONFLICT-005 | Conflict authority lookup and resolution need deterministic behavior. | Use structured authority lookup, explicit tie/unknown results, and immutable owner-resolution events; never rank a conflict into an automatic winner. |
| APPROVAL-002, APPROVAL-003, APPROVAL-006, RECOVERY-006 | Reserved IDs, replay, single-consumer, and dispatcher fencing need stronger tests. | Specify exact envelope binding and one-use consumption; test replay, cross-tab races, expiry, crash boundaries, and fence ownership. Invoice send remains outside P0. |
| RECOVERY-002 through RECOVERY-007, PRIVACY-002 | Crash recovery, restore quarantine, and deletion manifests need state-transition contracts. | Define quarantine and activation states, validate deletion checkpoints before restore, and retain fault-injection evidence. Restore never reopens provider dispatch. |
| EGRESS-001 through EGRESS-003 | Transport modes and disclosure limits need precise contracts. | Preserve stateless default and purpose-scoped stateful opt-in from R-029; specify destination, payload preview, consent, and fail-closed behavior separately for each qualified route. |
| PRIVACY-001 | Local same-user process boundary is not stated. | State that loopback/origin controls do not isolate another process running as the same OS user; add explicit browser-origin/session and hostile-input tests, with no stronger isolation claim. |
| OFFLINE-001 | Portability and OS qualification need measurable gates. | Keep portable build design from day one; require per-OS build, storage/key, packaging, and acceptance evidence before support claims. |
| OFFLINE-002 | Model benchmark protocol and thresholds are not adopted. | Pin corpus, independent oracle, denominators, resource method, and thresholds before controlled repetitions; report all six determinence measures separately. |
| RECOVERY-004, RECOVERY-005 | Readback authority and operation/observation states need exact rules. | Define who may read back after expiry/revocation and which provider observation can resolve `UNKNOWN`; test ambiguous and stale results. |
| Existing 50 cases plus MCP cases | The current row crosswalk, oracles, and tests remain unadopted; MCP is now in scope by owner decision. | Produce a new versioned candidate containing the existing reviewed rows plus explicit MCP rows. Keep the current manifest and statuses untouched until its mappings/oracles/tests are adopted. |

## Storage engineering gate after the PayPal-first vertical

Owner directed a top-industry quality bar and placed PayPal first in the product sequence. After the PayPal draft/readback/reconciliation path, produce one recommended Windows-first, portable-from-day-one design from the existing options paper. No durable Continuity implementation or personal-data persistence starts until this design and its evidence gate are complete.

1. Evaluate the Windows-supported SQLCipher/CGo path against the authenticated snapshot fallback for confidentiality, integrity, recovery portability, build reproducibility, backup/restore, and operating cost. Recommend one path with explicit tradeoffs.
2. Complete the portable recovery-key design, backup/restore/quarantine state machine, and an independent monotonic deletion checkpoint. If freshness cannot be proven, restore stays quarantined and forget stays incomplete.
3. Set a privacy-preserving default backup policy and retention from the threat model; make missing/unavailable backups visible and prohibit a complete-deletion claim while a scoped copy is unchecked.
4. Pin supported Windows releases/architectures first and keep the code portable from day one. Qualify other operating systems separately before support claims.
5. Map the selected design to applicable OWASP ASVS 5.0.0, OWASP cryptographic-storage/key-management guidance, NIST SSDF 1.1, and NIST SP 800-88 Rev. 2 where media sanitization applies. Record applicability; do not claim blanket compliance.

## Adoption and evidence boundary

- The exact adopted requirement index digest remains 9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788.
- The P0 manifest remains candidate-0.1, contains 50 cases, and retains NOT_TESTED on every row. Its current SHA-256 is adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d.
- This record changes neither manifest nor test status.
- All synthetic test drafts and owner questions are planning material. They are not test executions, product acceptance, legal clearance, contest eligibility, model qualification, storage qualification, or permission to enable PayPal writes.
