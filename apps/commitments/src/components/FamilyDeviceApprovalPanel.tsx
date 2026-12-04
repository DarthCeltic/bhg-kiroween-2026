import { useEffect, useRef, useState } from "react";
import {
  FamilyItemReviewReceipt,
  familyDeviceSyncContractVersion,
  isReviewedFamilyItemCurrent,
  loadFamilySharingOverview,
  readLatestOwnedFamilyItem,
  readSyntheticFamilyDeviceSyncReceipt,
} from "./FamilySharingPanel";
import type {
  FamilyDeviceSyncOperationReceipt,
  FamilyDeviceSyncResult,
  FamilySharingDevice,
  FamilySharingItem,
  FamilySharingOverview,
} from "./FamilySharingPanel";
import { familyDeviceApprovalActionDigestMatches } from "./FamilyDeviceApprovalRehearsal";

export const familyDeviceApprovalContractVersion = "bhg.family-device-approval.v1";
const approvalAPI = "/api/v1/family-sharing/v1/device-approvals";
const operationStorageKey = "bhg.family-device-approval.operation.v1";
const operationIDPattern = /^fsyncop_[0-9a-f]{32}$/;
const approvalIDPattern = /^fapproval_[0-9a-f]{32}$/;
const digestPattern = /^[0-9a-f]{64}$/;
type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;
type SessionStorageLike = Pick<Storage, "getItem" | "setItem" | "removeItem">;

export type FamilyDeviceApproval = {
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
  state: "pending" | "approved" | "revoked" | "expired" | "consumed";
  created_at: string;
  expires_at: string;
  approved_at?: string;
  revoked_at?: string;
  consumed_at?: string;
  result?: null;
};

export class FamilyDeviceApprovalError extends Error {
  constructor(readonly status: number, message: string) { super(message); }
}

function validApproval(value: unknown): value is FamilyDeviceApproval {
  if (!value || typeof value !== "object") return false;
  const approval = value as FamilyDeviceApproval;
  if (typeof approval.id !== "string" || typeof approval.adult_id !== "string" ||
    typeof approval.requester_device_id !== "string" || typeof approval.approver_device_id !== "string" ||
    typeof approval.operation_id !== "string" || typeof approval.item_id !== "string" ||
    typeof approval.expected_content_sha256 !== "string" || typeof approval.action_sha256 !== "string" ||
    typeof approval.created_at !== "string" || typeof approval.expires_at !== "string") return false;
  const created = Date.parse(approval.created_at);
  const expires = Date.parse(approval.expires_at);
  return approvalIDPattern.test(approval.id) && approval.adult_id.startsWith("adult-synth-") &&
    /^fdevice_[0-9a-f]{32}$/.test(approval.requester_device_id) &&
    /^fdevice_[0-9a-f]{32}$/.test(approval.approver_device_id) &&
    approval.requester_device_id !== approval.approver_device_id && operationIDPattern.test(approval.operation_id) &&
    /^fitem_[0-9a-f]{32}$/.test(approval.item_id) && Number.isSafeInteger(approval.base_version) && approval.base_version > 0 &&
    digestPattern.test(approval.expected_content_sha256) && digestPattern.test(approval.action_sha256) &&
    typeof approval.proposed_title === "string" && Boolean(approval.proposed_title.trim()) &&
    typeof approval.proposed_body === "string" && Boolean(approval.proposed_body.trim()) &&
    ["pending", "approved", "revoked", "expired", "consumed"].includes(approval.state) &&
    Number.isFinite(created) && Number.isFinite(expires) && expires > created &&
    (approval.result === undefined || approval.result === null);
}

async function request<T>(path: string, method: "GET" | "POST", payload?: unknown, fetcher: FetchLike = fetch): Promise<T> {
  let response: Response;
  try {
    response = await fetcher(path, { method, credentials: "same-origin", cache: "no-store", redirect: "error",
      ...(payload === undefined ? {} : { headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload) }) });
  } catch {
    throw new FamilyDeviceApprovalError(0, method === "GET"
      ? "The synthetic approval could not be read. No write was sent."
      : "The approval write may have reached BHG. Do not retry it automatically; recover by operation ID.");
  }
  if (!response.ok) throw new FamilyDeviceApprovalError(response.status,
    `BHG did not accept this exact synthetic approval action (HTTP ${response.status}). Refresh its state before another write.`);
  try { return await response.json() as T; } catch {
    throw new FamilyDeviceApprovalError(502, "BHG returned an unreadable approval response. Recover by operation ID before another write.");
  }
}

function exactDevice(overview: FamilySharingOverview, deviceID: string): FamilySharingDevice | undefined {
  const matches = overview.devices.filter((device) => device.id === deviceID && device.adult_id === overview.adult_id &&
    device.compartment_id === overview.compartment_id);
  return matches.length === 1 ? matches[0] : undefined;
}

export function familyDeviceApprovalBlocker(approval: FamilyDeviceApproval, overview: FamilySharingOverview, nowMs: number): string | null {
  if (!validApproval(approval) || overview.device_pairing !== "not_qualified" || approval.adult_id !== overview.adult_id ||
    !/^fcomp_[0-9a-f]{32}$/.test(overview.compartment_id)) return "The synthetic adult or device pairing state is unverified.";
  const requester = exactDevice(overview, approval.requester_device_id);
  const approver = exactDevice(overview, approval.approver_device_id);
  if (!requester || !approver || requester.state !== "active" || approver.state !== "active")
    return "A designated synthetic device record is missing or revoked.";
  if (approval.state === "revoked" || approval.state === "expired" || approval.state === "consumed")
    return `This challenge is ${approval.state}; it cannot create another sync change.`;
  if (!Number.isFinite(nowMs) || nowMs >= Date.parse(approval.expires_at))
    return "This challenge expired. Review a new exact operation before syncing.";
  const item = overview.items.find((candidate) => candidate.id === approval.item_id &&
    candidate.compartment_id === overview.compartment_id);
  if (!item || item.version !== approval.base_version || item.content_sha256 !== approval.expected_content_sha256)
    return "The exact item base changed. This challenge is stale; create a new reviewed operation.";
  return null;
}

