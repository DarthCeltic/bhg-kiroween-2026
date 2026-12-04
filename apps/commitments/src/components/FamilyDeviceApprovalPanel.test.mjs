import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createHash } from "node:crypto";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let approvalUI;

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false } });
  approvalUI = await vite.ssrLoadModule("/src/components/FamilyDeviceApprovalPanel.tsx");
});

after(async () => { await vite?.close(); });

const id = (prefix, digit) => `${prefix}_${digit.repeat(32)}`;
const itemID = id("fitem", "1");
const compartmentID = id("fcomp", "2");
const requesterID = id("fdevice", "3");
const approverID = id("fdevice", "4");
const operationID = id("fsyncop", "5");
const approvalID = id("fapproval", "6");
const adultID = "adult-synth-f23-review";
const baseTitle = "SYNTHETIC_BASE";
const baseBody = "Synthetic private item for F23 approval rehearsal.";
const nextTitle = "SYNTHETIC_APPROVED";
const nextBody = "Synthetic reviewed replacement; no real person or source.";
const digest = (title, body) => createHash("sha256").update(`${title}\0${body}`).digest("hex");
const baseDigest = digest(baseTitle, baseBody);
const nextDigest = digest(nextTitle, nextBody);
const actionDigest = (approval) => createHash("sha256").update(JSON.stringify({
  adult_id: approval.adult_id, requester_device_id: approval.requester_device_id,
  approver_device_id: approval.approver_device_id, operation_id: approval.operation_id,
  item_id: approval.item_id, base_version: approval.base_version,
  expected_content_sha256: approval.expected_content_sha256,
  title: approval.proposed_title, body: approval.proposed_body,
})).digest("hex");

function baseItem(overrides = {}) {
  return { id: itemID, compartment_id: compartmentID, title: baseTitle, body: baseBody,
    content_sha256: baseDigest, version: 1, created_at: "2026-11-08T00:00:00Z",
    updated_at: "2026-11-08T00:00:00Z", ...overrides };
}

function ownerOverview(overrides = {}) {
  return { contract_version: "bhg.family-sharing.v1", adult_id: adultID, compartment_id: compartmentID,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified", device_pairing: "not_qualified",
    revision: 1, sync_cursor: 0, items: [baseItem()],
    devices: [requesterID, approverID].map((deviceID, index) => ({
      id: deviceID, adult_id: adultID, compartment_id: compartmentID, label: `Synthetic ${index ? "approver" : "requester"}`,
      state: "active", cursor: 0, created_at: "2026-11-08T00:00:00Z" })),
    incoming_invitations: [], outgoing_invitations: [], incoming_grants: [], outgoing_grants: [], ...overrides };
}

function challenge(overrides = {}) {
  const value = { id: approvalID, adult_id: adultID, requester_device_id: requesterID, approver_device_id: approverID,
    operation_id: operationID, item_id: itemID, base_version: 1, expected_content_sha256: baseDigest,
    proposed_title: nextTitle, proposed_body: nextBody, action_sha256: "", state: "pending",
    created_at: new Date(Date.now() - 1000).toISOString(), expires_at: new Date(Date.now() + 90000).toISOString(), ...overrides };
  value.action_sha256 = overrides.action_sha256 ?? actionDigest(value);
  return value;
}

function server(initial = challenge(), initialOverview = ownerOverview()) {
  let current = initial;
  let overview = initialOverview;
  const calls = [];
  const fetcher = async (path, init) => {
    const method = init?.method ?? "GET";
    calls.push({ path: String(path), method, body: init?.body ? JSON.parse(init.body) : null });
    if (path.endsWith("/me")) return Response.json(overview);
    if (path.endsWith(`/compartments/${compartmentID}/items/${itemID}`))
      return Response.json({ contract_version: "bhg.family-sharing.v1", access: "owner_compartment", item: baseItem() });
    if (path.endsWith("/device-approvals") && method === "POST")
      return Response.json({ contract_version: "bhg.family-device-approval.v1", approval: current });
    if (path.endsWith(`/device-approvals/operations/${operationID}`))
      return Response.json({ contract_version: "bhg.family-device-approval.v1", approval: current });
    if (path.endsWith(`/device-approvals/${approvalID}/approve`) && method === "POST") {
      current = { ...current, state: "approved", approved_at: new Date().toISOString() };
      return Response.json({ contract_version: "bhg.family-device-approval.v1", approval: current });
    }
    if (path.endsWith(`/device-approvals/${approvalID}/revoke`) && method === "POST") {
      current = { ...current, state: "revoked", revoked_at: new Date().toISOString() };
      return Response.json({ contract_version: "bhg.family-device-approval.v1", approval: current });
    }
    if (path.endsWith(`/device-approvals/${approvalID}/execute`) && method === "POST") {
      current = { ...current, state: "consumed", consumed_at: new Date().toISOString() };
      overview = ownerOverview({ revision: 4, sync_cursor: 1, items: [baseItem({ title: nextTitle, body: nextBody, version: 2, content_sha256: nextDigest })] });
      return Response.json({ contract_version: "bhg.family-device-approval.v1", result: {
        contract_version: "bhg.family-device-sync.v2", item: baseItem({ title: nextTitle, body: nextBody,
          content_sha256: nextDigest, version: 2 }), cursor: 1, replayed: false } });
    }
    if (path.endsWith(`/devices/${requesterID}/operations/${operationID}`))
      return Response.json({ contract_version: "bhg.family-device-sync.v2", receipt: {
        contract_version: "bhg.family-device-sync.v2", operation_id: operationID, device_id: requesterID,
        item_id: itemID, base_version: 1, item_version: 2, cursor: 1, content_sha256: nextDigest,
        committed_at: new Date().toISOString() } });
    throw new Error(`unexpected ${method} ${path}`);
  };
  return { fetcher, calls, get overview() { return overview; }, get challenge() { return current; }, setOverview(next) { overview = next; } };
}

