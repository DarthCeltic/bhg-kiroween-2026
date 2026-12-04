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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalBalanceNetSummaryReadPanel.tsx");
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
      useEffect() {},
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

function balanceNetSummary(reconciliationPassed = true) {
  const hash = (value) => createHash("sha256").update(value).digest("hex");
  const balanceColumns = ["CURRENCY", "BALANCE"];
  const balanceRows = [["USD", "110.00"], ["EUR", "80.00"]];
  const netActivity = [
    { currency_code: "USD", net_activity_sum: "125.00", fee_sum: "3.75", activity_detail_rows: 2 },
    { currency_code: "EUR", net_activity_sum: "80.00", fee_sum: "2.10", activity_detail_rows: 1 },
  ];
  const querySHA256 = hash("bhg/paypal-balance-net-summary-query/v1\n2026-11-01\n2026-11-04\nen-US");
  const resultSHA256 = hash(JSON.stringify({
    LastRefreshDate: "2026-11-04", ReconciliationPassed: reconciliationPassed,
    BalanceColumns: balanceColumns, BalanceRows: balanceRows, NetActivity: netActivity,
  }));
  const createdAt = "2026-11-04T12:00:00Z";
  const receiptSHA256 = hash([
    "bhg/paypal-balance-net-summary-receipt/v1", "paypal.balance-net-summary.read",
    "https://uri.paypal.com/services/reporting/dataapiserv/balance-net-activity/read",
    querySHA256, resultSHA256, "2", "2", "3", "1", createdAt,
  ].join("\n"));
  return {
    synthetic_only: true,
    from_date: "2026-11-01",
    to_date: "2026-11-04",
    locale: "en-US",
    last_refresh_date: "2026-11-04",
    reconciliation_passed: reconciliationPassed,
    balance_summary_columns: balanceColumns,
    balance_summary_rows: balanceRows,
    net_activity: netActivity,
    permission: {
      operation: "paypal.balance-net-summary.read",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/dataapiserv/balance-net-activity/read",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    receipt: {
      receipt_id: `pbnr_${receiptSHA256.slice(0, 24)}`,
      receipt_sha256: receiptSHA256,
      created_at: createdAt,
      operation: "paypal.balance-net-summary.read",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/dataapiserv/balance-net-activity/read",
      query_sha256: querySHA256,
      result_sha256: resultSHA256,
      currency_count: 2,
      balance_rows: 2,
      activity_detail_rows: 3,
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

test("panel discloses exact synthetic operation, scope, bounds, advisory flag, and consent", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic demo only/);
  assert.match(html, /deterministic local fake/);
  assert.match(html, /does not read credentials or contact PayPal/);
  assert.match(html, /paypal\.balance-net-summary\.read/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/reporting\/dataapiserv\/balance-net-activity\/read/);
  assert.match(html, /Maximum 31 days/);
  assert.match(html, /I confirm the synthetic read-only report for 2026-11-01 through 2026-11-04 in en-US, under the exact scope shown above/);
  assert.match(html, /disabled/);
  assert.match(html, /The reconciliation flag is advisory and never updates BHG records/);
  assert.match(html, /This read does not record payments, issue refunds, capture orders, or change account state/);
});

test("changing the report range or locale clears the exact read confirmation", () => {
  const confirmed = {
    fromDate: "2026-11-01",
    toDate: "2026-11-04",
    locale: "en-US",
    confirmReadOnlyRead: true,
  };
  const changedRange = panelModule.updatePayPalBalanceNetSummarySelection(confirmed, "toDate", "2026-11-05");
  assert.equal(changedRange.toDate, "2026-11-05");
  assert.equal(changedRange.confirmReadOnlyRead, false);
  const changedLocale = panelModule.updatePayPalBalanceNetSummarySelection(confirmed, "locale", "fr-FR");
  assert.equal(changedLocale.locale, "fr-FR");
  assert.equal(changedLocale.confirmReadOnlyRead, false);
  assert.equal(panelModule.updatePayPalBalanceNetSummarySelection(confirmed, "locale", "en-US"), confirmed);
});

test("a late read response is stale after the selected query changes", () => {
  assert.equal(panelModule.isCurrentPayPalBalanceNetSummaryRead(4, 4), true);
  assert.equal(panelModule.isCurrentPayPalBalanceNetSummaryRead(4, 5), false);
});

test("summary shows balances, fees, and a redacted receipt without detail cells", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalBalanceNetSummaryResult, { result: balanceNetSummary() }));
  assert.match(html, /Deterministic synthetic accounting summary/);
  assert.match(html, /Synthetic provider reconciliation signal: passed/);
  assert.match(html, /Illustrative synthetic columns/);
  assert.match(html, /live column mapping is unqualified/);
  assert.match(html, /USD/);
  assert.match(html, /125\.00/);
  assert.match(html, /3\.75/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not qualified/);
  assert.match(html, /Response-only; not durably stored/);
  assert.doesNotMatch(html, /activity_details|account_id|email_address|access_token|debug_id/);
});

test("negative reconciliation flag is shown as an owner-review signal", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalBalanceNetSummaryResult, { result: balanceNetSummary(false) }));
  assert.match(html, /Synthetic provider reconciliation signal: not passed/);
  assert.match(html, /Advisory only; no BHG records are changed/);
});

