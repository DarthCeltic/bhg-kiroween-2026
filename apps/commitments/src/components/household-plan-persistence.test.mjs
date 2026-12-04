import assert from "node:assert/strict";
import test from "node:test";
import {
  DEFAULT_TODAY_PLAN,
  acceptPlan,
  clone,
  initialTodayPlanningState,
  readTodayPlanningState,
  TODAY_PLAN_STORAGE_KEY,
  undoAcceptedPlan,
  writeTodayPlanningState,
  withHouseholdTasks,
} from "../../../shared/today-planning-partner.ts";
import {
  HouseholdPlanApiError,
  captureHouseholdPlanSessionBaseline,
  clearProtectedHouseholdFromPlanningState,
  isVerifiedOwnerSessionStatus,
  isHouseholdPlanWriteResult,
  mergeHouseholdPlan,
  readProtectedHouseholdPlan,
  toHouseholdPlanPayload,
  verifyProtectedOwnerSession,
  writeProtectedHouseholdPlan,
} from "../../../shared/household-plan-persistence.ts";

function ownerPlan() {
  const plan = clone(DEFAULT_TODAY_PLAN);
  plan.origin = "owner-entered";
  plan.workDate = "2026-11-22";
  Object.assign(plan, withHouseholdTasks(plan, [
    { id: "household-recycling", title: "Set out recycling", date: "2026-11-22", done: false },
    { id: "household-school-form", title: "Return school form", date: "2026-11-23", done: false },
  ]));
  plan.weeklyShift = { title: "Desk duty", startTime: "13:00", endTime: "15:10", endNextDay: false, source: "owner-entered" };
  plan.householdHandoff = {
    title: "Pickup", time: "15:49", nextDay: false, place: "Copper Hall east door", travelMinutes: 17,
    source: "owner-entered", status: "open", responsibility: "other-adult-confirmed",
    confirmedForDate: "2026-11-22", lastDecision: "Owner recorded the other adult's agreement",
    lastDecisionAt: "2026-11-15T18:30:00.000Z",
  };
  return plan;
}

function emptySnapshot() {
  return {
    owner_binding: `owner:${"a".repeat(64)}`,
    store_id: `pp-${"b".repeat(32)}`,
    store_revision: 0,
    plan_store_revision: 0,
    plan_revision: 0,
  };
}

function blankOwnerPlan() {
  const plan = clone(DEFAULT_TODAY_PLAN);
  plan.origin = "owner-entered";
  plan.workDate = "2026-11-22";
  plan.householdTask = { title: "", date: "2026-11-22", done: false };
  plan.householdTasks = [];
  plan.weeklyShift = { title: "", startTime: "", endTime: "", endNextDay: false, source: "not-set" };
  plan.householdHandoff = {
    title: "", time: "", nextDay: false, place: "", travelMinutes: 15, source: "not-set", status: "open",
    responsibility: "owner", confirmedForDate: null, lastDecision: "No handoff decision recorded", lastDecisionAt: null,
  };
  return plan;
}

