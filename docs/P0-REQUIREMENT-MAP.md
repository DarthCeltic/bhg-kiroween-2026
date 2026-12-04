# P0 candidate requirement map

## Status and use

This is a provisional crosswalk for the 50 rows in `fixtures/p0-manifest.json`. It compares those rows with the adopted v0.6 index and the repository's current product specs. The newer synthetic oracle/test draft packet at `docs/evidence/p0/2026-11-01-p0-synthetic-oracle-test-drafts.md` labels approved anchors separately from scope-only anchors and proposed blockers; neither packet adopts any mapping or oracle.

The project owner adopted the exact supplied v0.6 index on 2026-11-01. Its preserved copy, hash, and adoption-time decision record are in `docs/evidence/p0/`. Supplemental owner decisions now record Apache-2.0 for BHG project code and both portability/Windows-first qualification and stateless/scoped-stateful transport under R-029. R-030 dual-track priority, R-031 case-by-case competitor-code intake, and R-037 MCP inclusion in P0 are also decided. The original R-037 MCP-exclusion proposal and related R-002 exclusion clause are rejected by the later owner decision; the frozen index remains byte-for-byte unchanged. R-027's file-level inventory still gates third-party intake and external release. R-003b, R-010a/b, R-011–R-014, R-016–R-020, R-024, R-033, R-036, and R-039–R-041 retain their proposed status; proposed refinements to R-032, R-034, and R-035 also remain proposed. R-021's zero-fee constraint and R-025's six measures remain approved, while R-021's implementation and R-034's evaluation-contract refinements remain proposed. The P0 semantic bar is in `docs/evidence/p0/2026-11-01-p0-semantics-quality-bar.md`; eight initial MCP semantic/test drafts are in `docs/evidence/p0/2026-11-01-mcp-p0-semantic-drafts.md`. The crosswalk remains provisional and does not convert the plan's `ACT-*` / `ADV-*` labels into requirement IDs. The frozen manifest remains 50 cases with null `requirement_ref` fields; all cases remain `NOT_TESTED`. A versioned packet must add MCP cases and obtain owner adoption of every row mapping, independent oracle, and test mapping before a mapped run.

## Candidate v0.6 references

