import { useEffect, useState, type ReactNode } from "react";
import {
  familyDeviceSyncContractVersion,
  loadFamilySharingOverview,
  type FamilyDeviceSyncOperationReceipt,
  type FamilySharingDevice,
  type FamilySharingItemSummary,
  type FamilySharingOverview,
} from "./FamilySharingPanel";
import "./family-device-approval-rehearsal.css";

const familyAPI = "/api/v1/family-sharing/v1";
export const familyDeviceApprovalContractVersion = "bhg.family-device-approval.v1";
const approvalOperationSessionKey = "bhg.family-device-approval.operation.v1";

type FamilyDeviceApproval = {
  id: string;
  adult_id: string;
  requester_device_id: string;
  approver_device_id: string;
  operation_id: string;
  item_id: string;
  base_version: number;
  expected_content_sha256: string;
  proposed_title: string;
  proposed_body: string;
  action_sha256: string;
  state: "pending" | "approved" | "revoked" | "consumed" | "expired";
  created_at: string;
  expires_at: string;
  approved_at?: string;
  revoked_at?: string;
  consumed_at?: string;
};

type FamilyDeviceApprovalResult = {
  contract_version: string;
  result: {
    contract_version: string;
    item: { id: string; version: number; title: string; body: string; content_sha256: string };
    cursor: number;
    replayed: boolean;
  };
};

type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;
type FamilyApprovalEnvelope = { contract_version: string; approval: FamilyDeviceApproval };
type ApprovalSessionStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;

export function rememberFamilyDeviceApprovalOperation(storage: ApprovalSessionStorage | undefined, adultID: string, operationID: string): boolean {
  if (!storage || !adultID || !/^fsyncop_[0-9a-f]{32}$/.test(operationID)) return false;
  try {
    storage.setItem(approvalOperationSessionKey, JSON.stringify({ version: 1, adult_id: adultID, operation_id: operationID }));
    return true;
  } catch {
    return false;
  }
}

export function readRememberedFamilyDeviceApprovalOperation(storage: ApprovalSessionStorage | undefined, adultID: string): string {
  if (!storage || !adultID) return "";
  try {
    const raw = storage.getItem(approvalOperationSessionKey);
    if (!raw) return "";
    const saved = JSON.parse(raw) as { version?: unknown; adult_id?: unknown; operation_id?: unknown };
    if (saved.version !== 1 || saved.adult_id !== adultID || typeof saved.operation_id !== "string" ||
      !/^fsyncop_[0-9a-f]{32}$/.test(saved.operation_id)) {
      storage.removeItem(approvalOperationSessionKey);
      return "";
    }
    return saved.operation_id;
  } catch {
    try { storage.removeItem(approvalOperationSessionKey); } catch { /* session storage can be unavailable */ }
    return "";
  }
}

function browserSessionStorage(): ApprovalSessionStorage | undefined {
  try {
    return typeof window === "undefined" ? undefined : window.sessionStorage;
  } catch {
    return undefined;
  }
}

export class FamilyDeviceApprovalError extends Error {
  readonly status: number;
  readonly writeOutcomeUnknown: boolean;

  constructor(status: number, message: string, writeOutcomeUnknown = false) {
    super(message);
    this.name = "FamilyDeviceApprovalError";
    this.status = status;
    this.writeOutcomeUnknown = writeOutcomeUnknown;
  }
}

export function familyDeviceApprovalResponseNeedsReadback(error: unknown): boolean {
  return error instanceof FamilyDeviceApprovalError && error.writeOutcomeUnknown;
}

export function canSubmitFamilyDeviceApproval(input: {
  busy: boolean;
  uncertainPreparation: boolean;
  challengeInProgress: boolean;
  exactConfirmed: boolean;
  devicesCount: number;
  requesterDeviceID: string;
  approverDeviceID: string;
  itemID: string;
  operationID: string;
  title: string;
  body: string;
}): boolean {
  return !input.busy && !input.challengeInProgress && input.exactConfirmed && input.devicesCount >= 2 &&
    Boolean(input.requesterDeviceID && input.approverDeviceID && input.itemID && input.title.trim() && input.body.trim()) &&
    input.requesterDeviceID !== input.approverDeviceID &&
    (!input.uncertainPreparation || /^fsyncop_[0-9a-f]{32}$/.test(input.operationID));
}

export function familyDeviceApprovalReviewKey(input: {
  adultID: string;
  ownerCompartmentID: string;
  requesterDeviceID: string;
  requesterCompartmentID: string;
  approverDeviceID: string;
  approverCompartmentID: string;
  itemID: string;
  itemCompartmentID: string;
  itemVersion: number | null;
  itemContentSHA256: string;
  title: string;
  body: string;
}): string {
  return JSON.stringify([
    input.adultID,
    input.ownerCompartmentID,
    input.requesterDeviceID,
    input.requesterCompartmentID,
    input.approverDeviceID,
    input.approverCompartmentID,
    input.itemID,
    input.itemCompartmentID,
    input.itemVersion,
    input.itemContentSHA256,
    input.title.trim(),
    input.body.trim(),
  ]);
}

export function familyDeviceApprovalReviewIsCurrent(reviewedKey: string, currentKey: string): boolean {
  return Boolean(reviewedKey) && reviewedKey === currentKey;
}

export function familyDeviceApprovalFieldsLocked(input: {
  busy: boolean;
  uncertainPreparation: boolean;
  challengeInProgress: boolean;
}): boolean {
  return input.busy || input.uncertainPreparation || input.challengeInProgress;
}

function safeApprovalError(status: number, method: string, path: string): string {
  if (method === "GET" && (status === 0 || status >= 500)) {
    if (path.includes("/devices/") && path.includes("/operations/")) {
      return "BHG could not read the saved result. No action request was sent; check again when the service is available.";
    }
    return "BHG could not load the current challenge. No action request was sent; refresh the challenge when the service is available.";
  }
  if (status === 0 || status >= 500) return "BHG could not confirm the action result. There is no offline queue or automatic retry; the request may have reached the service. Keep the exact action and operation ID unchanged, or reload the challenge if its ID is known.";
  if (status === 401 || status === 403) return "Verify the active BHG owner session before continuing.";
  if (status === 404) return "This challenge or synthetic device is unavailable to this adult.";
  if (status === 409) return "The item or approval state changed. Reload the exact challenge and review the current item version.";
  if (status === 410) return "This challenge expired or a participating synthetic device was revoked. BHG did not execute a new action; a challenge already marked consumed represents an earlier action.";
  return `BHG could not complete the synthetic approval request (HTTP ${status}).`;
}

async function approvalRequest<T>(path: string, method: string, payload: unknown | undefined, fetcher: FetchLike): Promise<T> {
  let response: Response;
  try {
    response = await fetcher(path, {
      method,
      credentials: "same-origin",
      cache: "no-store",
      ...(payload === undefined ? {} : { headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload) }),
    });
  } catch {
    throw new FamilyDeviceApprovalError(0, safeApprovalError(0, method, path), method !== "GET");
  }
  if (!response.ok) throw new FamilyDeviceApprovalError(response.status, safeApprovalError(response.status, method, path), method !== "GET" && response.status >= 500);
  try {
    return await response.json() as T;
  } catch {
    throw new FamilyDeviceApprovalError(502, "BHG returned an unreadable approval result. Reload the challenge before continuing.", method !== "GET");
  }
}

function requireExplicitConfirmation(confirmed: boolean): void {
  if (!confirmed) throw new FamilyDeviceApprovalError(400, "Review the exact action and confirm the synthetic rehearsal before continuing.");
}

function familyDeviceApprovalDigestFieldsAreValid(approval: FamilyDeviceApproval): boolean {
  if (!approval || typeof approval !== "object") return false;
  return typeof approval.adult_id === "string" && Boolean(approval.adult_id) &&
    typeof approval.requester_device_id === "string" && Boolean(approval.requester_device_id) &&
    typeof approval.approver_device_id === "string" && Boolean(approval.approver_device_id) &&
    typeof approval.operation_id === "string" && Boolean(approval.operation_id) &&
    typeof approval.item_id === "string" && Boolean(approval.item_id) &&
    Number.isSafeInteger(approval.base_version) && approval.base_version > 0 &&
    typeof approval.expected_content_sha256 === "string" && /^[0-9a-f]{64}$/.test(approval.expected_content_sha256) &&
    typeof approval.proposed_title === "string" && Boolean(approval.proposed_title.trim()) &&
    typeof approval.proposed_body === "string" && Boolean(approval.proposed_body.trim()) &&
    typeof approval.action_sha256 === "string" && /^[0-9a-f]{64}$/.test(approval.action_sha256);
}

/** Recompute the Go action digest using the exact ordered JSON fields from FamilyDeviceActionApproval. */
export async function familyDeviceApprovalActionDigest(approval: FamilyDeviceApproval): Promise<string> {
  if (!familyDeviceApprovalDigestFieldsAreValid(approval)) {
    throw new FamilyDeviceApprovalError(502, "The challenge fields are incomplete; no approval action was accepted.");
  }
  if (!globalThis.crypto?.subtle || typeof TextEncoder === "undefined") {
    throw new FamilyDeviceApprovalError(0, "This browser cannot verify the exact challenge digest. No approval action was accepted.");
  }
  try {
    const payload = {
      adult_id: approval.adult_id,
      requester_device_id: approval.requester_device_id,
      approver_device_id: approval.approver_device_id,
      operation_id: approval.operation_id,
      item_id: approval.item_id,
      base_version: approval.base_version,
      expected_content_sha256: approval.expected_content_sha256,
      title: approval.proposed_title,
      body: approval.proposed_body,
    };
    const serialized = JSON.stringify(payload);
    if (typeof serialized !== "string") throw new Error("Challenge serialization failed");
    const goCompatibleJSON = serialized.replace(/[<>&\u2028\u2029]/g, (character) => {
      switch (character) {
        case "<": return "\\u003c";
        case ">": return "\\u003e";
        case "&": return "\\u0026";
        case "\u2028": return "\\u2028";
        case "\u2029": return "\\u2029";
        default: return character;
      }
    });
    const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(goCompatibleJSON));
    return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
  } catch {
    throw new FamilyDeviceApprovalError(0, "This browser could not verify the exact challenge digest. No approval action was accepted.");
  }
}

