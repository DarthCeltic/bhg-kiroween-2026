# Provider integration planning build — 2026-11-15

## Scope

This is a private source/build receipt for the Nov 15 planning-partner and provider-readiness update on `codex/money-planning-partner-20261114`, based on `e286241b2cba85547f14df20d80870b0ee97a175` in an isolated private worktree.

The update adds the BHG `.kiro/specs/finance-provider-read-integrations/` spec, provider-specific next steps in the Today planning surface, strict appointment-to-forecast interval matching, independent source-age reporting, and safe public-read transport phase messages. It does not add a Plaid Link flow, Chime account authentication, PayPal transaction/balance transport, or any financial provider credential/data path.

## Guarded build result

- Commitments production build: passed via `scripts/bhg-build.ps1`, job `luna-provider-commitments-viewport`, expected C: use 1 GiB; TypeScript `tsc --noEmit` and Vite production build both completed.
- Continuity production build: passed via `scripts/bhg-build.ps1`, job `luna-provider-continuity-viewport`, expected C: use 1 GiB; TypeScript `tsc --noEmit` and Vite production build both completed.
- Go production compile: `go build ./...` passed via `scripts/bhg-build.ps1`, job `luna-provider-go-compile`, expected C: use 2 GiB.
- `git diff --check` returned no whitespace errors.
- No automated tests were run for this provider-planning build, and no browser acceptance was performed against these bundle hashes. A later source follow-up added `apps/commitments/src/components/todayPlanningTripGoal.test.mjs`; it has not been run. Earlier browser evidence applies only to the bundles named in its own record.

## Embedded production asset identity

- Commitments `index.html`: SHA-256 `4bdafe2e65895cad4eba347023fa0d9c06cff0f64e51f3d4ff3a1d5238fcd4b7`
- Commitments JavaScript: `index-U6zsjFHL.js`, SHA-256 `be314cfab1281303911c79dfed95199af48d4d772456c7c2b06326d834f02de4`
- Continuity `index.html`: SHA-256 `c24c3f00157b9fb62341a2894fd0e7141a7ced329ef36336be1dffdf7caad346`
- Continuity JavaScript: `index-CQF_4o5P.js`, SHA-256 `91cd57ba1619b0ee614bd1538921e75b5f4db6165b8dfcb2650ae236960bcd30`

## Provider and privacy boundary

No Plaid, Chime, PayPal reporting, Cash App, Venmo, or payroll account was connected, queried, or used. No real credentials or financial data were entered. The planning UI still treats account linking and provider sync as unavailable. The financial provider roadmap is documented separately from PayPal invoice operations; payment initiation, transfers, invoice sending, payment recording, refunds, and account mutations remain disabled.

The earlier Connections candidate review names prior served bundles and does not transfer its browser acceptance to these hashes. The protected execution broker, same-user isolation, OS-backed owner verification, protected credentials/data, recovery, revocation, and deletion gates remain open.

## Nov 15 trip, time-zone, and agenda follow-up

This is a source-state addendum on the same private branch. The branch remains at base HEAD `e286241b2cba85547f14df20d80870b0ee97a175`; at the time of this addendum the follow-up changes were uncommitted in the isolated private worktree. The follow-up fixes v1 migration so every migrated draft, accepted revision, and previous revision has empty trip and long-term-goal collections; adds explicit IANA zone confirmation; and adds one plan-date-anchored agenda shared by Commitments and Continuity. Focused regression source exists for migration, zone conversion, and dated goal dependencies.

The embedded HTML currently references Commitments `index-C4DLiIFx.js` (SHA-256 `bb588fae8cf318ba317943bda74f2c28e4b97c270378d7ebd2985aca9ec56d75`) and Continuity `index-DrkLCC4d.js` (SHA-256 `f5d530856d1136e057f39b13d0ac7fd0d2567e5f012f0563ff1eac44613dfe56`). Those files were last written at 01:57 on Nov 15, before the 02:29 trip/time-zone source edits. They do not establish that this follow-up is in the rendered app. The follow-up was not rebuilt or browser-reviewed.

