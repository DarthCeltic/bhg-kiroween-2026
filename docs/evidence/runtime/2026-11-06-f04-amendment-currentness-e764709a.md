# F04 amendment currentness after ledger reopen

## Identity and setup

- Integration branch: `codex/gmail-adapter-integration-20261104`
- Exact test commit: `e764709a` (`test: cover amendment currentness after ledger reopen`)
- Test: `TestSyntheticAmendmentCurrentnessIsRecheckedAfterLedgerReopen`
- Build tag: `bhg_synthetic_integration`
- Storage: ordinary synthetic SQLite execution ledger; evidence fixtures are in memory.

## Behavior and result

The test prepares two exact synthetic draft approvals, closes and reopens the ledger while both remain current, then imports and accepts a successor assertion for only one agreement. The next read-time currentness check stales and blocks the dependent approval and review. The unrelated agreement remains current and approved. No fake provider call, attempt, or receipt is created for the stale operation.

Focused and race tests passed on the integration branch:

```powershell
go test -tags=bhg_synthetic_integration -count=1 ./internal/experience/api -run '^TestSyntheticAmendmentCurrentnessIsRecheckedAfterLedgerReopen$'
go test -race -tags=bhg_synthetic_integration -count=1 ./internal/experience/api -run '^TestSyntheticAmendmentCurrentnessIsRecheckedAfterLedgerReopen$'
```

## Qualification limits

The execution ledger uses ordinary SQLite and the evidence store remains in memory. This proves neither protected-vault recovery nor installed service behavior. No PayPal provider endpoint is called and P0 remains draft-only.
