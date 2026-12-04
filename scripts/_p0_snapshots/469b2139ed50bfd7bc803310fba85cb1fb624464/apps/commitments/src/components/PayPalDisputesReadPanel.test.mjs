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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalDisputesReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function permission(operation, providerOperation) {
  return {
    operation,
    provider_operation: providerOperation,
    exact_oauth_scope: "https://uri.paypal.com/services/disputes/read-seller",
    scope_description: "Seller-side dispute read scope shared by list and detail",
    access: "read_only",
    owner_confirmed: true,
    local_execution: "deterministic_synthetic_fake",
    provider_permission_state: "not_qualified",
  };
}

function receipt(operation, providerOperation, resultCount = 1, page = 1) {
  return {
    receipt_id: "pdr_syntheticreceiptid001",
    receipt_sha256: "a".repeat(64),
    created_at: "2026-11-04T15:00:00Z",
    operation,
    provider_operation: providerOperation,
    exact_oauth_scope: "https://uri.paypal.com/services/disputes/read-seller",
    query_sha256: "b".repeat(64),
    result_sha256: "c".repeat(64),
    result_count: resultCount,
    maximum_results: page === 0 ? 1 : 10,
    page,
    provider_attempts: 1,
    provider: "deterministic_synthetic_fake",
    synthetic_only: true,
    read_only: true,
    external_provider_contacted: false,
    provider_writes_attempted: false,
    has_more: page === 1,
  };
}

function dispute(id = "SYNTHETIC-DISPUTE-001") {
  return {
    dispute_id: id,
    label: "Dispute 01",
    reason: "MERCHANDISE_OR_SERVICE_NOT_RECEIVED",
    status: "WAITING_FOR_SELLER_RESPONSE",
    dispute_state: "REQUIRED_ACTION",
    dispute_life_cycle_stage: "INQUIRY",
    dispute_channel: "INTERNAL",
    dispute_amount: { currency_code: "USD", value: "21.07" },
    create_time: "2026-10-30T09:00:00Z",
    update_time: "2026-10-30T09:30:00Z",
    seller_response_due_date: "2026-11-07T09:00:00Z",
  };
}

function listResponse() {
  return {
    synthetic_only: true,
    page: 1,
    page_size: 10,
    has_more: true,
    permission: permission("paypal.disputes.list.read", "GET /v1/customer/disputes"),
    items: [{
      ...dispute(),
      buyer_name: "Private Name",
      buyer_email: "buyer@example.test",
      transaction_ids: ["SYNTHETIC-TRANSACTION-001"],
      messages: ["private message"],
      evidence_notes: ["private evidence"],
      document_urls: ["https://example.test/private"],
      action_links: ["https://example.test/paypal/provide-evidence"],
    }],
    receipt: receipt("paypal.disputes.list.read", "GET /v1/customer/disputes", 1),
  };
}

function showResponse() {
  const { label: _label, ...summary } = dispute();
  return {
    synthetic_only: true,
    permission: permission("paypal.disputes.show.read", "GET /v1/customer/disputes/{id}"),
    dispute: {
      ...summary,
      buyer_name: "Private Name",
      buyer_email: "buyer@example.test",
      messages: ["private message"],
      evidence_notes: ["private evidence"],
      action_links: ["https://example.test/paypal/provide-evidence"],
    },
    receipt: receipt("paypal.disputes.show.read", "GET /v1/customer/disputes/{id}", 1, 0),
  };
}

