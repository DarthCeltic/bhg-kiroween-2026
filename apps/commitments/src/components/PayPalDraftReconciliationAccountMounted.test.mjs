import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

const operation = {
  operation_id: `op_${"a".repeat(32)}`,
  operation_type: "invoice.draft.create",
  environment: "sandbox",
  authorization_status: "consumed",
  execution_status: "unknown",
  attempt_status: "unknown",
  payload_sha256: "1".repeat(64),
  synthetic_only_confirmed: true,
};
const savedAccount = "acct-0123456789abcdef";
const changedAccount = "acct-fedcba9876543210";
const checkedAt = new Date().toISOString();
let vite;
let panel;

const mountedReact = {
  name: "paypal-reconciliation-account-mounted-react", enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0paypal-reconciliation-account-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0paypal-reconciliation-account-jsx";
    return null;
  },
  load(id) {
    if (id === "\0paypal-reconciliation-account-react") return [
      "const host = () => globalThis.__paypalReconciliationAccountHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useLayoutEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
    ].join("\n");
    if (id === "\0paypal-reconciliation-account-jsx") return [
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
  panel = await vite.ssrLoadModule("/src/components/PayPalDraftReconciliationPanel.tsx");
});
after(async () => {
  await vite?.close();
  delete globalThis.__paypalReconciliationAccountHost;
});

const sameDependencies = (left, right) => Array.isArray(left) && Array.isArray(right) &&
  left.length === right.length && left.every((value, index) => Object.is(value, right[index]));
function resolve(node) {
  if (node == null || typeof node === "boolean" || typeof node === "string" || typeof node === "number") return node;
  if (Array.isArray(node)) return node.map(resolve);
  if (node.type === Symbol.for("react.fragment")) return resolve(node.props?.children);
  if (typeof node.type === "function") return resolve(node.type(node.props ?? {}));
  return { ...node, props: { ...node.props, children: resolve(node.props?.children) } };
}
function mountedPanel(fetcher) {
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
      globalThis.__paypalReconciliationAccountHost = host;
      return resolve(panel.default({ operation, available: true, fetcher }));
    },
    async settle() {
      for (let turn = 0; turn < 3; turn += 1) {
        host.render();
        const pending = effects;
        effects = [];
        for (const effect of pending) effect();
        for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setImmediate(done));
      }
      return host.render();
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
function action(tree) {
  const found = nodes(tree, (node) => node.type === "button" && text(node) === "Reconcile this exact draft")[0];
  assert.ok(found);
  return found;
}
function confirmation(tree) {
  const found = nodes(tree, (node) => node.type === "input" && node.props.type === "checkbox")[0];
  assert.ok(found);
  return found;
}
const json = (body, status = 200) => Response.json(body, { status });
const readiness = (overrides = {}) => ({
  operation_id: operation.operation_id, account_reference: savedAccount,
  status: "consumed", current: false, owner_proof_verified: true,
  read_only: true, provider_writes_enabled: false,
  blockers: ["The operation is no longer awaiting this approval; the one-use authorization is not current."],
  checked_at: checkedAt, ...overrides,
});
const identity = (account = savedAccount, overrides = {}) => ({
  configured: true, redirect_configured: true, ledger_quarantined: false,
  status: { check_id: `pai_${"b".repeat(32)}`, checked_at: checkedAt,
    account_reference: account, account_type: "BUSINESS", verified_account: true,
    evidence_sha256: "2".repeat(64) }, ...overrides,
});
const receiptHistory = () => ({
  verified: true, read_only: true, receipts_checked: 0, history_events_checked: 2,
  source_scope_classifications_checked: 0, source_scope_proof_receipts_checked: 0,
  source_scope_proof_invalidations_checked: 0, synthetic_session_sources_checked: 1,
  synthetic_session_assertions_checked: 1, source_extraction_events_checked: 0,
  approvals_checked: 1, terminal_attempts_without_receipts: 0,
});
function fixture({ approval = readiness(), linked = identity(), approvalStatus = 200, linkedStatus = 200 } = {}) {
  const calls = [];
  const state = { linked };
  const fetcher = async (url, init = {}) => {
    calls.push([init.method, url]);
    assert.equal(init.method, "GET", "account review must not issue an action request");
    assert.equal(init.credentials, "same-origin");
    assert.equal(init.cache, "no-store");
    if (url === "/api/v1/execution/receipts/verify") return json(receiptHistory());
    if (url === `/api/v1/execution/operations/${operation.operation_id}/approval-readiness`) return json(approval, approvalStatus);
    if (url === "/api/v1/execution/paypal/sandbox-account-identity") return json(state.linked, linkedStatus);
    throw new Error(`unexpected route ${url}`);
  };
  return { calls, state, fetcher };
}

