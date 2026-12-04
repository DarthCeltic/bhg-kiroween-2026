import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panel;
let family;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panel = await vite.ssrLoadModule("/src/components/FamilySourceForgetPanel.tsx");
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
});

after(async () => { await vite?.close(); });

const sourceID = "synth-source-001";
const sourceRef = "synth-reference-001";
const owner = {
  adultID: "adult-synth-owner",
  compartmentID: `fcomp_${"a".repeat(32)}`,
  familyRevision: 19,
  overviewCurrent: true,
};

function preview(overrides = {}) {
  return {
    adult_id: owner.adultID,
    compartment_id: owner.compartmentID,
    source_id: sourceID,
    source_ref: sourceRef,
    source_sha256: "b".repeat(64),
    store_id: "store-synth-exact",
    store_revision: 12,
    family_revision: owner.familyRevision,
    linked_item_ids: [`fitem_${"c".repeat(32)}`],
    active_grant_ids: [],
    pending_invitation_ids: [],
    ...overrides,
  };
}

function result(reviewed = preview(), overrides = {}) {
  return {
    source_id: reviewed.source_id,
    source_ref: reviewed.source_ref,
    source_removed: true,
    source_absent_from_active_store: true,
    linked_item_ids_retained: reviewed.linked_item_ids,
    store_revision: reviewed.store_revision + 1,
    scope: "active_store_only",
    backup_claim: "not_managed_or_verified",
    erasure_claim: "not_securely_erased",
    recipient_copies: "not_claimed_or_verified",
    ...overrides,
  };
}

function status(reviewed = preview(), overrides = {}) {
  return {
    adult_id: reviewed.adult_id,
    compartment_id: reviewed.compartment_id,
    source_id: reviewed.source_id,
    source_ref: reviewed.source_ref,
    store_id: reviewed.store_id,
    store_revision: reviewed.store_revision + 1,
    source_present: false,
    scope: "active_store_only",
    ...overrides,
  };
}

const targetItemID = `fitem_${"c".repeat(32)}`;
const siblingItemID = `fitem_${"d".repeat(32)}`;
const grantID = `fgrant_${"e".repeat(32)}`;
const siblingSourceID = "synth-sibling-source-002";
const siblingSourceRef = "synth-sibling-reference-002";

function siblingItem(overrides = {}) {
  return {
    id: siblingItemID, compartment_id: owner.compartmentID, title: "SYNTHETIC_CITED_SIBLING",
    body: "Synthetic sibling body, retained only for this owner.", content_sha256: "1".repeat(64),
    version: 1, created_at: "2026-11-08T00:00:00Z", updated_at: "2026-11-08T00:00:00Z",
    source_id: siblingSourceID, source_ref: siblingSourceRef, source_sha256: "2".repeat(64),
    citation_start_byte: 3, citation_end_byte: 19,
    citation_quote_sha256: "3".repeat(64), citation_sha256: "4".repeat(64), ...overrides,
  };
}

function journeyOverview(overrides = {}) {
  const sibling = siblingItem();
  return {
    contract_version: "bhg.family-sharing.v1", adult_id: owner.adultID, compartment_id: owner.compartmentID,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified", device_pairing: "not_qualified",
    revision: owner.familyRevision, sync_cursor: 0,
    items: [
      { id: targetItemID, compartment_id: owner.compartmentID, title: "SYNTHETIC_TARGET",
        content_sha256: "5".repeat(64), version: 1, created_at: "2026-11-08T00:00:00Z" },
      { id: sibling.id, compartment_id: sibling.compartment_id, title: sibling.title,
        content_sha256: sibling.content_sha256, version: sibling.version, created_at: sibling.created_at },
    ], devices: [], incoming_invitations: [], outgoing_invitations: [], incoming_grants: [],
    outgoing_grants: [{ id: grantID, invitation_id: `finvite_${"f".repeat(32)}`,
      sharer_adult_id: owner.adultID, recipient_adult_id: "adult-synth-recipient",
      compartment_id: owner.compartmentID, item_id: targetItemID, scope: "passport.item.read",
      purpose: "Synthetic target only", state: "revoked", granted_at: "2026-11-08T00:00:00Z",
      expires_at: "2026-11-09T00:00:00Z", revoked_at: "2026-11-08T00:01:00Z" }],
    ...overrides,
  };
}

