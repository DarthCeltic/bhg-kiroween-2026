import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let recovery;
let family;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  recovery = await vite.ssrLoadModule("/src/components/FamilyDeviceSyncAckReloadRecovery.tsx");
  family = await vite.ssrLoadModule("/src/components/FamilySharingPanel.tsx");
});

after(async () => {
  await vite?.close();
});

const adultID = "adult-synth-ack-review";
const compartmentID = `fcomp_${"1".repeat(32)}`;
const deviceID = `fdevice_${"2".repeat(32)}`;
const itemID = `fitem_${"3".repeat(32)}`;
const eventID = `fdevsync_${"4".repeat(32)}`;
const operationID = `fsyncop_${"5".repeat(32)}`;
const digest = "a".repeat(64);

function device(overrides = {}) {
  return {
    id: deviceID,
    adult_id: adultID,
    compartment_id: compartmentID,
    label: "Synthetic companion fixture",
    state: "active",
    cursor: 0,
    created_at: "2026-11-06T10:00:00Z",
    ...overrides,
  };
}

function overview(overrides = {}) {
  return {
    contract_version: "bhg.family-sharing.v1",
    adult_id: adultID,
    compartment_id: compartmentID,
    retention: "service_owned_privatepersonal_candidate_unqualified",
    recovery: "close_reopen_readback_candidate_platform_unqualified",
    device_pairing: "not_qualified",
    revision: 7,
    sync_cursor: 1,
    items: [],
    devices: [device()],
    incoming_invitations: [],
    outgoing_invitations: [],
    incoming_grants: [],
    outgoing_grants: [],
    ...overrides,
  };
}

function event(overrides = {}) {
  return {
    event_id: eventID,
    adult_id: adultID,
    device_id: deviceID,
    operation_id: operationID,
    cursor: 1,
    item: {
      id: itemID,
      compartment_id: compartmentID,
      title: "SYNTHETIC_PRIVATE_TITLE_MUST_NOT_PERSIST",
      body: "SYNTHETIC_PRIVATE_BODY_MUST_NOT_PERSIST",
      content_sha256: digest,
      version: 2,
      created_at: "2026-11-06T10:00:00Z",
      updated_at: "2026-11-06T10:01:00Z",
    },
    occurred_at: "2026-11-06T10:01:00Z",
    ...overrides,
  };
}

function batch(currentDevice = device(), events = [event()], overrides = {}) {
  const after = currentDevice.cursor;
  return {
    contract_version: family.familyDeviceSyncContractVersion,
    device: currentDevice,
    after_cursor: after,
    next_cursor: after + events.length,
    batch_sha256: events.length === 0 ? "b".repeat(64) : "c".repeat(64),
    events,
    ...overrides,
  };
}

function memoryStorage(initial = null) {
  const values = new Map();
  if (initial !== null) values.set("bhg.family-device-sync.ack-recovery.v1", initial);
  return {
    getItem(key) { return values.has(key) ? values.get(key) : null; },
    setItem(key, value) { values.set(key, String(value)); },
    removeItem(key) { values.delete(key); },
    values,
  };
}

function createClient(options = {}) {
  const state = {
    overview: overview(),
    batch: batch(),
    receipt: null,
    ackCalls: [],
    readBatchCalls: 0,
    onAck: options.onAck,
  };
  const client = {
    async readCurrentOverview() { return state.overview; },
    async readChanges(currentDevice) {
      state.readBatchCalls += 1;
      if (options.readChangesError) throw new Error("synthetic read error");
      return { ...state.batch, device: currentDevice };
    },
    async acknowledgeExact(currentDevice, intent) {
      state.ackCalls.push({ device: currentDevice, intent: structuredClone(intent) });
      if (state.onAck) return state.onAck(currentDevice, intent, state);
      if (state.receipt && state.receipt.batch_sha256 === intent.batch_sha256 &&
        state.receipt.after_cursor === intent.after_cursor && state.receipt.next_cursor === intent.next_cursor) {
        return ackResult(currentDevice, intent, state.receipt, true);
      }
      if (currentDevice.cursor !== intent.after_cursor || !sameBatchForFixture(state.batch, intent)) throw new Error("synthetic conflict");
      const receipt = {
        adult_id: intent.adult_id,
        device_id: intent.device_id,
        compartment_id: intent.compartment_id,
        after_cursor: intent.after_cursor,
        next_cursor: intent.next_cursor,
        batch_sha256: intent.batch_sha256,
        acknowledged_at: "2026-11-06T10:02:00Z",
        no_op: intent.events.length === 0,
      };
      state.receipt = receipt;
      const nextDevice = device({ cursor: intent.next_cursor });
      state.overview = overview({ revision: state.overview.revision + 1, devices: [nextDevice] });
      return ackResult(nextDevice, intent, receipt, false);
    },
  };
  return { client, state };
}

