import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { parseLifePulseCalendarFiles, type LifePulseCalendarEvent } from "./life-pulse-calendar";
import { CONNECTION_CAPABILITIES, connectionReadinessLabel } from "./connection-capability";
import { AcceptedPlanPersistencePanel } from "./AcceptedPlanPersistencePanel";
import { HouseholdPlanPersistencePanel } from "./HouseholdPlanPersistencePanel";
import { PlanningAgendaPanel } from "./PlanningAgendaPanel";
import { createPlanningSessionHandoff } from "./planning-session-handoff";
import type { PlanningSessionCalendarEvent, PlanningSessionCalendarItem, PlanningSessionHandoff } from "./planning-session-handoff";
import { TripAndGoalsPanel } from "./TripAndGoalsPanel";
import { WeeklyShiftHandoffPanel } from "./WeeklyShiftHandoffPanel";
import {
  captureHouseholdPlanSessionBaseline,
  clearProtectedHouseholdFromPlanningState,
  mergeHouseholdPlan,
  type HouseholdPlanPayload,
  type HouseholdPlanSessionBaseline,
} from "./household-plan-persistence";
import {
  captureAcceptedPlanSessionBaseline,
  clearProtectedAcceptedPlanFromPlanningState,
  mergeAcceptedPlanProposalSnapshot,
  mergeAcceptedPlanSnapshot,
  type AcceptedPlanSessionBaseline,
  type AcceptedPlanSnapshot,
  type AcceptedPlanPayload,
} from "./accepted-plan-persistence";
import {
  acceptPlan,
  assessCalendarAttendanceWindow,
  assessCalendarSchedule,
  DEFAULT_TODAY_PLAN,
  calculateSavingsOptions,
  confirmTodayPlanningStorageReplacement,
  departureTime,
  dismissPlanExample,
  forecastPeriodCoversAppointment,
  formatMoney,
  isISODate,
  isValidIanaTimeZone,
  INITIAL_SAMPLE_REASON,
  initialTodayPlanningState,
  isUntouchedSyntheticExample,
  isTodayPlanningStorageReplacementRequired,
  householdTasksFor,
  startOwnPlanFromSyntheticExample,
  makePlanProposal,
  LOCAL_CALENDAR_SESSION_CHANGE_EVENT,
  proposeCalendarEventSchedule,
  readLocalCalendarSessionSnapshot,
  reconcileCalendarPlanState,
  newPayDates,
  newHouseholdTaskID,
  ownerPlanHasMeaningfulEntry,
  outfitAdvice,
  planningAgendaForHorizon,
  planningHorizonRange,
  paydayPlanImpact,
  readTodayPlanningState,
  acceptScopedPlanChoice,
  recordScopedPlanRejection,
  weeklyHandoffAssessment,
  recordManualProgress,
  rejectPlan,
  setPlanPaused,
  sourceIsFresh,
  startOwnPlan,
  TODAY_PLAN_CHANGE_EVENT,
  undoAcceptedPlan,
  windChillF,
  writeTodayPlanningState,
  withHouseholdTasks,
  writeLocalCalendarSessionSnapshot,
  withoutGoogleCalendarPlanItems,
  withoutGoogleCalendarSessionData,
} from "./today-planning-partner";
import type { CalendarPlanItem, CalendarPlanSource, HouseholdTask, Horizon, LocalCalendarSessionRead, LocalCalendarSessionSnapshot, ScopedPlanChoice, TodayPlan, TodayPlanSourceReference, TodayPlanningState, WeatherObservation, WeeklyHandoffAlternative } from "./today-planning-partner";
import "./today-planning-partner.css";

type TodayPlanningPartnerPanelProps = {
  onOpenConnections?: () => void;
  cashflowDetails?: ReactNode;
  otherAppHref?: string;
  otherAppLabel?: string;
  mode?: "today" | "plans";
  storageMode?: "tab-session" | "protected-service" | "ephemeral-handoff";
  sessionHandoff?: PlanningSessionHandoff;
  onOpenPlans?: () => void;
  calendarEvents?: LifePulseCalendarEvent[] | null;
  calendarDisconnectGeneration?: number;
};

type NWSPeriod = {
  startTime: string;
  endTime: string;
  temperatureF: number;
  windSpeedMph: number;
  windSpeedKnown: boolean;
  precipitationPercent: number | null;
  summary: string;
};

type NWSForecast = {
  provider: string;
  location: string;
  timeZone: string;
  sourceUrl: string;
  updatedAt: string;
  retrievedAt: string;
  stale: boolean;
  periods: NWSPeriod[];
  receiptSha256: string;
};

type WeatherReadContext = {
  destination: string;
  latitude: number;
  longitude: number;
  workDate: string;
  workTime: string;
  timeZone: string;
};

function weatherDestinationKey(value: string): string {
  return value.trim().replace(/\s+/gu, " ").toLowerCase();
}

type TrafficObservation = {
  provider: string;
  sourceUrl: string;
  linkId: string;
  segment: string;
  borough: string;
  sensorRecordPresent: boolean;
  sourceUpdatedAt: string;
  retrievedAt: string;
  stale: boolean;
  disclaimer: string;
  receiptSha256: string;
};

function mapsRouteURL(origin: string, destination: string): string | null {
  const cleanOrigin = origin.trim();
  const cleanDestination = destination.trim();
  if (!cleanOrigin || !cleanDestination) return null;
  const query = new URLSearchParams({ api: "1", origin: cleanOrigin, destination: cleanDestination, travelmode: "driving" });
  return `https://www.google.com/maps/dir/?${query.toString()}`;
}

function coordinateValue(value: string, minimum: number, maximum: number): number | null {
  if (!value.trim()) return null;
  const parsed = Number(value);
  return Number.isFinite(parsed) && parsed >= minimum && parsed <= maximum ? parsed : null;
}

const MONEY_PROVIDERS = new Set(["plaid", "chime", "paypal", "cash-app", "venmo", "payroll"]);
const moneyCapabilities = CONNECTION_CAPABILITIES.filter((entry) => MONEY_PROVIDERS.has(entry.id));
const horizonLabels: Array<{ id: Horizon; label: string }> = [
  { id: "today", label: "Today" },
  { id: "week", label: "Week" },
  { id: "month", label: "Month" },
  { id: "year", label: "Year" },
];

function nextPlanState(current: TodayPlanningState, next: TodayPlan, reason: string, ephemeral = false): TodayPlanningState {
  if (ephemeral || current.accepted || current.draft.origin === "synthetic-example" || current.draft.origin === "legacy-unknown") {
    return makePlanProposal(current, next, reason);
  }
  return {
    ...current,
    draft: current.draft.origin === "empty" ? { ...next, origin: "owner-entered" } : next,
    proposalReason: "",
  };
}

function formatDate(value: string): string {
  if (!value) return "Date not set";
  const parsed = new Date(value + "T12:00:00.000Z");
  if (!Number.isFinite(parsed.getTime())) return "Date not set";
  return new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric", year: "numeric", timeZone: "UTC" }).format(parsed);
}

function formatDateTime(value: string | null, timeZone = "America/New_York"): string {
  if (!value) return "Not observed";
  const parsed = new Date(value);
  if (!Number.isFinite(parsed.getTime())) return "Not observed";
  return new Intl.DateTimeFormat("en-US", {
    month: "short", day: "numeric", hour: "numeric", minute: "2-digit", timeZone, timeZoneName: "short",
  }).format(parsed);
}

function formatPlanTime(value: string, nextDay = false): string {
  if (!/^\d{2}:\d{2}$/u.test(value)) return value || "the selected time";
  const [hours, minutes] = value.split(":").map(Number);
  const label = new Intl.DateTimeFormat("en-US", { hour: "numeric", minute: "2-digit", timeZone: "UTC" })
    .format(new Date(Date.UTC(2020, 0, 1, hours, minutes)));
  return `${label}${nextDay ? " the next day" : ""}`;
}

function localISODate(): string {
  const now = new Date();
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
}

function moneyInput(cents: number, onChange: (next: number) => void, label: string, id: string) {
  return <label className="today-field" htmlFor={id}>
    <span>{label}</span>
    <span className="today-money-input"><span aria-hidden="true">$</span><input id={id} type="number" inputMode="decimal" min="0" step="0.01" value={(cents / 100).toFixed(2)} onChange={(event) => {
      const value = Number(event.currentTarget.value);
      if (Number.isFinite(value) && value >= 0 && value <= 100_000_000) onChange(Math.round(value * 100));
    }} /></span>
  </label>;
}

function matchingNWSPeriod(periods: NWSPeriod[], date: string, time: string, timeZone: string): NWSPeriod | null {
  return periods.find((period) => forecastPeriodCoversAppointment(period.startTime, period.endTime, date, time, timeZone)) ?? null;
}

function observationAge(value: string | null): string {
  if (!value) return "age unavailable";
  const observed = Date.parse(value);
  if (!Number.isFinite(observed)) return "age unavailable";
  const minutes = Math.floor((Date.now() - observed) / 60_000);
  if (minutes < 0) return "provider clock is ahead";
  if (minutes < 1) return "under a minute old";
  if (minutes < 60) return `${minutes} min old`;
  return `${Math.floor(minutes / 60)} hr ${minutes % 60} min old`;
}

async function publicReadFailure(response: Response, fallback: string, statusLabel: string): Promise<string> {
  if (response.status === 502) {
    try {
      const payload = await response.json() as { error?: unknown };
      if (typeof payload.error === "string" && /^the public (?:forecast|traffic feed) request (?:timed out|failed) during transport phase (?:request|dns|connect|tls|write|response-headers)$/u.test(payload.error)) {
        return payload.error;
      }
    } catch {
      return fallback;
    }
    return fallback;
  }
  return `${statusLabel} returned ${response.status}.`;
}

function withLocalCalendarSession(state: TodayPlanningState, calendar: LocalCalendarSessionRead): TodayPlanningState {
  if (!calendar.snapshot) return state;
  const items = calendar.snapshot.draftItems;
  const acceptedItems = calendar.snapshot.acceptedItems;
  return {
    ...state,
    draft: { ...state.draft, calendarItems: items },
    accepted: acceptedItems.length > 0
      ? { ...(state.accepted ?? state.draft), calendarItems: acceptedItems }
      : state.accepted ? { ...state.accepted, calendarItems: [] } : null,
  };
}

function initialState(): { state: TodayPlanningState; warning: string; mayPersist: boolean; calendar: LocalCalendarSessionRead } {
  const stored = readTodayPlanningState();
  const calendar = readLocalCalendarSessionSnapshot();
  return { state: withLocalCalendarSession(stored.state ?? initialTodayPlanningState(), calendar), warning: [stored.error, calendar.error].filter(Boolean).join(" "), mayPersist: !isTodayPlanningStorageReplacementRequired() && (Boolean(stored.state) || !stored.error) , calendar };
}

function protectedServiceInitialState(): { state: TodayPlanningState; warning: string; mayPersist: boolean; calendar: LocalCalendarSessionRead } {
  const calendar: LocalCalendarSessionRead = { snapshot: null, error: "" };
  return {
    state: withLocalCalendarSession(startOwnPlanFromSyntheticExample(initialTodayPlanningState()), calendar),
    warning: calendar.error,
    mayPersist: false,
    calendar,
  };
}

function ephemeralHandoffInitialState(handoff?: PlanningSessionHandoff): { state: TodayPlanningState; warning: string; mayPersist: boolean; calendar: LocalCalendarSessionRead } {
  const calendar: LocalCalendarSessionRead = { snapshot: null, error: "" };
  const validHandoff = Boolean(handoff?.confirmed_nonsensitive && isISODate(handoff.work_date));
  const state = startOwnPlan(initialTodayPlanningState(), validHandoff ? handoff!.work_date : undefined);
  if (!validHandoff || !handoff || state.draft.origin !== "owner-entered") {
    return { state, warning: "This temporary session plan could not be confirmed. Start from a new owner plan instead.", mayPersist: false, calendar };
  }
  const tasks: HouseholdTask[] = handoff.household_tasks.map((task) => ({ ...task }));
  const calendarItems: CalendarPlanItem[] = handoff.calendar_items.map((item) => ({
    id: item.id,
    uidFingerprint: item.uid_fingerprint,
    sourceDigest: item.source_digest,
    sequence: item.sequence,
    title: item.title,
    location: item.location,
    date: item.date,
    time: item.time,
    timeZone: item.time_zone,
    ...(item.scheduled_date ? { scheduledDate: item.scheduled_date } : {}),
    ...(item.scheduled_time ? { scheduledTime: item.scheduled_time } : {}),
    ...(item.duration_minutes !== undefined ? { durationMinutes: item.duration_minutes } : {}),
    ...(item.estimated_duration_minutes !== undefined ? { estimatedDurationMinutes: item.estimated_duration_minutes } : {}),
    ...(item.previous_plan_date ? { previousPlanDate: item.previous_plan_date } : {}),
    ...(item.previous_plan_time ? { previousPlanTime: item.previous_plan_time } : {}),
    ...(item.date_only ? { dateOnly: true as const } : {}),
    sourceStatus: item.source_status,
    withdrawalReason: item.withdrawal_reason,
    ...(item.source_provider ? { sourceProvider: item.source_provider } : {}),
  }));
  const draft = withHouseholdTasks({ ...state.draft, calendarItems }, tasks);
  return { state: { ...state, draft }, warning: "", mayPersist: false, calendar };
}

