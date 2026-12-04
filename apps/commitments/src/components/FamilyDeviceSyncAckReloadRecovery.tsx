import { useEffect, useRef, useState } from "react";
import {
  FamilyDeviceCapabilityState,
  FamilySharingError,
  familyDeviceSyncContractVersion,
  isExactFamilyDeviceForgetEvent,
  loadFamilySharingOverview,
  loadSyntheticFamilyDeviceChanges,
  readSyntheticFamilyDeviceSyncReceipt,
  verifyFamilyDeviceTombstoneBatch,
  type FamilyDeviceSyncAckResult,
  type FamilyDeviceSyncBatch,
  type FamilyDeviceSyncOperationReceipt,
  type FamilySharingDevice,
  type FamilySharingItemSummary,
  type FamilySharingOverview,
} from "./FamilySharingPanel";
import "./family-device-sync-ack-recovery.css";

const familyAPI = "/api/v1/family-sharing/v1";
const recoveryKey = "bhg.family-device-sync.ack-recovery.v1";
const maximumStoredIntentBytes = 64 * 1024;
const maximumBatchEvents = 128;

type FamilyDeviceSyncAckNormalEventIdentity = {
  event_id: string;
  adult_id: string;
  device_id: string | null;
  operation_id: string | null;
  cursor: number;
  item_id: string;
  item_version: number;
  content_sha256: string;
};

type FamilyDeviceSyncAckForgetEventIdentity = {
  event_id: string;
  adult_id: string;
  device_id: null;
  operation_id: null;
  cursor: number;
  forgotten_item_id: string;
};

export type FamilyDeviceSyncAckEventIdentity = FamilyDeviceSyncAckNormalEventIdentity | FamilyDeviceSyncAckForgetEventIdentity;

export type FamilyDeviceSyncAckBatchReview = {
  after_cursor: number;
  next_cursor: number;
  batch_sha256: string;
  events: FamilyDeviceSyncAckEventIdentity[];
};

/** Session-only exact batch reference. It deliberately contains no item title or body. */
export type FamilyDeviceSyncAckIntent = {
  schema_version: 1 | 2;
  adult_id: string;
  device_id: string;
  compartment_id: string;
  after_cursor: number;
  next_cursor: number;
  batch_sha256: string;
  events: FamilyDeviceSyncAckEventIdentity[];
  /** Absent in older tab references: their dispatch state is UNKNOWN and GET-only. */
  request_dispatched?: boolean;
  /** Exact service revision checked immediately before the POST; null for the ordinary Family panel. */
  request_base_revision?: number | null;
};

export type FamilyDeviceSyncAckRecoveryClient = {
  readCurrentOverview: () => Promise<FamilySharingOverview>;
  readChanges: (device: FamilySharingDevice) => Promise<FamilyDeviceSyncBatch>;
  acknowledgeExact: (
    device: FamilySharingDevice,
    intent: FamilyDeviceSyncAckIntent,
  ) => Promise<FamilyDeviceSyncAckResult>;
  /** Optional exact GET capability. Never advances a cursor or creates a receipt. */
  readExactReceipt?: (
    device: FamilySharingDevice,
    intent: FamilyDeviceSyncAckIntent,
  ) => Promise<FamilyDeviceSyncAckResult>;
  /** A separate GET for one saved item-sync operation. It does not establish ACK status. */
  readExactOperationReceipt?: (
    device: FamilySharingDevice,
    event: FamilyDeviceSyncAckNormalEventIdentity,
  ) => Promise<FamilyDeviceSyncOperationReceipt>;
};

export type FamilyDeviceSyncAckRecoveryStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;

export type FamilyDeviceSyncAckRecoveryAssessment = {
  state: "retry_ready" | "replay_ready" | "blocked";
  adult_id: string;
  device_id: string;
  compartment_id: string;
  current_revision: number | null;
  current_cursor: number | null;
  current_batch: FamilyDeviceSyncAckBatchReview | null;
  batch_matches: boolean | null;
  message: string;
  intent: FamilyDeviceSyncAckIntent;
};

export type FamilyDeviceSyncAckRecoveryOutcome = {
  state: "receipt_recovered" | "blocked";
  message: string;
  receipt: FamilyDeviceSyncAckResult["receipt"] | null;
  replayed: boolean;
};

export type FamilyDeviceSyncAckRecoveryViewState = {
  overview: FamilySharingOverview | null;
  selectedDeviceID: string;
  intent: FamilyDeviceSyncAckIntent | null;
  assessment: FamilyDeviceSyncAckRecoveryAssessment | null;
  notice: string;
  error: string;
};

const emptyOutcome: FamilyDeviceSyncAckRecoveryOutcome = {
  state: "blocked",
  message: "No acknowledgement receipt has been recovered.",
  receipt: null,
  replayed: false,
};

function browserSessionStorage(): FamilyDeviceSyncAckRecoveryStorage | null {
  try {
    return typeof window === "undefined" ? null : window.sessionStorage;
  } catch {
    return null;
  }
}

function validDevice(value: unknown): value is FamilySharingDevice {
  if (!value || typeof value !== "object") return false;
  const device = value as FamilySharingDevice;
  return /^fdevice_[0-9a-f]{32}$/.test(device.id) && typeof device.adult_id === "string" &&
    device.adult_id.startsWith("adult-synth-") && /^fcomp_[0-9a-f]{32}$/.test(device.compartment_id) &&
    typeof device.label === "string" && device.label.toLowerCase().startsWith("synthetic ") &&
    (device.state === "active" || device.state === "revoked") && Number.isSafeInteger(device.cursor) && device.cursor >= 0;
}

function validOverview(value: unknown): value is FamilySharingOverview {
  if (!value || typeof value !== "object") return false;
  const overview = value as FamilySharingOverview;
  return typeof overview.adult_id === "string" && overview.adult_id.startsWith("adult-synth-") &&
    /^fcomp_[0-9a-f]{32}$/.test(overview.compartment_id) && Number.isSafeInteger(overview.revision) &&
    Number.isSafeInteger(overview.sync_cursor) && Array.isArray(overview.devices) && overview.devices.every(validDevice);
}

function validEventIdentity(value: unknown, adultID: string, expectedCursor: number): value is FamilyDeviceSyncAckEventIdentity {
  if (!value || typeof value !== "object") return false;
  const event = value as FamilyDeviceSyncAckEventIdentity;
  const keys = Object.keys(event).sort().join(",");
  if ("forgotten_item_id" in event) {
    return keys === "adult_id,cursor,device_id,event_id,forgotten_item_id,operation_id" &&
      /^fdevsync_[0-9a-f]{32}$/.test(event.event_id) && event.adult_id === adultID &&
      event.device_id === null && event.operation_id === null &&
      Number.isSafeInteger(event.cursor) && event.cursor === expectedCursor &&
      /^fitem_[0-9a-f]{32}$/.test(event.forgotten_item_id);
  }
  return keys === "adult_id,content_sha256,cursor,device_id,event_id,item_id,item_version,operation_id" &&
    /^fdevsync_[0-9a-f]{32}$/.test(event.event_id) && event.adult_id === adultID &&
    (event.device_id === null || /^fdevice_[0-9a-f]{32}$/.test(event.device_id)) &&
    (event.operation_id === null || /^fsyncop_[0-9a-f]{32}$/.test(event.operation_id)) &&
    Number.isSafeInteger(event.cursor) && event.cursor === expectedCursor && /^fitem_[0-9a-f]{32}$/.test(event.item_id) &&
    Number.isSafeInteger(event.item_version) && event.item_version > 0 && /^[0-9a-f]{64}$/.test(event.content_sha256);
}

function eventIdentity(event: FamilyDeviceSyncBatch["events"][number]): FamilyDeviceSyncAckEventIdentity {
  if (event.forgotten_item_id !== undefined) return {
    event_id: event.event_id,
    adult_id: event.adult_id,
    device_id: null,
    operation_id: null,
    cursor: event.cursor,
    forgotten_item_id: event.forgotten_item_id,
  };
  return {
    event_id: event.event_id,
    adult_id: event.adult_id,
    device_id: event.device_id ?? null,
    operation_id: event.operation_id ?? null,
    cursor: event.cursor,
    item_id: event.item.id,
    item_version: event.item.version,
    content_sha256: event.item.content_sha256,
  };
}

function batchReview(batch: FamilyDeviceSyncBatch): FamilyDeviceSyncAckBatchReview {
  return {
    after_cursor: batch.after_cursor,
    next_cursor: batch.next_cursor,
    batch_sha256: batch.batch_sha256,
    events: batch.events.map(eventIdentity),
  };
}

function sameEventIdentity(left: FamilyDeviceSyncAckEventIdentity, right: FamilyDeviceSyncAckEventIdentity): boolean {
  if ("forgotten_item_id" in left || "forgotten_item_id" in right) {
    return "forgotten_item_id" in left && "forgotten_item_id" in right &&
      left.event_id === right.event_id && left.adult_id === right.adult_id &&
      left.device_id === right.device_id && left.operation_id === right.operation_id &&
      left.cursor === right.cursor && left.forgotten_item_id === right.forgotten_item_id;
  }
  return left.event_id === right.event_id && left.adult_id === right.adult_id && left.device_id === right.device_id &&
    left.operation_id === right.operation_id && left.cursor === right.cursor && left.item_id === right.item_id &&
    left.item_version === right.item_version && left.content_sha256 === right.content_sha256;
}

function sameBatchReview(left: FamilyDeviceSyncAckBatchReview | null, right: FamilyDeviceSyncAckBatchReview | null): boolean {
  if (left === null || right === null) return left === right;
  return left.after_cursor === right.after_cursor && left.next_cursor === right.next_cursor &&
    left.batch_sha256 === right.batch_sha256 && left.events.length === right.events.length &&
    left.events.every((event, index) => sameEventIdentity(event, right.events[index]));
}

