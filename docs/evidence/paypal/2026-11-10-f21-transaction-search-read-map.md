# F21 Transaction Search read operation map

**Reviewed:** 2026-11-10. **Branch/base:** `codex/20261110-a-six-gate-owner-card-6411` at `b358a4e85e59fc85a33c15746382116be42c1ed4`. Static review of retained official PayPal source notes and local source only; no provider account, token, API call, test, or build was used for this slice.

## Provider operation and permission

| Item | Contract / evidence boundary |
|---|---|
| Named operation | PayPal Transaction Search v1: `GET /v1/reporting/transactions`. The operation is read-only. It is distinct from invoice creation, invoice sending, payment recording, capture, refund, and all other mutations. |
| Permission | Exact scope: `https://uri.paypal.com/services/reporting/search/read`. The retained source matrix identifies the call as Client Credentials. Scope names the API permission; it does not itself prove that the selected REST app is bound to the intended seller/business or that the account has enabled the feature. |
| Query bounds | Required RFC3339 `start_date` and `end_date`, with at most a 31-day window. PayPal search reaches back three years; executed transactions can take up to three hours to appear. `page_size` defaults to 100 and has a maximum of 500; pages are one-based. A provider integration must preserve the identical filter set while paging and retain page/refresh metadata. |
| Results and interpretation | Transaction IDs are not unique. The default `balance_affecting_records_only=Y` and `fields=transaction_info` narrow reporting. `P` means pending; `V` means reversed/refunded. A missing/delayed row is not evidence that a payment was not made, and this read must never create a payment record. |
| Owner's owner action for any future real read | Select the exact Sandbox business and REST app, state the read purpose and bounded time window, and separately consent to this read-only operation. The owner evidence must bind app, seller/account, granted exact scope, token validity, and selected query. An account/app/scope mismatch or denied permission means stop; do not broaden scope or silently switch accounts. No such owner input or provider-origin receipt is present in this slice. |
| Rejection and recovery | Provider `400`: reject/correct the exact query, then obtain a new explicit read. `401`: reauthorize the same selected app and confirm token validity. `403`: stop for exact account/app/scope authorization review. Preserve the failed query digest and outcome. A timeout or missing row remains unknown; recovery is a new read-only search with the same exact filters and documented refresh window, never a write or inferred payment status. |
| Exact readback | Read each provider page for the selected account and exact filters; retain the response time, page totals, refresh metadata, query digest, and redacted result digest. Preserve provider transaction ID only in appropriately protected evidence if needed to identify a specific row; it is not exposed by the current local panel. No readback receipt exists until an authorized real response is obtained. |

Official source used from the retained F21 review: [PayPal Transaction Search v1, list transactions](https://developer.paypal.com/api/transaction-search/v1/search-get). The F21 source matrix records this endpoint and scope as checked on 2026-11-10. No new live documentation lookup was performed for this note.

## Current BHG route (synthetic evidence only)

- The Commitments Workbench mounts `PayPalTransactionSearchPanel` as a read-only activity preview. The panel says “Synthetic demo only,” shows the operation and exact scope, limits the date range to 31 days and results to 25, and requires confirmation of a synthetic-only read.
- The component sends same-origin `POST /api/v1/execution/paypal/transactions/search`. Its API registration constructs `NewSyntheticPayPalTransactionSearchService`; it does not open PayPal configuration or construct a network client. The service calls only `syntheticPayPalTransactionSearchProvider`.
- The synthetic provider is fixed fixture data. Execution filters and redacts output to occurrence time, status, gross amount, and currency. The receipt binds query/result digests, says `deterministic_synthetic_fake`, `synthetic_only=true`, `external_provider_contacted=false`, and `provider_writes_attempted=false`. The receipt is response-only, not durable.
- Current local execution sends page 1 only with a maximum of 25 rows. It does not qualify provider pagination, a live account read, real scope grant, or a durable provider readback. Provider permission is explicitly `not_qualified`.
- The separate reconciliation preview compares a fixed synthetic transaction reference and expectation. Its response-only receipt states `persisted=false`, `automatic_action=none`; missing, ambiguous, or unavailable results remain `UNKNOWN`. This is not merchant reconciliation and cannot record payment.
- The source-mounted UI and retained synthetic tests are not a current browser/package observation. This docs-only review did not run tests or builds and does not upgrade the state to rendered acceptance.

Local source boundaries: `apps/commitments/src/components/PayPalTransactionSearchPanel.tsx`; `apps/commitments/src/Workbench.tsx`; `internal/experience/api/paypal_transaction_search_subhandler.go`; `internal/execution/paypal_transaction_search.go`; `internal/experience/api/paypal_transaction_reconciliation_preview_subhandler.go`; `internal/execution/paypal_transaction_reconciliation_preview.go`.

## Qualification state

**Synthetic:** local search/reconciliation preview only. **Real read:** none. **Qualified write:** none. The read route is not evidence for or authorization of the separately owner-gated one-DRAFT flow. Owner's next read-specific step is to select the exact Sandbox business/app and bounded read purpose/window; a trusted provider-origin app/account binding and granted scope must then be evidenced before any live read is considered.
