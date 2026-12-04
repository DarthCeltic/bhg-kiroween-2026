# P0 owner review packet: candidate v1.2

- Candidate: `bhg.p0-owner-review.v1.2`
- Candidate SHA-256: `7b8bb9262bf2f82e2769049c4fe69ee30cfb87dc1c3d12df464db98039ea20c0`
- Status: draft only; owner adoption remains open.
- Supersedes for review: `bhg.p0-owner-review.v1.1`; previous packets remain immutable history.

## What changed in v1.2

This engineering revision closes the row-reference gaps in the draft packet without changing the frozen test scope or inventing evidence. Every one of the 50 proposed rows now has an exact row-local test target that matches the proposed test map and active-spec audit. The verifier checks cited repository paths and existing Go test symbols, confirms the target package directory exists, rejects a mapped function if already registered, and checks every active requirement section/bullet locator against the current P0 spec files. The target functions remain proposed and unregistered.

The reference audit preserves the existing 33 A / 12 P / 5 G active-spec classification and the 19 directly applicable approved/inherited-accepted anchor rows; 31 rows have no direct v0.6 anchor. Exact references are adjacent component evidence only and do not pass P0 acceptance. The audit records 102 valid locator ranges, zero locator errors, zero missing packages, zero mismatched test/oracle/audit references, and zero registered mapped P0 functions.

## Protected scope and evidence

| Requirement index | `docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md`, SHA-256 `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788` | Exact adopted v0.6 input; unchanged |
| Existing manifest | `fixtures/p0-manifest.json`, candidate-0.1, SHA-256 `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d` | 50/50 `NOT_TESTED`; unchanged |
| Current preflight | `docs/evidence/p0/2026-11-03-p0-preflight-v1.0.json`, SHA-256 `d70c79c2e555eca0198dbe518c382adb6772422549beb0119a0617e2d7b45a92` | Mapped execution remains blocked; no mapped tests or provider calls |

All fixtures remain synthetic. The manifest, requirement index, owner-choice snapshot, model-oracle corpus, and model-oracle review packet remain digest-bound. No owner choice changed. The exact candidate and artifact digests appear below.

## Engineering checks in the bound packet

| Check | Result | Meaning |
| --- | ---: | --- |
| Frozen manifest cases | 50 | Every row remains `NOT_TESTED` |
| Crosswalk / oracle / test map / active-spec audit rows | 50 each | IDs match the frozen manifest |
| Exact component-reference files | 31 crosswalk; 31 oracle | Existing adjacent components, not acceptance results |
| Existing test-symbol mentions / unique symbols | 60 / 46 in both crosswalk and oracle | Symbols resolve in cited test files; no `TestP0...` target is registered |
| Row-local proposed targets | 50 | Each package/test pair matches the test map |
| Active-spec locator ranges | 102 valid; 0 errors | Each cited section and bullet range exists in the bound active requirements |
| Active-spec classification | 33 A / 12 P / 5 G | Preserved from v1.1; blockers remain open |
| Direct approved/inherited-accepted anchors | 19; no direct anchor: 31 | No proposed or scope-only anchor was promoted |
| Mapped P0 tests / provider calls | 0 / 0 | The mapped suite was not run; provider writes remain closed |

## Owner actions still open

- Review and adopt or return the exact row mappings, independent expected results, and proposed test mappings in this packet. Adoption is a separate owner action; v1.2 is not adopted.
- Resolve the five active-spec G rows and review the 12 P proof boundaries before mapped acceptance. This packet does not invent requirement decisions.
- Separately review and adopt the model-oracle corpus and expected facts. Its status remains `NOT_REVIEWED`; no model-oracle suite was run here.
- After adoption of row mappings, oracles, and test mappings, prepare an updated preflight and only then run the mapped suite against an exact candidate build.

Owner review remains open. All 50 frozen rows are still `NOT_TESTED`. v1.2 is not surfaced in Workbench; Workbench synchronization is outside this bounded packet-preparation slice.

## Bound review artifacts and digests

| Artifact | SHA-256 | Review role |
| --- | --- | --- |
| `2026-11-04-case-mapping-review-draft-v1.1.md` | `6b36ca46acf1739fe1dc68719e19f81dbc288839ee84774cd9bc8058a7052fe7` | 50-row crosswalk with exact repository-file and existing test-symbol references; candidate mappings remain unadopted. |
| `2026-11-04-p0-synthetic-oracle-test-drafts-v1.2.md` | `bcd944178e4eb2bf7001d8f12cc6941fec15cab8819e5842f9151aa11d4c3bdb` | 50 synthetic independent-oracle drafts with row-local, unregistered targets and explicit adjacent-evidence limits. |
| `2026-11-04-test-mapping-draft-v1.1.md` | `b388d5a0ff00c984d6e56adf5c2da1a519cd715c35da2f215d2603a74b5ffe57` | 50 proposed unregistered P0 test targets; package directories verified; no mapped acceptance function is registered. |
| `2026-11-01-mcp-p0-semantic-drafts-v0.3.md` | `98f80c5f1a0eeca50a71ab34f13a367ca77fa785e23ee0370a01cbf50b7cd0d8` | Eight synthetic MCP semantic candidates outside the frozen 50-row manifest. |
| `2026-11-01-p0-semantics-quality-bar.md` | `72c44fc9f6e9cfac7133c01e160a641924969385494213e954c539729edf8a47` | Owner-directed evidence and standards quality bar. |
| `2026-11-03-owner-decisions-and-open-choices-v0.9.md` | `9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce` | Settled owner choices and remaining owner actions; no new choices inferred. |
| `2026-11-02-windows-isolation-component.md` | `02f3085fa5e603948b87aa7d73880a33f557c10828acae757f884ac4a7474e39` | Component-only Windows same-user isolation evidence; explicitly not a P0 pass. |
| `2026-11-01-requirement-index-adoption.md` | `4338c9787d74651d691c0245a55907c113fd3f515a8ecb85808f97f74ab2e0e2` | Adoption record for the exact immutable v0.6 index digest. |
| `2026-11-02-assertion-resolution-action-proof.md` | `34b4b38ee59af961c1298fde2ce668776e5db581191a50182cb61e273a466aca` | Exact-action owner-resolution proof component and explicit production-qualification limits. |
| `2026-11-04-active-p0-spec-mapping-audit-draft-v1.2.md` | `7f19df1bd7eb2f2e0264e4bf1bbde4977169ea58ac4a3aa6d067b50b56b88532` | 50-row active-spec crosswalk with verified section/bullet locators and unchanged A/P/G classifications. |
| `2026-11-04-p0-engineering-reference-audit-v1.2.json` | `0f32a7516d76aca44bd2f304cf82928ea815b57ae29c6ed4df5b1b367f8251ed` | Verifier-produced exact-reference counts and active-spec digests; engineering audit only, no adoption or qualification. |

The next action is owner review of this exact candidate digest. This packet is preparation material, not an approval request that changes the manifest or starts testing.
