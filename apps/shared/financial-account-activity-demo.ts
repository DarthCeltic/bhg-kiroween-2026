import {
  calculateAdaptiveBudgetForecast,
  initialAdaptiveBudgetPlan,
  type AdaptiveBudgetPlan,
  type AdaptiveBudgetForecast,
} from "./adaptive-budget-planning";

export type FinancialActivityDemoStatus =
  | "idle"
  | "scope-review"
  | "first-sync-pending"
  | "first-sync-empty"
  | "ready"
  | "paused"
  | "disconnected";

export type FinancialActivityBalanceBasis = "available" | "current";

export type FinancialActivityTransaction = {
  transactionID: string;
  date: string;
  description: string;
  amountCents: number;
  currencyCode: "USD";
  state: "pending" | "posted";
  pendingTransactionID?: string;
  transferFingerprint?: string;
  provider: "synthetic-bank-example" | "synthetic-paypal-example";
};

export type FinancialActivitySnapshot = {
  version: "initial" | "corrected";
  sourceId: "fixture:financial-account-activity-v1" | "fixture:financial-account-activity-v2";
  sourceName: "synthetic-checking-update-01.json" | "synthetic-checking-update-02.json";
  provider: "synthetic-bank-example";
  institution: "Sample Community Bank";
  accountLabel: "Checking · ending 0412";
  currencyCode: "USD";
  observedAt: "2026-11-14T07:30:00-05:00" | "2026-11-14T08:15:00-05:00";
  fetchedAt: "2026-11-14T07:31:00-05:00" | "2026-11-14T08:16:00-05:00";
  currentBalanceCents: number;
  availableBalanceCents: number;
  pendingOutflows: FinancialActivityTransaction[];
  postedOutflows: FinancialActivityTransaction[];
  expectedDeposit: {
    description: "Manually expected pay deposit";
    amountCents: 60_000;
    date: "2026-11-16";
    providerTransaction: false;
  };
  syncReceipt: {
    receiptId: "receipt_financial_activity_synthetic_01" | "receipt_financial_activity_synthetic_02";
    added: number;
    modified: number;
    removed: number;
    pageCount: number;
    cursor: "sample-cursor-001" | "sample-cursor-002";
    externalProviderContacted: false;
    providerWritesAttempted: false;
    credentialsRetained: false;
    rawSourceRetained: false;
  };
};

export type FinancialActivityDemoState = {
  status: FinancialActivityDemoStatus;
  reconnectReview: boolean;
  snapshot: FinancialActivitySnapshot | null;
  history: FinancialActivitySnapshot[];
  lastReadAt: string | null;
  emptyReadAt: string | null;
  emptyReadReceipt: { receiptId: "receipt_financial_activity_empty_001"; observedAt: string; added: 0; modified: 0; removed: 0; externalProviderContacted: false } | null;
  pausedFrom: "first-sync-pending" | "first-sync-empty" | "ready" | null;
};

export type FinancialActivityBudgetBinding = {
  original: Pick<AdaptiveBudgetPlan, "asOfDate" | "clearedBalanceCents" | "expectedIncomeCents" | "expectedIncomeDate">;
  applied: Pick<AdaptiveBudgetPlan, "asOfDate" | "clearedBalanceCents" | "expectedIncomeCents" | "expectedIncomeDate">;
  ownedFields: Array<"asOfDate" | "clearedBalanceCents" | "expectedIncomeCents" | "expectedIncomeDate">;
};

export type FinancialSyncLedger = {
  cursor: string;
  transactions: Record<string, FinancialActivityTransaction>;
  availableBalanceCents: number | null;
  currentBalanceCents: number | null;
  availableBalanceAsOf: string | null;
  appliedBatchIDs: string[];
};

export type FinancialSyncPage = {
  requestCursor: string;
  nextCursor: string;
  hasMore: boolean;
  added?: FinancialActivityTransaction[];
  modified?: FinancialActivityTransaction[];
  removed?: string[];
  availableBalanceCents?: number | null;
  currentBalanceCents?: number | null;
  balanceAsOf?: string;
  fail?: boolean;
};

export type FinancialSyncBatch = { batchID: string; originalCursor: string; pages: FinancialSyncPage[] };

export type FinancialSyncOutcome =
  | { ok: true; replay: boolean; ledger: FinancialSyncLedger; receipt: { batchID: string; pageCount: number; added: number; modified: number; removed: number } }
  | { ok: false; replay: false; ledger: FinancialSyncLedger; reason: string };

