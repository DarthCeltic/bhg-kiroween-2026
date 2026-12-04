import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let panelModule;
let passageModule;
let gmailModule;

const virtualReactPlugin = {
  name: "passport-personal-panel-mount-test-runtime",
  enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0passport-personal-panel-test-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0passport-personal-panel-test-jsx";
    return null;
  },
  load(id) {
    if (id === "\0passport-personal-panel-test-react") {
      return [
        "const host = () => globalThis.__passportPersonalPanelHookHost;",
        "export function useState(initial) { return host().useState(initial); }",
        "export function useRef(initial) { return host().useRef(initial); }",
        "export function useCallback(callback, dependencies) { return host().useCallback(callback, dependencies); }",
        "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
        "export function useMemo(factory, dependencies) { return host().useMemo(factory, dependencies); }",
        "export function useSyncExternalStore(subscribe, getSnapshot) { return getSnapshot(); }",
        "export function lazy() { return function SyntheticLazyComponent() { return null; }; }",
        "export function Suspense({ children }) { return children ?? null; }",
      ].join("\n");
    }
    if (id === "\0passport-personal-panel-test-jsx") {
      return [
        "export const Fragment = Symbol.for(\"react.fragment\");",
        "const element = (type, props, key) => ({ type, props: props || {}, key });",
        "export const jsx = element;",
        "export const jsxs = element;",
        "export const jsxDEV = element;",
      ].join("\n");
    }
    return null;
  },
};

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    ssr: { noExternal: true },
    server: { middlewareMode: true, ws: false },
    plugins: [virtualReactPlugin],
  });
  panelModule = await vite.ssrLoadModule("/src/components/PassportPersonalDataPanel.tsx");
  passageModule = await vite.ssrLoadModule("/src/components/GmailPassportPassageReview.tsx");
  gmailModule = await vite.ssrLoadModule("/src/components/GmailSourceReviewPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const storeID = "passport-synthetic-remount-store-07";
const revision = 14;
const itemID = "ctx-synthetic-persisted-07";
const title = "Persisted synthetic service term";
const body = "The API-returned item is the sole source of this displayed wording.";
const sourceRef = "synth-source-persisted-07";
const messageRef = "synth-message-persisted-07";
const startByte = 11;
const endByte = 39;
const sha256 = (value) => createHash("sha256").update(value, "utf8").digest("hex");
const sourceSHA256 = sha256("[SYNTHETIC] persisted source object");
const messageSHA256 = sha256("[SYNTHETIC] persisted message object");
const quoteSHA256 = sha256("[SYNTHETIC] exact persisted passage");
const savedItem = {
  id: itemID,
  kind: "note",
  versions: [{
    number: 1,
    title,
    body,
    saved_at: "2026-11-06T12:30:00Z",
    provenance: {
      source_id: sourceRef,
      source_kind: "synthetic",
      source_ref: sourceRef,
      source_sha256: sourceSHA256,
      message_ref: messageRef,
      message_sha256: messageSHA256,
      start_byte: startByte,
      end_byte: endByte,
      quote_sha256: quoteSHA256,
      capture_mode: "owner_selected",
      review_state: "owner_reviewed",
    },
  }],
};

function jsonResponse(value, status = 200, headers = {}) {
  return new Response(JSON.stringify(value), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  });
}

function snapshot(items) {
  return { store_id: storeID, revision, items };
}

function etag() {
  return "\"" + storeID + "-r" + revision + "\"";
}

function sameDependencies(left, right) {
  return Array.isArray(left) && Array.isArray(right) && left.length === right.length &&
    left.every((value, index) => Object.is(value, right[index]));
}

function createHookHost(renderComponent = () => panelModule.PassportPersonalDataPanel({ onOpenGmail() {} })) {
  const slots = [];
  const cleanupBySlot = new Map();
  let cursor = 0;
  let pendingEffects = [];
  let unmounted = false;
  let setterCallsAfterUnmount = 0;

  const host = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { kind: "state", value: typeof initial === "function" ? initial() : initial };
      const slot = slots[index];
      assert.equal(slot.kind, "state", "hook " + index + " remains a state slot");
      return [slot.value, (next) => {
        if (unmounted) {
          setterCallsAfterUnmount += 1;
          return;
        }
        slot.value = typeof next === "function" ? next(slot.value) : next;
      }];
    },
    useRef(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { kind: "ref", value: { current: initial } };
      assert.equal(slots[index].kind, "ref", "hook " + index + " remains a ref slot");
      return slots[index].value;
    },
    useMemo(factory, dependencies) {
      const index = cursor++;
      const slot = slots[index];
      if (!slot || slot.kind !== "memo" || !sameDependencies(slot.dependencies, dependencies)) {
        slots[index] = { kind: "memo", dependencies, value: factory() };
      }
      return slots[index].value;
    },
    useCallback(callback, dependencies) {
      return host.useMemo(() => callback, dependencies);
    },
    useEffect(effect, dependencies) {
      const index = cursor++;
      const slot = slots[index];
      if (!slot || slot.kind !== "effect" || !sameDependencies(slot.dependencies, dependencies)) {
        const previousCleanup = cleanupBySlot.get(index);
        if (previousCleanup) pendingEffects.push({ index, effect: () => { previousCleanup(); return effect(); } });
        else pendingEffects.push({ index, effect });
        slots[index] = { kind: "effect", dependencies };
      }
    },
    render() {
      cursor = 0;
      globalThis.__passportPersonalPanelHookHost = host;
      return renderComponent();
    },
    async runEffects() {
      const effects = pendingEffects;
      pendingEffects = [];
      for (const { index, effect } of effects) {
        const cleanup = effect();
        if (typeof cleanup === "function") cleanupBySlot.set(index, cleanup);
        else cleanupBySlot.delete(index);
      }
      await flushAsyncWork();
    },
    unmount() {
      unmounted = true;
      for (const cleanup of [...cleanupBySlot.values()].reverse()) cleanup();
      cleanupBySlot.clear();
    },
    get setterCallsAfterUnmount() {
      return setterCallsAfterUnmount;
    },
  };
  return host;
}

async function flushAsyncWork() {
  for (let turn = 0; turn < 10; turn += 1) await new Promise((resolve) => setImmediate(resolve));
}

function resolveTree(node) {
  if (node == null || typeof node === "boolean" || typeof node === "string" || typeof node === "number") return node;
  if (Array.isArray(node)) return node.map(resolveTree);
  if (node.type === Symbol.for("react.fragment")) return resolveTree(node.props?.children);
  if (typeof node.type === "function") return resolveTree(node.type(node.props ?? {}));
  return { ...node, props: { ...node.props, children: resolveTree(node.props?.children) } };
}

function textContent(node) {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(textContent).join("");
  return textContent(node.props?.children);
}

function findNode(root, predicate) {
  if (root == null || typeof root !== "object") return null;
  if (Array.isArray(root)) {
    for (const child of root) {
      const found = findNode(child, predicate);
      if (found) return found;
    }
    return null;
  }
  if (predicate(root)) return root;
  return findNode(root.props?.children, predicate);
}

async function mountAndRead(host) {
  host.render();
  await host.runEffects();
  let tree = resolveTree(host.render());
  await host.runEffects();
  tree = resolveTree(host.render());
  return tree;
}

