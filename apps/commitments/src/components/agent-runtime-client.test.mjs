import assert from "node:assert/strict";
import test from "node:test";

import { postRuntimeActionWithReadback, readRuntimeSession, reconcileRuntimeSessions } from "./agent-runtime-client.js";

function runtimeSession(overrides = {}) {
  const contextScope = ["wake.reference", "event.metadata"];
  const toolScope = ["wake.status.read"];
  return {
    id: "agent-session-1",
    wake_id: "wake-1",
    event_id: "event-1",
    agent_id: "agent-1",
    state: "running",
    step: 0,
    context_scope: contextScope,
    tool_scope: toolScope,
    grant: {
      id: "runtime-grant-1",
      state: "active",
      context_scope: contextScope,
      tool_scope: toolScope,
    },
    ...overrides,
  };
}

function response(status, body) {
  return {
    ok: status >= 200 && status < 300,
    status,
    async json() { return body; },
  };
}

test("a lost cancel response reads the exact terminal session without replaying the POST", async () => {
  const calls = [];
  let current = runtimeSession();
  const fetcher = async (url, init) => {
    calls.push({ url, method: init.method, body: init.body });
    if (init.method === "POST") {
      current = runtimeSession({ state: "cancelled", grant: { ...current.grant, state: "revoked" } });
      throw new TypeError("synthetic response lost after cancellation");
    }
    return response(200, current);
  };

  const outcome = await postRuntimeActionWithReadback(runtimeSession(), "cancel", fetcher);

  assert.equal(outcome.stateConfirmed, true);
  assert.equal(outcome.session.state, "cancelled");
  assert.equal(outcome.session.grant.state, "revoked");
  assert.match(outcome.error, /response lost/);
  assert.equal(calls.length, 2);
  assert.deepEqual(calls.map(({ method }) => method), ["POST", "GET"]);
  assert.equal(calls[0].url, "/api/v1/agent-runtime/sessions/agent-session-1/cancel");
  assert.equal(calls[0].body, undefined);
  assert.equal(calls[1].url, "/api/v1/agent-runtime/sessions/agent-session-1");
});

test("a stale action response reads back current state and does not retry", async () => {
  const calls = [];
  const current = runtimeSession({ state: "completed", step: 2, result: { status: "review_only", detail: "synthetic result" } });
  const fetcher = async (url, init) => {
    calls.push({ url, method: init.method });
    return init.method === "POST"
      ? response(409, { error: "session already advanced" })
      : response(200, current);
  };

  const outcome = await postRuntimeActionWithReadback(runtimeSession(), "advance", fetcher);

  assert.equal(outcome.stateConfirmed, true);
  assert.equal(outcome.session.state, "completed");
  assert.equal(outcome.session.step, 2);
  assert.match(outcome.error, /already advanced/);
  assert.deepEqual(calls.map(({ method }) => method), ["POST", "GET"]);
});

test("mismatched readback fails closed and requires a manual refresh", async () => {
  const calls = [];
  const mismatched = runtimeSession({
    state: "cancelled",
    grant: { id: "other-grant", state: "revoked", context_scope: ["wake.reference", "event.metadata"], tool_scope: ["wake.status.read"] },
  });
  const fetcher = async (url, init) => {
    calls.push({ url, method: init.method });
    return init.method === "POST"
      ? response(503, { error: "synthetic response unavailable" })
      : response(200, mismatched);
  };

  const outcome = await postRuntimeActionWithReadback(runtimeSession(), "revoke", fetcher);

  assert.equal(outcome.stateConfirmed, false);
  assert.equal(outcome.session, null);
  assert.match(outcome.readbackError, /did not match/);
  assert.deepEqual(calls.map(({ method }) => method), ["POST", "GET"]);
});

test("malformed session readback cannot resolve an uncertain action", async () => {
  const malformed = runtimeSession({ state: "unknown", step: 99 });
  const fetcher = async (_url, init) => init.method === "POST"
    ? response(503, { error: "synthetic action response unavailable" })
    : response(200, malformed);

  const outcome = await postRuntimeActionWithReadback(runtimeSession(), "advance", fetcher);

  assert.equal(outcome.stateConfirmed, false);
  assert.equal(outcome.session, null);
  assert.match(outcome.readbackError, /did not match/);
});

test("failed exact-session readback remains unknown and performs no action retry", async () => {
  const calls = [];
  const fetcher = async (url, init) => {
    calls.push({ url, method: init.method });
    return init.method === "POST"
      ? response(503, { error: "synthetic action response unavailable" })
      : response(503, { error: "synthetic status unavailable" });
  };

  const outcome = await postRuntimeActionWithReadback(runtimeSession(), "advance", fetcher);

  assert.equal(outcome.stateConfirmed, false);
  assert.equal(outcome.session, null);
  assert.match(outcome.error, /action response unavailable/);
  assert.match(outcome.readbackError, /status unavailable/);
  assert.deepEqual(calls.map(({ method }) => method), ["POST", "GET"]);
});

test("a successful exact action response is returned without an extra request", async () => {
  const calls = [];
  const started = runtimeSession({ state: "running", step: 0 });
  const fetcher = async (url, init) => {
    calls.push({ url, method: init.method, body: init.body });
    return response(200, started);
  };

  const outcome = await postRuntimeActionWithReadback(runtimeSession({ state: "queued" }), "start", fetcher);

  assert.equal(outcome.stateConfirmed, true);
  assert.equal(outcome.error, "");
  assert.equal(outcome.session.state, "running");
  assert.deepEqual(calls.map(({ method }) => method), ["POST"]);
  assert.deepEqual(JSON.parse(calls[0].body), { grant_id: "runtime-grant-1" });
});

test("manual refresh resolves an unknown session only through its exact session GET", async () => {
  const expected = runtimeSession();
  const terminal = runtimeSession({ state: "cancelled", grant: { ...expected.grant, state: "revoked" } });
  const overview = { retention: "process_session_only", recovery: "not_recovered_after_restart", sessions: [expected] };
  const readback = async (session) => {
    assert.deepEqual(session, expected);
    return readRuntimeSession(session, async (url, init) => {
      assert.equal(url, "/api/v1/agent-runtime/sessions/agent-session-1");
      assert.equal(init.method, "GET");
      return response(200, terminal);
    });
  };

  const result = await reconcileRuntimeSessions(overview, new Map([[expected.id, expected]]), readback);

  assert.equal(result.overview.sessions[0].state, "cancelled");
  assert.equal(result.overview.sessions[0].grant.state, "revoked");
  assert.equal(result.uncertainSessions.size, 0);
});

test("overview refresh alone cannot clear an unknown-session lock after exact readback fails", async () => {
  const expected = runtimeSession();
  const overview = { retention: "process_session_only", recovery: "not_recovered_after_restart", sessions: [expected] };
  let readCount = 0;

  const result = await reconcileRuntimeSessions(overview, new Map([[expected.id, expected]]), async () => {
    readCount += 1;
    return { session: null, stateConfirmed: false, error: "synthetic exact GET unavailable" };
  });

  assert.equal(readCount, 1);
  assert.equal(result.uncertainSessions.get(expected.id), expected);
  assert.equal(result.overview.sessions[0].state, "running");
});