function sameBatchForFixture(currentBatch, intent) {
  return currentBatch.after_cursor === intent.after_cursor && currentBatch.next_cursor === intent.next_cursor &&
    currentBatch.batch_sha256 === intent.batch_sha256 && currentBatch.events.length === intent.events.length &&
    currentBatch.events.every((entry, index) => entry.event_id === intent.events[index].event_id);
}

function ackResult(currentDevice, intent, receipt, replayed) {
  return {
    contract_version: family.familyDeviceSyncContractVersion,
    device: device({ ...currentDevice, cursor: intent.next_cursor }),
    receipt,
    replayed,
  };
}

async function prepare(client, storage) {
  return recovery.prepareFamilyDeviceSyncAckIntent(deviceID, client, storage);
}

test("preparing exact batch stores redacted metadata before any acknowledgement", async () => {
  const { client, state } = createClient();
  const storage = memoryStorage();
  const prepared = await prepare(client, storage);
  const saved = recovery.readFamilyDeviceSyncAckIntent(storage);
  const encoded = storage.values.get("bhg.family-device-sync.ack-recovery.v1");

  assert.equal(prepared.assessment.state, "retry_ready");
  assert.equal(saved.malformed, false);
  assert.equal(saved.intent.batch_sha256, "c".repeat(64));
  assert.equal(saved.intent.events[0].item_id, itemID);
  assert.equal(state.ackCalls.length, 0, "review must not send an acknowledgement");
  assert.doesNotMatch(encoded, /SYNTHETIC_PRIVATE_(?:TITLE|BODY)_MUST_NOT_PERSIST/);
  assert.doesNotMatch(encoded, /"(?:title|body)"\s*:/);
});

test("lost acknowledgement response reloads exact cursor receipt only after explicit confirmation", async () => {
  const storage = memoryStorage();
  const { client, state } = createClient({
    onAck(currentDevice, intent, shared) {
      if (shared.receipt) return ackResult(currentDevice, intent, shared.receipt, true);
      const receipt = {
        adult_id: intent.adult_id,
        device_id: intent.device_id,
        compartment_id: intent.compartment_id,
        after_cursor: intent.after_cursor,
        next_cursor: intent.next_cursor,
        batch_sha256: intent.batch_sha256,
        acknowledged_at: "2026-11-06T10:02:00Z",
        no_op: false,
      };
      shared.receipt = receipt;
      shared.overview = overview({ revision: 8, devices: [device({ cursor: intent.next_cursor })] });
      throw new Error("server accepted; response lost");
    },
  });
  const prepared = await prepare(client, storage);
  const uncertain = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, prepared.assessment, true, client, storage);
  assert.equal(uncertain.state, "blocked");
  assert.match(uncertain.message, /uncertain/);
  assert.ok(recovery.readFamilyDeviceSyncAckIntent(storage).intent, "the exact intent remains after an uncertain result");
  assert.equal(state.ackCalls.length, 1);

  const afterReload = recovery.readFamilyDeviceSyncAckIntent(storage).intent;
  const review = await recovery.inspectFamilyDeviceSyncAckAfterReload(afterReload, client);
  assert.equal(review.state, "replay_ready");
  assert.equal(state.ackCalls.length, 1, "reload inspection must never acknowledge automatically");
  const denied = await recovery.confirmFamilyDeviceSyncAckRecovery(afterReload, review, false, client, storage);
  assert.equal(denied.state, "blocked");
  assert.equal(state.ackCalls.length, 1, "unchecked recovery must send no request");

  const receipt = {
    ...state.receipt,
    acknowledged_at: "2026-11-06T10:02:00Z",
  };
  state.onAck = (currentDevice, intent) => ackResult(currentDevice, intent, receipt, true);
  const recovered = await recovery.confirmFamilyDeviceSyncAckRecovery(afterReload, review, true, client, storage);
  assert.equal(recovered.state, "receipt_recovered");
  assert.equal(recovered.replayed, true);
  assert.equal(recovered.receipt.batch_sha256, "c".repeat(64));
  assert.equal(state.ackCalls.length, 2);
  assert.equal(storage.getItem("bhg.family-device-sync.ack-recovery.v1"), null);
});

