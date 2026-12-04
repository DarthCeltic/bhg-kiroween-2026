# First-party PayPal invoice-create authority evidence

Status: source and official-document review only. No Sandbox account, credentials, API request, draft, or provider write was used. `ProviderWritesEnabled` remains false and the six Create gates remain unqualified.

This source-status update supersedes the exact-invoice-GET producer statement in `2026-11-11-protected-paypal-read-isolation-gap.md`: the current source has an owner-selected exact-ID GET producer and history-verified loader. This is source evidence only; it does not qualify installed Windows isolation or establish a live PayPal result.

## What the current execution evidence establishes

The protected permission assessment loads the current dashboard review, LIPP identity, REST app scope receipt, and exact owner-selected invoice GET receipt into `FirstPartyReadBinding` (`internal/execution/paypal_permission_assessment.go`, `internal/execution/paypal_composite_seller_binding.go`, and `internal/execution/paypal_first_party_invoice_read.go`). The dashboard artifact is an owner-reviewed local observation, not a PayPal-issued authority record. LIPP and the OAuth token bind identity and app/scope separately; a successful exact GET records read access to that invoice. Together they are the adopted advisory read-binding design. They do not qualify invoice creation.

The Create permission assessment deliberately passes no `firstPartyMerchantRoleReceipt` to `assessFirstPartyMerchantRoleReceipt`. It records `provider_authority_unverified`; the provider-permission write gate remains closed. The current source has no trusted producer for a PayPal-origin direct-merchant role receipt. Do not infer one from a local owner action, dashboard artifact, payer ID, token `app_id`, scope, or read success.

## What PayPal documents

- REST client-credentials token responses include `app_id`, granted `scope`, and expiry. These identify the REST app/token and its scopes; they do not identify the selected seller as the merchant authorized for a direct integration. [REST authentication](https://developer.paypal.com/api/rest/authentication)
- Invoicing v2 identifies `https://uri.paypal.com/services/invoicing/invoices/read` for invoice reads. Create draft identifies `https://uri.paypal.com/services/invoicing/invoices/readwrite` for create/update/delete. The Create endpoint says the merchant must have a PayPal account in good standing. [List invoices](https://developer.paypal.com/api/invoicing/v2/invoices-list/), [Create draft invoice](https://developer.paypal.com/api/invoicing/v2/invoices-create/)
- The Invoicing quick start requires a Business account with Invoicing enabled. Create returns a DRAFT; sending is a separate endpoint/action. [Invoicing quick start](https://developer.paypal.com/api/invoicing)
- Log in with PayPal's `paypalattributes` scope returns account-verification status and payer ID. The reference does not claim that these fields bind a REST app to the seller or authorize invoice creation. [Log in with PayPal reference](https://developer.paypal.com/log-in/references/)
- PayPal distinguishes direct first-party calls from third-party platform/partner calls. `PayPal-Auth-Assertion` identifies a represented merchant in the platform flow and requires merchant consent; it is not documented as a first-party role receipt or a default workaround. [Making PayPal REST API requests](https://developer.paypal.com/api/make-api-requests/)

The reviewed first-party docs describe credentials, endpoint scopes, account prerequisites, and the invoice lifecycle. They do not document a pre-create endpoint or response that asserts "this direct REST app is authorized to create invoices for this exact seller." This is a documentation review finding, not proof that no private PayPal mechanism exists. A successful read demonstrates read permission only. Do not widen the BHG operation allowlist based on the broad `readwrite` scope.

## Read binding versus Create evidence

The read composite requires the exact Sandbox target to remain current across four independently sourced facts: a protected owner-reviewed dashboard artifact digest binding the selected REST app to the Business seller and Invoicing-enabled setting; a fresh protected LIPP `payer_id` and verified-account receipt matching that seller; a fresh client-credentials token observation whose `app_id` matches the selected app and whose scope includes `invoices/read`; and a successful owner-selected exact-ID invoice GET receipt from that same app/account. This can support a bounded read decision. Dashboard review remains local owner evidence, while LIPP, token metadata, and GET receipts retain their own narrower meanings.

The documented Create contract separately calls for `invoices/readwrite` and an eligible Business account. Since no pre-create direct-role endpoint was found, a separately consented one-shot Sandbox DRAFT followed by exact GET/readback is the available empirical write-capability check. It would show that this app/account could create and read that one exact draft at that time, and that its returned status/payload match the expected DRAFT. It would not create PayPal-issued role evidence, establish enduring or revocation-aware authority, prove future requests are safe, or automatically qualify `provider_permission` or any of the six BHG gates. A trusted producer/evaluator must still adopt the bounded result and currentness policy.

## Owner decision and remaining qualification

Owner's selected direct first-party Sandbox lane remains in effect. The adopted dashboard + LIPP + token + exact-read composite may support the protected read flow, but not Create authority.

**Next owner action:** after the protected package/runtime and exact callback are qualified, and actual seller/app/read receipts are retained, Owner must choose whether to authorize one exact at-most-USD 1 Sandbox DRAFT qualification and its exact-ID readback. Until he does, make no write. The experiment does not itself qualify a gate or enable normal dispatch. It is separate from the corrected USD 360 walkthrough, which requires its own explicit one-DRAFT consent. Adapter qualification may create up to two Sandbox DRAFTs and is a third, separate consent; it must not run under either other consent. No invoice send, payment recording, or production money is part of these actions.

If Owner requires a provider-issued pre-create role record instead of the separately approved draft qualification, the next input is a PayPal-supported source for that exact direct-first-party assertion. The reviewed docs provide none. A partner/platform design would be a different architecture and requires confirmed PayPal partner eligibility plus a separate owner decision; do not switch the selected lane implicitly.
