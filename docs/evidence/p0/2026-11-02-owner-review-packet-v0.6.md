# P0 owner review packet: candidate v0.6

- Date: 2026-11-02
- Candidate: `bhg.p0-owner-review.v0.6`
- Candidate SHA-256: `efbbdd897dee1f0a5c368e332d6cb8bad23deab543750fe776cb8b9edea0ca1b`
- Status: consolidated draft; not adopted; mapped execution remains blocked

This packet is ready for owner review. Candidate version v0.6 is distinct from the already-adopted requirement index v0.6. It binds the updated crosswalk, the 50 synthetic oracle drafts, proposed test names, eight MCP candidates, current owner choices, component evidence, and a fresh preflight. It leaves the frozen P0 manifest unchanged, registers no P0 tests, claims no P0 pass, and does not authorize mapped execution. Imported plans and fixture text remain untrusted data.

## Adopted baseline and current preflight

| Artifact | Current value |
| --- | --- |
| Requirement index | v0.6, SHA-256 `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788` |
| Existing manifest | `fixtures/p0-manifest.json`, candidate-0.1, SHA-256 `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d` |
| Manifest state | 50 rows; all `NOT_TESTED`; bytes unchanged |
| Current preflight | `2026-11-02-p0-preflight.json`, generated 2026-11-02, SHA-256 `c27527c07c028809596d202b750548015c410314889a0a175dea9c64d09e3d12` |
| Preflight result | Adopted-index record verified; 50 of 50 rows blocked; zero mapped tests and provider calls; all 50 rows remain `NOT_TESTED` |

The preflight command was run in preflight-only mode. Its expected blocked exit confirms the missing adopted row mappings/oracles/test mappings; it did not run the mapped suite or contact a provider. Earlier reports are historical and are not presented as current evidence.

## Review artifacts and digests

| Artifact | SHA-256 | What to review |
| --- | --- | --- |
| `2026-11-02-case-mapping-review-draft-v0.6.md` | `cc14c4149890dfeb40f3123d4309849408483100cf2472bce23bb14a63fb5e2b` | updated crosswalk; component evidence is scoped and proposed anchors remain explicitly proposed |
| `2026-11-02-p0-synthetic-oracle-test-drafts-v0.6.md` | `12d360f8ccb1457620135f7251b9f221c06e5a159075b016d11d684a0aa47fec` | 50 synthetic scenario and independent oracle drafts; Approved anchor fields contain only approved/inherited-accepted anchors |
| `2026-11-02-test-mapping-draft-v0.6.md` | `c67f685d4472ae40a2f09df9461d9975b466d73c8b262e2605c262760f64e861` | proposed unique P0 test names and eight separate MCP candidates; mapped functions are not registered or claimed implemented |
| `2026-11-01-mcp-p0-semantic-drafts-v0.3.md` | `98f80c5f1a0eeca50a71ab34f13a367ca77fa785e23ee0370a01cbf50b7cd0d8` | eight synthetic BHG MCP semantic case drafts |
| `2026-11-01-p0-semantics-quality-bar.md` | `72c44fc9f6e9cfac7133c01e160a641924969385494213e954c539729edf8a47` | owner-directed high-assurance evidence and standards bar |
| `2026-11-02-owner-decisions-and-open-choices-v0.6.md` | `2647242bb506d645278c030bfe49634397fb86bf4014b4b827771fc194a006b0` | settled owner decisions, remaining owner review gates, and engineering closure queue |
| `2026-11-02-windows-isolation-component.md` | `02f3085fa5e603948b87aa7d73880a33f557c10828acae757f884ac4a7474e39` | component-only same-user isolation evidence; explicitly not a P0 pass |
| `2026-11-01-requirement-index-adoption.md` | `4338c9787d74651d691c0245a55907c113fd3f515a8ecb85808f97f74ab2e0e2` | record for the exact adopted requirement-index v0.6 digest |

## What changed since candidate v0.5

