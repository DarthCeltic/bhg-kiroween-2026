export type TravelMode = "office" | "home";
export type RouteChoice = "usual" | "toll-free" | "toll";
export type Horizon = "today" | "week" | "month" | "year";

export type PayPeriod = {
  /** Stable local row identity so date edits do not change which paycheck undo refers to. */
  id?: string;
  date: string;
  netPayCents: number;
  protectedBillsCents: number;
  protectedEssentialsCents: number;
  cushionCents: number;
};

export type TripMode = "personal" | "business";

export type TripPlan = {
  id: string;
  mode: TripMode;
  title: string;
  origin: string;
  originTimeZone: string;
  originTimeZoneConfirmed?: boolean;
  destination: string;
  destinationTimeZone: string;
  destinationTimeZoneConfirmed?: boolean;
  flight: {
    reservationStatus: "booked" | "not-booked";
    bookedDepartureDate: string;
    bookedDepartureTime: string;
    plannedDepartureDate: string;
    plannedDepartureTime: string;
    durationMinutes: number;
  };
  hotel: {
    reservationStatus: "booked" | "not-booked";
    name: string;
    scheduledCheckInDate: string;
    scheduledCheckInTime: string;
    proposedCheckInDate: string;
    proposedCheckInTime: string;
  };
  meeting: {
    status: "scheduled" | "tentative";
    title: string;
    scheduledDate: string;
    scheduledTime: string;
    proposedDate: string;
    proposedTime: string;
    durationMinutes: number;
    scheduledFormat: "in-person" | "remote";
    proposedFormat: "in-person" | "remote";
  };
  funding: {
    fareCents: number;
    hotelCents: number;
    groundCents: number;
    savedCents: number;
    dueDate: string;
  };
  followUp: {
    taskAdded: boolean;
    taskTitle: string;
  };
};

export type GoalKind = "annual" | "job" | "training";

export type GoalMilestone = {
  id: string;
  title: string;
  date: string;
  prerequisiteId: string | null;
  done: boolean;
};

export type LongTermGoal = {
  id: string;
  kind: GoalKind;
  title: string;
  targetDate: string;
  sourceNote: string;
  milestones: GoalMilestone[];
};

export type TripReviewFlag = {
  id: "meeting" | "hotel" | "time-zone";
  title: string;
  detail: string;
};

export type PlanningAgendaState = "scheduled" | "ready" | "waiting" | "complete" | "review";

export type PlanningAgendaEntry = {
  id: string;
  date: string;
  time: string | null;
  title: string;
  detail: string;
  state: PlanningAgendaState;
  tripID?: string;
  goalID?: string;
  milestoneID?: string;
  done?: boolean;
};

export type CalendarPlanItem = {
  id: string;
  uidFingerprint: string;
  sourceDigest: string;
  sequence: number;
  title: string;
  location: string;
  date: string;
  time: string;
  timeZone: string;
  scheduledDate?: string;
  scheduledTime?: string;
  durationMinutes?: number | null;
  estimatedDurationMinutes?: number | null;
  previousPlanDate?: string;
  previousPlanTime?: string;
  sourceStatus: "current" | "withdrawn";
  withdrawalReason: string;
  /** Present only for a confirmed transparent all-day source note. */
  dateOnly?: true;
  sourceProvider?: "google_calendar";
};

export type CalendarPlanSource = {
  id: string;
  uidFingerprint: string;
  sourceDigest: string;
  sequence: number | null;
  status: "confirmed" | "tentative" | "cancelled" | "unknown";
  recurring: boolean;
  transparent?: boolean;
  startDate: string;
  startTime: string;
  timeZone: string;
  title: string;
  location: string;
  durationMinutes?: number | null;
  sourceStartsAt?: string;
  sourceEndsAt?: string;
  sourceProvider?: "google_calendar";
  eligibleForPlan: boolean;
  planEligibilityReason: string;
};

export type LocalCalendarSessionSnapshot = {
  version: 1;
  sources: CalendarPlanSource[];
  draftItems: CalendarPlanItem[];
  acceptedItems: CalendarPlanItem[];
};

export const LOCAL_CALENDAR_SESSION_KEY = "bhg.local-calendar-session.v1";
export const LOCAL_CALENDAR_SESSION_CHANGE_EVENT = "bhg:local-calendar-session-change";

export type PlanOrigin = "synthetic-example" | "owner-entered" | "legacy-unknown" | "empty";
export type PlanFieldSource = "synthetic-example" | "owner-entered" | "not-set";

export type WeeklyShift = {
  title: string;
  startTime: string;
  endTime: string;
  endNextDay: boolean;
  source: PlanFieldSource;
};

export type HouseholdHandoff = {
  title: string;
  time: string;
  nextDay: boolean;
  place: string;
  travelMinutes: number;
  source: PlanFieldSource;
  status: "open" | "closed";
  responsibility: "owner" | "other-adult-confirmed";
  confirmedForDate: string | null;
  lastDecision: string;
  lastDecisionAt: string | null;
};

export type WeeklyHandoffAlternative = {
  id: "move-shift-end" | "move-handoff-later";
  time: string;
  nextDay: boolean;
  label: string;
  assumption: string;
};

export type WeeklyHandoffAssessment = {
  configured: boolean;
  validShift: boolean;
  shiftContainsPickupTime: boolean;
  travelOverlapsShift: boolean;
  conflict: boolean;
  coveredByOwnerRecord: boolean;
  leaveByTime: string | null;
  leaveByDayOffset: number | null;
  alternatives: WeeklyHandoffAlternative[];
};

export type PlanningAgendaTripGroup = {
  tripID: string;
  title: string;
  items: PlanningAgendaEntry[];
};

export type PlanningAgenda = {
  referenceDate: string;
  startDate: string;
  endDate: string;
  planningItems: PlanningAgendaEntry[];
  tripGroups: PlanningAgendaTripGroup[];
};

export type TripFundingSummary = {
  targetCents: number;
  remainingCents: number;
  monthsRemaining: number;
  monthlyContributionCents: number;
  deadlinePassed: boolean;
};

export type NextGoalAction = {
  milestoneId: string | null;
  title: string;
  date: string | null;
  state: "ready" | "blocked" | "review" | "complete";
  detail: string;
};

export type WeatherObservation = {
  kind: "synthetic" | "live" | "unavailable";
  source: string;
  sourceURL: string;
  retrievedAt: string | null;
  updatedAt: string | null;
  validFrom: string | null;
  validUntil: string | null;
  timeZone?: string;
  temperatureF: number | null;
  windMph: number | null;
  feelsLikeF: number | null;
  feelsLikeBasis: "owner-entered" | "wind-chill" | null;
  precipitationPercent: number | null;
  summary: string;
  stale: boolean;
  receiptDigest: string | null;
};

export type TodayPlan = {
  origin: PlanOrigin;
  arrivalTime: string;
  safetyBufferMinutes: number;
  parkingWalkMinutes: number;
  usualDriveMinutes: number;
  tollFreeDriveMinutes: number;
  tollDriveMinutes: number;
  tollCostCents: number;
  travelMode: TravelMode;
  routeChoice: RouteChoice;
  workDate: string;
  goal: {
    name: string;
    targetCents: number;
    savedCents: number;
    dueDate: string;
    cadenceDays: number;
    payPeriods: PayPeriod[];
    selectedSchedule: "earlier" | "reserve-first";
  };
  workAppointment: { title: string; time: string; date: string };
  /** Legacy projection retained while older tab and protected records migrate. */
  householdTask: { title: string; date: string; done: boolean };
  householdTasks?: HouseholdTask[];
  weeklyShift: WeeklyShift;
  householdHandoff: HouseholdHandoff;
  trips: TripPlan[];
  longTermGoals: LongTermGoal[];
  calendarItems?: CalendarPlanItem[];
  sourceRefs?: TodayPlanSourceReference[];
  weather: WeatherObservation;
};

export type HouseholdTask = { id: string; title: string; date: string; done: boolean };

export function householdTasksFor(plan: TodayPlan): HouseholdTask[] {
  if (Array.isArray(plan.householdTasks)) {
    const tasks = plan.householdTasks.map((task) => ({ ...task }));
    const first = tasks[0];
    if (!first && plan.householdTask.title.trim()) return [{ id: "legacy-household-task", ...plan.householdTask }];
    if (first && (first.title !== plan.householdTask.title || first.date !== plan.householdTask.date || first.done !== plan.householdTask.done)) {
      tasks[0] = { ...first, ...plan.householdTask };
    }
    return tasks;
  }
  return plan.householdTask.title.trim() ? [{ id: "legacy-household-task", ...plan.householdTask }] : [];
}

export function withHouseholdTasks(plan: TodayPlan, tasks: HouseholdTask[]): TodayPlan {
  const copied = tasks.map((task) => ({ ...task }));
  const first = copied[0];
  return {
    ...plan,
    householdTasks: copied,
    householdTask: first ? { title: first.title, date: first.date, done: first.done } : { title: "", date: plan.workDate, done: false },
  };
}

