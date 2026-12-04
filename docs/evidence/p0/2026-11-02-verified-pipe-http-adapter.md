# Verified package-pipe HTTP adapter

- Date: 2026-11-02
- Scope: Windows transport component only
- Status: tested integration seam; not signed-package or P0 qualification

## Change

`PackagePipe.ServeHTTP` now accepts the endpoint using the existing retained-process binding, then adapts the accepted Windows message-mode named pipe to a single-session `net.Listener` for a dedicated `http.Server`. `PackagePipe.Accept` checks the OS-reported client PID against the exact live process retained by the broker before `http.Server` receives the connection, so the HTTP parser and application handler do not see bytes from a rejected same-user peer. After identity verification, the server handle switches to byte read mode so HTTP sees a byte stream while the pipe remains message-type. The adapter supports serialized reads/writes across pipe message boundaries, cancellation through connection close, and read/write deadlines. It requires an explicit handler, positive request/connection timeouts, and a bounded header limit of at most 1 MiB.

The adapter can host the current BHG `http.Handler`; it is not called by `cmd/bhg` and does not replace the development loopback server. The signed package, native/WebView client bridge, package-specific Host/Origin policy, protected storage, OS WebAuthn, and credential boundary remain open. Do not treat this adapter as production authorization or as proof that same-user protected state is isolated.

## Verification

- `go test ./internal/platform/windowsisolation -run 'TestPackagePipeServesHTTPOnlyAfterVerifiedAccept|TestPackagePipeRejectsSameUserPeerBeforeDataAccess' -count=5` passed on the Windows host. The HTTP test first races an unrelated same-user process against the pipe and verifies the application handler stays untouched, then accepts the exact expected PID, sends a synthetic 70 KiB request body through a real Windows named pipe into a Go handler, and reads its response.
- `go test ./internal/platform/windowsisolation -run '^TestPackagePipeServesProductionAPIOnlyAfterVerifiedAccept$' -count=1` passed on the Windows host. This regression sends the real `internal/experience/api` handler through the verified pipe: an unrelated same-user process is rejected first, then the exact expected PID reaches `GET /api/v1/workbench` and receives the expected 409 because same-user isolation and OS-backed user verification remain unqualified. This proves component-level API composition and fail-closed routing only; it does not connect the adapter to the broker or packaged UI.
- `go test ./internal/platform/windowsisolation -count=1` also passed, including `TestVerifiedPipeReadHonorsDeadline`, which confirms a blocked read returns a timeout.
- `scripts/test-windows-isolation-package.ps1` passed. Its temporary unsigned AppContainer process sent the same 70 KiB HTTP request through the adapter and received the handler response. The existing package activation and same-package-peer tests passed. The profile probe again found that another same-user process could read and overwrite a synthetic file in the AppContainer profile; that directory is not protected storage.
- The harness removed the temporary package registration, package data, and temporary executable. No signed BHG package was built, no production packaged UI was launched, no credential was accessed, and no provider endpoint was called.

## Remaining qualification

Wire the adapter into the signed broker and packaged UI client, ensure the packaged UI's Host/Origin behavior is explicit, then test the complete product request path. Repeat same-user, wrong-package, cancellation, request-size, timeout, update, and supported-Windows-version checks. The temporary AppContainer probe does not qualify a signed BHG package or protect state stored under its profile. Protected-state ownership and owner verification remain required before sensitive routes can be enabled. The frozen 50-row P0 manifest is unchanged; all cases remain `NOT_TESTED`, PayPal dispatch remains disabled, and the candidate review packet remains unadopted.
