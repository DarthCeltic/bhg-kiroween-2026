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
    receiptReadCalls: [],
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
    async readExactReceipt(currentDevice, intent) {
      state.receiptReadCalls.push({ device: currentDevice, intent: structuredClone(intent) });
      if (!state.receipt || state.receipt.device_id !== intent.device_id || state.receipt.adult_id !== intent.adult_id ||
        state.receipt.compartment_id !== intent.compartment_id || state.receipt.after_cursor !== intent.after_cursor ||
        state.receipt.next_cursor !== intent.next_cursor || state.receipt.batch_sha256 !== intent.batch_sha256) {
        throw new Error("exact synthetic receipt not found");
      }
      return ackResult(device({ ...currentDevice, cursor: intent.next_cursor }), intent, state.receipt, true);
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
  assert.equal(saved.intent.request_dispatched, false);
  assert.equal(saved.intent.request_base_revision, null);
  assert.equal(saved.intent.events[0].item_id, itemID);
  assert.equal(state.ackCalls.length, 0, "review must not send an acknowledgement");
  assert.doesNotMatch(encoded, /SYNTHETIC_PRIVATE_(?:TITLE|BODY)_MUST_NOT_PERSIST/);
  assert.doesNotMatch(encoded, /"(?:title|body)"\s*:/);
});

test("legacy unknown dispatch and failed dispatch-marker storage never send an ACK", async () => {
  const { client, state } = createClient();
  const storage = memoryStorage();
  const prepared = await prepare(client, storage);
  const legacy = { ...prepared.intent };
  delete legacy.request_dispatched;
  delete legacy.request_base_revision;
  storage.setItem("bhg.family-device-sync.ack-recovery.v1", JSON.stringify(legacy));
  const remounted = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
  assert.equal(remounted.assessment.state, "replay_ready", "old saved references have unknown dispatch state");
  assert.match(remounted.assessment.message, /outcome is UNKNOWN/);
  const unknown = await recovery.confirmFamilyDeviceSyncAckRecovery(
    remounted.intent, remounted.assessment, true, client, storage);
  assert.equal(unknown.state, "blocked");
  assert.match(unknown.message, /UNKNOWN/);
  assert.equal(state.ackCalls.length, 0);
  assert.equal(state.receiptReadCalls.length, 1);
  assert.throws(() => recovery.storeFamilyDeviceSyncAckIntent(storage, prepared.intent), /may already have been dispatched/,
    "a prepared reference cannot downgrade a legacy uncertain reference");

  const unreliable = memoryStorage();
  let writes = 0;
  const failedMarkerStorage = {
    getItem: unreliable.getItem,
    removeItem: unreliable.removeItem,
    setItem(key, value) {
      writes += 1;
      if (writes > 1) throw new Error("synthetic tab storage unavailable during dispatch");
      unreliable.setItem(key, value);
    },
  };
  const pending = await prepare(client, failedMarkerStorage);
  const denied = await recovery.confirmFamilyDeviceSyncAckRecovery(
    pending.intent, pending.assessment, true, client, failedMarkerStorage);
  assert.equal(denied.state, "blocked");
  assert.match(denied.message, /No acknowledgement was sent/);
  assert.equal(state.ackCalls.length, 0, "the POST must follow a verified persisted dispatch marker");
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

  const recovered = await recovery.confirmFamilyDeviceSyncAckRecovery(afterReload, review, true, client, storage);
  assert.equal(recovered.state, "receipt_recovered");
  assert.equal(recovered.replayed, true);
  assert.equal(recovered.receipt.batch_sha256, "c".repeat(64));
  assert.equal(state.ackCalls.length, 1, "receipt recovery must not send a second acknowledgement");
  assert.equal(state.receiptReadCalls.length, 1, "the exact prior receipt is recovered through its read-only client seam");
  assert.equal(storage.getItem("bhg.family-device-sync.ack-recovery.v1"), null);
});

