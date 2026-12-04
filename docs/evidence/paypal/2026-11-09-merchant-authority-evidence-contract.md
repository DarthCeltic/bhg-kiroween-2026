# PayPal merchant-authority evidence contract

**Prepared:** 2026-11-09

**Status:** Offline owner-decision and engineering checklist. This document is not merchant-role evidence, does not qualify a dispatch gate, and does not authorize a provider call.

## Current boundary

BHG's P0 action is `invoice.draft.create` in Sandbox and requires all six independent execution gates. The current readiness view leaves all six `not_qualified` and `provider_writes_enabled=false`: adapter qualification, provider permission, approver authority, user capability, exact-action approval, and durable reconciliation.

The existing BHG merchant-authority receipt records a fresh, exact **local owner action**. It binds the selected account/app fingerprints, the `invoice.draft.create` permission, identity and app-scope receipts, challenge, timestamps, and history. It does not independently prove PayPal's merchant role. The permission evaluator reads retained local receipts and has no trusted provider-origin merchant-role receipt source. The provider-permission and approver-authority gates are separate obligations.

Relevant code: `internal/execution/paypal_merchant_authority.go`, `internal/execution/qualification_evidence.go`, `internal/execution/paypal_permission_gate_evaluator.go`, and the six-gate readiness contract in `internal/execution/gate_readiness.go`.

## Selected lane and evidence matrix

Owner has selected **direct first-party merchant** for this integration. Do not ask him to choose this again or silently substitute partner mode. The partner path below is only a documented alternative if PayPal cannot provide a verifiable direct-account binding and Owner later chooses to change the architecture.

| Owner's choice | Public PayPal setup fact | Evidence needed for this selected BHG Sandbox integration | Current disposition |
|---|---|---|---|
| **Direct merchant (selected)** | PayPal defines first-party calls as API requests on behalf of your own business. The generic REST quick start says the client ID identifies an app; client credentials obtain an OAuth token whose sample response includes `app_id`, `scope`, and `expires_in`. The invoice API requires a PayPal business account with Invoicing enabled. | Identify the exact BHG Sandbox business seller and REST app by safe references/fingerprints. Obtain a PayPal-origin, independently checkable mapping of that app/client ID to that business account/merchant ID and its current direct-merchant role, Invoicing eligibility, and exact usable invoice-create scope. The reviewed direct-integration docs do not describe a token field or direct read endpoint that returns this mapping. Dashboard selection and owner-provided screenshots can guide review, but are not yet a history-verifiable provider receipt consumed by BHG. | **Blocked:** the provider-origin app-to-merchant mapping and trusted reader are missing. `app_id`, `scope`, OAuth success, `payer_id` from a separate user login, a local approval, or success of the invoice create itself is insufficient as pre-dispatch role evidence. |
| **Partner / third-party merchant (not selected)** | PayPal defines third-party calls as acting for another merchant. The request guide requires `PayPal-Auth-Assertion` to identify the merchant, `PayPal-Partner-Attribution-Id` to identify the platform, and explicit merchant consent. Partner onboarding/invoicing docs define seller onboarding and a partner merchant-integration read/status flow. | This is a different integration contract: approved partner platform/app, PayPal-origin seller onboarding and consent, selected seller ID, exact granted invoice permission, and current status/revocation evidence bound to the partner caller and seller. Do not provide an assertion or credentials in this packet. | **Not selected.** Reopen only if Owner explicitly changes the architecture after reviewing this alternative. |

## What official PayPal records establish

The reviewed official documentation (checked 2026-11-09) supports these claims and limits:

