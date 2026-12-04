import { lazy, Suspense, useEffect, useRef, useState } from "react";
import type { FamilyDeviceSyncReloadRecoveryAssessment } from "./CoordinatedFamilyRestorePreview";
import { FamilyFormerRecipientDenialPanel } from "./FamilyFormerRecipientDenialPanel";
import "./family-sharing-panel.css";

const familyAPI = "/api/v1/family-sharing/v1";
const FamilySharingCopyDispositionRehearsal = lazy(() =>
  import("./FamilySharingCopyDispositionRehearsal").then((module) => ({ default: module.FamilySharingCopyDispositionRehearsal })),
);
const FamilyShareExactItemReviewPreview = lazy(() =>
  import("./FamilyShareExactItemReviewPreview").then((module) => ({ default: module.FamilyShareExactItemReviewPreview })),
);
const FamilySourceForgetPanel = lazy(() =>
  import("./FamilySourceForgetPanel").then((module) => ({ default: module.FamilySourceForgetPanel })),
);
const FamilyItemForgetPanel = lazy(() =>
  import("./FamilyItemForgetPanel").then((module) => ({ default: module.FamilyItemForgetPanel })),
);
const FamilyDeviceSyncReloadRecoveryPanel = lazy(() =>
  import("./CoordinatedFamilyRestorePreview").then((module) => ({ default: module.FamilyDeviceSyncReloadRecoveryPreview })),
);
const FamilyDeviceSyncAckReloadRecoveryPanel = lazy(() =>
  import("./FamilyDeviceSyncAckReloadRecovery").then((module) => ({ default: module.FamilyDeviceSyncAckReloadRecovery })),
);
const FamilyDeviceApprovalPanel = lazy(() =>
  import("./FamilyDeviceApprovalPanel").then((module) => ({ default: module.FamilyDeviceApprovalPanel })),
);
export const familySharingContractVersion = "bhg.family-sharing.v1";
export const familySharingItemReadScope = "passport.item.read";
export const familyDeviceSyncContractVersion = "bhg.family-device-sync.v2";

export type FamilySharingItemSummary = {
  id: string;
  compartment_id: string;
  title: string;
  content_sha256: string;
  version: number;
  created_at: string;
};

export type FamilySharingItem = FamilySharingItemSummary & {
  body: string;
  updated_at: string;
  source_id?: string;
  source_ref?: string;
  source_sha256?: string;
  citation_start_byte?: number;
  citation_end_byte?: number;
  citation_quote_sha256?: string;
  citation_sha256?: string;
};

export type FamilySharingDevice = {
  id: string;
  adult_id: string;
  compartment_id: string;
  label: string;
  state: "active" | "revoked";
  cursor: number;
  created_at: string;
  revoked_at?: string;
};

export type FamilyDeviceSyncEvent = {
  event_id: string;
  adult_id: string;
  device_id?: string;
  operation_id?: string;
  cursor: number;
  item: FamilySharingItem;
  forgotten_item_id?: string;
  occurred_at: string;
};

export type FamilyDeviceSyncBatch = {
  contract_version: string;
  device: FamilySharingDevice;
  after_cursor: number;
  next_cursor: number;
  batch_sha256: string;
  events: FamilyDeviceSyncEvent[];
};

export type FamilyDeviceSyncAckReceipt = {
  adult_id: string;
  device_id: string;
  compartment_id: string;
  after_cursor: number;
  next_cursor: number;
  batch_sha256: string;
  acknowledged_at: string;
  no_op: boolean;
};

export type FamilyDeviceSyncAckResult = {
  contract_version: string;
  device: FamilySharingDevice;
  receipt: FamilyDeviceSyncAckReceipt;
  replayed: boolean;
};

export type FamilyDeviceSyncResult = {
  contract_version: string;
  item: FamilySharingItem;
  cursor: number;
  replayed: boolean;
};

export type FamilyDeviceSyncOperationReceipt = {
  contract_version: string;
  operation_id: string;
  device_id: string;
  item_id: string;
  base_version: number;
  item_version: number;
  cursor: number;
  content_sha256: string;
  committed_at: string;
};

export type RememberedFamilyDeviceSyncOperation = {
  adultID: string;
  deviceID: string;
  compartmentID: string;
  operationID: string;
  itemID: string;
  baseVersion: number;
  title: string;
  body: string;
  draftAvailable: boolean;
};

export type FamilyDeviceSyncSubmission = {
  operationID: string;
  deviceID: string;
  compartmentID: string;
  itemID: string;
  baseVersion: number;
  title: string;
  body: string;
};

export type FamilyDeviceSyncReplayScope = Pick<FamilyDeviceSyncSubmission, "deviceID" | "compartmentID" | "itemID"> & { adultID?: string };

export type FamilySharingInvitation = {
  id: string;
  sharer_adult_id: string;
  recipient_adult_id: string;
  compartment_id: string;
  item_id: string;
  item_title: string;
  item_version: number;
  item_content_sha256: string;
  scope: string;
  purpose: string;
  state: "pending" | "accepted" | "expired" | "stale" | "declined" | "cancelled";
  created_at: string;
  expires_at: string;
  grant_id?: string;
};

export type FamilySharingGrant = {
  id: string;
  invitation_id: string;
  sharer_adult_id: string;
  recipient_adult_id: string;
  compartment_id: string;
  item_id: string;
  scope: string;
  purpose: string;
  state: "active" | "revoked" | "expired" | "surrendered";
  granted_at: string;
  expires_at: string;
  revoked_at?: string;
  surrendered_at?: string;
};

export type FamilySharingOverview = {
  contract_version: string;
  adult_id: string;
  compartment_id: string;
  retention: string;
  recovery: string;
  device_pairing: string;
  revision: number;
  sync_cursor: number;
  items: FamilySharingItemSummary[];
  devices: FamilySharingDevice[];
  incoming_invitations: FamilySharingInvitation[];
  outgoing_invitations: FamilySharingInvitation[];
  incoming_grants: FamilySharingGrant[];
  outgoing_grants: FamilySharingGrant[];
};

export function familyDeviceSyncRecoveryScopeStillMatches(
  reviewed: FamilyDeviceSyncReloadRecoveryAssessment,
  operation: RememberedFamilyDeviceSyncOperation,
  current: FamilySharingOverview,
): boolean {
  if (reviewed.state !== "needs_review" || reviewed.operation_id !== operation.operationID ||
    reviewed.request_dispatched !== false || !reviewed.current_scope_matches || !reviewed.replay_scope_matches ||
    reviewed.blockers.length !== 0 || reviewed.receipt !== null || current.adult_id !== operation.adultID ||
    current.revision !== reviewed.service_revision || current.sync_cursor !== reviewed.sync_cursor) return false;
  const device = current.devices.find((candidate) => candidate.id === operation.deviceID && candidate.adult_id === operation.adultID);
  const item = current.items.find((candidate) => candidate.id === operation.itemID);
  return device?.state === "active" && device.compartment_id === reviewed.device_compartment_id &&
    (!operation.compartmentID || device.compartment_id === operation.compartmentID) && device.cursor === reviewed.device_cursor &&
    item?.compartment_id === reviewed.item_compartment_id && item.compartment_id === device.compartment_id &&
    item.version === reviewed.item_version && item.content_sha256 === reviewed.item_content_sha256;
}

type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

const syncOperationSessionKeyV1 = "bhg.family-device-sync.operation.v1";
const syncOperationSessionKey = "bhg.family-device-sync.operation.v2";
const deviceRevokeSessionKey = "bhg.family-device-revoke.pending.v1";
type FamilySessionStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;

type FamilyDeviceRevokeIntent = {
  adultID: string;
  compartmentID: string;
  deviceID: string;
  ownerRevision: number;
  syncCursor: number;
  deviceCursor: number;
  deviceCreatedAt: string;
};

function validFamilyDeviceRevokeIntent(intent: FamilyDeviceRevokeIntent): boolean {
  return typeof intent.adultID === "string" && intent.adultID.startsWith("adult-synth-") &&
    typeof intent.compartmentID === "string" && /^fcomp_[0-9a-f]{32}$/.test(intent.compartmentID) &&
    typeof intent.deviceID === "string" &&
    /^fdevice_[0-9a-f]{32}$/.test(intent.deviceID) &&
    Number.isSafeInteger(intent.ownerRevision) && intent.ownerRevision >= 0 &&
    Number.isSafeInteger(intent.syncCursor) && intent.syncCursor >= 0 &&
    Number.isSafeInteger(intent.deviceCursor) && intent.deviceCursor >= 0 &&
    typeof intent.deviceCreatedAt === "string" && Number.isFinite(Date.parse(intent.deviceCreatedAt));
}

function readFamilyDeviceRevokeIntent(storage: FamilySessionStorage | undefined): FamilyDeviceRevokeIntent | null {
  try {
    const raw = storage?.getItem(deviceRevokeSessionKey);
    if (!raw) return null;
    const saved = JSON.parse(raw) as Record<string, unknown>;
    const intent: FamilyDeviceRevokeIntent = {
      adultID: saved.adult_id as string, compartmentID: saved.compartment_id as string,
      deviceID: saved.device_id as string, ownerRevision: saved.owner_revision as number,
      syncCursor: saved.sync_cursor as number, deviceCursor: saved.device_cursor as number,
      deviceCreatedAt: saved.device_created_at as string,
    };
    if (saved.version === 1 && validFamilyDeviceRevokeIntent(intent)) return intent;
  } catch { /* Corrupt or inaccessible tab state cannot authorize a retry. */ }
  try { storage?.removeItem(deviceRevokeSessionKey); } catch { /* Browser storage can be unavailable. */ }
  return null;
}

function rememberFamilyDeviceRevokeIntent(storage: FamilySessionStorage | undefined, intent: FamilyDeviceRevokeIntent): boolean {
  if (!storage || !validFamilyDeviceRevokeIntent(intent)) return false;
  try {
    if (storage.getItem(deviceRevokeSessionKey)) return false;
    storage.setItem(deviceRevokeSessionKey, JSON.stringify({
      version: 1, adult_id: intent.adultID, compartment_id: intent.compartmentID,
      device_id: intent.deviceID, owner_revision: intent.ownerRevision,
      sync_cursor: intent.syncCursor, device_cursor: intent.deviceCursor,
      device_created_at: intent.deviceCreatedAt,
    }));
    return true;
  } catch { return false; }
}

function clearFamilyDeviceRevokeIntent(storage: FamilySessionStorage | undefined): void {
  try { storage?.removeItem(deviceRevokeSessionKey); } catch { /* Browser storage can be unavailable. */ }
}

function familyDeviceRevokeReadback(intent: FamilyDeviceRevokeIntent, overview: FamilySharingOverview): "revoked" | "unknown" | "changed" {
  const device = overview.devices.find((candidate) => candidate.id === intent.deviceID);
  if (!device || overview.adult_id !== intent.adultID || overview.compartment_id !== intent.compartmentID ||
    device.adult_id !== intent.adultID || device.compartment_id !== intent.compartmentID ||
    device.created_at !== intent.deviceCreatedAt || device.cursor !== intent.deviceCursor ||
    overview.sync_cursor !== intent.syncCursor || overview.revision < intent.ownerRevision) return "changed";
  if (device.state === "revoked" && overview.revision > intent.ownerRevision &&
    Number.isFinite(Date.parse(device.revoked_at ?? ""))) return "revoked";
  return overview.revision === intent.ownerRevision && device.state === "active" ? "unknown" : "changed";
}

export function rememberFamilyDeviceSyncOperation(
  storage: FamilySessionStorage | undefined,
  operation: Omit<RememberedFamilyDeviceSyncOperation, "draftAvailable">,
): boolean {
  if (!storage || !operation.adultID.startsWith("adult-synth-") || !/^fdevice_[0-9a-f]{32}$/.test(operation.deviceID) ||
    !/^fcomp_[0-9a-f]{32}$/.test(operation.compartmentID) ||
    !/^fsyncop_[0-9a-f]{32}$/.test(operation.operationID) || !/^fitem_[0-9a-f]{32}$/.test(operation.itemID) ||
    !Number.isSafeInteger(operation.baseVersion) || operation.baseVersion < 1 ||
    typeof operation.title !== "string" || operation.title.trim() !== operation.title || !operation.title || operation.title.length > 120 ||
    typeof operation.body !== "string" || operation.body.trim() !== operation.body || !operation.body || operation.body.length > 8000) return false;
  try {
    storage.setItem(syncOperationSessionKey, JSON.stringify({
      version: 2,
      adult_id: operation.adultID,
      device_id: operation.deviceID,
      compartment_id: operation.compartmentID,
      operation_id: operation.operationID,
      item_id: operation.itemID,
      base_version: operation.baseVersion,
      title: operation.title,
      body: operation.body,
    }));
    try { storage.removeItem(syncOperationSessionKeyV1); } catch { /* legacy tab storage is best-effort cleanup */ }
    return true;
  } catch {
    return false;
  }
}

export function clearRememberedFamilyDeviceSyncOperation(storage: FamilySessionStorage | undefined): void {
  try {
    storage?.removeItem(syncOperationSessionKey);
    storage?.removeItem(syncOperationSessionKeyV1);
  } catch { /* browser storage can be unavailable */ }
}

export function readRememberedFamilyDeviceSyncOperation(storage: FamilySessionStorage | undefined, adultID: string): RememberedFamilyDeviceSyncOperation | null {
  if (!storage || !adultID) return null;
  try {
    let raw = storage.getItem(syncOperationSessionKey);
    if (!raw) {
      raw = storage.getItem(syncOperationSessionKeyV1);
    }
    if (!raw) return null;
    const saved = JSON.parse(raw) as {
      version?: unknown; adult_id?: unknown; device_id?: unknown; compartment_id?: unknown;
      operation_id?: unknown; item_id?: unknown; base_version?: unknown; title?: unknown; body?: unknown;
    };
    if ((saved.version !== 1 && saved.version !== 2) || saved.adult_id !== adultID || typeof saved.device_id !== "string" ||
      !/^fdevice_[0-9a-f]{32}$/.test(saved.device_id) || typeof saved.operation_id !== "string" ||
      !/^fsyncop_[0-9a-f]{32}$/.test(saved.operation_id) || typeof saved.item_id !== "string" ||
      !/^fitem_[0-9a-f]{32}$/.test(saved.item_id) || !Number.isSafeInteger(saved.base_version) || Number(saved.base_version) < 1) {
      clearRememberedFamilyDeviceSyncOperation(storage);
      return null;
    }
    if (saved.version === 2 && (typeof saved.compartment_id !== "string" || !/^fcomp_[0-9a-f]{32}$/.test(saved.compartment_id) ||
      typeof saved.title !== "string" || saved.title.trim() !== saved.title || !saved.title || saved.title.length > 120 ||
      typeof saved.body !== "string" || saved.body.trim() !== saved.body || !saved.body || saved.body.length > 8000)) {
      clearRememberedFamilyDeviceSyncOperation(storage);
      return null;
    }
    return {
      adultID,
      deviceID: saved.device_id,
      compartmentID: saved.version === 2 ? String(saved.compartment_id) : "",
      operationID: saved.operation_id,
      itemID: saved.item_id,
      baseVersion: Number(saved.base_version),
      title: saved.version === 2 ? String(saved.title) : "",
      body: saved.version === 2 ? String(saved.body) : "",
      draftAvailable: saved.version === 2,
    };
  } catch {
    clearRememberedFamilyDeviceSyncOperation(storage);
    return null;
  }
}

function browserFamilySessionStorage(): FamilySessionStorage | undefined {
  try {
    return typeof window === "undefined" ? undefined : window.sessionStorage;
  } catch {
    return undefined;
  }
}

export class FamilySharingError extends Error {
  readonly status: number;
  readonly permissionStateUnknown: boolean;

  constructor(status: number, message: string, permissionStateUnknown = false) {
    super(message);
    this.name = "FamilySharingError";
    this.status = status;
    this.permissionStateUnknown = permissionStateUnknown;
  }
}

function safeFamilyError(status: number): string {
  if (status === 401 || status === 403) return "Verify this adult's BHG owner session before continuing.";
  if (status === 404) return "This item, invitation, or device is unavailable to this adult. No other compartment content was returned.";
  if (status === 409) return "The saved state changed. For sharing, reread the exact item. An offline edit was not saved; keep the local draft, review the latest item version, and confirm a new base before retrying.";
  if (status === 410) return "This invitation, grant, or synthetic device is no longer active. Refresh the current state before continuing.";
  if (status === 503) return "The service-owned family store or adult identity boundary is unavailable. BHG did not fall back to process memory.";
  return `BHG could not complete this synthetic family-sharing request (HTTP ${status}).`;
}

function throwForResponse(status: number): FamilySharingError {
  return new FamilySharingError(status, safeFamilyError(status));
}

async function familyRequest<T>(path: string, method: string, payload?: unknown, fetcher: FetchLike = fetch): Promise<T> {
  let response: Response;
  try {
    response = await fetcher(path, {
      method,
      credentials: "same-origin",
      cache: "no-store",
      ...(payload === undefined ? {} : { headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload) }),
    });
  } catch {
    throw new FamilySharingError(0, method === "GET"
      ? "Could not load the current family state. No state-changing request was sent."
      : "Could not confirm the result. This request may have reached BHG; no automatic retry was made.");
  }
  if (!response.ok) throw throwForResponse(response.status);
  try {
    return await response.json() as T;
  } catch {
    throw new FamilySharingError(502, "BHG returned an unreadable family-sharing result. Refresh before continuing.");
  }
}

function hasFamilyContract(value: unknown): value is { contract_version: string } {
  return Boolean(value && typeof value === "object" && (value as Record<string, unknown>).contract_version === familySharingContractVersion);
}

function validOverview(value: unknown): value is FamilySharingOverview {
  if (!hasFamilyContract(value)) return false;
  const overview = value as FamilySharingOverview;
  return typeof overview.adult_id === "string" && overview.adult_id.startsWith("adult-synth-") &&
    typeof overview.compartment_id === "string" && overview.compartment_id.length > 0 &&
    overview.retention === "service_owned_privatepersonal_candidate_unqualified" &&
    overview.recovery === "close_reopen_readback_candidate_platform_unqualified" &&
    Number.isSafeInteger(overview.sync_cursor) && overview.sync_cursor >= 0 &&
    Array.isArray(overview.items) && Array.isArray(overview.devices) && Array.isArray(overview.incoming_invitations) && Array.isArray(overview.outgoing_invitations) &&
    Array.isArray(overview.incoming_grants) && Array.isArray(overview.outgoing_grants);
}

export async function loadFamilySharingOverview(fetcher: FetchLike = fetch): Promise<FamilySharingOverview> {
  const result = await familyRequest<unknown>(`${familyAPI}/me`, "GET", undefined, fetcher);
  if (!validOverview(result)) throw new FamilySharingError(502, "BHG returned an unsupported family-sharing store contract.");
  return result;
}

