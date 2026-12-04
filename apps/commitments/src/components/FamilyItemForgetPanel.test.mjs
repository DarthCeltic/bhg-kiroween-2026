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
  panel = await vite.ssrLoadModule("/src/components/FamilyItemForgetPanel.tsx");
});

after(async () => { await vite?.close(); });

const targetID = "fitem_" + "a".repeat(32);
const siblingID = "fitem_" + "b".repeat(32);
const compartmentID = "fcomp_" + "c".repeat(32);
const sourceID = "synth-family-item-source";
const sourceRef = "synth-family-item-reference";
const owner = {
  adultID: "adult-synth-item-owner",
  compartmentID,
  familyRevision: 23,
  overviewCurrent: true,
  items: [
    { id: targetID, compartment_id: compartmentID, title: "Invented notice", version: 1, created_at: "2026-11-07T10:00:00Z", content_sha256: "d".repeat(64) },
    { id: siblingID, compartment_id: compartmentID, title: "Private sibling", version: 1, created_at: "2026-11-07T11:00:00Z", content_sha256: "e".repeat(64) },
  ],
};

function preview(overrides = {}) {
  return {
    adult_id: owner.adultID,
    compartment_id: owner.compartmentID,
    item_id: targetID,
    item_title: owner.items[0].title,
    item_version: owner.items[0].version,
    item_created_at: owner.items[0].created_at,
    item_content_sha256: owner.items[0].content_sha256,
    item_citation_sha256: "f".repeat(64),
    family_revision: owner.familyRevision,
    store_id: "store-synth-item",
    store_revision: 40,
    active_grant_ids: [],
    pending_invitation_ids: [],
    linked_invitation_ids: [],
    linked_grant_ids: [],
    copy_disposition_grant_ids: [],
    source_id: sourceID,
    source_ref: sourceRef,
    source_sha256: "9".repeat(64),
    source_sibling_item_ids: [],
    source_disposition: "remove_exclusive",
    ...overrides,
  };
}

function result(reviewed = preview(), overrides = {}) {
  return {
    adult_id: reviewed.adult_id,
    compartment_id: reviewed.compartment_id,
    item_id: reviewed.item_id,
    family_revision: reviewed.family_revision + 1,
    closed_invitation_ids: reviewed.linked_invitation_ids,
    closed_grant_ids: reviewed.linked_grant_ids,
    removed_copy_disposition_grant_ids: reviewed.copy_disposition_grant_ids,
    item_absent_from_active_store: true,
    source_disposition: reviewed.source_disposition,
    source_absent_from_active_store: reviewed.source_disposition === "remove_exclusive",
    store_revision: reviewed.store_revision + (reviewed.source_disposition === "remove_exclusive" ? 1 : 0),
    scope: "active_store_only",
    backup_claim: "not_managed_or_verified",
    erasure_claim: "not_securely_erased",
    recipient_copies: "not_claimed_or_verified",
    ...overrides,
  };
}

function overview(overrides = {}) {
  return {
    contract_version: "bhg.family-sharing.v1",
    adult_id: owner.adultID,
    compartment_id: owner.compartmentID,
    revision: owner.familyRevision + 1,
    items: [owner.items[1]],
    ...overrides,
  };
}

function sourceStatus(reviewed = preview(), overrides = {}) {
  return {
    adult_id: reviewed.adult_id,
    compartment_id: reviewed.compartment_id,
    source_id: reviewed.source_id,
    source_ref: reviewed.source_ref,
    store_id: reviewed.store_id,
    store_revision: reviewed.store_revision + 1,
    source_present: reviewed.source_disposition === "retain_for_sibling",
    scope: "active_store_only",
    ...overrides,
  };
}

function tabStorage() {
  const entries = new Map();
  return {
    getItem(key) { return entries.get(key) ?? null; },
    setItem(key, value) { entries.set(key, String(value)); },
    removeItem(key) { entries.delete(key); },
  };
}

