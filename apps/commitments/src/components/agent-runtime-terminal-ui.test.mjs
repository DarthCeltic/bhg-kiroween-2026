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
  assert.match(markup, /Exact tool scope: wake\.status\.read, event\.metadata\.read/);
  assert.match(markup, /Runtime grant: revoked/);
  assert.doesNotMatch(markup, /<button|provider body|PRIVATE-LATE-RESULT/);
});

test("lost cancellation visibly distinguishes cancelled from completed or failed exact readback", async () => {
  const original = runningSession();
  const cases = [
    ["cancelled", { ...original, state: "cancelled", in_flight_step: 0,
      grant: { ...original.grant, state: "revoked" } }, /session is cancelled and its grant is revoked/i],
    ["completed", { ...original, state: "completed", step: 2, in_flight_step: 0,
      result: { status: "review_only", detail: "Synthetic review finished." } },
    /session completed; cancellation was not confirmed/i],
    ["failed", { ...original, state: "failed", in_flight_step: 0,
      grant: { ...original.grant, state: "revoked" }, failure_code: "synthetic_step_failed" },
    /session failed; cancellation was not confirmed/i],
  ];
  for (const [label, terminal, expectedNotice] of cases) {
    terminal.persistence_revision = original.persistence_revision + 1;
    const calls = [];
    const outcome = await runtime.postRuntimeCancellationAndReadback(original, async (path, init = {}) => {
      calls.push({ path: String(path), method: init.method, cache: init.cache });
      if (init.method === "POST") throw new TypeError("synthetic cancel response lost after a terminal race");
      return new Response(JSON.stringify({ sessions: [terminal] }), { status: 200 });
    });
    assert.equal(outcome.status, "terminal", label);
    assert.equal(outcome.session.state, label);
    const notice = runtime.runtimeCancellationTerminalReadbackMessage(outcome.session);
    assert.match(notice, expectedNotice, label);
    assert.doesNotMatch(notice, /Cancellation accepted|PRIVATE-LATE-RESULT/);
    const markup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: outcome.session }));
    assert.match(markup, /Exact context scope: wake\.reference, event\.metadata/);
    assert.match(markup, /Exact tool scope: wake\.status\.read, event\.metadata\.read/);
    assert.equal(runtime.runtimeSessionActionAllowed(outcome.session, "advance"), false);
    assert.deepEqual(calls, [
      { path: "/api/v1/agent-runtime/sessions/session-synthetic-terminal-review/cancel", method: "POST", cache: undefined },
      { path: "/api/v1/agent-runtime", method: "GET", cache: "no-store" },
    ], "terminal reconciliation performs one fresh local overview read with exact session binding and no step replay");
  }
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

test("revoked exact grant cannot turn a late completed adapter result into a verified checkpoint", async () => {
  const original = runningSession();
  const late = {
    ...original,
    state: "completed",
    step: 2,
    in_flight_step: 0,
    persistence_revision: original.persistence_revision + 1,
    grant: { ...original.grant, state: "revoked", revoked_at: "2026-11-08T12:01:00Z" },
    result: { status: "review_only", detail: "PRIVATE-LATE-ADAPTER-RESULT" },
  };
  assert.equal(runtime.runtimeSessionResultForDisplay(late), null);
  const markup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: late }));
  assert.match(markup, /incomplete|inconsistent/);
  assert.doesNotMatch(markup, /PRIVATE-LATE-ADAPTER-RESULT|<button/);

  const actionCases = [
    ["cancel", runtime.postRuntimeCancellationAndReadback, "/cancel"],
    ["revoke", (session, fetcher) => runtime.postRuntimeLifecycleActionWithReadback(session, "revoke", fetcher), "/revoke"],
    ["advance", runtime.postRuntimeAdvanceWithReadback, "/advance"],
  ];
  for (const [label, run, suffix] of actionCases) {
    const calls = [];
    const outcome = await run(original, async (path, init = {}) => {
      const url = String(path);
      calls.push({ url, method: init.method, cache: init.cache });
      if (init.method === "POST") throw new TypeError("synthetic response lost after revocation");
      assert.equal(init.method, "GET");
      return Response.json(label === "cancel" ? { sessions: [late] } : late);
    });
    assert.equal(label === "revoke" ? outcome.stateConfirmed : outcome.status === "terminal" || outcome.status === "advanced", false,
      `${label} must require a fresh consistent exact scoped readback before exposing any result`);
    assert.deepEqual(calls.map(({ method }) => method), label === "advance" ? ["GET"] : ["POST", "GET"],
      `${label} cannot replay an adapter step`);
    if (label !== "advance") assert.ok(calls[0].url.endsWith(suffix));
    assert.equal(calls.at(-1).cache, "no-store");
    assert.ok(calls.every(({ url }) => url.startsWith("/api/v1/agent-runtime")), "no Passport or provider write");
  }

  const recovered = { ...original, state: "completed", step: 2, in_flight_step: 0,
    persistence_revision: late.persistence_revision + 1,
    grant: { ...original.grant, id: "", state: "revoked", revoked_at: "2026-11-08T12:02:00Z" },
    result: { status: "review_only", detail: "Synthetic stored review." } };
  assert.equal(runtime.runtimeSessionResultForDisplay(recovered)?.status, "review_only",
    "a completed checkpoint recovered after restart has a cleared process grant ID");
  assert.match(runtime.runtimeSessionTerminalMessage(recovered), /unqualified local store/);
  assert.match(runtime.runtimeSessionTerminalMessage(recovered), /No adapter step was replayed/);
  assert.equal(runtime.runtimeSessionResultForDisplay({ ...recovered,
    result: { status: "accepted", detail: "Synthetic model-asserted fact." } }), null,
    "a runtime result cannot self-assert an accepted or saved fact");
});

test("revoked cancelled checkpoint remains truthful while its adapter step unwinds", () => {
  const cancelledWhileUnwinding = {
    ...runningSession(),
    state: "cancelled",
    in_flight_step: 2,
    grant: { ...runningSession().grant, state: "revoked" },
  };

  assert.equal(
    runtime.runtimeSessionTerminalMessage(cancelledWhileUnwinding),
    "Session cancelled while synthetic step 2 unwinds. Its grant is revoked; any late result will be discarded and no further adapter steps can run.",
  );
  assert.equal(runtime.runtimeSessionResultForDisplay(cancelledWhileUnwinding), null);
  const markup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: cancelledWhileUnwinding }));
  assert.match(markup, /role="status"/);
  assert.match(markup, /Session cancelled while synthetic step 2 unwinds/);
  assert.match(markup, /Runtime grant: revoked/);
  assert.doesNotMatch(markup, /role="alert"|<button|PRIVATE-LATE-RESULT/);

  for (const [label, override] of [
    ["out-of-range step", { in_flight_step: 3 }],
    ["unrevoked grant", { grant: { ...cancelledWhileUnwinding.grant, state: "active" } }],
    ["contradictory result", { result: { status: "review_only", detail: "PRIVATE-LATE-RESULT" } }],
  ]) {
    const inconsistent = { ...cancelledWhileUnwinding, ...override };
    assert.match(runtime.runtimeSessionTerminalMessage(inconsistent), /inconsistent/, label);
    const inconsistentMarkup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeTerminalStatus, { session: inconsistent }));
    assert.match(inconsistentMarkup, /role="alert"/, `${label} must remain fail-closed`);
    assert.doesNotMatch(inconsistentMarkup, /PRIVATE-LATE-RESULT/, `${label} must not expose a contradictory result`);
  }
});
