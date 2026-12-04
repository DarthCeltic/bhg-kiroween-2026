import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let moduleUnderTest;
let comparisonModule;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  moduleUnderTest = await vite.ssrLoadModule("/src/SyntheticPayPalReadbackPreview.tsx");
  comparisonModule = await vite.ssrLoadModule("/src/components/PayPalDraftReadbackComparisonPanel.tsx");
});

after(async () => { await vite?.close(); });

function render(state) {
  return renderToStaticMarkup(React.createElement(moduleUnderTest.default, { state, onAction() {} }));
}

test("the mounted preview presents one exact synthetic draft and visible non-provider scenarios", () => {
  const payloadDigest = createHash("sha256").update(JSON.stringify(moduleUnderTest.syntheticPayPalReviewedDraft.payload)).digest("hex");
  assert.equal(moduleUnderTest.syntheticPayPalReviewedDraft.payload_sha256, payloadDigest);
  const html = render("review");
  assert.match(html, /Review the exact draft/);
  assert.match(html, /BHG-2026-0042/);
  assert.match(html, /\$500\.00/);
  assert.match(html, /Synthetic fixture only/);
  assert.match(html, /Show matching DRAFT/);
  assert.match(html, /Show changed field/);
  assert.match(html, /Show uncertain result/);
  assert.doesNotMatch(html, /fetch\(|PayPal API|Create invoice|Send invoice|Record payment/);
});

test("the matching fake response produces only a synthetic read-only comparison receipt", () => {
  const observation = moduleUnderTest.makeSyntheticPayPalObservation("matched");
  const receipt = comparisonModule.comparePayPalDraftReadback(moduleUnderTest.syntheticPayPalReviewedDraft, observation);
  assert.equal(receipt.status, "matched_draft");
  assert.equal(receipt.checks.every((check) => check.matched), true);
  assert.equal(receipt.read_only, true);
  assert.equal(receipt.provider_state_change_attempted, false);
  assert.equal(receipt.durable, false);
  const html = render("matched");
  assert.match(html, /Synthetic DRAFT readback matched/);
  assert.match(html, /not live Sandbox qualification/);
  assert.match(html, /Redacted comparison receipt/);
  assert.match(html, /recipient@example\.test/); // The reviewed fixture is visible so the user can inspect it.
  const receiptHTML = html.slice(html.indexOf('class="bhg-paypal-invoice-read"'));
  assert.doesNotMatch(receiptHTML, /recipient@example\.test|merchant@example\.test|November design review|BHG-2026-0042/);
});

test("a changed reviewed field stays in review and exposes no retry or write action", () => {
  const observation = moduleUnderTest.makeSyntheticPayPalObservation("changed");
  const receipt = comparisonModule.comparePayPalDraftReadback(moduleUnderTest.syntheticPayPalReviewedDraft, observation);
  assert.equal(receipt.status, "review_required");
  assert.ok(receipt.checks.some((check) => check.field === "memo" && !check.matched));
  const html = render("changed");
  assert.match(html, /Draft readback requires review/);
  assert.match(html, /No matching approval or retry is offered/);
  assert.doesNotMatch(html, /Changed after review|Create invoice|Retry create|Send invoice|Record payment/);
});

test("an uncertain lookup has zero exact results and does not create a duplicate action", () => {
  const observation = moduleUnderTest.makeSyntheticPayPalObservation("unknown");
  assert.equal(observation.result_count, 0);
  assert.equal(observation.provider_state_change_attempted, false);
  const receipt = comparisonModule.comparePayPalDraftReadback(moduleUnderTest.syntheticPayPalReviewedDraft, observation);
  assert.equal(receipt.status, "review_required");
  assert.ok(receipt.checks.some((check) => check.field === "one exact invoice result" && !check.matched));
  const html = render("unknown");
  assert.match(html, /Keep the draft in review/);
  assert.doesNotMatch(html, /Create invoice|Retry create/);
});

test("scenario changes are explicit and reset returns to the reviewed draft", () => {
  let state = "review";
  state = moduleUnderTest.advanceSyntheticPayPalPreview(state, "SIMULATE_MATCH");
  assert.equal(state, "matched");
  state = moduleUnderTest.advanceSyntheticPayPalPreview(state, "SIMULATE_CHANGED");
  assert.equal(state, "changed");
  state = moduleUnderTest.advanceSyntheticPayPalPreview(state, "SIMULATE_UNKNOWN");
  assert.equal(state, "unknown");
  state = moduleUnderTest.advanceSyntheticPayPalPreview(state, "RESET");
  assert.equal(state, "review");
});