function approvalMatchesReviewed(current: FamilyDeviceApproval, reviewed: FamilyDeviceApproval): boolean {
  return current.id === reviewed.id && current.adult_id === reviewed.adult_id &&
    current.requester_device_id === reviewed.requester_device_id && current.approver_device_id === reviewed.approver_device_id &&
    current.operation_id === reviewed.operation_id && current.item_id === reviewed.item_id &&
    current.base_version === reviewed.base_version && current.expected_content_sha256 === reviewed.expected_content_sha256 &&
    current.proposed_title === reviewed.proposed_title && current.proposed_body === reviewed.proposed_body &&
    current.action_sha256 === reviewed.action_sha256 && current.created_at === reviewed.created_at &&
    current.expires_at === reviewed.expires_at;
}

export async function readFamilyDeviceApprovalByOperation(
  reviewedOverview: FamilySharingOverview, operationID: string, fetcher: FetchLike = fetch,
): Promise<{ approval: FamilyDeviceApproval; overview: FamilySharingOverview }> {
  if (!operationIDPattern.test(operationID)) throw new FamilyDeviceApprovalError(400, "Enter one exact synthetic operation ID for read-only recovery.");
  const fresh = await loadFamilySharingOverview(fetcher);
  if (fresh.adult_id !== reviewedOverview.adult_id || fresh.compartment_id !== reviewedOverview.compartment_id ||
    fresh.device_pairing !== "not_qualified" || fresh.revision < reviewedOverview.revision) {
    throw new FamilyDeviceApprovalError(409, "The synthetic adult or compartment changed. No approval lookup was sent.");
  }
  const envelope = await request<{ contract_version: string; approval: unknown }>(
    `${approvalAPI}/operations/${encodeURIComponent(operationID)}`, "GET", undefined, fetcher);
  if (envelope.contract_version !== familyDeviceApprovalContractVersion || !validApproval(envelope.approval) ||
    envelope.approval.operation_id !== operationID || envelope.approval.adult_id !== fresh.adult_id ||
    !exactDevice(fresh, envelope.approval.requester_device_id) || !exactDevice(fresh, envelope.approval.approver_device_id)) {
    throw new FamilyDeviceApprovalError(502, "BHG returned an approval outside this exact synthetic adult and operation scope.");
  }
  return { approval: envelope.approval, overview: fresh };
}

export function rememberFamilyDeviceApprovalOperation(storage: SessionStorageLike | null, overview: FamilySharingOverview, operationID: string): boolean {
  if (!storage || !operationIDPattern.test(operationID) || !overview.adult_id.startsWith("adult-synth-") ||
    !/^fcomp_[0-9a-f]{32}$/.test(overview.compartment_id)) return false;
  try {
    storage.setItem(operationStorageKey, JSON.stringify({ adultID: overview.adult_id,
      compartmentID: overview.compartment_id, operationID }));
    return true;
  } catch { return false; }
}

export function readRememberedFamilyDeviceApprovalOperation(storage: SessionStorageLike | null, overview: FamilySharingOverview): string {
  if (!storage) return "";
  try {
    const value = JSON.parse(storage.getItem(operationStorageKey) ?? "null") as Record<string, unknown> | null;
    return value?.adultID === overview.adult_id && value.compartmentID === overview.compartment_id &&
      typeof value.operationID === "string" && operationIDPattern.test(value.operationID) ? value.operationID : "";
  } catch { return ""; }
}

function browserStorage(): SessionStorageLike | null {
  try { return typeof window === "undefined" ? null : window.sessionStorage; } catch { return null; }
}

function freshOperationID(): string {
  if (!globalThis.crypto?.getRandomValues) throw new FamilyDeviceApprovalError(0, "This browser cannot create a synthetic operation ID. No write was sent.");
  const bytes = globalThis.crypto.getRandomValues(new Uint8Array(16));
  return `fsyncop_${Array.from(bytes, (value) => value.toString(16).padStart(2, "0")).join("")}`;
}

function currentDevicePair(overview: FamilySharingOverview, requesterID: string, approverID: string): boolean {
  const requester = exactDevice(overview, requesterID);
  const approver = exactDevice(overview, approverID);
  return requesterID !== approverID && requester?.state === "active" && approver?.state === "active" &&
    overview.device_pairing === "not_qualified";
}

function approvalScopeConflictsAtSameRevision(
  approval: FamilyDeviceApproval, recovered: FamilySharingOverview, current: FamilySharingOverview,
): boolean {
  if (recovered.revision !== current.revision) return false;
  if (recovered.adult_id !== current.adult_id || recovered.compartment_id !== current.compartment_id ||
    recovered.device_pairing !== current.device_pairing || recovered.sync_cursor !== current.sync_cursor) return true;
  for (const deviceID of [approval.requester_device_id, approval.approver_device_id]) {
    const earlier = exactDevice(recovered, deviceID);
    const latest = exactDevice(current, deviceID);
    if (!earlier || !latest || earlier.state !== latest.state || earlier.cursor !== latest.cursor) return true;
  }
  const earlierItem = recovered.items.find((item) => item.id === approval.item_id &&
    item.compartment_id === recovered.compartment_id);
  const latestItem = current.items.find((item) => item.id === approval.item_id &&
    item.compartment_id === current.compartment_id);
  return !earlierItem || !latestItem || earlierItem.version !== latestItem.version ||
    earlierItem.content_sha256 !== latestItem.content_sha256;
}

