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
  panelModule = await vite.ssrLoadModule("/src/components/ConnectorLifecyclePanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function syncReceipt(events) {
  return {
    connector: {
      id: "synthetic-mailbox",
      display_name: "Synthetic mailbox",
      state: "connected_synthetic",
      permission: "synthetic_fixture_only",
      session_only: true,
      credentials_loaded: false,
      cursor_available: true,
      accepted_event_count: events.length,
      duplicate_event_count: 0,
    },
    accepted: events.length,
    duplicates: 0,
    events,
  };
}

test("successful synthetic sync forwards only event receipt metadata", async () => {
  const previousFetch = globalThis.fetch;
  const requests = [];
  const rawEvent = {
    event_id: "event-synthetic-001",
    payload_sha256: "a".repeat(64),
    occurred_at: "2026-11-04T12:00:00Z",
    wake_count: 2,
    duplicate: false,
    message_text: "[SYNTHETIC] private message body must not be forwarded",
    message: { body_text: "[SYNTHETIC] nested message content must not be forwarded" },
  };
  const expectedEvent = {
    event_id: rawEvent.event_id,
    payload_sha256: rawEvent.payload_sha256,
    occurred_at: rawEvent.occurred_at,
    wake_count: rawEvent.wake_count,
    duplicate: rawEvent.duplicate,
  };
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ path: String(input), init });
    return jsonResponse(syncReceipt([rawEvent]));
  };
  try {
    const received = [];
    const result = await panelModule.syncSyntheticConnector((events) => received.push(events));

    assert.deepEqual(received, [[expectedEvent]]);
    assert.deepEqual(Object.keys(received[0][0]).sort(), ["duplicate", "event_id", "occurred_at", "payload_sha256", "wake_count"]);
    assert.doesNotMatch(JSON.stringify(received), /private message body|nested message content/);
    assert.deepEqual(result.events, [expectedEvent]);
    assert.equal(requests.length, 1);
    assert.equal(requests[0].path, "/api/v1/connectors/synthetic-mailbox/sync");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.credentials, "same-origin");
    assert.deepEqual(JSON.parse(requests[0].init.body), { synthetic_only_confirmed: true });
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("reference-only sync queues a redacted source receipt through its distinct same-origin route", async () => {
  const previousFetch = globalThis.fetch;
  const requests = [];
  const rawEvent = {
    event_id: "event-reference-only-001",
    payload_sha256: "b".repeat(64),
    occurred_at: "2026-11-04T12:00:00Z",
    wake_count: 1,
    duplicate: false,
    mode: "reference_only",
    body: "[SYNTHETIC] body is not part of the reference receipt",
  };
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ path: String(input), init });
    return jsonResponse({ ...syncReceipt([rawEvent]), mode: "reference_only" });
  };
  try {
    const received = [];
    const result = await panelModule.syncSyntheticReferenceConnector((events) => received.push(events));
    assert.equal(result.mode, "reference_only");
    assert.deepEqual(received, [], "reference-only receipts must not enter the source-content read list");
    assert.deepEqual(Object.keys(result.events[0]).sort(), ["duplicate", "event_id", "occurred_at", "payload_sha256", "wake_count"]);
    assert.doesNotMatch(JSON.stringify(result.events), /body is not part of the reference receipt/);
    assert.equal(requests.length, 1);
    assert.equal(requests[0].path, "/api/v1/connectors/synthetic-mailbox/reference-sync");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.credentials, "same-origin");
    assert.deepEqual(JSON.parse(requests[0].init.body), { synthetic_only_confirmed: true });
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("reference-only helper rejects an unlabelled response before exposing it to source readers", async () => {
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async () => jsonResponse(syncReceipt([{
    event_id: "event-unlabelled-001",
    payload_sha256: "c".repeat(64),
    occurred_at: "2026-11-04T12:00:00Z",
    wake_count: 1,
    duplicate: false,
  }]));
  try {
    let callbackCount = 0;
    await assert.rejects(
      panelModule.syncSyntheticReferenceConnector(() => { callbackCount += 1; }),
      /did not confirm a reference-only connector result/,
    );
    assert.equal(callbackCount, 0);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("successful sync invokes onEvents with an empty receipt array", async () => {
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async () => jsonResponse(syncReceipt([]));
  try {
    const received = [];
    await panelModule.syncSyntheticConnector((events) => received.push(events));
    assert.deepEqual(received, [[]]);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("failed sync does not invoke onEvents", async () => {
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async () => jsonResponse({ error: "synthetic sync failed" }, 503);
  try {
    let callbackCount = 0;
    await assert.rejects(
      panelModule.syncSyntheticConnector(() => { callbackCount += 1; }),
      /synthetic sync failed/,
    );
    assert.equal(callbackCount, 0);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("panel keeps the synthetic-only disclosure", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { onEvents: () => {} }));
  assert.match(html, /local fake mailbox for workflow testing/);
  assert.match(html, /does not connect an account/);
  assert.match(html, /Queue reference only/);
  assert.match(html, /Sync content into session/);
});

test("event digest renders an encoding-safe ASCII abbreviation", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.ConnectorEventDigest, { sha256: "a".repeat(64) }));
  assert.equal(html, `<code>${"a".repeat(16)}...</code>`);
});
