import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let workbench;
let reconciliation;
let resultReview;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  workbench = await vite.ssrLoadModule("/src/Workbench.tsx");
  reconciliation = await vite.ssrLoadModule("/src/components/PayPalDraftReconciliationPanel.tsx");
  resultReview = await vite.ssrLoadModule("/src/components/VerifiedResultReviewPanel.tsx");
});

after(async () => { await vite?.close(); });

const operationID = `op_${"a".repeat(32)}`;
const accountReference = "acct-0123456789abcdef";
const payloadSHA = "1".repeat(64);
const evidenceSHA = "2".repeat(64);
const sourceSHA = "3".repeat(64);
const amendedSHA = "4".repeat(64);
const receiptSHA = "5".repeat(64);
const sourceQuote = "Synthetic agreement says USD 50.00.";
const now = Date.parse("2026-11-08T12:00:00Z");

const preview = {
  preview: {
    candidate_operation_id: operationID,
    candidate_invoice_number: "BHG-aaaaaaaaaaaaaaaaaaaa",
    account_reference: accountReference,
    payload_sha256: payloadSHA,
  },
  evidence_sha256: evidenceSHA,
};

const reservation = {
  operation_id: operationID,
  invoice_number: preview.preview.candidate_invoice_number,
  account_reference: accountReference,
  payload_sha256: payloadSHA,
  evidence_sha256: evidenceSHA,
  policy_id: "p0_paypal_invoice_draft",
  policy_version: 1,
  authorization_status: "pending",
  execution_status: "draft",
  synthetic_only_confirmed: true,
  reserved_at: "2026-11-08T11:50:00Z",
  approval_created: false,
  provider_contacted: false,
};

const approval = {
  operation_id: operationID,
  approval_id: `apr_${"b".repeat(32)}`,
  account_reference: accountReference,
  authorization_status: "approved",
  execution_status: "pending",
  created_at: "2026-11-08T11:55:00Z",
  expires_at: "2026-11-08T12:10:00Z",
  provider_contacted: false,
  dispatch_readiness: {
    operation: "invoice.draft.create", environment: "sandbox", provider_writes_enabled: false,
    trusted_evaluators_connected: false, gates: [],
  },
};

function operation(authorizationStatus, executionStatus, extra = {}) {
  return {
    operation_id: operationID,
    operation_type: "invoice.draft.create",
    environment: "sandbox",
    authorization_status: authorizationStatus,
    execution_status: executionStatus,
    synthetic_only_confirmed: true,
    ...extra,
  };
}

function renderStatus(candidate, impact = null, readiness, receiptChainVerified = false) {
  return renderToStaticMarkup(React.createElement(workbench.WorkbenchSyntheticDraftJourneyStatus, {
    operation: candidate, impact, readiness, receiptChainVerified,
  }));
}

function jsonResponse(body) {
  return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
}

test("Workbench accepts only exact synthetic reservation and owner approval replies", () => {
  assert.deepEqual(workbench.verifySyntheticDraftReservationReceipt(reservation, preview), reservation);
  for (const changed of [
    { evidence_sha256: amendedSHA }, { account_reference: "acct_other" },
    { invoice_number: "BHG-wrong" }, { provider_contacted: true },
    { provider_invoice_id: "must not be returned" },
  ]) {
    assert.throws(() => workbench.verifySyntheticDraftReservationReceipt({ ...reservation, ...changed }, preview), /exact local review-only reservation/);
  }
  const review = { operation_id: operationID, account_reference: accountReference };
  assert.deepEqual(workbench.verifySyntheticDraftApprovalReceipt(approval, review), approval);
  for (const changed of [
    { account_reference: "acct_other" }, { provider_contacted: true },
    { dispatch_readiness: { ...approval.dispatch_readiness, provider_writes_enabled: true } },
    { dispatch_readiness: { ...approval.dispatch_readiness, operation: "invoice.send" } },
    { provider_invoice_id: "must not be returned" },
  ]) {
    assert.throws(() => workbench.verifySyntheticDraftApprovalReceipt({ ...approval, ...changed }, review), /durable exact approval/);
  }
});

