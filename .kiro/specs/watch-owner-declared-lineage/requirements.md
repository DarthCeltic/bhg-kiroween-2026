# Watch owner-declared source lineage requirements

## Scope

This slice lets the owner record which already-imported source snapshot they believe preceded another. The relation is an owner declaration stored for the current process session. BHG does not infer chronology from filenames, dates, contents, or model output and does not verify source identity or authenticity.

## Requirements

### Owner declaration

- The owner shall select a current imported source and a distinct imported predecessor source.
- The owner shall explicitly confirm a new, replacement, or retraction action before BHG records it.
- A source shall have at most one active predecessor; multiple sources may declare the same predecessor.
- BHG shall reject a self-link, missing source, or link that would create a cycle.
- Repeating the same active declaration shall be idempotent and shall not create another history event.

### Correction history

- Creating, replacing, or retracting an active predecessor shall append a source-lineage event and the existing local hash-linked history event.
- A replacement shall identify the previous predecessor and the event it supersedes. A retraction shall keep the prior predecessor and event reference in the append-only session history.
- A retracted link shall be absent from the current-lineage view while remaining in its event history.
- The session shall cap source-lineage events at 1,000 and refuse further changes after the cap.

### Product and trust boundary

- The Commitments UI shall describe the link as owner-declared and unverified, show the current predecessor and revision, allow replacement/retraction, and require a confirmation checkbox that names the selected source order.
- The loopback API shall validate writes through the existing Host/Origin boundary and strict JSON decoder.
- Source text shall remain untrusted data. The relation shall not create a semantic claim, prove source authenticity, or automatically classify content as a later version.
- The feature shall not invoke a model, connector, or provider, and all source and lineage data shall clear when the core process exits.

## Deferred requirements

- Durable, restart-safe source identity and version registry; verified URL or service adapters; permission scope, cadence, and retention.
- Cryptographically authenticated provenance, cross-device synchronization, graph-wide dependency traversal, source freshness checks, impact holds, approval invalidation, and automatic re-evaluation.
