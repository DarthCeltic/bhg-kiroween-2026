import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let rehearsal;
let familyPanel;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  rehearsal = await vite.ssrLoadModule("/src/components/FamilySharingCopyDispositionRehearsal.tsx");
  familyPanel = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const contract = "bhg.family-sharing.v1";
const scope = "passport.item.read";
const recipientID = "adult-synth-recipient";
const sharerID = "adult-synth-sharer";
const now = new Date("2027-01-15T12:00:00.000Z");
const grantID = `fgrant_${"1".repeat(32)}`;
const invitationID = `finvite_${"2".repeat(32)}`;
const compartmentID = `fcomp_${"3".repeat(32)}`;
const recipientCompartmentID = `fcomp_${"6".repeat(32)}`;
const itemID = `fitem_${"4".repeat(32)}`;
const title = "SYNTHETIC_COPY_DISPOSITION";
const body = "Synthetic exact item body for recipient copy review.";

async function contentDigest(valueTitle = title, valueBody = body) {
  const bytes = new TextEncoder().encode(`${valueTitle}\0${valueBody}`);
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
}

function invitation(digest = "a".repeat(64), overrides = {}) {
  return {
    id: invitationID,
    sharer_adult_id: sharerID,
    recipient_adult_id: recipientID,
    compartment_id: compartmentID,
    item_id: itemID,
    item_title: title,
    item_version: 1,
    item_content_sha256: digest,
    scope,
    purpose: "Review one synthetic item",
    state: "accepted",
    created_at: "2027-01-01T00:00:00Z",
    expires_at: "2027-02-01T00:00:00Z",
    grant_id: grantID,
    ...overrides,
  };
}

function grant(overrides = {}) {
  return {
    id: grantID,
    invitation_id: invitationID,
    sharer_adult_id: sharerID,
    recipient_adult_id: recipientID,
    compartment_id: compartmentID,
    item_id: itemID,
    scope,
    purpose: "Review one synthetic item",
    state: "active",
    granted_at: "2027-01-01T00:01:00Z",
    expires_at: "2027-02-01T00:00:00Z",
    ...overrides,
  };
}

async function item(overrides = {}) {
  return {
    id: itemID,
    compartment_id: compartmentID,
    title,
    body,
    content_sha256: await contentDigest(),
    version: 1,
    created_at: "2027-01-01T00:00:00Z",
    updated_at: "2027-01-01T00:00:00Z",
    ...overrides,
  };
}

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

function copyDispositionReceipt(valueGrant, digest, overrides = {}) {
  return {
    id: `fcopydisp_${"5".repeat(32)}`,
    contract_version: rehearsal.familyCopyDispositionContractVersion,
    acknowledgement: "recipient_reported_local_panel_copy_cleared",
    grant_id: valueGrant.id,
    invitation_id: valueGrant.invitation_id,
    sharer_adult_id: valueGrant.sharer_adult_id,
    recipient_adult_id: valueGrant.recipient_adult_id,
    compartment_id: valueGrant.compartment_id,
    item_id: valueGrant.item_id,
    content_sha256: digest,
    scope: valueGrant.scope,
    grant_state_at_clear: valueGrant.state,
    acknowledged_at: now.toISOString(),
    secure_erasure: "not_claimed_or_verified",
    remote_deletion: "not_claimed_or_verified",
    ...overrides,
  };
}

test("recipient read binds the owner, accepted invitation, grant, item, and reviewed digest", async () => {
  const shared = await item();
  const calls = [];
  const read = await rehearsal.readExactRecipientShareCopy(grant(), invitation(shared.content_sha256), recipientID,
    async (path, init) => {
      calls.push({ path: String(path), init });
      return jsonResponse({ contract_version: contract, item: shared, access: scope });
    }, now);

  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, `/api/v1/family-sharing/v1/grants/${grantID}/items/${itemID}`);
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(read.content_sha256, shared.content_sha256);
});

test("wrong recipient and mismatched accepted invitation are denied before a request", async () => {
  let calls = 0;
  const fetcher = async () => { calls++; return jsonResponse({}); };
  await assert.rejects(rehearsal.readExactRecipientShareCopy(grant(), invitation(), "adult-synth-other", fetcher, now), /different adult/);
  await assert.rejects(rehearsal.surrenderReviewedRecipientGrant(grant(), invitation({ grant_id: `fgrant_${"9".repeat(32)}` }), recipientID, true, fetcher, now), /exact-item permission/);
  await assert.rejects(rehearsal.surrenderReviewedRecipientGrant(grant(), invitation(), recipientID, false, fetcher, now), /confirm this exact grant/);
  assert.equal(calls, 0);
});

