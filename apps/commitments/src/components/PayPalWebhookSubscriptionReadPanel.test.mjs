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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalWebhookSubscriptionReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function webhookInventory() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.webhooks.subscriptions.list.read",
      endpoint: "GET /v1/notifications/webhooks",
      exact_oauth_scope: "https://uri.paypal.com/services/applications/webhooks",
      access: "synthetic_read_only_only",
      scope_capability: "broader_write_capable_scope",
      synthetic_read_confirmed: true,
      broad_scope_acknowledged: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    webhooks: [
      {
        synthetic_alias: "SYNTHETIC-WEBHOOK-001",
        callback_configured: true,
        event_type_names: ["PAYMENT.CAPTURE.COMPLETED", "CUSTOMER.DISPUTE.CREATED"],
        all_events_subscribed: false,
      },
      {
        synthetic_alias: "SYNTHETIC-WEBHOOK-002",
        callback_configured: true,
        event_type_names: [],
        all_events_subscribed: true,
      },
    ],
    receipt: {
      receipt_id: "pwsr_syntheticreceiptid001",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T12:00:00Z",
      operation: "paypal.webhooks.subscriptions.list.read",
      endpoint: "GET /v1/notifications/webhooks",
      exact_oauth_scope: "https://uri.paypal.com/services/applications/webhooks",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      webhook_count: 2,
      subscription_count: 3,
      maximum_rows: 10,
      maximum_events_per_webhook: 20,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel prominently discloses the synthetic boundary and broad write-capable scope", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic demo only/);
  assert.match(html, /does not read credentials, contact PayPal, or deliver\/verify webhook events/);
  assert.match(html, /paypal\.webhooks\.subscriptions\.list\.read/);
  assert.match(html, /GET \/v1\/notifications\/webhooks/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/applications\/webhooks/);
  assert.match(html, /Access\/update Webhooks/);
  assert.match(html, /create, update, and delete operations/);
  assert.match(html, /merchant permission for this scope is not qualified/);
  assert.match(html, /at most 10 callbacks and 20 event types per callback/);
  assert.match(html, /acknowledge the exact PayPal scope is broader and write-capable/);
  assert.match(html, /disabled/);
  assert.match(html, /does not create, update, delete, deliver, or verify webhook events/);
});

test("inventory shows aliases, event coverage, and receipt without provider ids or callback URLs", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalWebhookSubscriptionReadSummary, { result: webhookInventory() }));
  assert.match(html, /Deterministic synthetic inventory/);
  assert.match(html, /SYNTHETIC-WEBHOOK-001/);
  assert.match(html, /PAYMENT\.CAPTURE\.COMPLETED, CUSTOMER\.DISPUTE\.CREATED/);
  assert.match(html, /all current and future event types/);
  assert.match(html, /Callback target: configured \(URL redacted\)/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not qualified/);
  assert.match(html, /Response-only; not durably stored/);
  assert.doesNotMatch(html, /SYNTHETIC-WH-001|callback-one\.invalid|private-synthetic-route|access_token/);
});

test("read request requires both confirmations and sends a same-origin synthetic request", async () => {
  const calls = [];
  const result = webhookInventory();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(result);
  };
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookSubscriptionRead({
    confirmSyntheticRead: false, acknowledgeBroadWriteCapableScope: true,
  }, { fetcher }), /Confirm the synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookSubscriptionRead({
    confirmSyntheticRead: true, acknowledgeBroadWriteCapableScope: false,
  }, { fetcher }), /broader and write-capable/);
  assert.equal(calls.length, 0);

  const response = await panelModule.requestSyntheticPayPalWebhookSubscriptionRead({
    confirmSyntheticRead: true, acknowledgeBroadWriteCapableScope: true,
  }, { fetcher });
  assert.deepEqual(response, result);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/webhooks/subscriptions/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    confirm_synthetic_read: true,
    acknowledge_broad_write_capable_scope: true,
  });
});

test("protected API errors are shown without rendering inventory data", async () => {
  const fetcher = async () => jsonResponse({ error: "owner authorization could not be verified" }, 409);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookSubscriptionRead({
    confirmSyntheticRead: true, acknowledgeBroadWriteCapableScope: true,
  }, { fetcher }), /owner authorization could not be verified/);
});
