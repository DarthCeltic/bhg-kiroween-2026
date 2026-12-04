import { householdTasksFor, withHouseholdTasks } from "./today-planning-partner.ts";
import type { HouseholdTask, PlanningDecision, TodayPlan, TodayPlanningState } from "./today-planning-partner";

export type HouseholdPlanPayload = {
  schema_version: 1;
  work_date: string;
  household_task: { title: string; date: string; done: boolean };
  household_tasks?: HouseholdTask[];
  weekly_shift: { title: string; start_time: string; end_time: string; end_next_day: boolean; source: "not-set" | "owner-entered" };
  household_handoff: {
    title: string;
    time: string;
    next_day: boolean;
    place: string;
    travel_minutes: number;
    source: "not-set" | "owner-entered";
    status: "open" | "closed";
    responsibility: "owner" | "other-adult-confirmed";
    confirmed_for_date: string | null;
    last_decision: string;
    last_decision_at: string | null;
  };
};

export type HouseholdPlanSnapshot = {
  owner_binding: string;
  store_id: string;
  store_revision: number;
  plan_store_revision: number;
  plan_revision: number;
  digest?: string;
  plan?: HouseholdPlanPayload;
};

export type HouseholdPlanWriteResult = {
  snapshot: HouseholdPlanSnapshot;
  receipt: {
    owner_binding: string;
    store_id: string;
    committed_store_revision: number;
    plan_revision: number;
    digest: string;
  };
};

export type HouseholdPlanApiFailure = "owner-session" | "capability" | "unavailable" | "conflict" | "invalid" | "request" | "malformed";

export class HouseholdPlanApiError extends Error {
  readonly kind: HouseholdPlanApiFailure;

  constructor(kind: HouseholdPlanApiFailure, message: string) {
    super(message);
    this.name = "HouseholdPlanApiError";
    this.kind = kind;
  }
}

function isoDate(value: unknown): value is string {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/u.test(value)) return false;
  const parsed = new Date(`${value}T00:00:00.000Z`);
  return Number.isFinite(parsed.getTime()) && parsed.toISOString().slice(0, 10) === value;
}

function boundedText(value: unknown, max: number): value is string {
  return typeof value === "string" && value.length <= max && !/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/u.test(value);
}

function validTime(value: string): boolean {
  return value === "" || /^(?:[01]\d|2[0-3]):[0-5]\d$/u.test(value);
}

function hasText(value: string): boolean {
  return value.trim().length > 0;
}

export function toHouseholdPlanPayload(plan: TodayPlan): HouseholdPlanPayload | null {
  if (plan.origin === "synthetic-example" || !isoDate(plan.workDate)) return null;

  const shiftFieldsSet = hasText(plan.weeklyShift.title) || plan.weeklyShift.startTime !== "" || plan.weeklyShift.endTime !== "";
  const handoffFieldsSet = hasText(plan.householdHandoff.title) || plan.householdHandoff.time !== "" || hasText(plan.householdHandoff.place);
  if (shiftFieldsSet && plan.weeklyShift.source !== "owner-entered") return null;
  if (handoffFieldsSet && plan.householdHandoff.source !== "owner-entered") return null;

  const weeklyShift = {
    title: plan.weeklyShift.title,
    start_time: plan.weeklyShift.startTime,
    end_time: plan.weeklyShift.endTime,
    end_next_day: plan.weeklyShift.endNextDay,
    source: shiftFieldsSet ? "owner-entered" as const : "not-set" as const,
  };
  const householdHandoff = {
    title: plan.householdHandoff.title,
    time: plan.householdHandoff.time,
    next_day: plan.householdHandoff.nextDay,
    place: plan.householdHandoff.place,
    travel_minutes: plan.householdHandoff.travelMinutes,
    source: handoffFieldsSet ? "owner-entered" as const : "not-set" as const,
    status: plan.householdHandoff.status,
    responsibility: plan.householdHandoff.responsibility,
    confirmed_for_date: plan.householdHandoff.confirmedForDate,
    last_decision: plan.householdHandoff.lastDecision,
    last_decision_at: plan.householdHandoff.lastDecisionAt,
  };
  const householdTasks = householdTasksFor(plan);
  const firstTask = householdTasks[0];
  const payload: HouseholdPlanPayload = {
    schema_version: 1,
    work_date: plan.workDate,
    household_task: firstTask
      ? { title: firstTask.title, date: firstTask.date, done: firstTask.done }
      : { title: "", date: "", done: false },
    household_tasks: householdTasks,
    weekly_shift: weeklyShift,
    household_handoff: householdHandoff,
  };

  if (!isHouseholdPlanPayload(payload)) return null;
  const meaningfulTask = (payload.household_tasks ?? []).some((item) => hasText(item.title) && isoDate(item.date));
  const meaningfulShift = hasText(weeklyShift.title) && weeklyShift.start_time !== "" && weeklyShift.end_time !== "";
  const meaningfulHandoff = hasText(householdHandoff.title) && householdHandoff.time !== "" && hasText(householdHandoff.place);
  const ownerEnteredContent = plan.origin === "owner-entered" && meaningfulTask ||
    meaningfulShift && weeklyShift.source === "owner-entered" || meaningfulHandoff && householdHandoff.source === "owner-entered";
  return ownerEnteredContent ? payload : null;
}

