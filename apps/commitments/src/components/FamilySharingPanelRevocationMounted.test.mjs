import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, afterEach, before, test } from "node:test";
import { createServer } from "vite";

const api = "/api/v1/family-sharing/v1";
const id = (prefix, value) => `${prefix}_${value.repeat(32)}`;
const ownerID = "adult-synth-mounted-owner";
const recipientID = "adult-synth-mounted-recipient";
const ownerCompartment = id("fcomp", "a");
const recipientCompartment = id("fcomp", "b");
const sharedID = id("fitem", "c");
const ownerSiblingID = id("fitem", "d");
const recipientSiblingID = id("fitem", "e");
const grantID = id("fgrant", "f");
const invitationID = id("finvite", "1");
const digest = (title, body) => createHash("sha256").update(`${title}\0${body}`).digest("hex");
const summary = ({ id, compartment_id, title, content_sha256, version, created_at }) =>
  ({ id, compartment_id, title, content_sha256, version, created_at });
const json = (value, status = 200) => Response.json(value, { status });

let vite;
let family;
const mountedHosts = new Set();
const mountedReact = {
  name: "family-revoke-mounted-react", enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0family-revoke-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0family-revoke-jsx";
    return null;
  },
  load(source) {
    if (source === "\0family-revoke-react") return `
      const host = () => globalThis.__familyRevokeHookHost;
      export function useState(initial) { return host().useState(initial); }
      export function useRef(initial) { return host().useRef(initial); }
      export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }
      export function lazy() { return () => null; }
      export function Suspense({ children }) { return children ?? null; }
    `;
    if (source === "\0family-revoke-jsx") return `
      export const Fragment = Symbol.for("react.fragment");
      const element = (type, props, key) => ({ type, props: props || {}, key });
      export const jsx = element; export const jsxs = element; export const jsxDEV = element;
    `;
    return null;
  },
};

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    ssr: { noExternal: true }, server: { middlewareMode: true, ws: false }, plugins: [mountedReact] });
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
});
after(async () => {
  await vite?.close();
  delete globalThis.__familyRevokeHookHost;
});
afterEach(() => {
  for (const host of mountedHosts) host.dispose();
  mountedHosts.clear();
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

function mountedPanel() {
  const slots = [];
  let cursor = 0;
  let effects = [];
  // The fake host flattens child hooks; a scope switch can reuse an index for
  // a different hook kind, which React would keep in a separate component.
  const host = {
    useState(initial) {
      const index = cursor++;
      if (slots[index]?.kind !== "state") {
        slots[index]?.cleanup?.();
        slots[index] = { kind: "state", value: typeof initial === "function" ? initial() : initial };
      }
      return [slots[index].value, (next) => { slots[index].value = typeof next === "function" ? next(slots[index].value) : next; }];
    },
    useRef(initial) {
      const index = cursor++;
      if (slots[index]?.kind !== "ref") {
        slots[index]?.cleanup?.();
        slots[index] = { kind: "ref", value: { current: initial } };
      }
      return slots[index].value;
    },
    useEffect(effect, dependencies) {
      const index = cursor++;
      if (slots[index]?.kind !== "effect" || !sameDependencies(slots[index].dependencies, dependencies)) {
        slots[index]?.cleanup?.();
        slots[index] = { kind: "effect", dependencies, cleanup: null };
        effects.push(() => { slots[index].cleanup = effect(); });
      }
    },
    dispose() { for (const slot of slots) slot?.cleanup?.(); },
    render() {
      cursor = 0;
      globalThis.__familyRevokeHookHost = host;
      return resolve(family.FamilySharingPanel());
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
  mountedHosts.add(host);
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
  assert.ok(found, `missing ${label} button`);
  return found;
}

async function click(host, label) {
  const control = button(host.render(), label);
  assert.equal(control.props.disabled, false, `${label} is disabled`);
  control.props.onClick();
  return host.settle();
}

function fixture() {
  const before = new Date(Date.now() - 120000).toISOString();
  const grantedAt = new Date(Date.now() - 60000).toISOString();
  const expiresAt = new Date(Date.now() + 3600000).toISOString();
  const item = (itemID, compartmentID, title, body, sourceID) => ({
    id: itemID, compartment_id: compartmentID, title, body, version: 1,
    created_at: before, updated_at: before, content_sha256: digest(title, body),
    source_id: sourceID, source_ref: `${sourceID}-reference`, source_sha256: "a".repeat(64),
    citation_start_byte: 2, citation_end_byte: 18,
    citation_quote_sha256: "b".repeat(64), citation_sha256: "c".repeat(64),
  });
  const shared = item(sharedID, ownerCompartment, "SYNTHETIC_SHARED_TARGET", "Synthetic shared target body.", "synth-shared");
  const ownerSibling = item(ownerSiblingID, ownerCompartment, "SYNTHETIC_OWNER_PRIVATE", "Synthetic owner private sibling body.", "synth-owner-sibling");
  const recipientSibling = item(recipientSiblingID, recipientCompartment, "SYNTHETIC_RECIPIENT_PRIVATE", "Synthetic recipient private sibling body.", "synth-recipient-sibling");
  const grant = {
    id: grantID, invitation_id: invitationID, sharer_adult_id: ownerID, recipient_adult_id: recipientID,
    compartment_id: ownerCompartment, item_id: sharedID, scope: "passport.item.read",
    purpose: "Synthetic exact item review", state: "active", granted_at: grantedAt, expires_at: expiresAt,
  };
  const invitation = {
    id: invitationID, grant_id: grantID, sharer_adult_id: ownerID, recipient_adult_id: recipientID,
    compartment_id: ownerCompartment, item_id: sharedID, item_title: shared.title,
    item_version: shared.version, item_content_sha256: shared.content_sha256,
    scope: grant.scope, purpose: grant.purpose, state: "accepted", created_at: before, expires_at: expiresAt,
  };
  const base = {
    contract_version: family.familySharingContractVersion,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified",
    device_pairing: "not_qualified", sync_cursor: 0, devices: [],
    incoming_invitations: [], outgoing_invitations: [], incoming_grants: [], outgoing_grants: [],
  };
  return {
    shared, ownerSibling, recipientSibling,
    owner: { ...base, adult_id: ownerID, compartment_id: ownerCompartment, revision: 4,
      items: [summary(shared), summary(ownerSibling)], outgoing_invitations: [invitation], outgoing_grants: [grant] },
    recipient: { ...base, adult_id: recipientID, compartment_id: recipientCompartment, revision: 3,
      items: [summary(recipientSibling)], incoming_invitations: [invitation], incoming_grants: [grant] },
  };
}

test("mounted owner revokes one share; fresh panels deny recipient read and retain private cited siblings without another write", async (t) => {
  const previousFetch = globalThis.fetch;
  t.after(() => { globalThis.fetch = previousFetch; });
  const data = fixture();
  let owner = data.owner;
  let recipient = data.recipient;
  let session = "owner";
  const calls = [];
  globalThis.fetch = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ session, route, method, init });
    if (route === `${api}/me` && method === "GET") return json(session === "owner" ? owner : recipient);
    if (session === "owner" && route === `${api}/grants/${grantID}/revoke` && method === "POST") {
      assert.deepEqual(JSON.parse(init.body), {
        contract_version: family.familySharingContractVersion, confirm_exact_grant: true,
      });
      const revoked = { ...owner.outgoing_grants[0], state: "revoked", revoked_at: new Date().toISOString() };
      owner = { ...owner, revision: owner.revision + 1, outgoing_grants: [revoked] };
      recipient = { ...recipient, revision: recipient.revision + 1, incoming_grants: [revoked] };
      return json({ contract_version: family.familySharingContractVersion, grant: revoked });
    }
    if (session === "owner" && route === `${api}/compartments/${ownerCompartment}/items/${ownerSiblingID}` && method === "GET") {
      return json({ contract_version: family.familySharingContractVersion, item: data.ownerSibling, access: "owner_compartment" });
    }
    if (session === "recipient" && route === `${api}/grants/${grantID}/items/${sharedID}` && method === "GET") {
      return json({ error: "not found" }, 404);
    }
    if (session === "recipient" && route === `${api}/compartments/${recipientCompartment}/items/${recipientSiblingID}` && method === "GET") {
      return json({ contract_version: family.familySharingContractVersion, item: data.recipientSibling, access: "owner_compartment" });
    }
    throw new Error(`Unexpected synthetic request: ${method} ${route} as ${session}`);
  };

  const ownerPanel = mountedPanel();
  let tree = await ownerPanel.settle();
  const revokeControl = button(tree, "Revoke this grant");
  assert.equal(revokeControl.props.disabled, true, "owner must review the exact grant first");
  const revokeLabel = nodes(tree, (node) => node.type === "label" && text(node).includes("prevent future reads"))[0];
  assert.ok(revokeLabel);
  const confirm = nodes(revokeLabel, (node) => node.type === "input" && node.props.type === "checkbox")[0];
  confirm.props.onChange({ target: { checked: true } });
  tree = await click(ownerPanel, "Revoke this grant");
  assert.match(text(tree), /Revocation receipt for grant/);
  assert.match(text(tree), /No active shares/);
  assert.match(text(tree), /You revoked this share/);
  assert.equal(calls.filter((call) => call.method === "POST").length, 1);

  const afterRevoke = calls.length;
  const freshOwner = mountedPanel();
  tree = await freshOwner.settle();
  assert.match(text(tree), /SYNTHETIC_OWNER_PRIVATE/);
  assert.doesNotMatch(text(tree), /Synthetic owner private sibling body/);
  const exactItemLabel = nodes(tree, (node) => node.type === "label" && text(node).startsWith("Exact item"))[0];
  const exactItemSelect = nodes(exactItemLabel, (node) => node.type === "select")[0];
  exactItemSelect.props.onChange({ target: { value: ownerSiblingID } });
  tree = await click(freshOwner, "Read exact item for review");
  assert.match(text(tree), /Synthetic owner private sibling body/);
  assert.ok(text(tree).includes(data.ownerSibling.citation_sha256));
  assert.ok(text(tree).includes(data.ownerSibling.source_ref));
  assert.ok(calls.slice(afterRevoke).every((call) => call.method === "GET"));

  session = "recipient";
  const recipientStart = calls.length;
  const freshRecipient = mountedPanel();
  tree = await freshRecipient.settle();
  assert.match(text(tree), /Current recipient permission: revoked/);
  assert.match(text(tree), /SYNTHETIC_RECIPIENT_PRIVATE/);
  assert.doesNotMatch(text(tree), /Synthetic shared target body|Synthetic recipient private sibling body/);
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Read this exact item").length, 0);
  tree = await click(freshRecipient, "Verify current BHG read denial");
  assert.match(text(tree), /returned 404 after a fresh permission read/);
  assert.doesNotMatch(text(tree), /Synthetic shared target body|Synthetic owner private sibling body/);
  tree = await click(freshRecipient, "Read exact item for review");
  assert.match(text(tree), /Synthetic recipient private sibling body/);
  assert.ok(text(tree).includes(data.recipientSibling.citation_sha256));
  assert.doesNotMatch(text(tree), /Synthetic shared target body|Synthetic owner private sibling body/);
  assert.deepEqual(calls.slice(recipientStart).map(({ method, route }) => [method, route]), [
    ["GET", `${api}/me`], ["GET", `${api}/me`],
    ["GET", `${api}/grants/${grantID}/items/${sharedID}`],
    ["GET", `${api}/me`],
    ["GET", `${api}/compartments/${recipientCompartment}/items/${recipientSiblingID}`],
  ]);
  assert.equal(calls.filter((call) => call.method === "POST").length, 1, "fresh panels send no additional write");
  assert.ok(calls.every((call) => call.init.credentials === "same-origin" && call.init.cache === "no-store"));
});

test("a pending recipient citation read is discarded after owner revocation and its stale read control cannot retry", async (t) => {
  const previousFetch = globalThis.fetch;
  t.after(() => { releaseItemRead?.(); globalThis.fetch = previousFetch; });
  const data = fixture();
  let owner = data.owner;
  let recipient = data.recipient;
  let session = "recipient";
  let releaseItemRead;
  const pendingItemRead = new Promise((resolve) => { releaseItemRead = resolve; });
  let itemReads = 0;
  const calls = [];
  globalThis.fetch = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ session, route, method });
    if (route === `${api}/me` && method === "GET") return json(session === "owner" ? owner : recipient);
    if (session === "recipient" && route === `${api}/grants/${grantID}/items/${sharedID}` && method === "GET") {
      itemReads += 1;
      if (itemReads === 1) {
        await pendingItemRead;
        return json({ contract_version: family.familySharingContractVersion, item: data.shared, access: "passport.item.read" });
      }
      return json({ error: "not found" }, 404);
    }
    if (session === "owner" && route === `${api}/grants/${grantID}/revoke` && method === "POST") {
      const revoked = { ...owner.outgoing_grants[0], state: "revoked", revoked_at: new Date().toISOString() };
      owner = { ...owner, revision: owner.revision + 1, outgoing_grants: [revoked] };
      recipient = { ...recipient, revision: recipient.revision + 1, incoming_grants: [revoked] };
      return json({ contract_version: family.familySharingContractVersion, grant: revoked });
    }
    if (session === "owner" && route === `${api}/compartments/${ownerCompartment}/items/${ownerSiblingID}` && method === "GET") {
      return json({ contract_version: family.familySharingContractVersion, item: data.ownerSibling, access: "owner_compartment" });
    }
    throw new Error(`Unexpected synthetic request: ${method} ${route} as ${session}`);
  };

  const recipientPanel = mountedPanel();
  let tree = await recipientPanel.settle();
  const oldReadControl = button(tree, "Read this exact item").props.onClick;
  oldReadControl();
  tree = await recipientPanel.settle();
  assert.equal(itemReads, 1);
  assert.doesNotMatch(text(tree), /Exact shared source citation|Synthetic shared target body/);

  session = "owner";
  const ownerPanel = mountedPanel();
  tree = await ownerPanel.settle();
  const revokeLabel = nodes(tree, (node) => node.type === "label" && text(node).includes("prevent future reads"))[0];
  nodes(revokeLabel, (node) => node.type === "input" && node.props.type === "checkbox")[0]
    .props.onChange({ target: { checked: true } });
  await click(ownerPanel, "Revoke this grant");
  assert.equal(calls.filter((call) => call.method === "POST").length, 1);

  session = "recipient";
  releaseItemRead();
  tree = await recipientPanel.settle();
  assert.match(text(tree), /Current recipient permission: revoked/);
  assert.doesNotMatch(text(tree), /Exact shared source citation|Synthetic shared target body|synth-shared-reference/);
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Read this exact item").length, 0);
  oldReadControl();
  tree = await recipientPanel.settle();
  assert.equal(itemReads, 1, "a pre-revocation callback cannot send another read after the current grant is revoked");
  assert.doesNotMatch(text(tree), /Exact shared source citation|Synthetic shared target body/);

  session = "owner";
  const freshOwner = mountedPanel();
  tree = await freshOwner.settle();
  const exactItemLabel = nodes(tree, (node) => node.type === "label" && text(node).startsWith("Exact item"))[0];
  nodes(exactItemLabel, (node) => node.type === "select")[0].props.onChange({ target: { value: ownerSiblingID } });
  tree = await click(freshOwner, "Read exact item for review");
  assert.match(text(tree), /Synthetic owner private sibling body/);
  assert.ok(text(tree).includes(data.ownerSibling.citation_sha256));
  assert.ok(text(tree).includes(data.ownerSibling.source_ref));
  assert.equal(calls.filter((call) => call.method === "POST").length, 1);
});