test("stale current item digest is denied even when its own returned wording hashes correctly", async () => {
  const changedBody = "A later synthetic item version has different wording.";
  const staleItem = await item({ body: changedBody, content_sha256: await contentDigest(title, changedBody), version: 2 });
  let calls = 0;
  await assert.rejects(rehearsal.readExactRecipientShareCopy(grant(), invitation(await contentDigest()), recipientID,
    async () => { calls++; return jsonResponse({ contract_version: contract, item: staleItem, access: scope }); }, now), /no longer matches the accepted invitation/);
  assert.equal(calls, 1);

  const corruptedCopy = { ...await item(), body: "Modified local copy with old digest." };
  await assert.rejects(rehearsal.verifyExistingRecipientPanelCopy(
    grant({ state: "revoked", revoked_at: "2027-01-10T00:00:00Z" }), invitation(await contentDigest()), recipientID, corruptedCopy, now,
  ), /does not match the exact accepted item version and digest/);
});

test("recipient read and copy-clear deny a changed item version even when wording digest is unchanged", async () => {
  const accepted = invitation(await contentDigest());
  const sameWordingNewVersion = await item({ version: accepted.item_version + 1 });
  assert.equal(sameWordingNewVersion.content_sha256, accepted.item_content_sha256,
    "the synthetic amendment changes only version metadata, not the content digest");

  let readRequests = 0;
  await assert.rejects(rehearsal.readExactRecipientShareCopy(grant(), accepted, recipientID,
    async () => {
      readRequests += 1;
      return jsonResponse({ contract_version: contract, item: sameWordingNewVersion, access: scope });
    }, now), /exact version, title, and digest/);
  assert.equal(readRequests, 1);

  let parentCopyClears = 0;
  let receiptPosts = 0;
  await assert.rejects(rehearsal.acknowledgeLocalPanelCopyClear(
    grant({ state: "revoked", revoked_at: "2027-01-10T00:00:00Z" }), accepted, recipientID,
    sameWordingNewVersion, true, async () => { parentCopyClears += 1; }, null, now,
    async () => { receiptPosts += 1; return jsonResponse({}); },
  ), /exact accepted item version and digest/);
  assert.equal(parentCopyClears, 0, "the parent cannot clear an item version that differs from the accepted one");
  assert.equal(receiptPosts, 0, "no local-clear receipt is sent for the changed version");
});

test("terminal and ambiguous grant states stay distinct and block future reads", async () => {
  const accepted = invitation();
  const active = rehearsal.assessRecipientGrantForCopyDisposition(grant(), accepted, recipientID, now);
  assert.deepEqual(active, { ok: true, futureReadState: "active" });

  const revoked = rehearsal.assessRecipientGrantForCopyDisposition(
    grant({ state: "revoked", revoked_at: "2027-01-10T00:00:00Z" }), accepted, recipientID, now,
  );
  assert.deepEqual(revoked, { ok: true, futureReadState: "revoked" });
  const surrendered = rehearsal.assessRecipientGrantForCopyDisposition(
    grant({ state: "surrendered", surrendered_at: "2027-01-10T00:00:00Z" }), accepted, recipientID, now,
  );
  assert.deepEqual(surrendered, { ok: true, futureReadState: "surrendered" });

  const later = new Date("2027-02-02T00:00:00Z");
  assert.deepEqual(rehearsal.assessRecipientGrantForCopyDisposition(
    grant({ state: "expired" }), accepted, recipientID, later,
  ), { ok: true, futureReadState: "expired" });
  assert.equal(rehearsal.assessRecipientGrantForCopyDisposition(grant({ state: "unknown" }), accepted, recipientID, now).ok, false);
  assert.equal(rehearsal.assessRecipientGrantForCopyDisposition(
    grant({ state: "revoked" }), accepted, recipientID, now,
  ).ok, false, "a revoked state without its receipt time is ambiguous");
  assert.equal(rehearsal.assessRecipientGrantForCopyDisposition(
    grant({ state: "active", surrendered_at: "2027-01-10T00:00:00Z" }), accepted, recipientID, now,
  ).ok, false, "active state with surrender metadata is contradictory");
  let calls = 0;
  await assert.rejects(rehearsal.readExactRecipientShareCopy(
    grant({ state: "surrendered", surrendered_at: "2027-01-10T00:00:00Z" }), accepted, recipientID,
    async () => { calls++; return jsonResponse({}); }, now,
  ), /Future reads are denied/);
  assert.equal(calls, 0);
});

