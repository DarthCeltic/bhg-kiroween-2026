import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createHash, webcrypto } from "node:crypto";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panel;
let sharing;
let exitClientModule;

before(async () => {
  if (!globalThis.crypto?.subtle) Object.defineProperty(globalThis, "crypto", { value: webcrypto, configurable: true });
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panel = await vite.ssrLoadModule("/src/components/FamilySharingHouseholdExitPanel.tsx");
  sharing = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
  exitClientModule = await vite.ssrLoadModule("/src/components/family-sharing-household-exit-client.ts");
});

after(async () => {
  await vite?.close();
});

function impact(overrides = {}) {
  return {
    adult_id: "adult-synth-owner-a",
    compartment_id: "fcomp_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
    revision: 19,
    pending_invitations: 2,
    active_grants: 1,
    expired_grants_closed: 1,
    active_devices: 2,
    live_device_actions: 1,
    expired_device_actions: 1,
    completed_device_actions: 1,
    private_items_preserved: 3,
    recipient_copies: "recipient_copies_may_remain_outside_bhg_control",
    deletion_status: "no_copy_deletion_performed",
    secure_erasure_status: "not_claimed",
    ...overrides,
  };
}

function receipt(reviewed = impact(), overrides = {}) {
  return {
    adult_id: reviewed.adult_id,
    compartment_id: reviewed.compartment_id,
    state: "exited",
    reviewed_revision: reviewed.revision,
    revision: reviewed.revision + 7,
    exited_at: "2026-11-06T17:30:00Z",
    pending_invitations_cancelled: reviewed.pending_invitations,
    active_grants_revoked: reviewed.active_grants,
    expired_grants_closed: reviewed.expired_grants_closed,
    devices_revoked: reviewed.active_devices,
    device_actions_revoked: reviewed.live_device_actions,
    expired_device_actions: reviewed.expired_device_actions,
    completed_device_actions_retained: reviewed.completed_device_actions,
    private_items_preserved: reviewed.private_items_preserved,
    recipient_copies: reviewed.recipient_copies,
    deletion_status: reviewed.deletion_status,
    secure_erasure_status: reviewed.secure_erasure_status,
    ...overrides,
  };
}

