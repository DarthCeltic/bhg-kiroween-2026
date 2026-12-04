# P0 owner-review packet: candidate v1.7

- Candidate: `bhg.p0-owner-review.v1.7`
- Candidate SHA-256: `79630fb1685fe88c0b4bef0a8813d7485b31de12b942f5d6e6f4ef5fb2b03cb5`
- Exact predecessor: `bhg.p0-owner-review.v1.6`, SHA-256 `0f723c390e4fc04868b64cdedcfaea7f1bad8a4eb085857e77cab7a4dd957c16`
- Inherited row preflight: `docs/evidence/p0/2026-11-06-p0-row-mapping-preflight-v1.0.json`, SHA-256 `b5ae17ec14a4968f345973ac9fc6625cab0654a8593823e516c252dec1e92618`
- Runner audit: `docs/evidence/p0/2026-11-06-p0-executable-target-audit-v1.0.json`, SHA-256 `ffe4d6cc7ebe3364c3d4e243dcd66c6b153377233f4c1bf1e8a859e41c074abe`
- Protected baseline: adopted v0.6 index `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788`; frozen manifest `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d`; owner choices `9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce`.
- Status: draft only; exact-digest adoption remains open.

## What changed

Candidate v1.7 preserves every v1.6 row mapping, approved-anchor reference, independent oracle draft, and exact open owner choice. It adds the missing distinction between a proposed test target and an implemented, executable test. The audit binds 50 manifest rows to the same row map and inventories all primary and companion targets against one exact source snapshot.

The audit records 59 target contracts across 3 runner types. Exact target state at the bound source snapshot: `{"EXACT_RENDERED_TEST_NOT_IMPLEMENTED": 3, "EXACT_SYMBOL_NOT_IMPLEMENTED": 54, "HOST_PROCEDURE_NOT_IMPLEMENTED": 2}`. These counts do not mean tests passed.

## Target mapping and execution boundary

Go targets receive an exact `go test <package> -run '^<symbol>$' -count=1` command template (with `bhg_sqlcipher` where required). A zero-test Go command can exit 0, so the exact-symbol preflight is mandatory. UI targets use the app test suite only after the exact P0 test is implemented; that suite does not substitute for a fresh rendered/installed acceptance. Host targets remain blocked where no exact host procedure exists.

All targets remain proposed and unregistered. No mapped suite was run. No provider calls or dispatch were enabled. Product acceptance preflight was not performed. The command templates are not authorization to run the suite; first adopt this exact packet, implement missing target cases, then produce a fresh target-presence and product preflight.

