# Google Calendar browser composition and owner-session handoff

**Date:** 2026-11-21<br>
**Candidate:** `a64e453f9fefbd5972db24139e0c72918b168e5a`, dirty integration worktree<br>
**Scope:** Synthetic connector/composition verification; no real Google consent or provider request.

## Completed wiring fix

The protected runtime previously supplied the Gmail system-browser opener to both the Gmail and Google Calendar clients. Gmail's validator accepts only `gmail.readonly`, while Calendar requests the separate Calendar-list and event read-only scopes. The runtime now requires distinct opener dependencies and installs `gmail.NewSystemBrowserOpener()` and `googlecalendar.NewSystemBrowserOpener()` on their matching clients. Calendar's launcher has an injectable command runner for tests, so verification never starts a real browser.

The regression checks that the Calendar opener accepts only its exact Calendar read scopes and refuses a Gmail scope before calling its inert launcher; Gmail refuses the Calendar scopes. A runtime composition test builds both real connector clients with separate inert launchers and an HTTP transport that counts provider requests. Composition called neither launcher nor transport. Production-composition assertions confirm the Calendar client receives `*googlecalendar.systemBrowserOpener` and Gmail receives `*gmail.systemBrowserOpener`.

The focused tagged Go command passed in guarded run `99ab67d974934a35986cae2ab676caaa`: `windowsprotectedstore`, `googlecalendar`, `gmail`, and `cmd/bhg`. The run used the pinned SQLCipher 4.20.0/UCRT64 inputs through `scripts/bhg-build.ps1`; C: projected to 50.26 GiB free with the 50 GiB reserve held. All fixtures and launchers were synthetic. No browser launch, Google token exchange, Calendar API call, or owner-account access occurred.

## Packaged owner-session browser handoff

The service now gives Gmail and Calendar separate brokered browser openers. Each connector retains OAuth state and the PKCE verifier; it exposes a validated, flow-bound authorization URL once through the owner-session service route. The packaged interactive broker verifies the calling AppContainer identity, package family, origin, and owner session, validates the provider's exact read-only scopes again, and launches the URL from the interactive owner session. The URL is not returned to the WebView. The service records `launching`, `opened`, or confirmed `failed` status for the exact owner and flow, so retries during a launch wait, retries after a successful launch resume without opening a second browser, and a confirmed launch failure requires a fresh flow.

Synthetic connector and packaged-route tests cover exact provider scope, owner/flow binding, no URL disclosure to the WebView, one-time URL consumption, idempotent successful retry, in-progress retry, and confirmed launch failure. The Gmail mounted UI tests and both embedded app builds also pass. These checks do not start a real browser or contact Google.

The owner-visible route is implemented, but installed owner acceptance remains open. Keep real provider use blocked until the installed service/package, Desktop OAuth client registration and verification, exact consent, token revocation/deletion and restore behavior, protected storage, and real owner acceptance are qualified. No real consent, provider request, Google account, or personal data was used.
