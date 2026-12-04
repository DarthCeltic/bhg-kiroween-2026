import assert from "node:assert/strict";
import { webcrypto } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

const STORAGE_KEY = "bhg.continuity.synthetic-preview.v1";
const ITEM_ID = "continuity-synthetic-room-note-001";
const TITLE = "Community room planning note";
const BODY_V1 = "The community room is booked for Thursday at 4:00 for the planning session.";
const BODY_V2 = "The planning session remains Thursday at 4:00. Recheck room access with the organizer on Wednesday.";

const mountedReact = {
  name: "continuity-synthetic-preview-mounted-react",
  enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0continuity-preview-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0continuity-preview-jsx";
    if (source === "../../shared/BrandIdentity") return "\0continuity-preview-brand";
    if (source === "../../shared/SeasonalExperience") return "\0continuity-preview-seasonal";
    if (source === "./ContinuityWorkshopCorrectionPreview") return "\0continuity-preview-workshop";
    if (source === "./ContinuityProvenanceReference") return "\0continuity-preview-reference";
    return null;
  },
  load(source) {
    if (source === "\0continuity-preview-react") return [
      "const host = () => globalThis.__continuitySyntheticPreviewHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
    ].join("\n");
    if (source === "\0continuity-preview-jsx") return [
      "export const Fragment = Symbol.for('react.fragment');",
      "const element = (type, props, key) => ({ type, props: props || {}, key });",
      "export const jsx = element; export const jsxs = element; export const jsxDEV = element;",
    ].join("\n");
    if (source === "\0continuity-preview-brand") return [
      "export function BHGActionIcon() { return null; }",
      "export function BrandIdentity() { return null; }",
      "export function getBHGWorkbenchHref(app) { return '/' + app + '/'; }",
    ].join("\n");
    if (source === "\0continuity-preview-seasonal") return "export function getEditionForDate() { return { id: 'test' }; }";
    if (source === "\0continuity-preview-workshop") return "export default function ContinuityWorkshopCorrectionPreview() { return null; }";
    if (source === "\0continuity-preview-reference") return [
      "import { jsx } from 'react/jsx-runtime';",
      "export function ContinuityProvenanceReference({ provenance }) {",
      "  return provenance ? jsx('output', { 'data-review-state': provenance.review_state, children: provenance.source_sha256 }) : null;",
      "}",
    ].join("\n");
    return null;
  },
};

let vite;
let previewModule;
before(async () => {
  if (!globalThis.crypto?.subtle) globalThis.crypto = webcrypto;
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    ssr: { noExternal: true },
    server: { middlewareMode: true, ws: false },
    plugins: [mountedReact],
  });
  previewModule = await vite.ssrLoadModule("/src/ContinuitySyntheticPreview.tsx");
});
after(async () => {
  await vite?.close();
  delete globalThis.__continuitySyntheticPreviewHookHost;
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

function createHost() {
  const slots = [];
  let cursor = 0;
  let effects = [];
  const host = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => {
        slots[index].value = typeof next === "function" ? next(slots[index].value) : next;
      }];
    },
    useEffect(effect, dependencies) {
      const index = cursor++;
      if (!slots[index] || !sameDependencies(slots[index].dependencies, dependencies)) {
        const slot = { dependencies, cleanup: null };
        slots[index] = slot;
        effects.push(() => { slot.cleanup = effect(); });
      }
    },
    render() {
      cursor = 0;
      globalThis.__continuitySyntheticPreviewHookHost = host;
      return resolve(previewModule.default({}));
    },
    async runEffects() {
      const pending = effects;
      effects = [];
      for (const effect of pending) effect();
    },
    dispose() {
      for (const slot of slots) slot?.cleanup?.();
    },
  };
  return host;
}

function createStorage(seed = {}) {
  const values = new Map(Object.entries(seed));
  return {
    getItem(key) { return values.has(key) ? values.get(key) : null; },
    setItem(key, value) { values.set(key, String(value)); },
    removeItem(key) { values.delete(key); },
    has(key) { return values.has(key); },
    raw(key) { return values.get(key); },
  };
}

function nodes(root, predicate, found = []) {
  if (root == null || typeof root !== "object") return found;
  if (Array.isArray(root)) {
    root.forEach((child) => nodes(child, predicate, found));
    return found;
  }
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
  const found = nodes(tree, (node) => node.type === "button" && text(node).trim() === label)[0];
  assert.ok(found, `missing ${label} button`);
  return found;
}

