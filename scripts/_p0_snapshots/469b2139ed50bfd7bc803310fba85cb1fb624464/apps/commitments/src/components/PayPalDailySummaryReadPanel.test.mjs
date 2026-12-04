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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalDailySummaryReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function dailySummary() {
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
    currencies: [{
      currency_code: "USD",
      activities: ["PAYMENT", "REFUND"],
      rows: [["2026-11-03", "PAYMENT", "2", "125.00"], ["2026-11-04", "REFUND", "1", "15.00"]],
    }],
    receipt: {
      receipt_id: "pdsr_syntheticreceiptid001",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T12:00:00Z",
      operation: "paypal.daily-summary.read",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/dataapiserv/daily/read",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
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
    fromDate: "2026-11-01", toDate: "2026-11-04", locale: "EN_us", confirmReadOnlyRead: true,
  }, { fetcher });
  assert.deepEqual(response, result);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/reporting/daily-summary/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    from_date: "2026-11-01", to_date: "2026-11-04", locale: "en_US", confirm_read_only_read: true,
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

test("protected API errors are surfaced without synthetic results", async () => {
  const fetcher = async () => jsonResponse({ error: "owner authorization could not be verified" }, 409);
  await assert.rejects(panelModule.requestSyntheticPayPalDailySummaryRead({
    fromDate: "2026-11-01", toDate: "2026-11-04", locale: "en-US", confirmReadOnlyRead: true,
  }, { fetcher }), /owner authorization could not be verified/);
});