test("consumed Gmail model result stays visible as provenance while unqualified Passport save remains closed", async (t) => {
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    delete globalThis.__passportPersonalPanelHookHost;
  });

  const draft = {
    sourceRef: "synthetic-gmail-source-review-only",
    sourceSHA256: "a".repeat(64),
    sourceID: "bhg-gmail-review-transcript-v1:synthetic-gmail-source-review-only:" + "a".repeat(64),
    transcriptSHA256: "b".repeat(64),
    predicate: "monthly_amount",
    proposedValue: "$17 per month",
    quote: "[SYNTHETIC] Monthly service charge is $17.",
    startByte: 0,
    endByte: new TextEncoder().encode("[SYNTHETIC] Monthly service charge is $17.").byteLength,
    modelName: "synthetic-qwen-local",
    modelDigest: "c".repeat(64),
    modelQualificationStatus: "not_qualified",
    grantID: "synthetic-consumed-grant",
    grantPurpose: "propose_source_grounded_terms",
    grantDestination: "http://127.0.0.1:11434",
    grantExpiresAt: "2026-11-10T16:05:00Z",
    grantState: "consumed_for_review",
  };
  const requests = [];
  let closed = 0;
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      configured: true,
      context_available: false,
      restart_recovery: "not qualified",
      source_backups_managed: false,
      real_mailbox_connected: false,
      storage: {
        state: "unqualified",
        locked: false,
        real_data_import_allowed: false,
        reason: "Synthetic storage gate: real owner data remains disabled.",
      },
    });
    throw new Error("Unexpected read-only synthetic Passport request: " + method + " " + url);
  };
  Object.defineProperty(globalThis, "fetch", { configurable: true, writable: true, value: fetcher });

  const host = createHookHost(() => panelModule.PassportPersonalDataPanel({
    onOpenGmail() {},
    modelReviewDraft: draft,
    onModelReviewDraftConsumed() { closed += 1; },
  }));
  const tree = await mountAndRead(host);
  const rendered = textContent(tree);
  for (const exactValue of [
    draft.sourceRef, draft.sourceSHA256, draft.sourceID, draft.transcriptSHA256,
    draft.modelName, draft.modelDigest, draft.grantID, draft.grantPurpose,
    draft.grantDestination, draft.grantExpiresAt, draft.quote, draft.proposedValue,
  ]) assert.ok(rendered.includes(exactValue), "read-only Passport review shows exact provenance " + exactValue);
  assert.match(rendered, /Save is closed/);
  assert.match(rendered, /Synthetic storage gate: real owner data remains disabled/);
  assert.match(rendered, /oracle-adoption decision is still required/);
  assert.equal(findNode(tree, (node) => node.type === "form"), null, "the consumed result creates no editable or save form");
  assert.equal(findNode(tree, (node) => node.type === "button" && textContent(node).toLowerCase().includes("save")), null);
  assert.ok(requests.length >= 2);
  assert.ok(requests.every((request) => request.method === "GET"), "the locked result review sends reads only");
  const close = findNode(tree, (node) => node.type === "button" && textContent(node) === "Close review");
  assert.ok(close, "the owner can dismiss this provenance review");
  close.props.onClick();
  assert.equal(closed, 1);
  host.unmount();
});

test("Passport remount reads the exact persisted citation and clears it after corrupt API readback", async (t) => {
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    delete globalThis.__passportPersonalPanelHookHost;
  });

  const malformedItem = structuredClone(savedItem);
  malformedItem.versions[0].provenance.quote_sha256 = "corrupt-digest";
  const listReplies = [snapshot([savedItem]), snapshot([savedItem]), snapshot([malformedItem])];
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, init });
    if (url === "/api/v1/owner-session/status" && method === "GET") {
      return jsonResponse({ verified: true });
    }
    if (url === "/api/v1/passport/data/status" && method === "GET") {
      return jsonResponse({
        configured: true,
        context_available: true,
        restart_recovery: "synthetic API test fixture only",
        source_backups_managed: false,
        real_mailbox_connected: false,
        storage: {
          state: "synthetic-test-contract-only",
          locked: false,
          real_data_import_allowed: true,
          reason: "Synthetic fixture for the existing Passport API contract only.",
        },
      });
    }
    if (url === "/api/v1/passport/context/items" && method === "GET") {
      const result = listReplies.shift();
      assert.ok(result, "the test supplies an exact stored-list response for each UI read");
      return jsonResponse(result, 200, { ETag: etag() });
    }
    if (url === "/api/v1/gmail/sources?limit=100" && method === "GET") {
      return jsonResponse({ error: "Gmail source listing is unavailable in this synthetic fixture." }, 503);
    }
    throw new Error("Unexpected synthetic API request: " + method + " " + url);
  };
  Object.defineProperty(globalThis, "fetch", { configurable: true, writable: true, value: fetcher });

  // This is a synthetic API contract fixture; it does not claim a qualified store or real-data acceptance.
  const firstHost = createHookHost();
  const firstTree = await mountAndRead(firstHost);
  const firstText = textContent(firstTree);
  for (const exactValue of [title, body, sourceRef, messageRef, sourceSHA256, messageSHA256, quoteSHA256]) {
    assert.ok(firstText.includes(exactValue), "the initial owner-authorized Passport view shows exact API value " + exactValue);
  }
  assert.ok(firstText.includes(String(startByte)) && firstText.includes(String(endByte)),
    "the displayed citation retains the exact persisted passage byte endpoints");
  assert.ok(firstText.includes("owner reviewed"), "the persisted review state is visible");
  assert.ok(firstText.includes("synthetic API test fixture only"), "the UI labels the recovery value as fixture evidence");
  assert.ok(firstText.includes("durable restart recovery is not qualified"), "the UI does not claim qualified persistence");
  firstHost.unmount();

  const readbackStart = requests.length;
  const remountedHost = createHookHost();
  const remountedTree = await mountAndRead(remountedHost);
  const remountedText = textContent(remountedTree);
  for (const exactValue of [title, body, sourceRef, messageRef, sourceSHA256, messageSHA256, quoteSHA256]) {
    assert.ok(remountedText.includes(exactValue), "a fresh component mount renders exact persisted API value " + exactValue);
  }
  assert.ok(remountedText.includes(String(startByte)) && remountedText.includes(String(endByte)));
  const remountRequests = requests.slice(readbackStart);
  assert.ok(remountRequests.length >= 4, "fresh component mount rechecks owner, store status, item list, and source-list capability");
  assert.ok(remountRequests.every((request) => request.method === "GET"), "remount recovery performs reads only");
  assert.ok(remountRequests.every((request) => request.init.cache === "no-store" && request.init.credentials === "same-origin"));
  assert.ok(remountedText.includes("Saved to Passport"),
    "an unavailable Gmail source-list capability does not replace the Passport item view");
  assert.equal(remountedHost.setterCallsAfterUnmount, 0);

  const refreshButton = findNode(remountedTree, (node) => node.type === "button" && textContent(node).includes("Refresh"));
  assert.ok(refreshButton, "the mounted Passport list exposes its normal read-only refresh control");
  refreshButton.props.onClick();
  const checkingText = textContent(resolveTree(remountedHost.render()));
  assert.equal(checkingText.includes(sourceRef), false, "the prior citation is hidden while its fresh list read is pending");
  await flushAsyncWork();
  const blockedTree = resolveTree(remountedHost.render());
  const blockedText = textContent(blockedTree);
  for (const staleValue of [title, body, sourceRef, messageRef, sourceSHA256, messageSHA256, quoteSHA256]) {
    assert.equal(blockedText.includes(staleValue), false, "corrupt API readback clears stale value " + staleValue);
  }
  assert.ok(blockedText.includes("PRIVATE STORE UNAVAILABLE"));
  assert.ok(blockedText.includes("complete, valid protected Passport snapshot"));
  assert.equal(requests.filter((request) => request.method !== "GET").length, 0,
    "neither remount recovery nor corrupt readback sends a mutation");
  remountedHost.unmount();
  assert.equal(remountedHost.setterCallsAfterUnmount, 0);
});

