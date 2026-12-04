# Windows service-owned state boundary assessment v0.4

Date: 2026-11-02

Status: evidence-backed Windows qualification lead only. This is not a production broker, storage-engine selection, service installation, P0 pass, or permission to persist personal data.

## Finding

The owner confirmed that P0 must protect against an unrelated process running as the same Windows user. The temporary AppContainer profile probe showed that another process under the same user could read and overwrite a synthetic file under the packaged process's `LOCALAPPDATA`. The existing protected-storage experiment uses current-user DPAPI and is also outside this threat boundary: a same-user process has the same user logon identity for that protection.

Microsoft documents per-service SIDs as a way to ACL service-owned files and registry objects without running a service as LocalSystem. `SERVICE_SID_TYPE_RESTRICTED` adds the service SID to the service token's restricted SID list. Windows services run in session 0 and do not provide the interactive owner UI; a separate user-session application must communicate with the service over ACL-protected IPC. These mechanisms give BHG a credible Windows spike lead, but do not by themselves prove the exact client, storage, key, or recovery boundary.

## Recommended Windows spike lead

Build and test a separate BHG storage/execution service under a low-privilege service account with its own restricted service SID. Do not use the interactive user's process, package profile, or loopback server as the protected-state owner.

- Configure a dedicated service identity and `SERVICE_SID_TYPE_RESTRICTED`; enumerate the resulting token SIDs and privileges at runtime and retain them as test evidence.
- Install a private data root outside every user profile. Its parent owner and DACL must prevent an unprivileged interactive user from changing the root ACL or replacing the path. Grant only the service identity, the required service logon identity, and SYSTEM the exact access needed. Do not grant the interactive user, Users, Authenticated Users, or a general logon SID access to key or database bytes.
- Keep the random database key and live database handle in the service process. A DPAPI blob under the service account may be tested as supplemental device protection only; the service-only object ACL and restricted service token are the candidate same-user boundary. Portable recovery remains a separately owner-controlled envelope and must never be stored beside a portable backup in plaintext.
- Expose typed, bounded operations over an ACL-protected local IPC endpoint. Never return a raw database handle, key, credential, or arbitrary query interface to the Workbench. The service must not expose a general-purpose privileged loopback API.
- Keep the signed AppContainer client in the interactive user session. The service must not display dialogs or depend on session-0 UI. The exact process activation and binding design remains unresolved: the existing AppContainer launch code runs in the interactive process, while Windows' application activation API is documented as activating in the current session. Do not claim exact broker-launched-PID authorization until a service-to-user-session design is tested on the supported Windows versions.
- Keep PayPal credentials and provider writes behind the qualified execution plane. A service identity is a storage/credential boundary candidate, not evidence that invoice draft creation or any other provider operation is ready.

This lead should be rejected or revised if the service needs broad LocalSystem privileges, the service executable or configuration is writable by the interactive user, the protected directory is user-owned, a same-user peer can replace or re-ACL any protected path, or the service cannot authenticate the intended client without trusting a claim supplied by that client.

## Required bounded qualification

Run this only in a disposable Windows image or dedicated VM; do not install a test service on the owner's development host. Use synthetic markers and retain the exact package, service binary, configuration, Windows build, and test-run hashes.

1. Install a test service as LocalService (or another reviewed least-privilege account), enable its restricted service SID, reduce privileges to the documented minimum, and read back the service configuration, service object DACL, service token groups, and effective filesystem descriptors.
2. Have the service create, read, update, close, restart, and reopen a synthetic encrypted store and its key envelope under the service-owned root.
3. From a separate unprivileged process under the same interactive user, attempt directory enumeration; direct read; create; overwrite; truncate; rename; replace; delete; hard-link and reparse-point substitution; owner/DACL changes; key unprotection; and service stop/configuration/executable replacement. The expected result is denial with exact bytes, history, grants, and approvals unchanged.
4. Repeat with an unlaunched process using the BHG package identity. Separately prove that the authorized client succeeds through the bounded service API and that its OS-reported PID and package identity are independently checked by the service.
5. Race and replay IPC connections, send oversized and malformed messages, cancel in-flight requests, kill/restart the service, and verify that no partial operation or plaintext spill remains. Test service shutdown, update, rollback, repair, uninstall, and recovery without opening a provider gate.
6. Test protected-object restoration from a copied or old snapshot. A service SID and DACL do not prove freshness; restore remains quarantined until the independent anti-rollback witness design is also qualified.

The ACL tests must distinguish file read access from owner/DACL modification and path replacement. A test that only proves a same-user peer cannot open one file is insufficient. Admin/kernel compromise and code executing inside the authorized service or BHG client remain separate threat boundaries and must be stated in any eventual claim.

## Product and roadmap impact

- This service identity is the recommended first Windows spike, not a permanent architecture decision. Compare it with the DPAPI-NG package-bound candidate on the same adversarial checklist before selecting a key protector.
- Installing a system service requires a signed installer, elevated setup, service update/rollback policy, repair/uninstall behavior, and a visible owner-facing status/recovery flow. Those are release requirements; no service has been installed by this assessment.
- Do not implement durable Continuity or move real user evidence into the protected-storage experiment. Continue the synthetic PayPal draft workflow with provider dispatch disabled until the six gates and owner-dependent Sandbox verification are satisfied.
- Portable macOS/Linux support still needs separate native storage-owner and authentication mechanisms. The Windows candidate does not satisfy the portability requirement by itself.

## Primary Microsoft sources checked 2026-11-02

- Windows supports service-specific SIDs to isolate files/registry objects without requiring LocalSystem; service privileges can be reduced with service configuration: [Service Changes for Windows Vista](https://learn.microsoft.com/en-us/windows/win32/services/service-changes-for-windows-vista), [SERVICE_SID_INFO](https://learn.microsoft.com/en-us/windows/win32/api/winsvc/ns-winsvc-service_sid_info), [Service User Accounts](https://learn.microsoft.com/en-us/windows/win32/services/service-user-accounts).
- Windows applies the object's security descriptor when granting file access; parent and child descriptors, owners, and inherited ACEs must be inspected directly: [File Security and Access Rights](https://learn.microsoft.com/en-us/windows/win32/fileio/file-security-and-access-rights).
- Services cannot directly show user UI and must use a separate user-session app and ACL-protected IPC; `IApplicationActivationManager::ActivateApplication` activates in the current session: [Interactive Services](https://learn.microsoft.com/en-us/windows/win32/services/interactive-services), [ActivateApplication](https://learn.microsoft.com/en-us/windows/win32/api/shobjidl_core/nf-shobjidl_core-iapplicationactivationmanager-activateapplication).
- AppContainer access depends on both traditional user/group SIDs and package/capability SIDs, and file access is governed by DACLs: [Launch an AppContainer](https://learn.microsoft.com/en-us/windows/win32/secauthz/implementing-an-appcontainer).

These sources support a spike candidate, not qualification. No service, key protector, SQL engine, or durable product store is selected by this document.
