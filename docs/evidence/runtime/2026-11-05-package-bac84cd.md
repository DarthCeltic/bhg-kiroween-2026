# Private product package and preview: bac84cd

Recorded: 2026-11-05 07:00 Eastern
Repository: `<local-dev-root>\BHG-agent-worktrees-20261104\gmail-adapter-integration`
Branch: `codex/gmail-adapter-integration-20261104`
Source commit: `bac84cdfb0899a862ea26786f11a577d23ac663f`

## Package identity and contents

- Build command: `powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/build-windows-msix.ps1 -Publisher 'CN=BHG Private Local Candidate' -PackageVersion '1.0.0.0' -SqlCipherPrefix '%TEMP%\bhg-sqlcipher-v420-327279e674784a97a738d88195ebd76c\prefix' -SqlCipherUcrt64Root 'C:\msys64\ucrt64' -SqlCipherSourceDirectory '%TEMP%\bhg-sqlcipher-v420-327279e674784a97a738d88195ebd76c\source' -OutputDirectory '%TEMP%\BHG-MSIX-bac84cd-20261105'`.
- MSIX: `%TEMP%\BHG-MSIX-bac84cd-20261105\BHG-1.0.0.0-unsigned.msix`.
- MSIX SHA-256: `99ed5bc60973342f384c9fa8df014e49f8586177eb42588b74c27919cdf573ac`.
- Authenticode: `NotSigned`. Package identity is `DarthCeltic.BHG`, publisher `CN=BHG Private Local Candidate`, version `1.0.0.0`, x64.
- `MakeAppx unpack` succeeded into `%TEMP%\BHG-MSIX-inspect-bac84cd-20261105`.
- Unpacked `bhg.exe` SHA-256: `f285fa3aab75ea15b61120b1b3b6250371446175dc26c6194ce9500a22e38796`.
- Embedded build manifest and `go version -m` identify source commit `bac84cdfb0899a862ea26786f11a577d23ac663f`, `vcs.modified=false`, `GOOS=windows`, and product tag `bhg_sqlcipher`. The build is `private-product`; the test-only `bhgproductacceptance` tag is not present.
- Manifest selects `internal/platform/windowsprotectedstore.OpenProtectedStore`, SQLCipher v4.20.0 pinned to source commit `355d4db92d3404e71faa8088d071a71d767807f4`. `go tool nm` finds the packaged opener and `sqlcipher_version` symbols. PE imports include `libcrypto-3-x64.dll` and no SQLite/SQLCipher DLL, consistent with static SQLCipher linkage. Tagged SQLCipher and protected-store runtime tests passed during packaging.
- This proves the selected opener and cipher are compiled into this exact package. It does **not** prove they ran under the restricted service.

## Fail-fast dependency check

On this source revision, the package script was given `-SqlCipherPrefix 'C:\BHG-MISSING-SQLCIPHER-PREFIX'` with the pinned UCRT64 toolchain and source. It exited 1 with `Pinned SQLCipher product packaging dependency is missing: C:\BHG-MISSING-SQLCIPHER-PREFIX\include\sqlite3.h. Refusing to build an unencrypted fallback package.` The requested output directory did not exist afterward.

## Synthetic preview

- Launch: `npm.cmd run qa:embedded -- -Port 9002`.
- Review URL: `http://127.0.0.1:9002/commitments/?view=workbench&mode=synthetic-preview`.
- Exact-head check: `npm.cmd run qa:verify -- -BaseUrl http://127.0.0.1:9002` passed at 06:57 Eastern. The server reports commit `bac84cdfb0899a862ea26786f11a577d23ac663f`, `modified=false`, Go 1.27.2, and provider dispatch disabled. Embedded Commitments/Continuity assets load; protected and owner/provider routes fail closed.
- QA uses temporary local data, does not load `.env`, and contacted no provider. The check covers HTTP/API and asset delivery only. The IDE browser host was unavailable, so no rendered click-through or screenshot is claimed.

## Installation, owner, and provider acceptance

- No install was attempted: the package is unsigned, and the active desktop was not used as a disposable test host.
- `Test-Path "$env:WINDIR\System32\WindowsSandbox.exe"` returned `False`; `docker info --format '{{.OSType}} {{.OperatingSystem}}'` returned `linux Docker Desktop`.
- `Get-WindowsOptionalFeature -Online -FeatureName Containers-DisposableClientVM` failed with `The requested operation requires elevation.` No authorized disposable Windows VM/private signing-trust environment is available in this session.
- Consequently there is no LocalService opener/cipher runtime evidence, installed owner verification, nonempty protected Passport save/restart recovery, same-user denial, wrong-key/tamper refusal, or backup/deletion/redaction acceptance.
- No physical Hello/FIDO ceremony, Gmail account/mailbox, Google consent, PayPal merchant, Sandbox endpoint, or real provider operation was used. Provider writes, invoice sending, and payment recording remain disabled. The P0 packet remains 50 `NOT_TESTED` rows.
- GitHub CI for this commit: Build and Test `42022955594`; Text Integrity `42022955565`. Every job had `steps: []` and failed before executing a step; the owner bundle job was skipped. Local checks passed but do not replace hosted CI.
