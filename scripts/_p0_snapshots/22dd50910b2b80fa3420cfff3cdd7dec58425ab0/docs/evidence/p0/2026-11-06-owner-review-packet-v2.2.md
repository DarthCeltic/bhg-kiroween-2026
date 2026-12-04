# P0 owner-review packet: candidate v2.2

- Candidate: `bhg.p0-owner-review.v2.2`
- Candidate SHA-256: `23edbbf53c5531d3e404f690110a7bfd1eaab1b822d94bcd7d5941e585d0b5c9`
- Exact predecessor: `bhg.p0-owner-review.v2.1`, SHA-256 `e4c61137851c4c9ff3ae854335bc4ba037c492acd6e7556e85becf2457c20142`
- Predecessor packet SHA-256: `ab9de997fc32d7984f5d3dcee67e49b95c441462a30c19f254c5cb3b7619bc77`
- Source-target overlay: `docs/evidence/p0/2026-11-06-p0-existing-test-target-overlay-v1.4.json`, SHA-256 `c36660040f3a3a659d66754bf6559ea2df4494751aa8fe9ad3bf9ca0cf13a01b`
- Pinned source snapshot: `85c6bcf7ddfb88ca9cbf379177d4e2bbe50e95a7` (source audit only; no mapped test executed)
- Protected baseline: adopted index `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788`; frozen manifest `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d`; oracle `e72635251ff096cbc3db0621f2a241f5aca7efef3d441d053cdff986a17be2c4`; owner choices `9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce`.
- Status: draft only; exact-digest adoption remains open.

## P0-SOURCE-001 corruption/original-byte audit

No existing test is a complete independent corruption/original-byte oracle. The related partial test is source-digest bound below; it checks exact original event-body readback and rejects a changed body under the same event identity, but does not independently hash the original and altered byte arrays or assert the original remains unchanged after the rejected altered replay.

| Related partial test | Source file SHA-256 | Line | Classification |
| --- | --- | ---: | --- |
| `TestImportFromEventBodyPreservesOriginAndIsIdempotent` | `eae436aedf3ac3c9068dc55a5a68af0131ac991bfb2111ab36bb47a7e8748654` | 50 | related evidence only; not the P0 oracle |

### Proposed test contract (UNIMPLEMENTED; not registered or run)

- Approved anchor: `R-015` only.
- Proposed package/file/symbol: `./internal/evidence` / `internal/evidence/p0_source001_corrupted_bytes_test.go` / `TestP0Source001`.
- Status: `NOT_IMPLEMENTED`, `PROPOSED_UNREGISTERED`, `NOT_RUN`.
- Oracle: independently hash separate synthetic original and altered arrays; submit the altered copy against the already recorded original digest; reject/mark integrity failure; read back and compare retained original only when it was separately supplied; prove failed alteration leaves prior source/history unchanged; create no assertion for the mismatch.
- Missing implementation seam: The current Store.Import computes a digest from bytes at arrival and has no input for a previously recorded expected digest plus separately retained producer-original bytes; implementation needs an explicit synthetic candidate-boundary contract before this test can be authored as an executable test.
- Command draft only: `go test ./internal/evidence -run '^TestP0Source001$' -count=1` (not executed).

R-015 remains the only anchor. This packet does not invent or settle owner choices. The unimplemented contract does not satisfy P0-SOURCE-001 and does not authorize adoption as tested evidence.

All 50 cases remain NOT_TESTED with null build hashes. The mapped suite was not run; provider calls were not made; dispatch remains disabled. P0 packet and model-oracle adoption remain open.

Adopt exact candidate digest `23edbbf53c5531d3e404f690110a7bfd1eaab1b822d94bcd7d5941e585d0b5c9` only if the partial-test assessment and unimplemented contract are accurate. Adoption would approve this draft packet only; it would not implement/register/run the test, change case status, qualify the product, or authorize provider operations.

Packet-only validation: `python scripts/verify_p0_owner_review_v22.py` and `python -m unittest scripts.test_p0_owner_review_v22`. Neither runs the mapped P0 test.