function validBatchForDevice(batch: unknown, device: FamilySharingDevice): batch is FamilyDeviceSyncBatch {
  if (!batch || typeof batch !== "object") return false;
  const candidate = batch as FamilyDeviceSyncBatch;
  if (candidate.contract_version !== familyDeviceSyncContractVersion || !validDevice(candidate.device) ||
    candidate.device.id !== device.id || candidate.device.adult_id !== device.adult_id ||
    candidate.device.compartment_id !== device.compartment_id || candidate.device.state !== "active" ||
    candidate.after_cursor !== device.cursor || !Number.isSafeInteger(candidate.next_cursor) || candidate.next_cursor < candidate.after_cursor ||
    !/^[0-9a-f]{64}$/.test(candidate.batch_sha256) || !Array.isArray(candidate.events) || candidate.events.length > maximumBatchEvents ||
    candidate.next_cursor - candidate.after_cursor !== candidate.events.length) return false;
  const seen = new Set<string>();
  for (let index = 0; index < candidate.events.length; index += 1) {
    const event = candidate.events[index];
    if (!event || event.adult_id !== device.adult_id ||
      (event.forgotten_item_id !== undefined ? !isExactFamilyDeviceForgetEvent(event) :
        event.item?.compartment_id !== device.compartment_id || !Number.isSafeInteger(event.item.version) ||
        event.item.version < 1 || !/^[0-9a-f]{64}$/.test(event.item.content_sha256)) ||
      !validEventIdentity(eventIdentity(event), device.adult_id, candidate.after_cursor + index + 1) || seen.has(event.event_id)) return false;
    seen.add(event.event_id);
  }
  return true;
}

function validIntent(value: unknown): value is FamilyDeviceSyncAckIntent {
  if (!value || typeof value !== "object") return false;
  const intent = value as FamilyDeviceSyncAckIntent;
  const keys = Object.keys(intent).sort().join(",");
  const legacyKeys = "adult_id,after_cursor,batch_sha256,compartment_id,device_id,events,next_cursor,schema_version";
  const currentKeys = "adult_id,after_cursor,batch_sha256,compartment_id,device_id,events,next_cursor,request_base_revision,request_dispatched,schema_version";
  if ((keys !== legacyKeys && keys !== currentKeys) ||
    (keys === currentKeys && (typeof intent.request_dispatched !== "boolean" ||
      (intent.request_base_revision !== null && (typeof intent.request_base_revision !== "number" ||
        !Number.isSafeInteger(intent.request_base_revision) || intent.request_base_revision < 0)) ||
      (intent.request_dispatched === false && intent.request_base_revision !== null))) ||
    (intent.schema_version !== 1 && intent.schema_version !== 2) || typeof intent.adult_id !== "string" || !intent.adult_id.startsWith("adult-synth-") ||
    !/^fdevice_[0-9a-f]{32}$/.test(intent.device_id) || !/^fcomp_[0-9a-f]{32}$/.test(intent.compartment_id) ||
    !Number.isSafeInteger(intent.after_cursor) || intent.after_cursor < 0 || !Number.isSafeInteger(intent.next_cursor) ||
    intent.next_cursor < intent.after_cursor || !/^[0-9a-f]{64}$/.test(intent.batch_sha256) ||
    !Array.isArray(intent.events) || intent.events.length > maximumBatchEvents ||
    intent.next_cursor - intent.after_cursor !== intent.events.length) return false;
  const seen = new Set<string>();
  for (let index = 0; index < intent.events.length; index += 1) {
    const event = intent.events[index];
    if (!validEventIdentity(event, intent.adult_id, intent.after_cursor + index + 1) || seen.has(event.event_id)) return false;
    seen.add(event.event_id);
  }
  if (intent.schema_version === 1 && intent.events.some((event) => "forgotten_item_id" in event) ||
    intent.schema_version === 2 && !intent.events.some((event) => "forgotten_item_id" in event)) return false;
  return true;
}

function sameBatch(intent: FamilyDeviceSyncAckIntent, batch: FamilyDeviceSyncBatch): boolean {
  if (!validBatchForDevice(batch, batch.device) || batch.device.adult_id !== intent.adult_id ||
    batch.device.id !== intent.device_id || batch.device.compartment_id !== intent.compartment_id ||
    batch.after_cursor !== intent.after_cursor || batch.next_cursor !== intent.next_cursor ||
    batch.batch_sha256 !== intent.batch_sha256 || batch.events.length !== intent.events.length) return false;
  return batch.events.every((event, index) => {
    return sameEventIdentity(eventIdentity(event), intent.events[index]);
  });
}

function sameIntent(left: FamilyDeviceSyncAckIntent, right: FamilyDeviceSyncAckIntent): boolean {
  return left.schema_version === right.schema_version && left.adult_id === right.adult_id &&
    left.device_id === right.device_id && left.compartment_id === right.compartment_id &&
    left.after_cursor === right.after_cursor && left.next_cursor === right.next_cursor &&
    left.batch_sha256 === right.batch_sha256 && left.events.length === right.events.length &&
    left.events.every((event, index) => {
      const other = right.events[index];
      return sameEventIdentity(event, other);
    });
}

function currentSavedEventItemsMatch(intent: FamilyDeviceSyncAckIntent, overview: FamilySharingOverview): boolean {
  if (!Array.isArray(overview.items)) return false;
  const finalItems = new Map<string, FamilyDeviceSyncAckEventIdentity>();
  for (const event of intent.events) {
    finalItems.set("forgotten_item_id" in event ? event.forgotten_item_id : event.item_id, event);
  }
  for (const [itemID, event] of finalItems) {
    const matches = overview.items.filter((item) => item.id === itemID);
    if ("forgotten_item_id" in event) {
      if (matches.length !== 0) return false;
    } else if (matches.length !== 1 || matches[0].compartment_id !== intent.compartment_id ||
      matches[0].version !== event.item_version || matches[0].content_sha256 !== event.content_sha256) {
      return false;
    }
  }
  return true;
}

function makeIntent(device: FamilySharingDevice, batch: FamilyDeviceSyncBatch, dispatched = false): FamilyDeviceSyncAckIntent {
  return {
    schema_version: batch.events.some((event) => event.forgotten_item_id !== undefined) ? 2 : 1,
    adult_id: device.adult_id,
    device_id: device.id,
    compartment_id: device.compartment_id,
    after_cursor: batch.after_cursor,
    next_cursor: batch.next_cursor,
    batch_sha256: batch.batch_sha256,
    events: batch.events.map(eventIdentity),
    request_dispatched: dispatched,
    request_base_revision: null,
  };
}

export function storeFamilyDeviceSyncAckIntent(
  storage: FamilyDeviceSyncAckRecoveryStorage,
  intent: FamilyDeviceSyncAckIntent,
): void {
  if (!validIntent(intent)) throw new FamilySharingError(400, "The exact synthetic acknowledgement metadata is invalid.");
  const saved = readFamilyDeviceSyncAckIntent(storage);
  if (saved.malformed) throw new FamilySharingError(503, "The saved batch reference is unreadable. No acknowledgement was sent.");
  if (saved.intent && !sameIntent(saved.intent, intent)) {
    throw new FamilySharingError(409, "Another exact device batch is unresolved in this tab. Recover its receipt before acknowledging a different device batch.");
  }
  if (saved.intent && (saved.intent.request_dispatched !== false &&
    (intent.request_dispatched !== true || saved.intent.request_base_revision !== intent.request_base_revision) ||
    saved.intent.request_dispatched === false && intent.request_dispatched === false &&
    saved.intent.request_base_revision !== intent.request_base_revision)) {
    throw new FamilySharingError(409, "The saved acknowledgement may already have been dispatched. Only its exact read-only receipt can resolve it.");
  }
  const encoded = JSON.stringify(intent);
  if (new TextEncoder().encode(encoded).byteLength > maximumStoredIntentBytes) {
    throw new FamilySharingError(413, "The synthetic batch metadata is too large to retain safely for reload recovery.");
  }
  let stored: string | null;
  try {
    storage.setItem(recoveryKey, encoded);
    stored = storage.getItem(recoveryKey);
  } catch {
    throw new FamilySharingError(503, "The session could not retain the exact batch reference. No acknowledgement was sent.");
  }
  if (stored !== encoded) {
    throw new FamilySharingError(503, "The session could not verify the exact batch reference. No acknowledgement was sent.");
  }
}

/** Persists only the redacted exact batch identity used by reload recovery. */
export function persistReviewedFamilyDeviceSyncAckBatch(
  storage: FamilyDeviceSyncAckRecoveryStorage,
  device: FamilySharingDevice,
  batch: FamilyDeviceSyncBatch,
): FamilyDeviceSyncAckIntent {
  if (!validDevice(device) || device.state !== "active" || !validBatchForDevice(batch, device)) {
    throw new FamilySharingError(409, "The reviewed batch is stale or outside this active device. Refresh before acknowledging it.");
  }
  // The ordinary Family consumer calls this directly before its own POST. Its
  // service revision is unavailable here, so it must already be GET-only on reload.
  const intent = makeIntent(device, batch, true);
  storeFamilyDeviceSyncAckIntent(storage, intent);
  return intent;
}

function markFamilyDeviceSyncAckRequestDispatched(
  storage: FamilyDeviceSyncAckRecoveryStorage,
  intent: FamilyDeviceSyncAckIntent,
  revision: number,
): FamilyDeviceSyncAckIntent {
  const saved = readFamilyDeviceSyncAckIntent(storage);
  if (!saved.intent || saved.malformed || intent.request_dispatched !== false ||
    JSON.stringify(saved.intent) !== JSON.stringify(intent) || !Number.isSafeInteger(revision) || revision < 0) {
    throw new FamilySharingError(409, "The exact prepared batch reference changed before dispatch. No acknowledgement was sent.");
  }
  const dispatched = { ...intent, request_dispatched: true, request_base_revision: revision };
  storeFamilyDeviceSyncAckIntent(storage, dispatched);
  const verified = readFamilyDeviceSyncAckIntent(storage);
  if (!verified.intent || JSON.stringify(verified.intent) !== JSON.stringify(dispatched)) {
    throw new FamilySharingError(503, "The exact dispatched batch reference could not be verified. No acknowledgement was sent.");
  }
  return dispatched;
}

export function readFamilyDeviceSyncAckIntent(
  storage: FamilyDeviceSyncAckRecoveryStorage,
): { intent: FamilyDeviceSyncAckIntent | null; malformed: boolean } {
  let encoded: string | null;
  try {
    encoded = storage.getItem(recoveryKey);
  } catch {
    return { intent: null, malformed: true };
  }
  if (encoded === null) return { intent: null, malformed: false };
  if (new TextEncoder().encode(encoded).byteLength > maximumStoredIntentBytes) return { intent: null, malformed: true };
  try {
    const parsed: unknown = JSON.parse(encoded);
    return validIntent(parsed) ? { intent: parsed, malformed: false } : { intent: null, malformed: true };
  } catch {
    return { intent: null, malformed: true };
  }
}

