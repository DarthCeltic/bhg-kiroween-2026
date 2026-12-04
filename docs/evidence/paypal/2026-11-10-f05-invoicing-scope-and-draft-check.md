# F05: Invoicing scope and draft behavior check

**Checked:** 2026-11-10 against PayPal's current API v2 pages and the candidate at `6f52cccc`. **Class:** public documentation plus source review; no account/token/API access, no provider request, and no gate change.

## Candidate contract

- `internal/execution/paypal_client.go` maps `POST /v2/invoicing/invoices` (draft create) to `https://uri.paypal.com/services/invoicing/invoices/readwrite`. It maps `GET /v2/invoicing/invoices/{invoice_id}` and `POST /v2/invoicing/search-invoices` to `https://uri.paypal.com/services/invoicing/invoices/read`.
- `hasPayPalScope` also treats `readwrite` as sufficient for a read. It accepts the broad legacy `https://uri.paypal.com/services/invoicing` value for both read and create/manage. The Sandbox scope checker stores only read/manage booleans and a local receipt; it is not evidence of merchant role.
- The create endpoint creates only a draft. The adapter restricts its create request to the invoice collection; send is a separate provider operation. This source review does not establish any live dispatch route or account permission.

## Current PayPal documentation

- [Create draft invoice](https://developer.paypal.com/api/invoicing/v2/invoices-create/) currently documents API v2 `POST /v2/invoicing/invoices`, the exact `.../invoices/readwrite` scope, and the business merchant's good-standing prerequisite. It states that the resource starts as a draft and must be sent separately to become payable.
- [Show invoice details](https://developer.paypal.com/api/invoicing/v2/invoices-get/) documents `GET /v2/invoicing/invoices/{invoice_id}` and exact `.../invoices/read` scope. [List invoices](https://developer.paypal.com/api/invoicing/v2/invoices-list/) uses the same read scope.
- [Invoicing quick start](https://developer.paypal.com/api/invoicing) requires a PayPal Business account with Invoicing enabled and Sandbox credentials. It says a create response is DRAFT and not visible to the customer; [Core Concepts](https://developer.paypal.com/invoicing/core-concepts/) says customers are not notified until the separate send step.
- **Scope discrepancy remains:** endpoint references name the `uri.paypal.com/services/invoicing/invoices/{read,readwrite}` scopes, while Core Concepts also states that `https://api.paypal.com/v1/invoicing:*` grants full invoicing access. This review does not establish that the wildcard is returned for, or usable by, the selected direct Sandbox app. Do not broaden the candidate to accept it without a verified owner-selected app token and PayPal clarification.
- [Invoicing troubleshooting](https://developer.paypal.com/invoicing/troubleshooting) says `invoicer.email_address` must match the Business account associated with the access token. This is a payload/account consistency check, not pre-dispatch proof that the app belongs to the intended merchant.

## Owner's remaining decision/evidence

The direct-first-party design remains selected. Owner must later confirm the exact Sandbox Business seller has Invoicing enabled and is in good standing, then—only through the approved owner flow—verify the selected app's redacted `app_id` and actual returned scopes against the endpoint-specific create/read needs. Do not send or paste any token or secret. If the selected app's grant is shown only as a broad legacy/wildcard scope, ask PayPal to clarify its meaning before treating it as operation permission. Callback and buyer selection, and separate consent for one reviewed USD 360 DRAFT, remain later owner inputs; qualification remains a separate run that may create up to two drafts.

These scope and feature facts do not fill the separate blocker: a trusted PayPal-origin record binding the exact direct Sandbox merchant to the selected app and draft-create role is still absent. Keep all six gates closed and provider writes disabled until that account-specific evidence and a trusted history-verifying reader exist.
