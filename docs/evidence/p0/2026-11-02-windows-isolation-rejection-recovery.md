# Windows isolation rejection recovery check

- Date: 2026-11-02
- Scope: component and temporary unsigned package probe only
- Status: engineering evidence; not signed-package or P0 qualification

## Change

The package IPC listener now disconnects an unexpected same-logon client before reading or returning application data, then re-arms the same pipe for the exact broker-launched process. Each accept sequence permits at most eight rejected clients; reaching that limit closes the endpoint and returns `ErrPipeRejectedClientLimit`. A disconnect error also closes the endpoint. This recovers from a single connection race and bounds the accept loop. It does not guarantee availability against repeated same-user connections.

## Verification

- API basis: Microsoft's `DisconnectNamedPipe` contract says unread data is discarded and the server must disconnect the prior client before reusing the instance with `ConnectNamedPipe`. See [DisconnectNamedPipe](https://learn.microsoft.com/en-us/windows/win32/api/namedpipeapi/nf-namedpipeapi-disconnectnamedpipe) and [ConnectNamedPipe](https://learn.microsoft.com/en-us/windows/win32/api/namedpipeapi/nf-namedpipeapi-connectnamedpipe).
- `go test ./internal/platform/windowsisolation -count=1` passed on the Windows host. The same-user child wrote a synthetic request, received no response, and the exact broker process then connected through the same listener.
- `scripts/test-windows-isolation-package.ps1` passed both registered-package integration tests. The unlaunched same-package process connected first and received no response; after its rejection, the broker-launched process connected through the same pipe and the harness read the expected fixed synthetic marker.
- The temporary package executable and registration were created only for the script run. The script removed its registration, package data, and temporary files. Before execution, the computed package probe path was verified beneath `%TEMP%`, and the package-data root was verified beneath `%LOCALAPPDATA%`.
- Hosted runs [41398158571](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41398158571) and [41398632810](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41398632810) passed Ubuntu build/test and the Go race suite. The Windows Go suite exposed a separate headless AppContainer test-helper issue: `cmd.exe timeout` returned exit code 1, and a PowerShell `Start-Sleep` helper exceeded the test's five-second completion window. Run [41399006827](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41399006827) also passed Ubuntu build/test and the race suite but confirmed that the existing test incorrectly required the helper command to exit with status 0. The test now checks that the AppContainer process remains live after the context deadline, then waits for completion without asserting the unrelated helper exit status. Ten focused repetitions, the full local Windows Go suite, the full race suite, vet, build, module tidy check, both frontend builds, P0 candidate integrity, and text-integrity gates pass. On commit `cf93e42`, [hosted build/test and race run 41399614993](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41399614993) passed Windows, Ubuntu, and race jobs; [text-integrity run 41399615090](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41399615090) passed as well.

## Limits

The probe is unsigned and synthetic. The listener is not connected to BHG's API, protected source/receipt state, credential store, grants, or owner verification. No stable signed BHG package or production ACL was tested. Repeated same-logon attempts can exhaust the eight-rejection limit and deny service. The frozen 50-case manifest is unchanged, all P0 rows remain `NOT_TESTED`, the candidate v0.6 remains unadopted, and provider dispatch remains disabled.