/** Removes a saved reference only when it still names the exact verified receipt. */
export function clearFamilyDeviceSyncAckIntent(
  storage: FamilyDeviceSyncAckRecoveryStorage,
  intent: FamilyDeviceSyncAckIntent,
): boolean {
  if (!validIntent(intent)) return false;
  const saved = readFamilyDeviceSyncAckIntent(storage);
  if (saved.malformed || !saved.intent || !sameIntent(saved.intent, intent)) return false;
  try {
    storage.removeItem(recoveryKey);
    return storage.getItem(recoveryKey) === null;
  } catch {
    return false;
  }
}

/** Explicitly drops only the matching tab reference; it cannot change service state or resolve uncertainty. */
export function discardFamilyDeviceSyncAckIntent(
  storage: FamilyDeviceSyncAckRecoveryStorage,
  intent: FamilyDeviceSyncAckIntent,
  confirmed: boolean,
): boolean {
  if (!confirmed || !validIntent(intent)) return false;
  return clearFamilyDeviceSyncAckIntent(storage, intent);
}

export async function prepareFamilyDeviceSyncAckIntent(
  deviceID: string,
  client: FamilyDeviceSyncAckRecoveryClient,
  storage: FamilyDeviceSyncAckRecoveryStorage,
): Promise<{ intent: FamilyDeviceSyncAckIntent; assessment: FamilyDeviceSyncAckRecoveryAssessment }> {
  const overview = await client.readCurrentOverview();
  if (!validOverview(overview)) throw new FamilySharingError(502, "The current synthetic adult/device overview is unavailable or malformed.");
  const device = overview.devices.find((candidate) => candidate.id === deviceID && candidate.adult_id === overview.adult_id);
  if (!device || device.state !== "active" || device.compartment_id !== overview.compartment_id) {
    throw new FamilySharingError(410, "The selected synthetic device is missing, revoked, or outside this adult's compartment.");
  }
  const batch = await client.readChanges(device);
  if (!validBatchForDevice(batch, device)) throw new FamilySharingError(502, "The service returned an invalid exact batch; no acknowledgement was sent.");
  await verifyFamilyDeviceTombstoneBatch(batch);
  const intent = makeIntent(device, batch);
  storeFamilyDeviceSyncAckIntent(storage, intent);
  return {
    intent,
    assessment: {
      state: "retry_ready",
      adult_id: intent.adult_id,
      device_id: intent.device_id,
      compartment_id: intent.compartment_id,
      current_revision: overview.revision,
      current_cursor: device.cursor,
      current_batch: batchReview(batch),
      batch_matches: true,
      message: "Review the exact batch metadata below. The acknowledgement is not sent until you confirm it.",
      intent,
    },
  };
}

function blockedAssessment(
  intent: FamilyDeviceSyncAckIntent,
  message: string,
  current: { revision?: number | null; cursor?: number | null; batch?: FamilyDeviceSyncAckBatchReview | null; matches?: boolean | null } = {},
): FamilyDeviceSyncAckRecoveryAssessment {
  return {
    state: "blocked",
    adult_id: intent.adult_id,
    device_id: intent.device_id,
    compartment_id: intent.compartment_id,
    current_revision: current.revision ?? null,
    current_cursor: current.cursor ?? null,
    current_batch: current.batch ?? null,
    batch_matches: current.matches ?? null,
    message,
    intent,
  };
}

/** A failed exact GET leaves this mounted action locked until an explicit fresh read. */
export function lockFamilyDeviceSyncAckReceiptReadback(
  intent: FamilyDeviceSyncAckIntent,
  message: string,
): FamilyDeviceSyncAckRecoveryAssessment {
  return blockedAssessment(intent, `${message} Refresh current state before another exact read-only receipt request.`);
}

export async function inspectFamilyDeviceSyncAckAfterReload(
  intent: FamilyDeviceSyncAckIntent,
  client: FamilyDeviceSyncAckRecoveryClient,
): Promise<FamilyDeviceSyncAckRecoveryAssessment> {
  if (!validIntent(intent)) throw new FamilySharingError(400, "The saved acknowledgement reference is malformed.");
  let overview: FamilySharingOverview;
  try {
    overview = await client.readCurrentOverview();
  } catch {
    return blockedAssessment(intent, "The current adult/device overview is unavailable. The saved acknowledgement outcome remains UNKNOWN; this read sent no new acknowledgement.");
  }
  if (!validOverview(overview) || overview.adult_id !== intent.adult_id || overview.compartment_id !== intent.compartment_id) {
    return blockedAssessment(intent, "The current adult or private compartment differs from the saved batch. The saved acknowledgement outcome remains UNKNOWN; this read sent no new acknowledgement.");
  }
  const device = overview.devices.find((candidate) => candidate.id === intent.device_id && candidate.adult_id === intent.adult_id);
  if (!device || device.compartment_id !== intent.compartment_id || device.state !== "active") {
    const sameCompartmentDevice = device?.compartment_id === intent.compartment_id;
    return blockedAssessment(intent, "The exact device is missing, revoked, or outside this adult's compartment. This read-only check sent no acknowledgement. Refresh current state; keep the exact redacted reference for later review or explicitly discard only this tab's reference.", {
      revision: overview.revision,
      cursor: sameCompartmentDevice ? device?.cursor ?? null : null,
    });
  }
  if (intent.request_dispatched !== false) {
    if (intent.request_base_revision !== null && intent.request_base_revision !== undefined &&
      overview.revision < intent.request_base_revision) {
      return blockedAssessment(intent, "The service revision is older than the saved dispatched request. The acknowledgement remains UNKNOWN; no retry can be sent.", {
        revision: overview.revision,
        cursor: device.cursor,
      });
    }
    if (device.cursor !== intent.after_cursor && device.cursor !== intent.next_cursor) {
      return blockedAssessment(intent, "The device cursor differs from the saved dispatched request. The acknowledgement remains UNKNOWN; no retry can be sent.", {
        revision: overview.revision,
        cursor: device.cursor,
      });
    }
    let currentBatch: FamilyDeviceSyncAckBatchReview | null = null;
    if (device.cursor === intent.after_cursor && intent.after_cursor !== intent.next_cursor) {
      let batch: FamilyDeviceSyncBatch;
      try {
        batch = await client.readChanges(device);
        if (!validBatchForDevice(batch, device)) throw new Error("Invalid current batch");
        await verifyFamilyDeviceTombstoneBatch(batch);
      } catch {
        return blockedAssessment(intent, "The current batch could not be verified after dispatch. The acknowledgement remains UNKNOWN; no retry can be sent.", {
          revision: overview.revision,
          cursor: device.cursor,
        });
      }
      currentBatch = batchReview(batch);
      if (!sameBatch(intent, batch)) {
        return blockedAssessment(intent, "The current batch differs from the exact dispatched batch. The acknowledgement remains UNKNOWN; no retry can be sent.", {
          revision: overview.revision,
          cursor: device.cursor,
          batch: currentBatch,
          matches: false,
        });
      }
    }
    return {
      state: "replay_ready",
      adult_id: intent.adult_id,
      device_id: intent.device_id,
      compartment_id: intent.compartment_id,
      current_revision: overview.revision,
      current_cursor: device.cursor,
      current_batch: currentBatch,
      batch_matches: currentBatch ? true : null,
      message: "This exact batch request may already have been dispatched. Its outcome is UNKNOWN; request only the read-only receipt for this adult, device, compartment, cursor range, and batch digest. Saved event operations remain visible for review; the receipt does not attest them separately. No second acknowledgement can be sent.",
      intent,
    };
  }
  if (device.cursor === intent.next_cursor && intent.next_cursor > intent.after_cursor) {
    return {
      state: "replay_ready",
      adult_id: intent.adult_id,
      device_id: intent.device_id,
      compartment_id: intent.compartment_id,
      current_revision: overview.revision,
      current_cursor: device.cursor,
      current_batch: null,
      batch_matches: null,
      message: "The device cursor reached this batch's next cursor. Review and explicitly request the exact prior receipt; no retry is automatic.",
      intent,
    };
  }
  if (device.cursor !== intent.after_cursor) {
    return blockedAssessment(intent, "The current device cursor is outside this batch's exact before/after range. No acknowledgement was sent.", {
      revision: overview.revision,
      cursor: device.cursor,
    });
  }
  let batch: FamilyDeviceSyncBatch;
  try {
    batch = await client.readChanges(device);
  } catch {
    if (intent.after_cursor === intent.next_cursor && intent.events.length === 0) {
      return {
        state: "replay_ready",
        adult_id: intent.adult_id,
        device_id: intent.device_id,
        compartment_id: intent.compartment_id,
        current_revision: overview.revision,
        current_cursor: device.cursor,
        current_batch: null,
        batch_matches: null,
        message: "The current batch could not be re-read. You may request only the stored no-op receipt after explicit review; no new batch will be acknowledged.",
        intent,
      };
    }
    return blockedAssessment(intent, "The exact current batch could not be re-read. No acknowledgement was sent.", {
      revision: overview.revision,
      cursor: device.cursor,
    });
  }
  if (!validBatchForDevice(batch, device)) return blockedAssessment(intent, "The service returned malformed current batch state. No acknowledgement was sent.", {
    revision: overview.revision,
    cursor: device.cursor,
  });
  try {
    await verifyFamilyDeviceTombstoneBatch(batch);
  } catch {
    return blockedAssessment(intent, "The current tombstone batch digest or event identity is invalid. No acknowledgement was sent.", {
      revision: overview.revision,
      cursor: device.cursor,
    });
  }
  if (sameBatch(intent, batch)) {
    return {
      state: "retry_ready",
      adult_id: intent.adult_id,
      device_id: intent.device_id,
      compartment_id: intent.compartment_id,
      current_revision: overview.revision,
      current_cursor: device.cursor,
      current_batch: batchReview(batch),
      batch_matches: true,
      message: "The current batch still matches the saved digest and event identities. Review and explicitly retry the same acknowledgement.",
      intent,
    };
  }
  if (intent.after_cursor === intent.next_cursor && intent.events.length === 0) {
    return {
      state: "replay_ready",
      adult_id: intent.adult_id,
      device_id: intent.device_id,
      compartment_id: intent.compartment_id,
      current_revision: overview.revision,
      current_cursor: device.cursor,
      current_batch: batchReview(batch),
      batch_matches: false,
      message: "A newer batch is now available. Only the stored no-op receipt may be requested; the newer events will not be acknowledged.",
      intent,
    };
  }
  return blockedAssessment(intent, "The current batch differs from the exact saved batch. No acknowledgement was sent.", {
    revision: overview.revision,
    cursor: device.cursor,
    batch: batchReview(batch),
    matches: false,
  });
}

