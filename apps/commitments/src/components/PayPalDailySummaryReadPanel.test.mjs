import assert from "node:assert/strict";
import { createHash } from "node:crypto";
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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalDailySummaryReadPanel.tsx");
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
  return () => {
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
        if (!slots[index]) slots[index] = { current: initial };
        return slots[index];
      },
    };
    let element;
    try { element = panelModule.default(); }
    finally { internals.H = prior; }
    return { element, html: renderToStaticMarkup(element) };
  };
}

function find(node, match) {
  if (Array.isArray(node)) return node.map((child) => find(child, match)).find(Boolean);
  if (!React.isValidElement(node)) return undefined;
  if (match(node)) return node;
  return find(node.props.children, match);
}

async function settle() {
  for (let tick = 0; tick < 20; tick += 1) await new Promise((done) => setTimeout(done, 2));
}

function dailySummary() {
  const hash = (value) => createHash("sha256").update(value).digest("hex");
  const currencies = [{
    currency_code: "USD",
    activities: ["PAYMENT", "REFUND"],
    rows: [["2026-11-03", "PAYMENT", "2", "125.00"], ["2026-11-04", "REFUND", "1", "15.00"]],
  }];
  const querySHA256 = hash("bhg/paypal-daily-summary-query/v1\n2026-11-01\n2026-11-04\nen-US");
  const resultSHA256 = hash(JSON.stringify(currencies));
  const createdAt = "2026-11-04T12:00:00Z";
  const receiptSHA256 = hash([
    "bhg/paypal-daily-summary-receipt/v1", "paypal.daily-summary.read",
    "https://uri.paypal.com/services/reporting/dataapiserv/daily/read", querySHA256, resultSHA256,
    "1", "2", "1", createdAt,
  ].join("\n"));
  return {
    synthetic_only: true,
    from_date: "2026-11-01",
    to_date: "2026-11-04",
    locale: "en-US",
    permission: {
      operation: "paypal.daily-summary.read",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/dataapiserv/daily/read",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    currencies,
    receipt: {
      receipt_id: `pdsr_${receiptSHA256.slice(0, 24)}`,
      receipt_sha256: receiptSHA256,
      created_at: createdAt,
      operation: "paypal.daily-summary.read",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/dataapiserv/daily/read",
      query_sha256: querySHA256,
      result_sha256: resultSHA256,
      currency_count: 1,
      result_rows: 2,
      maximum_currencies: 8,
      maximum_rows_per_currency: 31,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel discloses synthetic-only scope, field-mapping limit, row bounds, and consent", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic demo only/);
  assert.match(html, /deterministic local fake/);
  assert.match(html, /does not read credentials or contact PayPal/);
  assert.match(html, /paypal\.daily-summary\.read/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/reporting\/dataapiserv\/daily\/read/);
  assert.match(html, /Maximum 31 days/);
  assert.match(html, /I confirm this synthetic-only read-only daily summary/);
  assert.match(html, /disabled/);
  assert.match(html, /This read does not record payments, issue refunds, capture orders, or change account state/);
});

test("summary shows only the fixed fixture projection and a redacted receipt", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalDailySummaryReadSummary, { result: dailySummary() }));
  assert.match(html, /Deterministic synthetic daily summary/);
  assert.match(html, /USD/);
  assert.match(html, /PAYMENT, REFUND/);
  assert.match(html, /125\.00/);
  assert.match(html, /Illustrative fixture columns/);
  assert.match(html, /not a verified live PayPal field mapping/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not qualified/);
  assert.match(html, /Response-only; not durably stored/);
  assert.doesNotMatch(html, /SYNTHETIC-PRIVATE-ACCOUNT|account_id|access_token|debug_id/);
});

test("read request sends the bounded query and explicit consent with same-origin credentials", async () => {
  const calls = [];
  const result = dailySummary();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(result);
  };
  const response = await panelModule.requestSyntheticPayPalDailySummaryRead({
    fromDate: "2026-11-01", toDate: "2026-11-04", locale: "EN-us", confirmReadOnlyRead: true,
  }, { fetcher });
  assert.deepEqual(response, result);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/reporting/daily-summary/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    from_date: "2026-11-01", to_date: "2026-11-04", locale: "en-US", confirm_read_only_read: true,
  });
});

test("missing consent, invalid dates, oversized ranges, and invalid locale stop before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(dailySummary()); };
  const request = { fromDate: "2026-11-01", toDate: "2026-11-04", locale: "en-US", confirmReadOnlyRead: true };
  await assert.rejects(panelModule.requestSyntheticPayPalDailySummaryRead({ ...request, confirmReadOnlyRead: false }, { fetcher }), /Confirm the synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalDailySummaryRead({ ...request, fromDate: "2026-02-30" }, { fetcher }), /valid start and end dates/);
  await assert.rejects(panelModule.requestSyntheticPayPalDailySummaryRead({ ...request, fromDate: "2026-10-01" }, { fetcher }), /31 days or less/);
  await assert.rejects(panelModule.requestSyntheticPayPalDailySummaryRead({ ...request, locale: "English" }, { fetcher }), /locale such as en-US/);
  assert.equal(calls, 0);
});

