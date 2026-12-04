# Private product package and preview evidence

Recorded: 2026-11-04 23:42 EST
Repository: `<local-dev-root>\BHG-agent-worktrees-20261104\gmail-adapter-integration`
Branch: `codex/gmail-adapter-integration-20261104`
Commit: `9bdc0038200bfe5207a941ec1c176373f8bdab15`

## Product package

- Command: `powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/build-windows-msix.ps1 -Publisher 'CN=BHG Private Local Candidate' -PackageVersion '1.0.0.0' -SqlCipherPrefix '%TEMP%\bhg-sqlcipher-v420-327279e674784a97a738d88195ebd76c\prefix' -SqlCipherUcrt64Root 'C:\msys64\ucrt64' -SqlCipherSourceDirectory '%TEMP%\bhg-sqlcipher-v420-327279e674784a97a738d88195ebd76c\source' -OutputDirectory '%TEMP%\BHG-MSIX-9bdc003-20261105'`
- Product artifact: `%TEMP%\BHG-MSIX-9bdc003-20261105\BHG-1.0.0.0-unsigned.msix`
- Package SHA-256: `be382c2b1d31a087d5ea69bded91c91d48bc1237306a736645832ffde61426e1`
- Unpacked broker: `%TEMP%\BHG-MSIX-inspect-9bdc003-20261105\bhg.exe`
- Broker SHA-256: `47236cd2d449b9747b287bf7862c5c16160c2f618a06c370c0d5c966487e5cdc`
- Unpacked package manifest: `private-product`, Go tag `bhg_sqlcipher`, Go 1.27.2 Windows/amd64, repository commit above, `vcs.modified=false`.
- Protected store opener recorded in manifest: `internal/platform/windowsprotectedstore.OpenProtectedStore`.
- SQLCipher source: v4.20.0, annotated tag object `52252487a5cada9b430e8d4b20025790c5a6ba20`, source commit `355d4db92d3404e71faa8088d071a71d767807f4`.
- SQLCipher configuration: `--with-tempstore=always`, static enabled, shared disabled, codec and init/shutdown hooks enabled. Header SHA-256 `213d3a43c1cd5eebe43c8c6a56d8b7b9f54c346f34e351f4b562b2c08f8ea1e1`; static library SHA-256 `c87b75127d3ee030c7ee84dd670031f3963e32f8aa9933688e8566c71aa4c14a`.
- The package build ran the tagged SQLCipher and Windows protected-store engine tests successfully. Independent `MakeAppx unpack`, broker hash, `go version -m`, and PE import inspection matched the manifest. `objdump` showed `libcrypto-3-x64.dll` and no SQLite DLL, consistent with static SQLite linkage.
- The product build uses only `bhg_sqlcipher`. The separate product-acceptance build adds `bhgproductacceptance`; it is not the artifact above.
- Missing-dependency guard: invoking the package script with no SQLCipher prefix exited 1 with `The product MSIX requires the pinned SQLCipher 4.20.0 prefix`; the output directory was not created.

This establishes the exact compiled product package and its pinned SQLCipher build inputs. It does **not** establish which opener/cipher ran in a packaged LocalService process because this unsigned package was not installed and no restricted service runtime was available.

## Candidate checks

- `go test -count=1 -timeout 240s ./...` passed all packages.
- `go vet ./...` and `go build -buildvcs=false ./...` passed.
- SQLCipher-tagged package-build tests passed for `./storage/sqlcipher` and `./internal/platform/windowsprotectedstore`.
- `npm test --workspace @bhg/commitments`: 307 tests passed, including 7 focused F14 persistent Passport panel tests.
- `npm run build` passed. Vite reports the existing 600.87 kB initial Commitments JavaScript chunk advisory.
- `npm run check:p0-review` verified the v1.1 packet/index digest and unchanged 50-row manifest. The mapped suite remains unrun; all rows remain `NOT_TESTED`.
- `npm run check:text`: 1,040 UTF-8/LF files passed. `npm run test:text`: 91 tests passed.
- `git diff --check` passed.

## Local synthetic preview

- URL: `http://127.0.0.1:8993/commitments/?view=workbench`
- `npm.cmd run qa:verify -- -BaseUrl http://127.0.0.1:8993` passed for exact build revision `9bdc0038200bfe5207a941ec1c176373f8bdab15`, clean worktree identity, cache controls, denied protected routes, disabled dispatch, and embedded Commitments/Continuity assets.
- The isolated core stores synthetic session data in a fresh temporary directory. The QA launcher cleared PayPal credential environment variables, used no `.env`, and did not call PayPal.
- The host browser service returned unavailable and no browser inventory was exposed. Existing Kiro and Chrome windows were not touched. Therefore rendered interaction/screenshots were not performed.

## Installation and real-data boundary

- The MSIX is unsigned and uninstalled.
- `C:\Windows\System32\WindowsSandbox.exe` is absent. `Get-WindowsOptionalFeature -Online -FeatureName Containers-DisposableClientVM` and `... Microsoft-Hyper-V-All` both fail with `The requested operation requires elevation` under `<owner-host>\<owner>`.
- Hosted Windows qualification is pending the GitHub Actions spending-limit change. No push or hosted workflow run was attempted.
- LocalService package startup, pipe authentication, exact protected API request, synthetic Passport save, full service/UI restart recovery, unauthorized same-user denial, wrong-key/tamper refusal, backup/quarantine, deletion/redaction, and physical Windows Hello/FIDO acceptance remain unverified.
- No actual Gmail OAuth or mailbox access occurred. No PayPal endpoint ran and no Sandbox invoice was created. Real data remains blocked until vault and owner gates qualify; P0 remains draft-only.

## Next experiment

After GitHub Actions billing is restored, push the reviewed private branch and run the existing disposable Windows owner-bundle qualification against the exact package. Preserve its first failing stage, Windows error code and requested access rights. If the package installs and starts under LocalService, prove the service image hash and SQLCipher opener/cipher runtime, then exercise synthetic save/restart/recovery and separate same-user denial before preparing the physical owner walkthrough.
