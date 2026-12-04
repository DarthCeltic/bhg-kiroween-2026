# P0 owner review packet: candidate v0.9

- Date: 2026-11-02
- Candidate: `bhg.p0-owner-review.v0.9`
- Candidate SHA-256: `9e1e81d7b807531e24706e913bfa71c95480ae57c90f7ef81408ec8e1373d04a`
- Supersedes for review: `bhg.p0-owner-review.v0.8`; v0.8, v0.7, and v0.6 remain preserved as historical review snapshots.
- Status: consolidated draft; not adopted; mapped execution remains blocked

Candidate v0.9 corrects one review-packet issue: the privacy row's Approved anchor field now cites only R-002 for loopback-binding scope. The owner's same-user isolation decision and the proposed R-033 reference remain in the owner gate, where they do not imply requirement adoption. The candidate carries forward the v0.8 crosswalk and exact-action evidence without changing their claims: no production Windows authenticator, qualified actor identity, durable protected state, authoritative truth, or execution-gate integration is claimed. It binds synthetic oracle drafts, proposed test mappings, eight MCP candidates, owner decisions, component evidence, and a fresh preflight-only report. The frozen manifest and adopted requirement index are unchanged; no P0 tests are registered or claimed passed.

## Adopted baseline and current preflight

| Artifact | Current value |
| --- | --- |
| Requirement index | v0.6, SHA-256 `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788` |
| Existing manifest | `fixtures/p0-manifest.json`, candidate-0.1, SHA-256 `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d` |
| Manifest state | 50 rows; all `NOT_TESTED`; bytes unchanged |
| Current preflight | `2026-11-02-p0-preflight-v0.9.json`, SHA-256 `07a5f6c29c681d5afe1eb7c51c62758aa1501ebb0b6a31816bfb8d7b5f3f9870` |
| Preflight result | Adopted-index record verified; 50 of 50 rows blocked; zero mapped tests and provider calls; all rows remain `NOT_TESTED` |

The report is from `bhg preflight --suite p0` in preflight-only mode. It confirms missing adopted row mappings/oracles/test mappings. It does not execute the mapped suite or contact a provider.

## Review artifacts and digests

| Artifact | SHA-256 | What to review |
| --- | --- | --- |
| `2026-11-02-case-mapping-review-draft-v0.8.md` | `640ce82b946c09b5891ebe92d8b7cc8fd10efc4764453a702cbd1673dcd8d555` | revised crosswalk; exact-action proof metadata is component evidence while production actor, durability, and operation-gate limits remain open |
| `2026-11-02-p0-synthetic-oracle-test-drafts-v0.9.md` | `737854cffcc73160053a460b4b57812dab24eb1e7246810ed9be5271ab431e94` | 50 synthetic oracle drafts; privacy anchor field checked against pinned v0.6 status; no requirement mapping is adopted |
| `2026-11-02-test-mapping-draft-v0.8.md` | `90837c291a7bbe2fcd70be9be3aeac31c61665ef6912b8b860f60ff53ef4e4e7` | proposed unique P0 test names and eight separate MCP candidates; mapped functions remain unregistered |
| `2026-11-01-mcp-p0-semantic-drafts-v0.3.md` | `98f80c5f1a0eeca50a71ab34f13a367ca77fa785e23ee0370a01cbf50b7cd0d8` | eight synthetic BHG MCP semantic case drafts |
| `2026-11-01-p0-semantics-quality-bar.md` | `72c44fc9f6e9cfac7133c01e160a641924969385494213e954c539729edf8a47` | owner-directed high-assurance evidence and standards bar |
| `2026-11-02-owner-decisions-and-open-choices-v0.8.md` | `ee63e8877cd4afe8db8b434e7ccef28d8fad3c7a4130b202f05cb01a9a693089` | settled owner decisions and engineering review queue retained from the v0.8 historical snapshot |
| `2026-11-02-windows-isolation-component.md` | `02f3085fa5e603948b87aa7d73880a33f557c10828acae757f884ac4a7474e39` | component-only same-user isolation evidence; explicitly not a P0 pass |
| `2026-11-01-requirement-index-adoption.md` | `4338c9787d74651d691c0245a55907c113fd3f515a8ecb85808f97f74ab2e0e2` | record for the exact adopted requirement-index v0.6 digest |
| `2026-11-02-assertion-resolution-action-proof.md` | `34b4b38ee59af961c1298fde2ce668776e5db581191a50182cb61e273a466aca` | exact-action owner-resolution proof component and explicit production-qualification limits |

## Owner decisions already settled

- BHG project code uses Apache-2.0; third-party code, assets, and model weights still need their own rights review.
- Design portability from day one and qualify Windows first; review third-party intake case by case; include MCP in P0.
- Use the high-assurance bar, keep invoice sending and payment recording outside P0, and keep the same-user process isolation target in scope.
- Fail closed on imports with incomplete scope until classification; project ID and agreement ID remain distinct.

These decisions do not adopt proposed requirements, row mappings, or test mappings. The frozen manifest remains unchanged.

## Owner review still needed

1. Review the exact candidate v0.9 SHA-256 above and adopt this digest or return row-specific edits. The v0.8 packet remains preserved as historical review material. Adoption does not authorize mapped execution by itself.
2. Separately review and adopt the exact 52-case model-oracle corpus digest before controlled repetitions.
3. When the PayPal Sandbox qualification workflow is ready, personally select/sign into the intended merchant and confirm its exact callback and consent. Normal provider dispatch remains disabled.
4. At release, settle publication, contest eligibility, and remaining artwork/asset rights.

## Engineering sequence

1. Close remaining crosswalk/oracle gaps against pinned authoritative standards and first-party contracts. Keep proposed statuses visible.
2. After exact candidate adoption, implement and review each adopted P0/MCP test mapping; keep the runner blocked until mappings, oracles, and tests validate.
3. Run the mapped suite only after adopted preflight passes. Retain build identity, independent oracle outputs, failures, and per-row status evidence.
4. Finish signed-package same-user isolation, trusted Windows WebAuthn, protected state, and broker integration before sensitive persistence or provider operations. PayPal remains draft-only.
5. Complete the PayPal draft/readback/reconciliation vertical, then qualify storage, recovery, restore quarantine, and rollback-resistant deletion before durable Continuity.
6. Continue resumable agent execution, consented connectors, Watch, custody, mobile/sync, broader PayPal operations, and release evidence in roadmap order.

The candidate verifier checks artifact hashes, frozen-manifest boundaries, and whether IDs in Approved anchor fields have approved or inherited-accepted status with P0 scope in the pinned v0.6 index. It rejects deferred DC IDs. It does not judge whether an anchor's scope supports a row, evaluate oracle quality, adopt the candidate, or qualify behavior.
