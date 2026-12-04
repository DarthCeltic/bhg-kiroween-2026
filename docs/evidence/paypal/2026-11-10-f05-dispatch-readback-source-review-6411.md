# F05: PayPal dispatch and readback source review

**Candidate:** `6411a8a6e51d2e4d24715eeceaed5c3d0fff5218`
**Reviewed:** 2026-11-10
**Method:** Static source and retained test review only. Tests were not run. No build, account/API/credential access, provider call, or provider write.

## Findings

| Boundary | Proven in source / retained tests | Remaining gap |
| --- | --- | --- |
| Merchant/account before create | `enterDraft` matches the caller-supplied `accountIdentity` to the operation and matches the immutable approval envelope to that same operation/account. It verifies the approval nonce, payload/evidence/policy, source currentness, and named six-gate set before it commits `may_have_sent`. The PayPal client checks Sandbox origin and the endpoint's required OAuth scope. | This is local operation binding, not a fresh external merchant-role check. `enterDraft` does not re-read current PayPal identity/app/merchant-role receipts. `paypalTokenResponse` retains only token, expiry, and scope; it does not parse the OAuth response's `app_id`. `operation_gate_state` stores gate status/digest/time, not linked gate receipts to re-read. The invoice response model/readback contains no seller account ID. All six current product gates remain closed and ordinary dispatch is not routed from the API/UI. |
| Stale amendment | Before creator invocation, `enterDraft` compares current source/evidence/policy and invalidates a stale approval in the same transaction. The old V1 approval cannot consume a new attempt. | Evidence is synthetic. This does not establish owner authenticator, cross-store source delivery, installed package, or live provider qualification. |
| Create and readback | On the internal path, the client posts only after entry committed; it binds `PayPal-Request-Id` to operation ID, requires a create response with provider ID, `DRAFT`, and exact invoice number, then performs GET on that ID. The comparator checks DRAFT ID/status; invoice number/date/currency/memo/payment term; invoicer email/business/name; one recipient and its name/email; every payload item and calculated total. Monetary strings are compared by exact currency minor units, allowing equivalent decimal formatting. A missing/unavailable readback becomes `UNKNOWN`; a mismatch is recorded as `mismatch`; neither is success. | This proves the current local comparison contract against fake responses, not PayPal behavior or which merchant account owns the returned invoice. Readback cannot close the missing pre-create app-to-seller role gate. |

## Retained test-source evidence (not executed for this review)

- `TestUnprovenPayPalCapabilityCannotEnterExactSixGateDraftPath` (`internal/execution/paypal_first_party_permission_gate_dispatch_test.go`) makes a local owner-attested receipt insufficient, rejects an unconfigured provider-role claim, removes the provider-permission fixture, and asserts no client construction, fake create/readback/search, or attempt occurs. This is the clearest earliest gate failure with the other five represented by synthetic passes.
- `TestPayPalPermissionGateEvaluatorRejectsWrongResolvedTarget` and `TestPayPalPermissionLedgerAssessmentRejectsResolvedTargetMismatch` reject another merchant, another app credential, or a live target. Their evidence and credential provider are synthetic; they do not prove a real PayPal role binding.
- `TestDispatchAfterLinkedAmendmentMakesNoProviderRequests` and `TestSyntheticV1FourHundredApprovalIsRefusedBeforeTransportAfterV2NinetyRateAmendment` assert that the prior synthetic approval is stale and the fake HTTP route receives no request after amendment. `TestSQLCipherAcceptedAmendmentRetainsStaleApprovalAndUnapprovedSuccessorAfterReopen` covers the same stale approval across a synthetic SQLCipher reopen. None was run for this note.
- `TestPayPalReadbackMatchesInvoiceV2ResponseFields` (`internal/execution/readback_test.go`) checks the response fields and equivalent money formatting. `TestDispatchReadbackMismatchIsDurableAndNotVerified` checks durable mismatch status/receipt/history. `TestReconcileUnknownDraftAfterReopenRejectsDuplicateReadbackKey` checks strict duplicate-key rejection during read-only exact search/GET recovery. These remain test-source evidence only.

## Earliest blocker and owner inputs

The earliest current product blocker is reachability: there is no ordinary UI/API dispatch route, readiness sets `ProviderWritesEnabled=false`, and all six gates report `not_qualified`. If the internal ledger path is exercised synthetically, it refuses entry when any named gate is absent; with five synthetic pass fixtures, `provider_permission` is the tested first missing gate. Do not infer a provider operation is ready from an exact approval or correct GET comparison.

Owner has selected the direct first-party lane already. The remaining PayPal owner inputs are the exact Sandbox business seller and REST app, confirmation that Invoicing is enabled, the registered callback after package identity is fixed, and the generated buyer fixture. App credentials must be provisioned only through the execution-owned secret path. Before a future provider create, BHG still needs a trusted PayPal-origin, pre-create app-to-seller/role record and a trusted reader that verifies its current scope, expiry/revocation, and exact account/app binding; the public authority-surface gap is detailed in `2026-11-10-f05-first-party-authority-surface-check.md`. At the installed, signed package Owner must complete Windows Hello/FIDO and give separate consent to the exact corrected one-DRAFT operation. Any adapter qualification run is a distinct consent and may create up to two DRAFTs. Sending and payment recording stay disabled.

## Source references

- `internal/execution/draft_ledger.go` - `dispatchDraft`, `enterDraft`, stale-approval invalidation, one-use attempt entry, and readback sequence.
- `internal/execution/paypal_client.go` - `paypalTokenResponse`, endpoint/scope allowlist, POST create, and GET by invoice ID.
- `internal/execution/readback.go` - exact payload-field comparator and minor-unit amount comparison.
- `internal/execution/paypal_first_party_permission_gate_dispatch_test.go`, `paypal_permission_gate_evaluator_test.go`, `paypal_permission_assessment_service_test.go`, `paypal_amendment_provider_boundary_test.go`, `sqlcipher_amendment_currentness_reopen_windows_test.go`, `readback_test.go`, and `draft_ledger_test.go` - retained synthetic assertions listed above.
- `internal/experience/api/api_routes.go` and `internal/execution/gate_readiness.go` - no ordinary dispatch route and current all-closed readiness.
- `migrations/0001_initial.sql` - gate-summary persistence schema.
