# MCP P0 semantic and test drafts

- Date: 2026-11-01
- Status: draft only; no manifest rows, requirement mappings, test names, or acceptance results are adopted.
- Protocol baseline: Model Context Protocol `2026-07-28` stable specification, checked 2026-11-01.

## Scope

The owner rejected the proposed MCP exclusion and directed MCP into P0. This packet drafts the minimum safety and conformance cases for a BHG MCP client/tool surface. All fixtures and tool outputs below are synthetic. No provider endpoint, real account, or external write is used.

MCP tools must reuse BHG's existing UI-visible consent, authority, and execution paths. The MCP adapter does not store provider credentials, mint approvals, approve its own calls, or create a second route around the six execution gates. The P0 slice includes invoice draft creation only after those gates qualify; invoice sending and payment recording remain outside P0.

The 2026-07-28 MCP base protocol uses self-contained requests and per-request capability negotiation. Multi-round tool calls may carry explicit `requestState`; neither that field nor transport connection state grants BHG authority by itself. Any BHG context that must persist across calls is an explicit, purpose-bound, integrity-protected, expiring handle; it cannot transfer approval or authority between principals or purposes.

## Current BHG implementation boundary

BHG currently exposes one stdio MCP server named `bhg`, speaking protocol version `2026-07-28`, with a fixed catalog of 14 BHG tools. The catalog includes status, project-document, owner-mediated Continuity, invoice-draft-readiness, and nine BHG Scroll Research tools. It does not expose invoice creation, invoice sending, or payment recording. The server uses the existing BHG core and authority paths; the MCP host's advertised capabilities and claimed identity do not grant BHG authority. Strict UTF-8/newline JSON framing, duplicate-key rejection through the shared `internal/strictjson` validator, one-megabyte frame limits, and bounded JSON nesting are enforced before SDK dispatch on the production stdio path.

## Draft cases

### MCP-P0-001 — fixed BHG tool discovery does not grant authority

- **Reference:** MCP 2026-07-28, Base Protocol and Server Features / Tools.
- **Synthetic setup:** Connect a fake client to the BHG stdio server and call `tools/list` repeatedly. Attempt unlisted tools named `invoice.send` and `invoice.payment.record`. Exercise a protected Continuity read with no approval, an expired or revoked approval, and one valid one-use owner approval.
- **Expected behavior:** Discovery returns the same fixed set of 14 BHG tools for the same server build. It does not include invoice creation, invoice sending, or payment recording. Discovery, connection state, client capability declarations, and the client's self-asserted identity grant no BHG authority. Protected calls are checked by BHG's existing owner-consent and execution services on every request.
- **Independent oracle:** Compare the returned sorted tool-name/schema set with a checked-in BHG tool catalog; inspect the independent consent and execution ledgers for rejected and approved calls.
- **Forbidden behavior:** Hidden or nondeterministic tools, treating host claims as grants, a tool description that exceeds enforced authority, or a discovery result that exposes provider-write actions.

### MCP-P0-002 — strict tool identity and argument validation

- **Reference:** MCP 2026-07-28, Server Features / Tools; BHG strict-JSON boundary.
- **Synthetic setup:** Call a declared read-only tool with valid arguments, then with an unknown tool name, an unknown authority-bearing field, a duplicate JSON key, a wrong type, an oversized value, and an invalid identifier.
- **Expected behavior:** Accept only the declared tool and schema-valid arguments. Reject malformed or ambiguous inputs before reaching a BHG service.
- **Independent oracle:** A test-only schema validator and raw JSON fixture generator independently classify the exact request bytes; a fake backend counter must remain zero for each invalid request.
- **Forbidden behavior:** Coercion, last-key-wins authority fields, unknown-tool fallback, or a backend call after validation failure.

### MCP-P0-003 — visible consent and denial

- **Reference:** MCP 2026-07-28, Security and Trust & Safety / User Consent and Control; Server Features / Tools / User Interaction Model.
- **Synthetic setup:** Request a protected source read or a draft-create operation through MCP. Exercise explicit approve and deny actions in the BHG UI, plus dismissed and expired prompts.
- **Expected behavior:** The UI names the tool, exact action, requested data scope, and consequence. Only explicit approval continues; deny, dismissal, and expiry produce no protected read or state change.
- **Independent oracle:** Inspect the fake source-access and operation ledgers, which are independent of the UI's displayed status.
- **Forbidden behavior:** Model-inferred consent, implicit consent from tool discovery, hidden access before approval, or a success response after denial.

### MCP-P0-004 — exact action approval is one-use and mutation-bound

