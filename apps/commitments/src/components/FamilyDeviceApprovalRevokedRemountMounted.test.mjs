import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

const api = "/api/v1/family-sharing/v1";
const id = (prefix, digit) => `${prefix}_${digit.repeat(32)}`;
const adultID = "adult-synth-f23-restart-owner";
const compartmentID = id("fcomp", "1");
const targetID = id("fitem", "2");
const siblingID = id("fitem", "3");
const requesterID = id("fdevice", "4");
const approverID = id("fdevice", "5");
const operationID = id("fsyncop", "6");
const approvalID = id("fapproval", "7");
const siblingSourceRef = "synth-f23-sibling-reference";
const digest = (title, body) => createHash("sha256").update(`${title}\0${body}`).digest("hex");
const actionDigest = (approval) => createHash("sha256").update(JSON.stringify({
  adult_id: approval.adult_id, requester_device_id: approval.requester_device_id,
  approver_device_id: approval.approver_device_id, operation_id: approval.operation_id,
  item_id: approval.item_id, base_version: approval.base_version,
  expected_content_sha256: approval.expected_content_sha256,
  title: approval.proposed_title, body: approval.proposed_body,
})).digest("hex");

let vite;
let approvalUI;
const mountedReact = {
  name: "f23-revoked-remount-react", enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0f23-revoked-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0f23-revoked-jsx";
    return null;
  },
  load(source) {
    if (source === "\0f23-revoked-react") return [
      "const host = () => globalThis.__f23RevokedHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function lazy() { return () => null; }",
      "export function Suspense({ children }) { return children ?? null; }",
    ].join("\n");
    if (source === "\0f23-revoked-jsx") return [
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
  approvalUI = await vite.ssrLoadModule("/src/components/FamilyDeviceApprovalPanel.tsx");
});
after(async () => {
  await vite?.close();
  delete globalThis.__f23RevokedHookHost;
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
function mountedPanel(overview, fetcher) {
  const slots = [];
  let currentOverview = overview;
  let currentOverviewCurrent = true;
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
    dispose() {
      for (const slot of slots) slot?.cleanup?.();
    },
    render() {
      cursor = 0;
      globalThis.__f23RevokedHookHost = host;
      return resolve(approvalUI.FamilyDeviceApprovalPanel({ overview: currentOverview, overviewCurrent: currentOverviewCurrent,
        onChanged: () => {}, fetcher }));
    },
    setOverview(next) { currentOverview = next; },
    setOverviewCurrent(next) { currentOverviewCurrent = next; },
    async settle() {
      for (let turn = 0; turn < 3; turn += 1) {
        host.render();
        const pending = effects;
        effects = [];
        for (const effect of pending) effect();
        for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setTimeout(done, 1));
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
function select(tree, label) {
  const field = nodes(tree, (node) => node.type === "label" && text(node).startsWith(label))[0];
  assert.ok(field, `missing ${label} field`);
  return nodes(field, (node) => node.type === "select")[0];
}
async function click(host, label) {
  const control = button(host.render(), label);
  assert.equal(control.props.disabled, false, `${label} is disabled`);
  control.props.onClick();
  return host.settle();
}
async function settleUntil(host, pattern) {
  let tree = host.render();
  for (let attempt = 0; attempt < 50 && !pattern.test(text(tree)); attempt += 1) {
    await new Promise((done) => setTimeout(done, 10));
    tree = await host.settle();
  }
  return tree;
}

async function settleUntilCondition(host, condition) {
  for (let attempt = 0; attempt < 50 && !condition(); attempt += 1) {
    await new Promise((done) => setTimeout(done, 10));
    await host.settle();
  }
  return condition();
}

function fixture(approvalState = "revoked") {
  const createdAt = new Date(Date.now() - 120_000).toISOString();
  const expiresAt = new Date(Date.now() + 120_000).toISOString();
  const item = (id, title, body, extra = {}) => ({ id, compartment_id: compartmentID, title, body,
    version: 1, content_sha256: digest(title, body), created_at: createdAt, updated_at: createdAt, ...extra });
  const target = item(targetID, "SYNTHETIC_PENDING_TARGET", "Synthetic target remains at its original version.");
  const proposedTitle = "SYNTHETIC_UNAPPLIED_TITLE";
  const proposedBody = "Synthetic replacement must stay unapplied.";
  const sibling = item(siblingID, "SYNTHETIC_PRIVATE_SIBLING", "Synthetic sibling wording survives service restart.", {
    source_id: "synth-f23-sibling-source", source_ref: siblingSourceRef, source_sha256: "a".repeat(64),
    citation_start_byte: 2, citation_end_byte: 18, citation_quote_sha256: "b".repeat(64),
    citation_sha256: "c".repeat(64),
  });
  const summary = ({ body, updated_at, source_id, source_ref, source_sha256,
    citation_start_byte, citation_end_byte, citation_quote_sha256, citation_sha256, ...rest }) => rest;
  const devices = [requesterID, approverID].map((deviceID, index) => ({
    id: deviceID, adult_id: adultID, compartment_id: compartmentID,
    label: index ? "Synthetic revoked approver" : "Synthetic requester", state: index ? "revoked" : "active",
    cursor: 0, created_at: createdAt, ...(index ? { revoked_at: new Date(Date.now() - 30_000).toISOString() } : {}),
  }));
  const overview = { contract_version: "bhg.family-sharing.v1", adult_id: adultID, compartment_id: compartmentID,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified", device_pairing: "not_qualified",
    revision: 4, sync_cursor: 0, items: [summary(target), summary(sibling)], devices,
    incoming_invitations: [], outgoing_invitations: [], incoming_grants: [], outgoing_grants: [] };
  const priorOverview = { ...overview, revision: 3, devices: devices.map((device) =>
    device.id === approverID ? { ...device, state: "active", revoked_at: undefined } : device) };
  const approval = { id: approvalID, adult_id: adultID, requester_device_id: requesterID,
    approver_device_id: approverID, operation_id: operationID, item_id: targetID,
    base_version: 1, expected_content_sha256: target.content_sha256,
    proposed_title: proposedTitle, proposed_body: proposedBody,
    action_sha256: "", state: approvalState, created_at: createdAt, expires_at: expiresAt,
    ...(approvalState === "revoked" ? { revoked_at: new Date(Date.now() - 30_000).toISOString() } : {}),
    ...(approvalState === "consumed" ? { consumed_at: new Date(Date.now() - 30_000).toISOString() } : {}) };
  approval.action_sha256 = actionDigest(approval);
  const calls = [];
  const fetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    calls.push({ route, method, init });
    assert.equal(method, "GET", "fresh-session recovery must not write");
    assert.equal(init.credentials, "same-origin");
    assert.equal(init.cache, "no-store");
    if (route === `${api}/me`) return Response.json(overview);
    if (route === `${api}/device-approvals/operations/${operationID}`)
      return Response.json({ contract_version: "bhg.family-device-approval.v1", approval });
    if (route === `${api}/devices/${requesterID}/operations/${operationID}`)
      return Response.json({ contract_version: "bhg.family-device-sync.v2", receipt: {
        contract_version: "bhg.family-device-sync.v2", operation_id: operationID,
        device_id: requesterID, item_id: targetID, base_version: 1, item_version: 2,
        cursor: 1, content_sha256: digest(proposedTitle, proposedBody), committed_at: new Date().toISOString(),
      } });
    if (route === `${api}/compartments/${compartmentID}/items/${siblingID}`)
      return Response.json({ contract_version: "bhg.family-sharing.v1", item: sibling, access: "owner_compartment" });
    throw new Error(`unexpected fresh-session route ${method} ${route}`);
  };
  return { overview, priorOverview, target, sibling, approval, calls, fetcher };
}

function retainedOperationTab() {
  const entries = new Map([["bhg.family-device-approval.operation.v1", JSON.stringify({
    adultID, compartmentID, operationID,
  })]]);
  return { getItem: (key) => entries.get(key) ?? null,
    setItem: (key, value) => entries.set(key, String(value)), removeItem: (key) => entries.delete(key) };
}

// The productService SQLCipher companion test proves the underlying challenge,
// device and sibling checkpoint survive a service/store close and reopen. This
// mounted test verifies the fresh UI session's API-shaped read-only behavior.
test("revoked approver challenge remount shows denial and preserves cited sibling review without a write", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture();
  const panel = mountedPanel(data.overview, data.fetcher);
  t.after(() => panel.dispose());
  let tree = await panel.settle();
  assert.match(text(tree), /not_qualified/);
  const savedOperation = nodes(tree, (node) => node.type === "input" && node.props.value === operationID);
  assert.equal(savedOperation.length, 1, "fresh panel retains only the exact opaque operation ID");

  tree = await click(panel, "Recover operation state");
  assert.match(text(tree), /Challenge revoked/);
  assert.match(text(tree), /designated synthetic device record is missing or revoked/);
  assert.match(text(tree), /Recovered exact challenge and metadata by operation ID using reads only/);
  assert.equal(nodes(tree, (node) => node.type === "button" &&
    ["Approve exact action", "Execute approved sync", "Cancel exact challenge"].includes(text(node))).length, 0);
  assert.doesNotMatch(text(tree), /SYNTHETIC_UNAPPLIED_TITLE \| version 2/);
  assert.deepEqual(data.calls.map(({ method, route }) => [method, route]), [
    ["GET", `${api}/me`], ["GET", `${api}/device-approvals/operations/${operationID}`],
    ["GET", `${api}/me`],
  ]);

  select(tree, "Exact owner item").props.onChange({ target: { value: siblingID } });
  tree = await click(panel, "Read exact owner item");
  tree = await settleUntil(panel, /Synthetic sibling wording survives service restart/);
  assert.match(text(tree), /SYNTHETIC_PRIVATE_SIBLING \| v1 \|/);
  assert.match(text(tree), /Synthetic sibling wording survives service restart/);
  assert.match(text(tree), new RegExp(siblingSourceRef));
  assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
  assert.doesNotMatch(text(tree), /Synthetic target remains at its original version/);
  assert.deepEqual(data.calls.map(({ method, route }) => [method, route]), [
    ["GET", `${api}/me`], ["GET", `${api}/device-approvals/operations/${operationID}`],
    ["GET", `${api}/me`],
    ["GET", `${api}/compartments/${compartmentID}/items/${siblingID}`],
  ]);
});

test("stale pending challenge response still leaves approval locked when the approver is revoked", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("pending");
  const panel = mountedPanel(data.overview, data.fetcher);
  t.after(() => panel.dispose());
  await panel.settle();
  let tree = await click(panel, "Recover operation state");
  tree = await settleUntil(panel, /Challenge pending/);
  assert.match(text(tree), /Challenge pending/);
  assert.match(text(tree), /designated synthetic device record is missing or revoked/);
  assert.equal(button(tree, "Approve exact action").props.disabled, true);
  assert.equal(button(tree, "Cancel exact challenge").props.disabled, true);
  assert.equal(data.calls.filter((call) => call.method === "POST").length, 0);
});

test("fresh recovery revocation gates a pending challenge even while the mounted overview prop is stale", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("pending");
  assert.equal(data.priorOverview.devices.find((device) => device.id === approverID).state, "active");
  const panel = mountedPanel(data.priorOverview, data.fetcher);
  t.after(() => panel.dispose());
  await panel.settle();

  const tree = await click(panel, "Recover operation state");
  assert.match(text(tree), /Challenge pending/);
  assert.match(text(tree), /designated synthetic device record is missing or revoked/);
  assert.equal(nodes(select(tree, "Approver synthetic record"), (node) =>
    node.type === "option" && node.props.value === approverID).length, 0,
  "the fresh revoked device must leave the active selection list");
  assert.equal(button(tree, "Approve exact action").props.disabled, true);
  assert.equal(button(tree, "Cancel exact challenge").props.disabled, true);
  assert.deepEqual(data.calls.map(({ method, route }) => [method, route]), [
    ["GET", `${api}/me`], ["GET", `${api}/device-approvals/operations/${operationID}`],
    ["GET", `${api}/me`],
  ]);
});