| PayPal-origin datum or record | What it can establish | What it cannot establish for BHG's direct lane |
|---|---|---|
| OAuth client-credentials token response | The client ID/secret pair authenticated an app; the sample response returns `app_id`, granted `scope`, and `expires_in`. A fresh response can be checked against the selected app fingerprint and required operation scope. | The sample response does not include the Sandbox business merchant ID/account ID or say that the app belongs to the selected seller. A scope token is not evidence of merchant role by itself. |
| Current Invoices v2 `Create draft invoice` reference | `POST /v2/invoicing/invoices` creates a DRAFT; the operation reference lists the invoicing `readwrite` scope and says the merchant in the invoice must have a PayPal account in good standing. | This is the create operation itself and cannot be used as pre-authorization evidence; an API success would mean the external draft already exists. It also does not supply the missing pre-call app-to-merchant role mapping. |
| Sandbox Dashboard business-account and app setup | PayPal documents separate Sandbox business (seller) and personal (buyer) accounts and app credential setup. Its Invoicing troubleshooting guide says `invoicer.email_address` must exactly match the PayPal Business account associated with the access token. This gives a concrete wrong-account rejection/binding condition to include in reviewed payload and readback. | The OAuth sample exposes `app_id`, not the associated business-account ID. A request-body email match is not a pre-dispatch proof that the chosen app is mapped to the intended merchant; learning this from a successful create would be too late. A screenshot or typed email is not a BHG-verified PayPal-origin receipt. |
| Log in with PayPal `paypalattributes` claim | A separate user-consented OpenID Connect flow can return a PayPal `payer_id` and account-verification status for the logging-in user. | The docs describe a user account claim, not a business merchant-role assertion or a binding to the client-credentials token's `app_id`, selected Sandbox seller, Invoicing-enabled state, or exact draft-create capability. |
| OAuth expiry/revocation behavior | Token response `expires_in` supports an expiry time. The Invoicing concepts page says tokens expire at about nine hours, there is no refresh token, and PayPal invalidates tokens when client credentials are revoked, scope grants are removed, or merchant account status changes. Obtain/check a fresh token at dispatch and keep the gate closed on expiry or auth failure. | Fresh token validity does not fill in the missing app-to-business account mapping or independently prove merchant role. No published direct-lane role/status receipt reader was found in the public references reviewed; this is a bounded research result, not a claim that no private/support path exists. |
| Partner seller onboarding records (alternative only) | PayPal's partner docs describe explicit seller consent; onboarding completion/status; a PayPal `merchantIdInPayPal`; and a merchant-integration read using partner and seller IDs. The partner-specific Invoicing guide requires `INVOICE_READ_WRITE` and `ACCESS_MERCHANT_INFORMATION`. | These endpoints and records belong to the partner architecture and do not qualify BHG's selected direct first-party lane. The partner Invoicing guide is restricted to select partners and requires onboarding first. |

### Scope-version conflict

The public references reviewed disagree on the invoicing scope string: the current `Create draft invoice` operation reference lists `https://uri.paypal.com/services/invoicing/invoices/readwrite` and describes it as Create/Update/Delete; the REST quick-start token sample shows `https://uri.paypal.com/services/invoicing`; the Invoicing core-concepts page names `https://api.paypal.com/v1/invoicing:*` as full access. These are not interchangeable evidence. Before qualifying the provider-permission gate, capture the exact scope returned for the selected Sandbox REST app and have PayPal/owner confirm which current scope protects this specific `POST`. The BHG operation allowlist must still restrict execution to draft creation even where PayPal grants broader invoice-management scope.

Do not infer the required pre-dispatch merchant binding from a client ID, OAuth token/scopes, OpenID Connect user profile, local Windows Hello/FIDO action, owner attestation, synthetic fixture, or successful request alone. Those can establish other facts, but the reviewed direct-lane references do not show a provider-origin app-to-merchant record that BHG can verify before dispatch. A successful create response arrives after the external draft already exists. PayPal's Identity v1 reference describes `/userinfo` as returning OpenID Connect user-profile claims, not merchant-role evidence.

## Minimum trusted receipt contract for either model

Before BHG can use provider-origin evidence for `provider_permission`, its trusted execution-plane reader must produce a redacted, history-verifiable receipt that binds:

1. **Issuer and provenance:** PayPal-origin source type, authenticated retrieval/verification method, stable evidence reference or digest, and a verifiable source timestamp. An owner-supplied screenshot or statement can guide review but is not automatically a trusted provider receipt.
2. **Exact target:** `environment=sandbox`, merchant/account ID and safe fingerprint, caller/app ID and safe credential fingerprint, selected model (`direct_merchant`), and the exact `invoice.draft.create` capability.
3. **Role and consent:** the provider role/relationship evidence; for partner mode, the identified partner, seller relationship, and explicit seller consent/permission. Bind those facts to the same selected app and seller.
4. **Currentness:** checked/issued time, token expiry, provider-supported current account/app status check, and a revocation/withdrawal mechanism. Stale, missing, unverifiable, contradictory, wrong-account, wrong-app, or revoked evidence stays closed. Token validity alone is not proof of the direct merchant relationship.
5. **Separate local approval:** retain the local owner's fresh exact action and Windows authenticator proof independently. Provider role evidence must not impersonate the BHG owner, and owner approval must not impersonate PayPal.
6. **Privacy:** retain only allowlisted claims, fingerprints, and redacted receipt references. Never retain client secrets, access tokens, passwords, FIDO material, or raw provider responses in this checklist or model-visible state.

