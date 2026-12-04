import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let family;
let approvalUI;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
  approvalUI = await vite.ssrLoadModule("/src/components/FamilyDeviceApprovalPanel.tsx");
});
after(async () => { await vite?.close(); });

const api = "/api/v1/family-sharing/v1";
const id = (prefix, character) => `${prefix}_${character.repeat(32)}`;
const ownerID = "adult-synth-reload-owner";
const recipientID = "adult-synth-reload-recipient";
const ownerCompartment = id("fcomp", "a");
const recipientCompartment = id("fcomp", "b");
const sharedID = id("fitem", "c");
const siblingID = id("fitem", "d");
const recipientSiblingID = id("fitem", "e");
const grantID = id("fgrant", "f");
const invitationID = id("finvite", "1");
const requesterID = id("fdevice", "2");
const approverID = id("fdevice", "3");
const operationID = id("fsyncop", "4");
const approvalID = id("fapproval", "5");
const digest = (title, body) => createHash("sha256").update(`${title}\0${body}`).digest("hex");
const actionDigest = (approval) => createHash("sha256").update(JSON.stringify({
  adult_id: approval.adult_id, requester_device_id: approval.requester_device_id,
  approver_device_id: approval.approver_device_id, operation_id: approval.operation_id,
  item_id: approval.item_id, base_version: approval.base_version,
  expected_content_sha256: approval.expected_content_sha256,
  title: approval.proposed_title, body: approval.proposed_body,
})).digest("hex");
const summary = ({ id, compartment_id, title, content_sha256, version, created_at }) =>
  ({ id, compartment_id, title, content_sha256, version, created_at });
const json = (value, status = 200) => Response.json(value, { status });

function fixture() {
  const before = new Date(Date.now() - 120000).toISOString();
  const grantedAt = new Date(Date.now() - 60000).toISOString();
  const expiresAt = new Date(Date.now() + 3600000).toISOString();
  const shared = {
    id: sharedID, compartment_id: ownerCompartment, title: "SYNTHETIC_SHARED_TARGET",
    body: "Synthetic shared target wording.", version: 1, created_at: before, updated_at: before,
    source_id: "synth-reload-shared-source", source_ref: "synth-reload-shared-reference",
    source_sha256: "a".repeat(64), citation_start_byte: 4, citation_end_byte: 18,
    citation_quote_sha256: "b".repeat(64), citation_sha256: "c".repeat(64),
  };
  shared.content_sha256 = digest(shared.title, shared.body);
  const sibling = {
    id: siblingID, compartment_id: ownerCompartment, title: "SYNTHETIC_PRIVATE_SIBLING",
    body: "Synthetic owner private sibling survives reload.", version: 1,
    created_at: before, updated_at: before,
    source_id: "synth-reload-sibling-source", source_ref: "synth-reload-sibling-reference",
    source_sha256: "d".repeat(64), citation_start_byte: 2, citation_end_byte: 16,
    citation_quote_sha256: "e".repeat(64), citation_sha256: "f".repeat(64),
  };
  sibling.content_sha256 = digest(sibling.title, sibling.body);
  const recipientSibling = {
    id: recipientSiblingID, compartment_id: recipientCompartment,
    title: "SYNTHETIC_RECIPIENT_PRIVATE_SIBLING",
    body: "Synthetic recipient private sibling survives reload.", version: 1,
    created_at: before, updated_at: before,
  };
  recipientSibling.content_sha256 = digest(recipientSibling.title, recipientSibling.body);
  const grant = {
    id: grantID, invitation_id: invitationID, sharer_adult_id: ownerID,
    recipient_adult_id: recipientID, compartment_id: ownerCompartment,
    item_id: sharedID, scope: "passport.item.read", purpose: "Synthetic one-item review",
    state: "active", granted_at: grantedAt, expires_at: expiresAt,
  };
  const invitation = {
    id: invitationID, grant_id: grantID, sharer_adult_id: ownerID,
    recipient_adult_id: recipientID, compartment_id: ownerCompartment,
    item_id: sharedID, item_title: shared.title, item_version: shared.version,
    item_content_sha256: shared.content_sha256, scope: grant.scope,
    purpose: grant.purpose, state: "accepted", created_at: before, expires_at: expiresAt,
  };
  const requester = {
    id: requesterID, adult_id: ownerID, compartment_id: ownerCompartment,
    label: "Synthetic workstation A", state: "active", cursor: 0, created_at: before,
  };
  const approver = { ...requester, id: approverID, label: "Synthetic workstation B" };
  const base = {
    contract_version: family.familySharingContractVersion,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified",
    device_pairing: "not_qualified", sync_cursor: 0,
    incoming_invitations: [], outgoing_invitations: [], incoming_grants: [], outgoing_grants: [],
  };
  return {
    shared, sibling, recipientSibling, grant, invitation, requester, approver,
    ownerOverview: { ...base, adult_id: ownerID, compartment_id: ownerCompartment,
      revision: 7, items: [summary(shared), summary(sibling)], devices: [requester, approver],
      outgoing_invitations: [invitation], outgoing_grants: [grant] },
    recipientOverview: { ...base, adult_id: recipientID, compartment_id: recipientCompartment,
      revision: 3, items: [summary(recipientSibling)], devices: [],
      incoming_invitations: [invitation], incoming_grants: [grant] },
  };
}

