# Calendar disconnect preservation correction — 2026-11-21

## Candidate and Kiro session

- Workspace: `<repo-root>`
- Branch and source base: `codex/bhg-integration-checkpoint-20261121` at `7efe03bdc14bf92565a65735160b01a8a807cc0a`; edits remain uncommitted.
- Kiro used the ordinary **Default** coding chat in the BHG window, with **Supervised** permissions. The window remained in Restricted Mode. Direct file tools worked for inspection and edits. Creating a terminal for read-only `Get-ChildItem` was blocked with `Cannot launch a terminal process in an untrusted workspace`. Workspace trust/security settings were not changed.

## Kiro request

> Apply edits now; do not continue analyzing. Edit only these files with direct file tools: `apps/shared/today-planning-partner.ts`, `apps/commitments/src/components/todayPlanningTripGoal.test.mjs`, `.kiro/specs/everyday-planning-partner/requirements.md` and `design.md`. In `withoutGoogleCalendarPlanItems`, remove private-value task deletion and free-text substring decision deletion; keep Google Calendar rows stripped in draft/accepted/previousAccepted, keep explicitly prefixed Google Calendar source decisions stripped, and preserve all household tasks. Rewrite the existing legacy cleanup regression to prove same-title/location and legacy-unattributable household tasks are retained while calendar rows/citations are removed. Update both spec files to state that old unmarked task copies are retained as ambiguous and not claimed purged; new provider calendar rows are not persisted. No terminal, trust change, provider calls, other files, or bundles. Then summarize the edits and stop for review.

## Kiro finding and response

Kiro inspected `proposeCalendarFollowupReminder` and found it creates a fresh-ID generic `Follow-up reminder`, with no Calendar title, UID, digest, event time, or provenance marker. It is explicitly a separate owner-confirmed personal task, not a derived attendance record. The panel's disconnect effect already calls `withoutGoogleCalendarPlanItems` and filters page-session Calendar data, so `TodayPlanningPartnerPanel.tsx` did not need a change.

Kiro's completed response reported these changed files:

- `apps/shared/today-planning-partner.ts`
- `apps/commitments/src/components/todayPlanningTripGoal.test.mjs`
- `.kiro/specs/everyday-planning-partner/requirements.md`
- `.kiro/specs/everyday-planning-partner/design.md`

The helper now strips Google Calendar rows from draft, accepted, and previous-accepted snapshots and removes explicitly prefixed `Google Calendar source decision:` citations. It preserves household tasks and leaves free-text decisions alone because display-value substring matches are not provenance. The requirements and design now state that unmarked legacy household tasks are retained as ambiguous and are not claimed purged. The generic follow-up remains independent. The earlier Kiro Bug Fix workflow's spec-only proposal is a separate action and is not attributed to this Default-chat code change.

Kiro reported that it did not run tests because terminal creation remained blocked in Restricted Mode. It did not change trust settings, call a provider, rebuild bundles, or touch listener `127.0.0.1:18973`.

## Codex verification

- Guarded command: `scripts/bhg-build.ps1` job `calendar-disconnect-test` invoking `node --test --test-concurrency=1 src/components/todayPlanningTripGoal.test.mjs` from `apps/commitments`.
- Result: **43 passed, 0 failed**. The revised regression verifies same-title and same-location independent tasks, the generic reminder, unrelated household work, and an unmarked legacy task survive while provider Calendar rows and prefixed citations are removed from every snapshot.
- Guard run: `09b5eed0d6d04206b3280a7809da835a`; retained guard receipt: `<private-build-root>\logs\09b5eed0d6d04206b3280a7809da835a.json`.
- Admission: C: free `61.93 GiB`, other reservations `3.5 GiB`, expected peak `0.5 GiB`, projected free `57.93 GiB`, minimum `50 GiB`. T: held the Go cache and per-run scratch; scratch was cleaned.
- The mounted Commitments planning panel suite passed **9/9** at guarded run `4456613e17064838ad5fe59e788d1c62`, including the synthetic Calendar disconnect state transition, removal from visible Today/Plans content, and post-disconnect storage checks. Guard receipt: `<private-build-root>\logs\4456613e17064838ad5fe59e788d1c62.json`. Admission measured C: free `61.91 GiB`, existing reservations `3.5 GiB`, expected peak `0.5 GiB`, projected free `57.91 GiB`, against the `50 GiB` floor. This is mounted component evidence, not a normal-browser rendering check.
- The complete serial Continuity test suite passed **77/77** at guarded run `bb9c4a3f0ac74801abbf2fb4260ab342`; it includes Calendar planning, cross-app session use, and storage suites. The complete serial Commitments suite passed **1,751/1,751** at guarded run `2f3e204c909746eb9855d76d448cd943` in 152.7 seconds. Both were synthetic-only. Guard receipts are retained at `<private-build-root>\logs\bb9c4a3f0ac74801abbf2fb4260ab342.json` and `<private-build-root>\logs\2f3e204c909746eb9855d76d448cd943.json`. Continuity projected `57.91 GiB` free and Commitments projected `56.41 GiB` free against the `50 GiB` floor.
- `git diff --check` passed. After the source suites, Codex rebuilt both embedded applications through `scripts/run-local-qa.ps1 -Port 18975`. The guarded admission at launch measured C: free `61.91 GiB`, existing reservations `3.5 GiB`, expected peak `4 GiB`, projected free `54.41 GiB`, above the `50 GiB` floor. The synthetic QA core is running at `http://127.0.0.1:18975/`; health reports source revision `7efe03bdc14bf92565a65735160b01a8a807cc0a`, `build_modified=true`, Go `1.27.2`, and provider dispatch disabled. The running executable is `<private-build-root>\runs\6d3d169b3c684c1fbcb199adb6504a8b\go-tmp\go-build3180390541\b001\exe\bhg.exe`, SHA-256 `99DE3F78EC6B21568E3C03D6030A2933B4C44EAB8829F65F59B23C67129D24F0`.
- The guarded local QA verifier was run against that exact listener as job `calendar-disconnect-qa-verify`, run `0842e26eae674535aa33953d2865825b`, projected free C: `53.9 GiB`, and passed. It checked exact lengths and SHA-256 for all **172 Commitments** and **7 Continuity** embedded assets, confirmed provider dispatch disabled and protected routes fail closed, and confirmed TMDB/sports reads were unavailable with provider credentials cleared. Receipt: `<private-build-root>\logs\0842e26eae674535aa33953d2865825b.json`, SHA-256 `B00FA68E93B227A3736F70C332EB776687AD57A9C65EEED68186E21B5989A69D`. Commitments entry files are `index-UgvWZB_r.js` / `index-BZUOdLVh.css`; Continuity entry files are `index-BEUut0I5.js` / `index-BFq6wDbn.css`. `18973` remains untouched, while the pre-edit `18974` process was preserved. No provider request, external write, or owner credential was used. This run verified HTTP and asset identity; rendered normal-browser review is still open.

## Remaining verification

No owner-only action is needed for this synthetic correction. The source suites and exact embedded-asset HTTP verification pass on the `18975` candidate. The remaining review is a rendered normal-browser pass on that URL; do not use the old `18974` preview as evidence for the update.