test("equal-revision device disagreement locks a confirmed action until exact review resumes", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("pending");
  data.overview.devices = data.priorOverview.devices.map((device) => ({ ...device }));
  const panel = mountedPanel(data.priorOverview, data.fetcher);
  t.after(() => panel.dispose());
  await panel.settle();
  let tree = await click(panel, "Recover operation state");
  assert.equal(button(tree, "Approve exact action").props.disabled, true);
  const confirmation = nodes(tree, (node) => node.type === "label" &&
    text(node).includes("Designated synthetic approver record reviewed this action digest"))[0];
  assert.ok(confirmation);
  nodes(confirmation, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
  tree = panel.render();
  assert.equal(button(tree, "Approve exact action").props.disabled, false);

  panel.setOverviewCurrent(false);
  tree = panel.render(); // Hide the retained action before any effect or fresh network read.
  assert.match(text(tree), /current synthetic device overview is unavailable/);
  assert.doesNotMatch(text(tree), /SYNTHETIC_UNAPPLIED_TITLE|Approve exact action|Cancel exact challenge|Action SHA-256/);

  const revokedOverview = { ...data.overview, devices: data.overview.devices.map((device) =>
    device.id === approverID ? { ...device, state: "revoked", revoked_at: new Date().toISOString() } : device) };
  panel.setOverview(revokedOverview); // Its revision equals the cached recovery overview.
  panel.setOverviewCurrent(true);
  tree = panel.render();
  assert.match(text(tree), /recovered and current device or item state differs at the same revision/i);
  assert.doesNotMatch(text(tree), /SYNTHETIC_UNAPPLIED_TITLE|Approve exact action|Cancel exact challenge|Action SHA-256/);
  assert.equal(nodes(select(tree, "Approver synthetic record"), (node) =>
    node.type === "option" && node.props.value === approverID).length, 0);
  await panel.settle();
  panel.setOverview(data.overview);
  tree = panel.render();
  assert.equal(button(tree, "Approve exact action").props.disabled, true,
    "returning to the active snapshot cannot reuse confirmation made before the conflict");
  assert.ok(data.calls.every((call) => call.method === "GET"), "the stale confirmation sends no approval or cancellation write");

  const inverse = fixture("pending");
  const inversePanel = mountedPanel(inverse.priorOverview, inverse.fetcher);
  t.after(() => inversePanel.dispose());
  await inversePanel.settle();
  tree = await click(inversePanel, "Recover operation state");
  tree = await settleUntil(inversePanel, /designated synthetic device record is missing or revoked/);
  assert.match(text(tree), /designated synthetic device record is missing or revoked/);
  const staleActiveOverview = { ...inverse.overview, devices: inverse.priorOverview.devices };
  inversePanel.setOverview(staleActiveOverview);
  tree = inversePanel.render();
  assert.match(text(tree), /recovered and current device or item state differs at the same revision/i);
  assert.doesNotMatch(text(tree), /SYNTHETIC_UNAPPLIED_TITLE|Approve exact action|Cancel exact challenge|Action SHA-256/);
  assert.ok(inverse.calls.every((call) => call.method === "GET"));
});

