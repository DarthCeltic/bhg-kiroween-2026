import assert from "node:assert/strict";
import test from "node:test";
import { captureHouseholdPlanSessionBaseline, clearProtectedHouseholdFromPlanningState, mergeHouseholdPlan, toHouseholdPlanPayload } from "../../../shared/household-plan-persistence.ts";
import {
  DEFAULT_TODAY_PLAN,
  EARLIER_TODAY_PLAN_STORAGE_KEY,
  LEGACY_TODAY_PLAN_STORAGE_KEY,
  LOCAL_CALENDAR_SESSION_KEY,
  PREVIOUS_TODAY_PLAN_STORAGE_KEY,
  TODAY_PLAN_CHANGE_EVENT,
  TODAY_PLAN_STORAGE_KEY,
  acceptPlan,
  acceptScopedPlanChoice,
  assessCalendarAttendanceWindow,
  assessCalendarSchedule,
  calculateSavingsOptions,
  clone,
  createTrip,
  createLongTermGoal,
  departureTime,
  dismissPlanExample,
  forecastPeriodCoversAppointment,
  isValidIanaTimeZone,
  initialTodayPlanningState,
  isCurrentWeeklyHandoffAlternative,
  makePlanProposal,
  nextGoalAction,
  ownerPlanHasMeaningfulEntry,
  paydayPlanImpact,
  proposeCalendarEventSchedule,
  planningAgendaForHorizon,
  planningHorizonRange,
  readTodayPlanningState,
  recordManualProgress,
  recordScopedPlanRejection,
  rejectPlan,
  setPlanPaused,
  sourceIsFresh,
  startOwnPlan,
  startOwnPlanFromSyntheticExample,
  tripArrival,
  tripFundingSummary,
  tripReviewFlags,
  undoAcceptedPlan,
  outfitAdvice,
  windChillF,
  weeklyHandoffAssessment,
  withoutGoogleCalendarPlanItems,
  withHouseholdTasks,
  writeTodayPlanningState,
  writeLocalCalendarSessionSnapshot,
} from "../../../shared/today-planning-partner.ts";

test("the Chicago flight preserves local times and flags only the moved itinerary conflicts", () => {
  const original = clone(DEFAULT_TODAY_PLAN.trips[0]);
  original.originTimeZoneConfirmed = true;
  original.destinationTimeZoneConfirmed = true;
  const originalArrival = tripArrival(original);
  assert.equal(originalArrival?.date, "2027-04-15");
  assert.equal(originalArrival?.time, "21:10");
  assert.deepEqual(tripReviewFlags(original), []);

  const moved = { ...original, flight: { ...original.flight, plannedDepartureDate: "2027-04-16" } };
  const movedArrival = tripArrival(moved);
  assert.equal(movedArrival?.date, "2027-04-16");
  assert.equal(movedArrival?.time, "21:10");
  assert.deepEqual(tripReviewFlags(moved).map((flag) => flag.id), ["meeting", "hotel"]);
  assert.equal(moved.flight.bookedDepartureDate, "2027-04-15");
  assert.equal(moved.hotel.scheduledCheckInDate, "2027-04-15");
  assert.equal(moved.meeting.scheduledDate, "2027-04-16");

  const remoteBeforeFlight = { ...moved, meeting: { ...moved.meeting, scheduledFormat: "remote" } };
  assert.equal(tripReviewFlags(remoteBeforeFlight).some((flag) => flag.id === "meeting"), false);
  const remoteDuringFlight = { ...remoteBeforeFlight, meeting: { ...remoteBeforeFlight.meeting, scheduledTime: "19:00" } };
  assert.equal(tripReviewFlags(remoteDuringFlight).some((flag) => flag.id === "meeting"), true);
});

test("calendar attendance uses the actual source end and only the remaining interval for conflicts", () => {
  const source = {
    startDate: DEFAULT_TODAY_PLAN.workDate,
    startTime: "15:50",
    timeZone: "America/New_York",
    startsAt: `${DEFAULT_TODAY_PLAN.workDate} 15:50 America/New_York`,
    endsAt: `${DEFAULT_TODAY_PLAN.workDate} 16:20 America/New_York`,
    durationMinutes: 30,
  };
  const full = assessCalendarAttendanceWindow(source, source.startDate, "15:45");
  assert.equal(full.status, "full");
  assert.equal(full.remainingMinutes, 30);
  const partial = assessCalendarAttendanceWindow(source, source.startDate, "16:15");
  assert.equal(partial.status, "partial");
  assert.equal(partial.sourceDurationMinutes, 30);
  assert.equal(partial.remainingMinutes, 5);
  assert.match(partial.sourceStart.label, /3:50 PM/u);
  assert.match(partial.sourceEnd.label, /4:20 PM/u);
  assert.equal(assessCalendarAttendanceWindow(source, source.startDate, "16:20").status, "at-end");
  assert.equal(assessCalendarAttendanceWindow(source, source.startDate, "16:25").status, "ended");

  const initial = clone(DEFAULT_TODAY_PLAN);
  const conflictsAtSourceTime = assessCalendarSchedule(initial, source.startDate, source.startTime, 30, source);
  assert.match(conflictsAtSourceTime.affectedCommitments.join(" "), /Afternoon shift/u);
  assert.match(conflictsAtSourceTime.affectedCommitments.join(" "), /School pickup/u);
  assert.equal(conflictsAtSourceTime.alternativeTime, "16:15", "the closest alternative remains inside the source interval");

  const shiftBeginsAfterSourceEnd = {
    ...initial,
    weeklyShift: { ...initial.weeklyShift, startTime: "16:25", endTime: "17:00", endNextDay: false },
  };
  const clampedPartial = assessCalendarSchedule(shiftBeginsAfterSourceEnd, source.startDate, "16:15", partial.remainingMinutes, source);
  assert.deepEqual(clampedPartial.affectedCommitments, [], "a five-minute arrival ending at 16:20 does not overlap a 16:25 shift");

  const longShift = { ...initial, weeklyShift: { ...initial.weeklyShift, startTime: "15:00", endTime: "18:00", endNextDay: false } };
  assert.equal(assessCalendarSchedule(longShift, source.startDate, source.startTime, 30, source).alternativeTime, null,
    "an alternative after the source event ends is not offered as attendance");
});

test("writing the current session plan broadcasts a same-tab change", () => {
  const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
  const values = new Map();
  const storage = {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => values.set(key, value),
  };
  const fakeWindow = new EventTarget();
  Object.defineProperty(fakeWindow, "sessionStorage", { value: storage });
  Object.defineProperty(globalThis, "window", { value: fakeWindow, configurable: true, writable: true });
  let changes = 0;
  let sourceID = "";
  fakeWindow.addEventListener(TODAY_PLAN_CHANGE_EVENT, (event) => { changes += 1; sourceID = event.detail?.sourceId ?? ""; });

  try {
    const state = initialTodayPlanningState();
    assert.equal(writeTodayPlanningState(state, storage, "plans-panel"), true);
    assert.equal(changes, 1);
    assert.equal(sourceID, "plans-panel", "a writer can ignore its own event while other panels synchronize");
    assert.deepEqual(readTodayPlanningState(storage).state, state);
  } finally {
    if (originalWindow) Object.defineProperty(globalThis, "window", originalWindow);
    else delete globalThis.window;
  }
});

test("browser-session writes omit Google Calendar details while retaining local calendar projections", () => {
  const providerSource = {
    id: "synthetic-provider-row-secret-id",
    uidFingerprint: "c".repeat(64),
    sourceDigest: "d".repeat(64),
    sequence: 2,
    status: "confirmed",
    recurring: false,
    transparent: false,
    startDate: "2026-11-26",
    startTime: "09:00",
    timeZone: "America/New_York",
    title: "SYNTHETIC ACCOUNT EVENT TITLE 7F19",
    location: "SYNTHETIC ACCOUNT LOCATION 52XZ",
    durationMinutes: 30,
    sourceProvider: "google_calendar",
    eligibleForPlan: true,
    planEligibilityReason: "",
  };
  const proposed = proposeCalendarEventSchedule(initialTodayPlanningState(), providerSource, "2026-11-26", "09:00");
  const accepted = acceptScopedPlanChoice(proposed, { calendarItems: proposed.draft.calendarItems }, "Google Calendar source decision: accepted in page memory.");
  const values = new Map();
  const storage = { getItem: (key) => values.get(key) ?? null, setItem: (key, value) => values.set(key, value) };

  assert.equal(writeTodayPlanningState(accepted, storage), true);
  assert.equal(writeLocalCalendarSessionSnapshot({
    version: 1,
    sources: [providerSource],
    draftItems: accepted.draft.calendarItems,
    acceptedItems: accepted.accepted.calendarItems,
  }, storage), true);
  const providerPayload = [values.get(TODAY_PLAN_STORAGE_KEY), values.get(LOCAL_CALENDAR_SESSION_KEY)].join("\n");
  assert.doesNotMatch(providerPayload, /SYNTHETIC ACCOUNT EVENT TITLE 7F19|SYNTHETIC ACCOUNT LOCATION 52XZ|synthetic-provider-row-secret-id|c{64}|d{64}|Google Calendar source decision/u);

  const localSource = { ...providerSource, id: "local-ics-row-id", sourceProvider: undefined, title: "Synthetic local .ics event", location: "Synthetic local entrance" };
  delete localSource.sourceProvider;
  assert.equal(writeLocalCalendarSessionSnapshot({ version: 1, sources: [localSource], draftItems: [], acceptedItems: [] }, storage), true);
  assert.match(values.get(LOCAL_CALENDAR_SESSION_KEY), /Synthetic local \.ics event|Synthetic local entrance/u, "owner-selected local files retain their existing session behavior");
});

