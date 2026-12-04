import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let applyLatestRuntimeOverviewRead;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  ({ applyLatestRuntimeOverviewRead } = await vite.ssrLoadModule("/src/components/AgentRuntimePanel.tsx"));
});

after(async () => {
  await vite?.close();
});

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

function overviewHarness() {
  const sequence = { current: 0 };
  const state = { overview: null, error: "" };
  const refresh = (load) => {
    state.error = "";
    return applyLatestRuntimeOverviewRead(sequence, load, (result) => {
      if (result.status === "loaded") {
        state.overview = result.overview;
      } else {
        state.overview = null;
        state.error = result.cause instanceof Error ? result.cause.message : "The session runtime is unavailable.";
      }
    });
  };
  return { refresh, sequence, state };
}

test("post-action runtime status wins over a late initial overview", async () => {
  const { refresh, state } = overviewHarness();
  const initialRead = deferred();
  const postActionRead = deferred();
  const earlierRefresh = refresh(() => initialRead.promise);
  const newerRefresh = refresh(() => postActionRead.promise);
  const currentOverview = {
    retention: "process_session_only",
    recovery: "not_recovered_after_restart",
    sessions: [{
      id: "session-synthetic-cancelled",
      state: "cancelled",
      context_scope: ["wake.reference", "event.metadata"],
      tool_scope: ["wake.status.read", "event.metadata.read"],
      grant: { id: "", state: "revoked" },
    }],
  };

  postActionRead.resolve(currentOverview);
  assert.equal(await newerRefresh, true);
  initialRead.resolve({
    retention: "process_session_only",
    recovery: "not_recovered_after_restart",
    sessions: [{ id: "session-synthetic-cancelled", state: "running", context_scope: ["wake.reference"], tool_scope: ["wake.status.read"] }],
  });
  assert.equal(await earlierRefresh, false);

  assert.equal(state.overview, currentOverview);
  assert.equal(state.overview.sessions[0].state, "cancelled");
  assert.equal(state.overview.sessions[0].grant.state, "revoked");
  assert.equal(state.error, "");
});

test("an older refresh error cannot clear a newer completed overview", async () => {
  const { refresh, state } = overviewHarness();
  const manualRead = deferred();
  const actionRead = deferred();
  const olderRefresh = refresh(() => manualRead.promise);
  const newerRefresh = refresh(() => actionRead.promise);
  const currentOverview = { retention: "process_session_only", sessions: [{ id: "session-synthetic-completed", state: "completed" }] };

  actionRead.resolve(currentOverview);
  assert.equal(await newerRefresh, true);
  manualRead.reject(new Error("stale refresh failed"));
  assert.equal(await olderRefresh, false);
  assert.equal(state.overview, currentOverview);
  assert.equal(state.error, "");
});

test("the newest refresh error wins over an older successful response", async () => {
  const { refresh, state } = overviewHarness();
  const initialRead = deferred();
  const newestRead = deferred();
  const olderRefresh = refresh(() => initialRead.promise);
  const newestRefresh = refresh(() => newestRead.promise);

  newestRead.reject(new Error("newest runtime failure"));
  assert.equal(await newestRefresh, true);
  initialRead.resolve({ retention: "process_session_only", sessions: [{ id: "stale-session", state: "queued" }] });
  assert.equal(await olderRefresh, false);
  assert.equal(state.overview, null);
  assert.equal(state.error, "newest runtime failure");
});

test("unmount invalidation prevents a pending overview from applying", async () => {
  const { refresh, sequence, state } = overviewHarness();
  const pending = deferred();
  let applies = 0;
  const request = applyLatestRuntimeOverviewRead(sequence, () => pending.promise, () => { applies += 1; });

  sequence.current += 1;
  pending.resolve({ sessions: [{ id: "late-session", state: "running" }] });
  assert.equal(await request, false);
  assert.equal(applies, 0);
  assert.equal(state.overview, null);
});
