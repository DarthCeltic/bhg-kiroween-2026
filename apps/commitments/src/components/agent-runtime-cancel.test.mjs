import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let runtimeActionIsDisabled;
let clearResolvedCancellationUnknowns;
let postRuntimeSessionAction;
let postRuntimeCancellationAndReadback;
let runtimeCancellationRecoveryMessage;
let AgentRuntimeCancellationRecoveryNotice;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  ({ runtimeActionIsDisabled, clearResolvedCancellationUnknowns, postRuntimeSessionAction, postRuntimeCancellationAndReadback, runtimeCancellationRecoveryMessage, AgentRuntimeCancellationRecoveryNotice } = await vite.ssrLoadModule("/src/components/AgentRuntimePanel.tsx"));
});

after(async () => {
  await vite?.close();
});

test("Cancel remains available only for the session with an in-flight advance", () => {
  const sessionID = "session-synthetic-advance";
  assert.equal(runtimeActionIsDisabled("cancel", sessionID, true, sessionID, "", ""), false);
  assert.equal(runtimeActionIsDisabled("pause", sessionID, true, sessionID, "", ""), true);
  assert.equal(runtimeActionIsDisabled("cancel", "session-other", true, sessionID, "", ""), true);
  assert.equal(runtimeActionIsDisabled("cancel", sessionID, true, sessionID, sessionID, ""), true);
  assert.equal(runtimeActionIsDisabled("cancel", sessionID, true, sessionID, "", sessionID), true);
  assert.equal(runtimeActionIsDisabled("cancel", sessionID, false, "", "", ""), false);
});

test("cancellation calls the existing exact session route without a grant payload", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  const session = { id: "session-synthetic-advance", state: "running", grant: { id: "grant-synthetic-1" } };
  const cancelled = { ...session, state: "cancelled", grant: { ...session.grant, state: "revoked" } };
  globalThis.fetch = async (path, init) => {
    calls.push({ path: String(path), init });
    return { ok: true, status: 200, json: async () => cancelled };
  };
  try {
    assert.equal((await postRuntimeSessionAction(session, "cancel")).state, "cancelled");
    assert.match(calls[0].path, /\/api\/v1\/agent-runtime\/sessions\/session-synthetic-advance\/cancel$/);
    assert.equal(calls[0].init.method, "POST");
    assert.equal(calls[0].init.body, undefined);
    assert.equal(calls[0].init.credentials, "same-origin");
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("lost cancel response is reconciled by exact-session readback without adapter redispatch", async () => {
  const session = {
    id: "session-synthetic-lost-cancel",
    wake_id: "wake-synthetic-lost-cancel",
    event_id: "event-synthetic-lost-cancel",
    agent_id: "synthetic-review-agent",
    state: "running",
    step: 1,
    in_flight_step: 2,
    persistence_revision: 4,
    context_scope: ["wake.reference"],
    tool_scope: ["wake.status.read"],
    grant: { id: "grant-synthetic-lost-cancel", state: "active", context_scope: ["wake.reference"], tool_scope: ["wake.status.read"] },
  };
  let serverSession = { ...session, state: "cancelled", persistence_revision: 5, grant: { ...session.grant, state: "revoked" } };
  const calls = [];
  const fetcher = async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path).endsWith("/cancel")) {
      assert.equal(init.method, "POST");
      assert.equal(init.body, undefined);
      throw new TypeError("synthetic connection closed after cancellation");
    }
    assert.equal(String(path), "/api/v1/agent-runtime");
    assert.equal(init.method, "GET");
    return new Response(JSON.stringify({ sessions: [serverSession] }), { status: 200 });
  };

  const outcome = await postRuntimeCancellationAndReadback(session, fetcher);
  assert.equal(outcome.status, "terminal");
  assert.equal(outcome.session.id, session.id);
  assert.equal(outcome.session.state, "cancelled");
  assert.deepEqual(calls.map(({ path }) => path), [
    "/api/v1/agent-runtime/sessions/session-synthetic-lost-cancel/cancel",
    "/api/v1/agent-runtime",
  ]);
  await assert.rejects(postRuntimeSessionAction(outcome.session, "advance", fetcher), /no longer permits/);
  assert.equal(calls.length, 2, "a terminal readback must not issue another adapter-step request");
});