test("a generic follow-up reminder cannot retain Google Calendar sentinels through save or disconnect", () => {
  const providerSource = {
    id: "SYNTHETIC-GOOGLE-ROW-SENTINEL-71A9",
    uidFingerprint: "e".repeat(64),
    sourceDigest: "f".repeat(64),
    sequence: 4,
    status: "confirmed",
    recurring: false,
    transparent: false,
    startDate: DEFAULT_TODAY_PLAN.workDate,
    startTime: "15:50",
    timeZone: "America/New_York",
    title: "SYNTHETIC GOOGLE SENTINEL EVENT TITLE 71A9",
    location: "SYNTHETIC GOOGLE SENTINEL LOCATION 52XZ",
    durationMinutes: 30,
    sourceStartsAt: `${DEFAULT_TODAY_PLAN.workDate} 15:50 America/New_York`,
    sourceEndsAt: `${DEFAULT_TODAY_PLAN.workDate} 16:20 America/New_York`,
    sourceProvider: "google_calendar",
    eligibleForPlan: true,
    planEligibilityReason: "",
  };
  const proposed = proposeCalendarEventSchedule(initialTodayPlanningState(), providerSource, providerSource.startDate, "16:25");
  const accepted = acceptScopedPlanChoice(proposed, { calendarItems: proposed.draft.calendarItems }, "Google Calendar source decision: accepted in page memory.");
  const genericReminder = { id: "generic-follow-up-01", title: "Follow-up reminder", date: providerSource.startDate, done: false };
  const state = {
    ...accepted,
    draft: withHouseholdTasks({ ...accepted.draft, calendarItems: [] }, [genericReminder]),
    accepted: withHouseholdTasks(accepted.accepted, [genericReminder]),
    previousAccepted: [withHouseholdTasks(accepted.accepted, [genericReminder])],
  };
  const disconnected = withoutGoogleCalendarPlanItems(state);
  assert.deepEqual(disconnected.draft.householdTasks, [genericReminder]);
  assert.deepEqual(disconnected.accepted.householdTasks, [genericReminder]);
  assert.equal(disconnected.accepted.calendarItems.length, 0);
  assert.equal(disconnected.previousAccepted[0].calendarItems.length, 0);

  const values = new Map();
  const storage = { getItem: (key) => values.get(key) ?? null, setItem: (key, value) => values.set(key, value) };
  assert.equal(writeTodayPlanningState(state, storage), true);
  assert.equal(writeLocalCalendarSessionSnapshot({ version: 1, sources: [providerSource], draftItems: [], acceptedItems: [] }, storage), true);
  const persisted = [...values.values()].join("\n");
  assert.match(persisted, /Follow-up reminder/u, "the independent owner-entered reminder remains in the plan");
  assert.doesNotMatch(persisted, /SYNTHETIC-GOOGLE-ROW-SENTINEL-71A9|SYNTHETIC GOOGLE SENTINEL|e{64}|f{64}|google_calendar|sourceEndsAt/u);
});

test("disconnect/forget removes Google Calendar rows and citations from every snapshot while retaining ambiguous household tasks", () => {
  const providerSource = {
    id: "synthetic-google-source-row-8D31",
    uidFingerprint: "a".repeat(64),
    sourceDigest: "b".repeat(64),
    sequence: 3,
    status: "confirmed",
    recurring: false,
    transparent: false,
    startDate: DEFAULT_TODAY_PLAN.workDate,
    startTime: "10:00",
    timeZone: "America/New_York",
    title: "SYNTHETIC LEGACY EVENT TITLE 8D31",
    location: "SYNTHETIC LEGACY EVENT LOCATION 5B72",
    durationMinutes: 30,
    sourceProvider: "google_calendar",
    eligibleForPlan: true,
    planEligibilityReason: "",
  };
  const proposal = proposeCalendarEventSchedule(initialTodayPlanningState(), providerSource, providerSource.startDate, "10:00");
  const calendarItem = proposal.draft.calendarItems[0];
  const accepted = acceptScopedPlanChoice(proposal, { calendarItems: proposal.draft.calendarItems }, "Google Calendar source decision: accepted in page memory.");

  // An independently authored task that coincidentally shares the event's exact
  // display title, plus one whose title matches the event location. A title or
  // location match alone is not provenance, so both must survive disconnect.
  const sameTitleTask = { id: "independent-same-title-task", title: calendarItem.title, date: providerSource.startDate, done: false };
  const sameLocationTask = { id: "independent-same-location-task", title: calendarItem.location, date: providerSource.startDate, done: false };
  // The owner-confirmed generic follow-up reminder is independent; it carries no
  // calendar provenance marker and is not a calendar attendance row.
  const genericReminder = { id: "generic-reminder-after-event", title: "Follow-up reminder", date: providerSource.startDate, done: false };
  const unrelatedTask = { id: "independent-household-task", title: "Put bins out", date: providerSource.startDate, done: false };
  // A legacy task with no provenance marker that cannot be attributed to any
  // source. Disconnect does not guess; it is retained as ambiguous.
  const legacyUnattributableTask = { id: "legacy-unattributable-task", title: "Old plan task", date: providerSource.startDate, done: true };
  const retainedTasks = [sameTitleTask, sameLocationTask, genericReminder, unrelatedTask, legacyUnattributableTask];

  const makePlan = (base) => withHouseholdTasks({ ...clone(base), calendarItems: [calendarItem] }, retainedTasks);
  const rawState = {
    ...accepted,
    draft: makePlan(accepted.draft),
    accepted: makePlan(accepted.accepted),
    previousAccepted: [makePlan(accepted.accepted)],
  };
  const saved = JSON.stringify(rawState);
  const records = new Map([[TODAY_PLAN_STORAGE_KEY, saved]]);
  const storage = { getItem: (key) => records.get(key) ?? null, setItem: (key, value) => records.set(key, value) };

  const loaded = readTodayPlanningState(storage);
  assert.ok(loaded.state);
  assert.notEqual(records.get(TODAY_PLAN_STORAGE_KEY), saved, "the legacy browser record is rewritten once the calendar rows are removed");
  const persisted = JSON.parse(records.get(TODAY_PLAN_STORAGE_KEY));

  for (const state of [loaded.state, persisted]) {
    assert.equal(state.decisions.some((decision) => decision.note.startsWith("Google Calendar source decision:")), false,
      "the explicitly prefixed Google Calendar citation is removed from decision history");
    for (const plan of [state.draft, state.accepted, ...state.previousAccepted]) {
      assert.deepEqual(plan.calendarItems, [], "the account-backed calendar row is absent from every saved plan snapshot");
      assert.deepEqual(plan.householdTasks, retainedTasks, "every household task is retained; no task is deleted by a title or location heuristic");
      assert.deepEqual(plan.householdTask, { title: retainedTasks[0].title, date: retainedTasks[0].date, done: retainedTasks[0].done },
        "the legacy single-task projection follows the retained task list");
    }
    const serialized = JSON.stringify(state);
    assert.equal(serialized.includes("google_calendar"), false, "the provider calendar row is not persisted");
    assert.match(serialized, /SYNTHETIC LEGACY EVENT TITLE 8D31/u, "the same-title independent task survives");
    assert.match(serialized, /SYNTHETIC LEGACY EVENT LOCATION 5B72/u, "the same-location independent task survives");
    assert.match(serialized, /Follow-up reminder/u, "the generic owner-confirmed reminder survives");
    assert.match(serialized, /Put bins out/u, "the unrelated household task survives");
    assert.match(serialized, /Old plan task/u, "the legacy unattributable task survives as ambiguous, not claimed purged");
  }
});

test("a failed session write keeps mounted views synchronized in memory and warns consumers", () => {
  const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
  const fakeWindow = new EventTarget();
  let writes = 0;
  const blockedStorage = {
    getItem: () => null,
    setItem() { writes += 1; throw new Error("synthetic quota full"); },
  };
  Object.defineProperty(fakeWindow, "sessionStorage", { value: blockedStorage, configurable: true });
  Object.defineProperty(globalThis, "window", { value: fakeWindow, configurable: true, writable: true });
  let changes = 0;
  fakeWindow.addEventListener(TODAY_PLAN_CHANGE_EVENT, () => { changes += 1; });

  try {
    const state = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
    assert.equal(writeTodayPlanningState(state, undefined, "today-panel"), false, "persistence reports the blocked write");
    assert.equal(writes, 1);
    assert.equal(changes, 1, "other mounted views are notified even when persistence fails");
    assert.deepEqual(readTodayPlanningState().state, state, "a newly opened Plans view can still read the current in-memory session state");
  } finally {
    Object.defineProperty(fakeWindow, "sessionStorage", { value: { getItem: () => null, setItem: () => undefined }, configurable: true });
    writeTodayPlanningState(initialTodayPlanningState());
    if (originalWindow) Object.defineProperty(globalThis, "window", originalWindow);
    else delete globalThis.window;
  }
});

test("ending a protected household overlay redacts schedule values from memory and session history", () => {
  const blankOwner = startOwnPlan(initialTodayPlanningState(), "2026-11-16");
  const baseline = captureHouseholdPlanSessionBaseline(blankOwner);
  const protectedPlan = clone(DEFAULT_TODAY_PLAN);
  protectedPlan.origin = "owner-entered";
  protectedPlan.householdTask = { title: "Synthetic household task", date: "2026-11-16", done: false };
  protectedPlan.weeklyShift = { title: "Synthetic afternoon shift", startTime: "13:00", endTime: "14:17", endNextDay: false, source: "owner-entered" };
  protectedPlan.householdHandoff = { ...protectedPlan.householdHandoff, title: "Synthetic school pickup", time: "14:17", place: "Main school entrance", source: "owner-entered" };
  const payload = toHouseholdPlanPayload(protectedPlan);
  assert.ok(payload);
  const reopenedDraft = mergeHouseholdPlan(blankOwner.draft, payload);
  const reopened = makePlanProposal({
    ...blankOwner,
    decisions: [{ at: "2026-11-15T12:00:00.000Z", action: "accepted", note: "Updated the synthetic trip fare." }],
  }, reopenedDraft, "Reopened the dated household fields from BHG protected storage.");
  const rejected = recordScopedPlanRejection(reopened, "Owner kept pickup at 14:17 at Main school entrance.", "2026-11-15T12:05:00.000Z");

  const safe = clearProtectedHouseholdFromPlanningState(rejected, baseline);
  const storage = new Map();
  assert.equal(writeTodayPlanningState(safe, { setItem: (key, value) => storage.set(key, value) }), true);
  const serialized = storage.get(TODAY_PLAN_STORAGE_KEY);
  assert.doesNotMatch(serialized, /14:17|Main school entrance|Synthetic school pickup|Synthetic household task|Synthetic afternoon shift/u);
  assert.match(serialized, /Protected household details were removed/u);
  assert.match(serialized, /Updated the synthetic trip fare/u, "unrelated decision history remains available");
});

