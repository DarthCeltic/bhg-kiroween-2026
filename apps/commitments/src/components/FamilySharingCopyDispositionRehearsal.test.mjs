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
const reviewedRevision = 10;
const copyOperationID = `fcopyop_${"8".repeat(32)}`;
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

function copyDispositionScope(digest, overrides = {}) {
  return {
    grantID,
    invitationID,
    recipientAdultID: recipientID,
    compartmentID,
    recipientCompartmentID,
    itemID,
    itemVersion: 1,
    contentSha256: digest,
    reviewedRevision,
    operationID: copyOperationID,
    ...overrides,
  };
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
    recipient_compartment_id: recipientCompartmentID,
    item_version: 1,
    reviewed_revision: reviewedRevision,
    operation_id: copyOperationID,
    scope: valueGrant.scope,
    grant_state_at_clear: valueGrant.state,
    acknowledged_at: now.toISOString(),
    secure_erasure: "not_claimed_or_verified",
    remote_deletion: "not_claimed_or_verified",
    ...overrides,
  };
}

function memoryTabStorage() {
  const values = new Map();
  return {
    getItem(key) { return values.get(key) ?? null; },
    setItem(key, value) { values.set(key, String(value)); },
    removeItem(key) { values.delete(key); },
    values,
  };
}

test("one exact redacted copy-clear reference survives a tab remount without retaining wording", async () => {
  const storage = memoryTabStorage();
  const clearScope = copyDispositionScope(await contentDigest());
  rehearsal.savePendingRecipientCopyReceiptReference(storage, clearScope);
  const saved = [...storage.values.values()].join("");
  assert.match(saved, new RegExp(copyOperationID));
  assert.doesNotMatch(saved, new RegExp(`${title}|${body}|"title"|"body"`));
  assert.deepEqual(rehearsal.readPendingRecipientCopyReceiptReference(storage, grantID),
    { scope: clearScope, malformed: false });
  assert.equal(rehearsal.readPendingRecipientCopyReceiptReference(storage,
    `fgrant_${"9".repeat(32)}`).scope, null, "another grant cannot inherit the old copy-clear operation");
  assert.throws(() => rehearsal.savePendingRecipientCopyReceiptReference(storage,
    { ...clearScope, operationID: `fcopyop_${"9".repeat(32)}` }), /Another exact copy-clear operation/);
  assert.equal(rehearsal.discardPendingRecipientCopyReceiptReference(storage,
    { ...clearScope, itemID: `fitem_${"9".repeat(32)}` }), false);
  storage.setItem([...storage.values.keys()][0], JSON.stringify({ schema_version: 1, scope: { ...clearScope, body } }));
  assert.equal(rehearsal.readPendingRecipientCopyReceiptReference(storage, grantID).malformed, true);
  storage.setItem([...storage.values.keys()][0],
    `{"schema_version":1,"scope":${JSON.stringify(clearScope)},"scope":${JSON.stringify(clearScope)}}`);
  assert.equal(rehearsal.readPendingRecipientCopyReceiptReference(storage, grantID).malformed, true,
    "duplicate authority keys in tab metadata cannot become an exact receipt reference");
  storage.setItem([...storage.values.keys()][0], "x".repeat(4097));
  assert.equal(rehearsal.readPendingRecipientCopyReceiptReference(storage, grantID).malformed, true);
  assert.throws(() => rehearsal.savePendingRecipientCopyReceiptReference({
    getItem() { return null; }, setItem() {}, removeItem() {},
  }, clearScope), /could not verify the exact copy-clear reference/,
  "an unretained tab reference must block the local clear before any POST");
});

