# P0 semantics quality bar

- Date: 2026-11-01
- Status: owner-directed design bar; this document does not adopt row mappings, oracle text, test names, or manifest changes.

## Owner direction

Owner directed that P0 semantics meet the strongest applicable industry practice for the problem being tested. Apply this bar across the existing P0 cases and the newly included MCP surface. Use engineering judgment for routine specification choices; return only material product or risk tradeoffs that cannot be settled from applicable authoritative sources.

## Required contract for every P0 case

Each case must identify:

1. The actor, authority, consent, source and build identities, and relevant trust boundary.
2. Exact input domain, preconditions, state transition, ordering, time semantics, and observable output.
3. Expected behavior for malformed, ambiguous, conflicting, stale, duplicated, replayed, cancelled, partially completed, and unavailable inputs where applicable.
4. Every permitted side effect and every prohibited side effect, including provider calls, persistence, model egress, and changes to approval or dispatch state.
5. The authoritative source for the contract: standard or protocol name, exact version and clause; or the first-party provider/platform documentation and API version. Record the checked date and any conflict between sources.
6. An independent oracle that does not reuse the implementation's decision logic, plus positive, boundary, adversarial, and failure-injection tests appropriate to the claim.
7. A narrow evidence claim. A passing test establishes only the behavior exercised on the pinned build and fixture; it does not establish certification or general industry compliance.

Where no applicable standard exists, write the invariant explicitly, explain the engineering rationale, and test it independently. A model's prose or tool description is never an oracle or authority source.

## Reference baselines

- **Web/API security:** use the applicable requirements from [OWASP ASVS 5.0.0](https://asvs.owasp.org/) as a traceable verification baseline. Record applicability per requirement; do not claim ASVS certification from a subset.
- **Secure development and release:** map relevant practices from [NIST SP 800-218 SSDF 1.1](https://csrc.nist.gov/pubs/sp/800/218/final) into design review, dependency provenance, build protection, testing, and vulnerability response.
- **Encryption and key lifecycle:** use the [OWASP Cryptographic Storage](https://cheatsheetseries.owasp.org/cheatsheets/Cryptographic_Storage_Cheat_Sheet.html) and [Key Management](https://cheatsheetseries.owasp.org/cheatsheets/Key_Management_Cheat_Sheet.html) guidance with a threat model and qualified platform key protection.
- **Sanitization claims:** consult [NIST SP 800-88 Rev. 2](https://csrc.nist.gov/pubs/sp/800/88/r2/final) for media sanitization. It does not by itself prove application-level deletion from databases, backups, projections, or restored copies.
- **MCP:** target the [2026-07-28 MCP specification](https://modelcontextprotocol.io/specification/2026-07-28) and its [tools](https://modelcontextprotocol.io/specification/2026-07-28/server/tools) and [authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization) requirements unless a later stable version is reviewed and pinned. Preserve MCP's explicit user-consent and tool-visibility expectations. The MCP tool path must call the same BHG authority and execution gates as the UI; it cannot mint approval or bypass the user.
- **PayPal:** pin the current [Invoicing API](https://developer.paypal.com/platforms/invoicing/integrate) and [REST request/idempotency behavior](https://developer.paypal.com/api/rest/requests/) for each operation. If PayPal documents a narrower idempotency retention period or does not support an endpoint header, BHG must model that limit instead of claiming exactly-once execution.

## MCP inclusion in P0

The owner rejected the proposed MCP exclusion. Add MCP cases in a new versioned P0 candidate; do not rewrite `fixtures/p0-manifest.json` or infer that the existing 50 cases cover MCP. Draft cases must cover at least:

- protocol-version and transport conformance, bounded parsing, unknown/duplicate authority fields, and deterministic capability/tool discovery;
- exact tool identity, schema validation, caller/source scope, and rejection of undeclared tools or arguments;
- visible user consent and denial before every tool invocation that reads protected context or changes state;
- exact-action approval, one-use/replay resistance, expiry, cancellation, and amendment invalidation for any operation that can reach execution;
- untrusted tool descriptions and outputs, prompt-injection content, malformed results, and no promotion of model/tool text into accepted evidence;
- no independent credentials, provider-write route, or authority inside the MCP adapter; draft-create remains behind the same six gates, while invoice send and payment recording remain excluded from P0;
- transport failure, retry, duplicate request, and partial-result behavior without duplicate effects or false success.

The protocol's stateless request model is compatible with BHG's separately scoped stateful application context: any BHG context handle must be explicit, purpose-bound, integrity-protected, expiring, and unable to carry authority across purposes.

## Adoption boundary

Use this quality bar to revise the semantic drafts and create the MCP candidate cases. Owner's earlier adoption of requirement index v0.6 and the current 50-row P0 manifest remain intact. Before any mapped-suite run, publish a versioned packet with the row-to-requirement mapping, independent oracle, named test, source/version references, and digest; obtain owner adoption of that packet. Keep all existing statuses `NOT_TESTED` until retained execution evidence exists.
