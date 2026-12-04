# P0 owner review packet

- Date: 2026-11-01
- Candidate: `bhg.p0-owner-review.v0.5`
- Candidate SHA-256: `8de80c10f2c10476c41fc8a03130eede60bcb10ba595d86492a2f98bebc10bdb`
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

The older `2026-11-01-preflight.json` and `2026-11-01-mapped-tests-blocked.json` reports bind to an earlier manifest digest. They are historical pre-adoption reports, not evidence for the current manifest. Component tests run while preparing v0.5 are not registered P0 tests and do not change the preflight boundary.

## Review artifacts and digests

| Artifact | SHA-256 | What to review |
| --- | --- | --- |
| `2026-11-01-case-mapping-review-draft-v0.5.md` | `f19c777b9f33b43af269da8680b1adb5b887e1f5c5d2c23a19963e17381913ac` | updated crosswalk; same-user threat target is owner-set and qualification remains open |
| `2026-11-01-p0-synthetic-oracle-test-drafts-v0.5.md` | `e8ce24aeb6b454f5d7fb35c7508be424f6583f973f9fe6dc668f946dcf3fe998` | 50 synthetic scenario and independent oracle drafts; privacy row covers same-user package and broker-process isolation |
| `2026-11-01-test-mapping-draft-v0.5.md` | `838008a11747bc55885e99de17e49a9e8d2c0935c34331cf38463ead0b8c256b` | proposed unique test map; privacy row targets future Windows isolation acceptance harness |
| `2026-11-01-mcp-p0-semantic-drafts-v0.3.md` | `98f80c5f1a0eeca50a71ab34f13a367ca77fa785e23ee0370a01cbf50b7cd0d8` | eight BHG MCP synthetic semantic case drafts |
| `2026-11-01-p0-semantics-quality-bar.md` | `72c44fc9f6e9cfac7133c01e160a641924969385494213e954c539729edf8a47` | owner-directed source and evidence quality bar |
| `2026-11-01-owner-decisions-and-open-choices-v0.5.md` | `92b37848fc5c41ed0593b5d44be20603c0db7f1aa5482f56de23c0881221d012` | owner decisions and open gates, including same-user process isolation |

Candidate v0.5 supersedes v0.4 by incorporating Owner's same-user isolation decision into the privacy row, synthetic oracle, proposed Windows test package, and open-gate record. It preserves the owner-set incomplete-scope rule, keeps R-033 proposed rather than adopted, and leaves the Windows package/IPC implementation and qualification open. This packet is a review index, not an adoption record.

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
- Include isolation from unrelated processes running as the same Windows user; the design candidate also tests a second same-package process that was not broker-launched.

The original v0.6 index and adoption-time statuses remain immutable. The supplemental owner-decision record captures later decisions where the index differs. The incomplete-import decision does not adopt R-017, the proposed P0 mappings, or any mapped test name.

## Remaining review gates

These items still prevent adoption and execution of the mapped suite:

1. The crosswalk and oracle drafts flag rows without a directly applicable approved v0.6 anchor or with unresolved semantics, including `P0-SOURCE-007` through `P0-SOURCE-009`, `P0-TEMPORAL-002` and `P0-TEMPORAL-003`, `P0-CONFLICT-003`, and `P0-EGRESS-001` through `P0-EGRESS-003`. The source-frontier API/UI reason gap identified in v0.3 is now implemented and has component coverage, but its R-017 mapping/oracle/test remain unadopted. Proposed references remain outside the manifest until the required anchor is adopted.
2. Half-open validity intervals are implemented and have component boundary tests. The temporal P0 rows still need an approved requirement anchor. Two-axis as-known reconstruction and conflict-resolution contracts remain open engineering work. Project/agreement identity is implemented in component paths, but the owner-set incomplete-import rule and its broader requirement mapping remain unadopted.
3. P0-PRIVACY-001 now targets same-user isolation by owner decision. The draft requires an ordinary same-user process and a non-broker-launched same-package process to be denied, with independent package SID, effective ACL, PID-binding, exact-byte, and no-mutation evidence. R-033 remains proposed; the package, IPC broker, process binding, authenticator, and Windows qualification are not implemented.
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
