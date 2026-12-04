import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let mountedVite;
let source;
let targetReview;
let family;
let mountedSource;
let mountedFamily;

const mountedReactPlugin = {
  name: "family-source-forget-mounted-test-react",
  enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0family-source-mounted-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0family-source-mounted-jsx";
    return null;
  },
  load(id) {
    if (id === "\0family-source-mounted-react") return [
      "const host = () => globalThis.__familySourceMountedHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function lazy() { return () => null; }",
      "export function Suspense({ children }) { return children ?? null; }",
    ].join("\n");
    if (id === "\0family-source-mounted-jsx") return [
      "export const Fragment = Symbol.for('react.fragment');",
      "const element = (type, props, key) => ({ type, props: props || {}, key });",
      "export const jsx = element; export const jsxs = element; export const jsxDEV = element;",
    ].join("\n");
    return null;
  },
};

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  source = await vite.ssrLoadModule("/src/components/FamilySourceForgetPanel.tsx");
  targetReview = await vite.ssrLoadModule("/src/components/FamilySourceForgetTargetReview.tsx");
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
  mountedVite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    ssr: { noExternal: true }, server: { middlewareMode: true, ws: false },
    plugins: [mountedReactPlugin],
  });
  mountedSource = await mountedVite.ssrLoadModule("/src/components/FamilySourceForgetPanel.tsx");
  mountedFamily = await mountedVite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
});
after(async () => { await mountedVite?.close(); await vite?.close(); });

const api = "/api/v1/family-sharing/v1";
const ownerID = "adult-synth-cited-owner";
const recipientID = "adult-synth-cited-recipient";
const ownerCompartment = `fcomp_${"a".repeat(32)}`;
const recipientCompartment = `fcomp_${"b".repeat(32)}`;
const targetID = `fitem_${"c".repeat(32)}`;
const siblingID = `fitem_${"d".repeat(32)}`;
const grantID = `fgrant_${"e".repeat(32)}`;
const invitationID = `finvite_${"f".repeat(32)}`;
const sourceID = "synth-cited-target-source";
const sourceRef = "synth-cited-target-reference";
const siblingSourceID = "synth-cited-sibling-source";
const siblingSourceRef = "synth-cited-sibling-reference";
const sourceDigest = "1".repeat(64);

const sha256 = (value) => createHash("sha256").update(value).digest("hex");
const itemDigest = (title, body) => sha256(`${title}\0${body}`);
const summarize = ({ id, compartment_id, title, content_sha256, version, created_at }) =>
  ({ id, compartment_id, title, content_sha256, version, created_at });
const json = (value, status = 200) => Response.json(value, { status });

function fixture() {
  const owner = { adultID: ownerID, compartmentID: ownerCompartment, familyRevision: 7, overviewCurrent: true };
  const target = {
    id: targetID, compartment_id: ownerCompartment, title: "SYNTHETIC_CITED_TARGET",
    body: "Synthetic target wording stays in the protected snapshot.", version: 1,
    created_at: "2026-11-08T00:00:00Z", updated_at: "2026-11-08T00:00:00Z",
    source_id: sourceID, source_ref: sourceRef, source_sha256: sourceDigest,
    citation_start_byte: 4, citation_end_byte: 20,
    citation_quote_sha256: "2".repeat(64), citation_sha256: "3".repeat(64),
  };
  target.content_sha256 = itemDigest(target.title, target.body);
  const sibling = {
    id: siblingID, compartment_id: ownerCompartment, title: "SYNTHETIC_CITED_SIBLING",
    body: "Synthetic sibling wording remains readable after the reopen.", version: 1,
    created_at: "2026-11-08T00:00:00Z", updated_at: "2026-11-08T00:00:00Z",
    source_id: siblingSourceID, source_ref: siblingSourceRef, source_sha256: "4".repeat(64),
    citation_start_byte: 8, citation_end_byte: 23,
    citation_quote_sha256: "5".repeat(64), citation_sha256: "6".repeat(64),
  };
  sibling.content_sha256 = itemDigest(sibling.title, sibling.body);
  const grant = {
    id: grantID, invitation_id: invitationID, sharer_adult_id: ownerID,
    recipient_adult_id: recipientID, compartment_id: ownerCompartment, item_id: targetID,
    scope: "passport.item.read", purpose: "Synthetic exact citation review", state: "revoked",
    granted_at: "2026-11-08T00:00:00Z", expires_at: "2026-11-09T00:00:00Z",
    revoked_at: "2026-11-08T00:01:00Z",
  };
  const invitation = {
    id: invitationID, grant_id: grantID, state: "accepted", sharer_adult_id: ownerID,
    recipient_adult_id: recipientID, compartment_id: ownerCompartment,
    item_id: targetID, item_title: target.title, item_version: target.version,
    item_content_sha256: target.content_sha256, scope: grant.scope, purpose: grant.purpose,
    created_at: "2026-11-08T00:00:00Z", expires_at: grant.expires_at,
  };
  const baseOverview = {
    contract_version: "bhg.family-sharing.v1",
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified",
    device_pairing: "not_qualified", sync_cursor: 0, devices: [],
    incoming_invitations: [], outgoing_invitations: [], incoming_grants: [], outgoing_grants: [],
  };
  const ownerOverview = { ...baseOverview, adult_id: ownerID, compartment_id: ownerCompartment,
    revision: owner.familyRevision, items: [summarize(target), summarize(sibling)], outgoing_grants: [grant] };
  const recipientOverview = { ...baseOverview, adult_id: recipientID, compartment_id: recipientCompartment,
    revision: 4, items: [], incoming_invitations: [invitation], incoming_grants: [grant] };
  const preview = {
    adult_id: ownerID, compartment_id: ownerCompartment, source_id: sourceID,
    source_ref: sourceRef, source_sha256: sourceDigest, store_id: "store-synth-cited",
    store_revision: 12, family_revision: owner.familyRevision, linked_item_ids: [targetID],
    active_grant_ids: [], pending_invitation_ids: [],
  };
  return { owner, target, sibling, grant, invitation, ownerOverview, recipientOverview, preview };
}

