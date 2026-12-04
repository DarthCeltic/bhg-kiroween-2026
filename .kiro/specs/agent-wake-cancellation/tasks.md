# Pre-runtime agent wake cancellation tasks

- [x] Add bounded cancellation for queued, initialized wake requests and retain cancellation state in the current process.
- [x] Restore each profile to its newest remaining queued request or sleeping state.
- [x] Add a same-origin loopback DELETE endpoint with explicit not-found and no-longer-queued responses.
- [x] Add owner-facing queue cancellation, pending count, retained status, timestamp, and runtime limitations.
- [x] Add synthetic unit and API tests for cancellation, idempotence, replay, missing requests, and cross-origin refusal.
- [x] Review the synthetic flow in Kiro's embedded browser; cancellation returned the profile to sleeping, retained the event/request, and left no queued wakes.
- [x] Run the full repository verification, text-integrity, workspace dependency, and diff checks; record the actual results in `docs/TESTS.md`.
- [x] Commit and push the reviewed increment while preserving the private repository.

## Deferred

- [ ] Select and qualify an agent runtime before implementing cancellation, pause, resume, retry, or interruption after execution begins.
- [ ] Define and qualify durable session recovery before retaining queue state across core restarts.
