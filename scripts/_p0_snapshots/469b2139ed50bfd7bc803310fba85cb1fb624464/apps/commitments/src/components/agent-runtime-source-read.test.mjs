import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/components/AgentRuntimePanel.tsx");
});

after(async () => {
  await vite?.close();
});

const bodyMarker = "[SYNTHETIC PRIVATE BODY MUST NEVER RENDER]";
const subjectMarker = "[SYNTHETIC PRIVATE SUBJECT MUST NEVER RENDER]";
const sourceEvent = {
  connector_id: "synthetic-mailbox",
  account_id: "synthetic-mailbox-fixture-account",
  source: "synthetic.email",
  event_id: "evt_synthetic_exact_001",
  payload_sha256: "a".repeat(64),
  subject: subjectMarker,
  body: bodyMarker,
};
const fixedNow = Date.parse("2026-11-04T12:00:00.000Z");

function runtimeSession(overrides = {}) {
  return {
    id: "agent-session-001",
    wake_id: "wake-synthetic-001",
    event_id: sourceEvent.event_id,
    agent_id: "event-triage",
    state: "running",
    step: 0,
    context_scope: ["wake.reference", "source.content"],
    tool_scope: ["wake.status.read", "source.content.read"],
    grant: { id: "runtime-grant-001", state: "active" },
    created_at: "2026-11-04T11:59:00.000Z",
    updated_at: "2026-11-04T11:59:00.000Z",
    ...overrides,
  };
}

function sourceGrant(overrides = {}) {
  return {
    id: "source-read-grant-001",
    connector_id: sourceEvent.connector_id,
    account_id: sourceEvent.account_id,
    source: sourceEvent.source,
    event_id: sourceEvent.event_id,
    payload_sha256: sourceEvent.payload_sha256,
    state: "active",
    granted_at: "2026-11-04T12:00:00.000Z",
    expires_at: "2026-11-04T12:02:00.000Z",
    ...overrides,
  };
}

function sourceReceipt(overrides = {}) {
  return {
    grant_id: "source-read-grant-001",
    event_id: sourceEvent.event_id,
    source: sourceEvent.source,
    payload_sha256: sourceEvent.payload_sha256,
    status: "source_read",
    content_sha256: "b".repeat(64),
    content_bytes: 96,
    processed_at: "2026-11-04T12:00:30.000Z",
    ...overrides,
  };
}

function syntheticConnectorStatus(overrides = {}) {
  return {
    id: "synthetic-mailbox",
    state: "connected_synthetic",
    permission: "granted_synthetic",
    session_only: true,
    credentials_loaded: false,
    ...overrides,
  };
}

function renderSourceControls(state = { status: "idle" }, overrides = {}) {
  return renderToStaticMarkup(React.createElement(panelModule.AgentRuntimeSourceReadControls, {
    session: runtimeSession(),
    sourceEvents: [sourceEvent],
    state,
    now: fixedNow,
    busy: false,
    onGrant() {},
    onRead() {},
    onRevoke() {},
    ...overrides,
  }));
}

