# F05: first-party PayPal authority evidence surface check

**Candidate reviewed:** `6411a8a6e51d2e4d24715eeceaed5c3d0fff5218`
**Reviewed:** 2026-11-10
**Method:** Read current official PayPal developer documentation only. No Sandbox/account/API access, credentials, tests, builds, provider actions, or writes.

## Finding

The reviewed first-party Invoicing and account-identity APIs do not provide a documented pre-create record that proves the selected REST app/user is authorized to create an invoice draft for one exact seller account.

PayPal's OAuth client-credentials response is useful but narrower: the Authentication guide shows `app_id`, granted `scope`, and `expires_in` in its sample token response. This supports app identity, app-granted API scope, and token freshness. It does not include a seller/business account ID or state that this app is associated with the selected seller. The same guide's sample scope is `https://uri.paypal.com/services/invoicing`.

The current Invoices v2 `POST /v2/invoicing/invoices` reference uses the client-credentials flow and lists `https://uri.paypal.com/services/invoicing/invoices/readwrite`, described as managing (create, update, delete) invoices. It creates a DRAFT; a separate send call moves it toward payable status. The reference says the merchant specified in the invoice must have an account in good standing, but it does not describe a preflight endpoint returning the app-to-seller role binding. This scope is broader than BHG's draft-only allowlist, and conflicts with the shorter scope in the Authentication example. The selected account's actual current grant and PayPal's confirmation of the scope protecting this operation remain unobserved.

The Identity v1 `GET /v1/identity/openidconnect/userinfo` returns OpenID Connect profile claims based on scopes for the client ID, with fields such as user ID, `verified_account`, and `account_type`. Log in with PayPal documents `payer_id` and verified-account status as user attributes. These identify/describe the consenting user; the docs do not say these claims prove that the user controls the selected business seller, that the client-credentials `app_id` belongs to that seller, or that the user may create invoices for it. A user's personal or business account identity cannot be substituted for the app-to-seller authority receipt.

PayPal's Invoicing troubleshooting page says `invoicer.email_address` in the request must exactly match the Business account associated with the access token. That is a useful request consistency/rejection check, but it is checked through invoice API behavior and does not give BHG a trusted pre-create authority receipt. A successful invoice create would already have created the external DRAFT and is too late to qualify permission.

## Effect on BHG's F05 gate contract

The OIDC claims can support the linked-account-identity prerequisite: the user-consented identity check can identify a PayPal account and report its verification state. They do not independently close any of the six PayPal execution gates. In particular, `account_type=BUSINESS`, `verified_account=true`, or a `payer_id` does not assert that this user controls the selected seller, that the REST app belongs to that seller, or that the app may create invoices for it. The OIDC authorization/userinfo flow is also distinct from the client-credentials token used by Invoicing.

This distinction matches the current evaluator. `paypal_permission_assessment.go` binds the retained identity to the service-resolved account and credential, checks verification and freshness, and then still requires app-scope and exact local owner-permission evidence. When those prerequisites are present, it calls `assessFirstPartyMerchantRoleReceipt` without a receipt; the role evaluator therefore remains missing. `paypal_permission_gate_evaluator.go` cannot promote owner-attested permission to a qualified provider-permission gate. Separately, `approver_authority` still needs a qualified BHG owner-authenticator-to-merchant binding; PayPal OIDC identity is not Windows Hello/FIDO proof or that binding.

**Decision:** OIDC is identity evidence only. It may support account resolution and a verified-account prerequisite, but the first hard blocker remains a trusted, current PayPal-origin app-to-seller role/permission record for the exact Sandbox account and `invoice.draft.create`, plus an adopted trusted reader/evaluator. No gate changes, OAuth consent, or provider operations were performed.

## Exact missing evidence and Owner input

The first-party lane remains selected; no architecture choice is reopened. The exact missing evidence is a trusted PayPal-origin, current record or supported status mechanism that binds:

1. the selected Sandbox business seller/account ID;
2. the selected REST `app_id`/credential fingerprint;
3. their direct first-party relationship and the seller's current Invoicing eligibility/standing; and
4. the exact effective scope or authority for `invoice.draft.create`, with a documented freshness and revocation/current-status check.

BHG needs a supported way for the execution plane to obtain/verify that record before POST, bind it to account/app/environment, preserve a redacted digest and history reference, and fail closed on expiry, revocation, wrong account/app, insufficient scope, or unverifiable origin. The reviewed public docs do not name a first-party role/status endpoint or a token claim with that seller mapping. This is a bounded finding about the reviewed public developer references, not a claim that PayPal has no private support or dashboard evidence path.

Owner's smallest remaining input is to identify the exact Sandbox business seller and REST app, confirm Invoicing is enabled, and authorize the app credentials to be provisioned through the execution-only secret path after package identity is fixed. The resulting token response can establish current `app_id`/scope/expiry but will not, by itself, close the merchant-role gap. If PayPal cannot provide or confirm a verifiable direct app-to-seller record, changing to a partner/multiparty model is a separate owner architecture decision; do not switch automatically. The documented partner `PayPal-Auth-Assertion` identifies a merchant for third-party calls and requires that merchant's explicit consent, which is a different lane from Owner's selected direct first-party path.

No credentials, token, account identifier, screenshot, callback, or provider receipt was requested or accessed for this review. The six normal write gates remain closed.

## Official PayPal sources

- [REST API Authentication](https://developer.paypal.com/api/rest/authentication) - client-credential token exchange; sample `app_id`, scope and expiry.
- [Create draft invoice (Invoices v2)](https://developer.paypal.com/api/invoicing/v2/invoices-create/) - `POST` path, client-credentials flow, listed scope, DRAFT semantics, and merchant good-standing note.
- [Show user profile details (Identity v1)](https://developer.paypal.com/api/identity/v1/userinfo-get) - OpenID Connect user profile claims and response fields.
- [Log in with PayPal reference](https://developer.paypal.com/log-in/references/) - `payer_id` and account-verification claims for the consenting user.
- [Making PayPal REST API requests](https://developer.paypal.com/api/make-api-requests/) - first-party versus third-party definition and the partner `PayPal-Auth-Assertion` merchant identifier.
- [Invoicing troubleshooting](https://developer.paypal.com/invoicing/troubleshooting) - `invoicer.email_address` must match the Business account associated with the access token; this is not a pre-create role receipt.