test("same no-op receipt can be explicitly recovered after a later event is appended", async () => {
  const storage = memoryStorage();
  const noOpBatch = batch(device(), [], { batch_sha256: "d".repeat(64) });
  const { client, state } = createClient();
  state.batch = noOpBatch;
  const prepared = await prepare(client, storage);
  state.receipt = {
    adult_id: adultID,
    device_id: deviceID,
    compartment_id: compartmentID,
    after_cursor: 0,
    next_cursor: 0,
    batch_sha256: "d".repeat(64),
    acknowledged_at: "2026-11-06T10:03:00Z",
    no_op: true,
  };
  state.overview = overview({ revision: 8, sync_cursor: 1, devices: [device({ cursor: 0 })] });
  state.batch = batch(device(), [event({ cursor: 1, event_id: `fdevsync_${"6".repeat(32)}` })], { batch_sha256: "e".repeat(64) });

  const assessment = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
  assert.equal(assessment.state, "replay_ready");
  assert.equal(assessment.batch_matches, false);
  assert.match(assessment.message, /newer batch/);
  assert.equal(state.ackCalls.length, 0);

  const beforeRevision = state.overview.revision;
  const replay = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, assessment, true, client, storage);
  assert.equal(replay.state, "receipt_recovered");
  assert.equal(replay.replayed, true);
  assert.equal(state.overview.devices[0].cursor, 0);
  assert.equal(state.overview.revision, beforeRevision);
  assert.equal(state.ackCalls.length, 1);
});

test("changed digest, cursor jump, revoked device, or cross-adult overview block without acknowledgement", async (t) => {
  const cases = [
    ["changed batch digest", (state) => { state.batch = batch(device(), [event()], { batch_sha256: "f".repeat(64) }); }],
    ["cursor jump", (state) => { state.overview = overview({ devices: [device({ cursor: 9 })] }); }],
    ["revoked device", (state) => { state.overview = overview({ devices: [device({ state: "revoked" })] }); }],
    ["different adult", (state) => { state.overview = overview({ adult_id: "adult-synth-other" }); }],
  ];
  for (const [name, mutate] of cases) {
    await t.test(name, async () => {
      const storage = memoryStorage();
      const { client, state } = createClient();
      const prepared = await prepare(client, storage);
      mutate(state);
      const assessment = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
      assert.equal(assessment.state, "blocked");
      const result = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, assessment, true, client, storage);
      assert.equal(result.state, "blocked");
      assert.equal(state.ackCalls.length, 0);
    });
  }
});

test("exact retry requires unchanged current batch and fresh overview before POST", async () => {
  const storage = memoryStorage();
  const { client, state } = createClient();
  const prepared = await prepare(client, storage);
  const assessment = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
  assert.equal(assessment.state, "retry_ready");
  const result = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, assessment, true, client, storage);
  assert.equal(result.state, "receipt_recovered");
  assert.equal(state.ackCalls.length, 1);
  assert.equal(state.ackCalls[0].intent.batch_sha256, prepared.intent.batch_sha256);
  assert.equal(state.overview.devices[0].cursor, 1);
});

