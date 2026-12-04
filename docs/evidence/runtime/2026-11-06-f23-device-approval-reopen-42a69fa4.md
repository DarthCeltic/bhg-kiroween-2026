# F23 synthetic device approval recovery after SQLCipher reopen

## Identity and setup

- Branch: `codex/gmail-adapter-integration-20261104`
- Exact tested commit: `42a69fa4e3e17c49b621b3b184c33f8be0260d6e`
- Test: `TestSyntheticFamilyDeviceApprovalAPIRecoversLostResultReadOnlyAfterSQLCipherReopen`
- Toolchain: Windows/amd64, Go 1.27.2, pinned SQLCipher 4.20.0 prefix `<local-dev-root>\BHG-research\overnight-2026-11-06\sqlcipher-prefix-candidate`, MSYS2 UCRT64 `C:\msys64\ucrt64`.

## Behavior and result

The tagged API test creates two synthetic adult compartments and two synthetic device records, creates an exact item action, approves it through the designated synthetic device, and executes it once while deliberately dropping the HTTP response. It closes the API/store/connector, reopens the same SQLCipher database, and recovers the consumed challenge and exact redacted operation receipt by GET. The recovered item is version 2 with the same content digest and cursor. The recovery server observes zero execute POSTs. A second adult cannot look up the operation, and the store stays `synthetic-only-unqualified` with `RealDataImportAllowed=false`.

The focused tagged test passed on the exact commit. The default API package suite also passed; tagged API vet, `gofmt`, and `git diff --check` passed. The first local tagged invocation omitted the MSYS2 `bin` directory from `PATH` and failed during cgo setup; rerunning with the package build script's PATH setup passed. This was an invocation issue, not a test or product failure.

## Qualification limits

This is synthetic API/store evidence. The test authenticator is not owner presence or a physical phone credential. It does not prove native phone transport, real device pairing, installed service restart, protected-vault qualification, or two real devices. Hosted Build and Test and Text Integrity for the pushed branch later failed before any job steps under the existing Actions account restriction.
