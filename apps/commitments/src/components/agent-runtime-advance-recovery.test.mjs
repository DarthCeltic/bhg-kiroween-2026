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

function session() {
  return {
    id: "agent-session-synthetic-advance",
    wake_id: "wake-synthetic-advance",
    event_id: "event-synthetic-advance",
    agent_id: "synthetic-review-agent",
    state: "running",
    step: 0,
    in_flight_step: 0,
    persistence_revision: 4,
    context_scope: ["wake.reference", "event.metadata"],
    tool_scope: ["wake.status.read", "event.metadata.read"],
    grant: {
      id: "runtime-grant-synthetic-advance",
      state: "active",
      context_scope: ["wake.reference", "event.metadata"],
      tool_scope: ["wake.status.read", "event.metadata.read"],
      granted_at: "2026-11-06T15:00:00Z",
    },
  };
}

function response(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

function deferred() {
  let resolve;
  const promise = new Promise((done) => { resolve = done; });
  return { promise, resolve };
}

test("late deterministic advance result loses to exact cancel or revoke readback without redispatch", async () => {
  for (const stopAction of ["cancel", "revoke"]) {
    const original = session();
    const lateResponse = deferred();
    const calls = [];
    let current = original;
    const fetcher = async (path, init = {}) => {
      const url = String(path);
      calls.push([init.method, url]);
      if (url.endsWith("/advance")) {
        current = { ...original, in_flight_step: 1, persistence_revision: 5 };
        return lateResponse.promise;
      }
      if (url.endsWith(`/${stopAction}`)) {
        current = { ...current, state: "cancelled", grant: { ...current.grant, state: "revoked" }, persistence_revision: 6 };
        return response(current);
      }
      if (init.method === "GET") return response(current);
      throw new Error(`Unexpected synthetic runtime request: ${url}`);
    };

    const advancing = runtime.postRuntimeAdvanceWithReadback(original, fetcher);
    const inFlight = current;
    assert.equal(inFlight.in_flight_step, 1);
    assert.equal(runtime.runtimeSessionActionAllowed(inFlight, "advance"), false, "an already-running adapter cannot be dispatched again");
    assert.equal(runtime.runtimeSessionActionAllowed(inFlight, "pause"), true, "pause may stop the running step");
    assert.equal(runtime.runtimeSessionActionAllowed(inFlight, "cancel"), true);
    assert.equal(runtime.runtimeSessionActionAllowed(inFlight, "revoke"), true);
    assert.match(runtime.runtimeLifecycleMessage(inFlight), /step 1 is in flight/i);

    const stopped = stopAction === "cancel"
      ? await runtime.postRuntimeCancellationAndReadback(inFlight, fetcher)
      : await runtime.postRuntimeLifecycleActionWithReadback(inFlight, "revoke", fetcher);
    assert.equal(stopAction === "cancel" ? stopped.status : stopped.stateConfirmed, stopAction === "cancel" ? "confirmed" : true);
    assert.equal(stopped.session.state, "cancelled");
    assert.equal(stopped.session.grant.state, "revoked");

    lateResponse.resolve(response({ ...original, state: "completed", step: 2, persistence_revision: 7,
      result: { status: "review_only", detail: "PRIVATE-LATE-ADAPTER-RESULT" } }));
    const outcome = await advancing;
    assert.equal(outcome.status, "terminal");
    assert.equal(outcome.session.state, "cancelled");
    assert.equal(outcome.session.result, undefined, "the late adapter text is not accepted from the stale POST response");
    const terminal = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: outcome.session }));
    assert.match(terminal, /Exact context scope: wake\.reference, event\.metadata/);
    assert.match(terminal, /Exact tool scope: wake\.status\.read, event\.metadata\.read/);
    assert.doesNotMatch(terminal, /PRIVATE-LATE-ADAPTER-RESULT/);
    assert.equal(calls.filter(([method, url]) => method === "POST" && url.endsWith("/advance")).length, 1);
    assert.equal(calls.filter(([method]) => method === "GET").length, 1, "late action is reconciled by one exact GET");
    assert.ok(calls.every(([, url]) => url.startsWith("/api/v1/agent-runtime/")));
  }
});

test("misbound active grant cannot start, advance, or resume the stored context and tool scope", async () => {
  const original = session();
  let calls = 0;
  for (const [state, action] of [["queued", "start"], ["running", "advance"], ["paused", "resume"]]) {
    const misbound = { ...original, state, grant: { ...original.grant, tool_scope: ["wake.status.read"] } };
    assert.equal(runtime.runtimeSessionActionAllowed(misbound, action), false, `${action} must require the exact stored tool scope`);
    await assert.rejects(runtime.postRuntimeSessionAction(misbound, action, async () => { calls++; throw new Error("must not reach the API"); }), /no longer permits/);
  }
  assert.equal(calls, 0, "a mismatched grant cannot dispatch a lifecycle or adapter route");
  const misboundRunning = { ...original, grant: { ...original.grant, context_scope: ["wake.reference"] } };
  assert.equal(runtime.runtimeSessionActionAllowed(misboundRunning, "advance"), false);
  assert.equal(runtime.runtimeSessionActionAllowed(misboundRunning, "pause"), true, "a stop request remains available");
  assert.equal(runtime.runtimeSessionActionAllowed(misboundRunning, "cancel"), true);
  assert.equal(runtime.runtimeSessionActionAllowed(misboundRunning, "revoke"), true);
});

