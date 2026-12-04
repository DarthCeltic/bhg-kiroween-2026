# Windows and Go storage-engine options for BHG

Date: 2026-11-01
Status: architecture options paper; owner-directed high-assurance bar and PayPal-first sequence; no engine selected; no durable Continuity implementation authorized
Scope: Windows-first qualification, portable architecture from day one, key recovery, backups, restore quarantine, rollback-resistant deletion; storage engineering follows the first PayPal product vertical

Evidence refresh: use [the 2026-11-02 v0.2 review](2026-11-02-windows-go-storage-options-refresh-v0.2.md) for current engine findings. In particular, current SEE documentation now explicitly covers WAL encryption and authenticated algorithm options; this November 1 draft's narrower SEE finding is superseded.

## Executive recommendation

Keep Continuity session-only and keep the P0 execution ledger synthetic-only. The protected-storage snapshot prototype is feasibility evidence, not a product vault. Owner's direction is to meet the strongest applicable industry practice, with the PayPal Sandbox invoice-draft/readback/reconciliation vertical first. After that vertical, produce an evidence-backed storage recommendation and qualification plan before durable Continuity work.

There is no reviewed drop-in Go SQLite engine in this comparison that both has a complete Windows support story and closes BHG's full-database confidentiality, tamper detection, backup, recovery, and rollback-resistant deletion requirements without additional engineering.

Shortlist four bounded feasibility paths:

1. **Commercial SQLCipher through a project-owned Go/CGo adapter.** Zetetic publishes supported Windows C/C++ packages for x86, x64, and arm64, including static and dynamic linking. The vendor Go-driver answer reviewed here is from 2023; no vendor-supported Go binding was found in the current public material. A Windows Go integration is therefore custom work unless Zetetic confirms otherwise, and requires a license, ABI/build review, dependency packaging, and a clean-checkout qualification spike. This is the strongest full-database direction if procurement and CGo costs are acceptable.
2. **Community SQLCipher through a third-party Go driver.** `WissCore/go-sqlcipher/v4` is a newly visible spike candidate: its repository declares a Windows x86_64 MSYS2/MinGW CI job, but the workflow page showed zero runs on the review date and its current vendored SQLCipher is 4.15.0. It also declares Go 1.25.6, embeds LibTomCrypt rather than requiring external OpenSSL, and uses a BSD-3-Clause license. It needs an updated pinned SQLCipher baseline and reproducible Windows build/test evidence before qualification. `omnilium/go-sqlcipher` remains unsuitable for Windows as currently documented.
3. **SQLite SEE through a project-owned Go/C adapter.** SQLite's public overview says SEE encrypts the database file and rollback journal. Its public docs do not establish BHG's needed WAL coverage or authenticated tamper detection. The published perpetual source-code license is $2,000 USD, and BHG would still own the Go binding, build, test, and support integration.
4. **The existing Go encrypted-snapshot approach as a disposable fallback spike.** It uses a pure-Go SQLite driver in memory and writes an authenticated encrypted snapshot protected by current-user DPAPI. It can be built on this Windows/Go stack, but it replaces a database engine with a BHG-defined persistence container. It still needs a bounded file format, crash-safe atomic replacement, process coordination, consistent backup/restore, schema validation, recovery, and extensive fault qualification before it could be considered.

Do not select the Adiantum SQLite VFS by itself for BHG: its own documentation says encryption is deterministic and it does not protect against tampering or forgery. Do not substitute field encryption for the full-database at-rest requirement without a new explicit threat decision. Keep the current production driver and all personal-data persistence gates unchanged until an owner-reviewed engine choice and independent qualification evidence exist.

## Current repository and product boundary

- Go module: go 1.26.0.
- Current SQL driver: modernc.org/sqlite v1.61.0, a pure-Go SQLite implementation.
- The P0 execution ledger remains synthetic-only. It is not BHG's personal-data vault.
- Continuity notes and plans remain process-memory-only and disappear when the shared core stops.
- The existing experiment in experiments/protected-storage-container-spike/ uses an in-memory SQLite database and persists an authenticated AES-GCM snapshot with a current-user DPAPI-wrapped key. Its retained report describes eleven synthetic local checks on one Windows host. That is a single-host exploratory result, not product qualification.
- The experiment does not close schema validation, process-wide ownership, portable recovery, backup inventory, restore quarantine, rollback-resistant deletion, redaction, power-loss behavior, or product UI.
- Do not move production SQLite, edit immutable migration 0001, enable durable personal evidence, or enable provider dispatch as a result of this paper.

