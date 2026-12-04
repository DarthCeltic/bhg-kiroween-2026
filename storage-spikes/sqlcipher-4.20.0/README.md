# SQLCipher 4.20.0 Windows/Go driver feasibility spike

This isolated spike builds the upstream SQLCipher Community Edition source at the exact tag/commit in `source-pin.json` with Go CGo on Windows UCRT64. It includes an explicit, DSN-disabled `database/sql` Connector so the candidate can exercise the existing `privatepersonal.Store` against the pinned native library. The adapter is spike-only: it is **not** a production key owner, protected broker, product vault, driver selection, or product qualification.

All records are synthetic. A fresh random 32-byte test key is held in process memory and sent to the existing restart-check child over a short-lived anonymous stdin pipe; the connector separately copies its input key and both Go and temporary C key buffers are wiped on a best-effort basis. Each SQLCipher handle is keyed before its first page read, and the native busy timeout is set before page access. The key never appears in a DSN, command line, environment variable, disk file, report, or fixture. A new synthetic integration test opens the real `privatepersonal.Open(SyntheticOnly: true)` path through this Connector, persists and recovers a Gmail source plus Continuity provenance, and confirms a wrong key is refused while real-data import remains disabled.

The Connector accepts only an explicit database path and `[]byte` key through `NewConnector`; `driver.Open` and `driver.OpenConnector` reject DSNs. The caller retains ownership of its original key slice and should wipe it; close the `sql.DB` first and then call `Connector.Close()` to wipe the connector's retained key copy. Bound SQL values are passed with prepared statements; temporary C key, value, database-path, and statement buffers are wiped after SQLite has consumed or copied them. This is best-effort memory hygiene, not proof that every runtime or native copy has been erased.

The spike still does not implement the selected DPAPI/current-user key boundary, LocalService owner handoff, backup inventory, portable recovery factor, deletion witness, rollback protection, same-user isolation, installer integration, or product UI. `privatepersonal.Status.RealDataImportAllowed` remains false.

## Pin and licensing

- Upstream release: [`v4.20.0`](https://github.com/sqlcipher/sqlcipher/releases/tag/v4.20.0), peeled commit `355d4db92d3404e71faa8088d071a71d767807f4`.
- The annotated tag object is `52252487a5cada9b430e8d4b20025790c5a6ba20`. Its OpenPGP signature verifies locally under the pinned Stephen Lombardo signing subkey; the signer UID is not Web-of-Trust trusted, and GitHub's API currently reports `unknown_key`. CI does not re-verify the OpenPGP signature. It verifies the exact pinned tag object and peeled commit, compares retained license text after normalizing line endings and trailing horizontal whitespace, records the Git archive hash, and builds from the checked-out commit. Do not interpret this as proof that the signing key identity was independently audited.
- Local Git archive SHA-256 observation: `66be2f2cd1345054709d1eb3fdf5e6665988051b5faa4349b9da007bc53b6d13`, generated with Git `2.56.0.windows.4`. Git archive encoding can vary with Git tooling; the hosted workflow verifies the annotated tag object and peeled source commit, then records its own archive hash rather than relying on a cross-version tar byte match.
- SQLCipher's CE license, SQLite's full upstream license statement, and the upstream autosetup build-script license are retained in `licenses/`. The Windows run records exact MSYS2 package versions and their license metadata, including OpenSSL. These build dependencies are not bundled into BHG.

The release page and immutable source tag are the version authority. A green spike does not settle the separate F13 licensing, support, or production-driver decision.

The spike library is statically linked into the Go test executable. The OpenSSL UCRT64 library is dynamically linked, so the test process needs the MSYS2 UCRT64 runtime directory on `PATH`. The hosted run captures the OpenSSL version and exact package metadata. This does not qualify BHG installer packaging or native-library servicing.

## Run

The only workflow is `.github/workflows/f13-sqlcipher-420-windows.yml`, started manually with its explicit synthetic-only confirmation. It uses a Windows runner and UCRT64 GCC/OpenSSL, builds SQLCipher static from the pinned source, then runs the standalone Go module with CGo enabled. The module uses a local replacement to import the root `privatepersonal` package for the synthetic integration test; it does not modify root `go.mod`. The BHG checkout sets `persist-credentials: false`, so its checkout token is not retained in the workspace while third-party configure, make, and compiler commands run. This remains excluded from the normal build and does not change production migrations, product wiring, or Continuity's real-data gate.

`--with-tempstore=always` maps to `SQLITE_TEMP_STORE=3` in the pinned source. After `PRAGMA temp_store=FILE`, querying `PRAGMA temp_store` reports the requested per-connection setting (`1`); that query does not report the effective backing mode. The checked compile-time `SQLITE_TEMP_STORE=3` option is the memory guarantee in this spike. The test exercises the attempted file mode under a sort workload.

The acceptance test exercises:

1. Exact SQLCipher/SQLite runtime version and enabled codec; open, write, close/reopen.
2. WAL mode with autocheckpoint disabled, a committed row retained in a live WAL, and a known-marker scan of regular files under the isolated database, backup, and temporary roots.
3. A `DELETE` rollback-journal transaction held open, journal existence, and a known-marker scan while the journal is live.
4. An attempted `PRAGMA temp_store=FILE` that reports requested value `1`, with `SQLITE_TEMP_STORE=3` as the memory guarantee, plus temporary-table/sort activity and a known-marker scan of the isolated database and temporary roots.
5. SQLCipher's encrypted-to-encrypted SQLite online backup API and readback using the same test key.
6. Correct-key reopen and cipher integrity check; wrong-key refusal for both the live database and encrypted backup; unchanged database/WAL bytes plus unchanged backup and SQLite-sidecar inventory after the rejected backup open; and refusal to read a copy whose ciphertext page was changed.
7. The explicit `database/sql` Connector opening `privatepersonal.Store` in synthetic-only mode, writing and reading a synthetic Gmail source and source-bound Continuity item, closing and reopening the database, recovering both records, and refusing a wrong key while `RealDataImportAllowed` remains false.

The scans read regular files beneath the isolated synthetic database, WAL, journal, backup, and redirected temporary roots and search only the four known synthetic marker strings. They are targeted marker checks, not exhaustive plaintext detection, and do not inspect unrelated operating-system paths.

This first pass is engine behavior only. `BackupTo` creates a direct SQLite online snapshot in another encrypted database. A separate, non-activatable synthetic quarantine probe can copy a bounded candidate snapshot to a fresh descendant path, compare source and destination SHA-256 digests, reopen it read-only, run SQLCipher's page-HMAC integrity check, and inspect the privatepersonal schema and aggregate row counts. This probe does not parse or authenticate a versioned archive manifest, establish the origin of the supplied snapshot, manage backup inventory, recover keys, consult an independent deletion checkpoint, or activate restored state. It is not product backup/restore qualification. The report binds engine evidence to the source pin, runner, compiler, OpenSSL package, build flags, Go toolchain, and test binary hash. Passing it is feasibility evidence only.
