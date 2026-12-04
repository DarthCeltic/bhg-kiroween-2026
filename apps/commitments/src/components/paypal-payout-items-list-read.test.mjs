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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalPayoutItemsListReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function listResult() {
  const operation = panelModule.PAYPAL_PAYOUT_ITEMS_LIST_OPERATION;
  const providerOperation = panelModule.PAYPAL_PAYOUT_ITEMS_LIST_PROVIDER_OPERATION;
  const scope = panelModule.PAYPAL_PAYOUT_ITEMS_LIST_SCOPE;
  const batchID = panelModule.PAYPAL_PAYOUT_ITEMS_LIST_BATCH_ID;
  return {
    synthetic_only: true,
    permission: {
      operation,
      provider_operation: providerOperation,
      exact_oauth_scope: scope,
      scope_description: "Payout to a list of recipients",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    batch_id: batchID,
    items: [
      { reference: `ppitem_${"a".repeat(16)}`, status: "SUCCESS", amount: { currency: "USD", value: "42.50" }, fee: { currency: "USD", value: "0.25" }, recipient_type: "EMAIL", recipient_wallet: "PAYPAL", time_processed: "2026-11-01T15:00:00Z" },
      { reference: `ppitem_${"b".repeat(16)}`, status: "PENDING", amount: { currency: "USD", value: "18.00" }, fee: { currency: "USD", value: "0.00" }, recipient_type: "PHONE", recipient_wallet: "PAYPAL" },
      { reference: `ppitem_${"c".repeat(16)}`, status: "FAILED", amount: { currency: "USD", value: "75.00" }, fee: { currency: "USD", value: "0.00" }, recipient_type: "PAYPAL_ID", recipient_wallet: "VENMO" },
    ],
    receipt: {
      receipt_id: `ppil_${"d".repeat(24)}`,
      receipt_sha256: "d".repeat(64),
      created_at: "2026-11-05T21:00:00Z",
      operation,
      provider_operation: providerOperation,
      exact_oauth_scope: scope,
      batch_id: batchID,
      query_sha256: "e".repeat(64),
      result_sha256: "f".repeat(64),
      item_count: 3,
      maximum_items: 10,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

function findElements(node, matches) {
  if (Array.isArray(node)) return node.flatMap((child) => findElements(child, matches));
  if (!React.isValidElement(node)) return [];
  return [...(matches(node) ? [node] : []), ...findElements(node.props.children, matches)];
}

function interactiveRender(component) {
  const slots = [];
  let cursor = 0;
  const hooks = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => { slots[index].value = typeof next === "function" ? next(slots[index].value) : next; }];
    },
    useRef(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: { current: initial } };
      return slots[index].value;
    },
    useEffect() {},
  };
  return () => {
    cursor = 0;
    const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
    const prior = internals.H;
    try { internals.H = hooks; return component(); }
    finally { internals.H = prior; }
  };
}

async function settlePanel() {
  for (let tick = 0; tick < 6; tick += 1) await new Promise((done) => setImmediate(done));
}

const batchID = "SYNTHETIC-PAYOUT-BATCH-001";

test("panel discloses exact batch, endpoint, broad payout scope, and read-only synthetic boundary", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Review payout items/);
  assert.match(html, /Exact synthetic batch ID: <code>SYNTHETIC-PAYOUT-BATCH-001<\/code>/);
  assert.match(html, /GET \/v1\/payments\/payouts\/\{id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/payments\/payouts/);
  assert.match(html, /same scope permits payout batch creation and cancellation of an unclaimed payout item/);
  assert.match(html, /does not read credentials, contact PayPal/);
  assert.match(html, /I confirm listing items for this exact local synthetic payout batch/);
  assert.match(html, /acknowledge this payout scope also permits payout creation and unclaimed-item cancellation/i);
  assert.match(html, /disabled/);
  assert.doesNotMatch(html, />\s*(Create batch payout|Cancel unclaimed|Send payout|Dispatch)\s*</i);
});

