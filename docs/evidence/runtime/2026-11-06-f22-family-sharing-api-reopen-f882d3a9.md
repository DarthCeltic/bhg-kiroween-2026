# F22 synthetic family sharing API recovery after SQLCipher reopen

## Identity and setup

- Integration branch: `codex/gmail-adapter-integration-20261104`
- Exact integrated test commit: `f882d3a9304c93c5862b62ef772bf431e3b6a3a7`
- Test: `TestSyntheticFamilySharingAPIRecoversRevocationReceiptAfterSQLCipherReopen`
- Toolchain: Windows/amd64, Go 1.27.2, pinned SQLCipher 4.20.0 prefix `<local-dev-root>\BHG-research\overnight-2026-11-06\sqlcipher-prefix-candidate`, MSYS2 UCRT64 `C:\msys64\ucrt64`.

## Behavior and result

The tagged test uses two synthetic principal fixtures and normal family-sharing API handlers over a SQLCipher-backed candidate store. It creates two isolated compartments, reviews an invitation bound to one exact item version and digest, accepts the exact read grant, reads that item, revokes the grant, and confirms the recipient loses access. After closing and reopening the same database and rebuilding the handler, a GET-only recovery returns the exact redacted revoked-grant receipt at the same revision. Direct and granted item reads remain content-free denials, and the response does not disclose the item body.

The focused tagged API test and its race variant passed on the builder commit. The same test remains included in the full SQLCipher-tagged API suite on the integration branch. The reopened store remains `synthetic-only-unqualified` with `RealDataImportAllowed=false`.

## Qualification limits

The identities and authentication adapter are synthetic test fixtures. This is API/store candidate evidence only; it does not establish independently verified adults, physical devices, installed service recovery, a qualified protected vault, custody policy, or acceptance of F22. No real family data or account was used.
