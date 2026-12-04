# Third-party and supplied asset inventory

This inventory records direct inputs. The npm lockfile is the source of exact resolved transitive versions and package integrity hashes after dependency installation.

## Direct npm dependencies

| Package | Version | Source | License |
|---|---:|---|---|
| React | 19.3.1 | https://www.npmjs.com/package/react | MIT |
| React DOM | 19.3.1 | https://www.npmjs.com/package/react-dom | MIT |
| Vite | 8.3.5 | https://www.npmjs.com/package/vite | MIT |
| @vitejs/plugin-react | 6.1.2 | https://www.npmjs.com/package/@vitejs/plugin-react | MIT |
| TypeScript | 7.0.2 | https://www.npmjs.com/package/typescript | Apache-2.0 |
| @types/react | 19.3.0 | https://www.npmjs.com/package/@types/react | MIT |
| @types/react-dom | 19.3.0 | https://www.npmjs.com/package/@types/react-dom | MIT |

The November 9 read-only lockfile check found 70 package entries: 68 non-workspace dependencies declare license metadata, while the two `@bhg` workspace entries have no license field. The five root dependency declarations match the lockfile root map. This checks metadata coverage only; it is not a compatibility or notice review. Review exact third-party license and notice obligations before external release.

## Direct Windows application dependencies

| Package | Version | Source | License | Use |
|---|---:|---|---|---|
| Microsoft.Web.WebView2 | 1.0.4314.35 | https://www.nuget.org/packages/Microsoft.Web.WebView2/1.0.4314.35 | BSD-3-Clause | WebView2 control and Edge runtime interop for the packaged Windows UI host |

The Windows host locks this package in `packaging/windows/BHG.AppHost/packages.lock.json`. C verified the cached `.nupkg` SHA-512 against the lock's `contentHash`; its exact `LICENSE.txt` and `NOTICE.txt` are available. The notice includes BSD-3-Clause text for ANTLR3.Runtime 3.5.2-rc1 and StringTemplate4 4.0.9-rc1. Include both files with the WebView2 control and loader. The current project and package script do not yet stage them.

## Direct Go dependencies

| Module | Version | Source | License | Use |
|---|---:|---|---|---|
| modernc.org/sqlite | v1.61.0 | https://pkg.go.dev/modernc.org/sqlite | BSD-3-Clause | Pure-Go SQLite driver for synthetic execution and owner-verification stores |
| golang.org/x/sys | v0.49.0 | https://pkg.go.dev/golang.org/x/sys | BSD-3-Clause | Windows `LockFileEx` process ownership lock |
| github.com/Microsoft/go-winio | v0.6.4 | https://github.com/Microsoft/go-winio | MIT | Windows named-pipe listener and client for the packaged broker-to-service API channel |
| github.com/go-webauthn/webauthn | v0.18.2 | https://github.com/go-webauthn/webauthn | BSD-3-Clause | Service-side WebAuthn registration and assertion verification for the owner-bound synthetic workflow |
| github.com/modelcontextprotocol/go-sdk | v1.8.0 | https://github.com/modelcontextprotocol/go-sdk | MIT and Apache-2.0 mixed upstream contributions | MCP stdio server for the bounded local assistant tool surface |

The resolved Go module graph and checksums are in `go.mod` and `go.sum`. C's November 9 read-only pass found 29 pinned modules (6 direct, 23 indirect); every exact module version was already in the existing Go module cache with a root license file, and each cached `.ziphash` matched the target `go.sum` h1 checksum. All 29 root license texts still need to be staged into a package notice bundle. Nested notices are also present in `go-webauthn/x`, `segmentio/encoding`, `modernc/libc`, and `modernc/mathutil`; their compiled import closure was not resolved, so retain applicable notices or include them conservatively. This is source availability and integrity evidence, not package inclusion or final legal clearance. The SQLite driver module requires Go 1.26 or newer.

## Optional Windows protected-storage candidate

