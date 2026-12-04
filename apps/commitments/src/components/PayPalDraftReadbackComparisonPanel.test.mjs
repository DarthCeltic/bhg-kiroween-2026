import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let moduleUnderTest;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  moduleUnderTest = await vite.ssrLoadModule("/src/components/PayPalDraftReadbackComparisonPanel.tsx");
});

after(async () => { await vite?.close(); });

const operationID = `op_${"a".repeat(32)}`;
const accountReference = "acct-0123456789abcdef";
const providerID = "INV2-SYNTHETIC-READBACK-001";
const recipientEmail = "synthetic-recipient@example.test";
const merchantEmail = "synthetic-merchant@example.test";

function reviewedDraft() {
  return {
    operation_id: operationID, account_reference: accountReference,
    payload_sha256: "1".repeat(64), expected_provider_id: providerID,
    payload: {
      detail: { invoice_number: `BHG-${"a".repeat(20)}`, invoice_date: "2026-11-08",
        currency_code: "USD", memo: "Synthetic consulting milestone", payment_term: { term_type: "DUE_ON_RECEIPT" } },
      invoicer: { email_address: merchantEmail, business_name: "Synthetic Merchant",
        name: { given_name: "Casey", surname: "Merchant" } },
      primary_recipients: [{ billing_info: { email_address: recipientEmail,
        name: { given_name: "Avery", surname: "Client" } } }],
      items: [{ name: "Synthetic service", description: "Two hours", quantity: "2",
        unit_amount: { currency_code: "USD", value: "75.25" }, unit_of_measure: "HOURS" }],
    },
  };
}

function providerObservation(review = reviewedDraft()) {
  const invoice = structuredClone(review.payload);
  invoice.id = providerID;
  invoice.status = "DRAFT";
  invoice.amount = { currency_code: "USD", value: "150.50" };
  return {
    operation_id: operationID, account_reference: accountReference,
    requested_provider_id: providerID, result_count: 1, invoice,
    duplicate_fields_detected: false, read_only: true,
    provider_state_change_attempted: false, synthetic_fake: true,
  };
}

function render(review, observation) {
  return renderToStaticMarkup(React.createElement(moduleUnderTest.default, { review, observation }));
}

test("fake provider-shaped DRAFT readback matches every reviewed field and renders a redacted receipt", () => {
  const review = reviewedDraft();
  const observed = providerObservation(review);
  observed.invoice.items[0].unit_amount.value = "75.250"; // Same integer minor units.
  const receipt = moduleUnderTest.comparePayPalDraftReadback(review, observed);
  assert.equal(receipt.status, "matched_draft");
  assert.equal(receipt.checks.every((check) => check.matched), true);
  assert.equal(receipt.read_only, true);
  assert.equal(receipt.provider_state_change_attempted, false);
  assert.equal(receipt.durable, false);
  for (const field of ["operation and account binding", "provider invoice ID", "DRAFT status",
    "merchant email", "recipient email", "line 1 unit amount", "total amount"]) {
    assert.ok(receipt.checks.some((check) => check.field === field && check.matched), field);
  }
  const html = render(review, observed);
  assert.match(html, /Synthetic DRAFT readback matched/);
  assert.match(html, /Redacted comparison receipt/);
  assert.match(html, /response-only, not durable/);
  assert.doesNotMatch(html, /synthetic-recipient@example\.test|synthetic-merchant@example\.test|Synthetic consulting milestone|Two hours|INV2-SYNTHETIC-READBACK-001/);
  assert.doesNotMatch(html, /<button|<form|<a /);
});

