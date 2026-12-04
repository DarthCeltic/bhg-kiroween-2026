import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let family;
const api = "/api/v1/family-sharing/v1";
const adultID = "adult-synth-conflict";
const compartmentID = `fcomp_${"a".repeat(32)}`;
const deviceID = `fdevice_${"b".repeat(32)}`;
const itemID = `fitem_${"c".repeat(32)}`;
const digest = (title, body) => createHash("sha256").update(`${title}\0${body}`).digest("hex");
const json = (value, status = 200) => Response.json(value, { status });

const mountedReactPlugin = {
  name: "family-sync-conflict-mounted-react",
  enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0family-sync-conflict-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0family-sync-conflict-jsx";
    return null;
  },
  load(id) {
    if (id === "\0family-sync-conflict-react") return [
      "const host = () => globalThis.__familySyncConflictHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function lazy() { return () => null; }",
      "export function Suspense({ children }) { return children ?? null; }",
    ].join("\n");
    if (id === "\0family-sync-conflict-jsx") return [
      "export const Fragment = Symbol.for('react.fragment');",
      "const element = (type, props, key) => ({ type, props: props || {}, key });",
      "export const jsx = element; export const jsxs = element; export const jsxDEV = element;",
    ].join("\n");
    return null;
  },
};

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    ssr: { noExternal: true }, server: { middlewareMode: true, ws: false }, plugins: [mountedReactPlugin] });
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
});
after(async () => { await vite?.close(); });

function sameDependencies(left, right) {
  return Array.isArray(left) && Array.isArray(right) && left.length === right.length &&
    left.every((value, index) => Object.is(value, right[index]));
}
function resolveTree(node) {
  if (node == null || typeof node === "boolean" || typeof node === "string" || typeof node === "number") return node;
  if (Array.isArray(node)) return node.map(resolveTree);
  if (node.type === Symbol.for("react.fragment")) return resolveTree(node.props?.children);
  if (typeof node.type === "function") return resolveTree(node.type(node.props ?? {}));
  return { ...node, props: { ...node.props, children: resolveTree(node.props?.children) } };
}
function createHost() {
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
      globalThis.__familySyncConflictHookHost = host;
      return resolveTree(family.FamilySharingPanel());
    },
    async runEffects() {
      const pending = effects;
      effects = [];
      for (const effect of pending) effect();
      await flush();
    },
  };
  return host;
}
async function flush() { for (let turn = 0; turn < 10; turn += 1) await new Promise((resolve) => setImmediate(resolve)); }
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
function inputFor(tree, label, type) {
  const parent = nodes(tree, (node) => node.type === "label" && text(node).includes(label))[0];
  assert.ok(parent, `missing ${label} label: ${text(tree).slice(0, 1000)}`);
  const input = nodes(parent, (node) => node.type === type)[0];
  assert.ok(input, `missing ${type} in ${label}`);
  return input;
}

