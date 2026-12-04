# P0 owner-review packet: candidate v2.5

- Candidate: bhg.p0-owner-review.v2.5
- Candidate SHA-256: ce9dd59956b2d09f440e3dea27bc32701e34712b0dcb6f293fea02b581383631
- Exact predecessor: bhg.p0-owner-review.v2.4, SHA-256 36576ad647faf4cd818e7da12ff67f2d1ee5ff14f56527e555275cbbaa8128c7
- Predecessor packet SHA-256: 9b5871d2d36ff80097ba591fd86703731f7b60045d64bfe57e41a7b26cd96dd7
- Evidence overlay: docs/evidence/p0/2026-11-07-p0-existing-test-target-overlay-v1.7.json, SHA-256 73adcc3f1f126e313a0e922ed90bc9d72bf419f02134928b0b7103e296b2cdcc
- Pinned source snapshot: 8cda542e7bae5c01fb974e8a0ff82b04017aabf1
- Protected baseline: adopted index 9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788; frozen manifest adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d; oracle e72635251ff096cbc3db0621f2a241f5aca7efef3d441d053cdff986a17be2c4; owner choices 9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce.
- Status: draft only; exact-digest adoption remains open.
- Owner action: `ADOPT-P0-V2.5` remains open; review the exact candidate and packet digests before any mapped P0 registration or execution.

## P0-TEMPORAL-001 amendment currentness evidence

- Frozen matrix row/oracle: `P0-TEMPORAL-001` / `TD-TEMPORAL-001`; matrix digest `30b739922bbfc5015177abc007b0954720b83139531e5f3131f64bb6eebdf929`.
- Existing direct approved anchors only: `R-005, R-010`. These IDs are copied from the frozen matrix; no anchor is added or promoted.
- Supporting test: `./internal/experience/api` `TestSQLCipherAPISuccessorAmendmentStalesOnlyDependentApprovalAfterReopen` in `internal/experience/api/synthetic_amendment_sqlcipher_currentness_windows_test.go`, source SHA-256 `7411f37894dcd136c8a5bf1d170701b997fc8eca1fd8f57b41f2166ef57271a4`, line `26`.
- Exact source constraint: `windows && cgo && bhg_sqlcipher && bhg_synthetic_integration`; requires Windows/amd64, cgo, pinned SQLCipher 4.20.0 inputs, and tags `bhg_sqlcipher,bhg_synthetic_integration`.
- Proposed target command, not run as mapped P0: `go test -tags 'bhg_sqlcipher,bhg_synthetic_integration' ./internal/experience/api -run '^TestSQLCipherAPISuccessorAmendmentStalesOnlyDependentApprovalAfterReopen$' -count=1`.

### Synthetic behavior supported by the reference

- An exact synthetic source/assertion-bound draft approval exists before the SQLCipher ledger is closed.
- After ledger reopen, a successor amendment makes only the operation bound to the old evidence stale; a different agreement in the same project remains current.
- The stale operation is rejected before fake provider create/readback entry and has no provider attempt or result receipt.

### Limits and unresolved acceptance work

- Supporting implementation evidence only. The Evidence store remains in process memory, the fake provider is synthetic, and the test does not establish installed-service recovery, protected-store recovery, a complete independent P0 oracle, or live PayPal merchant authority.
- Independent oracle gap: This tagged API test is supporting behavior evidence, not the independent full-row oracle. The Evidence store remains in memory, and the test does not exercise installed-service identity, protected personal storage, or a separately retained oracle result.
- Scope note: The source test also exercises an unrelated historical UNKNOWN recovery. This overlay does not map or claim that Recovery-row behavior.
- This is a proposed supporting reference, not a complete P0 row oracle. The target remains unregistered and was not run as mapped P0 during packet preparation.
- The adopted v0.6 index, frozen 50-row manifest, oracle corpus, matrix v1.5, and owner-choice digest remain unchanged. All 50 cases remain NOT_TESTED with null build hashes. No provider calls or mapped-suite runs are represented by this packet.
- P0 packet adoption and model-oracle adoption are separate open owner actions. No new owner choice is inferred.

Owner action `ADOPT-P0-V2.5`: review this exact packet and candidate digest `ce9dd59956b2d09f440e3dea27bc32701e34712b0dcb6f293fea02b581383631`. Adoption would permit a later acceptance review of the proposed, still-unregistered reference; it would not mark the row tested or qualify SQLCipher product storage, installed-service restart, or provider permission.

Packet-only validation: `python -B scripts/verify_p0_owner_review_v25.py`; `python -B -m unittest scripts.test_p0_owner_review_v25`. These commands verify packet consistency and protected inputs; they do not invoke the proposed Go target or the mapped P0 suite.
