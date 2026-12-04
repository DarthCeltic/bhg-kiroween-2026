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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalInvoiceConditionalRulesReadPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function readResult(invoiceID = "INV2-BHG1-SYN1-DEMO-0001") {
  const scope = panelModule.PAYPAL_INVOICE_CONDITIONAL_RULES_READ_SCOPE;
  const operation = panelModule.PAYPAL_INVOICE_CONDITIONAL_RULES_READ_OPERATION;
  const providerOperation = panelModule.PAYPAL_INVOICE_CONDITIONAL_RULES_READ_PROVIDER_OPERATION;
  const rules = invoiceID === "INV2-BHG1-SYN1-DEMO-0001" ? [
    {
      reference: "crr_0123456789abcdef",
      type: "EARLY_PAYMENT_DISCOUNT",
      value_type: "PERCENT",
      value: "5",
      expiry_condition: "SEVEN_DAYS_AFTER_ISSUE_DATE",
      created_at: "2026-11-01T12:00:00Z",
      updated_at: "2026-11-01T12:00:00Z",
    },
    {
      reference: "crr_fedcba9876543210",
      type: "AUTO_CANCEL",
      expiry_condition: "SPECIFIC_DATE",
      end_date: "2026-12-31",
      created_at: "2026-11-01T12:00:00Z",
      updated_at: "2026-11-02T12:00:00Z",
    },
  ] : [];
  return {
    state: "known",
    synthetic_only: true,
    invoice_id: invoiceID,
    permission: {
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: [scope],
      access: "read_only",
      owner_confirmed: true,
      local_execution: "deterministic_synthetic_fake",
      provider_permission_state: "not_qualified",
    },
    rules,
    receipt: {
      receipt_id: `picrr_${"a".repeat(24)}`,
      receipt_sha256: "a".repeat(64),
      created_at: "2026-11-05T20:00:00Z",
      operation,
      provider_operation: providerOperation,
      documented_oauth_scopes: [scope],
      invoice_id: invoiceID,
      query_sha256: "b".repeat(64),
      result_sha256: "c".repeat(64),
      result_count: rules.length,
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

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

test("panel explains the read scope, synthetic boundary, and absence of mutation controls", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Invoice conditional rules/);
  assert.match(html, /Synthetic rehearsal/);
  assert.match(html, /does not contact PayPal/);
  assert.match(html, /makes no network\/provider request/);
  assert.match(html, /GET \/v2\/invoicing\/invoices\/\{id\}\/conditional-rules/);
  assert.match(html, /https:\/\/uri\.paypal\.com\/services\/invoicing\/invoices\/read/);
  assert.match(html, /rules may affect invoice outcomes/i);
  assert.match(html, /I confirm a local synthetic read/);
  assert.match(html, /I acknowledge the documented invoice-read scope/);
  assert.match(html, /Review synthetic rules/);
  assert.doesNotMatch(html, />\s*(Create|Update|Delete|Send)\s*</i);
});

test("summary renders safe rule metadata and redacted receipt only", () => {
  const result = readResult();
  const html = renderToStaticMarkup(React.createElement(panelModule.PayPalInvoiceConditionalRulesReadSummary, { result }));
  assert.match(html, /EARLY PAYMENT DISCOUNT/);
  assert.match(html, /Value: 5%/);
  assert.match(html, /SEVEN DAYS AFTER ISSUE DATE/);
  assert.match(html, /AUTO CANCEL/);
  assert.match(html, /2026-12-31/);
  assert.match(html, /only reads it and does not create or change it/);
  assert.match(html, /Redacted read receipt/);
  assert.match(html, /not_qualified/);
  assert.doesNotMatch(html, /CR-11FF|recipient@example\.test|private merchant|api-m\.sandbox|delete/i);
});

test("request binds the exact invoice and documented read scope", async () => {
  const calls = [];
  const invoiceID = "INV2-BHG1-SYN1-DEMO-0001";
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(readResult(invoiceID));
  };
  const result = await panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead(invoiceID, true, true, { fetcher });
  assert.deepEqual(result, readResult(invoiceID));
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/invoices/conditional-rules/read");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    invoice_id: invoiceID,
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: ["https://uri.paypal.com/services/invoicing/invoices/read"],
  });
});

