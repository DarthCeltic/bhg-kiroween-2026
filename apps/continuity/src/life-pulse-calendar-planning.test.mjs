import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import test from "node:test";
import { parseLifePulseCalendarFiles } from "../../shared/life-pulse-calendar.ts";
import {
  acceptPlan,
  acceptScopedPlanChoice,
  assessCalendarSchedule,
  householdTasksFor,
  initialTodayPlanningState,
  LOCAL_CALENDAR_SESSION_KEY,
  planningAgendaForHorizon,
  proposeCalendarEvent,
  proposeCalendarEventSchedule,
  readLocalCalendarSessionSnapshot,
  reconcileCalendarPlanState,
  writeLocalCalendarSessionSnapshot,
} from "../../shared/today-planning-partner.ts";

const digestBytes = async (bytes) => createHash("sha256").update(bytes).digest("hex");
const digest = (value) => createHash("sha256").update(value).digest("hex");

function eventText({ uid = "pickup-1@example.test", sequence = 1, status = "CONFIRMED", start = "20261121T161500", end = "", summary = "School pickup", location = "South entrance", recurrence = "" } = {}) {
  return [
    "BEGIN:VCALENDAR",
    "VERSION:2.0",
    "BEGIN:VEVENT",
    ...(uid ? [`UID:${uid}`] : []),
    `SEQUENCE:${sequence}`,
    `STATUS:${status}`,
    `SUMMARY:${summary}`,
    `LOCATION:${location}`,
    start ? `DTSTART;TZID=America/New_York:${start}` : "",
    end ? `DTEND;TZID=America/New_York:${end}` : "",
    recurrence,
    "END:VEVENT",
    "END:VCALENDAR",
  ].filter(Boolean).join("\r\n");
}

function fileLike(text) {
  const bytes = new TextEncoder().encode(text);
  return { size: bytes.byteLength, async arrayBuffer() { return bytes.slice().buffer; } };
}

async function parse(text) {
  return (await parseLifePulseCalendarFiles([fileLike(text)], [], digestBytes, "America/New_York"))[0].events;
}

function acceptedSample() {
  return acceptPlan(initialTodayPlanningState(), "2026-11-20T12:00:00.000Z");
}

test("local calendar parser fingerprints UID, preserves source digest, and projects a confirmed one-time event", async () => {
  const [event] = await parse(eventText());
  assert.equal(event.title, "School pickup");
  assert.equal(event.location, "South entrance");
  assert.equal(event.startDate, "2026-11-21");
  assert.equal(event.startTime, "16:15");
  assert.equal(event.timeZone, "America/New_York");
  assert.equal(event.durationMinutes, null);
  assert.equal(event.status, "confirmed");
  assert.equal(event.sequence, 1);
  assert.equal(event.recurring, false);
  assert.equal(event.eligibleForPlan, true);
  assert.match(event.sourceDigest, /^[a-f0-9]{64}$/u);
  assert.match(event.uidFingerprint, /^[a-f0-9]{64}$/u);
  assert.notEqual(event.uidFingerprint, "pickup-1@example.test");
});

test("UTC calendar intervals are converted to the chosen local zone without losing their source clock", async () => {
  const source = [
    "BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT",
    "UID:public-event@example.test", "SEQUENCE:1", "STATUS:CONFIRMED",
    "SUMMARY:Public one-time event", "DTSTART:20261121T170000Z", "DTEND:20261121T193000Z",
    "END:VEVENT", "END:VCALENDAR",
  ].join("\r\n");
  const files = await parseLifePulseCalendarFiles([fileLike(source)], [], digestBytes, "America/New_York");
  const [event] = files[0].events;
  assert.equal(event.startsAt, "2026-11-21 17:00 UTC");
  assert.equal(event.endsAt, "2026-11-21 19:30 UTC");
  assert.equal(event.startDate, "2026-11-21");
  assert.equal(event.startTime, "12:00");
  assert.equal(event.timeZone, "America/New_York");
  assert.equal(event.durationMinutes, 150);
});

