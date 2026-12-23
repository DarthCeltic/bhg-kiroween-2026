import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let panel;

const mountedReactPlugin = {
  name: "synthetic-passport-mounted-react",
  enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0synthetic-passport-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0synthetic-passport-jsx";
    return null;
  },
  load(id) {
    if (id === "\0synthetic-passport-react") return [
      "const host = () => globalThis.__syntheticPassportHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
    ].join("\n");
    if (id === "\0synthetic-passport-jsx") return [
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
  panel = await vite.ssrLoadModule("/src/components/SyntheticPersistentPassportPanel.tsx");
});
after(async () => { await vite?.close(); });

function source(label) {
  const messageText = `Synthetic ${label} selected passage.`;
  return {
    source_id: `synth-passport-${label}`, source_ref: `synth-source-${label}`,
    message_ref: `synth-message-${label}`, source_text: `Synthetic ${label} source bytes.`,
    message_text: messageText, start_byte: 0, end_byte: new TextEncoder().encode(messageText).byteLength,
  };
}
function sha256(value) { return createHash("sha256").update(value).digest("hex"); }
function item(selected, label) {
  return {
    id: `ctx-${label.padEnd(32, "0")}`, kind: "note",
    versions: [{ number: 1, title: `SYNTHETIC_${label}_NOTE`, body: `Owner-reviewed ${label} wording.`,
      saved_at: "2026-11-08T12:00:00Z",
      provenance: {
        source_id: selected.source_id, source_kind: "synthetic", source_ref: selected.source_ref,
        message_ref: selected.message_ref, source_sha256: sha256(selected.source_text),
        message_sha256: sha256(selected.message_text), start_byte: selected.start_byte,
        end_byte: selected.end_byte, quote_sha256: sha256(selected.message_text),
        capture_mode: "owner_selected", review_state: "owner_reviewed",
      },
    }],
  };
}
function snapshot(selected, label, revision) {
  return Response.json({
    items: [item(selected, label)], retention: "persistent_database_candidate_unqualified",
    recovery: "restart_readback_unqualified", vault_qualification: "not_qualified",
  }, { headers: { ETag: `"continuity-test-store-${revision}"` } });
}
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
function createHost(initialSource) {
  const slots = [];
  let cursor = 0;
  let effects = [];
  let selectedSource = initialSource;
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
        slots[index] = { dependencies, cleanup: null };
        effects.push(() => { slots[index].cleanup = effect(); });
      }
    },
    select(next) { selectedSource = next; },
    render() {
      cursor = 0;
      globalThis.__syntheticPassportHookHost = host;
      return resolveTree(panel.SyntheticPersistentPassportPanel({ source: selectedSource }));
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
async function flush() { for (let index = 0; index < 8; index += 1) await new Promise((resolve) => setTimeout(resolve, 1)); }
async function until(predicate, attempts = 100) {
  for (let index = 0; index < attempts; index += 1) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  throw new Error("synthetic Passport request did not reach the expected boundary");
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
async function waitForForgetButton(host) {
  const matches = (tree) => nodes(tree, (node) => node.type === "button" &&
    text(node) === "Forget this synthetic note");
  await until(() => matches(host.render()).length === 1, 500);
  return matches(host.render())[0];
}

test("Passport refresh hides stale citation and discards late read after source scope changes", async (t) => {
  const sourceA = source("alpha");
  const sourceB = source("bravo");
  const calls = [];
  let releaseOldRead;
  const originalFetch = globalThis.fetch;
  globalThis.fetch = (path, init = {}) => {
    calls.push([init.method ?? "GET", String(path)]);
    assert.equal(String(path), "/api/v1/continuity/items");
    if (calls.length === 1) return Promise.resolve(snapshot(sourceA, "ALPHA", 1));
    if (calls.length === 2) return new Promise((resolve) => { releaseOldRead = resolve; });
    if (calls.length === 3) return Promise.resolve(snapshot(sourceB, "BRAVO", 2));
    throw new Error("unexpected synthetic Passport request");
  };
  t.after(() => { delete globalThis.__syntheticPassportHookHost; globalThis.fetch = originalFetch; });
  const host = createHost(sourceA);
  host.render();
  await host.runEffects();
  let tree = host.render();
  assert.match(text(tree), /SYNTHETIC_ALPHA_NOTE/);

  nodes(tree, (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
  await flush();
  assert.equal(typeof releaseOldRead, "function");
  tree = host.render();
  assert.doesNotMatch(text(tree), /SYNTHETIC_ALPHA_NOTE|synth-source-alpha|Synthetic alpha selected passage/,
    "old owner read is hidden while current authorization and revision are unknown");

  host.select(sourceB);
  tree = host.render();
  assert.doesNotMatch(text(tree), /SYNTHETIC_ALPHA_NOTE|synth-source-alpha|Synthetic alpha selected passage/,
    "source change hides prior source synchronously, before the new effect runs");
  await host.runEffects();
  tree = host.render();
  assert.match(text(tree), /SYNTHETIC_BRAVO_NOTE/);
  assert.doesNotMatch(text(tree), /SYNTHETIC_ALPHA_NOTE/);

  releaseOldRead(snapshot(sourceA, "ALPHA", 1));
  await flush();
  tree = host.render();
  assert.match(text(tree), /SYNTHETIC_BRAVO_NOTE/);
  assert.doesNotMatch(text(tree), /SYNTHETIC_ALPHA_NOTE|synth-source-alpha/,
    "late old-source GET cannot replace the current source or citation");
  assert.deepEqual(calls, Array(3).fill(["GET", "/api/v1/continuity/items"]));
});

test("owner denial during Passport refresh clears earlier wording and citation", async (t) => {
  const sourceA = source("alpha");
  const originalFetch = globalThis.fetch;
  let reads = 0;
  globalThis.fetch = async (path, init = {}) => {
    assert.equal(String(path), "/api/v1/continuity/items");
    assert.equal(init.method, "GET");
    reads += 1;
    return reads === 1 ? snapshot(sourceA, "ALPHA", 1) : Response.json({ error: "private data" }, { status: 403 });
  };
  t.after(() => { delete globalThis.__syntheticPassportHookHost; globalThis.fetch = originalFetch; });
  const host = createHost(sourceA);
  host.render();
  await host.runEffects();
  let tree = host.render();
  assert.match(text(tree), /SYNTHETIC_ALPHA_NOTE/);
  nodes(tree, (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
  await flush();
  tree = host.render();
  assert.match(text(tree), /Passport is unavailable/);
  assert.doesNotMatch(text(tree), /SYNTHETIC_ALPHA_NOTE|synth-source-alpha|Synthetic alpha selected passage|private data/);
  assert.equal(reads, 2);
});

test("a superseded startup read cannot replace the newer exact owner refresh", async (t) => {
  const selected = source("alpha");
  const originalFetch = globalThis.fetch;
  let releaseStartupRead;
  let startupReadBodyConsumed = false;
  let reads = 0;
  globalThis.fetch = async (path, init = {}) => {
    assert.equal(String(path), "/api/v1/continuity/items");
    assert.equal(init.method, "GET");
    reads += 1;
    return reads === 1
      ? new Promise((resolve) => { releaseStartupRead = resolve; })
      : snapshot(selected, "CURRENT", 2);
  };
  t.after(() => { delete globalThis.__syntheticPassportHookHost; globalThis.fetch = originalFetch; });
  const host = createHost(selected);
  host.render();
  await host.runEffects();
  let tree = host.render();
  assert.match(text(tree), /Checking owner authorization/);
  nodes(tree, (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
  await until(() => text(host.render()).includes("SYNTHETIC_CURRENT_NOTE"));
  tree = host.render();
  assert.match(text(tree), /SYNTHETIC_CURRENT_NOTE/);
  const staleStartup = snapshot(selected, "STALE", 1);
  const readStartupBody = staleStartup.json.bind(staleStartup);
  staleStartup.json = async () => {
    const body = await readStartupBody();
    startupReadBodyConsumed = true;
    return body;
  };
  releaseStartupRead(staleStartup);
  await until(() => startupReadBodyConsumed);
  await flush();
  tree = host.render();
  assert.match(text(tree), /SYNTHETIC_CURRENT_NOTE/);
  assert.doesNotMatch(text(tree), /SYNTHETIC_STALE_NOTE/);
  assert.equal(reads, 2);
});

test("uncertain forget stays bound to its reviewed source through source changes without replay", async (t) => {
  const sourceA = source("alpha");
  const sourceB = source("bravo");
  const originalFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (path, init = {}) => {
    const method = init.method ?? "GET";
    calls.push([method, String(path)]);
    if (method === "GET" && String(path) === "/api/v1/continuity/items") {
      const readNumber = calls.filter(([verb]) => verb === "GET").length;
      return readNumber === 3 ? snapshot(sourceB, "BRAVO", 2) : snapshot(sourceA, "ALPHA", 1);
    }
    if (method === "POST" && String(path).endsWith("/forget")) throw new Error("synthetic lost response");
    throw new Error("unexpected synthetic Passport request");
  };
  t.after(() => { delete globalThis.__syntheticPassportHookHost; globalThis.fetch = originalFetch; });
  const host = createHost(sourceA);
  host.render();
  await host.runEffects();
  let tree = host.render();
  (await waitForForgetButton(host)).props.onClick();
  await until(() => nodes(host.render(), (node) =>
    node.props?.["aria-label"] === "Confirm exact Passport note forget").length === 1);
  tree = host.render();
  const review = nodes(tree, (node) => node.props?.["aria-label"] === "Confirm exact Passport note forget")[0];
  nodes(review, (node) => node.type === "input" && node.props.type === "checkbox")[0].props.onChange({ target: { checked: true } });
  tree = host.render();
  nodes(tree, (node) => node.type === "button" && text(node) === "Forget reviewed note")[0].props.onClick();
  await until(() => calls.some(([method]) => method === "POST"));
  await flush();
  tree = host.render();
  assert.match(text(tree), /Passport is unavailable/);
  assert.doesNotMatch(text(tree), /SYNTHETIC_ALPHA_NOTE|synth-source-alpha/,
    "unconfirmed write locks the old citation until a fresh owner read");
  assert.equal(calls.filter(([method]) => method === "POST").length, 1);

  host.select(sourceB);
  host.render();
  await host.runEffects();
  await until(() => text(host.render()).includes("SYNTHETIC_BRAVO_NOTE"));
  tree = host.render();
  assert.match(text(tree), /SYNTHETIC_BRAVO_NOTE/);
  assert.match(text(tree), /earlier Passport write has an unresolved result/);
  assert.doesNotMatch(text(tree), /ctx-ALPHA|synth-source-alpha|SYNTHETIC_ALPHA_NOTE/);
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Forget this synthetic note").length, 0,
    "unresolved prior-source write keeps current-source mutations blocked");

  host.select(sourceA);
  host.render();
  await host.runEffects();
  tree = host.render();
  assert.match(text(tree), /Fresh list readback loaded after an UNKNOWN result/);
  assert.match(text(tree), /ctx-ALPHA/);
  assert.equal(calls.filter(([method]) => method === "POST").length, 1, "source switching never retries the forget");
});

test("a late lost forget response cannot block the newly selected source after its owner read", async (t) => {
  const sourceA = source("alpha");
  const sourceB = source("bravo");
  const originalFetch = globalThis.fetch;
  const calls = [];
  let rejectForget;
  globalThis.fetch = (path, init = {}) => {
    const method = init.method ?? "GET";
    calls.push([method, String(path)]);
    if (method === "GET" && String(path) === "/api/v1/continuity/items") {
      const readNumber = calls.filter(([verb]) => verb === "GET").length;
      return Promise.resolve(readNumber === 3 ? snapshot(sourceB, "BRAVO", 2) : snapshot(sourceA, "ALPHA", 1));
    }
    if (method === "POST" && String(path).endsWith("/forget")) {
      return new Promise((_resolve, reject) => { rejectForget = reject; });
    }
    throw new Error("unexpected synthetic Passport request");
  };
  t.after(() => { delete globalThis.__syntheticPassportHookHost; globalThis.fetch = originalFetch; });
  const host = createHost(sourceA);
  host.render();
  await host.runEffects();
  let tree = host.render();
  (await waitForForgetButton(host)).props.onClick();
  await until(() => nodes(host.render(), (node) => node.props?.["aria-label"] === "Confirm exact Passport note forget").length === 1, 500);
  tree = host.render();
  const review = nodes(tree, (node) => node.props?.["aria-label"] === "Confirm exact Passport note forget")[0];
  assert.ok(review, "the exact forget review appears after its asynchronous source fingerprint is ready");
  const confirmation = nodes(review, (node) => node.type === "input" && node.props.type === "checkbox")[0];
  assert.ok(confirmation, "the exact forget review exposes its confirmation control");
  confirmation.props.onChange({ target: { checked: true } });
  tree = host.render();
  nodes(tree, (node) => node.type === "button" && text(node) === "Forget reviewed note")[0].props.onClick();
  await until(() => typeof rejectForget === "function");

  host.select(sourceB);
  host.render();
  await host.runEffects();
  tree = host.render();
  assert.match(text(tree), /SYNTHETIC_BRAVO_NOTE/);
  assert.doesNotMatch(text(tree), /SYNTHETIC_ALPHA_NOTE|synth-source-alpha/);

  rejectForget(new Error("synthetic lost response"));
  await flush();
  tree = host.render();
  assert.match(text(tree), /SYNTHETIC_BRAVO_NOTE/, "late failure must not block a newer exact owner read");
  assert.match(text(tree), /earlier Passport write has an unresolved result/);
  assert.doesNotMatch(text(tree), /SYNTHETIC_ALPHA_NOTE|synth-source-alpha|synthetic lost response/);
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Forget this synthetic note").length, 0,
    "an unresolved earlier write keeps mutation controls locked");
  assert.equal(calls.filter(([method]) => method === "POST").length, 1, "recovery never repeats the forget");
});

test("source selection drift during forget preflight cancels the stale reviewed write", async (t) => {
  const sourceA = source("alpha");
  const sourceB = source("bravo");
  const originalFetch = globalThis.fetch;
  const calls = [];
  let releasePreflight;
  globalThis.fetch = (path, init = {}) => {
    const method = init.method ?? "GET";
    calls.push([method, String(path)]);
    if (method === "GET" && String(path) === "/api/v1/continuity/items") {
      const readNumber = calls.filter(([verb]) => verb === "GET").length;
      if (readNumber === 2) return new Promise((resolve) => { releasePreflight = resolve; });
      return Promise.resolve(readNumber === 3 ? snapshot(sourceB, "BRAVO", 2) : snapshot(sourceA, "ALPHA", 1));
    }
    if (method === "POST") return Promise.resolve(Response.json({ error: "stale reviewed write" }, { status: 409 }));
    throw new Error("unexpected synthetic Passport request");
  };
  t.after(() => { delete globalThis.__syntheticPassportHookHost; globalThis.fetch = originalFetch; });
  const host = createHost(sourceA);
  host.render();
  await host.runEffects();
  let tree = host.render();
  (await waitForForgetButton(host)).props.onClick();
  await until(() => nodes(host.render(), (node) =>
    node.props?.["aria-label"] === "Confirm exact Passport note forget").length === 1);
  tree = host.render();
  const review = nodes(tree, (node) => node.props?.["aria-label"] === "Confirm exact Passport note forget")[0];
  assert.ok(review, "the exact forget review appears after its source fingerprint is ready");
  const confirmation = nodes(review, (node) => node.type === "input" && node.props.type === "checkbox")[0];
  assert.ok(confirmation, "the exact forget review exposes its confirmation control");
  confirmation.props.onChange({ target: { checked: true } });
  tree = host.render();
  nodes(tree, (node) => node.type === "button" && text(node) === "Forget reviewed note")[0].props.onClick();
  await until(() => typeof releasePreflight === "function");

  host.select(sourceB);
  host.render();
  await host.runEffects();
  await until(() => text(host.render()).includes("SYNTHETIC_BRAVO_NOTE"));
  tree = host.render();
  assert.match(text(tree), /SYNTHETIC_BRAVO_NOTE/);

  releasePreflight(snapshot(sourceA, "ALPHA", 1));
  await flush();
  tree = host.render();
  assert.match(text(tree), /SYNTHETIC_BRAVO_NOTE/);
  assert.doesNotMatch(text(tree), /SYNTHETIC_ALPHA_NOTE|synth-source-alpha|stale reviewed write/);
  assert.equal(calls.filter(([method]) => method === "POST").length, 0,
    "a changed source must cancel the reviewed forget before it sends a POST");
});

test("a late verified forget readback does not publish an old-source receipt into the new source", async (t) => {
  const sourceA = source("alpha");
  const sourceB = source("bravo");
  const originalFetch = globalThis.fetch;
  const calls = [];
  let releaseForget;
  globalThis.fetch = (path, init = {}) => {
    const method = init.method ?? "GET";
    calls.push([method, String(path)]);
    if (method === "GET" && String(path) === "/api/v1/continuity/items") {
      const readNumber = calls.filter(([verb]) => verb === "GET").length;
      return Promise.resolve(readNumber <= 2 ? snapshot(sourceA, "ALPHA", 1) : snapshot(sourceB, "BRAVO", 2));
    }
    if (method === "POST" && String(path).endsWith("/forget")) {
      return new Promise((resolve) => { releaseForget = resolve; });
    }
    throw new Error("unexpected synthetic Passport request");
  };
  t.after(() => { delete globalThis.__syntheticPassportHookHost; globalThis.fetch = originalFetch; });
  const host = createHost(sourceA);
  host.render();
  await host.runEffects();
  let tree = host.render();
  (await waitForForgetButton(host)).props.onClick();
  await until(() => nodes(host.render(), (node) =>
    node.props?.["aria-label"] === "Confirm exact Passport note forget").length === 1);
  tree = host.render();
  const review = nodes(tree, (node) => node.props?.["aria-label"] === "Confirm exact Passport note forget")[0];
  nodes(review, (node) => node.type === "input" && node.props.type === "checkbox")[0].props.onChange({ target: { checked: true } });
  tree = host.render();
  nodes(tree, (node) => node.type === "button" && text(node) === "Forget reviewed note")[0].props.onClick();
  await until(() => typeof releaseForget === "function");

  host.select(sourceB);
  host.render();
  await host.runEffects();
  tree = host.render();
  assert.match(text(tree), /SYNTHETIC_BRAVO_NOTE/);

  releaseForget(Response.json({
    item_id: item(sourceA, "ALPHA").id, removed: true, absent_from_current_session: true,
    revision: 2, remaining_items: 1, retention: "persistent_database_candidate_unqualified",
    recovery: "restart_readback_unqualified", vault_qualification: "not_qualified",
    erasure_guarantee: "not_securely_erased",
  }, { headers: { ETag: '"continuity-test-store-2"' } }));
  await flush();
  tree = host.render();
  assert.match(text(tree), /SYNTHETIC_BRAVO_NOTE/);
  assert.doesNotMatch(text(tree), /SYNTHETIC_ALPHA_NOTE|synth-source-alpha|Current-store forget readback confirmed/);
  assert.equal(calls.filter(([method]) => method === "GET").length, 4,
    "the submitted forget receives its own exact readback even after source selection changes");
  assert.equal(calls.filter(([method]) => method === "POST").length, 1);
});