function tabStorage() {
  const values = new Map();
  return {
    values,
    getItem(key) { return values.get(key) ?? null; },
    setItem(key, value) { values.set(key, value); },
    removeItem(key) { values.delete(key); },
  };
}

test("exact preview names active shares and blocks deletion until explicit revoke and cancel", async () => {
  const current = preview({
    active_grant_ids: [`fgrant_${"d".repeat(32)}`],
    pending_invitation_ids: [`finvite_${"e".repeat(32)}`],
  });
  const reviewed = panel.assessFamilySourceForget(current, owner, sourceID, sourceRef);
  assert.equal(reviewed.state, "reviewable");
  const html = renderToStaticMarkup(React.createElement(panel.FamilySourceForgetReviewCard, {
    assessment: reviewed, confirmed: true, busy: false,
    onConfirm() {}, onForget() { assert.fail("live share must block deletion"); },
  }));
  assert.match(html, /Active grants/);
  assert.match(html, /Pending invitations/);
  assert.match(html, new RegExp(current.active_grant_ids[0]));
  assert.match(html, new RegExp(current.pending_invitation_ids[0]));
  assert.match(html, /Revoke these exact grants/);
  assert.match(html, /Cancel these exact invitations/);
  assert.match(html, /Forget exact synthetic source row<\/button>/);
  assert.match(html, /disabled=""/);
  assert.match(html, /Family item bodies and citation quotes remain/);
  assert.match(html, /Secure erasure is not claimed/);
  assert.doesNotMatch(html, /Synthetic retained source contains/);

  const calls = [];
  const client = {
    async preview() { calls.push("preview"); return current; },
    async forget() { calls.push("forget"); return result(current); },
    async status() { calls.push("status"); return status(current); },
  };
  const blocked = await panel.confirmFamilySourceForget(client, reviewed, owner, true);
  assert.equal(blocked.state, "blocked");
  assert.deepEqual(calls, ["preview"], "live shares require existing explicit revoke/cancel actions");
});

test("changed source or share scope requires a fresh review before any POST", async () => {
  const reviewed = panel.assessFamilySourceForget(preview(), owner, sourceID, sourceRef);
  const calls = [];
  const client = {
    async preview() { calls.push("preview"); return preview({ store_revision: 13 }); },
    async forget() { calls.push("forget"); return result(); },
    async status() { calls.push("status"); return status(); },
  };
  const unchecked = await panel.confirmFamilySourceForget(client, reviewed, owner, false);
  assert.equal(unchecked.state, "blocked");
  assert.deepEqual(calls, [], "unchecked confirmation performs no network request");
  const changed = await panel.confirmFamilySourceForget(client, reviewed, owner, true);
  assert.equal(changed.state, "changed");
  assert.equal(changed.assessment.preview.store_revision, 13);
  assert.deepEqual(calls, ["preview"], "changed review is read-only");
  assert.equal(panel.assessFamilySourceForget(preview({ adult_id: "adult-synth-other" }), owner, sourceID, sourceRef).state, "blocked");
});

test("one confirmed POST is verified by separate source-absence readback", async () => {
  const exact = preview();
  const reviewed = panel.assessFamilySourceForget(exact, owner, sourceID, sourceRef);
  const calls = [];
  const client = {
    async preview(id, ref) { calls.push(["preview", id, ref]); return exact; },
    async forget(value, confirmed) { calls.push(["forget", value, confirmed]); return result(exact); },
    async status(id, ref) { calls.push(["status", id, ref]); return status(exact); },
  };
  const verified = await panel.confirmFamilySourceForget(client, reviewed, owner, true);
  assert.equal(verified.state, "verified");
  assert.equal(verified.status.source_present, false);
  assert.equal(verified.result.erasure_claim, "not_securely_erased");
  assert.deepEqual(calls, [
    ["preview", sourceID, sourceRef],
    ["forget", exact, true],
    ["status", sourceID, sourceRef],
  ]);
  const html = renderToStaticMarkup(React.createElement(panel.FamilySourceForgetReadback, { outcome: verified }));
  assert.match(html, /Exact synthetic source removal readback/);
  assert.match(html, /Selected source row absent from this active store/);
  assert.match(html, new RegExp(sourceID));
  assert.match(html, new RegExp(sourceRef));
  assert.match(html, new RegExp(exact.linked_item_ids[0]));
  assert.match(html, /does not verify sibling sources, recipient-held copies, or backups/);
  assert.doesNotMatch(html, /Synthetic retained source contains/);
  const mismatched = renderToStaticMarkup(React.createElement(panel.FamilySourceForgetReadback, {
    outcome: { ...verified, status: status(exact, { source_ref: "synth-wrong-reference" }) },
  }));
  assert.match(mismatched, /no longer matches this review/);
  assert.doesNotMatch(mismatched, /Selected source row absent/);
  const misleading = { ...client, async status() { return status(exact, { source_present: true }); } };
  await assert.rejects(panel.confirmFamilySourceForget(misleading, reviewed, owner, true), /not verified absent/);
  const unreadable = { ...client, async status() { throw new Error("synthetic read failure"); } };
  await assert.rejects(panel.confirmFamilySourceForget(unreadable, reviewed, owner, true), /outcome is unverified/);
});