export async function familyDeviceApprovalActionDigestMatches(approval: FamilyDeviceApproval): Promise<boolean> {
  return familyDeviceApprovalDigestFieldsAreValid(approval) &&
    await familyDeviceApprovalActionDigest(approval) === approval.action_sha256;
}

export async function prepareFamilyDeviceApproval(
  input: {
    requesterDeviceID: string;
    approverDeviceID: string;
    operationID: string;
    itemID: string;
    baseVersion: number;
    title: string;
    body: string;
    confirmExactAction: boolean;
  },
  fetcher: FetchLike = fetch,
): Promise<FamilyDeviceApproval> {
  requireExplicitConfirmation(input.confirmExactAction);
  if (!input.requesterDeviceID || !input.approverDeviceID || input.requesterDeviceID === input.approverDeviceID || !input.itemID || input.baseVersion < 1) {
    throw new FamilyDeviceApprovalError(400, "Choose one item and two distinct active synthetic device records.");
  }
  const response = await approvalRequest<FamilyApprovalEnvelope>(`${familyAPI}/device-approvals`, "POST", {
    contract_version: familyDeviceApprovalContractVersion,
    requester_device_id: input.requesterDeviceID,
    approver_device_id: input.approverDeviceID,
    operation_id: input.operationID,
    item_id: input.itemID,
    base_version: input.baseVersion,
    title: input.title.trim(),
    body: input.body.trim(),
    confirm_exact_action: true,
  }, fetcher);
  if (response.contract_version !== familyDeviceApprovalContractVersion || response.approval?.requester_device_id !== input.requesterDeviceID ||
    response.approval.approver_device_id !== input.approverDeviceID || response.approval.operation_id !== input.operationID ||
    response.approval.item_id !== input.itemID || response.approval.base_version !== input.baseVersion ||
    response.approval.proposed_title !== input.title.trim() || response.approval.proposed_body !== input.body.trim() ||
    !/^[0-9a-f]{64}$/.test(response.approval.expected_content_sha256) || !/^[0-9a-f]{64}$/.test(response.approval.action_sha256)) {
    throw new FamilyDeviceApprovalError(502, "BHG did not return the exact two-device action challenge.");
  }
  if (!await familyDeviceApprovalActionDigestMatches(response.approval)) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a challenge digest that does not bind its exact action fields.");
  }
  return response.approval;
}

export async function readFamilyDeviceApproval(approvalID: string, fetcher: FetchLike = fetch): Promise<FamilyDeviceApproval> {
  const response = await approvalRequest<FamilyApprovalEnvelope>(`${familyAPI}/device-approvals/${encodeURIComponent(approvalID)}`, "GET", undefined, fetcher);
  if (response.contract_version !== familyDeviceApprovalContractVersion || response.approval?.id !== approvalID) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a different approval challenge.");
  }
  if (!await familyDeviceApprovalActionDigestMatches(response.approval)) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a challenge digest that does not bind its exact action fields.");
  }
  return response.approval;
}

export async function readFamilyDeviceApprovalByOperation(operationID: string, fetcher: FetchLike = fetch): Promise<FamilyDeviceApproval> {
  if (!/^fsyncop_[0-9a-f]{32}$/.test(operationID)) throw new FamilyDeviceApprovalError(400, "The remembered operation ID is invalid.");
  const response = await approvalRequest<FamilyApprovalEnvelope>(`${familyAPI}/device-approvals/operations/${encodeURIComponent(operationID)}`, "GET", undefined, fetcher);
  if (response.contract_version !== familyDeviceApprovalContractVersion || response.approval?.operation_id !== operationID) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a challenge for a different operation.");
  }
  if (!await familyDeviceApprovalActionDigestMatches(response.approval)) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a challenge digest that does not bind its exact action fields.");
  }
  return response.approval;
}

async function familyDeviceApprovalResultDigest(approval: FamilyDeviceApproval): Promise<string> {
  if (!globalThis.crypto?.subtle || typeof TextEncoder === "undefined") {
    throw new FamilyDeviceApprovalError(0, "This browser cannot verify the exact saved result digest. No result was accepted.");
  }
  try {
    const bytes = new TextEncoder().encode(`${approval.proposed_title}\0${approval.proposed_body}`);
    const digest = await globalThis.crypto.subtle.digest("SHA-256", bytes);
    return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
  } catch {
    throw new FamilyDeviceApprovalError(0, "This browser could not verify the exact saved result digest. No result was accepted.");
  }
}

export async function readFamilyDeviceApprovalSyncReceipt(
  approval: FamilyDeviceApproval,
  confirmed: boolean,
  fetcher: FetchLike = fetch,
): Promise<FamilyDeviceSyncOperationReceipt> {
  requireExplicitConfirmation(confirmed);
  if (!approval || approval.state !== "consumed") {
    throw new FamilyDeviceApprovalError(409, "Readback is available only after the exact service challenge is marked consumed.");
  }
  if (!/^fapproval_[0-9a-f]{32}$/.test(approval.id) || !/^adult-synth-[a-z0-9-]{1,48}$/.test(approval.adult_id) ||
    !/^fdevice_[0-9a-f]{32}$/.test(approval.requester_device_id) || !/^fsyncop_[0-9a-f]{32}$/.test(approval.operation_id) ||
    !/^fitem_[0-9a-f]{32}$/.test(approval.item_id) || !Number.isSafeInteger(approval.base_version) ||
    approval.base_version < 1 || approval.base_version >= Number.MAX_SAFE_INTEGER ||
    !/^[0-9a-f]{64}$/.test(approval.expected_content_sha256) || !/^[0-9a-f]{64}$/.test(approval.action_sha256) ||
    typeof approval.proposed_title !== "string" || !approval.proposed_title.trim() || approval.proposed_title.trim() !== approval.proposed_title ||
    typeof approval.proposed_body !== "string" || !approval.proposed_body.trim() || approval.proposed_body.trim() !== approval.proposed_body) {
    throw new FamilyDeviceApprovalError(400, "The exact saved challenge metadata is invalid; no result was requested.");
  }
  if (!await familyDeviceApprovalActionDigestMatches(approval)) {
    throw new FamilyDeviceApprovalError(502, "The consumed challenge digest does not bind its exact action fields; no result was requested.");
  }

  const path = `${familyAPI}/devices/${encodeURIComponent(approval.requester_device_id)}/operations/${encodeURIComponent(approval.operation_id)}`;
  const response = await approvalRequest<{ contract_version: string; receipt: FamilyDeviceSyncOperationReceipt }>(path, "GET", undefined, fetcher);
  const receipt = response.receipt;
  if (response.contract_version !== familyDeviceSyncContractVersion || receipt?.contract_version !== familyDeviceSyncContractVersion ||
    receipt.operation_id !== approval.operation_id || receipt.device_id !== approval.requester_device_id ||
    receipt.item_id !== approval.item_id || receipt.base_version !== approval.base_version ||
    receipt.item_version !== approval.base_version + 1 || !Number.isSafeInteger(receipt.cursor) || receipt.cursor < 1 ||
    !/^[0-9a-f]{64}$/.test(receipt.content_sha256) || !Number.isFinite(Date.parse(receipt.committed_at))) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a sync receipt outside the exact consumed challenge.");
  }
  if (receipt.content_sha256 !== await familyDeviceApprovalResultDigest(approval)) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a receipt that does not match the exact approved wording. No result was accepted.");
  }
  return receipt;
}

export async function readFamilyDeviceApprovalWithCurrentOverview(
  readApproval: () => Promise<FamilyDeviceApproval>,
  fetcher: FetchLike = fetch,
): Promise<{ approval: FamilyDeviceApproval; overview: FamilySharingOverview }> {
  const approval = await readApproval();
  const overview = await loadFamilySharingOverview(fetcher);
  return { approval, overview };
}

/** Remount recovery reads the remembered challenge and current overview only. */
export async function recoverFamilyDeviceApprovalByOperation(
  operationID: string,
  expectedAdultID: string,
  fetcher: FetchLike = fetch,
): Promise<{ approval: FamilyDeviceApproval; overview: FamilySharingOverview }> {
  if (!expectedAdultID || !/^fsyncop_[0-9a-f]{32}$/.test(operationID)) {
    throw new FamilyDeviceApprovalError(400, "The remembered adult or operation ID is invalid.");
  }
  const recovered = await readFamilyDeviceApprovalWithCurrentOverview(
    () => readFamilyDeviceApprovalByOperation(operationID, fetcher), fetcher,
  );
  if (recovered.approval.adult_id !== expectedAdultID || recovered.overview.adult_id !== expectedAdultID ||
    recovered.approval.operation_id !== operationID) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a challenge outside the remembered adult and operation.");
  }
  return recovered;
}