test("fresh mounted challenge denies mismatched action, device, compartment, and expiry without a write", async (t) => {
  for (const cause of ["action digest", "approver device", "compartment", "expired"]) {
    await t.test(cause, async () => {
      const previousWindow = globalThis.window;
      t.after(() => { globalThis.window = previousWindow; });
      globalThis.window = { sessionStorage: retainedOperationTab() };
      const data = fixture("pending");
      data.overview.devices = data.priorOverview.devices;
      const initial = { ...data.overview };
      if (cause === "action digest") data.approval.action_sha256 = "f".repeat(64);
      if (cause === "approver device") {
        data.approval.approver_device_id = id("fdevice", "a");
        data.approval.action_sha256 = actionDigest(data.approval);
      }
      if (cause === "compartment") {
        data.overview.compartment_id = id("fcomp", "b");
        data.overview.items = [];
        data.overview.devices = [];
      }
      if (cause === "expired") data.approval.expires_at = new Date(Date.now() - 1_000).toISOString();
      const panel = mountedPanel(initial, data.fetcher);
      t.after(() => panel.dispose());
      await panel.settle();
      let tree = await click(panel, "Recover operation state");
      const rendered = text(tree);
      if (cause === "action digest") {
        assert.match(rendered, /recovered challenge action digest does not bind/);
        assert.doesNotMatch(rendered, /Exact proposed title|Exact proposed wording|SYNTHETIC_UNAPPLIED_TITLE|Synthetic replacement must stay unapplied|Action SHA-256/,
          "an action whose digest is wrong cannot render as an exact reviewed challenge");
        assert.equal(nodes(tree, (node) => node.type === "button" &&
          ["Approve exact action", "Execute approved sync", "Cancel exact challenge"].includes(text(node))).length, 0);
        select(tree, "Exact owner item").props.onChange({ target: { value: siblingID } });
        tree = await click(panel, "Read exact owner item");
        assert.match(text(tree), new RegExp(data.sibling.source_ref));
        assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
        assert.doesNotMatch(text(tree), /Exact proposed wording|SYNTHETIC_UNAPPLIED_TITLE/);
      } else if (cause === "expired") {
        assert.match(rendered, /This challenge expired/);
        assert.equal(button(tree, "Approve exact action").props.disabled, true);
        assert.equal(button(tree, "Cancel exact challenge").props.disabled, true);
      } else {
        assert.match(rendered, cause === "compartment"
          ? /synthetic adult or compartment changed/ : /outside this exact synthetic adult and operation scope/);
        assert.equal(nodes(tree, (node) => node.type === "button" &&
          ["Approve exact action", "Execute approved sync", "Cancel exact challenge"].includes(text(node))).length, 0);
      }
      assert.equal(data.calls.filter((call) => call.method === "POST").length, 0);
      assert.equal(data.calls.filter((call) => call.route.includes("/devices/") &&
        call.route.includes("/operations/")).length, 0);
      assert.doesNotMatch(rendered, /SYNTHETIC_UNAPPLIED_TITLE \| version 2/);
    });
  }
});