function response(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

test("household save maps only owner household fields and refuses the synthetic preview", () => {
  const plan = ownerPlan();
  const payload = toHouseholdPlanPayload(plan);
  assert.equal(payload?.work_date, "2026-11-22");
  assert.equal(payload?.weekly_shift.title, "Desk duty");
  assert.equal(payload?.household_handoff.responsibility, "other-adult-confirmed");
  assert.equal(payload?.household_handoff.status, "open");
  assert.deepEqual(payload?.household_tasks?.map(({ id, title, date }) => [id, title, date]), [
    ["household-recycling", "Set out recycling", "2026-11-22"],
    ["household-school-form", "Return school form", "2026-11-23"],
  ]);
  assert.equal("trips" in (payload ?? {}), false);
  assert.equal("goal" in (payload ?? {}), false);
  assert.equal(toHouseholdPlanPayload(clone(DEFAULT_TODAY_PLAN)), null);
});

test("reopen merges the typed household record and preserves broader planning values", () => {
  const local = ownerPlan();
  const stored = toHouseholdPlanPayload(local);
  assert.ok(stored);
  stored.household_task.title = "Stored recycling";
  stored.household_tasks[0].title = "Stored recycling";
  stored.household_tasks[1].title = "Stored school form";
  stored.weekly_shift.end_time = "15:20";
  local.goal.savedCents = 12345;
  local.trips[0].title = "Local trip remains";
  local.workAppointment.title = "Local appointment remains";

  const reopened = mergeHouseholdPlan(local, stored);
  assert.deepEqual(reopened.householdTasks.map(({ id, title }) => [id, title]), [
    ["household-recycling", "Stored recycling"],
    ["household-school-form", "Stored school form"],
  ]);
  assert.equal(reopened.householdTask.title, "Stored recycling");
  assert.equal(reopened.weeklyShift.endTime, "15:20");
  assert.equal(reopened.goal.savedCents, 12345);
  assert.equal(reopened.trips[0].title, "Local trip remains");
  assert.equal(reopened.workAppointment.title, "Local appointment remains");

  const blank = { ...local, origin: "empty" };
  assert.equal(mergeHouseholdPlan(blank, stored).origin, "owner-entered");
});

test("protected pickup details stay out of tab storage and a fresh locked view", () => {
  const marker = "MARKER-Copper-Hall-83F2";
  const baselineState = { ...initialTodayPlanningState(), draft: blankOwnerPlan() };
  const stored = toHouseholdPlanPayload(ownerPlan());
  assert.ok(stored);
  stored.household_handoff.place = marker;
  const reopened = mergeHouseholdPlan(baselineState.draft, stored);
  const protectedState = { ...baselineState, draft: reopened, accepted: reopened, previousAccepted: [reopened] };
  const baseline = captureHouseholdPlanSessionBaseline(baselineState);

  const afterAccept = clearProtectedHouseholdFromPlanningState(acceptPlan(protectedState), baseline);
  const afterUndo = clearProtectedHouseholdFromPlanningState(undoAcceptedPlan(protectedState), baseline);
  assert.doesNotMatch(JSON.stringify(afterAccept), new RegExp(marker));
  assert.doesNotMatch(JSON.stringify(afterUndo), new RegExp(marker));

  const lockedState = clearProtectedHouseholdFromPlanningState(protectedState, baseline);
  const records = new Map();
  const storage = { getItem: (key) => records.get(key) ?? null, setItem: (key, value) => records.set(key, value) };
  assert.equal(writeTodayPlanningState(lockedState, storage), true);
  assert.doesNotMatch(records.get(TODAY_PLAN_STORAGE_KEY), new RegExp(marker));
  const freshLockedView = readTodayPlanningState(storage);
  assert.ok(freshLockedView.state);
  assert.equal(freshLockedView.state.draft.householdHandoff.place, "");
  assert.doesNotMatch(JSON.stringify(freshLockedView.state), new RegExp(marker));
});

test("ending a protected session preserves prior savings decisions and redacts newly recorded household details", () => {
  const state = {
    ...initialTodayPlanningState(),
    decisions: [{ at: "2026-11-15T18:00:00.000Z", action: "accepted", note: "Owner selected the reserve-first savings schedule." }],
  };
  const baseline = captureHouseholdPlanSessionBaseline(state);
  const afterProtectedDecision = {
    ...state,
    decisions: [...state.decisions, { at: "2026-11-15T18:10:00.000Z", action: "accepted", note: "Pickup confirmed for 16:10 at Copper Hall east door." }],
  };

  const safe = clearProtectedHouseholdFromPlanningState(afterProtectedDecision, baseline);
  assert.equal(safe.decisions[0].note, "Owner selected the reserve-first savings schedule.");
  assert.equal(safe.decisions[1].note, "Protected household details were removed from the tab-session copy.");
  assert.doesNotMatch(JSON.stringify(safe.decisions), /16:10|Copper Hall/u);
});

test("protected household save uses same-origin GET and PUT and accepts only a matching receipt", async () => {
  const plan = toHouseholdPlanPayload(ownerPlan());
  assert.ok(plan);
  const before = emptySnapshot();
  const digest = "c".repeat(64);
  const after = {
    ...before,
    store_revision: 1,
    plan_store_revision: 1,
    plan_revision: 1,
    digest,
    plan,
  };
  const writeResult = {
    snapshot: after,
    receipt: {
      owner_binding: before.owner_binding,
      store_id: before.store_id,
      committed_store_revision: 1,
      plan_revision: 1,
      digest,
    },
  };
  let calls = 0;
  let putBody;
  const fetcher = async (url, init) => {
    calls += 1;
    assert.equal(url, "/api/v1/household-plan");
    assert.equal(init.credentials, "same-origin");
    assert.equal(init.cache, "no-store");
    if (init.method === "GET") return response(before);
    putBody = JSON.parse(init.body);
    return response(writeResult);
  };

  const snapshot = await readProtectedHouseholdPlan(fetcher);
  const written = await writeProtectedHouseholdPlan(plan, snapshot, fetcher);
  assert.equal(calls, 2);
  assert.equal(putBody.expected_store_id, before.store_id);
  assert.equal(putBody.expected_store_revision, 0);
  assert.equal(putBody.expected_plan_revision, 0);
  assert.deepEqual(putBody.plan, plan);
  assert.equal(written.snapshot.plan_revision, 1);
  assert.equal(isHouseholdPlanWriteResult({ ...writeResult, receipt: { ...writeResult.receipt, digest: "d".repeat(64) } }, plan, before), false);
});

test("unqualified and unauthenticated storage failures remain explicit", async () => {
  await assert.rejects(
    () => readProtectedHouseholdPlan(async () => response({ error: "unavailable" }, 503)),
    (error) => error instanceof HouseholdPlanApiError && error.kind === "unavailable",
  );
  await assert.rejects(
    () => readProtectedHouseholdPlan(async () => response({ error: "unauthorized" }, 401)),
    (error) => error instanceof HouseholdPlanApiError && error.kind === "owner-session",
  );
});

test("owner-session status is same-origin, uncached, and expires fail-closed", async () => {
  const now = Date.now();
  assert.equal(isVerifiedOwnerSessionStatus({ verified: true, expires_at: new Date(now + 60_000).toISOString() }, now), true);
  assert.equal(isVerifiedOwnerSessionStatus({ verified: true, expires_at: new Date(now - 60_000).toISOString() }, now), false);
  assert.equal(isVerifiedOwnerSessionStatus({ verified: false }, now), false);
  let request;
  const verified = await verifyProtectedOwnerSession(async (url, init) => {
    request = { url, init };
    return response({ verified: true, expires_at: new Date(Date.now() + 60_000).toISOString() });
  });
  assert.equal(verified, true);
  assert.equal(request.url, "/api/v1/owner-session/status");
  assert.equal(request.init.credentials, "same-origin");
  assert.equal(request.init.cache, "no-store");
});

test("stale revision and owner capability conflicts have different guidance", async () => {
  await assert.rejects(
    () => readProtectedHouseholdPlan(async () => response({ error: "household plan changed; read the current plan before saving" }, 409)),
    (error) => error instanceof HouseholdPlanApiError && error.kind === "conflict" && /plan changed/u.test(error.message),
  );
  await assert.rejects(
    () => readProtectedHouseholdPlan(async () => response({ error: "sensitive owner actions are unavailable until same-user process isolation and OS-backed user verification are qualified" }, 409)),
    (error) => error instanceof HouseholdPlanApiError && error.kind === "capability" && !/plan changed/u.test(error.message),
  );
});
