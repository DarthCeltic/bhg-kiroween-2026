# Watch owner-declared source lineage design

## Runtime shape

The existing in-memory evidence store maintains one current predecessor relation per source, an append-only sequence of declaration events, and the existing hash-linked history. The workbench overview returns the current relations and history. `PUT /api/v1/sources/{sourceID}/lineage` declares or replaces a predecessor; `DELETE` retracts the active relation. Both routes remain in the existing local API boundary and no SQLite schema is added.

## Relation update

1. The owner selects the source being reviewed, chooses another imported source as its predecessor, and confirms the exact relationship in the UI.
2. The store validates both source IDs and walks predecessor links from the selected predecessor. It rejects self-links, missing sources, and paths that would create a cycle.
3. An identical current relation returns its existing record without appending a duplicate event.
4. A new declaration or replacement appends an event with revision, previous predecessor, superseded event ID, and recorded time. The event is added to local hash-linked history.
5. Retraction appends an event that points to the previous relation, then removes the relation from the current view. History is retained in the process session.
6. The 1,000-event cap fails closed. Nothing is fetched, inferred, or sent to a provider.

## Failure and evidence behavior

The UI labels the relationship as the owner's declaration and says BHG did not verify chronology or authenticity. The API returns the current relation and a separate overview includes correction events. Rejected input and cycle errors do not modify current state or history. The session remains in memory; process restart clears both current relations and their events.

## Verification

Store tests cover new, repeated, replacement, branching, cyclic, retracted, missing, and capped relations plus hash-linked history. API tests cover strict local writes, unknown/duplicate fields, cycle refusal, idempotence, and retraction readback. The Commitments build checks the confirmation and status UI. On November 1, Kiro's embedded browser used three synthetic imported snapshots to declare, replace, and retract a predecessor relation; its visible history showed all three versioned events and the unverified/session-only limits.