test("client sends only exact authenticated-session routes and never retries a lost POST", async () => {
  const exact = preview();
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push({ path, init });
    if (init.method === "POST") throw new Error("synthetic lost response");
    const field = path.endsWith("/preview") ? "preview" : "status";
    return new Response(JSON.stringify({ contract_version: panel.familySourceForgetContractVersion, [field]: field === "preview" ? exact : status(exact) }), {
      status: 200, headers: { "Content-Type": "application/json" },
    });
  };
  const client = panel.createFamilySourceForgetClient(fetcher);
  assert.deepEqual(await client.preview(sourceID, sourceRef), exact);
  await assert.rejects(client.forget(exact, true), /outcome is unknown and no automatic retry was sent/);
  assert.equal(calls.length, 2, "lost write response is not retried or converted into a success claim");
  assert.equal(calls[0].path, `/api/v1/family-sharing/v1/sources/${sourceID}/references/${sourceRef}/forget/preview`);
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(calls[1].init.method, "POST");
  assert.deepEqual(JSON.parse(calls[1].init.body), {
    contract_version: panel.familySourceForgetContractVersion,
    preview: exact,
    confirm_exact_source_forget: true,
  });
  const readback = await panel.checkFamilySourceStatus(client, owner, sourceID, sourceRef, exact.store_id);
  assert.equal(readback.source_present, false);
  assert.equal(calls.length, 3);
  assert.equal(calls[2].init.method, "GET", "the owner can independently check status without replaying the POST");
  assert.equal(calls[2].path, `/api/v1/family-sharing/v1/sources/${sourceID}/references/${sourceRef}/status`);
  await assert.rejects(panel.checkFamilySourceStatus(client, owner, sourceID, sourceRef, "another-store"), /could not be verified/);
});

test("lost source-forget response leaves a redacted tab reference for read-only reload recovery", async () => {
  const exact = preview();
  const reviewed = panel.assessFamilySourceForget(exact, owner, sourceID, sourceRef);
  const storage = tabStorage();
  const calls = [];
  const client = {
    async preview() { calls.push("preview"); return exact; },
    async forget() { calls.push("forget"); throw new Error("synthetic response lost after service write"); },
    async status() { calls.push("status"); return status(exact); },
  };
  await assert.rejects(panel.confirmFamilySourceForget(client, reviewed, owner, true, (fresh) => {
    panel.rememberFamilySourceForgetRecoveryIntent(storage, owner, fresh);
  }), /synthetic response lost/);
  assert.deepEqual(calls, ["preview", "forget"]);
  const stored = [...storage.values.values()][0];
  assert.deepEqual(JSON.parse(stored), {
    schema_version: 1,
    adult_id: owner.adultID,
    compartment_id: owner.compartmentID,
    source_id: sourceID,
    source_ref: sourceRef,
    store_id: exact.store_id,
  });
  assert.doesNotMatch(stored, new RegExp(exact.source_sha256));
  assert.doesNotMatch(stored, /source_bytes|quote|body|linked_item_ids|recipient/);

  const reloadedIntent = panel.readFamilySourceForgetRecoveryIntent(storage, owner);
  const recovered = await panel.checkSavedFamilySourceStatus(client, storage, owner);
  assert.equal(recovered.source_present, false);
  assert.deepEqual(calls, ["preview", "forget", "status"], "reload recovery reads status and never repeats deletion");
  const html = renderToStaticMarkup(React.createElement(panel.FamilySourceForgetRecoveryCard, {
    intent: reloadedIntent, status: recovered, busy: false, onCheck() {}, onDiscard() {},
  }));
  assert.match(html, /Recover an exact source status check from this tab/);
  assert.match(html, /Check saved exact source status/);
  assert.match(html, /exact source row is absent/);
  assert.match(html, /does not establish which request caused the state/);
  assert.match(html, /secure erasure is not claimed/);
  assert.doesNotMatch(html, new RegExp(exact.source_sha256));
});

