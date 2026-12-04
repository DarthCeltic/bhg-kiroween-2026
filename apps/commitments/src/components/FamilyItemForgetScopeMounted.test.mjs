import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

const id = (prefix, digit) => `${prefix}_${digit.repeat(32)}`;
const firstCompartment = id("fcomp", "1");
const secondCompartment = id("fcomp", "2");
const targetID = id("fitem", "3");
const siblingID = id("fitem", "4");
const firstSourceRef = "synth-first-owner-source-ref";
const siblingSourceRef = "synth-second-owner-sibling-ref";
const firstCitation = "a".repeat(64);
const siblingCitation = "b".repeat(64);
const firstOwner = { adultID: "adult-synth-item-owner-one", compartmentID: firstCompartment,
  familyRevision: 7, overviewCurrent: true, items: [{ id: targetID, compartment_id: firstCompartment,
    title: "Synthetic owner one target", version: 1, created_at: "2027-01-01T00:00:00Z",
    content_sha256: "c".repeat(64) }] };
const secondOwner = { adultID: "adult-synth-item-owner-two", compartmentID: secondCompartment,
  familyRevision: 11, overviewCurrent: true, items: [{ id: siblingID, compartment_id: secondCompartment,
    title: "Synthetic owner two private sibling", version: 1, created_at: "2027-01-02T00:00:00Z",
    content_sha256: "d".repeat(64) }] };

function preview(owner, item, sourceRef, citation) {
  return { adult_id: owner.adultID, compartment_id: owner.compartmentID,
    item_id: item.id, item_title: item.title, item_version: item.version,
    item_created_at: item.created_at, item_content_sha256: item.content_sha256,
    item_citation_sha256: citation, family_revision: owner.familyRevision,
    store_id: "store-synth-item-scope", store_revision: 15,
    active_grant_ids: [], pending_invitation_ids: [], linked_invitation_ids: [],
    linked_grant_ids: [], copy_disposition_grant_ids: [],
    source_id: `synth-${item.id}-source`, source_ref: sourceRef,
    source_sha256: "e".repeat(64), source_sibling_item_ids: [],
    source_disposition: "remove_exclusive" };
}

let vite;
let itemForget;
const mountedReact = {
  name: "f14-item-forget-scope-react", enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0f14-item-forget-scope-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0f14-item-forget-scope-jsx";
    return null;
  },
  load(source) {
    if (source === "\0f14-item-forget-scope-react") return [
      "const host = () => globalThis.__f14ItemForgetScopeHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
    ].join("\n");
    if (source === "\0f14-item-forget-scope-jsx") return [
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
  itemForget = await vite.ssrLoadModule("/src/components/FamilyItemForgetPanel.tsx");
});
after(async () => {
  await vite?.close();
  delete globalThis.__f14ItemForgetScopeHost;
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
function mountedPanel(initialOwner, client, recoveryStorage) {
  const slots = [];
  let owner = initialOwner;
  let cursor = 0;
  let effects = [];
  const host = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => { slots[index].value = typeof next === "function" ? next(slots[index].value) : next; }];
    },
    useEffect(effect, dependencies) {
      const index = cursor++;
      if (!slots[index] || !sameDependencies(slots[index].dependencies, dependencies)) {
        slots[index] = { dependencies };
        effects.push(effect);
      }
    },
    useRef(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: { current: initial } };
      return slots[index].value;
    },
    render() {
      cursor = 0;
      globalThis.__f14ItemForgetScopeHost = host;
      return resolve(itemForget.FamilyItemForgetPanel({ owner, client, recoveryStorage, onForgot() {} }));
    },
    setOwner(next) { owner = next; },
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
function control(tree, label) {
  const found = nodes(tree, (node) => node.type === "button" && text(node) === label)[0];
  assert.ok(found, `missing ${label} button`);
  return found;
}
async function settleUntil(host, pattern) {
  let tree = host.render();
  for (let attempt = 0; attempt < 20 && !pattern.test(text(tree)); attempt += 1) tree = await host.settle();
  return tree;
}

