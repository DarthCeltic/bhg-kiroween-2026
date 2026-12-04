# Google Calendar, route, forecast, and traffic follow-up

**Date:** 2026-11-21<br>
**Candidate:** `<repo-root>`, HEAD `a64e453f9fefbd5972db24139e0c72918b168e5a`; dirty and uncommitted<br>
**Scope:** Guarded synthetic verification, embedded local QA, and one read-only public NYC DOT sample. No Google account, credential, or real personal data was used.

## Runtime identity and QA boundary

The integrated `scripts/run-local.ps1` build is serving on `http://127.0.0.1:18974`. Its guarded scratch run is `030df836c8bc47eca0417644fe193bb2`; the running `bhg.exe` SHA-256 is `DB82D6FB75E2A3F82A1348D152869B767EC17E0B460D33B5EAB3F861590ECBC7`. `/healthz` reports revision `a64e453f9fefbd5972db24139e0c72918b168e5a`, `build_modified=true`, Go `go1.27.2`, `local-session-workbench`, and `provider_dispatch=disabled`.

`verify-local-qa.ps1 -BaseUrl http://127.0.0.1:18974` passed. It verified exact embedded asset lengths and SHA-256 for 172 Commitments assets and 7 Continuity assets; it also confirmed the development security boundary, protected APIs and provider operations failing closed, and no configured TMDB or sports-provider request. The current app entry assets are:

- Commitments: `index-DNm__TMm.js` SHA-256 `FD0AC6208FA32F015BA0AC559B46D20C78C7B12C6F1025A3AE0C330DCF24031F`; `index-It_5UW62.css` SHA-256 `EF4516E2B27A3E64D1B3DD06651E1A99105BCD7B84DB159CF30419C5CF6DFC`.
- Continuity: `index-CbhHWTS9.js` SHA-256 `78A323E42F57E1CAAE3982CC6FB946A8366F9BE414E84920507570891DD93FCA`; `index-DNubwsGr.css` SHA-256 `1D0235A33262BFE60BBEF88837054F6EEDC7CF0A1AF390AFF3803C578928D8A8`.

This verification used HTTP/API and asset-byte checks, not rendered browser interaction. No approved host-managed browser-control capability is available in this session, so the normal-click desktop/phone review has not been performed and its task remains open.

## Calendar source and planning handoff

The Google Calendar connector uses OAuth PKCE, explicit calendar/event selection, and a bounded read-only event projection into a local planning proposal. No Google consent, provider read, account-backed event, or installed-owner qualification occurred.

The Week agenda suppresses a raw transparent all-day calendar note only when an accepted date-only plan note has the exact same UID fingerprint, full source digest, sequence, and scheduled date. It retains the plan's source provenance. Changed, moved, revised, or unplanned source entries remain separate. The exact-revision mounted regression passed as part of the guarded Commitments planning suite, run `2d814828fad74b1b9145e5700baade13` (6/6).

The shared Google Calendar connection panel now has a **Refresh connection status** action that checks only BHG's local readiness/account routes; it does not contact Google. It distinguishes a read-only BHG connection, consent renewal, no local connection, and a gated state. A `reconsent_required` state blocks reads until the owner reconnects; disconnect clears displayed provider citations. The mounted synthetic status/revocation test passed 1/1 in guarded run `241313e4efe24b36be840d900e459b3c`. It verifies owner-started local calls only and makes no provider request. Installed owner consent, real account read, provider revocation/deletion, and accepted plan proposal remain open.

## Route and forecast behavior

The shared Today planning panel keeps optional route origin/destination fields in component memory. BHG sends neither address to its API. Opening the explicit Google Maps link sends the entered route to Google Maps. The commute duration is labeled synthetic; arrival target, safety buffer, and parking/walk buffer are shown separately. Selecting work from home clears route fields, forecast coordinates, traffic observation, and weather location label.

The owner can separately enter a forecast point and click **Check forecast**. Only latitude and longitude go to the local API with the owner-started-read marker. The execution reader rounds coordinates to 0.01 degrees, validates the NWS Points response and same-host HTTPS hourly-grid URL, and returns bounded hourly metadata. Address fields are excluded. The UI drops pending results after point, date, appointment, or context changes. The response is metadata and source attribution, not a saved weather history.