function syntheticService(data) {
  let owner = data.ownerOverview;
  let recipient = data.recipientOverview;
  let approval = null;
  const calls = [];
  const sourceItem = (item) => json({ contract_version: family.familySharingContractVersion,
    item, access: "owner_compartment" });
  const fetchFor = (session) => async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ session, method, route });
    if (route === `${api}/me` && method === "GET") return json(session === "recipient" ? recipient : owner);
    if (session === "recipient") {
      if (route === `${api}/grants/${grantID}/items/${sharedID}` && method === "GET") {
        return recipient.incoming_grants[0].state === "active"
          ? json({ contract_version: family.familySharingContractVersion,
            item: data.shared, access: "passport.item.read" }) : json({ error: "not found" }, 404);
      }
      if (route === `${api}/compartments/${recipientCompartment}/items/${recipientSiblingID}` && method === "GET")
        return sourceItem(data.recipientSibling);
      return json({ error: "not found" }, 404);
    }
    if (route === `${api}/compartments/${ownerCompartment}/items/${sharedID}` && method === "GET")
      return sourceItem(data.shared);
    if (route === `${api}/compartments/${ownerCompartment}/items/${siblingID}` && method === "GET")
      return sourceItem(data.sibling);
    if (route === `${api}/grants/${grantID}/revoke` && method === "POST") {
      const revoked = { ...owner.outgoing_grants[0], state: "revoked",
        revoked_at: new Date().toISOString() };
      owner = { ...owner, revision: owner.revision + 1, outgoing_grants: [revoked] };
      recipient = { ...recipient, revision: recipient.revision + 1, incoming_grants: [revoked] };
      return json({ contract_version: family.familySharingContractVersion, grant: revoked });
    }
    if (route === `${api}/device-approvals` && method === "POST") {
      const submitted = JSON.parse(init.body);
      approval = {
        id: approvalID, adult_id: ownerID, requester_device_id: requesterID,
        approver_device_id: approverID, operation_id: operationID, item_id: siblingID,
        base_version: data.sibling.version,
        expected_content_sha256: data.sibling.content_sha256,
        proposed_title: submitted.title, proposed_body: submitted.body,
        action_sha256: "", state: "pending",
        created_at: new Date().toISOString(), expires_at: new Date(Date.now() + 120000).toISOString(),
      };
      approval.action_sha256 = actionDigest(approval);
      return json({ contract_version: approvalUI.familyDeviceApprovalContractVersion, approval });
    }
    if (route === `${api}/device-approvals/operations/${operationID}` && method === "GET")
      return json({ contract_version: approvalUI.familyDeviceApprovalContractVersion, approval });
    if (route === `${api}/devices/${approverID}/revoke` && method === "POST") {
      const revoked = { ...owner.devices[1], state: "revoked", revoked_at: new Date().toISOString() };
      owner = { ...owner, revision: owner.revision + 1, devices: [owner.devices[0], revoked] };
      return json({ contract_version: family.familyDeviceSyncContractVersion, device: revoked });
    }
    if (route === `${api}/devices/${approverID}/changes` && method === "GET")
      return json({ error: "device revoked" }, 410);
    throw new Error(`unexpected ${session} ${method} ${route}`);
  };
  return { calls, fetchFor, get owner() { return owner; }, get recipient() { return recipient; },
    get approval() { return approval; } };
}

