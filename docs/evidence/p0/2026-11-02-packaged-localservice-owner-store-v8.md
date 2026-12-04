# Packaged LocalService owner-store checkpoint v8

## Result

Hosted Build and Test run [41547722254](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41547722254) and Text Integrity run [41547722275](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41547722275) passed for commit `af5b17b00e7021e0f174ca30fbfb4b55269394a4`. Private acceptance artifact [13190635123](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41547722254/artifacts/13190635123) is the retained product-run report.

- Installed test-signed package SHA-256: `1a39a53525f0474c04f37d6a2ad4447784b12ce42756f0db70da4d2af2fd57e5`.
- Product service executable SHA-256: `7b30003252d28bb301a49eedf3b385c75f52f92223c307f70c4da9c7a280083c`.
- The service ran as restricted `NT AUTHORITY\LocalService`.
- The installed broker passed client impersonation, configured owner SID, full-trust, live-process, exact installed-image, and package-family checks. The retained identity event reports `impersonation_reverted=true` before HTTP handling.
- Initial and post-restart requests through the packaged UI returned `GET /api/v1/security-boundary = 200`, `GET /api/v1/workbench = 409` (expected fail-closed), and `GET /healthz = 200`; the execution ledger was `ready-synthetic-only` in both phases.
- SCM restart succeeded. The two retained broker process handles signaled clean exit 0 in 6 ms and 48 ms.
- The unpackaged same-user peer, same-package AppContainer peer, and same-user marker-root enumeration were denied.
- Provider dispatch, invoice sending, and payment recording remained disabled.

## Interpreting Win32 5

The report contains an `OpenProcess` denial under the reverted LocalService token: Win32 5 (`ERROR_ACCESS_DENIED`), requested access `PROCESS_QUERY_LIMITED_INFORMATION|SYNCHRONIZE`, mask `0x00101000`. This is a post-authentication least-privilege baseline, not a failed broker verification. The verifier had already impersonated the named-pipe client, opened and inspected the exact process with those minimal rights, completed the owner/full-trust/image/package checks, reverted impersonation, and accepted the pipe. The real packaged UI requests then succeeded. Expanding the broker process DACL to make the baseline succeed would grant the service rights that the working authenticated request path does not need.

The earlier LocalService ledger failure was distinct: run `41541814355` recorded `ledger_open`, `mkdir`, Win32 5 because the runtime-marker directory resolved under the interactive user's configuration directory. Provisioning a service-owned sibling marker root fixed that failure; the later v7 and v8 hosted runs reported `ready-synthetic-only` before and after service restart.

## Remaining observability defect and next experiment

The v8 product flow itself passed. Its broker-log read step still reported a PowerShell `RuntimeException` with HResult `0x80131501`; the report did not preserve an inner exception or native Windows code. This is an acceptance-harness observability defect, not a broker/service connection failure. The v9 candidate changes the file read to `.NET File.ReadAllText`, retains its exception chain, native code, file attributes/length, and requested `GENERIC_READ`/`FILE_SHARE_READ`, and records explicit failure stages.

The same v9 run also checks that the installed UI can read owner-verification status and obtain enrollment options requiring user verification, and that the same-user harness cannot read `owner-auth.db` or `execution.db`. A headless runner cannot enroll the real owner credential or complete the Windows Hello ceremony. A passing v9 result qualifies those service/store/API boundaries only; the owner must still complete the visible ceremony and exact synthetic action on the installed local app, followed by restart recovery of that nonempty record.