test("saved recovery rejects another adult, wrong store, and corrupted tab state without a write", async () => {
  const exact = preview();
  const reviewed = panel.assessFamilySourceForget(exact, owner, sourceID, sourceRef);
  const storage = tabStorage();
  const calls = [];
  const client = {
    async preview() { calls.push("preview"); return exact; },
    async forget() { calls.push("forget"); return result(exact); },
    async status() { calls.push("status"); return status(exact, { store_id: "store-synth-other" }); },
  };
  panel.rememberFamilySourceForgetRecoveryIntent(storage, owner, exact);
  await assert.rejects(panel.checkSavedFamilySourceStatus(client, storage, { ...owner, adultID: "adult-synth-other" }), /another adult or compartment/);
  assert.deepEqual(calls, []);
  await assert.rejects(panel.checkSavedFamilySourceStatus(client, storage, owner), /could not be verified/);
  assert.deepEqual(calls, ["status"]);

  storage.setItem([...storage.values.keys()][0], JSON.stringify({ ...JSON.parse([...storage.values.values()][0]), source_bytes: "synthetic forbidden bytes" }));
  await assert.rejects(panel.checkSavedFamilySourceStatus(client, storage, owner), /saved tab check is invalid/);
  assert.deepEqual(calls, ["status"], "malformed session data never triggers a network read");
  await assert.rejects(panel.confirmFamilySourceForget(client, reviewed, owner, true, (fresh) => {
    panel.rememberFamilySourceForgetRecoveryIntent(storage, owner, fresh);
  }), /saved tab check is invalid/);
  assert.deepEqual(calls, ["status", "preview"], "invalid session data blocks POST after a fresh preview");
});

test("an unsaved or different pending source cannot silently replace an exact recovery reference", async () => {
  const exact = preview();
  const reviewed = panel.assessFamilySourceForget(exact, owner, sourceID, sourceRef);
  const calls = [];
  const client = {
    async preview() { calls.push("preview"); return exact; },
    async forget() { calls.push("forget"); return result(exact); },
    async status() { calls.push("status"); return status(exact); },
  };
  await assert.rejects(panel.confirmFamilySourceForget(client, reviewed, owner, true, () => {
    panel.rememberFamilySourceForgetRecoveryIntent(null, owner, exact);
  }), /saved tab check is required/);
  assert.deepEqual(calls, ["preview"]);
  await assert.rejects(panel.confirmFamilySourceForget(client, reviewed, owner, true, (fresh) => {
    panel.rememberFamilySourceForgetRecoveryIntent({ getItem() { return null; }, setItem() {}, removeItem() {} }, owner, fresh);
  }), /not retained in this tab/);
  assert.deepEqual(calls, ["preview", "preview"], "a failed tab readback blocks POST");
  const storage = tabStorage();
  panel.rememberFamilySourceForgetRecoveryIntent(storage, owner, preview({ source_id: "synth-prior-source" }));
  await assert.rejects(panel.confirmFamilySourceForget(client, reviewed, owner, true, (fresh) => {
    panel.rememberFamilySourceForgetRecoveryIntent(storage, owner, fresh);
  }), /prior exact saved tab check/);
  assert.deepEqual(calls, ["preview", "preview", "preview"]);
  assert.equal(panel.readFamilySourceForgetRecoveryIntent(storage, owner).source_id, "synth-prior-source");
});

