# Portable replacement-recipient rehearsal

**Date:** 2026-11-21<br>
**Candidate:** `a64e453f9fefbd5972db24139e0c72918b168e5a`, dirty integration worktree<br>
**Scope:** Synthetic Windows SQLCipher/API rehearsal only. This is not clean-device recovery, installed-owner, DPAPI, service identity, or production activation qualification.

## Result

`TestPortableRecoveryDec4SyntheticDurableRehearsal` passed with the pinned SQLCipher 4.20.0/UCRT64 toolchain through `scripts/bhg-build.ps1`, guarded run `c9644a0cb73e4db09210d7f3caae9bb9`. C: had 51.76 GiB free before the 1.5 GiB estimate; the guard projected 50.26 GiB after the reservation, above the 50 GiB minimum. Go cache, temporary files, and outputs were routed to the private T: build root. `GOMODCACHE` was preserved and module downloads/checksum lookup were disabled for the run.

The rehearsal creates a separate empty synthetic SQLCipher recipient vault with owner ID `synthetic-replacement-device-owner`. A test-only identity-binding protector is used to prove the imported key envelope is openable under that ID and rejected under the original synthetic owner ID. Its bytes are not encrypted; this seam is not a confidentiality mechanism and does not model Windows DPAPI.

The mounted API preview rejects the original owner's session with HTTP 403 before preview. A replacement-owner session receives the exact archive metadata and a read-only quarantined candidate with activation disabled. The rest of the synthetic rehearsal binds the owner review/action to the replacement ID and reopens the committed synthetic recipient generation in a fresh process. The product-facing capability remains unavailable.

The first API attempt returned 503 because its validator required a local-backup retention receipt for a portable candidate. Portable candidate metadata has no such receipt. The validator now checks the exact candidate metadata fields returned by the protected SQLCipher import path and rejects local-retention claims. Focused positive and stale-preview API tests passed in guarded run `e1fa210b4c52492b8e304da42cfc0dea`.

## Limits

This does not establish clean-device bootstrap, provision a new installed owner session, qualify broker/service identity or protected-key custody, mount the recovery owner experience in Continuity, or qualify the independent device-local and remote freshness witnesses. No real personal data, owner keys, external archives, or provider integrations were used. The mounted production owner flow and activation remain open build blockers.
