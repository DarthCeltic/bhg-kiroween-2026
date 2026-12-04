import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let family;
let ackRecovery;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
  ackRecovery = await vite.ssrLoadModule("/src/components/FamilyDeviceSyncAckReloadRecovery.tsx");
});

after(async () => {
  await vite?.close();
});

const contract = "bhg.family-sharing.v1";
const scope = "passport.item.read";

function overview(overrides = {}) {
  return {
    contract_version: contract,
    adult_id: "adult-synth-b",
    compartment_id: "fcomp-b",
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified",
    device_pairing: "not_qualified",
    revision: 2,
    sync_cursor: 0,
    items: [],
    devices: [],
    incoming_invitations: [],
    outgoing_invitations: [],
    incoming_grants: [],
    outgoing_grants: [],
    ...overrides,
  };
}

function invitation(overrides = {}) {
  return {
    id: "finvite-001",
    sharer_adult_id: "adult-synth-a",
    recipient_adult_id: "adult-synth-b",
    compartment_id: "fcomp-a",
    item_id: "fitem-001",
    item_title: "SYNTHETIC_TITLE",
    item_version: 2,
    item_content_sha256: "a".repeat(64),
    scope,
    purpose: "Review one synthetic note",
    state: "pending",
    created_at: "2026-11-04T15:00:00Z",
    expires_at: "2026-11-04T16:00:00Z",
    ...overrides,
  };
}

function grant(overrides = {}) {
  return {
    id: "fgrant-001",
    invitation_id: "finvite-001",
    sharer_adult_id: "adult-synth-a",
    recipient_adult_id: "adult-synth-b",
    compartment_id: "fcomp-a",
    item_id: "fitem-001",
    scope,
    purpose: "Review one synthetic note",
    state: "active",
    granted_at: "2026-11-04T15:01:00Z",
    expires_at: "2026-11-04T16:00:00Z",
    ...overrides,
  };
}

function item(overrides = {}) {
  return {
    id: "fitem-001",
    compartment_id: "fcomp-a",
    title: "SYNTHETIC_TITLE",
    body: "SYNTHETIC_BODY for one exact shared item.",
    content_sha256: "b".repeat(64),
    version: 1,
    created_at: "2026-11-04T15:00:00Z",
    updated_at: "2026-11-04T15:00:00Z",
    ...overrides,
  };
}

function device(overrides = {}) {
  return {
    id: "fdevice_00000000000000000000000000000001",
    adult_id: "adult-synth-a",
    compartment_id: "fcomp-a",
    label: "Synthetic workstation A",
    state: "active",
    cursor: 3,
    created_at: "2026-11-04T15:00:00Z",
    ...overrides,
  };
}

function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

async function contentDigest(title, body) {
  const bytes = new TextEncoder().encode(`${title}\0${body}`);
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
}

test("overview fetch is same-origin, no-store, version-checked, and reports the unqualified store candidate", async () => {
  const calls = [];
  const result = await family.loadFamilySharingOverview(async (path, init) => {
    calls.push({ path: String(path), init });
    return jsonResponse(overview());
  });

  assert.deepEqual(calls[0].path, "/api/v1/family-sharing/v1/me");
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(result.contract_version, contract);
  assert.equal(result.device_pairing, "not_qualified");

  await assert.rejects(
    family.loadFamilySharingOverview(async () => jsonResponse(overview({ contract_version: "bhg.family-sharing.v2" }))),
    /unsupported family-sharing store contract/,
  );
  await assert.rejects(
    family.loadFamilySharingOverview(async () => jsonResponse(overview({ retention: "persistent_database_candidate_unqualified" }))),
    /unsupported family-sharing store contract/,
  );
});

test("copy-disposition consumer stays mounted after clearing a recipient copy for an ended exact grant", () => {
  const ended = grant({ state: "revoked", revoked_at: "2026-11-04T15:30:00Z" });
  const accepted = invitation({ state: "accepted", grant_id: ended.id });
  const recipient = overview({ incoming_invitations: [accepted], incoming_grants: [ended] });

  assert.notEqual(ended.sharer_adult_id, recipient.adult_id, "the synthetic sharer and recipient are distinct adults");
  assert.notEqual(ended.compartment_id, recipient.compartment_id, "the source and recipient compartments are distinct");
  assert.equal(family.shouldMountFamilySharingCopyDisposition(ended, accepted, item()), true,
    "a retained exact copy mounts the review consumer before removal");
  assert.equal(family.shouldMountFamilySharingCopyDisposition(ended, accepted, null), true,
    "after the parent drops its item, the ended-grant consumer stays mounted to preserve receipt/retry state");
  assert.equal(family.shouldRenderFamilySharingCopyDisposition(ended, accepted, item(), true, false, false), true,
    "an ended exact grant keeps its removal/receipt consumer even though cached wording is hidden");
  assert.equal(family.shouldRenderFamilySharingCopyDisposition(ended, accepted, null, false, false, false), true,
    "the ended-grant consumer remains mounted through a stale overview refresh so the operation ID is retained");
  assert.equal(family.shouldRenderFamilySharingCopyDisposition(grant(), accepted, item(), false, false, false), true,
    "an active copy consumer remains mounted through refresh so state is retained while its wording is hidden");
  assert.equal(family.shouldMountFamilySharingCopyDisposition(grant(), accepted, null), false,
    "an active grant with no read copy does not create an empty clear flow");
  assert.equal(family.shouldMountFamilySharingCopyDisposition(ended, undefined, null), false,
    "the exact accepted invitation must remain available to keep the receipt bound to its grant");
});

test("synthetic item creation needs confirmation and writes only into the authenticated adult compartment", async () => {
  const calls = [];
  const created = item({ body: "Owner-entered synthetic context only." });
  const response = await family.createSyntheticFamilyItem("  SYNTHETIC_TITLE  ", "  Owner-entered synthetic context only.  ", true, async (path, init) => {
    calls.push({ path: String(path), init, body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: contract, item: created, access: "owner_compartment" }, 201);
  });

  assert.equal(calls[0].path, "/api/v1/family-sharing/v1/items");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].body.contract_version, contract);
  assert.equal(calls[0].body.confirm_synthetic_only, true);
  assert.equal(calls[0].body.title, "SYNTHETIC_TITLE");
  assert.equal(calls[0].body.body, "Owner-entered synthetic context only.");
  assert.equal("adult_id" in calls[0].body, false, "the client cannot select the compartment owner");
  assert.equal(response.id, created.id);

  let networkCalls = 0;
  await assert.rejects(family.createSyntheticFamilyItem("Title", "Body", false, async () => { networkCalls += 1; return jsonResponse({}); }), /Confirm that this test item/);
  assert.equal(networkCalls, 0);
});

test("family requests distinguish failed reads from a possibly committed write", async () => {
  await assert.rejects(
    family.loadFamilySharingOverview(async () => { throw new Error("offline"); }),
    (error) => error.status === 0 && /No state-changing request was sent/.test(error.message),
  );
  await assert.rejects(
    family.registerSyntheticFamilyDevice("Synthetic workstation A", true, async () => { throw new Error("response lost"); }),
    (error) => error.status === 0 && /may have reached BHG/.test(error.message) && /no automatic retry/.test(error.message),
  );
});

test("owner item review fetches exact current wording and verifies its digest against the summary", async () => {
  const title = "SYNTHETIC_OWNER_TITLE";
  const body = "Exact current synthetic wording.";
  const digest = await contentDigest(title, body);
  const expected = item({
    id: "fitem_00000000000000000000000000000001",
    compartment_id: "fcomp_00000000000000000000000000000001",
    title,
    body,
    content_sha256: digest,
    version: 3,
  });
  const summary = {
    id: expected.id,
    compartment_id: expected.compartment_id,
    title: expected.title,
    content_sha256: expected.content_sha256,
    version: expected.version,
    created_at: expected.created_at,
  };
  const calls = [];
  const reviewed = await family.readOwnedFamilyItem(summary, async (path, init) => {
    calls.push({ path: String(path), init });
    return jsonResponse({ contract_version: contract, item: expected, access: "owner_compartment" });
  });
  assert.equal(calls[0].path, `/api/v1/family-sharing/v1/compartments/${expected.compartment_id}/items/${expected.id}`);
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(reviewed.body, body);
  assert.equal(family.isReviewedFamilyItemCurrent(reviewed, summary), true);
  assert.equal(family.isReviewedFamilyItemCurrent(reviewed, { ...summary, version: 4 }), false);

  await assert.rejects(
    family.readOwnedFamilyItem(summary, async () => jsonResponse({ contract_version: contract, item: { ...expected, version: 4 }, access: "owner_compartment" })),
    (error) => error.status === 409,
  );
  await assert.rejects(
    family.readOwnedFamilyItem(summary, async () => jsonResponse({ contract_version: contract, item: { ...expected, body: "Changed without digest update" }, access: "owner_compartment" })),
    (error) => error.status === 502 && /does not match/.test(error.message),
  );
});

test("offline conflict review fetches only the exact latest owner item and validates its content digest", async () => {
  const title = "SYNTHETIC_LATEST_TITLE";
  const body = "Current saved synthetic wording after another device edit.";
  const digest = await contentDigest(title, body);
  const latest = item({
    id: "fitem_00000000000000000000000000000002",
    compartment_id: "fcomp_00000000000000000000000000000002",
    title,
    body,
    content_sha256: digest,
    version: 4,
  });
  const calls = [];
  const reviewed = await family.readLatestOwnedFamilyItem(latest.compartment_id, latest.id, async (path, init) => {
    calls.push({ path: String(path), init });
    return jsonResponse({ contract_version: contract, item: latest, access: "owner_compartment" });
  });
  assert.equal(calls.length, 1);
  assert.equal(calls[0].path, `/api/v1/family-sharing/v1/compartments/${latest.compartment_id}/items/${latest.id}`);
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(reviewed.version, 4);
  assert.equal(reviewed.body, body);

  await assert.rejects(
    family.readLatestOwnedFamilyItem(latest.compartment_id, latest.id, async () => jsonResponse({ contract_version: contract, item: { ...latest, compartment_id: "fcomp_" + "3".repeat(32) }, access: "owner_compartment" })),
    (error) => error.status === 502 && /current exact item/.test(error.message),
  );
  await assert.rejects(
    family.readLatestOwnedFamilyItem(latest.compartment_id, latest.id, async () => jsonResponse({ contract_version: contract, item: { ...latest, body: "Changed without a new digest" }, access: "owner_compartment" })),
    (error) => error.status === 502 && /does not match its saved digest/.test(error.message),
  );
  await assert.rejects(family.readLatestOwnedFamilyItem("fcomp-b", latest.id, async () => { throw new Error("must not fetch a malformed compartment"); }), /exact synthetic item/);
});

test("owner item readback renders the surviving synthetic sibling citation reference and digests", async () => {
  const title = "Synthetic surviving sibling";
  const body = "Synthetic sibling wording retained after a different source is removed.";
  const cited = item({
    id: "fitem_" + "4".repeat(32), compartment_id: "fcomp_" + "5".repeat(32),
    title, body, content_sha256: await contentDigest(title, body),
    source_id: "synth-sibling-source", source_ref: "synth-sibling-reference",
    source_sha256: "a".repeat(64), citation_start_byte: 12, citation_end_byte: 29,
    citation_quote: "synthetic private quote", citation_quote_sha256: "b".repeat(64), citation_sha256: "c".repeat(64),
  });
  const read = await family.readLatestOwnedFamilyItem(cited.compartment_id, cited.id,
    async () => jsonResponse({ contract_version: contract, item: cited, access: "owner_compartment" }));
  const html = renderToStaticMarkup(React.createElement(family.FamilyItemReviewReceipt, { item: read }));
  assert.match(html, /Saved synthetic source citation/);
  assert.match(html, /synth-sibling-source/);
  assert.match(html, /synth-sibling-reference/);
  assert.match(html, /Selected bytes 12–29/);
  assert.match(html, /citation SHA-256/);
  assert.match(html, /source authenticity and physical custody are unqualified/);
  assert.doesNotMatch(html, /synthetic private quote/);
  const incomplete = renderToStaticMarkup(React.createElement(family.FamilyItemReviewReceipt, {
    item: { ...read, citation_sha256: undefined },
  }));
  assert.doesNotMatch(incomplete, /Saved synthetic source citation/);
});

test("offline conflict review renders retained draft beside exact latest wording and requires a separate choice", () => {
  const pendingBody = "LOCAL_PENDING_SYNTHETIC_EDIT";
  const currentBody = "SAVED_CURRENT_SYNTHETIC_VERSION";
  const current = item({ title: "SYNTHETIC_CURRENT_TITLE", body: currentBody, version: 4 });
  const unconfirmed = renderToStaticMarkup(React.createElement(family.FamilyDeviceSyncConflictReview, {
    conflict: { adultID: "adult-synth-a", compartmentID: current.compartment_id, deviceID: "fdevice-synth-a",
      itemID: current.id, attemptedBaseVersion: 3, serviceRevision: 7, syncCursor: 11, deviceCursor: 9 },
    pendingTitle: "SYNTHETIC_PENDING_TITLE",
    pendingBody,
    currentItem: current,
    checkpoint: { adultID: "adult-synth-a", compartmentID: current.compartment_id, deviceID: "fdevice-synth-a",
      itemID: current.id, serviceRevision: 8, syncCursor: 12, deviceCursor: 9,
      itemVersion: 4, itemDigest: current.content_sha256 },
    confirmed: false,
    disabled: false,
    onReviewLatest() {},
    onConfirm() {},
    onUseLatestBase() {},
    onDiscard() {},
  }));
  assert.match(unconfirmed, /was not saved/);
  assert.match(unconfirmed, /will not retry it automatically/);
  assert.match(unconfirmed, /LOCAL_PENDING_SYNTHETIC_EDIT/);
  assert.match(unconfirmed, /SAVED_CURRENT_SYNTHETIC_VERSION/);
  assert.match(unconfirmed, /Use version 4 as reviewed base/);
  assert.match(unconfirmed, /<button type="button" disabled="">Use version 4 as reviewed base<\/button>/);
  assert.match(unconfirmed, /Discard pending offline edit/);

  const confirmed = renderToStaticMarkup(React.createElement(family.FamilyDeviceSyncConflictReview, {
    conflict: { adultID: "adult-synth-a", compartmentID: current.compartment_id, deviceID: "fdevice-synth-a",
      itemID: current.id, attemptedBaseVersion: 3, serviceRevision: 7, syncCursor: 11, deviceCursor: 9 },
    pendingTitle: "SYNTHETIC_PENDING_TITLE",
    pendingBody,
    currentItem: current,
    checkpoint: { adultID: "adult-synth-a", compartmentID: current.compartment_id, deviceID: "fdevice-synth-a",
      itemID: current.id, serviceRevision: 8, syncCursor: 12, deviceCursor: 9,
      itemVersion: 4, itemDigest: current.content_sha256 },
    confirmed: true,
    disabled: false,
    onReviewLatest() {},
    onConfirm() {},
    onUseLatestBase() {},
    onDiscard() {},
  }));
  assert.match(confirmed, /<button type="button">Use version 4 as reviewed base<\/button>/);
});

test("invitation creation binds recipient, one item, purpose, exact scope, expiry, and explicit confirmation", async () => {
  const calls = [];
  const expected = invitation();
  const summary = {
    id: expected.item_id,
    compartment_id: expected.compartment_id,
    title: expected.item_title,
    content_sha256: expected.item_content_sha256,
    version: 2,
    created_at: expected.created_at,
  };
  const reviewed = item({ ...summary, body: "Reviewed synthetic wording." });
  const result = await family.createExactFamilyInvitation("adult-synth-a", "adult-synth-b", summary, reviewed, "Review one synthetic note", 3600, true, async (path, init) => {
    calls.push({ path: String(path), init, body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: contract, invitation: expected }, 201);
  });

  assert.equal(calls[0].path, "/api/v1/family-sharing/v1/invitations");
  assert.equal(calls[0].body.recipient_adult_id, "adult-synth-b");
  assert.equal(calls[0].body.item_id, "fitem-001");
  assert.equal(calls[0].body.expected_item_version, 2);
  assert.equal(calls[0].body.expected_item_content_sha256, "a".repeat(64));
  assert.equal(calls[0].body.scope, scope);
  assert.equal(calls[0].body.purpose, "Review one synthetic note");
  assert.equal(calls[0].body.expires_in_seconds, 3600);
  assert.equal(calls[0].body.confirm_exact_share, true);
  assert.equal(result.state, "pending");
  assert.equal(result.item_version, 2);

  let networkCalls = 0;
  await assert.rejects(family.createExactFamilyInvitation("adult-synth-a", "adult-synth-b", summary, reviewed, "Purpose", 3600, false, async () => { networkCalls += 1; return jsonResponse({}); }), /Review the recipient/);
  await assert.rejects(family.createExactFamilyInvitation("adult-synth-a", "person@example.invalid", summary, reviewed, "Purpose", 3600, true, async () => { networkCalls += 1; return jsonResponse({}); }), /synthetic adult identity/);
  await assert.rejects(family.createExactFamilyInvitation("adult-synth-a", "adult-synth-a", summary, reviewed, "Purpose", 3600, true, async () => { networkCalls += 1; return jsonResponse({}); }),
    (error) => error.status === 400 && /different synthetic adult/.test(error.message));
  await assert.rejects(family.createExactFamilyInvitation("adult-synth-a", "adult-synth-b", summary, null, "Purpose", 3600, true, async () => { networkCalls += 1; return jsonResponse({}); }), /Read and review/);
  await assert.rejects(family.createExactFamilyInvitation("adult-synth-a", "adult-synth-b", { ...summary, version: 3 }, reviewed, "Purpose", 3600, true, async () => { networkCalls += 1; return jsonResponse({}); }), /Read and review/);
  assert.equal(networkCalls, 0);
});

test("invitation creation fails closed when response version is absent or differs from the reviewed item", async () => {
  const expected = invitation();
  const summary = {
    id: expected.item_id,
    compartment_id: expected.compartment_id,
    title: expected.item_title,
    content_sha256: expected.item_content_sha256,
    version: expected.item_version,
    created_at: expected.created_at,
  };
  const reviewed = item({ ...summary, body: "Reviewed synthetic wording." });
  for (const returned of [
    { ...expected, item_version: undefined },
    { ...expected, item_version: expected.item_version + 1 },
  ]) {
    await assert.rejects(family.createExactFamilyInvitation("adult-synth-a", "adult-synth-b", summary, reviewed, "Review one synthetic note", 3600, true,
      async () => jsonResponse({ contract_version: contract, invitation: returned }, 201)),
    (error) => error.status === 502 && /exact pending invitation/.test(error.message));
  }
});

test("recipient acceptance is a separate exact-scope action and rejects replayed or broad grants", async () => {
  const calls = [];
  const activeGrant = grant();
  const result = await family.acceptExactFamilyInvitation(invitation(), true, async (path, init) => {
    calls.push({ path: String(path), init, body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: contract, grant: activeGrant });
  });

  assert.equal(calls[0].path, "/api/v1/family-sharing/v1/invitations/finvite-001/accept");
  assert.equal(calls[0].init.method, "POST");
  assert.deepEqual(calls[0].body, { contract_version: contract, confirm_exact_scope: true });
  assert.equal(result.scope, scope);
  assert.equal(result.item_id, "fitem-001");

  let networkCalls = 0;
  await assert.rejects(family.acceptExactFamilyInvitation(invitation(), false, async () => { networkCalls += 1; return jsonResponse({}); }), /Review and confirm/);
  await assert.rejects(family.acceptExactFamilyInvitation(invitation({ scope: "passport.compartment.read" }), true, async () => { networkCalls += 1; return jsonResponse({}); }), /current pending invitation/);
  await assert.rejects(family.acceptExactFamilyInvitation(invitation({ state: "stale" }), true, async () => { networkCalls += 1; return jsonResponse({}); }), /current pending invitation/);
  await assert.rejects(family.acceptExactFamilyInvitation(invitation({ item_version: undefined }), true, async () => { networkCalls += 1; return jsonResponse({}); }), /current pending invitation/);
  assert.equal(networkCalls, 0);
});

