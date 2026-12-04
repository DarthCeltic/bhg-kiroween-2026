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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalSubscriptionTransactionsReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function transaction(ordinal, status, day) {
  return { ordinal, status, amount: "29.00", currency: "USD", time: `2026-10-${day}T12:00:00Z` };
}

function readResult() {
  return {
    state: "synthetic_fixture",
    synthetic_only: true,
    disclosure: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_DISCLOSURE,
    subscription_id: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_ID,
    start_time: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_START,
    end_time: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_END,
    permission: {
      operation: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_OPERATION,
      provider_operation: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_PROVIDER_OPERATION,
      exact_oauth_scope: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_SCOPE,
      operation_access: "read_only",
      scope_write_capable: true,
      scope_description: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_SCOPE_DESCRIPTION,
      owner_confirmed: true,
      scope_acknowledged: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    transactions: [transaction(1, "COMPLETED", "05"), transaction(2, "FAILED", "19"), transaction(3, "PENDING", "26")],
    receipt: {
      receipt_id: `ppstr_${"a".repeat(24)}`,
      receipt_sha256: "b".repeat(64),
      created_at: "2026-11-06T12:30:00Z",
      operation: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_OPERATION,
      provider_operation: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_PROVIDER_OPERATION,
      exact_oauth_scope: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_SCOPE,
      subscription_id: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_ID,
      start_time: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_START,
      end_time: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_END,
      query_sha256: "c".repeat(64),
      result_sha256: "d".repeat(64),
      result_count: 3,
      maximum_results: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_MAX_ROWS,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      scope_write_capable: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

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
  if (Array.isArray(node)) {
    node.forEach((child) => findElements(child, predicate, found));
  } else if (React.isValidElement(node)) {
    if (predicate(node)) found.push(node);
    findElements(node.props.children, predicate, found);
  }
  return found;
}

async function settle() {
  for (let tick = 0; tick < 5; tick += 1) await new Promise((done) => setImmediate(done));
}

test("panel presents fixed query, separate owner/scope confirmations, and the write-capable scope warning", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Review subscription payment history/);
  assert.match(html, /GET \/v1\/billing\/subscriptions\/\{id\}\/transactions/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/subscriptions/);
  assert.match(html, /including create, update, revise, suspend, cancel, activate, and capture/);
  assert.match(html, /SYNTHETIC-SUBSCRIPTION-001/);
  assert.match(html, /2026-10-01T00:00:00Z/);
  assert.match(html, /2026-11-01T00:00:00Z/);
  assert.match(html, /I confirm this exact synthetic subscription-history read/);
  assert.match(html, /I understand this broad scope includes subscription and plan management, including payment capture/);
  assert.match(html, /Provider permission: <strong>not qualified<\/strong>/);
  assert.match(html, /disabled=""/);
});

test("summary renders statuses and redacted amount/time only with a local receipt", () => {
  const value = readResult();
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalSubscriptionTransactionsReadSummary, { result: value }));
  for (const expected of ["COMPLETED", "FAILED", "PENDING", "29.00 USD", "2026-10-05T12:00:00Z", "2026-10-19T12:00:00Z"]) {
    assert.ok(html.includes(expected), `missing ${expected}`);
  }
  assert.match(html, /Local receipt ppstr_[a]{24}/);
  assert.match(html, /Synthetic history is not a real payment outcome or reconciliation record/);
  assert.doesNotMatch(html, /transaction_id|payer_email|payer_name|example\.test|provider link/);
});

test("request builder requires both confirmations and fixes the exact ID and time range", () => {
  const build = panelModule.buildSyntheticPayPalSubscriptionTransactionsReadRequest;
  assert.throws(() => build({ confirmReadOnlyList: false, acknowledgeBroadScope: true }), /Confirm this exact synthetic subscription history/);
  assert.throws(() => build({ confirmReadOnlyList: true, acknowledgeBroadScope: false }), /Acknowledge that the subscriptions scope/);
  assert.deepEqual(build({ confirmReadOnlyList: true, acknowledgeBroadScope: true }), {
    subscription_id: "SYNTHETIC-SUBSCRIPTION-001",
    start_time: "2026-10-01T00:00:00Z",
    end_time: "2026-11-01T00:00:00Z",
    confirm_read_only_list: true,
    acknowledge_broad_scope: true,
  });
});

test("request sends one exact same-origin no-store POST to the protected local route", async () => {
  const calls = [];
  const value = readResult();
  const loaded = await panelModule.requestSyntheticPayPalSubscriptionTransactionsRead(
    { confirmReadOnlyList: true, acknowledgeBroadScope: true },
    { fetcher: async (path, init) => { calls.push({ path, init }); return jsonResponse(value); } },
  );
  assert.deepEqual(loaded, value);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/subscriptions/transactions/list");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    subscription_id: "SYNTHETIC-SUBSCRIPTION-001",
    start_time: "2026-10-01T00:00:00Z",
    end_time: "2026-11-01T00:00:00Z",
    confirm_read_only_list: true,
    acknowledge_broad_scope: true,
  });
});