test("summary shows bounded redacted status, amount, fee, and opaque references", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalPayoutItemsListSummary, { result: listResult() }));
  assert.match(html, /3 \/ 10/);
  assert.match(html, /ppitem_aaaaaaaaaaaaaaaa/);
  assert.match(html, /SUCCESS/);
  assert.match(html, /USD 42\.50/);
  assert.match(html, /USD 0\.25/);
  assert.match(html, /EMAIL \/ PAYPAL/);
  assert.match(html, /Recipient identity, provider item IDs, transaction\/activity IDs, sender metadata, notes, errors, conversion details, and action links are omitted/);
  assert.match(html, /not_qualified/);
  assert.match(html, /Provider contacted<\/dt><dd>No/);
  assert.doesNotMatch(html, /private-recipient|private note|transaction-private|activity-private|\/cancel|developer\.paypal\.com\/private/i);
});

test("request binds exact batch, explicit consent, scope acknowledgement, and no-store same-origin POST", async () => {
  const calls = [];
  const fetcher = async (path, init = {}) => {
    calls.push({ path: String(path), init });
    return jsonResponse(listResult());
  };
  const input = { batchID, confirmReadOnlyList: true, acknowledgePayoutScope: true };
  assert.deepEqual(await panelModule.requestSyntheticPayPalPayoutItemsList(input, { fetcher }), listResult());
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/payouts/items/list");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    batch_id: batchID,
    confirm_read_only_list: true,
    acknowledge_payout_scope: true,
  });
});

test("missing confirmation, wrong batch, or missing broad-scope acknowledgement stops before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(listResult()); };
  await assert.rejects(panelModule.requestSyntheticPayPalPayoutItemsList({ batchID, confirmReadOnlyList: false, acknowledgePayoutScope: true }, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalPayoutItemsList({ batchID: "SYNTHETIC-PAYOUT-BATCH-002", confirmReadOnlyList: true, acknowledgePayoutScope: true }, { fetcher }), /exact fixed synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalPayoutItemsList({ batchID, confirmReadOnlyList: true, acknowledgePayoutScope: false }, { fetcher }), /create\/cancel capability/);
  assert.equal(calls, 0);
});

