# Life Pulse and accepted planning synthetic build checkpoint

**Date:** November 19, 2026 (Eastern)<br>
**Worktree:** `<private-build-root>\worktrees\bhg-today-integration-20261119`<br>
**Base/source revision:** `a64e453f9fefbd5972db24139e0c72918b168e5a`; working tree is dirty and uncommitted.

## Owner direction clarified during the build

The intended experience should reflect the user's broad interests—sports, politics, news/current events, pop culture, and anything else they find interesting—alongside context from across their life. The category and life-area catalogs include those topics plus open-ended phrases and context. This is a product direction: today's available sources remain explicitly selected and partial, and BHG does not claim a complete life profile or silently ingest every source. Chime, Plaid, PayPal, and other account connections remain unconnected to Life Pulse until their source-specific adapter and consent path are implemented and accepted.

## Delivered in this candidate

- Added the shared Life Pulse panel to Commitments and Continuity. Owners can enter up to sixteen short interest phrases spanning sports, politics and civic life, current events, local and world news, pop culture, and open-ended topics. The visible counter and validation use the same limit.
- Added local relevance matching for explicitly selected Passport, accepted-plan, household-plan, Continuity, local calendar, and already-saved Gmail context. The finance example remains synthetic and description-only. Selected context is not included in public search requests.
- Added a bounded GDELT current-events reader and owner-started route. Search previews the exact interest phrases. No live GDELT request was made.
- Added an owner-bound protected preference record for categories and interest phrases only. The owner can explicitly load, save/edit, clear from the tab, and forget the current record. Save uses current revisions and exact readback. Forget verifies absence in the current store and reports that backups were not inspected and complete erasure is not verified. Source context is never stored in this record.
- Added a typed accepted savings/trip/goal service record with revision checks, bounded history, separate proposals, and save/reopen UI. It is available only where the packaged owner session and protected store are qualified; synthetic route tests do not qualify that boundary.
- Tightened Windows product-service directory ACL validation to verify the supplied service SID, exact protected DACL, and readback. Synthetic descriptor tests pass; this is not installed ACL or same-user isolation acceptance.

## Verification

All local compile, test, and package jobs used `scripts/bhg-build.ps1` with explicit C: peak estimates. The configured 50 GiB C: reserve remained available.

### Whole-life context follow-up — 23:08 EST

After the owner clarified that Life Pulse should cover sports, politics, news/current events, pop culture, any open-ended interest, and context across the person's life, the focused Commitments panel suite passed **23/23** again (guard run `fa3442f028254d4aab7fad94019e26a4`). It covers broad interest/life-area catalogs, selected local context, protected preferences, query egress, and source revision checks. Focused Go tests for `internal/context`, `internal/storage/privatepersonal`, `internal/execution`, and `internal/experience/api` also passed (guard run `4a8448da204b4e4b812ad63d93bb6102`). These are synthetic contract checks; no live GDELT request or private source read occurred.

- Locked frontend dependency install: `npm ci` succeeded, adding 35 packages; npm reported zero vulnerabilities. Guard run `15797a294f3244f1ae9a88532738ab76`.
- Focused Go preference model, storage migration/readback, and API checks passed for `internal/context`, `internal/storage/privatepersonal`, and `internal/experience/api`. Guard run `6938e6f24df0477499f1005f9c23c3f0`.
- Life Pulse shared component/client suite passed **23/23**, including explicit owner session, load/edit/save exact readback, forget scope, and the mounted panel flow. Guard run `c469cc2f20f64cee96f18410436e93e1`.
- Full Commitments synthetic suite passed **1,698/1,698** with serial execution. The first parallel run had three unrelated load-sensitive failures; those exact cases passed in isolation, then the serial suite passed. Guard run `39efbdae262f4209a3f2e3cf02ea8103`.
- Continuity workbench synthetic suite passed **5/5**, including bounded Life Pulse context and protected-route failure behavior. Guard run `3a1b6b63071a4281ae638b0e24292f64`.
- Commitments and Continuity TypeScript checks and production Vite builds passed. Guard runs `3ae0a607cbd442819e9cd3696a233463` and `fe4899cadfc7461f814b582bd4728756`.
- UTF-8/LF integrity passed for **2,225 text files**; the Python text regression suite passed **213/213** in 316.451 seconds. Text integrity guard runs `e48ee0f5b61b4bf081519be858799609` and `1aa1a2929052420b957acb22e957667e`; Python regression guard run `1453ef0104c34d2388847151206f1cde`. Final `git diff --check` passed.

| App | Entry references | SHA-256 | Bytes |
| --- | --- | --- | ---: |
| Commitments | `assets/index-BqzNE-6e.js`, `assets/index-C-JWqMTx.css` | JS `C0DD8709429378D9AF7037D243470B76A40C1C4027C57090308ADEFBF364367A`; CSS `1F72BBB621AD98F6293A69CFE95D891B5FB1D7B12A9DBEEC9D38C83D04D3B747` | 1,150,933 JS; 203,821 CSS |
| Continuity | `assets/index-P23y7eSQ.js`, `assets/index-BrA-2cl3.css` | JS `A449DB6C80CE9E310D3609A000773913A541C56D664C9819B11A0FB4980EDEC8`; CSS `10B2C194FF2C984DE7E7041DA5DDB9AF9AAC2D222F2A9C7F59A4347819A71C3F` | 629,370 JS; 92,524 CSS |

Both HTML entries reference the assets listed above. Vite reported its existing large-chunk warning and an ineffective dynamic import for the PayPal invoice panel; both apps built successfully.

## Broader Go run and scope

A guarded multi-package Go run passed `internal/context`, `internal/storage/privatepersonal`, and `cmd/bhg` (the latter in 262.903 seconds). The API package first exposed a missing explicit route-audit entry for the Life Pulse search route; that entry was added and focused route/API checks passed afterward.

The same broad run did **not** pass as a whole: `internal/execution` reached Go's 10-minute test timeout in the unrelated `TestClassifiedSourceDraftApprovalUnknownReconcilesThroughPayPalService` while modernc SQLite was blocked in Windows `FlushFileBuffers` during ledger migration. The Life Pulse execution tests passed separately in a focused run. Do not treat this as a full Go-suite pass.

## Product and evidence limits

- Source coverage remains partial. Chime, Plaid, PayPal reporting, other bank/account feeds, live calendar providers, additional mail, health, location, contacts, work/project systems, and other external sources are not connected to Life Pulse.
- Saved preferences contain only explicitly approved categories and phrases and are available only behind the verified owner-session and qualified protected-store boundary. Source context remains page-local and must be selected again after refresh.
- No real personal/account data, mailbox sync, provider credential, provider write, live public-news read, installed-owner ceremony, or same-user isolation acceptance was used.
- “Full context” remains the product direction, not a claim that BHG has a complete profile or access to every part of an owner's life. Each adapter still needs its own consent, projection, provenance, freshness, revocation, deletion, storage, and owner-acceptance path.
- This candidate changes neither the 0/28 F01–F28 acceptance count nor the 50/50 P0 NOT_TESTED state. It is not committed or published.

The guarded job receipts are retained outside the repository under `<private-build-root>\logs\` using the run IDs above.