function sameAssessment(left: FamilyDeviceSyncAckRecoveryAssessment, right: FamilyDeviceSyncAckRecoveryAssessment): boolean {
  return left.state === right.state && left.adult_id === right.adult_id && left.device_id === right.device_id &&
    left.compartment_id === right.compartment_id && left.current_revision === right.current_revision && left.current_cursor === right.current_cursor &&
    sameBatchReview(left.current_batch, right.current_batch) && left.batch_matches === right.batch_matches &&
    left.intent.batch_sha256 === right.intent.batch_sha256;
}

function hasExactObjectKeys(value: unknown, expected: string): boolean {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  return Object.keys(value).sort().join(",") === expected;
}

function validAckResult(
  result: unknown,
  device: FamilySharingDevice,
  intent: FamilyDeviceSyncAckIntent,
  requireReplay: boolean,
): result is FamilyDeviceSyncAckResult {
  if (!hasExactObjectKeys(result, "contract_version,device,receipt,replayed")) return false;
  const response = result as FamilyDeviceSyncAckResult;
  const receipt = response.receipt;
  return hasExactObjectKeys(response.device, "adult_id,compartment_id,created_at,cursor,id,label,state") &&
    hasExactObjectKeys(receipt, "acknowledged_at,adult_id,after_cursor,batch_sha256,compartment_id,device_id,next_cursor,no_op") &&
    typeof response.device.created_at === "string" && Number.isFinite(Date.parse(response.device.created_at)) &&
    response.contract_version === familyDeviceSyncContractVersion && validDevice(response.device) &&
    response.device.id === intent.device_id && response.device.adult_id === intent.adult_id &&
    response.device.compartment_id === intent.compartment_id && response.device.state === "active" &&
    response.device.cursor === intent.next_cursor && typeof response.replayed === "boolean" &&
    (!requireReplay || response.replayed) && receipt?.adult_id === intent.adult_id && receipt.device_id === intent.device_id &&
    receipt.compartment_id === intent.compartment_id && receipt.after_cursor === intent.after_cursor &&
    receipt.next_cursor === intent.next_cursor && receipt.batch_sha256 === intent.batch_sha256 &&
    receipt.no_op === (intent.events.length === 0) && Number.isFinite(Date.parse(receipt.acknowledged_at)) &&
    device.adult_id === intent.adult_id && device.compartment_id === intent.compartment_id;
}

function validOperationReceipt(
  value: unknown,
  device: FamilySharingDevice,
  event: FamilyDeviceSyncAckNormalEventIdentity,
): value is FamilyDeviceSyncOperationReceipt {
  if (!hasExactObjectKeys(value,
    "base_version,committed_at,content_sha256,contract_version,cursor,device_id,item_id,item_version,operation_id")) return false;
  const receipt = value as FamilyDeviceSyncOperationReceipt;
  return receipt.contract_version === familyDeviceSyncContractVersion &&
    receipt.operation_id === event.operation_id && receipt.device_id === device.id &&
    receipt.item_id === event.item_id && receipt.base_version === event.item_version - 1 &&
    receipt.item_version === event.item_version && receipt.cursor === event.cursor &&
    receipt.content_sha256 === event.content_sha256 &&
    typeof receipt.committed_at === "string" && Number.isFinite(Date.parse(receipt.committed_at));
}

/** Checks one saved sync operation through GET; this is separate from the batch ACK outcome. */
export async function checkFamilyDeviceSyncOperationAfterReload(
  intent: FamilyDeviceSyncAckIntent,
  reviewed: FamilyDeviceSyncAckRecoveryAssessment,
  eventID: string,
  client: FamilyDeviceSyncAckRecoveryClient,
): Promise<FamilyDeviceSyncOperationReceipt> {
  if (!validIntent(intent) || reviewed.state !== "replay_ready" || !validIntent(reviewed.intent) ||
    JSON.stringify(reviewed.intent) !== JSON.stringify(intent) || typeof client.readExactOperationReceipt !== "function") {
    throw new FamilySharingError(409, "Review the saved exact batch before reading an operation status.");
  }
  const event = intent.events.find((candidate) => candidate.event_id === eventID);
  if (!event || "forgotten_item_id" in event || !event.operation_id || event.device_id !== intent.device_id ||
    event.item_version < 2) {
    throw new FamilySharingError(409, "This batch has no exact same-device sync operation to check.");
  }
  const fresh = await inspectFamilyDeviceSyncAckAfterReload(intent, client);
  if (!sameAssessment(reviewed, fresh)) {
    throw new FamilySharingError(409, "The adult, device, or exact batch checkpoint changed. Refresh before checking operation status.");
  }
  const before = await client.readCurrentOverview();
  const device = validOverview(before)
    ? before.devices.find((candidate) => candidate.id === intent.device_id && candidate.adult_id === intent.adult_id)
    : undefined;
  if (!validOverview(before) || before.adult_id !== intent.adult_id ||
    before.compartment_id !== intent.compartment_id || before.revision !== fresh.current_revision ||
    !device || device.state !== "active" || device.compartment_id !== intent.compartment_id ||
    device.cursor !== fresh.current_cursor) {
    throw new FamilySharingError(409, "The owner or device checkpoint changed before operation readback.");
  }
  let receipt: FamilyDeviceSyncOperationReceipt;
  try {
    receipt = await client.readExactOperationReceipt(device, event);
  } catch {
    throw new FamilySharingError(0, "The exact read-only sync operation receipt is unavailable.");
  }
  if (!validOperationReceipt(receipt, device, event)) {
    throw new FamilySharingError(502, "The sync operation receipt contained unexpected content or did not match the saved item, version, digest, cursor, and device.");
  }
  const after = await client.readCurrentOverview();
  const currentDevice = validOverview(after)
    ? after.devices.find((candidate) => candidate.id === intent.device_id && candidate.adult_id === intent.adult_id)
    : undefined;
  if (!validOverview(after) || after.adult_id !== intent.adult_id ||
    after.compartment_id !== intent.compartment_id || after.revision !== before.revision ||
    !currentDevice || currentDevice.state !== "active" ||
    currentDevice.compartment_id !== intent.compartment_id || currentDevice.cursor !== device.cursor) {
    throw new FamilySharingError(409, "The owner or device checkpoint changed during operation readback.");
  }
  return receipt;
}

