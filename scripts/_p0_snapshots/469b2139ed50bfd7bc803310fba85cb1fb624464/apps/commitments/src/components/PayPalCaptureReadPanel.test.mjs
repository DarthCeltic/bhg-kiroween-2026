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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalCaptureReadPanel.tsx");
});

after(async () => { await vite?.close(); });

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function captureResponse() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.payments.captures.show.read",
      provider_operation: "GET /v2/payments/captures/{capture_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/payment/authcapture",
      scope_description: "Permission to do non-real time payments like capture on authorization",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    capture: {
      capture_id: "SYNTHETIC-CAPTURE-001",
      status: "COMPLETED",
      final_capture: true,
      amount: { currency_code: "USD", value: "82.50" },
      gross_amount: { currency_code: "USD", value: "82.50" },
      paypal_fee: { currency_code: "USD", value: "3.20" },
      net_amount: { currency_code: "USD", value: "79.30" },
      seller_protection_status: "ELIGIBLE",
      create_time: "2026-11-02T10:30:00Z",
      update_time: "2026-11-02T10:32:00Z",
      payee_email: "merchant@example.test",
      invoice_id: "SYNTHETIC-INVOICE-001",
      order_id: "SYNTHETIC-ORDER-001",
      links: [{ href: "https://example.test/paypal/captures/refund", rel: "refund" }],
    },
    receipt: {
      receipt_id: "pcr_syntheticreceiptid001",
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T15:00:00Z",
      operation: "paypal.payments.captures.show.read",
      provider_operation: "GET /v2/payments/captures/{capture_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/payment/authcapture",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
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

function authorizationResponse() {
  return {
    synthetic_only: true,
    permission: {
      operation: "paypal.payments.authorizations.show.read",
      provider_operation: "GET /v2/payments/authorizations/{authorization_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/payment/authcapture",
      scope_description: "Permission to do non-real time payments like capture on authorization",
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    authorization: {
      authorization_id: "SYNTHETIC-AUTHORIZATION-001",
      status: "CREATED",
      amount: { currency_code: "USD", value: "82.50" },
      expiration_time: "2026-11-03T10:30:00Z",
      create_time: "2026-11-02T10:30:00Z",
      update_time: "2026-11-02T10:32:00Z",
      payee_email: "merchant@example.test",
      merchant_id: "SYNTHETIC-MERCHANT-001",
      invoice_id: "SYNTHETIC-INVOICE-001",
      order_id: "SYNTHETIC-ORDER-001",
      links: [
        { rel: "capture", href: "https://example.test/authorizations/capture" },
        { rel: "void", href: "https://example.test/authorizations/void" },
      ],
    },
    receipt: {
      receipt_id: `par_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-04T15:00:00Z",
      operation: "paypal.payments.authorizations.show.read",
      provider_operation: "GET /v2/payments/authorizations/{authorization_id}",
      exact_oauth_scope: "https://uri.paypal.com/services/payments/payment/authcapture",
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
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

test("panel discloses synthetic-only scope, capture-capable permission, and fixed fixture bound", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic rehearsal only/);
  assert.match(html, /does not read credentials, contact PayPal, store merchant payment data, or change provider state/);
  assert.match(html, /paypal\.payments\.captures\.show\.read/);
  assert.match(html, /GET \/v2\/payments\/captures\/\{capture_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/payments\/payment\/authcapture/);
  assert.match(html, /Permission to do non-real time payments like capture on authorization/);
  assert.match(html, /broader than a read-only permission/);
  assert.match(html, /does not create, capture, void, or refund a payment/);
  assert.match(html, /merchant permission remains unqualified/);
  assert.match(html, /Only the fixed synthetic capture ID is accepted/);
  assert.match(html, /I confirm this synthetic-only read-only capture review/);
});

test("summary presents settlement metadata while omitting provider identifiers and action links", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalCaptureSummary, { result: captureResponse() }));
  assert.match(html, /COMPLETED/);
  assert.match(html, /Final capture/);
  assert.match(html, /USD 82\.50/);
  assert.match(html, /USD 3\.20/);
  assert.match(html, /USD 79\.30/);
  assert.match(html, /ELIGIBLE/);
  assert.match(html, /Redacted local read receipt/);
  assert.match(html, /External provider contacted/);
  assert.match(html, /Provider writes attempted/);
  assert.match(html, /This summary does not reconcile itself with an invoice or ledger/);
  assert.doesNotMatch(html, /merchant@example\.test|SYNTHETIC-INVOICE|SYNTHETIC-ORDER|example\.test|payee_email|invoice_id|order_id|href=/);
});

test("request posts only the fixed synthetic ID and confirmation to the same-origin sub-handler", async () => {
  const calls = [];
  const expected = captureResponse();
  const result = await panelModule.requestSyntheticPayPalCaptureShow({
    captureID: "SYNTHETIC-CAPTURE-001",
    confirmReadOnlyShow: true,
  }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/payments/captures/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    capture_id: "SYNTHETIC-CAPTURE-001",
    confirm_read_only_show: true,
  });
});

test("missing confirmation, arbitrary IDs, API refusal, and unsafe receipts fail closed", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(captureResponse()); };
  await assert.rejects(
    panelModule.requestSyntheticPayPalCaptureShow({ captureID: "SYNTHETIC-CAPTURE-001", confirmReadOnlyShow: false }, { fetcher }),
    /Confirm this synthetic-only/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalCaptureShow({ captureID: "REAL-CAPTURE-001", confirmReadOnlyShow: true }, { fetcher }),
    /Only the fixed synthetic capture/,
  );
  assert.equal(calls, 0);

  await assert.rejects(
    panelModule.requestSyntheticPayPalCaptureShow({ captureID: "SYNTHETIC-CAPTURE-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
    }),
    /sensitive owner action could not be verified/,
  );
  const unsafe = captureResponse();
  unsafe.receipt.provider_writes_attempted = true;
  await assert.rejects(
    panelModule.requestSyntheticPayPalCaptureShow({ captureID: "SYNTHETIC-CAPTURE-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse(unsafe),
    }),
    /did not match the synthetic read-only contract/,
  );
});

test("mounted payments panel exposes an exact-scope synthetic authorization read", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Review authorized-payment details/);
  assert.match(html, /paypal\.payments\.authorizations\.show\.read/);
  assert.match(html, /GET \/v2\/payments\/authorizations\/\{authorization_id\}/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/payments\/payment\/authcapture/);
  assert.match(html, /does not qualify provider permission/);
  assert.match(html, /BHG exposes no capture or void control here/);
  assert.match(html, /SYNTHETIC-AUTHORIZATION-001/);
  assert.match(html, /I confirm this synthetic-only read-only authorization review/);
});

test("authorization summary renders allowlisted fields and omits identity, related IDs, and action links", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalAuthorizationSummary, { result: authorizationResponse() }));
  assert.match(html, /CREATED/);
  assert.match(html, /USD 82\.50/);
  assert.match(html, /2026-11-03T10:30:00Z/);
  assert.match(html, /Read only/);
  assert.match(html, /neither captures nor voids the authorization/);
  assert.match(html, /Redacted local read receipt/);
  assert.doesNotMatch(html, /merchant@example\.test|SYNTHETIC-MERCHANT|SYNTHETIC-INVOICE|SYNTHETIC-ORDER|example\.test|payee_email|invoice_id|order_id|href=/);
});

test("authorization request binds the exact fixture, explicit confirmation, and same-origin read route", async () => {
  const calls = [];
  const expected = authorizationResponse();
  const result = await panelModule.requestSyntheticPayPalAuthorizationShow({
    authorizationID: "SYNTHETIC-AUTHORIZATION-001",
    confirmReadOnlyShow: true,
  }, {
    fetcher: async (input, init = {}) => { calls.push({ path: String(input), init }); return jsonResponse(expected); },
  });
  assert.deepEqual(result, expected);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/payments/authorizations/show");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    authorization_id: "SYNTHETIC-AUTHORIZATION-001",
    confirm_read_only_show: true,
  });
});

test("authorization read refuses missing consent, arbitrary IDs, provider errors, and unsafe fields", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(authorizationResponse()); };
  await assert.rejects(
    panelModule.requestSyntheticPayPalAuthorizationShow({ authorizationID: "SYNTHETIC-AUTHORIZATION-001", confirmReadOnlyShow: false }, { fetcher }),
    /Confirm this synthetic-only/,
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalAuthorizationShow({ authorizationID: "REAL-AUTH-001", confirmReadOnlyShow: true }, { fetcher }),
    /Only the fixed synthetic authorization/,
  );
  assert.equal(calls, 0);
  await assert.rejects(
    panelModule.requestSyntheticPayPalAuthorizationShow({ authorizationID: "SYNTHETIC-AUTHORIZATION-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse({ error: "owner verification unavailable" }, 409),
    }),
    /owner verification unavailable/,
  );

  const unsafe = authorizationResponse();
  unsafe.authorization.status = "VOID_NOW";
  await assert.rejects(
    panelModule.requestSyntheticPayPalAuthorizationShow({ authorizationID: "SYNTHETIC-AUTHORIZATION-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse(unsafe),
    }),
    /did not match the synthetic read-only contract/,
  );

  const writeEnabled = authorizationResponse();
  writeEnabled.receipt.provider_writes_attempted = true;
  await assert.rejects(
    panelModule.requestSyntheticPayPalAuthorizationShow({ authorizationID: "SYNTHETIC-AUTHORIZATION-001", confirmReadOnlyShow: true }, {
      fetcher: async () => jsonResponse(writeEnabled),
    }),
    /did not match the synthetic read-only contract/,
  );
});