test("corrupt acknowledgement response is recovered by exact GET without a duplicate acknowledgement", async () => {
  const storage = memoryStorage();
  const { client: baseClient, state } = createClient();
  const client = {
    ...baseClient,
    async acknowledgeExact(currentDevice, intent) {
      const accepted = await baseClient.acknowledgeExact(currentDevice, intent);
      return { ...accepted, receipt: { ...accepted.receipt, title: "SYNTHETIC_CORRUPT_RECEIPT_TITLE" } };
    },
  };
  const prepared = await prepare(client, storage);
  const corrupt = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, prepared.assessment, true, client, storage);
  assert.equal(corrupt.state, "blocked");
  assert.equal(corrupt.receipt, null);
  assert.equal(state.ackCalls.length, 1);
  assert.equal(state.receiptReadCalls.length, 0);
  assert.equal(recovery.readFamilyDeviceSyncAckIntent(storage).intent.request_dispatched, true,
    "the redacted exact reference records dispatch until a separate receipt read validates it");

  const replayReview = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
  assert.equal(replayReview.state, "replay_ready");
  const markup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment: replayReview,
    confirmed: true,
    disabled: false,
    readOnlyReceiptAvailable: true,
    onConfirm() {},
    onRefresh() {},
  }));
  assert.match(markup, /Request exact prior receipt/);
  assert.doesNotMatch(markup, /SYNTHETIC_CORRUPT_RECEIPT_TITLE/);

  const recovered = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, replayReview, true, client, storage);
  assert.equal(recovered.state, "receipt_recovered");
  assert.equal(recovered.replayed, true);
  assert.equal(recovered.receipt.batch_sha256, prepared.intent.batch_sha256);
  assert.equal(state.ackCalls.length, 1, "receipt recovery performs no second acknowledgement request");
  assert.equal(state.receiptReadCalls.length, 1, "the exact receipt is read once through the read-only capability");
  assert.equal(state.overview.devices[0].cursor, prepared.intent.next_cursor, "the cursor advances only once");
  assert.equal(storage.getItem("bhg.family-device-sync.ack-recovery.v1"), null);
});

test("corrupt acknowledgement recovery remains blocked when read-only receipt lookup is unavailable", async () => {
  const storage = memoryStorage();
  const { client: baseClient, state } = createClient();
  const client = {
    readCurrentOverview: baseClient.readCurrentOverview,
    readChanges: baseClient.readChanges,
    async acknowledgeExact(currentDevice, intent) {
      const accepted = await baseClient.acknowledgeExact(currentDevice, intent);
      return { ...accepted, receipt: { ...accepted.receipt, body: "SYNTHETIC_CORRUPT_RECEIPT_BODY" } };
    },
  };
  const prepared = await prepare(client, storage);
  const corrupt = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, prepared.assessment, true, client, storage);
  assert.equal(corrupt.state, "blocked");
  assert.equal(state.ackCalls.length, 1);
  const replayReview = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
  assert.equal(replayReview.state, "replay_ready");
  const markup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment: replayReview,
    confirmed: true,
    disabled: false,
    readOnlyReceiptAvailable: false,
    onConfirm() { assert.fail("no read-only receipt capability must disable replay"); },
    onRefresh() {},
  }));
  assert.match(markup, /no exact GET receipt reader/i);
  assert.match(markup, /no second acknowledgement can be requested/i);
  assert.match(markup, /Request exact prior receipt/);
  assert.match(markup, /disabled=""/);

  const blocked = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, replayReview, true, client, storage);
  assert.equal(blocked.state, "blocked");
  assert.match(blocked.message, /no exact read-only receipt lookup/);
  assert.equal(state.ackCalls.length, 1, "missing GET capability cannot fall back to a second POST");
  assert.equal(state.receiptReadCalls.length, 0);
});