test("adult switch hides a recovered operation receipt before effects and leaves the new owner's sibling readable", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("consumed");
  const otherAdultID = "adult-synth-f23-other-owner";
  const otherCompartmentID = id("fcomp", "8");
  const otherSiblingID = id("fitem", "9");
  const otherTitle = "SYNTHETIC_OTHER_PRIVATE_SIBLING";
  const otherBody = "Synthetic separate owner sibling remains readable.";
  const otherSourceRef = data.sibling.source_ref;
  const otherSibling = { ...data.sibling, id: otherSiblingID, compartment_id: otherCompartmentID,
    title: otherTitle, body: otherBody, content_sha256: digest(otherTitle, otherBody) };
  const { body, updated_at, source_id, source_ref, source_sha256, citation_start_byte,
    citation_end_byte, citation_quote_sha256, citation_sha256, ...otherSummary } = otherSibling;
  const otherOverview = { ...data.overview, adult_id: otherAdultID, compartment_id: otherCompartmentID,
    revision: 1, sync_cursor: 0, items: [otherSummary], devices: [] };
  const otherReads = [];
  const fetcher = async (path, init = {}) => {
    if (String(path) === `${api}/compartments/${otherCompartmentID}/items/${otherSiblingID}`) {
      otherReads.push({ path: String(path), method: init.method });
      return Response.json({ contract_version: "bhg.family-sharing.v1", item: otherSibling, access: "owner_compartment" });
    }
    return data.fetcher(path, init);
  };
  const panel = mountedPanel(data.overview, fetcher);
  t.after(() => panel.dispose());
  await panel.settle();
  let tree = await click(panel, "Recover operation state");
  tree = await settleUntil(panel, /Recovered committed operation/);
  assert.match(text(tree), /Recovered committed operation/);
  assert.match(text(tree), new RegExp(operationID));

  panel.setOverview(otherOverview);
  tree = panel.render();
  assert.match(text(tree), /Checking the current synthetic adult compartment/);
  assert.doesNotMatch(text(tree), new RegExp(operationID));
  assert.doesNotMatch(text(tree), /Recovered committed operation|SYNTHETIC_UNAPPLIED_TITLE/);
  tree = await panel.settle();
  assert.doesNotMatch(text(tree), new RegExp(operationID));
  select(tree, "Exact owner item").props.onChange({ target: { value: otherSiblingID } });
  tree = await click(panel, "Read exact owner item");
  assert.match(text(tree), /SYNTHETIC_OTHER_PRIVATE_SIBLING \| v1 \|/);
  assert.match(text(tree), new RegExp(otherSourceRef));
  assert.doesNotMatch(text(tree), /Recovered committed operation|SYNTHETIC_UNAPPLIED_TITLE/);
  assert.deepEqual(otherReads, [{ path: `${api}/compartments/${otherCompartmentID}/items/${otherSiblingID}`,
    method: "GET" }]);
  assert.ok(data.calls.every((call) => call.method === "GET"));
});

test("new owner revision and requester revocation hide the recovered receipt until exact fresh reads", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("consumed");
  let currentOverview = data.overview;
  const fetcher = async (path, init = {}) => {
    if (String(path) === `${api}/me`) {
      await data.fetcher(path, init);
      return Response.json(currentOverview);
    }
    return data.fetcher(path, init);
  };
  const panel = mountedPanel(data.overview, fetcher);
  t.after(() => panel.dispose());
  await panel.settle();
  let tree = await click(panel, "Recover operation state");
  tree = await settleUntil(panel, /Recovered committed operation/);
  assert.match(text(tree), /Recovered committed operation/);
  assert.match(text(tree), new RegExp(operationID));

  currentOverview = { ...data.overview, revision: data.overview.revision + 1,
    devices: data.overview.devices.map((device) => device.id === requesterID
      ? { ...device, state: "revoked", revoked_at: new Date().toISOString() } : device) };
  panel.setOverview(currentOverview);
  tree = panel.render();
  assert.doesNotMatch(text(tree), /Recovered committed operation/,
    "the prior receipt cannot survive a newer owner revision and device revocation");
  assert.equal(nodes(tree, (node) => node.type === "button" &&
    ["Approve exact action", "Execute approved sync", "Cancel exact challenge"].includes(text(node))).length, 0);
  assert.equal(data.calls.filter((call) => call.method === "POST").length, 0);
  tree = await panel.settle();
  assert.match(text(tree), /owner revision advanced after this operation readback/i);
  assert.doesNotMatch(text(tree), /Recovered committed operation/);

  tree = await click(panel, "Recover operation state");
  tree = await settleUntil(panel, /requester device record is revoked/i);
  assert.match(text(tree), /requester device record is revoked/i);
  assert.doesNotMatch(text(tree), /Recovered committed operation/);
  assert.equal(data.calls.filter((call) => call.route.includes("/devices/") &&
    call.route.includes("/operations/")).length, 1,
  "the revoked requester cannot read another operation receipt");
  select(tree, "Exact owner item").props.onChange({ target: { value: siblingID } });
  tree = await click(panel, "Read exact owner item");
  tree = await settleUntil(panel, new RegExp(data.sibling.source_ref));
  assert.match(text(tree), /SYNTHETIC_PRIVATE_SIBLING \| v1 \|/);
  assert.match(text(tree), new RegExp(data.sibling.source_ref));
  assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
  assert.doesNotMatch(text(tree), /Recovered committed operation/);
  assert.ok(data.calls.every((call) => call.method === "GET"));
});

