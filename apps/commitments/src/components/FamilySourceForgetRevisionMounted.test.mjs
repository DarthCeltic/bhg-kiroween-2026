import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let sourceUI;
const mountedReact = {
  name: "family-source-revision-mounted-react", enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0family-source-revision-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0family-source-revision-jsx";
    return null;
  },
  load(id) {
    if (id === "\0family-source-revision-react") return [
      "const host = () => globalThis.__familySourceRevisionHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function useMemo(factory) { return factory(); }",
      "export function useCallback(callback) { return callback; }",
      "export function lazy() { return () => null; }",
      "export function Suspense({ children }) { return children ?? null; }",
    ].join("\n");
    if (id === "\0family-source-revision-jsx") return [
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
  sourceUI = await vite.ssrLoadModule("/src/components/FamilySourceForgetPanel.tsx");
});
after(async () => {
  await vite?.close();
  delete globalThis.__familySourceRevisionHost;
});

const adultID = "adult-synth-cited-owner";
const compartmentID = `fcomp_${"a".repeat(32)}`;
const sourceID = "synth-cited-target";
const sourceRef = "synth-cited-reference";
const status = (storeRevision, sourcePresent) => ({
  adult_id: adultID, compartment_id: compartmentID, source_id: sourceID, source_ref: sourceRef,
  store_id: "store-synth-cited", store_revision: storeRevision, source_present: sourcePresent,
  scope: "active_store_only",
});
const owner = (familyRevision) => ({ adultID, compartmentID, familyRevision, overviewCurrent: true });

