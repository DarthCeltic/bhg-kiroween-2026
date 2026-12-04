import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { Window } from "happy-dom";
import { createServer } from "vite";

let vite;
let budgetModule;
let panelModule;
let financialActivityPanelModule;
let caseModule;
let sourceModule;
let financeModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  budgetModule = await vite.ssrLoadModule("/../shared/adaptive-budget-planning.ts");
  caseModule = await vite.ssrLoadModule("/../shared/synthetic-judge-case.ts");
  financeModule = await vite.ssrLoadModule("/../shared/financial-account-activity-demo.ts");
  sourceModule = await vite.ssrLoadModule("/src/SyntheticPaperlessPreview.tsx");
  panelModule = await vite.ssrLoadModule("/src/components/AdaptiveBudgetPlannerPanel.tsx");
  financialActivityPanelModule = await vite.ssrLoadModule("/src/components/FinancialAccountActivityPanel.tsx");
});

after(async () => { await vite?.close(); });

test("mounted synthetic account activity reaches the empty first read and following updates", async () => {
  const dom = new Window({ url: "http://localhost/" });
  const globalValues = {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    MutationObserver: dom.MutationObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
  };
  const originalDescriptors = new Map();
  for (const [key, value] of Object.entries(globalValues)) {
    originalDescriptors.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
  }

  let root;
  let currentPlan = budgetModule.initialAdaptiveBudgetPlan(new Date("2026-11-14T12:00:00Z"));
  const renderPanel = () => React.createElement(financialActivityPanelModule.FinancialAccountActivityPanel, {
    plan: currentPlan,
    onPlanChange(next) { currentPlan = next; },
  });
  try {
    const { createRoot } = await import("react-dom/client");
    const container = dom.document.createElement("div");
    dom.document.body.appendChild(container);
    root = createRoot(container);
    await React.act(async () => {
      root.render(renderPanel());
    });

    const click = async (label) => {
      const button = [...container.querySelectorAll("button")].find((item) => item.textContent.includes(label));
      assert.ok(button, `missing mounted button: ${label}`);
      await React.act(async () => { button.click(); });
    };
    assert.match(container.textContent, /No bank or Plaid account is connected/u);
    await click("Review sample account scope");
    assert.match(container.textContent, /Before using the sample/u);
    await click("Use this synthetic sample");
    assert.match(container.textContent, /Waiting for first data/u);
    await click("Show first read result");
    assert.match(container.textContent, /No records returned/u);
    assert.match(container.textContent, /receipt_financial_activity_empty_001/u);
    assert.match(container.textContent, /First read at .+2026/u);
    assert.equal(financialActivityPanelModule.formatFinancialActivityTimestamp("not-a-provider-time"), "unknown time");
    await click("Load the next synthetic update");
    assert.match(container.textContent, /LAST GOOD SOURCE · INITIAL/u);
    assert.match(container.textContent, /receipt_financial_activity_synthetic_01/u);
    assert.match(container.textContent, /\$1,030\.00/u);
    await click("Review the two-page correction");
    assert.match(container.textContent, /LAST GOOD SOURCE · CORRECTED/u);
    assert.match(container.textContent, /Earlier source observation/u);
    assert.match(container.textContent, /receipt_financial_activity_synthetic_01/u);
    assert.match(container.textContent, /receipt_financial_activity_synthetic_02/u);
    await click("Pause BHG reads");
    assert.match(container.textContent, /Future reads from this sample are paused/u);
    await click("Apply spendable balance to plan");
    assert.equal(currentPlan.clearedBalanceCents, 99_800, "the retained corrected snapshot remains available while future reads are paused");
    await React.act(async () => { root.render(renderPanel()); });
    await click("Add manual $600 expectation");
    assert.equal(currentPlan.expectedIncomeCents, 60_000, "the manual forecast remains available while future reads are paused");
  } finally {
    if (root) await React.act(async () => { root.unmount(); });
    for (const [key, descriptor] of originalDescriptors) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
    dom.close();
  }
});