function mountWithStorage(t, storage) {
  const previousWindow = globalThis.window;
  globalThis.window = { localStorage: storage, location: { reload() {} } };
  t.after(() => {
    if (previousWindow === undefined) delete globalThis.window;
    else globalThis.window = previousWindow;
  });
  const host = createHost();
  host.render();
  host.runEffects();
  t.after(() => host.dispose());
  return host;
}

async function waitFor(host, predicate) {
  let tree = host.render();
  for (let attempt = 0; attempt < 100 && !predicate(tree); attempt += 1) {
    await new Promise((done) => setTimeout(done, 5));
    tree = host.render();
  }
  assert.ok(predicate(tree), "mounted preview did not reach the expected state");
  return tree;
}

function savedVersion(number, body) {
  return { number, title: TITLE, body, savedAt: 1763164800000 };
}

test("synthetic preview persists exact citations by version and reopens both on reload", async (t) => {
  const storage = createStorage();
  let host = mountWithStorage(t, storage);
  let tree = await waitFor(host, (value) => nodes(value, (node) => node.type === "button" &&
    text(node).trim() === "Save cited note to this browser profile" && !node.props.disabled).length === 1);
  const save = button(tree, "Save cited note to this browser profile");
  assert.equal(save.props.disabled, false);
  save.props.onClick();
  tree = host.render();
  let stored = JSON.parse(storage.raw(STORAGE_KEY));
  assert.equal(stored.versions[0].provenance.review_state, "owner_reviewed");
  assert.equal(stored.versions[0].provenance.source_id, "synth-continuity-room-booking-001");

  const correct = button(tree, "Correct this note");
  assert.equal(correct.props.disabled, false);
  correct.props.onClick();
  tree = host.render();
  stored = JSON.parse(storage.raw(STORAGE_KEY));
  assert.equal(stored.versions.length, 2);
  assert.equal(stored.versions[0].provenance.review_state, "owner_reviewed");
  assert.equal(stored.versions[1].provenance.review_state, "owner_corrected");
  assert.deepEqual(nodes(tree, (node) => node.type === "output").map((node) => node.props["data-review-state"]).filter(Boolean), [
    "owner_reviewed", "owner_corrected",
  ]);

  host = mountWithStorage(t, storage);
  tree = await waitFor(host, (value) => text(value).includes("REOPENED · Version 1, the correction"));
  assert.deepEqual(nodes(tree, (node) => node.type === "output").map((node) => node.props["data-review-state"]).filter(Boolean), [
    "owner_reviewed", "owner_corrected",
  ]);
  assert.match(text(tree), /not protected service or installed restart recovery/);
});

test("legacy fixed synthetic versions migrate only after exact passage validation", async (t) => {
  const legacy = {
    id: ITEM_ID,
    versions: [savedVersion(1, BODY_V1), savedVersion(2, BODY_V2)],
  };
  const storage = createStorage({ [STORAGE_KEY]: JSON.stringify(legacy) });
  const host = mountWithStorage(t, storage);
  const tree = await waitFor(host, (value) => text(value).includes("exact citation was saved with the version history"));
  const migrated = JSON.parse(storage.raw(STORAGE_KEY));
  assert.equal(migrated.versions[0].provenance.review_state, "owner_reviewed");
  assert.equal(migrated.versions[1].provenance.review_state, "owner_corrected");
  assert.deepEqual(nodes(tree, (node) => node.type === "output").map((node) => node.props["data-review-state"]).filter(Boolean), [
    "owner_reviewed", "owner_corrected",
  ]);
});

test("tampered citation is preserved until the synthetic preview key is explicitly cleared", async (t) => {
  const tampered = {
    id: ITEM_ID,
    versions: [{ ...savedVersion(1, BODY_V1), provenance: { source_id: "synth-other-record", review_state: "owner_reviewed" } }],
  };
  const originalRaw = JSON.stringify(tampered);
  const storage = createStorage({ [STORAGE_KEY]: originalRaw, "unrelated.synthetic.key": "keep" });
  const host = mountWithStorage(t, storage);
  let tree = await waitFor(host, (value) => text(value).includes("stored citation does not match"));
  assert.equal(storage.raw(STORAGE_KEY), originalRaw);
  assert.equal(button(tree, "Save cited note to this browser profile").props.disabled, true);
  button(tree, "Clear only this synthetic browser preview").props.onClick();
  tree = host.render();
  assert.equal(storage.has(STORAGE_KEY), false);
  assert.equal(storage.raw("unrelated.synthetic.key"), "keep");
  assert.equal(button(tree, "Save cited note to this browser profile").props.disabled, false);
});
