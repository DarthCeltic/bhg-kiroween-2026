# Private shared-brand and package-rights checklist

Status: source-only review on isolated branch `codex/c-shared-brand-9de2159f`, based on integration commit `9de2159ff2baa4fd56ecec55ccbf7cc6c66f9faa`. No build, test, package, screenshot, publication, or external action was performed. The checklist is private and does not grant rights or release approval.

## Shared workbench headers

Commitments `apps/commitments/src/Workbench.tsx` and Continuity `apps/continuity/src/ContinuityWorkbench.tsx` both render the same `apps/shared/BrandIdentity.tsx` component with app-specific labels. The shared component draws its mark from inline SVG path geometry; it fetches no image or font. This change adds semantic shared mark-color and brand-font tokens in `apps/shared/brand-identity.css`, retaining the existing colors and system-font fallbacks. Commitments and Continuity continue to use the same mark, primary font, and monospace label font. App-specific label accents remain in their own stylesheets.

The source stylesheet after this change has SHA-256 `dc4819324dcff1937477e0be8ff667c65a52438c4e0e4e3ea1230a18a2ae9f90`. `BrandIdentity.tsx` is unchanged at `be7e51eee14c2913e594c0b04a7b19fbd74ff6647b51815b18a88c5ebc0baa6f`. The current embedded entry files still contain the previous literal CSS palette, whose values match these tokens; they were not rebuilt for this source-only edit. This is source inspection, not a rendered visual review.

## Artwork and embedded UI

The active seasonal source uses inline geometric SVG strings from `apps/shared/seasonal-artwork.ts` (SHA-256 `48c5b258cd1bbf1b476029c4ba6cc943f12883afda60b7ec16adf753a10f4ac1`). A source scan found no app/shared imports or references to the legacy PNG names or the earlier SVG replacement directory. The current tracked embedded trees contain 88 JavaScript, 76 CSS, and 2 HTML files; they contain no PNG files. The current entry bundles contain the shared BHG mark and SVG data URI, and no legacy PNG filename or PNG data URI:

| App | Embedded entry | SHA-256 |
|---|---|---|
| Commitments | `internal/experience/ui/static/commitments/assets/index-YVdj8SSw.js` | `8cc50ca87e6de3f7a50e03b8a81fbd4a0dca5dd6a1e58e84283736c7a92d6b70` |
| Commitments | `internal/experience/ui/static/commitments/assets/index-wuEAIjr-.css` | `62bbb703e91a54704c0c6a01034a992c5d31ab8e5e05495ed873020c0bcb2c8f` |
| Continuity | `internal/experience/ui/static/continuity/assets/index-CY06Pn4I.js` | `042eeea3b4c8355db1e13744661466e8a43f18da2ce31a5f71fc615817099a68` |
| Continuity | `internal/experience/ui/static/continuity/assets/index-FTW840U7.css` | `b3e5fdec1b843b56dc7e12fb241f375302e0b269e3b3e49923020638dc56dc81` |

The lack of PNG copies in these tracked trees supersedes older dated notes that describe stale PNG-only embedded bundles, for this exact `9de2159f` base only. It does not establish rights in source history, other bundles, screenshots, video, or a package.

The following source assets remain unresolved and are retained as historical inputs:

| Path | SHA-256 | Current disposition |
|---|---|---|
| `assets/brand/seasons/bhg-classic.png` | `0d87a114f8a0280f7fef97bd2cb4197913f3d2ecb1a619ae21c313c3c152d2bc` | Not used by app source or current embedded UI; still used as the `StoreLogo.png` input by `scripts/build-windows-msix.ps1`. Do not claim package clearance. |
| `assets/brand/seasons/bhg-halloween-mist.png` | `4423bfc9b5556796a3b17f8a38e7051624e9dc05c5bd77ac680a2940cf77c67d` | Historical source; provenance and redistribution remain unresolved. |
| `assets/brand/seasons/bhg-veterans-bolt.png` | `dda0f22bca4d31ff3c4070b186a5d113b4193cbc92674aad18e767594d859724` | Historical source; provenance and redistribution remain unresolved. |
| `assets/brand/seasons/bhg-thanksgiving-autumn.png` | `34a049ab3c55c33caee4a621b4ecb00604d9f21c78e583fc7c9ce3003920ade9` | Historical source; provenance and redistribution remain unresolved. |
| `assets/brand/seasons/bhg-christmas-evergreen.png` | `bbed6e95e7f53f9f497d160af5fba29416dd59a82ebbce8e07af7edfebe72eca` | Historical source; provenance and redistribution remain unresolved. |

