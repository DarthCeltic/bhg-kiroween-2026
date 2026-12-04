import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let reviewModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  reviewModule = await vite.ssrLoadModule("/src/components/VerifiedResultReviewPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const operationID = `op_${"a".repeat(32)}`;
const sourceQuote = "USD 50.00 per hour";

function result(overrides = {}) {
  return {
    operation_id: operationID,
    operation_type: "invoice.draft.create",
    environment: "sandbox",
    payload_sha256: "a".repeat(64),
    payload: {
      detail: {
        invoice_number: "INV-SYNTHETIC-0001",
        invoice_date: "2026-11-05",
        currency_code: "USD",
        memo: "Synthetic rehearsal",
        payment_term: { term_type: "DUE_ON_RECEIPT" },
      },
      invoicer: {
        name: { given_name: "Synthetic", surname: "Sender" },
        email_address: "sender@example.test",
        business_name: "Synthetic Services",
      },
      primary_recipients: [{ billing_info: {
        name: { given_name: "Synthetic", surname: "Recipient" },
        email_address: "recipient@example.test",
      } }],
      items: [{
        name: "Consulting",
        description: "Synthetic service",
        quantity: "1",
        unit_amount: { currency_code: "USD", value: "50.00" },
        unit_of_measure: "HOUR",
      }],
    },
    evidence_sha256: "b".repeat(64),
    evidence: [{
      assertion_id: "ast_synthetic_1",
      version: 2,
      project_id: "project-synthetic",
      agreement_id: "agreement-synthetic",
      predicate: "Hourly rate",
      value: "USD 50.00 per hour",
      valid_from: "2026-01-01",
      source_id: "src_synthetic_1",
      source_sha256: "c".repeat(64),
      span_start_byte: 10,
      span_end_byte: 10 + new TextEncoder().encode(sourceQuote).length,
      quote: sourceQuote,
    }],
    authorization_status: "consumed",
    execution_status: "verified",
    synthetic_only_confirmed: true,
    receipt_id: "rcp_synthetic_1",
    receipt_sha256: "d".repeat(64),
    receipt_created_at: "2026-11-05T17:00:00Z",
    receipt_chain_verified: true,
    provider_writes_enabled: false,
    historical_snapshot: true,
    read_only: true,
    ...overrides,
  };
}

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

test("result response accepts only the exact read-only synthetic receipt contract", () => {
  const checked = reviewModule.validateVerifiedResultReview(operationID, result());
  assert.equal(checked.operation_id, operationID);
  assert.equal(checked.receipt_chain_verified, true);
  assert.equal(checked.provider_writes_enabled, false);
  assert.equal(checked.evidence[0].quote, sourceQuote);

  const optionalDescription = result();
  delete optionalDescription.payload.items[0].description;
  assert.equal(reviewModule.validateVerifiedResultReview(operationID, optionalDescription).payload.items[0].description, undefined);

  assert.throws(() => reviewModule.validateVerifiedResultReview(`op_${"b".repeat(32)}`, result()), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result({ provider_writes_enabled: true })), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result({ receipt_chain_verified: false })), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result({ execution_status: "unknown" })), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, { ...result(), raw_provider_response: { id: "leak" } }), /complete, read-only synthetic result/);
  assert.throws(() => reviewModule.validateVerifiedResultReview(operationID, result({ evidence: [{ ...result().evidence[0], span_end_byte: 100 }] })), /malformed or incomplete source evidence/);
});

test("result review request is a same-origin exact-operation POST after explicit UI confirmation", async () => {
  let received;
  const checked = await reviewModule.requestVerifiedResultReview(operationID, async (url, init) => {
    received = { url, init };
    return jsonResponse(result());
  });
  assert.equal(checked.operation_id, operationID);
  assert.equal(received.url, `/api/v1/execution/operations/${operationID}/result-review`);
  assert.equal(received.init.method, "POST");
  assert.equal(received.init.credentials, "same-origin");
  assert.equal(received.init.cache, "no-store");
  assert.equal(received.init.headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(received.init.body), { confirm_sensitive_review: true });
  assert.equal(received.init.signal, undefined);

  let called = false;
  await assert.rejects(reviewModule.requestVerifiedResultReview("operation supplied by untrusted text", async () => {
    called = true;
    return jsonResponse(result());
  }), /exact operation ID is invalid/);
  assert.equal(called, false);
});