function sameDependencies(left, right) {
  return Array.isArray(left) && Array.isArray(right) && left.length === right.length &&
    left.every((value, index) => Object.is(value, right[index]));
}

function createMountedHost(props) {
  const slots = [];
  let cursor = 0;
  let effects = [];
  const host = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { kind: "state", value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => { slots[index].value = typeof next === "function" ? next(slots[index].value) : next; }];
    },
    useRef(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { kind: "ref", value: { current: initial } };
      return slots[index].value;
    },
    useEffect(effect, dependencies) {
      const index = cursor++;
      if (!slots[index] || !sameDependencies(slots[index].dependencies, dependencies)) {
        slots[index] = { kind: "effect", dependencies };
        effects.push(effect);
      }
    },
    render() {
      cursor = 0;
      globalThis.__familySourceMountedHookHost = host;
      return resolveMountedTree(mountedSource.FamilySourceForgetPanel(props));
    },
    async runEffects() {
      const pending = effects;
      effects = [];
      for (const effect of pending) effect();
      await flushMountedWork();
    },
  };
  return host;
}

function resolveMountedTree(node) {
  if (node == null || typeof node === "boolean" || typeof node === "string" || typeof node === "number") return node;
  if (Array.isArray(node)) return node.map(resolveMountedTree);
  if (node.type === Symbol.for("react.fragment")) return resolveMountedTree(node.props?.children);
  if (typeof node.type === "function") return resolveMountedTree(node.type(node.props ?? {}));
  return { ...node, props: { ...node.props, children: resolveMountedTree(node.props?.children) } };
}

function mountedText(node) {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(mountedText).join("");
  return mountedText(node.props?.children);
}

function mountedNode(root, predicate) {
  if (root == null || typeof root !== "object") return null;
  if (Array.isArray(root)) {
    for (const child of root) {
      const found = mountedNode(child, predicate);
      if (found) return found;
    }
    return null;
  }
  if (predicate(root)) return root;
  return mountedNode(root.props?.children, predicate);
}

async function flushMountedWork() {
  for (let turn = 0; turn < 10; turn += 1) await new Promise((resolve) => setImmediate(resolve));
}

