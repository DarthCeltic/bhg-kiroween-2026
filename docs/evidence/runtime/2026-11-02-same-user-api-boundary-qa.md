# Same-user-sensitive API boundary QA

Date: 2026-11-02

## Implementation reviewed

The API registers routes through one explicit inventory. `GET /api/v1/security-boundary` and `GET /api/v1/models/evaluations/policy` are the only public API metadata routes. Every other registered Workbench/session-data route requires an available qualified same-user boundary and per-request owner authorization. With the default unpackaged handler, the guard returns HTTP 409 before the endpoint handler reads a body, accesses session data, or invokes a provider.

Commitments fetches the safe security-boundary metadata independently of the protected Workbench API and renders a lockout with the runtime disclosure. Continuity labels the protected-session denial as a private session lockout. This is UI clarity around a fail-closed guard; it does not authenticate the owner or isolate a process.

## Verification

- `go test -count=1 -timeout 240s ./...` passed.
- `go test -race -count=1 -timeout 180s ./internal/experience/api` passed.
- `go vet ./...`, `go build -buildvcs=false ./...`, and `go mod tidy -diff` passed.
- `npm.cmd run build` passed for Commitments and Continuity.
- `npm.cmd run check:text` checked 360 UTF-8/LF text files and passed; `npm.cmd run test:text` passed all 21 tests.
- `git diff --check` passed.
- `TestAPIProtectedRoutesFailClosedWithoutQualifiedBoundary` enumerates every registered protected route and verifies a 409 before route handling. Public route policy is restricted to the two documented metadata routes.
- `scripts/verify-local-qa.ps1` passed against an isolated runtime at `http://127.0.0.1:19485`. The runtime identified source revision `c9bc70ba05d1c4feb495ead4ec3a94cdf30a152f`, `modified=true`, and Go `go1.27.2`. Health and the security-boundary route returned 200; Workbench and representative protected read/write routes returned 409; model-policy metadata returned 200; both embedded app shells and assets were served.

## Limits

The QA launcher used a temporary data root, removed PayPal credential variables, and made no provider request. The temporary runtime was stopped after QA. Existing BHG processes and ledgers were left untouched. The host browser inventory reported no available browser-access host, so this is HTTP/API and embedded-asset evidence, not live rendered or screenshot evidence.

This does not qualify the signed Windows package, protected storage/key boundary, broker/API integration, OS-backed owner verification, PayPal adapter, or any P0 acceptance row. No mapped suite ran; all 50 P0 manifest rows remain `NOT_TESTED`, and provider dispatch remains disabled.