test("revocation or compartment change during exact receipt lookup blocks recovery without another acknowledgement", async (t) => {
  for (const change of ["revoked device", "changed compartment"]) {
    await t.test(change, async () => {
      const storage = memoryStorage();
      const { client: baseClient, state } = createClient();
      const client = {
        ...baseClient,
        async acknowledgeExact(currentDevice, intent) {
          const accepted = await baseClient.acknowledgeExact(currentDevice, intent);
          return { ...accepted, receipt: { ...accepted.receipt, body: "SYNTHETIC_CORRUPT_ACK_BODY" } };
        },
        async readExactReceipt(currentDevice, intent) {
          const result = await baseClient.readExactReceipt(currentDevice, intent);
          state.overview = change === "revoked device"
            ? overview({ revision: state.overview.revision + 1, devices: [device({ state: "revoked", cursor: intent.next_cursor })] })
            : overview({ revision: state.overview.revision + 1, compartment_id: `fcomp_${"9".repeat(32)}`, devices: [] });
          return result;
        },
      };
      const prepared = await prepare(client, storage);
      const corrupt = await recovery.confirmFamilyDeviceSyncAckRecovery(
        prepared.intent, prepared.assessment, true, client, storage,
      );
      assert.equal(corrupt.state, "blocked");
      assert.equal(corrupt.receipt, null);
      assert.equal(state.ackCalls.length, 1, "only the original acknowledgement was sent");

      const replayReview = await recovery.inspectFamilyDeviceSyncAckAfterReload(prepared.intent, client);
      assert.equal(replayReview.state, "replay_ready", "the accepted result can be considered only for explicit read-only receipt recovery");
      const recovered = await recovery.confirmFamilyDeviceSyncAckRecovery(
        prepared.intent, replayReview, true, client, storage,
      );
      assert.equal(recovered.state, "blocked");
      assert.equal(recovered.receipt, null, "a receipt is not exposed after the final scope check fails");
      assert.match(recovered.message, change === "revoked device" ? /device.*changed/i : /compartment.*changed/i);
      assert.equal(state.ackCalls.length, 1, "recovery never sends a duplicate acknowledgement");
      assert.equal(state.receiptReadCalls.length, 1, "recovery makes one exact receipt lookup");
      assert.equal(recovery.readFamilyDeviceSyncAckIntent(storage).intent.request_dispatched, true,
        "the exact redacted dispatched reference remains available for later manual review");
    });
  }
});

