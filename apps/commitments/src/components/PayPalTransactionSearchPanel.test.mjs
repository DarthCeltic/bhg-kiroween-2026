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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalTransactionSearchPanel.tsx");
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
  return {
    render() {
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
          if (!slots[index]) slots[index] = { value: { current: initial } };
          return slots[index].value;
        },
      };
      let element;
      try { element = panelModule.default(); }
      finally { internals.H = prior; }
      return { element, html: renderToStaticMarkup(element) };
    },
  };
}

function findElements(node, predicate, found = []) {
  if (Array.isArray(node)) node.forEach((child) => findElements(child, predicate, found));
  else if (React.isValidElement(node)) {
    if (predicate(node)) found.push(node);
    findElements(node.props.children, predicate, found);
  }
  return found;
}

async function settleSearch(panel) {
  for (let tick = 0; tick < 100; tick += 1) {
    const shown = panel.render();
    if (!shown.html.includes("Searching synthetic fixture...")) return shown;
    await new Promise((done) => setTimeout(done, 10));
  }
  throw new Error("synthetic search did not settle");
}

function querySHA256({ startDate = "2026-11-01", endDate = "2026-11-02", transactionStatus = "S", currencyCode = "USD" } = {}) {
  const identifierSHA256 = createHash("sha256").update("bhg/paypal-transaction-search-id/v1\n").digest("hex");
  const canonical = ["bhg/paypal-transaction-search-query/v2", `${startDate}T00:00:00Z`, `${endDate}T23:59:59Z`,
    transactionStatus, currencyCode, identifierSHA256, "25"].join("\n");
  return createHash("sha256").update(canonical).digest("hex");
}

