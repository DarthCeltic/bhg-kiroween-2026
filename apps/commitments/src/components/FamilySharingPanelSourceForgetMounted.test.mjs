import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

const api = "/api/v1/family-sharing/v1";
const adultID = "adult-synth-source-owner";
const recipientID = "adult-synth-source-recipient";
const compartmentID = `fcomp_${"a".repeat(32)}`;
const recipientCompartmentID = `fcomp_${"b".repeat(32)}`;
const targetID = `fitem_${"c".repeat(32)}`;
const siblingID = `fitem_${"d".repeat(32)}`;
const grantID = `fgrant_${"e".repeat(32)}`;
const invitationID = `finvite_${"f".repeat(32)}`;
const deviceID = `fdevice_${"9".repeat(32)}`;
const sourceID = "synth-target-source";
const sourceRef = "synth-target-reference";
const siblingSourceID = "synth-sibling-source";
const siblingSourceRef = "synth-sibling-reference";
const sourceDigest = "1".repeat(64);
const digest = (title, body) => createHash("sha256").update(`${title}\0${body}`).digest("hex");
const json = (value, status = 200) => Response.json(value, { status });

let vite;
let family;
let sourceForgetPanel;
const mountedReact = {
  name: "family-source-parent-mounted-react", enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0family-source-parent-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0family-source-parent-jsx";
    return null;
  },
  load(id) {
    if (id === "\0family-source-parent-react") return [
      "const host = () => globalThis.__familySourceParentHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function lazy(loader) { return loader.toString().includes('FamilySourceForgetPanel') ?",
      "  (props) => globalThis.__familySourceParentChild?.(props) ?? null : () => null; }",
      "export function Suspense({ children }) { return children ?? null; }",
    ].join("\n");
    if (id === "\0family-source-parent-jsx") return [
      "export const Fragment = Symbol.for('react.fragment');",
      "const element = (type, props, key) => ({ type, props: props || {}, key });",
      "export const jsx = element; export const jsxs = element; export const jsxDEV = element;",
    ].join("\n");
    return null;
  },
};

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    ssr: { noExternal: true }, server: { middlewareMode: true, ws: false }, plugins: [mountedReact] });
  const child = await vite.ssrLoadModule("/src/components/FamilySourceForgetPanel.tsx");
  sourceForgetPanel = child;
  globalThis.__familySourceParentChild = child.FamilySourceForgetPanel;
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
});
after(async () => {
  await vite?.close();
  delete globalThis.__familySourceParentChild;
  delete globalThis.__familySourceParentHookHost;
});

function sameDependencies(left, right) {
  return Array.isArray(left) && Array.isArray(right) && left.length === right.length &&
    left.every((value, index) => Object.is(value, right[index]));
}
function resolve(node) {
  if (node == null || typeof node === "boolean" || typeof node === "string" || typeof node === "number") return node;
  if (Array.isArray(node)) return node.map(resolve);
  if (node.type === Symbol.for("react.fragment")) return resolve(node.props?.children);
  if (typeof node.type === "function") return resolve(node.type(node.props ?? {}));
  return { ...node, props: { ...node.props, children: resolve(node.props?.children) } };
}
function mountedHost() {
  const slots = [];
  let cursor = 0;
  let effects = [];
  const host = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => { slots[index].value = typeof next === "function" ? next(slots[index].value) : next; }];
    },
    useRef(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: { current: initial } };
      return slots[index].value;
    },
    useEffect(effect, dependencies) {
      const index = cursor++;
      if (!slots[index] || !sameDependencies(slots[index].dependencies, dependencies)) {
        slots[index] = { dependencies };
        effects.push(effect);
      }
    },
    render() {
      cursor = 0;
      globalThis.__familySourceParentHookHost = host;
      return resolve(family.FamilySharingPanel());
    },
    async settle() {
      for (let turn = 0; turn < 3; turn += 1) {
        host.render();
        const pending = effects;
        effects = [];
        for (const effect of pending) effect();
        for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setTimeout(done, 1));
      }
      return host.render();
    },
  };
  return host;
}
function nodes(root, predicate, found = []) {
  if (root == null || typeof root !== "object") return found;
  if (Array.isArray(root)) { root.forEach((child) => nodes(child, predicate, found)); return found; }
  if (predicate(root)) found.push(root);
  nodes(root.props?.children, predicate, found);
  return found;
}
function text(node) {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(text).join("");
  return text(node.props?.children);
}
function button(tree, label) {
  const found = nodes(tree, (node) => node.type === "button" && text(node) === label)[0];
  assert.ok(found, `missing ${label} button: ${text(tree).slice(0, 600)}`);
  return found;
}
function field(tree, label) {
  const parent = nodes(tree, (node) => node.type === "label" && text(node).startsWith(label))[0];
  assert.ok(parent, `missing ${label} field`);
  return nodes(parent, (node) => node.type === "input")[0];
}
async function until(predicate, attempts = 200) {
  for (let index = 0; index < attempts; index += 1) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  throw new Error("mounted Family flow did not reach the expected reviewed state");
}
async function click(host, label) {
  const control = button(host.render(), label);
  assert.equal(control.props.disabled, false, `${label} is disabled`);
  control.props.onClick();
  return host.settle();
}
function enter(host, label, value) {
  const input = field(host.render(), label);
  assert.ok(input);
  input.props.onChange({ target: { value } });
}