export function newHouseholdTaskID(): string {
  const randomUUID = globalThis.crypto?.randomUUID?.bind(globalThis.crypto);
  return `household-task-${randomUUID ? randomUUID() : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 14)}`}`;
}

export type TodayPlanSourceReference = {
  sourceID: string;
  version: number;
  sha256: string;
  spanID?: string;
  assertionID?: string;
  assertionVersion?: number;
};

export type ManualProgressEvent = {
  eventID: string;
  amountCents: number;
  date: string;
  source: "owner-entered";
};

export type PlanningDecision = {
  at: string;
  action: "accepted" | "rejected" | "paused" | "resumed" | "progress-recorded" | "undo";
  note: string;
};

export type TodayPlanningState = {
  accepted: TodayPlan | null;
  draft: TodayPlan;
  proposalReason: string;
  paused: boolean;
  previousAccepted: TodayPlan[];
  progressEvents: ManualProgressEvent[];
  decisions: PlanningDecision[];
};

/** Remove account-backed Calendar content from browser-storage copies while
 * leaving the active page-memory plan available for review.
 *
 * This strips provider calendar rows and the explicitly prefixed
 * "Google Calendar source decision:" citations from every plan snapshot. It
 * does not delete household tasks. A display title or location that happens to
 * match a calendar event is not provenance, so an independently authored task
 * survives even when its text coincides with an event. Older household tasks
 * that carry no provenance marker are retained as ambiguous; this helper does
 * not guess whether they were derived from a calendar source and does not
 * claim to purge them. Only the explicitly prefixed Google Calendar decision
 * citations are removed; free-text decisions are left intact because a
 * substring match is not provenance either. */
export function withoutGoogleCalendarPlanItems(state: TodayPlanningState): TodayPlanningState {
  const plans = [state.draft, ...(state.accepted ? [state.accepted] : []), ...state.previousAccepted];
  const providerItems = plans.flatMap((plan) => plan.calendarItems ?? []).filter((item) => item.sourceProvider === "google_calendar");
  const withoutProviderItems = (plan: TodayPlan): TodayPlan => ({
    ...plan,
    calendarItems: (plan.calendarItems ?? []).filter((item) => item.sourceProvider !== "google_calendar"),
  });
  const decisions = state.decisions.filter((decision) => !decision.note.startsWith("Google Calendar source decision:"));
  const proposalReason = providerItems.length > 0 && /calendar/iu.test(state.proposalReason) ? "" : state.proposalReason;
  return {
    ...state,
    accepted: state.accepted ? withoutProviderItems(state.accepted) : null,
    draft: withoutProviderItems(state.draft),
    previousAccepted: state.previousAccepted.map(withoutProviderItems),
    decisions,
    proposalReason,
  };
}

export function withoutGoogleCalendarSessionData(snapshot: LocalCalendarSessionSnapshot): LocalCalendarSessionSnapshot {
  return {
    version: 1,
    sources: snapshot.sources.filter((source) => source.sourceProvider !== "google_calendar"),
    draftItems: snapshot.draftItems.filter((item) => item.sourceProvider !== "google_calendar"),
    acceptedItems: snapshot.acceptedItems.filter((item) => item.sourceProvider !== "google_calendar"),
  };
}

export type SavingsContribution = { date: string; amountCents: number; payPeriodIndex: number };
export type SavingsOption = {
  id: "earlier" | "reserve-first";
  label: string;
  contributions: SavingsContribution[];
  totalByDueCents: number;
  remainingGapCents: number;
  reachedByDueDate: boolean;
  earliestCompletionDate: string | null;
};

export type PaydayPeriodImpact = {
  id: string;
  beforeDate: string;
  afterDate: string;
  beforeWeekStart: string;
  beforeWeekEnd: string;
  afterWeekStart: string;
  afterWeekEnd: string;
  beforeProtectedCents: number;
  afterProtectedCents: number;
  beforeAvailableCents: number;
  afterAvailableCents: number;
  beforeGoalContributionCents: number;
  afterGoalContributionCents: number;
};

export type PaydayWeekImpact = {
  startDate: string;
  endDate: string;
  beforeGoalContributionCents: number;
  afterGoalContributionCents: number;
};

export type PaydayPlanImpact = {
  periods: PaydayPeriodImpact[];
  weeks: PaydayWeekImpact[];
  beforeGoalGapCents: number;
  afterGoalGapCents: number;
  beforeGoalReachedByDueDate: boolean;
  afterGoalReachedByDueDate: boolean;
  beforeGoalDueDate: string;
  afterGoalDueDate: string;
  unchangedLongTermGoals: Array<{ id: string; title: string }>;
};

export type ScopedPlanChoice = {
  weeklyShift?: Partial<TodayPlan["weeklyShift"]>;
  householdHandoff?: Partial<TodayPlan["householdHandoff"]>;
  goal?: Partial<Pick<TodayPlan["goal"], "selectedSchedule">>;
  calendarItems?: CalendarPlanItem[];
};

export const TODAY_PLAN_STORAGE_KEY = "bhg.today-planning-partner.v4";
export const TODAY_PLAN_CHANGE_EVENT = "bhg:today-planning-state-changed";
export const LEGACY_TODAY_PLAN_STORAGE_KEY = "bhg.today-planning-partner.v1";
export const EARLIER_TODAY_PLAN_STORAGE_KEY = "bhg.today-planning-partner.v2";
export const PREVIOUS_TODAY_PLAN_STORAGE_KEY = "bhg.today-planning-partner.v3";

let inMemoryTodayPlanningState: TodayPlanningState | null = null;
let unreadableTabStorageReason = "";
export const INITIAL_SAMPLE_REASON = "Example plan · review and accept to make it yours";

export function isTodayPlanningStorageReplacementRequired(): boolean {
  return Boolean(unreadableTabStorageReason);
}

export function confirmTodayPlanningStorageReplacement(): void {
  unreadableTabStorageReason = "";
}

export const DEFAULT_SYNTHETIC_TRIP_ID = "synthetic-nyc-meeting-trip" as const;

export const DEFAULT_TODAY_PLAN: TodayPlan = {
  origin: "synthetic-example",
  arrivalTime: "08:30",
  safetyBufferMinutes: 10,
  parkingWalkMinutes: 8,
  usualDriveMinutes: 38,
  tollFreeDriveMinutes: 29,
  tollDriveMinutes: 23,
  tollCostCents: 400,
  travelMode: "office",
  routeChoice: "toll-free",
  workDate: "2026-11-16",
  goal: {
    name: "Build the emergency cushion",
    targetCents: 50_000,
    savedCents: 12_000,
    dueDate: "2026-12-18",
    cadenceDays: 14,
    payPeriods: [
      { id: "synthetic-pay-period-1", date: "2026-11-20", netPayCents: 100_000, protectedBillsCents: 70_000, protectedEssentialsCents: 15_000, cushionCents: 5_000 },
      { id: "synthetic-pay-period-2", date: "2026-12-04", netPayCents: 140_000, protectedBillsCents: 95_000, protectedEssentialsCents: 20_000, cushionCents: 11_000 },
      { id: "synthetic-pay-period-3", date: "2026-12-18", netPayCents: 160_000, protectedBillsCents: 110_000, protectedEssentialsCents: 25_000, cushionCents: 9_000 },
    ],
    selectedSchedule: "earlier",
  },
  workAppointment: { title: "Work check-in", time: "08:30", date: "2026-11-16" },
  householdTask: { title: "Put the recycling out", date: "2026-11-16", done: false },
  householdTasks: [{ id: "synthetic-recycling-task", title: "Put the recycling out", date: "2026-11-16", done: false }],
  weeklyShift: { title: "Afternoon shift", startTime: "15:00", endTime: "16:00", endNextDay: false, source: "synthetic-example" },
  householdHandoff: {
    title: "School pickup",
    time: "16:00",
    nextDay: false,
    place: "Main school entrance",
    travelMinutes: 15,
    source: "synthetic-example",
    status: "open",
    responsibility: "owner",
    confirmedForDate: null,
    lastDecision: "Synthetic example · no agreement recorded",
    lastDecisionAt: null,
  },
  trips: [
    {
      id: DEFAULT_SYNTHETIC_TRIP_ID,
      mode: "business",
      title: "New York client meeting",
      origin: "Chicago",
      originTimeZone: "America/Chicago",
      originTimeZoneConfirmed: false,
      destination: "New York",
      destinationTimeZone: "America/New_York",
      destinationTimeZoneConfirmed: false,
      flight: {
        reservationStatus: "booked",
        bookedDepartureDate: "2027-04-15",
        bookedDepartureTime: "18:00",
        plannedDepartureDate: "2027-04-15",
        plannedDepartureTime: "18:00",
        durationMinutes: 130,
      },
      hotel: {
        reservationStatus: "booked",
        name: "Synthetic Midtown hotel",
        scheduledCheckInDate: "2027-04-15",
        scheduledCheckInTime: "16:00",
        proposedCheckInDate: "2027-04-15",
        proposedCheckInTime: "16:00",
      },
      meeting: {
        status: "scheduled",
        title: "In-person client meeting",
        scheduledDate: "2027-04-16",
        scheduledTime: "09:00",
        proposedDate: "2027-04-16",
        proposedTime: "09:00",
        durationMinutes: 60,
        scheduledFormat: "in-person",
        proposedFormat: "in-person",
      },
      funding: {
        fareCents: 45_000,
        hotelCents: 52_000,
        groundCents: 8_000,
        savedCents: 25_000,
        dueDate: "2027-04-01",
      },
      followUp: {
        taskAdded: false,
        taskTitle: "Review any trip conflicts before accepting the proposed itinerary",
      },
    },
  ],
  longTermGoals: [
    {
      id: "synthetic-training-goal",
      kind: "training",
      title: "Complete a project management certificate",
      targetDate: "2027-06-30",
      sourceNote: "Synthetic example · owner-selected training deadline",
      milestones: [
        { id: "compare-programs", title: "Compare two certificate programs", date: "2026-12-10", prerequisiteId: null, done: false },
        { id: "select-program", title: "Choose and enroll in a program", date: "2027-01-15", prerequisiteId: "compare-programs", done: false },
        { id: "finish-course", title: "Finish the course modules", date: "2027-04-30", prerequisiteId: "select-program", done: false },
        { id: "submit-certificate", title: "Submit the certificate application", date: "2027-06-10", prerequisiteId: "finish-course", done: false },
      ],
    },
  ],
  calendarItems: [],
  sourceRefs: [],
  weather: {
    kind: "synthetic",
    source: "Synthetic example · Washington Monument",
    sourceURL: "https://api.weather.gov/gridpoints/LWX/97,71/forecast/hourly",
    retrievedAt: null,
    updatedAt: null,
    validFrom: "2026-11-16T08:00:00-05:00",
    validUntil: "2026-11-16T09:00:00-05:00",
    timeZone: "America/New_York",
    temperatureF: 42,
    windMph: 5,
    feelsLikeF: 42,
    feelsLikeBasis: "owner-entered",
    precipitationPercent: 60,
    summary: "Rain showers",
    stale: false,
    receiptDigest: null,
  },
};

const DEFAULT_STATE: TodayPlanningState = {
  accepted: null,
  draft: DEFAULT_TODAY_PLAN,
  proposalReason: INITIAL_SAMPLE_REASON,
  paused: false,
  previousAccepted: [],
  progressEvents: [],
  decisions: [],
};

export function initialTodayPlanningState(): TodayPlanningState {
  return clone(DEFAULT_STATE);
}

function localISODate(date = new Date()): string {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
}

function blankPlan(origin: "owner-entered" | "empty", workDate = localISODate()): TodayPlan {
  const plan = clone(DEFAULT_TODAY_PLAN);
  plan.origin = origin;
  plan.arrivalTime = "";
  plan.safetyBufferMinutes = 0;
  plan.parkingWalkMinutes = 0;
  plan.usualDriveMinutes = 0;
  plan.tollFreeDriveMinutes = 0;
  plan.tollDriveMinutes = 0;
  plan.tollCostCents = 0;
  plan.travelMode = "home";
  plan.routeChoice = "usual";
  plan.workDate = workDate;
  plan.goal = {
    name: "My savings goal",
    targetCents: 0,
    savedCents: 0,
    dueDate: workDate,
    cadenceDays: 14,
    payPeriods: [{ id: "owner-pay-period-1", date: workDate, netPayCents: 0, protectedBillsCents: 0, protectedEssentialsCents: 0, cushionCents: 0 }],
    selectedSchedule: "earlier",
  };
  plan.workAppointment = { title: "", time: "", date: workDate };
  plan.householdTask = { title: "", date: workDate, done: false };
  plan.householdTasks = [];
  plan.weeklyShift = { title: "", startTime: "", endTime: "", endNextDay: false, source: "not-set" };
  plan.householdHandoff = {
    title: "", time: "", nextDay: false, place: "", travelMinutes: 15, source: "not-set", status: "open", responsibility: "owner",
    confirmedForDate: null,
    lastDecision: "No handoff decision recorded", lastDecisionAt: null,
  };
  plan.trips = [];
  plan.longTermGoals = [];
  plan.calendarItems = [];
  plan.sourceRefs = [];
  plan.weather = {
    kind: "unavailable", source: "No forecast selected", sourceURL: "", retrievedAt: null, updatedAt: null,
    validFrom: null, validUntil: null, temperatureF: null, windMph: null, feelsLikeF: null,
    feelsLikeBasis: null, precipitationPercent: null, summary: "No forecast selected.", stale: true, receiptDigest: null,
  };
  return plan;
}

export function isUntouchedSyntheticExample(state: TodayPlanningState): boolean {
  return state.accepted === null && state.draft.origin === "synthetic-example" && state.proposalReason === INITIAL_SAMPLE_REASON &&
    state.previousAccepted.length === 0 && state.progressEvents.length === 0 && state.decisions.length === 0;
}

export function startOwnPlanFromSyntheticExample(state: TodayPlanningState, workDate = localISODate()): TodayPlanningState {
  const hasSyntheticPlan = state.draft.origin === "synthetic-example" || state.accepted?.origin === "synthetic-example";
  if (!isISODate(workDate) || !hasSyntheticPlan) return state;
  return {
    ...state,
    accepted: null,
    draft: blankPlan("owner-entered", workDate),
    proposalReason: "",
    paused: false,
    previousAccepted: [],
    progressEvents: [],
    decisions: [],
  };
}

export function startOwnPlan(state: TodayPlanningState, workDate = localISODate()): TodayPlanningState {
  const hasPriorUserWork = state.accepted !== null || state.previousAccepted.length > 0 || state.progressEvents.length > 0 || state.decisions.length > 0;
  if (!isISODate(workDate) || hasPriorUserWork || (state.draft.origin !== "empty" && !isUntouchedSyntheticExample(state))) return state;
  return { ...state, accepted: null, draft: blankPlan("owner-entered", workDate), proposalReason: "", paused: false };
}

export function dismissPlanExample(state: TodayPlanningState, workDate = localISODate()): TodayPlanningState {
  if (!isISODate(workDate) || !isUntouchedSyntheticExample(state)) return state;
  return { ...state, accepted: null, draft: blankPlan("empty", workDate), proposalReason: "", paused: false };
}

export function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

export function isISODate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/u.test(value)) return false;
  const date = new Date(value + "T00:00:00.000Z");
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

export function addDays(value: string, amount: number): string {
  if (!isISODate(value) || !Number.isSafeInteger(amount)) return value;
  const date = new Date(value + "T00:00:00.000Z");
  date.setUTCDate(date.getUTCDate() + amount);
  return date.toISOString().slice(0, 10);
}

export function formatMoney(cents: number): string {
  return new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" }).format(cents / 100);
}

export function periodCapacityCents(period: PayPeriod): number {
  return Math.max(0, period.netPayCents - period.protectedBillsCents - period.protectedEssentialsCents - period.cushionCents);
}

export function calculateSavingsOptions(plan: TodayPlan): SavingsOption[] {
  const goal = plan.goal;
  const remaining = Math.max(0, goal.targetCents - goal.savedCents);
  const eligible = goal.payPeriods
    .map((period, index) => ({ period, index, capacity: periodCapacityCents(period) }))
    .filter((entry) => entry.period.date <= goal.dueDate)
    .sort((a, b) => a.period.date.localeCompare(b.period.date));
  const neededByPeriod = eligible.map(() => 0);
  let left = remaining;
  for (const [index, entry] of eligible.entries()) {
    const amount = Math.min(left, entry.capacity);
    neededByPeriod[index] = amount;
    left -= amount;
  }
  const totalCapacity = eligible.reduce((sum, entry) => sum + entry.capacity, 0);
  const remainingGapCents = Math.max(0, remaining - totalCapacity);
  const earliestCompletionDate = completionDate(goal.savedCents, goal.targetCents, goal.payPeriods);
  const earlier = makeOption("earlier", "Save earlier · reach the goal sooner", eligible, neededByPeriod, goal.savedCents, goal.targetCents, remainingGapCents, earliestCompletionDate);

  const shifted = [...neededByPeriod];
  const firstShiftable = shifted.findIndex((amount) => amount > 0);
  if (firstShiftable >= 0) {
    let toMove = Math.min(2_000, shifted[firstShiftable]);
    shifted[firstShiftable] -= toMove;
    for (let index = eligible.length - 1; index > firstShiftable && toMove > 0; index--) {
      const spare = eligible[index].capacity - shifted[index];
      const moved = Math.min(spare, toMove);
      shifted[index] += moved;
      toMove -= moved;
    }
    if (toMove > 0) shifted[firstShiftable] += toMove;
  }
  const heldBack = firstShiftable >= 0 ? neededByPeriod[firstShiftable] - shifted[firstShiftable] : 0;
  const reserveLabel = heldBack > 0 ? "Keep " + formatMoney(heldBack) + " more in the first pay period" : "Keep the same schedule; no capacity can move later";
  const reserveFirst = makeOption("reserve-first", reserveLabel, eligible, shifted, goal.savedCents, goal.targetCents, remainingGapCents, earliestCompletionDate);
  return [earlier, reserveFirst];
}

function makeOption(
  id: SavingsOption["id"],
  label: string,
  eligible: Array<{ period: PayPeriod; index: number; capacity: number }>,
  amounts: number[],
  savedCents: number,
  targetCents: number,
  gapCents: number,
  completionDate: string | null,
): SavingsOption {
  const contributions = eligible.map((entry, index) => ({
    date: entry.period.date,
    amountCents: amounts[index] ?? 0,
    payPeriodIndex: entry.index,
  }));
  const contributionTotal = contributions.reduce((sum, entry) => sum + entry.amountCents, 0);
  let runningTotal = savedCents;
  let targetReachedDate: string | null = null;
  for (const contribution of contributions) {
    runningTotal += contribution.amountCents;
    if (runningTotal >= targetCents && contribution.amountCents > 0) {
      targetReachedDate = contribution.date;
      break;
    }
  }
  return {
    id,
    label,
    contributions,
    totalByDueCents: Math.min(targetCents, savedCents + contributionTotal),
    remainingGapCents: gapCents,
    reachedByDueDate: gapCents === 0,
    earliestCompletionDate: gapCents === 0 ? targetReachedDate : completionDate
  };
}

function completionDate(savedCents: number, targetCents: number, periods: PayPeriod[]): string | null {
  let total = savedCents;
  if (total >= targetCents) return periods[0]?.date ?? null;
  for (const period of [...periods].sort((a, b) => a.date.localeCompare(b.date))) {
    total += periodCapacityCents(period);
    if (total >= targetCents) return period.date;
  }
  return null;
}

export function parseTimeMinutes(value: string): number | null {
  const match = /^(\d{2}):(\d{2})$/u.exec(value);
  if (!match) return null;
  const hours = Number(match[1]);
  const minutes = Number(match[2]);
  if (hours > 23 || minutes > 59) return null;
  return hours * 60 + minutes;
}

function intervalsOverlap(aStart: number, aEnd: number, bStart: number, bEnd: number): boolean {
  return aStart < bEnd && bStart < aEnd;
}

function timeFromMinutes(value: number): string | null {
  if (!Number.isSafeInteger(value) || value < 0 || value >= 24 * 60) return null;
  return `${String(Math.floor(value / 60)).padStart(2, "0")}:${String(value % 60).padStart(2, "0")}`;
}

export function weeklyHandoffAssessment(plan: TodayPlan, shiftOccurrenceDate = plan.workDate): WeeklyHandoffAssessment {
  const shift = plan.weeklyShift;
  const handoff = plan.householdHandoff;
  const handoffOccurrenceDate = isISODate(shiftOccurrenceDate)
    ? addDays(shiftOccurrenceDate, handoff.nextDay ? 1 : 0)
    : "";
  const coveredByOwnerRecord = handoff.responsibility === "other-adult-confirmed" && handoff.confirmedForDate === handoffOccurrenceDate;
  const shiftStart = parseTimeMinutes(shift.startTime);
  const shiftEnd = parseTimeMinutes(shift.endTime);
  const pickup = parseTimeMinutes(handoff.time);
  const configured = isShortText(shift.title, 100) && isShortText(handoff.title, 100) &&
    isShortText(handoff.place, 160) && shiftStart !== null && shiftEnd !== null && pickup !== null;
  if (!configured || shiftStart === null || shiftEnd === null || pickup === null) return {
    configured: false, validShift: false, shiftContainsPickupTime: false, travelOverlapsShift: false,
    conflict: false, coveredByOwnerRecord, leaveByTime: null, leaveByDayOffset: null, alternatives: [],
  };
  const absoluteShiftEnd = shiftEnd + (shift.endNextDay ? 24 * 60 : 0);
  const pickupAt = pickup + (handoff.nextDay ? 24 * 60 : 0);
  const validShift = absoluteShiftEnd > shiftStart && absoluteShiftEnd - shiftStart <= 24 * 60;
  if (!validShift) return {
    configured: true, validShift: false, shiftContainsPickupTime: false, travelOverlapsShift: false,
    conflict: false, coveredByOwnerRecord, leaveByTime: null, leaveByDayOffset: null, alternatives: [],
  };

  const travelStart = pickupAt - handoff.travelMinutes;
  const shiftContainsPickupTime = shiftStart <= pickupAt && pickupAt < absoluteShiftEnd;
  const travelOverlapsShift = handoff.travelMinutes > 0 && intervalsOverlap(shiftStart, absoluteShiftEnd, travelStart, pickupAt);
  const conflict = shiftContainsPickupTime || travelOverlapsShift;
  const alternatives: WeeklyHandoffAlternative[] = [];
  const leaveByDayOffset = Math.floor(travelStart / (24 * 60));
  const normalizedLeaveTime = ((travelStart % (24 * 60)) + (24 * 60)) % (24 * 60);
  const leaveByTime = timeFromMinutes(normalizedLeaveTime);
  if (conflict && travelStart > shiftStart && travelStart < absoluteShiftEnd && leaveByTime && leaveByDayOffset >= 0 && leaveByDayOffset <= 1) {
    alternatives.push({
      id: "move-shift-end",
      time: leaveByTime,
      nextDay: leaveByDayOffset === 1,
      label: `End the shift by ${leaveByTime}${leaveByDayOffset === 1 ? " the next day" : ""}`,
      assumption: "Assumes work or class permits leaving then; the proposed shift still has positive duration.",
    });
  }
  const laterPickup = absoluteShiftEnd + handoff.travelMinutes;
  const laterPickupDayOffset = Math.floor(laterPickup / (24 * 60));
  const laterPickupTime = timeFromMinutes(laterPickup % (24 * 60));
  if (conflict && laterPickupTime && laterPickupDayOffset >= 0 && laterPickupDayOffset <= 1) {
    alternatives.push({
      id: "move-handoff-later",
      time: laterPickupTime,
      nextDay: laterPickupDayOffset === 1,
      label: `Move pickup to ${laterPickupTime}${laterPickupDayOffset === 1 ? " the next day" : ""}`,
      assumption: "Assumes the pickup location or receiving adult can accommodate the later day and time.",
    });
  }
  return {
    configured: true,
    validShift,
    shiftContainsPickupTime,
    travelOverlapsShift,
    conflict,
    coveredByOwnerRecord,
    leaveByTime,
    leaveByDayOffset,
    alternatives,
  };
}

export function isCurrentWeeklyHandoffAlternative(plan: TodayPlan, alternative: WeeklyHandoffAlternative): boolean {
  return weeklyHandoffAssessment(plan).alternatives.some((candidate) =>
    candidate.id === alternative.id && candidate.time === alternative.time && candidate.nextDay === alternative.nextDay,
  );
}

export function ownerPlanHasMeaningfulEntry(plan: TodayPlan): boolean {
  if (plan.origin !== "owner-entered") return false;

  const hasAppointment = isShortText(plan.workAppointment.title.trim(), 100) &&
    parseTimeMinutes(plan.workAppointment.time) !== null && isISODate(plan.workAppointment.date);
  const hasHouseholdTask = householdTasksFor(plan).some((task) => isShortText(task.title.trim(), 140) && isISODate(task.date));
  const hasWorkday = parseTimeMinutes(plan.arrivalTime) !== null && isISODate(plan.workDate);
  const hasSavingsGoal = isShortText(plan.goal.name.trim(), 100) && isISODate(plan.goal.dueDate) &&
    (plan.goal.targetCents > 0 || plan.goal.savedCents > 0);
  const hasPayPeriod = plan.goal.payPeriods.some((period) => isISODate(period.date) &&
    [period.netPayCents, period.protectedBillsCents, period.protectedEssentialsCents, period.cushionCents].some((amount) => isBoundedMoney(amount) && amount > 0));
  const shiftStart = parseTimeMinutes(plan.weeklyShift.startTime);
  const shiftEnd = parseTimeMinutes(plan.weeklyShift.endTime);
  const absoluteShiftEnd = shiftEnd === null ? null : shiftEnd + (plan.weeklyShift.endNextDay ? 24 * 60 : 0);
  const hasShift = isShortText(plan.weeklyShift.title.trim(), 100) && shiftStart !== null && absoluteShiftEnd !== null &&
    absoluteShiftEnd > shiftStart && absoluteShiftEnd - shiftStart <= 24 * 60;
  const hasHandoff = isShortText(plan.householdHandoff.title.trim(), 100) &&
    parseTimeMinutes(plan.householdHandoff.time) !== null && isShortText(plan.householdHandoff.place.trim(), 160);
  const hasTrip = plan.trips.some((trip) => isTripPlan(trip) &&
    trip.title !== (trip.mode === "business" ? "New work trip" : "New personal trip") && trip.origin !== "Origin" && trip.destination !== "Destination");
  const hasLongTermGoal = plan.longTermGoals.some((goal) => isLongTermGoal(goal) && goal.title !== "New goal");

  const hasCalendarEvent = (plan.calendarItems ?? []).some((item) => item.sourceStatus === "current");
  return hasAppointment || hasHouseholdTask || hasWorkday || hasSavingsGoal || hasPayPeriod || hasShift || hasHandoff || hasTrip || hasLongTermGoal || hasCalendarEvent;
}

export function setHouseholdHandoffStatus(plan: TodayPlan, status: "open" | "closed", at = new Date().toISOString()): TodayPlan {
  if (plan.householdHandoff.status === status) return plan;
  return {
    ...plan,
    householdHandoff: {
      ...plan.householdHandoff,
      status,
      lastDecision: status === "closed" ? "Owner closed the handoff record" : "Owner reopened the handoff record",
      lastDecisionAt: at,
    },
  };
}

export function zonedDateTimeToEpoch(date: string, time: string, timeZone: string): number | null {
  const minutes = parseTimeMinutes(time);
  if (!isISODate(date) || minutes === null) return null;
  const [year, month, day] = date.split("-").map(Number);
  const desiredLocal = Date.UTC(year, month - 1, day, Math.floor(minutes / 60), minutes % 60);
  let candidate = desiredLocal;
  try {
    const formatter = new Intl.DateTimeFormat("en-US", {
      timeZone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
      hourCycle: "h23",
    });
    for (let attempt = 0; attempt < 4; attempt++) {
      const parts = Object.fromEntries(formatter.formatToParts(new Date(candidate)).map((part) => [part.type, part.value]));
      const observedLocal = Date.UTC(Number(parts.year), Number(parts.month) - 1, Number(parts.day), Number(parts.hour), Number(parts.minute), Number(parts.second));
      const correction = desiredLocal - observedLocal;
      if (correction === 0) return candidate;
      candidate += correction;
    }
  } catch {
    return null;
  }
  return null;
}

export function formatZonedDateTime(epoch: number, timeZone: string): { date: string; time: string; label: string } | null {
  if (!Number.isFinite(epoch)) return null;
  try {
    const dateParts = Object.fromEntries(new Intl.DateTimeFormat("en-US", {
      timeZone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    }).formatToParts(new Date(epoch)).map((part) => [part.type, part.value]));
    const label = new Intl.DateTimeFormat("en-US", {
      timeZone,
      weekday: "short",
      month: "short",
      day: "numeric",
      year: "numeric",
      hour: "numeric",
      minute: "2-digit",
      timeZoneName: "short",
    }).format(new Date(epoch));
    return {
      date: `${dateParts.year}-${dateParts.month}-${dateParts.day}`,
      time: `${dateParts.hour}:${dateParts.minute}`,
      label,
    };
  } catch {
    return null;
  }
}

export function isValidIanaTimeZone(value: unknown): value is string {
  if (typeof value !== "string" || value.length < 3 || value.length > 100) return false;
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: value });
    return true;
  } catch {
    return false;
  }
}

export function tripArrival(trip: TripPlan): { date: string; time: string; label: string; epoch: number } | null {
  if (trip.originTimeZoneConfirmed !== true || trip.destinationTimeZoneConfirmed !== true ||
      !isValidIanaTimeZone(trip.originTimeZone) || !isValidIanaTimeZone(trip.destinationTimeZone)) return null;
  const departure = zonedDateTimeToEpoch(trip.flight.plannedDepartureDate, trip.flight.plannedDepartureTime, trip.originTimeZone);
  if (departure === null || !Number.isSafeInteger(trip.flight.durationMinutes) || trip.flight.durationMinutes < 1 || trip.flight.durationMinutes > 1440) return null;
  const epoch = departure + trip.flight.durationMinutes * 60_000;
  const arrival = formatZonedDateTime(epoch, trip.destinationTimeZone);
  return arrival ? { ...arrival, epoch } : null;
}

export function tripReviewFlags(trip: TripPlan): TripReviewFlag[] {
  if (trip.originTimeZoneConfirmed !== true || trip.destinationTimeZoneConfirmed !== true ||
      !isValidIanaTimeZone(trip.originTimeZone) || !isValidIanaTimeZone(trip.destinationTimeZone)) {
    return [{ id: "time-zone", title: "Confirm trip time zones", detail: "Choose valid IANA time zones for the origin and destination. BHG will not calculate arrival or meeting conflicts from an unconfirmed city default." }];
  }
  const arrival = tripArrival(trip);
  if (!arrival) return [{ id: "meeting", title: "Review trip times", detail: "The selected local date, time or time zone could not be resolved." }];
  const flags: TripReviewFlag[] = [];
  const meetingEpoch = zonedDateTimeToEpoch(trip.meeting.scheduledDate, trip.meeting.scheduledTime, trip.destinationTimeZone);
  const departureEpoch = zonedDateTimeToEpoch(trip.flight.plannedDepartureDate, trip.flight.plannedDepartureTime, trip.originTimeZone);
  const remoteMeetingOverlapsFlight = trip.meeting.scheduledFormat === "remote" && meetingEpoch !== null && departureEpoch !== null &&
    meetingEpoch < arrival.epoch && meetingEpoch + trip.meeting.durationMinutes * 60_000 > departureEpoch;
  const inPersonMeetingBeforeArrival = trip.meeting.scheduledFormat === "in-person" && meetingEpoch !== null && meetingEpoch < arrival.epoch;
  if (inPersonMeetingBeforeArrival || remoteMeetingOverlapsFlight) {
    flags.push({
      id: "meeting",
      title: remoteMeetingOverlapsFlight ? "Remote meeting overlaps the flight" : "In-person meeting occurs before arrival",
      detail: `${trip.meeting.title} is ${formatZonedDateTime(meetingEpoch!, trip.destinationTimeZone)?.label ?? trip.meeting.scheduledDate + " " + trip.meeting.scheduledTime}; planned arrival is ${arrival.label}. Review the meeting; its scheduled state is unchanged.`,
    });
  }
  const hotelEpoch = zonedDateTimeToEpoch(trip.hotel.scheduledCheckInDate, trip.hotel.scheduledCheckInTime, trip.destinationTimeZone);
  if (hotelEpoch !== null && trip.hotel.scheduledCheckInDate < arrival.date) {
    flags.push({
      id: "hotel",
      title: "Hotel check-in is on an earlier night",
      detail: `${trip.hotel.name} has a ${trip.hotel.reservationStatus} check-in on ${formatZonedDateTime(hotelEpoch, trip.destinationTimeZone)?.label ?? trip.hotel.scheduledCheckInDate + " " + trip.hotel.scheduledCheckInTime}, before the planned arrival ${arrival.label}. Review the date; an ordinary later arrival on the same night does not trigger this warning.`,
    });
  }
  return flags;
}

export function tripMessageDrafts(trip: TripPlan): Array<{ recipient: string; body: string }> {
  const arrival = tripArrival(trip);
  const flags = tripReviewFlags(trip);
  const drafts: Array<{ recipient: string; body: string }> = [];
  if (!arrival) return drafts;
  if (flags.some((flag) => flag.id === "meeting")) {
    const meetingEpoch = zonedDateTimeToEpoch(trip.meeting.scheduledDate, trip.meeting.scheduledTime, trip.destinationTimeZone);
    const scheduledMeeting = meetingEpoch === null ? `${trip.meeting.scheduledDate} ${trip.meeting.scheduledTime}` : formatZonedDateTime(meetingEpoch, trip.destinationTimeZone)?.label ?? trip.meeting.scheduledTime;
    drafts.push({
      recipient: "Meeting organizer",
      body: `Hi, I’m reviewing a possible trip change. The current plan has my ${trip.origin} flight arriving in ${trip.destination} at ${arrival.label}, after the scheduled ${trip.meeting.title} at ${scheduledMeeting}. Could we review the meeting time? I have not changed the flight or calendar event.`,
    });
  }
  if (flags.some((flag) => flag.id === "hotel")) {
    drafts.push({
      recipient: "Hotel",
      body: `Hello, I’m reviewing a possible flight change with a planned arrival in ${trip.destination} at ${arrival.label}. The current ${trip.hotel.reservationStatus} check-in is ${trip.hotel.scheduledCheckInDate} at ${trip.hotel.scheduledCheckInTime} local time. Could you confirm whether the check-in date or late-arrival arrangement needs review? I have not changed the reservation.`,
    });
  }
  return drafts;
}

export function tripFundingSummary(trip: TripPlan, asOfDate = new Date().toISOString().slice(0, 10)): TripFundingSummary {
  const targetCents = trip.funding.fareCents + trip.funding.hotelCents + trip.funding.groundCents;
  const remainingCents = Math.max(0, targetCents - trip.funding.savedCents);
  const deadlinePassed = trip.funding.dueDate < asOfDate;
  const monthsRemaining = deadlinePassed ? 0 : Math.max(1, (Number(trip.funding.dueDate.slice(0, 4)) - Number(asOfDate.slice(0, 4))) * 12 + Number(trip.funding.dueDate.slice(5, 7)) - Number(asOfDate.slice(5, 7)) + 1);
  return { targetCents, remainingCents, monthsRemaining, monthlyContributionCents: monthsRemaining > 0 ? Math.ceil(remainingCents / monthsRemaining) : 0, deadlinePassed };
}

export function planningHorizonRange(horizon: Horizon, referenceDate: string): { startDate: string; endDate: string } | null {
  if (!isISODate(referenceDate)) return null;
  if (horizon === "today") return { startDate: referenceDate, endDate: referenceDate };
  const [year, month, day] = referenceDate.split("-").map(Number);
  if (horizon === "week") {
    const weekday = new Date(Date.UTC(year, month - 1, day)).getUTCDay();
    const startDate = addDays(referenceDate, -((weekday + 6) % 7));
    return { startDate, endDate: addDays(startDate, 6) };
  }
  if (horizon === "month") {
    const startDate = `${referenceDate.slice(0, 7)}-01`;
    const endDate = new Date(Date.UTC(year, month, 0)).toISOString().slice(0, 10);
    return { startDate, endDate };
  }
  return { startDate: `${year}-01-01`, endDate: `${year}-12-31` };
}

function weeklyContributionTotal(option: SavingsOption, range: { startDate: string; endDate: string }): number {
  return option.contributions
    .filter((entry) => isDateInRange(entry.date, range))
    .reduce((sum, entry) => sum + entry.amountCents, 0);
}

export function paydayPlanImpact(accepted: TodayPlan, proposed: TodayPlan): PaydayPlanImpact | null {
  const acceptedByID = new Map<string, { period: PayPeriod; index: number }>();
  const proposedByID = new Map<string, { period: PayPeriod; index: number }>();
  const duplicateAcceptedIDs = new Set<string>();
  const duplicateProposedIDs = new Set<string>();
  accepted.goal.payPeriods.forEach((period, index) => {
    if (!period.id) return;
    if (acceptedByID.has(period.id)) duplicateAcceptedIDs.add(period.id);
    acceptedByID.set(period.id, { period, index });
  });
  proposed.goal.payPeriods.forEach((period, index) => {
    if (!period.id) return;
    if (proposedByID.has(period.id)) duplicateProposedIDs.add(period.id);
    proposedByID.set(period.id, { period, index });
  });

  const beforeOption = calculateSavingsOptions(accepted).find((option) => option.id === accepted.goal.selectedSchedule);
  const afterOption = calculateSavingsOptions(proposed).find((option) => option.id === proposed.goal.selectedSchedule);
  if (!beforeOption || !afterOption) return null;

  const periods: PaydayPeriodImpact[] = [];
  const affectedRanges = new Map<string, { startDate: string; endDate: string }>();
  for (const [id, before] of acceptedByID) {
    if (duplicateAcceptedIDs.has(id) || duplicateProposedIDs.has(id)) continue;
    const after = proposedByID.get(id);
    if (!after || before.period.date === after.period.date) continue;
    const beforeWeek = planningHorizonRange("week", before.period.date);
    const afterWeek = planningHorizonRange("week", after.period.date);
    if (!beforeWeek || !afterWeek) continue;
    affectedRanges.set(beforeWeek.startDate, beforeWeek);
    affectedRanges.set(afterWeek.startDate, afterWeek);
    periods.push({
      id,
      beforeDate: before.period.date,
      afterDate: after.period.date,
      beforeWeekStart: beforeWeek.startDate,
      beforeWeekEnd: beforeWeek.endDate,
      afterWeekStart: afterWeek.startDate,
      afterWeekEnd: afterWeek.endDate,
      beforeProtectedCents: before.period.protectedBillsCents + before.period.protectedEssentialsCents + before.period.cushionCents,
      afterProtectedCents: after.period.protectedBillsCents + after.period.protectedEssentialsCents + after.period.cushionCents,
      beforeAvailableCents: periodCapacityCents(before.period),
      afterAvailableCents: periodCapacityCents(after.period),
      beforeGoalContributionCents: beforeOption.contributions.find((entry) => entry.payPeriodIndex === before.index)?.amountCents ?? 0,
      afterGoalContributionCents: afterOption.contributions.find((entry) => entry.payPeriodIndex === after.index)?.amountCents ?? 0,
    });
  }
  if (periods.length === 0) return null;

  const weeks = [...affectedRanges.values()].sort((left, right) => left.startDate.localeCompare(right.startDate)).map((range) => ({
    ...range,
    beforeGoalContributionCents: weeklyContributionTotal(beforeOption, range),
    afterGoalContributionCents: weeklyContributionTotal(afterOption, range),
  }));
  const proposedGoalsByID = new Map(proposed.longTermGoals.map((goal) => [goal.id, goal]));
  const unchangedLongTermGoals = accepted.longTermGoals
    .filter((goal) => JSON.stringify(goal) === JSON.stringify(proposedGoalsByID.get(goal.id)))
    .map(({ id, title }) => ({ id, title }));

  return {
    periods: periods.sort((left, right) => left.beforeDate.localeCompare(right.beforeDate)),
    weeks,
    beforeGoalGapCents: beforeOption.remainingGapCents,
    afterGoalGapCents: afterOption.remainingGapCents,
    beforeGoalReachedByDueDate: beforeOption.reachedByDueDate,
    afterGoalReachedByDueDate: afterOption.reachedByDueDate,
    beforeGoalDueDate: accepted.goal.dueDate,
    afterGoalDueDate: proposed.goal.dueDate,
    unchangedLongTermGoals,
  };
}

function milestoneAgendaState(goal: LongTermGoal, milestone: GoalMilestone, seen = new Set<string>()): PlanningAgendaState {
  if (milestone.done) return "complete";
  if (!milestone.prerequisiteId) return "ready";
  if (seen.has(milestone.id)) return "review";
  seen.add(milestone.id);
  const prerequisite = goal.milestones.find((item) => item.id === milestone.prerequisiteId);
  if (!prerequisite) return "review";
  if (prerequisite.done) return "ready";
  return milestoneAgendaState(goal, prerequisite, seen) === "review" ? "review" : "waiting";
}

function compareAgendaEntries(a: PlanningAgendaEntry, b: PlanningAgendaEntry): number {
  return a.date.localeCompare(b.date) || (a.time ?? "").localeCompare(b.time ?? "") || a.title.localeCompare(b.title);
}

function isDateInRange(date: string, range: { startDate: string; endDate: string }): boolean {
  return isISODate(date) && date >= range.startDate && date <= range.endDate;
}

function utcWeekday(date: string): number {
  return new Date(`${date}T00:00:00.000Z`).getUTCDay();
}

function weeklyOccurrenceDates(range: { startDate: string; endDate: string }, weekday: number, includePreviousDay: boolean): string[] {
  const dates: string[] = [];
  const startDate = includePreviousDay ? addDays(range.startDate, -1) : range.startDate;
  for (let date = startDate; date <= range.endDate; date = addDays(date, 1)) {
    if (utcWeekday(date) === weekday) dates.push(date);
  }
  return dates;
}

function tripTimeZoneLabel(value: string, confirmed: boolean | undefined): string {
  if (!value) return "time zone not selected";
  return `${value}${confirmed === true ? "" : " · unconfirmed"}`;
}

export function planningAgendaForHorizon(plan: TodayPlan, horizon: Horizon, referenceDate = plan.workDate): PlanningAgenda | null {
  const range = planningHorizonRange(horizon, referenceDate);
  if (!range) return null;
  const planningItems: PlanningAgendaEntry[] = [];
  const selectedSavings = calculateSavingsOptions(plan).find((option) => option.id === plan.goal.selectedSchedule);
  for (const [index, period] of plan.goal.payPeriods.entries()) {
    if (!isDateInRange(period.date, range) || period.netPayCents <= 0) continue;
    const protectedCents = period.protectedBillsCents + period.protectedEssentialsCents + period.cushionCents;
    const projectedSavingsCents = selectedSavings?.contributions.find((entry) => entry.payPeriodIndex === index)?.amountCents ?? 0;
    const source = plan.origin === "synthetic-example" ? "synthetic example" : plan.origin === "owner-entered" ? "owner-entered estimate" : "source not confirmed";
    planningItems.push({
      id: `payday:${period.id ?? `pay-period-${index + 1}`}`,
      date: period.date,
      time: null,
      title: "Expected payday",
      detail: `Unconfirmed ${source} · ${formatMoney(period.netPayCents)} · protected bills, essentials, and cushion ${formatMoney(protectedCents)} · planned savings ${formatMoney(projectedSavingsCents)} if received · no provider confirmation`,
      state: "review",
    });
  }
  if (horizon === "today" || horizon === "week") {
    const weekday = utcWeekday(plan.workDate);
    const handoff = plan.householdHandoff;
    const shiftDates = weeklyOccurrenceDates(range, weekday, handoff.nextDay);
    for (const shiftDate of shiftDates) {
      const handoffDate = addDays(shiftDate, handoff.nextDay ? 1 : 0);
      const assessment = weeklyHandoffAssessment(plan, shiftDate);
      if (isDateInRange(shiftDate, range) && isShortText(plan.weeklyShift.title, 100) && parseTimeMinutes(plan.weeklyShift.startTime) !== null && parseTimeMinutes(plan.weeklyShift.endTime) !== null) {
        const source = plan.weeklyShift.source === "synthetic-example" ? "synthetic example" : plan.weeklyShift.source === "owner-entered" ? "owner-entered" : "source not set";
        const endLabel = `${plan.weeklyShift.endTime}${plan.weeklyShift.endNextDay ? " next day" : ""}`;
        planningItems.push({
          id: "weekly-shift", date: shiftDate, time: plan.weeklyShift.startTime, title: plan.weeklyShift.title,
          detail: `Weekly shift · ${plan.weeklyShift.startTime}–${endLabel} · ${source}`,
          state: assessment.validShift ? "scheduled" : "review",
        });
      }
      if (isDateInRange(handoffDate, range) && isShortText(handoff.title, 100) && parseTimeMinutes(handoff.time) !== null && isShortText(handoff.place, 160)) {
        const responsibility = assessment.coveredByOwnerRecord
          ? `coverage recorded by owner for ${handoffDate}`
          : `owner remains responsible${handoff.confirmedForDate ? `; prior agreement was for ${handoff.confirmedForDate}` : ""}`;
        const lifecycle = handoff.status === "closed" ? "record closed by owner" : "record open";
        const collision = !assessment.configured || !assessment.validShift
          ? `Conflict not evaluated because the shift or handoff details are incomplete; ${responsibility}`
          : assessment.conflict
            ? `${handoff.travelMinutes}-minute travel window or pickup time overlaps the shift; ${responsibility}`
            : `No time overlap; ${responsibility}`;
        const source = handoff.source === "synthetic-example" ? "synthetic example" : handoff.source === "owner-entered" ? "owner-entered" : "source not set";
        const decision = handoff.lastDecision ? `Last decision: ${handoff.lastDecision}` : "No decision recorded";
        planningItems.push({
          id: "weekly-household-handoff", date: handoffDate, time: handoff.time, title: handoff.title,
          detail: `${handoff.place} · ${collision} · ${lifecycle} · ${source} · ${decision}`,
          state: !assessment.configured || !assessment.validShift || assessment.conflict ? "review" : handoff.status === "closed" ? "complete" : "scheduled",
        });
      }
    }
  }
  if (isDateInRange(plan.workAppointment.date, range)) {
    if (plan.workAppointment.title.trim() && parseTimeMinutes(plan.workAppointment.time) !== null) {
      planningItems.push({ id: "work-appointment", date: plan.workAppointment.date, time: plan.workAppointment.time, title: plan.workAppointment.title, detail: "Work appointment · owner-edited plan", state: "scheduled" });
    }
  }
  for (const task of householdTasksFor(plan)) {
    if (isDateInRange(task.date, range) && task.title.trim()) {
      planningItems.push({ id: `household-task:${task.id}`, date: task.date, time: null, title: task.title, detail: "Household task", state: task.done ? "complete" : "ready", done: task.done });
    }
  }
  for (const item of plan.calendarItems ?? []) {
    const scheduledDate = item.scheduledDate ?? item.date;
    const scheduledTime = item.scheduledTime ?? item.time;
    if (item.sourceStatus !== "current" || !isDateInRange(scheduledDate, range)) continue;
    planningItems.push({
      id: `calendar:${item.uidFingerprint}`,
      date: scheduledDate,
      time: scheduledTime || null,
      title: item.title,
      detail: item.dateOnly
        ? `Owner-reviewed date-only calendar note · source marked transparent; no time occupancy or availability inferred · source SHA-256 ${item.sourceDigest} · UID fingerprint ${item.uidFingerprint} · sequence ${item.sequence}${scheduledDate !== item.date ? ` · personal plan date moved from ${item.date}` : ""}`
        : `Owner-reviewed local calendar event${item.location ? ` · ${item.location}` : ""} · ${item.timeZone || "time zone not provided"} · ${item.durationMinutes ? `${item.durationMinutes}-minute source interval` : item.estimatedDurationMinutes ? `${item.estimatedDurationMinutes}-minute owner planning estimate` : "source duration unknown"} · source ${item.sourceDigest.slice(0, 12)}${scheduledDate !== item.date || scheduledTime !== item.time ? ` · personal plan time moved from ${item.date}${item.time ? ` ${item.time}` : ""}` : ""}`,
      state: item.dateOnly ? "ready" : "scheduled",
    });
  }
  if (plan.goal.targetCents > 0 && isDateInRange(plan.goal.dueDate, range)) {
    const complete = plan.goal.savedCents >= plan.goal.targetCents;
    planningItems.push({ id: "savings-goal-target", date: plan.goal.dueDate, time: null, title: plan.goal.name, detail: `Savings goal · ${formatMoney(plan.goal.savedCents)} saved of ${formatMoney(plan.goal.targetCents)}`, state: complete ? "complete" : "ready", done: complete });
  }
  for (const goal of plan.longTermGoals) {
    for (const milestone of goal.milestones) {
      if (!isDateInRange(milestone.date, range)) continue;
      const state = milestoneAgendaState(goal, milestone);
      const prerequisite = milestone.prerequisiteId ? goal.milestones.find((item) => item.id === milestone.prerequisiteId) : null;
      const detail = state === "complete" ? `${goal.kind} goal · ${goal.title} · completed` :
        state === "waiting" ? `${goal.kind} goal · ${goal.title} · waiting for ${prerequisite?.title ?? "its prerequisite"}` :
          state === "review" ? `${goal.kind} goal · ${goal.title} · review the missing or cyclic prerequisite` :
            `${goal.kind} goal · ${goal.title} · next dated step`;
      planningItems.push({ id: `goal:${goal.id}:${milestone.id}`, goalID: goal.id, milestoneID: milestone.id, date: milestone.date, time: null, title: milestone.title, detail, state, done: milestone.done });
    }
  }
  const tripGroups = plan.trips.map((trip) => {
    const items: PlanningAgendaEntry[] = [];
    const originZone = tripTimeZoneLabel(trip.originTimeZone, trip.originTimeZoneConfirmed);
    const destinationZone = tripTimeZoneLabel(trip.destinationTimeZone, trip.destinationTimeZoneConfirmed);
    if (isDateInRange(trip.flight.plannedDepartureDate, range)) items.push({
      id: `trip:${trip.id}:flight`, tripID: trip.id, date: trip.flight.plannedDepartureDate, time: trip.flight.plannedDepartureTime,
      title: "Planned flight", detail: `${trip.origin} local departure · ${originZone}`, state: "scheduled",
    });
    const hotelDate = trip.hotel.reservationStatus === "booked" ? trip.hotel.scheduledCheckInDate : trip.hotel.proposedCheckInDate;
    const hotelTime = trip.hotel.reservationStatus === "booked" ? trip.hotel.scheduledCheckInTime : trip.hotel.proposedCheckInTime;
    if (isDateInRange(hotelDate, range)) items.push({
      id: `trip:${trip.id}:hotel`, tripID: trip.id, date: hotelDate, time: hotelTime,
      title: trip.hotel.reservationStatus === "booked" ? "Booked hotel check-in" : "Proposed hotel check-in",
      detail: `${trip.hotel.name} · destination local · ${destinationZone}`, state: "scheduled",
    });
    if (trip.meeting.status === "scheduled" && isDateInRange(trip.meeting.scheduledDate, range)) items.push({
      id: `trip:${trip.id}:meeting`, tripID: trip.id, date: trip.meeting.scheduledDate, time: trip.meeting.scheduledTime,
      title: trip.meeting.title, detail: `${trip.meeting.scheduledFormat === "in-person" ? "In person" : "Remote"} · scheduled · destination local · ${destinationZone}`, state: "scheduled",
    });
    const funding = tripFundingSummary(trip, referenceDate);
    if (funding.remainingCents > 0 && isDateInRange(trip.funding.dueDate, range)) items.push({
      id: `trip:${trip.id}:funding`, tripID: trip.id, date: trip.funding.dueDate, time: null, title: "Trip fund target",
      detail: `${formatMoney(funding.remainingCents)} remaining · assumptions only`, state: "ready",
    });
    return { tripID: trip.id, title: trip.title, items: items.sort(compareAgendaEntries) };
  }).filter((group) => group.items.length > 0);
  return { referenceDate, ...range, planningItems: planningItems.sort(compareAgendaEntries), tripGroups };
}

export function nextGoalAction(goal: LongTermGoal): NextGoalAction {
  const remaining = goal.milestones.filter((milestone) => !milestone.done).sort((a, b) => a.date.localeCompare(b.date));
  if (remaining.length === 0) return { milestoneId: null, title: "Goal milestones complete", date: goal.targetDate, state: "complete", detail: "Review the result and decide whether to archive or extend this goal." };

  function resolvePrerequisite(milestone: GoalMilestone, seen = new Set<string>()): GoalMilestone | null {
    if (seen.has(milestone.id)) return null;
    seen.add(milestone.id);
    if (!milestone.prerequisiteId) return milestone;
    const prerequisite = goal.milestones.find((item) => item.id === milestone.prerequisiteId);
    if (!prerequisite) return null;
    return prerequisite.done ? milestone : resolvePrerequisite(prerequisite, seen);
  }

  const first = remaining[0]!;
  const ready = resolvePrerequisite(first);
  if (!ready) {
    return { milestoneId: null, title: `Review prerequisite for ${first.title}`, date: first.date, state: "blocked", detail: "The selected prerequisite is missing or forms a cycle. Correct the dependency before relying on this next step." };
  }
  if (ready.date > goal.targetDate) {
    return { milestoneId: ready.id, title: `Review milestone dates for ${goal.title}`, date: goal.targetDate, state: "review", detail: `The next available task, “${ready.title},” is dated after the goal deadline. Move the deadline or revise the milestone dates.` };
  }
  return { milestoneId: ready.id, title: ready.title, date: ready.date, state: "ready", detail: ready.id === first.id ? "This is the next dated task whose prerequisite is complete." : `Complete this prerequisite before “${first.title}.”` };
}

export function createLongTermGoal(kind: GoalKind, title: string, targetDate: string, id = newRecordID("goal")): LongTermGoal {
  const safeTitle = title.trim().slice(0, 100) || "New goal";
  const firstDate = isISODate(targetDate) ? targetDate : addDays(new Date().toISOString().slice(0, 10), 14);
  return {
    id,
    kind,
    title: safeTitle,
    targetDate: firstDate,
    sourceNote: "Owner-entered · add a source or reason for this goal",
    milestones: [{ id: newRecordID("milestone"), title: "Choose the next concrete step", date: firstDate, prerequisiteId: null, done: false }],
  };
}

export function createTrip(mode: TripMode, id = newRecordID("trip")): TripPlan {
  return {
    id,
    mode,
    title: mode === "business" ? "New work trip" : "New personal trip",
    origin: "Origin",
    originTimeZone: "",
    originTimeZoneConfirmed: false,
    destination: "Destination",
    destinationTimeZone: "",
    destinationTimeZoneConfirmed: false,
    flight: { reservationStatus: "not-booked", bookedDepartureDate: "2027-04-15", bookedDepartureTime: "18:00", plannedDepartureDate: "2027-04-15", plannedDepartureTime: "18:00", durationMinutes: 130 },
    hotel: { reservationStatus: "not-booked", name: "Hotel", scheduledCheckInDate: "2027-04-15", scheduledCheckInTime: "16:00", proposedCheckInDate: "2027-04-15", proposedCheckInTime: "16:00" },
    meeting: { status: "tentative", title: "Trip commitment", scheduledDate: "2027-04-16", scheduledTime: "09:00", proposedDate: "2027-04-16", proposedTime: "09:00", durationMinutes: 60, scheduledFormat: "in-person", proposedFormat: "in-person" },
    funding: { fareCents: 0, hotelCents: 0, groundCents: 0, savedCents: 0, dueDate: "2027-04-01" },
    followUp: { taskAdded: false, taskTitle: "Review any trip conflicts before accepting the proposed itinerary" },
  };
}

function newRecordID(prefix: string): string {
  if (typeof crypto !== "undefined" && "randomUUID" in crypto) return `${prefix}-${crypto.randomUUID()}`;
  return `${prefix}-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

