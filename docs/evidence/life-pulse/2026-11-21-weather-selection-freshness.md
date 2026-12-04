# Life Pulse weather selection freshness

**Date:** 2026-11-21<br>
**Candidate:** `a64e453f9fefbd5972db24139e0c72918b168e5a`, dirty integration worktree<br>
**Scope:** Mounted synthetic component test, embedded frontend build, local loopback/API verification, and rendered-browser retest of the updated executable.

## Change

Life Pulse now binds a public forecast to the exact destination label, coordinates, work date, appointment time, and NWS time zone that were selected when the owner requested it. Editing any of those fields withdraws the observation from current use. The observation may remain visible as history with an explicit “not current for this selection” label; outfit advice is suppressed until a fresh forecast matches the new selection. Route text remains in the tab and is not sent to NWS. Other work appointments and household tasks are preserved.

The mounted regression drives a fresh synthetic Washington forecast, changes the destination to Griswold Avenue and its coordinates, and confirms that the old observation is labeled as history and its advice disappears. It also exercises a changed time within the same forecast hour and a destination-time-zone mismatch, while checking that the appointment and unrelated household tasks remain intact.

## Verification

- Mounted Commitments planner tests passed 5/5, including `owner-selected commute keeps route text local and sends only rounded weather coordinates after an explicit click`, in guarded run `571bd994344e428eb60d4dc57d90bf5d`.
- Both embedded frontend apps passed `npm run build` in guarded run `1fc6243096b24fc5945001df2ebf79af`. Vite retained its existing large-chunk advisory and the existing ineffective PayPal invoice dynamic-import advisory.
- The updated core executable is `<private-build-root>\outputs\bhg-nov21-weather-selection-2be8023a493e4b8385420605f0f375eb\bhg-qa.exe`, SHA-256 `350A30D831B3FA966F59D59EBD47E0D0273B198DF73E50C4EFE78B0AA1385DC3`.
- The guarded local QA verifier passed in run `2912bcff2f29492e89e5627402a82de9`: 172 Commitments assets and 7 Continuity assets matched their served lengths and SHA-256 values; provider dispatch was disabled; unavailable sports/TMDB requests made no provider calls; security, Calendar readiness, protected storage, execution, model, MCP, and PayPal action routes failed closed. The verifier explicitly does not provide browser rendering evidence.
- Astra independently rendered that exact executable and SHA-256 in the authorized review chat and passed the stale-context cases: changing the Washington destination to the Bronx withdrew the old outfit advice; moving noon to 12:10 within the same forecast hour also withdrew it and recalculated departure to 11:23; a fresh matching forecast restored advice; and an unrelated household task remained intact. The reviewer used synthetic inputs and did not make a provider write.

## Limits

The timezone mismatch case is a mounted persisted-plan fixture because the current workday card does not expose a separate timezone editor; changing the destination point invalidates the observation before another timezone is fetched. No provider writes or account data were used in the synthetic suite or rendered retest.
