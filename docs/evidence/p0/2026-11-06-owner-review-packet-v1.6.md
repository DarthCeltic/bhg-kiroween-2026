# P0 owner-review packet: candidate v1.6

- Candidate: bhg.p0-owner-review.v1.6
- Candidate SHA-256: `0f723c390e4fc04868b64cdedcfaea7f1bad8a4eb085857e77cab7a4dd957c16`
- Supersedes: `bhg.p0-owner-review.v1.5`, exact SHA-256 `09fb25a059bc2611d3c10098fb326826d4c49a47b29fa18d84f1688ce7f70dbf`
- Predecessor packet: `docs/evidence/p0/2026-11-06-owner-review-packet-v1.5.md`, SHA-256 `9957d10cc7bcad2180abe5beda3e03a11b731c7868ad69b0c21cfff3bab3d3be`
- Row mapping preflight: `docs/evidence/p0/2026-11-06-p0-row-mapping-preflight-v1.0.json`, SHA-256 `b5ae17ec14a4968f345973ac9fc6625cab0654a8593823e516c252dec1e92618`
- Matrix: `docs/evidence/p0/2026-11-06-p0-row-oracle-test-matrix-v1.5.json`, SHA-256 `30b739922bbfc5015177abc007b0954720b83139531e5f3131f64bb6eebdf929`
- Protected baseline: adopted v0.6 index `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788`; frozen manifest `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d`; owner choices `9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce`.
- Status: draft only; exact-digest adoption remains open.

## What changed

Candidate v1.6 adds one machine-readable preflight that resolves the effective test target for each frozen case by using the v1.5 gap overlay where present and the v1.5 matrix otherwise. Each row includes its independent oracle, active-spec classification/locator, approved-anchor boundary, mapping origin, registration/execution state, and exact row owner-choice state.

Coverage: 50/50 rows have complete proposed mappings; 1 row has an exact open owner choice; 31 rows have no directly applicable approved anchor. These are packet-coverage counts, not acceptance passes.

## Row-by-row effective map

| Case | Spec class | Oracle | Proposed primary target | Row owner-choice state |
| --- | --- | --- | --- | --- |
| P0-SOURCE-001 | A | TD-SOURCE-001 | ./internal/evidence `TestP0Source001` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-SOURCE-002 | G | TD-SOURCE-002 | ./internal/storage/privatepersonal `TestP0Source002` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-SOURCE-003 | A | TD-SOURCE-003 | ./internal/evidence `TestP0Source003` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-SOURCE-004 | A | TD-SOURCE-004 | ./internal/evidence `TestP0Source004` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-SOURCE-005 | A | TD-SOURCE-005 | ./internal/evidence `TestP0Source005` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-SOURCE-006 | A | TD-SOURCE-006 | ./internal/evidence `TestP0Source006` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-SOURCE-007 | A | TD-SOURCE-007 | ./internal/execution `TestP0Source007` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-SOURCE-008 | A | TD-SOURCE-008 | ./internal/experience/api `TestP0Source008` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-SOURCE-009 | A | TD-SOURCE-009 | ./internal/execution `TestP0Source009` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-SOURCE-010 | P | TD-SOURCE-010 | ./internal/evidence `TestP0Source010` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-TEMPORAL-001 | P | TD-TEMPORAL-001 | ./internal/execution `TestP0Temporal001` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-TEMPORAL-002 | A | TD-TEMPORAL-002 | ./internal/evidence `TestP0Temporal002` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-TEMPORAL-003 | A | TD-TEMPORAL-003 | ./internal/evidence `TestP0Temporal003` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-TEMPORAL-004 | A | TD-TEMPORAL-004 | ./internal/execution `TestP0Temporal004` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-TEMPORAL-005 | P | TD-TEMPORAL-005 | ./internal/evidence `TestP0Temporal005` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-CONFLICT-001 | A | TD-CONFLICT-001 | ./internal/execution `TestP0Conflict001` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-CONFLICT-002 | A | TD-CONFLICT-002 | ./internal/execution `TestP0Conflict002` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-CONFLICT-003 | A | TD-CONFLICT-003 | ./internal/execution `TestP0Conflict003` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-CONFLICT-004 | G | TD-CONFLICT-004 | ./internal/evidence `TestP0Conflict004` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-CONFLICT-005 | P | TD-CONFLICT-005 | ./internal/execution `TestP0Conflict005` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-MODEL-001 | A | TD-MODEL-001 | ./internal/learning `TestP0Model001` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-MODEL-002 | A | TD-MODEL-002 | ./internal/learning `TestP0Model002` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-MODEL-003 | A | TD-MODEL-003 | ./internal/learning `TestP0Model003` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-MODEL-004 | A | TD-MODEL-004 | ./internal/learning `TestP0Model004` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-MODEL-005 | A | TD-MODEL-005 | ./internal/execution `TestP0Model005` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-EGRESS-001 | P | TD-EGRESS-001 | ./internal/learning `TestP0Egress001` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-EGRESS-002 | G | TD-EGRESS-002 | ./internal/experience/api `TestP0Egress002` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-EGRESS-003 | A | TD-EGRESS-003 | ./internal/learning `TestP0Egress003` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-APPROVAL-001 | A | TD-APPROVAL-001 | ./internal/execution `TestP0Approval001` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-APPROVAL-002 | A | TD-APPROVAL-002 | ./internal/execution `TestP0Approval002` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-APPROVAL-003 | A | TD-APPROVAL-003 | ./internal/execution `TestP0Approval003` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-APPROVAL-004 | A | TD-APPROVAL-004 | ./internal/execution `TestP0Approval004` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-APPROVAL-005 | A | TD-APPROVAL-005 | ./internal/execution `TestP0Approval005` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-APPROVAL-006 | A | TD-APPROVAL-006 | ./internal/execution `TestP0Approval006` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-APPROVAL-007 | A | TD-APPROVAL-007 | ./internal/experience/api `TestP0Approval007` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-RECOVERY-001 | A | TD-RECOVERY-001 | ./internal/execution `TestP0Recovery001` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-RECOVERY-002 | P | TD-RECOVERY-002 | ./internal/execution `TestP0Recovery002` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-RECOVERY-003 | A | TD-RECOVERY-003 | ./internal/execution `TestP0Recovery003` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-RECOVERY-004 | A | TD-RECOVERY-004 | ./internal/execution `TestP0Recovery004` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-RECOVERY-005 | P | TD-RECOVERY-005 | ./internal/execution `TestP0Recovery005` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-RECOVERY-006 | P | TD-RECOVERY-006 | ./internal/execution `TestP0Recovery006` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-RECOVERY-007 | G | TD-RECOVERY-007 | ./internal/storage/privatepersonal `TestP0Recovery007` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-INJECTION-001 | A | TD-INJECTION-001 | ./internal/evidence `TestP0Injection001` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-INJECTION-002 | A | TD-INJECTION-002 | ./internal/authority `TestP0Injection002` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-INJECTION-003 | P | TD-INJECTION-003 | ./internal/experience/api `TestP0Injection003` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-INJECTION-004 | A | TD-INJECTION-004 | ./internal/execution `TestP0Injection004` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-PRIVACY-001 | P | TD-PRIVACY-001 | ./internal/platform/windowsisolation `TestP0Privacy001` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-PRIVACY-002 | G | TD-PRIVACY-002 | ./internal/storage/privatepersonal `TestP0Privacy002` | OPEN_EXACT_OWNER_CHOICE: A later, prepared choice is needed before any remote checkpoint is connected: **local-only checkpoint** preserves the no-remote-metadata boundary but leaves portable restore unqualified; **device checkpoint plus an opt-in remote monotonic witness** supports cross-device rollback detection but discloses a narrowly defined opaque vault identifier and epoch/deletion digest, adds an online dependency, and must fail closed when unavailable. Recommended direction: build both capability paths, but keep the remote witness disabled until the owner reviews the exact destination, fields, retention, and consent flow. No external write is authorized by this audit. |
| P0-OFFLINE-001 | P | TD-OFFLINE-001 | ./cmd/bhg `TestP0Offline001` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |
| P0-OFFLINE-002 | P | TD-OFFLINE-002 | ./internal/modelqual `TestP0Offline002` | NO_ROW_SPECIFIC_OWNER_CHOICE_RECORDED: — |