export function forecastPeriodCoversAppointment(startTime: string, endTime: string, date: string, time: string, timeZone = "America/New_York"): boolean {
	if (!isValidIanaTimeZone(timeZone)) return false;
	const appointment = zonedDateTimeToEpoch(date, time, timeZone);
  const start = Date.parse(startTime);
  const end = Date.parse(endTime);
  return appointment !== null && Number.isFinite(start) && Number.isFinite(end) && end > start && appointment >= start && appointment < end;
}

export function formatTimeMinutes(value: number): string {
  const normalized = ((Math.trunc(value) % 1440) + 1440) % 1440;
  const hour = Math.floor(normalized / 60);
  const minute = normalized % 60;
  const suffix = hour < 12 ? "AM" : "PM";
  const displayHour = hour % 12 || 12;
  return displayHour + ":" + String(minute).padStart(2, "0") + " " + suffix;
}

export function departureTime(plan: TodayPlan, driveMinutes: number): string | null {
  const arrival = parseTimeMinutes(plan.arrivalTime);
  if (arrival === null || !Number.isSafeInteger(driveMinutes) || driveMinutes < 0) return null;
  const leaveAt = arrival - plan.safetyBufferMinutes - plan.parkingWalkMinutes - driveMinutes;
  const dayOffset = Math.floor(leaveAt / 1440);
  return formatTimeMinutes(leaveAt) + " · " + addDays(plan.workDate, dayOffset);
}