test("recipient decline is an explicit exact-invitation action with a persisted metadata receipt", async () => {
  const expected = invitation({ state: "declined" });
  const calls = [];
  const result = await family.declineExactFamilyInvitation(invitation(), true, async (path, init) => {
    calls.push({ path: String(path), init, body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: contract, invitation: expected });
  });

  assert.equal(calls[0].path, "/api/v1/family-sharing/v1/invitations/finvite-001/decline");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(calls[0].body, { contract_version: contract, confirm_exact_decline: true });
  assert.equal(result.state, "declined");
  assert.equal(result.grant_id, undefined);

  let networkCalls = 0;
  await assert.rejects(family.declineExactFamilyInvitation(invitation(), false, async () => { networkCalls += 1; return jsonResponse({}); }), /confirm that you decline/);
  await assert.rejects(family.declineExactFamilyInvitation(invitation({ state: "stale" }), true, async () => { networkCalls += 1; return jsonResponse({}); }), /current pending invitation/);
  await assert.rejects(family.declineExactFamilyInvitation(invitation({ recipient_adult_id: "person@example.invalid" }), true, async () => { networkCalls += 1; return jsonResponse({}); }), /current pending invitation/);
  assert.equal(networkCalls, 0);

  await assert.rejects(
    family.declineExactFamilyInvitation(invitation(), true, async () => jsonResponse({ contract_version: contract, invitation: { ...expected, purpose: "Changed purpose" } })),
    (error) => error.status === 502 && /exact declined invitation/.test(error.message),
  );
  await assert.rejects(
    family.declineExactFamilyInvitation(invitation(), true, async () => jsonResponse({ contract_version: contract, invitation: { ...expected, item_version: expected.item_version + 1 } })),
    (error) => error.status === 502 && /exact declined invitation/.test(error.message),
  );
});

test("sharer cancellation is a separately confirmed exact-pending-invitation action", async () => {
  const expected = invitation({ state: "cancelled" });
  const calls = [];
  const result = await family.cancelExactFamilyInvitation(invitation(), true, async (path, init) => {
    calls.push({ path: String(path), init, body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: contract, invitation: expected });
  });

  assert.equal(calls[0].path, "/api/v1/family-sharing/v1/invitations/finvite-001/cancel");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(calls[0].body, { contract_version: contract, confirm_exact_cancel: true });
  assert.equal(result.state, "cancelled");
  assert.equal(result.grant_id, undefined);

  let networkCalls = 0;
  await assert.rejects(family.cancelExactFamilyInvitation(invitation(), false, async () => { networkCalls += 1; return jsonResponse({}); }), /confirm its cancellation/);
  await assert.rejects(family.cancelExactFamilyInvitation(invitation({ state: "declined" }), true, async () => { networkCalls += 1; return jsonResponse({}); }), /current pending invitation/);
  await assert.rejects(family.cancelExactFamilyInvitation(invitation({ sharer_adult_id: "person@example.invalid" }), true, async () => { networkCalls += 1; return jsonResponse({}); }), /current pending invitation/);
  assert.equal(networkCalls, 0);

  await assert.rejects(
    family.cancelExactFamilyInvitation(invitation(), true, async () => jsonResponse({ contract_version: contract, invitation: { ...expected, recipient_adult_id: "adult-synth-c" } })),
    (error) => error.status === 502 && /exact cancelled invitation/.test(error.message),
  );
  await assert.rejects(
    family.cancelExactFamilyInvitation(invitation(), true, async () => jsonResponse({ contract_version: contract, invitation: { ...expected, item_version: expected.item_version + 1 } })),
    (error) => error.status === 502 && /exact cancelled invitation/.test(error.message),
  );
});

test("pending invitation card exposes separately confirmed accept and decline actions", () => {
  const markup = renderToStaticMarkup(React.createElement(family.IncomingFamilyInvitationCard, {
    invitation: invitation(),
    acceptConfirmed: false,
    declineConfirmed: false,
    disabled: false,
    onAcceptConfirm() {},
    onAccept() {},
    onDeclineConfirm() {},
    onDecline() {},
  }));
  assert.match(markup, /I accept this exact item version, scope, purpose, and expiry/);
  assert.match(markup, /Accept exact invitation/);
  assert.match(markup, /I reviewed this exact invitation and decline it/);
  assert.match(markup, /Decline exact invitation/);
  assert.doesNotMatch(markup, /SYNTHETIC_BODY/);
  assert.match(markup, /<button type="button" disabled="">Accept exact invitation<\/button>/);
  assert.match(markup, /<button class="is-danger" type="button" disabled="">Decline exact invitation<\/button>/);

  const missingVersion = renderToStaticMarkup(React.createElement(family.IncomingFamilyInvitationCard, {
    invitation: invitation({ item_version: undefined }),
    acceptConfirmed: true,
    declineConfirmed: false,
    disabled: false,
    onAcceptConfirm() {},
    onAccept() {},
    onDeclineConfirm() {},
    onDecline() {},
  }));
  assert.match(missingVersion, /captured version unavailable/);
  assert.match(missingVersion, /has no captured item version/);
  assert.match(missingVersion, /<button type="button" disabled="">Accept exact invitation<\/button>/);

  const acceptReady = renderToStaticMarkup(React.createElement(family.IncomingFamilyInvitationCard, {
    invitation: invitation(),
    acceptConfirmed: true,
    declineConfirmed: false,
    disabled: false,
    onAcceptConfirm() {},
    onAccept() {},
    onDeclineConfirm() {},
    onDecline() {},
  }));
  assert.match(acceptReady, /<button type="button">Accept exact invitation<\/button>/);
  assert.match(acceptReady, /<button class="is-danger" type="button" disabled="">Decline exact invitation<\/button>/);
});

test("outgoing invitation card requires a separate exact-recipient cancellation confirmation", () => {
  const markup = renderToStaticMarkup(React.createElement(family.OutgoingFamilyInvitationCard, {
    invitation: invitation(),
    cancelConfirmed: false,
    disabled: false,
    onCancelConfirm() {},
    onCancel() {},
  }));
  assert.match(markup, /Pending invitation sent by this adult/);
  assert.match(markup, /I reviewed this exact recipient, item digest, purpose, and expiry/);
  assert.match(markup, /Cancel pending invitation/);
  assert.match(markup, /<button class="is-danger" type="button" disabled="">Cancel pending invitation<\/button>/);
  assert.doesNotMatch(markup, /SYNTHETIC_BODY/);
});

test("invitation and grant receipts expose exact scope and verify recipient acceptance linkage", () => {
  const itemMarkup = renderToStaticMarkup(React.createElement(family.FamilyItemReviewReceipt, { item: item() }));
  assert.match(itemMarkup, /fcomp-a/);
  assert.match(itemMarkup, /fitem-001/);
  assert.match(itemMarkup, /version 1/);
  assert.match(itemMarkup, /Reviewed item digest SHA-256/);
  assert.match(itemMarkup, /SYNTHETIC_BODY/);

  const acceptedInvitation = invitation({ state: "accepted", grant_id: "fgrant-001" });
  const invitationMarkup = renderToStaticMarkup(React.createElement(family.FamilyInvitationScopeReceipt, {
    invitation: invitation(),
    direction: "incoming",
  }));
  assert.match(invitationMarkup, /finvite-001/);
  assert.match(invitationMarkup, /fcomp-a/);
  assert.match(invitationMarkup, /fitem-001/);
  assert.match(invitationMarkup, /captured version 2/);
  assert.match(invitationMarkup, /Invited item digest/);
  assert.match(invitationMarkup, /adult-synth-a/);
  assert.match(invitationMarkup, /passport\.item\.read/);
  assert.match(invitationMarkup, /Review one synthetic note/);

  const grantMarkup = renderToStaticMarkup(React.createElement(family.FamilyGrantPermissionReceipt, {
    grant: grant(),
    invitation: acceptedInvitation,
  }));
  assert.match(grantMarkup, /fgrant-001/);
  assert.match(grantMarkup, /recipient accepted the matching exact invitation/);
  assert.match(grantMarkup, /Owner compartment/);
  assert.match(grantMarkup, /Approved item digest/);
  assert.match(grantMarkup, /Approved item version 2/);
  assert.match(grantMarkup, /active/);

  const mismatchedGrantMarkup = renderToStaticMarkup(React.createElement(family.FamilyGrantPermissionReceipt, {
    grant: grant(),
    invitation: invitation({ state: "accepted", grant_id: "fgrant-other" }),
  }));
  assert.match(mismatchedGrantMarkup, /matching accepted invitation is unavailable/);

  const missingVersionGrantMarkup = renderToStaticMarkup(React.createElement(family.FamilyGrantPermissionReceipt, {
    grant: grant(),
    invitation: invitation({ state: "accepted", grant_id: "fgrant-001", item_version: undefined }),
  }));
  assert.match(missingVersionGrantMarkup, /matching accepted invitation is unavailable/);
  assert.match(missingVersionGrantMarkup, /Approved item version unavailable/);
});

test("expired acceptance stays server-denied and does not expose response content", async () => {
  await assert.rejects(
    family.acceptExactFamilyInvitation(invitation(), true, async () => jsonResponse({ body: "SYNTHETIC_SECRET" }, 410)),
    (error) => error.status === 410 && /no longer active/.test(error.message) && !error.message.includes("SYNTHETIC_SECRET"),
  );
});

test("stale invitation notice explains changed consent and offers no accept action", () => {
  const incoming = renderToStaticMarkup(React.createElement(family.StaleFamilyInvitationNotice, {
    invitation: invitation({ state: "stale" }),
    direction: "incoming",
  }));
  assert.match(incoming, /Changed incoming invitation/);
  assert.match(incoming, /The item changed before you accepted/);
  assert.match(incoming, /No grant was issued/);
  assert.match(incoming, /Ask the sharer for a new invitation/);
  assert.match(incoming, /Prior item digest/);
  assert.doesNotMatch(incoming, /Accept exact invitation|SYNTHETIC_BODY/);

  const outgoing = renderToStaticMarkup(React.createElement(family.StaleFamilyInvitationNotice, {
    invitation: invitation({ state: "stale" }),
    direction: "outgoing",
  }));
  assert.match(outgoing, /Changed outgoing invitation/);
  assert.match(outgoing, /cannot be accepted/);
  assert.match(outgoing, /create a new invitation/);
});

test("expired invitation notice explains that no grant exists and gives a next step", () => {
  const incoming = renderToStaticMarkup(React.createElement(family.ExpiredFamilyInvitationNotice, {
    invitation: invitation({ state: "expired" }),
    direction: "incoming",
  }));
  assert.match(incoming, /Expired incoming invitation/);
  assert.match(incoming, /expired before acceptance/);
  assert.match(incoming, /No grant was created/);
  assert.match(incoming, /Ask the sharer to send a new exact invitation/);
  assert.doesNotMatch(incoming, /Accept exact invitation|SYNTHETIC_BODY/);

  const outgoing = renderToStaticMarkup(React.createElement(family.ExpiredFamilyInvitationNotice, {
    invitation: invitation({ state: "expired" }),
    direction: "outgoing",
  }));
  assert.match(outgoing, /Expired outgoing invitation/);
  assert.match(outgoing, /Review the recipient and send a new exact invitation/);
});

test("declined invitation status is visible to both parties and states that no grant exists", () => {
  const incoming = renderToStaticMarkup(React.createElement(family.DeclinedFamilyInvitationNotice, {
    invitation: invitation({ state: "declined" }),
    direction: "incoming",
  }));
  assert.match(incoming, /Declined incoming invitation/);
  assert.match(incoming, /You declined this exact invitation/);
  assert.match(incoming, /No grant was created/);
  assert.match(incoming, /cannot be accepted later/);
  assert.doesNotMatch(incoming, /Accept exact invitation|SYNTHETIC_BODY/);

  const outgoing = renderToStaticMarkup(React.createElement(family.DeclinedFamilyInvitationNotice, {
    invitation: invitation({ state: "declined" }),
    direction: "outgoing",
  }));
  assert.match(outgoing, /Declined outgoing invitation/);
  assert.match(outgoing, /The recipient declined this exact invitation/);
  assert.match(outgoing, /No grant was created/);
});

test("cancelled invitation notice distinguishes sender withdrawal from recipient refusal", () => {
  const incoming = renderToStaticMarkup(React.createElement(family.CancelledFamilyInvitationNotice, {
    invitation: invitation({ state: "cancelled" }),
    direction: "incoming",
  }));
  assert.match(incoming, /Cancelled incoming invitation/);
  assert.match(incoming, /The sharer cancelled this invitation before acceptance/);
  assert.match(incoming, /No grant was created/);

  const outgoing = renderToStaticMarkup(React.createElement(family.CancelledFamilyInvitationNotice, {
    invitation: invitation({ state: "cancelled" }),
    direction: "outgoing",
  }));
  assert.match(outgoing, /Cancelled outgoing invitation/);
  assert.match(outgoing, /You cancelled this pending invitation before acceptance/);
  assert.match(outgoing, /cannot accept this invitation later/);
  assert.doesNotMatch(incoming + outgoing, /Accept exact invitation|SYNTHETIC_BODY/);
});

test("recipient read uses only the active grant's exact compartment and item", async () => {
  const calls = [];
  const shared = item();
  shared.content_sha256 = await contentDigest(shared.title, shared.body);
  const result = await family.readGrantedFamilyItem(grant(), async (path, init) => {
    calls.push({ path: String(path), init });
    return jsonResponse({ contract_version: contract, item: shared, access: scope });
  });

  assert.equal(calls[0].path, "/api/v1/family-sharing/v1/grants/fgrant-001/items/fitem-001");
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(result.body, shared.body);

  let networkCalls = 0;
  for (const state of ["revoked", "expired", "surrendered"]) {
    await assert.rejects(family.readGrantedFamilyItem(grant({ state }), async () => { networkCalls += 1; return jsonResponse({}); }), /does not authorize/);
  }
  assert.equal(networkCalls, 0);

  await assert.rejects(family.readGrantedFamilyItem(grant(), async () => jsonResponse({
    contract_version: contract,
    item: { ...shared, compartment_id: "fcomp-other" },
    access: scope,
  })), (error) => error.status === 502 && /exact item authorized/.test(error.message));

  await assert.rejects(family.readGrantedFamilyItem(grant(), async () => jsonResponse({ body: "SYNTHETIC_PRIVATE_BODY" }, 404)),
    (error) => error.status === 404 && !error.message.includes("SYNTHETIC_PRIVATE_BODY"));

  await assert.rejects(family.readGrantedFamilyItem(grant(), async () => jsonResponse({
    contract_version: contract,
    item: { ...shared, body: "Different synthetic wording under the old digest." },
    access: scope,
  })), (error) => error.status === 502 && /does not match its saved digest/.test(error.message));
});

test("revoked exact share denies another read and a fresh overview removes its stale panel wording", async () => {
  const active = grant();
  const body = "SYNTHETIC_STALE_BODY for the previously read exact share.";
  const shared = item({ title: "SYNTHETIC_TITLE", body, version: 2 });
  shared.content_sha256 = await contentDigest(shared.title, shared.body);
  const accepted = invitation({
    state: "accepted",
    grant_id: active.id,
    item_version: shared.version,
    item_content_sha256: shared.content_sha256,
    expires_at: active.expires_at,
  });
  const previouslyVisible = { [active.id]: shared };
  const activeOverview = overview({ incoming_grants: [active], incoming_invitations: [accepted] });
  assert.deepEqual(
    family.retainFamilyRecipientReadbacksForCurrentOverview(previouslyVisible, activeOverview),
    previouslyVisible,
    "a fresh overview preserves only the exact copy while its captured grant remains active",
  );

  const revoked = grant({ state: "revoked", revoked_at: "2026-11-04T15:30:00Z" });
  const revokedOverview = overview({ incoming_grants: [revoked], incoming_invitations: [accepted] });
  let contentReads = 0;
  await assert.rejects(
    family.readGrantedFamilyItem(revoked, async () => {
      contentReads += 1;
      return jsonResponse({ contract_version: contract, item: shared, access: scope });
    }),
    (error) => error.status === 409 && /does not authorize a current exact-item read/.test(error.message),
  );
  assert.equal(contentReads, 0, "a revoked scope is rejected before the exact-item endpoint is called");

  const currentReadbacks = family.retainFamilyRecipientReadbacksForCurrentOverview(previouslyVisible, revokedOverview);
  assert.deepEqual(currentReadbacks, {}, "the fresh revoked state removes the old item from the panel readback map");
  const markup = renderToStaticMarkup(React.createElement(React.Fragment, null,
    React.createElement(family.EndedFamilyGrantNotice, { grant: revoked, invitation: accepted, itemTitle: shared.title }),
    React.createElement(family.IncomingFamilyGrantActions, {
      grant: revoked,
      surrenderConfirmed: false,
      disabled: false,
      onRead() {},
      onSurrenderConfirm() {},
      onSurrender() {},
    }),
    currentReadbacks[revoked.id] && React.createElement(family.FamilySharedItemReadback, {
      item: currentReadbacks[revoked.id],
      grantState: revoked.state,
      onForget() {},
    }),
  ));
  assert.match(markup, /Future BHG reads are denied/);
  assert.match(markup, /does not recall a copy already seen/);
  assert.doesNotMatch(markup, /Read this exact item|SYNTHETIC_STALE_BODY/);
  assert.doesNotMatch(markup, /securely erased|secure deletion/);
});

test("F22 cached recipient wording hides during permission refresh and at exact expiry", () => {
  const active = grant({ expires_at: "2026-11-04T16:00:00Z" });
  const accepted = invitation({
    state: "accepted",
    grant_id: active.id,
    item_version: 2,
    item_content_sha256: "a".repeat(64),
    expires_at: active.expires_at,
  });
  const cached = item({
    version: 2,
    title: accepted.item_title,
    content_sha256: accepted.item_content_sha256,
    body: "SYNTHETIC_CACHED_WORDING_MUST_HIDE",
  });
  const beforeExpiry = Date.parse("2026-11-04T15:59:59Z");
  const current = overview({ incoming_grants: [active], incoming_invitations: [accepted] });
  assert.equal(family.familyRecipientReadbackIsCurrent(active, accepted, cached, current, true, beforeExpiry), true);
  assert.equal(family.familyRecipientReadbackIsCurrent(active, accepted, cached, current, false, beforeExpiry), false,
    "starting a refresh hides cached wording until the exact grant is confirmed again");
  assert.equal(family.familyRecipientCopyDisclosureHidden(active, cached, false, false, false), true,
    "the copy-disposition subtree is visually hidden while current permission is being refreshed");
  assert.equal(family.familyRecipientReadbackIsCurrent(active, accepted, cached, current, true, Date.parse(active.expires_at)), false,
    "the panel hides cached wording at the expiry instant even before a fresh server overview changes state");
  assert.equal(family.familyRecipientCopyDisclosureHidden(active, cached, true, true, false), true,
    "the copy-disposition subtree is hidden at the expiry instant");

  for (const ended of [
    grant({ state: "revoked", revoked_at: "2026-11-04T15:30:00Z", expires_at: active.expires_at }),
    grant({ state: "expired", expires_at: "2026-11-04T15:30:00Z" }),
  ]) {
    const endedInvitation = invitation({ state: "accepted", grant_id: ended.id, expires_at: ended.expires_at });
    const endedOverview = overview({ incoming_grants: [ended], incoming_invitations: [endedInvitation] });
    assert.equal(family.familyRecipientReadbackIsCurrent(ended, endedInvitation, cached, endedOverview, true, beforeExpiry), false,
      `${ended.state} grant never keeps cached item wording visible`);
    assert.equal(family.familyRecipientCopyDisclosureHidden(ended, cached, true, ended.state === "expired", false), true,
      `${ended.state} grant hides the copy-disposition subtree`);
    const rendered = renderToStaticMarkup(React.createElement(family.FamilyRecipientCachedContentNotice, {
      grant: ended,
      overviewCurrent: true,
      expiryReached: ended.state === "expired",
    }));
    assert.match(rendered, /Future BHG reads are denied/);
    assert.match(rendered, /copies already received have not been deleted/);
    assert.doesNotMatch(rendered, /SYNTHETIC_CACHED_WORDING_MUST_HIDE/);
  }

  const refreshing = renderToStaticMarkup(React.createElement(family.FamilyRecipientCachedContentNotice, {
    grant: active,
    overviewCurrent: false,
    expiryReached: false,
  }));
  assert.match(refreshing, /Cached wording is hidden until permission is confirmed/);
  assert.match(refreshing, /does not delete copies already received/);
  assert.doesNotMatch(refreshing, /SYNTHETIC_CACHED_WORDING_MUST_HIDE/);

  const expiredReadback = renderToStaticMarkup(React.createElement(family.FamilySharedItemReadback, {
    item: cached,
    grantState: "expired",
    onForget() {},
  }));
  assert.match(expiredReadback, /Cached wording hidden/);
  assert.match(expiredReadback, /Future BHG reads are denied/);
  assert.match(expiredReadback, /does not delete copies already received/);
  assert.doesNotMatch(expiredReadback, /SYNTHETIC_CACHED_WORDING_MUST_HIDE|SYNTHETIC_TITLE/);
});

