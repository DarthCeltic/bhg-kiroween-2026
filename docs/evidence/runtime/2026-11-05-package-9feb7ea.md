# Windows package qualification evidence: `9feb7ea`

Recorded: 2026-11-05 00:53 EST
Source: `<local-dev-root>\BHG-agent-worktrees-20261104\gmail-adapter-integration`
Branch: `codex/gmail-adapter-integration-20261104`
Commit: `9feb7ea45b59e69f50fbd994090ec69fa0628bb6`

## Private product package

- Build: `scripts/build-windows-msix.ps1` without `-ProductAcceptance`, using Windows SDK `10.0.26100.0`, Go `1.27.2 windows/amd64`, MSYS2 UCRT64 GCC `16.2.0`, and the checked-out SQLCipher `v4.20.0` source at `355d4db92d3404e71faa8088d071a71d767807f4`.
- Artifact: `%TEMP%\BHG-MSIX-9feb7ea-20261105\BHG-1.0.0.0-unsigned.msix`
- Package SHA-256: `99953c1ec37983027df72b4661cdb868fd35e49c5485b6afa7f7c1689ea5c236`
- Independently unpacked to `%TEMP%\BHG-MSIX-inspect-9feb7ea-20261105` with `MakeAppx.exe`.
- Packaged broker: `bhg.exe`; SHA-256 `7abe5575a2d587816983f066bd1a8799a258d856f8a4b058e3d588d2ff222c92`.
- Embedded manifest: `build_kind=private-product`; Go tags are only `bhg_sqlcipher`; selected opener is `internal/platform/windowsprotectedstore.OpenProtectedStore`; SQLCipher release is `v4.20.0`.
- `go version -m` on the unpacked executable reports revision `9feb7ea45b59e69f50fbd994090ec69fa0628bb6`, `vcs.modified=false`, `CGO_ENABLED=1`, `GOOS=windows`, `GOARCH=amd64`, and tag `bhg_sqlcipher`.
- `go tool nm` finds `OpenProtectedStore`, `sqlcipher_version`, and `sqlite3_open` in the unpacked broker. PE imports include `libcrypto-3-x64.dll` and no SQLite/SQLCipher DLL, consistent with static SQLite linkage. This confirms the package's compiled opener and link inputs; it is not proof of a restricted-service runtime.
- The package builder passed tagged tests for `./storage/sqlcipher` and `./internal/platform/windowsprotectedstore`. Those tests ran as the current build user, not inside an installed LocalService process.

## Separate test-only package

- The same source commit was built with `-ProductAcceptance` to `%TEMP%\BHG-MSIX-acceptance-9feb7ea-20261105\BHG-1.0.0.0-unsigned.msix`.
- Package SHA-256: `a38dc90b33574f497ddf297630c91508e867d06348326a93d86b13abb44f5f17`; broker SHA-256: `d665554c0459bdbd696feddfddd316a77dcb57d4ec721a1c82f1b1da5a7dc8ab`.
- Its build manifest says `product-acceptance-only` and tags `bhg_sqlcipher,bhgproductacceptance`. It contains acceptance-only launch/report hooks and must not be distributed. Product and test builds are separate artifacts.

## Required dependency failure

Calling the product builder with no SQLCipher inputs returned:

`The product MSIX requires the pinned SQLCipher 4.20.0 prefix. Pass -SqlCipherPrefix or set BHG_SQLCIPHER_PREFIX.`

The requested output directory did not exist afterward. The builder did not create an unencrypted fallback package.

## Runtime and installation boundary

- Both artifacts are unsigned. Neither was installed.
- This host has no `WindowsSandbox.exe`; the Disposable Client VM and Hyper-V feature checks require elevation. The hosted disposable Windows job remains blocked by the GitHub Actions spending restriction.
- Therefore the actual packaged executable has **not** been observed running under restricted `NT AUTHORITY\LocalService`. No service process hash/cipher report, same-user denial, protected nonempty save/restart/recovery, wrong-key/tamper, backup, deletion, or physical Windows Hello/FIDO acceptance is claimed.
- These packages predate integrated commits `3e6d556` and `68a7dcd`. Rebuild from the later integrated commit before treating it as the current candidate.