function fakeStorage() {
  const values = new Map();
  return {
    values,
    getItem(key) { return values.has(key) ? values.get(key) : null; },
    setItem(key, value) { values.set(key, String(value)); },
  };
}

test("the before-payday view reproduces baseline, school-fee, and payday-timing cent outcomes", () => {
  const plan = budgetModule.initialAdaptiveBudgetPlan(new Date("2026-11-14T12:00:00Z"));
  const baseline = budgetModule.calculateAdaptiveBudgetForecast(plan, { schoolFeeIncluded: false });
  assert.equal(plan.committedDate, "2026-11-17");
  assert.equal(plan.essentialsDate, "2026-11-18");
  assert.equal(plan.plannedPurchaseDate, "2026-11-19");
  assert.equal(plan.expectedIncomeDate, "2026-11-20");
  assert.equal(plan.groceriesDate, "2026-11-21");
  assert.equal(baseline.lowBeforePaydayCents, 8_000);
  assert.equal(baseline.lowBeforePaydayDate, "2026-11-19");
  assert.equal(baseline.firstTroubleBeforePaydayDate, null);

  const withFee = { ...plan, schoolFeeIncluded: true };
  const feeForecast = budgetModule.calculateAdaptiveBudgetForecast(withFee);
  assert.equal(feeForecast.lowBeforePaydayCents, 2_500);
  assert.equal(feeForecast.firstTroubleBeforePaydayDate, "2026-11-19");
  assert.equal(feeForecast.endWithExpectedCents, 44_500);

  const delayed = { ...withFee, delayPlannedPurchase: true };
  const delayForecast = budgetModule.calculateAdaptiveBudgetForecast(delayed);
  assert.equal(delayForecast.lowBeforePaydayCents, 6_500);
  assert.equal(delayForecast.lowBeforePaydayCents - withFee.cushionCents, 1_500);
  assert.equal(delayForecast.endWithExpectedCents, feeForecast.endWithExpectedCents, "postponement moves the $40 outflow instead of deleting it");
});

test("the reviewed bank-shaped sample reproduces the $30/$90 and corrected $28/$88 oracle", () => {
  const first = financeModule.SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT;
  const corrected = financeModule.SYNTHETIC_FINANCIAL_ACTIVITY_CORRECTION;
  assert.equal(first.currentBalanceCents, 103_000);
  assert.equal(first.availableBalanceCents, 100_000);
  assert.equal(Math.abs(first.pendingOutflows[0].amountCents), 3_000, "the pending hold is already reflected in available cash");
  assert.equal(financeModule.calculateSyntheticBankScenario(first, false).lowBeforePaydayCents, 3_000);
  assert.equal(financeModule.calculateSyntheticBankScenario(first, true).lowBeforePaydayCents, 9_000);
  assert.equal(financeModule.calculateSyntheticBankScenario(corrected, false).lowBeforePaydayCents, 2_800);
  assert.equal(financeModule.calculateSyntheticBankScenario(corrected, true).lowBeforePaydayCents, 8_800);
  assert.equal(corrected.postedOutflows[0].pendingTransactionID, first.pendingOutflows[0].transactionID);
  assert.equal(corrected.expectedDeposit.providerTransaction, false);
  assert.equal(corrected.expectedDeposit.amountCents, 60_000);
});

test("scope cancellation has no side effect and an empty first read is distinct from loaded data", () => {
  const initial = financeModule.initialFinancialActivityDemoState();
  const reviewed = financeModule.reviewFinancialActivityScope(initial);
  assert.equal(reviewed.status, "scope-review");
  assert.deepEqual(financeModule.cancelFinancialActivityScope(reviewed), initial);

  const accepted = financeModule.acceptSyntheticFinancialActivityScope(reviewed);
  assert.equal(accepted.status, "first-sync-pending");
  assert.equal(accepted.snapshot, null);
  const empty = financeModule.showSyntheticFirstSyncEmpty(accepted);
  assert.equal(empty.status, "first-sync-empty");
  assert.equal(empty.snapshot, null);
  assert.deepEqual(empty.emptyReadReceipt, {
    receiptId: "receipt_financial_activity_empty_001",
    observedAt: "2026-11-14T08:00:00-05:00",
    added: 0,
    modified: 0,
    removed: 0,
    externalProviderContacted: false,
  });
  const loaded = financeModule.loadNextSyntheticFinancialActivityUpdate(empty);
  assert.equal(loaded.status, "ready");
  assert.equal(loaded.history.length, 1);
  assert.equal(loaded.emptyReadReceipt.receiptId, empty.emptyReadReceipt.receiptId);
});

