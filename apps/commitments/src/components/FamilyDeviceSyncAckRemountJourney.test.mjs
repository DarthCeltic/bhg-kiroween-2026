import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let family;
let recovery;
let mountedVite;
let mountedRecovery;

const mountedReactPlugin = {
  name: "family-ack-recovery-mounted-react",
  enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0family-ack-recovery-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0family-ack-recovery-jsx";
    return null;
  },
  load(source) {
    if (source === "\0family-ack-recovery-react") return [
      "const host = () => globalThis.__familyAckRecoveryHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
      "export function lazy() { return () => null; }",
      "export function Suspense({ children }) { return children ?? null; }",
    ].join("\n");
    if (source === "\0family-ack-recovery-jsx") return [
      "export const Fragment = Symbol.for('react.fragment');",
      "const element = (type, props, key) => ({ type, props: props || {}, key });",
      "export const jsx = element; export const jsxs = element; export const jsxDEV = element;",
    ].join("\n");
    return null;
  },
};

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
  recovery = await vite.ssrLoadModule("/src/components/FamilyDeviceSyncAckReloadRecovery.tsx");
  mountedVite = await createServer({
    configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    ssr: { noExternal: true }, server: { middlewareMode: true, ws: false }, plugins: [mountedReactPlugin],
  });
  mountedRecovery = await mountedVite.ssrLoadModule("/src/components/FamilyDeviceSyncAckReloadRecovery.tsx");
});
after(async () => {
  await mountedVite?.close();
  await vite?.close();
  delete globalThis.__familyAckRecoveryHookHost;
});

const api = "/api/v1/family-sharing/v1";
const id = (prefix, character) => `${prefix}_${character.repeat(32)}`;
const ownerID = "adult-synth-ack-remount-owner";
const siblingAdultID = "adult-synth-ack-remount-sibling";
const ownerCompartment = id("fcomp", "a");
const siblingCompartment = id("fcomp", "b");
const deviceID = id("fdevice", "c");
const ownerItemID = id("fitem", "d");
const siblingItemID = id("fitem", "e");
const eventID = id("fdevsync", "f");
const operationID = id("fsyncop", "1");
const batchDigest = "2".repeat(64);
const at = "2026-11-08T03:00:00Z";
const itemDigest = (item) => createHash("sha256").update(`${item.title}\0${item.body}`).digest("hex");
const summary = ({ id, compartment_id, title, content_sha256, version, created_at }) =>
  ({ id, compartment_id, title, content_sha256, version, created_at });
const json = (value, status = 200) => Response.json(value, { status });

function fixture() {
  const ownerItem = {
    id: ownerItemID, compartment_id: ownerCompartment,
    title: "SYNTHETIC_OWNER_SYNC_EVENT", body: "Synthetic owner event wording stays outside tab storage.",
    version: 2, created_at: at, updated_at: at,
  };
  ownerItem.content_sha256 = itemDigest(ownerItem);
  const siblingItem = {
    id: siblingItemID, compartment_id: siblingCompartment,
    title: "SYNTHETIC_SIBLING_PRIVATE_ITEM", body: "Synthetic sibling compartment remains private.",
    version: 1, created_at: at, updated_at: at,
  };
  siblingItem.content_sha256 = itemDigest(siblingItem);
  const device = {
    id: deviceID, adult_id: ownerID, compartment_id: ownerCompartment,
    label: "Synthetic remount device", state: "active", cursor: 0, created_at: at,
  };
  const base = {
    contract_version: family.familySharingContractVersion,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified",
    device_pairing: "not_qualified",
    incoming_invitations: [], outgoing_invitations: [], incoming_grants: [], outgoing_grants: [],
  };
  return {
    ownerItem, siblingItem, posts: 0, ackReceipt: null,
    owner: { ...base, adult_id: ownerID, compartment_id: ownerCompartment, revision: 7,
      sync_cursor: 1, items: [summary(ownerItem)], devices: [device] },
    sibling: { ...base, adult_id: siblingAdultID, compartment_id: siblingCompartment,
      revision: 1, sync_cursor: 0, items: [summary(siblingItem)], devices: [] },
    event: { event_id: eventID, adult_id: ownerID, device_id: deviceID,
      operation_id: operationID, cursor: 1, item: ownerItem, occurred_at: at },
    operationReceipt: {
      contract_version: family.familyDeviceSyncContractVersion, operation_id: operationID,
      device_id: deviceID, item_id: ownerItemID, base_version: 1, item_version: 2,
      cursor: 1, content_sha256: ownerItem.content_sha256, committed_at: at,
    },
  };
}

function tabStorage() {
  const entries = new Map();
  return {
    getItem(key) { return entries.get(key) ?? null; },
    setItem(key, value) { entries.set(key, String(value)); },
    removeItem(key) { entries.delete(key); },
    entries,
  };
}

function sameDependencies(left, right) {
  return Array.isArray(left) && Array.isArray(right) && left.length === right.length &&
    left.every((value, index) => Object.is(value, right[index]));
}

function resolveTree(node) {
  if (node == null || typeof node !== "object") return node;
  if (Array.isArray(node)) return node.map(resolveTree);
  if (node.type === Symbol.for("react.fragment")) return resolveTree(node.props?.children);
  if (typeof node.type === "function") return resolveTree(node.type(node.props ?? {}));
  return { ...node, props: { ...node.props, children: resolveTree(node.props?.children) } };
}

function mountedPanel(client, storage) {
  const slots = [];
  let cursor = 0;
  let effects = [];
  let currentStorage = storage;
  const host = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => {
        slots[index].value = typeof next === "function" ? next(slots[index].value) : next;
      }];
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
      globalThis.__familyAckRecoveryHookHost = host;
      return resolveTree(mountedRecovery.FamilyDeviceSyncAckReloadRecovery({ client, storage: currentStorage }));
    },
    setStorage(next) { currentStorage = next; },
    async runEffects() {
      const pending = effects;
      effects = [];
      for (const effect of pending) effect();
      await settle();
    },
  };
  return host;
}

async function settle() {
  for (let turn = 0; turn < 10; turn += 1) await new Promise((resolve) => setImmediate(resolve));
}

function nodes(root, predicate, found = []) {
  if (root == null || typeof root !== "object") return found;
  if (Array.isArray(root)) { root.forEach((child) => nodes(child, predicate, found)); return found; }
  if (predicate(root)) found.push(root);
  nodes(root.props?.children, predicate, found);
  return found;
}

function textContent(node) {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(textContent).join("");
  return textContent(node.props?.children);
}

function control(tree, label) {
  const found = nodes(tree, (node) => node.type === "button" && textContent(node) === label)[0];
  assert.ok(found, `missing ${label} button`);
  return found;
}

function reviewCheckbox(tree) {
  const label = nodes(tree, (node) => node.type === "label" &&
    textContent(node).includes("I reviewed this exact adult, device, cursor range"))[0];
  assert.ok(label, "missing exact acknowledgement review label");
  const checkbox = nodes(label, (node) => node.type === "input" && node.props.type === "checkbox")[0];
  assert.ok(checkbox, "missing exact acknowledgement review checkbox");
  return checkbox;
}

// A small synthetic service snapshot is serialized between instances. The real
// SQLCipher reopen and exact GET contract are covered by tagged API tests.
function service(state, loseFirstAckResponse = false, commitFirstAck = true) {
  const requests = [];
  const fetchFor = (session) => async (input, init = {}) => {
    const url = new URL(String(input), "https://bhg.test");
    const method = init.method ?? "GET";
    requests.push({ session, method, path: url.pathname, query: url.searchParams, init });
    if (url.pathname === `${api}/me` && method === "GET")
      return json(session === "sibling" ? state.sibling : state.owner);
    if (url.pathname === `${api}/compartments/${siblingCompartment}/items/${siblingItemID}` && method === "GET")
      return session === "sibling" ? json({ contract_version: family.familySharingContractVersion,
        item: state.siblingItem, access: "owner_compartment" }) : json({ error: "not found" }, 404);
    if (url.pathname === `${api}/devices/${deviceID}/changes` && method === "GET" && session === "owner") {
      const current = state.owner.devices[0];
      if (current.state !== "active") return json({ error: "device revoked" }, 410);
      return json({ contract_version: family.familyDeviceSyncContractVersion, device: current,
        after_cursor: current.cursor, next_cursor: 1, batch_sha256: batchDigest,
        events: [state.event] });
    }
    if (url.pathname === `${api}/devices/${deviceID}/operations/${operationID}` && method === "GET" && session === "owner")
      return json({ contract_version: family.familyDeviceSyncContractVersion, receipt: state.operationReceipt });
    if (url.pathname === `${api}/devices/${deviceID}/ack` && session === "owner") {
      if (method === "POST") {
        const submitted = JSON.parse(init.body);
        assert.deepEqual(submitted, {
          contract_version: family.familyDeviceSyncContractVersion,
          after_cursor: 0, next_cursor: 1, batch_sha256: batchDigest, confirm_exact_batch: true,
        });
        assert.equal(state.posts, 0, "the service must receive only the first exact acknowledgement");
        state.posts += 1;
        if (!commitFirstAck) throw new Error("synthetic ACK response lost before commit");
        const nextDevice = { ...state.owner.devices[0], cursor: 1 };
        state.owner = { ...state.owner, revision: 8, devices: [nextDevice] };
        state.ackReceipt = {
          adult_id: ownerID, device_id: deviceID, compartment_id: ownerCompartment,
          after_cursor: 0, next_cursor: 1, batch_sha256: batchDigest,
          acknowledged_at: at, no_op: false,
        };
        if (loseFirstAckResponse) throw new Error("synthetic accepted ACK response lost");
        return json({ contract_version: family.familyDeviceSyncContractVersion,
          device: nextDevice, receipt: state.ackReceipt, replayed: false });
      }
      if (method === "GET") {
        const exact = url.searchParams.get("contract_version") === family.familyDeviceSyncContractVersion &&
          url.searchParams.get("compartment_id") === ownerCompartment &&
          url.searchParams.get("after_cursor") === "0" && url.searchParams.get("next_cursor") === "1" &&
          url.searchParams.get("batch_sha256") === batchDigest;
        if (!exact || !state.ackReceipt || state.owner.devices[0].state !== "active")
          return json({ error: "not found" }, 404);
        return json({ contract_version: family.familyDeviceSyncContractVersion,
          device: state.owner.devices[0], receipt: state.ackReceipt, replayed: true });
      }
    }
    return json({ error: "not found" }, 404);
  };
  return { state, requests, fetchFor };
}

