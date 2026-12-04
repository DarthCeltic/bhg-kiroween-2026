# Windows isolation component spike

**Status:** component implementation and current-host probe only. This is not a P0 acceptance result, production package qualification, or owner adoption of a test mapping.

**Verification date:** 2026-11-02.

## Implemented

`internal/platform/windowsisolation` now contains:

- `BindAppContainerProcess` duplicates and retains the broker-held process handle, then verifies the process token is an AppContainer with the configured package SID.
- `LaunchAppContainerProcess` starts a process with an AppContainer SID, no added capabilities, no inherited handles, and a package-scoped environment block. The retained process handle is bound only after the token SID check succeeds.
- `LaunchPackagedAppContainer` activates a registered package by AUMID and verifies the activated process has the SID derived from that package family name. The caller must ensure the package declares `uap10:SupportsMultipleInstances`; the function does not inspect the manifest, install, sign, or qualify the package.
- `NewPackagePipe` creates a random unqualified local named-pipe endpoint with one message-mode instance, 64 KiB buffers, a protected DACL, non-inheritable handle, and remote-client rejection. The DACL grants only the current logon SID and exact AppContainer package SID, each the minimum `0x12019b` client mask. The logon SID covers the normal token access check and scopes the endpoint to the login session; the package SID covers the AppContainer restricted-token check.
- `PackagePipe.Accept` returns the server handle only after the OS-reported client PID matches the PID from the retained broker-launched process handle and that process remains live with the expected package SID. It does not read or dispatch application data before that check.

## Verification performed

`go test ./internal/platform/windowsisolation -count=1` passed on the current Windows host. It covers effective DACL readback, pipe shape and buffer limits, matching and mismatching PID behavior, rejection of an ordinary same-user peer before the verified application handle is exposed, an ordinary process failing the AppContainer check, AppContainer process lifecycle, cancellation, clean exit, and omission of a synthetic broker-environment sentinel.

`.\scripts\test-windows-isolation-package.ps1` passed in four consecutive runs on this Windows host. It builds a synthetic Go probe, registers a temporary unsigned loose AppX package for the current user with `uap10:SupportsMultipleInstances="true"`, and activates it by AUMID. While the first probe instance remains alive, a second activation returned a distinct PID. The test checked that the broker and authorized package process share the same user/logon SIDs, checked that the token AppContainer SID equals the SID derived from the package family name, and verified that the authorized process opens the endpoint and sends a fixed synthetic marker that the broker reads only after PID verification. The script removes the temporary package registration, package data, generated executable, and files in `finally`.

The same-user process test demonstrates the current boundary precisely: a process in the same logon session can open the pipe through the logon-SID ACE and can write before the server checks its PID. `Accept` then identifies the unexpected PID, closes the endpoint, and returns no verified handle; application code reads no request and sends no response. A same-user peer can still race or disrupt availability, so this does not claim same-user denial of service protection.

The temporary-package same-package probe launches an expected process and a second process with the same AppContainer SID. The second process can connect and write its synthetic marker, but Accept rejects its different OS PID, returns no verified channel, and sends no response bytes. This exercises the component boundary only; it does not test protected BHG state or prove that any P0 row passed.

The IPC experiment exposed a namespace difference. `\\.\pipe\LOCAL\...` returned `ERROR_FILE_NOT_FOUND` from the temporary packaged client in this unpackaged-broker layout, even when the temporary diagnostic used broader rights and omitted remote-client rejection. The unqualified `\\.\pipe\BHG-...` endpoint with the final logon-SID/package-SID DACL passed. Microsoft's general packaged-app IPC guidance recommends `LOCAL\` pipe names; Microsoft's named-pipe security guidance describes using a logon SID to scope access to a login session. This observed layout-specific behavior must be verified against BHG's final signed package and supported Windows versions before production qualification: [packaged-app IPC guidance](https://learn.microsoft.com/en-us/windows/apps/develop/communication/interprocess-communication), [named-pipe security and access rights](https://learn.microsoft.com/en-us/windows/win32/ipc/named-pipe-security-and-access-rights), [AppContainer launch guidance](https://learn.microsoft.com/en-us/windows/win32/secauthz/implementing-an-appcontainer), and [GetNamedPipeClientProcessId](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-getnamedpipeclientprocessid).

## Still open

- No stable BHG AppContainer identity, signed production package, package-update or recovery path, or supported-Windows-version matrix exists. The integration package is temporary and developer-registered only.
- The same-package adversarial test uses a temporary unsigned probe identity; no test against real protected BHG data or authority state exists. Production package identity and the supported Windows matrix remain unqualified.
- The primitive is not wired into the Go core, Commitments UI, or any provider path. There is no framed request protocol, production broker, protected state store, or credential store.
- No WebAuthn challenge, exact-action approval binding, or package-private credential storage exists.
- A same-logon process can race the one-shot endpoint and cause denial of service even though it cannot obtain a verified application channel. Availability hardening remains open.
- This spike does not qualify P0 privacy, change the frozen 50-case manifest, adopt the v0.5 review candidate, run the mapped suite, or change provider gates. All P0 rows remain `NOT_TESTED`; provider dispatch remains disabled.