test("rendered conflict compares saved and current checkpoints and blocks until the same batch is re-reviewed", async () => {
  const storage = memoryStorage();
  const { client, state } = createClient();
  const prepared = await prepare(client, storage);
  const changedEvent = event({ operation_id: `fsyncop_${"6".repeat(32)}`, item: { ...event().item, version: 3, content_sha256: "d".repeat(64) } });
  state.overview = overview({ revision: 8, devices: [device({ cursor: 0 })] });
  state.batch = batch(device(), [changedEvent], { batch_sha256: "f".repeat(64) });

  const conflict = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
  assert.equal(conflict.state, "blocked");
  assert.equal(conflict.current_revision, 8);
  assert.equal(conflict.current_cursor, 0);
  assert.equal(conflict.batch_matches, false);
  assert.equal(conflict.current_batch.batch_sha256, "f".repeat(64));
  assert.equal(conflict.current_batch.events[0].item_version, 3);
  assert.equal(conflict.current_batch.events[0].content_sha256, "d".repeat(64));

  const mismatchMarkup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment: conflict,
    confirmed: true,
    disabled: false,
    onConfirm() {},
    onRefresh() {},
  }));
  assert.match(mismatchMarkup, /Current batch differs from saved batch/);
  assert.match(mismatchMarkup, /No acknowledgement can be retried unless a fresh read confirms this same saved batch identity/);
  assert.match(mismatchMarkup, /Saved batch digest/);
  assert.match(mismatchMarkup, /Current batch digest/);
  assert.match(mismatchMarkup, new RegExp(prepared.intent.batch_sha256));
  assert.match(mismatchMarkup, new RegExp("f".repeat(64)));
  assert.match(mismatchMarkup, /Current redacted event identities/);
  assert.match(mismatchMarkup, /v3/);
  assert.match(mismatchMarkup, new RegExp(changedEvent.operation_id));
  assert.match(mismatchMarkup, new RegExp(operationID));
  assert.match(mismatchMarkup, /Acknowledgement blocked/);
  assert.match(mismatchMarkup, /disabled=""/);

  const denied = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, conflict, true, client, storage);
  assert.equal(denied.state, "blocked");
  assert.equal(state.ackCalls.length, 0, "a mismatch cannot send the old acknowledgement even if the checkbox was already checked");

  state.overview = overview({ revision: 9, devices: [device({ cursor: 0 })] });
  state.batch = batch(device(), [event()], { batch_sha256: prepared.intent.batch_sha256 });
  const reReviewed = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
  assert.equal(reReviewed.state, "retry_ready");
  assert.equal(reReviewed.batch_matches, true);
  assert.equal(reReviewed.current_batch.batch_sha256, prepared.intent.batch_sha256);
  assert.deepEqual(reReviewed.current_batch.events, prepared.intent.events);
  const uncheckedMarkup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment: reReviewed,
    confirmed: false,
    disabled: false,
    onConfirm() {},
    onRefresh() {},
  }));
  assert.match(uncheckedMarkup, /Exact saved batch matched/);
  assert.match(uncheckedMarkup, /Confirm exact batch acknowledgement/);
  assert.match(uncheckedMarkup, /disabled=""/);
  const unchecked = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, reReviewed, false, client, storage);
  assert.equal(unchecked.state, "blocked");
  assert.equal(state.ackCalls.length, 0, "same-batch re-review still requires a fresh explicit confirmation");

  const acknowledged = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, reReviewed, true, client, storage);
  assert.equal(acknowledged.state, "receipt_recovered");
  assert.equal(state.ackCalls.length, 1);
  assert.equal(state.ackCalls[0].intent.batch_sha256, prepared.intent.batch_sha256);
  assert.equal(state.ackCalls[0].intent.next_cursor, prepared.intent.next_cursor);
});

test("no-op receipt re-review detects changed current events before requesting the same saved receipt", async () => {
  const storage = memoryStorage();
  const noOpBatch = batch(device(), [], { batch_sha256: "b".repeat(64) });
  const { client, state } = createClient();
  state.batch = noOpBatch;
  const prepared = await prepare(client, storage);
  state.receipt = {
    adult_id: adultID,
    device_id: deviceID,
    compartment_id: compartmentID,
    after_cursor: 0,
    next_cursor: 0,
    batch_sha256: noOpBatch.batch_sha256,
    acknowledged_at: "2026-11-06T10:05:00Z",
    no_op: true,
  };
  state.overview = overview({ revision: 8, sync_cursor: 1, devices: [device({ cursor: 0 })] });
  const firstNewEvent = event({ event_id: `fdevsync_${"6".repeat(32)}` });
  state.batch = batch(device(), [firstNewEvent], { batch_sha256: "c".repeat(64) });
  const firstReview = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
  assert.equal(firstReview.state, "replay_ready");
  assert.equal(firstReview.batch_matches, false);

  state.batch = batch(device(), [event({
    event_id: `fdevsync_${"7".repeat(32)}`,
    operation_id: `fsyncop_${"7".repeat(32)}`,
    item: { ...event().item, version: 3, content_sha256: "d".repeat(64) },
  })], { batch_sha256: "e".repeat(64) });
  const staleReview = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, firstReview, true, client, storage);
  assert.equal(staleReview.state, "blocked");
  assert.match(staleReview.message, /changed after review/);
  assert.equal(state.ackCalls.length, 0, "changed current events cannot be mistaken for the reviewed no-op result");

  const refreshedReview = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
  assert.equal(refreshedReview.state, "replay_ready");
  assert.equal(refreshedReview.current_batch.events[0].item_version, 3);
  const recovered = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, refreshedReview, true, client, storage);
  assert.equal(recovered.state, "receipt_recovered");
  assert.equal(recovered.replayed, true);
  assert.equal(state.ackCalls.length, 1);
  assert.equal(state.ackCalls[0].intent.batch_sha256, noOpBatch.batch_sha256);
  assert.equal(state.ackCalls[0].intent.events.length, 0, "the request remains bound to the original no-op batch, not newer events");
  assert.equal(state.overview.devices[0].cursor, 0);
  assert.equal(state.batch.events[0].event_id, `fdevsync_${"7".repeat(32)}`);
});

