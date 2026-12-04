import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let component;
let egressPanel;
let runtime;
let lifecycle;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  component = await vite.ssrLoadModule("/src/components/TaskContextEgressWorkspace.tsx");
  egressPanel = await vite.ssrLoadModule("/src/components/TaskContextEgressPanel.tsx");
  runtime = await vite.ssrLoadModule("/src/components/AgentRuntimePanel.tsx");
  lifecycle = await vite.ssrLoadModule("/src/components/task-context-egress-lifecycle.ts");
});

after(async () => {
  await vite?.close();
});

test("packet selection accepts source-only or assertion-only review", () => {
  assert.equal(component.hasTaskContextSelection([], []), false);
  assert.equal(component.hasTaskContextSelection(["source-1"], []), true);
  assert.equal(component.hasTaskContextSelection([], [{ assertion_id: "assertion-1", assertion_version: 1 }]), true);
});

test("workspace explains that assertion quotes and full source are separate selections", () => {
  const markup = renderToStaticMarkup(React.createElement(component.TaskContextEgressWorkspace, {
    sources: [{ id: "source-1", filename: "synthetic.txt" }],
    assertions: [{ id: "assertion-1", version: 1, source_id: "source-1", predicate: "term", value: "value" }],
    model: { name: "qwen-local", digest: "a".repeat(64) },
  }));
  assert.match(markup, /source versions and\/or owner-accepted assertion passages/);
  assert.match(markup, /full source text is included only when you select that source/);
});

test("workspace only offers a running source-scoped session and binds its current grant into the request", () => {
  const active = {
    id: "agent-session-running",
    agent_id: "agent-synthetic",
    state: "running",
    in_flight_step: 0,
    context_scope: ["wake.reference", "source.content"],
    tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: "runtime-grant-current", state: "active" },
  };
  const queued = { ...active, id: "agent-session-queued", state: "queued" };
  const wrongScope = { ...active, id: "agent-session-metadata-only", context_scope: ["wake.reference"], tool_scope: ["wake.status.read"] };
  const revoked = { ...active, id: "agent-session-revoked", grant: { id: "", state: "revoked", revoked_at: "2026-11-04T18:00:00Z" } };
  const loading = component.reduceTaskContextWorkspace(component.initialTaskContextWorkspaceState(), { type: "sessions-loading", requestID: 1 });
  const loaded = component.reduceTaskContextWorkspace(loading, { type: "sessions-loaded", requestID: 1, sessions: [active, queued, wrongScope, revoked] });
  assert.deepEqual(loaded.sessions.map((session) => session.id), [active.id]);
  assert.deepEqual(component.buildTaskContextEgressSelection(active, "2026-11-04", ["src-b", "src-a"], []), {
    task_id: active.id,
    session_grant_id: active.grant.id,
    effective_date: "2026-11-04",
    source_ids: ["src-a", "src-b"],
    assertions: [],
  });
});

test("runtime lifecycle notice matches the exact selected session and runtime grant", () => {
  const session = {
    id: "agent-session-selected",
    agent_id: "agent-synthetic",
    state: "running",
    context_scope: ["wake.reference", "source.content"],
    tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: "runtime-grant-current", state: "active" },
  };
  let state = component.reduceTaskContextWorkspace(component.initialTaskContextWorkspaceState(), { type: "sessions-loading", requestID: 1 });
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loaded", requestID: 1, sessions: [session] });
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: session.id });
  const invalidated = component.reduceTaskContextWorkspace(state, {
    type: "runtime-invalidated",
    detail: { task_id: session.id, session_grant_id: session.grant.id, action: "cancel" },
  });
  assert.match(invalidated.lifecycleMessage, /Cancellation was requested/);
  assert.match(invalidated.lifecycleMessage, /Only session, grant, and packet references are retained/);
  assert.equal(invalidated.lifecyclePending, true, "the parent cannot unmount the panel before exact egress invalidation resolves");
  const resolved = component.reduceTaskContextWorkspace(invalidated, {
    type: "runtime-invalidation-resolved",
    detail: { task_id: session.id, session_grant_id: session.grant.id, status: "revoked" },
  });
  assert.equal(resolved.lifecyclePending, false);
  assert.match(resolved.lifecycleMessage, /You may refresh eligible tasks now/);
  const unresolved = component.reduceTaskContextWorkspace(invalidated, {
    type: "runtime-invalidation-resolved",
    detail: { task_id: session.id, session_grant_id: session.grant.id, status: "unknown" },
  });
  assert.equal(unresolved.lifecyclePending, true, "an unknown revoke result keeps refresh locked");
  assert.equal(component.reduceTaskContextWorkspace(state, {
    type: "runtime-invalidated",
    detail: { task_id: session.id, session_grant_id: "replaced-runtime-grant", action: "revoke" },
  }), state, "an event for a different grant must not invalidate the selected session");
});

