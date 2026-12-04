# Packaged LocalService ledger failure

Result: the installed packaged UI authenticated to the restricted LocalService broker and made real API requests, but the service execution ledger reported unavailable. Service restart, owner verification, and protected mutation did not run.

## Exact run

- Commit: `e5d8456d0409d04c0c98261445b2fd549642a554`
- Hosted run: [Build and test 41539697330](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41539697330)
- Private retained report: [artifact 13186426332](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41539697330/artifacts/13186426332)
- Installed package SHA-256: `db3a7f6f5a29f3ead60d3133a9f3f5ee396a5807f55235857cf23bc7b58ffee9`
- Installed service executable SHA-256: `03d1b50acce2a5779acdf94d13172b81ef4e6d0896ecb32b65e5fa30e8c4dc0e`
- Service identity: `NT AUTHORITY\LocalService`, restricted service SID

## What this proves

The same-package denial fixture passed after it began holding the activated AppContainer process until the harness released it. The prior `OpenProcess` Win32 87 (`ERROR_INVALID_PARAMETER`) therefore came from the test helper exiting before identity binding, not from the service's normal client verification.

The legitimate packaged broker activated as PID 5104 and was authenticated by the service. Event 202 retained successful client impersonation, owner SID, full-trust, live-process, installed-image, and package-family checks, with `impersonation_reverted=true` before HTTP handling. The rendered UI loaded the Veterans bolt logo and made these real requests over the packaged bridge:

| Request | Result | Duration |
| --- | ---: | ---: |
| `GET /api/v1/security-boundary` | 200 | 9 ms |
| `GET /api/v1/workbench` | 409, expected while owner authorization is unqualified | 5 ms |
| `GET /healthz` | 200 | 4 ms |

The broker exited normally with code 0. The service token's separate post-authentication `OpenProcess` baseline was denied with Win32 5 (`ERROR_ACCESS_DENIED`) for `PROCESS_QUERY_LIMITED_INFORMATION|SYNCHRONIZE` (`0x00101000`). This is a diagnostic-only probe: the service had already authenticated the broker under client impersonation and returned all three responses.

## Exact remaining failure

The acceptance failed at `initial.ui_acceptance`: `/healthz` returned `execution_ledger=unavailable`, where the harness requires `ready-synthetic-only`. The service did not restart, so persistence recovery is not proven. The report does not yet distinguish `OpenLedger` initialization from the subsequent restore/quarantine check. Provider dispatch, invoice sending, payment recording, and owner-sensitive routes remained disabled.

## v3 diagnostic-window attempt

- Commit: `ea3e334d0ec66cdcc706eaab3931cfbe82fdd92e`
- Hosted run: [41541487374](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41541487374)
- Private report: [artifact 13187062736](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41541487374/artifacts/13187062736)

The installed restricted service authenticated the broker and returned security 200, workbench 409, and health 200; both same-user denial checks passed, and the broker exited 0. The report retained no storage diagnostic because the harness set its event-log start time after the setup script had already started the service. This proved a harness timing defect; it did not reveal the filesystem cause.

## v4 decisive diagnostic

- Commit: `1377eacefbd39db6d2cd74abe52e79c536484dfa`
- Hosted run: [Build and test 41541814355](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41541814355)
- Private report: [artifact 13186708003](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41541814355/artifacts/13186708003)
- Package SHA-256: `2ddf879f59b1fc8ff6fa2d85291de42de28c1d9bd2c9ccfdc57748d64994d22a`
- Service executable SHA-256: `83139aee62a27e8bfccc2fb21841027cf3c60baa93718e99d58927f803d0b015`

Event 203 captured the startup failure under the actual restricted LocalService service: `stage=ledger_open`, Win32 5 (`ERROR_ACCESS_DENIED`), `file_operation=mkdir`, SQLite code 0. Source tracing identifies the unprovisioned operation: `runtimeMarkerPath` attempts to create `UserConfigDir\BHG\execution-runtime`, while setup provisioned the ledger at `...\BrainHousingGroup\BHGProtectedService` with a restricted service-SID ACL. The marker directory was outside that ACL-protected root, so the restricted token could not create it. The UI still authenticated and returned security 200, locked workbench 409, and health 200; event 202 reports `impersonation_reverted=true`; the broker exited 0. Both unauthorized same-user pipe peers were denied. The acceptance failed at `initial.ui_acceptance` before restart, so ledger recovery remains unproven.

## v5 preflight-only failure

- Commit: `ae211841f00d8c3a2458b77cbbeda37e3c60eb03`
- Hosted run: [41544183754](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41544183754)
- Private report: [artifact 13187752220](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41544183754/artifacts/13187752220)

This attempt did not install or start the service. The acceptance timeline stops at `harness_preflight` with `Parameter set cannot be resolved using the specified named parameters`; package/service hashes are empty, and every service, API, and restart field is false or null. Windows PowerShell 5.1 rejected `Split-Path -LiteralPath $serviceDataRoot -Parent`. The exact call fails under the local `powershell.exe` too. This is a harness compatibility result only; it says nothing about the marker-root ACL repair.