export async function createSyntheticFamilyItem(
  title: string,
  body: string,
  confirmSyntheticOnly: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilySharingItem> {
  if (!confirmSyntheticOnly) throw new FamilySharingError(400, "Confirm that this test item contains synthetic text only.");
  const response = await familyRequest<{ contract_version: string; item: FamilySharingItem; access: string }>(`${familyAPI}/items`, "POST", {
    contract_version: familySharingContractVersion,
    title: title.trim(),
    body: body.trim(),
    confirm_synthetic_only: true,
  }, fetcher);
  if (response.contract_version !== familySharingContractVersion || response.access !== "owner_compartment" || !response.item?.id ||
    !/^[0-9a-f]{64}$/.test(response.item.content_sha256)) {
    throw new FamilySharingError(502, "BHG did not return the exact synthetic item receipt.");
  }
  return response.item;
}

async function familyItemDigest(title: string, body: string): Promise<string> {
  if (!globalThis.crypto?.subtle || typeof TextEncoder === "undefined") {
    throw new FamilySharingError(0, "This browser cannot verify the exact item digest. No share review was accepted.");
  }
  const bytes = new TextEncoder().encode(`${title}\0${body}`);
  const digest = await globalThis.crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
}

export async function readOwnedFamilyItem(
  summary: FamilySharingItemSummary,
  fetcher: FetchLike = fetch,
): Promise<FamilySharingItem> {
  if (!/^fcomp_[0-9a-f]{32}$/.test(summary.compartment_id) || !/^fitem_[0-9a-f]{32}$/.test(summary.id) ||
    !Number.isSafeInteger(summary.version) || summary.version < 1 || !/^[0-9a-f]{64}$/.test(summary.content_sha256)) {
    throw new FamilySharingError(400, "Select one current item summary before reading its wording.");
  }
  const path = `${familyAPI}/compartments/${encodeURIComponent(summary.compartment_id)}/items/${encodeURIComponent(summary.id)}`;
  const response = await familyRequest<{ contract_version: string; item: FamilySharingItem; access: string }>(path, "GET", undefined, fetcher);
  const item = response.item;
  if (response.contract_version !== familySharingContractVersion || response.access !== "owner_compartment" ||
    item?.id !== summary.id || item.compartment_id !== summary.compartment_id || item.title !== summary.title ||
    item.version !== summary.version || item.content_sha256 !== summary.content_sha256 || typeof item.body !== "string" || !item.body.trim()) {
    throw new FamilySharingError(409, "This item changed after the list loaded. Refresh and review its current version before sharing.");
  }
  if (await familyItemDigest(item.title, item.body) !== item.content_sha256) {
    throw new FamilySharingError(502, "BHG returned wording that does not match the saved item digest. No share review was accepted.");
  }
  return item;
}

export async function readLatestOwnedFamilyItem(
  compartmentID: string,
  itemID: string,
  fetcher: FetchLike = fetch,
): Promise<FamilySharingItem> {
  if (!/^fcomp_[0-9a-f]{32}$/.test(compartmentID) || !/^fitem_[0-9a-f]{32}$/.test(itemID)) {
    throw new FamilySharingError(400, "Select one exact synthetic item in this adult's compartment before reviewing the latest version.");
  }
  const path = `${familyAPI}/compartments/${encodeURIComponent(compartmentID)}/items/${encodeURIComponent(itemID)}`;
  const response = await familyRequest<{ contract_version: string; item: FamilySharingItem; access: string }>(path, "GET", undefined, fetcher);
  const item = response.item;
  if (response.contract_version !== familySharingContractVersion || response.access !== "owner_compartment" ||
    item?.id !== itemID || item.compartment_id !== compartmentID || !Number.isSafeInteger(item.version) || item.version < 1 ||
    typeof item.title !== "string" || !item.title.trim() || typeof item.body !== "string" || !item.body.trim() ||
    !/^[0-9a-f]{64}$/.test(item.content_sha256)) {
    throw new FamilySharingError(502, "BHG did not return the current exact item from this adult's compartment.");
  }
  if (await familyItemDigest(item.title, item.body) !== item.content_sha256) {
    throw new FamilySharingError(502, "The current item's wording does not match its saved digest. BHG did not accept this review.");
  }
  return item;
}

export function isReviewedFamilyItemCurrent(
  reviewed: FamilySharingItem | null,
  summary: FamilySharingItemSummary | undefined,
): boolean {
  return Boolean(reviewed && summary && reviewed.id === summary.id && reviewed.compartment_id === summary.compartment_id &&
    reviewed.title === summary.title && reviewed.version === summary.version && reviewed.content_sha256 === summary.content_sha256 &&
    Number.isSafeInteger(reviewed.version) && reviewed.version > 0 && /^[0-9a-f]{64}$/.test(reviewed.content_sha256) &&
    typeof reviewed.body === "string" && Boolean(reviewed.body.trim()));
}

export type FamilyDeviceSyncConflict = {
  adultID: string;
  compartmentID: string;
  deviceID: string;
  itemID: string;
  attemptedBaseVersion: number;
  serviceRevision: number;
  syncCursor: number;
  deviceCursor: number;
};

export type FamilyDeviceSyncConflictCheckpoint = {
  adultID: string;
  compartmentID: string;
  deviceID: string;
  itemID: string;
  serviceRevision: number;
  syncCursor: number;
  deviceCursor: number;
  itemVersion: number;
  itemDigest: string;
};

export function familyDeviceSyncConflictCheckpointMatches(
  checkpoint: FamilyDeviceSyncConflictCheckpoint,
  overview: FamilySharingOverview,
): boolean {
  const device = overview.devices.find((candidate) => candidate.id === checkpoint.deviceID);
  const item = overview.items.find((candidate) => candidate.id === checkpoint.itemID);
  return overview.adult_id === checkpoint.adultID && overview.compartment_id === checkpoint.compartmentID &&
    overview.revision === checkpoint.serviceRevision && overview.sync_cursor === checkpoint.syncCursor &&
    device?.adult_id === checkpoint.adultID && device.compartment_id === checkpoint.compartmentID &&
    device.state === "active" && device.cursor === checkpoint.deviceCursor &&
    item?.compartment_id === checkpoint.compartmentID && item.version === checkpoint.itemVersion &&
    item.content_sha256 === checkpoint.itemDigest;
}

/** Brackets the exact item GET with owner/device state reads before accepting a new base. */
export async function reviewFamilyDeviceSyncConflict(
  conflict: FamilyDeviceSyncConflict,
  fetcher: FetchLike = fetch,
): Promise<{ item: FamilySharingItem; checkpoint: FamilyDeviceSyncConflictCheckpoint; overview: FamilySharingOverview }> {
  const before = await loadFamilySharingOverview(fetcher);
  const device = before.devices.find((candidate) => candidate.id === conflict.deviceID);
  const summary = before.items.find((candidate) => candidate.id === conflict.itemID);
  if (before.adult_id !== conflict.adultID || before.compartment_id !== conflict.compartmentID ||
    device?.adult_id !== conflict.adultID || device.compartment_id !== conflict.compartmentID ||
    device.state !== "active" || !summary || summary.compartment_id !== conflict.compartmentID) {
    throw new FamilySharingError(409, "The current adult, device, compartment, or item no longer matches this offline edit. No sync was sent.");
  }
  const checkpoint: FamilyDeviceSyncConflictCheckpoint = {
    adultID: before.adult_id, compartmentID: before.compartment_id, deviceID: device.id,
    itemID: summary.id, serviceRevision: before.revision, syncCursor: before.sync_cursor,
    deviceCursor: device.cursor, itemVersion: summary.version, itemDigest: summary.content_sha256,
  };
  const item = await readLatestOwnedFamilyItem(conflict.compartmentID, conflict.itemID, fetcher);
  const after = await loadFamilySharingOverview(fetcher);
  if (!isReviewedFamilyItemCurrent(item, summary) || !familyDeviceSyncConflictCheckpointMatches(checkpoint, after)) {
    throw new FamilySharingError(409, "The owner item or device checkpoint changed during review. Reload current state and compare again; no sync was sent.");
  }
  return { item, checkpoint, overview: after };
}

export function familyDeviceSyncReplayMatchesScope(
  operation: FamilyDeviceSyncReplayScope,
  currentAdultID: string,
  device: FamilySharingDevice | undefined,
  item: FamilySharingItemSummary | undefined,
): boolean {
  return Boolean(device && item && currentAdultID &&
    (!operation.adultID || operation.adultID === currentAdultID) &&
    device.adult_id === currentAdultID && device.id === operation.deviceID && device.state === "active" &&
    device.compartment_id === operation.compartmentID && item.id === operation.itemID &&
    item.compartment_id === operation.compartmentID);
}

export function shouldReplayFamilyDeviceSyncOperation(
  receipt: FamilyDeviceSyncOperationReceipt | null,
  operation: FamilyDeviceSyncReplayScope,
  currentAdultID: string,
  device: FamilySharingDevice | undefined,
  item: FamilySharingItemSummary | undefined,
  confirmed: boolean,
): boolean {
  return receipt === null && confirmed && familyDeviceSyncReplayMatchesScope(operation, currentAdultID, device, item);
}

function validFamilyDevice(value: unknown): value is FamilySharingDevice {
  if (!value || typeof value !== "object") return false;
  const device = value as FamilySharingDevice;
  return typeof device.id === "string" && device.id.startsWith("fdevice_") &&
    typeof device.adult_id === "string" && device.adult_id.startsWith("adult-synth-") &&
    typeof device.compartment_id === "string" && typeof device.label === "string" && device.label.toLowerCase().startsWith("synthetic ") &&
    (device.state === "active" || device.state === "revoked") && Number.isSafeInteger(device.cursor) && device.cursor >= 0;
}

export async function registerSyntheticFamilyDevice(
  label: string,
  confirmSyntheticOnly: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilySharingDevice> {
  const normalizedLabel = label.trim();
  if (!confirmSyntheticOnly || !normalizedLabel.toLowerCase().startsWith("synthetic ")) {
    throw new FamilySharingError(400, "Use a synthetic label and confirm that this is only a test device record.");
  }
  const response = await familyRequest<{ contract_version: string; device: FamilySharingDevice }>(`${familyAPI}/devices`, "POST", {
    contract_version: familyDeviceSyncContractVersion,
    label: normalizedLabel,
    confirm_synthetic_only: true,
  }, fetcher);
  if (response.contract_version !== familyDeviceSyncContractVersion || !validFamilyDevice(response.device) || response.device.state !== "active" ||
    response.device.label !== normalizedLabel) {
    throw new FamilySharingError(502, "BHG did not return the exact active synthetic device record you requested.");
  }
  return response.device;
}

export async function pushSyntheticFamilyItemVersion(
  device: FamilySharingDevice,
  operationID: string,
  itemID: string,
  baseVersion: number,
  title: string,
  body: string,
  confirmSyntheticOnly: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilyDeviceSyncResult> {
  if (!validFamilyDevice(device) || device.state !== "active" || !/^fsyncop_[0-9a-f]{32}$/.test(operationID) ||
    !/^fitem_[0-9a-f]{32}$/.test(itemID) || !Number.isSafeInteger(baseVersion) || baseVersion < 1 || !confirmSyntheticOnly || !title.trim() || !body.trim()) {
    throw new FamilySharingError(400, "Select one active synthetic device and item, set its reviewed base version, and confirm synthetic text.");
  }
  const response = await familyRequest<FamilyDeviceSyncResult>(`${familyAPI}/devices/${encodeURIComponent(device.id)}/sync`, "POST", {
    contract_version: familyDeviceSyncContractVersion,
    operation_id: operationID,
    item_id: itemID,
    base_version: baseVersion,
    title: title.trim(),
    body: body.trim(),
    confirm_synthetic_only: true,
  }, fetcher);
  if (response.contract_version !== familyDeviceSyncContractVersion || !response.item || response.item.id !== itemID ||
    response.item.compartment_id !== device.compartment_id || response.item.version !== baseVersion + 1 ||
    !Number.isSafeInteger(response.cursor) || response.cursor <= 0 || typeof response.replayed !== "boolean" ||
    !/^[0-9a-f]{64}$/.test(response.item.content_sha256)) {
    throw new FamilySharingError(502, "BHG did not return the exact item version and cursor you reviewed.");
  }
  return response;
}

export async function readSyntheticFamilyDeviceSyncReceipt(
  device: FamilySharingDevice,
  operationID: string,
  itemID: string,
  baseVersion: number,
  fetcher: FetchLike = fetch,
): Promise<FamilyDeviceSyncOperationReceipt> {
  if (!validFamilyDevice(device) || !/^fsyncop_[0-9a-f]{32}$/.test(operationID) || !/^fitem_[0-9a-f]{32}$/.test(itemID) ||
    !Number.isSafeInteger(baseVersion) || baseVersion < 1) {
    throw new FamilySharingError(400, "Select the exact adult, device, item, base version, and operation before checking sync status.");
  }
  const path = `${familyAPI}/devices/${encodeURIComponent(device.id)}/operations/${encodeURIComponent(operationID)}`;
  const response = await familyRequest<{ contract_version: string; receipt: FamilyDeviceSyncOperationReceipt }>(path, "GET", undefined, fetcher);
  const receipt = response.receipt;
  if (response.contract_version !== familyDeviceSyncContractVersion || receipt?.contract_version !== familyDeviceSyncContractVersion ||
    receipt.operation_id !== operationID || receipt.device_id !== device.id || receipt.item_id !== itemID ||
    receipt.base_version !== baseVersion || receipt.item_version !== baseVersion + 1 || !Number.isSafeInteger(receipt.cursor) || receipt.cursor < 1 ||
    !/^[0-9a-f]{64}$/.test(receipt.content_sha256) || !Number.isFinite(Date.parse(receipt.committed_at))) {
    throw new FamilySharingError(502, "BHG returned a sync receipt outside the exact operation, item, version, or device.");
  }
  return receipt;
}

const zeroFamilyDeviceItemKeys = "body,compartment_id,content_sha256,created_at,id,title,updated_at,version";
const tombstoneFamilyDeviceEventKeys = "adult_id,cursor,event_id,forgotten_item_id,item,occurred_at";

function exactKeys(value: unknown, expected: string): boolean {
  return value !== null && typeof value === "object" && !Array.isArray(value) &&
    Object.keys(value).sort().join(",") === expected;
}

export function isExactFamilyDeviceForgetEvent(event: FamilyDeviceSyncEvent): boolean {
  if (!exactKeys(event, tombstoneFamilyDeviceEventKeys) ||
    !/^fitem_[0-9a-f]{32}$/.test(event.forgotten_item_id ?? "") ||
    !exactKeys(event.item, zeroFamilyDeviceItemKeys)) return false;
  const item = event.item;
  return item.id === "" && item.compartment_id === "" && item.title === "" && item.body === "" &&
    item.content_sha256 === "" && item.version === 0 &&
    item.created_at === "0001-01-01T00:00:00Z" && item.updated_at === "0001-01-01T00:00:00Z" &&
    event.cursor > 0 && Number.isSafeInteger(event.cursor) &&
    /^fdevsync_[0-9a-f]{32}$/.test(event.event_id) &&
    Number.isFinite(Date.parse(event.occurred_at)) && event.occurred_at !== "0001-01-01T00:00:00Z";
}

function validFamilyDeviceNormalEvent(event: FamilyDeviceSyncEvent, device: FamilySharingDevice): boolean {
  const keys = Object.keys(event).sort().join(",");
  const expected = ["adult_id", "cursor", "event_id", "item", "occurred_at"];
  if (event.device_id !== undefined) expected.push("device_id");
  if (event.operation_id !== undefined) expected.push("operation_id");
  if (keys !== expected.sort().join(",")) return false;
  return /^fitem_[0-9a-f]{32}$/.test(event.item?.id ?? "") &&
    event.item.compartment_id === device.compartment_id &&
    Number.isSafeInteger(event.item.version) && event.item.version > 0 &&
    /^[0-9a-f]{64}$/.test(event.item.content_sha256) &&
    typeof event.item.title === "string" && typeof event.item.body === "string" &&
    Number.isFinite(Date.parse(event.item.created_at)) && Number.isFinite(Date.parse(event.item.updated_at)) &&
    event.occurred_at === event.item.updated_at &&
    (event.device_id === undefined || /^fdevice_[0-9a-f]{32}$/.test(event.device_id)) &&
    (event.operation_id === undefined || /^fsyncop_[0-9a-f]{32}$/.test(event.operation_id)) &&
    Boolean(event.device_id) === Boolean(event.operation_id);
}

function validFamilyDeviceBatchEvents(batch: FamilyDeviceSyncBatch, device: FamilySharingDevice): boolean {
  if (batch.next_cursor - batch.after_cursor !== batch.events.length || batch.events.length > 128) return false;
  const seenEventIDs = new Set<string>();
  for (let index = 0; index < batch.events.length; index += 1) {
    const event = batch.events[index];
    if (!event || !/^fdevsync_[0-9a-f]{32}$/.test(event.event_id) || seenEventIDs.has(event.event_id) ||
      event.adult_id !== device.adult_id || event.cursor !== batch.after_cursor + index + 1 ||
      event.cursor > batch.next_cursor ||
      (Object.hasOwn(event, "forgotten_item_id") ? !isExactFamilyDeviceForgetEvent(event) : !validFamilyDeviceNormalEvent(event, device))) return false;
    seenEventIDs.add(event.event_id);
  }
  return true;
}

function eventDigestIdentity(event: FamilyDeviceSyncEvent) {
  const item = event.item as FamilySharingItem & { citation_sha256?: string };
  return {
    event_id: event.event_id,
    adult_id: event.adult_id,
    device_id: event.device_id ?? "",
    operation_id: event.operation_id ?? "",
    cursor: event.cursor,
    item_id: item.id,
    compartment_id: item.compartment_id,
    item_version: item.version,
    content_sha256: item.content_sha256,
    ...(item.citation_sha256 ? { citation_sha256: item.citation_sha256 } : {}),
    ...(event.forgotten_item_id ? { forgotten_item_id: event.forgotten_item_id } : {}),
  };
}

async function sha256Hex(payload: string): Promise<string> {
  const subtle = globalThis.crypto?.subtle;
  if (!subtle) throw new FamilySharingError(503, "Exact synthetic device batch verification is unavailable in this browser.");
  const digest = new Uint8Array(await subtle.digest("SHA-256", new TextEncoder().encode(payload)));
  return Array.from(digest, (byte) => byte.toString(16).padStart(2, "0")).join("");
}

export async function verifyFamilyDeviceTombstoneBatch(batch: FamilyDeviceSyncBatch): Promise<void> {
  if (!batch.events.some((event) => event.forgotten_item_id !== undefined)) return;
  for (const event of batch.events) {
    const expected = "fdevsync_" + (await sha256Hex(JSON.stringify({ adult_id: event.adult_id, cursor: event.cursor }))).slice(0, 32);
    if (event.event_id !== expected) throw new FamilySharingError(502, "The tombstone batch contains an event outside its exact adult and cursor identity.");
  }
  const expected = await sha256Hex(JSON.stringify({
    adult_id: batch.device.adult_id, device_id: batch.device.id, compartment_id: batch.device.compartment_id,
    after_cursor: batch.after_cursor, next_cursor: batch.next_cursor, events: batch.events.map(eventDigestIdentity),
  }));
  if (batch.batch_sha256 !== expected) throw new FamilySharingError(502, "The tombstone batch digest does not match its exact redacted event identities.");
}

/** Applies a reviewed batch to this browser session's synthetic item map only. */
export async function applyFamilyDeviceBatchToSessionItems(
  current: Record<string, FamilySharingItem>, device: FamilySharingDevice, batch: FamilyDeviceSyncBatch,
): Promise<Record<string, FamilySharingItem>> {
  if (!validFamilyDevice(device) || device.state !== "active" || batch.contract_version !== familyDeviceSyncContractVersion ||
    !/^[0-9a-f]{64}$/.test(batch.batch_sha256) || !validFamilyDevice(batch.device) ||
    batch.device.id !== device.id || batch.device.adult_id !== device.adult_id ||
    batch.device.compartment_id !== device.compartment_id || batch.after_cursor !== device.cursor ||
    !validFamilyDeviceBatchEvents(batch, device)) {
    throw new FamilySharingError(502, "This synthetic device batch cannot be applied to the exact browser-session item map.");
  }
  await verifyFamilyDeviceTombstoneBatch(batch);
  const next = { ...current };
  for (const event of batch.events) {
    if (event.forgotten_item_id !== undefined) delete next[event.forgotten_item_id];
    else next[event.item.id] = event.item;
  }
  return next;
}

export async function loadSyntheticFamilyDeviceChanges(
  device: FamilySharingDevice,
  fetcher: FetchLike = fetch,
): Promise<FamilyDeviceSyncBatch> {
  if (!validFamilyDevice(device) || device.state !== "active") throw new FamilySharingError(410, "This synthetic device is no longer active.");
  const response = await familyRequest<FamilyDeviceSyncBatch>(`${familyAPI}/devices/${encodeURIComponent(device.id)}/changes`, "GET", undefined, fetcher);
  if (response.contract_version !== familyDeviceSyncContractVersion || !validFamilyDevice(response.device) || response.device.id !== device.id ||
    response.device.adult_id !== device.adult_id || response.device.compartment_id !== device.compartment_id || response.device.state !== "active" ||
    response.after_cursor !== device.cursor || !Number.isSafeInteger(response.next_cursor) || response.next_cursor < response.after_cursor ||
    !/^[0-9a-f]{64}$/.test(response.batch_sha256) || !Array.isArray(response.events)) {
    throw new FamilySharingError(502, "BHG returned an unsupported or mismatched device-sync batch.");
  }
  if (response.events.some((event) => event?.adult_id !== device.adult_id)) {
    throw new FamilySharingError(502, "BHG returned a device event outside this adult's compartment; do not acknowledge this batch.");
  }
  if (response.next_cursor - response.after_cursor !== response.events.length) {
    throw new FamilySharingError(502, "BHG returned an incomplete sync cursor range; do not acknowledge this batch.");
  }
  if (!validFamilyDeviceBatchEvents(response, device)) throw new FamilySharingError(502, "BHG returned an unsupported device event; do not acknowledge this batch.");
  await verifyFamilyDeviceTombstoneBatch(response);
  return response;
}

export async function acknowledgeSyntheticFamilyDeviceChanges(
  device: FamilySharingDevice,
  batch: FamilyDeviceSyncBatch,
  confirmExactBatch: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilyDeviceSyncAckResult> {
  if (!validFamilyDevice(device) || device.state !== "active" || !confirmExactBatch ||
    batch?.contract_version !== familyDeviceSyncContractVersion || !validFamilyDevice(batch.device) ||
    batch.device.id !== device.id || batch.device.adult_id !== device.adult_id || batch.device.compartment_id !== device.compartment_id ||
    batch.device.state !== "active" || batch.after_cursor !== device.cursor || !Number.isSafeInteger(batch.next_cursor) ||
    batch.next_cursor < batch.after_cursor || !/^[0-9a-f]{64}$/.test(batch.batch_sha256) || !Array.isArray(batch.events)) {
    throw new FamilySharingError(400, "Review the exact synthetic batch digest, cursor range, adult, compartment, and device before acknowledging it.");
  }
  if (!validFamilyDeviceBatchEvents(batch, device)) throw new FamilySharingError(400, "The reviewed synthetic batch contains an unsupported device event.");
  await verifyFamilyDeviceTombstoneBatch(batch);
  const response = await familyRequest<FamilyDeviceSyncAckResult>(
    `${familyAPI}/devices/${encodeURIComponent(device.id)}/ack`, "POST", {
      contract_version: familyDeviceSyncContractVersion,
      after_cursor: batch.after_cursor,
      next_cursor: batch.next_cursor,
      batch_sha256: batch.batch_sha256,
      confirm_exact_batch: true,
    }, fetcher,
  );
  const receipt = response.receipt;
  if (response.contract_version !== familyDeviceSyncContractVersion || !validFamilyDevice(response.device) || response.device.id !== device.id ||
    response.device.adult_id !== device.adult_id || response.device.compartment_id !== device.compartment_id ||
    response.device.cursor !== batch.next_cursor || response.device.state !== "active" || typeof response.replayed !== "boolean" ||
    receipt?.adult_id !== device.adult_id || receipt.device_id !== device.id || receipt.compartment_id !== device.compartment_id ||
    receipt.after_cursor !== batch.after_cursor || receipt.next_cursor !== batch.next_cursor || receipt.batch_sha256 !== batch.batch_sha256 ||
    receipt.no_op !== (batch.events.length === 0) || !Number.isFinite(Date.parse(receipt.acknowledged_at))) {
    throw new FamilySharingError(502, "BHG returned an acknowledgement receipt outside the exact reviewed batch and device scope.");
  }
  return response;
}

/** Sends the ordinary reviewed batch only after retaining its redacted reload-recovery binding. */
export async function acknowledgeReviewedSyntheticFamilyDeviceChanges(
  device: FamilySharingDevice,
  batch: FamilyDeviceSyncBatch,
  confirmExactBatch: boolean,
  fetcher: FetchLike = fetch,
  storage: FamilySessionStorage | undefined = undefined,
): Promise<FamilyDeviceSyncAckResult> {
  if (!confirmExactBatch) {
    throw new FamilySharingError(400, "Review the exact synthetic batch digest, cursor range, adult, compartment, and device before acknowledging it.");
  }
  const recoveryStorage = storage === undefined ? browserFamilySessionStorage() : storage;
  if (!recoveryStorage) {
    throw new FamilySharingError(503, "Session recovery storage is unavailable. No batch acknowledgement was sent.");
  }
  const recovery = await import("./FamilyDeviceSyncAckReloadRecovery");
  const intent = recovery.persistReviewedFamilyDeviceSyncAckBatch(recoveryStorage, device, batch);
  const result = await acknowledgeSyntheticFamilyDeviceChanges(device, batch, confirmExactBatch, fetcher);
  // If clearing fails or another exact intent replaced it, keep the saved
  // reference so the explicit recovery view can verify the same receipt.
  recovery.clearFamilyDeviceSyncAckIntent(recoveryStorage, intent);
  return result;
}

/** Applies one exact reviewed batch to browser-session state before its ack. */
export async function applyReviewedFamilyDeviceBatchAndAcknowledge(
  current: Record<string, FamilySharingItem>,
  device: FamilySharingDevice,
  batch: FamilyDeviceSyncBatch,
  confirmed: boolean,
  onApplied: (items: Record<string, FamilySharingItem>) => void | Promise<void>,
  fetcher: FetchLike = fetch,
  storage: FamilySessionStorage | undefined = undefined,
): Promise<FamilyDeviceSyncAckResult> {
  if (!confirmed) throw new FamilySharingError(400, "Confirm the exact redacted delete and live item events before applying this batch.");
  const applied = await applyFamilyDeviceBatchToSessionItems(current, device, batch);
  await onApplied(applied);
  return acknowledgeReviewedSyntheticFamilyDeviceChanges(device, batch, true, fetcher, storage);
}

export type FamilyDeviceAppliedBatch = {
  adultID: string;
  compartmentID: string;
  deviceID: string;
  afterCursor: number;
  nextCursor: number;
  batchSha256: string;
  eventIDs: string[];
  acknowledgedAt: string;
  replayed: boolean;
};

/** Content-free browser-session receipt for the exact event IDs applied before acknowledgement. */
export function familyDeviceAppliedBatchReceipt(
  device: FamilySharingDevice, batch: FamilyDeviceSyncBatch, result: FamilyDeviceSyncAckResult,
): FamilyDeviceAppliedBatch {
  const receipt = result?.receipt;
  if (!validFamilyDevice(device) || device.state !== "active" ||
    batch?.contract_version !== familyDeviceSyncContractVersion || !validFamilyDevice(batch.device) ||
    batch.device.id !== device.id || batch.device.adult_id !== device.adult_id ||
    batch.device.compartment_id !== device.compartment_id || batch.device.cursor !== device.cursor ||
    batch.after_cursor !== device.cursor ||
    !/^[0-9a-f]{64}$/.test(batch.batch_sha256) || !Array.isArray(batch.events) ||
    !validFamilyDeviceBatchEvents(batch, device) || result?.contract_version !== familyDeviceSyncContractVersion ||
    !validFamilyDevice(result.device) || result.device.id !== device.id ||
    result.device.adult_id !== device.adult_id || result.device.compartment_id !== device.compartment_id ||
    result.device.label !== device.label || result.device.created_at !== device.created_at ||
    result.device.state !== "active" || result.device.cursor !== batch.next_cursor ||
    receipt?.adult_id !== device.adult_id || receipt.device_id !== device.id ||
    receipt.compartment_id !== device.compartment_id || receipt.after_cursor !== batch.after_cursor ||
    receipt.next_cursor !== batch.next_cursor || receipt.batch_sha256 !== batch.batch_sha256 ||
    receipt.no_op !== (batch.events.length === 0) ||
    !Number.isFinite(Date.parse(receipt.acknowledged_at)) || typeof result.replayed !== "boolean") {
    throw new FamilySharingError(502, "The acknowledged device batch did not match the exact applied event IDs and scope.");
  }
  return {
    adultID: device.adult_id, compartmentID: device.compartment_id, deviceID: device.id,
    afterCursor: batch.after_cursor, nextCursor: batch.next_cursor, batchSha256: batch.batch_sha256,
    eventIDs: batch.events.map((event) => event.event_id), acknowledgedAt: receipt.acknowledged_at,
    replayed: result.replayed,
  };
}

export async function revokeSyntheticFamilyDevice(
  device: FamilySharingDevice,
  confirmExactDevice: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilySharingDevice> {
  if (!validFamilyDevice(device) || device.state !== "active" || !confirmExactDevice) {
    throw new FamilySharingError(400, "Review this exact synthetic device and confirm its revocation.");
  }
  const response = await familyRequest<{ contract_version: string; device: FamilySharingDevice }>(
    `${familyAPI}/devices/${encodeURIComponent(device.id)}/revoke`, "POST", {
      contract_version: familyDeviceSyncContractVersion,
      confirm_exact_device: true,
    }, fetcher,
  );
  if (response.contract_version !== familyDeviceSyncContractVersion || !validFamilyDevice(response.device) || response.device.id !== device.id ||
    response.device.adult_id !== device.adult_id || response.device.compartment_id !== device.compartment_id ||
    response.device.label !== device.label || response.device.created_at !== device.created_at ||
    response.device.cursor < device.cursor || response.device.state !== "revoked" ||
    !Number.isFinite(Date.parse(response.device.revoked_at ?? ""))) {
    throw new FamilySharingError(502, "BHG did not return the exact revoked synthetic device record.");
  }
  return response.device;
}

/** Drop only the revoked record's pending batch and synthetic local map; sibling records remain. */
export function clearRevokedFamilyDeviceBrowserSession(
  revoked: FamilySharingDevice,
  pendingBatches: Record<string, FamilyDeviceSyncBatch>,
  localItems: Record<string, Record<string, FamilySharingItem>>,
): { pendingBatches: Record<string, FamilyDeviceSyncBatch>; localItems: Record<string, Record<string, FamilySharingItem>> } {
  if (!validFamilyDevice(revoked) || revoked.state !== "revoked" || !Number.isFinite(Date.parse(revoked.revoked_at ?? ""))) {
    throw new FamilySharingError(400, "An exact revoked synthetic device receipt is required before clearing its browser-session map.");
  }
  const nextBatches = { ...pendingBatches };
  const nextItems = { ...localItems };
  delete nextBatches[revoked.id];
  delete nextItems[revoked.id];
  return { pendingBatches: nextBatches, localItems: nextItems };
}

export type FamilyRevokedDeviceReadDenial = {
  adultID: string;
  compartmentID: string;
  deviceID: string;
  deviceCursor: number;
  reviewedRevision: number;
  checkedRevision: number;
  revokedAt: string;
  httpStatus: 410;
};

/** Bind a revoked record to one synthetic adult and compartment, without treating its label as device identity. */
export function familyRevokedDeviceMatchesOverview(device: FamilySharingDevice, overview: FamilySharingOverview): boolean {
  if (!validFamilyDevice(device) || device.state !== "revoked" || !Number.isFinite(Date.parse(device.revoked_at ?? "")) ||
    overview.device_pairing !== "not_qualified" || device.adult_id !== overview.adult_id ||
    device.compartment_id !== overview.compartment_id) return false;
  const matches = overview.devices.filter((candidate) => candidate.id === device.id);
  if (matches.length !== 1) return false;
  const current = matches[0];
  return validFamilyDevice(current) && current.state === "revoked" && current.adult_id === device.adult_id &&
    current.compartment_id === device.compartment_id && current.label === device.label &&
    current.cursor === device.cursor && current.created_at === device.created_at &&
    current.revoked_at === device.revoked_at;
}

/** Manual GET-only check. A 410 proves current BHG sync refusal, not deletion of copies on another device. */
export async function verifyRevokedFamilyDeviceReadDenied(
  device: FamilySharingDevice,
  reviewed: FamilySharingOverview,
  overviewCurrent: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilyRevokedDeviceReadDenial> {
  if (!overviewCurrent || !familyRevokedDeviceMatchesOverview(device, reviewed)) {
    throw new FamilySharingError(409, "Refresh the exact revoked synthetic device and compartment before checking sync denial. No device read was sent.");
  }
  const fresh = await loadFamilySharingOverview(fetcher);
  if (fresh.revision !== reviewed.revision || fresh.sync_cursor !== reviewed.sync_cursor ||
    !familyRevokedDeviceMatchesOverview(device, fresh)) {
    throw new FamilySharingError(409, "The current synthetic device state no longer matches this revoked record. No device read was sent.");
  }
  let response: Response;
  try {
    response = await fetcher(`${familyAPI}/devices/${encodeURIComponent(device.id)}/changes`, {
      method: "GET", credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" },
    });
  } catch {
    throw new FamilySharingError(0, "The exact revoked-device endpoint could not be checked. Current sync denial is unverified.");
  }
  if (response.status !== 410) {
    try { await response.body?.cancel(); } catch { /* Never inspect or display an unexpected batch body. */ }
    throw new FamilySharingError(response.status, "BHG did not deny this exact revoked-device read with 410. No returned item data was displayed; refresh device state.");
  }
  const afterRead = await loadFamilySharingOverview(fetcher);
  if (afterRead.revision !== fresh.revision || afterRead.sync_cursor !== fresh.sync_cursor ||
    !familyRevokedDeviceMatchesOverview(device, afterRead)) {
    throw new FamilySharingError(409, "The owner or device checkpoint changed during exact sync denial readback. Current 410 denial is unverified; refresh before checking again.");
  }
  return {
    adultID: device.adult_id, compartmentID: device.compartment_id, deviceID: device.id,
    deviceCursor: device.cursor, reviewedRevision: reviewed.revision, checkedRevision: afterRead.revision,
    revokedAt: device.revoked_at!, httpStatus: 410,
  };
}

export async function createExactFamilyInvitation(
  sharerAdultID: string,
  recipientAdultID: string,
  itemSummary: FamilySharingItemSummary,
  reviewedItem: FamilySharingItem | null,
  purpose: string,
  expiresInSeconds: number,
  confirmExactShare: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilySharingInvitation> {
  if (!confirmExactShare) throw new FamilySharingError(400, "Review the recipient, exact item, purpose, scope, and expiry before inviting.");
  if (!isReviewedFamilyItemCurrent(reviewedItem, itemSummary)) {
    throw new FamilySharingError(409, "Read and review the current item wording before creating an invitation.");
  }
  if (!sharerAdultID.startsWith("adult-synth-")) {
    throw new FamilySharingError(409, "Refresh the current synthetic adult overview before creating an invitation.");
  }
  if (recipientAdultID === sharerAdultID) {
    throw new FamilySharingError(400, "Choose a different synthetic adult. An adult cannot invite their own compartment.");
  }
  const itemID = itemSummary.id;
  const expectedItemVersion = itemSummary.version;
  const expectedItemContentSHA256 = itemSummary.content_sha256;
  if (!recipientAdultID.startsWith("adult-synth-") || !itemID || !purpose.trim() ||
    !Number.isSafeInteger(expiresInSeconds) || expiresInSeconds < 60 || expiresInSeconds > 30 * 24 * 60 * 60 ||
    !Number.isSafeInteger(expectedItemVersion) || expectedItemVersion < 1 || !/^[0-9a-f]{64}$/.test(expectedItemContentSHA256)) {
    throw new FamilySharingError(400, "Enter a synthetic adult identity, one item, a purpose, and an expiry of at most 30 days.");
  }
  const response = await familyRequest<{ contract_version: string; invitation: FamilySharingInvitation }>(`${familyAPI}/invitations`, "POST", {
    contract_version: familySharingContractVersion,
    recipient_adult_id: recipientAdultID,
    item_id: itemID,
    expected_item_version: expectedItemVersion,
    expected_item_content_sha256: expectedItemContentSHA256,
    scope: familySharingItemReadScope,
    purpose: purpose.trim(),
    expires_in_seconds: expiresInSeconds,
    confirm_exact_share: true,
  }, fetcher);
  if (response.contract_version !== familySharingContractVersion || response.invitation?.scope !== familySharingItemReadScope ||
    response.invitation.state !== "pending" || response.invitation.recipient_adult_id !== recipientAdultID || response.invitation.item_id !== itemID ||
    response.invitation.compartment_id !== itemSummary.compartment_id || response.invitation.item_title !== itemSummary.title ||
    response.invitation.item_version !== expectedItemVersion || response.invitation.purpose !== purpose.trim() ||
    response.invitation.item_content_sha256 !== expectedItemContentSHA256 ||
    !Number.isFinite(Date.parse(response.invitation.expires_at))) {
    throw new FamilySharingError(502, "BHG did not return the exact pending invitation you reviewed.");
  }
  return response.invitation;
}

export async function acceptExactFamilyInvitation(
  invitation: FamilySharingInvitation,
  confirmExactScope: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilySharingGrant> {
  if (!confirmExactScope) throw new FamilySharingError(400, "Review and confirm the exact item, purpose, scope, and expiry before accepting.");
  if (!invitation.id || invitation.scope !== familySharingItemReadScope || invitation.state !== "pending" ||
    !Number.isSafeInteger(invitation.item_version) || invitation.item_version < 1 || !/^[0-9a-f]{64}$/.test(invitation.item_content_sha256)) {
    throw new FamilySharingError(409, "Only a current pending invitation for one exact item can be accepted.");
  }
  const response = await familyRequest<{ contract_version: string; grant: FamilySharingGrant }>(
    `${familyAPI}/invitations/${encodeURIComponent(invitation.id)}/accept`,
    "POST",
    { contract_version: familySharingContractVersion, confirm_exact_scope: true },
    fetcher,
  );
  if (response.contract_version !== familySharingContractVersion || response.grant?.invitation_id !== invitation.id ||
    response.grant.scope !== familySharingItemReadScope || response.grant.state !== "active" || response.grant.item_id !== invitation.item_id ||
    response.grant.compartment_id !== invitation.compartment_id || response.grant.sharer_adult_id !== invitation.sharer_adult_id ||
    response.grant.recipient_adult_id !== invitation.recipient_adult_id || response.grant.purpose !== invitation.purpose ||
    Date.parse(response.grant.expires_at) !== Date.parse(invitation.expires_at)) {
    throw new FamilySharingError(502, "BHG did not return the exact accepted grant you reviewed.");
  }
  return response.grant;
}

export async function declineExactFamilyInvitation(
  invitation: FamilySharingInvitation,
  confirmExactDecline: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilySharingInvitation> {
  if (!confirmExactDecline) throw new FamilySharingError(400, "Review this exact invitation and confirm that you decline it.");
  if (!invitation.id || invitation.scope !== familySharingItemReadScope || invitation.state !== "pending" ||
    !invitation.recipient_adult_id.startsWith("adult-synth-")) {
    throw new FamilySharingError(409, "Only a current pending invitation addressed to this synthetic adult can be declined.");
  }
  const response = await familyRequest<{ contract_version: string; invitation: FamilySharingInvitation }>(
    `${familyAPI}/invitations/${encodeURIComponent(invitation.id)}/decline`,
    "POST",
    { contract_version: familySharingContractVersion, confirm_exact_decline: true },
    fetcher,
  );
  if (response.contract_version !== familySharingContractVersion || response.invitation?.id !== invitation.id ||
    response.invitation.state !== "declined" || response.invitation.grant_id ||
    response.invitation.recipient_adult_id !== invitation.recipient_adult_id ||
    response.invitation.sharer_adult_id !== invitation.sharer_adult_id || response.invitation.compartment_id !== invitation.compartment_id ||
    response.invitation.item_id !== invitation.item_id || response.invitation.item_version !== invitation.item_version ||
    response.invitation.item_content_sha256 !== invitation.item_content_sha256 ||
    response.invitation.scope !== invitation.scope || response.invitation.purpose !== invitation.purpose ||
    Date.parse(response.invitation.expires_at) !== Date.parse(invitation.expires_at)) {
    throw new FamilySharingError(502, "BHG did not return the exact declined invitation without a grant.");
  }
  return response.invitation;
}

export async function cancelExactFamilyInvitation(
  invitation: FamilySharingInvitation,
  confirmExactCancel: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilySharingInvitation> {
  if (!confirmExactCancel) throw new FamilySharingError(400, "Review this exact pending invitation and confirm its cancellation.");
  if (!invitation.id || invitation.scope !== familySharingItemReadScope || invitation.state !== "pending" ||
    !invitation.sharer_adult_id.startsWith("adult-synth-")) {
    throw new FamilySharingError(409, "Only a current pending invitation from this synthetic adult can be cancelled.");
  }
  const response = await familyRequest<{ contract_version: string; invitation: FamilySharingInvitation }>(
    `${familyAPI}/invitations/${encodeURIComponent(invitation.id)}/cancel`,
    "POST",
    { contract_version: familySharingContractVersion, confirm_exact_cancel: true },
    fetcher,
  );
  if (response.contract_version !== familySharingContractVersion || response.invitation?.id !== invitation.id ||
    response.invitation.state !== "cancelled" || response.invitation.grant_id ||
    response.invitation.recipient_adult_id !== invitation.recipient_adult_id ||
    response.invitation.sharer_adult_id !== invitation.sharer_adult_id || response.invitation.compartment_id !== invitation.compartment_id ||
    response.invitation.item_id !== invitation.item_id || response.invitation.item_version !== invitation.item_version ||
    response.invitation.item_content_sha256 !== invitation.item_content_sha256 ||
    response.invitation.scope !== invitation.scope || response.invitation.purpose !== invitation.purpose ||
    Date.parse(response.invitation.expires_at) !== Date.parse(invitation.expires_at)) {
    throw new FamilySharingError(502, "BHG did not return the exact cancelled invitation without a grant.");
  }
  return response.invitation;
}

export async function readGrantedFamilyItem(grant: FamilySharingGrant, fetcher: FetchLike = fetch): Promise<FamilySharingItem> {
  if (grant.scope !== familySharingItemReadScope || grant.state !== "active" || !grant.compartment_id || !grant.item_id) {
    throw new FamilySharingError(409, "This grant does not authorize a current exact-item read.");
  }
  const path = `${familyAPI}/grants/${encodeURIComponent(grant.id)}/items/${encodeURIComponent(grant.item_id)}`;
  const response = await familyRequest<{ contract_version: string; item: FamilySharingItem; access: string }>(path, "GET", undefined, fetcher);
  if (response.contract_version !== familySharingContractVersion || response.access !== familySharingItemReadScope ||
    response.item?.id !== grant.item_id || response.item.compartment_id !== grant.compartment_id ||
    !Number.isSafeInteger(response.item.version) || response.item.version < 1 ||
    typeof response.item.title !== "string" || !response.item.title.trim() ||
    typeof response.item.body !== "string" || !response.item.body.trim() ||
    !/^[0-9a-f]{64}$/.test(response.item.content_sha256)) {
    throw new FamilySharingError(502, "BHG did not return the exact item authorized by this grant.");
  }
  if (await familyItemDigest(response.item.title, response.item.body) !== response.item.content_sha256) {
    throw new FamilySharingError(502, "The shared wording does not match its saved digest. BHG did not accept this readback.");
  }
  return response.item;
}

/** Refresh recipient permission state after the service denies an exact-item read. */
export async function readGrantedFamilyItemAndRefreshOnDenial(
  grant: FamilySharingGrant,
  fetcher: FetchLike = fetch,
  refreshOverview: () => Promise<boolean> = async () => false,
): Promise<FamilySharingItem> {
  try {
    return await readGrantedFamilyItem(grant, fetcher);
  } catch (cause) {
    if (!(cause instanceof FamilySharingError) || ![401, 403, 404, 409, 410].includes(cause.status)) throw cause;

    let refreshed = false;
    try {
      refreshed = await refreshOverview();
    } catch {
      // Keep the read denied and report that the current permission state is unknown.
    }
    throw new FamilySharingError(cause.status, `${cause.message} ${refreshed
      ? "The permission overview was refreshed; review its current state before trying again."
      : "The current permission state could not be confirmed; refresh before trying again."}`);
  }
}

export function forgetFamilySharedItemView(
  current: Record<string, FamilySharingItem>,
  grantID: string,
): Record<string, FamilySharingItem> {
  const next = { ...current };
  delete next[grantID];
  return next;
}

export async function revokeExactFamilyGrant(
  grant: FamilySharingGrant,
  confirmExactGrant: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilySharingGrant> {
  if (!confirmExactGrant) throw new FamilySharingError(400, "Review this exact recipient, item, purpose, and expiry before revoking.");
  if (!grant.id || grant.state !== "active" || grant.revoked_at || grant.surrendered_at || grant.scope !== familySharingItemReadScope) {
    throw new FamilySharingError(409, "Only an active exact-item grant can be revoked.");
  }
  const response = await familyRequest<{ contract_version: string; grant: FamilySharingGrant }>(
    `${familyAPI}/grants/${encodeURIComponent(grant.id)}/revoke`,
    "POST",
    { contract_version: familySharingContractVersion, confirm_exact_grant: true },
    fetcher,
  );
  if (!response || typeof response !== "object" || !response.grant || typeof response.grant !== "object") {
    throw new FamilySharingError(502, "BHG did not return the exact revoked grant receipt.");
  }
  const revokedAt = Date.parse(response.grant?.revoked_at ?? "");
  const grantedAt = Date.parse(grant.granted_at);
  const expiresAt = Date.parse(grant.expires_at);
  if (response.contract_version !== familySharingContractVersion || response.grant?.id !== grant.id || response.grant.state !== "revoked" ||
    response.grant.invitation_id !== grant.invitation_id || response.grant.sharer_adult_id !== grant.sharer_adult_id ||
    response.grant.recipient_adult_id !== grant.recipient_adult_id || response.grant.compartment_id !== grant.compartment_id ||
    response.grant.item_id !== grant.item_id || response.grant.scope !== grant.scope || response.grant.purpose !== grant.purpose ||
    Date.parse(response.grant.expires_at) !== expiresAt || !response.grant.revoked_at || !Number.isFinite(revokedAt) ||
    !Number.isFinite(grantedAt) || !Number.isFinite(expiresAt) || revokedAt < grantedAt || revokedAt >= expiresAt || response.grant.surrendered_at) {
    throw new FamilySharingError(502, "BHG did not return the exact revoked grant receipt.");
  }
  return response.grant;
}

function familyCurrentRevocationGrant(
  reviewedGrant: FamilySharingGrant,
  reviewedInvitation: FamilySharingInvitation,
  reviewedRevision: number,
  current: FamilySharingOverview,
): FamilySharingGrant | null {
  if (!familyInvitationMatchesGrant(reviewedInvitation, reviewedGrant) || reviewedGrant.state !== "active" ||
    current.adult_id !== reviewedGrant.sharer_adult_id ||
    current.compartment_id !== reviewedGrant.compartment_id || !Number.isSafeInteger(reviewedRevision) ||
    !Number.isSafeInteger(current.revision) || current.revision <= reviewedRevision) return null;

  const currentGrant = current.outgoing_grants.find((candidate) => candidate.id === reviewedGrant.id);
  const currentInvitation = current.outgoing_invitations.find((candidate) => candidate.id === reviewedInvitation.id);
  if (!currentGrant || currentGrant.state !== "revoked" || !currentGrant.revoked_at || currentGrant.surrendered_at ||
    currentGrant.id !== reviewedGrant.id || currentGrant.invitation_id !== reviewedGrant.invitation_id ||
    currentGrant.sharer_adult_id !== reviewedGrant.sharer_adult_id || currentGrant.recipient_adult_id !== reviewedGrant.recipient_adult_id ||
    currentGrant.compartment_id !== reviewedGrant.compartment_id || currentGrant.item_id !== reviewedGrant.item_id ||
    currentGrant.scope !== reviewedGrant.scope || currentGrant.purpose !== reviewedGrant.purpose ||
    currentGrant.granted_at !== reviewedGrant.granted_at || currentGrant.expires_at !== reviewedGrant.expires_at ||
    !currentInvitation || !familyInvitationMatchesGrant(currentInvitation, currentGrant) ||
    currentInvitation.item_title !== reviewedInvitation.item_title || currentInvitation.item_version !== reviewedInvitation.item_version ||
    currentInvitation.item_content_sha256 !== reviewedInvitation.item_content_sha256 || currentInvitation.created_at !== reviewedInvitation.created_at ||
    currentInvitation.expires_at !== reviewedInvitation.expires_at || currentInvitation.scope !== reviewedInvitation.scope ||
    currentInvitation.purpose !== reviewedInvitation.purpose) return null;
  const revokedAt = Date.parse(currentGrant.revoked_at);
  const grantedAt = Date.parse(reviewedGrant.granted_at);
  const expiresAt = Date.parse(reviewedGrant.expires_at);
  if (!Number.isFinite(revokedAt) || !Number.isFinite(grantedAt) || !Number.isFinite(expiresAt) || revokedAt < grantedAt || revokedAt >= expiresAt) return null;
  return currentGrant;
}

export function familyCurrentRevocationStateMatchesReview(
  reviewedGrant: FamilySharingGrant,
  reviewedInvitation: FamilySharingInvitation,
  reviewedRevision: number,
  current: FamilySharingOverview,
): boolean {
  return familyCurrentRevocationGrant(reviewedGrant, reviewedInvitation, reviewedRevision, current) !== null;
}

export function familyRevocationReceiptMatchesOverview(
  reviewedGrant: FamilySharingGrant,
  reviewedInvitation: FamilySharingInvitation,
  receipt: FamilySharingGrant,
  reviewedRevision: number,
  current: FamilySharingOverview,
): boolean {
  const currentGrant = familyCurrentRevocationGrant(reviewedGrant, reviewedInvitation, reviewedRevision, current);
  const revokedAt = Date.parse(receipt.revoked_at ?? "");
  if (!currentGrant || receipt.state !== "revoked" || !receipt.revoked_at || !Number.isFinite(revokedAt) ||
    receipt.id !== reviewedGrant.id || receipt.invitation_id !== reviewedGrant.invitation_id ||
    receipt.sharer_adult_id !== reviewedGrant.sharer_adult_id || receipt.recipient_adult_id !== reviewedGrant.recipient_adult_id ||
    receipt.compartment_id !== reviewedGrant.compartment_id || receipt.item_id !== reviewedGrant.item_id ||
    receipt.scope !== reviewedGrant.scope || receipt.purpose !== reviewedGrant.purpose ||
    receipt.granted_at !== reviewedGrant.granted_at || receipt.expires_at !== reviewedGrant.expires_at || receipt.surrendered_at) return false;
  return currentGrant.revoked_at === receipt.revoked_at;
}

export type FamilyGrantRevocationResolution =
  | { state: "receipt_verified"; receipt: FamilySharingGrant; overview: FamilySharingOverview }
  | { state: "current_state_verified"; grant: FamilySharingGrant; overview: FamilySharingOverview }
  | { state: "unverified"; message: string; overview?: FamilySharingOverview };

/** Revoke one exact active grant and reconcile one fresh overview without retrying the write. */
export async function revokeExactFamilyGrantWithReadback(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  reviewedRevision: number,
  confirmExactGrant: boolean,
  fetcher: FetchLike = fetch,
  onCurrentOverview?: (overview: FamilySharingOverview) => void,
): Promise<FamilyGrantRevocationResolution> {
  if (!confirmExactGrant) throw new FamilySharingError(400, "Review this exact recipient, item, purpose, and expiry before revoking.");
  if (!invitation || !familyInvitationMatchesGrant(invitation, grant) || grant.state !== "active" ||
    !Number.isSafeInteger(reviewedRevision)) {
    throw new FamilySharingError(409, "Refresh and review the matching accepted invitation and active grant before revoking. No write was sent.");
  }

  let receipt: FamilySharingGrant;
  try {
    receipt = await revokeExactFamilyGrant(grant, confirmExactGrant, fetcher);
  } catch (cause) {
    if (!(cause instanceof FamilySharingError)) throw cause;
    let current: FamilySharingOverview;
    try {
      current = await loadFamilySharingOverview(fetcher);
    } catch {
      return {
        state: "unverified",
        message: `${cause.message} The permission state could not be read back; no retry was sent.`,
      };
    }
    onCurrentOverview?.(current);
    const observedGrant = familyCurrentRevocationGrant(grant, invitation, reviewedRevision, current);
    if (observedGrant) {
      return { state: "current_state_verified", grant: observedGrant, overview: current };
    }
    const currentGrant = current.outgoing_grants.find((candidate) => candidate.id === grant.id);
    return {
      state: "unverified",
      overview: current,
      message: `${cause.message} The fresh overview reports ${currentGrant?.state ?? "no matching grant"}, but it does not prove this revocation at a newer exact revision. No operation receipt is available; no retry was sent.`,
    };
  }

  let current: FamilySharingOverview;
  try {
    current = await loadFamilySharingOverview(fetcher);
  } catch {
    return {
      state: "unverified",
      message: "The revocation receipt was returned, but a fresh permission overview is unavailable. Outcome readback is incomplete; no retry was sent.",
    };
  }
  onCurrentOverview?.(current);
  if (!familyRevocationReceiptMatchesOverview(grant, invitation, receipt, reviewedRevision, current)) {
    return {
      state: "unverified",
      overview: current,
      message: "The fresh overview did not confirm the exact revoked grant and captured invitation at a newer revision. The outcome is unverified; no retry was sent.",
    };
  }
  return { state: "receipt_verified", receipt, overview: current };
}

/** Reload grant state when a previously active revocation target has changed. */
export async function revokeExactFamilyGrantAndRefreshOnConflict(
  grant: FamilySharingGrant,
  confirmExactGrant: boolean,
  fetcher: FetchLike = fetch,
  refreshOverview: () => Promise<boolean> = async () => false,
): Promise<FamilySharingGrant> {
  try {
    return await revokeExactFamilyGrant(grant, confirmExactGrant, fetcher);
  } catch (cause) {
    if (!(cause instanceof FamilySharingError) || ![401, 403, 404, 409, 410].includes(cause.status)) throw cause;

    let refreshed = false;
    try {
      refreshed = await refreshOverview();
    } catch {
      // Keep the revocation denied and tell the owner the grant state is not confirmed.
    }
    throw new FamilySharingError(cause.status, `${cause.message} ${refreshed
      ? "The grant overview was refreshed; review its current state before continuing."
      : "The current grant state could not be confirmed; refresh before continuing."}`);
  }
}

export async function surrenderExactFamilyGrant(
  grant: FamilySharingGrant,
  confirmExactSurrender: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilySharingGrant> {
  if (!confirmExactSurrender) throw new FamilySharingError(400, "Review this exact share and confirm that you are ending your access.");
  if (!grant.id || grant.scope !== familySharingItemReadScope || grant.state !== "active" || !grant.recipient_adult_id.startsWith("adult-synth-")) {
    throw new FamilySharingError(409, "Only a current exact-item share addressed to this synthetic adult can be surrendered.");
  }
  const response = await familyRequest<{ contract_version: string; grant: FamilySharingGrant }>(
    `${familyAPI}/grants/${encodeURIComponent(grant.id)}/surrender`,
    "POST",
    { contract_version: familySharingContractVersion, confirm_exact_surrender: true },
    fetcher,
  );
  const surrenderedAt = Date.parse(response.grant?.surrendered_at ?? "");
  const grantedAt = Date.parse(grant.granted_at);
  const expiresAt = Date.parse(grant.expires_at);
  if (response.contract_version !== familySharingContractVersion || response.grant?.id !== grant.id ||
    response.grant.state !== "surrendered" || response.grant.revoked_at || !response.grant.surrendered_at ||
    !Number.isFinite(surrenderedAt) || !Number.isFinite(grantedAt) || !Number.isFinite(expiresAt) || surrenderedAt < grantedAt || surrenderedAt >= expiresAt ||
    response.grant.sharer_adult_id !== grant.sharer_adult_id || response.grant.recipient_adult_id !== grant.recipient_adult_id ||
    response.grant.compartment_id !== grant.compartment_id || response.grant.item_id !== grant.item_id ||
    response.grant.scope !== grant.scope || response.grant.purpose !== grant.purpose ||
    Date.parse(response.grant.expires_at) !== Date.parse(grant.expires_at)) {
    throw new FamilySharingError(502, "BHG did not return the exact surrendered grant receipt.");
  }
  return response.grant;
}

function familyError(cause: unknown): string {
  return cause instanceof FamilySharingError ? cause.message : "The synthetic family-sharing request failed. Refresh and review the session.";
}

export function familySharingActionChangesOverview(action: string): boolean {
  return action === "create-item" || action === "invite" || action === "register-device" ||
    action === "push-device-item" || action === "reconcile-device-sync" ||
    action.startsWith("accept:") || action.startsWith("decline:") || action.startsWith("cancel:") ||
    action.startsWith("revoke:") || action.startsWith("surrender:") || action.startsWith("ack-device:") ||
    action.startsWith("revoke-device:");
}

function invitationForGrant(overview: FamilySharingOverview, grant: FamilySharingGrant): FamilySharingInvitation | undefined {
  return [...overview.incoming_invitations, ...overview.outgoing_invitations].find((invite) => invite.id === grant.invitation_id);
}

export function HouseholdExitImpactView({
  overview,
  current,
}: {
  overview: FamilySharingOverview | null;
  current: boolean;
}) {
  if (!current || !overview) {
    return <section className="family-sharing__exit-impact" aria-labelledby="family-exit-impact-title" aria-busy="true">
      <div>
        <span className="family-sharing__eyebrow">READ-ONLY SERVICE SNAPSHOT</span>
        <h3 id="family-exit-impact-title">Household exit impact</h3>
      </div>
      <p className="family-sharing__state" role="status">Current overview is unavailable. Previous records are hidden until Refresh succeeds.</p>
    </section>;
  }

  const outboundGrants = overview.outgoing_grants.filter((grant) =>
    grant.sharer_adult_id === overview.adult_id && grant.compartment_id === overview.compartment_id);
  const inboundGrants = overview.incoming_grants.filter((grant) => grant.recipient_adult_id === overview.adult_id);
  const inboundInvitations = overview.incoming_invitations.filter((invite) =>
    invite.recipient_adult_id === overview.adult_id && invite.state === "pending");
  const outboundInvitations = overview.outgoing_invitations.filter((invite) =>
    invite.sharer_adult_id === overview.adult_id && invite.compartment_id === overview.compartment_id && invite.state === "pending");
  const activeDevices = overview.devices.filter((device) =>
    device.adult_id === overview.adult_id && device.compartment_id === overview.compartment_id && device.state === "active");
  const omittedRecords = overview.outgoing_grants.length - outboundGrants.length +
    overview.incoming_grants.length - inboundGrants.length +
    overview.incoming_invitations.filter((invite) => invite.state === "pending").length - inboundInvitations.length +
    overview.outgoing_invitations.filter((invite) => invite.state === "pending").length - outboundInvitations.length +
    overview.devices.filter((device) => device.state === "active").length - activeDevices.length;

  return <section className="family-sharing__exit-impact" aria-labelledby="family-exit-impact-title" aria-busy="false">
    <header>
      <div>
        <span className="family-sharing__eyebrow">READ-ONLY | CURRENT OVERVIEW</span>
        <h3 id="family-exit-impact-title">Household exit impact</h3>
        <p>Snapshot for synthetic adult <code>{overview.adult_id}</code>, fetched from the current family-sharing overview.</p>
      </div>
      <span className="family-sharing__exit-impact-status">Current service state · revision {overview.revision}</span>
    </header>

    <div className="family-sharing__exit-impact-private">
      <strong>This adult’s private compartment</strong>
      <code>{overview.compartment_id}</code>
      <span>Each adult’s compartment stays separate. This view lists only exact grants and invitations returned for the current adult.</span>
    </div>

    <div className="family-sharing__exit-impact-grid">
      <section aria-label="Outbound exact grants">
        <h4>Grants from this adult</h4>
        {outboundGrants.length === 0 && <p>No outbound grants in this overview.</p>}
        {outboundGrants.map((grant) => <article key={grant.id}>
          <strong>{grant.state} · grant <code>{grant.id}</code></strong>
          <span>Recipient <code>{grant.recipient_adult_id}</code> · owner compartment <code>{grant.compartment_id}</code></span>
          <span>Item <code>{grant.item_id}</code> · {grant.scope} · {grant.purpose}</span>
          <span>Expires {grant.expires_at}</span>
        </article>)}
      </section>

      <section aria-label="Inbound exact grants">
        <h4>Grants to this adult</h4>
        {inboundGrants.length === 0 && <p>No inbound grants in this overview.</p>}
        {inboundGrants.map((grant) => <article key={grant.id}>
          <strong>{grant.state} · grant <code>{grant.id}</code></strong>
          <span>Sharer <code>{grant.sharer_adult_id}</code> · source compartment <code>{grant.compartment_id}</code></span>
          <span>Item <code>{grant.item_id}</code> · {grant.scope} · {grant.purpose}</span>
          <span>Expires {grant.expires_at}</span>
        </article>)}
      </section>

      <section aria-label="Pending invitations to this adult">
        <h4>Pending invitations received</h4>
        {inboundInvitations.length === 0 && <p>No pending inbound invitations.</p>}
        {inboundInvitations.map((invite) => <article key={invite.id}>
          <strong>pending · invitation <code>{invite.id}</code></strong>
          <span>From <code>{invite.sharer_adult_id}</code> · source compartment <code>{invite.compartment_id}</code></span>
          <span>Item <code>{invite.item_id}</code> v{invite.item_version} · {invite.item_content_sha256}</span>
          <span>{invite.scope} · {invite.purpose} · expires {invite.expires_at}</span>
        </article>)}
      </section>

      <section aria-label="Pending invitations sent by this adult">
        <h4>Pending invitations sent</h4>
        {outboundInvitations.length === 0 && <p>No pending outbound invitations.</p>}
        {outboundInvitations.map((invite) => <article key={invite.id}>
          <strong>pending · invitation <code>{invite.id}</code></strong>
          <span>To <code>{invite.recipient_adult_id}</code> · owner compartment <code>{invite.compartment_id}</code></span>
          <span>Item <code>{invite.item_id}</code> v{invite.item_version} · {invite.item_content_sha256}</span>
          <span>{invite.scope} · {invite.purpose} · expires {invite.expires_at}</span>
        </article>)}
      </section>

      <section aria-label="Active devices in this adult compartment">
        <h4>Active device records</h4>
        {activeDevices.length === 0 && <p>No active device records in this overview.</p>}
        {activeDevices.map((device) => <article key={device.id}>
          <strong>{device.label} · <code>{device.id}</code></strong>
          <span>Adult <code>{device.adult_id}</code> · private compartment <code>{device.compartment_id}</code></span>
          <span>State {device.state} · acknowledged cursor {device.cursor}</span>
        </article>)}
      </section>
    </div>

    {omittedRecords > 0 && <p className="family-sharing__state is-error" role="status">{omittedRecords} record(s) did not match this adult’s current direction or compartment and are omitted. Refresh and review the scoped service sections.</p>}
    <nav aria-label="Existing exact-record controls">
      <span>Use the existing exact-record controls for any change:</span>
      <a href="#family-sharing-invitations-incoming">incoming invitations</a>
      <a href="#family-sharing-invitations-outgoing">outgoing invitations</a>
      <a href="#family-sharing-grants-outgoing">outgoing grants</a>
      <a href="#family-sharing-grants-incoming">incoming grants</a>
      <a href="#family-sharing-devices">device records</a>
    </nav>
    <p className="family-sharing__exit-impact-disclosure">No data has been deleted by this read-only view. Revoking or surrendering prevents future BHG reads; it does not erase content already returned or copies held elsewhere. This view does not choose custody or household policy and does not perform automatic deletion.</p>
  </section>;
}

export function familyExitImpactOverviewIsCurrent(
  phase: "loading" | "ready" | "blocked",
  refreshed: boolean,
  overview: FamilySharingOverview | null,
): overview is FamilySharingOverview {
  return phase === "ready" && refreshed && overview !== null;
}

export function familyInvitationMatchesGrant(invitation: FamilySharingInvitation | undefined, grant: FamilySharingGrant): boolean {
  if (!invitation) return false;
  const expiresAt = Date.parse(invitation.expires_at);
  return invitation.id === grant.invitation_id && invitation.grant_id === grant.id && invitation.state === "accepted" &&
    invitation.sharer_adult_id === grant.sharer_adult_id && invitation.recipient_adult_id === grant.recipient_adult_id &&
    invitation.compartment_id === grant.compartment_id && invitation.item_id === grant.item_id &&
    invitation.scope === grant.scope && invitation.purpose === grant.purpose &&
    Number.isSafeInteger(invitation.item_version) && invitation.item_version > 0 &&
    /^[0-9a-f]{64}$/.test(invitation.item_content_sha256) && Number.isFinite(expiresAt) && expiresAt === Date.parse(grant.expires_at);
}

export function familyRecipientReadPermissionMatchesCurrentOverview(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  current: FamilySharingOverview,
): boolean {
  if (!invitation || grant.state !== "active" || grant.revoked_at || grant.surrendered_at ||
    current.adult_id !== grant.recipient_adult_id || !familyInvitationMatchesGrant(invitation, grant)) return false;

  const currentGrant = current.incoming_grants.find((candidate) => candidate.id === grant.id);
  const currentInvitation = current.incoming_invitations.find((candidate) => candidate.id === invitation.id);
  if (!currentGrant || currentGrant.state !== "active" || currentGrant.revoked_at || currentGrant.surrendered_at ||
    currentGrant.id !== grant.id || currentGrant.invitation_id !== grant.invitation_id ||
    currentGrant.sharer_adult_id !== grant.sharer_adult_id || currentGrant.recipient_adult_id !== grant.recipient_adult_id ||
    currentGrant.compartment_id !== grant.compartment_id || currentGrant.item_id !== grant.item_id ||
    currentGrant.scope !== grant.scope || currentGrant.purpose !== grant.purpose ||
    currentGrant.granted_at !== grant.granted_at || currentGrant.expires_at !== grant.expires_at ||
    !currentInvitation || !familyInvitationMatchesGrant(currentInvitation, currentGrant)) return false;

  return currentInvitation.id === invitation.id && currentInvitation.state === "accepted" &&
    currentInvitation.grant_id === invitation.grant_id && currentInvitation.sharer_adult_id === invitation.sharer_adult_id &&
    currentInvitation.recipient_adult_id === invitation.recipient_adult_id && currentInvitation.compartment_id === invitation.compartment_id &&
    currentInvitation.item_id === invitation.item_id && currentInvitation.item_title === invitation.item_title &&
    currentInvitation.item_version === invitation.item_version && currentInvitation.item_content_sha256 === invitation.item_content_sha256 &&
    currentInvitation.scope === invitation.scope && currentInvitation.purpose === invitation.purpose &&
    currentInvitation.created_at === invitation.created_at && currentInvitation.expires_at === invitation.expires_at;
}

export function familyRevokedRecipientPermissionMatchesCurrentOverview(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  current: FamilySharingOverview,
): boolean {
  if (!invitation || !familyInvitationMatchesGrant(invitation, grant) || grant.state !== "revoked" ||
    !grant.revoked_at || grant.surrendered_at || grant.scope !== familySharingItemReadScope ||
    current.adult_id !== grant.recipient_adult_id || current.compartment_id === grant.compartment_id ||
    !/^fcomp_[0-9a-f]{32}$/.test(current.compartment_id) || !Number.isSafeInteger(current.revision)) return false;
  const grantedAt = Date.parse(grant.granted_at);
  const expiresAt = Date.parse(grant.expires_at);
  const revokedAt = Date.parse(grant.revoked_at);
  if (!Number.isFinite(grantedAt) || !Number.isFinite(expiresAt) || !Number.isFinite(revokedAt) ||
    revokedAt < grantedAt || revokedAt >= expiresAt) return false;
  const matches = current.incoming_grants.filter((candidate) => candidate.id === grant.id);
  const invitations = current.incoming_invitations.filter((candidate) => candidate.id === invitation.id);
  if (matches.length !== 1 || invitations.length !== 1) return false;
  const candidate = matches[0];
  const captured = invitations[0];
  return candidate.state === "revoked" && candidate.revoked_at === grant.revoked_at && !candidate.surrendered_at &&
    candidate.invitation_id === grant.invitation_id && candidate.sharer_adult_id === grant.sharer_adult_id &&
    candidate.recipient_adult_id === grant.recipient_adult_id && candidate.compartment_id === grant.compartment_id &&
    candidate.item_id === grant.item_id && candidate.scope === grant.scope && candidate.purpose === grant.purpose &&
    candidate.granted_at === grant.granted_at && candidate.expires_at === grant.expires_at &&
    familyInvitationMatchesGrant(captured, candidate) && captured.item_title === invitation.item_title &&
    captured.item_version === invitation.item_version && captured.item_content_sha256 === invitation.item_content_sha256 &&
    captured.created_at === invitation.created_at;
}

export type FamilyRevokedRecipientReadDenial = {
  grantID: string;
  itemID: string;
  recipientAdultID: string;
  recipientCompartmentID: string;
  ownerCompartmentID: string;
  reviewedRevision: number;
  checkedRevision: number;
  revokedAt: string;
  httpStatus: 404;
};

/** Manual GET-only check; a 404 proves current endpoint refusal, not copy removal. */
export async function verifyRevokedRecipientReadDenied(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  reviewed: FamilySharingOverview,
  overviewCurrent: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilyRevokedRecipientReadDenial> {
  if (!overviewCurrent || !familyRevokedRecipientPermissionMatchesCurrentOverview(grant, invitation, reviewed)) {
    throw new FamilySharingError(409, "Refresh the exact revoked recipient grant and compartment before checking read denial. No item read was sent.");
  }
  const fresh = await loadFamilySharingOverview(fetcher);
  if (fresh.revision < reviewed.revision || fresh.compartment_id !== reviewed.compartment_id ||
    !familyRevokedRecipientPermissionMatchesCurrentOverview(grant, invitation, fresh)) {
    throw new FamilySharingError(409, "The current recipient permission no longer matches this revoked grant. No item read was sent.");
  }
  let response: Response;
  try {
    response = await fetcher(`${familyAPI}/grants/${encodeURIComponent(grant.id)}/items/${encodeURIComponent(grant.item_id)}`, {
      method: "GET", credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" },
    });
  } catch {
    throw new FamilySharingError(0, "The exact revoked-grant endpoint could not be checked. Current read denial is unverified.");
  }
  if (response.status !== 404) {
    try { await response.body?.cancel(); } catch { /* Do not inspect or display a returned item body. */ }
    throw new FamilySharingError(response.status, "BHG did not deny this exact revoked-grant read with 404. No returned wording was displayed; stop and refresh permission state.");
  }
  const afterRead = await loadFamilySharingOverview(fetcher);
  if (afterRead.revision !== fresh.revision || afterRead.adult_id !== fresh.adult_id ||
    afterRead.compartment_id !== fresh.compartment_id ||
    !familyRevokedRecipientPermissionMatchesCurrentOverview(grant, invitation, afterRead)) {
    throw new FamilySharingError(409, "The recipient permission changed during the exact denial readback. Current read denial is unverified; refresh before checking again.");
  }
  return {
    grantID: grant.id, itemID: grant.item_id, recipientAdultID: grant.recipient_adult_id,
    recipientCompartmentID: afterRead.compartment_id, ownerCompartmentID: grant.compartment_id,
    reviewedRevision: reviewed.revision, checkedRevision: afterRead.revision,
    revokedAt: grant.revoked_at!, httpStatus: 404,
  };
}

export function familyGrantExpiryReached(grant: FamilySharingGrant, nowMs: number): boolean {
  const expiresAt = Date.parse(grant.expires_at);
  return !Number.isFinite(expiresAt) || !Number.isFinite(nowMs) || nowMs >= expiresAt;
}

export function familyRecipientReadbackIsCurrent(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  item: FamilySharingItem | undefined,
  current: FamilySharingOverview,
  overviewCurrent: boolean,
  nowMs: number,
): boolean {
  return Boolean(overviewCurrent && item && grant.state === "active" && !familyGrantExpiryReached(grant, nowMs) &&
    familyRecipientReadPermissionMatchesCurrentOverview(grant, invitation, current) &&
    item.id === grant.item_id && item.compartment_id === grant.compartment_id &&
    item.title === invitation?.item_title && item.version === invitation?.item_version &&
    item.content_sha256 === invitation?.item_content_sha256 && /^[0-9a-f]{64}$/.test(item.content_sha256));
}

export function familyRecipientCopyDisclosureHidden(
  grant: FamilySharingGrant,
  item: FamilySharingItem | undefined,
  overviewCurrent: boolean,
  expiryReached: boolean,
  itemIsCurrent: boolean,
): boolean {
  return !overviewCurrent || expiryReached || grant.state !== "active" || Boolean(item && !itemIsCurrent);
}

export function FamilyRecipientCachedContentNotice({ grant, overviewCurrent, expiryReached }: {
  grant: FamilySharingGrant;
  overviewCurrent: boolean;
  expiryReached: boolean;
}) {
  const message = grant.state !== "active"
    ? `Grant ${grant.state}. Future BHG reads are denied. Cached wording is hidden in this panel; copies already received have not been deleted.`
    : expiryReached
      ? "The exact grant expiry time has passed. Future BHG reads are denied; cached wording is hidden. This local hide does not delete copies already received."
      : !overviewCurrent
        ? "The current exact grant is being refreshed. Cached wording is hidden until permission is confirmed. This local hide does not delete copies already received."
        : "The current grant does not match the cached item scope. The wording is hidden; refresh before reading again. Copies already received are not deleted.";
  return <p role="status" className="family-sharing__state">{message}</p>;
}

/** Drop panel readbacks whose exact active recipient permission is absent from a fresh overview. */
export function retainFamilyRecipientReadbacksForCurrentOverview(
  readbacks: Readonly<Record<string, FamilySharingItem>>,
  current: FamilySharingOverview,
  nowMs?: number,
): Record<string, FamilySharingItem> {
  const retained: Record<string, FamilySharingItem> = {};
  for (const [grantID, item] of Object.entries(readbacks)) {
    const grant = current.incoming_grants.find((candidate) => candidate.id === grantID);
    if (!grant) continue;
    const invitation = current.incoming_invitations.find((candidate) => candidate.id === grant.invitation_id);
    if (!invitation || (nowMs !== undefined && familyGrantExpiryReached(grant, nowMs)) ||
      !familyRecipientReadPermissionMatchesCurrentOverview(grant, invitation, current) ||
      item.id !== grant.item_id || item.compartment_id !== grant.compartment_id ||
      item.version !== invitation.item_version || item.title !== invitation.item_title ||
      item.content_sha256 !== invitation.item_content_sha256) continue;
    retained[grantID] = item;
  }
  return retained;
}

export async function readGrantedFamilyItemWithPermissionRecheck(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  fetcher: FetchLike = fetch,
  readCurrentOverview: () => Promise<FamilySharingOverview> = () => loadFamilySharingOverview(fetcher),
  onCurrentOverview?: (overview: FamilySharingOverview) => void,
): Promise<FamilySharingItem> {
  const refreshOverview = async (): Promise<boolean> => {
    try {
      const current = await readCurrentOverview();
      onCurrentOverview?.(current);
      return true;
    } catch {
      return false;
    }
  };
  const item = await readGrantedFamilyItemAtCapturedInvitation(grant, invitation, fetcher, refreshOverview);

  let current: FamilySharingOverview;
  try {
    current = await readCurrentOverview();
    onCurrentOverview?.(current);
  } catch {
    throw new FamilySharingError(0,
      "The permission state could not be confirmed after the exact-item read. The returned wording was discarded; refresh before trying again.",
      true);
  }
  if (!familyRecipientReadPermissionMatchesCurrentOverview(grant, invitation, current)) {
    throw new FamilySharingError(409,
      "The recipient grant or accepted invitation changed during the exact-item read. The returned wording was discarded; review the current permission state before trying again.");
  }
  return item;
}

/** Return shared wording only while it still matches the accepted invitation's exact item version. */
export async function readGrantedFamilyItemAtCapturedInvitation(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  fetcher: FetchLike = fetch,
  refreshOverview: () => Promise<boolean> = async () => false,
): Promise<FamilySharingItem> {
  if (!invitation || !familyInvitationMatchesGrant(invitation, grant)) {
    let refreshed = false;
    try {
      refreshed = await refreshOverview();
    } catch {
      // An unavailable overview does not make the captured invitation current.
    }
    throw new FamilySharingError(409, `This grant has no matching accepted exact-item invitation; no wording was shown. ${refreshed
      ? "The permission overview was refreshed; review its current state before trying again."
      : "The current permission state could not be confirmed; refresh before trying again."}`);
  }

  const exactInvitation = invitation;
  const item = await readGrantedFamilyItemAndRefreshOnDenial(grant, fetcher, refreshOverview);
  if (item.version !== exactInvitation.item_version || item.content_sha256 !== exactInvitation.item_content_sha256) {
    let refreshed = false;
    try {
      refreshed = await refreshOverview();
    } catch {
      // Do not retain or display content that differs from the accepted version.
    }
    throw new FamilySharingError(409, `The shared item no longer matches the version and digest accepted by this invitation; the returned wording was not displayed or retained by this panel. ${refreshed
      ? "The permission overview was refreshed; ask the sharer for a new exact-item invitation."
      : "The current permission state could not be confirmed; ask the sharer for a new exact-item invitation after refreshing."}`);
  }
  return item;
}

export function shouldMountFamilySharingCopyDisposition(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  currentPanelCopy: FamilySharingItem | null | undefined,
): boolean {
  if (!invitation) return false;
  return Boolean(currentPanelCopy || grant.state === "revoked" || grant.state === "surrendered");
}

export function shouldRenderFamilySharingCopyDisposition(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  currentPanelCopy: FamilySharingItem | null | undefined,
  overviewCurrent: boolean,
  expiryReached: boolean,
  itemIsCurrent: boolean,
): boolean {
  if (!invitation || !shouldMountFamilySharingCopyDisposition(grant, invitation, currentPanelCopy)) return false;
  if (grant.state === "revoked" || grant.state === "surrendered") {
    // Preserve pending exact receipt/retry state through refreshes. The ended
    // component hides wording and disables writes while its overview is stale.
    return true;
  }
  if (currentPanelCopy) return true;
  return !familyRecipientCopyDisclosureHidden(grant, currentPanelCopy ?? undefined, overviewCurrent, expiryReached, itemIsCurrent);
}

export type FamilyRecipientPanelCopyClearScope = Readonly<{
  grantID: string;
  invitationID: string;
  recipientAdultID: string;
  compartmentID: string;
  recipientCompartmentID: string;
  itemID: string;
  itemVersion: number;
  contentSha256: string;
  reviewedRevision: number;
  operationID: string;
}>;

export function forgetExactFamilyRecipientPanelCopy(
  current: Record<string, FamilySharingItem>,
  currentAdultID: string,
  recipientCompartmentID: string,
  reviewedRevision: number,
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  scope: FamilyRecipientPanelCopyClearScope,
): Record<string, FamilySharingItem> {
  const grantedAt = Date.parse(grant.granted_at);
  const expiresAt = Date.parse(grant.expires_at);
  const revokedAt = grant.revoked_at ? Date.parse(grant.revoked_at) : Number.NaN;
  const surrenderedAt = grant.surrendered_at ? Date.parse(grant.surrendered_at) : Number.NaN;
  const endedStateIsExact = Number.isFinite(grantedAt) && Number.isFinite(expiresAt) && grantedAt < expiresAt &&
    ((grant.state === "revoked" && Number.isFinite(revokedAt) && revokedAt >= grantedAt && revokedAt < expiresAt && !grant.surrendered_at) ||
      (grant.state === "surrendered" && Number.isFinite(surrenderedAt) && surrenderedAt >= grantedAt && surrenderedAt < expiresAt && !grant.revoked_at));
  if (!familyInvitationMatchesGrant(invitation, grant) || currentAdultID !== grant.recipient_adult_id ||
    !endedStateIsExact || !Number.isSafeInteger(reviewedRevision) || reviewedRevision < 1 ||
    scope.grantID !== grant.id || scope.invitationID !== invitation.id || scope.recipientAdultID !== currentAdultID ||
    scope.compartmentID !== grant.compartment_id || scope.recipientCompartmentID !== recipientCompartmentID ||
    scope.itemID !== grant.item_id || scope.itemVersion !== invitation.item_version ||
    scope.reviewedRevision !== reviewedRevision || !/^fcopyop_[0-9a-f]{32}$/.test(scope.operationID) ||
    scope.contentSha256 !== invitation.item_content_sha256) {
    throw new FamilySharingError(409, "The parent panel refused to clear a copy outside this exact accepted recipient grant.");
  }
  const item = current[grant.id];
  if (!item || item.id !== grant.item_id || item.compartment_id !== grant.compartment_id ||
    item.version !== scope.itemVersion || item.title !== invitation.item_title ||
    item.content_sha256 !== invitation.item_content_sha256) {
    throw new FamilySharingError(409, "The exact recipient panel copy is no longer present or no longer matches its accepted digest.");
  }
  return forgetFamilySharedItemView(current, grant.id);
}

export function familyRecipientCopyClearReviewMatchesCurrentOverview(
  overview: FamilySharingOverview,
  currentAdultID: string,
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  scope: FamilyRecipientPanelCopyClearScope,
): boolean {
  const endedStateIsExact = grant.state === "revoked"
    ? Number.isFinite(Date.parse(grant.revoked_at ?? "")) && !grant.surrendered_at
    : grant.state === "surrendered" && Number.isFinite(Date.parse(grant.surrendered_at ?? "")) && !grant.revoked_at;
  const currentGrant = overview.incoming_grants.find((candidate) => candidate.id === grant.id);
  const currentInvitation = overview.incoming_invitations.find((candidate) => candidate.id === invitation.id);
  return endedStateIsExact && overview.adult_id === currentAdultID && overview.compartment_id === scope.recipientCompartmentID &&
    Number.isSafeInteger(scope.reviewedRevision) && scope.reviewedRevision > 0 &&
    scope.grantID === grant.id && scope.invitationID === invitation.id && scope.recipientAdultID === currentAdultID &&
    scope.compartmentID === grant.compartment_id && /^fcopyop_[0-9a-f]{32}$/.test(scope.operationID) &&
    Number.isSafeInteger(scope.itemVersion) && scope.itemVersion > 0 && /^[0-9a-f]{64}$/.test(scope.contentSha256) &&
    overview.revision === scope.reviewedRevision && currentGrant?.id === grant.id &&
    currentGrant.recipient_adult_id === grant.recipient_adult_id && currentGrant.sharer_adult_id === grant.sharer_adult_id &&
    currentGrant.compartment_id === grant.compartment_id && currentGrant.item_id === grant.item_id &&
    currentGrant.invitation_id === grant.invitation_id && currentGrant.scope === grant.scope && currentGrant.purpose === grant.purpose &&
    currentGrant.granted_at === grant.granted_at && currentGrant.expires_at === grant.expires_at &&
    currentGrant.state === grant.state && currentGrant.revoked_at === grant.revoked_at &&
    currentGrant.surrendered_at === grant.surrendered_at && currentInvitation !== undefined &&
    familyInvitationMatchesGrant(currentInvitation, currentGrant) && currentInvitation.state === "accepted" &&
    currentInvitation.grant_id === invitation.grant_id && currentInvitation.sharer_adult_id === invitation.sharer_adult_id &&
    currentInvitation.recipient_adult_id === invitation.recipient_adult_id && currentInvitation.compartment_id === invitation.compartment_id &&
    currentInvitation.item_id === invitation.item_id && currentInvitation.item_title === invitation.item_title &&
    currentInvitation.item_version === invitation.item_version && currentInvitation.item_content_sha256 === invitation.item_content_sha256 &&
    currentInvitation.scope === invitation.scope && currentInvitation.purpose === invitation.purpose &&
    currentInvitation.created_at === invitation.created_at && currentInvitation.expires_at === invitation.expires_at &&
    currentInvitation.item_version === scope.itemVersion && currentInvitation.item_content_sha256 === scope.contentSha256 &&
    scope.itemID === currentGrant.item_id;
}

function freshFamilySyncOperationID(): string {
  if (!globalThis.crypto?.getRandomValues) throw new FamilySharingError(0, "This browser cannot create a unique sync operation ID. No write was attempted.");
  const bytes = globalThis.crypto.getRandomValues(new Uint8Array(16));
  return `fsyncop_${Array.from(bytes, (value) => value.toString(16).padStart(2, "0")).join("")}`;
}

export function FamilyDeviceSyncDisclosure() {
  return <p className="family-sharing__device-disclosure">These are synthetic labels stored under this authenticated adult. They do not establish native phone pairing, possession, independent device identity, encrypted device keys, or real offline sync. This browser session can rehearse two records; production device identity remains unqualified.</p>;
}

export function FamilyRevokedDeviceDenialReceipt({ denial }: { denial: FamilyRevokedDeviceReadDenial }) {
  return <p role="status">Exact device <code>{denial.deviceID}</code> returned 410 after a fresh state read at revision {denial.checkedRevision}. No item batch was displayed. This does not erase a device-held copy.</p>;
}

export function FamilyDeviceCapabilityState({ device, overview, overviewCurrent, busy, fetcher = fetch, onStateUnverified }: {
  device: FamilySharingDevice;
  overview: FamilySharingOverview;
  overviewCurrent: boolean;
  busy: boolean;
  fetcher?: FetchLike;
  onStateUnverified?: (message: string) => void;
}) {
  const [checking, setChecking] = useState(false);
  const [denial, setDenial] = useState<FamilyRevokedDeviceReadDenial | null>(null);
  const [error, setError] = useState("");
  useEffect(() => { setDenial(null); setError(""); }, [device.id, device.state, device.cursor, device.revoked_at,
    overview.adult_id, overview.compartment_id, overview.revision, overviewCurrent]);
  const currentDevice = overview.devices.filter((candidate) => candidate.id === device.id);
  const current = overviewCurrent && overview.device_pairing === "not_qualified" && currentDevice.length === 1 &&
    validFamilyDevice(device) && validFamilyDevice(currentDevice[0]) &&
    device.adult_id === overview.adult_id && device.compartment_id === overview.compartment_id &&
    currentDevice[0].adult_id === device.adult_id && currentDevice[0].compartment_id === device.compartment_id &&
    currentDevice[0].label === device.label && currentDevice[0].state === device.state &&
    currentDevice[0].cursor === device.cursor && currentDevice[0].created_at === device.created_at &&
    currentDevice[0].revoked_at === device.revoked_at;
  const matches = current && familyRevokedDeviceMatchesOverview(device, overview);
  const currentDenial = denial && matches && denial.deviceID === device.id && denial.adultID === overview.adult_id &&
    denial.compartmentID === overview.compartment_id && denial.deviceCursor === device.cursor &&
    denial.revokedAt === device.revoked_at && denial.reviewedRevision === overview.revision ? denial : null;
  async function check() {
    setChecking(true); setDenial(null); setError("");
    try {
      setDenial(await verifyRevokedFamilyDeviceReadDenied(device, overview, overviewCurrent, fetcher));
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "The exact revoked-device sync denial could not be verified.";
      setError(message);
      onStateUnverified?.(message);
    } finally {
      setChecking(false);
    }
  }
  return <section className="family-sharing__scope" aria-label={`Synthetic device sync capability: ${device.label}`}>
    <strong>Sync read capability: {current ? device.state : "unverified"}</strong>
    <span>Pairing: {overview.device_pairing === "not_qualified" ? "not qualified" : "unverified"}. This is a service record under synthetic adult <code>{overview.adult_id}</code> and compartment <code>{overview.compartment_id}</code>.</span>
    {device.state === "active" && current && <span>Use Pull item changes to inspect this record's current BHG batch. A separate device or recipient is not authenticated here.</span>}
    {device.state === "revoked" && <>
      <span>Future BHG sync reads for this exact record are blocked by revocation. Copies already held elsewhere are not erased.</span>
      <button type="button" onClick={() => void check()} disabled={busy || checking || !matches}>Verify current BHG sync denial</button>
      {currentDenial && <FamilyRevokedDeviceDenialReceipt denial={currentDenial} />}
    </>}
    {!current && <p role="alert">Current device capability is unverified. Refresh this adult's compartment before checking it.</p>}
    {error && <p role="alert">{error}</p>}
  </section>;
}

export function FamilyDeviceSyncAckRecoveryPanelMount({ open }: { open: boolean }) {
  if (!open) return null;
  return <Suspense fallback={<p role="status">Loading exact-batch acknowledgement recovery...</p>}>
    <FamilyDeviceSyncAckReloadRecoveryPanel />
  </Suspense>;
}

export function FamilyDeviceSyncAckRecoveryDisclosure() {
  const [open, setOpen] = useState(false);
  return <details id="family-device-ack-recovery" className="family-sharing__device-ack-recovery"
    onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary><span>F24 | Recover an uncertain cursor acknowledgement</span><small>explicit exact-batch review</small></summary>
    <FamilyDeviceSyncAckRecoveryPanelMount open={open} />
  </details>;
}

export function FamilyDeviceAppliedBatchReceipt({ applied }: { applied: FamilyDeviceAppliedBatch }) {
  return <div className="family-sharing__device-batch" role="status" aria-label="Applied synthetic device batch">
    <strong>Applied locally and acknowledged by BHG</strong>
    <span>Adult <code>{applied.adultID}</code> | compartment <code>{applied.compartmentID}</code> | device <code>{applied.deviceID}</code></span>
    <span>Exact cursor range {applied.afterCursor} → {applied.nextCursor} | {applied.eventIDs.length} applied event(s) | acknowledged {applied.acknowledgedAt}</span>
    <code>Exact batch SHA-256 {applied.batchSha256}</code>
    {applied.eventIDs.map((eventID) => <code key={eventID}>Applied event {eventID}</code>)}
    <small>This metadata receipt is from this browser session. A copy held by another device was not removed or verified.</small>
  </div>;
}

export function familyDevicePendingBatchMatches(device: FamilySharingDevice, batch: FamilyDeviceSyncBatch | undefined, syncCursor?: number): boolean {
  return validFamilyDevice(device) && device.state === "active" && batch?.contract_version === familyDeviceSyncContractVersion &&
    validFamilyDevice(batch.device) && batch.device.id === device.id && batch.device.adult_id === device.adult_id &&
    batch.device.compartment_id === device.compartment_id && batch.device.state === "active" &&
    batch.device.cursor === device.cursor &&
    batch.after_cursor === device.cursor && (syncCursor === undefined || batch.next_cursor === syncCursor) &&
    /^[0-9a-f]{64}$/.test(batch.batch_sha256) && Array.isArray(batch.events) &&
    validFamilyDeviceBatchEvents(batch, device);
}

export function FamilyDeviceLifecycleState({ device, selected, pendingBatch, applied }: {
  device: FamilySharingDevice;
  selected: boolean;
  pendingBatch?: FamilyDeviceSyncBatch;
  applied?: FamilyDeviceAppliedBatch;
}) {
  const pending = familyDevicePendingBatchMatches(device, pendingBatch) ? pendingBatch : null;
  const acknowledged = applied?.deviceID === device.id && applied.adultID === device.adult_id &&
    applied.compartmentID === device.compartment_id && device.cursor >= applied.nextCursor ? applied : null;
  return <div className="family-sharing__scope" aria-label={`Synthetic device lifecycle: ${device.label}`}>
    <strong>Record lifecycle: {device.state === "revoked" ? "revoked" : "registered"}</strong>
    <span>{selected && device.state === "active" ? "Selected for the next reviewed sync write" : "Not selected for a sync write"} | acknowledged cursor {device.cursor}</span>
    {pending && <span>Pending reviewed batch: {pending.events.length} exact event ID(s), cursor {pending.after_cursor} → {pending.next_cursor}. Apply in this browser session and acknowledge the exact digest below.</span>}
    {acknowledged && <FamilyDeviceAppliedBatchReceipt applied={acknowledged} />}
    {device.state === "revoked" && <span>This record cannot pull or replay a batch. Check current BHG read denial below; copies held elsewhere are not erased.</span>}
  </div>;
}

export function FamilyDeviceSyncBatchReceipt({ batch }: { batch: FamilyDeviceSyncBatch }) {
  return <div className="family-sharing__device-batch">
    <span>Adult {batch.device.adult_id} | Device {batch.device.id} | Compartment {batch.device.compartment_id}</span>
    <span>Reviewed cursor range {batch.after_cursor} → {batch.next_cursor} | {batch.events.length} event(s)</span>
    <code>Exact batch SHA-256 {batch.batch_sha256}</code>
    {batch.events.map((event) => event.forgotten_item_id !== undefined
      ? <code key={event.event_id}>{event.event_id} · #{event.cursor} · forget <strong>{event.forgotten_item_id}</strong> from this synthetic browser-session device map · no item wording or citation retained</code>
      : <code key={event.event_id}>{event.event_id} · #{event.cursor} · {event.item.id} · {event.item.title} · v{event.item.version} · content SHA-256 {event.item.content_sha256}{event.operation_id ? ` · operation ${event.operation_id}` : ""}{event.device_id ? ` · source device ${event.device_id}` : ""}</code>)}
  </div>;
}

export function FamilyDeviceSyncConflictReview({
  conflict,
  pendingTitle,
  pendingBody,
  currentItem,
  checkpoint,
  confirmed,
  disabled,
  onReviewLatest,
  onConfirm,
  onUseLatestBase,
  onDiscard,
}: {
  conflict: FamilyDeviceSyncConflict;
  pendingTitle: string;
  pendingBody: string;
  currentItem: FamilySharingItem | null;
  checkpoint: FamilyDeviceSyncConflictCheckpoint | null;
  confirmed: boolean;
  disabled: boolean;
  onReviewLatest: () => void;
  onConfirm: (confirmed: boolean) => void;
  onUseLatestBase: () => void;
  onDiscard: () => void;
}) {
  return <article className="family-sharing__sync-conflict" aria-label="Review offline edit conflict">
    <strong>Offline edit needs review</strong>
    <p role="status">The attempted update used base version {conflict.attemptedBaseVersion} and was not saved. Your pending wording stays in this browser session. BHG will not retry it automatically.</p>
    <p>Attempted owner revision {conflict.serviceRevision}, sync cursor {conflict.syncCursor}, device cursor {conflict.deviceCursor}.</p>
    {checkpoint && <p role="status">Current owner revision {checkpoint.serviceRevision}, sync cursor {checkpoint.syncCursor}, device cursor {checkpoint.deviceCursor}, item version {checkpoint.itemVersion}. Compare this exact checkpoint before choosing a new base.</p>}
    <div className="family-sharing__sync-conflict-columns">
      <section aria-label="Pending local offline edit">
        <h4>Pending local edit</h4>
        <strong>{pendingTitle || "Untitled pending edit"}</strong>
        <p>{pendingBody || "No pending wording."}</p>
      </section>
      <section aria-label="Latest saved item version">
        <h4>Latest saved version</h4>
        {currentItem
          ? <><strong>{currentItem.title} | v{currentItem.version}</strong><p>{currentItem.body}</p><code>SHA-256 {currentItem.content_sha256}</code></>
          : <p>Load the current exact item before choosing a new base version.</p>}
      </section>
    </div>
    <button type="button" onClick={onReviewLatest} disabled={disabled}>Read current owner, device, and exact item</button>
    {currentItem && checkpoint && <>
      <label className="family-sharing__check"><input type="checkbox" checked={confirmed} onChange={(event) => onConfirm(event.target.checked)} disabled={disabled} /> <span>I compared the latest saved wording with my pending local edit.</span></label>
      <button type="button" onClick={onUseLatestBase} disabled={disabled || !confirmed}>Use version {currentItem.version} as reviewed base</button>
    </>}
    <button className="is-danger" type="button" onClick={onDiscard} disabled={disabled}>Discard pending offline edit</button>
  </article>;
}

export function FamilyDeviceSyncUnknownOutcome({
  submission,
  confirmed,
  disabled,
  onConfirm,
  onReplay,
}: {
  submission: FamilyDeviceSyncSubmission;
  confirmed: boolean;
  disabled: boolean;
  onConfirm: (confirmed: boolean) => void;
  onReplay: () => void;
}) {
  return <article className="family-sharing__sync-conflict" aria-label="Reconcile uncertain device sync">
    <strong>Sync result is unconfirmed</strong>
    <p role="status">The request may have reached BHG before the connection failed. The exact operation and wording are retained in this browser session. BHG will not send or retry it automatically.</p>
    <section className="family-sharing__sync-unknown-payload" aria-label="Exact pending sync operation">
      <code>Operation {submission.operationID}</code>
      <code>Device {submission.deviceID} | item {submission.itemID || "new synthetic item"} | base v{submission.baseVersion}</code>
      <strong>{submission.title}</strong>
      <p>{submission.body}</p>
    </section>
    <label className="family-sharing__check"><input type="checkbox" checked={confirmed} onChange={(event) => onConfirm(event.target.checked)} disabled={disabled} /> <span>I reviewed this exact pending request and want BHG to reconcile it using the same operation ID and wording.</span></label>
    <button type="button" onClick={onReplay} disabled={disabled || !confirmed}>Reconcile this exact operation</button>
  </article>;
}

export function FamilyDeviceSyncRecoveryPrompt({ operation, disabled, onCheck }: {
  operation: RememberedFamilyDeviceSyncOperation;
  disabled: boolean;
  onCheck: () => void;
}) {
  return <article className="family-sharing__sync-conflict" aria-label="Recover a sync operation after reload">
    <strong>Check the earlier sync operation</strong>
    <p role="status">{operation.draftAvailable
      ? "This tab retained the exact synthetic draft and scope in session storage. No write was retried. Check the service receipt first; if none exists, review the same operation and payload, then explicitly confirm before replay."
      : "This older reference has no retained title or wording. No write was retried. Check the service receipt first; if none exists, re-enter the exact earlier synthetic wording before an explicit same-operation retry."}</p>
    <section className="family-sharing__sync-unknown-payload" aria-label="Remembered sync reference">
      <code>Operation {operation.operationID}</code>
      <code>Device {operation.deviceID} | compartment {operation.compartmentID || "legacy reference"} | item {operation.itemID} | base v{operation.baseVersion}</code>
    </section>
    <button type="button" onClick={onCheck} disabled={disabled}>Check service status</button>
  </article>;
}

export function FamilyDeviceSyncRecoveredReceipt({ receipt, currentItem, disabled, onReadCurrent }: {
  receipt: FamilyDeviceSyncOperationReceipt;
  currentItem: FamilySharingItem | null;
  disabled: boolean;
  onReadCurrent: () => void;
}) {
  const currentMatchesReceipt = Boolean(currentItem && currentItem.id === receipt.item_id && currentItem.version === receipt.item_version &&
    currentItem.content_sha256 === receipt.content_sha256);
  return <article className="family-sharing__sync-conflict" aria-label="Recovered committed sync receipt">
    <strong>Service confirms this operation committed</strong>
    <p role="status">This is a read-only result lookup after a lost response. It does not retry or change the operation.</p>
    <section className="family-sharing__sync-unknown-payload" aria-label="Redacted committed sync receipt">
      <code>Operation {receipt.operation_id}</code>
      <code>Device {receipt.device_id} | item {receipt.item_id} | base v{receipt.base_version}</code>
      <code>Committed item version {receipt.item_version} | cursor {receipt.cursor}</code>
      <code>SHA-256 {receipt.content_sha256} | {new Date(receipt.committed_at).toLocaleString()}</code>
    </section>
    {currentItem
      ? <section aria-label="Current owner item readback">
          <strong>{currentMatchesReceipt ? "Current item matches this receipt" : `Current item is now version ${currentItem.version}`}</strong>
          <p>{currentItem.title}</p>
          <p>{currentItem.body}</p>
          <code>{currentItem.id} | v{currentItem.version} | SHA-256 {currentItem.content_sha256}</code>
        </section>
      : <button type="button" onClick={onReadCurrent} disabled={disabled}>Read current exact item</button>}
  </article>;
}

export function StaleFamilyInvitationNotice({ invitation, direction }: {
  invitation: FamilySharingInvitation;
  direction: "incoming" | "outgoing";
}) {
  const message = direction === "incoming"
    ? "The item changed before you accepted. No grant was issued. Ask the sharer for a new invitation and review its updated digest."
    : "The item changed before the recipient accepted. This invitation cannot be accepted. Review the updated item and create a new invitation if appropriate.";
  return <article className="family-sharing__entry" aria-label={direction === "incoming" ? "Changed incoming invitation" : "Changed outgoing invitation"}>
    <FamilyInvitationScopeReceipt invitation={invitation} direction={direction} />
    <p className="family-sharing__state is-error">{message}</p>
  </article>;
}

export function ExpiredFamilyInvitationNotice({ invitation, direction }: {
  invitation: FamilySharingInvitation;
  direction: "incoming" | "outgoing";
}) {
  const message = direction === "incoming"
    ? "This invitation expired before acceptance. No grant was created. Ask the sharer to send a new exact invitation if access is still needed."
    : "This invitation expired before acceptance. No grant was created. Review the recipient and send a new exact invitation if access is still needed.";
  return <article className="family-sharing__entry" aria-label={direction === "incoming" ? "Expired incoming invitation" : "Expired outgoing invitation"}>
    <FamilyInvitationScopeReceipt invitation={invitation} direction={direction} />
    <p className="family-sharing__state">{message}</p>
  </article>;
}

export function DeclinedFamilyInvitationNotice({ invitation, direction }: {
  invitation: FamilySharingInvitation;
  direction: "incoming" | "outgoing";
}) {
  const message = direction === "incoming"
    ? "You declined this exact invitation. No grant was created, and this invitation cannot be accepted later. Ask the sharer for a new invitation if your choice changes."
    : "The recipient declined this exact invitation. No grant was created. They must receive and accept a new invitation before BHG can allow a read.";
  return <article className="family-sharing__entry" aria-label={direction === "incoming" ? "Declined incoming invitation" : "Declined outgoing invitation"}>
    <FamilyInvitationScopeReceipt invitation={invitation} direction={direction} />
    <p className="family-sharing__state">{message}</p>
  </article>;
}

export function CancelledFamilyInvitationNotice({ invitation, direction }: {
  invitation: FamilySharingInvitation;
  direction: "incoming" | "outgoing";
}) {
  const message = direction === "incoming"
    ? "The sharer cancelled this invitation before acceptance. No grant was created, so BHG did not allow an item read. Ask the sharer for a new invitation if access is still needed."
    : "You cancelled this pending invitation before acceptance. No grant was created, and the recipient cannot accept this invitation later.";
  return <article className="family-sharing__entry" aria-label={direction === "incoming" ? "Cancelled incoming invitation" : "Cancelled outgoing invitation"}>
    <FamilyInvitationScopeReceipt invitation={invitation} direction={direction} />
    <p className="family-sharing__state">{message}</p>
  </article>;
}

export function FamilyInvitationScopeReceipt({ invitation, direction }: {
  invitation: FamilySharingInvitation;
  direction: "incoming" | "outgoing";
}) {
  const partyLabel = direction === "incoming" ? "From" : "To";
  const partyAdultID = direction === "incoming" ? invitation.sharer_adult_id : invitation.recipient_adult_id;
  const digestLabel = invitation.state === "stale" ? "Prior item digest" : "Invited item digest";
  return <div className="family-sharing__scope" aria-label="Exact invitation scope">
    <strong>{invitation.item_title}</strong>
    <span>Invitation <code>{invitation.id}</code> | {invitation.state} | {partyLabel} <code>{partyAdultID}</code></span>
    <span>Owner compartment <code>{invitation.compartment_id}</code> | exact item <code>{invitation.item_id}</code> | captured version {Number.isSafeInteger(invitation.item_version) && invitation.item_version > 0 ? invitation.item_version : "unavailable"}</span>
    <span>{digestLabel} <code>{invitation.item_content_sha256}</code></span>
    <span>Scope {invitation.scope} | purpose: {invitation.purpose} | expires {new Date(invitation.expires_at).toLocaleString()}</span>
  </div>;
}

export function familyItemHasExactSourceCitation(item: FamilySharingItem): boolean {
  return Boolean(item.source_id && item.source_ref &&
    /^[0-9a-f]{64}$/.test(item.source_sha256 ?? "") &&
    /^[0-9a-f]{64}$/.test(item.citation_quote_sha256 ?? "") &&
    /^[0-9a-f]{64}$/.test(item.citation_sha256 ?? "") &&
    Number.isSafeInteger(item.citation_start_byte) && (item.citation_start_byte ?? -1) >= 0 &&
    Number.isSafeInteger(item.citation_end_byte) && (item.citation_end_byte ?? 0) > (item.citation_start_byte ?? 0));
}

export function FamilyItemReviewReceipt({ item }: { item: FamilySharingItem }) {
  const cited = familyItemHasExactSourceCitation(item);
  return <div className="family-sharing__readback" aria-label="Exact item wording reviewed before sharing">
    <strong>{item.title} | version {item.version}</strong>
    <code>Owner compartment {item.compartment_id} | exact item {item.id}</code>
    <code>Reviewed item digest SHA-256 {item.content_sha256}</code>
    <p>{item.body}</p>
    {cited && <div aria-label="Saved synthetic source citation">
      <code>Source {item.source_id} · reference {item.source_ref} · source SHA-256 {item.source_sha256}</code>
      <code>Selected bytes {item.citation_start_byte}–{item.citation_end_byte} · quote SHA-256 {item.citation_quote_sha256} · citation SHA-256 {item.citation_sha256}</code>
      <p>The source reference and digests describe this saved citation; source authenticity and physical custody are unqualified.</p>
    </div>}
  </div>;
}

/** Citation metadata is visible only for the exact item read under this recipient's current grant. */
export function FamilyRecipientSourceCitationReceipt({ item, grant, invitation, overview, overviewCurrent, nowMs }: {
  item: FamilySharingItem | undefined;
  grant: FamilySharingGrant;
  invitation?: FamilySharingInvitation;
  overview: FamilySharingOverview;
  overviewCurrent: boolean;
  nowMs: number;
}) {
  if (!item || !familyItemHasExactSourceCitation(item) ||
    !/^fcomp_[0-9a-f]{32}$/.test(overview.compartment_id) || overview.compartment_id === grant.compartment_id ||
    !familyRecipientReadbackIsCurrent(grant, invitation, item, overview, overviewCurrent, nowMs)) return null;
  return <div className="family-sharing__scope" aria-label="Exact shared source citation">
    <strong>Source citation for this granted item only</strong>
    <span>Recipient <code>{overview.adult_id}</code> | owner compartment <code>{grant.compartment_id}</code> | grant <code>{grant.id}</code> | item <code>{item.id}</code> v{item.version}</span>
    <code>Source {item.source_id} · reference {item.source_ref} · source SHA-256 {item.source_sha256}</code>
    <code>Selected bytes {item.citation_start_byte}–{item.citation_end_byte} · quote SHA-256 {item.citation_quote_sha256} · citation SHA-256 {item.citation_sha256}</code>
    <small>This reference and its digests do not grant access to other source bytes or items. Source authenticity and physical custody remain unqualified.</small>
  </div>;
}

export function FamilyGrantPermissionReceipt({ grant, invitation, itemTitle }: {
  grant: FamilySharingGrant;
  invitation?: FamilySharingInvitation;
  itemTitle?: string;
}) {
  const invitationMatches = familyInvitationMatchesGrant(invitation, grant);
  const endedAt = grant.revoked_at ?? grant.surrendered_at ?? (grant.state === "expired" ? grant.expires_at : undefined);
  return <div className="family-sharing__scope" aria-label="Exact recipient permission receipt">
    <strong>{itemTitle ?? invitation?.item_title ?? grant.item_id}</strong>
    <span>Grant <code>{grant.id}</code> | {grant.state} | invitation <code>{grant.invitation_id}</code></span>
    <span>Acceptance linkage: {invitationMatches ? "recipient accepted the matching exact invitation" : "matching accepted invitation is unavailable in this overview"}</span>
    <span>Sharer <code>{grant.sharer_adult_id}</code> | recipient <code>{grant.recipient_adult_id}</code></span>
    <span>Owner compartment <code>{grant.compartment_id}</code> | exact item <code>{grant.item_id}</code></span>
    <span>Scope {grant.scope} | purpose: {grant.purpose}</span>
    <span>Approved item version {invitation && Number.isSafeInteger(invitation.item_version) && invitation.item_version > 0 ? invitation.item_version : "unavailable"}</span>
    {invitation && <span>Approved item digest <code>{invitation.item_content_sha256}</code></span>}
    <span>Granted {new Date(grant.granted_at).toLocaleString()} | expires {new Date(grant.expires_at).toLocaleString()}{endedAt ? ` | ended ${new Date(endedAt).toLocaleString()}` : ""}</span>
  </div>;
}

export function IncomingFamilyInvitationCard({ invitation, acceptConfirmed, declineConfirmed, disabled, onAcceptConfirm, onAccept, onDeclineConfirm, onDecline }: {
  invitation: FamilySharingInvitation;
  acceptConfirmed: boolean;
  declineConfirmed: boolean;
  disabled: boolean;
  onAcceptConfirm: (confirmed: boolean) => void;
  onAccept: () => void;
  onDeclineConfirm: (confirmed: boolean) => void;
  onDecline: () => void;
}) {
  const exactVersionAvailable = Number.isSafeInteger(invitation.item_version) && invitation.item_version > 0;
  return <article className="family-sharing__entry" aria-label="Pending invitation from another adult">
    <FamilyInvitationScopeReceipt invitation={invitation} direction="incoming" />
    {!exactVersionAvailable && <p role="alert" className="family-sharing__state is-error">The invitation has no captured item version. Refresh; this invitation cannot be accepted.</p>}
    <label className="family-sharing__check"><input type="checkbox" checked={acceptConfirmed} onChange={(event) => onAcceptConfirm(event.target.checked)} disabled={disabled || !exactVersionAvailable} /> <span>I accept this exact item version, scope, purpose, and expiry.</span></label>
    <button type="button" onClick={onAccept} disabled={disabled || !acceptConfirmed || !exactVersionAvailable}>Accept exact invitation</button>
    <label className="family-sharing__check"><input type="checkbox" checked={declineConfirmed} onChange={(event) => onDeclineConfirm(event.target.checked)} disabled={disabled} /> <span>I reviewed this exact invitation and decline it; no item access will be granted.</span></label>
    <button className="is-danger" type="button" onClick={onDecline} disabled={disabled || !declineConfirmed}>Decline exact invitation</button>
  </article>;
}

export function OutgoingFamilyInvitationCard({ invitation, cancelConfirmed, disabled, onCancelConfirm, onCancel }: {
  invitation: FamilySharingInvitation;
  cancelConfirmed: boolean;
  disabled: boolean;
  onCancelConfirm: (confirmed: boolean) => void;
  onCancel: () => void;
}) {
  return <article className="family-sharing__entry" aria-label="Pending invitation sent by this adult">
    <FamilyInvitationScopeReceipt invitation={invitation} direction="outgoing" />
    <label className="family-sharing__check"><input type="checkbox" checked={cancelConfirmed} onChange={(event) => onCancelConfirm(event.target.checked)} disabled={disabled} /> <span>I reviewed this exact recipient, item digest, purpose, and expiry; cancel before acceptance.</span></label>
    <button className="is-danger" type="button" onClick={onCancel} disabled={disabled || !cancelConfirmed}>Cancel pending invitation</button>
  </article>;
}

export function FamilySharedItemReadback({ item, grantState, onForget }: {
  item: FamilySharingItem;
  grantState: FamilySharingGrant["state"];
  onForget: () => void;
}) {
  const permissionEnded = grantState !== "active";
  return <div className="family-sharing__readback" aria-label="Previously read shared item">
    <strong>{permissionEnded ? "Cached wording hidden" : item.title}</strong>
    {!permissionEnded && <p>{item.body}</p>}
    <code>SHA-256 {item.content_sha256}</code>
    <small>{permissionEnded
      ? `Grant ${grantState}. Future BHG reads are denied. This local hide does not delete copies already received or held elsewhere.`
      : "This wording is held in this panel's current session. Removing it clears this view only; it does not erase copies elsewhere."}</small>
    <button type="button" onClick={onForget}>Remove this local view</button>
  </div>;
}

export function IncomingFamilyGrantActions({ grant, surrenderConfirmed, disabled, onRead, onSurrenderConfirm, onSurrender }: {
  grant: FamilySharingGrant;
  surrenderConfirmed: boolean;
  disabled: boolean;
  onRead: () => void;
  onSurrenderConfirm: (confirmed: boolean) => void;
  onSurrender: () => void;
}) {
  if (grant.state !== "active") return null;
  return <>
    <button type="button" onClick={onRead} disabled={disabled}>Read this exact item</button>
    <label className="family-sharing__check"><input type="checkbox" checked={surrenderConfirmed} onChange={(event) => onSurrenderConfirm(event.target.checked)} disabled={disabled} /> <span>I reviewed this exact share and want to end my future access. This cannot erase a copy already read.</span></label>
    <button className="is-danger" type="button" onClick={onSurrender} disabled={disabled || !surrenderConfirmed}>Stop future access</button>
  </>;
}

export function EndedFamilyGrantNotice({ grant, invitation, itemTitle, direction = "outgoing" }: {
  grant: FamilySharingGrant;
  invitation?: FamilySharingInvitation;
  itemTitle?: string;
  direction?: "outgoing" | "incoming";
}) {
  if (grant.state === "active") return null;
  const message = grant.state === "surrendered"
    ? direction === "incoming"
      ? "You ended your access. Future BHG reads are denied; any copy already read may still remain outside this panel."
      : "The recipient ended their own access. Future BHG reads are denied; any copy already read may remain with the recipient."
    : grant.state === "revoked"
      ? direction === "incoming"
        ? "The sharer revoked this exact grant. Future BHG reads are denied; this does not recall a copy already seen."
        : "You revoked this share. Future BHG reads are denied; this does not recall a copy already seen."
      : "This share expired. Future BHG reads are denied; this does not recall a copy already seen.";
  return <article className="family-sharing__entry" aria-label={`Ended share: ${grant.state}`}>
    <FamilyGrantPermissionReceipt grant={grant} invitation={invitation} itemTitle={itemTitle} />
    <p className="family-sharing__state">{message}</p>
  </article>;
}

export function FamilyRevokedRecipientDenialReceipt({ denial }: { denial: FamilyRevokedRecipientReadDenial }) {
  return <p role="status">The exact grant <code>{denial.grantID}</code> for item <code>{denial.itemID}</code> returned 404 after a fresh permission read at revision {denial.checkedRevision}. BHG denied this recipient read now. No item wording was displayed; this does not erase recipient-held copies.</p>;
}

export function FamilyRevokedRecipientAccessCheck({ grant, invitation, overview, overviewCurrent, busy, fetcher = fetch }: {
  grant: FamilySharingGrant;
  invitation?: FamilySharingInvitation;
  overview: FamilySharingOverview;
  overviewCurrent: boolean;
  busy: boolean;
  fetcher?: FetchLike;
}) {
  const [checking, setChecking] = useState(false);
  const [denial, setDenial] = useState<{
    receipt: FamilyRevokedRecipientReadDenial;
    overview: FamilySharingOverview;
    grant: FamilySharingGrant;
    invitation: FamilySharingInvitation | undefined;
  } | null>(null);
  const [error, setError] = useState<{
    message: string;
    overview: FamilySharingOverview;
    grant: FamilySharingGrant;
    invitation: FamilySharingInvitation | undefined;
  } | null>(null);
  useEffect(() => { setDenial(null); setError(null); }, [overview, grant, invitation, overviewCurrent]);
  if (grant.state !== "revoked") return null;
  const matches = overviewCurrent && familyRevokedRecipientPermissionMatchesCurrentOverview(grant, invitation, overview);
  const checked = denial?.receipt;
  const currentDenial = checked && denial.overview === overview && denial.grant === grant &&
    denial.invitation === invitation && matches && checked.grantID === grant.id && checked.itemID === grant.item_id &&
    checked.recipientAdultID === overview.adult_id && checked.recipientCompartmentID === overview.compartment_id &&
    checked.ownerCompartmentID === grant.compartment_id && checked.reviewedRevision === overview.revision &&
    checked.revokedAt === grant.revoked_at ? checked : null;
  const currentError = overviewCurrent && error?.overview === overview && error.grant === grant &&
    error.invitation === invitation ? error.message : "";
  async function check() {
    setChecking(true); setDenial(null); setError(null);
    try {
      const receipt = await verifyRevokedRecipientReadDenied(grant, invitation, overview, overviewCurrent, fetcher);
      setDenial({ receipt, overview, grant, invitation });
    } catch (cause) {
      setError({ message: cause instanceof Error ? cause.message : "The exact revoked-grant read denial could not be verified.",
        overview, grant, invitation });
    } finally {
      setChecking(false);
    }
  }
  return <section className="family-sharing__scope" aria-label="Revoked recipient access check">
    <strong>Current recipient permission: revoked</strong>
    <span>Synthetic recipient <code>{overview.adult_id}</code> · private compartment <code>{overview.compartment_id}</code></span>
    <span>Owner compartment <code>{grant.compartment_id}</code> · exact item <code>{grant.item_id}</code> · grant <code>{grant.id}</code></span>
    <button type="button" onClick={() => void check()} disabled={busy || checking || !matches}>Verify current BHG read denial</button>
    {!matches && <p role="alert">This revoked permission is not verified against the current recipient overview. Refresh before checking it.</p>}
    {currentError && <p role="alert">{currentError}</p>}
    {currentDenial && <FamilyRevokedRecipientDenialReceipt denial={currentDenial} />}
  </section>;
}

export function FamilyRecipientGrantCard({
  currentAdultID,
  overview,
  overviewCurrent,
  grant,
  invitation,
  item,
  nowMs,
  readError,
  surrenderConfirmed,
  busy,
  onRead,
  onSurrenderConfirm,
  onSurrender,
  onCopyCleared,
  onGrantEnded,
}: {
  currentAdultID: string;
  overview: FamilySharingOverview;
  overviewCurrent: boolean;
  grant: FamilySharingGrant;
  invitation?: FamilySharingInvitation;
  item?: FamilySharingItem;
  nowMs: number;
  readError?: string;
  surrenderConfirmed: boolean;
  busy: boolean;
  onRead: () => void;
  onSurrenderConfirm: (confirmed: boolean) => void;
  onSurrender: () => void;
  onCopyCleared: (scope: FamilyRecipientPanelCopyClearScope) => void | Promise<void>;
  onGrantEnded: (grant: FamilySharingGrant) => void | Promise<void>;
}) {
  const expiryReached = familyGrantExpiryReached(grant, nowMs);
  const itemIsCurrent = familyRecipientReadbackIsCurrent(grant, invitation, item, overview, overviewCurrent, nowMs);
  return <article className="family-sharing__entry">
    {grant.state === "active"
      ? <FamilyGrantPermissionReceipt grant={grant} invitation={invitation} itemTitle={invitation?.item_title} />
      : <EndedFamilyGrantNotice grant={grant} invitation={invitation} itemTitle={invitation?.item_title} direction="incoming" />}
    <FamilyRevokedRecipientAccessCheck grant={grant} invitation={invitation} overview={overview} overviewCurrent={overviewCurrent} busy={busy} />
    <IncomingFamilyGrantActions
      grant={grant}
      surrenderConfirmed={surrenderConfirmed}
      disabled={busy || !overviewCurrent || expiryReached}
      onRead={onRead}
      onSurrenderConfirm={onSurrenderConfirm}
      onSurrender={onSurrender}
    />
    {((item && !itemIsCurrent) || (grant.state === "active" && expiryReached)) &&
      <FamilyRecipientCachedContentNotice grant={grant} overviewCurrent={overviewCurrent} expiryReached={expiryReached} />}
    {readError && <p role="alert" className="family-sharing__state is-error">{readError}</p>}
    <FamilyRecipientSourceCitationReceipt item={item} grant={grant} invitation={invitation}
      overview={overview} overviewCurrent={overviewCurrent} nowMs={nowMs} />
    {shouldRenderFamilySharingCopyDisposition(grant, invitation, item, overviewCurrent, expiryReached, itemIsCurrent) &&
      invitation && <Suspense fallback={<p className="family-sharing__state" role="status">Loading exact-copy controls…</p>}>
        <FamilySharingCopyDispositionRehearsal
          currentAdultID={currentAdultID}
          recipientCompartmentID={overview.compartment_id}
          overviewRevision={overview.revision}
          overviewCurrent={overviewCurrent}
          grant={grant}
          invitation={invitation}
          existingPanelCopy={item ?? null}
          onCopyCleared={onCopyCleared}
          onGrantEnded={onGrantEnded}
        />
      </Suspense>}
  </article>;
}

export function FamilySharingPanel() {
  const [overview, setOverview] = useState<FamilySharingOverview | null>(null);
  const [overviewCurrent, setOverviewCurrent] = useState(false);
  const [phase, setPhase] = useState<"loading" | "ready" | "blocked">("loading");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [syntheticConfirmed, setSyntheticConfirmed] = useState(false);
  const [selectedItemID, setSelectedItemID] = useState("");
  const [recipientAdultID, setRecipientAdultID] = useState("");
  const [purpose, setPurpose] = useState("");
  const [expiresInSeconds, setExpiresInSeconds] = useState(3600);
  const [shareConfirmed, setShareConfirmed] = useState(false);
  const shareScopeGeneration = useRef(0);
  const shareConfirmationGeneration = useRef(-1);
  const renderedShareScopeGeneration = shareScopeGeneration.current;
  const [reviewedShareItem, setReviewedShareItem] = useState<FamilySharingItem | null>(null);
  const [readItems, setReadItems] = useState<Record<string, FamilySharingItem>>({});
  const readItemsRef = useRef(readItems);
  readItemsRef.current = readItems;
  const recipientReadAuthority = useRef({ overview, overviewCurrent });
  // Old button callbacks must consult the latest recipient permission, not their render's grant.
  recipientReadAuthority.current = { overview, overviewCurrent };
  const [familyTimeNow, setFamilyTimeNow] = useState(() => Date.now());
  const [readErrors, setReadErrors] = useState<Record<string, string>>({});
  const [acceptConfirmed, setAcceptConfirmed] = useState<Record<string, boolean>>({});
  const [declineConfirmed, setDeclineConfirmed] = useState<Record<string, boolean>>({});
  const [cancelConfirmed, setCancelConfirmed] = useState<Record<string, boolean>>({});
  const [revokeConfirmed, setRevokeConfirmed] = useState<Record<string, boolean>>({});
  const [surrenderConfirmed, setSurrenderConfirmed] = useState<Record<string, boolean>>({});
  const [deviceLabel, setDeviceLabel] = useState("Synthetic workstation A");
  const [deviceRegistrationConfirmed, setDeviceRegistrationConfirmed] = useState(false);
  const [selectedDeviceID, setSelectedDeviceID] = useState("");
  const [deviceBatches, setDeviceBatches] = useState<Record<string, FamilyDeviceSyncBatch>>({});
  const [deviceAppliedBatches, setDeviceAppliedBatches] = useState<Record<string, FamilyDeviceAppliedBatch>>({});
  const [deviceSessionItems, setDeviceSessionItems] = useState<Record<string, Record<string, FamilySharingItem>>>({});
  const deviceSessionItemsRef = useRef(deviceSessionItems);
  deviceSessionItemsRef.current = deviceSessionItems;
  const [deviceRevokeConfirmed, setDeviceRevokeConfirmed] = useState<Record<string, boolean>>({});
  const [deviceRevokeIntent, setDeviceRevokeIntent] = useState<FamilyDeviceRevokeIntent | null>(() =>
    readFamilyDeviceRevokeIntent(browserFamilySessionStorage()));
  const [syncItemID, setSyncItemID] = useState("");
  const [syncBaseVersion, setSyncBaseVersion] = useState(1);
  const [syncTitle, setSyncTitle] = useState("");
  const [syncBody, setSyncBody] = useState("");
  const [syncConfirmed, setSyncConfirmed] = useState(false);
  const [syncConflict, setSyncConflict] = useState<FamilyDeviceSyncConflict | null>(null);
  const [syncConflictReview, setSyncConflictReview] = useState<{ item: FamilySharingItem; checkpoint: FamilyDeviceSyncConflictCheckpoint } | null>(null);
  const [syncConflictReviewConfirmed, setSyncConflictReviewConfirmed] = useState(false);
  const [syncReadyCheckpoint, setSyncReadyCheckpoint] = useState<FamilyDeviceSyncConflictCheckpoint | null>(null);
  const [syncUnknownOutcome, setSyncUnknownOutcome] = useState<FamilyDeviceSyncSubmission | null>(null);
  const [syncReplayConfirmed, setSyncReplayConfirmed] = useState(false);
  const [syncRecoveryDraft, setSyncRecoveryDraft] = useState<RememberedFamilyDeviceSyncOperation | null>(null);
  const [syncRecoveryReview, setSyncRecoveryReview] = useState<FamilyDeviceSyncReloadRecoveryAssessment | null>(null);
  const [syncRecoveredReceipt, setSyncRecoveredReceipt] = useState<FamilyDeviceSyncOperationReceipt | null>(null);
  const [syncRecoveredItem, setSyncRecoveredItem] = useState<FamilySharingItem | null>(null);
  const [syncSessionRecoveryAvailable, setSyncSessionRecoveryAvailable] = useState(true);
  const syncRecoveryCheckedAdult = useRef("");
  const [batchAckConfirmed, setBatchAckConfirmed] = useState<Record<string, boolean>>({});

  useEffect(() => {
    const nextExpiry = overview?.incoming_grants
      .filter((grant) => grant.state === "active")
      .map((grant) => Date.parse(grant.expires_at))
      .filter((expiresAt) => Number.isFinite(expiresAt) && expiresAt > familyTimeNow)
      .sort((left, right) => left - right)[0];
    if (nextExpiry === undefined) return;
    const timer = setTimeout(() => setFamilyTimeNow(Date.now()), Math.max(0, nextExpiry - Date.now() + 1));
    return () => clearTimeout(timer);
  }, [overview, familyTimeNow]);

  function updateReadItems(update: (current: Record<string, FamilySharingItem>) => Record<string, FamilySharingItem>) {
    const next = update(readItemsRef.current);
    readItemsRef.current = next;
    setReadItems(next);
  }

  function invalidateShareReview() {
    shareScopeGeneration.current += 1;
    shareConfirmationGeneration.current = -1;
    setShareConfirmed(false);
  }

  async function refresh(
    preserveSyncDraft = Boolean(syncConflict || syncUnknownOutcome || syncRecoveryDraft || syncRecoveredReceipt),
    readbackOverview?: FamilySharingOverview,
  ): Promise<boolean> {
    invalidateShareReview();
    setBusy("refresh");
    setOverviewCurrent(false);
    recipientReadAuthority.current = { overview: recipientReadAuthority.current.overview, overviewCurrent: false };
    setError("");
    setNotice("");
    try {
      const next = readbackOverview ?? await loadFamilySharingOverview();
      const refreshedAt = Date.now();
      const pendingDeviceRevoke = readFamilyDeviceRevokeIntent(browserFamilySessionStorage());
      if (pendingDeviceRevoke && (pendingDeviceRevoke.adultID !== next.adult_id ||
        pendingDeviceRevoke.compartmentID !== next.compartment_id)) {
        clearFamilyDeviceRevokeIntent(browserFamilySessionStorage());
        setDeviceRevokeIntent(null);
      } else {
        setDeviceRevokeIntent(pendingDeviceRevoke);
      }
      setOverview(next);
      recipientReadAuthority.current = { overview: next, overviewCurrent: true };
      setFamilyTimeNow(refreshedAt);
      updateReadItems((current) => retainFamilyRecipientReadbacksForCurrentOverview(current, next, refreshedAt));
      let rememberedOperationForLookup: RememberedFamilyDeviceSyncOperation | null = null;
      const ownerChanged = syncRecoveryCheckedAdult.current !== next.adult_id;
      setDeviceBatches((current) => ownerChanged ? {} : Object.fromEntries(Object.entries(current).filter(([deviceID, batch]) => {
        const device = next.devices.find((candidate) => candidate.id === deviceID && candidate.adult_id === next.adult_id &&
          candidate.compartment_id === next.compartment_id);
        return device && familyDevicePendingBatchMatches(device, batch, next.sync_cursor);
      })));
      setDeviceAppliedBatches((current) => ownerChanged ? {} : Object.fromEntries(Object.entries(current).filter(([deviceID, applied]) => {
        const device = next.devices.find((candidate) => candidate.id === deviceID && candidate.adult_id === next.adult_id &&
          candidate.compartment_id === next.compartment_id);
        return device && applied.adultID === next.adult_id && applied.compartmentID === next.compartment_id &&
          applied.deviceID === device.id && device.cursor >= applied.nextCursor;
      })));
      setBatchAckConfirmed({});
      setSyncConflictReviewConfirmed(false);
      setSyncReadyCheckpoint(null);
      setSyncConfirmed(false);
      setDeviceRevokeConfirmed({});
      if (ownerChanged) {
        syncRecoveryCheckedAdult.current = next.adult_id;
        updateReadItems(() => ({}));
        deviceSessionItemsRef.current = {};
        setDeviceSessionItems({});
        setReadErrors({});
        setSyncRecoveryDraft(null);
        setSyncRecoveryReview(null);
        setSyncRecoveredReceipt(null);
        setSyncRecoveredItem(null);
        setSyncUnknownOutcome(null);
        setSyncReplayConfirmed(false);
        setSyncConflict(null);
        setSyncConflictReview(null);
        setSyncConflictReviewConfirmed(false);
        setSyncSessionRecoveryAvailable(true);
        rememberedOperationForLookup = readRememberedFamilyDeviceSyncOperation(browserFamilySessionStorage(), next.adult_id);
      } else {
        const retainedDeviceItems = Object.fromEntries(Object.entries(deviceSessionItemsRef.current).filter(([deviceID]) =>
          next.devices.some((device) => device.id === deviceID && device.adult_id === next.adult_id &&
            device.compartment_id === next.compartment_id && device.state === "active")));
        deviceSessionItemsRef.current = retainedDeviceItems;
        setDeviceSessionItems(retainedDeviceItems);
      }
      setSelectedItemID((current) => next.items.some((item) => item.id === current) ? current : next.items[0]?.id ?? "");
      setReviewedShareItem((current) => isReviewedFamilyItemCurrent(current, next.items.find((item) => item.id === current?.id)) ? current : null);
      const selectedPassport = next.items.find((item) => item.id === syncItemID) ?? next.items[0];
      setSelectedDeviceID((current) => !ownerChanged && next.devices.some((device) => device.id === current && device.state === "active")
        ? current : next.devices.find((device) => device.state === "active")?.id ?? "");
      if (preserveSyncDraft && !ownerChanged) {
        setSyncItemID(syncItemID);
      } else {
        setSyncItemID(selectedPassport?.id ?? "");
        setSyncBaseVersion(selectedPassport?.version ?? 1);
        setSyncTitle(selectedPassport?.title ?? "");
        setSyncBody("");
        setSyncConflict(null);
        setSyncConflictReview(null);
        setSyncConflictReviewConfirmed(false);
        setSyncUnknownOutcome(null);
        setSyncReplayConfirmed(false);
      }
      if (rememberedOperationForLookup) {
        const remembered = rememberedOperationForLookup;
        setSyncRecoveryDraft(remembered);
        setSelectedDeviceID(remembered.deviceID);
        setSyncItemID(remembered.itemID);
        setSyncBaseVersion(remembered.baseVersion);
        setSyncTitle(remembered.title);
        setSyncBody(remembered.body);
        setSyncConfirmed(false);
        const device = next.devices.find((candidate) => candidate.id === remembered.deviceID && candidate.adult_id === next.adult_id);
        if (!device) {
          setError("The remembered operation belongs to a device record that is not in this adult's current service state. No sync was retried.");
        } else if (remembered.compartmentID && device.compartment_id !== remembered.compartmentID) {
          setError("The remembered operation belongs to a different compartment than this device's current service record. No receipt lookup or sync replay was sent.");
        } else {
          setNotice("Read the current service checkpoint and exact operation receipt below. No sync will be resent automatically.");
        }
      }
      setPhase("ready");
      setOverviewCurrent(true);
      return true;
    } catch (cause) {
      setOverview(null);
      setOverviewCurrent(false);
      recipientReadAuthority.current = { overview: null, overviewCurrent: false };
      setPhase("blocked");
      setError(familyError(cause));
      return false;
    } finally {
      setBusy("");
    }
  }

  useEffect(() => { void refresh(); }, []);

  async function run(action: string, operation: () => Promise<void>) {
    if (busy) return;
    if (familySharingActionChangesOverview(action)) setOverviewCurrent(false);
    setBusy(action);
    setError("");
    setNotice("");
    try {
      await operation();
    } catch (cause) {
      setError(familyError(cause));
    } finally {
      setBusy("");
    }
  }

  async function createItem() {
    const item = await createSyntheticFamilyItem(title, body, syntheticConfirmed);
    setTitle("");
    setBody("");
    setSyntheticConfirmed(false);
    const refreshed = await refresh();
    setNotice(refreshed
      ? `Saved ${item.title} in this adult's service-owned synthetic store candidate. Device pairing remains unqualified.`
      : "BHG returned a save receipt, but the current compartment list could not be reloaded. Refresh before repeating the save.");
  }

  async function createInvite() {
    if (!shareConfirmed || renderedShareScopeGeneration !== shareScopeGeneration.current ||
      shareConfirmationGeneration.current !== renderedShareScopeGeneration) {
      throw new FamilySharingError(409, "The recipient, item, purpose, expiry, or owner overview changed after share review. Confirm the current exact invitation scope before sending.");
    }
    const selectedSummary = overview?.items.find((item) => item.id === selectedItemID);
    if (!selectedSummary || !isReviewedFamilyItemCurrent(reviewedShareItem, selectedSummary)) {
      throw new FamilySharingError(409, "Read and review the current item wording before creating an invitation.");
    }
    let invitation: FamilySharingInvitation;
    try {
      invitation = await createExactFamilyInvitation(
        overview?.adult_id ?? "", recipientAdultID, selectedSummary, reviewedShareItem, purpose, expiresInSeconds, shareConfirmed,
      );
    } catch (cause) {
      if (cause instanceof FamilySharingError && cause.status === 409) {
        setReviewedShareItem(null);
        invalidateShareReview();
      }
      throw cause;
    }
    setRecipientAdultID("");
    setPurpose("");
    invalidateShareReview();
    const refreshed = await refresh();
    setNotice(refreshed
      ? `Invitation ${invitation.id} is pending. The recipient must accept it from their own authenticated session.`
      : "BHG returned an invitation receipt, but the current list could not be reloaded. Refresh before repeating this invitation.");
  }

  async function reviewShareItem() {
    const selectedSummary = overview?.items.find((item) => item.id === selectedItemID);
    if (!selectedSummary) throw new FamilySharingError(404, "Select a saved item before reviewing its wording.");
    const item = await readOwnedFamilyItem(selectedSummary);
    setReviewedShareItem(item);
    invalidateShareReview();
    setNotice(`Reviewed ${item.title}, version ${item.version}, digest ${item.content_sha256}. Confirm the recipient, purpose, scope, and expiry before creating the invite.`);
  }

  async function acceptInvite(invitation: FamilySharingInvitation) {
    let grant: FamilySharingGrant;
    try {
      grant = await acceptExactFamilyInvitation(invitation, acceptConfirmed[invitation.id] === true);
    } catch (cause) {
      await refreshFamilyStateAfterConflict(cause);
      throw cause;
    }
    setAcceptConfirmed((current) => ({ ...current, [invitation.id]: false }));
    const refreshed = await refresh();
    setNotice(refreshed
      ? `Accepted one item-read grant for ${grant.expires_at}. It does not authorize compartment listing.`
      : "BHG returned an acceptance receipt, but the current list could not be reloaded. Refresh before repeating acceptance.");
  }

  async function declineInvite(invitation: FamilySharingInvitation) {
    let declined: FamilySharingInvitation;
    try {
      declined = await declineExactFamilyInvitation(invitation, declineConfirmed[invitation.id] === true);
    } catch (cause) {
      await refreshFamilyStateAfterConflict(cause);
      throw cause;
    }
    setDeclineConfirmed((current) => ({ ...current, [invitation.id]: false }));
    const refreshed = await refresh();
    setNotice(refreshed
      ? `Declined invitation ${declined.id}. No grant was created.`
      : "BHG returned a decline receipt, but the current invitation list could not be reloaded. Refresh before continuing.");
  }

  async function cancelInvite(invitation: FamilySharingInvitation) {
    let cancelled: FamilySharingInvitation;
    try {
      cancelled = await cancelExactFamilyInvitation(invitation, cancelConfirmed[invitation.id] === true);
    } catch (cause) {
      await refreshFamilyStateAfterConflict(cause);
      throw cause;
    }
    setCancelConfirmed((current) => ({ ...current, [invitation.id]: false }));
    const refreshed = await refresh();
    setNotice(refreshed
      ? `Cancelled invitation ${cancelled.id}. No grant was created.`
      : "BHG returned a cancellation receipt, but the current invitation list could not be reloaded. Refresh before continuing.");
  }

  async function refreshFamilyStateAfterConflict(cause: unknown) {
    if (cause instanceof FamilySharingError && (cause.status === 409 || cause.status === 410)) {
      await refresh();
    }
  }

  async function revokeGrant(grant: FamilySharingGrant) {
    try {
      if (!overview || !overviewCurrent) throw new FamilySharingError(409, "Refresh the current permission overview before revoking this exact grant.");
      const invitation = invitationForGrant(overview, grant);
      const resolution = await revokeExactFamilyGrantWithReadback(
        grant,
        invitation,
        overview.revision,
        revokeConfirmed[grant.id] === true,
        fetch,
      );
      if (resolution.state === "receipt_verified") {
        if (!await refresh(undefined, resolution.overview)) {
          throw new FamilySharingError(0, "The exact revocation receipt matched the fresh overview, but the panel could not apply that state. Refresh before another action.");
        }
        setNotice(`Revocation receipt for grant ${resolution.receipt.id} matches the fresh permission overview. Future BHG reads are denied; it cannot erase a copy the recipient already saw.`);
      } else if (resolution.state === "current_state_verified") {
        if (!await refresh(undefined, resolution.overview)) {
          throw new FamilySharingError(0, "The latest overview showed the exact grant revoked, but the panel could not apply that current state. No operation receipt was received; refresh before another action.");
        }
        setNotice(`The revoke response was unavailable and no operation receipt was received. A fresh overview at revision ${resolution.overview.revision} shows exact grant ${resolution.grant.id} revoked at ${resolution.grant.revoked_at}. This is current-state readback only, not proof which request revoked it.`);
      } else {
        if (resolution.overview) {
          if (!await refresh(undefined, resolution.overview)) {
            setError(`${resolution.message} The current overview could not be applied.`);
            return;
          }
        } else {
          setOverview(null);
          setOverviewCurrent(false);
          setPhase("blocked");
          updateReadItems(() => ({}));
          setReadErrors({});
        }
        setError(resolution.message);
      }
    } catch (cause) {
      // A denied or uncertain response is followed only by a read-only current-state refresh.
      await refresh();
      throw cause;
    } finally {
      // A fresh overview is a new decision point even when the write result was uncertain.
      setRevokeConfirmed((current) => ({ ...current, [grant.id]: false }));
    }
  }

  async function surrenderGrant(grant: FamilySharingGrant) {
    let receipt: FamilySharingGrant;
    try {
      receipt = await surrenderExactFamilyGrant(grant, surrenderConfirmed[grant.id] === true);
    } catch (cause) {
      await refreshFamilyStateAfterConflict(cause);
      throw cause;
    }
    setSurrenderConfirmed((current) => ({ ...current, [grant.id]: false }));
    const refreshed = await refresh();
    setNotice(refreshed
      ? `You ended your access to ${receipt.item_id}. Future BHG reads are denied; a copy already read may still remain in this panel or elsewhere.`
      : "BHG returned a surrender receipt, but the current list could not be reloaded. Refresh before assuming the access state is current.");
  }

  async function readItem(grant: FamilySharingGrant) {
    const currentAuthority = recipientReadAuthority.current;
    const currentOverview = currentAuthority.overview;
    const invitation = currentOverview ? invitationForGrant(currentOverview, grant) : undefined;
    if (busy) return;
    if (!currentOverview || !currentAuthority.overviewCurrent ||
      !familyRecipientReadPermissionMatchesCurrentOverview(grant, invitation, currentOverview) ||
      familyGrantExpiryReached(grant, Date.now())) {
      updateReadItems((current) => {
        const next = { ...current };
        delete next[grant.id];
        return next;
      });
      setReadErrors((current) => ({ ...current, [grant.id]: "The current exact grant is unverified or expired. Refresh before requesting this item again." }));
      return;
    }
    setBusy(`read:${grant.id}`);
    setOverviewCurrent(false);
    recipientReadAuthority.current = { overview: currentOverview, overviewCurrent: false };
    setError("");
    setReadErrors((current) => ({ ...current, [grant.id]: "" }));
    try {
      const item = await readGrantedFamilyItemWithPermissionRecheck(
        grant,
        invitation,
        fetch,
        () => loadFamilySharingOverview(fetch),
        (current) => {
          const refreshedAt = Date.now();
          setOverview(current);
          setFamilyTimeNow(refreshedAt);
          setOverviewCurrent(true);
          recipientReadAuthority.current = { overview: current, overviewCurrent: true };
          updateReadItems((readbacks) => retainFamilyRecipientReadbacksForCurrentOverview(readbacks, current, refreshedAt));
        },
      );
      updateReadItems((current) => ({ ...current, [grant.id]: item }));
    } catch (cause) {
      if (cause instanceof FamilySharingError && cause.permissionStateUnknown) {
        setOverview(null);
        setPhase("blocked");
        setError(familyError(cause));
      }
      updateReadItems((current) => {
        const next = { ...current };
        delete next[grant.id];
        return next;
      });
      setReadErrors((current) => ({ ...current, [grant.id]: familyError(cause) }));
    } finally {
      setBusy("");
    }
  }

  async function clearExactRecipientPanelCopy(
    grant: FamilySharingGrant,
    invitation: FamilySharingInvitation,
    scope: FamilyRecipientPanelCopyClearScope,
  ) {
    if (!overview) throw new FamilySharingError(409, "The current adult profile is unavailable; no panel copy was cleared.");
    const current = await loadFamilySharingOverview();
    if (!familyRecipientCopyClearReviewMatchesCurrentOverview(current, overview.adult_id, grant, invitation, scope)) {
      throw new FamilySharingError(409, "The recipient compartment, invitation, item version, grant, or reviewed revision changed. No panel copy was cleared; refresh and review again.");
    }
    const next = forgetExactFamilyRecipientPanelCopy(readItemsRef.current, current.adult_id, current.compartment_id,
      current.revision, grant, invitation, scope);
    setOverview(current);
    setOverviewCurrent(true);
    updateReadItems(() => next);
    setReadErrors((current) => {
      const errors = { ...current };
      delete errors[grant.id];
      return errors;
    });
    setNotice(`Cleared this exact shared item from the current panel session for grant ${grant.id}. Secure erasure is not claimed or verified.`);
  }

  async function registerDevice() {
    const device = await registerSyntheticFamilyDevice(deviceLabel, deviceRegistrationConfirmed);
    setDeviceRegistrationConfirmed(false);
    const refreshed = await refresh();
    if (refreshed) setSelectedDeviceID(device.id);
    setNotice(refreshed
      ? `${device.label} is registered as a synthetic service record. It does not prove a phone, hardware key, or separately authenticated device.`
      : "BHG returned a synthetic device receipt, but its list could not be reloaded. Refresh before registering it again.");
  }

  async function pullDeviceChanges(device: FamilySharingDevice) {
    const batch = await loadSyntheticFamilyDeviceChanges(device);
    setDeviceBatches((current) => ({ ...current, [device.id]: batch }));
    setBatchAckConfirmed((current) => ({ ...current, [device.id]: false }));
    setNotice(`Received ${batch.events.length} event(s) for ${device.label} through cursor ${batch.next_cursor}. Review the item IDs, versions, and digests before acknowledging.`);
  }

  async function acknowledgeDeviceBatch(device: FamilySharingDevice) {
    const batch = deviceBatches[device.id];
    if (!batch) throw new FamilySharingError(400, "Pull and review a batch before acknowledging it.");
    let acknowledged: FamilyDeviceSyncAckResult;
    try {
      acknowledged = await applyReviewedFamilyDeviceBatchAndAcknowledge(
        deviceSessionItemsRef.current[device.id] ?? {}, device, batch, batchAckConfirmed[device.id] === true,
        (applied) => {
          const nextSessionItems = { ...deviceSessionItemsRef.current, [device.id]: applied };
          deviceSessionItemsRef.current = nextSessionItems;
          setDeviceSessionItems(nextSessionItems);
        });
    } catch (cause) {
      setBatchAckConfirmed((current) => ({ ...current, [device.id]: false }));
      if (cause instanceof FamilySharingError && (cause.status === 409 || cause.status === 410)) {
        setDeviceBatches((current) => {
          const next = { ...current };
          delete next[device.id];
          return next;
        });
      }
      throw cause;
    }
    const applied = familyDeviceAppliedBatchReceipt(device, batch, acknowledged);
    setDeviceAppliedBatches((current) => ({ ...current, [device.id]: applied }));
    setDeviceBatches((current) => {
      const next = { ...current };
      delete next[device.id];
      return next;
    });
    setBatchAckConfirmed((current) => ({ ...current, [device.id]: false }));
    const refreshed = await refresh();
    setNotice(refreshed
      ? `${device.label} applied the reviewed events to this browser session's synthetic device item map, then ${acknowledged.replayed ? "recovered the prior read-only receipt for" : "acknowledged"} exact batch ${batch.batch_sha256.slice(0, 12)} through cursor ${acknowledged.receipt.next_cursor}. The current device cursor is ${acknowledged.device.cursor}. No installed paired phone copy was changed or verified.`
      : "The reviewed batch was applied to this browser session's synthetic device item map and BHG returned an acknowledgement, but the current device list could not be reloaded.");
  }

  async function readRecoveredDeviceSyncItem() {
    const receipt = syncRecoveredReceipt;
    if (!receipt || !overview) throw new FamilySharingError(400, "Read a committed receipt before requesting its current item.");
    const device = overview.devices.find((candidate) => candidate.id === receipt.device_id && candidate.adult_id === overview.adult_id);
    if (!device) throw new FamilySharingError(404, "The receipt's item is not available to this adult session.");
    const current = await readLatestOwnedFamilyItem(device.compartment_id, receipt.item_id);
    if (current.version < receipt.item_version || (current.version === receipt.item_version && current.content_sha256 !== receipt.content_sha256)) {
      throw new FamilySharingError(502, "The current owner item is older than or differs from the committed operation receipt.");
    }
    setSyncRecoveredItem(current);
    setNotice(`Read the current owner item at version ${current.version}. The service receipt remains tied to version ${receipt.item_version}.`);
  }

  async function pushDeviceItemVersion() {
    const pending = syncUnknownOutcome;
    const recovery = syncRecoveryDraft;
    if (pending && !syncReplayConfirmed) throw new FamilySharingError(400, "Review and confirm the exact pending operation before reconciling it.");
    if (recovery && (!syncConfirmed || !recovery.draftAvailable && (!syncTitle.trim() || !syncBody.trim()))) {
      throw new FamilySharingError(400, "Review the exact saved draft or re-enter the earlier wording, then confirm before retrying the remembered operation.");
    }
    let operationOverview = overview;
    if (!pending && !recovery && syncReadyCheckpoint) {
      operationOverview = await loadFamilySharingOverview();
      setOverview(operationOverview);
      if (selectedDeviceID !== syncReadyCheckpoint.deviceID || syncItemID !== syncReadyCheckpoint.itemID ||
        syncBaseVersion !== syncReadyCheckpoint.itemVersion ||
        !familyDeviceSyncConflictCheckpointMatches(syncReadyCheckpoint, operationOverview)) {
        setSyncConflict({ adultID: syncReadyCheckpoint.adultID, compartmentID: syncReadyCheckpoint.compartmentID,
          deviceID: syncReadyCheckpoint.deviceID, itemID: syncReadyCheckpoint.itemID,
          attemptedBaseVersion: syncReadyCheckpoint.itemVersion,
          serviceRevision: syncReadyCheckpoint.serviceRevision, syncCursor: syncReadyCheckpoint.syncCursor,
          deviceCursor: syncReadyCheckpoint.deviceCursor });
        setSyncReadyCheckpoint(null);
        setSyncConfirmed(false);
        setSyncConflictReview(null);
        throw new FamilySharingError(409, "The reviewed owner revision, sync cursor, device cursor, or item version changed. No new sync was sent; read current state and review again.");
      }
    }
    if (recovery) {
      const reviewed = syncRecoveryReview;
      if (!reviewed || reviewed.state !== "needs_review" || reviewed.operation_id !== recovery.operationID ||
        reviewed.request_dispatched !== false || !reviewed.current_scope_matches || !reviewed.replay_scope_matches ||
        reviewed.blockers.length !== 0 || reviewed.receipt !== null) {
        setSyncConfirmed(false);
        throw new FamilySharingError(409, "Read and confirm the exact current device, compartment, item, and service checkpoint before retrying this operation.");
      }
      operationOverview = await loadFamilySharingOverview();
      setOverview(operationOverview);
      const sameReviewedScope = familyDeviceSyncRecoveryScopeStillMatches(reviewed, recovery, operationOverview);
      if (!sameReviewedScope) {
        setSyncRecoveryReview(null);
        setSyncConfirmed(false);
        setError("The service checkpoint, device, compartment, or Passport item changed after review. No sync retry was sent; read the current checkpoint and review again.");
        return;
      }
      try {
        const currentDevice = operationOverview.devices.find((candidate) => candidate.id === recovery.deviceID && candidate.adult_id === recovery.adultID)!;
        const committed = await readSyntheticFamilyDeviceSyncReceipt(currentDevice, recovery.operationID, recovery.itemID, recovery.baseVersion);
        clearRememberedFamilyDeviceSyncOperation(browserFamilySessionStorage());
        setSyncRecoveredReceipt(committed);
        setSyncRecoveredItem(null);
        setSyncRecoveryDraft(null);
        setSyncRecoveryReview(null);
        setSyncConfirmed(false);
        setSyncTitle("");
        setSyncBody("");
        setNotice("The exact operation already has a committed receipt. No replay was sent; read the current item separately if needed.");
        return;
      } catch (cause) {
        if (!(cause instanceof FamilySharingError) || cause.status !== 404) throw cause;
      }
    }
    const operationReference = pending ?? recovery;
    const deviceID = pending?.deviceID ?? recovery?.deviceID ?? selectedDeviceID;
    const device = operationOverview?.devices.find((candidate) => candidate.id === deviceID && (!recovery || candidate.adult_id === recovery.adultID));
    if (!device || device.adult_id !== operationOverview?.adult_id) {
      throw new FamilySharingError(404, "This operation's device is not available to the current adult session.");
    }
    const expectedCompartment = pending?.compartmentID ?? recovery?.compartmentID ?? "";
    if (operationReference && ((expectedCompartment && device.compartment_id !== expectedCompartment) || device.adult_id !== operationOverview?.adult_id)) {
      setSyncReplayConfirmed(false);
      setError("The pending operation no longer matches the selected adult compartment. No reconciliation request was sent; its original result remains unknown.");
      setNotice("Refresh the authenticated adult and device records. Do not create a new operation from this pending request.");
      return;
    }
    const syncItem = pending?.itemID ?? recovery?.itemID ?? syncItemID;
    if (operationReference) {
      try {
        const receipt = await readSyntheticFamilyDeviceSyncReceipt(device, operationReference.operationID, syncItem, operationReference.baseVersion);
        clearRememberedFamilyDeviceSyncOperation(browserFamilySessionStorage());
        setSyncRecoveredReceipt(receipt);
        setSyncRecoveredItem(null);
        setSyncRecoveryDraft(null);
        setSyncRecoveryReview(null);
        setSyncUnknownOutcome(null);
        setSyncReplayConfirmed(false);
        setSyncTitle("");
        setSyncBody("");
        setSyncConfirmed(false);
        setNotice("The service already has a committed receipt for this exact operation. No replay was sent; read the current item separately if needed.");
        return;
      } catch (cause) {
        if (!(cause instanceof FamilySharingError) || cause.status !== 404) throw cause;
        if (device.state !== "active") {
          setSyncReplayConfirmed(false);
          setSyncConfirmed(false);
          setError("No committed receipt is visible, and this device is no longer active. No sync retry was sent.");
          return;
        }
      }
    }
    if (device.state !== "active") throw new FamilySharingError(410, "This synthetic device is no longer active; no new sync was sent.");
    const summary = operationOverview?.items.find((item) => item.id === syncItem);
    if (operationReference) {
      const replayScope: FamilyDeviceSyncReplayScope = {
        adultID: recovery?.adultID ?? operationOverview?.adult_id,
        deviceID: operationReference.deviceID,
        compartmentID: operationReference.compartmentID || device.compartment_id,
        itemID: operationReference.itemID,
      };
      if (!shouldReplayFamilyDeviceSyncOperation(
        null,
        replayScope,
        operationOverview?.adult_id ?? "",
        device,
        summary,
        pending ? syncReplayConfirmed : syncConfirmed,
      )) {
        setSyncReplayConfirmed(false);
        setSyncConfirmed(false);
        setError("The exact item is no longer in this active adult and device compartment. No replay was sent.");
        return;
      }
    } else if (!summary || summary.compartment_id !== device.compartment_id) {
      throw new FamilySharingError(404, "Select one exact Passport item from this adult's active device compartment before syncing.");
    }
    const submission: FamilyDeviceSyncSubmission = pending ?? {
      operationID: recovery?.operationID ?? freshFamilySyncOperationID(),
      deviceID: device.id,
      compartmentID: device.compartment_id,
      itemID: recovery?.itemID ?? syncItemID,
      baseVersion: recovery?.baseVersion ?? syncBaseVersion,
      title: recovery?.draftAvailable ? recovery.title : syncTitle.trim(),
      body: recovery?.draftAvailable ? recovery.body : syncBody.trim(),
    };
    const rememberedOperation: RememberedFamilyDeviceSyncOperation = {
      adultID: operationOverview!.adult_id,
      deviceID: device.id,
      compartmentID: device.compartment_id,
      operationID: submission.operationID,
      itemID: submission.itemID,
      baseVersion: submission.baseVersion,
      title: submission.title,
      body: submission.body,
      draftAvailable: true,
    };
    if (!rememberFamilyDeviceSyncOperation(browserFamilySessionStorage(), rememberedOperation)) {
      setSyncSessionRecoveryAvailable(false);
      throw new FamilySharingError(0, "This browser could not retain the operation reference in this tab. No sync was sent; enable session storage and retry.");
    }
    setSyncSessionRecoveryAvailable(true);
    let result: FamilyDeviceSyncResult;
    try {
      result = await pushSyntheticFamilyItemVersion(
        device, submission.operationID, submission.itemID, submission.baseVersion, submission.title, submission.body,
        pending ? syncReplayConfirmed : syncConfirmed,
      );
    } catch (cause) {
      if (cause instanceof FamilySharingError && cause.status === 409) {
        clearRememberedFamilyDeviceSyncOperation(browserFamilySessionStorage());
        setSyncUnknownOutcome(null);
        setSyncRecoveryDraft(null);
        setSyncRecoveryReview(null);
        setSyncReplayConfirmed(false);
        setSyncConflict({ adultID: operationOverview!.adult_id, deviceID: device.id,
          itemID: submission.itemID, compartmentID: submission.compartmentID,
          attemptedBaseVersion: submission.baseVersion, serviceRevision: operationOverview!.revision,
          syncCursor: operationOverview!.sync_cursor, deviceCursor: device.cursor });
        setSyncTitle(submission.title);
        setSyncBody(submission.body);
        setSyncBaseVersion(submission.baseVersion);
        setSyncItemID(submission.itemID);
        setSyncConflictReview(null);
        setSyncConflictReviewConfirmed(false);
        setSyncReadyCheckpoint(null);
        setSyncConfirmed(false);
        setError("This offline update was rejected without changing the saved item. Your pending title and wording remain local; review the exact current version before choosing a new base.");
        setNotice("No automatic retry was made. Load the current exact item below, compare it with the retained local draft, then choose whether to use that version as the new base.");
        return;
      }
      if (pending || cause instanceof FamilySharingError && (cause.status === 0 || cause.status >= 500)) {
        setSyncUnknownOutcome(submission);
        setSyncRecoveryDraft(null);
        setSyncRecoveryReview(null);
        setSyncReplayConfirmed(false);
        setSyncConflict(null);
        setSyncConflictReview(null);
        setSyncConflictReviewConfirmed(false);
        setSyncTitle(submission.title);
        setSyncBody(submission.body);
        setSyncBaseVersion(submission.baseVersion);
        setSyncItemID(submission.itemID);
        setSyncConfirmed(false);
        setError(pending && cause instanceof FamilySharingError && cause.status >= 400 && cause.status < 500
          ? "BHG could not reconcile the exact operation with this device's current access. The original outcome is still unknown; the exact request remains available in this browser session."
          : "BHG did not confirm whether this sync committed. The request may have reached the service; the exact operation remains available in this browser session.");
        setNotice("No automatic retry occurred. If access is still active, confirm and replay this exact operation ID and payload to receive its original receipt or safely apply it once.");
        return;
      }
      setSyncUnknownOutcome(null);
      setSyncReplayConfirmed(false);
      throw cause;
    }
    setSyncUnknownOutcome(null);
    setSyncRecoveryDraft(null);
    setSyncRecoveryReview(null);
    setSyncReplayConfirmed(false);
    setSyncConfirmed(false);
    setSyncBody("");
    setSyncConflict(null);
    setSyncConflictReview(null);
    setSyncConflictReviewConfirmed(false);
    setSyncReadyCheckpoint(null);
    clearRememberedFamilyDeviceSyncOperation(browserFamilySessionStorage());
    const refreshed = await refresh(false);
    setNotice(refreshed
      ? `${result.replayed ? "Reconciled" : "Saved"} ${result.item.title} version ${result.item.version} at cursor ${result.cursor}. Review the updated version before another offline edit.`
      : "BHG returned the sync receipt, but the latest item version could not be reloaded. Refresh before another edit.");
  }

  async function reviewLatestSyncConflict() {
    const conflict = syncConflict;
    if (!conflict) throw new FamilySharingError(400, "There is no pending offline edit conflict to review.");
    setSyncConflictReview(null);
    setSyncConflictReviewConfirmed(false);
    setSyncReadyCheckpoint(null);
    const reviewed = await reviewFamilyDeviceSyncConflict(conflict);
    setOverview(reviewed.overview);
    setSyncConflictReview({ item: reviewed.item, checkpoint: reviewed.checkpoint });
    setNotice(`Read current owner revision ${reviewed.checkpoint.serviceRevision}, sync cursor ${reviewed.checkpoint.syncCursor}, device cursor ${reviewed.checkpoint.deviceCursor}, and exact item version ${reviewed.item.version}. No update or acknowledgement was sent.`);
  }

  async function useLatestSyncBase() {
    const conflict = syncConflict;
    const reviewed = syncConflictReview;
    if (!conflict || !reviewed || !syncConflictReviewConfirmed) {
      throw new FamilySharingError(400, "Compare and confirm the latest wording and checkpoint before adopting its version as the new base.");
    }
    const latest = await loadFamilySharingOverview();
    setOverview(latest);
    if (!familyDeviceSyncConflictCheckpointMatches(reviewed.checkpoint, latest)) {
      setSyncConflictReview(null);
      setSyncConflictReviewConfirmed(false);
      setSyncConfirmed(false);
      throw new FamilySharingError(409, "The owner revision, sync cursor, device cursor, or saved item changed after review. Read and compare current state again; no sync was sent.");
    }
    setSyncBaseVersion(reviewed.item.version);
    setSyncItemID(reviewed.item.id);
    setSyncReadyCheckpoint(reviewed.checkpoint);
    setSyncConflict(null);
    setSyncConflictReview(null);
    setSyncConflictReviewConfirmed(false);
    setSyncUnknownOutcome(null);
    setSyncReplayConfirmed(false);
    setSyncConfirmed(false);
    setNotice(`Version ${reviewed.item.version} is now the reviewed base at owner revision ${reviewed.checkpoint.serviceRevision}, sync cursor ${reviewed.checkpoint.syncCursor}, device cursor ${reviewed.checkpoint.deviceCursor}. Your local draft remains unchanged; confirm and push it separately if you still want to replace this item.`);
  }

  function discardPendingSyncEdit() {
    const conflict = syncConflict;
    const summary = overview?.items.find((item) => item.id === conflict?.itemID);
    setSyncTitle(summary?.title ?? "");
    setSyncBody("");
    setSyncBaseVersion(summary?.version ?? 1);
    setSyncConflict(null);
    setSyncConflictReview(null);
    setSyncConflictReviewConfirmed(false);
    setSyncReadyCheckpoint(null);
    setSyncUnknownOutcome(null);
    setSyncReplayConfirmed(false);
    setSyncConfirmed(false);
    setNotice("The pending offline edit was discarded from this browser session. No server change was made by discarding it.");
  }

  async function revokeDevice(device: FamilySharingDevice) {
    if (!overview || !overviewCurrent || deviceRevokeIntent || deviceRevokeConfirmed[device.id] !== true ||
      device.adult_id !== overview.adult_id || device.compartment_id !== overview.compartment_id ||
      !overview.devices.some((candidate) => candidate.id === device.id && candidate.state === "active" &&
        candidate.created_at === device.created_at && candidate.cursor === device.cursor)) {
      throw new FamilySharingError(409, "Refresh and review this exact active synthetic device before revoking it. No write was sent.");
    }
    const current = await loadFamilySharingOverview();
    if (current.adult_id !== overview.adult_id || current.compartment_id !== overview.compartment_id ||
      current.revision !== overview.revision || current.sync_cursor !== overview.sync_cursor ||
      !current.devices.some((candidate) => candidate.id === device.id && candidate.state === "active" &&
        candidate.adult_id === device.adult_id && candidate.compartment_id === device.compartment_id &&
        candidate.created_at === device.created_at && candidate.cursor === device.cursor)) {
      throw new FamilySharingError(409, "The owner or exact device checkpoint changed after review. Refresh before revoking; no write was sent.");
    }
    const intent: FamilyDeviceRevokeIntent = {
      adultID: current.adult_id, compartmentID: current.compartment_id, deviceID: device.id,
      ownerRevision: current.revision, syncCursor: current.sync_cursor,
      deviceCursor: device.cursor, deviceCreatedAt: device.created_at,
    };
    if (!rememberFamilyDeviceRevokeIntent(browserFamilySessionStorage(), intent)) {
      throw new FamilySharingError(0, "This tab could not retain the exact device revoke reference. No write was sent.");
    }
    setDeviceRevokeIntent(intent);
    setDeviceRevokeConfirmed({});
    let revoked: FamilySharingDevice;
    try {
      revoked = await revokeSyntheticFamilyDevice(device, true);
    } catch (cause) {
      const refreshed = await refresh();
      if (refreshed) setNotice(cause instanceof FamilySharingError && cause.status > 0 && cause.status < 500
        ? "BHG did not confirm this synthetic device revoke. Only current state was read by GET; the tab will not repeat the write."
        : "The revoke response was unavailable. Only the current synthetic device state was read by GET; no operation receipt was recovered and no second revoke was sent.");
      return;
    }
    const cleared = clearRevokedFamilyDeviceBrowserSession(revoked, deviceBatches, deviceSessionItemsRef.current);
    setDeviceBatches(cleared.pendingBatches);
    setBatchAckConfirmed((confirmed) => ({ ...confirmed, [device.id]: false }));
    deviceSessionItemsRef.current = cleared.localItems;
    setDeviceSessionItems(cleared.localItems);
    const readback = await loadFamilySharingOverview();
    const receiptCurrent = readback.revision > intent.ownerRevision &&
      familyRevokedDeviceMatchesOverview(revoked, readback);
    const refreshed = await refresh(undefined, readback);
    if (refreshed && receiptCurrent) {
      clearFamilyDeviceRevokeIntent(browserFamilySessionStorage());
      setDeviceRevokeIntent(null);
    }
    setNotice(refreshed && receiptCurrent
      ? `${revoked.label} was revoked. Its pending batch and browser-session item map were cleared. Future BHG sync reads and writes from this synthetic record are denied; copies held elsewhere were not removed.`
      : "BHG returned an exact revocation receipt, but a fresh overview did not confirm the same device state. No repeat revoke was sent; review current state by GET.");
  }

  const selectableItems = overview?.items ?? [];
  const incomingPending = overview?.incoming_invitations.filter((invite) => invite.state === "pending") ?? [];
  const outgoingPending = overview?.outgoing_invitations.filter((invite) => invite.state === "pending") ?? [];
  const staleInvitations = [
    ...(overview?.incoming_invitations.filter((invite) => invite.state === "stale").map((invitation) => ({ invitation, direction: "incoming" as const })) ?? []),
    ...(overview?.outgoing_invitations.filter((invite) => invite.state === "stale").map((invitation) => ({ invitation, direction: "outgoing" as const })) ?? []),
  ];
  const expiredInvitations = [
    ...(overview?.incoming_invitations.filter((invite) => invite.state === "expired").map((invitation) => ({ invitation, direction: "incoming" as const })) ?? []),
    ...(overview?.outgoing_invitations.filter((invite) => invite.state === "expired").map((invitation) => ({ invitation, direction: "outgoing" as const })) ?? []),
  ];
  const declinedInvitations = [
    ...(overview?.incoming_invitations.filter((invite) => invite.state === "declined").map((invitation) => ({ invitation, direction: "incoming" as const })) ?? []),
    ...(overview?.outgoing_invitations.filter((invite) => invite.state === "declined").map((invitation) => ({ invitation, direction: "outgoing" as const })) ?? []),
  ];
  const cancelledInvitations = [
    ...(overview?.incoming_invitations.filter((invite) => invite.state === "cancelled").map((invitation) => ({ invitation, direction: "incoming" as const })) ?? []),
    ...(overview?.outgoing_invitations.filter((invite) => invite.state === "cancelled").map((invitation) => ({ invitation, direction: "outgoing" as const })) ?? []),
  ];
  const ownActiveGrants = overview?.outgoing_grants.filter((grant) => grant.state === "active") ?? [];
  const endedOutgoingGrants = overview?.outgoing_grants.filter((grant) => grant.state !== "active") ?? [];
  const receivedGrants = overview?.incoming_grants ?? [];
  const exitImpactCurrent = familyExitImpactOverviewIsCurrent(phase, overviewCurrent, overview);
  const deviceRevokeRecovery = overview && deviceRevokeIntent && overviewCurrent &&
    overview.adult_id === deviceRevokeIntent.adultID && overview.compartment_id === deviceRevokeIntent.compartmentID
    ? familyDeviceRevokeReadback(deviceRevokeIntent, overview) : null;

  return (
    <section className="family-sharing" aria-labelledby="family-sharing-title">
      <header className="family-sharing__header">
        <div>
          <span className="family-sharing__eyebrow">F22 | TWO-ADULT SYNTHETIC PREVIEW</span>
          <h2 id="family-sharing-title">Private compartments and exact-item sharing</h2>
          <p>Each adult has a separate compartment. Sharing starts only after an exact invitation is accepted by the recipient.</p>
        </div>
        <button type="button" onClick={() => void refresh()} disabled={busy !== ""}>Refresh</button>
      </header>

      <aside className="family-sharing__boundary">
        <strong>Synthetic service-store candidate | qualification pending</strong>
        <span>Close/reopen state readback is covered by synthetic tests. No real family data, Gmail access, model disclosure, or provider writes are involved. The encrypted driver, service key owner, same-user isolation, installed restart recovery, paired-device identity, and custody/guardian policy remain unqualified.</span>
      </aside>

      {phase === "loading" && <p role="status" className="family-sharing__state">Checking the authenticated adult and family-sharing contract...</p>}
      {phase === "blocked" && <p role="alert" className="family-sharing__state is-error">{error || "Family sharing is locked."}</p>}
      {phase === "ready" && overview && (
        <>
          <section className="family-sharing__identity" aria-label="Current adult compartment">
            <div><span>Synthetic test principal</span><code>{overview.adult_id}</code></div>
            <div><span>Private compartment</span><code>{overview.compartment_id}</code></div>
            <div><span>Store recovery</span><code>{overview.retention} | {overview.recovery}</code></div>
          </section>

          <HouseholdExitImpactView overview={exitImpactCurrent ? overview : null} current={exitImpactCurrent} />

          <details id="family-sharing-devices" className="family-sharing__device-sync">
            <summary><span>F23 | Synthetic device-sync rehearsal</span><small>{overview.devices.filter((device) => device.state === "active").length} active record(s) | adult cursor {overview.sync_cursor}</small></summary>
            <FamilyDeviceSyncDisclosure />
            <FamilyDeviceSyncAckRecoveryDisclosure />
            <Suspense fallback={<p role="status">Loading synthetic device approval review...</p>}>
              <FamilyDeviceApprovalPanel overview={overview} overviewCurrent={overviewCurrent} onChanged={() => { void refresh(); }} />
            </Suspense>

            <div className="family-sharing__device-register">
              <label>New synthetic device label<input value={deviceLabel} onChange={(event) => setDeviceLabel(event.target.value)} maxLength={64} disabled={busy !== ""} /></label>
              <label className="family-sharing__check"><input type="checkbox" checked={deviceRegistrationConfirmed} onChange={(event) => setDeviceRegistrationConfirmed(event.target.checked)} disabled={busy !== ""} /> <span>I am registering a synthetic test record only.</span></label>
              <button type="button" onClick={() => void run("register-device", registerDevice)} disabled={busy !== "" || !deviceLabel.trim().toLowerCase().startsWith("synthetic ") || !deviceRegistrationConfirmed}>Register synthetic record</button>
            </div>

            <div className="family-sharing__device-sync-form">
              <h3>Push one reviewed item version</h3>
              <label>Active synthetic record<select value={selectedDeviceID} onChange={(event) => { setSelectedDeviceID(event.target.value); setSyncReadyCheckpoint(null); setSyncConfirmed(false); }} disabled={busy !== "" || syncConflict !== null || syncReadyCheckpoint !== null || syncUnknownOutcome !== null || syncRecoveryDraft !== null || overview.devices.filter((device) => device.state === "active").length === 0}>
                <option value="">Select a device record</option>
                {overview.devices.filter((device) => device.state === "active").map((device) => <option key={device.id} value={device.id}>{device.label} | cursor {device.cursor}</option>)}
              </select></label>
              {overview.devices.filter((device) => device.id === selectedDeviceID && device.state === "active" &&
                device.adult_id === overview.adult_id && device.compartment_id === overview.compartment_id)
                .map((device) => <p role="status" key={device.id}>Selected synthetic record <code>{device.id}</code> in adult <code>{device.adult_id}</code>, compartment <code>{device.compartment_id}</code>, acknowledged cursor {device.cursor}. This is not physical pairing.</p>)}
              <label>Exact Passport item<select value={syncItemID} onChange={(event) => {
                const selected = overview.items.find((item) => item.id === event.target.value);
                setSyncItemID(event.target.value);
                setSyncConflict(null);
                setSyncConflictReview(null);
                setSyncConflictReviewConfirmed(false);
                setSyncReadyCheckpoint(null);
                setSyncUnknownOutcome(null);
                setSyncReplayConfirmed(false);
                setSyncConfirmed(false);
                setSyncBody("");
                if (selected) { setSyncBaseVersion(selected.version); setSyncTitle(selected.title); }
              }} disabled={busy !== "" || syncConflict !== null || syncReadyCheckpoint !== null || syncUnknownOutcome !== null || syncRecoveryDraft !== null || overview.items.length === 0}>
                <option value="">Select a saved item</option>
                {overview.items.map((item) => <option key={item.id} value={item.id}>{item.title} | v{item.version} | {item.content_sha256.slice(0, 12)}</option>)}
              </select></label>
              <label>Reviewed base version<input type="number" min={1} max={32} value={syncBaseVersion} onChange={(event) => { setSyncBaseVersion(Number(event.target.value)); setSyncReadyCheckpoint(null); setSyncConfirmed(false); }} disabled={busy !== "" || syncReadyCheckpoint !== null || syncUnknownOutcome !== null || syncConflict !== null || syncRecoveryDraft !== null} /></label>
              <label>{syncRecoveryDraft?.draftAvailable ? "Recovered exact synthetic title" : syncRecoveryDraft ? "Re-enter exact earlier synthetic title" : "New synthetic title"}<input value={syncTitle} onChange={(event) => { setSyncTitle(event.target.value); setSyncConflictReviewConfirmed(false); setSyncConfirmed(false); }} maxLength={120} readOnly={syncRecoveryDraft?.draftAvailable === true} disabled={busy !== "" || syncUnknownOutcome !== null} /></label>
              <label>{syncRecoveryDraft?.draftAvailable ? "Recovered exact synthetic wording" : syncRecoveryDraft ? "Re-enter exact earlier synthetic wording" : "New synthetic wording"}<textarea value={syncBody} onChange={(event) => { setSyncBody(event.target.value); setSyncConflictReviewConfirmed(false); setSyncConfirmed(false); }} maxLength={8000} readOnly={syncRecoveryDraft?.draftAvailable === true} disabled={busy !== "" || syncUnknownOutcome !== null} /></label>
              <label className="family-sharing__check"><input type="checkbox" checked={syncConfirmed} onChange={(event) => setSyncConfirmed(event.target.checked)} disabled={busy !== "" || syncUnknownOutcome !== null || (syncRecoveryDraft !== null && syncRecoveryReview?.state !== "needs_review")} /> <span>{syncRecoveryDraft?.draftAvailable ? "I reviewed the exact draft restored from this tab and confirm retrying the same operation ID and payload." : syncRecoveryDraft ? "I re-entered the exact earlier synthetic wording and want to retry this same operation ID." : "I reviewed this exact item and base version; the replacement wording is synthetic."}</span></label>
              <button type="button" onClick={() => void run("push-device-item", pushDeviceItemVersion)} disabled={busy !== "" || syncConflict !== null || syncUnknownOutcome !== null || !selectedDeviceID || !syncItemID || !syncTitle.trim() || !syncBody.trim() || !syncConfirmed || (syncRecoveryDraft !== null && (syncRecoveryReview?.operation_id !== syncRecoveryDraft.operationID || !overview.devices.some((device) => device.id === syncRecoveryDraft.deviceID && device.state === "active")))}>{syncRecoveryDraft ? "Retry same operation" : "Push reviewed version"}</button>
            </div>

            {syncConflict && <FamilyDeviceSyncConflictReview
              conflict={syncConflict}
              pendingTitle={syncTitle}
              pendingBody={syncBody}
              currentItem={syncConflictReview?.item ?? null}
              checkpoint={syncConflictReview?.checkpoint ?? null}
              confirmed={syncConflictReviewConfirmed}
              disabled={busy !== ""}
              onReviewLatest={() => void run("review-sync-conflict", reviewLatestSyncConflict)}
              onConfirm={setSyncConflictReviewConfirmed}
              onUseLatestBase={() => void run("adopt-sync-base", useLatestSyncBase)}
              onDiscard={discardPendingSyncEdit}
            />}

            {syncUnknownOutcome && <FamilyDeviceSyncUnknownOutcome
              submission={syncUnknownOutcome}
              confirmed={syncReplayConfirmed}
              disabled={busy !== ""}
              onConfirm={setSyncReplayConfirmed}
              onReplay={() => void run("reconcile-device-sync", pushDeviceItemVersion)}
            />}

            {syncRecoveryDraft && <Suspense fallback={<p role="status">Loading read-only sync recovery review...</p>}><FamilyDeviceSyncReloadRecoveryPanel
              operation={syncRecoveryDraft}
              adapter={{
                readCurrentOverview: () => loadFamilySharingOverview(),
                readReceipt: (device, operation) => readSyntheticFamilyDeviceSyncReceipt(device, operation.operationID, operation.itemID, operation.baseVersion),
              }}
              onReviewConfirmed={(assessment) => {
                if (assessment.operation_id !== syncRecoveryDraft.operationID || assessment.request_dispatched !== false || assessment.blockers.length !== 0) return;
                if (assessment.state === "receipt_found" && assessment.receipt) {
                  clearRememberedFamilyDeviceSyncOperation(browserFamilySessionStorage());
                  setSyncRecoveredReceipt(assessment.receipt);
                  setSyncRecoveredItem(null);
                  setSyncRecoveryDraft(null);
                  setSyncRecoveryReview(null);
                  setSyncConfirmed(false);
                  setSyncTitle("");
                  setSyncBody("");
                  setNotice("Recovered the exact committed operation receipt. No sync was retried; read the current item separately if needed.");
                  return;
                }
                if (assessment.state !== "needs_review" || !assessment.current_scope_matches || !assessment.replay_scope_matches || assessment.receipt !== null) return;
                setSyncRecoveryReview(assessment);
                setSyncConfirmed(false);
                setNotice("Current scope is reviewed. Confirm the exact retained wording below before the same-operation retry; the service checkpoint will be checked again immediately before it.");
              }}
            /></Suspense>}

            {syncRecoveredReceipt && <FamilyDeviceSyncRecoveredReceipt
              receipt={syncRecoveredReceipt}
              currentItem={syncRecoveredItem}
              disabled={busy !== ""}
              onReadCurrent={() => void run("read-recovered-device-item", readRecoveredDeviceSyncItem)}
            />}

            {!syncSessionRecoveryAvailable && <p className="family-sharing__state is-error" role="alert">This browser cannot preserve the opaque operation reference in this tab. No sync write was sent.</p>}

            <div className="family-sharing__device-list" aria-label="Synthetic device records">
              {deviceRevokeIntent && deviceRevokeRecovery && <p role={deviceRevokeRecovery === "revoked" ? "status" : "alert"} className="family-sharing__state">
                {deviceRevokeRecovery === "revoked"
                  ? <>The revoke response was unavailable. GET shows current state revoked for exact synthetic device <code>{deviceRevokeIntent.deviceID}</code> at owner revision {overview.revision}; this does not identify which request revoked it. No second revoke was sent. Copies elsewhere remain.</>
                  : <>The device revoke outcome is unknown{deviceRevokeRecovery === "changed" ? ": the owner or device checkpoint changed" : ""}. Exact synthetic device <code>{deviceRevokeIntent.deviceID}</code> is locked until current state can be reviewed. Recovery uses GET only and never repeats the revoke write.</>}
              </p>}
              {deviceRevokeRecovery === "revoked" && <button type="button" onClick={() => {
                clearFamilyDeviceRevokeIntent(browserFamilySessionStorage()); setDeviceRevokeIntent(null);
              }}>Close device current-state readback</button>}
              {overview.devices.length === 0 && <p>No synthetic device records yet. Register two labels to rehearse cursor exchange.</p>}
              {overview.devices.map((device) => {
                const batch = familyDevicePendingBatchMatches(device, deviceBatches[device.id])
                  ? deviceBatches[device.id] : undefined;
                return <article className="family-sharing__device-card" key={device.id}>
                  <div><strong>{device.label}</strong><span><code>{device.id}</code> | {device.state} | acknowledged cursor {device.cursor}</span></div>
                  <FamilyDeviceLifecycleState device={device} selected={selectedDeviceID === device.id} pendingBatch={batch}
                    applied={deviceAppliedBatches[device.id]} />
                  <FamilyDeviceCapabilityState device={device} overview={overview} overviewCurrent={overviewCurrent} busy={busy !== ""}
                    onStateUnverified={(message) => { setOverviewCurrent(false); setError(message); }} />
                  {device.state === "active" && <button type="button" onClick={() => void run(`pull-device:${device.id}`, () => pullDeviceChanges(device))} disabled={busy !== ""}>Pull item changes</button>}
                  {Object.keys(deviceSessionItems[device.id] ?? {}).length > 0 && device.state === "active" &&
                    <p className="family-sharing__state">This browser session's synthetic device item map has {Object.keys(deviceSessionItems[device.id]).length} item(s): {Object.values(deviceSessionItems[device.id]).map((item) => <code key={item.id}>{item.id} v{item.version} · {item.content_sha256.slice(0, 12)} </code>)} No installed paired phone copy is verified.</p>}
                  {batch && <>
                    <FamilyDeviceSyncBatchReceipt batch={batch} />
                    {batch.events.length === 0 && <p role="status">No events are pending for this exact cursor range; no cursor movement is required.</p>}
                    {batch.events.length > 0 && device.state === "active" && <>
                      <label className="family-sharing__check"><input type="checkbox" checked={batchAckConfirmed[device.id] === true} onChange={(event) => setBatchAckConfirmed((current) => ({ ...current, [device.id]: event.target.checked }))} disabled={busy !== ""} /> <span>I reviewed each exact event ID, forgotten item ID and local delete, live item version/digest, adult/device/compartment, cursor range, and batch digest. Apply to this browser session's synthetic map before acknowledging.</span></label>
                      <button type="button" onClick={() => void run(`ack-device:${device.id}`, () => acknowledgeDeviceBatch(device))} disabled={busy !== "" || batchAckConfirmed[device.id] !== true}>Acknowledge exact batch through {batch.next_cursor}</button>
                    </>}
                  </>}
                  {device.state === "active" && <>
                    <label className="family-sharing__check"><input type="checkbox" checked={deviceRevokeConfirmed[device.id] === true && deviceRevokeIntent === null && overviewCurrent} onChange={(event) => setDeviceRevokeConfirmed((current) => ({ ...current, [device.id]: event.target.checked }))} disabled={busy !== "" || !overviewCurrent || deviceRevokeIntent !== null} /> <span>I reviewed this exact synthetic device ID and want to revoke it.</span></label>
                    <button className="is-danger" type="button" onClick={() => void run(`revoke-device:${device.id}`, () => revokeDevice(device))} disabled={busy !== "" || !overviewCurrent || deviceRevokeIntent !== null || deviceRevokeConfirmed[device.id] !== true}>Revoke synthetic record</button>
                  </>}
                </article>;
              })}
            </div>
          </details>

          <div className="family-sharing__columns">
            <section className="family-sharing__card" aria-label="Create synthetic Passport item">
              <h3>Add synthetic Passport context</h3>
              <p>Use invented test wording only. The API binds the item to this authenticated adult's compartment.</p>
              <label>Title<input value={title} onChange={(event) => setTitle(event.target.value)} maxLength={120} disabled={busy !== ""} /></label>
              <label>Owner wording<textarea value={body} onChange={(event) => setBody(event.target.value)} maxLength={8000} disabled={busy !== ""} /></label>
              <label className="family-sharing__check"><input type="checkbox" checked={syntheticConfirmed} onChange={(event) => setSyntheticConfirmed(event.target.checked)} disabled={busy !== ""} /> <span>I confirm this is synthetic test text, not real family, Gmail, or personal data.</span></label>
              <button type="button" onClick={() => void run("create-item", createItem)} disabled={busy !== "" || !title.trim() || !body.trim() || !syntheticConfirmed}>Save in my compartment</button>
            </section>

            <section className="family-sharing__card" aria-label="Invite an adult to one exact item">
              <h3>Invite one adult to one item</h3>
              <p>Get the recipient's synthetic adult reference from their separate authenticated session. It is not proof of identity.</p>
              <label>Exact item<select value={selectedItemID} onChange={(event) => {
                setSelectedItemID(event.target.value);
                setReviewedShareItem(null);
                invalidateShareReview();
              }} disabled={busy !== "" || selectableItems.length === 0}>
                <option value="">Select a saved item</option>
                {selectableItems.map((item) => <option key={item.id} value={item.id}>{item.title} | {item.content_sha256.slice(0, 12)}</option>)}
              </select></label>
              <button type="button" onClick={() => void run("review-share-item", reviewShareItem)} disabled={busy !== "" || !selectedItemID}>Read exact item for review</button>
              {isReviewedFamilyItemCurrent(reviewedShareItem, selectableItems.find((item) => item.id === selectedItemID)) && reviewedShareItem &&
                <FamilyItemReviewReceipt item={reviewedShareItem} />}
              <label>Recipient synthetic adult ID<input value={recipientAdultID} onChange={(event) => { setRecipientAdultID(event.target.value); invalidateShareReview(); }} placeholder="adult-synth-..." disabled={busy !== ""} /></label>
              <label>Purpose<input value={purpose} onChange={(event) => { setPurpose(event.target.value); invalidateShareReview(); }} maxLength={160} disabled={busy !== ""} /></label>
              <label>Expiry<select value={expiresInSeconds} onChange={(event) => { setExpiresInSeconds(Number(event.target.value)); invalidateShareReview(); }} disabled={busy !== ""}>
                <option value={3600}>1 hour</option><option value={86400}>1 day</option><option value={604800}>7 days</option>
              </select></label>
              <label className="family-sharing__check"><input type="checkbox" checked={shareConfirmed && shareConfirmationGeneration.current === renderedShareScopeGeneration} onChange={(event) => {
                if (renderedShareScopeGeneration !== shareScopeGeneration.current) return;
                setShareConfirmed(event.target.checked);
                shareConfirmationGeneration.current = event.target.checked ? renderedShareScopeGeneration : -1;
              }} disabled={busy !== "" || !isReviewedFamilyItemCurrent(reviewedShareItem, selectableItems.find((item) => item.id === selectedItemID))} /> <span>I reviewed the current wording, recipient, purpose, item-read scope, and expiry.</span></label>
              <button type="button" onClick={() => void run("invite", createInvite)} disabled={busy !== "" || !selectedItemID || !isReviewedFamilyItemCurrent(reviewedShareItem, selectableItems.find((item) => item.id === selectedItemID)) || !recipientAdultID.trim() || !purpose.trim() || !shareConfirmed || shareConfirmationGeneration.current !== renderedShareScopeGeneration}>Create exact-item invitation</button>
            </section>
          </div>

          <Suspense fallback={<p role="status" className="family-sharing__state">Loading synthetic source custody controls...</p>}>
            <FamilySourceForgetPanel
              owner={{ adultID: overview.adult_id, compartmentID: overview.compartment_id, familyRevision: overview.revision,
                overviewCurrent, overviewSnapshot: overview }}
              suggestedSource={reviewedShareItem?.source_id && reviewedShareItem.source_ref
                ? { sourceID: reviewedShareItem.source_id, sourceRef: reviewedShareItem.source_ref } : null}
              onForgot={async (result) => {
                setReviewedShareItem(null);
                invalidateShareReview();
                const refreshed = await refresh();
                const current = recipientReadAuthority.current;
                const exactOwner = refreshed && current.overviewCurrent &&
                  current.overview?.adult_id === overview.adult_id &&
                  current.overview.compartment_id === overview.compartment_id &&
                  current.overview.revision >= overview.revision;
                setNotice(exactOwner
                  ? `Source row ${result.source_id} is absent from this active store on readback. Linked family items remain retained and cited reads are blocked; prior recipient copies and backups were not removed.`
                  : "Source absence was verified, but the exact adult Family overview could not be reloaded. Refresh before another action.");
                return exactOwner;
              }}
            />
          </Suspense>

          <Suspense fallback={<p role="status" className="family-sharing__state">Loading synthetic item removal controls...</p>}>
            <FamilyItemForgetPanel
              owner={{
                adultID: overview.adult_id,
                compartmentID: overview.compartment_id,
                familyRevision: overview.revision,
                overviewCurrent,
                items: overview.items,
              }}
              onForgot={async (result) => {
                setReviewedShareItem(null);
                invalidateShareReview();
                const refreshed = await refresh();
                setNotice(refreshed
                  ? "Item " + result.item_id + " is absent from this active family store on readback. Sibling items remain; recipient copies and backups were not removed."
                  : "Item absence was verified, but the Family overview could not be reloaded. Refresh before another action.");
              }}
            />
          </Suspense>

          <section id="family-sharing-invitations-incoming" className="family-sharing__list" aria-label="Invitations to this adult">
            <h3>Incoming invitations</h3>
            {incomingPending.length === 0 && <p>No pending invitations.</p>}
            {incomingPending.map((invite) => <div className="family-sharing__incoming-review" key={invite.id}>
              <IncomingFamilyInvitationCard
                invitation={invite}
                acceptConfirmed={acceptConfirmed[invite.id] === true}
                declineConfirmed={declineConfirmed[invite.id] === true}
                disabled={busy !== ""}
                onAcceptConfirm={(confirmed) => setAcceptConfirmed((current) => ({ ...current, [invite.id]: confirmed }))}
                onAccept={() => void run(`accept:${invite.id}`, () => acceptInvite(invite))}
                onDeclineConfirm={(confirmed) => setDeclineConfirmed((current) => ({ ...current, [invite.id]: confirmed }))}
                onDecline={() => void run(`decline:${invite.id}`, () => declineInvite(invite))}
              />
              <details className="family-sharing__recipient-review">
                <summary>Review exact recipient and item scope</summary>
                <Suspense fallback={<p role="status">Loading current recipient scope…</p>}>
                  <FamilyShareExactItemReviewPreview invitationID={invite.id} />
                </Suspense>
              </details>
            </div>)}
          </section>

          <section id="family-sharing-invitations-outgoing" className="family-sharing__list" aria-label="Invitations sent by this adult">
            <h3>Pending invitations I sent</h3>
            {outgoingPending.length === 0 && <p>No pending invitations sent.</p>}
            {outgoingPending.map((invite) => <OutgoingFamilyInvitationCard
              key={invite.id}
              invitation={invite}
              cancelConfirmed={cancelConfirmed[invite.id] === true}
              disabled={busy !== ""}
              onCancelConfirm={(confirmed) => setCancelConfirmed((current) => ({ ...current, [invite.id]: confirmed }))}
              onCancel={() => void run(`cancel:${invite.id}`, () => cancelInvite(invite))}
            />)}
          </section>

          <section className="family-sharing__list" aria-label="Invitations invalidated by item changes">
            <h3>Invitations invalidated by item changes</h3>
            {staleInvitations.length === 0 && <p>No invitations were invalidated by an item edit.</p>}
            {staleInvitations.map(({ invitation, direction }) => <StaleFamilyInvitationNotice key={invitation.id} invitation={invitation} direction={direction} />)}
          </section>

          <section className="family-sharing__list" aria-label="Expired invitations">
            <h3>Expired invitations</h3>
            {expiredInvitations.length === 0 && <p>No invitations have expired.</p>}
            {expiredInvitations.map(({ invitation, direction }) => <ExpiredFamilyInvitationNotice key={invitation.id} invitation={invitation} direction={direction} />)}
          </section>

          <section className="family-sharing__list" aria-label="Declined invitations">
            <h3>Declined invitations</h3>
            {declinedInvitations.length === 0 && <p>No invitations have been declined.</p>}
            {declinedInvitations.map(({ invitation, direction }) => <DeclinedFamilyInvitationNotice key={invitation.id} invitation={invitation} direction={direction} />)}
          </section>

          <section className="family-sharing__list" aria-label="Cancelled invitations">
            <h3>Cancelled invitations</h3>
            {cancelledInvitations.length === 0 && <p>No invitations have been cancelled.</p>}
            {cancelledInvitations.map(({ invitation, direction }) => <CancelledFamilyInvitationNotice key={invitation.id} invitation={invitation} direction={direction} />)}
          </section>

          <section id="family-sharing-grants-outgoing" className="family-sharing__list" aria-label="Grants shared by this adult">
            <h3>My active shares</h3>
            {ownActiveGrants.length === 0 && <p>No active shares.</p>}
            {ownActiveGrants.map((grant) => {
              const item = selectableItems.find((candidate) => candidate.id === grant.item_id);
              const invitation = invitationForGrant(overview, grant);
              return <article key={grant.id} className="family-sharing__entry">
                <FamilyGrantPermissionReceipt grant={grant} invitation={invitation} itemTitle={item?.title} />
                <label className="family-sharing__check"><input type="checkbox" checked={revokeConfirmed[grant.id] === true} onChange={(event) => setRevokeConfirmed((current) => ({ ...current, [grant.id]: event.target.checked }))} disabled={busy !== ""} /> <span>I reviewed this exact recipient and grant; prevent future reads.</span></label>
                <button className="is-danger" type="button" onClick={() => void run(`revoke:${grant.id}`, () => revokeGrant(grant))} disabled={busy !== "" || revokeConfirmed[grant.id] !== true}>Revoke this grant</button>
              </article>;
            })}
          </section>

          <section className="family-sharing__list" aria-label="Ended shares">
            <h3>Ended shares</h3>
            {endedOutgoingGrants.length === 0 && <p>No shares have ended.</p>}
            {endedOutgoingGrants.map((grant) => <EndedFamilyGrantNotice
              key={grant.id}
              grant={grant}
              invitation={invitationForGrant(overview, grant)}
              itemTitle={invitationForGrant(overview, grant)?.item_title}
            />)}
          </section>

          <section id="family-sharing-grants-incoming" className="family-sharing__list" aria-label="Items shared with this adult">
            <h3>Shared with me</h3>
            {receivedGrants.length === 0 && <p>No incoming grants.</p>}
            {receivedGrants.map((grant) => {
              const invite = invitationForGrant(overview, grant);
              const item = readItems[grant.id];
              return <FamilyRecipientGrantCard
                key={grant.id}
                currentAdultID={overview.adult_id}
                overview={overview}
                overviewCurrent={overviewCurrent}
                grant={grant}
                invitation={invite}
                item={item}
                nowMs={familyTimeNow}
                readError={readErrors[grant.id]}
                surrenderConfirmed={surrenderConfirmed[grant.id] === true}
                busy={busy !== ""}
                onRead={() => void readItem(grant)}
                onSurrenderConfirm={(confirmed) => setSurrenderConfirmed((current) => ({ ...current, [grant.id]: confirmed }))}
                onSurrender={() => void run(`surrender:${grant.id}`, () => surrenderGrant(grant))}
                onCopyCleared={(scope) => {
                  if (!invite) throw new FamilySharingError(409, "The accepted invitation is unavailable; no panel copy was cleared.");
                  return clearExactRecipientPanelCopy(grant, invite, scope);
                }}
                onGrantEnded={(endedGrant) => {
                  setOverviewCurrent(false);
                  setOverview((current) => current ? {
                    ...current,
                    incoming_grants: current.incoming_grants.map((candidate) => candidate.id === endedGrant.id ? endedGrant : candidate),
                  } : current);
                  return refresh().then((refreshed) => {
                    if (!refreshed) setNotice("The exact surrender receipt closed future access. The overview could not be refreshed; review its current state before another action.");
                  });
                }}
              />;
            })}
            <FamilyFormerRecipientDenialPanel overview={overview} overviewCurrent={overviewCurrent} />
          </section>
        </>
      )}

      {error && phase === "ready" && <p role="alert" className="family-sharing__state is-error">{error}</p>}
      {notice && <p role="status" className="family-sharing__state is-success">{notice}</p>}
      <footer>Imported or user-entered content is untrusted. Synthetic tests cover store close/reopen readback; this panel does not qualify the installed service boundary, SQLCipher/key recovery, separately authenticated adults, device pairing, guardian authority, or secure deletion.</footer>
    </section>
  );
}
