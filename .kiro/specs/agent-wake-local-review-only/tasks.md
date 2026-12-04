# Local wake review-only analysis tasks

- [x] Build a canonical event-only packet and bind it to a digest with a 6 KiB limit.
- [x] Add an explicit session grant bound to event identity, exact packet digest, local model digest, and review-only purpose.
- [x] Add one-at-a-time queued wake claims and session-only running, completed, failed, and cancelled analysis state.
- [x] Add fixed-loopback Ollama classification with `think: false`, bounded structured output, exact quote validation, and computed byte offsets.
- [x] Add preview, grant, run, and revoke API routes behind the qualified sensitive-owner boundary.
- [x] Add a compact Events & Agents review panel with exact packet disclosure, local model selection, explicit grant, separate Analyze action, cancellation, retry, and quote review.
- [x] Add synthetic tests for exact-packet behavior, consent separation, grant-purpose separation, fail-closed development mode, quote rejection, cancellation on revocation, and session state transitions.
- [x] Build and run focused/full Go tests, race checks, vet, and embedded frontend checks; fix all failures.
- [x] Run the repository UTF-8/LF/mojibake gate and verify the frozen manifest and PayPal dispatch state remain unchanged.
- [ ] Verify the latest build in a browser after a qualified owner boundary is available; the browser host was unavailable and the existing Kiro tab remains on an older QA instance. Keep the UI path unavailable in development mode.
- [ ] Independently qualify signed Windows package identity, broker IPC ACLs, same-user process isolation, and OS-backed owner verification before exposing this capability to real event data.
