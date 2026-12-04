# BHG protected-storage engine review — evidence refresh v0.2

Date: 2026-11-02

Status: engineering recommendation and qualification plan; **no storage engine selected, no durable Continuity implementation, no change to the synthetic-only P0 ledger**.

Baseline: [Windows and Go storage-engine options, 2026-11-01](2026-11-01-windows-go-storage-options.md).

## Executive decision

Keep Continuity session-only and the execution ledger synthetic-only. After the PayPal draft vertical, run two isolated Windows/Go feasibility spikes against the same evidence checklist:

1. **SQLCipher 4.20.0 stable** behind a thin, project-owned Go/CGo adapter. Test both a pinned Community Edition build and the official Windows C/C++ package if its terms and cost are acceptable. Zetetic does not publish an official Go driver; its Windows package is documented for C/C++ and x86, x64, and arm64. The CGo ABI, compiler, link mode, packaging, and support path therefore remain BHG-owned or require a vendor-supported custom integration.
2. **SQLite SEE using an authenticated algorithm** behind a separate Go/C adapter. Current SEE documentation explicitly covers database pages in the main file, rollback journal, and WAL; lists AES-256-GCM; and documents a Windows BCrypt implementation. GCM is an authenticated-encryption mode. The selected SEE build must use and prove that authenticated mode: SEE also has confidentiality-only variants, and its TEMP tables are not encrypted. The source license is USD 2,000, compiled binaries only; support is separate.

The earlier paper's statement that SEE documentation did not establish WAL coverage or authenticated tamper detection is superseded by the current SEE documentation and NIST reference linked below. That correction makes SEE a real comparison candidate; it does not qualify a Go binding or product storage.

Do not select a driver from source claims, CI declarations, badges, or a successful compile alone. Keep the existing modernc.org/sqlite driver and P0 migration unchanged until one exact build passes the full synthetic qualification campaign. SQLCipher 5.0.0 is still a beta and is excluded from the production candidate set.

## Decision matrix

| Candidate | Windows/Go evidence | Data protection evidence | Main unresolved work | Position |
| --- | --- | --- | --- | --- |
| SQLCipher 4.20.0 + project CGo adapter | Official Windows binaries target C/C++ for x86/x64/arm64; Zetetic says it has no official Go driver. | SQLCipher documents page encryption, page HMAC, WAL/journal coverage, and the need to disable file-backed temporary storage at build time. | Build/ABI, clean Windows CI, exact runtime version, native dependency and licensing, same-user boundary, backup API behavior, and portable key recovery. | First spike lane; not selected. |
| SQLite SEE + project CGo adapter | Official SEE source documents MSVC compilation on Windows. No Go driver was identified. | Current docs state main-file, rollback-journal, and WAL data are encrypted; AES-256-GCM is available through Windows BCrypt. TEMP tables and in-memory pages are plaintext. | Prove authenticated algorithm selection and tamper refusal through the Go binding; compile/package on supported Windows architectures; license and support; portable format compatibility. | Parallel spike lane; not selected. |
| Existing third-party SQLCipher Go drivers | Zetetic's 2023 driver guidance identifies no official Go wrapper and warns about an outdated community fork. Existing BHG review found the available candidates behind current SQLCipher or without retained Windows run evidence. | A package name or DSN does not prove which SQLite/SQLCipher code is linked or that encryption is enabled. | Re-pin current stable source, reproducible Windows build and CI, dependency review, binary/runtime identity, and complete storage tests. | Spike lead only after current source and Windows evidence are verified. |
| Pure-Go SQLite with Adiantum VFS | CGo-free driver path exists in the prior review. | The VFS encrypts database files, but its documented deterministic encryption does not protect against tampering or forgery. | Authenticated integrity and freshness would require another design and independent authority. | Do not use alone for BHG storage. |
| In-memory SQLite plus encrypted snapshot | One host-specific prototype exists. | Authenticated snapshot protects the saved object, but live SQLite state is plaintext in process memory. | Custom format, full crash/locking/backup/recovery tests, memory-pressure and spill review, migration and query costs. | Retain as fallback experiment; not preferred over a qualified encrypted SQLite engine. |
| OS volume encryption or field/blob encryption | Windows can supply volume protection; Go can encrypt selected fields. | Neither alone encrypts every BHG-managed database, WAL, journal, temporary file, backup, and metadata surface. | Full data inventory and all-platform behavior; residual metadata and backup leakage. | Supplemental controls only; not the database encryption engine. |

The ranking is an engineering assessment from the cited primary documentation and current repository; it is not a vendor commitment or a qualification result.

## Target key architecture