test("uncertain acknowledgement blocks a changed batch without a second POST", async () => {
  const storage = memoryStorage();
  const secondDevice = device({ id: `fdevice_${"6".repeat(32)}`, cursor: 4, label: "Synthetic companion fixture B" });
  const { client: baseClient, state } = createClient({
    onAck() { throw new Error("synthetic acknowledgement response unavailable"); },
  });
  state.overview = overview({ devices: [device(), secondDevice] });
  let overviewReads = 0;
  let batchReads = 0;
  const client = {
    async readCurrentOverview() {
      overviewReads += 1;
      return baseClient.readCurrentOverview();
    },
    async readChanges(currentDevice) {
      batchReads += 1;
      return baseClient.readChanges(currentDevice);
    },
    acknowledgeExact(currentDevice, intent) {
      return baseClient.acknowledgeExact(currentDevice, intent);
    },
  };

  const prepared = await prepare(client, storage);
  const uncertain = await recovery.confirmFamilyDeviceSyncAckRecovery(prepared.intent, prepared.assessment, true, client, storage);
  assert.equal(uncertain.state, "blocked");
  assert.match(uncertain.message, /uncertain/);
  assert.equal(state.ackCalls.length, 1, "the first exact acknowledgement has an unknown outcome");
  assert.equal(state.overview.devices[1].cursor, secondDevice.cursor, "the separate synthetic device is untouched");

  const intentAfterReload = recovery.readFamilyDeviceSyncAckIntent(storage).intent;
  assert.equal(intentAfterReload.request_dispatched, true);
  assert.equal(intentAfterReload.request_base_revision, 7);
  assert.deepEqual(intentAfterReload.events, prepared.intent.events, "reload retains the redacted operation identities");
  const priorOverviewReads = overviewReads;
  const priorBatchReads = batchReads;
  const appended = event({
    event_id: `fdevsync_${"8".repeat(32)}`,
    operation_id: `fsyncop_${"9".repeat(32)}`,
    cursor: 2,
    item: { ...event().item, version: 3, content_sha256: "d".repeat(64) },
  });
  state.overview = overview({ revision: 8, sync_cursor: 2, devices: [device(), secondDevice] });
  state.batch = batch(device(), [event(), appended], { batch_sha256: "e".repeat(64) });

  const currentAssessment = await recovery.inspectFamilyDeviceSyncAckAfterReload(intentAfterReload, client);
  assert.equal(overviewReads, priorOverviewReads + 1, "recovery reads the current adult/device checkpoint again");
  assert.equal(batchReads, priorBatchReads + 1, "dispatched recovery checks a still-unadvanced batch without making it writable");
  assert.equal(currentAssessment.state, "blocked");
  assert.equal(currentAssessment.batch_matches, false);
  assert.equal(currentAssessment.current_batch.events.length, 2);
  assert.equal(currentAssessment.current_batch.next_cursor, 2);
  assert.match(currentAssessment.message, /remains UNKNOWN/);

  const markup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment: currentAssessment,
    confirmed: true,
    disabled: false,
    onConfirm() { assert.fail("a mismatched dispatched batch cannot request receipt or ACK"); },
    onRefresh() {},
  }));
  assert.match(markup, /Current batch differs from saved batch/);
  assert.match(markup, /Acknowledgement blocked/);
  assert.match(markup, /disabled=""/);
  assert.match(markup, new RegExp("e".repeat(64)));
  assert.match(markup, /v3/);
  assert.doesNotMatch(markup, /SYNTHETIC_PRIVATE_(?:TITLE|BODY)_MUST_NOT_PERSIST/);

  const denied = await recovery.confirmFamilyDeviceSyncAckRecovery(intentAfterReload, currentAssessment, true, client, storage);
  assert.equal(denied.state, "blocked");
  assert.match(denied.message, /Review and confirm the exact saved batch/);
  assert.equal(state.ackCalls.length, 1, "unknown outcome blocks a second acknowledgement even when prior confirmation was true");
  assert.equal(state.overview.devices[1].cursor, secondDevice.cursor, "recovery remains bound to the selected device");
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
  assert.equal(state.ackCalls.length, 0, "receipt recovery is read-only");
  assert.equal(state.receiptReadCalls.length, 1);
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

test("a remounted session consumer shows a known conflict and refuses stale batch replay after exact re-read", async () => {
  const storage = memoryStorage();
  const { client, state } = createClient({
    onAck(_currentDevice, _intent, shared) {
      const changedEvent = event({
        operation_id: `fsyncop_${"6".repeat(32)}`,
        item: { ...event().item, version: 3, content_sha256: "d".repeat(64) },
      });
      shared.overview = overview({ revision: 8, devices: [device({ cursor: 0 })] });
      shared.batch = batch(device(), [changedEvent], { batch_sha256: "f".repeat(64) });
      throw new family.FamilySharingError(409, "synthetic stale exact batch");
    },
  });
  const prepared = await prepare(client, storage);

  // The panel's remount path reads the saved redacted intent and reconstructs a fresh review.
  const afterReload = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
  assert.equal(afterReload.assessment.state, "retry_ready");
  assert.equal(afterReload.assessment.batch_matches, true);
  assert.equal(state.ackCalls.length, 0, "reload must remain GET-only");

  const conflict = await recovery.confirmFamilyDeviceSyncAckRecovery(
    prepared.intent, afterReload.assessment, true, client, storage,
  );
  assert.equal(conflict.state, "blocked");
  assert.match(conflict.message, /service rejected this exact batch/i);
  assert.match(conflict.message, /No acknowledgement was accepted/);
  assert.equal(state.ackCalls.length, 1, "the only POST is the one exact request rejected by the service");
  const conflictMarkup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryErrorNotice, {
    message: conflict.message,
  }));
  assert.match(conflictMarkup, /role="alert"/);
  assert.match(conflictMarkup, /service rejected this exact batch/i);

  // Once the POST was dispatched, current state can only lead to the exact
  // read-only receipt. A changed event cannot make the old reference writable.
  const current = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
  assert.equal(current.assessment.state, "blocked");
  assert.equal(current.assessment.batch_matches, false);
  assert.equal(current.assessment.current_revision, 8);
  assert.equal(current.assessment.current_batch.events[0].item_version, 3);
  const markup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment: current.assessment,
    confirmed: true,
    disabled: false,
    onConfirm() { throw new Error("blocked stale state cannot dispatch an acknowledgement"); },
    onRefresh() {},
  }));
  assert.match(markup, /Current batch differs from saved batch/);
  assert.match(markup, /Acknowledgement blocked/);
  assert.match(markup, /disabled=""/);
  assert.match(markup, new RegExp("f".repeat(64)));
  assert.match(markup, /v3/);

  const staleReplay = await recovery.confirmFamilyDeviceSyncAckRecovery(
    prepared.intent, afterReload.assessment, true, client, storage,
  );
  assert.equal(staleReplay.state, "blocked");
  assert.match(staleReplay.message, /outcome remains UNKNOWN/);
  assert.equal(state.ackCalls.length, 1, "stale replay after reload sends no second acknowledgement");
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
  assert.equal(state.ackCalls.length, 0, "no newer or prior batch is acknowledged during receipt recovery");
  assert.equal(state.receiptReadCalls.length, 1);
  assert.equal(state.receiptReadCalls[0].intent.batch_sha256, noOpBatch.batch_sha256);
  assert.equal(state.receiptReadCalls[0].intent.events.length, 0, "the lookup remains bound to the original no-op batch, not newer events");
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
    readOnlyReceiptAvailable: true,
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
  assert.equal(state.ackCalls.length, 0, "unreadable no-op recovery sends no acknowledgement");
  assert.equal(state.receiptReadCalls.length, 1);
  assert.equal(state.receiptReadCalls[0].intent.events.length, 0);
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

