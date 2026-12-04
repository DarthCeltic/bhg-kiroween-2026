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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalWebhookEventReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function eventReadResult() {
  return {
    synthetic_only: true,
    start_time: "2026-11-01T00:00:00Z",
    end_time: "2026-11-04T23:59:59Z",
    permission: {
      operation: "paypal.webhooks.events.list.read",
      endpoint: "GET /v1/notifications/webhooks-events",
      exact_oauth_scope: "https://uri.paypal.com/services/applications/webhooks",
      access: "synthetic_read_only_only",
      scope_capability: "broader_write_capable_scope",
      synthetic_read_confirmed: true,
      broad_scope_acknowledged: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    events: [
      { synthetic_alias: "SYNTHETIC-EVENT-001", created_at: "2026-11-03T10:15:00Z", event_type: "PAYMENT.CAPTURE.COMPLETED", resource_type: "capture", payload_redacted: true },
      { synthetic_alias: "SYNTHETIC-EVENT-002", created_at: "2026-11-03T14:45:00Z", event_type: "CUSTOMER.DISPUTE.CREATED", resource_type: "dispute", payload_redacted: true },
    ],
    receipt: {
      receipt_id: "pwer_syntheticreceiptid001",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T12:00:00Z",
      operation: "paypal.webhooks.events.list.read",
      endpoint: "GET /v1/notifications/webhooks-events",
      exact_oauth_scope: "https://uri.paypal.com/services/applications/webhooks",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      start_time: "2026-11-01T00:00:00Z",
      end_time: "2026-11-04T23:59:59Z",
      event_count: 2,
      page_size: 10,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      payloads_redacted: true,
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel prominently discloses scope breadth, redaction, and delivery boundary", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic demo only/);
  assert.match(html, /does not read credentials, contact PayPal, resend notifications, deliver events, or verify signatures/);
  assert.match(html, /paypal\.webhooks\.events\.list\.read/);
  assert.match(html, /GET \/v1\/notifications\/webhooks-events/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/applications\/webhooks/);
  assert.match(html, /write-capable scope/);
  assert.match(html, /create, update, delete, and event resend operations/);
  assert.match(html, /does not report delivery status/);
  assert.match(html, /10-row page is bounded to 7 days/);
  assert.match(html, /I acknowledge the exact PayPal scope is broader and write-capable/);
  assert.match(html, /disabled/);
  assert.match(html, /not a delivery receipt or signature verification result/);
});

test("event summary omits provider ids, summaries, resource payload, and links", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalWebhookEventReadSummary, { result: eventReadResult() }));
  assert.match(html, /Deterministic synthetic event metadata/);
  assert.match(html, /SYNTHETIC-EVENT-001/);
  assert.match(html, /PAYMENT\.CAPTURE\.COMPLETED/);
  assert.match(html, /Event ID, summary, links, and payload redacted/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not qualified/);
  assert.match(html, /Response-only; not durably stored/);
  assert.doesNotMatch(html, /SYNTHETICEVENT001|SYNTHETIC-CAPTURE-001|fixture@example\.invalid|Synthetic Customer|access_token/);
});

test("read request validates the bounded query and requires both confirmations", async () => {
  const calls = [];
  const result = eventReadResult();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(result);
  };
  const valid = { fromDate: "2026-11-01", toDate: "2026-11-04", confirmSyntheticRead: true, acknowledgeBroadWriteCapableScope: true };
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead({ ...valid, confirmSyntheticRead: false }, { fetcher }), /Confirm the synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead({ ...valid, acknowledgeBroadWriteCapableScope: false }, { fetcher }), /broader and write-capable/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead({ ...valid, fromDate: "2026-02-30" }, { fetcher }), /valid start and end dates/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead({ ...valid, fromDate: "2026-10-28" }, { fetcher }), /7 days or less/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead({ ...valid, fromDate: "2026-11-05" }, { fetcher }), /7 days or less/);
  assert.equal(calls.length, 0);

  const response = await panelModule.requestSyntheticPayPalWebhookEventRead(valid, { fetcher });
  assert.deepEqual(response, result);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/webhooks/events/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    start_time: "2026-11-01T00:00:00Z",
    end_time: "2026-11-04T23:59:59Z",
    confirm_synthetic_read: true,
    acknowledge_broad_write_capable_scope: true,
  });
});

test("protected API errors are surfaced without synthetic event data", async () => {
  const fetcher = async () => jsonResponse({ error: "owner authorization could not be verified" }, 409);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventRead({
    fromDate: "2026-11-01", toDate: "2026-11-04", confirmSyntheticRead: true, acknowledgeBroadWriteCapableScope: true,
  }, { fetcher }), /owner authorization could not be verified/);
});
