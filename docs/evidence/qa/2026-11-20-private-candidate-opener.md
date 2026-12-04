# Private BHG candidate opener

**Date:** 2026-11-20<br>
**Source revision:** `a64e453f9fefbd5972db24139e0c72918b168e5a` with an uncommitted working tree<br>
**Scope:** loopback-only, unpackaged development preview with temporary synthetic data

## Open the currently running candidate

- [Commitments home](http://127.0.0.1:8898/commitments/?view=workbench)
- [Life Pulse](http://127.0.0.1:8898/commitments/?view=workbench&panel=pulse)
- [Continuity home](http://127.0.0.1:8898/continuity/?view=workbench) — use the first-screen **Storage & recovery** navigation link to jump to the storage workspace.

## Reopen it after the current local server exits

From the repository root in PowerShell, run:

```powershell
.\scripts\run-local-qa.ps1 -Port 8898
```

This integrated entry point rebuilds both embedded frontends, uses isolated temporary development data, clears PayPal environment credentials, does not load `.env`, binds only to loopback, and leaves provider dispatch disabled. After the workbench starts, verify its identity and all embedded assets with:

```powershell
.\scripts\verify-local-qa.ps1 -BaseUrl 'http://127.0.0.1:8898'
```

The verified current health response reports the source revision above, `build_modified=true`, Go `go1.27.2`, and `provider_dispatch=disabled`. The latest Commitments entry JS is `index-BtmxzDxF.js` (SHA-256 `E3E1B7CBEA77B65A267227EA625A69D1921E48B9D127CFA57B777C651E45691B`); the Continuity entry JS is `index-CFtGH18C.js` (SHA-256 `6E61E1965F0735BF3B0CB1D4CADA52841880EC3423B7EFCF17EF722F711A5835`). The verifier passed exact length/SHA-256 checks for 170 Commitments assets and 7 Continuity assets, with protected APIs failing closed.

Do not use this unpackaged local preview with real personal or account data. The private API owner and same-user isolation boundary remains unqualified, provider requests are blocked, and the news Search action is owner-started and was not exercised during this review.
