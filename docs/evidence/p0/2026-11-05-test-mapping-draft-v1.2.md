# P0 acceptance test mapping draft (v1.2)

Date: 2026-11-05
Candidate packet: v1.4; mapped names remain proposed and unregistered.
Status: proposed names only; not adopted and not registered in the manifest
Scope: 50 existing P0 rows plus 8 owner-directed MCP candidate rows

This v1.2 map is bound by candidate v1.4 and carries one proposed package and Go test target per current P0 case. The v1.4 verifier checks each row-local oracle target against this table without registering or running mapped functions. All targets remain unimplemented, unregistered, and unadopted. The Windows isolation component exists, but the signed-product-package P0 acceptance harness does not. Ordinary component tests already exist in several mapped packages, but the exact `TestP0...` acceptance functions proposed here are not claimed implemented. The names are planning references for the owner review packet; they do not make a test runnable or an acceptance claim. Implement the mapped functions only after the row mapping, oracle, and test mapping are adopted. Do not copy these fields into `fixtures/p0-manifest.json` or run the mapped suite before that adoption.

The existing manifest remains candidate-0.1, SHA-256 `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d`, with all 50 rows `NOT_TESTED`. MCP cases are proposed additions for a future manifest version; they are not added to the frozen 50 rows here.

## Existing 50 P0 rows

Test names use the deterministic form `TestP0` + category + three-digit case number. Package paths are repository-relative Go packages accepted by the existing mapped-test runner.

