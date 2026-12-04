# Packaged LocalService owner-store acceptance, v11

**Status:** hosted acceptance passed for the packaged service/API and empty-state restart; owner verification and a nonempty protected action remain untested.

**Commit:** `5cec647e53d2042c94b82be28e14874887fa292f`
**Workflow:** [Build and test run 41555610296](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41555610296)
**Text-integrity run:** [41555609738](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41555609738)
**Private report artifact:** [13195066576](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41555610296/artifacts/13195066576)
**Acceptance JSON SHA-256:** `5589cf9c25b447ec2838e88c5374243241cdf7e883144f1270a184a730c2ec24`

## Candidate and observed behavior

- Test-signed package SHA-256: `e163228823fd61e5f31a57533a3af716bc03cbab3b6351bcb9229a1e0cd4539e`.
- Restricted LocalService executable SHA-256: `da262e80c0ff57360cc4457036b4fdcd1355d4a077fab37f2827d04949c19000`.
- Installed package family: `DarthCeltic.BHG_h07t72chj3gsy`; the acceptance service used restricted LocalService and initialized its state and runtime-marker roots.
- Before and after service restart, the packaged UI loaded `https://bhg.local/commitments/` and the Veterans bolt logo. The bridge reported no failure. API results in both phases were security-boundary `200`, owner-verification status `200`, UV-required enrollment options `200`, locked Workbench `409`, and health `200`; the ledger was `ready-synthetic-only`, sensitive authorization was false, and provider dispatch was disabled.
- The service reopened both protected databases through the authenticated API. A same-user `CreateFileW` read attempt against each database was denied with Win32 `5` (`ERROR_ACCESS_DENIED`) both before and after restart. Each probe requested `GENERIC_READ` (`0x80000000`), `FILE_SHARE_READ`, and `OPEN_EXISTING`. The corrected report now has both post-restart denial-summary fields set to `true`.
- The unpackaged same-user pipe peer, same-package AppContainer peer, and same-user marker-root enumeration were denied. Both legitimate broker activations exited `0`.
- The service recorded the legitimate broker passing client impersonation, configured owner SID, full-trust, live-process, installed-image, and package-family checks. `impersonation_reverted=true` was recorded before application handling on both launches.
- A separate post-reversion service-token `OpenProcess` diagnostic returned Win32 `5` for `PROCESS_QUERY_LIMITED_INFORMATION|SYNCHRONIZE` (`0x00101000`). That is a least-privilege diagnostic after impersonation has ended; the authenticated request path had already passed while evaluating the client token. A rejected test peer also generated one `image_mismatch` event with no Win32 error; it was denied as expected.

## Win32 contract review

`productServicePipeListener.Accept` reads the first request byte before calling the verifier. The verifier pins the goroutine to its OS thread, calls `ImpersonateNamedPipeClient`, performs identity checks, and has a deferred `RevertToSelf` on every post-impersonation return path. If reversion fails, the service process exits rather than allowing `net/http` to recover a panic and reuse the impersonated thread. `Accept` returns the verified connection to the HTTP server only after that verifier returns and its deferred reversion has run. The actual process handle requests `PROCESS_QUERY_LIMITED_INFORMATION|SYNCHRONIZE` to read the exact image/package identity and wait on the live PID; the reported service-token probe is deliberately separate from that client-impersonated check. Microsoft documents the named-pipe impersonation and reversion contract in [Impersonating a Named Pipe Client](https://learn.microsoft.com/en-us/windows/win32/ipc/impersonating-a-named-pipe-client), [`ImpersonateNamedPipeClient`](https://learn.microsoft.com/en-us/windows/win32/api/namedpipeapi/nf-namedpipeapi-impersonatenamedpipeclient), [`RevertToSelf`](https://learn.microsoft.com/en-us/windows/win32/api/securitybaseapi/nf-securitybaseapi-reverttoself), and [`OpenProcess`](https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-openprocess).

## Limits and next acceptance

The headless runner enrolled no owner credential and completed no protected action. Both pre- and post-restart reports correctly show `owner_credential_enrolled=false` and `owner_synthetic_action_completed=false`; this is empty-state service recovery only. It does not prove Windows Hello/FIDO presence, a nonempty receipt surviving restart, assertion replay rejection through the installed UI, human visual acceptance, or resistance to same-user code injection. It does not qualify the AppContainer profile as a same-user storage boundary or make this database a product vault. The owner ceremony and nonempty restart check must be completed on the owner's signed-in Windows account before F01/F02 can pass. Provider dispatch, invoice sending, and payment recording remain disabled.
