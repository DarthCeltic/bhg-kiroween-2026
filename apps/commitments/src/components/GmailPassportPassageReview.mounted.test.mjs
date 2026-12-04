import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createHash } from "node:crypto";
import { createServer } from "vite";

let vite;
let review;
const source = { source_ref: "gm-src-synthetic-race", sha256: "a".repeat(64) };
const message = {
  message_ref: "gm-msg-synthetic-race", from: "Synthetic sender <sender@example.test>",
  subject: "[SYNTHETIC] Selected passage", date: "2026-11-08T12:00:00Z",
  body_text: "[SYNTHETIC] Exact selected passage for owner review.",
};
const quote = "selected passage";
const selectionStart = message.body_text.indexOf(quote);
const storeID = "pp-synthetic-race-store";
const beforeETag = `"passport-${storeID}-7"`;

const mountedReactPlugin = {
  name: "gmail-passport-mounted-react",
  enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0gmail-passport-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0gmail-passport-jsx";
    return null;
  },
  load(id) {
    if (id === "\0gmail-passport-react") return [
      "const host = () => globalThis.__gmailPassportHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
    ].join("\n");
    if (id === "\0gmail-passport-jsx") return [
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
  review = await vite.ssrLoadModule("/src/components/GmailPassportPassageReview.tsx");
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
function createHost(fetcher, values = new Map()) {
  const slots = [];
  let cursor = 0;
  let effects = [];
  let currentSource = source;
  let currentMessage = message;
  let ownerVerified = true;
  let passportSaveAllowed = true;
  let verifiedCalls = 0;
  const recoveryStorage = {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => { values.set(key, value); },
    removeItem: (key) => { values.delete(key); },
  };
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
    closeScope(next) { ownerVerified = next.ownerVerified; passportSaveAllowed = next.passportSaveAllowed; },
    selectReview(nextSource, nextMessage) { currentSource = nextSource; currentMessage = nextMessage; },
    verifiedCalls: () => verifiedCalls,
    recoveryValues: () => [...values.values()],
    render() {
      cursor = 0;
      globalThis.__gmailPassportHookHost = host;
      return resolveTree(review.GmailPassportPassageReview({
        source: currentSource, message: currentMessage, ownerVerified, sourceReadAllowed: true, passportSaveAllowed,
        fetcher, recoveryStorage, onSaveVerified: () => { verifiedCalls += 1; },
      }));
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

test("retained protected passage after disconnect saves a cited item without another Gmail read", async () => {
  const requests = [];
  const item = exactItem("pp-synthetic-retained-source");
  let snapshotReads = 0;
  const fetcher = async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    requests.push([method, path]);
    if (path === "/api/v1/owner-session/status") return json({ verified: true });
    if (path === "/api/v1/passport/data/status") return json({
      configured: true, context_available: true,
      storage: { state: "synthetic-test-contract", locked: false, real_data_import_allowed: true },
    });
    if (path === "/api/v1/passport/context/items") {
      snapshotReads += 1;
      return snapshotReads === 1
        ? json({ store_id: storeID, revision: 7, items: [] }, 200, { ETag: beforeETag })
        : json({ store_id: storeID, revision: 8, items: [item] }, 200, { ETag: `"passport-${storeID}-8"` });
    }
    if (method === "POST" && path === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}`) {
      assert.equal(new Headers(init.headers).get("If-Match"), beforeETag);
      return json({ item, store_id: storeID, revision: 8, readback_verified: true }, 201);
    }
    throw new Error(`unexpected synthetic request ${method} ${path}`);
  };
  const host = createHost(fetcher);
  let tree = host.render();
  await host.runEffects();
  await until(() => text(host.render()).includes(sha256(message.body_text)));
  assert.match(text(host.render()), /Exact protected source readback is current for manual Passport review/);
  nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length },
  });
  tree = host.render();
  nodes(tree, (node) => node.type === "input")[0].props.onChange({ currentTarget: { value: "Synthetic rate note" } });
  nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0].props.onChange({
    currentTarget: { value: "Owner-authored synthetic passage review." },
  });
  tree = host.render();
  const save = nodes(tree, (node) => node.type === "button" && text(node).includes("Save to protected Passport"))[0];
  assert.equal(save.props.disabled, false, "a freshly read retained copy remains available for an owner-written save");
  nodes(tree, (node) => node.type === "form")[0].props.onSubmit({ preventDefault() {} });
  await until(() => host.verifiedCalls() === 1);
  assert.match(text(host.render()), /Passport save and fresh readback verified/);
  assert.match(text(host.render()), new RegExp(item.id));
  assert.equal(requests.filter(([method]) => method === "POST").length, 1);
  assert.ok(requests.every(([, path]) => !path.startsWith("/api/v1/gmail/")),
    "the retained-source save uses only protected owner and Passport endpoints");
  delete globalThis.__gmailPassportHookHost;
});

test("switching exact source and message clears the previous passage before Passport create", async () => {
  const requests = [];
  const fetcher = async (input, init = {}) => {
    requests.push([init.method ?? "GET", String(input)]);
    throw new Error("a switched, unselected source must not enter the Passport API");
  };
  const host = createHost(fetcher);
  let tree = host.render();
  await host.runEffects();
  nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length },
  });
  tree = host.render();
  nodes(tree, (node) => node.type === "input")[0].props.onChange({ currentTarget: { value: "Synthetic rate note" } });
  nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0].props.onChange({
    currentTarget: { value: "Owner-authored synthetic passage review." },
  });
  tree = host.render();
  assert.match(text(tree), /SELECTED MESSAGE BYTES/);

  const nextSource = { source_ref: "gm-src-synthetic-switched", sha256: "b".repeat(64) };
  const nextMessage = { ...message, message_ref: "gm-msg-synthetic-switched", subject: "[SYNTHETIC] New message" };
  host.selectReview(nextSource, nextMessage);
  tree = host.render();
  assert.match(text(tree), /gm-msg-synthetic-switched/);
  assert.doesNotMatch(text(tree), /SELECTED MESSAGE BYTES|selected passage<\/blockquote>/,
    "the prior selected citation must disappear on the first render of the new source");
  assert.equal(nodes(tree, (node) => node.type === "form").length, 0,
    "the old reviewed wording cannot become an action for the new message");
  assert.deepEqual(requests, []);
  delete globalThis.__gmailPassportHookHost;
});

test("reselecting passage bytes during the protected pre-create read clears wording and stops the stale save", async () => {
  let releaseSnapshot;
  let posts = 0;
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    requests.push([method, path]);
    if (path === "/api/v1/owner-session/status") return json({ verified: true });
    if (path === "/api/v1/passport/data/status") return json({
      configured: true, context_available: true,
      storage: { state: "synthetic-test-contract", locked: false, real_data_import_allowed: true },
    });
    if (path === "/api/v1/passport/context/items") {
      return new Promise((resolve) => { releaseSnapshot = resolve; });
    }
    if (method === "POST") {
      posts += 1;
      throw new Error("a stale passage must not enter the Passport create API");
    }
    throw new Error(`unexpected synthetic request ${method} ${path}`);
  };
  const host = createHost(fetcher);
  let tree = host.render();
  await host.runEffects();
  await until(() => text(host.render()).includes(sha256(message.body_text)));
  nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length },
  });
  tree = host.render();
  nodes(tree, (node) => node.type === "input")[0].props.onChange({ currentTarget: { value: "Synthetic rate note" } });
  nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0].props.onChange({
    currentTarget: { value: "Owner-authored synthetic passage review." },
  });
  tree = host.render();
  assert.match(text(tree), /selected passage/);
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node).includes("Save to protected Passport"))[0].props.disabled,
    false, "the exact message digest must be ready before the test begins a protected save");
  nodes(tree, (node) => node.type === "form")[0].props.onSubmit({ preventDefault() {} });
  await until(() => typeof releaseSnapshot === "function");

  const nextQuote = "owner review";
  const nextStart = message.body_text.indexOf(nextQuote);
  nodes(host.render(), (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart: nextStart, selectionEnd: nextStart + nextQuote.length },
  });
  tree = host.render();
  assert.match(text(tree), /SELECTED MESSAGE BYTES/);
  const titleAfterChange = nodes(tree, (node) => node.type === "input")[0].props.value;
  const wordingAfterChange = nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0].props.value;
  nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length },
  });
  host.render();
  releaseSnapshot(json({ store_id: storeID, revision: 7, items: [] }, 200, { ETag: beforeETag }));
  await flush();
  assert.equal(posts, 0, "reselecting the original bytes does not revive the stale in-flight review");
  assert.equal(titleAfterChange, "", "old owner title is cleared with its passage");
  assert.equal(wordingAfterChange, "", "old owner wording is cleared with its passage");
  assert.match(text(host.render()), new RegExp(source.sha256), "the saved source digest remains explicit in review");
  assert.equal(host.verifiedCalls(), 0);
  assert.deepEqual(host.recoveryValues(), [], "no pending marker is retained when no POST began");
  assert.ok(requests.every(([method]) => method === "GET"), "the path uses only same-origin readback");
  delete globalThis.__gmailPassportHookHost;
});

test("reselecting after the exact create starts cannot publish the late citation or replay the POST", async () => {
  let releaseCreate;
  let posts = 0;
  const item = exactItem("pp-synthetic-reselected-late");
  const fetcher = async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    if (path === "/api/v1/owner-session/status") return json({ verified: true });
    if (path === "/api/v1/passport/data/status") return json({
      configured: true, context_available: true,
      storage: { state: "synthetic-test-contract", locked: false, real_data_import_allowed: true },
    });
    if (path === "/api/v1/passport/context/items") {
      return json({ store_id: storeID, revision: 7, items: [] }, 200, { ETag: beforeETag });
    }
    if (method === "POST" && path === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}`) {
      posts += 1;
      return new Promise((resolve) => { releaseCreate = resolve; });
    }
    throw new Error(`unexpected synthetic request ${method} ${path}`);
  };
  const host = createHost(fetcher);
  let tree = host.render();
  await host.runEffects();
  await until(() => text(host.render()).includes(sha256(message.body_text)));
  tree = host.render();
  nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length },
  });
  tree = host.render();
  nodes(tree, (node) => node.type === "input")[0].props.onChange({ currentTarget: { value: "Synthetic rate note" } });
  nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0].props.onChange({
    currentTarget: { value: "Owner-authored synthetic passage review." },
  });
  tree = host.render();
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node).includes("Save to protected Passport"))[0].props.disabled,
    false, "the exact message digest must be ready before the test begins a protected save");
  nodes(tree, (node) => node.type === "form")[0].props.onSubmit({ preventDefault() {} });
  await until(() => typeof releaseCreate === "function");

  const nextQuote = "owner review";
  const nextStart = message.body_text.indexOf(nextQuote);
  nodes(host.render(), (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart: nextStart, selectionEnd: nextStart + nextQuote.length },
  });
  host.render();
  releaseCreate(json({ item, store_id: storeID, revision: 8, readback_verified: true }, 201));
  await flush();
  tree = host.render();
  assert.equal(posts, 1);
  assert.equal(host.verifiedCalls(), 0, "a changed selection cannot publish the old citation");
  assert.match(text(tree), /another exact source, message, or passage has an unknown outcome/i);
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node).includes("Read exact Passport status")).length, 0,
    "only the original exact review may reconcile an uncertain result");
  assert.doesNotMatch(text(tree), /Passport save and fresh readback verified|pp-synthetic-reselected-late/);
  assert.equal(host.recoveryValues().length, 1, "the bounded recovery digest remains for deliberate exact remount recovery");
  delete globalThis.__gmailPassportHookHost;
});