async function proposedDigest(title: string, body: string): Promise<string> {
  if (!globalThis.crypto?.subtle) throw new FamilyDeviceApprovalError(0, "This browser cannot verify the exact proposed wording digest.");
  const bytes = new TextEncoder().encode(`${title}\0${body}`);
  const hash = await globalThis.crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(hash), (value) => value.toString(16).padStart(2, "0")).join("");
}

export async function prepareReviewedFamilyDeviceApproval(
  overview: FamilySharingOverview, reviewedItem: FamilySharingItem, requesterID: string, approverID: string,
  operationID: string, proposedTitle: string, proposedBody: string, confirmed: boolean, fetcher: FetchLike = fetch,
): Promise<FamilyDeviceApproval> {
  if (!confirmed || !operationIDPattern.test(operationID) || !currentDevicePair(overview, requesterID, approverID) ||
    !isReviewedFamilyItemCurrent(reviewedItem, overview.items.find((item) => item.id === reviewedItem.id)) ||
    proposedTitle !== proposedTitle.trim() || proposedBody !== proposedBody.trim() ||
    !proposedTitle || !proposedBody || proposedTitle.length > 120 || proposedBody.length > 8000) {
    throw new FamilyDeviceApprovalError(400, "Review the exact item, two active synthetic records, and synthetic replacement before preparing.");
  }
  const fresh = await loadFamilySharingOverview(fetcher);
  if (fresh.adult_id !== overview.adult_id || fresh.compartment_id !== overview.compartment_id ||
    !currentDevicePair(fresh, requesterID, approverID) ||
    !isReviewedFamilyItemCurrent(reviewedItem, fresh.items.find((item) => item.id === reviewedItem.id))) {
    throw new FamilyDeviceApprovalError(409, "The owner, device, or exact item state changed. No approval write was sent.");
  }
  const currentItem = await readLatestOwnedFamilyItem(fresh.compartment_id, reviewedItem.id, fetcher);
  if (!isReviewedFamilyItemCurrent(reviewedItem, currentItem)) {
    throw new FamilyDeviceApprovalError(409, "The reviewed item wording changed. No approval write was sent.");
  }
  const response = await request<{ contract_version: string; approval: unknown }>(approvalAPI, "POST", {
    contract_version: familyDeviceApprovalContractVersion, requester_device_id: requesterID,
    approver_device_id: approverID, operation_id: operationID, item_id: reviewedItem.id,
    base_version: reviewedItem.version, title: proposedTitle, body: proposedBody, confirm_exact_action: true,
  }, fetcher);
  if (response.contract_version !== familyDeviceApprovalContractVersion || !validApproval(response.approval) ||
    response.approval.state !== "pending" || response.approval.adult_id !== fresh.adult_id ||
    response.approval.requester_device_id !== requesterID || response.approval.approver_device_id !== approverID ||
    response.approval.operation_id !== operationID || response.approval.item_id !== reviewedItem.id ||
    response.approval.base_version !== reviewedItem.version ||
    response.approval.expected_content_sha256 !== reviewedItem.content_sha256 ||
    response.approval.proposed_title !== proposedTitle || response.approval.proposed_body !== proposedBody) {
    throw new FamilyDeviceApprovalError(502, "BHG returned a challenge outside the exact reviewed synthetic scope. Recover by operation ID.");
  }
  if (!await familyDeviceApprovalActionDigestMatches(response.approval)) {
    throw new FamilyDeviceApprovalError(502, "BHG returned an action digest that does not bind this exact adult, devices, item, and proposed wording. Recover by operation ID; no approval was sent.");
  }
  return response.approval;
}

async function currentReviewedApproval(
  overview: FamilySharingOverview, reviewed: FamilyDeviceApproval, fetcher: FetchLike,
): Promise<{ approval: FamilyDeviceApproval; overview: FamilySharingOverview }> {
  if (!await familyDeviceApprovalActionDigestMatches(reviewed)) {
    throw new FamilyDeviceApprovalError(409, "The reviewed challenge action digest is mismatched. No approval write was sent.");
  }
  const result = await readFamilyDeviceApprovalByOperation(overview, reviewed.operation_id, fetcher);
  if (!approvalMatchesReviewed(result.approval, reviewed) ||
    !await familyDeviceApprovalActionDigestMatches(result.approval))
    throw new FamilyDeviceApprovalError(409, "The exact action binding changed. No approval write was sent.");
  return result;
}

export async function approveReviewedFamilyDeviceApproval(
  overview: FamilySharingOverview, reviewed: FamilyDeviceApproval, confirmed: boolean, fetcher: FetchLike = fetch, nowMs = Date.now(),
): Promise<FamilyDeviceApproval> {
  if (!confirmed || !validApproval(reviewed) || reviewed.state !== "pending")
    throw new FamilyDeviceApprovalError(400, "Review and confirm a pending exact challenge before approval.");
  const fresh = await currentReviewedApproval(overview, reviewed, fetcher);
  const blocker = familyDeviceApprovalBlocker(fresh.approval, fresh.overview, nowMs);
  if (blocker || fresh.approval.state !== "pending") throw new FamilyDeviceApprovalError(409, blocker ?? "This challenge is no longer pending.");
  const response = await request<{ contract_version: string; approval: unknown }>(`${approvalAPI}/${reviewed.id}/approve`, "POST", {
    contract_version: familyDeviceApprovalContractVersion, actor_device_id: reviewed.approver_device_id,
    action_sha256: reviewed.action_sha256, confirm_exact_action: true,
  }, fetcher);
  if (response.contract_version !== familyDeviceApprovalContractVersion || !validApproval(response.approval) ||
    !approvalMatchesReviewed(response.approval, reviewed) || response.approval.state !== "approved")
    throw new FamilyDeviceApprovalError(502, "BHG did not return the exact approved challenge. Recover by operation ID.");
  return response.approval;
}

