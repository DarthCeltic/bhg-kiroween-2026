# Life Pulse Plaid Sandbox context projection — 2026-11-19

## Scope

Life Pulse now includes a sixth protected BHG context index: the text-free index of Plaid Sandbox items already synced into BHG. The combined **Load available BHG context** action reads that index only. It does not open transactions, link an account, or start a provider sync. Each item starts unselected; the owner separately opens an exact item and selects individual transaction descriptions for local matching.

The projection retains only a normalized description and pending/posted state. It drops amount, currency, dates, account and provider details, transaction identifiers, and receipts. It is bounded to 100 indexed items and 500 transactions per opened item. The opening read requires the active owner session and an unchanged item token generation and sync revision before and after the read. Before Search, selected sources are reopened and their exact local description projection is rehashed; a changed generation, revision, description, or unavailable source clears the Plaid selection and blocks the pending news request. Life Pulse sends only the owner-reviewed interest phrases to the GDELT news index.

This exercises already-synced synthetic Sandbox state only. It does not link an account, sync a provider, qualify access to real financial activity, or establish real personal-data storage and owner isolation.

## Verification

- The mounted Life Pulse suite passed **28/28** synthetic tests, including source-index-only loading, per-item selection, projection bounds and field omission, owner-session failure, no transaction text in the news request, local headline matching, and blocking after a Plaid sync-revision change. Guarded job `life-pulse-whole-life-plaid-suite`, run `97ee5db204bc427d8c28b568b6185896`.
- Commitments TypeScript passed with `tsc --noEmit`. Guarded job `life-pulse-whole-life-plaid-typescript`, run `bd6c1fd22e6b4247b7dd4aa434fe6063`.
- The Commitments production Vite build passed into the private T: build output at `<private-build-root>\outputs\779647cb57d44437b8707956c8bec421\commitments`. Guarded job `life-pulse-whole-life-plaid-build`, run `779647cb57d44437b8707956c8bec421`. The build reported the existing large-main-chunk advisory and ineffective PayPal invoice dynamic-import advisory.
- The Continuity TypeScript and production Vite build passed into private T: output at `<private-build-root>\outputs\70957048cd584dcb8f21e07c67573621\continuity`. Guarded job `life-pulse-plaid-continuity-build`, run `70957048cd584dcb8f21e07c67573621`; it reported the existing large-chunk advisory.
- The full serial Commitments suite passed **1,723/1,723** in guarded TAP job `life-pulse-plaid-full-commitments-tap`, run `f2074cf54f8d456e93f9f892f13e4545`; Continuity passed **44/44** in `life-pulse-plaid-full-continuity-tap`, run `1ee753604ade4446b359afdf18beb92e`.
- Repository Python tests passed **216/216**, including project-index validation, in guarded job `life-pulse-plaid-final-text-checks`, run `ff99ecbcd18f4c659a63c11b0227a024`. After final evidence/index edits, the project-index tests passed **3/3** and text integrity passed **2,324 UTF-8/LF files** in guarded job `life-pulse-plaid-final-index-text`, run `e11978195d774f66abee4d513540bb5f`.
- All jobs used the shared C: capacity guard. App tests used synthetic fixtures and stubbed BHG/news responses; repository checks read local files only. No live news query, provider call, real account, or real personal data was used.
- The later guarded regression run `plaid-opaque-id-ui` (`4c3f278aa4b04de880afc78698f0416b`) passed the combined Plaid owner-panel and Life Pulse mounted suite **30/30**. It exercises a mixed-case, prefix-free local Plaid Item ID through the owner UI and Life Pulse's open/revalidation path, while confirming opened descriptions and identifiers stay out of the outbound query. This updates the focused mounted count only; it does not establish a live Item ID shape or provider connection. See the [Plaid opaque-ID evidence](../finance/2026-11-19-plaid-opaque-item-id-compatibility.md).

## Files

- `apps/shared/life-pulse-plaid-context.ts` validates and projects existing Sandbox item/transaction reads, revision-checks them, and hashes the exact local projection.
- `apps/shared/LifePulsePanel.tsx` adds the text-free index to combined context loading, provides explicit open and per-description selection, and revalidates selected content before Search.
- `apps/commitments/src/components/lifePulsePanel.test.mjs` covers the projection and mounted user flow.
- `.kiro/specs/life-pulse/requirements.md`, `design.md`, and `tasks.md` record the supported source, contract, and acceptance boundary.