test("revocation and surrender invalidate cached review keys and discard delayed active reads", async () => {
  assert.notEqual(sharerID, recipientID, "the synthetic owner and recipient are distinct adults");
  assert.notEqual(compartmentID, recipientCompartmentID, "the synthetic adults have distinct compartments");
  const accepted = invitation();
  assert.notEqual(
    rehearsal.recipientCopyReviewKey(grant(), accepted, recipientID),
    rehearsal.recipientCopyReviewKey(grant(), invitation("a".repeat(64), { item_version: accepted.item_version + 1 }), recipientID),
    "a captured item version change invalidates the cached review key even when the digest is unchanged",
  );
  const retainedCopy = { key: rehearsal.recipientCopyReviewKey(grant(), accepted, recipientID), item: await item() };
  const terminalStates = [
    grant({ state: "revoked", revoked_at: "2027-01-10T00:00:00Z" }),
    grant({ state: "surrendered", surrendered_at: "2027-01-10T00:00:00Z" }),
  ];
  let fetchCalls = 0;

  for (const ended of terminalStates) {
    const endedKey = rehearsal.recipientCopyReviewKey(ended, accepted, recipientID);
    assert.notEqual(endedKey, retainedCopy.key, "terminal transition changes the exact review key");
    assert.equal(rehearsal.recipientCopyReviewIsCurrent(retainedCopy, endedKey), false, "an old cached item cannot remain current after the transition");
    assert.equal(rehearsal.canRetainRecipientReadResult(retainedCopy.key, endedKey, ended, accepted, recipientID, now), false,
      "an active-request response arriving after a terminal transition is discarded");
    await assert.rejects(familyPanel.acceptExactFamilyInvitation(accepted, true, async () => {
      fetchCalls += 1;
      return jsonResponse({});
    }), /current pending invitation/);
    await assert.rejects(rehearsal.readExactRecipientShareCopy(ended, accepted, recipientID, async () => {
      fetchCalls += 1;
      return jsonResponse({});
    }, now), /Future reads are denied/);
  }
  assert.equal(fetchCalls, 0, "no content request starts after revoke or surrender");

  await assert.rejects(rehearsal.readExactRecipientShareCopy(grant(), accepted, recipientID,
    async () => jsonResponse({ contract_version: contract, item: await item({ compartment_id: recipientCompartmentID }), access: scope }), now),
  /exact item authorized by this grant/);
});

test("surrender stops future reads once and rejects replay", async () => {
  const surrendered = grant({ state: "surrendered", surrendered_at: "2027-01-10T12:00:00Z" });
  const calls = [];
  const receipt = await rehearsal.surrenderReviewedRecipientGrant(grant(), invitation(), recipientID, true,
    async (path, init) => {
      calls.push({ path: String(path), init, body: JSON.parse(init.body) });
      return jsonResponse({ contract_version: contract, grant: surrendered });
    }, now);
  assert.equal(calls[0].path, `/api/v1/family-sharing/v1/grants/${grantID}/surrender`);
  assert.equal(calls[0].body.confirm_exact_surrender, true);
  assert.equal(receipt.state, "surrendered");

  let replayCalls = 0;
  await assert.rejects(rehearsal.surrenderReviewedRecipientGrant(surrendered, invitation(), recipientID, true,
    async () => { replayCalls++; return jsonResponse({}); }, now), /already ended/);
  assert.equal(replayCalls, 0);

  await assert.rejects(rehearsal.surrenderReviewedRecipientGrant(grant(), invitation(), recipientID, true,
    async () => jsonResponse({ contract_version: contract, grant: { ...surrendered, invitation_id: `finvite_${"9".repeat(32)}` } }), now),
  /exact recipient surrender receipt/);
});

