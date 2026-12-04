# Watch direct lineage preview requirements

## Scope

This slice gives the owner a read-only view of accepted assertions that directly cite an imported source or a descendant reachable through current owner-declared predecessor links. The links remain unverified process-session data. The preview does not decide whether a source change affects, invalidates, or contradicts an assertion.

## Requirements

- The owner shall request a preview for one existing imported source.
- The service shall follow current predecessor links in the successor direction, using the explicit owner-declared edges only.
- Each returned descendant and assertion reference shall include a source-ID path from the selected root; traversal and ordering shall be deterministic.
- The preview shall list accepted assertions by direct source ID and include their predicate, value, revision, and path. It shall not return imported source text or exact quotes.
- The preview shall be bounded to 100 descendant snapshots, paths of at most 64 source IDs, and 100 assertion references. It shall expose truncation flags and the number of assertion references found on returned paths.
- A preview GET shall not append history or change lineage state.
- An unknown root source shall return not found.
- The Commitments UI shall keep the preview collapsed until requested and explain that the owner-declared path is unverified and does not establish semantic support, actual impact, or a reason to place anything on hold.
- No model, connector, provider, or external write shall be invoked.

## Deferred requirements

- Verified or durable source identity and chronology.
- Semantic support, transitive dependency provenance beyond source-to-assertion citations, impact holds, approval invalidation, and automatic re-evaluation.
- Persistent monitoring, approved fetch adapters, freshness checks, recipient look-back, and scheduler.
