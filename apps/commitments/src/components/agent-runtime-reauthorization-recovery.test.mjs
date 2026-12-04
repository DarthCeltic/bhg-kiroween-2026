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

function recoveredPausedSession() {
  const contextScope = ["wake.reference", "event.metadata"];
  const toolScope = ["wake.status.read", "event.metadata.read"];
  return {
    id: "agent-session-synthetic-reauth",
    wake_id: "wake-synthetic-reauth",
    event_id: "event-synthetic-reauth",
    agent_id: "synthetic-review-agent",
    state: "paused",
    step: 1,
    in_flight_step: 0,
    persistence_revision: 7,
    context_scope: contextScope,
    tool_scope: toolScope,
    grant: {
      id: "",
      state: "revoked",
      context_scope: contextScope,
      tool_scope: toolScope,
      granted_at: "2026-11-06T15:00:00Z",
      revoked_at: "2026-11-06T15:01:00Z",
    },
  };
}

function reauthorizedSession(previous, overrides = {}) {
  return {
    ...previous,
    persistence_revision: 8,
    grant: {
      id: "runtime-grant-synthetic-fresh",
      state: "active",
      context_scope: previous.context_scope,
      tool_scope: previous.tool_scope,
      granted_at: "2026-11-06T15:02:00Z",
    },
    ...overrides,
  };
}

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

test("lost reauthorization response is confirmed by exact session readback without a second grant POST", async () => {
  const session = recoveredPausedSession();
  const current = reauthorizedSession(session);
  const calls = [];
  const outcome = await runtime.postRuntimeReauthorizationWithReadback(session, true, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path).endsWith("/reauthorize")) {
      assert.equal(init.method, "POST");
      assert.deepEqual(JSON.parse(init.body), { confirm_exact_scope: true });
      throw new TypeError("synthetic response lost after fresh grant commit");
    }
    assert.equal(init.method, "GET");
    assert.equal(init.cache, "no-store");
    return jsonResponse(current);
  });

  assert.equal(outcome.status, "confirmed");
  assert.equal(outcome.session.id, session.id);
  assert.equal(outcome.session.state, "paused");
  assert.equal(outcome.session.persistence_revision, 8);
  assert.equal(outcome.session.grant.id, "runtime-grant-synthetic-fresh");
  assert.deepEqual(outcome.session.context_scope, session.context_scope);
  assert.deepEqual(outcome.session.tool_scope, session.tool_scope);
  assert.deepEqual(calls.map(({ path, init }) => [path, init.method]), [
    ["/api/v1/agent-runtime/sessions/agent-session-synthetic-reauth/reauthorize", "POST"],
    ["/api/v1/agent-runtime/sessions/agent-session-synthetic-reauth", "GET"],
  ]);
  assert.equal(calls.filter(({ init }) => init.method === "POST").length, 1);
});

test("valid direct reauthorization response still requires an exact session GET before Resume", async () => {
  const session = recoveredPausedSession();
  const calls = [];
  const outcome = await runtime.postRuntimeReauthorizationWithReadback(session, true, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    return jsonResponse(reauthorizedSession(session));
  });

  assert.equal(outcome.status, "confirmed");
  assert.equal(outcome.session.state, "paused");
  assert.equal(outcome.session.step, session.step);
  assert.deepEqual(outcome.session.context_scope, session.context_scope);
  assert.deepEqual(outcome.session.tool_scope, session.tool_scope);
  assert.deepEqual(calls.map(({ init }) => init.method), ["POST", "GET"]);
  assert.equal(calls[1].init.cache, "no-store");
  assert.equal(runtime.runtimeSessionActionAllowed(outcome.session, "resume"), true);
});

test("a valid grant POST with unavailable exact status remains locked and is never retried", async () => {
  const session = recoveredPausedSession();
  const calls = [];
  const outcome = await runtime.postRuntimeReauthorizationWithReadback(session, true, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (init.method === "POST") return jsonResponse(reauthorizedSession(session));
    throw new TypeError("exact session status unavailable");
  });
  assert.deepEqual(outcome, { status: "unknown" });
  assert.deepEqual(calls.map(({ init }) => init.method), ["POST", "GET"]);
  assert.equal(runtime.reauthorizationRecoveryBlocksAction("resume", true), true);
});

test("UNKNOWN reauthorization blocks runtime steps while preserving cancellation", () => {
  for (const action of ["start", "advance", "pause", "resume", "revoke"]) {
    assert.equal(runtime.reauthorizationRecoveryBlocksAction(action, true), true, `${action} remains locked`);
  }
  assert.equal(runtime.reauthorizationRecoveryBlocksAction("cancel", true), false, "owner can still stop the same session");
  assert.equal(runtime.reauthorizationRecoveryBlocksAction("advance", false), false, "resolved status no longer adds an uncertainty lock");
});