test("mounted UNKNOWN review displays exact matching operation and linked account with GETs only", async () => {
  const source = fixture();
  const host = mountedPanel(source.fetcher);
  const tree = await host.settle();
  assert.match(text(tree), new RegExp(operation.operation_id));
  assert.match(text(tree), /Saved operation account/);
  assert.match(text(tree), /Current linked Sandbox account/);
  assert.equal(text(tree).split(savedAccount).length - 1, 3,
    "the saved and linked account references also bind the explicit read-only confirmation");
  assert.match(text(tree), /consumed owner approval and current linked Sandbox account match/);
  assert.equal(confirmation(tree).props.disabled, false);
  assert.equal(action(tree).props.disabled, true, "an exact match is not consent for the read-only search");
  assert.deepEqual(source.calls, [
    ["GET", "/api/v1/execution/receipts/verify"],
    ["GET", `/api/v1/execution/operations/${operation.operation_id}/approval-readiness`],
    ["GET", "/api/v1/execution/paypal/sandbox-account-identity"],
  ]);
  assert.equal(source.calls.some(([method]) => method === "POST"), false);
});

test("mounted UNKNOWN review blocks a changed linked account and shows both redacted references", async () => {
  const source = fixture({ linked: identity(changedAccount) });
  const tree = await mountedPanel(source.fetcher).settle();
  assert.match(text(tree), new RegExp(savedAccount));
  assert.match(text(tree), new RegExp(changedAccount));
  assert.match(text(tree), /linked Sandbox account changed from the saved operation account/);
  assert.equal(confirmation(tree).props.disabled, true);
  assert.equal(action(tree).props.disabled, true);
  assert.equal(source.calls.some(([method]) => method === "POST"), false);
});

test("mounted UNKNOWN review denies stale, missing, and unverified owner/account readback without POST", async (t) => {
  for (const [name, options] of [
    ["stale", { approval: readiness({ status: "stale", owner_proof_verified: true,
      blockers: ["Approved source evidence was superseded; this approval is stale."] }) }],
    ["missing", { approval: readiness({ status: "missing", owner_proof_verified: false }) }],
    ["unavailable", { approval: { error: "private proof" }, approvalStatus: 404 }],
    ["owner gated", { approval: { error: "private proof" }, approvalStatus: 401 }],
    ["identity missing", { linked: identity(savedAccount, { status: undefined }) }],
    ["linked account is not a verified business", { linked: identity(savedAccount, {
      status: { ...identity().status, account_type: "PERSONAL" },
    }) }],
    ["unexpected approval field", { approval: readiness({ provider_action: "create" }) }],
    ["unexpected identity field", { linked: identity(savedAccount, { credential: "synthetic-secret" }) }],
    ["unexpected identity status field", { linked: identity(savedAccount, {
      status: { ...identity().status, merchant_role: "owner" },
    }) }],
  ]) {
    await t.test(name, async () => {
      const source = fixture(options);
      const tree = await mountedPanel(source.fetcher).settle();
      assert.equal(confirmation(tree).props.disabled, true);
      assert.equal(action(tree).props.disabled, true);
      assert.match(text(tree), /Reconciliation remains locked/);
      assert.doesNotMatch(text(tree), /private proof|synthetic-secret|provider_action|merchant_role/);
      assert.equal(source.calls.some(([method]) => method === "POST"), false);
    });
  }
});

test("mounted UNKNOWN review refuses aged approval and identity readbacks before consent", async (t) => {
  for (const [name, options] of [
    ["aged exact approval", { approval: readiness({
      checked_at: new Date(Date.now() - 3 * 60 * 1000).toISOString(),
    }) }],
    ["aged linked account", { linked: identity(savedAccount, { status: {
      ...identity().status, checked_at: new Date(Date.now() - 11 * 60 * 1000).toISOString(),
    } }) }],
  ]) {
    await t.test(name, async () => {
      const source = fixture(options);
      const tree = await mountedPanel(source.fetcher).settle();
      assert.equal(confirmation(tree).props.disabled, true);
      assert.equal(action(tree).props.disabled, true);
      assert.match(text(tree), /Reconciliation remains locked/);
      assert.equal(source.calls.some(([method]) => method === "POST"), false);
    });
  }
});

test("account change after initial match is re-read before reconciliation and cannot enter POST", async () => {
  const source = fixture();
  const host = mountedPanel(source.fetcher);
  let tree = await host.settle();
  confirmation(tree).props.onChange({ target: { checked: true } });
  tree = host.render();
  assert.equal(action(tree).props.disabled, false);
  source.state.linked = identity(changedAccount);
  action(tree).props.onClick();
  tree = await host.settle();
  assert.match(text(tree), /linked Sandbox account changed from the saved operation account/);
  assert.equal(action(tree).props.disabled, true);
  assert.equal(source.calls.filter(([method]) => method === "POST").length, 0);
  assert.deepEqual(source.calls.slice(-2), [
    ["GET", `/api/v1/execution/operations/${operation.operation_id}/approval-readiness`],
    ["GET", "/api/v1/execution/paypal/sandbox-account-identity"],
  ]);
  source.state.linked = identity(savedAccount);
  const refresh = nodes(tree, (node) => node.type === "button" && text(node) === "Refresh exact account binding")[0];
  assert.ok(refresh);
  refresh.props.onClick();
  tree = await host.settle();
  assert.equal(confirmation(tree).props.checked, false);
  assert.equal(action(tree).props.disabled, true, "a restored account still requires a new explicit confirmation");
  assert.equal(source.calls.some(([method]) => method === "POST"), false);
});
