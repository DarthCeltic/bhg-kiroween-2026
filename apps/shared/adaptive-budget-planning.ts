export const ADAPTIVE_BUDGET_SESSION_KEY = "bhg.adaptive-budget-planning.v1" as const;
export const ADAPTIVE_BUDGET_HORIZON_DAYS = 30 as const;
const MAX_AMOUNT_CENTS = 100_000_000;

export type AdaptiveBudgetPlan = {
  schemaVersion: 1;
  asOfDate: string;
  clearedBalanceCents: number;
  committedCents: number;
  committedDate: string;
  essentialsCents: number;
  essentialsDate: string;
  groceriesCents: number;
  groceriesDate: string;
  plannedPurchaseCents: number;
  plannedPurchaseDate: string;
  cushionCents: number;
  schoolFeeIncluded: boolean;
  schoolFeeCents: number;
  schoolFeeDate: string;
  expectedIncomeCents: number;
  expectedIncomeDate: string;
  delayPlannedPurchase: boolean;
};

export type AdaptiveBudgetForecast = {
  endConfirmedCents: number;
  endWithExpectedCents: number;
  plannedPurchaseForecastDate: string;
  paydayWindowStatus: "not-upcoming" | "within-horizon" | "beyond-horizon";
  lowConfirmedCents: number;
  lowConfirmedDate: string;
  lowWithExpectedCents: number;
  lowWithExpectedDate: string;
  lowBeforePaydayCents: number;
  lowBeforePaydayDate: string;
  firstTroubleBeforePaydayDate: string | null;
  firstTroubleDate: string | null;
  expectedIncomeCents: number;
  horizonEndDate: string;
};

export type AdaptiveBudgetOverrides = {
  schoolFeeIncluded?: boolean;
  delayPlannedPurchase?: boolean;
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function hasExactKeys(value: Record<string, unknown>, keys: readonly string[]): boolean {
  const actual = Object.keys(value).sort();
  const expected = [...keys].sort();
  return actual.length === expected.length && actual.every((key, index) => key === expected[index]);
}

export function isISOCalendarDate(value: unknown): value is string {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/u.test(value)) return false;
  const parsed = new Date(`${value}T00:00:00.000Z`);
  return !Number.isNaN(parsed.valueOf()) && parsed.toISOString().slice(0, 10) === value;
}

export function addISOCalendarDays(value: string, days: number): string {
  if (!isISOCalendarDate(value) || !Number.isSafeInteger(days)) throw new Error("A valid ISO date and whole-day offset are required.");
  const parsed = new Date(`${value}T00:00:00.000Z`);
  parsed.setUTCDate(parsed.getUTCDate() + days);
  return parsed.toISOString().slice(0, 10);
}

function localISODate(value: Date): string {
  return `${value.getFullYear()}-${String(value.getMonth() + 1).padStart(2, "0")}-${String(value.getDate()).padStart(2, "0")}`;
}

function nextWeekday(from: string, weekday: number): string {
  const day = new Date(`${from}T00:00:00.000Z`).getUTCDay();
  const daysUntil = (weekday - day + 7) % 7 || 7;
  return addISOCalendarDays(from, daysUntil);
}

export function initialAdaptiveBudgetPlan(today = new Date()): AdaptiveBudgetPlan {
  const asOfDate = localISODate(today);
  return {
    schemaVersion: 1,
    asOfDate,
    clearedBalanceCents: 90_000,
    committedCents: 62_000,
    committedDate: nextWeekday(asOfDate, 2),
    essentialsCents: 16_000,
    essentialsDate: nextWeekday(asOfDate, 3),
    groceriesCents: 8_000,
    groceriesDate: nextWeekday(asOfDate, 6),
    plannedPurchaseCents: 4_000,
    plannedPurchaseDate: nextWeekday(asOfDate, 4),
    cushionCents: 5_000,
    schoolFeeIncluded: true,
    schoolFeeCents: 5_500,
    schoolFeeDate: nextWeekday(asOfDate, 4),
    expectedIncomeCents: 50_000,
    expectedIncomeDate: nextWeekday(asOfDate, 5),
    delayPlannedPurchase: false,
  };
}

