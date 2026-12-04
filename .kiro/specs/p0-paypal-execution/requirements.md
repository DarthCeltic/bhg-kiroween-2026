# P0 PayPal execution requirements

## Scope

This spec adds the PayPal sandbox draft-create path to BHG. It does not authorize invoice sending, reminders, payment recording, refunds, order capture, or use of a live PayPal host. Provider draft creation is a real external side effect and requires all six opt-in gates, an exact owner approval, and durable execution/reconciliation readiness.

## Requirements

### Sandbox adapter

- Provider calls shall be implemented only in `internal/execution`.
- The host shall be fixed to PayPal's sandbox API. Any live environment selection shall fail closed.
- Only draft-create and read-only invoice search/detail operations are in the P0 adapter allowlist. Search is used only for user-confirmed reconciliation of an existing UNKNOWN draft or the separately confirmed synthetic-number permission probe; no other invoice operation is allowed by this spec.
- The unpackaged/Kiro runtime shall not open `.env` or read PayPal credential environment variables. Synthetic HTTP-contract tests may construct in-memory clients with fake credentials and a local test server; they shall not enable external PayPal requests. A production execution broker shall retrieve credentials only from a qualified package-private store inaccessible to unrelated same-user processes. Credentials shall never be logged, added to fixtures, returned by an API, or sent to a model.
- The create request shall bind a deterministic invoice number to a reserved local operation ID and use integer minor-unit money converted to a provider decimal string with a supported currency exponent.
- A provider request ID shall use the reserved local operation ID. Its effect for Invoicing v2 remains unqualified until tested against the sandbox.

### Preview, approval, and dispatch

- Local draft preview shall not contact PayPal.
- A local preview shall bind each invoice line to at least one selected current assertion version, require an explicit owner review choice for each line, and report whether the line's literal amount and currency markers occur together in the linked exact source quote and span. This is a lexical consistency check; it shall not be described as semantic entailment, proof of units or authorization, independent owner identity, or durable approval. A mismatch shall remain visible as a blocker and shall not open any reserve, approval, or provider route.
- Before approval, the UI shall show the exact merchant, recipient, environment, invoice number, currency, line items, quantity, unit amounts, total, and source/assertion versions bound to the operation.
- Approval shall bind the operation type, reserved operation ID, sandbox account identity, exact outbound payload digest, evidence and policy versions, nonce, and expiry.
- Fresh Windows Hello/FIDO verification may establish BHG owner/approver authority for that exact draft only. It does not establish PayPal seller identity, connected-account permission, or merchant-role authority; PayPal-origin seller/app permission remains a separate required gate.
- Before issuing the exact-draft owner challenge, the protected service shall recheck adapter qualification, PayPal seller/app permission, user capability, and a current clean-ledger observation for the selected operation. It must not require the owner-approver or exact-action receipt that the challenge itself creates. After successful verification those two exact-operation receipts are recorded with the owner proof; immediately before any provider request the execution transaction shall still require and verify all six current gates.
- The single-use approval and dispatch decision shall be consumed durably. A database commit failure shall prevent provider network I/O.
- The executor shall revalidate current authority, evidence, conflict/frontier state, account, environment, and payload binding inside the durable entry transaction.
- Pending or failed imported sources shall block draft reservation, approval, and dispatch while they match the operation's evidence scope. A source with project and agreement IDs matches only that exact pair; a source with only a project ID matches every agreement in that project; a source with no project ID blocks every invoice-draft operation until classified. A frontier-query error shall fail closed.
- The PayPal Workbench's current execution-ledger frontier shall list at most 100 pending/failed synthetic sources using metadata only, show their effective project/agreement scope and extraction state, and offer explicit owner-confirmed scope classification without an override or source-text disclosure. Classification appends a versioned event bound to a unique hash-linked history event, preserves the imported row and extraction state, and only narrows which evidence scope is blocked; the failed/pending source continues blocking every matching draft.
- The Workbench may explicitly copy one session Evidence source into the persistent SQLite execution ledger for synthetic rehearsal only. The owner must confirm that its bytes, filename, counterparty hint, and scope identifiers are synthetic; the copy preserves the source ID, verifies the original digest, is idempotent, and never returns source bytes from the API. Pending/failed state in this rehearsal is simulated because the session importer already decodes accepted plain text and has no extraction queue. Only a separately confirmed, hash-linked synthetic completion event clears that simulated state. This is not real-source synchronization or a production extraction queue.
- Preview blocker matching and the durable operation guard shall use the same fail-closed scope rule: an unresolved source with no project blocks every invoice draft; a project-only unresolved source blocks every agreement in that project; a fully scoped source blocks only the exact project/agreement pair; directly cited unresolved source IDs always block. Incomplete selected evidence scope remains blocked by every source whose unrelatedness cannot be established. Frontier read errors or truncation shall never be reported as a clear preview.
- Before listing or classifying frontier rows, and before reserving, approving, or dispatching a draft, execution shall verify the complete history hash chain and every source-scope classification's sequence, supersession link, canonical digest, source digest, and linked history event. Missing, orphaned, or corrupt scope history shall fail closed before classification changes, approval/attempt consumption, or provider I/O.
- This frontier is synthetic-only. An explicit rehearsal action can copy a session Evidence source into the execution ledger with the same ID, but the session importer still decodes accepted text immediately and has no extraction queue. Do not treat simulated pending/failed states as extractor outcomes or permit real-document synchronization/classification. Privacy and storage qualification remain open; durable sources must remain synthetic only.
- No user-controlled URL, HTTP method, provider route, send flag, or payment operation may be added to the outbound request.