test("revoked recipient denial rejects permission drift during a delayed 404, then remounts to exact denial", async (t) => {
  const previousFetch = globalThis.fetch;
  t.after(() => { globalThis.fetch = previousFetch; });
  const data = fixture();
  const revoked = { ...data.owner.outgoing_grants[0], state: "revoked", revoked_at: new Date().toISOString() };
  const owner = { ...data.owner, revision: 5, outgoing_grants: [revoked] };
  let recipient = { ...data.recipient, revision: 4, incoming_grants: [revoked] };
  let session = "recipient";
  let releaseFirstRead;
  const firstRead = new Promise((resolve) => { releaseFirstRead = resolve; });
  let holdFirstRead = true;
  const calls = [];
  globalThis.fetch = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ session, route, method });
    assert.equal(method, "GET", "recovery and sibling review remain read-only");
    if (route === `${api}/me`) return json(session === "owner" ? owner : recipient);
    if (session === "recipient" && route === `${api}/grants/${grantID}/items/${sharedID}`) {
      if (holdFirstRead) { holdFirstRead = false; await firstRead; }
      return json({ error: "not found" }, 404);
    }
    if (session === "owner" && route === `${api}/compartments/${ownerCompartment}/items/${ownerSiblingID}`)
      return json({ contract_version: family.familySharingContractVersion, item: data.ownerSibling, access: "owner_compartment" });
    throw new Error(`Unexpected synthetic request: ${method} ${route} as ${session}`);
  };

  const firstRecipient = mountedPanel();
  let tree = await firstRecipient.settle();
  button(tree, "Verify current BHG read denial").props.onClick();
  await firstRecipient.settle();
  assert.equal(calls.filter((call) => call.route === `${api}/grants/${grantID}/items/${sharedID}`).length, 1);
  recipient = { ...recipient, revision: 5, incoming_grants: [{ ...revoked, state: "active", revoked_at: undefined }] };
  releaseFirstRead();
  tree = await firstRecipient.settle();
  assert.doesNotMatch(text(tree), /returned 404 after a fresh permission read/);
  assert.match(text(tree), /recipient permission changed during the exact denial readback/i);
  assert.equal(calls.filter((call) => call.route === `${api}/grants/${grantID}/items/${sharedID}`).length, 1,
    "a changed permission blocks a second item read");

  recipient = { ...recipient, revision: 6, incoming_grants: [revoked] };
  const freshRecipient = mountedPanel();
  tree = await freshRecipient.settle();
  tree = await click(freshRecipient, "Verify current BHG read denial");
  assert.match(text(tree), /returned 404 after a fresh permission read/);
  assert.doesNotMatch(text(tree), /Synthetic shared target body/);

  session = "owner";
  const freshOwner = mountedPanel();
  tree = await freshOwner.settle();
  const exactItemLabel = nodes(tree, (node) => node.type === "label" && text(node).startsWith("Exact item"))[0];
  const exactItemSelect = nodes(exactItemLabel, (node) => node.type === "select")[0];
  exactItemSelect.props.onChange({ target: { value: ownerSiblingID } });
  tree = await click(freshOwner, "Read exact item for review");
  assert.match(text(tree), /Synthetic owner private sibling body/);
  assert.ok(text(tree).includes(data.ownerSibling.citation_sha256));
  assert.ok(text(tree).includes(data.ownerSibling.source_ref));
  assert.doesNotMatch(text(tree), /Synthetic shared target body/);
  assert.ok(calls.every((call) => call.method === "GET"));
});

