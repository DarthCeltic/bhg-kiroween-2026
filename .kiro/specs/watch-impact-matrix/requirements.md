# Watch potential-impact matrix

## Purpose

Connect an owner-selected changed source pair to the current owner-declared lineage and persisted synthetic Sandbox draft evidence so the owner can see which assertions and saved operations may need review.

This is a bounded review aid. It does not decide semantic impact, validate source authenticity, revoke an approval, place a hold, reevaluate an agent, create a correction, or contact a provider.

## Requirements

1. A changed baseline/comparison pair returns the exact imported source IDs and SHA-256 digests, current owner-declared lineage paths, and bounded references to accepted assertions reachable from that baseline.
2. Persisted operation references are read only from the execution ledger after quarantine and retained history checks. The first implementation includes synthetic Sandbox invoice-draft operations only and joins exact assertion versions to their source IDs and digests.
3. The response omits source text, quote text, assertion values, account identity, recipient data, canonical payloads, provider identifiers, and authorization material.
4. The response states that lineage is owner-declared and unverified, semantic impact was not assessed, the result is proposal-only, and provider writes are disabled.
5. Every bound is reported. Truncated source lineage or operation references must be labeled incomplete; omitted items must never be implied unaffected.
6. An unchanged source pair returns a complete empty potential-impact set without reading the operation ledger.
7. The owner-facing Watch panel lets the owner request and inspect the matrix and navigate to existing draft/result review. It makes no automatic authority or operation change.
8. The API remains owner-verified. Unauthorized callers are rejected before the execution ledger is read.
9. Synthetic integration evidence binds a changed source pair to the exact persisted assertion and completed operation from the positive source-to-result journey.
10. If the selected comparison snapshot is not found in the baseline's owner-declared descendant paths, the matrix is incomplete and states that the snapshots are not connected; truncation must leave that relationship unassessable.

## Acceptance boundary

Passing these requirements qualifies only this read-only synthetic potential-impact slice. Full F20 still requires a durable source registry and lineage, graph-wide artifact coverage, selective reevaluation, stale-approval invalidation at the authoritative boundary, owner-reviewed holds/correction drafts, and later recipient look-back and communication workflows.