test("lost recipient copy ACK is recovered after a synthetic remount by exact GET only", async () => {
  const storage = memoryTabStorage();
  const shared = await item();
  const accepted = invitation(shared.content_sha256);
  const ended = grant({ state: "revoked", revoked_at: "2027-01-10T12:00:00Z" });
  const exactScope = copyDispositionScope(shared.content_sha256);
  const serverReceipt = copyDispositionReceipt(ended, shared.content_sha256);
  const panelCopies = { [grantID]: shared };
  const calls = [];
  let receiptReadable = false;
  const fetcher = async (path, init) => {
    calls.push({ path: String(path), method: init.method });
    if (init.method === "POST") { receiptReadable = true; throw new Error("synthetic response lost"); }
    return receiptReadable && calls.filter((call) => call.method === "GET").length > 1
      ? jsonResponse({ contract_version: rehearsal.familyCopyDispositionContractVersion, receipt: serverReceipt })
      : jsonResponse({}, 404);
  };
  await assert.rejects(rehearsal.acknowledgeLocalPanelCopyClear(
    ended, accepted, recipientID, shared,
    { recipientCompartmentID, reviewedRevision, operationID: copyOperationID }, true,
    async (scope) => {
      rehearsal.savePendingRecipientCopyReceiptReference(storage, scope);
      assert.equal(scope.operationID, copyOperationID);
      delete panelCopies[grantID];
    }, null, now, fetcher,
  ), /response was lost.*No second write was sent/);
  assert.equal(panelCopies[grantID], undefined, "the exact BHG panel copy was cleared before its ACK");
  assert.deepEqual(calls.map((call) => call.method), ["POST", "GET"]);

  // A new component instance has no wording or operation state beyond this tab's redacted reference.
  const remounted = rehearsal.readPendingRecipientCopyReceiptReference(storage, grantID);
  assert.deepEqual(remounted.scope, exactScope);
  const requestsBeforeRecovery = calls.length;
  const recovered = await rehearsal.recoverPendingRecipientCopyReceiptReadOnly(
    storage, ended, accepted, recipientID, recipientCompartmentID, fetcher, now);
  assert.deepEqual(recovered, serverReceipt);
  assert.deepEqual(calls.slice(requestsBeforeRecovery).map((call) => call.method), ["GET"]);
  assert.match(calls.at(-1).path, new RegExp(`${grantID}/copy-disposition/operations/${copyOperationID}$`));
  assert.equal(panelCopies[grantID], undefined);

  const pending = renderToStaticMarkup(React.createElement(rehearsal.RecipientCopyDispositionPendingReceipt, {
    scope: remounted.scope, lookupState: "not_found", retryConfirmed: true, canRecover: true,
    allowRetry: false, panelClearVerified: false, busy: false,
    onRetryConfirmed() {}, onRecover() {}, onRetry() {},
  }));
  const receiptView = renderToStaticMarkup(React.createElement(rehearsal.RecipientCopyDispositionAcknowledgement,
    { receipt: recovered }));
  assert.match(pending, /only read-only lookup is available/);
  assert.match(pending, /Panel copy state UNKNOWN/);
  assert.doesNotMatch(pending, /Retry same metadata operation/);
  assert.match(receiptView, /Recipient BHG-managed panel-copy acknowledgement/);
  assert.match(receiptView, /Secure erasure and remote deletion are not claimed or verified/);
  assert.doesNotMatch(receiptView, new RegExp(`${title}|${body}`));

  const newGrant = grant({ id: `fgrant_${"9".repeat(32)}`, invitation_id: `finvite_${"a".repeat(32)}` });
  const newInvitation = invitation(shared.content_sha256,
    { id: newGrant.invitation_id, grant_id: newGrant.id });
  assert.equal(rehearsal.readPendingRecipientCopyReceiptReference(storage, newGrant.id).scope, null);
  assert.equal(rehearsal.rebindVerifiedRecipientCopy(null, "new exact grant", newGrant, newInvitation), null);
  assert.equal(familyPanel.shouldRenderFamilySharingCopyDisposition(newGrant, newInvitation, null,
    true, false, false), false, "a new grant cannot restore the old session copy without a fresh authorized read");
});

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
    sameWordingNewVersion, { recipientCompartmentID, reviewedRevision, operationID: copyOperationID }, true,
    async () => { parentCopyClears += 1; }, null, now,
    async () => { receiptPosts += 1; return jsonResponse({}); },
  ), /exact accepted item version and digest/);
  assert.equal(parentCopyClears, 0, "the parent cannot clear an item version that differs from the accepted one");
  assert.equal(receiptPosts, 0, "no local-clear receipt is sent for the changed version");
});

