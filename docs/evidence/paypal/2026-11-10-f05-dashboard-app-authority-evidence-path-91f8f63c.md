# F05: direct first-party Sandbox app-to-business evidence path

**Reviewed:** 2026-11-10. **Local source:** A branch `91f8f63c1f609253cd39f1be9c631bea31ec7a0c`. **Method:** official PayPal documentation and static local-source review. No account/API access, credentials, tests, builds, provider actions, or writes.

## Clarification to the prior F05 finding

The prior authority review correctly found that the OAuth token and public Invoicing API do not return a pre-create seller-role receipt. Current official setup documentation adds a concrete dashboard evidence path: PayPal's Sandbox Disputes setup tells the developer to create a REST app of type `Merchant` and select the Sandbox business account for that app. This is an owner-reviewable app-to-account setup fact. The page is specific to Disputes setup, however, and does not claim that the selected app is currently authorized for Invoicing or define a signed, machine-readable app-to-merchant receipt.

The general [REST request guide](https://developer.paypal.com/api/make-api-requests/) defines first-party calls as calls on behalf of your own business; the third-party path uses `PayPal-Auth-Assertion` and `PayPal-Partner-Attribution-Id`. PayPal's [REST API setup guide](https://developer.paypal.com/api/get-started/) says the client ID identifies an app and its client-credentials token response includes `app_id`, scope, and expiry. These facts identify the app and granted API scopes, but the token response does not return the Sandbox business account ID.

The current [Sandbox Disputes setup steps](https://developer.paypal.com/platforms/disputes/set-up/) explicitly document selecting a `Merchant` app type and a Sandbox business account at app creation. Treat this as a documented dashboard workflow and a candidate source artifact, not as proof that the app selected for BHG Invoicing is the app bound to Owner's chosen merchant. The [Invoicing quick start](https://developer.paypal.com/api/invoicing) separately requires a business account with Invoicing enabled and says a created DRAFT appears in that Sandbox business account. The [create invoice reference](https://developer.paypal.com/api/invoicing/v2/invoices-create/) says the merchant account must be in good standing and lists the invoice-management scope. No reviewed Invoicing endpoint returns pre-create account-role or current-standing status.

## Smallest Owner-owned evidence packet

Direct first-party remains Owner's selected architecture. The next reviewable packet should bind these facts without exposing secrets:

1. From the PayPal Developer Dashboard in Sandbox, capture the selected REST app's app ID/name, app type, and the exact Sandbox business account selected for it. Include a safe account fingerprint and capture time. Do not capture or share the client secret, account password, or access token.
2. Confirm in the Dashboard that Invoicing is enabled for that same business account. The app/account selected for this evidence must match the account used by the later BHG journey.
3. After package identity is fixed and Owner authorizes execution-only credential provisioning, have the execution plane obtain a fresh OAuth token and retain only a redacted receipt containing environment, returned `app_id`, effective scope list, observed time, `expires_in`/expiry, and non-reversible app/account fingerprints. Never store or display the raw token or secret.
4. Reconcile the dashboard app ID with OAuth `app_id`; reconcile the selected seller with the current BHG account link; verify the exact operation scope with PayPal. On an expiry, revoked credential, changed scope, wrong app/account, or failed account-status check, keep the gate closed.
5. Keep the corrected USD 360 DRAFT consent separate. It is a later one-shot action after the package hash and exact payload are shown; it is not consent to adapter qualification, which can create up to two DRAFTs.

This packet is concrete owner evidence to review. It does not yet qualify the gate: PayPal's public docs do not define a verifiable dashboard export or API that a BHG trusted evaluator can consume to prove current app-to-business role, Invoicing eligibility/standing, and revocation. A screenshot or owner statement alone remains source material, not an automatically trusted execution receipt. If the dashboard cannot expose enough current, reviewable facts, Owner must obtain a PayPal-confirmed evidence method before the direct role can qualify.

## BHG boundary and first blocker

The local first-party role receipt evaluator is an internal candidate contract, not an evidence producer. Its source comment says no trusted producer is connected; the current provider-permission evaluator uses only local history-verified receipts and cannot qualify the provider gate. The current schema stores a gate status, evidence digest, and check time, but no gate-specific receipt reference, source type, app/account binding, evaluator version, expiry, or revocation witness. The six gates remain `not_qualified`; `ProviderWritesEnabled=false`; normal dispatch remains unreachable.

**First hard blocker:** no trusted, connected producer/consumer verifies provider-origin app-to-business role evidence and current Invoicing permission before create. Owner dashboard review narrows the missing artifact, but does not remove the need to define a trusted capture, provenance, expiry/revocation, wrong-account, and scope-check contract.

The previous exact-amendment and lost-reply evidence remains synthetic: stale approval is refused before fake transport, and lost-reply recovery is durable UNKNOWN plus read-only exact search/GET. This source update adds no provider qualification or dispatch behavior.

## Sources

- [Making PayPal REST API requests](https://developer.paypal.com/api/make-api-requests/) - first-party versus third-party call definitions and partner headers.
- [Get started with PayPal REST APIs](https://developer.paypal.com/api/get-started/) - client ID/app identity, OAuth fields, and Sandbox business/personal accounts.
- [Disputes Sandbox setup](https://developer.paypal.com/platforms/disputes/set-up/) - documented Merchant app type and selected Sandbox business account for that integration.
- [Invoicing API quick start](https://developer.paypal.com/api/invoicing) - business account/Invoicing prerequisite and DRAFT creation/visibility.
- [Invoices v2 create operation](https://developer.paypal.com/api/invoicing/v2/invoices-create/) - endpoint scope and merchant-good-standing prerequisite.
- [REST API Authentication](https://developer.paypal.com/api/rest/authentication) - OAuth token sample fields `app_id`, scopes, and `expires_in`.

**Owner action:** Owner has already selected the direct first-party lane. He must identify the exact Sandbox seller and REST app, review the dashboard association and Invoicing feature state, and arrange any later secret provisioning through the approved execution-only path after package identity. No credentials, provider access, one-DRAFT consent, app change, or callback registration is requested or performed here.