test("unexpected acknowledgement content is discarded and a revoked-device refresh remains read-only", async () => {
  const storage = memoryStorage();
  const { client: baseClient, state } = createClient();
  const injectedTitle = "SYNTHETIC_UNEXPECTED_RECEIPT_TITLE";
  const injectedBody = "SYNTHETIC_UNEXPECTED_RECEIPT_BODY";
  const client = {
    ...baseClient,
    async acknowledgeExact(currentDevice, intent) {
      const result = await baseClient.acknowledgeExact(currentDevice, intent);
      state.overview = overview({
        revision: state.overview.revision + 1,
        devices: [device({ state: "revoked", cursor: intent.next_cursor })],
      });
      return { ...result, receipt: { ...result.receipt, title: injectedTitle, body: injectedBody } };
    },
  };
  const prepared = await prepare(client, storage);
  const malformedOutcome = await recovery.confirmFamilyDeviceSyncAckRecovery(
    prepared.intent, prepared.assessment, true, client, storage,
  );

  assert.equal(malformedOutcome.state, "blocked", "an ACK receipt with unknown content fields is not retained");
  assert.equal(malformedOutcome.receipt, null, "the consumer retains no unverified receipt object");
  assert.match(malformedOutcome.message, /did not match the exact saved batch/);
  assert.equal(state.ackCalls.length, 1, "only the original exact request was sent");

  const savedIntent = recovery.readFamilyDeviceSyncAckIntent(storage).intent;
  assert.equal(savedIntent.request_dispatched, true, "the exact redacted dispatched reference remains for manual recovery");
  assert.doesNotMatch(JSON.stringify(savedIntent), new RegExp(`${injectedTitle}|${injectedBody}`));

  const view = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
  assert.equal(view.overview.devices[0].state, "revoked");
  assert.equal(view.assessment.state, "blocked");
  assert.deepEqual(view.intent, savedIntent);
  assert.match(view.notice, /this refresh sent no acknowledgement/);
  assert.match(view.assessment.message, /revoked/);
  assert.match(view.assessment.message, /This read-only check sent no acknowledgement/);
  assert.match(view.assessment.message, /explicitly discard only this tab's reference/);

  const markup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
    assessment: view.assessment,
    confirmed: true,
    disabled: false,
    onConfirm() { assert.fail("a revoked device must not expose an enabled acknowledgement action"); },
    onRefresh() {},
  }));
  assert.match(markup, /Acknowledgement blocked/);
  assert.match(markup, /This read-only check sent no acknowledgement/);
  assert.match(markup, /explicitly discard only this tab(?:&#x27;|')s reference/);
  assert.match(markup, /disabled=""/);
  assert.doesNotMatch(markup, new RegExp(`${injectedTitle}|${injectedBody}`));

  const blockedRetry = await recovery.confirmFamilyDeviceSyncAckRecovery(
    view.intent, view.assessment, true, client, storage,
  );
  assert.equal(blockedRetry.state, "blocked");
  assert.equal(state.ackCalls.length, 1, "a revoked-device reload cannot replay or acknowledge again");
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

test("failed reload clears stale current state while retaining only the exact tab reference", async (t) => {
  await t.test("unavailable overview does not leave the prior retry-ready review visible", async () => {
    const storage = memoryStorage();
    const { client, state } = createClient();
    const prepared = await prepare(client, storage);
    const ready = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
    assert.equal(ready.assessment.state, "retry_ready");
    assert.equal(ready.overview.devices[0].state, "active");

    let reads = 0;
    const unavailable = {
      ...client,
      async readCurrentOverview() { reads += 1; throw new Error("synthetic overview unavailable"); },
    };
    const failed = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(unavailable, storage);

    assert.equal(reads, 1);
    assert.equal(failed.overview, null);
    assert.equal(failed.selectedDeviceID, "");
    assert.equal(failed.assessment, null, "an old retry-ready assessment is no longer presented as current");
    assert.deepEqual(failed.intent, prepared.intent, "only the exact redacted tab reference is retained for a later read");
    assert.match(failed.error, /current family\/device overview could not be read/);
    assert.equal(state.ackCalls.length, 0, "unavailable reload cannot acknowledge or retry");

    const notice = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryErrorNotice, {
      message: failed.error,
    }));
    assert.match(notice, /role="alert"/);
    assert.match(notice, /No acknowledgement was sent/);
    assert.doesNotMatch(notice, /Confirm exact batch acknowledgement/);
  });

  const changedCases = [
    { name: "cursor changed", mutate(state) { state.overview.devices[0].cursor = 2; } },
    { name: "device revoked", mutate(state) { state.overview.devices[0].state = "revoked"; } },
    { name: "current event item version changed", mutate(state, prepared) {
      state.batch = batch(device(), [event({ item: { ...event().item, version: prepared.intent.events[0].item_version + 1 } })], {
        batch_sha256: prepared.intent.batch_sha256,
      });
    } },
  ];

  for (const testCase of changedCases) {
    await t.test(`${testCase.name} blocks reload review without an acknowledgement`, async () => {
      const storage = memoryStorage();
      const { client, state } = createClient();
      const prepared = await prepare(client, storage);
      testCase.mutate(state, prepared);
      const view = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);

      assert.equal(view.assessment.state, "blocked");
      const markup = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryAssessmentView, {
        assessment: view.assessment,
        confirmed: false,
        disabled: false,
        onConfirm() { throw new Error("blocked review cannot dispatch acknowledgement"); },
        onRefresh() {},
      }));
      assert.match(markup, /Acknowledgement blocked/);
      assert.match(markup, /disabled=""/);
      assert.equal(state.ackCalls.length, 0);
    });
  }
});