test("rendered Passport correction clears owner-denied state and recovers cited history after a fresh mount", async (t) => {
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    delete globalThis.__passportPersonalPanelHookHost;
  });

  const correctedTitle = "Reviewed synthetic service term";
  const correctedBody = "The owner corrected this synthetic wording after reviewing the original citation.";
  let currentItem = structuredClone(savedItem);
  let currentRevision = revision;
  let ownerVerified = true;
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, init });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: ownerVerified });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      configured: true,
      context_available: true,
      restart_recovery: "synthetic API fixture only",
      source_backups_managed: false,
      real_mailbox_connected: false,
      storage: { state: "synthetic-test-contract-only", locked: false, real_data_import_allowed: true,
        reason: "Synthetic fixture for the Passport API contract only." },
    });
    if (url === "/api/v1/passport/context/items" && method === "GET") {
      return jsonResponse({ store_id: storeID, revision: currentRevision, items: [currentItem] }, 200,
        { ETag: `"${storeID}-r${currentRevision}"` });
    }
    if (url === "/api/v1/gmail/sources?limit=100" && method === "GET") return jsonResponse({ sources: [] });
    if (url === `/api/v1/passport/context/items/${itemID}` && method === "PUT") {
      assert.equal(new Headers(init.headers).get("If-Match"), `"${storeID}-r${currentRevision}"`);
      assert.deepEqual(JSON.parse(init.body), { title: correctedTitle, body: correctedBody });
      const previous = currentItem.versions.at(-1);
      currentItem = {
        ...currentItem,
        versions: [...currentItem.versions, {
          ...structuredClone(previous), number: previous.number + 1, title: correctedTitle, body: correctedBody,
          saved_at: "2026-11-08T12:31:00Z",
          provenance: { ...previous.provenance, review_state: "owner_corrected" },
        }],
      };
      currentRevision += 1;
      return jsonResponse({ item: currentItem, store_id: storeID, revision: currentRevision, readback_verified: true });
    }
    throw new Error(`Unexpected synthetic API request: ${method} ${url}`);
  };
  Object.defineProperty(globalThis, "fetch", { configurable: true, writable: true, value: fetcher });

  const firstHost = createHookHost();
  let tree = await mountAndRead(firstHost);
  const correctButton = findNode(tree, (node) => node.type === "button" && textContent(node) === "Correct");
  assert.ok(correctButton, "the saved item exposes the ordinary Passport correction control");
  correctButton.props.onClick();
  tree = resolveTree(firstHost.render());
  let form = findNode(tree, (node) => node.type === "form" && node.props.className === "bhg-passport-data__edit");
  assert.ok(form);
  const reviewText = textContent(form);
  for (const value of [itemID, storeID, title, body, sourceRef, messageRef, sourceSHA256, messageSHA256, quoteSHA256]) {
    assert.ok(reviewText.includes(value), `the correction review exposes the exact current value ${value}`);
  }
  assert.match(reviewText, /current version 1/);
  assert.match(reviewText, /revision 14/);
  const submit = () => findNode(form, (node) => node.type === "button" && node.props.type === "submit");
  assert.equal(submit().props.disabled, true);
  form.props.onSubmit({ preventDefault() {} });
  await flushAsyncWork();
  assert.equal(requests.filter((request) => request.method === "PUT").length, 0,
    "a programmatic submit without review cannot send a correction");

  findNode(form, (node) => node.type === "input" && node.props.id === `passport-edit-title-${itemID}`)
    .props.onChange({ target: { value: correctedTitle } });
  findNode(form, (node) => node.type === "textarea" && node.props.id === `passport-edit-body-${itemID}`)
    .props.onChange({ target: { value: correctedBody } });
  tree = resolveTree(firstHost.render());
  form = findNode(tree, (node) => node.type === "form" && node.props.className === "bhg-passport-data__edit");
  const confirmation = () => findNode(form, (node) => node.type === "input" && node.props.type === "checkbox");
  assert.equal(confirmation().props.checked, false);
  confirmation().props.onChange({ target: { checked: true } });
  tree = resolveTree(firstHost.render());
  form = findNode(tree, (node) => node.type === "form" && node.props.className === "bhg-passport-data__edit");
  assert.equal(confirmation().props.checked, true);
  findNode(form, (node) => node.type === "textarea" && node.props.id === `passport-edit-body-${itemID}`)
    .props.onChange({ target: { value: `${correctedBody} changed after review` } });
  tree = resolveTree(firstHost.render());
  form = findNode(tree, (node) => node.type === "form" && node.props.className === "bhg-passport-data__edit");
  assert.equal(confirmation().props.checked, false, "changing the proposed wording invalidates confirmation");
  assert.equal(submit().props.disabled, true);
  form.props.onSubmit({ preventDefault() {} });
  await flushAsyncWork();
  assert.equal(requests.filter((request) => request.method === "PUT").length, 0);
  findNode(form, (node) => node.type === "textarea" && node.props.id === `passport-edit-body-${itemID}`)
    .props.onChange({ target: { value: correctedBody } });
  tree = resolveTree(firstHost.render());
  form = findNode(tree, (node) => node.type === "form" && node.props.className === "bhg-passport-data__edit");
  confirmation().props.onChange({ target: { checked: true } });
  tree = resolveTree(firstHost.render());
  form = findNode(tree, (node) => node.type === "form" && node.props.className === "bhg-passport-data__edit");
  assert.equal(submit().props.disabled, false);
  form.props.onSubmit({ preventDefault() {} });
  await flushAsyncWork();
  tree = resolveTree(firstHost.render());
  const afterCorrection = textContent(tree);
  assert.equal(requests.filter((request) => request.method === "PUT").length, 1);
  assert.match(afterCorrection, /Correction saved as a new version/);
  assert.ok(afterCorrection.includes(correctedBody));
  assert.match(afterCorrection, /Earlier versions \(1\)/);
  assert.ok(afterCorrection.includes(body), "the original wording remains in rendered history");
  ownerVerified = false;
  const deniedStart = requests.length;
  const refreshButton = findNode(tree, (node) => node.type === "button" && textContent(node) === "Refresh");
  assert.ok(refreshButton);
  refreshButton.props.onClick();
  const checkingText = textContent(resolveTree(firstHost.render()));
  assert.doesNotMatch(checkingText, /Correction saved as a new version|Earlier versions \(1\)/);
  await flushAsyncWork();
  tree = resolveTree(firstHost.render());
  const deniedText = textContent(tree);
  assert.match(deniedText, /OWNER VERIFICATION REQUIRED/);
  for (const value of [correctedTitle, correctedBody, title, body, sourceRef, messageRef, sourceSHA256, messageSHA256, quoteSHA256]) {
    assert.equal(deniedText.includes(value), false, `owner-denied refresh clears protected value ${value}`);
  }
  assert.doesNotMatch(deniedText, /Correction saved as a new version|Earlier versions \(1\)|Saved to Passport/);
  assert.deepEqual(requests.slice(deniedStart).map((request) => [request.url, request.method]),
    [["/api/v1/owner-session/status", "GET"]], "denied owner stops before protected list reads");
  assert.equal(requests.filter((request) => request.method === "PUT").length, 1);
  firstHost.unmount();

  ownerVerified = true;
  const remountStart = requests.length;
  const freshHost = createHookHost();
  tree = await mountAndRead(freshHost);
  const freshText = textContent(tree);
  for (const value of [correctedTitle, correctedBody, title, body, sourceRef, messageRef, sourceSHA256, messageSHA256, quoteSHA256]) {
    assert.ok(freshText.includes(value), `a fresh owner read renders retained correction history and citation ${value}`);
  }
  assert.match(freshText, /Version 2/);
  assert.match(freshText, /Earlier versions \(1\)/);
  assert.ok(requests.slice(remountStart).every((request) => request.method === "GET" &&
    request.init.cache === "no-store" && request.init.credentials === "same-origin"),
    "a fresh Passport mount recovers the corrected history by owner-scoped GET only");
  assert.equal(requests.filter((request) => request.method === "PUT").length, 1);
  assert.match(freshText, /durable restart recovery is not qualified/);
  freshHost.unmount();
});

test("item-forget consent does not carry across a fresh owner revision or a queued stale click", async (t) => {
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    delete globalThis.__passportPersonalPanelHookHost;
  });
  let currentItem = structuredClone(savedItem);
  let currentRevision = revision;
  const requests = [];
  Object.defineProperty(globalThis, "fetch", { configurable: true, writable: true, value: async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      configured: true, context_available: true, restart_recovery: "synthetic API fixture only",
      source_backups_managed: false, real_mailbox_connected: false,
      storage: { state: "synthetic-test-contract-only", locked: false, real_data_import_allowed: true,
        reason: "Synthetic fixture for the Passport API contract only." },
    });
    if (url === "/api/v1/passport/context/items" && method === "GET") return jsonResponse({
      store_id: storeID, revision: currentRevision, items: [currentItem],
    }, 200, { ETag: `"${storeID}-r${currentRevision}"` });
    if (url === "/api/v1/gmail/sources?limit=100" && method === "GET") return jsonResponse({ sources: [] });
    if (method === "POST" && url.endsWith("/forget")) return jsonResponse({ error: "stale review" }, 409);
    throw new Error(`Unexpected synthetic API request: ${method} ${url}`);
  } });

  const host = createHookHost();
  t.after(() => host.unmount());
  let tree = await mountAndRead(host);
  const forgetButton = findNode(tree, (node) => node.type === "button" && textContent(node) === "Forget");
  assert.ok(forgetButton);
  forgetButton.props.onClick();
  tree = resolveTree(host.render());
  const oldReview = findNode(tree, (node) => node.props?.role === "group" && node.props?.["aria-label"] === `Forget ${title}`);
  assert.ok(oldReview);
  assert.match(textContent(oldReview), /version 1.*revision 14/s);
  const oldConfirm = findNode(oldReview, (node) => node.type === "button" && textContent(node) === "Confirm forget");
  assert.ok(oldConfirm);

  const previousVersion = currentItem.versions[0];
  currentRevision += 1;
  currentItem = { ...currentItem, versions: [...currentItem.versions, {
    ...structuredClone(previousVersion), number: 2, title: "Updated synthetic service term",
    body: "New owner-reviewed synthetic wording after the original forget review.",
    saved_at: "2026-11-08T13:00:00Z", provenance: { ...previousVersion.provenance, review_state: "owner_corrected" },
  }] };
  const refresh = findNode(tree, (node) => node.type === "button" && textContent(node) === "Refresh");
  assert.ok(refresh);
  refresh.props.onClick();
  await flushAsyncWork();
  tree = resolveTree(host.render());
  assert.match(textContent(tree), /Updated synthetic service term/);
  assert.equal(findNode(tree, (node) => node.props?.role === "group" &&
    String(node.props?.["aria-label"] ?? "").startsWith("Forget ")), null,
  "a new item version needs a new explicit Forget selection");
  oldConfirm.props.onClick();
  await flushAsyncWork();
  assert.equal(requests.filter((request) => request.method === "POST").length, 0,
    "a captured pre-refresh confirmation cannot submit a stale delete");

  const freshForget = findNode(tree, (node) => node.type === "button" && textContent(node) === "Forget");
  assert.ok(freshForget);
  freshForget.props.onClick();
  tree = resolveTree(host.render());
  const freshReview = findNode(tree, (node) => node.props?.role === "group" &&
    node.props?.["aria-label"] === "Forget Updated synthetic service term");
  assert.ok(freshReview);
  assert.match(textContent(freshReview), /version 2.*revision 15/s);
  assert.equal(requests.filter((request) => request.method !== "GET").length, 0);
});