async function uncertainAck(commitFirstAck = true) {
  const storage = tabStorage();
  const original = service(fixture(), true, commitFirstAck);
  const client = recovery.createFamilyDeviceSyncAckRecoveryClient(original.fetchFor("owner"));
  const reviewed = await recovery.prepareFamilyDeviceSyncAckIntent(deviceID, client, storage);
  assert.equal(reviewed.intent.events[0].operation_id, operationID);
  const uncertain = await recovery.confirmFamilyDeviceSyncAckRecovery(
    reviewed.intent, reviewed.assessment, true, client, storage);
  assert.equal(uncertain.state, "blocked");
  assert.match(uncertain.message, /uncertain/);
  assert.equal(original.state.posts, 1);
  const saved = storage.getItem("bhg.family-device-sync.ack-recovery.v1");
  assert.match(saved, new RegExp(operationID));
  assert.equal(JSON.parse(saved).request_dispatched, true);
  assert.equal(JSON.parse(saved).request_base_revision, 7);
  assert.doesNotMatch(saved, /SYNTHETIC_OWNER_SYNC_EVENT|Synthetic owner event wording|"body"\s*:/);
  return { storage, persisted: JSON.parse(JSON.stringify(original.state)) };
}

test("uncertain ACK remount recovers exact operation and receipt through GET without a second POST", async () => {
  const { storage, persisted } = await uncertainAck();
  const restarted = service(persisted);
  const ownerFetch = restarted.fetchFor("owner");
  const client = recovery.createFamilyDeviceSyncAckRecoveryClient(ownerFetch);
  const remounted = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
  assert.equal(remounted.assessment.state, "replay_ready");
  assert.equal(remounted.intent.events[0].operation_id, operationID);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  const review = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment: remounted.assessment, confirmed: true, disabled: false, readOnlyReceiptAvailable: true,
    onConfirm() {}, onRefresh() {},
  }));
  assert.match(review, /Request exact prior receipt/);
  assert.match(review, new RegExp(operationID));
  assert.doesNotMatch(review, /Synthetic owner event wording/);

  const operation = await family.readSyntheticFamilyDeviceSyncReceipt(
    remounted.overview.devices[0], operationID, ownerItemID, 1, ownerFetch);
  assert.deepEqual(operation, persisted.operationReceipt);
  const recovered = await recovery.confirmFamilyDeviceSyncAckRecovery(
    remounted.intent, remounted.assessment, true, client, storage);
  assert.equal(recovered.state, "receipt_recovered");
  assert.equal(recovered.replayed, true);
  assert.deepEqual(recovered.receipt, persisted.ackReceipt);
  assert.equal(storage.getItem("bhg.family-device-sync.ack-recovery.v1"), null);
  assert.equal(restarted.state.posts, 1);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  assert.equal(restarted.requests.filter(({ path }) => path.endsWith(`/operations/${operationID}`)).length, 1);
  const receiptReads = restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`));
  assert.equal(receiptReads.length, 1);
  assert.equal(receiptReads[0].method, "GET");
  assert.equal(receiptReads[0].init.cache, "no-store");
  assert.equal(restarted.state.owner.revision, 8);
  assert.equal(restarted.state.owner.devices[0].cursor, 1);

  const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
    restarted.fetchFor("sibling"));
  assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
  await assert.rejects(family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID, ownerFetch),
    (error) => error instanceof family.FamilySharingError && error.status === 404);
  assert.deepEqual(restarted.state.sibling, persisted.sibling);
});

test("lost ACK before commit remounts as UNKNOWN and performs only exact receipt GET", async () => {
  const { storage, persisted } = await uncertainAck(false);
  const restarted = service(persisted);
  const client = recovery.createFamilyDeviceSyncAckRecoveryClient(restarted.fetchFor("owner"));
  const remounted = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
  assert.equal(remounted.assessment.state, "replay_ready");
  assert.equal(remounted.assessment.current_cursor, 0);
  assert.equal(remounted.intent.events[0].operation_id, operationID);
  assert.equal(remounted.intent.request_base_revision, 7);
  const markup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment: remounted.assessment, confirmed: true, disabled: false, readOnlyReceiptAvailable: true,
    onConfirm() {}, onRefresh() {},
  }));
  assert.match(markup, /outcome is UNKNOWN/);
  assert.match(markup, /Request exact prior receipt/);
  assert.match(markup, /Saved dispatch revision<\/dt><dd>7/);
  assert.doesNotMatch(markup, /Confirm exact batch acknowledgement/);

  const unknown = await recovery.confirmFamilyDeviceSyncAckRecovery(
    remounted.intent, remounted.assessment, true, client, storage);
  assert.equal(unknown.state, "blocked");
  assert.equal(unknown.receipt, null);
  assert.match(unknown.message, /UNKNOWN/);
  const locked = recovery.lockFamilyDeviceSyncAckReceiptReadback(remounted.intent, unknown.message);
  const lockedMarkup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment: locked, confirmed: true, disabled: false, readOnlyReceiptAvailable: true,
    onConfirm() { throw new Error("UNKNOWN readback cannot dispatch another request before refresh"); }, onRefresh() {},
  }));
  assert.match(lockedMarkup, /Acknowledgement blocked/);
  assert.match(lockedMarkup, /disabled=""/);
  assert.match(lockedMarkup, /outcome remains UNKNOWN/);
  assert.equal(restarted.state.posts, 1);
  const ackRequests = restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`));
  assert.deepEqual(ackRequests.map(({ method }) => method), ["GET"]);
  assert.equal(ackRequests[0].query.get("compartment_id"), ownerCompartment);
  assert.equal(ackRequests[0].query.get("after_cursor"), "0");
  assert.equal(ackRequests[0].query.get("next_cursor"), "1");
  assert.equal(ackRequests[0].query.get("batch_sha256"), batchDigest);
  assert.equal(recovery.readFamilyDeviceSyncAckIntent(storage).intent.request_dispatched, true);
  const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID, restarted.fetchFor("sibling"));
  assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
});

