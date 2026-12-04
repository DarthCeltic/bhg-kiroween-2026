# P0-APPROVAL-007 target correction (v1.0 draft)

- Candidate: `bhg.p0-owner-review.v1.4`
- Case: `P0-APPROVAL-007` / `TD-APPROVAL-007`
- Status: proposed engineering correction; owner adoption remains open.

## Correction

The v1.2 oracle's prose described `./internal/experience/api`, while its row-local target and test-map v1.1 specified `./internal/execution`. Candidate v1.4 aligns the oracle and proposed test-map target to `./internal/experience/api`. The draft sends duplicate-key, escape-equivalent duplicate-key, invalid-UTF-8, and trailing-value authority JSON to the exact approval endpoint and compares trusted persisted state. That endpoint boundary belongs to the API package; generic decoder tests in `internal/strictjson` are adjacent component evidence only.

This changes only the proposed package target and makes its already-described exact API-boundary focus explicit. The case meaning, synthetic subcases, expected rejection-before-consumption behavior, approved anchors DC-01 and R-010, and open owner-review boundary are unchanged. It does not implement or register `TestP0Approval007`.

## Protected inputs and execution boundary

- Frozen manifest: `adbcf4ae7e6e849e9edd2badf98880f471d5605db08b53aaf637d04c97a36f3d`; 50 rows remain `NOT_TESTED` with null build hashes.
- Adopted v0.6 requirement index: `9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788`; unchanged.
- Owner choices v0.9: `9e573091d205ce308c4a7eef0921d7dcf1ecaa4952b4304d2d2832f1ca6fd6ce`; unchanged.
- The prior v1.3 candidate, packet, and matrix remain byte-for-byte preserved and digest-bound as predecessor artifacts.
- No mapped P0 suite was run, no acceptance case was registered or marked tested, and no provider call was made.
- The full P0 packet and model-oracle adoption remain owner actions.
