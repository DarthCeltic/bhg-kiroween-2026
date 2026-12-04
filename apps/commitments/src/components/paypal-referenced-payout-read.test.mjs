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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalReferencedPayoutReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function referencedPayoutResponse() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.referenced_payouts.item.show.read",
      provider_operation: "GET /v1/payments/referenced-payouts-items/{payouts_item_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/referenced-payouts-items/read",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    item: {
      payout_item_id: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001",
      status: "COMPLETED",
      reference_type: "TRANSACTION_ID",
      reference_fingerprint: "0123456789abcdef",
      amount: { currency: "USD", value: "42.50" },
      time_created: "2026-11-01T14:59:00Z",
      time_last_updated: "2026-11-01T15:00:00Z",
    },
    receipt: {
      receipt_id: "pprp_0123456789abcdef01234567",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-06T13:15:00Z",
      operation: "paypal.referenced_payouts.item.show.read",
      provider_operation: "GET /v1/payments/referenced-payouts-items/{payouts_item_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/referenced-payouts-items/read",
      payout_item_id: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001",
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

test("panel discloses synthetic-only, unverified live scope mapping, and no release action", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic \/ read only/);
  assert.match(html, /does not read credentials, contact PayPal, retain merchant payout data, release held funds, or change provider state/);
  assert.match(html, /paypal\.referenced_payouts\.item\.show\.read/);
  assert.match(html, /GET \/v1\/payments\/referenced-payouts-items\/\{payouts_item_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/payments\/referenced-payouts-items\/read/);
  assert.match(html, /older Referenced Payouts API reference currently redirects, so live endpoint availability and endpoint-to-scope mapping remain unverified/);
  assert.match(html, /connected-account permission, which remains unqualified/);
  assert.match(html, /I confirm reading this exact synthetic referenced payout once/);
  assert.match(html, /I acknowledge the referenced-payout read scope for this read/);
  assert.doesNotMatch(html, /Release|Create payout|Send payout/);
});

test("summary renders only redacted allowlisted detail and local receipt", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalReferencedPayoutSummary, { result: referencedPayoutResponse() }));
  assert.match(html, /COMPLETED/);
  assert.match(html, /42\.50/);
  assert.match(html, /Reference fingerprint/);
  assert.match(html, /Redacted local read receipt/);
  assert.match(html, /Provider permission/);
  assert.doesNotMatch(html, /private@example\.test|private-transaction-id|payee_email|source_transaction_id/);
});

test("request binds exact fixed item and per-read consent to same-origin no-store POST", async () => {
  const calls = [];
  const expected = referencedPayoutResponse();
  const result = await panelModule.requestSyntheticPayPalReferencedPayoutShow({
    payoutItemID: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001", confirmExactRead: true, acknowledgeReadScope: true,
  }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/referenced-payouts/item/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    payout_item_id: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001",
    confirm_exact_read: true,
    acknowledge_read_scope: true,
  });
});

test("missing consent, arbitrary IDs, denial, malformed response, and contradictory evidence fail closed", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(referencedPayoutResponse()); };
  await assert.rejects(
    panelModule.requestSyntheticPayPalReferencedPayoutShow({ payoutItemID: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001", confirmExactRead: false, acknowledgeReadScope: true }, { fetcher }),
    /Confirm this exact synthetic/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalReferencedPayoutShow({ payoutItemID: "REAL-PAYOUT-ID", confirmExactRead: true, acknowledgeReadScope: true }, { fetcher }),
    /exact fixed synthetic/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalReferencedPayoutShow({ payoutItemID: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001", confirmExactRead: true, acknowledgeReadScope: false }, { fetcher }),
    /Acknowledge the referenced-payout read scope/,
  );
  assert.equal(calls, 0);

  await assert.rejects(
    panelModule.requestSyntheticPayPalReferencedPayoutShow({ payoutItemID: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001", confirmExactRead: true, acknowledgeReadScope: true }, {
      fetcher: async () => jsonResponse({ error: "private owner verification detail" }, 403),
    }),
    /HTTP 403; current state is UNKNOWN/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalReferencedPayoutShow({ payoutItemID: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001", confirmExactRead: true, acknowledgeReadScope: true }, {
      fetcher: async () => new Response("not-json", { status: 200 }),
    }),
    /malformed; current state is UNKNOWN/,
  );
  const contradictory = referencedPayoutResponse();
  contradictory.receipt.provider_writes_attempted = true;
  await assert.rejects(
    panelModule.requestSyntheticPayPalReferencedPayoutShow({ payoutItemID: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001", confirmExactRead: true, acknowledgeReadScope: true }, {
      fetcher: async () => jsonResponse(contradictory),
    }),
    /did not match the exact synthetic referenced-payout contract/,
  );
  const extraField = referencedPayoutResponse();
  extraField.item.source_transaction_id = "must-not-render";
  await assert.rejects(
    panelModule.requestSyntheticPayPalReferencedPayoutShow({ payoutItemID: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001", confirmExactRead: true, acknowledgeReadScope: true }, {
      fetcher: async () => jsonResponse(extraField),
    }),
    /did not match the exact synthetic referenced-payout contract/,
  );
});

test("overlapping reads discard stale success and current failures remain UNKNOWN", async () => {
  let resolveOld;
  const oldResponse = new Promise((resolve) => { resolveOld = resolve; });
  const sequence = panelModule.createPayPalReferencedPayoutReadSequence();
  const input = { payoutItemID: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001", confirmExactRead: true, acknowledgeReadScope: true };
  const oldRead = panelModule.loadLatestPayPalReferencedPayoutRead(sequence, input, { fetcher: async () => oldResponse });
  const currentRead = panelModule.loadLatestPayPalReferencedPayoutRead(sequence, input, { fetcher: async () => jsonResponse(referencedPayoutResponse()) });
  assert.equal((await currentRead)?.kind, "ready");
  resolveOld(jsonResponse(referencedPayoutResponse()));
  assert.equal(await oldRead, null);

  let rejectOld;
  const oldFailureResponse = new Promise((_, reject) => { rejectOld = reject; });
  const staleFailure = panelModule.loadLatestPayPalReferencedPayoutRead(sequence, input, { fetcher: async () => oldFailureResponse });
  const recoveredRead = panelModule.loadLatestPayPalReferencedPayoutRead(sequence, input, { fetcher: async () => jsonResponse(referencedPayoutResponse()) });
  assert.equal((await recoveredRead)?.kind, "ready");
  rejectOld(new Error("stale denial"));
  assert.equal(await staleFailure, null);

  const failed = await panelModule.loadLatestPayPalReferencedPayoutRead(sequence, input, {
    fetcher: async () => jsonResponse({ error: "denied" }, 409),
  });
  assert.equal(failed?.kind, "unknown");
  assert.match(failed?.message ?? "", /UNKNOWN/);
});