test("expired, unavailable, or mismatched exact receipt remains UNKNOWN without replay", async (t) => {
  for (const cause of ["expired", "unavailable", "mismatched"]) {
    await t.test(cause, async () => {
      const { storage, persisted } = await uncertainAck();
      const restarted = service(persisted);
      const originalFetch = restarted.fetchFor("owner");
      const fetcher = async (input, init) => {
        const url = new URL(String(input), "https://bhg.test");
        if (url.pathname.endsWith(`/devices/${deviceID}/ack`) && init?.method === "GET") {
          restarted.requests.push({ session: "owner", method: "GET", path: url.pathname, query: url.searchParams, init });
          if (cause === "unavailable") throw new Error("synthetic receipt unavailable");
          if (cause === "expired") return json({ error: "synthetic receipt expired" }, 410);
          return json({ contract_version: family.familyDeviceSyncContractVersion,
            device: restarted.state.owner.devices[0], replayed: true,
            receipt: { ...persisted.ackReceipt, batch_sha256: "f".repeat(64) } });
        }
        return originalFetch(input, init);
      };
      const client = recovery.createFamilyDeviceSyncAckRecoveryClient(fetcher);
      const remounted = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
      assert.equal(remounted.assessment.state, "replay_ready");
      const unknown = await recovery.confirmFamilyDeviceSyncAckRecovery(
        remounted.intent, remounted.assessment, true, client, storage);
      assert.equal(unknown.state, "blocked");
      assert.equal(unknown.receipt, null);
      assert.match(unknown.message, /UNKNOWN/);
      assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`))
        .map(({ method }) => method), ["GET"]);
      assert.equal(recovery.readFamilyDeviceSyncAckIntent(storage).intent.request_dispatched, true);
      const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
        restarted.fetchFor("sibling"));
      assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
    });
  }
});

test("checkpoint drift or device revocation after remount blocks receipt replay and retains sibling", async (t) => {
  for (const cause of ["checkpoint drift", "device revoked"]) {
    await t.test(cause, async () => {
      const { storage, persisted } = await uncertainAck();
      const restarted = service(persisted);
      const client = recovery.createFamilyDeviceSyncAckRecoveryClient(restarted.fetchFor("owner"));
      const remounted = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
      assert.equal(remounted.assessment.state, "replay_ready");
      const currentDevice = restarted.state.owner.devices[0];
      restarted.state.owner = { ...restarted.state.owner, revision: 9,
        devices: [{ ...currentDevice, ...(cause === "checkpoint drift" ? { cursor: 2 } : { state: "revoked" }) }] };
      const denied = await recovery.confirmFamilyDeviceSyncAckRecovery(
        remounted.intent, remounted.assessment, true, client, storage);
      assert.equal(denied.state, "blocked");
      const fresh = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
      assert.equal(fresh.assessment.state, "blocked");
      const blockedView = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
        assessment: fresh.assessment, confirmed: true, disabled: false, readOnlyReceiptAvailable: true,
        onConfirm() { throw new Error("blocked state cannot request receipt"); }, onRefresh() {},
      }));
      assert.match(blockedView, /Acknowledgement blocked/);
      assert.match(blockedView, /disabled=""/);
      assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
      assert.equal(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`)).length, 0);
      assert.equal(restarted.state.posts, 1);
      assert.ok(recovery.readFamilyDeviceSyncAckIntent(storage).intent,
        "the redacted reference remains for an explicit later decision");
      const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
        restarted.fetchFor("sibling"));
      assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
      assert.deepEqual(restarted.state.sibling, persisted.sibling);
    });
  }
});

test("mounted lost-ACK recovery reads only the exact receipt after a synthetic restart", async () => {
  const { storage, persisted } = await uncertainAck();
  const restarted = service(persisted);
  const client = mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(restarted.fetchFor("owner"));
  const panel = mountedPanel(client, storage);
  panel.render();
  await panel.runEffects();

  let tree = panel.render();
  assert.match(textContent(tree), /Dispatched batch outcome UNKNOWN; receipt lookup only/);
  assert.match(textContent(tree), new RegExp(operationID));
  assert.equal(control(tree, "Request exact prior receipt").props.disabled, true);
  assert.doesNotMatch(textContent(tree), /Synthetic owner event wording/);
  const operationLabel = "Check exact sync operation " + operationID + " status";
  assert.equal(control(tree, operationLabel).props.disabled, false);
  assert.equal(restarted.requests.filter(({ path }) => path.endsWith("/operations/" + operationID) ||
    path.endsWith("/ack")).length, 0, "the mounted panel does not automatically reconcile either receipt");
  control(tree, operationLabel).props.onClick();
  await settle();
  tree = panel.render();
  assert.match(textContent(tree), /Exact sync operation receipt verified/);
  assert.match(textContent(tree), /does not prove the separate batch acknowledgement succeeded/);
  const operationReads = restarted.requests.filter(({ path }) => path.endsWith("/operations/" + operationID));
  assert.equal(operationReads.length, 1);
  assert.equal(operationReads[0].method, "GET");
  assert.equal(operationReads[0].init.cache, "no-store");
  assert.equal(restarted.requests.filter(({ path }) => path.endsWith("/ack")).length, 0,
    "the operation GET does not reconcile the separate ACK");
  reviewCheckbox(tree).props.onChange({ target: { checked: true } });
  tree = panel.render();
  assert.equal(control(tree, "Request exact prior receipt").props.disabled, false);
  control(tree, "Request exact prior receipt").props.onClick();
  await settle();

  tree = panel.render();
  assert.match(textContent(tree), /Recovered exact prior receipt/);
  assert.match(textContent(tree), /Current post-receipt owner\/device checkpoint/);
  assert.match(textContent(tree), /Owner revision 8.*cursor 1/);
  assert.match(textContent(tree), /fresh owner overview after the exact ACK receipt GET matched the saved revision and next cursor/);
  assert.match(textContent(tree), new RegExp(batchDigest));
  assert.equal(storage.getItem("bhg.family-device-sync.ack-recovery.v1"), null);
  assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`))
    .map(({ method }) => method), ["GET"]);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  assert.equal(restarted.state.posts, 1);
  assert.equal(restarted.state.owner.devices[0].cursor, 1);
});

test("pending lost-ACK owner read cannot retain stale recovery controls when tab storage becomes unavailable", async () => {
  const { storage, persisted } = await uncertainAck();
  const restarted = service(persisted);
  const ownerFetch = restarted.fetchFor("owner");
  let holdOwnerRead = false;
  let ownerReadWaiting = false;
  let releaseOwnerRead;
  const ownerRead = new Promise((resolve) => { releaseOwnerRead = resolve; });
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    if (holdOwnerRead && path === `${api}/me` && (init.method ?? "GET") === "GET") {
      ownerReadWaiting = true;
      const response = await ownerFetch(input, init);
      await ownerRead;
      return response;
    }
    return ownerFetch(input, init);
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  assert.match(textContent(panel.render()), /Dispatched batch outcome UNKNOWN; receipt lookup only/);

  holdOwnerRead = true;
  control(panel.render(), "Refresh current state").props.onClick();
  await settle();
  assert.equal(ownerReadWaiting, true);
  panel.setStorage(null);
  let tree = panel.render();
  assert.doesNotMatch(textContent(tree), /Dispatched batch outcome UNKNOWN|Request exact prior receipt|Recovered exact prior receipt/,
    "the old tab reference must be hidden in the first unavailable-storage frame");
  await panel.runEffects();
  tree = panel.render();
  assert.match(textContent(tree), /Session storage is unavailable/);
  assert.notEqual(control(tree, "Refresh current state").props.disabled, true,
    "the superseded GET must not leave refresh permanently busy");

  releaseOwnerRead();
  await settle();
  tree = panel.render();
  assert.doesNotMatch(textContent(tree), /Dispatched batch outcome UNKNOWN|Request exact prior receipt|Recovered exact prior receipt/);
  panel.setStorage(storage);
  panel.render();
  await panel.runEffects();
  tree = panel.render();
  assert.match(textContent(tree), /Dispatched batch outcome UNKNOWN; receipt lookup only/);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  assert.equal(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`)).length, 0);
  const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
    restarted.fetchFor("sibling"));
  assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
});

test("mounted post-receipt checkpoint drift hides the historical ACK and blocks review", async (t) => {
  for (const cause of ["owner revision changed", "device cursor changed"]) {
    await t.test(cause, async () => {
      const { storage, persisted } = await uncertainAck();
      const restarted = service(persisted);
      let receiptRead = false;
      let postReceiptOverviewRead = false;
      const fetcher = async (input, init = {}) => {
        const path = new URL(String(input), "https://bhg.test").pathname;
        const method = init.method ?? "GET";
        const response = await restarted.fetchFor("owner")(input, init);
        if (path === `${api}/devices/${deviceID}/ack` && method === "GET") receiptRead = true;
        if (receiptRead && path === `${api}/me` && !postReceiptOverviewRead) {
          postReceiptOverviewRead = true;
          restarted.state.owner = cause === "owner revision changed"
            ? { ...restarted.state.owner, revision: 9 }
            : { ...restarted.state.owner,
              devices: [{ ...restarted.state.owner.devices[0], cursor: 0 }] };
        }
        return response;
      };
      const client = mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher);
      const panel = mountedPanel(client, storage);
      panel.render();
      await panel.runEffects();
      let tree = panel.render();
      reviewCheckbox(tree).props.onChange({ target: { checked: true } });
      control(panel.render(), "Request exact prior receipt").props.onClick();
      await settle();
      tree = panel.render();
      assert.equal(receiptRead, true);
      assert.equal(postReceiptOverviewRead, true);
      assert.match(textContent(tree), /owner revision or device cursor changed after the exact ACK receipt GET/);
      assert.doesNotMatch(textContent(tree), /Recovered exact prior receipt|Current post-receipt owner\/device checkpoint/);
      assert.doesNotMatch(textContent(tree), new RegExp(batchDigest), "stale receipt metadata is hidden");
      assert.equal(nodes(tree, (node) => node.type === "button" &&
        textContent(node) === "Review exact batch").length, 0, "no new batch review is available from a drifted snapshot");
      assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`))
        .map(({ method }) => method), ["GET"]);
      assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
      assert.equal(restarted.state.posts, 1);
      const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
        restarted.fetchFor("sibling"));
      assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
    });
  }
});

test("mounted post-receipt item drift at the same revision hides the ACK without replay", async () => {
  const { storage, persisted } = await uncertainAck();
  persisted.siblingItem = { ...persisted.siblingItem,
    source_id: "synth-f24-private-sibling-source", source_ref: "synth-f24-private-sibling-ref",
    source_sha256: "a".repeat(64), citation_start_byte: 0, citation_end_byte: 12,
    citation_quote_sha256: "b".repeat(64), citation_sha256: "c".repeat(64) };
  const restarted = service(persisted);
  const ownerFetch = restarted.fetchFor("owner");
  let receiptRead = false;
  let postReceiptOwnerRead = false;
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    const method = init.method ?? "GET";
    const response = await ownerFetch(input, init);
    if (path === `${api}/devices/${deviceID}/ack` && method === "GET") receiptRead = true;
    if (receiptRead && path === `${api}/me` && method === "GET" && !postReceiptOwnerRead) {
      postReceiptOwnerRead = true;
      // The exact receipt was checked against the previous owner frame. Its
      // final read has the same revision/cursor but no longer matches the item.
      restarted.state.owner = { ...restarted.state.owner, items: [{
        ...restarted.state.owner.items[0], version: 3, content_sha256: "f".repeat(64),
      }] };
    }
    return response;
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  reviewCheckbox(panel.render()).props.onChange({ target: { checked: true } });
  control(panel.render(), "Request exact prior receipt").props.onClick();
  await settle();
  const tree = panel.render();
  assert.equal(receiptRead, true);
  assert.equal(postReceiptOwnerRead, true);
  assert.match(textContent(tree), /exact saved item checkpoint changed after the ACK receipt GET/i);
  assert.doesNotMatch(textContent(tree), /Recovered exact prior receipt|Current post-receipt owner\/device checkpoint/);
  assert.doesNotMatch(textContent(tree), new RegExp(batchDigest), "stale receipt metadata stays hidden");
  assert.ok(mountedRecovery.readFamilyDeviceSyncAckIntent(storage).intent,
    "the exact redacted intent remains for GET-only recovery");
  assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`))
    .map(({ method }) => method), ["GET"]);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
    restarted.fetchFor("sibling"));
  assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
  assert.equal(sibling.source_ref, persisted.siblingItem.source_ref);
  assert.equal(sibling.citation_sha256, persisted.siblingItem.citation_sha256);
});

