# Continuity Calendar review state and household task entry

## Source change

Withdrawn Calendar citations now keep the source fact (“the cited event is no longer present”) separate from the owner's plan decision. The normal Continuity Plans view labels an unaccepted withdrawal as pending review and labels the same citation as accepted after **Accept source changes**. Attendance remains withdrawn in both states.

The Plans editor now includes a household-task quick-add form inside **Dated household tasks**. It reuses the existing Today task action, creates a standalone household item dated to the current plan work date, and lets the owner adjust its date in the task row. The task and Calendar event remain distinct even when their display titles match.

## Follow-up: direct entry from Today

Continuity's blank Today agenda now exposes **Add a dated household task** when no household task falls in the visible period. Activating it focuses and scrolls to the existing task-entry field in the current workspace; in Today it targets the Today quick-add form, and in Plans it targets the dated-household-task form. The forms use instance-scoped IDs so multiple mounted planning panels do not create duplicate IDs. This adds a discoverable entry from the screen that previously directed the owner elsewhere without an action.

Guarded focused checks on 2026-11-22 passed Continuity **2/2** at run `7310e216473646dbb6c38588d0005b25` and Commitments **9/9** at run `84d3ea221c0547e8a50af10fb6cafdd5`. The Continuity regression activates the blank-agenda action and verifies focus reaches the working Plans field; the Commitments regression clears its synthetic plan, activates the blank-agenda action, and verifies focus reaches its Today task field. Both preserve the existing standalone household-task form and its distinction from Calendar items. The guarded two-app frontend build then completed at run `e31f564a917f4747b98a28dded0ba66c`; it reserved 4 GiB, projected 53.55 GiB free against the 50 GiB floor, and produced fresh embedded app bundles. The runtime has not yet been rebuilt and served for this follow-up, so these results do not establish rendered browser behavior.

## Verification

- Guarded mounted Continuity Workbench/Life Pulse UI test `apps/continuity/src/life-pulse-calendar-planning-ui.test.mjs`: **2/2 passed**, run `bb58a76a64e74a5083231c8b289c1091`, projected C: free **50.41 GiB** against the **50 GiB** floor.
- Guarded local Calendar model test `apps/continuity/src/life-pulse-calendar-planning.test.mjs`: **15/15 passed**, run `d7518f208dee42ecb35b49e330510041`, projected C: free **50.40 GiB** against the **50 GiB** floor.
- The mounted flow creates a same-title household task from Plans, adds and later cancels/clears the Calendar source, checks Today and Week, confirms that only the Calendar row withdraws, and verifies that its retained record changes from pending to accepted after review. The synthetic test made no owner-store writes, provider requests, or external requests.
- A separate Commitments mounted-sync cross-check was not admitted. Its 0.5 GiB dry run (`8b24e61040fe4fc9883c35d4e0639569`) projected C: free at **49.81 GiB**, below the **50 GiB** floor; no test process started.

Guard receipts: `<private-build-root>\logs\bb58a76a64e74a5083231c8b289c1091.json` and `<private-build-root>\logs\d7518f208dee42ecb35b49e330510041.json`.

## Candidate boundary at the initial 2026-11-22 write-up

At the time of the initial write-up, the direct Plans add form and accepted-versus-pending labels had not been bundled. The historical port `18979` was from an earlier source and did not contain those changes. At the first build admission check, C: free was 59.91 GiB with 9 GiB reserved. A 1.5 GiB bundle reservation projected 49.41 GiB, below the configured 50 GiB floor. A later 0.5 GiB dry run projected 49.81 GiB, so the small Commitments cross-check was not admitted then. The v4 fresh-extraction review and its results are recorded below.

This synthetic source-level evidence does not qualify installed storage, Google consent, provider behavior, or a physical-owner flow.

## V4 normal-browser review and exact Week-form submission — 2026-11-23

Independent review of the fresh-extraction v4 ZIP (source `a39ab9e1fca70ac877ce31d13420178f69204d36`, ZIP SHA-256 `a33539cbbc17fa63da2f3ee394cf0fd04ea458925d3125c88cbf4461b5e12d6a`, runtime SHA-256 `2d598bd8bca77a17699f016bb9672081551c8f54f77a2c5eab822ea8e00c55e2`) confirmed the Week form is directly reachable in normal Commitments and Continuity. The reviewer saved one dated household task from each app, saw each in only the browsed week, completed and reopened both, preserved each plan work date, and verified that changing weeks discards an unfinished form.

That review also found a narrower submitted-value issue: a visible date changed through browser fill/autofill could differ from the component's retained React state, and submit used the stale state instead of the date shown in the form. A second source review found React state could also leave the submit button disabled after the date field was cleared and then refilled without another framework event. The shared Week form is now uncontrolled: its rendered title and date fields are the source of truth, the normal submit action remains reachable, and the handler validates the exact ISO date against the displayed week. Invalid or out-of-range submissions receive an accessible error and cannot save a fallback date. Mounted coverage in both apps clears the date with a change event, restores a valid in-range date and title without a framework event, clicks the ordinary button, and checks the saved row/date; it also submits an out-of-range value directly and verifies no item is created.

- Guarded Commitments mounted suite: **9/9 passed**, run `a948c0fcd6c340b88839274fd50e97af`.
- Guarded normal protected-service Continuity mounted suite: **2/2 passed**, run `b81c075090a24ba1a3189a3fa8196ae6`.
- Commitments and Continuity TypeScript checks passed separately at guarded runs `030cc3cc84dd444dbadd7d1491ea68e9` and `1164c821cfc34c0486825901fca6e32a`.
- The two-app production frontend build passed at guarded run `cf8f7d54f15f4d7cb51ef70045d12bb9`; the post-build source-to-embedded-asset parity check passed at `63a7b2822c7a46a5979ba09d2fc8be27`, including both app entry bundles, linked stylesheets, shared brand markers, and approved artwork references.
- A first combined test invocation ran from the repository root. Commitments' harness requires its app root for the relative Vite config and failed before application tests; Continuity passed 2/2. The corrected Commitments app-root invocation passed 9/9. Do not count the first command as an application regression.
- The 12 GiB guarded combined-suite dry run was refused before starting because 57.16 GiB free minus 0.5 GiB of live reservations and its expected 12 GiB peak projected 44.66 GiB, below the 50 GiB floor. No aggregate stage ran.

The DOM-only field-change and invalid-submit regressions are synthetic component evidence. The v4 package does not contain this follow-up; the next packaged candidate still needs independent normal-browser verification of the rendered selected date. Physical native-picker/autofill behavior remains unverified. The source fix does not alter `workDate`, persist calendar or provider data, or open any external connection.
