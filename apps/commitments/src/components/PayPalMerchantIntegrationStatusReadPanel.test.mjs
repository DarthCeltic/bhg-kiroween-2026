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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalMerchantIntegrationStatusReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function sellerStatusResult() {
  return {
    state: "synthetic_fixture",
    synthetic_only: true,
    disclosure: "Synthetic fixture only. The Partner Referrals v1 seller-status API is deprecated and partner-only. Its response can contain seller identity, API credentials, OAuth tokens, scopes, and action links; this projection omits those fields. Status values do not establish seller eligibility. No provider account was contacted.",
    permission: {
      operation: "paypal.partner_referrals.merchant_status.read",
      provider_operation: "GET /v1/customer/partners/{partner_id}/merchant-integrations/{merchant_id}",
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
    seller: {
      partner_alias: "SYNTHETIC-PARTNER-001",
      seller_alias: "SYNTHETIC-SELLER-001",
      payments_receivable: true,
      primary_email_confirmed: true,
      product_count: 2,
      active_product_count: 1,
      product_capability_count: 2,
      granted_permission_count: 1,
      api_credential_method_count: 2,
      oauth_integration_count: 1,
      active_oauth_integration_count: 1,
      oauth_scope_count: 2,
      capability_count: 2,
      active_capability_count: 1,
      limitation_count: 1,
    },
    receipt: {
      receipt_id: "pmsr_0123456789abcdef01234567",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-06T12:00:00Z",
      operation: "paypal.partner_referrals.merchant_status.read",
      provider_operation: "GET /v1/customer/partners/{partner_id}/merchant-integrations/{merchant_id}",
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

test("panel discloses deprecated endpoint, broad scope, redaction, and owner confirmations", () => {
  let calls = 0;
  const oldFetch = globalThis.fetch;
  globalThis.fetch = async () => {
    calls++;
    return jsonResponse(sellerStatusResult());
  };
  try {
    const html = renderToStaticMarkup(React.createElement(panelModule.default));
    assert.match(html, /Synthetic fixture only/);
    assert.match(html, /deprecated and partner-only/);
    assert.match(html, /GET \/v1\/customer\/partners\/\{partner_id\}\/merchant-integrations\/\{merchant_id\}/);
    assert.match(html, /https:\/\/uri\.paypal\.com\/services\/customer\/partner/);
    assert.match(html, /Manage seller resources/);
    assert.match(html, /broad seller management/);
    assert.match(html, /write-capable/);
    assert.match(html, /API credentials, OAuth tokens, and seller contact data/);
    assert.match(html, /Provider permission remains/);
    assert.match(html, /not_qualified/);
    assert.match(html, /I confirm one local synthetic seller-status read/);
    assert.match(html, /I acknowledge the exact Manage seller resources scope is broad and write-capable/);
    assert.match(html, /disabled/);
    assert.equal(calls, 0, "rendering the panel must not make a request");
  } finally {
    globalThis.fetch = oldFetch;
  }
});

test("summary renders only aliases, status booleans, counts, and local receipt", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalMerchantIntegrationStatusSummary, {
    result: sellerStatusResult(),
  }));
  assert.match(html, /Redacted seller status/);
  assert.match(html, /SYNTHETIC-PARTNER-001/);
  assert.match(html, /SYNTHETIC-SELLER-001/);
  assert.match(html, /Credential methods present \(values omitted\)/);
  assert.match(html, /OAuth scope entries \(values omitted\)/);
  assert.match(html, /pmsr_0123456789abcdef01234567/);
  assert.match(html, /Provider permission/);
  assert.match(html, /Provider contacted/);
  assert.match(html, /Provider writes attempted/);
  assert.doesNotMatch(html, /Synthetic Seller LLC|seller@example\.invalid|SYNTHETIC-TRACKING|ACCESS-TOKEN|REFRESH-TOKEN|api_password|download_link|APPLE_PAY|EXPRESS_CHECKOUT/);
});

test("request requires both consents and sends only the fixed synthetic operation confirmation", async () => {
  const calls = [];
  const result = sellerStatusResult();
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(result);
  };
  const valid = { confirmSyntheticRead: true, acknowledgeManageScope: true };

  await assert.rejects(panelModule.requestSyntheticPayPalMerchantIntegrationStatus({
    ...valid, confirmSyntheticRead: false,
  }, { fetcher }), /Confirm this one synthetic seller-status read/);
  await assert.rejects(panelModule.requestSyntheticPayPalMerchantIntegrationStatus({
    ...valid, acknowledgeManageScope: false,
  }, { fetcher }), /Acknowledge the broad Manage seller resources scope/);
  await assert.rejects(panelModule.requestSyntheticPayPalMerchantIntegrationStatus({
    ...valid, merchantID: "real-merchant",
  }, { fetcher }), /Only the two exact seller-status confirmations/);
  assert.equal(calls.length, 0);

  const response = await panelModule.requestSyntheticPayPalMerchantIntegrationStatus(valid, { fetcher });
  assert.deepEqual(response, result);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/merchant-integrations/show-status");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    confirm_synthetic_read: true,
    acknowledge_manage_seller_scope: true,
  });
});