test("trip arrival requires explicitly confirmed IANA zones and handles Pacific to Eastern crossing", () => {
  const example = clone(DEFAULT_TODAY_PLAN.trips[0]);
  assert.equal(isValidIanaTimeZone("America/Chicago"), true);
  assert.equal(isValidIanaTimeZone("not/a-zone"), false);
  assert.equal(example.originTimeZoneConfirmed, false);
  assert.equal(example.destinationTimeZoneConfirmed, false);
  assert.equal(tripArrival(example), null);
  assert.deepEqual(tripReviewFlags(example).map((flag) => flag.id), ["time-zone"]);

  const newTrip = createTrip("personal", "blank-zone-trip");
  assert.equal(newTrip.originTimeZone, "");
  assert.equal(newTrip.destinationTimeZone, "");
  assert.equal(tripArrival(newTrip), null);

  const pacificToEastern = {
    ...example,
    origin: "Los Angeles",
    originTimeZone: "America/Los_Angeles",
    originTimeZoneConfirmed: true,
    destination: "New York",
    destinationTimeZone: "America/New_York",
    destinationTimeZoneConfirmed: true,
    flight: { ...example.flight, plannedDepartureDate: "2027-01-15", plannedDepartureTime: "18:00", durationMinutes: 300 },
  };
  assert.equal(tripArrival(pacificToEastern)?.date, "2027-01-16");
  assert.equal(tripArrival(pacificToEastern)?.time, "02:00");
});

test("older v2 trips load unchanged while their saved zones remain unconfirmed", () => {
  const chosen = initialTodayPlanningState();
  delete chosen.draft.trips[0].originTimeZoneConfirmed;
  delete chosen.draft.trips[0].destinationTimeZoneConfirmed;
  const legacyV2 = clone(chosen);
  for (const plan of [legacyV2.draft, legacyV2.accepted, ...legacyV2.previousAccepted].filter(Boolean)) {
    delete plan.sourceRefs;
    delete plan.calendarItems;
    delete plan.householdTasks;
    delete plan.origin;
    delete plan.weeklyShift;
    delete plan.householdHandoff;
  }
  const v2Text = JSON.stringify(legacyV2);
  const memory = new Map([[EARLIER_TODAY_PLAN_STORAGE_KEY, v2Text]]);
  const loaded = readTodayPlanningState({ getItem: (key) => memory.get(key) ?? null });

  assert.deepEqual(loaded.state.draft.trips[0], chosen.draft.trips[0]);
  assert.equal(loaded.state.draft.origin, "legacy-unknown");
  assert.equal(loaded.state.draft.householdHandoff.source, "not-set");
  assert.equal(tripArrival(loaded.state.draft.trips[0]), null);
  assert.deepEqual(tripReviewFlags(loaded.state.draft.trips[0]).map((flag) => flag.id), ["time-zone"]);
  assert.equal(memory.get(EARLIER_TODAY_PLAN_STORAGE_KEY), v2Text);
});

test("v3 owner plans migrate with or without agreement dates, ahead of a fresh v4 sample", () => {
  const makePriorV3 = (withAgreementDate) => {
    const priorV3 = initialTodayPlanningState();
    for (const prior of [priorV3.draft, priorV3.accepted, ...priorV3.previousAccepted].filter(Boolean)) {
      delete prior.sourceRefs;
      delete prior.calendarItems;
      delete prior.householdTasks;
    }
    priorV3.draft.origin = "owner-entered";
    priorV3.draft.goal.name = "Keep the saved owner goal";
    priorV3.draft.householdHandoff = {
      ...priorV3.draft.householdHandoff,
      responsibility: "other-adult-confirmed",
      confirmedForDate: withAgreementDate ? "2026-11-16" : null,
      lastDecision: "Owner recorded an agreement in the prior version",
      lastDecisionAt: "2026-11-15T12:00:00.000Z",
    };
    priorV3.proposalReason = "Owner edited the saved plan.";
    if (!withAgreementDate) delete priorV3.draft.householdHandoff.confirmedForDate;
    return priorV3;
  };

  const scopedV3 = makePriorV3(true);
  const scopedV3Text = JSON.stringify(scopedV3);
  const scopedStorage = new Map([[PREVIOUS_TODAY_PLAN_STORAGE_KEY, scopedV3Text]]);
  const scopedLoad = readTodayPlanningState({ getItem: (key) => scopedStorage.get(key) ?? null });
  assert.equal(scopedLoad.state.draft.householdHandoff.confirmedForDate, "2026-11-16", "a previously scoped agreement remains scoped to its exact date");
  assert.equal(scopedLoad.state.draft.goal.name, "Keep the saved owner goal");
  assert.equal(scopedStorage.get(PREVIOUS_TODAY_PLAN_STORAGE_KEY), scopedV3Text, "migration leaves the prior v3 record untouched");

  const unscopedV3 = makePriorV3(false);
  const unscopedText = JSON.stringify(unscopedV3);
  const currentSample = JSON.stringify(initialTodayPlanningState());
  const recoveryStorage = new Map([
    [TODAY_PLAN_STORAGE_KEY, currentSample],
    [PREVIOUS_TODAY_PLAN_STORAGE_KEY, unscopedText],
  ]);
  const recovered = readTodayPlanningState({ getItem: (key) => recoveryStorage.get(key) ?? null });
  assert.equal(recovered.state.draft.origin, "owner-entered", "a fallback sample written after a failed read does not mask the prior plan");
  assert.equal(recovered.state.draft.householdHandoff.confirmedForDate, null, "an untargeted prior agreement cannot cover every future occurrence");
  assert.equal(recovered.state.draft.householdHandoff.lastDecision, "Owner recorded an agreement in the prior version");
  assert.equal(recoveryStorage.get(PREVIOUS_TODAY_PLAN_STORAGE_KEY), unscopedText, "recovery leaves the original v3 record untouched");
});

test("dated agenda follows the plan reference period without duplicating goal work per trip", () => {
  const plan = clone(DEFAULT_TODAY_PLAN);
  plan.workDate = "2026-11-16";
  plan.trips = [];
  plan.householdTask = { title: "Call the repair shop", date: "2026-11-18", done: false };
  plan.longTermGoals = [{
    id: "job-search",
    kind: "job",
    title: "Find the next role",
    targetDate: "2027-01-31",
    sourceNote: "Owner entered goal",
    milestones: [
      { id: "application", title: "Submit application", date: "2026-11-20", prerequisiteId: null, done: false },
      { id: "follow-up", title: "Follow up", date: "2026-11-23", prerequisiteId: "application", done: false },
    ],
  }];

  assert.deepEqual(planningHorizonRange("week", plan.workDate), { startDate: "2026-11-16", endDate: "2026-11-22" });
  const week = planningAgendaForHorizon(plan, "week");
  assert.deepEqual(week.planningItems.map((item) => item.title), ["Work check-in", "Afternoon shift", "School pickup", "Call the repair shop", "Expected payday", "Submit application"]);
  const payday = week.planningItems.find((item) => item.title === "Expected payday");
  assert.equal(payday.date, "2026-11-20");
  assert.equal(payday.state, "review");
  assert.match(payday.detail, /Unconfirmed synthetic example/u);
  assert.match(payday.detail, /no provider confirmation/u);
  assert.deepEqual(week.tripGroups, []);
  const month = planningAgendaForHorizon(plan, "month");
  assert.equal(month.planningItems.filter((item) => item.id.startsWith("goal:job-search:")).length, 2);
  assert.equal(month.planningItems.some((item) => item.title === "Follow up"), true);

  plan.longTermGoals[0].milestones[0].date = "2026-11-24";
  const changedWeek = planningAgendaForHorizon(plan, "week", "2026-11-16");
  assert.equal(changedWeek.planningItems.some((item) => item.title === "Submit application"), false);
  const nextWeek = planningAgendaForHorizon(plan, "week", "2026-11-23");
  assert.equal(nextWeek.planningItems.some((item) => item.title === "Submit application"), true);
  assert.equal(nextWeek.planningItems.find((item) => item.title === "Follow up")?.state, "waiting");

  plan.longTermGoals[0].milestones[0].done = true;
  const completedWeek = planningAgendaForHorizon(plan, "week", "2026-11-23");
  assert.equal(completedWeek.planningItems.find((item) => item.title === "Follow up")?.state, "ready");
  assert.equal(plan.householdTask.done, false);

  const secondTrip = { ...clone(DEFAULT_TODAY_PLAN.trips[0]), id: "second-trip" };
  plan.trips = [clone(DEFAULT_TODAY_PLAN.trips[0]), secondTrip];
  const withTrips = planningAgendaForHorizon(plan, "month", "2026-11-01");
  assert.equal(withTrips.planningItems.filter((item) => item.id.startsWith("goal:job-search:")).length, 2);
});

test("a moved expected payday updates its week and budget view while preserving unrelated goals", () => {
  const accepted = clone(DEFAULT_TODAY_PLAN);
  const proposed = clone(accepted);
  proposed.goal.payPeriods[0].date = "2026-11-23";

  const impact = paydayPlanImpact(accepted, proposed);
  assert.ok(impact);
  assert.deepEqual(impact.periods.map((period) => [period.beforeDate, period.afterDate]), [["2026-11-20", "2026-11-23"]]);
  assert.equal(impact.periods[0].beforeWeekStart, "2026-11-16");
  assert.equal(impact.periods[0].afterWeekStart, "2026-11-23");
  assert.equal(impact.periods[0].beforeProtectedCents, 90_000);
  assert.equal(impact.periods[0].afterProtectedCents, 90_000);
  assert.equal(impact.periods[0].beforeAvailableCents, 10_000);
  assert.equal(impact.periods[0].afterAvailableCents, 10_000);
  assert.deepEqual(impact.weeks.map((week) => [week.startDate, week.beforeGoalContributionCents, week.afterGoalContributionCents]), [
    ["2026-11-16", 10_000, 0],
    ["2026-11-23", 0, 10_000],
  ]);
  assert.equal(impact.beforeGoalGapCents, 0);
  assert.equal(impact.afterGoalGapCents, 0);
  assert.equal(impact.beforeGoalReachedByDueDate, true);
  assert.equal(impact.afterGoalReachedByDueDate, true);
  assert.deepEqual(impact.unchangedLongTermGoals, [{ id: "synthetic-training-goal", title: "Complete a project management certificate" }]);

  const originalWeek = planningAgendaForHorizon(accepted, "week", "2026-11-16");
  const revisedWeek = planningAgendaForHorizon(proposed, "week", "2026-11-16");
  const nextWeek = planningAgendaForHorizon(proposed, "week", "2026-11-23");
  assert.equal(originalWeek.planningItems.some((item) => item.title === "Expected payday"), true);
  assert.equal(revisedWeek.planningItems.some((item) => item.title === "Expected payday"), false);
  assert.equal(nextWeek.planningItems.find((item) => item.title === "Expected payday")?.date, "2026-11-23");
  assert.equal(nextWeek.planningItems.some((item) => item.title === "Compare two certificate programs"), false,
    "the unrelated December milestone stays dated outside the changed pay week");
});