test("exclusive all-day intervals and transparent entries remain dated notes rather than appointments", async () => {
  const source = [
    "BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT",
    "UID:public-thanksgiving@example.test", "SEQUENCE:0", "STATUS:CONFIRMED", "TRANSP:TRANSPARENT",
    "SUMMARY:Thanksgiving Day", "DTSTART;VALUE=DATE:20261126", "DTEND;VALUE=DATE:20261127",
    "END:VEVENT", "END:VCALENDAR",
  ].join("\r\n");
  const [event] = await parse(source);
  assert.equal(event.startsAt, "2026-11-26");
  assert.equal(event.endsAt, "2026-11-27", "DTEND remains the exclusive next day");
  assert.equal(event.startDate, "2026-11-26");
  assert.equal(event.startTime, "");
  assert.equal(event.timeZone, "All day");
  assert.equal(event.durationMinutes, null, "an all-day interval is not converted to occupied minutes");
  assert.equal(event.transparent, true);
  assert.equal(event.eligibleForPlan, true);
  assert.equal(event.planEligibilityReason, "");

  const proposed = proposeCalendarEventSchedule(acceptedSample(), event, "2026-11-26", "");
  const note = proposed.draft.calendarItems[0];
  assert.equal(note.date, "2026-11-26");
  assert.equal(note.time, "");
  assert.equal(note.scheduledDate, "2026-11-26");
  assert.equal(note.scheduledTime, "");
  assert.equal(note.dateOnly, true);

  const accepted = acceptScopedPlanChoice(proposed, { calendarItems: proposed.draft.calendarItems }, "Owner accepted the transparent date-only note.");
  const week = planningAgendaForHorizon(accepted.accepted, "week", "2026-11-23");
  const holiday = week.planningItems.find((item) => item.id === `calendar:${event.uidFingerprint}`);
  assert.ok(holiday);
  assert.equal(holiday.date, "2026-11-26");
  assert.equal(holiday.time, null);
  assert.equal(holiday.state, "ready");
  assert.match(holiday.detail, /no time occupancy or availability inferred/u);
  assert.equal(week.planningItems.some((item) => item.id === holiday.id && item.date === "2026-11-27"), false, "the exclusive DTEND is not scheduled as a second day");
  const day = planningAgendaForHorizon(accepted.accepted, "today", "2026-11-26");
  assert.ok(day.planningItems.some((item) => item.id === holiday.id && item.date === "2026-11-26"));
});

test("opaque or unspecified all-day entries may block the date and cannot be treated as free", async () => {
  for (const transparency of ["TRANSP:OPAQUE", ""]) {
    const source = [
      "BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT", "UID:synthetic-all-day-busy@example.test",
      "SEQUENCE:0", "STATUS:CONFIRMED", "SUMMARY:School closure", transparency,
      "DTSTART;VALUE=DATE:20261126", "DTEND;VALUE=DATE:20261127", "END:VEVENT", "END:VCALENDAR",
    ].filter(Boolean).join("\r\n");
    const [event] = await parse(source);
    assert.equal(event.timeZone, "All day");
    assert.equal(event.durationMinutes, null);
    assert.equal(event.eligibleForPlan, false);
    assert.match(event.planEligibilityReason, /may block the full date/u);
    assert.match(event.planEligibilityReason, /do not assume the day is available/u);
  }
});

test("invalid all-day DTEND intervals fail closed", async () => {
  const source = [
    "BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT", "UID:bad-all-day@example.test",
    "STATUS:CONFIRMED", "SUMMARY:Invalid interval", "DTSTART;VALUE=DATE:20261126", "DTEND;VALUE=DATE:20261126",
    "END:VEVENT", "END:VCALENDAR",
  ].join("\r\n");
  await assert.rejects(() => parse(source), /DTEND is exclusive/u);
});