export function validateAdaptiveBudgetPlan(value: unknown): AdaptiveBudgetPlan {
  const keys = [
    "schemaVersion", "asOfDate", "clearedBalanceCents", "committedCents", "committedDate",
    "essentialsCents", "essentialsDate", "groceriesCents", "groceriesDate", "plannedPurchaseCents", "plannedPurchaseDate", "cushionCents",
    "schoolFeeIncluded", "schoolFeeCents", "schoolFeeDate", "expectedIncomeCents", "expectedIncomeDate",
    "delayPlannedPurchase",
  ] as const;
  if (!isRecord(value) || !hasExactKeys(value, keys) || value.schemaVersion !== 1) {
    throw new Error("The saved cashflow plan does not match its fixed synthetic schema.");
  }

  const amountFields = ["clearedBalanceCents", "committedCents", "essentialsCents", "groceriesCents", "plannedPurchaseCents", "cushionCents", "schoolFeeCents", "expectedIncomeCents"] as const;
  if (amountFields.some((field) => !Number.isSafeInteger(value[field]) || Number(value[field]) < 0 || Number(value[field]) > MAX_AMOUNT_CENTS) ||
      !["asOfDate", "committedDate", "essentialsDate", "groceriesDate", "plannedPurchaseDate", "schoolFeeDate", "expectedIncomeDate"].every((field) => isISOCalendarDate(value[field])) ||
      typeof value.schoolFeeIncluded !== "boolean" || typeof value.delayPlannedPurchase !== "boolean") {
    throw new Error("The saved cashflow plan contains an invalid date, amount, or scenario choice.");
  }

  return { ...value } as AdaptiveBudgetPlan;
}

type AdaptiveBudgetStorage = Pick<Storage, "getItem"> & Partial<Pick<Storage, "setItem">>;

export function readAdaptiveBudgetPlan(storage: AdaptiveBudgetStorage = window.sessionStorage): AdaptiveBudgetPlan | null {
  const raw = storage.getItem(ADAPTIVE_BUDGET_SESSION_KEY);
  if (raw === null) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    throw new Error("The saved tab-session cashflow plan is unreadable. It was left untouched.");
  }
  return validateAdaptiveBudgetPlan(parsed);
}

export function writeAdaptiveBudgetPlan(plan: AdaptiveBudgetPlan, storage: AdaptiveBudgetStorage = window.sessionStorage): void {
  if (!storage.setItem) throw new Error("Tab-session storage is unavailable.");
  const validated = validateAdaptiveBudgetPlan(plan);
  storage.setItem(ADAPTIVE_BUDGET_SESSION_KEY, JSON.stringify(validated));
}

export function parseAdaptiveBudgetMoney(value: string): number | null {
  const match = /^(\d{1,7})(?:\.(\d{1,2}))?$/u.exec(value.trim());
  if (!match) return null;
  const cents = Number(match[1]) * 100 + Number((match[2] ?? "").padEnd(2, "0") || "0");
  return Number.isSafeInteger(cents) && cents <= MAX_AMOUNT_CENTS ? cents : null;
}

export function formatAdaptiveBudgetMoney(cents: number): string {
  return new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" }).format(cents / 100);
}

