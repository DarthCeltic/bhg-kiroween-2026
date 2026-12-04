# Watch owner-requested assertion review holds tasks

- [x] Add bounded, exact-version hold records and held/released session events.
- [x] Require a changed, digest-verified source pair and direct baseline assertion binding.
- [x] Add strict same-origin hold and release API routes.
- [x] Reject held evidence in the server-side invoice preview path.
- [x] Add owner-confirmed hold/release controls and active-hold status in Commitments.
- [x] Add store and API tests for lifecycle, boundaries, and preview exclusion.
- [x] Verify the active hold and disabled evidence selector in Kiro using synthetic data.
- [x] Verify explicit release in Kiro; no OAuth/provider request was made.
- [x] Run full Go, frontend, dependency, and text-integrity gates.
- [x] Update retained roadmap and verification evidence.

## Deferred

- Source registry/fetch, graph-wide impact, approval invalidation, semantic re-evaluation, durable hold state, notification, and recipient correction remain unimplemented.
