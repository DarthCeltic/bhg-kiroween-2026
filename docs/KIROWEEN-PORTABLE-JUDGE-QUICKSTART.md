# Portable private judge quickstart

Status: private, synthetic, same-host review material. The current frozen test build is V11-R2; keep it private until Owner resolves release and asset-rights decisions. The older V10 ZIP is superseded and remains archival only. Its executable contained 678 occurrences of the owner's absolute Windows user-profile path; see the [historical V10 path-disclosure record](evidence/p0/2026-11-23-v10-binary-path-disclosure.md). V11-R2 has a separate path-prefix check recorded in its private build evidence. The repository and package do not provide an unaffiliated judge with a public download URL.

## Copy and start the two-app sample

The separate test artifact is `BHG-private-two-app-review-v11-r2.zip`, SHA-256 `bfbe5d37e6f6fda82d16d099e8424ac4dd2c5297141e10fe309c2a0601576767`. Verify the ZIP hash before extraction. Extract it to a new folder, open PowerShell there, and run:

```powershell
Get-FileHash .\BHG-private-two-app-review-v11-r2.zip -Algorithm SHA256
Expand-Archive .\BHG-private-two-app-review-v11-r2.zip .\BHG-V11-R2
Set-Location .\BHG-V11-R2
.\Start-BHG-PrivateDemo.ps1
```

Open both URLs printed by the launcher in a fresh browser profile. The launcher verifies the executable, packaged OpenSSL DLL, and its Apache-2.0 license notice against pinned SHA-256 values. It chooses an available loopback port, clears inherited BHG and common provider/model credentials from its process, and creates temporary app data. The sample routes need no checkout, Node, Go, account, external provider, or agent assistance; they make no external provider calls. Stop the server with Ctrl+C in its launcher window.

The package manifest binds the Windows amd64 runtime and embedded frontend assets to clean source commit `85b142247d4824bfb13c64769cbce191fa07f1ae`; the product-code parent is `761c060b0c3e8cc020e2f26349f765c0aced80b7`. Runtime SHA-256: `573fcb3c67f9cdc02539684a82b560bf87ed53aeaecfa895cb5f1b64baadfad6`. Its build uses Go `-trimpath` and SQLCipher 4.20.0. The independent R2 check passed from a fresh extraction on the existing ROG with only Windows directories on the launch process PATH; it verified the packaged DLL was loaded from the extracted runtime folder. This is same-host startup evidence, not separate-PC or installed-owner qualification. The path scan checked known absolute Windows profile prefixes and is not a general secrets scan.

## First click: before-payday choice

From Commitments Home, choose **Open Plans**, then **Money · open the 30-day cashflow detail**. The synthetic pre-payday low starts at $25. In a fresh tab, choose **Save this tab-session plan** once to establish a baseline. Toggle **Move the planned purchase to payday**. The alternative becomes $65 and is marked UNSAVED. While it remains unsaved, open **Week**, then choose **Money · open the 30-day cashflow detail** again; the $65 choice remains selected. **Reopen saved plan** restores the saved $25 baseline. Explicitly save $65, change the draft back to $25 without saving, then reopen to confirm the saved $65 remains distinct from the unsaved choice. These are synthetic amounts; no account is connected and no money moves.

## Calendar revision and household task

Start from **Commitments Home**. Its synthetic plan includes the shift and pickup conflict; normal Continuity Home is blank and does not inherit those commitments. Stay on **Review a meeting against Today** while loading each fixture through that card's **Load local iCalendar files** input.

1. Load `demo/calendar-v1-confirmed.ics`. Choose its event in **Select a local calendar event** if needed, then click **Add to Today and Week**.
2. In the same card, load `demo/calendar-v2-revised.ics`. Verify the source interval is 15:50 to 16:20. Click **Use with 5 minutes remaining**, then **Add partial arrival to Today**. The first button only changes the proposed personal-plan time; Today and Week update after the second button and show 16:15 with five of the source meeting's 30 minutes remaining.
3. If you visited Week, use its back-to-Today control, then return to Commitments Home. In the same card, load `demo/calendar-v3-cancelled.ics`. Review its withdrawn source status and click **Accept source changes**. Do not select the canceled event; its option is intentionally disabled. Attendance is already absent from both agendas before acceptance and stays absent afterward.
4. Add a separately authored household task named **Synthetic Harbor workshop**, then clear the local calendar files. The withdrawn event remains as source history while the independent same-title household task remains in Today and Week.