test("delayed final owner checkpoint keeps the exact ACK receipt hidden before cursor drift is known", async () => {
  const { storage, persisted } = await uncertainAck();
  const restarted = service(persisted);
  let receiptRead = false;
  let ownerReadsAfterReceipt = 0;
  let finalReadWaiting = false;
  let releaseFinalRead;
  const finalReadGate = new Promise((resolve) => { releaseFinalRead = resolve; });
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    const method = init.method ?? "GET";
    if (path === `${api}/devices/${deviceID}/ack` && method === "GET") receiptRead = true;
    if (receiptRead && path === `${api}/me` && method === "GET" && ++ownerReadsAfterReceipt === 2) {
      finalReadWaiting = true;
      await finalReadGate;
    }
    return restarted.fetchFor("owner")(input, init);
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  reviewCheckbox(panel.render()).props.onChange({ target: { checked: true } });
  control(panel.render(), "Request exact prior receipt").props.onClick();
  await settle();
  assert.equal(receiptRead, true);
  assert.equal(finalReadWaiting, true);
  let tree = panel.render();
  assert.doesNotMatch(textContent(tree), /Recovered exact prior receipt|Current post-receipt owner\/device checkpoint/);
  assert.doesNotMatch(textContent(tree), /Recovered the exact acknowledgement receipt by read-only lookup/,
    "the status notice must also wait for the final checkpoint");
  assert.doesNotMatch(textContent(tree), new RegExp(batchDigest),
    "the ACK digest must stay hidden until the final owner and device cursor are verified");
  const refresh = nodes(tree, (node) => node.type === "button" &&
    node.props?.className === "family-device-ack-recovery__refresh")[0];
  assert.ok(refresh);
  assert.equal(refresh.props.disabled, true);

  restarted.state.owner = { ...restarted.state.owner, revision: 9,
    devices: [{ ...restarted.state.owner.devices[0], cursor: 2 }] };
  releaseFinalRead();
  await settle();
  tree = panel.render();
  assert.match(textContent(tree), /owner revision or device cursor changed after the exact ACK receipt GET/);
  assert.doesNotMatch(textContent(tree), /Recovered exact prior receipt|Current post-receipt owner\/device checkpoint/);
  assert.doesNotMatch(textContent(tree), new RegExp(batchDigest));
  assert.equal(JSON.parse(storage.getItem("bhg.family-device-sync.ack-recovery.v1")).request_dispatched, true);
  assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`))
    .map(({ method }) => method), ["GET"]);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
});

test("new ACK response also stays hidden until the final owner and device cursor read", async () => {
  const storage = tabStorage();
  const active = service(fixture());
  let posted = false;
  let finalReadWaiting = false;
  let releaseFinalRead;
  const finalReadGate = new Promise((resolve) => { releaseFinalRead = resolve; });
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    const method = init.method ?? "GET";
    if (posted && path === `${api}/me` && method === "GET") {
      finalReadWaiting = true;
      await finalReadGate;
    }
    const response = await active.fetchFor("owner")(input, init);
    if (path === `${api}/devices/${deviceID}/ack` && method === "POST") posted = true;
    return response;
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  let tree = panel.render();
  const selectDevice = nodes(tree, (node) => node.type === "select" &&
    node.props?.id === "family-device-ack-recovery-device")[0];
  assert.ok(selectDevice);
  selectDevice.props.onChange({ target: { value: deviceID } });
  control(panel.render(), "Review exact batch").props.onClick();
  await settle();
  tree = panel.render();
  reviewCheckbox(tree).props.onChange({ target: { checked: true } });
  control(panel.render(), "Confirm exact batch acknowledgement").props.onClick();
  await settle();
  assert.equal(posted, true);
  assert.equal(finalReadWaiting, true);
  tree = panel.render();
  assert.doesNotMatch(textContent(tree), /Exact acknowledgement receipt verified|Current post-receipt owner\/device checkpoint/);
  assert.doesNotMatch(textContent(tree), /Acknowledged the exact reviewed batch and verified its receipt/);
  assert.doesNotMatch(textContent(tree), new RegExp(batchDigest));

  active.state.owner = { ...active.state.owner, revision: 9 };
  releaseFinalRead();
  await settle();
  tree = panel.render();
  assert.match(textContent(tree), /owner revision or device cursor changed after the exact ACK response/);
  assert.doesNotMatch(textContent(tree), /Exact acknowledgement receipt verified|Current post-receipt owner\/device checkpoint/);
  const retained = JSON.parse(storage.getItem("bhg.family-device-sync.ack-recovery.v1"));
  assert.equal(retained.request_dispatched, true);
  assert.equal(retained.request_base_revision, 7);
  control(tree, "Refresh current state").props.onClick();
  await settle();
  tree = panel.render();
  assert.equal(control(tree, "Request exact prior receipt").props.disabled, true,
    "the new revision needs another explicit read-only review");
  assert.equal(nodes(tree, (node) => node.type === "button" &&
    textContent(node) === "Confirm exact batch acknowledgement").length, 0);
  reviewCheckbox(tree).props.onChange({ target: { checked: true } });
  control(panel.render(), "Request exact prior receipt").props.onClick();
  await settle();
  tree = panel.render();
  assert.match(textContent(tree), /Recovered exact prior receipt/);
  assert.match(textContent(tree), /Current post-receipt owner\/device checkpoint/);
  assert.equal(active.requests.filter(({ method }) => method === "POST").length, 1);
});

test("new ACK shows its receipt only after matching final checkpoint and clears the tab intent", async () => {
  const storage = tabStorage();
  const active = service(fixture());
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(
    active.fetchFor("owner")), storage);
  panel.render();
  await panel.runEffects();
  let tree = panel.render();
  const selectDevice = nodes(tree, (node) => node.type === "select" &&
    node.props?.id === "family-device-ack-recovery-device")[0];
  assert.ok(selectDevice);
  selectDevice.props.onChange({ target: { value: deviceID } });
  control(panel.render(), "Review exact batch").props.onClick();
  await settle();
  tree = panel.render();
  reviewCheckbox(tree).props.onChange({ target: { checked: true } });
  control(panel.render(), "Confirm exact batch acknowledgement").props.onClick();
  await settle();
  tree = panel.render();
  assert.match(textContent(tree), /Exact acknowledgement receipt verified/);
  assert.match(textContent(tree), /Current post-receipt owner\/device checkpoint/);
  assert.match(textContent(tree), /Owner revision 8/);
  assert.equal(storage.getItem("bhg.family-device-sync.ack-recovery.v1"), null);
  assert.equal(active.requests.filter(({ method }) => method === "POST").length, 1);
});

test("mounted lost-ACK remount hides the receipt when post-receipt owner state is unavailable", async () => {
  const { storage, persisted } = await uncertainAck();
  const restarted = service(persisted);
  let receiptRead = false;
  let ownerReadsAfterReceipt = 0;
  let ownerAvailable = false;
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    const method = init.method ?? "GET";
    if (path === `${api}/devices/${deviceID}/ack` && method === "GET") receiptRead = true;
    if (!ownerAvailable && receiptRead && path === `${api}/me` && method === "GET" && ++ownerReadsAfterReceipt > 1)
      throw new Error("synthetic owner overview unavailable after exact receipt read");
    return restarted.fetchFor("owner")(input, init);
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  let tree = panel.render();
  reviewCheckbox(tree).props.onChange({ target: { checked: true } });
  control(panel.render(), "Request exact prior receipt").props.onClick();
  await settle();
  tree = panel.render();
  assert.equal(receiptRead, true);
  assert.equal(ownerReadsAfterReceipt, 2, "receipt verification reads owner once; the panel rechecks it separately");
  assert.match(textContent(tree), /previous overview is stale|current overview refresh is unavailable/i);
  assert.doesNotMatch(textContent(tree), /Recovered exact prior receipt|Current post-receipt owner\/device checkpoint/);
  assert.doesNotMatch(textContent(tree), new RegExp(batchDigest), "no stale receipt digest remains visible");
  const retained = storage.getItem("bhg.family-device-sync.ack-recovery.v1");
  assert.ok(retained, "the opaque dispatched intent remains for later read-only recovery");
  assert.equal(JSON.parse(retained).request_dispatched, true, "retained intent cannot dispatch another ACK");
  assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`))
    .map(({ method }) => method), ["GET"]);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);

  ownerAvailable = true;
  control(tree, "Refresh current state").props.onClick();
  await settle();
  tree = panel.render();
  reviewCheckbox(tree).props.onChange({ target: { checked: true } });
  control(panel.render(), "Request exact prior receipt").props.onClick();
  await settle();
  tree = panel.render();
  assert.match(textContent(tree), /Recovered exact prior receipt|Current post-receipt owner\/device checkpoint/);
  assert.equal(storage.getItem("bhg.family-device-sync.ack-recovery.v1"), null);
  assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`))
    .map(({ method }) => method), ["GET", "GET"]);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
    restarted.fetchFor("sibling"));
  assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
});

test("revocation after a failed final owner read leaves the retained ACK reference GET-only and blocked", async () => {
  const { storage, persisted } = await uncertainAck();
  const restarted = service(persisted);
  let receiptRead = false;
  let ownerReadsAfterReceipt = 0;
  let ownerAvailable = false;
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    const method = init.method ?? "GET";
    if (path === `${api}/devices/${deviceID}/ack` && method === "GET") receiptRead = true;
    if (!ownerAvailable && receiptRead && path === `${api}/me` && method === "GET" && ++ownerReadsAfterReceipt > 1)
      throw new Error("synthetic final owner read unavailable");
    return restarted.fetchFor("owner")(input, init);
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  let tree = panel.render();
  reviewCheckbox(tree).props.onChange({ target: { checked: true } });
  control(panel.render(), "Request exact prior receipt").props.onClick();
  await settle();
  assert.ok(storage.getItem("bhg.family-device-sync.ack-recovery.v1"));
  assert.doesNotMatch(textContent(panel.render()), /Recovered exact prior receipt/);

  restarted.state.owner = { ...restarted.state.owner, revision: 9, devices: [
    { ...restarted.state.owner.devices[0], state: "revoked", revoked_at: "2026-11-08T03:05:00Z" },
  ] };
  ownerAvailable = true;
  control(panel.render(), "Refresh current state").props.onClick();
  await settle();
  tree = panel.render();
  assert.equal(control(tree, "Acknowledgement blocked").props.disabled, true);
  assert.equal(nodes(tree, (node) => node.type === "button" &&
    textContent(node) === "Request exact prior receipt").length, 0);
  assert.doesNotMatch(textContent(tree), /Recovered exact prior receipt|Current post-receipt owner\/device checkpoint/);
  assert.equal(JSON.parse(storage.getItem("bhg.family-device-sync.ack-recovery.v1")).request_dispatched, true);
  assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`))
    .map(({ method }) => method), ["GET"]);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
    restarted.fetchFor("sibling"));
  assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
});

