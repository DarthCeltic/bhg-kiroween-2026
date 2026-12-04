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
  panelModule = await vite.ssrLoadModule("/src/components/PayPalSandboxIdentityStatusPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const checkedAt = "2026-11-07T12:00:00.000Z";
const now = new Date("2026-11-07T12:04:00.000Z");

function identityStatus(overrides = {}) {
  return {
    check_id: `pai_${"a".repeat(32)}`,
    checked_at: checkedAt,
    account_reference: `acct-${"b".repeat(16)}`,
    account_type: "BUSINESS",
    verified_account: true,
    evidence_sha256: "c".repeat(64),
    ...overrides,
  };
}

function snapshot(overrides = {}) {
  return {
    configured: true,
    redirect_configured: true,
    ledger_quarantined: false,
    status: identityStatus(),
    ...overrides,
  };
}

function render(state, onRefresh = undefined) {
  return renderToStaticMarkup(React.createElement(panelModule.PayPalSandboxIdentityStatusPanelContent, { state, onRefresh }));
}

function assertClosedBoundary(html) {
  assert.match(html, /Environment<\/dt><dd>PayPal Sandbox/);
  assert.match(html, /Provider-permission gate<\/dt><dd>Not qualified/);
  assert.match(html, /Provider writes<\/dt><dd>Disabled/);
  assert.match(html, /does not prove first-party ownership or an administrator role, merchant authority, partner eligibility, or permission to write/);
  assert.match(html, /Partner onboarding and partner eligibility are not part of this workflow/);
  assert.doesNotMatch(html, /Approve|Send invoice|Dispatch|partner referral/);
}

test("current verified BUSINESS receipt is service-bound to the fixed Sandbox status and remains evidence only", () => {
  const state = panelModule.assessPayPalSandboxIdentitySnapshot(snapshot(), now);
  assert.equal(state.kind, "ready");
  const html = render(state, () => {});
  assert.match(html, /Current Sandbox identity observation/);
  assert.match(html, /Receipt matched by service to the current BHG Sandbox client/);
  assert.match(html, /BUSINESS/);
  assert.match(html, /Local account reference/);
  assert.match(html, /acct-bbbbbbbbbbbbbbbb/);
  assert.match(html, /pai_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/);
  assert.match(html, /Evidence SHA-256/);
  assert.match(html, /Fresh until under advisory profile/);
  assert.match(html, /Refresh identity status/);
  assertClosedBoundary(html);
});

test("no receipt for the current service-selected client stays missing", () => {
  const state = panelModule.assessPayPalSandboxIdentitySnapshot(snapshot({ status: null }), now);
  assert.equal(state.kind, "missing");
  const html = render(state);
  assert.match(html, /No identity receipt is recorded for the service-selected BHG Sandbox client/);
  assert.match(html, /No identity receipt matched to the current BHG Sandbox client/);
  assert.doesNotMatch(html, /pai_|acct-/);
  assertClosedBoundary(html);
});

test("identity older than the existing ten-minute policy is visibly stale and unusable", () => {
  const state = panelModule.assessPayPalSandboxIdentitySnapshot(snapshot(), new Date("2026-11-07T12:10:00.000Z"));
  assert.equal(state.kind, "stale");
  const html = render(state);
  assert.match(html, /older than the existing ten-minute freshness profile/);
  assert.match(html, /Identity receipt is stale/);
  assert.match(html, /freshness rule.*display\/readiness check only/s);
  assertClosedBoundary(html);
});

test("unverified or non-business account cannot be presented as the selected BHG business identity", () => {
  for (const status of [identityStatus({ verified_account: false }), identityStatus({ account_type: "PERSONAL" })]) {
    const state = panelModule.assessPayPalSandboxIdentitySnapshot(snapshot({ status }), now);
    assert.equal(state.kind, "mismatch");
    const html = render(state);
    assert.match(html, /not for a verified BUSINESS account/);
    assert.doesNotMatch(html, /Current Sandbox identity observation|acct-/);
    assertClosedBoundary(html);
  }
});

test("missing configuration, quarantine, malformed receipt and future timestamp fail closed", () => {
  const cases = [
    [snapshot({ configured: false, status: null }), "not-configured"],
    [snapshot({ ledger_quarantined: true }), "quarantined"],
    [snapshot({ environment: "live" }), "unavailable"],
    [snapshot({ status: identityStatus({ evidence_sha256: "short" }) }), "unavailable"],
    [snapshot({ status: identityStatus({ checked_at: "2026-11-07T12:05:00Z" }) }), "unavailable"],
  ];
  for (const [payload, expected] of cases) {
    const state = panelModule.assessPayPalSandboxIdentitySnapshot(payload, now);
    assert.equal(state.kind, expected);
    const html = render(state);
    assert.match(html, expected === "quarantined" ? /ledger is quarantined/ : /not qualified/i);
    assertClosedBoundary(html);
  }
});

test("untrusted renderer response extras cannot open the gate or add partner claims", () => {
  const payload = snapshot({
    provider_permission_qualified: true,
    partner_eligible: true,
    status: identityStatus({ merchant_admin: true }),
  });
  const state = panelModule.assessPayPalSandboxIdentitySnapshot(payload, now);
  assert.equal(state.kind, "ready");
  const html = render(state);
  assertClosedBoundary(html);
  assert.doesNotMatch(html, /merchant_admin|partner_eligible|provider_permission_qualified/);
});

test("mounted status component hides the prior receipt while loading or after a failed read", () => {
  const loadingHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalSandboxIdentityStatusPanel, {
    snapshot: snapshot(), loading: true,
  }));
  assert.match(loadingHTML, /Reading the owner-protected local identity receipt/);
  assert.doesNotMatch(loadingHTML, /pai_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/);

  const failedHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalSandboxIdentityStatusPanel, {
    snapshot: snapshot(), requestFailed: true,
  }));
  assert.match(failedHTML, /response is unavailable, malformed, or inconsistent/);
  assert.doesNotMatch(failedHTML, /pai_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa|acct-bbbbbbbbbbbbbbbb/);
  assertClosedBoundary(failedHTML);
});

test("owner-verification denial is distinct from malformed or unavailable receipt data", () => {
  const ownerHTML = render({ kind: "owner-verification-required" });
  assert.match(ownerHTML, /Verify the BHG owner session before reading this protected status/);
  assert.doesNotMatch(ownerHTML, /response is unavailable|malformed|pai_|acct-/);

  const unavailableHTML = render({ kind: "unavailable" });
  assert.match(unavailableHTML, /response is unavailable, malformed, or inconsistent/);
  assert.doesNotMatch(unavailableHTML, /Verify the BHG owner session/);

  const mountedOwnerHTML = renderToStaticMarkup(React.createElement(panelModule.PayPalSandboxIdentityStatusPanel, {
    snapshot: snapshot(), requestFailed: true, ownerVerificationRequired: true,
  }));
  assert.match(mountedOwnerHTML, /Verify the BHG owner session before reading this protected status/);
  assert.doesNotMatch(mountedOwnerHTML, /response is unavailable, malformed, or inconsistent|pai_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/);
  assertClosedBoundary(mountedOwnerHTML);
});
