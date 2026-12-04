# Weekly shift and household handoff design

## Shared plan shape

`apps/shared/today-planning-partner.ts` owns the typed weekly shift and household handoff alongside the existing Today plan. The shared panel is mounted in both Commitments and Continuity, and the dated agenda receives the same draft in either app. The workday date anchors the weekly weekday; a shift may end on the next day, and its handoff may be scheduled on the next day using explicit booleans.

The pure conflict calculation treats the shift as `[start, end)` and the travel buffer as `[pickup - travel, pickup)`. The pickup instant is in conflict with the shift only when it is inside the half-open shift interval. Exact boundary contact has no direct overlap, but the travel buffer can still overlap. A suggested shift-end change must be later than the shift start and no later than the current shift end. A suggested pickup time must remain within the supported same-day/next-day window. Invalid and overnight intervals are never guessed.

## Responsibility and local draft

Owner edits reset a prior coverage record when a schedule change makes it stale. The owner records agreement against the exact dated pickup occurrence; agenda calculations compare that date with each weekly occurrence, so a prior Monday agreement cannot silently cover a later Monday. The only action that transfers the displayed responsibility is an explicit owner record that another adult agreed. This is an owner attestation, not external verification. A message draft is created in component state and contains a neutral pickup request with the exact date, time, and place. It is not sent and does not carry the free-text task title or other plan data.

The card shows source and last decision. Today and Week show the same conflict state; Week also shows the dated shift and handoff rows. Each agenda item is filtered by its own occurrence date. A next-day handoff can therefore appear at the start of a range when its recurring shift began the previous day, while the shift itself stays on its start date. Accepted-plan changes use the existing review/accept/reject and previous-revision flow, leaving unrelated work, career, trip, and savings values intact.

## Sample and migration

The current v4 tab key strictly validates shift/handoff fields, including the exact pickup date covered by an owner-recorded agreement. The v3 key migrates without dropping prior handoff details; its untargeted agreement is retained as history but does not cover a future occurrence. The v2 and v1 keys are read only when newer keys are absent. Migration retains old values and adds empty shift/handoff records with `legacy-unknown` plan origin. It does not assign the synthetic example's shift, pickup, or trip to an old record. The fresh sample offers separate `Start my own plan` and `Dismiss example` actions; both clear the sample from the current draft, while the latter leaves an empty state until the owner starts a plan. The shortcut refuses to replace accepted history or owner decisions.

First acceptance requires one complete meaningful owner-entered planning item, such as a dated long-term goal, savings amount, workday appointment, household task, valid shift, or valid handoff. A work shift and pickup are optional. A blank owner plan remains unaccepted, and a partial handoff is called out as unresolved with owner responsibility retained. The unpackaged preview prompts for invented details because it has no qualified protected store for real personal, school, or financial records.

## Persistence and qualification

The browser candidate continues to use `sessionStorage`; the planning UI does not call the typed household-plan API yet. A separate owner-keyed household table, synthetic-only repository adapter, and packaged broker read/write contract now define the typed v1 plan and readback receipt. Each snapshot reports the latest global store revision separately from the store revision that committed the plan row, so an unrelated store write does not invalidate the plan receipt. The API rejects renderer-supplied owner identity and fails closed when no repository factory is configured.

This contract is not a qualification result. The current unpackaged QA runtime reports `same_user_process_isolation=not_qualified`, `owner_verification=not_qualified`, and `protected_storage=not-qualified`; the SQLCipher candidate still disables real-data import. The planner does not call the general Continuity list route or serialize the broader savings/trip plan into a note. Durable handoff persistence remains unavailable until a qualified packaged broker owns key custody and the installed host passes SQLCipher, same-user isolation, recovery/quarantine, and deletion checks.