test("remount recovery with identical message bytes refuses a changed source or message reference", async () => {
  const values = new Map();
  const recoveryStorage = {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => { values.set(key, value); },
    removeItem: (key) => { values.delete(key); },
  };
  let posts = 0;
  const fetcher = async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    if (path === "/api/v1/owner-session/status") return json({ verified: true });
    if (path === "/api/v1/passport/data/status") return json({
      configured: true, context_available: true,
      storage: { state: "synthetic-test-contract", locked: false, real_data_import_allowed: true },
    });
    if (path === "/api/v1/passport/context/items") {
      return json({ store_id: storeID, revision: 7, items: [] }, 200, { ETag: beforeETag });
    }
    if (method === "POST") {
      posts += 1;
      throw new Error("synthetic save response lost after the exact request");
    }
    throw new Error(`unexpected synthetic request ${method} ${path}`);
  };
  const session = new review.GmailPassportSaveSession(recoveryStorage);
  await assert.rejects(session.save({
    source, message, selection: { startByte: selectionStart, endByte: selectionStart + quote.length, quote },
    title: "Synthetic rate note", body: "Owner-authored synthetic passage review.", fetcher,
  }), /outcome is unknown/i);
  assert.equal(posts, 1);
  assert.equal(values.size, 1, "only a bounded fingerprint survives the lost response");

  let mountedRequests = 0;
  const host = createHost(async () => { mountedRequests += 1; throw new Error("recovery review must not call an endpoint"); }, values);
  const otherSource = { ...source, source_ref: "gm-src-other-account-same-bytes" };
  const otherMessage = { ...message, message_ref: "gm-msg-other-account-same-bytes" };
  host.selectReview(otherSource, otherMessage);
  let tree = host.render();
  await host.runEffects();
  await until(() => text(host.render()).includes(sha256(message.body_text)));
  nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length },
  });
  tree = host.render();
  nodes(tree, (node) => node.type === "input")[0].props.onChange({ currentTarget: { value: "Synthetic rate note" } });
  nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0].props.onChange({
    currentTarget: { value: "Owner-authored synthetic passage review." },
  });
  tree = host.render();
  await host.runEffects();
  tree = host.render();
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node).includes("Recover exact prior save"))[0].props.disabled, true,
    "identical body/source digests cannot make another source and message recoverable");
  assert.match(text(tree), /complete original source, message, passage, and owner wording fingerprint is not confirmed/i);
  assert.equal(mountedRequests, 0);

  host.selectReview(source, message);
  host.render();
  await host.runEffects();
  tree = host.render();
  nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length },
  });
  tree = host.render();
  nodes(tree, (node) => node.type === "input")[0].props.onChange({ currentTarget: { value: "Synthetic rate note" } });
  nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0].props.onChange({
    currentTarget: { value: "Owner-authored synthetic passage review." },
  });
  host.render();
  await host.runEffects();
  await until(() => {
    const action = nodes(host.render(), (node) => node.type === "button" && text(node).includes("Recover exact prior save"))[0];
    return action && action.props.disabled === false;
  });
  assert.equal(mountedRequests, 0, "exact review readiness performs only local digest work");
  assert.equal(posts, 1, "no second create POST occurs during review or account switch");

  host.selectReview(otherSource, otherMessage);
  host.render();
  await host.runEffects();
  tree = host.render();
  nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length },
  });
  tree = host.render();
  nodes(tree, (node) => node.type === "input")[0].props.onChange({ currentTarget: { value: "Synthetic rate note" } });
  nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0].props.onChange({
    currentTarget: { value: "Owner-authored synthetic passage review." },
  });
  tree = host.render();
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node).includes("Recover exact prior save"))[0].props.disabled, true,
    "a previously matching digest result cannot republish recovery readiness under a changed source");
  await host.runEffects();
  assert.equal(nodes(host.render(), (node) => node.type === "button" && text(node).includes("Recover exact prior save"))[0].props.disabled, true);
  assert.equal(mountedRequests, 0);
  delete globalThis.__gmailPassportHookHost;
});
async function flush() { for (let index = 0; index < 10; index += 1) await new Promise((resolve) => setImmediate(resolve)); }
async function until(predicate) {
  const deadline = performance.now() + 5000;
  do {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 5));
  } while (performance.now() < deadline);
  throw new Error("synthetic Passport request did not reach the expected read boundary");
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
function json(value, status = 200, headers = {}) {
  return Response.json(value, { status, headers });
}
function sha256(value) { return createHash("sha256").update(value, "utf8").digest("hex"); }
function exactItem(id) {
  return {
    id, kind: "note", versions: [{
      number: 1, title: "Synthetic rate note", body: "Owner-authored synthetic passage review.",
      saved_at: "2026-11-08T12:00:00Z",
      provenance: {
        source_kind: "gmail", source_id: source.source_ref, source_ref: source.source_ref,
        source_sha256: source.sha256, message_ref: message.message_ref,
        message_sha256: sha256(message.body_text), start_byte: selectionStart,
        end_byte: selectionStart + quote.length, quote_sha256: sha256(quote),
        capture_mode: "owner_selected", review_state: "owner_reviewed",
      },
    }],
  };
}