test("item-forget review hides the first owner's cited target before another compartment can act", async () => {
  const calls = [];
  const client = { async preview(adult, compartment, item) {
    calls.push(["preview", adult, compartment, item]);
    if (adult === firstOwner.adultID && compartment === firstCompartment && item === targetID)
      return preview(firstOwner, firstOwner.items[0], firstSourceRef, firstCitation);
    if (adult === secondOwner.adultID && compartment === secondCompartment && item === siblingID)
      return preview(secondOwner, secondOwner.items[0], siblingSourceRef, siblingCitation);
    throw new Error("cross-compartment preview denied");
  }, async confirm() { calls.push(["confirm"]); throw new Error("no synthetic forget write expected"); },
  async overview() { throw new Error("no overview read expected"); },
  async sourceStatus() { throw new Error("no source read expected"); } };
  const entries = new Map();
  const storage = { getItem: (key) => entries.get(key) ?? null,
    setItem: (key, value) => entries.set(key, String(value)), removeItem: (key) => entries.delete(key) };
  const panel = mountedPanel(firstOwner, client, storage);
  let tree = await panel.settle();
  const itemSelect = (view) => nodes(view, (node) => node.type === "select")[0];
  itemSelect(tree).props.onChange({ target: { value: targetID } });
  tree = panel.render();
  control(tree, "Preview exact item, source, and shares").props.onClick();
  tree = await settleUntil(panel, new RegExp(firstSourceRef));
  assert.match(text(tree), new RegExp(firstCitation));
  const confirm = nodes(tree, (node) => node.type === "input" && node.props.type === "checkbox")[0];
  confirm.props.onChange({ target: { checked: true } });
  tree = panel.render();
  assert.equal(control(tree, "Forget exact synthetic family item").props.disabled, false);
  const staleForgetClick = control(tree, "Forget exact synthetic family item").props.onClick;

  panel.setOwner(secondOwner);
  tree = panel.render();
  assert.doesNotMatch(text(tree), new RegExp(`${firstSourceRef}|${firstCitation}|Synthetic owner one target`),
    "the prior compartment's review must be hidden in the first new-owner frame");
  assert.equal(nodes(tree, (node) => node.type === "button" &&
    text(node) === "Forget exact synthetic family item").length, 0);
  assert.equal(control(tree, "Preview exact item, source, and shares").props.disabled, true,
    "the previous owner's selected ID cannot preview under the new compartment");
  staleForgetClick();
  await panel.settle();
  assert.deepEqual(calls, [["preview", firstOwner.adultID, firstCompartment, targetID]],
    "a queued old-owner click cannot make another preview or forget request");

  tree = await panel.settle();
  itemSelect(tree).props.onChange({ target: { value: siblingID } });
  tree = panel.render();
  control(tree, "Preview exact item, source, and shares").props.onClick();
  tree = await settleUntil(panel, new RegExp(siblingSourceRef));
  assert.match(text(tree), new RegExp(siblingCitation));
  assert.doesNotMatch(text(tree), new RegExp(firstSourceRef));
  panel.setOwner({ ...secondOwner, familyRevision: secondOwner.familyRevision + 1 });
  tree = panel.render();
  assert.doesNotMatch(text(tree), new RegExp(`${siblingSourceRef}|${siblingCitation}`),
    "a changed family revision also hides the previously reviewed citation");
  assert.deepEqual(calls, [
    ["preview", firstOwner.adultID, firstCompartment, targetID],
    ["preview", secondOwner.adultID, secondCompartment, siblingID],
  ]);
});

test("a delayed old-compartment preview cannot return as a current review after owner switching", async () => {
  let releasePreview;
  const pendingPreview = new Promise((resolve) => { releasePreview = resolve; });
  const calls = [];
  const client = { async preview(adult, compartment, item) {
    calls.push([adult, compartment, item]);
    return pendingPreview;
  }, async confirm() { assert.fail("no forget write is authorized"); },
  async overview() { assert.fail("no overview read is expected"); },
  async sourceStatus() { assert.fail("no source read is expected"); } };
  const entries = new Map();
  const storage = { getItem: (key) => entries.get(key) ?? null,
    setItem: (key, value) => entries.set(key, String(value)), removeItem: (key) => entries.delete(key) };
  const panel = mountedPanel(firstOwner, client, storage);
  let tree = await panel.settle();
  nodes(tree, (node) => node.type === "select")[0].props.onChange({ target: { value: targetID } });
  control(panel.render(), "Preview exact item, source, and shares").props.onClick();
  panel.setOwner(secondOwner);
  await panel.settle();
  releasePreview(preview(firstOwner, firstOwner.items[0], firstSourceRef, firstCitation));
  await panel.settle();
  panel.setOwner(firstOwner);
  tree = panel.render();
  assert.doesNotMatch(text(tree), new RegExp(`${firstSourceRef}|${firstCitation}`),
    "a late old-session response cannot become a new current review without another GET");
  assert.deepEqual(calls, [[firstOwner.adultID, firstCompartment, targetID]]);
});