test("missing confirmation, scope acknowledgement, or invalid ID fails before fetch", async () => {
  let calls = 0;
  const fetcher = async () => { calls += 1; return jsonResponse(readResult()); };
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BHG1-SYN1-DEMO-0001", false, true, { fetcher }), /Confirm this exact synthetic/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BHG1-SYN1-DEMO-0001", true, false, { fetcher }), /Acknowledge the documented/);
  await assert.rejects(panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BAD", true, true, { fetcher }), /exact synthetic invoice ID/);
  assert.equal(calls, 0);
});

test("mismatched invoice, scope, extra fields, invalid rules, and provider errors fail as UNKNOWN", async () => {
  const invalidCases = [
    ["other invoice", (value) => { value.invoice_id = "INV2-BHG1-SYN1-DEMO-0002"; }],
    ["wrong scope", (value) => { value.permission.documented_oauth_scopes = ["https://uri.paypal.com/services/invoicing/invoices/readwrite"]; }],
    ["live provider claimed", (value) => { value.receipt.external_provider_contacted = true; }],
    ["write attempted claimed", (value) => { value.receipt.provider_writes_attempted = true; }],
    ["extra raw field", (value) => { value.rules[0].recipient_email = "private@example.test"; }],
    ["unknown rule type", (value) => { value.rules[0].type = "AUTOMATIC_SEND"; }],
    ["invalid rule reference", (value) => { value.rules[0].reference = "CR-PRIVATE"; }],
    ["percent over 100", (value) => { value.rules[0].value = "101"; }],
    ["invalid date", (value) => { value.rules[1].end_date = "2026-02-30"; }],
    ["too many rules", (value) => { value.rules = Array.from({ length: 11 }, (_, index) => ({ ...value.rules[0], reference: `crr_${String(index).padStart(16, "0")}` })); value.receipt.result_count = 11; }],
  ];
  for (const [name, mutate] of invalidCases) {
    const result = readResult();
    mutate(result);
    await assert.rejects(
      panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BHG1-SYN1-DEMO-0001", true, true, { fetcher: async () => jsonResponse(result) }),
      /UNKNOWN/,
      name,
    );
  }
  await assert.rejects(
    panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BHG1-SYN1-DEMO-0001", true, true, { fetcher: async () => jsonResponse({ state: "UNKNOWN", error: "private provider detail" }, 503) }),
    (error) => error instanceof Error && /UNKNOWN/.test(error.message) && !/private provider detail/.test(error.message),
  );
  await assert.rejects(
    panelModule.requestSyntheticPayPalInvoiceConditionalRulesRead("INV2-BHG1-SYN1-DEMO-0001", true, true, { fetcher: async () => new Response("not-json") }),
    /malformed; current state is UNKNOWN/,
  );
});

test("overlapping reads discard stale completion and unmount invalidates pending output", async () => {
  const sequence = panelModule.createPayPalInvoiceConditionalRulesReadSequence();
  const first = deferred();
  const second = deferred();
  const old = panelModule.loadLatestPayPalInvoiceConditionalRulesRead(sequence, "INV2-BHG1-SYN1-DEMO-0001", true, true, { fetcher: () => first.promise });
  const current = panelModule.loadLatestPayPalInvoiceConditionalRulesRead(sequence, "INV2-BHG1-SYN1-DEMO-0002", true, true, { fetcher: () => second.promise });
  first.resolve(jsonResponse(readResult("INV2-BHG1-SYN1-DEMO-0001")));
  assert.equal(await old, null, "late result for earlier invoice must be discarded");
  second.resolve(jsonResponse(readResult("INV2-BHG1-SYN1-DEMO-0002")));
  assert.deepEqual(await current, { kind: "ready", value: readResult("INV2-BHG1-SYN1-DEMO-0002") });

  const pending = deferred();
  const unmount = panelModule.loadLatestPayPalInvoiceConditionalRulesRead(sequence, "INV2-BHG1-SYN1-DEMO-0001", true, true, { fetcher: () => pending.promise });
  sequence.dispose();
  pending.resolve(jsonResponse(readResult()));
  assert.equal(await unmount, null);
});