The focused test attempt remained queued by `scripts/bhg-build.ps1`: with C: free at 54.61 GiB, other reservations of 5 GiB, and a 1 GiB requested estimate, projected free space was 48.61 GiB against the configured 50 GiB floor. The waiting job was canceled without writing build data. Retry only through the guard when capacity admits it.

The Nov 15 live preview saw the configured NYC DOT observation fail during TLS handshake. Keep the UI unavailable for that observation and preserve normal certificate validation; engineering follow-up is to diagnose compatibility with the official feed and record fresh transport evidence. No Plaid/Chime account link or PayPal reporting read was enabled in this follow-up.

## Nov 15 final trip-planning verification

This addendum supersedes the provisional follow-up build and test status above. The source worktree remains on `codex/money-planning-partner-20261114`, at base revision `e286241b2cba85547f14df20d80870b0ee97a175`, with the trip-planning changes shown as dirty source during verification.

- Commitments production build passed through `scripts/bhg-build.ps1`, job `luna-trip-commitments-final`, expected C: use 1 GiB. TypeScript and Vite completed; the generated JavaScript and CSS are `index-0VrAASb4.js` (`BBB16E37E1EF2262D7EE7E1727A54A070940535B27A0E230C7C33F737B4D4884`) and `index-Cr-pomuY.css` (`2B6B2BA8886EA21124C2742916E508087CE106BDBBBD0A470869E2304EBC031B`).
- Continuity production build passed through the same guard, job `luna-trip-continuity-final`, expected C: use 1 GiB. TypeScript and Vite completed; the generated JavaScript and CSS are `index-CALL4_Bg.js` (`8C0D76B3C10DBB0D8819CAA38039E6FC2C23E10EBA0836CA163402E9489A9667`) and `index-CxKKuvvc.css` (`BEF77E2BE0D404E7E232B4552930617DD2CBB269FD632E3AD926C15B61A30D6F`).
- The focused guarded Node run `luna-trip-migration-agenda-focused` passed: 11 tests, 11 passed, 0 failed, 0 cancelled, 0 skipped; duration 187.4869 ms. Cases covered local-time preservation and moved-itinerary conflicts, confirmed IANA zones and date crossing, migration of older v2 rows, plan-date agenda behavior without duplicate goal work, funding/date behavior, undo and unrelated-state preservation, goal dependencies, v1 migration, existing v2 rows, personal/business trips, and forecast interval matching.
- Browser smoke on the same built assets confirmed the new Today agenda and provider-readiness surfaces in Commitments and Continuity, the explicit time-zone confirmation state, and the expected meeting-arrival and hotel-night conflicts after moving the synthetic trip. This used only synthetic plan data; the temporary `:57144` preview was stopped after the smoke.
- The single preview at `http://127.0.0.1:57143` remains available for the owner’s two existing tab-session plans. Both routes returned HTTP 200 and served the JavaScript/CSS hashes listed above. The running Go binary reports revision `e286241b2cba85547f14df20d80870b0ee97a175` with `vcs.modified=true`; the active guarded job is `run-local-qa` with a 4 GiB reservation. Existing tabs and their session storage were left untouched.
- Owner-reported review at the preserved origin confirmed saved-plan behavior across the Week boundary while unrelated appointments remained. Owner-entered career, travel, and appointment details are intentionally not copied into this repository or its fixtures. This is bounded planning UI evidence, not provider or release qualification.
- `.kiro/bhg/index.md` link audit checked 125 links with 0 broken destinations. `git diff --check` passed after the final evidence and index edits.

The Vite build still reports its existing large-chunk warning and an ineffective dynamic PayPal invoice import warning. Live Plaid/Chime linking and PayPal reporting transport remain gated; no live account or financial data was connected, queried, or entered. The NYC DOT TLS-handshake diagnosis also remains open.
