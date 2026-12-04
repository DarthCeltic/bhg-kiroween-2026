# C private seasonal art provenance and disposition

Status: private source/provenance review only. No package, fresh-machine run, public release, contest submission, or independent rights opinion is recorded here.

## Review scope

The SVG source files and C judge materials were inspected in the isolated C worktree. The latest delivery candidate reviewed in the linked [fresh-machine judge card](../contest/2026-11-10-b91a-fresh-machine-judge-card.md) is `6411a8a6e51d2e4d24715eeceaed5c3d0fff5218`; no current source-to-bundle rebuild or runtime check is recorded. Its embedded art hashes and bundle status are recorded in that card. The current C documentation branch is not the delivery candidate and does not change its source or generated output.

## Source lineage and authoring evidence

Git history records the following source trail:

- `1cacde0031a2c01506b32624a97c5841a7016ae6` added the five proposed SVG files and an authoring note. The note says the images were written as new geometric XML without raster art, image-generation service, external font, downloaded asset, or tracing of existing scenes.
- `99e03b11a3b6147c16c954a4ed0885df4edf8199` revised the scenes and authoring note; it connected the replacement set to the shared seasonal renderer.
- `bb0de07218bc4137dc31e8bc4b06589f4b81bd4b` added the final private SVG source files and changed `apps/shared/SeasonalExperience.tsx` to import them instead of the five PNG source paths. Git attributes this commit to `DarthCeltic`; commit metadata and first-party notes establish repository provenance, not independent proof of human authorship or rights ownership.

The five final files contain inline geometric SVG elements. Static inspection found no embedded raster image, external `href`/`src`, external font, script, CSS `url()` or data resource. The only `http://` text is the standard SVG namespace. No generator program or external asset source is identified for these final vectors; no separate authoring-tool or Kiro session record is retained. Earlier first-party documentation says the shapes were authored directly as XML. Treat that as a provenance statement, not independent tool telemetry.

The SVG-folder authoring note is present in Git history at `1cacde0031a2c01506b32624a97c5841a7016ae6` and `99e03b11a3b6147c16c954a4ed0885df4edf8199`, but is not present as a file in this C worktree's current tree. This disposition retains its claims as historical first-party evidence and makes the gap explicit.

All paths below are under `assets/brand/seasons/svg-replacements/`.

| SVG file | SHA-256 | Private replacement intent |
|---|---|---|
| `bhg-classic.svg` | `bb8f8ce27120eb40b069fde1fc4f8d505c1451783ca3b1988ef7d3486bb97b16` | Replace classic seasonal illustration |
| `bhg-halloween-mist.svg` | `e755c3de22983fd3b46a67a18fb7aa8f672e622fa3e57518c185f6d48a489b84` | Replace Halloween seasonal illustration |
| `bhg-veterans-bolt.svg` | `bc967515939250afd0f08c68c1c13f4acc448cb5872168f0f6e68a7f374f5900` | Replace Veterans seasonal illustration |
| `bhg-thanksgiving-autumn.svg` | `67a2a708835c6ed4ef0c3e7691c652cecff4f7b0d177df70fd4c594baa2ce1ae` | Replace Thanksgiving seasonal illustration |
| `bhg-christmas-evergreen.svg` | `b5716791ea9c8d6a1c557089233ac461219fd4a86bbf93b0f519575d51cf74fb` | Replace Christmas seasonal illustration |

## License and historical-source limits

The repository has an Apache-2.0 `LICENSE`, but the SVG files carry no individual license or owner-rights statement. `THIRD_PARTY.md` treats the project license as covering code and separately leaves artwork, brand, contest eligibility, and public release decisions open. Do not infer that repository license text alone settles art ownership, BHG mark approval, or contest rights.

The old PNG source files and their embedded copies have conflicting historical context in the repository: `THIRD_PARTY.md` documents output from `assets/brand/seasons/generate-bhg-seasonal-art.ps1` (script SHA-256 `61fa6827ca9384a7deb9835867b1c75af597e5edb180e35d7cf8fc34d60c7309`), while an earlier intake note referred to an OpenArt archive/source folder. The archive and extraction directory were absent when previously checked, which does not prove they never existed. The ten embedded PNG copies match the old source PNG bytes, as recorded in the judge card; hashes can prove byte identity but cannot resolve the historical provenance conflict. Keep the old PNG inputs, bundle copies, and prior captures private.

## Embedded-copy disposition

The candidate-specific hash comparison in the judge card found each of the five old PNG source files byte-identical to one copy in each embedded app tree: ten stale copies total. Both app JavaScript bundles still reference those PNGs. The SVG source import has not been regenerated into the embedded app bundles. These old PNG copies must be replaced in both app outputs before any candidate is described as using the SVG set. Preserve their source/history privately; do not delete historical evidence to make a bundle appear cleared.

The shared `BrandIdentity` mark and system-font tokens remain the common identity across both apps. The SVG alternatives add no separate wordmark or BHG mark. The existing local system-font stack has no remote font download. Keep the mark/font system unchanged; public trademark/brand approval is still an owner decision.

## Disposition

- **SVG source:** retain privately as a traceable first-party replacement proposal. The source trail and self-contained geometry support further internal review, but rights, independent originality, brand, and contest clearance remain open. Owner must confirm the rights and intended release scope before packaging or public use. If that confirmation is unavailable, replace the affected seasonal art again or omit it from the public candidate.
- **Old PNG source and embedded copies:** not accepted for the SVG-integrated delivery candidate. Both embedded app trees need a guarded regeneration and hash review; the current copies remain stale. Keep old source files/history private while preserving the audit trail.
- **BHG mark and fonts:** shared mark and local system-font direction remain the product source of truth. Owner's public brand/trademark approval is still required; no external font asset was identified in the reviewed source or bundle.
- **Judge setup:** the linked card contains exact app URLs/actions, runtime evidence fields, and the Continuity 409/502 stop boundary. Fresh-machine/second-tester rehearsal remains NOT RUN. Current-candidate runtime, package identity/signature, and service-restart recovery are not established by this static review.
- **Kiro and contest:** Kiro use remains NOT CAPTURED; no actual Kiro session/action is attributable to these asset commits. Contest eligibility and prior-work overlap remain NOT DECIDED by Owner. Do not publish, register, or submit.

Next private clearance step: Owner reviews the source lineage and confirms or rejects the SVG rights/brand disposition. If approved for continued product review, the next technical step is a guarded build of both app bundles, followed by exact source-to-bundle hash comparison and new private rendering captures. This note does not authorize that build or any external action.
