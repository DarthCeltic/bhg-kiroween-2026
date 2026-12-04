# P0 owner-review packet: candidate v2.1

- Candidate: `bhg.p0-owner-review.v2.1`
- Candidate SHA-256: `e4c61137851c4c9ff3ae854335bc4ba037c492acd6e7556e85becf2457c20142`
- Exact predecessor: `bhg.p0-owner-review.v2.0`, SHA-256 `4fb80d12ad910f23b7e0c920232982687089b94564805930e05c6810ed30a568`
- Predecessor packet SHA-256: `26903af4627eb1f6a466ca32ca9e228bc4f873317b53cd39a390c493a3a6d927`
- v1.2 source-target overlay SHA-256: `555d8e8470bfe17c55c329a2da639db7351f90fdc7d95e0e174877e6636d2a9d`
- Source-target overlay: `docs/evidence/p0/2026-11-06-p0-existing-test-target-overlay-v1.3.json`, SHA-256 `7975c25f92a9fd705500390a7ed725ea282eb657db3ebc01d7d3117cbca914be`
- Pinned source snapshot: `6d0260758c816bf534ad685c53d017ff4f843170` (static source/hash/symbol inspection only; no mapped test run)
- Protected baseline: adopted index `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788`; frozen manifest `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d`; oracle `e72635251ff096cbc3db0621f2a241f5aca7efef3d441d053cdff986a17be2c4`; owner choices `9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce`.
- Status: draft only; exact-digest adoption remains open.

## One-row exact-byte source-reference increment

This increment adds one existing synthetic behavior target for P0-SOURCE-001 (class A), using only its inherited approved anchor R-015. It preserves the v2.0 packet/candidate, previous overlays, adopted v0.6 index, frozen manifest, v1.5 matrix/oracle, and owner-choice record byte-for-byte.

| Package | Exact symbol | Source file | Source SHA-256 | Line | Build constraints | Supports | Limit |
| --- | --- | --- | --- | ---: | --- | --- | --- |
| `./internal/evidence` | `^TestImportPreservesUTF8BytesAndValidatesExactSpan$` | `internal/evidence/store_test.go` | `eae436aedf3ac3c9068dc55a5a68af0131ac991bfb2111ab36bb47a7e8748654` | 17 | `none` | The synthetic store test independently hashes the imported byte array, reads back the exact source content, checks byte length/digest, and verifies the accepted quote is exactly the selected byte slice with UTF-8 boundary rejection. | Does not submit an altered copy under a previously recorded digest or separately prove producer-original bytes when the submitted input is already altered; the P0-SOURCE-001 independent corruption oracle remains open. |

The reference documents imported-byte digest/readback and exact span behavior only. It does not cover altered bytes submitted after an earlier digest or prove recovery of unsubmitted producer-original bytes. The P0-SOURCE-001 corruption oracle remains open, and the row remains NOT_TESTED.

Only R-015 is used; no proposed or adjacent anchor is promoted. No owner choice is added, settled, or inferred. P0 packet adoption and separate model-oracle adoption remain open.

Adopt exact candidate digest `e4c61137851c4c9ff3ae854335bc4ba037c492acd6e7556e85becf2457c20142` only if this source reference and its limit are accurate. Adoption approves this packet mapping/oracle contract only; it does not register or run tests, change case status, qualify the product, or authorize provider operations.

All 50 cases remain NOT_TESTED with null build hashes. No mapped P0 suite ran, no provider call occurred, and dispatch remains disabled.

Packet-only validation: `python scripts/verify_p0_owner_review_v21.py` and `python -m unittest scripts.test_p0_owner_review_v21`. These do not execute the mapped Go target.
