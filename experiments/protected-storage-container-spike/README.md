# Protected storage container feasibility spike

This Windows-only experiment evaluates a bounded alternative to SQLCipher: keep SQLite pages, journal state, and temporary state in memory; serialize the committed main database; encrypt each complete snapshot with AES-256-GCM; and store the random key as a current-user DPAPI protected blob in the same versioned container. The DPAPI blob is authenticated as GCM associated data. Initial creation uses a no-replace move; updates replace the prior encrypted snapshot only after the candidate snapshot has been written. It does not modify production storage or the P0 ledger.

The spike uses the already-pinned `modernc.org/sqlite` and `golang.org/x/sys` module versions in this isolated module. It is synthetic-only and does not contain personal data or credentials.

Run from this directory on Windows/amd64:

```powershell
go test -count=1 -v ./...
go build -trimpath ./...
```

The experiment checks same-user reopen, DPAPI-protected key access, GCM tamper and wrong-key refusal, no-replace first creation, failed-callback and failed-persistence preservation, stale pending-file cleanup, and absence of synthetic markers in the encrypted container. SQLite authorizer checks deny `ATTACH`, `VACUUM INTO`, temp-table writes, virtual tables, extension loading, and temp/journal policy changes on the tested callback path. A 10,000-row in-memory sort produced no filesystem artifacts in the isolated temp directory. It reports a single exploratory 8 MiB update timing. That timing is not a performance qualification.

Retained command output and scope limits are in [`docs/evidence/protected-storage/2026-11-01-windows-container-spike.md`](../../docs/evidence/protected-storage/2026-11-01-windows-container-spike.md).

This experiment does not implement the product vault, portable recovery, backup inventory, rollback-resistant deletion checkpoints, redaction, schema-version validation, process-wide coordination, crash recovery across device power loss, or a user-facing workflow. The SQLite database image and values are plaintext in process memory while open. Go runtime copies may remain in memory after best-effort clearing. The tested authorizer cases are not a proof against every SQLite escape path. No production or security-readiness claim follows from a passing spike.
