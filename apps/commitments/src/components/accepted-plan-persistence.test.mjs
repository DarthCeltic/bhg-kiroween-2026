import assert from "node:assert/strict";
import test from "node:test";
import {
  DEFAULT_TODAY_PLAN,
  acceptPlan,
  clone,
  initialTodayPlanningState,
  recordManualProgress,
} from "../../../shared/today-planning-partner.ts";
import {
  acceptedPlanFromPayload,
  captureAcceptedPlanSessionBaseline,
  clearProtectedAcceptedPlanFromPlanningState,
  forgetProtectedAcceptedPlan,
  isAcceptedPlanPayload,
  isAcceptedPlanProposalPayload,
  isAcceptedPlanProposalWriteResult,
  isAcceptedPlanSourceOptions,
  isAcceptedPlanSnapshot,
  mergeAcceptedPlanProposalSnapshot,
  mergeAcceptedPlanSnapshot,
  readProtectedAcceptedPlan,
  readProtectedAcceptedPlanSourceOptions,
  toAcceptedPlanPayload,
  writeProtectedAcceptedPlan,
  writeProtectedAcceptedPlanProposal,
} from "../../../shared/accepted-plan-persistence.ts";

function syntheticOwnerPlan() {
  const plan = clone(DEFAULT_TODAY_PLAN);
  plan.origin = "owner-entered";
  plan.workDate = "2026-11-16";
  plan.goal = {
    name: "Synthetic reserve", targetCents: 120000, savedCents: 10000, dueDate: "2027-05-01", cadenceDays: 14,
    payPeriods: [{ id: "synthetic-pay-1", date: "2026-11-20", netPayCents: 240000, protectedBillsCents: 110000, protectedEssentialsCents: 50000, cushionCents: 10000 }],
    selectedSchedule: "reserve-first",
  };
  plan.trips = plan.trips.slice(0, 1).map((trip) => ({ ...trip, id: "synthetic-trip-1", title: "Synthetic visit" }));
  plan.longTermGoals = plan.longTermGoals.slice(0, 1).map((goal) => ({ ...goal, id: "synthetic-goal-1", title: "Synthetic training goal" }));
  return plan;
}

function response(value, status = 200) {
  return { ok: status >= 200 && status < 300, status, json: async () => value, clone() { return this; } };
}

test("accepted plan projection round trips savings, trip, goal, progress, and decisions", () => {
  const plan = syntheticOwnerPlan();
  let state = { ...initialTodayPlanningState(), draft: plan };
  state = acceptPlan(state, "2026-11-15T12:00:00Z");
  const progress = recordManualProgress(state, { eventID: "synthetic-progress-1", amountCents: 500, date: "2026-11-15", source: "owner-entered" }, "2026-11-15T12:10:00Z");
  const payload = toAcceptedPlanPayload(progress.state.accepted, progress.state.progressEvents, progress.state.decisions);
  assert.ok(payload);
  assert.equal(isAcceptedPlanPayload(payload), true);
  assert.equal(payload.plan_id, "today-plan");
  assert.equal(payload.goal.selected_schedule, "reserve-first");
  assert.equal(payload.trips[0].flight.planned_departure_date, plan.trips[0].flight.plannedDepartureDate);
  assert.equal(payload.long_term_goals[0].milestones[0].prerequisite_id, plan.longTermGoals[0].milestones[0].prerequisiteId);
  assert.equal(payload.progress_events[0].event_id, "synthetic-progress-1");
  assert.equal(payload.decisions[0].note, "Owner reviewed a planning decision.");

  const restored = acceptedPlanFromPayload(DEFAULT_TODAY_PLAN, payload);
  assert.deepEqual(restored.goal, progress.state.accepted.goal);
  assert.deepEqual(restored.trips, progress.state.accepted.trips);
  assert.deepEqual(restored.longTermGoals, progress.state.accepted.longTermGoals);
});

