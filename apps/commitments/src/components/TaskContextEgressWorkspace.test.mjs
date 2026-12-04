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

test("workspace exposes exact source and accepted assertion digests for review when provided", () => {
  const sourceSHA = "a".repeat(64);
  const assertionSHA = "b".repeat(64);
  const markup = renderToStaticMarkup(React.createElement(component.TaskContextEgressWorkspace, {
    sources: [{ id: "source-synthetic", filename: "synthetic.txt", sha256: sourceSHA }],
    assertions: [{ id: "assertion-synthetic", version: 2, source_id: "source-synthetic",
      source_sha256: sourceSHA, assertion_sha256: assertionSHA, predicate: "amount", value: "$17" }],
    model: { name: "synthetic-local", digest: "c".repeat(64) },
  }));
  assert.match(markup, new RegExp(`source SHA-256 <code>${sourceSHA}</code>`));
  assert.match(markup, new RegExp(`assertion SHA-256 <code>${assertionSHA}</code>`));
});

test("workspace only offers a running source-scoped session and binds its current grant into the request", () => {
  const active = {
    id: "agent-session-running",
    agent_id: "agent-synthetic",
    state: "running",
    in_flight_step: 0,
    context_scope: ["wake.reference", "source.content"],
    tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: "runtime-grant-current", state: "active",
      context_scope: ["wake.reference", "source.content"], tool_scope: ["wake.status.read", "source.content.read"] },
  };
  const queued = { ...active, id: "agent-session-queued", state: "queued" };
  const wrongScope = { ...active, id: "agent-session-metadata-only", context_scope: ["wake.reference"], tool_scope: ["wake.status.read"] };
  const revoked = { ...active, id: "agent-session-revoked", grant: { ...active.grant, id: "", state: "revoked", revoked_at: "2026-11-04T18:00:00Z" } };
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
    grant: { id: "runtime-grant-current", state: "active",
      context_scope: ["wake.reference", "source.content"], tool_scope: ["wake.status.read", "source.content.read"] },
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

test("runtime revocation clears selected context and requires a fresh task read before another review", () => {
  const session = {
    id: "task-synthetic-revoked-context", agent_id: "agent-synthetic", state: "running", in_flight_step: 0,
    context_scope: ["wake.reference", "source.content"],
    tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: "runtime-grant-synthetic-revoked-context", state: "active",
      context_scope: ["wake.reference", "source.content"], tool_scope: ["wake.status.read", "source.content.read"] },
  };
  const sources = [{ id: "source-synthetic-selected", filename: "selected-synthetic.txt" }];
  const assertions = [{ id: "assertion-synthetic-selected", version: 3, source_id: sources[0].id, predicate: "amount", value: "$17" }];
  let state = component.reduceTaskContextWorkspace(component.initialTaskContextWorkspaceState(), { type: "sessions-loading", requestID: 1 });
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loaded", requestID: 1, sessions: [session] });
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: session.id });
  state = component.reduceTaskContextWorkspace(state, { type: "source-toggled", sourceID: sources[0].id });
  state = component.reduceTaskContextWorkspace(state, {
    type: "assertion-toggled", selection: { assertion_id: assertions[0].id, assertion_version: assertions[0].version },
  });
  assert.deepEqual(component.resolveTaskContextEgressWorkspaceSelection(
    session, state.effectiveDate, state.sourceIDs, state.assertionSelections, sources, assertions,
  ).selection.source_ids, [sources[0].id]);

  const detail = { task_id: session.id, session_grant_id: session.grant.id, action: "revoke" };
  state = component.reduceTaskContextWorkspace(state, { type: "runtime-invalidated", detail });
  assert.deepEqual(state.sourceIDs, [], "revocation must remove the checked source before a new packet can be prepared");
  assert.deepEqual(state.assertionSelections, [], "revocation must remove the checked assertion version");
  assert.equal(state.lifecyclePending, true, "the one-use grant cleanup keeps the child mounted");
  assert.match(state.lifecycleMessage, /selection.*cleared/i);
  assert.deepEqual(component.resolveTaskContextEgressWorkspaceSelection(
    session, state.effectiveDate, state.sourceIDs, state.assertionSelections, sources, assertions,
  ).selection.assertions, []);
  const invalidatedSelection = component.resolveTaskContextEgressWorkspaceSelection(
    session, state.effectiveDate, state.sourceIDs, state.assertionSelections, sources, assertions,
  ).selection;
  const invalidatedMarkup = renderToStaticMarkup(React.createElement(egressPanel.TaskContextEgressPanel, {
    selection: invalidatedSelection, model: { name: "synthetic-local", digest: "a".repeat(64) },
  }));
  assert.match(invalidatedMarkup, /0 exact version\(s\) - 0 assertion passage\(s\)/);
  assert.match(invalidatedMarkup, /<button[^>]*disabled=""[^>]*>Prepare exact context and destination preview<\/button>/,
    "the mounted egress control cannot prepare a packet from a revoked selection");
  assert.equal(component.reduceTaskContextWorkspace(state, { type: "source-toggled", sourceID: sources[0].id }), state);
  assert.equal(component.reduceTaskContextWorkspace(state, {
    type: "assertion-toggled", selection: { assertion_id: assertions[0].id, assertion_version: assertions[0].version },
  }), state);

  state = component.reduceTaskContextWorkspace(state, {
    type: "runtime-invalidation-resolved",
    detail: { task_id: session.id, session_grant_id: session.grant.id, status: "revoked" },
  });
  assert.equal(state.lifecyclePending, false);
  assert.equal(component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: session.id }), state,
    "a revoked task cannot be reselected from the old list");
  assert.equal(component.reduceTaskContextWorkspace(state, { type: "source-toggled", sourceID: sources[0].id }), state);
  state = component.reduceTaskContextWorkspace(state, {
    type: "refresh-block-changed", taskID: session.id, sessionGrantID: session.grant.id, blocked: false,
  });
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loading", requestID: 2 });
  assert.equal(state.loading, true, "a confirmed revoke releases only a fresh read-only task refresh");
  assert.equal(state.lifecycleMessage, "");
});

