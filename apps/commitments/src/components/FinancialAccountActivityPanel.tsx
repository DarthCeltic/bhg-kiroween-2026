import { useState } from "react";
import {
  acceptSyntheticFinancialActivityScope,
  applyFinancialBalanceToPlan,
  applySyntheticExpectedDepositToPlan,
  applySyntheticFinancialActivityCorrection,
  calculateSyntheticBankScenario,
  cancelFinancialActivityScope,
  disconnectFinancialActivity,
  eraseFinancialActivity,
  eraseFinancialActivityFromPlan,
  FINANCIAL_ACTIVITY_SAMPLE_SCOPE,
  initialFinancialActivityDemoState,
  loadNextSyntheticFinancialActivityUpdate,
  pauseFinancialActivity,
  resumeFinancialActivity,
  reviewFinancialActivityScope,
  showSyntheticFirstSyncEmpty,
  SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT,
  SYNTHETIC_FINANCIAL_ACTIVITY_CORRECTION,
  type FinancialActivityBudgetBinding,
  type FinancialActivitySnapshot,
  type FinancialActivityDemoState,
} from "../../../shared/financial-account-activity-demo";
import { formatAdaptiveBudgetMoney, readAdaptiveBudgetPlan, writeAdaptiveBudgetPlan, type AdaptiveBudgetPlan } from "../../../shared/adaptive-budget-planning";
import "./financial-account-activity.css";

function statusLabel(status: FinancialActivityDemoState["status"]): string {
  switch (status) {
    case "idle": return "No account connected";
    case "scope-review": return "Review scope";
    case "first-sync-pending": return "Waiting for first data";
    case "first-sync-empty": return "First read returned no records";
    case "ready": return "Synthetic sample loaded";
    case "paused": return "BHG sample reads paused";
    case "disconnected": return "Sample disconnected";
  }
}

export function formatFinancialActivityTimestamp(value: string): string {
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return "unknown time";
  return new Intl.DateTimeFormat("en-US", {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
    timeZoneName: "short",
  }).format(date);
}

function scenarioAmount(snapshot: FinancialActivitySnapshot, delayPurchase: boolean): string {
  return formatAdaptiveBudgetMoney(calculateSyntheticBankScenario(snapshot, delayPurchase).lowBeforePaydayCents);
}