test("clearing source selection does not unlock refresh while the prior active egress grant revoke is delayed", async () => {
  const session = {
    id: "agent-session-cleared-selection",
    agent_id: "agent-synthetic",
    state: "running",
    context_scope: ["wake.reference", "source.content"],
    tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: "runtime-grant-current", state: "active" },
  };
  let state = component.reduceTaskContextWorkspace(component.initialTaskContextWorkspaceState(), { type: "sessions-loading", requestID: 1 });
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loaded", requestID: 1, sessions: [session] });
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: session.id });
  state = component.reduceTaskContextWorkspace(state, { type: "source-toggled", sourceID: "source-synthetic-1" });
  state = component.reduceTaskContextWorkspace(state, { type: "source-toggled", sourceID: "source-synthetic-1" });
  assert.deepEqual(state.sourceIDs, [], "the parent selection is cleared while the selected runtime task remains mounted");

  const consent = {
    task_id: session.id,
    session_grant_id: session.grant.id,
    packet_sha256: "a".repeat(64),
    grant: { id: "egress-grant-prior-active", status: "granted" },
  };
  const guard = new lifecycle.TaskContextEgressLifecycleGuard(session.id, session.grant.id);
  const target = new EventTarget();
  let resolveDelete;
  let panelInvalidation;
  target.addEventListener(lifecycle.TASK_CONTEXT_EGRESS_RUNTIME_INVALIDATION_EVENT, (event) => {
    panelInvalidation = egressPanel.invalidateTaskContextEgressRuntimeBinding(
      event.detail,
      guard,
      { key: "prior-source-selection", value: consent },
      async (grantID) => {
        assert.equal(grantID, consent.grant.id);
        await new Promise((resolve) => { resolveDelete = resolve; });
      },
    );
  }, { once: true });

  assert.equal(runtime.signalTaskContextEgressRuntimeAction(session, "cancel", target), true);
  const detail = { task_id: session.id, session_grant_id: session.grant.id, action: "cancel" };
  state = component.reduceTaskContextWorkspace(state, { type: "runtime-invalidated", detail });
  assert.equal(state.lifecyclePending, true);
  let revokeSettled = false;
  panelInvalidation.then(() => { revokeSettled = true; });
  await Promise.resolve();
  assert.equal(revokeSettled, false, "the parent must not infer invalidation from the empty source selection");
  assert.equal(state.lifecyclePending, true, "refresh stays locked during the exact grant DELETE");

  resolveDelete();
  const notice = await panelInvalidation;
  assert.equal(notice.status, "revoked");
  state = component.reduceTaskContextWorkspace(state, {
    type: "runtime-invalidation-resolved",
    detail: { task_id: session.id, session_grant_id: session.grant.id, status: notice.status },
  });
  assert.equal(state.lifecyclePending, false, "the panel result is the only event that unlocks refresh");
});

