import { useEffect, useState } from "react";
import {
  FamilySharingError,
  familyDeviceSyncContractVersion,
  loadFamilySharingOverview,
  loadSyntheticFamilyDeviceChanges,
  type FamilyDeviceSyncAckResult,
  type FamilyDeviceSyncBatch,
  type FamilySharingDevice,
  type FamilySharingOverview,
} from "./FamilySharingPanel";
import "./family-device-sync-ack-recovery.css";

const familyAPI = "/api/v1/family-sharing/v1";
const recoveryKey = "bhg.family-device-sync.ack-recovery.v1";
const maximumStoredIntentBytes = 64 * 1024;
const maximumBatchEvents = 128;

export type FamilyDeviceSyncAckEventIdentity = {
  event_id: string;
  adult_id: string;
  device_id: string | null;
  operation_id: string | null;
  cursor: number;
  item_id: string;
  item_version: number;
  content_sha256: string;
};

export type FamilyDeviceSyncAckBatchReview = {
  after_cursor: number;
  next_cursor: number;
  batch_sha256: string;
  events: FamilyDeviceSyncAckEventIdentity[];
};

/** Session-only exact batch reference. It deliberately contains no item title or body. */
export type FamilyDeviceSyncAckIntent = {
  schema_version: 1;
  adult_id: string;
  device_id: string;
  compartment_id: string;
  after_cursor: number;
  next_cursor: number;
  batch_sha256: string;
  events: FamilyDeviceSyncAckEventIdentity[];
};

export type FamilyDeviceSyncAckRecoveryClient = {
  readCurrentOverview: () => Promise<FamilySharingOverview>;
  readChanges: (device: FamilySharingDevice) => Promise<FamilyDeviceSyncBatch>;
  acknowledgeExact: (
    device: FamilySharingDevice,
    intent: FamilyDeviceSyncAckIntent,
  ) => Promise<FamilyDeviceSyncAckResult>;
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
  return keys === "adult_id,content_sha256,cursor,device_id,event_id,item_id,item_version,operation_id" &&
    /^fdevsync_[0-9a-f]{32}$/.test(event.event_id) && event.adult_id === adultID &&
    (event.device_id === null || /^fdevice_[0-9a-f]{32}$/.test(event.device_id)) &&
    (event.operation_id === null || /^fsyncop_[0-9a-f]{32}$/.test(event.operation_id)) &&
    Number.isSafeInteger(event.cursor) && event.cursor === expectedCursor && /^fitem_[0-9a-f]{32}$/.test(event.item_id) &&
    Number.isSafeInteger(event.item_version) && event.item_version > 0 && /^[0-9a-f]{64}$/.test(event.content_sha256);
}

function eventIdentity(event: FamilyDeviceSyncBatch["events"][number]): FamilyDeviceSyncAckEventIdentity {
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
    if (!event || event.adult_id !== device.adult_id || event.item?.compartment_id !== device.compartment_id ||
      !Number.isSafeInteger(event.item.version) || event.item.version < 1 || !/^[0-9a-f]{64}$/.test(event.item.content_sha256) ||
      !validEventIdentity(eventIdentity(event), device.adult_id, candidate.after_cursor + index + 1) || seen.has(event.event_id)) return false;
    seen.add(event.event_id);
  }
  return true;
}

function validIntent(value: unknown): value is FamilyDeviceSyncAckIntent {
  if (!value || typeof value !== "object") return false;
  const intent = value as FamilyDeviceSyncAckIntent;
  const keys = Object.keys(intent).sort().join(",");
  if (keys !== "adult_id,after_cursor,batch_sha256,compartment_id,device_id,events,next_cursor,schema_version" ||
    intent.schema_version !== 1 || typeof intent.adult_id !== "string" || !intent.adult_id.startsWith("adult-synth-") ||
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
      return event.event_id === other.event_id && event.adult_id === other.adult_id && event.device_id === other.device_id &&
        event.operation_id === other.operation_id && event.cursor === other.cursor && event.item_id === other.item_id &&
        event.item_version === other.item_version && event.content_sha256 === other.content_sha256;
    });
}