test("pause, disconnect, reconnect review, and erase act on one source and preserve its last receipt until erase", () => {
  const reviewed = financeModule.reviewFinancialActivityScope(financeModule.initialFinancialActivityDemoState());
  const pending = financeModule.acceptSyntheticFinancialActivityScope(reviewed);
  const empty = financeModule.showSyntheticFirstSyncEmpty(pending);
  const ready = financeModule.loadNextSyntheticFinancialActivityUpdate(empty);
  const paused = financeModule.pauseFinancialActivity(ready);
  assert.equal(paused.status, "paused");
  assert.strictEqual(paused.snapshot, ready.snapshot);
  assert.deepEqual(paused.history, ready.history);
  const resumed = financeModule.resumeFinancialActivity(paused);
  assert.equal(resumed.status, "ready");
  const disconnected = financeModule.disconnectFinancialActivity(resumed);
  assert.equal(disconnected.status, "disconnected");
  assert.strictEqual(disconnected.snapshot, ready.snapshot);
  const reconnectReview = financeModule.reviewFinancialActivityScope(disconnected);
  assert.equal(reconnectReview.reconnectReview, true);
  const cancelledReconnect = financeModule.cancelFinancialActivityScope(reconnectReview);
  assert.equal(cancelledReconnect.status, "disconnected");
  assert.strictEqual(cancelledReconnect.snapshot, ready.snapshot);
  const erased = financeModule.eraseFinancialActivity(cancelledReconnect);
  assert.equal(erased.status, "idle");
  assert.equal(erased.snapshot, null);
  assert.deepEqual(erased.history, []);
});

test("the two-page pending-to-posted update is atomic and idempotent on replay", () => {
  const pending = financeModule.SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT.pendingOutflows[0];
  const ledger = {
    cursor: "sample-cursor-001",
    transactions: { [pending.transactionID]: pending },
    availableBalanceCents: 100_000,
    currentBalanceCents: 103_000,
    availableBalanceAsOf: "2026-11-14T07:30:00-05:00",
    appliedBatchIDs: [],
  };
  const batch = financeModule.SYNTHETIC_FINANCIAL_ACTIVITY_TWO_PAGE_BATCH;
  const applied = financeModule.applyFinancialSyncBatch(ledger, batch);
  assert.equal(applied.ok, true);
  assert.equal(applied.replay, false);
  assert.equal(applied.receipt.pageCount, 2);
  assert.equal(applied.receipt.added, 1);
  assert.equal(applied.receipt.removed, 1);
  assert.equal(applied.ledger.cursor, "sample-cursor-002");
  assert.equal(Object.keys(applied.ledger.transactions).length, 1);
  assert.equal(applied.ledger.transactions["synthetic-hold-posted-32"].pendingTransactionID, pending.transactionID);
  assert.equal(applied.ledger.availableBalanceCents, 99_800);

  const replay = financeModule.applyFinancialSyncBatch(applied.ledger, batch);
  assert.equal(replay.ok, true);
  assert.equal(replay.replay, true);
  assert.strictEqual(replay.ledger, applied.ledger);
  assert.equal(Object.keys(replay.ledger.transactions).length, 1);
});