test("workspace preserves a valid exact current source and assertion selection", () => {
  const session = {
    id: "agent-session-current",
    agent_id: "agent-synthetic",
    state: "running",
    context_scope: ["wake.reference", "source.content"],
    tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: "runtime-grant-current", state: "active" },
  };
  const sources = [{ id: "source-current", filename: "synthetic.txt" }];
  const assertions = [{ id: "assertion-current", version: 3, source_id: "source-current", predicate: "amount", value: "$17" }];
  const resolved = component.resolveTaskContextEgressWorkspaceSelection(
    session,
    "2026-11-05",
    ["source-current"],
    [{ assertion_id: "assertion-current", assertion_version: 3 }],
    sources,
    assertions,
  );
  assert.equal(resolved.problem, null);
  assert.deepEqual(resolved.selection.source_ids, ["source-current"]);
  assert.deepEqual(resolved.selection.assertions, [{ assertion_id: "assertion-current", assertion_version: 3 }]);
});

test("workspace blocks a removed source or changed assertion version and never passes the stale choice to the egress panel", () => {
  const session = {
    id: "agent-session-current",
    agent_id: "agent-synthetic",
    state: "running",
    context_scope: ["wake.reference", "source.content"],
    tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: "runtime-grant-current", state: "active" },
  };
  const currentSources = [{ id: "source-current", filename: "synthetic.txt" }];
  const currentAssertions = [{ id: "assertion-current", version: 4, source_id: "source-current", predicate: "amount", value: "$18" }];

  const removedSource = component.resolveTaskContextEgressWorkspaceSelection(
    session, "2026-11-05", ["source-removed"], [], currentSources, currentAssertions,
  );
  assert.match(removedSource.problem, /Evidence changed/);
  assert.deepEqual(removedSource.selection.source_ids, []);
  assert.deepEqual(removedSource.selection.assertions, []);

  const oldAssertion = component.resolveTaskContextEgressWorkspaceSelection(
    session, "2026-11-05", [], [{ assertion_id: "assertion-current", assertion_version: 3 }], currentSources, currentAssertions,
  );
  assert.match(oldAssertion.problem, /Evidence changed/);
  assert.deepEqual(oldAssertion.selection.source_ids, []);
  assert.deepEqual(oldAssertion.selection.assertions, []);
});

test("workspace rejects duplicate selections and enforces the API source and passage bounds", () => {
  const source = { id: "source-current", filename: "synthetic.txt" };
  const assertion = { id: "assertion-current", version: 1, source_id: source.id, predicate: "amount", value: "$17" };
  assert.match(component.validateTaskContextWorkspaceSelection([source.id, source.id], [], [source], [assertion]), /malformed/);
  assert.match(component.validateTaskContextWorkspaceSelection([], [
    { assertion_id: assertion.id, assertion_version: 1 },
    { assertion_id: assertion.id, assertion_version: 1 },
  ], [source], [assertion]), /malformed or contains a duplicate/);
  assert.match(component.validateTaskContextWorkspaceSelection(
    Array.from({ length: 51 }, (_, index) => `source-${index}`), [],
    Array.from({ length: 51 }, (_, index) => ({ id: `source-${index}`, filename: `${index}.txt` })), [],
  ), /50 source versions/);
  assert.match(component.validateTaskContextWorkspaceSelection([], [],
    Array.from({ length: 251 }, (_, index) => ({ id: `source-${index}`, filename: `${index}.txt` })), []),
  /250-source preview limit/);
  assert.match(component.validateTaskContextWorkspaceSelection([], Array.from({ length: 101 }, (_, index) => ({
    assertion_id: `assertion-${index}`, assertion_version: 1,
  })), [source], Array.from({ length: 101 }, (_, index) => ({
    id: `assertion-${index}`, version: 1, source_id: source.id, predicate: "amount", value: "$17",
  }))), /100 assertion passages/);
});

test("workspace can clear an obsolete selection before choosing current evidence", () => {
  let state = component.initialTaskContextWorkspaceState();
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: "synthetic-session" });
  state = { ...state, sourceIDs: ["removed-source"], assertionSelections: [{ assertion_id: "old-assertion", assertion_version: 2 }] };
  state = component.reduceTaskContextWorkspace(state, { type: "selection-cleared" });
  assert.deepEqual(state.sourceIDs, []);
  assert.deepEqual(state.assertionSelections, []);
});