function makeIntent(device: FamilySharingDevice, batch: FamilyDeviceSyncBatch): FamilyDeviceSyncAckIntent {
  return {
    schema_version: 1,
    adult_id: device.adult_id,
    device_id: device.id,
    compartment_id: device.compartment_id,
    after_cursor: batch.after_cursor,
    next_cursor: batch.next_cursor,
    batch_sha256: batch.batch_sha256,
    events: batch.events.map(eventIdentity),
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
  const intent = makeIntent(device, batch);
  storeFamilyDeviceSyncAckIntent(storage, intent);
  return intent;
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

export async function inspectFamilyDeviceSyncAckAfterReload(
  intent: FamilyDeviceSyncAckIntent,
  client: FamilyDeviceSyncAckRecoveryClient,
): Promise<FamilyDeviceSyncAckRecoveryAssessment> {
  if (!validIntent(intent)) throw new FamilySharingError(400, "The saved acknowledgement reference is malformed.");
  let overview: FamilySharingOverview;
  try {
    overview = await client.readCurrentOverview();
  } catch {
    return blockedAssessment(intent, "The current adult/device overview is unavailable. No acknowledgement was sent.");
  }
  if (!validOverview(overview) || overview.adult_id !== intent.adult_id || overview.compartment_id !== intent.compartment_id) {
    return blockedAssessment(intent, "The current adult or private compartment differs from the saved batch. No acknowledgement was sent.");
  }
  const device = overview.devices.find((candidate) => candidate.id === intent.device_id && candidate.adult_id === intent.adult_id);
  if (!device || device.compartment_id !== intent.compartment_id || device.state !== "active") {
    const sameCompartmentDevice = device?.compartment_id === intent.compartment_id;
    return blockedAssessment(intent, "The exact device is missing, revoked, or outside this adult's compartment. No acknowledgement was sent.", {
      revision: overview.revision,
      cursor: sameCompartmentDevice ? device?.cursor ?? null : null,
    });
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

function validAckResult(
  result: unknown,
  device: FamilySharingDevice,
  intent: FamilyDeviceSyncAckIntent,
  requireReplay: boolean,
): result is FamilyDeviceSyncAckResult {
  if (!result || typeof result !== "object") return false;
  const response = result as FamilyDeviceSyncAckResult;
  const receipt = response.receipt;
  return response.contract_version === familyDeviceSyncContractVersion && validDevice(response.device) &&
    response.device.id === intent.device_id && response.device.adult_id === intent.adult_id &&
    response.device.compartment_id === intent.compartment_id && response.device.state === "active" &&
    response.device.cursor === intent.next_cursor && typeof response.replayed === "boolean" &&
    (!requireReplay || response.replayed) && receipt?.adult_id === intent.adult_id && receipt.device_id === intent.device_id &&
    receipt.compartment_id === intent.compartment_id && receipt.after_cursor === intent.after_cursor &&
    receipt.next_cursor === intent.next_cursor && receipt.batch_sha256 === intent.batch_sha256 &&
    receipt.no_op === (intent.events.length === 0) && Number.isFinite(Date.parse(receipt.acknowledged_at)) &&
    device.adult_id === intent.adult_id && device.compartment_id === intent.compartment_id;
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
  const fresh = await inspectFamilyDeviceSyncAckAfterReload(intent, client);
  if (!sameAssessment(priorAssessment, fresh)) {
    return { ...emptyOutcome, message: "The overview or exact batch changed after review. Refresh and review again; no acknowledgement was sent." };
  }
  let device: FamilySharingDevice | undefined;
  try {
    const overview = await client.readCurrentOverview();
    if (!validOverview(overview) || overview.adult_id !== intent.adult_id || overview.compartment_id !== intent.compartment_id ||
      overview.revision !== fresh.current_revision) {
      return { ...emptyOutcome, message: "The current adult/compartment changed before acknowledgement. No request was sent." };
    }
    device = overview.devices.find((candidate) => candidate.id === intent.device_id && candidate.adult_id === intent.adult_id);
  } catch {
    return { ...emptyOutcome, message: "The current device state is unavailable. No acknowledgement was sent." };
  }
  const cursorIsInExactRange = device?.cursor === intent.after_cursor || device?.cursor === intent.next_cursor;
  if (!device || device.state !== "active" || device.compartment_id !== intent.compartment_id || !cursorIsInExactRange) {
    return { ...emptyOutcome, message: "The exact device is revoked or its cursor changed. No acknowledgement was sent." };
  }
  let result: FamilyDeviceSyncAckResult;
  try {
    result = await client.acknowledgeExact(device, intent);
  } catch {
    return { ...emptyOutcome, message: "The acknowledgement result is uncertain. The exact redacted reference remains in this tab for manual recovery." };
  }
  if (!validAckResult(result, device, intent, priorAssessment.state === "replay_ready")) {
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

type SyncAckFetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export function createFamilyDeviceSyncAckRecoveryClient(fetcher: SyncAckFetch = fetch): FamilyDeviceSyncAckRecoveryClient {
  return {
    readCurrentOverview: () => loadFamilySharingOverview(fetcher),
    readChanges: (device) => loadSyntheticFamilyDeviceChanges(device, fetcher),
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
  onConfirm,
  onRefresh,
}: {
  assessment: FamilyDeviceSyncAckRecoveryAssessment;
  confirmed: boolean;
  disabled: boolean;
  onConfirm: () => void;
  onRefresh: () => void;
}) {
  const intent = assessment.intent;
  const batchComparison = assessment.batch_matches === true
    ? "Exact saved batch matched"
    : assessment.batch_matches === false
      ? (assessment.state === "replay_ready" ? "Saved no-op receipt only; current batch differs" : "Current batch differs from saved batch")
      : assessment.state === "replay_ready"
        ? (intent.after_cursor === intent.next_cursor ? "No-op batch not re-read; receipt lookup only" : "Cursor reached the saved next checkpoint; receipt readback only")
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
        <code>{event.event_id}</code> · operation <code>{event.operation_id ?? "not recorded"}</code> · cursor {event.cursor} · item <code>{event.item_id}</code> v{event.item_version} · SHA-256 <code>{event.content_sha256}</code>
      </li>)}
    </ol>}
    {assessment.current_batch && assessment.batch_matches !== true && assessment.current_batch.events.length > 0 && <details className="family-device-ack-recovery__current-events">
      <summary>Current redacted event identities ({assessment.current_batch.events.length})</summary>
      <ol aria-label="Current redacted event identities">
        {assessment.current_batch.events.map((event) => <li key={event.event_id}>
          <code>{event.event_id}</code> · operation <code>{event.operation_id ?? "not recorded"}</code> · cursor {event.cursor} · item <code>{event.item_id}</code> v{event.item_version} · SHA-256 <code>{event.content_sha256}</code>
        </li>)}
      </ol>
    </details>}
    <div className="family-device-ack-recovery__actions">
      <button type="button" disabled={disabled || assessment.state === "blocked" || !confirmed} onClick={onConfirm}>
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

  async function refreshCurrentState() {
    if (!storage) {
      setError("Session storage is unavailable. No acknowledgement or retry can be prepared.");
      setAssessment(null);
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    setConfirmed(false);
    setDiscardConfirmed(false);
    try {
      const stored = readFamilyDeviceSyncAckIntent(storage);
      if (stored.malformed) {
        setIntent(null);
        setAssessment(null);
        setError("The saved batch reference is malformed or unavailable. No action was sent.");
        return;
      }
      const current = await client.readCurrentOverview();
      if (!validOverview(current)) throw new FamilySharingError(502, "The current adult/device overview is malformed.");
      setOverview(current);
      setSelectedDeviceID((current.devices.find((device) => device.state === "active")?.id) ?? "");
      if (stored.intent) {
        setIntent(stored.intent);
        const reviewed = await inspectFamilyDeviceSyncAckAfterReload(stored.intent, client);
        setAssessment(reviewed);
        setNotice("A saved exact batch reference was found. Current state was read; no acknowledgement was sent.");
      } else {
        setIntent(null);
        setAssessment(null);
        setNotice("Current synthetic device state is loaded. Review a batch to create a redacted session recovery reference.");
      }
    } catch {
      setError("The current family/device overview could not be read. No acknowledgement was sent.");
    } finally {
      setBusy(false);
    }
  }

  useEffect(() => { void refreshCurrentState(); }, []);

  async function reviewSelectedBatch() {
    if (!storage || !selectedDeviceID) return;
    setBusy(true);
    setError("");
    setNotice("");
    setOutcome(emptyOutcome);
    setConfirmed(false);
    setDiscardConfirmed(false);
    try {
      const prepared = await prepareFamilyDeviceSyncAckIntent(selectedDeviceID, client, storage);
      setIntent(prepared.intent);
      setAssessment(prepared.assessment);
      setNotice("Exact batch reference saved in this tab before any acknowledgement request.");
    } catch (cause) {
      setError(cause instanceof FamilySharingError ? cause.message : "The exact batch could not be reviewed. No acknowledgement was sent.");
    } finally {
      setBusy(false);
    }
  }

  async function requestRecovery() {
    if (!intent || !assessment || !storage) return;
    setBusy(true);
    setError("");
    setConfirmed(false);
    setDiscardConfirmed(false);
    try {
      const result = await confirmFamilyDeviceSyncAckRecovery(intent, assessment, confirmed, client, storage);
      setOutcome(result);
      if (result.state === "receipt_recovered") {
        setIntent(null);
        setAssessment(null);
        setNotice(result.message);
        try {
          const current = await client.readCurrentOverview();
          if (!validOverview(current)) throw new Error("malformed overview");
          setOverview(current);
        } catch {
          setError("The receipt was verified, but current overview refresh is unavailable.");
        }
      } else {
        setError(result.message);
        setAssessment(await inspectFamilyDeviceSyncAckAfterReload(intent, client));
      }
    } catch {
      setError("Recovery could not be verified. The exact session reference remains available for a later manual refresh.");
    } finally {
      setBusy(false);
    }
  }

  function discardBlockedReference() {
    if (!storage || !intent || assessment?.state !== "blocked") return;
    if (!discardFamilyDeviceSyncAckIntent(storage, intent, discardConfirmed)) {
      setError("The exact blocked reference was not discarded. No service request was sent.");
      return;
    }
    setIntent(null);
    setAssessment(null);
    setConfirmed(false);
    setDiscardConfirmed(false);
    setOutcome(emptyOutcome);
    setError("");
    setNotice("Discarded only this tab's exact recovery reference. The service acknowledgement outcome remains unknown; no server state changed.");
  }

  return <section className="family-device-ack-recovery" aria-labelledby="family-device-ack-recovery-title">
    <header>
      <p className="family-device-ack-recovery__eyebrow">F24 · SYNTHETIC DEVICE SYNC</p>
      <h2 id="family-device-ack-recovery-title">Recover an uncertain batch acknowledgement</h2>
      <p>Session-only recovery for one exact device batch. Reload recovery re-reads the adult, compartment, device cursor, batch digest, and event identities. It never acknowledges automatically.</p>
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
    </div>}
    {notice && <p className="family-device-ack-recovery__notice" role="status">{notice}</p>}
    {error && <p className="family-device-ack-recovery__error" role="alert">{error}</p>}
    {assessment && <FamilyDeviceSyncAckRecoveryAssessmentView
      assessment={assessment}
      confirmed={confirmed}
      disabled={busy}
      onConfirm={() => void requestRecovery()}
      onRefresh={() => void refreshCurrentState()}
    />}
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
    <button className="family-device-ack-recovery__refresh" type="button" disabled={busy} onClick={() => void refreshCurrentState()}>
      {busy ? "Reading current state…" : "Refresh current state"}
    </button>
    <p className="family-device-ack-recovery__disclosure">A recovered receipt proves only the service response for this synthetic exact batch. It does not prove real devices, durable identity, or cross-device sync qualification.</p>
  </section>;
}