test("local clear requires an ended exact grant, explicit review, and an exact metadata receipt", async () => {
  const shared = await item();
  const surrendered = grant({ state: "surrendered", surrendered_at: "2027-01-10T12:00:00Z" });
  const clearScopes = [];
  const onCopyCleared = async (clearScope) => { clearScopes.push(clearScope); };
  await assert.rejects(rehearsal.acknowledgeLocalPanelCopyClear(
    grant(), invitation(shared.content_sha256), recipientID, shared, true, onCopyCleared, null, now,
  ), /must be revoked or surrendered/);
  await assert.rejects(rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, false, onCopyCleared, null, now,
  ), /before clearing this panel copy/);
  await assert.rejects(rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, true, undefined, null, now,
  ), /parent panel must confirm clearing this exact copy/);

  const apiCalls = [];
  const receipt = await rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, true, onCopyCleared, null, now,
    async (path, init) => {
      apiCalls.push({ path: String(path), init });
      return jsonResponse({
        contract_version: rehearsal.familyCopyDispositionContractVersion,
        receipt: copyDispositionReceipt(surrendered, shared.content_sha256),
      }, 201);
    },
  );
  assert.deepEqual(clearScopes, [{
    grantID,
    invitationID,
    recipientAdultID: recipientID,
    compartmentID,
    itemID,
    contentSha256: shared.content_sha256,
  }]);
  assert.notEqual(clearScopes[0].compartmentID, recipientCompartmentID,
    "the metadata receipt remains bound to the sharer's compartment, not the recipient's compartment");
  assert.equal(receipt.contract_version, rehearsal.familyCopyDispositionContractVersion);
  assert.equal(receipt.acknowledgement, "recipient_reported_local_panel_copy_cleared");
  assert.equal(receipt.grant_state_at_clear, "surrendered");
  assert.equal(receipt.remote_deletion, "not_claimed_or_verified");
  assert.equal(receipt.secure_erasure, "not_claimed_or_verified");
  assert.equal(receipt.acknowledged_at, now.toISOString());
  assert.equal(Object.hasOwn(receipt, "title"), false);
  assert.equal(Object.hasOwn(receipt, "body"), false);
  assert.equal(apiCalls.length, 1);
  assert.equal(apiCalls[0].path, `/api/v1/family-sharing/v1/grants/${grantID}/copy-disposition`);
  assert.equal(apiCalls[0].init.method, "POST");
  assert.equal(apiCalls[0].init.credentials, "same-origin");
  const payload = JSON.parse(apiCalls[0].init.body);
  assert.deepEqual(payload, {
    contract_version: rehearsal.familyCopyDispositionContractVersion,
    compartment_id: compartmentID,
    item_id: itemID,
    content_sha256: shared.content_sha256,
    confirm_panel_copy_cleared: true,
  });
  assert.doesNotMatch(apiCalls[0].init.body, new RegExp(`${title}|${body}`));
  await assert.rejects(rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, true, onCopyCleared, receipt, now,
  ), /Replay is denied/);
  assert.equal(clearScopes.length, 1, "a duplicate acknowledgement does not clear the parent copy again");
});

test("no clear acknowledgement is returned until the exact parent-copy clear callback succeeds", async () => {
  const shared = await item();
  const surrendered = grant({ state: "surrendered", surrendered_at: "2027-01-10T12:00:00Z" });
  let completeUpstreamClear;
  let callbackScope;
  let reportedReceipt;
  let apiCalls = 0;
  let notifyCallbackStarted;
  const callbackStarted = new Promise((resolve) => { notifyCallbackStarted = resolve; });
  const upstreamClear = new Promise((resolve) => { completeUpstreamClear = resolve; });
  const pendingReceipt = rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, true,
    (scopeValue) => { callbackScope = scopeValue; notifyCallbackStarted(); return upstreamClear; }, null, now,
    async () => {
      apiCalls += 1;
      return jsonResponse({ contract_version: rehearsal.familyCopyDispositionContractVersion, receipt: copyDispositionReceipt(surrendered, shared.content_sha256) }, 201);
    },
  ).then((receipt) => { reportedReceipt = receipt; return receipt; });

  await callbackStarted;
  assert.deepEqual(callbackScope, {
    grantID,
    invitationID,
    recipientAdultID: recipientID,
    compartmentID,
    itemID,
    contentSha256: shared.content_sha256,
  });
  assert.equal(reportedReceipt, undefined, "the acknowledgement stays withheld while the parent clear is pending");
  assert.equal(apiCalls, 0, "the metadata endpoint is not called before the parent confirms its copy clear");
  completeUpstreamClear();
  const receipt = await pendingReceipt;
  assert.equal(reportedReceipt, receipt);
  assert.equal(apiCalls, 1);

  let failedReceipt;
  let failedAPICalls = 0;
  const failedClear = rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, true,
    async () => { throw new Error("parent copy clear failed"); }, null, now,
    async () => { failedAPICalls += 1; return jsonResponse({}); },
  ).then((value) => { failedReceipt = value; return value; });
  await assert.rejects(failedClear, /parent copy clear failed/);
  assert.equal(failedReceipt, undefined, "a failed parent clear reports no acknowledgement");
  assert.equal(failedAPICalls, 0, "a failed parent clear never reports to the API");
});