test("failed post-receipt overview refresh invalidates the prior snapshot and failed preflight sends no POST", async (t) => {
  await t.test("verified receipt is retained while the stale overview and retry review stay hidden", async () => {
    const storage = memoryStorage();
    const { client: baseClient, state } = createClient();
    let overviewAvailable = true;
    const client = {
      ...baseClient,
      async readCurrentOverview() {
        if (!overviewAvailable) throw new Error("synthetic overview unavailable after receipt");
        return baseClient.readCurrentOverview();
      },
      async acknowledgeExact(currentDevice, intent) {
        const result = await baseClient.acknowledgeExact(currentDevice, intent);
        overviewAvailable = false;
        return result;
      },
    };
    const prepared = await prepare(client, storage);
    const receipt = await recovery.confirmFamilyDeviceSyncAckRecovery(
      prepared.intent, prepared.assessment, true, client, storage,
    );
    assert.equal(receipt.state, "receipt_recovered");
    assert.equal(state.ackCalls.length, 1, "one exact acknowledgement was accepted before the read failure");

    // This is the same read-only state loader used by the component immediately
    // after a verified receipt. Failure must not resurrect the pre-ack snapshot.
    const stale = await recovery.loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
    assert.equal(stale.overview, null);
    assert.equal(stale.selectedDeviceID, "");
    assert.equal(stale.assessment, null);
    assert.equal(stale.intent, null, "the already-verified exact intent was cleared");
    assert.match(stale.error, /current family\/device overview could not be read/);
    assert.equal(state.ackCalls.length, 1, "failed post-receipt refresh is GET-only and cannot replay the acknowledgement");

    const alert = renderToStaticMarkup(React.createElement(recovery.FamilyDeviceSyncAckRecoveryErrorNotice, {
      message: `The receipt was verified, but the previous overview is stale. ${stale.error} Refresh before reviewing another batch.`,
    }));
    assert.match(alert, /role="alert"/);
    assert.match(alert, /previous overview is stale/);
    assert.match(alert, /Refresh before reviewing another batch/);
  });

  await t.test("failed exact preflight blocks the POST", async () => {
    const storage = memoryStorage();
    const { client, state } = createClient();
    const prepared = await prepare(client, storage);
    const unavailable = {
      ...client,
      async readCurrentOverview() { throw new Error("synthetic overview unavailable before POST"); },
    };

    const denied = await recovery.confirmFamilyDeviceSyncAckRecovery(
      prepared.intent, prepared.assessment, true, unavailable, storage,
    );
    assert.equal(denied.state, "blocked");
    assert.match(denied.message, /changed after review|no acknowledgement was sent/i);
    assert.equal(state.ackCalls.length, 0, "unavailable exact preflight cannot dispatch an acknowledgement");
  });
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

test("API client reads the exact acknowledgement receipt using a no-store GET", async () => {
  const { client: sourceClient } = createClient();
  const storage = memoryStorage();
  const prepared = await prepare(sourceClient, storage);
  let request;
  const receipt = {
    adult_id: adultID,
    device_id: deviceID,
    compartment_id: compartmentID,
    after_cursor: prepared.intent.after_cursor,
    next_cursor: prepared.intent.next_cursor,
    batch_sha256: prepared.intent.batch_sha256,
    acknowledged_at: "2026-11-06T10:04:00Z",
    no_op: false,
  };
  const fetcher = async (url, init) => {
    request = { url: String(url), init };
    return new Response(JSON.stringify(ackResult(device({ cursor: 1 }), prepared.intent, receipt, true)), {
      status: 200,
      headers: { "Content-Type": "application/json" },
    });
  };
  const apiClient = recovery.createFamilyDeviceSyncAckRecoveryClient(fetcher);
  const result = await apiClient.readExactReceipt(device({ cursor: prepared.intent.next_cursor }), prepared.intent);
  const url = new URL(request.url, "https://bhg.test");
  assert.equal(result.replayed, true);
  assert.equal(result.receipt.batch_sha256, prepared.intent.batch_sha256);
  assert.equal(url.pathname, `/api/v1/family-sharing/v1/devices/${deviceID}/ack`);
  assert.deepEqual([...url.searchParams.entries()].sort(), [
    ["after_cursor", "0"],
    ["batch_sha256", prepared.intent.batch_sha256],
    ["compartment_id", compartmentID],
    ["contract_version", family.familyDeviceSyncContractVersion],
    ["next_cursor", "1"],
  ].sort(([left], [right]) => left.localeCompare(right)));
  assert.equal(request.init.method, "GET");
  assert.equal(request.init.credentials, "same-origin");
  assert.equal(request.init.cache, "no-store");
  assert.equal(request.init.body, undefined, "receipt lookup sends no mutation body");
});