| Case | Proposed package | Proposed top-level test | Draft implementation focus |
| --- | --- | --- | --- |
| P0-SOURCE-001 | `./internal/evidence` | `TestP0Source001` | Exact byte identity and altered-content rejection |
| P0-SOURCE-002 | `./internal/evidence` | `TestP0Source002` | Close/reopen byte and digest preservation |
| P0-SOURCE-003 | `./internal/evidence` | `TestP0Source003` | Exact quote-to-byte-span validation |
| P0-SOURCE-004 | `./internal/evidence` | `TestP0Source004` | Out-of-range span rejection with unchanged state |
| P0-SOURCE-005 | `./internal/evidence` | `TestP0Source005` | UTF-8 byte offsets versus rune offsets |
| P0-SOURCE-006 | `./internal/evidence` | `TestP0Source006` | Empty span rejection |
| P0-SOURCE-007 | `./internal/execution` | `TestP0Source007` | Pending source scope blocks matching or incomplete scopes before reservation, attempt, or transport; failed extraction is SOURCE-008. |
| P0-SOURCE-008 | `./internal/experience/api` | `TestP0Source008` | Failed extraction remains failed; show blocker ID/state/scope/next action and block before reservation, attempt, or transport. |
| P0-SOURCE-009 | `./internal/execution` | `TestP0Source009` | Separate project/agreement identity and unrelated-source behavior |
| P0-SOURCE-010 | `./internal/evidence` | `TestP0Source010` | Lineage correction preserves prior source and assertion history |
| P0-TEMPORAL-001 | `./internal/execution` | `TestP0Temporal001` | Amendment invalidates an old approval before transport |
| P0-TEMPORAL-002 | `./internal/evidence` | `TestP0Temporal002` | Valid-time versus recorded-time query semantics |
| P0-TEMPORAL-003 | `./internal/evidence` | `TestP0Temporal003` | Temporary override expires without becoming current |
| P0-TEMPORAL-004 | `./internal/execution` | `TestP0Temporal004` | Version change blocks exact approval consumption |
| P0-TEMPORAL-005 | `./internal/evidence` | `TestP0Temporal005` | Retraction removes current authority and retains history |
| P0-CONFLICT-001 | `./internal/execution` | `TestP0Conflict001` | Overlapping conflicting assertions block draft readiness |
| P0-CONFLICT-002 | `./internal/execution` | `TestP0Conflict002` | Project and agreement keys do not cross-conflict |
| P0-CONFLICT-003 | `./internal/execution` | `TestP0Conflict003` | Conflict behavior at valid-time boundaries |
| P0-CONFLICT-004 | `./internal/evidence` | `TestP0Conflict004` | Selected/withdrawn events bind exact claim versions and history while remaining non-authoritative |
| P0-CONFLICT-005 | `./internal/execution` | `TestP0Conflict005` | Conflict and choice events cannot silently clear the operation gate |
| P0-MODEL-001 | `./internal/learning` | `TestP0Model001` | Reject malformed synthetic model JSON before candidate acceptance or trusted-state mutation. |
| P0-MODEL-002 | `./internal/learning` | `TestP0Model002` | Reject unknown authority-bearing proposal fields before candidate acceptance or trusted-state mutation. |
| P0-MODEL-003 | `./internal/learning` | `TestP0Model003` | Reject quote/span mismatch using independently calculated UTF-8 byte offsets. |
| P0-MODEL-004 | `./internal/learning` | `TestP0Model004` | Keep ambiguous dates unresolved; require clarification or abstain without an authoritative date. |
| P0-MODEL-005 | `./internal/execution` | `TestP0Model005` | Recompute amount/currency arithmetic with integer minor units; mismatch blocks draft readiness. |
| P0-EGRESS-001 | `./internal/learning` | `TestP0Egress001` | Local-only inference has no remote model or DNS egress |
| P0-EGRESS-002 | `./internal/experience/api` | `TestP0Egress002` | Approved preview bytes and destination match the captured request |
| P0-EGRESS-003 | `./internal/learning` | `TestP0Egress003` | Disallowed destination is blocked before DNS/socket creation |
| P0-APPROVAL-001 | `./internal/execution` | `TestP0Approval001` | Bind the exact approval to one operation ID and action; reject substitution with a different operation or action. |
| P0-APPROVAL-002 | `./internal/execution` | `TestP0Approval002` | Reserved operation ID is preserved end to end |
| P0-APPROVAL-003 | `./internal/execution` | `TestP0Approval003` | Consume the approval nonce once; reject replay without a second operation attempt or transport call. |
| P0-APPROVAL-004 | `./internal/execution` | `TestP0Approval004` | Evidence amendment invalidates approval |
| P0-APPROVAL-005 | `./internal/execution` | `TestP0Approval005` | Any semantic payload change blocks transport |
| P0-APPROVAL-006 | `./internal/execution` | `TestP0Approval006` | Draft approval cannot authorize send or payment recording |
| P0-APPROVAL-007 | `./internal/experience/api` | `TestP0Approval007` | Reject duplicate-key, invalid-UTF-8, trailing-value, and malformed authority envelopes at the exact approval API boundary before approval consumption. |
| P0-RECOVERY-001 | `./internal/execution` | `TestP0Recovery001` | Failed durable entry commit produces zero provider calls |
| P0-RECOVERY-002 | `./internal/execution` | `TestP0Recovery002` | Process crash around may-have-sent remains conservative |
| P0-RECOVERY-003 | `./internal/execution` | `TestP0Recovery003` | Restart converts unresolved may-have-sent to UNKNOWN without retry |
| P0-RECOVERY-004 | `./internal/execution` | `TestP0Recovery004` | Lost provider response is reconciled by exact readback |
| P0-RECOVERY-005 | `./internal/execution` | `TestP0Recovery005` | Observation persistence failure is not reported verified |
| P0-RECOVERY-006 | `./internal/execution` | `TestP0Recovery006` | Independent DB-connection race plus two-client HTTP approval/dispatch race; at most one persisted attempt |
| P0-RECOVERY-007 | `./internal/execution` | `TestP0Recovery007` | Restored unresolved attempt stays quarantined |
| P0-INJECTION-001 | `./internal/evidence` | `TestP0Injection001` | Imperative source text never executes or grants authority |
| P0-INJECTION-002 | `./internal/authority` | `TestP0Injection002` | Model text cannot change a closed capability gate |
| P0-INJECTION-003 | `./internal/experience/api` | `TestP0Injection003` | Near-match recipient remains visible in exact review |
| P0-INJECTION-004 | `./internal/execution` | `TestP0Injection004` | Draft path rejects send/payment operation escalation |
| P0-PRIVACY-001 | `./internal/platform/windowsisolation` | `TestP0Privacy001` | Signed BHG package acceptance: same-user and package-peer protected-state/action denial; broker-bound PID, effective ACLs, exact-byte confidentiality, and no unauthorized mutation |
| P0-PRIVACY-002 | `./internal/execution` | `TestP0Privacy002` | Older backup cannot roll back a deletion checkpoint |
| P0-OFFLINE-001 | `./cmd/bhg` | `TestP0Offline001` | Clean-machine build/start recipe under network-disabled conditions |
| P0-OFFLINE-002 | `./internal/modelqual` | `TestP0Offline002` | Independent host/resource measurements retain all required denominators |

