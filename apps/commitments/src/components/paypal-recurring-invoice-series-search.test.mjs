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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalRecurringInvoiceSeriesSearchPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function searchResult(filterStatus = "") {
  const recurringInvoices = filterStatus === "DRAFT"
    ? [{ reference: "pris_0123456789abcdef", status: "DRAFT", frequency_unit: "WEEK", frequency_count: 2, completed_cycles: 0 }]
    : filterStatus === "ACTIVE"
      ? [{ reference: "pris_fedcba9876543210", status: "ACTIVE", frequency_unit: "MONTH", frequency_count: 1, total_cycles: 12, completed_cycles: 3, next_occurrence_date: "2026-12-01" }]
      : [
        { reference: "pris_fedcba9876543210", status: "ACTIVE", frequency_unit: "MONTH", frequency_count: 1, total_cycles: 12, completed_cycles: 3, next_occurrence_date: "2026-12-01" },
        { reference: "pris_0123456789abcdef", status: "DRAFT", frequency_unit: "WEEK", frequency_count: 2, completed_cycles: 0 },
        { reference: "pris_aaaaaaaaaaaaaaaa", status: "CANCELLED", frequency_unit: "YEAR", frequency_count: 1, total_cycles: 4, completed_cycles: 1 },
      ];
  const scopes = [...panelModule.PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_SCOPES];
  const operation = panelModule.PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_OPERATION;
  const providerOperation = panelModule.PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_PROVIDER_OPERATION;
  return {
    state: "known",
    synthetic_only: true,
    filter_status: filterStatus,
    page: 1,
    page_size: 10,
    may_have_more: true,
    permission: {
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    recurring_invoices: recurringInvoices,
    receipt: {
      receipt_id: `prsr_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-05T20:00:00Z",
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      filter_status: filterStatus,
      page: 1,
      page_size: 10,
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      result_count: recurringInvoices.length,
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

test("panel discloses POST search semantics, exact broad scopes, and the no-provider/no-write boundary", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic local rehearsal only/);
  assert.match(html, /uses HTTP POST for search/);
  assert.match(html, /sends no provider request/);
  assert.match(html, /does not create or change a series/);
  assert.match(html, /paypal\.invoice\.recurring\.series\.search\.read/);
  assert.match(html, /POST \/v2\/invoicing\/search-recurring-invoices/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/readwrite/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/internal/);
  assert.match(html, /covers create, update, and delete/);
  assert.match(html, /Lifecycle status/);
  assert.match(html, /I confirm this synthetic search/);
  assert.match(html, /disabled/);
  assert.match(html, /No series create, update, activate, cancel, delete/);
});

test("summary renders only redacted series schedule and receipt fields", () => {
  const result = searchResult();
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalRecurringInvoiceSeriesSearchSummary, { result }));
  assert.match(html, /ACTIVE/);
  assert.match(html, /pris_fedcba9876543210/);
  assert.match(html, /Every 1 month/);
  assert.match(html, /3 completed of 12 configured cycles/);
  assert.match(html, /Next occurrence: 2026-12-01/);
  assert.match(html, /DRAFT/);
  assert.match(html, /no cycle total supplied/);
  assert.match(html, /Redacted search receipt/);
  assert.match(html, /not qualified/);
  assert.doesNotMatch(html, /RI-SYNTHSERIES|recipient@example\.test|Synthetic Recipient|Synthetic service|Synthetic note|https:\/\/api-m/i);
});

test("request binds exact status filter, broad scope acknowledgement, and local search route", async () => {
  const calls = [];
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(searchResult("DRAFT"));
  };
  const result = await panelModule.requestSyntheticPayPalRecurringInvoiceSeriesSearch("DRAFT", true, { fetcher });
  assert.deepEqual(result, searchResult("DRAFT"));
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/recurring-invoices/search");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    filter_status: "DRAFT",
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: [
      "https://uri.paypal.com/services/invoicing/invoices/readwrite",
      "https://uri.paypal.com/services/invoicing/internal",
    ],
  });
});

test("missing confirmation or unsupported status fails before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(searchResult()); };
  await assert.rejects(panelModule.requestSyntheticPayPalRecurringInvoiceSeriesSearch("", false, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalRecurringInvoiceSeriesSearch("PAUSED", true, { fetcher }), /Choose all/);
  assert.equal(calls, 0);
});

test("malformed, mismatched, overbroad, or permission-positive responses fail as UNKNOWN", async () => {
  const cases = [
    ["wrong filter", (value) => { value.filter_status = "ACTIVE"; }],
    ["wrong endpoint scopes", (value) => { value.permission.documented_oauth_scopes = value.permission.documented_oauth_scopes.slice(0, 1); }],
    ["receipt extra write scope", (value) => { value.receipt.documented_oauth_scopes[1] = "https://uri.paypal.com/services/payouts"; }],
    ["provider writes claimed", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["raw provider id leaked", (value) => { value.recurring_invoices[0].provider_id = "RI-PRIVATE"; }],
    ["too many rows", (value) => { value.recurring_invoices = Array.from({ length: 11 }, (_, index) => ({ ...value.recurring_invoices[0], reference: `pris_${String(index).padStart(16, "0")}` })); value.receipt.result_count = 11; }],
    ["invalid schedule frequency", (value) => { value.recurring_invoices[0].frequency_unit = "HOUR"; }],
    ["frequency interval above maximum", (value) => { value.recurring_invoices[0].frequency_count = 53; }],
    ["malformed next date", (value) => { value.recurring_invoices[0].next_occurrence_date = "2026-02-30"; }],
    ["duplicate references", (value) => { value.recurring_invoices[1].reference = value.recurring_invoices[0].reference; }],
  ];
  for (const [name, mutate] of cases) {
    const value = searchResult();
    mutate(value);
    await assert.rejects(
      panelModule.requestSyntheticPayPalRecurringInvoiceSeriesSearch("", true, { fetcher: async () => jsonResponse(value) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalRecurringInvoiceSeriesSearch("", true, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private provider detail" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private provider detail/.test(error.message),
  );
});

test("overlapping searches discard late success and failure", async () => {
  const sequence = panelModule.createPayPalRecurringInvoiceSeriesSearchSequence();
  const first = deferred();
  const second = deferred();
  const oldSuccess = panelModule.loadLatestPayPalRecurringInvoiceSeriesSearch(sequence, "", true, { fetcher: () => first.promise });
  const currentSuccess = panelModule.loadLatestPayPalRecurringInvoiceSeriesSearch(sequence, "DRAFT", true, { fetcher: () => second.promise });
  first.resolve(jsonResponse(searchResult("")));
  assert.equal(await oldSuccess, null, "late success must be discarded after a newer filter request starts");
  second.resolve(jsonResponse(searchResult("DRAFT")));
  assert.deepEqual(await currentSuccess, { kind: "ready", value: searchResult("DRAFT") });

  const third = deferred();
  const fourth = deferred();
  const oldFailure = panelModule.loadLatestPayPalRecurringInvoiceSeriesSearch(sequence, "", true, { fetcher: () => third.promise });
  const currentFailure = panelModule.loadLatestPayPalRecurringInvoiceSeriesSearch(sequence, "ACTIVE", true, { fetcher: () => fourth.promise });
  third.reject(new Error("late private error"));
  assert.equal(await oldFailure, null, "late failure must be discarded after a newer filter request starts");
  fourth.resolve(jsonResponse({ state: "UNKNOWN", error: "safe unavailable" }, 503));
  const unknown = await currentFailure;
  assert.equal(unknown?.kind, "unknown");
  assert.match(unknown?.message ?? "", /UNKNOWN/);
  assert.doesNotMatch(unknown?.message ?? "", /late private error/);
});

test("unmount invalidates pending search completion", async () => {
  const sequence = panelModule.createPayPalRecurringInvoiceSeriesSearchSequence();
  const pending = deferred();
  const request = panelModule.loadLatestPayPalRecurringInvoiceSeriesSearch(sequence, "", true, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(searchResult()));
  assert.equal(await request, null);
});
