import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { createHash, webcrypto } from "node:crypto";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let sharing;
let exitPanel;
let exitClientModule;

before(async () => {
  if (!globalThis.crypto?.subtle) Object.defineProperty(globalThis, "crypto", { value: webcrypto, configurable: true });
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  sharing = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
  exitPanel = await vite.ssrLoadModule("/src/components/FamilySharingHouseholdExitPanel.tsx");
  exitClientModule = await vite.ssrLoadModule("/src/components/family-sharing-household-exit-client.ts");
});

after(async () => {
  await vite?.close();
});

function response(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

function digest(title, body) {
  return createHash("sha256").update(`${title}\0${body}`, "utf8").digest("hex");
}

function syntheticExitJourney() {
  const sharingContract = "bhg.family-sharing.v1";
  const exitContract = "bhg.family-sharing.household-exit.v1";
  const scope = "passport.item.read";
  const sharer = "adult-synth-a";
  const recipient = "adult-synth-b";
  const ownerCompartment = `fcomp_${"a".repeat(32)}`;
  const recipientCompartment = `fcomp_${"b".repeat(32)}`;
  const itemID = `fitem_${"c".repeat(32)}`;
  const invitationID = `finvite_${"d".repeat(32)}`;
  const grantID = `fgrant_${"e".repeat(32)}`;
  const title = "SYNTHETIC_EXIT_ITEM";
  const body = "Synthetic exact-item wording retained only in the sharer's compartment.";
  const contentSHA256 = digest(title, body);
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
    sharer_adult_id: sharer,
    recipient_adult_id: recipient,
    compartment_id: ownerCompartment,
    item_id: itemID,
    item_title: title,
    item_version: item.version,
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
    sharer_adult_id: sharer,
    recipient_adult_id: recipient,
    compartment_id: ownerCompartment,
    item_id: itemID,
    scope,
    purpose: invitation.purpose,
    state: "active",
    granted_at: "2026-11-06T17:01:00Z",
    expires_at: invitation.expires_at,
  };
  const impact = {
    adult_id: sharer,
    compartment_id: ownerCompartment,
    revision: 8,
    pending_invitations: 0,
    active_grants: 1,
    expired_grants_closed: 0,
    active_devices: 0,
    live_device_actions: 0,
    expired_device_actions: 0,
    completed_device_actions: 0,
    private_items_preserved: 1,
    recipient_copies: "recipient_copies_may_remain_outside_bhg_control",
    deletion_status: "no_copy_deletion_performed",
    secure_erasure_status: "not_claimed",
  };
  const state = {
    revision: impact.revision,
    grant: activeGrant,
    receipt: null,
  };
  const calls = [];

  function overview(adultID) {
    const common = {
      contract_version: sharingContract,
      adult_id: adultID,
      compartment_id: adultID === sharer ? ownerCompartment : recipientCompartment,
      retention: "service_owned_privatepersonal_candidate_unqualified",
      recovery: "close_reopen_readback_candidate_platform_unqualified",
      device_pairing: "not_qualified",
      revision: state.revision,
      sync_cursor: 0,
      items: adultID === sharer ? [summary] : [],
      devices: [],
      incoming_invitations: [],
      outgoing_invitations: [],
      incoming_grants: [],
      outgoing_grants: [],
    };
    if (adultID === sharer) return {
      ...common,
      outgoing_invitations: [invitation],
      outgoing_grants: [state.grant],
    };
    return {
      ...common,
      incoming_invitations: [invitation],
      incoming_grants: [state.grant],
    };
  }

  function fetcherFor(actor) {
    return async (input, init = {}) => {
      const path = String(input);
      const method = init.method ?? "GET";
      calls.push({ actor, path, method, init });
      if (actor === sharer && path === "/api/v1/family-sharing/v1/household-exit/receipt" && method === "GET") {
        return response({ contract_version: exitContract, receipt: state.receipt });
      }
      if (actor === sharer && path === "/api/v1/family-sharing/v1/household-exit/impact" && method === "GET") {
        return response({ contract_version: exitContract, impact });
      }
      if (actor === sharer && path === "/api/v1/family-sharing/v1/household-exit" && method === "POST") {
        const payload = JSON.parse(init.body);
        assert.deepEqual(payload, {
          contract_version: exitContract,
          reviewed_revision: impact.revision,
          confirm_exact_exit: true,
        });
        state.grant = { ...activeGrant, state: "revoked", revoked_at: "2026-11-06T18:00:00Z" };
        state.revision += 1;
        state.receipt = {
          adult_id: sharer,
          compartment_id: ownerCompartment,
          state: "exited",
          reviewed_revision: impact.revision,
          revision: state.revision,
          exited_at: "2026-11-06T18:00:00Z",
          pending_invitations_cancelled: 0,
          active_grants_revoked: 1,
          expired_grants_closed: 0,
          devices_revoked: 0,
          device_actions_revoked: 0,
          expired_device_actions: 0,
          completed_device_actions_retained: 0,
          private_items_preserved: 1,
          recipient_copies: "recipient_copies_may_remain_outside_bhg_control",
          deletion_status: "no_copy_deletion_performed",
          secure_erasure_status: "not_claimed",
        };
        return response({ contract_version: exitContract, receipt: state.receipt });
      }
      if (path === "/api/v1/family-sharing/v1/me" && method === "GET") {
        return response(overview(actor));
      }
      if (actor === recipient && path === `/api/v1/family-sharing/v1/grants/${grantID}/items/${itemID}` && method === "GET") {
        return state.grant.state === "active"
          ? response({ contract_version: sharingContract, item, access: scope })
          : response({ error: "synthetic grant inactive" }, 404);
      }
      if (actor === sharer && path === `/api/v1/family-sharing/v1/compartments/${ownerCompartment}/items/${itemID}` && method === "GET") {
        return response({ contract_version: sharingContract, item, access: "owner_compartment" });
      }
      if (actor === recipient && path === `/api/v1/family-sharing/v1/compartments/${ownerCompartment}/items/${itemID}` && method === "GET") {
        return response({ error: "synthetic compartment denied" }, 404);
      }
      return response({ error: "unexpected synthetic route" }, 404);
    };
  }

  return { sharer, recipient, ownerCompartment, recipientCompartment, item, summary, invitation, activeGrant, impact, state, calls, fetcherFor };
}