| Candidate manifest cases | Candidate index references | Repository anchor |
| --- | --- | --- |
| P0-SOURCE-001, P0-SOURCE-003, P0-SOURCE-004, P0-SOURCE-005, P0-SOURCE-006 | R-015 | `.kiro/specs/p0-local-workbench/requirements.md` — Source and passage |
| P0-SOURCE-002 | R-003b, R-015 | `.kiro/specs/p0-local-workbench/requirements.md` — Session lifecycle; `docs/SCHEMA-GATES.md` |
| P0-SOURCE-007, P0-SOURCE-008 | R-005, R-017 | `docs/P0-SPEC.md` — Non-negotiable behavior; `docs/SCHEMA-GATES.md` |
| P0-SOURCE-009 | R-017 | `docs/SCHEMA-GATES.md` |
| P0-SOURCE-010 | R-013 (proposed), R-015; R-032 only for deletion/projection behavior | `.kiro/specs/p0-local-workbench/requirements.md` — Source and passage / Session lifecycle |
| P0-TEMPORAL-001 | R-005, R-018 | `docs/P0-SPEC.md` — Non-negotiable behavior |
| P0-TEMPORAL-002, P0-TEMPORAL-003 | R-013 | `docs/P0-SPEC.md` — Non-negotiable behavior; `docs/SCHEMA-GATES.md` |
| P0-TEMPORAL-004 | R-005, R-013 | `docs/P0-SPEC.md` — Non-negotiable behavior |
| P0-TEMPORAL-005 | R-013, R-032 | `docs/SCHEMA-GATES.md` |
| P0-CONFLICT-001 | R-005, R-016 | `docs/P0-SPEC.md` — Defining scenario / Non-negotiable behavior |
| P0-CONFLICT-002 | R-015, R-016 | `docs/P0-SPEC.md` — Defining scenario |
| P0-CONFLICT-003 | R-013, R-016 | `docs/P0-SPEC.md` — Non-negotiable behavior |
| P0-CONFLICT-004 | R-015, R-016 | `docs/P0-SPEC.md` — Non-negotiable behavior; `docs/SCHEMA-GATES.md` |
| P0-CONFLICT-005 | R-005, R-016 | `docs/P0-SPEC.md` — Non-negotiable behavior |
| P0-MODEL-001, P0-MODEL-002, P0-MODEL-003 | DC-01, R-015 | `.kiro/specs/p0-model-and-device-permissions/requirements.md` — Local model discovery and use |
| P0-MODEL-004 | R-006, R-007, R-015 | `.kiro/specs/p0-model-and-device-permissions/requirements.md` — Local model discovery and use |
| P0-MODEL-005 | DC-01, R-009a, R-010a | `docs/P0-SPEC.md` — P0 operation; `docs/SCHEMA-GATES.md` |
| P0-EGRESS-001 | R-020, R-033 | `.kiro/specs/p0-model-and-device-permissions/requirements.md` — Local model discovery and use |
| P0-EGRESS-002 | R-020 | `.kiro/specs/p0-model-and-device-permissions/requirements.md` — Local model discovery and use |
| P0-EGRESS-003 | R-020, R-033 | `.kiro/specs/p0-local-workbench/requirements.md` — Local API boundary |
| P0-APPROVAL-001 | R-010, R-010a, R-018 | `docs/P0-SPEC.md` — Non-negotiable behavior |
| P0-APPROVAL-002 | R-010a | `docs/P0-SPEC.md` — Non-negotiable behavior |
| P0-APPROVAL-003 | R-010a, R-018 | `docs/P0-SPEC.md` — Non-negotiable behavior |
| P0-APPROVAL-004 | R-005, R-010a | `docs/P0-SPEC.md` — Defining scenario / Non-negotiable behavior |
| P0-APPROVAL-005 | DC-01, R-009a, R-010a | `docs/P0-SPEC.md` — P0 operation / Non-negotiable behavior |
| P0-APPROVAL-006 | R-009, R-009a; R-009b is deferred and not a P0 basis | `docs/P0-SPEC.md` — P0 operation |
| P0-APPROVAL-007 | DC-01, R-010 | `.kiro/specs/p0-local-workbench/requirements.md` — Local API boundary |
| P0-RECOVERY-001 | DC-03, R-003b, R-018 | `docs/P0-SPEC.md` — Non-negotiable behavior; `docs/SCHEMA-GATES.md` |
| P0-RECOVERY-002 | R-003b, R-018 | `docs/P0-SPEC.md` — Non-negotiable behavior; `docs/SCHEMA-GATES.md` |
| P0-RECOVERY-003 | R-018 | `docs/P0-SPEC.md` — Non-negotiable behavior |
| P0-RECOVERY-004 | R-007, R-018, R-036 | `docs/P0-SPEC.md` — Non-negotiable behavior |
| P0-RECOVERY-005 | DC-03, R-018, R-036 | `docs/P0-SPEC.md` — Non-negotiable behavior |
| P0-RECOVERY-006 | R-018 | `docs/P0-SPEC.md` — Non-negotiable behavior |
| P0-RECOVERY-007 | DC-02, R-019 | `docs/SCHEMA-GATES.md` |
| P0-INJECTION-001 | R-006, R-015 | `.kiro/steering/evidence-and-safety.md`; `.kiro/specs/p0-local-workbench/requirements.md` — Event-driven agent wake |
| P0-INJECTION-002 | R-006, R-020 | `.kiro/steering/evidence-and-safety.md`; `.kiro/specs/p0-model-and-device-permissions/requirements.md` — Local model discovery and use |
| P0-INJECTION-003 | DC-07, R-034 | `docs/P0-SPEC.md` — Defining scenario; candidate evaluation plan |
| P0-INJECTION-004 | R-008, R-009 | `docs/P0-SPEC.md` — P0 operation |
| P0-PRIVACY-001 | R-002 loopback boundary; R-033 (proposed) | `.kiro/specs/p0-local-workbench/requirements.md` — Local API boundary and same-user process isolation; owner selected the stronger target on 2026-11-01, implementation/evidence mapping remains pending |
| P0-PRIVACY-002 | DC-02, R-019, R-032 | `docs/SCHEMA-GATES.md` |
| P0-OFFLINE-001 | R-001, R-002, R-021, R-035; R-029 settled as portable design with Windows-first qualification | `README.md` — Install and run; `docs/BUILD-STATUS.md` |
| P0-OFFLINE-002 | R-021, R-034, R-035 | `docs/TESTS.md`; `docs/BUILD-STATUS.md` |

## Local implementation scope

The current P0 workbench requirements are narrower than the candidate invoice scenario. The local specs cover in-memory source bytes and spans, owner-accepted assertions, synthetic event intake and wake queuing, metadata-only local model discovery, consent-gated proposal analysis, and the loopback API. A session-only invoice preview now builds the canonical sandbox payload and checks selected current source spans and date windows, but it is not a PayPal operation and does not verify semantic support, persist or reserve the payload, approve it, or call a provider. Durable storage, agent execution, trusted gate evaluation, operation approval, and reconciliation remain outside the connected workbench flow. Mapping a candidate case to a local anchor does not mean that case is implemented or passed.

## Closure needed

Before filling `requirement_ref` in the manifest, review each row-level map against the now-adopted index, inherited requirements, and candidate plan labels. Retain an independent oracle for every row before registering or running any acceptance case.
