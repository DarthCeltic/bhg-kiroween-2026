import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let recovery;
let family;
const reactPlugin = {
  name: "family-ack-mounted-react",
  enforce: "pre",
  resolveId(source) {
    if (source === "react") return "\0family-ack-react";
    if (source === "react/jsx-runtime" || source === "react/jsx-dev-runtime") return "\0family-ack-jsx";
    return null;
  },
  load(source) {
    if (source === "\0family-ack-react") return `
      const host = () => globalThis.__familyAckHookHost;
      export function useState(initial) { return host().useState(initial); }
      export function useRef(initial) { return host().useRef(initial); }
      export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }
      export function useMemo(factory) { return factory(); }
      export function useCallback(callback) { return callback; }
      export function lazy() { return () => null; }
      export function Suspense({ children }) { return children ?? null; }
    `;
    if (source === "\0family-ack-jsx") return `
      export const Fragment = Symbol.for("react.fragment");
      const element = (type, props, key) => ({ type, props: props || {}, key });
      export const jsx = element; export const jsxs = element; export const jsxDEV = element;
    `;
    return null;
  },
};

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    ssr: { noExternal: true }, server: { middlewareMode: true, ws: false }, plugins: [reactPlugin] });
  recovery = await vite.ssrLoadModule("/src/components/FamilyDeviceSyncAckReloadRecovery.tsx");
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
});
after(async () => {
  await vite?.close();
  delete globalThis.__familyAckHookHost;
});

function resolve(node) {
  if (node == null || typeof node === "boolean" || typeof node === "string" || typeof node === "number") return node;
  if (Array.isArray(node)) return node.map(resolve);
  if (node.type === Symbol.for("react.fragment")) return resolve(node.props?.children);
  if (typeof node.type === "function") return resolve(node.type(node.props ?? {}));
  return { ...node, props: { ...node.props, children: resolve(node.props?.children) } };
}

function nodes(root, predicate, found = []) {
  if (root == null || typeof root !== "object") return found;
  if (Array.isArray(root)) { root.forEach((child) => nodes(child, predicate, found)); return found; }
  if (predicate(root)) found.push(root);
  nodes(root.props?.children, predicate, found);
  return found;
}

function text(root) {
  if (root == null || typeof root === "boolean") return "";
  if (typeof root === "string" || typeof root === "number") return String(root);
  if (Array.isArray(root)) return root.map(text).join("");
  return text(root.props?.children);
}

function mountedPanel(client, storage) {
  const slots = [];
  let cursor = 0;
  let effects = [];
  const host = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { kind: "state", value: typeof initial === "function" ? initial() : initial };
      assert.equal(slots[index].kind, "state");
      return [slots[index].value, (next) => {
        slots[index].value = typeof next === "function" ? next(slots[index].value) : next;
      }];
    },
    useRef(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { kind: "ref", value: { current: initial } };
      assert.equal(slots[index].kind, "ref");
      return slots[index].value;
    },
    useEffect(effect, dependencies) {
      const index = cursor++;
      const previous = slots[index];
      if (!previous || dependencies.some((value, position) => !Object.is(value, previous.dependencies[position]))) {
        previous?.cleanup?.();
        slots[index] = { kind: "effect", dependencies, cleanup: null };
        effects.push(() => { slots[index].cleanup = effect(); });
      }
    },
    render() {
      cursor = 0;
      globalThis.__familyAckHookHost = host;
      return resolve(recovery.FamilyDeviceSyncAckReloadRecovery({ client, storage }));
    },
    async settle() {
      for (let turn = 0; turn < 4; turn += 1) {
        host.render();
        const pending = effects;
        effects = [];
        for (const effect of pending) effect();
        for (let tick = 0; tick < 8; tick += 1) await new Promise((done) => setImmediate(done));
      }
      return host.render();
    },
    dispose() { for (const slot of slots) slot?.cleanup?.(); },
  };
  return host;
}

const adultA = "adult-synth-late-ack-a";
const adultB = "adult-synth-late-ack-b";
const compartmentA = `fcomp_${"1".repeat(32)}`;
const compartmentB = `fcomp_${"2".repeat(32)}`;
const deviceA = `fdevice_${"3".repeat(32)}`;
const deviceB = `fdevice_${"4".repeat(32)}`;
const itemA = `fitem_${"5".repeat(32)}`;
const eventA = `fdevsync_${"6".repeat(32)}`;
const operationA = `fsyncop_${"7".repeat(32)}`;
const digest = "a".repeat(64);
const batchDigest = "b".repeat(64);
const recoveryKey = "bhg.family-device-sync.ack-recovery.v1";

function device(id, adultID, compartmentID, cursor = 0) {
  return { id, adult_id: adultID, compartment_id: compartmentID, label: "Synthetic device fixture",
    state: "active", cursor, created_at: "2026-11-08T10:00:00Z" };
}

