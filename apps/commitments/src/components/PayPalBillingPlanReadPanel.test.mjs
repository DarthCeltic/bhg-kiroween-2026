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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalBillingPlanReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function mountedPanel() {
  const states = [];
  let cursor = 0;
  return {
    render() {
      cursor = 0;
      const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
      const prior = internals.H;
      internals.H = { useState(initial) {
        const index = cursor++;
        if (!(index in states)) states[index] = typeof initial === "function" ? initial() : initial;
        return [states[index], (next) => { states[index] = typeof next === "function" ? next(states[index]) : next; }];
      } };
      let element;
      try { element = panelModule.default(); }
      finally { internals.H = prior; }
      return { element, html: renderToStaticMarkup(element) };
    },
  };
}

function findElement(node, matches) {
  if (Array.isArray(node)) return node.map((child) => findElement(child, matches)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (matches(node)) return node;
  return findElement(node.props.children, matches);
}

function permission(operation, providerOperation) {
  return {
    operation,
    provider_operation: providerOperation,
    exact_oauth_scope: "https://uri.paypal.com/services/subscriptions",
    scope_description: "Manage plan & subscription",
    access: "read_only",
    owner_confirmed: true,
    local_execution: "deterministic_synthetic_fake",
    provider_permission_state: "not_qualified",
  };
}

function receipt(operation, providerOperation, resultCount = 1, page = 0) {
  return {
    receipt_id: "pbr_syntheticreceiptid001",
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

function planRow(sequence = 1) {
  return {
    plan_id: `SYNTHETIC-PLAN-${String(sequence).padStart(3, "0")}`,
    product_id: "SYNTHETIC-PRODUCT-001",
    label: `Billing plan ${String(sequence).padStart(2, "0")}`,
    status: "ACTIVE",
    billing_cycle_count: 2,
    create_time: "2026-10-02T09:00:00Z",
    update_time: "2026-10-02T10:00:00Z",
  };
}

function listResponse() {
  return {
    synthetic_only: true,
    page: 1,
    page_size: 10,
    has_more: true,
    permission: permission("paypal.billing_plans.list.read", "GET /v1/billing/plans"),
    items: [{
      ...planRow(),
      name: "Private merchant plan name",
      description: "Private free-text plan description",
      return_url: "https://example.test/private-return",
      cancel_url: "https://example.test/private-cancel",
      links: ["https://example.test/paypal/activate"],
    }],
    receipt: receipt("paypal.billing_plans.list.read", "GET /v1/billing/plans", 1, 1),
  };
}

function showResponse() {
  return {
    synthetic_only: true,
    permission: permission("paypal.billing_plans.show.read", "GET /v1/billing/plans/{id}"),
    plan: {
      ...planRow(),
      billing_cycles: [
        { sequence: 1, tenure_type: "TRIAL", interval_unit: "WEEK", interval_count: 1, total_cycles: 2, currency_code: "USD", price: "0.00" },
        { sequence: 2, tenure_type: "REGULAR", interval_unit: "MONTH", interval_count: 1, total_cycles: 0, currency_code: "USD", price: "20.00" },
      ],
      name: "Private merchant plan name",
      description: "Private free-text plan description",
      merchant_preferences: { return_url: "https://example.test/private-return", cancel_url: "https://example.test/private-cancel" },
      links: ["https://example.test/paypal/deactivate"],
    },
    receipt: receipt("paypal.billing_plans.show.read", "GET /v1/billing/plans/{id}"),
  };
}

test("panel discloses synthetic-only reads, exact operations, shared scope, limits, and unqualified merchant permission", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /does not read credentials, contact PayPal, store merchant plans, or change provider state/);
  assert.match(html, /paypal\.billing_plans\.list\.read/);
  assert.match(html, /paypal\.billing_plans\.show\.read/);
  assert.match(html, /GET \/v1\/billing\/plans/);
  assert.match(html, /GET \/v1\/billing\/plans\/\{id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/subscriptions/);
  assert.match(html, /Manage plan &amp; subscription/);
  assert.match(html, /plan create, update, activate, deactivate, pricing changes/);
  assert.match(html, /Merchant permission remains unqualified/);
  assert.match(html, /At most 10 rows per page; local page selection is capped at 5/);
  assert.match(html, /I confirm the synthetic read-only billing plan list/);
  assert.match(html, /List synthetic plans/);
});

test("list and detail summaries render only redacted fixed-fixture metadata", () => {
  const listHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalBillingPlanListSummary, { result: listResponse() }));
  assert.match(listHTML, /Billing plan 01/);
  assert.match(listHTML, /SYNTHETIC-PLAN-001/);
  assert.match(listHTML, /SYNTHETIC-PRODUCT-001/);
  assert.match(listHTML, /Redacted read receipt/);
  assert.match(listHTML, /External provider contacted/);
  assert.match(listHTML, /Provider writes attempted/);
  assert.doesNotMatch(listHTML, /Private merchant plan name|Private free-text plan description|private-return|private-cancel|example\.test|activate/);

  const detailHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalBillingPlanShowSummary, { result: showResponse() }));
  assert.match(detailHTML, /Redacted billing plan detail/);
  assert.match(detailHTML, /TRIAL/);
  assert.match(detailHTML, /Every 1 month/);
  assert.match(detailHTML, /USD 20\.00/);
  assert.match(detailHTML, /Ongoing/);
  assert.match(detailHTML, /Plan names, descriptions, tax data, setup fees, merchant URLs, payer data, and provider links are omitted/);
  assert.doesNotMatch(detailHTML, /Private merchant plan name|Private free-text plan description|private-return|private-cancel|example\.test|deactivate/);
});

