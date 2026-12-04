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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalPaymentExperienceProfileDetailReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function result() {
  return {
    state: "synthetic_fixture",
    synthetic_only: true,
    disclosure: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_DISCLOSURE,
    permission: {
      operation: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_OPERATION,
      provider_operation: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_PROVIDER_OPERATION,
      exact_oauth_scope: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_SCOPE,
      operation_access: "read_only",
      scope_write_capable: true,
      scope_description: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_SCOPE_DESCRIPTION,
      owner_confirmed: true,
      scope_acknowledged: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    profile: {
      profile_id: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_ID,
      temporary: false,
      landing_page_type: "login",
      payment_action: "commit",
      shipping_address_mode: "display",
      address_override_mode: "request-address",
      locale_code: "US",
    },
    receipt: {
      receipt_id: `ppepd_${"a".repeat(24)}`,
      receipt_sha256: "b".repeat(64),
      created_at: "2026-11-06T12:30:00Z",
      operation: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_OPERATION,
      provider_operation: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_PROVIDER_OPERATION,
      exact_oauth_scope: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_SCOPE,
      profile_id: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_ID,
      query_sha256: "c".repeat(64),
      result_sha256: "d".repeat(64),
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

test("panel presents fixed synthetic detail, exact scope warning, separate confirmations, and no initial provider state", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Inspect a checkout profile/);
  assert.match(html, /BHG-SYNTH-PROFILE-0001/);
  assert.match(html, /GET \/v1\/payment-experience\/web-profiles\/\{id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/payments\/payment/);
  assert.match(html, /also used by profile create and update operations/);
  assert.match(html, /I confirm this exact synthetic profile detail/);
  assert.match(html, /I understand the scope also supports profile creation and updates/);
  assert.match(html, /Provider permission: <strong>not qualified<\/strong>/);
  assert.match(html, /disabled=""/);
  assert.doesNotMatch(html, /Private synthetic profile name|private-logo|private-return/);
});

test("summary displays only the redacted settings projection and local receipt", () => {
  const value = result();
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalPaymentExperienceProfileDetailSummary, { result: value }));
  for (const label of ["Landing page", "Payment action", "Shipping address", "Address source", "Locale", "login", "commit", "display", "request-address", "US"]) {
    assert.ok(html.includes(label), `missing ${label}`);
  }
  assert.match(html, /Local receipt ppepd_[a]{24}/);
  assert.match(html, /Provider permission: <strong>not qualified<\/strong>/);
  assert.doesNotMatch(html, /Private synthetic profile name|Private synthetic brand|private-logo|private-return|mutation_links|https:\/\/example\.test/);
});

test("request builder requires both independent confirmations and fixes the exact profile", () => {
  const build = panelModule.buildSyntheticPayPalPaymentExperienceProfileDetailRequest;
  assert.throws(() => build({ confirmReadOnlyShow: false, acknowledgePaymentScope: true }), /Confirm this exact synthetic profile detail/);
  assert.throws(() => build({ confirmReadOnlyShow: true, acknowledgePaymentScope: false }), /Acknowledge that the payments\/payment scope/);
  assert.deepEqual(build({ confirmReadOnlyShow: true, acknowledgePaymentScope: true }), {
    profile_id: "BHG-SYNTH-PROFILE-0001",
    confirm_read_only_show: true,
    acknowledge_payment_scope: true,
  });
});

test("request makes one same-origin, no-store owner-gated local POST with exact body", async () => {
  const calls = [];
  const value = result();
  const loaded = await panelModule.requestSyntheticPayPalPaymentExperienceProfileDetail(
    { confirmReadOnlyShow: true, acknowledgePaymentScope: true },
    { fetcher: async (path, init) => { calls.push({ path, init }); return jsonResponse(value); } },
  );
  assert.deepEqual(loaded, value);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/payment-experience/profiles/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(calls[0].init.headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    profile_id: "BHG-SYNTH-PROFILE-0001",
    confirm_read_only_show: true,
    acknowledge_payment_scope: true,
  });
});

test("response contract rejects wrong profile, authority claims, scope changes, and expanded fields", async () => {
  const invalid = [
    { ...result(), profile: { ...result().profile, profile_id: "other-profile" } },
    { ...result(), permission: { ...result().permission, provider_permission_state: "qualified" } },
    { ...result(), permission: { ...result().permission, scope_write_capable: false } },
    { ...result(), receipt: { ...result().receipt, external_provider_contacted: true } },
    { ...result(), profile: { ...result().profile, brand_name: "unexpected data" } },
    { ...result(), disclosure: "provider connected" },
  ];
  for (const candidate of invalid) {
    assert.equal(panelModule.isSyntheticPayPalPaymentExperienceProfileDetailResult(candidate), false);
    await awaitRequestRejects(candidate);
  }
});

async function awaitRequestRejects(value) {
  await assert.rejects(
    panelModule.requestSyntheticPayPalPaymentExperienceProfileDetail(
      { confirmReadOnlyShow: true, acknowledgePaymentScope: true },
      { fetcher: async () => jsonResponse(value) },
    ),
    /exact synthetic profile-detail contract; current state is UNKNOWN/,
  );
}

test("transport, HTTP denial, malformed JSON, and UNKNOWN are surfaced without automatic retry", async () => {
  let calls = 0;
  const input = { confirmReadOnlyShow: true, acknowledgePaymentScope: true };
  await assert.rejects(panelModule.requestSyntheticPayPalPaymentExperienceProfileDetail(input, {
    fetcher: async () => { calls += 1; throw new Error("private transport details"); },
  }), /could not be reached; current state is UNKNOWN/);
  await assert.rejects(panelModule.requestSyntheticPayPalPaymentExperienceProfileDetail(input, {
    fetcher: async () => { calls += 1; return jsonResponse({ state: "UNKNOWN" }, 503); },
  }), /HTTP 503; current state is UNKNOWN/);
  await assert.rejects(panelModule.requestSyntheticPayPalPaymentExperienceProfileDetail(input, {
    fetcher: async () => { calls += 1; return new Response("not-json"); },
  }), /response was malformed; current state is UNKNOWN/);
  assert.equal(calls, 3, "a failed exact POST is never repeated automatically");
});