test("unreadable no-op batch is shown as unknown and can request only its stored receipt after review", async () => {
  const storage = memoryStorage();
  const noOpBatch = batch(device(), [], { batch_sha256: "b".repeat(64) });
  const { client, state } = createClient();
  state.batch = noOpBatch;
  const prepared = await prepare(client, storage);
  state.receipt = {
    adult_id: adultID,
    device_id: deviceID,
    compartment_id: compartmentID,
    after_cursor: 0,
    next_cursor: 0,
    batch_sha256: noOpBatch.batch_sha256,
    acknowledged_at: "2026-11-06T10:06:00Z",
    no_op: true,
  };
  const unavailableBatchClient = {
    ...client,
    async readChanges() { throw new Error("current batch unavailable"); },
  };

  const assessment = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, unavailableBatchClient);
  assert.equal(assessment.state, "replay_ready");
  assert.equal(assessment.batch_matches, null);
  assert.equal(assessment.current_batch, null);
  const markup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment,
    confirmed: false,
    disabled: false,
    onConfirm() {},
    onRefresh() {},
  }));
  assert.match(markup, /No-op batch not re-read; receipt lookup only/);
  assert.match(markup, /Current batch digest[\s\S]*not verified/);
  assert.match(markup, /Only the stored receipt can be requested/);
  assert.equal(state.ackCalls.length, 0);

  const recovered = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, assessment, true, unavailableBatchClient, storage);
  assert.equal(recovered.state, "receipt_recovered");
  assert.equal(recovered.replayed, true);
  assert.equal(state.ackCalls.length, 1);
  assert.equal(state.ackCalls[0].intent.events.length, 0);
  assert.equal(state.overview.devices[0].cursor, 0);
});

test("malformed saved state and changed action scope cannot be retried", async () => {
  const storage = memoryStorage("{not-json");
  assert.deepEqual(recovery.readFamilyDeviceSyncAckIntent(storage), { intent: null, malformed: true });
  storage.setItem("bhg.family-device-sync.ack-recovery.v1", "x".repeat(65 * 1024));
  assert.deepEqual(recovery.readFamilyDeviceSyncAckIntent(storage), { intent: null, malformed: true });
  const { client, state } = createClient();
  const metadataStorage = memoryStorage();
  const prepared = await prepare(client, metadataStorage);
  const injectedBody = JSON.parse(metadataStorage.getItem("bhg.family-device-sync.ack-recovery.v1"));
  injectedBody.events[0].body = "SYNTHETIC_PRIVATE_BODY_MUST_NOT_BE_ACCEPTED";
  metadataStorage.setItem("bhg.family-device-sync.ack-recovery.v1", JSON.stringify(injectedBody));
  assert.deepEqual(recovery.readFamilyDeviceSyncAckIntent(metadataStorage), { intent: null, malformed: true },
    "saved event identity rejects extra content fields rather than treating them as redacted metadata");
  const changed = { ...prepared.intent, batch_sha256: "f".repeat(64) };
  const denied = await recovery.confirmFamilyDeviceSyncAckRecovery(changed, prepared.assessment, true, client, storage);
  assert.equal(denied.state, "blocked");
  assert.equal(state.ackCalls.length, 0);
});

test("blocked uncertain receipt exposes only an explicit local-reference discard", async () => {
  const storage = memoryStorage();
  const { client, state } = createClient();
  const prepared = await prepare(client, storage);
  assert.equal(recovery.discardFamilyDeviceSyncAckIntent(storage, prepared.intent, false), false,
    "discard without the separate confirmation must leave the exact recovery binding intact");
  const altered = { ...prepared.intent, batch_sha256: "f".repeat(64) };
  assert.equal(recovery.discardFamilyDeviceSyncAckIntent(storage, altered, true), false,
    "a changed digest cannot discard another exact batch reference");
  assert.equal(recovery.discardFamilyDeviceSyncAckIntent(storage, prepared.intent, true), true,
    "confirmed discard removes the exact tab reference");
  assert.equal(recovery.readFamilyDeviceSyncAckIntent(storage).intent, null);
  assert.equal(state.ackCalls.length, 0, "discard is local metadata cleanup and sends no acknowledgement");

  const markup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckBlockedReferenceView, {
    confirmed: false,
    disabled: false,
    onConfirmedChange() {},
    onDiscard() {},
  }));
  assert.match(markup, /removes only this tab(?:&#x27;|')s reference/i);
  assert.match(markup, /cannot undo or determine whether the service acknowledged the batch/i);
  assert.match(markup, /Discard blocked tab reference/);
  assert.match(markup, /disabled=""/);
});