## Options

The ranking below is engineering judgment inferred from the cited vendor/project documentation and this repository's current Go stack. It is not a vendor support commitment or proof of qualification.

| Option | Real Windows/Go path | At-rest and integrity coverage | Main cost or gap | Disposition |
| --- | --- | --- | --- | --- |
| A. SQLCipher with custom Go/cgo adapter | Zetetic's Windows C/C++ package supports x86, x64, and arm64. Go requires a project-owned binding/adapter and cgo toolchain. | Full database-page encryption with SQLCipher integrity checks; the database engine can manage its database pages and WAL. Backup and restore must still be verified through the selected binding. | Zetetic's cited no-official-driver statement is from 2023; no vendor Go binding was found in the current public material reviewed. Confirm directly before procurement. Native package terms, cgo build/release matrix, and exact library packaging are required. | Preferred first feasibility spike if licensing and adapter ownership are approved. Not a production choice yet. |
| A2. Community SQLCipher plus an existing Go driver | The current reviewed omnilium/go-sqlcipher v0.3.0 is a cgo/OpenSSL fork. | Full-database SQLCipher integration when the selected build actually runs. | Its published support table explicitly says Windows is not supported, not built, and not tested. OpenSSL headers and libcrypto are required. | Reject for Windows qualification as-is. Do not treat a local MinGW compile as supported Windows evidence. |
| A3. Community SQLCipher with `WissCore/go-sqlcipher/v4` | Repository source pins SQLCipher 4.15.0 and SQLite 3.53.0, requires Go 1.25.6, and vendors LibTomCrypt. The workflow declares Windows x86_64 on `windows-latest` using MSYS2/MinGW MINGW64, with no external OpenSSL. | Could provide `database/sql` access to SQLCipher-encrypted database pages, WAL, and journal if the exact built binary demonstrates it. | GitHub showed 0 runs for the workflow on 2026-11-01; the README's tested-platform badge is not retained CI evidence. Its SQLCipher baseline trails 4.20.0. Third-party maintenance and BSD-3-Clause package notices require review. | Spike candidate only after pinning/updating SQLCipher and retaining a real clean Windows build plus the full test matrix. Not qualified or selected. |
| B. Pure-Go SQLite with Adiantum VFS | ncruces/go-sqlite3 is CGo-free and its project CI lists Windows amd64 and arm64. The repository includes an Adiantum encryption VFS. | Encrypts database files; temporary files use separate random keys. | The VFS documentation says encryption is deterministic and does not protect against tampering or forgery. Multiple backups can reveal changed/reverted pages. An external MAC/signature layer would add complexity and still needs a freshness authority. | Do not use alone. Only reconsider after a reviewed integrity/freshness design and Windows qualification. |
| C. In-memory SQLite plus authenticated snapshot container | Existing experiment shows this pattern builds on the repository's pure-Go Go/Windows stack. | The persisted snapshot is authenticated/encrypted as one object; DPAPI protects the local wrapped key. Runtime database contents are plaintext in process memory. | BHG owns a custom persistence format, snapshot write/replace protocol, memory/spill constraints, locking, schema, backup, recovery, and crash behavior. It is not page-level encrypted SQLite. | Keep as a disposable fallback experiment only. Expand only if Option A cannot meet the build and licensing gates. |
| D. Field/blob encryption over current SQLite | Straightforward to prototype with Go crypto and the existing driver. | Can protect selected values if every write/read path is covered. | Indexes, identifiers, dates, relations, history, free-text search, WAL, journals, temporary files, and forgotten fields can leak. Completeness depends on a bespoke classification of every field and projection. | Does not meet the current full-database metadata protection requirement. No-go unless the owner explicitly narrows the threat model. |
| E. SQLite SEE with a project-owned Go/C adapter | SEE is source-only and requires BHG to compile and bind its SQLite APIs. | Public docs state the database file and rollback journal are encrypted. | Public materials reviewed do not establish WAL encryption or authenticated tamper detection. The perpetual source license is $2,000 USD; support is separate. | Keep as a paid comparison candidate only; obtain current vendor details and prove WAL, tamper, backup, Windows build, and distribution behavior before choosing. |