test("same-revision recipient refresh hides an old revoked-grant denial until exact recheck", async (t) => {
  const previousFetch = globalThis.fetch;
  t.after(() => { globalThis.fetch = previousFetch; });
  const data = fixture();
  const revoked = { ...data.owner.outgoing_grants[0], state: "revoked", revoked_at: new Date().toISOString() };
  const owner = { ...data.owner, revision: 5, outgoing_grants: [revoked] };
  let recipient = { ...data.recipient, revision: 4, incoming_grants: [revoked] };
  let session = "recipient";
  const calls = [];
  globalThis.fetch = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ session, route, method });
    assert.equal(method, "GET", "recipient denial and sibling recovery remain read-only");
    if (route === `${api}/me`) return json(session === "owner" ? owner : recipient);
    if (session === "recipient" && route === `${api}/grants/${grantID}/items/${sharedID}`)
      return json({ error: "not found" }, 404);
    if (session === "owner" && route === `${api}/compartments/${ownerCompartment}/items/${ownerSiblingID}`)
      return json({ contract_version: family.familySharingContractVersion, item: data.ownerSibling, access: "owner_compartment" });
    throw new Error(`Unexpected synthetic request: ${method} ${route} as ${session}`);
  };

  const recipientPanel = mountedPanel();
  let tree = await recipientPanel.settle();
  tree = await click(recipientPanel, "Verify current BHG read denial");
  assert.match(text(tree), /returned 404 after a fresh permission read/);
  assert.equal(calls.filter((call) => call.route === `${api}/grants/${grantID}/items/${sharedID}`).length, 1);

  // The current recipient GET replaces the accepted invitation at the same
  // family revision. A prior 404 no longer proves this exact permission view.
  recipient = { ...recipient, incoming_invitations: [{ ...recipient.incoming_invitations[0],
    item_content_sha256: "d".repeat(64) }] };
  button(recipientPanel.render(), "Refresh").props.onClick();
  for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setImmediate(done));
  tree = recipientPanel.render(); // A fast GET can batch away the transient overviewCurrent=false frame.
  assert.doesNotMatch(text(tree), /returned 404 after a fresh permission read/);
  tree = await recipientPanel.settle();
  assert.doesNotMatch(text(tree), /returned 404 after a fresh permission read/);
  assert.equal(calls.filter((call) => call.route === `${api}/grants/${grantID}/items/${sharedID}`).length, 1,
    "refresh alone must not repeat the revoked-grant item GET");
  tree = await click(recipientPanel, "Verify current BHG read denial");
  assert.match(text(tree), /returned 404 after a fresh permission read/);
  assert.equal(calls.filter((call) => call.route === `${api}/grants/${grantID}/items/${sharedID}`).length, 2);

  session = "owner";
  const ownerPanel = mountedPanel();
  tree = await ownerPanel.settle();
  const exactItemLabel = nodes(tree, (node) => node.type === "label" && text(node).startsWith("Exact item"))[0];
  const exactItemSelect = nodes(exactItemLabel, (node) => node.type === "select")[0];
  exactItemSelect.props.onChange({ target: { value: ownerSiblingID } });
  tree = await click(ownerPanel, "Read exact item for review");
  assert.match(text(tree), /Synthetic owner private sibling body/);
  assert.ok(text(tree).includes(data.ownerSibling.citation_sha256));
  assert.ok(text(tree).includes(data.ownerSibling.source_ref));
  assert.doesNotMatch(text(tree), /Synthetic shared target body/);
  assert.ok(calls.every((call) => call.method === "GET"));
});

