# P0 owner-review packet: candidate v2.0

- Candidate: `bhg.p0-owner-review.v2.0`
- Candidate SHA-256: `4fb80d12ad910f23b7e0c920232982687089b94564805930e05c6810ed30a568`
- Exact predecessor: `bhg.p0-owner-review.v1.9`, SHA-256 `819313dbb9a91d9886776eaf3f2bc440b21feb9a875b6f41b506b9c6af49952f`
- Predecessor packet SHA-256: `a3eeefb1823cff58496721eca06110745a74cd2a40ba0de56f6002fc819ba08a`
- v1.1 source-target overlay SHA-256: `3f9b77b5f637951de599e99e4892118cc165a45127d239da116764a2e03f6ec5`
- Joined-behavior overlay: `docs/evidence/p0/2026-11-06-p0-existing-test-target-overlay-v1.2.json`, SHA-256 `555d8e8470bfe17c55c329a2da639db7351f90fdc7d95e0e174877e6636d2a9d`
- Pinned source snapshot: `8eefb5d6ea732da6db943bc90f483ae7109d6660` (static file/symbol/build-tag inspection only; no mapped test run)
- Protected baseline: adopted index `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788`; frozen manifest `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d`; oracle draft `e72635251ff096cbc3db0621f2a241f5aca7efef3d441d053cdff986a17be2c4`; owner choices `9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce`.
- Status: draft only; exact-digest adoption remains open.

## One-row joined-history reference increment

This increment adds one existing synthetic behavior target for P0-SOURCE-010 (class P), using only its inherited approved anchor R-015. It preserves the v1.9 candidate and packet, the v1.5 matrix/oracle, the v1.1 overlay, frozen manifest, adopted v0.6 index, and owner-choice record byte-for-byte.

| Package | Exact symbol | Source file | Source SHA-256 | Line | Build constraints | Supports | Limit |
| --- | --- | --- | --- | ---: | --- | --- | --- |
| `./internal/evidence` | `^TestSyntheticSourceCorrectionRetainsExactEvidenceAndHistory$` | `internal/evidence/p0_source010_correction_history_test.go` | `55253c62ebcb7d4704c826f15d9108a1d7ee8669161db721cb0da1e531cb978d` | 11 | `none` | One synthetic store test retains exact original and corrected source bytes, independently checks their digests, preserves the old and new linked assertion versions and owner-declared lineage, and recomputes the append-only session history chain. | In-memory current-process evidence only. The owner-declared predecessor is not authenticated chronology; this test does not prove protected-store/process-restart, installed-product UI, or acceptance-suite behavior. |

The source test compares both exact synthetic byte arrays and their independently computed SHA-256 digests after correction, checks the old and new assertion versions and source binding, retains the owner-declared lineage link, and independently recomputes the append-only session-history chain. The declared predecessor is an owner assertion, not verified chronology or source authenticity.

### Remaining acceptance boundary

The joined-bytes/assertion-history source-reference gap called out in v1.9 now has a direct existing-test target. This does not turn P0-SOURCE-010 into a pass: the test exercises an in-memory current-process store, not protected storage or process restart, and does not constitute installed UI or acceptance-campaign evidence. The frozen matrix and row oracle remain unchanged; the row remains NOT_TESTED.

The only approved anchor used is R-015. Proposed R-013/R-032 refinements and other adjacent anchors are not promoted. No owner choice is added, settled, or inferred; P0 packet adoption and separate model-oracle adoption remain open.

Adopt exact candidate digest `4fb80d12ad910f23b7e0c920232982687089b94564805930e05c6810ed30a568` only if this source reference and its scope limit are accurate. Adoption approves this draft mapping/oracle contract only; it does not register or run tests, change any case state, qualify the product, or authorize provider operations.

All 50 cases remain NOT_TESTED with null build hashes. No mapped P0 suite was run, no provider call occurred, and dispatch remains disabled.

Packet-only validation: `python scripts/verify_p0_owner_review_v20.py` and `python -m unittest scripts.test_p0_owner_review_v20`. These commands validate the candidate and source references without executing the mapped Go test.
