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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalRefundReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function refundResponse() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.payments.refunds.show.read",
      provider_operation: "GET /v2/payments/refunds/{refund_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/refund",
      scope_description: "Permission to initiate a refund on a capture transaction",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    refund: {
      refund_id: "SYNTHETIC-REFUND-001",
      status: "COMPLETED",
      amount: { currency_code: "USD", value: "12.50" },
      gross_amount: { currency_code: "USD", value: "12.50" },
      paypal_fee: { currency_code: "USD", value: "0.48" },
      net_amount: { currency_code: "USD", value: "12.02" },
      total_refunded_amount: { currency_code: "USD", value: "12.50" },
      create_time: "2026-11-03T14:00:00Z",
      update_time: "2026-11-03T14:01:00Z",
      note: "synthetic private refund reason",
      invoice_id: "SYNTHETIC-INVOICE-002",
      custom_id: "SYNTHETIC-CUSTOM-REFUND-002",
      capture_id: "SYNTHETIC-CAPTURE-001",
      payee_email: "merchant@example.test",
      links: [{ href: "https://example.test/paypal/refunds/one", rel: "self" }],
    },
    receipt: {
      receipt_id: "prr_syntheticreceiptid001",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T15:00:00Z",
      operation: "paypal.payments.refunds.show.read",
      provider_operation: "GET /v2/payments/refunds/{refund_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/refund",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      maximum_results: 1,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel discloses synthetic-only read, refund-capable scope, and unqualified permission", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /does not read credentials, contact PayPal, store merchant refund data, or change provider state/);
  assert.match(html, /paypal\.payments\.refunds\.show\.read/);
  assert.match(html, /GET \/v2\/payments\/refunds\/\{refund_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/payments\/refund/);
  assert.match(html, /Permission to initiate a refund on a capture transaction/);
  assert.match(html, /broader than a read-only permission/);
  assert.match(html, /does not create or issue a refund/);
  assert.match(html, /merchant permission remains unqualified/);
  assert.match(html, /Only the fixed synthetic refund ID is accepted/);
  assert.match(html, /I confirm this synthetic-only read-only refund review/);
});

test("summary displays refund amount/status while omitting free text and related identifiers", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalRefundSummary, { result: refundResponse() }));
  assert.match(html, /COMPLETED/);
  assert.match(html, /USD 12\.50/);
  assert.match(html, /USD 0\.48/);
  assert.match(html, /USD 12\.02/);
  assert.match(html, /Total refunded amount/);
  assert.match(html, /Redacted local read receipt/);
  assert.match(html, /Provider writes attempted/);
  assert.match(html, /not an approval or reconciliation decision/);
  assert.doesNotMatch(html, /synthetic private refund reason|SYNTHETIC-INVOICE|SYNTHETIC-CUSTOM-REFUND|SYNTHETIC-CAPTURE|merchant@example\.test|example\.test|invoice_id|custom_id|capture_id|href=/);
});

test("request posts only fixed synthetic ID and explicit read confirmation", async () => {
  const calls = [];
  const expected = refundResponse();
  const result = await panelModule.requestSyntheticPayPalRefundShow({
    refundID: "SYNTHETIC-REFUND-001",
    confirmReadOnlyShow: true,
  }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/payments/refunds/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    refund_id: "SYNTHETIC-REFUND-001",
    confirm_read_only_show: true,
  });
});

test("missing consent, arbitrary IDs, API refusal, and unsafe provider-write receipt fail closed", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(refundResponse()); };
  await assert.rejects(
    panelModule.requestSyntheticPayPalRefundShow({ refundID: "SYNTHETIC-REFUND-001", confirmReadOnlyShow: false }, { fetcher }),
    /Confirm this synthetic-only/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalRefundShow({ refundID: "REAL-REFUND-001", confirmReadOnlyShow: true }, { fetcher }),
    /Only the fixed synthetic refund/,
  );
  assert.equal(calls, 0);

  await assert.rejects(
    panelModule.requestSyntheticPayPalRefundShow({ refundID: "SYNTHETIC-REFUND-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
    }),
    /sensitive owner action could not be verified/,
  );
  const unsafe = refundResponse();
  unsafe.receipt.provider_writes_attempted = true;
  await assert.rejects(
    panelModule.requestSyntheticPayPalRefundShow({ refundID: "SYNTHETIC-REFUND-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse(unsafe),
    }),
    /did not match the synthetic read-only contract/,
  );
});
