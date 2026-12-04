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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalPartnerProfileReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function profileResponse() {
  return {
    state: "synthetic_fixture",
    synthetic_only: true,
    disclosure: panelModule.PAYPAL_PARTNER_PROFILE_READ_DISCLOSURE,
    permission: {
      operation: "paypal.partner_referrals.partner_profile.read",
      provider_operation: "GET /v1/customer/partners/{id}",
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
    profile: {
      reference_alias: "BHG-SYNTHETIC-PARTNER-PROFILE-001",
      receives_credential: true,
      product_selection_present: true,
      logo_url_present: true,
      notification_url_present: true,
      display_name_present: true,
      integration_preference_count: 1,
      credential_type_entry_count: 1,
      permission_entry_count: 1,
      region_preference_count: 1,
      product_preference_count: 1,
      return_message_count: 1,
      agreement_type_count: 1,
    },
    receipt: {
      receipt_id: "pppf_0123456789abcdef01234567",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-06T14:00:00Z",
      operation: "paypal.partner_referrals.partner_profile.read",
      provider_operation: "GET /v1/customer/partners/{id}",
      exact_oauth_scope: "https://uri.paypal.com/services/customer/partner",
      reference_alias: "BHG-SYNTHETIC-PARTNER-PROFILE-001",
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

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

test("SSR explains deprecated broad scope and exact confirmations without issuing a request", () => {
  const originalFetch = globalThis.fetch;
  let calls = 0;
  globalThis.fetch = async () => { calls += 1; return jsonResponse(profileResponse()); };
  try {
    const html = renderToStaticMarkup(React.createElement(panelModule.default));
    assert.match(html, /GET \/v1\/customer\/partners\/\{id\}/);
    assert.match(html, /https:\/\/uri\.paypal\.com\/services\/customer\/partner/);
    assert.match(html, /Manage seller resources/);
    assert.match(html, /broad and write-capable even though this local operation is a GET/);
    assert.match(html, /deprecated and partner-only/);
    assert.match(html, /I confirm one local synthetic partner-profile read/);
    assert.match(html, /I acknowledge the broad, write-capable Manage seller resources scope/);
    assert.match(html, /Provider permission remains <strong>not_qualified<\/strong>/);
    assert.match(html, /no provider was contacted/);
    assert.match(html, /disabled/);
    assert.equal(calls, 0);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("summary displays bounded counters and receipt, never sensitive profile values", () => {
  const result = profileResponse();
  result.private_value = "PRIVATE-REAL-PARTNER-ID";
  result.profile.display_name = "Private partner display name";
  result.profile.logo_url = "https://example.test/private/logo";
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalPartnerProfileReadSummary, { result }));
  assert.match(html, /Redacted profile summary/);
  assert.match(html, /Credential type entries \(values omitted\)/);
  assert.match(html, /Agreement types \(names omitted\)/);
  assert.match(html, /Local synthetic receipt/);
  assert.match(html, /pppf_0123456789abcdef01234567/);
  assert.match(html, /not_qualified/);
  assert.match(html, /Provider contacted<\/dt><dd>No/);
  assert.match(html, /Provider writes attempted<\/dt><dd>No/);
  assert.doesNotMatch(html, /PRIVATE-REAL-PARTNER-ID|Private partner display name|example\.test\/private/);
});

test("request sends only the two explicit confirmations to the local subhandler", async () => {
  const calls = [];
  const expected = profileResponse();
  const result = await panelModule.requestSyntheticPayPalPartnerProfileRead({
    confirmSyntheticRead: true,
    acknowledgeManageScope: true,
  }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/partner-profile/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    confirm_synthetic_read: true,
    acknowledge_manage_seller_scope: true,
  });
  assert.doesNotMatch(calls[0].init.body, /partner_id|credential|paypal\.com\/v1/);
});

test("missing, extra, or false confirmations prevent requests", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(profileResponse()); };
  await assert.rejects(panelModule.requestSyntheticPayPalPartnerProfileRead({
    confirmSyntheticRead: false, acknowledgeManageScope: true,
  }, { fetcher }), /Confirm one synthetic partner-profile read/);
  await assert.rejects(panelModule.requestSyntheticPayPalPartnerProfileRead({
    confirmSyntheticRead: true, acknowledgeManageScope: false,
  }, { fetcher }), /Acknowledge the broad Manage seller resources scope/);
  await assert.rejects(panelModule.requestSyntheticPayPalPartnerProfileRead({
    confirmSyntheticRead: true, acknowledgeManageScope: true, partnerID: "real",
  }, { fetcher }), /Only the two exact/);
  assert.equal(calls, 0);
});

test("UNKNOWN response is redacted and is never automatically retried", async () => {
  let calls = 0;
  const outcome = await panelModule.loadSyntheticPayPalPartnerProfileRead({
    confirmSyntheticRead: true, acknowledgeManageScope: true,
  }, {
    fetcher: async () => {
      calls += 1;
      return jsonResponse({ state: "UNKNOWN", error: "private upstream response REAL-PARTNER-ID" }, 503);
    },
  });
  assert.equal(outcome.kind, "unknown");
  assert.match(outcome.message, /HTTP 503/);
  assert.doesNotMatch(outcome.message, /private upstream|REAL-PARTNER-ID/);
  await Promise.resolve();
  assert.equal(calls, 1);
});

test("expanded, mismatched, and malformed results fail closed", async () => {
  const input = { confirmSyntheticRead: true, acknowledgeManageScope: true };
  const expanded = profileResponse();
  expanded.profile.display_name = "must not be accepted";
  assert.equal(panelModule.isSyntheticPayPalPartnerProfileReadResult(expanded), false);
  const wrongScope = profileResponse();
  wrongScope.permission.exact_oauth_scope = "https://uri.paypal.com/services/customer/partner-referrals/readwrite";
  assert.equal(panelModule.isSyntheticPayPalPartnerProfileReadResult(wrongScope), false);
  const wrongAlias = profileResponse();
  wrongAlias.profile.reference_alias = "REAL-PARTNER-ACCOUNT-NUMBER";
  assert.equal(panelModule.isSyntheticPayPalPartnerProfileReadResult(wrongAlias), false);
  const excessive = profileResponse();
  excessive.profile.permission_entry_count = 1025;
  assert.equal(panelModule.isSyntheticPayPalPartnerProfileReadResult(excessive), false);
  const inconsistentCounts = profileResponse();
  inconsistentCounts.profile.credential_type_entry_count = 2;
  assert.equal(panelModule.isSyntheticPayPalPartnerProfileReadResult(inconsistentCounts), false);
  await assert.rejects(panelModule.requestSyntheticPayPalPartnerProfileRead(input, {
    fetcher: async () => jsonResponse(expanded),
  }), /UNKNOWN/);
  await assert.rejects(panelModule.requestSyntheticPayPalPartnerProfileRead(input, {
    fetcher: async () => new Response("not-json"),
  }), /malformed; current state is UNKNOWN/);
  await assert.rejects(panelModule.requestSyntheticPayPalPartnerProfileRead(input, {
    fetcher: async () => { throw new Error("private endpoint and account detail"); },
  }), (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private endpoint|account detail/.test(error.message));
});
