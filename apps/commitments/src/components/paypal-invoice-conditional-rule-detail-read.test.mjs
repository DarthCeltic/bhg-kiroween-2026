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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalInvoiceConditionalRuleDetailReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function readResult() {
  const scopes = [...panelModule.PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_SCOPES];
  const operation = panelModule.PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_OPERATION;
  const providerOperation = panelModule.PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_PROVIDER_OPERATION;
  const invoiceID = panelModule.SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_INVOICE_ID;
  const ruleID = panelModule.SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_RULE_ID;
  return {
    state: "known",
    synthetic_only: true,
    invoice_id: invoiceID,
    conditional_rule_id: ruleID,
    permission: {
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    rule: {
      reference: "crr_0123456789abcdef",
      type: "EARLY_PAYMENT_DISCOUNT",
      value_type: "PERCENT",
      value: "5",
      expiry_condition: "SEVEN_DAYS_AFTER_ISSUE_DATE",
      created_at: "2026-11-01T12:00:00Z",
      updated_at: "2026-11-01T12:00:00Z",
    },
    receipt: {
      receipt_id: `picrd_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-05T21:00:00Z",
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      invoice_id: invoiceID,
      conditional_rule_id: ruleID,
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

function checkboxes(node, found = []) {
  if (Array.isArray(node)) { node.forEach((child) => checkboxes(child, found)); return found; }
  if (!React.isValidElement(node)) return found;
  if (node.type === "input" && node.props.type === "checkbox") found.push(node);
  checkboxes(node.props.children, found);
  return found;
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

const invoiceID = "INV2-BHG1-SYN1-DEMO-0001";
const ruleID = "CR-11FF-A725-27C6999C-A699-33CD614E75ED";

test("panel presents exact synthetic IDs, invoice-read scope, and no provider/write path", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Invoice conditional-rule detail/);
  assert.match(html, /Exact synthetic invoice ID: <code>INV2-BHG1-SYN1-DEMO-0001<\/code>/);
  assert.match(html, /Exact synthetic conditional-rule ID: <code>CR-11FF-A725-27C6999C-A699-33CD614E75ED<\/code>/);
  assert.match(html, /GET \/v2\/invoicing\/invoices\/\{id\}\/conditional-rules\/\{conditional_rule_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/read/);
  assert.match(html, /does not contact PayPal/);
  assert.match(html, /I confirm reading this exact local synthetic invoice and rule/);
  assert.match(html, /disabled/);
  assert.doesNotMatch(html, /<input[^>]+(invoice_id|conditional_rule_id)|>\s*(Create|Update|Delete|Send|Record payment)\s*</i);
});

test("summary shows the exact queried rule and redacted receipt only", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalInvoiceConditionalRuleDetailSummary, { result: readResult() }));
  assert.match(html, /CR-11FF-A725-27C6999C-A699-33CD614E75ED/);
  assert.match(html, /EARLY PAYMENT DISCOUNT/);
  assert.match(html, /5%/);
  assert.match(html, /SEVEN DAYS AFTER ISSUE DATE/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not_qualified/);
  assert.match(html, /Provider contacted<\/dt><dd>No/);
  assert.doesNotMatch(html, /private-recipient|private merchant|\/private|replace|delete/i);
});

test("request binds the exact invoice/rule pair and documented scope", async () => {
  const calls = [];
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(readResult());
  };
  const result = await panelModule.requestSyntheticPayPalInvoiceConditionalRuleDetailRead(true, invoiceID, ruleID, true, { fetcher });
  assert.deepEqual(result, readResult());
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/invoices/conditional-rules/detail/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    invoice_id: invoiceID,
    conditional_rule_id: ruleID,
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: ["https://uri.paypal.com/services/invoicing/invoices/read"],
  });
});

test("missing confirmation, changed IDs, or missing scope acknowledgement stops before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(readResult()); };
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceConditionalRuleDetailRead(false, invoiceID, ruleID, true, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceConditionalRuleDetailRead(true, "INV2-BHG1-SYN1-DEMO-0002", ruleID, true, { fetcher }), /exact fixed synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceConditionalRuleDetailRead(true, invoiceID, "CR-11FF-A725-27C6999C-A699-33CD614E75EC", true, { fetcher }), /exact fixed synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceConditionalRuleDetailRead(true, invoiceID, ruleID, false, { fetcher }), /invoice-read scope/);
  assert.equal(calls, 0);
});

test("wrong identity, scope, rule data, provider flags, malformed response, and failure become UNKNOWN", async () => {
  const cases = [
    ["wrong invoice", (value) => { value.invoice_id = "INV2-BHG1-SYN1-DEMO-0002"; }],
    ["wrong rule ID", (value) => { value.conditional_rule_id = "CR-11FF-A725-27C6999C-A699-33CD614E75EC"; }],
    ["wrong exact scope", (value) => { value.permission.documented_oauth_scopes[0] = "https://uri.paypal.com/services/payouts"; }],
    ["missing receipt scope", (value) => { value.receipt.documented_oauth_scopes.pop(); }],
    ["provider contacted", (value) => { value.receipt.external_provider_contacted = true; }],
    ["provider write attempted", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["mismatched rule reference", (value) => { value.rule.reference = "wrong"; }],
    ["unsupported rule type", (value) => { value.rule.type = "LATE_PAYMENT_SURCHARGE"; }],
    ["extra private property", (value) => { value.rule.memo = "private"; }],
  ];
  for (const [name, mutate] of cases) {
    const value = readResult();
    mutate(value);
    await assert.rejects(
      panelModule.requestSyntheticPayPalInvoiceConditionalRuleDetailRead(true, invoiceID, ruleID, true, { fetcher: async () => jsonResponse(value) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalInvoiceConditionalRuleDetailRead(true, invoiceID, ruleID, true, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private/.test(error.message),
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalInvoiceConditionalRuleDetailRead(true, invoiceID, ruleID, true, { fetcher: async () => new Response("not-json") }),
    /malformed; current state is UNKNOWN/,
  );
});

test("overlapping reads and consent invalidation discard stale success or failure", async () => {
  const sequence = panelModule.createPayPalInvoiceConditionalRuleDetailReadSequence();
  const old = deferred();
  const current = deferred();
  const oldRead = panelModule.loadLatestPayPalInvoiceConditionalRuleDetailRead(sequence, true, invoiceID, ruleID, true, { fetcher: () => old.promise });
  const currentRead = panelModule.loadLatestPayPalInvoiceConditionalRuleDetailRead(sequence, true, invoiceID, ruleID, true, { fetcher: () => current.promise });
  old.resolve(jsonResponse(readResult()));
  assert.equal(await oldRead, null);
  current.resolve(jsonResponse(readResult()));
  assert.deepEqual(await currentRead, { kind: "ready", value: readResult() });

  const late = deferred();
  const lateRead = panelModule.loadLatestPayPalInvoiceConditionalRuleDetailRead(sequence, true, invoiceID, ruleID, true, { fetcher: () => late.promise });
  sequence.invalidate();
  late.reject(new Error("late private failure"));
  assert.equal(await lateRead, null);

  const pending = deferred();
  const afterUnmount = panelModule.loadLatestPayPalInvoiceConditionalRuleDetailRead(sequence, true, invoiceID, ruleID, true, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(readResult()));
  assert.equal(await afterUnmount, null);
});

test("mounted invoice/rule detail prevents rapid replay and requires fresh consent after UNKNOWN", async () => {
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
    checkboxes(panel)[0].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    checkboxes(panel)[1].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    const button = findElement(panel, (node) => node.type === "button");
    button.props.onClick();
    button.props.onClick();
    assert.equal(calls.length, 1, "second click before rerender must not send a second local read");
    assert.equal(calls[0].path, panelModule.PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_ROUTE);
    assert.equal(calls[0].init.method, "POST");
    assert.deepEqual(JSON.parse(calls[0].init.body), {
      invoice_id: invoiceID,
      conditional_rule_id: ruleID,
      confirm_synthetic_read: true,
      acknowledge_documented_scopes: [...panelModule.PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_SCOPES],
    });

    pending.resolve(new Response("not-json"));
    for (let tick = 0; tick < 6; tick += 1) await new Promise((done) => setImmediate(done));
    panel = render();
    assert.match(renderToStaticMarkup(panel), /current state is UNKNOWN/);
    assert.equal(checkboxes(panel)[0].props.checked, false);
    assert.equal(checkboxes(panel)[1].props.checked, false);
    assert.equal(findElement(panel, (node) => node.type === "button").props.disabled, true);
    findElement(panel, (node) => node.type === "button").props.onClick();
    assert.equal(calls.length, 1, "UNKNOWN cannot reuse the old approval for another read");

    checkboxes(panel)[0].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    checkboxes(panel)[1].props.onChange({ currentTarget: { checked: true } });
    panel = render();
    findElement(panel, (node) => node.type === "button").props.onClick();
    for (let tick = 0; tick < 6; tick += 1) await new Promise((done) => setImmediate(done));
    assert.equal(calls.length, 2);
    const html = renderToStaticMarkup(render());
    assert.match(html, /Redacted read receipt/);
    assert.match(html, /CR-11FF-A725-27C6999C-A699-33CD614E75ED/);
    assert.doesNotMatch(html, /<button[^>]*>(?:Create|Update|Delete|Send|Record payment)|api-m\.sandbox/i);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
