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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalPayoutBatchReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function payoutResponse() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.payouts.batch.show.read",
      provider_operation: "GET /v1/payments/payouts/{id}",
      exact_oauth_scope: "https://uri.paypal.com/payments/payouts",
      scope_description: "Payout to a list of recipients",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    batch: {
      batch_id: "SYNTHETIC-PAYOUT-BATCH-001",
      label: "Payout batch 01",
      status: "PROCESSING",
      time_created: "2026-11-01T12:00:00Z",
      time_completed: "2026-11-01T12:04:00Z",
      amount: { currency: "USD", value: "135.00" },
      fees: { currency: "USD", value: "2.40" },
      item_count: 3,
      item_status_counts: [
        { status: "FAILED", count: 1 },
        { status: "PENDING", count: 1 },
        { status: "SUCCESS", count: 1 },
      ],
      recipient_email: "recipient-one@example.test",
      email_message: "synthetic private payout message",
      items: [{ transaction_id: "SYNTHETIC-TXN-001", note: "private payout note" }],
    },
    receipt: {
      receipt_id: "ppr_syntheticreceiptid001",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T15:00:00Z",
      operation: "paypal.payouts.batch.show.read",
      provider_operation: "GET /v1/payments/payouts/{id}",
      exact_oauth_scope: "https://uri.paypal.com/payments/payouts",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      item_count: 3,
      maximum_items: 10,
      provider_attempts: 1,
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel discloses synthetic-only boundary, exact endpoint, broad payout scope, and limits", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /does not read credentials, contact PayPal, store merchant payout data, or change provider state/);
  assert.match(html, /paypal\.payouts\.batch\.show\.read/);
  assert.match(html, /GET \/v1\/payments\/payouts\/\{id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/payments\/payouts/);
  assert.match(html, /Payout to a list of recipients/);
  assert.match(html, /payout-capable and broader than a read-only grant/);
  assert.match(html, /Merchant permission remains unqualified/);
  assert.match(html, /Only the fixed synthetic batch ID is accepted/);
  assert.match(html, /At most 10 item statuses are summarized/);
  assert.match(html, /I confirm this synthetic-only read-only payout batch review/);
});

test("summary displays aggregate status only and omits recipient and item content", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalPayoutBatchSummary, { result: payoutResponse() }));
  assert.match(html, /Payout batch 01/);
  assert.match(html, /PROCESSING/);
  assert.match(html, /FAILED/);
  assert.match(html, /PENDING/);
  assert.match(html, /SUCCESS/);
  assert.match(html, /Redacted local read receipt/);
  assert.match(html, /External provider contacted/);
  assert.match(html, /Provider writes attempted/);
  assert.match(html, /Recipient identity, per-item transaction IDs, notes, error text, and action links are omitted/);
  assert.doesNotMatch(html, /recipient-one@example\.test|synthetic private payout message|private payout note|SYNTHETIC-TXN-001|email_message|transaction_id/);
});

test("request posts only the fixed synthetic ID and explicit consent to the same-origin sub-handler", async () => {
  const calls = [];
  const expected = payoutResponse();
  const result = await panelModule.requestSyntheticPayPalPayoutBatchShow({
    batchID: "SYNTHETIC-PAYOUT-BATCH-001",
    confirmReadOnlyShow: true,
  }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/payouts/batch/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    batch_id: "SYNTHETIC-PAYOUT-BATCH-001",
    confirm_read_only_show: true,
  });
});

test("missing consent, arbitrary IDs, API refusal, and a non-synthetic response fail closed", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(payoutResponse()); };
  await assert.rejects(
    panelModule.requestSyntheticPayPalPayoutBatchShow({ batchID: "SYNTHETIC-PAYOUT-BATCH-001", confirmReadOnlyShow: false }, { fetcher }),
    /Confirm this synthetic-only/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalPayoutBatchShow({ batchID: "REAL-PAYOUT-BATCH-001", confirmReadOnlyShow: true }, { fetcher }),
    /Only the fixed synthetic payout batch/,
  );
  assert.equal(calls, 0);

  await assert.rejects(
    panelModule.requestSyntheticPayPalPayoutBatchShow({ batchID: "SYNTHETIC-PAYOUT-BATCH-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
    }),
    /sensitive owner action could not be verified/,
  );
  const unsafe = payoutResponse();
  unsafe.receipt.external_provider_contacted = true;
  await assert.rejects(
    panelModule.requestSyntheticPayPalPayoutBatchShow({ batchID: "SYNTHETIC-PAYOUT-BATCH-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse(unsafe),
    }),
    /did not match the synthetic read-only contract/,
  );
});
