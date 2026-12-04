# Windows protected-storage container spike

Status: exploratory synthetic feasibility evidence only. This does not qualify BHG durable storage, enable personal-data persistence, change the production SQLite driver, or close a P0 acceptance gate.

## Reproduction identity

- Base repository revision: `5f6801a` (`Define protected local storage gates`). The prototype and this evidence were uncommitted at capture time.
- Host: Windows 11 Home, build `26200`, `windows/amd64`.
- Go: `go1.27.2 windows/amd64`; `CGO_ENABLED=1` for the primary run.
- Nested module: `experiments/protected-storage-container-spike`, `go 1.26.0`.
- Direct modules: `modernc.org/sqlite v1.61.0`, `golang.org/x/sys v0.49.0`.
- Source SHA-256:
  - `go.mod`: `5b447ac37d3c56924431e4dd24810fbecab8b4549591d3f047d42c7a4740d00e`
  - `go.sum`: `73d8f9e5776a31a8d5eb60d1cec809f56ba60ffdc13933ae5db6b12fd5c9e8e8`
  - `store_windows.go`: `c6071bdda2c9cf2b36d30a4710eb77fe207dec96a28bd9018c86a167688bf446`
  - `store_windows_test.go`: `899f9a20a075c78c141c2360baeb720bb9300274e9fccb3de322545dd5607f26`
  - `dpapi_windows.go`: `55ceb003d746f39375dc52c046cadcc09953ff783a34b6db584c55712af387dc`

## Result

`go test -count=1 -v ./...` passed 11 synthetic tests. The complete output is retained in [`2026-11-01-windows-container-spike-test.log`](2026-11-01-windows-container-spike-test.log).

The tests exercised same-user DPAPI reopen; one-file encrypted container layout; wrong-key and altered-ciphertext refusal; existing-file refusal during create; failed callback and failed snapshot-replacement preservation; blocked `ATTACH`, `VACUUM INTO`, and virtual-table creation after explicitly ending the candidate transaction; denied temp-table writes and temp/journal policy changes; denied extension loading; stale pending-file cleanup; marker scans; and a sorted 10,000-row temporary workload with no files in the isolated temp directory.

The synthetic 8 MiB snapshot update passed in 30 ms and produced an 8,409,445-byte encrypted container. This is one warm, uncontrolled observation, not a benchmark or performance qualification.

Additional successful commands from the module directory:

```text
go test -race -count=1 ./...
go vet ./...
go build -trimpath ./...
go mod tidy -diff
CGO_ENABLED=0 go test -count=1 ./...
```

The root text-integrity gate checked 239 UTF-8/LF text files and passed its seven self-tests during this checkpoint. `git diff --check` passed. These gates cover text formatting and this prototype; they do not qualify the application or storage design.

## Scope and limits

The experiment keeps SQLite in memory and writes a single authenticated AES-GCM snapshot containing the current-user DPAPI-protected random key blob and serialized main database. The tested callback path denies the listed SQLite escape operations, but those cases do not prove that every possible SQLite path is closed. The callback can mutate only the cloned candidate; active state changes only after snapshot replacement succeeds.

This did not test a second Windows user, another device, OS profile reset, concurrent processes, schema-version validation, restore or portable backup, rollback resistance, actual process termination during replacement, power loss, memory-dump or swap exposure, production packaging, or UI. It does not implement product Continuity storage. SQLite values remain plaintext in memory while open, Go memory clearing is best effort, and no protection from code running as the unlocked owner is claimed. Backup/restore and deletion checkpoint gates remain unresolved.

The SQLCipher Go-driver decision remains open. Zetetic's January 2023 response said it had no official Go driver and described the older `mutecomm` integration as outdated; recheck with Zetetic before procurement ([Zetetic discussion](https://discuss.zetetic.net/t/sqlcipher-is-supported-in-golang/5738)). The reviewed `omnilium/go-sqlcipher` v0.3.0 documentation says Windows is unsupported and its MinGW/OpenSSL path is not built or tested ([package documentation](https://pkg.go.dev/github.com/omnilium/go-sqlcipher@v0.3.0)). A source refresh on November 1, 2026 confirms SQLCipher 4.20.0 is the latest stable release, released October 27; 5.0.0-beta is a pre-release for beta testing, not production ([4.20.0 release](https://github.com/sqlcipher/sqlcipher/releases/tag/v4.20.0), [release list](https://github.com/sqlcipher/sqlcipher/releases)). These updated source facts do not change the exploratory test results above. No production engine has been selected; see the current comparison in [`../storage/2026-11-01-windows-go-storage-options.md`](../storage/2026-11-01-windows-go-storage-options.md).