test("a payday moved past the savings deadline increases the projected gap without moving unrelated milestones", () => {
  const accepted = clone(DEFAULT_TODAY_PLAN);
  accepted.goal.dueDate = "2026-12-04";
  const proposed = clone(accepted);
  proposed.goal.payPeriods[1].date = "2026-12-07";

  const impact = paydayPlanImpact(accepted, proposed);
  assert.ok(impact);
  assert.equal(impact.periods[0].beforeDate, "2026-12-04");
  assert.equal(impact.periods[0].afterDate, "2026-12-07");
  assert.equal(impact.beforeGoalGapCents, 14_000);
  assert.equal(impact.afterGoalGapCents, 28_000);
  assert.equal(impact.beforeGoalReachedByDueDate, false);
  assert.equal(impact.afterGoalReachedByDueDate, false);
  assert.deepEqual(impact.weeks.map((week) => [week.startDate, week.beforeGoalContributionCents, week.afterGoalContributionCents]), [
    ["2026-11-30", 14_000, 0],
    ["2026-12-07", 0, 0],
  ]);
  assert.deepEqual(impact.unchangedLongTermGoals, [{ id: "synthetic-training-goal", title: "Complete a project management certificate" }]);
});

test("trip fare assumptions recalculate the linked fund and overdue dates do not imply a schedule", () => {
  const original = clone(DEFAULT_TODAY_PLAN.trips[0]);
  const before = tripFundingSummary(original, "2026-11-15");
  assert.equal(before.targetCents, 105_000);
  assert.equal(before.remainingCents, 80_000);
  assert.equal(before.monthlyContributionCents, 13_334);
  assert.equal(before.deadlinePassed, false);

  const fareChanged = { ...original, funding: { ...original.funding, fareCents: original.funding.fareCents + 30_000 } };
  const after = tripFundingSummary(fareChanged, "2026-11-15");
  assert.equal(after.targetCents, 135_000);
  assert.equal(after.remainingCents, 110_000);
  assert.ok(after.monthlyContributionCents > before.monthlyContributionCents);

  const overdue = tripFundingSummary(original, "2027-04-02");
  assert.equal(overdue.deadlinePassed, true);
  assert.equal(overdue.monthsRemaining, 0);
  assert.equal(overdue.monthlyContributionCents, 0);
  assert.equal(overdue.remainingCents, 80_000);
});

test("a moved trip and goal are accepted and undone as one plan while unrelated state and progress survive", () => {
  const baseline = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
  const revisedPlan = clone(baseline.accepted);
  revisedPlan.trips[0].flight.plannedDepartureDate = "2027-04-16";
  revisedPlan.trips[0].funding.fareCents += 30_000;
  revisedPlan.longTermGoals[0].targetDate = "2027-07-15";
  const proposal = makePlanProposal(baseline, revisedPlan, "Moved the proposed trip and updated its fare assumption.");
  const accepted = acceptPlan(proposal, "2026-11-15T12:05:00.000Z");
  assert.match(accepted.decisions.at(-1).note, /Moved the proposed trip/u);
  assert.equal(accepted.accepted.trips[0].flight.bookedDepartureDate, "2027-04-15");
  assert.equal(accepted.accepted.trips[0].flight.plannedDepartureDate, "2027-04-16");
  assert.equal(accepted.accepted.householdTask.title, baseline.accepted.householdTask.title);

  const progress = recordManualProgress(accepted, { eventID: "trip-goal-progress-1", amountCents: 8_500, date: "2026-11-15", source: "owner-entered" });
  assert.equal(progress.recorded, true);
  const undone = undoAcceptedPlan(progress.state, "2026-11-15T12:10:00.000Z");
  assert.equal(undone.accepted.trips[0].flight.plannedDepartureDate, "2027-04-15");
  assert.equal(undone.accepted.longTermGoals[0].targetDate, "2027-06-30");
  assert.equal(undone.accepted.householdTask.title, baseline.accepted.householdTask.title);
  assert.equal(undone.accepted.goal.savedCents, baseline.accepted.goal.savedCents + 8_500);
  assert.equal(undone.decisions.at(-1).action, "undo");
});

test("scoped pickup acceptance carries reviewed schedule inputs while unrelated savings and trip edits remain pending", () => {
  const baseline = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
  const draft = clone(baseline.draft);
  draft.goal.selectedSchedule = "reserve-first";
  draft.trips[0].flight.plannedDepartureDate = "2027-04-16";
  draft.householdHandoff.place = "East school entrance";
  draft.householdHandoff.travelMinutes = 18;
  const pending = makePlanProposal(baseline, draft, "Edited the savings, trip, and pickup details.");
  const accepted = acceptScopedPlanChoice(pending, {
    weeklyShift: { ...draft.weeklyShift, endTime: "15:45", source: "owner-entered" },
    householdHandoff: {
      ...draft.householdHandoff, time: "16:15", source: "owner-entered", status: "open", responsibility: "owner",
      confirmedForDate: null, lastDecision: "Owner accepted a local schedule change", lastDecisionAt: "2026-11-15T12:05:00.000Z",
    },
  }, "Owner accepted the pickup conflict change.", "2026-11-15T12:05:00.000Z");

  assert.equal(accepted.accepted.weeklyShift.endTime, "15:45");
  assert.equal(accepted.accepted.householdHandoff.time, "16:15");
  assert.equal(accepted.accepted.householdHandoff.place, "East school entrance", "the reviewed pickup place travels with the selected option");
  assert.equal(accepted.accepted.householdHandoff.travelMinutes, 18, "the reviewed travel input travels with the selected option");
  assert.equal(accepted.accepted.goal.selectedSchedule, "earlier", "the pickup choice does not accept the pending savings edit");
  assert.equal(accepted.draft.goal.selectedSchedule, "reserve-first");
  assert.equal(accepted.accepted.trips[0].flight.plannedDepartureDate, "2027-04-15", "the pickup choice does not accept the pending trip edit");
  assert.equal(accepted.draft.trips[0].flight.plannedDepartureDate, "2027-04-16");
  assert.match(accepted.proposalReason, /savings goal/u);
  assert.match(accepted.proposalReason, /trip/u);

  const storedPlan = new Map();
  const storage = { getItem: (key) => storedPlan.get(key) ?? null, setItem: (key, value) => storedPlan.set(key, value) };
  assert.equal(writeTodayPlanningState(accepted, storage), true);
  const reopened = readTodayPlanningState(storage).state;
  assert.equal(reopened.accepted.householdHandoff.time, "16:15", "the opened Plans workspace reads the accepted pickup time from the same local plan state");
  assert.equal(reopened.draft.goal.selectedSchedule, "reserve-first", "unrelated pending savings edits remain pending after reopening Plans");
  assert.equal(reopened.draft.trips[0].flight.plannedDepartureDate, "2027-04-16", "unrelated pending trip edits remain pending after reopening Plans");

  const rejected = recordScopedPlanRejection(pending, "Owner kept the existing pickup time.", "2026-11-15T12:06:00.000Z");
  assert.deepEqual(rejected.accepted, pending.accepted);
  assert.deepEqual(rejected.draft, pending.draft);
  assert.equal(rejected.decisions.at(-1).action, "rejected");
});

test("undoing a scoped pickup choice restores that choice and preserves an unrelated pending trip edit", () => {
  const baseline = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
  const draft = clone(baseline.draft);
  draft.trips[0].flight.plannedDepartureDate = "2027-04-16";
  const pending = makePlanProposal(baseline, draft, "Moved the trip while reviewing pickup.");
  const acceptedChoice = acceptScopedPlanChoice(pending, {
    householdHandoff: { ...draft.householdHandoff, time: "16:15", source: "owner-entered" },
  }, "Owner accepted a later pickup.", "2026-11-15T12:05:00.000Z");

  const undone = undoAcceptedPlan(acceptedChoice, "2026-11-15T12:06:00.000Z");
  assert.equal(undone.accepted.householdHandoff.time, baseline.accepted.householdHandoff.time);
  assert.equal(undone.draft.householdHandoff.time, baseline.accepted.householdHandoff.time);
  assert.equal(undone.draft.trips[0].flight.plannedDepartureDate, "2027-04-16", "the unrelated trip edit stays proposed");
  assert.match(undone.proposalReason, /trip/u);
});

test("undoing an accepted savings schedule preserves a pending goal-date edit without reapplying the schedule", () => {
  const baseline = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
  const acceptedSchedule = acceptScopedPlanChoice(baseline, { goal: { selectedSchedule: "reserve-first" } }, "Owner chose the reserve-first schedule.", "2026-11-15T12:05:00.000Z");
  const editedDraft = clone(acceptedSchedule.draft);
  editedDraft.goal.dueDate = "2026-12-31";
  const pending = makePlanProposal(acceptedSchedule, editedDraft, "Changed the savings goal deadline.");

  const undone = undoAcceptedPlan(pending, "2026-11-15T12:06:00.000Z");
  assert.equal(undone.accepted.goal.selectedSchedule, "earlier", "the accepted schedule change is undone");
  assert.equal(undone.draft.goal.selectedSchedule, "earlier", "accepting the pending deadline will not reapply the undone schedule");
  assert.equal(undone.accepted.goal.dueDate, baseline.accepted.goal.dueDate);
  assert.equal(undone.draft.goal.dueDate, "2026-12-31", "the unrelated pending goal-date edit remains proposed");
  assert.match(undone.proposalReason, /savings goal/u);
});