### Evidence behind the comparison

- Zetetic's Windows SQLCipher instructions describe commercial/enterprise C/C++ packages for x86, x64, and arm64, with static or dynamic integration; they do not describe a Go driver: [SQLCipher for Windows C/C++](https://www.zetetic.net/sqlcipher/sqlcipher-windows/).
- The SQLCipher release page lists v4.20.0 as latest, released October 27, 2026, and marks v5.0.0-beta as pre-release/beta testing only: [v4.20.0 release](https://github.com/sqlcipher/sqlcipher/releases/tag/v4.20.0), [release list](https://github.com/sqlcipher/sqlcipher/releases).
- Zetetic's January 2023 Go discussion said there was no official Go driver then. The reviewed omnilium fork documents Windows as unsupported, not built, and not tested: [Zetetic Go-driver discussion](https://discuss.zetetic.net/t/sqlcipher-is-supported-in-golang/5738), [omnilium/go-sqlcipher v0.3.0](https://pkg.go.dev/github.com/omnilium/go-sqlcipher@v0.3.0).
- WissCore's current source pins SQLCipher 4.15.0; its README reports SQLite 3.53.0, Go 1.25.6, LibTomCrypt, and BSD-3-Clause, while its workflow defines a Windows MSYS2/MinGW job. The workflow page showed zero runs on 2026-11-01, so these are source/configuration observations, not passed CI evidence: [version pin](https://github.com/WissCore/go-sqlcipher/blob/main/.sqlcipher-version), [README](https://github.com/WissCore/go-sqlcipher), [workflow](https://github.com/WissCore/go-sqlcipher/actions/workflows/build-test.yml).
- SQLCipher encrypts main-database pages and WAL/rollback-journal pages, but its design docs warn that other transient files are not encrypted. The docs call for disabling file-based temporary storage with `SQLITE_TEMP_STORE=2` and scanning transient/spill files: [SQLCipher design](https://www.zetetic.net/sqlcipher/design/).
- SQLite's SEE overview says the database file and rollback journal are encrypted. Its public pages do not establish WAL coverage or authenticated tamper detection; the perpetual source license costs $2,000 USD and support is separate: [SEE overview](https://sqlite.org/com/see.html), [SEE purchase page](https://sqlite.org/purchase/see).
- ncruces/go-sqlite3 documents a CGo-free SQLite driver and Windows CI targets. Its Adiantum VFS documentation explicitly warns that encryption is deterministic and does not prevent tampering or forgery: [driver README](https://github.com/ncruces/go-sqlite3), [Adiantum VFS README](https://github.com/ncruces/go-sqlite3/blob/main/vfs/adiantum/README.md).
- SQLite's online backup API creates a consistent snapshot while allowing a live database to continue operating; SQLite WAL uses a separate -wal file while a connection is open. Copying only the main database file is therefore not a valid general live-backup recipe: [SQLite Online Backup API](https://www.sqlite.org/backup.html), [SQLite WAL](https://www.sqlite.org/wal.html).
- Windows DPAPI normally binds protected data to the same user's logon credentials and usually the same computer. CRYPTPROTECT_LOCAL_MACHINE permits any user on that computer to decrypt the data, so it is prohibited for BHG's per-owner vault key: [Microsoft CryptProtectData documentation](https://learn.microsoft.com/en-us/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata).

This is a dated options review, not a vendor support commitment or proof that any package is qualified for this repository.

## Proposed key hierarchy and recovery

The following is the recommended design for a future feasibility spike, not a user-visible or production feature.

1. Generate one random 256-bit vault data-encryption key using the Go crypto/rand package. Never derive the primary key from a short password, environment variable, or machine name.
2. On Windows, protect a local copy of the key with DPAPI current-user scope. Use the user scope with no machine-wide flag. Store only the opaque wrapped key beside the vault; store no source text or user labels in DPAPI descriptions or lookup metadata.
3. Separately generate a high-entropy owner recovery key for portable export. Show it once, require the owner to verify it, and never store the plaintext recovery key in BHG, .env, logs, or the backup. A replacement-device restore requires this key; the local DPAPI blob alone is not a cross-device recovery plan.
4. A portable archive wraps the vault key with the recovery key using a vetted, versioned authenticated-encryption construction. Bind the format version and non-sensitive manifest identity as authenticated associated data. Do not invent a cipher or parameter format. If a human-memorable passphrase is later offered, add a reviewed password KDF and explicit work parameters as a separate design decision.
5. On same-device unlock, unwrap the local key and verify the database before making it available. If DPAPI is unavailable, the key is missing, or authentication fails, show Unavailable/Locked and preserve the existing files. Never initialize an empty vault over an unreadable one.
6. On portable recovery, authenticate/decrypt only inside quarantine, then rewrap the same vault key under the new device's current-user DPAPI. The user must explicitly approve the exact restore preview before activation.
7. Qualify password change, password reset, account migration, profile restore, device replacement, recovery-key loss, corrupted DPAPI blob, and wrong recovery key. Do not promise that a Windows password reset or profile migration preserves DPAPI access without a test on the supported Windows configurations.
8. If both the local DPAPI-protected key and owner recovery key are lost, the vault is unrecoverable. Tell the owner before enabling durable storage. Never provide a vendor or operator backdoor.

The DPAPI reference says decryption usually requires the same logon credentials and computer, with roaming-profile exceptions. This is why a separate owner recovery method is required for a portable backup. Current-user DPAPI is not isolation from malware or another process running under the same unlocked Windows account.

## Backup protocol

A backup is a versioned, authenticated artifact, not a copy of a filename.

1. Acquire the exclusive storage coordinator or a documented snapshot lock. Record a consistent source generation.
2. Use the selected engine's supported online backup/snapshot API. Never copy only the live SQLite main file while WAL mode is active. For SQLCipher, prove the chosen binding applies the key to both source and destination handles and that the output is encrypted; do not infer this from a successful backup call.
3. Close/checkpoint the backup handle according to the selected engine's documented procedure. Inspect the main database, WAL, journal, temporary files, spill files, and output archive for synthetic plaintext markers under load.
4. Encrypt and authenticate the complete backup artifact. A plain digest is useful for local corruption checks but is not origin authentication or a freshness proof.
5. Write to a new staging file with restrictive current-user ACLs. Flush according to the documented durability claim, atomically promote it, then reopen and independently verify the database, schema, source generation, and manifest. A partial or unverified file is not marked Ready.
6. Store only non-sensitive metadata in the backup manifest: format version, random vault identity, schema version, creation generation/time, ciphertext length, and authenticated content digest. Do not put source names, excerpts, recipients, credentials, keys, or recovery material in the manifest.
7. Track every BHG-managed local backup, its path, age, generation, and verification state. Missing or inaccessible backups stay visible as Unavailable. The owner selects retention before scheduled backups are enabled.
8. Local backups may use the current-user protected local key. Portable exports require the distinct owner recovery key and a separate confirmation that the key was safely retained.
9. Forget must remove the selected item from the active vault and rewrite or remove every available BHG-managed backup in the declared scope, then read those stores back. Missing backups mean deletion is Incomplete. Copies exported outside BHG and physical media remanence remain outside the guarantee.

## Restore quarantine and activation

1. Treat every selected archive as hostile before parsing it. Use a strict, versioned manifest parser; reject duplicate/unknown authority fields, unsupported versions, oversized inputs, path traversal, reparse points, special files, and excessive decompression before opening the database.
2. Create a new restricted quarantine directory on the same volume as the active vault when required by the activation protocol. Verify archive authentication, key recovery, database authentication, schema version, migration chain, history/event chain, source digests, and the latest deletion checkpoint.
3. Open the candidate read-only in quarantine. Do not attach it to live context, model, agent, connector, approval, or execution paths. Do not let it make provider dispatch possible.
4. Generate an owner-readable preview with vault identity, age/generation, schema, verified state, known deletion checkpoint, counts of synthetic test entities, and differences from the active store. No content excerpts or secrets in diagnostics.
5. If the deletion authority is absent, unavailable, stale, rolled back, or cannot prove freshness, leave the archive quarantined and activation disabled. A matching local hash is not proof that the archive is the latest generation.
6. Require explicit owner approval of the exact preview. Stop all writers, acquire a cross-process exclusive lock, write a crash-recovery activation journal, and use a Windows-qualified same-volume swap protocol.
7. Preserve the previous vault until the activated store passes readback. Inject process termination at each swap/journal boundary; after restart there must be one known active vault or a clear Unavailable state, never two active stores and never a silent empty replacement.
8. Recheck the deletion checkpoint immediately before activation. The restored generation may not lower the current checkpoint or restore a forgotten item.
9. After activation, independently compare selected synthetic digests, schema, item counts, and checkpoint. Append an immutable local restore receipt. Its hash is an integrity aid, not independent proof.
10. Restore never enables provider dispatch or external connectors. Any separate execution-ledger recovery remains governed by its own authority and database gates.

## Rollback-resistant deletion: unresolved authority

Deleting from the active database and currently available BHG backups is not enough to stop an older valid backup from being restored. A local hash chain, encrypted file, DPAPI-protected sidecar, or manifest saved next to the backup can all be rolled back with the same filesystem snapshot. None is a rollback-resistant deletion authority.

| Candidate checkpoint authority | What it can establish | Costs and limits | Current disposition |
| --- | --- | --- | --- |
| Remote monotonic checkpoint service | An independent service can retain the newest opaque vault generation/checkpoint and refuse stale restore generations. Store only a random vault handle, monotonic generation, and keyed/opaque commitment; never source content or item IDs. | Requires a service, network and availability policy, account/security design, privacy review, consent, funding, and behavior when offline. A service outage must block restore activation and leave forget incomplete. | Strongest practical rollback-resistance candidate. Owner must approve the service/dependency and its data contract before design implementation. |
| Hardware-backed monotonic state, such as an appropriately qualified TPM-backed counter | A device-local authority could detect a rolled-back vault even if its files are restored from an older backup. | Windows device/API support, provisioning, counter reset/clear behavior, virtual machines, board replacement, device loss, and recovery interaction require direct research and qualification. It is not automatically portable across devices. | Candidate only. Do not assume availability or build a product guarantee from the word TPM. |
| Owner-held checkpoint file or backup-side signature | Can identify an artifact or detect accidental corruption if kept independently and authenticated. | If it is restored together with an old backup, it rolls back too. If the owner cannot prove it is newest, it cannot authorize rollback resistance. | Not sufficient by itself. Useful as recovery evidence, never as the monotonic authority. |

Recommended rule: a restore can claim deletion rollback protection only after an independent monotonic authority reports that the candidate checkpoint is current or newer than the authority's latest value. Offline restore without a verifiable current checkpoint remains quarantined. The product must make this limit understandable before the owner turns on durable storage.

After the PayPal-first product vertical, compare the minimal remote checkpoint service with a hardware-backed checkpoint and with keeping rollback-sensitive restore disabled. Recommend the option that best meets the threat model and portability requirement, with privacy, availability, operating cost, and failure behavior stated. A remote service may retain only a pseudonymous vault handle, monotonic generation, and opaque commitment; it must receive no source content or item identifiers. If no independently verifiable freshness authority is selected and qualified, rollback-sensitive restore remains disabled and deletion claims remain incomplete.

## Windows-first, portable-from-day-one build matrix

- Keep OS-specific key protection behind a small interface; Windows current-user DPAPI is the first implementation candidate.
- Build and test portable Go storage code from the start. Do not add a Windows-only storage abstraction that would make macOS Keychain or Linux Secret Service an afterthought.
- Qualify Windows first on explicitly pinned Windows releases and architectures. Then qualify each intended macOS/Linux release and packaging route separately, including native key store, permissions, backups, restore, ACLs, and file-lock/swap behavior.
- A CI compile for another GOOS is not OS qualification. No support claim is made until its full test/evidence matrix passes.
- If SQLCipher CGo is selected, qualify the C compiler, linker, native crypto dependency, static/dynamic distribution, code signing, and end-user runtime on every supported Windows architecture. A successful developer-machine build is not a clean release build.
- If the pure-Go container remains a fallback, retest the full snapshot write/reopen path under concurrent reads, long-running writes, process crashes, low disk, antivirus/file locking, interrupted replacement, and realistic database sizes. Explicitly prove no plaintext spill files are created under memory pressure.

## Qualification gate before any durable Continuity work

This is an ordered research/build gate, not permission to start durable storage now. The owner has settled the quality target and sequencing; storage engine and recovery design are engineering recommendations to bring forward after the PayPal-first vertical, not a reason to reopen the owner's quality choice.

1. **Prepare the evidence-backed engineering recommendation after PayPal.** Compare the engine shortlist, portable recovery-key behavior, backup retention/default, target OS/release matrix, and rollback-checkpoint authority. Preserve the current session-only UX until the recommendation, product tradeoffs, and qualification plan are reviewed.
2. **Pin provenance and rights.** Record exact Go driver, SQLite, SQLCipher, cryptographic libraries, build toolchain, upstream commits, notices, licenses, and binary packaging. Apache-2.0 for BHG does not clear third-party package or native library terms. Complete the R-027 file-level inventory.
3. **Run isolated Windows spikes only.** Use synthetic markers and a disposable branch/worktree. Do not alter production driver, migration 0001, execution ledger, or Continuity persistence.
4. **Confidentiality and integrity.** Inspect database, WAL, journal, temp, spill, backup, quarantine, and pending/swap files after representative workloads. Test wrong keys, random corruption, bit flips, truncated files, unknown versions, and replaced pages. No plaintext fallback.
5. **Key and recovery.** Test same-user DPAPI reopen, different-user denial, missing key, corrupt DPAPI blob, credential reset scenarios, device replacement using recovery key, wrong recovery key, lost recovery key, and failure without blank-store creation.
6. **Backup and restore.** Run writes while snapshots are created; independently validate consistent snapshots; restore into quarantine; reject stale, mixed-generation, malformed, oversized, traversal, and reparse-point archives; kill the process at every activation step.
7. **Deletion.** Exercise delete-active-plus-all-managed-backups and verify each by readback/restart. Attempt restore from an older backup and prove the independent monotonic authority refuses it. Without that authority, the test is blocked rather than passed.
8. **Concurrency and durability.** Test multiple processes, Windows file locking, replace/rename semantics, disk-full errors, forced process exits, and separately defined power-loss classes. Record exactly what is and is not proven.
9. **Redaction remains separate.** Storage encryption and restore do not qualify deletion from search projections, summaries, derived memory, or context. Close the independent redaction gate before any real personal source persistence.
10. **Only after review and adoption** update the protected-local-storage spec, schema gates, threat model, product UI, dependency licenses, and ordered tasks. The feature must present storage state, recovery setup, backup verification, quarantine preview, forget scope, and unavailable/failure states in the UI.

## Engineering recommendation to prepare after PayPal

The owner has directed a top-industry bar, portability from day one, and Windows-first qualification. After PayPal, prepare one recommended design and a measured plan covering:

1. Commercial SQLCipher/CGo, the `WissCore` community-driver spike candidate, SQLite SEE, and the authenticated snapshot-container path, with exact Windows support evidence, build reproducibility, rights, confidentiality/integrity coverage, and operational costs.
2. Same-user Windows key protection plus portable recovery, explicit key-loss behavior, and a no-empty-store-overwrite guarantee.
3. Consistent managed backups, retention defaults, restore quarantine, readback, and rollback-resistant deletion authority.
4. Windows release matrix first and portable interfaces from the start; qualify each additional OS independently.
5. Independent tests for wrong keys, tampering, crashes, disk-full, concurrent processes, stale restore, missing backups, deletion readback, and backup/restore recovery.

If a material choice remains after the evidence-backed recommendation, bring the concrete tradeoff and proposed default for owner review. Until the gate passes, retain session-only Continuity and no personal-data persistence.
