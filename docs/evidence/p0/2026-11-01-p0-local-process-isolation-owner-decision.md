# P0 local process-isolation owner decision

Date: 2026-11-01
Status: owner target selected; implementation and acceptance remain open
Scope: P0-PRIVACY-001 and local BHG sensitive reads/authority

## Decision

Owner selected: **include isolation from an unrelated process running as the same Windows user**. This resolves the threat-target question for P0. It does not adopt the current P0 row mapping or test draft, qualify an implementation, or authorize provider writes.

The current unpackaged Go/HTTP workbench is not process-isolated. Loopback binding, Host/Origin, and Fetch Metadata checks constrain network/browser requests but do not establish caller identity against another process under the same user. User-scoped DPAPI protects data from other identities but does not provide a boundary against a process able to act with the same logon credentials.

## Engineering direction

The proposed Windows-first production design is a signed BHG AppContainer package identity, protected data and IPC objects ACLed to that package identity, a local broker with a restrictive explicit DACL, a broker-verified live client process identity, and OS-backed WebAuthn user verification for sensitive actions. Exact action challenges must be single-use, short-lived, and bind the merchant/account, operation, payload digest, evidence versions, and policy version. These controls remain candidates pending pinned manifests, implementation review, and independent Windows qualification.

Production PayPal credentials must also move out of `.env` and inherited environment variables into a package-private execution store. Windows Credential Locker is not accepted as the isolation control: Microsoft's documentation says non-AppContainer desktop apps can access AppContainer lockers. The precise credential store and ACL still need a Windows qualification spike.

The existing unpackaged/Kiro development mode remains useful for synthetic UI and component work, but it cannot accept sensitive authority or enable provider dispatch. It must stay synthetic/session-only until the package boundary is qualified.

## Acceptance outline

- A normal process running as the same interactive user, including a second BHG process that is not the broker-launched client instance, cannot read protected content or invoke privileged API/IPC operations.
- Incorrect or absent package identity, unexpected client PID, and default/broad IPC ACLs fail closed; remote pipe access is denied.
- No external PayPal OAuth or invoice endpoint can be called from unpackaged `.env`/environment configuration.
- Missing, cancelled, stale, modified, cross-operation, expired, or replayed OS-verification challenges cannot create or consume grants or approvals.
- Any change to the exact account, action, payload, source/evidence versions, or policy invalidates the challenge and pending approval.
- Development/Kiro mode reports the missing isolation state and keeps sensitive authorization, personal-data persistence, and provider dispatch disabled.
- Tests retain the signed package identity, Windows build/release, effective ACLs, test principal, build hash, and read/write result. These tests do not run the mapped P0 suite until its packet is adopted.

## Primary platform references

- Microsoft describes AppContainer as an isolation boundary for process, file, credential, device, window, and network resources: [AppContainer isolation](https://learn.microsoft.com/en-us/windows/win32/secauthz/appcontainer-isolation) and [launching an AppContainer](https://learn.microsoft.com/en-us/windows/win32/secauthz/implementing-an-appcontainer).
- Microsoft describes the Windows WebAuthn API for native Win32 applications using Windows Hello or FIDO2 security keys: [WebAuthn API](https://learn.microsoft.com/en-us/windows/win32/webauthn/-webauthn-portal).
- DPAPI current-user protection is tied to the user's logon credentials, so it is not by itself an isolation boundary from another process using those credentials: [CryptProtectData](https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata).
- A named pipe's access is determined by its security descriptor; the default ACL is not an acceptable BHG package boundary: [Named pipe security and access rights](https://learn.microsoft.com/en-us/windows/win32/ipc/named-pipe-security-and-access-rights).
- Windows can return the client PID for a named-pipe instance, and the pipe can be configured to reject remote clients: [GetNamedPipeClientProcessId](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-getnamedpipeclientprocessid) and [CreateNamedPipe](https://learn.microsoft.com/en-us/windows/win32/api/namedpipeapi/nf-namedpipeapi-createnamedpipew).
- Windows documents AppContainer credential locker behavior, including access from non-AppContainer desktop apps: [PasswordVault](https://learn.microsoft.com/en-us/uwp/api/windows.security.credentials.passwordvault).

## Evidence boundary

No package, broker, authenticator, or process-isolation implementation has been built or qualified by this decision. The current P0 manifest remains frozen at 50 cases, all `NOT_TESTED`; the row mapping/oracle/test packet remains subject to its own adoption gate. Provider dispatch remains disabled, and invoice send/payment recording remain outside P0.
