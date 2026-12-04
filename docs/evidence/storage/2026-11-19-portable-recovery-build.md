# Portable recovery and backup-retention implementation checkpoint

**Date:** 2026-11-19<br>
**Candidate:** T: integration worktree based on `a64e453f9fefbd5972db24139e0c72918b168e5a`; dirty and uncommitted<br>
**Scope:** Owner-directed synthetic implementation work only. This is not a vault, portable-restore, or real-data qualification result.

## Late Nov 19 checkpoint — 23:27 EST

The synthetic portable-export path is now wired through the Continuity Storage workspace, owner-verified API, Windows SQLCipher snapshot code, recovery envelope, and bounded archive builder. The page shows a fresh key once, requires the owner to confirm separate key recording before it enables archive download, and can clear the key and object URL from page state. BHG does not persist the archive or key. The portable inspection core verifies the exact two-entry archive, encrypted-payload digest, and recovery-key envelope, then returns only a quarantined in-memory candidate. The protected export implementation performs that verification; the loopback API now checks only bounded metadata, whole-archive digest, and key-display shape and does not unwrap the vault key. Brokered disk quarantine, database preview, activation, and the independent freshness authority remain unimplemented or unqualified.

- The Continuity storage workspace tests pass **4/4** (guard run `ae664f05668e4b8baa656aa63a3fedd4`). The portable-flow test checks independent confirmations, archive digest verification, key-before-download ordering, and clear behavior.
- The uncached API owner/confirmation test passes (guard run `5cf3d05b3773485e9978d3fb94543cb5`).
- Continuity workbench tests pass **5/5** (guard run `52ec09f08203422ea4b6430556a624c2`), and the TypeScript/production build passes (guard run `3b63d13a759345a091f94add52b2ab5a`). Vite's existing large-chunk advisory remains.
- The Windows tagged synthetic suite passes for `./storage/sqlcipher` and `./internal/platform/windowsprotectedstore` (guard run `1da4a7b7332c4aa0b3e6ac8c29e668f6`). Its new round trip extracts the encrypted synthetic SQLCipher snapshot from the ZIP, unwraps its key with the fresh recovery key, and reopens the snapshot to verify its store ID and revision.
- Portable archive inspection tests pass for valid metadata, secret-free JSON, key/payload wiping on close, wrong keys, malformed keys, payload tampering, and unexpected entries. The focused archive/recovery/API run passed under guard `cc31e97a78a54733a9566f05a6227a02`. It does not create a disk quarantine or open the candidate database.
- After closing the candidate on both the managed-export validation path and the tagged direct-parser test, the focused archive/recovery/API rerun passed under guard `08038d79e31c4b5d9891df6a382c1485`. The Windows tagged SQLCipher/protected-store rerun passed under guard `94cadc9a8d0f450faa67808bddd8dd08`; the SQLCipher package took 10.976 seconds and protected-store took 67.283 seconds. Projected C: free space stayed above the 50 GiB reserve (53.68–53.69 GiB).
- The export API boundary now rejects malformed key-display shapes without attempting envelope unwrap. Focused managed-export and backup-route tests passed under guard `817b1b1a5c7043659d9be432e1127c8f`; projected C: free space was 53.68 GiB against the 50 GiB reserve.
- An initial CGo attempt failed before tests because UCRT64 was not on `PATH`. The retry with `gcc` on `PATH` passed. The configured 50 GiB C: reserve remained available; Go cache, temporary files, and outputs used the private T: build root.

The rebuilt Continuity entry references `assets/index-1rRjeeL7.js` (SHA-256 `1341DF1CFFB5F2C0BC42C10783D56292ED7B384B20F39D4A15C9BC789A8AB35A`, 642,506 bytes) and `assets/index-D6v31t0Q.css` (SHA-256 `E4A7D488C32A6899F090F42DE43914FAEC3A1FC2B7798683FB13F3C6F00D8F8B`, 97,517 bytes). The HTML entry references both files; this records local build identity only.

## Owner policy

The owner directed portable recovery before the December 4 deadline and selected these defaults:

- Generate a new random 256-bit recovery key for each portable archive; never save the key in BHG or the archive.
- Require a fresh export and key after restore. A new key does not make older external archives unreadable; BHG can reject an old archive only after the independent freshness checkpoint advances.
- Retain seven daily, four weekly, and three monthly verified local snapshots. Portable exports remain outside BHG's managed local-retention scope.

## Implemented

- `internal/protectedstorage/recovery/` implements a version-1 AES-256-GCM envelope. It authenticates the vault ID, archive ID, generation, and SHA-256 digest of the encrypted vault payload. The payload digest is available before envelope creation; a whole-archive digest would create a circular dependency because the envelope is inside the archive.
- The envelope parser rejects duplicate/unknown JSON fields, trailing data, unsupported versions, malformed or noncanonical key encodings, changed archive bindings, wrong keys, and tampered ciphertext. The package returns the fresh key only to its immediate caller; the Continuity UI displays it in the synthetic candidate and does not save it.
- `internal/protectedstorage/retention/` deterministically selects the newest seven UTC daily, four ISO-weekly, and three monthly restore points. It returns no deletion plan for an invalid, duplicate, unavailable, or unverified inventory.
- The Windows SQLCipher local-backup path now verifies the full inventory, writes and reopens a new encrypted snapshot, applies the retention plan, and verifies the retained inventory again. When the inventory contains an unknown or unreadable entry, pruning stops before deleting existing copies.