function progressID(): string {
  if (typeof crypto !== "undefined" && "randomUUID" in crypto) return crypto.randomUUID();
  return `manual-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function calendarSourcesFromEvents(events: readonly LifePulseCalendarEvent[]): CalendarPlanSource[] {
  const counts = new Map<string, number>();
  for (const event of events) if (event.uidFingerprint) counts.set(event.uidFingerprint, (counts.get(event.uidFingerprint) ?? 0) + 1);
  return events.map((event) => {
    const duplicate = Boolean(event.uidFingerprint && counts.get(event.uidFingerprint) !== 1);
    return {
      id: event.id,
      uidFingerprint: event.uidFingerprint,
      sourceDigest: event.sourceDigest,
      sequence: event.sequence,
      status: event.status,
      recurring: event.recurring,
      ...(event.transparent ? { transparent: true } : {}),
      startDate: event.startDate,
      startTime: event.startTime,
      timeZone: event.timeZone,
      title: event.title,
      location: event.location,
      durationMinutes: event.durationMinutes,
      sourceStartsAt: event.startsAt,
      sourceEndsAt: event.endsAt,
      ...(event.sourceProvider ? { sourceProvider: event.sourceProvider } : {}),
      eligibleForPlan: !duplicate && event.eligibleForPlan,
      planEligibilityReason: duplicate ? "More than one loaded event has this UID fingerprint. Replace the loaded calendars with one current revision before proposing it." : event.planEligibilityReason,
    };
  });
}

function calendarEventsFromSources(sources: readonly CalendarPlanSource[]): LifePulseCalendarEvent[] {
  return sources.map((source) => ({
    id: source.id,
    title: source.title,
    location: source.location,
    startsAt: source.sourceStartsAt ?? `${source.startDate}${source.startTime ? ` ${source.startTime}` : ""}${source.timeZone ? ` ${source.timeZone}` : ""}`,
    endsAt: source.sourceEndsAt ?? "",
    ...(source.sourceProvider ? { sourceProvider: source.sourceProvider } : {}),
    sourceDigest: source.sourceDigest,
    uidFingerprint: source.uidFingerprint,
    sequence: source.sequence,
    status: source.status,
    recurring: source.recurring,
    transparent: source.transparent === true,
    startDate: source.startDate,
    startTime: source.startTime,
    timeZone: source.timeZone,
    durationMinutes: source.durationMinutes ?? null,
    eligibleForPlan: source.eligibleForPlan,
    planEligibilityReason: source.planEligibilityReason,
  }));
}

export function TodayPlanningPartnerPanel({ onOpenConnections, cashflowDetails, otherAppHref, otherAppLabel, mode = "plans", storageMode = "tab-session", sessionHandoff, onOpenPlans, calendarEvents, calendarDisconnectGeneration }: TodayPlanningPartnerPanelProps) {
  const partnerTitleID = useId();
  const goalTitleID = useId();
  const calendarTitleID = useId();
  const componentID = useId().replace(/:/gu, "");
  const quickAddInputID = `today-quick-add-${componentID}`;
  const plansHouseholdTaskInputID = `plans-household-task-add-${componentID}`;
  const [boot] = useState(() => storageMode === "protected-service" ? protectedServiceInitialState() : storageMode === "ephemeral-handoff" ? ephemeralHandoffInitialState(sessionHandoff) : initialState());
  const [calendarSession, setCalendarSession] = useState<LocalCalendarSessionRead>(boot.calendar);
  const [planning, setPlanning] = useState(boot.state);
  const planningRef = useRef(planning);
  planningRef.current = planning;
  const protectedHouseholdBaselineRef = useRef<HouseholdPlanSessionBaseline | null>(null);
  const protectedAcceptedPlanBaselineRef = useRef<AcceptedPlanSessionBaseline | null>(null);
  const syncSourceIDRef = useRef<string | null>(null);
  const skipNextPlanWriteRef = useRef(false);
  if (syncSourceIDRef.current === null) syncSourceIDRef.current = progressID();
  const [protectedHouseholdOverlayActive, setProtectedHouseholdOverlayActive] = useState(false);
  const [protectedAcceptedPlanOverlayActive, setProtectedAcceptedPlanOverlayActive] = useState(false);
  const [persistenceEnabled, setPersistenceEnabled] = useState(boot.mayPersist);
  const [storageWarning, setStorageWarning] = useState(boot.warning);
  const [horizon, setHorizon] = useState<Horizon>("today");
  const [cashflowDetailOpenRequested, setCashflowDetailOpenRequested] = useState(false);
  const [weatherBusy, setWeatherBusy] = useState(false);
  const [weatherError, setWeatherError] = useState("");
  const [weatherPointLabel, setWeatherPointLabel] = useState("");
  const weatherReadGenerationRef = useRef(0);
  const [weatherReadContext, setWeatherReadContext] = useState<WeatherReadContext | null>(null);
  const [commuteOrigin, setCommuteOrigin] = useState("");
  const [commuteDestination, setCommuteDestination] = useState("");
  const [forecastLatitude, setForecastLatitude] = useState("");
  const [forecastLongitude, setForecastLongitude] = useState("");
  const [publicBronxExampleSelected, setPublicBronxExampleSelected] = useState(false);
  const [trafficBusy, setTrafficBusy] = useState(false);
  const [trafficError, setTrafficError] = useState("");
  const [traffic, setTraffic] = useState<TrafficObservation | null>(null);
  const [trafficUnavailableAt, setTrafficUnavailableAt] = useState<string | null>(null);
  const trafficReadGenerationRef = useRef(0);
  const [progressAmount, setProgressAmount] = useState("85.00");
  const [progressNotice, setProgressNotice] = useState("");
  const [progressEventID, setProgressEventID] = useState(progressID);
  const [proposedSchedule, setProposedSchedule] = useState<"earlier" | "reserve-first" | null>(null);
  const [quickAddText, setQuickAddText] = useState("");
  const [leaveSyntheticPending, setLeaveSyntheticPending] = useState(false);
  const [unreadableReplacePending, setUnreadableReplacePending] = useState(false);
  const [handoffOutcome, setHandoffOutcome] = useState("");
  const [selectedCalendarEventID, setSelectedCalendarEventID] = useState("");
  const [localCalendarSourceOverride, setLocalCalendarSourceOverride] = useState<CalendarPlanSource[] | null>(null);
  const [calendarImportBusy, setCalendarImportBusy] = useState(false);
  const [calendarImportError, setCalendarImportError] = useState("");
  const [calendarMoveDate, setCalendarMoveDate] = useState("");
  const [calendarMoveTime, setCalendarMoveTime] = useState("");
  const [calendarFollowupDate, setCalendarFollowupDate] = useState("");
  const [estimatedDurationText, setEstimatedDurationText] = useState("");
  const [sessionHandoffOpen, setSessionHandoffOpen] = useState(false);
  const [sessionHandoffSelected, setSessionHandoffSelected] = useState<Set<string>>(() => new Set());
  const [sessionHandoffConfirmed, setSessionHandoffConfirmed] = useState(false);
  const [sessionHandoffBusy, setSessionHandoffBusy] = useState(false);
  const [sessionHandoffError, setSessionHandoffError] = useState("");
  const handoffOutcomeRef = useRef<HTMLParagraphElement | null>(null);
  const cashflowDetailsRef = useRef<HTMLDetailsElement | null>(null);
  const processedProgressIDs = useRef(new Set<string>());
  const previousCalendarDisconnectGeneration = useRef(calendarDisconnectGeneration);

  const plan = planning.draft;
  const providedCalendarSources = useMemo(() => {
    const inheritedSources = calendarEvents === undefined || calendarEvents === null ? null : calendarSourcesFromEvents(calendarEvents);
    if (localCalendarSourceOverride === null) return inheritedSources;
    if (inheritedSources === null) return localCalendarSourceOverride;
    return [...inheritedSources.filter((source) => source.sourceProvider === "google_calendar"), ...localCalendarSourceOverride];
  }, [calendarEvents, localCalendarSourceOverride]);
  const calendarSources = providedCalendarSources ?? calendarSession.snapshot?.sources ?? [];
  const calendarEventChoices = useMemo(() => calendarEventsFromSources(calendarSources), [calendarSources]);
  const householdTasks = householdTasksFor(plan);
  const canOfferSessionHandoff = Boolean(otherAppHref && otherAppLabel === "Continuity" && storageMode !== "ephemeral-handoff");
  const selectedHandoffTasks = householdTasks.filter((task) => sessionHandoffSelected.has(`task:${task.id}`));
  const selectedHandoffEvents = calendarEventChoices.filter((event) => sessionHandoffSelected.has(`event:${event.id}`));
  const selectedHandoffUIDs = new Set(selectedHandoffEvents.map((event) => event.uidFingerprint).filter(Boolean));
  const selectedHandoffItems = (plan.calendarItems ?? []).filter((item) => selectedHandoffUIDs.has(item.uidFingerprint));
  const selectedCalendarEvent = calendarEventChoices.find((event) => event.id === selectedCalendarEventID) ?? null;
  const selectedCalendarSource = selectedCalendarEvent ? calendarSources.find((source) => source.id === selectedCalendarEvent.id) ?? null : null;
  const selectedCalendarDateOnlyNote = Boolean(selectedCalendarEvent?.transparent && selectedCalendarEvent.timeZone === "All day" && !selectedCalendarEvent.startTime);
  const calendarPlanItems = plan.calendarItems ?? [];
  const selectedCalendarPlanItem = selectedCalendarEvent ? calendarPlanItems.find((item) => item.uidFingerprint === selectedCalendarEvent.uidFingerprint && item.sourceStatus === "current") ?? null : null;
  const selectedCalendarPlanSourceMatches = Boolean(selectedCalendarEvent && selectedCalendarPlanItem &&
    selectedCalendarPlanItem.sourceDigest === selectedCalendarEvent.sourceDigest &&
    selectedCalendarPlanItem.sequence === selectedCalendarEvent.sequence &&
    selectedCalendarPlanItem.date === selectedCalendarEvent.startDate &&
    selectedCalendarPlanItem.time === selectedCalendarEvent.startTime &&
    selectedCalendarPlanItem.timeZone === selectedCalendarEvent.timeZone &&
    (selectedCalendarPlanItem.dateOnly === true) === selectedCalendarDateOnlyNote &&
    selectedCalendarPlanItem.title === selectedCalendarEvent.title &&
    selectedCalendarPlanItem.location === selectedCalendarEvent.location &&
    (selectedCalendarPlanItem.durationMinutes ?? null) === selectedCalendarEvent.durationMinutes);
  const parsedEstimatedDuration = /^\d{1,4}$/u.test(estimatedDurationText) ? Number(estimatedDurationText) : null;
  const estimatedDuration = parsedEstimatedDuration !== null && parsedEstimatedDuration >= 1 && parsedEstimatedDuration <= 1440 ? parsedEstimatedDuration : null;
  const effectiveCalendarDuration = selectedCalendarEvent?.durationMinutes ?? (estimatedDurationText !== "" ? estimatedDuration : selectedCalendarPlanItem?.estimatedDurationMinutes ?? null);
  const invalidCalendarDurationEstimate = Boolean(selectedCalendarEvent && selectedCalendarEvent.durationMinutes === null && estimatedDurationText !== "" && estimatedDuration === null);
  const calendarMoveUnchanged = Boolean(selectedCalendarEvent && selectedCalendarPlanItem &&
    selectedCalendarPlanSourceMatches &&
    (selectedCalendarPlanItem.scheduledDate ?? selectedCalendarPlanItem.date) === calendarMoveDate &&
    (selectedCalendarPlanItem.scheduledTime ?? selectedCalendarPlanItem.time) === calendarMoveTime &&
    (selectedCalendarEvent.durationMinutes !== null || estimatedDuration === (selectedCalendarPlanItem.estimatedDurationMinutes ?? null)));
  const calendarRevisionInputReady = Boolean(selectedCalendarEvent &&
    (!selectedCalendarPlanItem || selectedCalendarPlanSourceMatches || calendarMoveDate === selectedCalendarEvent.startDate && calendarMoveTime === selectedCalendarEvent.startTime));
  const calendarRevisionBlocked = Boolean(selectedCalendarEvent && selectedCalendarPlanItem && !selectedCalendarPlanSourceMatches &&
    (selectedCalendarEvent.sequence === null || selectedCalendarEvent.sequence <= selectedCalendarPlanItem.sequence));
  const calendarAttendanceAssessment = selectedCalendarEvent
    ? assessCalendarAttendanceWindow(selectedCalendarEvent, calendarMoveDate, calendarMoveTime)
    : null;
  const [calendarFollowupProposed, setCalendarFollowupProposed] = useState(false);
  const calendarScheduleDuration = calendarAttendanceAssessment?.status === "partial"
    ? calendarAttendanceAssessment.remainingMinutes
    : effectiveCalendarDuration;
  const calendarScheduleAssessment = selectedCalendarEvent
    ? assessCalendarSchedule(plan, calendarMoveDate, calendarMoveTime, calendarScheduleDuration, selectedCalendarSource ?? selectedCalendarEvent)
    : { affectedCommitments: [], alternativeTime: null };
  const calendarAlternativeAttendance = selectedCalendarEvent && calendarScheduleAssessment.alternativeTime
    ? assessCalendarAttendanceWindow(selectedCalendarEvent, calendarMoveDate, calendarScheduleAssessment.alternativeTime)
    : null;
  const showCalendarSection = calendarEvents !== undefined || mode === "today" || Boolean(calendarSession.snapshot) || calendarPlanItems.length > 0;
  const calendarChangesPending = planning.accepted
    ? JSON.stringify(planning.accepted.calendarItems ?? []) !== JSON.stringify(calendarPlanItems)
    : calendarPlanItems.length > 0;
  const untouchedSample = isUntouchedSyntheticExample(planning) && planning.proposalReason === INITIAL_SAMPLE_REASON;
  const syntheticPlan = planning.accepted?.origin === "synthetic-example" || plan.origin === "synthetic-example";
  const ownerPlanReady = ownerPlanHasMeaningfulEntry(plan);
  const firstOwnerPlan = !planning.accepted && plan.origin === "owner-entered";
  const savingsOptions = useMemo(() => calculateSavingsOptions(plan), [plan]);
  const paydayImpact = useMemo(() => planning.accepted ? paydayPlanImpact(planning.accepted, plan) : null, [planning.accepted, plan]);
  const selectedSavings = savingsOptions.find((option) => option.id === plan.goal.selectedSchedule) ?? savingsOptions[0]!;
  const proposedSavings = proposedSchedule ? savingsOptions.find((option) => option.id === proposedSchedule) ?? null : null;
  const scopedBaseline = planning.accepted ?? (plan.origin === "synthetic-example" ? DEFAULT_TODAY_PLAN : null);
  const scopedChoicesReady = Boolean(scopedBaseline && scopedBaseline.workDate === plan.workDate);
  const acceptedGoalInputs = scopedBaseline?.goal ?? null;
  const savingsInputsReady = Boolean(acceptedGoalInputs && JSON.stringify({ ...acceptedGoalInputs, selectedSchedule: "" }) === JSON.stringify({ ...plan.goal, selectedSchedule: "" }));
  const todayAgenda = planningAgendaForHorizon(plan, "today", plan.workDate);
  const nextEvent = todayAgenda?.planningItems.find((item) => item.state !== "complete") ?? null;
  const handoffAssessment = useMemo(() => weeklyHandoffAssessment(plan), [plan]);
  const currentLatitude = coordinateValue(forecastLatitude, -90, 90);
  const currentLongitude = coordinateValue(forecastLongitude, -180, 180);
  const weatherSelectionMatches = plan.weather.kind !== "live" || Boolean(weatherReadContext &&
    weatherReadContext.destination === weatherDestinationKey(commuteDestination) &&
    weatherReadContext.latitude === currentLatitude && weatherReadContext.longitude === currentLongitude &&
    weatherReadContext.workDate === plan.workDate && weatherReadContext.workTime === plan.workAppointment.time &&
    weatherReadContext.timeZone === plan.weather.timeZone);
  const weatherProviderFresh = sourceIsFresh(plan.weather);
  const weatherFresh = weatherProviderFresh && weatherSelectionMatches;
  const weatherMatchesAppointment = plan.weather.kind !== "live" || Boolean(weatherSelectionMatches && plan.weather.timeZone && plan.weather.validFrom && plan.weather.validUntil && forecastPeriodCoversAppointment(plan.weather.validFrom, plan.weather.validUntil, plan.workDate, plan.workAppointment.time, plan.weather.timeZone));
  const advice = planning.paused || weatherError || !weatherMatchesAppointment || (plan.weather.kind === "live" && !weatherFresh) ? null : outfitAdvice(plan.weather);
  const unreadableSessionNotice = !persistenceEnabled && Boolean(boot.warning) ? <section className="today-unreadable-session" role="alert" aria-label="Unreadable saved plan preserved">
    <strong>The saved session plan could not be read, and it has not been replaced.</strong>
    <p>{boot.warning} This example and any edits remain in memory only until you choose to replace the unreadable record.</p>
    {unreadableReplacePending
      ? <div><span>Confirm replacing the unreadable session record with a blank plan. The previous record will be overwritten.</span><button type="button" className="today-button primary" onClick={confirmUnreadableReplacement}>Confirm replacement</button><button type="button" className="today-button secondary" onClick={() => setUnreadableReplacePending(false)}>Keep saved record</button></div>
      : <button type="button" className="today-button secondary" onClick={reviewUnreadableReplacement}>Replace unreadable saved plan with a blank one</button>}
  </section> : null;

  useEffect(() => {
    if (!cashflowDetailOpenRequested || horizon !== "today") return;
    const details = cashflowDetailsRef.current;
    if (!details) return;
    details.open = true;
    const summary = details.querySelector<HTMLElement>("summary");
    if (summary) {
      summary.scrollIntoView?.({ block: "center" });
      summary.focus();
    }
    setCashflowDetailOpenRequested(false);
  }, [cashflowDetailOpenRequested, horizon]);

  useEffect(() => {
    if (storageMode !== "tab-session") return;
    const syncFromSharedPlan = (event: Event) => {
      const sourceID = (event as CustomEvent<{ sourceId?: string }>).detail?.sourceId;
      if (sourceID === syncSourceIDRef.current) return;
      const shared = readTodayPlanningState();
      if (!isTodayPlanningStorageReplacementRequired()) setPersistenceEnabled(true);
      if (!shared.state || JSON.stringify(planningRef.current) === JSON.stringify(shared.state)) return;
      skipNextPlanWriteRef.current = true;
      setPlanning(shared.state);
    };
    window.addEventListener(TODAY_PLAN_CHANGE_EVENT, syncFromSharedPlan);
    return () => window.removeEventListener(TODAY_PLAN_CHANGE_EVENT, syncFromSharedPlan);
  }, [storageMode]);

  useLayoutEffect(() => {
    if (calendarDisconnectGeneration === undefined || previousCalendarDisconnectGeneration.current === calendarDisconnectGeneration) return;
    previousCalendarDisconnectGeneration.current = calendarDisconnectGeneration;
    setSelectedCalendarEventID("");
    setPlanning((current) => withoutGoogleCalendarPlanItems(current));
    setCalendarSession((current) => current.snapshot
      ? { ...current, snapshot: withoutGoogleCalendarSessionData(current.snapshot) }
      : current);
  }, [calendarDisconnectGeneration]);

  useEffect(() => {
    if (storageMode !== "tab-session") return;
    const syncCalendarSession = () => {
      const latest = readLocalCalendarSessionSnapshot();
      if (!latest.snapshot || latest.error) return;
      setCalendarSession((current) => JSON.stringify(current.snapshot) === JSON.stringify(latest.snapshot) && current.error === "" ? current : latest);
      setPlanning((current) => {
        const next = withLocalCalendarSession(current, latest);
        return JSON.stringify(current.draft.calendarItems ?? []) === JSON.stringify(next.draft.calendarItems ?? []) &&
          JSON.stringify(current.accepted?.calendarItems ?? []) === JSON.stringify(next.accepted?.calendarItems ?? [])
          ? current
          : next;
      });
    };
    window.addEventListener(LOCAL_CALENDAR_SESSION_CHANGE_EVENT, syncCalendarSession);
    return () => window.removeEventListener(LOCAL_CALENDAR_SESSION_CHANGE_EVENT, syncCalendarSession);
  }, [storageMode]);

  useEffect(() => {
    if (providedCalendarSources === null) return;
    setPlanning((current) => reconcileCalendarPlanState(current, providedCalendarSources));
    setCalendarSession((current) => ({
      ...current,
      snapshot: {
        version: 1,
        sources: providedCalendarSources,
        draftItems: current.snapshot?.draftItems ?? [],
        acceptedItems: current.snapshot?.acceptedItems ?? [],
      },
    }));
  }, [providedCalendarSources, planning, storageMode]);

  useEffect(() => {
    if (storageMode !== "tab-session") return;
    if (calendarSession.error) return;
    const snapshot: LocalCalendarSessionSnapshot = {
      version: 1,
      sources: providedCalendarSources ?? calendarSession.snapshot?.sources ?? [],
      draftItems: planning.draft.calendarItems ?? [],
      acceptedItems: planning.accepted?.calendarItems ?? [],
    };
    if (!calendarSession.snapshot && snapshot.sources.length === 0 && snapshot.draftItems.length === 0 && snapshot.acceptedItems.length === 0) return;
    if (calendarSession.snapshot && JSON.stringify(calendarSession.snapshot) === JSON.stringify(snapshot)) return;
    if (writeLocalCalendarSessionSnapshot(snapshot)) setCalendarSession((current) => ({ ...current, snapshot }));
  }, [planning, calendarSession.error, calendarSession.snapshot, providedCalendarSources, storageMode]);

  useEffect(() => {
    if (!selectedCalendarEvent) return;
    setCalendarMoveDate(selectedCalendarPlanSourceMatches ? selectedCalendarPlanItem?.scheduledDate ?? selectedCalendarEvent.startDate : selectedCalendarEvent.startDate);
    setCalendarMoveTime(selectedCalendarPlanSourceMatches ? selectedCalendarPlanItem?.scheduledTime ?? selectedCalendarEvent.startTime : selectedCalendarEvent.startTime);
    setCalendarFollowupDate(selectedCalendarEvent.sourceProvider === "google_calendar" ? "" : selectedCalendarEvent.startDate || plan.workDate);
    setEstimatedDurationText(selectedCalendarPlanSourceMatches ? selectedCalendarPlanItem?.estimatedDurationMinutes?.toString() ?? "" : "");
  }, [selectedCalendarEvent?.id, selectedCalendarEvent?.sourceDigest, selectedCalendarEvent?.sequence, selectedCalendarEvent?.startDate, selectedCalendarEvent?.startTime, selectedCalendarPlanSourceMatches, selectedCalendarPlanItem?.scheduledDate, selectedCalendarPlanItem?.scheduledTime, selectedCalendarPlanItem?.estimatedDurationMinutes, plan.workDate]);

  useEffect(() => {
    setCalendarFollowupProposed(false);
  }, [selectedCalendarEvent?.id, selectedCalendarEvent?.sourceDigest]);

  useEffect(() => {
    if (storageMode !== "tab-session") return;
    if (skipNextPlanWriteRef.current) {
      skipNextPlanWriteRef.current = false;
      return;
    }
    const baseline = protectedHouseholdBaselineRef.current;
    const acceptedBaseline = protectedAcceptedPlanBaselineRef.current;
    let tabSafeState = baseline ? clearProtectedHouseholdFromPlanningState(planning, baseline) : planning;
    if (acceptedBaseline) tabSafeState = clearProtectedAcceptedPlanFromPlanningState(tabSafeState, acceptedBaseline);
    const persisted = writeTodayPlanningState(tabSafeState, persistenceEnabled ? undefined : null, syncSourceIDRef.current ?? undefined);
    if (!persistenceEnabled) return;
    setStorageWarning(persisted ? "" : "This plan is shared only while this tab is open. Browser session storage could not save it, so it will be lost on reload.");
  }, [planning, persistenceEnabled, protectedHouseholdOverlayActive, protectedAcceptedPlanOverlayActive, storageMode]);

  useEffect(() => {
    if (handoffOutcome) handoffOutcomeRef.current?.focus();
  }, [handoffOutcome]);

  function activateProtectedHouseholdOverlay(scrubMatching?: HouseholdPlanPayload) {
    if (protectedHouseholdBaselineRef.current) return;
    protectedHouseholdBaselineRef.current = captureHouseholdPlanSessionBaseline(planning, scrubMatching);
    setProtectedHouseholdOverlayActive(true);
  }

  function reopenProtectedHouseholdPlan(stored: HouseholdPlanPayload) {
    activateProtectedHouseholdOverlay();
    setPlanning((current) => nextPlanState(
      current,
      mergeHouseholdPlan(current.draft, stored),
      "Reopened the dated household fields from BHG protected storage; review this revision before accepting it.",
      storageMode === "ephemeral-handoff",
    ));
  }

  function recordProtectedHouseholdSave(stored: HouseholdPlanPayload) {
    activateProtectedHouseholdOverlay(stored);
  }

  function clearProtectedHouseholdOverlay() {
    const baseline = protectedHouseholdBaselineRef.current;
    if (!baseline) return;
    protectedHouseholdBaselineRef.current = null;
    setProtectedHouseholdOverlayActive(false);
    setPlanning((current) => clearProtectedHouseholdFromPlanningState(current, baseline));
  }

  function activateProtectedAcceptedPlanOverlay() {
    if (protectedAcceptedPlanBaselineRef.current) return;
    protectedAcceptedPlanBaselineRef.current = captureAcceptedPlanSessionBaseline(planning);
    setProtectedAcceptedPlanOverlayActive(true);
  }

  function reopenProtectedAcceptedPlan(snapshot: AcceptedPlanSnapshot) {
    if (!snapshot.current) return;
    activateProtectedAcceptedPlanOverlay();
    setPlanning((current) => mergeAcceptedPlanSnapshot(current, snapshot) ?? current);
  }

  function reopenProtectedAcceptedPlanProposal(snapshot: AcceptedPlanSnapshot) {
    if (!snapshot.proposal) return;
    activateProtectedAcceptedPlanOverlay();
    setPlanning((current) => mergeAcceptedPlanProposalSnapshot(current, snapshot) ?? current);
  }

  function recordProtectedAcceptedPlanSave(_stored: AcceptedPlanPayload) {
    activateProtectedAcceptedPlanOverlay();
  }

  function recordProtectedAcceptedPlanProposalSave() {
    activateProtectedAcceptedPlanOverlay();
  }

  function attachProtectedPlanSourceReference(reference: TodayPlanSourceReference) {
    setPlanning((current) => {
      if (current.draft.origin !== "owner-entered") return current;
      const existing = current.draft.sourceRefs ?? [];
      if (existing.some((item) => item.sourceID === reference.sourceID && item.version === reference.version && item.sha256 === reference.sha256 &&
        item.spanID === reference.spanID && item.assertionID === reference.assertionID && item.assertionVersion === reference.assertionVersion)) return current;
      const next = { ...current.draft, sourceRefs: [...existing, reference] };
      return nextPlanState(current, next, "A persisted synthetic source citation was attached to the draft; review it before accepting or saving.", storageMode === "ephemeral-handoff");
    });
  }

  function clearProtectedAcceptedPlanOverlay() {
    const baseline = protectedAcceptedPlanBaselineRef.current;
    if (!baseline) return;
    protectedAcceptedPlanBaselineRef.current = null;
    setProtectedAcceptedPlanOverlayActive(false);
    setPlanning((current) => clearProtectedAcceptedPlanFromPlanningState(current, baseline));
  }

  function propose(update: (current: TodayPlan) => TodayPlan, reason: string) {
    setHandoffOutcome("");
    setPlanning((current) => nextPlanState(current, update(current.draft), reason, storageMode === "ephemeral-handoff"));
  }

  function changePlan(patch: Partial<TodayPlan>, reason: string) {
    propose((current) => ({ ...current, ...patch }), reason);
  }

  function changeGoal(patch: Partial<TodayPlan["goal"]>, reason: string) {
    propose((current) => ({ ...current, goal: { ...current.goal, ...patch } }), reason);
  }

  function acceptChoice(choice: ScopedPlanChoice, note: string) {
    setPlanning((current) => current.accepted || current.draft.origin === "synthetic-example" ? acceptScopedPlanChoice(current, choice, note) : current);
  }

  function acceptHandoffChoice(choice: ScopedPlanChoice, note: string, changed: WeeklyHandoffAlternative["id"]) {
    acceptChoice(choice, note);
    const pickupTime = choice.householdHandoff?.time;
    if (changed === "move-handoff-later" && pickupTime) {
      const pickup = choice.householdHandoff;
      setHandoffOutcome(`Pickup is now ${formatPlanTime(pickupTime, pickup?.nextDay ?? false)} in your plan. You’re still responsible. Nobody was contacted.`);
      return;
    }
    const shift = choice.weeklyShift;
    if (shift?.endTime) {
      setHandoffOutcome(`Your shift now ends at ${formatPlanTime(shift.endTime, shift.endNextDay ?? false)} in your plan. You’re still responsible for pickup. Nobody was contacted.`);
    }
  }

  function rejectChoice(note: string) {
    setHandoffOutcome("");
    setPlanning((current) => recordScopedPlanRejection(current, note));
  }

  async function loadLocalCalendarFiles(files: File[]) {
    if (files.length === 0) return;
    setCalendarImportBusy(true);
    setCalendarImportError("");
    try {
      const parsed = await parseLifePulseCalendarFiles(files);
      const sources = calendarSourcesFromEvents(parsed.flatMap((file) => file.events));
      setLocalCalendarSourceOverride(sources);
      setSelectedCalendarEventID(sources.find((source) => source.eligibleForPlan)?.id ?? "");
      setCalendarImportError("");
    } catch (cause) {
      setCalendarImportError(cause instanceof Error ? cause.message : "The selected calendar file could not be read.");
    } finally {
      setCalendarImportBusy(false);
    }
  }

  function loadSyntheticCalendarExample() {
    const meetingDate = plan.workDate.replace(/-/gu, "");
    const content = [
      "BEGIN:VCALENDAR",
      "VERSION:2.0",
      "BEGIN:VEVENT",
      `UID:synthetic-project-sync-${meetingDate}@example.test`,
      "SEQUENCE:1",
      "STATUS:CONFIRMED",
      "SUMMARY:Synthetic project sync",
      "LOCATION:Home workspace",
      `DTSTART;TZID=America/New_York:${meetingDate}T140000`,
      `DTEND;TZID=America/New_York:${meetingDate}T153000`,
      "END:VEVENT",
      "END:VCALENDAR",
    ].join("\r\n");
    void loadLocalCalendarFiles([new File([content], "synthetic-project-sync.ics", { type: "text/calendar" })]);
  }

  function acceptCalendarMove() {
    if (!selectedCalendarEvent || !selectedCalendarEvent.eligibleForPlan || !calendarMoveDate || (!selectedCalendarDateOnlyNote && !calendarMoveTime) || calendarAttendanceAssessment?.status === "ended" || calendarAttendanceAssessment?.status === "at-end") return;
    setPlanning((current) => {
      const proposed = proposeCalendarEventSchedule(current, selectedCalendarEvent, calendarMoveDate, calendarMoveTime, estimatedDuration);
      if (proposed === current) return current;
      const item = proposed.draft.calendarItems?.find((candidate) => candidate.uidFingerprint === selectedCalendarEvent.uidFingerprint);
      if (!item) return current;
      const moved = (item.scheduledDate ?? item.date) !== item.date || (item.scheduledTime ?? item.time) !== item.time;
      const note = selectedCalendarEvent.sourceProvider === "google_calendar"
        ? `Google Calendar source decision: Owner ${selectedCalendarDateOnlyNote ? "accepted the date-only source as a personal-plan note" : "accepted this source in the personal plan"}. Event details remain in page memory only; no provider record was changed.`
        : selectedCalendarDateOnlyNote
        ? `Owner accepted “${item.title}” as a date-only personal-plan note for ${item.scheduledDate ?? item.date}. The source marks it transparent; no time occupancy or day availability is inferred, and no provider calendar was changed. Source SHA-256 ${item.sourceDigest}; UID fingerprint ${item.uidFingerprint}; sequence ${item.sequence}.`
        : moved
        ? `Owner accepted a personal-plan time change for “${item.title}” from ${item.date} ${item.time || "all day"} to ${item.scheduledDate ?? item.date} ${(item.scheduledTime ?? item.time) || "all day"}. The cited calendar event and any provider record were not changed. Source SHA-256 ${item.sourceDigest}; UID fingerprint ${item.uidFingerprint}; sequence ${item.sequence}.`
        : `Owner accepted the cited one-time calendar event into the personal plan at its source time. No calendar provider was changed. Source SHA-256 ${item.sourceDigest}; UID fingerprint ${item.uidFingerprint}; sequence ${item.sequence}.`;
      const attendanceNote = selectedCalendarEvent.sourceProvider !== "google_calendar" && calendarAttendanceAssessment?.status === "partial"
        ? `Late arrival review: ${calendarAttendanceAssessment.remainingMinutes} of ${calendarAttendanceAssessment.sourceDurationMinutes} minutes remain in the source interval ${calendarAttendanceAssessment.sourceStart?.label} to ${calendarAttendanceAssessment.sourceEnd?.label}. The source event stays unchanged; travel and contact were not evaluated.`
        : "";
      return acceptScopedPlanChoice(proposed, { calendarItems: proposed.draft.calendarItems ?? [] }, [note, attendanceNote].filter(Boolean).join(" "));
    });
  }

  function proposeCalendarFollowupReminder() {
    if (!selectedCalendarEvent || !["ended", "at-end"].includes(calendarAttendanceAssessment?.status ?? "") || !isISODate(calendarFollowupDate) || calendarFollowupProposed) return;
    const task: HouseholdTask = {
      id: newHouseholdTaskID(),
      title: "Follow-up reminder",
      date: calendarFollowupDate,
      done: false,
    };
    const remainingCalendarItems = (plan.calendarItems ?? []).filter((item) => item.uidFingerprint !== selectedCalendarEvent.uidFingerprint);
    const nextPlan = withHouseholdTasks({ ...plan, calendarItems: remainingCalendarItems }, [...householdTasks, task]);
    changePlan({
      householdTask: nextPlan.householdTask,
      householdTasks: nextPlan.householdTasks,
      calendarItems: nextPlan.calendarItems,
    }, "Proposed a separate dated follow-up reminder in the personal plan. The source event remains unchanged; no message was sent.");
    setCalendarFollowupProposed(true);
    setHandoffOutcome(`A separate follow-up reminder was proposed for ${calendarFollowupDate}. It is an independent personal task; the source event was not moved and no message was sent.`);
  }

  function declineCalendarMove() {
    if (!selectedCalendarEvent) return;
    setPlanning((current) => {
      const dismiss = (plan: TodayPlan) => ({ ...plan, calendarItems: (plan.calendarItems ?? []).filter((item) => item.uidFingerprint !== selectedCalendarEvent.uidFingerprint) });
      return {
        ...current,
        draft: dismiss(current.draft),
        accepted: current.accepted ? dismiss(current.accepted) : null,
        previousAccepted: current.previousAccepted.map(dismiss),
        proposalReason: /calendar/iu.test(current.proposalReason) ? "" : current.proposalReason,
        decisions: [...current.decisions, { at: new Date().toISOString(), action: "rejected" as const, note: selectedCalendarEvent.sourceProvider === "google_calendar"
          ? "Google Calendar source decision: Owner dismissed this source. Event details remain in page memory only; the source event and provider calendar were not changed."
          : `Owner dismissed the local calendar suggestion for “${selectedCalendarEvent.title}”. The source event and any organizer calendar were not changed.` }].slice(-50),
      };
    });
  }

  function acceptCalendarChanges() {
    setPlanning((current) => acceptScopedPlanChoice(
      current,
      { calendarItems: (current.draft.calendarItems ?? []).map(({ previousPlanDate: _previousDate, previousPlanTime: _previousTime, ...item }) => item) },
      "Owner accepted the loaded local calendar source status into the Today plan. No calendar provider was changed.",
    ));
  }

  function rejectCalendarChanges() {
    setPlanning((current) => {
      const dismiss = (plan: TodayPlan | null) => plan ? { ...plan, calendarItems: [] } : null;
      return {
        ...current,
        accepted: dismiss(current.accepted),
        draft: { ...current.draft, calendarItems: [] },
        previousAccepted: current.previousAccepted.map((previous) => ({ ...previous, calendarItems: [] })),
        proposalReason: /calendar/iu.test(current.proposalReason) ? "" : current.proposalReason,
        decisions: [...current.decisions, { at: new Date().toISOString(), action: "rejected" as const, note: "Owner dismissed the local calendar suggestions. Source calendar records were not changed." }].slice(-50),
      };
    });
  }

  function acceptSavingsChoice() {
    if (!proposedSchedule) return;
    const option = savingsOptions.find((item) => item.id === proposedSchedule);
    if (!option) return;
    acceptChoice({ goal: { selectedSchedule: proposedSchedule } }, `Owner chose the ${option.id === "earlier" ? "earlier contribution" : "reserve-first"} schedule for the personal savings plan.`);
    setProposedSchedule(null);
  }

  function rejectSavingsChoice() {
    if (!proposedSchedule) return;
    const option = savingsOptions.find((item) => item.id === proposedSchedule);
    rejectChoice(`Owner kept the ${plan.goal.selectedSchedule === "earlier" ? "earlier contribution" : "reserve-first"} savings schedule and rejected ${option?.id === "earlier" ? "the earlier contribution" : "the reserve-first"} option.`);
    setProposedSchedule(null);
  }

  function addHouseholdTask(titleValue: string, date: string) {
    const title = titleValue.trim();
    if (!title || !isISODate(date)) return;
    const tasks = householdTasksFor(plan);
    const task = { id: newHouseholdTaskID(), title: title.slice(0, 120), date, done: false };
    changePlan(withHouseholdTasks(plan, [...tasks, task]), "Added a dated household task to the personal plan.");
    setQuickAddText("");
  }

  function addQuickStep() {
    addHouseholdTask(quickAddText, plan.workDate);
  }

  function openHouseholdTaskEntry() {
    const targetID = mode === "today" ? quickAddInputID : plansHouseholdTaskInputID;
    const target = document.getElementById(targetID);
    if (!target || target.tagName !== "INPUT") return;
    const input = target as HTMLInputElement;
    input.scrollIntoView?.({ block: "center" });
    input.focus();
  }

  function openCashflowDetail() {
    if (horizon !== "today") {
      setCashflowDetailOpenRequested(true);
      setHorizon("today");
      return;
    }
    const details = cashflowDetailsRef.current;
    if (!details) return;
    if (!details.open) details.open = true;
    const summary = details.querySelector<HTMLElement>("summary");
    if (summary) {
      summary.scrollIntoView?.({ block: "center" });
      summary.focus();
    }
  }

  function editHouseholdTask(taskID: string, patch: Partial<Pick<HouseholdTask, "title" | "date">>) {
    const tasks = householdTasksFor(plan);
    changePlan(withHouseholdTasks(plan, tasks.map((task) => task.id === taskID ? { ...task, ...patch } : task)), "Edited one dated household task.");
  }

  function removeHouseholdTask(taskID: string) {
    const tasks = householdTasksFor(plan);
    changePlan(withHouseholdTasks(plan, tasks.filter((task) => task.id !== taskID)), "Removed one household task from the personal plan.");
  }

  function startBlankPlanFromSample() {
    setPlanning((current) => startOwnPlanFromSyntheticExample(current));
    setLeaveSyntheticPending(false);
  }

  function invalidateWeatherRead() {
    weatherReadGenerationRef.current += 1;
    setWeatherBusy(false);
    setWeatherReadContext(null);
  }

  function invalidateTrafficRead() {
    trafficReadGenerationRef.current += 1;
    setTrafficBusy(false);
    setTrafficUnavailableAt(null);
  }

  function reviewUnreadableReplacement() {
    setUnreadableReplacePending(true);
  }

  function confirmUnreadableReplacement() {
    confirmTodayPlanningStorageReplacement();
    setPlanning(startOwnPlan(initialTodayPlanningState()));
    setPersistenceEnabled(true);
    setStorageWarning("");
    setUnreadableReplacePending(false);
  }

  function changePayPeriod(index: number, patch: Partial<TodayPlan["goal"]["payPeriods"][number]>) {
    const periods = plan.goal.payPeriods.map((period, currentIndex) => currentIndex === index ? { ...period, ...patch } : period);
    changeGoal({ payPeriods: periods }, "Edited pay dates or protected pay-period amounts.");
  }

  async function checkWeather() {
    const latitude = coordinateValue(forecastLatitude, -90, 90);
    const longitude = coordinateValue(forecastLongitude, -180, 180);
    if (latitude === null || longitude === null) {
      setWeatherError("Enter a valid latitude and longitude for the destination forecast point.");
      return;
    }
    const readGeneration = ++weatherReadGenerationRef.current;
    setWeatherBusy(true);
    setWeatherError("");
    try {
      const response = await fetch("/api/v1/weather/hourly", {
        method: "POST",
        credentials: "same-origin",
        headers: { Accept: "application/json", "Content-Type": "application/json", "X-BHG-Owner-Started": "true" },
        body: JSON.stringify({ latitude, longitude }),
      });
      if (!response.ok) throw new Error(await publicReadFailure(response, "The public forecast is unavailable right now.", "Forecast request"));
      if (readGeneration !== weatherReadGenerationRef.current) return;
      const result = await response.json() as NWSForecast;
      if (readGeneration !== weatherReadGenerationRef.current) return;
      if (!isValidIanaTimeZone(result.timeZone)) throw new Error("The forecast did not identify a valid destination time zone.");
      if (!Array.isArray(result.periods) || result.periods.length === 0) throw new Error("The forecast response contained no usable hourly periods.");
      const period = matchingNWSPeriod(result.periods, plan.workDate, plan.workAppointment.time, result.timeZone);
      if (!period) throw new Error("No forecast period matched the work appointment date.");
      setWeatherReadContext({
        destination: weatherDestinationKey(commuteDestination), latitude, longitude,
        workDate: plan.workDate, workTime: plan.workAppointment.time, timeZone: result.timeZone,
      });
      setWeatherPointLabel(result.location || "Owner-selected destination point");
      const feelsLike = windChillF(period.temperatureF, period.windSpeedKnown ? period.windSpeedMph : null);
      const observation: WeatherObservation = {
        kind: "live",
        source: result.provider,
        sourceURL: result.sourceUrl,
        retrievedAt: result.retrievedAt,
        updatedAt: result.updatedAt,
        validFrom: period.startTime,
        validUntil: period.endTime,
        timeZone: result.timeZone,
        temperatureF: period.temperatureF,
        windMph: period.windSpeedKnown ? period.windSpeedMph : null,
        feelsLikeF: feelsLike,
        feelsLikeBasis: feelsLike === null ? null : "wind-chill",
        precipitationPercent: period.precipitationPercent,
        summary: period.summary,
        stale: result.stale,
        receiptDigest: result.receiptSha256,
      };
      changePlan({ weather: observation }, "Owner-started public forecast read; review its timestamp and freshness before accepting.");
    } catch (error) {
      if (readGeneration === weatherReadGenerationRef.current) {
        setWeatherError(error instanceof Error ? error.message : "The public forecast could not be read.");
      }
    } finally {
      if (readGeneration === weatherReadGenerationRef.current) setWeatherBusy(false);
    }
  }

  function usePublicBronxExample() {
    invalidateWeatherRead();
    invalidateTrafficRead();
    setWeatherError("");
    setWeatherPointLabel("");
    setTrafficError("");
    setTraffic(null);
    setPublicBronxExampleSelected(true);
    setCommuteOrigin("Castle Hill Avenue, Bronx, NY");
    setCommuteDestination("Griswold Avenue, Bronx, NY");
    setForecastLatitude("40.8343");
    setForecastLongitude("-73.8257");
    const workDate = "2026-11-21";
    const unavailableWeather: WeatherObservation = {
      kind: "unavailable", source: "No observation for selected public example", sourceURL: "", retrievedAt: null, updatedAt: null,
      validFrom: null, validUntil: null, temperatureF: null, windMph: null, feelsLikeF: null, feelsLikeBasis: null,
      precipitationPercent: null, summary: "Check the forecast for this public example point.", stale: true, receiptDigest: null,
    };
    changePlan({
      workDate,
      arrivalTime: "12:00",
      safetyBufferMinutes: 10,
      parkingWalkMinutes: 8,
      usualDriveMinutes: 38,
      tollFreeDriveMinutes: 29,
      tollDriveMinutes: 23,
      tollCostCents: 400,
      routeChoice: "toll-free",
      workAppointment: { ...plan.workAppointment, date: workDate, time: "12:00" },
      weather: unavailableWeather,
    }, "Selected the named public Bronx demonstration for November 21, 2026 at noon Eastern; prior location observations were cleared.");
  }

  async function checkTraffic() {
    const readGeneration = ++trafficReadGenerationRef.current;
    setTrafficBusy(true);
    setTrafficError("");
    try {
      const response = await fetch("/api/v1/traffic/nyc/sample-segment", { method: "GET", credentials: "same-origin", headers: { Accept: "application/json" } });
      if (!response.ok) throw new Error(await publicReadFailure(response, "The public traffic observation is unavailable right now.", "Traffic request"));
      if (readGeneration !== trafficReadGenerationRef.current) return;
      const result = await response.json() as TrafficObservation;
      if (readGeneration !== trafficReadGenerationRef.current) return;
      if (!result.segment || !result.sourceUpdatedAt || !result.retrievedAt) throw new Error("The traffic response did not include a usable segment and timestamps.");
      setTraffic(result);
      setTrafficUnavailableAt(null);
    } catch (error) {
      if (readGeneration === trafficReadGenerationRef.current) {
        setTrafficError(error instanceof Error ? error.message : "The public traffic feed could not be read.");
        setTraffic((current) => current ? { ...current, stale: true } : null);
        setTrafficUnavailableAt(new Date().toISOString());
      }
    } finally {
      if (readGeneration === trafficReadGenerationRef.current) setTrafficBusy(false);
    }
  }

  function recordProgress() {
    const dollars = Number(progressAmount);
    if (!Number.isFinite(dollars) || dollars <= 0) {
      setProgressNotice("Enter a positive amount to record manual progress.");
      return;
    }
    if (processedProgressIDs.current.has(progressEventID)) {
      setProgressNotice("This progress entry is already being recorded.");
      return;
    }
    processedProgressIDs.current.add(progressEventID);
    if (processedProgressIDs.current.size > 500) {
      const oldest = processedProgressIDs.current.values().next().value;
      if (typeof oldest === "string") processedProgressIDs.current.delete(oldest);
    }
    const result = recordManualProgress(planning, {
      eventID: progressEventID, amountCents: Math.round(dollars * 100), date: localISODate(), source: "owner-entered",
    });
    setPlanning(result.state);
    setProgressNotice(result.recorded ? `${formatMoney(Math.round(dollars * 100))} added as owner-entered progress.` : "This progress entry was already recorded or is invalid.");
    if (result.recorded) setProgressEventID(progressID());
  }

  function showHorizonSummary() {
    if (horizon === "today") return null;
    const range = planningHorizonRange(horizon, plan.workDate);
    if (!range) return null;
    const scheduled = selectedSavings.contributions.filter((entry) => entry.date >= range.startDate && entry.date <= range.endDate);
    const amount = scheduled.reduce((sum, entry) => sum + entry.amountCents, 0);
    return <div className="today-horizon-summary">
      <div><span>Planned contribution in this horizon</span><strong>{formatMoney(amount)}</strong></div>
      <div><span>Planner reference · through</span><strong>{formatDate(range.startDate)} · {formatDate(range.endDate)}</strong></div>
      <p>Projection uses the same {plan.goal.selectedSchedule === "earlier" ? "earlier contribution" : "reserve-first"} schedule shown in Today. It does not create a separate plan.</p>
    </div>;
  }

  function openSessionHandoffReview() {
    setSessionHandoffSelected(new Set());
    setSessionHandoffConfirmed(false);
    setSessionHandoffError("");
    setSessionHandoffOpen(true);
  }

  function toggleSessionHandoffItem(key: string, selected: boolean) {
    setSessionHandoffSelected((current) => {
      const next = new Set(current);
      if (selected) next.add(key);
      else next.delete(key);
      return next;
    });
  }

  async function submitSessionHandoff() {
    if (!otherAppHref || !sessionHandoffConfirmed || (selectedHandoffTasks.length === 0 && selectedHandoffEvents.length === 0) ||
      selectedHandoffTasks.length > 100 || selectedHandoffEvents.length > 100 || selectedHandoffItems.length > 100) return;
    setSessionHandoffBusy(true);
    setSessionHandoffError("");
    const payload: PlanningSessionHandoff = {
      confirmed_nonsensitive: true,
      work_date: plan.workDate,
      household_tasks: selectedHandoffTasks.map((task) => ({ ...task })),
      calendar_events: selectedHandoffEvents.map((event): PlanningSessionCalendarEvent => ({
        id: event.id,
        title: event.title,
        location: event.location,
        starts_at: event.startsAt,
        ends_at: event.endsAt,
        source_digest: event.sourceDigest,
        uid_fingerprint: event.uidFingerprint,
        sequence: event.sequence,
        status: event.status,
        recurring: event.recurring,
        transparent: event.transparent === true,
        ...(event.sourceProvider ? { source_provider: event.sourceProvider } : {}),
        start_date: event.startDate,
        start_time: event.startTime,
        time_zone: event.timeZone,
        duration_minutes: event.durationMinutes,
        eligible_for_plan: event.eligibleForPlan,
        plan_eligibility_reason: event.planEligibilityReason,
      })),
      calendar_items: selectedHandoffItems.map((item): PlanningSessionCalendarItem => ({
        id: item.id,
        uid_fingerprint: item.uidFingerprint,
        source_digest: item.sourceDigest,
        sequence: item.sequence,
        title: item.title,
        location: item.location,
        date: item.date,
        time: item.time,
        time_zone: item.timeZone,
        ...(item.scheduledDate ? { scheduled_date: item.scheduledDate } : {}),
        ...(item.scheduledTime ? { scheduled_time: item.scheduledTime } : {}),
        ...(item.durationMinutes !== undefined ? { duration_minutes: item.durationMinutes } : {}),
        ...(item.estimatedDurationMinutes !== undefined ? { estimated_duration_minutes: item.estimatedDurationMinutes } : {}),
        ...(item.previousPlanDate ? { previous_plan_date: item.previousPlanDate } : {}),
        ...(item.previousPlanTime ? { previous_plan_time: item.previousPlanTime } : {}),
        ...(item.dateOnly ? { date_only: true as const } : {}),
        source_status: item.sourceStatus,
        withdrawal_reason: item.withdrawalReason,
        ...(item.sourceProvider ? { source_provider: item.sourceProvider } : {}),
      })),
    };
    try {
      const receipt = await createPlanningSessionHandoff(payload);
      const target = new URL(otherAppHref, window.location.href);
      if (target.origin !== window.location.origin) throw new Error("The temporary plan can only be opened inside this BHG service.");
      target.searchParams.set("view", "workbench");
      target.searchParams.set("mode", "session-planning");
      target.hash = `handoff=${receipt.handoff_id}`;
      window.location.assign(target.toString());
    } catch (error) {
      setSessionHandoffError(error instanceof Error ? error.message : "The temporary plan handoff could not be created.");
      setSessionHandoffBusy(false);
    }
  }

  function renderSessionHandoffDialog() {
    if (!sessionHandoffOpen) return null;
    const selectedCount = selectedHandoffTasks.length + selectedHandoffEvents.length;
    return <div className="planning-handoff-scrim">
      <section className="planning-handoff-dialog" role="dialog" aria-modal="true" aria-labelledby="planning-handoff-title">
        <header><p className="today-eyebrow">ONE USE · EXPIRES IN 10 MINUTES</p><h3 id="planning-handoff-title">Choose what to share with Continuity</h3></header>
        <p>Only the entries you check will be sent to this BHG service in memory for one-time retrieval. Nothing is saved as a Continuity note. Don’t include sensitive, identifying, school, medical, legal, access, or financial details.</p>
        <fieldset className="planning-handoff-choices"><legend>Dated household tasks</legend>
          {householdTasks.length === 0 ? <p>No household tasks are in this plan.</p> : householdTasks.map((task) => <label key={task.id}><input type="checkbox" checked={sessionHandoffSelected.has(`task:${task.id}`)} onChange={(event) => toggleSessionHandoffItem(`task:${task.id}`, event.currentTarget.checked)} /><span><strong>{task.title}</strong><small>{task.date}{task.done ? " · complete" : " · open"}</small></span></label>)}
        </fieldset>
        <fieldset className="planning-handoff-choices"><legend>Calendar entries</legend>
          {calendarEventChoices.length === 0 ? <p>No calendar entries are loaded in this plan.</p> : calendarEventChoices.map((event) => <label key={event.id}><input type="checkbox" checked={sessionHandoffSelected.has(`event:${event.id}`)} onChange={(change) => toggleSessionHandoffItem(`event:${event.id}`, change.currentTarget.checked)} /><span><strong>{event.title}</strong><small>{event.startDate || "Date not set"}{event.startTime ? ` · ${event.startTime} ${event.timeZone}` : " · all day or time not provided"}{event.location ? ` · ${event.location}` : ""}</small></span></label>)}
        </fieldset>
        {selectedCount > 0 && <section className="planning-handoff-preview" aria-label="Exact entries selected for this one-use handoff">
          <strong>Review these exact entries ({selectedCount})</strong>
          <ul>{selectedHandoffTasks.map((task) => <li key={`preview-task:${task.id}`}>Task · {task.title} · {task.date}{task.done ? " · complete" : " · open"}</li>)}
            {selectedHandoffEvents.map((event) => <li key={`preview-event:${event.id}`}>Calendar · {event.title} · {event.startDate || "date not set"}{event.startTime ? ` · ${event.startTime} ${event.timeZone}` : " · all day or time not provided"}{event.location ? ` · ${event.location}` : ""}</li>)}
            {selectedHandoffItems.map((item) => <li key={`preview-calendar-item:${item.id}`}>Existing plan choice · {item.title} · {item.scheduledDate ?? item.date}{(item.scheduledTime ?? item.time) ? ` · ${item.scheduledTime ?? item.time} ${item.timeZone}` : " · all day"}</li>)}
          </ul>
        </section>}
        <label className="planning-handoff-confirm"><input type="checkbox" checked={sessionHandoffConfirmed} onChange={(event) => setSessionHandoffConfirmed(event.currentTarget.checked)} /><span>I reviewed the exact entries above. None contains sensitive or identifying information.</span></label>
        {sessionHandoffError && <p role="alert" className="today-notice warning">{sessionHandoffError}</p>}
        {(selectedHandoffTasks.length > 100 || selectedHandoffEvents.length > 100 || selectedHandoffItems.length > 100) && <p role="alert">Select at most 100 tasks, 100 calendar entries, and 100 plan choices per handoff.</p>}
        <div className="planning-handoff-actions"><button type="button" className="today-button secondary" onClick={() => setSessionHandoffOpen(false)} disabled={sessionHandoffBusy}>Cancel</button><button type="button" className="today-button primary" onClick={() => void submitSessionHandoff()} disabled={sessionHandoffBusy || !sessionHandoffConfirmed || selectedCount === 0 || selectedHandoffTasks.length > 100 || selectedHandoffEvents.length > 100 || selectedHandoffItems.length > 100}>{sessionHandoffBusy ? "Preparing one-use plan…" : "Open selected plan in Continuity"}</button></div>
      </section>
    </div>;
  }

  function renderCalendarSection() {
    if (!showCalendarSection) return null;
    return <section className="today-card today-calendar-proposals" aria-labelledby={calendarTitleID}>
      <div className="today-card-heading"><div><p className="today-eyebrow">LIFE PULSE · LOCAL SOURCE</p><h3 id={calendarTitleID}>Review a meeting against Today</h3></div><span className="today-source-chip">OWNER CHOICE</span></div>
      <p>Select a confirmed, one-time event. BHG keeps the calendar source time beside a proposed personal-plan time, checks the plan’s dated shift and pickup, and shows a time-only alternative when it can calculate one. Accepting changes the BHG plan in this browser tab; it does not reschedule the source event, contact anyone, or write to a provider calendar.</p>
      <div className="today-calendar-import-actions">
        <label className="today-calendar-picker"><span>Load local iCalendar files (.ics)</span><input aria-label="Load local iCalendar files" type="file" accept=".ics,text/calendar" multiple disabled={calendarImportBusy} onChange={(event) => { const files = Array.from(event.currentTarget.files ?? []); event.currentTarget.value = ""; void loadLocalCalendarFiles(files); }} /></label>
        <button type="button" className="today-button secondary" onClick={loadSyntheticCalendarExample} disabled={calendarImportBusy}>Load synthetic meeting example</button>
        {(localCalendarSourceOverride !== null || calendarSources.some((source) => source.sourceProvider !== "google_calendar")) && <button type="button" className="today-button quiet" onClick={() => { setLocalCalendarSourceOverride([]); setSelectedCalendarEventID(""); }}>Clear local calendar files</button>}
      </div>
      {calendarImportBusy && <p role="status">Reading projected calendar details locally…</p>}
      {(calendarImportError || calendarSession.error) && <p className="today-calendar-empty" role="alert">{calendarImportError || calendarSession.error} The existing session record was left unchanged.</p>}
      <label className="today-calendar-picker"><span>Select a local calendar event</span><select aria-label="Select a local calendar event" value={selectedCalendarEventID} onChange={(event) => setSelectedCalendarEventID(event.currentTarget.value)}>
        <option value="">Choose an event</option>
        {calendarEventChoices.map((event) => <option key={event.id} value={event.id} disabled={!event.eligibleForPlan}>{event.title} · {event.startDate || "date not set"}{event.startTime ? ` ${formatPlanTime(event.startTime)}` : ""}{event.eligibleForPlan ? "" : " · not eligible"}</option>)}
      </select></label>
      {selectedCalendarEvent && <div className="today-calendar-source-review">
        <strong>{selectedCalendarEvent.title}</strong>
        <span>Source event: {selectedCalendarEvent.startDate || "Date not set"}{selectedCalendarEvent.startTime ? ` · ${formatPlanTime(selectedCalendarEvent.startTime)} ${selectedCalendarEvent.timeZone || "local time"}` : selectedCalendarDateOnlyNote ? " · date-only source marked transparent" : " · all day or time not provided"}</span>
        {!selectedCalendarDateOnlyNote && calendarAttendanceAssessment?.sourceStart && calendarAttendanceAssessment.sourceEnd && calendarAttendanceAssessment.sourceDurationMinutes !== null && <span>Source interval · unchanged: {calendarAttendanceAssessment.sourceStart.label} to {calendarAttendanceAssessment.sourceEnd.label} · {calendarAttendanceAssessment.sourceDurationMinutes} minutes</span>}
        {selectedCalendarEvent.location && <span>{selectedCalendarEvent.location}</span>}
        <small>iCalendar DTSTART: {selectedCalendarEvent.startsAt || "not provided"}{selectedCalendarEvent.endsAt ? ` · DTEND: ${selectedCalendarEvent.endsAt}` : " · DTEND not provided"}</small>
        <small>File SHA-256 {selectedCalendarEvent.sourceDigest} · UID fingerprint {selectedCalendarEvent.uidFingerprint || "unavailable"} · sequence {selectedCalendarEvent.sequence ?? "unavailable"}</small>
        {!selectedCalendarEvent.eligibleForPlan && <p role="status">{selectedCalendarEvent.planEligibilityReason}</p>}
        {selectedCalendarEvent.eligibleForPlan && <>
          <div className="today-calendar-move-fields">
            <label className="today-field"><span>Proposed personal-plan date</span><input aria-label="Proposed personal-plan date" type="date" value={calendarMoveDate} onChange={(event) => setCalendarMoveDate(event.currentTarget.value)} /></label>
            {!selectedCalendarDateOnlyNote && <label className="today-field"><span>Proposed personal-plan start</span><input aria-label="Proposed personal-plan start" type="time" value={calendarMoveTime} onChange={(event) => setCalendarMoveTime(event.currentTarget.value)} /></label>}
          </div>
          {!selectedCalendarDateOnlyNote && selectedCalendarEvent.durationMinutes === null && <label className="today-field"><span>Estimated duration for planning only (minutes)</span><input aria-label="Estimated duration for planning only" type="number" min="1" max="1440" step="1" value={estimatedDurationText} onChange={(event) => setEstimatedDurationText(event.currentTarget.value)} placeholder="Needed to check overlap" /><small>The source file has no end time. This estimate stays labeled as yours; BHG will not present it as an observed event duration.</small></label>}
          {invalidCalendarDurationEstimate && <p className="today-calendar-source-note" role="alert">Enter a whole minute estimate from 1 through 1440, or clear the field to leave the duration unknown.</p>}
            {calendarRevisionBlocked && <p className="today-calendar-source-change" role="alert">This source revision is ambiguous or older than the version already reviewed. It cannot replace the current BHG proposal; load a publisher revision with a higher sequence number.</p>}
          <div className="today-calendar-schedule-review">
          {selectedCalendarPlanItem && !selectedCalendarPlanSourceMatches && <span className="today-calendar-source-change" role="alert">The publisher source changed. Earlier personal-plan choice: {formatDate(selectedCalendarPlanItem.scheduledDate ?? selectedCalendarPlanItem.date)}{(selectedCalendarPlanItem.scheduledTime ?? selectedCalendarPlanItem.time) ? ` · ${formatPlanTime(selectedCalendarPlanItem.scheduledTime ?? selectedCalendarPlanItem.time)}` : ""}. The proposed time has reset to the newly loaded source; check its conflicts again before accepting.</span>}
          {selectedCalendarPlanItem?.previousPlanDate && <span className="today-calendar-source-change" role="status">Prior personal-plan choice before this publisher revision: {formatDate(selectedCalendarPlanItem.previousPlanDate)}{selectedCalendarPlanItem.previousPlanTime ? ` · ${formatPlanTime(selectedCalendarPlanItem.previousPlanTime)}` : ""}. This is separate from the loaded source time below.</span>}
          <strong>{selectedCalendarDateOnlyNote ? "Source date · publisher event unchanged" : "Source interval · publisher event unchanged"}</strong><span>{calendarAttendanceAssessment?.sourceStart && calendarAttendanceAssessment.sourceEnd && calendarAttendanceAssessment.sourceDurationMinutes !== null ? `${calendarAttendanceAssessment.sourceStart.label} to ${calendarAttendanceAssessment.sourceEnd.label} · ${calendarAttendanceAssessment.sourceDurationMinutes} minutes` : `${selectedCalendarEvent.startDate} · ${selectedCalendarEvent.startTime ? `${formatPlanTime(selectedCalendarEvent.startTime)} ${selectedCalendarEvent.timeZone}` : "all day"}${selectedCalendarEvent.durationMinutes === null ? " · source end unknown" : ` · ${selectedCalendarEvent.durationMinutes} minutes`}`}</span>
            <strong>{selectedCalendarDateOnlyNote ? "New date · personal plan note" : calendarAttendanceAssessment?.status === "partial" ? "Proposed arrival · personal plan only" : "Proposed time · personal plan only"}</strong><span>{calendarMoveDate || "Date required"}{selectedCalendarDateOnlyNote ? " · date-only note; no time occupancy inferred" : calendarMoveTime ? ` · ${formatPlanTime(calendarMoveTime)} ${selectedCalendarEvent.timeZone || "local time"}` : " · start time required"}{!selectedCalendarDateOnlyNote && effectiveCalendarDuration === null && estimatedDurationText ? ` · owner estimate ${estimatedDurationText} minutes; source end remains unknown` : ""}</span>
            {!selectedCalendarDateOnlyNote && calendarAttendanceAssessment?.status === "partial" && <span className="today-calendar-attendance-warning" role="alert">Late arrival: {calendarAttendanceAssessment.remainingMinutes} of {calendarAttendanceAssessment.sourceDurationMinutes} minutes remain in the source event. The published interval stays {calendarAttendanceAssessment.sourceStart?.label} to {calendarAttendanceAssessment.sourceEnd?.label}; this personal-plan time does not move it or include travel.</span>}
            {!selectedCalendarDateOnlyNote && (calendarAttendanceAssessment?.status === "ended" || calendarAttendanceAssessment?.status === "at-end") && <div className="today-calendar-attendance-warning" role="status">
              <p>{calendarAttendanceAssessment.status === "at-end"
                ? `The proposed time is exactly when the source event ends at ${calendarAttendanceAssessment.sourceEnd?.label}. BHG will not add it as attendance or suggest that the publisher moved it.`
                : `The source event ended at ${calendarAttendanceAssessment.sourceEnd?.label}. The proposed time is after its end, so BHG will not add it as attendance or suggest that the publisher moved it.`}</p>
              <label className="today-field"><span>Choose a date for the separate personal reminder</span><input aria-label="Separate follow-up reminder date" type="date" value={calendarFollowupDate} onChange={(event) => setCalendarFollowupDate(event.currentTarget.value)} /></label>
              <div className="today-calendar-actions" role="group" aria-label="Choose a separate follow-up or skip the ended event">
                <button type="button" className="today-button primary" onClick={proposeCalendarFollowupReminder} disabled={!isISODate(calendarFollowupDate) || calendarFollowupProposed}>{calendarFollowupProposed ? "Reminder proposed" : "Propose a separate follow-up reminder"}</button>
                <button type="button" className="today-button secondary" onClick={declineCalendarMove}>Skip this event</button>
              </div>
              {calendarFollowupProposed && <p role="status">The generic reminder is a separate personal task. It contains no calendar title, event identifier, source digest or provider event time.</p>}
            </div>}
            {!selectedCalendarDateOnlyNote && calendarAttendanceAssessment?.status === "unknown" && <span role="status">The source end could not be verified. BHG cannot tell whether this proposed time is a late arrival or after the event; any planning estimate is not an observed calendar end time.</span>}
            {!selectedCalendarDateOnlyNote && <><strong>Affected commitment</strong>
            {effectiveCalendarDuration === null
              ? <span role="status">Overlap cannot be evaluated because the source has no end time. Add a planning estimate above; the source stays unchanged.</span>
              : calendarScheduleAssessment.affectedCommitments.length > 0
                ? <span role="alert">Conflicts with {calendarScheduleAssessment.affectedCommitments.join(" and ")}.</span>
                : <span>No overlap with the recorded shift or pickup travel buffer at this proposed time.</span>}
            {calendarScheduleAssessment.alternativeTime && <div className="today-calendar-alternative"><span>Time-only alternative: {formatPlanTime(calendarScheduleAssessment.alternativeTime)} avoids the recorded shift and pickup travel buffer.{calendarAlternativeAttendance?.status === "partial" ? ` Only ${calendarAlternativeAttendance.remainingMinutes} of ${calendarAlternativeAttendance.sourceDurationMinutes} minutes remain in the published event; this is partial attendance.` : ""} The publisher time stays unchanged; travel to the event is not evaluated.</span><button type="button" className="today-button quiet" onClick={() => setCalendarMoveTime(calendarScheduleAssessment.alternativeTime!)}>{calendarAlternativeAttendance?.status === "partial" ? `Use with ${calendarAlternativeAttendance.remainingMinutes} minutes remaining` : "Use this alternative"}</button></div>}</>}
          </div>
          <p className="today-calendar-source-note">{selectedCalendarDateOnlyNote ? "This creates a dated note in your BHG plan. The source marks it transparent; BHG does not infer time occupancy or day availability, and the provider event remains unchanged." : "These fields revise only your BHG plan. The cited event remains at its source time; accepting does not say the organizer moved it, include travel, or arrange pickup coverage."}</p>
          {calendarAttendanceAssessment?.status !== "ended" && calendarAttendanceAssessment?.status !== "at-end" && <div className="today-calendar-actions" role="group" aria-label="Accept or decline the proposed personal-plan time">
            <button type="button" className="today-button primary" onClick={acceptCalendarMove} disabled={!calendarMoveDate || (!selectedCalendarDateOnlyNote && !calendarMoveTime) || !calendarRevisionInputReady || calendarRevisionBlocked || calendarMoveUnchanged || invalidCalendarDurationEstimate || !selectedCalendarEvent.eligibleForPlan || Boolean(calendarSession.error)}>{calendarAttendanceAssessment?.status === "partial" ? "Add partial arrival to Today" : selectedCalendarPlanItem ? selectedCalendarDateOnlyNote ? "Accept date-only note" : "Accept proposed plan time" : "Add to Today and Week"}</button>
            <button type="button" className="today-button secondary" onClick={declineCalendarMove}>Decline proposal</button>
          </div>}
        </>}
      </div>}
      {calendarEventChoices.length === 0 && <p className="today-calendar-empty">No calendar events are loaded in this browser tab. Load a local .ics file or the synthetic meeting example above.</p>}
      {calendarPlanItems.length > 0 && <div className="today-calendar-plan-list" aria-label="Calendar event changes in this plan">
        {calendarPlanItems.map((item) => {
          const loaded = calendarSources.find((source) => source.uidFingerprint === item.uidFingerprint);
          const loadedRevisionDiffers = Boolean(item.sourceStatus === "current" && loaded &&
            (loaded.sourceDigest !== item.sourceDigest || loaded.sequence !== item.sequence || loaded.startDate !== item.date || loaded.startTime !== item.time || loaded.title !== item.title));
          const acceptedWithdrawal = item.sourceStatus === "withdrawn" && Boolean(planning.accepted?.calendarItems?.some((acceptedItem) =>
            acceptedItem.uidFingerprint === item.uidFingerprint && acceptedItem.sourceStatus === "withdrawn" &&
            acceptedItem.sourceDigest === item.sourceDigest && acceptedItem.sequence === item.sequence &&
            acceptedItem.withdrawalReason === item.withdrawalReason));
          const sourceLabel = item.sourceStatus === "withdrawn"
            ? acceptedWithdrawal ? "Withdrawn from suggestion · review accepted" : "Withdrawn from suggestion · review pending"
            : loadedRevisionDiffers ? "Publisher revision loaded · review required" : "Current source";
          return <article key={item.uidFingerprint} data-source-status={loadedRevisionDiffers ? "changed" : item.sourceStatus}>
          <div><strong>{item.title}</strong><span>Plan: {formatDate(item.scheduledDate ?? item.date)}{item.dateOnly ? " · date-only note" : (item.scheduledTime ?? item.time) ? ` · ${formatPlanTime(item.scheduledTime ?? item.time)} ${item.timeZone}` : " · all day"}</span><span>Source: {formatDate(item.date)}{item.dateOnly ? " · transparent all-day source; no occupancy inferred" : item.time ? ` · ${formatPlanTime(item.time)} ${item.timeZone}` : " · all day"}{!item.dateOnly && (item.durationMinutes === null ? " · duration unknown" : item.durationMinutes ? ` · ${item.durationMinutes} minutes` : "")}</span>{item.location && <span>{item.location}</span>}
            <small>File SHA-256 {item.sourceDigest} · UID fingerprint {item.uidFingerprint} · sequence {item.sequence}</small>
            {item.estimatedDurationMinutes && <small>Owner planning estimate · {item.estimatedDurationMinutes} minutes</small>}
            {loadedRevisionDiffers && <p role="alert">A newer or conflicting publisher revision is loaded. The old proposal is not safe to accept until this revision is reconciled.</p>}
            {item.sourceStatus === "withdrawn" && <p role="status"><strong>{acceptedWithdrawal ? "Accepted source status." : "Pending your review."}</strong> {item.withdrawalReason} This event remains withdrawn from Today and Week attendance suggestions. Add a separate personal reminder if you still want to remember the occasion.</p>}
            {item.previousPlanDate && <p role="status">Prior personal-plan choice before the publisher revision: {formatDate(item.previousPlanDate)}{item.previousPlanTime ? ` · ${formatPlanTime(item.previousPlanTime)}` : ""}. Current source facts above remain separate.</p>}
          </div><span>{sourceLabel}</span>
        </article>;
        })}
      </div>}
      {calendarChangesPending && <div className="today-calendar-actions" role="group" aria-label="Review local calendar source changes">
        <p>A source revision, cancellation, or withdrawal changed the cited calendar proposal. Accept the reviewed source status or dismiss calendar suggestions. A cancelled event stays withdrawn; dismissing or accepting does not write to its organizer’s calendar. Other Today, savings, shift, pickup, trip, and household fields keep their current values.</p>
        <button type="button" className="today-button primary" onClick={acceptCalendarChanges}>Accept source changes</button>
        <button type="button" className="today-button secondary" onClick={rejectCalendarChanges}>Dismiss calendar suggestions</button>
      </div>}
      <p className="today-calendar-footnote">{storageMode === "ephemeral-handoff" ? "This temporary plan is held only in page memory and disappears when you leave. Nothing is saved to the protected Continuity store." : "Raw .ics files are read in memory; their selected local-calendar projection may remain in this browser tab’s session storage. Google Calendar event details remain in page memory, are not copied to browser storage, and are removed from the plan when the account is disconnected."} No event is sent to a calendar provider.</p>
    </section>;
  }

  if (mode === "today") return <section className="today-partner today-overview" aria-labelledby={partnerTitleID}>
    <header className="today-partner-header">
      <div>
        <p className="today-eyebrow">TODAY · PERSONAL PLAN</p>
        <h2 id={partnerTitleID}>Your next useful step</h2>
        <p>{plan.origin === "synthetic-example" ? "Review before making it yours. Changes stay personal; nobody is contacted." : plan.origin === "empty" ? "Start with one next step. This preview keeps your plan in this tab." : "A local plan in this tab. Use invented details in this unpackaged preview."}</p>
      </div>
      <div className="today-plan-state" data-paused={planning.paused}>
        <span aria-hidden="true" />{plan.origin === "synthetic-example" ? "SYNTHETIC EXAMPLE" : planning.accepted ? "PERSONAL PLAN · ACCEPTED" : plan.origin === "empty" ? "NO SAMPLE" : "PERSONAL PLAN · DRAFT"}
      </div>
    </header>
    {storageWarning && <p className="today-notice warning" role="status">{storageWarning}</p>}
    {unreadableSessionNotice}
    {handoffOutcome && <p ref={handoffOutcomeRef} className="today-handoff-outcome" role="status" aria-live="polite" tabIndex={-1}>{handoffOutcome}</p>}
    {handoffAssessment.conflict && scopedChoicesReady ? <WeeklyShiftHandoffPanel
      plan={plan}
      horizon="today"
      compact
      onPlanChange={(next, reason) => { setHandoffOutcome(""); setPlanning((current) => nextPlanState(current, next, reason, storageMode === "ephemeral-handoff")); }}
      onAcceptChoice={acceptHandoffChoice}
      onRejectChoice={rejectChoice}
    /> : <section className="today-card today-next-event" aria-labelledby="today-next-step-title">
      <p className="today-eyebrow">NEXT EVENT</p>
      <h3 id="today-next-step-title">{handoffAssessment.conflict ? "Pickup needs a plan" : nextEvent?.title ?? (plan.origin === "synthetic-example" ? "Review the sample plan" : "Choose one next step")}</h3>
      <p>{handoffAssessment.conflict ? `Your ${plan.weeklyShift.title || "shift"} ends at ${plan.weeklyShift.endTime}; pickup is at ${plan.householdHandoff.time}, ${plan.householdHandoff.travelMinutes} minutes away.` : nextEvent ? `${nextEvent.time ? `${nextEvent.time} · ` : ""}${formatDate(nextEvent.date)} · ${nextEvent.detail}` : "Nothing is scheduled for this selected day."}</p>
      {nextEvent?.state === "review" && <span className="today-source-chip">NEEDS REVIEW</span>}
    </section>}
    {handoffAssessment.conflict && !scopedChoicesReady && <section className="today-first-plan-review" aria-label="Review your plan before changing pickup"><strong>{planning.accepted ? "Review the changed workday date before changing pickup." : "Review your full plan before changing pickup."}</strong><p>Check the shift, pickup date, place, travel time, and any other details you entered, then accept the full plan before applying a schedule option.</p>{onOpenPlans && <button type="button" className="today-button secondary" onClick={onOpenPlans}>{planning.accepted ? "Review pending plan changes" : "Review my first plan"}</button>}</section>}
    {(!handoffAssessment.conflict || !scopedChoicesReady) && <section className="today-card today-goal-card" aria-labelledby={goalTitleID}>
      <div className="today-card-heading"><div><p className="today-eyebrow">ONE GOAL YOU CHOSE</p><h3 id={goalTitleID}>{plan.goal.name}</h3></div><span className="today-source-chip">{plan.origin === "synthetic-example" ? "SYNTHETIC EXAMPLE" : "PERSONAL PLAN"}</span></div>
      <div className="today-goal-totals"><strong>{formatMoney(plan.goal.savedCents)}</strong><span>of {formatMoney(plan.goal.targetCents)} by {formatDate(plan.goal.dueDate)}</span></div>
      <p>{selectedSavings.label}: {selectedSavings.contributions[0] ? `${formatMoney(selectedSavings.contributions[0].amountCents)} on ${formatDate(selectedSavings.contributions[0].date)}` : "no contribution scheduled"}.</p>
    </section>}
    <form className="today-quick-add" onSubmit={(event) => { event.preventDefault(); addQuickStep(); }}>
      <label htmlFor={quickAddInputID}>Quick add a next step</label>
      {householdTasksFor(plan).length > 0 && <p>{householdTasksFor(plan).length} dated household task{householdTasksFor(plan).length === 1 ? "" : "s"} in the shared Today and Week plan. Adding another keeps the existing tasks.</p>}
      <div><input id={quickAddInputID} maxLength={120} value={quickAddText} onChange={(event) => setQuickAddText(event.currentTarget.value)} placeholder="One small thing to do today" /><button type="submit" className="today-button primary" disabled={!quickAddText.trim()}>Add to today</button></div>
    </form>
    {planning.proposalReason && <p className="today-pending-note" role="status">{planning.proposalReason} {onOpenPlans && <button type="button" className="today-link-button" onClick={onOpenPlans}>Review all plans</button>}</p>}
    <div className="today-overview-actions">
      {onOpenPlans && <button type="button" className="today-button secondary" onClick={onOpenPlans}>Open Plans</button>}
      {otherAppHref && (canOfferSessionHandoff ? <button type="button" className="today-button quiet" onClick={openSessionHandoffReview}>Open selected items in Continuity</button> : <a className="today-button quiet" href={otherAppHref}>Open {otherAppLabel ?? "other workspace"}</a>)}
    </div>
    {renderCalendarSection()}
    <PlanningAgendaPanel plan={plan} acceptedPlan={planning.accepted} horizon="today" calendarEvents={calendarEventChoices} onOpenHouseholdTaskEntry={openHouseholdTaskEntry} onAddHouseholdTask={addHouseholdTask} onPlanChange={(next, reason) => setPlanning((current) => nextPlanState(current, next, reason, storageMode === "ephemeral-handoff"))} />
    <div className="today-boundary-note"><strong>Personal plan only:</strong> no calendar, message, provider, or payment action is made here.</div>
    {renderSessionHandoffDialog()}
  </section>;

  return <section className="today-partner" aria-labelledby={partnerTitleID}>
    <header className="today-partner-header">
      <div>
        <p className="today-eyebrow">ONE REVIEWABLE PLAN · SAVINGS · WORKDAY</p>
      <h2 id={partnerTitleID}>Today, with the next step in view.</h2>
    <p>{storageMode === "ephemeral-handoff" ? "This is an unqualified one-use session plan. It contains only entries you reviewed and selected, remains in page memory, and is not saved to protected Continuity storage." : storageMode === "protected-service" ? "This shared planning editor reads and saves revisions through the owner-verified BHG service. Unsaved edits stay in memory until you choose to save. This synthetic-only path is not qualified for real personal or financial data." : plan.origin === "synthetic-example" ? "The sample is synthetic and remains labelled as an example. Start a blank owner plan and use invented details in this unpackaged preview; real personal, school, and financial records are not qualified here." : plan.origin === "empty" ? "The sample is dismissed. Start a blank owner plan when you are ready, using invented details in this preview." : "This unpackaged preview is tab-session only and has no protected store. Use invented details; real personal, school, and financial records are not qualified here."}</p>
      </div>
      <div className="today-plan-state" data-paused={planning.paused}>
        <span aria-hidden="true" />
        {planning.paused ? "Recommendations paused" : planning.accepted?.origin === "synthetic-example" ? "Synthetic example · accepted" : planning.accepted ? "Owner plan · accepted" : plan.origin === "synthetic-example" ? "Synthetic example · review" : plan.origin === "owner-entered" ? "Owner plan · draft" : plan.origin === "empty" ? "No sample · start a plan" : "Previous plan · source unknown"}
      </div>
    </header>

    {storageWarning && <p className="today-notice warning" role="status">{storageWarning}</p>}
    {unreadableSessionNotice}
    <nav className="today-plan-navigation" aria-label="Plan sections">
      <span className="today-plan-navigation-label">Go to a plan area</span>
      <a href="#today-workday-section">Workday and commute</a>
      <a href="#today-plan-editor">Savings and pay periods</a>
      <a href="#today-household-tasks">Household tasks</a>
      <a href="#today-dated-agenda">Dated agenda</a>
      <a href="#today-calendar-plan">Calendar</a>
      <a href="#today-trips-bookings">Trips and bookings</a>
      <a href="#today-training-goals">Training and life goals</a>
      {plan.trips.map((trip) => <a key={trip.id} href={`#trip-funding-${trip.id}`}>{trip.title} savings</a>)}
      {cashflowDetails && <a
        href="#today-money-cashflow"
        onClick={(event) => {
          event.preventDefault();
          openCashflowDetail();
        }}
      >Money · open the 30-day cashflow detail</a>}
    </nav>

    {planning.proposalReason && !untouchedSample ? <div className="today-proposal" role="status">
      <div><strong>Proposed revision</strong><p>{planning.proposalReason} “Accept all proposed changes” applies every pending field across the personal plan; use the nearby section choices to accept one reviewed change at a time.</p></div>
      <div className="today-proposal-actions">
        <button type="button" className="today-button primary" disabled={firstOwnerPlan && !ownerPlanReady} title={firstOwnerPlan && !ownerPlanReady ? "Add one complete owner-entered planning item. A shift and handoff are optional." : undefined} onClick={() => setPlanning((current) => acceptPlan(current))}>Accept all proposed changes</button>
        <button type="button" className="today-button secondary" onClick={() => setPlanning((current) => rejectPlan(current))}>Reject all proposed changes</button>
      </div>
    </div> : <div className="today-proposal quiet" role="status">
      <div>
        <strong>{untouchedSample ? "Review the synthetic example." : planning.accepted?.origin === "synthetic-example" ? "The accepted record is still a synthetic example." : planning.accepted ? "Your accepted owner plan is active." : plan.origin === "owner-entered" ? "Your blank owner plan is ready." : plan.origin === "empty" ? "The example has been dismissed." : "Review the previous plan before accepting it."}</strong>
        <p>{storageMode === "ephemeral-handoff" ? "This handoff started a blank plan. Its edits remain in this page only and disappear when you leave; save controls are unavailable here." : untouchedSample ? "The appointment, pickup, savings entries, and trip are fabricated. Start your own blank plan or dismiss the example, then use invented details in this preview." : planning.accepted ? "Any changes below become a proposed revision and keep the previous accepted version for undo." : plan.origin === "owner-entered" ? storageMode === "protected-service" ? "Add any valid goal, savings target, workday appointment, household task, or shift you need. A handoff is optional; a partial handoff stays unresolved. Unsaved edits remain in memory. Accept a complete plan, then explicitly save an accepted or proposed revision through the owner-verified service. This synthetic-only path is not qualified for real personal, school, or financial records." : "Add any valid goal, savings target, workday appointment, household task, or shift you need. A handoff is optional; a partial handoff stays unresolved. This tab-only preview is not qualified for real personal, school, or financial records." : plan.origin === "empty" ? "No example appointment, handoff, trip, or savings amount is carried in this blank draft. Use invented details in this preview." : "This prior tab plan has an unknown original source. Review it before accepting changes."}</p>
      </div>
      <div className="today-plan-actions">
        {untouchedSample && <>
          <button type="button" className="today-button primary" onClick={() => setPlanning((current) => startOwnPlan(current))}>Start my own plan</button>
          <button type="button" className="today-button secondary" onClick={() => setPlanning((current) => dismissPlanExample(current))}>Dismiss example</button>
          <button type="button" className="today-button quiet" onClick={() => setPlanning((current) => acceptPlan(current))}>Accept synthetic example</button>
        </>}
        {!planning.accepted && plan.origin === "empty" && <button type="button" className="today-button primary" onClick={() => setPlanning((current) => startOwnPlan(current))}>Start my own plan</button>}
        {!planning.accepted && plan.origin === "owner-entered" && <button type="button" className="today-button primary" disabled={!ownerPlanReady} title={ownerPlanReady ? undefined : "Add one complete owner-entered planning item. A shift and handoff are optional."} onClick={() => setPlanning((current) => acceptPlan(current))}>Accept my plan</button>}
        {!planning.accepted && plan.origin === "legacy-unknown" && <button type="button" className="today-button primary" onClick={() => setPlanning((current) => acceptPlan(current))}>Accept reviewed plan</button>}
      </div>
    </div>}

    {paydayImpact && <section className="today-payday-impact" role="region" aria-label="Payday change impact review">
      <div className="today-payday-impact-heading"><div><span className="today-eyebrow">EXPECTED PAYDAY · REVIEW REQUIRED</span><h3>How this date change affects the week and savings plan</h3></div><span className="today-source-chip">UNCONFIRMED</span></div>
      <p>This compares the accepted estimate with the proposed date. It does not read a provider or confirm that income arrived.</p>
      <div className="today-payday-periods">
        {paydayImpact.periods.map((period) => <article key={period.id}>
          <strong>{formatDate(period.beforeDate)} <span aria-hidden="true">→</span> {formatDate(period.afterDate)}</strong>
          <small>Protected bills, essentials, and cushion · {formatMoney(period.beforeProtectedCents)} before → {formatMoney(period.afterProtectedCents)} proposed</small>
          <small>Available capacity · {formatMoney(period.beforeAvailableCents)} before → {formatMoney(period.afterAvailableCents)} proposed</small>
          <small>Goal contribution for this paycheck · {formatMoney(period.beforeGoalContributionCents)} before → {formatMoney(period.afterGoalContributionCents)} proposed</small>
        </article>)}
      </div>
      <div className="today-payday-weeks" aria-label="Weekly savings impact">
        {paydayImpact.weeks.map((week) => <div key={week.startDate}>
          <span>Week of {formatDate(week.startDate)}</span>
          <strong>{formatMoney(week.beforeGoalContributionCents)} before → {formatMoney(week.afterGoalContributionCents)} proposed</strong>
        </div>)}
      </div>
      <p className="today-payday-goal-impact">Savings target by {formatDate(paydayImpact.beforeGoalDueDate)} · {paydayImpact.beforeGoalReachedByDueDate ? "on track" : `${formatMoney(paydayImpact.beforeGoalGapCents)} short`} before → {paydayImpact.afterGoalReachedByDueDate ? "on track" : `${formatMoney(paydayImpact.afterGoalGapCents)} short`} proposed (deadline {formatDate(paydayImpact.afterGoalDueDate)}).</p>
      {paydayImpact.unchangedLongTermGoals.length > 0 && <p className="today-payday-unaffected">Unchanged long-term goals: {paydayImpact.unchangedLongTermGoals.map((goal) => goal.title).join(", ")}. Their milestones and prerequisites keep their current dates.</p>}
      <p className="today-payday-decision">Review the proposed revision above and choose Accept or Reject. No account read, transfer, bill payment, or provider action occurred.</p>
    </section>}

    {syntheticPlan && !untouchedSample && !leaveSyntheticPending && <p className="today-sample-exit-action">This accepted plan still comes from the synthetic example. <button type="button" className="today-link-button" onClick={() => setLeaveSyntheticPending(true)}>Start a blank plan</button></p>}
    {leaveSyntheticPending && syntheticPlan && <section className="today-sample-exit-review" role="region" aria-label="Confirm leaving the synthetic example">
      <strong>Start with a blank plan?</strong>
      <p>This clears the accepted synthetic example, its edits, manual progress, and revision history from this tab. The new plan contains no sample values.</p>
      <div><button type="button" className="today-button primary" onClick={startBlankPlanFromSample}>Clear sample and start blank</button><button type="button" className="today-button secondary" onClick={() => setLeaveSyntheticPending(false)}>Keep the sample</button></div>
    </section>}

    <nav className="today-horizon-tabs" aria-label="Planning horizon">
      {horizonLabels.map((item) => <button key={item.id} type="button" aria-pressed={horizon === item.id} onClick={() => setHorizon(item.id)}>{item.label}</button>)}
    </nav>

    {horizon === "today" ? <div className="today-main-grid">
      <section className="today-card today-goal-card" aria-labelledby={goalTitleID}>
        <div className="today-card-heading"><div><p className="today-eyebrow">SAVINGS GOAL</p><h3 id={goalTitleID}>{plan.goal.name}</h3></div><span className="today-source-chip">OWNER EDITED</span></div>
        <div className="today-progress" role="img" aria-label={`${Math.min(100, Math.round(plan.goal.savedCents / Math.max(plan.goal.targetCents, 1) * 100))}% of savings goal recorded`}>
          <span style={{ width: `${Math.min(100, Math.max(0, plan.goal.savedCents / Math.max(plan.goal.targetCents, 1) * 100))}%` }} />
        </div>
        <div className="today-goal-totals"><strong>{formatMoney(plan.goal.savedCents)}</strong><span>of {formatMoney(plan.goal.targetCents)} by {formatDate(plan.goal.dueDate)}</span></div>
        <div className="today-contribution-options" role="group" aria-label="Savings schedule">
          {savingsOptions.map((option) => <button key={option.id} type="button" className={option.id === (proposedSchedule ?? plan.goal.selectedSchedule) ? "selected" : ""} aria-pressed={option.id === (proposedSchedule ?? plan.goal.selectedSchedule)} onClick={() => setProposedSchedule(option.id)}>
            <span>{option.label}</span><strong>{option.reachedByDueDate ? `Target by ${formatDate(option.earliestCompletionDate ?? plan.goal.dueDate)}` : `${formatMoney(option.remainingGapCents)} short by target date`}</strong>
            <small>{option.contributions.map((entry) => `${formatDate(entry.date)} · ${formatMoney(entry.amountCents)}`).join(" / ")}</small>
          </button>)}
        </div>
        {proposedSavings && proposedSchedule !== plan.goal.selectedSchedule && <div className="today-scoped-review today-savings-review" role="region" aria-label="Savings schedule review" aria-live="polite">
          <div><span className="today-eyebrow">CURRENT CONTRIBUTIONS</span><strong>{selectedSavings.label}</strong>{selectedSavings.contributions.map((entry) => <small key={`current-${entry.date}`}>{formatDate(entry.date)} · {formatMoney(entry.amountCents)}</small>)}</div>
          <div><span className="today-eyebrow">PROPOSED CONTRIBUTIONS</span><strong>{proposedSavings.label}</strong>{proposedSavings.contributions.map((entry) => <small key={`proposed-${entry.date}`}>{formatDate(entry.date)} · {formatMoney(entry.amountCents)}</small>)}</div>
          <p>{proposedSavings.contributions.map((entry) => {
            const current = selectedSavings.contributions.find((candidate) => candidate.date === entry.date)?.amountCents ?? 0;
            const difference = entry.amountCents - current;
            return difference === 0 ? null : `${formatDate(entry.date)} changes by ${difference > 0 ? " +" : " −"}${formatMoney(Math.abs(difference))}.`;
          }).filter(Boolean).join(" ")} These are proposed personal-plan amounts; no transfer or payment is made.</p>
          {!savingsInputsReady && <p>Accept the full plan inputs first. This option was calculated from draft pay periods or goal amounts, so its schedule cannot be applied by itself.</p>}
          <div className="today-scoped-review-actions"><button type="button" className="today-button primary" disabled={!savingsInputsReady} onClick={acceptSavingsChoice}>Use this savings schedule in my plan</button><button type="button" className="today-button secondary" onClick={rejectSavingsChoice}>Keep current schedule</button></div>
        </div>}
        <div className="today-progress-entry">
          <label htmlFor="today-progress-amount">Record manual progress</label>
          <div><input id="today-progress-amount" type="number" inputMode="decimal" min="0.01" step="0.01" value={progressAmount} onChange={(event) => setProgressAmount(event.currentTarget.value)} /><button type="button" className="today-button secondary" onClick={recordProgress}>Add progress</button></div>
          <p role="status">{progressNotice || `${planning.progressEvents.length} owner-entered progress entries. Repeating an entry ID cannot count twice.`}</p>
        </div>
      </section>

      <section className="today-card today-work-card" id="today-workday-section" tabIndex={-1} aria-labelledby="today-work-title">
        <div className="today-card-heading"><div><p className="today-eyebrow">WORKDAY</p><h3 id="today-work-title">{plan.workAppointment.title || (plan.origin === "synthetic-example" ? "Work check-in" : "Add a work or class appointment")}</h3></div><span className="today-source-chip">{plan.origin === "synthetic-example" ? "SYNTHETIC EXAMPLE" : plan.origin === "legacy-unknown" ? "SOURCE UNKNOWN" : plan.origin === "empty" ? "NOT SET" : "OWNER PLAN"}</span></div>
        <div className="today-work-details">
          <label className="today-field" htmlFor="today-work-date"><span>Work date</span><input id="today-work-date" type="date" value={plan.workDate} onChange={(event) => {
            invalidateWeatherRead();
            const date = event.currentTarget.value;
            if (!date) return;
            changePlan({
              workDate: date,
              workAppointment: { ...plan.workAppointment, date },
              householdHandoff: {
                ...plan.householdHandoff,
                responsibility: "owner",
                lastDecision: "Recurring weekday changed; prior local draft and handoff confirmation cleared",
                lastDecisionAt: new Date().toISOString(),
              },
            }, "Changed the workday date and recurring weekday; any prior handoff draft or coverage was cleared.");
          }} /></label>
          <label className="today-field" htmlFor="today-arrival-time"><span>Arrive at</span><input id="today-arrival-time" type="time" value={plan.arrivalTime} onChange={(event) => {
            invalidateWeatherRead();
            changePlan({ arrivalTime: event.currentTarget.value, workAppointment: { ...plan.workAppointment, time: event.currentTarget.value } }, "Changed the work arrival time.");
          }} /></label>
        </div>
        <fieldset className="today-mode-picker"><legend>Where are you working?</legend><label><input type="radio" name="today-travel-mode" checked={plan.travelMode === "office"} onChange={() => changePlan({ travelMode: "office" }, "Selected an office workday.")} /> Office</label><label><input type="radio" name="today-travel-mode" checked={plan.travelMode === "home"} onChange={() => {
          invalidateWeatherRead();
          invalidateTrafficRead();
          const unavailableWeather: WeatherObservation = { kind: "unavailable", source: "Location observation cleared for work from home", sourceURL: "", retrievedAt: null, updatedAt: null, validFrom: null, validUntil: null, temperatureF: null, windMph: null, feelsLikeF: null, feelsLikeBasis: null, precipitationPercent: null, summary: "No location observation is kept while working from home.", stale: true, receiptDigest: null };
          setWeatherError("");
          setTrafficError("");
          setWeatherPointLabel("");
          setCommuteOrigin("");
          setCommuteDestination("");
          setForecastLatitude("");
          setForecastLongitude("");
          setPublicBronxExampleSelected(false);
          setTraffic(null);
          changePlan({ travelMode: "home", weather: unavailableWeather }, "Selected working from home; commute and location observations were cleared.");
        }} /> Working from home</label></fieldset>
        {plan.travelMode === "office" ? <>
          <fieldset className="today-route-picker"><legend>Commute estimate <span>synthetic · not live traffic</span></legend>
            {(["usual", "toll-free", "toll"] as const).map((route) => {
              const minutes = route === "usual" ? plan.usualDriveMinutes : route === "toll" ? plan.tollDriveMinutes : plan.tollFreeDriveMinutes;
              const label = route === "usual" ? "Usual route" : route === "toll" ? "Faster route with toll" : "No-toll route";
              return <label key={route} className="today-route-option"><input type="radio" name="today-route" checked={plan.routeChoice === route} onChange={() => changePlan({ routeChoice: route }, `Selected ${label.toLowerCase()}.`)} /><span><strong>{label}</strong><small>{minutes} min · depart {departureTime(plan, minutes)}{route === "toll" ? ` · ${formatMoney(plan.tollCostCents)} toll` : ""}</small></span></label>;
            })}
          </fieldset>
          <div className="today-route-buffers"><span>Arrive by <strong>{formatPlanTime(plan.arrivalTime)}</strong></span><span>Safety buffer <strong>{plan.safetyBufferMinutes} min</strong></span><span>Parking and walk <strong>{plan.parkingWalkMinutes} min</strong></span></div>
          <div className="today-commute-locations">
            {firstOwnerPlan && (!ownerPlanReady || publicBronxExampleSelected) && <div className="today-public-place-example">
              {!ownerPlanReady && <button type="button" className="today-button secondary" onClick={usePublicBronxExample}>Use public Bronx example</button>}
              {publicBronxExampleSelected && <span className="today-source-chip">PUBLIC DEMO SELECTED</span>}
              <p>Castle Hill Avenue → Griswold Avenue · coarse forecast point 40.83, -73.83 at the destination end · Saturday, November 21, 2026 · arrive at noon Eastern. Source: a public-place example included with BHG; NWS is contacted only after you tap Check forecast. No home or profile location is read. The commute estimate stays synthetic; the NYC sensor is a separate named segment. You can edit the route and point before using them.</p>
            </div>}
            <label className="today-field" htmlFor="today-commute-origin"><span>Route origin · kept in this tab</span><input id="today-commute-origin" type="text" maxLength={180} autoComplete="off" value={commuteOrigin} onChange={(event) => { setPublicBronxExampleSelected(false); setCommuteOrigin(event.currentTarget.value); }} placeholder="Enter a start point when you want a map route" /></label>
            <label className="today-field" htmlFor="today-commute-destination"><span>Route destination · kept in this tab</span><input id="today-commute-destination" type="text" maxLength={180} autoComplete="off" value={commuteDestination} onChange={(event) => { invalidateWeatherRead(); setPublicBronxExampleSelected(false); setCommuteDestination(event.currentTarget.value); }} placeholder="Enter a destination when you want a map route" /></label>
            {mapsRouteURL(commuteOrigin, commuteDestination) && <a className="today-link-button" href={mapsRouteURL(commuteOrigin, commuteDestination) ?? undefined} target="_blank" rel="noreferrer">Open this route in Google Maps</a>}
            <p className="today-route-privacy">Addresses stay in this tab until you open Maps. BHG does not send them to the weather service. Maps can calculate navigation after you open the link.</p>
          </div>
          <section className="today-weather-box" aria-labelledby="today-weather-title">
            <div className="today-inline-heading"><div><p className="today-eyebrow">OWNER-SELECTED DESTINATION · PUBLIC NWS FORECAST</p><h4 id="today-weather-title">Weather for the workday</h4></div><button type="button" className="today-button secondary" onClick={() => void checkWeather()} disabled={weatherBusy}>{weatherBusy ? "Reading…" : "Check forecast"}</button></div>
            <p>Choose a coarse forecast point. BHG sends coordinates rounded to about 1 km to the National Weather Service after you check. The route addresses are not included.</p>
            <div className="today-weather-point">
              <label className="today-field" htmlFor="today-forecast-latitude"><span>Destination latitude</span><input id="today-forecast-latitude" type="number" min="-90" max="90" step="0.0001" inputMode="decimal" value={forecastLatitude} onChange={(event) => { invalidateWeatherRead(); setPublicBronxExampleSelected(false); setForecastLatitude(event.currentTarget.value); }} placeholder="Latitude" /></label>
              <label className="today-field" htmlFor="today-forecast-longitude"><span>Destination longitude</span><input id="today-forecast-longitude" type="number" min="-180" max="180" step="0.0001" inputMode="decimal" value={forecastLongitude} onChange={(event) => { invalidateWeatherRead(); setPublicBronxExampleSelected(false); setForecastLongitude(event.currentTarget.value); }} placeholder="Longitude" /></label>
            </div>
            {weatherError && <p className="today-notice warning" role="alert">{weatherError}</p>}
            <div className="today-weather-observation">
              <span className={`today-source-chip ${plan.weather.kind === "live" ? "live" : ""}`}>{plan.weather.kind === "live" ? "PUBLIC OBSERVATION" : plan.weather.kind === "unavailable" ? "UNAVAILABLE" : "SYNTHETIC EXAMPLE"}</span>
              <strong>{plan.weather.summary} · {plan.weather.temperatureF ?? "—"}°F air</strong>
              {plan.weather.feelsLikeF !== null && <span>{plan.weather.feelsLikeF}°F feels-like {plan.weather.feelsLikeBasis === "owner-entered" ? "(synthetic example)" : "(derived wind chill)"}</span>}
              {plan.weather.feelsLikeBasis === "wind-chill" && <small>Wind chill uses temperature and wind under the official formula’s input limits. This is not an instrument reading.</small>}
              {plan.weather.kind === "live" && <>
                {weatherPointLabel && <span>{weatherPointLabel}</span>}
                <span>Destination time zone · {plan.weather.timeZone || "not recorded; refresh this forecast before relying on it"}</span>
                <span>Forecast validity · {formatDateTime(plan.weather.validFrom, plan.weather.timeZone ?? "UTC")} to {formatDateTime(plan.weather.validUntil, plan.weather.timeZone ?? "UTC")}</span>
                <span>Provider update · {formatDateTime(plan.weather.updatedAt, plan.weather.timeZone ?? "UTC")} ({observationAge(plan.weather.updatedAt)}) · BHG retrieved {formatDateTime(plan.weather.retrievedAt, plan.weather.timeZone ?? "UTC")} · source {!weatherSelectionMatches ? "not current for this selection" : weatherProviderFresh ? "fresh" : "stale"}</span>
                <span>{!weatherSelectionMatches ? "This observation belongs to a previous destination or appointment selection. It is shown as history; no outfit suggestion is shown. Check the forecast again for the updated selection." : weatherMatchesAppointment ? "This interval covers the selected appointment." : "This interval no longer covers the selected appointment; no outfit suggestion is shown."}</span>
              </>}
              {plan.weather.precipitationPercent !== null && <span>Precipitation chance · {plan.weather.precipitationPercent}%</span>}
              <p>{planning.paused ? "Recommendations are paused." : advice ?? (!weatherSelectionMatches ? "No outfit suggestion for the current destination or appointment." : "No live outfit suggestion while the observation is stale or unavailable.")}</p>
              {plan.weather.kind === "live" && <a className="today-link-button" href={plan.weather.sourceURL} target="_blank" rel="noreferrer">Open NWS source</a>}
            </div>
          </section>
          <section className="today-traffic-box" aria-labelledby="today-traffic-title">
            <div className="today-inline-heading"><div><p className="today-eyebrow">SEPARATE SENSOR OBSERVATION</p><h4 id="today-traffic-title">NYC road sensor sample</h4></div><button type="button" className="today-button secondary" onClick={() => void checkTraffic()} disabled={trafficBusy}>{trafficBusy ? "Reading…" : "Check sensor"}</button></div>
            <p>One named segment only. It is not your route and cannot produce a route ETA.</p>
            {trafficError && <p className="today-notice warning" role="alert">{trafficError}</p>}
            {traffic?.stale ? <div className="today-traffic-observation" role="status"><strong>Stale observation withdrawn</strong><span>Last source update <time dateTime={traffic.sourceUpdatedAt}>{formatDateTime(traffic.sourceUpdatedAt)}</time> · retrieved <time dateTime={traffic.retrievedAt}>{formatDateTime(traffic.retrievedAt)}</time></span><span>No live sensor observation, road-condition inference, or route estimate is available.</span></div> : traffic && <div className="today-traffic-observation"><strong>{traffic.segment} · {traffic.borough}</strong><span>Source updated <time dateTime={traffic.sourceUpdatedAt}>{formatDateTime(traffic.sourceUpdatedAt)}</time> · retrieved <time dateTime={traffic.retrievedAt}>{formatDateTime(traffic.retrievedAt)}</time></span><span>{traffic.sensorRecordPresent ? "Sensor record present · no route or clear-road inference" : "No sensor record · no road-condition inference"}</span><small>{traffic.disclaimer}</small></div>}
            {!traffic && trafficUnavailableAt && <div className="today-traffic-observation" role="status"><strong>No current traffic observation is available</strong><span>Last read attempt completed <time dateTime={trafficUnavailableAt}>{formatDateTime(trafficUnavailableAt)}</time>.</span><span>No source update time was returned, so BHG does not show an observation.</span></div>}
          </section>
        </> : <p className="today-home-work-note">Working from home removes commute and location observations. Your appointment and household plan remain here.</p>}
      </section>

      <section className="today-card today-edit-card" id="today-plan-editor" tabIndex={-1} aria-labelledby="today-edit-title">
        <div className="today-card-heading"><div><p className="today-eyebrow">EDIT THE SAME PLAN</p><h3 id="today-edit-title">Goal, pay periods, and a small task</h3></div><button type="button" className="today-button quiet" onClick={() => setPlanning((current) => undoAcceptedPlan(current))} disabled={planning.previousAccepted.length === 0}>Undo revision</button></div>
        <label className="today-field" htmlFor="today-goal-name"><span>Goal name</span><input id="today-goal-name" type="text" maxLength={80} value={plan.goal.name} onChange={(event) => changeGoal({ name: event.currentTarget.value || "Savings goal" }, "Edited the savings goal.")} /></label>
        <div className="today-edit-grid">
          {moneyInput(plan.goal.targetCents, (value) => changeGoal({ targetCents: value }, "Changed the savings target."), "Target", "today-goal-target")}
          {moneyInput(plan.goal.savedCents, (value) => changeGoal({ savedCents: value }, "Changed the saved amount."), "Already saved", "today-goal-saved")}
          <label className="today-field" htmlFor="today-goal-date"><span>Target date</span><input id="today-goal-date" type="date" value={plan.goal.dueDate} onChange={(event) => { if (event.currentTarget.value) changeGoal({ dueDate: event.currentTarget.value }, "Changed the savings target date."); }} /></label>
          <label className="today-field" htmlFor="today-pay-cadence"><span>Pay cadence · days</span><input id="today-pay-cadence" type="number" min="1" max="366" value={plan.goal.cadenceDays} onChange={(event) => {
            const cadence = Number(event.currentTarget.value);
            if (!Number.isSafeInteger(cadence) || cadence < 1 || cadence > 366) return;
            const dates = newPayDates(plan.goal.payPeriods[0]?.date ?? plan.goal.dueDate, cadence, plan.goal.payPeriods.length);
            changeGoal({ cadenceDays: cadence, payPeriods: plan.goal.payPeriods.map((period, index) => ({ ...period, date: dates[index] ?? period.date })) }, "Changed pay cadence and projected pay dates.");
          }} /></label>
        </div>
        <div className="today-pay-periods"><h4>Pay-period capacity after protected amounts</h4><p>All numbers are synthetic and editable. The schedule never assumes every dollar of pay is available.</p>
          {plan.goal.payPeriods.map((period, index) => <fieldset className="today-pay-period" key={`${index}-${period.date}`}><legend>Pay period {index + 1}</legend>
            <label className="today-field" htmlFor={`today-pay-date-${index}`}><span>Pay date</span><input id={`today-pay-date-${index}`} type="date" value={period.date} onChange={(event) => event.currentTarget.value && changePayPeriod(index, { date: event.currentTarget.value })} /></label>
            {moneyInput(period.netPayCents, (value) => changePayPeriod(index, { netPayCents: value }), "Net pay", `today-net-${index}`)}
            {moneyInput(period.protectedBillsCents, (value) => changePayPeriod(index, { protectedBillsCents: value }), "Protected bills", `today-bills-${index}`)}
            {moneyInput(period.protectedEssentialsCents, (value) => changePayPeriod(index, { protectedEssentialsCents: value }), "Essentials", `today-essentials-${index}`)}
            {moneyInput(period.cushionCents, (value) => changePayPeriod(index, { cushionCents: value }), "Protected cushion", `today-cushion-${index}`)}
            <p className="today-period-capacity">Available capacity · {formatMoney(Math.max(0, period.netPayCents - period.protectedBillsCents - period.protectedEssentialsCents - period.cushionCents))}</p>
          </fieldset>)}
        </div>
        <fieldset className="today-household-task-editor" id="today-household-tasks" tabIndex={-1}><legend>Dated household tasks</legend>
          <form className="today-quick-add" aria-label="Add a dated household task" onSubmit={(event) => { event.preventDefault(); addQuickStep(); }}>
            <label htmlFor={plansHouseholdTaskInputID}>Add a household task for {formatDate(plan.workDate)}</label>
            <div><input id={plansHouseholdTaskInputID} aria-label="New dated household task" maxLength={120} value={quickAddText} onChange={(event) => setQuickAddText(event.currentTarget.value)} placeholder="One small thing to do" /><button type="submit" className="today-button primary" disabled={!quickAddText.trim()}>Add household task</button></div>
            <small>The task uses this plan’s work date. You can change its date below.</small>
          </form>
          {householdTasksFor(plan).map((task) => <div className="today-household-task-row" key={task.id}>
            <label className="today-field"><span>Task</span><input aria-label={`Household task ${task.id} title`} type="text" maxLength={140} value={task.title} onChange={(event) => editHouseholdTask(task.id, { title: event.currentTarget.value })} /></label>
            <label className="today-field"><span>Date</span><input aria-label={`Household task ${task.id} date`} type="date" value={task.date} onChange={(event) => { if (event.currentTarget.value) editHouseholdTask(task.id, { date: event.currentTarget.value }); }} /></label>
            <button type="button" className="today-button quiet" onClick={() => removeHouseholdTask(task.id)}>Remove this task</button>
          </div>)}
          {householdTasksFor(plan).length === 0 && <p>No household tasks yet. Add one here or in Today; it will appear in the shared Today and Week agenda.</p>}
          <p>Complete and reopen each task from the shared Today or Week agenda. Editing or removing one task keeps the other task records.</p>
        </fieldset>
      </section>

      <section className="today-card today-provider-card" aria-labelledby="today-providers-title">
        <div className="today-card-heading"><div><p className="today-eyebrow">SOURCE READINESS</p><h3 id="today-providers-title">Money connections</h3></div><button type="button" className="today-link-button" onClick={onOpenConnections}>Review all connections</button></div>
        <p>Provider screens show what is implemented and what is gated. Opening a provider never creates a link or sends credentials.</p>
        <div className="today-provider-list">{moneyCapabilities.map((capability) => <article key={capability.id} className="today-provider-row"><div><strong>{capability.provider}</strong><span>{capability.operation}</span><small>{capability.reason}</small>{capability.nextStep && <small><strong>Next:</strong> {capability.nextStep}</small>}</div><span className={`today-readiness readiness-${capability.readiness}`}>{connectionReadinessLabel(capability.readiness)}</span></article>)}</div>
      </section>

      <div className="today-boundary-note"><strong>Current boundary:</strong> real bank linking, account tokens, transaction data, and provider sync are disabled. PayPal reporting remains synthetic. This plan does not send money, record payments, or send invoices.</div>
    </div> : <div className="today-horizon-view">{showHorizonSummary()}<section className="today-card"><p className="today-eyebrow">SAME PLAN · {horizon.toUpperCase()}</p><h3>{plan.goal.name}</h3><p>{formatMoney(plan.goal.savedCents)} saved toward {formatMoney(plan.goal.targetCents)} by {formatDate(plan.goal.dueDate)}.</p><ol className="today-schedule-list">{selectedSavings.contributions.map((entry) => <li key={`${entry.date}-${entry.payPeriodIndex}`}><span>{formatDate(entry.date)}</span><strong>{formatMoney(entry.amountCents)}</strong></li>)}</ol><p>Accepted revision: {planning.accepted ? "yes" : "not yet"} · recommendations: {planning.paused ? "paused" : "active"}</p></section></div>}

    {/* Keep the budget panel mounted across horizon changes; hidden preserves its unsaved page-memory draft. */}
    {cashflowDetails && <details
      ref={cashflowDetailsRef}
      className="today-cashflow-details"
      id="today-money-cashflow"
      tabIndex={-1}
      hidden={horizon !== "today"}
    ><summary>Money · open the 30-day cashflow detail</summary><div>{cashflowDetails}</div></details>}

    <WeeklyShiftHandoffPanel
      plan={plan}
      horizon={horizon}
      onPlanChange={(next, reason) => setPlanning((current) => nextPlanState(current, next, reason, storageMode === "ephemeral-handoff"))}
      onAcceptChoice={scopedChoicesReady ? acceptChoice : undefined}
      onRejectChoice={rejectChoice}
    />

    {storageMode !== "ephemeral-handoff" && <HouseholdPlanPersistencePanel
      plan={plan}
      onReopen={reopenProtectedHouseholdPlan}
      onSaved={recordProtectedHouseholdSave}
      onOwnerSessionLost={clearProtectedHouseholdOverlay}
    />}

    {storageMode !== "ephemeral-handoff" && <AcceptedPlanPersistencePanel
      acceptedPlan={planning.accepted}
      draftPlan={planning.draft}
      proposalReason={planning.proposalReason}
      progressEvents={planning.progressEvents}
      decisions={planning.decisions}
      autoReopen={storageMode === "protected-service"}
      onReopen={reopenProtectedAcceptedPlan}
      onReopenProposal={reopenProtectedAcceptedPlanProposal}
      onSaved={recordProtectedAcceptedPlanSave}
      onProposalSaved={recordProtectedAcceptedPlanProposalSave}
      onOwnerSessionLost={clearProtectedAcceptedPlanOverlay}
      onAttachSourceReference={attachProtectedPlanSourceReference}
    />}

    <div className="today-boundary-note"><strong>Storage boundary:</strong> {storageMode === "ephemeral-handoff" ? "this one-use plan remains in page memory and disappears when you leave; it is not saved to BHG." : storageMode === "protected-service" ? "unsaved edits remain in memory until you choose to save." : "unsaved edits remain in this tab."} {storageMode !== "ephemeral-handoff" && <>The owner storage card can explicitly save accepted or proposed savings, trip, and goal fields for Continuity to read through the same owner session. This synthetic-only protected path is not qualified for real personal or financial data; household fields use a separate protected card.</>}</div>

    <div id="today-calendar-plan" className="today-plan-jump-target" tabIndex={-1}>{renderCalendarSection()}</div>

    <div id="today-dated-agenda" className="today-plan-jump-target" tabIndex={-1}>
      <PlanningAgendaPanel
        plan={plan}
        acceptedPlan={planning.accepted}
        horizon={horizon}
        calendarEvents={calendarEventChoices}
        onOpenHouseholdTaskEntry={openHouseholdTaskEntry}
        onAddHouseholdTask={addHouseholdTask}
        onPlanChange={(next, reason) => setPlanning((current) => nextPlanState(current, next, reason, storageMode === "ephemeral-handoff"))}
      />
    </div>

    <TripAndGoalsPanel
      plan={plan}
      acceptedPlan={planning.accepted}
      previousAccepted={planning.previousAccepted}
      decisions={planning.decisions}
      horizon={horizon}
      storageMode={storageMode}
      onPlanChange={(next, reason) => setPlanning((current) => nextPlanState(current, next, reason, storageMode === "ephemeral-handoff"))}
      otherAppHref={otherAppHref}
      otherAppLabel={otherAppLabel}
      onOpenOtherApp={canOfferSessionHandoff ? openSessionHandoffReview : undefined}
    />

    <footer className="today-partner-footer"><span>{storageMode === "ephemeral-handoff" ? "One-use plan · page memory only" : storageMode === "protected-service" ? "Unsaved planning edits · in memory until explicitly saved" : "Unsaved planning edits · this tab only"}</span><button type="button" className="today-button secondary" onClick={() => setPlanning((current) => setPlanPaused(current, !current.paused))}>{planning.paused ? "Resume recommendations" : "Pause recommendations"}</button></footer>
    {renderSessionHandoffDialog()}
  </section>;
}

export default TodayPlanningPartnerPanel;