export function selectedDriveMinutes(plan: TodayPlan): number {
  if (plan.routeChoice === "usual") return plan.usualDriveMinutes;
  if (plan.routeChoice === "toll") return plan.tollDriveMinutes;
  return plan.tollFreeDriveMinutes;
}

export function windChillF(temperatureF: number | null, windMph: number | null): number | null {
  if (temperatureF === null || windMph === null || temperatureF > 50 || windMph <= 3) return null;
  const windPower = Math.pow(windMph, 0.16);
  return Math.round(35.74 + 0.6215 * temperatureF - 35.75 * windPower + 0.4275 * temperatureF * windPower);
}

export function outfitAdvice(weather: WeatherObservation): string | null {
  if (weather.kind === "unavailable" || weather.stale || weather.temperatureF === null) return null;
  const calculatedWindChill = weather.feelsLikeBasis === "wind-chill" ? weather.feelsLikeF : windChillF(weather.temperatureF, weather.windMph);
  const feelsLike = weather.feelsLikeF ?? calculatedWindChill;
  const cold = feelsLike !== null ? feelsLike <= 45 : weather.temperatureF <= 45;
  const wet = weather.precipitationPercent !== null && weather.precipitationPercent >= 40 ||
    /rain|showers|drizzle|snow/u.test(weather.summary.toLowerCase());
  if (wet && cold && feelsLike !== null) return "Bring a rain shell and warm layer. The forecast is wet, and the " + (weather.feelsLikeBasis === "owner-entered" ? "example feels-like value" : "feels-like value") + " is about " + feelsLike + "°F.";
  if (wet && cold) return "Bring a rain shell and warm layer. The forecast is wet, and the air temperature is about " + weather.temperatureF + "°F.";
  if (wet) return "Bring a rain shell; the forecast shows precipitation.";
  if (cold) return "Bring a warm layer; the forecast is cold for the trip.";
  return "No extra layer suggestion from this forecast.";
}

export function sourceIsFresh(observation: WeatherObservation, now = Date.now(), maxAgeMs = 3 * 60 * 60 * 1000): boolean {
  if (observation.kind !== "live" || observation.stale || !observation.updatedAt) return false;
  const updated = Date.parse(observation.updatedAt);
  return Number.isFinite(updated) && now >= updated && now - updated <= maxAgeMs;
}

export function makePlanProposal(state: TodayPlanningState, next: TodayPlan, reason: string): TodayPlanningState {
  return { ...state, draft: clone(next), proposalReason: reason };
}

export function proposeCalendarEvent(state: TodayPlanningState, source: CalendarPlanSource): TodayPlanningState {
  const item = calendarPlanItemFromSource(source);
  if (!item) return state;
  const items = [...(state.draft.calendarItems ?? [])];
  const existingIndex = items.findIndex((candidate) => candidate.uidFingerprint === item.uidFingerprint);
  if (existingIndex >= 0) {
    const existing = items[existingIndex];
    if (existing.sourceStatus === "current" && existing.sequence >= item.sequence) return state;
    if (existing.sourceStatus === "withdrawn" && item.sequence <= existing.sequence && /older event sequence|changed without a higher|not eligible/iu.test(existing.withdrawalReason)) return state;
    items[existingIndex] = item;
  } else {
    if (items.length >= 100) return state;
    items.push(item);
  }
  const reason = source.sourceProvider === "google_calendar"
    ? "Google Calendar source proposal is available in this page only. Review its current source and plan fields before accepting; account event details are not written to browser storage."
    : `Proposed a confirmed one-time calendar event for Today. Review its title, date, time zone, and source fingerprint in the calendar section before accepting it. Source SHA-256 ${item.sourceDigest}; event UID fingerprint ${item.uidFingerprint}; sequence ${item.sequence}.`;
  return makePlanProposal(state, { ...state.draft, calendarItems: items },
    reason);
}