test("lost item-forget response locks stale controls until a fresh owner read, without a second POST", async (t) => {
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    delete globalThis.__passportPersonalPanelHookHost;
  });
  const sibling = structuredClone(savedItem);
  sibling.id = "ctx-synthetic-independent-sibling-08";
  sibling.versions[0].title = "Independent synthetic sibling";
  sibling.versions[0].body = "The owner can reopen this independently cited sibling.";
  sibling.versions[0].provenance = {
    ...sibling.versions[0].provenance,
    source_id: "synth-sibling-source-08", source_ref: "synth-sibling-source-08",
    source_sha256: sha256("[SYNTHETIC] sibling source"),
    message_ref: "synth-sibling-message-08", message_sha256: sha256("[SYNTHETIC] sibling message"),
    quote_sha256: sha256("[SYNTHETIC] sibling quote"),
  };
  let items = [structuredClone(savedItem), sibling];
  let currentRevision = revision;
  let readbackUnavailable = false;
  const requests = [];
  Object.defineProperty(globalThis, "fetch", { configurable: true, writable: true, value: async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      configured: true, context_available: true, restart_recovery: "synthetic API fixture only",
      source_backups_managed: false, real_mailbox_connected: false,
      storage: { state: "synthetic-test-contract-only", locked: false, real_data_import_allowed: true,
        reason: "Synthetic fixture for the Passport API contract only." },
    });
    if (url === "/api/v1/passport/context/items" && method === "GET") return readbackUnavailable
      ? jsonResponse({ error: "synthetic readback unavailable" }, 503)
      : jsonResponse({ store_id: storeID, revision: currentRevision, items }, 200,
        { ETag: `"${storeID}-r${currentRevision}"` });
    if (url === "/api/v1/gmail/sources?limit=100" && method === "GET") return jsonResponse({ sources: [] });
    if (url === `/api/v1/passport/context/items/${itemID}/forget` && method === "POST") {
      items = [sibling];
      currentRevision += 1;
      readbackUnavailable = true;
      throw new TypeError("synthetic response lost after active-store removal");
    }
    throw new Error(`Unexpected synthetic API request: ${method} ${url}`);
  } });

  const host = createHookHost();
  t.after(() => host.unmount());
  let tree = await mountAndRead(host);
  const forget = findNode(tree, (node) => node.type === "button" && textContent(node) === "Forget");
  assert.ok(forget);
  forget.props.onClick();
  tree = resolveTree(host.render());
  const staleConfirm = findNode(tree, (node) => node.type === "button" && textContent(node) === "Confirm forget");
  assert.ok(staleConfirm);
  staleConfirm.props.onClick();
  await flushAsyncWork();
  tree = resolveTree(host.render());
  const unknownText = textContent(tree);
  assert.match(unknownText, /ITEM READBACK REQUIRED/);
  assert.match(unknownText, /Current item state is unconfirmed/);
  assert.match(unknownText, /outcome is unknown; no retry was sent/);
  assert.doesNotMatch(unknownText, /Persisted synthetic service term|Confirm forget|Independent synthetic sibling/,
    "an unavailable readback must not present the old item or sibling as current");
  assert.equal(requests.filter((request) => request.method === "POST").length, 1);
  staleConfirm.props.onClick();
  await flushAsyncWork();
  assert.equal(requests.filter((request) => request.method === "POST").length, 1,
    "the captured old confirmation cannot replay an uncertain deletion");

  readbackUnavailable = false;
  const checkAgain = findNode(tree, (node) => node.type === "button" && textContent(node) === "Check again");
  assert.ok(checkAgain);
  const recoveryStart = requests.length;
  checkAgain.props.onClick();
  await flushAsyncWork();
  tree = resolveTree(host.render());
  assert.match(textContent(tree), /Independent synthetic sibling/);
  assert.match(textContent(tree), /synth-sibling-source-08/);
  assert.doesNotMatch(textContent(tree), /Persisted synthetic service term|ctx-synthetic-persisted-07/);
  assert.ok(requests.slice(recoveryStart).every((request) => request.method === "GET"));
  assert.equal(requests.filter((request) => request.method === "POST").length, 1);
});

