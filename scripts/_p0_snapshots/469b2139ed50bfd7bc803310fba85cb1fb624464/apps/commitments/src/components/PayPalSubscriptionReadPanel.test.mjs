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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalSubscriptionReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function permission(operation, providerOperation) {
  return {
    operation,
    provider_operation: providerOperation,
    exact_oauth_scope: "https://uri.paypal.com/services/subscriptions",
    scope_description: "Manage plan and subscription",
    access: "read_only",
    owner_confirmed: true,
    local_execution: "deterministic_synthetic_fake",
    provider_permission_state: "not_qualified",
  };
}

function receipt(operation, providerOperation, resultCount = 1, page = 1) {
  return {
    receipt_id: "psr_syntheticreceiptid001",
    receipt_sha256: "a".repeat(64),
    created_at: "2026-11-04T15:00:00Z",
    operation,
    provider_operation: providerOperation,
    exact_oauth_scope: "https://uri.paypal.com/services/subscriptions",
    query_sha256: "b".repeat(64),
    result_sha256: "c".repeat(64),
    result_count: resultCount,
    maximum_results: page === 0 ? 1 : 10,
    page,
    provider_attempts: 1,
    provider: "deterministic_synthetic_fake",
    synthetic_only: true,
    read_only: true,
    external_provider_contacted: false,
    provider_writes_attempted: false,
    has_more: page === 1,
  };
}

function subscription() {
  return {
    subscription_id: "SYNTHETIC-SUBSCRIPTION-001",
    label: "Subscription 01",
    status: "ACTIVE",
    plan_id: "SYNTHETIC-PLAN-001",
    quantity: "1",
    start_time: "2026-10-01T08:00:00Z",
    create_time: "2026-10-01T09:00:00Z",
    status_update_time: "2026-10-01T09:30:00Z",
    update_time: "2026-10-01T10:00:00Z",
    next_billing_time: "2026-11-01T09:00:00Z",
    failed_payments_count: 0,
  };
}

function listResponse() {
  return {
    synthetic_only: true,
    page: 1,
    page_size: 10,
    has_more: true,
    permission: permission("paypal.subscriptions.list.read", "GET /v1/billing/subscriptions"),
    items: [{
      ...subscription(),
      subscriber_name: "Private Name",
      subscriber_email: "subscriber@example.test",
      shipping_address: "Private Address",
      payment_source: "synthetic-payment-source-private",
      last_payment_details: "private payment detail",
      plan_description: "private plan description",
      return_url: "https://example.test/return",
      links: ["https://example.test/paypal/activate"],
    }],
    receipt: receipt("paypal.subscriptions.list.read", "GET /v1/billing/subscriptions", 1),
  };
}

function showResponse() {
  return {
    synthetic_only: true,
    permission: permission("paypal.subscriptions.show.read", "GET /v1/billing/subscriptions/{id}"),
    subscription: {
      ...subscription(),
      subscriber_name: "Private Name",
      subscriber_email: "subscriber@example.test",
      shipping_address: "Private Address",
      payment_source: "synthetic-payment-source-private",
      last_payment_details: "private payment detail",
      outstanding_balance: "private balance",
      plan_name: "private plan label",
      plan_description: "private plan description",
      custom_id: "synthetic-custom-id-private",
      return_url: "https://example.test/return",
      links: ["https://example.test/paypal/cancel"],
    },
    receipt: receipt("paypal.subscriptions.show.read", "GET /v1/billing/subscriptions/{id}", 1, 0),
  };
}

test("panel discloses synthetic-only reads, exact operations, broad scope, and limits", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /does not read credentials, contact PayPal, or change provider state/);
  assert.match(html, /paypal\.subscriptions\.list\.read/);
  assert.match(html, /paypal\.subscriptions\.show\.read/);
  assert.match(html, /GET \/v1\/billing\/subscriptions/);
  assert.match(html, /GET \/v1\/billing\/subscriptions\/\{id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/subscriptions/);
  assert.match(html, /Manage plan &amp; subscription/);
  assert.match(html, /broader create, update, suspend, cancel, and capture operations/);
  assert.match(html, /Merchant permission remains unqualified/);
  assert.match(html, /at most 10 rows per page and stops at page 5/);
  assert.match(html, /I confirm this synthetic-only read-only subscription list/);
  assert.match(html, /No subscription create, update, activation, suspension, cancellation, payment capture, or transaction listing/);
});