test("panel discloses synthetic-only scope, exact endpoints, broad data access, and bounded reads", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /does not read credentials, contact PayPal, or change provider state/);
  assert.match(html, /paypal\.disputes\.list\.read/);
  assert.match(html, /paypal\.disputes\.show\.read/);
  assert.match(html, /GET \/v1\/customer\/disputes/);
  assert.match(html, /GET \/v1\/customer\/disputes\/\{id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/disputes\/read-seller/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/disputes\/update-seller/);
  assert.match(html, /shared by list and detail/);
  assert.match(html, /broader dispute case data/);
  assert.match(html, /Seller updates use a separate scope and are unavailable here/);
  assert.match(html, /At most 10 rows per page, page cap 5/);
  assert.match(html, /I confirm this synthetic-only read-only dispute list/);
  assert.match(html, /unqualified/);
  assert.match(html, /cannot submit evidence, message a buyer, respond to a claim, or modify dispute state/);
});

test("list and detail summaries show case metadata while omitting private case content", () => {
  const listHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDisputesListSummary, {
    result: listResponse(), onShow: () => {}, showConfirmed: true, showBusy: false,
  }));
  assert.match(listHTML, /Dispute 01/);
  assert.match(listHTML, /WAITING_FOR_SELLER_RESPONSE/);
  assert.match(listHTML, /SYNTHETIC-DISPUTE-001/);
  assert.match(listHTML, /Seller response due/);
  assert.match(listHTML, /Redacted read receipt/);
  assert.match(listHTML, /External provider contacted/);
  assert.match(listHTML, /Provider writes attempted/);
  assert.doesNotMatch(listHTML, /Private Name|buyer@example\.test|private message|private evidence|SYNTHETIC-TRANSACTION|example\.test|action_links/);

  const showHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDisputeShowSummary, { result: showResponse() }));
  assert.match(showHTML, /Redacted dispute detail/);
  assert.match(showHTML, /SYNTHETIC-DISPUTE-001/);
  assert.match(showHTML, /WAITING_FOR_SELLER_RESPONSE/);
  assert.match(showHTML, /Party and transaction data, messages, evidence, documents, and action links are omitted/);
  assert.doesNotMatch(showHTML, /Private Name|buyer@example\.test|private message|private evidence|example\.test|action_links/);
});

test("list request sends only a bounded page and explicit consent to the same-origin sub-handler", async () => {
  const calls = [];
  const expected = listResponse();
  const result = await panelModule.requestSyntheticPayPalDisputesList({ page: 2, confirmReadOnlyList: true }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/disputes/list");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { page: 2, confirm_read_only_list: true });
});

test("detail request accepts only fixed synthetic fixture IDs and explicit consent", async () => {
  const calls = [];
  const expected = showResponse();
  const result = await panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-001", confirmReadOnlyShow: true }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/disputes/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { dispute_id: "SYNTHETIC-DISPUTE-001", confirm_read_only_show: true });
});

test("missing consent, page overflow, and arbitrary dispute IDs fail before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(listResponse()); };
  await assert.rejects(panelModule.requestSyntheticPayPalDisputesList({ page: 1, confirmReadOnlyList: false }, { fetcher }), /Confirm this synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalDisputesList({ page: 6, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  await assert.rejects(panelModule.requestSyntheticPayPalDisputesList({ page: 1.5, confirmReadOnlyList: true }, { fetcher }), /page from 1 through 5/);
  await assert.rejects(panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-013", confirmReadOnlyShow: true }, { fetcher }), /Select a dispute ID returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-001/provide-evidence", confirmReadOnlyShow: true }, { fetcher }), /Select a dispute ID returned/);
  await assert.rejects(panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-001", confirmReadOnlyShow: false }, { fetcher }), /Confirm this synthetic-only/);
  assert.equal(calls, 0);
});

test("owner-boundary and missing-fixture errors are surfaced without fallback data", async () => {
  await assert.rejects(
    panelModule.requestSyntheticPayPalDisputesList({ page: 1, confirmReadOnlyList: true }, {
      fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
    }),
    /sensitive owner action could not be verified/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalDisputeShow({ disputeID: "SYNTHETIC-DISPUTE-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse({ error: "the synthetic dispute fixture was not found" }, 404),
    }),
    /synthetic dispute fixture was not found/,
  );
});