test("wrong identity, scope, rows, receipt, write flags, malformed response, and failures become UNKNOWN", async () => {
  const cases = [
    ["wrong batch", (value) => { value.batch_id = "SYNTHETIC-PAYOUT-BATCH-002"; }],
    ["wrong receipt batch", (value) => { value.receipt.batch_id = "SYNTHETIC-PAYOUT-BATCH-002"; }],
    ["wrong scope", (value) => { value.permission.exact_oauth_scope = "https://uri.paypal.com/services/refund"; }],
    ["provider contacted", (value) => { value.receipt.external_provider_contacted = true; }],
    ["provider write attempted", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["extra personal field", (value) => { value.items[0].receiver = "private-recipient@example.test"; }],
    ["unsupported status", (value) => { value.items[0].status = "UNKNOWN"; }],
    ["duplicate reference", (value) => { value.items[1].reference = value.items[0].reference; }],
    ["too many rows", (value) => { value.items = Array.from({ length: 11 }, () => value.items[0]); value.receipt.item_count = 11; }],
    ["malformed amount", (value) => { value.items[0].amount.value = "42 USD"; }],
    ["receipt count mismatch", (value) => { value.receipt.item_count = 2; }],
  ];
  for (const [name, mutate] of cases) {
    const value = listResult();
    mutate(value);
    await assert.rejects(
      panelModule.requestSyntheticPayPalPayoutItemsList({ batchID, confirmReadOnlyList: true, acknowledgePayoutScope: true }, { fetcher: async () => jsonResponse(value) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalPayoutItemsList({ batchID, confirmReadOnlyList: true, acknowledgePayoutScope: true }, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private failure" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private failure/.test(error.message),
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalPayoutItemsList({ batchID, confirmReadOnlyList: true, acknowledgePayoutScope: true }, { fetcher: async () => new Response("not-json") }),
    /malformed; current state is UNKNOWN/,
  );
});

test("overlapping reads and consent invalidation discard stale success or failure", async () => {
  const sequence = panelModule.createPayPalPayoutItemsListSequence();
  const input = { batchID, confirmReadOnlyList: true, acknowledgePayoutScope: true };
  const old = deferred();
  const current = deferred();
  const oldRead = panelModule.loadLatestPayPalPayoutItemsList(sequence, input, { fetcher: () => old.promise });
  const currentRead = panelModule.loadLatestPayPalPayoutItemsList(sequence, input, { fetcher: () => current.promise });
  old.resolve(jsonResponse(listResult()));
  assert.equal(await oldRead, null);
  current.resolve(jsonResponse(listResult()));
  assert.deepEqual(await currentRead, { kind: "ready", value: listResult() });

  const late = deferred();
  const lateRead = panelModule.loadLatestPayPalPayoutItemsList(sequence, input, { fetcher: () => late.promise });
  sequence.invalidate();
  late.reject(new Error("late private failure"));
  assert.equal(await lateRead, null);

  const pending = deferred();
  const afterUnmount = panelModule.loadLatestPayPalPayoutItemsList(sequence, input, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(listResult()));
  assert.equal(await afterUnmount, null);
});

test("mounted payout-items read locks rapid replay and requires fresh exact-batch consent after UNKNOWN", async () => {
  const render = interactiveRender(panelModule.default);
  const pending = deferred();
  const calls = [];
  const priorFetch = globalThis.fetch;
  globalThis.fetch = async (path, init) => {
    calls.push({ path, init });
    return calls.length === 1 ? pending.promise : jsonResponse(listResult());
  };
  try {
    let panel = render();
    let checks = findElements(panel, (node) => node.type === "input" && node.props.type === "checkbox");
    assert.equal(checks.length, 2);
    checks[0].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    checks = findElements(panel, (node) => node.type === "input" && node.props.type === "checkbox");
    checks[1].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    const button = findElements(panel, (node) => node.type === "button")[0];
    button.props.onClick();
    button.props.onClick();
    assert.equal(calls.length, 1, "rapid second click must not issue another local read");
    assert.equal(calls[0].path, panelModule.PAYPAL_PAYOUT_ITEMS_LIST_ROUTE);
    assert.equal(calls[0].init.method, "POST");
    assert.deepEqual(JSON.parse(calls[0].init.body), {
      batch_id: panelModule.PAYPAL_PAYOUT_ITEMS_LIST_BATCH_ID,
      confirm_read_only_list: true,
      acknowledge_payout_scope: true,
    });

    pending.resolve(new Response("not-json"));
    await settlePanel();
    panel = render();
    assert.match(renderToStaticMarkup(panel), /current state is UNKNOWN/);
    checks = findElements(panel, (node) => node.type === "input" && node.props.type === "checkbox");
    assert.deepEqual(checks.map((check) => check.props.checked), [false, false]);
    assert.equal(findElements(panel, (node) => node.type === "button")[0].props.disabled, true);
    button.props.onClick();
    assert.equal(calls.length, 1, "stale click after UNKNOWN cannot reuse either consent");

    checks[0].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    checks = findElements(panel, (node) => node.type === "input" && node.props.type === "checkbox");
    checks[1].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    findElements(panel, (node) => node.type === "button")[0].props.onClick();
    await settlePanel();
    assert.equal(calls.length, 2, "fresh exact-batch and scope consent permits one recovery read");
    const html = renderToStaticMarkup(render());
    assert.match(html, /Redacted local read receipt/);
    assert.match(html, /ppil_dddddddddddddddddddddddd/);
    assert.doesNotMatch(html, /private-recipient|private note|transaction-private|activity-private|<button[^>]*>(?:Create|Cancel|Dispatch|Send|Record payment)|api-m\.sandbox/i);
    assert.ok(calls.every((call) => call.path === panelModule.PAYPAL_PAYOUT_ITEMS_LIST_ROUTE));
  } finally {
    globalThis.fetch = priorFetch;
  }
});