test("mounted uncertain source forget resumes after a fresh owner read without a second write", async (t) => {
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    delete globalThis.__passportPersonalPanelHookHost;
  });
  const target = structuredClone(savedItem);
  target.versions[0].provenance.source_kind = "gmail";
  const sibling = structuredClone(savedItem);
  sibling.id = "ctx-synthetic-sibling-08";
  sibling.versions[0].title = "Independent synthetic sibling";
  sibling.versions[0].body = "The cited sibling remains after exact source removal.";
  sibling.versions[0].provenance = {
    ...sibling.versions[0].provenance,
    source_kind: "gmail", source_id: "synth-source-sibling-08", source_ref: "synth-source-sibling-08",
    source_sha256: sha256("[SYNTHETIC] separate sibling source"),
    message_ref: "synth-message-sibling-08",
    message_sha256: sha256("[SYNTHETIC] separate sibling message"),
  };
  const source = (ref, digest) => ({ source_ref: ref, sha256: digest,
    retrieved_at: "2026-11-08T12:00:00Z", message_count: 0, byte_length: 0 });
  const selectedSource = source(sourceRef, sourceSHA256);
  const siblingSource = source(sibling.versions[0].provenance.source_ref,
    sibling.versions[0].provenance.source_sha256);
  let currentItems = [target, sibling];
  let currentSources = [selectedSource, siblingSource];
  let currentRevision = revision;
  let ownerVerified = true;
  let sourceListUnavailable = false;
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: ownerVerified });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      configured: true, context_available: true, restart_recovery: "synthetic API fixture only",
      source_backups_managed: false, real_mailbox_connected: false,
      storage: { state: "synthetic-test-contract-only", locked: false, real_data_import_allowed: true,
        reason: "Synthetic fixture for the Passport API contract only." },
    });
    if (url === "/api/v1/passport/context/items" && method === "GET") return jsonResponse({
      store_id: storeID, revision: currentRevision, items: currentItems,
    }, 200, { ETag: `"passport-${storeID}-${currentRevision}"` });
    if (url === "/api/v1/gmail/sources?limit=100" && method === "GET") return sourceListUnavailable
      ? jsonResponse({ error: "synthetic source index temporarily unavailable" }, 503)
      : jsonResponse({ sources: currentSources, limit: 100 });
    if (url === `/api/v1/gmail/sources/${sourceRef}` && method === "GET") return jsonResponse({
      source: selectedSource, thread: { source_ref: sourceRef, sha256: sourceSHA256, messages: [] },
    });
    if (url === `/api/v1/gmail/sources/${siblingSource.source_ref}` && method === "GET") return jsonResponse({
      source: siblingSource, thread: { source_ref: siblingSource.source_ref, sha256: siblingSource.sha256, messages: [] },
    });
    if (url === `/api/v1/passport/gmail-sources/${sourceRef}/forget-preview` && method === "GET") return jsonResponse({
      source_ref: sourceRef, source_sha256: sourceSHA256, retrieved_at: selectedSource.retrieved_at,
      message_count: 0, derived_context: [{ item_id: target.id, title, body, version_count: 1 }],
      blocking_context_item_ids: [], safe_to_forget: true, provider_message_deleted: false,
      backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased",
    }, 200, { ETag: `"passport-${storeID}-${currentRevision}"` });
    if (url === `/api/v1/passport/gmail-sources/${sourceRef}/forget` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), `"passport-${storeID}-${revision}"`);
      assert.deepEqual(JSON.parse(init.body), {
        source_sha256: sourceSHA256, expected_context_item_ids: [target.id], confirm_exact_deletion: true,
      });
      currentRevision += 1;
      currentItems = [sibling];
      currentSources = [siblingSource];
      sourceListUnavailable = true;
      throw new TypeError("synthetic source-forget POST response was lost");
    }
    throw new Error(`Unexpected synthetic API request: ${method} ${url}`);
  };
  Object.defineProperty(globalThis, "fetch", { configurable: true, writable: true, value: fetcher });

  const host = createHookHost();
  t.after(() => host.unmount());
  let tree = await mountAndRead(host);
  assert.match(textContent(tree), /Persisted synthetic service term/);
  assert.match(textContent(tree), new RegExp(sourceRef));
  const click = async (label, settled) => {
    const control = findNode(tree, (node) => node.type === "button" && textContent(node) === label);
    assert.ok(control && !control.props.disabled, `${label} is available`);
    control.props.onClick();
    for (let attempt = 0; attempt < 50; attempt += 1) {
      await flushAsyncWork();
      tree = resolveTree(host.render());
      if (settled.test(textContent(tree))) return textContent(tree);
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
    return textContent(tree);
  };
  assert.match(await click("Review source deletion", /Forget this Gmail source\?/), /Forget this Gmail source\?/);
  assert.match(await click("Confirm removal from BHG", /outcome is unknown|readback did not confirm/i), /Source removal needs readback/);
  assert.equal(requests.filter((request) => request.method === "POST").length, 1);
  assert.match(textContent(tree), /outcome is unknown|readback did not confirm/i);

  ownerVerified = false;
  let rendered = await click("Refresh", /OWNER VERIFICATION REQUIRED/);
  assert.match(rendered, /OWNER VERIFICATION REQUIRED/);
  assert.match(rendered, /exact source removal remains unresolved/i);
  for (const value of [sourceRef, sourceSHA256, target.id, title, body]) {
    assert.equal(rendered.includes(value), false, `owner-denied view hides ${value}`);
  }
  const deniedEnd = requests.length;
  ownerVerified = true;
  sourceListUnavailable = false;
  rendered = await click("Check owner again for source readback", /Recheck exact source removal/);
  assert.match(rendered, /Source removal needs readback/);
  assert.match(rendered, /Recheck exact source removal/);
  assert.ok(requests.slice(deniedEnd).every((request) => request.method === "GET"));

  rendered = await click("Recheck exact source removal", /fresh exact read shows source/);
  assert.match(rendered, /fresh exact read shows source/);
  assert.match(rendered, /1 sibling source\(s\) and 1 sibling context item\(s\) were preserved/);
  assert.match(rendered, /does not identify which operation removed them.*prove secure erasure/);
  assert.doesNotMatch(rendered, /Persisted synthetic service term|ctx-synthetic-persisted-07/);
  assert.equal(rendered.includes(sourceSHA256), false, "the removed source digest is absent from the current source view");
  for (const value of [sibling.id, sibling.versions[0].body, siblingSource.source_ref,
    sibling.versions[0].provenance.source_sha256]) assert.ok(rendered.includes(value));
  assert.equal(requests.filter((request) => request.method === "POST").length, 1,
    "fresh owner and exact source reconciliation remain GET-only after the lost response");
  host.unmount();
  assert.equal(host.setterCallsAfterUnmount, 0);
});