test("F22 refresh removes only an expired cached share, preserves the recipient private sibling, and performs no content reread", async () => {
  const expiresAt = "2026-11-04T16:00:00Z";
  const active = grant({ expires_at: expiresAt });
  const accepted = invitation({
    state: "accepted",
    grant_id: active.id,
    item_version: 2,
    item_content_sha256: "a".repeat(64),
    expires_at: expiresAt,
  });
  const cachedSharedItem = item({
    version: 2,
    content_sha256: accepted.item_content_sha256,
    body: "SYNTHETIC_EXPIRED_SHARED_BODY_MUST_BE_DROPPED",
  });
  const privateSibling = item({
    id: "fitem-recipient-private-sibling",
    compartment_id: "fcomp-b",
    title: "SYNTHETIC_RECIPIENT_PRIVATE_SIBLING",
    body: "Private to the recipient adult's own compartment.",
    content_sha256: "c".repeat(64),
    version: 4,
  });
  const readbacksBeforeRefresh = { [active.id]: cachedSharedItem };
  const justBeforeExpiry = Date.parse("2026-11-04T15:59:59Z");
  const activeOverview = overview({
    items: [privateSibling],
    incoming_grants: [active],
    incoming_invitations: [accepted],
  });
  assert.deepEqual(
    family.retainFamilyRecipientReadbacksForCurrentOverview(readbacksBeforeRefresh, activeOverview, justBeforeExpiry),
    readbacksBeforeRefresh,
    "the exact recipient readback is retained immediately before the captured expiry",
  );

  const expired = { ...active, state: "expired" };
  const refreshedOverview = overview({
    revision: activeOverview.revision + 1,
    items: [privateSibling],
    incoming_grants: [expired],
    incoming_invitations: [accepted],
  });
  const requests = [];
  const refreshed = await family.loadFamilySharingOverview(async (path, init) => {
    requests.push({ path: String(path), init });
    return jsonResponse(refreshedOverview);
  });
  const afterExpiry = Date.parse("2026-11-04T16:00:01Z");
  const readbacksAfterRefresh = family.retainFamilyRecipientReadbacksForCurrentOverview(
    readbacksBeforeRefresh,
    refreshed,
    afterExpiry,
  );

  assert.deepEqual(readbacksAfterRefresh, {}, "the fresh expired grant drops its previously cached item body");
  assert.deepEqual(refreshed.items, [privateSibling], "the recipient's separate private sibling item remains in their compartment");
  assert.deepEqual(requests.map(({ path, init }) => [path, init.method, init.cache]), [
    ["/api/v1/family-sharing/v1/me", "GET", "no-store"],
  ], "expiry reconciliation performs only the fresh overview read, with no exact-item content GET");

  const expiredCard = renderToStaticMarkup(React.createElement(family.FamilyRecipientGrantCard, {
    currentAdultID: refreshed.adult_id,
    overview: refreshed,
    overviewCurrent: true,
    grant: expired,
    invitation: accepted,
    item: readbacksAfterRefresh[expired.id],
    nowMs: afterExpiry,
    surrenderConfirmed: false,
    busy: false,
    onRead() {},
    onSurrenderConfirm() {},
    onSurrender() {},
    onCopyCleared() {},
    onGrantEnded() {},
  }));
  assert.match(expiredCard, /Grant <code>fgrant-001<\/code> \| expired/);
  assert.match(expiredCard, /This share expired/);
  assert.match(expiredCard, /Future BHG reads are denied/);
  assert.match(expiredCard, /does not recall a copy already seen/);
  assert.doesNotMatch(expiredCard, /SYNTHETIC_EXPIRED_SHARED_BODY_MUST_BE_DROPPED/);

  const timeExpiredActiveResponse = renderToStaticMarkup(React.createElement(family.FamilyRecipientCachedContentNotice, {
    grant: active,
    overviewCurrent: true,
    expiryReached: family.familyGrantExpiryReached(active, afterExpiry),
  }));
  assert.match(timeExpiredActiveResponse, /exact grant expiry time has passed/);
  assert.match(timeExpiredActiveResponse, /Future BHG reads are denied/);
  assert.doesNotMatch(timeExpiredActiveResponse, /pending refresh/);
});

test("a denied recipient read refreshes the current permission overview and stays blocked if refresh fails", async () => {
  const calls = [];
  let refreshCount = 0;
  await assert.rejects(
    family.readGrantedFamilyItemAndRefreshOnDenial(grant(), async (path, init) => {
      calls.push({ path: String(path), init });
      return jsonResponse({}, 410);
    }, async () => {
      refreshCount += 1;
      return true;
    }),
    (error) => error.status === 410 && /permission overview was refreshed/.test(error.message),
  );
  assert.deepEqual(calls.map((call) => call.path), ["/api/v1/family-sharing/v1/grants/fgrant-001/items/fitem-001"]);
  assert.equal(refreshCount, 1, "a service revocation/expiry denial causes the mounted panel to reload its grant overview");

  let unavailableRefreshCount = 0;
  await assert.rejects(
    family.readGrantedFamilyItemAndRefreshOnDenial(grant(), async () => jsonResponse({}, 403), async () => {
      unavailableRefreshCount += 1;
      return false;
    }),
    (error) => error.status === 403 && /permission state could not be confirmed/.test(error.message),
  );
  assert.equal(unavailableRefreshCount, 1, "failed overview readback leaves permission state explicitly unknown");

  let integrityRefreshCount = 0;
  await assert.rejects(
    family.readGrantedFamilyItemAndRefreshOnDenial(grant(), async () => jsonResponse({ contract_version: "unsupported" }), async () => {
      integrityRefreshCount += 1;
      return true;
    }),
    (error) => error.status === 502 && /exact item authorized/.test(error.message),
  );
  assert.equal(integrityRefreshCount, 0, "an unreadable response is not relabeled as a permission denial");
});

test("recipient readback is bound to the accepted invitation version and digest", async () => {
  const acceptedGrant = grant();
  const capturedItem = item();
  capturedItem.content_sha256 = await contentDigest(capturedItem.title, capturedItem.body);
  const acceptedInvitation = invitation({
    grant_id: acceptedGrant.id,
    state: "accepted",
    item_version: capturedItem.version,
    item_content_sha256: capturedItem.content_sha256,
    expires_at: acceptedGrant.expires_at,
  });
  let refreshCount = 0;
  const refreshOverview = async () => { refreshCount += 1; return true; };

  const exact = await family.readGrantedFamilyItemAtCapturedInvitation(acceptedGrant, acceptedInvitation, async () => jsonResponse({
    contract_version: contract,
    item: capturedItem,
    access: scope,
  }), refreshOverview);
  assert.equal(exact.version, acceptedInvitation.item_version);
  assert.equal(exact.content_sha256, acceptedInvitation.item_content_sha256);
  assert.equal(refreshCount, 0);

  await assert.rejects(
    family.readGrantedFamilyItemAtCapturedInvitation(acceptedGrant, acceptedInvitation, async () => jsonResponse({
      contract_version: contract,
      item: { ...capturedItem, version: capturedItem.version + 1 },
      access: scope,
    }), refreshOverview),
    (error) => error.status === 409 && /no longer matches the version and digest/.test(error.message) && !error.message.includes(capturedItem.body),
  );
  assert.equal(refreshCount, 1, "same-content amendment still requires a fresh share because the captured version changed");

  const amendedBody = "SYNTHETIC_AMENDED_BODY";
  const amended = {
    ...capturedItem,
    body: amendedBody,
    content_sha256: await contentDigest(capturedItem.title, amendedBody),
  };
  await assert.rejects(
    family.readGrantedFamilyItemAtCapturedInvitation(acceptedGrant, acceptedInvitation, async () => jsonResponse({
      contract_version: contract,
      item: amended,
      access: scope,
    }), refreshOverview),
    (error) => error.status === 409 && /no longer matches the version and digest/.test(error.message) && !error.message.includes(amendedBody),
  );
  assert.equal(refreshCount, 2, "a changed digest is rejected and the permission overview is refreshed");

  let contentReadCalls = 0;
  await assert.rejects(
    family.readGrantedFamilyItemAtCapturedInvitation(acceptedGrant, undefined, async () => {
      contentReadCalls += 1;
      return jsonResponse({});
    }, refreshOverview),
    (error) => error.status === 409 && /no matching accepted exact-item invitation/.test(error.message),
  );
  assert.equal(contentReadCalls, 0, "missing accepted-invitation provenance blocks the request before content read");
  assert.equal(refreshCount, 3);
});

test("recipient read is retained only after a fresh overview confirms the exact active grant and accepted invitation", async () => {
  const activeGrant = grant();
  const sharedItem = item();
  sharedItem.content_sha256 = await contentDigest(sharedItem.title, sharedItem.body);
  const acceptedInvitation = invitation({
    grant_id: activeGrant.id,
    state: "accepted",
    item_version: sharedItem.version,
    item_content_sha256: sharedItem.content_sha256,
    expires_at: activeGrant.expires_at,
  });
  const current = overview({ incoming_grants: [activeGrant], incoming_invitations: [acceptedInvitation] });
  const order = [];
  let observedOverview;
  const result = await family.readGrantedFamilyItemWithPermissionRecheck(
    activeGrant,
    acceptedInvitation,
    async (path) => {
      order.push("exact item read");
      assert.equal(String(path), "/api/v1/family-sharing/v1/grants/fgrant-001/items/fitem-001");
      return jsonResponse({ contract_version: contract, item: sharedItem, access: scope });
    },
    async () => {
      order.push("permission overview read");
      return current;
    },
    (next) => { observedOverview = next; },
  );
  assert.deepEqual(order, ["exact item read", "permission overview read"]);
  assert.equal(result.body, sharedItem.body);
  assert.equal(observedOverview, current, "the mounted panel receives the same fresh overview used for authorization");
  assert.equal(family.familyRecipientReadPermissionMatchesCurrentOverview(activeGrant, acceptedInvitation, current), true);
});

test("recipient read discards returned wording after revoke, surrender, stale invitation, or wrong-owner overview", async () => {
  const activeGrant = grant();
  const sharedItem = item();
  sharedItem.content_sha256 = await contentDigest(sharedItem.title, sharedItem.body);
  const acceptedInvitation = invitation({
    grant_id: activeGrant.id,
    state: "accepted",
    item_version: sharedItem.version,
    item_content_sha256: sharedItem.content_sha256,
    expires_at: activeGrant.expires_at,
  });
  const cases = [
    { name: "revoked grant", latestGrant: { ...activeGrant, state: "revoked", revoked_at: "2026-11-04T15:02:00Z" } },
    { name: "surrendered grant", latestGrant: { ...activeGrant, state: "surrendered", surrendered_at: "2026-11-04T15:02:00Z" } },
    { name: "stale captured invitation", latestInvitation: { ...acceptedInvitation, state: "stale" } },
    { name: "changed captured digest", latestInvitation: { ...acceptedInvitation, item_content_sha256: "c".repeat(64) } },
    { name: "same-content version drift", latestInvitation: { ...acceptedInvitation, item_version: acceptedInvitation.item_version + 1 } },
    { name: "missing accepted invitation", missingInvitation: true },
    { name: "missing current grant", missingGrant: true },
    { name: "changed source compartment", latestGrant: { ...activeGrant, compartment_id: "fcomp-other" } },
    { name: "different authenticated recipient", adultID: "adult-synth-c" },
  ];

  for (const testCase of cases) {
    let overviewObserved = false;
    await assert.rejects(family.readGrantedFamilyItemWithPermissionRecheck(
      activeGrant,
      acceptedInvitation,
      async () => jsonResponse({ contract_version: contract, item: sharedItem, access: scope }),
      async () => {
        overviewObserved = true;
        return overview({
          adult_id: testCase.adultID ?? "adult-synth-b",
          incoming_grants: testCase.missingGrant ? [] : [testCase.latestGrant ?? activeGrant],
          incoming_invitations: testCase.missingInvitation ? [] : [testCase.latestInvitation ?? acceptedInvitation],
        });
      },
    ), (error) => error.status === 409 && /returned wording was discarded/.test(error.message) && !error.message.includes(sharedItem.body));
    assert.equal(overviewObserved, true, `${testCase.name} is checked after the content response`);
  }
});

test("recipient read discards returned wording and marks permission state unknown when the fresh overview fails", async () => {
  const activeGrant = grant();
  const sharedItem = item();
  sharedItem.content_sha256 = await contentDigest(sharedItem.title, sharedItem.body);
  const acceptedInvitation = invitation({
    grant_id: activeGrant.id,
    state: "accepted",
    item_version: sharedItem.version,
    item_content_sha256: sharedItem.content_sha256,
    expires_at: activeGrant.expires_at,
  });
  let contentRead = false;
  await assert.rejects(family.readGrantedFamilyItemWithPermissionRecheck(
    activeGrant,
    acceptedInvitation,
    async () => {
      contentRead = true;
      return jsonResponse({ contract_version: contract, item: sharedItem, access: scope });
    },
    async () => { throw new Error("synthetic overview unavailable"); },
  ), (error) => error.status === 0 && error.permissionStateUnknown === true &&
    /returned wording was discarded/.test(error.message) && !error.message.includes(sharedItem.body));
  assert.equal(contentRead, true, "the unknown-state path follows an exact service response that the panel refuses to retain");
});

test("revoked readback stays clearly labeled and can be removed from the current panel only", () => {
  const first = item();
  const second = item({ id: "fitem-002", title: "SYNTHETIC_OTHER_TITLE", body: "Other synthetic copy." });
  const current = { "fgrant-001": first, "fgrant-002": second };
  const cleared = family.forgetFamilySharedItemView(current, "fgrant-001");
  assert.notEqual(cleared, current);
  assert.deepEqual(Object.keys(cleared), ["fgrant-002"]);
  assert.equal(current["fgrant-001"], first, "clearing the panel view does not mutate its previous React state");

  const markup = renderToStaticMarkup(React.createElement(family.FamilySharedItemReadback, {
    item: first,
    grantState: "revoked",
    onForget() {},
  }));
  assert.match(markup, /Grant revoked/);
  assert.match(markup, /Cached wording hidden/);
  assert.match(markup, /Future BHG reads are denied/);
  assert.match(markup, /does not delete copies already received/);
  assert.match(markup, /Remove this local view/);
  assert.doesNotMatch(markup, /SYNTHETIC_BODY/);
  assert.doesNotMatch(markup, /securely erased|secure deletion/);
});

test("parent panel clears only the exact accepted recipient copy before acknowledging it", () => {
  const active = grant();
  const ended = grant({ state: "revoked", revoked_at: "2026-11-04T15:30:00Z" });
  const copy = item({ content_sha256: "a".repeat(64), version: 2 });
  const accepted = invitation({ state: "accepted", grant_id: active.id, item_version: 2, item_content_sha256: copy.content_sha256 });
  const current = { [active.id]: copy, "fgrant-other": item({ id: "fitem-other" }) };
  const reviewedRevision = 9;
  const exactScope = {
    grantID: active.id,
    invitationID: accepted.id,
    recipientAdultID: active.recipient_adult_id,
    compartmentID: active.compartment_id,
    recipientCompartmentID: "fcomp-b",
    itemID: active.item_id,
    itemVersion: 2,
    contentSha256: accepted.item_content_sha256,
    reviewedRevision,
    operationID: `fcopyop_${"8".repeat(32)}`,
  };
  const reviewedOverview = overview({
    revision: reviewedRevision,
    incoming_grants: [ended],
    incoming_invitations: [accepted],
  });

  assert.equal(family.familyRecipientCopyClearReviewMatchesCurrentOverview(
    reviewedOverview, active.recipient_adult_id, ended, accepted, exactScope,
  ), true);
  assert.equal(family.familyRecipientCopyClearReviewMatchesCurrentOverview(
    overview({ ...reviewedOverview, revision: reviewedRevision + 1 }), active.recipient_adult_id, ended, accepted, exactScope,
  ), false, "a stale reviewed revision cannot clear a copy");
  assert.equal(family.familyRecipientCopyClearReviewMatchesCurrentOverview(
    overview({ ...reviewedOverview, compartment_id: "fcomp-other" }), active.recipient_adult_id, ended, accepted, exactScope,
  ), false, "a different recipient compartment cannot satisfy the reviewed scope");
  assert.equal(family.familyRecipientCopyClearReviewMatchesCurrentOverview(
    overview({ ...reviewedOverview, incoming_invitations: [{ ...accepted, item_version: 3 }] }),
    active.recipient_adult_id, ended, accepted, exactScope,
  ), false, "a changed item version cannot satisfy the reviewed scope");

  const cleared = family.forgetExactFamilyRecipientPanelCopy(current, active.recipient_adult_id, "fcomp-b", reviewedRevision, ended, accepted, exactScope);
  assert.equal(Object.hasOwn(cleared, active.id), false);
  assert.equal(Object.hasOwn(cleared, "fgrant-other"), true);
  assert.equal(Object.hasOwn(current, active.id), true, "clear returns a new map and preserves the prior state object");
  assert.throws(() => family.forgetExactFamilyRecipientPanelCopy(current, active.recipient_adult_id, "fcomp-b", reviewedRevision, ended, accepted,
    { ...exactScope, itemID: "fitem-other" }), /outside this exact accepted recipient grant/);
  assert.throws(() => family.forgetExactFamilyRecipientPanelCopy(current, "adult-synth-other", "fcomp-b", reviewedRevision, ended, accepted, exactScope),
    /outside this exact accepted recipient grant/);
  assert.throws(() => family.forgetExactFamilyRecipientPanelCopy({ ...current, [active.id]: { ...copy, content_sha256: "c".repeat(64) } },
    active.recipient_adult_id, "fcomp-b", reviewedRevision, ended, accepted, exactScope), /no longer present or no longer matches/);
  assert.throws(() => family.forgetExactFamilyRecipientPanelCopy({ ...current, [active.id]: { ...copy, version: 3 } },
    active.recipient_adult_id, "fcomp-b", reviewedRevision, ended, accepted, exactScope), /no longer present or no longer matches/);
  assert.throws(() => family.forgetExactFamilyRecipientPanelCopy(current, active.recipient_adult_id, "fcomp-b", reviewedRevision,
    active, accepted, exactScope), /outside this exact accepted recipient grant/, "an active grant is not eligible for copy-clear acknowledgement");
});

test("revocation requires explicit review and checks a non-erasure receipt", async () => {
  const calls = [];
  const revoked = grant({ state: "revoked", revoked_at: "2026-11-04T15:30:00Z" });
  const result = await family.revokeExactFamilyGrant(grant(), true, async (path, init) => {
    calls.push({ path: String(path), init, body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: contract, grant: revoked });
  });

  assert.equal(calls[0].path, "/api/v1/family-sharing/v1/grants/fgrant-001/revoke");
  assert.deepEqual(calls[0].body, { contract_version: contract, confirm_exact_grant: true });
  assert.equal(result.state, "revoked");

  await assert.rejects(family.revokeExactFamilyGrant(grant(), false, async () => jsonResponse({})), /Review this exact recipient/);
  await assert.rejects(family.revokeExactFamilyGrant(grant(), true, async () => jsonResponse({ error: "SYNTHETIC_PRIVATE_BODY" }, 404)),
    (error) => error.status === 404 && !error.message.includes("SYNTHETIC_PRIVATE_BODY"));
});

test("a stale revocation response reloads grant state without retrying revocation", async () => {
  let refreshCount = 0;
  let revokeCalls = 0;
  await assert.rejects(
    family.revokeExactFamilyGrantAndRefreshOnConflict(grant(), true, async (path, init) => {
      revokeCalls += 1;
      assert.equal(String(path), "/api/v1/family-sharing/v1/grants/fgrant-001/revoke");
      assert.equal(init.method, "POST");
      return jsonResponse({}, 410);
    }, async () => {
      refreshCount += 1;
      return true;
    }),
    (error) => error.status === 410 && /grant overview was refreshed/.test(error.message),
  );
  assert.equal(revokeCalls, 1, "a stale response refreshes state but never retries the revocation write");
  assert.equal(refreshCount, 1);

  let unconfirmedRefreshCount = 0;
  await assert.rejects(
    family.revokeExactFamilyGrantAndRefreshOnConflict(grant(), false, async () => jsonResponse({}), async () => {
      unconfirmedRefreshCount += 1;
      return true;
    }),
    /Review this exact recipient/,
  );
  assert.equal(unconfirmedRefreshCount, 0, "overview refresh does not substitute for the explicit revocation confirmation");
});