test("saved item-forget readback keeps redacted identity and checks only current owner absence", async () => {
  const storage = tabStorage();
  const intent = panel.rememberFamilyItemForgetRecoveryIntent(storage, owner, preview());
  const encoded = storage.getItem("bhg.family-item-forget.readback.v1");
  assert.deepEqual(panel.readFamilyItemForgetRecoveryIntent(storage), intent);
  for (const identity of [targetID, siblingID, sourceID, sourceRef]) assert.match(encoded, new RegExp(identity));
  assert.doesNotMatch(encoded, /Invented notice|Private sibling|citation|source_sha256|"body"|"title"/);
  const calls = [];
  const client = {
    async preview() { assert.fail("recovery must not POST a preview"); },
    async confirm() { assert.fail("recovery must not POST a confirmation"); },
    async overview() { calls.push("overview GET"); return overview(); },
    async itemStatus(compartment, item) {
      calls.push("item GET"); assert.equal(compartment, compartmentID); assert.equal(item, targetID); return 404;
    },
    async sourceStatus(source, ref) {
      calls.push("source GET"); assert.equal(source, sourceID); assert.equal(ref, sourceRef);
      return sourceStatus();
    },
  };
  const freshOwner = { ...owner, familyRevision: 24, items: [owner.items[1]] };
  const recovered = await panel.checkSavedFamilyItemForgetReadback(client, intent, freshOwner);
  assert.equal(recovered.overview.revision, 24);
  assert.equal(recovered.sourceStatus.source_present, false);
  assert.deepEqual(calls, ["overview GET", "item GET", "source GET", "overview GET"]);
  assert.throws(() => panel.rememberFamilyItemForgetRecoveryIntent(storage, owner, preview()),
    /previous exact saved item check/, "the same unresolved reference cannot authorize another confirmation");
  assert.throws(() => panel.rememberFamilyItemForgetRecoveryIntent(storage, owner,
    preview({ source_ref: "synth-other-reference" })), /previous exact saved item check/);
});

test("saved item-forget outcome stays UNKNOWN on stale owner, sibling loss, or mismatched source", async () => {
  const intent = panel.rememberFamilyItemForgetRecoveryIntent(tabStorage(), owner, preview());
  let calls = 0;
  const client = {
    async overview() { calls += 1; return overview(); },
    async itemStatus() { calls += 1; return 404; },
    async sourceStatus() { calls += 1; return sourceStatus(); },
  };
  for (const stale of [owner, { ...owner, adultID: "adult-synth-other", familyRevision: 24 },
    { ...owner, compartmentID: "fcomp_" + "9".repeat(32), familyRevision: 24 }]) {
    await assert.rejects(panel.checkSavedFamilyItemForgetReadback(client, intent, stale), /fresh matching owner/);
  }
  assert.equal(calls, 0, "stale owner scope is rejected before a network read");
  const freshOwner = { ...owner, familyRevision: 24, items: [owner.items[1]] };
  await assert.rejects(panel.checkSavedFamilyItemForgetReadback({ ...client,
    async overview() { return overview({ items: [] }); },
  }, intent, freshOwner), /unchanged sibling.*UNKNOWN/);
  await assert.rejects(panel.checkSavedFamilyItemForgetReadback({ ...client,
    async itemStatus() { return 200; },
  }, intent, freshOwner), /did not return 404.*UNKNOWN/);
  await assert.rejects(panel.checkSavedFamilyItemForgetReadback({ ...client,
    async sourceStatus() { return sourceStatus(preview(), { source_present: true }); },
  }, intent, freshOwner), /source disposition is unverified.*UNKNOWN/);
});

test("review names exact item, citation, shares, and active-store limits", async () => {
  const current = preview({
    active_grant_ids: ["fgrant_" + "1".repeat(32)],
    pending_invitation_ids: ["finvite_" + "2".repeat(32)],
    linked_grant_ids: ["fgrant_" + "1".repeat(32)],
    linked_invitation_ids: ["finvite_" + "2".repeat(32)],
  });
  const reviewed = panel.assessFamilyItemForget(current, owner, targetID);
  assert.equal(reviewed.state, "reviewable");
  const html = renderToStaticMarkup(React.createElement(panel.FamilyItemForgetReviewCard, {
    assessment: reviewed, confirmed: true, busy: false,
    onConfirm() {}, onForget() { assert.fail("live share must block confirmation"); },
  }));
  assert.match(html, /Invented notice/);
  assert.match(html, /Content digest/);
  assert.match(html, /Citation digest/);
  assert.match(html, /Exact source/);
  assert.match(html, new RegExp(sourceRef));
  assert.match(html, new RegExp(current.active_grant_ids[0]));
  assert.match(html, new RegExp(current.pending_invitation_ids[0]));
  assert.match(html, /Revoke these exact grants/);
  assert.match(html, /Cancel these exact invitations/);
  assert.match(html, /source row will also be removed/);
  assert.match(html, /Previously received copies and backups/);
  assert.match(html, /Secure erasure is not claimed/);
  assert.match(html, /disabled=""/);
  const calls = [];
  const client = {
    async preview() { calls.push("preview"); return current; },
    async confirm() { calls.push("confirm"); return result(current); },
    async overview() { calls.push("overview"); return overview(); },
    async sourceStatus() { calls.push("sourceStatus"); return sourceStatus(); },
  };
  const blocked = await panel.confirmFamilyItemForget(client, reviewed, owner, true);
  assert.equal(blocked.state, "blocked");
  assert.deepEqual(calls, ["preview"]);
});

