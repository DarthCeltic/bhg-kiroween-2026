import { useEffect, useMemo, useState } from "react";
import {
  ADAPTIVE_BUDGET_HORIZON_DAYS,
  addISOCalendarDays,
  calculateAdaptiveBudgetForecast,
  formatAdaptiveBudgetMoney,
  initialAdaptiveBudgetPlan,
  isISOCalendarDate,
  parseAdaptiveBudgetMoney,
  readAdaptiveBudgetPlan,
  writeAdaptiveBudgetPlan,
  type AdaptiveBudgetForecast,
  type AdaptiveBudgetPlan,
} from "../../../shared/adaptive-budget-planning";
import {
  readSyntheticJudgeCase,
  SYNTHETIC_JUDGE_CASE_ID,
  SYNTHETIC_JUDGE_CASE_STORAGE_KEY,
} from "../../../shared/synthetic-judge-case";
import { buildSyntheticPaperlessV2, ORIGINAL_RATE_CENTS, syntheticPaperlessFixture } from "../SyntheticPaperlessPreview";
import { FinancialAccountActivityPanel } from "./FinancialAccountActivityPanel";
import "./adaptive-budget-planner.css";

type JudgeBudgetReference =
  | { status: "not-started" }
  | { status: "unavailable"; error: string }
  | { status: "available"; rateCents: number; amountCents: number; amended: boolean; v2Imported: boolean };

type StorageReader = Pick<Storage, "getItem">;

function canMovePurchaseToPayday(plan: AdaptiveBudgetPlan): boolean {
  const horizonEnd = addISOCalendarDays(plan.asOfDate, ADAPTIVE_BUDGET_HORIZON_DAYS);
  return plan.expectedIncomeDate > plan.asOfDate && plan.expectedIncomeDate <= horizonEnd && plan.expectedIncomeDate > plan.plannedPurchaseDate;
}

export function readBudgetLinkedJudgeCase(storage?: StorageReader): JudgeBudgetReference {
  try {
    if (!storage && typeof window === "undefined") return { status: "not-started" };
    const reader = storage ?? window.localStorage;
    if (reader.getItem(SYNTHETIC_JUDGE_CASE_STORAGE_KEY) === null) return { status: "not-started" };
    const saved = readSyntheticJudgeCase(reader);
    const rateCents = saved.commitments.proposedRateCents;
    return {
      status: "available",
      rateCents,
      amountCents: buildSyntheticPaperlessV2(rateCents).totalCents,
      amended: rateCents !== ORIGINAL_RATE_CENTS,
      v2Imported: saved.commitments.importedVersions.includes("v2"),
    };
  } catch (cause) {
    return { status: "unavailable", error: cause instanceof Error ? cause.message : "The shared synthetic case could not be read." };
  }
}