test("uncertain receipt POST can be retried with the same metadata after the panel copy is already cleared", async () => {
  const surrendered = grant({ state: "surrendered", surrendered_at: "2027-01-10T12:00:00Z" });
  const reviewedInvitation = invitation("a".repeat(64));
  const clearScope = {
    grantID,
    invitationID,
    recipientAdultID: recipientID,
    compartmentID,
    itemID,
    contentSha256: reviewedInvitation.item_content_sha256,
  };
  const calls = [];
  const serverReceipt = copyDispositionReceipt(surrendered, reviewedInvitation.item_content_sha256);
  const retryFetcher = async (path, init) => {
    calls.push({ path: String(path), init });
    return jsonResponse({ contract_version: rehearsal.familyCopyDispositionContractVersion, receipt: serverReceipt }, calls.length === 1 ? 201 : 200);
  };
  const first = await rehearsal.recordRecipientCopyDisposition(surrendered, reviewedInvitation, recipientID, clearScope, retryFetcher, now);
  const retry = await rehearsal.recordRecipientCopyDisposition(surrendered, reviewedInvitation, recipientID, clearScope, retryFetcher, now);

  assert.equal(first.id, retry.id);
  assert.equal(first.acknowledged_at, retry.acknowledged_at);
  assert.equal(calls.length, 2);
  assert.equal(calls[0].path, calls[1].path);
  assert.equal(calls[0].init.body, calls[1].init.body, "retry submits the same exact metadata request");
  assert.doesNotMatch(calls[0].init.body, new RegExp(`${title}|${body}`));

  let blockedCalls = 0;
  await assert.rejects(rehearsal.recordRecipientCopyDisposition(grant(), reviewedInvitation, recipientID, clearScope,
    async () => { blockedCalls += 1; return jsonResponse({}); }, now), /must be revoked or surrendered/);
  assert.equal(blockedCalls, 0, "active grants cannot receive copy-clear acknowledgements");
});

test("rendered rehearsal distinguishes future-read status, local clear, and unverified erasure", () => {
  const active = renderToStaticMarkup(React.createElement(rehearsal.FamilySharingCopyDispositionRehearsal, {
    currentAdultID: recipientID,
    grant: grant(),
    invitation: invitation(),
    existingPanelCopy: {
      id: itemID,
      compartment_id: compartmentID,
      title,
      body,
      content_sha256: "a".repeat(64),
      version: 1,
      created_at: "2027-01-01T00:00:00Z",
      updated_at: "2027-01-01T00:00:00Z",
    },
    onCopyCleared: async () => {},
    fetcher: async () => jsonResponse({}),
    clock: () => now,
  }));
  assert.match(active, /Future reads remain allowed while this exact grant is active/);
  assert.match(active, /invitation item version 1/);
  assert.match(active, /End future reads/);
  assert.match(active, /This does not clear a panel copy/);
  assert.match(active, /Secure erasure and remote deletion are not claimed or verified/);

  const blocked = renderToStaticMarkup(React.createElement(rehearsal.FamilySharingCopyDispositionRehearsal, {
    currentAdultID: "adult-synth-other",
    grant: grant(),
    invitation: invitation(),
    onCopyCleared: async () => {},
    clock: () => now,
  }));
  assert.match(blocked, /different adult/);
  assert.doesNotMatch(blocked, /Read this exact shared item|End future reads|Clear current panel copy/);

  const ended = renderToStaticMarkup(React.createElement(rehearsal.FamilySharingCopyDispositionRehearsal, {
    currentAdultID: recipientID,
    grant: grant({ state: "surrendered", surrendered_at: "2027-01-10T12:00:00Z" }),
    invitation: invitation(),
    onCopyCleared: async () => {},
    clock: () => now,
  }));
  assert.match(ended, /recipient surrendered this grant/i);
  assert.doesNotMatch(ended, /Read this exact shared item|End future reads|Clear current panel copy/);
  assert.match(active, /available only after this exact grant is revoked or surrendered/i);
});

test("redacted acknowledgement rendering omits the shared item title and body", async () => {
  const shared = await item();
  const surrendered = grant({ state: "surrendered", surrendered_at: "2027-01-10T12:00:00Z" });
  const receipt = await rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, true, async () => {}, null, now,
    async () => jsonResponse({ contract_version: rehearsal.familyCopyDispositionContractVersion, receipt: copyDispositionReceipt(surrendered, shared.content_sha256) }, 201),
  );
  const markup = renderToStaticMarkup(React.createElement(rehearsal.RecipientCopyDispositionAcknowledgement, { receipt }));
  assert.match(markup, /Synthetic local panel-copy acknowledgement/);
  assert.match(markup, new RegExp(receipt.item_id));
  assert.match(markup, new RegExp(receipt.content_sha256));
  assert.match(markup, /secure erasure and remote deletion are not claimed or verified/i);
  assert.match(markup, /Exact request replay returns the same metadata receipt/i);
  assert.doesNotMatch(markup, new RegExp(`${title}|${body}`));
});
