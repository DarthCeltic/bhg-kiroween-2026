import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let component;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  component = await vite.ssrLoadModule("/src/components/MCPResearchProposalPanel.tsx");
});

after(async () => {
  await vite?.close();
});

function goJSONStringify(value) {
  return JSON.stringify(value).replace(/[<>&\u2028\u2029]/g, (character) => ({
    "<": "\\u003c", ">": "\\u003e", "&": "\\u0026", "\u2028": "\\u2028", "\u2029": "\\u2029",
  })[character]);
}

function digest(value) {
  return createHash("sha256").update(goJSONStringify(value), "utf8").digest("hex");
}

function makeProposal(overrides = {}) {
  const value = {
    id: "mcpresearch_0123456789abcdef0123456789abcdef",
    tool: "bhg_research_plan",
    action: "acquire.dry_run",
    parameters_json: "{\"scroll\":\"SYNTHETIC-CONTROL-001\"}",
    purpose: "Review synthetic Scroll Research plan",
    principal: "Kiro test 1.0",
    principal_verified: false,
    destination: "",
    retention: "The proposal metadata and synthetic parameters remain in BHG process memory until expiry, bounded pruning, or process exit. The MCP host already supplied these parameters and may retain its copy.",
    catalog_sha256: "a".repeat(64),
    arguments_sha256: "",
    proposal_sha256: "",
    status: "pending",
    created_at: "2026-11-04T12:00:00Z",
    expires_at: "2026-11-04T12:05:00Z",
    ...overrides,
  };
  value.destination = `Self-reported MCP host "${value.principal}" requested an inert BHG review item. No configured model provider is visible to BHG.`;
  const parameters = JSON.parse(value.parameters_json);
  value.proposal_sha256 = digest({ tool: value.tool, action: value.action, parameters });
  value.arguments_sha256 = digest({
    tool: value.tool,
    action: value.action,
    proposal_sha256: value.proposal_sha256,
    purpose: value.purpose,
    principal: value.principal,
    catalog_sha256: value.catalog_sha256.toLowerCase(),
  });
  return value;
}

const proposal = makeProposal();

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

test("standalone panel explains review-only boundary and owner confirmation", () => {
  const markup = renderToStaticMarkup(React.createElement(component.MCPResearchProposalPanel, { fetcher: async () => jsonResponse({ requests: [], read_only: true }) }));
  assert.match(markup, /Review synthetic research proposals/);
  assert.match(markup, /Approval records review only/);
  assert.match(markup, /MCP host identity is self-reported/);
  assert.match(markup, /Refresh proposal queue/);
  assert.match(markup, /Loading the owner review queue/);
  assert.doesNotMatch(markup, /Run plan|Execute action|Start job/);
});

test("proposal validator accepts exact synthetic request and rejects other actions or parameters", async () => {
  assert.equal((await component.validateMCPResearchProposal(proposal)).id, proposal.id);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, action: "submit" }), /synthetic-only review boundary/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, parameters_json: "{\"scroll\":\"PHERC-1234\"}" }), /synthetic-only review boundary/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, parameters_json: "{\"scroll\":\"SYNTHETIC-CONTROL-001\",\"extra\":true}" }), /synthetic-only review boundary/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, principal_verified: true }), /synthetic-only review boundary/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, expires_at: "not-a-time" }), /synthetic-only review boundary/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, expires_at: proposal.created_at }), /synthetic-only review boundary/);
});

test("proposal validator recomputes Go-compatible digests before displaying the review", async () => {
  const escaped = makeProposal({ purpose: "Review <synthetic> & safe Scroll plan" });
  assert.equal((await component.validateMCPResearchProposal(escaped)).id, proposal.id);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, purpose: "Review changed synthetic Scroll plan" }), /does not match its review digests/);
  await assert.rejects(component.validateMCPResearchProposal({
    ...proposal,
    principal: "Different MCP host",
    destination: "Self-reported MCP host \"Different MCP host\" requested an inert BHG review item. No configured model provider is visible to BHG.",
  }), /does not match its review digests/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, catalog_sha256: "d".repeat(64) }), /does not match its review digests/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, proposal_sha256: "c".repeat(64) }), /does not match its review digests/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, arguments_sha256: "b".repeat(64) }), /does not match its review digests/);
  await assert.rejects(component.validateMCPResearchProposal({ ...proposal, destination: "Different destination" }), /synthetic-only review boundary/);
});