export function isHouseholdPlanPayload(value: unknown): value is HouseholdPlanPayload {
  if (!value || typeof value !== "object") return false;
  const candidate = value as Partial<HouseholdPlanPayload>;
  const task = candidate.household_task;
  const tasks = candidate.household_tasks;
  const shift = candidate.weekly_shift;
  const handoff = candidate.household_handoff;
  if (candidate.schema_version !== 1 || !isoDate(candidate.work_date) || !task || !shift || !handoff) return false;
  if (!boundedText(task.title, 140) || (task.date !== "" && !isoDate(task.date)) || typeof task.done !== "boolean" || task.done && !hasText(task.title)) return false;
  if (tasks !== undefined) {
    if (!Array.isArray(tasks) || tasks.length > 100 || !tasks.every((item) => item && typeof item === "object" &&
      typeof item.id === "string" && /^[A-Za-z0-9][A-Za-z0-9._:-]{0,119}$/u.test(item.id) &&
      boundedText(item.title, 140) && isoDate(item.date) && typeof item.done === "boolean" && (!item.done || hasText(item.title)))) return false;
    if (new Set(tasks.map((item) => item.id)).size !== tasks.length) return false;
    const first = tasks[0];
    if (first
      ? first.title !== task.title || first.date !== task.date || first.done !== task.done
      : task.title !== "" || task.date !== "" || task.done) return false;
  }
  if (!boundedText(shift.title, 100) || !validTime(shift.start_time) || !validTime(shift.end_time) || typeof shift.end_next_day !== "boolean" ||
      (shift.source !== "not-set" && shift.source !== "owner-entered")) return false;
  const shiftFieldsSet = hasText(shift.title) || shift.start_time !== "" || shift.end_time !== "";
  if (shiftFieldsSet && shift.source !== "owner-entered") return false;
  if (shift.end_next_day && shift.start_time === "") return false;
  if ((shift.start_time === "") !== (shift.end_time === "") || (shift.start_time !== "" && !hasText(shift.title))) return false;
  if (shift.start_time !== "") {
    const [startHour, startMinute] = shift.start_time.split(":").map(Number);
    const [endHour, endMinute] = shift.end_time.split(":").map(Number);
    const start = startHour * 60 + startMinute;
    const end = endHour * 60 + endMinute + (shift.end_next_day ? 1440 : 0);
    if (end <= start || end - start >= 1440) return false;
  }
  if (!boundedText(handoff.title, 100) || !validTime(handoff.time) || !boundedText(handoff.place, 160) ||
      typeof handoff.next_day !== "boolean" || !Number.isSafeInteger(handoff.travel_minutes) || handoff.travel_minutes < 0 || handoff.travel_minutes > 180 ||
      (handoff.source !== "not-set" && handoff.source !== "owner-entered") ||
      (handoff.status !== "open" && handoff.status !== "closed") ||
      (handoff.responsibility !== "owner" && handoff.responsibility !== "other-adult-confirmed") ||
      !boundedText(handoff.last_decision, 250) ||
      (handoff.confirmed_for_date !== null && !isoDate(handoff.confirmed_for_date)) ||
      (handoff.last_decision_at !== null && (typeof handoff.last_decision_at !== "string" || !Number.isFinite(Date.parse(handoff.last_decision_at))))) return false;
  const handoffFieldsSet = hasText(handoff.title) || handoff.time !== "" || hasText(handoff.place);
  if (handoffFieldsSet && handoff.source !== "owner-entered") return false;
  if (handoff.responsibility === "owner" && handoff.confirmed_for_date !== null) return false;
  if (handoff.responsibility === "other-adult-confirmed") {
    const complete = hasText(handoff.title) && handoff.time !== "" && hasText(handoff.place);
    const expectedDate = new Date(`${candidate.work_date}T00:00:00.000Z`);
    expectedDate.setUTCDate(expectedDate.getUTCDate() + (handoff.next_day ? 1 : 0));
    if (!complete || handoff.confirmed_for_date !== expectedDate.toISOString().slice(0, 10) || !hasText(handoff.last_decision) || handoff.last_decision_at === null) return false;
  }
  return true;
}