test("undo preserves pending pay-period edits, additions, and removals without restoring an accepted paycheck change", () => {
  const baseline = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
  const firstPaycheckDraft = clone(baseline.draft);
  firstPaycheckDraft.goal.payPeriods[0].netPayCents += 5_000;
  const acceptedFirstPaycheck = acceptPlan(makePlanProposal(baseline, firstPaycheckDraft, "Corrected the first paycheck estimate."), "2026-11-15T12:05:00.000Z");
  const editedDraft = clone(acceptedFirstPaycheck.draft);
  editedDraft.goal.payPeriods[0].date = "2026-11-21";
  editedDraft.goal.payPeriods[1].netPayCents += 7_500;
  editedDraft.goal.payPeriods = editedDraft.goal.payPeriods.filter((period) => period.date !== "2026-12-18");
  editedDraft.goal.payPeriods.push({ id: "owner-pay-period-4", date: "2027-01-01", netPayCents: 125_000, protectedBillsCents: 80_000, protectedEssentialsCents: 20_000, cushionCents: 5_000 });
  const pending = makePlanProposal(acceptedFirstPaycheck, editedDraft, "Updated the second paycheck and forecast periods.");

  const undone = undoAcceptedPlan(pending, "2026-11-15T12:06:00.000Z");
  assert.equal(undone.accepted.goal.payPeriods[0].netPayCents, baseline.accepted.goal.payPeriods[0].netPayCents, "the accepted first-paycheck change is undone");
  assert.equal(undone.draft.goal.payPeriods[0].netPayCents, baseline.accepted.goal.payPeriods[0].netPayCents, "the draft does not reapply the undone first-paycheck change");
  assert.equal(undone.draft.goal.payPeriods[0].date, "2026-11-21", "the pending date edit remains attached to the restored paycheck");
  assert.equal(undone.draft.goal.payPeriods.find((period) => period.date === "2026-12-04")?.netPayCents, 147_500, "the second pay period edit remains pending");
  assert.equal(undone.draft.goal.payPeriods.some((period) => period.date === "2026-12-18"), false, "the pending removal remains in effect");
  assert.equal(undone.draft.goal.payPeriods.find((period) => period.date === "2027-01-01")?.netPayCents, 125_000, "the pending addition remains in the draft");
});

test("undo preserves a moved paycheck row when a separate pending removal shortens the list", () => {
  const baseline = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
  const firstPaycheckDraft = clone(baseline.draft);
  firstPaycheckDraft.goal.payPeriods[0].netPayCents += 5_000;
  const acceptedFirstPaycheck = acceptPlan(makePlanProposal(baseline, firstPaycheckDraft, "Corrected the first paycheck estimate."), "2026-11-15T12:05:00.000Z");
  const editedDraft = clone(acceptedFirstPaycheck.draft);
  editedDraft.goal.payPeriods[0].date = "2026-11-21";
  editedDraft.goal.payPeriods = editedDraft.goal.payPeriods.filter((period) => period.date !== "2026-12-18");
  const pending = makePlanProposal(acceptedFirstPaycheck, editedDraft, "Moved the first pay date and removed a forecast period.");

  const undone = undoAcceptedPlan(pending, "2026-11-15T12:06:00.000Z");
  assert.equal(undone.draft.goal.payPeriods.length, 2, "the pending removal remains in the shorter list");
  assert.equal(undone.draft.goal.payPeriods[0].id, baseline.accepted.goal.payPeriods[0].id);
  assert.equal(undone.draft.goal.payPeriods[0].date, "2026-11-21", "the moved date remains on the same stable row");
  assert.equal(undone.draft.goal.payPeriods[0].netPayCents, baseline.accepted.goal.payPeriods[0].netPayCents, "undo does not reapply the accepted amount change");
});

test("undo uses stable paycheck identities when a removal and addition shift the remaining rows", () => {
  const baseline = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
  const secondPaycheckDraft = clone(baseline.draft);
  secondPaycheckDraft.goal.payPeriods[1].netPayCents += 5_000;
  const acceptedSecondPaycheck = acceptPlan(makePlanProposal(baseline, secondPaycheckDraft, "Corrected the second paycheck estimate."), "2026-11-15T12:05:00.000Z");
  const editedDraft = clone(acceptedSecondPaycheck.draft);
  editedDraft.goal.payPeriods = editedDraft.goal.payPeriods.filter((period) => period.id !== baseline.accepted.goal.payPeriods[0].id);
  editedDraft.goal.payPeriods.push({ id: "owner-pay-period-4", date: "2027-01-01", netPayCents: 125_000, protectedBillsCents: 80_000, protectedEssentialsCents: 20_000, cushionCents: 5_000 });
  const pending = makePlanProposal(acceptedSecondPaycheck, editedDraft, "Removed the first forecast period and added a later one.");

  const undone = undoAcceptedPlan(pending, "2026-11-15T12:06:00.000Z");
  assert.deepEqual(undone.draft.goal.payPeriods.map((period) => period.id), [
    baseline.accepted.goal.payPeriods[1].id,
    baseline.accepted.goal.payPeriods[2].id,
    "owner-pay-period-4",
  ]);
  assert.equal(undone.draft.goal.payPeriods[0].netPayCents, baseline.accepted.goal.payPeriods[1].netPayCents,
    "the accepted second-paycheck increase is undone after preceding rows shift");
  assert.equal(undone.draft.goal.payPeriods[2].date, "2027-01-01", "the pending new row remains in the draft");
});

test("loading an older plan assigns row identities across accepted and pending date edits", () => {
  const accepted = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
  const draft = clone(accepted.draft);
  draft.goal.payPeriods[0].date = "2026-11-21";
  const legacyShape = (plan) => ({ ...plan, goal: { ...plan.goal,
    payPeriods: plan.goal.payPeriods.map(({ id, ...period }) => period) } });
  const saved = { ...accepted, accepted: legacyShape(accepted.accepted), draft: legacyShape(draft), previousAccepted: accepted.previousAccepted.map(legacyShape) };
  const raw = JSON.stringify(saved);
  const records = new Map([[TODAY_PLAN_STORAGE_KEY, raw]]);
  const loaded = readTodayPlanningState({ getItem: (key) => records.get(key) ?? null });

  assert.ok(loaded.state);
  assert.equal(records.get(TODAY_PLAN_STORAGE_KEY), raw, "reading the prior v4 shape does not rewrite its stored record");
  assert.equal(loaded.state.accepted.goal.payPeriods[0].id, loaded.state.draft.goal.payPeriods[0].id,
    "the same row identity is assigned across accepted and pending plan snapshots");
  assert.equal(loaded.state.draft.goal.payPeriods[0].date, "2026-11-21");
});

test("legacy row identity follows unchanged pay dates across a removed leading row", () => {
  const accepted = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
  const draft = clone(accepted.draft);
  draft.goal.payPeriods = draft.goal.payPeriods.slice(1);
  draft.goal.payPeriods.push({ date: "2027-01-01", netPayCents: 125_000, protectedBillsCents: 80_000, protectedEssentialsCents: 20_000, cushionCents: 5_000 });
  const legacyShape = (plan) => ({ ...plan, goal: { ...plan.goal,
    payPeriods: plan.goal.payPeriods.map(({ id, ...period }) => period) } });
  const saved = { ...accepted, accepted: legacyShape(accepted.accepted), draft: legacyShape(draft), previousAccepted: [] };
  const records = new Map([[TODAY_PLAN_STORAGE_KEY, JSON.stringify(saved)]]);
  const loaded = readTodayPlanningState({ getItem: (key) => records.get(key) ?? null });

  assert.ok(loaded.state);
  assert.deepEqual(loaded.state.draft.goal.payPeriods.slice(0, 2).map((period) => period.id),
    loaded.state.accepted.goal.payPeriods.slice(1).map((period) => period.id),
    "the B and C paycheck identities align by their unchanged row data instead of shifting to A and B");
  assert.notEqual(loaded.state.draft.goal.payPeriods[2].id, loaded.state.accepted.goal.payPeriods[2].id,
    "the new period does not inherit the removed last legacy row identity");
});

test("stable pay-period identity preserves a pending date edit when another period was removed", () => {
  const baseline = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
  const firstPaycheckDraft = clone(baseline.draft);
  firstPaycheckDraft.goal.payPeriods[0].netPayCents += 5_000;
  const acceptedFirstPaycheck = acceptPlan(makePlanProposal(baseline, firstPaycheckDraft, "Corrected the first paycheck estimate."), "2026-11-15T12:05:00.000Z");
  const editedDraft = clone(acceptedFirstPaycheck.draft);
  editedDraft.goal.payPeriods[0].date = "2026-11-21";
  editedDraft.goal.payPeriods = editedDraft.goal.payPeriods.filter((period) => period.date !== "2026-12-18");
  const pending = makePlanProposal(acceptedFirstPaycheck, editedDraft, "Moved the first pay date and removed a forecast period.");

  const undone = undoAcceptedPlan(pending, "2026-11-15T12:06:00.000Z");
  assert.equal(undone.draft.goal.payPeriods.length, 2, "the pending removal remains in the shorter list");
  assert.equal(undone.draft.goal.payPeriods[0].id, baseline.accepted.goal.payPeriods[0].id);
  assert.equal(undone.draft.goal.payPeriods[0].date, "2026-11-21", "the moved date remains on the same stable row");
  assert.equal(undone.draft.goal.payPeriods[0].netPayCents, baseline.accepted.goal.payPeriods[0].netPayCents, "undo does not reapply the accepted amount change");
});

test("a previously offered shift-end option cannot be applied after the shift start makes it infeasible", () => {
  const plan = clone(DEFAULT_TODAY_PLAN);
  const proposed = weeklyHandoffAssessment(plan).alternatives.find((item) => item.id === "move-shift-end");
  assert.ok(proposed);
  assert.equal(isCurrentWeeklyHandoffAlternative(plan, proposed), true);

  const changedStart = clone(plan);
  changedStart.weeklyShift.startTime = "15:50";
  assert.equal(isCurrentWeeklyHandoffAlternative(changedStart, proposed), false);
});

test("an accepted synthetic sample can be explicitly cleared into a blank owner plan", () => {
  const accepted = acceptPlan(initialTodayPlanningState(), "2026-11-15T12:00:00.000Z");
  const withProgress = recordManualProgress(accepted, { eventID: "synthetic-sample-progress", amountCents: 2_000, date: "2026-11-15", source: "owner-entered" }).state;
  const blank = startOwnPlanFromSyntheticExample(withProgress, "2026-11-16");
  assert.equal(blank.accepted, null);
  assert.equal(blank.draft.origin, "owner-entered");
  assert.equal(blank.draft.householdTask.title, "");
  assert.equal(blank.draft.goal.savedCents, 0);
  assert.deepEqual(blank.previousAccepted, []);
  assert.deepEqual(blank.progressEvents, []);
  assert.deepEqual(blank.decisions, []);
});

