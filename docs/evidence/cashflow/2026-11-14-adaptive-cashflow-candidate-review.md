# Adaptive cashflow candidate review — 2026-11-14

## Candidate and scope

This review covers the manual, synthetic adaptive cashflow slice on the private candidate branch `codex/devnet-watch-offline-20261114`, based on commit `4e598c614dcb4d7f728c0fcf002b4965deff2876` plus the working-tree changes recorded below. It is not P0 acceptance, personal finance qualification, a protected-data result, or account-integration evidence.

The planner uses synthetic USD cents and explicit dates for cleared balance, commitments, essentials, groceries, an optional school fee, a planned purchase, expected income, and a user-selected cushion. Expected income remains a separate forecast and never increases cleared funds. Moving a purchase changes its forecast date but does not delete the expense. State is stored only in browser `sessionStorage` for the current tab session.

## Guarded checks already retained

- Focused cashflow component/forecast tests: **9/9 passed** through `scripts/bhg-build.ps1`; reservation/run ID `cf25d9119ea74cc9bb9d67a54774d3cc9`.
- Commitments TypeScript no-emit check: **passed** through the shared build guard; reservation/run ID `f8a1c68967cf4b50995b970cc071c79e`.
- Commitments-only production Vite bundle: **passed** through the shared build guard; reservation/run ID `7accda981c3c4b8da8ce7b0c537bd0c8`.
- After the purchase-cushion wording correction, the focused test was rerun at 9/9. The earlier eight-test result predates that correction.

These are scoped local checks for this frontend slice. They do not qualify the full repository or packaged product.

## Visible Workbench review

The ordinary Commitments Workbench was reviewed in a Vite-only preview. The date control worked with keyboard navigation, a Monday payday scenario saved and reopened in the tab session, and reopening a saved baseline discarded an unsaved fee toggle. Synthetic scenarios exposed the weekend low point and separately described the amount below zero and the amount below the selected cushion. The purchase-delay scenario moved the outflow while preserving the 30-day closing total.

The Vite-only preview could not reach the local core API at `127.0.0.1:8787`, so this review does not establish embedded API behavior, authenticated owner behavior, durable state, packaged behavior, or restart recovery. The preview was stopped after review.

## Limits and next gate

- This is a manual synthetic scenario, not a bank feed, cash ledger, or financial recommendation.
- No Plaid, Chime, PayPal, or other provider account was linked or queried for this work.
- No real financial data was used or persisted. The preview's tab-session data is not encrypted or durable.
- No F01–F28 acceptance row changed; the ledger remains **0/28 accepted**, and P0 remains **50/50 `NOT_TESTED`**.
- Next product gate: repeat the ordinary journey through a matched embedded, owner-authenticated build only after its host, protected-storage, and same-user isolation prerequisites qualify.

## Empty first-read regression and fix

An independent browser check of the served Commitments bundle `index-EA8hdqsW.js` at `http://127.0.0.1:8787/commitments/?view=workbench&panel=connections` found that accepting the account-free sample and choosing **Show first read result** cleared the rendered app. The browser reported `TypeError: Invalid option : option` from `Intl.DateTimeFormat`: the timestamp formatter combined `dateStyle`/`timeStyle` with `timeZoneName`, an invalid option combination.

The candidate now formats the year, month, day, hour, minute, and time-zone name as separate fields, and invalid timestamps display as `unknown time`. A mounted synthetic component check now clicks through scope review, the empty first read, the next update, and the pending-to-posted correction, and confirms both source receipts remain present. The focused finance component suite passes 18/18.

The fixed candidate was rebuilt and is serving from `http://127.0.0.1:8787/commitments/?view=workbench&panel=connections`. Its JavaScript asset is `index-CRrrWQxP.js`, SHA-256 `651c7e7560a133ff270efd851090b26b1973de1139239240a00eaf406f52c6d3`; the page route and asset returned HTTP 200.

An independent browser retest of that served bundle reported the first-read screen remained visible with a timestamp. Two synthetic revisions showed Sunday lows of $30 and $28; deferring the purchase showed $90 and $88. The source application moved checking to $1,000 and then $998. Starting from $913.27, the reviewer changed the expected payday to November 21 and the expected amount to $521.43, paused, disconnected, and erased. Erase restored the original $913.27 balance while preserving both manual edits. No provider call or protected restart was involved.

The browser retest covers the served local candidate only. A later code review found two cashflow issues and both are fixed: pausing future reads now leaves the existing balance and manual-expectation actions usable from the retained snapshot, and a payday date on or before the plan start uses the full 30-day cleared forecast instead of an empty pre-payday window. A follow-up review corrected the purchase-move comparison for elapsed payday dates and disables that move when no future payday is available. The focused finance suite passes 19/19 after these corrections, and the current served bundle passed a targeted browser check of the corrected date labels, empty first read, $998 source correction, paused actions, past-payday 30-day low and breach date, and disabled purchase move. The current Commitments asset is `index-WcSYP3CA.js`, SHA-256 `92d6406e98dd2a5be61d2794128c02a30d74c4eade890c2c07d5fadc924ade3f`. The [Connections candidate review](../connections/2026-11-14-connections-candidate-review.md) records both current bundle hashes and the remaining installed/owner boundaries. The local runtime, installed product, owner authentication, protected storage, and durable recovery boundaries remain unqualified.