test("late Passport create result after owner or source scope loss stays unknown until explicit GET-only readback", async () => {
  for (const lost of ["owner", "source"]) {
    let releaseCreate;
    let snapshotReads = 0;
    const requests = [];
    const item = exactItem(`pp-synthetic-late-${lost}`);
    const fetcher = async (input, init = {}) => {
      const path = String(input);
      const method = init.method ?? "GET";
      requests.push([method, path]);
      if (path === "/api/v1/owner-session/status") return json({ verified: true });
      if (path === "/api/v1/passport/data/status") return json({
        configured: true, context_available: true,
        storage: { state: "synthetic-test-contract", locked: false, real_data_import_allowed: true },
      });
      if (path === "/api/v1/passport/context/items") {
        snapshotReads += 1;
        return snapshotReads === 1
          ? json({ store_id: storeID, revision: 7, items: [] }, 200, { ETag: beforeETag })
          : json({ store_id: storeID, revision: 8, items: [item] }, 200, { ETag: `"passport-${storeID}-8"` });
      }
      if (method === "POST" && path === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}`) {
        return new Promise((resolve) => { releaseCreate = resolve; });
      }
      throw new Error(`unexpected synthetic request ${method} ${path}`);
    };
    const host = createHost(fetcher);
    let tree = host.render();
    await host.runEffects();
    await until(() => text(host.render()).includes(sha256(message.body_text)));
    nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
      currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length },
    });
    tree = host.render();
    nodes(tree, (node) => node.type === "input")[0].props.onChange({ currentTarget: { value: "Synthetic rate note" } });
    nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0].props.onChange({
      currentTarget: { value: "Owner-authored synthetic passage review." },
    });
    tree = host.render();
    nodes(tree, (node) => node.type === "form")[0].props.onSubmit({ preventDefault() {} });
    await until(() => typeof releaseCreate === "function");
    host.closeScope(lost === "owner"
      ? { ownerVerified: false, passportSaveAllowed: false }
      : { ownerVerified: true, passportSaveAllowed: false });
    host.render();
    releaseCreate(json({ item, store_id: storeID, revision: 8, readback_verified: true }, 201));
    await flush();
    tree = host.render();
    assert.match(text(tree), /Save outcome unknown/i, `${lost} scope loss cannot publish a verified citation`);
    const restrictedReadback = nodes(tree, (node) => node.type === "button" && text(node).includes("Read exact Passport status"))[0];
    assert.equal(restrictedReadback.props.disabled, true, `${lost} scope loss disables the read-only action until exact review returns`);
    assert.equal(host.verifiedCalls(), 0, `${lost} scope loss cannot notify the parent of a save`);
    assert.equal(snapshotReads, 1, `${lost} scope loss defers final item readback until explicit recovery`);
    assert.equal(requests.filter(([method]) => method === "POST").length, 1, "the exact create was sent once");
    assert.equal(host.recoveryValues().length, 1, "the bounded digest marker survives the unknown response");

    host.closeScope({ ownerVerified: true, passportSaveAllowed: true });
    if (lost === "source") {
      host.selectReview({ source_ref: "gm-src-synthetic-next", sha256: "b".repeat(64) },
        { ...message, message_ref: "gm-msg-synthetic-next", subject: "[SYNTHETIC] Next review" });
      tree = host.render();
      assert.match(text(tree), /another exact source, message, or passage has an unknown outcome/i);
      assert.equal(nodes(tree, (node) => node.type === "button" && text(node).includes("Read exact Passport status")).length, 0,
        "the old source's status check is unavailable under the next message");
      assert.doesNotMatch(text(tree), /Passport save and fresh readback verified|Exact matching Passport item observed/);
      assert.equal(snapshotReads, 1, "switching source does not issue an automatic readback");
      host.selectReview(source, message);
    }
    tree = host.render();
    const recheck = nodes(tree, (node) => node.type === "button" && text(node).includes("Read exact Passport status"))[0];
    assert.ok(recheck, "only a read-only status check resolves the mounted unknown result");
    recheck.props.onClick();
    await flush();
    assert.match(text(host.render()), /Exact matching Passport item observed after an unknown save response/i);
    assert.equal(host.verifiedCalls(), 1);
    assert.equal(snapshotReads, 2);
    assert.equal(requests.filter(([method]) => method === "POST").length, 1, "recovery never sends a second create");
    assert.deepEqual(host.recoveryValues(), []);
    host.selectReview({ source_ref: "gm-src-synthetic-after-readback", sha256: "c".repeat(64) },
      { ...message, message_ref: "gm-msg-synthetic-after-readback", subject: "[SYNTHETIC] After readback" });
    tree = host.render();
    assert.doesNotMatch(text(tree), /Exact matching Passport item observed|pp-synthetic-late-/,
      "the prior exact receipt cannot appear beneath a newly selected message");
  }
  delete globalThis.__gmailPassportHookHost;
});

test("late lost-response readback cannot clear the recovery lock after exact source scope closes", async () => {
  let releaseReadback;
  let snapshotReads = 0;
  let posts = 0;
  const item = exactItem("pp-synthetic-late-recheck-scope");
  const fetcher = async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    if (path === "/api/v1/owner-session/status") return json({ verified: true });
    if (path === "/api/v1/passport/data/status") return json({
      configured: true, context_available: true,
      storage: { state: "synthetic-test-contract", locked: false, real_data_import_allowed: true },
    });
    if (path === "/api/v1/passport/context/items") {
      snapshotReads += 1;
      if (snapshotReads === 1) return json({ store_id: storeID, revision: 7, items: [] }, 200, { ETag: beforeETag });
      if (snapshotReads === 2) return new Promise((resolve) => { releaseReadback = resolve; });
      return json({ store_id: storeID, revision: 8, items: [item] }, 200, { ETag: `"passport-${storeID}-8"` });
    }
    if (method === "POST" && path === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}`) {
      posts += 1;
      throw new Error("synthetic create response lost after one protected commit");
    }
    throw new Error(`unexpected synthetic request ${method} ${path}`);
  };
  const host = createHost(fetcher);
  let tree = host.render();
  await host.runEffects();
  await until(() => text(host.render()).includes(sha256(message.body_text)));
  nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length },
  });
  tree = host.render();
  nodes(tree, (node) => node.type === "input")[0].props.onChange({ currentTarget: { value: "Synthetic rate note" } });
  nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0].props.onChange({
    currentTarget: { value: "Owner-authored synthetic passage review." },
  });
  nodes(host.render(), (node) => node.type === "form")[0].props.onSubmit({ preventDefault() {} });
  await until(() => text(host.render()).includes("Save outcome unknown"));
  tree = host.render();
  assert.match(text(tree), /Save outcome unknown/i);
  assert.equal(posts, 1);
  assert.equal(host.recoveryValues().length, 1);

  nodes(tree, (node) => node.type === "button" && text(node).includes("Read exact Passport status"))[0].props.onClick();
  await until(() => typeof releaseReadback === "function");
  host.closeScope({ ownerVerified: true, passportSaveAllowed: false });
  host.render();
  releaseReadback(json({ store_id: storeID, revision: 8, items: [item] }, 200, { ETag: `"passport-${storeID}-8"` }));
  await flush();
  tree = host.render();
  assert.match(text(tree), /Save outcome unknown/i, "the stale GET cannot resolve the mounted unknown outcome");
  assert.equal(host.recoveryValues().length, 1, "the exact digest marker must survive lost scope during readback");
  assert.equal(host.verifiedCalls(), 0);
  assert.equal(posts, 1, "readback and scope loss never repeat the create POST");
  assert.equal(nodes(tree, (node) => node.type === "button" && text(node).includes("Read exact Passport status"))[0].props.disabled, true);

  host.closeScope({ ownerVerified: true, passportSaveAllowed: true });
  tree = host.render();
  nodes(tree, (node) => node.type === "button" && text(node).includes("Read exact Passport status"))[0].props.onClick();
  await flush();
  assert.match(text(host.render()), /Exact matching Passport item observed after an unknown save response/i);
  assert.equal(snapshotReads, 3, "only a fresh owner-scoped GET resolves the original exact result");
  assert.equal(host.verifiedCalls(), 1);
  assert.equal(posts, 1);
  assert.deepEqual(host.recoveryValues(), []);
  delete globalThis.__gmailPassportHookHost;
});

