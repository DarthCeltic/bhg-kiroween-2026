# C current source, embedded artwork, and judge route audit

Status: private read-only audit with a documentation update. Source revision: `74548ceba3a3dc34546fdebdd8c308bc2bf6f282` on `codex/20261110-c-judge-refresh-44516afc`. This branch descends from delivery candidate `3e72aad336a2b7e4337a2bf7b7b26721287de2c0`; the ledger identifies `7eb55c50` as that candidate's latest product-code commit. The C branch is a source/docs review, not a tested or packaged delivery candidate. No generated files were changed or rebuilt.

## App source artwork

`apps/shared/SeasonalExperience.tsx` imports `SEASONAL_ARTWORK` from `apps/shared/seasonal-artwork.ts`. The module defines five inline SVG data scenes for the year-round, Halloween, Veterans Day, Thanksgiving, and Christmas editions. A source-only scan found no app import of the old PNG filenames or the separate `assets/brand/seasons/svg-replacements/*.svg` files. The PNGs and standalone SVGs remain tracked as historical material; no deletion or history rewrite is proposed.

Git history records the inline scene module and shared-component import swap in commit `353703dd715a47e111d9bf90f17a4e1e8cc33f59`, authored as `DarthCeltic` on November 10, 2026. The exact source chain is `apps/commitments/src/App.tsx` -> `SeasonalExperience app="commitments"` and `apps/continuity/src/App.tsx` -> `SeasonalExperience app="continuity"`; the shared component renders the selected `edition.image` in its `<img>`. Thus both apps use these five replacement scenes in their seasonal source routes. Their normal workbench and synthetic-preview routes are separate. The standalone `svg-replacements/*.svg` files are not the active replacements. This proves only repository history and source wiring; it is not independent authorship or rights clearance.

| Source | SHA-256 |
|---|---|
| `apps/shared/seasonal-artwork.ts` | `48C5B258CD1BBF1B476029C4BA6CC943F12883AFDA60B7EC16ADF753A10F4AC1` |
| `apps/shared/SeasonalExperience.tsx` | `72E37808A988D3F57783EBDB9A315810EB8BDFDFD1322C7C736069A4738A9037` |

The seasonal scenes are source-authored geometry, which establishes repository provenance for this revision only. It is not an independent originality review or an artwork, brand, redistribution, or contest-rights decision. `THIRD_PARTY.md` and `assets/brand/README.md` retain conflicting historical PNG provenance; the OpenArt archive was not inspected in this pass. Keep the legacy assets and old captures private while that is unresolved.

## Embedded legacy artwork inventory

The embedded app trees were not regenerated. Their entry JavaScript still refers to five hashed PNG files in each app, and every embedded file is byte-identical to its tracked source PNG:

| Source PNG | Filename in both embedded trees | Source and each embedded SHA-256 |
|---|---|---|
| `assets/brand/seasons/bhg-classic.png` | `bhg-classic-BJS2OrlN.png` | `0D87A114F8A0280F7FEF97BD2CB4197913F3D2ECB1A619AE21C313C3C152D2BC` |
| `assets/brand/seasons/bhg-halloween-mist.png` | `bhg-halloween-mist-B80W_L7v.png` | `4423BFC9B5556796A3B17F8A38E7051624E9DC05C5BD77AC680A2940CF77C67D` |
| `assets/brand/seasons/bhg-veterans-bolt.png` | `bhg-veterans-bolt-BSosOCaO.png` | `DDA0F22BCA4D31FF3C4070B186A5D113B4193CBC92674AAD18E767594D859724` |
| `assets/brand/seasons/bhg-thanksgiving-autumn.png` | `bhg-thanksgiving-autumn-DVgOfa_S.png` | `34A049AB3C55C33CAEE4A621B4ECB00604D9F21C78E583FC7C9CE3003920ADE9` |
| `assets/brand/seasons/bhg-christmas-evergreen.png` | `bhg-christmas-evergreen-DBSOFyyS.png` | `BBED6E95E7F53F9F497D160AF5FBA29416DD59A82EBBCE8E07AF7EDFEBE72ECA` |

