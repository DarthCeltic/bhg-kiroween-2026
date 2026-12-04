# C artwork reference and rights disposition

Status: private, read-only source and artifact review on delivery source `52302d1f3f7baa50016f1f24a002562e7bd53063`. No application artwork, generated bundle, historical image, package, or judge screenshot was modified; no tests, builds, package operations, or fresh-machine/Kiro actions were performed.

## Active application source

Both `apps/commitments/src/App.tsx` and `apps/continuity/src/App.tsx` route their seasonal screens to the shared `apps/shared/SeasonalExperience.tsx`. That component selects five SVG data scenes from `apps/shared/seasonal-artwork.ts`; the code-authored scene set entered the current repository history in commit `144a12774b764ff9ff34fd3d0f6fe9fdab224052`. The module SHA-256 is `48C5B258CD1BBF1B476029C4BA6CC943F12883AFDA60B7EC16ADF753A10F4AC1`; `SeasonalExperience.tsx` is `72E37808A988D3F57783EBDB9A315810EB8BDFDFD1322C7C736069A4738A9037`.

The inline scenes are simple geometry: concentric rings and bars; a lit doorway; layered bands and small lights; amber tiles; and a winter window. They contain no linked raster, remote image, or web-font resource. A source scan found no imports of the five legacy PNG filenames or the older `assets/brand/seasons/svg-replacements/*.svg` files. The PNG replacement is already present in both application source trees, so this review added no redundant second art set.

The shared BHG mark, action glyphs, and local system-font stack remain the source system used by both apps. `apps/shared/BrandIdentity.tsx` SHA-256 is `BE7E51EEE14C2913E594C0B04A7B19FBD74FF6647B51815B18A88C5EBC0BAA6F`; `apps/shared/brand-identity.css` is `80AA7714872757014B70DB618765CF7E9B96B62E727C798E090F3814356F68FF`. The active seasonal component renders the data URI through its own `<img>` element. A generic `BrandEmblem.tsx` also has an image prop but has no app-source import in this candidate; an earlier evidence note saying that component receives the seasonal image is stale for this source and is superseded by this finding. No third-party font or image URL was found in the inspected app source. Keeping these source components does not establish public trademark or brand approval.

## Historical and uncleared artwork

`THIRD_PARTY.md` records that the current five source PNGs were drawn by the checked-in `generate-bhg-seasonal-art.ps1` script (SHA-256 `61FA6827CA9384A7DEB9835867B1C75AF597E5EDB180E35D7CF8FC34D60C7309`) and that their bytes differ from the recorded earlier ImageGen and OpenArt hashes. The source history also contains an earlier intake referring to an OpenArt archive; the archive was absent from a prior C worktree inspection, which does not resolve what was used historically. Treat these PNGs as locally generated with traceable code provenance but unresolved origin/redistribution/brand/contest status. Byte differences alone do not establish rights. The five earlier SVG alternatives were authored in a private C branch, have no external image/font links, and are no longer referenced by either app; they remain historical, unreviewed artwork rather than cleared assets:

| Inactive SVG alternative | SHA-256 |
|---|---|
| `bhg-classic.svg` | `BB8F8CE27120EB40B069FDE1FC4F8D505C1451783CA3B1988EF7D3486BB97B16` |
| `bhg-halloween-mist.svg` | `E755C3DE22983FD3B46A67A18FB7AA8F672E622FA3E57518C185F6D48A489B84` |
| `bhg-veterans-bolt.svg` | `BC967515939250AFD0F08C68C1C13F4ACC448CB5872168F0F6E68A7F374F5900` |
| `bhg-thanksgiving-autumn.svg` | `67A2A708835C6ED4EF0C3E7691C652CECFF4F7B0D177DF70FD4C594BAA2CE1AE` |
| `bhg-christmas-evergreen.svg` | `B5716791EA9C8D6A1C557089233AC461219FD4A86BBF93B0F519575D51CF74FB` |

Each old PNG below is present once in `assets/brand/seasons/` and once in each app's embedded static asset directory. The three copies of each file hash-match exactly, confirming that the generated bundles still carry the old raster art:

