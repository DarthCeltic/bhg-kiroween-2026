# V9 build identity in the locked preview

## Result

On November 23, 2026, the ordinary Commitments home page from the fresh V9 test-package extraction displayed `Build · 227f39d574f4 (clean)` in its locked-preview section. The browser screenshot is [2026-11-23-v9-build-identity-commitments.png](2026-11-23-v9-build-identity-commitments.png), SHA-256 `d458b1c100d0520f10d7301799ac6516e8f3bb5c63f18b2dcbab2c4bbfbe1c26`.

The screenshot was captured after scrolling the ordinary Commitments page to the lower locked-preview area. The page remained synthetic-only; no owner sign-in or external connection was attempted. A fresh Continuity home from the same runtime opened its blank owner plan and displayed protected access as blocked.

## Matched runtime

- Source commit: `227f39d574f4a4cc609cfc10ff7422d48c8b53a1` (clean worktree at build time)
- Windows amd64 executable SHA-256: `ec84b0a8562dfa5f015bec40991099fbdbad330aef5f8d6e48939e422da4b924`
- Runtime health: `build_revision=227f39d574f4a4cc609cfc10ff7422d48c8b53a1`, `build_modified=false`, `provider_dispatch=disabled`, `evidence_storage=session-memory-only`
- All 181 embedded frontend files in the V9 manifest matched their HTTP-served bytes.

V9 closes the P0 screenshot task for the local preview's source/build label. It does not qualify the installed application, same-user isolation, protected owner storage, or Windows Hello.