test("saved same-source sibling readback cannot complete across A to B to A without fresh GETs", { timeout: 10_000 }, async () => {
  const sharedSibling = { ...firstOwner.items[0], id: id("fitem", "5"),
    title: "Synthetic same-source sibling", content_sha256: "6".repeat(64) };
  const beforeForget = { ...firstOwner, items: [firstOwner.items[0], sharedSibling] };
  const afterForget = { ...beforeForget, familyRevision: firstOwner.familyRevision + 1, items: [sharedSibling] };
  const reviewed = { ...preview(beforeForget, beforeForget.items[0], firstSourceRef, firstCitation),
    source_disposition: "retain_for_sibling", source_sibling_item_ids: [sharedSibling.id] };
  const entries = new Map();
  const storage = { getItem: (key) => entries.get(key) ?? null,
    setItem: (key, value) => entries.set(key, String(value)), removeItem: (key) => entries.delete(key) };
  itemForget.rememberFamilyItemForgetRecoveryIntent(storage, beforeForget, reviewed);
  const currentOverview = { contract_version: "bhg.family-sharing.v1", adult_id: afterForget.adultID,
    compartment_id: afterForget.compartmentID, revision: afterForget.familyRevision, items: [sharedSibling] };
  let releaseFirstOverview;
  const heldOverview = new Promise((done) => { releaseFirstOverview = done; });
  const calls = [];
  const client = {
    async preview() { assert.fail("saved recovery must not preview or write"); },
    async confirm() { assert.fail("saved recovery must not confirm again"); },
    async overview() {
      calls.push("overview GET");
      if (calls.length === 1) return heldOverview;
      return currentOverview;
    },
    async itemStatus(compartment, item) {
      calls.push("item GET");
      assert.equal(compartment, firstCompartment);
      assert.equal(item, targetID);
      return 404;
    },
    async sourceStatus(source, ref) {
      calls.push("source GET");
      assert.equal(source, reviewed.source_id);
      assert.equal(ref, firstSourceRef);
      return { adult_id: afterForget.adultID, compartment_id: firstCompartment,
        source_id: source, source_ref: ref, store_id: reviewed.store_id,
        store_revision: reviewed.store_revision + 1, source_present: true, scope: "active_store_only" };
    },
  };
  const panel = mountedPanel(afterForget, client, storage);
  let tree = await panel.settle();
  assert.match(text(tree), /Synthetic same-source sibling/);
  assert.equal(control(tree, "Check saved item and source with GET only").props.disabled, false);
  control(tree, "Check saved item and source with GET only").props.onClick();
  await panel.settle();
  assert.deepEqual(calls, ["overview GET"], "the first owner read must start before switching sessions");
  panel.setOwner(secondOwner);
  tree = await panel.settle();
  assert.match(text(tree), /Synthetic owner two private sibling/);
  assert.doesNotMatch(text(tree), new RegExp(firstSourceRef), "owner B never sees A's saved source reference");
  panel.setOwner(afterForget);
  await panel.settle();
  releaseFirstOverview(currentOverview);
  tree = await panel.settle();
  assert.doesNotMatch(text(tree), /Current absence is verified|reviewed sibling summary is unchanged/,
    "a completed GET from the prior A session cannot certify this new A session");
  assert.equal(control(tree, "Discard verified tab check").props.disabled, true);
  assert.deepEqual(calls, ["overview GET"], "scope drift stops the old read before target and source GETs");

  control(tree, "Check saved item and source with GET only").props.onClick();
  tree = await settleUntil(panel, /Current absence is verified/);
  assert.match(text(tree), /reviewed sibling summary is unchanged/);
  assert.match(text(tree), /Synthetic same-source sibling/);
  assert.deepEqual(calls, ["overview GET", "overview GET", "item GET", "source GET", "overview GET"],
    "fresh A recovery checks the selected target, retained shared source, and sibling without a POST");
});