test("list and detail summaries omit subscriber, payment-source, plan-text, custom-ID, and link fields", () => {
  const listHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalSubscriptionListSummary, {
    result: listResponse(), onShow: () => {}, showConfirmed: true, showBusy: false,
  }));
  assert.match(listHTML, /Subscription 01/);
  assert.match(listHTML, /ACTIVE/);
  assert.match(listHTML, /SYNTHETIC-PLAN-001/);
  assert.match(listHTML, /SYNTHETIC-SUBSCRIPTION-001/);
  assert.match(listHTML, /Redacted read receipt/);
  assert.match(listHTML, /External provider contacted/);
  assert.match(listHTML, /Provider writes attempted/);
  assert.doesNotMatch(listHTML, /Private Name|subscriber@example\.test|Private Address|synthetic-payment-source|private payment detail|private plan description|example\.test|links/);

  const detailHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalSubscriptionShowSummary, { result: showResponse() }));
  assert.match(detailHTML, /Redacted subscription detail/);
  assert.match(detailHTML, /SYNTHETIC-SUBSCRIPTION-001/);
  assert.match(detailHTML, /Failed payment count/);
  assert.match(detailHTML, /Next billing time/);
  assert.match(detailHTML, /Subscriber data, payment-source details, amounts, plan text, custom IDs, and action links are omitted/);
  assert.doesNotMatch(detailHTML, /Private Name|subscriber@example\.test|Private Address|synthetic-payment-source|private payment detail|private balance|private plan label|private plan description|synthetic-custom-id-private|example\.test|https:\/\/.*link/);
});

test("list request sends only a bounded page and explicit consent to the local API", async () => {
  const calls = [];
  const expected = listResponse();
  const result = await panelModule.requestSyntheticPayPalSubscriptionList({ page: 2, confirmReadOnlyList: true }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/subscriptions/list");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { page: 2, confirm_read_only_list: true });
});

test("detail request accepts only fixed synthetic IDs and explicit consent", async () => {
  const calls = [];
  const expected = showResponse();
  const result = await panelModule.requestSyntheticPayPalSubscriptionShow({ subscriptionID: "SYNTHETIC-SUBSCRIPTION-001", confirmReadOnlyShow: true }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/subscriptions/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { subscription_id: "SYNTHETIC-SUBSCRIPTION-001", confirm_read_only_show: true });
});

test("missing consent, page overflow, and non-fixture IDs fail before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(listResponse()); };
  await assert.rejects(panelModule.requestSyntheticPayPalSubscriptionList({ page: 1, confirmReadOnlyList: false }, { fetcher }), /Confirm this synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalSubscriptionList({ page: 6, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  await assert.rejects(panelModule.requestSyntheticPayPalSubscriptionList({ page: 1.5, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  await assert.rejects(panelModule.requestSyntheticPayPalSubscriptionShow({ subscriptionID: "SYNTHETIC-SUBSCRIPTION-013", confirmReadOnlyShow: true }, { fetcher }), /Select a subscription ID returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalSubscriptionShow({ subscriptionID: "SYNTHETIC-SUBSCRIPTION-001/cancel", confirmReadOnlyShow: true }, { fetcher }), /Select a subscription ID returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalSubscriptionShow({ subscriptionID: "SYNTHETIC-SUBSCRIPTION-001", confirmReadOnlyShow: false }, { fetcher }), /Confirm this synthetic-only/);
  assert.equal(calls, 0);
});

test("owner-boundary and missing-fixture errors are surfaced without fallback data", async () => {
  await assert.rejects(
    panelModule.requestSyntheticPayPalSubscriptionList({ page: 1, confirmReadOnlyList: true }, {
      fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
    }),
    /sensitive owner action could not be verified/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalSubscriptionShow({ subscriptionID: "SYNTHETIC-SUBSCRIPTION-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse({ error: "the synthetic subscription fixture was not found" }, 404),
    }),
    /synthetic subscription fixture was not found/,
  );
});