function fixture() {
  const state = { sourcePresent: true, siblingPresent: true, familyRevision: 7, storeRevision: 12,
    postCount: 0, losePostResponse: false, failOwnerRefreshAfterForget: false,
    staleOwnerRefreshAfterForget: false,
    driftAfterOwnerStatusRead: false, ownerStatusReads: 0,
    deviceCursor: 2, syncCursor: 2, deviceReadGate: null, targetReadGate: null,
    grantRevokedAt: "2026-11-08T00:01:00Z", driftGrantAfterStatusRead: false };
  const target = {
    id: targetID, compartment_id: compartmentID, title: "Synthetic cited target",
    body: "Synthetic retained target wording", version: 1,
    created_at: "2026-11-08T00:00:00Z", updated_at: "2026-11-08T00:00:00Z",
    source_id: sourceID, source_ref: sourceRef, source_sha256: sourceDigest,
    citation_start_byte: 4, citation_end_byte: 20,
    citation_quote_sha256: "2".repeat(64), citation_sha256: "3".repeat(64),
  };
  const sibling = {
    id: siblingID, compartment_id: compartmentID, title: "Synthetic cited sibling",
    body: "Synthetic retained sibling wording", version: 1,
    created_at: "2026-11-08T00:00:00Z", updated_at: "2026-11-08T00:00:00Z",
    source_id: siblingSourceID, source_ref: siblingSourceRef, source_sha256: "4".repeat(64),
    citation_start_byte: 8, citation_end_byte: 23,
    citation_quote_sha256: "5".repeat(64), citation_sha256: "6".repeat(64),
  };
  target.content_sha256 = digest(target.title, target.body);
  sibling.content_sha256 = digest(sibling.title, sibling.body);
  const summary = ({ body, updated_at, source_id, source_ref, source_sha256,
    citation_start_byte, citation_end_byte, citation_quote_sha256, citation_sha256, ...rest }) => rest;
  const grant = { id: grantID, invitation_id: invitationID, sharer_adult_id: adultID,
    recipient_adult_id: recipientID, compartment_id: compartmentID, item_id: targetID,
    scope: "passport.item.read", purpose: "Synthetic exact target", state: "revoked",
    granted_at: "2026-11-08T00:00:00Z", expires_at: "2026-11-09T00:00:00Z",
    revoked_at: "2026-11-08T00:01:00Z" };
  const invitation = { id: invitationID, grant_id: grantID, state: "accepted",
    sharer_adult_id: adultID, recipient_adult_id: recipientID, compartment_id: compartmentID,
    item_id: targetID, item_title: target.title, item_version: target.version,
    item_content_sha256: target.content_sha256, scope: grant.scope, purpose: grant.purpose,
    created_at: "2026-11-08T00:00:00Z", expires_at: grant.expires_at };
  const baseOverview = { contract_version: family.familySharingContractVersion,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified", device_pairing: "not_qualified",
    sync_cursor: 0, devices: [] };
  const revokedDevice = () => ({ id: deviceID, adult_id: adultID, compartment_id: compartmentID,
    label: "Synthetic source-forget device", state: "revoked", cursor: state.deviceCursor,
    created_at: "2026-11-08T00:00:00Z", revoked_at: "2026-11-08T00:01:00Z" });
  const ownerOverview = () => ({ ...baseOverview, adult_id: adultID, compartment_id: compartmentID,
    revision: state.familyRevision, sync_cursor: state.syncCursor, devices: [revokedDevice()],
    items: [summary(target), summary(sibling)],
    incoming_invitations: [], outgoing_invitations: [invitation], incoming_grants: [],
    outgoing_grants: [{ ...grant, revoked_at: state.grantRevokedAt }] });
  const recipientOverview = () => ({ ...baseOverview, adult_id: recipientID,
    compartment_id: recipientCompartmentID, revision: 4, items: [],
    incoming_invitations: [invitation], outgoing_invitations: [],
    incoming_grants: [{ ...grant, revoked_at: state.grantRevokedAt }], outgoing_grants: [] });
  const preview = () => ({ adult_id: adultID, compartment_id: compartmentID, source_id: sourceID,
    source_ref: sourceRef, source_sha256: sourceDigest, store_id: "store-synth-source",
    store_revision: state.storeRevision, family_revision: state.familyRevision,
    linked_item_ids: [targetID], active_grant_ids: [], pending_invitation_ids: [] });
  const sourceStatus = (id, ref) => ({ adult_id: adultID, compartment_id: compartmentID,
    source_id: id, source_ref: ref, store_id: "store-synth-source",
    store_revision: state.storeRevision, source_present: id === sourceID ? state.sourcePresent : state.siblingPresent,
    scope: "active_store_only" });
  const calls = [];
  const fetcher = (session) => async (path, init) => {
    const route = String(path);
    calls.push({ session, method: init.method, route });
    if (route === `${api}/me` && init.method === "GET") {
      if (session === "owner-before" && !state.sourcePresent && state.failOwnerRefreshAfterForget) {
        state.failOwnerRefreshAfterForget = false;
        return json({ error: "synthetic owner overview unavailable" }, 503);
      }
      if (session === "owner-before" && !state.sourcePresent && state.staleOwnerRefreshAfterForget) {
        state.staleOwnerRefreshAfterForget = false;
        return json({ ...ownerOverview(), revision: state.familyRevision - 1 });
      }
      return json(session === "recipient" ? recipientOverview() : ownerOverview());
    }
    if (session === "recipient") {
      if (route === `${api}/grants/${grantID}/items/${targetID}` && init.method === "GET") return json({ error: "not found" }, 404);
      throw new Error(`unexpected recipient route ${init.method} ${route}`);
    }
    if (route === `${api}/devices/${deviceID}/changes` && init.method === "GET") {
      if (state.deviceReadGate) await state.deviceReadGate;
      return json({ error: "gone" }, 410);
    }
    if (route === `${api}/compartments/${compartmentID}/items/${targetID}` && init.method === "GET") {
      if (session === "owner-reopened" && state.targetReadGate) await state.targetReadGate;
      return state.sourcePresent
        ? json({ contract_version: family.familySharingContractVersion, item: target, access: "owner_compartment" })
        : json({ error: "source unavailable" }, 503);
    }
    if (route === `${api}/compartments/${compartmentID}/items/${siblingID}` && init.method === "GET") {
      return json({ contract_version: family.familySharingContractVersion, item: sibling, access: "owner_compartment" });
    }
    if (route === `${api}/sources/cited-status` && init.method === "GET") {
      if (session === "owner-reopened") state.ownerStatusReads += 1;
      if (session === "owner-reopened" && state.ownerStatusReads === 2 && state.driftGrantAfterStatusRead) {
        state.grantRevokedAt = "2026-11-08T00:02:00Z";
      }
      if (session === "owner-reopened" && state.ownerStatusReads === 3 && state.driftAfterOwnerStatusRead) {
        state.siblingPresent = false;
        state.storeRevision += 1;
      }
      return json({ contract_version: "bhg.family-source-forget.v1",
        cited_sources: [sourceStatus(sourceID, sourceRef), sourceStatus(siblingSourceID, siblingSourceRef)] });
    }
    const sourcePath = `${api}/sources/${sourceID}/references/${sourceRef}`;
    if (route === `${sourcePath}/forget/preview` && init.method === "GET") {
      return json({ contract_version: "bhg.family-source-forget.v1", preview: preview() });
    }
    if (route === `${sourcePath}/forget` && init.method === "POST") {
      assert.deepEqual(JSON.parse(init.body), { contract_version: "bhg.family-source-forget.v1",
        preview: preview(), confirm_exact_source_forget: true });
      state.postCount += 1; state.sourcePresent = false;
      state.storeRevision += 1;
      if (state.losePostResponse) throw new Error("synthetic source-forget response lost after the store changed");
      return json({ contract_version: "bhg.family-source-forget.v1", result: {
        source_id: sourceID, source_ref: sourceRef, source_removed: true,
        source_absent_from_active_store: true, linked_item_ids_retained: [targetID],
        store_revision: state.storeRevision, scope: "active_store_only",
        backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
        recipient_copies: "not_claimed_or_verified",
      } });
    }
    if (route === `${sourcePath}/status` && init.method === "GET") {
      return json({ contract_version: "bhg.family-source-forget.v1", status: sourceStatus(sourceID, sourceRef) });
    }
    throw new Error(`unexpected owner route ${init.method} ${route}`);
  };
  return { state, target, sibling, calls, fetcher };
}

