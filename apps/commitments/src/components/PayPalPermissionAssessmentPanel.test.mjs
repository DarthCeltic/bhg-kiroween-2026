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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalPermissionAssessmentPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function assessmentSnapshot(outcome = "missing", sourceErrors = []) {
  const identityReference = {
    receipt_id: "pai_0123456789abcdef0123456789abcdef",
    evidence_sha256: "a".repeat(64),
    history_sequence: 1,
    history_event_sha256: "b".repeat(64),
  };
  const scopeReference = {
    receipt_id: "psc_0123456789abcdef0123456789abcdef",
    evidence_sha256: "c".repeat(64),
    history_sequence: 2,
    history_event_sha256: "d".repeat(64),
  };
  return {
    assessment: {
      gate_code: "provider_permission",
      evidence_type: "paypal_connected_account_permission",
      evaluator_id: "paypal_account_permission_v1",
      outcome,
      reason: "Synthetic API reason. This is not displayed by the panel.",
      blockers: ["synthetic-client-secret-should-never-render"],
      checked_at: "2026-11-04T18:00:00Z",
      evidence_references: [identityReference, scopeReference],
      evidence_sha256: "e".repeat(64),
      read_only: true,
      provider_writes_enabled: false,
      credential_fingerprint_sha256: "synthetic-credential-fingerprint-should-never-render",
    },
    gate_status: "not_qualified",
    evidence_dependencies: [identityReference, scopeReference],
    source_errors: sourceErrors,
    first_party_read_binding: {
      outcome: "missing",
      reason: "The first-party seller/app read binding is incomplete.",
      blockers: ["A protected owner-reviewed dashboard artifact is not retained.", "A bounded exact-invoice GET receipt is not retained."],
      checked_at: "2026-11-04T18:00:00Z",
      evidence_references: [identityReference, scopeReference],
      evidence_sha256: "f".repeat(64),
      read_evidence_sufficient: false,
      invoice_read_scope_observed: true,
      invoice_readwrite_scope_observed: false,
      write_authority_verified: false,
      dispatch_gate_qualified: false,
      provider_writes_enabled: false,
    },
    provider_writes_enabled: false,
    account_id: "synthetic-private-account-should-never-render",
    client_secret: "synthetic-client-secret-should-never-render",
  };
}

function renderState(state) {
  return renderToStaticMarkup(React.createElement(panelModule.PayPalPermissionAssessmentPanelContent, { state }));
}

function assertPermanentBoundary(html) {
  assert.match(html, /Provider gate: Not qualified/);
  assert.match(html, /Provider writes: Disabled/);
  assert.match(html, /cannot qualify or change dispatch gates/);
  assert.match(html, /ten-minute v1 freshness profile for this advisory check only/);
}

test("panel begins with loading state and permanent closed-gate disclosure", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { fetcher: async () => jsonResponse(assessmentSnapshot()) }));
  assert.match(html, /Checking local permission evidence/);
  assert.match(html, /This owner-verified read checks the current service-owned identity/);
  assert.match(html, /Checking\.\.\.<\/button>/);
  assert.match(html, /disabled=""/);
  assertPermanentBoundary(html);
});

test("current advisory evidence is read with a bodyless same-origin GET and secrets stay hidden", async () => {
  const calls = [];
  const snapshot = assessmentSnapshot("evidence_sufficient");
  const state = await panelModule.requestPayPalPermissionAssessment({
    fetcher: async (input, init = {}) => {
      calls.push({ path: String(input), init });
      return jsonResponse(snapshot);
    },
  });

  assert.equal(state.kind, "ready");
  assert.equal(state.assessment.outcome, "evidence_sufficient");
  assert.equal(state.assessment.firstPartyReadBinding?.outcome, "missing");
  assert.equal(state.assessment.firstPartyReadBinding?.evidenceReferenceCount, 2);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/permission-assessment");
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(calls[0].init.body, undefined);
  assert.equal(calls[0].init.headers.Accept, "application/json");

  const html = renderState(state);
  assert.match(html, /Advisory evidence is current/);
  assert.match(html, /retained evidence meets this advisory assessment profile/);
  assert.match(html, /First-party seller\/app read binding · Evidence is missing/);
  assert.match(html, /protected owner-reviewed dashboard artifact is not retained/);
  assert.match(html, /exact-invoice GET receipt is not retained/);
  assertPermanentBoundary(html);
  assert.doesNotMatch(html, /synthetic-private-account|synthetic-client-secret|credential-fingerprint|evidence_sha256|receipt_id/);
});