test("recurring, tentative, canceled, missing-UID, and undated events cannot be proposed", async () => {
  const recurring = (await parse(eventText({ recurrence: "RRULE:FREQ=WEEKLY" })))[0];
  const tentative = (await parse(eventText({ status: "TENTATIVE" })))[0];
  const canceled = (await parse(eventText({ status: "CANCELLED" })))[0];
  const missingUID = (await parse(eventText({ uid: "" })))[0];
  const undated = (await parse(eventText({ start: "" })))[0];
  assert.equal(recurring.eligibleForPlan, false);
  assert.match(recurring.planEligibilityReason, /recurring/iu);
  assert.equal(tentative.eligibleForPlan, false);
  assert.equal(canceled.status, "cancelled");
  assert.equal(canceled.eligibleForPlan, false);
  assert.equal(missingUID.eligibleForPlan, false);
  assert.equal(undated.eligibleForPlan, false);
});

test("duplicate UIDs are marked ambiguous within a file and across loaded files", async () => {
  const body = (text) => text.match(/BEGIN:VEVENT\r\n([\s\S]*?)\r\nEND:VEVENT/u)[1];
  const duplicateText = ["BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT", body(eventText()), "END:VEVENT", "BEGIN:VEVENT", body(eventText({ sequence: 2, summary: "Changed pickup" })), "END:VEVENT", "END:VCALENDAR"].join("\r\n");
  const withinFile = await parse(duplicateText);
  assert.equal(withinFile.length, 2);
  assert.ok(withinFile.every((event) => !event.eligibleForPlan));

  const first = fileLike(eventText());
  const second = fileLike(eventText({ sequence: 2, summary: "Changed pickup" }));
  const files = await parseLifePulseCalendarFiles([first], [], digestBytes);
  const appended = await parseLifePulseCalendarFiles([second], files, digestBytes);
  assert.equal(files[0].events[0].uidFingerprint, appended[0].events[0].uidFingerprint);
  let state = proposeCalendarEvent(acceptedSample(), files[0].events[0]);
  state = reconcileCalendarPlanState(state, [...files, ...appended].flatMap((file) => file.events));
  assert.equal(state.draft.calendarItems[0].sourceStatus, "withdrawn");
  assert.match(state.draft.calendarItems[0].withdrawalReason, /More than one/u);
});

test("selected event becomes an isolated proposed calendar item and preserves savings, pickup, tasks, trips, and goals", async () => {
  const [source] = await parse(eventText());
  let state = acceptedSample();
  const before = structuredClone(state.accepted);
  state = proposeCalendarEvent(state, source);
  assert.equal(state.draft.calendarItems.length, 1);
  assert.equal(state.draft.calendarItems[0].sourceDigest, source.sourceDigest);
  assert.equal(state.draft.calendarItems[0].uidFingerprint, source.uidFingerprint);
  assert.match(state.proposalReason, new RegExp(source.sourceDigest, "u"));
  assert.equal(state.accepted.calendarItems?.length ?? 0, 0);
  assert.deepEqual(state.draft.goal, before.goal);
  assert.deepEqual(state.draft.householdTask, before.householdTask);
  assert.deepEqual(state.draft.householdHandoff, before.householdHandoff);
  assert.deepEqual(state.draft.trips, before.trips);
  assert.deepEqual(state.draft.longTermGoals, before.longTermGoals);

  state = acceptScopedPlanChoice(state, { calendarItems: state.draft.calendarItems }, "Owner accepted the selected event.", "2026-11-20T12:01:00.000Z");
  assert.equal(state.accepted.calendarItems[0].sourceDigest, source.sourceDigest);
  assert.deepEqual(state.accepted.goal, before.goal);
  assert.deepEqual(state.accepted.householdTask, before.householdTask);
  assert.deepEqual(state.accepted.householdHandoff, before.householdHandoff);
  assert.deepEqual(state.accepted.trips, before.trips);
  assert.deepEqual(state.accepted.longTermGoals, before.longTermGoals);
  const agenda = planningAgendaForHorizon(state.draft, "today", "2026-11-21");
  assert.ok(agenda.planningItems.some((item) => item.id === `calendar:${source.uidFingerprint}`));
});