test("first custom plans and changed workday or savings inputs require full review before scoped acceptance", () => {
  const custom = startOwnPlan(initialTodayPlanningState(), "2026-11-15");
  custom.draft.weeklyShift = { title: "Afternoon shift", startTime: "15:00", endTime: "16:00", endNextDay: false, source: "owner-entered" };
  custom.draft.householdHandoff = { ...custom.draft.householdHandoff, title: "School pickup", time: "16:00", place: "Main entrance", source: "owner-entered" };
  const firstChoice = acceptScopedPlanChoice(custom, { householdHandoff: { ...custom.draft.householdHandoff, time: "16:15" } }, "Use a later pickup.");
  assert.deepEqual(firstChoice, custom, "first custom plan requires the existing whole-plan review");

  const acceptedCustom = acceptPlan(custom, "2026-11-15T12:00:00.000Z");
  const changedDate = clone(acceptedCustom.draft);
  changedDate.workDate = "2026-11-23";
  changedDate.householdHandoff.place = "Side entrance";
  const dateProposal = makePlanProposal(acceptedCustom, changedDate, "Changed the date and pickup place.");
  const blockedDateChoice = acceptScopedPlanChoice(dateProposal, { householdHandoff: { ...changedDate.householdHandoff, time: "16:15" } }, "Use a later pickup.");
  assert.deepEqual(blockedDateChoice, dateProposal, "a changed workday date requires full review first");

  const changedGoal = clone(acceptedCustom.draft);
  changedGoal.goal.payPeriods[0].netPayCents += 5_000;
  const goalProposal = makePlanProposal(acceptedCustom, changedGoal, "Changed a pay period.");
  const blockedSavingsChoice = acceptScopedPlanChoice(goalProposal, { goal: { selectedSchedule: "reserve-first" } }, "Use reserve-first savings.");
  assert.deepEqual(blockedSavingsChoice, goalProposal, "a savings option calculated from changed goal inputs requires full review first");
});

test("goal deadline and prerequisite edits recalculate the next action", () => {
  const goal = clone(DEFAULT_TODAY_PLAN.longTermGoals[0]);
  assert.equal(nextGoalAction(goal).title, "Compare two certificate programs");

  const earlierDeadline = { ...goal, targetDate: "2026-12-01" };
  assert.equal(nextGoalAction(earlierDeadline).state, "review");
  assert.match(nextGoalAction(earlierDeadline).title, /Review milestone dates/u);

  const withPrerequisite = {
    ...goal,
    milestones: [
      { id: "research-programs", title: "Check program prerequisites", date: "2026-11-25", prerequisiteId: null, done: false },
      ...goal.milestones.map((milestone, index) => index === 0 ? { ...milestone, prerequisiteId: "research-programs" } : milestone),
    ],
  };
  assert.equal(nextGoalAction(withPrerequisite).title, "Check program prerequisites");
  assert.equal(nextGoalAction(withPrerequisite).state, "ready");
});

test("legacy v1 tab state migrates without overwriting its record or losing decisions", () => {
  const state = initialTodayPlanningState();
  const legacyPlan = (plan) => {
    const copy = clone(plan);
    delete copy.trips;
    delete copy.longTermGoals;
    delete copy.sourceRefs;
    delete copy.calendarItems;
    delete copy.householdTasks;
    delete copy.origin;
    delete copy.weeklyShift;
    delete copy.householdHandoff;
    return copy;
  };
  const acceptedPlan = legacyPlan({
    ...state.draft,
    goal: { ...state.draft.goal, name: "Train fare for a spring visit", targetCents: 30_000, savedCents: 21_771 },
  });
  const draftPlan = legacyPlan({
    ...acceptedPlan,
    weather: { ...acceptedPlan.weather, summary: "Possible rain after 3 PM", precipitationPercent: 30 },
  });
  const previousPlan = legacyPlan({
    ...acceptedPlan,
    householdTask: { title: "Call the repair shop", date: "2026-11-17", done: false },
  });
  const legacy = {
    ...state,
    draft: draftPlan,
    accepted: acceptedPlan,
    previousAccepted: [previousPlan],
    proposalReason: "Later weather edit remains unaccepted.",
    decisions: [{ at: "2026-11-15T10:00:00.000Z", action: "accepted", note: "Train fare for a spring visit" }],
    progressEvents: [
      { eventID: "deposit-a", amountCents: 12_571, date: "2026-11-14", source: "owner-entered" },
      { eventID: "deposit-b", amountCents: 9_200, date: "2026-11-15", source: "owner-entered" },
    ],
  };
  const legacyText = JSON.stringify(legacy);
  const memory = new Map([[LEGACY_TODAY_PLAN_STORAGE_KEY, legacyText]]);
  const storage = { getItem: (key) => memory.get(key) ?? null, setItem: (key, value) => memory.set(key, value) };

  const loaded = readTodayPlanningState(storage);
  assert.equal(loaded.error.length > 0, true);
  assert.equal(loaded.state.draft.goal.name, "Train fare for a spring visit");
  assert.equal(loaded.state.draft.goal.savedCents, 21_771);
  assert.equal(loaded.state.accepted.goal.name, "Train fare for a spring visit");
  assert.equal(loaded.state.accepted.goal.savedCents, 21_771);
  assert.equal(loaded.state.draft.weather.summary, "Possible rain after 3 PM");
  assert.equal(loaded.state.previousAccepted[0].householdTask.title, "Call the repair shop");
  assert.equal(loaded.state.progressEvents.reduce((sum, event) => sum + event.amountCents, 0), 21_771);
  assert.equal(loaded.state.proposalReason, "Later weather edit remains unaccepted.");
  assert.equal(loaded.state.decisions[0].note, "Train fare for a spring visit");
  for (const plan of [loaded.state.draft, loaded.state.accepted, ...loaded.state.previousAccepted]) {
    assert.deepEqual(plan.trips, [], "migration must not manufacture booked trips");
    assert.deepEqual(plan.longTermGoals, [], "migration must not manufacture personal goals");
  }
  assert.equal(memory.get(LEGACY_TODAY_PLAN_STORAGE_KEY), legacyText);
  assert.equal(writeTodayPlanningState(loaded.state, storage), true);
  const savedV3 = JSON.parse(memory.get(TODAY_PLAN_STORAGE_KEY));
  assert.deepEqual(savedV3.draft.trips, []);
  assert.deepEqual(savedV3.draft.longTermGoals, []);
  assert.equal(savedV3.draft.weeklyShift.source, "not-set");
  assert.equal(savedV3.draft.origin, "legacy-unknown");
  assert.equal(savedV3.accepted.goal.savedCents, 21_771);
  assert.equal(memory.get(LEGACY_TODAY_PLAN_STORAGE_KEY), legacyText);
});

test("existing v2 owner-selected trips and goals are read unchanged", () => {
  const chosen = initialTodayPlanningState();
  chosen.draft.trips[0].title = "Owner-selected Boston visit";
  chosen.draft.longTermGoals[0].title = "Finish the owner-selected degree";
  const legacyV2 = clone(chosen);
  for (const plan of [legacyV2.draft, legacyV2.accepted, ...legacyV2.previousAccepted].filter(Boolean)) {
    delete plan.sourceRefs;
    delete plan.calendarItems;
    delete plan.householdTasks;
    delete plan.origin;
    delete plan.weeklyShift;
    delete plan.householdHandoff;
  }
  const v2Text = JSON.stringify(legacyV2);
  const memory = new Map([
    [EARLIER_TODAY_PLAN_STORAGE_KEY, v2Text],
    [LEGACY_TODAY_PLAN_STORAGE_KEY, "older v1 data must not replace v2"],
  ]);
  const storage = { getItem: (key) => memory.get(key) ?? null };

  const loaded = readTodayPlanningState(storage);
  assert.deepEqual(loaded.state.draft.trips, chosen.draft.trips);
  assert.deepEqual(loaded.state.draft.longTermGoals, chosen.draft.longTermGoals);
  assert.equal(loaded.state.draft.origin, "legacy-unknown");
  assert.equal(loaded.state.draft.weeklyShift.title, "");
  assert.equal(memory.get(EARLIER_TODAY_PLAN_STORAGE_KEY), v2Text);
});

test("weekly handoff uses half-open boundaries and only offers feasible alternatives", () => {
  const plan = clone(DEFAULT_TODAY_PLAN);
  const boundary = weeklyHandoffAssessment(plan);
  assert.equal(boundary.shiftContainsPickupTime, false, "pickup at 16:00 is outside the [15:00, 16:00) shift");
  assert.equal(boundary.travelOverlapsShift, true, "the [15:45, 16:00) travel window still overlaps");
  assert.equal(boundary.conflict, true);
  assert.deepEqual(boundary.alternatives.map((item) => [item.id, item.time, item.nextDay]), [
    ["move-shift-end", "15:45", false],
    ["move-handoff-later", "16:15", false],
  ]);

  const noEarlyEnd = clone(plan);
  noEarlyEnd.weeklyShift = { title: "Evening shift", startTime: "16:00", endTime: "20:00", endNextDay: false, source: "owner-entered" };
  noEarlyEnd.householdHandoff = { ...noEarlyEnd.householdHandoff, time: "16:05", nextDay: false, source: "owner-entered" };
  const alternatives = weeklyHandoffAssessment(noEarlyEnd).alternatives;
  assert.deepEqual(alternatives.map((item) => [item.id, item.time]), [["move-handoff-later", "20:15"]], "do not suggest ending the shift at 15:50 before it starts at 16:00");
});

test("overnight shift and next-day pickup are compared on explicit dates", () => {
  const plan = clone(DEFAULT_TODAY_PLAN);
  plan.weeklyShift = { title: "Night shift", startTime: "22:00", endTime: "06:00", endNextDay: true, source: "owner-entered" };
  plan.householdHandoff = { ...plan.householdHandoff, time: "06:00", nextDay: true, travelMinutes: 15, source: "owner-entered" };
  const assessment = weeklyHandoffAssessment(plan);

  assert.equal(assessment.validShift, true);
  assert.equal(assessment.shiftContainsPickupTime, false, "the next-day pickup sits exactly at the half-open shift end");
  assert.equal(assessment.travelOverlapsShift, true);
  assert.equal(assessment.leaveByTime, "05:45");
  assert.equal(assessment.leaveByDayOffset, 1);
  assert.deepEqual(assessment.alternatives.map((item) => [item.id, item.time, item.nextDay]), [
    ["move-shift-end", "05:45", true],
    ["move-handoff-later", "06:15", true],
  ]);
  const today = planningAgendaForHorizon(plan, "today", plan.workDate);
  assert.equal(today.planningItems.some((item) => item.id === "weekly-household-handoff"), false, "Monday Today does not include Tuesday's pickup");
  const tomorrow = planningAgendaForHorizon(plan, "today", "2026-11-17");
  assert.equal(tomorrow.planningItems.find((item) => item.id === "weekly-household-handoff")?.date, "2026-11-17");
});

