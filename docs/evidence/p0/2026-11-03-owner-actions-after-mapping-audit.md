# Owner actions after the active-spec mapping audit

Date: 2026-11-03
Status: engineering review only; no owner decision or P0 case adopted
Scope: the five remaining gap rows in `2026-11-03-active-p0-spec-mapping-audit-draft-v1.0.md`

## Decision summary

No immediate owner answer is needed to keep engineering moving on the five remaining gap rows. The owner has already selected all 28 workstreams, portable design from day one with Windows qualified first, stateless requests plus consented stateful sessions, same-user process isolation, and the strongest applicable P0 practice. The active requirements and storage design still need to be brought into line with that direction. This note does not alter those requirements, the P0 manifest, or candidate v1.0.

| Gap row | Engineering work before adoption | Owner action now |
| --- | --- | --- |
| `P0-SOURCE-002` | Keep the current P0 importer session-only as its active spec requires. Move close/reopen persistence to the protected-storage and durable Continuity acceptance path, after storage, restore, deletion, and redaction gates qualify. Do not put personal source bytes in the synthetic execution ledger. | None. The owner has already selected durable Continuity in the full plan; engineering must sequence it behind the adopted protection gates. |
| `P0-CONFLICT-004` | Specify a version-bound resolution event that records the conflict, selected assertion version, alternatives, supporting evidence, actor, recorded time, and history link. The event must not erase alternatives or itself authorize an operation; stale versions remain blocked. | None. The owner selected conflict handling as part of the full plan; event schema and stale-state behavior are engineering work. |
| `P0-EGRESS-002` | Define the exact post-redaction payload preview, including destination, purpose, field names, and canonical bytes/digest. Independently compute the expected redacted payload. A preview must not send data or imply consent. | None. Exact outbound disclosure is already required by the safety steering; implementation must make it observable. |
| `P0-RECOVERY-007` | Specify restore quarantine and epoch transitions, including what evidence is required to leave quarantine and the fail-closed path when the checkpoint is missing, stale, or unavailable. Keep provider dispatch and connectors closed during restore. | None for the fail-closed behavior. The owner has selected backup, restore, and rollback-resistant deletion work; implementation choices remain in the storage design lane. |
| `P0-PRIVACY-002` | Define the deletion checkpoint independently of the vault and its backups, and prove that restoring an older backup cannot resurrect a forgotten item. Keep deletion incomplete and restore quarantined if the checkpoint cannot be verified. Do not call a backup-only tombstone rollback-resistant. | A later, prepared choice is needed before any remote checkpoint is connected: **local-only checkpoint** preserves the no-remote-metadata boundary but leaves portable restore unqualified; **device checkpoint plus an opt-in remote monotonic witness** supports cross-device rollback detection but discloses a narrowly defined opaque vault identifier and epoch/deletion digest, adds an online dependency, and must fail closed when unavailable. Recommended direction: build both capability paths, but keep the remote witness disabled until the owner reviews the exact destination, fields, retention, and consent flow. No external write is authorized by this audit. |

The storage spec already requires stale restores to remain quarantined, and its task list calls for a device-local hardware-backed freshness checkpoint and an independent remote monotonic witness. The remote witness's exact service, metadata, retention, outage, and consent contract is not yet specified. Prepare that concrete review only after the storage design names the implementation and data flow; it does not block the synthetic P0 audit work.

## Owner action when the packet is ready

After engineering resolves the five gaps, prepare one immutable successor packet containing the final row mappings, exact independent oracles, named test targets, and source/version references. Present Owner with that exact digest for adoption. Until that review and a fresh passing preflight, leave the 50 frozen manifest cases `NOT_TESTED` and do not run the mapped suite.

## Integrity boundary

The audit supplement reports the frozen manifest SHA-256 as `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d`, adopted requirement-index SHA-256 as `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788`, and candidate v1.0 SHA-256 as `085eca93f52224081e444c33e521120be928ba56e8bc05ee07708278725a7251`. This note is outside candidate v1.0. It changes none of those artifacts, adopts no proposed row, registers no test, reports no P0 pass, and authorizes no provider call.