test("same digest with changed event version or content is blocked, as is revocation between review and POST", async (t) => {
  await t.test("version and content drift", async () => {
    const storage = memoryStorage();
    const { client, state } = createClient();
    const prepared = await prepare(client, storage);
    state.batch = batch(device(), [event({ item: { ...event().item, version: 3 } })], { batch_sha256: prepared.intent.batch_sha256 });
    const assessment = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
    assert.equal(assessment.state, "blocked");
    assert.equal(state.ackCalls.length, 0);
  });

  await t.test("device revoked after exact preview", async () => {
    const storage = memoryStorage();
    const { client, state } = createClient();
    const prepared = await prepare(client, storage);
    let reads = 0;
    const racingClient = {
      ...client,
      async readCurrentOverview() {
        reads += 1;
        if (reads === 2) {
          state.overview = overview({ revision: 8, devices: [device({ state: "revoked" })] });
        }
        return state.overview;
      },
    };
    const assessment = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, racingClient);
    assert.equal(assessment.state, "retry_ready");
    const result = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, assessment, true, racingClient, storage);
    assert.equal(result.state, "blocked");
    assert.equal(state.ackCalls.length, 0);
  });
});

test("component names session-only synthetic limits and renders exact event identity without body", () => {
  const { client } = createClient();
  const markup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckReloadRecovery, { client, storage: memoryStorage() }));
  assert.match(markup, /Recover an uncertain batch acknowledgement/);
  assert.match(markup, /Session-only recovery/);
  assert.match(markup, /candidate evidence only/i);
  const view = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment: {
      state: "retry_ready",
      adult_id: adultID,
      device_id: deviceID,
      compartment_id: compartmentID,
      current_revision: 7,
      current_cursor: 0,
      batch_matches: true,
      message: "Exact synthetic batch is current.",
      intent: {
        schema_version: 1,
        adult_id: adultID,
        device_id: deviceID,
        compartment_id: compartmentID,
        after_cursor: 0,
        next_cursor: 1,
        batch_sha256: "c".repeat(64),
        events: [{ event_id: eventID, adult_id: adultID, device_id: deviceID, operation_id: operationID, cursor: 1, item_id: itemID, item_version: 2, content_sha256: digest }],
      },
    },
    confirmed: false,
    disabled: false,
    onConfirm() {},
    onRefresh() {},
  }));
  assert.match(view, new RegExp(eventID));
  assert.match(view, new RegExp(itemID));
  assert.doesNotMatch(view, /SYNTHETIC_PRIVATE_(?:TITLE|BODY)_MUST_NOT_PERSIST/);
});

test("API client posts only exact cursor range and digest with synthetic contract", async () => {
  const { client: sourceClient } = createClient();
  const storage = memoryStorage();
  const prepared = await prepare(sourceClient, storage);
  let request;
  const fetcher = async (url, init) => {
    request = { url: String(url), init };
    return new Response(JSON.stringify(ackResult(device({ cursor: 1 }), prepared.intent, {
      adult_id: adultID,
      device_id: deviceID,
      compartment_id: compartmentID,
      after_cursor: 0,
      next_cursor: 1,
      batch_sha256: prepared.intent.batch_sha256,
      acknowledged_at: "2026-11-06T10:04:00Z",
      no_op: false,
    }, false)), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  const apiClient = recovery.createFamilyDeviceSyncAckRecoveryClient(fetcher);
  const response = await apiClient.acknowledgeExact(device(), prepared.intent);
  assert.equal(response.receipt.batch_sha256, prepared.intent.batch_sha256);
  assert.equal(request.url, `/api/v1/family-sharing/v1/devices/${deviceID}/ack`);
  assert.equal(request.init.method, "POST");
  assert.equal(request.init.credentials, "same-origin");
  assert.equal(request.init.cache, "no-store");
  assert.deepEqual(JSON.parse(request.init.body), {
    contract_version: family.familyDeviceSyncContractVersion,
    after_cursor: 0,
    next_cursor: 1,
    batch_sha256: prepared.intent.batch_sha256,
    confirm_exact_batch: true,
  });
});
