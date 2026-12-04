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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalMerchantTrackingLookupPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function lookupResult() {
  return {
    state: "synthetic_fixture",
    synthetic_only: true,
    disclosure: "Synthetic fixture only. The Partner Referrals v1 seller-tracking list is deprecated and partner-only. It can return merchant IDs, tracking IDs, and HATEOAS links; this result hides those values. No provider account was contacted and no live seller status or eligibility is established.",
    permission: {
      operation: "paypal.partner_referrals.merchant_tracking.find",
      provider_operation: "GET /v1/customer/partners/{partner_id}/merchant-integrations?tracking_id={tracking_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/customer/partner",
      scope_name: "Manage seller resources",
      operation_access: "read_only",
      scope_capability: "broad_seller_management",
      scope_write_capable: true,
      api_version_status: "deprecated_partner_only",
      owner_confirmed: true,
      broad_scope_acknowledged: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    sellers: {
      partner_alias: "SYNTHETIC-PARTNER-001",
      tracking_alias: "SYNTHETIC-TRACKING-001",
      match_count: 1,
      match_state: "matched",
    },
    receipt: {
      receipt_id: "pmtf_0123456789abcdef01234567",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-06T14:00:00Z",
      operation: "paypal.partner_referrals.merchant_tracking.find",
      provider_operation: "GET /v1/customer/partners/{partner_id}/merchant-integrations?tracking_id={tracking_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/customer/partner",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      provider: "deterministic_synthetic_fake",
      synthetic_only: true,
      read_only: true,
      scope_write_capable: true,
      external_provider_contacted: false,
      provider_writes_attempted: false,
    },
  };
}

test("panel renders the exact deprecated endpoint, broad scope, and two disabled confirmations", () => {
  let calls = 0;
  const oldFetch = globalThis.fetch;
  globalThis.fetch = async () => {
    calls++;
    return jsonResponse(lookupResult());
  };
  try {
    const html = renderToStaticMarkup(React.createElement(panelModule.default));
    assert.match(html, /Synthetic fixture only/);
    assert.match(html, /deprecated and partner-only/);
    assert.match(html, /GET \/v1\/customer\/partners\/\{partner_id\}\/merchant-integrations\?tracking_id=\{tracking_id\}/);
    assert.match(html, /https:\/\/uri\.paypal\.com\/services\/customer\/partner/);
    assert.match(html, /Manage seller resources/);
    assert.match(html, /broad seller management scope/);
    assert.match(html, /write-capable/);
    assert.match(html, /merchant IDs, tracking IDs, and HATEOAS links/);
    assert.match(html, /Provider permission remains/);
    assert.match(html, /not_qualified/);
    assert.match(html, /I confirm one local synthetic seller tracking lookup/);
    assert.match(html, /I acknowledge the exact Manage seller resources scope is broad and write-capable/);
    assert.match(html, /disabled/);
    assert.equal(calls, 0, "render must not issue a request");
  } finally {
    globalThis.fetch = oldFetch;
  }
});

test("summary contains only fixed aliases, count, status, and local receipt", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalMerchantTrackingLookupSummary, {
    result: lookupResult(),
  }));
  assert.match(html, /Redacted seller lookup/);
  assert.match(html, /SYNTHETIC-PARTNER-001/);
  assert.match(html, /SYNTHETIC-TRACKING-001/);
  assert.match(html, /One synthetic seller reference matched/);
  assert.match(html, /pmtf_0123456789abcdef01234567/);
  assert.match(html, /Provider permission/);
  assert.match(html, /Provider contacted/);
  assert.match(html, /Provider writes attempted/);
  assert.doesNotMatch(html, /SYNTHETIC-MERCHANT-ID|BHG-SELLER-TRACKING|api-m\.sandbox|HATEOAS|href=|tracking_id=/);
});

test("request accepts only both confirmations and sends no account or query IDs", async () => {
  const calls = [];
  const valid = { confirmSyntheticRead: true, acknowledgeManageScope: true };
  const fetcher = async (path, init = {}) => {
    calls.push({ path: String(path), init });
    return jsonResponse(lookupResult());
  };

  await assert.rejects(panelModule.requestSyntheticPayPalMerchantTrackingLookup({
    ...valid, confirmSyntheticRead: false,
  }, { fetcher }), /Confirm this one synthetic seller tracking lookup/);
  await assert.rejects(panelModule.requestSyntheticPayPalMerchantTrackingLookup({
    ...valid, acknowledgeManageScope: false,
  }, { fetcher }), /Acknowledge the broad Manage seller resources scope/);
  await assert.rejects(panelModule.requestSyntheticPayPalMerchantTrackingLookup({
    ...valid, trackingID: "REAL-TRACKING",
  }, { fetcher }), /Only the two exact seller tracking confirmations/);
  assert.equal(calls.length, 0);

  const result = await panelModule.requestSyntheticPayPalMerchantTrackingLookup(valid, { fetcher });
  assert.deepEqual(result, lookupResult());
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/merchant-integrations/find-seller");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    confirm_synthetic_read: true,
    acknowledge_manage_seller_scope: true,
  });
});

test("response validator rejects authority drift, extra data, and inconsistent matches", () => {
  const valid = lookupResult();
  assert.equal(panelModule.isSyntheticPayPalMerchantTrackingLookupResult(valid), true);

  const leaked = structuredClone(valid);
  leaked.sellers.merchant_id = "provider ID";
  assert.equal(panelModule.isSyntheticPayPalMerchantTrackingLookupResult(leaked), false);

  const qualified = structuredClone(valid);
  qualified.permission.provider_permission_state = "qualified";
  assert.equal(panelModule.isSyntheticPayPalMerchantTrackingLookupResult(qualified), false);

  const mismatch = structuredClone(valid);
  mismatch.sellers.match_count = 2;
  assert.equal(panelModule.isSyntheticPayPalMerchantTrackingLookupResult(mismatch), false);

  const wrongScope = structuredClone(valid);
  wrongScope.permission.exact_oauth_scope = "different";
  assert.equal(panelModule.isSyntheticPayPalMerchantTrackingLookupResult(wrongScope), false);
});

test("errors return UNKNOWN without automatic retry", async () => {
  let calls = 0;
  const input = { confirmSyntheticRead: true, acknowledgeManageScope: true };
  const outcome = await panelModule.loadSyntheticPayPalMerchantTrackingLookup(input, {
    fetcher: async () => {
      calls++;
      return jsonResponse({ error: "owner verification unavailable" }, 503);
    },
  });
  assert.equal(outcome.kind, "unknown");
  assert.match(outcome.message, /UNKNOWN/);
  assert.equal(calls, 1);

  const malformed = await panelModule.loadSyntheticPayPalMerchantTrackingLookup(input, {
    fetcher: async () => new Response("not-json", { status: 200 }),
  });
  assert.equal(malformed.kind, "unknown");
  assert.match(malformed.message, /UNKNOWN/);
});

test("a second lookup happens only after another explicit caller invocation", async () => {
  let calls = 0;
  const input = { confirmSyntheticRead: true, acknowledgeManageScope: true };
  const fetcher = async () => {
    calls++;
    return jsonResponse({ error: "temporary" }, 503);
  };
  await panelModule.loadSyntheticPayPalMerchantTrackingLookup(input, { fetcher });
  assert.equal(calls, 1);
  await panelModule.loadSyntheticPayPalMerchantTrackingLookup(input, { fetcher });
  assert.equal(calls, 2);
});
