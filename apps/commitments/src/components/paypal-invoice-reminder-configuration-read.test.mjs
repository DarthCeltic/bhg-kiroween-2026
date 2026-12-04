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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalInvoiceReminderConfigurationReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function reminderList(filterType = "") {
  const configurations = filterType === "BEFORE_DUE"
    ? [{ label: "Before due", reference: "prc_0123456789abcdef", type: "BEFORE_DUE", status: "ACTIVE", interval_unit: "DAY", interval_value: 2, repetition: 1, send_to_invoicer: false }]
    : filterType === "AFTER_DUE"
      ? [{ label: "After due", reference: "prc_fedcba9876543210", type: "AFTER_DUE", status: "INACTIVE", interval_unit: "DAY", interval_value: 3, repetition: 2, send_to_invoicer: true }]
      : [
        { label: "Before due", reference: "prc_0123456789abcdef", type: "BEFORE_DUE", status: "ACTIVE", interval_unit: "DAY", interval_value: 2, repetition: 1, send_to_invoicer: false },
        { label: "After due", reference: "prc_fedcba9876543210", type: "AFTER_DUE", status: "INACTIVE", interval_unit: "DAY", interval_value: 3, repetition: 2, send_to_invoicer: true },
      ];
  const scopes = [...panelModule.PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_SCOPES];
  const operation = panelModule.PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_OPERATION;
  const providerOperation = panelModule.PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_PROVIDER_OPERATION;
  return {
    state: "known",
    synthetic_only: true,
    filter_type: filterType,
    permission: {
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    configurations,
    receipt: {
      receipt_id: `prcr_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-05T20:00:00Z",
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      filter_type: filterType,
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      result_count: configurations.length,
      maximum_results: 2,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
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

test("panel discloses exact endpoint, documented scopes, synthetic boundary, and no-write controls", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic local rehearsal only/);
  assert.match(html, /does not read credentials, contact PayPal, or alter reminders/);
  assert.match(html, /paypal\.invoice\.reminder\.configuration\.list\.read/);
  assert.match(html, /GET \/v2\/invoicing\/reminders/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/readwrite/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/internal/);
  assert.match(html, /write-capable outside this list/);
  assert.match(html, /Configuration type/);
  assert.match(html, /I confirm this synthetic local read/);
  assert.match(html, /disabled/);
  assert.match(html, /No reminder setup, update, suspend, resume/);
});

test("summary renders only generic configuration labels and redacted receipt fields", () => {
  const list = reminderList();
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalInvoiceReminderConfigurationSummary, { list }));
  assert.match(html, /Before due/);
  assert.match(html, /After due/);
  assert.match(html, /prc_0123456789abcdef/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not qualified/);
  assert.match(html, /Response-only/);
  assert.doesNotMatch(html, /SYNTHETIC-REMINDER|merchant@example\.test|https:\/\/api-m|invoice id/i);
});

test("request binds selected filter, exact documented scope acknowledgement, and local route", async () => {
  const calls = [];
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(reminderList("BEFORE_DUE"));
  };
  const result = await panelModule.requestSyntheticPayPalInvoiceReminderConfigurationRead("BEFORE_DUE", true, { fetcher });
  assert.deepEqual(result, reminderList("BEFORE_DUE"));
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/invoice-reminder-configurations/list");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    filter_type: "BEFORE_DUE",
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: [
      "https://uri.paypal.com/services/invoicing/invoices/readwrite",
      "https://uri.paypal.com/services/invoicing/internal",
    ],
  });
});

test("missing confirmation or invalid filter fails before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(reminderList()); };
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceReminderConfigurationRead("", false, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceReminderConfigurationRead("ANY", true, { fetcher }), /Choose all/);
  assert.equal(calls, 0);
});

test("malformed, mismatched, overbroad, or permission-positive responses fail as UNKNOWN", async () => {
  const cases = [
    ["wrong filter", (value) => { value.filter_type = "AFTER_DUE"; }],
    ["wrong exact OAuth scope", (value) => { value.permission.documented_oauth_scopes = value.permission.documented_oauth_scopes.slice(0, 1); }],
    ["provider scope mismatch in receipt", (value) => { value.receipt.documented_oauth_scopes[1] = "https://uri.paypal.com/services/payouts"; }],
    ["provider writes claimed", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["unexpected raw account identifier", (value) => { value.configurations[0].provider_id = "PRIVATE-ACCOUNT"; }],
    ["too many rows", (value) => { value.configurations.push({ ...value.configurations[0], type: "AFTER_DUE", label: "After due", reference: "prc_aaaaaaaaaaaaaaaa" }); value.receipt.result_count = 3; }],
    ["interval exceeds endpoint bound", (value) => { value.configurations[0].interval_value = 8; }],
    ["repetition exceeds endpoint bound", (value) => { value.configurations[1].repetition = 8; }],
    ["before-due repetition is not one", (value) => { value.configurations[0].repetition = 2; }],
  ];
  for (const [name, mutate] of cases) {
    const value = reminderList();
    mutate(value);
    await assert.rejects(
      panelModule.requestSyntheticPayPalInvoiceReminderConfigurationRead("", true, { fetcher: async () => jsonResponse(value) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalInvoiceReminderConfigurationRead("", true, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "secret raw provider detail" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/secret raw provider detail/.test(error.message),
  );
});

test("overlapping refresh ignores late success and late failure", async () => {
  const sequence = panelModule.createPayPalInvoiceReminderReadSequence();
  const first = deferred();
  const second = deferred();
  const oldSuccess = panelModule.loadLatestPayPalInvoiceReminderConfigurationRead(sequence, "", true, { fetcher: () => first.promise });
  const currentSuccess = panelModule.loadLatestPayPalInvoiceReminderConfigurationRead(sequence, "BEFORE_DUE", true, { fetcher: () => second.promise });
  first.resolve(jsonResponse(reminderList("")));
  assert.equal(await oldSuccess, null, "late success should be discarded after the newer query starts");
  second.resolve(jsonResponse(reminderList("BEFORE_DUE")));
  assert.deepEqual(await currentSuccess, { kind: "ready", value: reminderList("BEFORE_DUE") });

  const third = deferred();
  const fourth = deferred();
  const oldFailure = panelModule.loadLatestPayPalInvoiceReminderConfigurationRead(sequence, "", true, { fetcher: () => third.promise });
  const currentFailure = panelModule.loadLatestPayPalInvoiceReminderConfigurationRead(sequence, "AFTER_DUE", true, { fetcher: () => fourth.promise });
  third.reject(new Error("late sensitive failure"));
  assert.equal(await oldFailure, null, "late failure should be discarded after the newer query starts");
  fourth.resolve(jsonResponse({ state: "UNKNOWN", error: "safe unavailable" }, 503));
  const unknown = await currentFailure;
  assert.equal(unknown?.kind, "unknown");
  assert.match(unknown?.message ?? "", /UNKNOWN/);
  assert.doesNotMatch(unknown?.message ?? "", /late sensitive failure/);
});

test("unmount invalidates pending read completion", async () => {
  const sequence = panelModule.createPayPalInvoiceReminderReadSequence();
  const pending = deferred();
  const request = panelModule.loadLatestPayPalInvoiceReminderConfigurationRead(sequence, "", true, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(reminderList()));
  assert.equal(await request, null);
});

test("mounted filtered reminder read refuses rapid replay and requires fresh consent after UNKNOWN", async () => {
  const render = interactiveRender(panelModule.default);
  const pending = deferred();
  const calls = [];
  const priorFetch = globalThis.fetch;
  globalThis.fetch = async (path, init) => {
    calls.push({ path, init });
    return calls.length === 1 ? pending.promise : jsonResponse(reminderList("BEFORE_DUE"));
  };
  try {
    let panel = render();
    findElement(panel, (node) => node.type === "select").props.onChange({ target: { value: "BEFORE_DUE" } });
    panel = render();
    findElement(panel, (node) => node.type === "input" && node.props.type === "checkbox").props.onChange({ target: { checked: true } });
    panel = render();
    const button = findElement(panel, (node) => node.type === "button");
    button.props.onClick();
    button.props.onClick();
    assert.equal(calls.length, 1, "second click before rerender must not duplicate this local read");
    assert.equal(calls[0].path, panelModule.PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_ROUTE);
    assert.equal(calls[0].init.method, "POST");
    assert.deepEqual(JSON.parse(calls[0].init.body), {
      filter_type: "BEFORE_DUE", confirm_synthetic_read: true,
      acknowledge_documented_scopes: [...panelModule.PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_SCOPES],
    });

    pending.resolve(new Response("not-json"));
    for (let tick = 0; tick < 6; tick += 1) await new Promise((done) => setImmediate(done));
    panel = render();
    assert.match(renderToStaticMarkup(panel), /Current state: UNKNOWN/);
    assert.equal(findElement(panel, (node) => node.type === "input" && node.props.type === "checkbox").props.checked, false);
    assert.equal(findElement(panel, (node) => node.type === "button").props.disabled, true);
    findElement(panel, (node) => node.type === "button").props.onClick();
    assert.equal(calls.length, 1, "UNKNOWN cannot reuse the prior filter consent");

    findElement(panel, (node) => node.type === "input" && node.props.type === "checkbox").props.onChange({ target: { checked: true } });
    panel = render();
    findElement(panel, (node) => node.type === "button").props.onClick();
    for (let tick = 0; tick < 6; tick += 1) await new Promise((done) => setImmediate(done));
    assert.equal(calls.length, 2, "fresh consent permits one recovery read");
    const html = renderToStaticMarkup(render());
    assert.match(html, /Before due/);
    assert.match(html, /Redacted read receipt/);
    assert.doesNotMatch(html, /After due<\/strong>|<button[^>]*>(?:Setup|Update|Suspend|Resume|Send|Record payment)|api-m\.sandbox/i);

    panel = render();
    findElement(panel, (node) => node.type === "select").props.onChange({ target: { value: "AFTER_DUE" } });
    panel = render();
    assert.equal(findElement(panel, (node) => node.type === "button").props.disabled, true);
    assert.doesNotMatch(renderToStaticMarkup(panel), /Redacted read receipt/);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
