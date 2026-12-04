# Weekly shift and household handoff

## Purpose and boundary

Give an owner a shared Commitments and Continuity view for one recurring weekly work or class shift and a dependent pickup or errand. It is a local planning aid. It does not read a calendar, notify another adult, verify coverage, or provide protected persistence in the current unpackaged preview.

## Requirements

1. The ordinary Commitments and Continuity homes shall show the same editable weekly shift and household handoff in Today and Week.
2. The recurring weekday shall be explicit through the selected workday date. The owner shall edit shift title, start, end, whether the shift ends the next day, handoff label, time, whether the handoff occurs the next day, place, and travel minutes.
3. Shift and travel windows shall use half-open intervals. An event at the exact shift end shall not overlap the shift itself, while a travel window ending at that time may still overlap. An overnight shift or next-day pickup shall use explicit next-day state; no cross-day conflict or alternative shall be inferred without that state.
4. The planner shall show the source and last owner-recorded decision. It shall expose a concrete unresolved conflict in Today and Week, with alternatives only when the proposed result leaves a valid positive-duration shift and a non-overlapping travel window. Each alternative shall state its real-world assumption.
5. The owner shall remain responsible until the owner explicitly records that another adult agreed to the dated pickup occurrence, or accepts a feasible schedule revision. A recorded agreement shall be scoped to that pickup date and shall not carry forward to a later weekly occurrence. A prepared message draft shall never change responsibility. The UI shall identify a recorded agreement as owner-reported and unverified by BHG.
6. A local second-adult draft shall contain only the pickup day, local time, and place, using a neutral pickup description. It shall omit free-text handoff titles and unrelated appointment, career, savings, account, and trip details. It shall not be sent. Changing the recurring day, pickup day, time, or place shall invalidate the draft and clear any coverage that no longer matches.
7. A first owner plan may be accepted when it contains at least one complete, meaningful, valid owner-entered item, including a dated goal, savings target or pay-period entry, workday appointment, household task, valid shift, or valid handoff. A shift and handoff shall remain optional. A blank plan or incomplete handoff alone shall not count as a complete item; any partial handoff shall remain explicitly unresolved and leave responsibility with the owner.
8. Starting an owner plan shall create blank owner-entered fields. Dismissing the synthetic example shall remove its appointment, pickup, trips, and savings values from the current draft. Neither action shall overwrite an accepted plan, previous revision, progress entry, or decision.
9. Existing v1, v2, and v3 tab-session plans shall migrate without changing their appointment, career, savings, trip, handoff, or decision data. New shift/handoff fields shall begin unset for v1/v2; v3 owner-recorded agreements without an exact pickup date shall not carry forward as coverage for future occurrences.
10. The current candidate shall disclose session-only storage. The protected-store path shall reuse the existing revision and receipt boundary when a qualified packaged host is available; it shall fail closed otherwise and shall not claim that the accepted plan survives a closed tab or a return tomorrow.
11. No external calendar, finance provider, model, recipient, messaging service, payment, or execution endpoint shall be contacted by this flow.

## Acceptance examples

- With a 15:00–16:00 shift and a 16:00 pickup, the pickup instant is outside `[15:00, 16:00)`, but the 15-minute travel window `[15:45, 16:00)` overlaps the shift. Offer ending the shift by 15:45 or moving pickup to 16:15, with the required assumptions.
- With a 16:00–20:00 shift and a 16:05 pickup, do not offer ending the shift at 15:50 because that would precede the shift start. Offer only a later pickup at 20:15 when the receiving location can accommodate it.
- With a 22:00–06:00 shift and a next-day 06:00 pickup, both next-day controls are explicit; the shift and pickup touch without direct overlap, while travel `[05:45, 06:00)` on the next day overlaps the shift.
- With a Sunday 22:00–Monday 06:00 shift and a Monday 06:10 pickup, Sunday Today and the week ending Sunday show the shift, while Monday Today and the week starting Monday show the pickup. A recorded agreement for that Monday does not cover the following Monday.
- Preparing a local draft for Monday at 16:00 at the selected place displays only that day, local time, and place. Responsibility remains with the owner until an agreement is explicitly recorded.

## Open qualification

This UI remains tab-session only. Durable return-tomorrow behavior requires the packaged same-user isolation boundary, OS-backed owner verification, a qualified protected store, and a plan-specific write/readback through the existing protected Continuity revision/receipt path. The current `run-local-qa` runtime does not satisfy those gates.