test("exact synthetic prepare, designated approval, one sync, and manual read-only receipt recovery", async () => {
  const api = server();
  const initial = api.overview;
  const prepared = await approvalUI.prepareReviewedFamilyDeviceApproval(initial, baseItem(), requesterID, approverID,
    operationID, nextTitle, nextBody, true, api.fetcher);
  assert.equal(prepared.action_sha256, actionDigest(prepared));
  assert.deepEqual(api.calls.filter((call) => call.method === "POST").map((call) => call.path.split("/").pop()), ["device-approvals"]);
  assert.deepEqual(api.calls.at(-1).body, { contract_version: "bhg.family-device-approval.v1",
    requester_device_id: requesterID, approver_device_id: approverID, operation_id: operationID,
    item_id: itemID, base_version: 1, title: nextTitle, body: nextBody, confirm_exact_action: true });
  const approved = await approvalUI.approveReviewedFamilyDeviceApproval(initial, prepared, true, api.fetcher);
  assert.equal(approved.state, "approved");
  assert.equal(api.calls.at(-1).body.actor_device_id, approverID);
  assert.equal(api.calls.at(-1).body.action_sha256, approved.action_sha256);
  const result = await approvalUI.executeReviewedFamilyDeviceApproval(initial, approved, true, api.fetcher);
  assert.equal(result.item.version, 2);
  assert.equal(result.item.content_sha256, nextDigest);
  assert.equal(api.calls.filter((call) => call.method === "POST").length, 3);
  const recovered = await approvalUI.readFamilyDeviceApprovalByOperation(api.overview, operationID, api.fetcher);
  assert.equal(recovered.approval.state, "consumed");
  const receipt = await approvalUI.readReviewedFamilyDeviceApprovalReceipt(api.overview, recovered.approval, api.fetcher);
  assert.equal(receipt.content_sha256, nextDigest);
  assert.equal(api.calls.filter((call) => call.method === "POST").length, 3);
  await assert.rejects(approvalUI.executeReviewedFamilyDeviceApproval(api.overview, recovered.approval, true, api.fetcher), /approved exact challenge/);
  assert.equal(api.calls.filter((call) => call.method === "POST").length, 3);
});

test("cancel, stale base, expiry, and revoked device each block a further sync write", async () => {
  const api = server();
  const cancelled = await approvalUI.cancelReviewedFamilyDeviceApproval(api.overview, api.challenge, true, api.fetcher);
  assert.equal(cancelled.state, "revoked");
  assert.equal(api.calls.at(-1).body.actor_device_id, requesterID);
  await assert.rejects(approvalUI.executeReviewedFamilyDeviceApproval(api.overview, cancelled, true, api.fetcher), /approved exact challenge/);
  assert.equal(api.calls.filter((call) => call.method === "POST").length, 1);
  const stale = ownerOverview({ items: [baseItem({ version: 2, content_sha256: "b".repeat(64) })] });
  assert.match(approvalUI.familyDeviceApprovalBlocker(challenge({ state: "approved" }), stale, Date.now()), /stale/);
  const revoked = ownerOverview({ devices: ownerOverview().devices.map((device) =>
    device.id === approverID ? { ...device, state: "revoked" } : device) });
  assert.match(approvalUI.familyDeviceApprovalBlocker(challenge({ state: "approved" }), revoked, Date.now()), /revoked/);
  assert.match(approvalUI.familyDeviceApprovalBlocker(challenge({ state: "approved" }), ownerOverview(), Date.now() + 120000), /expired/);
  const staleChallenge = challenge();
  const staleAPI = server(staleChallenge, stale);
  await assert.rejects(approvalUI.approveReviewedFamilyDeviceApproval(ownerOverview(), staleChallenge, true, staleAPI.fetcher), /stale/);
  assert.equal(staleAPI.calls.filter((call) => call.method === "POST").length, 0);
  const staleApproval = challenge({ state: "approved" });
  const staleExecuteAPI = server(staleApproval, stale);
  await assert.rejects(approvalUI.executeReviewedFamilyDeviceApproval(ownerOverview(), staleApproval,
    true, staleExecuteAPI.fetcher), /stale/);
  assert.equal(staleExecuteAPI.calls.filter((call) => call.method === "POST").length, 0);
});

