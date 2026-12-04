# d11c invoice-draft Create route and gate crosswalk

**Reviewed:** 2026-11-10. **Source snapshot:** d11c00fceb5d0b607b0d09a87d77f80233b15f2e. Static source review only. No build, tests, credentials, Sandbox access, or provider request.

## Finding

The current Commitments UI and API do not expose a normal invoice Create or dispatch action. The source contains a fail-closed internal ledger dispatch boundary, but no non-test product caller reaches it. Therefore the requested user journey stops before provider transport. Adding a normal caller is an engineering task blocked on trusted six-gate producers and the still-unqualified installed execution boundary; this note makes no gate or authorization change.

## Route and execution crosswalk

| Stage | Current source boundary | What it proves / stops |
|---|---|---|
| Review and preview | apps/commitments/src/Workbench.tsx:4768, 4852 calls POST /api/v1/execution/drafts/preview. Registration and handler are internal/experience/api/api_routes.go:202 and internal/experience/api/handler.go:1868-2002. | Builds a session preview from selected accepted evidence. It says no approval or PayPal request is created; real/private data reservation remains blocked. |
| Save local review | Workbench :4913 calls POST /api/v1/execution/drafts/reserve; route is api_routes.go:203; handler is handler.go:2004+. | Requires explicit synthetic-only confirmation and matching payload/evidence digests. This is a local review record, not a PayPal draft. |
| Owner proof for exact draft | Routes api_routes.go:208-210; begin/complete handlers internal/experience/api/draft_approval_api.go:33-109, called from Workbench :5011, :5060. | Begin requires exact-action confirmation and returns the reviewed payload/evidence with a fresh owner challenge. Complete rechecks source-scope proofs before recording the operation-specific approval. This local owner proof does not establish seller authority at PayPal. |
| Normal dispatch route | api_routes.go:202-232 registers preview, reserve, approval, result-review, reconcile, scope/identity/capability, and separate qualification routes; it registers no normal dispatch/Create route. Source search finds no non-test caller of Ledger.dispatchDraft or dispatchDraftUsingCommit; the Commitments UI has no dispatch endpoint call. | **First product blocker: no normal product/API caller.** This is not evidence that a user can currently click through to Create. |
| Internal dispatch gate | internal/execution/draft_ledger.go:487-499, 683-871. dispatchDraftUsingCommit calls enterDraft; it calls the supplied creator only after enterDraft commits. | enterDraft re-reads operation, exact approval and owner proof; checks nonce/account/status/expiry; canonical payload, current policy and evidence bindings; current source conflict/frontier and quarantine; and absence of a prior attempt. It then requires the named six gate rows, exact-action approval-envelope digest, and loadCurrentDispatchGateReceiptsTx. In one durable transaction it binds all six receipt hashes to a permitted decision, consumes the one-use approval, writes may_have_sent, and commits before returning the frozen payload. |
| Provider Create and readback | internal/execution/paypal_client.go:229-281; draft_ledger.go:499-525; internal/execution/readback.go:49-107. | Default unpackaged factory returns ErrPayPalLocalIsolationNotQualified. If a qualified creator is later supplied, Create is a POST to /v2/invoicing/invoices with the frozen canonical payload and operation ID as request ID; response must be DRAFT with the expected invoice number. The ledger GETs the exact returned ID and compares the frozen invoice date, currency, memo, payment term, invoicer, sole recipient, line details, quantities, unit amounts, and total. Unresolved create/readback outcomes remain UNKNOWN; a mismatch is not accepted as verified. |

The separate route POST /api/v1/execution/paypal/qualification/runs/{runID} at api_routes.go:232 is not this normal dispatch. Its qualification plan may create up to two Sandbox DRAFTs; its consent/run remains separate from the one corrected-draft walkthrough.

## Six-gate status and first trusted-evidence blocker

ReadDispatchReadiness at internal/execution/gate_readiness.go:202-260 reports ProviderWritesEnabled=false, TrustedEvaluatorsConnected=false, and every system-level gate not_qualified.

| Gate | Required evaluator / evidence type | Current blocker from source |
|---|---|---|
| adapter_qualified | paypal_adapter_qualification_v1 / paypal_sandbox_adapter_qualification | No accepted live evidence for request-ID behavior, duplicate invoice numbers, exact search, and readback. Qualification is a separate consented run. |
| provider_permission | paypal_account_permission_v1 / paypal_connected_account_permission | No trusted provider-origin receipt binding the selected Sandbox REST app, seller account, and current invoice-draft authority. The existing identity/scope evidence alone is insufficient. |
| approver_authority | bhg_approver_authority_v1 / bhg_approver_merchant_authority | No authenticated BHG owner-to-merchant role binding is configured. |
| user_capability | bhg_user_capability_v1 / bhg_user_capability | No active installed account-bound invoice.draft.create grant qualifies the current execution boundary. |
| exact_action_approved | bhg_exact_action_approval_v1 / bhg_exact_action_approval | The route can record proof for one exact local operation; the system-level readiness view has no selected operation and installed owner-path acceptance is unqualified. A corrected payload needs its own fresh approval. |
| durable_reconciliation_ready | bhg_durable_reconciliation_v1 / bhg_durable_reconciliation | Trusted installed-store recovery, quarantine handling, and owner-authorized reconciliation evaluation are absent. |

loadCurrentDispatchGateReceiptsTx (internal/execution/dispatch_gate_receipts.go:219-285) validates the latest six persisted receipts against operation type, environment, account fingerprint, payload, policy, evaluator/evidence type, outcome, freshness, history, revocation and gate projection. It also binds the exact-action receipt to the supplied approval ID. This is receipt validation at the decision boundary; it does not rerun the underlying source evaluators. Synthetic fixture receipts cannot qualify external provider authority.

**First owner/provider-evidence blocker after route design:** the provider_permission receipt producer needs a trusted PayPal-origin seller-to-app and current invoice-draft permission source. Owner's selected direct-first-party lane is retained; his exact Sandbox seller and REST app, Invoicing enablement/authority evidence, callback after package identity, buyer fixture, and separate qualification and one-DRAFT consents remain distinct owner inputs. No identity scope, local owner attestation, or synthetic receipt substitutes for that provider-origin evidence.

## Amendment refusal before transport

enterDraft checks current source evidence and frontier before creating any decision or attempt (draft_ledger.go:735-775). When an accepted amendment makes the frozen basis stale, it commits approval invalidation and returns the stale error at :750-768; dispatchDraftUsingCommit therefore exits before calling creator.createDraftPayload at :499. The regression TestSyntheticV1FourHundredApprovalIsRefusedBeforeTransportAfterV2NinetyRateAmendment in internal/execution/paypal_amendment_provider_boundary_test.go:80-312 defines the synthetic USD 400 V1 approval to USD 90/hour V2 correction / USD 360 draft case: zero fake OAuth/Create/read calls for stale V1, then a new approval ID and exact-action receipt for corrected V2. This is synthetic test-source evidence; it was not run for this review and is not PayPal network evidence.

## Owner/engineering next step

Engineering must add a normal UI/API dispatch caller only after the installed package path and trusted evaluators are qualified; the caller must not expose the nonce or bypass enterDraft. Owner's first provider-side evidence input is the selected Sandbox seller/app authority record described above, followed by package-bound callback and separate run/one-DRAFT choices. Until then the product has review/approval and synthetic evidence paths, but no reachable normal Create action and no provider writes.