export function proposeCalendarEventSchedule(
  state: TodayPlanningState,
  source: CalendarPlanSource,
  scheduledDate: string,
  scheduledTime: string,
  estimatedDurationMinutes: number | null = null,
): TodayPlanningState {
  if (!source.eligibleForPlan || !isISODate(scheduledDate) || !isOptionalTime(scheduledTime) ||
    estimatedDurationMinutes !== null && (!Number.isSafeInteger(estimatedDurationMinutes) || estimatedDurationMinutes < 1 || estimatedDurationMinutes > 1440)) return state;
  const dateOnlyNote = source.transparent === true && source.timeZone === "All day" && source.startTime === "";
  if (dateOnlyNote && scheduledTime !== "") return state;
  const proposed = proposeCalendarEvent(state, source);
  const items = [...(proposed.draft.calendarItems ?? [])];
  const index = items.findIndex((item) => item.uidFingerprint === source.uidFingerprint && item.sourceStatus === "current" &&
    item.sourceDigest === source.sourceDigest && item.sequence === source.sequence);
  if (index < 0) return state;
  const item = items[index];
  if ((item.scheduledDate ?? item.date) === scheduledDate && (item.scheduledTime ?? item.time) === scheduledTime && item.estimatedDurationMinutes === estimatedDurationMinutes) return proposed;
  items[index] = {
    ...item,
    scheduledDate,
    scheduledTime,
    estimatedDurationMinutes: item.durationMinutes === null ? estimatedDurationMinutes : null,
    previousPlanDate: undefined,
    previousPlanTime: undefined,
  };
  const reason = source.sourceProvider === "google_calendar"
    ? "Google Calendar source schedule proposal is held in this page only. Review the source and proposed plan fields before accepting; account event details are not written to browser storage."
    : `Proposed moving “${item.title}” from ${item.date}${item.time ? ` ${item.time} ${item.timeZone}` : ""} to ${scheduledDate}${scheduledTime ? ` ${scheduledTime} ${item.timeZone}` : ""}. Review the affected work or household commitment and the cited local source before accepting. Source SHA-256 ${item.sourceDigest}; UID fingerprint ${item.uidFingerprint}; sequence ${item.sequence}.`;
  return makePlanProposal(proposed, { ...proposed.draft, calendarItems: items },
    reason);
}

export type CalendarScheduleAssessment = {
  affectedCommitments: string[];
  alternativeTime: string | null;
};

export type CalendarAttendanceSource = {
  startDate: string;
  startTime: string;
  timeZone: string;
  durationMinutes?: number | null;
  sourceStartsAt?: string;
  sourceEndsAt?: string;
  startsAt?: string;
  endsAt?: string;
};

export type CalendarAttendanceWindow = {
  status: "unknown" | "full" | "partial" | "at-end" | "ended";
  sourceDurationMinutes: number | null;
  remainingMinutes: number | null;
  sourceStart: { date: string; time: string; label: string } | null;
  sourceEnd: { date: string; time: string; label: string } | null;
};

function calendarSourceInstant(
  raw: string | undefined,
  fallbackDate: string,
  fallbackTime: string,
  fallbackTimeZone: string,
): number | null {
  const value = raw?.trim() ?? "";
  if (/^\d{4}-\d{2}-\d{2}T.*(?:Z|[+-]\d{2}:?\d{2})$/iu.test(value)) {
    const epoch = Date.parse(value);
    if (Number.isFinite(epoch)) return epoch;
  }

  const match = /^(\d{4}-\d{2}-\d{2})[ T](\d{2}:\d{2})(?::\d{2}(?:\.\d+)?)?(?:\s+(.+))?$/u.exec(value);
  const date = match?.[1] ?? fallbackDate;
  const time = match?.[2] ?? fallbackTime;
  const rawTimeZone = match?.[3]?.trim();
  const timeZone = !rawTimeZone || rawTimeZone === "local time" ? fallbackTimeZone : rawTimeZone;
  return zonedDateTimeToEpoch(date, time, timeZone);
}

export function assessCalendarAttendanceWindow(
  source: CalendarAttendanceSource,
  plannedDate: string,
  plannedTime: string,
): CalendarAttendanceWindow {
  const startEpoch = calendarSourceInstant(source.sourceStartsAt ?? source.startsAt, source.startDate, source.startTime, source.timeZone);
  const parsedEndEpoch = calendarSourceInstant(source.sourceEndsAt ?? source.endsAt, "", "", source.timeZone);
  const fallbackDuration = source.durationMinutes;
  const endEpoch = parsedEndEpoch ?? (startEpoch !== null && typeof fallbackDuration === "number" && Number.isSafeInteger(fallbackDuration) && fallbackDuration > 0
    ? startEpoch + Number(fallbackDuration) * 60_000
    : null);
  const sourceStart = startEpoch === null ? null : formatZonedDateTime(startEpoch, source.timeZone);
  const sourceEnd = endEpoch === null ? null : formatZonedDateTime(endEpoch, source.timeZone);
  if (startEpoch === null || endEpoch === null || endEpoch <= startEpoch || !sourceStart || !sourceEnd) {
    return { status: "unknown", sourceDurationMinutes: null, remainingMinutes: null, sourceStart, sourceEnd };
  }

  const sourceDurationMinutes = Math.max(1, Math.ceil((endEpoch - startEpoch) / 60_000));

  const plannedEpoch = zonedDateTimeToEpoch(plannedDate, plannedTime, source.timeZone);
  if (plannedEpoch === null) {
    return { status: "unknown", sourceDurationMinutes, remainingMinutes: null, sourceStart, sourceEnd };
  }

  if (plannedEpoch > endEpoch) {
    return { status: "ended", sourceDurationMinutes, remainingMinutes: 0, sourceStart, sourceEnd };
  }
  if (plannedEpoch === endEpoch) {
    return { status: "at-end", sourceDurationMinutes, remainingMinutes: 0, sourceStart, sourceEnd };
  }
  if (plannedEpoch <= startEpoch) {
    return { status: "full", sourceDurationMinutes, remainingMinutes: sourceDurationMinutes, sourceStart, sourceEnd };
  }
  return {
    status: "partial",
    sourceDurationMinutes,
    remainingMinutes: Math.max(1, Math.ceil((endEpoch - plannedEpoch) / 60_000)),
    sourceStart,
    sourceEnd,
  };
}

export function assessCalendarSchedule(
  plan: TodayPlan,
  date: string,
  time: string,
  durationMinutes: number | null,
  attendanceSource?: CalendarAttendanceSource,
): CalendarScheduleAssessment {
  const start = parseTimeMinutes(time);
  if (!isISODate(date) || start === null || durationMinutes !== null && (!Number.isSafeInteger(durationMinutes) || durationMinutes < 1 || durationMinutes > 1440)) {
    return { affectedCommitments: [], alternativeTime: null };
  }
  const shiftDay = utcWeekday(date) === utcWeekday(plan.workDate);
  const shiftStart = shiftDay ? parseTimeMinutes(plan.weeklyShift.startTime) : null;
  const shiftEndBase = shiftDay ? parseTimeMinutes(plan.weeklyShift.endTime) : null;
  const shiftEnd = shiftEndBase === null ? null : shiftEndBase + (plan.weeklyShift.endNextDay || shiftEndBase <= (shiftStart ?? 0) ? 1440 : 0);
  const hasShift = shiftDay && Boolean(plan.weeklyShift.title.trim()) && shiftStart !== null && shiftEnd !== null;
  const handoffWeekdayDate = plan.householdHandoff.nextDay ? addDays(plan.workDate, 1) : plan.workDate;
  const handoffDay = utcWeekday(date) === utcWeekday(handoffWeekdayDate);
  const handoffTime = parseTimeMinutes(plan.householdHandoff.time);
  const hasHandoff = Boolean(handoffDay && plan.householdHandoff.title.trim() && plan.householdHandoff.place.trim() && handoffTime !== null);
  const handoffStart = hasHandoff ? handoffTime! - plan.householdHandoff.travelMinutes : null;
  const handoffEnd = hasHandoff ? handoffTime! + plan.householdHandoff.travelMinutes : null;
  const overlaps = (aStart: number, aEnd: number, bStart: number, bEnd: number) => aStart < bEnd && bStart < aEnd;
  const affectedAt = (candidate: number, duration = durationMinutes ?? 0) => {
    const candidateEnd = candidate + duration;
    const affected: string[] = [];
    if (hasShift && overlaps(candidate, candidateEnd, shiftStart!, shiftEnd!)) {
      affected.push(`${plan.weeklyShift.title} (${formatTimeMinutes(shiftStart!)}–${formatTimeMinutes(shiftEnd! % 1440)}${shiftEnd! >= 1440 ? " next day" : ""})`);
    }
    if (hasHandoff && overlaps(candidate, candidateEnd, handoffStart!, handoffEnd!)) {
      affected.push(`${plan.householdHandoff.title} and its ${plan.householdHandoff.travelMinutes}-minute travel buffer`);
    }
    return affected;
  };
  const affectedCommitments = durationMinutes === null ? [] : affectedAt(start);
  if (durationMinutes === null) return { affectedCommitments, alternativeTime: null };
  if (affectedCommitments.length === 0) return { affectedCommitments, alternativeTime: null };
  const lastStart = Math.min(20 * 60, 1440 - durationMinutes);
  for (let candidate = Math.max(start + 5, 8 * 60); candidate <= lastStart; candidate += 5) {
    const candidateTime = `${String(Math.floor(candidate / 60)).padStart(2, "0")}:${String(candidate % 60).padStart(2, "0")}`;
    let candidateDuration = durationMinutes;
    if (attendanceSource) {
      const attendance = assessCalendarAttendanceWindow(attendanceSource, date, candidateTime);
      if (attendance.status !== "full" && attendance.status !== "partial") continue;
      candidateDuration = attendance.remainingMinutes ?? candidateDuration;
    }
    if (affectedAt(candidate, candidateDuration).length === 0) return { affectedCommitments, alternativeTime: candidateTime };
  }
  return { affectedCommitments, alternativeTime: null };
}

export function reconcileCalendarPlanState(state: TodayPlanningState, sources: readonly CalendarPlanSource[]): TodayPlanningState {
  const items = state.draft.calendarItems ?? [];
  if (items.length === 0) return state;
  const byUID = new Map<string, CalendarPlanSource[]>();
  for (const source of sources) {
    if (!source.uidFingerprint) continue;
    byUID.set(source.uidFingerprint, [...(byUID.get(source.uidFingerprint) ?? []), source]);
  }
  let updated = 0;
  let withdrawn = 0;
  const nextItems = items.map((item) => {
    const matches = byUID.get(item.uidFingerprint) ?? [];
    if (matches.length !== 1) {
      // A bounded provider window or failed fetch is not evidence that a
      // Google Calendar event was cancelled. Wait for an explicit tombstone.
      if (matches.length === 0 && item.sourceProvider === "google_calendar") return item;
      if (item.sourceStatus === "withdrawn") return item;
      withdrawn += 1;
      return { ...item, sourceStatus: "withdrawn" as const, withdrawalReason: matches.length > 1
        ? "More than one loaded event has this UID fingerprint; the calendar proposal is withdrawn until one current source remains."
        : "The cited event is no longer present in the loaded local calendars." };
    }
    const source = matches[0];
    const sourceDateOnly = source.transparent === true && source.timeZone === "All day" && source.startTime === "";
    if (!source.eligibleForPlan || source.sequence === null) {
      const reason = source.planEligibilityReason || "The current calendar event is not eligible for a dated plan proposal.";
      const sameWithdrawalFacts = item.sourceStatus === "withdrawn" && item.withdrawalReason === reason &&
        item.sourceDigest === source.sourceDigest && item.sequence === (source.sequence ?? item.sequence) &&
        item.date === (source.startDate || item.date) && item.time === source.startTime && item.title === (source.title || item.title);
      if (sameWithdrawalFacts) return item;
      withdrawn += 1;
      return {
        ...item,
        ...(!sameWithdrawalFacts && (item.scheduledDate !== item.date || item.scheduledTime !== item.time)
          ? { previousPlanDate: item.previousPlanDate ?? item.scheduledDate ?? item.date, previousPlanTime: item.previousPlanTime ?? item.scheduledTime ?? item.time }
          : {}),
        sourceDigest: source.sourceDigest,
        sequence: source.sequence ?? item.sequence,
        title: source.title || item.title,
        location: source.location || item.location,
        date: source.startDate || item.date,
        time: source.startTime,
        timeZone: source.timeZone || item.timeZone,
        durationMinutes: source.durationMinutes ?? null,
        dateOnly: undefined,
        sourceStatus: "withdrawn" as const,
        withdrawalReason: reason,
      };
    }
    const sameFacts = item.title === source.title && item.location === source.location && item.date === source.startDate &&
      item.time === source.startTime && item.timeZone === source.timeZone && (item.durationMinutes ?? null) === (source.durationMinutes ?? null);
    if (source.sequence < item.sequence || source.sequence === item.sequence && !sameFacts) {
      const reason = source.sequence < item.sequence
        ? "The loaded calendar has an older event sequence than the cited plan item. The proposal is withdrawn as stale."
        : "The event changed without a higher iCalendar sequence number. The proposal is withdrawn because its revision is ambiguous.";
      if (item.sourceStatus === "withdrawn" && item.withdrawalReason === reason) return item;
      withdrawn += 1;
      return { ...item, sourceStatus: "withdrawn" as const, withdrawalReason: reason };
    }
    const changed = !sameFacts || item.sequence !== source.sequence || item.sourceDigest !== source.sourceDigest ||
      item.sourceStatus !== "current" || item.withdrawalReason !== "" || (item.dateOnly === true) !== sourceDateOnly;
    if (!changed) return item;
    updated += 1;
    return {
      ...item,
      ...(!sameFacts && (item.scheduledDate !== item.date || item.scheduledTime !== item.time)
        ? { previousPlanDate: item.previousPlanDate ?? item.scheduledDate ?? item.date, previousPlanTime: item.previousPlanTime ?? item.scheduledTime ?? item.time }
        : {}),
      sourceDigest: source.sourceDigest,
      sequence: source.sequence,
      title: source.title,
      location: source.location,
      date: source.startDate,
      time: source.startTime,
      timeZone: source.timeZone,
      ...(sameFacts && source.sequence === item.sequence
        ? { scheduledDate: item.scheduledDate ?? item.date, scheduledTime: item.scheduledTime ?? item.time, durationMinutes: source.durationMinutes ?? item.durationMinutes ?? null, estimatedDurationMinutes: item.estimatedDurationMinutes ?? null }
        : { scheduledDate: source.startDate, scheduledTime: source.startTime, durationMinutes: source.durationMinutes ?? null, estimatedDurationMinutes: null }),
      ...(sourceDateOnly ? { dateOnly: true as const } : { dateOnly: undefined }),
      sourceStatus: "current" as const,
      withdrawalReason: "",
    };
  });
  if (JSON.stringify(items) === JSON.stringify(nextItems)) return state;
  const summary = [updated > 0 ? `${updated} event citation or schedule change${updated === 1 ? "" : "s"}` : "", withdrawn > 0 ? `${withdrawn} stale or unsupported event${withdrawn === 1 ? "" : "s"} withdrawn` : ""]
    .filter(Boolean).join("; ");
  return makePlanProposal(state, { ...state.draft, calendarItems: nextItems },
    `The loaded local calendar source changed. ${summary}. Review the current and withdrawn event records before accepting this revision.`);
}

function calendarPlanItemFromSource(source: CalendarPlanSource): CalendarPlanItem | null {
  if (!source.eligibleForPlan || source.status !== "confirmed" || source.recurring || source.sequence === null ||
    !/^[a-f0-9]{64}$/u.test(source.uidFingerprint) || !/^[a-f0-9]{64}$/u.test(source.sourceDigest) ||
    !isISODate(source.startDate) || !isOptionalTime(source.startTime) || !source.title.trim() || source.title.length > 200 || source.location.length > 200) return null;
  return {
    id: source.uidFingerprint,
    uidFingerprint: source.uidFingerprint,
    sourceDigest: source.sourceDigest,
    sequence: source.sequence,
    title: source.title,
    location: source.location,
    date: source.startDate,
    time: source.startTime,
    timeZone: source.timeZone,
    scheduledDate: source.startDate,
    scheduledTime: source.startTime,
    durationMinutes: Number.isSafeInteger(source.durationMinutes) && Number(source.durationMinutes) > 0 ? Number(source.durationMinutes) : null,
    estimatedDurationMinutes: null,
    sourceStatus: "current",
    withdrawalReason: "",
    ...(source.transparent === true && source.timeZone === "All day" && source.startTime === "" ? { dateOnly: true as const } : {}),
    ...(source.sourceProvider ? { sourceProvider: source.sourceProvider } : {}),
  };
}

function appendDecision(state: TodayPlanningState, at: string, action: PlanningDecision["action"], note: string): PlanningDecision[] {
  return [...state.decisions, { at, action, note }].slice(-50);
}

function planForScopedChoice(state: TodayPlanningState): TodayPlan {
  if (state.accepted) return clone(state.accepted);
  if (state.draft.origin === "synthetic-example") return clone(DEFAULT_TODAY_PLAN);
  return blankPlan(state.draft.origin === "empty" ? "empty" : "owner-entered", state.draft.workDate);
}

function applyScopedChoice(plan: TodayPlan, choice: ScopedPlanChoice): TodayPlan {
  const next = clone(plan);
  if (choice.weeklyShift) next.weeklyShift = { ...next.weeklyShift, ...choice.weeklyShift };
  if (choice.householdHandoff) next.householdHandoff = { ...next.householdHandoff, ...choice.householdHandoff };
  if (choice.goal) next.goal = { ...next.goal, ...choice.goal };
  if (choice.calendarItems) next.calendarItems = clone(choice.calendarItems);
  return next;
}

