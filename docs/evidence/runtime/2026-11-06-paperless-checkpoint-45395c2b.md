# Synthetic document checkpoint and private package evidence

Checkpoint date: 2026-11-05 (Eastern)

## Source and behavior

- Source commit: `45395c2bfac2ed5c7ff8a40d45acbd1564412e09` on private branch `codex/gmail-adapter-integration-20261104`.
- The synthetic Paperless change cursor and replay receipts now have a SQLCipher-backed repository on the service-owned `privatepersonal` connection. Persisted fields are restricted to the fixed synthetic connector/source, fixed fixture cursors, digest-derived change IDs, digests, timestamps, counters, and opaque wake receipts. The adapter rejects other connector IDs and content-bearing receipt IDs.
- The UI labels this state `service-store-candidate-unqualified`. Imported document copies, titles, passages, and approval examples remain process-session-only. This is not a real Paperless connector, a qualified personal-data vault, or a real-data authorization.
- Runtime composition attaches the repository only when the qualified protected-workflow store exposes the repository capability. Unpackaged development continues to report process-session-only state.

## Focused recovery evidence

- `go test ./...` passed on this source tree.
- `go test -tags=bhg_sqlcipher -count=1 ./storage/sqlcipher ./internal/platform/windowsprotectedstore` passed on Windows/amd64 with the pinned SQLCipher 4.20.0 source/library and MSYS2 UCRT64 toolchain.
- The tagged SQLCipher tests persist a synthetic change checkpoint, close and reopen the encrypted database, verify the exact cursor/replay receipt, reject stale compare-and-swap and non-Paperless scope, and refuse payload tampering.
- The tagged upgrade test removes only the new checkpoint table/schema marker from a disposable synthetic encrypted database, reopens through the additive migration, then verifies the exact existing Passport item is unchanged and a clean synthetic checkpoint is available.
- API recreation with a shared repository and the full synthetic Paperless lifecycle pass; the fixture produces no external provider calls or document-content checkpoint writes.
- `go test -race -short ./internal/connectors ./internal/experience/api ./internal/storage/privatepersonal ./cmd/bhg`, `go vet ./...`, and `go build -buildvcs=false ./...` passed.
- `npm test --workspace @bhg/commitments` passed 599/599; `npm run build` passed for Commitments and Continuity. On the final documentation tree, `npm run check:text` passed 1,334 UTF-8/LF files, `npm run test:text` passed 115/115, `git diff --check` passed, and the private MSIX/SBOM unit tests passed 7/7. `golangci-lint` is not installed.

## Exact private product package

- Package: `<local-dev-root>\BHG-research\open-source-fit-2026-11-05\morning-integration\private-product-45395c2b-v1.0.0.10\BHG-1.0.0.10-unsigned.msix`
- Package version: `1.0.0.10`; build kind: `private-product`; Go tags: `bhg_sqlcipher` only.
- Package SHA-256: `fe07bf97be1882d29da456553e00a1ab045d2cb72a27c9dccb819e1aaec6586f`.
- Broker SHA-256: `c326ca72ee09155703276c3632c43e8a815788d183a48236b04c8b8f80e1ea2a`.
- Pinned engine: SQLCipher v4.20.0, source commit `355d4db92d3404e71faa8088d071a71d767807f4`, static library SHA-256 `c87b75127d3ee030c7ee84dd670031f3963e32f8aa9933688e8566c71aa4c14a`.
- Syft 1.56.0 inventory: 109 package records, 277 file records, 286/286 unpacked payload matches. Raw SBOM SHA-256 `ff579c9f6567cfd504fd95bf84f6aa0fe94600416c395cfae46680674ec5ef4c`; CycloneDX SHA-256 `b7ce7ab582ad822f374c99b126a7b3b976b5161d257089e8417e6c7453d97231`.
- The package builder's tagged engine/opener tests, locked WebView2 restore/publish, both frontend builds, package readback, and SBOM inventory passed. The independent hash-bound receipt verifier passed for the exact commit/package. Evidence is under `<local-dev-root>\BHG-research\open-source-fit-2026-11-05\morning-integration\private-product-45395c2b-v1.0.0.10\release-evidence\`.
- The MSIX is unsigned and uninstalled. It is not ready for installation or real data. No broker, service, owner ceremony, or provider workflow was exercised by this package build.

## Installed Passport owner milestone

- The exact-source preflight report is `<local-dev-root>\BHG-research\open-source-fit-2026-11-05\morning-integration\passport-preflight-45395c2b\passport-restart-acceptance.json`, SHA-256 `a425a4f434b54a2383b5cc7fac19f71dec42ba9b5c6592d709a768c94b2263c1`.
- It stopped before package or service changes with `authorized_disposable_windows_host_not_confirmed`, `real_owner_hello_or_fido_ceremony_unavailable`, and `isolated_runner_temp_directory_unavailable`.
- Therefore, installed LocalService save -> full UI/broker/service restart -> exact same Passport item and citation recovery is **not demonstrated**. The tagged SQLCipher component recovery test is not installed-service acceptance. No physical Hello/FIDO ceremony, same-user process denial, installed API request, or real-data path is claimed.
- Prepared owner run: on an authorized disposable Windows host with an isolated `RUNNER_TEMP` and Owner physically present, run `scripts/test-windows-packaged-product.ps1 -EvidenceDirectory <private-evidence-dir> -ExpectedSourceCommit 45395c2bfac2ed5c7ff8a40d45acbd1564412e09 -PassportRestartAcceptance -AuthorizedDisposableWindowsHost -OwnerAvailableForRealCeremony`. The harness must use real Windows Hello/FIDO and then verify the same exact saved item/citation after the full restart; it may not substitute a virtual authenticator.

## Hosted checks and plan state

- GitHub Build and Test run [42145340456](https://github.com/DarthCeltic/brain-housing-group/actions/runs/42145340456) and Text Integrity run [42145340518](https://github.com/DarthCeltic/brain-housing-group/actions/runs/42145340518) failed before any job steps; step lists are empty and the owner-bundle job was skipped. No hosted tests ran and GitHub run data exposed no cause.
- All 28 workstreams remain selected, accepted `0/28`; the 50 P0 cases remain `NOT_TESTED`. Provider dispatch, invoice sending, and payment recording stay disabled. The Paperless pilot remains synthetic-only.
