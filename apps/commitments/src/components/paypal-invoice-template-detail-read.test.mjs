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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalInvoiceTemplateDetailReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function readResult() {
  const operation = panelModule.PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_OPERATION;
  const providerOperation = panelModule.PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_PROVIDER_OPERATION;
  const scope = panelModule.PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_SCOPE;
  const templateID = panelModule.SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID;
  return {
    state: "known",
    synthetic_only: true,
    template_id: templateID,
    permission: {
      operation,
      provider_operation: providerOperation,
      exact_oauth_scope: scope,
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    template: {
      default_template: false,
      currency_code: "USD",
      payment_term: "NET_30",
      allow_tip: false,
      tax_inclusive: false,
      tax_calculated_after_discount: true,
      allow_partial_payment: false,
      show_additional_item_fields: true,
    },
    receipt: {
      receipt_id: `ptdr_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-05T22:15:00Z",
      operation,
      provider_operation: providerOperation,
      exact_oauth_scope: scope,
      template_id: templateID,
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

test("panel shows exact ID, one exact scope, synthetic boundary, omissions, and read-only behavior", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Review one invoice template/);
  assert.match(html, /Exact synthetic template ID: <code>TEMP-BHG2026SYNTH00001<\/code>/);
  assert.match(html, /GET \/v2\/invoicing\/templates\/\{template_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/read/);
  assert.match(html, /PayPal also documents the special ID <code>@default<\/code>/);
  assert.match(html, /does not read credentials or contact PayPal/);
  assert.match(html, /I confirm reading this exact synthetic template/);
  assert.match(html, /I acknowledge the exact invoice-read scope/);
  assert.match(html, /business and recipient names\/contact details/);
  assert.match(html, /payment credentials, attachment URLs, template links/);
  assert.match(html, /disabled/);
  assert.match(html, /does not create or associate an invoice, send invoices, record payments/);
});

test("summary renders only safe template settings and redacted receipt", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalInvoiceTemplateDetailSummary, { result: readResult() }));
  assert.match(html, /Redacted template settings/);
  assert.match(html, /TEMP-BHG2026SYNTH00001/);
  assert.match(html, /USD/);
  assert.match(html, /NET 30/);
  assert.match(html, /Tax calculated after discount/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not_qualified/);
  assert.doesNotMatch(html, /business_name|contact_email|invoicer|recipient|address|attachment|credential|replace|delete|private/i);
});

test("request sends only exact ID, explicit confirmation, and exact scope acknowledgement", async () => {
  const calls = [];
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(readResult());
  };
  const result = await panelModule.requestSyntheticPayPalInvoiceTemplateDetailRead(
    panelModule.SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID, true, true, { fetcher },
  );
  assert.deepEqual(result, readResult());
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/invoice-templates/detail/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    template_id: "TEMP-BHG2026SYNTH00001",
    confirm_exact_read: true,
    acknowledge_exact_scope: true,
  });
});

test("wrong ID or missing confirmation and scope stop before request", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(readResult()); };
  const templateID = panelModule.SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID;
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceTemplateDetailRead("@default", true, true, { fetcher }), /exact fixed synthetic template ID/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceTemplateDetailRead(templateID, false, true, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceTemplateDetailRead(templateID, true, false, { fetcher }), /Acknowledge the exact invoice-read scope/);
  assert.equal(calls, 0);
});

test("mismatched identity, added sensitive fields, bad scope, invalid settings, and failures become UNKNOWN", async () => {
  const cases = [
    ["wrong template ID", (value) => { value.template_id = "TEMP-19V05281TU309413B"; }],
    ["wrong receipt scope", (value) => { value.receipt.exact_oauth_scope = "https://uri.paypal.com/services/invoicing/invoices/readwrite"; }],
    ["provider contacted", (value) => { value.receipt.external_provider_contacted = true; }],
    ["provider write attempted", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["added contact field", (value) => { value.template.invoicer_email = "private@example.test"; }],
    ["invalid currency", (value) => { value.template.currency_code = "US"; }],
    ["invalid payment term", (value) => { value.template.payment_term = "NET_365"; }],
    ["malformed receipt", (value) => { value.receipt.receipt_id = "bad"; }],
  ];
  const templateID = panelModule.SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID;
  for (const [name, mutate] of cases) {
    const value = readResult();
    mutate(value);
    await assert.rejects(
      panelModule.requestSyntheticPayPalInvoiceTemplateDetailRead(templateID, true, true, { fetcher: async () => jsonResponse(value) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalInvoiceTemplateDetailRead(templateID, true, true, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private provider detail" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private provider detail/.test(error.message),
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalInvoiceTemplateDetailRead(templateID, true, true, { fetcher: async () => new Response("not-json") }),
    /malformed; current state is UNKNOWN/,
  );
});

test("late request outputs are discarded after overlap, consent change, or unmount", async () => {
  const sequence = panelModule.createPayPalInvoiceTemplateDetailReadSequence();
  const templateID = panelModule.SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID;
  const first = deferred();
  const second = deferred();
  const stale = panelModule.loadLatestPayPalInvoiceTemplateDetailRead(sequence, templateID, true, true, { fetcher: () => first.promise });
  const current = panelModule.loadLatestPayPalInvoiceTemplateDetailRead(sequence, templateID, true, true, { fetcher: () => second.promise });
  first.resolve(jsonResponse(readResult()));
  assert.equal(await stale, null);
  second.resolve(jsonResponse(readResult()));
  assert.deepEqual(await current, { kind: "ready", value: readResult() });

  const afterConsentChange = deferred();
  const consentRead = panelModule.loadLatestPayPalInvoiceTemplateDetailRead(sequence, templateID, true, true, { fetcher: () => afterConsentChange.promise });
  sequence.invalidate();
  afterConsentChange.resolve(jsonResponse({ state: "UNKNOWN" }, 503));
  assert.equal(await consentRead, null);

  const pending = deferred();
  const unmounted = panelModule.loadLatestPayPalInvoiceTemplateDetailRead(sequence, templateID, true, true, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(readResult()));
  assert.equal(await unmounted, null);
});

test("mounted template detail refuses rapid replay and requires fresh consent after UNKNOWN", async () => {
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
    checkboxes(panel)[0].props.onChange({ target: { checked: true } });
    panel = render();
    checkboxes(panel)[1].props.onChange({ target: { checked: true } });
    panel = render();
    const button = findElement(panel, (node) => node.type === "button");
    button.props.onClick();
    button.props.onClick();
    assert.equal(calls.length, 1, "second click before rerender must not duplicate the local read");
    assert.equal(calls[0].path, panelModule.PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_ROUTE);
    assert.equal(calls[0].init.method, "POST");
    assert.deepEqual(JSON.parse(calls[0].init.body), {
      template_id: panelModule.SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID,
      confirm_exact_read: true,
      acknowledge_exact_scope: true,
    });

    pending.resolve(new Response("not-json"));
    for (let tick = 0; tick < 6; tick += 1) await new Promise((done) => setImmediate(done));
    panel = render();
    assert.match(renderToStaticMarkup(panel), /current state is UNKNOWN/);
    assert.equal(checkboxes(panel)[0].props.checked, false);
    assert.equal(checkboxes(panel)[1].props.checked, false);
    assert.equal(findElement(panel, (node) => node.type === "button").props.disabled, true);
    findElement(panel, (node) => node.type === "button").props.onClick();
    assert.equal(calls.length, 1, "UNKNOWN cannot reuse consent");

    checkboxes(panel)[0].props.onChange({ target: { checked: true } });
    panel = render();
    checkboxes(panel)[1].props.onChange({ target: { checked: true } });
    panel = render();
    findElement(panel, (node) => node.type === "button").props.onClick();
    for (let tick = 0; tick < 6; tick += 1) await new Promise((done) => setImmediate(done));
    assert.equal(calls.length, 2, "fresh consent permits one recovery read");
    const html = renderToStaticMarkup(render());
    assert.match(html, /Redacted read receipt/);
    assert.match(html, /TEMP-BHG2026SYNTH00001/);
    assert.doesNotMatch(html, /<button[^>]*>(?:Create|Replace|Delete|Send|Record payment)|api-m\.sandbox/i);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
