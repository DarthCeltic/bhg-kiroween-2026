# Financial provider documentation recheck — 2026-11-15

## Scope and evidence class

This note rechecks current official provider documentation for the read-only account-activity path proposed in BHG. It records API behavior and an implementation sequence only. It is not an account connection, API request, provider approval, product-access grant, security qualification, or acceptance result.

No provider credentials were read or entered, and no Chime, Plaid, or PayPal account was contacted. All examples and account data remain synthetic.

## Provider routes

### Plaid Transactions, including Chime only as a runtime-supported institution

- New activity syncs should use `/transactions/sync`. It returns cursor-based changes and can contain added, modified, and removed records. BHG must collect every page before applying a batch or advancing its saved cursor. If Plaid returns `TRANSACTIONS_SYNC_MUTATION_DURING_PAGINATION`, restart the complete pagination loop from the first request's cursor.
- Initialize Link with only the reviewed product and the shortest useful `transactions.days_requested` history. The browser may use a short-lived Link token; public-token exchange, access tokens, item identifiers, and sync cursors remain in the execution plane and qualified protected storage.
- Plaid institution metadata exposes supported products, countries, OAuth presence, connection availability, and optional status. A `SUPPORTED` institution can still fail when the integration lacks required OAuth registration or the requested product is unavailable. Resolve Chime at connection time for this app, country, Transactions product, and OAuth flow.
- Plaid currently documents that transaction updates typically arrive one to four times per day depending on the institution. A webhook is an update hint to run sync; it is not a real-time transaction feed. Keep the optional, separately offered refresh endpoint out of the first milestone.
- Chime's consumer help page says Chime uses Plaid to connect *external* bank accounts. Plaid's OAuth guide lists Chime as one of the US institutions supporting App-to-App authentication. Neither fact proves that a BHG application can link a Chime user's account for Transactions. Do not request Chime credentials directly or label Chime as a direct BHG API.

### PayPal reporting

- Transaction search is `GET /v1/reporting/transactions`, using the exact `https://uri.paypal.com/services/reporting/search/read` scope. Cap a reviewed date range at 31 days, request `fields=transaction_info`, and request only balance-affecting records. PayPal documents that executed transactions may take up to three hours to appear and that history is limited to the prior three years; display this as delayed reporting, not real time.
- A PayPal transaction ID is not unique in the reporting response: a transaction can appear as both balance-affecting and non-balance-affecting. Preserve the balance-affecting filter and source identity needed for reconciliation before proposing a cashflow revision.
- Balance reporting is a separate `GET /v1/reporting/balances` operation and exact `https://uri.paypal.com/services/reporting/balances/read` scope. Its `as_of_time`, `last_refresh_time`, currency, available, total, and withheld balances remain distinct. PayPal also documents up to a three-hour reporting delay for balances.
- Neither reporting scope implies invoice creation or sending, payment recording, transfer, payout, refund, or other account mutation. Keep the separate PayPal invoicing workflow and its gates unchanged.

### Other providers

Cash App, Venmo, payroll, and other sources stay manual or owner-selected local statements until BHG verifies a specific consumer-read API, applicable permissions and terms, data retention, support, and deletion path. Merchant-payment APIs are not consumer-account feeds.

## Current BHG boundary and next implementation order

BHG already contains a finance provider readiness catalog, read-only integration requirements/design/tasks, cashflow and account-activity views, and synthetic PayPal report services. The API routes for PayPal transaction and balance reads still construct deterministic synthetic providers. There is no Plaid Link/token/sync adapter, no connected finance account lifecycle, and no live PayPal reporting transport in this candidate.

The first blocker is the qualified execution and storage boundary, not an API key. The current unpackaged runtime does not qualify same-user process isolation, owner verification, or protected storage for private account records. Until it does, do not configure production or Sandbox account linking in the ordinary candidate, accept public-token exchange results, store credentials/cursors, or expose provider response data to the planning UI.

After that boundary is qualified, implement in this order:

1. A reviewed, owner-started connection lifecycle with exact source, account selection, product/scope, purpose, history, pause/revoke, and erase behavior.
2. A Plaid Sandbox Transactions adapter with protected token custody, complete cursor pagination, atomic update application, mutation restart, pending/posted lineage, and redacted source receipts. Treat Chime as a tested Plaid institution case only when runtime metadata and Link confirm it.
3. Separate PayPal Sandbox transaction and balance reporting adapters with independently checked scopes and provider freshness timestamps.
4. A normalized account-activity revision that distinguishes pending, posted/cleared, expected income, removed/corrected activity, currencies, and provider observation time. Provider results become proposed plan revisions; the owner accepts or rejects them.
5. Packaged owner-path review for pause, revoke, disconnect, recovery, and exact-source deletion before any production account is considered.

Do not change the F01–F28 or P0 acceptance counts from this planning/research work.

## Official source references checked

- [Plaid Transactions overview](https://plaid.com/docs/transactions/) — Link initialization, minimized history, token exchange, cursor, and sync flow.
- [Plaid Transactions Sync migration guide](https://plaid.com/docs/transactions/sync-migration/) — complete pagination before persistence and restart from the original cursor on a mutation error.
- [Plaid Transactions API](https://plaid.com/docs/api/products/transactions/) — supported account types, freshness cadence, and update webhook.
- [Plaid Institutions API](https://plaid.com/docs/api/institutions/) — runtime institution, product, country, OAuth, status, and connection-availability fields.
- [Plaid OAuth guide](https://plaid.com/docs/link/oauth/) — OAuth is required for US financial institution connections; Chime App-to-App guidance.
- [Chime external-account linking help](https://help.chime.com/how-do-i-transfer-money-from-another-bank-to-my-chime-ch-95368af1) — Chime's external bank-linking instructions mention Plaid.
- [PayPal Transaction Search](https://developer.paypal.com/api/transaction-search/v1/search-get) — exact reporting scope, 31-day request limit, history and delay, response-field minimization, and balance-affecting filter.
- [PayPal balance reporting](https://developer.paypal.com/api/transaction-search/v1/balances-get) — separate balance scope, timestamps, and delay.
- BHG's earlier [Nov 14 finance research](2026-11-14-provider-integration-research.md) retains its earlier candidate inventory and provenance; this recheck does not rewrite that historical snapshot.
