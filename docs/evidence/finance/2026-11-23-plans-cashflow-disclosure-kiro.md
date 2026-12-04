# Plans cashflow disclosure: native Kiro contribution and focused verification

**Date:** 2026-11-23
**Workspace:** `<repo-root>`
**Kiro task:** `Fix BHG TodayPlanningPartnerPanel Cashflow Disclosure`

## Request and contribution

The supervised native Kiro task was asked to correct the Plans navigation label from the ambiguous “Money · cashflow” to “Money · open the 30-day cashflow detail,” make the action open the existing disclosure and focus its summary, keep the detail closed on first render, and add a mounted synthetic regression proving the plan and work date do not change. Kiro edited `apps/shared/TodayPlanningPartnerPanel.tsx` and `apps/commitments/src/components/todayPlanningPartnerPanel.sync.test.mjs`. Its visible response identified the new ref and open/focus helper, the accurate anchor label and click behavior, the disclosure ref, the static-markup assertion, and a mounted test. Kiro did not run commands, tests, builds, or a commit.

Review found that the shared navigation remains mounted in Week while the cashflow disclosure only renders in Today. Codex added a pending-open state that returns the user to Today before opening and focusing the disclosure, and extended the same mounted test to exercise that route. This follow-up is attributed to Codex. Unrelated formatter drift from the Kiro edit was removed.

## Verification

- Guarded focused mounted regression: `cashflow-disclosure-focused-test`, run `38184c88d44d4e9090f2014ec995bd13`, expected C: use 1.0 GiB, projected free 53.93 GiB against the 50 GiB floor. The test passed **1/1** from `apps/commitments`.
- The first invocation, run `49f090370f194eb8a61b3979a1730b6c`, used the repository root as the test working directory and failed before assertions because Vite could not resolve `vite.config.ts`. The corrected invocation from the Commitments app directory passed; this was a working-directory correction, not a product failure.
- Guarded two-app production build: `cashflow-disclosure-two-app-build`, run `92deeb33b311469c8c565550e9ebf00b`, expected C: use 1.5 GiB, projected free 53.42 GiB against the 50 GiB floor. Commitments and Continuity TypeScript checks and Vite builds passed.
- The production build reported existing large-chunk warnings and one ineffective dynamic-import warning in the unrelated PayPal invoice panel; neither failed the build.

The mounted test opens the actual adaptive-budget component from a synthetic, saved tab-session plan. It checks the disclosure starts closed, opens on an ordinary anchor click, focuses the summary, and leaves the planning state and work date unchanged. It then browses Week and confirms that the Money action returns to Today and opens/focuses the same detail.

## Unsaved scenario survives horizon browsing (Codex follow-up)

During Astra's independent V6 same-host browser review, changing the selected purchase to payday raised the synthetic pre-payday low from $25 to $65, but switching from Today to Week unmounted the conditional disclosure and reset the unsaved choice. The shared planner now keeps the cashflow disclosure and its real `AdaptiveBudgetPlannerPanel` mounted while Week is visible, using the native `hidden` state to keep the panel out of sight. Returning to Money in Plans reveals the same in-memory forecast. Navigation still does not write the saved copy; the panel's explicit Save and Reopen actions remain the only storage path.

The mounted regression now uses the real budget component and a synthetic saved $25 baseline. It selects the $65 alternative, verifies the `UNSAVED SCENARIO` state and unchanged saved session value, browses Week and opens Money, then verifies the selected $65 forecast survived. It explicitly reopens the saved $25 plan, saves the $65 alternative, edits again, and confirms Reopen restores the saved $65 value. No network call is allowed by the test.

- Guarded focused UI regressions: run `d2f0863cfd5948eab1aea729930a206f`, expected C: use 1.5 GiB, projected free 52.05 GiB with the 50 GiB floor. The Commitments shared-plan test, Continuity protected-service calendar test, and real-component Money disclosure/budget test each passed **1/1**.
- Guarded production frontend build: run `203b69ff990d41e78484f83ec05ecd99`, expected C: use 1.5 GiB, projected free 51.98 GiB with the 50 GiB floor. Both apps passed TypeScript and Vite production builds. Existing large-chunk warnings and the PayPal panel's ineffective dynamic import remain warnings.
- Full Commitments and Continuity UI suites: run `c596208b01ff4fa4817b6ce84986239f`, expected C: use 2 GiB, projected free 55.64 GiB with the 50 GiB floor. Commitments passed **1,756/1,756** and Continuity passed **81/81**. The test outputs and matching guard receipt are retained in the private V7 handback.
- The focused and full UI checks ran on the pre-commit working tree based on `6b9c420c`; the exact source/test changes were committed as `4feb1082dcd313db15e4c4584bcadca0267c9640` afterward. Astra's browser replay was a separate check of the exact V7 archive and runtime.
- V7 package `BHG-private-two-app-review-v7.zip` has SHA-256 `154f6429d639a0729c873c516c92b1d98e20b7c3e923e856e34592580ee4bf14`; its Windows amd64 runtime has SHA-256 `a3a7d1c075ef9975bd03427b41c521ce0e852e01637df413329b3314deb5e5e1`. The fresh-extraction review server reported source `4feb1082`, `build_modified=false`, session-memory-only evidence, and disabled provider dispatch. Astra independently confirmed in the normal Commitments UI that the unsaved $65 alternative survived Week to next week to Money, keyboard focus returned, and the Nov 16 work date stayed unchanged. Reopen restored saved $25; after saving $65, an unsaved $25 edit followed by Reopen restored $65. This closes the V7 cashflow draft/navigation regression for that exact archive.
- The V7 browser check was same-host and synthetic. This Codex follow-up is separate from Kiro's original navigation fix and does not change Kiro's attribution above.

## Boundaries

The V7 flow now has source, mounted-test, frontend-build, package-integrity, and exact-archive same-host browser evidence. It is still not an installed-app or Windows Hello acceptance, a protected-service save/reopen result, a separate-PC rehearsal, or a live account/provider action. `BHG-Windows-Test` remains off.