export async function cancelReviewedFamilyDeviceApproval(
  overview: FamilySharingOverview, reviewed: FamilyDeviceApproval, confirmed: boolean, fetcher: FetchLike = fetch, nowMs = Date.now(),
): Promise<FamilyDeviceApproval> {
  if (!confirmed || !validApproval(reviewed) || !["pending", "approved"].includes(reviewed.state))
    throw new FamilyDeviceApprovalError(400, "Review and confirm one live challenge before cancelling.");
  const fresh = await currentReviewedApproval(overview, reviewed, fetcher);
  if (!["pending", "approved"].includes(fresh.approval.state) || !currentDevicePair(fresh.overview, reviewed.requester_device_id, reviewed.approver_device_id) ||
    !Number.isFinite(nowMs) || nowMs >= Date.parse(fresh.approval.expires_at))
    throw new FamilyDeviceApprovalError(409, "This challenge cannot be cancelled from the current device or expiry state.");
  const response = await request<{ contract_version: string; approval: unknown }>(`${approvalAPI}/${reviewed.id}/revoke`, "POST", {
    contract_version: familyDeviceApprovalContractVersion, actor_device_id: reviewed.requester_device_id,
    action_sha256: reviewed.action_sha256, confirm_exact_action: true,
  }, fetcher);
  if (response.contract_version !== familyDeviceApprovalContractVersion || !validApproval(response.approval) ||
    !approvalMatchesReviewed(response.approval, reviewed) || response.approval.state !== "revoked")
    throw new FamilyDeviceApprovalError(502, "BHG did not return the exact cancelled challenge. Recover by operation ID.");
  return response.approval;
}

export async function executeReviewedFamilyDeviceApproval(
  overview: FamilySharingOverview, reviewed: FamilyDeviceApproval, confirmed: boolean, fetcher: FetchLike = fetch, nowMs = Date.now(),
): Promise<FamilyDeviceSyncResult> {
  if (!confirmed || !validApproval(reviewed) || reviewed.state !== "approved")
    throw new FamilyDeviceApprovalError(400, "Review and confirm an approved exact challenge before syncing.");
  const fresh = await currentReviewedApproval(overview, reviewed, fetcher);
  const blocker = familyDeviceApprovalBlocker(fresh.approval, fresh.overview, nowMs);
  if (blocker || fresh.approval.state !== "approved") throw new FamilyDeviceApprovalError(409, blocker ?? "This challenge is no longer approved.");
  const response = await request<{ contract_version: string; result: FamilyDeviceSyncResult }>(`${approvalAPI}/${reviewed.id}/execute`, "POST", {
    contract_version: familyDeviceApprovalContractVersion, requester_device_id: reviewed.requester_device_id,
    action_sha256: reviewed.action_sha256, confirm_exact_action: true,
  }, fetcher);
  const result = response.result;
  if (response.contract_version !== familyDeviceApprovalContractVersion || result?.contract_version !== familyDeviceSyncContractVersion ||
    result.item?.id !== reviewed.item_id || result.item.compartment_id !== fresh.overview.compartment_id ||
    result.item.version !== reviewed.base_version + 1 || result.item.title !== reviewed.proposed_title ||
    result.item.body !== reviewed.proposed_body || result.item.content_sha256 !== await proposedDigest(reviewed.proposed_title, reviewed.proposed_body) ||
    !Number.isSafeInteger(result.cursor) || result.cursor <= fresh.overview.sync_cursor || result.replayed !== false)
    throw new FamilyDeviceApprovalError(502, "BHG did not return the exact new item version and cursor. Recover by operation ID.");
  return result;
}

export async function readReviewedFamilyDeviceApprovalReceipt(
  overview: FamilySharingOverview, reviewed: FamilyDeviceApproval, fetcher: FetchLike = fetch,
): Promise<FamilyDeviceSyncOperationReceipt> {
  const fresh = await currentReviewedApproval(overview, reviewed, fetcher);
  if (fresh.approval.state !== "consumed")
    throw new FamilyDeviceApprovalError(409, "There is no committed sync receipt for this challenge yet.");
  const device = exactDevice(fresh.overview, reviewed.requester_device_id);
  if (!device || device.state !== "active")
    throw new FamilyDeviceApprovalError(410, "The requester device record is revoked; its operation receipt is unavailable.");
  const receipt = await readSyntheticFamilyDeviceSyncReceipt(device, reviewed.operation_id, reviewed.item_id, reviewed.base_version, fetcher);
  if (receipt.content_sha256 !== await proposedDigest(reviewed.proposed_title, reviewed.proposed_body))
    throw new FamilyDeviceApprovalError(502, "The committed operation digest does not match the exact reviewed replacement.");
  return receipt;
}

export function FamilyDeviceApprovalChallengeReceipt({ approval, blocker }: {
  approval: FamilyDeviceApproval; blocker: string | null;
}) {
  return <>
    <strong>Challenge {approval.state}</strong>
    <code>Requester {approval.requester_device_id} | approver {approval.approver_device_id}</code>
    <code>Item {approval.item_id} | base v{approval.base_version} | digest {approval.expected_content_sha256}</code>
    <code>Operation {approval.operation_id} | challenge {approval.id}</code>
    <code>Action SHA-256 {approval.action_sha256} | expires {approval.expires_at}</code>
    <p>Exact proposed title: {approval.proposed_title}</p><p>Exact proposed wording: {approval.proposed_body}</p>
    {blocker && <p role="status">Current gate: {blocker}</p>}
  </>;
}

