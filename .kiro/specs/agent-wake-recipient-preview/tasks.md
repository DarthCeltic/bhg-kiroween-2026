# Agent wake recipient preview tasks

- [x] Implement a read-only coordinator preview using the same matching predicate as event routing.
- [x] Add a strict same-origin local API route that accepts only an event kind.
- [x] Add an accessible owner-facing preview card and require a current kind preview before routing.
- [x] Add context/API tests for stable matches, no mutation, invalid kinds, strict JSON, and local-origin enforcement.
- [x] Review preview and route flows in Kiro's embedded browser using only a fresh isolated synthetic session; cancel resulting wakes.
- [x] Run full repository build, Go test/race, vet/build, module, dependency, text-integrity, and diff gates.
- [ ] Review, commit, and push this increment without staging secrets or unrelated files.

## Deferred

- [ ] Add live connectors, runtime sessions, durable preferences, and durable event state only under their separate consent, storage, authority, and qualification requirements.
