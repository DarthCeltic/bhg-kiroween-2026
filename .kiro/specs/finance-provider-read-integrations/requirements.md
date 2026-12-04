# Read-only financial provider integrations

## Goal

Bring bank, wallet, and income data into BHG's household planning flow through reviewable, read-only provider connections. Connection readiness must be distinct from a real connection. The current Kiro/unpackaged candidate remains synthetic and manual until its private execution boundary qualifies.

## Requirements

1. BHG shall use Plaid Transactions as the first proposed aggregation path for selected bank, card, and loan accounts. It shall request only Transactions, selected accounts, and the shortest history that serves the reviewed planning task.
2. A Plaid connection shall use Plaid Link for institution authentication. BHG shall exchange the temporary public token in the execution plane and keep the resulting access token and sync cursor out of the browser, model context, logs, fixtures, and exports.
3. A Plaid transaction sync shall process `added`, `modified`, and `removed` events, finish pagination before advancing the saved cursor, and restart the batch from its original cursor if Plaid reports a mutation during pagination. A pending-to-posted replacement shall be reconciled through the provider link when present; it shall not be counted twice.
4. Plaid institution availability, supported product, country, connection state, and OAuth mode shall be checked at connection time. BHG shall not claim an institution is linkable based on a cached coverage page.
5. A Chime account shall be offered through Plaid only if a current runtime institution/product/country/OAuth lookup confirms that exact account can be connected to this BHG application with Transactions. Chime documentation that it uses Plaid for some of its own external-account flows does not establish that Chime itself is available to BHG as an institution. BHG shall not collect Chime credentials or describe a direct Chime developer API unless a separately reviewed official API establishes one.
6. PayPal reporting shall remain a separate source and permission from PayPal Invoicing. Transaction reads shall use `https://uri.paypal.com/services/reporting/search/read`, balance reads shall use `https://uri.paypal.com/services/reporting/balances/read`, and each capability shall be independently reviewed and revocable. A transaction report request shall cover no more than 31 days and request only the transaction-information fields needed for planning.
7. PayPal report freshness shall account for the provider's documented delay; the UI shall not call a report real-time. PayPal read access shall not imply invoice creation, invoice sending, payment recording, refund, payout, or transfer access.
8. Cash App, Venmo, payroll, and other sources without a verified BHG consumer-read adapter shall remain manual or owner-selected local statement sources. Merchant-payment APIs shall not be presented as consumer account feeds.
9. Imported amounts shall retain currency, source account label, provider observation time, BHG retrieval time, transaction state, and source identity sufficient for reconciliation. Pending, expected, unavailable, and posted/cleared values shall remain distinct; only eligible cleared funds can affect current cash.
10. A provider update shall create a proposed BHG plan revision with a visible source and freshness record. It shall not silently replace the accepted plan or create a transfer, invoice, payment, refund, or other external action.
11. A real connection shall remain unavailable until the exact installed build qualifies the execution broker, same-user process isolation, owner verification, protected credential and data storage, encrypted backup/restore, recovery, revocation, and exact-source deletion behavior.
12. The owner shall be able to pause provider reads, disconnect the provider authorization, and erase BHG-held copies and dependent proposals separately. The interface shall state when a BHG deletion does not delete data retained by the provider.
13. Fixtures shall remain synthetic. A Sandbox or mock receipt shall not be described as a real connection, live account, or production qualification.
14. This feature shall not enable payment initiation, ACH transfer, card funding, invoice sending, payment recording, refund, payout, or account mutation.

## Acceptance examples

- Plaid Link is configured for Transactions only and a minimized history window; credentials never enter browser storage.
- A Chime row is offered only if a live Plaid institution lookup confirms the required country and Transactions product.
- PayPal reporting uses the independent search/read or balances/read scope and displays source update time separately from BHG retrieval time.
- Cash App, Venmo, and payroll remain explicit manual/local choices until their exact consumer read access and data lifecycle are reviewed.
- Pausing or disconnecting a source cannot erase provider-held data by implication, and deleting BHG copies cannot be mistaken for revoking the provider authorization.
