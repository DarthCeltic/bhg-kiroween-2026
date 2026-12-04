import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panel;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panel = await vite.ssrLoadModule("/src/components/WatchStaleApprovalImpactPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const now = Date.parse("2026-11-05T16:00:00Z");
const operationID = `op_${"a".repeat(32)}`;
const otherOperationID = `op_${"b".repeat(32)}`;
const operations = [{ operation_id: operationID, authorization_status: "revoked", execution_status: "blocked" }];

function readiness(overrides = {}) {
  return {
    operation_id: operationID,
    status: "current",
    current: true,
    owner_proof_verified: true,
    approval_id: `apr_${"c".repeat(32)}`,
    approved_at: "2026-11-05T15:55:00Z",
    expires_at: "2026-11-05T16:15:00Z",
    checked_at: "2026-11-05T15:59:00Z",
    blockers: [],
    read_only: true,
    provider_writes_enabled: false,
    ...overrides,
  };
}

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

test("standalone panel states the old approval is unusable and exposes no approval or execution action", () => {
  const markup = renderToStaticMarkup(React.createElement(panel.default, {
    impactRevision: "baseline:sha256/comparison:sha256",
    operations,
    complete: true,
  }));

  assert.match(markup, /Verify affected approval status/);
  assert.match(markup, /Prior approval cannot be reused/);
  assert.match(markup, /Read approval status for listed operations/);
  assert.match(markup, /Operation IDs are shortened for display/);
  assert.doesNotMatch(markup, /<button[^>]*>[^<]*(?:Approve|Send invoice|Dispatch)/i);
  assert.doesNotMatch(markup, /source quote/i);
  assert.match(markup, new RegExp(operationID.slice(0, 16)));
  assert.doesNotMatch(markup, new RegExp(operationID.slice(16)));
});

test("operation input is bounded, exact-keyed, de-duplicated, and status-enumerated", () => {
  assert.deepEqual(panel.validateWatchStaleApprovalImpactOperations(operations), operations);
  assert.throws(() => panel.validateWatchStaleApprovalImpactOperations(Array.from({ length: 7 }, (_, index) => ({
    operation_id: `op_${index.toString(16).padStart(32, "0")}`,
    authorization_status: "pending",
    execution_status: "draft",
  }))), /at most 6/);
  assert.throws(() => panel.validateWatchStaleApprovalImpactOperations([...operations, operations[0]]), /malformed or duplicate/);
  assert.throws(() => panel.validateWatchStaleApprovalImpactOperations([{ ...operations[0], imported_text: "do not render" }]), /malformed or duplicate/);
  assert.throws(() => panel.validateWatchStaleApprovalImpactOperations([{ ...operations[0], execution_status: "send" }]), /malformed or duplicate/);

  const invalidMarkup = renderToStaticMarkup(React.createElement(panel.default, {
    impactRevision: "watch-1",
    operations: [{ ...operations[0], operation_id: "source quote must not appear" }],
    complete: true,
  }));
  assert.match(invalidMarkup, /malformed or duplicate operation reference/);
  assert.doesNotMatch(invalidMarkup, /source quote must not appear/);
});

test("readiness validator accepts only a fresh exact read-only response", () => {
  const accepted = panel.validateWatchApprovalReadiness(operationID, readiness(), now);
  assert.equal(accepted.status, "current");
  assert.equal(accepted.operation_id, operationID);
  assert.equal(accepted.freshness, "fresh");
  assert.equal(accepted.read_only, true);
  assert.equal(accepted.provider_writes_enabled, false);

  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ operation_id: otherOperationID }), now), /malformed, mismatched/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ provider_writes_enabled: true }), now), /malformed, mismatched/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ read_only: false }), now), /malformed, mismatched/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ status: "stale" }), now), /malformed, mismatched/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ owner_proof_verified: false }), now), /contradicts its current status/);
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({ blockers: ["Imported content: secret quote"] }), now), /malformed, mismatched/);
});

