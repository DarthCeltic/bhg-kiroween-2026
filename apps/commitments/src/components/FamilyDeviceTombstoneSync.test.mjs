import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let family;
let recovery;
before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    server: { middlewareMode: true, ws: false } });
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
  recovery = await vite.ssrLoadModule("/src/components/FamilyDeviceSyncAckReloadRecovery.tsx");
});
after(async () => { await vite?.close(); });

const adultID = "adult-synth-tombstone-owner";
const compartmentID = "fcomp_" + "1".repeat(32);
const deviceID = "fdevice_" + "2".repeat(32);
const targetID = "fitem_" + "3".repeat(32);
const siblingID = "fitem_" + "4".repeat(32);
const zeroTime = "0001-01-01T00:00:00Z";
const timestamp = "2026-11-07T12:00:00Z";
const targetBody = "SYNTHETIC_FORGOTTEN_PRIVATE_BODY";
const siblingBody = "Synthetic sibling body survives in this reviewed batch.";

function sha256(payload) { return createHash("sha256").update(payload).digest("hex"); }
function eventID(cursor) { return "fdevsync_" + sha256(JSON.stringify({ adult_id: adultID, cursor })).slice(0, 32); }
function device(overrides = {}) {
  return { id: deviceID, adult_id: adultID, compartment_id: compartmentID, label: "Synthetic later device",
    state: "active", cursor: 0, created_at: timestamp, ...overrides };
}
function zeroItem() {
  return { id: "", compartment_id: "", title: "", body: "", content_sha256: "", version: 0,
    created_at: zeroTime, updated_at: zeroTime };
}
function tombstone(overrides = {}) {
  return { event_id: eventID(1), adult_id: adultID, cursor: 1, item: zeroItem(),
    forgotten_item_id: targetID, occurred_at: timestamp, ...overrides };
}
function siblingItem() {
  return { id: siblingID, compartment_id: compartmentID, title: "Synthetic sibling", body: siblingBody,
    content_sha256: "a".repeat(64), version: 1, created_at: timestamp, updated_at: timestamp,
    source_id: "synth-sibling-source", source_ref: "synth-sibling-ref",
    citation_sha256: "b".repeat(64), citation_quote: "Synthetic sibling" };
}
function siblingEvent() {
  return { event_id: eventID(2), adult_id: adultID, cursor: 2, item: siblingItem(), occurred_at: timestamp };
}
function digestIdentity(event) {
  return {
    event_id: event.event_id, adult_id: event.adult_id, device_id: event.device_id ?? "",
    operation_id: event.operation_id ?? "", cursor: event.cursor, item_id: event.item.id,
    compartment_id: event.item.compartment_id, item_version: event.item.version,
    content_sha256: event.item.content_sha256,
    ...(event.item.citation_sha256 ? { citation_sha256: event.item.citation_sha256 } : {}),
    ...(event.forgotten_item_id ? { forgotten_item_id: event.forgotten_item_id } : {}),
  };
}
function batch(events = [tombstone(), siblingEvent()], overrides = {}) {
  const result = { contract_version: family.familyDeviceSyncContractVersion, device: device(),
    after_cursor: 0, next_cursor: events.length, events, ...overrides };
  result.batch_sha256 = sha256(JSON.stringify({ adult_id: adultID, device_id: deviceID,
    compartment_id: compartmentID, after_cursor: result.after_cursor, next_cursor: result.next_cursor,
    events: result.events.map(digestIdentity) }));
  return result;
}
function jsonResponse(value, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}
function memoryStorage() {
  const values = new Map();
  return { values, getItem(key) { return values.get(key) ?? null; },
    setItem(key, value) { values.set(key, String(value)); }, removeItem(key) { values.delete(key); } };
}

