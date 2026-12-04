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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalTransactionSearchPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function searchResult() {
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
    transactions: [{
      occurred_at: "2026-11-01T12:00:00.000Z",
      status: "S",
      gross_amount: "24.50",
      currency_code: "USD",
      transaction_id: "SYNTHETIC-PRIVATE-ID-001",
      payer_email: "private-payer@example.test",
      subject: "private subject must not render",
    }],
    receipt: {
      receipt_id: "tss_syntheticreceiptid001",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T12:00:00Z",
      operation: "paypal.transaction.search.read",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/search/read",
      query_sha256: "b".repeat(64),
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

test("protected API errors remain visible without synthesizing results", async () => {
  const fetcher = async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409);
  await assert.rejects(panelModule.requestSyntheticPayPalTransactionSearch({
    startDate: "2026-11-01", endDate: "2026-11-02", confirmReadOnlySearch: true,
  }, { fetcher }), /sensitive owner action could not be verified/);
});
