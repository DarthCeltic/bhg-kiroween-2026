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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalInvoiceReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function permission(operation, endpoint) {
  return {
    operation,
    provider_operation: endpoint,
    exact_oauth_scope: "https://uri.paypal.com/services/invoicing/invoices/read",
    access: "read_only",
    owner_confirmed: true,
    local_execution: "deterministic_synthetic_fake",
    provider_permission_state: "not_qualified",
  };
}

function receipt(operation, endpoint, count = 1, page = 1) {
  return {
    receipt_id: "pir_syntheticreceiptid001",
    receipt_sha256: "a".repeat(64),
    created_at: "2026-11-05T12:00:00Z",
    operation,
    provider_operation: endpoint,
    exact_oauth_scope: "https://uri.paypal.com/services/invoicing/invoices/read",
    query_sha256: "b".repeat(64),
    result_sha256: "c".repeat(64),
    result_count: count,
    maximum_results: 5,
    page,
    provider_attempts: 1,
    provider: "deterministic_synthetic_fake",
    synthetic_only: true,
    read_only: true,
    external_provider_contacted: false,
    provider_writes_attempted: false,
    has_more: false,
  };
}

function invoice(id = 1) {
  return {
    invoice_id: `SYNTHETIC-INVOICE-${String(id).padStart(3, "0")}`,
    invoice_number: `BHG-SYNTHETIC-INV-${String(id).padStart(3, "0")}`,
    label: `Invoice ${String(id).padStart(3, "0")}`,
    status: "PAID",
    invoice_date: "2026-10-03T12:00:00Z",
    currency_code: "USD",
    total_amount: "23.03",
  };
}

function collection(operation = "paypal.invoice.list.read", endpoint = "GET /v2/invoicing/invoices", rows = [invoice()]) {
  return {
    synthetic_only: true,
    page: 1,
    page_size: 5,
    has_more: false,
    permission: permission(operation, endpoint),
    invoices: rows,
    receipt: receipt(operation, endpoint, rows.length),
  };
}

function detail() {
  return {
    synthetic_only: true,
    permission: permission("paypal.invoice.show.read", "GET /v2/invoicing/invoices/{invoice_id}"),
    invoice: {
      invoice_id: "SYNTHETIC-INVOICE-001",
      invoice_number: "BHG-SYNTHETIC-INV-001",
      status: "DRAFT",
      invoice_date: "2026-10-01T12:00:00Z",
      due_date: "2026-10-31T12:00:00Z",
      currency_code: "USD",
      total_amount: "21.01",
      line_items: [{ label: "Line 01", currency_code: "USD", amount: "21.01", description: "private item" }],
      recipient_email: "recipient@example.test",
      memo: "private memo",
      payment_url: "https://example.test/private-invoice",
    },
    receipt: { ...receipt("paypal.invoice.show.read", "GET /v2/invoicing/invoices/{invoice_id}", 1, 0), maximum_results: 1 },
  };
}

test("panel discloses exact read scope, separate consent, bounds, and unavailable writes", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /do not load credentials, contact PayPal, or change provider state/);
  assert.match(html, /paypal\.invoice\.list\.read/);
  assert.match(html, /paypal\.invoice\.search\.read/);
  assert.match(html, /paypal\.invoice\.show\.read/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/read/);
  assert.match(html, /GET \/v2\/invoicing\/invoices/);
  assert.match(html, /POST \/v2\/invoicing\/search-invoices/);
  assert.match(html, /GET \/v2\/invoicing\/invoices\/\{invoice_id\}/);
  assert.match(html, /5 rows per page and 3 pages/);
  assert.match(html, /at most 5 generic line labels/);
  assert.match(html, /Confirm this exact synthetic-only list read/);
  assert.match(html, /Confirm this exact synthetic-only search/);
  assert.match(html, /Confirm one exact synthetic invoice detail read/);
  assert.match(html, /cannot create, update, send, schedule, cancel, delete, record payment, refund/);
});