export function calculateAdaptiveBudgetForecast(
  plan: AdaptiveBudgetPlan,
  overrides: AdaptiveBudgetOverrides = {},
): AdaptiveBudgetForecast {
  const schoolFeeIncluded = overrides.schoolFeeIncluded ?? plan.schoolFeeIncluded;
  const delayPlannedPurchase = overrides.delayPlannedPurchase ?? plan.delayPlannedPurchase;
  const horizonEndDate = addISOCalendarDays(plan.asOfDate, ADAPTIVE_BUDGET_HORIZON_DAYS);
  const purchaseDate = delayPlannedPurchase && plan.expectedIncomeDate > plan.plannedPurchaseDate
    ? plan.expectedIncomeDate
    : plan.plannedPurchaseDate;
  const paydayWindowStatus = plan.expectedIncomeDate <= plan.asOfDate
    ? "not-upcoming"
    : plan.expectedIncomeDate <= horizonEndDate
      ? "within-horizon"
      : "beyond-horizon";
  const expenses = [
    { amount: plan.committedCents, date: plan.committedDate },
    { amount: plan.essentialsCents, date: plan.essentialsDate },
    { amount: plan.groceriesCents, date: plan.groceriesDate },
    { amount: plan.plannedPurchaseCents, date: purchaseDate },
    ...(schoolFeeIncluded ? [{ amount: plan.schoolFeeCents, date: plan.schoolFeeDate }] : []),
  ].filter((entry) => entry.date >= plan.asOfDate && entry.date <= horizonEndDate);
  const expected = plan.expectedIncomeDate >= plan.asOfDate && plan.expectedIncomeDate <= horizonEndDate
    ? plan.expectedIncomeCents
    : 0;
  const dates = [...new Set([
    plan.asOfDate,
    ...expenses.map((entry) => entry.date),
    ...(expected > 0 ? [plan.expectedIncomeDate] : []),
  ])].sort();

  let confirmedBalance = plan.clearedBalanceCents;
  let expectedBalance = plan.clearedBalanceCents;
  let lowConfirmedCents = confirmedBalance;
  let lowConfirmedDate = plan.asOfDate;
  let lowWithExpectedCents = expectedBalance;
  let lowWithExpectedDate = plan.asOfDate;
  let lowBeforePaydayCents = confirmedBalance;
  let lowBeforePaydayDate = plan.asOfDate;
  let firstTroubleDate: string | null = confirmedBalance < plan.cushionCents ? plan.asOfDate : null;
  let firstTroubleBeforePaydayDate: string | null = firstTroubleDate !== null && plan.asOfDate < plan.expectedIncomeDate ? plan.asOfDate : null;
  for (const date of dates) {
    const outflow = expenses.reduce((total, entry) => total + (entry.date === date ? entry.amount : 0), 0);
    const inflow = expected > 0 && plan.expectedIncomeDate === date ? expected : 0;
    confirmedBalance -= outflow;
    expectedBalance += inflow - outflow;
    if (confirmedBalance < lowConfirmedCents) {
      lowConfirmedCents = confirmedBalance;
      lowConfirmedDate = date;
    }
    if (expectedBalance < lowWithExpectedCents) {
      lowWithExpectedCents = expectedBalance;
      lowWithExpectedDate = date;
    }
    if (firstTroubleDate === null && confirmedBalance < plan.cushionCents) firstTroubleDate = date;
    if (date < plan.expectedIncomeDate) {
      if (confirmedBalance < lowBeforePaydayCents) {
        lowBeforePaydayCents = confirmedBalance;
        lowBeforePaydayDate = date;
      }
      if (firstTroubleBeforePaydayDate === null && confirmedBalance < plan.cushionCents) firstTroubleBeforePaydayDate = date;
    }
  }

  return {
    endConfirmedCents: confirmedBalance,
    endWithExpectedCents: expectedBalance,
    plannedPurchaseForecastDate: purchaseDate,
    paydayWindowStatus,
    lowConfirmedCents,
    lowConfirmedDate,
    lowWithExpectedCents,
    lowWithExpectedDate,
    lowBeforePaydayCents,
    lowBeforePaydayDate,
    firstTroubleBeforePaydayDate,
    firstTroubleDate,
    expectedIncomeCents: expected,
    horizonEndDate,
  };
}
