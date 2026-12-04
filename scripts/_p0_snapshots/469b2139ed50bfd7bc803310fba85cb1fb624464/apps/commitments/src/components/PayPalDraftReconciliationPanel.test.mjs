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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalDraftReconciliationPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const operation = {
  operation_id: `op_${"a".repeat(32)}`,
  operation_type: "invoice.draft.create",
  environment: "sandbox",
  execution_status: "unknown",
  attempt_status: "unknown",
  synthetic_only_confirmed: true,
};

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function reconciliation(status = "verified", operationID = operation.operation_id) {
  return {
    operation_id: operationID,
    status,
    read_only: true,
    provider_state_change_attempted: false,
  };
}

test("panel presents the exact synthetic operation and stays disabled until integration reports readiness", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { operation }));
  assert.match(html, /Reconcile this UNKNOWN draft/);
  assert.match(html, new RegExp(operation.operation_id));
  assert.match(html, /synthetic-only/);
  assert.match(html, /never repeats draft creation, sends an invoice, records payment, or changes provider state/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/read/);
  assert.match(html, /packaged credential and same-user boundary qualifies/);
  assert.match(html, /disabled/);
  assert.doesNotMatch(html, /send invoice|record payment/i);
});

test("only exact synthetic Sandbox draft attempts in UNKNOWN are eligible", () => {
  assert.equal(panelModule.isPayPalDraftReconciliationEligible(operation), true);
  assert.equal(panelModule.isPayPalDraftReconciliationEligible({ ...operation, environment: "live" }), false);
  assert.equal(panelModule.isPayPalDraftReconciliationEligible({ ...operation, operation_type: "invoice.send" }), false);
  assert.equal(panelModule.isPayPalDraftReconciliationEligible({ ...operation, synthetic_only_confirmed: false }), false);
  assert.equal(panelModule.isPayPalDraftReconciliationEligible({ ...operation, execution_status: "verified" }), false);
  assert.equal(panelModule.isPayPalDraftReconciliationEligible({ ...operation, attempt_status: "pending" }), false);
});

test("request requires exact user confirmation and sends only the operation-bound read flag", async () => {
  let calls = 0;
  const fetcher = async (url, init = {}) => {
    calls += 1;
    assert.equal(url, `/api/v1/execution/operations/${operation.operation_id}/reconcile`);
    assert.equal(init.method, "POST");
    assert.equal(init.credentials, "same-origin");
    assert.deepEqual(JSON.parse(init.body), { confirm: true });
    assert.equal(init.headers["Content-Type"], "application/json");
    return jsonResponse(reconciliation());
  };
  await assert.rejects(panelModule.requestPayPalDraftReconciliation(operation, false, { fetcher }), /Confirm this exact operation/);
  await assert.rejects(panelModule.requestPayPalDraftReconciliation({ ...operation, execution_status: "pending" }, true, { fetcher }), /Only an exact synthetic Sandbox draft/);
  await assert.rejects(panelModule.requestPayPalDraftReconciliation({ ...operation, operation_id: "bad/id" }, true, { fetcher }), /local operation ID is invalid/);
  assert.equal(calls, 0);
  assert.deepEqual(await panelModule.requestPayPalDraftReconciliation(operation, true, { fetcher }), reconciliation());
  assert.equal(calls, 1);
});

test("response validation binds local operation, read-only result, and allowed reconciliation state", () => {
  for (const status of ["verified", "unknown", "review_required"]) {
    assert.deepEqual(panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, reconciliation(status)), reconciliation(status));
  }
  assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, reconciliation("verified", "op_" + "b".repeat(32))), /does not match this exact/);
  assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, { ...reconciliation(), read_only: false }), /does not match this exact/);
  assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, { ...reconciliation(), provider_state_change_attempted: true }), /does not match this exact/);
  assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, { ...reconciliation(), status: "paid" }), /does not match this exact/);
  assert.throws(() => panelModule.validatePayPalDraftReconciliationResponse(operation.operation_id, null), /does not match this exact/);
});

test("malformed and unavailable responses remain errors without exposing response details", async () => {
  await assert.rejects(panelModule.requestPayPalDraftReconciliation(operation, true, {
    fetcher: async () => new Response("not json", { status: 200 }),
  }), /invalid response/);
  await assert.rejects(panelModule.requestPayPalDraftReconciliation(operation, true, {
    fetcher: async () => jsonResponse({ error: "same-user boundary is not qualified" }, 409),
  }), /account binding, ledger, or current read scope is not eligible/);
  await assert.rejects(panelModule.requestPayPalDraftReconciliation(operation, true, {
    fetcher: async () => jsonResponse({ error: "provider detail must not leak" }, 503),
  }), (error) => error.message.includes("Keep the operation UNKNOWN") && !error.message.includes("provider detail"));
});

test("result copy keeps UNKNOWN unresolved and verified distinct from payment", () => {
  const unknownHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: reconciliation("unknown") }));
  assert.match(unknownHTML, /UNKNOWN/);
  assert.match(unknownHTML, /Do not create another draft/);
  const verifiedHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: reconciliation("verified") }));
  assert.match(verifiedHTML, /does not establish payment/);
  assert.match(verifiedHTML, /no provider state change attempted/);
  const reviewHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalDraftReconciliationResult, { result: reconciliation("review_required") }));
  assert.match(reviewHTML, /needs owner review/);
  assert.match(reviewHTML, /Do not create another draft/);
});

test("late reconciliation results are discarded after operation state changes or panel unmount", () => {
  assert.equal(panelModule.isCurrentPayPalDraftReconciliation(2, 2), true);
  assert.equal(panelModule.isCurrentPayPalDraftReconciliation(2, 3), false);
});
