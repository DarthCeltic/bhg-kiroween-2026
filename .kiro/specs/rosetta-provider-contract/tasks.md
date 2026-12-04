# Rosetta provider contract tasks

- [x] Specify the provider-neutral source capsule, proposal, validator, route boundaries, grants, and onboarding states.
- [x] Add typed shared contract and exact-source validator in `internal/learning`.
- [x] Route current fixed-loopback Ollama and the API proposal-return boundary through the shared validator without changing its P0 policy.
- [x] Add focused synthetic contract tests for byte-exact source binding, unique quote validation, route separation, and onboarding states; test execution remains pending.
- [x] Show the current local route state and the unavailable hosted route in Workbench; retain service-owned exact-model qualification as the only path to the qualified state.
- [ ] Run the focused tests in the approved guarded slot and record the exact candidate and result.
- [ ] Surface hosted `key_missing`, `quota_exhausted`, `offline`, and `revoked` states only after an approved hosted adapter supplies an allowlisted status; no hosted adapter exists in this slice.
- [ ] Design and separately review any hosted adapter, credential path, disclosure UI, grant store, and revocation behavior before implementation.
