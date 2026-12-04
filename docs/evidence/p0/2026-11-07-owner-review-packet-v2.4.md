# P0 owner-review packet: candidate v2.4

- Candidate: bhg.p0-owner-review.v2.4
- Candidate SHA-256: 36576ad647faf4cd818e7da12ff67f2d1ee5ff14f56527e555275cbbaa8128c7
- Exact predecessor: bhg.p0-owner-review.v2.3, SHA-256 a95e0016d6559f565740281a53d44920b50911aa7801f32c89b5245fa816c697
- Predecessor packet SHA-256: 9de9ea6a1e46d0e8800fb276a73e2e55a0ecdc3c86cbce09af6fd69bf29d56aa
- Evidence overlay: docs/evidence/p0/2026-11-07-p0-existing-test-target-overlay-v1.6.json, SHA-256 a328c6e7e2b34f15afc18912c259b0dc0b8167f226a1ccd650060ccc3fe45844
- Pinned source snapshot: 47069716eb181bf8fef13b21814a84ca719855d0
- Protected baseline: adopted index 9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788; frozen manifest adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d; oracle e72635251ff096cbc3db0621f2a241f5aca7efef3d441d053cdff986a17be2c4; owner choices 9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce.
- Status: draft only; exact-digest adoption remains open.
- Owner action: `ADOPT-P0-V2.4` remains open and requires review of the exact candidate digest below.

## P0-TEMPORAL-005 retraction evidence

- Matrix row and oracle: `P0-TEMPORAL-005` / `TD-TEMPORAL-005`; matrix v1.5 is bound by SHA-256 `30b739922bbfc5015177abc007b0954720b83139531e5f3131f64bb6eebdf929`.
- The frozen matrix has no direct approved anchor for this row. This candidate does not promote a related or proposed anchor.
- Existing test: `./internal/experience/api` `TestSyntheticAssertionRetractionInvalidatesExactDraftApproval` in `internal/experience/api/f04_retraction_after_approval_currentness_test.go`, source SHA-256 `47d1a4565c2f9e6ac771dbf47ec47fdd8323089c0e849f3aca9d536d2dcd42bd`, line 21, build tag `bhg_synthetic_integration`.
- Existing engineering run record: `docs/COMPLETION-LEDGER.md` SHA-256 `453e7a53570840ad0c26fa9ef97dd8443bf60e39092f90a6278f63c0c97c77c5`, line 1056; it records the tagged regression and race pass for fix `aceb8bff` integrated by `6f951663`. Packet preparation inspected source/evidence only and did not rerun this test as mapped P0.
- Proposed command, not executed as P0: `go test -tags bhg_synthetic_integration ./internal/experience/api -run '^TestSyntheticAssertionRetractionInvalidatesExactDraftApproval$' -count=1`.

### Synthetic facts supported by the test

- A synthetic accepted source assertion is cited by an exact draft with a fresh owner-confirmed approval.
- Retracting that exact assertion makes the bound approval stale before any fake create or readback call.
- Repeating the exact retraction returns the same recorded event; a fresh preview using the retracted assertion is rejected.
- The execution receipt chain remains verifiable and no provider result receipt is created by this stale-action path.

### Limits and unresolved acceptance work

- This is supporting evidence, not a complete P0-TEMPORAL-005 oracle: the test does not independently read back the original source and assertion history after retraction. It uses an in-memory Evidence store and ordinary SQLite test ledger, not the protected product store or installed service.
- Independent oracle gap: The frozen row additionally requires an independent current-authority query to show the assertion is absent and a historical source/assertion readback to show the old version remains addressable with a tombstone. The cited regression does not independently read those Evidence history records.
- The candidate is supporting evidence only; the row remains NOT_TESTED and no test target is registered.
- The v0.6 adopted index, frozen 50-row manifest, matrix v1.5, oracle corpus, and owner-choice digest remain unchanged. All 50 cases remain NOT_TESTED with null build hashes. No mapped P0 suite or provider operation was run.
- The v1.8 predecessor already carries this test as a proposed support reference; v2.4 refreshes its source and recorded evidence binding to current integration HEAD rather than claiming new test execution.
- P0 packet adoption and model-oracle corpus adoption remain separate open owner actions; inherited owner choices remain unchanged.

Owner action `ADOPT-P0-V2.4`: review this exact packet and candidate digest `36576ad647faf4cd818e7da12ff67f2d1ee5ff14f56527e555275cbbaa8128c7`. Adoption would authorize only the proposed unregistered test mapping to proceed to a later acceptance review; it would not mark any row tested or qualify source-history durability or the installed product.

Packet-only checks: `python -B scripts/verify_p0_owner_review_v24.py`; `python -B -m unittest scripts.test_p0_owner_review_v24`. These checks do not invoke the proposed Go test or mapped P0 suite.