test("revocation success requires a newer overview readback of the same grant and accepted invitation", async () => {
  const active = grant();
  const accepted = invitation({ state: "accepted", grant_id: active.id });
  const revoked = grant({ state: "revoked", revoked_at: "2026-11-04T15:30:00Z" });
  const current = overview({
    adult_id: active.sharer_adult_id,
    compartment_id: active.compartment_id,
    revision: 3,
    outgoing_invitations: [accepted],
    outgoing_grants: [revoked],
  });
  const calls = [];
  let published = null;
  const result = await family.revokeExactFamilyGrantWithReadback(active, accepted, 2, true, async (path, init) => {
    calls.push({ path: String(path), init });
    if (init.method === "POST") {
      assert.equal(String(path), "/api/v1/family-sharing/v1/grants/fgrant-001/revoke");
      assert.equal(JSON.parse(init.body).confirm_exact_grant, true);
      return jsonResponse({ contract_version: contract, grant: revoked });
    }
    assert.equal(String(path), "/api/v1/family-sharing/v1/me");
    return jsonResponse(current);
  }, (value) => { published = value; });

  assert.equal(result.receipt.state, "revoked");
  assert.deepEqual(result.overview, current);
  assert.deepEqual(published, current);
  assert.equal(calls.length, 2, "one revoke and one read-only overview request verify the receipt");
  assert.equal(calls[1].init.method, "GET");
  assert.equal(calls[1].init.cache, "no-store");
  assert.doesNotMatch(JSON.stringify(result), /SYNTHETIC_PRIVATE_BODY/u);
});

test("revocation readback mismatch, unavailable readback, and malformed receipt never retry the write", async () => {
  const active = grant();
  const accepted = invitation({ state: "accepted", grant_id: active.id });
  const revoked = grant({ state: "revoked", revoked_at: "2026-11-04T15:30:00Z" });
  let staleConsentRequests = 0;
  await assert.rejects(family.revokeExactFamilyGrantWithReadback(
    active,
    invitation({ id: "finvite-other", state: "accepted", grant_id: active.id }),
    2,
    true,
    async () => { staleConsentRequests += 1; return jsonResponse({}); },
  ), /matching accepted invitation.*No write was sent/u);
  assert.equal(staleConsentRequests, 0, "a consent record outside the exact grant cannot authorize revocation");

  const base = overview({
    adult_id: active.sharer_adult_id,
    compartment_id: active.compartment_id,
    revision: 3,
    outgoing_invitations: [accepted],
    outgoing_grants: [revoked],
  });
  const mismatches = [
    { name: "unchanged revision", value: { ...base, revision: 2 } },
    { name: "still-active grant", value: { ...base, outgoing_grants: [active] } },
    { name: "wrong recipient", value: { ...base, outgoing_grants: [grant({ state: "revoked", revoked_at: revoked.revoked_at, recipient_adult_id: "adult-synth-c" })] } },
    { name: "changed captured digest", value: { ...base, outgoing_invitations: [invitation({ state: "accepted", grant_id: active.id, item_content_sha256: "c".repeat(64) })] } },
  ];
  for (const scenario of mismatches) {
    let writes = 0;
    let reads = 0;
    const resolution = await family.revokeExactFamilyGrantWithReadback(active, accepted, 2, true, async (_path, init) => {
      if (init.method === "POST") {
        writes += 1;
        return jsonResponse({ contract_version: contract, grant: revoked });
      }
      reads += 1;
      return jsonResponse(scenario.value);
    });
    assert.equal(resolution.state, "unverified", scenario.name);
    assert.equal("receipt" in resolution, false, `${scenario.name}: no operation receipt when exact current state is unproven`);
    assert.match(resolution.message, /fresh overview did not confirm/u, scenario.name);
    assert.equal(writes, 1, `${scenario.name}: no duplicate revocation POST`);
    assert.equal(reads, 1, `${scenario.name}: one exact current-state readback`);
  }

  let unavailableWrites = 0;
  const unavailable = await family.revokeExactFamilyGrantWithReadback(active, accepted, 2, true, async (_path, init) => {
    if (init.method === "POST") {
      unavailableWrites += 1;
      return jsonResponse({ contract_version: contract, grant: revoked });
    }
    return jsonResponse({ error: "SYNTHETIC_PRIVATE_BODY" }, 503);
  });
  assert.equal(unavailable.state, "unverified");
  assert.equal("receipt" in unavailable, false);
  assert.match(unavailable.message, /readback is incomplete; no retry was sent/u);
  assert.doesNotMatch(unavailable.message, /SYNTHETIC_PRIVATE_BODY/u);
  assert.equal(unavailableWrites, 1, "unavailable current overview does not retry revocation");

  await assert.rejects(family.revokeExactFamilyGrant(active, true, async () => jsonResponse({
    contract_version: contract,
    grant: { ...revoked, revoked_at: revoked.expires_at },
  })), /exact revoked grant receipt/u, "a revocation at or after expiry is not an exact valid receipt");
  await assert.rejects(family.revokeExactFamilyGrant(active, true, async () => jsonResponse(null)),
    /exact revoked grant receipt/u, "a null response is a malformed receipt, not an uncaught exception");
});

test("lost revoke response uses one no-store overview read and never invents or retries a receipt", async () => {
  const active = grant();
  const accepted = invitation({ state: "accepted", grant_id: active.id });
  const revoked = grant({ state: "revoked", revoked_at: "2026-11-04T15:30:00Z" });
  const revokedOverview = overview({
    adult_id: active.sharer_adult_id,
    compartment_id: active.compartment_id,
    revision: 3,
    outgoing_invitations: [accepted],
    outgoing_grants: [revoked],
  });
  const requests = [];
  const currentState = await family.revokeExactFamilyGrantWithReadback(active, accepted, 2, true, async (path, init) => {
    requests.push({ path: String(path), init });
    if (init.method === "POST") throw new Error("synthetic transport lost the revoke response");
    return jsonResponse(revokedOverview);
  });
  assert.equal(currentState.state, "current_state_verified");
  assert.equal(currentState.grant.state, "revoked");
  assert.equal(currentState.overview.revision, 3);
  assert.equal("receipt" in currentState, false, "current-state readback is not represented as an operation receipt");
  assert.equal(requests.length, 2);
  assert.deepEqual(requests.map(({ init }) => init.method), ["POST", "GET"]);
  assert.equal(requests[1].path, "/api/v1/family-sharing/v1/me");
  assert.equal(requests[1].init.cache, "no-store");

  const unchangedOverview = overview({
    adult_id: active.sharer_adult_id,
    compartment_id: active.compartment_id,
    revision: 2,
    outgoing_invitations: [accepted],
    outgoing_grants: [active],
  });
  let unchangedPosts = 0;
  let unchangedReads = 0;
  const unchanged = await family.revokeExactFamilyGrantWithReadback(active, accepted, 2, true, async (_path, init) => {
    if (init.method === "POST") {
      unchangedPosts += 1;
      throw new Error("synthetic response lost");
    }
    unchangedReads += 1;
    return jsonResponse(unchangedOverview);
  });
  assert.equal(unchanged.state, "unverified");
  assert.equal("receipt" in unchanged, false);
  assert.match(unchanged.message, /does not prove this revocation/u);
  assert.equal(unchangedPosts, 1);
  assert.equal(unchangedReads, 1);

  const mismatchedOverview = {
    ...revokedOverview,
    outgoing_invitations: [invitation({ state: "accepted", grant_id: active.id, item_content_sha256: "d".repeat(64) })],
  };
  const mismatched = await family.revokeExactFamilyGrantWithReadback(active, accepted, 2, true, async (_path, init) => {
    if (init.method === "POST") throw new Error("synthetic response lost");
    return jsonResponse(mismatchedOverview);
  });
  assert.equal(mismatched.state, "unverified");
  assert.equal("receipt" in mismatched, false);
  assert.match(mismatched.message, /does not prove this revocation/u);

  let unavailablePosts = 0;
  let unavailableReads = 0;
  const unavailable = await family.revokeExactFamilyGrantWithReadback(active, accepted, 2, true, async (_path, init) => {
    if (init.method === "POST") {
      unavailablePosts += 1;
      throw new Error("synthetic response lost");
    }
    unavailableReads += 1;
    return jsonResponse({ error: "SYNTHETIC_PRIVATE_BODY" }, 503);
  });
  assert.equal(unavailable.state, "unverified");
  assert.equal("overview" in unavailable, false);
  assert.doesNotMatch(unavailable.message, /SYNTHETIC_PRIVATE_BODY/u);
  assert.equal(unavailablePosts, 1);
  assert.equal(unavailableReads, 1);
});

test("F22 consumer journey reviews one exact share, reads as recipient, revokes, and recovers read-only", async () => {
  const sharerAdultID = "adult-synth-a";
  const recipientAdultID = "adult-synth-b";
  const purpose = "Review one synthetic note";
  const expiresInSeconds = 3600;
  const title = "SYNTHETIC_TITLE";
  const body = "SYNTHETIC_BODY for one exact shared item.";
  const digest = await contentDigest(title, body);
  const sharedItem = item({ title, body, version: 2, content_sha256: digest });
  const summary = {
    id: sharedItem.id,
    compartment_id: sharedItem.compartment_id,
    title: sharedItem.title,
    content_sha256: sharedItem.content_sha256,
    version: sharedItem.version,
    created_at: sharedItem.created_at,
  };
  const pending = invitation({
    item_title: title,
    item_version: sharedItem.version,
    item_content_sha256: digest,
    purpose,
  });
  const active = grant({ expires_at: pending.expires_at });
  const calls = [];
  let actor = sharerAdultID;
  let revision = 1;
  let currentInvitation = null;
  let currentGrant = null;

  const currentOverview = (adultID) => overview(adultID === sharerAdultID
    ? {
      adult_id: sharerAdultID,
      compartment_id: "fcomp-a",
      revision,
      items: [summary],
      outgoing_invitations: currentInvitation ? [currentInvitation] : [],
      outgoing_grants: currentGrant ? [currentGrant] : [],
    }
    : {
      adult_id: recipientAdultID,
      compartment_id: "fcomp-b",
      revision,
      incoming_invitations: currentInvitation ? [currentInvitation] : [],
      incoming_grants: currentGrant ? [currentGrant] : [],
    });

  const fetcher = async (path, init = {}) => {
    const url = String(path);
    const method = init.method ?? "GET";
    calls.push({ actor, url, method, init });
    if (url === "/api/v1/family-sharing/v1/me" && method === "GET") {
      return jsonResponse(currentOverview(actor));
    }
    if (url === "/api/v1/family-sharing/v1/invitations" && method === "POST") {
      assert.equal(actor, sharerAdultID);
      const payload = JSON.parse(init.body);
      assert.deepEqual(payload, {
        contract_version: contract,
        recipient_adult_id: recipientAdultID,
        item_id: sharedItem.id,
        expected_item_version: sharedItem.version,
        expected_item_content_sha256: digest,
        scope,
        purpose,
        expires_in_seconds: expiresInSeconds,
        confirm_exact_share: true,
      });
      currentInvitation = pending;
      revision += 1;
      return jsonResponse({ contract_version: contract, invitation: pending }, 201);
    }
    if (url === `/api/v1/family-sharing/v1/invitations/${pending.id}/accept` && method === "POST") {
      assert.equal(actor, recipientAdultID);
      assert.deepEqual(JSON.parse(init.body), { contract_version: contract, confirm_exact_scope: true });
      currentInvitation = { ...pending, state: "accepted", grant_id: active.id };
      currentGrant = active;
      revision += 1;
      return jsonResponse({ contract_version: contract, grant: currentGrant });
    }
    if (url === `/api/v1/family-sharing/v1/grants/${active.id}/items/${sharedItem.id}` && method === "GET") {
      assert.equal(actor, recipientAdultID, "the exact grant read is made as the recipient adult");
      if (currentGrant?.state !== "active") return jsonResponse({ error: "inactive grant" }, 410);
      return jsonResponse({ contract_version: contract, item: sharedItem, access: scope });
    }
    if (url === `/api/v1/family-sharing/v1/grants/${active.id}/revoke` && method === "POST") {
      assert.equal(actor, sharerAdultID);
      assert.deepEqual(JSON.parse(init.body), { contract_version: contract, confirm_exact_grant: true });
      currentGrant = { ...active, state: "revoked", revoked_at: "2026-11-04T15:30:00Z" };
      revision += 1;
      return jsonResponse({ contract_version: contract, grant: currentGrant });
    }
    throw new Error(`Unexpected synthetic API request: ${method} ${url} as ${actor}`);
  };

  const invitationPreview = renderToStaticMarkup(React.createElement(family.FamilyInvitationScopeReceipt, {
    invitation: pending,
    direction: "outgoing",
  }));
  assert.match(invitationPreview, /adult-synth-b/);
  assert.match(invitationPreview, /fitem-001/);
  assert.match(invitationPreview, /captured version 2/);
  assert.match(invitationPreview, new RegExp(digest));
  assert.match(invitationPreview, /passport\.item\.read/);
  assert.match(invitationPreview, /Review one synthetic note/);
  assert.match(invitationPreview, /expires/);
  const incomingReview = renderToStaticMarkup(React.createElement(family.IncomingFamilyInvitationCard, {
    invitation: pending,
    acceptConfirmed: false,
    declineConfirmed: false,
    disabled: false,
    onAcceptConfirm() {},
    onAccept() {},
    onDeclineConfirm() {},
    onDecline() {},
  }));
  assert.match(incomingReview, /I accept this exact item version, scope, purpose, and expiry/);

  await assert.rejects(
    family.createExactFamilyInvitation(sharerAdultID, recipientAdultID, summary, sharedItem, purpose, expiresInSeconds, false, fetcher),
    /Review the recipient, exact item, purpose, scope, and expiry/u,
  );
  assert.equal(calls.length, 0, "a preview without the explicit share action sends no grant request");
  const createdInvitation = await family.createExactFamilyInvitation(
    sharerAdultID, recipientAdultID, summary, sharedItem, purpose, expiresInSeconds, true, fetcher,
  );
  assert.equal(createdInvitation.state, "pending");
  assert.equal(createdInvitation.item_version, 2);
  assert.equal(createdInvitation.item_content_sha256, digest);

  actor = recipientAdultID;
  const acceptedGrant = await family.acceptExactFamilyInvitation(createdInvitation, true, fetcher);
  assert.equal(acceptedGrant.state, "active");
  assert.equal(acceptedGrant.recipient_adult_id, recipientAdultID);
  const acceptedInvitation = { ...createdInvitation, state: "accepted", grant_id: acceptedGrant.id };
  const recipientOverview = await family.loadFamilySharingOverview(fetcher);
  assert.equal(recipientOverview.adult_id, recipientAdultID);
  assert.equal(recipientOverview.compartment_id, "fcomp-b");
  assert.equal(recipientOverview.incoming_grants[0].id, acceptedGrant.id);
  const readback = await family.readGrantedFamilyItemWithPermissionRecheck(acceptedGrant, acceptedInvitation, fetcher);
  assert.equal(readback.id, sharedItem.id);
  assert.equal(readback.compartment_id, "fcomp-a", "the exact shared source remains in the owner's compartment; no recipient copy is claimed");
  assert.equal(readback.content_sha256, digest);
  assert.ok(calls.some((call) => call.actor === recipientAdultID && call.method === "GET" &&
    call.url === `/api/v1/family-sharing/v1/grants/${acceptedGrant.id}/items/${sharedItem.id}`));

  actor = sharerAdultID;
  const sharerBeforeRevoke = await family.loadFamilySharingOverview(fetcher);
  assert.equal(sharerBeforeRevoke.outgoing_grants[0].id, acceptedGrant.id);
  const revoked = await family.revokeExactFamilyGrantWithReadback(
    acceptedGrant, acceptedInvitation, sharerBeforeRevoke.revision, true, fetcher,
  );
  assert.equal(revoked.state, "receipt_verified");
  assert.equal(revoked.receipt.id, acceptedGrant.id);
  assert.equal(revoked.receipt.state, "revoked");
  assert.equal(revoked.overview.revision, sharerBeforeRevoke.revision + 1);

  actor = recipientAdultID;
  const contentReadCountBeforeDeniedRetry = calls.filter((call) => call.url.endsWith(`/grants/${acceptedGrant.id}/items/${sharedItem.id}`)).length;
  await assert.rejects(
    family.readGrantedFamilyItemWithPermissionRecheck(acceptedGrant, acceptedInvitation, fetcher),
    (error) => error.status === 410 && !error.message.includes(body),
  );
  const contentReadCountAfterDeniedRetry = calls.filter((call) => call.url.endsWith(`/grants/${acceptedGrant.id}/items/${sharedItem.id}`)).length;
  assert.equal(contentReadCountAfterDeniedRetry, contentReadCountBeforeDeniedRetry + 1,
    "the post-revocation request reaches only the exact grant endpoint, which returns denial without wording");

  const remountStart = calls.length;
  const recipientAfterRemount = await family.loadFamilySharingOverview(fetcher);
  assert.equal(recipientAfterRemount.incoming_grants[0].state, "revoked");
  const recoveryMarkup = renderToStaticMarkup(React.createElement(family.EndedFamilyGrantNotice, {
    grant: recipientAfterRemount.incoming_grants[0],
    invitation: recipientAfterRemount.incoming_invitations[0],
    itemTitle: title,
  }));
  assert.match(recoveryMarkup, /revoked/);
  assert.match(recoveryMarkup, /Future BHG reads are denied/);
  assert.match(recoveryMarkup, /does not recall a copy already seen/);
  assert.doesNotMatch(recoveryMarkup, /SYNTHETIC_BODY/);
  const remountRequests = calls.slice(remountStart);
  assert.deepEqual(remountRequests.map(({ method, url }) => [method, url]), [
    ["GET", "/api/v1/family-sharing/v1/me"],
  ], "a fresh recipient view recovers only the current permission overview and sends no writes or content reads");
});

test("expired revocation denial refreshes the exact grant state without retrying", async () => {
  const active = grant();
  const accepted = invitation({ state: "accepted", grant_id: active.id });
  const expired = grant({ state: "expired" });
  const current = overview({
    adult_id: active.sharer_adult_id,
    compartment_id: active.compartment_id,
    revision: 2,
    outgoing_invitations: [accepted],
    outgoing_grants: [expired],
  });
  const calls = [];
  let published = null;
  const resolution = await family.revokeExactFamilyGrantWithReadback(active, accepted, 2, true, async (path, init) => {
    calls.push({ path: String(path), init });
    if (init.method === "POST") return jsonResponse({ error: "expired" }, 410);
    return jsonResponse(current);
  }, (value) => { published = value; });
  assert.equal(resolution.state, "unverified");
  assert.equal("receipt" in resolution, false);
  assert.match(resolution.message, /fresh overview reports expired/u);
  assert.match(resolution.message, /No operation receipt is available; no retry was sent/u);
  assert.equal(calls.filter(({ init }) => init.method === "POST").length, 1);
  assert.equal(calls.filter(({ init }) => init.method === "GET").length, 1);
  assert.deepEqual(published, current, "the exact expired state is available for review after the denial");
});