export function mergeHouseholdPlan(plan: TodayPlan, stored: HouseholdPlanPayload): TodayPlan {
  const tasks = stored.household_tasks ?? (hasText(stored.household_task.title) && isoDate(stored.household_task.date)
    ? [{ id: "legacy-household-task", ...stored.household_task }]
    : []);
  const base = { ...plan, origin: plan.origin === "empty" ? "owner-entered" as const : plan.origin, workDate: stored.work_date };
  return {
    ...withHouseholdTasks(base, tasks),
    weeklyShift: {
      title: stored.weekly_shift.title,
      startTime: stored.weekly_shift.start_time,
      endTime: stored.weekly_shift.end_time,
      endNextDay: stored.weekly_shift.end_next_day,
      source: stored.weekly_shift.source,
    },
    householdHandoff: {
      title: stored.household_handoff.title,
      time: stored.household_handoff.time,
      nextDay: stored.household_handoff.next_day,
      place: stored.household_handoff.place,
      travelMinutes: stored.household_handoff.travel_minutes,
      source: stored.household_handoff.source,
      status: stored.household_handoff.status,
      responsibility: stored.household_handoff.responsibility,
      confirmedForDate: stored.household_handoff.confirmed_for_date,
      lastDecision: stored.household_handoff.last_decision,
      lastDecisionAt: stored.household_handoff.last_decision_at,
    },
  };
}

export type HouseholdPlanSlice = Pick<TodayPlan, "workDate" | "householdTask" | "weeklyShift" | "householdHandoff"> & { householdTasks: HouseholdTask[] };
export type HouseholdPlanSessionBaseline = {
  draft: HouseholdPlanSlice;
  accepted: HouseholdPlanSlice | null;
  previousAccepted: HouseholdPlanSlice[];
  decisions: PlanningDecision[];
};

function householdSlice(plan: TodayPlan): HouseholdPlanSlice {
  const normalized = withHouseholdTasks(plan, householdTasksFor(plan));
  return {
    workDate: normalized.workDate,
    householdTask: { ...normalized.householdTask },
    householdTasks: householdTasksFor(normalized),
    weeklyShift: { ...normalized.weeklyShift },
    householdHandoff: { ...normalized.householdHandoff },
  };
}