test("mounted selected Gmail passage becomes a cited Passport item that survives disconnect and scoped sibling-safe forget", async (t) => {
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    delete globalThis.__passportPersonalPanelHookHost;
  });
  const targetRef = "gm-source-mounted-passage-09";
  const messageRef = "gm-message-mounted-passage-09";
  const messageBody = "[SYNTHETIC] Keep the café rate at seventeen dollars per hour.";
  const quote = "café rate at seventeen dollars";
  const quoteStart = messageBody.indexOf(quote);
  const startByte = Buffer.byteLength(messageBody.slice(0, quoteStart), "utf8");
  const endByte = startByte + Buffer.byteLength(quote, "utf8");
  const sourceDigest = sha256(messageBody);
  const messageDigest = sha256(messageBody);
  const quoteDigest = sha256(quote);
  const ownerTitle = "Synthetic rate review";
  const ownerBody = "Keep the reviewed synthetic rate at seventeen dollars.";
  const target = { source_ref: targetRef, sha256: sourceDigest, retrieved_at: "2026-11-08T12:00:00Z", message_count: 1, byte_length: Buffer.byteLength(messageBody) };
  const sibling = { source_ref: sourceRef, sha256: sourceSHA256, retrieved_at: "2026-11-08T12:00:00Z", message_count: 0, byte_length: 0 };
  const selectedMessage = { message_ref: messageRef, from: "Synthetic sender <sender@example.test>", subject: "[SYNTHETIC] Rate note", date: "2026-11-08T12:00:00Z", body_text: messageBody };
  const detail = { source: target, thread: { source_ref: targetRef, sha256: sourceDigest, messages: [selectedMessage] } };
  const created = { id: "ctx-mounted-selected-passage-09", kind: "note", versions: [{
    number: 1, title: ownerTitle, body: ownerBody, saved_at: "2026-11-08T12:01:00Z",
    provenance: { source_id: targetRef, source_kind: "gmail", source_ref: targetRef,
      source_sha256: sourceDigest, message_ref: messageRef, message_sha256: messageDigest,
      start_byte: startByte, end_byte: endByte, quote_sha256: quoteDigest,
      capture_mode: "owner_selected", review_state: "owner_reviewed" },
  }] };
  const siblingItem = structuredClone(savedItem);
  siblingItem.versions[0].provenance.source_kind = "gmail";
  let connected = true;
  let targetPresent = true;
  let currentRevision = 7;
  let items = [siblingItem];
  let creates = 0;
  let forgets = 0;
  let disconnects = 0;
  const requests = [];
  const currentETag = () => `"passport-${storeID}-${currentRevision}"`;
  const sources = () => targetPresent ? [target, sibling] : [sibling];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method, init });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      configured: true, context_available: true, restart_recovery: "synthetic API fixture only",
      source_backups_managed: false, real_mailbox_connected: connected,
      storage: { state: "synthetic-test-contract-only", locked: false, real_data_import_allowed: true,
        reason: "Synthetic fixture for the Passport API contract only." },
    });
    if (url === "/api/v1/passport/context/items" && method === "GET") return jsonResponse({
      store_id: storeID, revision: currentRevision, items,
    }, 200, { ETag: currentETag() });
    if ((url === "/api/v1/gmail/sources?limit=100" || url === "/api/v1/gmail/sources?limit=20") && method === "GET") {
      return jsonResponse({ sources: sources(), limit: Number(new URL(url, "http://localhost").searchParams.get("limit")) });
    }
    if (url === `/api/v1/gmail/sources/${targetRef}` && method === "GET" && targetPresent) return jsonResponse(detail);
    if (url === `/api/v1/gmail/sources/${sourceRef}` && method === "GET") return jsonResponse({
      source: sibling, thread: { source_ref: sourceRef, sha256: sourceSHA256, messages: [] },
    });
    if (url === "/api/v1/gmail/account" && method === "GET") return jsonResponse(connected
      ? { connected: true, account: { email: "owner@example.test", scope: gmailModule.GMAIL_READONLY_SCOPE,
        permission: "connected", connected_at: "2026-11-08T11:00:00Z" } }
      : { connected: false });
    if (url === "/api/v1/gmail/account" && method === "DELETE") {
      disconnects += 1;
      connected = false;
      return jsonResponse({ disconnected: true, retained_source_count: 2,
        retained_source_count_capped: false, imported_sources_remain: true });
    }
    if (url === `/api/v1/passport/context/gmail/${targetRef}/${messageRef}` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), currentETag());
      assert.deepEqual(JSON.parse(init.body), { title: ownerTitle, body: ownerBody,
        start_byte: startByte, end_byte: endByte, quote, confirm_exact_passage: true });
      creates += 1;
      items = [siblingItem, created];
      currentRevision += 1;
      return jsonResponse({ item: created, store_id: storeID, revision: currentRevision, readback_verified: true }, 201);
    }
    if (url === `/api/v1/passport/gmail-sources/${targetRef}/forget-preview` && method === "GET") {
      return jsonResponse({ source_ref: targetRef, source_sha256: sourceDigest, retrieved_at: target.retrieved_at,
        message_count: 1, derived_context: [{ item_id: created.id, title: ownerTitle, body: ownerBody, version_count: 1 }],
        blocking_context_item_ids: [], safe_to_forget: true, provider_message_deleted: false,
        backup_claim: "not_managed_or_verified", erasure_claim: "not_securely_erased" }, 200, { ETag: currentETag() });
    }
    if (url === `/api/v1/passport/gmail-sources/${targetRef}/forget` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), currentETag());
      assert.deepEqual(JSON.parse(init.body), { source_sha256: sourceDigest,
        expected_context_item_ids: [created.id], confirm_exact_deletion: true });
      forgets += 1;
      targetPresent = false;
      items = [siblingItem];
      currentRevision += 1;
      throw new TypeError("synthetic source-forget response lost after exact active-store deletion");
    }
    throw new Error(`Unexpected synthetic Gmail/Passport journey request: ${method} ${url}`);
  };
  Object.defineProperty(globalThis, "fetch", { configurable: true, writable: true, value: fetcher });

  const gmail = new gmailModule.GmailSourceReviewSession(fetcher);
  assert.equal(await gmail.checkOwnerSession(), true);
  assert.equal(await gmail.readSource(targetRef), true);
  assert.equal(gmail.getSnapshot().sourceDetail.thread.messages[0].body_text, messageBody);
  const passageHost = createHookHost(() => passageModule.GmailPassportPassageReview({
    source: target, message: selectedMessage, ownerVerified: true,
    sourceReadAllowed: true, passportSaveAllowed: true, fetcher,
  }));
  t.after(() => passageHost.unmount());
  passageHost.render();
  await passageHost.runEffects();
  let passageTree = resolveTree(passageHost.render());
  const passage = findNode(passageTree, (node) => node.type === "textarea" && node.props.readOnly);
  assert.ok(passage && passage.props.value === messageBody);
  passage.props.onSelect({ currentTarget: { selectionStart: quoteStart, selectionEnd: quoteStart + quote.length } });
  passageTree = resolveTree(passageHost.render());
  assert.match(textContent(passageTree), new RegExp(quote));
  assert.match(textContent(passageTree), new RegExp(`SELECTED MESSAGE BYTES ${startByte}.?${endByte}`));
  findNode(passageTree, (node) => node.type === "input").props.onChange({ currentTarget: { value: ownerTitle } });
  findNode(passageTree, (node) => node.type === "textarea" && !node.props.readOnly).props.onChange({ currentTarget: { value: ownerBody } });
  passageTree = resolveTree(passageHost.render());
  findNode(passageTree, (node) => node.type === "form").props.onSubmit({ preventDefault() {} });
  for (let turn = 0; turn < 30; turn += 1) {
    await flushAsyncWork();
    passageTree = resolveTree(passageHost.render());
    if (/Passport save and fresh readback verified/.test(textContent(passageTree))) break;
  }
  assert.match(textContent(passageTree), /Passport save and fresh readback verified/);
  assert.match(textContent(passageTree), new RegExp(quoteDigest));
  assert.equal(creates, 1);
  passageHost.unmount();

  const passportHost = createHookHost();
  t.after(() => passportHost.unmount());
  let tree = await mountAndRead(passportHost);
  for (const value of [ownerTitle, ownerBody, targetRef, messageRef,
    sourceDigest, messageDigest, quoteDigest, String(startByte), String(endByte), title, body]) {
    assert.ok(textContent(tree).includes(value), `mounted Passport consumer shows exact saved value ${value}`);
  }
  assert.equal(findNode(tree, (node) => node.type === "textarea" && node.props.readOnly)?.props.value, messageBody,
    "the retained selected message remains visible beside its exact Passport citation");
  assert.match(textContent(tree), new RegExp(created.id), "selected-source context names the exact saved item");
  const savedView = findNode(tree, (node) => node.type === "article" && node.props.className === "bhg-passport-data__item" && textContent(node).includes(ownerTitle));
  assert.ok(savedView && textContent(savedView).includes("owner reviewed"), "the saved item has a rendered citation and owner review state");

  assert.equal(await gmail.disconnect(), true);
  assert.equal(gmail.getSnapshot().access, "disconnected");
  assert.equal(disconnects, 1);
  const refresh = findNode(tree, (node) => node.type === "button" && textContent(node) === "Refresh");
  refresh.props.onClick();
  await flushAsyncWork();
  tree = resolveTree(passportHost.render());
  assert.match(textContent(tree), /No Gmail account is connected/);
  assert.match(textContent(tree), /retained BHG source.*reviewable/i);
  assert.match(textContent(tree), new RegExp(quoteDigest));
  assert.match(textContent(tree), new RegExp(title));

  const click = async (label, settled) => {
    const control = findNode(tree, (node) => node.type === "button" && textContent(node) === label);
    assert.ok(control && !control.props.disabled, `${label} is available`);
    control.props.onClick();
    for (let turn = 0; turn < 30; turn += 1) {
      await flushAsyncWork();
      tree = resolveTree(passportHost.render());
      if (settled.test(textContent(tree))) return textContent(tree);
    }
    return textContent(tree);
  };
  assert.match(await click("Review source deletion", /Forget this Gmail source\?/), /Forget this Gmail source\?/);
  assert.match(textContent(tree), new RegExp(created.id));
  assert.match(textContent(tree), /1 sibling source\(s\) and 1 sibling context item\(s\)/);
  assert.match(await click("Confirm removal from BHG", /1 sibling source\(s\) and 1 sibling context item\(s\) were preserved/),
    /1 sibling source\(s\) and 1 sibling context item\(s\) were preserved/);
  assert.doesNotMatch(textContent(tree), new RegExp(created.id));
  assert.match(textContent(tree), new RegExp(savedItem.id));
  assert.equal(creates, 1);
  assert.equal(disconnects, 1);
  assert.equal(forgets, 1);
  assert.deepEqual(items, [siblingItem], "exact scoped deletion preserves the independent cited item");
  passportHost.unmount();

  const readbackStart = requests.length;
  const reopened = createHookHost();
  t.after(() => reopened.unmount());
  const reopenedTree = await mountAndRead(reopened);
  assert.match(textContent(reopenedTree), new RegExp(savedItem.id));
  assert.doesNotMatch(textContent(reopenedTree), new RegExp(created.id));
  assert.deepEqual(sources(), [sibling]);
  assert.ok(requests.slice(readbackStart).every(({ method }) => method === "GET"));
  assert.ok(requests.every(({ url, init }) => url.startsWith("/api/v1/") &&
    init.credentials === "same-origin" && init.cache === "no-store"), "only same-origin no-store BHG routes were used");
  assert.equal(requests.some(({ url }) => /\/send|\/modify|\/trash|\/messages\//u.test(url)), false,
    "no provider message read or write endpoint was reached");
  reopened.unmount();
});

