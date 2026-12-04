# Protected local storage

Status: proposed architecture and requirements. General Continuity data remains process-memory-only; the packaged fixed synthetic demo is an isolated, unqualified SQLCipher candidate. The P0 execution ledger remains synthetic-only. This spec does not authorize importing real personal source documents into either candidate or enabling provider writes.

## User-visible behavior

1. The owner can see whether Continuity data is session-only, encrypted and available on this device, locked, unavailable, or backed up. The status must state what survives process exit and what does not.
2. The owner can create and verify a recovery method before exporting a portable backup. BHG explains that the recovery material must be kept separately from the backup and cannot be recreated if lost.
3. Backup creation shows its destination, contents, encryption state, completion time, and verification result. A failed or partial backup is never shown as ready.
4. Restore starts in an isolated quarantine. BHG shows the selected backup identity, age, schema, verification outcome, and known deletion checkpoint before the owner can activate it.
5. Forget shows the selected item and versions, the BHG-managed backups it will update or remove, and the verification scope. It reports active-store and known-backup results separately. It never promises secure erasure from storage media or from copies outside BHG's managed inventory.
6. On a clean packaged first run, BHG preserves the no-vault state until the owner chooses an action. After owner verification, the owner may inspect a supplied portable archive in memory-backed, read-only flow or explicitly initialize a separate empty vault. Inspection reports owner origin and deletion freshness as unverified; it never imports, retains, or activates the archive.

## Storage and key guarantees

1. Durable personal data is encrypted at rest, including database pages, write-ahead logs, journals, backups, and temporary database files. Plaintext fallback is forbidden.
2. The database encryption key is cryptographically random and is not stored beside the database in plaintext, an environment variable, or a normal configuration file.
3. The local device key is protected by the current user's native credential store. On Windows, current-user DPAPI is supplemental key wrapping, not the same-user process boundary. The database key and live database handle remain inside the qualified storage broker; unrelated same-user processes cannot read or replace the database, key envelope, sidecars, temporary paths, or backup staging files. BHG must fail closed if the platform store or process boundary is unavailable; it must not silently create a plaintext store.
3a. `encrypted-on-device` / qualified status is available only after a trusted verifier checks retained evidence for the exact OS, package, service identity, key owner, same-user boundary, backup/restore and deletion-freshness behavior, and installed owner workflow. A successful database-engine probe or caller-supplied flag cannot qualify storage.
4. BHG-managed local backups and portable exports have distinct key and inventory states. Local backups use the device-protected vault key; portable exports require a separate owner-controlled recovery key. BHG never stores a plaintext recovery key.
4a. Each portable export receives a new cryptographically random 256-bit recovery key. BHG displays it once for the owner to record, never saves it in BHG or in the archive, and requires a fresh export and new key after restore. Replacing a key does not make an older external archive unreadable; BHG may reject an old archive only when an independent current freshness checkpoint proves it is stale.
4b. The conservative local-backup default retains the newest seven daily snapshots, four weekly snapshots, and three monthly snapshots. A new snapshot must pass encrypted reopen and integrity readback before any backup is pruned. Unknown, unavailable, or invalid inventory entries stop pruning and leave the existing backups intact. Portable exports are owner-managed copies and are not subject to BHG's local retention schedule.
5. Backup snapshots are transactionally consistent. Copying only a live SQLite main file while WAL mode is active is not an acceptable backup procedure.
6. Restore treats the archive as untrusted input: strict versioned manifest parsing, bounded sizes/counts, safe paths, no traversal or special files, no extension loading, bounded decompression, and verification before the database is opened in read-only quarantine.
7. Restore verifies authenticated archive metadata, the encrypted database, key, schema, history, and deletion checkpoint in quarantine. Activation stops concurrent writers, uses a crash-recoverable swap, and requires owner approval of the exact preview. It never opens provider dispatch or external connectors.
8. Forget removes the item from the active store and each available BHG-managed backup in its declared scope, then reads those stores back. An unavailable managed backup makes the result incomplete; BHG must not report full completion. Older exported copies and filesystem remanence remain outside the guarantee and are described in the UI.
9. Restore/forget cannot claim rollback protection until a deletion-checkpoint authority independent of the vault and its backups is defined and qualified. If that authority is missing, unavailable, or stale, restore remains quarantined with activation disabled, and forget cannot report full deletion scope.
10. A credential reset, missing key, corrupted vault, or stale restore checkpoint produces an explicit unavailable/quarantined state. BHG never initializes an empty replacement over an unreadable existing vault.
10a. A missing vault is a distinct no-vault first-run state; service startup probes only for an existing store. Empty-vault initialization requires a current owner session, exact owner confirmation, and a final check that the protected-store root is still empty. Archive preflight requires the same owner session to remain valid through result delivery and returns no result if the session was revoked or expired. Existing, corrupt, or interrupted store state fails closed.
11. Application logs, diagnostics, and crash reports contain no source excerpts, stored personal values, vault keys, or recovery material.
12. Locking closes storage handles and blocks new reads until unlock. Memory clearing is best effort and is not presented as secure erasure.
13. This storage spec does not qualify redaction. Durable personal evidence and conflict state remain disabled until the separate redaction gate and all storage gates are implemented and qualified.