test("Sunday overnight handoffs appear on Monday and owner-recorded agreement covers one occurrence", () => {
  const plan = clone(DEFAULT_TODAY_PLAN);
  plan.workDate = "2026-11-15";
  plan.weeklyShift = { title: "Sunday night shift", startTime: "22:00", endTime: "06:00", endNextDay: true, source: "owner-entered" };
  plan.householdHandoff = { ...plan.householdHandoff, time: "06:10", nextDay: true, travelMinutes: 15, source: "owner-entered" };

  const sundayToday = planningAgendaForHorizon(plan, "today", "2026-11-15");
  const mondayToday = planningAgendaForHorizon(plan, "today", "2026-11-16");
  const sundayWeek = planningAgendaForHorizon(plan, "week", "2026-11-15");
  const mondayWeek = planningAgendaForHorizon(plan, "week", "2026-11-16");
  assert.ok(sundayToday.planningItems.some((item) => item.id === "weekly-shift" && item.date === "2026-11-15"));
  assert.equal(sundayToday.planningItems.some((item) => item.id === "weekly-household-handoff"), false, "Sunday Today does not pull in Monday's pickup");
  assert.equal(mondayToday.planningItems.some((item) => item.id === "weekly-shift"), false, "Monday Today does not move Sunday's shift");
  assert.ok(mondayToday.planningItems.some((item) => item.id === "weekly-household-handoff" && item.date === "2026-11-16"));
  assert.equal(sundayWeek.planningItems.some((item) => item.id === "weekly-household-handoff" && item.date === "2026-11-16"), false, "the week ending Sunday does not contain the following Monday's pickup");
  assert.ok(mondayWeek.planningItems.some((item) => item.id === "weekly-household-handoff" && item.date === "2026-11-16"), "the week includes a pickup whose shift started the previous day");
  assert.equal(mondayWeek.planningItems.some((item) => item.id === "weekly-shift" && item.date === "2026-11-15"), false, "the week does not pull in the preceding Sunday's shift");

  plan.householdHandoff.responsibility = "other-adult-confirmed";
  plan.householdHandoff.confirmedForDate = "2026-11-16";
  assert.equal(weeklyHandoffAssessment(plan, "2026-11-15").coveredByOwnerRecord, true);
  assert.equal(weeklyHandoffAssessment(plan, "2026-11-22").coveredByOwnerRecord, false, "a recorded agreement does not cover the next Monday");
  const nextMonday = planningAgendaForHorizon(plan, "today", "2026-11-23");
  const nextPickup = nextMonday.planningItems.find((item) => item.id === "weekly-household-handoff");
  assert.equal(nextPickup?.date, "2026-11-23");
  assert.match(nextPickup?.detail ?? "", /owner remains responsible; prior agreement was for 2026-11-16/u);
});

test("Today and Week agendas surface the handoff while preserving unrelated plan facts", () => {
  const plan = clone(DEFAULT_TODAY_PLAN);
  plan.workAppointment = { title: "Unrelated appointment", time: "11:00", date: "2026-11-16" };
  plan.goal.payPeriods[0].netPayCents = 87_654;
  plan.longTermGoals[0].title = "Career deadline remains";
  const today = planningAgendaForHorizon(plan, "today", plan.workDate);
  const week = planningAgendaForHorizon(plan, "week", plan.workDate);
  for (const agenda of [today, week]) {
    assert.ok(agenda.planningItems.some((item) => item.id === "weekly-shift"));
    assert.ok(agenda.planningItems.some((item) => item.id === "weekly-household-handoff" && item.state === "review"));
  }

  const accepted = { ...initialTodayPlanningState(), accepted: clone(plan), draft: clone(plan), proposalReason: "" };
  const revised = makePlanProposal(accepted, { ...accepted.draft, weeklyShift: { ...plan.weeklyShift, endTime: "15:45", source: "owner-entered" } }, "Move shift end.");
  const saved = acceptPlan(revised, "2026-11-15T12:00:00.000Z");
  assert.equal(saved.accepted.workAppointment.title, "Unrelated appointment");
  assert.equal(saved.accepted.goal.payPeriods[0].netPayCents, 87_654);
  assert.equal(saved.accepted.longTermGoals[0].title, "Career deadline remains");
  assert.equal(saved.previousAccepted[0].weeklyShift.endTime, "16:00");
});

test("Plan next week shows the true Monday–Sunday range without editing plan facts", () => {
  const plan = clone(DEFAULT_TODAY_PLAN);
  plan.workDate = "2026-11-15";
  plan.workAppointment = { title: "Monday appointment", time: "09:00", date: "2026-11-16" };
  plan.householdTask = { title: "Monday household task", date: "2026-11-16", done: false };
  plan.longTermGoals = [{
    id: "next-week-training",
    kind: "training",
    title: "Training deadline",
    targetDate: "2026-12-10",
    sourceNote: "Synthetic review case",
    milestones: [
      { id: "prerequisite", title: "Choose a program", date: "2026-11-14", prerequisiteId: null, done: false },
      { id: "dependent-task", title: "Submit enrollment form", date: "2026-11-17", prerequisiteId: "prerequisite", done: false },
      { id: "unrelated-task", title: "Review course materials", date: "2026-12-10", prerequisiteId: null, done: false },
    ],
  }];
  plan.trips = [{
    ...clone(plan.trips[0]),
    flight: { ...plan.trips[0].flight, plannedDepartureDate: "2026-11-19" },
    hotel: { ...plan.trips[0].hotel, scheduledCheckInDate: "2026-11-19", proposedCheckInDate: "2026-11-19" },
    meeting: { ...plan.trips[0].meeting, scheduledDate: "2026-11-20", proposedDate: "2026-11-20" },
    funding: { ...plan.trips[0].funding, dueDate: "2026-11-20" },
  }];
  const original = JSON.stringify(plan);

  const thisWeek = planningAgendaForHorizon(plan, "week", "2026-11-15");
  const nextWeek = planningAgendaForHorizon(plan, "week", "2026-11-16");
  assert.deepEqual([thisWeek.startDate, thisWeek.endDate], ["2026-11-09", "2026-11-15"]);
  assert.deepEqual([nextWeek.startDate, nextWeek.endDate], ["2026-11-16", "2026-11-22"]);
  assert.ok(nextWeek.planningItems.some((item) => item.id === "work-appointment" && item.date === "2026-11-16"));
  assert.ok(nextWeek.planningItems.some((item) => item.id === "household-task:synthetic-recycling-task" && item.date === "2026-11-16"));
  assert.equal(nextWeek.planningItems.find((item) => item.id === "goal:next-week-training:dependent-task")?.state, "waiting");
  assert.equal(nextWeek.planningItems.some((item) => item.id === "goal:next-week-training:unrelated-task"), false);
  assert.equal(nextWeek.tripGroups[0]?.items[0]?.tripID, "synthetic-nyc-meeting-trip");
  assert.equal(JSON.stringify(plan), original, "choosing a different reference week leaves work date, plan facts and history untouched");

  const emptyWeek = clone(plan);
  emptyWeek.workAppointment = { title: "", time: "09:00", date: "2026-11-16" };
  emptyWeek.householdTask = { title: "", date: "2026-11-16", done: false };
  emptyWeek.weeklyShift = { ...emptyWeek.weeklyShift, title: "" };
  emptyWeek.householdHandoff = { ...emptyWeek.householdHandoff, title: "" };
  emptyWeek.goal = { ...emptyWeek.goal, targetCents: 0, payPeriods: [] };
  emptyWeek.longTermGoals = [];
  emptyWeek.trips = [];
  const emptyAgenda = planningAgendaForHorizon(emptyWeek, "week", "2026-11-16");
  assert.deepEqual([emptyAgenda.startDate, emptyAgenda.endDate], ["2026-11-16", "2026-11-22"]);
  assert.equal(emptyAgenda.planningItems.length, 0);
  assert.equal(emptyAgenda.tripGroups.length, 0);
});

test("stable dated household tasks coexist across Today, Week, and tab save/reopen", () => {
  const plan = withHouseholdTasks(clone(DEFAULT_TODAY_PLAN), [
    { id: "recycling-task", title: "Put recycling out", date: "2026-11-16", done: false },
    { id: "school-form", title: "Return school form", date: "2026-11-17", done: false },
  ]);
  const today = planningAgendaForHorizon(plan, "today", "2026-11-16");
  const week = planningAgendaForHorizon(plan, "week", "2026-11-16");
  assert.deepEqual(today.planningItems.filter((item) => item.id.startsWith("household-task:")).map((item) => item.title), ["Put recycling out"]);
  assert.deepEqual(week.planningItems.filter((item) => item.id.startsWith("household-task:")).map((item) => [item.id, item.title, item.date]), [
    ["household-task:recycling-task", "Put recycling out", "2026-11-16"],
    ["household-task:school-form", "Return school form", "2026-11-17"],
  ]);

  const state = { ...initialTodayPlanningState(), accepted: clone(plan), draft: clone(plan), proposalReason: "" };
  const records = new Map();
  const storage = { getItem: (key) => records.get(key) ?? null, setItem: (key, value) => records.set(key, value) };
  assert.equal(writeTodayPlanningState(state, storage), true);
  const reopened = readTodayPlanningState(storage).state;
  assert.deepEqual(reopened.draft.householdTasks, plan.householdTasks);
  assert.deepEqual(planningAgendaForHorizon(reopened.draft, "week", "2026-11-16").planningItems.filter((item) => item.id.startsWith("household-task:")).map((item) => item.title), ["Put recycling out", "Return school form"]);
});