test("fresh recipient session sees the sharer's revocation and can check only the exact denied read", async () => {
  const ownerCompartment = `fcomp_${"a".repeat(32)}`;
  const recipientCompartment = `fcomp_${"b".repeat(32)}`;
  const revoked = grant({ compartment_id: ownerCompartment, state: "revoked", revoked_at: "2026-11-04T15:30:00Z" });
  const accepted = invitation({ compartment_id: ownerCompartment, state: "accepted", grant_id: revoked.id });
  const fresh = overview({ compartment_id: recipientCompartment, revision: 9, incoming_grants: [revoked], incoming_invitations: [accepted] });
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push([String(path), init.method, init.credentials, init.cache]);
    if (String(path).endsWith("/me")) return jsonResponse(fresh);
    return jsonResponse({ error: "not found" }, 404);
  };
  const recovered = await family.loadFamilySharingOverview(fetcher);
  assert.equal(family.familyRevokedRecipientPermissionMatchesCurrentOverview(revoked, accepted, recovered), true);
  const readback = await family.verifyRevokedRecipientReadDenied(revoked, accepted, recovered, true, fetcher);
  assert.deepEqual(readback, {
    grantID: revoked.id, itemID: revoked.item_id, recipientAdultID: revoked.recipient_adult_id,
    recipientCompartmentID: recipientCompartment, ownerCompartmentID: ownerCompartment,
    reviewedRevision: 9, checkedRevision: 9, revokedAt: revoked.revoked_at, httpStatus: 404,
  });
  assert.deepEqual(calls, [
    ["/api/v1/family-sharing/v1/me", "GET", "same-origin", "no-store"],
    ["/api/v1/family-sharing/v1/me", "GET", "same-origin", "no-store"],
    [`/api/v1/family-sharing/v1/grants/${revoked.id}/items/${revoked.item_id}`, "GET", "same-origin", "no-store"],
    ["/api/v1/family-sharing/v1/me", "GET", "same-origin", "no-store"],
  ], "the fresh check brackets one exact GET with permission reads and sends no write");
  const receipt = renderToStaticMarkup(React.createElement(family.FamilyRevokedRecipientDenialReceipt, { denial: readback }));
  assert.match(receipt, /returned 404 after a fresh permission read at revision 9/);
  assert.match(receipt, new RegExp(revoked.id));
  assert.match(receipt, /does not erase recipient-held copies/);
  assert.doesNotMatch(receipt, /SYNTHETIC_BODY|SYNTHETIC_FORBIDDEN_BODY/);
  const html = renderToStaticMarkup(React.createElement(family.FamilyRecipientGrantCard, {
    currentAdultID: recovered.adult_id, overview: recovered, overviewCurrent: true,
    grant: revoked, invitation: accepted, item: undefined, nowMs: Date.parse("2026-11-04T15:31:00Z"),
    surrenderConfirmed: false, busy: false, onRead() {}, onSurrenderConfirm() {}, onSurrender() {},
    onCopyCleared() {}, onGrantEnded() {},
  }));
  assert.match(html, /The sharer revoked this exact grant/);
  assert.match(html, /Current recipient permission: revoked/);
  assert.match(html, /Verify current BHG read denial/);
  assert.match(html, new RegExp(recipientCompartment));
  assert.match(html, new RegExp(ownerCompartment));
  assert.doesNotMatch(html, /You revoked this share|SYNTHETIC_BODY/);
});

test("two synthetic compartments share one cited item, keep private siblings, then revoke recipient access", async () => {
  const api = "/api/v1/family-sharing/v1";
  const ownerID = "adult-synth-owner-a";
  const recipientID = "adult-synth-owner-b";
  const ownerCompartment = `fcomp_${"a".repeat(32)}`;
  const recipientCompartment = `fcomp_${"b".repeat(32)}`;
  const nowMs = Date.parse("2026-11-08T14:02:00Z");
  const summarize = ({ id, compartment_id, title, content_sha256, version, created_at }) =>
    ({ id, compartment_id, title, content_sha256, version, created_at });
  const sharedTitle = "SYNTHETIC_CITED_SHARED_ITEM";
  const sharedBody = "Synthetic exact shared wording with a source citation.";
  const shared = item({ id: `fitem_${"1".repeat(32)}`, compartment_id: ownerCompartment,
    title: sharedTitle, body: sharedBody, content_sha256: await contentDigest(sharedTitle, sharedBody),
    source_id: "synth-shared-source", source_ref: "synth-shared-reference", source_sha256: "a".repeat(64),
    citation_start_byte: 7, citation_end_byte: 23, citation_quote: "SYNTHETIC_PRIVATE_QUOTE_MUST_NOT_RENDER",
    citation_quote_sha256: "b".repeat(64), citation_sha256: "c".repeat(64) });
  const ownerSibling = item({ id: `fitem_${"2".repeat(32)}`, compartment_id: ownerCompartment,
    title: "SYNTHETIC_OWNER_PRIVATE_SIBLING", body: "SYNTHETIC_OWNER_SIBLING_BODY",
    source_id: "synth-owner-sibling-source", source_ref: "synth-owner-sibling-reference",
    source_sha256: "d".repeat(64), citation_start_byte: 1, citation_end_byte: 9,
    citation_quote_sha256: "e".repeat(64), citation_sha256: "f".repeat(64) });
  const recipientSibling = item({ id: `fitem_${"3".repeat(32)}`, compartment_id: recipientCompartment,
    title: "SYNTHETIC_RECIPIENT_PRIVATE_SIBLING", body: "SYNTHETIC_RECIPIENT_SIBLING_BODY" });
  let ownerState = overview({ adult_id: ownerID, compartment_id: ownerCompartment, revision: 3,
    items: [summarize(shared), summarize(ownerSibling)] });
  let recipientState = overview({ adult_id: recipientID, compartment_id: recipientCompartment, revision: 2,
    items: [summarize(recipientSibling)] });
  const inviteID = `finvite_${"4".repeat(32)}`;
  const grantID = `fgrant_${"5".repeat(32)}`;
  const purpose = "Review one synthetic cited item";
  const expiresAt = "2026-11-08T15:00:00Z";
  let pendingInvite;
  let acceptedInvite;
  let activeGrant;
  const calls = [];
  const ownerFetch = async (path, init) => {
    const url = String(path);
    calls.push([ownerID, init.method, url]);
    if (url === `${api}/me` && init.method === "GET") return jsonResponse(ownerState);
    if (url === `${api}/compartments/${ownerCompartment}/items/${shared.id}` && init.method === "GET")
      return jsonResponse({ contract_version: contract, item: shared, access: "owner_compartment" });
    if (url === `${api}/invitations` && init.method === "POST") {
      const sent = JSON.parse(init.body);
      assert.deepEqual([sent.recipient_adult_id, sent.item_id, sent.expected_item_version,
        sent.expected_item_content_sha256, sent.scope, sent.confirm_exact_share],
      [recipientID, shared.id, shared.version, shared.content_sha256, scope, true]);
      pendingInvite = invitation({ id: inviteID, sharer_adult_id: ownerID, recipient_adult_id: recipientID,
        compartment_id: ownerCompartment, item_id: shared.id, item_title: shared.title,
        item_version: shared.version, item_content_sha256: shared.content_sha256, purpose,
        created_at: "2026-11-08T14:00:00Z", expires_at: expiresAt });
      ownerState = { ...ownerState, revision: 4, outgoing_invitations: [pendingInvite] };
      recipientState = { ...recipientState, revision: 3, incoming_invitations: [pendingInvite] };
      return jsonResponse({ contract_version: contract, invitation: pendingInvite }, 201);
    }
    if (url === `${api}/grants/${grantID}/revoke` && init.method === "POST") {
      assert.equal(JSON.parse(init.body).confirm_exact_grant, true);
      const ended = { ...activeGrant, state: "revoked", revoked_at: "2026-11-08T14:05:00Z" };
      activeGrant = ended;
      ownerState = { ...ownerState, revision: 6, outgoing_grants: [ended] };
      recipientState = { ...recipientState, revision: 5, incoming_grants: [ended] };
      return jsonResponse({ contract_version: contract, grant: ended });
    }
    return jsonResponse({ error: "not found" }, 404);
  };
  const recipientFetch = async (path, init) => {
    const url = String(path);
    calls.push([recipientID, init.method, url]);
    if (url === `${api}/me` && init.method === "GET") return jsonResponse(recipientState);
    if (url === `${api}/invitations/${inviteID}/accept` && init.method === "POST") {
      assert.equal(JSON.parse(init.body).confirm_exact_scope, true);
      acceptedInvite = { ...pendingInvite, state: "accepted", grant_id: grantID };
      activeGrant = grant({ id: grantID, invitation_id: inviteID, sharer_adult_id: ownerID,
        recipient_adult_id: recipientID, compartment_id: ownerCompartment, item_id: shared.id,
        purpose, granted_at: "2026-11-08T14:01:00Z", expires_at: expiresAt });
      ownerState = { ...ownerState, revision: 5, outgoing_invitations: [acceptedInvite], outgoing_grants: [activeGrant] };
      recipientState = { ...recipientState, revision: 4, incoming_invitations: [acceptedInvite], incoming_grants: [activeGrant] };
      return jsonResponse({ contract_version: contract, grant: activeGrant });
    }
    if (url.startsWith(`${api}/grants/${grantID}/items/`) && init.method === "GET") {
      return activeGrant?.state === "active" && url === `${api}/grants/${grantID}/items/${shared.id}`
        ? jsonResponse({ contract_version: contract, item: shared, access: scope })
        : jsonResponse({ error: "not found" }, 404);
    }
    return jsonResponse({ error: "not found" }, 404);
  };

  const ownerBefore = await family.loadFamilySharingOverview(ownerFetch);
  const recipientBefore = await family.loadFamilySharingOverview(recipientFetch);
  assert.notEqual(ownerBefore.adult_id, recipientBefore.adult_id);
  assert.notEqual(ownerBefore.compartment_id, recipientBefore.compartment_id);
  assert.deepEqual(ownerBefore.items.map(({ id }) => id), [shared.id, ownerSibling.id]);
  assert.deepEqual(recipientBefore.items.map(({ id }) => id), [recipientSibling.id]);
  const reviewed = await family.readLatestOwnedFamilyItem(ownerCompartment, shared.id, ownerFetch);
  const createdInvite = await family.createExactFamilyInvitation(ownerID, recipientID,
    summarize(shared), reviewed, purpose, 3600, true, ownerFetch);
  assert.equal(createdInvite.item_id, shared.id);
  const recipientPending = await family.loadFamilySharingOverview(recipientFetch);
  assert.equal(recipientPending.incoming_invitations[0].item_content_sha256, shared.content_sha256);
  const accepted = await family.acceptExactFamilyInvitation(createdInvite, true, recipientFetch);
  assert.equal(accepted.item_id, shared.id);
  const recipientActive = await family.loadFamilySharingOverview(recipientFetch);
  const grantedRead = await family.readGrantedFamilyItemWithPermissionRecheck(accepted, acceptedInvite,
    recipientFetch, () => family.loadFamilySharingOverview(recipientFetch));
  assert.equal(grantedRead.source_ref, shared.source_ref);
  const activeCard = renderToStaticMarkup(React.createElement(family.FamilyRecipientGrantCard, {
    currentAdultID: recipientID, overview: recipientActive, overviewCurrent: true,
    grant: accepted, invitation: acceptedInvite, item: grantedRead, nowMs,
    surrenderConfirmed: false, busy: false, onRead() {}, onSurrenderConfirm() {}, onSurrender() {},
    onCopyCleared() {}, onGrantEnded() {},
  }));
  assert.match(activeCard, /Exact shared source citation/);
  assert.match(activeCard, /synth-shared-reference/);
  assert.match(activeCard, new RegExp(shared.citation_sha256));
  assert.doesNotMatch(activeCard, /synth-owner-sibling-reference|SYNTHETIC_PRIVATE_QUOTE_MUST_NOT_RENDER/);
  await assert.rejects(family.readGrantedFamilyItem({ ...accepted, item_id: ownerSibling.id }, recipientFetch),
    (error) => error.status === 404);
  const siblingCitation = renderToStaticMarkup(React.createElement(family.FamilyRecipientSourceCitationReceipt, {
    item: ownerSibling, grant: accepted, invitation: acceptedInvite,
    overview: recipientActive, overviewCurrent: true, nowMs,
  }));
  assert.equal(siblingCitation, "", "the grant cannot render another owner item or source reference");
  assert.equal(renderToStaticMarkup(React.createElement(family.FamilyRecipientSourceCitationReceipt, {
    item: grantedRead, grant: accepted, invitation: acceptedInvite,
    overview: { ...recipientActive, compartment_id: ownerCompartment }, overviewCurrent: true, nowMs,
  })), "", "a recipient view cannot reuse the owner's compartment");

  const revoked = await family.revokeExactFamilyGrant(accepted, true, ownerFetch);
  assert.equal(revoked.state, "revoked");
  const freshRecipient = await family.loadFamilySharingOverview(recipientFetch);
  assert.deepEqual(family.retainFamilyRecipientReadbacksForCurrentOverview({ [accepted.id]: grantedRead }, freshRecipient, nowMs), {});
  const denial = await family.verifyRevokedRecipientReadDenied(revoked, acceptedInvite, freshRecipient, true, recipientFetch);
  assert.equal(denial.httpStatus, 404);
  const endedCard = renderToStaticMarkup(React.createElement(family.FamilyRecipientGrantCard, {
    currentAdultID: recipientID, overview: freshRecipient, overviewCurrent: true,
    grant: revoked, invitation: acceptedInvite, item: undefined, nowMs: Date.parse("2026-11-08T14:06:00Z"),
    surrenderConfirmed: false, busy: false, onRead() {}, onSurrenderConfirm() {}, onSurrender() {},
    onCopyCleared() {}, onGrantEnded() {},
  }));
  assert.match(endedCard, /Current recipient permission: revoked/);
  assert.doesNotMatch(endedCard, /synth-shared-reference|SYNTHETIC_PRIVATE_QUOTE_MUST_NOT_RENDER/);
  assert.equal(renderToStaticMarkup(React.createElement(family.FamilyRecipientSourceCitationReceipt, {
    item: grantedRead, grant: revoked, invitation: acceptedInvite,
    overview: freshRecipient, overviewCurrent: true, nowMs: Date.parse("2026-11-08T14:06:00Z"),
  })), "", "a cached citation is hidden even if the recipient has not cleared its local copy");
  assert.equal(renderToStaticMarkup(React.createElement(family.FamilyRecipientSourceCitationReceipt, {
    item: grantedRead, grant: accepted, invitation: acceptedInvite,
    overview: recipientActive, overviewCurrent: false, nowMs,
  })), "", "a stale permission overview cannot reveal the citation");
  const freshOwner = await family.loadFamilySharingOverview(ownerFetch);
  assert.deepEqual(freshOwner.items.map(({ id }) => id), [shared.id, ownerSibling.id]);
  assert.deepEqual(freshRecipient.items.map(({ id }) => id), [recipientSibling.id]);
  assert.equal(calls.filter(([adult, method, path]) => adult === recipientID && method === "GET" &&
    path.startsWith(`${api}/grants/${grantID}/items/`)).length, 3,
  "recipient attempts only the exact shared item, an explicitly denied sibling probe, and the post-revoke denial");
});

test("revoked denial check fails closed on stale scope or an unexpected content response", async () => {
  const ownerCompartment = `fcomp_${"a".repeat(32)}`;
  const recipientCompartment = `fcomp_${"b".repeat(32)}`;
  const revoked = grant({ compartment_id: ownerCompartment, state: "revoked", revoked_at: "2026-11-04T15:30:00Z" });
  const accepted = invitation({ compartment_id: ownerCompartment, state: "accepted", grant_id: revoked.id });
  const current = overview({ compartment_id: recipientCompartment, revision: 9, incoming_grants: [revoked], incoming_invitations: [accepted] });
  let calls = 0;
  await assert.rejects(family.verifyRevokedRecipientReadDenied(revoked, accepted, current, false, async () => {
    calls += 1; return jsonResponse(current);
  }), /Refresh the exact revoked recipient grant/);
  await assert.rejects(family.verifyRevokedRecipientReadDenied(revoked, accepted,
    { ...current, adult_id: "adult-synth-other" }, true, async () => { calls += 1; return jsonResponse(current); }), /Refresh the exact revoked recipient grant/);
  assert.equal(calls, 0);
  const changed = { ...current, revision: 10, incoming_grants: [{ ...revoked, item_id: "fitem-other" }] };
  await assert.rejects(family.verifyRevokedRecipientReadDenied(revoked, accepted, current, true, async () => {
    calls += 1; return jsonResponse(changed);
  }), /no longer matches this revoked grant/);
  assert.equal(calls, 1, "a changed current permission sends no item GET");
  await assert.rejects(family.verifyRevokedRecipientReadDenied(revoked, accepted, current, true, async () => {
    calls += 1; return jsonResponse({ ...current, compartment_id: `fcomp_${"c".repeat(32)}` });
  }), /no longer matches this revoked grant/);
  assert.equal(calls, 2, "a changed recipient compartment sends no item GET");
  let bodyRead = false;
  await assert.rejects(family.verifyRevokedRecipientReadDenied(revoked, accepted, current, true, async (path) => {
    calls += 1;
    if (String(path).endsWith("/me")) return jsonResponse(current);
    return {
      status: 200,
      body: { async cancel() {} },
      async json() { bodyRead = true; return { item: { body: "SYNTHETIC_FORBIDDEN_BODY" } }; },
    };
  }), /did not deny this exact revoked-grant read with 404/);
  assert.equal(bodyRead, false, "unexpected item wording is not parsed or displayed");
  assert.equal(calls, 4);
});

test("recipient surrender requires explicit confirmation and matches one exact active grant", async () => {
  const calls = [];
  const surrendered = grant({ state: "surrendered", surrendered_at: "2026-11-04T15:30:00Z" });
  const result = await family.surrenderExactFamilyGrant(grant(), true, async (path, init) => {
    calls.push({ path: String(path), init, body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: contract, grant: surrendered });
  });

  assert.equal(calls[0].path, "/api/v1/family-sharing/v1/grants/fgrant-001/surrender");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(calls[0].body, { contract_version: contract, confirm_exact_surrender: true });
  assert.equal(result.state, "surrendered");
  assert.equal(result.revoked_at, undefined);

  let networkCalls = 0;
  await assert.rejects(family.surrenderExactFamilyGrant(grant(), false, async () => { networkCalls += 1; return jsonResponse({}); }), /ending your access/);
  await assert.rejects(family.surrenderExactFamilyGrant(grant({ state: "revoked" }), true, async () => { networkCalls += 1; return jsonResponse({}); }), /current exact-item share/);
  assert.equal(networkCalls, 0);

  await assert.rejects(
    family.surrenderExactFamilyGrant(grant(), true, async () => jsonResponse({ contract_version: contract, grant: { ...surrendered, item_id: "fitem-other" } })),
    (error) => error.status === 502 && /exact surrendered grant/.test(error.message),
  );
  await assert.rejects(
    family.surrenderExactFamilyGrant(grant(), true, async () => jsonResponse({ contract_version: contract, grant: { ...surrendered, surrendered_at: "not-a-timestamp" } })),
    (error) => error.status === 502 && /exact surrendered grant/.test(error.message),
  );
});

test("recipient surrender control stays disabled until the exact share is confirmed and offers no action once inactive", () => {
  const activeMarkup = renderToStaticMarkup(React.createElement(family.IncomingFamilyGrantActions, {
    grant: grant(),
    surrenderConfirmed: false,
    disabled: false,
    onRead() {},
    onSurrenderConfirm() {},
    onSurrender() {},
  }));
  assert.match(activeMarkup, /Read this exact item/);
  assert.match(activeMarkup, /I reviewed this exact share and want to end my future access/);
  assert.match(activeMarkup, /<button class="is-danger" type="button" disabled="">Stop future access<\/button>/);

  const confirmedMarkup = renderToStaticMarkup(React.createElement(family.IncomingFamilyGrantActions, {
    grant: grant(),
    surrenderConfirmed: true,
    disabled: false,
    onRead() {},
    onSurrenderConfirm() {},
    onSurrender() {},
  }));
  assert.match(confirmedMarkup, /<button class="is-danger" type="button">Stop future access<\/button>/);
  assert.equal(renderToStaticMarkup(React.createElement(family.IncomingFamilyGrantActions, {
    grant: grant({ state: "surrendered" }),
    surrenderConfirmed: false,
    disabled: false,
    onRead() {},
    onSurrenderConfirm() {},
    onSurrender() {},
  })), "");
});

test("surrendered readback hides cached wording without claiming copies were deleted", () => {
  const markup = renderToStaticMarkup(React.createElement(family.FamilySharedItemReadback, {
    item: item(),
    grantState: "surrendered",
    onForget() {},
  }));
  assert.match(markup, /Grant surrendered/);
  assert.match(markup, /Cached wording hidden/);
  assert.match(markup, /Future BHG reads are denied/);
  assert.match(markup, /does not delete copies already received/);
  assert.match(markup, /Remove this local view/);
  assert.doesNotMatch(markup, /SYNTHETIC_BODY/);
  assert.doesNotMatch(markup, /securely erased|secure deletion/);
});

