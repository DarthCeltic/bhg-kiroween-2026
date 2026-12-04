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
const gmailPassage = "café";
const gmailSourceEvent = {
  connector_id: "google_gmail",
  account_id: "gmail-current-owner-account",
  source: "gmail.connector",
  event_id: "evt_synthetic_gmail_reference_001",
  payload_sha256: "d".repeat(64),
  source_ref: "gm-src-synthetic-0123456789abcdef",
  source_sha256: "e".repeat(64),
  message_ref: "gm-msg-synthetic-0123456789abcdef",
  start_byte: 12,
  end_byte: 17,
  passage_sha256: "f".repeat(64),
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
    grant: {
      id: "runtime-grant-001", state: "active",
      context_scope: ["wake.reference", "source.content"],
      tool_scope: ["wake.status.read", "source.content.read"],
    },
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

function gmailSourceGrant(overrides = {}) {
  return {
    id: "gmail-source-read-grant-001",
    ...gmailSourceEvent,
    state: "active",
    granted_at: "2026-11-04T12:00:00.000Z",
    expires_at: "2026-11-04T12:02:00.000Z",
    ...overrides,
  };
}

function gmailSourceReceipt(overrides = {}) {
  return {
    grant_id: gmailSourceGrant().id,
    event_id: gmailSourceEvent.event_id,
    source: gmailSourceEvent.source,
    payload_sha256: gmailSourceEvent.payload_sha256,
    source_ref: gmailSourceEvent.source_ref,
    source_sha256: gmailSourceEvent.source_sha256,
    message_ref: gmailSourceEvent.message_ref,
    start_byte: gmailSourceEvent.start_byte,
    end_byte: gmailSourceEvent.end_byte,
    passage_sha256: gmailSourceEvent.passage_sha256,
    status: "source_read",
    content_sha256: gmailSourceEvent.passage_sha256,
    content_bytes: Buffer.byteLength(gmailPassage, "utf8"),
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
  assert.equal(panelModule.sessionCanReadExactSource(runtimeSession({
    grant: { ...runtimeSession().grant, tool_scope: ["wake.status.read"] },
  })), false, "a same-ID grant without the exact source tool scope cannot authorize another read");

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
  const contextScope = ["wake.reference", "event.metadata"];
  const toolScope = ["wake.status.read", "event.metadata.read"];
  const grant = { ...runtimeSession().grant, context_scope: contextScope, tool_scope: toolScope };
  const markup = renderSourceControls({ status: "idle" }, {
    session: runtimeSession({
      context_scope: contextScope,
      tool_scope: toolScope,
      grant,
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

test("Gmail source grants require an exact source message passage and reject metadata-only or malformed references", () => {
  const session = runtimeSession({ event_id: gmailSourceEvent.event_id });
  assert.equal(panelModule.exactSourceForSession(session, [gmailSourceEvent]), gmailSourceEvent);
  assert.equal(panelModule.exactSyntheticSourceForSession(session, [gmailSourceEvent]), null);
  for (const changed of [
    { ...gmailSourceEvent, account_id: "account-fingerprint-must-not-be-rendered" },
    { ...gmailSourceEvent, source_ref: "" },
    { ...gmailSourceEvent, source_sha256: "not-a-digest" },
    { ...gmailSourceEvent, message_ref: "" },
    { ...gmailSourceEvent, start_byte: -1 },
    { ...gmailSourceEvent, end_byte: gmailSourceEvent.start_byte },
    { ...gmailSourceEvent, end_byte: gmailSourceEvent.start_byte + 4097 },
    { ...gmailSourceEvent, passage_sha256: "not-a-digest" },
  ]) {
    assert.equal(panelModule.exactSourceForSession(session, [changed]), null);
  }
  assert.equal(panelModule.exactSourceForSession(session, [gmailSourceEvent, gmailSourceEvent]), null);
  assert.equal(panelModule.exactSourceForSession(runtimeSession({
    event_id: gmailSourceEvent.event_id,
    context_scope: ["wake.reference", "event.metadata"],
    tool_scope: ["wake.status.read", "event.metadata.read"],
  }), [gmailSourceEvent]), gmailSourceEvent, "the event can be identified, but the separate session scope check still blocks the action");
  assert.equal(panelModule.sessionCanReadExactSource(runtimeSession({
    event_id: gmailSourceEvent.event_id,
    context_scope: ["wake.reference", "event.metadata"],
    tool_scope: ["wake.status.read", "event.metadata.read"],
  })), false);
});

test("Gmail grant/read use connected-owner preflight and send only the exact passage binding", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  const replies = [
    responseJSON({ connected: true, account: { permission: "connected" } }),
    responseJSON(gmailSourceGrant(), 201),
    responseJSON({ connected: true, account: { permission: "connected" } }),
    responseJSON(gmailSourceReceipt()),
    responseJSON(gmailSourceGrant({ state: "revoked", revoked_at: "2026-11-04T12:01:00.000Z" })),
  ];
  globalThis.fetch = async (path, init = {}) => {
    calls.push({ path: String(path), init, body: init.body ? JSON.parse(init.body) : undefined });
    return replies[calls.length - 1];
  };
  try {
    const session = runtimeSession({ id: "gmail session / exact", event_id: gmailSourceEvent.event_id });
    const grant = await panelModule.postExactSourceReadGrant(session, gmailSourceEvent);
    assert.equal(grant.id, gmailSourceGrant().id);
    const receipt = await panelModule.postExactSourceRead(session, grant, fixedNow);
    assert.equal(receipt.passage_sha256, gmailSourceEvent.passage_sha256);
    const revoked = await panelModule.postExactSourceReadRevoke(session, grant, fixedNow);
    assert.equal(revoked.state, "revoked");

    assert.deepEqual(calls.map(({ path, init, body }) => ({ path, method: init.method ?? "GET", body })), [
      { path: "/api/v1/gmail/account", method: "GET", body: undefined },
      {
        path: "/api/v1/agent-runtime/sessions/gmail%20session%20%2F%20exact/source-read-grants",
        method: "POST",
        body: {
          session_grant_id: "runtime-grant-001",
          connector_id: gmailSourceEvent.connector_id,
          account_id: gmailSourceEvent.account_id,
          source: gmailSourceEvent.source,
          event_id: gmailSourceEvent.event_id,
          payload_sha256: gmailSourceEvent.payload_sha256,
          source_ref: gmailSourceEvent.source_ref,
          source_sha256: gmailSourceEvent.source_sha256,
          message_ref: gmailSourceEvent.message_ref,
          start_byte: gmailSourceEvent.start_byte,
          end_byte: gmailSourceEvent.end_byte,
          passage_sha256: gmailSourceEvent.passage_sha256,
          confirm_exact_source: true,
        },
      },
      { path: "/api/v1/gmail/account", method: "GET", body: undefined },
      {
        path: `/api/v1/agent-runtime/sessions/gmail%20session%20%2F%20exact/source-read-grants/${gmailSourceGrant().id}/read`,
        method: "POST",
        body: { session_grant_id: "runtime-grant-001" },
      },
      {
        path: `/api/v1/agent-runtime/sessions/gmail%20session%20%2F%20exact/source-read-grants/${gmailSourceGrant().id}/revoke`,
        method: "POST",
        body: { session_grant_id: "runtime-grant-001" },
      },
    ]);
    for (const call of calls) {
      assert.equal(call.init.credentials, "same-origin");
      assert.equal(call.init.headers["Content-Type"], "application/json");
      assert.equal(JSON.stringify(call.body ?? {}).includes(gmailPassage), false, "raw passage bytes never enter grant/read requests");
    }
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("Gmail permission denial or unknown status blocks the source grant/read POST", async () => {
  const priorFetch = globalThis.fetch;
  try {
    for (const [name, status, expectedError] of [
      ["permission revoked", { connected: true, account: { permission: "reconsent_required" } }, /permission is unavailable/],
      ["status unavailable", { error: "Gmail status unavailable" }, /cannot verify the current Gmail owner permission/],
      ["status incomplete", { connected: true, account: {} }, /permission is unavailable/],
    ]) {
      const calls = [];
      globalThis.fetch = async (path, init = {}) => {
        calls.push({ path: String(path), method: init.method ?? "GET" });
        return responseJSON(status, name === "status unavailable" ? 503 : 200);
      };
      const session = runtimeSession({ event_id: gmailSourceEvent.event_id });
      await assert.rejects(panelModule.postExactSourceReadGrant(session, gmailSourceEvent), expectedError, name);
      await assert.rejects(panelModule.postExactSourceRead(session, gmailSourceGrant(), fixedNow), expectedError, `${name} before read`);
      assert.deepEqual(calls, [
        { path: "/api/v1/gmail/account", method: "GET" },
        { path: "/api/v1/gmail/account", method: "GET" },
      ], `${name} must block both protected source endpoints`);
    }
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("Gmail source read panel shows exact digest/span but never passage or message body", () => {
  const session = runtimeSession({ event_id: gmailSourceEvent.event_id });
  const renderGmailControls = (state) => renderToStaticMarkup(React.createElement(panelModule.AgentRuntimeSourceReadControls, {
    session,
    sourceEvents: [gmailSourceEvent],
    state,
    now: fixedNow,
    busy: false,
    onGrant() {},
    onRead() {},
    onRevoke() {},
  }));
  const idle = renderGmailControls({ status: "idle" });
  for (const value of [gmailSourceEvent.source_ref, gmailSourceEvent.source_sha256, gmailSourceEvent.message_ref,
    `${gmailSourceEvent.start_byte}–${gmailSourceEvent.end_byte}`, gmailSourceEvent.passage_sha256]) {
    assert.ok(idle.includes(value), `exact Gmail passage binding ${value} must be visible`);
  }
  assert.ok(idle.includes("Read one exact Gmail passage"));
  assert.ok(idle.includes("Only a synthetic bounded consumer receives the selected passage"));
  assert.ok(idle.includes("Grant one exact Gmail passage read"));
  assert.equal(idle.includes(gmailPassage), false);
  assert.equal(idle.includes(bodyMarker), false);

  const granted = renderGmailControls({ status: "granted", grant: gmailSourceGrant() });
  assert.ok(granted.includes("Read exact source once"));
  assert.ok(granted.includes("Revoke before reading"));
  const stalePassageGrant = renderGmailControls({
    status: "granted",
    grant: gmailSourceGrant({ passage_sha256: "9".repeat(64), start_byte: gmailSourceEvent.start_byte + 1 }),
  });
  assert.ok(stalePassageGrant.includes("no longer matches the current event or exact Gmail passage"));
  assert.equal(stalePassageGrant.includes("Read exact source once"), false);
  assert.ok(stalePassageGrant.includes("Grant one exact Gmail passage read"));
  const read = renderGmailControls({ status: "read", receipt: gmailSourceReceipt() });
  for (const value of [gmailSourceEvent.source_ref, gmailSourceEvent.source_sha256, gmailSourceEvent.message_ref,
    `${gmailSourceEvent.start_byte}–${gmailSourceEvent.end_byte}`]) {
    assert.ok(read.includes(value), `redacted Gmail read receipt binds ${value}`);
  }
  assert.ok(read.includes(gmailSourceEvent.passage_sha256));
  assert.ok(read.includes(String(Buffer.byteLength(gmailPassage, "utf8"))));
  assert.ok(read.includes("did not create a Passport item"));
  assert.equal(read.includes(gmailPassage), false);
  assert.equal(read.includes(bodyMarker), false);
});
