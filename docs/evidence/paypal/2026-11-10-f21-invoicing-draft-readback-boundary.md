# F21 Invoicing DRAFT create and exact readback boundary

**Reviewed:** 2026-11-10. **Branch/base:** `codex/20261110-a-six-gate-owner-card-6411` at `94e2938eef62300d181718444fe8c56517819d7a`. Static source review plus retained F21 PayPal schema notes; no new web lookup, account/provider access, test, or build. The public Invoices v2 schema `2.12` and source references below were retained in the 2026-11-09 F21 lifecycle audit.

## Operation and permission map

| PayPal operation | Effect and operation-scope reference | BHG/owner boundary |
|---|---|---|
| `GET /v2/invoicing/invoices` | Read/list, paged; schema scope `https://uri.paypal.com/services/invoicing/invoices/read`. | Owner must select the exact business/app and confirm the purpose and query/page bounds. Each page must remain bound to the same app, account, and filters. Current BHG list route instantiates a synthetic service only. |
| `POST /v2/invoicing/search-invoices` | Read-only search despite HTTP `POST`; schema scope `.../invoices/read`. | Owner's exact read consent covers the stated criteria only. A search result is a candidate, not final readback; inspect the exact returned ID with GET. Current BHG route uses deterministic fixtures. |
| `GET /v2/invoicing/invoices/{invoice_id}` | Read exact invoice; schema scope `.../invoices/read`. | Bind ID to the selected app/account and approved purpose. This is the detail read used after create or during reconciliation. Current BHG show route uses deterministic fixtures, not PayPal. |
| `POST /v2/invoicing/invoices` | Write: create one `DRAFT`; schema scope `https://uri.paypal.com/services/invoicing/invoices/readwrite`. PayPal's quick start says create does not send the invoice; send is separate. | The only proposed product write is one separately consented, corrected USD 360 Sandbox DRAFT. All six BHG gates, current seller/app binding, Invoicing feature eligibility, exact payload approval, and installed execution authority remain prerequisites. Existing qualification code is a separate run and can create up to two drafts; it is not this walkthrough. |
| `POST /v2/invoicing/invoices/{invoice_id}/send` | Write and external communication; schema scope `.../invoices/readwrite`. It can send now or schedule later email. | Requires separate exact owner authorization naming recipient and any scheduled send. Outside the one-DRAFT consent and current P0. No normal BHG send path is included in the draft-only walkthrough. |
| `POST /v2/invoicing/invoices/{invoice_id}/payments` | Write to invoice accounting state; records an external/offline payment and can set `PAID` or `PARTIALLY_PAID`. Schema scope `.../invoices/readwrite`. It is not a PayPal capture. | Requires independent evidence of an actual external payment and separate owner approval. It is excluded from P0; draft creation and invoice status must never trigger payment recording. |

The operation-level scope strings are the narrowest candidates recorded in the retained schema. PayPal's quick-start token example and Core Concepts use broader/different invoicing scope strings. Local `hasPayPalScope` also accepts the broader legacy scope and treats `readwrite` as satisfying read. Therefore the local compatibility check is not proof that a selected app received only the least-privilege grant. Preserve this documentation conflict; do not infer account eligibility or widen the proposed one-DRAFT scope. A future owner-authorized token receipt must bind the selected app and exact returned scope set, and the operation-scope discrepancy needs confirmation against the chosen Sandbox app.

## Exact corrected-draft comparison

After the single create returns an invoice ID, the execution ledger's readback path must GET that exact ID and compare it to the frozen, approved payload. The source implementation (`comparePayPalReadback` and the separate qualification comparator) checks:

- exact provider invoice ID and `DRAFT` status;
- merchant/invoicer email, business name, given name, and surname;
- exactly one recipient, with exact email and name;
- invoice number, invoice date, currency, memo, and payment-term type;
- same number and order of line items, with exact name, description, quantity, unit amount/value and currency, and unit of measure;
- provider total and total currency equal the computed sum of the approved lines.

For the demo payload, this means the total must remain exactly **USD 360.00** and every line must match the corrected approval; a total-only match is insufficient. Keep private recipient/business values out of this evidence note. A mismatch is a failed verification, not permission to edit or resend the invoice.

## Ambiguity and recovery

- The current Invoicing references disagree on create idempotency: troubleshooting recommends a stable `PayPal-Request-Id` after a lost reply, but schema 2.12 does not reference that header on invoice create and its retention is not settled. BHG's stricter P0 rule governs: one create attempt only; any lost/ambiguous reply or failure to durably record the create observation becomes durable `UNKNOWN`; no blind create retry.
- Recovery is read-only: search by the frozen unique invoice number and exact recipient/currency/total criteria; only one exact candidate permits a GET by its exact provider ID. Compare every field above and `DRAFT`. Zero matches, multiple matches, wrong account/app, provider denial, GET failure, or mismatch stays unresolved/`UNKNOWN` for owner review. A search miss is not proof that create did not happen.
- `draft_ledger.go` records create observation before exact GET and readback; failure to complete or persist readback is kept `UNKNOWN`. A correct response-only synthetic receipt is not a provider receipt and cannot establish PayPal state.

## Current evidence and owner inputs

The mounted BHG list/search/show handlers in `internal/experience/api/paypal_invoice_read_subhandler.go` construct `NewSyntheticPayPalInvoiceReadService`; they do not open credentials or create a provider client. Their receipts are synthetic. Provider create/GET methods exist in `internal/execution/paypal_client.go`, and the ledger comparison/recovery exists in `internal/execution/draft_ledger.go`, but this review made no calls and does not qualify the app, account, scope, feature, package, or path. There is no real draft or provider readback evidence here.

Still required from Owner before the separately authorized one-DRAFT journey: exact Sandbox business and app; provider-origin app-to-seller/merchant-role evidence and confirmation that direct Invoicing is enabled for that seller; app/package callback binding after package identity; buyer fixture; signer/Hello ceremony; the exact one-DRAFT consent for the corrected USD 360.00 payload. The six execution gates remain closed. The source map does not authorize send, reminder, cancellation, external payment/refund recording, capture, refund, or production use.

## Retained official sources

- [PayPal Invoices v2 index and operation schema](https://developer.paypal.com/api/invoicing/v2/), schema `2.12` as retained by the 2026-11-09 review.
- [Create invoice](https://developer.paypal.com/api/invoicing/v2/invoices-create/) and [show invoice](https://developer.paypal.com/api/invoicing/v2/invoices-get/).
- [Invoicing quick start](https://developer.paypal.com/api/invoicing/) for business-account/Invoicing prerequisites and create-then-send separation.
- [Invoice send](https://developer.paypal.com/api/invoicing/v2/invoices-send/) and [troubleshooting](https://developer.paypal.com/invoicing/troubleshooting/) for sending behavior and the request-ID documentation conflict.
- Retained BHG inventory: `docs/evidence/paypal/2026-11-09-f21-invoicing-v2-lifecycle-detail.md` and `docs/evidence/paypal/2026-11-09-f21-operation-inventory-and-owner-decisions.md`.
