# Isolated current-build QA

Date: 2026-11-02

## Run identity

- Checkout revision: `57d03b7580f6f195278fe912e9f4dd1047f0e283`
- QA command: `powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/run-local-qa.ps1 -Port 8810`
- Current local origin: `http://127.0.0.1:8810`
- Callback target advertised for this run: `http://127.0.0.1:8810/api/v1/execution/paypal/sandbox-account-identity/callback`
- Go build metadata: `go1.27.2`, `build_modified=true`; the checkout also contains two pre-existing, untracked private PayPal screenshots, which were left untouched.
- The launcher used an isolated temporary app-data root, cleared PayPal credential environment variables, and did not read `.env`.

## Verified

`scripts/verify-local-qa.ps1 -BaseUrl http://127.0.0.1:8810` passed. It confirmed:

- `/healthz` identifies the local-session workbench and reports provider dispatch disabled.
- Health build identity reports the checkout revision above.
- `/api/v1/security-boundary` reports unpackaged-development mode, same-user isolation and owner verification unqualified, sensitive authorization unavailable, and provider writes disabled.
- The private workbench, model, execution, PayPal, Continuity, source, assertion, and MCP data routes fail closed with HTTP 409.
- PayPal scope, invoice-read, account-identity, local-reservation, review, and qualification actions return HTTP 409 before request processing.
- Both embedded app shells and their JavaScript/CSS assets are served by this core.
- No credential or provider endpoint was used.

The default QA port 8979 and alternate 8978 could not be bound in this host, although no listener for those ports appeared in the queried TCP listener list. Port 8810 passed an actual loopback bind probe. The launcher now describes this accurately as a port that may be occupied or reserved; it leaves existing processes untouched.

## Visual-review limit

The Codex browser host reported unavailable. The existing Chrome BHG window was still pointed at a different local revision and was left unchanged. A fresh browser window could not be launched under the current tool policy. Therefore this record is API and embedded-asset QA only; it does not claim visual, keyboard, or accessibility acceptance of this run.

The isolated QA core was left running on port 8810 for owner inspection. It has no PayPal credentials, stores no real source data, and cannot enable provider writes.
