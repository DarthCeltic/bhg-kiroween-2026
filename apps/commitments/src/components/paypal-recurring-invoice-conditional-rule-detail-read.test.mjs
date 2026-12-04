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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalRecurringInvoiceConditionalRuleDetailReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function readResult() {
  const scopes = [...panelModule.PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_READ_SCOPES];
  const operation = panelModule.PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_READ_OPERATION;
  const providerOperation = panelModule.PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_READ_PROVIDER_OPERATION;
  const seriesID = panelModule.SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_SERIES_ID;
  const ruleID = panelModule.SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_ID;
  return {
    state: "known",
    synthetic_only: true,
    series_id: seriesID,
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
      reference: "rrcr_0123456789abcdef",
      type: "EARLY_PAYMENT_DISCOUNT",
      value_type: "PERCENT",
      value: "5",
      expiry_condition: "SEVEN_DAYS_AFTER_ISSUE_DATE",
      created_at: "2026-11-01T12:00:00Z",
      updated_at: "2026-11-01T12:00:00Z",
    },
    receipt: {
      receipt_id: `prcrd_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-05T21:00:00Z",
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      series_id: seriesID,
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

function findElements(node, matches) {
  if (Array.isArray(node)) return node.flatMap((child) => findElements(child, matches));
  if (!React.isValidElement(node)) return [];
  return [...(matches(node) ? [node] : []), ...findElements(node.props.children, matches)];
}

function interactiveRender(component) {
  const slots = [];
  let cursor = 0;
  let cleanup;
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
    useEffect(effect) {
      if (!cleanup) cleanup = effect();
    },
  };
  return {
    render() {
      cursor = 0;
      const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
      const prior = internals.H;
      try { internals.H = hooks; return component(); }
      finally { internals.H = prior; }
    },
    unmount() { cleanup?.(); },
  };
}

async function settlePanel() {
  for (let tick = 0; tick < 6; tick += 1) await new Promise((done) => setImmediate(done));
}

test("panel shows exact synthetic IDs, all scopes, and no external or mutation path", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Recurring conditional-rule detail/);
  assert.match(html, /Exact synthetic recurring series ID: <code>RI-BHG1SYNTHETIC0001<\/code>/);
  assert.match(html, /Exact synthetic conditional-rule ID: <code>CR-11FF-A725-27C6999C-A699-33CD614E75ED<\/code>/);
  assert.match(html, /GET \/v2\/invoicing\/recurring-invoices\/\{id\}\/conditional-rules\/\{conditional_rule_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/read/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/internal/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing/);
  assert.match(html, /legacy V1 scope retained for V2 backward compatibility/);
  assert.match(html, /does not contact PayPal/);
  assert.match(html, /I confirm reading this exact local synthetic rule/);
  assert.match(html, /disabled/);
  assert.doesNotMatch(html, /<input[^>]+series_id|>\s*(Create|Update|Delete|Send|Record payment)\s*</i);
});

test("summary displays exact queried rule and redacted read receipt only", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalRecurringInvoiceConditionalRuleDetailSummary, { result: readResult() }));
  assert.match(html, /CR-11FF-A725-27C6999C-A699-33CD614E75ED/);
  assert.match(html, /EARLY PAYMENT DISCOUNT/);
  assert.match(html, /5%/);
  assert.match(html, /SEVEN DAYS AFTER ISSUE DATE/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not_qualified/);
  assert.match(html, /Provider contacted<\/dt><dd>No/);
  assert.doesNotMatch(html, /private-recipient|private merchant|\/private|replace|delete/i);
});

test("request binds exact series and rule IDs plus every documented scope", async () => {
  const calls = [];
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(readResult());
  };
  const result = await panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRuleDetailRead(
    true, panelModule.SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_ID, true, { fetcher },
  );
  assert.deepEqual(result, readResult());
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/recurring-invoices/conditional-rules/detail/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    confirm_synthetic_read: true,
    conditional_rule_id: "CR-11FF-A725-27C6999C-A699-33CD614E75ED",
    acknowledge_documented_scopes: [
      "https://uri.paypal.com/services/invoicing/invoices/read",
      "https://uri.paypal.com/services/invoicing/internal",
      "https://uri.paypal.com/services/invoicing",
    ],
  });
  assert.equal(Object.hasOwn(JSON.parse(calls[0].init.body), "series_id"), false, "series ID stays fixed server-side");
});

test("missing confirmation, changed rule ID, or missing scope acknowledgement stops before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(readResult()); };
  const ruleID = panelModule.SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_ID;
  await assert.rejects(panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRuleDetailRead(false, ruleID, true, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRuleDetailRead(true, "CR-11FF-A725-27C6999C-A699-33CD614E75EC", true, { fetcher }), /exact fixed synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRuleDetailRead(true, ruleID, false, { fetcher }), /all three documented scopes/);
  assert.equal(calls, 0);
});

test("wrong identity, scope, rule data, provider flags, malformed response, and failure become UNKNOWN", async () => {
  const cases = [
    ["wrong series", (value) => { value.series_id = "RI-BHG1SYNTHETIC0002"; }],
    ["wrong rule ID", (value) => { value.conditional_rule_id = "CR-11FF-A725-27C6999C-A699-33CD614E75EC"; }],
    ["wrong exact scope", (value) => { value.permission.documented_oauth_scopes[2] = "https://uri.paypal.com/services/payouts"; }],
    ["missing legacy receipt scope", (value) => { value.receipt.documented_oauth_scopes.pop(); }],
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
      panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRuleDetailRead(true, panelModule.SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_ID, true, { fetcher: async () => jsonResponse(value) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRuleDetailRead(true, panelModule.SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_ID, true, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private/.test(error.message),
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalRecurringInvoiceConditionalRuleDetailRead(true, panelModule.SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_ID, true, { fetcher: async () => new Response("not-json") }),
    /malformed; current state is UNKNOWN/,
  );
});

test("overlapping reads and consent invalidation discard stale success or failure", async () => {
  const sequence = panelModule.createPayPalRecurringInvoiceConditionalRuleDetailReadSequence();
  const ruleID = panelModule.SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_ID;
  const old = deferred();
  const current = deferred();
  const oldRead = panelModule.loadLatestPayPalRecurringInvoiceConditionalRuleDetailRead(sequence, true, ruleID, true, { fetcher: () => old.promise });
  const currentRead = panelModule.loadLatestPayPalRecurringInvoiceConditionalRuleDetailRead(sequence, true, ruleID, true, { fetcher: () => current.promise });
  old.resolve(jsonResponse(readResult()));
  assert.equal(await oldRead, null);
  current.resolve(jsonResponse(readResult()));
  assert.deepEqual(await currentRead, { kind: "ready", value: readResult() });

  const late = deferred();
  const lateRead = panelModule.loadLatestPayPalRecurringInvoiceConditionalRuleDetailRead(sequence, true, ruleID, true, { fetcher: () => late.promise });
  sequence.invalidate();
  late.reject(new Error("late private failure"));
  assert.equal(await lateRead, null);

  const pending = deferred();
  const afterUnmount = panelModule.loadLatestPayPalRecurringInvoiceConditionalRuleDetailRead(sequence, true, ruleID, true, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(readResult()));
  assert.equal(await afterUnmount, null);
});

test("mounted recurring rule detail consumes exact consent and ignores replay or late read after unmount", async () => {
  const mounted = interactiveRender(panelModule.default);
  const pending = deferred();
  const late = deferred();
  const calls = [];
  const priorFetch = globalThis.fetch;
  globalThis.fetch = async (path, init) => {
    calls.push({ path, init });
    if (calls.length === 1) return pending.promise;
    if (calls.length === 3) return late.promise;
    return jsonResponse(readResult());
  };
  const checksIn = (panel) => findElements(panel, (node) => node.type === "input" && node.props.type === "checkbox");
  const formIn = (panel) => findElements(panel, (node) => node.type === "form")[0];
  const submit = (form) => form.props.onSubmit({ preventDefault() {} });
  const consent = () => {
    let panel = mounted.render();
    checksIn(panel)[0].props.onChange({ target: { checked: true } });
    panel = mounted.render();
    checksIn(panel)[1].props.onChange({ target: { checked: true } });
    return mounted.render();
  };
  try {
    const firstForm = formIn(consent());
    submit(firstForm);
    submit(firstForm);
    assert.equal(calls.length, 1, "rapid second submit must not issue another exact local read");
    assert.deepEqual(JSON.parse(calls[0].init.body), {
      confirm_synthetic_read: true,
      conditional_rule_id: panelModule.SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_ID,
      acknowledge_documented_scopes: [...panelModule.PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_READ_SCOPES],
    });

    pending.resolve(new Response("not-json"));
    await settlePanel();
    let panel = mounted.render();
    assert.match(renderToStaticMarkup(panel), /current state is UNKNOWN/);
    assert.deepEqual(checksIn(panel).map((check) => check.props.checked), [false, false]);
    assert.equal(findElements(panel, (node) => node.type === "button")[0].props.disabled, true);
    submit(firstForm);
    assert.equal(calls.length, 1, "uncertain result cannot reuse the prior form consent");

    const recoveryForm = formIn(consent());
    submit(recoveryForm);
    await settlePanel();
    assert.equal(calls.length, 2);
    assert.match(renderToStaticMarkup(mounted.render()), /Redacted read receipt/);
    submit(recoveryForm);
    assert.equal(calls.length, 2, "successful read also consumes exact consent");

    const lateForm = formIn(consent());
    submit(lateForm);
    assert.equal(calls.length, 3);
    mounted.unmount();
    submit(lateForm);
    assert.equal(calls.length, 3, "unmounted form handler cannot replay a read");
    late.resolve(jsonResponse(readResult()));
    await settlePanel();
    const fresh = interactiveRender(panelModule.default).render();
    const html = renderToStaticMarkup(fresh);
    assert.doesNotMatch(html, /Redacted read receipt|private@example\.test|api-m\.sandbox/);
    assert.deepEqual(checksIn(fresh).map((check) => check.props.checked), [false, false]);
    assert.doesNotMatch(html, /<button[^>]*>(?:Create|Update|Delete|Send|Dispatch|Record payment)/i);
    assert.ok(calls.every(({ path, init }) => path === panelModule.PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULE_DETAIL_READ_ROUTE && init.method === "POST"));
  } finally {
    globalThis.fetch = priorFetch;
  }
});