test("legacy unknown-dispatch tab intent also survives a failed final owner read without ACK replay", async () => {
  const { storage, persisted } = await uncertainAck();
  const key = "bhg.family-device-sync.ack-recovery.v1";
  const legacy = JSON.parse(storage.getItem(key));
  delete legacy.request_dispatched;
  delete legacy.request_base_revision;
  storage.setItem(key, JSON.stringify(legacy));
  const restarted = service(persisted);
  let receiptRead = false;
  let ownerReadsAfterReceipt = 0;
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    const method = init.method ?? "GET";
    if (path === `${api}/devices/${deviceID}/ack` && method === "GET") receiptRead = true;
    if (receiptRead && path === `${api}/me` && method === "GET" && ++ownerReadsAfterReceipt > 1)
      throw new Error("synthetic final owner read unavailable");
    return restarted.fetchFor("owner")(input, init);
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  reviewCheckbox(panel.render()).props.onChange({ target: { checked: true } });
  control(panel.render(), "Request exact prior receipt").props.onClick();
  await settle();
  const retained = JSON.parse(storage.getItem(key));
  assert.equal(retained.request_dispatched, undefined);
  assert.deepEqual(retained, legacy);
  assert.doesNotMatch(textContent(panel.render()), /Recovered exact prior receipt/);
  assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`))
    .map(({ method }) => method), ["GET"]);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
});

test("mounted receipt is hidden when a fresh read finds revocation, another adult, or no owner view", async (t) => {
  for (const cause of ["device revoked", "adult changed", "owner unavailable"]) {
    await t.test(cause, async () => {
      const { storage, persisted } = await uncertainAck();
      const restarted = service(persisted);
      let session = "owner";
      let unavailable = false;
      const fetcher = (input, init) => {
        if (unavailable && new URL(String(input), "https://bhg.test").pathname === `${api}/me`)
          throw new Error("synthetic owner overview unavailable");
        return restarted.fetchFor(session)(input, init);
      };
      const client = mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher);
      const panel = mountedPanel(client, storage);
      panel.render();
      await panel.runEffects();
      let tree = panel.render();
      reviewCheckbox(tree).props.onChange({ target: { checked: true } });
      control(panel.render(), "Request exact prior receipt").props.onClick();
      await settle();
      tree = panel.render();
      assert.match(textContent(tree), /Recovered exact prior receipt/);
      assert.match(textContent(tree), new RegExp(batchDigest));

      if (cause === "device revoked") {
        restarted.state.owner = { ...restarted.state.owner, revision: 9,
          devices: [{ ...restarted.state.owner.devices[0], state: "revoked" }] };
      } else if (cause === "adult changed") {
        session = "sibling";
      } else {
        unavailable = true;
      }
      control(tree, "Refresh current state").props.onClick();
      assert.doesNotMatch(textContent(panel.render()), /Recovered exact prior receipt|Exact acknowledgement receipt verified/,
        "the previous receipt must disappear before current state can be read");
      await settle();
      tree = panel.render();
      assert.doesNotMatch(textContent(tree), new RegExp(batchDigest),
        "a prior device receipt must not remain visible after the scope changes or read fails");
      if (cause === "device revoked") {
        assert.match(textContent(tree), /is revoked\. It cannot acknowledge a batch or recover an exact receipt/);
        assert.equal(control(tree, "Review exact batch").props.disabled, true);
      } else if (cause === "adult changed") {
        assert.doesNotMatch(textContent(tree), new RegExp(deviceID), "another adult sees no prior device metadata");
      } else {
        assert.match(textContent(tree), /current family\/device overview could not be read/);
      }
      assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`))
        .map(({ method }) => method), ["GET"], "refresh must not repeat the acknowledgement write");
      assert.equal(restarted.state.posts, 1);
      const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
        restarted.fetchFor("sibling"));
      assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
    });
  }
});

test("mounted operation status refuses changed adult or device checkpoint before GET", async (t) => {
  for (const cause of ["adult changed", "device cursor jumped"]) {
    await t.test(cause, async () => {
      const { storage, persisted } = await uncertainAck();
      const restarted = service(persisted);
      const client = mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(restarted.fetchFor("owner"));
      const panel = mountedPanel(client, storage);
      panel.render();
      await panel.runEffects();
      const operationLabel = "Check exact sync operation " + operationID + " status";
      const reviewed = panel.render();
      assert.equal(control(reviewed, operationLabel).props.disabled, false);
      if (cause === "adult changed") {
        restarted.state.owner = { ...restarted.state.owner, adult_id: "adult-synth-ack-remount-other" };
      } else {
        restarted.state.owner = { ...restarted.state.owner, revision: 9,
          devices: [{ ...restarted.state.owner.devices[0], cursor: 2 }] };
      }
      control(reviewed, operationLabel).props.onClick();
      await settle();
      const blocked = panel.render();
      assert.equal(control(blocked, "Acknowledgement blocked").props.disabled, true);
      assert.equal(control(blocked, operationLabel).props.disabled, true);
      assert.equal(restarted.requests.filter(({ path }) => path.endsWith("/operations/" + operationID) ||
        path.endsWith("/ack")).length, 0);
      assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
      assert.equal(restarted.state.posts, 1);
    });
  }
});