export const FINANCIAL_ACTIVITY_SAMPLE_SCOPE = {
  provider: "Synthetic bank example shaped like a paginated transactions update",
  institution: "Sample Community Bank (synthetic)",
  account: "Checking · ending 0412 (synthetic)",
  products: ["Current and available balance", "Transaction history"] as const,
  historyDays: 30,
  purpose: "Review household cashflow and compare the source with the current plan",
  retention: "Current page only; no provider token, raw transaction source, or account data is saved",
} as const;

const MANUAL_EXPECTED_DEPOSIT = {
  description: "Manually expected pay deposit" as const,
  amountCents: 60_000 as const,
  date: "2026-11-16" as const,
  providerTransaction: false as const,
};

const PENDING_HOLD: FinancialActivityTransaction = {
  transactionID: "synthetic-hold-pending-30",
  date: "2026-11-14",
  description: "Synthetic pending card hold",
  amountCents: -3_000,
  currencyCode: "USD",
  state: "pending",
  provider: "synthetic-bank-example",
};

export const SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT: FinancialActivitySnapshot = {
  version: "initial",
  sourceId: "fixture:financial-account-activity-v1",
  sourceName: "synthetic-checking-update-01.json",
  provider: "synthetic-bank-example",
  institution: "Sample Community Bank",
  accountLabel: "Checking · ending 0412",
  currencyCode: "USD",
  observedAt: "2026-11-14T07:30:00-05:00",
  fetchedAt: "2026-11-14T07:31:00-05:00",
  currentBalanceCents: 103_000,
  availableBalanceCents: 100_000,
  pendingOutflows: [PENDING_HOLD],
  postedOutflows: [],
  expectedDeposit: MANUAL_EXPECTED_DEPOSIT,
  syncReceipt: {
    receiptId: "receipt_financial_activity_synthetic_01",
    added: 1,
    modified: 0,
    removed: 0,
    pageCount: 1,
    cursor: "sample-cursor-001",
    externalProviderContacted: false,
    providerWritesAttempted: false,
    credentialsRetained: false,
    rawSourceRetained: false,
  },
};

export const SYNTHETIC_FINANCIAL_ACTIVITY_CORRECTION: FinancialActivitySnapshot = {
  version: "corrected",
  sourceId: "fixture:financial-account-activity-v2",
  sourceName: "synthetic-checking-update-02.json",
  provider: "synthetic-bank-example",
  institution: "Sample Community Bank",
  accountLabel: "Checking · ending 0412",
  currencyCode: "USD",
  observedAt: "2026-11-14T08:15:00-05:00",
  fetchedAt: "2026-11-14T08:16:00-05:00",
  currentBalanceCents: 99_800,
  availableBalanceCents: 99_800,
  pendingOutflows: [],
  postedOutflows: [{
    transactionID: "synthetic-hold-posted-32",
    date: "2026-11-14",
    description: "Synthetic posted card purchase",
    amountCents: -3_200,
    currencyCode: "USD",
    state: "posted",
    pendingTransactionID: PENDING_HOLD.transactionID,
    provider: "synthetic-bank-example",
  }],
  expectedDeposit: MANUAL_EXPECTED_DEPOSIT,
  syncReceipt: {
    receiptId: "receipt_financial_activity_synthetic_02",
    added: 1,
    modified: 0,
    removed: 1,
    pageCount: 2,
    cursor: "sample-cursor-002",
    externalProviderContacted: false,
    providerWritesAttempted: false,
    credentialsRetained: false,
    rawSourceRetained: false,
  },
};

// Stable fiction: this fixture proves only the sample workflow, not a provider response.
export const SYNTHETIC_FINANCIAL_ACTIVITY_TWO_PAGE_BATCH: FinancialSyncBatch = {
  batchID: "synthetic-finance-batch-002",
  originalCursor: "sample-cursor-001",
  pages: [
    {
      requestCursor: "sample-cursor-001",
      nextCursor: "sample-cursor-001-page-1",
      hasMore: true,
      removed: [PENDING_HOLD.transactionID],
    },
    {
      requestCursor: "sample-cursor-001-page-1",
      nextCursor: "sample-cursor-002",
      hasMore: false,
      added: SYNTHETIC_FINANCIAL_ACTIVITY_CORRECTION.postedOutflows,
      availableBalanceCents: 99_800,
      currentBalanceCents: 99_800,
      balanceAsOf: SYNTHETIC_FINANCIAL_ACTIVITY_CORRECTION.observedAt,
    },
  ],
};