test("each changed or missing provider field requires review without exposing values", () => {
  const cases = [
    ["invoice number", (invoice) => { invoice.detail.invoice_number = "BHG-OTHER"; }],
    ["invoice date", (invoice) => { delete invoice.detail.invoice_date; }],
    ["currency", (invoice) => { invoice.detail.currency_code = "EUR"; }],
    ["memo", (invoice) => { delete invoice.detail.memo; }],
    ["payment term", (invoice) => { invoice.detail.payment_term.term_type = "NET_30"; }],
    ["merchant email", (invoice) => { invoice.invoicer.email_address = "other@example.test"; }],
    ["merchant business", (invoice) => { delete invoice.invoicer.business_name; }],
    ["merchant given name", (invoice) => { invoice.invoicer.name.given_name = "Other"; }],
    ["merchant surname", (invoice) => { invoice.invoicer.name.surname = "Other"; }],
    ["recipient email", (invoice) => { invoice.primary_recipients[0].billing_info.email_address = "other@example.test"; }],
    ["recipient given name", (invoice) => { delete invoice.primary_recipients[0].billing_info.name.given_name; }],
    ["recipient surname", (invoice) => { invoice.primary_recipients[0].billing_info.name.surname = "Other"; }],
    ["line 1 name", (invoice) => { invoice.items[0].name = "Other"; }],
    ["line 1 description", (invoice) => { delete invoice.items[0].description; }],
    ["line 1 quantity", (invoice) => { invoice.items[0].quantity = "3"; }],
    ["line 1 unit of measure", (invoice) => { invoice.items[0].unit_of_measure = "EACH"; }],
    ["line 1 currency", (invoice) => { invoice.items[0].unit_amount.currency_code = "EUR"; }],
    ["line 1 unit amount", (invoice) => { invoice.items[0].unit_amount.value = "75.26"; }],
    ["total currency", (invoice) => { invoice.amount.currency_code = "EUR"; }],
    ["total amount", (invoice) => { invoice.amount.value = "150.51"; }],
  ];
  for (const [field, mutate] of cases) {
    const review = reviewedDraft();
    const observed = providerObservation(review);
    mutate(observed.invoice);
    const receipt = moduleUnderTest.comparePayPalDraftReadback(review, observed);
    assert.equal(receipt.status, "review_required", field);
    assert.ok(receipt.checks.some((check) => check.field === field && !check.matched), field);
    const html = render(review, observed);
    assert.match(html, /Draft readback requires review/);
    assert.doesNotMatch(html, /other@example\.test|synthetic-recipient@example\.test|synthetic-merchant@example\.test|BHG-OTHER/);
    assert.doesNotMatch(html, /<button|<form|<a /);
  }
});

test("duplicate matches or recipients, account drift, wrong ID, and non-DRAFT state stay review-required", () => {
  const cases = [
    ["one exact invoice result", (observed) => { observed.result_count = 2; }],
    ["one recipient", (observed) => { observed.invoice.primary_recipients.push(structuredClone(observed.invoice.primary_recipients[0])); }],
    ["line count", (observed) => { observed.invoice.items.push(structuredClone(observed.invoice.items[0])); }],
    ["operation and account binding", (observed) => { observed.account_reference = "acct-fedcba9876543210"; }],
    ["operation and account binding", (observed) => { observed.requested_provider_id = "INV2-OTHER"; }],
    ["provider invoice ID", (observed) => { observed.invoice.id = "INV2-OTHER"; }],
    ["DRAFT status", (observed) => { observed.invoice.status = "SENT"; }],
    ["read-only synthetic observation", (observed) => { observed.provider_state_change_attempted = true; }],
    ["no duplicate provider fields", (observed) => { observed.duplicate_fields_detected = true; }],
  ];
  for (const [field, mutate] of cases) {
    const review = reviewedDraft();
    const observed = providerObservation(review);
    mutate(observed);
    const receipt = moduleUnderTest.comparePayPalDraftReadback(review, observed);
    assert.equal(receipt.status, "review_required", field);
    assert.ok(receipt.checks.some((check) => check.field === field && !check.matched), field);
  }
});

test("missing reviewed identity or provider invoice never becomes a matching draft", () => {
  const review = reviewedDraft();
  for (const changed of [
    { account_reference: undefined }, { account_reference: "merchant@example.test" },
    { payload_sha256: undefined }, { expected_provider_id: undefined }, { operation_id: "other operation" },
  ]) {
    const candidate = { ...review, ...changed };
    const receipt = moduleUnderTest.comparePayPalDraftReadback(candidate, providerObservation(review));
    assert.equal(receipt.status, "review_required");
    assert.ok(receipt.checks.some((check) => check.field === "review identity" && !check.matched));
    assert.doesNotMatch(render(candidate, providerObservation(review)), /merchant@example\.test|other operation/);
  }
  const missingInvoice = providerObservation(review);
  missingInvoice.invoice = null;
  assert.equal(moduleUnderTest.comparePayPalDraftReadback(review, missingInvoice).status, "review_required");
});

test("fake provider is read once and the comparison exposes no create or retry action", async () => {
  const calls = [];
  const fakeProvider = {
    async getDraft(id) {
      calls.push({ method: "GET", id });
      return providerObservation();
    },
  };
  const observation = await fakeProvider.getDraft(providerID);
  const html = render(reviewedDraft(), observation);
  assert.match(html, /Synthetic DRAFT readback matched/);
  assert.deepEqual(calls, [{ method: "GET", id: providerID }]);
  assert.doesNotMatch(html, /<button|<form|<a /);
  assert.equal(calls.some((call) => call.method !== "GET"), false);
});