test("sharer sees when a recipient surrendered an outgoing grant without implying remote deletion", () => {
  const surrendered = renderToStaticMarkup(React.createElement(family.EndedFamilyGrantNotice, {
    grant: grant({ state: "surrendered", surrendered_at: "2026-11-04T15:30:00Z" }),
    invitation: invitation({ state: "accepted", grant_id: "fgrant-001" }),
    itemTitle: "SYNTHETIC_TITLE",
  }));
  assert.match(surrendered, /Ended share: surrendered/);
  assert.match(surrendered, /recipient accepted the matching exact invitation/);
  assert.match(surrendered, /Owner compartment/);
  assert.match(surrendered, /fcomp-a/);
  assert.match(surrendered, /fitem-001/);
  assert.match(surrendered, /Approved item digest/);
  assert.match(surrendered, /ended /);
  assert.match(surrendered, /recipient ended their own access/i);
  assert.match(surrendered, /copy already read may remain with the recipient/i);
  assert.doesNotMatch(surrendered, /SYNTHETIC_BODY|securely erased|secure deletion/);

  const revoked = renderToStaticMarkup(React.createElement(family.EndedFamilyGrantNotice, {
    grant: grant({ state: "revoked", revoked_at: "2026-11-04T15:25:00Z" }),
  }));
  assert.match(revoked, /You revoked this share/);
  const expired = renderToStaticMarkup(React.createElement(family.EndedFamilyGrantNotice, {
    grant: grant({ state: "expired" }),
  }));
  assert.match(expired, /This share expired/);
});

test("panel discloses the synthetic store candidate and leaves platform, pairing, and custody unqualified", () => {
  const html = renderToStaticMarkup(React.createElement(family.FamilySharingPanel));
  assert.match(html, /F22 \| TWO-ADULT SYNTHETIC PREVIEW/);
  assert.match(html, /Private compartments and exact-item sharing/);
  assert.match(html, /Close\/reopen state readback is covered by synthetic tests/);
  assert.match(html, /same-user isolation, installed restart recovery, paired-device identity/);
  assert.match(html, /Checking the authenticated adult and family-sharing contract/);
  assert.doesNotMatch(html, /Create exact-item invitation|Accept exact invitation|Revoke this grant/);
});

test("F24 acknowledgement recovery is a nested enter/exit view and does not dispatch when rendered", () => {
  const disclosure = renderToStaticMarkup(React.createElement(family.FamilyDeviceSyncAckRecoveryDisclosure));
  assert.match(disclosure, /<details id="family-device-ack-recovery"/);
  assert.match(disclosure, /F24 \| Recover an uncertain cursor acknowledgement/);
  assert.doesNotMatch(disclosure, /Loading exact-batch acknowledgement recovery/,
    "the collapsed disclosure does not mount the recovery consumer");
  const closed = renderToStaticMarkup(React.createElement(family.FamilyDeviceSyncAckRecoveryPanelMount, { open: false }));
  const entered = renderToStaticMarkup(React.createElement(family.FamilyDeviceSyncAckRecoveryPanelMount, { open: true }));
  assert.equal(closed, "", "closing the native details view unmounts the recovery consumer");
  assert.match(entered, /Loading exact-batch acknowledgement recovery/,
    "opening the native details view mounts the isolated consumer behind its loading boundary");

  let ackCalls = 0;
  const storage = { getItem: () => null, setItem() {}, removeItem() {} };
  const client = {
    async readCurrentOverview() { return overview(); },
    async readChanges() { return {}; },
    async acknowledgeExact() { ackCalls += 1; return {}; },
  };
  renderToStaticMarkup(React.createElement(ackRecovery.FamilyDeviceSyncAckReloadRecovery, { client, storage }));
  assert.equal(ackCalls, 0, "rendering the opened consumer still does not acknowledge a batch");
});

test("F24 reload inspection is read-only and explicit confirmation posts the same reviewed batch", async () => {
  const adultID = "adult-synth-a";
  const compartmentID = `fcomp_${"a".repeat(32)}`;
  const deviceID = `fdevice_${"b".repeat(32)}`;
  const itemID = `fitem_${"c".repeat(32)}`;
  const eventID = `fdevsync_${"d".repeat(32)}`;
  const operationID = `fsyncop_${"e".repeat(32)}`;
  const active = device({ id: deviceID, adult_id: adultID, compartment_id: compartmentID, cursor: 3 });
  const current = overview({
    adult_id: adultID,
    compartment_id: compartmentID,
    revision: 12,
    sync_cursor: 4,
    devices: [active],
  });
  const exactItem = item({ id: itemID, compartment_id: compartmentID, version: 2, content_sha256: "f".repeat(64) });
  const exactBatch = {
    contract_version: family.familyDeviceSyncContractVersion,
    device: active,
    after_cursor: 3,
    next_cursor: 4,
    batch_sha256: "9".repeat(64),
    events: [{ event_id: eventID, adult_id: adultID, device_id: active.id, operation_id: operationID, cursor: 4, item: exactItem, occurred_at: exactItem.updated_at }],
  };
  const calls = [];
  const storageValues = new Map();
  const storage = {
    getItem: (key) => storageValues.get(key) ?? null,
    setItem: (key, value) => storageValues.set(key, String(value)),
    removeItem: (key) => storageValues.delete(key),
  };
  const client = {
    async readCurrentOverview() { return current; },
    async readChanges(currentDevice) { return { ...exactBatch, device: currentDevice }; },
    async acknowledgeExact(currentDevice, intent) {
      calls.push({ currentDevice, intent });
      return {
        contract_version: family.familyDeviceSyncContractVersion,
        device: { ...currentDevice, cursor: 4 },
        receipt: {
          adult_id: adultID,
          device_id: deviceID,
          compartment_id: compartmentID,
          after_cursor: 3,
          next_cursor: 4,
          batch_sha256: exactBatch.batch_sha256,
          acknowledged_at: "2026-11-06T14:00:00Z",
          no_op: false,
        },
        replayed: false,
      };
    },
  };

  const prepared = await ackRecovery.prepareFamilyDeviceSyncAckIntent(deviceID, client, storage);
  assert.equal(calls.length, 0, "review only persists redacted metadata; it does not ack");
  const reloadReview = await ackRecovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
  assert.equal(reloadReview.state, "retry_ready");
  assert.equal(calls.length, 0, "reload inspection is read-only");
  const unchecked = await ackRecovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, reloadReview, false, client, storage);
  assert.equal(unchecked.state, "blocked");
  assert.equal(calls.length, 0, "unchecked confirmation sends no request");
  const confirmed = await ackRecovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, reloadReview, true, client, storage);
  assert.equal(confirmed.state, "receipt_recovered");
  assert.equal(calls.length, 1);
  assert.deepEqual(calls[0].intent.events, prepared.intent.events, "the POST uses the exact reviewed event binding");
  assert.equal(calls[0].intent.request_dispatched, true, "the POST follows the durable dispatch marker");
  assert.equal(calls[0].intent.request_base_revision, 12, "the dispatched request retains its reviewed service revision");
  assert.equal(calls[0].intent.batch_sha256, exactBatch.batch_sha256);
  assert.equal(calls[0].intent.events[0].item_version, exactItem.version);
  assert.equal(calls[0].intent.events[0].content_sha256, exactItem.content_sha256);
  assert.equal("body" in calls[0].intent.events[0], false);
});

test("household exit impact uses only the refreshed overview and preserves exact private-compartment boundaries", () => {
  const current = overview({
    revision: 9,
    incoming_grants: [
      grant({ id: "fgrant-in-active", state: "active" }),
      grant({ id: "fgrant-in-expired", state: "expired" }),
      grant({ id: "fgrant-in-revoked", state: "revoked", revoked_at: "2026-11-05T10:00:00Z" }),
    ],
    outgoing_grants: [grant({
      id: "fgrant-out-active",
      sharer_adult_id: "adult-synth-b",
      recipient_adult_id: "adult-synth-c",
      compartment_id: "fcomp-b",
    })],
    incoming_invitations: [
      invitation({ id: "finvite-in-pending", state: "pending" }),
      invitation({ id: "finvite-in-expired", state: "expired" }),
    ],
    outgoing_invitations: [invitation({
      id: "finvite-out-pending",
      sharer_adult_id: "adult-synth-b",
      recipient_adult_id: "adult-synth-c",
      compartment_id: "fcomp-b",
      state: "pending",
    })],
    devices: [
      device({ id: "fdevice-current-adult", adult_id: "adult-synth-b", compartment_id: "fcomp-b" }),
      device({ id: "fdevice-other-adult", adult_id: "adult-synth-a", compartment_id: "fcomp-a" }),
      device({ id: "fdevice-revoked", adult_id: "adult-synth-b", compartment_id: "fcomp-b", state: "revoked" }),
    ],
  });
  const html = renderToStaticMarkup(React.createElement(family.HouseholdExitImpactView, { overview: current, current: true }));

  assert.match(html, /CURRENT OVERVIEW/);
  assert.match(html, /Current service state · revision 9/);
  assert.match(html, /This adult’s private compartment/);
  assert.match(html, /fcomp-b/);
  assert.match(html, /fgrant-in-active/);
  assert.match(html, /fgrant-in-expired/);
  assert.match(html, /fgrant-in-revoked/);
  assert.match(html, /fgrant-out-active/);
  assert.match(html, /finvite-in-pending/);
  assert.match(html, /finvite-out-pending/);
  assert.doesNotMatch(html, /finvite-in-expired/);
  assert.match(html, /fdevice-current-adult/);
  assert.doesNotMatch(html, /fdevice-other-adult|fdevice-revoked/);
  assert.match(html, /No data has been deleted/);
  assert.match(html, /does not erase content already returned/);
  assert.match(html, /does not choose custody or household policy/);
  assert.match(html, /family-sharing-grants-outgoing/);
});

test("household exit impact hides stale or unknown overview records until a successful refresh", () => {
  const stale = overview({
    adult_id: "adult-synth-stale",
    compartment_id: "fcomp-stale",
    incoming_grants: [grant({ id: "fgrant-stale-secret" })],
    incoming_invitations: [invitation({ id: "finvite-stale-secret" })],
    devices: [device({ id: "fdevice-stale-secret" })],
  });
  assert.equal(family.familyExitImpactOverviewIsCurrent("ready", true, stale), true,
    "a successfully refreshed ready overview can be labeled current");
  assert.equal(family.familyExitImpactOverviewIsCurrent("ready", false, stale), false,
    "refresh start or a mutation invalidates the prior snapshot");
  assert.equal(family.familyExitImpactOverviewIsCurrent("loading", true, stale), false,
    "a loading view cannot make an older snapshot current");
  assert.equal(family.familyExitImpactOverviewIsCurrent("blocked", true, stale), false,
    "a failed refresh cannot make stale records current");
  assert.equal(family.familyExitImpactOverviewIsCurrent("ready", true, null), false,
    "a missing overview cannot be current");
  for (const action of ["create-item", "invite", "accept:finvite-1", "decline:finvite-1", "cancel:finvite-1", "revoke:fgrant-1", "surrender:fgrant-1", "register-device", "push-device-item", "reconcile-device-sync", "ack-device:fdevice-1", "revoke-device:fdevice-1"]) {
    assert.equal(family.familySharingActionChangesOverview(action), true, `${action} invalidates the current snapshot`);
  }
  for (const action of ["refresh", "review-share-item", "read:fgrant-1", "pull-device:fdevice-1"]) {
    assert.equal(family.familySharingActionChangesOverview(action), false, `${action} is read-only`);
  }
  const staleHtml = renderToStaticMarkup(React.createElement(family.HouseholdExitImpactView, { overview: stale, current: false }));
  const unknownHtml = renderToStaticMarkup(React.createElement(family.HouseholdExitImpactView, { overview: null, current: false }));

  for (const html of [staleHtml, unknownHtml]) {
    assert.match(html, /Current overview is unavailable/);
    assert.match(html, /Previous records are hidden until Refresh succeeds/);
    assert.doesNotMatch(html, /adult-synth-stale|fcomp-stale|fgrant-stale-secret|finvite-stale-secret|fdevice-stale-secret/);
  }
});

test("synthetic device registration binds a label to the authenticated adult instead of accepting a client owner", async () => {
  const calls = [];
  const registered = device({ cursor: 0 });
  const result = await family.registerSyntheticFamilyDevice("Synthetic workstation A", true, async (path, init) => {
    calls.push({ path: String(path), init, body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: family.familyDeviceSyncContractVersion, device: registered }, 201);
  });
  assert.equal(calls[0].path, "/api/v1/family-sharing/v1/devices");
  assert.equal(calls[0].init.method, "POST");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.deepEqual(calls[0].body, {
    contract_version: family.familyDeviceSyncContractVersion,
    label: "Synthetic workstation A",
    confirm_synthetic_only: true,
  });
  assert.equal(result.id, registered.id);
  assert.equal("adult_id" in calls[0].body, false);

  let networkCalls = 0;
  await assert.rejects(family.registerSyntheticFamilyDevice("Workstation A", true, async () => { networkCalls += 1; return jsonResponse({}); }), /synthetic label/);
  await assert.rejects(family.registerSyntheticFamilyDevice("Synthetic workstation A", false, async () => { networkCalls += 1; return jsonResponse({}); }), /synthetic label/);
  assert.equal(networkCalls, 0);
});

test("fresh synthetic device session shows exact capability and verifies revoked sync read denial", async () => {
  const compartmentID = `fcomp_${"a".repeat(32)}`;
  const active = device({ compartment_id: compartmentID, cursor: 2 });
  const revoked = device({ id: `fdevice_${"2".repeat(32)}`, label: "Synthetic workstation B",
    compartment_id: compartmentID, state: "revoked", cursor: 2, revoked_at: "2026-11-06T14:05:00Z" });
  const state = overview({ adult_id: active.adult_id, compartment_id: compartmentID, revision: 7, sync_cursor: 2, devices: [active, revoked] });
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push([String(path), init.method, init.credentials, init.cache]);
    if (String(path).endsWith("/me")) return jsonResponse(state);
    return jsonResponse({ error: "gone" }, 410);
  };
  const recovered = await family.loadFamilySharingOverview(fetcher);
  const denied = await family.verifyRevokedFamilyDeviceReadDenied(revoked, recovered, true, fetcher);
  assert.deepEqual(denied, {
    adultID: revoked.adult_id, compartmentID, deviceID: revoked.id, deviceCursor: 2,
    reviewedRevision: 7, checkedRevision: 7, revokedAt: revoked.revoked_at, httpStatus: 410,
  });
  assert.deepEqual(calls, [
    ["/api/v1/family-sharing/v1/me", "GET", "same-origin", "no-store"],
    ["/api/v1/family-sharing/v1/me", "GET", "same-origin", "no-store"],
    [`/api/v1/family-sharing/v1/devices/${revoked.id}/changes`, "GET", "same-origin", "no-store"],
    ["/api/v1/family-sharing/v1/me", "GET", "same-origin", "no-store"],
  ], "the exact 410 is bracketed by current-state GETs without a write");
  const activeHtml = renderToStaticMarkup(React.createElement(family.FamilyDeviceCapabilityState, {
    device: active, overview: recovered, overviewCurrent: true, busy: false,
  }));
  assert.match(activeHtml, /Sync read capability: active/);
  assert.match(activeHtml, /Pairing: not qualified/);
  assert.doesNotMatch(activeHtml, /Verify current BHG sync denial/);
  const revokedHtml = renderToStaticMarkup(React.createElement(family.FamilyDeviceCapabilityState, {
    device: revoked, overview: recovered, overviewCurrent: true, busy: false,
  }));
  assert.match(revokedHtml, /Sync read capability: revoked/);
  assert.match(revokedHtml, /Verify current BHG sync denial/);
  assert.match(revokedHtml, /Copies already held elsewhere are not erased/);
  const receipt = renderToStaticMarkup(React.createElement(family.FamilyRevokedDeviceDenialReceipt, { denial: denied }));
  assert.match(receipt, /returned 410 after a fresh state read at revision 7/);
  assert.doesNotMatch(activeHtml + revokedHtml + receipt, /SYNTHETIC_PRIVATE_BODY/);
});

test("revoked synthetic device readback fails closed on stale scope or an unexpected batch", async () => {
  const compartmentID = `fcomp_${"a".repeat(32)}`;
  const revoked = device({ compartment_id: compartmentID, state: "revoked", revoked_at: "2026-11-06T14:05:00Z" });
  const current = overview({ adult_id: revoked.adult_id, compartment_id: compartmentID, revision: 7, sync_cursor: 3, devices: [revoked] });
  let calls = 0;
  await assert.rejects(family.verifyRevokedFamilyDeviceReadDenied(revoked, current, false, async () => {
    calls += 1; return jsonResponse(current);
  }), /Refresh the exact revoked synthetic device/);
  await assert.rejects(family.verifyRevokedFamilyDeviceReadDenied(revoked,
    { ...current, adult_id: "adult-synth-other" }, true, async () => { calls += 1; return jsonResponse(current); }),
  /Refresh the exact revoked synthetic device/);
  assert.equal(calls, 0, "stale and cross-adult scope send no request");
  for (const changed of [
    { ...current, compartment_id: `fcomp_${"b".repeat(32)}` },
    { ...current, devices: [{ ...revoked, state: "active" }] },
    { ...current, devices: [{ ...revoked, cursor: 4 }] },
    { ...current, devices: [revoked, revoked] },
    { ...current, revision: 6 },
  ]) {
    await assert.rejects(family.verifyRevokedFamilyDeviceReadDenied(revoked, current, true, async (path) => {
      calls += 1;
      assert.match(String(path), /\/me$/);
      return jsonResponse(changed);
    }), /no longer matches this revoked record/);
  }
  assert.equal(calls, 5, "a changed current record sends no device read");
  let bodyRead = false;
  await assert.rejects(family.verifyRevokedFamilyDeviceReadDenied(revoked, current, true, async (path) => {
    calls += 1;
    if (String(path).endsWith("/me")) return jsonResponse(current);
    return { status: 200, body: { async cancel() {} }, async json() {
      bodyRead = true; return { events: [{ item: { body: "SYNTHETIC_PRIVATE_BODY" } }] };
    } };
  }), /did not deny this exact revoked-device read with 410/);
  assert.equal(bodyRead, false, "an unexpected item batch is never parsed or displayed");
  assert.equal(calls, 7);
  const blockedHtml = renderToStaticMarkup(React.createElement(family.FamilyDeviceCapabilityState, {
    device: revoked, overview: { ...current, device_pairing: "qualified" }, overviewCurrent: true, busy: false,
  }));
  assert.match(blockedHtml, /Sync read capability: unverified/);
  assert.match(blockedHtml, /Pairing: unverified/);
  assert.match(blockedHtml, /disabled=""/);
});