test("Family screen reviews one cited target, forgets its source, and recovers sibling plus recipient denial", async () => {
  const data = fixture();
  const calls = [];
  let sourcePresent = true;
  let storeRevision = data.preview.store_revision;
  const ownerFetcher = (session) => async (path, init) => {
    const route = String(path);
    calls.push([session, init.method, route]);
    if (route === `${api}/me`) return json(data.ownerOverview);
    if (route.endsWith(`/items/${targetID}`) && init.method === "GET") {
      return sourcePresent ? json({ contract_version: family.familySharingContractVersion,
        item: data.target, access: "owner_compartment" }) : json({ error: "source unavailable" }, 503);
    }
    if (route.endsWith(`/items/${siblingID}`) && init.method === "GET") {
      return json({ contract_version: family.familySharingContractVersion,
        item: data.sibling, access: "owner_compartment" });
    }
    const sourcePath = `${api}/sources/${sourceID}/references/${sourceRef}`;
    if (route === `${sourcePath}/forget/preview` && init.method === "GET") {
      return json({ contract_version: source.familySourceForgetContractVersion, preview: data.preview });
    }
    if (route === `${sourcePath}/forget` && init.method === "POST") {
      assert.deepEqual(JSON.parse(init.body), {
        contract_version: source.familySourceForgetContractVersion,
        preview: data.preview, confirm_exact_source_forget: true,
      });
      sourcePresent = false;
      storeRevision += 1;
      return json({ contract_version: source.familySourceForgetContractVersion, result: {
        source_id: sourceID, source_ref: sourceRef, source_removed: true,
        source_absent_from_active_store: true, linked_item_ids_retained: [targetID],
        store_revision: storeRevision, scope: "active_store_only",
        backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
        recipient_copies: "not_claimed_or_verified",
      } });
    }
    if (route === `${sourcePath}/status` && init.method === "GET") {
      return json({ contract_version: source.familySourceForgetContractVersion, status: {
        adult_id: ownerID, compartment_id: ownerCompartment, source_id: sourceID,
        source_ref: sourceRef, store_id: data.preview.store_id,
        store_revision: storeRevision, source_present: sourcePresent, scope: "active_store_only",
      } });
    }
    if (route === `${api}/sources/cited-status` && init.method === "GET") {
      return json({ contract_version: source.familySourceForgetContractVersion, cited_sources: [
        { adult_id: ownerID, compartment_id: ownerCompartment, source_id: sourceID,
          source_ref: sourceRef, store_id: data.preview.store_id, store_revision: storeRevision,
          source_present: sourcePresent, scope: "active_store_only" },
        { adult_id: ownerID, compartment_id: ownerCompartment, source_id: siblingSourceID,
          source_ref: siblingSourceRef, store_id: data.preview.store_id, store_revision: storeRevision,
          source_present: true, scope: "active_store_only" },
      ] });
    }
    throw new Error(`unexpected owner route ${route}`);
  };
  const initialFetch = ownerFetcher("owner-before");
  const sourceClient = source.createFamilySourceForgetClient(initialFetch);
  const journey = source.createFamilySourceForgetJourneyClient(initialFetch);
  const mountedHTML = renderToStaticMarkup(React.createElement(source.FamilySourceForgetPanel, {
    owner: data.owner, client: sourceClient, journeyClient: journey,
    recoveryStorage: null, onForgot() {},
  }));
  assert.match(mountedHTML, /Review one cited target before source removal/);
  assert.match(mountedHTML, /Review exact cited target before source removal/);
  assert.match(mountedHTML, /Read-only source, sibling, and grant check after restart/);
  assert.equal(calls.length, 0, "the mounted Family screen does not read or delete automatically");
  const assessment = source.assessFamilySourceForget(await sourceClient.preview(sourceID, sourceRef),
    data.owner, sourceID, sourceRef);
  const reviewed = await targetReview.reviewFamilySourceForgetTarget(journey, data.owner, assessment,
    targetID, siblingID, grantID);
  const reviewedHTML = renderToStaticMarkup(React.createElement(targetReview.FamilySourceForgetTargetReviewCard,
    { review: reviewed, owner: data.owner, assessment }));
  assert.match(reviewedHTML, /One cited target and independent sibling reviewed/);
  assert.match(reviewedHTML, new RegExp(data.target.citation_sha256));
  assert.match(reviewedHTML, new RegExp(data.sibling.citation_sha256));
  assert.match(reviewedHTML, /only source row selected for removal/);
  assert.match(reviewedHTML, /recipient.*separate authenticated Family session/);
  assert.doesNotMatch(reviewedHTML, new RegExp(data.target.body));
  assert.doesNotMatch(reviewedHTML, new RegExp(data.sibling.body));

  const confirmed = await source.confirmFamilySourceForget(sourceClient, assessment, data.owner, true);
  assert.equal(confirmed.state, "verified");
  assert.equal(confirmed.status.source_present, false);
  assert.equal(calls.filter(([, method]) => method === "POST").length, 1);
  const readbackHTML = renderToStaticMarkup(React.createElement(source.FamilySourceForgetReadback,
    { outcome: confirmed }));
  assert.match(readbackHTML, /Selected source row absent from this active store/);
  assert.match(readbackHTML, /Linked family items retained: 1/);
  assert.match(readbackHTML, /recipient-held copies, or backups/);

  // A new UI client after a synthetic session restart uses GETs only. The tagged Go test
  // separately proves real SQLCipher close/reopen against the same service API contract.
  const reopenedFetch = ownerFetcher("owner-reopened");
  const recovered = await source.readFamilySourceForgetJourney(
    source.createFamilySourceForgetClient(reopenedFetch),
    source.createFamilySourceForgetJourneyClient(reopenedFetch), data.owner,
    sourceID, sourceRef, targetID, siblingID, grantID);
  const recoveredHTML = renderToStaticMarkup(React.createElement(source.FamilySourceForgetJourneyCard,
    { readback: recovered, owner: data.owner }));
  assert.match(recoveredHTML, /Selected source absent; cited sibling recovered/);
  assert.match(recoveredHTML, new RegExp(data.sibling.citation_sha256));
  assert.match(recoveredHTML, /did not delete the item body or citation metadata/);
  assert.equal(calls.filter(([session, method]) => session === "owner-reopened" && method !== "GET").length, 0);

  const recipientCalls = [];
  const recipientFetch = async (path, init) => {
    recipientCalls.push([String(path), init.method]);
    if (String(path) === `${api}/me`) return json(data.recipientOverview);
    if (String(path) === `${api}/grants/${grantID}/items/${targetID}`) return json({ error: "not found" }, 404);
    throw new Error("unexpected recipient route");
  };
  const recipientOverview = await family.loadFamilySharingOverview(recipientFetch);
  const denial = await family.verifyRevokedRecipientReadDenied(
    data.grant, data.invitation, recipientOverview, true, recipientFetch);
  const denialHTML = renderToStaticMarkup(React.createElement(family.FamilyRevokedRecipientDenialReceipt,
    { denial }));
  assert.match(denialHTML, /returned 404 after a fresh permission read/);
  assert.match(denialHTML, /does not erase recipient-held copies/);
  assert.deepEqual(recipientCalls, [
    [`${api}/me`, "GET"], [`${api}/me`, "GET"],
    [`${api}/grants/${grantID}/items/${targetID}`, "GET"], [`${api}/me`, "GET"],
  ]);
  assert.doesNotMatch(`${reviewedHTML}${readbackHTML}${recoveredHTML}${denialHTML}`,
    /Synthetic target wording|Synthetic sibling wording/);
});

