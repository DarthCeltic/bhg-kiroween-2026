# Packaged WebView2 bridge acceptance

Date: 2026-11-02
Result: packaged UI transport, the rendered seasonal Veterans bolt logo, and forced idle-reconnect component acceptance passed in three consecutive final-code runs. Same-user isolation, owner verification, and protected product use remain unqualified.

## Purpose

Exercise the real Commitments frontend inside a temporary AppContainer package. The host intercepts WebView2 requests for `https://bhg.local` and forwards bounded HTTP/1 requests over a package-scoped named pipe. Its HTTP client disables system proxy use, and its only connection callback opens that named pipe. Go verifies the OS-reported package SID and exact launched PID before the shared BHG HTTP handler receives a request. After every HTTP connection closes, the broker reuses the same pipe instance and checks the exact PID and package SID again before it accepts a reconnect.

## Environment

- Windows 10.0.26200.0
- Go 1.27.2 windows/amd64
- .NET SDK 10.0.403
- Microsoft Edge WebView2 Runtime 156.0.4314.58
- Microsoft.Web.WebView2 NuGet package 1.0.4314.35, restored in locked mode
- A randomized synthetic package family was generated and registered for each run; the test removed its package registration and profile during cleanup.
- A post-run inventory found zero `BHG.WindowsIsolationProbe.*` packages registered.

## Acceptance

Command: `powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/test-windows-isolation-package.ps1`

The packaged UI acceptance test was run three consecutive times against the final reconnect implementation. In each run it deliberately set the test HTTP server idle timeout to five seconds, waited nine seconds between API reads, then required at least two verified pipe connections. The exact-process IPC integration also uses a request/acknowledgement handshake: the synthetic AppContainer process remains alive until the broker has accepted its connection, verified the PID and package SID, read the probe, and acknowledged it. This prevents process scheduling from making the test pass or fail based on whether the probe exits before verification completes. The browser ran the normal `/commitments/` seasonal landing page; on November 2, 2026, its active theme was `veterans`. The test read the shared BHG emblem image from the rendered DOM and required it to be complete with a nonzero natural width and a source URL under the packaged app's asset path.

| Check | Result |
|---|---|
| Exact launched AppContainer process accepted on package-scoped pipe | PASS |
| Unlaunched same-package peer rejected before it could issue a request | PASS |
| Shared BHG API handler served only after exact process verification | PASS |
| Packaged WebView2 loaded `/commitments/` at `https://bhg.local` and rendered the React root | PASS |
| Commitments JS, CSS, favicon, and Veterans seasonal logo loaded over the bridge | PASS |
| Rendered page theme and BHG logo image verified from DOM (`theme=veterans`, `naturalWidth > 0`, local asset URL) | PASS, 3/3 runs |
| Public security-boundary response passed through the WebView2 bridge | HTTP 200 |
| Five-second idle expiry recovered after the nine-second wait using a second connection on the same reserved pipe instance | PASS, 3/3 runs |
| Protected Workbench route remained locked after reconnection | HTTP 409; `sensitive_authorization_available=false` |
| Synthetic temporary AppContainer profile file isolation | FAIL: unrelated same-user process could read and write it |

Each successful run reported `pipe_connects=2` and `bridge_failure=none`. The UI result reported title `BHG Commitments`, origin `https://bhg.local`, path `/commitments/`, theme `veterans`, and the loaded asset `https://bhg.local/commitments/assets/bhg-veterans-bolt-CZX36LiT.png`. The test host ran minimized and hidden from the taskbar. It did not launch the regular interactive `bhg packaged-ui` command or capture a screenshot.

## Debugging and limits

Earlier idle runs intermittently returned 503 because the broker HTTP listener accepted only one pipe connection; after that client stream closed, the host's next `NamedPipeClientStream` connection timed out. The broker now keeps the original pipe instance reserved, disconnects the prior stream, and re-verifies the exact retained process before accepting a new stream. The WebView2 bridge also retains each request until its response body has been consumed. Forced-expiry runs exercise the recovery path instead of relying on timing-dependent client behavior.

Hosted Build and Test run 41472789478 for commit `4f1afd8` exposed a separate timing race in `TestInstalledPackageConnectsToPackagePipe`: the synthetic client exited after writing its probe, before the broker's exact-PID liveness check completed. The test now requires the broker acknowledgement before that process exits. The complete Windows package harness passed three consecutive local runs after this correction. The hosted rerun is the next verification step.

The first run with a DOM logo assertion failed that assertion while the bridge and application requests passed. The check queried the Workbench-only `.wb-brand-emblem` class, but this launch intentionally renders the seasonal landing page; both surfaces expose the shared `.bhg-brand-emblem` class. The acceptance now inspects the shared component and records its loaded asset URL. Three consecutive corrected runs passed; no application change was needed for this selector mismatch.

- The temporary package name and publisher are generated for isolation tests. There is no pinned BHG package family, production signature, clean-machine installer, or update/recovery package.
- The `bhg packaged-ui` command is still an integration prototype; it accepts a package family and app ID at launch and runs an in-process synthetic broker. It is not a publisher-pinned service.
- The WebView2 browser bridge is not owner verification. The shared API correctly reports `unpackaged-development`, and protected routes remain locked.
- AppContainer profile files are readable and writable by another process running as the same Windows user. This fails the selected same-user threat target and cannot serve as a product vault.
- WebAuthn enrollment/assertion, trusted action display, service-owned protected state and keys, restart recovery, and full UI visual/keyboard acceptance remain open.
- Temporary integration packages and profiles were removed. No PayPal endpoint was called; normal provider dispatch remains disabled.