function syntheticTabStorage() {
  const values = new Map();
  return {
    getItem(key) { return values.get(key) ?? null; },
    setItem(key, value) { values.set(key, String(value)); },
    removeItem(key) { values.delete(key); },
  };
}

test("lost synthetic device revoke response remounts to exact current-state GET readback without another write", async (t) => {
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.fetch = previousFetch; globalThis.window = previousWindow; });
  const storage = syntheticTabStorage();
  globalThis.window = { sessionStorage: storage };
  const data = fixture();
  const deviceID = id("fdevice", "2");
  const active = { id: deviceID, adult_id: ownerID, compartment_id: ownerCompartment,
    label: "Synthetic workstation A", state: "active", cursor: 2, created_at: "2026-11-08T01:00:00Z" };
  let owner = { ...data.owner, sync_cursor: 2, devices: [active] };
  const calls = [];
  globalThis.fetch = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push([method, route]);
    if (route === `${api}/me` && method === "GET") return json(owner);
    if (route === `${api}/devices/${deviceID}/revoke` && method === "POST") {
      assert.deepEqual(JSON.parse(init.body), { contract_version: family.familyDeviceSyncContractVersion, confirm_exact_device: true });
      owner = { ...owner, revision: owner.revision + 1,
        devices: [{ ...active, state: "revoked", revoked_at: "2026-11-08T01:01:00Z" }] };
      throw new Error("synthetic revoke committed but the response was lost");
    }
    if (route === `${api}/compartments/${ownerCompartment}/items/${ownerSiblingID}` && method === "GET")
      return json({ contract_version: family.familySharingContractVersion, item: data.ownerSibling, access: "owner_compartment" });
    throw new Error(`Unexpected synthetic request: ${method} ${route}`);
  };

  const first = mountedPanel();
  let tree = await first.settle();
  const confirmation = nodes(tree, (node) => node.type === "label" && text(node).includes("I reviewed this exact synthetic device ID"))[0];
  nodes(confirmation, (node) => node.type === "input" && node.props.type === "checkbox")[0]
    .props.onChange({ target: { checked: true } });
  tree = await click(first, "Revoke synthetic record");
  assert.equal(calls.filter(([method]) => method === "POST").length, 1);
  const saved = JSON.parse(storage.getItem("bhg.family-device-revoke.pending.v1"));
  assert.deepEqual(Object.keys(saved).sort(), ["adult_id", "compartment_id", "device_created_at",
    "device_cursor", "device_id", "owner_revision", "sync_cursor", "version"].sort(),
  "the tab retains only the exact redacted device and owner checkpoint");

  const afterLostResponse = calls.length;
  const reopened = mountedPanel();
  tree = await reopened.settle();
  assert.match(text(tree), /revoke response was unavailable.*current state.*revoked/i);
  assert.match(text(tree), new RegExp(deviceID));
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Revoke synthetic record").length, 0);
  const exactItemLabel = nodes(tree, (node) => node.type === "label" && text(node).startsWith("Exact item"))[0];
  nodes(exactItemLabel, (node) => node.type === "select")[0].props.onChange({ target: { value: ownerSiblingID } });
  tree = await click(reopened, "Read exact item for review");
  assert.match(text(tree), /Synthetic owner private sibling body/);
  assert.ok(text(tree).includes(data.ownerSibling.citation_sha256));
  assert.ok(calls.slice(afterLostResponse).every(([method]) => method === "GET"));
  assert.equal(calls.filter(([method]) => method === "POST").length, 1);
});

