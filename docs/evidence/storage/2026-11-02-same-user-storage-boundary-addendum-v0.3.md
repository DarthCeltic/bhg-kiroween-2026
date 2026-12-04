# BHG Windows storage boundary addendum v0.3

Date: 2026-11-02

Status: engineering amendment to [storage options v0.2](2026-11-02-windows-go-storage-options-refresh-v0.2.md). It records a new same-user probe and tightens qualification criteria. No database engine or key protector is selected; protected persistence and durable Continuity remain disabled.

## New evidence

The synthetic registered-package test in [the AppContainer profile probe](../p0/2026-11-02-appcontainer-profile-same-user-probe.md) launched an AppContainer process and a separate ordinary process under the same Windows user and logon. The ordinary process read and overwrote a synthetic file written beneath the packaged process's `LOCALAPPDATA` profile. The AppContainer detected the overwritten marker. This run proves that the tested raw profile path is not, by itself, a same-user confidentiality or integrity boundary.

The exact profile path and temporary package are not the final signed BHG installation. Repeat this probe against the actual package data paths and every supported Windows version. Until then, do not infer privacy from MSIX/AppContainer packaging, a package SID, or the default folder location.

## Architecture consequences

- Encrypt sensitive database pages, WAL/journal, temporary and spill data, backup staging, and key envelopes with authenticated protection. A same-user process may still be able to copy, replace, truncate, or delete the ciphertext; the engine must reject tampering, and freshness/rollback checks remain separate.
- The decryption key must be unavailable to an unrelated same-user process. Current-user DPAPI and profile-folder ACLs do not meet the target. Keep the key and decrypted database handle inside a qualified storage/execution owner and expose only scoped operations over authenticated IPC.
- Qualify that owner independently. Candidate approaches include a service identity with a restricted service SID, an OS key protector bound to the package identity, or another reviewed Windows mechanism. Each candidate must prove that BHG's intended process can unlock while an unrelated same-user process cannot. A normal same-user broker and a package profile folder do not prove this by themselves.
- Test package identity and exact broker PID at IPC, then test key decryption separately from IPC. Test same-user read, write, replace, rename, delete, ACL changes, replay of old ciphertext, wrong-key refusal, backup/restore, recovery, and re-enrollment. A pass in one layer cannot substitute for another.
- Provide both device-bound unlock and owner-authorized portable recovery, but never weaken same-user isolation by storing the recovery key beside the vault. Quarantine restored state until authentication, schema, history, and independent freshness checks pass.

## Key-protector candidates requiring proof

- DPAPI with `LOCAL=user` is not a candidate for same-user isolation. It may be a device-local wrapper only when a separate key boundary already exists.
- DPAPI-NG's `SID=` and `SDDL=` descriptors need an explicit compatibility spike. Microsoft documents the key-protection provider for SID-based protection to an Active Directory group and documents descriptor types including SID, SDDL, and LOCAL. That does not establish that a local AppContainer package SID is supported, that a same-user peer is denied, or that the design supports portable recovery. Do not wire this into production until the actual Windows package can protect/unprotect and the unrelated same-user process is denied.
- A service identity may provide an OS boundary distinct from the interactive user, but deployment, least privilege, update trust, recovery, uninstall, and signed service/package coordination must be designed and tested before selection.

## Qualification changes

The Windows storage matrix must retain two separate results: (1) direct OS access to every path/object and (2) access to plaintext/key material. Run probes as the owner process, the authorized package process, an unrelated same-user desktop process, and an unlaunched same-package process. Preserve synthetic markers only. Record raw access failures/successes, effective security descriptors, process/package identity, exact binary hashes, Windows build, and cleanup result. Any same-user plaintext read, key unwrap, or unauthorized state mutation fails the boundary; any unavailable required witness keeps restore quarantined and provider dispatch closed.

Microsoft references: [AppContainer access control](https://learn.microsoft.com/en-us/windows/win32/secauthz/implementing-an-appcontainer), [CNG DPAPI protection descriptors](https://learn.microsoft.com/en-us/windows/win32/seccng/protection-descriptors), and [Windows data protection and recovery limits](https://learn.microsoft.com/en-us/windows/uwp/security/data-protection).
