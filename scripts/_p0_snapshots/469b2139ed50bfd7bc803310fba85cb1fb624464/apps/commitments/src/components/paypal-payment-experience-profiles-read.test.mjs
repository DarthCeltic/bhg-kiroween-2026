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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalPaymentExperienceProfilesReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function permission() {
  return {
    operation: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_OPERATION,
    provider_operation: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_PROVIDER_OPERATION,
    oauth_scope_alternatives: [...panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_SCOPE_ALTERNATIVES],
    scope_description: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_SCOPE_DESCRIPTION,
    access: "read_only",
    owner_confirmed: true,
    scope_alternatives_acknowledged: true,
    local_execution: "deterministic_synthetic_fake",
    provider_permission_state: "not_qualified",
  };
}

function profile(id = "0001") {
  return {
    profile_id: `BHG-SYNTH-PROFILE-${id}`,
    temporary: false,
    landing_page_type: "login",
    payment_action: "commit",
    shipping_address_mode: "display",
    address_override_mode: "request-address",
    locale_code: "US",
  };
}

function receipt(count = 2) {
  return {
    receipt_id: `ppepr_${"a".repeat(24)}`,
    receipt_sha256: "b".repeat(64),
    created_at: "2026-11-06T12:30:00Z",
    operation: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_OPERATION,
    provider_operation: panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_PROVIDER_OPERATION,
    oauth_scope_alternatives: [...panelModule.PAYPAL_PAYMENT_EXPERIENCE_PROFILE_SCOPE_ALTERNATIVES],
    query_sha256: "c".repeat(64),
    result_sha256: "d".repeat(64),
    result_count: count,
    maximum_results: 20,
    provider_attempts: 1,
    provider: "deterministic_synthetic_fake",
    synthetic_only: true,
    read_only: true,
    external_provider_contacted: false,
    provider_writes_attempted: false,
  };
}

function listResult() {
  const profiles = [profile("0001"), { ...profile("0002"), temporary: true, landing_page_type: "billing", payment_action: "unspecified", shipping_address_mode: "hide", address_override_mode: "account-address", locale_code: "DE" }];
  return { state: "known", synthetic_only: true, profiles, permission: permission(), receipt: receipt(profiles.length) };
}

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

test("panel discloses exact list read, both broad OAuth alternatives, synthetic scope, and no writes", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Review checkout experience profiles/);
  assert.match(html, /GET \/v1\/payment-experience\/web-profiles/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/payments\/payment/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/payments\/realtimepayment/);
  assert.match(html, /special privileged scope; available to internal clients only/);
  assert.match(html, /includes sale, authorize, and order payment intents/);
  assert.match(html, /does not load credentials, contact PayPal, change provider state/);
  assert.match(html, /I confirm this exact synthetic-only profile list/);
  assert.match(html, /I understand the documented scope alternatives can authorize broader payment and profile-management actions/);
  assert.match(html, /disabled/);
  assert.match(html, /cannot create, update, delete, or apply any profile/);
  assert.match(html, /Pay Now/);
  assert.match(html, /profile names, brand labels, logo and return URLs/);
});

test("summary shows only the allowlisted configuration and redacted receipt", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalPaymentExperienceProfilesSummary, { result: listResult() }));
  assert.match(html, /BHG-SYNTH-PROFILE-0001/);
  assert.match(html, /Temporary \(three hours\)/);
  assert.match(html, /Permanent/);
  assert.match(html, /Configured; a future checkout could process payment immediately/);
  assert.match(html, /account-default|display|hide/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not_qualified/);

  const unsafe = listResult();
  unsafe.profiles[0].name = "private merchant label";
  unsafe.profiles[0].brand_name = "private brand";
  unsafe.profiles[0].logo_image = "https://example.test/private-logo";
  unsafe.profiles[0].return_uri = "https://example.test/private-return";
  const safeHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalPaymentExperienceProfilesSummary, { result: unsafe }));
  assert.doesNotMatch(safeHTML, /private merchant label|private brand|example\.test|logo_image|return_uri/);
});