test("collection and detail summaries render only allowlisted invoice metadata", () => {
  const list = collection("paypal.invoice.search.read", "POST /v2/invoicing/search-invoices", [
    { ...invoice(), recipient_email: "recipient@example.test", memo: "private memo", payment_url: "https://example.test/private-invoice" },
  ]);
  const listHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalInvoiceReadCollectionSummary, {
    collection: list, onShow: () => {}, showConfirmed: true, busy: false,
  }));
  assert.match(listHTML, /Synthetic search results/);
  assert.match(listHTML, /BHG-SYNTHETIC-INV-001/);
  assert.match(listHTML, /PAID/);
  assert.match(listHTML, /23\.03 USD/);
  assert.match(listHTML, /Redacted read receipt/);
  assert.doesNotMatch(listHTML, /recipient@example\.test|private memo|private-invoice/);

  const detailHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalInvoiceReadDetailSummary, { detail: detail() }));
  assert.match(detailHTML, /Redacted invoice detail/);
  assert.match(detailHTML, /BHG-SYNTHETIC-INV-001/);
  assert.match(detailHTML, /Line 01: 21\.01 USD/);
  assert.match(detailHTML, /Recipient, merchant contact, memo, note, item descriptions, payment URLs, and action links are omitted/);
  assert.doesNotMatch(detailHTML, /recipient@example\.test|private memo|private item|private-invoice/);
});

test("list request sends bounded per-read consent to the same-origin sub-handler", async () => {
  const calls = [];
  const expected = collection();
  const result = await panelModule.requestSyntheticPayPalInvoiceList({ page: 2, confirmReadOnlyList: true }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse({ ...expected, page: 2, receipt: { ...expected.receipt, page: 2 } }); },
  });
  assert.equal(result.page, 2);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/invoices/list");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { page: 2, confirm_read_only_list: true });
});

test("search request sends only allowlisted filters and explicit consent", async () => {
  const calls = [];
  const expected = collection("paypal.invoice.search.read", "POST /v2/invoicing/search-invoices");
  const result = await panelModule.requestSyntheticPayPalInvoiceSearch({
    page: 1, status: " paid ", invoiceNumber: " BHG-SYNTHETIC-INV-001 ", confirmReadOnlySearch: true,
  }, { fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); } });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/invoices/search");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    page: 1, status: "PAID", invoice_number: "BHG-SYNTHETIC-INV-001", confirm_read_only_search: true,
  });
});

test("detail request binds exact synthetic invoice ID and explicit consent", async () => {
  const calls = [];
  const expected = detail();
  const result = await panelModule.requestSyntheticPayPalInvoiceShow({ invoiceID: "SYNTHETIC-INVOICE-001", confirmReadOnlyShow: true }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/invoices/show");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { invoice_id: "SYNTHETIC-INVOICE-001", confirm_read_only_show: true });
});

test("missing consent, overflow, broad search, and non-fixture IDs fail before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(collection()); };
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceList({ page: 1, confirmReadOnlyList: false }, { fetcher }), /Confirm this exact/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceList({ page: 4, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 3/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceSearch({ page: 1, confirmReadOnlySearch: true }, { fetcher }), /Choose a status or synthetic invoice number/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceSearch({ page: 1, status: "UNKNOWN", confirmReadOnlySearch: true }, { fetcher }), /displayed invoice statuses/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceSearch({ page: 1, invoiceNumber: "customer@example.test", confirmReadOnlySearch: true }, { fetcher }), /invoice number returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceShow({ invoiceID: "INV2-REAL-ID", confirmReadOnlyShow: true }, { fetcher }), /invoice ID returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceShow({ invoiceID: "SYNTHETIC-INVOICE-001", confirmReadOnlyShow: false }, { fetcher }), /Confirm this exact/);
  assert.equal(calls, 0);
});

test("mismatched or unsafe API receipts and protected errors never produce fallback data", async () => {
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceList({ page: 1, confirmReadOnlyList: true }, {
    fetcher: async () => jsonResponse({ ...collection(), permission: permission("paypal.invoice.send", "POST /send") }),
  }), /valid synthetic, read-only receipt/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceShow({ invoiceID: "SYNTHETIC-INVOICE-001", confirmReadOnlyShow: true }, {
    fetcher: async () => jsonResponse({ ...detail(), invoice: { ...detail().invoice, invoice_id: "SYNTHETIC-INVOICE-002" } }),
  }), /valid synthetic, read-only receipt/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceList({ page: 1, confirmReadOnlyList: true }, {
    fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
  }), /sensitive owner action could not be verified/);
});
