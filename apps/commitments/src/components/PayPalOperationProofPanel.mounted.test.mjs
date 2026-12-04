import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;
let previousFetch;

before(async () => {
  previousFetch = globalThis.fetch;
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/components/PayPalOperationProofPanel.tsx");
});

after(async () => {
  await vite?.close();
  globalThis.fetch = previousFetch;
});

const businessEmail = "sb-bhgmerchant71@business.example.com";
const personalEmail = "sb-bhgbuyer71@personal.example.com";
const runID = `pp1_${"a".repeat(32)}`;
const readbackMatches = Object.fromEntries([
  "provider_id", "draft_status", "merchant", "recipient", "invoice_number", "invoice_date",
  "currency", "memo", "payment_terms", "line_items", "total",
].map((key) => [key, true]));

function validPlan() {
  return {
    run_id: runID,
    operation_id: `op_${"b".repeat(32)}`,
    invoice_number: `BHGQ-${"a".repeat(16)}`,
    payload_sha256: "c".repeat(64),
    payload: {
      detail: { invoice_number: `BHGQ-${"a".repeat(16)}`, currency_code: "USD" },
      invoicer: { email_address: businessEmail },
      primary_recipients: [{ billing_info: { email_address: personalEmail } }],
      items: [{ name: "Synthetic proof item", quantity: 1, unit_amount: { currency_code: "USD", value: "1.00" } }],
    },
    environment: "sandbox",
    account_reference: `acct-${"d".repeat(16)}`,
    identity_check_id: "idcheck-synthetic",
    identity_account_type: "business",
    scope_check_id: "scope-synthetic",
    invoice_read_check_id: "read-synthetic",
    build: { commit: "cfd93c48443a6fe9733a370bc8e7bbf6b817c209", modified: false, executable_sha256: "e".repeat(64), api_contract_version: 38 },
    consent_phrase: `CREATE ONE USD 1.00 SANDBOX DRAFT AND READ BACK THAT SAME ID ${runID}`,
    expires_at: new Date(Date.now() + 60_000).toISOString(),
    provider_draft_may_remain: true,
    max_possible_drafts: 1,
    normal_dispatch_enabled: false,
  };
}

test("mounted proof surface is explicit and makes no request during render", () => {
  const requests = [];
  globalThis.fetch = async (...args) => {
    requests.push(args);
    throw new Error("mounted static render must not call fetch");
  };
  const markup = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(markup, /One USD 1\.00 Sandbox draft, with same-ID readback/);
  assert.match(markup, /NORMAL DISPATCH OFF/);
  assert.match(markup, /separate, operation-scoped check/);
  assert.match(markup, /Checking saved operation history/);
  assert.match(markup, /Generate exact USD 1\.00 plan/);
  assert.match(markup, /Saved operation-proof receipts/);
  assert.equal(requests.length, 0);
});

test("plan review rejects any payload outside the selected one-dollar Sandbox action", () => {
  const plan = validPlan();
  const reviewed = panelModule.validatePayPalOperationProofPlan(plan, businessEmail, personalEmail);
  assert.equal(reviewed.payload.items.length, 1);
  assert.equal(reviewed.payload.items[0].unit_amount.value, "1.00");
  assert.equal(reviewed.normal_dispatch_enabled, false);

  const changedTotal = validPlan();
  changedTotal.payload.items[0].unit_amount.value = "360.00";
  assert.throws(() => panelModule.validatePayPalOperationProofPlan(changedTotal, businessEmail, personalEmail), /does not match one exact synthetic/);

  const changedRecipient = validPlan();
  changedRecipient.payload.primary_recipients[0].billing_info.email_address = "someone@example.test";
  assert.throws(() => panelModule.validatePayPalOperationProofPlan(changedRecipient, businessEmail, personalEmail), /does not match one exact synthetic/);
});

test("remount rehydrates the unresolved run and an older receipt cannot clear its lock", () => {
  const olderVerified = {
    run_id: `pp1_${"1".repeat(32)}`, state: "verified", environment: "sandbox",
    operation_id: `op_${"2".repeat(32)}`, invoice_number: `BHGQ-${"1".repeat(16)}`,
    payload_sha256: "3".repeat(64), account_reference: `acct-${"4".repeat(16)}`,
    build: { commit: "cfd93c48", modified: false, executable_sha256: "5".repeat(64), api_contract_version: 38 },
    provider_api_requests: 2, provider_state_change_attempted: true, create_http_status: 201, read_http_status: 200,
    readback_matches: readbackMatches, receipt_reference: "operation-proof:older", receipt_integrity_verified: true,
    operation_observation: { status: "observed", operation: "proof", operation_id: `op_${"2".repeat(32)}`,
      payload_sha256: "3".repeat(64), account_reference: `acct-${"4".repeat(16)}`,
      build: { commit: "cfd93c48", modified: false, executable_sha256: "5".repeat(64), api_contract_version: 38 },
      reusable_for_other_operation: false, merchant_role_qualified: false, normal_dispatch_enabled: false },
    read_only: true, normal_dispatch_enabled: false, merchant_role_qualified: false, finished: true, updated_at: "2026-11-12T12:00:00Z",
  };
  const unresolved = {
    ...olderVerified,
    run_id: `pp1_${"6".repeat(32)}`, state: "unknown", operation_id: `op_${"7".repeat(32)}`,
    invoice_number: `BHGQ-${"6".repeat(16)}`, payload_sha256: "8".repeat(64), account_reference: `acct-${"9".repeat(16)}`,
    provider_api_requests: 1, provider_state_change_attempted: true, create_http_status: undefined, read_http_status: undefined,
    readback_matches: null, finished: false, updated_at: "2026-11-12T12:05:00Z",
  };

  // The receipt list is re-read on a new component mount; its newest unresolved
  // run becomes the durable UI lock, independent of prior React state.
  const rehydrated = panelModule.unresolvedPayPalOperationProofRun([unresolved, olderVerified]);
  assert.equal(rehydrated.run_id, unresolved.run_id);
  assert.equal(panelModule.blocksAnotherPayPalOperationProof(olderVerified), true);
  assert.equal(panelModule.canClearUncertainPayPalOperationProofRun(unresolved.run_id, olderVerified), false);
  assert.equal(panelModule.canClearUncertainPayPalOperationProofRun(unresolved.run_id, unresolved), false);

  const definitiveSameRun = { ...unresolved, ...olderVerified, run_id: unresolved.run_id };
  assert.equal(panelModule.isDefinitivePayPalOperationProofOutcome(definitiveSameRun), true);
  assert.equal(panelModule.canClearUncertainPayPalOperationProofRun(unresolved.run_id, definitiveSameRun), true);
});