test("request sends only local exact list confirmation and the broad-scope acknowledgement", async () => {
  const calls = [];
  const expected = listResult();
  const result = await panelModule.requestSyntheticPayPalPaymentExperienceProfilesList(
    { confirmReadOnlyList: true, acknowledgeScopeAlternatives: true },
    { fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); } },
  );
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/payment-experience/profiles/list");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), { confirm_read_only_list: true, acknowledge_scope_alternatives: true });
});

test("missing confirmation or scope acknowledgement prevents any request", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(listResult()); };
  await assert.rejects(panelModule.requestSyntheticPayPalPaymentExperienceProfilesList({ confirmReadOnlyList: false, acknowledgeScopeAlternatives: true }, { fetcher }), /Confirm the synthetic-only/);
  await assert.rejects(panelModule.requestSyntheticPayPalPaymentExperienceProfilesList({ confirmReadOnlyList: true, acknowledgeScopeAlternatives: false }, { fetcher }), /Acknowledge both documented scope alternatives/);
  assert.equal(calls, 0);
});

test("validator rejects malformed, stale-operation, wrong-scope, or expanded private responses as UNKNOWN", async () => {
  const cases = [
    ["wrong operation", (value) => { value.permission.operation = "paypal.payment_experience.web_profiles.delete"; }],
    ["wrong scope alternative", (value) => { value.permission.oauth_scope_alternatives[0] = "https://uri.paypal.com/services/invoicing/invoices/read"; }],
    ["receipt scope mismatch", (value) => { value.receipt.oauth_scope_alternatives.pop(); }],
    ["provider contacted", (value) => { value.receipt.external_provider_contacted = true; }],
    ["provider write attempted", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["expanded private field", (value) => { value.profiles[0].brand_name = "private brand"; }],
    ["unsafe locale", (value) => { value.profiles[0].locale_code = "zz_ZZ"; }],
    ["duplicate profile reference", (value) => { value.profiles[1].profile_id = value.profiles[0].profile_id; }],
    ["bad receipt ID", (value) => { value.receipt.receipt_id = "bad"; }],
  ];
  for (const [name, mutate] of cases) {
    const value = listResult();
    mutate(value);
    assert.equal(panelModule.isSyntheticPayPalPaymentExperienceProfilesReadResult(value), false, name);
    await assert.rejects(
      panelModule.requestSyntheticPayPalPaymentExperienceProfilesList({ confirmReadOnlyList: true, acknowledgeScopeAlternatives: true }, { fetcher: async () => jsonResponse(value) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalPaymentExperienceProfilesList({ confirmReadOnlyList: true, acknowledgeScopeAlternatives: true }, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private provider response" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private provider response/.test(error.message),
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalPaymentExperienceProfilesList({ confirmReadOnlyList: true, acknowledgeScopeAlternatives: true }, { fetcher: async () => new Response("not-json") }),
    /malformed; current state is UNKNOWN/,
  );
});

test("late list results are discarded after overlap, consent changes, and unmount", async () => {
  const sequence = panelModule.createPayPalPaymentExperienceProfilesReadSequence();
  const input = { confirmReadOnlyList: true, acknowledgeScopeAlternatives: true };
  const first = deferred();
  const second = deferred();
  const stale = panelModule.loadLatestPayPalPaymentExperienceProfilesRead(sequence, input, { fetcher: () => first.promise });
  const current = panelModule.loadLatestPayPalPaymentExperienceProfilesRead(sequence, input, { fetcher: () => second.promise });
  first.resolve(jsonResponse(listResult()));
  assert.equal(await stale, null);
  second.resolve(jsonResponse(listResult()));
  assert.deepEqual(await current, { kind: "ready", value: listResult() });

  const afterConsentChange = deferred();
  const consentRead = panelModule.loadLatestPayPalPaymentExperienceProfilesRead(sequence, input, { fetcher: () => afterConsentChange.promise });
  sequence.invalidate();
  afterConsentChange.resolve(jsonResponse({ state: "UNKNOWN" }, 503));
  assert.equal(await consentRead, null);

  const pending = deferred();
  const unmounted = panelModule.loadLatestPayPalPaymentExperienceProfilesRead(sequence, input, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(listResult()));
  assert.equal(await unmounted, null);
});