test("guided target review fails closed for a second linked item, changed citation, or active grant", async () => {
  const data = fixture();
  const assessment = source.assessFamilySourceForget(data.preview, data.owner, sourceID, sourceRef);
  const calls = [];
  const journey = {
    async overview() { calls.push("overview"); return data.ownerOverview; },
    async item(_compartment, id) { calls.push(id); return id === targetID ? data.target : data.sibling; },
  };
  await assert.rejects(targetReview.reviewFamilySourceForgetTarget(journey, data.owner,
    source.assessFamilySourceForget({ ...data.preview, linked_item_ids: [targetID, siblingID] },
      data.owner, sourceID, sourceRef), targetID, siblingID, grantID), /one exact cited target/);
  assert.deepEqual(calls, [], "multi-item scope blocks before any item read");
  data.target = { ...data.target, source_sha256: "9".repeat(64) };
  await assert.rejects(targetReview.reviewFamilySourceForgetTarget(journey, data.owner,
    assessment, targetID, siblingID, grantID), /target citation does not match/);
  assert.deepEqual(calls, ["overview", targetID, siblingID]);
  calls.length = 0;
  data.ownerOverview = { ...data.ownerOverview, outgoing_grants: [{ ...data.grant, state: "active" }] };
  await assert.rejects(targetReview.reviewFamilySourceForgetTarget(journey, data.owner,
    assessment, targetID, siblingID, grantID), /revoked grant is missing/);
  assert.deepEqual(calls, ["overview"], "a live grant blocks before either item is read");
});

test("panel forget path blocks missing or stale target review before POST and permits exact preview", async () => {
  const data = fixture();
  const assessment = source.assessFamilySourceForget(data.preview, data.owner, sourceID, sourceRef);
  const calls = [];
  const journey = {
    async overview() { calls.push("overview GET"); return data.ownerOverview; },
    async item(_compartment, id) { calls.push(`item GET ${id}`); return id === targetID ? data.target : data.sibling; },
  };
  const client = {
    async preview() { calls.push("preview GET"); return data.preview; },
    async forget() {
      calls.push("forget POST");
      return {
        source_id: sourceID, source_ref: sourceRef, source_removed: true,
        source_absent_from_active_store: true, linked_item_ids_retained: [targetID],
        store_revision: data.preview.store_revision + 1, scope: "active_store_only",
        backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
        recipient_copies: "not_claimed_or_verified",
      };
    },
    async status() {
      calls.push("status GET");
      return {
        adult_id: ownerID, compartment_id: ownerCompartment, source_id: sourceID,
        source_ref: sourceRef, store_id: data.preview.store_id,
        store_revision: data.preview.store_revision + 1, source_present: false,
        scope: "active_store_only",
      };
    },
  };
  const selection = { targetItemID: targetID, siblingItemID: siblingID, revokedGrantID: grantID, review: null };
  const run = (chosen, beforeForget) => source.confirmFamilySourceForgetWithTargetReview(
    client, journey, assessment, data.owner, true, chosen, beforeForget);
  await assert.rejects(run(selection), /Complete the exact cited-target review/);
  assert.deepEqual(calls, [], "missing review blocks before fresh preview and POST");

  const reviewed = await targetReview.reviewFamilySourceForgetTarget(journey, data.owner,
    assessment, targetID, siblingID, grantID);
  calls.length = 0;
  await assert.rejects(run({ ...selection, review: { ...reviewed, storeRevision: 11 } }),
    /Complete the exact cited-target review/);
  assert.deepEqual(calls, [], "stale store revision blocks before any network call");
  await assert.rejects(run({ ...selection, review: reviewed, siblingItemID: targetID }),
    /Complete the exact cited-target review/);
  assert.deepEqual(calls, [], "changed selected item ID blocks before any network call");

  data.sibling = { ...data.sibling, citation_sha256: "8".repeat(64) };
  await assert.rejects(run({ ...selection, review: reviewed }), /changed after review/);
  assert.equal(calls.filter((call) => call === "forget POST").length, 0,
    "a changed current sibling citation blocks before POST");
  data.sibling = { ...data.sibling, citation_sha256: reviewed.siblingCitationDigest };
  calls.length = 0;
  let savedPreview = null;
  const outcome = await run({ ...selection, review: reviewed }, (preview) => { savedPreview = preview; });
  assert.equal(outcome.state, "verified");
  assert.deepEqual(savedPreview, data.preview);
  assert.deepEqual(calls, [
    "overview GET", `item GET ${targetID}`, `item GET ${siblingID}`, "overview GET",
    "preview GET", "forget POST", "status GET",
  ], "the exact review reaches the existing fresh-preview, one-POST, status-readback path");
});