function emptyHouseholdSlice(plan: TodayPlan): HouseholdPlanSlice {
  return {
    workDate: plan.workDate,
    householdTask: { title: "", date: plan.workDate, done: false },
    householdTasks: [],
    weeklyShift: { title: "", startTime: "", endTime: "", endNextDay: false, source: "not-set" },
    householdHandoff: {
      title: "", time: "", nextDay: false, place: "", travelMinutes: 15, source: "not-set", status: "open",
      responsibility: "owner", confirmedForDate: null, lastDecision: "No handoff decision recorded", lastDecisionAt: null,
    },
  };
}

export function captureHouseholdPlanSessionBaseline(
  state: TodayPlanningState,
  scrubMatching?: HouseholdPlanPayload,
): HouseholdPlanSessionBaseline {
  const safeSlice = (plan: TodayPlan) => scrubMatching && sameHouseholdPlan(toHouseholdPlanPayload(plan), scrubMatching)
    ? emptyHouseholdSlice(plan)
    : householdSlice(plan);
  return {
    draft: safeSlice(state.draft),
    accepted: state.accepted ? safeSlice(state.accepted) : null,
    previousAccepted: state.previousAccepted.map(safeSlice),
    decisions: state.decisions.map((decision) => ({ ...decision })),
  };
}

function withHouseholdSlice(plan: TodayPlan, slice: HouseholdPlanSlice): TodayPlan {
  return {
    ...withHouseholdTasks(plan, slice.householdTasks),
    ...slice,
    householdTask: { ...slice.householdTask },
    householdTasks: slice.householdTasks.map((task) => ({ ...task })),
    weeklyShift: { ...slice.weeklyShift },
    householdHandoff: { ...slice.householdHandoff },
  };
}

export function clearProtectedHouseholdFromPlanningState(
  state: TodayPlanningState,
  baseline: HouseholdPlanSessionBaseline,
): TodayPlanningState {
  const fallback = baseline.accepted ?? baseline.draft;
  const protectedPlans: TodayPlan[] = [state.draft, ...state.previousAccepted, ...(state.accepted ? [state.accepted] : [])];
  const protectedSlices = [baseline.draft, ...baseline.previousAccepted, ...(baseline.accepted ? [baseline.accepted] : [])];
  const protectedMarkers = [
    ...protectedPlans.flatMap((plan) => [
    plan.workDate,
    plan.householdTask.title,
    plan.householdTask.date,
    ...householdTasksFor(plan).flatMap((task) => [task.id, task.title, task.date]),
    plan.weeklyShift.title,
    plan.weeklyShift.startTime,
    plan.weeklyShift.endTime,
    plan.householdHandoff.title,
    plan.householdHandoff.time,
    plan.householdHandoff.place,
    plan.householdHandoff.confirmedForDate ?? "",
    ]),
    ...protectedSlices.flatMap((slice) => [slice.workDate, slice.householdTask.title, slice.householdTask.date, ...slice.householdTasks.flatMap((task) => [task.id, task.title, task.date])]),
  ].filter((marker) => marker.trim().length >= 3).map((marker) => marker.toLocaleLowerCase());
  const redactNote = (note: string) => /\b(?:household|pickup|shift|handoff|coverage|school)\b/iu.test(note) ||
    protectedMarkers.some((marker) => note.toLocaleLowerCase().includes(marker))
    ? "Protected household details were removed from the tab-session copy."
    : note;
  const decisionKey = (decision: PlanningDecision) => `${decision.at}\u0000${decision.action}\u0000${decision.note}`;
  const baselineKeys = baseline.decisions.map(decisionKey);
  const currentKeys = state.decisions.map(decisionKey);
  const hasFullBaselinePrefix = currentKeys.length >= baselineKeys.length && baselineKeys.every((key, index) => currentKeys[index] === key);
  let baselinePrefixLength = hasFullBaselinePrefix ? baselineKeys.length : 0;
  if (!hasFullBaselinePrefix) {
    for (let overlap = Math.min(baselineKeys.length, currentKeys.length); overlap > 0; overlap -= 1) {
      const baselineTail = baselineKeys.slice(-overlap);
      if (baselineTail.every((key, index) => currentKeys[index] === key)) {
        baselinePrefixLength = overlap;
        break;
      }
    }
  }
  const newDecisions = state.decisions.slice(baselinePrefixLength).map((decision) => ({ ...decision, note: redactNote(decision.note) }));
  return {
    ...state,
    draft: withHouseholdSlice(state.draft, baseline.draft),
    accepted: state.accepted ? withHouseholdSlice(state.accepted, fallback) : null,
    previousAccepted: state.previousAccepted.map((plan, index) => withHouseholdSlice(plan, baseline.previousAccepted[index] ?? fallback)),
    proposalReason: redactNote(state.proposalReason),
    decisions: [...baseline.decisions.map((decision) => ({ ...decision })), ...newDecisions].slice(-50),
  };
}