export async function confirmFamilyDeviceSyncAckRecovery(
  intent: FamilyDeviceSyncAckIntent,
  priorAssessment: FamilyDeviceSyncAckRecoveryAssessment,
  confirmed: boolean,
  client: FamilyDeviceSyncAckRecoveryClient,
  storage: FamilyDeviceSyncAckRecoveryStorage,
): Promise<FamilyDeviceSyncAckRecoveryOutcome> {
  if (!validIntent(intent) || !confirmed || !validIntent(priorAssessment?.intent) ||
    JSON.stringify(intent) !== JSON.stringify(priorAssessment.intent) || priorAssessment.state === "blocked") {
    return { ...emptyOutcome, message: "Review and confirm the exact saved batch before requesting recovery." };
  }
  const savedBeforeRequest = readFamilyDeviceSyncAckIntent(storage);
  if (!savedBeforeRequest.intent || savedBeforeRequest.malformed || !sameIntent(savedBeforeRequest.intent, intent)) {
    return { ...emptyOutcome, message: "The exact saved batch reference changed. The acknowledgement remains UNKNOWN; no request was sent." };
  }
  if (JSON.stringify(savedBeforeRequest.intent) !== JSON.stringify(intent)) {
    if (savedBeforeRequest.intent.request_dispatched !== true || priorAssessment.state !== "replay_ready") {
      return { ...emptyOutcome, message: "The batch was dispatched after this review. Its outcome remains UNKNOWN; no second acknowledgement was sent." };
    }
    // A pre-dispatch in-memory review may still be mounted after a lost POST.
    // Adopt only the exact durable dispatch marker and continue to GET recovery.
    intent = savedBeforeRequest.intent;
  }
  const fresh = await inspectFamilyDeviceSyncAckAfterReload(intent, client);
  if (!sameAssessment(priorAssessment, fresh)) {
    return { ...emptyOutcome, message: "The overview or exact batch changed after review. Refresh and review again; no acknowledgement was sent." };
  }
  let device: FamilySharingDevice | undefined;
  let verifiedRevision: number | undefined;
  try {
    const overview = await client.readCurrentOverview();
    if (!validOverview(overview) || overview.adult_id !== intent.adult_id || overview.compartment_id !== intent.compartment_id ||
      overview.revision !== fresh.current_revision) {
      return { ...emptyOutcome, message: "The current adult/compartment changed before acknowledgement. No request was sent." };
    }
    verifiedRevision = overview.revision;
    device = overview.devices.find((candidate) => candidate.id === intent.device_id && candidate.adult_id === intent.adult_id);
  } catch {
    return { ...emptyOutcome, message: "The current device state is unavailable. No acknowledgement was sent." };
  }
  const cursorIsInExactRange = device?.cursor === intent.after_cursor || device?.cursor === intent.next_cursor;
  if (!device || device.state !== "active" || device.compartment_id !== intent.compartment_id || !cursorIsInExactRange) {
    return { ...emptyOutcome, message: "The exact device is revoked or its cursor changed. No acknowledgement was sent." };
  }
  if (priorAssessment.state === "replay_ready") {
    if (typeof client.readExactReceipt !== "function") {
      return { ...emptyOutcome, message: "The current client has no exact read-only receipt lookup. The acknowledgement outcome remains UNKNOWN; no second acknowledgement was sent." };
    }
    let savedResult: FamilyDeviceSyncAckResult;
    try {
      savedResult = await client.readExactReceipt(device, intent);
    } catch {
      return { ...emptyOutcome, message: "The exact read-only receipt lookup is unavailable. The acknowledgement outcome remains UNKNOWN; no second acknowledgement was sent." };
    }
    if (!validAckResult(savedResult, device, intent, true)) {
      return { ...emptyOutcome, message: "The exact read-only receipt did not match this adult, device, compartment, cursor range, and batch digest. The acknowledgement remains UNKNOWN; keep the reference. No second acknowledgement was sent." };
    }
    try {
      const afterReceipt = await client.readCurrentOverview();
      const currentDevice = validOverview(afterReceipt)
        ? afterReceipt.devices.find((candidate) => candidate.id === intent.device_id && candidate.adult_id === intent.adult_id)
        : undefined;
      if (!validOverview(afterReceipt) || afterReceipt.adult_id !== intent.adult_id ||
        afterReceipt.compartment_id !== intent.compartment_id || afterReceipt.revision !== verifiedRevision ||
        !currentDevice || currentDevice.state !== "active" || currentDevice.compartment_id !== intent.compartment_id ||
        currentDevice.cursor !== intent.next_cursor) {
        return { ...emptyOutcome, message: "The adult, compartment, device, or cursor changed during exact receipt recovery. The receipt remains unverified and no second acknowledgement was sent." };
      }
    } catch {
      return { ...emptyOutcome, message: "Current scope could not be re-read after receipt lookup. Keep the acknowledgement UNKNOWN; no second acknowledgement was sent." };
    }
    if (!clearFamilyDeviceSyncAckIntent(storage, intent)) {
      return {
        state: "receipt_recovered",
        message: "The exact receipt was verified, but this exact session reference could not be cleared. A later refresh may recover this same read-only receipt again.",
        receipt: savedResult.receipt,
        replayed: true,
      };
    }
    return {
      state: "receipt_recovered",
      message: "Recovered the exact acknowledgement receipt by read-only lookup. No second acknowledgement was sent.",
      receipt: savedResult.receipt,
      replayed: true,
    };
  }
  if (intent.events.some((event) => "forgotten_item_id" in event)) {
    return { ...emptyOutcome, message: "A tombstone batch must be applied to this browser session's synthetic device item map in the Family panel before acknowledgement. Reopen that exact batch; no recovery retry was sent." };
  }
  let dispatchedIntent: FamilyDeviceSyncAckIntent;
  try {
    dispatchedIntent = markFamilyDeviceSyncAckRequestDispatched(storage, intent, verifiedRevision!);
  } catch (cause) {
    return { ...emptyOutcome, message: cause instanceof FamilySharingError ? cause.message : "The exact dispatched reference could not be retained. No acknowledgement was sent." };
  }
  let result: FamilyDeviceSyncAckResult;
  try {
    result = await client.acknowledgeExact(device, dispatchedIntent);
  } catch (cause) {
    if (cause instanceof FamilySharingError && cause.status > 0 && cause.status < 500) {
      const message = cause.status === 409
        ? "The service rejected this exact batch because its cursor or contents changed. No acknowledgement was accepted; reload and review the current batch before another request."
        : cause.status === 410
          ? "The service rejected this exact batch because the device is no longer active. No acknowledgement was accepted; reload current state before continuing."
          : "The service rejected this exact acknowledgement. No acknowledgement was accepted; reload the current state before continuing.";
      return { ...emptyOutcome, message };
    }
    return { ...emptyOutcome, message: "The acknowledgement result is uncertain. The exact redacted reference remains in this tab for manual recovery." };
  }
  if (!validAckResult(result, device, intent, false)) {
    return { ...emptyOutcome, message: "The service response did not match the exact saved batch and device. Keep the reference and refresh current state." };
  }
  if (!clearFamilyDeviceSyncAckIntent(storage, intent)) {
    return {
      state: "receipt_recovered",
      message: "The exact receipt was verified, but this exact session reference could not be cleared. A later refresh may recover this same read-only receipt again.",
      receipt: result.receipt,
      replayed: result.replayed,
    };
  }
  return {
    state: "receipt_recovered",
    message: result.replayed
      ? "Recovered the same exact acknowledgement receipt. No second cursor advance occurred."
      : "Acknowledged the exact reviewed batch and verified its receipt.",
    receipt: result.receipt,
    replayed: result.replayed,
  };
}

function sameFamilyDeviceRecoveryCheckpoint(left: FamilySharingOverview, right: FamilySharingOverview): boolean {
  if (!validOverview(right) || left.adult_id !== right.adult_id ||
    left.compartment_id !== right.compartment_id || left.revision !== right.revision ||
    left.sync_cursor !== right.sync_cursor || left.items.length !== right.items.length ||
    left.devices.length !== right.devices.length ||
    new Set(left.items.map((item) => item.id)).size !== left.items.length ||
    new Set(right.items.map((item) => item.id)).size !== right.items.length ||
    new Set(left.devices.map((device) => device.id)).size !== left.devices.length ||
    new Set(right.devices.map((device) => device.id)).size !== right.devices.length) return false;
  return left.items.every((item) => {
    const current = right.items.find((candidate) => candidate.id === item.id);
    return current?.compartment_id === item.compartment_id && current.title === item.title &&
      current.version === item.version && current.content_sha256 === item.content_sha256 &&
      current.created_at === item.created_at;
  }) && left.devices.every((device) => {
    const current = right.devices.find((candidate) => candidate.id === device.id);
    return current?.adult_id === device.adult_id && current.compartment_id === device.compartment_id &&
      current.state === device.state && current.cursor === device.cursor &&
      current.label === device.label && current.created_at === device.created_at &&
      current.revoked_at === device.revoked_at;
  });
}

/** Reads the view state without dispatching an acknowledgement; failed reloads discard stale current-state views. */
export async function loadFamilyDeviceSyncAckRecoveryViewState(
  client: FamilyDeviceSyncAckRecoveryClient,
  storage: FamilyDeviceSyncAckRecoveryStorage | null,
): Promise<FamilyDeviceSyncAckRecoveryViewState> {
  const empty: FamilyDeviceSyncAckRecoveryViewState = {
    overview: null,
    selectedDeviceID: "",
    intent: null,
    assessment: null,
    notice: "",
    error: "",
  };
  if (!storage) return { ...empty, error: "Session storage is unavailable. No acknowledgement or retry can be prepared." };

  const stored = readFamilyDeviceSyncAckIntent(storage);
  if (stored.malformed) return { ...empty, error: "The saved batch reference is malformed or unavailable. No action was sent." };

  let overview: FamilySharingOverview;
  try {
    overview = await client.readCurrentOverview();
  } catch {
    return {
      ...empty,
      intent: stored.intent,
      error: "The current family/device overview could not be read. No acknowledgement was sent.",
    };
  }
  if (!validOverview(overview)) {
    return {
      ...empty,
      intent: stored.intent,
      error: "The current family/device overview could not be read. No acknowledgement was sent.",
    };
  }

  if (stored.intent) {
    let assessment: FamilyDeviceSyncAckRecoveryAssessment;
    let assessedOverview: FamilySharingOverview | null = null;
    let finalOverview: FamilySharingOverview;
    try {
      assessment = await inspectFamilyDeviceSyncAckAfterReload(stored.intent, {
        ...client,
        readCurrentOverview: async () => {
          assessedOverview = await client.readCurrentOverview();
          return assessedOverview;
        },
      });
      finalOverview = await client.readCurrentOverview();
    } catch {
      return {
        ...empty,
        intent: stored.intent,
        error: "The current family/device overview could not be read. No acknowledgement was sent.",
      };
    }
    if (!assessedOverview || !sameFamilyDeviceRecoveryCheckpoint(overview, assessedOverview) ||
      !sameFamilyDeviceRecoveryCheckpoint(assessedOverview, finalOverview)) {
      return {
        ...empty,
        intent: stored.intent,
        error: "The owner, device, or item checkpoint changed across recovery reads. Refresh current state; no acknowledgement was sent.",
      };
    }
    return {
      overview: finalOverview,
      selectedDeviceID: finalOverview.devices.find((device) => device.state === "active")?.id ?? "",
      intent: stored.intent,
      assessment,
      notice: "A saved exact batch reference was found. Current state was read; this refresh sent no acknowledgement.",
      error: "",
    };
  }

  return {
    overview,
    selectedDeviceID: overview.devices.find((device) => device.state === "active")?.id ?? "",
    intent: null,
    assessment: null,
    notice: "Current synthetic device state is loaded. Review a batch to create a redacted session recovery reference.",
    error: "",
  };
}

type SyncAckFetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export function createFamilyDeviceSyncAckRecoveryClient(fetcher: SyncAckFetch = fetch): FamilyDeviceSyncAckRecoveryClient {
  return {
    readCurrentOverview: () => loadFamilySharingOverview(fetcher),
    readChanges: (device) => loadSyntheticFamilyDeviceChanges(device, fetcher),
    async readExactOperationReceipt(device, event) {
      if (!validDevice(device) || device.state !== "active" ||
        !validEventIdentity(event, device.adult_id, event.cursor) ||
        event.device_id !== device.id || !event.operation_id || event.item_version < 2) {
        throw new FamilySharingError(400, "The exact same-device sync operation identity is invalid.");
      }
      return readSyntheticFamilyDeviceSyncReceipt(
        device, event.operation_id, event.item_id, event.item_version - 1, fetcher);
    },
    async readExactReceipt(device, intent) {
      if (!validDevice(device) || device.state !== "active" || device.id !== intent.device_id ||
        device.adult_id !== intent.adult_id || device.compartment_id !== intent.compartment_id ||
        (device.cursor !== intent.after_cursor && device.cursor !== intent.next_cursor) || !validIntent(intent)) {
        throw new FamilySharingError(400, "The exact active device and saved receipt scope do not match.");
      }
      const query = new URLSearchParams({
        contract_version: familyDeviceSyncContractVersion,
        compartment_id: intent.compartment_id,
        after_cursor: String(intent.after_cursor),
        next_cursor: String(intent.next_cursor),
        batch_sha256: intent.batch_sha256,
      });
      let response: Response;
      try {
        response = await fetcher(`${familyAPI}/devices/${encodeURIComponent(device.id)}/ack?${query}`, {
          method: "GET",
          credentials: "same-origin",
          cache: "no-store",
        });
      } catch {
        throw new FamilySharingError(0, "The exact read-only acknowledgement receipt is unavailable.");
      }
      if (!response.ok) throw new FamilySharingError(response.status, "BHG did not return the exact saved acknowledgement receipt.");
      let result: unknown;
      try {
        result = await response.json();
      } catch {
        throw new FamilySharingError(502, "BHG returned an unreadable acknowledgement receipt.");
      }
      if (!validAckResult(result, device, intent, true)) {
        throw new FamilySharingError(502, "BHG returned an acknowledgement receipt outside the exact adult, device, compartment, cursor range, and batch digest.");
      }
      return result;
    },
    async acknowledgeExact(device, intent) {
      if (!validDevice(device) || device.state !== "active" || device.id !== intent.device_id ||
        device.adult_id !== intent.adult_id || device.compartment_id !== intent.compartment_id || !validIntent(intent)) {
        throw new FamilySharingError(400, "The exact synthetic device and saved batch do not match.");
      }
      let response: Response;
      try {
        response = await fetcher(`${familyAPI}/devices/${encodeURIComponent(device.id)}/ack`, {
          method: "POST",
          credentials: "same-origin",
          cache: "no-store",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            contract_version: familyDeviceSyncContractVersion,
            after_cursor: intent.after_cursor,
            next_cursor: intent.next_cursor,
            batch_sha256: intent.batch_sha256,
            confirm_exact_batch: true,
          }),
        });
      } catch {
        throw new FamilySharingError(0, "The acknowledgement result is uncertain. Keep the exact session reference and refresh before retrying.");
      }
      if (!response.ok) throw new FamilySharingError(response.status, "BHG did not acknowledge the exact saved batch.");
      try {
        return await response.json() as FamilyDeviceSyncAckResult;
      } catch {
        throw new FamilySharingError(502, "BHG returned an unreadable acknowledgement response.");
      }
    },
  };
}

