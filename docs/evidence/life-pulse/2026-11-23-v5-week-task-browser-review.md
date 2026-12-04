# V5 browsed-week task browser review — 2026-11-23

## Candidate and scope

- Source commit: `22a797e21af5f3dd1e4c3cbf844e66424eaad1ef` (`Fix Week task form submission values`).
- Runtime: Windows amd64, SHA-256 `ceae1a0990cf49bf19013a5c64c81f10f28ffaa9ab89101dd75f4020986a9d4a`.
- Private review ZIP: SHA-256 `1916769ea9487d462f8d6287c9c7b03506951d67eef01554522e7737d82163e7`.
- Same-host fresh extraction on the ROG; review host was `127.0.0.1:55008` at review time. This is not separate-PC, installed-package, or owner-authenticator acceptance.
- V5 HTTP verification matched all 181 declared frontend assets and confirmed `provider_dispatch=disabled` and `evidence_storage=session-memory-only`.

## Browser result

In both normal packaged apps, the reviewer opened Plans, browsed to next week, and added a task from that week's entry control. After clearing the date with a change event, the reviewer filled the visible date and title without a framework event and used the ordinary Add button. The row appeared once on the chosen Sunday (Nov 29 in Commitments; Dec 6 in Continuity), remained in the browsed week, and did not appear in This week or Today. The plan work date remained unchanged.

An out-of-range date kept focus on the invalid field, showed the range error, and created no task. Correcting the date to Friday saved it on Friday. The native date picker was exercised in Continuity and saved Friday Nov 27. Native picker/autofill behavior in Commitments and Android autofill were not exercised.

## Test evidence and boundary

The source-bound mounted suites passed Commitments 9/9 (`a948c0fcd6c340b88839274fd50e97af`) and normal protected-service Continuity 2/2 (`b81c075090a24ba1a3189a3fa8196ae6`). Both application TypeScript checks, both frontend builds, embedded UI parity, and the clean Windows runtime build passed under the shared guard. The live HTTP verifier matched 181/181 assets (`25ad60cd3bd14277808b3471a44bfc43`). The browser review independently exercised the shipped package; no provider request, account, or external write was used.

Real Google Calendar consent, installed LocalService owner save/reopen, Windows Hello/FIDO, phone-width review, Android, separate-PC rehearsal, and release decisions remain open.
