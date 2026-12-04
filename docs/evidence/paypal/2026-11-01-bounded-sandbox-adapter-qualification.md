# Bounded PayPal Sandbox adapter qualification

Date: 2026-11-01

Status: qualification-only harness implemented and covered by synthetic tests; not executed against PayPal. BHG has not called a live invoice endpoint.
Scope: qualify the PayPal Sandbox adapter only. This protocol does not qualify dispatch or authorize any production write.

## Purpose and boundary

The adapter's live behavior cannot be established by synthetic HTTP tests alone, while the normal dispatch path correctly requires all six authorization gates. Break that cycle with a separate, single-purpose Sandbox qualification harness in `internal/execution`. The harness gathers adapter evidence without calling the normal dispatcher and cannot set, infer, or satisfy the other five gates. Normal provider dispatch remains disabled before, during, and after the qualification run.

The isolated harness is implemented in `internal/execution` and exposed through a collapsible PayPal Workbench panel. It does not call the normal dispatcher, cannot modify any of the six dispatch gates, and has no send, update, delete, payment, refund, or live-host route. `candidate_pass` means only that this bounded observation sequence completed; it never qualifies the adapter gate. Readiness and run-history routes are local read-only checks. A plan is held in process memory for five minutes and is consumed before the run; the owner must review the exact request body and bind the confirmation to the account reference, identity receipt, callback, payload digest, run ID, and typed phrase.

The UI accepts only addresses matching PayPal's documented generated Sandbox business and personal account formats: `sb-...@business.example.com` and `sb-...@personal.example.com` ([Sandbox accounts](https://developer.paypal.com/sandbox-testing/accounts)). The owner must select actual generated test accounts; format validation alone does not establish that an account exists. BHG generates the fixture names, memo, item, amount, operation ID, and invoice number. The addresses and full payload are returned for review and held only in browser/process memory; they are not written to the qualification receipt or execution ledger.

## Owner and environment prerequisites

- The owner selects the intended PayPal Sandbox merchant, completes the account-identity link, and confirms that the exact loopback callback URL shown by the current BHG build is registered in the PayPal app. Do not guess or reuse a callback from another port or process.
- The current app-scope receipt shows invoice read and invoice manage (`invoices/readwrite`); the separate invoice-read permission probe succeeds. These observations are bound to the active client fingerprint and Sandbox account receipt. They do not qualify merchant authority or normal dispatch.
- The execution ledger integrity check passes and the ledger is not quarantined. The harness uses a fresh, isolated local data root and records the exact code commit, build hash, API contract, and run ID.
- Configuration is explicitly `sandbox`. The HTTP transport accepts only `https://api-m.sandbox.paypal.com` for invoice calls and the documented Sandbox identity host for the owner login flow. It rejects the live host, redirects to another host, and any path outside the allowlist.
- Every BHG-generated fixture field is synthetic. The owner supplies actual generated Sandbox business and buyer account addresses; the preview states that up to two provider-side Sandbox DRAFTs may remain if PayPal does not honor same-key replay as expected. PayPal's documentation says the customer is not notified by draft creation; sending is a separate endpoint and remains prohibited here.
- The owner reviews the exact payload and the read-only evidence to be retained. Credentials, bearer tokens, raw OAuth scopes, merchant or recipient email, and full provider invoice bodies are never logged or retained in the qualification receipt.

If any prerequisite is missing, do not start an invoice request. OAuth, identity, or permission failure ends the run before draft creation.

## Bounded probe sequence

Execute sequentially with an overall two-minute deadline. No automatic retry is allowed for a create request. Read-only search and GET may be retried once on a transient transport error. Stop at the first unexpected response.

| Step | Sandbox call | Bound and expected observation |
| --- | --- | --- |
| 1. Read permission | `POST /v2/invoicing/search-invoices` | Search for one generated, non-existing synthetic invoice number; request at most one result. Persist only outcome, count, status, and response digest. |
| 2. Create | `POST /v2/invoicing/invoices` | Submit exactly one reviewed synthetic draft with a unique 21-character `BHGQ-<16-hex-run-id>` invoice number and a stable `PayPal-Request-Id` bound to the local operation ID. Require the documented HTTP 201 draft response; retain a redacted receipt. |
| 3. Readback | `GET /v2/invoicing/invoices/{invoice_id}` | Fetch only the ID returned in step 2. Compare merchant, recipient, invoice number/date, currency, memo, terms, line items, quantities, unit amounts, total, and DRAFT status with the approved payload; retain field-level match booleans and a canonical response digest, not the response body. |
| 4. Idempotency replay | Repeat the exact step 2 bytes once, with the same request ID | Run only after an unambiguous successful first response. Require the same provider invoice ID. A different ID or unclear response fails adapter qualification. |
| 5. Search | `POST /v2/invoicing/search-invoices` | Search the exact synthetic invoice number and DRAFT status with page size one after the replay. Require exactly one result and verify it resolves to the same ID; otherwise stop for review. |

