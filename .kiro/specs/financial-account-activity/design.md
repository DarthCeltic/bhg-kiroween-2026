# Financial account activity design

## Provider roles

| Source | Intended role | Current candidate state | Boundary |
| --- | --- | --- | --- |
| Plaid Transactions | Link selected bank, card, and loan accounts; retrieve activity through cursor sync | No adapter, account type, or connection flow exists | Transactions read only; no Transfer, Auth, or payment-initiation scope in the first milestone |
| Chime | Institution selection within Plaid where current coverage and OAuth flow support it | No direct Chime adapter; Chime's consumer documentation describes Plaid-based linking | Do not promise availability until the live Plaid institution/product result and a synthetic Sandbox flow agree |
| PayPal | Merchant-side balance and reporting activity through PayPal's APIs | Extensive code/spec coverage; transaction search and balance read constructors are synthetic-only in this candidate | Keep transaction reporting permission separate from invoice draft create permission and from every later write |
| Other providers | Candidate sources such as Cash App, Venmo, payroll, or card networks | Roadmap/investigation only | Require provider-specific official API, consent, product, scope, and operating terms before adding a connector |

## Runtime boundary

The experience layer starts an owner-visible connection flow and receives a short-lived Link token from BHG. The execution plane creates Link tokens, exchanges public tokens, stores provider secrets, performs provider reads, verifies webhook signatures, advances sync cursors, and emits redacted receipts. It obtains credentials only from the qualified protected store. No provider secret, access token, raw transaction body, or account identifier enters the general browser state, model context, or logs.

The current candidate does not meet the storage and same-user isolation requirements for real personal finance data. Therefore, production connection routes remain unavailable until F01/F02/F13 and the relevant provider credential boundary pass. The first code work before that boundary may be synthetic-only conformance and UI state review; it must not accept credentials or call provider endpoints.

## Plaid transaction sync

1. Link requests only the minimum selected product and an owner-reviewed history window. The initial cursor is empty; do not use the migration-only `now` cursor for a new Item.
2. Store the original cursor before paging. Accumulate every page of `added`, `modified`, and `removed` changes in a bounded temporary batch.
3. If Plaid returns `TRANSACTIONS_SYNC_MUTATION_DURING_PAGINATION`, discard the incomplete batch and restart from the original cursor. Persist the resulting records and next cursor atomically only after `has_more` is false.
4. Apply change sets idempotently by provider Item and transaction identity. Retain version history and tombstones. A posted transaction may replace a pending ID; preserve Plaid's `pending_transaction_id` relationship and do not double count the pair.
5. Use `SYNC_UPDATES_AVAILABLE` as a hint to fetch authoritative changes. Show provider `last_successful_update` separately from BHG's fetch time. Do not label periodic bank data as real time; an on-demand refresh is a separate product/cost decision.

## Normalized model and cashflow use

The provider adapter maps source records into a typed financial activity record with explicit provider and account binding, transaction identity, signed amount, currency, status, both authorization and posted dates when supplied, observed time, and source receipt. Provider-specific fields remain in the restricted execution/protected evidence boundary; the general app receives only fields the owner selected for review.

Plaid's transaction amount sign convention is preserved at ingress and converted once at the provider boundary. Money arithmetic uses integer minor units and a supported ISO currency exponent. Account balances remain a separate source observation with `current` versus `available`, provider timestamp, and freshness. The manual USD cashflow planner may consume only owner-reviewed USD values in a future milestone. It will not sum unlike currencies, treat a pending deposit as cleared, or silently overwrite a user's plan.

PayPal's reporting activity is a separate feed with its own freshness and status semantics. Its API's reporting lookback and lag must be shown; PayPal's invoice draft, send, payment, refund, and dispute operations must not be inferred from a read permission. BHG's existing P0 draft path stays isolated and sending/payment recording remain unavailable.

## Revocation and deletion

Revoking a connection disables subsequent reads first, then removes the protected token and source/account material according to a qualified deletion journal. The UI reports the token, active store, known backups, and provider-side revocation separately. A provider disconnect acknowledgement does not prove BHG data deletion; a local forget acknowledgement does not prove provider-side access revocation. Until storage and deletion qualification exists, no real connection is admitted.

## First milestones

1. Keep this source-backed provider map and the current manual cashflow slice linked from `.kiro/bhg/index.md`.
2. Implement an offline synthetic contract for Plaid sync pagination, patch application, pending/posted replacement, and redacted receipts. Do not wire external transport yet.
3. Add an account-connection review surface that presents provider, institution, requested product, retention, freshness, pause, and revoke states without suggesting that the synthetic state is a live connection.
4. Qualify protected storage and same-user broker access before adding real tokens or transaction data.
5. Add Plaid Sandbox transport and Chime institution flow behind the execution boundary; then add PayPal reporting transport separately from the existing synthetic read surfaces.
6. Complete independent owner-path UI and failure/recovery acceptance before enabling any production connection.