### Outcome and reconciliation

- After the durable entry decision, a transport timeout, connection loss, ambiguous server error, malformed create response, or process interruption shall leave a durable `UNKNOWN`/`may_have_sent` state.
- A second create POST shall never be issued automatically after an ambiguous result.
- Reconciliation shall use read-only provider calls. Exact single-match readback verifies only the fields actually compared. Zero matches remain `UNKNOWN`; multiple or mismatching results require owner review.
- The owner shall explicitly confirm reconciliation for one operation from the workbench. BHG may send only that operation's stored invoice number, recipient email, currency, and exact total to the Sandbox invoice-search endpoint, then read one exact match. The current linked Sandbox account fingerprint and invoice-read scope receipt must match the stored operation binding before any provider request.
- The owner may explicitly confirm a separate endpoint-permission check. BHG shall send only one generated synthetic invoice number to the Sandbox search endpoint, request at most one result, and retain only whether the endpoint responded and whether the synthetic number unexpectedly matched. It shall discard invoice fields and shall not use this observation to qualify merchant authority or draft-create permission.
- Reconciliation shall be offered only for an operation and attempt both currently in `unknown`. A `may_have_sent` attempt must first pass startup recovery. No reconciliation path may create, send, update, cancel, delete, mark paid, refund, or otherwise change provider state.
- The API response shall contain only the local operation ID, a bounded outcome (`verified`, `unknown`, or `review_required`), and explicit read-only/no-provider-state-change-attempted flags. It shall not return the provider invoice ID, customer data, canonical payload, or raw provider response.
- Provider response receipt and local operation history shall distinguish owner approval, request entry, provider observation, and readback verification.

### Data and test boundary

- All committed fixtures and test identities shall be synthetic.
- No real personal documents or recipient data shall be imported into a plaintext durable vault.
- Unit tests shall use a synthetic HTTP server and shall verify the allowed method/path, sandbox OAuth flow, request binding headers, amount formatting, safe error classification, and absence of send/payment routes.
- Live sandbox qualification shall record the exact sandbox app/account role, request ID behavior, duplicate invoice-number behavior, search behavior, invoice ID, and readback result without retaining credentials.
- No acceptance case may be marked passed without its retained run result, build identity, and independent oracle.

## Deferred operations

`invoice.send`, `invoice.payment.record`, `invoice.refund.record`, reminders, and `order.capture` require separate requirements, approval envelopes, qualification, UI, and tests. They remain disabled.
