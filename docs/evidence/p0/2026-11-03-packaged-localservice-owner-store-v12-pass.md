# Packaged LocalService owner-store acceptance, v12

**Status:** automated installed synthetic owner journey, nonempty service-restart recovery, replay rejection, and same-user database-read denial passed. Physical owner verification and the general Workbench remain unqualified.

**Commit:** `41b6bfd1efab289ae8e1e8289daf539f64fcf208`
**Build and Test:** [run 41661932289](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41661932289)
**Text Integrity:** [run 41661932141](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41661932141)
**Private product report:** [artifact 13242997551](https://github.com/DarthCeltic/brain-housing-group/actions/runs/41661932289/artifacts/13242997551)
**Product report JSON SHA-256:** `32e66f3f580b7dc9919fd914552723feccbbaa100b35554befcac7d79e7bac71`
**Test package SHA-256:** `6305104de77542f9c8b4b5dfef558de562ea4030638a5029817a86af9e23f24d`
**Restricted service executable SHA-256:** `635d2d3e75173bdae43aea62a27eb0d14be90a81d1fbf22f469be0c4d852cd60`
**Artifact retention:** 30 days from the workflow run; repository and report are private.

## Candidate and observed behavior

- The product report identifies the exact commit, package family `DarthCeltic.BHG_h07t72chj3gsy`, package SHA-256, service executable SHA-256, AppContainer SID, and restricted service SID configuration.
- The real installed Commitments UI loaded at `https://bhg.local/commitments/` with the BHG Veterans bolt logo. Before and after restart, the security-boundary API and owner-status API returned 200, health returned 200, and the general protected Workbench remained locked at 409.
- The UI enrolled one temporary WebView2 CDP virtual CTAP2 platform authenticator, displayed the exact built-in synthetic action and payload/evidence digests, confirmed it, and showed the saved result. The installed broker authenticated to the restricted `LocalService` service. The service restarted; the UI recovered the same nonempty record afterward.
- Replaying the captured completion body through the packaged broker after service restart returned HTTP 409. A subsequent status read returned 200 and the original action remained present.
- Before and after restart, same-user `CreateFileW` requests for `owner-auth.db` and `execution.db` asked for `GENERIC_READ` (`0x80000000`), `FILE_SHARE_READ`, and `OPEN_EXISTING`; each was denied with Win32 5 (`ERROR_ACCESS_DENIED`). The marker root, unpackaged service-pipe client, and same-package AppContainer pipe peer were also denied.
- The legitimate broker passed client impersonation, configured owner SID, full-trust, live-process, installed-image, and package-family checks. The service recorded `impersonation_reverted=true` before application handling. The service's separate post-reversion process-open diagnostic was denied with Win32 5 for `PROCESS_QUERY_LIMITED_INFORMATION|SYNCHRONIZE` (`0x00101000`); it did not prevent the authenticated UI/API requests.
- Registered WebView2 integration logs agree that the browser, AppHost, and verified pipe observed the cookie-bridge probe as `GET`; request-cookie forwarding, HttpOnly `Set-Cookie` round-trip, script invisibility, bundle GET, and idle reconnect all passed on this run.

## Limits and next acceptance

- The authenticator was a software virtual CTAP2 platform authenticator. `physical_owner_presence=false`; Owner did not enroll or verify with physical Windows Hello/FIDO. This is automated UI acceptance and retained report evidence, not human owner verification.
- The app reports `owner_verification=unqualified`, `sensitive_available=false`, and `provider_dispatch=disabled`. The broader Workbench, imported-document access, invoice draft approval, invoice sending, and payment recording remain gated.
- The ordinary Build and Test run skipped the separate owner-bundle release-qualification job. No user-installable bundle is ready; the AllSigned certificate-store qualification remains open.
- The AppContainer profile's raw `LOCALAPPDATA` remained readable and writable from an unrelated same-user process in the registered-package probe. Do not use that profile as protected storage; the service-owned state and authenticated pipe are the tested product boundary here.
- This does not qualify an encrypted vault, portable recovery, backups, restore quarantine, rollback-resistant deletion, personal-data retention, live PayPal access, or any of the 50 P0 acceptance rows. All six PayPal gates remain unqualified and provider writes remain disabled.