export function sameHouseholdPlan(left: HouseholdPlanPayload | null | undefined, right: HouseholdPlanPayload | null | undefined): boolean {
  return Boolean(left && right && JSON.stringify(left) === JSON.stringify(right));
}

export async function readProtectedHouseholdPlan(fetcher: typeof fetch = fetch): Promise<HouseholdPlanSnapshot> {
  const response = await fetcher("/api/v1/household-plan", {
    method: "GET",
    credentials: "same-origin",
    headers: { Accept: "application/json" },
    cache: "no-store",
  });
  if (!response.ok) throw await apiFailure(response);
  let value: unknown;
  try { value = await response.json(); } catch { throw new HouseholdPlanApiError("malformed", "BHG returned an unreadable household-plan snapshot."); }
  if (!isHouseholdPlanSnapshot(value)) throw new HouseholdPlanApiError("malformed", "BHG returned an incomplete household-plan snapshot.");
  return value;
}

export function isVerifiedOwnerSessionStatus(value: unknown, now = Date.now()): boolean {
  if (!value || typeof value !== "object") return false;
  const status = value as { verified?: unknown; expires_at?: unknown };
  if (status.verified !== true) return false;
  if (status.expires_at === undefined) return true;
  if (typeof status.expires_at !== "string") return false;
  const expiresAt = Date.parse(status.expires_at);
  return Number.isFinite(expiresAt) && expiresAt > now;
}

export async function verifyProtectedOwnerSession(fetcher: typeof fetch = fetch): Promise<boolean> {
  const response = await fetcher("/api/v1/owner-session/status", {
    method: "GET",
    credentials: "same-origin",
    headers: { Accept: "application/json" },
    cache: "no-store",
  });
  if (!response.ok) return false;
  try {
    return isVerifiedOwnerSessionStatus(await response.json());
  } catch {
    return false;
  }
}

export async function writeProtectedHouseholdPlan(
  plan: HouseholdPlanPayload,
  expected: HouseholdPlanSnapshot,
  fetcher: typeof fetch = fetch,
): Promise<HouseholdPlanWriteResult> {
  const response = await fetcher("/api/v1/household-plan", {
    method: "PUT",
    credentials: "same-origin",
    headers: { Accept: "application/json", "Content-Type": "application/json" },
    cache: "no-store",
    body: JSON.stringify({
      expected_store_id: expected.store_id,
      expected_store_revision: expected.store_revision,
      expected_plan_revision: expected.plan_revision,
      plan,
    }),
  });
  if (!response.ok) throw await apiFailure(response);
  let value: unknown;
  try { value = await response.json(); } catch { throw new HouseholdPlanApiError("malformed", "BHG saved the plan but returned no readable readback receipt."); }
  if (!isHouseholdPlanWriteResult(value, plan, expected)) throw new HouseholdPlanApiError("malformed", "BHG did not return a matching household-plan readback receipt.");
  return value;
}