test("accepted plan source citations round trip and require exact assertion versions", () => {
  const plan = syntheticOwnerPlan();
  plan.sourceRefs = [{
    sourceID: "synthetic-source-001", version: 1, sha256: "a".repeat(64), spanID: "synthetic-span-001",
    assertionID: "synthetic-assertion-001", assertionVersion: 2,
  }];
  const payload = toAcceptedPlanPayload(plan);
  assert.ok(payload);
  assert.equal(isAcceptedPlanPayload(payload), true);
  assert.deepEqual(payload.source_refs, [{
    source_id: "synthetic-source-001", version: 1, sha256: "a".repeat(64), span_id: "synthetic-span-001",
    assertion_id: "synthetic-assertion-001", assertion_version: 2,
  }]);
  assert.deepEqual(acceptedPlanFromPayload(DEFAULT_TODAY_PLAN, payload).sourceRefs, plan.sourceRefs);

  const missingAssertionVersion = structuredClone(payload);
  delete missingAssertionVersion.source_refs[0].assertion_version;
  assert.equal(isAcceptedPlanPayload(missingAssertionVersion), false);
  const versionWithoutAssertion = structuredClone(payload);
  delete versionWithoutAssertion.source_refs[0].assertion_id;
  assert.equal(isAcceptedPlanPayload(versionWithoutAssertion), false);
});

test("accepted-plan source options accept only bounded synthetic evidence and use the owner session", async () => {
  const sourceOptions = {
    data_boundary: "synthetic-only-unqualified",
    sources: [{
      source_id: "synthetic-source-001", version: 1, filename: "sample.txt", sha256: "a".repeat(64), byte_length: 34,
      passages: [{ assertion_id: "assertion-001", assertion_version: 2, span_id: "span-001", quote: "Sample passage.", predicate: "goal", value: "example" }],
    }],
  };
  assert.equal(isAcceptedPlanSourceOptions(sourceOptions), true);
  assert.equal(isAcceptedPlanSourceOptions({ ...sourceOptions, data_boundary: "owner-data" }), false);
  assert.equal(isAcceptedPlanSourceOptions({ ...sourceOptions, sources: Array.from({ length: 101 }, () => sourceOptions.sources[0]) }), false);

  let request;
  const result = await readProtectedAcceptedPlanSourceOptions(async (url, init) => {
    request = { url, init };
    return response(sourceOptions);
  });
  assert.equal(request.url, "/api/v1/accepted-plan/source-options");
  assert.equal(request.init.method, "GET");
  assert.equal(request.init.cache, "no-store");
  assert.equal(request.init.credentials, "same-origin");
  assert.deepEqual(result, sourceOptions);
});

test("synthetic or unaccepted examples cannot be written as accepted plans", () => {
  const plan = syntheticOwnerPlan();
  assert.equal(toAcceptedPlanPayload({ ...plan, origin: "synthetic-example" }), null);
  assert.equal(toAcceptedPlanPayload({ ...plan, origin: "empty" }), null);
  assert.equal(toAcceptedPlanPayload(null), null);
});

test("accepted trips allow unconfirmed blank zones but reject invalid or falsely confirmed zones", () => {
  const payload = toAcceptedPlanPayload(syntheticOwnerPlan());
  assert.ok(payload);
  const trip = payload.trips[0];
  trip.origin_time_zone = "";
  trip.origin_time_zone_confirmed = false;
  trip.destination_time_zone = "";
  trip.destination_time_zone_confirmed = false;
  assert.equal(isAcceptedPlanPayload(payload), true);

  trip.origin_time_zone = "Not/A-Time-Zone";
  assert.equal(isAcceptedPlanPayload(payload), false);
  trip.origin_time_zone = "";
  trip.origin_time_zone_confirmed = true;
  assert.equal(isAcceptedPlanPayload(payload), false);
});

