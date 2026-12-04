# Unsigned Windows package build evidence

Date: 2026-11-02

## Result

The current Windows packaging script builds an unsigned MSIX from a detached clean Git worktree. It runs `npm ci`, builds the Commitments and Continuity frontends, restores the Windows host in locked mode, publishes a self-contained `win-x64` host without debug symbols, builds the Go broker with VCS metadata, and asks the pinned Windows SDK 10.0.26100.0 `MakeAppx.exe` to pack and unpack the package. The script checks required files, rejects `.pdb` files, and writes an SHA-256 sidecar. Its temporary worktree and build staging are removed after the run.

## Current artifact

- Source commit: `b28d01a` (`build(windows): pin package tooling`).
- Package identity: `DarthCeltic.BHG`, version `1.0.0.0`, publisher `CN=BHG Build Verification`.
- Size: 75,274,645 bytes.
- SHA-256: `e4727996cb62bbec18bef4dc9efa6d4938f6b42c9a2894574a9858a6170a56f2`.
- Local scratch artifact: `%LOCALAPPDATA%\Temp\BHG-MSIX-pinned-b22a4d78d9ff4946a676242320efb1a9\BHG-1.0.0.0-unsigned.msix`.
- Independent `MakeAppx unpack` readback verified both manifest apps: `BHG` (`bhg.exe`, Start-menu entry) and `Host` (`BHG.AppHost.exe`, hidden); zero `.pdb` files were present.
- Two clean package runs from source commit `4ed3318`, with the same SDK, publisher and version, had byte-identical content for all 285 ZIP entries. Their outer package hashes differed (`5ff701dbde2185c45f24be9cc441402a3e57a3d6a488c5e98c942a1cca99ce47` and `9dc6e0a0d04618c4457399073368823cef2dde78737676aaea658f8eb6d4255a`); MakeAppx records current timestamps in package entries. Therefore, payload reproducibility is evidenced, but byte-for-byte MSIX reproducibility is not.
- The first package attempt included `BHG.AppHost.pdb`; `e89c007` added publish flags and a package readback rejection. The current artifact and the two repeated runs contain no PDB files.

## Limits

The artifact uses a synthetic publisher, is unsigned, and was not installed. This proves package assembly and contents only. It does not prove clean-machine installation, real owner activation, same-user process isolation, protected state/key ownership, Windows WebAuthn, trusted exact-action display, P0 acceptance, or any provider workflow. The package should not be treated as an owner-ready install. The Commitments bundle also retains Vite's advisory that its main JavaScript chunk is over 500 kB.
