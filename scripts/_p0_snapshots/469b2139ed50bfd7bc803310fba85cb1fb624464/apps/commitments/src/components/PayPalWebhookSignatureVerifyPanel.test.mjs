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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalWebhookSignatureVerifyPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function verificationResult(verdict = "verified", reason = "signature_valid_and_transmission_new") {
  return {
    verdict,
    reason,
    synthetic_only: true,
    raw_body_redacted: true,
    certificate: "pinned_synthetic_fixture_certificate",
    certificate_sha256: "a".repeat(64),
    signing_algorithm: "SHA256withRSA",
    timestamp_policy: {
      name: "synthetic-fixed-test-window-unqualified",
      max_past_age_seconds: 300,
      max_future_skew_seconds: 30,
      qualified: false,
    },
    replay_policy: {
      name: "synthetic-in-session-replay-demo-unqualified",
      scope: "bounded_in_process_session_memory",
      retention_seconds: 330,
      capacity_entries: 128,
      qualified: false,
    },
    external_provider_contacted: false,
    provider_writes_attempted: false,
    event_persisted: false,
  };
}

test("panel discloses offline synthetic fixture, raw-body handling, and unqualified policies", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default));
  assert.match(html, /Synthetic demo only/);
  assert.match(html, /form cannot submit event bodies or transmission headers/);
  assert.match(html, /original bytes/);
  assert.match(html, /decimal CRC32/);
  assert.match(html, /SHA256withRSA/);
  assert.match(html, /certificate reference is pinned to a synthetic/);
  assert.match(html, /never fetched/);
  assert.match(html, /PayPal verify endpoint, OAuth, credentials, network, and provider writes are not used/);
  assert.match(html, /Timestamp and replay windows are injected synthetic test policies, marked unqualified/);
  assert.match(html, /clears when the process restarts/);
  assert.match(html, /I confirm this is a fixed synthetic-only verification demonstration/);
  assert.match(html, /disabled/);
  assert.match(html, /not a public receiver or live webhook acceptance/);
  assert.match(html, /not sent to Evidence, wake, or the PayPal ledger/);
});

test("result visibly renders verified and invalid without including event content", () => {
  const verifiedHtml = renderToStaticMarkup(React.createElement(panelModule.PayPalWebhookSignatureVerifyResult, { result: verificationResult() }));
  assert.match(verifiedHtml, />Verified</);
  assert.match(verifiedHtml, /Signature valid for this fixed synthetic sample/);
  assert.match(verifiedHtml, /Pinned test certificate/);
  assert.match(verifiedHtml, /unqualified/);
  assert.match(verifiedHtml, /No/);

  const replayHtml = renderToStaticMarkup(React.createElement(panelModule.PayPalWebhookSignatureVerifyResult, {
    result: verificationResult("invalid", "duplicate_transmission_refused"),
  }));
  assert.match(replayHtml, />Invalid</);
  assert.match(replayHtml, /already verified in this process session; the replay was refused/);
  assert.doesNotMatch(`${verifiedHtml}${replayHtml}`, /SYNTHETIC-EVENT-001|BHG\.SYNTHETIC\.WEBHOOK\.TEST|SYNTHETIC-TX-0001|fixture_marker|transmission-signature/);
});

test("request sends only an allowlisted variant and synthetic confirmation", async () => {
  const calls = [];
  const result = verificationResult("invalid", "signature_or_raw_body_mismatch");
  const fetcher = async (input, init = {}) => {
    calls.push({ path: String(input), init });
    return jsonResponse(result);
  };
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookVerification("send_real", true, { fetcher }), /fixed synthetic verifier demonstrations/);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookVerification("valid", false, { fetcher }), /Confirm the synthetic-only/);
  assert.equal(calls.length, 0);

  const response = await panelModule.requestSyntheticPayPalWebhookVerification("tampered_body", true, { fetcher });
  assert.deepEqual(response, result);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/webhooks/signature/verify-synthetic");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].init.body), {
    variant: "tampered_body",
    confirm_synthetic_only: true,
  });
  assert.doesNotMatch(calls[0].init.body, /raw_body|headers|event_content|transmission_signature/i);
});

test("owner-protection errors surface without showing a verification verdict", async () => {
  const fetcher = async () => jsonResponse({ error: "owner authorization could not be verified" }, 409);
  await assert.rejects(panelModule.requestSyntheticPayPalWebhookVerification("valid", true, { fetcher }), /owner authorization could not be verified/);
});
