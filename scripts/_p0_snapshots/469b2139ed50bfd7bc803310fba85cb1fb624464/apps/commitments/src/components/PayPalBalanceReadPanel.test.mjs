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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalBalanceReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function balanceSnapshot() {
  return {
    synthetic_only: true,
    as_of_time: "2026-11-04T12:00:00Z",
    last_refresh_time: "2026-11-04T12:00:00Z",
    permission: {
      operation: "paypal.balance.read",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/balances/read",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    balances: [{
      currency_code: "USD",
      primary: true,
      total_balance: "1250.00",
      available_balance: "1200.00",
      withheld_balance: "50.00",
      account_id: "SYNTHETIC-PRIVATE-ACCOUNT-ID",
    }],
    receipt: {
      receipt_id: "pbr_syntheticreceiptid001",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T12:00:00Z",
      operation: "paypal.balance.read",
      exact_oauth_scope: "https://uri.paypal.com/services/reporting/balances/read",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      result_count: 1,
      maximum_results: 10,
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

test("panel discloses fake-only balance scope and waits for confirmation", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic demo only/);
  assert.match(html, /deterministic local fake/);
  assert.match(html, /does not read credentials or contact PayPal/);
  assert.match(html, /paypal\.balance\.read/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/reporting\/balances\/read/);
  assert.match(html, /At most 10 currency rows/);
  assert.match(html, /I confirm this synthetic-only read-only balance preview/);
  assert.match(html, /disabled/);
  assert.match(html, /does not record payments, issue refunds, capture orders, or change account state/);
});

test("summary displays balances and redacted receipt without account identifiers", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalBalanceSnapshotSummary, { snapshot: balanceSnapshot() }));
  assert.match(html, /Deterministic synthetic balance sample/);
  assert.match(html, /1250\.00/);
  assert.match(html, /1200\.00/);
  assert.match(html, /50\.00/);
  assert.match(html, /Redacted balance receipt/);
  assert.match(html, /not qualified/);
  assert.match(html, /Response-only; not durably stored/);
  assert.doesNotMatch(html, /SYNTHETIC-PRIVATE-ACCOUNT-ID|account_id/);
});

test("read request sends only the optional currency filter and explicit confirmation", async () => {
  const calls = [];
  const snapshot = balanceSnapshot();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(snapshot);
  };
  const response = await panelModule.requestSyntheticPayPalBalanceRead({ currencyCode: "usd", confirmReadOnlyRead: true }, { fetcher });
  assert.deepEqual(response, snapshot);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/balances/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), { currency_code: "USD", confirm_read_only_read: true });
});

test("absent consent and malformed currency stop before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(balanceSnapshot()); };
  await assert.rejects(panelModule.requestSyntheticPayPalBalanceRead({ confirmReadOnlyRead: false }, { fetcher }), /Confirm the synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalBalanceRead({ currencyCode: "US1", confirmReadOnlyRead: true }, { fetcher }), /three-letter currency/);
  assert.equal(calls, 0);
});

test("protected API errors are surfaced without fake results", async () => {
  const fetcher = async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409);
  await assert.rejects(panelModule.requestSyntheticPayPalBalanceRead({ confirmReadOnlyRead: true }, { fetcher }), /sensitive owner action could not be verified/);
});