test("recipient copy-clear requires a fresh exact household-exit receipt for the same compartment", async () => {
  const exitReceipt = {
    adult_id: recipientID,
    compartment_id: recipientCompartmentID,
    state: "exited",
    reviewed_revision: 8,
    revision: 9,
    exited_at: "2027-01-10T12:00:00Z",
    recipient_copies: "recipient_copies_may_remain_outside_bhg_control",
    deletion_status: "no_copy_deletion_performed",
    secure_erasure_status: "not_claimed",
  };
  const calls = [];
  const receipt = await rehearsal.readCurrentRecipientHouseholdExitReceipt(
    recipientID, recipientCompartmentID, 10,
    async (path, init) => {
      calls.push({ path: String(path), init });
      return jsonResponse({ contract_version: "bhg.family-sharing.household-exit.v1", receipt: exitReceipt });
    },
  );
  assert.deepEqual(receipt, exitReceipt);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, "/api/v1/family-sharing/v1/household-exit/receipt");
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal("body" in calls[0].init, false);

  const noExit = await rehearsal.readCurrentRecipientHouseholdExitReceipt(
    recipientID, recipientCompartmentID, 10,
    async () => jsonResponse({ contract_version: "bhg.family-sharing.household-exit.v1", receipt: null }),
  );
  assert.equal(noExit, null, "absence of the exact exit receipt keeps copy acknowledgement unavailable");

  await assert.rejects(rehearsal.readCurrentRecipientHouseholdExitReceipt(
    recipientID, recipientCompartmentID, 8,
    async () => jsonResponse({ contract_version: "bhg.family-sharing.household-exit.v1", receipt: exitReceipt }),
  ), /does not match this recipient compartment and current overview/);
  await assert.rejects(rehearsal.readCurrentRecipientHouseholdExitReceipt(
    recipientID, compartmentID, 10,
    async () => jsonResponse({ contract_version: "bhg.family-sharing.household-exit.v1", receipt: exitReceipt }),
  ), /does not match this recipient compartment and current overview/);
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

test("a previously verified exact copy can be rebound for removal after its grant ends", async () => {
  const shared = await item();
  const accepted = invitation(shared.content_sha256);
  const retained = { key: "active-review", item: shared };
  const ended = grant({ state: "revoked", revoked_at: "2027-01-10T00:00:00Z" });
  const rebound = rehearsal.rebindVerifiedRecipientCopy(retained, "ended-review", ended, accepted);
  assert.deepEqual(rebound, { key: "ended-review", item: shared },
    "the local copy remains available to clear after the active wording is hidden");
  assert.equal(rehearsal.rebindVerifiedRecipientCopy(retained, "changed-review", ended,
    invitation(shared.content_sha256, { item_version: 2 })), null,
  "version drift drops the retained local copy instead of rebinding it to another item version");
});

test("cached wording is shown only under a current active grant", () => {
  assert.equal(rehearsal.shouldRevealRecipientCopyWording("active", true), true);
  assert.equal(rehearsal.shouldRevealRecipientCopyWording("active", false), false,
    "stale overview hides active-grant wording during refresh");
  assert.equal(rehearsal.shouldRevealRecipientCopyWording("revoked", true), false);
  assert.equal(rehearsal.shouldRevealRecipientCopyWording("surrendered", true), false);
  assert.equal(rehearsal.shouldRevealRecipientCopyWording("expired", true), false);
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
  const reviewContext = { recipientCompartmentID, reviewedRevision, operationID: copyOperationID };
  await assert.rejects(rehearsal.acknowledgeLocalPanelCopyClear(
    grant(), invitation(shared.content_sha256), recipientID, shared, reviewContext, true, onCopyCleared, null, now,
  ), /must be revoked or surrendered/);
  await assert.rejects(rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, reviewContext, false, onCopyCleared, null, now,
  ), /before clearing this panel copy/);
  await assert.rejects(rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, reviewContext, true, undefined, null, now,
  ), /parent panel must confirm clearing this exact copy/);

  const apiCalls = [];
  const receipt = await rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, reviewContext, true, onCopyCleared, null, now,
    async (path, init) => {
      apiCalls.push({ path: String(path), init });
      if (init.method === "GET") return jsonResponse({
        contract_version: rehearsal.familyCopyDispositionContractVersion,
        receipt: copyDispositionReceipt(surrendered, shared.content_sha256),
      });
      return jsonResponse({
        contract_version: rehearsal.familyCopyDispositionContractVersion,
        receipt: copyDispositionReceipt(surrendered, shared.content_sha256),
      }, 201);
    },
  );
  assert.deepEqual(clearScopes, [copyDispositionScope(shared.content_sha256)]);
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
  assert.equal(receipt.recipient_compartment_id, recipientCompartmentID);
  assert.equal(receipt.item_version, 1);
  assert.equal(receipt.reviewed_revision, reviewedRevision);
  assert.equal(receipt.operation_id, copyOperationID);
  assert.equal(apiCalls.length, 2, "the write response is followed by exact readback");
  assert.equal(apiCalls[0].path, `/api/v1/family-sharing/v1/grants/${grantID}/copy-disposition`);
  assert.equal(apiCalls[0].init.method, "POST");
  assert.equal(apiCalls[1].path, `/api/v1/family-sharing/v1/grants/${grantID}/copy-disposition/operations/${copyOperationID}`);
  assert.equal(apiCalls[1].init.method, "GET");
  assert.equal(apiCalls[0].init.credentials, "same-origin");
  const payload = JSON.parse(apiCalls[0].init.body);
  assert.deepEqual(payload, {
    contract_version: rehearsal.familyCopyDispositionContractVersion,
    compartment_id: compartmentID,
    recipient_compartment_id: recipientCompartmentID,
    item_id: itemID,
    item_version: 1,
    content_sha256: shared.content_sha256,
    reviewed_revision: reviewedRevision,
    operation_id: copyOperationID,
    confirm_panel_copy_cleared: true,
  });
  assert.doesNotMatch(apiCalls[0].init.body, new RegExp(`${title}|${body}`));
  await assert.rejects(rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, reviewContext, true, onCopyCleared, receipt, now,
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
  const reviewContext = { recipientCompartmentID, reviewedRevision, operationID: copyOperationID };
  const pendingReceipt = rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, reviewContext, true,
    (scopeValue) => { callbackScope = scopeValue; notifyCallbackStarted(); return upstreamClear; }, null, now,
    async () => {
      apiCalls += 1;
      return jsonResponse({ contract_version: rehearsal.familyCopyDispositionContractVersion, receipt: copyDispositionReceipt(surrendered, shared.content_sha256) }, apiCalls === 1 ? 201 : 200);
    },
  ).then((receipt) => { reportedReceipt = receipt; return receipt; });

  await callbackStarted;
  assert.deepEqual(callbackScope, copyDispositionScope(shared.content_sha256));
  assert.equal(reportedReceipt, undefined, "the acknowledgement stays withheld while the parent clear is pending");
  assert.equal(apiCalls, 0, "the metadata endpoint is not called before the parent confirms its copy clear");
  completeUpstreamClear();
  const receipt = await pendingReceipt;
  assert.equal(reportedReceipt, receipt);
  assert.equal(apiCalls, 2, "the write is followed by exact readback");

  let failedReceipt;
  let failedAPICalls = 0;
  const failedClear = rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, reviewContext, true,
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
  const clearScope = copyDispositionScope(reviewedInvitation.item_content_sha256);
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
  assert.equal(calls.length, 4, "each explicit attempt writes once and performs one exact readback");
  assert.deepEqual(calls.map(({ init }) => init.method), ["POST", "GET", "POST", "GET"]);
  assert.equal(calls[0].path, calls[2].path);
  assert.equal(calls[0].init.body, calls[2].init.body, "retry submits the same exact metadata request");
  assert.equal(calls[1].path, calls[3].path, "both attempts read back the same operation ID");
  assert.match(calls[1].path, new RegExp(copyOperationID));
  assert.doesNotMatch(calls[0].init.body, new RegExp(`${title}|${body}`));

  let blockedCalls = 0;
  await assert.rejects(rehearsal.recordRecipientCopyDisposition(grant(), reviewedInvitation, recipientID, clearScope,
    async () => { blockedCalls += 1; return jsonResponse({}); }, now), /must be revoked or surrendered/);
  assert.equal(blockedCalls, 0, "active grants cannot receive copy-clear acknowledgements");
});