function responseJSON(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

test("source read requires its own context and tool, separate from event metadata", () => {
  assert.equal(panelModule.sessionCanReadExactSource(runtimeSession()), true);
  assert.equal(panelModule.sessionCanReadExactSource(runtimeSession({ context_scope: ["wake.reference"] })), false);
  assert.equal(panelModule.sessionCanReadExactSource(runtimeSession({ tool_scope: ["wake.status.read"] })), false);
  assert.equal(panelModule.sessionCanReadExactSource(runtimeSession({
    context_scope: ["wake.reference", "event.metadata"],
    tool_scope: ["wake.status.read", "event.metadata.read"],
  })), false, "event metadata scope must not authorize source content");
  assert.equal(panelModule.sessionCanReadExactSource(runtimeSession({ state: "paused" })), false);

  assert.equal(panelModule.exactSyntheticSourceForSession(runtimeSession(), [sourceEvent]), sourceEvent);
  assert.equal(panelModule.exactSyntheticSourceForSession(runtimeSession(), [{ ...sourceEvent, connector_id: "live-mail" }]), null);
  assert.equal(panelModule.exactSyntheticSourceForSession(runtimeSession(), [{ ...sourceEvent, account_id: "other-account" }]), null);
  assert.equal(panelModule.exactSyntheticSourceForSession(runtimeSession(), [{ ...sourceEvent, source: "mail.message" }]), null);
  assert.equal(panelModule.exactSyntheticSourceForSession(runtimeSession(), [{ ...sourceEvent, event_id: "evt_other" }]), null);
  assert.equal(panelModule.exactSyntheticSourceForSession(runtimeSession(), [{ ...sourceEvent, payload_sha256: "not-a-digest" }]), null);
  assert.equal(panelModule.exactSyntheticSourceForSession(runtimeSession(), [sourceEvent, sourceEvent]), null);
});

test("grant, read, and revoke calls use their distinct protected API routes and exact request bodies", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  const payloads = [
    syntheticConnectorStatus(), sourceGrant(), syntheticConnectorStatus(), sourceReceipt(),
    sourceGrant({ state: "revoked", revoked_at: "2026-11-04T12:00:40.000Z" }),
  ];
  globalThis.fetch = async (path, init) => {
    calls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
    const status = calls.length === 2 ? 201 : 200;
    return responseJSON(payloads[calls.length - 1], status);
  };
  const session = runtimeSession({ id: "session / source" });
  try {
    await panelModule.postExactSourceReadGrant(session, sourceEvent);
    await panelModule.postExactSourceRead(session, sourceGrant(), fixedNow);
    await panelModule.postExactSourceReadRevoke(session, sourceGrant(), fixedNow);

    assert.equal(calls.length, 5);
    assert.equal(calls[0].path, "/api/v1/connectors/synthetic-mailbox");
    assert.equal(calls[0].init.method, undefined, "permission preflight is a read-only GET");
    assert.equal(calls[0].init.credentials, "same-origin");
    assert.equal(calls[1].path, "/api/v1/agent-runtime/sessions/session%20%2F%20source/source-read-grants");
    assert.deepEqual(calls[1].body, {
      session_grant_id: "runtime-grant-001",
      connector_id: sourceEvent.connector_id,
      account_id: sourceEvent.account_id,
      source: sourceEvent.source,
      event_id: sourceEvent.event_id,
      payload_sha256: sourceEvent.payload_sha256,
      confirm_exact_source: true,
    });
    assert.equal(calls[2].path, "/api/v1/connectors/synthetic-mailbox");
    assert.equal(calls[2].init.method, undefined, "permission is checked again before the one-time read");
    assert.equal(calls[3].path, `/api/v1/agent-runtime/sessions/session%20%2F%20source/source-read-grants/${sourceGrant().id}/read`);
    assert.deepEqual(calls[3].body, { session_grant_id: "runtime-grant-001" });
    assert.equal(calls[4].path, `/api/v1/agent-runtime/sessions/session%20%2F%20source/source-read-grants/${sourceGrant().id}/revoke`);
    assert.deepEqual(calls[4].body, { session_grant_id: "runtime-grant-001" });
    for (const call of calls) {
      assert.equal(call.init.credentials, "same-origin");
      assert.equal(call.init.headers["Content-Type"], "application/json");
    }
    assert.equal(calls[1].init.method, "POST");
    assert.equal(calls[3].init.method, "POST");
    assert.equal(calls[4].init.method, "POST");
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("read and grant helpers reject sessions or grants outside the exact event scope", async () => {
  const priorFetch = globalThis.fetch;
  let calls = 0;
  globalThis.fetch = async () => {
    calls += 1;
    return responseJSON(sourceGrant());
  };
  try {
    await assert.rejects(panelModule.postExactSourceReadGrant(runtimeSession({ tool_scope: [] }), sourceEvent));
    await assert.rejects(panelModule.postExactSourceReadGrant(runtimeSession({
      context_scope: ["wake.reference", "event.metadata"],
      tool_scope: ["wake.status.read", "event.metadata.read"],
    }), sourceEvent));
    await assert.rejects(panelModule.postExactSourceReadGrant(runtimeSession({ state: "completed" }), sourceEvent));
    await assert.rejects(panelModule.postExactSourceReadGrant(runtimeSession({ state: "cancelled" }), sourceEvent));
    await assert.rejects(panelModule.postExactSourceRead(runtimeSession({ state: "cancelled" }), sourceGrant(), fixedNow));
    await assert.rejects(panelModule.postExactSourceRead(runtimeSession(), sourceGrant({ event_id: "evt_other" }), fixedNow));
    await assert.rejects(panelModule.postExactSourceRead(runtimeSession(), sourceGrant(), Date.parse("2026-11-04T12:03:00.000Z")));
    await assert.rejects(panelModule.postExactSourceReadRevoke(runtimeSession(), sourceGrant({ state: "revoked" }), fixedNow));
    await assert.rejects(panelModule.postExactSourceReadRevoke(runtimeSession(), sourceGrant(), Date.parse("2026-11-04T12:03:00.000Z")));
    assert.equal(calls, 0, "rejected source operations must not call fetch");
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("revoked or disconnected connector blocks grant and read until the owner reconnects", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  const replies = [
    responseJSON(syntheticConnectorStatus({ state: "permission_revoked", permission: "revoked" })),
    responseJSON(syntheticConnectorStatus({ state: "disconnected", permission: "not_connected" })),
    responseJSON(syntheticConnectorStatus()),
    responseJSON(sourceGrant(), 201),
    responseJSON(syntheticConnectorStatus({ state: "permission_expired", permission: "expired" })),
    responseJSON(sourceGrant({ state: "revoked", revoked_at: "2026-11-04T12:01:00.000Z" })),
  ];
  globalThis.fetch = async (path, init = {}) => {
    calls.push({ path: String(path), method: init.method ?? "GET" });
    return replies[calls.length - 1];
  };
  try {
    await assert.rejects(panelModule.postExactSourceReadGrant(runtimeSession(), sourceEvent), /permission is unavailable/);
    await assert.rejects(panelModule.postExactSourceRead(runtimeSession(), sourceGrant(), fixedNow), /permission is unavailable/);
    assert.deepEqual(calls.map(({ path, method }) => [path, method]), [
      ["/api/v1/connectors/synthetic-mailbox", "GET"],
      ["/api/v1/connectors/synthetic-mailbox", "GET"],
    ], "permission loss blocks both protected source endpoints");

    const freshGrant = await panelModule.postExactSourceReadGrant(runtimeSession(), sourceEvent);
    assert.equal(freshGrant.id, sourceGrant().id);
    await assert.rejects(panelModule.postExactSourceRead(runtimeSession(), freshGrant, fixedNow), /permission is unavailable/);
    const revoked = await panelModule.postExactSourceReadRevoke(runtimeSession(), freshGrant, fixedNow);
    assert.equal(revoked.state, "revoked");
    assert.deepEqual(calls.map(({ path, method }) => [path, method]), [
      ["/api/v1/connectors/synthetic-mailbox", "GET"],
      ["/api/v1/connectors/synthetic-mailbox", "GET"],
      ["/api/v1/connectors/synthetic-mailbox", "GET"],
      ["/api/v1/agent-runtime/sessions/agent-session-001/source-read-grants", "POST"],
      ["/api/v1/connectors/synthetic-mailbox", "GET"],
      ["/api/v1/agent-runtime/sessions/agent-session-001/source-read-grants/source-read-grant-001/revoke", "POST"],
    ], "reconnect allows a fresh grant, but later expiry still blocks source read before the API call");
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("unavailable or malformed connector status fails closed before source access", async () => {
  const priorFetch = globalThis.fetch;
  try {
    for (const [name, reply, expectedError] of [
      ["status unavailable", responseJSON({ error: "synthetic connector is unavailable" }, 503), /cannot confirm/],
      ["status incomplete", responseJSON({ state: "connected_synthetic", permission: "granted_synthetic" }), /permission is unavailable/],
    ]) {
      const calls = [];
      globalThis.fetch = async (path, init = {}) => {
        calls.push({ path: String(path), method: init.method ?? "GET" });
        return reply;
      };
      await assert.rejects(panelModule.postExactSourceReadGrant(runtimeSession(), sourceEvent), expectedError, name);
      assert.deepEqual(calls, [{ path: "/api/v1/connectors/synthetic-mailbox", method: "GET" }], `${name} must not reach the source-grant endpoint`);
    }
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("owner view shows exact metadata but never renders subject or body", () => {
  const markup = renderSourceControls();
  for (const value of [sourceEvent.connector_id, sourceEvent.account_id, sourceEvent.source, sourceEvent.event_id, sourceEvent.payload_sha256]) {
    assert.ok(markup.includes(value), `expected exact source metadata ${value} to be visible`);
  }
  assert.ok(markup.includes("Grant one exact-source read"));
  assert.ok(markup.includes("before granting or reading"));
  assert.equal(markup.includes(subjectMarker), false);
  assert.equal(markup.includes(bodyMarker), false);
});

test("granted, read, revoked, expired, and error states have separate actions and redacted output", () => {
  const granted = renderSourceControls({ status: "granted", grant: sourceGrant() });
  assert.ok(granted.includes("expires in two minutes"));
  assert.ok(granted.includes(sourceGrant().expires_at));
  assert.ok(granted.includes("Read exact source once"));
  assert.ok(granted.includes("Revoke before reading"));

  const expired = renderSourceControls({ status: "granted", grant: sourceGrant({ expires_at: "2026-11-04T12:00:01.000Z" }) }, { now: fixedNow + 2000 });
  assert.ok(expired.includes("grant expired"));
  assert.ok(expired.includes("Grant one exact-source read"));
  assert.equal(expired.includes("Read exact source once"), false);

  const revoked = renderSourceControls({ status: "revoked" });
  assert.ok(revoked.includes("revoked before the source was read"));
  assert.equal(revoked.includes("Read exact source once"), false);

  const read = renderSourceControls({ status: "read", receipt: sourceReceipt() });
  assert.ok(read.includes(sourceReceipt().content_sha256));
  assert.ok(read.includes("96"));
  assert.ok(read.includes("no subject or body"));
  assert.equal(read.includes(subjectMarker), false);
  assert.equal(read.includes(bodyMarker), false);
  assert.equal(read.includes("Read exact source once"), false);

  const failed = renderSourceControls({ status: "failed", failedAction: "read", error: "The exact-source grant was already used." });
  assert.ok(failed.includes("already used"));
  assert.ok(failed.includes("Grant one exact-source read"));

  const permissionLost = renderSourceControls({
    status: "failed",
    failedAction: "read",
    permissionUnavailable: true,
    grant: sourceGrant(),
    error: "The synthetic connector is disconnected or its permission is unavailable. No source read was sent. Reconnect and review connector status before creating a fresh exact-source grant.",
  });
  assert.ok(permissionLost.includes("No read request was sent"));
  assert.ok(permissionLost.includes("Revoke unused grant"), "the owner can revoke an unused grant without active connector permission");
  assert.equal(permissionLost.includes("Grant one exact-source read"), false, "an unused active grant must be revoked before a fresh grant is requested");
  const recovered = renderSourceControls({ status: "revoked" });
  assert.ok(recovered.includes("Grant one exact-source read"), "the owner can request a fresh grant after reconnect and revocation");
});

test("missing source-content scope shows the blocker and offers no source grant", () => {
  const markup = renderSourceControls({ status: "idle" }, {
    session: runtimeSession({
      context_scope: ["wake.reference", "event.metadata"],
      tool_scope: ["wake.status.read", "event.metadata.read"],
    }),
  });
  assert.ok(markup.includes("source.content"));
  assert.ok(markup.includes("source.content.read"));
  assert.ok(markup.includes("exact event for a one-time read"));
  assert.equal(markup.includes("Grant one exact-source read"), false);
  assert.equal(markup.includes("Read exact source once"), false);
});

test("session scope form exposes source-content context and its separate read tool", () => {
  const markup = renderToStaticMarkup(React.createElement(panelModule.AgentRuntimePanel, {
    wakes: [{ id: "wake-synthetic-001", event_id: sourceEvent.event_id, agent_id: "event-triage", state: "queued_for_runtime" }],
  }));
  assert.ok(markup.includes("Synthetic source content"));
  assert.ok(markup.includes("Allow exact source read"));
  assert.ok(markup.includes("separate exact-source grant before reading"));
});