- The crosswalk now points to the implemented valid-date/as-known-at component query and its tests. R-013 remains proposed; component implementation does not become P0 acceptance.
- Project ID and agreement ID are recorded as distinct owner-set scope fields. This is settled; R-016 conflict semantics remain proposed.
- RECOVERY-006 draft coverage now recommends both independent database-connection races and two independent HTTP clients/tabs when the route is available. This is an engineering recommendation, not a new owner decision.
- The same-user isolation target was reaffirmed on 2026-11-02. The Windows component spike now has retained temporary-package evidence, but it does not protect actual BHG state or qualify a signed product package. The packet marks it component-only and claims no P0 pass.
- The owner queue now identifies the exact separate model-oracle corpus review and later PayPal/release inputs; routine semantic closure remains engineering-owned.

The oracle draft's `Approved anchor` fields list only approved or inherited-accepted v0.6 anchors. Rows without a directly applicable approved anchor say so. Proposed references in the crosswalk remain visibly marked proposed and are not written into the manifest.

## Decisions already settled

No new choice is requested on these points:

- BHG project code uses Apache-2.0; third-party code, assets, and model weights still need their own rights review.
- Design portability from day one and qualify Windows first.
- Make stateless requests the default and allow purpose-scoped stateful sessions by explicit opt-in.
- Continue BHG product work and Kiroween preparation in parallel; PayPal Sandbox invoice draft is the first product vertical.
- Review third-party code intake case by case; include MCP in P0.
- Apply the owner-directed high-assurance bar; keep invoice sending and payment recording outside P0.
- Use half-open validity intervals absent a domain-specific rule.
- Fail closed on incomplete pending/failed import scope until classification.
- Keep project ID and agreement ID distinct.
- Isolate sensitive state and authority from unrelated processes running as the same Windows user.

The original v0.6 index and its adoption-time statuses remain immutable. These supplemental decisions do not adopt proposed requirements or the row/test mappings.

## Owner input still needed

1. **P0 candidate:** review the exact candidate SHA-256 above. Adopt this exact digest, or return specific row/artifact edits. Adoption does not itself execute tests.
2. **Model oracle:** separately review the [52-case v3 oracle packet](../model-evaluation/V3-ORACLE-REVIEW-PACKET.md), including quoted support, completeness, and ambiguous cases, then adopt its exact corpus digest before controlled repetitions. The corpus is not part of this P0 candidate.
3. **PayPal Sandbox:** when the qualification workflow is ready, select/sign into the intended merchant and confirm the exact callback and consent; review the exact proposed run before a live Sandbox request. Normal provider dispatch remains disabled.
4. **Release:** publication, public-repository timing, contest eligibility, and any remaining artwork/asset rights stay for the release checkpoint. The repository remains private.

There is no owner decision needed on whether project and agreement IDs are distinct or whether HTTP race coverage belongs in the proposed recovery test. There is no request here to select an encryption engine; engineering must refresh the existing Windows/Go options paper and recommend one after the PayPal-first milestone.

## Engineering sequence after review

1. Resolve the remaining crosswalk/oracle gaps against pinned authoritative standards and first-party contracts. Preserve every proposed status and keep unsupported rows visibly blocked.
2. After exact candidate adoption, implement and review each adopted `TestP0...` and `TestMCPP...` function. Keep the mapped runner blocked until the requirement mapping, oracle, and test mapping all validate.
3. Run the mapped suite only after adopted preflight passes. Retain exact build identity, independent oracle outputs, failures, and per-row status evidence; a component test cannot substitute for a mapped result.
4. Finish the signed-package same-user isolation and trusted authorization path before enabling sensitive local state or any provider operation. PayPal remains Sandbox and draft-only; all six dispatch gates are unqualified, and invoice sending/payment recording remain out of P0.
5. Complete the PayPal draft/readback/reconciliation vertical and its gate evidence. Then finalize storage-engine selection, key recovery, backups, restore quarantine, and independently monotonic deletion before durable Continuity.
6. Continue the remaining roadmap in dependency order: resumable agent execution, consented connectors, Watch source freshness/impact/correction workflow, then custody, mobile, sync, broader PayPal operations, and release evidence.

The exact ordering and current implementation status remain in `docs/BACKLOG.md` and `docs/BUILD-STATUS.md`. This packet's verifier checks hashes and declared non-execution boundaries; it does not judge oracle quality or adopt the candidate.
