import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let runtime;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  runtime = await vite.ssrLoadModule("/src/components/AgentRuntimePanel.tsx");
});

after(async () => {
  await vite?.close();
});

function session(overrides = {}) {
  const contextScope = ["wake.reference", "event.metadata"];
  const toolScope = ["wake.status.read", "event.metadata.read"];
  return {
    id: "task-synthetic-lifecycle",
    wake_id: "wake-synthetic-lifecycle",
    event_id: "event-synthetic-lifecycle",
    agent_id: "agent-synthetic-review",
    state: "queued",
    step: 0,
    in_flight_step: 0,
    persistence_revision: 1,
    context_scope: contextScope,
    tool_scope: toolScope,
    grant: {
      id: "grant-synthetic-lifecycle",
      state: "active",
      context_scope: contextScope,
      tool_scope: toolScope,
      granted_at: "2026-11-08T12:00:00Z",
    },
    created_at: "2026-11-08T12:00:00Z",
    updated_at: "2026-11-08T12:00:00Z",
    ...overrides,
  };
}

function response(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

test("panel lifecycle consumer confirms queued, running, paused, resumed and revoked checkpoints without duplicate dispatch", async () => {
  let current = session();
  const calls = [];
  const fetcher = async (path, init = {}) => {
    const url = String(path);
    calls.push({ url, method: init.method, cache: init.cache, body: init.body });
    assert.equal(url.startsWith("/api/v1/agent-runtime/sessions/task-synthetic-lifecycle"), true);
    if (init.method === "GET") return response(current);
    assert.equal(init.method, "POST");
    assert.deepEqual(JSON.parse(init.body), { grant_id: "grant-synthetic-lifecycle" });
    if (url.endsWith("/start")) {
      current = session({ state: "running", persistence_revision: 2 });
      return response(current);
    }
    if (url.endsWith("/pause")) {
      current = session({ state: "paused", persistence_revision: 3 });
      throw new TypeError("synthetic pause response lost after checkpoint");
    }
    if (url.endsWith("/resume")) {
      current = session({ state: "running", persistence_revision: 4 });
      return response(current);
    }
    if (url.endsWith("/revoke")) {
      current = session({ state: "cancelled", persistence_revision: 5, grant: { ...current.grant, state: "revoked" } });
      throw new TypeError("synthetic revoke response lost after checkpoint");
    }
    throw new Error(`Unexpected synthetic action ${url}`);
  };

  for (const [action, expectedState] of [["start", "running"], ["pause", "paused"], ["resume", "running"], ["revoke", "cancelled"]]) {
    const outcome = await runtime.postRuntimeLifecycleActionWithReadback(current, action, fetcher);
    assert.equal(outcome.stateConfirmed, true, `${action} must have a newer exact checkpoint`);
    assert.equal(outcome.session.state, expectedState);
    current = outcome.session;
  }
  assert.equal(current.grant.state, "revoked");
  assert.deepEqual(calls.map(({ method }) => method), ["POST", "POST", "GET", "POST", "POST", "GET"]);
  assert.ok(calls.filter(({ method }) => method === "GET").every(({ cache }) => cache === "no-store"));
  assert.equal(calls.filter(({ method }) => method === "POST").length, 4);
  assert.ok(calls.every(({ url }) => !url.includes("/tools/") && !url.includes("/gmail/") && !url.includes("/paypal/")));
});

test("unchanged or misbound status keeps an uncertain start locked until a newer exact GET", async () => {
  const queued = session();
  const staleCalls = [];
  const stale = await runtime.postRuntimeLifecycleActionWithReadback(queued, "start", async (_path, init = {}) => {
    staleCalls.push(init.method);
    return response(queued);
  });
  assert.equal(stale.stateConfirmed, false, "a stale HTTP 200 response is not proof that Start committed");
  assert.deepEqual(staleCalls, ["POST", "GET"]);
  const initialCalls = [];
  const outcome = await runtime.postRuntimeLifecycleActionWithReadback(queued, "start", async (path, init = {}) => {
    initialCalls.push({ url: String(path), method: init.method });
    if (init.method === "POST") throw new TypeError("synthetic start response lost");
    return response(queued);
  });
  assert.equal(outcome.stateConfirmed, false);
  assert.deepEqual(initialCalls.map(({ method }) => method), ["POST", "GET"]);
  assert.equal(runtime.uncertainLifecycleBlocksAction("advance", true), true);
  assert.equal(runtime.uncertainLifecycleBlocksAction("revoke", true), true);
  assert.equal(runtime.uncertainLifecycleBlocksAction("cancel", true), false, "a separate stop request remains available without redispatching a step");
  const pending = new Map([[queued.id, { session: queued, action: "start" }]]);
  const overview = { retention: "privatepersonal_candidate_unqualified", recovery: "synthetic_only", sessions: [queued] };
  let gets = 0;
  const stillUnknown = await runtime.reconcileRuntimeLifecycleActions(overview, pending, async (path, init = {}) => {
    gets += 1;
    assert.equal(String(path), "/api/v1/agent-runtime/sessions/task-synthetic-lifecycle");
    assert.equal(init.method, "GET");
    return response(session({ state: "running", persistence_revision: 2, tool_scope: ["wake.status.read"] }));
  });
  assert.equal(stillUnknown.uncertainSessions.size, 1);
  assert.equal(stillUnknown.overview.sessions[0].state, "queued");
  const recovered = await runtime.reconcileRuntimeLifecycleActions(overview, pending, async (_path, init = {}) => {
    gets += 1;
    assert.equal(init.method, "GET");
    assert.equal(init.cache, "no-store");
    return response(session({ state: "running", persistence_revision: 2 }));
  });
  assert.equal(recovered.uncertainSessions.size, 0);
  assert.equal(recovered.overview.sessions[0].state, "running");
  assert.equal(recovered.overview.sessions[0].persistence_revision, 2);
  assert.equal(gets, 2, "refresh performs exact GETs only and never repeats start");
});

test("task, exact scopes and terminal cancellation, failure, completion remain visible as synthetic checkpoints", () => {
  const queued = session();
  const queuedMarkup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeSessionIdentity, { session: queued }));
  assert.match(queuedMarkup, /Task task-synthetic-lifecycle/);
  assert.match(queuedMarkup, /Wake wake-synthetic-lifecycle/);
  assert.match(queuedMarkup, /Event event-synthetic-lifecycle/);
  assert.match(queuedMarkup, />queued</);
  assert.match(runtime.runtimeLifecycleMessage(queued), /No synthetic adapter step has run/);
  assert.match(runtime.runtimeLifecycleMessage(session({ state: "running" })), /Each synthetic step requires a separate action/);
  assert.match(runtime.runtimeLifecycleMessage(session({ state: "paused" })), /No adapter step runs/);

  const terminal = [
    session({ state: "cancelled", grant: { ...queued.grant, state: "revoked" } }),
    session({ state: "failed", failure_code: "synthetic_step_failed", grant: { ...queued.grant, state: "revoked" } }),
    session({ state: "completed", step: 2, result: { status: "review_only", detail: "Synthetic reviewed outcome" } }),
  ];
  for (const current of terminal) {
    const markup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: current }));
    assert.match(markup, /Exact context scope: wake.reference, event.metadata/);
    assert.match(markup, /Exact tool scope: wake.status.read, event.metadata.read/);
    assert.match(markup, /no further adapter steps are available/i);
    assert.equal(runtime.runtimeSessionActionAllowed(current, "advance"), false);
  }
  assert.match(renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: terminal[0] })), /Runtime grant: revoked/);
});

