import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

const api = "/api/v1/family-sharing/v1";
const id = (prefix, digit) => `${prefix}_${digit.repeat(32)}`;
const ownerID = "adult-synth-copy-owner";
const recipientA = "adult-synth-copy-recipient-a";
const recipientB = "adult-synth-copy-recipient-b";
const ownerCompartment = id("fcomp", "1");
const recipientCompartmentA = id("fcomp", "2");
const recipientCompartmentB = id("fcomp", "3");
const grantAID = id("fgrant", "4");
const grantBID = id("fgrant", "5");
const invitationAID = id("finvite", "6");
const invitationBID = id("finvite", "7");
const sharedAID = id("fitem", "8");
const sharedBID = id("fitem", "9");
const siblingID = id("fitem", "a");
const operationID = id("fcopyop", "b");
const receiptID = id("fcopydisp", "c");
const now = new Date("2027-01-15T12:00:00Z");
const digest = (title, body) => createHash("sha256").update(`${title}\0${body}`).digest("hex");

let vite;
let copyUI;
let familyUI;
const mountedReact = {
  name: "f22-copy-scope-mounted-react", enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0f22-copy-scope-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0f22-copy-scope-jsx";
    return null;
  },
  load(source) {
    if (source === "\0f22-copy-scope-react") return [
      "const host = () => globalThis.__f22CopyScopeHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function lazy() { return () => null; }",
      "export function Suspense({ children }) { return children ?? null; }",
    ].join("\n");
    if (source === "\0f22-copy-scope-jsx") return [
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
  copyUI = await vite.ssrLoadModule("/src/components/FamilySharingCopyDispositionRehearsal.tsx");
  familyUI = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
});
after(async () => {
  await vite?.close();
  delete globalThis.__f22CopyScopeHookHost;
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
function mountedPanel(props) {
  const slots = [];
  let currentProps = props;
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
        slots[index]?.cleanup?.();
        const slot = { dependencies, cleanup: null };
        slots[index] = slot;
        effects.push(() => { slot.cleanup = effect(); });
      }
    },
    render() {
      cursor = 0;
      globalThis.__f22CopyScopeHookHost = host;
      return resolve(copyUI.FamilySharingCopyDispositionRehearsal(currentProps));
    },
    setProps(next) { currentProps = next; },
    dispose() { for (const slot of slots) slot?.cleanup?.(); },
    async settle() {
      for (let turn = 0; turn < 4; turn += 1) {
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
async function settleUntil(host, pattern) {
  let tree = host.render();
  for (let attempt = 0; attempt < 20 && !pattern.test(text(tree)); attempt += 1) tree = await host.settle();
  return tree;
}

function scope(grantID, invitationID, recipientAdultID, recipientCompartmentID, itemID, itemDigest, revision) {
  const grant = { id: grantID, invitation_id: invitationID, sharer_adult_id: ownerID,
    recipient_adult_id: recipientAdultID, compartment_id: ownerCompartment, item_id: itemID,
    scope: "passport.item.read", purpose: "Synthetic exact share", state: "revoked",
    granted_at: "2027-01-01T00:01:00Z", revoked_at: "2027-01-10T00:00:00Z",
    expires_at: "2027-02-01T00:00:00Z" };
  const invitation = { id: invitationID, sharer_adult_id: ownerID,
    recipient_adult_id: recipientAdultID, compartment_id: ownerCompartment, item_id: itemID,
    item_title: "Synthetic shared item", item_version: 1, item_content_sha256: itemDigest,
    scope: "passport.item.read", purpose: "Synthetic exact share", state: "accepted",
    created_at: "2027-01-01T00:00:00Z", expires_at: "2027-02-01T00:00:00Z", grant_id: grantID };
  return { currentAdultID: recipientAdultID, recipientCompartmentID, overviewRevision: revision,
    overviewCurrent: true, grant, invitation, existingPanelCopy: null, onCopyCleared: async () => {},
    clock: () => now };
}

test("recipient scope change hides a recovered copy-clear acknowledgement before effects while owner sibling stays cited", async (t) => {
  const digestA = "a".repeat(64);
  const digestB = "b".repeat(64);
  const first = scope(grantAID, invitationAID, recipientA, recipientCompartmentA, sharedAID, digestA, 10);
  const second = scope(grantBID, invitationBID, recipientB, recipientCompartmentB, sharedBID, digestB, 11);
  const reference = { grantID: grantAID, invitationID: invitationAID, recipientAdultID: recipientA,
    compartmentID: ownerCompartment, recipientCompartmentID: recipientCompartmentA,
    itemID: sharedAID, itemVersion: 1, contentSha256: digestA,
    reviewedRevision: 10, operationID };
  const storageValues = new Map();
  const recoveryStorage = { getItem: (key) => storageValues.get(key) ?? null,
    setItem: (key, value) => storageValues.set(key, String(value)),
    removeItem: (key) => storageValues.delete(key) };
  copyUI.savePendingRecipientCopyReceiptReference(recoveryStorage, reference);
  const receipt = { id: receiptID, contract_version: copyUI.familyCopyDispositionContractVersion,
    acknowledgement: "recipient_reported_local_panel_copy_cleared", grant_id: grantAID,
    invitation_id: invitationAID, sharer_adult_id: ownerID, recipient_adult_id: recipientA,
    compartment_id: ownerCompartment, recipient_compartment_id: recipientCompartmentA,
    item_id: sharedAID, item_version: 1, content_sha256: digestA,
    reviewed_revision: 10, operation_id: operationID, scope: "passport.item.read",
    grant_state_at_clear: "revoked", acknowledged_at: now.toISOString(),
    secure_erasure: "not_claimed_or_verified", remote_deletion: "not_claimed_or_verified" };
  const siblingTitle = "SYNTHETIC_OWNER_SIBLING";
  const siblingBody = "Synthetic cited sibling stays with its owner.";
  const sibling = { id: siblingID, compartment_id: ownerCompartment, title: siblingTitle,
    body: siblingBody, content_sha256: digest(siblingTitle, siblingBody), version: 1,
    created_at: now.toISOString(), updated_at: now.toISOString(),
    source_id: "synth-copy-sibling-source", source_ref: "synth-copy-sibling-ref",
    source_sha256: "c".repeat(64), citation_start_byte: 2, citation_end_byte: 18,
    citation_quote_sha256: "d".repeat(64), citation_sha256: "e".repeat(64) };
  const calls = [];
  const fetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ route, method });
    assert.equal(method, "GET", "recipient recovery and sibling review are read only");
    assert.equal(init.credentials, "same-origin");
    assert.equal(init.cache, "no-store");
    if (route === `${api}/household-exit/receipt`) return Response.json({
      contract_version: "bhg.family-sharing.household-exit.v1", receipt: null });
    if (route === `${api}/grants/${grantAID}/copy-disposition/operations/${operationID}`)
      return Response.json({ contract_version: copyUI.familyCopyDispositionContractVersion, receipt });
    if (route === `${api}/compartments/${ownerCompartment}/items/${siblingID}`)
      return Response.json({ contract_version: "bhg.family-sharing.v1", access: "owner_compartment", item: sibling });
    throw new Error(`unexpected synthetic route ${method} ${route}`);
  };
  const panel = mountedPanel({ ...first, fetcher, recoveryStorage });
  t.after(() => panel.dispose());
  let tree = await settleUntil(panel, /Check exact receipt \(read only\)/);
  const check = nodes(tree, (node) => node.type === "button" && text(node) === "Check exact receipt (read only)")[0];
  assert.ok(check && !check.props.disabled);
  check.props.onClick();
  tree = await settleUntil(panel, /Recipient BHG-managed panel-copy acknowledgement/);
  assert.match(text(tree), new RegExp(grantAID));
  assert.match(text(tree), new RegExp(digestA));

  panel.setProps({ ...first, overviewCurrent: false, fetcher, recoveryStorage });
  tree = panel.render();
  assert.equal(nodes(tree, (node) => node.props?.["aria-label"] === "Redacted synthetic local-copy acknowledgement").length, 0,
    "a stale recipient overview cannot present the prior metadata receipt as current");

  panel.setProps({ ...second, fetcher, recoveryStorage });
  tree = panel.render();
  assert.equal(nodes(tree, (node) => node.props?.["aria-label"] === "Redacted synthetic local-copy acknowledgement").length, 0,
    "another recipient must not see the old grant, item digest, or copy-clear receipt for one frame");
  assert.doesNotMatch(text(tree), new RegExp(`${grantAID}|${operationID}|${digestA}`));
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Read this exact shared item").length, 0,
    "the second recipient's revoked grant remains default-deny");
  tree = await panel.settle();
  assert.doesNotMatch(text(tree), new RegExp(`${grantAID}|${operationID}|${digestA}`));
  const ownerSibling = await familyUI.readLatestOwnedFamilyItem(ownerCompartment, siblingID, fetcher);
  assert.equal(ownerSibling.source_ref, sibling.source_ref);
  assert.equal(ownerSibling.citation_sha256, sibling.citation_sha256);
  assert.equal(ownerSibling.body, siblingBody);
  assert.ok(calls.every((call) => call.method === "GET"));

  const unresolvedPanel = mountedPanel({ ...first, fetcher, recoveryStorage });
  t.after(() => unresolvedPanel.dispose());
  await settleUntil(unresolvedPanel, /Check exact receipt \(read only\)/);
  unresolvedPanel.setProps({ ...second, fetcher, recoveryStorage });
  const changedScope = unresolvedPanel.render();
  assert.equal(nodes(changedScope, (node) => node.props?.["aria-label"] ===
    "Pending recipient copy-disposition receipt").length, 0,
  "an unresolved operation reference for the prior recipient is hidden before effects");
  assert.doesNotMatch(text(changedScope), new RegExp(`${grantAID}|${operationID}|${digestA}`));
});

