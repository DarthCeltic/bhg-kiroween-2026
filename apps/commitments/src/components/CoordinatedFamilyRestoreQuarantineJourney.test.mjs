import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let restore;

const hookPlugin = {
  name: "synthetic-family-restore-hook-runtime",
  enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0synthetic-family-restore-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0synthetic-family-restore-jsx";
    return null;
  },
  load(id) {
    if (id === "\0synthetic-family-restore-react") return `
      const host = () => globalThis.__syntheticFamilyRestoreHookHost;
      export function useState(initial) { return host().useState(initial); }
      export function useRef(initial) { return host().useRef(initial); }
      export function useEffect() {}
      export function lazy() { return () => null; }
      export function Suspense({ children }) { return children; }
    `;
    if (id === "\0synthetic-family-restore-jsx") return `
      export const Fragment = Symbol.for("react.fragment");
      const element = (type, props, key) => ({ type, props: props || {}, key });
      export const jsx = element;
      export const jsxs = element;
      export const jsxDEV = element;
    `;
    return null;
  },
};

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false }, ssr: { noExternal: true }, plugins: [hookPlugin],
  });
  restore = await vite.ssrLoadModule("/src/components/CoordinatedFamilyRestorePreview.tsx");
});

after(async () => { await vite?.close(); });

function mounted(adapter) {
  const states = [];
  const refs = [];
  let cursor = 0;
  const host = {
    useState(initial) {
      const slot = cursor++;
      if (!(slot in states)) states[slot] = typeof initial === "function" ? initial() : initial;
      return [states[slot], (next) => {
        states[slot] = typeof next === "function" ? next(states[slot]) : next;
      }];
    },
    useRef(initial) {
      const slot = cursor++;
      if (!(slot in refs)) refs[slot] = { current: initial };
      return refs[slot];
    },
    render() {
      cursor = 0;
      globalThis.__syntheticFamilyRestoreHookHost = host;
      return restore.CoordinatedFamilyRestorePreview({ adapter });
    },
  };
  return host;
}

function text(node) {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(text).join("");
  if (typeof node.type === "function") return text(node.type(node.props));
  return text(node.props?.children);
}

function find(node, predicate) {
  if (node == null || typeof node !== "object") return null;
  if (Array.isArray(node)) {
    for (const child of node) {
      const found = find(child, predicate);
      if (found) return found;
    }
    return null;
  }
  if (typeof node.type === "function") return find(node.type(node.props), predicate);
  if (predicate(node)) return node;
  return find(node.props?.children, predicate);
}

function button(tree, label) {
  const found = find(tree, (node) => node.type === "button" && text(node).includes(label));
  assert.ok(found, `missing ${label} button`);
  return found;
}

async function flush() {
  for (let turn = 0; turn < 8; turn += 1) await new Promise((resolve) => setImmediate(resolve));
}

async function stage(host) {
  let tree = host.render();
  const confirm = find(tree, (node) => node.type === "input" && node.props?.type === "checkbox");
  assert.ok(confirm);
  confirm.props.onChange({ target: { checked: true } });
  tree = host.render();
  button(tree, "Compare candidate with current checkpoint").props.onClick();
  await flush();
  return host.render();
}

function candidate() {
  return {
    revision: 8,
    compartments: [
      { id: "fcomp-a-synthetic", items: [{ id: "fitem-a-synthetic", version: 3, content_sha256: "a".repeat(64) }] },
      { id: "fcomp-b-synthetic", items: [{ id: "fitem-b-synthetic", version: 2, content_sha256: "b".repeat(64) }] },
    ],
    grants: [{ id: "fgrant-a-synthetic", compartment_id: "fcomp-a-synthetic", state: "active" }],
    devices: [{ id: "fdevice-b-synthetic", compartment_id: "fcomp-b-synthetic", state: "active" }],
  };
}

function currentCheckpoint() {
  return {
    ...candidate(), revision: 9,
    compartments: [
      { id: "fcomp-a-synthetic", items: [{ id: "fitem-a-synthetic", version: 3, content_sha256: "a".repeat(64) }] },
      { id: "fcomp-b-synthetic", items: [] },
    ],
    grants: [{ id: "fgrant-a-synthetic", compartment_id: "fcomp-a-synthetic", state: "revoked" }],
    devices: [{ id: "fdevice-b-synthetic", compartment_id: "fcomp-b-synthetic", state: "revoked" }],
    deletion_checkpoint_status: "current",
    deleted_item_ids: ["fitem-b-synthetic"],
    compartment_deletion_checkpoints: [
      { compartment_id: "fcomp-a-synthetic", status: "current", deleted_item_ids: [] },
      { compartment_id: "fcomp-b-synthetic", status: "current", deleted_item_ids: ["fitem-b-synthetic"] },
    ],
  };
}

test("quarantined preview shows conflicts and rollback point; reject, cancel, and simulated integrity failure leave current data unchanged", async () => {
  const selected = candidate();
  const current = currentCheckpoint();
  const originalSelected = structuredClone(selected);
  const originalCurrent = structuredClone(current);
  const calls = [];
  const adapter = {
    async readCandidate() { calls.push("candidate"); return selected; },
    async readCurrentCheckpoint() { calls.push("current"); return current; },
  };
  const host = mounted(adapter);
  let tree = await stage(host);
  assert.match(text(tree), /Quarantined in-memory candidate/);
  assert.match(text(tree), /Rollback point: current synthetic checkpoint revision 9, with 2 compartments/);
  assert.match(text(tree), /candidate reintroduces grant fgrant-a-synthetic/);
  assert.match(text(tree), /candidate reintroduces device fdevice-b-synthetic/);
  assert.match(text(tree), /contains deleted item fitem-b-synthetic/);
  assert.match(text(tree), /ActivationDisabled/);
  assert.doesNotMatch(text(tree), /Restore now|Activate restore/);
  assert.deepEqual(calls, ["candidate", "current"]);
  for (const [label, outcome] of [
    ["Reject candidate and verify current checkpoint", "Rejected"],
    ["Cancel rehearsal and verify current checkpoint", "Cancelled"],
    ["Simulate candidate integrity failure", "Simulated candidate integrity failure rejected"],
  ]) {
    if (label !== "Reject candidate and verify current checkpoint") tree = await stage(host);
    button(tree, label).props.onClick();
    await flush();
    tree = host.render();
    assert.ok(text(tree).includes(outcome));
    assert.match(text(tree), /current checkpoint still matches rollback point revision 9; no restore ran/);
    assert.doesNotMatch(text(tree), /Quarantined in-memory candidate|Restore now|Activate restore/);
    assert.deepEqual(selected, originalSelected);
    assert.deepEqual(current, originalCurrent);
  }
  assert.deepEqual(calls, ["candidate", "current", "current", "candidate", "current", "current", "candidate", "current", "current"]);
});

test("changed current checkpoint during cancellation never reports an unchanged rollback point", async () => {
  const selected = candidate();
  let current = currentCheckpoint();
  const adapter = {
    async readCandidate() { return selected; },
    async readCurrentCheckpoint() { return current; },
  };
  const host = mounted(adapter);
  let tree = await stage(host);
  current = { ...current, revision: current.revision + 1 };
  button(tree, "Cancel rehearsal and verify current checkpoint").props.onClick();
  await flush();
  tree = host.render();
  assert.match(text(tree), /current data is unverified and no restore was activated/);
  assert.doesNotMatch(text(tree), /current checkpoint still matches rollback point|Quarantined in-memory candidate/);
});