test("a failed page preserves the old ledger and missing available cash stays unknown", () => {
  const pending = financeModule.SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT.pendingOutflows[0];
  const ledger = {
    cursor: "sample-cursor-001",
    transactions: { [pending.transactionID]: pending },
    availableBalanceCents: null,
    currentBalanceCents: 103_000,
    availableBalanceAsOf: null,
    appliedBatchIDs: [],
  };
  const base = financeModule.SYNTHETIC_FINANCIAL_ACTIVITY_TWO_PAGE_BATCH;
  const failedBatch = { ...base, batchID: "failed-synthetic-batch", pages: [...base.pages.slice(0, 1), { ...base.pages[1], fail: true }] };
  const failed = financeModule.applyFinancialSyncBatch(ledger, failedBatch);
  assert.equal(failed.ok, false);
  assert.strictEqual(failed.ledger, ledger);
  assert.equal(ledger.cursor, "sample-cursor-001");
  assert.equal(Object.keys(ledger.transactions).length, 1);

  const { availableBalanceCents: _missing, ...pageWithoutAvailable } = base.pages[1];
  const missingBalanceBatch = { ...base, batchID: "missing-balance-batch", pages: [base.pages[0], pageWithoutAvailable] };
  const missing = financeModule.applyFinancialSyncBatch(ledger, missingBalanceBatch);
  assert.equal(missing.ok, true);
  assert.equal(missing.ledger.availableBalanceCents, null, "current balance must not stand in for unavailable spendable cash");
  assert.equal(missing.ledger.currentBalanceCents, 99_800);
  assert.equal(missing.ledger.availableBalanceAsOf, null);
});

test("balance projection subtracts a pending hold from current once and erase preserves hand edits", () => {
  const initial = budgetModule.initialAdaptiveBudgetPlan(new Date("2026-11-14T12:00:00Z"));
  const sample = financeModule.SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT;
  const currentProjection = financeModule.applyFinancialBalanceToPlan(initial, sample, "current", null);
  assert.equal(currentProjection.plan.clearedBalanceCents, 100_000);

  const manualDate = "2026-11-18";
  const edited = { ...currentProjection.plan, expectedIncomeDate: manualDate };
  const erased = financeModule.eraseFinancialActivityFromPlan(edited, currentProjection.binding);
  assert.equal(erased.plan.clearedBalanceCents, initial.clearedBalanceCents);
  assert.equal(erased.plan.asOfDate, initial.asOfDate);
  assert.equal(erased.plan.expectedIncomeDate, manualDate);
  assert.deepEqual(erased.restoredFields.sort(), ["asOfDate", "clearedBalanceCents"].sort());
  assert.deepEqual(erased.preservedUserChanges, []);
});

test("erasing a saved tab-session copy restores the source-owned balance and keeps a manually edited date", () => {
  const storage = fakeStorage();
  const initial = budgetModule.initialAdaptiveBudgetPlan(new Date("2026-11-14T12:00:00Z"));
  const applied = financeModule.applyFinancialBalanceToPlan(initial, financeModule.SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT, "available", null);
  const manuallyEdited = { ...applied.plan, expectedIncomeDate: "2026-11-19" };
  budgetModule.writeAdaptiveBudgetPlan(manuallyEdited, storage);
  const saved = budgetModule.readAdaptiveBudgetPlan(storage);
  const erased = financeModule.eraseFinancialActivityFromPlan(saved, applied.binding);
  budgetModule.writeAdaptiveBudgetPlan(erased.plan, storage);
  const reopened = budgetModule.readAdaptiveBudgetPlan(storage);
  assert.equal(reopened.clearedBalanceCents, initial.clearedBalanceCents);
  assert.equal(reopened.asOfDate, initial.asOfDate);
  assert.equal(reopened.expectedIncomeDate, "2026-11-19");
});

