# Private asset and package-notice checkpoint: e6a8886c

## Scope

Read-only review of integration candidate `e6a8886c675d47fde1aed94420009d013c3b7318` on 2026-11-10. The source SVG port `c7fa82ad1a152f833bff42824e92a7ddcf2aac5d` is an ancestor of this candidate. This review inspected tracked source, embedded static files, dependency inventories, and packaging inputs. It ran no build, test, package, install, or release action.

## Artwork status

`apps/shared/SeasonalExperience.tsx` imports the five project-authored geometric SVG source files for the shared seasonal component. The original PNG source files and their generation history remain in the repository. Source SVG SHA-256 values:

| SVG source | SHA-256 |
|---|---|
| `bhg-classic.svg` | `BB8F8CE27120EB40B069FDE1FC4F8D505C1451783CA3B1988EF7D3486BB97B16` |
| `bhg-halloween-mist.svg` | `E755C3DE22983FD3B46A67A18FB7AA8F672E622FA3E57518C185F6D48A489B84` |
| `bhg-veterans-bolt.svg` | `BC967515939250AFD0F08C68C1C13F4ACC448CB5872168F0F6E68A7F374F5900` |
| `bhg-thanksgiving-autumn.svg` | `67A2A708835C6ED4EF0C3E7691C652CECFF4F7B0D177DF70FD4C594BAA2CE1AE` |
| `bhg-christmas-evergreen.svg` | `B5716791EA9C8D6A1C557089233AC461219FD4A86BBF93B0F519575D51CF74FB` |

A source scan found no script, `foreignObject`, raster `<image>`, font declaration, or external image reference in these SVGs. This is source/provenance evidence, not independent originality, brand, contest, or redistribution clearance.

The embedded static outputs are stale relative to those imports. Each of the five PNG source files is present in both app asset directories and byte-matches its source. Both entry bundles still reference those hashed PNG filenames:

| PNG source | Source SHA-256 | Commitments static asset | Continuity static asset |
|---|---|---|---|
| `bhg-classic.png` | `0D87A114F8A0280F7FEF97BD2CB4197913F3D2ECB1A619AE21C313C3C152D2BC` | `bhg-classic-BJS2OrlN.png` | `bhg-classic-BJS2OrlN.png` |
| `bhg-halloween-mist.png` | `4423BFC9B5556796A3B17F8A38E7051624E9DC05C5BD77AC680A2940CF77C67D` | `bhg-halloween-mist-B80W_L7v.png` | `bhg-halloween-mist-B80W_L7v.png` |
| `bhg-veterans-bolt.png` | `DDA0F22BCA4D31FF3C4070B186A5D113B4193CBC92674AAD18E767594D859724` | `bhg-veterans-bolt-BSosOCaO.png` | `bhg-veterans-bolt-BSosOCaO.png` |
| `bhg-thanksgiving-autumn.png` | `34A049AB3C55C33CAEE4A621B4ECB00604D9F21C78E583FC7C9CE3003920ADE9` | `bhg-thanksgiving-autumn-DVgOfa_S.png` | `bhg-thanksgiving-autumn-DVgOfa_S.png` |
| `bhg-christmas-evergreen.png` | `BBED6E95E7F53F9F497D160AF5FBA29416DD59A82EBBCE8E07AF7EDFEBE72ECA` | `bhg-christmas-evergreen-DBSOFyyS.png` | `bhg-christmas-evergreen-DBSOFyyS.png` |

The two bundle files are `internal/experience/ui/static/commitments/assets/index-BQrdtzv3.js` (SHA-256 `70D085664A8A711A7EB21CDAF13FF2B13D17569C6533105A5270C3533B5BB7D3`) and `internal/experience/ui/static/continuity/assets/index-CPFIGOvZ.js` (SHA-256 `DF8063A2208B5844770C564A6750238912542BDE021CA4CA2B1065FD14C04211`). Each contains references to all five hashed PNG filenames and no reference to the SVG replacement directory. These bundle PNG hashes match the current project-generated PNG sources, not the older recorded OpenArt PNG hashes; the SVG source import has not yet been regenerated into either app. Preserve the PNGs and bundle history. Do not describe this candidate as using the SVGs at runtime.

