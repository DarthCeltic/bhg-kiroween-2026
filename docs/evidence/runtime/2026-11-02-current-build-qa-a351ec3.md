# Current-build isolated QA

Date: 2026-11-02

## Run identity

- Checkout revision: `a351ec30db46558c9474f212cea1d7e8e332a353`
- QA launcher: `powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/run-local-qa.ps1 -Port 19479`
- Verifier: `powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/verify-local-qa.ps1 -BaseUrl http://127.0.0.1:19479`
- URL: `http://127.0.0.1:19479/`
- Callback advertised for this run: `http://127.0.0.1:19479/api/v1/execution/paypal/sandbox-account-identity/callback`
- Runtime identity: revision matched the checkout; `build_modified=true`; Go `go1.27.2`.
- The QA process uses a temporary app-data root. PayPal credential environment variables were cleared, `.env` was not read, and no PayPal endpoint was contacted.

## Results

The isolated verifier passed. It confirmed:

- Health reports local-session workbench mode and provider dispatch disabled.
- Security-boundary metadata reports unpackaged development, same-user isolation and owner verification unqualified, sensitive authorization unavailable, and provider writes disabled.
- The private workbench and protected model, execution, PayPal, Continuity, source, assertion, and MCP APIs return HTTP 409.
- App-scope, invoice-read, identity-link, local reservation, payload review, and qualification actions are blocked before request processing.
- Commitments and Continuity HTML, JavaScript, and CSS assets are served by this checkout.
- The P0 candidate integrity check retained the frozen manifest, 50 `NOT_TESTED` rows, zero mapped-suite tests, and zero provider calls.

Repository verification passed: `go test ./... -count=1`, `go vet ./...`, `go build -buildvcs=false ./...`, `go mod tidy -diff`, both frontend builds, `npm run check:text` (393 UTF-8/LF files), `npm run test:text` (24 tests), `npm run check:p0-review`, and `git diff --check`.

The Commitments JavaScript bundle measured 506.02 kB minified and triggers Vite's existing 500 kB chunk-size warning.

## Limits

This is HTTP/API and embedded-asset QA, not browser-rendered visual, keyboard, or accessibility acceptance. The Codex browser host was unavailable during the preceding visual-review attempt, so no screenshot is claimed. The QA instance remains available on port 19479 for owner inspection; it is unpackaged and does not qualify the signed package, same-user protected state, credential broker, WebAuthn, P0, or provider writes. The earlier instance on port 8810 was left untouched.