test("mismatched challenge action digest blocks approval and execution before a write", async () => {
  const wrong = challenge({ action_sha256: "f".repeat(64) });
  const pendingAPI = server(wrong);
  await assert.rejects(approvalUI.approveReviewedFamilyDeviceApproval(
    pendingAPI.overview, wrong, true, pendingAPI.fetcher), /action digest is mismatched/);
  assert.equal(pendingAPI.calls.filter((call) => call.method === "POST").length, 0);
  const approved = { ...wrong, state: "approved", approved_at: new Date().toISOString() };
  const approvedAPI = server(approved);
  await assert.rejects(approvalUI.executeReviewedFamilyDeviceApproval(
    approvedAPI.overview, approved, true, approvedAPI.fetcher), /action digest is mismatched/);
  assert.equal(approvedAPI.calls.filter((call) => call.method === "POST").length, 0);
});

test("lost execute response is recovered by operation reads without an automatic replay", async () => {
  const approved = challenge({ state: "approved" });
  const api = server(approved);
  const droppedExecute = async (path, init) => {
    const response = await api.fetcher(path, init);
    if (String(path).endsWith(`/device-approvals/${approvalID}/execute`) && init?.method === "POST")
      throw new Error("synthetic response dropped after commit");
    return response;
  };
  await assert.rejects(approvalUI.executeReviewedFamilyDeviceApproval(api.overview, approved, true, droppedExecute), /may have reached BHG/);
  assert.equal(api.calls.filter((call) => call.method === "POST").length, 1);
  const recovered = await approvalUI.readFamilyDeviceApprovalByOperation(api.overview, operationID, api.fetcher);
  assert.equal(recovered.approval.state, "consumed");
  const receipt = await approvalUI.readReviewedFamilyDeviceApprovalReceipt(api.overview, recovered.approval, api.fetcher);
  assert.equal(receipt.content_sha256, nextDigest);
  assert.equal(api.calls.filter((call) => call.method === "POST").length, 1);
});

test("foreign adult lookup is blocked before approval detail and tab storage keeps only an opaque operation ID", async () => {
  const other = ownerOverview({ adult_id: "adult-synth-other", compartment_id: id("fcomp", "7") });
  const api = server(challenge(), other);
  await assert.rejects(approvalUI.readFamilyDeviceApprovalByOperation(ownerOverview(), operationID, api.fetcher), /adult or compartment changed/);
  assert.equal(api.calls.length, 1);
  const map = new Map();
  const storage = { getItem: (key) => map.get(key) ?? null, setItem: (key, value) => map.set(key, value), removeItem: (key) => map.delete(key) };
  assert.equal(approvalUI.rememberFamilyDeviceApprovalOperation(storage, ownerOverview(), operationID), true);
  assert.equal(approvalUI.readRememberedFamilyDeviceApprovalOperation(storage, ownerOverview()), operationID);
  assert.equal(approvalUI.readRememberedFamilyDeviceApprovalOperation(storage, other), "");
  assert.doesNotMatch([...map.values()].join(""), /SYNTHETIC_APPROVED|Synthetic reviewed replacement|fdevice_/);
});

test("rendered F23 card shows unqualified pairing and explicit preparation and recovery controls", () => {
  const initial = ownerOverview();
  const html = renderToStaticMarkup(React.createElement(approvalUI.FamilyDeviceApprovalPanel,
    { overview: initial, overviewCurrent: true, onChanged: () => {} }));
  assert.match(html, /Synthetic paired-device approval review/);
  assert.match(html, /not_qualified/);
  assert.match(html, /Physical pairing, Windows Hello, phone presence/);
  assert.match(html, /Prepare two-minute challenge/);
  assert.match(html, /Recover operation state/);
  assert.match(html, /I reviewed the exact item, base version, digest, two device records/);
  const approved = challenge({ state: "approved" });
  const receipt = renderToStaticMarkup(React.createElement(approvalUI.FamilyDeviceApprovalChallengeReceipt,
    { approval: approved, blocker: null }));
  assert.match(receipt, /Challenge approved/);
  assert.match(receipt, new RegExp(itemID));
  assert.match(receipt, new RegExp(baseDigest));
  assert.match(receipt, new RegExp(operationID));
  assert.match(receipt, /Action SHA-256/);
  assert.match(receipt, /expires/);
  const expired = renderToStaticMarkup(React.createElement(approvalUI.FamilyDeviceApprovalChallengeReceipt,
    { approval: challenge({ state: "expired" }), blocker: "This challenge expired." }));
  assert.match(expired, /Challenge expired/);
  assert.match(expired, /Current gate: This challenge expired/);
});