## License and notice coverage

The repository has root `LICENSE`, `NOTICE`, and `THIRD_PARTY.md`. `NOTICE` identifies Apache-2.0 for project code and points to the inventory; it is not a third-party notice bundle. No license/notice files are tracked under either embedded static tree.

| Input set | Evidence in this candidate | Package status |
|---|---|---|
| Go modules | `go.mod` SHA-256 `76C0D19BF9EA6EF18CABACFDACF0825E721A9B69955E59BE58513A1C6633BFDE`; `go.sum` SHA-256 `50E901B45C57F8686A58D9D946CD3B6615A7299116CCA98D841378B5279960E5`. `THIRD_PARTY.md` records the prior pinned 29-module cache/license-text check and nested notices. | License texts are described as present in the verified module cache, but the 29 root texts and applicable nested notices are not staged into a package bundle. Import-closure review is still open. |
| npm | `package.json` SHA-256 `C6DBF9417BF15EA4E448955029DA445624D988F75BCCA6F221F6230CF211BB06`; lock v3 SHA-256 `F4F0A25633738837B6EAED957FA64029718ECF8A603CFEB6A5FA1EE9EC057F5B`. The inventory records 73 lock entries, 70 non-workspace dependencies, and license metadata for 68 of those 70. | Metadata is not license text. The inventory identifies React 19.3.1, React DOM 19.3.1, and scheduler 0.28.0 as the embedded MIT runtime and says their pinned package contents include license files. Full texts are not staged. Vite/TypeScript are build-time dependencies, not the embedded UI runtime closure. |
| WebView2 | `packaging/windows/BHG.AppHost/packages.lock.json` SHA-256 `2B77A5882FA898221268D90D3D85AAF84FB89719B2A83334C0CD5ED12919A0BA`. `THIRD_PARTY.md` records the cached package integrity check and available `LICENSE.txt`/`NOTICE.txt`, including ANTLR3.Runtime and StringTemplate notices. | Neither file is staged by the current Windows packaging script. |
| Windows runtime | The inventory records the selected .NET runtime notice requirement and OpenSSL `libcrypto` runtime copy. | No selected SDK/runtime notice set is bound to this candidate. The packaging script's explicit copy lines cover `libcrypto-3-x64.dll` and the build manifest, not license/notice files. |
| Package artifact | No candidate MSIX or package notice directory is tracked at this revision. | Package contents have not been inspected. |

These findings identify source texts that can be assembled into a private package notice set after verifying the exact resolved inputs. They do not establish that the current candidate or any package includes the notices, satisfy every transitive obligation, or clear third-party/public distribution.

## Private regeneration and notice runbook

1. Keep this source and package private. Before any frontend/package job, use the named shared build guard and verify its estimate preserves the 50 GiB C: reserve. If the guard will queue, stop before writing build output.
2. On an authorized build from the reviewed source SHA, regenerate both embedded apps. Record the resulting commit and file hashes; confirm the SVG imports resolve to emitted SVG assets in both bundles and that no stale seasonal PNG asset is included or referenced.
3. Build the notice staging directory from exact locked inputs: all applicable Go module root and nested texts, full licenses for the embedded npm runtime packages, WebView2 license/notice files, the selected .NET runtime notices, and the OpenSSL license/required notices for the included DLL. Include root BHG `LICENSE`, `NOTICE`, and `THIRD_PARTY.md` as the project inventory.
4. Record each notice file's origin version and SHA-256. Inspect the final package archive to verify those files are included and the seasonal file list matches the regenerated bundles. Preserve the package hash and manifest.
5. Keep artwork originality/brand, dependency obligations, contest eligibility, and public release as separate owner review decisions. No clearance is inferred by hash matching or notice staging.

## Remaining gates

No frontend regeneration, package, visual review, fresh-machine rehearsal, or public release was performed for this checkpoint. The current embedded output remains on the PNG generation; notice staging and package inspection remain open; public rights and release approval remain with the owner.
