import { isValidIanaTimeZone } from "./today-planning-partner.ts";
import type { ManualProgressEvent, PlanningDecision, TodayPlan, TodayPlanSourceReference, TodayPlanningState } from "./today-planning-partner.ts";

export type AcceptedPlanPayload = {
  schema_version: 1;
  plan_id: string;
  work_date: string;
  origin: "owner-entered" | "legacy-unknown";
  goal: {
    name: string;
    target_cents: number;
    saved_cents: number;
    due_date: string;
    cadence_days: number;
    pay_periods: Array<{ id: string; date: string; net_pay_cents: number; protected_bills_cents: number; protected_essentials_cents: number; cushion_cents: number }>;
    selected_schedule: "earlier" | "reserve-first" | "";
  };
  trips: Array<{
    id: string;
    mode: "personal" | "business";
    title: string;
    origin: string;
    origin_time_zone: string;
    origin_time_zone_confirmed: boolean;
    destination: string;
    destination_time_zone: string;
    destination_time_zone_confirmed: boolean;
    flight: { reservation_status: "booked" | "not-booked"; booked_departure_date: string; booked_departure_time: string; planned_departure_date: string; planned_departure_time: string; duration_minutes: number };
    hotel: { reservation_status: "booked" | "not-booked"; name: string; scheduled_check_in_date: string; scheduled_check_in_time: string; proposed_check_in_date: string; proposed_check_in_time: string };
    meeting: { status: "scheduled" | "tentative"; title: string; scheduled_date: string; scheduled_time: string; proposed_date: string; proposed_time: string; duration_minutes: number; scheduled_format: "in-person" | "remote"; proposed_format: "in-person" | "remote" };
    funding: { fare_cents: number; hotel_cents: number; ground_cents: number; saved_cents: number; due_date: string };
    follow_up: { task_added: boolean; task_title: string };
  }>;
  long_term_goals: Array<{
    id: string;
    kind: "annual" | "job" | "training";
    title: string;
    target_date: string;
    source_note: string;
    milestones: Array<{ id: string; title: string; date: string; prerequisite_id: string | null; done: boolean }>;
  }>;
  progress_events: Array<{ event_id: string; amount_cents: number; date: string; source: "owner-entered" }>;
  decisions: Array<{ at: string; action: PlanningDecision["action"]; note: string }>;
  source_refs: Array<{ source_id: string; version: number; sha256: string; span_id?: string; assertion_id?: string; assertion_version?: number }>;
};

export type AcceptedPlanRevision = {
  plan_revision: number;
  store_revision: number;
  recorded_at: string;
  digest: string;
  plan: AcceptedPlanPayload;
};

export type AcceptedPlanProposalPayload = {
  schema_version: 1;
  plan_id: string;
  base_plan_revision: number;
  reason: string;
  plan: AcceptedPlanPayload;
};

export type AcceptedPlanProposalRevision = {
  status: "draft" | "proposed" | "stale";
  proposal_revision: number;
  store_revision: number;
  base_plan_revision: number;
  recorded_at: string;
  digest: string;
  proposal: AcceptedPlanProposalPayload;
};

export type AcceptedPlanSnapshot = {
  owner_binding: string;
  store_id: string;
  store_revision: number;
  plan_store_revision: number;
  plan_revision: number;
  digest?: string;
  current?: AcceptedPlanPayload;
  proposal?: AcceptedPlanProposalRevision;
  history: AcceptedPlanRevision[];
};

export type AcceptedPlanWriteResult = {
  snapshot: AcceptedPlanSnapshot;
  receipt: { owner_binding: string; store_id: string; plan_id: string; committed_store_revision: number; plan_revision: number; digest: string; recorded_at: string };
};

export type AcceptedPlanProposalWriteResult = {
  snapshot: AcceptedPlanSnapshot;
  receipt: { owner_binding: string; store_id: string; plan_id: string; committed_store_revision: number; plan_revision: number; proposal_revision: number; base_plan_revision: number; digest: string; recorded_at: string };
};

export type AcceptedPlanForgetResult = {
  owner_binding: string;
  store_id: string;
  plan_id: string;
  store_revision: number;
  removed_revisions: number;
  removed_proposal: boolean;
  removed_from_current_store: boolean;
  backups_inspected: boolean;
  complete: boolean;
};

export type AcceptedPlanSourceOptionPassage = {
  assertion_id: string;
  assertion_version: number;
  span_id: string;
  quote: string;
  predicate: string;
  value: string;
};

export type AcceptedPlanSourceOption = {
  source_id: string;
  version: 1;
  filename: string;
  sha256: string;
  byte_length: number;
  passages: AcceptedPlanSourceOptionPassage[];
};

export type AcceptedPlanSourceOptions = {
  data_boundary: "synthetic-only-unqualified";
  sources: AcceptedPlanSourceOption[];
};

export type AcceptedPlanApiFailure = "owner-session" | "unavailable" | "conflict" | "invalid" | "request" | "malformed";

export class AcceptedPlanApiError extends Error {
  readonly kind: AcceptedPlanApiFailure;

  constructor(kind: AcceptedPlanApiFailure, message: string) {
    super(message);
    this.name = "AcceptedPlanApiError";
    this.kind = kind;
  }
}