test("accepted personal-plan time shows its pickup and shift conflict and a feasible alternative in Today and Week", async () => {
  const [source] = await parse(eventText({
    uid: "synthetic-meeting@example.test",
    start: "20261123T140000",
    end: "20261123T153000",
    summary: "Synthetic project sync",
    location: "Home workspace",
  }));
  const original = acceptedSample();
  const originalTask = structuredClone(original.accepted.householdTask);
  const originalGoal = structuredClone(original.accepted.goal);
  const proposed = proposeCalendarEventSchedule(original, source, "2026-11-23", "15:00");
  const item = proposed.draft.calendarItems[0];
  assert.equal(item.date, "2026-11-23");
  assert.equal(item.time, "14:00");
  assert.equal(item.scheduledDate, "2026-11-23");
  assert.equal(item.scheduledTime, "15:00");
  assert.equal(proposed.accepted.calendarItems?.length ?? 0, 0);

  const assessment = assessCalendarSchedule(proposed.draft, item.scheduledDate, item.scheduledTime, item.durationMinutes);
  assert.ok(assessment.affectedCommitments.some((entry) => entry.includes("Afternoon shift")));
  assert.ok(assessment.affectedCommitments.some((entry) => entry.includes("School pickup")));
  assert.equal(assessment.alternativeTime, "16:15");

  const accepted = acceptScopedPlanChoice(proposed, { calendarItems: proposed.draft.calendarItems }, "Owner accepted the local personal-plan time; the source event was unchanged.");
  const today = planningAgendaForHorizon(accepted.draft, "today", "2026-11-23");
  const week = planningAgendaForHorizon(accepted.draft, "week", "2026-11-23");
  assert.ok(today.planningItems.some((entry) => entry.id === `calendar:${source.uidFingerprint}` && entry.date === "2026-11-23" && entry.time === "15:00"));
  assert.ok(week.planningItems.some((entry) => entry.id === `calendar:${source.uidFingerprint}` && entry.date === "2026-11-23" && entry.time === "15:00"));
  assert.deepEqual(accepted.accepted.householdTask, originalTask);
  assert.deepEqual(accepted.accepted.goal, originalGoal);
  assert.equal(accepted.accepted.calendarItems[0].time, "14:00");
  assert.equal(accepted.accepted.calendarItems[0].scheduledTime, "15:00");
});

test("the accepted calendar schedule and projected source can reopen across apps in the same tab session", async () => {
  const [event] = await parse(eventText({ uid: "session-meeting@example.test", start: "20261123T140000", end: "20261123T153000", summary: "Synthetic project sync" }));
  const source = {
    id: event.id,
    uidFingerprint: event.uidFingerprint,
    sourceDigest: event.sourceDigest,
    sequence: event.sequence,
    status: event.status,
    recurring: event.recurring,
    startDate: event.startDate,
    startTime: event.startTime,
    timeZone: event.timeZone,
    title: event.title,
    location: event.location,
    durationMinutes: event.durationMinutes,
    sourceStartsAt: event.startsAt,
    sourceEndsAt: event.endsAt,
    eligibleForPlan: event.eligibleForPlan,
    planEligibilityReason: event.planEligibilityReason,
  };
  let state = proposeCalendarEventSchedule(acceptedSample(), source, "2026-11-23", "15:00");
  state = acceptScopedPlanChoice(state, { calendarItems: state.draft.calendarItems }, "Accepted in the synthetic session.");
  const values = new Map();
  const storage = { getItem: (key) => values.get(key) ?? null, setItem: (key, value) => values.set(key, value) };
  const snapshot = { version: 1, sources: [source], draftItems: state.draft.calendarItems, acceptedItems: state.accepted.calendarItems };
  assert.equal(writeLocalCalendarSessionSnapshot(snapshot, storage), true);
  assert.equal(values.has(LOCAL_CALENDAR_SESSION_KEY), true);
  const reopened = readLocalCalendarSessionSnapshot(storage);
  assert.equal(reopened.error, "");
  assert.equal(reopened.snapshot.sources[0].sourceStartsAt, "2026-11-23 14:00 America/New_York");
  assert.equal(reopened.snapshot.acceptedItems[0].time, "14:00");
  assert.equal(reopened.snapshot.acceptedItems[0].scheduledTime, "15:00");
  assert.doesNotMatch(values.get(LOCAL_CALENDAR_SESSION_KEY), /session-meeting@example\.test/u);
});

