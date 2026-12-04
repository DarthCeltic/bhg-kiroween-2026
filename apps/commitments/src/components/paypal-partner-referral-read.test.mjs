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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalPartnerReferralReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function referralResponse() {
  return {
    state: "synthetic_fixture",
    synthetic_only: true,
    disclosure: panelModule.PAYPAL_PARTNER_REFERRAL_DISCLOSURE,
    permission: {
      operation: "paypal.partner_referrals.show.read",
      provider_operation: "GET /v2/customer/partner-referrals/{partner_referral_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/customer/partner-referrals/readwrite",
      operation_access: "read_only",
      scope_access: "readwrite",
      scope_write_capable: true,
      scope_description: "PayPal requires a scope named readwrite for this GET; this local operation makes one read only and never uses write methods.",
      owner_confirmed: true,
      scope_acknowledged: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    referral: {
      reference_alias: "BHG-SYNTHETIC-PARTNER-REFERRAL-0001",
      referral_data_present: true,
      business_entity_present: true,
      individual_owner_record_count: 1,
      business_name_record_count: 1,
      contact_record_count: 2,
      address_record_count: 1,
      phone_record_count: 1,
      document_record_count: 1,
      financial_instrument_record_count: 1,
      operation_record_count: 1,
      product_record_count: 1,
      capability_record_count: 1,
      legal_consent_record_count: 1,
      link_count: 3,
    },
    receipt: {
      receipt_id: "pppr_0123456789abcdef01234567",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-06T13:15:00Z",
      operation: "paypal.partner_referrals.show.read",
      provider_operation: "GET /v2/customer/partner-referrals/{partner_referral_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/customer/partner-referrals/readwrite",
      reference_alias: "BHG-SYNTHETIC-PARTNER-REFERRAL-0001",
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

test("SSR explains the write-capable scope and renders two independent confirmations without calling the API", () => {
  const originalFetch = globalThis.fetch;
  let calls = 0;
  globalThis.fetch = async () => { calls += 1; return jsonResponse(referralResponse()); };
  try {
    const html = renderToStaticMarkup(React.createElement(panelModule.default));
    assert.match(html, /GET \/v2\/customer\/partner-referrals\/\{partner_referral_id\}/);
    assert.match(html, /https:\/\/uri\.paypal\.com\/services\/customer\/partner-referrals\/readwrite/);
    assert.match(html, /write-capable even though this operation is a GET/);
    assert.match(html, /I confirm one local synthetic Partner Referral read/);
    assert.match(html, /I acknowledge the exact OAuth scope is readwrite and is write-capable/);
    assert.match(html, /Provider permission remains <strong>not_qualified<\/strong>/);
    assert.match(html, /no provider was contacted/);
    assert.match(html, /disabled/);
    assert.equal(calls, 0);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("summary renders only redacted counts plus the local synthetic receipt", () => {
  const result = referralResponse();
  result.referral.reference_alias = "PRIVATE-REAL-REFERRAL-ID";
  result.personal_data = { email: "private@example.test", account: "PRIVATE-ACCOUNT-ID" };
  result.referral.documents = ["https://example.test/private-document"];
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalPartnerReferralReadSummary, { result }));
  assert.match(html, /Redacted record counts/);
  assert.match(html, /Owner records/);
  assert.match(html, />2<\/dd>/);
  assert.match(html, /Provider links/);
  assert.match(html, /Local synthetic receipt/);
  assert.match(html, /pppr_0123456789abcdef01234567/);
  assert.match(html, /not_qualified/);
  assert.match(html, /Provider contacted<\/dt><dd>No/);
  assert.match(html, /Provider writes attempted<\/dt><dd>No/);
  assert.doesNotMatch(html, /PRIVATE-REAL-REFERRAL-ID|private@example\.test|PRIVATE-ACCOUNT-ID|private-document|BHG-SYNTHETIC-PARTNER-REFERRAL/);
});

test("request sends only the exact local read and write-capable scope acknowledgment", async () => {
  const calls = [];
  const expected = referralResponse();
  const result = await panelModule.requestSyntheticPayPalPartnerReferralShow({
    confirmSyntheticRead: true,
    acknowledgeReadwriteScope: true,
  }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/partner-referrals/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    confirm_read_only_show: true,
    acknowledge_readwrite_scope: true,
  });
  assert.doesNotMatch(calls[0].init.body, /partner_referral_id|credential|paypal\.com\/v2/);
});

test("missing either explicit confirmation prevents a request", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(referralResponse()); };
  await assert.rejects(panelModule.requestSyntheticPayPalPartnerReferralShow({
    confirmSyntheticRead: false,
    acknowledgeReadwriteScope: true,
  }, { fetcher }), /Confirm this one synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalPartnerReferralShow({
    confirmSyntheticRead: true,
    acknowledgeReadwriteScope: false,
  }, { fetcher }), /Acknowledge the write-capable readwrite scope/);
  assert.equal(calls, 0);
});

test("UNKNOWN failures do not leak server text and do not auto-retry", async () => {
  let calls = 0;
  const outcome = await panelModule.loadSyntheticPayPalPartnerReferralShow({
    confirmSyntheticRead: true,
    acknowledgeReadwriteScope: true,
  }, {
    fetcher: async () => { calls += 1; return jsonResponse({ state: "UNKNOWN", error: "private provider response and account identifiers" }, 503); },
  });
  assert.equal(outcome.kind, "unknown");
  assert.match(outcome.message, /HTTP 503/);
  assert.doesNotMatch(outcome.message, /private provider response|account identifiers/);
  await Promise.resolve();
  assert.equal(calls, 1);
});

test("malformed and expanded responses fail closed", async () => {
  const input = { confirmSyntheticRead: true, acknowledgeReadwriteScope: true };
  const invalid = referralResponse();
  invalid.referral.owner_names = ["must not enter UI"];
  assert.equal(panelModule.isSyntheticPayPalPartnerReferralShowResponse(invalid), false);
  await assert.rejects(panelModule.requestSyntheticPayPalPartnerReferralShow(input, {
    fetcher: async () => jsonResponse(invalid),
  }), /UNKNOWN/);
  await assert.rejects(panelModule.requestSyntheticPayPalPartnerReferralShow(input, {
    fetcher: async () => new Response("not-json"),
  }), /malformed; current state is UNKNOWN/);
  await assert.rejects(panelModule.requestSyntheticPayPalPartnerReferralShow(input, {
    fetcher: async () => { throw new Error("private endpoint and account detail"); },
  }), (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private endpoint|account detail/.test(error.message));
});
