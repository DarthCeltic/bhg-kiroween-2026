# PayPal scope evidence in execution readiness

## Scope

This feature connects the existing locally retained Sandbox app-scope receipt to the read-only execution-readiness panel. It improves blocker context and does not connect a trusted dispatch gate evaluator.

## Requirements

- `GET /api/v1/execution/gates` may read the latest locally retained scope receipt for the currently configured Sandbox app identity.
- The GET route shall not request an OAuth token, contact PayPal, or create a receipt.
- A recorded receipt shall expose only the existing safe fields: invoice-read and draft-create booleans, check time, and local evidence digest. Credentials, token, raw scopes, and credential fingerprint shall not appear.
- Missing credentials, no current-app receipt, ledger quarantine, and local read errors shall remain distinct owner-readable states.
- The provider-permission gate shall remain `not_qualified` regardless of app-scope results. The reason shall continue to state that app scopes do not establish connected merchant identity or account-level authority.
- Provider writes remain disabled and all six gates remain unqualified while trusted evaluators are not connected.
- The UI shall present the saved receipt context with the provider-permission blocker and keep the explicit scope-check action separate.

## Deferred requirements

- Connected merchant identity, account-level permission evidence, trusted runtime gate evaluation, invoice operations, and provider reconciliation require separate qualification work.
