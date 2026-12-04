# P0 owner-review packet: candidate v1.3

- Candidate: `bhg.p0-owner-review.v1.3`
- Candidate SHA-256: `3682b3636aa371ac1047b9aa480c9a39d790b0e782bfb338bddf024370530411`
- Supersedes: `bhg.p0-owner-review.v1.2`, exact SHA-256 `7b8bb9262bf2f82e2769049c4fe69ee30cfb87dc1c3d12df464db98039ea20c0`
- Inherited engineering reference audit: `docs/evidence/p0/2026-11-04-p0-engineering-reference-audit-v1.2.json`, SHA-256 `0f32a7516d76aca44bd2f304cf82928ea815b57ae29c6ed4df5b1b367f8251ed`
- New row matrix: `docs/evidence/p0/2026-11-05-p0-row-oracle-test-matrix-v1.3.json`, SHA-256 `0f8610e54ff0f3adb8abe560d427cd5e763ef14295d28198a4c4a7c31429cf58`
- Status: draft only; owner adoption remains open.
- The v1.2 candidate and reference-audit artifacts remain unchanged and digest-bound.

This is an explicit v1.3 review artifact, not the current Workbench packet or verifier default. Validate it with the exact `--candidate docs/evidence/p0/2026-11-05-owner-review-candidate-v1.3.json --packet docs/evidence/p0/2026-11-05-owner-review-packet-v1.3.md` arguments below.

## What changed in v1.3

This successor adds a row-by-row structured matrix that binds each of the 50 frozen manifest cases to the existing v1.2 oracle section, v1.1 test-map target, case crosswalk, active-spec audit, and owner-action note. It preserves the v1.2 candidate, its exact reference audit, and every prior artifact digest. The matrix is a review aid; it does not register or run any proposed mapped test.

## Source discrepancy retained open

For `P0-APPROVAL-007`, the bound oracle has a prose claim that the proposed package moved to `./internal/experience/api`, but the row-local proposed target and the v1.1 test map both specify `./internal/execution`. The v1.3 matrix records this exact discrepancy and makes no package choice. The v1.2 oracle, reference audit, and their hashes remain unchanged; reconcile the prose in a future artifact revision before adopting the packet.

## Protected scope and inherited decisions

| Requirement index | `docs/evidence/p0/bhg-requirement-index-v0.6-2026-10-19.md`, SHA-256 `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788` | Exact adopted v0.6 input; unchanged |
| Existing manifest | `fixtures/p0-manifest.json`, SHA-256 `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d` | 50/50 `NOT_TESTED`; unchanged |
| Current preflight | `docs/evidence/p0/2026-11-03-p0-preflight-v1.0.json`, SHA-256 `d70c79c2e555eca0198dbe518c382adb6772422549beb0119a0617e2d7b45a92` | Inherited snapshot; refresh before mapped execution |

The matrix records 19 rows with directly applicable approved/inherited anchors and 31 without one, using the inherited reference audit. Active-spec classifications remain 33 A / 12 P / 5 G. Owner review stays open, and the Privacy-002 remote-witness choice remains deferred.

## Owner actions still open

- Review and adopt or return the exact row mappings, independent expected results, and proposed test targets in this packet.
- Close the five active-spec G gaps and review the 12 P proof boundaries before mapped acceptance.
- Review/adopt the model-oracle corpus separately; it remains NOT_REVIEWED.
- Reconcile the P0-APPROVAL-007 prose/package inconsistency in a new source artifact and reference audit; preserve the current v1.2 bytes.
- After exact-digest adoption, refresh preflight. Do not run the mapped suite before that passes.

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
| `2026-11-04-owner-review-candidate-v1.2.json` | `7b8bb9262bf2f82e2769049c4fe69ee30cfb87dc1c3d12df464db98039ea20c0` | Exact immediate predecessor candidate; all prior v1.2 artifacts and owner boundaries are preserved. |
| `2026-11-03-owner-actions-after-mapping-audit.md` | `555125fe8a71a2bd42f1d1c78002aa984aace02298948c05b43df407b45fe4bd` | Existing row-specific owner-action note; open or deferred choices remain unchanged. |
| `2026-11-05-p0-row-oracle-test-matrix-v1.3.json` | `0f8610e54ff0f3adb8abe560d427cd5e763ef14295d28198a4c4a7c31429cf58` | Digest-bound 50-row manifest/oracle/test-map matrix; proposed only, not adopted or executed. |

All fixtures remain synthetic. No provider call was made. The frozen manifest and adopted index are unchanged, all 50 cases remain NOT_TESTED, and the mapped suite was not run.