test("cross-provider transfer matches are flagged for review and not auto-dropped", () => {
  const shared = { date: "2026-11-14", description: "Synthetic account transfer", amountCents: -5_000, currencyCode: "USD", state: "posted", transferFingerprint: "synthetic-transfer-ref", };
  const bank = { ...shared, transactionID: "bank-transfer", provider: "synthetic-bank-example" };
  const paypal = { ...shared, transactionID: "paypal-transfer", amountCents: 5_000, provider: "synthetic-paypal-example" };
  const groups = financeModule.findPossibleTransferDuplicates([bank, paypal]);
  assert.equal(groups.length, 1);
  assert.equal(groups[0].length, 2);
  assert.equal(groups[0][0].transactionID, "bank-transfer");
  assert.equal(groups[0][1].transactionID, "paypal-transfer");
});

test("moving payday to Monday preserves the 30-day close but exposes the weekend shortfall", () => {
  const plan = budgetModule.initialAdaptiveBudgetPlan(new Date("2026-11-14T12:00:00Z"));
  const fee = { ...plan, schoolFeeIncluded: true };
  const friday = budgetModule.calculateAdaptiveBudgetForecast(fee);
  const mondayPlan = { ...fee, expectedIncomeDate: "2026-11-23" };
  const monday = budgetModule.calculateAdaptiveBudgetForecast(mondayPlan);
  assert.equal(friday.endWithExpectedCents, 44_500);
  assert.equal(monday.endWithExpectedCents, friday.endWithExpectedCents);
  assert.equal(friday.lowWithExpectedCents, 2_500);
  assert.equal(monday.lowWithExpectedCents, -5_500);
  assert.equal(monday.lowWithExpectedDate, "2026-11-21");
  assert.equal(monday.lowBeforePaydayCents, -5_500);
  assert.equal(monday.firstTroubleBeforePaydayDate, "2026-11-19");

  const delayedMonday = budgetModule.calculateAdaptiveBudgetForecast({ ...mondayPlan, delayPlannedPurchase: true });
  assert.equal(delayedMonday.lowBeforePaydayCents, -1_500);
  assert.equal(delayedMonday.lowBeforePaydayDate, "2026-11-21");
  assert.equal(delayedMonday.endWithExpectedCents, monday.endWithExpectedCents);
  assert.equal(delayedMonday.lowBeforePaydayCents - mondayPlan.cushionCents, -6_500);
});

test("the below-cushion summary distinguishes a negative balance from a cushion gap", () => {
  const plan = budgetModule.initialAdaptiveBudgetPlan(new Date("2026-11-14T12:00:00Z"));
  const mondayPlan = { ...plan, expectedIncomeDate: "2026-11-23" };
  const immediate = budgetModule.calculateAdaptiveBudgetForecast(mondayPlan);
  const deferred = budgetModule.calculateAdaptiveBudgetForecast({ ...mondayPlan, delayPlannedPurchase: true });
  const Summary = panelModule.AdaptiveBudgetForecastSummary;
  const immediateHTML = renderToStaticMarkup(React.createElement(Summary, { title: "Monday payday", forecast: immediate, cushionCents: plan.cushionCents }));
  const deferredHTML = renderToStaticMarkup(React.createElement(Summary, { title: "Purchase moved to payday", forecast: deferred, cushionCents: plan.cushionCents }));
  assert.match(immediateHTML, /\$55\.00 below zero/);
  assert.match(immediateHTML, /\$105\.00 below/);
  assert.match(deferredHTML, /\$15\.00 below zero/);
  assert.match(deferredHTML, /\$65\.00 below/);
  assert.match(deferredHTML, /Nov 21, 2026/);
});

test("the purchase alternative describes below-zero, below-cushion, equal, and above-cushion outcomes", () => {
  const describe = panelModule.describeAdaptiveBudgetCashPosition;
  assert.equal(describe(2_687, 6_500), "$26.87 above zero and $38.13 below the cushion");
  assert.equal(describe(-1_500, 5_000), "$15.00 below zero and $65.00 below the cushion");
  assert.equal(describe(0, 5_000), "$0.00 at zero and $50.00 below the cushion");
  assert.equal(describe(6_500, 6_500), "$65.00 above zero and at the cushion");
  assert.equal(describe(6_501, 6_500), "$65.01 above zero and $0.01 above the cushion");
});

