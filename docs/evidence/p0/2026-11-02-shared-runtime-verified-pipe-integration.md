# Shared BHG runtime over verified Windows package pipe

Date: 2026-11-02
Purpose: exercise the real BHG application handler through the Windows package-pipe transport after exact process verification. This is an integration slice, not production qualification.

## Setup

- Command: scripts/test-windows-isolation-package.ps1
- The script builds a synthetic Go probe, registers a temporary AppContainer package with SupportsMultipleInstances, runs the Windows IPC integration suite, then removes only that generated package and its profile directory.
- The product-runtime test constructs the same workbench runtime used by cmd/bhg, creates a restricted PackagePipe, and launches two distinct temporary package processes in the current Windows session.
- The probe requests GET /api/v1/security-boundary over the named-pipe HTTP adapter. The test logs the source revision/dirty bit, temporary package family/AUMID, and both PIDs.

## Expected result

1. An unbound same-user, same-package process that connects before the broker-bound process receives no application response and cannot reach an HTTP handler.
2. The exact process retained by the broker receives the real BHG security-boundary response through PackagePipe.
3. That response continues to identify the runtime as unpackaged development, with same-user isolation and owner verification not qualified, sensitive authorization unavailable, and provider writes disabled.

## Observed result

- The registered-package component suite passed, including same-package peer rejection and the expected raw-profile diagnostic.
- The product-runtime integration passed: the first peer received no response, then the exact expected PID received HTTP 200 from the real BHG security-boundary handler with the unqualified development values above.
- The host-side probe read only synthetic test output in the temporary AppContainer profile. The script removed the generated package/profile in its cleanup path.
- Retained run identity: Windows version 10.0.26200.0; Go 1.27.2 windows/amd64; repository HEAD bcb7389 with the integration changes under test in the worktree. The Go test binary reported source revision unavailable and modified unknown, so this run is not claimed as a clean-package build.
- Temporary package identity: family BHG.WindowsIsolationProbe.d8b1b5a9_hb8jwqtmjt1zj, AUMID BHG.WindowsIsolationProbe.d8b1b5a9_hb8jwqtmjt1zj!App. The verified client PID was 53628; the peer PID was 64136. These temporary values were emitted by the passing test and the package/profile was removed by the script.

## Boundary and remaining failures

- The registered package is a synthetic unsigned probe, not the BHG production package. The launched process is a Go test client, not either React application.
- This does not qualify the package publisher identity, production broker activation, real WebView2/API bridge, WebAuthn/trusted action display, protected storage/key ownership, credential isolation, P0 requirements, or provider permissions.
- The AppContainer profile remains readable and mutable by another same-user process. No protected data or authority is stored there.
- Sensitive routes remain fail-closed and provider dispatch remains disabled. No PayPal request was made.

Next F01 deliverable: implement the signed BHG packaged UI host and native WebView2 request bridge over the broker pipe, then add clean-install UI and adversarial process acceptance.

## Packaged-origin guard follow-up

The follow-up on 2026-11-02 attaches the operating-system-verified client PID and AppContainer SID to each HTTP request served by `PackagePipe`. The product API accepts the fixed packaged origin `https://bhg.local` only when that verified request context is present. Direct loopback requests with the same `Origin` are rejected for both reads and writes. The HTTP pipe session uses a fresh HTTP/1-only server configuration, so it does not mutate or reuse the development server's state.

The Windows package integration passed again after this change. The registered synthetic package sent GET `/api/v1/security-boundary` with `Origin: https://bhg.local`; the real BHG handler returned HTTP 200 with development mode still unqualified. A same-package process connected first and received no application response. The focused API test confirmed ordinary loopback requests using the packaged origin receive HTTP 403 while requests marked by the verified-package middleware pass origin validation. Go tests, `go vet`, Go build, `go mod tidy -diff`, text integrity (414 files), 31 text-gate tests, P0 candidate integrity, and `git diff --check` passed. The package registration/profile was removed; no matching probe package remains installed.

Follow-up run identity: repository base `c85f883` plus the current uncommitted F01 changes; Windows 10.0.26200.0; Go 1.27.2 windows/amd64; synthetic package family `BHG.WindowsIsolationProbe.64528a59_hb8jwqtmjt1zj`; expected PID 54476; same-package peer PID 50192. The test binary did not embed a source revision (`unavailable`, modified state `unknown`), so this is local integration evidence only; the pushed CI run on the next feature commit remains required.

This still is not a product UI or production qualification. The synthetic package is unsigned, the Windows host is not yet a BHG package, the broker has no product activation command, and WebView2, Windows WebAuthn/trusted display, protected storage/key ownership, credential isolation, and user-visible recovery are not connected. Sensitive routes remain locked and provider dispatch remains disabled.