function overview(adultID, compartmentID, currentDevice) {
  return { contract_version: "bhg.family-sharing.v1", adult_id: adultID, compartment_id: compartmentID,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified", device_pairing: "not_qualified",
    revision: adultID === adultA ? 7 : 12, sync_cursor: adultID === adultA ? 1 : 0,
    items: [], devices: [currentDevice], incoming_invitations: [], outgoing_invitations: [],
    incoming_grants: [], outgoing_grants: [] };
}

test("late ACK response after owner scope refresh does not re-store or display the old receipt", async () => {
  const values = new Map();
  const storage = {
    getItem(key) { return values.get(key) ?? null; },
    setItem(key, value) { values.set(key, String(value)); },
    removeItem(key) { values.delete(key); },
  };
  const firstDevice = device(deviceA, adultA, compartmentA);
  const secondDevice = device(deviceB, adultB, compartmentB);
  let currentOverview = overview(adultA, compartmentA, firstDevice);
  let releaseAck;
  let acknowledgeCalls = 0;
  let ackStarted;
  const ackStartedPromise = new Promise((resolve) => { ackStarted = resolve; });
  const client = {
    async readCurrentOverview() { return currentOverview; },
    async readChanges(currentDevice) {
      assert.equal(currentDevice.id, deviceA);
      return { contract_version: family.familyDeviceSyncContractVersion, device: firstDevice,
        after_cursor: 0, next_cursor: 1, batch_sha256: batchDigest, events: [{
          event_id: eventA, adult_id: adultA, device_id: deviceA, operation_id: operationA, cursor: 1,
          item: { id: itemA, compartment_id: compartmentA, title: "SYNTHETIC_PRIVATE_TITLE",
            body: "SYNTHETIC_PRIVATE_BODY", content_sha256: digest, version: 2,
            created_at: "2026-11-08T10:00:00Z", updated_at: "2026-11-08T10:01:00Z" },
          occurred_at: "2026-11-08T10:01:00Z",
        }] };
    },
    acknowledgeExact(currentDevice, intent) {
      acknowledgeCalls += 1;
      assert.equal(currentDevice.id, deviceA);
      assert.equal(intent.device_id, deviceA);
      ackStarted();
      return new Promise((resolve) => { releaseAck = resolve; });
    },
  };
  const host = mountedPanel(client, storage);
  try {
    let tree = await host.settle();
    const control = (label) => {
      const found = nodes(tree, (node) => node.type === "button" && text(node) === label)[0];
      assert.ok(found, `missing ${label} button`);
      return found;
    };
    const refreshBeforeAck = control("Refresh current state");
    control("Review exact batch").props.onClick();
    tree = await host.settle();
    assert.match(text(tree), /Confirm exact batch acknowledgement/);
    const checkbox = nodes(tree, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    assert.ok(checkbox);
    checkbox.props.onChange({ target: { checked: true } });
    tree = await host.settle();
    control("Confirm exact batch acknowledgement").props.onClick();
    await ackStartedPromise;
    tree = await host.settle();
    assert.equal(acknowledgeCalls, 1);
    assert.equal(recovery.readFamilyDeviceSyncAckIntent(storage).intent?.request_dispatched, true);

    currentOverview = overview(adultB, compartmentB, secondDevice);
    refreshBeforeAck.props.onClick(); // queued earlier refresh after the authenticated adult changed
    tree = await host.settle();
    assert.doesNotMatch(text(tree), /Exact acknowledgement receipt verified|Recovered exact prior receipt/);

    releaseAck({ contract_version: family.familyDeviceSyncContractVersion,
      device: device(deviceA, adultA, compartmentA, 1),
      receipt: { adult_id: adultA, device_id: deviceA, compartment_id: compartmentA,
        after_cursor: 0, next_cursor: 1, batch_sha256: batchDigest,
        acknowledged_at: "2026-11-08T10:02:00Z", no_op: false }, replayed: false });
    tree = await host.settle();
    assert.equal(storage.getItem(recoveryKey), null,
      "the late old-owner ACK must not be repersisted after a newer owner refresh");
    assert.doesNotMatch(text(tree), /Exact acknowledgement receipt verified|Recovered exact prior receipt/);
    assert.equal(acknowledgeCalls, 1, "owner refresh and stale response do not replay the acknowledgement");

    control("Refresh current state").props.onClick();
    tree = await host.settle();
    assert.match(text(tree), new RegExp(deviceB), "the new adult can read its own active device after GET-only recovery");
    assert.doesNotMatch(text(tree), new RegExp(deviceA));
    assert.equal(acknowledgeCalls, 1);
  } finally {
    host.dispose();
  }
});
