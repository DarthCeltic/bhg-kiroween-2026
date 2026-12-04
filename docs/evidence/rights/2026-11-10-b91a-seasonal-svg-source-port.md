# Private seasonal SVG source port on delivery b91a

## Scope and base

This source-only C branch is based exactly on delivery candidate b91a512f01a96599fc41eb50858689f796f9c41b. It ports the five SVG assets from private source commit bb0de07218bc4137dc31e8bc4b06589f4b81bd4b and changes only the five seasonal imports in apps/shared/SeasonalExperience.tsx. The original five PNG source files remain in place and unchanged.

The older 6f52 snapshot is historical context: it lacked these SVG files, and its ten embedded PNG copies matched its five PNG source hashes. In this b91a-based source worktree, SeasonalExperience now imports SVGs while embedded entry files index-BQrdtzv3.js and index-CPFIGOvZ.js still reference b91a PNG assets. Those outputs remain stale until both app bundles are rebuilt through the guarded frontend job. No build or test was run for this port.

## Asset provenance and mapping

The SVGs are small geometric source files carried from the private C authoring commit. Their SHA-256 values identify the exact ported bytes. Source resource scanning found no embedded raster, font, or external-image reference. These facts are not independent proof of originality, permission, or public redistribution rights.

| Historical PNG source | Ported SVG | SVG SHA-256 |
|---|---|---|
| assets/brand/seasons/bhg-classic.png | assets/brand/seasons/svg-replacements/bhg-classic.svg | BB8F8CE27120EB40B069FDE1FC4F8D505C1451783CA3B1988EF7D3486BB97B16 |
| assets/brand/seasons/bhg-halloween-mist.png | assets/brand/seasons/svg-replacements/bhg-halloween-mist.svg | E755C3DE22983FD3B46A67A18FB7AA8F672E622FA3E57518C185F6D48A489B84 |
| assets/brand/seasons/bhg-veterans-bolt.png | assets/brand/seasons/svg-replacements/bhg-veterans-bolt.svg | BC967515939250AFD0F08C68C1C13F4ACC448CB5872168F0F6E68A7F374F5900 |
| assets/brand/seasons/bhg-thanksgiving-autumn.png | assets/brand/seasons/svg-replacements/bhg-thanksgiving-autumn.svg | 67A2A708835C6ED4EF0C3E7691C652CECFF4F7B0D177DF70FD4C594BAA2CE1AE |
| assets/brand/seasons/bhg-christmas-evergreen.png | assets/brand/seasons/svg-replacements/bhg-christmas-evergreen.svg | B5716791EA9C8D6A1C557089233AC461219FD4A86BBF93B0F519575D51CF74FB |

The ten current embedded PNG files remain at their previous b91a values under internal/experience/ui/static/commitments/assets and internal/experience/ui/static/continuity/assets. They have not been copied, overwritten, removed, or regenerated. A guarded build and output-hash review are still needed before a refreshed candidate can be visually evaluated or packaged.

## Shared identity check

The import swap leaves the shared identity system intact. Both App.tsx files render SeasonalExperience. Commitments Workbench.tsx and ContinuityWorkbench.tsx both import BrandIdentity from apps/shared/BrandIdentity; both main.tsx files install the shared BHG tab icon. BrandIdentity.tsx imports brand-identity.css, which defines the local/system font fallback tokens --bhg-font-sans, --bhg-font-display, and --bhg-font-mono. The swap does not edit these shared identity files or either workbench shell.

## Open gates

No build, visual review, package, notice staging, or public release was performed. Rights and public redistribution remain unresolved. Preserve the prior PNG source and bundle history. Root may regenerate the bundled outputs only through a guarded named build that maintains the 50 GiB C: floor; the resulting package and captures require a new source-hash audit.