test("lost receipt POST is resolved by one exact GET and never by a second write", async () => {
  const surrendered = grant({ state: "surrendered", surrendered_at: "2027-01-10T12:00:00Z" });
  const reviewedInvitation = invitation("a".repeat(64));
  const clearScope = copyDispositionScope(reviewedInvitation.item_content_sha256);
  const receipt = copyDispositionReceipt(surrendered, reviewedInvitation.item_content_sha256);
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push({ path: String(path), init });
    if (init.method === "POST") throw new Error("server committed but response was lost");
    return jsonResponse({ contract_version: rehearsal.familyCopyDispositionContractVersion, receipt });
  };

  const recovered = await rehearsal.recordRecipientCopyDisposition(surrendered, reviewedInvitation, recipientID, clearScope, fetcher, now);
  assert.deepEqual(recovered, receipt);
  assert.deepEqual(calls.map(({ init }) => init.method), ["POST", "GET"]);
  assert.equal(calls[0].path, `/api/v1/family-sharing/v1/grants/${grantID}/copy-disposition`);
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[1].path, `/api/v1/family-sharing/v1/grants/${grantID}/copy-disposition/operations/${copyOperationID}`);
  assert.equal(calls[1].init.cache, "no-store");
  assert.equal("body" in calls[1].init, false, "recovery is a read-only lookup for the same operation ID");
  assert.equal(recovered.recipient_compartment_id, recipientCompartmentID);
  assert.equal(recovered.item_version, 1);
  assert.equal(recovered.reviewed_revision, reviewedRevision);
  assert.equal(recovered.operation_id, copyOperationID);
});