test("late operation receipt after requester revocation stays hidden until fresh scoped recovery", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("consumed");
  const mountedOverview = structuredClone(data.overview); // Parent has not yet received the later revocation.
  let receiptReads = 0;
  let lateReceiptWaiting = false;
  let releaseLateReceipt;
  const lateReceipt = new Promise((resolve) => { releaseLateReceipt = resolve; });
  const fetcher = async (path, init = {}) => {
    const response = await data.fetcher(path, init);
    if (String(path) === `${api}/devices/${requesterID}/operations/${operationID}` && ++receiptReads === 2) {
      lateReceiptWaiting = true;
      await lateReceipt; // The second receipt body was captured before revocation.
    }
    return response;
  };
  const panel = mountedPanel(mountedOverview, fetcher);
  t.after(() => { releaseLateReceipt(); panel.dispose(); });
  await panel.settle();
  let tree = await click(panel, "Recover operation state");
  tree = await settleUntil(panel, /Recovered committed operation/);
  assert.match(text(tree), /Recovered committed operation/);
  assert.equal(receiptReads, 1);

  button(tree, "Recover operation state").props.onClick();
  await settleUntilCondition(panel, () => lateReceiptWaiting);
  assert.equal(lateReceiptWaiting, true);
  assert.doesNotMatch(text(panel.render()), /Recovered committed operation/,
    "the earlier receipt is hidden while a new exact GET is unresolved");
  data.overview.revision += 1;
  data.overview.devices = data.overview.devices.map((device) => device.id === requesterID
    ? { ...device, state: "revoked", revoked_at: new Date().toISOString() } : device);
  releaseLateReceipt();
  tree = await settleUntil(panel, /owner or device changed during operation receipt readback/i);
  assert.doesNotMatch(text(tree), /Recovered committed operation|SYNTHETIC_UNAPPLIED_TITLE|Action SHA-256/,
    "the late pre-revocation receipt must not be published under the old parent overview");
  assert.match(text(tree), /owner or device changed during operation receipt readback/i);
  assert.equal(data.calls.filter((call) => call.method === "POST").length, 0);
  assert.ok(data.calls.some((call, index) => call.route === `${api}/me` &&
    index > data.calls.findLastIndex((entry) => entry.route === `${api}/devices/${requesterID}/operations/${operationID}`)),
  "a final owner GET must follow the delayed receipt before any readback is shown");

  panel.setOverview(structuredClone(data.overview));
  // Flush the mounted component's owner-generation effect before capturing a
  // callback for the new overview; otherwise the test invokes the stale frame.
  await panel.settle();
  tree = await click(panel, "Recover operation state");
  tree = await settleUntil(panel, /requester device record is revoked/i);
  assert.match(text(tree), /requester device record is revoked/i);
  assert.doesNotMatch(text(tree), /Recovered committed operation/);
  select(tree, "Exact owner item").props.onChange({ target: { value: siblingID } });
  tree = await click(panel, "Read exact owner item");
  assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
  assert.ok(data.calls.every((call) => call.method === "GET"));
});

test("late approval confirmation after device revocation needs exact GET before execution is shown", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("pending");
  data.overview.devices = data.priorOverview.devices.map((device) => ({ ...device }));
  const mountedOverview = structuredClone(data.overview);
  let postWaiting = false;
  let releasePost;
  const postGate = new Promise((resolve) => { releasePost = resolve; });
  const fetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    if (route === `${api}/device-approvals/${approvalID}/approve` && method === "POST") {
      data.calls.push({ route, method, init });
      data.approval.state = "approved";
      const accepted = structuredClone(data.approval);
      postWaiting = true;
      await postGate; // The approved response was captured before device revocation.
      return Response.json({ contract_version: "bhg.family-device-approval.v1", approval: accepted });
    }
    return data.fetcher(path, init);
  };
  const panel = mountedPanel(mountedOverview, fetcher);
  t.after(() => { releasePost(); panel.dispose(); });
  await panel.settle();
  let tree = await click(panel, "Recover operation state");
  assert.match(text(tree), /Challenge pending/);
  const confirmation = nodes(tree, (node) => node.type === "label" &&
    text(node).includes("Designated synthetic approver record reviewed this action digest"))[0];
  assert.ok(confirmation);
  nodes(confirmation, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
  button(panel.render(), "Approve exact action").props.onClick();
  await panel.settle();
  assert.equal(postWaiting, true);

  data.overview.revision += 1;
  data.overview.devices = data.overview.devices.map((device) => device.id === approverID
    ? { ...device, state: "revoked", revoked_at: new Date().toISOString() } : device);
  data.approval.state = "revoked";
  data.approval.revoked_at = new Date().toISOString();
  releasePost();
  tree = await panel.settle();
  assert.doesNotMatch(text(tree), /Challenge approved|Execute approved sync/,
    "the old approved response cannot enable execution after revocation");
  assert.match(text(tree), /Challenge revoked|recover this exact operation by GET/i);
  assert.equal(data.calls.filter((call) => call.method === "POST").length, 1,
    "only the original approval POST was sent");

  panel.setOverview(structuredClone(data.overview));
  tree = await click(panel, "Recover operation state");
  assert.match(text(tree), /Challenge revoked/);
  assert.doesNotMatch(text(tree), /Execute approved sync/);
  select(tree, "Exact owner item").props.onChange({ target: { value: siblingID } });
  tree = await click(panel, "Read exact owner item");
  assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
  assert.equal(data.calls.filter((call) => call.method === "POST").length, 1);
});