export function initialFinancialActivityDemoState(): FinancialActivityDemoState {
  return { status: "idle", reconnectReview: false, snapshot: null, history: [], lastReadAt: null, emptyReadAt: null, emptyReadReceipt: null, pausedFrom: null };
}

export function reviewFinancialActivityScope(state: FinancialActivityDemoState): FinancialActivityDemoState {
  return { ...state, status: "scope-review", reconnectReview: state.status === "disconnected" };
}

export function cancelFinancialActivityScope(state: FinancialActivityDemoState): FinancialActivityDemoState {
  if (state.status !== "scope-review") return state;
  if (state.reconnectReview) return { ...state, status: "disconnected", reconnectReview: false };
  return initialFinancialActivityDemoState();
}

export function acceptSyntheticFinancialActivityScope(state: FinancialActivityDemoState): FinancialActivityDemoState {
  if (state.status !== "scope-review") return state;
  return { ...state, status: "first-sync-pending", reconnectReview: false, lastReadAt: null, emptyReadAt: null, emptyReadReceipt: null };
}

export function showSyntheticFirstSyncEmpty(state: FinancialActivityDemoState): FinancialActivityDemoState {
  if (state.status !== "first-sync-pending") return state;
  const observedAt = "2026-11-14T08:00:00-05:00";
  return {
    ...state,
    status: "first-sync-empty",
    lastReadAt: observedAt,
    emptyReadAt: observedAt,
    emptyReadReceipt: { receiptId: "receipt_financial_activity_empty_001", observedAt, added: 0, modified: 0, removed: 0, externalProviderContacted: false },
  };
}

export function loadNextSyntheticFinancialActivityUpdate(state: FinancialActivityDemoState): FinancialActivityDemoState {
  if (state.status !== "first-sync-empty" && state.status !== "ready") return state;
  const nextSnapshot = state.history[state.history.length - 1] ?? SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT;
  const history = state.history.length > 0 ? state.history : [SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT];
  return {
    ...state,
    status: "ready",
    snapshot: nextSnapshot,
    history,
    lastReadAt: nextSnapshot.observedAt,
  };
}

export function applySyntheticFinancialActivityCorrection(state: FinancialActivityDemoState): FinancialActivityDemoState {
  if (state.status !== "ready" || !state.snapshot || state.snapshot.version !== "initial") return state;
  const ledger: FinancialSyncLedger = {
    cursor: "sample-cursor-001",
    transactions: { [PENDING_HOLD.transactionID]: PENDING_HOLD },
    availableBalanceCents: 100_000,
    currentBalanceCents: 103_000,
    availableBalanceAsOf: SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT.observedAt,
    appliedBatchIDs: [],
  };
  const result = applyFinancialSyncBatch(ledger, SYNTHETIC_FINANCIAL_ACTIVITY_TWO_PAGE_BATCH);
  if (!result.ok) return state;
  return {
    ...state,
    snapshot: SYNTHETIC_FINANCIAL_ACTIVITY_CORRECTION,
    history: [...state.history, SYNTHETIC_FINANCIAL_ACTIVITY_CORRECTION],
    lastReadAt: SYNTHETIC_FINANCIAL_ACTIVITY_CORRECTION.observedAt,
  };
}

export function pauseFinancialActivity(state: FinancialActivityDemoState): FinancialActivityDemoState {
  if (state.status !== "ready" && state.status !== "first-sync-pending" && state.status !== "first-sync-empty") return state;
  return { ...state, status: "paused", pausedFrom: state.status };
}

export function resumeFinancialActivity(state: FinancialActivityDemoState): FinancialActivityDemoState {
  if (state.status !== "paused") return state;
  return { ...state, status: state.pausedFrom ?? (state.snapshot ? "ready" : "first-sync-pending"), pausedFrom: null };
}

export function disconnectFinancialActivity(state: FinancialActivityDemoState): FinancialActivityDemoState {
  if (state.status === "idle" || state.status === "disconnected") return state;
  return { ...state, status: "disconnected", reconnectReview: false, pausedFrom: null };
}

export function eraseFinancialActivity(_state: FinancialActivityDemoState): FinancialActivityDemoState {
  return initialFinancialActivityDemoState();
}

