import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let component;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  component = await vite.ssrLoadModule("/src/components/TaskContextEgressWorkspace.tsx");
});

after(async () => {
  await vite?.close();
});

function eligibleSession(id) {
  return {
    id,
    agent_id: `agent-${id}`,
    state: "running",
    in_flight_step: 0,
    context_scope: ["wake.reference", "source.content"],
    tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: `grant-${id}`, state: "active",
      context_scope: ["wake.reference", "source.content"],
      tool_scope: ["wake.status.read", "source.content.read"] },
  };
}

function loadSessions(state, requestID, sessions) {
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loading", requestID });
  return component.reduceTaskContextWorkspace(state, { type: "sessions-loaded", requestID, sessions });
}

function reportNoOutstandingReview(state) {
  const session = state.sessions.find((candidate) => candidate.id === state.sessionID);
  assert.ok(session, "the exact selected task must still be mounted for grant-state readback");
  return component.reduceTaskContextWorkspace(state, {
    type: "refresh-block-changed", taskID: session.id, sessionGrantID: session.grant.id, blocked: false,
  });
}

test("overlapping refreshes accept only the latest eligible-session response", () => {
  let state = component.initialTaskContextWorkspaceState();
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loading", requestID: 1 });
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loading", requestID: 2 });

  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loaded", requestID: 2, sessions: [eligibleSession("latest")] });
  assert.deepEqual(state.sessions.map(({ id }) => id), ["latest"]);
  assert.equal(state.loading, false);

  const latestState = state;
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loaded", requestID: 1, sessions: [eligibleSession("stale")] });
  assert.equal(state, latestState, "late success must not replace the latest session list");
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-failed", requestID: 1, error: "stale failure" });
  assert.equal(state, latestState, "late failure must not clear the latest session list");
});

test("a failed refresh immediately clears the old task and exact context choices", () => {
  let state = component.initialTaskContextWorkspaceState("2000-01-01");
  state = loadSessions(state, 1, [eligibleSession("old-task")]);
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: "old-task" });
  state = component.reduceTaskContextWorkspace(state, { type: "effective-date-changed", effectiveDate: "2001-01-01" });
  state = component.reduceTaskContextWorkspace(state, { type: "source-toggled", sourceID: "source-old" });
  state = component.reduceTaskContextWorkspace(state, {
    type: "assertion-toggled", selection: { assertion_id: "assertion-old", assertion_version: 4 },
  });
  assert.equal(component.hasTaskContextSelection(state.sourceIDs, state.assertionSelections), true);

  assert.equal(component.reduceTaskContextWorkspace(state, { type: "sessions-loading", requestID: 2 }), state,
    "refresh cannot unmount a selected task before its child reports whether consent is outstanding");
  state = reportNoOutstandingReview(state);
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loading", requestID: 2 });
  assert.deepEqual(state.sessions, []);
  assert.equal(state.sessionID, "");
  assert.deepEqual(state.sourceIDs, []);
  assert.deepEqual(state.assertionSelections, []);
  assert.notEqual(state.effectiveDate, "2001-01-01");
  assert.equal(component.hasTaskContextSelection(state.sourceIDs, state.assertionSelections), false);

  state = component.reduceTaskContextWorkspace(state, { type: "sessions-failed", requestID: 2, error: "synthetic refresh failure" });
  assert.equal(state.loading, false);
  assert.equal(state.error, "synthetic refresh failure");
  assert.deepEqual(state.sessions, []);
  assert.equal(state.sessionID, "");
  assert.deepEqual(state.sourceIDs, []);
  assert.deepEqual(state.assertionSelections, []);
  assert.notEqual(state.effectiveDate, "2001-01-01");
  assert.equal(component.hasTaskContextSelection(state.sourceIDs, state.assertionSelections), false);
});

test("switching persisted tasks clears source and assertion selections", () => {
  let state = loadSessions(component.initialTaskContextWorkspaceState(), 1, [eligibleSession("task-a"), eligibleSession("task-b")]);
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: "task-a" });
  state = component.reduceTaskContextWorkspace(state, { type: "effective-date-changed", effectiveDate: "2002-02-02" });
  state = component.reduceTaskContextWorkspace(state, { type: "source-toggled", sourceID: "source-a" });
  state = component.reduceTaskContextWorkspace(state, {
    type: "assertion-toggled", selection: { assertion_id: "assertion-a", assertion_version: 2 },
  });
  assert.equal(component.hasTaskContextSelection(state.sourceIDs, state.assertionSelections), true);

  assert.equal(component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: "task-b" }), state,
    "task switching waits for the mounted review's exact grant-state report");
  state = reportNoOutstandingReview(state);
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: "task-b" });
  assert.equal(state.sessionID, "task-b");
  assert.notEqual(state.effectiveDate, "2002-02-02");
  assert.deepEqual(state.sourceIDs, []);
  assert.deepEqual(state.assertionSelections, []);
  assert.equal(component.hasTaskContextSelection(state.sourceIDs, state.assertionSelections), false);
});

test("an unknown task cannot retain an earlier context selection", () => {
  let state = loadSessions(component.initialTaskContextWorkspaceState(), 1, [eligibleSession("task-a")]);
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: "task-a" });
  state = component.reduceTaskContextWorkspace(state, { type: "source-toggled", sourceID: "source-a" });
  state = reportNoOutstandingReview(state);
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: "not-in-current-response" });
  assert.equal(state.sessionID, "");
  assert.deepEqual(state.sourceIDs, []);
  assert.equal(component.hasTaskContextSelection(state.sourceIDs, state.assertionSelections), false);
});