function lostExitResponseJourney() {
  const sharingContract = "bhg.family-sharing.v1";
  const exitContract = "bhg.family-sharing.household-exit.v1";
  const scope = "passport.item.read";
  const ownerAdult = "adult-synth-owner-a";
  const recipientAdult = "adult-synth-recipient-b";
  const ownerCompartment = "fcomp_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
  const recipientCompartment = "fcomp_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
  const itemID = "fitem_cccccccccccccccccccccccccccccccc";
  const invitationID = "finvite_dddddddddddddddddddddddddddddddd";
  const grantID = "fgrant_eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee";
  const title = "SYNTHETIC_EXIT_ITEM";
  const body = "Synthetic cited item retained in the original owner's private compartment.";
  const contentSHA256 = createHash("sha256").update(`${title}\0${body}`, "utf8").digest("hex");
  const item = {
    id: itemID,
    compartment_id: ownerCompartment,
    title,
    body,
    content_sha256: contentSHA256,
    version: 2,
    created_at: "2026-11-06T17:00:00Z",
    updated_at: "2026-11-06T17:00:00Z",
  };
  const summary = {
    id: item.id,
    compartment_id: item.compartment_id,
    title: item.title,
    content_sha256: item.content_sha256,
    version: item.version,
    created_at: item.created_at,
  };
  const invitation = {
    id: invitationID,
    sharer_adult_id: ownerAdult,
    recipient_adult_id: recipientAdult,
    compartment_id: ownerCompartment,
    item_id: itemID,
    item_title: title,
    item_version: 2,
    item_content_sha256: contentSHA256,
    scope,
    purpose: "Read one synthetic exact item before adult exit",
    state: "accepted",
    created_at: "2026-11-06T17:00:00Z",
    expires_at: "2026-11-06T19:00:00Z",
    grant_id: grantID,
  };
  const activeGrant = {
    id: grantID,
    invitation_id: invitationID,
    sharer_adult_id: ownerAdult,
    recipient_adult_id: recipientAdult,
    compartment_id: ownerCompartment,
    item_id: itemID,
    scope,
    purpose: invitation.purpose,
    state: "active",
    granted_at: "2026-11-06T17:01:00Z",
    expires_at: invitation.expires_at,
  };
  const reviewedImpact = impact({ adult_id: ownerAdult, compartment_id: ownerCompartment, private_items_preserved: 1 });
  const state = { revision: reviewedImpact.revision, grant: activeGrant, receipt: null, exitPosts: 0 };
  const calls = [];

  function currentOverview(adultID) {
    return {
      contract_version: sharingContract,
      adult_id: adultID,
      compartment_id: adultID === ownerAdult ? ownerCompartment : recipientCompartment,
      retention: "service_owned_privatepersonal_candidate_unqualified",
      recovery: "close_reopen_readback_candidate_platform_unqualified",
      device_pairing: "not_qualified",
      revision: state.revision,
      sync_cursor: 0,
      items: adultID === ownerAdult ? [summary] : [],
      devices: [],
      incoming_invitations: adultID === recipientAdult ? [invitation] : [],
      outgoing_invitations: adultID === ownerAdult ? [invitation] : [],
      incoming_grants: adultID === recipientAdult ? [state.grant] : [],
      outgoing_grants: adultID === ownerAdult ? [state.grant] : [],
    };
  }

  function fetcherFor(actor) {
    return async (input, init = {}) => {
      const path = String(input);
      const method = init.method ?? "GET";
      calls.push({ actor, path, method });
      if (actor === ownerAdult && path === "/api/v1/family-sharing/v1/household-exit/receipt" && method === "GET") {
        return new Response(JSON.stringify({ contract_version: exitContract, receipt: state.receipt }), { status: 200 });
      }
      if (actor === ownerAdult && path === "/api/v1/family-sharing/v1/household-exit/impact" && method === "GET") {
        return new Response(JSON.stringify({ contract_version: exitContract, impact: reviewedImpact }), { status: 200 });
      }
      if (actor === ownerAdult && path === "/api/v1/family-sharing/v1/household-exit" && method === "POST") {
        state.exitPosts += 1;
        assert.deepEqual(JSON.parse(init.body), {
          contract_version: exitContract,
          reviewed_revision: reviewedImpact.revision,
          confirm_exact_exit: true,
        });
        state.grant = { ...activeGrant, state: "revoked", revoked_at: "2026-11-06T18:00:00Z" };
        state.revision += 1;
        state.receipt = receipt(reviewedImpact, { revision: state.revision, exited_at: "2026-11-06T18:00:00Z" });
        throw new Error("synthetic response lost after the exit committed");
      }
      if (path === "/api/v1/family-sharing/v1/me" && method === "GET") {
        return new Response(JSON.stringify(currentOverview(actor)), { status: 200 });
      }
      if (actor === recipientAdult && path === `/api/v1/family-sharing/v1/grants/${grantID}/items/${itemID}` && method === "GET") {
        return state.grant.state === "active"
          ? new Response(JSON.stringify({ contract_version: sharingContract, item, access: scope }), { status: 200 })
          : new Response(JSON.stringify({ error: "synthetic grant revoked" }), { status: 410 });
      }
      if (actor === ownerAdult && path === `/api/v1/family-sharing/v1/compartments/${ownerCompartment}/items/${itemID}` && method === "GET") {
        return new Response(JSON.stringify({ contract_version: sharingContract, item, access: "owner_compartment" }), { status: 200 });
      }
      return new Response(JSON.stringify({ error: "unexpected synthetic route" }), { status: 404 });
    };
  }

  return { ownerAdult, recipientAdult, ownerCompartment, recipientCompartment, item, summary, invitation, activeGrant, reviewedImpact, state, calls, fetcherFor };
}