The generator `assets/brand/seasons/generate-bhg-seasonal-art.ps1` is SHA-256 `61fa6827ca9384a7deb9835867b1c75af597e5edb180e35d7cf8fc34d60c7309`. `THIRD_PARTY.md` describes generator provenance, while the historical brand README records an earlier OpenArt archive intake and says that archive was absent when checked on an older base. These records do not resolve whether the historical intake was used; hash differences are not rights evidence.

The inactive SVG alternatives under `assets/brand/seasons/svg-replacements/` are also preserved and uncleared:

| Path | SHA-256 |
|---|---|
| `bhg-classic.svg` | `bb8f8ce27120eb40b069fde1fc4f8d505c1451783ca3b1988ef7d3486bb97b16` |
| `bhg-halloween-mist.svg` | `e755c3de22983fd3b46a67a18fb7aa8f672e622fa3e57518c185f6d48a489b84` |
| `bhg-veterans-bolt.svg` | `bc967515939250afd0f08c68c1c13f4acc448cb5872168f0f6e68a7f374f5900` |
| `bhg-thanksgiving-autumn.svg` | `67a2a708835c6ed4ef0c3e7691c652cecff4f7b0d177df70fd4c594baa2ce1ae` |
| `bhg-christmas-evergreen.svg` | `b5716791ea9c8d6a1c557089233ac461219fd4a86bbf93b0f519575d51cf74fb` |

No current candidate MSIX was inspected. A previously inspected unsigned `BHG-1.0.0.67-unsigned.msix` (SHA-256 `399ecbe04604c8fa4b98ae49d2c9bcbd8578c2d017b4cdb909c83533415415e`) is historical evidence only: its archive had no license/notice file and it contained legacy PNG bytes. Do not use it as evidence about a package from this base.

## Package notice inputs still open

Root `LICENSE`, `NOTICE`, and `THIRD_PARTY.md` are tracked, but there is no verified package-bound third-party notice set. These pinned manifest hashes were checked on this base:

| Input | SHA-256 |
|---|---|
| `package.json` | `67f44f0e5208fcc851905c696e2fa1e13b78f1bd1d29a90dcc564d68b48f4c63` |
| `package-lock.json` | `f4f0a25633738837b6eaed957fa64029718ecf8a603cfeb6a5fa1ee9ec057f5b` |
| `go.mod` | `76c0d19bf9ea6ef18cabacfdacf0825e721a9b69955e59be58513a1c6633bfde` |
| `go.sum` | `50e901b45c57f8686a58d9d946cd3b6615a7299116cca98d841378b5279960e5` |
| `packaging/windows/BHG.AppHost/packages.lock.json` | `2b77a5882fa898221268d90d3d85aaf84fb89719b2a83334c0cd5ed12919a0ba` |

| Component | Still uncleared or unstaged |
|---|---|
| Go modules | The pinned graph has 29 modules (6 direct, 23 indirect). Their license text bytes are not tracked/staged in the package. Nested notices for `go-webauthn/x`, `segmentio/encoding`, `modernc/libc`, and `modernc/mathutil` have unresolved compiled-import applicability. The direct-module table omits `github.com/fxamacker/cbor/v2 v2.9.4`. |
| npm | The lock has 70 non-workspace entries; 68 include license metadata, which is not license text. The embedded React 19.3.1, React DOM 19.3.1, and scheduler 0.28.0 MIT license texts are not staged. Build-time dependency notices and the final compiled closure also need review. |
| WebView2 | `Microsoft.Web.WebView2 1.0.4314.35` is pinned. `LICENSE.txt` and `NOTICE.txt` were found in a prior local-cache audit, but neither is staged in the repository/package script. |
| .NET | The app host targets `net10.0-windows10.0.19041.0`; no `global.json` binds the SDK/runtime. Matching `LICENSE.txt` and `ThirdPartyNotices.txt` are not bound to a selected package runtime. |
| OpenSSL | `scripts/build-windows-msix.ps1` stages `libcrypto-3-x64.dll`. The applicable license text is not package-bound in this checkout. |
| Optional SQLCipher candidate | The repository retains SQLCipher, SQLite, and autosetup license files. Qualification/package selection remains open; include applicable texts if this candidate enters a package. |
| Final package | No artifact or package manifest from `9de2159f` was reviewed; notice inclusion and the complete runtime closure are unverified. |

The package lock counts, license availability notes, and missing-input details above derive from the existing private notice audit and `THIRD_PARTY.md`; this turn did not access `GOMODCACHE`, resolve new license files, or stage notices. Owner retains brand/art, contest-eligibility, and public-release decisions. Package notice closure requires a guarded package candidate bound to selected runtimes and a file-by-file notice review.