test("protected API errors stay redacted UNKNOWN without synthetic results", async () => {
  const fetcher = async () => jsonResponse({ error: "private owner authorization detail" }, 409);
  await assert.rejects(panelModule.requestSyntheticPayPalDailySummaryRead({
    fromDate: "2026-11-01", toDate: "2026-11-04", locale: "en-US", confirmReadOnlyRead: true,
  }, { fetcher }), (cause) => cause instanceof Error && /UNKNOWN/.test(cause.message) &&
    !/private owner authorization detail/.test(cause.message));
});

test("malformed successful summaries stay UNKNOWN and never expose private cells", async () => {
  const input = { fromDate: "2026-11-01", toDate: "2026-11-04", locale: "en-US", confirmReadOnlyRead: true };
  const variants = [
    (result) => { result.currencies[0].rows[0][3] = "PRIVATE PAYER NOTE"; },
    (result) => { result.currencies[0].rows[0][3] = "126.00"; },
    (result) => { result.currencies[0].unreviewed_provider_field = "PRIVATE PAYER NOTE"; },
    (result) => { result.from_date = "2026-11-02"; },
    (result) => { result.receipt.result_rows = 1; },
    (result) => { result.receipt.receipt_sha256 = "f".repeat(64); },
  ];
  for (const mutate of variants) {
    const result = dailySummary();
    mutate(result);
    await assert.rejects(
      panelModule.requestSyntheticPayPalDailySummaryRead(input, { fetcher: async () => jsonResponse(result) }),
      (cause) => cause instanceof Error && /UNKNOWN/.test(cause.message) && !/PRIVATE PAYER NOTE/.test(cause.message),
    );
  }
});

test("mounted daily summary is one-in-flight and requires fresh consent after redacted UNKNOWN or query change", async () => {
  const render = mountedPanel();
  const calls = [];
  const priorFetch = globalThis.fetch;
  let resolveFirst;
  globalThis.fetch = (path, init) => {
    calls.push({ path: String(path), method: init.method, body: JSON.parse(init.body) });
    if (calls.length === 1) return new Promise((resolve) => { resolveFirst = resolve; });
    return Promise.resolve(jsonResponse(dailySummary()));
  };
  const consentIn = (tree) => find(tree, (node) => node.type === "input" && node.props.type === "checkbox");
  const actionIn = (tree) => find(tree, (node) => node.type === "button" && node.props.children === "Read synthetic daily summary");
  try {
    let shown = render();
    consentIn(shown.element).props.onChange({ target: { checked: true } });
    shown = render();
    const oldAction = actionIn(shown.element);
    oldAction.props.onClick();
    oldAction.props.onClick();
    assert.equal(calls.length, 1, "double click before rerender cannot duplicate a local read");
    resolveFirst(jsonResponse({ error: "private payer message" }, 503));
    await settle();
    shown = render();
    assert.match(shown.html, /UNKNOWN/);
    assert.doesNotMatch(shown.html, /private payer message|Redacted read receipt/);
    assert.equal(consentIn(shown.element).props.checked, false);
    oldAction.props.onClick();
    assert.equal(calls.length, 1, "uncertain result cannot reuse the old read consent");

    consentIn(shown.element).props.onChange({ target: { checked: true } });
    shown = render();
    const recoveryAction = actionIn(shown.element);
    recoveryAction.props.onClick();
    await settle();
    shown = render();
    assert.match(shown.html, /Redacted read receipt/);
    assert.equal(calls.length, 2);
    recoveryAction.props.onClick();
    assert.equal(calls.length, 2, "successful read also consumes consent");

    find(shown.element, (node) => node.type === "input" && node.props.type === "date" &&
      node.props.value === "2026-11-04").props.onChange({ target: { value: "2026-11-03" } });
    shown = render();
    assert.doesNotMatch(shown.html, /Redacted read receipt/);
    assert.equal(consentIn(shown.element).props.checked, false);
    recoveryAction.props.onClick();
    assert.equal(calls.length, 2, "changed date cannot use a stale response or handler");
    assert.deepEqual(calls.map(({ body }) => body), [1, 2].map(() => ({
      from_date: "2026-11-01", to_date: "2026-11-04", locale: "en-US", confirm_read_only_read: true,
    })));
    assert.ok(calls.every(({ path, method }) => path === "/api/v1/execution/paypal/reporting/daily-summary/read" && method === "POST"));
    assert.doesNotMatch(shown.html, /<button[^>]*>(?:Create|Dispatch|Send|Record payment|Capture)/i);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
