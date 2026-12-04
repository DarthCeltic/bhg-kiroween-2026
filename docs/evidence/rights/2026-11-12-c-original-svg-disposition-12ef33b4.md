# Private C seasonal vector source disposition

Status: source-authored art is recorded in integration commit `12ef33b4127e95d2fd71344c5c2b5cfe8df24fcb`, based on candidate `a4f9c4c65e86da3f5aec2bbd974b46eed2ec3110`. The art source is shared by Commitments and Continuity. It is not a bundle, package, runtime, or release claim.

## Authorship and source use

The five assets below were authored directly as SVG geometry for this source change. I did not reuse the prior `core-archive.svg`, `night-orbit.svg`, `service-lights.svg`, `gathering-ring.svg`, or `winter-horizon.svg` scenes, the earlier inline scene strings, the PNG inputs, or the historical SVG alternatives. The files use only local SVG shapes, colors, and strokes; no external image, font, generator, network resource, embedded raster, script, or linked file is used. `apps/shared/seasonal-artwork.ts` maps these assets into the shared `SeasonalExperience` markup used by both apps. Alt text in that shared markup was updated to describe the new scenes.

| New source asset | Edition | SHA-256 |
|---|---|---|
| `apps/shared/artwork/record-tiles.svg` | Core | `D7852507A0563FBF0655D486EDB638F3117F6C1E29625866B8E0328311CE7543` |
| `apps/shared/artwork/night-window.svg` | Halloween | `A7C0E6F9F2DE98A7A040D2392581D7EB2EFEF68A3432632488256A107362E4A6` |
| `apps/shared/artwork/steady-bridge.svg` | Veterans Day | `E50B2A073F36030EB785C1E043433557858C1CD419B08B0F5A59258C1C47D24F` |
| `apps/shared/artwork/shared-table.svg` | Thanksgiving | `50B212CA84A8A252E370F4CF996AE455D5CED1DBFEE9BEDD4CF32276A05B731B` |
| `apps/shared/artwork/ice-index.svg` | Christmas | `49DABE502B75153EDD8139527852EFF031DEADC876A3B357D0426369C116335D` |

The old five standalone SVGs, five PNGs under `assets/brand/seasons/`, and five older files under `assets/brand/seasons/svg-replacements/` remain preserved as historical inputs. App source no longer refers to them. The shared `BrandIdentity`, action icons, and system-font CSS were not changed.

## Rights and package boundary

This record establishes source authorship and exact file hashes only. It is not an independent originality review, a legal ownership or redistribution determination, trademark/brand approval, contest eligibility, or Owner's public-release decision. Conflicting provenance for the historical PNGs remains unresolved. The BHG mark remains subject to Owner's public-use decision.

No generated bundle was changed. The checked-in static app bundles remain the `0f08508e` outputs: Commitments `internal/experience/ui/static/commitments/assets/index-YVdj8SSw.js` (SHA-256 `8CC50CA87E6DE3F7A50E03B8A81FBD4A0DCA5DD6A1E58E84283736C7A92D6B70`) and Continuity `internal/experience/ui/static/continuity/assets/index-CY06Pn4I.js` (SHA-256 `042EEEA3B4C8355DB1E13744661466E8A43F18DA2CE31A5F71FC615817099A68`). They do not contain these new files. No guarded frontend build, package, rendered review, screenshot, or video was produced. Source/bundle parity and package notice closure remain open.

## Judge and live-proof boundaries

The account-free source-preview instructions remain in [the private Continuity judge runbook](../contest/2026-11-11-c-continuity-0f08508e-runbook.md). Commitments uses its fixed page-memory USD 400 to USD 360 preview; Continuity's browser preview uses one fixed cited sample in that browser profile's `localStorage`. These source routes were not run here and do not establish package behavior or service recovery.

