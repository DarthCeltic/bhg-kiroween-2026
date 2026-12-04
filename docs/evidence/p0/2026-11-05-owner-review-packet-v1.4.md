# P0 owner-review packet: candidate v1.4

- Candidate: `bhg.p0-owner-review.v1.4`
- Candidate SHA-256: `161a5806b3396fa42119b0491b4f4774b0649f4648ef8a64e3f26caa40999a4f`
- Supersedes: `bhg.p0-owner-review.v1.3`, exact SHA-256 `3682b3636aa371ac1047b9aa480c9a39d790b0e782bfb338bddf024370530411`
- Predecessor packet: `docs/evidence/p0/2026-11-05-owner-review-packet-v1.3.md`, SHA-256 `b8978c35c71051bfaaee254422d6f673140577afbb4c36157a66f9999c2577a5`
- Current row matrix: `docs/evidence/p0/2026-11-05-p0-row-oracle-test-matrix-v1.4.json`, SHA-256 `dc3d6de7d577e02f62c1a63df1f039b384369c426c15e57245730dfd7d9d5839`
- Status: draft only; owner adoption remains open.
- Protected baseline: adopted v0.6 index `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788`; frozen 50-row manifest `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d`.

Candidate v1.4 corrects one engineering mapping discrepancy. The v1.2 oracle prose described an API-package target, while its row-local target and test-map v1.1 used `./internal/execution`. The exact proposed behavior sends malformed authority JSON to the approval API boundary and compares persisted state, so v1.4 aligns both the oracle and test-map proposal to `./internal/experience/api`. The correction is recorded in `docs/evidence/p0/2026-11-05-p0-approval-007-target-correction-v1.0.md` (SHA-256 `09f2270d53d350e74e5396d29a176c54e9844c96f2964db98b2c4df5639d2bc7`). It does not change row meaning, expected rejection behavior, approved anchors, owner choices, or case status.

## Bound correction artifacts

| Artifact | SHA-256 | Review role |
| --- | --- | --- |
| `docs/evidence/p0/2026-11-05-p0-synthetic-oracle-test-drafts-v1.3.md` | `e72635251ff096cbc3db0621f2a241f5aca7efef3d441d053cdff986a17be2c4` | 50 synthetic oracle drafts; APPROVAL-007 target aligned to the exact API boundary. |
| `docs/evidence/p0/2026-11-05-test-mapping-draft-v1.2.md` | `6735321b66c78e1e9b73cc2da231889140a3348492f847b64566e9a4784136ff` | Proposed test map; only APPROVAL-007 package/focus corrected. |
| `docs/evidence/p0/2026-11-05-p0-approval-007-target-correction-v1.0.md` | `09f2270d53d350e74e5396d29a176c54e9844c96f2964db98b2c4df5639d2bc7` | Rationale and protected boundaries. |
| `docs/evidence/p0/2026-11-05-p0-row-oracle-test-matrix-v1.4.json` | `dc3d6de7d577e02f62c1a63df1f039b384369c426c15e57245730dfd7d9d5839` | Digest-bound 50-row manifest/oracle/test-map matrix, draft only. |

The existing v1.2 engineering reference audit remains preserved as historical evidence. It does not claim to audit the v1.4 correction; the v1.4 verifier directly checks the corrected oracle, test-map, matrix, source digests, and protected baseline.

## Owner actions still open

- Review and adopt or return the exact P0 row mappings, independent expected results, and proposed test targets in candidate v1.4.
- Review the corrected APPROVAL-007 API-package test target; the proposed `TestP0Approval007` remains unimplemented, unregistered, and unrun.
- Close the five active-spec G gaps and review the 12 P proof boundaries before mapped acceptance.
- Review/adopt the model-oracle corpus separately; it remains NOT_REVIEWED.
- After exact-digest adoption, refresh preflight before running mapped acceptance.

## Protected status

The adopted v0.6 index, frozen manifest, existing owner-choice document, all open owner choices, and inherited preflight snapshot are unchanged. All 50 manifest rows remain `NOT_TESTED` with null build hashes. The mapped P0 suite was not run; no test was registered; no provider call was made. This packet is not adopted and does not qualify any product behavior.

Validate this packet with `python scripts/verify_p0_owner_review_v14.py`; run only its dedicated verifier tests with `python -m unittest scripts.test_p0_owner_review_v14`. These commands do not run the mapped P0 suite.