test("payday bounds are disclosed and a later planned purchase is never pulled forward", () => {
  const plan = budgetModule.initialAdaptiveBudgetPlan(new Date("2026-11-14T12:00:00Z"));
  const past = budgetModule.calculateAdaptiveBudgetForecast({ ...plan, expectedIncomeDate: "2026-11-12" });
  assert.equal(past.paydayWindowStatus, "not-upcoming");
  assert.equal(past.expectedIncomeCents, 0);
  assert.equal(past.lowConfirmedCents, -5_500);
  assert.equal(past.lowConfirmedDate, "2026-11-21");
  assert.equal(past.firstTroubleDate, "2026-11-19");
  const Summary = panelModule.AdaptiveBudgetForecastSummary;
  const pastHTML = renderToStaticMarkup(React.createElement(Summary, { title: "Past payday", forecast: past, cushionCents: plan.cushionCents }));
  assert.match(pastHTML, /Lowest balance in this 30-day view/u);
  assert.match(pastHTML, /-\$55\.00/u);
  assert.match(pastHTML, /Lowest day in this 30-day view/u);
  assert.match(pastHTML, /Nov 21, 2026/u);
  assert.match(pastHTML, /First date below cushion in this 30-day view/u);
  assert.match(pastHTML, /Nov 19, 2026/u);
  const beyond = budgetModule.calculateAdaptiveBudgetForecast({ ...plan, expectedIncomeDate: "2026-12-20" });
  assert.equal(beyond.paydayWindowStatus, "beyond-horizon");
  assert.equal(beyond.expectedIncomeCents, 0);
  const boundaryHTML = renderToStaticMarkup(React.createElement(Summary, { title: "Beyond horizon", forecast: beyond, cushionCents: plan.cushionCents }));
  assert.match(boundaryHTML, /beyond the 30-day horizon/);
  assert.match(boundaryHTML, /expected amount is not included/);

  const laterPurchase = { ...plan, plannedPurchaseDate: "2026-11-26", expectedIncomeDate: "2026-11-23", delayPlannedPurchase: true };
  const laterForecast = budgetModule.calculateAdaptiveBudgetForecast(laterPurchase);
  assert.equal(laterForecast.plannedPurchaseForecastDate, "2026-11-26");
});

test("the tab-session plan saves and reopens under a strict fixed schema", () => {
  const storage = fakeStorage();
  const plan = budgetModule.initialAdaptiveBudgetPlan(new Date("2026-11-14T12:00:00Z"));
  budgetModule.writeAdaptiveBudgetPlan(plan, storage);
  assert.deepEqual(budgetModule.readAdaptiveBudgetPlan(storage), plan);

  const key = budgetModule.ADAPTIVE_BUDGET_SESSION_KEY;
  const raw = JSON.stringify({ ...plan, privateNote: "unknown fields are not accepted" });
  storage.setItem(key, raw);
  assert.throws(() => budgetModule.readAdaptiveBudgetPlan(storage), /fixed synthetic schema/);
  assert.equal(storage.getItem(key), raw, "malformed saved data is left untouched");
  assert.equal(budgetModule.readAdaptiveBudgetPlan(fakeStorage()), null);
});

test("linked expected amount comes from the existing amended-rate case and source calculator", () => {
  const storage = fakeStorage();
  const amended = caseModule.initialSyntheticJudgeCase();
  amended.commitments.proposedRateCents = 9_000;
  caseModule.writeSyntheticJudgeCase(amended, storage);

  const linked = panelModule.readBudgetLinkedJudgeCase(storage);
  assert.equal(linked.status, "available");
  assert.equal(linked.amended, true);
  assert.equal(linked.rateCents, 9_000);
  assert.equal(linked.amountCents, sourceModule.buildSyntheticPaperlessV2(9_000).totalCents);
  assert.equal(linked.amountCents, 36_000);
  assert.equal(sourceModule.syntheticPaperlessFixture.documentID, "paperless-synthetic-contractor-agreement");
  assert.match(panelModule.syntheticJudgeCaseHref("/commitments/"), /case_id=northstar-workshop-001/);
});

