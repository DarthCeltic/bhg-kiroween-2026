import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

const api = "/api/v1/family-sharing/v1";
const id = (prefix, digit) => `${prefix}_${digit.repeat(32)}`;
const adultID = "adult-synth-f23-receipt-owner";
const compartmentID = id("fcomp", "1");
const targetID = id("fitem", "2");
const siblingID = id("fitem", "3");
const requesterID = id("fdevice", "4");
const approverID = id("fdevice", "5");
const operationID = id("fsyncop", "6");
const approvalID = id("fapproval", "7");
const resultTitle = "SYNTHETIC_APPROVED_RESULT";
const resultBody = "Synthetic result wording without personal data.";
const digest = (title, body) => createHash("sha256").update(`${title}\0${body}`).digest("hex");

let vite;
let rehearsal;
const mountedReact = {
  name: "f23-rehearsal-revoked-receipt-react", enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0f23-rehearsal-revoked-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0f23-rehearsal-revoked-jsx";
    return null;
  },
  load(source) {
    if (source === "\0f23-rehearsal-revoked-react") return [
      "const host = () => globalThis.__f23RehearsalRevokedHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function lazy() { return () => null; }",
      "export function Suspense({ children }) { return children ?? null; }",
    ].join("\n");
    if (source === "\0f23-rehearsal-revoked-jsx") return [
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
  rehearsal = await vite.ssrLoadModule("/src/components/FamilyDeviceApprovalRehearsal.tsx");
});
after(async () => {
  await vite?.close();
  delete globalThis.__f23RehearsalRevokedHost;
});

function sameDependencies(left, right) {
  return Array.isArray(left) && Array.isArray(right) && left.length === right.length &&
    left.every((value, index) => Object.is(value, right[index]));
}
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
        slots[index]?.cleanup?.();
        const slot = { dependencies, cleanup: null };
        slots[index] = slot;
        effects.push(() => { slot.cleanup = effect(); });
      }
    },
    dispose() { for (const slot of slots) slot?.cleanup?.(); },
    render() {
      cursor = 0;
      globalThis.__f23RehearsalRevokedHost = host;
      return resolve(rehearsal.FamilyDeviceApprovalRehearsal({ fetcher }));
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
function button(tree, label) {
  const found = nodes(tree, (node) => node.type === "button" && text(node) === label)[0];
  assert.ok(found, `missing ${label} button`);
  return found;
}
function receiptVisible(tree) {
  return nodes(tree, (node) => node.props?.["aria-label"] === "Read only sync operation receipt").length > 0;
}

function fixture() {
  const now = new Date().toISOString();
  const originalDigest = digest("SYNTHETIC_ORIGINAL", "Synthetic original wording.");
  const resultDigest = digest(resultTitle, resultBody);
  const target = { id: targetID, compartment_id: compartmentID, title: resultTitle,
    content_sha256: resultDigest, version: 2, created_at: now };
  const sibling = { id: siblingID, compartment_id: compartmentID, title: "SYNTHETIC_SCOPED_SIBLING",
    content_sha256: digest("SYNTHETIC_SCOPED_SIBLING", "Synthetic sibling remains."), version: 1, created_at: now };
  const devices = [requesterID, approverID].map((deviceID, index) => ({
    id: deviceID, adult_id: adultID, compartment_id: compartmentID,
    label: index ? "Synthetic approver" : "Synthetic requester", state: "active", cursor: 1, created_at: now,
  }));
  const approval = { id: approvalID, adult_id: adultID, requester_device_id: requesterID,
    approver_device_id: approverID, operation_id: operationID, item_id: targetID,
    base_version: 1, expected_content_sha256: originalDigest,
    proposed_title: resultTitle, proposed_body: resultBody, action_sha256: "", state: "consumed",
    created_at: now, expires_at: new Date(Date.now() + 120_000).toISOString(), consumed_at: now };
  approval.action_sha256 = createHash("sha256").update(JSON.stringify({
    adult_id: adultID, requester_device_id: requesterID, approver_device_id: approverID,
    operation_id: operationID, item_id: targetID, base_version: 1,
    expected_content_sha256: originalDigest, title: resultTitle, body: resultBody,
  })).digest("hex");
  const overview = { contract_version: "bhg.family-sharing.v1", adult_id: adultID, compartment_id: compartmentID,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified", device_pairing: "synthetic_records_only",
    revision: 3, sync_cursor: 1, items: [target, sibling], devices,
    incoming_invitations: [], outgoing_invitations: [], incoming_grants: [], outgoing_grants: [] };
  const receipt = { contract_version: "bhg.family-device-sync.v2", operation_id: operationID,
    device_id: requesterID, item_id: targetID, base_version: 1, item_version: 2,
    cursor: 1, content_sha256: resultDigest, committed_at: now };
  return { overview, approval, receipt, sibling };
}

function retainedOperationTab() {
  const entries = new Map([["bhg.family-device-approval.operation.v1", JSON.stringify({
    version: 1, adult_id: adultID, operation_id: operationID,
  })]]);
  return { getItem: (key) => entries.get(key) ?? null,
    setItem: (key, value) => entries.set(key, String(value)), removeItem: (key) => entries.delete(key) };
}

test("late consumed receipt after requester revocation stays hidden; sibling remains on fresh read", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture();
  let overview = data.overview;
  let releaseReceipt;
  let receiptRequested;
  const gate = new Promise((done) => { releaseReceipt = done; });
  const requested = new Promise((done) => { receiptRequested = done; });
  const calls = [];
  const fetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ route, method });
    assert.equal(method, "GET", "receipt recovery must never repeat an action");
    if (route === `${api}/me`) return Response.json(overview);
    if (route === `${api}/device-approvals/operations/${operationID}`)
      return Response.json({ contract_version: "bhg.family-device-approval.v1", approval: data.approval });
    if (route === `${api}/devices/${requesterID}/operations/${operationID}`) {
      const captured = Response.json({ contract_version: "bhg.family-device-sync.v2", receipt: data.receipt });
      receiptRequested();
      await gate;
      return captured;
    }
    throw new Error(`unexpected ${method} ${route}`);
  };
  const panel = mountedPanel(fetcher);
  t.after(() => panel.dispose());
  let tree = await panel.settle();
  assert.match(text(tree), /This exact challenge was already consumed/);
  assert.match(text(tree), /SYNTHETIC_SCOPED_SIBLING/);
  // The consumed challenge exposes one recovery checkbox, while the setup review is separate.
  const recoverySection = nodes(tree, (node) => node.props?.["aria-label"] === "Read consumed action result")[0];
  const recoveryCheck = nodes(recoverySection, (node) => node.type === "input" && node.props?.type === "checkbox")[0];
  recoveryCheck.props.onChange({ target: { checked: true } });
  tree = await panel.settle();
  assert.equal(button(tree, "Read existing result receipt").props.disabled, false);
  button(tree, "Read existing result receipt").props.onClick();
  tree = await panel.settle();
  assert.ok(calls.some(({ route }) => route === `${api}/devices/${requesterID}/operations/${operationID}`),
    `exact receipt GET was not dispatched: ${text(tree)}`);
  await requested;
  overview = { ...overview, revision: 4, devices: overview.devices.map((device) =>
    device.id === requesterID ? { ...device, state: "revoked", revoked_at: new Date().toISOString() } : device) };
  releaseReceipt();
  tree = await panel.settle();
  assert.equal(receiptVisible(tree), false, "late receipt must not be shown under a revoked device");
  assert.doesNotMatch(text(tree), /Read only result receipt/);
  assert.match(text(tree), /current owner and device overview is not verified|current adult and device overview is not confirmed/i);

  button(tree, "Refresh records").props.onClick();
  tree = await panel.settle();
  assert.match(text(tree), /SYNTHETIC_SCOPED_SIBLING/, "fresh owner view retains the unrelated sibling");
  assert.equal(receiptVisible(tree), false);
  assert.equal(calls.filter((call) => call.method !== "GET").length, 0);
});