test("a first owner plan cannot accept an empty or withdrawn-only calendar selection", async () => {
  const [source] = await parse(eventText());
  const initial = initialTodayPlanningState();
  initial.draft.origin = "owner-entered";
  initial.accepted = null;
  const emptyChoice = acceptScopedPlanChoice(initial, { calendarItems: [] }, "No event was reviewed.");
  assert.equal(emptyChoice, initial);

  let proposed = proposeCalendarEvent(initial, source);
  const withdrawnOnly = proposed.draft.calendarItems.map((item) => ({
    ...item,
    sourceStatus: "withdrawn",
    withdrawalReason: "The source is stale.",
  }));
  assert.equal(acceptScopedPlanChoice(proposed, { calendarItems: withdrawnOnly }, "Accept withdrawal."), proposed);

  proposed = acceptScopedPlanChoice(proposed, { calendarItems: proposed.draft.calendarItems }, "Accept current event.");
  assert.equal(proposed.accepted?.calendarItems?.[0]?.sourceStatus, "current");
});

test("higher sequence proposes an update; cancellation or disappearance withdraws it without changing accepted plan", async () => {
  const [sourceV1] = await parse(eventText({ start: "20261116T161500", end: "20261116T164500" }));
  let state = acceptScopedPlanChoice(acceptedSample(), { calendarItems: [] }, "No calendar changes.");
  const independentlyAuthoredTask = { id: "independent-same-title-task", title: "School pickup", date: "2026-11-16", done: false };
  const withIndependentTask = (plan) => ({
    ...plan,
    householdTask: independentlyAuthoredTask,
    householdTasks: [independentlyAuthoredTask],
  });
  state = {
    ...state,
    draft: withIndependentTask(state.draft),
    accepted: state.accepted ? withIndependentTask(state.accepted) : null,
  };
  state = proposeCalendarEvent(state, sourceV1);
  state = acceptScopedPlanChoice(state, { calendarItems: state.draft.calendarItems }, "Owner accepted pickup.");
  const acceptedBefore = structuredClone(state.accepted);

  const [sourceV2] = await parse(eventText({ sequence: 2, start: "20261116T163000", end: "20261116T170000", summary: "School pickup moved" }));
  state = reconcileCalendarPlanState(state, [sourceV2]);
  assert.equal(state.draft.calendarItems[0].sequence, 2);
  assert.equal(state.draft.calendarItems[0].time, "16:30");
  for (const horizon of ["today", "week"]) {
    const agenda = planningAgendaForHorizon(state.draft, horizon, "2026-11-16");
    assert.ok(agenda.planningItems.some((item) => item.id.startsWith("calendar:") && item.date === "2026-11-16" && item.time === "16:30"),
      `${horizon} reflects the changed source revision in the current proposal`);
  }
  assert.equal(state.accepted.calendarItems[0].sequence, 1);
  assert.equal(state.accepted.calendarItems[0].time, "16:15");
  assert.match(state.proposalReason, /changed/u);
  assert.deepEqual(state.draft.goal, acceptedBefore.goal);
  assert.deepEqual(state.draft.householdTask, acceptedBefore.householdTask);

  const [canceled] = await parse(eventText({ sequence: 3, status: "CANCELLED", start: "20261116T163000", end: "20261116T170000" }));
  state = reconcileCalendarPlanState(state, [canceled]);
  assert.equal(state.draft.calendarItems[0].sourceStatus, "withdrawn");
  assert.match(state.draft.calendarItems[0].withdrawalReason, /canceled/u);
  assert.equal(state.accepted.calendarItems[0].sourceStatus, "current");
  for (const horizon of ["today", "week"]) {
    assert.equal(planningAgendaForHorizon(state.draft, horizon, "2026-11-16").planningItems.some((item) => item.id.startsWith("calendar:")), false,
      `${horizon} excludes the cancelled item before owner acceptance`);
  }

  state = reconcileCalendarPlanState(state, []);
  assert.equal(state.draft.calendarItems[0].sourceStatus, "withdrawn");
  assert.equal(state.accepted.calendarItems[0].sourceStatus, "current");
  assert.deepEqual(householdTasksFor(state.draft), [independentlyAuthoredTask],
    "a missing local source withdraws its calendar item without guessing away an independently authored same-title household task");
  for (const horizon of ["today", "week"]) {
    const agenda = planningAgendaForHorizon(state.draft, horizon, "2026-11-16");
    const sameTitleEntries = agenda.planningItems.filter((item) => item.title === "School pickup");
    assert.ok(sameTitleEntries.some((item) => item.id === "household-task:independent-same-title-task"),
      `${horizon} retains the independently authored same-title task while the event citation is withdrawn`);
    assert.equal(sameTitleEntries.some((item) => item.id.startsWith("calendar:")), false,
      `${horizon} does not turn the withdrawn calendar event back into an attendance suggestion`);
  }
});