test("mounted Family controls review one source, show removal, and recover sibling plus revoked denial after reload", async () => {
  const data = fixture();
  let sourcePresent = true;
  let storeRevision = data.preview.store_revision;
  let forgetCalls = 0;
  let forgotCallbacks = 0;
  const calls = [];
  const tabValues = new Map();
  const recoveryStorage = {
    getItem(key) { return tabValues.get(key) ?? null; },
    setItem(key, value) { tabValues.set(key, value); },
    removeItem(key) { tabValues.delete(key); },
  };
  const currentStatus = (id, ref) => ({
    adult_id: ownerID, compartment_id: ownerCompartment, source_id: id, source_ref: ref,
    store_id: data.preview.store_id, store_revision: storeRevision,
    source_present: id === sourceID ? sourcePresent : true, scope: "active_store_only",
  });
  const client = {
    async preview(id, ref) {
      calls.push("preview GET");
      assert.equal(id, sourceID); assert.equal(ref, sourceRef);
      return data.preview;
    },
    async forget(preview, confirmed) {
      calls.push("forget POST");
      forgetCalls += 1;
      assert.deepEqual(preview, data.preview);
      assert.equal(confirmed, true);
      sourcePresent = false;
      storeRevision += 1;
      return {
        source_id: sourceID, source_ref: sourceRef, source_removed: true,
        source_absent_from_active_store: true, linked_item_ids_retained: [targetID],
        store_revision: storeRevision, scope: "active_store_only",
        backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
        recipient_copies: "not_claimed_or_verified",
      };
    },
    async status(id, ref) { calls.push("status GET"); return currentStatus(id, ref); },
    async listCitedStatuses() {
      calls.push("cited-status GET");
      return [currentStatus(sourceID, sourceRef), currentStatus(siblingSourceID, siblingSourceRef)];
    },
  };
  const journeyClient = {
    async overview() { calls.push("overview GET"); return data.ownerOverview; },
    async item(_compartmentID, id) {
      calls.push(`item GET ${id}`);
      if (id === targetID && !sourcePresent) throw new mountedFamily.FamilySharingError(503, "synthetic source custody absent");
      return id === targetID ? data.target : data.sibling;
    },
  };
  const props = {
    owner: data.owner,
    suggestedSource: { sourceID, sourceRef },
    client, journeyClient, recoveryStorage,
    async onForgot() {
      const fresh = await journeyClient.overview();
      assert.equal(fresh.adult_id, data.owner.adultID);
      assert.equal(fresh.compartment_id, data.owner.compartmentID);
      assert.equal(fresh.revision, data.owner.familyRevision);
      forgotCallbacks += 1;
      return true;
    },
  };
  const button = (tree, label) => mountedNode(tree,
    (node) => node.type === "button" && mountedText(node) === label);
  const setField = (tree, label, value) => {
    const fieldLabel = mountedNode(tree,
      (node) => node.type === "label" && mountedText(node).startsWith(label));
    assert.ok(fieldLabel, `the Family panel shows ${label}`);
    const input = mountedNode(fieldLabel, (node) => node.type === "input");
    assert.ok(input);
    input.props.onChange({ target: { value } });
  };

  const first = createMountedHost(props);
  let tree = first.render();
  await first.runEffects();
  tree = first.render();
  await first.runEffects();
  tree = first.render();
  assert.equal(calls.length, 0, "mount alone cannot read or delete the source");
  assert.equal(button(tree, "Use source reference from the reviewed cited item").props.disabled, true);
  button(tree, "Read protected cited-source status after restart").props.onClick();
  await flushMountedWork();
  tree = first.render();
  assert.equal(button(tree, "Use source reference from the reviewed cited item").props.disabled, false);
  button(tree, "Use source reference from the reviewed cited item").props.onClick();
  tree = first.render();
  assert.equal(button(tree, "Preview exact source and share state").props.disabled, false);
  button(tree, "Preview exact source and share state").props.onClick();
  await flushMountedWork();
  tree = first.render();
  assert.match(mountedText(tree), /Linked private items retained/);
  assert.equal(forgetCalls, 0);

  setField(tree, "Target item ID", targetID);
  tree = first.render();
  setField(tree, "Surviving cited sibling item ID", siblingID);
  tree = first.render();
  setField(tree, "Revoked recipient grant ID", grantID);
  tree = first.render();
  button(tree, "Review exact cited target before source removal").props.onClick();
  await flushMountedWork();
  tree = first.render();
  assert.match(mountedText(tree), /One cited target and independent sibling reviewed/);
  assert.ok(mountedText(tree).includes(data.target.citation_sha256));
  assert.ok(mountedText(tree).includes(data.sibling.citation_sha256));
  const confirm = mountedNode(tree, (node) => node.type === "input" && node.props.type === "checkbox");
  assert.ok(confirm);
  assert.equal(button(tree, "Forget exact synthetic source row").props.disabled, true);
  confirm.props.onChange({ target: { checked: true } });
  tree = first.render();
  assert.equal(button(tree, "Forget exact synthetic source row").props.disabled, false);
  button(tree, "Forget exact synthetic source row").props.onClick();
  await flushMountedWork();
  tree = first.render();
  assert.equal(forgetCalls, 1);
  assert.equal(forgotCallbacks, 1);
  assert.match(mountedText(tree), /Selected source row absent from this active store/);
  assert.match(mountedText(tree), /Linked family items retained: 1/);
  assert.match(mountedText(tree), /Secure erasure is not claimed/);
  assert.equal(tabValues.size, 0, "the verified result and fresh owner read clear the tab reference");

  props.owner = { ...data.owner, familyRevision: data.owner.familyRevision + 1 };
  tree = first.render(); // The new same-adult overview arrived before effects clear old hook state.
  assert.doesNotMatch(mountedText(tree), new RegExp(`${sourceID}|${sourceRef}|Selected source row absent|Last checked selected source row absent`),
    "a newer family revision cannot display the prior exact-source receipt");
  props.owner = data.owner;
  tree = first.render();
  setField(tree, "Source reference", "synth-new-selected-reference");
  tree = first.render();
  assert.doesNotMatch(mountedText(tree), new RegExp(`${sourceID}|${sourceRef}|Selected source row absent|Last checked selected source row absent`),
    "changing the selected source cannot retain the prior readback");

  const beforeReload = calls.length;
  const reopened = createMountedHost({ ...props, suggestedSource: null });
  reopened.render();
  await reopened.runEffects();
  tree = reopened.render();
  await reopened.runEffects();
  tree = reopened.render();
  assert.doesNotMatch(mountedText(tree), /Selected source row absent from this active store/,
    "a fresh panel must not reuse a prior mount's success state");
  assert.equal(button(tree, "Use source reference from the reviewed cited item"), null,
    "a fresh parent cannot suggest a target whose cited owner read is blocked");
  button(tree, "Read protected cited-source status after restart").props.onClick();
  await flushMountedWork();
  tree = reopened.render();
  assert.match(mountedText(tree), /Retained cited-source references for this adult/);
  assert.ok(mountedText(tree).includes(sourceRef) && mountedText(tree).includes(siblingSourceRef));
  button(tree, `Use exact source ${sourceRef} for check`).props.onClick();
  tree = reopened.render();
  const selectedSourceID = mountedNode(mountedNode(tree,
    (node) => node.type === "label" && mountedText(node).startsWith("Source ID")),
  (node) => node.type === "input");
  const selectedSourceRef = mountedNode(mountedNode(tree,
    (node) => node.type === "label" && mountedText(node).startsWith("Source reference")),
  (node) => node.type === "input");
  assert.equal(selectedSourceID.props.value, sourceID);
  assert.equal(selectedSourceRef.props.value, sourceRef);
  assert.match(mountedText(tree), /listed status alone is not a deletion receipt/);
  setField(tree, "Target item ID", targetID);
  tree = reopened.render();
  setField(tree, "Surviving cited sibling item ID", siblingID);
  tree = reopened.render();
  setField(tree, "Revoked recipient grant ID", grantID);
  tree = reopened.render();
  button(tree, "Read exact active-store state").props.onClick();
  await flushMountedWork();
  tree = reopened.render();
  const recoveredText = mountedText(tree);
  assert.match(recoveredText, /Selected source absent; cited sibling recovered/);
  assert.ok(recoveredText.includes(data.sibling.citation_sha256));
  assert.ok(recoveredText.includes(siblingSourceRef));
  assert.match(recoveredText, /target item.*remains in owner metadata/i);
  assert.ok(calls.slice(beforeReload).every((call) =>
    call === "overview GET" || call === "cited-status GET" || call.startsWith("item GET ")),
    "a fresh panel performs only owner-scoped reads and never repeats the deletion");

  const recipientCalls = [];
  const recipientFetch = async (path, init) => {
    recipientCalls.push([String(path), init.method]);
    if (String(path) === `${api}/me`) return json(data.recipientOverview);
    if (String(path) === `${api}/grants/${grantID}/items/${targetID}`) return json({ error: "not found" }, 404);
    throw new Error("unexpected recipient route after reload");
  };
  const recipientOverview = await family.loadFamilySharingOverview(recipientFetch);
  const denial = await family.verifyRevokedRecipientReadDenied(
    data.grant, data.invitation, recipientOverview, true, recipientFetch);
  const denialHTML = renderToStaticMarkup(React.createElement(family.FamilyRevokedRecipientDenialReceipt,
    { denial }));
  assert.match(denialHTML, /returned 404 after a fresh permission read/);
  assert.deepEqual(recipientCalls, [
    [`${api}/me`, "GET"], [`${api}/me`, "GET"],
    [`${api}/grants/${grantID}/items/${targetID}`, "GET"], [`${api}/me`, "GET"],
  ]);
  assert.doesNotMatch(`${mountedText(tree)}${denialHTML}`, /Synthetic target wording|Synthetic sibling wording/);
  assert.equal(forgetCalls, 1);
  delete globalThis.__familySourceMountedHookHost;
});