test("fresh app session reads retained cited-source statuses without tab state or a repeat write", async () => {
  const target = status(preview(), { store_revision: 25, source_present: false });
  const sibling = status(preview(), {
    source_id: "synth-source-002", source_ref: "synth-reference-002", store_revision: 25, source_present: true,
  });
  const calls = [];
  const client = panel.createFamilySourceForgetClient(async (path, init) => {
    calls.push([path, init.method, init.cache, init.credentials]);
    return new Response(JSON.stringify({ contract_version: panel.familySourceForgetContractVersion, cited_sources: [target, sibling] }), {
      status: 200, headers: { "Content-Type": "application/json" },
    });
  });
  const statuses = await panel.readFamilyCitedSourceStatuses(client, owner);
  assert.deepEqual(statuses, [target, sibling]);
  assert.deepEqual(calls, [["/api/v1/family-sharing/v1/sources/cited-status", "GET", "no-store", "same-origin"]]);
  const html = renderToStaticMarkup(React.createElement(panel.FamilyCitedSourceStatusList, {
    statuses,
  }));
  assert.match(html, /Protected cited-source status after restart/);
  assert.match(html, new RegExp(sourceID));
  assert.match(html, /synth-source-002/);
  assert.match(html, /absent.*active store/);
  assert.match(html, /present.*active store/);
  assert.match(html, /not a deletion receipt or proof of what caused it/);
  assert.match(html, /Secure erasure is not claimed/);
  assert.doesNotMatch(html, /source_bytes|citation_quote|synthetic private body/);
});

test("cited-source recovery refuses mixed owners, stores, duplicate references, and stale overview", async () => {
  const target = status();
  const sibling = status(preview(), { source_id: "synth-source-002", source_ref: "synth-reference-002" });
  const calls = [];
  const client = (cited) => ({ async listCitedStatuses() { calls.push("list"); return cited; } });
  await assert.rejects(panel.readFamilyCitedSourceStatuses(client([target]), { ...owner, overviewCurrent: false }), /Refresh this authenticated adult/);
  assert.deepEqual(calls, []);
  await assert.rejects(panel.readFamilyCitedSourceStatuses(client([target, { ...sibling, adult_id: "adult-synth-other" }]), owner), /does not match/);
  await assert.rejects(panel.readFamilyCitedSourceStatuses(client([target, { ...sibling, store_id: "store-synth-other" }]), owner), /does not match/);
  await assert.rejects(panel.readFamilyCitedSourceStatuses(client([target, target]), owner), /ambiguous reference/);
  await assert.rejects(panel.readFamilyCitedSourceStatuses(client([{ ...target, source_bytes: "synthetic hidden bytes" }]), owner), /unexpected fields/);
  assert.equal(calls.length, 4);
});

test("fresh owner session correlates absent target, intact cited sibling, and revoked grant with reads only", async () => {
  const calls = [];
  const current = journeyOverview();
  const sibling = siblingItem();
  const client = {
    async listCitedStatuses() {
      calls.push("cited-status GET");
      return [status(preview(), { store_revision: 25 }),
        status(preview(), { source_id: siblingSourceID, source_ref: siblingSourceRef,
          store_revision: 25, source_present: true })];
    },
  };
  const journey = {
    async overview() { calls.push("overview GET"); return current; },
    async item(compartment, itemID) {
      calls.push(`item GET ${compartment}/${itemID}`);
      if (itemID === targetItemID) throw new family.FamilySharingError(503, "Synthetic missing source custody");
      return sibling;
    },
  };
  const recovered = await panel.readFamilySourceForgetJourney(client, journey, owner,
    sourceID, sourceRef, targetItemID, siblingItemID, grantID);
  assert.deepEqual(calls, ["overview GET", `item GET ${owner.compartmentID}/${targetItemID}`,
    `item GET ${owner.compartmentID}/${siblingItemID}`, "cited-status GET", "overview GET", "cited-status GET", "overview GET"]);
  assert.equal(recovered.targetSource.source_present, false);
  assert.equal(recovered.siblingSource.source_present, true);
  assert.equal(recovered.siblingCitationDigest, sibling.citation_sha256);
  assert.equal(recovered.revokedGrantID, grantID);
  const html = renderToStaticMarkup(React.createElement(panel.FamilySourceForgetJourneyCard,
    { readback: recovered, owner: { ...owner, familyRevision: current.revision } }));
  assert.match(html, /Selected source absent; cited sibling recovered/);
  assert.match(html, new RegExp(targetItemID));
  assert.match(html, new RegExp(siblingItemID));
  assert.match(html, new RegExp(sibling.citation_sha256));
  assert.match(html, new RegExp(grantID));
  assert.match(html, /did not delete the item body or citation metadata/);
  assert.match(html, /recipient.*separate session/);
  assert.doesNotMatch(html, new RegExp(sibling.body));
  assert.doesNotMatch(html, /Synthetic missing source custody/);
  assert.doesNotMatch(html, /source_bytes|citation_quote|securely erased/);
});