The first four fields are required claims for provider authority evidence; the fifth remains a separate BHG approval obligation. The existing `MerchantPermissionEvidence` type contains binding/freshness fields for local evidence, but a new provider-origin source type and trust boundary are still required. Do not relabel `verified_owner_action` as provider evidence.

## Owner's decision packet

The direct-first-party lane is selected. Remaining non-secret evidence and owner actions are:

1. Identify the selected Sandbox business seller and Sandbox REST app with safe references/fingerprints, and provide PayPal-origin evidence that maps the app/client ID to that exact business merchant and current direct role. Do not send a client secret, access token, password, or other credential. Ask PayPal support for a verifiable direct app-to-merchant record if the dashboard/API does not expose one; a screenshot can inform review but does not by itself qualify the gate.
2. Confirm Invoicing is enabled for the selected Sandbox business account. Capture the current token's returned `app_id` and scope only in a redacted, local evidence receipt; do not retain a raw token. Resolve the public scope-string conflict for this exact create endpoint with PayPal or owner evidence.
3. Select the generated Sandbox personal buyer account for the fabricated invoice recipient. The exact email/reference will be bound only after the installed package and draft are reviewed; no password is needed here.
4. After the approved installed package displays its exact callback, confirm that this callback is registered to the selected Sandbox app. No callback/port is assumed by this document.
5. Separately consent to exactly **one** Sandbox DRAFT only after reviewing the package SHA, seller, buyer, invoice number, line items, dates, amount, and currency. This excludes send, payment recording, refund, and production activity. A create request with a lost/ambiguous reply stays durable `UNKNOWN` and must not be blindly retried.
6. Keep qualification consent separate. The existing adapter qualification replay may create **up to two Sandbox DRAFTs**; the one-DRAFT walkthrough consent does not authorize that run.

## Sources and limits

Official PayPal documentation checked 2026-11-09:

- [REST first-party and third-party API requests](https://developer.paypal.com/api/make-api-requests/) - call model, `PayPal-Auth-Assertion`, partner attribution, merchant consent, and request headers.
- [Get started with PayPal REST APIs](https://developer.paypal.com/api/get-started/) - client ID/app identity, OAuth token response fields (`app_id`, scopes, `expires_in`), Sandbox seller/buyer accounts.
- [Create draft invoice (Invoices v2)](https://developer.paypal.com/api/invoicing/v2/invoices-create/) - exact `POST`, current operation scope, DRAFT semantics, and business-account good-standing requirement.
- [Invoicing core concepts](https://developer.paypal.com/invoicing/core-concepts/) - token expiry, no refresh token, invalidation on credential/scope/account-status changes, and the scope string conflicting with the operation reference.
- [Invoicing troubleshooting](https://developer.paypal.com/invoicing/troubleshooting) - invoice `invoicer.email_address` must match the business account associated with the access token; token expiry and app-specific webhook behavior.
- [Log in with PayPal reference](https://developer.paypal.com/log-in/references/) - `payer_id` and verification claims from user-consented OpenID Connect, with no documented client-credentials app binding.
- [Set up a partner account](https://developer.paypal.com/platforms/embedded-integration/set-up-partner-account/) - partner approval, Sandbox platform app, and partner setup.
- [Partner merchant onboarding flows](https://developer.paypal.com/platforms/embedded-integration/merchant-onboarding-flows/) - seller linking and data-sharing consent in embedded partner onboarding.
- [Partner Invoicing integration](https://developer.paypal.com/platforms/invoicing/integrate) - restricted partner invoicing prerequisites, exact invoice permissions, and partner merchant-integration lookup. This is an alternative architecture, not direct-lane evidence.
- [PayPal Identity v1](https://developer.paypal.com/api/identity/v1) - user profile endpoint and standard OpenID Connect claims.
- [PayPal Sandbox testing guide](https://developer.paypal.com/sandbox-testing/overview/) - fictitious Sandbox accounts and isolated testing.

This checklist records public setup facts and the evidence contract still needed. It records Owner's selected model as direct first-party, but does not prove the selected account/app mapping, callback, exact current scope, owner presence, package trust, installed login/storage, or provider qualification. No account, credential, callback, invoice, provider evidence, or provider state was accessed or created while preparing it. Keep all six gates closed pending the independent evidence and runtime work above.