export type AcceptedPlanSlice = Pick<TodayPlan, "goal" | "trips" | "longTermGoals" | "sourceRefs">;
export type AcceptedPlanSessionBaseline = {
  draft: AcceptedPlanSlice;
  accepted: AcceptedPlanSlice | null;
  previousAccepted: AcceptedPlanSlice[];
};

const acceptedPlanID = "today-plan";
const genericDecisionNote = "Owner reviewed a planning decision.";

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

function sameKeys(value: Record<string, unknown>, expected: string[]): boolean {
  const keys = Object.keys(value);
  return keys.length === expected.length && expected.every((key) => Object.prototype.hasOwnProperty.call(value, key));
}

function validDate(value: unknown, optional = false): value is string {
  if (optional && value === "") return true;
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/u.test(value)) return false;
  const parsed = new Date(`${value}T00:00:00.000Z`);
  return Number.isFinite(parsed.getTime()) && parsed.toISOString().slice(0, 10) === value;
}

function validText(value: unknown, limit: number): value is string {
  return typeof value === "string" && value.length <= limit && !/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/u.test(value);
}

function validToken(value: unknown): value is string {
  return typeof value === "string" && /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/u.test(value);
}

function validCents(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

function validTime(value: unknown, optional = false): value is string {
  return optional && value === "" || typeof value === "string" && /^(?:[01]\d|2[0-3]):[0-5]\d$/u.test(value);
}

function validConfirmedTimeZone(value: unknown, confirmed: unknown): boolean {
  return typeof confirmed === "boolean" && (value === "" ? !confirmed : isValidIanaTimeZone(value));
}

function validDateTime(value: unknown): value is string {
  return typeof value === "string" && Number.isFinite(Date.parse(value));
}

export function toAcceptedPlanPayload(
  plan: TodayPlan | null,
  progressEvents: ManualProgressEvent[] = [],
  decisions: PlanningDecision[] = [],
): AcceptedPlanPayload | null {
  if (!plan || plan.origin !== "owner-entered" || !validDate(plan.workDate)) return null;
  const payload: AcceptedPlanPayload = {
    schema_version: 1,
    plan_id: acceptedPlanID,
    work_date: plan.workDate,
    origin: "owner-entered",
    goal: {
      name: plan.goal.name,
      target_cents: plan.goal.targetCents,
      saved_cents: plan.goal.savedCents,
      due_date: plan.goal.dueDate,
      cadence_days: plan.goal.cadenceDays,
      pay_periods: plan.goal.payPeriods.map((period, index) => ({
        id: period.id ?? `pay-period-${index + 1}`,
        date: period.date,
        net_pay_cents: period.netPayCents,
        protected_bills_cents: period.protectedBillsCents,
        protected_essentials_cents: period.protectedEssentialsCents,
        cushion_cents: period.cushionCents,
      })),
      selected_schedule: plan.goal.selectedSchedule,
    },
    trips: plan.trips.map((trip) => ({
      id: trip.id,
      mode: trip.mode,
      title: trip.title,
      origin: trip.origin,
      origin_time_zone: trip.originTimeZone,
      origin_time_zone_confirmed: trip.originTimeZoneConfirmed ?? false,
      destination: trip.destination,
      destination_time_zone: trip.destinationTimeZone,
      destination_time_zone_confirmed: trip.destinationTimeZoneConfirmed ?? false,
      flight: {
        reservation_status: trip.flight.reservationStatus,
        booked_departure_date: trip.flight.bookedDepartureDate,
        booked_departure_time: trip.flight.bookedDepartureTime,
        planned_departure_date: trip.flight.plannedDepartureDate,
        planned_departure_time: trip.flight.plannedDepartureTime,
        duration_minutes: trip.flight.durationMinutes,
      },
      hotel: {
        reservation_status: trip.hotel.reservationStatus,
        name: trip.hotel.name,
        scheduled_check_in_date: trip.hotel.scheduledCheckInDate,
        scheduled_check_in_time: trip.hotel.scheduledCheckInTime,
        proposed_check_in_date: trip.hotel.proposedCheckInDate,
        proposed_check_in_time: trip.hotel.proposedCheckInTime,
      },
      meeting: {
        status: trip.meeting.status,
        title: trip.meeting.title,
        scheduled_date: trip.meeting.scheduledDate,
        scheduled_time: trip.meeting.scheduledTime,
        proposed_date: trip.meeting.proposedDate,
        proposed_time: trip.meeting.proposedTime,
        duration_minutes: trip.meeting.durationMinutes,
        scheduled_format: trip.meeting.scheduledFormat,
        proposed_format: trip.meeting.proposedFormat,
      },
      funding: {
        fare_cents: trip.funding.fareCents,
        hotel_cents: trip.funding.hotelCents,
        ground_cents: trip.funding.groundCents,
        saved_cents: trip.funding.savedCents,
        due_date: trip.funding.dueDate,
      },
      follow_up: { task_added: trip.followUp.taskAdded, task_title: trip.followUp.taskTitle },
    })),
    long_term_goals: plan.longTermGoals.map((goal) => ({
      id: goal.id,
      kind: goal.kind,
      title: goal.title,
      target_date: goal.targetDate,
      source_note: goal.sourceNote,
      milestones: goal.milestones.map((milestone) => ({
        id: milestone.id,
        title: milestone.title,
        date: milestone.date,
        prerequisite_id: milestone.prerequisiteId,
        done: milestone.done,
      })),
    })),
    progress_events: progressEvents.map((event) => ({ event_id: event.eventID, amount_cents: event.amountCents, date: event.date, source: "owner-entered" })),
    decisions: decisions.map((decision) => ({ at: decision.at, action: decision.action, note: genericDecisionNote })),
    source_refs: (plan.sourceRefs ?? []).map((reference) => ({
      source_id: reference.sourceID,
      version: reference.version,
      sha256: reference.sha256,
      ...(reference.spanID ? { span_id: reference.spanID } : {}),
      ...(reference.assertionID ? { assertion_id: reference.assertionID } : {}),
      ...(reference.assertionVersion ? { assertion_version: reference.assertionVersion } : {}),
    })),
  };
  return isAcceptedPlanPayload(payload) ? payload : null;
}

export function isAcceptedPlanPayload(value: unknown): value is AcceptedPlanPayload {
  if (!isRecord(value) || !sameKeys(value, ["schema_version", "plan_id", "work_date", "origin", "goal", "trips", "long_term_goals", "progress_events", "decisions", "source_refs"])) return false;
  if (value.schema_version !== 1 || !validToken(value.plan_id) || !validDate(value.work_date) ||
      (value.origin !== "owner-entered" && value.origin !== "legacy-unknown") || !isRecord(value.goal) ||
      !Array.isArray(value.trips) || value.trips.length > 32 || !Array.isArray(value.long_term_goals) || value.long_term_goals.length > 32 ||
      !Array.isArray(value.progress_events) || value.progress_events.length > 500 || !Array.isArray(value.decisions) || value.decisions.length > 500 ||
      !Array.isArray(value.source_refs) || value.source_refs.length > 128) return false;
  const goal = value.goal;
  if (!sameKeys(goal, ["name", "target_cents", "saved_cents", "due_date", "cadence_days", "pay_periods", "selected_schedule"]) ||
      !validText(goal.name, 80) || !validCents(goal.target_cents) || !validCents(goal.saved_cents) || !validDate(goal.due_date, true) ||
      !Number.isSafeInteger(goal.cadence_days) || Number(goal.cadence_days) < 0 || Number(goal.cadence_days) > 366 ||
      !(goal.selected_schedule === "" || goal.selected_schedule === "earlier" || goal.selected_schedule === "reserve-first") ||
      !Array.isArray(goal.pay_periods) || goal.pay_periods.length > 520) return false;
  const periodIDs = new Set<string>();
  for (const entry of goal.pay_periods) {
    if (!isRecord(entry) || !sameKeys(entry, ["id", "date", "net_pay_cents", "protected_bills_cents", "protected_essentials_cents", "cushion_cents"]) ||
        !validToken(entry.id) || periodIDs.has(entry.id) || !validDate(entry.date) ||
        ![entry.net_pay_cents, entry.protected_bills_cents, entry.protected_essentials_cents, entry.cushion_cents].every(validCents)) return false;
    periodIDs.add(entry.id);
  }
  const tripIDs = new Set<string>();
  for (const entry of value.trips) {
    if (!isAcceptedTrip(entry) || tripIDs.has(entry.id)) return false;
    tripIDs.add(entry.id);
  }
  const goalIDs = new Set<string>();
  for (const entry of value.long_term_goals) {
    if (!isAcceptedLongTermGoal(entry) || goalIDs.has(entry.id)) return false;
    goalIDs.add(entry.id);
  }
  const progressIDs = new Set<string>();
  for (const entry of value.progress_events) {
    if (!isRecord(entry) || !sameKeys(entry, ["event_id", "amount_cents", "date", "source"]) || !validToken(entry.event_id) ||
        progressIDs.has(entry.event_id) || !Number.isSafeInteger(entry.amount_cents) || Number(entry.amount_cents) <= 0 ||
        !validDate(entry.date) || entry.source !== "owner-entered") return false;
    progressIDs.add(entry.event_id);
  }
  for (const entry of value.decisions) {
    if (!isRecord(entry) || !sameKeys(entry, ["at", "action", "note"]) || !validDateTime(entry.at) ||
        !["accepted", "rejected", "paused", "resumed", "progress-recorded", "undo"].includes(String(entry.action)) || !validText(entry.note, 500)) return false;
  }
  for (const entry of value.source_refs) {
    if (!isRecord(entry) || !["source_id", "version", "sha256"].every((key) => Object.prototype.hasOwnProperty.call(entry, key)) ||
        Object.keys(entry).some((key) => !["source_id", "version", "sha256", "span_id", "assertion_id", "assertion_version"].includes(key)) ||
        !validToken(entry.source_id) || !Number.isSafeInteger(entry.version) || Number(entry.version) < 1 ||
        typeof entry.sha256 !== "string" || !/^[a-f0-9]{64}$/u.test(entry.sha256) ||
        entry.span_id !== undefined && !validToken(entry.span_id) ||
        entry.assertion_id !== undefined && (!validToken(entry.assertion_id) || !Number.isSafeInteger(entry.assertion_version) || Number(entry.assertion_version) < 1) ||
        entry.assertion_id === undefined && entry.assertion_version !== undefined) return false;
  }
  return (validText(goal.name, 80) && goal.name.trim().length > 0 && Number(goal.target_cents) > 0) || value.trips.length > 0 || value.long_term_goals.length > 0;
}

function isAcceptedTrip(value: unknown): value is AcceptedPlanPayload["trips"][number] {
  if (!isRecord(value) || !sameKeys(value, ["id", "mode", "title", "origin", "origin_time_zone", "origin_time_zone_confirmed", "destination", "destination_time_zone", "destination_time_zone_confirmed", "flight", "hotel", "meeting", "funding", "follow_up"])) return false;
  const flight = value.flight;
  const hotel = value.hotel;
  const meeting = value.meeting;
  const funding = value.funding;
  const followUp = value.follow_up;
  return validToken(value.id) && (value.mode === "personal" || value.mode === "business") && validText(value.title, 120) &&
    validText(value.origin, 160) && validConfirmedTimeZone(value.origin_time_zone, value.origin_time_zone_confirmed) &&
    validText(value.destination, 160) && validConfirmedTimeZone(value.destination_time_zone, value.destination_time_zone_confirmed) &&
    isRecord(flight) && sameKeys(flight, ["reservation_status", "booked_departure_date", "booked_departure_time", "planned_departure_date", "planned_departure_time", "duration_minutes"]) &&
    ["booked", "not-booked"].includes(String(flight.reservation_status)) && validDate(flight.booked_departure_date, true) && validTime(flight.booked_departure_time, true) &&
    validDate(flight.planned_departure_date) && validTime(flight.planned_departure_time, true) && Number.isSafeInteger(flight.duration_minutes) && Number(flight.duration_minutes) >= 0 && Number(flight.duration_minutes) <= 2880 &&
    isRecord(hotel) && sameKeys(hotel, ["reservation_status", "name", "scheduled_check_in_date", "scheduled_check_in_time", "proposed_check_in_date", "proposed_check_in_time"]) &&
    ["booked", "not-booked"].includes(String(hotel.reservation_status)) && validText(hotel.name, 160) && validDate(hotel.scheduled_check_in_date, true) && validTime(hotel.scheduled_check_in_time, true) &&
    validDate(hotel.proposed_check_in_date, true) && validTime(hotel.proposed_check_in_time, true) &&
    isRecord(meeting) && sameKeys(meeting, ["status", "title", "scheduled_date", "scheduled_time", "proposed_date", "proposed_time", "duration_minutes", "scheduled_format", "proposed_format"]) &&
    ["scheduled", "tentative"].includes(String(meeting.status)) && validText(meeting.title, 160) && validDate(meeting.scheduled_date, true) && validTime(meeting.scheduled_time, true) &&
    validDate(meeting.proposed_date, true) && validTime(meeting.proposed_time, true) && Number.isSafeInteger(meeting.duration_minutes) && Number(meeting.duration_minutes) >= 0 && Number(meeting.duration_minutes) <= 1440 &&
    ["in-person", "remote"].includes(String(meeting.scheduled_format)) && ["in-person", "remote"].includes(String(meeting.proposed_format)) &&
    isRecord(funding) && sameKeys(funding, ["fare_cents", "hotel_cents", "ground_cents", "saved_cents", "due_date"]) &&
    [funding.fare_cents, funding.hotel_cents, funding.ground_cents, funding.saved_cents].every(validCents) && validDate(funding.due_date, true) &&
    isRecord(followUp) && sameKeys(followUp, ["task_added", "task_title"]) && typeof followUp.task_added === "boolean" && validText(followUp.task_title, 160);
}

function isAcceptedLongTermGoal(value: unknown): value is AcceptedPlanPayload["long_term_goals"][number] {
  if (!isRecord(value) || !sameKeys(value, ["id", "kind", "title", "target_date", "source_note", "milestones"]) || !Array.isArray(value.milestones) || value.milestones.length > 64) return false;
  if (!validToken(value.id) || !["annual", "job", "training"].includes(String(value.kind)) || !validText(value.title, 160) ||
      !validDate(value.target_date) || !validText(value.source_note, 1000)) return false;
  const milestoneIDs = new Set<string>();
  for (const milestone of value.milestones) {
    if (!isRecord(milestone) || !sameKeys(milestone, ["id", "title", "date", "prerequisite_id", "done"]) || !validToken(milestone.id) ||
        milestoneIDs.has(milestone.id) || !validText(milestone.title, 160) || !validDate(milestone.date) ||
        !(milestone.prerequisite_id === null || validToken(milestone.prerequisite_id)) || typeof milestone.done !== "boolean") return false;
    milestoneIDs.add(milestone.id);
  }
  return value.milestones.every((milestone) => milestone.prerequisite_id === null || milestoneIDs.has(milestone.prerequisite_id));
}

export function isAcceptedPlanSnapshot(value: unknown): value is AcceptedPlanSnapshot {
  if (!isRecord(value) || typeof value.owner_binding !== "string" || !/^owner:[a-f0-9]{64}$/u.test(value.owner_binding) ||
      typeof value.store_id !== "string" || value.store_id.length === 0 || !Number.isSafeInteger(value.store_revision) || Number(value.store_revision) < 0 ||
      !Number.isSafeInteger(value.plan_store_revision) || Number(value.plan_store_revision) < 0 || !Number.isSafeInteger(value.plan_revision) || Number(value.plan_revision) < 0 ||
      !Array.isArray(value.history) || value.history.length > 20) return false;
  if (value.current === undefined) {
    if (value.plan_revision !== 0 || value.plan_store_revision !== 0 || value.digest !== undefined || value.history.length !== 0) return false;
  } else {
    if (!isAcceptedPlanPayload(value.current) || typeof value.digest !== "string" || !/^[a-f0-9]{64}$/u.test(value.digest) ||
        Number(value.plan_revision) < 1 || Number(value.plan_store_revision) < 1 || Number(value.plan_store_revision) > Number(value.store_revision) ||
        value.history.length === 0) return false;
    let priorRevision = Number.POSITIVE_INFINITY;
    for (const revision of value.history) {
      if (!isRecord(revision) || !Number.isSafeInteger(revision.plan_revision) || !Number.isSafeInteger(revision.store_revision) ||
          typeof revision.recorded_at !== "string" || !validDateTime(revision.recorded_at) || typeof revision.digest !== "string" ||
          !/^[a-f0-9]{64}$/u.test(revision.digest) || !isAcceptedPlanPayload(revision.plan) ||
          Number(revision.plan_revision) >= priorRevision || Number(revision.store_revision) > Number(value.store_revision)) return false;
      priorRevision = Number(revision.plan_revision);
    }
    const currentRevision = value.history[0];
    if (!isRecord(currentRevision) || currentRevision.plan_revision !== value.plan_revision || currentRevision.store_revision !== value.plan_store_revision ||
        currentRevision.digest !== value.digest || JSON.stringify(currentRevision.plan) !== JSON.stringify(value.current)) return false;
  }
  if (value.proposal === undefined) return true;
  const revision = value.proposal;
  if (!isRecord(revision) || !sameKeys(revision, ["status", "proposal_revision", "store_revision", "base_plan_revision", "recorded_at", "digest", "proposal"]) ||
      !["draft", "proposed", "stale"].includes(String(revision.status)) ||
      !Number.isSafeInteger(revision.proposal_revision) || Number(revision.proposal_revision) < 1 ||
      !Number.isSafeInteger(revision.store_revision) || Number(revision.store_revision) < 1 || Number(revision.store_revision) > Number(value.store_revision) ||
      Number(revision.proposal_revision) > Number(revision.store_revision) || !Number.isSafeInteger(revision.base_plan_revision) || Number(revision.base_plan_revision) < 0 ||
      typeof revision.recorded_at !== "string" || !validDateTime(revision.recorded_at) || typeof revision.digest !== "string" || !/^[a-f0-9]{64}$/u.test(revision.digest) ||
      !isAcceptedPlanProposalPayload(revision.proposal) || revision.proposal.base_plan_revision !== revision.base_plan_revision ||
      revision.base_plan_revision > Number.MAX_SAFE_INTEGER) return false;
  const expectedStatus = Number(revision.base_plan_revision) === Number(value.plan_revision)
    ? Number(value.plan_revision) === 0 ? "draft" : "proposed"
    : "stale";
  return revision.status === expectedStatus;
}

export function isAcceptedPlanProposalPayload(value: unknown): value is AcceptedPlanProposalPayload {
  return isRecord(value) && sameKeys(value, ["schema_version", "plan_id", "base_plan_revision", "reason", "plan"]) &&
    value.schema_version === 1 && validToken(value.plan_id) && Number.isSafeInteger(value.base_plan_revision) && Number(value.base_plan_revision) >= 0 &&
    validText(value.reason, 500) && isAcceptedPlanPayload(value.plan) && value.plan.origin === "owner-entered" && value.plan_id === value.plan.plan_id;
}

export function isAcceptedPlanWriteResult(value: unknown, requested: AcceptedPlanPayload, expected: AcceptedPlanSnapshot): value is AcceptedPlanWriteResult {
  if (!isRecord(value) || !isAcceptedPlanSnapshot(value.snapshot) || !isRecord(value.receipt)) return false;
  const snapshot = value.snapshot;
  const receipt = value.receipt;
  return snapshot.current !== undefined && JSON.stringify(snapshot.current) === JSON.stringify(requested) &&
    snapshot.owner_binding === expected.owner_binding && snapshot.store_id === expected.store_id &&
    snapshot.plan_revision === expected.plan_revision + 1 && snapshot.plan_store_revision === expected.store_revision + 1 &&
    snapshot.store_revision >= snapshot.plan_store_revision && snapshot.digest === receipt.digest &&
    receipt.owner_binding === snapshot.owner_binding && receipt.store_id === snapshot.store_id && receipt.plan_id === requested.plan_id &&
    receipt.committed_store_revision === snapshot.plan_store_revision && receipt.plan_revision === snapshot.plan_revision &&
    receipt.recorded_at === snapshot.history[0]?.recorded_at;
}

export async function readProtectedAcceptedPlan(fetcher: typeof fetch = fetch): Promise<AcceptedPlanSnapshot> {
  const response = await fetcher("/api/v1/accepted-plan", { method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store" });
  if (!response.ok) throw await apiFailure(response);
  let value: unknown;
  try { value = await response.json(); } catch { throw new AcceptedPlanApiError("malformed", "BHG returned an unreadable accepted-plan snapshot."); }
  if (!isAcceptedPlanSnapshot(value)) throw new AcceptedPlanApiError("malformed", "BHG returned an incomplete accepted-plan snapshot.");
  return value;
}

export function isAcceptedPlanSourceOptions(value: unknown): value is AcceptedPlanSourceOptions {
  if (!isRecord(value) || value.data_boundary !== "synthetic-only-unqualified" || !Array.isArray(value.sources) || value.sources.length > 100) return false;
  for (const source of value.sources) {
    if (!isRecord(source) || !sameKeys(source, ["source_id", "version", "filename", "sha256", "byte_length", "passages"]) ||
        !validToken(source.source_id) || source.version !== 1 || !validText(source.filename, 256) || source.filename.length === 0 ||
        typeof source.sha256 !== "string" || !/^[a-f0-9]{64}$/u.test(source.sha256) ||
        !Number.isSafeInteger(source.byte_length) || Number(source.byte_length) < 1 || !Array.isArray(source.passages) || source.passages.length > 256) return false;
    for (const passage of source.passages) {
      if (!isRecord(passage) || !sameKeys(passage, ["assertion_id", "assertion_version", "span_id", "quote", "predicate", "value"]) ||
          !validToken(passage.assertion_id) || !Number.isSafeInteger(passage.assertion_version) || Number(passage.assertion_version) < 1 ||
          !validToken(passage.span_id) || !validText(passage.quote, 4096) || passage.quote.length === 0 ||
          !validText(passage.predicate, 256) || !validText(passage.value, 2048)) return false;
    }
  }
  return true;
}

export async function readProtectedAcceptedPlanSourceOptions(fetcher: typeof fetch = fetch): Promise<AcceptedPlanSourceOptions> {
  const response = await fetcher("/api/v1/accepted-plan/source-options", {
    method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
  });
  if (!response.ok) throw await apiFailure(response);
  let value: unknown;
  try { value = await response.json(); } catch { throw new AcceptedPlanApiError("malformed", "BHG returned unreadable synthetic source options."); }
  if (!isAcceptedPlanSourceOptions(value)) throw new AcceptedPlanApiError("malformed", "BHG returned incomplete or unqualified synthetic source options.");
  return value;
}

export async function writeProtectedAcceptedPlan(plan: AcceptedPlanPayload, expected: AcceptedPlanSnapshot, fetcher: typeof fetch = fetch): Promise<AcceptedPlanWriteResult> {
  const response = await fetcher("/api/v1/accepted-plan", {
    method: "PUT", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" }, cache: "no-store",
    body: JSON.stringify({ expected_store_id: expected.store_id, expected_store_revision: expected.store_revision, expected_plan_revision: expected.plan_revision, plan }),
  });
  if (!response.ok) throw await apiFailure(response);
  let value: unknown;
  try { value = await response.json(); } catch { throw new AcceptedPlanApiError("malformed", "BHG saved the plan but returned no readable readback receipt."); }
  if (!isAcceptedPlanWriteResult(value, plan, expected)) throw new AcceptedPlanApiError("malformed", "BHG did not return a matching accepted-plan readback receipt.");
  return value;
}

export function isAcceptedPlanProposalWriteResult(value: unknown, requested: AcceptedPlanProposalPayload, expected: AcceptedPlanSnapshot): value is AcceptedPlanProposalWriteResult {
  if (!isRecord(value) || !isAcceptedPlanSnapshot(value.snapshot) || !isRecord(value.receipt)) return false;
  const snapshot = value.snapshot;
  const revision = snapshot.proposal;
  const receipt = value.receipt;
  return revision !== undefined && snapshot.owner_binding === expected.owner_binding && snapshot.store_id === expected.store_id &&
    snapshot.store_revision >= expected.store_revision + 1 && snapshot.plan_revision === expected.plan_revision &&
    revision.proposal_revision === Number(expected.proposal?.proposal_revision ?? 0) + 1 &&
    revision.store_revision === expected.store_revision + 1 && revision.base_plan_revision === requested.base_plan_revision &&
    JSON.stringify(revision.proposal) === JSON.stringify(requested) &&
    receipt.owner_binding === snapshot.owner_binding && receipt.store_id === snapshot.store_id && receipt.plan_id === requested.plan_id &&
    receipt.committed_store_revision === revision.store_revision && receipt.plan_revision === snapshot.plan_revision &&
    receipt.proposal_revision === revision.proposal_revision && receipt.base_plan_revision === revision.base_plan_revision &&
    receipt.digest === revision.digest && receipt.recorded_at === revision.recorded_at;
}

export async function writeProtectedAcceptedPlanProposal(proposal: AcceptedPlanProposalPayload, expected: AcceptedPlanSnapshot, fetcher: typeof fetch = fetch): Promise<AcceptedPlanProposalWriteResult> {
  const response = await fetcher("/api/v1/accepted-plan/proposal", {
    method: "PUT", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" }, cache: "no-store",
    body: JSON.stringify({
      expected_store_id: expected.store_id,
      expected_store_revision: expected.store_revision,
      expected_plan_revision: expected.plan_revision,
      expected_proposal_revision: expected.proposal?.proposal_revision ?? 0,
      proposal,
    }),
  });
  if (!response.ok) throw await apiFailure(response);
  let value: unknown;
  try { value = await response.json(); } catch { throw new AcceptedPlanApiError("malformed", "BHG saved the proposal but returned no readable readback receipt."); }
  if (!isAcceptedPlanProposalWriteResult(value, proposal, expected)) throw new AcceptedPlanApiError("malformed", "BHG did not return a matching proposal readback receipt.");
  return value;
}

export async function forgetProtectedAcceptedPlan(expected: AcceptedPlanSnapshot, fetcher: typeof fetch = fetch): Promise<AcceptedPlanForgetResult> {
  const planID = expected.current?.plan_id ?? expected.proposal?.proposal.plan_id;
  if (!planID) throw new AcceptedPlanApiError("invalid", "There is no protected plan or draft to remove.");
  const response = await fetcher("/api/v1/accepted-plan/forget", {
    method: "POST", credentials: "same-origin", headers: { Accept: "application/json", "Content-Type": "application/json" }, cache: "no-store",
    body: JSON.stringify({ plan_id: planID, expected_store_id: expected.store_id, expected_store_revision: expected.store_revision, expected_plan_revision: expected.plan_revision }),
  });
  if (!response.ok) throw await apiFailure(response);
  const value = await response.json().catch(() => null) as unknown;
  if (!isRecord(value) || value.owner_binding !== expected.owner_binding || value.store_id !== expected.store_id || value.plan_id !== planID ||
      !Number.isSafeInteger(value.store_revision) || !Number.isSafeInteger(value.removed_revisions) || Number(value.removed_revisions) < 0 ||
      typeof value.removed_proposal !== "boolean" || Number(value.removed_revisions) === 0 && value.removed_proposal !== true ||
      value.removed_from_current_store !== true || value.backups_inspected !== false || value.complete !== false) {
    throw new AcceptedPlanApiError("malformed", "BHG could not verify the active-store removal scope.");
  }
  return value as AcceptedPlanForgetResult;
}

export function isVerifiedAcceptedPlanOwnerSession(value: unknown, now = Date.now()): boolean {
  if (!isRecord(value) || value.verified !== true) return false;
  if (value.expires_at === undefined) return true;
  if (typeof value.expires_at !== "string") return false;
  const expiresAt = Date.parse(value.expires_at);
  return Number.isFinite(expiresAt) && expiresAt > now;
}

export async function verifyProtectedOwnerSession(fetcher: typeof fetch = fetch): Promise<boolean> {
  const response = await fetcher("/api/v1/owner-session/status", {
    method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
  });
  if (!response.ok) return false;
  try {
    return isVerifiedAcceptedPlanOwnerSession(await response.json());
  } catch {
    return false;
  }
}

export function acceptedPlanFromPayload(base: TodayPlan, payload: AcceptedPlanPayload): TodayPlan {
  return {
    ...base,
    origin: payload.origin,
    workDate: payload.work_date,
    goal: {
      name: payload.goal.name,
      targetCents: payload.goal.target_cents,
      savedCents: payload.goal.saved_cents,
      dueDate: payload.goal.due_date,
      cadenceDays: payload.goal.cadence_days,
      payPeriods: payload.goal.pay_periods.map((period) => ({
        id: period.id, date: period.date, netPayCents: period.net_pay_cents,
        protectedBillsCents: period.protected_bills_cents, protectedEssentialsCents: period.protected_essentials_cents, cushionCents: period.cushion_cents,
      })),
      selectedSchedule: payload.goal.selected_schedule || "earlier",
    },
    trips: payload.trips.map((trip) => ({
      id: trip.id, mode: trip.mode, title: trip.title, origin: trip.origin, originTimeZone: trip.origin_time_zone,
      originTimeZoneConfirmed: trip.origin_time_zone_confirmed, destination: trip.destination, destinationTimeZone: trip.destination_time_zone,
      destinationTimeZoneConfirmed: trip.destination_time_zone_confirmed,
      flight: {
        reservationStatus: trip.flight.reservation_status,
        bookedDepartureDate: trip.flight.booked_departure_date,
        bookedDepartureTime: trip.flight.booked_departure_time,
        plannedDepartureDate: trip.flight.planned_departure_date,
        plannedDepartureTime: trip.flight.planned_departure_time,
        durationMinutes: trip.flight.duration_minutes,
      },
      hotel: {
        reservationStatus: trip.hotel.reservation_status, name: trip.hotel.name,
        scheduledCheckInDate: trip.hotel.scheduled_check_in_date, scheduledCheckInTime: trip.hotel.scheduled_check_in_time,
        proposedCheckInDate: trip.hotel.proposed_check_in_date, proposedCheckInTime: trip.hotel.proposed_check_in_time,
      },
      meeting: {
        status: trip.meeting.status, title: trip.meeting.title, scheduledDate: trip.meeting.scheduled_date, scheduledTime: trip.meeting.scheduled_time,
        proposedDate: trip.meeting.proposed_date, proposedTime: trip.meeting.proposed_time, durationMinutes: trip.meeting.duration_minutes,
        scheduledFormat: trip.meeting.scheduled_format, proposedFormat: trip.meeting.proposed_format,
      },
      funding: {
        fareCents: trip.funding.fare_cents, hotelCents: trip.funding.hotel_cents, groundCents: trip.funding.ground_cents,
        savedCents: trip.funding.saved_cents, dueDate: trip.funding.due_date,
      },
    followUp: { taskAdded: trip.follow_up.task_added, taskTitle: trip.follow_up.task_title },
    })),
    longTermGoals: payload.long_term_goals.map((goal) => ({
      id: goal.id, kind: goal.kind, title: goal.title, targetDate: goal.target_date, sourceNote: goal.source_note,
      milestones: goal.milestones.map((milestone) => ({ id: milestone.id, title: milestone.title, date: milestone.date, prerequisiteId: milestone.prerequisite_id, done: milestone.done })),
    })),
    sourceRefs: payload.source_refs.map((reference): TodayPlanSourceReference => ({
      sourceID: reference.source_id,
      version: reference.version,
      sha256: reference.sha256,
      ...(reference.span_id ? { spanID: reference.span_id } : {}),
      ...(reference.assertion_id ? { assertionID: reference.assertion_id } : {}),
      ...(reference.assertion_version ? { assertionVersion: reference.assertion_version } : {}),
    })),
  };
}

export function mergeAcceptedPlanSnapshot(state: TodayPlanningState, snapshot: AcceptedPlanSnapshot): TodayPlanningState | null {
  if (!snapshot.current) return null;
  const base = state.accepted ?? state.draft;
  const current = acceptedPlanFromPayload(base, snapshot.current);
  const previousAccepted = snapshot.history.slice(1).reverse().map((revision) => acceptedPlanFromPayload(base, revision.plan)).slice(-10);
  const decisions = snapshot.current.decisions.map((decision) => ({ ...decision }));
  const lastPause = [...decisions].reverse().find((decision) => decision.action === "paused" || decision.action === "resumed");
  return {
    ...state,
    accepted: current,
    draft: current,
    proposalReason: "",
    previousAccepted,
    progressEvents: snapshot.current.progress_events.map((event) => ({ eventID: event.event_id, amountCents: event.amount_cents, date: event.date, source: event.source })),
    decisions,
    paused: lastPause?.action === "paused",
  };
}

export function mergeAcceptedPlanProposalSnapshot(state: TodayPlanningState, snapshot: AcceptedPlanSnapshot): TodayPlanningState | null {
  const savedProposal = snapshot.proposal;
  if (!savedProposal) return null;
  const payload = savedProposal.proposal.plan;
  const draft = acceptedPlanFromPayload(state.draft, payload);
  return {
    ...state,
    draft,
    proposalReason: savedProposal.proposal.reason,
    progressEvents: payload.progress_events.map((event) => ({ eventID: event.event_id, amountCents: event.amount_cents, date: event.date, source: event.source })),
    decisions: payload.decisions.map((decision) => ({ ...decision })),
    paused: state.paused,
  };
}

function emptyAcceptedPlanSlice(plan: TodayPlan): AcceptedPlanSlice {
  return {
    goal: { name: "My savings goal", targetCents: 0, savedCents: 0, dueDate: plan.workDate, cadenceDays: 14, payPeriods: [], selectedSchedule: "earlier" },
    trips: [],
    longTermGoals: [],
    sourceRefs: [],
  };
}

function withAcceptedPlanSlice(plan: TodayPlan, slice: AcceptedPlanSlice): TodayPlan {
  return { ...plan, goal: { ...slice.goal, payPeriods: slice.goal.payPeriods.map((period) => ({ ...period })) }, trips: slice.trips.map((trip) => JSON.parse(JSON.stringify(trip))), longTermGoals: slice.longTermGoals.map((goal) => JSON.parse(JSON.stringify(goal))), sourceRefs: (slice.sourceRefs ?? []).map((reference) => ({ ...reference })) };
}

export function captureAcceptedPlanSessionBaseline(_state: TodayPlanningState): AcceptedPlanSessionBaseline {
  return {
    draft: emptyAcceptedPlanSlice(_state.draft),
    accepted: _state.accepted ? emptyAcceptedPlanSlice(_state.accepted) : null,
    previousAccepted: _state.previousAccepted.map(emptyAcceptedPlanSlice),
  };
}

export function clearProtectedAcceptedPlanFromPlanningState(state: TodayPlanningState, baseline: AcceptedPlanSessionBaseline): TodayPlanningState {
  const fallback = baseline.accepted ?? baseline.draft;
  return {
    ...state,
    draft: withAcceptedPlanSlice(state.draft, baseline.draft),
    accepted: state.accepted ? withAcceptedPlanSlice(state.accepted, fallback) : null,
    previousAccepted: state.previousAccepted.map((plan, index) => withAcceptedPlanSlice(plan, baseline.previousAccepted[index] ?? fallback)),
    proposalReason: "",
    progressEvents: [],
    decisions: state.decisions.map((decision) => ({ at: decision.at, action: decision.action, note: genericDecisionNote })).slice(-50),
  };
}

async function apiFailure(response: Response): Promise<AcceptedPlanApiError> {
  let providerMessage = "";
  try {
    const body = await response.clone().json() as { error?: unknown };
    if (typeof body.error === "string") providerMessage = body.error;
  } catch {
    // Status-based errors remain authoritative without a JSON message.
  }
  if (response.status === 401 || response.status === 403) return new AcceptedPlanApiError("owner-session", "A current packaged BHG owner session is required for protected plan storage.");
  if (response.status === 409) return new AcceptedPlanApiError("conflict", providerMessage || "The protected plan changed. Read it again before saving.");
  if (response.status === 400) return new AcceptedPlanApiError("invalid", "BHG rejected the accepted plan because its fields were incomplete or invalid.");
  if (response.status === 503) return new AcceptedPlanApiError("unavailable", "Protected accepted-plan storage is not qualified or configured in this BHG runtime.");
  return new AcceptedPlanApiError("request", `Protected accepted-plan storage returned status ${response.status}.`);
}
