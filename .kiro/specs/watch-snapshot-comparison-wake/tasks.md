# Watch snapshot-comparison event routing tasks

- [x] Add the snapshot-comparison event kind and local Watch source to the event allowlists.
- [x] Build event metadata from the current server-side pair; reject generic client-built events, extra client fields, and unchanged pairs.
- [x] Allow each profile to select all six supported event kinds while retaining explicit opt-in defaults.
- [x] Add a metadata-only event preparation action to the changed-comparison UI.
- [x] Reuse the owner-visible subscription preview and explicit event routing flow.
- [x] Add context and API coverage for opt-in routing, replay deduplication, and event-reference-only wake sessions.
- [x] Verify the complete changed-comparison-to-wake flow in Kiro against an isolated synthetic core; cancel every generated wake.
- [x] Run repository build, Go test/race, vet/build, module, dependency, text-integrity, and diff gates.
- [x] Review, commit, and push the implementation and evidence to the private remote.