test("synthetic owner-device lifecycle registers, selects, applies exact events, acknowledges, revokes, and denies read", async () => {
  const compartmentID = `fcomp_${"a".repeat(32)}`;
  const deviceID = `fdevice_${"1".repeat(32)}`;
  const eventID = `fdevsync_${"2".repeat(32)}`;
  const savedItem = item({ id: `fitem_${"3".repeat(32)}`, compartment_id: compartmentID,
    title: "SYNTHETIC_DEVICE_ITEM", body: "SYNTHETIC_PRIVATE_BODY_NEVER_IN_RECEIPT" });
  const registered = device({ id: deviceID, compartment_id: compartmentID, cursor: 0 });
  const acknowledged = { ...registered, cursor: 1 };
  const revoked = { ...acknowledged, state: "revoked", revoked_at: "2026-11-06T14:05:00Z" };
  const batch = { contract_version: family.familyDeviceSyncContractVersion, device: registered,
    after_cursor: 0, next_cursor: 1, batch_sha256: "b".repeat(64),
    events: [{ event_id: eventID, adult_id: registered.adult_id, cursor: 1, item: savedItem,
      occurred_at: savedItem.updated_at }] };
  let service = overview({ adult_id: registered.adult_id, compartment_id: compartmentID, revision: 1,
    sync_cursor: 0, devices: [] });
  const calls = [];
  const fetcher = async (path, init) => {
    const url = String(path);
    calls.push([url, init.method]);
    if (url.endsWith("/me")) return jsonResponse(service);
    if (url.endsWith("/devices") && init.method === "POST") {
      const payload = JSON.parse(init.body);
      assert.equal(payload.label, registered.label);
      assert.equal(payload.confirm_synthetic_only, true);
      service = { ...service, revision: 2, devices: [registered] };
      return jsonResponse({ contract_version: family.familyDeviceSyncContractVersion, device: registered }, 201);
    }
    if (url.endsWith(`/${deviceID}/changes`)) {
      return service.devices[0].state === "revoked" ? jsonResponse({ error: "gone" }, 410) : jsonResponse(batch);
    }
    if (url.endsWith(`/${deviceID}/ack`) && init.method === "POST") {
      const payload = JSON.parse(init.body);
      assert.deepEqual([payload.after_cursor, payload.next_cursor, payload.batch_sha256, payload.confirm_exact_batch],
        [0, 1, batch.batch_sha256, true]);
      service = { ...service, revision: 3, devices: [acknowledged] };
      return jsonResponse({ contract_version: family.familyDeviceSyncContractVersion, device: acknowledged, replayed: false,
        receipt: { adult_id: registered.adult_id, compartment_id: compartmentID, device_id: deviceID,
          after_cursor: 0, next_cursor: 1, batch_sha256: batch.batch_sha256,
          acknowledged_at: "2026-11-06T14:04:00Z", no_op: false } });
    }
    if (url.endsWith(`/${deviceID}/revoke`) && init.method === "POST") {
      assert.equal(JSON.parse(init.body).confirm_exact_device, true);
      service = { ...service, revision: 4, devices: [revoked] };
      return jsonResponse({ contract_version: family.familyDeviceSyncContractVersion, device: revoked });
    }
    assert.fail(`unexpected synthetic device route: ${init.method} ${url}`);
  };
  const created = await family.registerSyntheticFamilyDevice(registered.label, true, fetcher);
  const selected = await family.loadFamilySharingOverview(fetcher);
  assert.equal(selected.devices[0].id, created.id);
  assert.match(renderToStaticMarkup(React.createElement(family.FamilyDeviceLifecycleState, {
    device: created, selected: true,
  })), /Selected for the next reviewed sync write/);

  service = { ...service, revision: 3, sync_cursor: 1 };
  const pending = await family.loadSyntheticFamilyDeviceChanges(created, fetcher);
  assert.equal(family.familyDevicePendingBatchMatches(created, pending, service.sync_cursor), true);
  assert.equal(family.familyDevicePendingBatchMatches(created, pending, 2), false, "a newer service cursor stales the old batch");
  assert.equal(family.familyDevicePendingBatchMatches({ ...created, adult_id: "adult-synth-other" }, pending), false);
  const pendingHtml = renderToStaticMarkup(React.createElement(family.FamilyDeviceLifecycleState, {
    device: created, selected: true, pendingBatch: pending,
  }));
  assert.match(pendingHtml, /Pending reviewed batch: 1 exact event ID/);
  assert.match(pendingHtml, /cursor 0 → 1/);
  const sessionValues = new Map();
  const storage = {
    getItem(key) { return sessionValues.has(key) ? sessionValues.get(key) : null; },
    setItem(key, value) { sessionValues.set(key, String(value)); },
    removeItem(key) { sessionValues.delete(key); },
  };
  let localItems = {};
  const ack = await family.applyReviewedFamilyDeviceBatchAndAcknowledge(localItems, created, pending, true,
    (applied) => { localItems = applied; }, fetcher, storage);
  assert.equal(localItems[savedItem.id].body, savedItem.body, "the reviewed event applies only to this synthetic browser-session map");
  const applied = family.familyDeviceAppliedBatchReceipt(created, pending, ack);
  assert.deepEqual(applied.eventIDs, [eventID]);
  assert.throws(() => family.familyDeviceAppliedBatchReceipt(created, pending, {
    ...ack, receipt: { ...ack.receipt, batch_sha256: "c".repeat(64) },
  }), /did not match the exact applied event IDs/);
  const appliedHtml = renderToStaticMarkup(React.createElement(family.FamilyDeviceLifecycleState, {
    device: acknowledged, selected: true, applied,
  }));
  assert.match(appliedHtml, /Applied locally and acknowledged by BHG/);
  assert.match(appliedHtml, new RegExp(eventID));
  assert.match(appliedHtml, new RegExp(batch.batch_sha256));
  assert.doesNotMatch(appliedHtml, /SYNTHETIC_PRIVATE_BODY_NEVER_IN_RECEIPT|Pending reviewed batch/);

  const ended = await family.revokeSyntheticFamilyDevice(acknowledged, true, fetcher);
  await assert.rejects(family.revokeSyntheticFamilyDevice(acknowledged, true, async () => jsonResponse({
    contract_version: family.familyDeviceSyncContractVersion,
    device: { ...revoked, compartment_id: `fcomp_${"b".repeat(32)}` },
  })), /exact revoked synthetic device record/);
  const siblingDeviceID = `fdevice_${"4".repeat(32)}`;
  const siblingMap = { [savedItem.id]: savedItem };
  const cleared = family.clearRevokedFamilyDeviceBrowserSession(ended,
    { [deviceID]: pending, [siblingDeviceID]: pending },
    { [deviceID]: localItems, [siblingDeviceID]: siblingMap });
  assert.equal(cleared.pendingBatches[deviceID], undefined);
  assert.equal(cleared.localItems[deviceID], undefined);
  assert.equal(cleared.pendingBatches[siblingDeviceID], pending, "a sibling device's pending state survives");
  assert.equal(cleared.localItems[siblingDeviceID], siblingMap, "a sibling device's synthetic map survives");
  const recovered = await family.loadFamilySharingOverview(fetcher);
  const denial = await family.verifyRevokedFamilyDeviceReadDenied(ended, recovered, true, fetcher);
  assert.equal(denial.httpStatus, 410);
  assert.throws(() => family.clearRevokedFamilyDeviceBrowserSession(acknowledged, {}, {}),
    /exact revoked synthetic device receipt/);
  const endedHtml = renderToStaticMarkup(React.createElement(family.FamilyDeviceLifecycleState, {
    device: ended, selected: false, applied,
  }));
  assert.match(endedHtml, /Record lifecycle: revoked/);
  assert.match(endedHtml, /Applied locally and acknowledged by BHG/);
  assert.match(endedHtml, /copies held elsewhere are not erased/);
  assert.doesNotMatch(endedHtml, /SYNTHETIC_PRIVATE_BODY_NEVER_IN_RECEIPT|Pending reviewed batch/);
  await assert.rejects(family.loadSyntheticFamilyDeviceChanges(ended, async () => assert.fail("revoked record must not pull a batch")),
    /no longer active/);
  assert.deepEqual(calls.map(([url, method]) => [url.replace(deviceID, "DEVICE"), method]), [
    ["/api/v1/family-sharing/v1/devices", "POST"],
    ["/api/v1/family-sharing/v1/me", "GET"],
    ["/api/v1/family-sharing/v1/devices/DEVICE/changes", "GET"],
    ["/api/v1/family-sharing/v1/devices/DEVICE/ack", "POST"],
    ["/api/v1/family-sharing/v1/devices/DEVICE/revoke", "POST"],
    ["/api/v1/family-sharing/v1/me", "GET"],
    ["/api/v1/family-sharing/v1/me", "GET"],
    ["/api/v1/family-sharing/v1/devices/DEVICE/changes", "GET"],
    ["/api/v1/family-sharing/v1/me", "GET"],
  ]);
});

test("device sync pushes one version with idempotency, pulls metadata-scoped events, and acknowledges the reviewed cursor", async () => {
  const calls = [];
  const active = device();
  const syncItemID = `fitem_${"1".repeat(32)}`;
  const updated = item({ id: syncItemID, title: "SYNTHETIC_TITLE_V2", body: "Synthetic v2 body", version: 2, compartment_id: active.compartment_id });
  const result = await family.pushSyntheticFamilyItemVersion(active, `fsyncop_${"2".repeat(32)}`, syncItemID, 1, updated.title, updated.body, true, async (path, init) => {
    calls.push({ path: String(path), init, body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: family.familyDeviceSyncContractVersion, item: updated, cursor: 4, replayed: true });
  });
  assert.equal(calls[0].path, `/api/v1/family-sharing/v1/devices/${active.id}/sync`);
  assert.equal(calls[0].body.operation_id, `fsyncop_${"2".repeat(32)}`);
  assert.equal(calls[0].body.base_version, 1);
  assert.equal(calls[0].body.item_id, syncItemID);
  assert.equal(calls[0].body.confirm_synthetic_only, true);
  assert.equal(result.replayed, true);

  const batch = {
    contract_version: family.familyDeviceSyncContractVersion,
    device: active,
    after_cursor: 3,
    next_cursor: 4,
    batch_sha256: "c".repeat(64),
    events: [{ event_id: "fdevsync_" + "2".repeat(32), adult_id: active.adult_id, device_id: "fdevice_00000000000000000000000000000002", operation_id: "fsyncop_" + "3".repeat(32), cursor: 4, item: updated, occurred_at: updated.updated_at }],
  };
  const pulled = await family.loadSyntheticFamilyDeviceChanges(active, async (path, init) => {
    calls.push({ path: String(path), init });
    return jsonResponse(batch);
  });
  assert.equal(calls[1].path, `/api/v1/family-sharing/v1/devices/${active.id}/changes`);
  assert.equal(calls[1].init.method, "GET");
  assert.equal(calls[1].init.cache, "no-store");
  assert.equal(pulled.events[0].item.body, "Synthetic v2 body");

  const acked = device({ cursor: 4 });
  const ackReceipt = {
    adult_id: active.adult_id,
    device_id: active.id,
    compartment_id: active.compartment_id,
    after_cursor: batch.after_cursor,
    next_cursor: batch.next_cursor,
    batch_sha256: batch.batch_sha256,
    acknowledged_at: "2026-11-06T14:00:00Z",
    no_op: false,
  };
  const ack = await family.acknowledgeSyntheticFamilyDeviceChanges(active, batch, true, async (path, init) => {
    calls.push({ path: String(path), init, body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: family.familyDeviceSyncContractVersion, device: acked, receipt: ackReceipt, replayed: false });
  });
  assert.equal(calls[2].path, `/api/v1/family-sharing/v1/devices/${active.id}/ack`);
  assert.deepEqual(calls[2].body, {
    contract_version: family.familyDeviceSyncContractVersion,
    after_cursor: batch.after_cursor,
    next_cursor: batch.next_cursor,
    batch_sha256: batch.batch_sha256,
    confirm_exact_batch: true,
  });
  assert.equal(ack.device.cursor, 4);
  assert.deepEqual(ack.receipt, ackReceipt);
});

test("device sync rejects cross-adult batches, stale contract results, unconfirmed acknowledgements, and revoked records", async () => {
  const active = device();
  const badBatch = {
    contract_version: family.familyDeviceSyncContractVersion,
    device: active,
    after_cursor: active.cursor,
    next_cursor: 4,
    batch_sha256: "d".repeat(64),
    events: [{ event_id: "fdevsync_" + "4".repeat(32), adult_id: "adult-synth-b", cursor: 4, item: item({ compartment_id: "fcomp-b" }), occurred_at: "2026-11-04T15:00:00Z" }],
  };
  await assert.rejects(family.loadSyntheticFamilyDeviceChanges(active, async () => jsonResponse(badBatch)), /outside this adult/);
  const skippedCursorBatch = { ...badBatch, events: [], next_cursor: 4 };
  await assert.rejects(family.loadSyntheticFamilyDeviceChanges(active, async () => jsonResponse(skippedCursorBatch)), /incomplete sync cursor range/);
  await assert.rejects(family.pushSyntheticFamilyItemVersion(active, "replayed", "fitem-001", 1, "title", "body", true, async () => jsonResponse({})), /reviewed base version/);
  await assert.rejects(family.acknowledgeSyntheticFamilyDeviceChanges(active, badBatch, false, async () => jsonResponse({})), /Review the exact synthetic batch/);

  const revoked = device({ state: "revoked", revoked_at: "2026-11-04T15:05:00Z" });
  let networkCalls = 0;
  await assert.rejects(family.loadSyntheticFamilyDeviceChanges(revoked, async () => { networkCalls += 1; return jsonResponse({}); }), /no longer active/);
  await assert.rejects(family.revokeSyntheticFamilyDevice(revoked, true, async () => { networkCalls += 1; return jsonResponse({}); }), /exact synthetic device/);
  assert.equal(networkCalls, 0);

  const calls = [];
  const receipt = await family.revokeSyntheticFamilyDevice(active, true, async (path, init) => {
    calls.push({ path: String(path), init, body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: family.familyDeviceSyncContractVersion, device: { ...active, state: "revoked", revoked_at: "2026-11-04T15:05:00Z" } });
  });
  assert.equal(calls[0].path, `/api/v1/family-sharing/v1/devices/${active.id}/revoke`);
  assert.equal(calls[0].body.confirm_exact_device, true);
  assert.equal(receipt.state, "revoked");
});

test("ordinary batch acknowledgement retains its exact recovery reference and blocks a second device until receipt recovery", async () => {
  const storageValues = new Map();
  const storage = {
    getItem(key) { return storageValues.has(key) ? storageValues.get(key) : null; },
    setItem(key, value) { storageValues.set(key, String(value)); },
    removeItem(key) { storageValues.delete(key); },
  };
  const adultID = "adult-synth-normal-ack";
  const compartmentID = `fcomp_${"a".repeat(32)}`;
  const makeDevice = (suffix, cursor = 0) => device({
    id: `fdevice_${suffix.repeat(32)}`,
    adult_id: adultID,
    compartment_id: compartmentID,
    label: `Synthetic device ${suffix}`,
    cursor,
  });
  const deviceA = makeDevice("1");
  const deviceB = makeDevice("2");
  const makeBatch = (selectedDevice, eventSuffix, operationSuffix, batchDigest) => {
    const body = `SYNTHETIC_PRIVATE_BODY_${eventSuffix}`;
    const currentItem = item({
      id: `fitem_${eventSuffix.repeat(32)}`,
      compartment_id: compartmentID,
      title: `SYNTHETIC_PRIVATE_TITLE_${eventSuffix}`,
      body,
      content_sha256: eventSuffix.repeat(64),
      version: 2,
    });
    return {
      contract_version: family.familyDeviceSyncContractVersion,
      device: selectedDevice,
      after_cursor: selectedDevice.cursor,
      next_cursor: selectedDevice.cursor + 1,
      batch_sha256: batchDigest.repeat(64),
      events: [{
        event_id: `fdevsync_${eventSuffix.repeat(32)}`,
        adult_id: adultID,
        device_id: selectedDevice.id,
        operation_id: `fsyncop_${operationSuffix.repeat(32)}`,
        cursor: selectedDevice.cursor + 1,
        item: currentItem,
        occurred_at: currentItem.updated_at,
      }],
    };
  };
  const batchA = makeBatch(deviceA, "3", "4", "5");
  const batchB = makeBatch(deviceB, "6", "7", "8");
  const receiptFor = (selectedDevice, selectedBatch) => ({
    adult_id: adultID,
    device_id: selectedDevice.id,
    compartment_id: compartmentID,
    after_cursor: selectedBatch.after_cursor,
    next_cursor: selectedBatch.next_cursor,
    batch_sha256: selectedBatch.batch_sha256,
    acknowledged_at: "2026-11-06T16:00:00Z",
    no_op: false,
  });
  let currentOverview = overview({
    adult_id: adultID,
    compartment_id: compartmentID,
    revision: 7,
    sync_cursor: 1,
    devices: [deviceA, deviceB],
  });
  let prematureRequests = 0;
  await assert.rejects(
    family.acknowledgeReviewedSyntheticFamilyDeviceChanges(deviceA, batchA, false, async () => {
      prematureRequests += 1;
      return jsonResponse({});
    }, storage),
    /Review the exact synthetic batch/,
  );
  assert.equal(prematureRequests, 0, "unchecked exact-batch acknowledgement sends no request");
  assert.equal(ackRecovery.readFamilyDeviceSyncAckIntent(storage).intent, null,
    "unchecked acknowledgement does not create a replay-capable session reference");
  let lostRequestCount = 0;
  let intentObservedBeforePost = null;
  const lostResponse = await assert.rejects(
    family.acknowledgeReviewedSyntheticFamilyDeviceChanges(deviceA, batchA, true, async () => {
      lostRequestCount += 1;
      intentObservedBeforePost = ackRecovery.readFamilyDeviceSyncAckIntent(storage).intent;
      currentOverview = overview({
        adult_id: adultID,
        compartment_id: compartmentID,
        revision: 8,
        sync_cursor: 1,
        devices: [makeDevice("1", 1), deviceB],
      });
      throw new Error("synthetic response lost after server commit");
    }, storage),
    (error) => error.status === 0 && /may have reached BHG/.test(error.message),
  );
  assert.equal(lostResponse, undefined, "the uncertain write returns no success result");
  assert.equal(lostRequestCount, 1);
  assert.equal(intentObservedBeforePost.device_id, deviceA.id, "the exact A batch reference is saved before POST");
  assert.equal(intentObservedBeforePost.batch_sha256, batchA.batch_sha256);
  assert.equal(intentObservedBeforePost.events[0].item_id, batchA.events[0].item.id);
  const savedText = storageValues.get("bhg.family-device-sync.ack-recovery.v1");
  assert.doesNotMatch(savedText, /SYNTHETIC_PRIVATE_(?:TITLE|BODY)_/);

  let deviceBRequests = 0;
  await assert.rejects(
    family.acknowledgeReviewedSyntheticFamilyDeviceChanges(deviceB, batchB, true, async () => {
      deviceBRequests += 1;
      return jsonResponse({});
    }, storage),
    (error) => error.status === 409 && /Recover its receipt before acknowledging a different device batch/.test(error.message),
  );
  assert.equal(deviceBRequests, 0, "device B cannot overwrite A's unresolved replay binding or send a request");
  assert.equal(ackRecovery.readFamilyDeviceSyncAckIntent(storage).intent.device_id, deviceA.id);

  let recoveryRequests = 0;
  let recoveryReceiptReads = 0;
  const exactClient = {
    async readCurrentOverview() { return currentOverview; },
    async readChanges(selectedDevice) { return { ...batchA, device: selectedDevice }; },
    async readExactReceipt(selectedDevice, intent) {
      recoveryReceiptReads += 1;
      return {
        contract_version: family.familyDeviceSyncContractVersion,
        device: { ...selectedDevice, cursor: intent.next_cursor },
        receipt: receiptFor(deviceA, batchA),
        replayed: true,
      };
    },
    async acknowledgeExact() {
      recoveryRequests += 1;
      throw new Error("replay recovery must not send a second acknowledgement");
    },
  };
  const intent = ackRecovery.readFamilyDeviceSyncAckIntent(storage).intent;
  const review = await ackRecovery.inspectFamilyDeviceSyncAckAfterReload(intent, exactClient);
  assert.equal(review.state, "replay_ready", "the committed cursor requires explicit exact-receipt recovery");
  const recovered = await ackRecovery.confirmFamilyDeviceSyncAckRecovery(intent, review, true, exactClient, storage);
  assert.equal(recovered.state, "receipt_recovered");
  assert.equal(recovered.replayed, true);
  assert.equal(recoveryRequests, 0, "the recovered receipt is read without repeating the acknowledgement POST");
  assert.equal(recoveryReceiptReads, 1, "the exact committed receipt is retrieved once through the read-only capability");
  assert.equal(ackRecovery.readFamilyDeviceSyncAckIntent(storage).intent, null, "only the verified exact receipt clears A's reference");

  const ackB = await family.acknowledgeReviewedSyntheticFamilyDeviceChanges(deviceB, batchB, true, async (path, init) => {
    assert.equal(String(path), `/api/v1/family-sharing/v1/devices/${deviceB.id}/ack`);
    assert.equal(JSON.parse(init.body).batch_sha256, batchB.batch_sha256);
    assert.equal(ackRecovery.readFamilyDeviceSyncAckIntent(storage).intent.device_id, deviceB.id,
      "device B's own redacted intent is stored before its request");
    return jsonResponse({
      contract_version: family.familyDeviceSyncContractVersion,
      device: { ...deviceB, cursor: batchB.next_cursor },
      receipt: receiptFor(deviceB, batchB),
      replayed: false,
    });
  }, storage);
  assert.equal(ackB.receipt.device_id, deviceB.id);
  assert.equal(ackRecovery.readFamilyDeviceSyncAckIntent(storage).intent, null);
});