test("an omitted Google Calendar row preserves its prior plan citation until a keyed cancellation arrives", async () => {
  const [parsed] = await parse(eventText());
  const source = { ...parsed, sourceProvider: "google_calendar" };
  let state = proposeCalendarEvent(acceptedSample(), source);
  const item = state.draft.calendarItems[0];
  assert.equal(item.sourceProvider, "google_calendar");

  const afterPartialOrFailedPage = reconcileCalendarPlanState(state, []);
  assert.equal(afterPartialOrFailedPage.draft.calendarItems[0].sourceStatus, "current");
  assert.equal(afterPartialOrFailedPage.draft.calendarItems[0].sourceDigest, item.sourceDigest);

  const [canceled] = await parse(eventText({ status: "CANCELLED" }));
  state = reconcileCalendarPlanState(state, [{ ...canceled, sourceProvider: "google_calendar" }]);
  assert.equal(state.draft.calendarItems[0].sourceStatus, "withdrawn");
  assert.match(state.draft.calendarItems[0].withdrawalReason, /canceled/u);
});

test("same-sequence edits and older sources withdraw the proposal as ambiguous or stale", async () => {
  const [sourceV2] = await parse(eventText({ sequence: 2 }));
  let state = proposeCalendarEvent(acceptedSample(), sourceV2);
  const [ambiguous] = await parse(eventText({ sequence: 2, start: "20261121T170000" }));
  state = reconcileCalendarPlanState(state, [ambiguous]);
  assert.equal(state.draft.calendarItems[0].sourceStatus, "withdrawn");
  assert.match(state.draft.calendarItems[0].withdrawalReason, /ambiguous/u);

  state = proposeCalendarEvent(state, sourceV2);
  const [older] = await parse(eventText({ sequence: 1 }));
  state = reconcileCalendarPlanState(state, [older]);
  assert.equal(state.draft.calendarItems[0].sourceStatus, "withdrawn");
  assert.match(state.draft.calendarItems[0].withdrawalReason, /stale/u);
});

test("a changed file fingerprint with unchanged event data creates a reviewable citation update", async () => {
  const [source] = await parse(eventText());
  const state = proposeCalendarEvent(acceptedSample(), source);
  const refreshed = { ...source, sourceDigest: digest("replacement calendar with same event") };
  const next = reconcileCalendarPlanState(state, [refreshed]);
  assert.notEqual(next.draft.calendarItems[0].sourceDigest, source.sourceDigest);
  assert.equal(next.draft.calendarItems[0].time, source.startTime);
  assert.match(next.proposalReason, /source changed/u);
});
