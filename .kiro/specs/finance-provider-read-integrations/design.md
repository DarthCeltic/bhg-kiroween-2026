# Read-only financial provider integrations design

## Current BHG state

The shared Today planning panel now shows provider readiness and a provider-specific next step. Plaid and Chime are blocked, PayPal reporting is synthetic, and Cash App, Venmo, and payroll are manual/not added. The expandable cashflow detail contains a synthetic account-activity lifecycle. No financial provider credentials, account tokens, connection request, transaction sync, or live PayPal reporting call is enabled in this candidate.

The current host boundary is not sufficient for private financial data. The unpackaged/Kiro candidate must continue to fail closed; source-level adapter work or synthetic screens cannot qualify private execution, identity, credential custody, or data deletion.

## Provider paths

### Plaid Transactions, including a Chime account only if confirmed at runtime

Use Plaid Link for account authentication and user-facing institution selection. The execution plane creates a Transactions-only Link token with a minimized history window, exchanges the returned public token, and stores the access token only inside the qualified protected broker. The browser receives a short-lived Link token only after the owner has reviewed the exact source and purpose.

The execution adapter applies complete cursor-based transaction updates atomically. Webhooks are update hints that cause a bounded authenticated sync; they are not authoritative transaction data. Preserve the original cursor until all pages finish. Reconcile `added`, `modified`, and `removed` transaction records, including pending-to-posted replacements, before projecting any planning update. Retain the shortest source history needed by the accepted use case.

Do not treat Chime as a direct BHG API or assume that an account with the Chime name is available to every Plaid application. Chime's own help documents use of Plaid in some Chime external-account flows; that does not establish BHG's ability to read a Chime account. At connection time, resolve the exact institution record through Plaid, then verify Transactions support, country, application access, connection availability, and OAuth behavior. If the exact account is absent or unsupported, show the local statement/manual path. Never request Chime credentials directly.

### PayPal transaction and balance reporting

Use the existing PayPal execution adapter only after the same installed-boundary and protected-data gates qualify. Implement transaction reporting and balances as separate read-only capabilities. Transaction reports use `https://uri.paypal.com/services/reporting/search/read`, a user-reviewed range capped at 31 days per request, and only transaction-information fields needed for the budget. Balance reads require their distinct `https://uri.paypal.com/services/reporting/balances/read` scope. Do not reuse Invoicing permissions or expose payer, shipping, or cart fields to the planning flow.

Show provider update time, BHG retrieval time, and freshness separately. PayPal documents that executed transactions may take up to three hours to appear; do not label the read as real-time. Reconcile duplicate or non-balance-affecting records before applying any proposal.

### Other wallet and income sources

Cash App, Venmo, and payroll remain owner-selected local statements or manually entered expected income until a specific consumer-read API, permission, commercial terms, retention, support, and deletion path have been verified. Keep merchant/payment endpoints out of a consumer cashflow catalog.

## BHG flow

1. The owner chooses an exact provider, account set, planning purpose, history window, and fields.
2. BHG displays the independent provider permission, recipient, retention, refresh behavior, and disconnect/deletion boundaries.
3. Only a qualified packaged broker may begin provider authentication or hold tokens. The current candidate displays the blocking reason and local/manual fallback.
4. A successful source read is normalized into a bounded source snapshot and reconciliation receipt. Raw bodies, access tokens, and unrelated personal fields are discarded.
5. BHG calculates a proposed cashflow/goal revision with source and freshness. Owner acceptance is a separate local decision; no provider write is reachable from this flow.
6. Pause, disconnect, and erase are distinct operations. Reconnection requires a fresh owner review and provider authorization state.

## Source references

- [Plaid Transactions](https://plaid.com/docs/transactions/) and [Transactions Sync](https://plaid.com/docs/transactions/sync-migration/) define Link, token exchange, minimal history, cursor pagination, and update handling.
- [Plaid Institutions API](https://plaid.com/docs/api/institutions/) provides runtime institution, product, country, and OAuth metadata.
- [Plaid OAuth](https://plaid.com/docs/link/oauth/) discusses institution-specific OAuth handling, including Chime's App-to-App flow.
- [Chime external account linking](https://help.chime.com/how-do-i-transfer-money-from-another-bank-to-my-chime-ch-95368af1) says Chime uses Plaid and that bank support can vary at linking time.
- [PayPal Transaction Search](https://developer.paypal.com/api/transaction-search/v1/search-get) documents the reporting/search/read scope, a maximum 31-day request range, history limits, and reporting delay.
- [PayPal Balances](https://developer.paypal.com/api/transaction-search/v1/balances-get/) documents the independent reporting/balances/read scope.
- BHG's time-bounded provider inventory is [financial provider integration research](../../../docs/evidence/finance/2026-11-14-provider-integration-research.md).
- The current private source/build boundary is recorded in the [Nov 15 provider planning build receipt](../../../docs/evidence/finance/2026-11-15-provider-integration-planning-build.md).
