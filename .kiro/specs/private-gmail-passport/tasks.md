# Private Gmail and owner passport tasks

- [ ] Define the binding-aware credential-store interface and prove invalid/account-identifying bindings fail closed.
- [ ] Implement desktop OAuth authorization-code + PKCE S256 with system-browser launch, bounded loopback callback, initiating-owner binding, one-use state, timeout, cancellation, and replay/mismatch tests.
- [ ] Implement Gmail read-only account lookup, bounded selected thread listing, source-preserving message read, HTML-safe display projection, pagination, history sync, deduplication, retry/backoff, and expired/revoked permission behavior.
- [ ] Keep Gmail import outside the synthetic connector/wake and PayPal execution ledgers; add a boundary test that fails if real message bytes reach them.
- [ ] Implement a protected service-owned credential and personal-source store; prove encryption, same-user denial, wrong-owner refusal, lock/corruption handling, restart recovery, migration, backup/restore quarantine, and deletion readback before enabling real accounts.
- [ ] Connect owner-gated Gmail account/selection/thread/source APIs to the installed UI; show real account state, exact selection, source content, permissions, progress, errors, and disconnect behavior.
- [ ] Connect passport/data APIs to a rendered source-review flow: select exact source span, draft/correct context, inspect provenance, save, edit, list, and delete.
- [ ] Add separate disconnect, source deletion, context deletion, export, and profile erase controls with exact scope and accurate result status.
- [ ] Add explicit adult compartments and scoped sharing grants/revocation with distinct-identity default-deny acceptance; leave dependent/custody choices open until the owner decides.
- [ ] Add versioned provenance-aware export and encrypted portable backup/recovery after the storage design and freshness authority qualify.
- [ ] Run synthetic adapter/API/UI tests first; then owner Google consent and Windows Hello/FIDO walkthrough on the exact installed private candidate. Keep personal content out of retained artifacts.
- [ ] Test a fresh empty install, upgrade preserving the existing protected vault, and package contents against synthetic canaries. Keep private-test, qualified-beta, and final-distribution claims separate.