function fixture() {
  const current = { revision: 7, syncCursor: 11, deviceCursor: 1, itemVersion: 3,
    title: "Synthetic saved version", body: "Synthetic saved wording", staleOnce: true };
  const calls = [];
  const device = () => ({ id: deviceID, adult_id: adultID, compartment_id: compartmentID,
    label: "Synthetic device A", state: "active", cursor: current.deviceCursor,
    created_at: "2026-11-08T00:00:00Z" });
  const item = () => ({ id: itemID, compartment_id: compartmentID,
    title: current.title, body: current.body, content_sha256: digest(current.title, current.body),
    version: current.itemVersion, created_at: "2026-11-08T00:00:00Z",
    updated_at: "2026-11-08T00:00:00Z" });
  const overview = () => ({ contract_version: family.familySharingContractVersion,
    adult_id: adultID, compartment_id: compartmentID,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified",
    device_pairing: "not_qualified", revision: current.revision,
    sync_cursor: current.syncCursor, items: [((value) => { const { body, updated_at, ...summary } = value; return summary; })(item())],
    devices: [device()], incoming_invitations: [], outgoing_invitations: [], incoming_grants: [], outgoing_grants: [] });
  const fetcher = async (path, init) => {
    const route = String(path);
    calls.push({ method: init.method, route, body: init.body && JSON.parse(init.body) });
    if (route === `${api}/me` && init.method === "GET") return json(overview());
    if (route === `${api}/compartments/${compartmentID}/items/${itemID}` && init.method === "GET") {
      return json({ contract_version: family.familySharingContractVersion, item: item(), access: "owner_compartment" });
    }
    if (route === `${api}/devices/${deviceID}/sync` && init.method === "POST") {
      if (current.staleOnce) {
        current.staleOnce = false;
        current.revision = 8; current.syncCursor = 12; current.itemVersion = 4;
        current.title = "Synthetic saved elsewhere"; current.body = "Synthetic current service wording";
        return json({ error: "stale base" }, 409);
      }
      assert.equal(init.body && JSON.parse(init.body).base_version, current.itemVersion);
      current.itemVersion += 1; current.syncCursor += 1; current.revision += 1;
      current.title = JSON.parse(init.body).title; current.body = JSON.parse(init.body).body;
      return json({ contract_version: family.familyDeviceSyncContractVersion, item: item(),
        cursor: current.syncCursor, replayed: false });
    }
    throw new Error(`unexpected ${init.method} ${route}`);
  };
  return { current, calls, fetcher };
}

async function start(fixtureData) {
  const priorFetch = globalThis.fetch;
  const priorWindow = globalThis.window;
  const values = new Map();
  globalThis.fetch = fixtureData.fetcher;
  globalThis.window = { sessionStorage: {
    getItem(key) { return values.get(key) ?? null; },
    setItem(key, value) { values.set(key, value); },
    removeItem(key) { values.delete(key); },
  } };
  const host = createHost();
  host.render();
  await host.runEffects();
  const restore = () => { globalThis.fetch = priorFetch; globalThis.window = priorWindow; delete globalThis.__familySyncConflictHookHost; };
  return { host, restore };
}

async function click(host, label) {
  const control = button(host.render(), label);
  assert.equal(control.props.disabled, false, `${label} should be available`);
  control.props.onClick();
  await flush();
  return host.render();
}

async function waitForRendered(host, predicate, description) {
  const deadline = Date.now() + 10000;
  let tree = host.render();
  while (!predicate(tree) && Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, 10));
    tree = host.render();
  }
  assert.ok(predicate(tree), `${description}: ${text(tree).slice(0, 1200)}`);
  return tree;
}