export function FinancialAccountActivityPanel({
  plan,
  onPlanChange,
}: {
  plan: AdaptiveBudgetPlan;
  onPlanChange: (plan: AdaptiveBudgetPlan) => void;
}) {
  const [demo, setDemo] = useState(initialFinancialActivityDemoState);
  const [binding, setBinding] = useState<FinancialActivityBudgetBinding | null>(null);
  const [delayPurchase, setDelayPurchase] = useState(false);
  const [balanceBasis, setBalanceBasis] = useState<"available" | "current">("available");
  const [notice, setNotice] = useState("");
  const snapshot = demo.snapshot;
  const initialSnapshot = demo.history[0] ?? (snapshot?.version === "corrected" ? SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT : snapshot);

  function applyBalance() {
    if (!snapshot || (demo.status !== "ready" && demo.status !== "paused")) return;
    const result = applyFinancialBalanceToPlan(plan, snapshot, balanceBasis, binding);
    setBinding(result.binding);
    onPlanChange(result.plan);
    setNotice(`Applied the synthetic ${balanceBasis} balance to this plan. The original source and receipt remain in this page.`);
  }

  function applyManualDeposit() {
    if (!snapshot || (demo.status !== "ready" && demo.status !== "paused")) return;
    const result = applySyntheticExpectedDepositToPlan(plan, snapshot, binding);
    setBinding(result.binding);
    onPlanChange(result.plan);
    setNotice("Added the example's manually expected $600 deposit to this plan. It is an unconfirmed assumption, not a provider transaction or cleared money.");
  }

  function eraseCopies() {
    const reverted = eraseFinancialActivityFromPlan(plan, binding);
    onPlanChange(reverted.plan);
    let savedPlanNotice = "";
    try {
      const savedPlan = readAdaptiveBudgetPlan();
      if (savedPlan) {
        const savedRevert = eraseFinancialActivityFromPlan(savedPlan, binding);
        if (savedRevert.restoredFields.length > 0) {
          writeAdaptiveBudgetPlan(savedRevert.plan);
          savedPlanNotice = " The saved tab-session plan was also checked and updated for fields still owned by this source.";
        }
      }
    } catch {
      savedPlanNotice = " The saved tab-session plan could not be checked, so it was left untouched; reopen and review it before another use.";
    }
    setBinding(null);
    setDemo(eraseFinancialActivity(demo));
    const restorationNotice = reverted.restoredFields.length > 0
      ? ` Restored source-owned fields: ${reverted.restoredFields.join(", ")}.`
      : " No source-owned plan fields needed restoration.";
    const userEditNotice = reverted.preservedUserChanges.length > 0
      ? ` Kept your changed fields: ${reverted.preservedUserChanges.join(", ")}.`
      : "";
    setNotice(`Erased the sample's current-page source and receipts.${restorationNotice}${userEditNotice}${savedPlanNotice}`);
  }

  function loadInitialUpdate() {
    setDemo(loadNextSyntheticFinancialActivityUpdate(demo));
    setNotice("Loaded one synthetic account observation. No provider was contacted.");
  }

  function loadCorrection() {
    setDemo(applySyntheticFinancialActivityCorrection(demo));
    setNotice("Applied the complete two-page synthetic correction. The earlier observation and its receipt remain visible.");
  }

  return (
    <section className="finance-activity" aria-labelledby="finance-activity-title" id="finance-account-source">
      <header className="finance-activity-header">
        <div>
          <p className="wb-overline">SOURCE REVIEW · BANK-SHAPED SAMPLE</p>
          <h3 id="finance-activity-title">Add a source to this plan</h3>
          <p>Review one synthetic account, compare its dated evidence, then choose whether to use a balance in the cashflow plan.</p>
        </div>
        <span className={`finance-activity-status is-${demo.status}`} role="status">{statusLabel(demo.status)}</span>
      </header>

      <p className="finance-activity-boundary" role="note">No bank or Plaid account is connected. This is a fixed synthetic example in current page memory. No credentials are requested or retained, no provider is called, and no action sends money.</p>

      {(demo.status === "idle" || demo.status === "disconnected") && <div className="finance-activity-empty">
        <p>{demo.status === "disconnected" ? "This sample is disconnected. Its current-page evidence remains until you erase it; reconnecting requires a fresh scope review." : "Start with the account-free sample or keep entering balances and dates manually in the plan."}</p>
        <button type="button" className="wb-button secondary" onClick={() => { setNotice(""); setDemo(reviewFinancialActivityScope(demo)); }}>Review sample account scope</button>
      </div>}

      {demo.status === "scope-review" && <div className="finance-activity-scope">
        <div><strong>Before using the sample</strong><p>This review is for a synthetic source only. Accepting it loads a named empty first read; a separate action loads the account update.</p></div>
        <dl>
          <div><dt>Source</dt><dd>{FINANCIAL_ACTIVITY_SAMPLE_SCOPE.institution} · {FINANCIAL_ACTIVITY_SAMPLE_SCOPE.account}</dd></div>
          <div><dt>Products</dt><dd>{FINANCIAL_ACTIVITY_SAMPLE_SCOPE.products.join(" and ")}</dd></div>
          <div><dt>History</dt><dd>{FINANCIAL_ACTIVITY_SAMPLE_SCOPE.historyDays} days in the sample</dd></div>
          <div><dt>Purpose</dt><dd>{FINANCIAL_ACTIVITY_SAMPLE_SCOPE.purpose}</dd></div>
          <div><dt>Recipient and lifetime</dt><dd>This page only · {FINANCIAL_ACTIVITY_SAMPLE_SCOPE.retention}</dd></div>
        </dl>
        <div className="finance-activity-actions">
          <button type="button" className="wb-button text-button" onClick={() => { setDemo(cancelFinancialActivityScope(demo)); setNotice("Scope review cancelled. No account data or provider request was created."); }}>Cancel · no side effect</button>
          <button type="button" className="wb-button primary" onClick={() => { setDemo(acceptSyntheticFinancialActivityScope(demo)); setNotice("Scope accepted for the synthetic sample only. Waiting for the first read result."); }}>Use this synthetic sample</button>
        </div>
      </div>}

      {demo.status === "first-sync-pending" && <div className="finance-activity-empty" role="status">
        <strong>Waiting for first data</strong><p>No records have been loaded. A connection request is not evidence that a source returned data.</p>
        <button type="button" className="wb-button secondary" onClick={() => { setDemo(showSyntheticFirstSyncEmpty(demo)); setNotice("The first synthetic read returned zero records. The sample remains available for a later explicit update."); }}>Show first read result</button>
      </div>}

      {demo.status === "first-sync-empty" && <div className="finance-activity-empty" role="status">
        <strong>No records returned</strong><p>First read at {demo.emptyReadAt ? formatFinancialActivityTimestamp(demo.emptyReadAt) : "unknown time"}. Receipt <code>{demo.emptyReadReceipt?.receiptId ?? "not available"}</code> records 0 added, 0 modified and 0 removed. No balance or plan field changed.</p>
        <button type="button" className="wb-button secondary" onClick={loadInitialUpdate}>Load the next synthetic update</button>
      </div>}

      {demo.status === "paused" && <div className="finance-activity-empty" role="status">
        <strong>Future reads from this sample are paused.</strong><p>The last source and plan remain available. Another source, including Cisco Watch, is unaffected.</p>
        <button type="button" className="wb-button secondary" onClick={() => { setDemo(resumeFinancialActivity(demo)); setNotice("Resumed the synthetic sample. No automatic read ran."); }}>Resume this source</button>
      </div>}

      {snapshot && <>
        <article className="finance-activity-observation" aria-label="Current financial source observation">
          <div className="finance-activity-observation-heading"><div><span>LAST GOOD SOURCE · {snapshot.version.toUpperCase()}</span><strong>{snapshot.institution} · {snapshot.accountLabel}</strong></div><span>{snapshot.sourceName}</span></div>
          <div className="finance-activity-balance-grid">
            <div><span>Current balance</span><strong>{formatAdaptiveBudgetMoney(snapshot.currentBalanceCents)}</strong></div>
            <div><span>Available balance</span><strong>{formatAdaptiveBudgetMoney(snapshot.availableBalanceCents)}</strong></div>
            <div><span>Pending hold{snapshot.pendingOutflows.length === 1 ? "" : "s"}</span><strong>{formatAdaptiveBudgetMoney(snapshot.pendingOutflows.reduce((sum, item) => sum + Math.abs(item.amountCents), 0))}</strong></div>
          </div>
          {snapshot.pendingOutflows.length > 0 && <p className="finance-activity-caution">The $30 pending hold is already reflected in available cash of $1,000. Do not subtract it a second time.</p>}
          {snapshot.postedOutflows.length > 0 && <p className="finance-activity-correction">The $32 posted purchase replaces the earlier $30 pending hold. The complete update removed the pending ID and added its posted replacement. The new available balance is $998.</p>}
          <div className="finance-activity-meta">
            <span>Source as of {formatFinancialActivityTimestamp(snapshot.observedAt)}</span>
            <span>BHG fetched at {formatFinancialActivityTimestamp(snapshot.fetchedAt)}</span>
          </div>
          <div className="finance-activity-expected"><strong>{formatAdaptiveBudgetMoney(snapshot.expectedDeposit.amountCents)} expected Monday · manual assumption</strong><span>This is not a provider transaction and is not cleared money.</span></div>
          <details className="finance-activity-source-details">
            <summary>Open the source facts and read receipt</summary>
            <dl>
              <div><dt>Source ID</dt><dd><code>{snapshot.sourceId}</code></dd></div>
              <div><dt>Receipt</dt><dd><code>{snapshot.syncReceipt.receiptId}</code></dd></div>
              <div><dt>Update counts</dt><dd>{snapshot.syncReceipt.added} added · {snapshot.syncReceipt.modified} modified · {snapshot.syncReceipt.removed} removed · {snapshot.syncReceipt.pageCount} complete page{snapshot.syncReceipt.pageCount === 1 ? "" : "s"}</dd></div>
              <div><dt>Cursor</dt><dd><code>{snapshot.syncReceipt.cursor}</code></dd></div>
              <div><dt>Provider contact</dt><dd>No · this is a synthetic offline fixture</dd></div>
              {demo.emptyReadReceipt && <div><dt>Earlier empty read</dt><dd><code>{demo.emptyReadReceipt.receiptId}</code> · {formatFinancialActivityTimestamp(demo.emptyReadReceipt.observedAt)} · 0 added, 0 modified, 0 removed</dd></div>}
              {demo.history.filter((item) => item.sourceId !== snapshot.sourceId).map((item) => <div key={item.sourceId}><dt>Earlier source observation</dt><dd><code>{item.sourceId}</code> · {formatFinancialActivityTimestamp(item.observedAt)} · fetched {formatFinancialActivityTimestamp(item.fetchedAt)} · current {formatAdaptiveBudgetMoney(item.currentBalanceCents)} · available {formatAdaptiveBudgetMoney(item.availableBalanceCents)} · receipt <code>{item.syncReceipt.receiptId}</code> · {item.syncReceipt.added} added, {item.syncReceipt.modified} modified, {item.syncReceipt.removed} removed across {item.syncReceipt.pageCount} page{item.syncReceipt.pageCount === 1 ? "" : "s"} · cursor <code>{item.syncReceipt.cursor}</code></dd></div>)}
              {snapshot.pendingOutflows.map((item) => <div key={item.transactionID}><dt>Pending transaction</dt><dd>{item.description} · {formatAdaptiveBudgetMoney(Math.abs(item.amountCents))} · ID <code>{item.transactionID}</code></dd></div>)}
              {snapshot.postedOutflows.map((item) => <div key={item.transactionID}><dt>Posted transaction</dt><dd>{item.description} · {formatAdaptiveBudgetMoney(Math.abs(item.amountCents))} · replaces <code>{item.pendingTransactionID}</code></dd></div>)}
            </dl>
          </details>
        </article>

        <section className="finance-activity-oracle" aria-labelledby="finance-activity-oracle-title">
          <div><p className="wb-overline">REVIEWED EXAMPLE · USD</p><h4 id="finance-activity-oracle-title">Cash before the possible deposit</h4><p>Sunday obligations: rent $700, childcare $160, utilities $50 and an optional $60 purchase. The $600 Monday deposit stays unconfirmed.</p></div>
          <label className="finance-activity-toggle"><input type="checkbox" checked={delayPurchase} onChange={(event) => setDelayPurchase(event.currentTarget.checked)} /><span><strong>Move the optional purchase to Monday</strong><small>Keep the $60 expense; change only its date.</small></span></label>
          <div className="finance-activity-oracle-results" aria-live="polite">
            <div><span>Starting observation · low before Monday</span><strong>{initialSnapshot ? scenarioAmount(initialSnapshot, delayPurchase) : "—"}</strong></div>
            {demo.history.some((item) => item.version === "corrected") && <div><span>Corrected observation · low before Monday</span><strong>{scenarioAmount(SYNTHETIC_FINANCIAL_ACTIVITY_CORRECTION, delayPurchase)}</strong></div>}
          </div>
          <p className="finance-activity-cushion">The example protects a $100 cushion. Each source revision changes only the dated balance input; scheduled expenses stay fixed.</p>
        </section>

        <div className="finance-activity-plan-controls">
          <label>Use spendable balance
            <select value={balanceBasis} onChange={(event) => setBalanceBasis(event.currentTarget.value as "available" | "current")}>
              <option value="available">Available balance</option><option value="current">Current less pending holds</option>
            </select>
          </label>
          <button type="button" className="wb-button secondary" onClick={applyBalance} disabled={demo.status === "disconnected"}>Apply spendable balance to plan</button>
          <button type="button" className="wb-button secondary" onClick={applyManualDeposit} disabled={demo.status === "disconnected"}>Add manual $600 expectation</button>
          {demo.status === "ready" && snapshot.version === "initial" && <button type="button" className="wb-button secondary" onClick={loadCorrection}>Review the two-page correction</button>}
          {demo.status === "ready" && <button type="button" className="wb-button text-button" onClick={() => { setDemo(pauseFinancialActivity(demo)); setNotice("Paused future reads from this synthetic source."); }}>Pause BHG reads</button>}
          {demo.status === "paused" && <button type="button" className="wb-button text-button" onClick={() => { setDemo(resumeFinancialActivity(demo)); setNotice("Resumed the synthetic sample. No automatic read ran."); }}>Resume this source</button>}
          {demo.status !== "disconnected" && <button type="button" className="wb-button text-button" onClick={() => { setDemo(disconnectFinancialActivity(demo)); setNotice("Disconnected this page's synthetic source. No provider was contacted; retained sample evidence remains until erased."); }}>Disconnect this source</button>}
          <button type="button" className="wb-button text-button" onClick={eraseCopies}>Erase BHG copies</button>
        </div>
        {notice && <p className="finance-activity-notice" role="status">{notice}</p>}
      </>}
      {!snapshot && demo.status !== "idle" && demo.status !== "scope-review" && <div className="finance-activity-plan-controls">
        {(demo.status === "first-sync-pending" || demo.status === "first-sync-empty") && <button type="button" className="wb-button text-button" onClick={() => { setDemo(pauseFinancialActivity(demo)); setNotice("Paused the pending synthetic sample. No automatic read will run."); }}>Pause BHG reads</button>}
        {demo.status !== "disconnected" && <button type="button" className="wb-button text-button" onClick={() => { setDemo(disconnectFinancialActivity(demo)); setNotice("Disconnected the synthetic sample. No provider was contacted."); }}>Disconnect this source</button>}
        <button type="button" className="wb-button text-button" onClick={eraseCopies}>Erase BHG copies</button>
      </div>}
      {demo.status === "disconnected" && !snapshot && <p className="finance-activity-notice" role="status">The sample is disconnected. No provider revocation was required because no provider account exists.</p>}
    </section>
  );
}

export default FinancialAccountActivityPanel;