test("source journey rejects a sibling custody change after the final family overview read", async () => {
  const calls = [];
  let statusReads = 0;
  const current = journeyOverview();
  const sibling = siblingItem();
  const client = {
    async listCitedStatuses() {
      calls.push("cited-status GET");
      statusReads += 1;
      const storeRevision = statusReads === 1 ? 25 : 26;
      return [status(preview(), { store_revision: storeRevision }),
        status(preview(), { source_id: siblingSourceID, source_ref: siblingSourceRef,
          store_revision: storeRevision, source_present: statusReads === 1 })];
    },
  };
  const journey = {
    async overview() { calls.push("overview GET"); return current; },
    async item(_compartment, itemID) {
      calls.push(`item GET ${itemID}`);
      if (itemID === targetItemID) throw new family.FamilySharingError(503, "Synthetic missing source custody");
      return sibling;
    },
  };
  await assert.rejects(panel.readFamilySourceForgetJourney(client, journey, owner,
    sourceID, sourceRef, targetItemID, siblingItemID, grantID), /source store changed during/);
  assert.deepEqual(calls, ["overview GET", `item GET ${targetItemID}`, `item GET ${siblingItemID}`,
    "cited-status GET", "overview GET", "cited-status GET"]);
});

test("source journey rejects recipient re-grant during the final source-status read", async () => {
  const calls = [];
  const sibling = siblingItem();
  let current = journeyOverview();
  let statusReads = 0;
  const client = {
    async listCitedStatuses() {
      calls.push("cited-status GET");
      if (++statusReads === 2) {
        current = journeyOverview({ revision: owner.familyRevision + 1,
          outgoing_grants: [...current.outgoing_grants, {
            ...current.outgoing_grants[0], id: `fgrant_${"9".repeat(32)}`,
            state: "active", revoked_at: undefined,
          }] });
      }
      return [status(preview(), { store_revision: 25 }),
        status(preview(), { source_id: siblingSourceID, source_ref: siblingSourceRef,
          store_revision: 25, source_present: true })];
    },
  };
  const journey = {
    async overview() { calls.push("overview GET"); return current; },
    async item(compartment, itemID) {
      calls.push(`item GET ${itemID}`);
      assert.equal(compartment, owner.compartmentID, "the readback cannot query a recipient compartment");
      if (itemID === targetItemID) throw new family.FamilySharingError(503, "Synthetic missing source custody");
      return sibling;
    },
  };
  await assert.rejects(panel.readFamilySourceForgetJourney(client, journey, owner,
    sourceID, sourceRef, targetItemID, siblingItemID, grantID), /family item or revoked-grant state changed during the final source check/);
  assert.deepEqual(calls, ["overview GET", `item GET ${targetItemID}`, `item GET ${siblingItemID}`,
    "cited-status GET", "overview GET", "cited-status GET", "overview GET"]);
  assert.ok(calls.every((call) => call.includes("GET")), "the stale consent readback sends no write");
});