test("clearing source selection does not unlock refresh while the prior active egress grant revoke is delayed", async () => {
  const session = {
    id: "agent-session-cleared-selection",
    agent_id: "agent-synthetic",
    state: "running",
    context_scope: ["wake.reference", "source.content"],
    tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: "runtime-grant-current", state: "active",
      context_scope: ["wake.reference", "source.content"], tool_scope: ["wake.status.read", "source.content.read"] },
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
    grant: { id: "runtime-grant-current", state: "active",
      context_scope: ["wake.reference", "source.content"], tool_scope: ["wake.status.read", "source.content.read"] },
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
    grant: { id: "runtime-grant-current", state: "active",
      context_scope: ["wake.reference", "source.content"], tool_scope: ["wake.status.read", "source.content.read"] },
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

test("same-ID evidence digest drift clears a pending local review before its result can be displayed", () => {
  const session = {
    id: "task-exact-synthetic", agent_id: "agent-synthetic", state: "running",
    context_scope: ["wake.reference", "source.content"], tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: "runtime-grant-synthetic", state: "active",
      context_scope: ["wake.reference", "source.content"], tool_scope: ["wake.status.read", "source.content.read"] },
  };
  const source = { id: "source-synthetic", filename: "synthetic.txt", sha256: "a".repeat(64) };
  const assertion = { id: "assertion-synthetic", version: 2, source_id: source.id, source_sha256: source.sha256,
    assertion_sha256: "c".repeat(64), predicate: "synthetic cap", value: "$17" };
  let workspace = component.reduceTaskContextWorkspace(component.initialTaskContextWorkspaceState(),
    { type: "sessions-loading", requestID: 1 });
  workspace = component.reduceTaskContextWorkspace(workspace,
    { type: "sessions-loaded", requestID: 1, sessions: [session] });
  workspace = component.reduceTaskContextWorkspace(workspace,
    { type: "session-selected", sessionID: session.id });
  workspace = component.reduceTaskContextWorkspace(workspace,
    { type: "source-toggled", sourceID: source.id, source });
  workspace = component.reduceTaskContextWorkspace(workspace,
    { type: "assertion-toggled", selection: { assertion_id: assertion.id, assertion_version: assertion.version }, assertion });
  const reviewed = workspace.reviewedEvidence;
  assert.deepEqual(reviewed, { sources: [source], assertions: [assertion] });
  const selected = [{ assertion_id: assertion.id, assertion_version: assertion.version }];
  const original = component.resolveTaskContextEgressWorkspaceSelection(session, "2026-11-08", [source.id], selected,
    [source], [assertion], reviewed);
  assert.equal(original.problem, null);
  const changedSource = { ...source, sha256: "b".repeat(64) };
  const changedAssertion = { ...assertion, source_sha256: changedSource.sha256, assertion_sha256: "d".repeat(64), value: "$18" };
  const stale = component.resolveTaskContextEgressWorkspaceSelection(session, "2026-11-08", [source.id], selected,
    [changedSource], [changedAssertion], reviewed);
  assert.match(stale.problem, /Evidence changed/);
  assert.deepEqual(stale.selection.source_ids, []);
  assert.deepEqual(stale.selection.assertions, []);
  const model = { name: "synthetic-local", digest: "e".repeat(64) };
  const originalKey = egressPanel.selectionKey(original.selection, model);
  const staleKey = egressPanel.selectionKey(stale.selection, model);
  assert.notEqual(originalKey, staleKey,
    "the still-mounted panel must invalidate its old packet, consent, and pending response");
  const lifecycleGuard = new lifecycle.TaskContextEgressLifecycleGuard(session.id, session.grant.id);
  assert.equal(egressPanel.taskContextEgressLifecycleAllowsResponse(lifecycleGuard, 1, 1, originalKey, staleKey), false,
    "a late synthetic response cannot commit after reviewed evidence changes");
  assert.equal(egressPanel.taskContextEgressConsentNeedsRevocation(originalKey, staleKey, "granted"), true);
  assert.notEqual(egressPanel.selectionKey(original.selection, model),
    egressPanel.selectionKey(original.selection, { ...model, digest: "f".repeat(64) }),
    "a changed local recipient/model digest also requires a fresh exact review");
  assert.notEqual(egressPanel.selectionKey(original.selection, model),
    egressPanel.selectionKey(original.selection, model, "http://127.0.0.1:11435"),
    "a changed destination also requires a fresh exact review");
  const changedPassage = { ...assertion, value: "$18" };
  const stalePassage = component.resolveTaskContextEgressWorkspaceSelection(session, "2026-11-08", [source.id], selected,
    [source], [changedPassage], reviewed);
  assert.match(stalePassage.problem, /Evidence changed/);
  assert.deepEqual(stalePassage.selection.assertions, []);
  const markup = renderToStaticMarkup(React.createElement(egressPanel.TaskContextEgressPanel, {
    selection: stale.selection, model,
  }));
  assert.match(markup, /0 exact version\(s\) - 0 assertion passage\(s\)/);
  assert.match(markup, /Prepare exact context and destination preview<\/button>/);
  assert.doesNotMatch(markup, /Save to Passport|Send to provider/);
});

test("source forget keeps the exact consent mounted until revocation resolves, then refreshes current scope", async () => {
  const session = {
    id: "agent-session-forget",
    agent_id: "agent-synthetic",
    state: "running",
    context_scope: ["wake.reference", "source.content"],
    tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: "runtime-grant-forget", state: "active",
      context_scope: ["wake.reference", "source.content"], tool_scope: ["wake.status.read", "source.content.read"] },
  };
  let state = component.reduceTaskContextWorkspace(component.initialTaskContextWorkspaceState(), { type: "sessions-loading", requestID: 1 });
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loaded", requestID: 1, sessions: [session] });
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: session.id });
  assert.equal(state.refreshBlocked, true, "the session stays mounted until its child reports grant state");
  state = component.reduceTaskContextWorkspace(state, {
    type: "refresh-block-changed", taskID: session.id, sessionGrantID: session.grant.id, blocked: false,
  });
  state = component.reduceTaskContextWorkspace(state, { type: "source-toggled", sourceID: "source-forgotten" });

  const original = component.resolveTaskContextEgressWorkspaceSelection(
    session, "2026-11-08", state.sourceIDs, [],
    [{ id: "source-forgotten", filename: "synthetic-forgotten.txt" }, { id: "source-sibling", filename: "synthetic-sibling.txt" }], [],
  );
  assert.equal(original.problem, null);
  assert.deepEqual(original.selection.source_ids, ["source-forgotten"]);
  assert.equal(egressPanel.taskContextEgressBlocksWorkspaceRefresh(false, false, "granted", null), true);
  assert.equal(egressPanel.taskContextEgressBlocksWorkspaceRefresh(false, true, null, null), true,
    "a lost grant-create response also prevents an unsafe task refresh");
  state = component.reduceTaskContextWorkspace(state, {
    type: "refresh-block-changed", taskID: session.id, sessionGrantID: session.grant.id, blocked: true,
  });

  const afterForget = component.resolveTaskContextEgressWorkspaceSelection(
    session, "2026-11-08", state.sourceIDs, [], [{ id: "source-sibling", filename: "synthetic-sibling.txt" }], [],
  );
  assert.match(afterForget.problem, /Evidence changed/);
  assert.deepEqual(afterForget.selection.source_ids, [], "the deleted source cannot enter a new packet");
  assert.equal(component.reduceTaskContextWorkspace(state, { type: "sessions-loading", requestID: 2 }), state,
    "refresh cannot unmount the child while its exact grant is active");
  assert.equal(component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: "" }), state,
    "task deselection also cannot unmount an unresolved grant");
  assert.equal(egressPanel.taskContextEgressBlocksWorkspaceRefresh(false, false, "unknown", "unknown"), true);
  assert.equal(egressPanel.taskContextEgressBlocksWorkspaceRefresh(false, false, null, "revoking"), true);
  assert.equal(component.reduceTaskContextWorkspace(state, {
    type: "refresh-block-changed", taskID: session.id, sessionGrantID: "other-runtime-grant", blocked: false,
  }), state, "a different runtime grant cannot unlock this task");

  assert.equal(egressPanel.taskContextEgressBlocksWorkspaceRefresh(false, false, null, "revoked"), false);
  state = component.reduceTaskContextWorkspace(state, {
    type: "refresh-block-changed", taskID: session.id, sessionGrantID: session.grant.id, blocked: false,
  });
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loading", requestID: 2 });
  assert.equal(state.loading, true, "a confirmed revoke permits a fresh read-only session GET");
  assert.equal(state.sessionID, "");
  const controller = new AbortController();
  let reads = 0;
  const freshSessions = await component.readTaskContextRuntimeSessions(controller.signal, async (url, init) => {
    reads++;
    assert.equal(url, "/api/v1/agent-runtime");
    assert.equal(init.method, undefined, "recovery performs GET only");
    assert.equal(init.credentials, "same-origin");
    assert.equal(init.cache, "no-store");
    assert.equal(init.signal, controller.signal);
    return new Response(JSON.stringify({ sessions: [session] }), { status: 200 });
  });
  assert.equal(reads, 1);
  state = component.reduceTaskContextWorkspace(state, { type: "sessions-loaded", requestID: 2, sessions: freshSessions });
  state = component.reduceTaskContextWorkspace(state, { type: "session-selected", sessionID: session.id });
  const sibling = component.resolveTaskContextEgressWorkspaceSelection(
    session, "2026-11-08", ["source-sibling"], [], [{ id: "source-sibling", filename: "synthetic-sibling.txt" }], [],
  );
  assert.equal(sibling.problem, null);
  assert.deepEqual(sibling.selection.source_ids, ["source-sibling"]);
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