test("mounted lost-ACK recovery refuses changed owner or item checkpoint before receipt GET", async (t) => {
  for (const cause of ["owner changed", "item checkpoint changed"]) {
    await t.test(cause, async () => {
      const { storage, persisted } = await uncertainAck();
      const restarted = service(persisted);
      const client = mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(restarted.fetchFor("owner"));
      const panel = mountedPanel(client, storage);
      panel.render();
      await panel.runEffects();

      let tree = panel.render();
      assert.equal(control(tree, "Request exact prior receipt").props.disabled, true);
      reviewCheckbox(tree).props.onChange({ target: { checked: true } });
      tree = panel.render();
      assert.equal(control(tree, "Request exact prior receipt").props.disabled, false);
      if (cause === "owner changed") {
        restarted.state.owner = { ...restarted.state.owner, adult_id: "adult-synth-ack-remount-other" };
      } else {
        restarted.state.owner = { ...restarted.state.owner, revision: 9,
          items: [{ ...restarted.state.owner.items[0], version: 3, content_sha256: "f".repeat(64) }] };
      }

      control(tree, "Request exact prior receipt").props.onClick();
      await settle();
      tree = panel.render();
      assert.match(textContent(tree), /overview or exact batch changed after review/i);
      assert.equal(control(tree, "Acknowledgement blocked").props.disabled, true);
      assert.equal(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`)).length, 0);
      assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
      assert.equal(restarted.state.posts, 1);
      assert.ok(mountedRecovery.readFamilyDeviceSyncAckIntent(storage).intent,
        "the exact redacted reference remains unresolved for manual review");
      const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
        restarted.fetchFor("sibling"));
      assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
    });
  }
});

test("mounted stale batch or revoked device blocks both readbacks after restart", async (t) => {
  for (const cause of ["stale batch", "device revoked"]) {
    await t.test(cause, async () => {
      const { storage, persisted } = await uncertainAck(cause !== "stale batch");
      const restarted = service(persisted);
      if (cause === "stale batch") {
        restarted.state.event = { ...restarted.state.event, operation_id: id("fsyncop", "9") };
      } else {
        restarted.state.owner.devices[0] = { ...restarted.state.owner.devices[0], state: "revoked" };
      }
      const client = mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(restarted.fetchFor("owner"));
      const panel = mountedPanel(client, storage);
      panel.render();
      await panel.runEffects();
      const tree = panel.render();
      assert.equal(control(tree, "Acknowledgement blocked").props.disabled, true);
      assert.equal(control(tree, "Check exact sync operation " + operationID + " status").props.disabled, true);
      assert.equal(restarted.requests.filter(({ path }) => path.endsWith("/ack") ||
        path.endsWith("/operations/" + operationID)).length, 0);
      assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
      assert.equal(restarted.state.posts, 1);
      const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
        restarted.fetchFor("sibling"));
      assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
    });
  }
});

test("mounted revoked ACK recovery shows only fresh sibling and active-device state after restart", async () => {
  const { storage, persisted } = await uncertainAck();
  const otherDeviceID = id("fdevice", "7");
  const ownerSiblingID = id("fitem", "8");
  const ownerSibling = {
    id: ownerSiblingID, compartment_id: ownerCompartment,
    title: "SYNTHETIC_OWNER_PRIVATE_SIBLING", body: "Synthetic owner sibling stays private.",
    version: 1, created_at: at, updated_at: at,
  };
  ownerSibling.content_sha256 = itemDigest(ownerSibling);
  persisted.owner.items.push(summary(ownerSibling));
  persisted.owner.devices.push({
    id: otherDeviceID, adult_id: ownerID, compartment_id: ownerCompartment,
    label: "Synthetic unaffected device", state: "active", cursor: 0, created_at: at,
  });
  const restarted = service(persisted);
  restarted.state.owner = { ...restarted.state.owner, revision: 9, devices: [
    { ...restarted.state.owner.devices[0], state: "revoked", revoked_at: "2026-11-08T03:05:00Z" },
    restarted.state.owner.devices[1],
  ] };
  let session = "owner";
  const fetcher = (input, init) => restarted.fetchFor(session)(input, init);
  const previousFetch = globalThis.fetch;
  globalThis.fetch = fetcher;
  try {
    const client = mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher);
    const panel = mountedPanel(client, storage);
    panel.render();
    await panel.runEffects();
    let tree = panel.render();
    const current = nodes(tree, (node) => node.props?.["aria-label"] ===
      "Current owner state after revoked sync device")[0];
    assert.ok(current, "fresh matching owner scope shows current records after revocation");
    assert.match(textContent(current), /saved device cannot pull changes, recover this ACK, or acknowledge another batch/);
    assert.match(textContent(current), new RegExp(otherDeviceID));
    assert.match(textContent(current), /active at cursor 0/);
    assert.match(textContent(current), new RegExp(ownerSiblingID));
    assert.match(textContent(current), new RegExp(ownerSibling.content_sha256));
    assert.doesNotMatch(textContent(current), /SYNTHETIC_OWNER_PRIVATE_SIBLING|Synthetic owner sibling stays private/);
    assert.equal(control(tree, "Acknowledgement blocked").props.disabled, true);
    assert.equal(control(tree, "Check exact sync operation " + operationID + " status").props.disabled, true);
    assert.equal(nodes(tree, (node) => node.type === "button" &&
      textContent(node) === "Review exact batch").length, 0,
    "an unresolved revoked batch cannot be restored through another device");

    control(tree, "Verify current BHG sync denial").props.onClick();
    await settle();
    tree = panel.render();
    assert.match(textContent(tree), /returned 410 after a fresh state read/);
    assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/changes`))
      .map(({ method }) => method), ["GET"]);
    assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
    assert.equal(restarted.requests.filter(({ path }) => path.endsWith("/ack") ||
      path.endsWith("/operations/" + operationID)).length, 0);
    assert.equal(restarted.state.posts, 1, "the accepted pre-restart ACK remains the only ACK");
    const privateSibling = await family.readLatestOwnedFamilyItem(
      siblingCompartment, siblingItemID, restarted.fetchFor("sibling"));
    assert.equal(privateSibling.content_sha256, persisted.siblingItem.content_sha256);

    session = "sibling";
    control(tree, "Refresh current state").props.onClick();
    assert.doesNotMatch(textContent(panel.render()), new RegExp(`${otherDeviceID}|${ownerSiblingID}`),
      "the prior adult's current records disappear before the next owner GET");
    await settle();
    tree = panel.render();
    assert.equal(nodes(tree, (node) => node.props?.["aria-label"] ===
      "Current owner state after revoked sync device").length, 0);
    assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  } finally {
    globalThis.fetch = previousFetch;
  }
});

test("delayed revoked-device denial after restart hides old sibling and ACK recovery state until current owner refresh", async (t) => {
  const { storage, persisted } = await uncertainAck();
  const ownerSiblingID = id("fitem", "8");
  const ownerSibling = {
    id: ownerSiblingID, compartment_id: ownerCompartment,
    title: "SYNTHETIC_OWNER_PRIVATE_SIBLING", body: "Synthetic sibling stays in its owner compartment.",
    version: 1, created_at: at, updated_at: at,
  };
  ownerSibling.content_sha256 = itemDigest(ownerSibling);
  persisted.owner.items.push(summary(ownerSibling));
  const restarted = service(persisted);
  restarted.state.owner = { ...restarted.state.owner, revision: 9, devices: [
    { ...restarted.state.owner.devices[0], state: "revoked", revoked_at: "2026-11-08T03:05:00Z" },
  ] };
  let releaseRead;
  const delayedRead = new Promise((resolve) => { releaseRead = resolve; });
  let readStarted = false;
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    if (path === `${api}/devices/${deviceID}/changes` && (init.method ?? "GET") === "GET") {
      readStarted = true;
      await delayedRead;
    }
    return restarted.fetchFor("owner")(input, init);
  };
  const previousFetch = globalThis.fetch;
  globalThis.fetch = fetcher;
  t.after(() => { releaseRead(); globalThis.fetch = previousFetch; });
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  let tree = panel.render();
  assert.ok(nodes(tree, (node) => node.props?.["aria-label"] === "Current owner state after revoked sync device").length);
  assert.match(textContent(tree), new RegExp(ownerSiblingID));
  control(tree, "Verify current BHG sync denial").props.onClick();
  await settle();
  assert.equal(readStarted, true);
  restarted.state.owner = { ...restarted.state.owner, revision: 10, devices: [
    { ...restarted.state.owner.devices[0], cursor: 2 },
  ] };
  releaseRead();
  await settle();
  tree = panel.render();
  assert.equal(nodes(tree, (node) => node.props?.["aria-label"] === "Current owner state after revoked sync device").length, 0,
    "the old owner revision cannot keep its device or sibling summary visible");
  assert.doesNotMatch(textContent(tree), new RegExp(`${ownerSiblingID}|Exact device ${deviceID} returned 410|Recovered exact prior receipt`));
  assert.match(textContent(tree), /owner or device checkpoint changed during exact sync denial readback/i);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  control(tree, "Refresh current state").props.onClick();
  await settle();
  await panel.runEffects();
  tree = panel.render();
  const current = nodes(tree, (node) => node.props?.["aria-label"] ===
    "Current owner state after revoked sync device")[0];
  assert.ok(current, "a fresh owner GET may show the current revoked device and sibling again");
  assert.match(textContent(current), new RegExp(`${ownerSiblingID}.*${ownerSibling.content_sha256}`));
  assert.match(textContent(current), /Fresh owner revision 10.*revoked device cursor 2/);
  assert.doesNotMatch(textContent(current), /SYNTHETIC_OWNER_PRIVATE_SIBLING|Synthetic sibling stays in its owner compartment/);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
    restarted.fetchFor("sibling"));
  assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
});