test("hung cancellation and status requests time out to exact readback or UNKNOWN without POST replay", async () => {
  const session = {
    id: "session-synthetic-cancel-timeout",
    wake_id: "wake-synthetic-cancel-timeout",
    event_id: "event-synthetic-cancel-timeout",
    agent_id: "synthetic-review-agent",
    state: "running",
    step: 1,
    in_flight_step: 2,
    persistence_revision: 4,
    context_scope: ["wake.reference"],
    tool_scope: ["wake.status.read"],
    grant: { id: "grant-synthetic-cancel-timeout", state: "active", context_scope: ["wake.reference"], tool_scope: ["wake.status.read"] },
  };
  const terminal = { ...session, state: "cancelled", persistence_revision: 5,
    grant: { ...session.grant, state: "revoked" } };

  for (const readbackMode of ["terminal", "timeout"]) {
    const calls = [];
    let cancelSignal;
    let readSignal;
    const fetcher = async (path, init = {}) => {
      const url = String(path);
      calls.push({ url, method: init.method });
      if (url.endsWith("/cancel")) {
        cancelSignal = init.signal;
        return new Promise((_resolve, reject) => {
          init.signal.addEventListener("abort", () => reject(new Error("synthetic cancel request aborted")), { once: true });
        });
      }
      assert.equal(url, "/api/v1/agent-runtime");
      readSignal = init.signal;
      if (readbackMode === "terminal") return new Response(JSON.stringify({ sessions: [terminal] }), { status: 200 });
      return new Promise((_resolve, reject) => {
        init.signal.addEventListener("abort", () => reject(new Error("synthetic status request aborted")), { once: true });
      });
    };

    const outcome = await postRuntimeCancellationAndReadback(session, fetcher, 5);
    assert.equal(cancelSignal.aborted, true, "a hung cancel POST must be aborted at its deadline");
    assert.deepEqual(calls.map(({ method }) => method), ["POST", "GET"], "recovery never replays cancellation or an adapter step");
    if (readbackMode === "terminal") {
      assert.equal(outcome.status, "terminal");
      assert.equal(outcome.session.state, "cancelled");
      assert.equal(readSignal.aborted, false);
    } else {
      assert.equal(outcome.status, "unknown");
      assert.equal(readSignal.aborted, true, "a hung fallback read must also become bounded UNKNOWN");
    }
  }
});

test("unconfirmed cancellation visibly blocks further runtime actions and allows only exact cancel retry", async () => {
  const session = {
    id: "session-synthetic-unknown-cancel",
    wake_id: "wake-synthetic-unknown-cancel",
    event_id: "event-synthetic-unknown-cancel",
    agent_id: "synthetic-review-agent",
    state: "running",
    step: 0,
    persistence_revision: 4,
    context_scope: ["wake.reference"],
    tool_scope: ["wake.status.read"],
    grant: { id: "grant-synthetic-unknown-cancel", state: "active", context_scope: ["wake.reference"], tool_scope: ["wake.status.read"] },
  };
  const calls = [];
  const fetcher = async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path).endsWith("/cancel")) throw new TypeError("synthetic cancellation response lost");
    if (calls.length === 2) return new Response(JSON.stringify({ sessions: [session] }), { status: 200 });
    throw new TypeError("synthetic status unavailable");
  };

  const outcome = await postRuntimeCancellationAndReadback(session, fetcher);
  assert.equal(outcome.status, "unknown");
  assert.equal(outcome.session.id, session.id);
  assert.equal(runtimeActionIsDisabled("advance", session.id, false, "", "", "", session.id), true);
  assert.equal(runtimeActionIsDisabled("pause", session.id, false, "", "", "", session.id), true);
  assert.equal(runtimeActionIsDisabled("revoke", session.id, false, "", "", "", session.id), true);
  assert.equal(runtimeActionIsDisabled("cancel", session.id, false, "", "", "", session.id), false);
  assert.match(runtimeCancellationRecoveryMessage(true), /UNKNOWN|not confirmed/);
  const notice = renderToStaticMarkup(React.createElement(AgentRuntimeCancellationRecoveryNotice, { uncertain: true }));
  assert.match(notice, /Further runtime steps are blocked/);
  assert.match(notice, /Retry cancellation for this same session/);

  const unavailable = await postRuntimeCancellationAndReadback(session, async (path, init = {}) => {
    if (String(path).endsWith("/cancel")) throw new TypeError("synthetic cancellation response lost");
    throw new TypeError("synthetic status unavailable");
  });
  assert.equal(unavailable.status, "unknown");
  assert.equal(unavailable.overview, undefined, "unavailable readback must leave the panel without an actionable stale overview");
});

test("lost cancellation stays UNKNOWN for stale or mismatched terminal readback", async () => {
  const session = {
    id: "session-synthetic-bound-cancel",
    wake_id: "wake-synthetic-bound-cancel",
    event_id: "event-synthetic-bound-cancel",
    agent_id: "synthetic-review-agent",
    state: "running",
    step: 1,
    persistence_revision: 7,
    context_scope: ["wake.reference", "event.metadata"],
    tool_scope: ["wake.status.read", "event.metadata.read"],
    grant: {
      id: "grant-synthetic-bound-cancel",
      state: "active",
      context_scope: ["wake.reference", "event.metadata"],
      tool_scope: ["wake.status.read", "event.metadata.read"],
    },
  };
  const validCancelled = {
    ...session,
    state: "cancelled",
    persistence_revision: 8,
    grant: { ...session.grant, state: "revoked" },
  };
  const cases = [
    ["changed wake", { wake_id: "wake-other" }],
    ["changed event", { event_id: "event-other" }],
    ["changed agent", { agent_id: "other-agent" }],
    ["changed context", { context_scope: ["wake.reference"] }],
    ["changed tools", { tool_scope: ["wake.status.read"] }],
    ["stale revision", { persistence_revision: 7 }],
    ["grant not revoked", { grant: { ...validCancelled.grant, state: "active" } }],
    ["malformed in-flight step", { in_flight_step: 3 }],
    ["contradictory result", { result: { status: "review_only", detail: "should not coexist with cancellation" } }],
  ];

  for (const [label, change] of cases) {
    const candidate = { ...validCancelled, ...change };
    const outcome = await postRuntimeCancellationAndReadback(session, async (path) => {
      if (String(path).endsWith("/cancel")) throw new TypeError("synthetic cancel response lost");
      return new Response(JSON.stringify({ sessions: [candidate] }), { status: 200 });
    });
    assert.equal(outcome.status, "unknown", `${label} must not resolve cancellation uncertainty`);
    assert.equal(outcome.session.id, session.id);
    assert.equal(runtimeActionIsDisabled("advance", session.id, false, "", "", "", session.id), true);
  }
});

