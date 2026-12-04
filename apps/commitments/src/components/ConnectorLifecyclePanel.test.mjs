import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let panelModule;
let mountedVite;
let mountedPanelModule;

const mountedReact = {
  name: "connector-lifecycle-mounted-react", enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0connector-lifecycle-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0connector-lifecycle-jsx";
    return null;
  },
  load(id) {
    if (id === "\0connector-lifecycle-react") return [
      "const host = () => globalThis.__connectorLifecycleHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useCallback(callback, dependencies) { return host().useMemo(() => callback, dependencies); }",
    ].join("\n");
    if (id === "\0connector-lifecycle-jsx") return [
      "export const Fragment = Symbol.for('react.fragment');",
      "const element = (type, props, key) => ({ type, props: props || {}, key });",
      "export const jsx = element; export const jsxs = element; export const jsxDEV = element;",
    ].join("\n");
    return null;
  },
};

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  panelModule = await vite.ssrLoadModule("/src/components/ConnectorLifecyclePanel.tsx");
  mountedVite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    ssr: { noExternal: true }, server: { middlewareMode: true, ws: false }, plugins: [mountedReact],
  });
  mountedPanelModule = await mountedVite.ssrLoadModule("/src/components/ConnectorLifecyclePanel.tsx");
});

after(async () => {
  await vite?.close();
  await mountedVite?.close();
  delete globalThis.__connectorLifecycleHookHost;
});

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function syncReceipt(events) {
  return {
    connector: {
      id: "synthetic-mailbox",
      display_name: "Synthetic mailbox",
      state: "connected_synthetic",
      permission: "synthetic_fixture_only",
      session_only: true,
      credentials_loaded: false,
      cursor_available: true,
      accepted_event_count: events.length,
      duplicate_event_count: 0,
    },
    accepted: events.length,
    duplicates: 0,
    events,
  };
}