export function buildSyntheticBankScenario(snapshot: FinancialActivitySnapshot, delayPurchase: boolean): AdaptiveBudgetPlan {
  return {
    ...initialAdaptiveBudgetPlan(new Date(`${snapshot.observedAt.slice(0, 10)}T12:00:00Z`)),
    asOfDate: "2026-11-14",
    clearedBalanceCents: snapshot.availableBalanceCents,
    committedCents: 70_000,
    committedDate: "2026-11-15",
    essentialsCents: 16_000,
    essentialsDate: "2026-11-15",
    groceriesCents: 5_000,
    groceriesDate: "2026-11-15",
    plannedPurchaseCents: 6_000,
    plannedPurchaseDate: "2026-11-15",
    cushionCents: 10_000,
    schoolFeeIncluded: false,
    schoolFeeCents: 0,
    schoolFeeDate: "2026-11-15",
    expectedIncomeCents: snapshot.expectedDeposit.amountCents,
    expectedIncomeDate: snapshot.expectedDeposit.date,
    delayPlannedPurchase: delayPurchase,
  };
}

export function calculateSyntheticBankScenario(snapshot: FinancialActivitySnapshot, delayPurchase: boolean): AdaptiveBudgetForecast {
  return calculateAdaptiveBudgetForecast(buildSyntheticBankScenario(snapshot, delayPurchase));
}

export function applyFinancialBalanceToPlan(
  plan: AdaptiveBudgetPlan,
  snapshot: FinancialActivitySnapshot,
  basis: FinancialActivityBalanceBasis,
  binding: FinancialActivityBudgetBinding | null,
): { plan: AdaptiveBudgetPlan; binding: FinancialActivityBudgetBinding } {
  const pendingHoldCents = snapshot.pendingOutflows.reduce((total, transaction) => total + transaction.amountCents, 0);
  const balance = basis === "available" ? snapshot.availableBalanceCents : snapshot.currentBalanceCents + pendingHoldCents;
  const applied = { ...plan, asOfDate: snapshot.observedAt.slice(0, 10), clearedBalanceCents: balance };
  const ownedFields = new Set(binding?.ownedFields ?? []);
  ownedFields.add("asOfDate");
  ownedFields.add("clearedBalanceCents");
  return {
    plan: applied,
    binding: {
      original: binding?.original ?? planFields(plan),
      applied: { ...(binding?.applied ?? planFields(plan)), asOfDate: applied.asOfDate, clearedBalanceCents: applied.clearedBalanceCents },
      ownedFields: [...ownedFields],
    },
  };
}

export function applySyntheticExpectedDepositToPlan(
  plan: AdaptiveBudgetPlan,
  snapshot: FinancialActivitySnapshot,
  binding: FinancialActivityBudgetBinding | null,
): { plan: AdaptiveBudgetPlan; binding: FinancialActivityBudgetBinding } {
  const applied = { ...plan, expectedIncomeCents: snapshot.expectedDeposit.amountCents, expectedIncomeDate: snapshot.expectedDeposit.date };
  const ownedFields = new Set(binding?.ownedFields ?? []);
  ownedFields.add("expectedIncomeCents");
  ownedFields.add("expectedIncomeDate");
  return {
    plan: applied,
    binding: {
      original: binding?.original ?? planFields(plan),
      applied: { ...(binding?.applied ?? planFields(plan)), expectedIncomeCents: applied.expectedIncomeCents, expectedIncomeDate: applied.expectedIncomeDate },
      ownedFields: [...ownedFields],
    },
  };
}

export function eraseFinancialActivityFromPlan(
  plan: AdaptiveBudgetPlan,
  binding: FinancialActivityBudgetBinding | null,
): { plan: AdaptiveBudgetPlan; reverted: boolean; restoredFields: string[]; preservedUserChanges: string[] } {
  if (!binding) return { plan, reverted: true, restoredFields: [], preservedUserChanges: [] };
  const current = planFields(plan);
  const restoredFields: string[] = [];
  const preservedUserChanges: string[] = [];
  const updated = { ...plan };
  for (const field of binding.ownedFields) {
    if (current[field] === binding.applied[field]) {
      Object.assign(updated, { [field]: binding.original[field] });
      restoredFields.push(field);
    } else {
      preservedUserChanges.push(field);
    }
  }
  return { plan: updated, reverted: preservedUserChanges.length === 0, restoredFields, preservedUserChanges };
}

function planFields(plan: AdaptiveBudgetPlan): FinancialActivityBudgetBinding["applied"] {
  return {
    asOfDate: plan.asOfDate,
    clearedBalanceCents: plan.clearedBalanceCents,
    expectedIncomeCents: plan.expectedIncomeCents,
    expectedIncomeDate: plan.expectedIncomeDate,
  };
}

