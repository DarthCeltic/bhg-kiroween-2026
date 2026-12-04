# Packaged LocalService owner-store v9 harness failure

## Result

Hosted Build and Test run [41551399442](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41551399442) failed on Windows; Ubuntu and race jobs passed. Text-integrity run [41551399440](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41551399440) passed. The private acceptance report is artifact [13191893033](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41551399442/artifacts/13191893033), tied to commit `d87094d1bbf4d817d4741ace170d887ae899515e`; report SHA-256 is `2e352c77b67bb28399565f5c31b0452796d8cd872239c9ae7f3a4377c490a4d5`.

- The test-signed package installed with package SHA-256 `c6a77c317d65e6ca76741a1bfcce5b91997f06d017887001ede59ea054d3adb0`.
- The copied and signed service executable SHA-256 was `88f18af99e57389ca52e3e41ad5040317ce8a55d15fb05b3fcfb8d5a84857328`.
- The service started as `NT AUTHORITY\LocalService` with a restricted service SID, and the service-owned state root was initialized.
- Acceptance failed at `install_restricted_localservice` before any broker connection. PowerShell reported `Test-Path : Access is denied` while checking `owner-auth.db` with `-PathType Leaf` from the same-user acceptance process.
- The exact failure stage and operation are visible in the Windows job log. The report did not retain a numeric Win32 code or requested access mask for this `Test-Path` call. No pipe handshake, UI request, peer-denial test, restart, or owner ceremony ran in this attempt.

## Interpretation and next experiment

This was a harness error, not evidence of a broker or LocalService connection failure. The service-owned parent path is intentionally unreadable to the same-user process; querying file metadata there was an invalid preflight. Do not broaden the service-state ACL to make `Test-Path` succeed.

The v10 acceptance now proves the two databases are open and usable through the packaged UI first: owner-verification status/enrollment options must return 200 and the health API must report `ready-synthetic-only`. It then attempts a direct `CreateFileW` open with `GENERIC_READ` (`0x80000000`), `FILE_SHARE_READ`, and `OPEN_EXISTING`, retaining the exact Win32 result. It repeats the file-open denial after service restart. This makes the next run test the real intended boundary while preserving API, broker, restart, and error diagnostics.

The unrelated LocalService `OpenProcess` diagnostic remains after impersonation reversion and requests `PROCESS_QUERY_LIMITED_INFORMATION|SYNCHRONIZE` (`0x00101000`). Earlier hosted v8 completed authenticated API requests with `impersonation_reverted=true`; its post-revert Win32 5 is not a handshake failure and must not be addressed by granting broader process access.

Owner WebAuthn enrollment, a protected synthetic action, and recovery of a nonempty owner-authored record remain untested. Provider dispatch, invoice sending, and payment recording remain disabled.
