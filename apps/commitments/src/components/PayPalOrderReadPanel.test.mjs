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

function mountedPanel() {
  const slots = [];
  let cursor = 0;
  return {
    render() {
      cursor = 0;
      const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
      const prior = internals.H;
      internals.H = {
        useState(initial) {
          const index = cursor++;
          if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
          return [slots[index].value, (next) => {
            slots[index].value = typeof next === "function" ? next(slots[index].value) : next;
          }];
        },
        useRef(initial) {
          const index = cursor++;
          if (!slots[index]) slots[index] = { value: { current: initial } };
          return slots[index].value;
        },
      };
      let element;
      try { element = panelModule.default(); }
      finally { internals.H = prior; }
      return { element, html: renderToStaticMarkup(element) };
    },
  };
}

function findElements(node, predicate, found = []) {
  if (Array.isArray(node)) node.forEach((child) => findElements(child, predicate, found));
  else if (React.isValidElement(node)) {
    if (predicate(node)) found.push(node);
    findElements(node.props.children, predicate, found);
  }
  return found;
}

async function settle() {
  for (let tick = 0; tick < 5; tick += 1) await new Promise((done) => setImmediate(done));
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
      order_reference: "po_effc6ca5ee6192b2",
      intent: "CAPTURE",
      status: "APPROVED",
      create_time: "2026-11-01T12:00:00Z",
      update_time: "2026-11-02T13:15:00Z",
      purchase_unit_count: 1,
      purchase_units: [{ currency_code: "USD", amount: "42.50" }],
    },
    receipt: {
      receipt_id: `por_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T15:00:00Z",
      operation: "paypal.order.show.read",
      provider_operation: "GET /v2/checkout/orders/{id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/payment",
      query_sha256: "4bb02456da71eceac24c53d27b57165da72bed086f2df00c288d68243759809b",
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
  const result = orderResponse();
  result.order = { ...result.order, order_id: "SYNTHETICORDER001", payer_email: "private-payer@example.test",
    payer_id: "SYNTHETIC-PAYER-ID-001", payment_source: "private payment source",
    approval_url: "https://example.test/approve/SYNTHETICORDER001",
    links: ["https://api-m.paypal.com/v2/checkout/orders/SYNTHETICORDER001/capture"],
    purchase_units: [{ ...result.order.purchase_units[0], item_name: "private synthetic item" }] };
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalOrderReadSummary, { result }));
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
  assert.equal(calls[0].init.cache, "no-store");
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

test("expanded order replies and owner denials stay redacted UNKNOWN", async () => {
  const input = { orderID: "SYNTHETICORDER001", confirmReadOnlyLookup: true };
  const privateText = "SYNTHETIC PRIVATE PAYER DETAIL";
  const base = orderResponse();
  const invalid = [
    { ...base, order: { ...base.order, payer_email: privateText } },
    { ...base, order: { ...base.order, purchase_units: [{ ...base.order.purchase_units[0], item_name: privateText }] } },
    { ...base, order: { ...base.order, status: privateText } },
    { ...base, order: { ...base.order, order_reference: "po_0000000000000000" } },
    { ...base, order: { ...base.order, purchase_unit_count: 2 } },
    { ...base, order: { ...base.order, purchase_units: Array.from({ length: 11 }, () => base.order.purchase_units[0]) } },
    { ...base, permission: { ...base.permission, exact_oauth_scope: "other-scope" } },
    { ...base, receipt: { ...base.receipt, query_sha256: "b".repeat(64) } },
    { ...base, receipt: { ...base.receipt, result_count: 2 } },
    { ...base, receipt: { ...base.receipt, provider_writes_attempted: true } },
    { ...base, receipt: { ...base.receipt, provider_link: privateText } },
  ];
  for (const candidate of invalid) {
    await assert.rejects(panelModule.requestSyntheticPayPalOrderRead(input, {
      fetcher: async () => jsonResponse(candidate),
    }), /UNKNOWN/);
  }
  await assert.rejects(panelModule.requestSyntheticPayPalOrderRead({ orderID: "OTHERORDER001", confirmReadOnlyLookup: true }, {
    fetcher: async () => jsonResponse(base),
  }), /UNKNOWN/, "a successful reply for another selected ID cannot borrow the fixed sample receipt");
  for (const fetcher of [
    async () => jsonResponse({ error: privateText }, 409),
    async () => jsonResponse({ error: privateText }, 404),
    async () => { throw new Error(privateText); },
    async () => new Response("not-json"),
  ]) {
    let failure;
    try { await panelModule.requestSyntheticPayPalOrderRead(input, { fetcher }); }
    catch (cause) { failure = cause; }
    assert.ok(failure instanceof Error);
    assert.match(failure.message, /UNKNOWN/);
    assert.doesNotMatch(failure.message, /SYNTHETIC PRIVATE PAYER DETAIL/);
  }
});

test("mounted order read recovers UNKNOWN only after fresh exact-ID consent", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  let rejectLostRead;
  globalThis.fetch = (path, init) => {
    calls.push({ path: String(path), method: init.method, credentials: init.credentials,
      cache: init.cache, body: JSON.parse(init.body) });
    if (calls.length === 1) return new Promise((_, reject) => { rejectLostRead = reject; });
    return Promise.resolve(jsonResponse(orderResponse()));
  };
  try {
    const panel = mountedPanel();
    let shown = panel.render();
    let consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    consent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    const oldIDAction = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Read synthetic order")[0];
    const idInput = findElements(shown.element, (node) => node.type === "input" && node.props.type !== "checkbox")[0];
    idInput.props.onChange({ target: { value: "OTHERORDER001" } });
    oldIDAction.props.onClick();
    assert.equal(calls.length, 0, "editing the exact ID invalidates the earlier consent before rerender");
    shown = panel.render();
    consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    assert.equal(consent.props.checked, false);
    findElements(shown.element, (node) => node.type === "input" && node.props.type !== "checkbox")[0]
      .props.onChange({ target: { value: "SYNTHETICORDER001" } });
    shown = panel.render();
    consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    consent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    const action = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Read synthetic order")[0];
    action.props.onClick();
    action.props.onClick();
    assert.equal(calls.length, 1, "double click before rerender sends one local read");
    rejectLostRead(new Error("SYNTHETIC PRIVATE PAYER DETAIL"));
    await settle();
    shown = panel.render();
    assert.match(shown.html, /UNKNOWN/);
    assert.doesNotMatch(shown.html, /SYNTHETIC PRIVATE PAYER DETAIL|Redacted order-read receipt/);
    action.props.onClick();
    assert.equal(calls.length, 1, "stale handler cannot replay an uncertain read");
    consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    assert.equal(consent.props.checked, false);
    consent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    const retryAction = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Read synthetic order")[0];
    retryAction.props.onClick();
    await settle();
    shown = panel.render();
    assert.match(shown.html, /po_effc6ca5ee6192b2/);
    assert.match(shown.html, /Redacted order-read receipt/);
    assert.match(shown.html, /por_[a]{24}/);
    retryAction.props.onClick();
    assert.equal(calls.length, 2, "recovered receipt does not revive a stale click");
    assert.deepEqual(calls, [1, 2].map(() => ({
      path: "/api/v1/execution/paypal/orders/show", method: "POST",
      credentials: "same-origin", cache: "no-store",
      body: { order_id: "SYNTHETICORDER001", confirm_read_only_lookup: true },
    })));
    assert.equal(calls.some(({ path }) => /\/create|\/update|\/authorize|\/capture|\/refund|\/dispatch|\/send|\/payment/.test(path)), false);
    assert.doesNotMatch(shown.html, /payer_email|provider_link|SYNTHETIC PRIVATE PAYER DETAIL/);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
