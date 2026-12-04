# Watch native-picker comparison evidence

Date: 2026-11-01

## Observed workflow

- Opened Evidence and selected both files through Chrome's native file picker: `fixtures/scenarios/golden/master-services-agreement.md` and `fixtures/scenarios/golden/side-letter-amendment.md`.
- BHG imported the files into the current local process session. The Watch inventory displayed two snapshots and their SHA-256 prefixes.
- Selected `master-services-agreement.md` as the comparison baseline and `side-letter-amendment.md` as the comparison source.
- The owner-triggered Watch comparison returned **CHANGED** / “The imported bytes differ.” The selected baseline had zero accepted assertions, so no quote checks were applicable.

## Boundaries observed

The Watch UI described the comparison as read-only and owner-triggered. It reported zero owner-declared links, routed change events, and active assertion holds. No event preparation or routing was started. The session held the imported source text in memory; it was not submitted to a model or connector.

The rendered result was visually inspected in Chrome. A standalone image file was not saved, so the screenshot item remains open in the Watch tasks.
