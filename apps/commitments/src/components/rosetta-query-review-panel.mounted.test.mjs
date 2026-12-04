import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let Panel;

const mountedReact = {
  name: "rosetta-query-mounted-react",
  enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0rosetta-query-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0rosetta-query-jsx";
    return null;
  },
  load(id) {
    if (id === "\0rosetta-query-react") return [
      "const host = () => globalThis.__rosettaQueryHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
    ].join("\n");
    if (id === "\0rosetta-query-jsx") return [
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
  Panel = (await vite.ssrLoadModule("/src/components/RosettaQueryReviewPanel.tsx")).default;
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
function createHost(options = {}) {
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
        slots[index]?.cleanup?.();
        slots[index] = { dependencies, cleanup: null };
        effects.push(() => { slots[index].cleanup = effect(); });
      }
    },
    render() {
      cursor = 0;
      globalThis.__rosettaQueryHookHost = host;
      return resolveTree(Panel(options));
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
function text(node) {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(text).join("");
  return text(node.props?.children);
}
function nodes(root, predicate, found = []) {
  if (root == null || typeof root !== "object") return found;
  if (Array.isArray(root)) { root.forEach((child) => nodes(child, predicate, found)); return found; }
  if (predicate(root)) found.push(root);
  nodes(root.props?.children, predicate, found);
  return found;
}
function deferred() {
  let resolve;
  const promise = new Promise((done) => { resolve = done; });
  return { promise, resolve };
}
async function flush() { for (let turn = 0; turn < 8; turn += 1) await new Promise((resolve) => setImmediate(resolve)); }

function exactResult() {
  return {
    data_boundary: "process_session_only", effective_date: "2026-11-03", current_for_effective_date: true,
    conflict: false, no_external_send: true,
    assertion: { id: "assertion-synthetic-a", version: 1, predicate: "Synthetic cap", value: "USD 400",
      owner_validation: "accepted_by_owner", evidence_span_id: "span-synthetic-a",
      recorded_at: "2026-11-02T12:30:00Z", assertion_sha256: "a".repeat(64) },
    source: { source_id: "source-synthetic-a", filename: "synthetic-agreement.txt", content_type: "text/plain",
      byte_length: 128, source_sha256: "b".repeat(64), extraction_state: "extracted" },
    evidence_span: { span_id: "span-synthetic-a", source_id: "source-synthetic-a", start_byte: 10,
      end_byte: 17, quote_sha256: "c".repeat(64), quote_included: false },
  };
}
function discoveryResult() {
  return {
    schema_version: "bhg.context-discovery.v1", authority: "discovery_only", data_boundary: "process_session_only",
    query: "monthly cap", ambiguous_top_rank: false, scanned_sources: 1, scanned_bytes: 128,
    excluded_unextracted_sources: 0, no_external_send: true,
    candidates: [{ rank: 1, source: { source_id: "source-synthetic-a", filename: "synthetic-agreement.txt",
      content_type: "text/plain", byte_length: 128, version_sha256: "d".repeat(64) },
      matched_term_count: 1, occurrence_count: 1, contiguous_terms_match: false,
      spans: [{ term: "monthly", text: "monthly", start_byte: 10, end_byte: 17 }] }],
  };
}

test("pending exact packet is not rendered after its assertion query changes", async () => {
  const originalFetch = globalThis.fetch;
  const pending = deferred();
  const calls = [];
  globalThis.fetch = (input, init) => { calls.push([String(input), init.method]); return pending.promise; };
  try {
    const host = createHost();
    host.render();
    await host.runEffects();
    let tree = host.render();
    const inputs = nodes(tree, (node) => node.type === "input");
    inputs[0].props.onChange({ target: { value: "assertion-synthetic-a" } });
    inputs[1].props.onChange({ target: { value: "2026-11-03" } });
    tree = host.render();
    nodes(tree, (node) => node.type === "form")[0].props.onSubmit({ preventDefault() {} });
    assert.deepEqual(calls, [["/api/v1/context/assertions/assertion-synthetic-a?effective_date=2026-11-03", "GET"]]);
    nodes(host.render(), (node) => node.type === "input")[0].props.onChange({ target: { value: "assertion-synthetic-b" } });
    pending.resolve(Response.json(exactResult()));
    await flush();
    const visible = text(host.render());
    assert.doesNotMatch(visible, /USD 400|source-synthetic-a|synthetic-agreement\.txt/);
    assert.equal(nodes(host.render(), (node) => node.type === "input")[0].props.value, "assertion-synthetic-b");
  } finally {
    globalThis.fetch = originalFetch;
    delete globalThis.__rosettaQueryHookHost;
  }
});

test("late discovery for an old search cannot render under a changed query", async () => {
  const pending = deferred();
  const calls = [];
  const host = createHost({ discoverSynthetic: (query, limit) => {
    calls.push([query, limit]);
    return pending.promise;
  } });
  try {
    host.render();
    await host.runEffects();
    let tree = host.render();
    nodes(tree, (node) => node.type === "input")[3].props.onChange({ target: { value: "monthly cap" } });
    tree = host.render();
    nodes(tree, (node) => node.type === "form")[1].props.onSubmit({ preventDefault() {} });
    assert.deepEqual(calls, [["monthly cap", 10]]);
    nodes(host.render(), (node) => node.type === "input")[3].props.onChange({ target: { value: "annual cap" } });
    pending.resolve(discoveryResult());
    await flush();
    const visible = text(host.render());
    assert.doesNotMatch(visible, /source-synthetic-a|synthetic-agreement\.txt|Scanned 1 source version/);
    assert.match(visible, /never supplies an authoritative answer/);
  } finally {
    delete globalThis.__rosettaQueryHookHost;
  }
});