test("late final Passport readback after source scope loss cannot publish a stale verified citation", async () => {
  let releaseReadback;
  let snapshotReads = 0;
  const requests = [];
  const item = exactItem("pp-synthetic-late-readback");
  const fetcher = async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    requests.push([method, path]);
    if (path === "/api/v1/owner-session/status") return json({ verified: true });
    if (path === "/api/v1/passport/data/status") return json({
      configured: true, context_available: true,
      storage: { state: "synthetic-test-contract", locked: false, real_data_import_allowed: true },
    });
    if (path === "/api/v1/passport/context/items") {
      snapshotReads += 1;
      if (snapshotReads === 1) return json({ store_id: storeID, revision: 7, items: [] }, 200, { ETag: beforeETag });
      if (snapshotReads === 2) return new Promise((resolve) => { releaseReadback = resolve; });
      return json({ store_id: storeID, revision: 8, items: [item] }, 200, { ETag: `"passport-${storeID}-8"` });
    }
    if (method === "POST" && path === `/api/v1/passport/context/gmail/${source.source_ref}/${message.message_ref}`) {
      return json({ item, store_id: storeID, revision: 8, readback_verified: true }, 201);
    }
    throw new Error(`unexpected synthetic request ${method} ${path}`);
  };
  const host = createHost(fetcher);
  let tree = host.render();
  await host.runEffects();
  await until(() => text(host.render()).includes(sha256(message.body_text)));
  nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0].props.onSelect({
    currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length },
  });
  tree = host.render();
  nodes(tree, (node) => node.type === "input")[0].props.onChange({ currentTarget: { value: "Synthetic rate note" } });
  nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0].props.onChange({
    currentTarget: { value: "Owner-authored synthetic passage review." },
  });
  tree = host.render();
  nodes(tree, (node) => node.type === "form")[0].props.onSubmit({ preventDefault() {} });
  await until(() => typeof releaseReadback === "function");
  host.closeScope({ ownerVerified: true, passportSaveAllowed: false });
  host.render();
  releaseReadback(json({ store_id: storeID, revision: 8, items: [item] }, 200, { ETag: `"passport-${storeID}-8"` }));
  await flush();
  assert.match(text(host.render()), /Save outcome unknown/i);
  assert.equal(host.verifiedCalls(), 0);
  assert.equal(snapshotReads, 2);
  assert.equal(requests.filter(([method]) => method === "POST").length, 1);
  assert.equal(host.recoveryValues().length, 1, "uncertain result retains only a bounded digest marker");
  delete globalThis.__gmailPassportHookHost;
});