test("stale item, citation, source, or revision requires new review before confirmation", async () => {
  const reviewed = panel.assessFamilyItemForget(preview(), owner, targetID);
  const calls = [];
  const client = {
    async preview() { calls.push("preview"); return preview({ item_citation_sha256: "3".repeat(64) }); },
    async confirm() { calls.push("confirm"); return result(); },
    async overview() { calls.push("overview"); return overview(); },
    async sourceStatus() { calls.push("sourceStatus"); return sourceStatus(); },
  };
  const unchecked = await panel.confirmFamilyItemForget(client, reviewed, owner, false);
  assert.equal(unchecked.state, "blocked");
  assert.deepEqual(calls, []);
  const changed = await panel.confirmFamilyItemForget(client, reviewed, owner, true);
  assert.equal(changed.state, "changed");
  assert.deepEqual(calls, ["preview"]);
  assert.equal(panel.assessFamilyItemForget(preview({ adult_id: "adult-synth-other" }), owner, targetID).state, "blocked");
  assert.equal(panel.assessFamilyItemForget(preview({ item_version: 3 }), owner, targetID).state, "blocked");
  assert.equal(panel.assessFamilyItemForget(preview({ family_revision: 24 }), owner, targetID).state, "blocked");
});

test("one confirmed item forget requires 404, owner overview, sibling, and source readback", async () => {
  const exact = preview({ source_disposition: "retain_for_sibling", source_sibling_item_ids: [siblingID] });
  const reviewed = panel.assessFamilyItemForget(exact, owner, targetID);
  const calls = [];
  let previewCount = 0;
  const client = {
    async preview(adult, compartment, item) {
      calls.push(["preview", adult, compartment, item]);
      previewCount++;
      if (previewCount === 2) throw new panel.FamilyItemForgetHTTPError(404, "absent");
      return exact;
    },
    async confirm(value, confirmed) { calls.push(["confirm", value, confirmed]); return result(exact); },
    async overview() { calls.push(["overview"]); return overview(); },
    async sourceStatus(id, ref) { calls.push(["sourceStatus", id, ref]); return sourceStatus(exact); },
  };
  const verified = await panel.confirmFamilyItemForget(client, reviewed, owner, true);
  assert.equal(verified.state, "verified");
  assert.equal(verified.result.source_disposition, "retain_for_sibling");
  assert.equal(verified.readback.overview.items[0].id, siblingID);
  assert.equal(verified.readback.sourceStatus.source_present, true);
  assert.deepEqual(calls.map((call) => call[0]), ["preview", "confirm", "preview", "overview", "sourceStatus"]);
  assert.deepEqual(calls[1], ["confirm", exact, true]);
});

test("unverified absence, sibling loss, or wrong source disposition cannot become success", async () => {
  const exact = preview();
  const wrongReadback = {
    async preview() { throw new panel.FamilyItemForgetHTTPError(404, "absent"); },
    async confirm() { return result(exact); },
    async overview() { return overview(); },
    async sourceStatus() { return sourceStatus(exact); },
  };
  await assert.rejects(panel.checkFamilyItemForgetReadback({
    ...wrongReadback, async preview() { return exact; },
  }, exact, owner), /still present/);
  await assert.rejects(panel.checkFamilyItemForgetReadback({
    ...wrongReadback, async overview() { return overview({ items: [] }); },
  }, exact, owner), /sibling item/);
  await assert.rejects(panel.checkFamilyItemForgetReadback({
    ...wrongReadback, async sourceStatus() { return sourceStatus(exact, { source_present: true }); },
  }, exact, owner), /source retention or removal/);
  await assert.rejects(panel.checkFamilyItemForgetReadback({
    ...wrongReadback, async preview() { throw new Error("network unavailable"); },
  }, exact, owner), /could not be verified/);
});