test("lost source-forget response locks writes until exact GET recovery proves absent target and cited sibling", async () => {
  const data = fixture();
  const calls = [];
  const storageValues = new Map();
  const recoveryStorage = {
    getItem(key) { return storageValues.get(key) ?? null; },
    setItem(key, value) { storageValues.set(key, value); },
    removeItem(key) { storageValues.delete(key); },
  };
  let sourcePresent = true;
  let storeRevision = data.preview.store_revision;
  let statusMode = "exact";
  const status = (id, ref) => ({ adult_id: ownerID, compartment_id: ownerCompartment,
    source_id: id, source_ref: ref, store_id: statusMode === "mismatch" ? "store-synth-other" : data.preview.store_id,
    store_revision: storeRevision, source_present: id === sourceID ? sourcePresent : true,
    scope: "active_store_only" });
  const client = {
    async preview() { calls.push("preview GET"); return data.preview; },
    async forget() {
      calls.push("forget POST");
      sourcePresent = false;
      storeRevision += 1;
      data.ownerOverview.revision += 1;
      throw new Error("synthetic response lost after the service write");
    },
    async status(id, ref) {
      calls.push("status GET");
      if (statusMode === "unavailable") throw new Error("synthetic status unavailable");
      return status(id, ref);
    },
    async listCitedStatuses() {
      calls.push("cited-status GET");
      return [status(sourceID, sourceRef), status(siblingSourceID, siblingSourceRef)];
    },
  };
  const journeyClient = {
    async overview() { calls.push("overview GET"); return data.ownerOverview; },
    async item(_compartment, id) {
      calls.push(`item GET ${id}`);
      if (id === targetID && !sourcePresent) throw new mountedFamily.FamilySharingError(503, "synthetic source custody absent");
      return id === targetID ? data.target : data.sibling;
    },
  };
  const button = (tree, label) => mountedNode(tree,
    (node) => node.type === "button" && mountedText(node) === label);
  const enter = (host, label, value) => {
    const fieldLabel = mountedNode(host.render(),
      (node) => node.type === "label" && mountedText(node).startsWith(label));
    assert.ok(fieldLabel, `missing ${label}`);
    mountedNode(fieldLabel, (node) => node.type === "input").props.onChange({ target: { value } });
  };
  const settle = async (host) => { await flushMountedWork(); return host.render(); };
  const props = { owner: data.owner, suggestedSource: { sourceID, sourceRef },
    client, journeyClient, recoveryStorage, onForgot() { throw new Error("lost response cannot claim success"); } };
  const first = createMountedHost(props);
  first.render(); await first.runEffects();
  let tree = first.render(); await first.runEffects(); tree = first.render();
  assert.equal(button(tree, "Use source reference from the reviewed cited item").props.disabled, true);
  button(tree, "Read protected cited-source status after restart").props.onClick();
  tree = await settle(first);
  assert.equal(button(tree, "Use source reference from the reviewed cited item").props.disabled, false);
  button(tree, "Use source reference from the reviewed cited item").props.onClick();
  tree = first.render();
  button(tree, "Preview exact source and share state").props.onClick();
  tree = await settle(first);
  button(tree, "Cancel source removal review").props.onClick();
  tree = first.render();
  assert.match(mountedText(tree), /Cancelling this review sends no deletion request/);
  assert.equal(calls.filter((entry) => entry === "forget POST").length, 0, "cancel sends no write");
  assert.equal(button(tree, "Forget exact synthetic source row"), null);
  button(tree, "Preview exact source and share state").props.onClick();
  tree = await settle(first);
  enter(first, "Target item ID", targetID);
  enter(first, "Surviving cited sibling item ID", siblingID);
  enter(first, "Revoked recipient grant ID", grantID);
  tree = first.render();
  button(tree, "Review exact cited target before source removal").props.onClick();
  tree = await settle(first);
  const confirmLabel = mountedNode(tree, (node) => node.type === "label" &&
    mountedText(node).includes("I reviewed this exact source reference"));
  assert.ok(confirmLabel);
  mountedNode(confirmLabel, (node) => node.type === "input").props.onChange({ target: { checked: true } });
  tree = first.render();
  button(tree, "Forget exact synthetic source row").props.onClick();
  tree = await settle(first);
  assert.match(mountedText(tree), /synthetic response lost after the service write/);
  assert.equal(calls.filter((entry) => entry === "forget POST").length, 1);
  assert.equal(button(tree, "Preview exact source and share state").props.disabled, true);
  assert.equal(button(tree, "Forget exact synthetic source row").props.disabled, true);
  assert.equal(button(tree, "Read exact active-store state").props.disabled, true,
    "the generic readback cannot bypass saved-store recovery binding");
  assert.equal(button(tree, "Discard saved tab check").props.disabled, true);
  assert.equal(storageValues.size, 1, "a redacted exact source/store reference survives the lost response");

  const reopened = createMountedHost({ ...props,
    owner: { ...data.owner, familyRevision: data.ownerOverview.revision }, suggestedSource: null });
  reopened.render(); await reopened.runEffects();
  tree = reopened.render(); await reopened.runEffects(); tree = reopened.render();
  enter(reopened, "Target item ID", targetID);
  enter(reopened, "Surviving cited sibling item ID", siblingID);
  enter(reopened, "Revoked recipient grant ID", grantID);
  tree = reopened.render();
  assert.equal(button(tree, "Preview exact source and share state").props.disabled, true);
  const afterLostPost = calls.length;
  button(tree, "Reconcile saved source, sibling, and revoked grant by GET").props.onClick();
  tree = await settle(reopened);
  assert.match(mountedText(tree), /Selected source absent; cited sibling recovered/);
  assert.ok(mountedText(tree).includes(data.sibling.citation_sha256));
  assert.match(mountedText(tree), /Which request caused the absence remains unknown/);
  assert.equal(button(tree, "Discard saved tab check").props.disabled, false);
  assert.ok(calls.slice(afterLostPost).every((entry) => entry.includes("GET")),
    "recovery uses only current owner, item, and source reads");
  assert.equal(calls.filter((entry) => entry === "forget POST").length, 1);

  for (const mode of ["unavailable", "mismatch"]) {
    statusMode = mode;
    const uncertain = createMountedHost({ ...props,
      owner: { ...data.owner, familyRevision: data.ownerOverview.revision }, suggestedSource: null });
    uncertain.render(); await uncertain.runEffects();
    tree = uncertain.render(); await uncertain.runEffects(); tree = uncertain.render();
    enter(uncertain, "Target item ID", targetID);
    enter(uncertain, "Surviving cited sibling item ID", siblingID);
    enter(uncertain, "Revoked recipient grant ID", grantID);
    tree = uncertain.render();
    button(tree, "Reconcile saved source, sibling, and revoked grant by GET").props.onClick();
    tree = await settle(uncertain);
    assert.match(mountedText(tree), /Outcome remains UNKNOWN/);
    assert.equal(button(tree, "Preview exact source and share state").props.disabled, true);
    assert.equal(button(tree, "Read exact active-store state").props.disabled, true);
    assert.equal(button(tree, "Discard saved tab check").props.disabled, true);
    assert.doesNotMatch(mountedText(tree), /Selected source absent; cited sibling recovered/);
    assert.equal(calls.filter((entry) => entry === "forget POST").length, 1);
  }
  delete globalThis.__familySourceMountedHookHost;
});