test("exact tombstone and sibling survive batch validation and local delete before ack", async () => {
  const exact = batch();
  const fetched = await family.loadSyntheticFamilyDeviceChanges(device(), async () => jsonResponse(exact));
  assert.equal(fetched.batch_sha256, exact.batch_sha256);
  assert.equal(family.isExactFamilyDeviceForgetEvent(fetched.events[0]), true);
  const seeded = { [targetID]: { ...siblingItem(), id: targetID, body: targetBody } };
  const applied = await family.applyFamilyDeviceBatchToSessionItems(seeded, device(), fetched);
  assert.equal(Object.hasOwn(applied, targetID), false);
  assert.equal(applied[siblingID].body, siblingBody);
  const order = [];
  const storage = memoryStorage();
  let savedIntent = "";
  const originalSet = storage.setItem;
  storage.setItem = (key, value) => { savedIntent = String(value); originalSet(key, value); };
  const ack = await family.applyReviewedFamilyDeviceBatchAndAcknowledge(seeded, device(), fetched, true,
    (items) => { order.push("local-delete"); assert.equal(Object.hasOwn(items, targetID), false); },
    async (path, init) => {
      order.push("ack-post");
      assert.match(path, /\/devices\/fdevice_[0-9a-f]{32}\/ack$/);
      assert.equal(JSON.parse(init.body).batch_sha256, exact.batch_sha256);
      return jsonResponse({ contract_version: family.familyDeviceSyncContractVersion,
        device: device({ cursor: exact.next_cursor }), replayed: false,
        receipt: { adult_id: adultID, device_id: deviceID, compartment_id: compartmentID,
          after_cursor: 0, next_cursor: exact.next_cursor, batch_sha256: exact.batch_sha256,
          acknowledged_at: timestamp, no_op: false } });
    }, storage);
  assert.deepEqual(order, ["local-delete", "ack-post"]);
  assert.equal(ack.device.cursor, 2);
  assert.equal(JSON.parse(savedIntent).schema_version, 2);
  assert.equal(savedIntent.includes(targetBody), false);
  assert.equal(savedIntent.includes(siblingBody), false);
  assert.equal(savedIntent.includes("citation_quote"), false);
});

test("unknown marker shape, old event ID, and mismatched batch digest fail before apply or ack", async () => {
  const exact = batch();
  const invalidCases = [
    { name: "retained body", value: batch([tombstone({ item: { ...zeroItem(), body: targetBody } }), siblingEvent()]) },
    { name: "unknown field", value: batch([tombstone({ unknown_event: true }), siblingEvent()]) },
    { name: "old event ID", value: batch([tombstone({ event_id: "fdevsync_" + "e".repeat(32) }), siblingEvent()]) },
    { name: "wrong digest", value: { ...exact, batch_sha256: "f".repeat(64) } },
  ];
  for (const { name, value } of invalidCases) {
    let posts = 0;
    await assert.rejects(family.loadSyntheticFamilyDeviceChanges(device(), async () => jsonResponse(value)),
      /unsupported device event|tombstone batch/iu, name);
    await assert.rejects(family.applyReviewedFamilyDeviceBatchAndAcknowledge({}, device(), value, true,
      () => { posts += 1; }, async () => { posts += 1; return jsonResponse({}); }, memoryStorage()),
      /synthetic device batch|tombstone batch/iu, name);
    assert.equal(posts, 0, name + " caused a local update or POST");
  }
});

test("redacted v2 recovery intent binds tombstone ID and blocks retry without local apply", async () => {
  const exact = batch();
  const storage = memoryStorage();
  const intent = recovery.persistReviewedFamilyDeviceSyncAckBatch(storage, device(), exact);
  assert.equal(intent.schema_version, 2);
  assert.equal(intent.events[0].forgotten_item_id, targetID);
  assert.equal(Object.hasOwn(intent.events[0], "item_id"), false);
  assert.deepEqual(recovery.readFamilyDeviceSyncAckIntent(storage).intent, intent);
  const tampered = structuredClone(intent);
  tampered.events[0].forgotten_item_id = siblingID;
  storage.setItem("bhg.family-device-sync.ack-recovery.v1", JSON.stringify(tampered));
  assert.equal(recovery.readFamilyDeviceSyncAckIntent(storage).malformed, false,
    "a different valid ID needs a current-batch comparison rather than becoming authority");
  storage.setItem("bhg.family-device-sync.ack-recovery.v1", JSON.stringify(intent));
  let ackCalls = 0;
  const client = { async readCurrentOverview() {
      return { adult_id: adultID, compartment_id: compartmentID, revision: 9, sync_cursor: 2,
        devices: [device()] };
    }, async readChanges() { return exact; }, async acknowledgeExact() { ackCalls += 1; throw new Error("must not ack"); } };
  const mismatched = await recovery.inspectFamilyDeviceSyncAckAfterReload(tampered, client);
  assert.equal(mismatched.state, "blocked");
  assert.equal(ackCalls, 0);
  const assessment = await recovery.inspectFamilyDeviceSyncAckAfterReload(intent, client);
  assert.equal(assessment.state, "replay_ready", "a possibly dispatched tombstone has only the exact GET receipt path");
  const outcome = await recovery.confirmFamilyDeviceSyncAckRecovery(intent, assessment, true, client, storage);
  assert.equal(outcome.state, "blocked");
  assert.match(outcome.message, /no exact read-only receipt lookup/iu);
  assert.equal(ackCalls, 0);
});