test("lost device revoke response with changed owner and device checkpoint locks stale revoke control after remount", async (t) => {
  const previousFetch = globalThis.fetch;
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.fetch = previousFetch; globalThis.window = previousWindow; });
  const storage = syntheticTabStorage();
  globalThis.window = { sessionStorage: storage };
  const data = fixture();
  const deviceID = id("fdevice", "3");
  const active = { id: deviceID, adult_id: ownerID, compartment_id: ownerCompartment,
    label: "Synthetic workstation B", state: "active", cursor: 2, created_at: "2026-11-08T01:00:00Z" };
  let owner = { ...data.owner, sync_cursor: 2, devices: [active] };
  const calls = [];
  globalThis.fetch = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push([method, route]);
    if (route === `${api}/me` && method === "GET") return json(owner);
    if (route === `${api}/devices/${deviceID}/revoke` && method === "POST") {
      owner = { ...owner, revision: owner.revision + 1,
        devices: [{ ...active, cursor: 3 }] };
      throw new Error("synthetic response lost while owner checkpoint changed");
    }
    throw new Error(`Unexpected synthetic request: ${method} ${route}`);
  };
  const first = mountedPanel();
  let tree = await first.settle();
  const confirmation = nodes(tree, (node) => node.type === "label" && text(node).includes("I reviewed this exact synthetic device ID"))[0];
  nodes(confirmation, (node) => node.type === "input" && node.props.type === "checkbox")[0]
    .props.onChange({ target: { checked: true } });
  await click(first, "Revoke synthetic record");
  const afterLostResponse = calls.length;
  const reopened = mountedPanel();
  tree = await reopened.settle();
  assert.match(text(tree), /device revoke outcome is unknown.*checkpoint changed/i);
  assert.equal(button(tree, "Revoke synthetic record").props.disabled, true,
    "a changed owner/device checkpoint cannot reuse the old confirmation");
  assert.ok(calls.slice(afterLostResponse).every(([method]) => method === "GET"));
  assert.equal(calls.filter(([method]) => method === "POST").length, 1, "remount never repeats the revoke write");
  owner = { ...data.recipient, incoming_grants: [], incoming_invitations: [], devices: [] };
  tree = await click(reopened, "Refresh");
  assert.doesNotMatch(text(tree), new RegExp(deviceID), "another adult cannot see the saved device reference");
  assert.equal(storage.getItem("bhg.family-device-revoke.pending.v1"), null);
  assert.equal(calls.filter(([method]) => method === "POST").length, 1);
});

