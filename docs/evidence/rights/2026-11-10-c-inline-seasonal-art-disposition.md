# C inline seasonal art source disposition

Status: private source-only cleanup committed at `353703dd715a47e111d9bf90f17a4e1e8cc33f59` on the isolated C branch. The scene module `apps/shared/seasonal-artwork.ts` has SHA-256 `48C5B258CD1BBF1B476029C4BA6CC943F12883AFDA60B7EC16ADF753A10F4AC1`; the consuming shared app component `apps/shared/SeasonalExperience.tsx` has SHA-256 `72E37808A988D3F57783EBDB9A315810EB8BDFDFD1322C7C736069A4738A9037`. No build, test, package, screenshot, video, or public action was run or produced for this change.

## Source change

`seasonal-artwork.ts` defines five small geometric SVG data scenes in repository source: year-round BHG, Halloween, Veterans Day, Thanksgiving, and Christmas. They use only fixed inline paths, rectangles, circles, ellipses, and gradients. `SeasonalExperience.tsx` consumes these inline strings. App source no longer imports the five seasonal PNGs or the earlier `assets/brand/seasons/svg-replacements/*.svg` files. A read-only scan of `apps/` found no remaining source reference to those five asset filenames or seasonal asset paths.

The scene markup is authored in this repository change and contains no linked raster, font, or external image resource. This is traceable source provenance; it is not an independent originality opinion or a decision on trademark, artwork, redistribution, or contest rights.

This edit leaves the shared brand system untouched. Both workbench headers still use the same `BrandIdentity` component and both app entrypoints install its inline SVG tab mark. The shared `BHGActionIcon` set remains inline path geometry and is used by controls in both apps. The common font tokens remain local system-font stacks. No external font or image host is introduced.

## Retained historical assets and stale outputs

The five original PNGs and five earlier SVG alternatives remain unchanged under `assets/brand/seasons/` as private historical/source material. Their conflicting OpenArt/archive and generator provenance has not been resolved. The new inline source does not retroactively clear those files.

The embedded outputs were intentionally left untouched. Current embedded JavaScript still names the five former PNG files:

- Commitments: `internal/experience/ui/static/commitments/assets/index-BQrdtzv3.js`, SHA-256 `70D085664A8A711A7EB21CDAF13FF2B13D17569C6533105A5270C3533B5BB7D3`.
- Continuity: `internal/experience/ui/static/continuity/assets/index-CPFIGOvZ.js`, SHA-256 `DF8063A2208B5844770C564A6750238912542BDE021CA4CA2B1065FD14C04211`.

Both static asset directories still contain the five hashed PNG copies whose hashes are listed in the [pre-inline source/static audit](2026-11-10-c-source-art-brand-static-audit.md). The embedded bundles therefore do not contain the new scenes. The existing QA runtime and old screenshots are not evidence that they do.

Private seasonal captures under `docs/visual-submission-private/` were not overwritten, recaptured, or cleared by this source edit. The folder contains prior images such as `paired-halloween.jpg`, `commitments-halloween.jpg`, `commitments-veterans.jpg`, `commitments-thanksgiving.jpg`, and `commitments-christmas.jpg`; treat them as historical captures pending individual hash and visual review. `commitments-workbench-overview.jpg` and `watch-snapshot-comparison.jpg` were also left unchanged and are not evidence of the new artwork. No new video was made or reviewed.

## Remaining steps

- Root must run an admitted guarded frontend build, regenerate both embedded app trees, and record the new source/bundle hashes. Do not manually edit generated outputs.
- After regeneration, visually inspect both built routes and record a new private screenshot tied to the exact serving SHA. A source hash or old screenshot does not establish rendered output.
- Owner retains the artwork/brand, contest-eligibility, and public-release decisions. Keep the old PNG/SVG history, generated bundles, and prior captures private until those reviews are complete.
- Genuine Kiro use remains **NOT CAPTURED** and the second-machine judge rehearsal remains **NOT RUN**. Use the [private judge quickstart](../../KIROWEEN-PRIVATE-JUDGE-QUICKSTART.md) for the Kiro evidence capture and service/restart boundary.
