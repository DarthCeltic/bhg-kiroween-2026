# Local Calendar clear in protected Continuity

## Result

The explicit **Clear local calendar files and selections from this tab** action is now covered through Continuity's normal protected-service Workbench. Life Pulse sends the remaining Google Calendar projection, including an empty list when no Google events remain, to the planner in page memory. The planner withdraws the removed local event from Today and Week and leaves its citation as an owner-reviewable withdrawn record. This does not write the owner store or a provider.

The paired model regression uses a separate, independently authored household task with the same display title as the imported event. After cancellation and source disappearance, the task remains on Today and Week while no calendar attendance suggestion is present. Matching title text is not treated as provenance.

## Verification

Guarded serial Node run `7c9f4fbcf05044998b82cdc2040599bc` passed **17/17** across `life-pulse-calendar-planning.test.mjs` and `life-pulse-calendar-planning-ui.test.mjs`. It exercised a higher-sequence revision, partial arrival, cancellation, explicit clear through Life Pulse's actual file controls, withdrawn history, and same-title household-task preservation. The mounted Workbench's mocked protected owner list remained unqualified; all writes, external requests, and provider calls were absent.

Capacity receipt: `<private-build-root>\logs\7c9f4fbcf05044998b82cdc2040599bc.json`. The test files, exact guard receipt, result summary, and hash manifest are also retained at `<private-build-root>\handbacks\2026-11-22-calendar-source-clear-protected-service\v1`. C: free at start was 60.45 GiB, other reservations were 9.00 GiB, the estimated peak was 1.00 GiB, and projected free remained 50.45 GiB against the 50 GiB floor.

The exact runtime planner sources in the candidate overlay match the tested checkout: `LifePulsePanel.tsx` SHA-256 `85D381616D357439EB616EA1DA3B441132F8415A797D0CC8261184D11A187525`; `TodayPlanningPartnerPanel.tsx` SHA-256 `8DC28C1EF844C886E5C34398397848C0C76B0C41F39CC53570098285CB1811A9`. The current private loopback remains `http://127.0.0.1:18979`, executable SHA-256 `624A59284687699FE3B2D62AFE40762F485D26FF793200A130ACBFF7A1013923`. This increment adds regressions only; no runtime source or bundle changed, so no new executable was produced.

During test authoring, two exploratory attempts assumed the Today-only quick-add was present in the Plans view; they failed at harness setup. A later assertion also assumed a matching title was unique and exposed the synthetic weekly pickup row. The final regression checks stable task identity and absence of a calendar item instead; the final guarded result is the 17/17 run above.

This is synthetic UI/model evidence only. It does not establish real Google Calendar consent, protected owner save, installed-service behavior, or real-data qualification.