test("late operation receipt cannot replace a newer revoked-device refresh after restart", async () => {
  const { storage, persisted } = await uncertainAck();
  const ownerSiblingID = id("fitem", "8");
  const ownerSibling = {
    id: ownerSiblingID, compartment_id: ownerCompartment,
    title: "SYNTHETIC_OWNER_PRIVATE_SIBLING", body: "Synthetic sibling stays private.",
    version: 1, created_at: at, updated_at: at,
  };
  ownerSibling.content_sha256 = itemDigest(ownerSibling);
  persisted.owner.items.push(summary(ownerSibling));
  const restarted = service(persisted);
  const ownerFetch = restarted.fetchFor("owner");
  let operationRead = false;
  let finalReadStarted = false;
  let releaseOldOwnerRead;
  const oldOwnerRead = new Promise((resolve) => { releaseOldOwnerRead = resolve; });
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    if (path.endsWith(`/operations/${operationID}`)) operationRead = true;
    if (path === `${api}/me` && operationRead && !finalReadStarted) {
      finalReadStarted = true;
      const oldResponse = await ownerFetch(input, init);
      await oldOwnerRead;
      return oldResponse;
    }
    return ownerFetch(input, init);
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  let tree = panel.render();
  const queuedRefresh = control(tree, "Refresh current state").props.onClick;
  control(tree, "Check exact sync operation " + operationID + " status").props.onClick();
  await settle();
  assert.equal(finalReadStarted, true, "operation readback is waiting on its older final owner checkpoint");
  assert.doesNotMatch(textContent(panel.render()), /Exact sync operation receipt verified/);

  restarted.state.owner = { ...restarted.state.owner, revision: 9, devices: [
    { ...restarted.state.owner.devices[0], state: "revoked", revoked_at: "2026-11-08T03:05:00Z" },
  ] };
  queuedRefresh(); // A refresh already queued from the earlier rendered frame must win.
  await settle();
  tree = panel.render();
  const current = nodes(tree, (node) => node.props?.["aria-label"] ===
    "Current owner state after revoked sync device")[0];
  assert.ok(current, "the newer owner read shows the revoked device and unaffected sibling");
  assert.match(textContent(current), new RegExp(`${ownerSiblingID}.*${ownerSibling.content_sha256}`));
  assert.doesNotMatch(textContent(tree), /Exact sync operation receipt verified/);

  releaseOldOwnerRead();
  await settle();
  tree = panel.render();
  assert.ok(nodes(tree, (node) => node.props?.["aria-label"] ===
    "Current owner state after revoked sync device").length,
  "a late old read cannot replace current revocation and sibling status");
  assert.doesNotMatch(textContent(tree), /Exact sync operation receipt verified/);
  assert.equal(control(tree, "Acknowledgement blocked").props.disabled, true);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  assert.equal(restarted.state.posts, 1, "the pre-restart ACK remains the only write");
  const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
    restarted.fetchFor("sibling"));
  assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
});

test("late ACK receipt readback cannot replace a newer revoked-device refresh after restart", async () => {
  const { storage, persisted } = await uncertainAck();
  const ownerSiblingID = id("fitem", "8");
  const ownerSibling = {
    id: ownerSiblingID, compartment_id: ownerCompartment,
    title: "SYNTHETIC_OWNER_PRIVATE_SIBLING", body: "Synthetic sibling stays private.",
    version: 1, created_at: at, updated_at: at,
  };
  ownerSibling.content_sha256 = itemDigest(ownerSibling);
  persisted.owner.items.push(summary(ownerSibling));
  const restarted = service(persisted);
  const ownerFetch = restarted.fetchFor("owner");
  let receiptRead = false;
  let ownerReadsAfterReceipt = 0;
  let oldReadWaiting = false;
  let releaseOldRead;
  const oldRead = new Promise((resolve) => { releaseOldRead = resolve; });
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    if (path === `${api}/devices/${deviceID}/ack` && (init.method ?? "GET") === "GET") receiptRead = true;
    if (path === `${api}/me` && receiptRead && ++ownerReadsAfterReceipt === 3) {
      oldReadWaiting = true;
      const oldResponse = await ownerFetch(input, init);
      await oldRead;
      return oldResponse;
    }
    return ownerFetch(input, init);
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  let tree = panel.render();
  const queuedRefresh = control(tree, "Refresh current state").props.onClick;
  reviewCheckbox(tree).props.onChange({ target: { checked: true } });
  control(panel.render(), "Request exact prior receipt").props.onClick();
  await settle();
  assert.equal(oldReadWaiting, true, "post-receipt panel readback is waiting on an older active-device overview");
  assert.doesNotMatch(textContent(panel.render()), /Recovered exact prior receipt|Current post-receipt owner\/device checkpoint/);

  restarted.state.owner = { ...restarted.state.owner, revision: 9, devices: [
    { ...restarted.state.owner.devices[0], state: "revoked", revoked_at: "2026-11-08T03:05:00Z" },
  ] };
  queuedRefresh(); // A refresh already queued from the earlier rendered frame must win.
  await settle();
  tree = panel.render();
  const current = nodes(tree, (node) => node.props?.["aria-label"] ===
    "Current owner state after revoked sync device")[0];
  assert.ok(current);
  assert.match(textContent(current), new RegExp(`${ownerSiblingID}.*${ownerSibling.content_sha256}`));
  assert.doesNotMatch(textContent(tree), /Recovered exact prior receipt|Current post-receipt owner\/device checkpoint/);

  releaseOldRead();
  await settle();
  tree = panel.render();
  assert.ok(nodes(tree, (node) => node.props?.["aria-label"] ===
    "Current owner state after revoked sync device").length);
  assert.doesNotMatch(textContent(tree), /Recovered exact prior receipt|Current post-receipt owner\/device checkpoint/);
  assert.equal(control(tree, "Acknowledgement blocked").props.disabled, true);
  assert.deepEqual(restarted.requests.filter(({ path }) => path.endsWith(`/devices/${deviceID}/ack`))
    .map(({ method }) => method), ["GET"]);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  assert.equal(restarted.state.posts, 1);
  assert.equal(mountedRecovery.readFamilyDeviceSyncAckIntent(storage).intent.request_dispatched, true,
    "the opaque reference remains GET-only and blocked after revocation");
  const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
    restarted.fetchFor("sibling"));
  assert.equal(sibling.content_sha256, persisted.siblingItem.content_sha256);
});

test("delayed rejected ACK reads revoked device and owner sibling without replay", async () => {
  const storage = tabStorage();
  const initial = fixture();
  const ownerSiblingID = id("fitem", "8");
  const ownerSibling = {
    id: ownerSiblingID, compartment_id: ownerCompartment,
    title: "SYNTHETIC_OWNER_PRIVATE_SIBLING", body: "Synthetic sibling stays private.",
    version: 1, created_at: at, updated_at: at,
  };
  ownerSibling.content_sha256 = itemDigest(ownerSibling);
  initial.owner.items.push(summary(ownerSibling));
  const active = service(initial);
  const ownerFetch = active.fetchFor("owner");
  let postCount = 0;
  let postWaiting = false;
  let releasePost;
  const postGate = new Promise((resolve) => { releasePost = resolve; });
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    if (path === `${api}/devices/${deviceID}/ack` && init.method === "POST") {
      postCount += 1;
      postWaiting = true;
      await postGate;
      return json({ error: "synthetic device revoked before ACK commit" }, 410);
    }
    return ownerFetch(input, init);
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  let tree = panel.render();
  const selectDevice = nodes(tree, (node) => node.type === "select" &&
    node.props?.id === "family-device-ack-recovery-device")[0];
  assert.ok(selectDevice);
  selectDevice.props.onChange({ target: { value: deviceID } });
  control(panel.render(), "Review exact batch").props.onClick();
  await settle();
  reviewCheckbox(panel.render()).props.onChange({ target: { checked: true } });
  control(panel.render(), "Confirm exact batch acknowledgement").props.onClick();
  await settle();
  assert.equal(postWaiting, true);
  assert.doesNotMatch(textContent(panel.render()), new RegExp(ownerSiblingID),
    "the earlier owner overview is hidden while the ACK outcome is unresolved");

  active.state.owner = { ...active.state.owner, revision: 8, devices: [
    { ...active.state.owner.devices[0], state: "revoked", revoked_at: "2026-11-08T03:05:00Z" },
  ] };
  releasePost();
  await settle();
  tree = panel.render();
  const current = nodes(tree, (node) => node.props?.["aria-label"] ===
    "Current owner state after revoked sync device")[0];
  assert.ok(current, "a rejected ACK must show fresh scoped owner state without a replay");
  assert.match(textContent(current), new RegExp(`${ownerSiblingID}.*${ownerSibling.content_sha256}`));
  assert.equal(control(tree, "Acknowledgement blocked").props.disabled, true);
  assert.doesNotMatch(textContent(tree), /Recovered exact prior receipt|Exact acknowledgement receipt verified/);
  assert.equal(postCount, 1, "the refused ACK is the only write attempt");
  assert.equal(active.state.posts, 0, "the service did not commit an ACK after revocation");
  assert.ok(active.requests.filter(({ path, method }) => path === `${api}/me` && method === "GET").length >= 3,
    "the current owner checkpoint is re-read before showing the sibling");
  const sibling = await family.readLatestOwnedFamilyItem(siblingCompartment, siblingItemID,
    active.fetchFor("sibling"));
  assert.equal(sibling.content_sha256, initial.siblingItem.content_sha256);
});