test("protected session baseline scrubs accepted fields, progress, and free-form decision notes", () => {
  const plan = syntheticOwnerPlan();
  const state = acceptPlan({ ...initialTodayPlanningState(), draft: plan }, "2026-11-15T12:00:00Z");
  state.decisions.push({ at: "2026-11-15T12:01:00Z", action: "accepted", note: "Synthetic trip at 10:30 with private details." });
  state.progressEvents.push({ eventID: "synthetic-progress-2", amountCents: 500, date: "2026-11-15", source: "owner-entered" });
  const baseline = captureAcceptedPlanSessionBaseline(state);
  const safe = clearProtectedAcceptedPlanFromPlanningState(state, baseline);
  assert.equal(safe.accepted.goal.targetCents, 0);
  assert.deepEqual(safe.accepted.trips, []);
  assert.deepEqual(safe.accepted.longTermGoals, []);
  assert.deepEqual(safe.progressEvents, []);
  assert.ok(safe.decisions.every((decision) => decision.note === "Owner reviewed a planning decision."));
  assert.doesNotMatch(JSON.stringify(safe), /Synthetic trip at 10:30|Synthetic visit/u);
});

test("accepted plan snapshots reject malformed history and merge the current revision", () => {
  const payload = toAcceptedPlanPayload(syntheticOwnerPlan());
  assert.ok(payload);
  const snapshot = {
    owner_binding: `owner:${"a".repeat(64)}`, store_id: `pp-${"b".repeat(32)}`, store_revision: 3,
    plan_store_revision: 1, plan_revision: 1, digest: "c".repeat(64), current: payload,
    history: [{ plan_revision: 1, store_revision: 1, recorded_at: "2026-11-15T12:00:00Z", digest: "c".repeat(64), plan: payload }],
  };
  assert.equal(isAcceptedPlanSnapshot(snapshot), true);
  const merged = mergeAcceptedPlanSnapshot(initialTodayPlanningState(), snapshot);
  assert.ok(merged?.accepted);
  assert.equal(merged.accepted.goal.name, "Synthetic reserve");
  assert.equal(merged.draft.trips[0].title, "Synthetic visit");
  assert.equal(isAcceptedPlanSnapshot({ ...snapshot, plan_revision: 2 }), false);
});

test("protected proposal is separate from accepted history and reopens as an unaccepted draft", () => {
  const plan = toAcceptedPlanPayload(syntheticOwnerPlan());
  assert.ok(plan);
  const proposal = { schema_version: 1, plan_id: plan.plan_id, base_plan_revision: 0, reason: "Review the synthetic plan.", plan };
  assert.equal(isAcceptedPlanProposalPayload(proposal), true);
  const snapshot = {
    owner_binding: `owner:${"a".repeat(64)}`, store_id: `pp-${"b".repeat(32)}`, store_revision: 1,
    plan_store_revision: 0, plan_revision: 0, history: [],
    proposal: {
      status: "draft", proposal_revision: 1, store_revision: 1, base_plan_revision: 0,
      recorded_at: "2026-11-15T12:00:00Z", digest: "c".repeat(64), proposal,
    },
  };
  assert.equal(isAcceptedPlanSnapshot(snapshot), true);
  assert.equal(isAcceptedPlanSnapshot({ ...snapshot, proposal: { ...snapshot.proposal, status: "proposed" } }), false);
  const reopened = mergeAcceptedPlanProposalSnapshot(initialTodayPlanningState(), snapshot);
  assert.ok(reopened);
  assert.equal(reopened.accepted, null);
  assert.equal(reopened.draft.goal.name, "Synthetic reserve");
  assert.equal(reopened.proposalReason, proposal.reason);
});

test("accepted plan API uses no-store owner-session endpoints and checks readback", async () => {
  const payload = toAcceptedPlanPayload(syntheticOwnerPlan());
  assert.ok(payload);
  const expected = {
    owner_binding: `owner:${"a".repeat(64)}`, store_id: `pp-${"b".repeat(32)}`, store_revision: 0,
    plan_store_revision: 0, plan_revision: 0, history: [],
  };
  let request;
  const read = await readProtectedAcceptedPlan(async (url, init) => {
    request = { url, init };
    return response(expected);
  });
  assert.equal(read.store_id, expected.store_id);
  assert.equal(request.url, "/api/v1/accepted-plan");
  assert.equal(request.init.cache, "no-store");
  assert.equal(request.init.credentials, "same-origin");

  const digest = "d".repeat(64);
  const recordedAt = "2026-11-15T12:00:00Z";
  const saved = {
    snapshot: {
      ...expected, store_revision: 1, plan_store_revision: 1, plan_revision: 1, digest, current: payload,
      history: [{ plan_revision: 1, store_revision: 1, recorded_at: recordedAt, digest, plan: payload }],
    },
    receipt: { owner_binding: expected.owner_binding, store_id: expected.store_id, plan_id: payload.plan_id, committed_store_revision: 1, plan_revision: 1, digest, recorded_at: recordedAt },
  };
  const result = await writeProtectedAcceptedPlan(payload, expected, async (_url, init) => {
    request = init;
    return response(saved);
  });
  assert.equal(result.snapshot.plan_revision, 1);
  assert.equal(request.cache, "no-store");
  const sent = JSON.parse(request.body);
  assert.equal(sent.plan.source_refs.length, 0);
  assert.equal(sent.plan.plan_id, "today-plan");
});