## v6 marker-root and restart result

- Commit: `f63381f255b8419f70dda475fee574b6d061e495`
- Hosted run: [41544993815](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41544993815)
- Private report: [artifact 13189435372](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41544993815/artifacts/13189435372)
- Installed package SHA-256: `45f7750ccc64c6463b6df3958559d3770608ffbe8bbc5117890c5652b046c86a`
- Installed service executable SHA-256: `eef37aaab58a00688d3a41d1a908130d23ebb1703ccf9e9b564a2ce432563fbf`

The v6 run passed PowerShell preflight, installed the test-signed package, and ran the service as restricted `NT AUTHORITY\LocalService`. The data and sibling marker roots were initialized; same-user enumeration of the marker root was denied; unpackaged and same-package pipe peers were denied. The packaged UI authenticated its broker to the service with all identity checks and `impersonation_reverted=true`. It received security 200, workbench 409, and health 200 both before and after SCM restart; `execution_ledger=ready-synthetic-only` in both phases. The service token's post-authentication `OpenProcess` baseline still returned Win32 5 for `PROCESS_QUERY_LIMITED_INFORMATION|SYNCHRONIZE` (`0x00101000`); this separate baseline did not prevent authenticated requests.

The test stopped at `post_restart.ui_report`, not at ledger initialization or the service connection. Immediately after the WebView2 host wrote its report, the retained broker process handle still reported running. The acceptance cleanup observed that same activation PID exit with code 0 about 0.3 seconds later. Thus v6 proves service ledger open/reopen/readiness after restart, but not a nonempty user-authored synthetic record surviving restart, owner verification, or a protected action.

## v7 diagnostic finding

V7 resolved the v6 broker-exit timing failure: a bounded `WaitForSingleObject` on the exact retained activation handle observed exit code 0 in both packaged runs. Do not reopen that diagnosis unless a later run records a new failure. The report's broker-log reader still failed with `System.IO.IOException` HResult `0x80131501`, while service identity events and UI API observations were retained.

## v7 installed-service result

- Commit: `e6b9f612336f9cd088e3bc92c9ab86b5f30a2ba6`
- Hosted build/test: [41546375618](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41546375618), all three jobs passed
- Text-integrity: [41546375728](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41546375728), passed
- Private acceptance report: [artifact 13189595694](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41546375618/artifacts/13189595694)
- Installed package SHA-256: `8540ecec1e9ff091ba481bca2e9d90759c79fe833410a4896b68c3213462b342`
- Installed service executable SHA-256: `6e2bdd7c87ac496a86a8f74374c1d76fd1cc63aa2aabc21a659d814c9ba050a5`

The test-signed package connected its legitimate broker to the installed restricted `NT AUTHORITY\LocalService` service. Data and marker roots initialized; same-user marker-root enumeration, unpackaged pipe access, and the same-package AppContainer peer were denied. The legitimate broker passed client impersonation, configured owner SID, full-trust token, process state, installed image path, and package-family checks; event 202 records `impersonation_reverted=true` before HTTP handling. Initial and post-restart UI requests returned security 200, workbench 409, and health 200; `/healthz` reported `ready-synthetic-only` in both phases. The service restarted successfully. `WaitForSingleObject` on the exact retained activation handle recorded exit code 0 after 6 ms for the initial broker and 54 ms after restart, resolving the v6 acceptance timing failure.

The service-token diagnostic after authentication still records `OpenProcess` Win32 5 with requested `PROCESS_QUERY_LIMITED_INFORMATION|SYNCHRONIZE` (`0x00101000`). This post-revert diagnostic did not block broker authentication or the API requests. It must remain clearly distinguished from the successful client-impersonated identity checks. The broker log reader also failed twice with `System.IO.IOException` HResult `0x80131501`; the acceptance timeline retained those failures but no broker log contents. This is a harness evidence gap, not an API/identity failure.

Qualification remains limited: `webauthn_available=true` only means the packaged browser exposes the WebAuthn API; `owner_verification` is `unqualified`, `sensitive_available=false`, and the protected workbench correctly returned 409. No nonempty user-authored synthetic action was persisted, so `ready-synthetic-only` proves ledger open/reopen, not record recovery. F01/F02 cannot close until the real owner ceremony, protected synthetic UI action, durable record, restart readback, and same-user denial evidence are retained together.

## Next experiment

V8 searches the exact AppContainer Temp directory used by the UI report before general temp paths and records a sanitized exception type, HRESULT, and error category if the broker log still cannot be read. This is an acceptance-observability check. In parallel, implement the actual owner WebAuthn enrollment/assertion and trusted action summary while protected routes remain locked; then add one exact synthetic action and verify its durable record through a real service restart. Ledger readiness alone is not record-recovery evidence.

## Qualification limits

This is a hosted test-signed package with a synthetic CI publisher, not an owner-signed release. Owner verification, a protected synthetic action, restart recovery, production storage qualification, and the full P0 suite remain open. All 50 P0 rows remain `NOT_TESTED`; PayPal dispatch, invoice sending, and payment recording remain disabled.