test("source journey fails closed on active grant, wrong owner, missing sibling citation, and changed readback", async () => {
  const calls = [];
  let first = journeyOverview();
  let last = first;
  let sibling = siblingItem();
  let statuses = [status(preview(), { store_revision: 25 }),
    status(preview(), { source_id: siblingSourceID, source_ref: siblingSourceRef,
      store_revision: 25, source_present: true })];
  const client = { async listCitedStatuses() { calls.push("status"); return statuses; } };
  let reads = 0;
  const journey = {
    async overview() { calls.push("overview"); return ++reads % 2 ? first : last; },
    async item(_compartment, itemID) {
      calls.push("item");
      if (itemID === targetItemID) throw new family.FamilySharingError(503, "Synthetic missing source custody");
      return sibling;
    },
  };
  const verify = () => panel.readFamilySourceForgetJourney(client, journey, owner,
    sourceID, sourceRef, targetItemID, siblingItemID, grantID);
  await assert.rejects(panel.readFamilySourceForgetJourney(client, journey, { ...owner, overviewCurrent: false },
    sourceID, sourceRef, targetItemID, siblingItemID, grantID), /Select one exact target/);
  assert.deepEqual(calls, []);
  first = journeyOverview({ adult_id: "adult-synth-other" }); last = first; reads = 0;
  await assert.rejects(verify(), /adult, compartment, or family revision differs/);
  assert.deepEqual(calls, ["overview"]);
  calls.length = 0; reads = 0;
  first = journeyOverview({ outgoing_grants: journeyOverview().outgoing_grants.map((grant) => ({ ...grant, state: "active" })) }); last = first;
  await assert.rejects(verify(), /revoked recipient grant is not/);
  assert.deepEqual(calls, ["overview"]);
  calls.length = 0; reads = 0;
  const revoked = journeyOverview().outgoing_grants[0];
  first = journeyOverview({ outgoing_grants: [revoked, { ...revoked,
    id: `fgrant_${"9".repeat(32)}`, state: "active", revoked_at: undefined }] }); last = first;
  await assert.rejects(verify(), /former recipient has a current grant/);
  assert.deepEqual(calls, ["overview"], "a current re-grant blocks item and source reads");
  calls.length = 0; reads = 0; first = journeyOverview(); last = first;
  sibling = siblingItem({ citation_sha256: "" });
  await assert.rejects(verify(), /exact current citation could not be recovered/);
  assert.deepEqual(calls, ["overview", "item", "item"]);
  calls.length = 0; reads = 0; sibling = siblingItem();
  statuses = [status(preview(), { source_present: true, store_revision: 25 }), statuses[1]];
  await assert.rejects(verify(), /absence and sibling source presence/);
  assert.deepEqual(calls, ["overview", "item", "item", "status"]);
  calls.length = 0; reads = 0;
  statuses = [status(preview(), { store_revision: 25 }), statuses[1]];
  last = journeyOverview({ revision: first.revision + 1 });
  await assert.rejects(verify(), /changed during the read-only check/);
  assert.deepEqual(calls, ["overview", "item", "item", "status", "overview"]);
});

test("a refreshed family overview retains the last source check as historical until exact status is re-read", () => {
  const reviewed = panel.assessFamilySourceForget(preview(), owner, sourceID, sourceRef);
  const verified = { state: "verified", assessment: reviewed, result: result(), status: status(), message: "Synthetic verified" };
  assert.equal(panel.familySourceForgetReadbackIsCurrent(verified, owner, null), true);
  const refreshed = { ...owner, familyRevision: owner.familyRevision + 1 };
  assert.equal(panel.familySourceForgetReadbackIsCurrent(verified, refreshed, null), false);
  const historical = renderToStaticMarkup(React.createElement(panel.FamilySourceForgetReadback,
    { outcome: verified, current: false }));
  assert.match(historical, /Last checked selected source row absent/);
  assert.match(historical, /family overview changed after this check/);
  assert.equal(panel.familySourceForgetReadbackIsCurrent(verified, refreshed, status()), true);
  assert.equal(panel.familySourceForgetReadbackIsCurrent(verified, refreshed, status(preview(), { source_present: true })), false);
  assert.equal(panel.familySourceForgetReadbackIsCurrent(verified, { ...refreshed, adultID: "adult-synth-other" }, status()), false);
});

test("mounted source panel is read-only until an explicit review", () => {
  const calls = [];
  const client = {
    async preview() { calls.push("preview"); return preview(); },
    async forget() { calls.push("forget"); return result(); },
    async status() { calls.push("status"); return status(); },
  };
  const html = renderToStaticMarkup(React.createElement(panel.FamilySourceForgetPanel, {
    owner, suggestedSource: { sourceID, sourceRef }, client, onForgot() {},
  }));
  assert.match(html, /Review exact synthetic source removal/);
  assert.match(html, /Preview exact source and share state/);
  assert.match(html, /Check exact source status/);
  assert.match(html, /Read protected cited-source status after restart/);
  assert.match(html, /Read-only source, sibling, and grant check after restart/);
  assert.match(html, /Read exact active-store state/);
  assert.doesNotMatch(html, /Forget exact synthetic source row/);
  assert.deepEqual(calls, []);
});