function deferred() {
  let resolve;
  const promise = new Promise((done) => { resolve = done; });
  return { promise, resolve };
}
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
function mountedPanel(initialOwner, client, recoveryStorage = null, suggestedSource = null) {
  const slots = [];
  let currentOwner = initialOwner;
  let cursor = 0;
  let pendingEffects = [];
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
        pendingEffects.push(effect);
      }
    },
    setOwner(next) { currentOwner = next; },
    render() {
      cursor = 0;
      globalThis.__familySourceRevisionHost = host;
      return resolve(sourceUI.FamilySourceForgetPanel({ owner: currentOwner, suggestedSource, client,
        journeyClient: {}, recoveryStorage, onForgot() {} }));
    },
    async settle() {
      for (let turn = 0; turn < 3; turn++) {
        host.render();
        const effects = pendingEffects;
        pendingEffects = [];
        for (const effect of effects) effect();
        for (let tick = 0; tick < 8; tick++) await new Promise((done) => setImmediate(done));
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
  const match = nodes(tree, (node) => node.type === "button" && text(node) === label)[0];
  assert.ok(match, `missing ${label}`);
  return match;
}
async function click(panel, label) {
  const control = button(panel.render(), label);
  assert.equal(control.props.disabled, false);
  control.props.onClick();
  return panel.settle();
}

function input(tree, label) {
  const field = nodes(tree, (node) => node.type === "label" && text(node).startsWith(label))[0];
  assert.ok(field, `missing ${label}`);
  return nodes(field, (node) => node.type === "input")[0];
}
function inputValue(tree, label) { return input(tree, label)?.props.value; }

test("suggested source waits for current adult citation scope and ignores a queued old-scope click", async () => {
  const calls = [];
  let nextList = [status(12, true)];
  const client = {
    async listCitedStatuses() { calls.push("GET cited statuses"); return nextList; },
    async forget() { calls.push("POST forget"); throw new Error("unexpected write"); },
  };
  const panel = mountedPanel(owner(7), client, null, { sourceID, sourceRef });
  let tree = await panel.settle();
  assert.equal(button(tree, "Use source reference from the reviewed cited item").props.disabled, true,
    "a saved review is insufficient until current protected citations are read");
  assert.equal(inputValue(tree, "Source ID"), "");

  tree = await click(panel, "Read protected cited-source status after restart");
  const oldSuggestion = button(tree, "Use source reference from the reviewed cited item");
  assert.equal(oldSuggestion.props.disabled, false);
  tree = await click(panel, "Use source reference from the reviewed cited item");
  assert.equal(inputValue(tree, "Source ID"), sourceID);
  assert.equal(inputValue(tree, "Source reference"), sourceRef);

  input(tree, "Source ID").props.onChange({ target: { value: "" } });
  input(panel.render(), "Source reference").props.onChange({ target: { value: "" } });
  nextList = [status(13, true)];
  tree = await click(panel, "Read protected cited-source status after restart");
  oldSuggestion.props.onClick(); // The previous store revision is no longer selected.
  tree = panel.render();
  assert.equal(inputValue(tree, "Source ID"), "");
  assert.equal(inputValue(tree, "Source reference"), "");

  panel.setOwner({ adultID: "adult-synth-cited-other", compartmentID: `fcomp_${"b".repeat(32)}`,
    familyRevision: 1, overviewCurrent: true });
  tree = panel.render();
  assert.doesNotMatch(text(tree), /synth-cited-target|synth-cited-reference/);
  await panel.settle();
  oldSuggestion.props.onClick(); // A queued event from the prior adult must be inert.
  tree = panel.render();
  assert.equal(inputValue(tree, "Source ID"), "");
  assert.equal(inputValue(tree, "Source reference"), "");
  nextList = [];
  tree = await click(panel, "Read protected cited-source status after restart");
  assert.equal(button(tree, "Use source reference from the reviewed cited item").props.disabled, true);
  assert.deepEqual(calls, ["GET cited statuses", "GET cited statuses", "GET cited statuses"]);
});

test("late prior-adult source preview never exposes linked IDs after a compartment switch", async () => {
  const latePreview = deferred();
  const oldLinkedItemID = `fitem_${"4".repeat(32)}`;
  const oldSourceDigest = "5".repeat(64);
  const otherAdultID = "adult-synth-cited-other";
  const otherCompartmentID = `fcomp_${"b".repeat(32)}`;
  const otherSourceID = "synth-other-cited-sibling";
  const otherSourceRef = "synth-other-cited-reference";
  const calls = [];
  const client = {
    async preview(id, ref) {
      calls.push("GET old preview");
      assert.equal(id, sourceID); assert.equal(ref, sourceRef);
      return latePreview.promise;
    },
    async listCitedStatuses() {
      calls.push("GET current cited statuses");
      return [{ ...status(13, true), adult_id: otherAdultID,
        compartment_id: otherCompartmentID, source_id: otherSourceID, source_ref: otherSourceRef }];
    },
    async forget() { calls.push("POST forget"); throw new Error("unexpected write"); },
  };
  const panel = mountedPanel(owner(7), client);
  await panel.settle();
  input(panel.render(), "Source ID").props.onChange({ target: { value: sourceID } });
  input(panel.render(), "Source reference").props.onChange({ target: { value: sourceRef } });
  button(panel.render(), "Preview exact source and share state").props.onClick();
  await panel.settle();
  assert.deepEqual(calls, ["GET old preview"]);

  panel.setOwner({ adultID: otherAdultID, compartmentID: otherCompartmentID,
    familyRevision: 2, overviewCurrent: true });
  await panel.settle(); // Scope effects clear the old owner's inputs before its GET resolves.
  latePreview.resolve({ adult_id: adultID, compartment_id: compartmentID,
    source_id: sourceID, source_ref: sourceRef, source_sha256: oldSourceDigest,
    store_id: "store-synth-cited", store_revision: 12, family_revision: 7,
    linked_item_ids: [oldLinkedItemID], active_grant_ids: [], pending_invitation_ids: [] });
  await panel.settle();
  let tree = panel.render();
  assert.doesNotMatch(text(tree), new RegExp(`${sourceID}|${sourceRef}|${oldLinkedItemID}|${oldSourceDigest}`));
  assert.equal(nodes(tree, (node) => node.type === "button" &&
    text(node) === "Forget exact synthetic source row").length, 0);
  tree = await click(panel, "Read protected cited-source status after restart");
  assert.match(text(tree), new RegExp(otherSourceRef));
  assert.doesNotMatch(text(tree), new RegExp(`${sourceRef}|${oldLinkedItemID}|${oldSourceDigest}`));
  assert.deepEqual(calls, ["GET old preview", "GET current cited statuses"]);
});

test("cited-source recovery hides a prior revision before effects and rejects a late older read", async () => {
  const delayed = deferred();
  const calls = [];
  let nextList = [status(12, true)];
  const client = {
    async listCitedStatuses() { calls.push("GET cited statuses"); return nextList instanceof Promise ? nextList : nextList; },
    async status(id, ref) { calls.push("GET exact status"); assert.equal(id, sourceID); assert.equal(ref, sourceRef); return status(14, false); },
  };
  const panel = mountedPanel(owner(7), client);
  await panel.settle();
  let tree = await click(panel, "Read protected cited-source status after restart");
  assert.match(text(tree), /synth-cited-reference.*present in this active store at revision 12/);
  const oldSelection = button(tree, `Use exact source ${sourceRef} for check`);
  assert.equal(oldSelection.props.disabled, false);

  panel.setOwner(owner(8));
  tree = panel.render(); // A new owner overview has arrived; effects have not run yet.
  assert.doesNotMatch(text(tree), /synth-cited-reference|revision 12/);
  assert.equal(nodes(tree, (node) => node.type === "button" &&
    text(node).includes("Use exact source")).length, 0);
  assert.match(text(tree), /overview changed after the last cited-source read/);
  await panel.settle();

  nextList = delayed.promise;
  button(panel.render(), "Read protected cited-source status after restart").props.onClick();
  await panel.settle();
  panel.setOwner(owner(9));
  tree = panel.render();
  assert.doesNotMatch(text(tree), /synth-cited-reference|revision 12/);
  delayed.resolve([status(13, true)]);
  await panel.settle();
  tree = panel.render();
  assert.doesNotMatch(text(tree), /synth-cited-reference|revision 13/);
  assert.match(text(tree), /overview changed after the last cited-source read/);

  nextList = [status(14, false)];
  tree = await click(panel, "Read protected cited-source status after restart");
  assert.match(text(tree), /synth-cited-reference.*absent in this active store at revision 14/);
  tree = await click(panel, `Use exact source ${sourceRef} for check`);
  tree = await click(panel, "Check exact source status");
  assert.match(text(tree), /Read-only status: exact source row absent in this active store at revision 14/);
  panel.setOwner(owner(10));
  tree = panel.render();
  assert.doesNotMatch(text(tree), /synth-cited-reference|exact source row is absent|Read-only status: exact source row absent/);
  assert.deepEqual(calls, ["GET cited statuses", "GET cited statuses", "GET cited statuses", "GET exact status"]);
});

test("old cited-source read cannot become current after an adult switch returns to the same revision", async () => {
  const delayed = deferred();
  const otherAdultID = "adult-synth-cited-other";
  const otherCompartmentID = `fcomp_${"b".repeat(32)}`;
  const otherSourceRef = "synth-other-current-reference";
  const otherOwner = { adultID: otherAdultID, compartmentID: otherCompartmentID,
    familyRevision: 1, overviewCurrent: true };
  const calls = [];
  let nextList = delayed.promise;
  const client = {
    async listCitedStatuses() { calls.push("GET protected cited statuses"); return nextList; },
    async forget() { calls.push("POST forget"); throw new Error("unexpected write"); },
  };
  const panel = mountedPanel(owner(7), client);
  await panel.settle();
  button(panel.render(), "Read protected cited-source status after restart").props.onClick();
  await panel.settle();

  panel.setOwner(otherOwner);
  let tree = await panel.settle();
  assert.doesNotMatch(text(tree), new RegExp(sourceRef));
  panel.setOwner(owner(7));
  tree = await panel.settle();
  assert.doesNotMatch(text(tree), new RegExp(sourceRef));

  delayed.resolve([status(12, true)]); // The old A-session answer arrives after A→B→A.
  tree = await panel.settle();
  assert.doesNotMatch(text(tree), /synth-cited-reference.*present in this active store at revision 12/,
    "the returned owner scope needs a new protected GET despite matching its old revision");
  assert.equal(nodes(tree, (node) => node.type === "button" &&
    text(node) === `Use exact source ${sourceRef} for check`).length, 0);

  nextList = [status(14, false)];
  tree = await click(panel, "Read protected cited-source status after restart");
  assert.match(text(tree), /synth-cited-reference.*absent in this active store at revision 14/);
  panel.setOwner(otherOwner);
  await panel.settle();
  nextList = [{ ...status(3, true), adult_id: otherAdultID,
    compartment_id: otherCompartmentID, source_id: "synth-other-current", source_ref: otherSourceRef }];
  tree = await click(panel, "Read protected cited-source status after restart");
  assert.match(text(tree), new RegExp(otherSourceRef));
  assert.doesNotMatch(text(tree), new RegExp(sourceRef));
  assert.deepEqual(calls, ["GET protected cited statuses", "GET protected cited statuses", "GET protected cited statuses"]);
});

test("saved source recovery hides references during an unavailable owner overview and resumes by GET", async () => {
  const saved = JSON.stringify({
    schema_version: 2, adult_id: adultID, compartment_id: compartmentID,
    source_id: sourceID, source_ref: sourceRef, store_id: "store-synth-cited",
    target_item_id: `fitem_${"1".repeat(32)}`,
    sibling_item_id: `fitem_${"2".repeat(32)}`,
    revoked_grant_id: `fgrant_${"3".repeat(32)}`,
  });
  const tab = new Map([["bhg.family-source-forget.readback.v1", saved]]);
  const storage = {
    getItem(key) { return tab.get(key) ?? null; },
    setItem(key, value) { tab.set(key, value); },
    removeItem(key) { tab.delete(key); },
  };
  const calls = [];
  const client = {
    async status(id, ref) {
      calls.push(`GET ${id}/${ref}`);
      return status(14, false);
    },
    async forget() { calls.push("POST forget"); throw new Error("unexpected write"); },
  };
  const panel = mountedPanel(owner(7), client, storage);
  let tree = await panel.settle();
  assert.match(text(tree), /Saved guided review/);
  assert.match(text(tree), /synth-cited-reference/);
  tree = await click(panel, "Check saved exact source status");
  assert.match(text(tree), /exact source row is absent/);
  assert.deepEqual(calls, [`GET ${sourceID}/${sourceRef}`]);

  panel.setOwner({ ...owner(7), overviewCurrent: false });
  tree = panel.render(); // Hide before the effect clears prior readback.
  assert.match(text(tree), /Source references and prior readback are hidden/);
  assert.doesNotMatch(text(tree), /synth-cited-reference|Saved guided review|exact source row is absent|Reconcile saved source/);
  await panel.settle();
  assert.deepEqual(calls, [`GET ${sourceID}/${sourceRef}`]);
  assert.equal(tab.get("bhg.family-source-forget.readback.v1"), saved);

  panel.setOwner(owner(8));
  tree = await panel.settle();
  assert.match(text(tree), /Saved guided review/);
  assert.match(text(tree), /outcome remains UNKNOWN/i);
  assert.doesNotMatch(text(tree), /exact source row is absent/);
  tree = await click(panel, "Check saved exact source status");
  assert.match(text(tree), /exact source row is absent/);
  assert.deepEqual(calls, [`GET ${sourceID}/${sourceRef}`, `GET ${sourceID}/${sourceRef}`]);
  assert.equal(tab.get("bhg.family-source-forget.readback.v1"), saved);
});
