# P0 foundation tasks

- [x] Create the local Go and npm workspace roots.
- [x] Create separate Commitments and Continuity app shells.
- [x] Add a loopback-only Go health process and static embedding package.
- [x] Add project steering, this spec, and a Go-format hook.
- [x] Add a synthetic scenario and a 50-row candidate evaluation manifest.
- [ ] Reconcile requirement IDs against requirement index v0.6.
- [x] Record the synthetic-only P0 schema decisions and author migration 0001; real-data encryption, key ownership, backup, restore, and deletion qualification remain open in `docs/SCHEMA-GATES.md`.
- [x] Implement the fail-closed mapped-test runner; a mapped-test PASS is not an acceptance result, it does not change candidate manifest rows, and it remains blocked until reviewed row mappings, independent oracles, and test mappings are ready under the adopted index.
- [x] Add component-level synthetic regressions for source-span boundaries, relevant versus unrelated unresolved imports, and amendment-based approval invalidation. These component tests do not change candidate P0 acceptance statuses or mappings.
- [ ] Run an explicitly requested P0 test campaign and record build hashes and independent oracles.
- [ ] Qualify the provider, local model, and full request path before enabling any write capability.
