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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalInvoiceConditionalRulesReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function readResult(invoiceID = "INV2-BHG1-SYN1-DEMO-0001") {
  const scope = panelModule.PAYPAL_INVOICE_CONDITIONAL_RULES_READ_SCOPE;
  const operation = panelModule.PAYPAL_INVOICE_CONDITIONAL_RULES_READ_OPERATION;
  const providerOperation = panelModule.PAYPAL_INVOICE_CONDITIONAL_RULES_READ_PROVIDER_OPERATION;
  const rules = invoiceID === "INV2-BHG1-SYN1-DEMO-0001" ? [
    {
      reference: "crr_0123456789abcdef",
      type: "EARLY_PAYMENT_DISCOUNT",
      value_type: "PERCENT",
      value: "5",
      expiry_condition: "SEVEN_DAYS_AFTER_ISSUE_DATE",
      created_at: "2026-11-01T12:00:00Z",
      updated_at: "2026-11-01T12:00:00Z",
    },
    {
      reference: "crr_fedcba9876543210",
      type: "AUTO_CANCEL",
      expiry_condition: "SPECIFIC_DATE",
      end_date: "2026-12-31",
      created_at: "2026-11-01T12:00:00Z",
      updated_at: "2026-11-02T12:00:00Z",
    },
  ] : [];
  return {
    state: "known",
    synthetic_only: true,
    invoice_id: invoiceID,
    permission: {
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: [scope],
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    rules,
    receipt: {
      receipt_id: `picrr_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-05T20:00:00Z",
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: [scope],
      invoice_id: invoiceID,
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

test("panel explains the read scope, synthetic boundary, and absence of mutation controls", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Invoice conditional rules/);
  assert.match(html, /Synthetic rehearsal/);
  assert.match(html, /does not contact PayPal/);
  assert.match(html, /makes no external provider request/);
  assert.match(html, /GET \/v2\/invoicing\/invoices\/\{id\}\/conditional-rules/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/read/);
  assert.match(html, /rules may affect invoice outcomes/i);
  assert.match(html, /I confirm a local synthetic read/);
  assert.match(html, /I acknowledge the documented invoice-read scope/);
  assert.match(html, /Review synthetic rules/);
  assert.doesNotMatch(html, />\s*(Create|Update|Delete|Send)\s*</i);
});

test("summary renders safe rule metadata and redacted receipt only", () => {
  const result = readResult();
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalInvoiceConditionalRulesReadSummary, { result }));
  assert.match(html, /EARLY PAYMENT DISCOUNT/);
  assert.match(html, /Value: 5%/);
  assert.match(html, /SEVEN DAYS AFTER ISSUE DATE/);
  assert.match(html, /AUTO CANCEL/);
  assert.match(html, /2026-12-31/);
  assert.match(html, /only reads it and does not create or change it/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not_qualified/);
  assert.doesNotMatch(html, /CR-11FF|recipient@example\.test|private merchant|api-m\.sandbox|delete/i);
});

test("request binds the exact invoice and documented read scope", async () => {
  const calls = [];
  const invoiceID = "INV2-BHG1-SYN1-DEMO-0001";
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(readResult(invoiceID));
  };
  const result = await panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead(invoiceID, true, true, { fetcher });
  assert.deepEqual(result, readResult(invoiceID));
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/invoices/conditional-rules/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    invoice_id: invoiceID,
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: ["https://uri.paypal.com/services/invoicing/invoices/read"],
  });
});

test("missing confirmation, scope acknowledgement, or invalid ID fails before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(readResult()); };
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BHG1-SYN1-DEMO-0001", false, true, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BHG1-SYN1-DEMO-0001", true, false, { fetcher }), /Acknowledge the documented/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BAD", true, true, { fetcher }), /exact synthetic invoice ID/);
  assert.equal(calls, 0);
});

test("mismatched invoice, scope, extra fields, invalid rules, and provider errors fail as UNKNOWN", async () => {
  const invalidCases = [
    ["other invoice", (value) => { value.invoice_id = "INV2-BHG1-SYN1-DEMO-0002"; }],
    ["wrong scope", (value) => { value.permission.documented_oauth_scopes = ["https://uri.paypal.com/services/invoicing/invoices/readwrite"]; }],
    ["live provider claimed", (value) => { value.receipt.external_provider_contacted = true; }],
    ["write attempted claimed", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["extra raw field", (value) => { value.rules[0].recipient_email = "private@example.test"; }],
    ["unknown rule type", (value) => { value.rules[0].type = "AUTOMATIC_SEND"; }],
    ["invalid rule reference", (value) => { value.rules[0].reference = "CR-PRIVATE"; }],
    ["percent over 100", (value) => { value.rules[0].value = "101"; }],
    ["invalid date", (value) => { value.rules[1].end_date = "2026-02-30"; }],
    ["too many rules", (value) => { value.rules = Array.from({ length: 11 }, (_, index) => ({ ...value.rules[0], reference: `crr_${String(index).padStart(16, "0")}` })); value.receipt.result_count = 11; }],
  ];
  for (const [name, mutate] of invalidCases) {
    const result = readResult();
    mutate(result);
    await assert.rejects(
      panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BHG1-SYN1-DEMO-0001", true, true, { fetcher: async () => jsonResponse(result) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BHG1-SYN1-DEMO-0001", true, true, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private provider detail" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private provider detail/.test(error.message),
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BHG1-SYN1-DEMO-0001", true, true, { fetcher: async () => new Response("not-json") }),
    /malformed; current state is UNKNOWN/,
  );
});

test("overlapping reads discard stale completion and unmount invalidates pending output", async () => {
  const sequence = panelModule.createPayPalInvoiceConditionalRulesReadSequence();
  const first = deferred();
  const second = deferred();
  const old = panelModule.loadLatestPayPalInvoiceConditionalRulesRead(sequence, "INV2-BHG1-SYN1-DEMO-0001", true, true, { fetcher: () => first.promise });
  const current = panelModule.loadLatestPayPalInvoiceConditionalRulesRead(sequence, "INV2-BHG1-SYN1-DEMO-0002", true, true, { fetcher: () => second.promise });
  first.resolve(jsonResponse(readResult("INV2-BHG1-SYN1-DEMO-0001")));
  assert.equal(await old, null, "late result for earlier invoice must be discarded");
  second.resolve(jsonResponse(readResult("INV2-BHG1-SYN1-DEMO-0002")));
  assert.deepEqual(await current, { kind: "ready", value: readResult("INV2-BHG1-SYN1-DEMO-0002") });

  const pending = deferred();
  const unmount = panelModule.loadLatestPayPalInvoiceConditionalRulesRead(sequence, "INV2-BHG1-SYN1-DEMO-0001", true, true, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(readResult()));
  assert.equal(await unmount, null);
});

test("mounted conditional-rules read binds one invoice and requires fresh consent after UNKNOWN or ID change", async () => {
  const render = interactiveRender(panelModule.default);
  const pending = deferred();
  const calls = [];
  const priorFetch = globalThis.fetch;
  const firstID = panelModule.SYNTHETIC_CONDITIONAL_RULES_INVOICE_ID;
  const secondID = "INV2-BHG1-SYN1-DEMO-0002";
  globalThis.fetch = async (path, init) => {
    calls.push({ path, init });
    return calls.length === 1 ? pending.promise : jsonResponse(readResult(JSON.parse(init.body).invoice_id));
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
    assert.equal(calls.length, 1, "rapid second submit must not duplicate an exact invoice read");
    assert.equal(calls[0].path, panelModule.PAYPAL_INVOICE_CONDITIONAL_RULES_READ_ROUTE);
    assert.deepEqual(JSON.parse(calls[0].init.body), {
      invoice_id: firstID, confirm_synthetic_read: true,
      acknowledge_documented_scopes: [panelModule.PAYPAL_INVOICE_CONDITIONAL_RULES_READ_SCOPE],
    });

    pending.resolve(new Response("not-json"));
    await settlePanel();
    panel = render();
    assert.match(renderToStaticMarkup(panel), /current state is UNKNOWN/);
    assert.deepEqual(checksIn(panel).map((check) => check.props.checked), [false, false]);
    assert.equal(findElements(panel, (node) => node.type === "button")[0].props.disabled, true);
    submit(oldForm);
    assert.equal(calls.length, 1, "old form handler cannot reuse the uncertain request consent");

    checksIn(panel)[0].props.onChange({ target: { checked: true } });
    panel = render();
    checksIn(panel)[1].props.onChange({ target: { checked: true } });
    panel = render();
    submit(formIn(panel));
    await settlePanel();
    assert.equal(calls.length, 2);
    assert.match(renderToStaticMarkup(render()), /Redacted read receipt/);

    panel = render();
    findElements(panel, (node) => node.type === "input" && node.props.type !== "checkbox")[0]
      .props.onChange({ target: { value: secondID } });
    panel = render();
    assert.deepEqual(checksIn(panel).map((check) => check.props.checked), [false, false],
      "invoice B cannot inherit invoice A's read consent");
    assert.doesNotMatch(renderToStaticMarkup(panel), /Redacted read receipt/);
    assert.equal(findElements(panel, (node) => node.type === "button")[0].props.disabled, true);
    submit(oldForm);
    assert.equal(calls.length, 2);

    checksIn(panel)[0].props.onChange({ target: { checked: true } });
    panel = render();
    checksIn(panel)[1].props.onChange({ target: { checked: true } });
    panel = render();
    submit(formIn(panel));
    await settlePanel();
    assert.equal(calls.length, 3);
    const html = renderToStaticMarkup(render());
    assert.match(html, /No rules are present for this synthetic invoice example/);
    assert.match(html, /Redacted read receipt/);
    assert.doesNotMatch(html, /private@example\.test|api-m\.sandbox|<button[^>]*>(?:Create|Update|Delete|Send|Dispatch|Record payment)/i);
    assert.deepEqual(calls.map(({ init }) => JSON.parse(init.body).invoice_id), [firstID, firstID, secondID]);
    assert.ok(calls.every(({ path, init }) => path === panelModule.PAYPAL_INVOICE_CONDITIONAL_RULES_READ_ROUTE && init.method === "POST"));
  } finally {
    globalThis.fetch = priorFetch;
  }
});