test("UNKNOWN copy disposition is exact-scope bound and exposes GET-only recovery before explicit retry", async () => {
  const surrendered = grant({ state: "surrendered", surrendered_at: "2027-01-10T12:00:00Z" });
  const accepted = invitation("a".repeat(64));
  const clearScope = copyDispositionScope(accepted.item_content_sha256);
  assert.equal(rehearsal.recipientCopyDispositionScopeMatchesCurrentReview(
    clearScope, surrendered, accepted, recipientID, recipientCompartmentID,
  ), true);
  assert.equal(rehearsal.recipientCopyDispositionScopeMatchesCurrentReview(
    clearScope, surrendered, accepted, "adult-synth-other", recipientCompartmentID,
  ), false);
  assert.equal(rehearsal.recipientCopyDispositionScopeMatchesCurrentReview(
    clearScope, surrendered, accepted, recipientID, `fcomp_${"9".repeat(32)}`,
  ), false);
  assert.equal(rehearsal.recipientCopyDispositionScopeMatchesCurrentReview(
    { ...clearScope, reviewedRevision: 0 }, surrendered, accepted, recipientID, recipientCompartmentID,
  ), false);
  assert.equal(rehearsal.recipientCopyDispositionScopeMatchesCurrentReview(
    { ...clearScope, itemVersion: clearScope.itemVersion + 1 }, surrendered, accepted, recipientID, recipientCompartmentID,
  ), false);
  assert.equal(rehearsal.recipientCopyDispositionScopeMatchesCurrentReview(
    { ...clearScope, contentSha256: "b".repeat(64) }, surrendered, accepted, recipientID, recipientCompartmentID,
  ), false);

  const calls = [];
  const missing = await rehearsal.readRecipientCopyDisposition(
    surrendered, accepted, recipientID, clearScope,
    async (path, init) => {
      calls.push({ path: String(path), init });
      return jsonResponse({}, 404);
    }, now,
  );
  assert.equal(missing, null);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, `/api/v1/family-sharing/v1/grants/${grantID}/copy-disposition/operations/${copyOperationID}`);
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal("body" in calls[0].init, false, "receipt recovery must not submit the copy-clear operation");

  const uncertainCalls = [];
  await assert.rejects(rehearsal.recordRecipientCopyDisposition(
    surrendered, accepted, recipientID, clearScope,
    async (_path, init) => {
      uncertainCalls.push(init.method);
      if (init.method === "POST") throw new Error("the first response was lost");
      return jsonResponse({}, 404);
    }, now,
  ), /No second write was sent/);
  assert.deepEqual(uncertainCalls, ["POST", "GET"], "a missing receipt leaves the result UNKNOWN without an automatic repeat POST");

  await assert.rejects(rehearsal.readRecipientCopyDisposition(
    surrendered, accepted, recipientID, clearScope,
    async (path, init) => {
      calls.push({ path: String(path), init });
      return jsonResponse({
        contract_version: rehearsal.familyCopyDispositionContractVersion,
        receipt: copyDispositionReceipt(surrendered, accepted.item_content_sha256, { reviewed_revision: reviewedRevision + 1 }),
      });
    }, now,
  ), /exact metadata-only copy-disposition receipt/);
  assert.equal(calls.length, 2);
  assert.equal(calls[1].init.method, "GET", "a receipt with a different reviewed revision is never accepted");

  const unknownMarkup = renderToStaticMarkup(React.createElement(rehearsal.RecipientCopyDispositionPendingReceipt, {
    scope: clearScope,
    lookupState: "unknown",
    retryConfirmed: false,
    canRecover: true,
    busy: false,
    onRetryConfirmed() {},
    onRecover() {},
    onRetry() {},
  }));
  assert.match(unknownMarkup, /acknowledgement UNKNOWN/);
  assert.match(unknownMarkup, /Check exact receipt \(read only\)/);
  assert.doesNotMatch(unknownMarkup, /Retry same metadata operation/);
  assert.match(unknownMarkup, new RegExp(`Reviewed revision ${reviewedRevision} \\| operation ${copyOperationID}`));
  assert.match(unknownMarkup, /Secure erasure and remote deletion are not claimed or verified/);
  assert.doesNotMatch(unknownMarkup, new RegExp(`${title}|${body}`));

  const notFoundMarkup = renderToStaticMarkup(React.createElement(rehearsal.RecipientCopyDispositionPendingReceipt, {
    scope: clearScope,
    lookupState: "not_found",
    retryConfirmed: false,
    canRecover: true,
    busy: false,
    onRetryConfirmed() {},
    onRecover() {},
    onRetry() {},
  }));
  assert.match(notFoundMarkup, /outcome remains UNKNOWN/);
  assert.match(notFoundMarkup, /authorize one explicit metadata-only retry/);
  assert.match(notFoundMarkup, /<button type="button" disabled="">Retry same metadata operation<\/button>/);

  const changedIdentityMarkup = renderToStaticMarkup(React.createElement(rehearsal.RecipientCopyDispositionPendingReceipt, {
    scope: clearScope,
    lookupState: "unknown",
    retryConfirmed: false,
    canRecover: false,
    busy: false,
    onRetryConfirmed() {},
    onRecover() {},
    onRetry() {},
  }));
  assert.match(changedIdentityMarkup, /current recipient, compartment, invitation, or ended grant no longer matches/);
  assert.match(changedIdentityMarkup, /Check exact receipt \(read only\)<\/button>/);
  assert.match(changedIdentityMarkup, /<button type="button" disabled="">Check exact receipt \(read only\)<\/button>/);
});

