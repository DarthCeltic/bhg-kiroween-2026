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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalRecurringInvoiceSeriesReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function readResult(seriesID = "RI-BHG1SYNTHETIC0001") {
  const scopes = [...panelModule.PAYPAL_RECURRING_INVOICE_SERIES_READ_SCOPES];
  const operation = panelModule.PAYPAL_RECURRING_INVOICE_SERIES_READ_OPERATION;
  const providerOperation = panelModule.PAYPAL_RECURRING_INVOICE_SERIES_READ_PROVIDER_OPERATION;
  return {
    state: "known",
    synthetic_only: true,
    series_id: seriesID,
    status: "ACTIVE",
    schedule: {
      frequency_unit: "MONTH",
      frequency_count: 1,
      start_date: "2026-01-20",
      total_cycles: 12,
      completed_cycles: 3,
      next_occurrence_date: "2026-12-01",
    },
    amount: { currency_code: "USD", value: "12.00" },
    permission: {
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    receipt: {
      receipt_id: `prisd_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-05T20:00:00Z",
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: scopes,
      series_id: seriesID,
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

test("panel explains synthetic detail, both broad scopes, and disabled mutations", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Recurring invoice details/);
  assert.match(html, /Synthetic rehearsal/);
  assert.match(html, /does not contact PayPal/);
  assert.match(html, /GET \/v2\/invoicing\/recurring-invoices\/\{id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/readwrite/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/internal/);
  assert.match(html, /can authorize invoice writes elsewhere/i);
  assert.match(html, /I confirm a local synthetic detail read/);
  assert.match(html, /I acknowledge both documented scopes/);
  assert.match(html, /Review synthetic details/);
  assert.doesNotMatch(html, />\s*(Create|Update|Activate|Cancel|Delete)\s*</i);
});

test("summary renders schedule, amount, and redacted evidence only", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalRecurringInvoiceSeriesReadSummary, { result: readResult() }));
  assert.match(html, /ACTIVE/);
  assert.match(html, /Every 1 month, starting 2026-01-20/);
  assert.match(html, /3 completed of 12 configured cycles/);
  assert.match(html, /Next occurrence: 2026-12-01/);
  assert.match(html, /Recurring amount: USD 12\.00/);
  assert.match(html, /Redacted detail receipt/);
  assert.match(html, /not_qualified/);
  assert.doesNotMatch(html, /recipient@example\.test|Synthetic Recipient|Synthetic item|ITEM-PRIVATE|private note|private terms|private memo|api-m\.sandbox|\/activate|\/cancel|\/delete/i);
});

test("request binds exact series ID, explicit confirmation, and broad scope set", async () => {
  const calls = [];
  const seriesID = "RI-BHG1SYNTHETIC0001";
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(readResult(seriesID));
  };
  const result = await panelModule.requestSyntheticPayPalRecurringInvoiceSeriesRead(seriesID, true, true, { fetcher });
  assert.deepEqual(result, readResult(seriesID));
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/recurring-invoices/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    series_id: seriesID,
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: [
      "https://uri.paypal.com/services/invoicing/invoices/readwrite",
      "https://uri.paypal.com/services/invoicing/internal",
    ],
  });
});

test("missing confirmation, broad-scope acknowledgement, and malformed ID stop before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(readResult()); };
  await assert.rejects(panelModule.requestSyntheticPayPalRecurringInvoiceSeriesRead("RI-BHG1SYNTHETIC0001", false, true, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalRecurringInvoiceSeriesRead("RI-BHG1SYNTHETIC0001", true, false, { fetcher }), /Acknowledge both documented scopes/);
  await assert.rejects(panelModule.requestSyntheticPayPalRecurringInvoiceSeriesRead("RI-BAD", true, true, { fetcher }), /20-character/);
  assert.equal(calls, 0);
});

test("wrong ID, scopes, schedule, mutation claims, and failed responses become UNKNOWN", async () => {
  const cases = [
    ["mismatched series ID", (value) => { value.series_id = "RI-BHG1SYNTHETIC0002"; }],
    ["scope narrowed", (value) => { value.permission.documented_oauth_scopes = value.permission.documented_oauth_scopes.slice(0, 1); }],
    ["wrong internal scope", (value) => { value.receipt.documented_oauth_scopes[1] = "https://uri.paypal.com/services/payouts"; }],
    ["provider contacted claim", (value) => { value.receipt.external_provider_contacted = true; }],
    ["provider write claim", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["unknown status", (value) => { value.status = "PAUSED"; }],
    ["schedule frequency out of range", (value) => { value.schedule.frequency_count = 53; }],
    ["completed above total", (value) => { value.schedule.completed_cycles = 13; }],
    ["extra recipient field", (value) => { value.recipient_email = "private@example.test"; }],
  ];
  for (const [name, mutate] of cases) {
    const value = readResult();
    mutate(value);
    await assert.rejects(
      panelModule.requestSyntheticPayPalRecurringInvoiceSeriesRead("RI-BHG1SYNTHETIC0001", true, true, { fetcher: async () => jsonResponse(value) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalRecurringInvoiceSeriesRead("RI-BHG1SYNTHETIC0001", true, true, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private detail" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private detail/.test(error.message),
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalRecurringInvoiceSeriesRead("RI-BHG1SYNTHETIC0001", true, true, { fetcher: async () => new Response("not-json") }),
    /malformed; current state is UNKNOWN/,
  );
});

test("late detail for another series and output after unmount are discarded", async () => {
  const sequence = panelModule.createPayPalRecurringInvoiceSeriesReadSequence();
  const first = deferred();
  const second = deferred();
  const old = panelModule.loadLatestPayPalRecurringInvoiceSeriesRead(sequence, "RI-BHG1SYNTHETIC0001", true, true, { fetcher: () => first.promise });
  const current = panelModule.loadLatestPayPalRecurringInvoiceSeriesRead(sequence, "RI-BHG1SYNTHETIC0002", true, true, { fetcher: () => second.promise });
  first.resolve(jsonResponse(readResult("RI-BHG1SYNTHETIC0001")));
  assert.equal(await old, null);
  second.resolve(jsonResponse(readResult("RI-BHG1SYNTHETIC0002")));
  assert.deepEqual(await current, { kind: "ready", value: readResult("RI-BHG1SYNTHETIC0002") });

  const pending = deferred();
  const afterUnmount = panelModule.loadLatestPayPalRecurringInvoiceSeriesRead(sequence, "RI-BHG1SYNTHETIC0001", true, true, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(readResult()));
  assert.equal(await afterUnmount, null);
});