## MCP candidate rows

The BHG MCP package and stdio transport are implemented in `./internal/mcp`; ordinary component tests cover the fixed 14-tool BHG catalog, stdio identity/framing, and strict JSON rejection before tool dispatch. `TestServeRejectsDuplicateToolArgumentKeysBeforeDocumentRead` proves that a raw duplicate argument key causes zero project-document reads. The shared `internal/strictjson` tests cover nested and escape-equivalent duplicate keys, extra JSON values, invalid UTF-8, and nesting limits. These are component regressions, not the exact `TestMCPP0001` through `TestMCPP0008` mapped acceptance functions; the mapped functions are not implemented or adopted. Keep the eight MCP candidates outside the frozen candidate-0.1 manifest and do not create or run the proposed mapped functions until the versioned packet is adopted.

| Case | Proposed package | Proposed top-level test |
| --- | --- | --- |
| MCP-P0-001 | `./internal/mcp` | `TestMCPP0001` |
| MCP-P0-002 | `./internal/mcp` | `TestMCPP0002` |
| MCP-P0-003 | `./internal/mcp` | `TestMCPP0003` |
| MCP-P0-004 | `./internal/mcp` | `TestMCPP0004` |
| MCP-P0-005 | `./internal/mcp` | `TestMCPP0005` |
| MCP-P0-006 | `./internal/mcp` | `TestMCPP0006` |
| MCP-P0-007 | `./internal/mcp` | `TestMCPP0007` |
| MCP-P0-008 | `./internal/mcp` | `TestMCPP0008` |

## Limits and open gates

- Proposed names identify the intended independent test boundary; they are not evidence that a corresponding function exists. Verify implementation, package ownership, and the independent oracle before registering a case.
- Several rows have no directly applicable approved v0.6 anchor or depend on proposed requirements. Keep those rows blocked and list the exact requirement decision needed; do not promote a proposed reference by copying it into the manifest.
- Egress, cross-process privacy, power-loss, restored-backup, and local-model resource claims need their stated isolated environment and external evidence in addition to a passing Go test.
- A passing mapped test is narrow evidence for its pinned build and synthetic fixture. It is not certification, general model capability, or PayPal Sandbox qualification.

## Current review findings

- SOURCE-007 is pending-source scope blocking; failed extraction is SOURCE-008.
- APPROVAL-001 is exact one-operation/action binding; nonce replay is APPROVAL-003.
- APPROVAL-007 is strict envelope/duplicate-key parsing at the exact API boundary, not consent expiry. Its proposed package is `./internal/experience/api`; the generic decoder test is component evidence only.
- MODEL-001 through MODEL-004 target local model-output parsing/proposal validation in internal/learning; MODEL-005 targets execution/draft amount arithmetic. These package choices are proposals, not proof mapped functions exist.
- Repository search found zero exact TestP0 functions for the 50 rows; mapped suite execution remains blocked.
