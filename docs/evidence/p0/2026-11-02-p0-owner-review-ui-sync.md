# P0 owner-review UI synchronization

Date: 2026-11-02

## Current owner-review state

- Current candidate: `bhg.p0-owner-review.v0.9`.
- Candidate SHA-256: `9e1e81d7b807531e24706e913bfa71c95480ae57c90f7ef81408ec8e1373d04a`.
- The Commitments roadmap now names the v0.9 packet, repeats its exact digest in the owner queue, and marks the P0 packet as `owner_action` / `OWNER REVIEW OPEN · NOT ADOPTED`.
- The UI says adoption alone does not authorize mapped test execution. The requirement index v0.6 and frozen manifest remain unchanged; all 50 cases remain `NOT_TESTED`; mapped tests and provider calls remain zero.

## Drift protection and verification

- `scripts/verify_p0_review_candidate.py` checks that the current Workbench review artifact, digest, queue title, and owner-action state match the default v0.9 candidate. Its summary still states that the check does not judge anchor scope, oracle quality, or adopt the candidate.
- Three regressions check that a matching Workbench candidate passes, a stale digest fails, and a stale v0.8 queue title is rejected.
- Both frontend production builds passed. The Commitments bundle is 508.66 kB minified, above Vite's 500 kB advisory threshold.
- `npm.cmd run test:text` passed 31 tests.
- `npm.cmd run check:text` passed for 404 UTF-8/LF files.
- `npm.cmd run check:p0-review` passed and reported candidate v0.9 at the digest above, 50 rows `NOT_TESTED`, and zero mapped tests/provider calls.
- The generated Commitments JavaScript contains the v0.9 digest and no longer contains the v0.8 digest.
- `git diff --check` passed.

## Limits

The Workbench remains unpackaged and the private workspace is locked until same-user isolation qualifies. Therefore the changed roadmap card has not received fresh browser-rendered visual acceptance. The checks verify source consistency and the production bundle; they do not adopt the candidate or qualify any P0 case. The mapped suite remains blocked until row mappings, independent oracles, and test mappings are adopted and preflight passes.