| Legacy image | SHA-256 for source and both embedded copies |
|---|---|
| `bhg-classic.png` | `0D87A114F8A0280F7FEF97BD2CB4197913F3D2ECB1A619AE21C313C3C152D2BC` |
| `bhg-halloween-mist.png` | `4423BFC9B5556796A3B17F8A38E7051624E9DC05C5BD77AC680A2940CF77C67D` |
| `bhg-veterans-bolt.png` | `DDA0F22BCA4D31FF3C4070B186A5D113B4193CBC92674AAD18E767594D859724` |
| `bhg-thanksgiving-autumn.png` | `34A049AB3C55C33CAEE4A621B4ECB00604D9F21C78E583FC7C9CE3003920ADE9` |
| `bhg-christmas-evergreen.png` | `BBED6E95E7F53F9F497D160AF5FBA29416DD59A82EBBCE8E07AF7EDFEBE72ECA` |

The embedded entry bundles inspected were Commitments `index-BQrdtzv3.js` SHA-256 `70D085664A8A711A7EB21CDAF13FF2B13D17569C6533105A5270C3533B5BB7D3` and Continuity `index-CPFIGOvZ.js` SHA-256 `DF8063A2208B5844770C564A6750238912542BDE021CA4CA2B1065FD14C04211`. Both still reference the five PNG names. No embedded bundle was changed because it is generated output and this task did not run an admitted guarded frontend build.

## Private judge materials

The seven files under `docs/visual-submission-private/` are historical November 1 Chrome captures. Visual inspection confirmed that all seven show an older BHG brain/emblem treatment instead of the current shared mark. Four seasonal captures (`commitments-halloween.jpg`, `commitments-veterans.jpg`, `commitments-thanksgiving.jpg`, `commitments-christmas.jpg`) and `paired-halloween.jpg` also show the older seasonal raster artwork. The two remaining captures (`commitments-workbench-overview.jpg`, `watch-snapshot-comparison.jpg`) show old workbench layouts and identity. They are not current-art, installed-flow, Kiro-use, or fresh-machine evidence; preserve them privately and do not reuse them in judge or release material.

| Historical capture | SHA-256 |
|---|---|
| `commitments-workbench-overview.jpg` | `A4ACE90464AC52B06ACBEE70C333FE65D06254B064FF989E48BCB500D5CE8216` |
| `watch-snapshot-comparison.jpg` | `9F548552177B0893575D562F28FF0AD20CEA4F0F5C53388B64FA3695CB053034` |
| `commitments-halloween.jpg` | `7F9D60D1FE5D8683A810D918C2EF79A3D6AB120D916D9A5E740B3BC072B2630D` |
| `commitments-veterans.jpg` | `7602FE5B27F4B4D323AA9E247E7D2C74071806C1CF9EF2A538BBB973F5084896` |
| `commitments-thanksgiving.jpg` | `3F28F6064D5BA7764181A142A6DC48DECF8874168C45C8AFFEE2750E03D83120` |
| `commitments-christmas.jpg` | `0D074BD82A0DEB2B8CFE8ACF7359A3CB5297DCE4924B8DA9EFDD3E071735C333` |
| `paired-halloween.jpg` | `B8D1065234EEBBA7BDDFACA0B8B929A75487407AA17EB43203A45A968D6F040A` |

The private judge documents list these files as old evidence; no Markdown image embed was found in the reviewed judge/capture docs. Current source rights remain open: repository authorship and simple geometry are provenance evidence, not an independent originality opinion, mark clearance, contest eligibility decision, or redistribution license. No Kiro-use evidence or new judge screenshot was captured.

## Remaining replacement step

The source path already uses the local inline scenes, but the checked-in embedded app bundles still ship the hash-matched legacy PNGs. Replace those output references only through the next admitted guarded UI regeneration from an approved source candidate. Then run the read-only embedded asset parity verifier and visually review freshly captured routes tied to the exact bundle SHA. Keep the legacy PNGs and historical screenshots intact as private history until Owner decides their final disposition. Package notices and public art/brand/contest/release decisions remain open.