test("unlinked item accepts omitted source fields and unchanged source-store revision", async () => {
  const exact = preview({
    item_citation_sha256: "",
    source_id: undefined,
    source_ref: undefined,
    source_sha256: undefined,
    source_disposition: "none",
  });
  const reviewed = panel.assessFamilyItemForget(exact, owner, targetID);
  assert.equal(reviewed.state, "reviewable");
  let count = 0;
  const client = {
    async preview() {
      count++;
      if (count === 2) throw new panel.FamilyItemForgetHTTPError(404, "absent");
      return exact;
    },
    async confirm() { return result(exact); },
    async overview() { return overview(); },
    async sourceStatus() { assert.fail("unlinked item has no source row to read"); },
  };
  const verified = await panel.confirmFamilyItemForget(client, reviewed, owner, true);
  assert.equal(verified.state, "verified");
  assert.equal(verified.result.store_revision, exact.store_revision);
  assert.equal(verified.readback.sourceStatus, null);
});

test("client posts exact preview and confirmation, then uses separate read-only endpoints", async () => {
  const exact = preview();
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push({ path, init });
    if (path.endsWith("/preview") && calls.length === 4) {
      return new Response("", { status: 404 });
    }
    if (path.endsWith("/preview")) {
      return Response.json({ contract_version: panel.familyItemForgetContractVersion, preview: exact });
    }
    if (path.endsWith("/confirm")) {
      return Response.json({ contract_version: panel.familyItemForgetContractVersion, result: result(exact) });
    }
    if (path.endsWith("/me")) return Response.json(overview());
    return Response.json({ contract_version: "bhg.family-source-forget.v1", status: sourceStatus(exact) });
  };
  const client = panel.createFamilyItemForgetClient(fetcher);
  const reviewed = panel.assessFamilyItemForget(await client.preview(owner.adultID, compartmentID, targetID), owner, targetID);
  const verified = await panel.confirmFamilyItemForget(client, reviewed, owner, true);
  assert.equal(verified.state, "verified");
  assert.deepEqual(calls.map((call) => call.path), [
    "/api/v1/family-sharing/v1/item-forget/preview",
    "/api/v1/family-sharing/v1/item-forget/preview",
    "/api/v1/family-sharing/v1/item-forget/confirm",
    "/api/v1/family-sharing/v1/item-forget/preview",
    "/api/v1/family-sharing/v1/me",
    "/api/v1/family-sharing/v1/sources/" + sourceID + "/references/" + sourceRef + "/status",
  ]);
  assert.deepEqual(JSON.parse(calls[2].init.body), {
    contract_version: panel.familyItemForgetContractVersion, preview: exact, confirmed: true,
  });
  assert.equal(calls[2].init.credentials, "same-origin");
  assert.equal(calls[2].init.cache, "no-store");
  assert.equal(calls[4].init.method, "GET");
});

test("lost confirmation is never retried; mounted panel begins read-only", async () => {
  const calls = [];
  const client = panel.createFamilyItemForgetClient(async (path) => {
    calls.push(path);
    throw new Error("synthetic lost response");
  });
  await assert.rejects(client.confirm(preview(), true), /outcome is unknown.*No automatic retry/);
  assert.deepEqual(calls, ["/api/v1/family-sharing/v1/item-forget/confirm"]);
  const mountedCalls = [];
  const mountedClient = {
    async preview() { mountedCalls.push("preview"); return preview(); },
    async confirm() { mountedCalls.push("confirm"); return result(); },
    async overview() { mountedCalls.push("overview"); return overview(); },
    async sourceStatus() { mountedCalls.push("sourceStatus"); return sourceStatus(); },
  };
  const html = renderToStaticMarkup(React.createElement(panel.FamilyItemForgetPanel, {
    owner, client: mountedClient, onForgot() {},
  }));
  assert.match(html, /Review exact synthetic family item removal/);
  assert.match(html, /Preview exact item, source, and shares/);
  assert.doesNotMatch(html, /Forget exact synthetic family item/);
  assert.deepEqual(mountedCalls, []);
});