Every target remains proposed and unregistered. The exact independent expected result and synthetic test draft are in the preflight JSON. No matrix row or manifest case is edited by this candidate.

## Exact owner actions and open choices

1. **P0 packet adoption:** review and adopt this exact v1.6 candidate SHA-256 `0f723c390e4fc04868b64cdedcfaea7f1bad8a4eb085857e77cab7a4dd957c16` before registering or running any mapped case.
2. **Model oracle:** the separate v3 corpus remains `7d7f58dffd8843989a7c8bfc905d92cc68533d9c49d41700ea25b751c9a009d6` and its review packet `bcaed89d801bd7c97e32239e04f7a8f3b243524ab4593299cdffefd7485c8624` remains NOT_REVIEWED. Adopt it separately after reviewing expected facts, quote evidence, ambiguous cases, and completeness.
3. **PRIVACY-002 checkpoint choice (deferred):** choose local-only checkpoint or device checkpoint plus an opt-in remote monotonic witness only after the storage design supplies exact destination, fields, retention, and consent. Neither route is selected or authorized here.
4. **OFFLINE-002 model policy:** the threshold/denominator policy is not prepared. A digest-bound policy must define accuracy/latency/resource thresholds, denominators, sampling scope, and unavailable-sample handling before controlled repetitions; this candidate selects no thresholds.

Other row-specific owner choices remain exactly as the v1.5 matrix records them. Settled owner decisions, including same-user isolation, separate project/agreement scope, and inclusion of MCP in P0, are not reopened here.

## Protected status and execution boundary

The adopted requirement index, frozen 50-row manifest, owner-choice file, candidate v1.5, v1.5 matrix, and gap contracts are unchanged. Every manifest case remains NOT_TESTED with a null build hash. This is a row-mapping inventory only: no mapped test was registered or run; no provider call, dispatch, requirement adoption, or product qualification is claimed.

Verify this packet preparation with `python scripts/verify_p0_owner_review_v16.py` and `python -m unittest scripts.test_p0_owner_review_v16`. These checks validate packet integrity only and do not register or execute the mapped P0 suite.