## Synthetic verification

All heavy commands ran through `scripts/bhg-build.ps1` with explicit C: peak estimates. The Windows tagged tests used the already-retained local SQLCipher 4.20.0 prefix and matching UCRT64 toolchain; the prefix header and static library hashes matched the pinned source build artifacts. No dependency or lockfile changed.

- Job `5bc6aa2cb4904545b3f56a2a71bd3740`: `go test ./internal/protectedstorage/recovery ./internal/protectedstorage/retention` passed.
- Job `3e2cfddf03d64b51b522ddd46a1adca9`: focused SQLCipher local-backup retention integration test passed.
- Job `a13af341748e481b9bd7020fff7c7556`: `go test -tags=bhg_sqlcipher -count=1 ./storage/sqlcipher ./internal/platform/windowsprotectedstore` passed.
- An initial direct tagged build without the CGo include flags stopped before tests at `fatal error: sqlite3.h: No such file or directory`. The rerun with the verified local prefix passed; no SQLCipher files or build settings were copied into the repository.

## Continuity storage workspace follow-up

The Continuity home now mounts `apps/shared/StorageWorkspacePanel.tsx`. It can explicitly load the synthetic backup inventory, create a local snapshot only after separate synthetic-data and protected-local-vault confirmations, request a read-only quarantine preview, and create a bounded portable export after two separate confirmations. Inventory and preview fields are validated in the renderer; a preview must say `quarantined`, `verified-read-only`, `not-qualified`, `activation_allowed=false`, and `restored=false`. The panel never renders a database path and has no restore activation action. For portable export it displays a fresh key once, requires a separate acknowledgement before enabling the archive download, then offers to clear the key and object URL from page state.

- The storage workspace synthetic UI suite passed **4/4**, including key-before-download ordering, archive digest verification, and clear behavior. Guard receipt: `ae664f05668e4b8baa656aa63a3fedd4`.
- The focused API owner/confirmation test passed uncached. Guard receipt: `5cf3d05b3773485e9978d3fb94543cb5`.
- The Continuity workbench synthetic UI suite passed **5/5** after mounting the workspace. Guard receipt: `52ec09f08203422ea4b6430556a624c2`.
- `npm run build --workspace=@bhg/continuity` passed its TypeScript check and production build through `scripts/bhg-build.ps1`. Vite emitted its existing greater-than-500-kB JavaScript chunk advisory. Guard receipt: `3b63d13a759345a091f94add52b2ab5a`.
- The Windows SQLCipher and protected-store tagged suites passed. The new round trip extracts the exact encrypted synthetic SQLCipher snapshot from the archive, unwraps its vault key using the one-time recovery key, and reopens the snapshot to verify store identity and revision. Guard receipt: `1da4a7b7332c4aa0b3e6ac8c29e668f6`.

The rebuilt embedded Continuity entry references the following assets. These hashes identify the local files; they do not prove a running or installed product used them.

| App | Entry references | SHA-256 | Bytes |
| --- | --- | --- | ---: |
| Continuity | `assets/index-1rRjeeL7.js`, `assets/index-D6v31t0Q.css` | JS `1341DF1CFFB5F2C0BC42C10783D56292ED7B384B20F39D4A15C9BC789A8AB35A`; CSS `E4A7D488C32A6899F090F42DE43914FAEC3A1FC2B7798683FB13F3C6F00D8F8B` | 642,506 JS; 97,517 CSS |

UI/API tests use synthetic HTTP responses. The tagged SQLCipher test adds an isolated database/filesystem round trip, but these tests do not establish installed owner verification, current storage DACLs, LocalService execution of `CreatePortableLocalExport`, or physical deletion safety. The page-level key acknowledgement is not a qualified secure display or proof that the owner stored the key safely.

## Remaining work and limits

- Archive limits are 8 MiB per entry, 16 MiB total payload, and 32 MiB total archive, while local backups can be 128 MiB. Portable export remains synthetic-only until limits are reviewed or a larger streaming format is implemented.
- The restore path does not accept portable archives or unwrap their key. Fresh-key-after-restore state, unavailable-media reporting, and owner recovery after credential reset or device replacement are not implemented.
- The inspection core can authenticate a candidate in memory, but brokered disk quarantine, read-only SQLCipher integrity/schema/history preview, current deletion-checkpoint evaluation, and owner UI for import are not implemented.
- Restore still requires an independently qualified device-local checkpoint and remote monotonic witness. The current restore service has injected interfaces and synthetic test fakes, but no production authority, service endpoint, owner consent, or outage/recovery policy qualification.
- No portable restore was activated. The synthetic-only Continuity workspace does not yet handle brokered portable import/preview, setup, forget, unavailable media, or owner recovery after device/credential loss. Broker key custody, same-user process isolation, deletion across backups, redaction, independent freshness authority, and installed-owner acceptance remain open.
- This work does not enable real personal data, account/provider reads or writes, or provider dispatch. Life Pulse source coverage remains partial; synthetic account fixtures are not real Chime, Plaid, or PayPal connections.
