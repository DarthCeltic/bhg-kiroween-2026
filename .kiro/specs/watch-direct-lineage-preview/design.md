# Watch direct lineage preview design

## Runtime shape

`GET /api/v1/sources/{sourceID}/impact-preview` calls the in-memory evidence store under a read lock. The store starts at the requested source, walks current owner-declared successor edges, and returns source-ID paths plus accepted assertions that directly cite the root or a visited descendant. Source contents and quote text are not part of the response.

The preview is bounded to 100 descendants, 64 source IDs per path, and 100 assertion rows. It includes the count on returned paths and explicit truncation flags. Descendant traversal is breadth-first with sorted child IDs; assertion rows are ordered by path length, source ID, predicate, and assertion ID. Truncation means this is an inspection aid and cannot support completeness claims.

## Trust and behavior

The response says its path basis is the current owner-declared predecessor graph and sets `lineage_verified` false. The UI opens the preview only after the owner expands the disclosure and selects the preview action. It shows direct source citations and limitations; it never marks claims stale, places holds, approves a correction, or contacts an agent or provider.

## Verification

Store tests cover branching and multi-hop paths, direct citation selection, exclusion of unrelated sources, omission of source text, read-only behavior, unknown sources, deterministic row caps, descendant truncation, and path-depth truncation. API tests cover local readback, truncation metadata, omitted source text, and no history mutation. The November 1 Kiro live review used synthetic snapshots and assertions and confirmed the descendant paths and direct-reference rows in the rendered UI.
