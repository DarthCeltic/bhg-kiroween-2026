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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalWebhookSubscriptionDetailReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function webhookDetailResult() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.webhooks.subscriptions.show.read",
      endpoint: "GET /v1/notifications/webhooks/{webhook_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/applications/webhooks",
      access: "synthetic_read_only_only",
      scope_capability: "broader_write_capable_scope",
      synthetic_read_confirmed: true,
      broad_scope_acknowledged: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    webhook: {
      synthetic_alias: "SYNTHETIC-WEBHOOK-001",
      callback_configured: true,
      event_type_names: ["PAYMENT.CAPTURE.COMPLETED", "CUSTOMER.DISPUTE.CREATED", "INVOICING.INVOICE.PAID"],
      all_events_subscribed: false,
    },
    receipt: {
      receipt_id: "pwsdr_0123456789abcdef01234567",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-06T12:00:00Z",
      operation: "paypal.webhooks.subscriptions.show.read",
      endpoint: "GET /v1/notifications/webhooks/{webhook_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/applications/webhooks",
      synthetic_alias: "SYNTHETIC-WEBHOOK-001",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      event_type_count: 3,
      maximum_event_types: 20,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel requires exact synthetic read and discloses the write-capable Webhooks scope", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /synthetic only/);
  assert.match(html, /does not read credentials, contact PayPal, deliver events, or change a webhook/);
  assert.match(html, /paypal\.webhooks\.subscriptions\.show\.read/);
  assert.match(html, /GET \/v1\/notifications\/webhooks\/\{webhook_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/applications\/webhooks/);
  assert.match(html, /Access\/update Webhooks; includes create, update, and delete/);
  assert.match(html, /write-capable beyond the read/);
  assert.match(html, /I confirm this exact synthetic webhook detail read/);
  assert.match(html, /I acknowledge this OAuth scope/);
  assert.match(html, /disabled/);
  assert.match(html, /No create, update, delete, resend, delivery, or signature-verification action/);
});

test("detail summary renders event names and local receipt without provider identity or callback", () => {
  const result = webhookDetailResult();
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalWebhookSubscriptionDetailReadSummary, { result }));
  assert.match(html, /SYNTHETIC-WEBHOOK-001/);
  assert.match(html, /PAYMENT\.CAPTURE\.COMPLETED/);
  assert.match(html, /CUSTOMER\.DISPUTE\.CREATED/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /Provider permission is not qualified/);
  assert.equal(panelModule.isSyntheticPayPalWebhookSubscriptionDetailReadResult(result), true);
  assert.doesNotMatch(html, /SYNTHETIC-WH-001|callback-one\.invalid|private-synthetic-route|access_token|action links/);
});

test("request builder binds only the fixed synthetic alias and both acknowledgements", async () => {
  const calls = [];
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(webhookDetailResult());
  };
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookSubscriptionDetailRead({ confirmSyntheticRead: false, acknowledgeBroadWriteCapableScope: true }, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookSubscriptionDetailRead({ confirmSyntheticRead: true, acknowledgeBroadWriteCapableScope: false }, { fetcher }), /broader and write-capable/);
  assert.equal(calls.length, 0);

  const result = await panelModule.requestSyntheticPayPalWebhookSubscriptionDetailRead({ confirmSyntheticRead: true, acknowledgeBroadWriteCapableScope: true }, { fetcher });
  assert.deepEqual(result, webhookDetailResult());
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/webhooks/subscriptions/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    synthetic_alias: "SYNTHETIC-WEBHOOK-001",
    confirm_synthetic_read: true,
    acknowledge_broad_write_capable_scope: true,
  });
});

test("response validation rejects provider IDs, callback URLs, extra actions, and authority drift", () => {
  const valid = webhookDetailResult();
  assert.equal(panelModule.isSyntheticPayPalWebhookSubscriptionDetailReadResult(valid), true);
  const invalid = [
    { ...valid, provider_request: true },
    { ...valid, webhook: { ...valid.webhook, provider_id: "SYNTHETIC-WH-001" } },
    { ...valid, webhook: { ...valid.webhook, callback_url: "https://callback.invalid" } },
    { ...valid, permission: { ...valid.permission, provider_permission_state: "qualified" } },
    { ...valid, permission: { ...valid.permission, exact_oauth_scope: "https://uri.paypal.com/services/reporting/search/read" } },
    { ...valid, receipt: { ...valid.receipt, provider_writes_attempted: true } },
    { ...valid, receipt: { ...valid.receipt, event_type_count: 99 } },
  ];
  for (const candidate of invalid) {
    assert.equal(panelModule.isSyntheticPayPalWebhookSubscriptionDetailReadResult(candidate), false);
  }
});

test("UNKNOWN failures do not auto-retry a detail request", async () => {
  let calls = 0;
  const fetcher = async () => {
    calls += 1;
    return jsonResponse({ error: "provider ID and callback must never reach the UI" }, 409);
  };
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookSubscriptionDetailRead({
    confirmSyntheticRead: true,
    acknowledgeBroadWriteCapableScope: true,
  }, { fetcher }), /UNKNOWN \(HTTP 409\)/);
  assert.equal(calls, 1);
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalWebhookSubscriptionDetailReadErrorNotice, { message: "UNKNOWN (HTTP 409)" }));
  assert.match(html, /No automatic retry occurred/);
  assert.doesNotMatch(html, /provider ID|callback/);
});