test("lost approval response locks the reviewed action until exact GET recovery", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("pending");
  data.overview.devices = data.priorOverview.devices.map((device) => ({ ...device }));
  const fetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    if (route === `${api}/device-approvals/${approvalID}/approve` && method === "POST") {
      data.calls.push({ route, method, init });
      data.approval.state = "approved";
      throw new Error("synthetic accepted approval response lost");
    }
    return data.fetcher(path, init);
  };
  const panel = mountedPanel(structuredClone(data.overview), fetcher);
  t.after(() => panel.dispose());
  await panel.settle();
  let tree = await click(panel, "Recover operation state");
  assert.match(text(tree), /Challenge pending/);
  const confirmation = nodes(tree, (node) => node.type === "label" &&
    text(node).includes("Designated synthetic approver record reviewed this action digest"))[0];
  assert.ok(confirmation);
  nodes(confirmation, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
  tree = await click(panel, "Approve exact action");
  assert.match(text(tree), /write may have reached BHG/i);
  assert.doesNotMatch(text(tree), /Challenge pending|Approve exact action|Execute approved sync/,
    "unknown approval outcome cannot retain a replayable confirmation");
  assert.equal(data.calls.filter((call) => call.method === "POST").length, 1);

  tree = await click(panel, "Recover operation state");
  assert.match(text(tree), /Challenge approved/);
  assert.equal(data.calls.filter((call) => call.method === "POST").length, 1,
    "manual operation recovery uses only GET and does not replay approval");
  select(tree, "Exact owner item").props.onChange({ target: { value: siblingID } });
  tree = await click(panel, "Read exact owner item");
  assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
});

test("lost cancellation response locks the challenge until exact GET recovery", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("pending");
  data.overview.devices = data.priorOverview.devices.map((device) => ({ ...device }));
  const fetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    if (route === `${api}/device-approvals/${approvalID}/revoke` && method === "POST") {
      data.calls.push({ route, method, init });
      data.approval.state = "revoked";
      data.approval.revoked_at = new Date().toISOString();
      throw new Error("synthetic accepted cancellation response lost");
    }
    return data.fetcher(path, init);
  };
  const panel = mountedPanel(structuredClone(data.overview), fetcher);
  t.after(() => panel.dispose());
  await panel.settle();
  let tree = await click(panel, "Recover operation state");
  assert.match(text(tree), /Challenge pending/);
  const confirmation = nodes(tree, (node) => node.type === "label" &&
    text(node).includes("Cancel this exact synthetic challenge"))[0];
  assert.ok(confirmation);
  nodes(confirmation, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
  tree = await click(panel, "Cancel exact challenge");
  assert.match(text(tree), /write may have reached BHG/i);
  assert.doesNotMatch(text(tree), /Challenge pending|Cancel exact challenge|Approve exact action/,
    "unknown cancellation outcome cannot retain a replayable confirmation");
  assert.equal(data.calls.filter((call) => call.method === "POST").length, 1);

  tree = await click(panel, "Recover operation state");
  assert.match(text(tree), /Challenge revoked/);
  assert.equal(data.calls.filter((call) => call.method === "POST").length, 1,
    "manual operation recovery must not replay cancellation");
  select(tree, "Exact owner item").props.onChange({ target: { value: siblingID } });
  tree = await click(panel, "Read exact owner item");
  assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
});

test("lost execution response locks replay and recovers only the exact operation receipt by GET", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("approved");
  data.overview.devices = data.priorOverview.devices.map((device) => ({ ...device }));
  const fetcher = async (path, init = {}) => {
    const route = String(path);
    const method = init.method ?? "GET";
    if (route === `${api}/device-approvals/${approvalID}/execute` && method === "POST") {
      data.calls.push({ route, method, init });
      data.approval.state = "consumed";
      data.approval.consumed_at = new Date().toISOString();
      data.overview.revision += 1;
      data.overview.sync_cursor = 1;
      data.overview.items[0] = { ...data.overview.items[0], version: 2,
        title: data.approval.proposed_title,
        content_sha256: digest(data.approval.proposed_title, data.approval.proposed_body) };
      data.overview.devices = data.overview.devices.map((device) => device.id === requesterID
        ? { ...device, cursor: 1 } : device);
      throw new Error("synthetic accepted execution response lost");
    }
    return data.fetcher(path, init);
  };
  const panel = mountedPanel(structuredClone(data.overview), fetcher);
  t.after(() => panel.dispose());
  await panel.settle();
  let tree = await click(panel, "Recover operation state");
  tree = await settleUntil(panel, /Challenge approved/);
  assert.match(text(tree), /Challenge approved/);
  const confirmation = nodes(tree, (node) => node.type === "label" &&
    text(node).includes("Requester record reviewed the approved exact action"))[0];
  assert.ok(confirmation);
  nodes(confirmation, (node) => node.type === "input")[0].props.onChange({ target: { checked: true } });
  tree = await click(panel, "Execute approved sync");
  assert.match(text(tree), /write may have reached BHG/i);
  assert.doesNotMatch(text(tree), /Challenge approved|Execute approved sync|Cancel exact challenge/,
    "unknown execution outcome cannot retain a replayable confirmation");
  assert.equal(data.calls.filter((call) => call.method === "POST").length, 1);

  tree = await click(panel, "Recover operation state");
  tree = await settleUntil(panel, /Challenge consumed/);
  assert.match(text(tree), /Challenge consumed/);
  assert.match(text(tree), /Recovered committed operation/);
  assert.equal(data.calls.filter((call) => call.method === "POST").length, 1,
    "manual operation recovery must not replay execution");
  select(tree, "Exact owner item").props.onChange({ target: { value: siblingID } });
  tree = await click(panel, "Read exact owner item");
  tree = await settleUntil(panel, new RegExp(data.sibling.citation_sha256));
  assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
});