export function syntheticJudgeCaseHref(pathname: string): string {
  const safePath = pathname.startsWith("/") && !pathname.startsWith("//") && !/[?#]/u.test(pathname)
    ? pathname
    : "/commitments/";
  const query = new URLSearchParams({
    view: "workbench",
    mode: "synthetic-preview",
    demo: "documents-watch",
    case_id: SYNTHETIC_JUDGE_CASE_ID,
  });
  return `${safePath}?${query.toString()}`;
}

function loadInitialPlan(): { plan: AdaptiveBudgetPlan; saved: boolean; error: string } {
  if (typeof window === "undefined") return { plan: initialAdaptiveBudgetPlan(), saved: false, error: "" };
  try {
    const plan = readAdaptiveBudgetPlan();
    if (!plan) return { plan: initialAdaptiveBudgetPlan(), saved: false, error: "" };
    if (plan.delayPlannedPurchase && !canMovePurchaseToPayday(plan)) {
      return {
        plan: { ...plan, delayPlannedPurchase: false },
        saved: false,
        error: "The saved purchase move is unavailable in this 30-day view, so it was cleared. Review and save the updated scenario.",
      };
    }
    return { plan, saved: true, error: "" };
  } catch (cause) {
    return {
      plan: initialAdaptiveBudgetPlan(),
      saved: false,
      error: cause instanceof Error ? cause.message : "The tab-session plan could not be read.",
    };
  }
}

function displayDate(value: string): string {
  if (!isISOCalendarDate(value)) return value;
  return new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric", year: "numeric", timeZone: "UTC" })
    .format(new Date(`${value}T00:00:00.000Z`));
}

function MoneyInput({
  label,
  cents,
  onChange,
}: {
  label: string;
  cents: number;
  onChange: (next: number) => void;
}) {
  const [value, setValue] = useState((cents / 100).toFixed(2));
  const [invalid, setInvalid] = useState(false);
  useEffect(() => setValue((cents / 100).toFixed(2)), [cents]);
  return (
    <label className="wb-field adaptive-budget-field">
      <span>{label}</span>
      <span className="adaptive-budget-money-input"><span aria-hidden="true">$</span>
        <input
          type="text"
          inputMode="decimal"
          autoComplete="off"
          value={value}
          aria-invalid={invalid}
          onChange={(event) => { setValue(event.currentTarget.value); setInvalid(false); }}
          onBlur={() => {
            const parsed = parseAdaptiveBudgetMoney(value);
            if (parsed === null) {
              setInvalid(true);
              setValue((cents / 100).toFixed(2));
              return;
            }
            setInvalid(false);
            setValue((parsed / 100).toFixed(2));
            if (parsed !== cents) onChange(parsed);
          }}
        />
      </span>
      {invalid && <small role="alert">Enter a positive dollar amount with no more than two decimal places.</small>}
    </label>
  );
}

function DateInput({ label, value, onChange }: { label: string; value: string; onChange: (next: string) => void }) {
  const [draft, setDraft] = useState(value);
  const [invalid, setInvalid] = useState(false);
  useEffect(() => setDraft(value), [value]);
  return (
    <label className="wb-field adaptive-budget-field">
      <span>{label}</span>
      <input
        type="date"
        value={draft}
        aria-invalid={invalid}
        onChange={(event) => {
          const next = event.currentTarget.value;
          setDraft(next);
          setInvalid(false);
          if (isISOCalendarDate(next)) onChange(next);
        }}
        onBlur={() => {
          if (isISOCalendarDate(draft)) return;
          setInvalid(true);
          setDraft(value);
        }}
      />
      {invalid && <small role="alert">Choose a valid calendar date.</small>}
    </label>
  );
}

export function AdaptiveBudgetForecastSummary({ title, forecast, cushionCents }: { title: string; forecast: AdaptiveBudgetForecast; cushionCents: number }) {
  const isNotUpcoming = forecast.paydayWindowStatus === "not-upcoming";
  const hasPrePaydayWindow = forecast.paydayWindowStatus === "within-horizon";
  const low = isNotUpcoming ? forecast.lowConfirmedCents : forecast.lowBeforePaydayCents;
  const lowDate = isNotUpcoming ? forecast.lowConfirmedDate : forecast.lowBeforePaydayDate;
  const firstTroubleDate = isNotUpcoming ? forecast.firstTroubleDate : forecast.firstTroubleBeforePaydayDate;
  const distance = low - cushionCents;
  const breached = distance < 0;
  const lowLabel = hasPrePaydayWindow ? "Lowest balance before payday" : "Lowest balance in this 30-day view";
  const lowDayLabel = hasPrePaydayWindow ? "Lowest day before payday" : "Lowest day in this 30-day view";
  const cushionGapLabel = hasPrePaydayWindow ? "Cushion gap before payday" : "Cushion gap in this 30-day view";
  const cashPositionLabel = hasPrePaydayWindow ? "Cash position before payday" : "Cash position in this 30-day view";
  const firstTroubleLabel = hasPrePaydayWindow ? "First date below cushion before payday" : "First date below cushion in this 30-day view";
  return (
    <article className={`adaptive-budget-outcome${breached ? " is-below" : ""}`}>
      <h3>{title}</h3>
      <dl>
        <div><dt>{lowLabel}</dt><dd>{formatAdaptiveBudgetMoney(low)}</dd></div>
        <div><dt>{lowDayLabel}</dt><dd>{displayDate(lowDate)}</dd></div>
        <div><dt>{cushionGapLabel}</dt><dd>{formatAdaptiveBudgetMoney(Math.abs(distance))} {distance >= 0 ? "above" : "below"}</dd></div>
        <div><dt>{cashPositionLabel}</dt><dd>{low < 0 ? `${formatAdaptiveBudgetMoney(Math.abs(low))} below zero` : `${formatAdaptiveBudgetMoney(low)} above zero`}</dd></div>
        <div><dt>{firstTroubleLabel}</dt><dd>{firstTroubleDate ? displayDate(firstTroubleDate) : hasPrePaydayWindow ? "None before payday" : "None in this 30-day view"}</dd></div>
        <div><dt>30-day end · cleared only</dt><dd>{formatAdaptiveBudgetMoney(forecast.endConfirmedCents)}</dd></div>
        <div><dt>30-day end · if payday arrives</dt><dd>{formatAdaptiveBudgetMoney(forecast.endWithExpectedCents)}</dd></div>
        <div><dt>Lowest 30-day balance if payday arrives</dt><dd>{formatAdaptiveBudgetMoney(forecast.lowWithExpectedCents)} · {displayDate(forecast.lowWithExpectedDate)}</dd></div>
      </dl>
      {forecast.expectedIncomeCents > 0 && <p className="adaptive-budget-expected-note">The expected payday amount appears only in the 30-day expected-income lines. It does not change current cleared money or this before-payday view.</p>}
      {forecast.paydayWindowStatus !== "within-horizon" && <p className="adaptive-budget-boundary-note" role="note">{forecast.paydayWindowStatus === "not-upcoming"
        ? "The payday date is on or before the plan start, so its expected amount is not included. This is a 30-day view, not a future pre-payday comparison; move payday later to see that window."
        : "The payday date is beyond the 30-day horizon, so its expected amount is not included. These low and trouble values cover only the next 30 days, and later expenses are not included."}</p>}
    </article>
  );
}

export function describeAdaptiveBudgetCashPosition(balanceCents: number, cushionCents: number): string {
  const atOrAboveZero = balanceCents === 0
    ? `${formatAdaptiveBudgetMoney(0)} at zero`
    : `${formatAdaptiveBudgetMoney(balanceCents)} above zero`;
  if (balanceCents < 0) {
    return `${formatAdaptiveBudgetMoney(Math.abs(balanceCents))} below zero and ${formatAdaptiveBudgetMoney(cushionCents - balanceCents)} below the cushion`;
  }
  const cushionDelta = balanceCents - cushionCents;
  if (cushionDelta < 0) {
    return `${atOrAboveZero} and ${formatAdaptiveBudgetMoney(Math.abs(cushionDelta))} below the cushion`;
  }
  if (cushionDelta === 0) {
    return `${atOrAboveZero} and at the cushion`;
  }
  return `${atOrAboveZero} and ${formatAdaptiveBudgetMoney(cushionDelta)} above the cushion`;
}

export function AdaptiveBudgetPlannerPanel({ onOpenConnections }: { onOpenConnections?: () => void } = {}) {
  const [loaded] = useState(loadInitialPlan);
  const [plan, setPlan] = useState(loaded.plan);
  const [saved, setSaved] = useState(loaded.saved);
  const [message, setMessage] = useState(loaded.error);
  const [judgeCase, setJudgeCase] = useState<JudgeBudgetReference>(() => readBudgetLinkedJudgeCase());
  const baseline = useMemo(() => calculateAdaptiveBudgetForecast(plan, { schoolFeeIncluded: false, delayPlannedPurchase: false }), [plan]);
  const current = useMemo(() => calculateAdaptiveBudgetForecast(plan, { delayPlannedPurchase: canMovePurchaseToPayday(plan) && plan.delayPlannedPurchase }), [plan]);
  const immediatePurchase = useMemo(() => calculateAdaptiveBudgetForecast(plan, { delayPlannedPurchase: false }), [plan]);
  const purchaseMoveAvailable = canMovePurchaseToPayday(plan);
  const paydayPurchase = useMemo(() => calculateAdaptiveBudgetForecast(plan, { delayPlannedPurchase: purchaseMoveAvailable }), [plan, purchaseMoveAvailable]);

  useEffect(() => {
    const refresh = () => setJudgeCase(readBudgetLinkedJudgeCase());
    window.addEventListener("storage", refresh);
    window.addEventListener("focus", refresh);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      window.removeEventListener("storage", refresh);
      window.removeEventListener("focus", refresh);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, []);

  const update = <K extends keyof AdaptiveBudgetPlan>(key: K, value: AdaptiveBudgetPlan[K]) => {
    setPlan((currentPlan) => {
      const nextPlan: AdaptiveBudgetPlan = { ...currentPlan, [key]: value };
      if (nextPlan.delayPlannedPurchase && !canMovePurchaseToPayday(nextPlan)) nextPlan.delayPlannedPurchase = false;
      return nextPlan;
    });
    setSaved(false);
    setMessage("");
  };

  const applySourceProjection = (nextPlan: AdaptiveBudgetPlan) => {
    setPlan(nextPlan);
    setSaved(false);
    setMessage("");
  };

  const savePlan = () => {
    try {
      writeAdaptiveBudgetPlan(plan);
      setSaved(true);
      setMessage("Plan saved in this browser tab's session storage. Reloading this tab can reopen it; closing the tab clears it.");
    } catch (cause) {
      setSaved(false);
      setMessage(cause instanceof Error ? cause.message : "The tab-session plan could not be saved.");
    }
  };

  const reopenPlan = () => {
    try {
      const reopened = readAdaptiveBudgetPlan();
      if (!reopened) {
        setSaved(false);
        setMessage("There is no saved plan in this tab's session storage yet.");
        return;
      }
      setPlan(reopened);
      setSaved(true);
      setMessage("Reopened the saved synthetic plan from this tab's session storage.");
    } catch (cause) {
      setMessage(cause instanceof Error ? cause.message : "The saved plan could not be reopened.");
    }
  };

  const caseLink = typeof window === "undefined" ? syntheticJudgeCaseHref("/commitments/") : syntheticJudgeCaseHref(window.location.pathname);
  const change = current.endWithExpectedCents - baseline.endWithExpectedCents;
  const postponementGain = paydayPurchase.lowBeforePaydayCents - immediatePurchase.lowBeforePaydayCents;
  const purchaseMoveUnavailableReason = current.paydayWindowStatus === "not-upcoming"
    ? "There is no future payday in this plan. Choose a date after the plan start to compare a purchase move."
    : current.paydayWindowStatus === "beyond-horizon"
      ? "Payday is beyond this 30-day view. Move it inside the window to compare a purchase move."
      : "Payday is not later than the planned purchase, so there is no later purchase move to compare.";

  return (
    <section className="wb-card adaptive-budget" aria-labelledby="adaptive-budget-title" id="money-forecast">
      <header className="adaptive-budget-header">
        <div>
          <p className="wb-overline">PERSONAL FINANCE · MANUAL SCENARIO</p>
          <h2 id="adaptive-budget-title">See what the next month can carry.</h2>
          <p>Start from cleared money, set due dates, and test one change before it becomes a surprise.</p>
        </div>
        <div className="adaptive-budget-header-actions">
          <span className={`adaptive-budget-save-state${saved ? " is-saved" : ""}`} role="status">{saved ? "SAVED · THIS TAB" : "UNSAVED SCENARIO"}</span>
          {onOpenConnections && <button type="button" className="wb-button secondary" onClick={onOpenConnections}>Connections</button>}
        </div>
      </header>

      <p className="adaptive-budget-boundary" role="note">
        Synthetic sample only. No account or provider is connected. This preview saves only to unencrypted browser <code>sessionStorage</code>: reloading this tab can reopen the plan, but closing the tab clears it. Installed BHG storage is not qualified for personal finance data; do not enter real financial details here.
      </p>

      <div className="adaptive-budget-topline" aria-label="Current planning totals">
        <div><span>Cleared now</span><strong>{formatAdaptiveBudgetMoney(plan.clearedBalanceCents)}</strong><small>Available at {displayDate(plan.asOfDate)}</small></div>
        <div><span>Protected cushion</span><strong>{formatAdaptiveBudgetMoney(plan.cushionCents)}</strong><small>Keep above this amount</small></div>
        <div><span>Expected payday</span><strong>{formatAdaptiveBudgetMoney(plan.expectedIncomeCents)}</strong><small>{plan.expectedIncomeCents > 0 ? `Unconfirmed · ${displayDate(plan.expectedIncomeDate)}` : "Unconfirmed · not cleared"}</small></div>
      </div>

      <div className="adaptive-budget-columns">
        <section className="adaptive-budget-inputs" aria-labelledby="adaptive-budget-inputs-title">
          <div className="adaptive-budget-subhead"><span className="wb-overline">EDIT THE PLAN</span><h3 id="adaptive-budget-inputs-title">Money and timing</h3></div>
          <div className="adaptive-budget-field-grid">
            <DateInput label="Plan starts" value={plan.asOfDate} onChange={(value) => update("asOfDate", value)} />
            <MoneyInput label="Cleared checking" cents={plan.clearedBalanceCents} onChange={(value) => update("clearedBalanceCents", value)} />
            <MoneyInput label="Committed bills" cents={plan.committedCents} onChange={(value) => update("committedCents", value)} />
            <DateInput label="Bills due" value={plan.committedDate} onChange={(value) => update("committedDate", value)} />
            <MoneyInput label="Essentials" cents={plan.essentialsCents} onChange={(value) => update("essentialsCents", value)} />
            <DateInput label="Essentials date" value={plan.essentialsDate} onChange={(value) => update("essentialsDate", value)} />
            <MoneyInput label="Weekend groceries" cents={plan.groceriesCents} onChange={(value) => update("groceriesCents", value)} />
            <DateInput label="Groceries date" value={plan.groceriesDate} onChange={(value) => update("groceriesDate", value)} />
            <MoneyInput label="Planned optional purchase" cents={plan.plannedPurchaseCents} onChange={(value) => update("plannedPurchaseCents", value)} />
            <DateInput label="Purchase date" value={plan.plannedPurchaseDate} onChange={(value) => update("plannedPurchaseDate", value)} />
            <MoneyInput label="Expected payday amount" cents={plan.expectedIncomeCents} onChange={(value) => update("expectedIncomeCents", value)} />
            <DateInput label="Expected payday date" value={plan.expectedIncomeDate} onChange={(value) => update("expectedIncomeDate", value)} />
            <MoneyInput label="Cushion to protect" cents={plan.cushionCents} onChange={(value) => update("cushionCents", value)} />
            <span className="adaptive-budget-field-spacer" aria-hidden="true" />
          </div>

          <div className="adaptive-budget-scenarios">
            <span className="wb-overline">TRY A CHANGE</span>
            <label className="adaptive-budget-toggle">
              <input type="checkbox" checked={plan.schoolFeeIncluded} onChange={(event) => update("schoolFeeIncluded", event.currentTarget.checked)} />
              <span><strong>Add the school fee</strong><small>{formatAdaptiveBudgetMoney(plan.schoolFeeCents)} · due {displayDate(plan.schoolFeeDate)}</small></span>
            </label>
            <div className="adaptive-budget-field-grid adaptive-budget-fee-fields">
              <MoneyInput label="School fee amount" cents={plan.schoolFeeCents} onChange={(value) => update("schoolFeeCents", value)} />
              <DateInput label="School fee due" value={plan.schoolFeeDate} onChange={(value) => update("schoolFeeDate", value)} />
            </div>
            <label className="adaptive-budget-toggle">
              <input type="checkbox" checked={purchaseMoveAvailable && plan.delayPlannedPurchase} disabled={!purchaseMoveAvailable} onChange={(event) => update("delayPlannedPurchase", event.currentTarget.checked)} />
              <span><strong>Move the planned purchase to payday</strong><small>{purchaseMoveAvailable ? `Move ${formatAdaptiveBudgetMoney(plan.plannedPurchaseCents)} from ${displayDate(plan.plannedPurchaseDate)} to ${displayDate(paydayPurchase.plannedPurchaseForecastDate)}; a purchase already scheduled later stays on its later date.` : purchaseMoveUnavailableReason}</small></span>
            </label>
          </div>

          <div className="adaptive-budget-actions">
            <button className="wb-button primary" type="button" onClick={savePlan}>Save this tab-session plan</button>
            <button className="wb-button secondary" type="button" onClick={reopenPlan}>Reopen saved plan</button>
          </div>
          {message && <p className={`adaptive-budget-message${message.includes("could not") || message.includes("unreadable") ? " is-error" : ""}`} role={message.includes("could not") || message.includes("unreadable") ? "alert" : "status"}>{message}</p>}
        </section>

        <section className="adaptive-budget-results" aria-labelledby="adaptive-budget-results-title">
          <div className="adaptive-budget-subhead"><span className="wb-overline">30-DAY VIEW · USD</span><h3 id="adaptive-budget-results-title">What changes</h3></div>
          <p className="adaptive-budget-change">The selected scenario changes the 30-day cleared end balance by <strong>{change >= 0 ? "+" : "−"}{formatAdaptiveBudgetMoney(Math.abs(change))}</strong> from the starting plan. The possible payday deposit remains conditional and appears separately.</p>
          <div className="adaptive-budget-forecast-grid">
            <AdaptiveBudgetForecastSummary title="Starting plan" forecast={baseline} cushionCents={plan.cushionCents} />
            <AdaptiveBudgetForecastSummary title="Selected scenario" forecast={current} cushionCents={plan.cushionCents} />
          </div>
          {purchaseMoveAvailable ? <>
            <div className={`adaptive-budget-alternative${paydayPurchase.lowBeforePaydayCents < 0 ? " is-below-zero" : ""}`}>
              <span className="wb-overline">PURCHASE-TIMING ALTERNATIVE</span>
              <p>Moving {formatAdaptiveBudgetMoney(plan.plannedPurchaseCents)} from {displayDate(plan.plannedPurchaseDate)} to {displayDate(paydayPurchase.plannedPurchaseForecastDate)} improves the pre-payday low by <strong>{formatAdaptiveBudgetMoney(postponementGain)}</strong>: {formatAdaptiveBudgetMoney(immediatePurchase.lowBeforePaydayCents)} becomes {formatAdaptiveBudgetMoney(paydayPurchase.lowBeforePaydayCents)}.</p>
              <p>With this alternative, the lowest pre-payday cash is {describeAdaptiveBudgetCashPosition(paydayPurchase.lowBeforePaydayCents, plan.cushionCents)}.</p>
            </div>
            <p className="adaptive-budget-rule">For this preview, an optional purchase moved onto payday is placed after that expected deposit. The payday date is editable; the deposit remains unconfirmed until it clears.</p>
          </> : <div className="adaptive-budget-alternative" role="note">
            <span className="wb-overline">PURCHASE-TIMING ALTERNATIVE UNAVAILABLE</span>
            <p>{purchaseMoveUnavailableReason} The expense remains on its scheduled date.</p>
          </div>}
          <div className="adaptive-budget-linked-case" aria-live="polite">
            <div><span className="wb-overline">LINKED AMENDED CASE</span><h3>Draft value from the shared source</h3></div>
            {judgeCase.status === "not-started" && <p>No amended rate is saved in this browser profile yet. Open the existing synthetic case, change its rate, then return here.</p>}
            {judgeCase.status === "unavailable" && <p className="adaptive-budget-message is-error" role="alert">{judgeCase.error} The saved case was left untouched.</p>}
            {judgeCase.status === "available" && (judgeCase.amended ? (
              <>
                <p>Four hours at {formatAdaptiveBudgetMoney(judgeCase.rateCents)} per hour gives an <strong>expected draft amount of {formatAdaptiveBudgetMoney(judgeCase.amountCents)}</strong>{judgeCase.v2Imported ? " from the imported V2 amendment" : " from the proposed V2 amendment"}. This is not an issued invoice or cleared money.</p>
                <dl>
                  <div><dt>Case</dt><dd><code>{SYNTHETIC_JUDGE_CASE_ID}</code></dd></div>
                  <div><dt>Source</dt><dd><code>fixture://paperless/{syntheticPaperlessFixture.documentID}/v2</code></dd></div>
                  <div><dt>Cleared-funds contribution</dt><dd>{formatAdaptiveBudgetMoney(0)}</dd></div>
                </dl>
              </>
            ) : <p>The fixed case is saved at its original rate. Change the rate in that case to see its computed expected draft value here. No case amount is added to cleared funds.</p>)}
            <a className="wb-button secondary" href={caseLink}>{judgeCase.status === "not-started" ? "Open the existing amended-rate case" : "Open this case and source"}</a>
          </div>
        </section>
      </div>
      <FinancialAccountActivityPanel plan={plan} onPlanChange={applySourceProjection} />
      <p className="adaptive-budget-footer">Forecast is a simple dated scenario, not advice or an account balance read. Expected amounts remain conditional; transfers, pending deposits, and invoice drafts do not count as cleared funds.</p>
    </section>
  );
}

export default AdaptiveBudgetPlannerPanel;
