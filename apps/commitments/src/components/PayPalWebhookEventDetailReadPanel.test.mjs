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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalWebhookEventDetailReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function eventDetailResult() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.webhooks.events.detail.read",
      endpoint: "GET /v1/notifications/webhooks-events/{event_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/applications/webhooks",
      access: "synthetic_read_only_only",
      scope_capability: "broader_write_capable_scope",
      synthetic_read_confirmed: true,
      broad_scope_acknowledged: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    event: {
      synthetic_alias: "SYNTHETIC-EVENT-001",
      created_at: "2026-11-03T10:15:00Z",
      event_type: "PAYMENT.CAPTURE.COMPLETED",
      resource_type: "capture",
      event_version: "1.0",
      resource_version: "2.0",
      resource_sha256: "a".repeat(64),
      payload_redacted: true,
    },
    receipt: {
      receipt_id: "pwedr_syntheticreceiptid001",
      receipt_sha256: "b".repeat(64),
      created_at: "2026-11-04T12:00:00Z",
      operation: "paypal.webhooks.events.detail.read",
      endpoint: "GET /v1/notifications/webhooks-events/{event_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/applications/webhooks",
      synthetic_alias: "SYNTHETIC-EVENT-001",
      result_sha256: "c".repeat(64),
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      payload_redacted: true,
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel prominently discloses synthetic boundary, broad scope, and redaction", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic demo only/);
  assert.match(html, /does not read credentials, contact PayPal, resend or deliver an event, or verify a signature/);
  assert.match(html, /paypal\.webhooks\.events\.detail\.read/);
  assert.match(html, /GET \/v1\/notifications\/webhooks-events\/\{event_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/applications\/webhooks/);
  assert.match(html, /write-capable scope/);
  assert.match(html, /create, update, delete, and event resend operations/);
  assert.match(html, /Only three fixed synthetic aliases are accepted/);
  assert.match(html, /does not report delivery status, prove delivery, or verify a signature/);
  assert.match(html, /I acknowledge the exact PayPal scope is broader and write-capable/);
  assert.match(html, /disabled/);
  assert.match(html, /not a delivery receipt, delivery status, or signature verification result/);
});

test("detail summary displays safe metadata and digest without provider content", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalWebhookEventDetailReadSummary, { result: eventDetailResult() }));
  assert.match(html, /Redacted event detail/);
  assert.match(html, /SYNTHETIC-EVENT-001/);
  assert.match(html, /PAYMENT\.CAPTURE\.COMPLETED/);
  assert.match(html, /Resource digest/);
  assert.match(html, /Event ID, summary, resource contents, and links are omitted/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /Response-only; not durably stored/);
  assert.doesNotMatch(html, /SYNTHETICEVENT001|SYNTHETIC-CAPTURE-001|125\.00|Synthetic fixture summary|paypal-provider\.invalid|access_token/);
});

test("detail request accepts only fixed synthetic aliases and requires both acknowledgements", async () => {
  const calls = [];
  const result = eventDetailResult();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(result);
  };
  const valid = { syntheticAlias: "SYNTHETIC-EVENT-001", confirmSyntheticRead: true, acknowledgeBroadWriteCapableScope: true };
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventDetailRead({ ...valid, syntheticAlias: "SYNTHETICEVENT001" }, { fetcher }), /fixed synthetic webhook event aliases/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventDetailRead({ ...valid, syntheticAlias: "SYNTHETIC-EVENT-999" }, { fetcher }), /fixed synthetic webhook event aliases/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventDetailRead({ ...valid, syntheticAlias: "SYNTHETIC-EVENT-001/resend" }, { fetcher }), /fixed synthetic webhook event aliases/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventDetailRead({ ...valid, confirmSyntheticRead: false }, { fetcher }), /Confirm the synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventDetailRead({ ...valid, acknowledgeBroadWriteCapableScope: false }, { fetcher }), /broader and write-capable/);
  assert.equal(calls.length, 0);

  const response = await panelModule.requestSyntheticPayPalWebhookEventDetailRead(valid, { fetcher });
  assert.deepEqual(response, result);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/webhooks/events/detail/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    synthetic_alias: "SYNTHETIC-EVENT-001",
    confirm_synthetic_read: true,
    acknowledge_broad_write_capable_scope: true,
  });
});

test("protected API errors surface without synthetic detail", async () => {
  const fetcher = async () => jsonResponse({ error: "owner authorization could not be verified" }, 409);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventDetailRead({
    syntheticAlias: "SYNTHETIC-EVENT-001", confirmSyntheticRead: true, acknowledgeBroadWriteCapableScope: true,
  }, { fetcher }), /owner authorization could not be verified/);
});