export function familyDeviceApprovalExactChallengeMatches(expected: FamilyDeviceApproval, current: FamilyDeviceApproval): boolean {
  return /^[0-9a-f]{64}$/.test(expected.expected_content_sha256) && /^[0-9a-f]{64}$/.test(current.expected_content_sha256) &&
    /^[0-9a-f]{64}$/.test(expected.action_sha256) && /^[0-9a-f]{64}$/.test(current.action_sha256) &&
    current.id === expected.id && current.adult_id === expected.adult_id &&
    current.requester_device_id === expected.requester_device_id && current.approver_device_id === expected.approver_device_id &&
    current.operation_id === expected.operation_id && current.item_id === expected.item_id &&
    current.base_version === expected.base_version && current.expected_content_sha256 === expected.expected_content_sha256 &&
    current.proposed_title === expected.proposed_title && current.proposed_body === expected.proposed_body &&
    current.action_sha256 === expected.action_sha256 && current.created_at === expected.created_at && current.expires_at === expected.expires_at;
}

export function familyDeviceApprovalScopeMatches(approval: FamilyDeviceApproval, overview: FamilySharingOverview): boolean {
  const requester = overview.devices.find((device) => device.id === approval.requester_device_id);
  const approver = overview.devices.find((device) => device.id === approval.approver_device_id);
  const item = overview.items.find((candidate) => candidate.id === approval.item_id);
  if (!requester || !approver || !item) return false;
  return approval.adult_id === overview.adult_id && requester.adult_id === approval.adult_id &&
    approver.adult_id === approval.adult_id && Boolean(overview.compartment_id) &&
    requester.compartment_id === overview.compartment_id && approver.compartment_id === overview.compartment_id &&
    item.compartment_id === overview.compartment_id;
}

export function familyDeviceApprovalDisclosureState(
  approval: FamilyDeviceApproval | null,
  authenticatedAdultID: string,
  overview: FamilySharingOverview | null,
  overviewCurrent: boolean,
): "absent" | "unverified" | "different_adult" | "scope_changed" | "current" {
  if (!approval) return "absent";
  if (!overviewCurrent || !overview) return "unverified";
  if (authenticatedAdultID !== approval.adult_id || overview.adult_id !== approval.adult_id) return "different_adult";
  if (!familyDeviceApprovalScopeMatches(approval, overview)) return "scope_changed";
  return "current";
}

export function familyDeviceApprovalAdultChanged(previousAdultID: string, nextAdultID: string): boolean {
  return Boolean(previousAdultID && nextAdultID && previousAdultID !== nextAdultID);
}

export async function approveFamilyDeviceActionAfterRevalidation(
  expected: FamilyDeviceApproval,
  actorDeviceID: string,
  confirmed: boolean,
  fetcher: FetchLike = fetch,
  now = new Date(),
): Promise<{ approval: FamilyDeviceApproval; overview: FamilySharingOverview }> {
  requireExplicitConfirmation(confirmed);
  if (expected.state !== "pending") {
    throw new FamilyDeviceApprovalError(409, "Reload a pending challenge before approval. No approval request was sent.");
  }
  if (actorDeviceID !== expected.approver_device_id) {
    throw new FamilyDeviceApprovalError(400, "Only the designated synthetic approver record can approve this action.");
  }
  const { approval: current, overview } = await readFamilyDeviceApprovalWithCurrentOverview(
    () => readFamilyDeviceApproval(expected.id, fetcher), fetcher,
  );
  if (!familyDeviceApprovalExactChallengeMatches(expected, current)) {
    throw new FamilyDeviceApprovalError(409, "The exact challenge fields changed. Reload and review the current challenge before approving.");
  }
  if (current.state !== "pending") {
    const terminalStatus = current.state === "expired" || current.state === "revoked" ? 410 : 409;
    throw new FamilyDeviceApprovalError(terminalStatus, "The current challenge is no longer pending. No approval request was sent.");
  }
  const expiry = Date.parse(current.expires_at);
  if (!Number.isFinite(expiry) || now.getTime() >= expiry) {
    throw new FamilyDeviceApprovalError(410, "The current challenge expired. No approval request was sent.");
  }
  if (!familyDeviceApprovalBaseMatches(current, overview.items.find((item) => item.id === current.item_id))) {
    throw new FamilyDeviceApprovalError(409, "The exact item version or digest changed. No approval request was sent.");
  }
  if (!familyDeviceApprovalParticipantsAreActive(current, overview.devices)) {
    throw new FamilyDeviceApprovalError(410, "A participating synthetic device is no longer active. No approval request was sent.");
  }
  if (!familyDeviceApprovalScopeMatches(current, overview)) {
    throw new FamilyDeviceApprovalError(409, "The owner, device, or item compartment scope changed. No approval request was sent.");
  }
  const approved = await approveFamilyDeviceAction(current, actorDeviceID, confirmed, fetcher);
  return { approval: approved, overview };
}

export function familyDeviceApprovalBaseMatches(approval: FamilyDeviceApproval, item?: FamilySharingItemSummary): boolean {
  return Boolean(item && item.id === approval.item_id && item.version === approval.base_version &&
    item.content_sha256 === approval.expected_content_sha256);
}

export function familyDeviceApprovalParticipantsAreActive(approval: FamilyDeviceApproval, devices: FamilySharingDevice[]): boolean {
  if (approval.requester_device_id === approval.approver_device_id) return false;
  return devices.some((device) => device.id === approval.requester_device_id && device.state === "active") &&
    devices.some((device) => device.id === approval.approver_device_id && device.state === "active");
}

export type FamilyDeviceApprovalIdentityBinding = {
  adult_id: string;
  requester_device_id: string;
  approver_device_id: string;
  item_id: string;
  base_version: number;
  expected_content_sha256: string;
};

export type FamilyDeviceApprovalIdentityPrecondition = {
  state: "ready" | "incomplete" | "offline" | "unpaired" | "revoked" | "scope_changed" | "stale_item";
  ready: boolean;
  message: string;
};

export function assessFamilyDeviceApprovalIdentityPrecondition(
  binding: FamilyDeviceApprovalIdentityBinding,
  overview: FamilySharingOverview | null,
  overviewCurrent = true,
): FamilyDeviceApprovalIdentityPrecondition {
  if (!overviewCurrent || !overview) {
    return { state: "offline", ready: false, message: "The current owner and device overview is unavailable or offline. Approval, revocation, and execution are blocked until a fresh online read succeeds." };
  }
  if (!/^adult-synth-[a-z0-9-]{1,48}$/.test(binding.adult_id) || !/^fdevice_[0-9a-f]{32}$/.test(binding.requester_device_id) ||
    !/^fdevice_[0-9a-f]{32}$/.test(binding.approver_device_id) || binding.requester_device_id === binding.approver_device_id ||
    !/^fitem_[0-9a-f]{32}$/.test(binding.item_id) || !Number.isSafeInteger(binding.base_version) || binding.base_version < 1 ||
    !/^[0-9a-f]{64}$/.test(binding.expected_content_sha256)) {
    return { state: "incomplete", ready: false, message: "Choose one exact item and two distinct synthetic device records before preparing an action." };
  }
  if (overview.adult_id !== binding.adult_id || !overview.compartment_id) {
    return { state: "scope_changed", ready: false, message: "The authenticated adult or current owner compartment changed. This exact device challenge is blocked." };
  }
  const requester = overview.devices.find((device) => device.id === binding.requester_device_id);
  const approver = overview.devices.find((device) => device.id === binding.approver_device_id);
  if (!requester || !approver) {
    return { state: "unpaired", ready: false, message: "One or both device IDs are absent from the current owner overview. Treat a missing record as unpaired or unavailable; this challenge is blocked." };
  }
  if (requester.state === "revoked" || approver.state === "revoked") {
    return { state: "revoked", ready: false, message: "A device record bound to this action is revoked. Approval, revocation, and execution are blocked until a new exact challenge uses current active records." };
  }
  if (requester.state !== "active" || approver.state !== "active") {
    return { state: "unpaired", ready: false, message: "Both exact device records must be present and active in the current owner overview. An inactive record is treated as unpaired or unavailable." };
  }
  if (requester.adult_id !== binding.adult_id || approver.adult_id !== binding.adult_id ||
    requester.compartment_id !== overview.compartment_id || approver.compartment_id !== overview.compartment_id) {
    return { state: "scope_changed", ready: false, message: "The requester or approver record no longer belongs to this adult's current compartment. This challenge is blocked." };
  }
  const item = overview.items.find((candidate) => candidate.id === binding.item_id);
  if (!item || item.compartment_id !== overview.compartment_id || item.version !== binding.base_version ||
    item.content_sha256 !== binding.expected_content_sha256) {
    return { state: "stale_item", ready: false, message: "The exact item version or digest no longer matches this challenge. It is stale and cannot be approved or executed." };
  }
  return { state: "ready", ready: true, message: "The fresh overview confirms two active synthetic device records and the exact item checkpoint for this adult and compartment." };
}

export function FamilyDeviceApprovalIdentityPreconditionNotice({ binding, overview, overviewCurrent, challengeID, actionSHA256 }: {
  binding: FamilyDeviceApprovalIdentityBinding;
  overview: FamilySharingOverview | null;
  overviewCurrent: boolean;
  challengeID?: string;
  actionSHA256?: string;
}) {
  const readiness = assessFamilyDeviceApprovalIdentityPrecondition(binding, overview, overviewCurrent);
  const expectedSetup = readiness.state === "incomplete";
  return <aside role={readiness.ready || expectedSetup ? "status" : "alert"} aria-label="Device identity and pairing precondition" className="family-device-approval__boundary">
    <strong>{readiness.ready ? "Synthetic device record check is current" : expectedSetup ? "Select the exact item and device records" : "Device approval precondition blocked"}</strong>
    {challengeID && <span>Exact challenge <code>{challengeID}</code> binds adult <code>{binding.adult_id}</code>, requester <code>{binding.requester_device_id}</code>, approver <code>{binding.approver_device_id}</code>, item <code>{binding.item_id}</code> version {binding.base_version} and digest <code>{binding.expected_content_sha256}</code>{actionSHA256 ? `, action digest ${actionSHA256}` : ""}.</span>}
    <span>{readiness.message}</span>
    <span>The API exposes synthetic active/revoked records only. A ready synthetic check does not prove native device pairing, phone presence, two separately authenticated adults, or owner verification; the API has no native pairing-status field.</span>
  </aside>;
}

