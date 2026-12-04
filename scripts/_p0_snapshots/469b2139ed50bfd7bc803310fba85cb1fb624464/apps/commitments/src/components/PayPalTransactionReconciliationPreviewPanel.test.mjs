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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalTransactionReconciliationPreviewPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function previewResponse() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.transaction.reconciliation.preview",
      provider_operation: "GET /v1/reporting/transactions",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/search/read",
      scope_description: "Transactions Search",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    state: "MATCHED_SYNTHETIC_FIXTURE",
    reason: "One deterministic synthetic row matches the local synthetic expectation. This does not reconcile a merchant account or update a payment record.",
    next_action: "none_synthetic_evidence_only",
    expected: {
      transaction_id: "SYNTHETIC00000001",
      occurred_at: "2026-11-03T14:00:00Z",
      status: "S",
      gross_amount: "24.50",
      currency_code: "USD",
    },
    observed: {
      occurred_at: "2026-11-03T14:00:00Z",
      status: "S",
      gross_amount: "24.50",
      currency_code: "USD",
      transaction_id: "SYNTHETIC00000001",
      payer_email: "synthetic-payer-one@example.test",
      note: "private synthetic note",
    },
    search_receipt: {
      receipt_id: "tss_syntheticreceipt001",
      receipt_sha256: "a".repeat(64),
      operation: "paypal.transaction.search.read",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/search/read",
      result_count: 1,
      maximum_results: 2,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
      has_more: false,
    },
    receipt: {
      receipt_id: "ptrc_syntheticreceipt001",
      receipt_sha256: "b".repeat(64),
      operation: "paypal.transaction.reconciliation.preview",
      provider_operation: "GET /v1/reporting/transactions",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/search/read",
      outcome: "MATCHED_SYNTHETIC_FIXTURE",
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
      persisted: false,
      automatic_action: "none",
    },
  };
}

test("panel discloses synthetic read-only comparison, exact scope, and UNKNOWN recovery", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /one fixed synthetic reference/);
  assert.match(html, /does not read credentials, contact PayPal, save a reconciliation result, or change a payment record/);
  assert.match(html, /paypal\.transaction\.reconciliation\.preview/);
  assert.match(html, /GET \/v1\/reporting\/transactions/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/reporting\/search\/read/);
  assert.match(html, /Merchant permission remains unqualified/);
  assert.match(html, /SYNTHETIC00000001/);
  assert.match(html, /missing, duplicate, truncated, or unavailable read stays UNKNOWN/);
  assert.match(html, /never retries a write/);
  assert.match(html, /I confirm this synthetic-only read-only reconciliation preview/);
});

test("summary labels fixture match as advisory and excludes private transaction fields", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalTransactionReconciliationSummary, { result: previewResponse() }));
  assert.match(html, /Matched synthetic fixture/);
  assert.match(html, /SYNTHETIC00000001/);
  assert.match(html, /24\.50 USD/);
  assert.match(html, /does not reconcile a merchant account or update a payment record/);
  assert.match(html, /Provider writes attempted/);
  assert.match(html, /Persisted/);
  assert.match(html, /Automatic action/);
  assert.doesNotMatch(html, /synthetic-payer-one@example\.test|private synthetic note|payer_email|note=/);
});

test("request sends only explicit confirmation to the owner-gated preview route", async () => {
  const calls = [];
  const expected = previewResponse();
  const result = await panelModule.requestSyntheticPayPalTransactionReconciliationPreview(true, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/transactions/reconciliation-preview");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { confirm_read_only_reconciliation: true });
});

test("missing consent, API refusal, and unsafe write or persistence claims fail closed", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(previewResponse()); };
  await assert.rejects(
    panelModule.requestSyntheticPayPalTransactionReconciliationPreview(false, { fetcher }),
    /Confirm this synthetic-only/,
  );
  assert.equal(calls, 0);

  await assert.rejects(
    panelModule.requestSyntheticPayPalTransactionReconciliationPreview(true, {
      fetcher: async () => jsonResponse({ error: "owner authorization unavailable" }, 409),
    }),
    /owner authorization unavailable/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalTransactionReconciliationPreview(true, { fetcher: async () => jsonResponse(null) }),
    /did not match the synthetic read-only contract/,
  );

  const unsafe = previewResponse();
  unsafe.receipt.provider_writes_attempted = true;
  await assert.rejects(
    panelModule.requestSyntheticPayPalTransactionReconciliationPreview(true, { fetcher: async () => jsonResponse(unsafe) }),
    /did not match the synthetic read-only contract/,
  );
  const persisted = previewResponse();
  persisted.receipt.persisted = true;
  await assert.rejects(
    panelModule.requestSyntheticPayPalTransactionReconciliationPreview(true, { fetcher: async () => jsonResponse(persisted) }),
    /did not match the synthetic read-only contract/,
  );
});

test("UNKNOWN responses require another read and cannot claim an observed match", async () => {
  const unknown = previewResponse();
  unknown.state = "UNKNOWN";
  unknown.next_action = "refresh_read_only_search";
  unknown.reason = "No row matched the synthetic reference. A missing row does not prove that a payment did not occur.";
  unknown.observed = undefined;
  unknown.search_receipt.result_count = 0;
  unknown.receipt.outcome = "UNKNOWN";
  await assert.doesNotReject(
    panelModule.requestSyntheticPayPalTransactionReconciliationPreview(true, { fetcher: async () => jsonResponse(unknown) }),
  );

  const unsafe = { ...unknown, observed: previewResponse().observed };
  await assert.rejects(
    panelModule.requestSyntheticPayPalTransactionReconciliationPreview(true, { fetcher: async () => jsonResponse(unsafe) }),
    /did not match the synthetic read-only contract/,
  );
});

test("mismatched rows require review and a false match label is rejected", async () => {
  const mismatch = previewResponse();
  mismatch.state = "MISMATCH_REVIEW";
  mismatch.next_action = "owner_review";
  mismatch.reason = "The single synthetic row differs from the local expectation. Owner review is required; no record was changed.";
  mismatch.observed.gross_amount = "9.99";
  mismatch.receipt.outcome = "MISMATCH_REVIEW";
  await assert.doesNotReject(
    panelModule.requestSyntheticPayPalTransactionReconciliationPreview(true, { fetcher: async () => jsonResponse(mismatch) }),
  );

  const falseMatch = previewResponse();
  falseMatch.observed.gross_amount = "9.99";
  await assert.rejects(
    panelModule.requestSyntheticPayPalTransactionReconciliationPreview(true, { fetcher: async () => jsonResponse(falseMatch) }),
    /did not match the synthetic read-only contract/,
  );
});