test("normal batch acknowledgement keeps its recovery reference when device revocation wins after review", async () => {
  const values = new Map();
  const storage = {
    getItem(key) { return values.has(key) ? values.get(key) : null; },
    setItem(key, value) { values.set(key, String(value)); },
    removeItem(key) { values.delete(key); },
  };
  const adultID = "adult-synth-revoke-ack";
  const compartmentID = `fcomp_${"c".repeat(32)}`;
  const selectedDevice = device({
    id: `fdevice_${"d".repeat(32)}`,
    adult_id: adultID,
    compartment_id: compartmentID,
    label: "Synthetic revocation device",
    cursor: 0,
  });
  const currentItem = item({
    id: `fitem_${"e".repeat(32)}`,
    compartment_id: compartmentID,
    title: "SYNTHETIC_PRIVATE_TITLE_REVOKE",
    body: "SYNTHETIC_PRIVATE_BODY_REVOKE",
    content_sha256: "f".repeat(64),
    version: 1,
  });
  const reviewedBatch = {
    contract_version: family.familyDeviceSyncContractVersion,
    device: selectedDevice,
    after_cursor: 0,
    next_cursor: 1,
    batch_sha256: "9".repeat(64),
    events: [{
      event_id: `fdevsync_${"a".repeat(32)}`,
      adult_id: adultID,
      device_id: selectedDevice.id,
      operation_id: `fsyncop_${"b".repeat(32)}`,
      cursor: 1,
      item: currentItem,
      occurred_at: currentItem.updated_at,
    }],
  };
  let currentOverview = overview({
    adult_id: adultID,
    compartment_id: compartmentID,
    revision: 4,
    sync_cursor: 1,
    devices: [selectedDevice],
  });
  await assert.rejects(
    family.acknowledgeReviewedSyntheticFamilyDeviceChanges(selectedDevice, reviewedBatch, true, async () => {
      throw new Error("synthetic acknowledgement response lost");
    }, storage),
    (error) => error.status === 0,
  );
  const intent = ackRecovery.readFamilyDeviceSyncAckIntent(storage).intent;
  assert.equal(intent.device_id, selectedDevice.id);
  const client = {
    async readCurrentOverview() { return currentOverview; },
    async readChanges(deviceAfterRead) { return { ...reviewedBatch, device: deviceAfterRead }; },
    async acknowledgeExact() {
      assert.fail("revoked device must not reach the acknowledgement endpoint");
    },
  };
  const review = await ackRecovery.inspectFamilyDeviceSyncAckAfterReload(intent, client);
  assert.equal(review.state, "replay_ready", "a lost response can only recover by exact receipt GET, even with an unchanged cursor");
  currentOverview = overview({
    adult_id: adultID,
    compartment_id: compartmentID,
    revision: 5,
    sync_cursor: 1,
    devices: [{ ...selectedDevice, state: "revoked", revoked_at: "2026-11-06T16:01:00Z" }],
  });
  const blocked = await ackRecovery.confirmFamilyDeviceSyncAckRecovery(intent, review, true, client, storage);
  assert.equal(blocked.state, "blocked");
  assert.equal(ackRecovery.readFamilyDeviceSyncAckIntent(storage).intent.device_id, selectedDevice.id,
    "revocation preserves the exact reference for denied readback; it does not erase uncertainty");
  assert.equal(ackRecovery.discardFamilyDeviceSyncAckIntent(storage, intent, false), false,
    "clearing a blocked replay requires a separate explicit decision");
  assert.equal(ackRecovery.readFamilyDeviceSyncAckIntent(storage).intent.device_id, selectedDevice.id);
  assert.equal(ackRecovery.discardFamilyDeviceSyncAckIntent(storage, intent, true), true,
    "explicit discard removes only the local reference after the owner accepts the unknown outcome");
  assert.equal(ackRecovery.readFamilyDeviceSyncAckIntent(storage).intent, null);
});

test("sync replay guard requires a missing receipt, fresh confirmation, and exact active adult/device/item compartment", () => {
  const active = device();
  const summary = item({ compartment_id: active.compartment_id });
  const operation = {
    adultID: active.adult_id,
    deviceID: active.id,
    compartmentID: active.compartment_id,
    itemID: summary.id,
  };
  assert.equal(family.shouldReplayFamilyDeviceSyncOperation(null, operation, active.adult_id, active, summary, true), true);
  assert.equal(family.shouldReplayFamilyDeviceSyncOperation({}, operation, active.adult_id, active, summary, true), false, "a committed receipt must stop a duplicate POST");
  assert.equal(family.shouldReplayFamilyDeviceSyncOperation(null, operation, active.adult_id, active, summary, false), false, "replay requires a new explicit confirmation");
  assert.equal(family.shouldReplayFamilyDeviceSyncOperation(null, operation, "adult-synth-other", active, summary, true), false);
  assert.equal(family.shouldReplayFamilyDeviceSyncOperation(null, operation, active.adult_id, device({ state: "revoked" }), summary, true), false);
  assert.equal(family.shouldReplayFamilyDeviceSyncOperation(null, operation, active.adult_id, active, item({ compartment_id: "fcomp-other" }), true), false);
  assert.equal(family.shouldReplayFamilyDeviceSyncOperation(null, operation, active.adult_id, active, item({ id: "fitem-other" }), true), false);
});

test("reload retry requires the reviewed service checkpoint, device, compartment, and item to remain exact", () => {
  const active = device();
  const operation = {
    adultID: active.adult_id,
    deviceID: active.id,
    compartmentID: active.compartment_id,
    operationID: `fsyncop_${"7".repeat(32)}`,
    itemID: `fitem_${"8".repeat(32)}`,
    baseVersion: 1,
    title: "SYNTHETIC_TITLE",
    body: "SYNTHETIC_BODY",
    draftAvailable: true,
  };
  const currentItem = item({ id: operation.itemID, compartment_id: active.compartment_id, version: 1, content_sha256: "c".repeat(64) });
  const current = overview({
    adult_id: active.adult_id,
    compartment_id: active.compartment_id,
    revision: 8,
    sync_cursor: 12,
    items: [currentItem],
    devices: [active],
  });
  const reviewed = {
    state: "needs_review",
    receipt_status: "not_found",
    operation_id: operation.operationID,
    service_revision: current.revision,
    sync_cursor: current.sync_cursor,
    current_adult_id: current.adult_id,
    owner_compartment_id: current.compartment_id,
    device_id: active.id,
    device_state: "active",
    device_compartment_id: active.compartment_id,
    device_cursor: active.cursor,
    item_id: currentItem.id,
    item_compartment_id: currentItem.compartment_id,
    item_version: currentItem.version,
    item_content_sha256: currentItem.content_sha256,
    current_scope_matches: true,
    replay_scope_matches: true,
    request_dispatched: false,
    receipt: null,
    blockers: [],
  };
  assert.equal(family.familyDeviceSyncRecoveryScopeStillMatches(reviewed, operation, current), true);
  assert.equal(family.familyDeviceSyncRecoveryScopeStillMatches(reviewed, operation, overview({ ...current, revision: 9 })), false, "new service revision requires a fresh review");
  assert.equal(family.familyDeviceSyncRecoveryScopeStillMatches(reviewed, operation, overview({ ...current, sync_cursor: 13 })), false, "new sync cursor requires a fresh review");
  assert.equal(family.familyDeviceSyncRecoveryScopeStillMatches(reviewed, operation, overview({ ...current, items: [item({ ...currentItem, content_sha256: "d".repeat(64) })] })), false, "changed item digest blocks same-operation retry");
  assert.equal(family.familyDeviceSyncRecoveryScopeStillMatches(reviewed, operation, overview({ ...current, devices: [device({ ...active, state: "revoked" })] })), false, "revoked device blocks retry");
  assert.equal(family.familyDeviceSyncRecoveryScopeStillMatches({ ...reviewed, state: "blocked", blockers: ["scope changed"] }, operation, current), false);
});

test("device sync surfaces a stale-base conflict once without retrying or changing the request", async () => {
  const active = device();
  const syncItemID = `fitem_${"4".repeat(32)}`;
  const calls = [];
  await assert.rejects(
    family.pushSyntheticFamilyItemVersion(active, `fsyncop_${"5".repeat(32)}`, syncItemID, 3, "Pending local title", "Pending local wording", true, async (path, init) => {
      calls.push({ path: String(path), init, body: JSON.parse(init.body) });
      return jsonResponse({ error: "stale base" }, 409);
    }),
    (error) => error.status === 409,
  );
  assert.equal(calls.length, 1, "the client must never retry an owner-reviewed offline replacement automatically");
  assert.equal(calls[0].path, `/api/v1/family-sharing/v1/devices/${active.id}/sync`);
  assert.equal(calls[0].body.item_id, syncItemID);
  assert.equal(calls[0].body.base_version, 3);
  assert.equal(calls[0].body.title, "Pending local title");
  assert.equal(calls[0].body.body, "Pending local wording");
});

test("an owner-confirmed sync replay uses the same operation ID and exact payload after a lost response", async () => {
  const active = device({ compartment_id: `fcomp_${"a".repeat(32)}` });
  const operationID = `fsyncop_${"6".repeat(32)}`;
  const syncItemID = `fitem_${"7".repeat(32)}`;
  const title = "Exact replay title";
  const body = "Exact replay wording";
  const updated = item({
    id: syncItemID,
    compartment_id: active.compartment_id,
    title,
    body,
    content_sha256: await contentDigest(title, body),
    version: 2,
  });
  const calls = [];
  await assert.rejects(family.pushSyntheticFamilyItemVersion(active, operationID, syncItemID, 1, title, body, true, async (path, init) => {
    calls.push({ path: String(path), body: JSON.parse(init.body) });
    throw new Error("response lost after request may have reached the service");
  }), (error) => error.status === 0 && /may have reached BHG/.test(error.message));

  const values = new Map();
  const storage = {
    getItem(key) { return values.get(key) ?? null; },
    setItem(key, value) { values.set(key, value); },
    removeItem(key) { values.delete(key); },
  };
  assert.equal(family.rememberFamilyDeviceSyncOperation(storage, {
    adultID: active.adult_id,
    deviceID: active.id,
    compartmentID: active.compartment_id,
    operationID,
    itemID: syncItemID,
    baseVersion: 1,
    title,
    body,
  }), true);
  const restored = family.readRememberedFamilyDeviceSyncOperation(storage, active.adult_id);
  assert.equal(restored.draftAvailable, true);
  assert.equal(restored.title, title);
  assert.equal(restored.body, body);

  let receiptLookupCalls = 0;
  await assert.rejects(family.readSyntheticFamilyDeviceSyncReceipt(active, restored.operationID, restored.itemID, restored.baseVersion, async (path, init) => {
    receiptLookupCalls += 1;
    assert.equal(init.method, "GET");
    assert.equal(init.body, undefined);
    assert.match(String(path), new RegExp(`/operations/${operationID}$`));
    return jsonResponse({ error: "not found" }, 404);
  }), (error) => error.status === 404);
  assert.equal(receiptLookupCalls, 1, "status is checked before replay and the lookup sends no content");

  const reconciled = await family.pushSyntheticFamilyItemVersion(active, restored.operationID, restored.itemID, restored.baseVersion, restored.title, restored.body, true, async (path, init) => {
    calls.push({ path: String(path), body: JSON.parse(init.body) });
    return jsonResponse({ contract_version: family.familyDeviceSyncContractVersion, item: updated, cursor: 8, replayed: true });
  });
  assert.equal(calls.length, 2);
  assert.deepEqual(calls[1], calls[0]);
  assert.equal(reconciled.replayed, true);
  assert.equal(reconciled.item.version, 2);
});

test("uncertain sync panel names its exact retained request and requires a deliberate replay click", () => {
  const submission = {
    operationID: `fsyncop_${"8".repeat(32)}`,
    deviceID: `fdevice_${"9".repeat(32)}`,
    compartmentID: `fcomp_${"a".repeat(32)}`,
    itemID: `fitem_${"b".repeat(32)}`,
    baseVersion: 3,
    title: "SYNTHETIC_RETAINED_TITLE",
    body: "SYNTHETIC_RETAINED_BODY",
  };
  const unconfirmed = renderToStaticMarkup(React.createElement(family.FamilyDeviceSyncUnknownOutcome, {
    submission,
    confirmed: false,
    disabled: false,
    onConfirm() {},
    onReplay() {},
  }));
  assert.match(unconfirmed, /request may have reached BHG/);
  assert.match(unconfirmed, /will not send or retry it automatically/);
  assert.match(unconfirmed, new RegExp(submission.operationID));
  assert.match(unconfirmed, /SYNTHETIC_RETAINED_TITLE/);
  assert.match(unconfirmed, /SYNTHETIC_RETAINED_BODY/);
  assert.match(unconfirmed, /<button type="button" disabled="">Reconcile this exact operation<\/button>/);

  const confirmed = renderToStaticMarkup(React.createElement(family.FamilyDeviceSyncUnknownOutcome, {
    submission,
    confirmed: true,
    disabled: false,
    onConfirm() {},
    onReplay() {},
  }));
  assert.match(confirmed, /<button type="button">Reconcile this exact operation<\/button>/);
});

test("reload recovery preserves the confirmed synthetic draft, validates its scope, and clears stale or malformed state", () => {
  const values = new Map();
  const storage = {
    getItem(key) { return values.get(key) ?? null; },
    setItem(key, value) { values.set(key, value); },
    removeItem(key) { values.delete(key); },
  };
  const operation = {
    adultID: "adult-synth-b",
    deviceID: `fdevice_${"1".repeat(32)}`,
    compartmentID: `fcomp_${"a".repeat(32)}`,
    operationID: `fsyncop_${"2".repeat(32)}`,
    itemID: `fitem_${"3".repeat(32)}`,
    baseVersion: 4,
    title: "SYNTHETIC_RECOVERY_TITLE",
    body: "Synthetic recovery wording retained in this tab only.",
  };
  assert.equal(family.rememberFamilyDeviceSyncOperation(storage, operation), true);
  const serialized = values.get("bhg.family-device-sync.operation.v2");
  assert.deepEqual(Object.keys(JSON.parse(serialized)).sort(), ["adult_id", "base_version", "body", "compartment_id", "device_id", "item_id", "operation_id", "title", "version"]);
  assert.match(serialized, /SYNTHETIC_RECOVERY_TITLE/);
  assert.match(serialized, /Synthetic recovery wording retained in this tab only/);
  assert.deepEqual(family.readRememberedFamilyDeviceSyncOperation(storage, "adult-synth-b"), {
    adultID: "adult-synth-b",
    deviceID: operation.deviceID,
    compartmentID: operation.compartmentID,
    operationID: operation.operationID,
    itemID: operation.itemID,
    baseVersion: 4,
    title: operation.title,
    body: operation.body,
    draftAvailable: true,
  });
  assert.equal(family.readRememberedFamilyDeviceSyncOperation(storage, "adult-synth-other"), null);
  assert.equal(values.has("bhg.family-device-sync.operation.v2"), false, "a different adult session must clear the old recovery record");

  values.set("bhg.family-device-sync.operation.v2", "{invalid");
  assert.equal(family.readRememberedFamilyDeviceSyncOperation(storage, "adult-synth-b"), null);
  assert.equal(values.has("bhg.family-device-sync.operation.v2"), false, "malformed browser state must be discarded");
  values.set("bhg.family-device-sync.operation.v2", JSON.stringify({
    version: 2,
    adult_id: "adult-synth-b",
    device_id: operation.deviceID,
    compartment_id: operation.compartmentID,
    operation_id: operation.operationID,
    item_id: operation.itemID,
    base_version: 4,
    title: "x".repeat(121),
    body: "Synthetic wording",
  }));
  assert.equal(family.readRememberedFamilyDeviceSyncOperation(storage, "adult-synth-b"), null);
  assert.equal(values.has("bhg.family-device-sync.operation.v2"), false, "oversized browser draft must be discarded");

  values.set("bhg.family-device-sync.operation.v1", JSON.stringify({
    version: 1,
    adult_id: "adult-synth-b",
    device_id: operation.deviceID,
    operation_id: operation.operationID,
    item_id: operation.itemID,
    base_version: 4,
  }));
  const legacy = family.readRememberedFamilyDeviceSyncOperation(storage, "adult-synth-b");
  assert.equal(legacy.draftAvailable, false, "older opaque records remain status-checkable without pretending text was retained");
  assert.equal(legacy.compartmentID, "");
  assert.equal(legacy.title, "");
  assert.equal(family.rememberFamilyDeviceSyncOperation(undefined, operation), false);
  family.clearRememberedFamilyDeviceSyncOperation(storage);
  assert.equal(values.size, 0);
});

test("reload recovery reads a no-store receipt for the exact owner device operation without sending content", async () => {
  const active = device();
  const operationID = `fsyncop_${"4".repeat(32)}`;
  const syncItemID = `fitem_${"5".repeat(32)}`;
  const receipt = {
    contract_version: family.familyDeviceSyncContractVersion,
    operation_id: operationID,
    device_id: active.id,
    item_id: syncItemID,
    base_version: 1,
    item_version: 2,
    cursor: 7,
    content_sha256: "a".repeat(64),
    committed_at: "2026-11-04T15:00:00Z",
  };
  const calls = [];
  const got = await family.readSyntheticFamilyDeviceSyncReceipt(active, operationID, syncItemID, 1, async (path, init) => {
    calls.push({ path: String(path), init });
    return jsonResponse({ contract_version: family.familyDeviceSyncContractVersion, receipt });
  });
  assert.deepEqual(got, receipt);
  assert.equal(calls[0].path, `/api/v1/family-sharing/v1/devices/${active.id}/operations/${operationID}`);
  assert.equal(calls[0].init.method, "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(calls[0].init.body, undefined);

  await assert.rejects(family.readSyntheticFamilyDeviceSyncReceipt(active, operationID, syncItemID, 2, async () => jsonResponse({
    contract_version: family.familyDeviceSyncContractVersion,
    receipt,
  })), /outside the exact operation/);
});

test("reload recovery prompt and redacted receipt do not render remembered or receipt content", () => {
  const operation = {
    adultID: "adult-synth-b",
    deviceID: `fdevice_${"6".repeat(32)}`,
    compartmentID: `fcomp_${"a".repeat(32)}`,
    operationID: `fsyncop_${"7".repeat(32)}`,
    itemID: `fitem_${"8".repeat(32)}`,
    baseVersion: 3,
    title: "SECRET_RELOAD_TITLE",
    body: "SECRET_RELOAD_BODY",
    draftAvailable: true,
  };
  const prompt = renderToStaticMarkup(React.createElement(family.FamilyDeviceSyncRecoveryPrompt, {
    operation,
    disabled: false,
    onCheck() {},
  }));
  assert.match(prompt, /No write was retried/);
  assert.match(prompt, /retained the exact synthetic draft and scope in session storage/);
  assert.match(prompt, /explicitly confirm before replay/);
  assert.match(prompt, new RegExp(operation.operationID));
  assert.doesNotMatch(prompt, /SECRET_RELOAD_TITLE|SECRET_RELOAD_BODY/);

  const receipt = {
    contract_version: family.familyDeviceSyncContractVersion,
    operation_id: operation.operationID,
    device_id: operation.deviceID,
    item_id: operation.itemID,
    base_version: operation.baseVersion,
    item_version: operation.baseVersion + 1,
    cursor: 9,
    content_sha256: "b".repeat(64),
    committed_at: "2026-11-04T15:00:00Z",
    title: "SECRET_RECEIPT_TITLE",
    body: "SECRET_RECEIPT_BODY",
  };
  const rendered = renderToStaticMarkup(React.createElement(family.FamilyDeviceSyncRecoveredReceipt, {
    receipt,
    currentItem: null,
    disabled: false,
    onReadCurrent() {},
  }));
  assert.match(rendered, /read-only result lookup/);
  assert.match(rendered, /Read current exact item/);
  assert.match(rendered, /cursor 9/);
  assert.match(rendered, new RegExp(receipt.content_sha256));
  assert.doesNotMatch(rendered, /SECRET_RECEIPT_TITLE|SECRET_RECEIPT_BODY/);
});

test("rendered device rehearsal disclosure stays synthetic and batch receipt omits the item body", () => {
  const disclosure = renderToStaticMarkup(React.createElement(family.FamilyDeviceSyncDisclosure));
  assert.match(disclosure, /synthetic labels stored under this authenticated adult/);
  assert.match(disclosure, /do not establish native phone pairing, possession, independent device identity/);
  assert.match(disclosure, /production device identity remains unqualified/);

  const active = device();
  const event = {
    event_id: "fdevsync_" + "4".repeat(32),
    adult_id: active.adult_id,
    cursor: 4,
    item: item({ body: "SECRET_SYNTHETIC_BODY_MUST_NOT_RENDER", compartment_id: active.compartment_id }),
    occurred_at: "2026-11-04T15:00:00Z",
  };
  const receipt = renderToStaticMarkup(React.createElement(family.FamilyDeviceSyncBatchReceipt, {
    batch: { contract_version: family.familyDeviceSyncContractVersion, device: active, after_cursor: 3, next_cursor: 4, batch_sha256: "c".repeat(64), events: [event] },
  }));
  assert.match(receipt, /Reviewed cursor range 3/);
  assert.match(receipt, /Exact batch SHA-256/);
  assert.match(receipt, /fdevsync_/);
  assert.match(receipt, /SYNTHETIC_TITLE/);
  assert.match(receipt, /v1/);
  assert.match(receipt, new RegExp("b".repeat(64)));
  assert.doesNotMatch(receipt, /SECRET_SYNTHETIC_BODY_MUST_NOT_RENDER/);
});