test("failed, malformed, and unavailable reads return no result data", async () => {
  await assert.rejects(reviewModule.requestVerifiedResultReview(operationID, async () => jsonResponse({ error: "private details" }, 409)), /receipt chain.*hidden/);
  await assert.rejects(reviewModule.requestVerifiedResultReview(operationID, async () => new Response("not json", { status: 200 })), /malformed result data/);
  await assert.rejects(reviewModule.requestVerifiedResultReview(operationID, async () => { throw new Error("network details"); }), /No stored result details are shown/);
});

test("refresh clears prior detail immediately and stale operation results cannot reappear", () => {
  const initial = { operationID, generation: 0, status: "idle", review: null, error: "" };
  const oldReview = reviewModule.validateVerifiedResultReview(operationID, result());
  const ready = reviewModule.reduceVerifiedResultReview(initial, { type: "success", operationID, generation: 0, review: oldReview });
  assert.equal(ready.status, "ready");
  assert.ok(ready.review);

  const refreshing = reviewModule.reduceVerifiedResultReview(ready, { type: "begin", operationID, generation: 1 });
  assert.equal(refreshing.status, "loading");
  assert.equal(refreshing.review, null);
  const failed = reviewModule.reduceVerifiedResultReview(refreshing, { type: "failure", operationID, generation: 1, error: "receipt integrity failed" });
  assert.equal(failed.status, "error");
  assert.equal(failed.review, null);

  const retrying = reviewModule.reduceVerifiedResultReview(failed, { type: "begin", operationID, generation: 2 });
  const recovered = reviewModule.reduceVerifiedResultReview(retrying, { type: "success", operationID, generation: 2, review: oldReview });
  assert.equal(recovered.status, "ready");
  assert.equal(recovered.review, oldReview);
  assert.equal(reviewModule.currentVerifiedResultReview(recovered, operationID, true), oldReview);
  assert.equal(reviewModule.currentVerifiedResultReview(recovered, operationID, false), null);
  assert.equal(reviewModule.currentVerifiedResultReview(recovered, `op_${"b".repeat(32)}`, true), null);
  assert.equal(reviewModule.reduceVerifiedResultReview(recovered, { type: "failure", operationID, generation: 1, error: "late old failure" }), recovered);

  const nextOperation = `op_${"b".repeat(32)}`;
  const selected = reviewModule.reduceVerifiedResultReview(recovered, { type: "select", operationID: nextOperation, generation: 3 });
  assert.equal(selected.review, null);
  assert.equal(reviewModule.reduceVerifiedResultReview(selected, { type: "success", operationID, generation: 2, review: oldReview }), selected);
  assert.equal(reviewModule.canApplyVerifiedResultReviewResponse(operationID, nextOperation, 2, 3), false);
});

test("panel requires owner availability and deliberate confirmation before showing any saved details", () => {
  const locked = renderToStaticMarkup(React.createElement(reviewModule.default, {
    operationID,
    sensitiveAuthorizationAvailable: false,
  }));
  assert.match(locked, /protected owner-review boundary is unavailable/);
  assert.match(locked, /disabled=""/);
  assert.doesNotMatch(locked, /INV-SYNTHETIC|recipient@example\.test|USD 50\.00 per hour/);

  const ready = reviewModule.validateVerifiedResultReview(operationID, result());
  const receipt = renderToStaticMarkup(React.createElement(reviewModule.VerifiedResultReviewReceipt, { review: ready }));
  assert.match(receipt, /historical, read-only synthetic snapshot/i);
  assert.match(receipt, /not independent proof of a live PayPal result/);
  assert.match(receipt, /<details>/);
  assert.doesNotMatch(receipt, /<button[^>]*>[^<]*(?:Approve|Send|Dispatch)/i);
});