export function familyDeviceApprovalTimeWindowOpen(approval: Pick<FamilyDeviceApproval, "expires_at">, now = Date.now()): boolean {
  const expiresAt = Date.parse(approval.expires_at);
  return Number.isFinite(expiresAt) && Number.isFinite(now) && now < expiresAt;
}

export function canProceedWithFamilyDeviceApproval(input: {
  state: FamilyDeviceApproval["state"];
  baseMatches: boolean;
  participantsActive: boolean;
  confirmed: boolean;
  busy: boolean;
  expiresAt: string;
  actionSHA256: string;
  now?: number;
}): boolean {
  return (input.state === "pending" || input.state === "approved") && input.baseMatches && input.participantsActive &&
    familyDeviceApprovalTimeWindowOpen({ expires_at: input.expiresAt }, input.now) &&
    /^[0-9a-f]{64}$/.test(input.actionSHA256) && input.confirmed && !input.busy;
}

export function FamilyDeviceApprovalStaleChallengeNotice({ approval, baseMatches }: {
  approval: FamilyDeviceApproval;
  baseMatches: boolean;
}) {
  if ((approval.state !== "pending" && approval.state !== "approved") || baseMatches) return null;
  return <p role="alert" className="family-device-approval__state is-error">The current item version or digest no longer matches this challenge. It cannot be approved or executed. Refresh the records and prepare a new exact action.</p>;
}

export function FamilyDeviceApprovalChangedScopeNotice({ approval, scopeMatches }: {
  approval: FamilyDeviceApproval;
  scopeMatches: boolean;
}) {
  if ((approval.state !== "pending" && approval.state !== "approved") || scopeMatches) return null;
  return <p role="alert" className="family-device-approval__state is-error">The current owner, device, or item compartment no longer matches this challenge. It cannot be approved or executed. Refresh the records and prepare a new exact action.</p>;
}

export function FamilyDeviceApprovalScopeRecoveryNotice({ state }: {
  state: Exclude<ReturnType<typeof familyDeviceApprovalDisclosureState>, "absent" | "current">;
}) {
  if (state === "different_adult") {
    return <p role="alert" className="family-device-approval__state is-error">The authenticated adult or private compartment changed. Previous challenge wording and result are hidden. Review this adult’s own current records before preparing a new action.</p>;
  }
  if (state === "scope_changed") {
    return <p role="alert" className="family-device-approval__state is-error">The current item, device, or compartment scope no longer matches this challenge. Its action wording and result are hidden; reload the exact challenge after reviewing current records.</p>;
  }
  return <p role="alert" className="family-device-approval__state is-error">The current owner and device overview is not verified. Previous challenge wording and result are hidden until a fresh read confirms the same adult and compartment.</p>;
}

export function FamilyDeviceApprovalChallengeDisclosure({
  approval,
  authenticatedAdultID,
  overview,
  overviewCurrent,
  children,
}: {
  approval: FamilyDeviceApproval | null;
  authenticatedAdultID: string;
  overview: FamilySharingOverview | null;
  overviewCurrent: boolean;
  children: ReactNode;
}) {
  const state = familyDeviceApprovalDisclosureState(approval, authenticatedAdultID, overview, overviewCurrent);
  if (state === "absent") return null;
  if (state !== "current") return <FamilyDeviceApprovalScopeRecoveryNotice state={state} />;
  return <>{children}</>;
}

export function FamilyDeviceApprovalUnavailableParticipantsNotice({ approval, participantsActive }: {
  approval: FamilyDeviceApproval;
  participantsActive: boolean;
}) {
  if (participantsActive) return null;
  if (approval.state === "pending" || approval.state === "approved") {
    return <p role="alert" className="family-device-approval__state is-error">One or both exact synthetic device records are no longer active. This challenge cannot be approved, revoked, or executed. Refresh the current device records and prepare a new exact challenge after both records are active.</p>;
  }
  if (approval.state === "revoked") {
    return <p role="alert" className="family-device-approval__state is-error">The service marked this challenge revoked after a participating synthetic device was revoked. Review the current active records before preparing a new action.</p>;
  }
  if (approval.state === "consumed") {
    return <p role="alert" className="family-device-approval__state is-error">A participating synthetic device is no longer active. Its prior result receipt is hidden; refresh the current device records before any exact readback.</p>;
  }
  return null;
}

export function FamilyDeviceApprovalRevokedChallengeNotice({ approval }: { approval: FamilyDeviceApproval }) {
  if (approval.state !== "revoked") return null;
  return <p role="alert" className="family-device-approval__state is-error">
    The service marked this exact challenge revoked. It is terminal and cannot be approved or executed. Review the current item and device records before preparing a new challenge.
  </p>;
}

export function FamilyDeviceApprovalChallengeActions({ approval, uncertainResponse = false, children }: {
  approval: FamilyDeviceApproval;
  uncertainResponse?: boolean;
  children: ReactNode;
}) {
  if (uncertainResponse || (approval.state !== "pending" && approval.state !== "approved")) return null;
  return <>{children}</>;
}

export function FamilyDeviceApprovalUncertainResponseNotice({ approvalID }: { approvalID: string }) {
  return <p role="alert" className="family-device-approval__state is-error">
    Approval response for challenge <code>{approvalID}</code> is unknown. The request may have reached the service. Do not approve or revoke it again until you reload this exact challenge and read its current owner, device, and item state. No action is replayed automatically.
  </p>;
}

export function FamilyDeviceApprovalExpiredChallengeNotice({ approval, now = Date.now() }: { approval: FamilyDeviceApproval; now?: number }) {
  if (approval.state !== "expired") {
    if (approval.state !== "pending" && approval.state !== "approved") return null;
    const expiresAt = Date.parse(approval.expires_at);
    if (Number.isFinite(expiresAt) && now < expiresAt) return null;
    return <p role="alert" className="family-device-approval__state is-error">
      {!Number.isFinite(expiresAt)
        ? "This challenge has no valid expiry time. Refresh the exact challenge before any further action."
        : "The displayed challenge expiry time has passed. Refresh its service state; this panel will not approve, revoke, or execute it. No action request was sent."}
    </p>;
  }
  return <p role="alert" className="family-device-approval__state is-error">
    The service marked this challenge expired at {actionTime(approval.expires_at)}. It cannot be approved or executed, and expiry did not apply the proposed item change. Review the current item version and digest plus both active synthetic device records, then prepare a new exact challenge.
  </p>;
}

export async function approveFamilyDeviceAction(approval: FamilyDeviceApproval, actorDeviceID: string, confirmed: boolean, fetcher: FetchLike = fetch): Promise<FamilyDeviceApproval> {
  requireExplicitConfirmation(confirmed);
  if (actorDeviceID !== approval.approver_device_id) throw new FamilyDeviceApprovalError(400, "Only the designated synthetic approver record can approve this action.");
  if (!await familyDeviceApprovalActionDigestMatches(approval)) {
    throw new FamilyDeviceApprovalError(502, "The challenge digest does not bind its exact action fields. No approval request was sent.");
  }
  return updateFamilyDeviceApproval(approval, "approve", actorDeviceID, confirmed, fetcher);
}

export async function revokeFamilyDeviceAction(approval: FamilyDeviceApproval, actorDeviceID: string, confirmed: boolean, fetcher: FetchLike = fetch): Promise<FamilyDeviceApproval> {
  requireExplicitConfirmation(confirmed);
  if (actorDeviceID !== approval.requester_device_id && actorDeviceID !== approval.approver_device_id) {
    throw new FamilyDeviceApprovalError(400, "Choose one of the exact synthetic participants to revoke this action.");
  }
  if (!await familyDeviceApprovalActionDigestMatches(approval)) {
    throw new FamilyDeviceApprovalError(502, "The challenge digest does not bind its exact action fields. No revoke request was sent.");
  }
  return updateFamilyDeviceApproval(approval, "revoke", actorDeviceID, confirmed, fetcher);
}

async function updateFamilyDeviceApproval(approval: FamilyDeviceApproval, action: "approve" | "revoke", actorDeviceID: string, confirmed: boolean, fetcher: FetchLike): Promise<FamilyDeviceApproval> {
  const response = await approvalRequest<FamilyApprovalEnvelope>(`${familyAPI}/device-approvals/${encodeURIComponent(approval.id)}/${action}`, "POST", {
    contract_version: familyDeviceApprovalContractVersion,
    actor_device_id: actorDeviceID,
    action_sha256: approval.action_sha256,
    confirm_exact_action: confirmed,
  }, fetcher);
  const expectedState = action === "approve" ? "approved" : "revoked";
  if (response.contract_version !== familyDeviceApprovalContractVersion || response.approval?.id !== approval.id ||
    response.approval.state !== expectedState || !familyDeviceApprovalExactChallengeMatches(approval, response.approval) ||
    !await familyDeviceApprovalActionDigestMatches(response.approval)) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a different approval state.");
  }
  return response.approval;
}