function pendingPlanSections(accepted: TodayPlan, draft: TodayPlan): string[] {
  const names: Record<keyof TodayPlan, string> = {
    origin: "plan setup", arrivalTime: "commute", safetyBufferMinutes: "commute", parkingWalkMinutes: "commute",
    usualDriveMinutes: "commute", tollFreeDriveMinutes: "commute", tollDriveMinutes: "commute", tollCostCents: "commute",
    travelMode: "commute", routeChoice: "commute", workDate: "workday", goal: "savings goal", workAppointment: "workday",
    householdTask: "household tasks", householdTasks: "household tasks", weeklyShift: "shift", householdHandoff: "pickup", trips: "trip", longTermGoals: "long-term goals", calendarItems: "calendar events", sourceRefs: "evidence citations", weather: "forecast",
  };
  const changed = new Set<string>();
  for (const key of Object.keys(accepted) as Array<keyof TodayPlan>) {
    if (JSON.stringify(accepted[key]) !== JSON.stringify(draft[key])) changed.add(names[key]);
  }
  return [...changed];
}

export function acceptScopedPlanChoice(
  state: TodayPlanningState,
  choice: ScopedPlanChoice,
  note: string,
  at = new Date().toISOString(),
): TodayPlanningState {
  if (!state.accepted && state.draft.origin !== "synthetic-example" && choice.calendarItems === undefined) return state;
  if (!state.accepted && state.draft.origin !== "synthetic-example" &&
      !choice.calendarItems?.some((item) => item.sourceStatus === "current")) return state;
  const baseline = planForScopedChoice(state);
  if ((choice.weeklyShift || choice.householdHandoff) && state.draft.workDate !== baseline.workDate) return state;
  if (choice.goal?.selectedSchedule !== undefined && JSON.stringify({ ...baseline.goal, selectedSchedule: "" }) !== JSON.stringify({ ...state.draft.goal, selectedSchedule: "" })) return state;
  const accepted = applyScopedChoice(baseline, choice);
  const draft = applyScopedChoice(state.draft, choice);
  const pending = pendingPlanSections(accepted, draft);
  return {
    ...state,
    accepted,
    draft,
    proposalReason: pending.length ? `Other proposed changes remain for ${pending.join(", ")}. Review each before accepting the rest.` : "",
    previousAccepted: state.accepted ? [...state.previousAccepted, clone(state.accepted)].slice(-10) : state.previousAccepted,
    decisions: appendDecision(state, at, "accepted", note),
  };
}

export function recordScopedPlanRejection(
  state: TodayPlanningState,
  note: string,
  at = new Date().toISOString(),
): TodayPlanningState {
  return { ...state, decisions: appendDecision(state, at, "rejected", note) };
}

export function rejectScopedPlanChoice(
  state: TodayPlanningState,
  choice: ScopedPlanChoice,
  note: string,
  at = new Date().toISOString(),
): TodayPlanningState {
  const draft = applyScopedChoice(state.draft, choice);
  const baseline = state.accepted ?? planForScopedChoice(state);
  const pending = pendingPlanSections(baseline, draft);
  return {
    ...state,
    draft,
    proposalReason: pending.length ? `Other proposed changes remain for ${pending.join(", ")}. Review each before accepting the rest.` : "",
    decisions: appendDecision(state, at, "rejected", note),
  };
}

export function acceptPlan(state: TodayPlanningState, at = new Date().toISOString()): TodayPlanningState {
  const previousAccepted = state.accepted ? [...state.previousAccepted, clone(state.accepted)].slice(-10) : state.previousAccepted;
  const acceptedNote = state.proposalReason.trim() || "Owner accepted the reviewed plan.";
  return {
    ...state,
    accepted: clone(state.draft),
    proposalReason: "",
    previousAccepted,
    decisions: appendDecision(state, at, "accepted", acceptedNote),
  };
}

export function rejectPlan(state: TodayPlanningState, at = new Date().toISOString()): TodayPlanningState {
  return {
    ...state,
    draft: clone(state.accepted ?? DEFAULT_TODAY_PLAN),
    proposalReason: "",
    decisions: appendDecision(state, at, "rejected", "Owner rejected the proposed revision."),
  };
}

export function setPlanPaused(state: TodayPlanningState, paused: boolean, at = new Date().toISOString()): TodayPlanningState {
  return {
    ...state,
    paused,
    decisions: appendDecision(state, at, paused ? "paused" : "resumed", paused ? "Planning recommendations paused by the owner." : "Planning recommendations resumed by the owner."),
  };
}

function preservePendingPlanFields<T>(restored: T, accepted: T, draft: T): T {
  const isRecord = (value: unknown): value is Record<string, unknown> => Boolean(value) && typeof value === "object" && !Array.isArray(value);
  if (Array.isArray(restored) && Array.isArray(accepted) && Array.isArray(draft)) {
    if (JSON.stringify(draft) === JSON.stringify(accepted)) return clone(restored) as T;
    const arrays = [restored, accepted, draft];
    const objectArrays = arrays.every((items) => items.every(isRecord));
    const identityField = (["id", "date"] as const).find((field) => arrays.every((items) => {
      const ids = items.map((item) => isRecord(item) && (typeof item[field] === "string" || typeof item[field] === "number")
        ? `${typeof item[field]}:${String(item[field])}`
        : null);
      return ids.every((id) => id !== null) && new Set(ids).size === ids.length;
    }));
    if (!identityField) {
      if (objectArrays && restored.length === accepted.length && accepted.length === draft.length) {
        return draft.map((item, index) => preservePendingPlanFields(restored[index], accepted[index], item)) as T;
      }
      return clone(draft) as T;
    }
    const identity = (item: unknown): string => {
      const value = (item as Record<string, unknown>)[identityField];
      return `${typeof value}:${String(value)}`;
    };
    const restoredById = new Map(restored.map((item) => [identity(item), item]));
    const acceptedById = new Map(accepted.map((item) => [identity(item), item]));
    const draftById = new Map(draft.map((item) => [identity(item), item]));
    const common = (items: unknown[], other: unknown[]) => {
      const otherIds = new Set(other.map(identity));
      return items.map(identity).filter((id) => otherIds.has(id));
    };
    const draftReordered = JSON.stringify(common(draft, accepted)) !== JSON.stringify(common(accepted, draft));
    if (objectArrays && identityField !== "id" && restored.length === accepted.length && accepted.length === draft.length && !draftReordered) {
      return draft.map((item, index) => preservePendingPlanFields(restored[index], accepted[index], item)) as T;
    }
    const orderedIds = draftReordered
      ? [...draft.map(identity), ...restored.map(identity).filter((id) => !draftById.has(id))]
      : [...restored.map(identity), ...draft.map(identity).filter((id) => !restoredById.has(id))];
    const merged: unknown[] = [];
    for (const id of orderedIds) {
      const restoredItem = restoredById.get(id);
      const acceptedItem = acceptedById.get(id);
      const draftItem = draftById.get(id);
      if (acceptedItem !== undefined && draftItem === undefined) continue;
      if (acceptedItem === undefined && draftItem !== undefined) {
        merged.push(clone(draftItem));
        continue;
      }
      if (acceptedItem !== undefined && draftItem !== undefined) {
        if (JSON.stringify(draftItem) === JSON.stringify(acceptedItem)) {
          if (restoredItem !== undefined) merged.push(clone(restoredItem));
        } else {
          merged.push(preservePendingPlanFields(restoredItem ?? draftItem, acceptedItem, draftItem));
        }
        continue;
      }
      if (restoredItem !== undefined) merged.push(clone(restoredItem));
    }
    return merged as T;
  }
  if (isRecord(restored) && isRecord(accepted) && isRecord(draft)) {
    const merged = clone(restored);
    for (const key of Object.keys(accepted)) {
      if (JSON.stringify(draft[key]) === JSON.stringify(accepted[key])) continue;
      Object.assign(merged, { [key]: preservePendingPlanFields(restored[key], accepted[key], draft[key]) });
    }
    return merged as T;
  }
  return JSON.stringify(draft) === JSON.stringify(accepted) ? clone(restored) : clone(draft);
}

export function undoAcceptedPlan(state: TodayPlanningState, at = new Date().toISOString()): TodayPlanningState {
  const previous = state.previousAccepted[state.previousAccepted.length - 1];
  if (!previous) return state;
  const remaining = state.previousAccepted.slice(0, -1);
  const restored = clone(previous);
  const currentSavedCents = state.accepted?.goal.savedCents ?? state.draft.goal.savedCents;
  restored.goal.savedCents = Math.max(restored.goal.savedCents, currentSavedCents);
  const currentAccepted = state.accepted ?? state.draft;
  const draft = preservePendingPlanFields(restored, currentAccepted, state.draft);
  const pending = pendingPlanSections(restored, draft);
  return {
    ...state,
    accepted: clone(restored),
    draft,
    proposalReason: pending.length ? `Restored the previous accepted plan. Other proposed changes remain for ${pending.join(", ")}; review them before accepting.` : "",
    previousAccepted: remaining,
    decisions: appendDecision(state, at, "undo", "Restored the previous accepted plan revision."),
  };
}

export function recordManualProgress(
  state: TodayPlanningState,
  event: ManualProgressEvent,
  at = new Date().toISOString(),
): { state: TodayPlanningState; recorded: boolean } {
  if (!event.eventID.trim() || !isISODate(event.date) || !Number.isSafeInteger(event.amountCents) || event.amountCents <= 0) {
    return { state, recorded: false };
  }
  if (state.progressEvents.some((item) => item.eventID === event.eventID)) return { state, recorded: false };
  const accepted = state.accepted ? clone(state.accepted) : null;
  if (accepted) accepted.goal.savedCents += event.amountCents;
  const draft = clone(state.draft);
  draft.goal.savedCents += event.amountCents;
  return {
    state: {
      ...state,
      accepted,
      draft,
      progressEvents: [...state.progressEvents, event].slice(-500),
      decisions: appendDecision(state, at, "progress-recorded", "Owner recorded " + formatMoney(event.amountCents) + " as manual goal progress."),
    },
    recorded: true,
  };
}

export function newPayDates(firstDate: string, cadenceDays: number, count = 3): string[] {
  if (!isISODate(firstDate) || !Number.isSafeInteger(cadenceDays) || cadenceDays < 1 || cadenceDays > 366 || count < 1 || count > 24) return [];
  return Array.from({ length: count }, (_, index) => addDays(firstDate, cadenceDays * index));
}

export type StorageReadResult = { state: TodayPlanningState | null; error: string };

function withStablePayPeriodIDs(state: TodayPlanningState): TodayPlanningState {
  const normalizePlan = (plan: TodayPlan): TodayPlan => {
    const seen = new Set<string>();
    const payPeriods = plan.goal.payPeriods.map((period, index) => {
      let id = period.id && !seen.has(period.id) ? period.id : `pay-period-${index + 1}`;
      let suffix = 2;
      while (seen.has(id)) id = `pay-period-${index + 1}-${suffix++}`;
      seen.add(id);
      return { ...period, id };
    });
    return { ...withHouseholdTasks(plan, householdTasksFor(plan)), goal: { ...plan.goal, payPeriods }, calendarItems: (plan.calendarItems ?? []).map((item) => ({ ...item })) };
  };
  const referenceSource = state.accepted ?? state.draft;
  const referencePlan = normalizePlan(referenceSource);
  const alignPlan = (plan: TodayPlan): TodayPlan => {
    if (plan === referenceSource) return referencePlan;
    const reference = referencePlan.goal.payPeriods;
    const periods = plan.goal.payPeriods;
    const ids: Array<string | undefined> = periods.map(() => undefined);
    const usedReference = new Set<number>();
    const referenceIndexByID = new Map(reference.map((period, index) => [period.id!, index]));
    periods.forEach((period, index) => {
      if (!period.id) return;
      const referenceIndex = referenceIndexByID.get(period.id);
      ids[index] = period.id;
      if (referenceIndex !== undefined) usedReference.add(referenceIndex);
    });
    const matchBy = (keyFor: (period: PayPeriod) => string) => {
      const referenceBuckets = new Map<string, number[]>();
      const periodBuckets = new Map<string, number[]>();
      reference.forEach((period, index) => {
        if (usedReference.has(index)) return;
        const key = keyFor(period);
        referenceBuckets.set(key, [...(referenceBuckets.get(key) ?? []), index]);
      });
      periods.forEach((period, index) => {
        if (ids[index]) return;
        const key = keyFor(period);
        periodBuckets.set(key, [...(periodBuckets.get(key) ?? []), index]);
      });
      for (const [key, periodIndexes] of periodBuckets) {
        const referenceIndexes = referenceBuckets.get(key);
        if (periodIndexes.length !== 1 || referenceIndexes?.length !== 1) continue;
        const periodIndex = periodIndexes[0];
        const referenceIndex = referenceIndexes[0];
        ids[periodIndex] = reference[referenceIndex].id;
        usedReference.add(referenceIndex);
      }
    };
    const fullValues = (period: PayPeriod) => JSON.stringify([
      period.date, period.netPayCents, period.protectedBillsCents, period.protectedEssentialsCents, period.cushionCents,
    ]);
    const amounts = (period: PayPeriod) => JSON.stringify([
      period.netPayCents, period.protectedBillsCents, period.protectedEssentialsCents, period.cushionCents,
    ]);
    matchBy(fullValues);
    matchBy(amounts);
    matchBy((period) => period.date);
    if (periods.length === reference.length) {
      periods.forEach((period, index) => {
        if (ids[index] || usedReference.has(index)) return;
        const referencePeriod = reference[index];
        const matchingAmounts = [
          period.netPayCents === referencePeriod.netPayCents,
          period.protectedBillsCents === referencePeriod.protectedBillsCents,
          period.protectedEssentialsCents === referencePeriod.protectedEssentialsCents,
          period.cushionCents === referencePeriod.cushionCents,
        ].filter(Boolean).length;
        if (matchingAmounts >= 2) {
          ids[index] = referencePeriod.id;
          usedReference.add(index);
        }
      });
    }
    const usedIDs = new Set<string>();
    const payPeriods = periods.map((period, index) => {
      let id = ids[index] ?? period.id ?? "pay-period-added-" + (index + 1) + "-" + period.date;
      let suffix = 2;
      while (usedIDs.has(id)) id = "pay-period-added-" + (index + 1) + "-" + period.date + "-" + suffix++;
      usedIDs.add(id);
      return { ...period, id };
    });
    return { ...withHouseholdTasks(plan, householdTasksFor(plan)), goal: { ...plan.goal, payPeriods }, calendarItems: (plan.calendarItems ?? []).map((item) => ({ ...item })) };
  };
  return {
    ...state,
    draft: alignPlan(state.draft),
    accepted: state.accepted ? alignPlan(state.accepted) : null,
    previousAccepted: state.previousAccepted.map(alignPlan),
  };
}

export function readTodayPlanningState(storage?: Pick<Storage, "getItem"> | null): StorageReadResult {
  if (storage === undefined && inMemoryTodayPlanningState) {
    return { state: clone(inMemoryTodayPlanningState), error: unreadableTabStorageReason };
  }
  const unreadable = (error: string): StorageReadResult => {
    if (storage === undefined) unreadableTabStorageReason = error;
    return { state: null, error };
  };
  try {
    const availableStorage = storage === undefined
      ? typeof window === "undefined" ? null : window.sessionStorage
      : storage;
    if (!availableStorage) return { state: null, error: "" };
    const saved = availableStorage.getItem(TODAY_PLAN_STORAGE_KEY);
    if (saved !== null) {
      const parsed: unknown = JSON.parse(saved);
      if (!isPlanningState(parsed)) return unreadable("The saved plan has an unsupported shape. It was left untouched; review the saved item before continuing.");
      const safeParsed = withoutGoogleCalendarPlanItems(withStablePayPeriodIDs(clone(parsed)));
      let privacyNotice = "";
      if (JSON.stringify(parsed) !== JSON.stringify(safeParsed)) {
        try {
          const writable = availableStorage as Pick<Storage, "getItem"> & Partial<Pick<Storage, "setItem">>;
          if (typeof writable.setItem !== "function") throw new Error("session storage cannot be updated");
          writable.setItem(TODAY_PLAN_STORAGE_KEY, JSON.stringify(safeParsed));
        } catch {
          privacyNotice = "Saved Google Calendar details were hidden from this plan but could not be removed from the older browser record. Clear the browser session before another owner uses it.";
        }
      }
      if (isUntouchedSyntheticExample(parsed)) {
        const previous = availableStorage.getItem(PREVIOUS_TODAY_PLAN_STORAGE_KEY);
        if (previous !== null) {
          const parsedPrevious: unknown = JSON.parse(previous);
          const migratedPrevious = migratePreviousPlanningState(parsedPrevious);
          if (migratedPrevious) return { state: withoutGoogleCalendarPlanItems(withStablePayPeriodIDs(migratedPrevious)), error: privacyNotice || "Earlier tab-session work was carried forward. Its original v3 record remains unchanged; agreement scope follows the saved pickup date." };
        }
      }
      return { state: safeParsed, error: privacyNotice };
    }
    const previous = availableStorage.getItem(PREVIOUS_TODAY_PLAN_STORAGE_KEY);
    if (previous !== null) {
      const parsedPrevious: unknown = JSON.parse(previous);
      const migratedPrevious = migratePreviousPlanningState(parsedPrevious);
      if (!migratedPrevious) return unreadable("The earlier saved plan has an unsupported shape. It was left untouched; review it before continuing.");
      return { state: withStablePayPeriodIDs(migratedPrevious), error: "Earlier tab-session work was carried forward. Its original v3 record remains unchanged; agreement scope follows the saved pickup date." };
    }
    const earlier = availableStorage.getItem(EARLIER_TODAY_PLAN_STORAGE_KEY);
    if (earlier !== null) {
      const parsedEarlier: unknown = JSON.parse(earlier);
      const migratedEarlier = migrateEarlierPlanningState(parsedEarlier);
      if (!migratedEarlier) return unreadable("The earlier saved plan has an unsupported shape. It was left untouched; review it before continuing.");
      return { state: withStablePayPeriodIDs(migratedEarlier), error: "Earlier tab-session work was carried forward. Its original v2 record remains unchanged; new shift and handoff fields start unset." };
    }
    const legacy = availableStorage.getItem(LEGACY_TODAY_PLAN_STORAGE_KEY);
    if (legacy === null) return { state: null, error: "" };
    const parsedLegacy: unknown = JSON.parse(legacy);
    const migrated = migrateLegacyPlanningState(parsedLegacy);
    if (!migrated) return unreadable("The earlier saved plan has an unsupported shape. It was left untouched; start your own plan or dismiss the synthetic example.");
    return { state: withStablePayPeriodIDs(migrated), error: "Earlier tab-session work was carried forward. Its original v1 record remains unchanged; new shift and handoff fields start unset." };
  } catch {
    return unreadable("The saved plan could not be read. It was left untouched; review the saved item before continuing.");
  }
}