test("fresh source-deletion readback never displays the removed source under a surviving sibling selection", async (t) => {
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    delete globalThis.__passportPersonalPanelHookHost;
  });
  const siblingRef = "synth-source-remount-sibling-10";
  const siblingDigest = sha256("[SYNTHETIC] surviving sibling source bytes");
  const targetSource = { source_ref: sourceRef, sha256: sourceSHA256,
    retrieved_at: "2026-11-08T12:00:00Z", message_count: 1, byte_length: 48 };
  const siblingSource = { ...targetSource, source_ref: siblingRef, sha256: siblingDigest };
  const removedMessage = { message_ref: messageRef, from: "Synthetic A <a@example.test>",
    subject: "SYNTHETIC_REMOVED_MESSAGE", date: targetSource.retrieved_at,
    body_text: "SYNTHETIC_REMOVED_SOURCE_TEXT_MUST_NOT_RENDER" };
  const siblingMessage = { ...removedMessage, message_ref: "synth-message-remount-sibling-10",
    subject: "SYNTHETIC_SIBLING_MESSAGE", body_text: "SYNTHETIC_SURVIVING_SIBLING_TEXT" };
  const siblingItem = structuredClone(savedItem);
  siblingItem.id = "ctx-synthetic-remount-sibling-10";
  siblingItem.versions[0].title = "SYNTHETIC_SURVIVING_CITED_SIBLING";
  siblingItem.versions[0].provenance = { ...siblingItem.versions[0].provenance,
    source_id: siblingRef, source_kind: "gmail", source_ref: siblingRef, source_sha256: siblingDigest,
    message_ref: siblingMessage.message_ref, message_sha256: sha256(siblingMessage.body_text),
    start_byte: 0, end_byte: Buffer.byteLength(siblingMessage.body_text),
    quote_sha256: sha256(siblingMessage.body_text) };
  let currentSources = [targetSource, siblingSource];
  let currentItems = [savedItem, siblingItem];
  let currentRevision = revision;
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    assert.equal(method, "GET", "this readback must not create or forget another source");
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse({
      configured: true, context_available: true, restart_recovery: "synthetic service fixture only",
      source_backups_managed: false, real_mailbox_connected: false,
      storage: { state: "synthetic-test-contract-only", locked: false, real_data_import_allowed: true,
        reason: "Synthetic fixture for the service-backed Passport API only." },
    });
    if (url === "/api/v1/passport/context/items") return jsonResponse({
      store_id: storeID, revision: currentRevision, items: currentItems,
    }, 200, { ETag: `"passport-${storeID}-${currentRevision}"` });
    if (url === "/api/v1/gmail/sources?limit=100")
      return jsonResponse({ sources: currentSources, limit: 100 });
    if (url === `/api/v1/gmail/sources/${sourceRef}` && currentSources.includes(targetSource))
      return jsonResponse({ source: targetSource, thread: { source_ref: sourceRef,
        sha256: sourceSHA256, messages: [removedMessage] } });
    if (url === `/api/v1/gmail/sources/${siblingRef}`)
      return jsonResponse({ source: siblingSource, thread: { source_ref: siblingRef,
        sha256: siblingDigest, messages: [siblingMessage] } });
    return jsonResponse({ error: "source absent from active store" }, 404);
  };
  Object.defineProperty(globalThis, "fetch", { configurable: true, writable: true, value: fetcher });
  const host = createHookHost();
  t.after(() => host.unmount());
  let tree = await mountAndRead(host);
  assert.equal(findNode(tree, (node) => node.type === "textarea" && node.props.readOnly)?.props.value,
    removedMessage.body_text);

  currentSources = [siblingSource];
  currentItems = [siblingItem];
  currentRevision += 1;
  const refresh = findNode(tree, (node) => node.type === "button" && textContent(node) === "Refresh");
  assert.ok(refresh && !refresh.props.disabled);
  refresh.props.onClick();
  await flushAsyncWork();
  tree = resolveTree(host.render()); // Readback committed; the source-detail effect has not run yet.
  assert.match(textContent(tree), /SYNTHETIC_SURVIVING_CITED_SIBLING/);
  assert.match(textContent(tree), new RegExp(siblingDigest));
  assert.doesNotMatch(textContent(tree), /SYNTHETIC_REMOVED_MESSAGE|Persisted synthetic service term/);
  assert.equal(findNode(tree, (node) => node.type === "textarea" && node.props.readOnly)?.props.value,
    undefined, "the removed source text is hidden in the first sibling frame");
  assert.match(textContent(tree), /SERVICE-BACKED PASSPORT CANDIDATE/);

  await host.runEffects();
  tree = resolveTree(host.render());
  assert.equal(findNode(tree, (node) => node.type === "textarea" && node.props.readOnly)?.props.value,
    siblingMessage.body_text);
  assert.doesNotMatch(textContent(tree), /SYNTHETIC_REMOVED_MESSAGE/);
  assert.ok(requests.every(({ method }) => method === "GET"));
});

test("late post-save Passport readback cannot replace a fresh different-owner citation", async (t) => {
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    delete globalThis.__passportPersonalPanelHookHost;
  });
  const firstSource = { source_ref: sourceRef, sha256: sourceSHA256,
    retrieved_at: "2026-11-08T12:00:00Z", message_count: 1, byte_length: 42 };
  const secondRef = "synth-source-other-owner-11";
  const secondDigest = sha256("[SYNTHETIC] other owner source");
  const secondSource = { ...firstSource, source_ref: secondRef, sha256: secondDigest };
  const secondItem = structuredClone(savedItem);
  secondItem.id = "ctx-synthetic-other-owner-11";
  secondItem.versions[0].title = "Other owner reviewed citation";
  secondItem.versions[0].body = "Other owner's synthetic reviewed wording.";
  secondItem.versions[0].provenance = { ...secondItem.versions[0].provenance,
    source_id: secondRef, source_ref: secondRef, source_sha256: secondDigest };
  let owner = "first";
  let itemReads = 0;
  let releaseOldReadback;
  const oldReadback = new Promise((resolve) => { releaseOldReadback = resolve; });
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    assert.equal(method, "GET", "owner recovery does not repeat a Passport save");
    if (url === "/api/v1/owner-session/status") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status") return jsonResponse({
      configured: true, context_available: true, restart_recovery: "synthetic API fixture only",
      source_backups_managed: false, real_mailbox_connected: false,
      storage: { state: "synthetic-test-contract-only", locked: false, real_data_import_allowed: true,
        reason: "Synthetic fixture for owner-scoped Passport readback only." },
    });
    if (url === "/api/v1/passport/context/items") {
      itemReads += 1;
      if (itemReads === 2) return oldReadback;
      const isFirst = owner === "first";
      return jsonResponse({ store_id: isFirst ? storeID : "passport-synthetic-other-owner-store-11",
        revision: isFirst ? revision : revision + 1, items: isFirst ? [savedItem] : [secondItem] },
      200, { ETag: isFirst ? etag() : '"passport-passport-synthetic-other-owner-store-11-15"' });
    }
    if (url === "/api/v1/gmail/sources?limit=100") return jsonResponse({
      sources: [owner === "first" ? firstSource : secondSource], limit: 100,
    });
    if (url === `/api/v1/gmail/sources/${sourceRef}`) return jsonResponse({
      source: firstSource, thread: { source_ref: sourceRef, sha256: sourceSHA256,
        messages: [{ message_ref: messageRef, from: "Synthetic sender <sender@example.test>",
          subject: "[SYNTHETIC] First owner source", date: firstSource.retrieved_at,
          body_text: "[SYNTHETIC] first owner retained source text" }] },
    });
    if (url === `/api/v1/gmail/sources/${secondRef}`) return jsonResponse({
      source: secondSource, thread: { source_ref: secondRef, sha256: secondDigest, messages: [] },
    });
    throw new Error(`Unexpected synthetic Passport request: ${method} ${url}`);
  };
  Object.defineProperty(globalThis, "fetch", { configurable: true, writable: true, value: fetcher });

  const host = createHookHost();
  t.after(() => host.unmount());
  let tree = await mountAndRead(host);
  assert.match(textContent(tree), /Persisted synthetic service term/);
  const saveConsumer = findNode(host.render(), (node) => node.type === panelModule.PassportOwnerSelectedGmailSave);
  assert.ok(saveConsumer, "the selected source exposes the normal post-save readback consumer");
  saveConsumer.props.onSaveVerified({});
  await flushAsyncWork();
  assert.equal(itemReads, 2, "post-save item GET is held as an uncertain old-owner response");

  owner = "second";
  const refresh = findNode(tree, (node) => node.type === "button" && textContent(node) === "Refresh");
  assert.ok(refresh);
  refresh.props.onClick();
  await flushAsyncWork();
  tree = resolveTree(host.render());
  assert.match(textContent(tree), /Other owner reviewed citation/);
  assert.match(textContent(tree), new RegExp(secondDigest));
  assert.doesNotMatch(textContent(tree), /Persisted synthetic service term/);

  releaseOldReadback(jsonResponse({ store_id: storeID, revision, items: [savedItem] },
    200, { ETag: etag() }));
  await flushAsyncWork();
  tree = resolveTree(host.render());
  assert.match(textContent(tree), /Other owner reviewed citation/);
  assert.match(textContent(tree), new RegExp(secondDigest));
  assert.doesNotMatch(textContent(tree), /Persisted synthetic service term|The API-returned item is the sole source/,
    "a late old-owner readback never replaces current owner content or citation");
  assert.ok(requests.every(({ method }) => method === "GET"));
});