test("reauthorization without fresh exact-scope confirmation performs no request or readback", async () => {
  let calls = 0;
  await assert.rejects(runtime.postRuntimeReauthorizationWithReadback(recoveredPausedSession(), false, async () => {
    calls += 1;
    throw new Error("unexpected synthetic request");
  }), /confirm the exact stored scopes/i);
  assert.equal(calls, 0);
});

test("rendered revoked-grant confirmation binds the exact scope and stored revision across refresh", async () => {
  const reviewed = recoveredPausedSession();
  const key = runtime.runtimeReauthorizationReviewKey(reviewed);
  assert.ok(key);
  const renderControls = (current, confirmedKey) => renderToStaticMarkup(React.createElement(runtime.AgentRuntimeReauthorizationControls, {
    session: current, confirmedKey, disabled: false, onConfirm() {}, onReauthorize() {},
  }));
  const reviewedHTML = renderControls(reviewed, key);
  assert.match(reviewedHTML, /exact stored scopes/);
  assert.match(reviewedHTML, /type="checkbox" checked=""/);
  assert.doesNotMatch(reviewedHTML.match(/<button[^>]*>Reauthorize exact stored scope<\/button>/)?.[0] ?? "", /disabled/);

  const changedContext = ["wake.reference", "event.metadata", "source.content"];
  const changed = {
    ...reviewed,
    persistence_revision: reviewed.persistence_revision + 1,
    context_scope: changedContext,
    grant: { ...reviewed.grant, context_scope: changedContext },
  };
  assert.equal(changed.id, reviewed.id, "same session ID alone is not fresh owner review");
  assert.equal(runtime.runtimeReauthorizationReviewCurrent(changed, key), false);
  const changedHTML = renderControls(changed, key);
  assert.doesNotMatch(changedHTML, /type="checkbox" checked=""/);
  assert.match(changedHTML.match(/<button[^>]*>Reauthorize exact stored scope<\/button>/)?.[0] ?? "", /disabled/);
  assert.equal(runtime.runtimeReauthorizationReviewCurrent({ ...reviewed, persistence_revision: 8 }, key), false,
    "even the same scope needs a new review after a stored checkpoint advances");

  const calls = [];
  const fetcher = async (path, init = {}) => {
    calls.push({ path: String(path), method: init.method });
    return jsonResponse(reauthorizedSession(reviewed));
  };
  await assert.rejects(runtime.postReviewedRuntimeReauthorizationWithReadback(changed, key, fetcher), /scope changed after review/i);
  assert.equal(calls.length, 0, "stale UI review sends neither a reauthorization POST nor a status GET");
  const outcome = await runtime.postReviewedRuntimeReauthorizationWithReadback(reviewed, key, fetcher);
  assert.equal(outcome.status, "confirmed");
  assert.deepEqual(calls, [
    { path: "/api/v1/agent-runtime/sessions/agent-session-synthetic-reauth/reauthorize", method: "POST" },
    { path: "/api/v1/agent-runtime/sessions/agent-session-synthetic-reauth", method: "GET" },
  ]);
});

test("mismatched direct response and stale or changed-scope readback remain UNKNOWN without replay", async () => {
  const session = recoveredPausedSession();
  const wrongDirect = reauthorizedSession(session, { event_id: "event-other" });
  const staleReadback = reauthorizedSession(session, {
    event_id: "event-other",
    persistence_revision: 7,
    context_scope: ["wake.reference"],
    grant: {
      id: "runtime-grant-other",
      state: "active",
      context_scope: ["wake.reference"],
      tool_scope: ["wake.status.read"],
      granted_at: "2026-11-06T15:02:00Z",
    },
  });
  const calls = [];
  const outcome = await runtime.postRuntimeReauthorizationWithReadback(session, true, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    return jsonResponse(String(path).endsWith("/reauthorize") ? wrongDirect : staleReadback);
  });

  assert.deepEqual(outcome, { status: "unknown" });
  assert.equal(calls.filter(({ init }) => init.method === "POST").length, 1);
  assert.deepEqual(calls.map(({ init }) => init.method), ["POST", "GET"]);
});