test("changing the invitation recipient, purpose, expiry, or item clears consent and blocks stale actions", async (t) => {
  const previousFetch = globalThis.fetch;
  t.after(() => { globalThis.fetch = previousFetch; });
  const data = fixture();
  const otherRecipient = "adult-synth-mounted-other-recipient";
  let owner = data.owner;
  const calls = [];
  const postBodies = [];
  globalThis.fetch = async (input, init = {}) => {
    const route = String(input);
    const method = init.method ?? "GET";
    calls.push({ route, method });
    if (route === `${api}/me` && method === "GET") return json(owner);
    if (route === `${api}/compartments/${ownerCompartment}/items/${sharedID}` && method === "GET")
      return json({ contract_version: family.familySharingContractVersion, item: data.shared, access: "owner_compartment" });
    if (route === `${api}/compartments/${ownerCompartment}/items/${ownerSiblingID}` && method === "GET")
      return json({ contract_version: family.familySharingContractVersion, item: data.ownerSibling, access: "owner_compartment" });
    if (route === `${api}/invitations` && method === "POST") {
      const body = JSON.parse(init.body);
      postBodies.push(body);
      const selected = body.item_id === ownerSiblingID ? data.ownerSibling : data.shared;
      const invitation = {
        id: id("finvite", "2"), sharer_adult_id: ownerID, recipient_adult_id: body.recipient_adult_id,
        compartment_id: ownerCompartment, item_id: selected.id, item_title: selected.title,
        item_version: selected.version, item_content_sha256: selected.content_sha256,
        scope: "passport.item.read", purpose: body.purpose, state: "pending",
        created_at: new Date().toISOString(), expires_at: new Date(Date.now() + body.expires_in_seconds * 1000).toISOString(),
      };
      owner = { ...owner, revision: owner.revision + 1, outgoing_invitations: [...owner.outgoing_invitations, invitation] };
      return json({ contract_version: family.familySharingContractVersion, invitation }, 201);
    }
    throw new Error(`Unexpected synthetic family request: ${method} ${route}`);
  };
  const field = (tree, label, type = "input") => {
    const parent = nodes(tree, (node) => node.type === "label" && text(node).trim().startsWith(label))[0];
    assert.ok(parent, `missing ${label} label`);
    const control = nodes(parent, (node) => node.type === type)[0];
    assert.ok(control, `missing ${label} control`);
    return control;
  };
  const host = mountedPanel();
  let tree = await host.settle();
  tree = await click(host, "Read exact item for review");
  assert.match(text(tree), /SYNTHETIC_SHARED_TARGET/);
  field(tree, "Recipient synthetic adult ID").props.onChange({ target: { value: recipientID } });
  field(tree, "Purpose").props.onChange({ target: { value: "Synthetic recipient review" } });
  tree = await host.settle();
  field(tree, "I reviewed the current wording").props.onChange({ target: { checked: true } });
  tree = await host.settle();
  const staleAction = button(tree, "Create exact-item invitation");
  assert.equal(staleAction.props.disabled, false, "first exact recipient review enables one invitation");

  field(tree, "Recipient synthetic adult ID").props.onChange({ target: { value: otherRecipient } });
  tree = host.render();
  assert.equal(field(tree, "I reviewed the current wording").props.checked, false,
    "changing recipient invalidates the prior explicit share review in the next frame");
  assert.equal(button(tree, "Create exact-item invitation").props.disabled, true);
  staleAction.props.onClick();
  tree = await host.settle();
  assert.equal(calls.filter((call) => call.method === "POST").length, 0,
    "a captured button from the prior recipient cannot send that invitation after scope change");

  field(tree, "I reviewed the current wording").props.onChange({ target: { checked: true } });
  tree = await host.settle();
  const stalePurposeAction = button(tree, "Create exact-item invitation");
  field(tree, "Purpose").props.onChange({ target: { value: "Changed synthetic sharing purpose" } });
  tree = host.render();
  assert.equal(field(tree, "I reviewed the current wording").props.checked, false,
    "changing purpose invalidates the exact prior consent");
  assert.equal(button(tree, "Create exact-item invitation").props.disabled, true);
  stalePurposeAction.props.onClick();
  tree = await host.settle();
  assert.equal(calls.filter((call) => call.method === "POST").length, 0);

  field(tree, "I reviewed the current wording").props.onChange({ target: { checked: true } });
  tree = await host.settle();
  const staleExpiryAction = button(tree, "Create exact-item invitation");
  field(tree, "Expiry", "select").props.onChange({ target: { value: "86400" } });
  tree = host.render();
  assert.equal(field(tree, "I reviewed the current wording").props.checked, false,
    "changing expiry invalidates the exact prior consent");
  assert.equal(button(tree, "Create exact-item invitation").props.disabled, true);
  staleExpiryAction.props.onClick();
  tree = await host.settle();
  assert.equal(calls.filter((call) => call.method === "POST").length, 0);

  field(tree, "I reviewed the current wording").props.onChange({ target: { checked: true } });
  tree = await host.settle();
  const staleItemAction = button(tree, "Create exact-item invitation");
  field(tree, "Exact item", "select").props.onChange({ target: { value: ownerSiblingID } });
  tree = host.render();
  assert.equal(field(tree, "I reviewed the current wording").props.checked, false,
    "selecting another item invalidates the prior item and recipient review");
  assert.equal(button(tree, "Create exact-item invitation").props.disabled, true);
  staleItemAction.props.onClick();
  tree = await host.settle();
  assert.equal(calls.filter((call) => call.method === "POST").length, 0);

  tree = await click(host, "Read exact item for review");
  assert.match(text(tree), /SYNTHETIC_OWNER_PRIVATE/);
  field(tree, "I reviewed the current wording").props.onChange({ target: { checked: true } });
  tree = await host.settle();
  assert.equal(button(tree, "Create exact-item invitation").props.disabled, false);
  tree = await click(host, "Create exact-item invitation");
  assert.equal(calls.filter((call) => call.method === "POST").length, 1);
  assert.equal(postBodies[0].recipient_adult_id, otherRecipient);
  assert.equal(postBodies[0].item_id, ownerSiblingID);
  assert.equal(postBodies[0].purpose, "Changed synthetic sharing purpose");
  assert.equal(postBodies[0].expires_in_seconds, 86400);
  assert.match(text(tree), /recipient must accept it from their own authenticated session/i);
  assert.ok(owner.outgoing_invitations.some((invite) => invite.recipient_adult_id === otherRecipient));
  assert.ok(owner.items.some((item) => item.id === ownerSiblingID && item.content_sha256 === data.ownerSibling.content_sha256),
    "the newly selected cited sibling remains in the owner overview");
  assert.ok(owner.items.some((item) => item.id === sharedID && item.content_sha256 === data.shared.content_sha256),
    "the previously shared cited item remains unchanged");
});