test("late exact-item forget readback cannot replace a fresh different-owner sibling", async (t) => {
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    delete globalThis.__passportPersonalPanelHookHost;
  });
  const firstSibling = structuredClone(savedItem);
  firstSibling.id = "ctx-synthetic-first-owner-sibling-12";
  firstSibling.versions[0].title = "First owner sibling citation";
  const secondItem = structuredClone(savedItem);
  secondItem.id = "ctx-synthetic-second-owner-sibling-12";
  secondItem.versions[0].title = "Second owner sibling citation";
  secondItem.versions[0].body = "Only the second owner's synthetic item belongs in this fresh view.";
  secondItem.versions[0].provenance = { ...secondItem.versions[0].provenance,
    source_id: "synth-second-owner-source-12", source_ref: "synth-second-owner-source-12",
    source_sha256: sha256("[SYNTHETIC] second owner source") };
  const secondStoreID = "passport-synthetic-second-owner-store-12";
  let owner = "first";
  let itemReads = 0;
  let releaseOldReadback;
  const oldReadback = new Promise((resolve) => { releaseOldReadback = resolve; });
  const requests = [];
  Object.defineProperty(globalThis, "fetch", { configurable: true, writable: true, value: async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status" && method === "GET") return jsonResponse({ verified: true });
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      configured: true, context_available: true, restart_recovery: "synthetic API fixture only",
      source_backups_managed: false, real_mailbox_connected: false,
      storage: { state: "synthetic-test-contract-only", locked: false, real_data_import_allowed: true,
        reason: "Synthetic fixture for owner-scoped Passport readback only." },
    });
    if (url === "/api/v1/passport/context/items" && method === "GET") {
      itemReads += 1;
      if (itemReads === 2) return oldReadback;
      const first = owner === "first";
      const currentStore = first ? storeID : secondStoreID;
      const currentRevision = first ? revision : revision + 2;
      return jsonResponse({ store_id: currentStore, revision: currentRevision,
        items: first ? [savedItem, firstSibling] : [secondItem] }, 200,
      { ETag: `"${currentStore}-r${currentRevision}"` });
    }
    if (url === "/api/v1/gmail/sources?limit=100" && method === "GET") return jsonResponse({ sources: [] });
    if (url === `/api/v1/passport/context/items/${itemID}/forget` && method === "POST") {
      assert.equal(new Headers(init.headers).get("If-Match"), etag());
      assert.deepEqual(JSON.parse(init.body), { expected_version: 1, confirm_exact_item: true });
      return jsonResponse({ item_id: itemID, removed: true, absent_from_store: true,
        revision: revision + 1, remaining_items: 1, retention: "active_store_only",
        recovery: "synthetic_test_only", vault_qualification: "unqualified",
        erasure_guarantee: "not_securely_erased" });
    }
    throw new Error(`Unexpected synthetic API request: ${method} ${url}`);
  } });

  const host = createHookHost();
  t.after(() => host.unmount());
  let tree = await mountAndRead(host);
  assert.match(textContent(tree), /Persisted synthetic service term/);
  const refresh = findNode(tree, (node) => node.type === "button" && textContent(node) === "Refresh");
  assert.ok(refresh);
  const forget = findNode(tree, (node) => node.type === "button" && textContent(node) === "Forget");
  assert.ok(forget);
  forget.props.onClick();
  tree = resolveTree(host.render());
  const confirm = findNode(tree, (node) => node.type === "button" && textContent(node) === "Confirm forget");
  assert.ok(confirm);
  confirm.props.onClick();
  await flushAsyncWork();
  assert.equal(itemReads, 2, "the first owner's exact post-forget list read is held");

  owner = "second";
  refresh.props.onClick();
  await flushAsyncWork();
  tree = resolveTree(host.render());
  assert.match(textContent(tree), /Second owner sibling citation/);
  assert.match(textContent(tree), new RegExp(secondItem.versions[0].provenance.source_sha256));
  assert.doesNotMatch(textContent(tree), /First owner sibling citation|Persisted synthetic service term/);

  releaseOldReadback(jsonResponse({ store_id: storeID, revision: revision + 1,
    items: [firstSibling] }, 200, { ETag: `"${storeID}-r${revision + 1}"` }));
  await flushAsyncWork();
  tree = resolveTree(host.render());
  assert.match(textContent(tree), /Second owner sibling citation/);
  assert.match(textContent(tree), new RegExp(secondItem.versions[0].provenance.source_sha256));
  assert.doesNotMatch(textContent(tree), /First owner sibling citation|Removed from the active Passport store/,
    "an old owner's deletion receipt and sibling must not replace the fresh owner view");
  assert.equal(requests.filter(({ method }) => method === "POST").length, 1);
});

test("queued sibling selection during item forget requires a fresh owner read before any notice", async (t) => {
  const previousFetch = Object.getOwnPropertyDescriptor(globalThis, "fetch");
  t.after(() => {
    if (previousFetch) Object.defineProperty(globalThis, "fetch", previousFetch);
    else delete globalThis.fetch;
    delete globalThis.__passportPersonalPanelHookHost;
  });
  const sibling = structuredClone(savedItem);
  sibling.id = "ctx-synthetic-selection-sibling-13";
  sibling.versions[0].title = "Selected sibling citation";
  sibling.versions[0].provenance = { ...sibling.versions[0].provenance,
    source_id: "synth-selection-sibling-source-13", source_ref: "synth-selection-sibling-source-13",
    source_sha256: sha256("[SYNTHETIC] selected sibling source") };
  let itemReads = 0;
  let ownerReads = 0;
  let releaseOldReadback;
  const oldReadback = new Promise((resolve) => { releaseOldReadback = resolve; });
  const requests = [];
  Object.defineProperty(globalThis, "fetch", { configurable: true, writable: true, value: async (input, init = {}) => {
    const url = String(input);
    const method = init.method ?? "GET";
    requests.push({ url, method });
    if (url === "/api/v1/owner-session/status" && method === "GET") {
      ownerReads += 1;
      return jsonResponse({ verified: true });
    }
    if (url === "/api/v1/passport/data/status" && method === "GET") return jsonResponse({
      configured: true, context_available: true, restart_recovery: "synthetic API fixture only",
      source_backups_managed: false, real_mailbox_connected: false,
      storage: { state: "synthetic-test-contract-only", locked: false, real_data_import_allowed: true,
        reason: "Synthetic fixture for owner-scoped Passport readback only." },
    });
    if (url === "/api/v1/passport/context/items" && method === "GET") {
      itemReads += 1;
      if (itemReads === 2) return oldReadback;
      const currentRevision = itemReads === 1 ? revision : revision + 1;
      return jsonResponse({ store_id: storeID, revision: currentRevision,
        items: itemReads === 1 ? [savedItem, sibling] : [sibling] }, 200,
      { ETag: `"${storeID}-r${currentRevision}"` });
    }
    if (url === "/api/v1/gmail/sources?limit=100" && method === "GET") return jsonResponse({ sources: [] });
    if (url === `/api/v1/passport/context/items/${itemID}/forget` && method === "POST") return jsonResponse({
      item_id: itemID, removed: true, absent_from_store: true, revision: revision + 1,
      remaining_items: 1, retention: "active_store_only", recovery: "synthetic_test_only",
      vault_qualification: "unqualified", erasure_guarantee: "not_securely_erased",
    });
    throw new Error(`Unexpected synthetic API request: ${method} ${url}`);
  } });

  const host = createHookHost();
  t.after(() => host.unmount());
  let tree = await mountAndRead(host);
  const siblingArticle = findNode(tree, (node) => node.type === "article" &&
    textContent(node).includes("Selected sibling citation"));
  assert.ok(siblingArticle);
  const queuedSiblingForget = findNode(siblingArticle, (node) => node.type === "button" && textContent(node) === "Forget");
  const targetForget = findNode(tree, (node) => node.type === "button" && textContent(node) === "Forget");
  assert.ok(queuedSiblingForget && targetForget);
  targetForget.props.onClick();
  tree = resolveTree(host.render());
  findNode(tree, (node) => node.type === "button" && textContent(node) === "Confirm forget").props.onClick();
  await flushAsyncWork();
  assert.equal(itemReads, 2);

  queuedSiblingForget.props.onClick();
  releaseOldReadback(jsonResponse({ store_id: storeID, revision: revision + 1,
    items: [sibling] }, 200, { ETag: `"${storeID}-r${revision + 1}"` }));
  await flushAsyncWork();
  tree = resolveTree(host.render());
  assert.ok(ownerReads >= 2, "the changed item selection requires a new owner session read");
  assert.match(textContent(tree), /Selected sibling citation/);
  assert.match(textContent(tree), new RegExp(sibling.versions[0].provenance.source_sha256));
  assert.doesNotMatch(textContent(tree), /Persisted synthetic service term|Removed from the active Passport store|Confirm forget/);
  assert.equal(requests.filter(({ method }) => method === "POST").length, 1);
});