function validTransaction(transaction: FinancialActivityTransaction): boolean {
  return Boolean(transaction.transactionID) && Number.isSafeInteger(transaction.amountCents) &&
    transaction.currencyCode === "USD" && ["pending", "posted"].includes(transaction.state) &&
    /^[0-9]{4}-[0-9]{2}-[0-9]{2}$/u.test(transaction.date);
}

export function applyFinancialSyncBatch(ledger: FinancialSyncLedger, batch: FinancialSyncBatch): FinancialSyncOutcome {
  if (ledger.appliedBatchIDs.includes(batch.batchID)) {
    return {
      ok: true,
      replay: true,
      ledger,
      receipt: { batchID: batch.batchID, pageCount: batch.pages.length, added: 0, modified: 0, removed: 0 },
    };
  }
  if (!batch.batchID || batch.originalCursor !== ledger.cursor || batch.pages.length === 0 || batch.pages.length > 100) {
    return { ok: false, replay: false, ledger, reason: "The update does not match the current cursor or page limit; no page was committed." };
  }
  let expectedCursor = batch.originalCursor;
  const stagedTransactions = { ...ledger.transactions };
  let availableBalanceCents = ledger.availableBalanceCents;
  let currentBalanceCents = ledger.currentBalanceCents;
  let availableBalanceAsOf = ledger.availableBalanceAsOf;
  let addedCount = 0;
  let modifiedCount = 0;
  let removedCount = 0;

  for (const [index, page] of batch.pages.entries()) {
    if (page.fail) return { ok: false, replay: false, ledger, reason: `Synthetic page ${index + 1} failed; the original cursor and transactions were preserved.` };
    if (!page.nextCursor || page.requestCursor !== expectedCursor || page.hasMore !== (index < batch.pages.length - 1)) {
      return { ok: false, replay: false, ledger, reason: `Synthetic page ${index + 1} did not form a complete cursor chain; the batch was discarded.` };
    }
    for (const id of page.removed ?? []) {
      delete stagedTransactions[id];
      removedCount++;
    }
    for (const transaction of page.modified ?? []) {
      if (!validTransaction(transaction)) return { ok: false, replay: false, ledger, reason: `Synthetic page ${index + 1} contained an invalid modified transaction; the batch was discarded.` };
      stagedTransactions[transaction.transactionID] = transaction;
      modifiedCount++;
    }
    for (const transaction of page.added ?? []) {
      if (!validTransaction(transaction)) return { ok: false, replay: false, ledger, reason: `Synthetic page ${index + 1} contained an invalid added transaction; the batch was discarded.` };
      if (transaction.pendingTransactionID) delete stagedTransactions[transaction.pendingTransactionID];
      if (stagedTransactions[transaction.transactionID]) modifiedCount++;
      else addedCount++;
      stagedTransactions[transaction.transactionID] = transaction;
    }
    if (Object.prototype.hasOwnProperty.call(page, "availableBalanceCents")) {
      availableBalanceCents = page.availableBalanceCents ?? null;
      availableBalanceAsOf = page.balanceAsOf ?? null;
    }
    if (Object.prototype.hasOwnProperty.call(page, "currentBalanceCents")) currentBalanceCents = page.currentBalanceCents ?? null;
    expectedCursor = page.nextCursor;
  }

  const nextLedger: FinancialSyncLedger = {
    cursor: expectedCursor,
    transactions: stagedTransactions,
    availableBalanceCents,
    currentBalanceCents,
    availableBalanceAsOf,
    appliedBatchIDs: [...ledger.appliedBatchIDs, batch.batchID],
  };
  return {
    ok: true,
    replay: false,
    ledger: nextLedger,
    receipt: { batchID: batch.batchID, pageCount: batch.pages.length, added: addedCount, modified: modifiedCount, removed: removedCount },
  };
}

export function findPossibleTransferDuplicates(transactions: readonly FinancialActivityTransaction[]): FinancialActivityTransaction[][] {
  const groups = new Map<string, FinancialActivityTransaction[]>();
  for (const transaction of transactions) {
    if (!transaction.transferFingerprint) continue;
    const group = groups.get(transaction.transferFingerprint) ?? [];
    if (!group.some((entry) => entry.provider === transaction.provider && entry.transactionID === transaction.transactionID)) group.push(transaction);
    groups.set(transaction.transferFingerprint, group);
  }
  return [...groups.values()].filter((group) => new Set(group.map((entry) => entry.provider)).size > 1);
}