function connectedSnapshot(overrides = {}) {
  return { ...syncReceipt([]).connector, permission: "granted_synthetic", ...overrides };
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

function mountedPanel(onEvents) {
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
      globalThis.__connectorLifecycleHookHost = host;
      return resolveTree(mountedPanelModule.default({ onEvents }));
    },
    async runEffects() {
      const pending = effects;
      effects = [];
      for (const effect of pending) effect();
      await new Promise((resolve) => setImmediate(resolve));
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
  const found = nodes(tree, (node) => node.type === "button" && text(node) === label)[0];
  assert.ok(found, `missing ${label} button`);
  return found;
}

test("successful synthetic sync forwards only event receipt metadata", async () => {
  const previousFetch = globalThis.fetch;
  const requests = [];
  const rawEvent = {
    event_id: "event-synthetic-001",
    payload_sha256: "a".repeat(64),
    occurred_at: "2026-11-04T12:00:00Z",
    wake_count: 2,
    duplicate: false,
    message_text: "[SYNTHETIC] private message body must not be forwarded",
    message: { body_text: "[SYNTHETIC] nested message content must not be forwarded" },
  };
  const expectedEvent = {
    event_id: rawEvent.event_id,
    payload_sha256: rawEvent.payload_sha256,
    occurred_at: rawEvent.occurred_at,
    wake_count: rawEvent.wake_count,
    duplicate: rawEvent.duplicate,
  };
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ path: String(input), init });
    return jsonResponse(init.method === "POST"
      ? { ...syncReceipt([rawEvent]), connector: connectedSnapshot() }
      : connectedSnapshot());
  };
  try {
    const received = [];
    const result = await panelModule.syncSyntheticConnector((events) => received.push(events));

    assert.deepEqual(received, [[expectedEvent]]);
    assert.deepEqual(Object.keys(received[0][0]).sort(), ["duplicate", "event_id", "occurred_at", "payload_sha256", "wake_count"]);
    assert.doesNotMatch(JSON.stringify(received), /private message body|nested message content/);
    assert.deepEqual(result.events, [expectedEvent]);
    assert.equal(requests.length, 2);
    assert.equal(requests[0].path, "/api/v1/connectors/synthetic-mailbox/sync");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.credentials, "same-origin");
    assert.deepEqual(JSON.parse(requests[0].init.body), { synthetic_only_confirmed: true });
    assert.equal(requests[1].path, "/api/v1/connectors/synthetic-mailbox");
    assert.equal(requests[1].init.credentials, "same-origin");
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("reference-only sync queues a redacted source receipt through its distinct same-origin route", async () => {
  const previousFetch = globalThis.fetch;
  const requests = [];
  const rawEvent = {
    event_id: "event-reference-only-001",
    payload_sha256: "b".repeat(64),
    occurred_at: "2026-11-04T12:00:00Z",
    wake_count: 1,
    duplicate: false,
    mode: "reference_only",
    body: "[SYNTHETIC] body is not part of the reference receipt",
  };
  globalThis.fetch = async (input, init = {}) => {
    requests.push({ path: String(input), init });
    return jsonResponse(init.method === "POST"
      ? { ...syncReceipt([rawEvent]), connector: connectedSnapshot(), mode: "reference_only" }
      : connectedSnapshot());
  };
  try {
    const received = [];
    const result = await panelModule.syncSyntheticReferenceConnector((events) => received.push(events));
    assert.equal(result.mode, "reference_only");
    assert.deepEqual(received, [], "reference-only receipts must not enter the source-content read list");
    assert.deepEqual(Object.keys(result.events[0]).sort(), ["duplicate", "event_id", "occurred_at", "payload_sha256", "wake_count"]);
    assert.doesNotMatch(JSON.stringify(result.events), /body is not part of the reference receipt/);
    assert.equal(requests.length, 2);
    assert.equal(requests[0].path, "/api/v1/connectors/synthetic-mailbox/reference-sync");
    assert.equal(requests[0].init.method, "POST");
    assert.equal(requests[0].init.credentials, "same-origin");
    assert.deepEqual(JSON.parse(requests[0].init.body), { synthetic_only_confirmed: true });
    assert.equal(requests[1].path, "/api/v1/connectors/synthetic-mailbox");
    assert.equal(requests[1].init.credentials, "same-origin");
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("reference-only helper rejects an unlabelled response before exposing it to source readers", async () => {
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async () => jsonResponse(syncReceipt([{
    event_id: "event-unlabelled-001",
    payload_sha256: "c".repeat(64),
    occurred_at: "2026-11-04T12:00:00Z",
    wake_count: 1,
    duplicate: false,
  }]));
  try {
    let callbackCount = 0;
    await assert.rejects(
      panelModule.syncSyntheticReferenceConnector(() => { callbackCount += 1; }),
      /did not confirm a reference-only connector result/,
    );
    assert.equal(callbackCount, 0);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("successful sync invokes onEvents with an empty receipt array", async () => {
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init = {}) => jsonResponse(init.method === "POST"
    ? { ...syncReceipt([]), connector: connectedSnapshot() }
    : connectedSnapshot());
  try {
    const received = [];
    await panelModule.syncSyntheticConnector((events) => received.push(events));
    assert.deepEqual(received, [[]]);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("failed sync does not invoke onEvents", async () => {
  const previousFetch = globalThis.fetch;
  globalThis.fetch = async () => jsonResponse({ error: "synthetic sync failed" }, 503);
  try {
    let callbackCount = 0;
    await assert.rejects(
      panelModule.syncSyntheticConnector(() => { callbackCount += 1; }),
      /synthetic sync failed/,
    );
    assert.equal(callbackCount, 0);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("mounted late permission loss withholds a successful sync receipt and locks further reads", async () => {
  const previousFetch = globalThis.fetch;
  try {
    for (const permission of ["expired", "revoked"]) {
      const calls = [];
      const forwarded = [];
      const event = {
        event_id: `event-synthetic-${permission}`,
        payload_sha256: "d".repeat(64),
        occurred_at: "2026-11-08T12:00:00Z",
        wake_count: 1,
        duplicate: false,
      };
      const denied = connectedSnapshot({
        state: `permission_${permission}`, permission,
      });
      globalThis.fetch = async (path, init = {}) => {
        const method = init.method ?? "GET";
        calls.push([method, String(path)]);
        if (method === "GET") return jsonResponse(calls.length === 1 ? connectedSnapshot() : denied);
        if (method === "POST" && String(path).endsWith("/sync")) {
          return jsonResponse({ ...syncReceipt([event]), connector: connectedSnapshot() });
        }
        throw new Error(`unexpected fake connector request: ${method} ${path}`);
      };
      const host = mountedPanel((events) => forwarded.push(events));
      host.render();
      await host.runEffects();
      let tree = host.render();
      assert.equal(button(tree, "Sync content into session").props.disabled, true);
      nodes(tree, (node) => node.type === "input" && node.props?.type === "checkbox")[0]
        .props.onChange({ target: { checked: true } });
      tree = host.render();
      assert.equal(button(tree, "Sync content into session").props.disabled, false);
      button(tree, "Sync content into session").props.onClick();
      for (let tick = 0; tick < 6; tick += 1) await new Promise((resolve) => setImmediate(resolve));
      tree = host.render();
      assert.deepEqual(forwarded, [], `${permission} permission must not forward a stale event to Workbench`);
      assert.match(text(tree), new RegExp(`Permission ${permission}`));
      assert.equal(button(tree, "Sync content into session").props.disabled, true);
      assert.equal(button(tree, "Queue reference only").props.disabled, true);
      assert.equal(nodes(tree, (node) => node.props?.["aria-label"] === "Latest synthetic event receipts").length, 0);
      assert.equal(calls.filter(([method]) => method === "POST").length, 1, "permission loss must not retry the sync");
    }
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("mounted revoked status clears an earlier receipt without another provider read", async () => {
  const previousFetch = globalThis.fetch;
  const forwarded = [];
  const calls = [];
  const event = {
    event_id: "event-synthetic-earlier",
    payload_sha256: "e".repeat(64),
    occurred_at: "2026-11-08T12:00:00Z",
    wake_count: 1,
    duplicate: false,
  };
  let syncCalls = 0;
  globalThis.fetch = async (path, init = {}) => {
    const method = init.method ?? "GET";
    calls.push([method, String(path)]);
    if (method === "GET") return jsonResponse(syncCalls < 2
      ? connectedSnapshot()
      : connectedSnapshot({ state: "permission_revoked", permission: "revoked" }));
    if (method === "POST" && String(path).endsWith("/sync")) {
      syncCalls += 1;
      return syncCalls === 1
        ? jsonResponse({ ...syncReceipt([event]), connector: connectedSnapshot() })
        : jsonResponse({ error: "connector permission was revoked" }, 409);
    }
    throw new Error(`unexpected fake connector request: ${method} ${path}`);
  };
  try {
    const host = mountedPanel((events) => forwarded.push(events));
    host.render();
    await host.runEffects();
    let tree = host.render();
    nodes(tree, (node) => node.type === "input" && node.props?.type === "checkbox")[0]
      .props.onChange({ target: { checked: true } });
    tree = host.render();
    button(tree, "Sync content into session").props.onClick();
    for (let tick = 0; tick < 6; tick += 1) await new Promise((resolve) => setImmediate(resolve));
    tree = host.render();
    assert.deepEqual(forwarded, [[event]]);
    assert.equal(nodes(tree, (node) => node.props?.["aria-label"] === "Latest synthetic event receipts").length, 1);

    button(tree, "Sync content into session").props.onClick();
    for (let tick = 0; tick < 6; tick += 1) await new Promise((resolve) => setImmediate(resolve));
    tree = host.render();
    assert.deepEqual(forwarded, [[event], []], "current source selection is cleared after revocation");
    assert.match(text(tree), /Permission revoked/);
    assert.equal(nodes(tree, (node) => node.props?.["aria-label"] === "Latest synthetic event receipts").length, 0);
    assert.equal(button(tree, "Sync content into session").props.disabled, true);
    assert.equal(calls.filter(([method]) => method === "POST").length, 2, "revocation cannot trigger a retry");
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("panel keeps the synthetic-only disclosure", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.default, { onEvents: () => {} }));
  assert.match(html, /local fake mailbox for workflow testing/);
  assert.match(html, /does not connect an account/);
  assert.match(html, /Queue reference only/);
  assert.match(html, /Sync content into session/);
});

test("event digest renders an encoding-safe ASCII abbreviation", () => {
  const html = renderToStaticMarkup(React.createElement(panelModule.ConnectorEventDigest, { sha256: "a".repeat(64) }));
  assert.equal(html, `<code>${"a".repeat(16)}...</code>`);
});