test("invalid linked case data is reported and not replaced", () => {
  const storage = fakeStorage();
  const key = caseModule.SYNTHETIC_JUDGE_CASE_STORAGE_KEY;
  const raw = JSON.stringify({ ...caseModule.initialSyntheticJudgeCase(), unexpected: true });
  storage.setItem(key, raw);
  const linked = panelModule.readBudgetLinkedJudgeCase(storage);
  assert.equal(linked.status, "unavailable");
  assert.equal(storage.getItem(key), raw);
});

test("the rendered normal-path planner states synthetic and tab-session limits and provides the case path", () => {
  const storage = fakeStorage();
  const plan = budgetModule.initialAdaptiveBudgetPlan(new Date("2026-11-20T12:00:00Z"));
  plan.expectedIncomeDate = plan.plannedPurchaseDate;
  budgetModule.writeAdaptiveBudgetPlan(plan, storage);
  const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
  Object.defineProperty(globalThis, "window", {
    configurable: true,
    writable: true,
    value: { sessionStorage: storage, localStorage: fakeStorage(), location: { pathname: "/commitments/" } },
  });
  try {
    const html = renderToStaticMarkup(React.createElement(panelModule.AdaptiveBudgetPlannerPanel));
    assert.match(html, /See what the next month can carry/);
    assert.match(html, /sessionStorage/);
    assert.match(html, /closing the tab clears it/);
    assert.match(html, /do not enter real financial details/);
    assert.match(html, /Expected payday/);
    assert.match(html, /First date below cushion/);
    assert.match(html, /Lowest balance before payday/);
    assert.match(html, /Cash position before payday/);
    assert.match(html, /PURCHASE-TIMING ALTERNATIVE UNAVAILABLE/);
    assert.match(html, /Payday is not later than the planned purchase/);
    assert.doesNotMatch(html, /Moving \$40\.00/);
    assert.match(html, /Open the existing amended-rate case/);
    assert.match(html, /synthetic-preview/);
  } finally {
    if (originalWindow) Object.defineProperty(globalThis, "window", originalWindow);
    else delete globalThis.window;
  }
});

test("a past payday uses the 30-day cleared view and clears an unavailable saved purchase move", () => {
  const storage = fakeStorage();
  const pastPlan = {
    ...budgetModule.initialAdaptiveBudgetPlan(new Date("2026-11-14T12:00:00Z")),
    expectedIncomeDate: "2026-11-12",
    delayPlannedPurchase: true,
  };
  budgetModule.writeAdaptiveBudgetPlan(pastPlan, storage);
  const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
  Object.defineProperty(globalThis, "window", {
    configurable: true,
    writable: true,
    value: { sessionStorage: storage, localStorage: fakeStorage(), location: { pathname: "/commitments/" } },
  });
  try {
    const html = renderToStaticMarkup(React.createElement(panelModule.AdaptiveBudgetPlannerPanel));
    assert.match(html, /Lowest balance in this 30-day view/u);
    assert.match(html, /-\$55\.00/u);
    assert.match(html, /The selected scenario changes the 30-day cleared end balance/u);
    assert.match(html, /PURCHASE-TIMING ALTERNATIVE UNAVAILABLE/u);
    assert.match(html, /There is no future payday in this plan/u);
    assert.match(html, /The saved purchase move is unavailable in this 30-day view, so it was cleared/u);
    const labelOffset = html.indexOf("Move the planned purchase to payday");
    const inputStart = html.lastIndexOf("<input", labelOffset);
    const inputEnd = html.indexOf(">", inputStart);
    const purchaseInput = html.slice(inputStart, inputEnd + 1);
    assert.match(purchaseInput, /disabled/u);
    assert.doesNotMatch(purchaseInput, /checked/u);
  } finally {
    if (originalWindow) Object.defineProperty(globalThis, "window", originalWindow);
    else delete globalThis.window;
  }
});