test("starting or dismissing the example creates a blank plan without carrying sample facts", () => {
  const sample = initialTodayPlanningState();
  const ownPlan = startOwnPlan(sample, "2026-11-15");
  assert.equal(ownPlan.draft.origin, "owner-entered");
  assert.equal(ownPlan.draft.workDate, "2026-11-15");
  assert.equal(ownPlan.draft.workAppointment.title, "");
  assert.equal(ownPlan.draft.weeklyShift.title, "");
  assert.equal(ownPlan.draft.householdHandoff.title, "");
  assert.equal(ownPlan.draft.householdHandoff.place, "");
  assert.equal(ownPlan.draft.goal.savedCents, 0);
  assert.equal(ownPlan.draft.goal.targetCents, 0);
  assert.deepEqual(ownPlan.draft.trips, []);

  const dismissed = dismissPlanExample(sample, "2026-11-15");
  assert.equal(dismissed.draft.origin, "empty");
  assert.equal(dismissed.draft.workAppointment.title, "");
  assert.equal(startOwnPlan(dismissed, "2026-11-15").draft.origin, "owner-entered");

  const editedSample = { ...sample, draft: { ...sample.draft, householdTask: { ...sample.draft.householdTask, title: "Owner edit" } }, proposalReason: "Owner edited the sample." };
  assert.deepEqual(startOwnPlan(editedSample, "2026-11-15"), editedSample, "the blank-plan shortcut must not erase an edited sample");
});

test("an owner can accept a goal-only or finance-only plan while a blank plan stays unaccepted", () => {
  const emptyPlan = startOwnPlan(initialTodayPlanningState(), "2026-11-15").draft;
  assert.equal(ownerPlanHasMeaningfulEntry(emptyPlan), false, "the untouched blank owner plan remains unaccepted");

  const goalOnly = clone(emptyPlan);
  goalOnly.longTermGoals = [createLongTermGoal("training", "Complete a volunteer application", "2026-12-10", "volunteer-application")];
  assert.equal(ownerPlanHasMeaningfulEntry(goalOnly), true, "a valid dated goal is a complete owner-entered plan item by itself");

  const financeOnly = clone(emptyPlan);
  financeOnly.goal.name = "Emergency fund";
  financeOnly.goal.targetCents = 50_000;
  financeOnly.goal.dueDate = "2026-12-18";
  financeOnly.householdHandoff = { ...financeOnly.householdHandoff, title: "School pickup", time: "16:10", place: "Copper Hall" };
  assert.equal(ownerPlanHasMeaningfulEntry(financeOnly), true, "a valid savings target is sufficient without a shift");
  const optionalHandoff = weeklyHandoffAssessment(financeOnly);
  assert.equal(optionalHandoff.configured, false, "the partial optional handoff remains unresolved without a shift");
  assert.equal(optionalHandoff.coveredByOwnerRecord, false, "the owner remains responsible while the handoff is unresolved");

  const partialHandoffOnly = clone(emptyPlan);
  partialHandoffOnly.householdHandoff.title = "School pickup";
  assert.equal(ownerPlanHasMeaningfulEntry(partialHandoffOnly), false, "an incomplete handoff alone is not accepted as a completed plan item");
});

test("new trips support personal and business modes", () => {
  assert.equal(createTrip("personal", "personal-check").mode, "personal");
  assert.equal(createTrip("business", "business-check").mode, "business");
});

test("forecast advice requires an interval covering the selected local appointment", () => {
  assert.equal(forecastPeriodCoversAppointment("2026-11-16T08:00:00-05:00", "2026-11-16T09:00:00-05:00", "2026-11-16", "08:30"), true);
  assert.equal(forecastPeriodCoversAppointment("2026-11-16T08:00:00-05:00", "2026-11-16T09:00:00-05:00", "2026-11-16", "09:00"), false);
  assert.equal(forecastPeriodCoversAppointment("2026-11-16T08:00:00-05:00", "2026-11-16T09:00:00-05:00", "2026-11-17", "08:30"), false);
  assert.equal(forecastPeriodCoversAppointment("2026-11-21T20:00:00Z", "2026-11-21T21:00:00Z", "2026-11-21", "12:00", "America/Los_Angeles"), true, "noon at a Los Angeles destination resolves to 20:00 UTC");
  assert.equal(forecastPeriodCoversAppointment("2026-11-21T20:00:00Z", "2026-11-21T21:00:00Z", "2026-11-21", "12:00", "America/New_York"), false, "the same period is not mistaken for noon Eastern");
});

test("synthetic savings, departure, and weather helpers preserve dates, reserves, and freshness boundaries", () => {
  const plan = clone(DEFAULT_TODAY_PLAN);
  plan.goal.targetCents = 50_000;
  plan.goal.savedCents = 12_000;
  const [earlier, reserveFirst] = calculateSavingsOptions(plan);
  assert.deepEqual(earlier.contributions.map((entry) => entry.amountCents), [10_000, 14_000, 14_000]);
  assert.deepEqual(reserveFirst.contributions.map((entry) => entry.amountCents), [8_000, 14_000, 16_000]);
  assert.equal(earlier.totalByDueCents, 50_000);
  assert.equal(earlier.remainingGapCents, 0);
  assert.equal(earlier.earliestCompletionDate, "2026-12-18");

  plan.goal.dueDate = "2026-12-04";
  const dueEarly = calculateSavingsOptions(plan)[0];
  assert.equal(dueEarly.totalByDueCents, 36_000, "the December 18 pay period is outside the December 4 target window");
  assert.equal(dueEarly.remainingGapCents, 14_000);
  assert.equal(dueEarly.earliestCompletionDate, "2026-12-18", "the later period can inform the earliest feasible completion date");

  assert.equal(departureTime(DEFAULT_TODAY_PLAN, 38), "7:34 AM · 2026-11-16");
  const overnight = { ...DEFAULT_TODAY_PLAN, arrivalTime: "00:10", safetyBufferMinutes: 5, parkingWalkMinutes: 5, workDate: "2026-11-16" };
  assert.equal(departureTime(overnight, 15), "11:45 PM · 2026-11-15");
  assert.equal(departureTime(DEFAULT_TODAY_PLAN, -1), null);

  assert.equal(windChillF(42, 5), 39);
  assert.equal(windChillF(51, 5), null, "wind chill is withheld above the official temperature range");
  assert.equal(windChillF(42, 3), null, "wind chill is withheld at or below the official wind threshold");
  const sampleAdvice = outfitAdvice(DEFAULT_TODAY_PLAN.weather);
  assert.match(sampleAdvice, /example feels-like value.*42°F/u);
  assert.equal(outfitAdvice({ ...DEFAULT_TODAY_PLAN.weather, kind: "unavailable" }), null);
  assert.equal(outfitAdvice({ ...DEFAULT_TODAY_PLAN.weather, stale: true }), null);

  const now = Date.parse("2026-11-16T12:00:00.000Z");
  const live = { ...DEFAULT_TODAY_PLAN.weather, kind: "live", stale: false, updatedAt: "2026-11-16T11:30:00.000Z" };
  assert.equal(sourceIsFresh(live, now), true);
  assert.equal(sourceIsFresh({ ...live, updatedAt: "2026-11-16T08:59:59.999Z" }, now), false, "an observation older than three hours is stale");
  assert.equal(sourceIsFresh({ ...live, updatedAt: "2026-11-16T12:00:01.000Z" }, now), false, "a future observation is not fresh");
  assert.equal(sourceIsFresh(DEFAULT_TODAY_PLAN.weather, now), false, "a synthetic observation is never live-fresh");
});

test("synthetic plan revisions, rejection, pause, undo, and progress are explicit and idempotent", () => {
  const plan = clone(DEFAULT_TODAY_PLAN);
  plan.origin = "owner-entered";
  const initial = {
    ...initialTodayPlanningState(), accepted: clone(plan), draft: clone(plan), proposalReason: "",
    previousAccepted: [], progressEvents: [], decisions: [],
  };
  const proposedPlan = clone(plan);
  proposedPlan.goal.name = "Synthetic revised reserve";
  const proposal = makePlanProposal(initial, proposedPlan, "Synthetic owner-reviewed savings change.");
  assert.equal(initial.draft.goal.name, plan.goal.name, "a proposal leaves the existing state untouched");
  assert.equal(proposal.accepted.goal.name, plan.goal.name, "proposed values do not silently replace accepted values");
  assert.equal(proposal.draft.goal.name, "Synthetic revised reserve");

  const accepted = acceptPlan(proposal, "2026-11-16T12:00:00.000Z");
  assert.equal(accepted.accepted.goal.name, "Synthetic revised reserve");
  assert.equal(accepted.previousAccepted.length, 1);
  assert.equal(accepted.decisions.at(-1).action, "accepted");

  const rejected = rejectPlan(makePlanProposal(accepted, { ...accepted.draft, goal: { ...accepted.draft.goal, dueDate: "2027-01-15" } }, "Synthetic later date proposal."), "2026-11-16T12:01:00.000Z");
  assert.equal(rejected.draft.goal.dueDate, accepted.accepted.goal.dueDate);
  assert.equal(rejected.proposalReason, "");
  assert.equal(rejected.decisions.at(-1).action, "rejected");

  const paused = setPlanPaused(rejected, true, "2026-11-16T12:02:00.000Z");
  const resumed = setPlanPaused(paused, false, "2026-11-16T12:03:00.000Z");
  assert.equal(paused.paused, true);
  assert.equal(resumed.paused, false);
  assert.deepEqual(resumed.decisions.slice(-2).map((decision) => decision.action), ["paused", "resumed"]);

  const undone = undoAcceptedPlan(accepted, "2026-11-16T12:04:00.000Z");
  assert.equal(undone.accepted.goal.name, plan.goal.name);
  assert.equal(undone.draft.goal.name, plan.goal.name);
  assert.equal(undone.decisions.at(-1).action, "undo");
  assert.equal(undone.previousAccepted.length, 0);

  const event = { eventID: "synthetic-manual-progress-once", amountCents: 2_000, date: "2026-11-16", source: "owner-entered" };
  const first = recordManualProgress(accepted, event, "2026-11-16T12:05:00.000Z");
  assert.equal(first.recorded, true);
  assert.equal(first.state.accepted.goal.savedCents, accepted.accepted.goal.savedCents + 2_000);
  const duplicate = recordManualProgress(first.state, event, "2026-11-16T12:06:00.000Z");
  assert.equal(duplicate.recorded, false);
  assert.equal(duplicate.state, first.state, "the repeated ID does not alter progress or history");
  const invalid = recordManualProgress(first.state, { ...event, eventID: "synthetic-invalid-progress", amountCents: 0 });
  assert.equal(invalid.recorded, false);
  assert.equal(invalid.state, first.state);
});