test("saved source recovery ignores an old read after owner A to B to A and requires fresh sibling readback", async () => {
  const data = fixture();
  const calls = [];
  const tab = new Map([["bhg.family-source-forget.readback.v1", JSON.stringify({
    schema_version: 2, adult_id: ownerID, compartment_id: ownerCompartment,
    source_id: sourceID, source_ref: sourceRef, store_id: data.preview.store_id,
    target_item_id: targetID, sibling_item_id: siblingID, revoked_grant_id: grantID,
  })]]);
  const recoveryStorage = {
    getItem(key) { return tab.get(key) ?? null; },
    setItem(key, value) { tab.set(key, value); },
    removeItem(key) { tab.delete(key); },
  };
  const sourceStatus = (id, ref) => ({
    adult_id: ownerID, compartment_id: ownerCompartment, source_id: id, source_ref: ref,
    store_id: data.preview.store_id, store_revision: 13,
    source_present: id !== sourceID, scope: "active_store_only",
  });
  const client = {
    async status(id, ref) { calls.push("status GET"); return sourceStatus(id, ref); },
    async listCitedStatuses() {
      calls.push("cited-status GET");
      return [sourceStatus(sourceID, sourceRef), sourceStatus(siblingSourceID, siblingSourceRef)];
    },
    async forget() { assert.fail("saved recovery must never retry deletion"); },
  };
  let releaseOldOverview;
  const oldOverview = new Promise((resolve) => { releaseOldOverview = resolve; });
  let overviewReads = 0;
  const journeyClient = {
    async overview() {
      calls.push("overview GET");
      overviewReads += 1;
      return overviewReads === 1 ? oldOverview : data.ownerOverview;
    },
    async item(_compartment, id) {
      calls.push(`item GET ${id}`);
      if (id === targetID) throw new mountedFamily.FamilySharingError(503, "synthetic source custody absent");
      assert.equal(id, siblingID);
      return data.sibling;
    },
  };
  const props = { owner: data.owner, suggestedSource: null, client, journeyClient, recoveryStorage,
    onForgot() { assert.fail("read-only recovery cannot claim a new forget"); } };
  const button = (tree, label) => mountedNode(tree,
    (node) => node.type === "button" && mountedText(node) === label);
  const panel = createMountedHost(props);
  panel.render(); await panel.runEffects();
  let tree = panel.render(); await panel.runEffects(); tree = panel.render();
  assert.match(mountedText(tree), /Saved guided review/);
  assert.equal(button(tree, "Reconcile saved source, sibling, and revoked grant by GET").props.disabled, false);
  button(tree, "Reconcile saved source, sibling, and revoked grant by GET").props.onClick();
  await flushMountedWork();
  assert.equal(overviewReads, 1, "the old owner read is waiting after exact status GET");

  props.owner = { adultID: "adult-synth-other", compartmentID: recipientCompartment,
    familyRevision: 4, overviewCurrent: true };
  panel.render(); await panel.runEffects();
  tree = panel.render();
  assert.doesNotMatch(mountedText(tree), new RegExp(`${sourceRef}|${siblingID}`));
  props.owner = data.owner;
  panel.render(); await panel.runEffects();
  tree = panel.render();
  assert.match(mountedText(tree), /Saved guided review/);
  assert.doesNotMatch(mountedText(tree), /Selected source absent; cited sibling recovered/);

  releaseOldOverview(data.ownerOverview);
  await flushMountedWork();
  tree = panel.render();
  assert.doesNotMatch(mountedText(tree), /Selected source absent; cited sibling recovered/,
    "an earlier owner session cannot supply this session's sibling citation and revoked-grant readback");
  assert.doesNotMatch(mountedText(tree), new RegExp(data.sibling.citation_sha256));
  assert.equal(tab.size, 1, "the opaque saved reference stays available for another GET-only review");

  button(tree, "Reconcile saved source, sibling, and revoked grant by GET").props.onClick();
  await flushMountedWork();
  tree = panel.render();
  assert.match(mountedText(tree), /Selected source absent; cited sibling recovered/);
  assert.match(mountedText(tree), new RegExp(data.sibling.citation_sha256));
  assert.equal(overviewReads, 6, "each completed review rereads owner before items, after the sibling, and after final source status");
  assert.ok(calls.every((call) => call.includes("GET")), "recovery and scope switching never write");

  let releaseOldStatus;
  const oldStatus = new Promise((resolve) => { releaseOldStatus = resolve; });
  let statusReads = 0;
  const statusProps = { ...props, client: {
    ...client,
    async status(id, ref) {
      statusReads += 1;
      return statusReads === 1 ? oldStatus : sourceStatus(id, ref);
    },
  } };
  const statusPanel = createMountedHost(statusProps);
  statusPanel.render(); await statusPanel.runEffects();
  button(statusPanel.render(), "Check saved exact source status").props.onClick();
  await flushMountedWork();
  statusProps.owner = { adultID: "adult-synth-other", compartmentID: recipientCompartment,
    familyRevision: 4, overviewCurrent: true };
  statusPanel.render(); await statusPanel.runEffects();
  statusProps.owner = data.owner;
  statusPanel.render(); await statusPanel.runEffects();
  releaseOldStatus(sourceStatus(sourceID, sourceRef));
  await flushMountedWork();
  tree = statusPanel.render();
  assert.doesNotMatch(mountedText(tree), /Read-only status: this exact source row is absent/,
    "old tab status cannot become the returned owner's current readback");
  button(tree, "Check saved exact source status").props.onClick();
  await flushMountedWork();
  assert.match(mountedText(statusPanel.render()), /Read-only status: this exact source row is absent/);
  assert.equal(statusReads, 2, "the returned owner performs a fresh status GET");
  delete globalThis.__familySourceMountedHookHost;
});
