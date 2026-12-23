import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createHash } from "node:crypto";
import { createServer } from "vite";

let vite;
let panel;

const mountedReactPlugin = {
  name: "gmail-journey-mounted-react",
  enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0gmail-journey-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0gmail-journey-jsx";
    return null;
  },
  load(id) {
    if (id === "\0gmail-journey-react") return [
      "const host = () => globalThis.__gmailJourneyHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function useSyncExternalStore(_subscribe, getSnapshot) { return host().useSyncExternalStore(getSnapshot); }",
    ].join("\n");
    if (id === "\0gmail-journey-jsx") return [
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
  panel = await vite.ssrLoadModule("/src/components/GmailSourceReviewPanel.tsx");
});
after(async () => { await vite?.close(); });

function sameDependencies(left, right) {
  return Array.isArray(left) && Array.isArray(right) && left.length === right.length &&
    left.every((value, index) => Object.is(value, right[index]));
}

function createHost(session, fetcher) {
  const scopes = new Map();
  let frame = null;
  let effects = [];
  let visited = new Set();
  const slotsFor = () => {
    let slots = scopes.get(frame.name);
    if (!slots) { slots = []; scopes.set(frame.name, slots); }
    return slots;
  };
  const nextSlot = () => ({ slots: slotsFor(), index: frame.cursor++ });
  const withScope = (name, render) => {
    const previous = frame;
    frame = { name, cursor: 0 };
    visited.add(name);
    try { return render(); } finally { frame = previous; }
  };
  const resolveTree = (node) => {
    if (node == null || typeof node !== "object") return node;
    if (Array.isArray(node)) return node.map(resolveTree);
    if (node.type === Symbol.for("react.fragment")) return resolveTree(node.props?.children);
    if (typeof node.type === "function") {
      const name = `${node.type.name}:${node.key ?? ""}`;
      return resolveTree(withScope(name, () => node.type(node.props ?? {})));
    }
    return { ...node, props: { ...node.props, children: resolveTree(node.props?.children) } };
  };
  const host = {
    useState(initial) {
      const { slots, index } = nextSlot();
      if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => { slots[index].value = typeof next === "function" ? next(slots[index].value) : next; }];
    },
    useRef(initial) {
      const { slots, index } = nextSlot();
      if (!slots[index]) slots[index] = { value: { current: initial } };
      return slots[index].value;
    },
    useEffect(effect, dependencies) {
      const { slots, index } = nextSlot();
      if (slots[index] && sameDependencies(slots[index].dependencies, dependencies)) return;
      slots[index]?.cleanup?.();
      const slot = { dependencies, cleanup: null };
      slots[index] = slot;
      effects.push(() => { slot.cleanup = effect(); });
    },
    useSyncExternalStore(getSnapshot) { nextSlot(); return getSnapshot(); },
    render() {
      globalThis.__gmailJourneyHookHost = host;
      visited = new Set();
      const tree = resolveTree(withScope("root", () => panel.GmailSourceReviewPanel({ session, fetcher })));
      for (const [name, slots] of scopes) {
        if (!visited.has(name)) {
          slots.forEach((slot) => slot?.cleanup?.());
          scopes.delete(name);
        }
      }
      return tree;
    },
    async runEffects() {
      const pending = effects;
      effects = [];
      pending.forEach((effect) => effect());
      await new Promise((resolve) => setImmediate(resolve));
    },
    close() {
      for (const slots of scopes.values()) slots.forEach((slot) => slot?.cleanup?.());
      scopes.clear();
      delete globalThis.__gmailJourneyHookHost;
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
function sha256(value) { return createHash("sha256").update(value, "utf8").digest("hex"); }
function json(body, status = 200, headers = {}) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json", ...headers } });
}
function flowStorage() {
  const values = new Map();
  return {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => { values.set(key, value); },
    removeItem: (key) => { values.delete(key); },
  };
}
async function until(predicate) {
  for (let attempt = 0; attempt < 200; attempt += 1) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  assert.fail("synthetic mounted journey did not reach its expected state");
}
function click(tree, label) {
  const button = nodes(tree, (node) => node.type === "button" && text(node).includes(label))[0];
  assert.ok(button, `missing mounted button: ${label}`);
  assert.equal(button.props.disabled, false, `${label} must be available only at the current scope`);
  button.props.onClick();
}

test("mounted selected Gmail passage saves owner wording and retains only a cited BHG source after disconnect", async () => {
  const source = { source_ref: "gm-src-synthetic-mounted", sha256: "a".repeat(64),
    retrieved_at: "2026-11-08T12:00:00Z", byte_length: 512, message_count: 1 };
  const message = { message_ref: "gm-msg-synthetic-mounted", from: "Synthetic Sender <sender@example.test>",
    subject: "[SYNTHETIC] Rate source", date: source.retrieved_at,
    body_text: "[SYNTHETIC] Café rate is seventeen dollars per hour." };
  const quote = "Café rate";
  const start = message.body_text.indexOf(quote);
  const startByte = Buffer.byteLength(message.body_text.slice(0, start), "utf8");
  const endByte = startByte + Buffer.byteLength(quote, "utf8");
  const detail = { source, thread: { source_ref: source.source_ref, sha256: source.sha256,
    retrieved_at: source.retrieved_at, duplicate: false, messages: [message] } };
  const storeID = "pp-synthetic-mounted";
  const title = "Synthetic rate note";
  const wording = "Owner-written synthetic rate review.";
  const item = { id: "ctx-synthetic-mounted", kind: "note", versions: [{ number: 1, title, body: wording,
    saved_at: "2026-11-08T12:01:00Z", provenance: {
      source_id: source.source_ref, source_kind: "gmail", source_ref: source.source_ref,
      source_sha256: source.sha256, message_ref: message.message_ref, message_sha256: sha256(message.body_text),
      start_byte: startByte, end_byte: endByte, quote_sha256: sha256(quote),
      capture_mode: "owner_selected", review_state: "owner_reviewed",
    } }] };
  const account = { email: "owner@example.test", scope: panel.GMAIL_READONLY_SCOPE,
    permission: "connected", connected_at: "2026-11-08T12:00:00Z" };
  let connected = false;
  let captured = false;
  let saved = false;
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    requests.push([method, path]);
    assert.match(path, /^\/api\/v1\//, "only synthetic same-origin BHG endpoints are available");
    if (path === "/api/v1/owner-session/status") return json({ verified: true });
    if (path === "/api/v1/gmail/account" && method === "GET") return json({ connected, ...(connected ? { account } : {}) });
    if (path === "/api/v1/gmail/connect" && method === "POST") return json({ flow_id: "synthetic-mounted-flow",
      scope: panel.GMAIL_READONLY_SCOPE, expires_at: new Date(Date.now() + 180_000).toISOString() }, 202);
    if (path === "/api/v1/_broker/google/system-browser" && method === "POST") {
      assert.deepEqual(JSON.parse(init.body), { provider: "gmail", flow_id: "synthetic-mounted-flow" });
      return json({ opened: true }, 202);
    }
    if (path === "/api/v1/gmail/connect/synthetic-mounted-flow" && method === "GET") {
      connected = true;
      return json({ connected: true, account });
    }
    if (path === "/api/v1/gmail/sources?limit=20") return json({ sources: captured ? [source] : [], limit: 20 });
    if (path === "/api/v1/gmail/threads" && method === "POST") {
      const selection = JSON.parse(init.body);
      return json({ threads: [{ thread_handle: "synthetic-mounted-thread", subject: message.subject,
        from: message.from, date: message.date, snippet: "Synthetic bounded metadata" }],
      selection, listed_total: 1, selection_limit: selection.max_threads, attachment_policy: "excluded" });
    }
    if (path === "/api/v1/gmail/threads/synthetic-mounted-thread/capture" && method === "POST") {
      captured = true;
      return json(detail.thread, 201);
    }
    if (path === `/api/v1/gmail/sources/${source.source_ref}` && method === "GET") return json(detail);
    if (path === "/api/v1/passport/data/status") return json({ configured: true, context_available: true,
      storage: { state: "synthetic-contract-test", locked: false, real_data_import_allowed: true,
        reason: "Synthetic fixture only." } });
    if (path === "/api/v1/passport/context/items" && method === "GET") {
      const revision = saved ? 8 : 7;
      return json({ store_id: storeID, revision, items: saved ? [item] : [] }, 200,
        { ETag: `"passport-${storeID}-${revision}"` });
    }
    if (path === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), `"passport-${storeID}-7"`);
      assert.match(new Headers(init.headers).get("Idempotency-Key"), /^[a-f0-9]{64}$/u,
        "the mounted save carries only the exact-request journal digest");
      assert.deepEqual(JSON.parse(init.body), { title, body: wording, start_byte: startByte,
        end_byte: endByte, quote, confirm_exact_passage: true });
      saved = true;
      return json({ item, store_id: storeID, revision: 8, readback_verified: true }, 201);
    }
    if (path === "/api/v1/gmail/account" && method === "DELETE") {
      connected = false;
      return json({ disconnected: true, retained_source_count: 1,
        retained_source_count_capped: false, imported_sources_remain: true });
    }
    throw new Error(`unexpected synthetic journey request: ${method} ${path}`);
  };

  const session = new panel.GmailSourceReviewSession(fetcher, undefined, flowStorage());
  const host = createHost(session, fetcher);
  try {
    host.render();
    await host.runEffects();
    await until(() => session.getSnapshot().access === "disconnected");
    click(host.render(), "Connect Google account");
    await until(() => session.getSnapshot().access === "connected");
    assert.match(text(host.render()), /gmail.readonly/);
    click(host.render(), "Review matching threads");
    await until(() => session.getSnapshot().page?.threads.length === 1);
    click(host.render(), "Capture and inspect exact source");
    await until(() => session.getSnapshot().sourceDetail?.source.source_ref === source.source_ref);
    let tree = host.render();
    await host.runEffects();
    await until(() => text(host.render()).includes(sha256(message.body_text)));
    tree = host.render();
    const selectedText = nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0];
    selectedText.props.onSelect({ currentTarget: { selectionStart: start, selectionEnd: start + quote.length } });
    tree = host.render();
    assert.match(text(tree), /SELECTED MESSAGE BYTES/);
    assert.match(text(tree), new RegExp(`${startByte}[^0-9]+${endByte}`));
    const titleLabel = nodes(tree, (node) => node.type === "label" && text(node).includes("Context title"))[0];
    nodes(titleLabel, (node) => node.type === "input")[0].props.onChange({ currentTarget: { value: title } });
    const wordingLabel = nodes(tree, (node) => node.type === "label" && text(node).includes("Your reviewed context"))[0];
    nodes(wordingLabel, (node) => node.type === "textarea")[0].props.onChange({ currentTarget: { value: wording } });
    tree = host.render();
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Save to protected Passport")[0].props.disabled, false);
    nodes(tree, (node) => node.type === "form")[0].props.onSubmit({ preventDefault() {} });
    await until(() => session.getSnapshot().savedPassportCitation?.receipt.item_id === item.id);
    tree = host.render();
    assert.match(text(tree), /Passport save and fresh readback verified/);
    assert.match(text(tree), /Passport citation verified in this browser session/);
    assert.match(text(tree), new RegExp(source.sha256));
    assert.match(text(tree), new RegExp(sha256(quote)));
    const confirm = nodes(tree, (node) => node.type === "label" && text(node).includes("I understand captured sources remain"))[0];
    nodes(confirm, (node) => node.type === "input")[0].props.onChange({ currentTarget: { checked: true } });
    click(host.render(), "Disconnect Gmail");
    await until(() => session.getSnapshot().access === "disconnected");
    tree = host.render();
    assert.match(text(tree), /Passport citation verified in this browser session/);
    assert.match(text(tree), /owner@example\.test.*gmail\.readonly/);
    assert.match(text(tree), /Read saved source/);
    assert.equal(nodes(tree, (node) => node.type === "textarea" && node.props.readOnly).length, 0,
      "disconnect unmounts the selected message bytes while retaining a redacted citation");
    const providerReadsBefore = requests.filter(([, path]) => path.includes("/threads")).length;
    click(tree, "Read saved source");
    await until(() => session.getSnapshot().sourceDetail?.source.source_ref === source.source_ref);
    tree = host.render();
    assert.equal(nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.value,
      message.body_text, "the retained local GET reopens the exact selected message bytes");
    assert.match(text(tree), /retained BHG copy can be reviewed after Gmail disconnect/);
    assert.equal(requests.filter(([, path]) => path.includes("/threads")).length, providerReadsBefore,
      "post-disconnect review reads only the retained BHG source, never the provider");
    assert.equal(requests.filter(([method, path]) => method === "POST" && path.includes("/passport/context/gmail/")).length, 1);
    assert.equal(requests.filter(([method, path]) => method === "DELETE" && path === "/api/v1/gmail/account").length, 1);
    assert.equal(requests.some(([, path]) => /googleapis|\/send|\/messages\//i.test(path)), false);
  } finally {
    host.close();
  }
});