export function writeTodayPlanningState(state: TodayPlanningState, storage?: Pick<Storage, "setItem"> | null, sourceId?: string): boolean {
  const usesTabMemory = (storage === undefined || storage === null) && typeof window !== "undefined";
  if (!isPlanningState(state)) return false;
  const persistedState = withStablePayPeriodIDs(state);
  if (!isPlanningState(persistedState)) return false;
  if (usesTabMemory) inMemoryTodayPlanningState = clone(persistedState);
  let dispatchChange = usesTabMemory;
  let persisted = false;
  const tabWriteBlocked = storage === null || storage === undefined && isTodayPlanningStorageReplacementRequired();
  if (!tabWriteBlocked) {
    try {
      const availableStorage = storage === undefined
        ? typeof window === "undefined" ? null : window.sessionStorage
        : storage;
      if (!availableStorage) throw new Error("session storage is unavailable");
      if (typeof window !== "undefined" && availableStorage === window.sessionStorage) dispatchChange = true;
      availableStorage.setItem(TODAY_PLAN_STORAGE_KEY, JSON.stringify(withoutGoogleCalendarPlanItems(persistedState)));
      persisted = true;
    } catch {
      persisted = false;
    }
  }
  if (dispatchChange && typeof window !== "undefined") {
    try {
      window.dispatchEvent(new CustomEvent(TODAY_PLAN_CHANGE_EVENT, { detail: { sourceId } }));
    } catch {
      // The in-memory state remains available to mounted views if event dispatch is unavailable.
    }
  }
  return persisted;
}

function sameKeys(value: Record<string, unknown>, keys: string[]): boolean {
  return Object.keys(value).sort().join("|") === [...keys].sort().join("|");
}

function isBoundedMoney(value: unknown): value is number {
  return Number.isSafeInteger(value) && Number(value) >= 0 && Number(value) <= 10_000_000_000;
}

function isPlanningState(value: unknown): value is TodayPlanningState {
  return isPlanningStateWith(value, isTodayPlan);
}

function isLegacyPlanningState(value: unknown): value is TodayPlanningState {
  return isPlanningStateWith(value, isLegacyV1TodayPlan);
}

function isPreviousPlanningState(value: unknown): value is TodayPlanningState {
  return isPlanningStateWith(value, isLegacyV3TodayPlan);
}

function isEarlierPlanningState(value: unknown): value is TodayPlanningState {
  return isPlanningStateWith(value, isLegacyV2TodayPlan);
}

function isPlanningStateWith(value: unknown, validatePlan: (value: unknown) => boolean): value is TodayPlanningState {
  if (!value || typeof value !== "object") return false;
  const state = value as Record<string, unknown>;
  if (!sameKeys(state, ["accepted", "draft", "proposalReason", "paused", "previousAccepted", "progressEvents", "decisions"])) return false;
  const plans = [state.draft, ...(Array.isArray(state.previousAccepted) ? state.previousAccepted : [])];
  if (state.accepted !== null) plans.push(state.accepted);
  if (typeof state.proposalReason !== "string" || typeof state.paused !== "boolean" ||
      !Array.isArray(state.previousAccepted) || state.previousAccepted.length > 10 ||
      !Array.isArray(state.progressEvents) || state.progressEvents.length > 500 ||
      !Array.isArray(state.decisions) || state.decisions.length > 50) return false;
  if (!plans.every(validatePlan)) return false;
  if (!state.progressEvents.every((item) => {
    if (!item || typeof item !== "object") return false;
    const event = item as Record<string, unknown>;
    return sameKeys(event, ["eventID", "amountCents", "date", "source"]) &&
      typeof event.eventID === "string" && event.eventID.length > 0 &&
      isBoundedMoney(event.amountCents) && Number(event.amountCents) > 0 &&
      typeof event.date === "string" && isISODate(event.date) && event.source === "owner-entered";
  })) return false;
  return state.decisions.every((item) => {
    if (!item || typeof item !== "object") return false;
    const decision = item as Record<string, unknown>;
    return sameKeys(decision, ["at", "action", "note"]) &&
      typeof decision.at === "string" && Number.isFinite(Date.parse(decision.at)) &&
      ["accepted", "rejected", "paused", "resumed", "progress-recorded", "undo"].includes(String(decision.action)) &&
      typeof decision.note === "string";
  });
}

function isLegacyV1TodayPlan(value: unknown): value is TodayPlan {
  if (!value || typeof value !== "object") return false;
  const plan = value as Record<string, unknown>;
  if (!sameKeys(plan, ["arrivalTime", "safetyBufferMinutes", "parkingWalkMinutes", "usualDriveMinutes", "tollFreeDriveMinutes", "tollDriveMinutes", "tollCostCents", "travelMode", "routeChoice", "workDate", "goal", "workAppointment", "householdTask", "weather"])) return false;
  return isLegacyV2TodayPlan({ ...plan, trips: [], longTermGoals: [] });
}

function migrateLegacyPlanningState(value: unknown): TodayPlanningState | null {
  if (!isLegacyPlanningState(value)) return null;
  const addLegacyFields = (plan: TodayPlan): TodayPlan => ({
    ...clone(plan),
    trips: [],
    longTermGoals: [],
    ...emptyHandoffFields(),
  });
  return {
    ...clone(value),
    accepted: value.accepted ? addLegacyFields(value.accepted) : null,
    draft: addLegacyFields(value.draft),
    previousAccepted: value.previousAccepted.map(addLegacyFields),
  };
}

function migratePreviousPlanningState(value: unknown): TodayPlanningState | null {
  if (!isPreviousPlanningState(value)) return null;
  const addAgreementDate = (plan: TodayPlan): TodayPlan => {
    const savedPlan = clone(plan);
    if (!Object.prototype.hasOwnProperty.call(savedPlan.householdHandoff, "confirmedForDate")) savedPlan.householdHandoff.confirmedForDate = null;
    return savedPlan;
  };
  return {
    ...clone(value),
    accepted: value.accepted ? addAgreementDate(value.accepted) : null,
    draft: addAgreementDate(value.draft),
    previousAccepted: value.previousAccepted.map(addAgreementDate),
  };
}

function migrateEarlierPlanningState(value: unknown): TodayPlanningState | null {
  if (!isEarlierPlanningState(value)) return null;
  const addCurrentFields = (plan: TodayPlan): TodayPlan => ({ ...clone(plan), ...emptyHandoffFields() });
  return {
    ...clone(value),
    accepted: value.accepted ? addCurrentFields(value.accepted) : null,
    draft: addCurrentFields(value.draft),
    previousAccepted: value.previousAccepted.map(addCurrentFields),
  };
}

function emptyHandoffFields(): Pick<TodayPlan, "origin" | "weeklyShift" | "householdHandoff"> {
  return {
    origin: "legacy-unknown",
    weeklyShift: { title: "", startTime: "", endTime: "", endNextDay: false, source: "not-set" },
    householdHandoff: {
      title: "", time: "", nextDay: false, place: "", travelMinutes: 15, source: "not-set", status: "open", responsibility: "owner",
      confirmedForDate: null,
      lastDecision: "No handoff decision recorded", lastDecisionAt: null,
    },
  };
}

function isLegacyV2TodayPlan(value: unknown): value is TodayPlan {
  if (!value || typeof value !== "object") return false;
  const plan = value as Record<string, unknown>;
  if (!sameKeys(plan, ["arrivalTime", "safetyBufferMinutes", "parkingWalkMinutes", "usualDriveMinutes", "tollFreeDriveMinutes", "tollDriveMinutes", "tollCostCents", "travelMode", "routeChoice", "workDate", "goal", "workAppointment", "householdTask", "trips", "longTermGoals", "weather"])) return false;
  return isTodayPlan({ ...plan, ...emptyHandoffFields() });
}

function isLegacyV3TodayPlan(value: unknown): value is TodayPlan {
  if (!value || typeof value !== "object") return false;
  const plan = value as Record<string, unknown>;
  if (!sameKeys(plan, ["origin", "arrivalTime", "safetyBufferMinutes", "parkingWalkMinutes", "usualDriveMinutes", "tollFreeDriveMinutes", "tollDriveMinutes", "tollCostCents", "travelMode", "routeChoice", "workDate", "goal", "workAppointment", "householdTask", "weeklyShift", "householdHandoff", "trips", "longTermGoals", "weather"])) return false;
  if (!plan.householdHandoff || typeof plan.householdHandoff !== "object") return false;
  const handoff = plan.householdHandoff as Record<string, unknown>;
  const priorKeys = ["title", "time", "nextDay", "place", "travelMinutes", "source", "status", "responsibility", "lastDecision", "lastDecisionAt"];
  const scopedKeys = [...priorKeys.slice(0, 8), "confirmedForDate", ...priorKeys.slice(8)];
  if (!sameKeys(handoff, priorKeys) && !sameKeys(handoff, scopedKeys)) return false;
  const normalizedHandoff = Object.prototype.hasOwnProperty.call(handoff, "confirmedForDate")
    ? handoff
    : { ...handoff, confirmedForDate: null };
  return isTodayPlan({ ...plan, householdHandoff: normalizedHandoff });
}

function isTodayPlan(value: unknown): value is TodayPlan {
  if (!value || typeof value !== "object") return false;
  const plan = value as Record<string, unknown>;
  const planKeys = ["origin", "arrivalTime", "safetyBufferMinutes", "parkingWalkMinutes", "usualDriveMinutes", "tollFreeDriveMinutes", "tollDriveMinutes", "tollCostCents", "travelMode", "routeChoice", "workDate", "goal", "workAppointment", "householdTask", "weeklyShift", "householdHandoff", "trips", "longTermGoals"];
  const requiredKeys = [...planKeys, "weather"];
  const optionalKeys = new Set(["sourceRefs", "calendarItems", "householdTasks"]);
  if (requiredKeys.some((key) => !Object.prototype.hasOwnProperty.call(plan, key)) ||
      Object.keys(plan).some((key) => !requiredKeys.includes(key) && !optionalKeys.has(key))) return false;
  const goal = plan.goal as Record<string, unknown> | null;
  const appointment = plan.workAppointment as Record<string, unknown> | null;
  const task = plan.householdTask as Record<string, unknown> | null;
  const weather = plan.weather as Record<string, unknown> | null;
  if (!goal || !appointment || !task || !weather || !Array.isArray(plan.trips) || plan.trips.length > 20 || !Array.isArray(plan.longTermGoals) || plan.longTermGoals.length > 50 ||
      plan.calendarItems !== undefined && (!Array.isArray(plan.calendarItems) || plan.calendarItems.length > 100 || !plan.calendarItems.every(isCalendarPlanItem))) return false;
  if (plan.householdTasks !== undefined && (!Array.isArray(plan.householdTasks) || plan.householdTasks.length > 100 || !plan.householdTasks.every(isHouseholdTask) ||
      new Set((plan.householdTasks as HouseholdTask[]).map((item) => item.id)).size !== plan.householdTasks.length)) return false;
  const periods = goal.payPeriods;
  return ["synthetic-example", "owner-entered", "legacy-unknown", "empty"].includes(String(plan.origin)) &&
    isOptionalTime(plan.arrivalTime) &&
    ["office", "home"].includes(String(plan.travelMode)) &&
    ["usual", "toll-free", "toll"].includes(String(plan.routeChoice)) &&
    typeof plan.workDate === "string" && isISODate(plan.workDate) &&
    [plan.safetyBufferMinutes, plan.parkingWalkMinutes, plan.usualDriveMinutes, plan.tollFreeDriveMinutes, plan.tollDriveMinutes].every((n) => Number.isSafeInteger(n) && Number(n) >= 0 && Number(n) <= 360) &&
    isBoundedMoney(plan.tollCostCents) &&
    sameKeys(goal, ["name", "targetCents", "savedCents", "dueDate", "cadenceDays", "payPeriods", "selectedSchedule"]) &&
    typeof goal.name === "string" && goal.name.length > 0 &&
    isBoundedMoney(goal.targetCents) && isBoundedMoney(goal.savedCents) &&
    typeof goal.dueDate === "string" && isISODate(goal.dueDate) &&
    Number.isSafeInteger(goal.cadenceDays) && Number(goal.cadenceDays) >= 1 && Number(goal.cadenceDays) <= 366 &&
    ["earlier", "reserve-first"].includes(String(goal.selectedSchedule)) &&
    Array.isArray(periods) && periods.length > 0 && periods.length <= 24 &&
    periods.every((period) => {
      if (!period || typeof period !== "object") return false;
      const item = period as Record<string, unknown>;
      const keys = ["date", "netPayCents", "protectedBillsCents", "protectedEssentialsCents", "cushionCents"];
      return (sameKeys(item, keys) || sameKeys(item, [...keys, "id"])) &&
        (item.id === undefined || typeof item.id === "string" && item.id.length > 0 && item.id.length <= 120) &&
        typeof item.date === "string" && isISODate(item.date) &&
        [item.netPayCents, item.protectedBillsCents, item.protectedEssentialsCents, item.cushionCents].every(isBoundedMoney);
    }) &&
    new Set(periods.map((period) => typeof (period as Record<string, unknown>).id === "string" ? (period as Record<string, unknown>).id : null)
      .filter((id): id is string => id !== null)).size === periods.filter((period) => typeof (period as Record<string, unknown>).id === "string").length &&
    sameKeys(appointment, ["title", "time", "date"]) && typeof appointment.title === "string" &&
    isOptionalTime(appointment.time) &&
    typeof appointment.date === "string" && isISODate(appointment.date) &&
    sameKeys(task, ["title", "date", "done"]) && typeof task.title === "string" &&
    typeof task.date === "string" && isISODate(task.date) && typeof task.done === "boolean" &&
    isWeeklyShift(plan.weeklyShift) && isHouseholdHandoff(plan.householdHandoff) &&
    plan.trips.every(isTripPlan) && plan.longTermGoals.every(isLongTermGoal) &&
    (plan.sourceRefs === undefined || Array.isArray(plan.sourceRefs) && plan.sourceRefs.length <= 128 && plan.sourceRefs.every(isTodayPlanSourceReference)) &&
    (plan.calendarItems === undefined || new Set((plan.calendarItems as CalendarPlanItem[]).map((item) => item.uidFingerprint)).size === plan.calendarItems.length) &&
    (sameKeys(weather, ["kind", "source", "sourceURL", "retrievedAt", "updatedAt", "validFrom", "validUntil", "temperatureF", "windMph", "feelsLikeF", "feelsLikeBasis", "precipitationPercent", "summary", "stale", "receiptDigest"]) ||
      sameKeys(weather, ["kind", "source", "sourceURL", "retrievedAt", "updatedAt", "validFrom", "validUntil", "timeZone", "temperatureF", "windMph", "feelsLikeF", "feelsLikeBasis", "precipitationPercent", "summary", "stale", "receiptDigest"])) &&
    ["synthetic", "live", "unavailable"].includes(String(weather.kind)) &&
    typeof weather.source === "string" && typeof weather.sourceURL === "string" &&
    (weather.timeZone === undefined || isValidIanaTimeZone(weather.timeZone)) &&
    [weather.retrievedAt, weather.updatedAt, weather.validFrom, weather.validUntil].every((v) => v === null || (typeof v === "string" && Number.isFinite(Date.parse(v)))) &&
    [weather.temperatureF, weather.windMph, weather.feelsLikeF, weather.precipitationPercent].every((v) => v === null || (typeof v === "number" && Number.isFinite(v))) &&
    (weather.feelsLikeBasis === null || weather.feelsLikeBasis === "owner-entered" || weather.feelsLikeBasis === "wind-chill") &&
    typeof weather.summary === "string" && typeof weather.stale === "boolean" &&
    (weather.receiptDigest === null || typeof weather.receiptDigest === "string");
}

function isHouseholdTask(value: unknown): value is HouseholdTask {
  if (!value || typeof value !== "object") return false;
  const task = value as Record<string, unknown>;
  return sameKeys(task, ["id", "title", "date", "done"]) &&
    typeof task.id === "string" && /^[A-Za-z0-9][A-Za-z0-9._:-]{0,119}$/u.test(task.id) &&
    typeof task.title === "string" && task.title.length <= 140 &&
    typeof task.date === "string" && isISODate(task.date) && typeof task.done === "boolean" &&
    (!task.done || task.title.trim().length > 0);
}