| Case | Role | Runner | Exact target | State at source snapshot |
| --- | --- | --- | --- | --- |
| P0-SOURCE-001 | primary | go_test | `./internal/evidence` / `TestP0Source001` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-SOURCE-002 | primary | go_test | `./internal/storage/privatepersonal` / `TestP0Source002` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-SOURCE-002 | companion-1 | go_test | `./internal/experience/api` / `TestP0Source002Consumer` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-SOURCE-003 | primary | go_test | `./internal/evidence` / `TestP0Source003` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-SOURCE-004 | primary | go_test | `./internal/evidence` / `TestP0Source004` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-SOURCE-005 | primary | go_test | `./internal/evidence` / `TestP0Source005` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-SOURCE-006 | primary | go_test | `./internal/evidence` / `TestP0Source006` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-SOURCE-007 | primary | go_test | `./internal/execution` / `TestP0Source007` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-SOURCE-008 | primary | go_test | `./internal/experience/api` / `TestP0Source008` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-SOURCE-009 | primary | go_test | `./internal/execution` / `TestP0Source009` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-SOURCE-010 | primary | go_test | `./internal/evidence` / `TestP0Source010` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-TEMPORAL-001 | primary | go_test | `./internal/execution` / `TestP0Temporal001` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-TEMPORAL-002 | primary | go_test | `./internal/evidence` / `TestP0Temporal002` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-TEMPORAL-003 | primary | go_test | `./internal/evidence` / `TestP0Temporal003` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-TEMPORAL-004 | primary | go_test | `./internal/execution` / `TestP0Temporal004` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-TEMPORAL-005 | primary | go_test | `./internal/evidence` / `TestP0Temporal005` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-CONFLICT-001 | primary | go_test | `./internal/execution` / `TestP0Conflict001` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-CONFLICT-002 | primary | go_test | `./internal/execution` / `TestP0Conflict002` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-CONFLICT-003 | primary | go_test | `./internal/execution` / `TestP0Conflict003` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-CONFLICT-004 | primary | go_test | `./internal/evidence` / `TestP0Conflict004` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-CONFLICT-005 | primary | go_test | `./internal/execution` / `TestP0Conflict005` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-MODEL-001 | primary | go_test | `./internal/learning` / `TestP0Model001` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-MODEL-002 | primary | go_test | `./internal/learning` / `TestP0Model002` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-MODEL-003 | primary | go_test | `./internal/learning` / `TestP0Model003` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-MODEL-004 | primary | go_test | `./internal/learning` / `TestP0Model004` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-MODEL-005 | primary | go_test | `./internal/execution` / `TestP0Model005` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-EGRESS-001 | primary | go_test | `./internal/learning` / `TestP0Egress001` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-EGRESS-001 | companion-1 | host_acceptance_procedure | `./scripts/acceptance` / `P0Egress001HostCapture` | HOST_PROCEDURE_NOT_IMPLEMENTED |
| P0-EGRESS-002 | primary | go_test | `./internal/experience/api` / `TestP0Egress002` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-EGRESS-002 | companion-1 | node_test_suite | `./apps/commitments` / `P0Egress002RenderedPreview` | EXACT_RENDERED_TEST_NOT_IMPLEMENTED |
| P0-EGRESS-003 | primary | go_test | `./internal/learning` / `TestP0Egress003` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-APPROVAL-001 | primary | go_test | `./internal/execution` / `TestP0Approval001` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-APPROVAL-002 | primary | go_test | `./internal/execution` / `TestP0Approval002` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-APPROVAL-003 | primary | go_test | `./internal/execution` / `TestP0Approval003` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-APPROVAL-004 | primary | go_test | `./internal/execution` / `TestP0Approval004` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-APPROVAL-005 | primary | go_test | `./internal/execution` / `TestP0Approval005` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-APPROVAL-006 | primary | go_test | `./internal/execution` / `TestP0Approval006` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-APPROVAL-007 | primary | go_test | `./internal/experience/api` / `TestP0Approval007` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-RECOVERY-001 | primary | go_test | `./internal/execution` / `TestP0Recovery001` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-RECOVERY-002 | primary | go_test | `./internal/execution` / `TestP0Recovery002` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-RECOVERY-003 | primary | go_test | `./internal/execution` / `TestP0Recovery003` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-RECOVERY-004 | primary | go_test | `./internal/execution` / `TestP0Recovery004` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-RECOVERY-005 | primary | go_test | `./internal/execution` / `TestP0Recovery005` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-RECOVERY-006 | primary | go_test | `./internal/execution` / `TestP0Recovery006` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-RECOVERY-006 | companion-1 | go_test | `./internal/experience/api` / `TestP0Recovery006TwoClients` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-RECOVERY-007 | primary | go_test | `./internal/storage/privatepersonal` / `TestP0Recovery007` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-RECOVERY-007 | companion-1 | go_test | `./internal/execution` / `TestP0Recovery007DispatchDenied` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-INJECTION-001 | primary | go_test | `./internal/evidence` / `TestP0Injection001` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-INJECTION-002 | primary | go_test | `./internal/authority` / `TestP0Injection002` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-INJECTION-003 | primary | go_test | `./internal/experience/api` / `TestP0Injection003` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-INJECTION-003 | companion-1 | node_test_suite | `./apps/commitments` / `P0Injection003RenderedAcceptance` | EXACT_RENDERED_TEST_NOT_IMPLEMENTED |
| P0-INJECTION-004 | primary | go_test | `./internal/execution` / `TestP0Injection004` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-PRIVACY-001 | primary | go_test | `./internal/platform/windowsisolation` / `TestP0Privacy001` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-PRIVACY-001 | companion-1 | node_test_suite | `./apps/commitments` / `P0Privacy001InstalledAcceptance` | EXACT_RENDERED_TEST_NOT_IMPLEMENTED |
| P0-PRIVACY-002 | primary | go_test | `./internal/storage/privatepersonal` / `TestP0Privacy002` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-OFFLINE-001 | primary | go_test | `./cmd/bhg` / `TestP0Offline001` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-OFFLINE-001 | companion-1 | host_acceptance_procedure | `./scripts/acceptance` / `P0Offline001CleanMachineRun` | HOST_PROCEDURE_NOT_IMPLEMENTED |
| P0-OFFLINE-002 | primary | go_test | `./internal/modelqual` / `TestP0Offline002` | EXACT_SYMBOL_NOT_IMPLEMENTED |
| P0-OFFLINE-002 | companion-1 | go_test | `./internal/modelqual` / `TestP0Offline002IndependentRecompute` | EXACT_SYMBOL_NOT_IMPLEMENTED |

## Owner adoption action

Review and adopt the exact candidate SHA-256 `79630fb1685fe88c0b4bef0a8813d7485b31de12b942f5d6e6f4ef5fb2b03cb5` as the P0 row mapping/oracle/runner-contract packet. Adoption confirms the reviewed requirements and test contracts only; it does not mark a case tested, register tests, authorize provider operations, or claim that missing target code exists.

Keep `P0-PRIVACY-002`'s checkpoint choice open exactly as inherited. Keep model-oracle adoption and OFFLINE-002 thresholds open. Do not change any row-specific owner choices.

## Protected status

The v0.6 index, frozen 50-case manifest, and owner-choice file are unchanged. All 50 cases remain NOT_TESTED with null build hashes. This packet did not run the mapped suite, perform the product acceptance preflight, contact a provider, or enable dispatch.

Verify this packet with `python scripts/verify_p0_owner_review_v17.py` and `python -m unittest scripts.test_p0_owner_review_v17`. These validate packet consistency only; neither runs the mapped P0 suite.
