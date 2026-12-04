# Watch owner-requested assertion review holds

## Scope

This slice lets the owner place one exact accepted assertion on a reversible review hold after comparing two already-imported source snapshots whose bytes differ. The hold is version-bound, records both source IDs and digests, excludes that assertion from invoice draft previews, and remains in the current process session only. It is not a source-impact engine and does not determine whether a claim is false, stale, or unsupported.

## Requirements

- A hold request shall identify the selected baseline, comparison snapshot, assertion, and exact assertion version.
- The store shall verify that both retained source byte sequences still match their recorded lengths and SHA-256 digests, the selected source digests differ, and the accepted assertion directly cites the selected baseline digest.
- The hold shall not be inferred from quote presence, quote absence, source text, model output, or a source-change event. It requires an explicit owner action in the UI.
- The hold shall record the baseline and comparison IDs/digests and the assertion version. A different active snapshot pair for the same assertion version requires release of the current hold first.
- An active hold on the selected assertion version shall block invoice draft preview in the API as well as disable the assertion in the UI evidence selector. Release shall require the exact hold ID, assertion ID/version, and a separate explicit owner confirmation.
- Hold and release requests shall be idempotent when retried with the same exact identities. A release shall not validate semantic support or source authenticity.
- Hold transitions shall append bounded, local hash-linked session history. Holds and events clear when the process exits; no durable-storage claim is made.
- The UI shall show active/released state, the changed comparison digest, and the consequence for invoice previews.
- All fixtures shall be synthetic. No model, connector, provider, OAuth, or external write is called.

## Deferred requirements

- Transitive impact analysis, graph-wide or automatic holds, approval invalidation, semantic support evaluation, durable holds, restart recovery, and recipient look-back remain separate roadmap work.
