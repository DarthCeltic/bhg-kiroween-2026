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

function runningSession() {
  return {
    id: "session-synthetic-terminal-review",
    wake_id: "wake-synthetic-terminal-review",
    event_id: "event-synthetic-terminal-review",
    agent_id: "synthetic-review-agent",
    state: "running",
    step: 1,
    in_flight_step: 2,
    persistence_revision: 8,
    context_scope: ["wake.reference", "event.metadata"],
    tool_scope: ["wake.status.read", "event.metadata.read"],
    grant: {
      id: "grant-synthetic-terminal-review",
      state: "active",
      context_scope: ["wake.reference", "event.metadata"],
      tool_scope: ["wake.status.read", "event.metadata.read"],
    },
  };
}

test("lost cancel response resolves by exact readback and terminal UI blocks redispatch", async () => {
  const original = runningSession();
  const cancelled = {
    ...original,
    state: "cancelled",
    in_flight_step: 0,
    persistence_revision: 9,
    grant: { ...original.grant, state: "revoked" },
  };
  const calls = [];
  const outcome = await runtime.postRuntimeCancellationAndReadback(original, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path).endsWith("/cancel")) {
      assert.equal(init.method, "POST");
      assert.equal(init.body, undefined, "cancellation must not carry or replace a grant");
      assert.equal(init.credentials, "same-origin");
      throw new TypeError("synthetic cancel response dropped after server commit");
    }
    assert.equal(String(path), "/api/v1/agent-runtime");
    assert.equal(init.method, "GET", "lost cancellation is reconciled only by readback");
    return new Response(JSON.stringify({ sessions: [cancelled] }), { status: 200 });
  });

  assert.equal(outcome.status, "terminal");
  assert.equal(outcome.session.id, original.id);
  assert.equal(outcome.session.state, "cancelled");
  assert.equal(outcome.session.grant.state, "revoked");
  assert.deepEqual(calls.map(({ path }) => path), [
    "/api/v1/agent-runtime/sessions/session-synthetic-terminal-review/cancel",
    "/api/v1/agent-runtime",
  ]);
  assert.ok(calls.every(({ path }) => path.startsWith("/api/v1/agent-runtime")), "runtime recovery must not call a provider or external-write route");

  for (const action of ["start", "advance", "pause", "resume", "cancel", "revoke"]) {
    assert.equal(runtime.runtimeSessionActionAllowed(outcome.session, action), false, `${action} must stay disabled for a cancelled checkpoint`);
  }
  await assert.rejects(runtime.postRuntimeSessionAction(outcome.session, "advance", async () => {
    calls.push({ path: "unexpected", init: {} });
    throw new Error("terminal redispatch must not reach fetch");
  }), /session no longer permits that action/i);
  assert.equal(calls.length, 2, "terminal state must not replay an adapter step");

  const markup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: outcome.session }));
  assert.match(markup, /role="status"/);
  assert.match(markup, /Session cancelled/);
  assert.match(markup, /process-session grant is revoked/);
  assert.match(markup, /Exact context scope: wake\.reference, event\.metadata/);
  assert.match(markup, /Exact read-only tool scope: wake\.status\.read, event\.metadata\.read/);
  assert.match(markup, /Runtime grant: revoked/);
  assert.doesNotMatch(markup, /<button|provider body|PRIVATE-LATE-RESULT/);
});

test("terminal UI withholds contradictory late results and disallowed controls", () => {
  const cancelledWithLateResult = {
    ...runningSession(),
    state: "cancelled",
    in_flight_step: 0,
    grant: { ...runningSession().grant, state: "revoked" },
    result: { status: "review_only", detail: "PRIVATE-LATE-RESULT" },
  };
  assert.equal(runtime.runtimeSessionResultForDisplay(cancelledWithLateResult), null);
  assert.match(runtime.runtimeSessionTerminalMessage(cancelledWithLateResult), /inconsistent/);
  const cancelledMarkup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: cancelledWithLateResult }));
  assert.match(cancelledMarkup, /role="alert"/);
  assert.doesNotMatch(cancelledMarkup, /PRIVATE-LATE-RESULT/);

  const failed = {
    ...runningSession(),
    state: "failed",
    in_flight_step: 0,
    failure_code: "synthetic_step_failed",
    grant: { ...runningSession().grant, state: "revoked" },
  };
  const failedMarkup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: failed }));
  assert.match(failedMarkup, /role="alert"/);
  assert.match(failedMarkup, /Session stopped safely: synthetic_step_failed/);
  assert.match(failedMarkup, /Exact context scope: wake\.reference, event\.metadata/);
  assert.equal(runtime.runtimeSessionResultForDisplay(failed), null);

  const unknownFailure = { ...failed, failure_code: "private-or-unrecognized-diagnostic" };
  const unknownFailureMarkup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: unknownFailure }));
  assert.match(unknownFailureMarkup, /Session failed safely/);
  assert.doesNotMatch(unknownFailureMarkup, /private-or-unrecognized-diagnostic/);

  const completed = {
    ...failed,
    state: "completed",
    step: 2,
    failure_code: undefined,
    result: { status: "review_only", detail: "Synthetic review finished." },
    grant: { ...failed.grant, state: "active" },
  };
  assert.equal(runtime.runtimeSessionResultForDisplay(completed).detail, "Synthetic review finished.");
  assert.equal(runtime.runtimeSessionCanRenderRevokeControl(completed), false, "the panel must not show a terminal action that the runtime will reject");
  assert.equal(runtime.runtimeSessionActionAllowed(completed, "revoke"), false);

  const incomplete = { ...completed, in_flight_step: 1 };
  assert.equal(runtime.runtimeSessionResultForDisplay(incomplete), null);
  assert.match(runtime.runtimeSessionTerminalMessage(incomplete), /incomplete/);
});
