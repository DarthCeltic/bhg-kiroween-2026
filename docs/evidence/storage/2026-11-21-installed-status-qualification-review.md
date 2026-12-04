# Installed storage status qualification review — 2026-11-21

## Decision

Keep `privatepersonal.Status.RealDataImportAllowed` false. The missing positive `Status` branch is not safe to add from the current evidence. `privatepersonal.Open` rejects `SyntheticOnly=false`; `Status` can report only an unqualified synthetic candidate (or unavailable/locked); and the Windows service exposes only the synthetic Passport path while status remains unqualified. A matching SQLCipher version does not establish key ownership, the installed service boundary, same-user isolation, backup/restore, deletion freshness, redaction, or the owner workflow.

The status implementation now states this constraint at `internal/storage/privatepersonal/credentials.go::Status`. Do not add a configuration boolean or infer qualification from a successful database open. A positive status requires a trusted, retained qualification verifier backed by the exact installed evidence for the OS and packaging method.

The focused fail-closed regressions `TestOpenRejectsUnencryptedSQLiteBeforeMigration` and `TestContinuityPersistsAcrossReopenAndUsesRevisionBoundWrites` passed at guarded run `83cbd0b3c7f6425cbfcb8482475f7a45`. This confirms the candidate still rejects non-synthetic open and reports unqualified synthetic status; it does not qualify Windows installation or real-data use.

## Current host evidence, read-only

- The SCM reports `BHGProtectedState` running as PID `4736` in session 0, created Nov 19, 2026. This is the same PID previously noted as a background BHG process.
- `sc.exe qsidtype`, `sc.exe qprivs`, and `sc.exe sdshow` returned Win32 error 5 (Access denied). `Win32_Service` did not expose `StartName`, `StartMode`, or `PathName`. The service account, restricted-service-SID mode, service DACL, and executable therefore remain unverified in this session.
- The current-user package inventory includes `DarthCeltic.BHG` version `1.0.0.73`, PFN `DarthCeltic.BHG_vh8knkbzd4zjp`, publisher `CN=BHG Private Local Candidate`, `SignatureKind=Developer`, x64, with a `runFullTrust` capability. Its installed `BHG.exe` is 55,721,800 bytes, SHA-256 `1838BAFB4FC648AAB6AC359C222C87677726A1558F78E8C7EB528E4AB6ECBA23`; `Get-AuthenticodeSignature` reports the executable itself as unsigned. The package manifest identifies app `BHG` and AppHost `Host`.
- Two `BHG.WindowsIsolationProbe` developer packages are also registered. Their presence is probe state, not product isolation qualification.

No service configuration, protected data root, database, key envelope, or owner material was opened or changed. The current package identity and running service do not prove LocalService execution, protected-key custody, or denial of same-user reads and writes. The earlier AppContainer profile test remains negative evidence: a same-user process could read and overwrite a synthetic file under that package profile.

## Next independent check

Run the storage qualification matrix in a disposable Windows VM or dedicated CI image, using only synthetic markers and the exact package/service hashes under test:

1. Capture package signature/identity, service binary hash, SCM configuration and DACL, restricted service SID, token groups/privileges, and effective descriptors for the service root, key envelope, database, WAL/journal, temporary files, backups, quarantine, and IPC endpoint.
2. Have the service write, close, restart, and reopen a synthetic encrypted record. From a separate unprivileged process under the same logon and from an unlaunched process with the package identity, attempt enumeration, read, write, truncate, rename, replacement, deletion, reparse/hard-link substitution, owner/DACL change, key unwrap, forged loopback/pipe calls, replay, and request races. Verify exact bytes and receipts before and after.
3. Exercise service restart, interruption, backup, quarantine, stale/missing freshness witness, and restore refusal. Verify that unavailable or conflicting evidence leaves storage unavailable/quarantined and never initializes over an existing vault.
4. Retain the exact Windows build, package/service identities, commands, logs, and hashes under an independent reviewer. Only then add a proof-backed positive `Status` branch and bind the product opener to that verifier.

The developer host is not the qualification target. The previous storage assessment explicitly reserves service installation and the adversarial matrix for a disposable image. This workspace has no such image attached, and no service configuration read privilege was available; the installed service was left running and untouched.

## Owner-only interactions

- Physical Windows Hello/FIDO2 authenticator pairing or presence cannot be simulated by the synthetic software authenticator tests.
- Google Calendar OAuth consent requires Owner's signed-in account and explicit scope approval. Keep it behind storage qualification and the existing readiness route; no Google consent or calendar read was attempted.
- To complete installed qualification, Owner must provide or authorize a disposable Windows VM/CI target if none is already available. Do not run the service install/ACL attack matrix on the development host.
