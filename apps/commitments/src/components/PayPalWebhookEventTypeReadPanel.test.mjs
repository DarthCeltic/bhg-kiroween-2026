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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalWebhookEventTypeReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function eventTypeCatalog() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.webhooks.event-types.list.read",
      endpoint: "GET /v1/notifications/webhooks-event-types",
      oauth_scope_disclosure: "not_explicitly_declared_by_operation_schema",
      access: "synthetic_read_only_only",
      synthetic_read_confirmed: true,
      scope_gap_acknowledged: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    event_types: [
      { name: "PAYMENT.CAPTURE.COMPLETED", resource_version: "2.0" },
      { name: "CUSTOMER.DISPUTE.CREATED", resource_version: "1.0" },
    ],
    receipt: {
      receipt_id: `pwet_${"d".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: new Date().toISOString(),
      operation: "paypal.webhooks.event-types.list.read",
      endpoint: "GET /v1/notifications/webhooks-event-types",
      oauth_scope_disclosure: "not_explicitly_declared_by_operation_schema",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      event_type_count: 2,
      maximum_rows: 50,
      provider_attempts: 1,
      descriptions_redacted: true,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel discloses synthetic-only use, candidate family scope, and the operation-level scope gap", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic demo only/);
  assert.match(html, /does not read credentials, contact PayPal, change subscriptions, deliver events, or verify signatures/);
  assert.match(html, /paypal\.webhooks\.event-types\.list\.read/);
  assert.match(html, /GET \/v1\/notifications\/webhooks-event-types/);
  assert.match(html, /Webhook-family scope candidate/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/applications\/webhooks/);
  assert.match(html, /broad and also covers create, update, and delete/);
  assert.match(html, /event-types OpenAPI operation does not declare its own exact scope/);
  assert.match(html, /does not qualify live permission or merchant eligibility/);
  assert.match(html, /at most 50 event names/);
  assert.match(html, /not a merchant-specific subscription or eligibility result/);
  assert.match(html, /candidate scope above is write-capable/);
  assert.match(html, /no provider write path: it cannot create, update, or delete subscriptions, deliver events, verify signatures, or contact PayPal/);
  assert.match(html, /disabled/);
});

test("catalog summary displays names and versions while omitting descriptions", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalWebhookEventTypeReadSummary, { result: eventTypeCatalog() }));
  assert.match(html, /Deterministic synthetic event catalog/);
  assert.match(html, /PAYMENT\.CAPTURE\.COMPLETED/);
  assert.match(html, /CUSTOMER\.DISPUTE\.CREATED/);
  assert.match(html, />2\.0</);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not qualified/);
  assert.match(html, /Response-only; not durably stored/);
  assert.doesNotMatch(html, /internal fixture text|case notification fixture|access_token/);
});

test("read request requires synthetic and candidate-scope acknowledgements", async () => {
  const calls = [];
  const result = eventTypeCatalog();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(result);
  };
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventTypeRead({
    confirmSyntheticRead: false, acknowledgeUnspecifiedOAuthScope: true,
  }, { fetcher }), /Confirm the synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventTypeRead({
    confirmSyntheticRead: true, acknowledgeUnspecifiedOAuthScope: false,
  }, { fetcher }), /does not declare an exact OAuth scope/);
  assert.equal(calls.length, 0);

  const response = await panelModule.requestSyntheticPayPalWebhookEventTypeRead({
    confirmSyntheticRead: true, acknowledgeUnspecifiedOAuthScope: true,
  }, { fetcher });
  assert.deepEqual(response, result);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/webhooks/event-types/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    confirm_synthetic_read: true,
    acknowledge_unspecified_oauth_scope: true,
  });
});

test("malformed, contradictory, oversized, or private response rows fail closed", async () => {
  const input = { confirmSyntheticRead: true, acknowledgeUnspecifiedOAuthScope: true };
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventTypeRead(input, {
    fetcher: async () => new Response("invalid json", { status: 200 }),
  }), /response was malformed/);

  const malformed = eventTypeCatalog();
  malformed.event_types[0].description = "private provider detail";
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventTypeRead(input, {
    fetcher: async () => jsonResponse(malformed),
  }), /malformed or unredacted row/);

  const misboundScope = eventTypeCatalog();
  misboundScope.permission.oauth_scope_disclosure = panelModule.PAYPAL_WEBHOOK_EVENT_TYPE_READ_SCOPE_CANDIDATE;
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventTypeRead(input, {
    fetcher: async () => jsonResponse(misboundScope),
  }), /permission receipt did not match the synthetic-only scope disclosure/);

  const contradictory = eventTypeCatalog();
  contradictory.receipt.provider_writes_attempted = true;
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventTypeRead(input, {
    fetcher: async () => jsonResponse(contradictory),
  }), /receipt was malformed or inconsistent/);

  const oversized = eventTypeCatalog();
  oversized.event_types = Array.from({ length: 51 }, (_, index) => ({ name: `EVENT_${index}`, resource_version: "1.0" }));
  oversized.receipt.event_type_count = 51;
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventTypeRead(input, {
    fetcher: async () => jsonResponse(oversized),
  }), /exceeded its 50-row limit/);
});

test("unauthorized and unavailable protected responses are redacted and never become catalog results", async () => {
  const input = { confirmSyntheticRead: true, acknowledgeUnspecifiedOAuthScope: true };
  for (const status of [401, 403, 409]) {
    await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventTypeRead(input, {
      fetcher: async () => jsonResponse({ error: "owner private detail" }, status),
    }), (error) => error.message.includes("catalog") && !error.message.includes("private detail"));
  }
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventTypeRead(input, {
    fetcher: async () => jsonResponse({ error: "private provider error" }, 503),
  }), (error) => error.message.includes("No complete synthetic event catalog") && !error.message.includes("private provider error"));
});

test("rendered read review binds the bounded GET catalog, redacted schema, and safe unavailable alert", async () => {
  const panelHTML = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(panelHTML, /GET \/v1\/notifications\/webhooks-event-types/);
  assert.match(panelHTML, /https:\/\/uri\.paypal\.com\/services\/applications\/webhooks/);
  assert.match(panelHTML, /event-types OpenAPI operation does not declare its own exact scope/);
  assert.match(panelHTML, /at most 50 event names/);

  const calls = [];
  const result = await panelModule.requestSyntheticPayPalWebhookEventTypeRead({
    confirmSyntheticRead: true,
    acknowledgeUnspecifiedOAuthScope: true,
  }, {
    fetcher: async (url, init) => {
      calls.push({ url: String(url), method: init.method, body: JSON.parse(init.body) });
      return jsonResponse(eventTypeCatalog());
    },
  });
  assert.deepEqual(calls, [{
    url: "/api/v1/execution/paypal/webhooks/event-types/read",
    method: "POST",
    body: { confirm_synthetic_read: true, acknowledge_unspecified_oauth_scope: true },
  }]);
  assert.equal(result.permission.endpoint, "GET /v1/notifications/webhooks-event-types");
  assert.equal(result.receipt.maximum_rows, 50);
  const resultHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalWebhookEventTypeReadSummary, { result }));
  assert.match(resultHTML, /PAYMENT\.CAPTURE\.COMPLETED/);
  assert.match(resultHTML, /CUSTOMER\.DISPUTE\.CREATED/);
  assert.match(resultHTML, /Resource version/);
  assert.match(resultHTML, /descriptions_redacted|Redacted read receipt/);
  assert.doesNotMatch(resultHTML, /private provider detail|access_token|https?:\/\/.*provider/i);

  let failure;
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookEventTypeRead({
    confirmSyntheticRead: true,
    acknowledgeUnspecifiedOAuthScope: true,
  }, {
    fetcher: async () => jsonResponse({ error: "private provider error" }, 503),
  }), (error) => {
    failure = error;
    return error.message.includes("No complete synthetic event catalog") && !error.message.includes("private provider error");
  });
  const failureHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalWebhookEventTypeReadError, { message: failure.message }));
  assert.match(failureHTML, /role="alert"/);
  assert.match(failureHTML, /No complete synthetic event catalog was returned/);
  assert.doesNotMatch(failureHTML, /private provider error/);
});

test("late success or failure is stale after a newer request or unmount", () => {
  assert.equal(panelModule.isCurrentPayPalWebhookEventTypeRead(3, 3), true);
  assert.equal(panelModule.isCurrentPayPalWebhookEventTypeRead(3, 4), false);
});