test("late pending approval from a prior owner session cannot revive a revoked challenge after return", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("pending");
  data.overview.devices = data.priorOverview.devices.map((device) => ({ ...device }));
  let releaseOldApproval;
  let oldApprovalWaiting = false;
  const oldApproval = new Promise((resolve) => { releaseOldApproval = resolve; });
  const fetcher = async (path, init = {}) => {
    const response = await data.fetcher(path, init);
    if (String(path) === `${api}/device-approvals/operations/${operationID}` && !oldApprovalWaiting) {
      oldApprovalWaiting = true;
      await oldApproval; // Response body was captured while the challenge was pending.
    }
    return response;
  };
  const panel = mountedPanel(data.overview, fetcher);
  t.after(() => { releaseOldApproval(); panel.dispose(); });
  await panel.settle();
  button(panel.render(), "Recover operation state").props.onClick();
  await panel.settle();
  assert.equal(oldApprovalWaiting, true);

  const otherOverview = { ...data.overview, adult_id: "adult-synth-f23-other-owner",
    compartment_id: id("fcomp", "8"), revision: 1, items: [], devices: [] };
  panel.setOverview(otherOverview);
  let tree = await panel.settle();
  assert.doesNotMatch(text(tree), /SYNTHETIC_UNAPPLIED_TITLE|Challenge pending|Approve exact action/);
  data.approval.state = "revoked";
  data.approval.revoked_at = new Date().toISOString();
  panel.setOverview(data.overview); // Same adult and revision, but a new owner session.
  tree = await panel.settle();
  assert.doesNotMatch(text(tree), /Challenge pending|SYNTHETIC_UNAPPLIED_TITLE/);

  releaseOldApproval();
  tree = await panel.settle();
  assert.doesNotMatch(text(tree), /Challenge pending|SYNTHETIC_UNAPPLIED_TITLE/,
    "the old pending response must not become the returned owner's current action");
  assert.equal(nodes(tree, (node) => node.type === "button" &&
    ["Approve exact action", "Execute approved sync", "Cancel exact challenge"].includes(text(node))).length, 0);

  tree = await click(panel, "Recover operation state");
  assert.match(text(tree), /Challenge revoked/);
  assert.equal(nodes(tree, (node) => node.type === "button" &&
    ["Approve exact action", "Execute approved sync"].includes(text(node))).length, 0);
  select(tree, "Exact owner item").props.onChange({ target: { value: siblingID } });
  tree = await click(panel, "Read exact owner item");
  assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
  assert.equal(data.target.version, 1);
  assert.ok(data.calls.every((call) => call.method === "GET"), "no stale approval or sync write was sent");
});

test("revoked-device refresh can recover while an older operation read is still pending", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("pending");
  data.overview.revision = data.priorOverview.revision;
  data.overview.devices = data.priorOverview.devices.map((device) => ({ ...device }));
  let releaseOldRead;
  let releaseFreshRead;
  const oldRead = new Promise((resolve) => { releaseOldRead = resolve; });
  const freshRead = new Promise((resolve) => { releaseFreshRead = resolve; });
  let approvalReads = 0;
  const fetcher = async (path, init = {}) => {
    const response = await data.fetcher(path, init);
    if (String(path) === `${api}/device-approvals/operations/${operationID}`) {
      approvalReads += 1;
      if (approvalReads === 1) await oldRead; // Pending response captured before revocation.
      if (approvalReads === 2) await freshRead;
    }
    return response;
  };
  const panel = mountedPanel(data.overview, fetcher);
  t.after(() => { releaseOldRead(); releaseFreshRead(); panel.dispose(); });
  await panel.settle();
  button(panel.render(), "Recover operation state").props.onClick();
  await panel.settle();
  assert.equal(approvalReads, 1);

  data.overview.revision = 4;
  data.overview.devices = data.overview.devices.map((device) => device.id === approverID
    ? { ...device, state: "revoked", revoked_at: new Date().toISOString() } : device);
  data.approval.state = "revoked";
  data.approval.revoked_at = new Date().toISOString();
  panel.setOverview({ ...data.overview });
  let tree = await panel.settle();
  assert.doesNotMatch(text(tree), /Challenge pending|SYNTHETIC_UNAPPLIED_TITLE/);
  assert.equal(button(tree, "Recover operation state").props.disabled, false,
    "the stale pending GET must not lock fresh exact recovery after device revocation");

  button(tree, "Recover operation state").props.onClick();
  await panel.settle();
  assert.equal(approvalReads, 2);
  releaseOldRead();
  tree = await panel.settle();
  assert.equal(button(tree, "Recover operation state").props.disabled, true,
    "the old completion must not unlock a newer operation read");
  assert.doesNotMatch(text(tree), /Challenge pending|SYNTHETIC_UNAPPLIED_TITLE/);

  releaseFreshRead();
  tree = await panel.settle();
  assert.match(text(tree), /Challenge revoked/);
  assert.equal(nodes(tree, (node) => node.type === "button" &&
    ["Approve exact action", "Execute approved sync", "Cancel exact challenge"].includes(text(node))).length, 0);
  select(tree, "Exact owner item").props.onChange({ target: { value: siblingID } });
  const expectedSiblingCitation = new RegExp(data.sibling.citation_sha256);
  button(panel.render(), "Read exact owner item").props.onClick();
  tree = await settleUntil(panel, expectedSiblingCitation);
  assert.match(text(tree), expectedSiblingCitation);
  assert.ok(data.calls.every((call) => call.method === "GET"));
});