function searchResult(query = {}) {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.transaction.search.read",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/search/read",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    transactions: [{ occurred_at: "2026-11-01T12:00:00Z", status: "S", gross_amount: "24.50", currency_code: "USD" }],
    receipt: {
      receipt_id: `tss_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T12:00:00Z",
      operation: "paypal.transaction.search.read",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/search/read",
      query_sha256: querySHA256(query),
      result_sha256: "c".repeat(64),
      result_count: 1,
      maximum_results: 25,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
      has_more: false,
    },
  };
}

test("panel discloses fake-only read scope and keeps the search disabled before consent", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic demo only/);
  assert.match(html, /separate F21 read-only preview/);
  assert.match(html, /deterministic local fake/);
  assert.match(html, /does not expand the P0 invoice adapter, read PayPal credentials, or contact PayPal/);
  assert.match(html, /paypal\.transaction\.search\.read/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/reporting\/search\/read/);
  assert.match(html, /at most 31 days/);
  assert.match(html, /at most 25/);
  assert.match(html, /F21 PAYPAL PORTFOLIO \u00b7 TRANSACTION SEARCH/);
  assert.match(html, /Date range: at most 31 days \u00b7 Results: at most 25 \u00b7 Search only reads transaction summary fields/);
  assert.match(html, /I confirm I want this synthetic-only read-only search preview/);
  assert.match(html, /disabled/);
  assert.match(html, /Invoice sending, payment recording, refunds, and order capture are not available/);
  assert.doesNotMatch(html, /refund now|capture order|record payment|send invoice/i);
});

test("busy search label uses readable punctuation", () => {
  assert.equal(panelModule.transactionSearchButtonLabel(true), "Searching synthetic fixture...");
  assert.equal(panelModule.transactionSearchButtonLabel(false), "Search synthetic activity");
});

test("summary renders only safe transaction fields and redacted response receipt", () => {
  const result = searchResult();
  result.transactions[0] = { ...result.transactions[0], transaction_id: "SYNTHETIC-PRIVATE-ID-001",
    payer_email: "private-payer@example.test", subject: "private subject must not render" };
  result.receipt.has_more = true;
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalTransactionSearchSummary, { result }));
  assert.match(html, /Deterministic synthetic results/);
  assert.match(html, /1 rows \u00b7 more available/);
  assert.match(html, /24\.50 USD/);
  assert.match(html, /Redacted search receipt/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/reporting\/search\/read/);
  assert.match(html, /External provider contacted/);
  assert.match(html, /No/);
  assert.match(html, /response-only and not durably stored/);
  assert.doesNotMatch(html, /SYNTHETIC-PRIVATE-ID-001|private-payer@example\.test|private subject must not render/);
});

test("search sends only bounded, owner-confirmed date filters to the same-origin sub-handler", async () => {
  const calls = [];
  const result = searchResult();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(result);
  };
  const response = await panelModule.requestSyntheticPayPalTransactionSearch({
    startDate: "2026-11-01",
    endDate: "2026-11-02",
    transactionStatus: "S",
    currencyCode: "usd",
    confirmReadOnlySearch: true,
  }, { fetcher });
  assert.deepEqual(response, result);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/transactions/search");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    start_date: "2026-11-01T00:00:00Z",
    end_date: "2026-11-02T23:59:59Z",
    transaction_status: "S",
    currency_code: "USD",
    limit: 25,
    confirm_read_only_search: true,
  });
});

test("invalid date windows and absent consent stop before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(searchResult()); };
  await assert.rejects(panelModule.requestSyntheticPayPalTransactionSearch({
    startDate: "2026-11-01", endDate: "2026-11-02", confirmReadOnlySearch: false,
  }, { fetcher }), /Confirm the synthetic-only read-only search/);
  await assert.rejects(panelModule.requestSyntheticPayPalTransactionSearch({
    startDate: "2026-10-01", endDate: "2026-11-02", confirmReadOnlySearch: true,
  }, { fetcher }), /no longer than 31 days/);
  await assert.rejects(panelModule.requestSyntheticPayPalTransactionSearch({
    startDate: "2026-02-31", endDate: "2026-03-02", confirmReadOnlySearch: true,
  }, { fetcher }), /valid start and end dates/);
  assert.equal(calls, 0);
});

test("denied and expanded search responses stay redacted UNKNOWN with exact scope and row bounds", async () => {
  const input = { startDate: "2026-11-01", endDate: "2026-11-02", transactionStatus: "S",
    currencyCode: "USD", confirmReadOnlySearch: true };
  const privateText = "SYNTHETIC PRIVATE PAYER MESSAGE";
  const failures = [
    { ...searchResult(), transactions: [{ ...searchResult().transactions[0], payer_email: privateText }] },
    { ...searchResult(), transactions: [{ ...searchResult().transactions[0], status: privateText }] },
    { ...searchResult(), transactions: [{ ...searchResult().transactions[0], status: "P" }] },
    { ...searchResult(), transactions: [{ ...searchResult().transactions[0], currency_code: "EUR" }] },
    { ...searchResult(), transactions: [{ ...searchResult().transactions[0], occurred_at: "2026-11-05T12:00:00Z" }] },
    { ...searchResult(), transactions: Array.from({ length: 26 }, () => searchResult().transactions[0]) },
    { ...searchResult(), permission: { ...searchResult().permission, exact_oauth_scope: "other-scope" } },
    { ...searchResult(), receipt: { ...searchResult().receipt, result_count: 2 } },
    { ...searchResult(), receipt: { ...searchResult().receipt, provider_writes_attempted: true } },
    { ...searchResult(), receipt: { ...searchResult().receipt, provider_link: privateText } },
  ];
  for (const candidate of failures) {
    await assert.rejects(panelModule.requestSyntheticPayPalTransactionSearch(input, {
      fetcher: async () => jsonResponse(candidate),
    }), /UNKNOWN/);
  }
  for (const fetcher of [
    async () => jsonResponse({ error: privateText }, 409),
    async () => { throw new Error(privateText); },
    async () => new Response("not-json"),
  ]) {
    let failure;
    try { await panelModule.requestSyntheticPayPalTransactionSearch(input, { fetcher }); }
    catch (cause) { failure = cause; }
    assert.ok(failure instanceof Error);
    assert.match(failure.message, /UNKNOWN/);
    assert.doesNotMatch(failure.message, /SYNTHETIC PRIVATE PAYER MESSAGE/);
  }
});

test("mounted transaction search recovers UNKNOWN only after fresh exact consent and one local read", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  let rejectLostRead;
  globalThis.fetch = (path, init) => {
    calls.push({ path: String(path), method: init.method, credentials: init.credentials,
      cache: init.cache, body: JSON.parse(init.body) });
    if (calls.length === 1) return new Promise((_, reject) => { rejectLostRead = reject; });
    return Promise.resolve(jsonResponse(searchResult({ transactionStatus: "", currencyCode: "" })));
  };
  try {
    const panel = mountedPanel();
    let shown = panel.render();
    let dates = findElements(shown.element, (node) => node.type === "input" && node.props.type === "date");
    assert.equal(dates.length, 2);
    dates[0].props.onChange({ target: { value: "2026-11-01" } });
    dates[1].props.onChange({ target: { value: "2026-11-02" } });
    shown = panel.render();
    let consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    consent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    const oldQueryAction = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Search synthetic activity")[0];
    dates = findElements(shown.element, (node) => node.type === "input" && node.props.type === "date");
    dates[1].props.onChange({ target: { value: "2026-11-03" } });
    oldQueryAction.props.onClick();
    assert.equal(calls.length, 0, "a date edit invalidates the earlier consented request before rerender");
    shown = panel.render();
    consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    assert.equal(consent.props.checked, false, "editing the exact query consumes prior consent");
    dates = findElements(shown.element, (node) => node.type === "input" && node.props.type === "date");
    dates[1].props.onChange({ target: { value: "2026-11-02" } });
    shown = panel.render();
    consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    consent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    const action = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Search synthetic activity")[0];
    assert.equal(action.props.disabled, false);
    action.props.onClick();
    action.props.onClick();
    assert.equal(calls.length, 1, "double click before rerender sends one local read");
    rejectLostRead(new Error("SYNTHETIC PRIVATE PAYER MESSAGE"));
    await settleSearch(panel);
    shown = panel.render();
    assert.match(shown.html, /UNKNOWN/);
    assert.doesNotMatch(shown.html, /SYNTHETIC PRIVATE PAYER MESSAGE|Redacted search receipt/);
    assert.equal(calls.length, 1, "lost response does not trigger automatic replay");
    action.props.onClick();
    assert.equal(calls.length, 1, "stale pre-UNKNOWN handler cannot replay consumed consent");
    consent = findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    assert.equal(consent.props.checked, false);
    consent.props.onChange({ target: { checked: true } });
    shown = panel.render();
    const retryAction = findElements(shown.element, (node) => node.type === "button" &&
      node.props.children === "Search synthetic activity")[0];
    retryAction.props.onClick();
    await settleSearch(panel);
    shown = panel.render();
    assert.match(shown.html, /Redacted search receipt/);
    assert.match(shown.html, /24\.50 USD/);
    assert.match(shown.html, /tss_[a]{24}/);
    assert.equal(calls.length, 2);
    retryAction.props.onClick();
    assert.equal(calls.length, 2, "stale post-receipt handler cannot replay consumed consent");
    assert.deepEqual(calls, [1, 2].map(() => ({
      path: "/api/v1/execution/paypal/transactions/search", method: "POST",
      credentials: "same-origin", cache: "no-store",
      body: { start_date: "2026-11-01T00:00:00Z", end_date: "2026-11-02T23:59:59Z",
        transaction_status: "", currency_code: "", limit: 25, confirm_read_only_search: true },
    })));
    assert.equal(calls.some(({ path }) => /\/create|\/dispatch|\/send|\/payment|\/capture|\/provider/.test(path)), false);
    assert.doesNotMatch(shown.html, /provider_link|payer_email|SYNTHETIC PRIVATE PAYER MESSAGE/);
  } finally {
    globalThis.fetch = priorFetch;
  }
});

test("mounted changed status rejects an otherwise matching stale query receipt before showing rows", async () => {
  const priorFetch = globalThis.fetch;
  const calls = [];
  const stale = searchResult();
  globalThis.fetch = (path, init) => {
    calls.push({ path: String(path), method: init.method, body: JSON.parse(init.body) });
    return Promise.resolve(jsonResponse(calls.length === 3 ? searchResult({ transactionStatus: "", currencyCode: "USD" }) : stale));
  };
  try {
    const panel = mountedPanel();
    let shown = panel.render();
    const dates = findElements(shown.element, (node) => node.type === "input" && node.props.type === "date");
    dates[0].props.onChange({ target: { value: "2026-11-01" } });
    dates[1].props.onChange({ target: { value: "2026-11-02" } });
    shown = panel.render();
    const status = findElements(shown.element, (node) => node.type === "select")[0];
    status.props.onChange({ target: { value: "S" } });
    shown = panel.render();
    const currency = findElements(shown.element, (node) => node.type === "input" && node.props.placeholder === "USD")[0];
    currency.props.onChange({ target: { value: "USD" } });
    const consent = () => {
      let current = panel.render();
      findElements(current.element, (node) => node.type === "input" && node.props.type === "checkbox")[0]
        .props.onChange({ target: { checked: true } });
      return panel.render();
    };
    const search = () => findElements(consent().element, (node) => node.type === "button" &&
      node.props.children === "Search synthetic activity")[0].props.onClick();
    search();
    await settleSearch(panel);
    shown = panel.render();
    assert.match(shown.html, /Redacted search receipt/);
    assert.equal(calls.length, 1);
    assert.equal(calls[0].body.transaction_status, "S");

    findElements(shown.element, (node) => node.type === "select")[0].props.onChange({ target: { value: "" } });
    shown = panel.render();
    assert.doesNotMatch(shown.html, /Redacted search receipt/);
    assert.equal(findElements(shown.element, (node) => node.type === "input" && node.props.type === "checkbox")[0].props.checked, false);
    search();
    await settleSearch(panel);
    shown = panel.render();
    assert.match(shown.html, /UNKNOWN/);
    assert.doesNotMatch(shown.html, /Redacted search receipt|24\.50 USD/);
    assert.equal(calls.length, 2);
    assert.equal(calls[1].body.transaction_status, "");
    assert.equal(calls[1].body.currency_code, "USD");

    search();
    await settleSearch(panel);
    shown = panel.render();
    assert.match(shown.html, /Redacted search receipt/);
    assert.match(shown.html, /24\.50 USD/);
    assert.doesNotMatch(shown.html, /current state is UNKNOWN/);
    assert.equal(calls.length, 3);
    assert.ok(calls.every(({ path, method }) => path === "/api/v1/execution/paypal/transactions/search" && method === "POST"));
    assert.doesNotMatch(shown.html, /provider_link|payer_email|<button[^>]*>(?:Create|Send|Dispatch|Record payment)/i);
  } finally {
    globalThis.fetch = priorFetch;
  }
});
