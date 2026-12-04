# Watch snapshot-comparison event routing requirements

## Scope

This slice connects the existing owner-requested, session-only snapshot comparison to the existing local event and wake queue. It creates a metadata-only event after the owner explicitly chooses the changed pair. It does not fetch sources, prove lineage, assess semantic support, calculate graph impact, or execute an agent runtime.

The separate session-only source-version registry and its reference-only `watch.source.changed` notification are specified in `watch-console`; they do not replace this manual comparison and recipient-preview workflow.

## Requirements

- The comparison view shall offer event preparation only when the selected imported snapshots have different bytes.
- Preparation shall place the owner in the Events & Agents workflow with the event kind `source.snapshot_comparison.changed`, source `local.watch`, a deterministic replay ID, a fixed non-identifying subject, and metadata containing only the owner-selected comparison basis, source IDs, SHA-256 digests, byte lengths, and explicit `lineage_verified:false` and `semantic_support_assessed:false` flags.
- The event endpoint shall reconstruct that metadata from the current server-side pair, accept no client-supplied event fields, and reject unchanged or missing pairs. Generic event intake shall reject this event kind.
- The event shall not contain either imported filename, path, source text, quote, extracted assertion value, or model output.
- Preparation shall not create an event or wake. The owner shall preview the current subscription matches and explicitly route the prepared event. The route shall re-evaluate current subscriptions and preserve the existing exact-replay behavior.
- Only profiles that explicitly subscribed to this event kind shall receive wake requests. Existing default subscriptions shall not be broadened.
- Wake requests shall retain an event reference and scoped context digest; they shall not copy the event metadata or source contents. Requests remain queued for a runtime that is not configured.
- The owner-facing workflow shall state that no source text is included, no connector/model/provider is called, and routing does not start an agent.
- Comparison events, bodies, subscriptions, and wake sessions remain in process memory and disappear when the core exits.

## Deferred

Durable source registry and version capture, verified source identity/lineage, semantic support evaluation, graph-wide impact and automatic containment, persistent event delivery, durable subscriptions, live connectors, and a qualified resumable runtime remain separate roadmap work.
