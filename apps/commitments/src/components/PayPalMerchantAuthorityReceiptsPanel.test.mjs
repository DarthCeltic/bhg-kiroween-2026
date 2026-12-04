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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalMerchantAuthorityReceiptsPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function reference(prefix, digit, sequence) {
  return {
    receipt_id: `${prefix}_${digit.repeat(32)}`,
    evidence_sha256: digit.repeat(64),
    history_sequence: sequence,
    history_event_sha256: "f".repeat(64),
  };
}

function receiptSnapshot(state = "owner_attested_current", options = {}) {
  const permission = options.permission === false ? null : reference("pmp", "c", 3);
  const revocation = options.revocation ? reference("pvr", "d", 4) : null;
  const dependencies = [permission, revocation].filter(Boolean);
  const now = Date.now();
  return {
    state,
    checked_at: new Date(now - 60_000).toISOString(),
    fresh_until: new Date(now + (state === "stale" ? -120_000 : 600_000)).toISOString(),
    permission_receipt: permission,
    revocation_receipt: revocation,
    evidence_dependencies: dependencies,
    source_errors: options.sourceErrors ?? [],
    blockers: ["synthetic secret should not be rendered"],
    gate_status: "not_qualified",
    owner_attestation_only: permission !== null,
    provider_role_verified: false,
    provider_writes_enabled: false,
    read_only: true,
    account_id: "synthetic-private-account-should-not-render",
    credential_fingerprint_sha256: "synthetic-private-credential-should-not-render",
  };
}

function renderState(state) {
  return renderToStaticMarkup(React.createElement(panelModule.PayPalMerchantAuthorityReceiptsPanelContent, { state }));
}

function assertClosedBoundary(html) {
  assert.match(html, /does not verify PayPal/);
  assert.match(html, /Provider-permission gate<\/dt><dd>Not qualified/);
  assert.match(html, /Provider writes<\/dt><dd>Disabled/);
  assert.doesNotMatch(html, /Approve|Send invoice|Dispatch/);
  assert.doesNotMatch(html, /synthetic-private-account|synthetic-private-credential|synthetic secret should not be rendered/);
}

test("panel starts as a protected read and keeps the owner-only limitation visible", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { fetcher: async () => jsonResponse(receiptSnapshot()) }));
  assert.match(html, /Reading the current receipt/);
  assert.match(html, /Refresh/);
  assertClosedBoundary(html);
});

test("current permission receipt uses a bodyless same-origin no-store GET and renders exact provenance", async () => {
  const calls = [];
  const state = await panelModule.requestPayPalMerchantAuthorityReceipts({
    fetcher: async (input, init = {}) => {
      calls.push({ path: String(input), init });
      return jsonResponse(receiptSnapshot("owner_attested_current"));
    },
  });
  assert.equal(state.kind, "ready");
  assert.equal(state.receipts.state, "owner_attested_current");
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/execution/paypal/merchant-authority-receipts");
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(calls[0].init.body, undefined);
  assert.equal(calls[0].init.headers.Accept, "application/json");

  const html = renderState(state);
  assert.match(html, /Current owner attestation/);
  assert.match(html, /pmp_cccccccccccccccccccccccccccccccc/);
  assert.match(html, /Evidence SHA-256/);
  assert.match(html, /History event 3/);
  assertClosedBoundary(html);
});

