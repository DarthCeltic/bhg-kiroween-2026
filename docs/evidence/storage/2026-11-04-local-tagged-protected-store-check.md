# Local tagged protected-store compile and test check

Date: 2026-11-04
Candidate source commit: `69899c9481db0bee6119b39693000c0f0234237b`
Result: focused SQLCipher candidate tests and tagged package compilation passed; LocalService qualification did not run.

## Environment and commands

The ordinary PowerShell Go environment does not include the SQLCipher header path. A direct `go test -tags bhg_sqlcipher` attempt stopped at `fatal error: sqlite3.h: No such file or directory`. This identifies a missing local CGo include configuration, not a SQLCipher source or opener failure.

The retained local UCRT64 qualification prefix was then selected explicitly with `CGO_ENABLED=1`, `GOOS=windows`, `GOARCH=amd64`, `CC=gcc`, `CGO_CFLAGS=-DSQLITE_HAS_CODEC -I<pinned-prefix>/include`, and the matching SQLCipher/OpenSSL link flags. Using the prepared environment wrapper, the following checks passed against the candidate source:

- `go test -tags bhg_sqlcipher -count=1 ./storage/sqlcipher ./internal/platform/windowsprotectedstore`
- `go test -run '^$' -tags bhg_sqlcipher -count=1 ./cmd/bhg`
- `go test -run '^$' -tags bhg_sqlcipher ./internal/platform/windowsisolation`

The first two commands ran the adapter and opener unit tests and compiled the service entry point. The third compiled the expanded disposable-runner acceptance test without running it.

## Same-user acceptance coverage added

The disposable hosted Windows probe now attempts, from a restricted same-user process, to read, replace, delete, and rename the database and DPAPI key envelope; request `WRITE_DAC` and `WRITE_OWNER` on the vault directory and both files; and create the conventional WAL, SHM, and rollback-journal paths. It also denies service-root, store-root, and vault enumeration. A passing opt-in run must retain `ERROR_ACCESS_DENIED` for these operations and retain the service's synthetic record across restart.

## Qualification boundary

This local run used a package adapter candidate whose private-personal store remains synthetic-only. It did not install a Windows service or package, run the opener as restricted LocalService, execute the peer-denial test, or prove nonempty store recovery through the installed application. The expanded service test is opt-in for a disposable GitHub-hosted Windows runner. GitHub Actions was not run for this candidate because the account spending restriction is still in effect. Product storage, same-user isolation, backups, restore quarantine, rollback-resistant deletion, and real-data use remain unqualified.