The exact V9 and V10 browser replays verified this Calendar route. The V11-R2 package contains the same three fixture inputs, but its independent R2 check covered package startup and served bytes rather than replaying these Calendar clicks; treat the Calendar browser results as historical until they are replayed on a matching candidate. The three package fixtures use floating local wall times so the synthetic conflict works in the browser's local zone. Real calendar sources with TZID values still convert by their source time zone. The V8 archive was independently checked across eight zones. If you navigate away from the Home card, reopen Life Pulse after returning from Plans; use **Replace all loaded calendar files** only while a source set remains loaded, and use **Load local iCalendar files** when no files remain.

## Dated household task in another week

From Commitments Home, choose **Open Plans**, **Week**, then **Plan next week**. From Continuity Home, choose **Week** directly, then **Plan next week**. Choose **Add a dated household task**, enter a title and a date inside the displayed week, then click **Add to this week**. Confirm it appears in that week and not in Today or This week; the plan work date stays unchanged. An out-of-range date shows an error and saves nothing. The V5 exact-package review exercised this path in both apps, including the native Continuity date picker. V11 retains the same task-form source code and assets.

## Trips, agreement, and Continuity

- **Trip:** From Commitments Home, choose **Open Plans**, then **Trips and bookings**. The synthetic New York client-meeting example lets you change the proposed flight arrival, hotel check-in, and fare and see their effects on the meeting and monthly savings target. It does not change a booking.
- **Agreement:** From Commitments Home, choose **Rate-change example**, then **Open synthetic document**, then **Review this exact passage**. The new-rate field starts at 100.00. Enter 90.00 to see the four-hour synthetic amount change from $400 to $360. Approve the corrected draft with fresh synthetic approvals, then choose **Continue this sample in Continuity**. Correct the service entrance to South and reload the sample; the same citation and South entrance correction reopen with the $360 draft unchanged. This is browser-only synthetic data, not an issued or sent invoice.
- **Before payday:** Use the cashflow path above to compare $25 with $65.

The V8 exact-package browser review verified the trip example. The V11 browser replay verified cashflow, household, fare, and flight/hotel paths; V11-R2 contains the identical executable and frontend assets. The agreement correction was independently replayed against V10. These are same-host synthetic results, not real bookings, a real agreement, or provider activity.

## Source handoff and Kiro evidence

The full-history source bundle is separate from the test ZIP. The canonical project map is [`.kiro/bhg/index.md`](../.kiro/bhg/index.md), with steering in [`.kiro/steering`](../.kiro/steering/) and feature specs in [`.kiro/specs`](../.kiro/specs/). The two app folders are `apps/commitments` and `apps/continuity`, with shared UI under `apps/shared`; see the [reusable app skeleton](APP-SKELETON.md). The supervised native Kiro Calendar change is recorded in [Calendar disconnect evidence](evidence/life-pulse/2026-11-21-calendar-disconnect-preservation-kiro.md). The later supervised native Kiro cashflow disclosure change is recorded in [cashflow disclosure evidence](evidence/finance/2026-11-23-plans-cashflow-disclosure-kiro.md). Codex-authored follow-up edits and test runs are identified separately in those records.

## Limits and rights

This is an unpackaged loopback workbench with session-memory-only evidence. It does not qualify installed owner sign-in, protected storage, Windows Hello, same-user isolation, a separate PC, Google/Gmail or financial-provider consent, PayPal writes, Android, sync, or portable recovery activation. No real personal data, account credentials, provider calls, or external writes are included. This checkout also contains newer unbuilt source changes; do not attribute them to V11-R2.

Five BHG image files match an image-only OpenArt export dated 2026-10-16; BHG software implementation began 2026-10-31. Public or commercial reuse rights for those image assets remain unconfirmed. Keep this package private. See [THIRD_PARTY.md](../THIRD_PARTY.md) and [LICENSE](../LICENSE).
