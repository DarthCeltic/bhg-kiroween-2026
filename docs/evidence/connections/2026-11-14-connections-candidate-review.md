# Connections candidate review — 2026-11-14

## Candidate and scope

This review covers the private candidate branch `codex/devnet-watch-offline-20261114`, based on `4e598c614dcb4d7f728c0fcf002b4965deff2876`, plus its current working-tree changes. The shared Connections directory is mounted in Commitments and Continuity. It lists provider capabilities and their current readiness; opening the directory does not connect an account or grant access.

The current app path has a synthetic cashflow journey, a selected local-file preview in Continuity, and the existing bounded Cisco Watch path. Plaid/Chime, PayPal, Gmail, Microsoft, calendar, model, and device entries are capability declarations or existing workspace routes. This candidate does not issue real Plaid, Chime, or PayPal account calls. Chime is documented as a Plaid institution path, not as a direct BHG API. PayPal transaction reporting remains separate from invoice operations.

## Independent browser review

The independent browser retest opened the ordinary Continuity workbench at `/continuity/?view=workbench`, then used the header's **Connections** button (`connectionsOpen` starts closed; a `panel=connections` query does not open it). The journey selected one 544-byte synthetic amendment, reviewed its exact scope before reading, and opened the selected source showing `$175/hour`. The page was paused and cleared; search, calendar, and other source entries remained available, and returning to the task restored keyboard focus. This was a selected local page preview. It did not read another file, contact a provider, import a source into the BHG core, or establish protected restart recovery.

The reviewer also rechecked the Commitments cashflow journey on the rebuilt served bundle. Its detailed observations, including the first-read regression fix and synthetic balance values, are retained in the [cashflow candidate review](../cashflow/2026-11-14-adaptive-cashflow-candidate-review.md).

## Served candidate identity

The independent browser review of the Connections page, Gmail disclosure, Continuity local-file journey, and cashflow journey used this served build pair:

- Commitments JavaScript: `index-BzbjZ68-.js`, SHA-256 `93d83a89e283a4f22b34f196cb2e7ac1d3c59e0e8186ecca22dc44fea0a5c2a2`
- Continuity JavaScript: `index-DF6PzQNu.js`, SHA-256 `47e0b3b6d2e7979ca7bad5762c8b681ea5db28be2341f4b8cd869d147ac72bf7`

After those independent reviews, code review found and fixed two cashflow issues: actions using an already loaded snapshot now remain functional while future reads are paused, and a payday on or before the plan date now displays the lowest cleared balance and cushion warning across the next 30 days. A follow-up review also corrected the purchase-move comparison for an elapsed payday and disables the move when no future payday window exists. The resulting current build is serving from the same private worktree:

- Commitments Connections: `http://127.0.0.1:8787/commitments/?view=workbench&panel=connections`
- Commitments JavaScript: `index-WcSYP3CA.js`, SHA-256 `92d6406e98dd2a5be61d2794128c02a30d74c4eade890c2c07d5fadc924ade3f`
- Continuity workbench: `http://127.0.0.1:8787/continuity/?view=workbench` (then click **Connections** in the header; `panel=connections` does not open it)
- Continuity JavaScript: `index-DF6PzQNu.js`, SHA-256 `47e0b3b6d2e7979ca7bad5762c8b681ea5db28be2341f4b8cd869d147ac72bf7`
- Both current page routes and JavaScript assets returned HTTP 200. Both production app builds passed. The focused Commitments finance and Cisco UI checks pass 29/29, Continuity's Gmail descriptor and mounted file journey checks pass 3/3, and the focused Go Cisco boundary tests pass in both packages.

The current cashflow bundle also received a real browser regression check: a payday changed to November 12 showed the selected scenario's 30-day low of -$55 on November 21 and first cushion breach on November 19; the no-school-fee baseline stayed at $0 on November 21. With no future payday available, the purchase-move option was disabled and the page said the expense stays on its scheduled date. The empty first-read result retained its timestamp; the correction displayed $998; after pausing future reads, applying the retained balance set checking to $998 and the manual $600 expectation remained available. Continuity's current bundle is the same one used for the independent local-file review. The Go `run-local` candidate uses isolated development data; it does not establish an installed or owner-qualified build.

## Local mounted check

The Continuity mounted test uses an in-memory synthetic file object and verifies that selection, scope review, and cancellation do not read bytes. Explicit acceptance reads the file once into a page-only preview; clearing removes that preview. The focused test command passes **3/3** through the Windows shared build guard.

## Limits and next gate

- Browser and mounted checks cover synthetic/local paths on the served candidate, not an installed build or a qualified owner-authenticated path.
- No real provider was connected or queried, no account credentials were used, and no user financial data was used.
- No real bank-linking, PayPal transaction read, invoice send, or payment recording is enabled by this work.
- Same-user isolation, protected credential/data storage, owner verification, backup/recovery, deletion, and provider-specific acceptance remain prerequisites for live personal integrations.
- No F01–F28 acceptance row or P0 count changes as a result of this review.