test("missing first-party composite is shown as not assessed with the provider gate closed", async () => {
  const body = assessmentSnapshot("missing");
  delete body.first_party_read_binding;
  const state = await panelModule.requestPayPalPermissionAssessment({
    fetcher: async () => jsonResponse(body),
  });
  assert.equal(state.kind, "ready");
  assert.equal(state.assessment.firstPartyReadBinding, undefined);
  const html = renderState(state);
  assert.match(html, /First-party seller\/app read binding .* Not assessed/);
  assert.match(html, /Treat seller\/app read evidence as insufficient/);
  assert.match(html, /provider gate remains not qualified and provider writes remain disabled/);
  assertPermanentBoundary(html);
});

test("missing account-level permission and stale receipts render plain-language blockers", async () => {
  const missing = await panelModule.requestPayPalPermissionAssessment({
    fetcher: async () => jsonResponse(assessmentSnapshot("missing", [
      { source: "merchant_permission_receipt", code: "contract_missing" },
    ])),
  });
  assert.equal(missing.kind, "ready");
  const missingHTML = renderState(missing);
  assert.match(missingHTML, /Evidence is missing/);
  assert.match(missingHTML, /No supported account-level merchant-permission receipt is available/);
  assert.match(missingHTML, /App scopes and account identity alone do not prove merchant authority/);
  assertPermanentBoundary(missingHTML);

  const stale = await panelModule.requestPayPalPermissionAssessment({
    fetcher: async () => jsonResponse(assessmentSnapshot("stale", [
      { source: "account_identity_receipt", code: "stale" },
      { source: "app_scope_receipt", code: "stale" },
    ])),
  });
  assert.equal(stale.kind, "ready");
  const staleHTML = renderState(stale);
  assert.match(staleHTML, /Evidence is stale/);
  assert.match(staleHTML, /account identity receipt is older than this advisory policy allows/);
  assert.match(staleHTML, /app-scope receipt is older than this advisory policy allows/);
  assertPermanentBoundary(staleHTML);
});

test("structured 503 renders unavailable with the gate still closed", async () => {
  const state = await panelModule.requestPayPalPermissionAssessment({
    fetcher: async () => jsonResponse(assessmentSnapshot("unavailable", [
      { source: "execution_ledger", code: "quarantined" },
    ]), 503),
  });
  assert.equal(state.kind, "unavailable");
  const html = renderState(state);
  assert.match(html, /Assessment unavailable/);
  assert.match(html, /The local execution ledger is quarantined/);
  assertPermanentBoundary(html);
});

test("owner-verification 409 explains the protected read without showing an outcome", async () => {
  const state = await panelModule.requestPayPalPermissionAssessment({
    fetcher: async () => jsonResponse({ error: "sensitive owner action could not be verified" }, 409),
  });
  assert.equal(state.kind, "owner-verification-required");
  const html = renderState(state);
  assert.match(html, /Owner verification is required/);
  assert.doesNotMatch(html, /Evidence outcome|Evidence is missing/);
  assertPermanentBoundary(html);
});

test("malformed JSON and failed fetch surface safe errors", async () => {
  const malformed = await panelModule.requestPayPalPermissionAssessment({
    fetcher: async () => new Response("not-json", { status: 200 }),
  });
  assert.equal(malformed.kind, "error");
  const malformedHTML = renderState(malformed);
  assert.match(malformedHTML, /unreadable response/);
  assertPermanentBoundary(malformedHTML);

  const failed = await panelModule.requestPayPalPermissionAssessment({
    fetcher: async () => { throw new Error("synthetic transport failure"); },
  });
  assert.equal(failed.kind, "error");
  const failedHTML = renderState(failed);
  assert.match(failedHTML, /could not be reached/);
  assert.doesNotMatch(failedHTML, /synthetic transport failure/);
  assertPermanentBoundary(failedHTML);
});

test("qualified or write-enabled response claims are rejected", async () => {
  for (const mutate of [
    (body) => { body.gate_status = "qualified"; },
    (body) => { body.provider_writes_enabled = true; },
    (body) => { body.assessment.provider_writes_enabled = true; },
    (body) => { body.assessment.read_only = false; },
    (body) => { body.first_party_read_binding.write_authority_verified = true; },
    (body) => { body.first_party_read_binding.dispatch_gate_qualified = true; },
    (body) => { body.first_party_read_binding.provider_writes_enabled = true; },
    (body) => { body.first_party_read_binding.read_evidence_sufficient = true; },
  ]) {
    const body = assessmentSnapshot("evidence_sufficient");
    mutate(body);
    const state = await panelModule.requestPayPalPermissionAssessment({ fetcher: async () => jsonResponse(body) });
    assert.equal(state.kind, "error");
    const html = renderState(state);
    assert.match(html, /conflicted with the required closed-gate policy/);
    assertPermanentBoundary(html);
    assert.doesNotMatch(html, /Evidence outcome|Advisory evidence is current/);
  }
});