test("response validator rejects extra fields and any changed authority or status", () => {
  const valid = sellerStatusResult();
  assert.equal(panelModule.isSyntheticPayPalMerchantIntegrationStatusResult(valid), true);

  const leaked = structuredClone(valid);
  leaked.seller.access_token = "should not be accepted";
  assert.equal(panelModule.isSyntheticPayPalMerchantIntegrationStatusResult(leaked), false);

  const qualified = structuredClone(valid);
  qualified.permission.provider_permission_state = "qualified";
  assert.equal(panelModule.isSyntheticPayPalMerchantIntegrationStatusResult(qualified), false);

  const wrongScope = structuredClone(valid);
  wrongScope.permission.exact_oauth_scope = "another-scope";
  assert.equal(panelModule.isSyntheticPayPalMerchantIntegrationStatusResult(wrongScope), false);

  const wrongVersion = structuredClone(valid);
  wrongVersion.permission.api_version_status = "current";
  assert.equal(panelModule.isSyntheticPayPalMerchantIntegrationStatusResult(wrongVersion), false);

  const impossibleCount = structuredClone(valid);
  impossibleCount.seller.active_product_count = 9;
  assert.equal(panelModule.isSyntheticPayPalMerchantIntegrationStatusResult(impossibleCount), false);
});

test("failed or malformed read is UNKNOWN and does not retry automatically", async () => {
  let calls = 0;
  const fetcher = async () => {
    calls++;
    return jsonResponse({ error: "owner boundary unavailable" }, 503);
  };
  const input = { confirmSyntheticRead: true, acknowledgeManageScope: true };
  const outcome = await panelModule.loadSyntheticPayPalMerchantIntegrationStatus(input, { fetcher });
  assert.equal(outcome.kind, "unknown");
  assert.match(outcome.message, /UNKNOWN/);
  assert.equal(calls, 1, "one explicit helper call must make at most one request");

  const malformed = await panelModule.loadSyntheticPayPalMerchantIntegrationStatus(input, {
    fetcher: async () => new Response("not-json", { status: 200 }),
  });
  assert.equal(malformed.kind, "unknown");
  assert.match(malformed.message, /UNKNOWN/);
});

test("a second read requires a separate caller action", async () => {
  let calls = 0;
  const fetcher = async () => {
    calls++;
    return jsonResponse({ error: "temporary failure" }, 503);
  };
  const input = { confirmSyntheticRead: true, acknowledgeManageScope: true };
  await panelModule.loadSyntheticPayPalMerchantIntegrationStatus(input, { fetcher });
  assert.equal(calls, 1);
  // The helper never retries; another network request occurs only after another explicit caller invocation.
  await panelModule.loadSyntheticPayPalMerchantIntegrationStatus(input, { fetcher });
  assert.equal(calls, 2);
});