test("read request sends only the bounded query and explicit consent", async () => {
  const calls = [];
  const result = balanceNetSummary();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(result);
  };
  const response = await panelModule.requestSyntheticPayPalBalanceNetSummaryRead({
    fromDate: "2026-11-01", toDate: "2026-11-04", locale: "EN-us", confirmReadOnlyRead: true,
  }, { fetcher });
  assert.deepEqual(response, result);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/reporting/balance-net-summary/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    from_date: "2026-11-01", to_date: "2026-11-04", locale: "en-US", confirm_read_only_read: true,
  });
});

test("invalid input stops before fetch and protected API errors stay redacted", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(balanceNetSummary()); };
  const input = { fromDate: "2026-11-01", toDate: "2026-11-04", locale: "en-US", confirmReadOnlyRead: true };
  await assert.rejects(panelModule.requestSyntheticPayPalBalanceNetSummaryRead({ ...input, confirmReadOnlyRead: false }, { fetcher }), /Confirm the synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalBalanceNetSummaryRead({ ...input, fromDate: "2026-02-30" }, { fetcher }), /valid start and end dates/);
  await assert.rejects(panelModule.requestSyntheticPayPalBalanceNetSummaryRead({ ...input, fromDate: "2026-10-01" }, { fetcher }), /31 days or less/);
  await assert.rejects(panelModule.requestSyntheticPayPalBalanceNetSummaryRead({ ...input, locale: "English" }, { fetcher }), /locale such as en-US/);
  assert.equal(calls, 0);

  const errorFetcher = async () => jsonResponse({ error: "private owner authorization detail" }, 409);
  await assert.rejects(panelModule.requestSyntheticPayPalBalanceNetSummaryRead(input, { fetcher: errorFetcher }),
    (error) => /UNKNOWN/.test(error.message) && !/private owner authorization detail/.test(error.message));

  const unavailableFetcher = async () => jsonResponse({ error: "private provider/account detail" }, 503);
  await assert.rejects(
    panelModule.requestSyntheticPayPalBalanceNetSummaryRead(input, { fetcher: unavailableFetcher }),
    (error) => error.message.includes("UNKNOWN") && !error.message.includes("private provider/account detail"),
  );
});

test("malformed successful balance report stays UNKNOWN with no private cell or receipt reveal", async () => {
  const input = { fromDate: "2026-11-01", toDate: "2026-11-04", locale: "en-US", confirmReadOnlyRead: true };
  const variants = [
    (result) => { result.balance_summary_rows[0][1] = "PRIVATE PAYER NOTE"; },
    (result) => { result.balance_summary_rows[0][1] = "111.00"; },
    (result) => { result.net_activity[0].unreviewed_provider_field = "PRIVATE PAYER NOTE"; },
    (result) => { result.receipt.activity_detail_rows = 2; },
    (result) => { result.receipt.receipt_sha256 = "f".repeat(64); },
  ];
  for (const mutate of variants) {
    const result = balanceNetSummary();
    mutate(result);
    await assert.rejects(panelModule.requestSyntheticPayPalBalanceNetSummaryRead(input, {
      fetcher: async () => jsonResponse(result),
    }), (cause) => cause instanceof Error && /UNKNOWN/.test(cause.message) && !/PRIVATE PAYER NOTE/.test(cause.message));
  }
});

test("mounted report blocks double-submit and requires fresh consent after UNKNOWN or query change", async () => {
  const render = mountedPanel();
  const calls = [];
  const priorFetch = globalThis.fetch;
  let resolveFirst;
  globalThis.fetch = (path, init) => {
    calls.push({ path: String(path), method: init.method, body: JSON.parse(init.body) });
    if (calls.length === 1) return new Promise((resolve) => { resolveFirst = resolve; });
    return Promise.resolve(jsonResponse(balanceNetSummary()));
  };
  const consentIn = (tree) => find(tree, (node) => node.type === "input" && node.props.type === "checkbox");
  const actionIn = (tree) => find(tree, (node) => node.type === "button" && node.props.children === "Read synthetic report");
  try {
    let shown = render();
    consentIn(shown.element).props.onChange({ target: { checked: true } });
    shown = render();
    const oldAction = actionIn(shown.element);
    oldAction.props.onClick();
    oldAction.props.onClick();
    assert.equal(calls.length, 1, "second click before rerender cannot duplicate a local read");
    resolveFirst(jsonResponse({ error: "PRIVATE PAYER NOTE" }, 503));
    await settle();
    shown = render();
    assert.match(shown.html, /UNKNOWN/);
    assert.doesNotMatch(shown.html, /PRIVATE PAYER NOTE|Redacted read receipt/);
    assert.equal(consentIn(shown.element).props.checked, false);
    oldAction.props.onClick();
    assert.equal(calls.length, 1, "uncertain result cannot reuse old consent");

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

    find(shown.element, (node) => node.type === "input" && node.props.value === "en-US").props.onChange({ target: { value: "fr-FR" } });
    shown = render();
    assert.doesNotMatch(shown.html, /Redacted read receipt/);
    assert.equal(consentIn(shown.element).props.checked, false);
    recoveryAction.props.onClick();
    assert.equal(calls.length, 2, "changed locale cannot replay old action");
    assert.ok(calls.every(({ path, method }) => path === "/api/v1/execution/paypal/reporting/balance-net-summary/read" && method === "POST"));
    assert.doesNotMatch(shown.html, /<button[^>]*>(?:Create|Dispatch|Send|Record payment|Capture)/i);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
