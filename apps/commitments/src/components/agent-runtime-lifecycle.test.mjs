import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let postRuntimeSessionAction;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  ({ postRuntimeSessionAction } = await vite.ssrLoadModule("/src/components/AgentRuntimePanel.tsx"));
});

after(async () => {
  await vite?.close();
});

test("panel consumer drives the exact scoped synthetic pause and resume route sequence", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  let session = {
    id: "session-synthetic-lifecycle",
    state: "queued",
    step: 0,
    context_scope: ["wake.reference", "event.metadata"],
    tool_scope: ["wake.status.read", "event.metadata.read"],
    grant: {
      id: "grant-synthetic-lifecycle",
      state: "active",
      context_scope: ["wake.reference", "event.metadata"],
      tool_scope: ["wake.status.read", "event.metadata.read"],
    },
  };
  const responses = [
    { ...session, state: "running" },
    { ...session, state: "running", step: 1 },
    { ...session, state: "paused", step: 1 },
    { ...session, state: "running", step: 1 },
    { ...session, state: "completed", step: 2, result: { status: "review_only", detail: "Synthetic review completed." } },
  ];
  globalThis.fetch = async (path, init) => {
    calls.push({ path: String(path), init });
    const result = responses.shift();
    assert.ok(result, "only the expected bounded lifecycle actions should be sent");
    return { ok: true, status: 200, json: async () => result };
  };
  try {
    for (const [index, action] of ["start", "advance", "pause", "resume", "advance"].entries()) {
      const updated = await postRuntimeSessionAction(session, action);
      assert.equal(updated.state, ["running", "running", "paused", "running", "completed"][index]);
      assert.deepEqual(updated.context_scope, session.context_scope);
      assert.deepEqual(updated.tool_scope, session.tool_scope);
      session = updated;
    }
    assert.equal(calls.length, 5);
    assert.deepEqual(calls.map(({ path }) => path), [
      "/api/v1/agent-runtime/sessions/session-synthetic-lifecycle/start",
      "/api/v1/agent-runtime/sessions/session-synthetic-lifecycle/advance",
      "/api/v1/agent-runtime/sessions/session-synthetic-lifecycle/pause",
      "/api/v1/agent-runtime/sessions/session-synthetic-lifecycle/resume",
      "/api/v1/agent-runtime/sessions/session-synthetic-lifecycle/advance",
    ]);
    for (const { init } of calls) {
      assert.equal(init.method, "POST");
      assert.equal(init.credentials, "same-origin");
      assert.deepEqual(JSON.parse(init.body), { grant_id: "grant-synthetic-lifecycle" });
    }
    assert.equal(responses.length, 0);
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("panel cancellation omits a grant body and revocation remains exact-grant-bound", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  const session = {
    id: "session-synthetic-terminal",
    state: "running",
    grant: { id: "grant-synthetic-terminal", state: "active" },
  };
  globalThis.fetch = async (path, init) => {
    calls.push({ path: String(path), init });
    const responseSession = calls.length === 1
      ? { ...session, state: "cancelled", grant: { ...session.grant, state: "revoked" } }
      : { ...session, grant: { ...session.grant, state: "revoked" } };
    return { ok: true, status: 200, json: async () => responseSession };
  };
  try {
    const cancelled = await postRuntimeSessionAction(session, "cancel");
    assert.equal(cancelled.state, "cancelled");
    assert.equal(cancelled.grant.state, "revoked");
    const revoked = await postRuntimeSessionAction(session, "revoke");
    assert.equal(revoked.grant.state, "revoked");
    assert.match(calls[0].path, /\/sessions\/session-synthetic-terminal\/cancel$/);
    assert.equal(calls[0].init.body, undefined);
    assert.match(calls[1].path, /\/sessions\/session-synthetic-terminal\/revoke$/);
    assert.deepEqual(JSON.parse(calls[1].init.body), { grant_id: "grant-synthetic-terminal" });
  } finally {
    globalThis.fetch = priorFetch;
  }
});