test("uncertain revoke and cancel do not display an unverified late terminal result", async () => {
  const running = session({ state: "running", step: 1, persistence_revision: 4 });
  const late = session({
    state: "completed", step: 2, persistence_revision: 5,
    result: { status: "review_only", detail: "SYNTHETIC-LATE-RESULT" },
  });
  const calls = [];
  const revoke = await runtime.postRuntimeLifecycleActionWithReadback(running, "revoke", async (path, init = {}) => {
    calls.push({ path: String(path), method: init.method });
    if (init.method === "POST") throw new TypeError("synthetic revoke response lost");
    throw new TypeError("exact synthetic status unavailable");
  });
  assert.equal(revoke.stateConfirmed, false);
  const unresolved = await runtime.reconcileRuntimeLifecycleActions(
    { retention: "privatepersonal_candidate_unqualified", recovery: "synthetic_only", sessions: [late] },
    new Map([[running.id, { session: running, action: "revoke" }]]),
    async (path, init = {}) => {
      calls.push({ path: String(path), method: init.method });
      throw new TypeError("exact synthetic status unavailable");
    },
  );
  assert.equal(unresolved.uncertainSessions.size, 1);
  const displayedAfterRevoke = runtime.runtimeSessionForDisplay(late, {
    lifecycle: unresolved.uncertainSessions.get(running.id),
  });
  assert.equal(displayedAfterRevoke.state, "running");
  assert.equal(runtime.runtimeSessionResultForDisplay(displayedAfterRevoke), null);
  assert.doesNotMatch(renderToStaticMarkup(React.createElement(runtime.AgentRuntimeSessionIdentity, { session: displayedAfterRevoke })), /SYNTHETIC-LATE-RESULT|>completed</);
  const unknownMarkup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeLifecycleRecoveryNotice, { uncertain: true }));
  assert.match(unknownMarkup, /Showing the last verified checkpoint/);
  assert.match(unknownMarkup, /no late result is displayed/);
  assert.deepEqual(calls.map(({ method }) => method), ["POST", "GET", "GET"], "uncertain revoke performs no second mutation or adapter step");
  const revoked = session({
    state: "cancelled", step: 1, persistence_revision: 6,
    grant: { ...running.grant, state: "revoked" },
  });
  const confirmedRevoke = await runtime.reconcileRuntimeLifecycleActions(
    unresolved.overview,
    unresolved.uncertainSessions,
    async (path, init = {}) => {
      calls.push({ path: String(path), method: init.method });
      return response(revoked);
    },
  );
  assert.equal(confirmedRevoke.uncertainSessions.size, 0);
  assert.equal(confirmedRevoke.overview.sessions[0].state, "cancelled");
  assert.equal(runtime.runtimeSessionResultForDisplay(confirmedRevoke.overview.sessions[0]), null);
  assert.equal(calls.at(-1).method, "GET", "recovery reads status without repeating revoke");

  const cancelled = await runtime.postRuntimeCancellationAndReadback(running, async (path, init = {}) => {
    calls.push({ path: String(path), method: init.method });
    if (init.method === "POST") throw new TypeError("synthetic cancel response lost");
    return response({ sessions: [{ ...late, event_id: "event-mismatched" }] });
  });
  assert.equal(cancelled.status, "unknown");
  const displayedAfterCancel = runtime.runtimeSessionForDisplay(cancelled.overview.sessions[0], { cancellation: running });
  assert.equal(displayedAfterCancel.state, "running");
  assert.equal(runtime.runtimeSessionResultForDisplay(displayedAfterCancel), null);
  assert.deepEqual(calls.slice(-2).map(({ method }) => method), ["POST", "GET"]);

  const displayedAfterExactRead = runtime.runtimeSessionForDisplay(revoked, { cancellation: running });
  assert.equal(displayedAfterExactRead.state, "cancelled");
  assert.match(renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: displayedAfterExactRead })), /Session cancelled/);
});
