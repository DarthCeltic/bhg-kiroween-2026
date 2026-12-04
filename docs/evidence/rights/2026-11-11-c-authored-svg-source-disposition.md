# Private C source artwork disposition

Status: private source-only art swap in commit `0b0c0858643e758945fd52b691ae6b09aea9986a`, based on `765a125edcc7e89832b373fae3731a929ee00562` on `codex/c-continuity-0f08508e`. No build, package, visual render, screenshot, public action, or owner rights decision was performed.

## Current source set

The shared Commitments and Continuity landing page now imports five standalone SVG scene assets through `apps/shared/seasonal-artwork.ts`. They were authored for this source change from simple geometric primitives. No old PNG, historical SVG candidate, external image, downloaded font, traced artwork, or image generator was used. The existing BHG `BrandIdentity` mark, action icons, and local system-font tokens were not changed. The scene map is shared by both app shells.

| Historical role/input | Current shared scene source | SHA-256 |
|---|---|---|
| Classic | `apps/shared/artwork/core-archive.svg` | `BEAD41EA2BDBFD0478B8D5137450FAD296930DB3EE2B0DFACB379F7EEBC7D2BA` |
| Halloween | `apps/shared/artwork/night-orbit.svg` | `E54A024905BF5C35590F631DDBA78447C04452260D106A3B3A5B23EED9CD3529` |
| Veterans | `apps/shared/artwork/service-lights.svg` | `055E617B38D26D876F876AAE3472F54F51CB2CED0E1C91DF62EFFFED4B0B5839` |
| Thanksgiving | `apps/shared/artwork/gathering-ring.svg` | `FDCEC940227D3BB336CDF834DF8F6EC5BE23DD0879E5594116BF4FFD081ABFE0` |
| Christmas | `apps/shared/artwork/winter-horizon.svg` | `8B84109AE9425689A5E73AA4E0921A4978AA84AF0C810B3A57776B9582DFCDA5` |

The mapping above describes source roles only. It does not assert that the new geometry is an approved substitute, or that the historical inputs have matching authorship. The five PNG files under `assets/brand/seasons/` and five earlier SVG files under `assets/brand/seasons/svg-replacements/` remain tracked, private historical inputs with unresolved OpenArt/archive versus generator provenance. They are no longer imported by the current app source. The earlier inline scene strings were removed from `apps/shared/seasonal-artwork.ts`; their commit history is preserved.

## Evidence boundary and open gates

Source inspection confirms the new SVGs contain no `<image>`, remote URL, font reference, script, or linked resource. SHA-256 identifies these exact bytes. This is evidence of the source change, not an independent originality opinion, trademark/brand approval, redistribution license, contest eligibility, or public-release clearance. Owner retains those decisions, including use of the BHG mark.

No generated bundle was touched. The checked-in embedded assets remain the outputs from base `0f08508e6c0c55c69b7ed74a7655ed48c5e2c884`; they contain the prior inline scene strings and do not contain these five SVG files. They must be rebuilt through the guarded frontend path, checked for source/bundle parity, and visually reviewed before anyone claims the package uses the new art. Existing screenshots remain historical and private.

The two apps continue to import the shared `BrandIdentity` and the local system-font token CSS. This source-level import consistency is not rendered/package evidence.