export async function executeFamilyDeviceAction(approval: FamilyDeviceApproval, requesterDeviceID: string, confirmed: boolean, fetcher: FetchLike = fetch): Promise<FamilyDeviceApprovalResult["result"]> {
  requireExplicitConfirmation(confirmed);
  if (requesterDeviceID !== approval.requester_device_id) throw new FamilyDeviceApprovalError(400, "Only the designated synthetic requester record can execute this action.");
  if (!await familyDeviceApprovalActionDigestMatches(approval)) {
    throw new FamilyDeviceApprovalError(502, "The challenge digest does not bind its exact action fields. No execution request was sent.");
  }
  const response = await approvalRequest<FamilyDeviceApprovalResult>(`${familyAPI}/device-approvals/${encodeURIComponent(approval.id)}/execute`, "POST", {
    contract_version: familyDeviceApprovalContractVersion,
    requester_device_id: requesterDeviceID,
    action_sha256: approval.action_sha256,
    confirm_exact_action: true,
  }, fetcher);
  if (response.contract_version !== familyDeviceApprovalContractVersion || response.result?.contract_version !== familyDeviceSyncContractVersion ||
    response.result.item?.id !== approval.item_id || response.result.item.version !== approval.base_version + 1 ||
    response.result.item.title !== approval.proposed_title || response.result.item.body !== approval.proposed_body ||
    !Number.isSafeInteger(response.result.cursor) || response.result.cursor <= 0 || typeof response.result.replayed !== "boolean" ||
    !/^[0-9a-f]{64}$/.test(response.result.item.content_sha256)) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a result outside the approved item and version.");
  }
  if (response.result.item.content_sha256 !== await familyDeviceApprovalResultDigest(approval)) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a result digest that does not match the exact approved wording. Reload the challenge before accepting a result.");
  }
  return response.result;
}

/** UI-side preflight only; the service must still recheck authority atomically at execution. */
export async function executeFamilyDeviceActionAfterRevalidation(
  expected: FamilyDeviceApproval,
  requesterDeviceID: string,
  confirmed: boolean,
  fetcher: FetchLike = fetch,
  now = new Date(),
): Promise<FamilyDeviceApprovalResult["result"]> {
  requireExplicitConfirmation(confirmed);
  if (expected.state !== "approved") {
    throw new FamilyDeviceApprovalError(409, "Reload an approved challenge before execution. No execution request was sent.");
  }
  if (requesterDeviceID !== expected.requester_device_id) {
    throw new FamilyDeviceApprovalError(400, "Only the designated synthetic requester record can execute this action.");
  }

  const { approval: current, overview } = await readFamilyDeviceApprovalWithCurrentOverview(
    () => readFamilyDeviceApproval(expected.id, fetcher), fetcher,
  );
  if (!familyDeviceApprovalExactChallengeMatches(expected, current)) {
    throw new FamilyDeviceApprovalError(409, "The exact challenge fields changed. Reload and review the current challenge before execution.");
  }
  if (current.state !== "approved") {
    const terminalStatus = current.state === "expired" || current.state === "revoked" ? 410 : 409;
    throw new FamilyDeviceApprovalError(terminalStatus, "The current challenge is no longer approved. No execution request was sent; reload and use result recovery if it was already consumed.");
  }
  const expiry = Date.parse(current.expires_at);
  if (!Number.isFinite(expiry) || now.getTime() >= expiry) {
    throw new FamilyDeviceApprovalError(410, "The current challenge expired. No execution request was sent.");
  }
  if (!familyDeviceApprovalBaseMatches(current, overview.items.find((item) => item.id === current.item_id))) {
    throw new FamilyDeviceApprovalError(409, "The exact item version or digest changed. No execution request was sent.");
  }
  if (!familyDeviceApprovalParticipantsAreActive(current, overview.devices)) {
    throw new FamilyDeviceApprovalError(410, "A participating synthetic device is no longer active. No execution request was sent.");
  }
  if (!familyDeviceApprovalScopeMatches(current, overview)) {
    throw new FamilyDeviceApprovalError(409, "The owner, device, or item compartment scope changed. No execution request was sent.");
  }
  return executeFamilyDeviceAction(current, requesterDeviceID, confirmed, fetcher);
}

function newOperationID(): string {
  const bytes = new Uint8Array(16);
  globalThis.crypto.getRandomValues(bytes);
  return `fsyncop_${Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("")}`;
}

function actionTime(value: string): string {
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? "unknown" : parsed.toLocaleString();
}

export function FamilyDeviceApprovalResultRecovery({ approval, confirmed, disabled, onConfirm, onReadReceipt }: {
  approval: FamilyDeviceApproval;
  confirmed: boolean;
  disabled: boolean;
  onConfirm: (confirmed: boolean) => void;
  onReadReceipt: () => void;
}) {
  return <section className="family-device-approval__recovery" aria-label="Read consumed action result">
    <strong>This exact challenge was already consumed</strong>
    <p>The action already executed. Read its redacted receipt by the exact operation ID. This is a read only request and will not execute or replay the action.</p>
    <dl>
      <div><dt>Operation</dt><dd><code>{approval.operation_id}</code></dd></div>
      <div><dt>Item and base</dt><dd><code>{approval.item_id} | v{approval.base_version}</code></dd></div>
      <div><dt>Action digest</dt><dd><code>{approval.action_sha256}</code></dd></div>
    </dl>
    <label className="family-device-approval__check"><input type="checkbox" checked={confirmed} onChange={(event) => onConfirm(event.target.checked)} disabled={disabled} /> I reviewed this consumed challenge and want to read its existing operation receipt.</label>
    <button type="button" disabled={disabled || !confirmed} onClick={onReadReceipt}>Read existing result receipt</button>
  </section>;
}

export function FamilyDeviceApprovalSyncReceipt({ receipt }: { receipt: FamilyDeviceSyncOperationReceipt }) {
  return <div className="family-device-approval__receipt" role="status" aria-label="Read only sync operation receipt">
    <strong>Read only result receipt · item version {receipt.item_version}</strong>
    <span>The service confirms this exact operation committed. No write or retry was sent.</span>
    <code>{receipt.operation_id} · {receipt.device_id} · {receipt.item_id}</code>
    <code>Base v{receipt.base_version} → v{receipt.item_version} · cursor {receipt.cursor}</code>
    <code>SHA-256 {receipt.content_sha256} · {actionTime(receipt.committed_at)}</code>
  </div>;
}