test("recipient revocation and paired approval survive a synthetic reload with both siblings private", async () => {
  const data = fixture();
  const service = syntheticService(data);
  const ownerFetch = service.fetchFor("owner");
  const recipientFetch = service.fetchFor("recipient");
  const sharedBefore = await family.readGrantedFamilyItem(data.grant, recipientFetch);
  assert.equal(sharedBefore.id, sharedID);
  assert.equal(sharedBefore.citation_sha256, data.shared.citation_sha256);

  const reviewedSibling = await family.readLatestOwnedFamilyItem(ownerCompartment, siblingID, ownerFetch);
  const prepared = await approvalUI.prepareReviewedFamilyDeviceApproval(
    service.owner, reviewedSibling, requesterID, approverID, operationID,
    "SYNTHETIC_REVISED_SIBLING", "Synthetic reviewed replacement remains pending.",
    true, ownerFetch);
  assert.equal(prepared.state, "pending");
  assert.equal(prepared.action_sha256, actionDigest(prepared));
  const writesAfterPrepare = service.calls.filter((call) => call.method === "POST").length;
  await assert.rejects(approvalUI.approveReviewedFamilyDeviceApproval(
    service.owner, { ...prepared, action_sha256: "0".repeat(64) }, true, ownerFetch),
  /action digest is mismatched/);
  assert.equal(service.calls.filter((call) => call.method === "POST").length, writesAfterPrepare,
    "a mismatched action digest cannot send a second approval write");
  const stored = new Map();
  const tab = {
    getItem(key) { return stored.get(key) ?? null; },
    setItem(key, value) { stored.set(key, value); },
    removeItem(key) { stored.delete(key); },
  };
  assert.equal(approvalUI.rememberFamilyDeviceApprovalOperation(tab, service.owner, operationID), true);
  assert.doesNotMatch([...stored.values()].join(""), /Synthetic reviewed replacement|SYNTHETIC_REVISED_SIBLING/);

  const ownerBeforeRevoke = service.owner;
  const revokedGrant = await family.revokeExactFamilyGrantWithReadback(
    data.grant, data.invitation, ownerBeforeRevoke.revision, true, ownerFetch);
  assert.equal(revokedGrant.state, "receipt_verified");
  assert.equal(revokedGrant.receipt.id, grantID);
  const revokedDevice = await family.revokeSyntheticFamilyDevice(data.approver, true, ownerFetch);
  assert.equal(revokedDevice.state, "revoked");

  // A fresh page client reads current service state. The tab retains only the opaque operation ID.
  const ownerAfterReload = await family.loadFamilySharingOverview(service.fetchFor("owner-reloaded"));
  const recipientAfterReload = await family.loadFamilySharingOverview(service.fetchFor("recipient"));
  assert.equal(approvalUI.readRememberedFamilyDeviceApprovalOperation(tab, ownerAfterReload), operationID);
  const recovered = await approvalUI.readFamilyDeviceApprovalByOperation(
    ownerAfterReload, operationID, service.fetchFor("owner-reloaded"));
  assert.equal(recovered.approval.state, "pending");
  const blocker = approvalUI.familyDeviceApprovalBlocker(recovered.approval, recovered.overview, Date.now());
  assert.match(blocker, /device record is missing or revoked/);
  const writesBeforeDenials = service.calls.filter((call) => call.method === "POST").length;
  await assert.rejects(approvalUI.approveReviewedFamilyDeviceApproval(
    ownerAfterReload, prepared, true, service.fetchFor("owner-reloaded")), /device record is missing or revoked/);
  assert.equal(service.calls.filter((call) => call.method === "POST").length, writesBeforeDenials,
    "revoked approver cannot send a new approval write");

  const recipientDenial = await family.verifyRevokedRecipientReadDenied(
    revokedGrant.receipt, data.invitation, recipientAfterReload, true, service.fetchFor("recipient"));
  assert.equal(recipientDenial.httpStatus, 404);
  await assert.rejects(family.readGrantedFamilyItem(data.grant, service.fetchFor("recipient")),
    (error) => error instanceof family.FamilySharingError && error.status === 404,
    "a stale pre-revocation grant cannot read through the service after reload");
  await assert.rejects(family.readGrantedFamilyItem(revokedGrant.receipt, service.fetchFor("recipient")),
    /does not authorize a current exact-item read/);
  const deviceDenial = await family.verifyRevokedFamilyDeviceReadDenied(
    revokedDevice, ownerAfterReload, true, service.fetchFor("owner-reloaded"));
  assert.equal(deviceDenial.httpStatus, 410);

  const ownerSibling = await family.readLatestOwnedFamilyItem(ownerCompartment, siblingID,
    service.fetchFor("owner-reloaded"));
  const recipientSibling = await family.readLatestOwnedFamilyItem(recipientCompartment,
    recipientSiblingID, service.fetchFor("recipient"));
  assert.equal(ownerSibling.content_sha256, data.sibling.content_sha256);
  assert.equal(ownerSibling.citation_sha256, data.sibling.citation_sha256);
  assert.equal(recipientSibling.content_sha256, data.recipientSibling.content_sha256);
  await assert.rejects(family.readLatestOwnedFamilyItem(ownerCompartment, siblingID,
    service.fetchFor("recipient")), (error) => error instanceof family.FamilySharingError && error.status === 404,
  "the recipient's private sibling does not authorize the owner's sibling");
  assert.equal(service.owner.items.find((item) => item.id === siblingID).version, 1,
    "blocked approval did not change the private sibling version");
  assert.equal(service.owner.sync_cursor, 0);

  const recipientHTML = renderToStaticMarkup(React.createElement(family.FamilyRevokedRecipientDenialReceipt,
    { denial: recipientDenial }));
  const approvalHTML = renderToStaticMarkup(React.createElement(approvalUI.FamilyDeviceApprovalChallengeReceipt,
    { approval: recovered.approval, blocker }));
  const deviceHTML = renderToStaticMarkup(React.createElement(family.FamilyRevokedDeviceDenialReceipt,
    { denial: deviceDenial }));
  const siblingHTML = renderToStaticMarkup(React.createElement(family.FamilyItemReviewReceipt,
    { item: ownerSibling }));
  assert.match(recipientHTML, /returned 404 after a fresh permission read/);
  assert.match(approvalHTML, /Current gate:.*device record is missing or revoked/);
  assert.match(deviceHTML, /returned 410/);
  assert.match(siblingHTML, /SYNTHETIC_PRIVATE_SIBLING/);
  assert.match(siblingHTML, new RegExp(data.sibling.citation_sha256));
  assert.doesNotMatch(`${recipientHTML}${approvalHTML}${deviceHTML}`,
    /Synthetic owner private sibling survives reload|Synthetic recipient private sibling survives reload/);
  assert.equal(service.calls.filter((call) => call.route.endsWith("/approve")).length, 0);
  assert.equal(service.calls.filter((call) => call.route.endsWith("/execute")).length, 0);
});