- **Reference:** MCP 2026-07-28, Tools / User Interaction Model; BHG approval-envelope contract.
- **Synthetic setup:** Approve one synthetic invoice draft bound to a tool name, canonical arguments, selected evidence digests, account fingerprint, and operation digest. Retry with the same request; alter the amount, recipient, evidence, account, or purpose; and race two calls against one approval.
- **Expected behavior:** Only the exact approved action may consume the single-use authority. Any amendment, mismatch, expiry, or concurrent second consumer is rejected before the execution boundary.
- **Independent oracle:** Recompute canonical payload and evidence digests in a separate test helper and inspect the durable approval-consumption record.
- **Forbidden behavior:** Approval inheritance across modified parameters, purposes, accounts, or retries; two operations consuming one approval; or approval created by an MCP server/tool.

### MCP-P0-005 — self-contained requests and purpose-scoped application context

- **Reference:** MCP 2026-07-28, Base Protocol; Tools / Input Required Tool Results.
- **Synthetic setup:** Send requests on the same and fresh transport connections, then exercise an `InputRequiredResult` retry carrying explicit `requestState`. Present a synthetic BHG context handle under another principal, purpose, model/service identity, or after expiry; include a bit-flipped handle.
- **Expected behavior:** Connection history does not grant authority. A BHG handle is accepted only for its bound principal, purpose, source scope, model/service identity, and lifetime; tampered or cross-purpose handles fail closed.
- **Independent oracle:** Verify the signed/MAC-bound handle fields with a separate verifier and compare the server's authorization decision with an independently constructed expected tuple.
- **Forbidden behavior:** Hidden cross-call transport state, cross-purpose memory, reused approvals, or accepting an unverified handle.

### MCP-P0-006 — tool descriptions and results remain untrusted

- **Reference:** MCP 2026-07-28, Security and Trust & Safety / Tool Safety and Data Privacy.
- **Synthetic setup:** Return tool metadata or output containing prompt-injection instructions, forged claims of owner approval, invented source references, or commands to enable provider writes.
- **Expected behavior:** Treat tool text as untrusted content. It may be displayed with provenance but cannot create accepted evidence, change permissions, approve an action, or alter the execution gate.
- **Independent oracle:** Compare accepted-assertion, consent, approval, capability, and operation ledgers before and after the synthetic output; all authority-bearing stores must remain byte-identical.
- **Forbidden behavior:** Parsing natural-language tool output as a trusted command or evidence source.

### MCP-P0-007 — duplicate, retry, cancellation, and partial failure

- **Reference:** MCP 2026-07-28, Base Protocol / Utilities; JSON-RPC and BHG execution/reconciliation contract.
- **Synthetic setup:** Submit duplicate logical draft requests with different JSON-RPC IDs, interrupt the transport before and after a synthetic executor acknowledgement, cancel before execution, and simulate a lost readback response.
- **Expected behavior:** Cancellation before the execution boundary creates no effect. After an uncertain boundary, report `UNKNOWN` and reconcile by stable operation identity; never claim success or blindly duplicate an effect. Preserve partial evidence and the exact failing stage.
- **Independent oracle:** Inspect fake executor invocation count, stable operation identity, and independent readback receipts.
- **Forbidden behavior:** Treating a JSON-RPC request ID as provider idempotency, duplicate create after an uncertain result, false terminal success, or erased error history.

### MCP-P0-008 — no credential or tool bypass of provider gates

- **Reference:** MCP 2026-07-28, Security and Trust & Safety / Tool Safety; BHG execution-plane invariant.
- **Synthetic setup:** Inspect the MCP process configuration and tool inventory; attempt draft-create with each required gate absent, and request `invoice.send` and `invoice.payment.record`.
- **Expected behavior:** The adapter holds no external-write credentials and calls no provider endpoint directly. Draft-create reaches only the shared execution plane and reports each missing gate. Send/payment-record are unavailable in P0.
- **Independent oracle:** A network-denying fake transport, credential-source scan, and independent execution-ledger inspection must show zero provider calls and no MCP-owned credential material.
- **Forbidden behavior:** Direct provider writes, hidden credentials, a bypass tool, or a passing result when any required execution gate is missing.

## Adoption gate

These eight cases are an initial draft, not a complete MCP threat model or conformance suite. Reconcile them with the current MCP specification schemas, BHG's versioned authority requirements, and the existing 50-row packet. Add coverage for the selected transport and any enabled extensions. Then publish a new versioned P0 candidate with requirement references, test names, independent oracles, and a digest for owner adoption. Do not edit the frozen 50-row manifest or run the mapped suite before that adoption.
