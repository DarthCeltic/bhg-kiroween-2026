# Adaptive cashflow planning

## Purpose and scope

Deliver a normal Commitments Workbench path for a person to sketch cleared money, dated expenses, expected income, and a protected cushion, then compare editable 30-day scenarios. This is a manual synthetic preview while protected owner storage is unqualified. It must not imply account access, payment authority, financial advice, or durable private storage.

## Requirements

1. The ordinary Workbench home shall show the cashflow planner without requiring a special URL or a connected service.
2. The owner shall be able to edit the start date, cleared starting balance, committed bills and date, essentials and date, weekend groceries and date, planned optional purchase and date, expected payday amount and date, and cushion. Values use USD integer cents and calendar dates.
3. Expected payday money shall remain separate from cleared money. The planner shall show the lowest cash balance before the next payday, the lowest date, the first cushion-trouble date, the gap above or below the cushion, and the gap below zero when applicable. A deposit after an expense shall not hide the earlier shortfall.
4. The owner shall be able to add or remove an editable school-fee scenario and move the optional purchase onto payday. A postponed purchase shall retain its amount and appear at the new payday date in both the pre-payday and 30-day calculations; it shall not be removed from the forecast. The selected scenario shall show its timing effect next to the starting plan.
5. If the saved payday is on/before the plan start or beyond the 30-day horizon, the planner shall label that boundary and disclose that the expected amount is excluded. Moving a purchase to payday shall never advance an already later purchase date.
6. For the fixed `northstar-workshop-001` judge case, when the saved hourly rate differs from its original rate, the planner shall derive the four-hour expected draft amount from the existing synthetic amendment calculation, identify the case and V2 source reference, label it expected/draft, count `$0.00` toward cleared funds, and link to that same case. It shall not create a second hard-coded invoice amount.
7. The planner shall read the judge case without mutating it. It shall validate the existing fixed case schema, leave malformed storage untouched, refresh when the shared case changes in another tab or when the planner regains focus, and state when no case exists or it is unavailable.
8. A saved planner scenario shall use browser `sessionStorage` only. Saving and reopening in the same tab and reload recovery may be demonstrated. The UI shall state that the storage is unencrypted and tab-scoped, closing the tab clears it, and installed protected storage is not qualified. Real financial details shall not be entered.
9. The planner shall make no provider, model, connector, private-data API, or execution request. It shall not treat pending deposits, internal transfers, or draft invoices as cleared funds.
10. Strict schema validation shall reject unknown fields, invalid ISO dates, negative/out-of-range amounts, malformed JSON, and invalid scenario values without replacing the stored item.
11. The user-visible view shall work at narrow widths, expose labels and status to assistive technology, and make the next scenario action clear.

## Acceptance examples

- In a synthetic week, `$900.00` clears now; `$620.00` is due Tuesday, `$160.00` Wednesday, the `$55.00` school fee and `$40.00` optional purchase Thursday, with a `$50.00` cushion. Before a Friday payday, the baseline low is `$80.00` (`$30.00` above cushion); adding the school fee lowers it to `$25.00` (`$25.00` below cushion but still above zero).
- Moving the `$40.00` purchase to Friday payday raises the before-payday low from `$25.00` to `$65.00`, `$15.00` above cushion. The purchase remains dated on payday in the 30-day forecast.
- If payday moves to Monday and `$80.00` groceries are due Saturday, the low becomes `-$55.00` on Saturday. Moving the purchase to Monday improves that low by `$40.00` to `-$15.00`; this remains `$15.00` below zero and `$65.00` below the cushion.
- A payday date change inside the 30-day horizon leaves the same end total when amounts and outflows do not change, but changes the dated low and trouble date. Expected pay remains unconfirmed and never changes the before-payday cleared path.
- If the existing synthetic amended rate changes to `$90.00/hour`, the planner displays `$360.00` as an expected draft amount tied to `northstar-workshop-001` and `fixture://paperless/paperless-synthetic-contractor-agreement/v2`; its cleared-funds contribution remains `$0.00`.

## Explicit non-goals

No bank/account connection, categorization of real transactions, payment send/record, provider call, credit/solvency advice, durable personal-finance record, transfer reconciliation, household sharing, notification, or financial guarantee is authorized by this preview.
