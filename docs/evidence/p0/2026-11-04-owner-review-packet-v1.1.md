# P0 owner review packet: candidate v1.1

- Date: 2026-11-04
- Candidate: `bhg.p0-owner-review.v1.1`
- Candidate SHA-256: `0aeeca0176bab9a51924fea3e7316940500a172e6c85ca341bcd7400e7293853`
- Supersedes for review: `bhg.p0-owner-review.v1.0`; prior packets remain immutable history.
- Status: engineering review draft; owner adoption remains open; mapped execution remains blocked.

## What changed in v1.1

This version adds the already prepared active-spec mapping audit to the digest-bound packet and makes its row-level `TestP0...` / `TD-...` references verifiably match the proposed test map and independent-oracle headings. The verifier also pins the exact adopted index and frozen manifest, checks that settled owner choices remain preserved, and binds the separate model-oracle corpus and its review packet without treating either as adopted.

The 50-row crosswalk, oracle drafts, proposed test names, frozen manifest, owner-choice snapshot, and preflight evidence are otherwise carried forward unchanged from v1.0. No accepted anchor was added or inferred. The audit distinguishes approved/inherited-accepted v0.6 anchors from scope-only or proposed references.

## Frozen inputs and execution boundary

| Input | Exact identity | State |
| --- | --- | --- |
| Requirement index | v0.6, SHA-256 `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788` | Immutable adopted baseline |
| Existing manifest | `fixtures/p0-manifest.json`, candidate-0.1, SHA-256 `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d` | 50/50 `NOT_TESTED`; unchanged |
| Current preflight | `docs/evidence/p0/2026-11-03-p0-preflight-v1.0.json`, SHA-256 `d70c79c2e555eca0198dbe518c382adb6772422549beb0119a0617e2d7b45a92` | Preflight-only; mapped execution blocked; no mapped tests or provider calls |
| Model-oracle corpus | `internal/modelqual/testdata/cases.json`, 52 cases, SHA-256 `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6` | Separate owner review remains `NOT_REVIEWED` |
| Model-oracle review packet | `docs/evidence/model-evaluation/V3-ORACLE-REVIEW-PACKET.md`, SHA-256 `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624` | Prepared for review; not adopted |
| Owner-choice snapshot | `docs/evidence/p0/2026-11-03-owner-decisions-and-open-choices-v0.9.md`, SHA-256 `9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce` | Preserved byte-for-byte; no choices resolved by this candidate |

Mapped-suite executions: **0**. Provider calls: **0**. No manifest row, status, owner decision, approved anchor, or test registration was changed.

## Row audit and blockers

The bound active-spec audit covers all 50 rows and classifies 33 as core behavior stated in active requirements, 12 as partial, and 5 as blocked by an active-spec conflict or missing contract. The v0.6 direct-anchor count remains 19/50; 31 rows have no directly applicable approved/inherited-accepted anchor. A test name and a scope-only reference do not close that gap.

The five blocked rows need contract closure before their current expectations can be adopted:

| Case | Concrete blocker |
| --- | --- |
| `P0-SOURCE-002` | Manifest expects source bytes to survive close/reopen, while the active workbench contract removes source records at process exit. The accepted anchor does not settle durability. |
| `P0-CONFLICT-004` | Active specs do not define the version-bound conflict-resolution event fields for chosen version, alternatives, evidence, and history binding. |
| `P0-EGRESS-002` | There is no remote service request in this feature and no active byte-exact post-redaction preview route/data contract. |
| `P0-RECOVERY-007` | Restore quarantine states and the epoch/dispatch transition are not specified by an adopted requirement. |
| `P0-PRIVACY-002` | No independent monotonic deletion checkpoint and restore contract are selected to support rollback-resistant deletion. |

The 12 partial rows and their exact proof/qualification boundaries are listed in the bound active-spec audit. They remain open. This packet does not invent owner choices for them or use proposed v0.6 references as approved anchors.

## Review artifacts and digests

| Artifact | SHA-256 | Review purpose |
| --- | --- | --- |
| `2026-11-03-case-mapping-review-draft-v0.9.md` | `ae6212f489b7de9cf02bed67ee2d27661f214638e6182f1033085eeb1c37c614` | 50-row candidate crosswalk; direct anchors distinguished from scope-only references; no mappings adopted. |
| `2026-11-03-p0-synthetic-oracle-test-drafts-v1.0.md` | `4f68390f6ae6e9335ec2c820723d251881c23ba99e5d0e8ceeaab919a0ff75e0` | 50 synthetic independent-oracle drafts; 19 direct anchors, 31 without a direct v0.6 anchor; no acceptance result. |
| `2026-11-03-test-mapping-draft-v0.9.md` | `b67f3ff7fc5c00f3e27cfb60a420a295ea8bf05e0a9ce9c729d150267890e17b` | 50 proposed unregistered P0 targets and eight separate MCP targets; corrected row meanings and external harness limits. |
| `2026-11-01-mcp-p0-semantic-drafts-v0.3.md` | `98f80c5f1a0eeca50a71ab34f13a367ca77fa785e23ee0370a01cbf50b7cd0d8` | Eight synthetic MCP semantic candidates outside the frozen 50-row manifest. |
| `2026-11-01-p0-semantics-quality-bar.md` | `72c44fc9f6e9cfac7133c01e160a641924969385494213e954c539729edf8a47` | Owner-directed evidence and standards quality bar. |
| `2026-11-03-owner-decisions-and-open-choices-v0.9.md` | `9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce` | Settled owner choices and remaining owner actions; no new choices inferred. |
| `2026-11-02-windows-isolation-component.md` | `02f3085fa5e603948b87aa7d73880a33f557c10828acae757f884ac4a7474e39` | Component-only Windows same-user isolation evidence; explicitly not a P0 pass. |
| `2026-11-01-requirement-index-adoption.md` | `4338c9787d74651d691c0245a55907c113fd3f515a8ecb85808f97f74ab2e0e2` | Adoption record for the exact immutable v0.6 index digest. |
| `2026-11-02-assertion-resolution-action-proof.md` | `34b4b38ee59af961c1298fde2ce668776e5db581191a50182cb61e273a466aca` | Exact-action owner-resolution proof component and explicit production-qualification limits. |
| `2026-11-03-active-p0-spec-mapping-audit-draft-v1.0.md` | `d6687a35561bb700d124ccde46d85a4ed394c9500c4ddd6641e690036d030720` | 50-row active-spec crosswalk audit; 33 A, 12 P, 5 G classifications; adds locator/test/oracle reconciliation and preserves all rows as unadopted. |

## Owner action and next engineering work

The prepared action is to review candidate SHA-256 `0aeeca0176bab9a51924fea3e7316940500a172e6c85ca341bcd7400e7293853` and return row-specific corrections or adopt only after the five blocked contracts and the partial-row boundaries are addressed. The P0 adoption action and the separate model-oracle review/adoption action remain open. The model corpus must be reviewed against the exact digest `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6`; expected facts are not treated as reviewed by the mechanical quote-substring check.

Even after packet adoption, mapped tests must be implemented and independently reviewed, followed by a fresh passing preflight. The current packet does not authorize a mapped-suite run, P0 pass claim, PayPal write, provider dispatch, or durable Continuity storage.
