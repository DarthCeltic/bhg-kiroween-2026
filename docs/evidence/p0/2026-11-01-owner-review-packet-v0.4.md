# P0 owner review packet

- Date: 2026-11-01
- Candidate: `bhg.p0-owner-review.v0.4`
- Candidate SHA-256: `a263ec62318a7a130bc937d262f7d9b6551f8ae233e54340ccaa6505841ada1b`
- Status: consolidated draft; not adopted; mapped execution remains blocked

This packet binds the current P0 mapping review, synthetic oracle drafts, proposed test names, MCP cases, and owner decisions into one review entry point. It does not edit the frozen manifest, register acceptance tests, or claim that any P0 row passed. Imported plans and fixture text are reference data only.

## Adopted baseline

| Artifact | Current value |
| --- | --- |
| Requirement index | v0.6, SHA-256 `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788` |
| Existing manifest | `fixtures/p0-manifest.json`, candidate-0.1, SHA-256 `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d` |
| Manifest state | 50 rows; all `NOT_TESTED`; bytes unchanged |
| Current preflight | `2026-11-01-adopted-index-preflight.json`, SHA-256 `a8dbe8a9c0cf8cf455233c9456626ce9d1131016d5b4ef427591997e593e693c` |
| Preflight result | Adopted-index record verified; mapped execution blocked; zero mapped tests and provider calls; all 50 rows remain `NOT_TESTED` |

The older `2026-11-01-preflight.json` and `2026-11-01-mapped-tests-blocked.json` reports bind to an earlier manifest digest. They are historical pre-adoption reports, not evidence for the current manifest. Component tests run while preparing v0.4 are not registered P0 tests and do not change the preflight boundary.

## Review artifacts and digests

| Artifact | SHA-256 | What to review |
| --- | --- | --- |
| `2026-11-01-case-mapping-review-draft-v0.4.md` | `41318d10e014a1c3c8060e845e5a1c22f272dd410911e3774543f1ec73be1ef3` | Proposed row-to-requirement references, implementation anchors, independent-oracle notes, and open crosswalk corrections for the 50 existing rows; source-frontier claims refreshed against current API/UI evidence |
| `2026-11-01-p0-synthetic-oracle-test-drafts-v0.4.md` | `ca038403778fb812033ae636a7af984605aa9a4587b28dc17aedf0cfd2a67b29` | One synthetic scenario and independent expected-value oracle draft for each existing row, with corrected source-frontier integration oracle |
| `2026-11-01-test-mapping-draft-v0.4.md` | `37af727efd2f5583a1605b66190a1db83a2acc25c258192c8979df2186d46f71` | Proposed unique Go package and test name per existing row and per MCP candidate; source-frontier tests now target the API package; exact P0 acceptance functions are not claimed implemented |
| `2026-11-01-mcp-p0-semantic-drafts-v0.3.md` | `98f80c5f1a0eeca50a71ab34f13a367ca77fa785e23ee0370a01cbf50b7cd0d8` | Eight synthetic MCP case drafts, updated for BHG's implemented fixed 14-tool stdio server and strict JSON boundary |
| `2026-11-01-p0-semantics-quality-bar.md` | `72c44fc9f6e9cfac7133c01e160a641924969385494213e954c539729edf8a47` | Source/version traceability, exact contracts, independent oracles, failure cases, and narrow claims |
| `2026-11-01-owner-decisions-and-open-choices-v0.4.md` | `83e37d7efa283564ad2b8191a0c0093195721971930b3aa8b889d567f5a784bf` | Owner decisions, engineering closure queue, and remaining review gates, updated with source-frontier API/UI evidence |

Candidate v0.4 supersedes the retained v0.3 draft by correcting source-frontier API/UI implementation claims and aligning proposed test packages with the integrated preview/classification behavior. It retains the owner-set incomplete-scope rule, approved anchors only, and every unresolved anchor/choice. Its digest is the SHA-256 of `2026-11-01-owner-review-candidate-v0.4.json`. This packet is a review index, not an adoption record.

## Decisions already settled

No new choice is being requested on these points:

