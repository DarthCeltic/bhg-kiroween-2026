# Owner-managed agent wake subscriptions tasks

- [x] Add bounded session-only updates for subscriptions on registered profiles.
- [x] Validate the supported kind set, duplicate refusal, maximum size, empty opt-out, and unknown profile behavior.
- [x] Preserve existing events/queued wakes and apply updates only to future matching.
- [x] Add a strict local API endpoint with cross-origin protection.
- [x] Add a collapsed, accessible owner-facing checkbox editor with future-only disclosure.
- [x] Add synthetic unit and API tests for validation, copy isolation, local origin, and matching behavior.
- [x] Add the opt-in `watch.source.changed` kind with dedicated reference-only construction, generic-intake rejection, replay-safe queueing, and pause/revoke cancellation.
- [x] Expose the seventh opt-in kind in the profile subscription editor without adding it to generic event intake or default subscriptions.
- [x] Review the editor and changed wake recipients in Kiro's embedded browser on an isolated local stack; cancel all synthetic wakes afterward.
- [x] Run the full repository build, Go test/race, vet/build, module, dependency, text-integrity, and diff gates.
- [x] Commit and push the reviewed increment while preserving the private repository.

## Deferred

- [ ] Persist profile settings only after the data-at-rest, key ownership, backup, restore, and deletion gates are closed.
- [ ] Add account/device permission-aware live connectors and qualified runtime sessions under separate specifications.
