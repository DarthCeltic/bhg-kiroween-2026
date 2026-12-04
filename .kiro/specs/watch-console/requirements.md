# Watch manual-review workspace

## Scope

This slice gathers session-only snapshot review and explicit source-version monitoring into a compact Watch workspace. The registry tracks only snapshots already imported into the current BHG process; it does not add a connector, fetch adapter, scheduler, durable state, model review, semantic support evaluation, or graph-wide impact analysis.

## Requirements

- The Commitments overview shall provide a focused Watch workspace alongside Evidence, Models, PayPal, and Events & Agents.
- The Watch workspace shall list only snapshots already imported by the owner into the current BHG process, with filename, import time, byte length, extraction state, and a truncated digest.
- The owner shall choose a baseline and comparison snapshot and explicitly start the existing read-only comparison.
- The owner may register an already-imported source under an explicit local label and manually add an exact imported version. The registry shall classify versions by byte digest only and remain process-session-only.
- When an active Watch entry receives a new changed digest, BHG shall queue a reference-only `watch.source.changed` event only for profiles that explicitly opted into that event kind. The event shall contain opaque identifiers and digests only; source text, quotes, paths, filenames, and model output are excluded.
- Replaying the current changed version may retry a failed queue notification without rereading source bytes or creating a duplicate version/event. Pausing or revoking the Watch entry shall block new notifications and cancel its queued Watch wakes.
- The result shall show whether the retained bytes differ and aggregate the bounded baseline quote-presence statuses without exposing source text in Watch.
- The result shall explain that exact quote presence is lexical only and provide a direct route to the detailed Evidence review.
- A changed comparison may prepare the existing metadata-only event and recipient preview, but must leave event routing as a separate owner action.
- Counts for owner-declared links, routed comparison events, and active assertion holds shall come from the current workbench overview and remain labeled as session values.
- The workspace shall state that Watch does not fetch URLs, run scheduled/background checks, or persist its source registry; it shall state that source text leaves the current process only through separately authorized model use. Queued Watch wakes remain pending for a runtime that is not configured and never invoke analysis automatically.
- The UI shall remain keyboard-operable and responsive, with named controls and an announced comparison result.

## Deferred

Durable source registry and version capture, approved URL adapters, fetch permissions and retention policy, scheduled freshness checks, verified lineage, semantic change interpretation, graph-wide impact analysis, automatic containment, selective re-evaluation, and recipient correction remain separate roadmap work.