## Platform behavior

1. Windows is the first qualification target and uses current-user DPAPI scope for device-local wrapping; machine-wide protection is prohibited. The OS-enforced package/broker boundary and effective filesystem/IPC access checks are separate required controls.
2. macOS uses Keychain Services for the device key when that platform is implemented and qualified.
3. Linux uses the freedesktop Secret Service when implemented and available. Secret lookup attributes contain no user data or key material.
4. Each platform may report the store unavailable. Unsupported or locked stores never fall back to plaintext.
5. Qualification is per OS, OS release, packaging method, and key-store implementation. Windows success does not qualify macOS or Linux.

## Threat and claim boundaries

- Protect against offline reading of copied vault, WAL, journal, and BHG-managed backup files without the required key material. Also protect sensitive state and privileged actions from an unrelated, unprivileged process under the same Windows logon by using the qualified package/broker boundary; DPAPI or a profile directory alone is insufficient.
- Do not claim protection from administrator/kernel compromise, code executing inside the authorized BHG process or broker, plaintext in memory while the vault is open, screenshots, clipboard capture, or copies the owner exported outside BHG.
- Local hashes are integrity aids, not independent authentication. Authenticated encryption detects ciphertext tampering but does not by itself prove who created a backup.
- No durable personal evidence or conflict state is enabled until key ownership, backup, restore, deletion, and redaction behavior is implemented and qualified.

## Acceptance evidence

- A cold-start test writes multiple unique synthetic markers through values, indexed fields, filenames, and history; it inspects the database, a live uncheckpointed WAL, journals, every temporary artifact, and backups, then proves same-user reopen recovers the exact markers.
- Same-user reopen recovers the exact data; another user/device key, missing key, wrong recovery key, modified ciphertext, invalid schema, or stale deletion checkpoint fails closed without creating a replacement store.
- An unrelated same-user process without the exact authorized package identity cannot read, enumerate, modify, rename, replace, delete, or change the security descriptor/owner of the database, key envelope, sidecars, temporary files, backup, or quarantine paths. It cannot invoke privileged operations through forged loopback headers or the broker pipe. Record effective security descriptors and verify exact synthetic state before and after.
- A forced process exit during a write leaves either the prior committed snapshot or the new committed snapshot, never a partial value or false success.
- Backup tests run while writes are active, verify a consistent encrypted snapshot, restore into quarantine, and compare data and deletion state independently.
- Malformed, oversized, traversal, duplicate-field, unknown-field, unknown-version, symlink/reparse-point, special-file, and decompression-bomb archives are refused before database open; failed activation recovers to exactly one known active store after restart.
- Forget tests verify the active store and every enumerated managed backup after restart; they also verify the UI does not claim media-level or external-copy erasure.
- UI review covers setup, locked/unavailable status, backup, restore quarantine, and forget at desktop and narrow widths. No screenshot or fixture may contain real personal data or an actual owner recovery key; tests use only synthetic stand-in values.