export function FamilyDeviceApprovalPanel({ overview, overviewCurrent, onChanged, fetcher = fetch }: {
  overview: FamilySharingOverview; overviewCurrent: boolean; onChanged: () => void; fetcher?: FetchLike;
}) {
  const scopeKey = JSON.stringify([overview.adult_id, overview.compartment_id]);
  const [stateScopeKey, setStateScopeKey] = useState(scopeKey);
  const [requesterID, setRequesterID] = useState("");
  const [approverID, setApproverID] = useState("");
  const [itemID, setItemID] = useState("");
  const [reviewedItem, setReviewedItem] = useState<FamilySharingItem | null>(null);
  const [proposedTitle, setProposedTitle] = useState("");
  const [proposedBody, setProposedBody] = useState("");
  const [operationID, setOperationID] = useState(() => readRememberedFamilyDeviceApprovalOperation(browserStorage(), overview));
  const [approval, setApproval] = useState<FamilyDeviceApproval | null>(null);
  const [verifiedAction, setVerifiedAction] = useState<FamilyDeviceApproval | null>(null);
  const [recoveredOverview, setRecoveredOverview] = useState<FamilySharingOverview | null>(null);
  const [receipt, setReceipt] = useState<FamilyDeviceSyncOperationReceipt | null>(null);
  const [lookupMissing, setLookupMissing] = useState(false);
  const [prepareConfirmed, setPrepareConfirmed] = useState(false);
  const [approveConfirmed, setApproveConfirmed] = useState(false);
  const [cancelConfirmed, setCancelConfirmed] = useState(false);
  const [executeConfirmed, setExecuteConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [nowMs, setNowMs] = useState(() => Date.now());
  const ownerViewKey = JSON.stringify([scopeKey, overviewCurrent, overview.revision]);
  // A prior session's pending action or item read cannot become current after A→B→A.
  const ownerViewGeneration = useRef({ key: ownerViewKey, value: 0 });
  if (ownerViewGeneration.current.key !== ownerViewKey) {
    ownerViewGeneration.current = { key: ownerViewKey, value: ownerViewGeneration.current.value + 1 };
  }
  const currentOwnerView = (generation: number) => generation === ownerViewGeneration.current.value;
  // Local choices can change while an exact owner read is in flight, even if
  // the adult and service revision do not. A→B→A still needs a new review.
  const selectionGeneration = useRef(0);
  const currentReview = (ownerGeneration: number, selectedGeneration: number) =>
    currentOwnerView(ownerGeneration) && selectedGeneration === selectionGeneration.current;

  // A lost read from the previous owner/device revision must not hold the
  // current view's recovery controls busy. Clear any prior action and consent
  // as well: a pending write may have reached the service before this change.
  useEffect(() => {
    if (ownerViewGeneration.current.key !== ownerViewKey || !busy) return;
    setBusy(false);
    setApproval(null);
    setVerifiedAction(null);
    setRecoveredOverview(null);
    setReceipt(null);
    setPrepareConfirmed(false);
    setApproveConfirmed(false);
    setCancelConfirmed(false);
    setExecuteConfirmed(false);
    setNotice("");
  }, [ownerViewKey]);

  useEffect(() => {
    setOperationID(readRememberedFamilyDeviceApprovalOperation(browserStorage(), overview));
    setApproval(null);
    setVerifiedAction(null);
    setRecoveredOverview(null);
    setReceipt(null);
    setLookupMissing(false);
    setReviewedItem(null);
    setPrepareConfirmed(false);
    setApproveConfirmed(false);
    setCancelConfirmed(false);
    setExecuteConfirmed(false);
    setStateScopeKey(scopeKey);
  }, [overview.adult_id, overview.compartment_id]);

  useEffect(() => {
    if (!approval || !["pending", "approved"].includes(approval.state)) return;
    const delay = Math.max(0, Date.parse(approval.expires_at) - Date.now() + 1);
    const timer = setTimeout(() => setNowMs(Date.now()), delay);
    return () => clearTimeout(timer);
  }, [approval]);

  const approvalOverview = recoveredOverview && recoveredOverview.adult_id === overview.adult_id &&
    recoveredOverview.compartment_id === overview.compartment_id && recoveredOverview.revision > overview.revision
    ? recoveredOverview : overview;
  const activeDevices = approvalOverview.devices.filter((device) => device.adult_id === approvalOverview.adult_id &&
    device.compartment_id === approvalOverview.compartment_id && device.state === "active");
  const itemSummary = approvalOverview.items.find((item) => item.id === itemID &&
    item.compartment_id === approvalOverview.compartment_id);
  const reviewedCurrent = isReviewedFamilyItemCurrent(reviewedItem, itemSummary);
  const candidateApproval = approval && (!recoveredOverview ||
    (recoveredOverview.adult_id === overview.adult_id && recoveredOverview.compartment_id === overview.compartment_id)) &&
    approval.operation_id === operationID &&
    (!requesterID || approval.requester_device_id === requesterID) &&
    (!approverID || approval.approver_device_id === approverID) &&
    (!itemID || approval.item_id === itemID) &&
    approval.adult_id === approvalOverview.adult_id &&
    exactDevice(approvalOverview, approval.requester_device_id) &&
    exactDevice(approvalOverview, approval.approver_device_id) ? approval : null;
  const overviewConflict = Boolean(candidateApproval && recoveredOverview &&
    approvalScopeConflictsAtSameRevision(candidateApproval, recoveredOverview, overview));
  const recoveredRevisionStale = Boolean(recoveredOverview && overview.revision > recoveredOverview.revision);
  const scopedApproval = overviewConflict || recoveredRevisionStale ? null : candidateApproval;
  const digestBlocker = scopedApproval && (!verifiedAction || !approvalMatchesReviewed(scopedApproval, verifiedAction))
    ? "The exact challenge action digest is unverified or mismatched. No approval, cancellation, or sync write is available."
    : null;
  const blocker = scopedApproval ? digestBlocker ?? familyDeviceApprovalBlocker(scopedApproval, approvalOverview, nowMs) : null;
  const writeAvailable = overviewCurrent && !overviewConflict && !recoveredRevisionStale && !busy && browserStorage() !== null;

  useEffect(() => {
    if (overviewConflict || recoveredRevisionStale) {
      setApproveConfirmed(false);
      setCancelConfirmed(false);
      setExecuteConfirmed(false);
    }
    if (recoveredRevisionStale) {
      setApproval(null);
      setVerifiedAction(null);
      setReceipt(null);
      setNotice("");
      setError("The owner revision advanced after this operation readback. Recover its exact state by GET before relying on a challenge or receipt.");
    }
  }, [overviewConflict, recoveredRevisionStale]);

  function selectionChanged() {
    selectionGeneration.current += 1;
    // A queued change from the prior enabled frame must not leave an old GET
    // holding this review busy or permit its late completion to publish state.
    setBusy(false);
    setApproval(null);
    setVerifiedAction(null);
    setRecoveredOverview(null);
    setReceipt(null);
    setLookupMissing(false);
    setPrepareConfirmed(false);
    setApproveConfirmed(false);
    setCancelConfirmed(false);
    setExecuteConfirmed(false);
    setNotice("");
    setError("");
  }

  async function run(action: () => Promise<void>) {
    const generation = ownerViewGeneration.current.value;
    const selectedGeneration = selectionGeneration.current;
    setBusy(true);
    setError("");
    setNotice("");
    try { await action(); }
    catch (cause) {
      if (currentReview(generation, selectedGeneration))
        setError(cause instanceof Error ? cause.message : "The exact synthetic approval action failed.");
    }
    finally {
      if (currentReview(generation, selectedGeneration)) {
        setBusy(false);
        setNowMs(Date.now());
      }
    }
  }

  async function reviewItem() {
    const generation = ownerViewGeneration.current.value;
    const selectedGeneration = selectionGeneration.current;
    const summary = approvalOverview.items.find((item) => item.id === itemID &&
      item.compartment_id === approvalOverview.compartment_id);
    if (!summary) throw new FamilyDeviceApprovalError(400, "Select one exact owner item first.");
    const latest = await readLatestOwnedFamilyItem(approvalOverview.compartment_id, itemID, fetcher);
    if (!currentReview(generation, selectedGeneration)) return;
    if (!isReviewedFamilyItemCurrent(latest, summary)) throw new FamilyDeviceApprovalError(409, "The item changed. Refresh before preparing an approval.");
    setReviewedItem(latest);
    setProposedTitle(latest.title);
    setProposedBody("");
    setPrepareConfirmed(false);
  }

  async function prepare() {
    const generation = ownerViewGeneration.current.value;
    const selectedGeneration = selectionGeneration.current;
    if (!reviewedItem || !reviewedCurrent || !writeAvailable || !prepareConfirmed || operationIDPattern.test(operationID))
      throw new FamilyDeviceApprovalError(400, "Review the exact current item and confirm synthetic wording first.");
    const operation = freshOperationID();
    if (!rememberFamilyDeviceApprovalOperation(browserStorage(), approvalOverview, operation))
      throw new FamilyDeviceApprovalError(0, "This tab cannot retain the opaque operation ID. No write was sent.");
    setOperationID(operation);
    const prepared = await prepareReviewedFamilyDeviceApproval(approvalOverview, reviewedItem, requesterID, approverID,
      operation, proposedTitle, proposedBody, true, fetcher);
    if (!currentReview(generation, selectedGeneration)) return;
    setApproval(prepared);
    setVerifiedAction(prepared);
    setRecoveredOverview(null);
    setReceipt(null);
    setPrepareConfirmed(false);
    setNotice("Pending exact challenge saved. The designated synthetic approver record still needs explicit review.");
    onChanged();
  }

  async function recover() {
    const generation = ownerViewGeneration.current.value;
    const selectedGeneration = selectionGeneration.current;
    setApproval(null);
    setVerifiedAction(null);
    setRecoveredOverview(null);
    setReceipt(null);
    setLookupMissing(false);
    setApproveConfirmed(false);
    setCancelConfirmed(false);
    setExecuteConfirmed(false);
    let recovered: { approval: FamilyDeviceApproval; overview: FamilySharingOverview };
    try { recovered = await readFamilyDeviceApprovalByOperation(overview, operationID, fetcher); }
    catch (cause) {
      if (!currentReview(generation, selectedGeneration)) return;
      setLookupMissing(cause instanceof FamilyDeviceApprovalError && cause.status === 404);
      throw cause;
    }
    if (!currentReview(generation, selectedGeneration)) return;
    setLookupMissing(false);
    const digestMatches = await familyDeviceApprovalActionDigestMatches(recovered.approval);
    if (!currentReview(generation, selectedGeneration)) return;
    if (!digestMatches) {
      throw new FamilyDeviceApprovalError(502, "The recovered challenge action digest does not bind its exact adult, devices, item, and proposed wording. No approval or sync was sent.");
    }
    if ((requesterID && requesterID !== recovered.approval.requester_device_id) ||
      (approverID && approverID !== recovered.approval.approver_device_id) ||
      (itemID && itemID !== recovered.approval.item_id)) {
      throw new FamilyDeviceApprovalError(409, "The selected item or device differs from this exact operation. Clear the selection or choose its exact scope, then recover by GET again.");
    }
    let committed: FamilyDeviceSyncOperationReceipt | null = null;
    if (recovered.approval.state === "consumed") {
      committed = await readReviewedFamilyDeviceApprovalReceipt(recovered.overview, recovered.approval, fetcher);
      if (!currentReview(generation, selectedGeneration)) return;
    }
    // A delayed challenge or receipt response may predate a device revocation
    // that the parent overview has not loaded yet. Publish neither until a
    // final owner GET agrees with the exact reviewed device/item checkpoint.
    let current: FamilySharingOverview;
    try {
      current = await loadFamilySharingOverview(fetcher);
    } catch {
      throw new FamilyDeviceApprovalError(0, "Current owner/device state could not be re-read after operation readback. The prior challenge and receipt remain hidden; recover this exact operation by GET.");
    }
    if (!currentReview(generation, selectedGeneration)) return;
    if (current.adult_id !== recovered.overview.adult_id ||
      current.compartment_id !== recovered.overview.compartment_id ||
      current.revision !== recovered.overview.revision ||
      approvalScopeConflictsAtSameRevision(recovered.approval, recovered.overview, current)) {
      throw new FamilyDeviceApprovalError(409, `The owner or device changed during ${committed ? "operation receipt" : "challenge"} readback. The prior challenge and receipt remain hidden; recover this exact operation by GET from current state.`);
    }
    setVerifiedAction(recovered.approval);
    setRecoveredOverview(recovered.overview);
    setApproval(recovered.approval);
    setReceipt(committed);
    setNotice("Recovered exact challenge and metadata by operation ID using reads only. No approval or sync was retried.");
  }

  function hideUncertainChallenge(generation: number, selectedGeneration: number) {
    if (!currentReview(generation, selectedGeneration)) return;
    // An accepted write can lose its response. Keep only the opaque operation
    // reference; another confirmation would risk repeating the write.
    setApproval(null);
    setVerifiedAction(null);
    setRecoveredOverview(null);
    setReceipt(null);
    setApproveConfirmed(false);
    setCancelConfirmed(false);
    setExecuteConfirmed(false);
  }

  async function approve() {
    if (!scopedApproval || !writeAvailable) throw new FamilyDeviceApprovalError(409, "Refresh this exact adult scope before approval.");
    const generation = ownerViewGeneration.current.value;
    const selectedGeneration = selectionGeneration.current;
    try {
      await approveReviewedFamilyDeviceApproval(approvalOverview, scopedApproval, approveConfirmed, fetcher);
    } catch (cause) {
      hideUncertainChallenge(generation, selectedGeneration);
      throw cause;
    }
    if (!currentReview(generation, selectedGeneration)) return;
    setApproveConfirmed(false);
    onChanged();
    // The response can arrive after device revocation. Exact GET recovery
    // checks the current challenge and owner checkpoint before execution is
    // offered; a failed read leaves the old approval hidden without replay.
    await recover();
  }

  async function cancel() {
    if (!scopedApproval || !writeAvailable) throw new FamilyDeviceApprovalError(409, "Refresh this exact adult scope before cancellation.");
    const generation = ownerViewGeneration.current.value;
    const selectedGeneration = selectionGeneration.current;
    let cancelled: FamilyDeviceApproval;
    try {
      cancelled = await cancelReviewedFamilyDeviceApproval(approvalOverview, scopedApproval, cancelConfirmed, fetcher);
    } catch (cause) {
      hideUncertainChallenge(generation, selectedGeneration);
      throw cause;
    }
    if (!currentReview(generation, selectedGeneration)) return;
    setApproval(cancelled);
    setCancelConfirmed(false);
    setNotice("This exact approval was cancelled. It cannot authorize a sync change.");
    onChanged();
  }

  async function execute() {
    if (!scopedApproval || !writeAvailable) throw new FamilyDeviceApprovalError(409, "Refresh this exact adult scope before syncing.");
    const generation = ownerViewGeneration.current.value;
    const selectedGeneration = selectionGeneration.current;
    try {
      await executeReviewedFamilyDeviceApproval(approvalOverview, scopedApproval, executeConfirmed, fetcher);
    } catch (cause) {
      hideUncertainChallenge(generation, selectedGeneration);
      throw cause;
    }
    if (!currentReview(generation, selectedGeneration)) return;
    hideUncertainChallenge(generation, selectedGeneration);
    onChanged();
    await recover();
  }

  function closeReview() {
    if (scopedApproval && !["revoked", "expired", "consumed"].includes(scopedApproval.state) && !lookupMissing) return;
    browserStorage()?.removeItem(operationStorageKey);
    selectionChanged();
    setOperationID("");
    setApproval(null);
    setVerifiedAction(null);
    setRecoveredOverview(null);
    setReceipt(null);
    setLookupMissing(false);
    setReviewedItem(null);
    setPrepareConfirmed(false);
    setNotice("Closed this operation review. A new exact action requires a fresh item review and confirmation.");
  }

  if (stateScopeKey !== scopeKey) return <section className="family-sharing__card" aria-label="Synthetic paired-device approval review">
    <p role="status">Checking the current synthetic adult compartment before showing an approval or receipt.</p>
  </section>;
  if (!overviewCurrent) return <section className="family-sharing__card" aria-label="Synthetic paired-device approval review">
    <p role="status">The current synthetic device overview is unavailable. Challenge wording, action controls, and prior receipts are hidden until this adult compartment is refreshed. This locked view sends no approval or sync request.</p>
  </section>;

  return <section className="family-sharing__card" aria-label="Synthetic paired-device approval review">
    <h3>F23 | Review one synthetic paired-device action</h3>
    <p>These are two records under the same synthetic adult, not two qualified devices or independent people. Physical pairing, Windows Hello, phone presence, and device keys remain unqualified.</p>
    <p>Owner <code>{overview.adult_id}</code> | compartment <code>{overview.compartment_id}</code> | pairing <strong>{overview.device_pairing}</strong></p>
    <label>Requester synthetic record<select value={requesterID} onChange={(event) => { selectionChanged(); setRequesterID(event.target.value); }} disabled={busy}>
      <option value="">Select requester</option>{activeDevices.map((device) => <option key={device.id} value={device.id}>{device.label} | {device.id}</option>)}
    </select></label>
    <label>Approver synthetic record<select value={approverID} onChange={(event) => { selectionChanged(); setApproverID(event.target.value); }} disabled={busy}>
      <option value="">Select distinct approver</option>{activeDevices.map((device) => <option key={device.id} value={device.id}>{device.label} | {device.id}</option>)}
    </select></label>
    <label>Exact owner item<select value={itemID} onChange={(event) => { selectionChanged(); setItemID(event.target.value); setReviewedItem(null); }} disabled={busy}>
      <option value="">Select item</option>{approvalOverview.items.filter((item) => item.compartment_id === approvalOverview.compartment_id).map((item) =>
        <option key={item.id} value={item.id}>{item.title} | v{item.version} | {item.content_sha256.slice(0, 12)}</option>)}</select></label>
    <button type="button" onClick={() => void run(reviewItem)} disabled={!overviewCurrent || busy || !itemID}>Read exact owner item</button>
    {reviewedCurrent && reviewedItem && <FamilyItemReviewReceipt item={reviewedItem} />}
    <label>Proposed synthetic title<input value={proposedTitle} onChange={(event) => { selectionChanged(); setProposedTitle(event.target.value); }} maxLength={120} disabled={busy || Boolean(scopedApproval)} /></label>
    <label>Proposed synthetic wording<textarea value={proposedBody} onChange={(event) => { selectionChanged(); setProposedBody(event.target.value); }} maxLength={8000} disabled={busy || Boolean(scopedApproval)} /></label>
    <label className="family-sharing__check"><input type="checkbox" checked={prepareConfirmed} onChange={(event) => setPrepareConfirmed(event.target.checked)} disabled={busy || Boolean(scopedApproval)} /> <span>I reviewed the exact item, base version, digest, two device records, and synthetic replacement wording.</span></label>
    <button type="button" onClick={() => void run(prepare)} disabled={!writeAvailable || !reviewedCurrent || !currentDevicePair(overview, requesterID, approverID) || !proposedTitle.trim() || !proposedBody.trim() || !prepareConfirmed || operationIDPattern.test(operationID) || Boolean(scopedApproval)}>Prepare two-minute challenge</button>
    <div className="family-sharing__readback">
      <strong>Manual read-only recovery</strong>
      <p>Only an opaque operation ID is retained in this browser tab. After a page restart, enter it and read state; no write is repeated.</p>
      <label>Exact operation ID<input value={operationID} onChange={(event) => { selectionChanged(); setOperationID(event.target.value); }} placeholder="fsyncop_..." disabled={busy} /></label>
      <button type="button" onClick={() => void run(recover)} disabled={busy || !overviewCurrent || !operationIDPattern.test(operationID)}>Recover operation state</button>
      {(lookupMissing || (scopedApproval && ["revoked", "expired", "consumed"].includes(scopedApproval.state))) &&
        <button type="button" onClick={closeReview} disabled={busy}>Close reviewed operation</button>}
      {lookupMissing && <p role="status">No challenge was found for this exact operation at this read. Closing the reference is a manual choice; a delayed write cannot be ruled out by this lookup.</p>}
    </div>
    {overviewConflict && <p role="alert">The recovered and current device or item state differs at the same revision. The prior challenge is hidden; refresh the Family overview and recover this exact operation before another action.</p>}
    {recoveredRevisionStale && <p role="alert">The owner revision advanced since this operation was recovered. Its prior challenge and receipt are hidden. Recover the exact operation by GET at the current device and compartment state before another action.</p>}
    {scopedApproval && <div className="family-sharing__readback" aria-label="Exact synthetic device approval challenge">
      <FamilyDeviceApprovalChallengeReceipt approval={scopedApproval} blocker={blocker} />
      {scopedApproval.state === "pending" && <label className="family-sharing__check"><input type="checkbox" checked={approveConfirmed} onChange={(event) => setApproveConfirmed(event.target.checked)} disabled={!writeAvailable || Boolean(blocker)} /> <span>Designated synthetic approver record reviewed this action digest and exact scope.</span></label>}
      {scopedApproval.state === "pending" && <button type="button" onClick={() => void run(approve)} disabled={!writeAvailable || Boolean(blocker) || !approveConfirmed}>Approve exact action</button>}
      {scopedApproval.state === "approved" && <label className="family-sharing__check"><input type="checkbox" checked={executeConfirmed} onChange={(event) => setExecuteConfirmed(event.target.checked)} disabled={!writeAvailable || Boolean(blocker)} /> <span>Requester record reviewed the approved exact action and confirms one sync change.</span></label>}
      {scopedApproval.state === "approved" && <button type="button" onClick={() => void run(execute)} disabled={!writeAvailable || Boolean(blocker) || !executeConfirmed}>Execute approved sync</button>}
      {["pending", "approved"].includes(scopedApproval.state) && <label className="family-sharing__check"><input type="checkbox" checked={cancelConfirmed} onChange={(event) => setCancelConfirmed(event.target.checked)} disabled={!writeAvailable || Boolean(digestBlocker) || nowMs >= Date.parse(scopedApproval.expires_at) || !currentDevicePair(approvalOverview, scopedApproval.requester_device_id, scopedApproval.approver_device_id)} /> <span>Cancel this exact synthetic challenge; no sync change should result.</span></label>}
      {["pending", "approved"].includes(scopedApproval.state) && <button type="button" onClick={() => void run(cancel)} disabled={!writeAvailable || Boolean(digestBlocker) || !cancelConfirmed || nowMs >= Date.parse(scopedApproval.expires_at) || !currentDevicePair(approvalOverview, scopedApproval.requester_device_id, scopedApproval.approver_device_id)}>Cancel exact challenge</button>}
    </div>}
    {receipt && scopedApproval?.state === "consumed" && receipt.operation_id === scopedApproval.operation_id &&
      receipt.device_id === scopedApproval.requester_device_id && receipt.item_id === scopedApproval.item_id &&
      <p role="status">Recovered committed operation <code>{receipt.operation_id}</code> | item v{receipt.item_version} | digest <code>{receipt.content_sha256}</code> | cursor {receipt.cursor}. Read-only; no repeat execution.</p>}
    {notice && <p role="status">{notice}</p>}
    {error && <p role="alert">{error}</p>}
  </section>;
}
