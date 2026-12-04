# Read-only financial provider integration tasks

- [x] Add provider readiness and a concrete next step to the BHG planning panel for Plaid, Chime, PayPal, Cash App, Venmo, and payroll/manual income.
- [x] Record the provider-specific data path and security boundary in this spec and link it from the BHG source index.
- [ ] Qualify the exact installed execution broker, same-user isolation, owner verification, credential custody, protected data store, restore/recovery, revocation, and deletion before any private account data is enabled.
- [ ] Implement Plaid Sandbox and then separately approved production Link/Transactions reads in the execution plane with selected accounts, minimal history, complete atomic cursor sync, and source receipts.
- [ ] Resolve Chime's current Plaid institution/product/country/OAuth support dynamically; provide a manual fallback when unavailable.
- [ ] Implement PayPal reporting transaction and balance reads as separate scopes and operations, preserving the provider's freshness limits and keeping the existing invoice gates independent.
- [ ] Normalize pending, posted, removed, expected, and cleared values and prevent mirrored transfers or pending-to-posted replacements from double-counting.
- [ ] Apply provider observations only as proposed plan revisions with owner accept/reject, pause, disconnect, export, and exact-source deletion behavior.
- [ ] Recheck provider permissions, commercial terms, supported countries, retention, costs, and API behavior against current official documentation before enabling a provider.
- [ ] Keep payment initiation, transfers, card funding, invoice sending, payment recording, refunds, payouts, and all account mutations unavailable.