Each name appears once in `internal/experience/ui/static/commitments/assets/` and once in `internal/experience/ui/static/continuity/assets/`, for ten legacy copies total. Current entry/style hashes are:

| Output | SHA-256 |
|---|---|
| Commitments `assets/index-BQrdtzv3.js` | `70D085664A8A711A7EB21CDAF13FF2B13D17569C6533105A5270C3533B5BB7D3` |
| Commitments `assets/index-B6k-fVhm.css` | `27D7B8008008BAFE146FC41296C24FC1F0EE743EF9226454CFFC517D81562510` |
| Continuity `assets/index-CPFIGOvZ.js` | `DF8063A2208B5844770C564A6750238912542BDE021CA4CA2B1065FD14C04211` |
| Continuity `assets/index-B2Yvs84s.css` | `36C3C1BB08162454E0809C065FFFE60B185582705C1A2B4572EDF883285817C7` |

The exact source-versus-bundle mismatch remains: app source uses the inline SVG scenes, while embedded bundles load the five PNGs. A guarded build must regenerate both trees; then verify the new asset names and hashes, inspect the package, and capture new screenshots against the exact served SHA. The pre-existing screenshots remain legacy evidence. No package, screenshot, or video was rebuilt or recaptured here.

## Shared BHG identity and offline fonts

Both app workbenches and synthetic previews use `apps/shared/BrandIdentity.tsx`; both entrypoints call `installBHGTabIcon()`. Primary source-review and Continuity actions use the shared inline-SVG `BHGActionIcon`. The Passport acceptance header now uses `BrandIdentity` too. Commit `74548ceb` also replaced two Commitments-only font overrides with `var(--bhg-font-sans)`. Source scans found no other direct app font stack or remote-font import; the only `system-ui`, `Arial`, and `sans-serif` references are in the shared fallback token: `Segoe UI Variable`, `Segoe UI`, `system-ui`, `Arial`, `sans-serif`. No `@font-face`, Google font URL, or remote font resource was found in these app sources.

This is source inspection only. The current embedded CSS/JS hashes above predate the latest C header/font source fix, so packaged rendering is not established.

## What a judge can open and the first stop

Read-only GET probes on November 10 returned HTTP 200 for the following existing loopback routes and for `/healthz`:

- Commitments synthetic Documents & Watch: `http://127.0.0.1:18983/commitments/?view=workbench&mode=synthetic-preview&demo=documents-watch`
- Continuity browser-profile synthetic note: `http://127.0.0.1:18983/continuity/?view=workbench&mode=synthetic-preview`
- Continuity normal workbench: `http://127.0.0.1:18983/continuity/?view=workbench`

The host identifies itself as legacy build `6f52ccccdac2a353a466151f6dec990bd37599a6`, with `evidence_storage=session-memory-only` and `provider_dispatch=disabled`. The two synthetic preview links are available only on that host and are not the current candidate. These were HTTP route probes; no visible click-through or visual review was performed. The current Completion Ledger records no active current-candidate QA listener. Commitments preview state is page-memory-only; Continuity's separate sample route is browser-profile storage, not protected-service recovery.

The normal Continuity route's known first protected-list stop is HTTP 409 until same-user process isolation and OS-backed user verification qualify. That boundary was observed by root on the legacy 6f52 runtime and is recorded in the current private judge card. Do not infer a service restart or readback result from a route response. First dependency for F14 is a single reviewed UI/core candidate with the fixed synthetic-only storage contract and an owner-qualified auth path; then record the first protected GET and continue only when it returns the owner-authorized fixed sample. Service restart and fresh-login recovery remain unrun.

For F27, the next C-owned action is to keep the two-app runbook pinned to root's exact candidate and retain per-run source/package/runtime hashes. A fresh-machine rehearsal still needs an approved package, a separate machine/tester, and owner-approved signer/install/auth steps. None is evidenced here. Genuine Kiro use remains **NOT CAPTURED**; second-machine rehearsal remains **NOT RUN**; notices, eligibility, public artwork rights, and public release remain open.