test("protected proposal API uses revision-bound owner-session writes and checks readback", async () => {
  const plan = toAcceptedPlanPayload(syntheticOwnerPlan());
  assert.ok(plan);
  const expected = {
    owner_binding: `owner:${"a".repeat(64)}`, store_id: `pp-${"b".repeat(32)}`, store_revision: 0,
    plan_store_revision: 0, plan_revision: 0, history: [],
  };
  const proposal = { schema_version: 1, plan_id: plan.plan_id, base_plan_revision: 0, reason: "Review the synthetic plan.", plan };
  const digest = "e".repeat(64);
  const recordedAt = "2026-11-15T12:30:00Z";
  const saved = {
    snapshot: {
      ...expected, store_revision: 1,
      proposal: { status: "draft", proposal_revision: 1, store_revision: 1, base_plan_revision: 0, recorded_at: recordedAt, digest, proposal },
    },
    receipt: {
      owner_binding: expected.owner_binding, store_id: expected.store_id, plan_id: plan.plan_id,
      committed_store_revision: 1, plan_revision: 0, proposal_revision: 1, base_plan_revision: 0, digest, recorded_at: recordedAt,
    },
  };
  let request;
  const result = await writeProtectedAcceptedPlanProposal(proposal, expected, async (url, init) => {
    request = { url, init };
    return response(saved);
  });
  assert.equal(request.url, "/api/v1/accepted-plan/proposal");
  assert.equal(request.init.method, "PUT");
  assert.equal(request.init.cache, "no-store");
  assert.equal(request.init.credentials, "same-origin");
  assert.equal(isAcceptedPlanProposalWriteResult(saved, proposal, expected), true);
  assert.equal(result.snapshot.proposal.proposal_revision, 1);
  assert.equal(JSON.parse(request.init.body).expected_proposal_revision, 0);
  assert.equal(isAcceptedPlanProposalWriteResult({ ...saved, receipt: { ...saved.receipt, committed_store_revision: 2 } }, proposal, expected), false);
});

test("protected proposal can be removed even when no accepted revision exists", async () => {
  const plan = toAcceptedPlanPayload(syntheticOwnerPlan());
  assert.ok(plan);
  const expected = {
    owner_binding: `owner:${"a".repeat(64)}`, store_id: `pp-${"b".repeat(32)}`, store_revision: 1,
    plan_store_revision: 0, plan_revision: 0, history: [],
    proposal: { status: "draft", proposal_revision: 1, store_revision: 1, base_plan_revision: 0, recorded_at: "2026-11-15T12:00:00Z", digest: "c".repeat(64),
      proposal: { schema_version: 1, plan_id: plan.plan_id, base_plan_revision: 0, reason: "Synthetic draft.", plan } },
  };
  let request;
  const removed = await forgetProtectedAcceptedPlan(expected, async (url, init) => {
    request = { url, init };
    return response({
      owner_binding: expected.owner_binding, store_id: expected.store_id, plan_id: plan.plan_id, store_revision: 2,
      removed_revisions: 0, removed_proposal: true, removed_from_current_store: true, backups_inspected: false, complete: false,
    });
  });
  assert.equal(request.url, "/api/v1/accepted-plan/forget");
  assert.equal(JSON.parse(request.init.body).plan_id, plan.plan_id);
  assert.equal(removed.removed_proposal, true);
});
