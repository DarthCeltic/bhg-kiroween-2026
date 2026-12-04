# Watch owner-requested assertion review holds design

## Runtime shape

The in-memory `internal/evidence.Store` owns the hold records and versioned held/released events. Same-origin loopback POST routes create and release a hold. The workbench renders the action in source comparison and assertion history, and the draft preview path rejects a selected active-held assertion. No migration, scheduler, connector, model, or provider integration is added.

## Hold transition

1. The owner selects two imported sources and opens the source comparison.
2. For a changed digest pair, the UI presents a per-assertion checkbox and explicit hold button.
3. The API validates strict JSON and delegates to the store, which revalidates both source digests, changed status, assertion acceptance/version, and direct baseline binding under the store lock.
4. The store appends a hold, a versioned event, and a generic session history entry containing a digest of the hold/event material.
5. Draft preview resolves current evidence and rejects an active hold for the selected exact assertion version. The UI also disables that assertion in the evidence selector.
6. Release is a separate per-hold confirmation and route. The store appends a release event and marks that exact hold released. The assertion remains owner-accepted; release does not establish truth or semantic support.

## Limits and failure behavior

The history cap is 1,000 hold transitions. Conflicting active snapshot pairs fail closed. Unknown identities, wrong source binding, stale versions, unchanged pairs, malformed requests, and foreign origins are rejected. The records are in process memory and are not recovered after restart. The hold is a manual owner caution on one assertion version; it does not walk source lineage or affect other assertions, plans, approvals, or recipients.

## Verification

Store tests cover exact binding, changed-source requirement, idempotence, explicit release, re-hold, and rejection cases. API tests cover strict JSON, same-origin enforcement, active-hold preview rejection, post-release local preview, and visible workbench readback. Live Kiro verification uses synthetic snapshots only and inspects the disabled PayPal evidence choice and the explicit hold/release confirmations. Provider calls and OAuth are out of scope.
