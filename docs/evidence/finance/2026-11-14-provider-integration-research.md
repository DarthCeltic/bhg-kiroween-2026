# Financial provider integration research — 2026-11-14

## Purpose and scope

This note supports the proposed BHG financial-account activity capability. It is current official-documentation research, not a provider connection, account authorization, live API call, product qualification, or proof that the BHG candidate can retain real account data safely.

The inspected source was private candidate `codex/devnet-watch-offline-20261114` at `4e598c614dcb4d7f728c0fcf002b4965deff2876`.

## Provider facts from official sources

### Plaid

- Plaid recommends `/transactions/sync` for new transaction integrations. It returns cursor-based `added`, `modified`, and `removed` changes. The integration must finish pagination before committing the update; on `TRANSACTIONS_SYNC_MUTATION_DURING_PAGINATION`, restart from the first request's cursor rather than retrying only the failed page. Plaid's [Sync migration guide](https://plaid.com/docs/transactions/sync-migration/) describes these rules.
- Plaid's [Transactions integration overview](https://plaid.com/docs/transactions/) says to initialize with an empty cursor for a new Item, store `next_cursor`, and use `has_more` to page. It says an initial sync may return no transactions while data is still loading.
- Plaid currently says it typically checks for new transactions between one and four times per day depending on the institution. `SYNC_UPDATES_AVAILABLE` prompts the client to sync; it is not a live transaction stream. The optional `/transactions/refresh` endpoint can request an extra refresh and is a separately offered add-on. See the [Transactions API reference](https://plaid.com/docs/api/products/transactions/) and [Transactions overview](https://plaid.com/docs/transactions/).
- Plaid identifies account types for Transactions as credit, depository, and loan. It describes transaction amount signs as positive for money leaving the account and negative for money entering it. Institution/product availability and health are runtime-dependent; see the [Institutions API](https://plaid.com/docs/api/institutions/) rather than treating a static coverage page as a connection guarantee.
- Plaid says a pending transaction may be removed when it posts and a new posted transaction may be added with `pending_transaction_id`; the two updates may appear on different pages of the same update. Transactions can also be modified or removed after posting. See [Transaction states](https://plaid.com/docs/transactions/transactions-data/).
- Plaid's [OAuth guide](https://plaid.com/docs/link/oauth/) names Chime as one of the US institutions that supports App-to-App authentication through Plaid. This is a flow/SDK consideration; it does not establish BHG's account-level or product-level availability.

### Chime

- Chime's [external account linking instructions](https://help.chime.com/how-do-i-transfer-money-from-another-bank-to-my-chime-ch-95368af1) say Chime uses Plaid to connect external bank accounts. Its [third-party payment app guidance](https://help.chime.com/can-i-use-my-chime-account-with-third-party-apps-1d922bbb) says apps may connect Chime via Plaid or, depending on the app, by manually entering routing/account numbers or linking a debit card.
- These are Chime consumer-product instructions. They do not document a direct public BHG developer API. The proposed BHG path is therefore Plaid Link with Chime selected where the live Plaid institution/product flow allows it. BHG must not collect Chime credentials itself.

### PayPal

- PayPal's [Transaction Search API](https://developer.paypal.com/api/transaction-search/v1/search-get) exposes `GET /v1/reporting/transactions` with the `https://uri.paypal.com/services/reporting/search/read` scope. The reference says executed transactions may take up to three hours to appear, reports up to the prior three years, and limits a request window to 31 days. Do not present the API as real time.
- PayPal's [Create Draft Invoice endpoint](https://developer.paypal.com/api/invoicing/v2/invoices-create) documents a separate send operation to make a draft payable, with an invoice-management `readwrite` scope. This stays separate from transaction-read permissions.

## BHG candidate inventory

- Existing PayPal specs and source include `.kiro/specs/p0-paypal-execution/`, `.kiro/specs/paypal-scope-readiness-context/`, `docs/PAYPAL-INTEGRATION.md`, `internal/execution/paypal_client.go`, credential and identity/authority code, and reporting/read components. This is substantial implementation, but it is not equivalent to an enabled owner account connection.
- The PayPal transaction-search and balance-read services currently use deterministic synthetic providers. Their receipts report synthetic-only results and no external provider contact. Provider permission and connected-account acceptance remain unqualified. PayPal draft dispatch also remains disabled behind its separate gates.
- No Plaid or Chime adapter, account-link flow, financial account/transaction domain type, sync cursor, token lifecycle, or provider-specific test fixture exists in the inspected candidate. The adaptive cashflow panel is manual, synthetic, USD-cent arithmetic in tab-session storage; it makes no provider request.
- Existing `internal/evidence` and Gmail connector patterns provide source provenance and protected-connector design references, but they do not supply finance transaction semantics or a qualified finance data store.

## BHG decision recorded in the proposed spec

Start with a read-only Plaid Transactions path, including Chime only as a supported Plaid institution; retain PayPal as a separate reporting source; and keep all other services as provider-specific investigations. Do not enable payment initiation, transfer, card funding, invoice sending, payment recording, refund, or account mutation. Do not retain real account data until the protected-storage, same-user isolation, owner authorization, recovery, and deletion gates qualify. The manual cashflow plan remains unchanged and must not treat pending or expected money as cleared funds.

## Evidence limits

No provider Sandbox or production request was made while preparing this note. No Plaid/Chime connection, PayPal token, real account, or personal transaction was accessed. Official docs establish documented API behavior only; product availability, costs/terms, exact Chime access, credential brokerage, and BHG runtime acceptance remain open.