test("a prior recipient's surrender confirmation cannot authorize another active grant during a scope switch", async (t) => {
  const storageValues = new Map();
  const recoveryStorage = { getItem: (key) => storageValues.get(key) ?? null,
    setItem: (key, value) => storageValues.set(key, String(value)),
    removeItem: (key) => storageValues.delete(key) };
  const active = (value) => ({ ...value, grant: {
    ...value.grant, state: "active", revoked_at: undefined,
  } });
  const first = active(scope(grantAID, invitationAID, recipientA, recipientCompartmentA, sharedAID, "a".repeat(64), 10));
  const second = active(scope(grantBID, invitationBID, recipientB, recipientCompartmentB, sharedBID, "b".repeat(64), 11));
  let writes = 0;
  const fetcher = async () => { writes += 1; throw new Error("a stale recipient action must not reach the API"); };
  const panel = mountedPanel({ ...first, fetcher, recoveryStorage });
  t.after(() => panel.dispose());
  await panel.settle();
  let tree = panel.render();
  const confirmation = nodes(tree, (node) => node.type === "label" &&
    text(node).includes("I reviewed this exact recipient grant and want future BHG reads stopped"))[0];
  assert.ok(confirmation);
  nodes(confirmation, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
  tree = panel.render();
  const endButton = (view) => nodes(view, (node) => node.type === "button" && text(node) === "End future reads")[0];
  assert.equal(endButton(tree).props.disabled, false);
  const staleClick = endButton(tree).props.onClick;

  panel.setProps({ ...second, fetcher, recoveryStorage });
  tree = panel.render();
  assert.equal(endButton(tree).props.disabled, true,
    "the old checked confirmation cannot authorize the new recipient before effects run");
  staleClick();
  await panel.settle();
  assert.equal(writes, 0, "a queued old-scope click cannot send a surrender POST after the scope changes");
});