test("exact consumed receipt readback verifies a final owner checkpoint and never posts", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture();
  const calls = [];
  const fetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ route, method });
    assert.equal(method, "GET", "readback cannot execute or retry an operation");
    if (route === `${api}/me`) return Response.json(data.overview);
    if (route === `${api}/device-approvals/operations/${operationID}`)
      return Response.json({ contract_version: "bhg.family-device-approval.v1", approval: data.approval });
    if (route === `${api}/devices/${requesterID}/operations/${operationID}`)
      return Response.json({ contract_version: "bhg.family-device-sync.v2", receipt: data.receipt });
    throw new Error(`unexpected ${method} ${route}`);
  };
  const panel = mountedPanel(fetcher);
  t.after(() => panel.dispose());
  let tree = await panel.settle();
  const recoverySection = nodes(tree, (node) => node.props?.["aria-label"] === "Read consumed action result")[0];
  nodes(recoverySection, (node) => node.type === "input" && node.props?.type === "checkbox")[0]
    .props.onChange({ target: { checked: true } });
  tree = await panel.settle();
  button(tree, "Read existing result receipt").props.onClick();
  tree = await panel.settle();
  assert.equal(receiptVisible(tree), true);
  assert.match(text(tree), /Read only result receipt/);
  assert.match(text(tree), /SYNTHETIC_SCOPED_SIBLING/);
  assert.deepEqual(calls.slice(-2), [
    { route: `${api}/devices/${requesterID}/operations/${operationID}`, method: "GET" },
    { route: `${api}/me`, method: "GET" },
  ], "the receipt is published only after a final owner overview GET");
});
