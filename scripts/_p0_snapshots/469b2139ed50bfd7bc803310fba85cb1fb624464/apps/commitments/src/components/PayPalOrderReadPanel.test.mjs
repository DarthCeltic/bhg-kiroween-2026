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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalOrderReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function orderResponse() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.order.show.read",
      provider_operation: "GET /v2/checkout/orders/{id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/payment",
      scope_description: "Manage payments and checkout workflow; broader than this fixed read operation",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    order: {
      order_reference: "po_0123456789abcdef",
      intent: "CAPTURE",
      status: "APPROVED",
      create_time: "2026-11-01T12:00:00Z",
      update_time: "2026-11-02T13:15:00Z",
      purchase_unit_count: 1,
      purchase_units: [{ currency_code: "USD", amount: "42.50", item_name: "private synthetic item" }],
      order_id: "SYNTHETICORDER001",
      payer_email: "private-payer@example.test",
      payer_id: "SYNTHETIC-PAYER-ID-001",
      payment_source: "private payment source",
      approval_url: "https://example.test/approve/SYNTHETICORDER001",
      links: ["https://api-m.paypal.com/v2/checkout/orders/SYNTHETICORDER001/capture"],
    },
    receipt: {
      receipt_id: "por_syntheticreceiptid001",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T15:00:00Z",
      operation: "paypal.order.show.read",
      provider_operation: "GET /v2/checkout/orders/{id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/payment",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      result_count: 1,
      maximum_purchase_units: 10,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel discloses the synthetic boundary, exact GET/scope, and broader scope limitation", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /one deterministic local order/);
  assert.match(html, /does not read credentials or contact PayPal/);
  assert.match(html, /broader payment and checkout operations/);
  assert.match(html, /paypal\.order\.show\.read/);
  assert.match(html, /GET \/v2\/checkout\/orders\/\{id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/payments\/payment/);
  assert.match(html, /Manage payments and checkout workflow/);
  assert.match(html, /at most 10 purchase-unit amounts/);
  assert.match(html, /I confirm this synthetic-only read-only order lookup/);
  assert.match(html, /disabled/);
  assert.match(html, /No order creation, update, authorization, capture, refund, or payment action/);
  assert.doesNotMatch(html, /capture order|authorize order|create order/i);
});

test("summary renders bounded order metadata and omits payer, payment, and action details", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalOrderReadSummary, { result: orderResponse() }));
  assert.match(html, /Deterministic synthetic order/);
  assert.match(html, /APPROVED/);
  assert.match(html, /CAPTURE/);
  assert.match(html, /42\.50 USD/);
  assert.match(html, /Redacted order-read receipt/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/payments\/payment/);
  assert.match(html, /External provider contacted/);
  assert.match(html, /Response-only; not durably stored/);
  assert.doesNotMatch(html, /SYNTHETICORDER001|private-payer@example\.test|SYNTHETIC-PAYER-ID-001|private payment source|private synthetic item|approve\/SYNTHETICORDER001|\/capture/);
});

test("request sends only the synthetic order ID and explicit confirmation to the local sub-handler", async () => {
  const calls = [];
  const responseData = orderResponse();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(responseData);
  };
  const result = await panelModule.requestSyntheticPayPalOrderRead({ orderID: " SYNTHETICORDER001 ", confirmReadOnlyLookup: true }, { fetcher });
  assert.deepEqual(result, responseData);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/orders/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { order_id: "SYNTHETICORDER001", confirm_read_only_lookup: true });
});

test("missing consent and malformed IDs fail before a request", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(orderResponse()); };
  await assert.rejects(panelModule.requestSyntheticPayPalOrderRead({ orderID: "SYNTHETICORDER001", confirmReadOnlyLookup: false }, { fetcher }), /Confirm this synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalOrderRead({ orderID: "lowercase", confirmReadOnlyLookup: true }, { fetcher }), /uppercase alphanumeric/);
  await assert.rejects(panelModule.requestSyntheticPayPalOrderRead({ orderID: "BAD/ID", confirmReadOnlyLookup: true }, { fetcher }), /uppercase alphanumeric/);
  assert.equal(calls, 0);
});

test("owner-boundary and not-found errors are surfaced without a result", async () => {
  await assert.rejects(
    panelModule.requestSyntheticPayPalOrderRead({ orderID: "SYNTHETICORDER001", confirmReadOnlyLookup: true }, {
      fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
    }),
    /sensitive owner action could not be verified/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalOrderRead({ orderID: "OTHERORDER001", confirmReadOnlyLookup: true }, {
      fetcher: async () => jsonResponse({ error: "the requested synthetic order sample was not found" }, 404),
    }),
    /synthetic order sample was not found/,
  );
});
