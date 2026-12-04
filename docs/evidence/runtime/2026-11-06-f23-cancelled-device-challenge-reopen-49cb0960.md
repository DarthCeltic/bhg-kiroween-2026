# F23 cancelled device challenge recovery after SQLCipher reopen

## Identity and setup

- Integration branch: `codex/gmail-adapter-integration-20261104`
- Exact test commit: `49cb0960` (`test: recover cancelled device approval after reopen`)
- Test: `TestSyntheticFamilyDeviceApprovalAPIRecoversCancelledChallengeAfterSQLCipherReopen`
- Toolchain: Windows/amd64, pinned SQLCipher 4.20.0 and MSYS2 UCRT64.
- Data: two synthetic principals/devices and one synthetic Passport item.

## Behavior and result

The test prepares an exact device-approval challenge and cancels it. Execution is denied; no operation receipt is created and the original Passport item version remains unchanged. It closes and reopens the same SQLCipher database, then reads the approval by challenge ID and operation ID using GET only. Both reads retain the participant, device, item, version, action digest, time bounds, and revoked state. Result data remains omitted; another adult receives a content-neutral denial. The store remains `synthetic-only-unqualified` with `RealDataImportAllowed=false`.

Focused tagged test passed:

```powershell
go test -tags=bhg_sqlcipher -count=1 ./internal/experience/api -run '^TestSyntheticFamilyDeviceApprovalAPIRecoversCancelledChallengeAfterSQLCipherReopen$'
```

The combined focused race suite including F05 and F17, full tagged API suite, and tagged API vet passed with the pinned package build environment.

## Qualification limits

UI commit `2cc634cc` connects the same recovery boundary to the family-device rehearsal: the remembered opaque operation is recovered through GET-only reads, a revoked state is rendered as terminal, and approve/execute controls are absent. `FamilyDeviceApprovalRehearsal.test.mjs` passes 40/40; the full Commitments UI suite passes 812/812; `npm.cmd run build:commitments` passes. The tests use the repository's server-rendered component harness; no live browser capture is retained.

This is synthetic API/store/component evidence only. It does not prove physical device pairing, two real adults, native phone approval, installed-service recovery, or F23 acceptance.