test("unavailable readback preserves UNKNOWN, locks reauthorization and exposes a clear user notice", async () => {
  const session = recoveredPausedSession();
  const calls = [];
  const outcome = await runtime.postRuntimeReauthorizationWithReadback(session, true, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    if (String(path).endsWith("/reauthorize")) throw new TypeError("synthetic grant response lost");
    throw new TypeError("synthetic exact-session readback unavailable");
  });

  assert.deepEqual(outcome, { status: "unknown" });
  assert.equal(calls.length, 2);
  assert.equal(calls.filter(({ init }) => init.method === "POST").length, 1);
  const unresolved = { [session.id]: session };
  assert.deepEqual(runtime.clearResolvedReauthorizationUnknowns(unresolved, { sessions: [session] }), unresolved);
  assert.equal(runtime.runtimeSessionActionAllowed(session, "resume"), false, "stale revoked scope cannot resume while status is unknown");

  const markup = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeReauthorizationRecoveryNotice, { uncertain: true }));
  assert.match(markup, /role="alert"/);
  assert.match(markup, /Reauthorization outcome is UNKNOWN/);
  assert.match(markup, /Do not submit a second grant request/);
  assert.match(markup, /Refresh runtime status/);
  assert.equal(renderToStaticMarkup(React.createElement(runtime.AgentRuntimeReauthorizationRecoveryNotice, { uncertain: false })), "");
});

test("overview clears reauthorization uncertainty only for an exact newer active or terminal binding", () => {
  const session = recoveredPausedSession();
  const unresolved = { [session.id]: session };
  const mismatched = reauthorizedSession(session, { wake_id: "wake-other" });
  const stale = reauthorizedSession(session, { persistence_revision: 7 });
  const wrongGrantScope = reauthorizedSession(session, {
    grant: {
      id: "runtime-grant-wrong-scope",
      state: "active",
      context_scope: ["wake.reference"],
      tool_scope: session.tool_scope,
      granted_at: "2026-11-06T15:02:00Z",
    },
  });
  for (const candidate of [mismatched, stale, wrongGrantScope]) {
    assert.deepEqual(runtime.clearResolvedReauthorizationUnknowns(unresolved, { sessions: [candidate] }), unresolved);
  }

  assert.deepEqual(runtime.clearResolvedReauthorizationUnknowns(unresolved, { sessions: [reauthorizedSession(session)] }), {});
  const cancelled = {
    ...session,
    state: "cancelled",
    persistence_revision: 8,
    grant: { ...session.grant, state: "revoked", revoked_at: "2026-11-06T15:03:00Z" },
  };
  assert.deepEqual(runtime.clearResolvedReauthorizationUnknowns(unresolved, { sessions: [cancelled] }), {});
});

test("recovered paused session needs exact GET, explicit scope review, and a separate Resume action", async () => {
  const paused = recoveredPausedSession();
  const review = runtime.runtimeReauthorizationReviewKey(paused);
  const controls = renderToStaticMarkup(React.createElement(runtime.AgentRuntimeReauthorizationControls, {
    session: paused, confirmedKey: review, disabled: false, onConfirm() {}, onReauthorize() {},
  }));
  assert.match(controls, /exact session status read must confirm that grant before Resume/);
  assert.match(controls, /no adapter step runs during reauthorization/);
  assert.match(renderToStaticMarkup(React.createElement(runtime.AgentRuntimeRecoveryNotice, { session: paused })), /No adapter step was replayed/);
  const renderResume = (session, disabled = false) => renderToStaticMarkup(React.createElement(runtime.AgentRuntimeResumeControl, {
    session, disabled, onResume() {},
  }));
  assert.equal(renderResume(paused), "", "revoked recovered checkpoint cannot offer Resume");
  assert.equal(runtime.runtimeSessionActionAllowed(paused, "resume"), false);

  const granted = reauthorizedSession(paused);
  const running = { ...granted, state: "running", persistence_revision: 9 };
  const calls = [];
  const fetcher = async (path, init = {}) => {
    calls.push({ path: String(path), method: init.method, cache: init.cache, body: init.body });
    if (String(path).endsWith("/reauthorize")) {
      assert.deepEqual(JSON.parse(init.body), { confirm_exact_scope: true });
      throw new TypeError("synthetic grant response lost after commit");
    }
    if (String(path).endsWith("/resume")) {
      assert.deepEqual(JSON.parse(init.body), { grant_id: granted.grant.id });
      throw new TypeError("synthetic resume response lost after checkpoint");
    }
    assert.equal(init.method, "GET");
    assert.equal(init.cache, "no-store");
    return jsonResponse(calls.some(({ path: callPath }) => callPath.endsWith("/resume")) ? running : granted);
  };

  const reauthorization = await runtime.postReviewedRuntimeReauthorizationWithReadback(paused, review, fetcher);
  assert.equal(reauthorization.status, "confirmed");
  assert.equal(reauthorization.session.state, "paused");
  assert.equal(reauthorization.session.grant.id, granted.grant.id);
  assert.deepEqual(reauthorization.session.context_scope, paused.context_scope);
  assert.deepEqual(reauthorization.session.tool_scope, paused.tool_scope);
  assert.equal(runtime.runtimeSessionActionAllowed(reauthorization.session, "resume"), true);
  assert.match(renderResume(reauthorization.session), /<button type="button">Resume<\/button>/);
  assert.match(renderResume(reauthorization.session, true), /disabled=""/);
  assert.match(renderResume({ ...reauthorization.session, grant: { ...reauthorization.session.grant, tool_scope: ["wake.status.read"] } }), /disabled=""/,
    "a misbound fresh grant cannot unlock the mounted Resume control");
  assert.match(runtime.runtimeLifecycleMessage(reauthorization.session), /No adapter step runs/);

  const resumed = await runtime.postRuntimeLifecycleActionWithReadback(reauthorization.session, "resume", fetcher);
  assert.equal(resumed.stateConfirmed, true);
  assert.equal(resumed.session.state, "running");
  assert.equal(resumed.session.step, paused.step, "Resume must not advance or replay the synthetic adapter");
  assert.deepEqual(resumed.session.context_scope, paused.context_scope);
  assert.deepEqual(resumed.session.tool_scope, paused.tool_scope);
  assert.deepEqual(calls.map(({ method }) => method), ["POST", "GET", "POST", "GET"]);
  assert.ok(calls.every(({ path }) => path.startsWith(`/api/v1/agent-runtime/sessions/${paused.id}`)));
});

