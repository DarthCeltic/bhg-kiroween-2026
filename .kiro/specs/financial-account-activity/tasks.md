# Financial account activity tasks

- [x] Inventory current BHG finance/provider code and identify the PayPal synthetic-versus-provider boundaries.
- [x] Review current official Plaid Transactions sync, webhook, status, and transaction-state documentation.
- [x] Review current Chime consumer account-linking documentation and record Chime as a Plaid institution path rather than a direct BHG API claim.
- [x] Review PayPal Transaction Search and draft-invoice endpoints; keep reporting and invoice permissions separate.
- [x] Record the proposed scope, safety gates, and current implementation boundary in this spec and the dated research note.
- [x] Implement a synthetic-only Plaid-shaped sync contract with bounded pagination, atomic cursor advancement, added/modified/removed patches, pending-to-posted lineage, and replay-safe receipts. This is fixture behavior, not a Plaid adapter.
- [ ] Add an owner-visible connection review state for provider, institution, selected accounts, product scope, last update, pause, and revoke; label all synthetic states honestly.
- [ ] Qualify same-user process isolation, protected token storage, backup/restore, deletion, and owner verification before accepting a real account token.
- [ ] Add Plaid Sandbox Link/token/sync transport only inside the execution plane; test Chime as a specific Plaid institution and product combination without claiming broad coverage.
- [ ] Add real PayPal transaction and balance reads behind their own exact permission and connection gates; retain the existing synthetic-only status until independently qualified.
- [ ] Add idempotent webhook handling, revocation, retention/deletion, cursor recovery, and provider-side status receipts.
- [ ] Review a complete synthetic account-to-cashflow journey in the packaged owner path; do not enable write scopes or count pending/expected funds as cleared.
- [ ] Reconcile F03/F13/F17/F21 and product coverage only after the exact owner-visible acceptance evidence is retained.