test("mounted Family sync shows exact conflict checkpoint, blocks stale adoption, then makes one fresh reviewed write", async () => {
  const data = fixture();
  const { host, restore } = await start(data);
  try {
    let tree = host.render();
    inputFor(tree, "New synthetic wording", "textarea").props.onChange({ target: { value: "Synthetic local replacement" } });
    tree = host.render();
    inputFor(tree, "I reviewed this exact item and base version", "input").props.onChange({ target: { checked: true } });
    await click(host, "Push reviewed version");
    assert.equal(data.calls.filter((call) => call.method === "POST").length, 1);
    tree = host.render();
    assert.match(text(tree), /Attempted owner revision 7, sync cursor 11, device cursor 1/);
    assert.equal(button(tree, "Push reviewed version").props.disabled, true);
    button(tree, "Read current owner, device, and exact item").props.onClick();
    tree = host.render();
    assert.doesNotMatch(text(tree), /Current owner revision 8, sync cursor 12/,
      "the attempted checkpoint is not presented as a current read while the owner GET is pending");
    tree = await waitForRendered(host, (view) => /Current owner revision 8, sync cursor 12, device cursor 1, item version 4/.test(text(view)),
      "the first exact current checkpoint was not rendered");
    assert.match(text(tree), /Current owner revision 8, sync cursor 12, device cursor 1, item version 4/);
    assert.match(text(tree), /Synthetic current service wording/);
    assert.equal(data.calls.filter((call) => call.method === "POST").length, 1);
    inputFor(tree, "I compared the latest saved wording", "input").props.onChange({ target: { checked: true } });
    tree = host.render();
    inputFor(tree, "New synthetic wording", "textarea").props.onChange({ target: { value: "Synthetic revised local replacement" } });
    tree = host.render();
    assert.equal(button(tree, "Use version 4 as reviewed base").props.disabled, true,
      "editing the pending wording clears the prior comparison confirmation");
    inputFor(tree, "I compared the latest saved wording", "input").props.onChange({ target: { checked: true } });
    data.current.revision = 9;
    await click(host, "Use version 4 as reviewed base");
    tree = host.render();
    assert.match(text(tree), /changed after review/);
    assert.equal(button(tree, "Push reviewed version").props.disabled, true);
    assert.equal(data.calls.filter((call) => call.method === "POST").length, 1);
    button(tree, "Read current owner, device, and exact item").props.onClick();
    tree = host.render();
    assert.doesNotMatch(text(tree), /Current owner revision 8, sync cursor 12/,
      "the previous review stays hidden until the new owner checkpoint is read");
    tree = await waitForRendered(host, (view) => /Current owner revision 9, sync cursor 12, device cursor 1, item version 4/.test(text(view)),
      "the changed owner revision was not rendered");
    assert.match(text(tree), /Current owner revision 9, sync cursor 12/);
    inputFor(tree, "I compared the latest saved wording", "input").props.onChange({ target: { checked: true } });
    await click(host, "Use version 4 as reviewed base");
    tree = host.render();
    assert.match(text(tree), /Version 4 is now the reviewed base/);
    inputFor(tree, "I reviewed this exact item and base version", "input").props.onChange({ target: { checked: true } });
    data.current.syncCursor = 13;
    await click(host, "Push reviewed version");
    assert.equal(data.calls.filter((call) => call.method === "POST").length, 1, "changed cursor blocks before POST");
    tree = host.render();
    assert.match(text(tree), /reviewed owner revision, sync cursor, device cursor, or item version changed/);
    assert.equal(button(tree, "Push reviewed version").props.disabled, true);
    button(tree, "Read current owner, device, and exact item").props.onClick();
    tree = await waitForRendered(host, (view) => /Current owner revision 9, sync cursor 13, device cursor 1, item version 4/.test(text(view)),
      "the changed sync cursor was not rendered");
    inputFor(tree, "I compared the latest saved wording", "input").props.onChange({ target: { checked: true } });
    await click(host, "Use version 4 as reviewed base");
    tree = host.render();
    inputFor(tree, "I reviewed this exact item and base version", "input").props.onChange({ target: { checked: true } });
    await click(host, "Push reviewed version");
    assert.equal(data.calls.filter((call) => call.method === "POST").length, 2, "only the deliberate fresh operation writes");
    assert.equal(data.calls.filter((call) => /acknowledge/.test(call.route)).length, 0);
  } finally { restore(); }
});

test("remount after a rejected stale operation reads current state without stale write or ACK", async () => {
  const data = fixture();
  const first = await start(data);
  try {
    let tree = first.host.render();
    inputFor(tree, "New synthetic wording", "textarea").props.onChange({ target: { value: "Synthetic rejected edit" } });
    tree = first.host.render();
    inputFor(tree, "I reviewed this exact item and base version", "input").props.onChange({ target: { checked: true } });
    await click(first.host, "Push reviewed version");
    const callsAtReload = data.calls.length;
    const remounted = createHost();
    remounted.render();
    await remounted.runEffects();
    tree = remounted.render();
    assert.equal(data.calls.slice(callsAtReload).every((call) => call.method === "GET" && call.route === `${api}/me`), true);
    assert.equal(data.calls.filter((call) => call.method === "POST").length, 1);
    assert.equal(button(tree, "Push reviewed version").props.disabled, true);
    assert.doesNotMatch(text(tree), /Synthetic rejected edit/);
    assert.match(text(tree), /Synthetic saved elsewhere/);
  } finally { first.restore(); }
});
