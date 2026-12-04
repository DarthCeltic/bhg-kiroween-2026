# Portable recovery hard deadline and handoff

**Status:** implementation authorized by the owner's later direction; this note remains a roadmap and records no qualification result.

## Owner decision

On 2026-11-15, the owner clarified that BHG's current device-local recovery boundary is acceptable as an interim. On 2026-11-19, the owner directed that portable recovery be built for the 2026-12-04 deadline, selected a new random recovery key per archive that BHG never stores, required a fresh export and key after restore, and adopted conservative defaults for real-data retention. The completion review remains due by **2026-12-03, 23:59 America/New_York**.

These owner decisions authorize implementation of the owner workflow and synthetic verification. They do not qualify the product vault, select or replace the production database driver, authorize real-data import, or waive the storage, deletion, freshness, process-isolation, and installed-owner requirements. Keep real personal-data paths closed until those requirements pass.

## Readiness bar

Portable recovery is ready only when the approved owner workflow and implementation are supported by a versioned authenticated recovery envelope, strict archive parsing, isolated restore quarantine, crash-safe activation, correct key lifecycle behavior, and independently reviewed synthetic Windows evidence. Wrong-key, tampered, stale, unavailable, malformed, interrupted, or unauthorized same-user cases must fail closed. A spike, source-only implementation, or successful restore without its freshness and backup-deletion dependencies is not readiness.

The full product tasks remain in [the protected-local-storage roadmap](../../../.kiro/specs/protected-local-storage/tasks.md). This handoff records the dated gates:

| Target date (ET) | Completion gate | Status on 2026-11-15 |
| --- | --- | --- |
| 2026-11-18 | Approve the threat model, same-user peer boundary and exclusions, lock lifecycle, and device-local/portable recovery experience. | Portable recovery selected; independent threat-model and owner-path review remain open. |
| 2026-11-20 | Approve and qualify the independent deletion/freshness checkpoint authority, including trust, outage, disagreement, stale-state, and recovery behavior. Missing or stale authority must keep restore quarantined and forget incomplete. | Open |
| 2026-11-23 | Approve recovery-key issuance, one-time display, replacement/revocation, rotation, and owner recovery after loss, credential reset, or device replacement; bind states to synthetic tests. | Per-archive random key, no BHG storage, and fresh export/key after restore selected; implementation and review remain open. |
| 2026-11-25 | Approve local and portable backup retention, unavailable-media handling, managed-backup inventory, and the backup scope needed for complete forget. | Conservative local policy selected: seven daily, four weekly, and three monthly verified snapshots; implementation and review remain open. |
| 2026-11-26 | Complete the pinned Windows engine, key-owner, native dependency, and licensing review. SQLCipher 4.20.0 feasibility is not a production-driver selection; SQLite SEE AES-256-GCM evidence remains required. | Open |
| 2026-11-28 | Approve the versioned portable archive, authenticated manifest, strict parsing limits, path rules, restore quarantine, and crash-safe activation contract. | Open |
| 2026-12-01 | Complete the implementation after the design and owner decisions above pass. Keep imported candidates quarantined until integrity and freshness checks pass. | Open |
| 2026-12-02 | Pass clean Windows synthetic tests for export/recovery, backup retention, key replacement, wrong-key/tamper refusal, stale or missing checkpoint, malformed archive, interrupted activation, and same-user denial. | Open |
| 2026-12-03 | Finish independent review and the owner-ready evidence packet; record a ready/no-go decision before the hard 2026-12-04 deadline. Any open required gate means not ready. | Open |

These dates are completion targets derived from the owner's deadline, not claims that the decisions or qualification work are complete. The schedule does not waive any active spec gate.

## Evidence and boundary today

- The pinned SQLCipher 4.20.0 Windows synthetic engine feasibility run passed 18/18 acceptance tests after a fresh native build from the pinned source. The receipt binds that result to candidate `18b3099c`; it does not qualify the production vault or select the driver.
- On candidate `51847a95`, guarded synthetic tests passed for `storage/sqlcipher`, `windowsprotectedstore`, and `privatepersonal`, and the safe current-user DPAPI component tests passed. These tests do not establish installed LocalService key ownership or the same-user service boundary.
- The LocalService end-to-end probe is restricted to a disposable hosted Windows runner. It was not run on the developer workstation. The SQLite SEE spike remains unrun.
- The authenticated portable recovery envelope, one-time key display, independent rollback-resistant deletion authority, retention/pruning implementation, product packaging, and installed-owner acceptance remain open.

Until these gates pass, keep BHG's existing storage labels and data restrictions. Do not infer a personal-data vault from the current device-local interim or synthetic SQLCipher results.