test("mismatched recipient or operation readback is rejected without presenting a receipt", async () => {
  const surrendered = grant({ state: "surrendered", surrendered_at: "2027-01-10T12:00:00Z" });
  const reviewedInvitation = invitation("a".repeat(64));
  const clearScope = copyDispositionScope(reviewedInvitation.item_content_sha256);
  let writes = 0;
  await assert.rejects(rehearsal.recordRecipientCopyDisposition(
    surrendered, reviewedInvitation, recipientID, clearScope,
    async (_path, init) => {
      if (init.method === "POST") writes += 1;
      return jsonResponse({
        contract_version: rehearsal.familyCopyDispositionContractVersion,
        receipt: copyDispositionReceipt(surrendered, reviewedInvitation.item_content_sha256, {
          recipient_compartment_id: `fcomp_${"9".repeat(32)}`,
        }),
      }, init.method === "POST" ? 201 : 200);
    }, now,
  ), /exact metadata-only copy-disposition receipt/);
  assert.equal(writes, 1, "the rejected response does not cause an automatic second write");
});

test("rendered rehearsal distinguishes future-read status, local clear, and unverified erasure", () => {
  const active = renderToStaticMarkup(React.createElement(rehearsal.FamilySharingCopyDispositionRehearsal, {
    currentAdultID: recipientID,
    recipientCompartmentID,
    overviewRevision: reviewedRevision,
    overviewCurrent: true,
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
  assert.match(active, new RegExp(`Recipient compartment <code>${recipientCompartmentID}</code>`));
  assert.match(active, new RegExp(`reviewed overview revision ${reviewedRevision}`));
  assert.match(active, /End future reads/);
  assert.match(active, /This does not clear a panel copy/);
  assert.match(active, /Secure erasure and remote deletion are not claimed or verified/);

  const staleOverview = renderToStaticMarkup(React.createElement(rehearsal.FamilySharingCopyDispositionRehearsal, {
    currentAdultID: recipientID,
    recipientCompartmentID,
    overviewRevision: reviewedRevision,
    overviewCurrent: false,
    grant: grant(),
    invitation: invitation(),
    onCopyCleared: async () => {},
    clock: () => now,
  }));
  assert.match(staleOverview, /stale; refresh before acting/);
  assert.match(staleOverview, /<button[^>]*disabled=""[^>]*>End future reads/);

  const blocked = renderToStaticMarkup(React.createElement(rehearsal.FamilySharingCopyDispositionRehearsal, {
    currentAdultID: "adult-synth-other",
    recipientCompartmentID,
    overviewRevision: reviewedRevision,
    overviewCurrent: true,
    grant: grant(),
    invitation: invitation(),
    onCopyCleared: async () => {},
    clock: () => now,
  }));
  assert.match(blocked, /different adult/);
  assert.doesNotMatch(blocked, /Read this exact shared item|End future reads|Clear recipient panel copy/);

  const ended = renderToStaticMarkup(React.createElement(rehearsal.FamilySharingCopyDispositionRehearsal, {
    currentAdultID: recipientID,
    recipientCompartmentID,
    overviewRevision: reviewedRevision,
    overviewCurrent: true,
    grant: grant({ state: "surrendered", surrendered_at: "2027-01-10T12:00:00Z" }),
    invitation: invitation(),
    onCopyCleared: async () => {},
    clock: () => now,
  }));
  assert.match(ended, /recipient surrendered this grant/i);
  assert.doesNotMatch(ended, /Read this exact shared item|End future reads|Clear recipient panel copy/);
  assert.match(active, /available only after this exact grant is revoked or surrendered/i);
});

test("redacted acknowledgement rendering omits the shared item title and body", async () => {
  const shared = await item();
  const surrendered = grant({ state: "surrendered", surrendered_at: "2027-01-10T12:00:00Z" });
  const reviewContext = { recipientCompartmentID, reviewedRevision, operationID: copyOperationID };
  const receipt = await rehearsal.acknowledgeLocalPanelCopyClear(
    surrendered, invitation(shared.content_sha256), recipientID, shared, reviewContext, true, async () => {}, null, now,
    async (_path, init) => jsonResponse({ contract_version: rehearsal.familyCopyDispositionContractVersion,
      receipt: copyDispositionReceipt(surrendered, shared.content_sha256) }, init.method === "POST" ? 201 : 200),
  );
  const markup = renderToStaticMarkup(React.createElement(rehearsal.RecipientCopyDispositionAcknowledgement, { receipt }));
  assert.match(markup, /Recipient BHG-managed panel-copy acknowledgement/);
  assert.match(markup, new RegExp(receipt.item_id));
  assert.match(markup, new RegExp(receipt.content_sha256));
  assert.match(markup, new RegExp(receipt.recipient_compartment_id));
  assert.match(markup, new RegExp(receipt.operation_id));
  assert.match(markup, /source item remains in the owner compartment/);
  assert.match(markup, /secure erasure and remote deletion are not claimed or verified/i);
  assert.match(markup, /Replaying the same operation returns that receipt/i);
  assert.doesNotMatch(markup, new RegExp(`${title}|${body}`));
});