This is a proposed design for the later spike, not permission to persist real evidence now.

- Generate a random 256-bit vault data-encryption key (DEK) with crypto/rand. Give it directly to the selected database codec as raw high-entropy key material; never derive the primary DEK from a short password.
- Keep the DEK and live database handle inside the isolated storage/execution broker. The Workbench renderer and ordinary loopback server receive scoped requests and results, never a DEK or a general-purpose database connection.
- Keep key protection behind a Go KeyProtector interface. On Windows, DPAPI with current-user scope may wrap a device-local key, but it is supplemental at-rest protection, not same-user process isolation. CRYPTPROTECT_LOCAL_MACHINE is prohibited. The wrapped key and database must be inside an OS-enforced package/broker boundary whose effective access is verified against unrelated same-user processes.
- Provide both owner-authorized recovery and device-local unlock. A portable recovery envelope wraps the DEK under a separate, high-entropy owner recovery key; it is never stored in BHG or beside an export in plaintext. On a replacement device, verify the recovery key and freshness checkpoint in quarantine, then wrap the DEK to that device's native key protector. Loss of both device key and recovery material is unrecoverable; BHG must disclose this before enabling persistence.
- Keep a stateless mode with no persisted key or vault. Stateful sessions stay purpose-scoped and consented. This is a product mode choice, not a reason to weaken encryption of durable state.
- Do not invent a password KDF or custom cipher format. If a human-memorable recovery phrase is added, pin a reviewed KDF, versioned parameters, and recovery UX in a separate design review.

## Backups, restore, and deletion

1. Create a transactionally consistent snapshot with the chosen engine's supported online-backup API. Apply the destination key before the first page access; prove the destination is encrypted, opens with the intended key, rejects a wrong key, and reproduces the exact committed snapshot. Do not copy only the main database while WAL mode is live.
2. Inventory each BHG-managed backup by a random vault handle, generation, schema/format version, creation time, key-envelope version, and verification state. Keep source names, excerpts, recipient identifiers, and key material out of manifests, diagnostics, and witness records.
3. Restore every imported or copied backup into a new restricted quarantine location. Parse a strict bounded manifest before database open; reject unsafe paths/reparse points, duplicate or unsupported fields, unknown versions, size/count overflow, and decompression bombs. Open read-only and verify database authentication, schema/migrations, history chain, source digests, and deletion checkpoint. Show an exact preview. Missing, stale, conflicting, or unavailable freshness evidence keeps the backup quarantined and provider dispatch closed.
4. Treat a local hash chain, signature key stored with the vault, DPAPI blob, or checkpoint file copied beside a backup as rollbackable with that backup. None alone proves that a checkpoint is the newest one.
5. Build **both** anti-rollback tracks: a hardware-backed device-local monotonic checkpoint where supported, plus an independent remote monotonic witness for portable restore. The remote witness stores only a random vault handle, generation, and opaque commitment; its data contract, retention, consent, availability, and funding need review before implementation. A TPM-only counter cannot establish freshness on a replacement device; a remote outage leaves restore quarantined. If either track disagrees with the other, fail closed and preserve both receipts for owner review.
6. Define “Forget” as verified removal from the active vault and every available BHG-managed backup in the declared scope, plus a newer independent deletion checkpoint that prevents BHG from activating a backup from before that deletion. Report unavailable managed copies as incomplete. Do not promise physical erasure from SSD remanence, snapshots outside BHG's inventory, or exports the owner controls.
7. Keep restore activation separate from dispatch. Activation requires an exact owner-approved preview, stopped writers, an exclusive process lock, a crash-recoverable same-volume swap, and readback. It never opens a provider gate.

This anti-rollback design supports portable recovery while retaining a device-local signal. It does not make an exported old backup unreadable to someone who already has both that backup and its recovery key; that copy is outside BHG's managed deletion scope.

## Same-user isolation must include the storage path

The owner selected same-user process isolation for P0. The storage gate inherits that target. A current-user DPAPI blob or a directory under a user's profile is not enough. Sensitive keys, database files, WAL/journal files, temporary paths, backup staging areas, and broker IPC must be inaccessible to an unrelated, unprivileged process under the same logon unless the broker authorizes the exact process and operation.

The Windows acceptance harness must record the effective security descriptor, owner SID, inherited ACEs, package/capability SIDs, broker identity, and exact client PID. From a separate same-user process and an unlaunched same-package process, attempt direct read, enumeration, create/modify, rename/replace, delete, and DACL/owner changes against the database, key envelope, WAL, temp, backup, and quarantine paths. Also attempt forged Host/Origin loopback calls and pipe races. Compare exact synthetic bytes, grants, approvals, and history before and after. The authorized broker-launched process must succeed. Any access or mutation by a peer fails the gate.

