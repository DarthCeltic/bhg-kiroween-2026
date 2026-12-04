# Protected PayPal read isolation capability gap

Status: source review only. No PayPal credentials were loaded, no provider request was made, and no draft was created. Provider requests and all six draft-dispatch gates remain disabled or unqualified.

## Current BHG boundary

- `internal/experience/api/security_boundary.go` exposes a descriptive `SecurityBoundaryStatus`. The current packaged service authorizer is explicitly `windows-separate-service-unqualified` with `same_user_process_isolation: component-only`; it is not a typed execution capability.
- `cmd/bhg/runtime.go` composes the Sandbox identity linker with the service-owned credential provider and fixed callback. The normal packaged composition does not pass an isolation qualification into the linker or PayPal client. The current service authorizer is `api.NewUnqualifiedWindowsServiceOwnerActionAuthorizer()`.
- `internal/execution/paypal_credentials.go` constructs provider-backed clients without enabling external requests. `paypalClient.requireExternalRequests` in `internal/execution/paypal_client.go` returns `ErrPayPalLocalIsolationNotQualified` unless the private flag is set. No production constructor sets that flag. The client call path checks this before HTTP transport.
- The dashboard-review receipt producer can persist a digest and normalized facts only after an exact owner action. Its API accepts a digest and confirmation; it does not ingest or verify dashboard artifact bytes. The receipt therefore records a protected local owner attestation about the referenced artifact, not PayPal-origin proof. The composite evaluator remains advisory; the exact selected-invoice GET receipt producer is not wired.

The first missing seam is a typed, execution-owned **read-only PayPal capability** issued by qualified Windows service composition. It must carry verified package/service and same-user-isolation evidence, the current service owner session, exact protected credential/app fingerprint, fixed Sandbox origin, expiry/revocation, and an operation allowlist limited to the owner-consented `GET /v2/invoicing/invoices/{invoice_id}`. The provider client must require this capability for token and read transport; it must not be synthesized from a renderer field, owner-consent checkbox, `SecurityBoundaryStatus` string, or a generic `allowExternalRequests` toggle. The protected service must recheck the capability and exact pending owner action before the GET, then persist only a redacted receipt bound to current dashboard, LIPP, and token-scope history. Create/write authorization remains separate and continues to require all six current receipts and its own consent.

Until that interface and a trusted producer exist, the safe behavior is to stop before credentials/token exchange or invoice GET. The legacy invoice-read probe remains blocked; no reachable read route should be added around this check.

## PayPal-supported account models

For the selected direct first-party Sandbox flow, PayPal documents OAuth client-credentials tokens with `app_id` and granted scopes, plus Invoicing read and read/write permissions. A successful exact invoice GET can evidence read access only. Pair that with the protected LIPP payer/account identity and an owner-reviewed dashboard artifact confirming the exact Business seller, REST app, and Invoicing feature. This is BHG's composite evidence design; it does not create a provider-issued merchant-role token or qualify invoice creation. The separate DRAFT qualification and one-DRAFT walkthrough consent remain required.

PayPal also documents `PayPal-Auth-Assertion` for platforms, marketplaces, and multiparty/partner integrations. It identifies a merchant using the platform client ID (`iss`) and merchant payer ID and requires explicit merchant consent. That is a different account/design choice, not a shortcut for the currently selected direct first-party lane. Do not switch to it without owner selection and PayPal partner eligibility.

## Official PayPal references

- [Making PayPal REST API requests](https://developer.paypal.com/api/make-api-requests/) — first-party is the direct merchant integration; third-party/multiparty calls use `PayPal-Auth-Assertion`, which is for platforms and marketplaces and identifies the merchant.
- [PayPal Invoicing core concepts](https://developer.paypal.com/invoicing/core-concepts/) — OAuth and Invoicing operations; partner integrations use the merchant assertion. A DRAFT stays a draft until it is sent.
- [PayPal REST authentication](https://developer.paypal.com/api/rest/authentication) — token response includes `app_id` and `scope`; these identify app/token authority and do not themselves prove the seller relationship.
- [Log in with PayPal scopes](https://developer.paypal.com/log-in/references/) — `paypalattributes` supplies verified-account status and PayPal account ID/payer ID; identity claims do not authorize REST invoice writes.
- [Invoicing v2 API reference](https://developer.paypal.com/api/invoicing/v2/) — endpoint-specific operation and scope reference. The exact read scope is `https://uri.paypal.com/services/invoicing/invoices/read`; create/update/delete use the documented read/write permission. Keep any broader Core Concepts scope wording discrepancy unresolved rather than widening accepted scope.

## Safe next step

Implement and qualify the protected read-capability interface and service producer first. Then a separately consented, exact-ID GET may create a redacted `ppr` receipt. Until then, the execution assessment must receive no permission receipt and remain `not_qualified`. No migration or source note changes the six draft gates or grants write authority.