test("expired queue items disclose local expiry and expose no approve, deny, or revoke control", () => {
  const nowMillis = Date.parse(proposal.expires_at);
  const card = (request, now = nowMillis) => renderToStaticMarkup(React.createElement(component.MCPResearchProposalCard, {
    request,
    busy: false,
    confirmed: true,
    nowMillis: now,
    onConfirm() {},
    onDecision() {},
  }));

  const pending = card(proposal);
  assert.match(pending, /expiry passed on this device/);
  assert.match(pending, /Refresh the queue to confirm the service state; no decision will be sent/);
  assert.match(pending, /Review arguments digest/);
  assert.doesNotMatch(pending, /Approve review receipt|>Deny</);

  const approved = card({ ...proposal, status: "approved" });
  assert.match(approved, /expiry passed on this device/);
  assert.doesNotMatch(approved, /Revoke one-use review receipt/);

  const stillLive = card(proposal, nowMillis - 1);
  assert.match(stillLive, /Approve review receipt/);
  assert.match(stillLive, />Deny</);
  assert.equal(component.isMCPResearchProposalDecisionAvailable(proposal, "approve", nowMillis), false,
    "the exact expiry boundary disables a pending decision");
  assert.equal(component.isMCPResearchProposalDecisionAvailable(proposal, "deny", nowMillis), false);
  assert.equal(component.isMCPResearchProposalDecisionAvailable({ ...proposal, status: "approved" }, "revoke", nowMillis - 1), true);
  assert.equal(component.isMCPResearchProposalDecisionAvailable({ ...proposal, status: "approved" }, "revoke", nowMillis), false);
});

test("owner queue helper uses same-origin no-store GET and validates the returned boundary", async () => {
  let captured;
  const result = await component.listMCPResearchProposals(async (url, init) => {
    captured = { url, init };
    return jsonResponse({ requests: [proposal], read_only: true });
  });
  assert.equal(captured.url, "/api/v1/mcp/research-proposals");
  assert.equal(captured.init.method, "GET");
  assert.equal(captured.init.credentials, "same-origin");
  assert.equal(captured.init.cache, "no-store");
  assert.equal(result[0].proposal_sha256, proposal.proposal_sha256);
  await assert.rejects(
    component.listMCPResearchProposals(async () => jsonResponse({ requests: [{ ...proposal, parameters_json: "{\"scroll\":\"real data\"}" }], read_only: true })),
    /synthetic-only review boundary/,
  );
  await assert.rejects(
    component.listMCPResearchProposals(async () => jsonResponse({ requests: [{ ...proposal, purpose: "Changed after review" }], read_only: true })),
    /does not match its review digests/,
  );
});

test("owner queue helper enforces the service row cap and rejects duplicate IDs", async () => {
  const rows = Array.from({ length: 50 }, (_, index) => makeProposal({
    id: `mcpresearch_${index.toString(16).padStart(32, "0")}`,
  }));
  assert.equal((await component.listMCPResearchProposals(async () => jsonResponse({ requests: rows, read_only: true }))).length, 50);
  await assert.rejects(
    component.listMCPResearchProposals(async () => jsonResponse({ requests: [...rows, makeProposal({ id: "mcpresearch_ffffffffffffffffffffffffffffffff" })], read_only: true })),
    /oversized owner review queue/,
  );
  await assert.rejects(
    component.listMCPResearchProposals(async () => jsonResponse({ requests: [proposal, proposal], read_only: true })),
    /duplicate or invalid proposal IDs/,
  );
});