| Component | Version | Source | License | Use and status |
|---|---:|---|---|---|
| SQLCipher Community Edition | 4.20.0 | [Pinned upstream source](https://github.com/sqlcipher/sqlcipher/releases/tag/v4.20.0) | BSD-style 3-clause | Explicit `windows && cgo && bhg_sqlcipher` qualification candidate only. The version, source commit, and license text are pinned under `storage-spikes/sqlcipher-4.20.0/`; product selection and vault qualification remain open. |
| SQLite | 3.54.1 | Included in the SQLCipher source pin above | SQLite source license; notices retained | Encrypted database engine candidate. No separate SQLite DLL is linked by the candidate workflow. |
| OpenSSL | MSYS2 UCRT64 local build observation: package 3.6.5-1; hosted capture pending | [OpenSSL](https://www.openssl.org/) | Apache-2.0 | Dynamic crypto runtime dependency of the SQLCipher Windows candidate. `scripts/build-windows-msix.ps1` copies `libcrypto-3-x64.dll` into its package staging tree and verifies its hash; final package contents and servicing still require inspection. |

The tagged candidate is excluded from normal builds. C verified the SQLCipher 4.20.0, SQLite, and autosetup license files in the repository; package the SQLCipher and SQLite texts with the tagged candidate. The autosetup license is for build tooling unless its source is redistributed. The MSIX includes a self-contained `net10.0-windows` host; cached .NET `LICENSE.txt` and `ThirdPartyNotices.txt` are available, but the target has no `global.json` and multiple SDK/runtime versions are installed. The package must record the selected SDK/runtime and include the matching .NET notices. The LocalService opener uses current-user DPAPI only to wrap the random database key and reports real-data import disabled. Do not treat this inventory or a successful engine run as approval to persist real personal data.

## Owner-authorized local research integration reference

| Source | Revision and file digest | License | BHG use |
|---|---|---|---|
| Owner-maintained private research connector in `DarthCeltic/<private-research-archive>` | Commit `9ec1eaf25ef2bcc9096b72b00b566934dedd7bcc`; `argus/connect/mcp_server.py` SHA-256 `41b12d3be31de1b039dd34e555938c96ced2ec5afd807d9d890be46643aede4d` | Apache-2.0 | BHG's Go Scroll Research connector adapts its fixed route allowlist, bounded projections, target-detail withholding, untrusted-result labels, and dry-run-only planning boundary. No Python source, separate MCP server, or second product identity is bundled. See `docs/evidence/mcp/2026-11-01-bhg-scroll-research-source-provenance.md`. |

The BHG adaptation is BHG-branded in its UI, APIs, and MCP tool names. The source identity remains recorded here for license and provenance review. The BHG project license remains Apache-2.0; this attribution does not imply that the upstream research repository or its data is part of the BHG repository.

## Optional local model evaluation

| Model | Local tag | Upstream license | Disposition |
|---|---|---|---|
| Qwen/Qwen3.5-9B, Q4_K_M | `qwen3.5:9b-q4_K_M` | [Apache-2.0](https://huggingface.co/Qwen/Qwen3.5-9B) | Selected for local evaluation through Ollama; model weights remain in Ollama's local cache and are not bundled or committed. Accuracy and performance are not yet qualified. |

The selected Ollama tag is listed at [Ollama's Qwen3.5 model library](https://ollama.com/library/qwen3.5:9b). The local runtime and model are optional development dependencies; the BHG app neither installs nor starts them automatically.

## BHG seasonal visual assets

**Owner rights confirmation — 2026-12-04 (current release notice):** the project owner (GitHub: DarthCeltic) confirms that he created and owns the BHG material, that he holds the rights to the five seasonal artworks listed below and to the v7 demo narration, march music and drill shout, and that he authorizes public use and Apache-2.0 licensing of his work. For this public release, this confirmation replaces the earlier hold that kept these images private pending owner confirmation. It is the owner's statement; the image service's plan, input-rights and watermark records are still not retained here. The dated observations below are kept unchanged as historical provenance.

**Current observation — 2026-11-22:** both apps import the five PNGs from `assets/brand/seasons/` through `apps/shared/seasonal-artwork.ts`; `apps/shared/BrandIdentity.tsx` also imports `bhg-classic.png`. The current embedded Commitments and Continuity bundles each contain all five PNGs. A fresh SHA-256 check found that each current source PNG matches the value previously labeled “Former OpenArt SHA-256,” not the prior substitute-art hash. All ten embedded copies match their corresponding source files byte-for-byte. The owner-provided image-only OpenArt export archive (SHA-256 `F70C45C8A3FB7FD220A9394BA2FA0911D58E5AAE1716CE2B015E8F2BF246657F`) contains nine PNGs; all nine archive members match their recovered extracted copies, and five match the current BHG masters. Retained download and archive evidence dates that export to 2026-10-16. BHG software implementation began 2026-10-31, a separate chronology. The exact file-level result is recorded in [the private seasonal-asset evidence](docs/evidence/rights/2026-11-22-current-seasonal-assets.md).

| Current file | Observed current SHA-256 | Matching prior “Former OpenArt” SHA-256 | Prior substitute-art SHA-256 (not current) |
|---|---|---|---|
| `assets/brand/seasons/bhg-classic.png` | `73E4DD77DEFC34A51305DF60EF5DFEE3FDA47F77B8D6000B56D48DE118864C62` | `73E4DD77DEFC34A51305DF60EF5DFEE3FDA47F77B8D6000B56D48DE118864C62` | `0D87A114F8A0280F7FEF97BD2CB4197913F3D2ECB1A619AE21C313C3C152D2BC` |
| `assets/brand/seasons/bhg-halloween-mist.png` | `2B84B65BB5B059401C619980798FAD36C5B1EA35E2E444A62DB14B4AFB350838` | `2B84B65BB5B059401C619980798FAD36C5B1EA35E2E444A62DB14B4AFB350838` | `4423BFC9B5556796A3B17F8A38E7051624E9DC05C5BD77AC680A2940CF77C67D` |
| `assets/brand/seasons/bhg-veterans-bolt.png` | `9CB913A7877AA049C0017B5181C9F45B5E5A256687A72BDCCFBF9CBFE496CCF4` | `9CB913A7877AA049C0017B5181C9F45B5E5A256687A72BDCCFBF9CBFE496CCF4` | `DDA0F22BCA4D31FF3C4070B186A5D113B4193CBC92674AAD18E767594D859724` |
| `assets/brand/seasons/bhg-thanksgiving-autumn.png` | `B7BAFCCB977C8D3BE6FB8FF661FF4704D5C6A4CC012C4EB4CB1FD9BF377A9A6F` | `B7BAFCCB977C8D3BE6FB8FF661FF4704D5C6A4CC012C4EB4CB1FD9BF377A9A6F` | `34A049AB3C55C33CAEE4A621B4ECB00604D9F21C78E583FC7C9CE3003920ADE9` |
| `assets/brand/seasons/bhg-christmas-evergreen.png` | `2BDCA040BD4E5010FC0A53A0403789071F16B9BB80D8AE60489B7172A06B35E5` | `2BDCA040BD4E5010FC0A53A0403789071F16B9BB80D8AE60489B7172A06B35E5` | `BBED6E95E7F53F9F497D160AF5FBA29416DD59A82EBBCE8E07AF7EDFEBE72ECA` |

The archive digest and member hashes establish byte identity and the recorded export chronology; they do not establish the generating account, creator, prompt/input rights, subscription tier, watermark status, or permission to redistribute. OpenArt's [Terms of Service](https://openart.ai/terms/) (last updated July 30, 2026) state in §§4.1 and 4.5 that commercial use depends on a Plus-or-higher subscription and applicable law, and that a free-plan watermark may not be removed without an eligible paid plan or prior written permission. The owner's plan, input-rights evidence, and watermark evidence are not retained here. Do not claim public or commercial rights, publish the candidate, or distribute these assets until the owner confirms the applicable permissions. Keep the image files and Owner's marks private. No new logo, replacement artwork, or music is introduced by this checkpoint.

The System.Drawing generator, substitute-art hashes, inline scenes, and SVG alternatives referenced in earlier dated reviews are historical work and do not describe the current PNG bytes. Their retained source and audit records remain useful for provenance, but they are not evidence of the current files' authorship or a rights grant. Apache-2.0 covers BHG project code only, not these visual assets, third-party packages, or model weights.

Builder C also reviewed the delivery candidate's dependency inventory read-only. `package.json` SHA-256 is `C6DBF9417BF15EA4E448955029DA445624D988F75BCCA6F221F6230CF211BB06`; `package-lock.json` SHA-256 is `F4F0A25633738837B6EAED957FA64029718ECF8A603CFEB6A5FA1EE9EC057F5B` (lock v3, 73 entries, 70 non-workspace dependencies, 68 with license metadata). The two metadata omissions are BHG workspace packages. Root `LICENSE`, `NOTICE`, and this inventory exist, but the lockfile does not contain a complete transitive license-text/notice bundle. The 164 audited generated JavaScript/CSS files contain none of the checked inline license markers. Tracked Windows packaging files do not include a third-party notice reference, and no package for this candidate was available to inspect. Package notice inclusion and full dependency notice coverage therefore remain open; this audit does not clear a public release.

The audited embedded UI runtime closure is React `19.3.1`, React DOM `19.3.1`, and scheduler `0.28.0`; all three are MIT-licensed and their package manifests include a `LICENSE` file. Their package-lock integrity values are React `sha512-QNhWdt7nrgVWWQG58QuGsAR3jv3Hbe4mb4vz7w2csnHavciZJgda1CPNaldF6eVxv90ud3jUXpKlHL69gO38yw==`, React DOM `sha512-Y0bARz53lhEC1NMCASs0/j+faB/zqt3R8hpvg1e8+61ZVJ4UL0UdC4cBbXfZMcIuhrfgeILTLe+ZeBCavQPtKQ==`, and scheduler `sha512-juorfCmIkIw8tT+p5BXSm6PJjQF/ycEYmKyzURCIt/RaZIhL+PulbQ9Yu2z1HdOJDdqDTlxA1+xKBmHXJsczAw==`. The private package notice should attribute these packages to Meta Platforms, Inc. and affiliates and include the full MIT text from the pinned React v19.3.1 `LICENSE`. This is only the frontend runtime closure; broader Go runtime notices, package inclusion, and public-release clearance remain open. Vite, TypeScript, and related packages are build-time dependencies and are not part of this embedded UI runtime closure.

The previously audited unsigned package `BHG-1.0.0.67-unsigned.msix` (SHA-256 `399ECBE04604C8FA4B98AEF49D2C9BCBD8578C2D017B4CDB909C83533415415E`, manifest commit `3491581d795b097eb400e4ee05e0b90829c5667b`) contains all five former OpenArt PNG byte sequences inside `bhg.exe`. Its 287 archive entries include no license, notice, or third-party notice file. The repository `NOTICE` points readers to this inventory; it is not evidence that the old package included a notice. The installed 1.0.0.68 noted in the private judge audit has no package SHA/source-manifest binding to C's candidate and was not inspected as a current art package. The November 1 Chrome seasonal screenshots in `docs/visual-submission-private/` remain private legacy captures of the former artwork. Keep those artifacts private. A future release needs a guarded package rebuild, package notice review, and repeated package and capture hash audits; owner contest and brand approval remain separate gates.

## Historical private SVG source import (November 10, 2026)

The five geometric SVG alternatives originate in private C source commit bb0de07218bc4137dc31e8bc4b06589f4b81bd4b on codex/c-seasonal-svg-source-6f52-20261110. They were ported to the private delivery-source branch based on b91a512f01a96599fc41eb50858689f796f9c41b; in that earlier revision, apps/shared/SeasonalExperience.tsx imported them for both apps. The older 6f52 base did not include these SVGs. The port preserved the five existing PNG sources and did not alter their history. This section records that historical import state; the later C source-only cleanup is recorded below.

| SVG alternative | SHA-256 |
|---|---|
| bhg-classic.svg | BB8F8CE27120EB40B069FDE1FC4F8D505C1451783CA3B1988EF7D3486BB97B16 |
| bhg-halloween-mist.svg | E755C3DE22983FD3B46A67A18FB7AA8F672E622FA3E57518C185F6D48A489B84 |
| bhg-veterans-bolt.svg | BC967515939250AFD0F08C68C1C13F4ACC448CB5872168F0F6E68A7F374F5900 |
| bhg-thanksgiving-autumn.svg | 67A2A708835C6ED4EF0C3E7691C652CECFF4F7B0D177DF70FD4C594BAA2CE1AE |
| bhg-christmas-evergreen.svg | B5716791EA9C8D6A1C557089233AC461219FD4A86BBF93B0F519575D51CF74FB |

A source scan found no embedded raster, font, or external-image resource. This describes implementation provenance only, not an independent originality opinion or rights/brand clearance.

At that earlier source revision, the embedded Commitments and Continuity entry files index-BQrdtzv3.js and index-CPFIGOvZ.js still referenced the b91a PNG outputs. Neither static tree was regenerated for that port. No package or screenshot was produced or reviewed for that source revision.

Public artwork, brand, contest-eligibility, and release decisions remain open.

## Current private embedded UI and source-license status - 2026-11-12

This checkpoint supersedes the earlier bundle statements above for frozen integration reference `bb9194207b4f80276e3665602ac18a0055aa79c5`. The guarded frontend build used product-code SHA `c486c60fbb8b8a80f9c7ecb8ef98522f1f890009`; `npm ci` installed 29 packages with 0 reported vulnerabilities, and both app builds succeeded. The generated Commitments and Continuity bundles were committed at `2103ffbec52bf8d9199a997c58a6e71d83553559`:

| App entry bundle | SHA-256 |
|---|---|
| `internal/experience/ui/static/commitments/assets/index-DS3_0Oxj.js` | `2C1B2FD3AE84BB3B02A9897118B0AA29CDB65EF83FBE5154FEF5115D4BC60456` |
| `internal/experience/ui/static/continuity/assets/index-_tWwiHV2.js` | `A3D836D5011EC48BB1ABDBCB3AB56805CA9D352DA4C73FC8FD351915BF6432F8` |

This records committed bundle integration, not rendered appearance, package contents, or rights clearance. The active five SVG file hashes now match the checked-in Git blobs at `bb919`; the earlier note transcription mismatch is corrected in the dated [hash reconciliation](docs/evidence/rights/2026-11-12-c-original-svg-disposition-12ef33b4.md). Its cause is unknown and does not resolve the historical PNG provenance conflict, art redistribution rights, or Owner's brand/public-rights decision. Keep old art and old screenshots private.

`LICENSE` covers BHG project code under Apache-2.0, and the root `NOTICE` points to this inventory. Neither file by itself clears third-party packages or the BHG mark. `npm ci` success does not create or stage notices: the exact current transitive npm license-text closure, package-bound Go and Windows runtime notices, and the final signed package were not re-audited or inspected here. Existing notes report Go license texts in the local module cache, but they are not staged in a release artifact and nested notices still need a package decision. Do not relocate or clean `GOMODCACHE` as part of this review.

The 2026-11-12 combined-suite run on `bb9194207b4f80276e3665602ac18a0055aa79c5` emitted all 20 stages but had 13 nonzero statuses and `package_authorized=false`; it recorded 0 provider calls/writes. The separate successful `1b67cd13` run is historical and does not validate `bb919`. Later repair candidate `0e543eb3448c5c22ce5ed46b03384467aaaf2e6f` remains untested and needs a guarded frontend rebuild for the Continuity copy fix. No package, installed UI, public source archive, or rendered judge capture is available from this checkpoint. Dependency notices, art/brand permission, eligibility/prior-work treatment, and public-release approval remain open with Owner.
## Competitor-code intake (R-031)

The owner selected case-by-case review. This is not blanket permission to copy competitor code. Before any candidate code is used, record its repository URL and pinned commit, exact file paths and hashes, origin/provenance, file-level license and notice, required attribution and modification terms, compatibility with BHG's Apache-2.0 project license, contest prior-work/eligibility disposition, and the final allow/reject decision. Pattern study may proceed without copying expression. If rights, provenance, or contest treatment are unclear, do not intake that candidate's code. Ordinary dependencies continue through the separate R-027 inventory above.
## Current private e6a8886c asset and notice checkpoint (November 10, 2026)

A read-only audit of integration candidate `e6a8886c675d47fde1aed94420009d013c3b7318` confirms the source SVG import is present, while both embedded app bundles still reference and contain the five project PNG assets. The ten bundle PNG copies match the current PNG sources; the SVG replacement has not reached either runtime bundle. Root project licensing and the dependency inventory are tracked, but package-specific Go/npm/Windows notice texts are not staged, and no package artifact was available for inspection. See [the dated asset and notice audit](docs/evidence/rights/2026-11-10-e6a8886c-asset-notice-audit.md) for exact hashes and the private regeneration/notice runbook. This is not rights, contest, package, or release clearance.
## Candidate 49b6f19e private notice-staging gap

A read-only review confirmed the prior dependency lock hashes, but a complete package-bound notice set cannot be assembled from this checkout: Go/NuGet/.NET/OpenSSL license bytes are not tracked, `node_modules` and a package artifact are absent, and the exact published .NET runtime and compiled dependency closure are not bound here. `GOMODCACHE` was not accessed. See [the 49b6 notice-input gap](docs/evidence/rights/2026-11-10-49b6-notice-staging-gap.md) for exact pins, missing inputs, and owner/build dependencies. No clearance or package inclusion is claimed.

## Prior C source-only inline seasonal art (November 10, 2026)

The November 10 isolated C source cleanup defined five simple geometric SVG data scenes in `apps/shared/seasonal-artwork.ts`, loaded by `apps/shared/SeasonalExperience.tsx`, and removed imports of both the seasonal PNGs and the earlier `svg-replacements/*.svg` files. That historical source state was followed by a November 11 standalone-SVG snapshot; neither describes the current worktree. The prior source assets remain tracked. In-repository authorship of an alternative is not an independent originality, brand, redistribution, or contest-rights decision.

At that earlier b91a source state, the embedded Commitments and Continuity static bundles still contained and referenced five PNGs. At the later `0f08508e` static snapshot, inspection found no PNG names or bytes; the bundles contained the prior inline scene set. No package or fresh screenshot/video was built for the November 11 standalone SVG source at that time. A guarded frontend build later refreshed both embedded trees on November 22; the current PNG masters and ten copies are documented in [the current asset review](docs/evidence/rights/2026-11-22-current-seasonal-assets.md). Existing private visual captures remain historical and private. The current private bundle still requires a new visual review; Owner retains public artwork and release decisions. See [the C inline-art disposition](docs/evidence/rights/2026-11-10-c-inline-seasonal-art-disposition.md) for the earlier snapshot's source hash and evidence boundary.

## Historical C standalone seasonal SVG source (November 11, 2026)

C source commit `0b0c0858643e758945fd52b691ae6b09aea9986a` on branch `codex/c-continuity-0f08508e`, based on `765a125edcc7e89832b373fae3731a929ee00562`, imports five standalone local SVG files through `apps/shared/seasonal-artwork.ts`. They were authored in this source change from simple geometric SVG primitives, with no external artwork, downloaded fonts, bitmap inputs, or image generator. Both apps consume the same shared scene map; their existing `BrandIdentity` mark and system-font tokens are unchanged.

This establishes in-repository source provenance for that dated worktree only. It is not independent originality review, trademark/brand permission, a redistribution license, contest eligibility, or owner release approval. The historical archive/account provenance remains unverified. The current app source imports the five PNGs, whose present hashes and embedded copies are recorded above and in the dated asset review; these SVG alternatives are not imported by current source.

At that November 11 source revision, no static app bundle was regenerated: the checked-in `0f08508e` bundles contained the previous inline scene markup and did not include these five SVG files. This remains a historical result; the November 22 guarded build now contains the current PNGs instead. Existing screenshots remain historical and private. Public art, brand, package notices, contest, and release decisions remain open with Owner. See `docs/evidence/rights/2026-11-11-c-authored-svg-source-disposition.md` for the earlier hashes and evidence boundary.