function isCalendarPlanItem(value: unknown): value is CalendarPlanItem {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const item = value as Record<string, unknown>;
  const legacyKeys = ["id", "uidFingerprint", "sourceDigest", "sequence", "title", "location", "date", "time", "timeZone", "sourceStatus", "withdrawalReason"];
  const scheduledKeys = [...legacyKeys, "scheduledDate", "scheduledTime", "durationMinutes", "estimatedDurationMinutes"];
  const revisionKeys = [...scheduledKeys, "previousPlanDate", "previousPlanTime"];
  const providerKeys = [...revisionKeys, "sourceProvider"];
  const dateOnlyKeySets = [
    [...scheduledKeys, "dateOnly"],
    [...revisionKeys, "dateOnly"],
    [...providerKeys, "dateOnly"],
    [...scheduledKeys, "dateOnly", "sourceProvider"],
  ];
  const legacy = sameKeys(item, legacyKeys);
  const scheduled = sameKeys(item, scheduledKeys) || sameKeys(item, revisionKeys);
  const withProvider = sameKeys(item, [...scheduledKeys, "sourceProvider"]) || sameKeys(item, providerKeys);
  const withDateOnly = dateOnlyKeySets.some((keys) => sameKeys(item, keys));
  return (legacy || scheduled || withProvider || withDateOnly) &&
    typeof item.id === "string" && /^[a-f0-9]{64}$/u.test(item.id) &&
    typeof item.uidFingerprint === "string" && item.uidFingerprint === item.id &&
    typeof item.sourceDigest === "string" && /^[a-f0-9]{64}$/u.test(item.sourceDigest) &&
    Number.isSafeInteger(item.sequence) && Number(item.sequence) >= 0 && Number(item.sequence) <= 999_999_999 &&
    typeof item.title === "string" && item.title.length > 0 && item.title.length <= 200 &&
    typeof item.location === "string" && item.location.length <= 200 &&
    typeof item.date === "string" && isISODate(item.date) &&
    isOptionalTime(item.time) && typeof item.timeZone === "string" && item.timeZone.length <= 100 &&
    (legacy || typeof item.scheduledDate === "string" && isISODate(item.scheduledDate) && isOptionalTime(item.scheduledTime) &&
      (item.durationMinutes === null || Number.isSafeInteger(item.durationMinutes) && Number(item.durationMinutes) >= 1 && Number(item.durationMinutes) <= 1440) &&
      (item.estimatedDurationMinutes === null || Number.isSafeInteger(item.estimatedDurationMinutes) && Number(item.estimatedDurationMinutes) >= 1 && Number(item.estimatedDurationMinutes) <= 1440) &&
      (item.previousPlanDate === undefined || typeof item.previousPlanDate === "string" && isISODate(item.previousPlanDate)) &&
      (item.previousPlanTime === undefined || isOptionalTime(item.previousPlanTime))) &&
    (item.sourceStatus === "current" || item.sourceStatus === "withdrawn") &&
    typeof item.withdrawalReason === "string" && item.withdrawalReason.length <= 300 &&
    (item.sourceStatus === "current" ? item.withdrawalReason === "" : item.withdrawalReason.length > 0) &&
    (item.dateOnly === undefined || item.dateOnly === true && item.time === "" && item.scheduledTime === "") &&
    (item.sourceProvider === undefined || item.sourceProvider === "google_calendar");
}

export type LocalCalendarSessionRead = { snapshot: LocalCalendarSessionSnapshot | null; error: string };

export function readLocalCalendarSessionSnapshot(storage?: (Pick<Storage, "getItem"> & Partial<Pick<Storage, "setItem">>) | null): LocalCalendarSessionRead {
  try {
    const availableStorage = storage === undefined ? (typeof window === "undefined" ? null : window.sessionStorage) : storage;
    if (!availableStorage) return { snapshot: null, error: "" };
    const serialized = availableStorage.getItem(LOCAL_CALENDAR_SESSION_KEY);
    if (serialized === null) return { snapshot: null, error: "" };
    const parsed: unknown = JSON.parse(serialized);
    if (!isLocalCalendarSessionSnapshot(parsed)) return { snapshot: null, error: "The saved calendar session has an unsupported shape. It was left untouched; review the source files before replacing it." };
    const safeSnapshot = withoutGoogleCalendarSessionData(parsed);
    if (JSON.stringify(parsed) !== JSON.stringify(safeSnapshot)) {
      try {
        if (typeof availableStorage.setItem !== "function") throw new Error("session storage cannot be updated");
        availableStorage.setItem(LOCAL_CALENDAR_SESSION_KEY, JSON.stringify(safeSnapshot));
      } catch {
        return { snapshot: safeSnapshot, error: "Saved Google Calendar details were hidden from this page but could not be removed from the older browser record. Clear the browser session before another owner uses it." };
      }
    }
    return { snapshot: clone(safeSnapshot), error: "" };
  } catch {
    return { snapshot: null, error: "The saved calendar session could not be read. It was left untouched; review the saved item before continuing." };
  }
}

export function writeLocalCalendarSessionSnapshot(
  snapshot: LocalCalendarSessionSnapshot,
  storage?: Pick<Storage, "setItem"> | null,
): boolean {
  if (!isLocalCalendarSessionSnapshot(snapshot)) return false;
  try {
    const availableStorage = storage === undefined ? (typeof window === "undefined" ? null : window.sessionStorage) : storage;
    if (!availableStorage) return false;
    const safeSnapshot = withoutGoogleCalendarSessionData(snapshot);
    availableStorage.setItem(LOCAL_CALENDAR_SESSION_KEY, JSON.stringify(safeSnapshot));
    if (JSON.stringify(snapshot) === JSON.stringify(safeSnapshot) && typeof window !== "undefined" && availableStorage === window.sessionStorage) {
      window.dispatchEvent(new CustomEvent(LOCAL_CALENDAR_SESSION_CHANGE_EVENT));
    }
    return true;
  } catch {
    return false;
  }
}

function isLocalCalendarSessionSnapshot(value: unknown): value is LocalCalendarSessionSnapshot {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const snapshot = value as Record<string, unknown>;
  return sameKeys(snapshot, ["version", "sources", "draftItems", "acceptedItems"]) && snapshot.version === 1 &&
    Array.isArray(snapshot.sources) && snapshot.sources.length <= 400 && snapshot.sources.every(isCalendarPlanSource) &&
    Array.isArray(snapshot.draftItems) && snapshot.draftItems.length <= 100 && snapshot.draftItems.every(isCalendarPlanItem) &&
    Array.isArray(snapshot.acceptedItems) && snapshot.acceptedItems.length <= 100 && snapshot.acceptedItems.every(isCalendarPlanItem) &&
    new Set((snapshot.sources as CalendarPlanSource[]).map((source) => source.id)).size === snapshot.sources.length &&
    new Set((snapshot.draftItems as CalendarPlanItem[]).map((item) => item.uidFingerprint)).size === snapshot.draftItems.length &&
    new Set((snapshot.acceptedItems as CalendarPlanItem[]).map((item) => item.uidFingerprint)).size === snapshot.acceptedItems.length;
}

function isCalendarPlanSource(value: unknown): value is CalendarPlanSource {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const source = value as Record<string, unknown>;
  const requiredKeys = ["id", "uidFingerprint", "sourceDigest", "sequence", "status", "recurring", "startDate", "startTime", "timeZone", "title", "location", "durationMinutes", "eligibleForPlan", "planEligibilityReason"];
  const optionalKeys = ["sourceStartsAt", "sourceEndsAt", "transparent", "sourceProvider"];
  const keys = Object.keys(source);
  return requiredKeys.every((key) => Object.prototype.hasOwnProperty.call(source, key)) && keys.every((key) => requiredKeys.includes(key) || optionalKeys.includes(key)) &&
    typeof source.id === "string" && source.id.length > 0 && source.id.length <= 600 &&
    typeof source.uidFingerprint === "string" && (source.uidFingerprint === "" || /^[a-f0-9]{64}$/u.test(source.uidFingerprint)) &&
    typeof source.sourceDigest === "string" && /^[a-f0-9]{64}$/u.test(source.sourceDigest) &&
    (source.sequence === null || Number.isSafeInteger(source.sequence) && Number(source.sequence) >= 0 && Number(source.sequence) <= 999_999_999) &&
    ["confirmed", "tentative", "cancelled", "unknown"].includes(String(source.status)) && typeof source.recurring === "boolean" &&
    typeof source.startDate === "string" && (source.startDate === "" || isISODate(source.startDate)) && isOptionalTime(source.startTime) &&
    typeof source.timeZone === "string" && source.timeZone.length <= 100 && typeof source.title === "string" && source.title.length <= 200 &&
    typeof source.location === "string" && source.location.length <= 200 && (source.durationMinutes === null || Number.isSafeInteger(source.durationMinutes) && Number(source.durationMinutes) >= 1 && Number(source.durationMinutes) <= 1440) &&
    (source.sourceStartsAt === undefined || typeof source.sourceStartsAt === "string" && source.sourceStartsAt.length <= 300) &&
    (source.sourceEndsAt === undefined || typeof source.sourceEndsAt === "string" && source.sourceEndsAt.length <= 300) &&
    (source.transparent === undefined || typeof source.transparent === "boolean") &&
    (source.sourceProvider === undefined || source.sourceProvider === "google_calendar") &&
    typeof source.eligibleForPlan === "boolean" && typeof source.planEligibilityReason === "string" && source.planEligibilityReason.length <= 300;
}

function isTodayPlanSourceReference(value: unknown): value is TodayPlanSourceReference {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const reference = value as Record<string, unknown>;
  const requiredKeys = ["sourceID", "version", "sha256"];
  const allowedKeys = [...requiredKeys, "spanID", "assertionID", "assertionVersion"];
  if (!requiredKeys.every((key) => Object.prototype.hasOwnProperty.call(reference, key)) ||
      Object.keys(reference).some((key) => !allowedKeys.includes(key))) return false;
  const token = (candidate: unknown): candidate is string => typeof candidate === "string" && /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/u.test(candidate);
  return token(reference.sourceID) && Number.isSafeInteger(reference.version) && Number(reference.version) >= 1 &&
    typeof reference.sha256 === "string" && /^[a-f0-9]{64}$/u.test(reference.sha256) &&
    (reference.spanID === undefined || token(reference.spanID)) &&
    (reference.assertionID === undefined || token(reference.assertionID) && Number.isSafeInteger(reference.assertionVersion) && Number(reference.assertionVersion) >= 1) &&
    (reference.assertionID !== undefined || reference.assertionVersion === undefined);
}

function isOptionalTime(value: unknown): value is string {
  return typeof value === "string" && (value === "" || parseTimeMinutes(value) !== null);
}

function isWeeklyShift(value: unknown): value is WeeklyShift {
  if (!value || typeof value !== "object") return false;
  const shift = value as Record<string, unknown>;
  return sameKeys(shift, ["title", "startTime", "endTime", "endNextDay", "source"]) &&
    typeof shift.title === "string" && shift.title.length <= 100 && isOptionalTime(shift.startTime) && isOptionalTime(shift.endTime) && typeof shift.endNextDay === "boolean" &&
    ["not-set", "owner-entered", "synthetic-example"].includes(String(shift.source));
}

function isHouseholdHandoff(value: unknown): value is HouseholdHandoff {
  if (!value || typeof value !== "object") return false;
  const handoff = value as Record<string, unknown>;
  return sameKeys(handoff, ["title", "time", "nextDay", "place", "travelMinutes", "source", "status", "responsibility", "confirmedForDate", "lastDecision", "lastDecisionAt"]) &&
    typeof handoff.title === "string" && handoff.title.length <= 100 && isOptionalTime(handoff.time) && typeof handoff.nextDay === "boolean" &&
    typeof handoff.place === "string" && handoff.place.length <= 160 &&
    Number.isSafeInteger(handoff.travelMinutes) && Number(handoff.travelMinutes) >= 0 && Number(handoff.travelMinutes) <= 180 &&
    ["not-set", "owner-entered", "synthetic-example"].includes(String(handoff.source)) &&
    ["open", "closed"].includes(String(handoff.status)) &&
    ["owner", "other-adult-confirmed"].includes(String(handoff.responsibility)) &&
    (handoff.confirmedForDate === null || (typeof handoff.confirmedForDate === "string" && isISODate(handoff.confirmedForDate))) &&
    typeof handoff.lastDecision === "string" && handoff.lastDecision.length <= 250 &&
    (handoff.lastDecisionAt === null || (typeof handoff.lastDecisionAt === "string" && Number.isFinite(Date.parse(handoff.lastDecisionAt))));
}

function isShortText(value: unknown, maxLength = 140): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= maxLength;
}

function isTripPlan(value: unknown): value is TripPlan {
  if (!value || typeof value !== "object") return false;
  const trip = value as Record<string, unknown>;
  const baseKeys = ["id", "mode", "title", "origin", "originTimeZone", "destination", "destinationTimeZone", "flight", "hotel", "meeting", "funding", "followUp"];
  const optionalKeys = ["originTimeZoneConfirmed", "destinationTimeZoneConfirmed"];
  if (!baseKeys.every((key) => Object.prototype.hasOwnProperty.call(trip, key)) ||
      Object.keys(trip).some((key) => !baseKeys.includes(key) && !optionalKeys.includes(key)) ||
      optionalKeys.some((key) => Object.prototype.hasOwnProperty.call(trip, key) && typeof trip[key] !== "boolean")) return false;
  const originZoneValid = trip.originTimeZone === "" ? trip.originTimeZoneConfirmed !== true : isValidIanaTimeZone(trip.originTimeZone);
  const destinationZoneValid = trip.destinationTimeZone === "" ? trip.destinationTimeZoneConfirmed !== true : isValidIanaTimeZone(trip.destinationTimeZone);
  const flight = trip.flight as Record<string, unknown> | null;
  const hotel = trip.hotel as Record<string, unknown> | null;
  const meeting = trip.meeting as Record<string, unknown> | null;
  const funding = trip.funding as Record<string, unknown> | null;
  const followUp = trip.followUp as Record<string, unknown> | null;
  return isShortText(trip.id, 160) && ["personal", "business"].includes(String(trip.mode)) && isShortText(trip.title, 100) &&
    isShortText(trip.origin, 100) && originZoneValid && isShortText(trip.destination, 100) && destinationZoneValid &&
    Boolean(flight && sameKeys(flight, ["reservationStatus", "bookedDepartureDate", "bookedDepartureTime", "plannedDepartureDate", "plannedDepartureTime", "durationMinutes"]) &&
      ["booked", "not-booked"].includes(String(flight.reservationStatus)) &&
      typeof flight.bookedDepartureDate === "string" && isISODate(flight.bookedDepartureDate) && typeof flight.bookedDepartureTime === "string" && parseTimeMinutes(flight.bookedDepartureTime) !== null &&
      typeof flight.plannedDepartureDate === "string" && isISODate(flight.plannedDepartureDate) && typeof flight.plannedDepartureTime === "string" && parseTimeMinutes(flight.plannedDepartureTime) !== null &&
      Number.isSafeInteger(flight.durationMinutes) && Number(flight.durationMinutes) >= 1 && Number(flight.durationMinutes) <= 1440) &&
    Boolean(hotel && sameKeys(hotel, ["reservationStatus", "name", "scheduledCheckInDate", "scheduledCheckInTime", "proposedCheckInDate", "proposedCheckInTime"]) && ["booked", "not-booked"].includes(String(hotel.reservationStatus)) &&
      isShortText(hotel.name, 120) && typeof hotel.scheduledCheckInDate === "string" && isISODate(hotel.scheduledCheckInDate) && typeof hotel.scheduledCheckInTime === "string" && parseTimeMinutes(hotel.scheduledCheckInTime) !== null &&
      typeof hotel.proposedCheckInDate === "string" && isISODate(hotel.proposedCheckInDate) && typeof hotel.proposedCheckInTime === "string" && parseTimeMinutes(hotel.proposedCheckInTime) !== null) &&
    Boolean(meeting && sameKeys(meeting, ["status", "title", "scheduledDate", "scheduledTime", "proposedDate", "proposedTime", "durationMinutes", "scheduledFormat", "proposedFormat"]) && ["scheduled", "tentative"].includes(String(meeting.status)) &&
      isShortText(meeting.title, 120) && typeof meeting.scheduledDate === "string" && isISODate(meeting.scheduledDate) && typeof meeting.scheduledTime === "string" && parseTimeMinutes(meeting.scheduledTime) !== null &&
      typeof meeting.proposedDate === "string" && isISODate(meeting.proposedDate) && typeof meeting.proposedTime === "string" && parseTimeMinutes(meeting.proposedTime) !== null &&
      Number.isSafeInteger(meeting.durationMinutes) && Number(meeting.durationMinutes) >= 1 && Number(meeting.durationMinutes) <= 1440 &&
      ["in-person", "remote"].includes(String(meeting.scheduledFormat)) && ["in-person", "remote"].includes(String(meeting.proposedFormat))) &&
    Boolean(funding && sameKeys(funding, ["fareCents", "hotelCents", "groundCents", "savedCents", "dueDate"]) &&
      [funding.fareCents, funding.hotelCents, funding.groundCents, funding.savedCents].every(isBoundedMoney) && typeof funding.dueDate === "string" && isISODate(funding.dueDate)) &&
    Boolean(followUp && sameKeys(followUp, ["taskAdded", "taskTitle"]) && typeof followUp.taskAdded === "boolean" && isShortText(followUp.taskTitle, 180));
}

function isLongTermGoal(value: unknown): value is LongTermGoal {
  if (!value || typeof value !== "object") return false;
  const goal = value as Record<string, unknown>;
  if (!sameKeys(goal, ["id", "kind", "title", "targetDate", "sourceNote", "milestones"]) || !Array.isArray(goal.milestones) || goal.milestones.length > 50) return false;
  const milestones = goal.milestones as unknown[];
  const ids = new Set<string>();
  for (const value of milestones) {
    if (!value || typeof value !== "object") return false;
    const item = value as Record<string, unknown>;
    if (!sameKeys(item, ["id", "title", "date", "prerequisiteId", "done"]) || !isShortText(item.id, 160) || !isShortText(item.title, 160) ||
        typeof item.date !== "string" || !isISODate(item.date) || !(item.prerequisiteId === null || isShortText(item.prerequisiteId, 160)) || typeof item.done !== "boolean" || ids.has(item.id)) return false;
    ids.add(item.id);
  }
  return isShortText(goal.id, 160) && ["annual", "job", "training"].includes(String(goal.kind)) && isShortText(goal.title, 100) &&
    typeof goal.targetDate === "string" && isISODate(goal.targetDate) && typeof goal.sourceNote === "string" && goal.sourceNote.length <= 500;
}