test("mounted Gmail panel resumes a lost disconnect with read-only recovery after remount", async () => {
  const selected = { source_ref: "gm-source-synthetic-recovery-selected", sha256: "a".repeat(64),
    retrieved_at: "2026-11-08T12:00:00Z", byte_length: 96, message_count: 1 };
  const sibling = { source_ref: "gm-source-synthetic-recovery-sibling", sha256: "b".repeat(64),
    retrieved_at: "2026-11-08T12:00:00Z", byte_length: 48, message_count: 1 };
  const account = { email: "owner@example.test", scope: panel.GMAIL_READONLY_SCOPE,
    permission: "connected", connected_at: "2026-11-08T12:00:00Z" };
  const storage = flowStorage();
  const requests = [];
  let connected = true;
  let deletes = 0;
  const fetcher = async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    requests.push([method, path]);
    assert.match(path, /^\/api\/v1\//, "recovery uses only same-origin BHG routes");
    if (path === "/api/v1/owner-session/status") return json({ verified: true,
      expires_at: "2099-12-03T12:00:00Z" });
    if (path === "/api/v1/gmail/account" && method === "GET") {
      return json(connected ? { connected: true, account } : { connected: false });
    }
    if (path === "/api/v1/gmail/sources?limit=20") return json({ sources: [selected, sibling], limit: 20 });
    if (path === "/api/v1/gmail/account" && method === "DELETE") {
      deletes += 1;
      connected = false; // Simulate the protected-state commit followed by a lost reply.
      throw new TypeError("synthetic disconnect response lost after service commit");
    }
    throw new Error(`unexpected synthetic Gmail recovery request: ${method} ${path}`);
  };

  const firstSession = new panel.GmailSourceReviewSession(fetcher, undefined, storage);
  const firstHost = createHost(firstSession, fetcher);
  try {
    firstHost.render();
    await firstHost.runEffects();
    await until(() => firstSession.getSnapshot().access === "connected");
    let tree = firstHost.render();
    const retainedCopyConsent = nodes(tree, (node) => node.type === "label" &&
      text(node).includes("I understand captured sources remain"))[0];
    assert.ok(retainedCopyConsent, "the mounted connected panel explains BHG-copy retention");
    nodes(retainedCopyConsent, (node) => node.type === "input")[0].props.onChange({
      currentTarget: { checked: true },
    });
    click(firstHost.render(), "Disconnect Gmail");
    await until(() => firstSession.getSnapshot().pendingDisconnect !== null &&
      firstSession.getSnapshot().busyAction === "");
    tree = firstHost.render();
    assert.match(text(tree), /Disconnect outcome UNKNOWN/);
    assert.match(text(tree), /No second disconnect DELETE is available in this session/);
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node) ===
      "Recheck exact disconnect without another deletion").length, 1);
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node) === "Disconnect Gmail").length, 0);
    assert.equal(deletes, 1);
  } finally {
    firstHost.close();
  }

  const marker = storage.getItem("bhg.gmail.pending-disconnect.v1");
  assert.ok(marker, "the exact pending marker survives the browser-panel remount");
  assert.doesNotMatch(marker, /owner@example|gm-source-synthetic|body_text|message_ref/,
    "recovery storage retains fingerprints and counts, not mailbox identity or content");
  const reopenedSession = new panel.GmailSourceReviewSession(fetcher, undefined, storage);
  const reopenedHost = createHost(reopenedSession, fetcher);
  try {
    const pendingTree = reopenedHost.render();
    assert.match(text(pendingTree), /Disconnect outcome UNKNOWN/);
    assert.doesNotMatch(text(pendingTree), /Original account fingerprint|owner@example\.test/,
      "the pending disconnect marker does not expose account data before BHG owner verification");
    assert.match(text(pendingTree), /Verify the BHG owner session before checking the original account and protected source references/);
    assert.doesNotMatch(text(pendingTree), /owner@example\.test/);
    assert.equal(nodes(pendingTree, (node) => node.type === "button" && text(node) ===
      "Recheck exact disconnect without another deletion").length, 0,
    "recovery stays blocked until the service confirms this BHG owner session");

    const recoveryStart = requests.length;
    await reopenedHost.runEffects();
    await until(() => reopenedSession.getSnapshot().pendingDisconnect === null &&
      reopenedSession.getSnapshot().access === "disconnected");
    const recoveredTree = reopenedHost.render();
    assert.match(text(recoveredTree), /Read-only recovery found no connection/);
    assert.match(text(recoveredTree), /No second disconnect request was sent/);
    assert.ok(text(recoveredTree).includes(selected.source_ref));
    assert.ok(text(recoveredTree).includes(sibling.source_ref));
    assert.deepEqual(requests.slice(recoveryStart).map(([method, path]) => [method, path]), [
      ["GET", "/api/v1/owner-session/status"],
      ["GET", "/api/v1/gmail/account"],
      ["GET", "/api/v1/gmail/sources?limit=20"],
    ], "remount recovery is owner verification plus exact account/source readback only");
    assert.equal(storage.getItem("bhg.gmail.pending-disconnect.v1"), null,
      "the marker clears only after matching read-only recovery succeeds");
    assert.equal(deletes, 1, "remount and recovery never replay the original DELETE");
    assert.equal(requests.some(([, path]) => /googleapis|\/send|\/modify|\/trash|\/messages\//i.test(path)), false);
  } finally {
    reopenedHost.close();
  }
});