The successful baseline makes five invoice API calls. With at most one retry on each read-only operation (permission search, GET, and final search), it makes at most eight calls. The replay is a deliberate Sandbox write request used to qualify idempotency; it must never be implemented as a general retry policy.

An ambiguous create (timeout, connection loss, or server error) transitions the operation to `UNKNOWN`. Do one exact read-only search. Zero results remain `UNKNOWN`; multiple results require owner review; a unique result may proceed to GET readback. Do not repeat create or run the idempotency replay after an ambiguous first response. Do not attempt repair with PUT or DELETE.

### Duplicate-number behavior outside this harness

There is no separate duplicate-number experiment in the current harness. The only second create is the deliberate same-key replay in the baseline sequence. Do not add a different-key duplicate-number request to this route; it would require its own spec, visible confirmation, and draft-count bound. The current run caps possible provider-side drafts at two.

## Prohibited behavior and stop conditions

The qualification harness must have no call path for invoice send, reminder, update, delete, payment or refund recording, cancellation, QR generation, webhook registration, or any live PayPal host. Do not change Sandbox app features or account-wide settings during the run.

Abort before a write on account or callback mismatch, missing scope, stale consent, a changed payload, failed ledger integrity, unsupported host/path, non-synthetic data, an unavailable read permission, or an unrecognized response. After a write, any timeout, non-DRAFT status, readback mismatch, duplicate search result, or unexpected provider ID leaves the operation unqualified and requires review. Do not retry a create to make the run pass.

## Evidence and gate decision

Retain an append-only, fsynced, redacted JSONL receipt containing the run and build identities, Sandbox environment, client and account fingerprint references, owner-confirmation reference digest, allowlisted endpoint/method sequence, status codes, result counts, response digests, field comparison results, timing, and stop reason. Do not retain tokens, secrets, raw scopes, full invoice bodies, provider IDs, or account email addresses. The receipt chain detects accidental edits; it is local evidence and is not independently authenticated proof of owner identity or PayPal state. Run history treats an interrupted create intent as `UNKNOWN`, and receipt-integrity failures tell the owner not to repeat the run.

Read-only search and GET operations may each retry once only after recognized transient transport failures. A create is never retried automatically. A `candidate_pass` remains a review artifact; owner adoption and gate qualification are separate future decisions.

The adapter gate may be evaluated from this evidence only if the OAuth/scope preconditions, exact readback, exact search, same-key replay, sandbox-host enforcement, and forbidden-route checks all pass. Any missing or ambiguous result leaves the adapter gate `not_qualified`. A pass qualifies only the observed Sandbox adapter behavior for the recorded build, app/account fingerprints, and fixture. It does not qualify provider permission, approver authority, owner capability, exact operation approval, durable dispatch/reconciliation, or any of the 50 P0 acceptance cases. All six normal-dispatch gates remain closed until their own trusted evaluators and evidence pass.

## Authoritative references checked 2026-11-02

- [PayPal: Create draft invoice](https://developer.paypal.com/api/invoicing/v2/invoices-create/) documents the Sandbox OAuth flow, `invoices/readwrite` scope, draft endpoint, and that sending is a separate step.
- [PayPal: Show invoice details](https://developer.paypal.com/api/invoicing/v2/invoices-get/) documents the invoice read endpoint and `invoices/read` scope.
- [PayPal: Search for invoices](https://developer.paypal.com/api/invoicing/v2/invoices-search-invoices) documents that supplied criteria are combined and that page size is bounded.
- [PayPal: REST request and idempotency guidance](https://developer.paypal.com/api/make-api-requests) recommends `PayPal-Request-Id` for POST/PUT data changes. [PayPal invoice troubleshooting](https://developer.paypal.com/invoicing/troubleshooting) specifically describes using a stable request ID to avoid duplicate invoices on retries. The Sandbox observation is still required for BHG's adapter evidence.
