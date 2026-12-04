# Watch source comparison tasks

- [x] Add bounded store comparison for two distinct verified in-session sources.
- [x] Report digest-level changed/unchanged status without returning full source text.
- [x] Review accepted baseline assertions with exact missing/unique/repeated quote statuses and byte offsets for unique matches.
- [x] Bound assertion rows and quote-matching bytes; disclose unresolved or over-limit cases.
- [x] Add read-only loopback API route and store/API tests.
- [x] Add an owner-selected comparison panel and explicit support/lineage limitations to Commitments.
- [x] Load the comparison source's full text only after the owner opens the side-by-side disclosure.
- [x] Build both frontends and run Go unit, race, vet, build, module, dependency, and text-integrity checks.
- [x] Review changed-digest and unique-quote results in the embedded browser using synthetic data seeded through the same-origin API.
- [x] Open the side-by-side disclosure in the embedded browser and verify both source texts render together.
- [x] Import both synthetic golden fixtures through the native file picker and verify the changed-digest comparison in Watch; retain the observed result in `docs/evidence/watch-source-comparison/2026-11-01-native-picker.md`.
- [x] Save a standalone comparison screenshot in the visual-submission package (`docs/visual-submission-private/watch-snapshot-comparison.jpg`; Windows Chrome capture, with the Kiro-specific screenshot tracked separately).
## Deferred follow-up

- Source registry/fetch automation, impact holds, and correction actions require their own authority, consent, durable-lineage, and qualification design before implementation.