test("list request sends only a bounded page and explicit consent to the local API", async () => {
  const calls = [];
  const expected = listResponse();
  const result = await panelModule.requestSyntheticPayPalBillingPlanList({ page: 2, confirmReadOnlyList: true }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse({ ...expected, page: 2, items: [], has_more: false, receipt: receipt(expected.receipt.operation, expected.receipt.provider_operation, 0, 2) }); },
  });
  assert.equal(result.page, 2);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/billing-plans/list");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { page: 2, confirm_read_only_list: true });
});

test("detail request accepts only fixed synthetic IDs and explicit consent", async () => {
  const calls = [];
  const expected = showResponse();
  const result = await panelModule.requestSyntheticPayPalBillingPlanShow({ planID: "SYNTHETIC-PLAN-001", confirmReadOnlyShow: true }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/billing-plans/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { plan_id: "SYNTHETIC-PLAN-001", confirm_read_only_show: true });
  assert.deepEqual(panelModule.buildSyntheticPayPalBillingPlanShowRequest({ planID: "SYNTHETIC-PLAN-001", confirmReadOnlyShow: true }), {
    plan_id: "SYNTHETIC-PLAN-001", confirm_read_only_show: true,
  });
});

test("missing consent, page overflow, and non-fixture IDs fail before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(listResponse()); };
  await assert.rejects(panelModule.requestSyntheticPayPalBillingPlanList({ page: 1, confirmReadOnlyList: false }, { fetcher }), /Confirm this synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalBillingPlanList({ page: 6, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  await assert.rejects(panelModule.requestSyntheticPayPalBillingPlanList({ page: 1.5, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  await assert.rejects(panelModule.requestSyntheticPayPalBillingPlanShow({ planID: "SYNTHETIC-PLAN-013", confirmReadOnlyShow: true }, { fetcher }), /Select a billing plan ID returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalBillingPlanShow({ planID: "SYNTHETIC-PLAN-001/deactivate", confirmReadOnlyShow: true }, { fetcher }), /Select a billing plan ID returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalBillingPlanShow({ planID: "SYNTHETIC-PLAN-001", confirmReadOnlyShow: false }, { fetcher }), /Confirm this synthetic-only/);
  assert.equal(calls, 0);
});

test("unqualified boundary errors and unsafe response contracts fail without fallback data", async () => {
  await assert.rejects(
    panelModule.requestSyntheticPayPalBillingPlanList({ page: 1, confirmReadOnlyList: true }, {
      fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
    }),
    /Owner verification.*UNKNOWN/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalBillingPlanShow({ planID: "SYNTHETIC-PLAN-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse({ ...showResponse(), receipt: { ...showResponse().receipt, provider_writes_attempted: true } }),
    }),
    /synthetic read-only billing plan contract/,
  );
});

test("billing plan list and detail failures stay UNKNOWN without reflecting private response text", async () => {
  const privateResponse = "SYNTHETIC PRIVATE MERCHANT MEMO: account operator draft";
  for (const [name, route, request] of [
    ["list", "/api/v1/execution/paypal/billing-plans/list", (fetcher) =>
      panelModule.requestSyntheticPayPalBillingPlanList({ page: 1, confirmReadOnlyList: true }, { fetcher })],
    ["detail", "/api/v1/execution/paypal/billing-plans/show", (fetcher) =>
      panelModule.requestSyntheticPayPalBillingPlanShow({ planID: "SYNTHETIC-PLAN-001", confirmReadOnlyShow: true }, { fetcher })],
  ]) {
    for (const status of [409, 503]) {
      const calls = [];
      const fetcher = async (path, init) => {
        calls.push({ path: String(path), method: init.method });
        return jsonResponse({ error: privateResponse, provider_response: { detail: privateResponse } }, status);
      };
      let failure;
      try { await request(fetcher); } catch (cause) { failure = cause; }
      assert.ok(failure instanceof Error, `${name} HTTP ${status} must fail closed`);
      assert.match(failure.message, /UNKNOWN/);
      assert.doesNotMatch(failure.message, /SYNTHETIC PRIVATE MERCHANT MEMO|account operator draft/);
      assert.deepEqual(calls, [{ path: route, method: "POST" }], "only the local read-confirmation route was called");
    }
    let transportFailure;
    try {
      await request(async () => { throw new Error(privateResponse); });
    } catch (cause) { transportFailure = cause; }
    assert.ok(transportFailure instanceof Error);
    assert.match(transportFailure.message, /UNKNOWN/);
    assert.doesNotMatch(transportFailure.message, /SYNTHETIC PRIVATE MERCHANT MEMO|account operator draft/);
  }
});

test("mounted billing plan read shows a redacted UNKNOWN error with one local read confirmation", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (path, init) => {
    calls.push({ path: String(path), method: init.method, body: JSON.parse(init.body) });
    return jsonResponse({ error: "SYNTHETIC PRIVATE MERCHANT MEMO: account operator draft" }, 503);
  };
  try {
    const panel = mountedPanel();
    let shown = panel.render();
    const consent = findElement(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
    assert.ok(consent);
    consent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    const form = findElement(shown.element, (node) => node.type === "form");
    assert.ok(form);
    form.props.onSubmit({ preventDefault() {} });
    for (let tick = 0; tick < 5; tick += 1) await new Promise((done) => setImmediate(done));
    shown = panel.render();
    assert.match(shown.html, /current state is UNKNOWN/);
    assert.doesNotMatch(shown.html, /SYNTHETIC PRIVATE MERCHANT MEMO|account operator draft/);
    assert.doesNotMatch(shown.html, /Redacted billing plan detail/);
    assert.deepEqual(calls, [{ path: "/api/v1/execution/paypal/billing-plans/list", method: "POST",
      body: { page: 1, confirm_read_only_list: true } }]);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