test("completed and failed synthetic steps require fresh exact status; stale readback stays visibly UNKNOWN", async () => {
  const original = { ...session(), step: 1, persistence_revision: 5 };
  const completed = { ...original, state: "completed", step: 2, persistence_revision: 6,
    result: { status: "review_only", detail: "Synthetic review complete." } };
  const failed = { ...original, state: "failed", persistence_revision: 6,
    grant: { ...original.grant, state: "revoked" }, failure_code: "synthetic_step_failed" };
  for (const [name, stored, expectedStatus] of [["completed", completed, "advanced"], ["failed", failed, "terminal"]]) {
    const calls = [];
    const outcome = await runtime.postRuntimeAdvanceWithReadback(original, async (path, init = {}) => {
      calls.push([init.method, String(path)]);
      return response(stored);
    });
    assert.equal(outcome.status, expectedStatus, name);
    assert.equal(outcome.session.state, name);
    assert.deepEqual(calls.map(([method]) => method), ["POST", "GET"], "even an HTTP 200 step response needs a fresh exact GET");
    const terminal = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: outcome.session }));
    assert.match(terminal, /Exact context scope: wake\.reference, event\.metadata/);
    assert.match(terminal, /Exact tool scope: wake\.status\.read, event\.metadata\.read/);
    if (name === "failed") assert.match(terminal, /synthetic_step_failed/);
    else assert.match(terminal, /Session completed/);
  }

  const calls = [];
  const unknown = await runtime.postRuntimeAdvanceWithReadback(original, async (path, init = {}) => {
    calls.push(init.method);
    return response(init.method === "POST" ? completed : { ...original, in_flight_step: 2, persistence_revision: 6 });
  });
  assert.equal(unknown.status, "unknown", "a stale in-flight GET cannot release a completed-looking POST result");
  assert.deepEqual(calls, ["POST", "GET"]);
  const notice = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeAdvanceRecoveryNotice, { uncertain: true }));
  assert.match(notice, /The step response is UNKNOWN/);
  assert.doesNotMatch(notice, /Synthetic review complete/);
});

test("lost advance response is resolved by one exact-session readback without a second POST", async () => {
  const original = session();
  const committed = { ...original, step: 1, in_flight_step: 0, persistence_revision: 6 };
  const calls = [];
  const outcome = await runtime.postRuntimeAdvanceWithReadback(original, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path).endsWith("/advance")) throw new TypeError("synthetic response dropped after checkpoint commit");
    return response(committed);
  });

  assert.equal(outcome.status, "advanced");
  assert.equal(outcome.session.step, 1);
  assert.deepEqual(calls.map((call) => call.init.method), ["POST", "GET"]);
  assert.deepEqual(calls.map((call) => call.path), [
    "/api/v1/agent-runtime/sessions/agent-session-synthetic-advance/advance",
    "/api/v1/agent-runtime/sessions/agent-session-synthetic-advance",
  ]);
  assert.equal(calls[1].init.cache, "no-store");
  assert.equal(calls.filter((call) => call.init.method === "POST").length, 1);
});

test("in-flight readback remains UNKNOWN and locks further steps while allowing cancel", async () => {
  const original = session();
  const calls = [];
  const outcome = await runtime.postRuntimeAdvanceWithReadback(original, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path).endsWith("/advance")) throw new TypeError("synthetic response dropped while adapter is active");
    return response({ ...original, in_flight_step: 1, persistence_revision: 5 });
  });

  assert.equal(outcome.status, "unknown");
  assert.equal(calls.filter((call) => call.init.method === "POST").length, 1);
  assert.equal(runtime.runtimeActionIsDisabled("advance", original.id, false, "", "", "", "", original.id), true);
  assert.equal(runtime.runtimeActionIsDisabled("pause", original.id, false, "", "", "", "", original.id), true);
  assert.equal(runtime.runtimeActionIsDisabled("revoke", original.id, false, "", "", "", "", original.id), true);
  assert.equal(runtime.runtimeActionIsDisabled("cancel", original.id, false, "", "", "", "", original.id), false);
  assert.match(runtime.runtimeAdvanceRecoveryMessage(true), /UNKNOWN/);
  const notice = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeAdvanceRecoveryNotice, { uncertain: true }));
  assert.match(notice, /Further steps are blocked/);
  assert.match(notice, /will not be replayed automatically/);
});

test("changed session scope or malformed session identity cannot confirm a checkpoint", async () => {
  const original = session();
  const changed = { ...original, step: 1, persistence_revision: 6, tool_scope: ["wake.status.read"] };
  const calls = [];
  const outcome = await runtime.postRuntimeAdvanceWithReadback(original, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path).endsWith("/advance")) throw new TypeError("synthetic response lost");
    return response(changed);
  });
  assert.equal(outcome.status, "unknown");
  assert.equal(calls.length, 2);
  assert.equal(calls[0].init.method, "POST");
});

test("restart recovery to the same paused checkpoint resolves the uncertainty without replay", async () => {
  const original = session();
  const recovered = {
    ...original,
    state: "paused",
    in_flight_step: 0,
    persistence_revision: 7,
    grant: { ...original.grant, id: "", state: "revoked" },
  };
  const calls = [];
  const outcome = await runtime.postRuntimeAdvanceWithReadback(original, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path).endsWith("/advance")) throw new TypeError("synthetic response lost before restart");
    return response(recovered);
  });
  assert.equal(outcome.status, "paused");
  assert.equal(outcome.session.state, "paused");
  assert.equal(outcome.session.grant.id, "");
  assert.equal(calls.filter((call) => call.init.method === "POST").length, 1);
});

test("unavailable exact-session readback stays UNKNOWN instead of retrying advance", async () => {
  const original = session();
  const calls = [];
  const outcome = await runtime.postRuntimeAdvanceWithReadback(original, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path).endsWith("/advance")) return response({ error: "synthetic server failure" }, 503);
    return response({ error: "synthetic status unavailable" }, 503);
  });
  assert.equal(outcome.status, "unknown");
  assert.deepEqual(calls.map((call) => call.init.method), ["POST", "GET"]);
});