test("missing and stale readiness fail closed with a blocker", () => {
  const missing = panel.validateWatchApprovalReadiness(operationID, readiness({
    status: "missing",
    current: false,
    owner_proof_verified: false,
    approval_id: undefined,
    approved_at: undefined,
    expires_at: undefined,
    blockers: ["No retained exact-action owner approval exists for this operation."],
  }), now);
  assert.equal(missing.status, "missing");
  assert.equal(missing.current, false);

  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({
    status: "missing", current: false, owner_proof_verified: false,
    approval_id: undefined, approved_at: undefined, expires_at: undefined, blockers: [],
  }), now), /omitted its blocker/);

  const stale = panel.validateWatchApprovalReadiness(operationID, readiness({ checked_at: "2026-11-05T15:56:59Z" }), now);
  assert.equal(stale.status, "unverified");
  assert.equal(stale.current, false);
  assert.match(stale.blockers[0], /stale/);
});

test("amendment-invalidated operation renders stale readiness, exact blocker, and no action controls", () => {
  const exactOperation = { operation_id: operationID, authorization_status: "revoked", execution_status: "blocked" };
  const stale = panel.validateWatchApprovalReadiness(operationID, readiness({
    status: "stale",
    current: false,
    blockers: ["Approved source evidence was superseded; this approval is stale."],
  }), now);
  const html = renderToStaticMarkup(React.createElement(panel.WatchStaleApprovalImpactRow, {
    operation: exactOperation,
    record: stale,
  }));

  assert.match(html, new RegExp(operationID.slice(0, 16)));
  assert.doesNotMatch(html, new RegExp(operationID.slice(16)));
  assert.match(html, /revoked \/ blocked/);
  assert.match(html, /Prior approval cannot be reused/);
  assert.match(html, /Readback: stale/);
  assert.match(html, /Approved source evidence was superseded; this approval is stale\./);
  assert.match(html, /role="alert"/);
  assert.doesNotMatch(html, /<button/i);
});

test("contradictory expiry and already expired current approvals cannot appear current", () => {
  assert.throws(() => panel.validateWatchApprovalReadiness(operationID, readiness({
    approved_at: "2026-11-05T16:01:00Z",
  }), now), /contradictory approval times/);

  const expired = panel.validateWatchApprovalReadiness(operationID, readiness({
    expires_at: "2026-11-05T15:59:30Z",
  }), now);
  assert.equal(expired.status, "expired");
  assert.equal(expired.current, false);
  assert.match(expired.blockers[0], /passed its recorded expiry/);
});

test("readback uses the exact owner-gated same-origin no-store GET", async () => {
  let captured;
  const result = await panel.requestWatchApprovalReadiness(operationID, {
    now,
    fetcher: async (url, init) => {
      captured = { url, init };
      return jsonResponse(readiness());
    },
  });

  assert.equal(captured.url, `/api/v1/execution/operations/${operationID}/approval-readiness`);
  assert.equal(captured.init.method, "GET");
  assert.equal(captured.init.credentials, "same-origin");
  assert.equal(captured.init.cache, "no-store");
  assert.equal(result.operation_id, operationID);
});

test("denials, unavailable records, conflicts, and malformed bodies fail closed without reflecting server text", async () => {
  for (const [status, pattern] of [[401, /Owner verification/], [403, /Owner verification/], [404, /no readable exact-approval record/], [409, /state conflicts/], [503, /unavailable/]]) {
    await assert.rejects(panel.requestWatchApprovalReadiness(operationID, {
      now,
      fetcher: async () => jsonResponse({ error: "private source quote must not be reflected" }, status),
    }), pattern);
  }
  await assert.rejects(panel.requestWatchApprovalReadiness(operationID, {
    now,
    fetcher: async () => new Response("not-json", { status: 200 }),
  }), /malformed data/);
  await assert.rejects(panel.requestWatchApprovalReadiness(operationID, {
    now,
    fetcher: async () => jsonResponse(readiness({ operation_id: otherOperationID })),
  }), /malformed, mismatched/);
});

test("a changed impact revision or unmounted request cannot apply old readback", () => {
  assert.equal(panel.isCurrentWatchApprovalReadback(4, 4), true);
  assert.equal(panel.isCurrentWatchApprovalReadback(4, 5), false);
});