test("overview refresh keeps cancellation UNKNOWN until it sees a newer exact terminal binding", () => {
  const session = {
    id: "session-synthetic-refresh-bound-cancel",
    wake_id: "wake-synthetic-refresh-bound-cancel",
    event_id: "event-synthetic-refresh-bound-cancel",
    agent_id: "synthetic-review-agent",
    state: "running",
    step: 1,
    persistence_revision: 12,
    context_scope: ["wake.reference"],
    tool_scope: ["wake.status.read"],
    grant: { id: "grant-synthetic-refresh-cancel", state: "active", context_scope: ["wake.reference"], tool_scope: ["wake.status.read"] },
  };
  const unresolved = { [session.id]: session };
  const staleOrMismatched = [
    { ...session, state: "cancelled", persistence_revision: 13, grant: { ...session.grant, state: "revoked" }, wake_id: "wake-other" },
    { ...session, state: "cancelled", persistence_revision: 12, grant: { ...session.grant, state: "revoked" } },
  ];
  for (const candidate of staleOrMismatched) {
    const stillUnknown = clearResolvedCancellationUnknowns(unresolved, { sessions: [candidate] });
    assert.deepEqual(stillUnknown, unresolved, "overview refresh must preserve the original binding and UNKNOWN lock");
    assert.equal(runtimeActionIsDisabled("advance", session.id, false, "", "", "", session.id), true);
  }

  const exactTerminal = { ...session, state: "cancelled", persistence_revision: 13, grant: { ...session.grant, state: "revoked" } };
  assert.deepEqual(clearResolvedCancellationUnknowns(unresolved, { sessions: [exactTerminal] }), {});
});

test("lost cancellation accepts only a newer exact completed checkpoint when completion wins the race", async () => {
  const session = {
    id: "session-synthetic-cancel-complete-race",
    wake_id: "wake-synthetic-cancel-complete-race",
    event_id: "event-synthetic-cancel-complete-race",
    agent_id: "synthetic-review-agent",
    state: "running",
    step: 1,
    persistence_revision: 10,
    context_scope: ["wake.reference"],
    tool_scope: ["wake.status.read"],
    grant: { id: "grant-synthetic-race", state: "active", context_scope: ["wake.reference"], tool_scope: ["wake.status.read"] },
  };
  const completed = {
    ...session,
    state: "completed",
    step: 2,
    persistence_revision: 12,
    result: { status: "review_only", detail: "Synthetic review completed." },
  };
  const outcome = await postRuntimeCancellationAndReadback(session, async (path) => {
    if (String(path).endsWith("/cancel")) throw new TypeError("synthetic cancellation response lost");
    return new Response(JSON.stringify({ sessions: [completed] }), { status: 200 });
  });
  assert.equal(outcome.status, "terminal");
  assert.equal(outcome.session.state, "completed");
  assert.equal(outcome.session.persistence_revision, 12);
});

test("lost cancellation accepts an exact newer failed checkpoint without retaining an adapter result", async () => {
  const session = {
    id: "session-synthetic-cancel-failure-race",
    wake_id: "wake-synthetic-cancel-failure-race",
    event_id: "event-synthetic-cancel-failure-race",
    agent_id: "synthetic-review-agent",
    state: "running",
    step: 0,
    persistence_revision: 2,
    context_scope: ["wake.reference"],
    tool_scope: ["wake.status.read"],
    grant: { id: "grant-synthetic-failure-race", state: "active", context_scope: ["wake.reference"], tool_scope: ["wake.status.read"] },
  };
  const failed = {
    ...session,
    state: "failed",
    failure_code: "synthetic_step_failed",
    persistence_revision: 4,
    grant: { ...session.grant, state: "revoked" },
  };
  const outcome = await postRuntimeCancellationAndReadback(session, async (path) => {
    if (String(path).endsWith("/cancel")) throw new TypeError("synthetic cancellation response lost");
    return new Response(JSON.stringify({ sessions: [failed] }), { status: 200 });
  });
  assert.equal(outcome.status, "terminal");
  assert.equal(outcome.session.state, "failed");
  assert.equal(outcome.session.result, undefined);
  assert.equal(outcome.session.grant.state, "revoked");
});
