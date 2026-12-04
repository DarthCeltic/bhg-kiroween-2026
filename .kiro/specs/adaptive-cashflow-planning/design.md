# Adaptive cashflow planning design

## User path

The planner appears directly below the ordinary Commitments Workbench introduction, including when private service APIs remain locked. It opens on a fabricated USD sample with controls for editable amounts and dates, a starting-plan/selected-scenario comparison, a separate expected-payday line, an editable weekend-groceries outflow, and an existing-case reference. Saving is explicit; reopening reads the saved scenario in the same browser tab.

## Data and arithmetic

`apps/shared/adaptive-budget-planning.ts` owns the exact version-1 plan schema and pure date/currency/forecast functions. Monetary inputs are bounded nonnegative integers in cents. The 30-day forecast groups dated outflows and expected inflows by ISO calendar day and returns the closing totals both without and with expected pay. It separately tracks the cleared-money path strictly before the editable next-payday date, including the lowest day, first cushion-trouble date, cushion gap, and below-zero gap. It returns an explicit payday-window state (`not-upcoming`, `within-horizon`, or `beyond-horizon`); only an in-window future deposit is included. The UI labels the other cases so a 30-day result cannot be mistaken for a complete pre-payday path. This keeps an expected deposit from masking an earlier expense.

The baseline calculation disables the optional school fee and purchase delay. The selected calculation uses the owner's choices. Both are recomputed from the same editable plan fields. A purchase moved to payday keeps its original amount. Its forecast date is the later of its existing date and the selected payday; the preview never advances a later purchase. If it moves onto payday, the preview places it after the expected deposit for that date and discloses the assumption. The owner can therefore see what postponement buys while weekend costs remain in the schedule. No invoice amount is stored in the budget model.

The cross-app card reads the existing validated browser-profile judge record using `readSyntheticJudgeCase`, and computes the source amount using `buildSyntheticPaperlessV2(rate).totalCents`. The only amount source is the amended hourly rate and the existing four-hour sample. The card identifies the fixed case ID and existing V2 source reference, links back to the Commitments judge journey, and explicitly assigns zero cleared-funds impact. It does not write the case or consume this expected amount as income.

## Storage and trust boundary

The plan is stored under a versioned key in browser `sessionStorage`; the separate judge case stays in its established `localStorage` key. Reads and writes validate exact keys. Invalid saved JSON is left untouched and reported; the component falls back to a fresh synthetic sample rather than repairing storage silently. Storage errors fail visibly.

This is unencrypted browser session state. It normally survives reloads and same-tab navigation but ends when its tab session ends. It does not demonstrate protected installed persistence. No private BHG API, model, connector, provider, or execution service is called. The UI says synthetic data only and warns against real financial details.

## Interface and implementation

`AdaptiveBudgetPlannerPanel` is mounted in ordinary `Workbench.tsx`; it owns local editing, save/reopen controls, and a read-only case reference. It listens for storage events, focus, and visibility changes to refresh the shared case after editing elsewhere. Scoped CSS keeps this experience responsive and visually separate from the long Workbench stylesheet.

Focused Node/Vite tests cover exact cents and weekdays for the `$900/$620/$160/$55/$40/$80/$50` case, payday moved Friday to Monday, pre-payday low/date and below-zero gaps, an amount-preserving purchase move, expected-income separation, exact-schema rejection, tab-session save/reopen, case-derived draft amount, case-link identity, and rendered disclosures.

## Deferred dependencies

Real personal finance data remains blocked until the qualified protected storage, package/broker same-user isolation, OS-backed owner verification, backup/restore, redaction, deletion, and installed acceptance gates close. Provider account integrations require their own scopes, authority checks, execution boundary, and consent. A tab-session demo does not qualify any of these dependencies.
