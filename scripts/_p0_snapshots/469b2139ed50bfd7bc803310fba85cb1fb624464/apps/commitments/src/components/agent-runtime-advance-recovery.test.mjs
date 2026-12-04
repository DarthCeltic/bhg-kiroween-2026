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