test("rendered Workbench distinguishes Watch impact, stale approval, UNKNOWN readback, and verified draft receipt", async () => {
  const requests = [];
  const changedImpact = {
    content_status: "changed",
    baseline: { id: "src_synthetic_a", sha256: sourceSHA },
    comparison: { id: "src_synthetic_b", sha256: amendedSHA },
    affected_operations: [{ operation_id: operationID }],
  };
  const approvedHTML = renderStatus(operation("approved", "pending"), null);
  assert.match(approvedHTML, /Exact owner approval is saved locally/);
  assert.match(approvedHTML, /provider dispatch remains disabled/);

  const staleReadback = await workbench.readWorkbenchExactApprovalReadiness(operationID, {
    now,
    fetcher: async (url, init) => {
      requests.push({ url, method: init.method });
      return jsonResponse({
        operation_id: operationID, account_reference: accountReference,
        status: "stale", current: false, owner_proof_verified: true,
        approval_id: approval.approval_id, approved_at: approval.created_at, expires_at: approval.expires_at,
        checked_at: "2026-11-08T11:59:00Z",
        blockers: ["Approved source evidence was superseded; this approval is stale."],
        read_only: true, provider_writes_enabled: false,
      });
    },
  });
  const staleHTML = renderStatus(operation("revoked", "blocked"), changedImpact, staleReadback);
  assert.match(staleHTML, /src_synthetic_a/);
  assert.match(staleHTML, /src_synthetic_b/);
  assert.match(staleHTML, /This comparison alone does not revoke approval/);
  assert.match(staleHTML, /authoritative readback marks this exact approval stale/);
  assert.doesNotMatch(staleHTML, /<button|<form|<input/i);
  assert.deepEqual(requests, [{ url: `/api/v1/execution/operations/${operationID}/approval-readiness`, method: "GET" }]);

  // This UNKNOWN fixture models the state after an ambiguous DRAFT create.
  // The mounted recovery consumer can only request read-only reconciliation.
  const unknown = operation("consumed", "unknown", { attempt_status: "unknown", payload_sha256: payloadSHA });
  const unknownHTML = renderStatus(unknown);
  assert.match(unknownHTML, /Do not create another draft/);
  assert.match(unknownHTML, /explicit read-only reconciliation/);
  assert.doesNotMatch(unknownHTML, /<button|<form|<input/i);
  const readback = await reconciliation.requestPayPalDraftReconciliation(unknown, true, {
    fetcher: async (url, init) => {
      requests.push({ url, method: init.method, body: JSON.parse(init.body) });
      return jsonResponse({ operation_id: operationID, status: "verified", read_only: true, provider_state_change_attempted: false });
    },
  });
  assert.equal(readback.status, "verified");
  assert.deepEqual(requests[1], {
    url: `/api/v1/execution/operations/${operationID}/reconcile`, method: "POST", body: { confirm: true },
  });
  assert.equal(requests.some(({ url }) => /\/create|\/dispatch|\/send|\/payment/.test(url)), false);

  const verified = operation("consumed", "verified", {
    payload_sha256: payloadSHA, receipt_id: `rcp_${"c".repeat(32)}`, receipt_sha256: receiptSHA,
  });
  const savedResult = await resultReview.requestVerifiedResultReview(operationID, async (url, init) => {
    requests.push({ url, method: init.method, body: JSON.parse(init.body) });
    return jsonResponse({
      operation_id: operationID, operation_type: "invoice.draft.create", environment: "sandbox",
      account_reference: accountReference,
      payload_sha256: payloadSHA,
      payload: {
        detail: { invoice_number: preview.preview.candidate_invoice_number, invoice_date: "2026-11-08",
          currency_code: "USD", payment_term: { term_type: "DUE_ON_RECEIPT" } },
        invoicer: { name: { given_name: "Synthetic", surname: "Sender" }, email_address: "sender@example.test", business_name: "Synthetic Services" },
        primary_recipients: [{ billing_info: { name: { given_name: "Synthetic", surname: "Recipient" }, email_address: "recipient@example.test" } }],
        items: [{ name: "Consulting", description: "Synthetic service", quantity: "1",
          unit_amount: { currency_code: "USD", value: "50.00" }, unit_of_measure: "HOUR" }],
      },
      evidence_sha256: evidenceSHA,
      evidence: [{ assertion_id: "ast_synthetic_1", version: 1, project_id: "project-synthetic", agreement_id: "agreement-synthetic",
        predicate: "Hourly rate", value: "USD 50.00", source_id: "src_synthetic_a", source_sha256: sourceSHA,
        span_start_byte: 0, span_end_byte: new TextEncoder().encode(sourceQuote).length, quote: sourceQuote }],
      authorization_status: "consumed", execution_status: "verified", synthetic_only_confirmed: true,
      receipt_id: verified.receipt_id, receipt_sha256: receiptSHA, receipt_created_at: "2026-11-08T12:00:00Z",
      receipt_chain_verified: true, provider_writes_enabled: false, historical_snapshot: true, read_only: true,
    });
  }, undefined, accountReference, {
    expectedPayloadSHA256: payloadSHA, expectedReceiptID: verified.receipt_id, expectedReceiptSHA256: receiptSHA,
  });
  assert.deepEqual(requests[2], {
    url: `/api/v1/execution/operations/${operationID}/result-review`, method: "POST", body: { confirm_sensitive_review: true },
  });
  const receiptHTML = renderToStaticMarkup(React.createElement(resultReview.VerifiedResultReviewReceipt, { review: savedResult }));
  assert.equal(savedResult.receipt_id, verified.receipt_id);
  assert.equal(savedResult.evidence_sha256, evidenceSHA);
  assert.equal(savedResult.evidence[0].source_sha256, sourceSHA);
  assert.match(receiptHTML, /Verified synthetic invoice result/);
  assert.match(receiptHTML, /Synthetic agreement says USD 50\.00/);
  assert.match(receiptHTML, new RegExp(verified.receipt_id));
  assert.equal(requests.some(({ url }) => /\/create|\/dispatch|\/send|\/payment/.test(url)), false);
  const verifiedHTML = renderStatus(verified, null, undefined, true);
  assert.match(verifiedHTML, /invoice-draft readback and receipt were verified/);
  assert.match(verifiedHTML, new RegExp(receiptSHA));
  assert.match(verifiedHTML, /does not establish payment/);
  assert.match(renderStatus(verified, null, undefined, false), /cannot be relied on until the local receipt chain/);
});