The normal Continuity workbench is source-wired to the protected service for the fixed synthetic V1, version-bound V2 correction, fresh protected-list readback, and exact-version forget. It does not use the browser-preview store or retry an ambiguous write. The routes are owner-verified; no owner-authenticated response for this candidate was observed. A candidate-matched package/service and Owner/admin-approved owner authentication are still required before a live first GET, save, cold restart, or forget can be claimed. The focused SQLCipher regression, fresh-machine rehearsal, and installed service recovery remain **NOT RUN**. No provider/account data or provider calls were used.

The only checks here were source inspection, `git diff --check`, filename-reference search, and SHA-256 calculation. No tests/build/package, service operation, screenshot, video, publication, or submission was performed.

## 2026-11-12 embedded bundle integration checkpoint

This dated checkpoint supersedes the older statement above that the embedded bundles were still the `0f08508e` outputs and stale relative to the SVG source. Guarded frontend commands completed on product code SHA `c486c60fbb8b8a80f9c7ecb8ef98522f1f890009`: `npm ci` installed 29 packages with 0 reported vulnerabilities, and both Commitments and Continuity `npm run build` commands succeeded. Their generated outputs are committed at `2103ffbec52bf8d9199a997c58a6e71d83553559`:

| App | Embedded JavaScript | SHA-256 |
|---|---|---|
| Commitments | `internal/experience/ui/static/commitments/assets/index-DS3_0Oxj.js` | `2C1B2FD3AE84BB3B02A9897118B0AA29CDB65EF83FBE5154FEF5115D4BC60456` |
| Continuity | `internal/experience/ui/static/continuity/assets/index-_tWwiHV2.js` | `A3D836D5011EC48BB1ABDBCB3AB56805CA9D352DA4C73FC8FD351915BF6432F8` |

The frontend build emitted nonfatal warnings for the 770 KB main chunk and the PayPal invoice panel's static-plus-dynamic import. This verifies generated bundle integration and file hashes only. No rendered visual review, package inspection, installed UI, candidate-matched passing suite, or live service/restart proof is recorded. The `bb919` combined-suite run is detailed in the private judge handback; its failed result does not alter these bundle hashes or qualify a package.

The project-authored SVG source is now represented in the refreshed embedded output, but the update does not establish independent originality, ownership, redistribution rights, trademark approval, notice closure, contest eligibility, or public-release permission. Keep public rights/brand clearance and Owner's release decision open. The `bb919` combined-suite summary confirms the later runner hardening at `7165e8ed15a4114fc5bf8f08b67c3d918347e4d9` cleared and restored provider, AWS, and Scroll Research environment values, but the suite failed and authorized no package. The later Continuity copy fix `e6d65616ec12712e15aae7c68f953813f3cc987b` changes its Vite output; it is not included in the `c486`/`2103` bundles and needs the guarded frontend build before final testing.

## 2026-11-12 source-hash reconciliation at `bb919420`

Read-only verification against the exact Git blobs at `bb9194207b4f80276e3665602ac18a0055aa79c5` confirmed that the active source table above matches the committed file bytes. An earlier transcription in this note listed the following nonmatching values; the reason for that mismatch has not been established. These values are retained only as historical transcription errors:

| Active source asset | Superseded transcribed value |
|---|---|
| `apps/shared/artwork/record-tiles.svg` | `DA91D68075019CD17EFE99CE3DF7FEF348077A4EF53433AEC17E9186F0A92D2B` |
| `apps/shared/artwork/night-window.svg` | `CABBCB06DA44B903011774143758BC5039956FCBB5B63E01CAA21AD1371B7FEC` |
| `apps/shared/artwork/steady-bridge.svg` | `ED6744DE9594464DD33326C964E707A4AEF26CD63761F813A2B6A63374D5E913` |
| `apps/shared/artwork/shared-table.svg` | `7E9AC47EE80C39FA281FBE5A1C436D10BEF45D30A843C22C6836E8A785E32B98` |
| `apps/shared/artwork/ice-index.svg` | `C8FB924EE07D2A9688DD32A02519D860357AECD501BA0EE7F9D0E93C1D3D656E` |

The byte-to-hash mapping is corrected. Hash reconciliation establishes file identity only, not independent authorship, copyright ownership, redistribution rights, BHG mark permission, eligibility, or release approval.
