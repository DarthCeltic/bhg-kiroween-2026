# P0 owner review packet

Date: 2026-11-01
Candidate: `bhg.p0-owner-review.v0.2`
Candidate SHA-256: `3f246b1ee8ed1d1221dde57ab9bb0fbd27359fb225d7da23acf046577be1d971`
Status: consolidated draft; not adopted; mapped execution remains blocked

This packet brings the current P0 mapping, synthetic oracle, proposed test names, MCP additions, and owner decisions into one review entry point. It does not edit the frozen manifest, register acceptance tests, or claim that a draft is ready to pass. Imported plans and fixture text are reference material only.

## Adopted baseline

| Artifact | Current value |
| --- | --- |
| Requirement index | v0.6, SHA-256 `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788` |
| Existing manifest | `fixtures/p0-manifest.json`, candidate-0.1, SHA-256 `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d` |
| Manifest state | 50 rows; all `NOT_TESTED`; bytes unchanged during this packet work |
| Current preflight | `2026-11-01-adopted-index-preflight.json`, SHA-256 `a8dbe8a9c0cf8cf455233c9456626ce9d1131016d5b4ef427591997e593e693c` |
| Preflight result | Index adoption record verified; mapped execution not ready; zero mapped tests executed; zero provider calls; all 50 rows remain `NOT_TESTED` |

The earlier `2026-11-01-preflight.json` and `2026-11-01-mapped-tests-blocked.json` reports bind to the previous manifest SHA-256 `e3d6f36152fa8f28e807bc7e0888d2735b862868e0e62888f07e2ae1ffbf9384`. They are historical pre-adoption reports, not evidence for the current manifest. Use the later adopted-index preflight above for the current 50-row file.

## Review artifacts and digests

| Artifact | SHA-256 | What to review |
| --- | --- | --- |
| `2026-11-01-case-mapping-review-draft.md` | `2eb3d595c11221a4a2342e7e79f79fd9fdc1aa569654690703e56f2cf9bdecac` | Candidate row-to-requirement references, implementation anchors, oracle notes, and crosswalk corrections for the 50 existing rows |
| `2026-11-01-p0-synthetic-oracle-test-drafts.md` | `10ab6415d46019e743ded1ecd5eeee10d674b68e0c814529b31d0e15a671aa5f` | One synthetic scenario and independent expected-value oracle for each of the 50 rows; proposals remain drafts |
| `2026-11-01-test-mapping-draft.md` | `29afe603541322ec76f55e368d1677ebf48ebd9f56a8966b3f94dab3bdbf210e` | One unique proposed Go package/test name per existing row and per MCP candidate; functions are not claimed implemented |
| `2026-11-01-mcp-p0-semantic-drafts.md` | `6605a6c4dd3b232500173fdcad64776b88efa9cdf4893840d613f2a2afcf382a` | Eight synthetic MCP cases; MCP is in the owner's P0 direction but remains outside the frozen 50-row manifest |
| `2026-11-01-p0-semantics-quality-bar.md` | `72c44fc9f6e9cfac7133c01e160a641924969385494213e954c539729edf8a47` | Source/version traceability, exact contracts, independent oracles, failure cases, and narrow claims |
| `2026-11-01-owner-decisions-and-open-choices.md` | `fab11b2746e21ddd222fd8b6519a95264fdcee0898a9e1b65a92a99cbba69772` | Later owner choices and remaining review gates |

Candidate v0.2 supersedes the retained v0.1 draft because its temporal oracle and crosswalk now match the half-open interval contract and current regression coverage. The v0.2 digest is the SHA-256 of `2026-11-01-owner-review-candidate-v0.2.json`. Recompute it after any bound artifact changes. This summary file is an index, not an owner-adoption record.

## Decisions already settled

No new choice is being requested on these points:

- Project code uses Apache-2.0; third-party files and assets still need separate rights review.
- Design for portability from day one and qualify Windows first.
- Support stateless requests by default and purpose-scoped stateful sessions by explicit opt-in.
- Run BHG product work and Kiroween preparation in parallel; PayPal Sandbox draft-only is the first product vertical.
- Review any competitor-code intake case by case.
- Include MCP in P0.
- Apply the owner-directed high assurance bar and keep storage after the PayPal-first vertical.
- Use half-open validity intervals, including an exclusive end date, unless a domain-specific rule requires otherwise. This engineering direction does not adopt R-013's broader prior-knowledge reconstruction semantics.

The original v0.6 index and its adoption-time statuses remain immutable. The supplemental owner-decision record is the current source for later decisions; it supersedes the adoption-time status prose in the older index-adoption note where they differ.

## Remaining review gates

These are the unresolved items that still prevent adoption of the full mapped suite:

1. The crosswalk and oracle drafts identify rows that have no directly applicable approved v0.6 anchor or rely on proposed requirements. The current draft explicitly flags at least `P0-SOURCE-007` through `P0-SOURCE-009`, `P0-TEMPORAL-002` and `P0-TEMPORAL-003`, `P0-CONFLICT-003`, and `P0-EGRESS-001` through `P0-EGRESS-003`. Keep proposed references out of the manifest until the required requirement is adopted.
2. Assertion dates now use half-open ISO windows `[valid_from, valid_until)` in the active local-workbench contract, with boundary tests and bounded-override restoration regressions in the evidence and execution packages. The P0 temporal rows still need an approved requirement anchor before their mappings can be adopted. Two-axis as-known reconstruction, project/agreement identity, and conflict-resolution contracts remain open engineering work; surface only material product or risk choices for owner review.
3. The local API case must retain the documented same-OS-user limitation unless a concrete P0 requirement calls for stronger process isolation. Loopback and browser-origin checks must not be described as authentication against another process under the same OS account.
4. The deletion/restore case has no selected independently monotonic deletion checkpoint. Do not implement a product vault or claim rollback-resistant deletion before the storage design and qualification gate.
5. The eight MCP tests target a future `./internal/mcp` package. First select and qualify the transport and implement the same consent, authority, execution, and recovery boundaries; do not create a fake implementation solely to satisfy a mapping.
6. The proposed test names have not been implemented or confirmed against final package ownership. After owner adoption, implement and review each mapped test before the mapped runner is used.

The owner-adopted v0.6 index and `R-037` settle that MCP belongs in scope. A new versioned manifest candidate is still needed to add its eight rows; the frozen candidate-0.1 file remains untouched.

## Execution order

1. Engineering resolves routine semantics with primary standards/provider documentation and revises the draft artifacts while preserving approved anchors only.
2. Present one versioned, hash-bound candidate containing the final 50-row crosswalk, independent oracles, exact test mappings, and eight MCP additions for owner adoption. Keep material owner choices explicitly open.
3. Record owner adoption against the exact candidate digest. Do not infer adoption from this review index.
4. Implement the adopted tests and close implementation gaps. Review the mapped packages and test code.
5. Re-run preflight against the exact manifest and candidate digests. Run the mapped suite only after preflight verifies adoption, mapping, oracle, and test names.
6. Retain test output, independent oracle results, build identity, and failures. Keep each manifest row `NOT_TESTED` until its own acceptance evidence is recorded.

Invoice send, payment recording, public repository changes, and PayPal provider writes are not authorized by this packet. PayPal dispatch remains disabled until its six trusted execution gates and separate Sandbox qualification are satisfied.

Before owner review, run npm run check:p0-review. It verifies the candidate and bound-artifact hashes, the frozen manifest state, and the retained blocked preflight. The check is read-only and does not judge semantic quality or adopt the candidate.
