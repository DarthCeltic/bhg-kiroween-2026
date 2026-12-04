# Watch owner-declared source lineage tasks

- [x] Add an in-memory current predecessor relation and append-only correction events.
- [x] Reject self-links, missing sources, cycles, and lineage history overflow.
- [x] Make identical declarations idempotent; version replacements and preserve retraction events.
- [x] Expose strict loopback PUT/DELETE routes and include the current relations/events in the overview.
- [x] Add the owner-confirmed Commitments UI with explicit unverified/session-only language.
- [x] Add store and API tests for relation, correction, cycle, idempotence, and request-boundary behavior.
- [x] Build and inspect the owner-declaration flow in Kiro using synthetic data; exercise replacement and retraction.
- [x] Run full repository gates and commit/push the slice.

## Deferred follow-up

- Durable source registration, approved fetch adapters, permission scopes, freshness checks, dependency-graph impact, automated holds, and recipient look-back require their own designs and qualification gates.