test("mounted owner or store gate loss during exact snapshot read stops the Passport create before POST", async () => {
  for (const lost of ["owner", "store"]) {
    let releaseSnapshot;
    let reads = 0;
    let posts = 0;
    const requests = [];
    const fetcher = async (input, init = {}) => {
      const path = String(input);
      const method = init.method ?? "GET";
      requests.push([method, path, init.credentials, init.cache]);
      if (method === "GET" && path === "/api/v1/owner-session/status") return json({ verified: true });
      if (method === "GET" && path === "/api/v1/passport/data/status") return json({
        configured: true, context_available: true,
        storage: { state: "synthetic-test-contract", locked: false, real_data_import_allowed: true },
      });
      if (method === "GET" && path === "/api/v1/passport/context/items") {
        reads += 1;
        if (reads === 1) return new Promise((resolve) => { releaseSnapshot = resolve; });
        throw new Error("a second snapshot read is unexpected after the mounted gate closes");
      }
      if (method === "POST" && path.includes("/api/v1/passport/context/gmail/")) {
        posts += 1;
        return json({ error: "synthetic create must not be reached after gate loss" }, 409);
      }
      throw new Error(`unexpected synthetic request ${method} ${path}`);
    };
    const host = createHost(fetcher);
    let tree = host.render();
    await host.runEffects();
    await until(() => text(host.render()).includes(sha256(message.body_text)));
    const passage = nodes(tree, (node) => node.type === "textarea" && node.props.readOnly)[0];
    assert.ok(passage);
    passage.props.onSelect({ currentTarget: { selectionStart, selectionEnd: selectionStart + quote.length } });
    tree = host.render();
    const title = nodes(tree, (node) => node.type === "input")[0];
    const ownerWording = nodes(tree, (node) => node.type === "textarea" && !node.props.readOnly)[0];
    assert.ok(title && ownerWording);
    title.props.onChange({ currentTarget: { value: "Synthetic rate note" } });
    ownerWording.props.onChange({ currentTarget: { value: "Owner-authored synthetic passage review." } });
    tree = host.render();
    const form = nodes(tree, (node) => node.type === "form")[0];
    assert.ok(form);
    form.props.onSubmit({ preventDefault() {} });
    await until(() => typeof releaseSnapshot === "function");
    host.closeScope(lost === "owner"
      ? { ownerVerified: false, passportSaveAllowed: false }
      : { ownerVerified: true, passportSaveAllowed: false });
    tree = host.render();
    assert.match(text(tree), lost === "owner" ? /Verify the BHG owner session/ : /source review is no longer current/i);
    releaseSnapshot(json({ store_id: storeID, revision: 7, items: [] }, 200, { ETag: beforeETag }));
    await flush();
    assert.equal(posts, 0, `${lost} gate loss must stop the create before the same-origin POST`);
    assert.equal(host.verifiedCalls(), 0, `${lost} gate loss cannot present a verified save`);
    assert.deepEqual(host.recoveryValues(), [], `${lost} gate loss leaves no pending create marker because no POST began`);
    assert.doesNotMatch(text(host.render()), /Passport save and fresh readback verified/);
    assert.ok(requests.every(([method, path, credentials, cache]) =>
      method === "GET" && !path.includes("/gmail/account") && credentials === "same-origin" && cache === "no-store"));
  }
  delete globalThis.__gmailPassportHookHost;
});
