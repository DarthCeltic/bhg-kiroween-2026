import assert from "node:assert/strict";
import React from "react";
import { after, before, test } from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let resumes;
let judgeCase;
let paperless;
let planning;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  resumes = await vite.ssrLoadModule("/src/HomeProjectResumes.tsx");
  judgeCase = await vite.ssrLoadModule("/../shared/synthetic-judge-case.ts");
  paperless = await vite.ssrLoadModule("/src/SyntheticPaperlessPreview.tsx");
  planning = await vite.ssrLoadModule("/../shared/today-planning-partner.ts");
});

after(async () => { await vite?.close(); });

function fakeStorage() {
  const values = new Map();
  return {
    values,
    getItem(key) { return values.has(key) ? values.get(key) : null; },
    setItem(key, value) { values.set(key, String(value)); },
    removeItem(key) { values.delete(key); },
  };
}

function approvedNorthstar(rateCents) {
  let state = paperless.initialSyntheticPaperlessPreview();
  for (const action of [
    "OPEN_FIXTURE", "REVIEW_V1", "IMPORT_V1", "REVIEW_V2",
    { type: "SET_RATE", rateCents }, "IMPORT_V2", "PREPARE_CORRECTED_DRAFT",
    "APPROVE_CORRECTED_DRAFT", "SHOW_RECEIPT",
  ]) state = paperless.advanceSyntheticPaperlessPreview(state, action);
  return { ...judgeCase.initialSyntheticJudgeCase(), commitments: state };
}

test("a new profile stays empty until existing synthetic decisions are saved", () => {
  const snapshot = resumes.readProjectResumeSnapshot(fakeStorage(), fakeStorage());
  assert.deepEqual(snapshot, { items: [], error: "" });
  const markup = renderToStaticMarkup(React.createElement(resumes.HomeProjectResumesView, {
    snapshot,
    agreementHref: "/commitments/?view=workbench&mode=synthetic-preview",
    onOpenTripPlan() {},
  }));
  assert.match(markup, /No saved synthetic project decisions in this browser profile or tab yet/u);
  assert.match(markup, /Owner and provider data are not shown/u);
  assert.match(markup, /Open trip sample in Plans/u);
  assert.doesNotMatch(markup, /Northstar workshop agreement|New York client meeting/u);
});

test("Home resumes two separate synthetic records and each storage scope remains independent", () => {
  const local = fakeStorage();
  const session = fakeStorage();
  judgeCase.writeSyntheticJudgeCase(approvedNorthstar(8725), local);

  let tripState = planning.acceptPlan(planning.initialTodayPlanningState(), "2026-11-22T12:00:00.000Z");
  const firstAccepted = tripState.accepted;
  const revisedTrip = {
    ...firstAccepted.trips[0],
    flight: { ...firstAccepted.trips[0].flight, plannedDepartureDate: "2027-04-16" },
    funding: { ...firstAccepted.trips[0].funding, fareCents: 57_000 },
  };
  tripState = planning.acceptPlan({
    ...tripState,
    draft: { ...firstAccepted, trips: [revisedTrip] },
    proposalReason: "Changed the departure date and fare after review.",
  }, "2026-11-23T12:00:00.000Z");
  assert.equal(planning.writeTodayPlanningState(tripState, session), true);

  const snapshot = resumes.readProjectResumeSnapshot(local, session);
  assert.equal(snapshot.items.length, 2);
  const [northstar, trip] = snapshot.items;
  assert.equal(northstar.kind, "agreement");
  assert.equal(trip.kind, "trip");
  assert.notEqual(northstar.id, trip.id);
  assert.match(northstar.lastDecision, /Approved/u);
  assert.match(northstar.whatChanged, /USD 100\.00 to USD 87\.25 per hour/u);
  assert.match(northstar.whatChanged, /USD 400\.00 to USD 349\.00/u);
  assert.equal(northstar.citation.uri, "fixture://paperless/paperless-synthetic-contractor-agreement/v2");
  assert.equal(northstar.citation.quote, paperless.buildSyntheticPaperlessV2(8725).quote);
  assert.match(trip.lastDecision, /Changed the departure date and fare after review/u);
  assert.match(trip.whatChanged, /Apr 15, 2027 at 18:00 → Apr 16, 2027 at 18:00/u);
  assert.match(trip.whatChanged, /\$450\.00 → \$570\.00/u);
  assert.equal(trip.storageScope, "Browser-tab sample");

  const markup = renderToStaticMarkup(React.createElement(resumes.HomeProjectResumesView, {
    snapshot,
    agreementHref: "/commitments/?view=workbench&mode=synthetic-preview&case_id=northstar-workshop-001",
    onOpenTripPlan() {},
  }));
  assert.match(markup, /Project decisions/u);
  assert.match(markup, /Resume Northstar review/u);
  assert.match(markup, /Open the recorded passage/u);
  assert.match(markup, /Open trip and goals/u);
  assert.match(markup, /Browser-profile sample/u);
  assert.match(markup, /Browser-tab sample/u);

  local.removeItem(judgeCase.SYNTHETIC_JUDGE_CASE_STORAGE_KEY);
  const afterNorthstarRemoval = resumes.readProjectResumeSnapshot(local, session);
  assert.deepEqual(afterNorthstarRemoval.items.map((item) => item.id), ["synthetic-nyc-meeting-trip"],
    "removing Northstar does not alter the trip decision in tab storage");
  session.removeItem(planning.TODAY_PLAN_STORAGE_KEY);
  judgeCase.writeSyntheticJudgeCase(approvedNorthstar(8725), local);
  const afterTripRemoval = resumes.readProjectResumeSnapshot(local, session);
  assert.deepEqual(afterTripRemoval.items.map((item) => item.id), ["northstar-workshop-001"],
    "removing the trip plan does not alter the Northstar receipt or source");
  assert.equal(afterTripRemoval.items[0].citation.quote, paperless.buildSyntheticPaperlessV2(8725).quote);
});

test("the saved trip card opens Plans at its actual trip funding target", () => {
  const session = fakeStorage();
  let tripState = planning.acceptPlan(planning.initialTodayPlanningState(), "2026-11-22T12:00:00.000Z");
  assert.equal(planning.writeTodayPlanningState(tripState, session), true);
  const snapshot = resumes.readProjectResumeSnapshot(fakeStorage(), session);
  const trip = snapshot.items.find((item) => item.kind === "trip");
  assert.ok(trip);
  let openedTripID = "";
  const tree = resumes.HomeProjectResumesView({
    snapshot,
    agreementHref: "/commitments/",
    onOpenTripPlan: (tripID) => { openedTripID = tripID ?? ""; },
  });
  const button = findElement(tree, (candidate) => candidate.type === "button"
    && candidate.props["aria-label"] === `Open trip and goals for ${trip.title}`);
  assert.ok(button);
  button.props.onClick();
  assert.equal(openedTripID, trip.id);
});

function findElement(node, predicate) {
  if (Array.isArray(node)) return node.map((child) => findElement(child, predicate)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (predicate(node)) return node;
  return findElement(node.props.children, predicate);
}