test("mounted Family screen recovers source and sibling, then verifies revoked recipient and device denials", async () => {
  const data = fixture();
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  const tab = new Map();
  globalThis.window = { sessionStorage: {
    getItem(key) { return tab.get(key) ?? null; },
    setItem(key, value) { tab.set(key, value); },
    removeItem(key) { tab.delete(key); },
  } };
  try {
    globalThis.fetch = data.fetcher("owner-before");
    const owner = mountedHost();
    let tree = await owner.settle();
    assert.ok(nodes(tree, (node) => node.props?.["aria-label"] === "Synthetic family source custody controls").length);
    enter(owner, "Source ID", sourceID);
    enter(owner, "Source reference", sourceRef);
    await click(owner, "Preview exact source and share state");
    enter(owner, "Target item ID", targetID);
    enter(owner, "Surviving cited sibling item ID", siblingID);
    enter(owner, "Revoked recipient grant ID", grantID);
    await click(owner, "Review exact cited target before source removal");
    tree = owner.render();
    assert.match(text(tree), /One cited target and independent sibling reviewed/);
    const exactConfirm = nodes(tree, (node) => node.type === "label" &&
      text(node).includes("I reviewed this exact source reference"))[0];
    assert.ok(exactConfirm);
    nodes(exactConfirm, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
    tree = await click(owner, "Forget exact synthetic source row");
    assert.equal(data.state.postCount, 1);
    assert.match(text(tree), /Source row synth-target-source is absent from this active store on readback/);
    assert.equal(data.state.sourcePresent, false);
    assert.equal(tab.size, 0, "verified fresh owner overview clears the redacted tab reference");

    // The UI remount uses a fresh API client. The tagged SQLCipher test independently
    // closes and reopens the service-owned database and handler behind these routes.
    globalThis.fetch = data.fetcher("owner-reopened");
    const reopened = mountedHost();
    tree = await reopened.settle();
    assert.doesNotMatch(text(tree), /Source row synth-target-source is absent from this active store on readback/,
      "the fresh screen does not inherit an earlier in-memory success notice");
    await click(reopened, "Read protected cited-source status after restart");
    tree = reopened.render();
    assert.match(text(tree), /synth-target-reference/);
    assert.match(text(tree), /synth-sibling-reference/);
    await click(reopened, `Use exact source ${sourceRef} for check`);
    enter(reopened, "Target item ID", targetID);
    enter(reopened, "Surviving cited sibling item ID", siblingID);
    enter(reopened, "Revoked recipient grant ID", grantID);
    tree = await click(reopened, "Read exact active-store state");
    assert.match(text(tree), /Selected source absent; cited sibling recovered/);
    assert.ok(text(tree).includes(data.sibling.citation_sha256));
    assert.ok(text(tree).includes(siblingSourceRef));
    assert.match(text(tree), /Revoked recipient/);
    tree = await click(reopened, "Verify current BHG sync denial");
    assert.match(text(tree), new RegExp(`Exact device ${deviceID} returned 410 after a fresh state read`));
    assert.doesNotMatch(text(tree), /Synthetic retained target wording|Synthetic retained sibling wording/,
      "the reopened owner readback exposes citation metadata rather than item bodies");
    assert.equal(data.calls.filter((call) => call.method === "POST").length, 1);
    assert.ok(data.calls.filter((call) => call.session === "owner-reopened").every((call) => call.method === "GET"));

    globalThis.fetch = data.fetcher("recipient");
    const recipient = mountedHost();
    tree = await recipient.settle();
    tree = await click(recipient, "Verify current BHG read denial");
    assert.match(text(tree), /returned 404 after a fresh permission read/);
    assert.doesNotMatch(text(tree), /Synthetic retained target wording|Synthetic retained sibling wording/);
    assert.deepEqual(data.calls.filter((call) => call.session === "recipient").map((call) => [call.method, call.route]), [
      ["GET", `${api}/me`], ["GET", `${api}/me`],
      ["GET", `${api}/grants/${grantID}/items/${targetID}`],
      ["GET", `${api}/me`],
    ]);
    assert.equal(data.state.postCount, 1);
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("verified source forget retains exact tab recovery when owner refresh fails, then reconciles by GET", async () => {
  const data = fixture();
  data.state.failOwnerRefreshAfterForget = true;
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  const tab = new Map();
  globalThis.window = { sessionStorage: {
    getItem(key) { return tab.get(key) ?? null; },
    setItem(key, value) { tab.set(key, value); },
    removeItem(key) { tab.delete(key); },
  } };
  try {
    globalThis.fetch = data.fetcher("owner-before");
    const owner = mountedHost();
    await owner.settle();
    enter(owner, "Source ID", sourceID);
    enter(owner, "Source reference", sourceRef);
    await click(owner, "Preview exact source and share state");
    enter(owner, "Target item ID", targetID);
    enter(owner, "Surviving cited sibling item ID", siblingID);
    enter(owner, "Revoked recipient grant ID", grantID);
    await click(owner, "Review exact cited target before source removal");
    const confirm = nodes(owner.render(), (node) => node.type === "label" &&
      text(node).includes("I reviewed this exact source reference"))[0];
    nodes(confirm, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
    const blocked = await click(owner, "Forget exact synthetic source row");
    assert.equal(data.state.postCount, 1);
    assert.equal(data.state.sourcePresent, false);
    assert.match(text(blocked), /could not be reloaded|synthetic owner overview unavailable/i);
    assert.equal(tab.size, 1, "the redacted exact recovery reference survives failed owner refresh");
    assert.deepEqual(JSON.parse([...tab.values()][0]), {
      schema_version: 2, adult_id: adultID, compartment_id: compartmentID,
      source_id: sourceID, source_ref: sourceRef, store_id: "store-synth-source",
      target_item_id: targetID, sibling_item_id: siblingID, revoked_grant_id: grantID,
    });

    globalThis.fetch = data.fetcher("recipient");
    const wrongAdult = mountedHost();
    const wrongAdultView = await wrongAdult.settle();
    assert.doesNotMatch(text(wrongAdultView), /Saved guided review|synth-target-reference/);
    assert.equal(tab.size, 1, "another adult neither sees nor discards the owner's saved check");

    globalThis.fetch = data.fetcher("owner-reopened");
    const reopened = mountedHost();
    let tree = await reopened.settle();
    assert.match(text(tree), /Saved guided review/);
    assert.equal(field(tree, "Target item ID").props.value, targetID);
    assert.equal(field(tree, "Surviving cited sibling item ID").props.value, siblingID);
    assert.equal(field(tree, "Revoked recipient grant ID").props.value, grantID);
    tree = await click(reopened, "Reconcile saved source, sibling, and revoked grant by GET");
    assert.match(text(tree), /Selected source absent; cited sibling recovered/);
    assert.ok(text(tree).includes(data.sibling.citation_sha256));
    assert.match(text(tree), /Which request caused the absence remains unknown/);
    assert.ok(data.calls.filter((call) => call.session === "owner-reopened").every((call) => call.method === "GET"));

    globalThis.fetch = data.fetcher("recipient");
    const recipient = mountedHost();
    await recipient.settle();
    tree = await click(recipient, "Verify current BHG read denial");
    assert.match(text(tree), /returned 404 after a fresh permission read/);
    assert.equal(data.state.postCount, 1, "recovery must not repeat source deletion");
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("a stale post-forget owner revision cannot clear the exact saved recovery check", async () => {
  const data = fixture();
  data.state.staleOwnerRefreshAfterForget = true;
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  const tab = new Map();
  globalThis.window = { sessionStorage: {
    getItem(key) { return tab.get(key) ?? null; },
    setItem(key, value) { tab.set(key, value); },
    removeItem(key) { tab.delete(key); },
  } };
  try {
    globalThis.fetch = data.fetcher("owner-before");
    const owner = mountedHost();
    await owner.settle();
    enter(owner, "Source ID", sourceID);
    enter(owner, "Source reference", sourceRef);
    await click(owner, "Preview exact source and share state");
    enter(owner, "Target item ID", targetID);
    enter(owner, "Surviving cited sibling item ID", siblingID);
    enter(owner, "Revoked recipient grant ID", grantID);
    await click(owner, "Review exact cited target before source removal");
    const confirm = nodes(owner.render(), (node) => node.type === "label" &&
      text(node).includes("I reviewed this exact source reference"))[0];
    nodes(confirm, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
    await until(() => !button(owner.render(), "Forget exact synthetic source row").props.disabled);
    const stale = await click(owner, "Forget exact synthetic source row");
    assert.equal(data.state.postCount, 1);
    assert.equal(data.state.sourcePresent, false);
    assert.match(text(stale), /exact adult Family overview could not be reloaded/i);
    assert.doesNotMatch(text(stale), /Source row synth-target-source is absent from this active store on readback/);
    assert.equal(tab.size, 1, "a lower family revision is not a verified owner refresh");

    globalThis.fetch = data.fetcher("owner-reopened");
    const reopened = mountedHost();
    let tree = await reopened.settle();
    assert.match(text(tree), /Saved guided review/);
    tree = await click(reopened, "Reconcile saved source, sibling, and revoked grant by GET");
    assert.match(text(tree), /Selected source absent; cited sibling recovered/);
    assert.ok(text(tree).includes(data.sibling.citation_sha256));
    assert.equal(data.state.postCount, 1);
    assert.ok(data.calls.filter((call) => call.session === "owner-reopened").every((call) => call.method === "GET"));
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("restart readback refuses a revoked grant that changes between owner reads", async () => {
  const data = fixture();
  data.state.sourcePresent = false;
  data.state.familyRevision = 8;
  data.state.storeRevision = 13;
  data.state.driftGrantAfterStatusRead = true;
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  globalThis.window = { sessionStorage: { getItem() { return null; }, setItem() {}, removeItem() {} } };
  try {
    globalThis.fetch = data.fetcher("owner-reopened");
    const reopened = mountedHost();
    await reopened.settle();
    await click(reopened, "Read protected cited-source status after restart");
    await click(reopened, `Use exact source ${sourceRef} for check`);
    enter(reopened, "Target item ID", targetID);
    enter(reopened, "Surviving cited sibling item ID", siblingID);
    enter(reopened, "Revoked recipient grant ID", grantID);
    let tree = await click(reopened, "Read exact active-store state");
    assert.equal(data.state.grantRevokedAt, "2026-11-08T00:02:00Z");
    assert.match(text(tree), /family item or revoked-grant state changed during the read-only check/i);
    assert.doesNotMatch(text(tree), /Selected source absent; cited sibling recovered/);
    assert.equal(data.state.postCount, 0);

    data.state.driftGrantAfterStatusRead = false;
    tree = await click(reopened, "Read exact active-store state");
    assert.match(text(tree), /Selected source absent; cited sibling recovered/);
    assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
    assert.match(text(tree), new RegExp(siblingSourceRef));
    assert.match(text(tree), /Grant .* is revoked in the owner overview/);
    assert.ok(data.calls.filter((call) => call.session === "owner-reopened")
      .every((call) => call.method === "GET"));

    globalThis.fetch = data.fetcher("recipient");
    const recipient = mountedHost();
    await recipient.settle();
    tree = await click(recipient, "Verify current BHG read denial");
    assert.match(text(tree), /returned 404 after a fresh permission read/);
    assert.equal(data.state.postCount, 0);
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("same-revision Family refresh hides an old source, sibling, and revoked-grant readback", async () => {
  const data = fixture();
  data.state.sourcePresent = false;
  data.state.familyRevision = 8;
  data.state.storeRevision = 13;
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  globalThis.window = { sessionStorage: { getItem() { return null; }, setItem() {}, removeItem() {} } };
  try {
    globalThis.fetch = data.fetcher("owner-reopened");
    const reopened = mountedHost();
    await reopened.settle();
    await click(reopened, "Read protected cited-source status after restart");
    await click(reopened, `Use exact source ${sourceRef} for check`);
    enter(reopened, "Target item ID", targetID);
    enter(reopened, "Surviving cited sibling item ID", siblingID);
    enter(reopened, "Revoked recipient grant ID", grantID);
    let tree = await click(reopened, "Read exact active-store state");
    assert.match(text(tree), /Selected source absent; cited sibling recovered/);
    assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
    assert.match(text(tree), /Grant .* is revoked in the owner overview/);

    // A fresh service overview replaces the grant record without incrementing
    // its reported revision. Let the fast GET finish before the next render,
    // as React may batch the transient overviewCurrent=false state.
    data.state.grantRevokedAt = "2026-11-08T00:02:00Z";
    button(reopened.render(), "Refresh").props.onClick();
    for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setTimeout(done, 1));
    tree = reopened.render();
    assert.doesNotMatch(text(tree), /Selected source absent; cited sibling recovered/);
    assert.equal(nodes(tree, (node) => node.props?.["aria-label"] ===
      "Exact source, sibling citation, and revoked grant after restart").length, 0);
    tree = await reopened.settle();
    assert.doesNotMatch(text(tree), /Selected source absent; cited sibling recovered/);

    data.state.grantRevokedAt = "2026-11-08T00:01:00Z";
    await click(reopened, "Refresh");
    await click(reopened, "Read protected cited-source status after restart");
    await click(reopened, `Use exact source ${sourceRef} for check`);
    enter(reopened, "Target item ID", targetID);
    enter(reopened, "Surviving cited sibling item ID", siblingID);
    enter(reopened, "Revoked recipient grant ID", grantID);
    tree = await click(reopened, "Read exact active-store state");
    assert.match(text(tree), /Selected source absent; cited sibling recovered/);
    assert.match(text(tree), new RegExp(data.sibling.citation_sha256));

    globalThis.fetch = data.fetcher("recipient");
    const recipient = mountedHost();
    await recipient.settle();
    tree = await click(recipient, "Verify current BHG read denial");
    assert.match(text(tree), /returned 404 after a fresh permission read/);
    assert.equal(data.state.postCount, 0);
    assert.ok(data.calls.every((call) => call.method === "GET"));
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("late restart readback cannot show an old sibling citation under a changed target selection", async () => {
  const data = fixture();
  data.state.sourcePresent = false;
  data.state.familyRevision = 8;
  data.state.storeRevision = 13;
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  globalThis.window = { sessionStorage: { getItem() { return null; }, setItem() {}, removeItem() {} } };
  try {
    globalThis.fetch = data.fetcher("owner-reopened");
    const reopened = mountedHost();
    await reopened.settle();
    await click(reopened, "Read protected cited-source status after restart");
    await click(reopened, `Use exact source ${sourceRef} for check`);
    enter(reopened, "Target item ID", targetID);
    enter(reopened, "Surviving cited sibling item ID", siblingID);
    enter(reopened, "Revoked recipient grant ID", grantID);
    const queuedTargetChange = field(reopened.render(), "Target item ID").props.onChange;
    let releaseRead;
    data.state.targetReadGate = new Promise((resolve) => { releaseRead = resolve; });
    button(reopened.render(), "Read exact active-store state").props.onClick();
    await reopened.settle();
    assert.equal(data.calls.filter((call) => call.route === `${api}/compartments/${compartmentID}/items/${targetID}`).length, 1);

    // A queued input event from the old review arrives while the GET is pending.
    const changedTarget = `fitem_${"7".repeat(32)}`;
    queuedTargetChange({ target: { value: changedTarget } });
    await reopened.settle();
    releaseRead();
    let tree = await reopened.settle();
    assert.equal(field(tree, "Target item ID").props.value, changedTarget);
    assert.equal(nodes(tree, (node) => node.props?.["aria-label"] ===
      "Exact source, sibling citation, and revoked grant after restart").length, 0,
      "the old target's sibling citation and revoked-grant readback must not render under the new selection");
    assert.doesNotMatch(text(tree), /Selected source absent; cited sibling recovered/);

    data.state.targetReadGate = null;
    enter(reopened, "Target item ID", targetID);
    tree = await click(reopened, "Read exact active-store state");
    assert.match(text(tree), /Selected source absent; cited sibling recovered/);
    assert.ok(text(tree).includes(data.sibling.citation_sha256));
    assert.match(text(tree), /Grant .* is revoked in the owner overview/);
    assert.equal(data.state.postCount, 0);
    assert.ok(data.calls.every((call) => call.method === "GET"));
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("delayed revoked-device 410 cannot retain source or device readback after owner checkpoint drift", async () => {
  const data = fixture();
  data.state.sourcePresent = false;
  data.state.familyRevision = 8;
  data.state.storeRevision = 13;
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  globalThis.window = { sessionStorage: { getItem() { return null; }, setItem() {}, removeItem() {} } };
  try {
    globalThis.fetch = data.fetcher("owner-reopened");
    const reopened = mountedHost();
    await reopened.settle();
    await click(reopened, "Read protected cited-source status after restart");
    await click(reopened, `Use exact source ${sourceRef} for check`);
    enter(reopened, "Target item ID", targetID);
    enter(reopened, "Surviving cited sibling item ID", siblingID);
    enter(reopened, "Revoked recipient grant ID", grantID);
    let tree = await click(reopened, "Read exact active-store state");
    assert.match(text(tree), /Selected source absent; cited sibling recovered/);
    let releaseRead;
    data.state.deviceReadGate = new Promise((resolve) => { releaseRead = resolve; });
    button(tree, "Verify current BHG sync denial").props.onClick();
    await reopened.settle();
    assert.equal(data.calls.filter((call) => call.route === `${api}/devices/${deviceID}/changes`).length, 1);
    data.state.familyRevision += 1;
    data.state.deviceCursor += 1;
    data.state.syncCursor += 1;
    releaseRead();
    tree = await reopened.settle();
    assert.doesNotMatch(text(tree), /returned 410 after a fresh state read|Selected source absent; cited sibling recovered/,
      "neither old readback may survive the changed owner/device checkpoint");
    assert.doesNotMatch(text(tree), /synth-target-source|synth-sibling-source/,
      "stale source references are hidden with the parent overview");
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Read exact active-store state").length, 0);
    assert.equal(button(tree, "Verify current BHG sync denial").props.disabled, true,
      "the stale owner overview cannot authorize another denial check");
    assert.ok(data.calls.every((call) => call.method === "GET"));
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("mounted restart check hides sibling recovery when source custody changes during readback", async () => {
  const data = fixture();
  data.state.sourcePresent = false;
  data.state.familyRevision = 8;
  data.state.storeRevision = 13;
  data.state.driftAfterOwnerStatusRead = true;
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  globalThis.window = { sessionStorage: {
    getItem() { return null; }, setItem() {}, removeItem() {},
  } };
  try {
    globalThis.fetch = data.fetcher("owner-reopened");
    const reopened = mountedHost();
    await reopened.settle();
    await click(reopened, "Read protected cited-source status after restart");
    await click(reopened, `Use exact source ${sourceRef} for check`);
    enter(reopened, "Target item ID", targetID);
    enter(reopened, "Surviving cited sibling item ID", siblingID);
    enter(reopened, "Revoked recipient grant ID", grantID);
    await click(reopened, "Read exact active-store state");
    await until(() => text(reopened.render()).includes("source store changed during the target and sibling readback"));
    const tree = reopened.render();
    assert.match(text(tree), /source store changed during the target and sibling readback/);
    assert.doesNotMatch(text(tree), /Selected source absent; cited sibling recovered/);
    assert.equal(data.state.ownerStatusReads, 3);
    assert.equal(data.state.postCount, 0);
    assert.ok(data.calls.every((call) => call.method === "GET"));
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("lost mounted source-forget response keeps exact guided IDs across remount and reconciles by GET only", async () => {
  const data = fixture();
  data.state.losePostResponse = true;
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  const tab = new Map();
  globalThis.window = { sessionStorage: {
    getItem(key) { return tab.get(key) ?? null; },
    setItem(key, value) { tab.set(key, value); },
    removeItem(key) { tab.delete(key); },
  } };
  try {
    globalThis.fetch = data.fetcher("owner-before");
    const owner = mountedHost();
    await owner.settle();
    enter(owner, "Source ID", sourceID);
    enter(owner, "Source reference", sourceRef);
    await click(owner, "Preview exact source and share state");
    enter(owner, "Target item ID", targetID);
    enter(owner, "Surviving cited sibling item ID", siblingID);
    enter(owner, "Revoked recipient grant ID", grantID);
    await click(owner, "Review exact cited target before source removal");
    let tree = owner.render();
    const confirm = nodes(tree, (node) => node.type === "label" &&
      text(node).includes("I reviewed this exact source reference"))[0];
    assert.ok(confirm);
    nodes(confirm, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
    tree = await click(owner, "Forget exact synthetic source row");
    assert.equal(data.state.postCount, 1);
    assert.equal(data.state.sourcePresent, false);
    assert.match(text(tree), /outcome is unknown and no automatic retry was sent/i);
    const saved = JSON.parse([...tab.values()][0]);
    assert.deepEqual(saved, {
      schema_version: 2, adult_id: adultID, compartment_id: compartmentID,
      source_id: sourceID, source_ref: sourceRef, store_id: "store-synth-source",
      target_item_id: targetID, sibling_item_id: siblingID, revoked_grant_id: grantID,
    });
    assert.doesNotMatch(JSON.stringify(saved), /source_sha256|source_bytes|citation_quote|Synthetic retained/);

    globalThis.fetch = data.fetcher("owner-reopened");
    const reopened = mountedHost();
    tree = await reopened.settle();
    assert.equal(field(tree, "Target item ID").props.value, targetID);
    assert.equal(field(tree, "Surviving cited sibling item ID").props.value, siblingID);
    assert.equal(field(tree, "Revoked recipient grant ID").props.value, grantID);
    assert.match(text(tree), /Saved guided review/);
    const callsAtChangedScope = data.calls.length;
    enter(reopened, "Target item ID", `fitem_${"7".repeat(32)}`);
    tree = reopened.render();
    assert.equal(button(tree, "Reconcile saved source, sibling, and revoked grant by GET").props.disabled, true);
    assert.match(text(tree), /prior request outcome remains UNKNOWN/i);
    assert.equal(data.calls.length, callsAtChangedScope, "changed target scope performs no request");
    enter(reopened, "Target item ID", targetID);
    tree = await click(reopened, "Reconcile saved source, sibling, and revoked grant by GET");
    assert.match(text(tree), /Selected source absent; cited sibling recovered/);
    assert.ok(text(tree).includes(data.sibling.citation_sha256));
    assert.match(text(tree), /Which request caused the absence remains unknown/);
    assert.equal(data.state.postCount, 1);
    assert.ok(data.calls.filter((call) => call.session === "owner-reopened").every((call) => call.method === "GET"));

    globalThis.fetch = data.fetcher("recipient");
    const recipient = mountedHost();
    tree = await recipient.settle();
    tree = await click(recipient, "Verify current BHG read denial");
    assert.match(text(tree), /returned 404 after a fresh permission read/);
    assert.equal(data.state.postCount, 1);
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("older source-only tab intent remains a status check and cannot claim guided reconciliation", async () => {
  const tab = new Map([["bhg.family-source-forget.readback.v1", JSON.stringify({
    schema_version: 1, adult_id: adultID, compartment_id: compartmentID,
    source_id: sourceID, source_ref: sourceRef, store_id: "store-synth-source",
  })]]);
  const storage = {
    getItem(key) { return tab.get(key) ?? null; },
    setItem(key, value) { tab.set(key, value); },
    removeItem(key) { tab.delete(key); },
  };
  const owner = { adultID, compartmentID, familyRevision: 8, overviewCurrent: true };
  const calls = [];
  const client = {
    async status() { calls.push("status GET"); return {
      adult_id: adultID, compartment_id: compartmentID, source_id: sourceID, source_ref: sourceRef,
      store_id: "store-synth-source", store_revision: 13, source_present: false, scope: "active_store_only",
    }; },
  };
  await assert.rejects(sourceForgetPanel.reconcileSavedFamilySourceForgetJourney(
    client, { async overview() { calls.push("overview GET"); } }, storage, owner, targetID, siblingID, grantID,
  ), /older saved check binds only the source/);
  assert.deepEqual(calls, [], "legacy intent cannot infer the original target or grant before any network request");
  const status = await sourceForgetPanel.checkSavedFamilySourceStatus(client, storage, owner);
  assert.equal(status.source_present, false);
  assert.deepEqual(calls, ["status GET"]);

  const data = fixture();
  data.state.sourcePresent = false;
  data.state.familyRevision = 8;
  data.state.storeRevision = 13;
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  globalThis.fetch = data.fetcher("owner-legacy");
  globalThis.window = { sessionStorage: storage };
  try {
    const mounted = mountedHost();
    let tree = await mounted.settle();
    assert.match(text(tree), /older tab check saved only the source identity/);
    assert.equal(button(tree, "Reconcile saved source, sibling, and revoked grant by GET").props.disabled, true);
    assert.equal(button(tree, "Discard saved tab check").props.disabled, true);
    tree = await click(mounted, "Check saved exact source status");
    assert.match(text(tree), /exact source row is absent/);
    assert.equal(button(tree, "Discard saved tab check").props.disabled, false,
      "a legacy source-only check can be discarded after its exact status GET without implying item attribution");
    tree = await click(mounted, "Discard saved tab check");
    assert.match(text(tree), /prior deletion outcome and item\/grant attribution remain UNKNOWN/);
    assert.equal(data.state.postCount, 0);
    assert.ok(data.calls.every((call) => call.method === "GET"));
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});