test("owner sees the selected direct first-party path and outstanding evidence without opening authority", async () => {
  const state = await panelModule.requestPayPalMerchantAuthorityReceipts({
    fetcher: async () => jsonResponse(receiptSnapshot("owner_attested_current")),
  });
  const html = renderState(state);
  assert.match(html, /Direct first-party Sandbox path selected/);
  assert.match(html, /integration design is direct first-party/);
  assert.match(html, /selected Sandbox business seller and REST app by safe references and fingerprints/);
  assert.match(html, /PayPal-origin record tying that exact app\/client to that merchant(?:&#x27;|')s current direct role and <code>invoice\.draft\.create<\/code> permission/);
  assert.match(html, /Confirm Invoicing is enabled/);
  assert.match(html, /resolve the exact create-scope string/);
  assert.match(html, /After the approved package identifies its callback/);
  assert.match(html, /Select a Sandbox personal buyer account/);
  assert.match(html, /consent to one reviewed Sandbox DRAFT for the corrected synthetic USD 360 case/);
  assert.match(html, /Adapter qualification is a different owner decision and may create up to two Sandbox DRAFTs/);
  assert.match(html, /local owner verification do not establish provider merchant role/);
  assert.match(html, /Provider-permission gate<\/dt><dd>Not qualified/);
  assert.match(html, /Provider writes<\/dt><dd>Disabled/);
  assert.doesNotMatch(html, /Owner decision needed: direct merchant or partner|No authority mode is recorded here/);
  assert.doesNotMatch(html, /<input|<select|name="authority_mode"/i,
    "the read-only panel must not add an authority selector or collect credentials");
  assertClosedBoundary(html);
});

test("expired or missing current receipt deadline cannot appear current on readback or later render", async () => {
  const expired = receiptSnapshot();
  expired.fresh_until = new Date(Date.now() - 1).toISOString();
  for (const body of [expired, { ...receiptSnapshot(), fresh_until: undefined }]) {
    const state = await panelModule.requestPayPalMerchantAuthorityReceipts({ fetcher: async () => jsonResponse(body) });
    assert.equal(state.kind, "error");
    const html = renderState(state);
    assert.match(html, /freshness|closed, read-only contract/i);
    assert.doesNotMatch(html, /Current owner attestation|pmp_cccccc/);
    assertClosedBoundary(html);
  }
  const unavailableCurrent = await panelModule.requestPayPalMerchantAuthorityReceipts({
    fetcher: async () => jsonResponse(receiptSnapshot(), 503),
  });
  assert.equal(unavailableCurrent.kind, "error");
  assert.doesNotMatch(renderState(unavailableCurrent), /Current owner attestation|pmp_cccccc/);

  const retained = await panelModule.requestPayPalMerchantAuthorityReceipts({
    fetcher: async () => jsonResponse(receiptSnapshot()),
  });
  assert.equal(retained.kind, "ready");
  const originalNow = Date.now;
  Date.now = () => Date.parse(retained.receipts.fresh_until) + 1;
  try {
    const html = renderState(retained);
    assert.match(html, /freshness window/i);
    assert.doesNotMatch(html, /Current owner attestation|pmp_cccccc/);
    assertClosedBoundary(html);
  } finally {
    Date.now = originalNow;
  }
});

test("revocation shows both exact references and does not imply external deletion", async () => {
  const state = await panelModule.requestPayPalMerchantAuthorityReceipts({
    fetcher: async () => jsonResponse(receiptSnapshot("revoked", { revocation: true })),
  });
  assert.equal(state.kind, "ready");
  const html = renderState(state);
  assert.match(html, /Owner attestation revoked/);
  assert.match(html, /pmp_cccccccccccccccccccccccccccccccc/);
  assert.match(html, /pvr_dddddddddddddddddddddddddddddddd/);
  assertClosedBoundary(html);
});

test("missing and stale evidence remain distinct plain-language states", async () => {
  const missing = await panelModule.requestPayPalMerchantAuthorityReceipts({
    fetcher: async () => jsonResponse(receiptSnapshot("missing", { permission: false })),
  });
  assert.equal(missing.kind, "ready");
  const missingHTML = renderState(missing);
  assert.match(missingHTML, /Receipt missing/);
  assert.match(missingHTML, /App OAuth scopes and account identity do not prove merchant authority/);
  assert.match(missingHTML, /No merchant-authority receipt reference is available/);
  assertClosedBoundary(missingHTML);

  const stale = await panelModule.requestPayPalMerchantAuthorityReceipts({
    fetcher: async () => jsonResponse(receiptSnapshot("stale")),
  });
  assert.equal(stale.kind, "ready");
  const staleHTML = renderState(stale);
  assert.match(staleHTML, /Evidence is stale/);
  assert.match(staleHTML, /outside the current freshness window/);
  assertClosedBoundary(staleHTML);
});

test("owner gate, missing service, malformed payload and transport failure fail closed", async () => {
  const denied = await panelModule.requestPayPalMerchantAuthorityReceipts({
    fetcher: async () => jsonResponse({ error: "owner verification denied" }, 409),
  });
  assert.equal(denied.kind, "owner-verification-required");
  assert.match(renderState(denied), /Verify the owner session/);
  assert.doesNotMatch(renderState(denied), /Current owner attestation|pmp_/);

  const missingService = await panelModule.requestPayPalMerchantAuthorityReceipts({
    fetcher: async () => jsonResponse(receiptSnapshot("unavailable", { permission: false }), 503),
  });
  assert.equal(missingService.kind, "unavailable");
  assertClosedBoundary(renderState(missingService));

  const malformed = await panelModule.requestPayPalMerchantAuthorityReceipts({
    fetcher: async () => new Response("not-json", { status: 200 }),
  });
  assert.equal(malformed.kind, "error");
  assert.match(renderState(malformed), /No authority conclusion was accepted/);
  assertClosedBoundary(renderState(malformed));

  const failed = await panelModule.requestPayPalMerchantAuthorityReceipts({
    fetcher: async () => { throw new Error("synthetic transport detail"); },
  });
  assert.equal(failed.kind, "error");
  assert.doesNotMatch(renderState(failed), /synthetic transport detail/);
  assertClosedBoundary(renderState(failed));
});

test("open gate claims, mismatched evidence links and wrong receipt identifiers are rejected", async () => {
  for (const mutate of [
    (body) => { body.gate_status = "qualified"; },
    (body) => { body.provider_role_verified = true; },
    (body) => { body.provider_writes_enabled = true; },
    (body) => { body.evidence_dependencies = []; },
    (body) => { body.permission_receipt.receipt_id = "pai_" + "1".repeat(32); },
    (body) => { body.state = "owner_attested_current"; body.revocation_receipt = reference("pvr", "d", 4); body.evidence_dependencies.push(body.revocation_receipt); },
  ]) {
    const body = receiptSnapshot("owner_attested_current");
    mutate(body);
    const state = await panelModule.requestPayPalMerchantAuthorityReceipts({ fetcher: async () => jsonResponse(body) });
    assert.equal(state.kind, "error");
    const html = renderState(state);
    assert.match(html, /closed, read-only contract/);
    assert.doesNotMatch(html, /Current owner attestation|pmp_/);
    assertClosedBoundary(html);
  }
});