AppContainer identity and a pipe PID check are useful components, not proof of protected-file ownership or the full same-user boundary. If a same-user peer can change an object's security descriptor or replace a path, the current design must add a trusted storage owner/broker boundary and rerun the full matrix. Admin/kernel compromise and code executing inside the authorized BHG process remain outside this claim.

## Ordered qualification after PayPal

1. Pin SQLCipher 4.20.0 and the current SEE release, exact source digests, Go adapter revisions, compiler/linker, crypto provider, and license notices. Exclude beta and unmaintained/stale wrappers.
2. Build both spikes from clean Windows checkouts for each intended architecture. Retain compiler output, linked-library inventory, runtime cipher/version/compile options, and reproducible artifact hashes.
3. Exercise create/write/close/reopen; wrong key; bit-flip, truncate, page-swap, and WAL tampering; busy/concurrent writers; interrupted transactions; process crash; disk-full; and a separate power-loss protocol. Record proved failure classes separately.
4. Keep distinctive synthetic markers in values, indexed columns, filenames, history, and assertions. Scan the main DB, live WAL, journal, temp/spill, backup, quarantine, pending, crash, and swap files while workloads and memory pressure run. SQLCipher requires file-backed temp storage to be disabled; SEE explicitly says TEMP tables are not encrypted. Fail if a BHG-managed plaintext path remains.
5. Create backups during writes using the driver-bound engine API; test encrypted destination, wrong-key refusal, restore to quarantine, and exact independent snapshot comparison.
6. Run recovery on the same device, a fresh device, and each approved OS key-provider implementation. Exercise missing/corrupt keys, wrong/lost recovery material, credential reset, and no-empty-store-overwrite.
7. Run the same-user/package-peer filesystem and IPC suite, then the restore/deletion freshness suite against both local and remote checkpoints. No witness or checkpoint means no rollback-resistance pass.
8. Complete Apache-2.0-compatible notice review and any separate vendor licensing/procurement before distribution. Passing a local spike does not alter the frozen P0 manifest or authorize durable Continuity.

## Primary sources checked 2026-11-02

- SQLCipher's changelog lists stable 4.20.0 from October 2026; its release page labels 5.0.0 beta as beta-only. [Changelog](https://github.com/sqlcipher/sqlcipher/blob/master/CHANGELOG.md) · [releases](https://github.com/sqlcipher/sqlcipher/releases)
- SQLCipher documents page encryption, page HMAC, WAL/rollback-journal coverage, and the SQLITE_TEMP_STORE=2 build requirement; raw 32-byte keys are supported for already-random key material. [Design](https://www.zetetic.net/sqlcipher/design/) · [key API](https://www.zetetic.net/sqlcipher/sqlcipher-api/)
- Zetetic documents Windows C/C++ packages for x86/x64/arm64 and states it has no official Go driver in its Go guidance. [Windows package](https://www.zetetic.net/sqlcipher/sqlcipher-windows/) · [Go driver guidance](https://discuss.zetetic.net/t/sqlcipher-is-supported-in-golang/5738)
- Current SEE docs list encrypted main/WAL/journal pages, plaintext TEMP tables, and Windows BCrypt AES-256-GCM; NIST defines GCM as authenticated encryption. [SEE implementation notes](https://sqlite.org/see/doc/release/www/readme.wiki) · [NIST SP 800-38D](https://csrc.nist.gov/pubs/sp/800/38/d/final)
- SEE's source license is USD 2,000 perpetual; compiled binaries may be distributed under the terms, source may not be redistributed, and support is separate. [SEE licensing](https://www.sqlite.org/com/see.html) · [license text](https://www.sqlite.org/com/license-see.html)
- SQLite's online backup API creates a consistent snapshot of the source as of backup start while allowing live database use; the exact encrypted-destination behavior must be tested with the chosen codec and Go adapter. [Online Backup API](https://www.sqlite.org/backup.html)
- Microsoft says DPAPI normally binds data to the same user's logon; its machine flag allows any user on that computer. AppContainer uses package identity, capabilities, tokens, and DACLs to constrain access; file security descriptors govern file access and ownership. [DPAPI](https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata) · [AppContainer launch](https://learn.microsoft.com/en-us/windows/win32/secauthz/implementing-an-appcontainer) · [file access and security](https://learn.microsoft.com/en-us/windows/win32/fileio/file-security-and-access-rights)

These source checks update the evidence; they are not implementation tests, owner adoption of the full P0 packet, engine qualification, or a permission to store real personal data.