export function FamilyDeviceApprovalRehearsal({ fetcher = fetch }: { fetcher?: FetchLike }) {
  const [phase, setPhase] = useState<"loading" | "ready" | "blocked">("loading");
  const [adultID, setAdultID] = useState("");
  const [currentOverview, setCurrentOverview] = useState<FamilySharingOverview | null>(null);
  const [currentOverviewFresh, setCurrentOverviewFresh] = useState(false);
  const [items, setItems] = useState<FamilySharingItemSummary[]>([]);
  const [devices, setDevices] = useState<FamilySharingDevice[]>([]);
  const [requesterID, setRequesterID] = useState("");
  const [approverID, setApproverID] = useState("");
  const [itemID, setItemID] = useState("");
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [operationID, setOperationID] = useState("");
  const [challengeID, setChallengeID] = useState("");
  const [approval, setApproval] = useState<FamilyDeviceApproval | null>(null);
  const [approvalClock, setApprovalClock] = useState(() => Date.now());
  const [reviewedActionKey, setReviewedActionKey] = useState("");
  const [approveConfirmed, setApproveConfirmed] = useState(false);
  const [approvalResponseUncertain, setApprovalResponseUncertain] = useState(false);
  const [revokeConfirmed, setRevokeConfirmed] = useState(false);
  const [executeConfirmed, setExecuteConfirmed] = useState(false);
  const [recoveryConfirmed, setRecoveryConfirmed] = useState(false);
  const [busy, setBusy] = useState("");
  const [uncertainPreparation, setUncertainPreparation] = useState(false);
  const [rememberedOperationPending, setRememberedOperationPending] = useState(false);
  const [tabRecoveryAvailable, setTabRecoveryAvailable] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [receipt, setReceipt] = useState<FamilyDeviceApprovalResult["result"] | null>(null);
  const [syncReceipt, setSyncReceipt] = useState<FamilyDeviceSyncOperationReceipt | null>(null);

  useEffect(() => {
    if (!approval || (approval.state !== "pending" && approval.state !== "approved")) return;
    const expiresAt = Date.parse(approval.expires_at);
    if (!Number.isFinite(expiresAt)) {
      setApprovalClock(Date.now());
      return;
    }
    const timeout = setTimeout(() => setApprovalClock(Date.now()), Math.max(0, expiresAt - Date.now() + 20));
    return () => clearTimeout(timeout);
  }, [approval?.id, approval?.state, approval?.expires_at]);

  function applySyntheticOverview(overview: FamilySharingOverview) {
    setReviewedActionKey("");
    setCurrentOverview(overview);
    setCurrentOverviewFresh(true);
    const scopedItems = overview.items.filter((item) => item.compartment_id === overview.compartment_id);
    const activeDevices = overview.devices.filter((device) => device.state === "active" && device.adult_id === overview.adult_id &&
      device.compartment_id === overview.compartment_id);
    const nextRequesterID = activeDevices.some((device) => device.id === requesterID) ? requesterID : activeDevices[0]?.id ?? "";
    const nextApproverID = activeDevices.some((device) => device.id === approverID && device.id !== nextRequesterID)
      ? approverID
      : activeDevices.find((device) => device.id !== nextRequesterID)?.id ?? "";
    setAdultID(overview.adult_id);
    setItems(scopedItems);
    setDevices(activeDevices);
    setRequesterID(nextRequesterID);
    setApproverID(nextApproverID);
    setItemID((current) => scopedItems.some((candidate) => candidate.id === current) ? current : scopedItems[0]?.id ?? "");
    if (approval && (approval.state === "pending" || approval.state === "approved") &&
        !familyDeviceApprovalBaseMatches(approval, overview.items.find((candidate) => candidate.id === approval.item_id))) {
      setApproveConfirmed(false);
      setExecuteConfirmed(false);
    }
  }

  useEffect(() => {
    let active = true;
    loadFamilySharingOverview(fetcher).then((overview) => {
      if (!active) return;
      applySyntheticOverview(overview);
      setApproval(null);
      setChallengeID("");
      setOperationID("");
      setReceipt(null);
      setSyncReceipt(null);
      setReviewedActionKey("");
      setApproveConfirmed(false);
      setApprovalResponseUncertain(false);
      setRevokeConfirmed(false);
      setExecuteConfirmed(false);
      setRecoveryConfirmed(false);
      setUncertainPreparation(false);
      setRememberedOperationPending(false);
      setTabRecoveryAvailable(true);
      setError("");
      setNotice("");
      setPhase("ready");
      const rememberedOperation = readRememberedFamilyDeviceApprovalOperation(browserSessionStorage(), overview.adult_id);
      if (rememberedOperation) {
        setTabRecoveryAvailable(true);
        setOperationID(rememberedOperation);
        setRememberedOperationPending(true);
        setNotice("Checking the service for the exact synthetic operation remembered by this tab. This is a read only lookup; BHG will not retry an action automatically.");
        setBusy("lookup");
        void recoverFamilyDeviceApprovalByOperation(rememberedOperation, overview.adult_id, fetcher)
          .then(({ approval: savedApproval, overview: freshOverview }) => {
            if (!active) return;
            applySyntheticOverview(freshOverview);
            setApproval(savedApproval);
            setChallengeID(savedApproval.id);
            setRequesterID(savedApproval.requester_device_id);
            setApproverID(savedApproval.approver_device_id);
            setItemID(savedApproval.item_id);
            setRememberedOperationPending(false);
            setNotice("Recovered the exact server challenge by its opaque operation ID. Review the current state; no action was retried.");
          }).catch((cause: unknown) => {
            if (!active) return;
            if (cause instanceof FamilyDeviceApprovalError && cause.status === 404) {
              setNotice("This tab remembered an operation ID, but the service has no visible challenge yet. No action was retried. Re-enter the exact synthetic wording, review it, then explicitly retry using the same operation ID.");
              return;
            }
            setError(cause instanceof Error ? cause.message : "BHG could not look up the remembered synthetic operation.");
          }).finally(() => {
            if (active) setBusy("");
          });
      }
    }).catch((cause: unknown) => {
      if (!active) return;
      setError(cause instanceof Error ? cause.message : "BHG could not load synthetic devices and items.");
      setPhase("blocked");
    });
    return () => { active = false; };
  }, [fetcher]);

  const requester = devices.find((device) => device.id === requesterID);
  const approver = devices.find((device) => device.id === approverID);
  const item = items.find((candidate) => candidate.id === itemID);
  const setupIdentityBinding: FamilyDeviceApprovalIdentityBinding = {
    adult_id: adultID,
    requester_device_id: requester?.id ?? requesterID,
    approver_device_id: approver?.id ?? approverID,
    item_id: item?.id ?? itemID,
    base_version: item?.version ?? 0,
    expected_content_sha256: item?.content_sha256 ?? "",
  };
  const setupIdentityPrecondition = assessFamilyDeviceApprovalIdentityPrecondition(setupIdentityBinding, currentOverview, currentOverviewFresh);
  const exactActionReviewKey = familyDeviceApprovalReviewKey({
    adultID,
    ownerCompartmentID: currentOverview?.compartment_id ?? "",
    requesterDeviceID: requester?.id ?? requesterID,
    requesterCompartmentID: requester?.compartment_id ?? "",
    approverDeviceID: approver?.id ?? approverID,
    approverCompartmentID: approver?.compartment_id ?? "",
    itemID: item?.id ?? itemID,
    itemCompartmentID: item?.compartment_id ?? "",
    itemVersion: item?.version ?? null,
    itemContentSHA256: item?.content_sha256 ?? "",
    title,
    body,
  });
  const exactConfirmed = familyDeviceApprovalReviewIsCurrent(reviewedActionKey, exactActionReviewKey);
  const approvedBaseItem = approval ? items.find((candidate) => candidate.id === approval.item_id) : undefined;
  const approvalBaseIsCurrent = Boolean(approval && familyDeviceApprovalBaseMatches(approval, approvedBaseItem));
  const approvalParticipantsActive = Boolean(approval && familyDeviceApprovalParticipantsAreActive(approval, devices));
  const approvalScopeIsCurrent = Boolean(approval && currentOverview && familyDeviceApprovalScopeMatches(approval, currentOverview));
  const approvalActionable = Boolean(approval && familyDeviceApprovalTimeWindowOpen(approval, approvalClock) && /^[0-9a-f]{64}$/.test(approval.action_sha256));
  const approvalIdentityPrecondition = approval
    ? assessFamilyDeviceApprovalIdentityPrecondition(approval, currentOverview, currentOverviewFresh)
    : null;
  const approvalCanProceed = approvalActionable && approvalBaseIsCurrent && approvalParticipantsActive && approvalScopeIsCurrent &&
    approvalIdentityPrecondition?.ready === true;
  const challengeInProgress = approval?.state === "pending" || approval?.state === "approved";
  const formLocked = familyDeviceApprovalFieldsLocked({ busy: busy !== "", uncertainPreparation, challengeInProgress });

  function clearFreshOperationID() {
    if (!uncertainPreparation && !rememberedOperationPending) setOperationID("");
  }

  function clearPriorAdultApprovalState() {
    setApproval(null);
    setChallengeID("");
    setOperationID("");
    setTitle("");
    setBody("");
    setReceipt(null);
    setSyncReceipt(null);
    setReviewedActionKey("");
    setApproveConfirmed(false);
    setApprovalResponseUncertain(false);
    setRevokeConfirmed(false);
    setExecuteConfirmed(false);
    setRecoveryConfirmed(false);
    setUncertainPreparation(false);
    setRememberedOperationPending(false);
    setTabRecoveryAvailable(true);
  }

  async function refreshSyntheticRecords(): Promise<boolean> {
    const previousAdultID = currentOverview?.adult_id ?? adultID;
    setCurrentOverviewFresh(false);
    try {
      const overview = await loadFamilySharingOverview(fetcher);
      const adultChanged = familyDeviceApprovalAdultChanged(previousAdultID, overview.adult_id);
      if (adultChanged) clearPriorAdultApprovalState();
      applySyntheticOverview(overview);
      return adultChanged;
    } catch (cause) {
      setCurrentOverviewFresh(false);
      throw cause;
    }
  }

  async function run(name: string, operation: () => Promise<void>) {
    setBusy(name);
    setError("");
    setNotice("");
    try {
      await operation();
      if (name === "prepare" || name === "reload") setUncertainPreparation(false);
      if (name === "prepare" || name === "reload") setApprovalResponseUncertain(false);
    } catch (cause) {
      if (cause instanceof FamilyDeviceApprovalError &&
        (cause.status === 0 || cause.status >= 500 || cause.status === 401 || cause.status === 403 || cause.status === 404)) {
        setCurrentOverviewFresh(false);
      }
      if (name === "prepare" && cause instanceof FamilyDeviceApprovalError && (cause.status === 0 || cause.status >= 500)) {
        setUncertainPreparation(true);
        setReviewedActionKey("");
      }
      if (name === "prepare" && cause instanceof FamilyDeviceApprovalError && cause.status === 409 && operationID) {
        try {
          const savedApproval = await readFamilyDeviceApprovalByOperation(operationID, fetcher);
          setApproval(savedApproval);
          setChallengeID(savedApproval.id);
          setRequesterID(savedApproval.requester_device_id);
          setApproverID(savedApproval.approver_device_id);
          setItemID(savedApproval.item_id);
          setUncertainPreparation(false);
          setRememberedOperationPending(false);
          setReviewedActionKey("");
          setError("");
          setNotice("The service already has a challenge for this operation ID. Its exact saved action is shown below; no new challenge or action was created.");
          return;
        } catch {
          // Keep the original conflict visible if no existing challenge can be read.
        }
      }
      if (name === "approve") {
        setApproveConfirmed(false);
        if (familyDeviceApprovalResponseNeedsReadback(cause)) setApprovalResponseUncertain(true);
      }
      if (name === "execute") setExecuteConfirmed(false);
      if (name === "recover" || name === "receipt-readback") setRecoveryConfirmed(false);
      if (name === "revoke") setRevokeConfirmed(false);
      if ((name === "approve" || name === "execute" || name === "recover" || name === "revoke") && cause instanceof FamilyDeviceApprovalError &&
        (cause.status === 409 || cause.status === 410) && approval) {
        try {
          const { approval: latestApproval, overview } = await readFamilyDeviceApprovalWithCurrentOverview(
            () => readFamilyDeviceApproval(approval.id, fetcher), fetcher,
          );
          applySyntheticOverview(overview);
          setApproval(latestApproval);
          setRequesterID(latestApproval.requester_device_id);
          setApproverID(latestApproval.approver_device_id);
          setItemID(latestApproval.item_id);
          setApproveConfirmed(false);
          setExecuteConfirmed(false);
        } catch {
          // Do not leave stale challenge controls enabled if current state cannot be read.
          setApproval(null);
          setCurrentOverviewFresh(false);
        }
      }
      setError(cause instanceof Error ? cause.message : "The synthetic approval request failed. Reload and review the current state.");
    } finally {
      setBusy("");
    }
  }

  return <section className="family-device-approval" aria-labelledby="family-device-approval-title">
    <header className="family-device-approval__header">
      <div>
        <span className="family-device-approval__eyebrow">F23 | SYNTHETIC APPROVAL REHEARSAL</span>
        <h2 id="family-device-approval-title">Review one exact device action</h2>
        <p>Prepare a short lived challenge, review it as the named synthetic approver, then execute the same item change once.</p>
      </div>
      <div className="family-device-approval__header-actions">
        {adultID && <code>{adultID}</code>}
        {phase === "ready" && <button type="button" disabled={busy !== ""} onClick={() => run("refresh", async () => {
          setReceipt(null);
          setSyncReceipt(null);
          setRecoveryConfirmed(false);
          const adultChanged = await refreshSyntheticRecords();
          setNotice(adultChanged
            ? "The authenticated adult changed. Previous challenge wording and result were cleared; review this adult’s own compartment and device records."
            : "Synthetic device and item records refreshed from the service.");
        })}>{busy === "refresh" ? "Refreshing…" : "Refresh records"}</button>}
      </div>
    </header>

    <aside className="family-device-approval__boundary">
      <strong>Test records only</strong>
      <span>These device IDs are selectable records under one authenticated owner session. They do not prove two people, phone possession, native pairing, device keys, or owner verification. The rehearsal requires an online service; it has no offline queue and does not retry actions automatically. When tab storage is available, BHG remembers only the adult and opaque operation IDs so a reload can look up the challenge; it never stores the action text there.</span>
    </aside>

    {phase === "loading" && <p role="status" className="family-device-approval__state">Loading the authenticated adult’s synthetic devices and Passport items…</p>}
    {phase === "blocked" && <p role="alert" className="family-device-approval__state is-error">{error || "The synthetic approval rehearsal is unavailable."}</p>}
    {phase === "ready" && <>
      {currentOverviewFresh ? <>
      {devices.length < 2 && <p role="status" className="family-device-approval__state">Register two active synthetic device records in the Family Sharing panel before preparing an approval.</p>}
      {items.length === 0 && <p role="status" className="family-device-approval__state">Create one synthetic Passport item before preparing an approval.</p>}
      <FamilyDeviceApprovalIdentityPreconditionNotice
        binding={setupIdentityBinding}
        overview={currentOverview}
        overviewCurrent={currentOverviewFresh}
      />
      <div className="family-device-approval__setup">
        <label>Requester device
          <select value={requesterID} onChange={(event) => { setReviewedActionKey(""); setRequesterID(event.target.value); clearFreshOperationID(); }} disabled={formLocked}>
            {devices.map((device) => <option key={device.id} value={device.id}>{device.label} · {device.id}</option>)}
          </select>
        </label>
        <label>Approver device
          <select value={approverID} onChange={(event) => { setReviewedActionKey(""); setApproverID(event.target.value); clearFreshOperationID(); }} disabled={formLocked}>
            <option value="">Choose a distinct device</option>
            {devices.filter((device) => device.id !== requesterID).map((device) => <option key={device.id} value={device.id}>{device.label} · {device.id}</option>)}
          </select>
        </label>
        <label>Passport item
          <select value={itemID} onChange={(event) => { setReviewedActionKey(""); setItemID(event.target.value); clearFreshOperationID(); }} disabled={formLocked}>
            {items.map((candidate) => <option key={candidate.id} value={candidate.id}>{candidate.title} · v{candidate.version}</option>)}
          </select>
        </label>
        <label>Replacement title
          <input value={title} onChange={(event) => { setReviewedActionKey(""); setTitle(event.target.value); clearFreshOperationID(); }} maxLength={120} disabled={formLocked} placeholder="Synthetic replacement title" />
        </label>
        <label className="family-device-approval__wide">Replacement wording
          <textarea value={body} onChange={(event) => { setReviewedActionKey(""); setBody(event.target.value); clearFreshOperationID(); }} maxLength={8000} disabled={formLocked} placeholder="Synthetic text only" />
        </label>
      </div>

      {requester && approver && item && <section className="family-device-approval__review" aria-label="Exact action preview">
        <h3>Exact action preview</h3>
        <dl>
          <div><dt>Requester</dt><dd>{requester.label} <code>{requester.id}</code></dd></div>
          <div><dt>Approver</dt><dd>{approver.label} <code>{approver.id}</code></dd></div>
          <div><dt>Target</dt><dd>{item.title} <code>{item.id} · version {item.version}</code></dd></div>
          <div><dt>Current digest</dt><dd><code>{item.content_sha256}</code></dd></div>
          {operationID && <div><dt>Retry-safe operation</dt><dd><code>{operationID}</code></dd></div>}
          <div><dt>Proposed title</dt><dd>{title || "(enter title)"}</dd></div>
          <div><dt>Proposed wording</dt><dd className="family-device-approval__wording">{body || "(enter synthetic wording)"}</dd></div>
        </dl>
        {!tabRecoveryAvailable && operationID && <p className="family-device-approval__state is-error">This browser could not retain the opaque operation ID for tab recovery. Copy the displayed ID before leaving; action text is never stored in tab storage.</p>}
        <label className="family-device-approval__check"><input type="checkbox" checked={exactConfirmed} onChange={(event) => setReviewedActionKey(event.target.checked ? exactActionReviewKey : "")} disabled={busy !== ""} /> I reviewed this exact synthetic action, the two device record IDs, compartment, and base item version/digest.</label>
        {uncertainPreparation && <p className="family-device-approval__state">The service response was lost. Keep these fields unchanged, re-confirm this exact action, then retry with the same operation ID to recover the idempotent challenge.</p>}
        {rememberedOperationPending && <p className="family-device-approval__state">Re-enter the exact synthetic wording for this remembered operation. If the original request reached the service, the same operation ID returns its existing challenge; a mismatch is rejected. No action is retried until you confirm and submit.</p>}
        <button type="button" disabled={!canSubmitFamilyDeviceApproval({
          busy: busy !== "", uncertainPreparation: uncertainPreparation || rememberedOperationPending, challengeInProgress, exactConfirmed, devicesCount: devices.length,
          requesterDeviceID: requesterID, approverDeviceID: approverID, itemID: item?.id ?? "", operationID, title, body,
        }) || !setupIdentityPrecondition.ready} onClick={() => run("prepare", async () => {
          const operation = operationID || newOperationID();
          setOperationID(operation);
          setTabRecoveryAvailable(rememberFamilyDeviceApprovalOperation(browserSessionStorage(), adultID, operation));
          const created = await prepareFamilyDeviceApproval({
            requesterDeviceID: requesterID, approverDeviceID: approverID, operationID: operation,
            itemID: item.id, baseVersion: item.version, title, body, confirmExactAction: exactConfirmed,
          }, fetcher);
          setApproval(created);
          setChallengeID(created.id);
          setUncertainPreparation(false);
          setRememberedOperationPending(false);
          setApproveConfirmed(false);
          setRevokeConfirmed(false);
          setExecuteConfirmed(false);
          setRecoveryConfirmed(false);
          setReceipt(null);
          setSyncReceipt(null);
          setNotice("Challenge prepared. Review the server returned action card below before approving.");
        })}>{busy === "prepare" ? "Preparing…" : uncertainPreparation ? "Retry same exact request" : rememberedOperationPending ? "Retry same operation" : "Prepare 2 minute approval"}</button>
      </section>}

      </> : <p role="alert" className="family-device-approval__state is-error">The current adult and device overview is not confirmed. Cached action wording is hidden until a fresh read is available.</p>}

      <section className="family-device-approval__reopen" aria-label="Reload an existing challenge">
        <label>Challenge ID
          <input value={challengeID} onChange={(event) => setChallengeID(event.target.value)} placeholder="fapproval_…" disabled={busy !== "" || approvalResponseUncertain} />
        </label>
        <button type="button" disabled={busy !== "" || !challengeID.trim()} onClick={() => run("reload", async () => {
          const { approval: loaded, overview } = await readFamilyDeviceApprovalWithCurrentOverview(
            () => readFamilyDeviceApproval(challengeID.trim(), fetcher), fetcher,
          );
          applySyntheticOverview(overview);
          setApproval(loaded);
          setOperationID(loaded.operation_id);
          setTabRecoveryAvailable(rememberFamilyDeviceApprovalOperation(browserSessionStorage(), adultID, loaded.operation_id));
          setRequesterID(loaded.requester_device_id);
          setApproverID(loaded.approver_device_id);
          setItemID(loaded.item_id);
          setUncertainPreparation(false);
          setRememberedOperationPending(false);
          setApproveConfirmed(false);
          setRevokeConfirmed(false);
          setExecuteConfirmed(false);
          setRecoveryConfirmed(false);
          setReceipt(null);
          setSyncReceipt(null);
          setNotice("Challenge reloaded from the service. Review the exact action and its current state.");
        })}>{busy === "reload" ? "Loading…" : "Reload challenge"}</button>
      </section>

      {approval && <FamilyDeviceApprovalChallengeDisclosure
        approval={approval}
        authenticatedAdultID={adultID}
        overview={currentOverview}
        overviewCurrent={currentOverviewFresh}
      >
      <section className="family-device-approval__challenge" aria-label="Exact server challenge">
        <div className="family-device-approval__challenge-title"><h3>Server challenge · {approval.state}</h3><code>{approval.id}</code></div>
        <dl>
          <div><dt>Authenticated synthetic adult</dt><dd><code>{approval.adult_id}</code></dd></div>
          <div><dt>Owner compartment</dt><dd><code>{currentOverview?.compartment_id ?? "unavailable"}</code></dd></div>
          <div><dt>Exact item</dt><dd><code>{approval.item_id} · base version {approval.base_version}</code></dd></div>
          <div><dt>Requester record</dt><dd><code>{approval.requester_device_id}</code></dd></div>
          <div><dt>Approver record</dt><dd><code>{approval.approver_device_id}</code></dd></div>
          <div><dt>Sync operation</dt><dd><code>{approval.operation_id}</code></dd></div>
          <div><dt>Expected current digest</dt><dd><code>{approval.expected_content_sha256}</code></dd></div>
          <div><dt>Proposed replacement title</dt><dd>{approval.proposed_title}</dd></div>
          <div><dt>Proposed replacement wording</dt><dd className="family-device-approval__wording">{approval.proposed_body}</dd></div>
          <div><dt>Action SHA-256</dt><dd><code>{approval.action_sha256}</code></dd></div>
          <div><dt>Created</dt><dd>{actionTime(approval.created_at)}</dd></div>
          <div><dt>Expires</dt><dd>{actionTime(approval.expires_at)}</dd></div>
        </dl>

        {approvalIdentityPrecondition && <FamilyDeviceApprovalIdentityPreconditionNotice
          binding={approval}
          overview={currentOverview}
          overviewCurrent={currentOverviewFresh}
          challengeID={approval.id}
          actionSHA256={approval.action_sha256}
        />}

        <FamilyDeviceApprovalStaleChallengeNotice approval={approval} baseMatches={approvalBaseIsCurrent} />
        {currentOverviewFresh && <FamilyDeviceApprovalUnavailableParticipantsNotice approval={approval} participantsActive={approvalParticipantsActive} />}
        <FamilyDeviceApprovalRevokedChallengeNotice approval={approval} />
        <FamilyDeviceApprovalChangedScopeNotice approval={approval} scopeMatches={approvalScopeIsCurrent} />
        <FamilyDeviceApprovalExpiredChallengeNotice approval={approval} now={approvalClock} />
        {approvalResponseUncertain && <FamilyDeviceApprovalUncertainResponseNotice approvalID={approval.id} />}

        <FamilyDeviceApprovalChallengeActions approval={approval} uncertainResponse={approvalResponseUncertain}>
          {approval.state === "pending" && <div className="family-device-approval__controls">
            <label className="family-device-approval__check"><input type="checkbox" checked={approveConfirmed} onChange={(event) => setApproveConfirmed(event.target.checked)} disabled={busy !== "" || !approvalCanProceed} /> As the displayed approver record, I reviewed and approve this exact action.</label>
            <button type="button" disabled={!canProceedWithFamilyDeviceApproval({ state: approval.state, baseMatches: approvalBaseIsCurrent, participantsActive: approvalParticipantsActive && approvalScopeIsCurrent && approvalIdentityPrecondition?.ready === true, confirmed: approveConfirmed, busy: busy !== "", expiresAt: approval.expires_at, actionSHA256: approval.action_sha256, now: Math.max(approvalClock, Date.now()) })} onClick={() => run("approve", async () => {
              const { approval: updated, overview } = await approveFamilyDeviceActionAfterRevalidation(approval, approverID, approveConfirmed, fetcher);
              applySyntheticOverview(overview);
              setApproval(updated);
              setNotice("Exact action approved by the designated synthetic device record.");
            })}>{busy === "approve" ? "Approving…" : "Approve exact action"}</button>
            <label className="family-device-approval__check"><input type="checkbox" checked={revokeConfirmed} onChange={(event) => setRevokeConfirmed(event.target.checked)} disabled={busy !== "" || !approvalActionable || approvalIdentityPrecondition?.ready !== true} /> Cancel this exact challenge.</label>
            <button type="button" className="is-danger" disabled={busy !== "" || !approvalActionable || approvalIdentityPrecondition?.ready !== true || !revokeConfirmed} onClick={() => run("revoke", async () => {
              const updated = await revokeFamilyDeviceAction(approval, requesterID, revokeConfirmed, fetcher);
              setApproval(updated);
              setNotice("Challenge revoked. It cannot execute.");
            })}>{busy === "revoke" ? "Revoking…" : "Revoke challenge"}</button>
          </div>}

          {approval.state === "approved" && <div className="family-device-approval__controls">
            <label className="family-device-approval__check"><input type="checkbox" checked={executeConfirmed} onChange={(event) => setExecuteConfirmed(event.target.checked)} disabled={busy !== "" || !approvalCanProceed} /> I reviewed the same action again and want the requester record to execute it once.</label>
            <button type="button" disabled={!canProceedWithFamilyDeviceApproval({ state: approval.state, baseMatches: approvalBaseIsCurrent, participantsActive: approvalParticipantsActive && approvalIdentityPrecondition?.ready === true, confirmed: executeConfirmed, busy: busy !== "", expiresAt: approval.expires_at, actionSHA256: approval.action_sha256, now: Math.max(approvalClock, Date.now()) })} onClick={() => run("execute", async () => {
              const result = await executeFamilyDeviceActionAfterRevalidation(approval, requesterID, executeConfirmed, fetcher);
              setReceipt(result);
              setSyncReceipt(null);
              const refreshed = await readFamilyDeviceApproval(approval.id, fetcher);
              setApproval(refreshed);
              const adultChanged = await refreshSyntheticRecords();
              setNotice(adultChanged
                ? "The authenticated adult changed after the operation. The prior challenge and result were cleared; return to its original authenticated adult to inspect the exact receipt."
                : result.replayed ? "Existing result recovered; no second write was made." : "Action executed once and its service result was read back.");
            })}>{busy === "execute" ? "Executing…" : "Execute approved action"}</button>
            <label className="family-device-approval__check"><input type="checkbox" checked={revokeConfirmed} onChange={(event) => setRevokeConfirmed(event.target.checked)} disabled={busy !== "" || !approvalActionable || approvalIdentityPrecondition?.ready !== true} /> Revoke the approval before execution.</label>
            <button type="button" className="is-danger" disabled={busy !== "" || !approvalActionable || approvalIdentityPrecondition?.ready !== true || !revokeConfirmed} onClick={() => run("revoke", async () => {
              const updated = await revokeFamilyDeviceAction(approval, requesterID, revokeConfirmed, fetcher);
              setApproval(updated);
              setNotice("Challenge revoked. It cannot execute.");
            })}>{busy === "revoke" ? "Revoking…" : "Revoke challenge"}</button>
          </div>}
        </FamilyDeviceApprovalChallengeActions>

        {approval.state === "consumed" && !receipt && !syncReceipt && <FamilyDeviceApprovalResultRecovery
          approval={approval}
          confirmed={recoveryConfirmed}
          disabled={busy !== "" || !approvalParticipantsActive || !approvalScopeIsCurrent}
          onConfirm={setRecoveryConfirmed}
          onReadReceipt={() => run("receipt-readback", async () => {
            const expectedOverview = currentOverview;
            if (!currentOverviewFresh || !expectedOverview || !approvalParticipantsActive || !approvalScopeIsCurrent) {
              throw new FamilyDeviceApprovalError(412, "The current owner and device checkpoint is not verified. No result receipt was accepted.");
            }
            setCurrentOverviewFresh(false);
            setReceipt(null);
            setSyncReceipt(null);
            const savedReceipt = await readFamilyDeviceApprovalSyncReceipt(approval, recoveryConfirmed, fetcher);
            const freshOverview = await loadFamilySharingOverview(fetcher);
            const currentItem = freshOverview.items.find((candidate) => candidate.id === approval.item_id);
            if (freshOverview.adult_id !== approval.adult_id ||
              freshOverview.compartment_id !== expectedOverview.compartment_id ||
              freshOverview.revision !== expectedOverview.revision ||
              freshOverview.sync_cursor !== expectedOverview.sync_cursor ||
              freshOverview.sync_cursor < savedReceipt.cursor ||
              !familyDeviceApprovalScopeMatches(approval, freshOverview) ||
              !familyDeviceApprovalParticipantsAreActive(approval, freshOverview.devices) ||
              currentItem?.version !== savedReceipt.item_version ||
              currentItem.content_sha256 !== savedReceipt.content_sha256) {
              throw new FamilyDeviceApprovalError(412, "The owner, device, or item checkpoint changed during readback. The prior receipt is hidden; refresh records and review the current state.");
            }
            applySyntheticOverview(freshOverview);
            setSyncReceipt(savedReceipt);
            setRecoveryConfirmed(false);
            setNotice("Read the exact saved result receipt. No action was executed or retried.");
          })}
        />}

        {syncReceipt && <FamilyDeviceApprovalSyncReceipt receipt={syncReceipt} />}

        {receipt && <div className="family-device-approval__receipt" role="status"><strong>Service result · item version {receipt.item.version}</strong><span>{receipt.item.title}</span><code>{receipt.item.id} · cursor {receipt.cursor} · SHA-256 {receipt.item.content_sha256}</code><span>{receipt.replayed ? "Recovered replay" : "Applied once"}</span></div>}
      </section>
      </FamilyDeviceApprovalChallengeDisclosure>}

      {error && <p role="alert" className="family-device-approval__state is-error">{error}</p>}
      {notice && <p role="status" className="family-device-approval__state is-success">{notice}</p>}
    </>}
  </section>;
}
