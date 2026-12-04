# F17 synthetic Gmail source recovery through SQLCipher

## Identity and setup

- Integration branch: `codex/gmail-adapter-integration-20261104`
- Exact test commit: `a00fa52f` (`test(gmail): cover synthetic SQLCipher recovery composition`)
- Test: `TestF17GmailSourceRecoversAcrossSyntheticStoreReopenButPassportSaveStaysBlocked`
- Toolchain: Windows/amd64, pinned SQLCipher 4.20.0 and MSYS2 UCRT64.
- Data: fixed synthetic account, message, source citation, and test store only.

## Behavior and result

The test sends one synthetic captured message through the normal Gmail capture API into the SQLCipher-backed personal-data candidate. It verifies that Passport save/list/forget remain blocked while the candidate reports `RealDataImportAllowed=false`. After closing and reopening the same database and handler, a GET recovers the exact source reference, digest, and citation. Disconnect clears account connection state while retaining the source record. The OAuth browser opener and real mailbox are not called.

Focused tagged test passed:

```powershell
go test -tags=bhg_sqlcipher -count=1 ./internal/experience/api -run '^TestF17GmailSourceRecoversAcrossSyntheticStoreReopenButPassportSaveStaysBlocked$'
```

Its focused race variant, SQLCipher-tagged API vet, the combined F05/F17/F23 race suite, and the full tagged API suite passed with the product build's pinned `CGO_CFLAGS`, `CGO_LDFLAGS`, and UCRT64 `PATH` settings.

## Qualification limits

This is synthetic service/API/store candidate evidence. It is not a real Gmail connection, OAuth consent, protected-vault qualification, Passport save, installed UI, or owner acceptance. Real-data import remains disabled.
