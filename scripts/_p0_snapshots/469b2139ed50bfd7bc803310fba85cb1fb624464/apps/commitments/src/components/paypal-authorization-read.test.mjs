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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalAuthorizationReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function readResult() {
  return {
    synthetic_only: true,
    permission: {
      operation: panelModule.PAYPAL_AUTHORIZATION_SHOW_OPERATION,
      provider_operation: panelModule.PAYPAL_AUTHORIZATION_SHOW_PROVIDER_OPERATION,
      exact_oauth_scope: panelModule.PAYPAL_AUTHORIZATION_SHOW_SCOPE,
      scope_description: panelModule.PAYPAL_AUTHORIZATION_SHOW_SCOPE_DESCRIPTION,
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    authorization: {
      authorization_id: panelModule.PAYPAL_AUTHORIZATION_SHOW_ID,
      status: "CREATED",
      amount: { currency_code: "USD", value: "82.50" },
      expiration_time: "2026-11-03T10:30:00Z",
      create_time: "2026-11-02T10:30:00Z",
      update_time: "2026-11-02T10:32:00Z",
    },
    receipt: {
      receipt_id: `par_${"a".repeat(24)}`,
      receipt_sha256: "b".repeat(64),
      created_at: "2026-11-06T12:30:00Z",
      operation: panelModule.PAYPAL_AUTHORIZATION_SHOW_OPERATION,
      provider_operation: panelModule.PAYPAL_AUTHORIZATION_SHOW_PROVIDER_OPERATION,
      exact_oauth_scope: panelModule.PAYPAL_AUTHORIZATION_SHOW_SCOPE,
      query_sha256: "c".repeat(64),
      result_sha256: "d".repeat(64),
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

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

test("panel shows exact endpoint, authcapture scope risk, fixed ID, two confirmations, and no mutations", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Inspect an authorized payment/);
  assert.match(html, /GET \/v2\/payments\/authorizations\/\{authorization_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/payments\/payment\/authcapture/);
  assert.match(html, /capture, reauthorize, and void authorizations/);
  assert.match(html, /SYNTHETIC-AUTHORIZATION-001/);
  assert.match(html, /I confirm this exact synthetic authorization detail/);
  assert.match(html, /I understand the scope also permits capture, reauthorization, and void operations/);
  assert.match(html, /Provider permission: <strong>not qualified<\/strong>/);
  assert.match(html, /disabled=""/);
  assert.doesNotMatch(html, /Capture authorization|Void authorization|Reauthorize authorization/);
});

test("summary renders only authorization status, amount, time and local receipt", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalAuthorizationReadSummary, { result: readResult() }));
  for (const expected of ["CREATED", "82.50 USD", "2026-11-02T10:30:00Z", "2026-11-02T10:32:00Z", "2026-11-03T10:30:00Z"]) {
    assert.ok(html.includes(expected), `missing ${expected}`);
  }
  assert.match(html, /Local receipt par_[a]{24}/);
  assert.match(html, /not a real authorization or approval to capture, reauthorize, or void it/);
  assert.doesNotMatch(html, /merchant@example\.test|SYNTHETIC-MERCHANT|SYNTHETIC-INVOICE|SYNTHETIC-ORDER|\/capture|\/void|links|payee_email/);
});

test("request builder requires both confirmations and fixes the authorization ID", () => {
  const build = panelModule.buildSyntheticPayPalAuthorizationShowRequest;
  assert.throws(() => build({ confirmReadOnlyShow: false, acknowledgeAuthCaptureScope: true }), /Confirm this exact synthetic authorization detail/);
  assert.throws(() => build({ confirmReadOnlyShow: true, acknowledgeAuthCaptureScope: false }), /Acknowledge that the authcapture scope/);
  assert.deepEqual(build({ confirmReadOnlyShow: true, acknowledgeAuthCaptureScope: true }), {
    authorization_id: "SYNTHETIC-AUTHORIZATION-001",
    confirm_read_only_show: true,
  });
});

test("request calls only the exact protected local same-origin route once", async () => {
  const calls = [];
  const value = readResult();
  const loaded = await panelModule.requestSyntheticPayPalAuthorizationShow(
    { confirmReadOnlyShow: true, acknowledgeAuthCaptureScope: true },
    { fetcher: async (path, init) => { calls.push({ path, init }); return jsonResponse(value); } },
  );
  assert.deepEqual(loaded, value);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/payments/authorizations/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    authorization_id: "SYNTHETIC-AUTHORIZATION-001",
    confirm_read_only_show: true,
  });
});

test("response schema rejects authority drift, IDs, account fields, and write claims", async () => {
  const source = readResult();
  const invalid = [
    { ...readResult(), authorization: { ...source.authorization, authorization_id: "REAL-AUTHORIZATION" } },
    { ...readResult(), permission: { ...source.permission, provider_permission_state: "qualified" } },
    { ...readResult(), receipt: { ...source.receipt, external_provider_contacted: true } },
    { ...readResult(), authorization: { ...source.authorization, payee_email: "real@example.test" } },
    { ...readResult(), authorization: { ...source.authorization, amount: { ...source.authorization.amount, value: "83.00" } } },
    { ...readResult(), permission: { ...source.permission, scope_description: "scope widened" } },
  ];
  for (const candidate of invalid) assert.equal(panelModule.isSyntheticPayPalAuthorizationReadResult(candidate), false);
  await assert.rejects(panelModule.requestSyntheticPayPalAuthorizationShow(
    { confirmReadOnlyShow: true, acknowledgeAuthCaptureScope: true },
    { fetcher: async () => jsonResponse(invalid[0]) },
  ), /exact synthetic authorization-detail contract; current state is UNKNOWN/);
});

test("denial and malformed transport stay UNKNOWN without automatic retry", async () => {
  const input = { confirmReadOnlyShow: true, acknowledgeAuthCaptureScope: true };
  let calls = 0;
  await assert.rejects(panelModule.requestSyntheticPayPalAuthorizationShow(input, {
    fetcher: async () => { calls += 1; throw new Error("private transport detail"); },
  }), /could not be reached; current state is UNKNOWN/);
  await assert.rejects(panelModule.requestSyntheticPayPalAuthorizationShow(input, {
    fetcher: async () => { calls += 1; return jsonResponse({ error: "private" }, 403); },
  }), /HTTP 403; current state is UNKNOWN/);
  await assert.rejects(panelModule.requestSyntheticPayPalAuthorizationShow(input, {
    fetcher: async () => { calls += 1; return new Response("not-json"); },
  }), /response was malformed; current state is UNKNOWN/);
  assert.equal(calls, 3);
});