test("runtime session validation rejects malformed revocation timestamps", () => {
  const malformedTimestamp = eligibleSession("bad-revocation");
  malformedTimestamp.grant.revoked_at = "not-a-time";
  assert.equal(component.isTaskRuntimeSession(malformedTimestamp), false);
  assert.equal(component.isTaskRuntimeSession(eligibleSession("valid")), true);
});

test("duplicate task IDs with different grants cannot enter the mounted context picker", async () => {
  const first = eligibleSession("same-task");
  const second = { ...first, agent_id: "agent-other", grant: { ...first.grant, id: "grant-other" } };
  const calls = [];
  const signal = new AbortController().signal;
  let failedRead;
  await assert.rejects(component.readTaskContextRuntimeSessions(signal, async (path, init) => {
    calls.push([path, init.method ?? "GET", init.credentials, init.cache]);
    return new Response(JSON.stringify({ sessions: [first, second] }), { status: 200 });
  }), (error) => {
    failedRead = error;
    return /duplicate task-session identity/.test(error.message);
  });

  let state = component.initialTaskContextWorkspaceState();
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loading", requestID: 1 });
  state = component.reduceTaskContextWorkspace(state, {
    type: "sessions-failed", requestID: 1, error: failedRead.message,
  });
  assert.deepEqual(state.sessions, []);
  assert.equal(state.sessionID, "");
  assert.deepEqual(state.sourceIDs, []);
  assert.deepEqual(state.assertionSelections, []);
  assert.equal(state.error.includes("duplicate task-session identity"), true);
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: first.id });
  state = component.reduceTaskContextWorkspace(state, { type: "source-toggled", sourceID: "source-synthetic" });
  assert.equal(state.sessionID, "", "an ambiguous task ID cannot be selected after the failed read");
  assert.deepEqual(state.sourceIDs, [], "no source can enter a packet under an ambiguous runtime grant");
  assert.deepEqual(calls, [["/api/v1/agent-runtime", "GET", "same-origin", "no-store"]],
    "the ambiguous synthetic response is a single read-only task lookup with no preview, consent, or inference");

  const unique = await component.readTaskContextRuntimeSessions(signal, async () =>
    new Response(JSON.stringify({ sessions: [first, eligibleSession("sibling-task")] }), { status: 200 }));
  assert.deepEqual(unique.map(({ id }) => id), ["same-task", "sibling-task"]);
});

test("session refresh filters revoked grants and in-flight steps", () => {
  let state = component.initialTaskContextWorkspaceState();
  const revoked = eligibleSession("revoked");
  revoked.grant = { id: "", state: "revoked", revoked_at: "2026-11-04T12:00:00Z" };
  const inFlight = eligibleSession("in-flight");
  inFlight.in_flight_step = 1;

  state = loadSessions(state, 1, [eligibleSession("valid"), revoked, inFlight]);

  assert.deepEqual(state.sessions.map(({ id }) => id), ["valid"]);
});

test("misbound source-content grant is refused before a task can offer context preview", async () => {
  const exact = eligibleSession("exact-source-scope");
  const changedToolGrant = { ...exact, grant: { ...exact.grant, tool_scope: ["wake.status.read"] } };
  const missingContextGrant = { ...exact, grant: { ...exact.grant, context_scope: undefined } };
  for (const candidate of [changedToolGrant, missingContextGrant]) {
    const calls = [];
    const signal = new AbortController().signal;
    await assert.rejects(component.readTaskContextRuntimeSessions(signal, async (path, init) => {
      calls.push({ path, init });
      return new Response(JSON.stringify({ sessions: [candidate] }), { status: 200 });
    }), /invalid task-session entry/);
    let state = component.initialTaskContextWorkspaceState();
    state = component.reduceTaskContextWorkspace(state, { type: "sessions-loading", requestID: 1 });
    state = component.reduceTaskContextWorkspace(state, { type: "sessions-loaded", requestID: 1, sessions: [candidate] });
    assert.deepEqual(state.sessions, [], "the UI never offers a session whose grant lacks the selected source read scope");
    assert.equal(state.sessionID, "");
    assert.equal(component.hasTaskContextSelection(state.sourceIDs, state.assertionSelections), false);
    assert.deepEqual(calls.map(({ path }) => path), ["/api/v1/agent-runtime"]);
    assert.equal(calls[0].init.credentials, "same-origin");
    assert.equal(calls[0].init.cache, "no-store");
    assert.equal(calls[0].init.signal, signal);
  }
});

test("initial render offers no stale task context or model action", () => {
  const markup = renderToStaticMarkup(React.createElement(component.TaskContextEgressWorkspace, {
    sources: [{ id: "source-synthetic", filename: "synthetic.txt" }],
    assertions: [{ id: "assertion-synthetic", version: 1, source_id: "source-synthetic", predicate: "synthetic", value: "value" }],
    model: { name: "qwen-local", digest: "a".repeat(64) },
  }));
  assert.match(markup, /Load eligible persisted tasks/);
  assert.match(markup, /No eligible running persisted task with active source-content scope is available/);
  assert.equal(markup.includes("Preview task context"), false);
  assert.equal(markup.includes("Run exact local review"), false);
});