test("uncertain reauthorization cannot be released by a stale overview or misbound exact GET", async () => {
  const paused = recoveredPausedSession();
  const active = reauthorizedSession(paused);
  const oldOverview = { retention: "privatepersonal_candidate_unqualified", recovery: "restart_recovery_candidate_unqualified", sessions: [paused] };
  const pending = { [paused.id]: paused };
  const calls = [];
  const misbound = await runtime.reconcileRuntimeReauthorizationUnknowns(oldOverview, pending, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    return jsonResponse({ ...active, wake_id: "wake-other" });
  });
  assert.deepEqual(misbound.unresolved, pending);
  assert.equal(misbound.overview.sessions[0].grant.state, "revoked");
  assert.equal(runtime.reauthorizationRecoveryBlocksAction("resume", true), true);
  const recovered = await runtime.reconcileRuntimeReauthorizationUnknowns(oldOverview, pending, async (path, init = {}) => {
    calls.push({ path: String(path), init });
    return jsonResponse(active);
  });
  assert.deepEqual(recovered.unresolved, {});
  assert.equal(recovered.overview.sessions[0].grant.id, active.grant.id);
  assert.equal(recovered.overview.sessions[0].persistence_revision, 8);
  assert.deepEqual(calls.map(({ path, init }) => [path, init.method, init.cache]), [
    [`/api/v1/agent-runtime/sessions/${paused.id}`, "GET", "no-store"],
    [`/api/v1/agent-runtime/sessions/${paused.id}`, "GET", "no-store"],
  ]);
});

test("a confirmed grant stays locked when a later overview or exact GET regresses below its verified revision", async () => {
  const paused = recoveredPausedSession();
  const confirmed = reauthorizedSession(paused, { persistence_revision: 9 });
  const overview = { retention: "privatepersonal_candidate_unqualified", recovery: "restart_recovery_candidate_unqualified", sessions: [paused] };
  const pending = { [paused.id]: paused };
  const minimum = { [paused.id]: confirmed.persistence_revision };
  const stale = await runtime.reconcileRuntimeReauthorizationUnknowns(overview, pending, async (_path, init = {}) => {
    assert.equal(init.method, "GET");
    return jsonResponse(reauthorizedSession(paused));
  }, minimum);
  assert.deepEqual(stale.unresolved, pending);
  assert.equal(runtime.runtimeSessionForDisplay(stale.overview.sessions[0], { reauthorization: paused }).grant.id, "");
  const current = await runtime.reconcileRuntimeReauthorizationUnknowns(overview, pending, async (_path, init = {}) => {
    assert.equal(init.method, "GET");
    return jsonResponse(confirmed);
  }, minimum);
  assert.deepEqual(current.unresolved, {});
  assert.equal(current.overview.sessions[0].grant.id, confirmed.grant.id);
  assert.equal(current.overview.sessions[0].persistence_revision, 9);
});
