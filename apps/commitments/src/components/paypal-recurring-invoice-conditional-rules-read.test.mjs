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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalRecurringInvoiceConditionalRulesReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function readResult() {
  const scopes = [...panelModule.PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_SCOPES];
  const operation = panelModule.PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_OPERATION;
  const providerOperation = panelModule.PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_PROVIDER_OPERATION;
  const rules = [
    {
      reference: "rrcr_0123456789abcdef",
      type: "EARLY_PAYMENT_DISCOUNT",
      value_type: "PERCENT",
      value: "5",
      expiry_condition: "SEVEN_DAYS_AFTER_ISSUE_DATE",
      created_at: "2026-11-01T12:00:00Z",
      updated_at: "2026-11-01T12:00:00Z",
    },
    {
      reference: "rrcr_fedcba9876543210",
      type: "AUTO_CANCEL",
      expiry_condition: "SPECIFIC_DATE",
      end_date: "2026-12-31",
      created_at: "2026-11-01T12:00:00Z",
      updated_at: "2026-11-02T12:00:00Z",
    },
  ];
  return {
    state: "known",
    synthetic_only: true,
    series_id: "RI-BHG1SYNTHETIC0001",
    permission: {
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    rules,
    receipt: {
      receipt_id: `prcrr_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-05T20:00:00Z",
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      series_id: "RI-BHG1SYNTHETIC0001",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      result_count: rules.length,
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

test("panel shows the fixed series, all three exact scopes, and no live or mutation path", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Recurring-series conditional rules/);
  assert.match(html, /Fixed synthetic series ID: <code>RI-BHG1SYNTHETIC0001<\/code>/);
  assert.match(html, /GET \/v2\/invoicing\/recurring-invoices\/\{id\}\/conditional-rules/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/read/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/internal/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing/);
  assert.match(html, /legacy V1 scope retained for V2 backward compatibility/);
  assert.match(html, /write-capable/);
  assert.match(html, /does not contact PayPal/);
  assert.match(html, /I acknowledge the exact three-scope set above/);
  assert.match(html, /disabled/);
  assert.doesNotMatch(html, /<input[^>]+series_id|>\s*(Create|Update|Delete)\s*</i);
});

test("summary renders only supported rule metadata and redacted receipt", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalRecurringInvoiceConditionalRulesSummary, { result: readResult() }));
  assert.match(html, /EARLY PAYMENT DISCOUNT/);
  assert.match(html, /Value: 5%/);
  assert.match(html, /AUTO CANCEL/);
  assert.match(html, /2026-12-31/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not_qualified/);
  assert.doesNotMatch(html, /CR-11FF|recipient@example\.test|private merchant|api-m\.sandbox|\/update|\/delete/i);
});

test("request sends only confirmation and exact three-scope acknowledgement for the fixed route", async () => {
  const calls = [];
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(readResult());
  };
  const result = await panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRulesRead(true, true, { fetcher });
  assert.deepEqual(result, readResult());
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/recurring-invoices/conditional-rules/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: [
      "https://uri.paypal.com/services/invoicing/invoices/read",
      "https://uri.paypal.com/services/invoicing/internal",
      "https://uri.paypal.com/services/invoicing",
    ],
  });
  assert.equal(Object.hasOwn(JSON.parse(calls[0].init.body), "series_id"), false, "the series ID is fixed server-side");
});

test("missing confirmation or exact scope acknowledgement stops before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(readResult()); };
  await assert.rejects(panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRulesRead(false, true, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRulesRead(true, false, { fetcher }), /all three documented scopes/);
  assert.equal(calls, 0);
});

test("wrong fixed ID, scope set, malformed row, unbounded rows, and provider failure become UNKNOWN", async () => {
  const cases = [
    ["wrong series", (value) => { value.series_id = "RI-BHG1SYNTHETIC0002"; }],
    ["wrong invoice read scope", (value) => { value.permission.documented_oauth_scopes[0] = "https://uri.paypal.com/services/invoicing/invoices/readwrite"; }],
    ["missing legacy scope in receipt", (value) => { value.receipt.documented_oauth_scopes.pop(); }],
    ["provider contacted", (value) => { value.receipt.external_provider_contacted = true; }],
    ["provider write attempted", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["unsupported recurring rule type", (value) => { value.rules[0].type = "LATE_PAYMENT_SURCHARGE"; }],
    ["percent too high", (value) => { value.rules[0].value = "101"; }],
    ["extra private field", (value) => { value.rules[0].recipient_email = "private@example.test"; }],
    ["too many rules", (value) => { value.rules = Array.from({ length: 11 }, (_, index) => ({ ...value.rules[0], reference: `rrcr_${String(index).padStart(16, "0")}` })); value.receipt.result_count = 11; }],
  ];
  for (const [name, mutate] of cases) {
    const value = readResult();
    mutate(value);
    await assert.rejects(
      panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRulesRead(true, true, { fetcher: async () => jsonResponse(value) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRulesRead(true, true, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private detail" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private detail/.test(error.message),
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRulesRead(true, true, { fetcher: async () => new Response("not-json") }),
    /malformed; current state is UNKNOWN/,
  );
});

test("overlapping reads discard late success and failure, and unmount discards pending output", async () => {
  const sequence = panelModule.createPayPalRecurringInvoiceConditionalRulesReadSequence();
  const first = deferred();
  const second = deferred();
  const older = panelModule.loadLatestPayPalRecurringInvoiceConditionalRulesRead(sequence, true, true, { fetcher: () => first.promise });
  const current = panelModule.loadLatestPayPalRecurringInvoiceConditionalRulesRead(sequence, true, true, { fetcher: () => second.promise });
  first.resolve(jsonResponse(readResult()));
  assert.equal(await older, null);
  second.resolve(jsonResponse(readResult()));
  assert.deepEqual(await current, { kind: "ready", value: readResult() });

  const third = deferred();
  const fourth = deferred();
  const oldFailure = panelModule.loadLatestPayPalRecurringInvoiceConditionalRulesRead(sequence, true, true, { fetcher: () => third.promise });
  const currentFailure = panelModule.loadLatestPayPalRecurringInvoiceConditionalRulesRead(sequence, true, true, { fetcher: () => fourth.promise });
  third.reject(new Error("late private failure"));
  assert.equal(await oldFailure, null);
  fourth.resolve(jsonResponse({ state: "UNKNOWN", error: "safe" }, 503));
  const unknown = await currentFailure;
  assert.equal(unknown?.kind, "unknown");
  assert.doesNotMatch(unknown?.message ?? "", /late private failure/);

  const pending = deferred();
  const afterUnmount = panelModule.loadLatestPayPalRecurringInvoiceConditionalRulesRead(sequence, true, true, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(readResult()));
  assert.equal(await afterUnmount, null);
});

test("mounted recurring-series rules read permits one in-flight request and requires fresh consent after UNKNOWN", async () => {
  const render = interactiveRender(panelModule.default);
  const pending = deferred();
  const calls = [];
  const priorFetch = globalThis.fetch;
  globalThis.fetch = async (path, init) => {
    calls.push({ path, init });
    return calls.length === 1 ? pending.promise : jsonResponse(readResult());
  };
  const checksIn = (panel) => findElements(panel, (node) => node.type === "input" && node.props.type === "checkbox");
  const formIn = (panel) => findElements(panel, (node) => node.type === "form")[0];
  const submit = (form) => form.props.onSubmit({ preventDefault() {} });
  try {
    let panel = render();
    checksIn(panel)[0].props.onChange({ target: { checked: true } });
    panel = render();
    checksIn(panel)[1].props.onChange({ target: { checked: true } });
    panel = render();
    const oldForm = formIn(panel);
    submit(oldForm);
    submit(oldForm);
    assert.equal(calls.length, 1, "rapid second submit must not duplicate the local exact-series read");
    assert.equal(calls[0].path, panelModule.PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_ROUTE);
    assert.deepEqual(JSON.parse(calls[0].init.body), {
      confirm_synthetic_read: true,
      acknowledge_documented_scopes: [...panelModule.PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_SCOPES],
    });

    pending.resolve(new Response("not-json"));
    await settlePanel();
    panel = render();
    assert.match(renderToStaticMarkup(panel), /current state is UNKNOWN/);
    assert.deepEqual(checksIn(panel).map((check) => check.props.checked), [false, false]);
    assert.equal(findElements(panel, (node) => node.type === "button")[0].props.disabled, true);
    submit(oldForm);
    assert.equal(calls.length, 1, "stale form handler cannot reuse uncertain-read consent");

    checksIn(panel)[0].props.onChange({ target: { checked: true } });
    panel = render();
    checksIn(panel)[1].props.onChange({ target: { checked: true } });
    panel = render();
    const recoveryForm = formIn(panel);
    submit(recoveryForm);
    await settlePanel();
    assert.equal(calls.length, 2);
    submit(recoveryForm);
    assert.equal(calls.length, 2, "a successful read also consumes its exact local consent");
    const html = renderToStaticMarkup(render());
    assert.match(html, /Redacted read receipt/);
    assert.doesNotMatch(html, /private@example\.test|api-m\.sandbox|<button[^>]*>(?:Create|Update|Delete|Send|Dispatch|Record payment)/i);
    assert.ok(calls.every(({ path, init }) => path === panelModule.PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_ROUTE && init.method === "POST"));
  } finally {
    globalThis.fetch = priorFetch;
  }
});
