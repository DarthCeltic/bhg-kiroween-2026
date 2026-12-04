# Household plan storage and provider map checkpoint — 2026-11-15

## Source scope

This checkpoint records the work on `codex/money-planning-partner-20261114`, based on `7b8f1bc11b7982e875dceba7f5ce40f421acff88` in the isolated private worktree.

The shared Commitments/Continuity planner now offers Save/Reopen for the narrow dated household plan through the packaged broker API. The UI checks revisions before replacement, accepts only a matching write/readback receipt, and keeps reopened household values in renderer memory while the owner session remains verified. Tab-session writes restore a pre-overlay household baseline, including accepted and undo history; failed or expired owner-session verification clears the overlay. The generic protected-read error now uses context-neutral wording rather than referring to a PayPal read.

The runtime constructs the owner-bound household repository only inside the qualified protected-workflow path. The current unpackaged run has no such factory and cannot establish a protected readback. The direct loopback household-plan request was denied at the packaged-broker boundary (HTTP 403); the UI translates that response into its protected owner-session guidance.

## Guarded verification

- `luna-household-ui-regression`, expected C: use 0.5 GiB, run `e499227fd33e48ecb9e16f92767f7269`: 7 tests passed, including the unique fictional pickup marker, sanitized tab storage, a fresh locked state read, session expiry, and separate stale-revision/capability guidance.
- `luna-commitments-typecheck`, expected C: use 0.5 GiB, run `c1b61fc19bbe427983bdfb2ee85d1925`: `tsc --noEmit` passed.
- `luna-continuity-typecheck`, expected C: use 0.5 GiB, run `c11b2e9abd89467b9e8174cd25ab1bba`: `tsc --noEmit` passed.
- `luna-household-go-focused`, expected C: use 1 GiB, run `6e3b324682fe4741a5115508f343d9e2`: the focused household validation and synthetic repository tests passed in `internal/context` and `internal/storage/privatepersonal`; `cmd/bhg` compiled with no matching test selected.
- `scripts/run-local.ps1` rebuilt both embedded apps through its integrated 3 GiB reservation and restarted the unpackaged preview at `http://127.0.0.1:57143`. At admission, C: had 53.93 GiB free with no other reservations, projecting 50.93 GiB. Both `/commitments/` and `/continuity/` returned HTTP 200; both served JavaScript bundles contain the Household plan storage panel heading. The original browser tab remained open at the same port.
- `git diff --check` passed after the source, spec, evidence, and generated-asset changes.

The Vite builds completed with the existing large-chunk warning and an ineffective dynamic PayPal invoice import warning.

## Served asset identity

| App asset | SHA-256 |
| --- | --- |
| Commitments `index.html` | `8e6763de8fd19fa1f7dad298ab6fdf70c75421f0323d9b72596cee86a5f85087` |
| Commitments `index-raCgdC7O.js` | `03e72b9266ae5d62c131f68f74f1468c6f260a762e0cdbdcb4154c9b97b2380a` |
| Commitments `index-B1k1X-lm.css` | `47db181d99bcb979e5b18f67f29415435ed9ba593912a3928964cb0c2e948cc2` |
| Continuity `index.html` | `b9ca30ddb2ef58c3fffe6271434811160c511e465b4192d84bc3c2cb34386279` |
| Continuity `index-BagLA6mr.js` | `45dde2c9662c924ec889aa0f3278488c9d7d91da15fcc20616772671d7a86376` |
| Continuity `index-DOJ4_nVI.css` | `8c9224fb436cf775731f1490f222b9bc270ce1e9a55546675bfe4b245fed7be8` |

## Provider and installed-owner boundaries

The `.kiro/bhg/` index now routes to the finance provider specs, implementation/readiness code, and dated research. It records Plaid Transactions as proposed, Chime only as a possible Plaid institution after runtime support checks, and current PayPal reporting panels as deterministic synthetic reads. No Plaid, Chime, PayPal, Cash App, Venmo, payroll, or other financial account was connected or queried; no provider credentials or financial data were used.

This preview does not establish installed-owner acceptance. Real-owner release still needs an explicit lock/relogin and same-owner session check, plus installed store/key qualification, backup/restore quarantine, recovery, and deletion evidence. The frontend regression verifies the session-storage sanitizer and fresh locked state; it does not replace that installed acceptance.
