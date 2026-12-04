import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

const api = "/api/v1/family-sharing/v1";
const adultID = "adult-synth-item-owner";
const recipientID = "adult-synth-item-recipient";
const compartmentID = `fcomp_${"a".repeat(32)}`;
const recipientCompartmentID = `fcomp_${"b".repeat(32)}`;
const targetID = `fitem_${"c".repeat(32)}`;
const siblingID = `fitem_${"d".repeat(32)}`;
const grantID = `fgrant_${"e".repeat(32)}`;
const invitationID = `finvite_${"f".repeat(32)}`;
const sourceID = "synth-item-target-source";
const sourceRef = "synth-item-target-reference";
const siblingSourceID = "synth-sibling-source";
const siblingSourceRef = "synth-sibling-reference";
const sourceDigest = "1".repeat(64);
const digest = (title, body) => createHash("sha256").update(`${title}\0${body}`).digest("hex");
const json = (value, status = 200) => Response.json(value, { status });

let vite;
let family;
let formerRecipient;
const mountedReact = {
  name: "family-item-parent-mounted-react", enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0family-item-parent-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0family-item-parent-jsx";
    return null;
  },
  load(id) {
    if (id === "\0family-item-parent-react") return [
      "const host = () => globalThis.__familyItemParentHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function lazy(loader) { return loader.toString().includes('FamilyItemForgetPanel') ?",
      "  (props) => globalThis.__familyItemParentChild?.(props) ?? null : () => null; }",
      "export function Suspense({ children }) { return children ?? null; }",
    ].join("\n");
    if (id === "\0family-item-parent-jsx") return [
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
  const child = await vite.ssrLoadModule("/src/components/FamilyItemForgetPanel.tsx");
  globalThis.__familyItemParentChild = child.FamilyItemForgetPanel;
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
  formerRecipient = await vite.ssrLoadModule("/src/components/FamilyFormerRecipientDenialPanel.tsx");
});
after(async () => {
  await vite?.close();
  delete globalThis.__familyItemParentChild;
  delete globalThis.__familyItemParentHookHost;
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
function mountedHost(renderPanel = () => family.FamilySharingPanel()) {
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
      globalThis.__familyItemParentHookHost = host;
      return resolve(renderPanel());
    },
    async settle() {
      for (let turn = 0; turn < 3; turn += 1) {
        host.render();
        const pending = effects;
        effects = [];
        for (const effect of pending) effect();
        for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setImmediate(done));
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
function selectIn(tree, scope, label) {
  const section = nodes(tree, (node) => node.props?.["aria-label"] === scope)[0];
  assert.ok(section, `missing ${scope} section`);
  const parent = nodes(section, (node) => node.type === "label" && text(node).startsWith(label))[0];
  assert.ok(parent, `missing ${label} select`);
  const control = nodes(parent, (node) => node.type === "select")[0];
  assert.ok(control, `missing ${label} select control`);
  return control;
}
async function click(host, label) {
  const control = button(host.render(), label);
  assert.equal(control.props.disabled, false, `${label} is disabled`);
  control.props.onClick();
  return host.settle();
}
async function settleUntilText(host, expected, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs;
  let tree;
  do {
    tree = await host.settle();
    if (text(tree).includes(expected)) return tree;
    await new Promise((resolve) => setTimeout(resolve, 10));
  } while (Date.now() < deadline);
  assert.fail(`mounted UI did not render expected readback text: ${expected}\n${text(tree).slice(-1200)}`);
}
function fixture({ sharedSource = false } = {}) {
  const state = { targetPresent: true, sourcePresent: true, familyRevision: 7, storeRevision: 12,
    confirmCount: 0, recipientReadStatus: 404, loseConfirmResponse: false, confirmGate: null,
    previewCount: 0, freshPreviewGate: null };
  const target = {
    id: targetID, compartment_id: compartmentID, title: "Synthetic cited target",
    body: "Synthetic target wording removed from the active store", version: 1,
    created_at: "2026-11-08T00:00:00Z", updated_at: "2026-11-08T00:00:00Z",
    source_id: sourceID, source_ref: sourceRef, source_sha256: sourceDigest,
    citation_start_byte: 4, citation_end_byte: 20,
    citation_quote_sha256: "2".repeat(64), citation_sha256: "3".repeat(64),
  };
  const sibling = {
    id: siblingID, compartment_id: compartmentID, title: "Synthetic cited sibling",
    body: "Synthetic sibling wording retained for the owner", version: 1,
    created_at: "2026-11-08T00:00:00Z", updated_at: "2026-11-08T00:00:00Z",
    source_id: sharedSource ? sourceID : siblingSourceID,
    source_ref: sharedSource ? sourceRef : siblingSourceRef,
    source_sha256: sharedSource ? sourceDigest : "4".repeat(64),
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
  const ownerOverview = () => ({ ...baseOverview, adult_id: adultID, compartment_id: compartmentID,
    revision: state.familyRevision, items: state.targetPresent ? [summary(target), summary(sibling)] : [summary(sibling)],
    incoming_invitations: [], outgoing_invitations: state.targetPresent ? [invitation] : [],
    incoming_grants: [], outgoing_grants: state.targetPresent ? [grant] : [] });
  const recipientOverview = () => ({ ...baseOverview, adult_id: recipientID,
    compartment_id: recipientCompartmentID, revision: state.targetPresent ? 4 : 5, items: [],
    incoming_invitations: state.targetPresent ? [invitation] : [], outgoing_invitations: [],
    incoming_grants: state.targetPresent ? [grant] : [], outgoing_grants: [] });
  const preview = () => ({
    adult_id: adultID, compartment_id: compartmentID, item_id: targetID,
    item_title: target.title, item_version: target.version, item_created_at: target.created_at,
    item_content_sha256: target.content_sha256, item_citation_sha256: target.citation_sha256,
    family_revision: state.familyRevision, store_id: "store-synth-item",
    store_revision: state.storeRevision, active_grant_ids: [], pending_invitation_ids: [],
    linked_invitation_ids: [invitationID], linked_grant_ids: [grantID],
    copy_disposition_grant_ids: [], source_id: sourceID, source_ref: sourceRef,
    source_sha256: sourceDigest, source_sibling_item_ids: sharedSource ? [siblingID] : [],
    source_disposition: sharedSource ? "retain_for_sibling" : "remove_exclusive",
  });
  const sourceStatus = () => ({ adult_id: adultID, compartment_id: compartmentID,
    source_id: sourceID, source_ref: sourceRef, store_id: "store-synth-item",
    store_revision: state.storeRevision, source_present: state.sourcePresent, scope: "active_store_only" });
  const calls = [];
  const fetcher = (session) => async (path, init) => {
    const route = String(path);
    calls.push({ session, method: init.method, route });
    if (route === api + "/me" && init.method === "GET")
      return json(session.startsWith("recipient-") ? recipientOverview() : ownerOverview());
    if (session.startsWith("recipient-")) {
      if (route === api + "/grants/" + grantID + "/items/" + targetID && init.method === "GET")
        return state.recipientReadStatus === 404
          ? json({ error: "not found" }, 404)
          : json({ contract_version: family.familySharingContractVersion, item: target,
            access: "recipient_grant" });
      throw new Error("unexpected recipient request " + init.method + " " + route);
    }
    if (route === api + "/item-forget/preview" && init.method === "POST") {
      assert.deepEqual(JSON.parse(init.body), {
        adult_id: adultID, compartment_id: compartmentID, item_id: targetID,
      });
      state.previewCount += 1;
      if (state.previewCount === 2 && state.freshPreviewGate) await state.freshPreviewGate;
      return state.targetPresent
        ? json({ contract_version: "bhg.family-item-forget.v1", preview: preview() })
        : json({ error: "not found" }, 404);
    }
    if (route === api + "/item-forget/confirm" && init.method === "POST") {
      const reviewed = preview();
      assert.deepEqual(JSON.parse(init.body), {
        contract_version: "bhg.family-item-forget.v1", preview: reviewed, confirmed: true,
      });
      assert.equal(state.confirmCount, 0, "one exact confirmation only");
      state.confirmCount += 1;
      state.targetPresent = false;
      state.sourcePresent = sharedSource;
      state.familyRevision += 1;
      if (!sharedSource) state.storeRevision += 1;
      if (state.confirmGate) await state.confirmGate;
      if (state.loseConfirmResponse) throw new Error("synthetic accepted confirmation response lost");
      return json({ contract_version: "bhg.family-item-forget.v1", result: {
        adult_id: adultID, compartment_id: compartmentID, item_id: targetID,
        family_revision: state.familyRevision, closed_invitation_ids: [invitationID],
        closed_grant_ids: [grantID], removed_copy_disposition_grant_ids: [],
        item_absent_from_active_store: true,
        source_disposition: sharedSource ? "retain_for_sibling" : "remove_exclusive",
        source_absent_from_active_store: !sharedSource, store_revision: state.storeRevision,
        scope: "active_store_only", backup_claim: "not_managed_or_verified",
        erasure_claim: "not_securely_erased", recipient_copies: "not_claimed_or_verified",
      } });
    }
    if (route === api + "/sources/" + sourceID + "/references/" + sourceRef + "/status" &&
      init.method === "GET")
      return json({ contract_version: "bhg.family-source-forget.v1", status: sourceStatus() });
    if (route === api + "/compartments/" + compartmentID + "/items/" + targetID && init.method === "GET")
      return state.targetPresent
        ? json({ contract_version: family.familySharingContractVersion, item: target, access: "owner_compartment" })
        : json({ error: "not found" }, 404);
    if (route === api + "/compartments/" + compartmentID + "/items/" + siblingID && init.method === "GET")
      return json({ contract_version: family.familySharingContractVersion, item: sibling, access: "owner_compartment" });
    throw new Error("unexpected owner request " + init.method + " " + route);
  };
  return { state, target, sibling, calls, fetcher };
}

function tabStorage() {
  const entries = new Map();
  return {
    getItem(key) { return entries.get(key) ?? null; },
    setItem(key, value) { entries.set(key, String(value)); },
    removeItem(key) { entries.delete(key); },
  };
}

test("mounted Family item removal preserves sibling and lets the former recipient verify denial after remount", async () => {
  const data = fixture();
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  const ownerTab = tabStorage();
  const recipientTab = tabStorage();
  try {
    globalThis.window = { sessionStorage: recipientTab };
    globalThis.fetch = data.fetcher("recipient-before");
    const priorRecipient = mountedHost();
    let tree = await priorRecipient.settle();
    assert.match(text(tree), /Current recipient permission: revoked/);
    tree = await click(priorRecipient, "Remember revoked grant " + grantID);
    assert.match(text(tree), /Saved only this revoked grant and item identity/);
    assert.equal(button(tree, "Verify former grant read denial").props.disabled, true,
      "the grant is still represented in the current recipient overview");
    const saved = recipientTab.getItem("bhg.family.former-recipient-denial.v1");
    assert.match(saved, new RegExp(grantID));
    assert.doesNotMatch(saved, /Synthetic cited target|Synthetic target wording|citation|source_id/);

    globalThis.window = { sessionStorage: ownerTab };
    globalThis.fetch = data.fetcher("owner-before");
    const owner = mountedHost();
    tree = await owner.settle();
    assert.ok(nodes(tree, (node) => node.props?.["aria-label"] === "Synthetic family item forget controls").length);
    selectIn(tree, "Synthetic family item forget controls", "Exact owned item")
      .props.onChange({ target: { value: targetID } });
    tree = await click(owner, "Preview exact item, source, and shares");
    assert.match(text(tree), /Synthetic cited target/);
    assert.match(text(tree), new RegExp(data.target.citation_sha256));
    assert.match(text(tree), /exclusive synthetic source row will also be removed/);
    assert.match(text(tree), /Linked grant records removed1/);
    assert.doesNotMatch(text(tree), /Synthetic target wording removed from the active store/);
    const confirmation = nodes(tree, (node) => node.type === "label" &&
      text(node).includes("I reviewed this exact item, source disposition, and ended shares"))[0];
    assert.ok(confirmation);
    nodes(confirmation, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
    tree = await click(owner, "Forget exact synthetic family item");
    assert.equal(data.state.confirmCount, 1);
    assert.equal(data.state.targetPresent, false);
    assert.equal(data.state.sourcePresent, false);
    assert.match(text(tree), new RegExp("Item " + targetID + " is absent from this active family store"));
    assert.doesNotMatch(text(tree), /Synthetic target wording removed from the active store/);

    // This UI remount uses a fresh synthetic API adapter. The tagged SQLCipher
    // API test separately closes and reopens the real service-owned store/handler.
    globalThis.fetch = data.fetcher("owner-reopened");
    const reopened = mountedHost();
    tree = await reopened.settle();
    assert.doesNotMatch(text(tree), /Synthetic cited target/);
    assert.match(text(tree), /Synthetic cited sibling/);
    assert.equal(selectIn(tree, "Synthetic family item forget controls", "Exact owned item").props.value, "");
    selectIn(tree, "Invite an adult to one exact item", "Exact item")
      .props.onChange({ target: { value: siblingID } });
    tree = await click(reopened, "Read exact item for review");
    assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
    assert.match(text(tree), new RegExp(siblingSourceRef));
    assert.match(text(tree), /Synthetic sibling wording retained for the owner/);
    const targetRead = await data.fetcher("owner-reopened")(
      api + "/compartments/" + compartmentID + "/items/" + targetID, { method: "GET" });
    assert.equal(targetRead.status, 404);
    const sourceRead = await data.fetcher("owner-reopened")(
      api + "/sources/" + sourceID + "/references/" + sourceRef + "/status", { method: "GET" });
    assert.equal((await sourceRead.json()).status.source_present, false);
    assert.ok(data.calls.filter((call) => call.session === "owner-reopened")
      .every((call) => call.method === "GET"));
    assert.equal(data.state.confirmCount, 1);

    globalThis.window = { sessionStorage: recipientTab };
    globalThis.fetch = data.fetcher("recipient-reopened");
    const recipient = mountedHost();
    tree = await recipient.settle();
    assert.match(text(tree), /No incoming grants/);
    assert.doesNotMatch(text(tree), /Read this exact item|Synthetic cited target/);
    assert.equal(button(tree, "Verify former grant read denial").props.disabled, false);
    tree = await click(recipient, "Verify former grant read denial");
    assert.match(text(tree), /Exact former-grant read denied with HTTP 404/);
    assert.match(text(tree), /prior recipient copies and backups are not removed/);
    assert.doesNotMatch(text(tree), /Synthetic target wording removed from the active store/);
    assert.deepEqual(data.calls.filter((call) => call.session === "recipient-reopened")
      .map((call) => [call.method, call.route]), [
        ["GET", api + "/me"], ["GET", api + "/me"],
        ["GET", api + "/grants/" + grantID + "/items/" + targetID],
        ["GET", api + "/me"],
      ]);
    assert.ok(data.calls.filter((call) => call.session === "recipient-reopened")
      .every((call) => call.method === "GET"));
    assert.equal(data.state.confirmCount, 1);
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("late item-forget response cannot attach its target readback to a newly selected sibling", async () => {
  const data = fixture({ sharedSource: true });
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  const ownerTab = tabStorage();
  try {
    globalThis.window = { sessionStorage: ownerTab };
    globalThis.fetch = data.fetcher("owner-before");
    const owner = mountedHost();
    let tree = await owner.settle();
    const select = selectIn(tree, "Synthetic family item forget controls", "Exact owned item");
    select.props.onChange({ target: { value: targetID } });
    tree = await click(owner, "Preview exact item, source, and shares");
    assert.match(text(tree), new RegExp(data.target.citation_sha256));
    const confirmation = nodes(tree, (node) => node.type === "label" &&
      text(node).includes("I reviewed this exact item, source disposition, and ended shares"))[0];
    nodes(confirmation, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
    const queuedSelection = selectIn(owner.render(), "Synthetic family item forget controls", "Exact owned item").props.onChange;
    let releaseConfirm;
    data.state.confirmGate = new Promise((resolve) => { releaseConfirm = resolve; });
    button(owner.render(), "Forget exact synthetic family item").props.onClick();
    await owner.settle();
    assert.equal(data.state.confirmCount, 1);
    assert.equal(data.state.targetPresent, false);

    // A queued selection event changes the item while the POST response is delayed.
    queuedSelection({ target: { value: siblingID } });
    await owner.settle();
    releaseConfirm();
    for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setImmediate(done));
    tree = owner.render(); // Inspect before revision effects run on this first frame.
    const itemControls = nodes(tree, (node) => node.props?.["aria-label"] === "Synthetic family item forget controls")[0];
    assert.equal(selectIn(tree, "Synthetic family item forget controls", "Exact owned item").props.value, siblingID);
    assert.doesNotMatch(text(itemControls), /Readback: target item absent|Item fitem_c{32} is absent/,
      "the old item's confirmation cannot appear under the sibling selection");
    assert.match(text(itemControls), /Outcome remains UNKNOWN/);
    assert.match(text(itemControls), /selected item changed during confirmation/i);

    tree = await owner.settle();
    tree = await click(owner, "Refresh");
    tree = await click(owner, "Check saved item and source with GET only");
    assert.match(text(tree), /selected item returned HTTP 404/i);
    assert.match(text(tree), /reviewed sibling summary is unchanged/);
    selectIn(tree, "Invite an adult to one exact item", "Exact item")
      .props.onChange({ target: { value: siblingID } });
    tree = await click(owner, "Read exact item for review");
    assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
    assert.equal(data.state.sourcePresent, true, "the source shared with the sibling remains");
    assert.equal(data.state.confirmCount, 1, "recovery cannot send another confirmation");
    assert.equal(data.calls.filter((call) => call.method === "POST" && call.route.endsWith("/item-forget/confirm")).length, 1);
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("changed item selection during fresh forget preview sends no confirmation POST", async () => {
  const data = fixture({ sharedSource: true });
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  try {
    globalThis.window = { sessionStorage: tabStorage() };
    globalThis.fetch = data.fetcher("owner-before");
    const owner = mountedHost();
    let tree = await owner.settle();
    selectIn(tree, "Synthetic family item forget controls", "Exact owned item")
      .props.onChange({ target: { value: targetID } });
    tree = await click(owner, "Preview exact item, source, and shares");
    const confirmation = nodes(tree, (node) => node.type === "label" &&
      text(node).includes("I reviewed this exact item, source disposition, and ended shares"))[0];
    nodes(confirmation, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
    const queuedSelection = selectIn(owner.render(), "Synthetic family item forget controls", "Exact owned item").props.onChange;
    let releasePreview;
    data.state.freshPreviewGate = new Promise((resolve) => { releasePreview = resolve; });
    button(owner.render(), "Forget exact synthetic family item").props.onClick();
    await owner.settle();
    assert.equal(data.state.previewCount, 2);
    assert.equal(data.state.confirmCount, 0);
    queuedSelection({ target: { value: siblingID } });
    await owner.settle();
    releasePreview();
    tree = await owner.settle();
    assert.equal(selectIn(tree, "Synthetic family item forget controls", "Exact owned item").props.value, siblingID);
    assert.equal(data.state.confirmCount, 0);
    assert.equal(data.state.targetPresent, true);
    assert.equal(data.calls.filter((call) => call.route.endsWith("/item-forget/confirm")).length, 0);
    assert.equal(globalThis.window.sessionStorage.getItem("bhg.family-item-forget.readback.v1"), null);
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("former-recipient UI refuses a non-404 read and never renders returned item content", async () => {
  const data = fixture();
  data.state.targetPresent = false;
  data.state.sourcePresent = false;
  data.state.familyRevision = 8;
  data.state.storeRevision = 13;
  data.state.recipientReadStatus = 200;
  const tab = tabStorage();
  tab.setItem("bhg.family.former-recipient-denial.v1", JSON.stringify({
    version: 1, recipient_adult_id: recipientID, recipient_compartment_id: recipientCompartmentID,
    sharer_adult_id: adultID, owner_compartment_id: compartmentID,
    grant_id: grantID, item_id: targetID, revoked_at: "2026-11-08T00:01:00Z",
  }));
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  globalThis.window = { sessionStorage: tab };
  globalThis.fetch = data.fetcher("recipient-reopened");
  try {
    const recipient = mountedHost();
    let tree = await recipient.settle();
    tree = await click(recipient, "Verify former grant read denial");
    assert.match(text(tree), /BHG did not confirm 404 for this exact former grant and item/);
    assert.doesNotMatch(text(tree), /Exact former-grant read denied with HTTP 404|Synthetic target wording removed/);
    assert.deepEqual(data.calls.map((call) => [call.method, call.route]), [
      ["GET", api + "/me"], ["GET", api + "/me"],
      ["GET", api + "/grants/" + grantID + "/items/" + targetID],
    ]);
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});

test("former-recipient denial hides a prior grant and 404 before changed-scope effects run", async () => {
  const grant = {
    id: grantID, invitation_id: invitationID, sharer_adult_id: adultID,
    recipient_adult_id: recipientID, compartment_id: compartmentID, item_id: targetID,
    scope: "passport.item.read", purpose: "Synthetic exact target", state: "revoked",
    granted_at: "2026-11-08T00:00:00Z", expires_at: "2026-11-09T00:00:00Z",
    revoked_at: "2026-11-08T00:01:00Z",
  };
  const recipientOverview = {
    contract_version: family.familySharingContractVersion, adult_id: recipientID,
    compartment_id: recipientCompartmentID, revision: 5, incoming_grants: [grant],
  };
  let overview = recipientOverview;
  let overviewCurrent = true;
  const storage = tabStorage();
  const calls = [];
  const fetcher = async (path, init) => {
    calls.push([init.method, String(path)]);
    if (String(path) === api + "/me") return json(overview);
    if (String(path) === api + "/grants/" + grantID + "/items/" + targetID)
      return json({ error: "not found" }, 404);
    throw new Error("unexpected recipient request");
  };
  const host = mountedHost(() => formerRecipient.FamilyFormerRecipientDenialPanel({
    overview, overviewCurrent, storage, fetcher,
  }));
  await host.settle();
  let tree = await click(host, "Remember revoked grant " + grantID);
  assert.match(text(tree), new RegExp(grantID));
  overview = { ...recipientOverview, revision: 6, incoming_grants: [] };
  tree = await host.settle();
  assert.equal(button(tree, "Verify former grant read denial").props.disabled, false);
  tree = await click(host, "Verify former grant read denial");
  assert.match(text(tree), /Exact former-grant read denied with HTTP 404 at recipient revision 6/);
  assert.deepEqual(calls.map(([method]) => method), ["GET", "GET", "GET"]);

  // A refreshed recipient view can revoke the 404 conclusion even when a
  // caller presents the same revision. Never display it beside a live grant.
  overview = { ...overview, incoming_grants: [{
    ...grant, id: `fgrant_${"a".repeat(32)}`, state: "active", revoked_at: null,
  }] };
  tree = host.render();
  assert.equal(button(tree, "Verify former grant read denial").props.disabled, true);
  assert.doesNotMatch(text(tree), /BHG returned 404|Exact former-grant read denied with HTTP 404/,
    "a current active grant invalidates the prior denial even before effects clear it");
  assert.deepEqual(calls.map(([method]) => method), ["GET", "GET", "GET"],
    "refreshed permission display performs no read or write");
  overview = { ...overview, incoming_grants: [] };

  overview = { ...overview, revision: 7 };
  tree = host.render();
  assert.doesNotMatch(text(tree), /BHG returned 404|Exact former-grant read denied with HTTP 404/,
    "a new revision cannot inherit the previous denial before effects clear it");
  overview = { ...overview, adult_id: "adult-synth-item-other",
    compartment_id: `fcomp_${"9".repeat(32)}`, revision: 6 };
  tree = host.render();
  assert.doesNotMatch(text(tree), new RegExp(`${grantID}|${targetID}|${recipientID}|HTTP 404`),
    "another adult cannot see the previous recipient's tab reference or status for one frame");
  overview = { ...recipientOverview, revision: 6, incoming_grants: [] };
  overviewCurrent = false;
  assert.doesNotMatch(text(host.render()), new RegExp(`${grantID}|HTTP 404`),
    "a stale recipient overview hides its reference until fresh permission state returns");
  assert.deepEqual(calls.map(([method]) => method), ["GET", "GET", "GET"],
    "prop changes and refresh visibility never send a write or another item read");
});

test("a delayed former-recipient 404 cannot become current after an A to B to A view change", async (t) => {
  const grant = {
    id: grantID, invitation_id: invitationID, sharer_adult_id: adultID,
    recipient_adult_id: recipientID, compartment_id: compartmentID, item_id: targetID,
    scope: "passport.item.read", purpose: "Synthetic exact target", state: "revoked",
    granted_at: "2026-11-08T00:00:00Z", expires_at: "2026-11-09T00:00:00Z",
    revoked_at: "2026-11-08T00:01:00Z",
  };
  const recipientOverview = {
    contract_version: family.familySharingContractVersion, adult_id: recipientID,
    compartment_id: recipientCompartmentID, revision: 5, incoming_grants: [grant],
  };
  let overview = recipientOverview;
  let overviewCurrent = true;
  const storage = tabStorage();
  const calls = [];
  let overviewReads = 0;
  let releaseOldRead;
  const oldRead = new Promise((resolve) => { releaseOldRead = resolve; });
  t.after(() => releaseOldRead());
  const fetcher = async (path, init) => {
    calls.push([init.method, String(path)]);
    if (String(path) === api + "/me") {
      overviewReads += 1;
      const captured = json(overview);
      if (overviewReads === 2) await oldRead;
      return captured;
    }
    if (String(path) === api + "/grants/" + grantID + "/items/" + targetID)
      return json({ error: "not found" }, 404);
    throw new Error("unexpected recipient request");
  };
  const host = mountedHost(() => formerRecipient.FamilyFormerRecipientDenialPanel({
    overview, overviewCurrent, storage, fetcher,
  }));
  await host.settle();
  await click(host, "Remember revoked grant " + grantID);
  overview = { ...recipientOverview, revision: 6, incoming_grants: [] };
  await host.settle();
  button(host.render(), "Verify former grant read denial").props.onClick();
  await host.settle();
  assert.equal(overviewReads, 2, "the final recipient permission GET is pending");
  assert.doesNotMatch(text(host.render()), /Exact former-grant read denied with HTTP 404/);

  overview = { ...overview, adult_id: "adult-synth-item-other",
    compartment_id: `fcomp_${"9".repeat(32)}` };
  assert.doesNotMatch(text(host.render()), new RegExp(`${grantID}|${targetID}|HTTP 404`));
  await host.settle();
  overview = { ...recipientOverview, revision: 6, incoming_grants: [] };
  await host.settle();
  releaseOldRead();
  await host.settle();
  assert.doesNotMatch(text(host.render()), /Exact former-grant read denied with HTTP 404|BHG returned 404/,
    "the pre-switch denial must require a new exact recipient check");
  assert.equal(calls.filter(([method]) => method !== "GET").length, 0);
  const tree = await click(host, "Verify former grant read denial");
  assert.match(text(tree), /Exact former-grant read denied with HTTP 404 at recipient revision 6/);
  assert.deepEqual(calls.map(([method]) => method), Array(6).fill("GET"));
  overview = { ...overview, incoming_grants: [{ ...grant, id: `fgrant_${"a".repeat(32)}`,
    state: "active", revoked_at: undefined }] };
  assert.doesNotMatch(text(host.render()), /Exact former-grant read denied with HTTP 404/);
  overview = { ...overview, incoming_grants: [] };
  assert.doesNotMatch(text(host.render()), /Exact former-grant read denied with HTTP 404/,
    "same-revision grant drift also requires a new recipient permission check");
  assert.deepEqual(calls.map(([method]) => method), Array(6).fill("GET"));
});

test("lost shared-source item forget remounts to GET-only target, retained citation, and recipient denial", async () => {
  const data = fixture({ sharedSource: true });
  assert.equal(data.target.source_id, data.sibling.source_id);
  assert.equal(data.target.source_ref, data.sibling.source_ref);
  assert.equal(data.target.source_sha256, data.sibling.source_sha256);
  assert.notEqual(data.target.citation_sha256, data.sibling.citation_sha256);
  const ownerTab = tabStorage();
  const recipientTab = tabStorage();
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  try {
    globalThis.window = { sessionStorage: recipientTab };
    globalThis.fetch = data.fetcher("recipient-before");
    const recipientBefore = mountedHost();
    await recipientBefore.settle();
    await click(recipientBefore, "Remember revoked grant " + grantID);

    globalThis.window = { sessionStorage: ownerTab };
    globalThis.fetch = data.fetcher("owner-before");
    const ownerBefore = mountedHost();
    let tree = await ownerBefore.settle();
    selectIn(tree, "Synthetic family item forget controls", "Exact owned item")
      .props.onChange({ target: { value: targetID } });
    tree = await click(ownerBefore, "Preview exact item, source, and shares");
    assert.match(text(tree), /synthetic source row will remain because another item uses it/);
    assert.match(text(tree), /Source-linked sibling items retained1/);
    assert.match(text(tree), new RegExp(`${sourceID}.*${sourceRef}`));
    assert.match(text(tree), new RegExp(data.target.citation_sha256));
    const confirmation = nodes(tree, (node) => node.type === "label" &&
      text(node).includes("I reviewed this exact item, source disposition, and ended shares"))[0];
    nodes(confirmation, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
    data.state.loseConfirmResponse = true;
    tree = await click(ownerBefore, "Forget exact synthetic family item");
    assert.match(text(tree), /response was lost.*outcome is unknown/);
    assert.equal(data.state.confirmCount, 1);
    const saved = ownerTab.getItem("bhg.family-item-forget.readback.v1");
    for (const identity of [targetID, sourceRef, siblingID]) assert.match(saved, new RegExp(identity));
    assert.doesNotMatch(saved, /Synthetic cited target|Synthetic target wording|exact reviewed passage|citation_quote|"title"/);

    // This adapter remount represents a fresh page. The tagged product test
    // separately closes and reopens the actual SQLCipher service/store.
    globalThis.fetch = data.fetcher("owner-reopened");
    const ownerReopened = mountedHost();
    tree = await ownerReopened.settle();
    assert.match(text(tree), /Recover one exact item check from this tab/);
    assert.equal(button(tree, "Preview exact item, source, and shares").props.disabled, true);
    assert.doesNotMatch(text(tree), /Forget exact synthetic family item/);
    tree = await click(ownerReopened, "Check saved item and source with GET only");
    assert.match(text(tree), /selected item returned HTTP 404 at family revision 8/);
    assert.match(text(tree), /reviewed sibling summary is unchanged/);
    assert.match(text(tree), /exact source disposition matches/);
    assert.match(text(tree), /Which request caused it remains UNKNOWN; this check used GET only/);
    assert.match(text(tree), /Recipient-held copies and backups were not removed; secure erasure is not claimed/);
    assert.ok(data.calls.filter((call) => call.session === "owner-reopened")
      .every((call) => call.method === "GET"), "remount recovery sends no second confirmation POST");
    selectIn(tree, "Invite an adult to one exact item", "Exact item")
      .props.onChange({ target: { value: siblingID } });
    tree = await click(ownerReopened, "Read exact item for review");
    tree = await settleUntilText(ownerReopened, data.sibling.citation_sha256);
    assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
    assert.match(text(tree), new RegExp(sourceRef));
    assert.match(text(tree), new RegExp(sourceDigest));
    assert.match(text(tree), /Synthetic sibling wording retained for the owner/);
    const retainedSource = await data.fetcher("owner-reopened")(
      api + "/sources/" + sourceID + "/references/" + sourceRef + "/status", { method: "GET" });
    assert.equal((await retainedSource.json()).status.source_present, true);
    assert.equal(data.state.confirmCount, 1);

    globalThis.window = { sessionStorage: ownerTab };
    globalThis.fetch = data.fetcher("recipient-reopened");
    const wrongAdult = mountedHost();
    tree = await wrongAdult.settle();
    assert.match(text(tree), /saved exact item check belongs to another adult/);
    assert.doesNotMatch(text(tree), new RegExp(`${targetID}|${sourceRef}|${siblingID}`),
      "another adult cannot view the owner's redacted recovery binding");
    assert.equal(button(tree, "Preview exact item, source, and shares").props.disabled, true);

    globalThis.window = { sessionStorage: recipientTab };
    globalThis.fetch = data.fetcher("recipient-reopened");
    const recipientReopened = mountedHost();
    tree = await recipientReopened.settle();
    assert.equal(button(tree, "Verify former grant read denial").props.disabled, false);
    tree = await click(recipientReopened, "Verify former grant read denial");
    assert.match(text(tree), /Exact former-grant read denied with HTTP 404/);
    assert.ok(data.calls.filter((call) => call.session === "recipient-reopened")
      .every((call) => call.method === "GET"));
    assert.equal(data.state.confirmCount, 1);
  } finally {
    globalThis.fetch = previousFetch;
    globalThis.window = previousWindow;
  }
});