test("mounted operation status rejects unexpected response content before ACK lookup", async () => {
  const { storage, persisted } = await uncertainAck();
  persisted.operationReceipt.body = "SYNTHETIC_FORBIDDEN_OPERATION_BODY";
  const restarted = service(persisted);
  const client = mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(restarted.fetchFor("owner"));
  const panel = mountedPanel(client, storage);
  panel.render();
  await panel.runEffects();
  control(panel.render(), "Check exact sync operation " + operationID + " status").props.onClick();
  await settle();
  const tree = panel.render();
  assert.match(textContent(tree), /unexpected content or did not match/);
  assert.doesNotMatch(textContent(tree), /SYNTHETIC_FORBIDDEN_OPERATION_BODY|Exact sync operation receipt verified/);
  assert.equal(control(tree, "Acknowledgement blocked").props.disabled, true);
  assert.equal(restarted.requests.filter(({ path }) => path.endsWith("/operations/" + operationID)).length, 1);
  assert.equal(restarted.requests.filter(({ path }) => path.endsWith("/ack")).length, 0);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  assert.ok(mountedRecovery.readFamilyDeviceSyncAckIntent(storage).intent,
    "unexpected content keeps the redacted recovery reference unresolved");
});

test("revoked-device remount rejects a same-revision sibling change between owner reads", async () => {
  const { storage, persisted } = await uncertainAck();
  const ownerSiblingID = id("fitem", "8");
  const originalSibling = {
    id: ownerSiblingID, compartment_id: ownerCompartment,
    title: "SYNTHETIC_CITED_OWNER_SIBLING", body: "Synthetic owner sibling initial wording.",
    version: 1, created_at: at, updated_at: at,
    source_id: "synth-f24-owner-source", source_ref: "synth-f24-owner-reference",
    source_sha256: "a".repeat(64), citation_start_byte: 2, citation_end_byte: 16,
    citation_quote_sha256: "b".repeat(64), citation_sha256: "c".repeat(64),
  };
  originalSibling.content_sha256 = itemDigest(originalSibling);
  persisted.owner.items.push(summary(originalSibling));
  const restarted = service(persisted);
  restarted.state.owner = { ...restarted.state.owner, revision: 9, devices: [
    { ...restarted.state.owner.devices[0], state: "revoked", revoked_at: "2026-11-08T03:05:00Z" },
  ] };
  let currentSibling = originalSibling;
  let releaseFirstOwnerRead;
  const heldFirstOwnerRead = new Promise((done) => { releaseFirstOwnerRead = done; });
  let firstOwnerReadStarted = false;
  let ownerReads = 0;
  let exactItemReads = 0;
  const ownerFetch = restarted.fetchFor("owner");
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    const method = init.method ?? "GET";
    assert.equal(method, "GET", "uncertain ACK remount must never replay a write");
    if (path === `${api}/compartments/${ownerCompartment}/items/${ownerSiblingID}`) {
      exactItemReads += 1;
      return json({ contract_version: family.familySharingContractVersion,
        item: currentSibling, access: "owner_compartment" });
    }
    if (path === `${api}/me` && ++ownerReads === 1) {
      firstOwnerReadStarted = true;
      const oldResponse = await ownerFetch(input, init);
      await heldFirstOwnerRead;
      return oldResponse;
    }
    return ownerFetch(input, init);
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  assert.equal(firstOwnerReadStarted, true);
  currentSibling = { ...originalSibling, body: "Synthetic changed sibling wording under the same revision." };
  currentSibling.content_sha256 = itemDigest(currentSibling);
  restarted.state.owner = { ...restarted.state.owner,
    items: [summary(restarted.state.owner.items[0]), summary(currentSibling)] };
  releaseFirstOwnerRead();
  await settle();
  let tree = panel.render();
  assert.equal(nodes(tree, (node) => node.props?.["aria-label"] ===
    "Current owner state after revoked sync device").length, 0,
  "a mixed old sibling/new revoked-device assessment cannot become current owner readback");
  assert.doesNotMatch(textContent(tree), new RegExp(`${ownerSiblingID}|${originalSibling.content_sha256}`));
  assert.match(textContent(tree), /owner.*checkpoint.*changed|refresh current state/i);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);

  control(tree, "Refresh current state").props.onClick();
  await settle();
  tree = panel.render();
  const current = nodes(tree, (node) => node.props?.["aria-label"] ===
    "Current owner state after revoked sync device")[0];
  assert.ok(current, "a fresh matching owner read can show current revoked-device state");
  assert.match(textContent(current), new RegExp(`${ownerSiblingID}.*${currentSibling.content_sha256}`));
  assert.doesNotMatch(textContent(current), new RegExp(originalSibling.content_sha256));
  assert.doesNotMatch(textContent(current), /Synthetic changed sibling wording|synth-f24-owner-reference/,
    "the revoked-device view retains only a sibling summary, not source text or citation metadata");
  assert.equal(control(tree, "Acknowledgement blocked").props.disabled, true);
  const exactSibling = await family.readLatestOwnedFamilyItem(ownerCompartment, ownerSiblingID, fetcher);
  assert.equal(exactSibling.content_sha256, currentSibling.content_sha256);
  assert.equal(exactSibling.source_id, currentSibling.source_id);
  assert.equal(exactSibling.source_ref, currentSibling.source_ref);
  assert.equal(exactSibling.source_sha256, currentSibling.source_sha256);
  assert.equal(exactSibling.citation_start_byte, currentSibling.citation_start_byte);
  assert.equal(exactSibling.citation_end_byte, currentSibling.citation_end_byte);
  assert.equal(exactSibling.citation_quote_sha256, currentSibling.citation_quote_sha256);
  assert.equal(exactSibling.citation_sha256, currentSibling.citation_sha256);
  assert.equal(exactItemReads, 1, "exact owner citation is read separately from the redacted sync view");
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
});

test("same-revision device revocation between remount reads never enables stale ACK review", async () => {
  const { storage, persisted } = await uncertainAck();
  const ownerSiblingID = id("fitem", "8");
  const sibling = { id: ownerSiblingID, compartment_id: ownerCompartment,
    title: "SYNTHETIC_UNAFFECTED_SIBLING", body: "Synthetic sibling remains owner scoped.",
    version: 1, created_at: at, updated_at: at };
  sibling.content_sha256 = itemDigest(sibling);
  persisted.owner.items.push(summary(sibling));
  const restarted = service(persisted);
  const ownerFetch = restarted.fetchFor("owner");
  let releaseFirstRead;
  const heldFirstRead = new Promise((done) => { releaseFirstRead = done; });
  let reads = 0;
  const fetcher = async (input, init = {}) => {
    const path = new URL(String(input), "https://bhg.test").pathname;
    assert.equal(init.method ?? "GET", "GET", "remount never replays an ACK");
    if (path === `${api}/me` && ++reads === 1) {
      const oldResponse = await ownerFetch(input, init);
      await heldFirstRead;
      return oldResponse;
    }
    return ownerFetch(input, init);
  };
  const panel = mountedPanel(mountedRecovery.createFamilyDeviceSyncAckRecoveryClient(fetcher), storage);
  panel.render();
  await panel.runEffects();
  assert.equal(reads, 1);
  restarted.state.owner = { ...restarted.state.owner, devices: [
    { ...restarted.state.owner.devices[0], state: "revoked", revoked_at: "2026-11-08T03:05:00Z" },
  ] };
  releaseFirstRead();
  await settle();
  let tree = panel.render();
  assert.match(textContent(tree), /owner, device, or item checkpoint changed across recovery reads/);
  assert.equal(nodes(tree, (node) => node.props?.["aria-label"] ===
    "Current owner state after revoked sync device").length, 0);
  assert.doesNotMatch(textContent(tree), new RegExp(ownerSiblingID));
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
  control(tree, "Refresh current state").props.onClick();
  await settle();
  tree = panel.render();
  const current = nodes(tree, (node) => node.props?.["aria-label"] ===
    "Current owner state after revoked sync device")[0];
  assert.ok(current);
  assert.match(textContent(current), new RegExp(`${ownerSiblingID}.*${sibling.content_sha256}`));
  assert.equal(control(tree, "Acknowledgement blocked").props.disabled, true);
  assert.equal(restarted.requests.filter(({ method }) => method === "POST").length, 0);
});