export function FamilyDeviceSyncAckRecoveryAssessmentView({
  assessment,
  confirmed,
  disabled,
  readOnlyReceiptAvailable = false,
  onConfirm,
  onRefresh,
}: {
  assessment: FamilyDeviceSyncAckRecoveryAssessment;
  confirmed: boolean;
  disabled: boolean;
  readOnlyReceiptAvailable?: boolean;
  onConfirm: () => void;
  onRefresh: () => void;
}) {
  const intent = assessment.intent;
  const tombstoneNeedsLocalApply = assessment.state === "retry_ready" &&
    intent.events.some((event) => "forgotten_item_id" in event);
  const batchComparison = assessment.batch_matches === true
    ? "Exact saved batch matched"
    : assessment.batch_matches === false
      ? (assessment.state === "replay_ready" ? "Saved no-op receipt only; current batch differs" : "Current batch differs from saved batch")
      : assessment.state === "replay_ready"
        ? (intent.request_dispatched !== false ? "Dispatched batch outcome UNKNOWN; receipt lookup only" :
          intent.after_cursor === intent.next_cursor ? "No-op batch not re-read; receipt lookup only" : "Cursor reached the saved next checkpoint; receipt readback only")
        : "Current batch not verified";
  return <div className={`family-device-ack-recovery__assessment is-${assessment.state}`} aria-label="Exact device acknowledgement recovery">
    <p role={assessment.state === "blocked" ? "alert" : "status"}>{assessment.message}</p>
    <p className={`family-device-ack-recovery__comparison is-${assessment.batch_matches === false ? "mismatch" : assessment.batch_matches === true ? "match" : "unknown"}`} role={assessment.state === "blocked" ? "alert" : "status"}>
      <strong>{batchComparison}</strong>
      {assessment.batch_matches === false && assessment.state === "blocked" && <> No acknowledgement can be retried unless a fresh read confirms this same saved batch identity.</>}
      {assessment.batch_matches === false && assessment.state === "replay_ready" && <> Only the previously committed no-op receipt may be requested; newer events will not be acknowledged.</>}
      {assessment.batch_matches === true && <> The saved cursor range, digest, and redacted event identities match the current batch.</>}
      {assessment.batch_matches === null && assessment.state === "blocked" && <> The current checkpoint or batch could not be verified. No acknowledgement will be sent.</>}
      {assessment.batch_matches === null && assessment.state === "replay_ready" && intent.after_cursor === intent.next_cursor && <> Current no-op state could not be re-read. Only the stored receipt can be requested; newer events will not be acknowledged.</>}
    </p>
    <dl>
      <div><dt>Adult</dt><dd><code>{intent.adult_id}</code></dd></div>
      <div><dt>Private compartment</dt><dd><code>{intent.compartment_id}</code></dd></div>
      <div><dt>Device</dt><dd><code>{intent.device_id}</code></dd></div>
      <div><dt>Saved dispatch revision</dt><dd>{intent.request_base_revision ?? "unknown"}</dd></div>
      <div><dt>Service revision</dt><dd>{assessment.current_revision ?? "unknown"}</dd></div>
    </dl>
    <dl className="family-device-ack-recovery__checkpoints" aria-label="Saved and current batch checkpoint comparison">
      <div><dt>Saved batch range</dt><dd>{intent.after_cursor} to {intent.next_cursor}</dd></div>
      <div><dt>Current device cursor</dt><dd>{assessment.current_cursor ?? "unknown"}</dd></div>
      <div><dt>Saved batch digest</dt><dd><code>{intent.batch_sha256}</code></dd></div>
      <div><dt>Current batch digest</dt><dd><code>{assessment.current_batch?.batch_sha256 ?? "not verified"}</code></dd></div>
      <div><dt>Current batch range</dt><dd>{assessment.current_batch ? `${assessment.current_batch.after_cursor} to ${assessment.current_batch.next_cursor}` : "not verified"}</dd></div>
      <div><dt>Current event count</dt><dd>{assessment.current_batch?.events.length ?? "not verified"}</dd></div>
    </dl>
    {intent.events.length > 0 && <ol aria-label="Redacted exact event identities">
      {intent.events.map((event) => <li key={event.event_id}>
        {"forgotten_item_id" in event
          ? <><code>{event.event_id}</code> · cursor {event.cursor} · local delete <code>{event.forgotten_item_id}</code> · no body or citation retained</>
          : <><code>{event.event_id}</code> · operation <code>{event.operation_id ?? "not recorded"}</code> · cursor {event.cursor} · item <code>{event.item_id}</code> v{event.item_version} · SHA-256 <code>{event.content_sha256}</code></>}
      </li>)}
    </ol>}
    {assessment.current_batch && assessment.batch_matches !== true && assessment.current_batch.events.length > 0 && <details className="family-device-ack-recovery__current-events">
      <summary>Current redacted event identities ({assessment.current_batch.events.length})</summary>
      <ol aria-label="Current redacted event identities">
        {assessment.current_batch.events.map((event) => <li key={event.event_id}>
          {"forgotten_item_id" in event
            ? <><code>{event.event_id}</code> · cursor {event.cursor} · local delete <code>{event.forgotten_item_id}</code> · no body or citation retained</>
            : <><code>{event.event_id}</code> · operation <code>{event.operation_id ?? "not recorded"}</code> · cursor {event.cursor} · item <code>{event.item_id}</code> v{event.item_version} · SHA-256 <code>{event.content_sha256}</code></>}
        </li>)}
      </ol>
    </details>}
    <div className="family-device-ack-recovery__actions">
      {tombstoneNeedsLocalApply && <p role="alert">Apply the exact redacted delete in the Family panel's browser-session device map before acknowledging. This recovery view will not retry the write.</p>}
      {assessment.state === "replay_ready" && !readOnlyReceiptAvailable && <p role="alert">This service client has no exact GET receipt reader. The acknowledgement remains UNKNOWN; no second acknowledgement can be requested.</p>}
      <button type="button" disabled={disabled || assessment.state === "blocked" || tombstoneNeedsLocalApply || !confirmed || (assessment.state === "replay_ready" && !readOnlyReceiptAvailable)} onClick={onConfirm}>
        {assessment.state === "blocked" ? "Acknowledgement blocked" : assessment.state === "replay_ready" ? "Request exact prior receipt" : "Confirm exact batch acknowledgement"}
      </button>
      <button type="button" disabled={disabled} onClick={onRefresh}>Re-read current device state</button>
    </div>
  </div>;
}

export function FamilyDeviceSyncAckBlockedReferenceView({
  confirmed,
  disabled,
  onConfirmedChange,
  onDiscard,
}: {
  confirmed: boolean;
  disabled: boolean;
  onConfirmedChange: (confirmed: boolean) => void;
  onDiscard: () => void;
}) {
  return <div className="family-device-ack-recovery__discard">
    <label>
      <input type="checkbox" checked={confirmed} disabled={disabled} onChange={(event) => onConfirmedChange(event.target.checked)} />
      I understand that discarding removes only this tab's reference; it cannot undo or determine whether the service acknowledged the batch.
    </label>
    <button type="button" disabled={disabled || !confirmed} onClick={onDiscard}>Discard blocked tab reference</button>
  </div>;
}

export function FamilyDeviceSyncAckRecoveryErrorNotice({ message }: { message: string }) {
  return <p className="family-device-ack-recovery__error" role="alert">{message}</p>;
}

function currentRevokedRecoveryContext(
  overview: FamilySharingOverview | null,
  intent: FamilyDeviceSyncAckIntent | null,
  assessment: FamilyDeviceSyncAckRecoveryAssessment | null,
): { revoked: FamilySharingDevice; active: FamilySharingDevice[]; unaffected: FamilySharingItemSummary[] } | null {
  if (!overview || !intent || !assessment || assessment.state !== "blocked" || !validOverview(overview) ||
    !sameIntent(assessment.intent, intent) || overview.adult_id !== intent.adult_id ||
    overview.compartment_id !== intent.compartment_id || assessment.current_revision !== overview.revision ||
    new Set(overview.devices.map((device) => device.id)).size !== overview.devices.length ||
    !Array.isArray(overview.items) ||
    new Set(overview.items.map((item) => item.id)).size !== overview.items.length ||
    !overview.items.every((item) => /^fitem_[0-9a-f]{32}$/.test(item.id) &&
      item.compartment_id === overview.compartment_id && Number.isSafeInteger(item.version) &&
      item.version > 0 && /^[0-9a-f]{64}$/.test(item.content_sha256))) return null;
  const matching = overview.devices.filter((device) => device.id === intent.device_id &&
    device.adult_id === intent.adult_id && device.compartment_id === intent.compartment_id);
  if (matching.length !== 1 || matching[0].state !== "revoked" ||
    matching[0].cursor !== assessment.current_cursor ||
    !Number.isFinite(Date.parse(matching[0].revoked_at ?? ""))) return null;
  const affectedItems = new Set(intent.events.flatMap((event) =>
    "item_id" in event ? [event.item_id] : []));
  return {
    revoked: matching[0],
    active: overview.devices.filter((device) => device.id !== intent.device_id &&
      device.adult_id === intent.adult_id && device.compartment_id === intent.compartment_id &&
      device.state === "active"),
    unaffected: overview.items.filter((item) => !affectedItems.has(item.id)),
  };
}

export function FamilyDeviceSyncAckReloadRecovery({
  client = createFamilyDeviceSyncAckRecoveryClient(),
  storage = browserSessionStorage(),
}: {
  client?: FamilyDeviceSyncAckRecoveryClient;
  storage?: FamilyDeviceSyncAckRecoveryStorage | null;
}) {
  const [overview, setOverview] = useState<FamilySharingOverview | null>(null);
  const [selectedDeviceID, setSelectedDeviceID] = useState("");
  const [intent, setIntent] = useState<FamilyDeviceSyncAckIntent | null>(null);
  const [assessment, setAssessment] = useState<FamilyDeviceSyncAckRecoveryAssessment | null>(null);
  const [confirmed, setConfirmed] = useState(false);
  const [discardConfirmed, setDiscardConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [outcome, setOutcome] = useState(emptyOutcome);
  const [operationReceipt, setOperationReceipt] = useState<{
    eventID: string;
    receipt: FamilyDeviceSyncOperationReceipt;
  } | null>(null);
  const [currentCheckpoint, setCurrentCheckpoint] = useState<{
    adultID: string;
    compartmentID: string;
    deviceID: string;
    revision: number;
    cursor: number;
  } | null>(null);
  // A later owner refresh supersedes every older read, even when its response
  // arrives last after a device was revoked or the owner scope changed.
  const ownerReadGeneration = useRef(0);
  const revokedContext = currentRevokedRecoveryContext(overview, intent, assessment);

  async function refreshCurrentState() {
    const generation = ++ownerReadGeneration.current;
    setOverview(null);
    setSelectedDeviceID("");
    setAssessment(null);
    setConfirmed(false);
    setOperationReceipt(null);
    setCurrentCheckpoint(null);
    // A prior receipt is historical. Hide it before a fresh owner/device read
    // so a revoked device or an unavailable owner view cannot look current.
    setOutcome(emptyOutcome);
    if (!storage) {
      setIntent(null);
      setNotice("");
      setDiscardConfirmed(false);
      setBusy(false);
      setError("Session storage is unavailable. No acknowledgement or retry can be prepared.");
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    setConfirmed(false);
    setDiscardConfirmed(false);
    try {
      const view = await loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
      if (generation !== ownerReadGeneration.current) return;
      setOverview(view.overview);
      setSelectedDeviceID(view.selectedDeviceID);
      setIntent(view.intent);
      setAssessment(view.assessment);
      setNotice(view.notice);
      setError(view.error);
    } catch {
      if (generation !== ownerReadGeneration.current) return;
      setOverview(null);
      setSelectedDeviceID("");
      setAssessment(null);
      setError("The current family/device overview could not be read. No acknowledgement was sent.");
    } finally {
      if (generation === ownerReadGeneration.current) setBusy(false);
    }
  }

  // A tab can lose access to session storage while an earlier owner read is
  // pending. Re-read on storage changes so that request cannot restore an old
  // recovery scope or leave the refresh control permanently busy.
  useEffect(() => { void refreshCurrentState(); }, [storage]);

  async function reviewSelectedBatch() {
    if (!storage || !selectedDeviceID) return;
    const generation = ++ownerReadGeneration.current;
    setBusy(true);
    setError("");
    setNotice("");
    setOutcome(emptyOutcome);
    setOperationReceipt(null);
    setCurrentCheckpoint(null);
    setConfirmed(false);
    setDiscardConfirmed(false);
    try {
      const prepared = await prepareFamilyDeviceSyncAckIntent(selectedDeviceID, client, storage);
      if (generation !== ownerReadGeneration.current) return;
      setIntent(prepared.intent);
      setAssessment(prepared.assessment);
      setNotice("Exact batch reference saved in this tab before any acknowledgement request.");
    } catch (cause) {
      if (generation !== ownerReadGeneration.current) return;
      setError(cause instanceof FamilySharingError ? cause.message : "The exact batch could not be reviewed. No acknowledgement was sent.");
    } finally {
      if (generation === ownerReadGeneration.current) setBusy(false);
    }
  }

  async function checkOperationStatus(eventID: string) {
    if (!intent || !assessment || assessment.state !== "replay_ready" || busy) return;
    const generation = ++ownerReadGeneration.current;
    setBusy(true);
    setError("");
    setOperationReceipt(null);
    setCurrentCheckpoint(null);
    try {
      const receipt = await checkFamilyDeviceSyncOperationAfterReload(intent, assessment, eventID, client);
      if (generation !== ownerReadGeneration.current) return;
      setOperationReceipt({ eventID, receipt });
      setNotice("The exact sync operation receipt was read. This does not resolve the separate batch acknowledgement outcome.");
    } catch (cause) {
      if (generation !== ownerReadGeneration.current) return;
      const message = cause instanceof FamilySharingError ? cause.message :
        "The exact sync operation status could not be verified.";
      setAssessment(blockedAssessment(intent, message));
      setConfirmed(false);
      setError(message);
    } finally {
      if (generation === ownerReadGeneration.current) setBusy(false);
    }
  }

  async function requestRecovery() {
    if (!intent || !assessment || !storage) return;
    const generation = ++ownerReadGeneration.current;
    setBusy(true);
    setError("");
    setCurrentCheckpoint(null);
    setOverview(null);
    setSelectedDeviceID("");
    setAssessment(null);
    setConfirmed(false);
    setOperationReceipt(null);
    setDiscardConfirmed(false);
    try {
      const result = await confirmFamilyDeviceSyncAckRecovery(intent, assessment, confirmed, client, storage);
      // The helper may finish after a newer owner/device read superseded this
      // view. Never restore its old tab reference into the newer scope.
      if (generation !== ownerReadGeneration.current) return;
      // The helper clears its tab reference after verifying a receipt. Retain a
      // dispatched, GET-only reference until this view also verifies the final
      // owner/device checkpoint, including after a newly accepted ACK response.
      const checkpointIntent: FamilyDeviceSyncAckIntent = intent.request_dispatched === false
        ? { ...intent, request_dispatched: true, request_base_revision: assessment.current_revision }
        : intent;
      if (result.state === "receipt_recovered") {
        try {
          storeFamilyDeviceSyncAckIntent(storage, checkpointIntent);
        } catch {
          if (generation !== ownerReadGeneration.current) return;
          setOutcome(emptyOutcome);
          setIntent(null);
          setNotice("");
          setError("The exact receipt was read, but its redacted tab reference could not be retained for current checkpoint verification. The result is hidden; refresh current state before another review.");
          return;
        }
      }
      if (generation !== ownerReadGeneration.current) return;
      if (result.state === "receipt_recovered") {
        // The receipt does not make the pre-acknowledgement overview current.
        // Hide that snapshot before the follow-up GET and keep it hidden if the
        // fresh read fails.
        setOverview(null);
        setSelectedDeviceID("");
        setAssessment(null);
        setConfirmed(false);
        setNotice("");
        try {
          const current = await loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
          if (generation !== ownerReadGeneration.current) return;
          setOverview(current.overview);
          setSelectedDeviceID(current.selectedDeviceID);
          setIntent(current.intent);
          setAssessment(current.assessment);
          if (current.error) {
            setOutcome(emptyOutcome);
            setNotice("");
            setError(`The receipt was verified, but the previous overview is stale. ${current.error} Refresh before reviewing another batch.`);
          } else if (current.overview) {
            const matchingDevices = current.overview.devices.filter((device) =>
              device.id === intent.device_id && device.adult_id === intent.adult_id &&
              device.compartment_id === intent.compartment_id && device.state === "active");
            // A new ACK advances the family revision by its cursor delta, or
            // by one for a no-op; a read-only replay must leave it unchanged.
            const expectedRevision = result.replayed && assessment.state === "replay_ready"
              ? assessment.current_revision
              : assessment.current_revision === null ? null
                : assessment.current_revision + Math.max(1, intent.next_cursor - intent.after_cursor);
            const scopeMatches = current.overview.adult_id === intent.adult_id &&
              current.overview.compartment_id === intent.compartment_id &&
              expectedRevision !== null && Number.isSafeInteger(expectedRevision) &&
              current.overview.revision === expectedRevision &&
              matchingDevices.length === 1 && matchingDevices[0].cursor === intent.next_cursor;
            if (!scopeMatches || !currentSavedEventItemsMatch(intent, current.overview)) {
              const checkpoint = scopeMatches ? "exact saved item checkpoint" : "owner revision or device cursor";
              const ack = scopeMatches ? "ACK" : "exact ACK";
              setOutcome(emptyOutcome);
              setOverview(null);
              setSelectedDeviceID("");
              setAssessment(null);
              setNotice("");
              setError(`The ${checkpoint} changed after the ${ack} ${assessment.state === "replay_ready" ? "receipt GET" : "response"}. The prior receipt is hidden; refresh current state before another review. No acknowledgement was retried.`);
            } else {
              if (!clearFamilyDeviceSyncAckIntent(storage, checkpointIntent)) {
                setOutcome(emptyOutcome);
                setOverview(null);
                setSelectedDeviceID("");
                setAssessment(null);
                setNotice("");
                setError("The exact redacted tab reference changed or could not be cleared after current checkpoint verification. The receipt is hidden; refresh before another read-only review.");
              } else {
                setIntent(null);
                setAssessment(null);
                setOutcome(result);
                setCurrentCheckpoint({
                  adultID: intent.adult_id, compartmentID: intent.compartment_id,
                  deviceID: intent.device_id, revision: current.overview.revision,
                  cursor: matchingDevices[0].cursor,
                });
                setNotice(result.message);
              }
            }
          } else {
            setOutcome(emptyOutcome);
            setNotice("");
            setError("The receipt was verified, but no current owner/device checkpoint was returned. The receipt is hidden; refresh current state before another review.");
          }
        } catch {
          if (generation !== ownerReadGeneration.current) return;
          setOverview(null);
          setSelectedDeviceID("");
          setAssessment(null);
          setOutcome(emptyOutcome);
          setNotice("");
          setError("The receipt was verified, but the previous overview is stale. Current overview refresh is unavailable. Refresh before reviewing another batch.");
        }
      } else {
        const saved = readFamilyDeviceSyncAckIntent(storage);
        const currentIntent = saved.intent && sameIntent(saved.intent, intent) ? saved.intent : intent;
        let nextAssessment = assessment.state === "replay_ready"
          ? lockFamilyDeviceSyncAckReceiptReadback(currentIntent, result.message)
          : await inspectFamilyDeviceSyncAckAfterReload(currentIntent, client);
        if (generation !== ownerReadGeneration.current) return;
        // A refused ACK can leave the selected device revoked. Show sibling
        // summaries only after another exact owner read agrees with the saved
        // batch and the blocked revoked-device checkpoint. This never retries
        // the ACK or treats an uncertain response as a receipt.
        if (nextAssessment.state === "blocked") {
          const current = await loadFamilyDeviceSyncAckRecoveryViewState(client, storage);
          if (generation !== ownerReadGeneration.current) return;
          if (current.intent && sameIntent(current.intent, currentIntent) && current.assessment &&
            currentRevokedRecoveryContext(current.overview, current.intent, current.assessment)) {
            nextAssessment = current.assessment;
            setOverview(current.overview);
          }
        }
        setError(result.message);
        setIntent(currentIntent);
        setAssessment(nextAssessment);
      }
    } catch {
      if (generation !== ownerReadGeneration.current) return;
      setOverview(null);
      setSelectedDeviceID("");
      setAssessment(null);
      setError("Recovery could not be verified. The exact session reference remains available for a later manual refresh.");
    } finally {
      if (generation === ownerReadGeneration.current) setBusy(false);
    }
  }

  function discardBlockedReference() {
    if (!storage || !intent || assessment?.state !== "blocked") return;
    if (!discardFamilyDeviceSyncAckIntent(storage, intent, discardConfirmed)) {
      setError("The exact blocked reference was not discarded. No service request was sent.");
      return;
    }
    ++ownerReadGeneration.current;
    setIntent(null);
    setAssessment(null);
    setConfirmed(false);
    setDiscardConfirmed(false);
    setOutcome(emptyOutcome);
    setOperationReceipt(null);
    setCurrentCheckpoint(null);
    setError("");
    setNotice("Discarded only this tab's exact recovery reference. The service acknowledgement outcome remains unknown; no server state changed.");
  }

  if (!storage) return <section className="family-device-ack-recovery" aria-labelledby="family-device-ack-recovery-title">
    <h2 id="family-device-ack-recovery-title">Recover an uncertain batch acknowledgement</h2>
    <p role="alert">Session storage is unavailable. The prior batch and receipt are hidden. No acknowledgement or retry can be prepared.</p>
    <button className="family-device-ack-recovery__refresh" type="button" onClick={() => void refreshCurrentState()}>Refresh current state</button>
  </section>;

  return <section className="family-device-ack-recovery" aria-labelledby="family-device-ack-recovery-title">
    <header>
      <p className="family-device-ack-recovery__eyebrow">F24 · SYNTHETIC DEVICE SYNC</p>
      <h2 id="family-device-ack-recovery-title">Recover an uncertain batch acknowledgement</h2>
      <p>Session-only recovery for one exact device batch. Reload recovery re-reads the adult, compartment, and device cursor, then uses saved batch and event identities for exact receipt lookup. It never acknowledges automatically.</p>
    </header>
    <div className="family-device-ack-recovery__boundary">
      <strong>Candidate evidence only</strong>
      <span>Device identities, service persistence, and multi-device behavior remain synthetic and unqualified. Saved state is metadata only in this browser tab; no event body or item title is retained here.</span>
    </div>
    {overview && !intent && <div className="family-device-ack-recovery__review">
      <label htmlFor="family-device-ack-recovery-device">Active synthetic device</label>
      <select id="family-device-ack-recovery-device" value={selectedDeviceID} disabled={busy} onChange={(event) => setSelectedDeviceID(event.target.value)}>
        <option value="">Select an active device</option>
        {overview.devices.filter((device) => device.state === "active" && device.adult_id === overview.adult_id && device.compartment_id === overview.compartment_id).map((device) =>
          <option key={device.id} value={device.id}>{device.label} · {device.id} · cursor {device.cursor}</option>)}
      </select>
      <button type="button" disabled={busy || !selectedDeviceID} onClick={() => void reviewSelectedBatch()}>Review exact batch</button>
      {overview.devices.filter((device) => device.state === "revoked" &&
        device.adult_id === overview.adult_id && device.compartment_id === overview.compartment_id).map((device) =>
        <p role="status" key={device.id}>Device <code>{device.id}</code> is revoked. It cannot acknowledge a batch or recover an exact receipt.</p>)}
    </div>}
    {notice && <p className="family-device-ack-recovery__notice" role="status">{notice}</p>}
    {error && <FamilyDeviceSyncAckRecoveryErrorNotice message={error} />}
    {revokedContext && overview && <section aria-label="Current owner state after revoked sync device" role="status">
      <strong>Current owner state after device revocation</strong>
      <p>The saved device cannot pull changes, recover this ACK, or acknowledge another batch. These other records came from a fresh owner overview; no device-held copy was restored or erased.</p>
      <p>Fresh owner revision {overview.revision}, compartment <code>{overview.compartment_id}</code>, revoked device cursor {revokedContext.revoked.cursor}.</p>
      <FamilyDeviceCapabilityState device={revokedContext.revoked} overview={overview} overviewCurrent={true} busy={busy}
        onStateUnverified={(message) => {
          ++ownerReadGeneration.current;
          setOverview(null);
          setSelectedDeviceID("");
          setAssessment(null);
          setConfirmed(false);
          setDiscardConfirmed(false);
          setOutcome(emptyOutcome);
          setOperationReceipt(null);
          setCurrentCheckpoint(null);
          setNotice("");
          setError(`${message} The previous owner, device, and sibling readback is hidden. Refresh current state by GET before relying on it; no acknowledgement was sent.`);
        }} />
      <ul aria-label="Other active synthetic devices">{revokedContext.active.map((device) =>
        <li key={device.id}><code>{device.id}</code> active at cursor {device.cursor}</li>)}</ul>
      <ul aria-label="Other current owner item summaries">{revokedContext.unaffected.map((item) =>
        <li key={item.id}><code>{item.id}</code> v{item.version} · SHA-256 <code>{item.content_sha256}</code></li>)}</ul>
    </section>}
    {assessment && <FamilyDeviceSyncAckRecoveryAssessmentView
      assessment={assessment}
      confirmed={confirmed}
      disabled={busy}
      readOnlyReceiptAvailable={typeof client.readExactReceipt === "function"}
      onConfirm={() => void requestRecovery()}
      onRefresh={() => void refreshCurrentState()}
    />}
    {assessment && intent?.events.filter((event): event is FamilyDeviceSyncAckNormalEventIdentity =>
      !("forgotten_item_id" in event) && event.operation_id !== null &&
      event.device_id === intent.device_id && event.item_version > 1).map((event) =>
      <button type="button" key={event.event_id}
        disabled={busy || assessment.state !== "replay_ready" ||
          typeof client.readExactOperationReceipt !== "function"}
        onClick={() => void checkOperationStatus(event.event_id)}>
        Check exact sync operation {event.operation_id} status
      </button>)}
    {operationReceipt && <div className="family-device-ack-recovery__receipt" role="status">
      <strong>Exact sync operation receipt verified</strong>
      <span>Operation <code>{operationReceipt.receipt.operation_id}</code> · event <code>{operationReceipt.eventID}</code></span>
      <span>Item <code>{operationReceipt.receipt.item_id}</code> v{operationReceipt.receipt.item_version} · cursor {operationReceipt.receipt.cursor}</span>
      <code>{operationReceipt.receipt.content_sha256}</code>
      <p>This item-sync operation receipt does not prove the separate batch acknowledgement succeeded. Request its exact ACK receipt separately.</p>
    </div>}
    {assessment && <label className="family-device-ack-recovery__confirmation">
      <input type="checkbox" checked={confirmed} disabled={busy || assessment.state === "blocked"} onChange={(event) => setConfirmed(event.target.checked)} />
      I reviewed this exact adult, device, cursor range, batch digest, and redacted event identity list.
    </label>}
    {assessment?.state === "blocked" && <FamilyDeviceSyncAckBlockedReferenceView
      confirmed={discardConfirmed}
      disabled={busy}
      onConfirmedChange={setDiscardConfirmed}
      onDiscard={discardBlockedReference}
    />}
    {outcome.receipt && <div className="family-device-ack-recovery__receipt" role="status">
      <strong>{outcome.replayed ? "Recovered exact prior receipt" : "Exact acknowledgement receipt verified"}</strong>
      <span>Device <code>{outcome.receipt.device_id}</code> · cursor {outcome.receipt.after_cursor} → {outcome.receipt.next_cursor}</span>
      <code>{outcome.receipt.batch_sha256}</code>
    </div>}
    {outcome.receipt && currentCheckpoint && <div className="family-device-ack-recovery__receipt" role="status">
      <strong>Current post-receipt owner/device checkpoint</strong>
      <span>Synthetic adult <code>{currentCheckpoint.adultID}</code> · compartment <code>{currentCheckpoint.compartmentID}</code></span>
      <span>Owner revision {currentCheckpoint.revision} · device <code>{currentCheckpoint.deviceID}</code> cursor {currentCheckpoint.cursor}</span>
      <p>A fresh owner overview after the exact ACK receipt GET matched the saved revision and next cursor. This is service readback, not installed device state.</p>
    </div>}
    <button className="family-device-ack-recovery__refresh" type="button" disabled={busy} onClick={() => void refreshCurrentState()}>
      {busy ? "Reading current state…" : "Refresh current state"}
    </button>
    <p className="family-device-ack-recovery__disclosure">A recovered receipt proves only the service response for this synthetic exact batch. It does not prove real devices, durable identity, or cross-device sync qualification.</p>
  </section>;
}