test("late challenge read cannot attach to a changed item, device, or operation selection", async (t) => {
  for (const selection of ["item", "requester device", "approver device", "operation ID"]) {
    await t.test(selection, async (subtest) => {
      const previousWindow = globalThis.window;
      subtest.after(() => { globalThis.window = previousWindow; });
      globalThis.window = { sessionStorage: retainedOperationTab() };
      const data = fixture("pending");
      data.overview.revision = data.priorOverview.revision;
      data.overview.devices = data.priorOverview.devices.map((device) => ({ ...device }));
      let releaseOldRead;
      const oldRead = new Promise((resolve) => { releaseOldRead = resolve; });
      let readWaiting = false;
      const fetcher = async (path, init = {}) => {
        const response = await data.fetcher(path, init);
        if (String(path) === `${api}/device-approvals/operations/${operationID}` && !readWaiting) {
          readWaiting = true;
          await oldRead; // A prior exact challenge was captured before the selection changed.
        }
        return response;
      };
      const panel = mountedPanel(data.overview, fetcher);
      subtest.after(() => { releaseOldRead(); panel.dispose(); });
      await panel.settle();
      let tree = panel.render();
      let queuedChange;
      let nextValue;
      let originalValue;
      if (selection === "item") {
        const field = select(tree, "Exact owner item");
        queuedChange = field.props.onChange;
        originalValue = field.props.value;
        nextValue = siblingID;
      } else if (selection === "requester device") {
        const field = select(tree, "Requester synthetic record");
        queuedChange = field.props.onChange;
        originalValue = field.props.value;
        nextValue = approverID;
      } else if (selection === "approver device") {
        const field = select(tree, "Approver synthetic record");
        queuedChange = field.props.onChange;
        originalValue = field.props.value;
        nextValue = requesterID;
      } else {
        const operationLabel = nodes(tree, (node) => node.type === "label" && text(node).startsWith("Exact operation ID"))[0];
        assert.ok(operationLabel);
        const field = nodes(operationLabel, (node) => node.type === "input")[0];
        queuedChange = field.props.onChange;
        originalValue = field.props.value;
        nextValue = id("fsyncop", "9");
      }
      button(tree, "Recover operation state").props.onClick();
      await panel.settle();
      assert.equal(readWaiting, true);
      queuedChange({ target: { value: nextValue } }); // Queued from the preceding enabled frame.
      tree = panel.render();
      assert.doesNotMatch(text(tree), /SYNTHETIC_UNAPPLIED_TITLE|Challenge pending/);
      queuedChange({ target: { value: originalValue } }); // Returning to the same values cannot revive the old read.

      releaseOldRead();
      tree = await panel.settle();
      assert.doesNotMatch(text(tree), /SYNTHETIC_UNAPPLIED_TITLE|Challenge pending|Approve exact action|Cancel exact challenge/,
        "a late prior selection cannot supply a new actionable challenge");
      assert.equal(button(tree, "Recover operation state").props.disabled, false,
        "a fresh manual GET remains available for the current operation selection");
      tree = await click(panel, "Recover operation state");
      tree = await settleUntil(panel, /Challenge pending/);
      assert.match(text(tree), /Challenge pending/);
      assert.equal(button(tree, "Approve exact action").props.disabled, true,
        "a fresh exact GET still requires a new explicit confirmation");
      if (selection !== "operation ID") {
        queuedChange({ target: { value: nextValue } });
        tree = await click(panel, "Recover operation state");
        tree = await settleUntil(panel, /selected item or device differs from this exact operation/i);
        assert.match(text(tree), /selected item or device differs from this exact operation/i);
        assert.doesNotMatch(text(tree), /SYNTHETIC_UNAPPLIED_TITLE|Challenge pending|Approve exact action/);
      }
      select(tree, "Exact owner item").props.onChange({ target: { value: siblingID } });
      tree = await click(panel, "Read exact owner item");
      tree = await settleUntil(panel, new RegExp(data.sibling.citation_sha256));
      assert.match(text(tree), new RegExp(data.sibling.citation_sha256),
        "the separate cited owner sibling remains readable after the challenge is hidden");
      assert.ok(data.calls.every((call) => call.method === "GET"));
    });
  }
});

test("late exact owner-item read after an owner switch needs a fresh review", async (t) => {
  const previousWindow = globalThis.window;
  t.after(() => { globalThis.window = previousWindow; });
  globalThis.window = { sessionStorage: retainedOperationTab() };
  const data = fixture("revoked");
  let releaseOldItem;
  let oldItemWaiting = false;
  const oldItem = new Promise((resolve) => { releaseOldItem = resolve; });
  const fetcher = async (path, init = {}) => {
    const response = await data.fetcher(path, init);
    if (String(path) === `${api}/compartments/${compartmentID}/items/${siblingID}` && !oldItemWaiting) {
      oldItemWaiting = true;
      await oldItem;
    }
    return response;
  };
  const panel = mountedPanel(data.overview, fetcher);
  t.after(() => { releaseOldItem(); panel.dispose(); });
  await panel.settle();
  select(panel.render(), "Exact owner item").props.onChange({ target: { value: siblingID } });
  button(panel.render(), "Read exact owner item").props.onClick();
  await panel.settle();
  assert.equal(oldItemWaiting, true);

  const otherOverview = { ...data.overview, adult_id: "adult-synth-f23-other-owner",
    compartment_id: id("fcomp", "8"), revision: 1, items: [], devices: [] };
  panel.setOverview(otherOverview);
  let tree = await panel.settle();
  assert.doesNotMatch(text(tree), new RegExp(data.sibling.source_ref));
  panel.setOverview(data.overview);
  tree = await panel.settle();
  assert.doesNotMatch(text(tree), new RegExp(data.sibling.source_ref));

  releaseOldItem();
  tree = await panel.settle();
  assert.doesNotMatch(text(tree), new RegExp(data.sibling.source_ref),
    "a prior session item response must not become current because the owner returned at the same revision");
  tree = await click(panel, "Read exact owner item");
  tree = await settleUntil(panel, new RegExp(data.sibling.source_ref));
  assert.match(text(tree), new RegExp(data.sibling.source_ref));
  assert.match(text(tree), new RegExp(data.sibling.citation_sha256));
  assert.ok(data.calls.every((call) => call.method === "GET"));
});
