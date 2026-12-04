# P0 owner-review packet: candidate v1.9

- Candidate: `bhg.p0-owner-review.v1.9`
- Candidate SHA-256: `819313dbb9a91d9886776eaf3f2bc440b21feb9a875b6f41b506b9c6af49952f`
- Exact predecessor: `bhg.p0-owner-review.v1.8`, SHA-256 `8246d5c065f0124a90fa5991ea6cbfe5ceb9c201f47c66694c55207575cdbca4`
- Predecessor packet SHA-256: `ce5e0784d25848f59b20e29d894dab80b3177d4e92aece3ab612ccf82e6f0890`
- Source-target overlay: `docs/evidence/p0/2026-11-06-p0-existing-test-target-overlay-v1.1.json`, SHA-256 `3f9b77b5f637951de599e99e4892118cc165a45127d239da116764a2e03f6ec5`
- Pinned source snapshot: `cdb2709619077a7b55e733a4c4d183dd66c82b9c` (static file/symbol/build-tag inspection only)
- Protected baseline: adopted index `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788`; frozen manifest `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d`; oracle draft `e72635251ff096cbc3db0621f2a241f5aca7efef3d441d053cdff986a17be2c4`; owner choices `9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce`.
- Status: draft only; exact-digest adoption remains open.

## One-row mapping increment

This packet adds existing test-source references only for P0-SOURCE-010 (class P), using its inherited approved anchor R-015. It does not modify the v1.5 matrix, row oracle, v1.8 overlay, frozen manifest, or adopted v0.6 index.

| Role | Package | Exact symbol | Source SHA-256 | Line | Build constraints | What it supports | Limit |
| --- | --- | --- | --- | ---: | --- | --- | --- |
| primary | `./internal/evidence` | `^TestOwnerDeclaredSourcePredecessorsAreAcyclicAndCorrectable$` | `eae436aedf3ac3c9068dc55a5a68af0131ac991bfb2111ab36bb47a7e8748654` | 765 | `none` | Source predecessor corrections retain versioned lineage events and reject cyclic replacement. | Synthetic lineage behavior only; does not join original bytes and old/new assertions in one acceptance oracle. |
| companion-1 | `./internal/evidence` | `^TestAcceptAssertionChecksScopeAndRecordsLinkedOwnerHistory$` | `eae436aedf3ac3c9068dc55a5a68af0131ac991bfb2111ab36bb47a7e8748654` | 152 | `none` | An accepted assertion is scope-bound and records linked append-only history. | Does not test source correction and assertion-version retention together. |
| companion-2 | `./internal/evidence` | `^TestRetractAssertionRetainsHistoryAndExcludesItFromCurrentAuthority$` | `eae436aedf3ac3c9068dc55a5a68af0131ac991bfb2111ab36bb47a7e8748654` | 512 | `none` | A retracted assertion remains in history and is excluded from current authority. | Retraction history is adjacent supporting behavior, not source-revision correction coverage. |
| companion-3 | `./internal/experience/api` | `^TestOwnerDeclaredSourceLineageAPIRequiresLocalExplicitWritesAndRetainsCorrections$` | `91c36e45de10681962b0038edbcea1b11d163832368a6516dc1ff26062ee6cbc` | 16 | `none` | The API requires an explicit local lineage write and preserves correction/retraction events. | Synthetic API test; it does not establish installed UI or durable protected-store acceptance. |

### Remaining boundary

The row remains NOT_TESTED. Its existing gap is preserved: Inspect original bytes, old/new assertion versions, lineage, and append-only event chain after correction. Current lineage coverage does not establish prior assertion-history retention. R-014 is a likely mismatch because it concerns operation receipts.

P0-INJECTION-003 is deliberately excluded because its existing preview test is not evidence that a near-match recipient is visible. The four references here do not close P0-SOURCE-010's complete independent acceptance oracle.

Adopt exact candidate digest `819313dbb9a91d9886776eaf3f2bc440b21feb9a875b6f41b506b9c6af49952f` only if these source references and their limits are accurate. Adoption approves this packet's mapping/oracle contract only; it does not register or run tests, change any case state, qualify the product, or authorize provider operations.

All 50 cases remain NOT_TESTED with null build hashes. No mapped suite was executed, no provider call occurred, and dispatch remains disabled. Existing owner choices and separate model-oracle adoption remain open exactly as inherited.

Verify with `python scripts/verify_p0_owner_review_v19.py` and `python -m unittest scripts.test_p0_owner_review_v19`. These packet-only checks do not execute mapped P0 cases.
