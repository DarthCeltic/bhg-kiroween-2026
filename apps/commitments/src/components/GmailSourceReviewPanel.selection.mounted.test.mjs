import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let panel;
const oldHandle = "opaque-synthetic-prior-selection";

const mountedReactPlugin = {
  name: "gmail-selection-mounted-react",
  enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0gmail-selection-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0gmail-selection-jsx";
    return null;
  },
  load(id) {
    if (id === "\0gmail-selection-react") return [
      "const host = () => globalThis.__gmailSelectionHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect() {}",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function useSyncExternalStore(_subscribe, getSnapshot) { return getSnapshot(); }",
    ].join("\n");
    if (id === "\0gmail-selection-jsx") return [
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

function createHost(session) {
  const slots = [];
  let cursor = 0;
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
    render() {
      cursor = 0;
      globalThis.__gmailSelectionHookHost = host;
      return panel.GmailSourceReviewPanel({ session });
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
function json(value) { return Response.json(value); }
function deferred() {
  let resolve;
  const promise = new Promise((done) => { resolve = done; });
  return { promise, resolve };
}

function fakeGmailSession(lateList = null) {
  const requests = [];
  const fetcher = async (input, init = {}) => {
    const path = String(input);
    const method = init.method ?? "GET";
    requests.push([method, path]);
    if (path === "/api/v1/owner-session/status") return json({ verified: true, expires_at: "2099-11-03T12:00:00Z" });
    if (path === "/api/v1/gmail/account") return json({ connected: true, account: {
      email: "owner@example.test", scope: panel.GMAIL_READONLY_SCOPE,
      permission: "connected", connected_at: "2026-11-03T12:00:00Z",
    } });
    if (path === "/api/v1/gmail/sources?limit=20") return json({ sources: [], limit: 20 });
    if (path === "/api/v1/gmail/threads" && method === "POST") {
      const selection = JSON.parse(init.body);
      const page = { threads: [{ thread_handle: oldHandle, subject: "[SYNTHETIC] Old selection",
        from: "Sender <sender@example.test>", date: "2026-11-03T11:00:00Z", snippet: "Synthetic metadata" }],
        selection, listed_total: 1, selection_limit: selection.max_threads, attachment_policy: "excluded" };
      return lateList ? lateList.promise : json(page);
    }
    if (path.endsWith("/capture")) throw new Error("old selection must not trigger capture");
    throw new Error(`Unexpected synthetic request: ${method} ${path}`);
  };
  return { session: new panel.GmailSourceReviewSession(fetcher), requests };
}

function changeLabel(tree) {
  const labels = nodes(tree, (node) => node.type === "input" && node.props.type === "text")[0];
  assert.equal(labels.props.value, "INBOX");
  labels.props.onChange({ currentTarget: { value: "STARRED" } });
}

test("editing the displayed Gmail selection closes the prior capture page before another review", async () => {
  const { session, requests } = fakeGmailSession();
  assert.equal(await session.checkOwnerSession(), true);
  const host = createHost(session);
  const selection = panel.buildGmailSelection(panel.defaultGmailSelectionForm()).selection;
  assert.equal(await session.listThreads(selection), true);
  let tree = host.render();
  assert.match(text(tree), /Old selection|Capture and inspect exact source/);
  changeLabel(tree);
  tree = host.render();
  assert.match(text(tree), /labels STARRED/);
  assert.equal(session.getSnapshot().page, null, "the old page is no longer the reviewed selection");
  assert.doesNotMatch(text(tree), /Old selection|Capture and inspect exact source/);
  assert.equal(await session.captureThread(oldHandle), false);
  assert.equal(requests.some(([, path]) => path.endsWith("/capture")), false);
  delete globalThis.__gmailSelectionHookHost;
});

test("late list response after selection edit cannot restore an old capture handle", async () => {
  const lateList = deferred();
  const { session, requests } = fakeGmailSession(lateList);
  assert.equal(await session.checkOwnerSession(), true);
  const host = createHost(session);
  let tree = host.render();
  const review = nodes(tree, (node) => node.type === "button" && text(node) === "Review matching threads")[0];
  const priorLabelInput = nodes(tree, (node) => node.type === "input" && node.props.type === "text")[0];
  review.props.onClick();
  assert.equal(session.getSnapshot().busyAction, "list");
  priorLabelInput.props.onChange({ currentTarget: { value: "STARRED" } });
  tree = host.render();
  assert.match(text(tree), /labels STARRED/);
  lateList.resolve(json({ threads: [{ thread_handle: oldHandle, subject: "[SYNTHETIC] Late old selection",
    from: "Sender <sender@example.test>", date: "2026-11-03T11:00:00Z", snippet: "Synthetic metadata" }],
    selection: panel.buildGmailSelection(panel.defaultGmailSelectionForm()).selection,
    listed_total: 1, selection_limit: 20, attachment_policy: "excluded" }));
  for (let i = 0; i < 10; i += 1) await new Promise((resolve) => setImmediate(resolve));
  assert.equal(session.getSnapshot().page, null);
  assert.doesNotMatch(text(host.render()), /Late old selection|Capture and inspect exact source/);
  assert.equal(requests.some(([, path]) => path.endsWith("/capture")), false);
  delete globalThis.__gmailSelectionHookHost;
});