A blank plan offers the editable **Use public Bronx example**: Castle Hill Avenue to Griswold Avenue, rounded road-link point `40.83, -73.83` (terminal vertex `40.8343006, -73.82571`), and a fixed November 21, 2026 noon Eastern example appointment. It does not infer the owner's location. Its 29-minute no-toll commute is synthetic; 10-minute safety and 8-minute parking/walk buffers are separate. Choosing the example clears old forecast/traffic observations and pending responses. The point references NYC DOT link 4616247 geometry: [DOT Traffic Speeds](https://data.cityofnewyork.us/Transportation/DOT-Traffic-Speeds/i4gi-tjb9).

Guarded verification completed:

- `448fd8017bcf4772b059618b3bffc403`: focused `internal/execution` cases for verified NYC TLS configuration, source-time preservation/stale withdrawal, and bounded NWS response projection passed.
- `a48d4ed2403f473f987939c741030cc5`: NWS owner-started API, coordinate validation, exact-coordinate, and bounded-route checks passed.
- `2d814828fad74b1b9145e5700baade13`: mounted Commitments planning suite passed 6/6, including route privacy, public example/context clearing, delayed-response invalidation, forecast privacy, and exact transparent all-day revision consolidation.

These are synthetic tests. No live NWS forecast request was made.

## NYC DOT TLS diagnosis and live read

The official [NYC DOT data feeds page](https://www.nyc.gov/html/dot/html/about/datafeeds.shtml) describes its Traffic Management Center speed-detector set as real-time traffic information and links the raw feed at `https://linkdata.nyctmc.org/data/LinkSpeedQuery.txt`. The official [traffic-speed metadata](https://www.nyc.gov/html/dot/downloads/pdf/metadata-trafficspeeds.pdf) describes the same detector feed.

Go's default TLS offer to the official raw-feed host timed out in the TLS phase, including with a TLS 1.2 minimum. A TLS 1.2-only client completed against the same host with a verified certificate chain. The NYC reader now uses an isolated TLS 1.2-only transport with ordinary platform-root certificate validation; it does not skip verification and does not alter TLS settings for NWS or other providers. The strict transport and certificate-verification regression passed in run `448fd8017bcf4772b059618b3bffc403`.

The rebuilt local route `GET /api/v1/traffic/nyc/sample-segment` then returned one public sample:

- Read started: `2026-11-21 09:36:14.163 -05:00`; completed: `2026-11-21 09:36:14.962 -05:00`.
- Source: NYC DOT, link `4616247`, “BE N Castle Hill Avenue - Griswold Ave,” Bronx.
- Source update: `2026-11-21T14:35:03Z`; retrieved: `2026-11-21T14:36:14Z` (about 71 seconds old at retrieval).
- `stale=false`, `readOnly=true`, `rawDataRetained=false`; receipt SHA-256 `cbb327556955d95c5cc51aa9a169e5f8642295d18dd91fca124e980f4153932f`.

This single sample establishes that this build can make a verified public read and preserve the source/retrieval timestamps. It does not establish coverage of all NYC roads or continuous availability. The route fails closed with an explicit unavailable/stale state if the feed cannot be refreshed. The NYC DOT disclaimer is retained in the API result.

## Remaining boundaries

- The browser review task remains open: no normal-click desktop/phone browser rendering was executed in this session.
- Installed Google Calendar consent/read/revocation and owner proposal acceptance remain open; keep real account data gated.
- Installed owner-bound save/reopen and the downstream dated-week/cashflow walkthrough remain open.
- These checks do not establish full Life Pulse coverage. Live news, general current events, structured sports schedules/scores, entertainment calendars, and additional owner-selected context sources require their own source-backed verification. This run made no news, NWS, Google, or account-provider request; it made one read-only public NYC DOT request.
- No F01–F28 or P0 acceptance count changed. No package was installed, no data was imported, and no provider write was enabled.

Source locations: [Google Calendar connector/API](../../../internal/experience/api/google_calendar_api.go), [shared planning panel](../../../apps/shared/TodayPlanningPartnerPanel.tsx), [Week agenda](../../../apps/shared/PlanningAgendaPanel.tsx), [NYC DOT reader](../../../internal/execution/public_observations.go), and [planning model](../../../apps/shared/today-planning-partner.ts).