test("response schema rejects changed scope/query, excess rows, IDs, links, or authority claims", async () => {
  const invalid = [
    { ...readResult(), subscription_id: "I-REAL" },
    { ...readResult(), permission: { ...readResult().permission, provider_permission_state: "qualified" } },
    { ...readResult(), permission: { ...readResult().permission, scope_write_capable: false } },
    { ...readResult(), receipt: { ...readResult().receipt, external_provider_contacted: true } },
    { ...readResult(), transactions: [{ ...transaction(1, "FAILED", "19"), transaction_id: "private-id" }] },
    { ...readResult(), transactions: [transaction(2, "FAILED", "19")] },
    { ...readResult(), disclosure: `${panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_DISCLOSURE} leaked` },
    { ...readResult(), transactions: Array.from({ length: 11 }, (_, index) => transaction(index + 1, "PENDING", "26")) },
  ];
  for (const candidate of invalid) {
    assert.equal(panelModule.isSyntheticPayPalSubscriptionTransactionsReadResult(candidate), false);
  }
  await assert.rejects(panelModule.requestSyntheticPayPalSubscriptionTransactionsRead(
    { confirmReadOnlyList: true, acknowledgeBroadScope: true },
    { fetcher: async () => jsonResponse(invalid[0]) },
  ), /exact synthetic subscription-history contract; current state is UNKNOWN/);
});

test("transport, malformed and denied responses stay UNKNOWN without automatic retry", async () => {
  const input = { confirmReadOnlyList: true, acknowledgeBroadScope: true };
  let calls = 0;
  await assert.rejects(panelModule.requestSyntheticPayPalSubscriptionTransactionsRead(input, {
    fetcher: async () => { calls += 1; throw new Error("private transport detail"); },
  }), /could not be reached; current state is UNKNOWN/);
  await assert.rejects(panelModule.requestSyntheticPayPalSubscriptionTransactionsRead(input, {
    fetcher: async () => { calls += 1; return jsonResponse({ state: "UNKNOWN" }, 503); },
  }), /HTTP 503; current state is UNKNOWN/);
  await assert.rejects(panelModule.requestSyntheticPayPalSubscriptionTransactionsRead(input, {
    fetcher: async () => { calls += 1; return new Response("not-json"); },
  }), /response was malformed; current state is UNKNOWN/);
  assert.equal(calls, 3);
});

test("mounted subscription history keeps one read in flight and requires fresh consent after UNKNOWN", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  let rejectLostRead;
  globalThis.fetch = (path, init) => {
    calls.push({ path: String(path), method: init.method, credentials: init.credentials,
      cache: init.cache, body: JSON.parse(init.body) });
    if (calls.length === 1) return new Promise((_, reject) => { rejectLostRead = reject; });
    return Promise.resolve(jsonResponse(readResult()));
  };
  try {
    const panel = mountedPanel();
    let shown = panel.render();
    const boxes = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
    assert.equal(boxes.length, 2);
    boxes[0].props.onChange({ target: { checked: true } });
    boxes[1].props.onChange({ target: { checked: true } });
    shown = panel.render();
    const action = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Show synthetic history")[0];
    assert.equal(action.props.disabled, false);
    action.props.onClick();
    action.props.onClick();
    assert.equal(calls.length, 1, "a second click before rerender cannot send another local read");

    rejectLostRead(new Error("SYNTHETIC PRIVATE MERCHANT DIAGNOSTIC"));
    await settle();
    shown = panel.render();
    assert.match(shown.html, /current state is UNKNOWN/);
    assert.doesNotMatch(shown.html, /SYNTHETIC PRIVATE MERCHANT DIAGNOSTIC|Local receipt ppstr_/);
    assert.equal(calls.length, 1, "a lost response never triggers an automatic replay");
    action.props.onClick();
    assert.equal(calls.length, 1, "a stale pre-UNKNOWN click cannot replay consumed confirmation");
    assert.equal(findElements(shown.element, (node) => node.type === "button")[0].props.disabled, true);
    const freshBoxes = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox");
    assert.deepEqual(freshBoxes.map((box) => box.props.checked), [false, false]);

    freshBoxes[0].props.onChange({ target: { checked: true } });
    freshBoxes[1].props.onChange({ target: { checked: true } });
    shown = panel.render();
    const retryAction = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Show synthetic history")[0];
    retryAction.props.onClick();
    await settle();
    shown = panel.render();
    assert.match(shown.html, /Local receipt ppstr_[a]{24}/);
    assert.match(shown.html, /COMPLETED|FAILED|PENDING/);
    assert.doesNotMatch(shown.html, /SYNTHETIC PRIVATE MERCHANT DIAGNOSTIC|payer_email|transaction_id/);
    assert.equal(calls.length, 2, "recovery requires one deliberate new local read");
    retryAction.props.onClick();
    assert.equal(calls.length, 2, "a stale post-receipt click cannot replay consumed confirmation");
    assert.deepEqual(calls, [1, 2].map(() => ({
      path: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_ROUTE,
      method: "POST", credentials: "same-origin", cache: "no-store",
      body: { subscription_id: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_ID,
        start_time: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_START,
        end_time: panelModule.PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_END,
        confirm_read_only_list: true, acknowledge_broad_scope: true },
    })));
    assert.equal(calls.some(({ path }) => /\/create|\/dispatch|\/send|\/payment|\/capture/.test(path)), false);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