test("decision helper binds exact proposal ID and accepts only the requested state", async () => {
  let captured;
  const approved = { ...proposal, status: "approved", approved_at: "2026-11-04T12:01:00Z" };
  const result = await component.decideMCPResearchProposal(proposal.id, "approve", async (url, init) => {
    captured = { url, init };
    return jsonResponse({ request: approved });
  });
  assert.equal(captured.url, `/api/v1/mcp/research-proposals/${proposal.id}/decision`);
  assert.equal(captured.init.method, "POST");
  assert.equal(captured.init.credentials, "same-origin");
  assert.equal(captured.init.cache, "no-store");
  assert.deepEqual(JSON.parse(captured.init.body), { decision: "approve" });
  assert.equal(result.status, "approved");
  await assert.rejects(
    component.decideMCPResearchProposal(proposal.id, "approve", async () => jsonResponse({ request: { ...proposal, status: "revoked" } })),
    /different proposal or state/,
  );
});

test("queue refresh immediately clears prior proposals and pending exact-review confirmation", () => {
  const loaded = { requests: [proposal], loading: false, error: "", confirmedID: proposal.id };
  const refreshing = component.beginMCPResearchProposalQueueRefresh(loaded);

  assert.deepEqual(refreshing, { requests: [], loading: true, error: "", confirmedID: "" });
  assert.deepEqual(component.visibleMCPResearchProposals(refreshing), []);
});

test("late queue success and failure from an older overlapping refresh cannot replace the active refresh", () => {
  const first = component.beginMCPResearchProposalQueueRefresh({ requests: [proposal], loading: false, error: "", confirmedID: proposal.id });
  const active = component.beginMCPResearchProposalQueueRefresh(first);
  const newest = component.completeMCPResearchProposalQueueRefresh(active, 2, 2, [{ ...proposal, status: "approved" }]);

  const lateSuccess = component.completeMCPResearchProposalQueueRefresh(newest, 1, 2, [proposal]);
  const lateFailure = component.failMCPResearchProposalQueueRefresh(newest, 1, 2, "late failure");
  assert.deepEqual(lateSuccess, newest);
  assert.deepEqual(lateFailure, newest);
  assert.equal(newest.requests[0].status, "approved");
  assert.deepEqual(component.visibleMCPResearchProposals(newest), newest.requests);
  assert.equal(component.isMCPResearchProposalQueueRequestCurrent(2, 2, true), true);
  assert.equal(component.isMCPResearchProposalQueueRequestCurrent(1, 2, true), false);
  assert.equal(component.isMCPResearchProposalQueueRequestCurrent(2, 2, false), false);
});

test("failed queue refresh hides old proposal data and actions, then retry restores only current proposals", () => {
  const refreshing = component.beginMCPResearchProposalQueueRefresh({ requests: [proposal], loading: false, error: "", confirmedID: proposal.id });
  const failed = component.failMCPResearchProposalQueueRefresh(refreshing, 3, 3, "The review queue is unavailable.");

  assert.deepEqual(failed.requests, []);
  assert.equal(failed.loading, false);
  assert.match(failed.error, /review queue is unavailable/);
  assert.deepEqual(component.visibleMCPResearchProposals(failed), []);

  const retry = component.beginMCPResearchProposalQueueRefresh(failed);
  const recovered = component.completeMCPResearchProposalQueueRefresh(retry, 4, 4, [proposal]);
  assert.equal(recovered.error, "");
  assert.deepEqual(component.visibleMCPResearchProposals(recovered), [proposal]);
  assert.equal(recovered.confirmedID, "");
});

test("a pending decision confirmation applies only to one pending exact proposal and clears on refresh", () => {
  const loaded = { requests: [proposal], loading: false, error: "", confirmedID: "" };
  const checked = component.confirmMCPResearchProposal(loaded, proposal.id, true);
  assert.equal(checked.confirmedID, proposal.id);
  assert.equal(component.confirmMCPResearchProposal(checked, proposal.id, false).confirmedID, "");
  assert.equal(component.confirmMCPResearchProposal(loaded, "mcpresearch_other", true).confirmedID, "");
  assert.equal(component.confirmMCPResearchProposal({ ...loaded, requests: [{ ...proposal, status: "approved" }] }, proposal.id, true).confirmedID, "");

  const refreshing = component.beginMCPResearchProposalQueueRefresh(checked);
  assert.equal(refreshing.confirmedID, "");
  assert.equal(refreshing.requests.length, 0);
});