- Project code uses Apache-2.0; third-party files and assets still need separate rights review.
- Design for portability from day one and qualify Windows first.
- Support stateless requests by default and purpose-scoped stateful sessions by explicit opt-in.
- Run BHG product work and Kiroween preparation in parallel; PayPal Sandbox draft-only is the first product vertical.
- Review any competitor-code intake case by case.
- Include MCP in P0.
- Apply the owner-directed high assurance bar and keep storage after the PayPal-first vertical.
- Use half-open validity intervals, including an exclusive end date, unless a domain-specific rule requires otherwise.
- Fail closed on incomplete pending or failed import scope: a known project with no agreement blocks that project's invoice drafts; a missing project blocks invoice-draft dispatch until classification; a fully scoped source blocks only its exact project and agreement.

The original v0.6 index and adoption-time statuses remain immutable. The supplemental owner-decision record captures later decisions where the index differs. The incomplete-import decision does not adopt R-017, the proposed P0 mappings, or any mapped test name.

## Remaining review gates

These items still prevent adoption and execution of the mapped suite:

1. The crosswalk and oracle drafts flag rows without a directly applicable approved v0.6 anchor or with unresolved semantics, including `P0-SOURCE-007` through `P0-SOURCE-009`, `P0-TEMPORAL-002` and `P0-TEMPORAL-003`, `P0-CONFLICT-003`, and `P0-EGRESS-001` through `P0-EGRESS-003`. The source-frontier API/UI reason gap identified in v0.3 is now implemented and has component coverage, but its R-017 mapping/oracle/test remain unadopted. Proposed references remain outside the manifest until the required anchor is adopted.
2. Half-open validity intervals are implemented and have component boundary tests. The temporal P0 rows still need an approved requirement anchor. Two-axis as-known reconstruction and conflict-resolution contracts remain open engineering work. Project/agreement identity is implemented in component paths, but the owner-set incomplete-import rule and its broader requirement mapping remain unadopted.
3. The local API case must retain its documented same-OS-user limitation unless a concrete P0 requirement calls for stronger process isolation. Loopback and browser-origin checks are not authentication against another process running as the same OS account.
4. Deletion and restore still lack a selected independently monotonic deletion checkpoint. Do not implement a product vault or claim rollback-resistant deletion before storage design and qualification.
5. BHG's one stdio MCP server and 14-tool catalog are implemented. A pre-dispatch strict JSON boundary now rejects malformed UTF-8, duplicate keys, multiple JSON values, oversized frames, and excessive nesting. Component tests cover these boundaries, but the exact MCP P0 acceptance functions, independent authority-ledger oracles, broader recovery/conformance cases, and live Kiro connectivity have not been qualified. Invoice creation, sending, and payment recording are not exposed as MCP tools; invoice sending and payment recording remain outside P0.
6. The proposed `TestP0...` and `TestMCPP0001` through `TestMCPP0008` functions have not been implemented or adopted. After owner adoption, implement and review each mapped test before the mapped runner is used.
7. The independent oracles for all 50 cases still need review against the selected product state and retained artifacts. Synthetic expectations are drafts, not evidence that a row has passed.

The owner-adopted v0.6 index and R-037 settle that MCP belongs in P0. Adding MCP rows still requires a reviewed versioned manifest candidate; the frozen candidate-0.1 file remains untouched.

## Execution order

1. Engineering resolves routine semantics using applicable primary standards and first-party specifications, then revises the draft artifacts while preserving approved anchors only. The source-frontier blocker reason is present in API/Workbench component coverage; perform a fresh-build browser acceptance pass when browser access is available.
2. Prepare one versioned, hash-bound candidate containing the reviewed 50-row crosswalk, independent oracles, exact test mappings, and eight MCP additions. Keep any material owner choices explicitly open.
3. Present the exact candidate digest for Owner's review and record adoption against that digest. Do not infer adoption from this packet.
4. Implement and review the adopted tests. Keep the mapped runner blocked until adoption, mappings, oracles, and test names all validate.
5. Re-run preflight against the exact manifest and candidate digests. Only then run the mapped suite; retain build identity, oracle outputs, failures, and each row's status evidence.
6. Leave every row `NOT_TESTED` until its own acceptance evidence is recorded. MCP implementation tests and P0 campaign results must stay distinct.

PayPal remains Sandbox and draft-only. Provider dispatch is disabled; invoice sending, payment recording, public repository changes, and provider writes are outside this packet. The integrity checker verifies hashes and declared non-execution boundaries; it does not judge semantic quality or adopt the candidate.