test("exit preview displays exact counts and discloses retained copies without deletion claims", () => {
  const assessed = panel.assessFamilySharingHouseholdExit(impact());
  assert.equal(assessed.state, "reviewable");
  assert.equal(assessed.impact.adult_id, "adult-synth-owner-a");
  assert.equal(assessed.impact.compartment_id, "fcomp_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa");
  assert.ok(assessed.reviewKey);

  const html = renderToStaticMarkup(React.createElement(panel.FamilySharingHouseholdExitImpactCard, {
    assessment: assessed,
    confirmed: false,
    busy: false,
    onConfirm() {},
    onExit() {},
  }));
  assert.match(html, /adult-synth-owner-a/);
  assert.match(html, /Private compartment/);
  assert.match(html, /Pending invitations to cancel/);
  assert.match(html, /2<\/dd>/);
  assert.match(html, /Active grants to revoke/);
  assert.match(html, /Active synthetic devices to revoke/);
  assert.match(html, /Live device actions to revoke/);
  assert.match(html, /Private items preserved/);
  assert.match(html, /Recipient copy status/);
  assert.match(html, /Exiting blocks future BHG reads only/);
  assert.match(html, /recipient can separately clear a copy retained in their BHG panel and record a local-copy acknowledgement/);
  assert.match(html, /That acknowledgement reports only the panel action/);
  assert.match(html, /Secure erasure is not claimed/);
  assert.match(html, /custody, guardian, or child-account policy/);
  assert.match(html, /Confirm this adult&#x27;s exit/);
  assert.match(html, /<button type="button" disabled="">Confirm this adult&#x27;s exit<\/button>/);
  assert.doesNotMatch(html, /Automatically exit|Securely erase|Delete recipient copies/);
});

test("malformed, missing, or stale impact never becomes a current review", () => {
  for (const candidate of [
    null,
    impact({ revision: 0 }),
    impact({ adult_id: "adult-real-person" }),
    impact({ live_device_actions: undefined }),
    impact({ secure_erasure_status: "verified" }),
    impact({ private_items_preserved: 101 }),
  ]) {
    const assessed = panel.assessFamilySharingHouseholdExit(candidate);
    assert.equal(assessed.state, "blocked");
    assert.equal(assessed.reviewKey, null);
    assert.equal(assessed.impact, null);
    const html = renderToStaticMarkup(React.createElement(panel.FamilySharingHouseholdExitImpactCard, {
      assessment: assessed,
      confirmed: true,
      busy: false,
      onConfirm() {},
      onExit() {},
    }));
    assert.match(html, /Household exit is blocked/);
    assert.doesNotMatch(html, /Confirm this adult&#x27;s exit/);
  }
});

test("exit click revalidates revocation scope and adult compartment before sending a request", async (t) => {
  await t.test("unchanged exact impact proceeds only after the fresh read", async () => {
    const current = impact();
    const reviewed = panel.assessFamilySharingHouseholdExit(current);
    const calls = [];
    const expectedReceipt = receipt(current);
    const client = {
      async readImpact() { calls.push("read-impact"); return current; },
      async exit(request) { calls.push(["exit", request]); return expectedReceipt; },
      async readReceipt() { calls.push("read-receipt"); return expectedReceipt; },
    };

    const checked = await panel.revalidateFamilySharingHouseholdExitReview(client, reviewed);
    assert.equal(checked.state, "current");
    assert.equal(checked.assessment.reviewKey, reviewed.reviewKey);
    const result = await panel.confirmFamilySharingHouseholdExit(client, checked.assessment, true);
    assert.deepEqual(result, expectedReceipt);
    assert.deepEqual(calls, [
      "read-impact",
      ["exit", { reviewed_revision: current.revision, confirmed: true }],
      "read-receipt",
    ]);
  });

  await t.test("grant revocation changes the reviewed impact and requires a fresh confirmation", async () => {
    const reviewed = panel.assessFamilySharingHouseholdExit(impact());
    const currentImpact = impact({ revision: 20, pending_invitations: 1, active_grants: 0, active_devices: 1 });
    const calls = [];
    const client = {
      async readImpact() { calls.push("read-impact"); return currentImpact; },
      async exit() { calls.push("exit"); return receipt(currentImpact); },
      async readReceipt() { calls.push("read-receipt"); return null; },
    };

    const checked = await panel.revalidateFamilySharingHouseholdExitReview(client, reviewed);
    assert.equal(checked.state, "changed");
    assert.equal(checked.assessment.state, "reviewable");
    assert.equal(checked.assessment.impact.revision, currentImpact.revision);
    assert.equal(checked.assessment.impact.active_grants, 0);
    assert.notEqual(checked.assessment.reviewKey, reviewed.reviewKey);
    assert.match(checked.message, /revocation impact changed after review/);
    assert.match(checked.message, /confirm again/);
    assert.equal(calls.join(","), "read-impact", "a changed revocation preview is a read-only preflight");

    const html = renderToStaticMarkup(React.createElement(panel.FamilySharingHouseholdExitImpactCard, {
      assessment: checked.assessment,
      confirmed: false,
      busy: false,
      onConfirm() {},
      onExit() { assert.fail("the changed revocation preview requires a new explicit confirmation"); },
    }));
    assert.match(html, /adult-synth-owner-a/);
    assert.match(html, /fcomp_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/);
    assert.match(html, /Reviewed revision/);
    assert.match(html, /20<\/dd>/);
    assert.match(html, /Active grants to revoke/);
    assert.match(html, /0<\/dd>/);
    assert.match(html, /<button type="button" disabled="">Confirm this adult&#x27;s exit<\/button>/);
    assert.deepEqual(calls, ["read-impact"], "no exit or receipt request is sent before the owner reviews the changed scope");
  });

  await t.test("changed authenticated adult and compartment cannot reuse the prior adult review", async () => {
    const reviewed = panel.assessFamilySharingHouseholdExit(impact());
    const currentImpact = impact({
      adult_id: "adult-synth-owner-b",
      compartment_id: "fcomp_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
    });
    const calls = [];
    const client = {
      async readImpact() { calls.push("read-impact"); return currentImpact; },
      async exit() { calls.push("exit"); return receipt(currentImpact); },
      async readReceipt() { calls.push("read-receipt"); return null; },
    };

    const checked = await panel.revalidateFamilySharingHouseholdExitReview(client, reviewed);
    assert.equal(checked.state, "changed");
    assert.equal(checked.assessment.impact.adult_id, currentImpact.adult_id);
    assert.equal(checked.assessment.impact.compartment_id, currentImpact.compartment_id);
    assert.equal(calls.join(","), "read-impact", "the old adult review cannot trigger an exit in the new compartment");
  });

  await t.test("unavailable current impact blocks before any exit request", async () => {
    const reviewed = panel.assessFamilySharingHouseholdExit(impact());
    const calls = [];
    const client = {
      async readImpact() { calls.push("read-impact"); throw new Error("synthetic overview unavailable"); },
      async exit() { calls.push("exit"); return receipt(); },
      async readReceipt() { calls.push("read-receipt"); return null; },
    };

    const checked = await panel.revalidateFamilySharingHouseholdExitReview(client, reviewed);
    assert.equal(checked.state, "blocked");
    assert.equal(checked.assessment.state, "blocked");
    assert.match(checked.message, /could not be re-read/);
    assert.match(checked.message, /no exit request was sent/);
    const html = renderToStaticMarkup(React.createElement(panel.FamilySharingHouseholdExitImpactCard, {
      assessment: checked.assessment,
      confirmed: true,
      busy: false,
      onConfirm() {},
      onExit() { assert.fail("unavailable current impact cannot expose an exit action"); },
    }));
    assert.match(html, /Household exit is blocked/);
    assert.doesNotMatch(html, /Confirm this adult&#x27;s exit/);
    assert.deepEqual(calls, ["read-impact"]);
  });
});

test("unconfirmed exit makes no request; exact confirmed exit sends reviewed revision and verifies readback", async () => {
  const current = impact();
  const assessed = panel.assessFamilySharingHouseholdExit(current);
  const calls = [];
  const expectedReceipt = receipt(current);
  const client = {
    async exit(request) {
      calls.push(["exit", request]);
      return expectedReceipt;
    },
    async readReceipt() {
      calls.push(["read-receipt"]);
      return expectedReceipt;
    },
    async readImpact() {
      calls.push(["read-impact"]);
      return current;
    },
  };

  assert.equal(await panel.confirmFamilySharingHouseholdExit(client, assessed, false), null);
  assert.deepEqual(calls, [], "unchecked confirmation cannot call the service");
  const confirmed = await panel.confirmFamilySharingHouseholdExit(client, assessed, true);
  assert.deepEqual(confirmed, expectedReceipt);
  assert.deepEqual(calls, [
    ["exit", { reviewed_revision: 19, confirmed: true }],
    ["read-receipt"],
  ]);
});

test("lost exit response recovers once and recipient remount hides stale copy and actions after overview reload", async () => {
  const journey = lostExitResponseJourney();
  const ownerClient = exitClientModule.createFamilySharingHouseholdExitClient(journey.fetcherFor(journey.ownerAdult));
  const recipientFetch = journey.fetcherFor(journey.recipientAdult);

  assert.equal(await ownerClient.readReceipt(), null, "the owner's first fresh receipt read shows no prior exit");
  const assessed = panel.assessFamilySharingHouseholdExit(await ownerClient.readImpact());
  assert.equal(assessed.state, "reviewable");
  const beforeExitOverview = await sharing.loadFamilySharingOverview(recipientFetch);
  assert.equal(beforeExitOverview.compartment_id, journey.recipientCompartment);
  const priorRead = await sharing.readGrantedFamilyItemWithPermissionRecheck(
    journey.activeGrant, journey.invitation, recipientFetch,
  );
  assert.equal(priorRead.body, journey.item.body, "the distinct synthetic recipient had read the exact item before exit");

  const lostResponseCallStart = journey.calls.length;
  const recovered = await panel.confirmFamilySharingHouseholdExit(ownerClient, assessed, true);
  assert.equal(recovered.state, "exited");
  assert.equal(recovered.reviewed_revision, journey.reviewedImpact.revision);
  assert.equal(recovered.private_items_preserved, 1);
  assert.deepEqual(journey.calls.slice(lostResponseCallStart).map(({ actor, method, path }) => [actor, method, path]), [
    [journey.ownerAdult, "POST", "/api/v1/family-sharing/v1/household-exit"],
    [journey.ownerAdult, "GET", "/api/v1/family-sharing/v1/household-exit/receipt"],
  ], "a lost response is reconciled by one read-only owner receipt lookup, never a second exit POST");
  assert.equal(journey.state.exitPosts, 1);

  const ownerReceipt = await ownerClient.readReceipt();
  assert.deepEqual(ownerReceipt, recovered, "a separate fresh owner readback returns the same exact receipt");
  const receiptMarkup = renderToStaticMarkup(React.createElement(panel.FamilySharingHouseholdExitReceiptCard, { receipt: recovered }));
  assert.match(receiptMarkup, /Private compartment retained/);
  assert.match(receiptMarkup, /Private items preserved/);
  assert.match(receiptMarkup, /Previously returned recipient copies may remain/);
  assert.match(receiptMarkup, /No remote copy deletion occurred/);
  assert.doesNotMatch(receiptMarkup, /securely erased|remote deletion completed/);

  const recipientReadStart = journey.calls.length;
  const afterExitOverview = await sharing.loadFamilySharingOverview(recipientFetch);
  assert.equal(afterExitOverview.adult_id, journey.recipientAdult);
  assert.equal(afterExitOverview.compartment_id, journey.recipientCompartment);
  assert.equal(afterExitOverview.incoming_grants[0].state, "revoked");
  const afterReloadCallCount = journey.calls.length;
  const recipientRemountMarkup = renderToStaticMarkup(React.createElement(sharing.FamilyRecipientGrantCard, {
    currentAdultID: journey.recipientAdult,
    overview: afterExitOverview,
    overviewCurrent: true,
    grant: afterExitOverview.incoming_grants[0],
    invitation: afterExitOverview.incoming_invitations[0],
    item: priorRead,
    nowMs: Date.parse("2026-11-06T18:00:00Z"),
    surrenderConfirmed: false,
    busy: false,
    onRead() { assert.fail("a revoked share must offer no read action after recipient remount"); },
    onSurrenderConfirm() { assert.fail("a revoked share must offer no surrender action after recipient remount"); },
    onSurrender() { assert.fail("a revoked share must offer no surrender action after recipient remount"); },
    onCopyCleared() { assert.fail("a revoked share must not mount a stale-copy action"); },
    onGrantEnded() { assert.fail("the recipient does not end the already-revoked grant"); },
  }));
  assert.match(recipientRemountMarkup, /Grant revoked/);
  assert.match(recipientRemountMarkup, /Future BHG reads are denied/);
  assert.match(recipientRemountMarkup, /copies already received have not been deleted/);
  assert.equal(recipientRemountMarkup.includes(journey.item.body), false, "the previously read share wording is not rendered after exit");
  assert.doesNotMatch(recipientRemountMarkup, /Read this exact item|Stop future access|Clear this exact local copy|Remove this local view/);
  const remountButtons = [...recipientRemountMarkup.matchAll(/<button\b/g)];
  assert.equal(remountButtons.length, 1, "only the read-only revoked-grant denial check remains after recipient remount");
  assert.match(recipientRemountMarkup, /<button\b[^>]*>Verify current BHG read denial<\/button>/);
  assert.equal(journey.calls.length, afterReloadCallCount, "rendering the reloaded recipient state performs no reads or writes");
  await assert.rejects(
    sharing.readGrantedFamilyItemWithPermissionRecheck(journey.activeGrant, journey.invitation, recipientFetch),
    (error) => error.status === 410 && /permission overview was refreshed/.test(error.message) && !error.message.includes(journey.item.body),
  );
  assert.deepEqual(journey.calls.slice(recipientReadStart).map(({ actor, method, path }) => [actor, method, path]), [
    [journey.recipientAdult, "GET", "/api/v1/family-sharing/v1/me"],
    [journey.recipientAdult, "GET", `/api/v1/family-sharing/v1/grants/${journey.activeGrant.id}/items/${journey.item.id}`],
    [journey.recipientAdult, "GET", "/api/v1/family-sharing/v1/me"],
  ], "the recipient refreshes permission, is denied future reads, and receives no source wording");

  const retainedOwnerItem = await sharing.readOwnedFamilyItem(journey.summary, journey.fetcherFor(journey.ownerAdult));
  assert.equal(retainedOwnerItem.id, journey.item.id);
  assert.equal(retainedOwnerItem.version, journey.item.version);
  assert.equal(retainedOwnerItem.content_sha256, journey.item.content_sha256);
  assert.equal(retainedOwnerItem.body, journey.item.body, "the owner keeps the original item in their private compartment");
  assert.equal(journey.state.exitPosts, 1, "all reconciliation remains read-only after the single exit request");
});

test("stale or changed receipt response remains unverified and cannot report success", async () => {
  const current = impact();
  const assessed = panel.assessFamilySharingHouseholdExit(current);
  const base = receipt(current);
  const cases = [
    { name: "stale revision", response: receipt(current, { reviewed_revision: current.revision - 1 }) },
    { name: "different compartment", response: receipt(current, { compartment_id: "fcomp_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" }) },
    { name: "copy deleted claim", response: receipt(current, { deletion_status: "copies_deleted" }) },
    { name: "missing receipt readback", readback: null },
    { name: "different persisted receipt", readback: receipt(current, { devices_revoked: 1 }) },
  ];
  for (const testCase of cases) {
    const client = {
      async exit() { return testCase.response ?? base; },
      async readReceipt() { return testCase.readback === undefined ? base : testCase.readback; },
      async readImpact() { return current; },
    };
    await assert.rejects(panel.confirmFamilySharingHouseholdExit(client, assessed, true), /unverified/);
  }
});

test("confirmed exit readback renders post-exit denial and keeps recipient copy acknowledgement separate", async () => {
  const current = impact();
  const assessed = panel.assessFamilySharingHouseholdExit(current);
  const expectedReceipt = receipt(current);
  const calls = [];
  const client = {
    async exit(request) {
      calls.push(["exit", request]);
      return expectedReceipt;
    },
    async readReceipt() {
      calls.push(["read-receipt"]);
      return expectedReceipt;
    },
    async readImpact() {
      assert.fail("confirmed exit readback must not refresh or replace the source compartment");
    },
  };

  const readback = await panel.confirmFamilySharingHouseholdExit(client, assessed, true);
  const html = renderToStaticMarkup(React.createElement(panel.FamilySharingHouseholdExitReceiptCard, { receipt: readback }));

  assert.deepEqual(calls, [
    ["exit", { reviewed_revision: 19, confirmed: true }],
    ["read-receipt"],
  ]);
  assert.match(html, /Adult exit recorded/);
  assert.match(html, /adult-synth-owner-a/);
  assert.match(html, /fcomp_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/);
  assert.match(html, /Private compartment retained/);
  assert.match(html, /Private items preserved/);
  assert.match(html, /Future BHG reads are blocked by the revoked grants/);
  assert.match(html, /exit receipt includes no copy-clear acknowledgement/);
  assert.match(html, /separate recipient acknowledgement can report clearing a local BHG panel copy/);
  assert.match(html, /No remote copy deletion occurred/);
  assert.match(html, /secure erasure is not claimed/);
  assert.match(html, /Custody and guardian policy remain separate/);
  assert.doesNotMatch(html, /recipient copy removal was confirmed|securely erased|remote deletion completed/i);
});

test("mounted panel is read-only until explicit client action and derives adult from client context", () => {
  const calls = [];
  const client = {
    async readImpact() { calls.push("impact"); return impact(); },
    async readReceipt() { calls.push("receipt"); return null; },
    async exit(request) { calls.push(request); return receipt(); },
  };
  const html = renderToStaticMarkup(React.createElement(panel.FamilySharingHouseholdExitPanel, { client }));
  assert.match(html, /Synthetic household controls/);
  assert.match(html, /Loading the current household state/);
  assert.doesNotMatch(html, /Confirm this adult&#x27;s exit/);
  assert.deepEqual(calls, [], "mounting does not load or execute an exit in server render");
});
