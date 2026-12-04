# Current-checkout local QA at d995a50

Date: 2026-11-02

Source commit: `d995a50`

Runtime: `http://127.0.0.1:57781` (isolated QA process PID `64788`)

## Result

`scripts/run-local-qa.ps1 -Port 57781` built both embedded workbenches and started the checkout with a temporary data directory, a deliberately missing temporary PayPal config path, and PayPal environment credentials cleared. `scripts/verify-local-qa.ps1 -BaseUrl http://127.0.0.1:57781` passed.

The health route reported revision `d995a50fe259fb89a045c9c20fb4cab05eaa6fda`, `provider_dispatch=disabled`, `evidence_storage=session-memory-only`, `execution_ledger=ready-synthetic-only`, and unconfigured agent runtime/connectors. The verifier confirmed non-cacheable build identity, the explicit unpackaged-development security boundary, blocked protected workspace/session routes, blocked app-scope/invoice-read/identity/reservation/review/qualification actions before processing, and served Commitments/Continuity HTML, JavaScript, and CSS.

The current build returned `build_modified=true`; the checkout had three untracked entries: `bhg-service-sid-probe-check.exe` and two preserved private PayPal readiness screenshots. They were not staged or modified by this QA. The stable callback displayed for this run is `http://127.0.0.1:57781/api/v1/execution/paypal/sandbox-account-identity/callback`; it was not registered externally.

## Claim boundary

This is local HTTP/API and embedded-asset evidence only. The browser access host was unavailable, so no current-build screenshot, visual layout, keyboard, or accessibility review is claimed. No PayPal credentials or endpoint were used. This does not qualify the packaged Windows boundary, provider operations, any of the six dispatch gates, or P0 acceptance. All 50 P0 rows remain `NOT_TESTED`.