export function isHouseholdPlanSnapshot(value: unknown): value is HouseholdPlanSnapshot {
  if (!value || typeof value !== "object") return false;
  const snapshot = value as Partial<HouseholdPlanSnapshot>;
  if (typeof snapshot.owner_binding !== "string" || !/^owner:[a-f0-9]{64}$/u.test(snapshot.owner_binding) ||
      typeof snapshot.store_id !== "string" || snapshot.store_id.length === 0 ||
      !Number.isSafeInteger(snapshot.store_revision) || snapshot.store_revision! < 0 ||
      !Number.isSafeInteger(snapshot.plan_store_revision) || snapshot.plan_store_revision! < 0 ||
      !Number.isSafeInteger(snapshot.plan_revision) || snapshot.plan_revision! < 0) return false;
  if (snapshot.plan === undefined) return snapshot.plan_revision === 0 && snapshot.plan_store_revision === 0 && snapshot.digest === undefined;
  return isHouseholdPlanPayload(snapshot.plan) && typeof snapshot.digest === "string" && /^[a-f0-9]{64}$/u.test(snapshot.digest) &&
    snapshot.plan_revision! > 0 && snapshot.plan_store_revision! > 0 && snapshot.plan_store_revision! <= snapshot.store_revision!;
}

export function isHouseholdPlanWriteResult(
  value: unknown,
  requested: HouseholdPlanPayload,
  expected: HouseholdPlanSnapshot,
): value is HouseholdPlanWriteResult {
  if (!value || typeof value !== "object") return false;
  const result = value as Partial<HouseholdPlanWriteResult>;
  const snapshot = result.snapshot;
  const receipt = result.receipt;
  if (!snapshot || !receipt || !isHouseholdPlanSnapshot(snapshot) || !snapshot.plan || !sameHouseholdPlan(snapshot.plan, requested)) return false;
  return snapshot.owner_binding === expected.owner_binding && snapshot.store_id === expected.store_id &&
    snapshot.plan_revision === expected.plan_revision + 1 && snapshot.plan_store_revision === expected.store_revision + 1 &&
    snapshot.store_revision! >= snapshot.plan_store_revision! && snapshot.digest === receipt.digest &&
    receipt.owner_binding === snapshot.owner_binding && receipt.store_id === snapshot.store_id &&
    receipt.committed_store_revision === snapshot.plan_store_revision && receipt.plan_revision === snapshot.plan_revision;
}

async function apiFailure(response: Response): Promise<HouseholdPlanApiError> {
  const { status } = response;
  let providerMessage = "";
  try {
    const body = await response.clone().json() as { error?: unknown };
    if (typeof body.error === "string") providerMessage = body.error;
  } catch {
    // Status-based errors below remain authoritative when no JSON error exists.
  }
  if (status === 401) return new HouseholdPlanApiError("owner-session", "Sign in through the packaged BHG owner session to use protected household storage. This plan remains in this tab.");
  if (status === 403) return new HouseholdPlanApiError("owner-session", "Protected household storage requires the verified packaged BHG broker and current owner session. This plan remains in this tab.");
  if (status === 409 && providerMessage === "household plan changed; read the current plan before saving") {
    return new HouseholdPlanApiError("conflict", "The protected plan changed. Reopen it and review before saving again.");
  }
  if (status === 409 && (providerMessage.includes("sensitive owner actions are unavailable") || providerMessage === "sensitive owner action could not be verified")) {
    return new HouseholdPlanApiError("capability", "BHG could not verify the protected write capability for this action. The stored plan was not changed.");
  }
  if (status === 409) return new HouseholdPlanApiError("request", "BHG could not authorize this protected household-plan request. The saved plan was not changed.");
  if (status === 400) return new HouseholdPlanApiError("invalid", "BHG could not save these household fields. Review the date, shift, and handoff details.");
  if (status === 503) return new HouseholdPlanApiError("unavailable", "Protected household storage is not qualified or configured in this BHG runtime. This plan remains in this tab.");
  return new HouseholdPlanApiError("request", `Protected household storage returned status ${status}. This plan remains in this tab.`);
}
