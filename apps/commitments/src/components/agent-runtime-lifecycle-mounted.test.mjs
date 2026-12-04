import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let runtime;

const mountedReactPlugin = {
  name: "agent-runtime-lifecycle-mounted-react",
  enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0agent-runtime-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0agent-runtime-jsx";
    return null;
  },
  load(id) {
    if (id === "\0agent-runtime-react") return [
      "const host = () => globalThis.__agentRuntimeLifecycleHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useMemo(factory, dependencies) { return host().useMemo(factory, dependencies); }",
      "export function useCallback(callback, dependencies) { return host().useMemo(() => callback, dependencies); }",
    ].join("\n");
    if (id === "\0agent-runtime-jsx") return [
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
  runtime = await vite.ssrLoadModule("/src/components/AgentRuntimePanel.tsx");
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
function createHost(sourceEvents = []) {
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
    useMemo(factory, dependencies) {
      const index = cursor++;
      if (!slots[index] || !sameDependencies(slots[index].dependencies, dependencies)) {
        slots[index] = { value: factory(), dependencies };
      }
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
      globalThis.__agentRuntimeLifecycleHookHost = host;
      return resolveTree(runtime.AgentRuntimePanel({ wakes: [], sourceEvents }));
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
async function flush() { for (let turn = 0; turn < 8; turn += 1) await new Promise((resolve) => setImmediate(resolve)); }
async function until(predicate) {
  for (let turn = 0; turn < 30; turn += 1) {
    if (predicate()) return;
    await flush();
  }
  throw new Error("synthetic runtime request did not reach its expected boundary");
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

function session(overrides = {}) {
  return {
    id: "session-synthetic-start-race", wake_id: "wake-synthetic-start-race",
    event_id: "event-synthetic-start-race", agent_id: "agent-synthetic-review",
    state: "queued", step: 0, in_flight_step: 0, persistence_revision: 1,
    context_scope: ["wake.reference"], tool_scope: ["wake.status.read"],
    grant: { id: "grant-synthetic-start-race", state: "active", context_scope: ["wake.reference"],
      tool_scope: ["wake.status.read"], granted_at: "2026-11-08T12:00:00Z" },
    created_at: "2026-11-08T12:00:00Z", updated_at: "2026-11-08T12:00:00Z",
    ...overrides,
  };
}

test("late exact-source grant after runtime revocation cannot enable Read or survive reauthorization", async () => {
  const contextScope = ["wake.reference", "source.content"];
  const toolScope = ["wake.status.read", "source.content.read"];
  const active = session({
    state: "running", context_scope: contextScope, tool_scope: toolScope,
    grant: { id: "grant-synthetic-source-runtime", state: "active", context_scope: contextScope,
      tool_scope: toolScope, granted_at: "2026-11-08T12:00:00Z" },
  });
  const sourceEvent = {
    connector_id: "synthetic-mailbox", account_id: "synthetic-mailbox-fixture-account",
    source: "synthetic.email", event_id: active.event_id, payload_sha256: "a".repeat(64),
  };
  let current = active;
  let releaseGrant;
  const calls = [];
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async (path, init = {}) => {
    const url = String(path);
    const method = init.method ?? "GET";
    calls.push([method, url]);
    if (url === "/api/v1/agent-runtime" && method === "GET") {
      return Response.json({ retention: "privatepersonal_candidate_unqualified", recovery: "synthetic_only", sessions: [current] });
    }
    if (url === `/api/v1/agent-runtime/sessions/${active.id}` && method === "GET") return Response.json(current);
    if (url === "/api/v1/connectors/synthetic-mailbox" && method === "GET") {
      return Response.json({ id: "synthetic-mailbox", state: "connected_synthetic", permission: "granted_synthetic",
        session_only: true, credentials_loaded: false });
    }
    if (url === `/api/v1/agent-runtime/sessions/${active.id}/source-read-grants` && method === "POST") {
      return new Promise((resolve) => { releaseGrant = resolve; });
    }
    throw new Error(`unexpected synthetic runtime request: ${method} ${url}`);
  };
  try {
    const host = createHost([sourceEvent]);
    host.render();
    await host.runEffects();
    let tree = host.render();
    const grantButton = nodes(tree, (node) => node.type === "button" && text(node) === "Grant one exact-source read")[0];
    assert.ok(grantButton && !grantButton.props.disabled);
    grantButton.props.onClick();
    await until(() => typeof releaseGrant === "function");
    current = { ...active, persistence_revision: 2, grant: { ...active.grant, state: "revoked", revoked_at: "2026-11-08T12:01:00Z" } };
    releaseGrant(Response.json({ id: "source-grant-synthetic-late", ...sourceEvent, state: "active",
      granted_at: new Date(Date.now()).toISOString(), expires_at: new Date(Date.now() + 60_000).toISOString() }, { status: 201 }));
    await flush();
    tree = host.render();
    assert.doesNotMatch(text(tree), /Read exact source once|One-time source read completed/, "revoked runtime scope cannot publish a late source action");
    assert.match(text(tree), /The runtime grant is revoked/);
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Grant one exact-source read").length, 0);
    assert.equal(calls.some(([method, url]) => method === "POST" && url.endsWith("/read")), false);

    current = { ...active, persistence_revision: 3,
      grant: { ...active.grant, id: "grant-synthetic-fresh-runtime", granted_at: "2026-11-08T12:02:00Z" } };
    nodes(tree, (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
    await flush();
    tree = host.render();
    assert.doesNotMatch(text(tree), /Read exact source once/, "a new runtime grant cannot reuse the old source-read grant");
    assert.match(text(tree), /Grant one exact-source read/, "fresh exact review offers a new separate source grant");
    assert.equal(calls.filter(([method, url]) => method === "POST" && url.endsWith("/source-read-grants")).length, 1);
  } finally {
    globalThis.fetch = previousFetch;
    delete globalThis.__agentRuntimeLifecycleHookHost;
  }
});

test("late exact-source read receipt after cancellation is not published or replayed", async () => {
  const contextScope = ["wake.reference", "source.content"];
  const toolScope = ["wake.status.read", "source.content.read"];
  const active = session({ state: "running", context_scope: contextScope, tool_scope: toolScope,
    grant: { id: "grant-synthetic-read-runtime", state: "active", context_scope: contextScope,
      tool_scope: toolScope, granted_at: "2026-11-08T12:00:00Z" } });
  const sourceEvent = { connector_id: "synthetic-mailbox", account_id: "synthetic-mailbox-fixture-account",
    source: "synthetic.email", event_id: active.event_id, payload_sha256: "b".repeat(64) };
  const sourceGrant = { id: "source-grant-synthetic-read", ...sourceEvent, state: "active",
    granted_at: new Date(Date.now()).toISOString(), expires_at: new Date(Date.now() + 60_000).toISOString() };
  let current = active;
  let releaseRead;
  const calls = [];
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async (path, init = {}) => {
    const url = String(path);
    const method = init.method ?? "GET";
    calls.push([method, url]);
    if (url === "/api/v1/agent-runtime" && method === "GET") {
      return Response.json({ retention: "privatepersonal_candidate_unqualified", recovery: "synthetic_only", sessions: [current] });
    }
    if (url === `/api/v1/agent-runtime/sessions/${active.id}` && method === "GET") return Response.json(current);
    if (url === "/api/v1/connectors/synthetic-mailbox" && method === "GET") {
      return Response.json({ id: "synthetic-mailbox", state: "connected_synthetic", permission: "granted_synthetic",
        session_only: true, credentials_loaded: false });
    }
    if (url === `/api/v1/agent-runtime/sessions/${active.id}/source-read-grants` && method === "POST") {
      return Response.json(sourceGrant, { status: 201 });
    }
    if (url === `/api/v1/agent-runtime/sessions/${active.id}/source-read-grants/${sourceGrant.id}/read` && method === "POST") {
      return new Promise((resolve) => { releaseRead = resolve; });
    }
    throw new Error(`unexpected synthetic runtime request: ${method} ${url}`);
  };
  try {
    const host = createHost([sourceEvent]);
    host.render();
    await host.runEffects();
    let tree = host.render();
    nodes(tree, (node) => node.type === "button" && text(node) === "Grant one exact-source read")[0].props.onClick();
    await until(() => nodes(host.render(), (node) => node.type === "button" && text(node) === "Read exact source once").length === 1);
    tree = host.render();
    nodes(tree, (node) => node.type === "button" && text(node) === "Read exact source once")[0].props.onClick();
    await until(() => typeof releaseRead === "function");
    current = { ...active, state: "cancelled", persistence_revision: 2,
      grant: { ...active.grant, state: "revoked", revoked_at: "2026-11-08T12:01:00Z" } };
    releaseRead(Response.json({ status: "source_read", grant_id: sourceGrant.id, event_id: sourceEvent.event_id,
      source: sourceEvent.source, payload_sha256: sourceEvent.payload_sha256,
      content_sha256: "c".repeat(64), content_bytes: 32, processed_at: new Date().toISOString() }));
    await flush();
    tree = host.render();
    assert.doesNotMatch(text(tree), /One-time source read completed|c{64}|Bytes consumed: 32/);
    assert.match(text(tree), /cancelled/);
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Read exact source once").length, 0);
    assert.equal(calls.filter(([method, url]) => method === "POST" && url.endsWith("/read")).length, 1,
      "cancellation cannot trigger a second source read");
  } finally {
    globalThis.fetch = previousFetch;
    delete globalThis.__agentRuntimeLifecycleHookHost;
  }
});

test("post-read refresh revokes a same-ID runtime grant and permanently clears its receipt", async () => {
  const contextScope = ["wake.reference", "source.content"];
  const toolScope = ["wake.status.read", "source.content.read"];
  const active = session({ state: "running", context_scope: contextScope, tool_scope: toolScope,
    grant: { id: "grant-synthetic-same-id-runtime", state: "active", context_scope: contextScope,
      tool_scope: toolScope, granted_at: "2026-11-08T12:00:00Z" } });
  const event = { connector_id: "synthetic-mailbox", account_id: "synthetic-mailbox-fixture-account",
    source: "synthetic.email", event_id: active.event_id, payload_sha256: "e".repeat(64) };
  const grant = { id: "source-grant-synthetic-same-id", ...event, state: "active",
    granted_at: new Date(Date.now()).toISOString(), expires_at: new Date(Date.now() + 60_000).toISOString() };
  let current = active;
  const calls = [];
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async (path, init = {}) => {
    const url = String(path);
    const method = init.method ?? "GET";
    calls.push([method, url]);
    if (url === "/api/v1/agent-runtime" && method === "GET") {
      return Response.json({ retention: "privatepersonal_candidate_unqualified", recovery: "synthetic_only", sessions: [current] });
    }
    if (url === `/api/v1/agent-runtime/sessions/${active.id}` && method === "GET") return Response.json(current);
    if (url === "/api/v1/connectors/synthetic-mailbox" && method === "GET") {
      return Response.json({ id: "synthetic-mailbox", state: "connected_synthetic", permission: "granted_synthetic",
        session_only: true, credentials_loaded: false });
    }
    if (url === `/api/v1/agent-runtime/sessions/${active.id}/source-read-grants` && method === "POST") {
      return Response.json(grant, { status: 201 });
    }
    if (url === `/api/v1/agent-runtime/sessions/${active.id}/source-read-grants/${grant.id}/read` && method === "POST") {
      return Response.json({ status: "source_read", grant_id: grant.id, event_id: event.event_id,
        source: event.source, payload_sha256: event.payload_sha256, content_sha256: "f".repeat(64),
        content_bytes: 32, processed_at: new Date().toISOString() });
    }
    throw new Error(`unexpected synthetic runtime request: ${method} ${url}`);
  };
  try {
    const host = createHost([event]);
    host.render();
    await host.runEffects();
    let tree = host.render();
    nodes(tree, (node) => node.type === "button" && text(node) === "Grant one exact-source read")[0].props.onClick();
    await until(() => nodes(host.render(), (node) => node.type === "button" && text(node) === "Read exact source once").length === 1);
    tree = host.render();
    nodes(tree, (node) => node.type === "button" && text(node) === "Read exact source once")[0].props.onClick();
    await until(() => text(host.render()).includes("One-time source read completed"));
    assert.match(text(host.render()), /f{64}/);

    current = { ...active, persistence_revision: 2,
      grant: { ...active.grant, tool_scope: ["wake.status.read"] } };
    nodes(host.render(), (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
    await flush();
    tree = host.render();
    assert.doesNotMatch(text(tree), /One-time source read completed|f{64}|Read exact source once/,
      "same-ID grant scope loss must clear the prior one-time receipt");
    assert.match(text(tree), /runtime grant no longer matches this session's exact context and tool scope/);

    current = { ...active, persistence_revision: 3 };
    nodes(tree, (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
    await flush();
    tree = host.render();
    assert.doesNotMatch(text(tree), /One-time source read completed|f{64}|Read exact source once/,
      "a later same-ID active report cannot resurrect the old source receipt");

    current = { ...active, persistence_revision: 4,
      grant: { ...active.grant, state: "revoked", revoked_at: "2026-11-08T12:01:00Z" } };
    nodes(host.render(), (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
    await flush();
    tree = host.render();
    assert.doesNotMatch(text(tree), /One-time source read completed|f{64}|Read exact source once/);
    assert.match(text(tree), /The runtime grant is revoked/);

    current = { ...active, persistence_revision: 5 }; // A stale same-ID active report cannot resurrect the old receipt.
    nodes(tree, (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
    await flush();
    tree = host.render();
    assert.doesNotMatch(text(tree), /One-time source read completed|f{64}|Read exact source once/);
    assert.equal(calls.filter(([method, url]) => method === "POST" && url.endsWith("/read")).length, 1);
  } finally {
    globalThis.fetch = previousFetch;
    delete globalThis.__agentRuntimeLifecycleHookHost;
  }
});

test("mounted lost Start stays UNKNOWN when exact GET trails a newer failed overview", async () => {
  const queued = session();
  let overviewSession = queued;
  let exactSession = queued;
  const calls = [];
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async (path, init = {}) => {
    const url = String(path);
    const method = init.method ?? "GET";
    calls.push([method, url]);
    if (url === "/api/v1/agent-runtime" && method === "GET") {
      return Response.json({ retention: "privatepersonal_candidate_unqualified", recovery: "synthetic_only", sessions: [overviewSession] });
    }
    if (url === "/api/v1/agent-runtime/sessions/" + queued.id && method === "GET") return Response.json(exactSession);
    if (url === "/api/v1/agent-runtime/sessions/" + queued.id + "/start" && method === "POST") {
      throw new TypeError("synthetic Start acknowledgement lost");
    }
    throw new Error("unexpected synthetic runtime request");
  };
  try {
    const host = createHost();
    host.render();
    await host.runEffects();
    let tree = host.render();
    const start = nodes(tree, (node) => node.type === "button" && text(node) === "Start")[0];
    assert.ok(start && !start.props.disabled);
    start.props.onClick();
    await flush();
    tree = host.render();
    assert.match(text(tree), /The action result is UNKNOWN/);

    overviewSession = session({ state: "failed", persistence_revision: 3,
      grant: { ...queued.grant, state: "revoked" }, failure_code: "synthetic_start_failed" });
    exactSession = session({ state: "running", persistence_revision: 2 });
    nodes(tree, (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
    await flush();
    tree = host.render();
    const displayedState = nodes(tree, (node) => node.type === "span" && node.props.className?.includes("agent-runtime-state"))[0];
    assert.equal(text(displayedState), "queued", "older exact GET must not replace a newer terminal overview");
    assert.match(text(tree), /The action result is UNKNOWN/);
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Start")[0].props.disabled, true);
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Run one synthetic step").length, 0);

    exactSession = session({ state: "running", persistence_revision: 3 });
    nodes(tree, (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
    await flush();
    tree = host.render();
    assert.match(text(tree), /The action result is UNKNOWN/, "equal revisions with conflicting states cannot unlock Start");
    assert.equal(text(nodes(tree, (node) => node.type === "span" && node.props.className?.includes("agent-runtime-state"))[0]), "queued");

    exactSession = overviewSession;
    nodes(tree, (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
    await flush();
    tree = host.render();
    assert.equal(text(nodes(tree, (node) => node.type === "span" && node.props.className?.includes("agent-runtime-state"))[0]), "failed");
    assert.doesNotMatch(text(tree), /The action result is UNKNOWN/);
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Run one synthetic step").length, 0);
    assert.deepEqual(calls.map(([method]) => method), ["GET", "POST", "GET", "GET", "GET", "GET", "GET", "GET", "GET"],
      "recovery uses exact GETs and never repeats Start or dispatches a step");
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("unknown cancellation keeps its last verified session visible when overview omits it", async () => {
  const active = session({ state: "paused", persistence_revision: 4 });
  const calls = [];
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async (path, init = {}) => {
    const url = String(path);
    const method = init.method ?? "GET";
    calls.push([method, url]);
    if (url === "/api/v1/agent-runtime" && method === "GET") {
      const sessions = calls.filter(([seenMethod]) => seenMethod === "GET").length === 1 ? [active] : [];
      return Response.json({ retention: "privatepersonal_candidate_unqualified", recovery: "synthetic_only", sessions });
    }
    if (url === `/api/v1/agent-runtime/sessions/${active.id}/cancel` && method === "POST") {
      throw new TypeError("synthetic cancel response lost");
    }
    throw new Error(`unexpected synthetic runtime request: ${method} ${url}`);
  };
  try {
    const host = createHost();
    host.render();
    await host.runEffects();
    let tree = host.render();
    nodes(tree, (node) => node.type === "button" && text(node) === "Cancel")[0].props.onClick();
    await flush();
    tree = host.render();

    assert.match(text(tree), /Cancellation outcome is UNKNOWN/);
    assert.match(text(tree), /Further runtime steps are blocked/);
    const status = nodes(tree, (node) => node.type === "span" && node.props.className?.includes("agent-runtime-state"))[0];
    assert.equal(text(status), "paused", "the exact last verified checkpoint remains visible for recovery");
    const retry = nodes(tree, (node) => node.type === "button" && text(node) === "Retry cancellation")[0];
    assert.ok(retry && !retry.props.disabled, "only retrying cancellation for this same session remains available");
    const resume = nodes(tree, (node) => node.type === "button" && text(node) === "Resume")[0];
    assert.equal(resume.props.disabled, true, "a missing overview row cannot unlock another lifecycle action");
    assert.deepEqual(calls.map(([method]) => method), ["GET", "POST", "GET"],
      "an unresolved cancellation performs one post and one readback, never an automatic retry");
  } finally {
    globalThis.fetch = previousFetch;
    delete globalThis.__agentRuntimeLifecycleHookHost;
  }
});

test("mounted revoked runtime hides a contradictory late result until fresh scoped status readback", async () => {
  const active = session({ state: "running", step: 1, persistence_revision: 4 });
  const late = session({ state: "completed", step: 2, persistence_revision: 5,
    grant: { ...active.grant, state: "revoked", revoked_at: "2026-11-08T12:01:00Z" },
    result: { status: "review_only", detail: "PRIVATE-LATE-ADAPTER-RESULT" } });
  let current = late;
  const calls = [];
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async (path, init = {}) => {
    const url = String(path);
    const method = init.method ?? "GET";
    calls.push([method, url]);
    assert.equal(url, "/api/v1/agent-runtime");
    assert.equal(method, "GET");
    return Response.json({ retention: "privatepersonal_candidate_unqualified", recovery: "synthetic_only", sessions: [current] });
  };
  try {
    const host = createHost();
    host.render();
    await host.runEffects();
    let tree = host.render();
    assert.match(text(tree), /Completion checkpoint is incomplete/);
    assert.doesNotMatch(text(tree), /PRIVATE-LATE-ADAPTER-RESULT|Untrusted synthetic review only/);
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Run one synthetic step").length, 0);

    current = { ...late, state: "cancelled", step: 1, result: undefined, persistence_revision: 6 };
    nodes(tree, (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
    await flush();
    tree = host.render();
    assert.match(text(tree), /Session cancelled/);
    assert.doesNotMatch(text(tree), /PRIVATE-LATE-ADAPTER-RESULT|Untrusted synthetic review only/);
    assert.deepEqual(calls, [["GET", "/api/v1/agent-runtime"], ["GET", "/api/v1/agent-runtime"]],
      "recovery uses status reads only, never a second adapter step or a Passport/provider write");
  } finally {
    globalThis.fetch = previousFetch;
    delete globalThis.__agentRuntimeLifecycleHookHost;
  }
});

test("confirmed cancellation cannot be replaced by a late recovered-looking completed overview", async () => {
  const active = session({ state: "running", step: 1, persistence_revision: 4 });
  const cancelled = session({ ...active, state: "cancelled", persistence_revision: 5,
    grant: { ...active.grant, state: "revoked", revoked_at: "2026-11-08T12:01:00Z" } });
  const late = session({ ...active, state: "completed", step: 2, persistence_revision: 6,
    grant: { ...cancelled.grant, id: "" },
    result: { status: "review_only", detail: "PRIVATE-LATE-CANCELLED-RESULT" } });
  let current = active;
  const calls = [];
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async (path, init = {}) => {
    const url = String(path);
    const method = init.method ?? "GET";
    calls.push([method, url]);
    if (url === "/api/v1/agent-runtime" && method === "GET") {
      return Response.json({ retention: "privatepersonal_candidate_unqualified", recovery: "synthetic_only", sessions: [current] });
    }
    if (url === `/api/v1/agent-runtime/sessions/${active.id}/cancel` && method === "POST") {
      current = late; // A delayed overview arrives after the exact cancellation response.
      return Response.json(cancelled);
    }
    throw new Error(`unexpected synthetic runtime request: ${method} ${url}`);
  };
  try {
    const host = createHost();
    host.render();
    await host.runEffects();
    let tree = host.render();
    nodes(tree, (node) => node.type === "button" && text(node) === "Cancel")[0].props.onClick();
    await flush();
    tree = host.render();
    assert.match(text(tree), /Session cancelled/);
    assert.match(text(tree), /later runtime status contradicted a confirmed cancellation/);
    assert.doesNotMatch(text(tree), /PRIVATE-LATE-CANCELLED-RESULT|Untrusted synthetic review only/);
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Run one synthetic step").length, 0);
    current = { ...cancelled, persistence_revision: 7 };
    nodes(tree, (node) => node.type === "button" && text(node) === "Refresh")[0].props.onClick();
    await flush();
    tree = host.render();
    assert.match(text(tree), /Session cancelled/);
    assert.doesNotMatch(text(tree), /PRIVATE-LATE-CANCELLED-RESULT|later runtime status contradicted/);
    assert.deepEqual(calls.map(([method]) => method), ["GET", "POST", "GET", "GET"],
      "the synthetic cancellation path never replays an adapter step or calls a provider");
  } finally {
    globalThis.fetch = previousFetch;
    delete globalThis.__agentRuntimeLifecycleHookHost;
  }
});
