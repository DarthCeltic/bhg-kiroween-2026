# P0 owner-review packet: candidate v2.3

- Candidate: bhg.p0-owner-review.v2.3
- Candidate SHA-256: a95e0016d6559f565740281a53d44920b50911aa7801f32c89b5245fa816c697
- Exact predecessor: bhg.p0-owner-review.v2.2, SHA-256 23edbbf53c5531d3e404f690110a7bfd1eaab1b822d94bcd7d5941e585d0b5c9
- Predecessor packet SHA-256: b2f659a6cbeb3f2374949d9cef34e5bd95a8f8a9a3c6f71d51d1cdfaf682c6ab
- Source-target overlay: docs/evidence/p0/2026-11-06-p0-existing-test-target-overlay-v1.5.json, SHA-256 480bbb04bf7ea2e260c22358129678fcbd2a51ac3c7bbc7b03f89e17d62d7cf5
- Pinned source snapshot: 22dd50910b2b80fa3420cfff3cdd7dec58425ab0
- Protected baseline: adopted index 9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788; frozen manifest adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d; oracle e72635251ff096cbc3db0621f2a241f5aca7efef3d441d053cdff986a17be2c4; owner choices 9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce.
- Status: draft only; exact-digest adoption remains open.
- Owner action: `ADOPT-P0-V2.3` is open and requires Owner's review of the exact candidate digest below.

## P0-SOURCE-001 joined-byte evidence

The v2.2 unimplemented seam is now implemented at the candidate code layer: the event Evidence API uses the previewed body digest in the typed expected-source-digest importer. A focused API regression imports one synthetic event, accepts a span-bound assertion, rejects both an extra caller-supplied body field and an altered-byte digest, then proves source bytes, digest, and accepted assertion history remain unchanged. The exact source is pinned below.

| Package | Source test | Source SHA-256 | Line | Focused engineering run |
| --- | --- | --- | ---: | --- |
| ./internal/evidence | TestExpectedEventSourceDigestMismatchPreservesAcceptedAssertionHistory | aca0dc3f7a4bfe919d0eb58af88be207e397e8872cd4c3b72a6b3884bfd25c96 | 13 | PASS; not a mapped P0 run |
| ./internal/experience/api | TestEventEvidenceImportRejectsCallerBytesWithoutChangingAcceptedHistory | f139f8d82f1235d983558568628893ea8650f1abacaad42418872bc21186c86f | 18 | PASS; not a mapped P0 run |

### Observable synthetic behavior

- The direct Evidence store test independently hashes original/altered source bytes, binds an accepted assertion to the original digest/span, rejects altered bytes against the prior digest, preserves byte-identical source readback and full accepted history, and permits idempotent original replay.
- The API test gets event bytes from the server-owned event by exact ID; request bodies accept only event payload/source digests. An injected body field is rejected, the altered digest is denied, and no accepted source/assertion history changes.
- No provider, model, or external service is contacted.

### Limits and adoption boundary

- These tests use synthetic in-memory event/Evidence stores. They do not prove durable source-byte storage across close/reopen, installed Windows service behavior, actual owner verification, or complete P0 acceptance.
- The test mapping remains PROPOSED_UNREGISTERED. All 50 cases remain NOT_TESTED with null build hashes; no mapped P0 test was run.
- R-015 is the only approved anchor. The v0.6 index, manifest, oracle corpus, 50-row matrix, and owner choices were not changed.
- P0 packet adoption and model-oracle corpus adoption remain separate open owner actions.

Owner action `ADOPT-P0-V2.3`: review this packet and, only if accurate, adopt exact candidate digest a95e0016d6559f565740281a53d44920b50911aa7801f32c89b5245fa816c697. Adoption would authorize the exact draft mapping for a later acceptance run; it does not mark any row tested or qualify durable storage or the installed product.

Packet-only checks: python scripts/verify_p0_owner_review_v23.py; python -m unittest scripts.test_p0_owner_review_v23. These checks do not run the mapped P0 suite.
