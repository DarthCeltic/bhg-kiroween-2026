# Kiro workbench build freshness check

Date: 2026-11-01
Checkout: `main` at `a910fbb8a5a3c54276c57383e5d5a14cc8522aef`

## Observation

The existing Kiro tab initially opened `http://127.0.0.1:8897/commitments/?view=workbench`. Its API reported workbench contract v3, while this checkout requires contract v6. The port was being served by a `bhg.exe` under Go's temporary build directory. Its older workbench labeled the saved PayPal `invoices/readwrite` permission as "draft create," which does not reflect the provider's broad invoice-manage scope.

The existing process and its ledger were left untouched. Port 8898 was also occupied, so the documented `npm run dev:embedded` workflow was started from this checkout on loopback port 63741 with an isolated temporary OS-config directory. The workflow built both embedded frontends successfully before starting the Go core. The Kiro Browser tab was then switched to the fresh local workbench.

## Verification

- `GET /api/v1/workbench` returned API contract version 6.
- `GET /healthz` reported `local-session-workbench`, `session-memory-only`, `ready-synthetic-only`, and `provider_dispatch=disabled`.
- `GET /api/v1/execution/gates` returned six gates, zero qualified gates, `provider_writes_enabled=false`, and `trusted_evaluators_connected=false`.
- Kiro rendered the current overview and PayPal workspace. The fresh UI labels the app permission `invoice manage (readwrite)` and continues to show provider draft creation locked at 0 of 6 gates.
- The isolated run's callback port differs from the redirect URI returned by local configuration. The current UI reports the mismatch and disables the account-identity action; the owner has not confirmed whether PayPal has the current URL registered. A stable port and matching owner-registered PayPal Sandbox callback are required before that consented identity check can run.
- No PayPal OAuth, invoice, or other provider endpoint was called. No `.env` values were displayed or edited. No provider writes were attempted.

## Limits

This is local build-freshness and UI evidence only. The Kiro screenshot and accessibility tree were inspected live but no standalone screenshot was saved. It does not qualify any PayPal gate, verify merchant authority, or establish P0 acceptance. The old process at port 8897 remains running and stale. The isolated run at port 63741 was open when this original check was recorded; see the later check below because that route subsequently served an older bundle.

## Latest checkout verification

Date: 2026-11-01, 17:13 EST
Checkout: working tree based on `main` at `346d92b` with the project/agreement evidence-scope change under review
Kiro URL: `http://127.0.0.1:8899/commitments/?view=workbench`

The Kiro Browser had been showing an older static bundle on `127.0.0.1:63743`. The documented `npm run dev:embedded` workflow was started with `BHG_DEV_CORE_PORT=8899` after the configured port was found occupied. It rebuilt both embedded frontends and started an isolated temporary session without stopping the older BHG processes or reusing their ledgers.

- Kiro's built-in Browser displayed the current checkout. The Evidence panel visibly showed separate optional `Project ID` and `Agreement or context ID` fields, and described imports as synthetic, session-only data. The live screenshot and accessibility tree were inspected; no standalone screenshot was saved.
- The current Roadmap view visibly showed the engineering-closed project/agreement identity item and retained open conflict-resolution, egress, and recovery semantics. Its text matched the served bundle rebuilt after the earlier preview; no owner review or P0 manifest change was made.
- `GET /healthz` returned `local-session-workbench`, `session-memory-only`, `ready-synthetic-only`, and `provider_dispatch=disabled`.
- `GET /api/v1/execution/gates` returned `provider_writes_enabled=false` and `trusted_evaluators_connected=false`; all six gates remained unqualified.
- No PayPal or other provider endpoint was called. The app reported no external connectors and no agent runtime. The ignored `.env` was not edited, and no credential was displayed or used.

This confirms current-build rendering and the project/agreement controls only. It does not qualify storage, PayPal execution, the six dispatch gates, or P0 acceptance. The temporary BHG core is available at `127.0.0.1:8899` while its terminal session remains open.
