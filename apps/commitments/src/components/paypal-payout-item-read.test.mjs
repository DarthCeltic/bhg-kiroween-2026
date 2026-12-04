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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalPayoutItemReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function readResult() {
  const operation = panelModule.PAYPAL_PAYOUT_ITEM_SHOW_OPERATION;
  const providerOperation = panelModule.PAYPAL_PAYOUT_ITEM_SHOW_PROVIDER_OPERATION;
  const scope = panelModule.PAYPAL_PAYOUT_ITEM_READ_SCOPE;
  const itemID = panelModule.PAYPAL_PAYOUT_ITEM_READ_ID;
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
    item: {
      payout_item_id: itemID,
      transaction_status: "SUCCESS",
      amount: { currency: "USD", value: "42.50" },
      payout_item_fee: { currency: "USD", value: "0.25" },
      recipient_type: "EMAIL",
      recipient_wallet: "PAYPAL",
      time_processed: "2026-11-01T15:00:00Z",
    },
    receipt: {
      receipt_id: `ppir_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-05T21:00:00Z",
      operation,
      provider_operation: providerOperation,
      exact_oauth_scope: scope,
      payout_item_id: itemID,
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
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

function findElement(node, matches) {
  if (Array.isArray(node)) return node.map((child) => findElement(child, matches)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (matches(node)) return node;
  return findElement(node.props.children, matches);
}

function checkboxNodes(node, result = []) {
  if (Array.isArray(node)) { node.forEach((child) => checkboxNodes(child, result)); return result; }
  if (!React.isValidElement(node)) return result;
  if (node.type === "input" && node.props.type === "checkbox") result.push(node);
  checkboxNodes(node.props.children, result);
  return result;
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

const itemID = "SYNTHETIC-PAYOUT-ITEM-001";

test("panel discloses exact endpoint, broad payout scope, and local no-write boundary", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Review one payout item/);
  assert.match(html, /Exact synthetic payout-item ID: <code>SYNTHETIC-PAYOUT-ITEM-001<\/code>/);
  assert.match(html, /GET \/v1\/payments\/payouts-item\/\{payout_item_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/payments\/payouts/);
  assert.match(html, /same scope covers batch payout creation and cancellation of an unclaimed payout item/);
  assert.match(html, /does not read credentials, contact PayPal/);
  assert.match(html, /I confirm reading this exact local synthetic payout item/);
  assert.match(html, /I acknowledge the payout scope also permits batch payouts and unclaimed-item cancellation/);
  assert.match(html, /disabled/);
  assert.doesNotMatch(html, />\s*(Create batch payout|Cancel unclaimed|Send payout|Dispatch)\s*</i);
});

test("summary exposes amount/status only and states which identity and action fields were omitted", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalPayoutItemSummary, { result: readResult() }));
  assert.match(html, /SUCCESS/);
  assert.match(html, /USD 42\.50/);
  assert.match(html, /USD 0\.25/);
  assert.match(html, /EMAIL \/ PAYPAL/);
  assert.match(html, /Recipient address\/name, transaction and activity identifiers, sender metadata, notes, errors, conversion data, and action links are omitted/);
  assert.match(html, /not_qualified/);
  assert.match(html, /Provider contacted<\/dt><dd>No/);
  assert.doesNotMatch(html, /private-recipient|private note|transaction-private|activity-private|\/cancel|developer\.paypal\.com\/private/i);
});

test("request binds one exact payout-item ID, explicit consent, scope acknowledgment, and no-store same-origin POST", async () => {
  const calls = [];
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(readResult());
  };
  const input = { payoutItemID: itemID, confirmReadOnlyShow: true, acknowledgePayoutScope: true };
  assert.deepEqual(await panelModule.requestSyntheticPayPalPayoutItemShow(input, { fetcher }), readResult());
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/payouts/item/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    payout_item_id: itemID,
    confirm_read_only_show: true,
    acknowledge_payout_scope: true,
  });
});

test("missing confirmation, wrong ID, or missing broad-scope acknowledgement stops before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(readResult()); };
  await assert.rejects(panelModule.requestSyntheticPayPalPayoutItemShow({ payoutItemID: itemID, confirmReadOnlyShow: false, acknowledgePayoutScope: true }, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalPayoutItemShow({ payoutItemID: "SYNTHETIC-PAYOUT-ITEM-002", confirmReadOnlyShow: true, acknowledgePayoutScope: true }, { fetcher }), /exact fixed synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalPayoutItemShow({ payoutItemID: itemID, confirmReadOnlyShow: true, acknowledgePayoutScope: false }, { fetcher }), /write-capable permissions/);
  assert.equal(calls, 0);
});

test("wrong identity, scope, item shape, provider flags, malformed response, and failure become UNKNOWN", async () => {
  const cases = [
    ["wrong item ID", (value) => { value.item.payout_item_id = "SYNTHETIC-PAYOUT-ITEM-002"; }],
    ["wrong receipt item ID", (value) => { value.receipt.payout_item_id = "SYNTHETIC-PAYOUT-ITEM-002"; }],
    ["wrong scope", (value) => { value.permission.exact_oauth_scope = "https://uri.paypal.com/services/refund"; }],
    ["wrong scope description", (value) => { value.permission.scope_description = "read only"; }],
    ["provider contacted", (value) => { value.receipt.external_provider_contacted = true; }],
    ["provider write attempted", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["unsupported item status", (value) => { value.item.transaction_status = "UNRECOGNIZED"; }],
    ["extra personal field", (value) => { value.item.receiver = "private-recipient@example.test"; }],
    ["malformed amount", (value) => { value.item.amount.value = "42 USD"; }],
  ];
  for (const [name, mutate] of cases) {
    const value = readResult();
    mutate(value);
    await assert.rejects(
      panelModule.requestSyntheticPayPalPayoutItemShow({ payoutItemID: itemID, confirmReadOnlyShow: true, acknowledgePayoutScope: true }, { fetcher: async () => jsonResponse(value) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalPayoutItemShow({ payoutItemID: itemID, confirmReadOnlyShow: true, acknowledgePayoutScope: true }, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private/.test(error.message),
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalPayoutItemShow({ payoutItemID: itemID, confirmReadOnlyShow: true, acknowledgePayoutScope: true }, { fetcher: async () => new Response("not-json") }),
    /malformed; current state is UNKNOWN/,
  );
});

test("overlapping reads and consent invalidation discard stale success or failure", async () => {
  const sequence = panelModule.createPayPalPayoutItemReadSequence();
  const input = { payoutItemID: itemID, confirmReadOnlyShow: true, acknowledgePayoutScope: true };
  const old = deferred();
  const current = deferred();
  const oldRead = panelModule.loadLatestPayPalPayoutItemRead(sequence, input, { fetcher: () => old.promise });
  const currentRead = panelModule.loadLatestPayPalPayoutItemRead(sequence, input, { fetcher: () => current.promise });
  old.resolve(jsonResponse(readResult()));
  assert.equal(await oldRead, null);
  current.resolve(jsonResponse(readResult()));
  assert.deepEqual(await currentRead, { kind: "ready", value: readResult() });

  const late = deferred();
  const lateRead = panelModule.loadLatestPayPalPayoutItemRead(sequence, input, { fetcher: () => late.promise });
  sequence.invalidate();
  late.reject(new Error("late private failure"));
  assert.equal(await lateRead, null);

  const pending = deferred();
  const afterUnmount = panelModule.loadLatestPayPalPayoutItemRead(sequence, input, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(readResult()));
  assert.equal(await afterUnmount, null);
});

test("mounted payout-item read blocks rapid replay and requires fresh consent after UNKNOWN", async () => {
  const render = interactiveRender(panelModule.default);
  const pending = deferred();
  const calls = [];
  const priorFetch = globalThis.fetch;
  globalThis.fetch = async (path, init) => {
    calls.push({ path, init });
    return calls.length === 1 ? pending.promise : jsonResponse(readResult());
  };
  try {
    let panel = render();
    checkboxNodes(panel)[0].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    checkboxNodes(panel)[1].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    const button = findElement(panel, (node) => node.type === "button");
    button.props.onClick();
    button.props.onClick();
    assert.equal(calls.length, 1, "a second click before rerender must not send another local read");
    assert.equal(calls[0].path, panelModule.PAYPAL_PAYOUT_ITEM_READ_ROUTE);
    assert.equal(calls[0].init.method, "POST");

    pending.resolve(new Response("not-json"));
    for (let tick = 0; tick < 6; tick += 1) await new Promise((done) => setImmediate(done));
    panel = render();
    assert.match(renderToStaticMarkup(panel), /current state is UNKNOWN/);
    assert.equal(checkboxNodes(panel)[0].props.checked, false);
    assert.equal(checkboxNodes(panel)[1].props.checked, false);
    assert.equal(findElement(panel, (node) => node.type === "button").props.disabled, true);
    findElement(panel, (node) => node.type === "button").props.onClick();
    assert.equal(calls.length, 1, "UNKNOWN cannot reuse the old confirmation");

    checkboxNodes(panel)[0].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    checkboxNodes(panel)[1].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    findElement(panel, (node) => node.type === "button").props.onClick();
    for (let tick = 0; tick < 6; tick += 1) await new Promise((done) => setImmediate(done));
    assert.equal(calls.length, 2, "fresh deliberate consent permits one recovery read");
    const html = renderToStaticMarkup(render());
    assert.match(html, /Redacted local read receipt/);
    assert.doesNotMatch(html, /<button[^>]*>(?:Create|Dispatch|Send|Record payment)|api-m\.sandbox/i);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