test("F22 adult exit blocks recipient remount reads while preserving the source owner's item", async () => {
  const journey = syntheticExitJourney();
  const sharerFetch = journey.fetcherFor(journey.sharer);
  const recipientFetch = journey.fetcherFor(journey.recipient);
  const exitClient = exitClientModule.createFamilySharingHouseholdExitClient(sharerFetch);

  assert.equal(await exitClient.readReceipt(), null);
  const reviewedImpact = await exitClient.readImpact();
  const assessment = exitPanel.assessFamilySharingHouseholdExit(reviewedImpact);
  assert.equal(assessment.state, "reviewable");
  const unconfirmedView = renderToStaticMarkup(React.createElement(exitPanel.FamilySharingHouseholdExitImpactCard, {
    assessment,
    confirmed: false,
    busy: false,
    onConfirm() {},
    onExit() {},
  }));
  assert.match(unconfirmedView, /active exact-item grants/);
  assert.match(unconfirmedView, /Confirm this adult&#x27;s exit/);
  assert.match(unconfirmedView, /disabled="">Confirm this adult&#x27;s exit/);

  const callsBeforeUnchecked = journey.calls.length;
  assert.equal(await exitPanel.confirmFamilySharingHouseholdExit(exitClient, assessment, false), null);
  assert.equal(journey.calls.length, callsBeforeUnchecked, "unchecked UI confirmation sends no exit request");

  const priorRecipientOverview = await sharing.loadFamilySharingOverview(recipientFetch);
  assert.equal(priorRecipientOverview.incoming_grants[0].state, "active");
  const priorRead = await sharing.readGrantedFamilyItemWithPermissionRecheck(
    journey.activeGrant, journey.invitation, recipientFetch,
  );
  assert.equal(priorRead.body, journey.item.body, "the recipient could read the exact grant before exit");

  const verifiedReceipt = await exitPanel.confirmFamilySharingHouseholdExit(exitClient, assessment, true);
  assert.equal(verifiedReceipt.state, "exited");
  assert.equal(verifiedReceipt.private_items_preserved, 1);
  const receiptView = renderToStaticMarkup(React.createElement(exitPanel.FamilySharingHouseholdExitReceiptCard, {
    receipt: verifiedReceipt,
  }));
  assert.match(receiptView, /Adult exit recorded/);
  assert.match(receiptView, /Private compartment retained/);
  assert.match(receiptView, /Previously returned recipient copies may remain/);
  assert.match(receiptView, /No remote copy deletion occurred/);
  assert.doesNotMatch(receiptView, /securely erased|secure deletion/);

  const remountCallStart = journey.calls.length;
  const remountedRecipientOverview = await sharing.loadFamilySharingOverview(recipientFetch);
  assert.equal(remountedRecipientOverview.adult_id, journey.recipient);
  assert.equal(remountedRecipientOverview.compartment_id, journey.recipientCompartment);
  assert.equal(remountedRecipientOverview.incoming_grants[0].state, "revoked");
  const remountCalls = journey.calls.slice(remountCallStart);
  assert.deepEqual(remountCalls.map(({ method, path }) => [method, path]), [
    ["GET", "/api/v1/family-sharing/v1/me"],
  ], "a remounted recipient view recovers permissions with a read-only overview request");

  const deniedReadStart = journey.calls.length;
  await assert.rejects(
    sharing.readGrantedFamilyItemWithPermissionRecheck(journey.activeGrant, journey.invitation, recipientFetch),
    (error) => error.status === 404 && /permission overview was refreshed/u.test(error.message) && !error.message.includes(journey.item.body),
  );
  const deniedCalls = journey.calls.slice(deniedReadStart);
  assert.deepEqual(deniedCalls.map(({ method, path }) => [method, path]), [
    ["GET", `/api/v1/family-sharing/v1/grants/${journey.activeGrant.id}/items/${journey.item.id}`],
    ["GET", "/api/v1/family-sharing/v1/me"],
  ], "the explicit retry receives denial and a fresh permission overview, with no content readback");
  const endedView = renderToStaticMarkup(React.createElement(sharing.EndedFamilyGrantNotice, {
    grant: remountedRecipientOverview.incoming_grants[0],
    invitation: remountedRecipientOverview.incoming_invitations[0],
    itemTitle: journey.item.title,
  }));
  assert.match(endedView, /Future BHG reads are denied/);
  assert.match(endedView, /does not recall a copy already seen/);
  assert.equal(endedView.includes(journey.item.body), false, "ended-share status does not render the private wording");

  const retainedOwnerItem = await sharing.readOwnedFamilyItem(journey.summary, sharerFetch);
  assert.equal(retainedOwnerItem.id, journey.item.id);
  assert.equal(retainedOwnerItem.version, journey.item.version);
  assert.equal(retainedOwnerItem.content_sha256, journey.item.content_sha256);
  assert.equal(retainedOwnerItem.body, journey.item.body, "the owner can still read their retained private source item");
  assert.equal(journey.state.revision, journey.impact.revision + 1, "all post-exit checks were GET-only");
});
