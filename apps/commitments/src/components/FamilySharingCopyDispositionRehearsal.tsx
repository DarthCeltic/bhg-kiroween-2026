import { useEffect, useRef, useState } from "react";
import {
  familyInvitationMatchesGrant,
  familySharingItemReadScope,
  readGrantedFamilyItem,
  surrenderExactFamilyGrant,
} from "./FamilySharingPanel";
import type { FamilySharingGrant, FamilySharingInvitation, FamilySharingItem } from "./FamilySharingPanel";
import "./family-sharing-panel.css";

export const familyCopyDispositionContractVersion = "bhg.family-sharing.copy-disposition.v2";
const familyHouseholdExitContractVersion = "bhg.family-sharing.household-exit.v1";

type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;
type FutureReadState = "active" | "revoked" | "surrendered" | "expired";
type EndedGrantState = "revoked" | "surrendered";

export type RecipientPanelCopyClearScope = Readonly<{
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

export type RecipientCopyDispositionReviewContext = Readonly<{
  recipientCompartmentID: string;
  reviewedRevision: number;
  operationID: string;
}>;

export type RecipientCopyDispositionLookupState = "pending" | "unknown" | "checking" | "not_found";

// The consumer must resolve only after it has removed this exact copy upstream, or reject.
export type OnRecipientPanelCopyCleared = (scope: RecipientPanelCopyClearScope) => void | Promise<void>;
export type RecipientCopyRecoveryStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;

export type RecipientCopyDispositionReceipt = {
  id: string;
  contract_version: string;
  acknowledgement: "recipient_reported_local_panel_copy_cleared";
  grant_id: string;
  invitation_id: string;
  sharer_adult_id: string;
  recipient_adult_id: string;
  compartment_id: string;
  item_id: string;
  content_sha256: string;
  recipient_compartment_id: string;
  item_version: number;
  reviewed_revision: number;
  operation_id: string;
  scope: string;
  grant_state_at_clear: EndedGrantState;
  acknowledged_at: string;
  secure_erasure: "not_claimed_or_verified";
  remote_deletion: "not_claimed_or_verified";
};

type RecipientHouseholdExitReceipt = Readonly<{
  adult_id: string;
  compartment_id: string;
  state: "exited";
  reviewed_revision: number;
  revision: number;
  exited_at: string;
  recipient_copies: "recipient_copies_may_remain_outside_bhg_control";
  deletion_status: "no_copy_deletion_performed";
  secure_erasure_status: "not_claimed";
}>;

export async function readCurrentRecipientHouseholdExitReceipt(
  currentAdultID: string,
  recipientCompartmentID: string,
  overviewRevision: number,
  fetcher: FetchLike = fetch,
): Promise<RecipientHouseholdExitReceipt | null> {
  if (!familyAdultIDPattern.test(currentAdultID) || !familyCompartmentIDPattern.test(recipientCompartmentID) ||
    !Number.isSafeInteger(overviewRevision) || overviewRevision < 1) {
    throw new Error("The current recipient compartment or overview revision is unavailable. No copy-clear action is available.");
  }
  const response = await fetcher("/api/v1/family-sharing/v1/household-exit/receipt", {
    method: "GET", credentials: "same-origin", cache: "no-store", redirect: "error",
  });
  if (!response.ok) throw new Error("The current household-exit receipt is unavailable. No recipient copy was cleared.");
  const payload = await response.json().catch(() => null) as {
    contract_version?: unknown;
    receipt?: Partial<RecipientHouseholdExitReceipt> | null;
  } | null;
  const receipt = payload?.receipt;
  if (payload?.contract_version !== familyHouseholdExitContractVersion || !Object.hasOwn(payload ?? {}, "receipt")) {
    throw new Error("The household-exit response is unrecognized. No recipient copy was cleared.");
  }
  if (receipt === null) return null;
  if (!receipt || receipt.adult_id !== currentAdultID || receipt.compartment_id !== recipientCompartmentID || receipt.state !== "exited" ||
    !Number.isSafeInteger(receipt.reviewed_revision) || Number(receipt.reviewed_revision) < 1 ||
    !Number.isSafeInteger(receipt.revision) || Number(receipt.revision) <= Number(receipt.reviewed_revision) ||
    Number(receipt.revision) > overviewRevision || !Number.isFinite(Date.parse(String(receipt.exited_at ?? ""))) ||
    receipt.recipient_copies !== "recipient_copies_may_remain_outside_bhg_control" ||
    receipt.deletion_status !== "no_copy_deletion_performed" || receipt.secure_erasure_status !== "not_claimed") {
    throw new Error("The household-exit receipt does not match this recipient compartment and current overview. No recipient copy was cleared.");
  }
  return receipt as RecipientHouseholdExitReceipt;
}

function recipientHouseholdExitMatchesReview(
  receipt: RecipientHouseholdExitReceipt | null,
  currentAdultID: string,
  recipientCompartmentID: string,
  overviewRevision: number,
  overviewCurrent: boolean,
): boolean {
  return Boolean(overviewCurrent && receipt && receipt.adult_id === currentAdultID &&
    receipt.compartment_id === recipientCompartmentID && receipt.state === "exited" &&
    receipt.revision <= overviewRevision && receipt.deletion_status === "no_copy_deletion_performed" &&
    receipt.secure_erasure_status === "not_claimed");
}

export type RecipientGrantAssessment =
  | { ok: true; futureReadState: FutureReadState }
  | { ok: false; futureReadState: "ambiguous"; message: string };

const familyGrantIDPattern = /^fgrant_[0-9a-f]{32}$/;
const familyInvitationIDPattern = /^finvite_[0-9a-f]{32}$/;
const familyCompartmentIDPattern = /^fcomp_[0-9a-f]{32}$/;
const familyItemIDPattern = /^fitem_[0-9a-f]{32}$/;
const familyCopyOperationIDPattern = /^fcopyop_[0-9a-f]{32}$/;
const familyAdultIDPattern = /^adult-synth-[a-z0-9-]+$/;
const sha256Pattern = /^[0-9a-f]{64}$/;
const systemClock = () => new Date();
const pendingCopyReceiptKeyPrefix = "bhg.family-sharing.copy-disposition.pending.v1.";
const pendingCopyScopeFields: (keyof RecipientPanelCopyClearScope)[] = [
  "grantID", "invitationID", "recipientAdultID", "compartmentID", "recipientCompartmentID",
  "itemID", "itemVersion", "contentSha256", "reviewedRevision", "operationID",
];

function browserCopyRecoveryStorage(): RecipientCopyRecoveryStorage | null {
  try { return typeof window === "undefined" ? null : window.sessionStorage; } catch { return null; }
}

function validPendingCopyScope(value: unknown): value is RecipientPanelCopyClearScope {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const scope = value as RecipientPanelCopyClearScope;
  return Object.keys(scope).sort().join(",") === [...pendingCopyScopeFields].sort().join(",") &&
    familyGrantIDPattern.test(scope.grantID) && familyInvitationIDPattern.test(scope.invitationID) &&
    familyAdultIDPattern.test(scope.recipientAdultID) && familyCompartmentIDPattern.test(scope.compartmentID) &&
    familyCompartmentIDPattern.test(scope.recipientCompartmentID) && familyItemIDPattern.test(scope.itemID) &&
    Number.isSafeInteger(scope.itemVersion) && scope.itemVersion > 0 && sha256Pattern.test(scope.contentSha256) &&
    Number.isSafeInteger(scope.reviewedRevision) && scope.reviewedRevision > 0 &&
    familyCopyOperationIDPattern.test(scope.operationID);
}

function samePendingCopyScope(left: RecipientPanelCopyClearScope, right: RecipientPanelCopyClearScope): boolean {
  return pendingCopyScopeFields.every((field) => left[field] === right[field]);
}

export function readPendingRecipientCopyReceiptReference(
  storage: RecipientCopyRecoveryStorage,
  grantID: string,
): { scope: RecipientPanelCopyClearScope | null; malformed: boolean } {
  if (!familyGrantIDPattern.test(grantID)) return { scope: null, malformed: true };
  let saved: string | null;
  try { saved = storage.getItem(`${pendingCopyReceiptKeyPrefix}${grantID}`); }
  catch { return { scope: null, malformed: true }; }
  if (saved === null) return { scope: null, malformed: false };
  if (saved.length > 4096) return { scope: null, malformed: true };
  try {
    const parsed: unknown = JSON.parse(saved);
    if (JSON.stringify(parsed) !== saved || !parsed || typeof parsed !== "object" || Array.isArray(parsed) ||
      Object.keys(parsed).sort().join(",") !== "schema_version,scope") return { scope: null, malformed: true };
    const reference = parsed as { schema_version?: unknown; scope?: unknown };
    if (reference.schema_version !== 1 || !validPendingCopyScope(reference.scope) ||
      reference.scope.grantID !== grantID) return { scope: null, malformed: true };
    return { scope: reference.scope, malformed: false };
  } catch { return { scope: null, malformed: true }; }
}

/** Save only the exact redacted operation before clearing a browser-panel copy. */
export function savePendingRecipientCopyReceiptReference(
  storage: RecipientCopyRecoveryStorage,
  scope: RecipientPanelCopyClearScope,
): void {
  if (!validPendingCopyScope(scope)) throw new Error("The exact copy-clear operation reference is malformed. No panel copy was cleared.");
  const previous = readPendingRecipientCopyReceiptReference(storage, scope.grantID);
  if (previous.malformed || (previous.scope && !samePendingCopyScope(previous.scope, scope))) {
    throw new Error("Another exact copy-clear operation is unresolved in this tab. Recover its receipt before clearing a copy.");
  }
  try { storage.setItem(`${pendingCopyReceiptKeyPrefix}${scope.grantID}`, JSON.stringify({ schema_version: 1, scope })); }
  catch { throw new Error("This tab could not retain the exact copy-clear reference. No panel copy was cleared."); }
  const stored = readPendingRecipientCopyReceiptReference(storage, scope.grantID);
  if (stored.malformed || !stored.scope || !samePendingCopyScope(stored.scope, scope)) {
    throw new Error("This tab could not verify the exact copy-clear reference. No panel copy was cleared.");
  }
}

export function discardPendingRecipientCopyReceiptReference(
  storage: RecipientCopyRecoveryStorage,
  scope: RecipientPanelCopyClearScope,
): boolean {
  const saved = readPendingRecipientCopyReceiptReference(storage, scope.grantID);
  if (saved.malformed || !saved.scope || !samePendingCopyScope(saved.scope, scope)) return false;
  try { storage.removeItem(`${pendingCopyReceiptKeyPrefix}${scope.grantID}`); }
  catch { return false; }
  const after = readPendingRecipientCopyReceiptReference(storage, scope.grantID);
  return !after.malformed && after.scope === null;
}

export function recipientCopyDispositionScopeMatchesCurrentReview(
  scope: RecipientPanelCopyClearScope,
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  currentAdultID: string,
  recipientCompartmentID: string,
): boolean {
  return Boolean(invitation && familyAdultIDPattern.test(currentAdultID) && familyGrantIDPattern.test(grant.id) &&
    familyInvitationIDPattern.test(grant.invitation_id) && familyCompartmentIDPattern.test(grant.compartment_id) &&
    familyItemIDPattern.test(grant.item_id) && (grant.state === "revoked" || grant.state === "surrendered") &&
    scope.grantID === grant.id && scope.invitationID === grant.invitation_id &&
    scope.recipientAdultID === currentAdultID && grant.recipient_adult_id === currentAdultID &&
    invitation.recipient_adult_id === currentAdultID &&
    scope.compartmentID === grant.compartment_id && invitation.compartment_id === grant.compartment_id &&
    scope.recipientCompartmentID === recipientCompartmentID &&
    scope.itemID === grant.item_id && invitation.item_id === grant.item_id &&
    scope.itemVersion === invitation.item_version && scope.contentSha256 === invitation.item_content_sha256 &&
    invitation.id === grant.invitation_id && invitation.grant_id === grant.id &&
    Number.isSafeInteger(scope.itemVersion) && scope.itemVersion > 0 &&
    Number.isSafeInteger(scope.reviewedRevision) && scope.reviewedRevision > 0 &&
    familyCopyOperationIDPattern.test(scope.operationID) && familyCompartmentIDPattern.test(recipientCompartmentID) &&
    sha256Pattern.test(scope.contentSha256));
}

function invalidGrant(message: string): RecipientGrantAssessment {
  return { ok: false, futureReadState: "ambiguous", message };
}

export function assessRecipientGrantForCopyDisposition(
  grant: FamilySharingGrant | null | undefined,
  invitation: FamilySharingInvitation | null | undefined,
  currentAdultID: string,
  now: Date = new Date(),
): RecipientGrantAssessment {
  if (!grant || !invitation || !familyAdultIDPattern.test(currentAdultID)) {
    return invalidGrant("The current recipient, exact grant, or accepted invitation is unavailable. No copy action is available.");
  }
  if (grant.recipient_adult_id !== currentAdultID) {
    return invalidGrant("This exact grant is addressed to a different adult. No read, surrender, or copy-clear action is available.");
  }
  if (!familyGrantIDPattern.test(grant.id) || !familyInvitationIDPattern.test(grant.invitation_id) ||
    !familyAdultIDPattern.test(grant.sharer_adult_id) || grant.sharer_adult_id === grant.recipient_adult_id ||
    !familyCompartmentIDPattern.test(grant.compartment_id) || !familyItemIDPattern.test(grant.item_id) ||
    grant.scope !== familySharingItemReadScope || typeof grant.purpose !== "string" || !grant.purpose.trim() ||
    !familyInvitationIDPattern.test(invitation.id) || !sha256Pattern.test(invitation.item_content_sha256) ||
    !familyInvitationMatchesGrant(invitation, grant)) {
    return invalidGrant("The grant and accepted invitation do not form one unambiguous exact-item permission. Refresh before continuing.");
  }

  const grantedAt = Date.parse(grant.granted_at);
  const expiresAt = Date.parse(grant.expires_at);
  const nowAt = now.getTime();
  if (!Number.isFinite(grantedAt) || !Number.isFinite(expiresAt) || !Number.isFinite(nowAt) || grantedAt >= expiresAt) {
    return invalidGrant("The exact grant timestamps are invalid or contradictory. No copy action is available.");
  }
  const revokedAt = grant.revoked_at === undefined ? null : Date.parse(grant.revoked_at);
  const surrenderedAt = grant.surrendered_at === undefined ? null : Date.parse(grant.surrendered_at);
  if ((revokedAt !== null && !Number.isFinite(revokedAt)) ||
    (surrenderedAt !== null && !Number.isFinite(surrenderedAt)) ||
    (revokedAt !== null && surrenderedAt !== null)) {
    return invalidGrant("The exact grant has conflicting end-state metadata. Refresh before continuing.");
  }

  switch (grant.state) {
    case "active":
      if (revokedAt !== null || surrenderedAt !== null || nowAt >= expiresAt) {
        return invalidGrant("The grant state conflicts with its expiry or end-state receipt. Refresh before continuing.");
      }
      return { ok: true, futureReadState: "active" };
    case "revoked":
      if (revokedAt === null || surrenderedAt !== null || revokedAt < grantedAt || revokedAt >= expiresAt || revokedAt > nowAt) {
        return invalidGrant("The revocation state is incomplete or contradictory. Refresh before continuing.");
      }
      return { ok: true, futureReadState: "revoked" };
    case "surrendered":
      if (surrenderedAt === null || revokedAt !== null || surrenderedAt < grantedAt || surrenderedAt >= expiresAt || surrenderedAt > nowAt) {
        return invalidGrant("The surrender state is incomplete or contradictory. Refresh before continuing.");
      }
      return { ok: true, futureReadState: "surrendered" };
    case "expired":
      if (revokedAt !== null || surrenderedAt !== null || nowAt < expiresAt) {
        return invalidGrant("The expiry state conflicts with the exact grant timestamps. Refresh before continuing.");
      }
      return { ok: true, futureReadState: "expired" };
    default:
      return invalidGrant("The grant state is unsupported. No read, surrender, or copy-clear action is available.");
  }
}

function exactCopyMatchesGrant(
  item: FamilySharingItem,
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
): boolean {
  return item.id === grant.item_id && item.compartment_id === grant.compartment_id &&
    item.version === invitation.item_version && item.title === invitation.item_title &&
    item.content_sha256 === invitation.item_content_sha256 &&
    sha256Pattern.test(item.content_sha256) && Number.isSafeInteger(item.version) && item.version > 0 &&
    typeof item.body === "string" && Boolean(item.body.trim());
}

export function rebindVerifiedRecipientCopy(
  retained: { key: string; item: FamilySharingItem } | null,
  currentKey: string,
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
): { key: string; item: FamilySharingItem } | null {
  return retained && invitation && exactCopyMatchesGrant(retained.item, grant, invitation)
    ? { key: currentKey, item: retained.item }
    : null;
}

async function digestFamilyItem(title: string, body: string): Promise<string> {
  if (!globalThis.crypto?.subtle || typeof TextEncoder === "undefined") {
    throw new Error("This device cannot verify the exact shared-copy digest. The copy action was blocked.");
  }
  const bytes = new TextEncoder().encode(`${title}\0${body}`);
  const digest = await globalThis.crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
}

export function newRecipientCopyDispositionOperationID(): string {
  if (!globalThis.crypto?.getRandomValues) {
    throw new Error("This browser cannot create a unique copy-disposition operation ID. The recipient copy was not cleared.");
  }
  const bytes = globalThis.crypto.getRandomValues(new Uint8Array(16));
  return `fcopyop_${Array.from(bytes, (value) => value.toString(16).padStart(2, "0")).join("")}`;
}

export async function readExactRecipientShareCopy(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  fetcher: FetchLike = fetch,
  now: Date = new Date(),
): Promise<FamilySharingItem> {
  const assessment = assessRecipientGrantForCopyDisposition(grant, invitation, currentAdultID, now);
  if (!assessment.ok) throw new Error(assessment.message);
  if (assessment.futureReadState !== "active") throw new Error("Future reads are denied for this grant. Only an already-held exact copy can be cleared.");

  const item = await readGrantedFamilyItem(grant, fetcher);
  if (!exactCopyMatchesGrant(item, grant, invitation)) {
    throw new Error("The current item no longer matches the accepted invitation's exact version, title, and digest. No copy was retained.");
  }
  return item;
}

export async function verifyExistingRecipientPanelCopy(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  item: FamilySharingItem,
  now: Date = new Date(),
): Promise<FamilySharingItem> {
  const assessment = assessRecipientGrantForCopyDisposition(grant, invitation, currentAdultID, now);
  if (!assessment.ok) throw new Error(assessment.message);
  if (!exactCopyMatchesGrant(item, grant, invitation) ||
    await digestFamilyItem(item.title, item.body) !== invitation.item_content_sha256) {
    throw new Error("The held panel copy does not match the exact accepted item version and digest. No copy-clear receipt was created.");
  }
  return item;
}

export async function surrenderReviewedRecipientGrant(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  confirmed: boolean,
  fetcher: FetchLike = fetch,
  now: Date = new Date(),
): Promise<FamilySharingGrant> {
  const assessment = assessRecipientGrantForCopyDisposition(grant, invitation, currentAdultID, now);
  if (!assessment.ok) throw new Error(assessment.message);
  if (assessment.futureReadState !== "active") throw new Error("Future reads have already ended for this exact grant. Refresh its current state.");
  if (!confirmed) throw new Error("Review and confirm this exact grant before ending future reads.");
  const receipt = await surrenderExactFamilyGrant(grant, true, fetcher);
  if (receipt.id !== grant.id || receipt.invitation_id !== grant.invitation_id ||
    receipt.recipient_adult_id !== currentAdultID || receipt.state !== "surrendered") {
    throw new Error("BHG did not return the exact recipient surrender receipt.");
  }
  return receipt;
}

export async function acknowledgeLocalPanelCopyClear(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  item: FamilySharingItem,
  reviewContext: RecipientCopyDispositionReviewContext,
  confirmed: boolean,
  onCopyCleared: OnRecipientPanelCopyCleared,
  existingReceipt: RecipientCopyDispositionReceipt | null = null,
  now: Date = new Date(),
  fetcher: FetchLike = fetch,
): Promise<RecipientCopyDispositionReceipt> {
  const assessment = assessRecipientGrantForCopyDisposition(grant, invitation, currentAdultID, now);
  if (!assessment.ok) throw new Error(assessment.message);
  if (assessment.futureReadState !== "revoked" && assessment.futureReadState !== "surrendered") {
    throw new Error("The exact grant must be revoked or surrendered before recording a copy-clear acknowledgement.");
  }
  if (!familyCompartmentIDPattern.test(reviewContext.recipientCompartmentID) ||
    !Number.isSafeInteger(reviewContext.reviewedRevision) || reviewContext.reviewedRevision < 1 ||
    !familyCopyOperationIDPattern.test(reviewContext.operationID)) {
    throw new Error("The recipient compartment, reviewed revision, or copy-clear operation ID is unavailable or malformed.");
  }
  if (!confirmed) throw new Error("Review the exact item, grant, recipient, and digest before clearing this panel copy.");
  if (existingReceipt !== null) throw new Error("This exact panel-copy clear was already acknowledged. Replay is denied.");
  if (typeof onCopyCleared !== "function") throw new Error("The parent panel must confirm clearing this exact copy first.");
  await verifyExistingRecipientPanelCopy(grant, invitation, currentAdultID, item, now);
  const scope: RecipientPanelCopyClearScope = {
    grantID: grant.id,
    invitationID: grant.invitation_id,
    recipientAdultID: currentAdultID,
    compartmentID: grant.compartment_id,
    recipientCompartmentID: reviewContext.recipientCompartmentID,
    itemID: grant.item_id,
    itemVersion: invitation.item_version,
    contentSha256: invitation.item_content_sha256,
    reviewedRevision: reviewContext.reviewedRevision,
    operationID: reviewContext.operationID,
  };
  await onCopyCleared(scope);
  return recordRecipientCopyDisposition(grant, invitation, currentAdultID, scope, fetcher, now);
}

/** Posts only exact grant/item metadata after the parent confirmed its local copy clear. */
export async function recordRecipientCopyDisposition(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  scope: RecipientPanelCopyClearScope,
  fetcher: FetchLike = fetch,
  now: Date = new Date(),
): Promise<RecipientCopyDispositionReceipt> {
  const assessment = assessRecipientGrantForCopyDisposition(grant, invitation, currentAdultID, now);
  if (!assessment.ok) throw new Error(assessment.message);
  if (assessment.futureReadState !== "revoked" && assessment.futureReadState !== "surrendered") {
    throw new Error("The exact grant must be revoked or surrendered before recording a copy-clear acknowledgement.");
  }
  if (scope.grantID !== grant.id || scope.invitationID !== grant.invitation_id ||
    scope.recipientAdultID !== currentAdultID || scope.compartmentID !== grant.compartment_id ||
    !familyCompartmentIDPattern.test(scope.recipientCompartmentID) ||
    scope.itemID !== grant.item_id || scope.itemVersion !== invitation.item_version ||
    scope.contentSha256 !== invitation.item_content_sha256 || !Number.isSafeInteger(scope.reviewedRevision) || scope.reviewedRevision < 1 ||
    !familyCopyOperationIDPattern.test(scope.operationID)) {
    throw new Error("The cleared copy scope does not match the exact ended grant and accepted item digest.");
  }
  const path = `/api/v1/family-sharing/v1/grants/${encodeURIComponent(grant.id)}/copy-disposition`;
  const request: RequestInit = {
    method: "POST",
    credentials: "same-origin",
    cache: "no-store",
    redirect: "error",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      contract_version: familyCopyDispositionContractVersion,
      compartment_id: grant.compartment_id,
      recipient_compartment_id: scope.recipientCompartmentID,
      item_id: grant.item_id,
      item_version: invitation.item_version,
      content_sha256: invitation.item_content_sha256,
      reviewed_revision: scope.reviewedRevision,
      operation_id: scope.operationID,
      confirm_panel_copy_cleared: true,
    }),
  };
  let response: Response;
  try {
    response = await fetcher(path, request);
  } catch {
    const recovered = await readRecipientCopyDisposition(grant, invitation, currentAdultID, scope, fetcher, now);
    if (recovered) return recovered;
    throw new Error("The acknowledgement response was lost and exact operation readback was not found. No second write was sent; retry the same operation explicitly.");
  }
  if (response.status >= 500) {
    const recovered = await readRecipientCopyDisposition(grant, invitation, currentAdultID, scope, fetcher, now);
    if (recovered) return recovered;
  }
  if (!response.ok) throw new Error("The service rejected this copy-disposition operation. Refresh and review the current exact grant before trying again.");
  const receipt = await parseCopyDispositionResponse(response, grant, invitation, currentAdultID, scope, assessment);
  const readback = await readRecipientCopyDisposition(grant, invitation, currentAdultID, scope, fetcher, now);
  if (!readback || JSON.stringify(readback) !== JSON.stringify(receipt)) {
    throw new Error("The service response did not match a fresh exact operation receipt readback.");
  }
  return readback;
}

export async function readRecipientCopyDisposition(
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  scope: RecipientPanelCopyClearScope,
  fetcher: FetchLike = fetch,
  now: Date = new Date(),
): Promise<RecipientCopyDispositionReceipt | null> {
  const assessment = assessRecipientGrantForCopyDisposition(grant, invitation, currentAdultID, now);
  if (!assessment.ok || (assessment.futureReadState !== "revoked" && assessment.futureReadState !== "surrendered")) {
    throw new Error("The exact ended recipient grant is unavailable for copy-disposition readback.");
  }
  const response = await fetcher(`/api/v1/family-sharing/v1/grants/${encodeURIComponent(grant.id)}/copy-disposition/operations/${encodeURIComponent(scope.operationID)}`, {
    method: "GET", credentials: "same-origin", cache: "no-store", redirect: "error",
  });
  if (response.status === 404) return null;
  if (!response.ok) throw new Error("The exact copy-disposition operation could not be read back.");
  return parseCopyDispositionResponse(response, grant, invitation, currentAdultID, scope, assessment);
}

/** A remounted tab may inspect its saved operation by GET, never retry its POST. */
export async function recoverPendingRecipientCopyReceiptReadOnly(
  storage: RecipientCopyRecoveryStorage,
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  currentAdultID: string,
  recipientCompartmentID: string,
  fetcher: FetchLike = fetch,
  now: Date = new Date(),
): Promise<RecipientCopyDispositionReceipt | null> {
  const saved = readPendingRecipientCopyReceiptReference(storage, grant.id);
  if (saved.malformed || !saved.scope || !invitation ||
    !recipientCopyDispositionScopeMatchesCurrentReview(saved.scope, grant, invitation,
      currentAdultID, recipientCompartmentID)) {
    throw new Error("The saved copy-clear operation does not match this current recipient, compartment, and ended grant. No receipt request was sent.");
  }
  return readRecipientCopyDisposition(grant, invitation, currentAdultID, saved.scope, fetcher, now);
}

async function parseCopyDispositionResponse(
  response: Response,
  grant: FamilySharingGrant,
  invitation: FamilySharingInvitation,
  currentAdultID: string,
  scope: RecipientPanelCopyClearScope,
  assessment: Extract<RecipientGrantAssessment, { ok: true }>,
): Promise<RecipientCopyDispositionReceipt> {
  const payload = await response.json().catch(() => null) as { contract_version?: unknown; receipt?: Partial<RecipientCopyDispositionReceipt> } | null;
  const receipt = payload?.receipt;
  if (payload?.contract_version !== familyCopyDispositionContractVersion || !receipt ||
    !/^fcopydisp_[0-9a-f]{32}$/.test(String(receipt.id ?? "")) ||
    receipt.contract_version !== familyCopyDispositionContractVersion ||
    receipt.acknowledgement !== "recipient_reported_local_panel_copy_cleared" ||
    receipt.grant_id !== grant.id || receipt.invitation_id !== grant.invitation_id ||
    receipt.sharer_adult_id !== grant.sharer_adult_id || receipt.recipient_adult_id !== currentAdultID ||
    receipt.compartment_id !== grant.compartment_id || receipt.item_id !== grant.item_id ||
    receipt.recipient_compartment_id !== scope.recipientCompartmentID || receipt.item_version !== invitation.item_version ||
    receipt.reviewed_revision !== scope.reviewedRevision || receipt.operation_id !== scope.operationID ||
    receipt.content_sha256 !== invitation.item_content_sha256 || receipt.scope !== grant.scope ||
    receipt.grant_state_at_clear !== assessment.futureReadState ||
    !Number.isFinite(Date.parse(String(receipt.acknowledged_at ?? ""))) ||
    receipt.secure_erasure !== "not_claimed_or_verified" || receipt.remote_deletion !== "not_claimed_or_verified" ||
    Object.hasOwn(receipt, "title") || Object.hasOwn(receipt, "body")) {
    throw new Error("The service did not return the exact metadata-only copy-disposition receipt.");
  }
  return receipt as RecipientCopyDispositionReceipt;
}

function reviewIdentityKey(grant: FamilySharingGrant, invitation: FamilySharingInvitation | undefined, currentAdultID: string,
  recipientCompartmentID = "", overviewRevision = 0): string {
  return JSON.stringify([
    currentAdultID, recipientCompartmentID, overviewRevision, grant.id, grant.invitation_id, grant.sharer_adult_id, grant.recipient_adult_id,
    grant.compartment_id, grant.item_id, grant.scope, grant.purpose, grant.granted_at, grant.expires_at,
    invitation?.id ?? null, invitation?.grant_id ?? null, invitation?.sharer_adult_id ?? null,
    invitation?.recipient_adult_id ?? null, invitation?.compartment_id ?? null, invitation?.item_id ?? null,
    invitation?.scope ?? null, invitation?.purpose ?? null, invitation?.item_title ?? null, invitation?.item_version ?? null,
    invitation?.item_content_sha256 ?? null, invitation?.expires_at ?? null, invitation?.state ?? null,
  ]);
}

export function recipientCopyReviewKey(grant: FamilySharingGrant, invitation: FamilySharingInvitation | undefined, currentAdultID: string,
  recipientCompartmentID = "", overviewRevision = 0): string {
  return JSON.stringify([
    reviewIdentityKey(grant, invitation, currentAdultID, recipientCompartmentID, overviewRevision), grant.state,
    grant.revoked_at ?? null, grant.surrendered_at ?? null,
  ]);
}

export function recipientCopyReviewIsCurrent(copy: { key: string } | null, currentKey: string): boolean {
  return Boolean(copy && copy.key === currentKey);
}

export function shouldRevealRecipientCopyWording(futureReadState: FutureReadState, overviewCurrent: boolean): boolean {
  return overviewCurrent && futureReadState === "active";
}

export function canRetainRecipientReadResult(
  requestKey: string,
  currentKey: string,
  currentGrant: FamilySharingGrant,
  invitation: FamilySharingInvitation | undefined,
  currentAdultID: string,
  now: Date = new Date(),
): boolean {
  if (requestKey !== currentKey) return false;
  const assessment = assessRecipientGrantForCopyDisposition(currentGrant, invitation, currentAdultID, now);
  return assessment.ok && assessment.futureReadState === "active";
}

function futureReadMessage(state: FutureReadState): string {
  if (state === "active") return "Future reads remain allowed while this exact grant is active.";
  if (state === "revoked") return "The sharer revoked this grant. Future BHG reads are denied; a copy already read remains separate.";
  if (state === "surrendered") return "The recipient surrendered this grant. Future BHG reads are denied; a copy already read remains separate.";
  return "This exact grant expired. Future BHG reads are denied; a copy already read remains separate.";
}

export function RecipientCopyDispositionAcknowledgement({ receipt }: { receipt: RecipientCopyDispositionReceipt }) {
  return <div className="family-sharing__readback" aria-label="Redacted synthetic local-copy acknowledgement">
    <strong>Recipient BHG-managed panel-copy acknowledgement</strong>
    <code>Grant {receipt.grant_id} | invitation {receipt.invitation_id}</code>
    <code>Recipient {receipt.recipient_adult_id} | recipient compartment {receipt.recipient_compartment_id}</code>
    <code>Sharer's source compartment {receipt.compartment_id} | item {receipt.item_id} v{receipt.item_version} | SHA-256 {receipt.content_sha256}</code>
    <code>Reviewed revision {receipt.reviewed_revision} | operation {receipt.operation_id} | grant state at clear: {receipt.grant_state_at_clear}</code>
    <small>Receipt {receipt.id} recorded {receipt.acknowledged_at}. It reports only the recipient's BHG-managed panel copy. The sharer's source item remains in the owner compartment. Secure erasure and remote deletion are not claimed or verified.</small>
    <p className="family-sharing__state">This exact operation has a read-only receipt. Replaying the same operation returns that receipt without changing the source item.</p>
  </div>;
}

export function RecipientCopyDispositionPendingReceipt({
  scope,
  lookupState,
  retryConfirmed,
  canRecover,
  allowRetry = true,
  panelClearVerified = true,
  busy,
  onRetryConfirmed,
  onRecover,
  onRetry,
}: {
  scope: RecipientPanelCopyClearScope;
  lookupState: RecipientCopyDispositionLookupState;
  retryConfirmed: boolean;
  canRecover: boolean;
  allowRetry?: boolean;
  panelClearVerified?: boolean;
  busy: boolean;
  onRetryConfirmed: (confirmed: boolean) => void;
  onRecover: () => void;
  onRetry: () => void;
}) {
  return <div className="family-sharing__readback" aria-label="Pending recipient copy-disposition receipt">
    <strong>{panelClearVerified ? "Panel copy cleared" : "Panel copy state UNKNOWN"} · acknowledgement UNKNOWN</strong>
    <code>Grant {scope.grantID} | recipient {scope.recipientAdultID} | recipient compartment {scope.recipientCompartmentID}</code>
    <code>Item {scope.itemID} v{scope.itemVersion} | digest {scope.contentSha256}</code>
    <code>Reviewed revision {scope.reviewedRevision} | operation {scope.operationID}</code>
    {lookupState === "pending" && <p role="status">The exact metadata receipt is pending readback. No second write will be sent automatically.</p>}
    {lookupState === "checking" && <p role="status">Checking only the exact saved operation receipt. No write will be sent.</p>}
    {lookupState === "not_found" && <p role="status">No exact receipt is currently readable. The outcome remains UNKNOWN; no write was sent by this check.</p>}
    {lookupState === "unknown" && <p role="status">The receipt has not been verified. Check the exact operation by read-only lookup before considering any retry.</p>}
    {!canRecover && <p role="alert">The current recipient, compartment, invitation, or ended grant no longer matches this saved operation. Refresh the exact original scope before another read or write.</p>}
    <button type="button" onClick={onRecover} disabled={!canRecover || busy}>
      {busy && lookupState === "checking" ? "Checking exact receipt..." : "Check exact receipt (read only)"}
    </button>
    {lookupState === "not_found" && !allowRetry && <p role="alert">This reference was restored after a page reload. A missing receipt does not prove whether the panel copy was cleared; only read-only lookup is available here. No metadata retry was sent.</p>}
    {lookupState === "not_found" && allowRetry && <>
      <label className="family-sharing__check">
        <input type="checkbox" checked={retryConfirmed} onChange={(event) => onRetryConfirmed(event.target.checked)} disabled={!canRecover || busy} />
        <span>I reviewed this same operation ID and authorize one explicit metadata-only retry. Do not clear the panel copy again.</span>
      </label>
      <button type="button" onClick={onRetry} disabled={!canRecover || busy || !retryConfirmed}>
        {busy ? "Checking then retrying exact operation..." : "Retry same metadata operation"}
      </button>
    </>}
    <small>This reports only the recipient's BHG-managed panel copy. The sharer's source item remains. Secure erasure and remote deletion are not claimed or verified.</small>
  </div>;
}

export function FamilySharingCopyDispositionRehearsal({
  currentAdultID,
  recipientCompartmentID,
  overviewRevision,
  overviewCurrent,
  grant,
  invitation,
  existingPanelCopy,
  onCopyCleared,
  onGrantEnded,
  fetcher = fetch,
  clock = systemClock,
  recoveryStorage = browserCopyRecoveryStorage(),
}: {
  currentAdultID: string;
  recipientCompartmentID: string;
  overviewRevision: number;
  overviewCurrent: boolean;
  grant: FamilySharingGrant;
  invitation?: FamilySharingInvitation;
  existingPanelCopy?: FamilySharingItem | null;
  onCopyCleared: OnRecipientPanelCopyCleared;
  onGrantEnded?: (grant: FamilySharingGrant) => void | Promise<void>;
  fetcher?: FetchLike;
  clock?: () => Date;
  recoveryStorage?: RecipientCopyRecoveryStorage | null;
}) {
  const [copy, setCopy] = useState<{ key: string; item: FamilySharingItem } | null>(null);
  const [acknowledgement, setAcknowledgement] = useState<{
    key: string; receipt: RecipientCopyDispositionReceipt;
  } | null>(null);
  const [pendingReceiptScope, setPendingReceiptScope] = useState<RecipientPanelCopyClearScope | null>(null);
  const [pendingRestoredFromTab, setPendingRestoredFromTab] = useState(false);
  const [receiptLookupState, setReceiptLookupState] = useState<RecipientCopyDispositionLookupState>("unknown");
  const [retryConfirmed, setRetryConfirmed] = useState(false);
  const [surrenderReceipt, setSurrenderReceipt] = useState<FamilySharingGrant | null>(null);
  const [householdExitReview, setHouseholdExitReview] = useState<{
    status: "not_required" | "checking" | "verified" | "missing" | "stale" | "unknown";
    receipt: RecipientHouseholdExitReceipt | null;
  }>({ status: "unknown", receipt: null });
  const [clearConfirmed, setClearConfirmed] = useState(false);
  const [surrenderConfirmationKey, setSurrenderConfirmationKey] = useState("");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");

  const identityKey = reviewIdentityKey(grant, invitation, currentAdultID, recipientCompartmentID, overviewRevision);
  const grantIdentityKey = reviewIdentityKey(grant, invitation, currentAdultID, recipientCompartmentID, 0);
  const localSurrenderStillApplies = surrenderReceipt?.id === grant.id &&
    (grant.state === "active" || grant.state === "surrendered") &&
    reviewIdentityKey(surrenderReceipt, invitation, currentAdultID, recipientCompartmentID, overviewRevision) === identityKey;
  const effectiveGrant = localSurrenderStillApplies && surrenderReceipt ? surrenderReceipt : grant;
  const key = recipientCopyReviewKey(effectiveGrant, invitation, currentAdultID, recipientCompartmentID, overviewRevision);
  const surrenderConfirmed = surrenderConfirmationKey === key;
  const latestReview = useRef({ key, grant: effectiveGrant, invitation, currentAdultID, recipientCompartmentID, overviewRevision });
  latestReview.current = { key, grant: effectiveGrant, invitation, currentAdultID, recipientCompartmentID, overviewRevision };
  const existingCopyKey = existingPanelCopy
    ? JSON.stringify([existingPanelCopy.id, existingPanelCopy.compartment_id, existingPanelCopy.title, existingPanelCopy.version,
      existingPanelCopy.content_sha256, existingPanelCopy.body])
    : "missing";
  const assessment = assessRecipientGrantForCopyDisposition(effectiveGrant, invitation, currentAdultID, clock());
  const copyIsCurrent = recipientCopyReviewIsCurrent(copy, key);
  const currentAcknowledgement = overviewCurrent && acknowledgement?.key === key ? acknowledgement.receipt : null;
  const currentPendingScope = overviewCurrent && pendingReceiptScope && recipientCopyDispositionScopeMatchesCurrentReview(
    pendingReceiptScope, effectiveGrant, invitation, currentAdultID, recipientCompartmentID,
  ) ? pendingReceiptScope : null;

  useEffect(() => {
    setCopy(null);
    setAcknowledgement(null);
    setPendingReceiptScope(null);
    setPendingRestoredFromTab(false);
    setReceiptLookupState("unknown");
    setRetryConfirmed(false);
    setSurrenderReceipt(null);
    setClearConfirmed(false);
    setSurrenderConfirmationKey("");
    setError("");
  }, [grantIdentityKey]);

  useEffect(() => {
    if (!recoveryStorage) return;
    const saved = readPendingRecipientCopyReceiptReference(recoveryStorage, grant.id);
    if (saved.malformed) {
      setError("The saved copy-clear reference is unreadable. No copy-clear or receipt write is available.");
      return;
    }
    if (!saved.scope) return;
    if (!recipientCopyDispositionScopeMatchesCurrentReview(saved.scope, grant, invitation,
      currentAdultID, recipientCompartmentID)) {
      setError("The saved copy-clear reference belongs to a different recipient, compartment, invitation, or grant. No request was sent.");
      return;
    }
    setPendingReceiptScope(saved.scope);
    setPendingRestoredFromTab(true);
    setReceiptLookupState("unknown");
    setRetryConfirmed(false);
  }, [grantIdentityKey, recoveryStorage]);

  useEffect(() => {
    // A grant lifecycle change invalidates the old review immediately. Any exact
    // active wording is hidden until the next current overview. Preserve an
    // already verified exact local copy so a recipient can clear it after exit.
    setCopy((current) => rebindVerifiedRecipientCopy(current, key, effectiveGrant, invitation));
    setClearConfirmed(false);
    setSurrenderConfirmationKey("");
    setError("");
  }, [key]);

  useEffect(() => {
    let cancelled = false;
    const endedGrant = assessment.ok && (assessment.futureReadState === "revoked" || assessment.futureReadState === "surrendered");
    if (!endedGrant) {
      setHouseholdExitReview({ status: "not_required", receipt: null });
      return () => { cancelled = true; };
    }
    if (!overviewCurrent) {
      setHouseholdExitReview({ status: "stale", receipt: null });
      return () => { cancelled = true; };
    }
    setHouseholdExitReview({ status: "checking", receipt: null });
    void readCurrentRecipientHouseholdExitReceipt(currentAdultID, recipientCompartmentID, overviewRevision, fetcher)
      .then((receipt) => {
        if (cancelled) return;
        setHouseholdExitReview({ status: receipt ? "verified" : "missing", receipt });
      })
      .catch(() => {
        if (!cancelled) setHouseholdExitReview({ status: "unknown", receipt: null });
      });
    return () => { cancelled = true; };
  }, [key, overviewCurrent, currentAdultID, recipientCompartmentID, overviewRevision, fetcher]);

  useEffect(() => {
    let cancelled = false;
    if (!existingPanelCopy || !invitation) return () => { cancelled = true; };
    void verifyExistingRecipientPanelCopy(effectiveGrant, invitation, currentAdultID, existingPanelCopy, clock())
      .then((item) => { if (!cancelled) setCopy({ key, item }); })
      .catch((cause: unknown) => {
        if (!cancelled) setError(cause instanceof Error ? cause.message : "The retained exact copy could not be verified.");
      });
    return () => { cancelled = true; };
  }, [key, existingCopyKey, clock]);

  async function readCopy() {
    if (!overviewCurrent || !invitation || !assessment.ok || assessment.futureReadState !== "active" || currentAcknowledgement || busy) return;
    setBusy("read");
    setError("");
    const requestKey = key;
    try {
      const item = await readExactRecipientShareCopy(effectiveGrant, invitation, currentAdultID, fetcher, clock());
      const latest = latestReview.current;
      if (!canRetainRecipientReadResult(requestKey, latest.key, latest.grant, latest.invitation, latest.currentAdultID, clock())) {
        setError("The exact grant changed while the item was being read. The stale readback was discarded.");
        return;
      }
      setCopy({ key: requestKey, item });
    } catch (cause) {
      if (latestReview.current.key === requestKey) {
        setError(cause instanceof Error ? cause.message : "The exact shared item could not be read.");
      }
    } finally {
      setBusy("");
    }
  }

  async function surrenderGrant() {
    if (!overviewCurrent || latestReview.current.key !== key || !invitation || !assessment.ok ||
      assessment.futureReadState !== "active" || !surrenderConfirmed || currentAcknowledgement || busy) return;
    setBusy("surrender");
    setError("");
    try {
      const receipt = await surrenderReviewedRecipientGrant(effectiveGrant, invitation, currentAdultID, true, fetcher, clock());
      setSurrenderReceipt(receipt);
      setSurrenderConfirmationKey("");
      await onGrantEnded?.(receipt);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Future-read surrender could not be confirmed.");
    } finally {
      setBusy("");
    }
  }

  async function clearCopy() {
    if (!overviewCurrent || !familyCompartmentIDPattern.test(recipientCompartmentID) || !Number.isSafeInteger(overviewRevision) ||
      !invitation || !recoveryStorage || typeof onCopyCleared !== "function" || !copyIsCurrent || !copy ||
      !assessment.ok || (assessment.futureReadState !== "revoked" && assessment.futureReadState !== "surrendered") ||
      !clearConfirmed || currentAcknowledgement || pendingReceiptScope || busy) return;
    setBusy("clear");
    setError("");
    let parentCopyCleared = false;
    let savedScope: RecipientPanelCopyClearScope | null = null;
    try {
      const exactExitReceipt = await readCurrentRecipientHouseholdExitReceipt(
        currentAdultID, recipientCompartmentID, overviewRevision, fetcher,
      );
      if (!exactExitReceipt) throw new Error("Confirm this adult's exact household exit before reporting recipient copy removal.");
      setHouseholdExitReview({ status: "verified", receipt: exactExitReceipt });
      const reviewContext: RecipientCopyDispositionReviewContext = {
        recipientCompartmentID,
        reviewedRevision: overviewRevision,
        operationID: newRecipientCopyDispositionOperationID(),
      };
      const receipt = await acknowledgeLocalPanelCopyClear(
        effectiveGrant, invitation, currentAdultID, copy.item, reviewContext, true, async (scope) => {
          savePendingRecipientCopyReceiptReference(recoveryStorage, scope);
          savedScope = scope;
          await onCopyCleared(scope);
          parentCopyCleared = true;
          setCopy(null);
          setClearConfirmed(false);
          setPendingReceiptScope(scope);
          setPendingRestoredFromTab(false);
          setReceiptLookupState("pending");
          setRetryConfirmed(false);
        }, currentAcknowledgement, clock(), fetcher,
      );
      setAcknowledgement({ key, receipt });
      setPendingReceiptScope(null);
      setRetryConfirmed(false);
    } catch (cause) {
      if (!parentCopyCleared && savedScope) discardPendingRecipientCopyReceiptReference(recoveryStorage, savedScope);
      if (parentCopyCleared) setReceiptLookupState("unknown");
      setError(parentCopyCleared
        ? "The exact parent copy was cleared, but its receipt is UNKNOWN. Check the exact operation with a read-only lookup; no copy clear will be repeated."
        : cause instanceof Error ? cause.message : "The local panel copy could not be cleared.");
    } finally {
      setBusy("");
    }
  }

  function pendingReceiptMatchesCurrentReview(scope: RecipientPanelCopyClearScope): boolean {
    return overviewCurrent && assessment.ok &&
      (assessment.futureReadState === "revoked" || assessment.futureReadState === "surrendered") &&
      recipientCopyDispositionScopeMatchesCurrentReview(scope, effectiveGrant, invitation, currentAdultID, recipientCompartmentID);
  }

  async function recoverReceiptReadOnly() {
    if (!pendingReceiptScope || currentAcknowledgement || busy) return;
    const scope = pendingReceiptScope;
    if (!pendingReceiptMatchesCurrentReview(scope)) {
      setRetryConfirmed(false);
      setReceiptLookupState("unknown");
      setError("The current recipient, compartment, invitation, or ended grant no longer matches this pending receipt. Refresh and review the exact original scope; no lookup or write was sent.");
      return;
    }
    setBusy("receipt");
    setError("");
    setReceiptLookupState("checking");
    try {
      const receipt = pendingRestoredFromTab && recoveryStorage
        ? await recoverPendingRecipientCopyReceiptReadOnly(recoveryStorage, effectiveGrant, invitation,
          currentAdultID, recipientCompartmentID, fetcher, clock())
        : await readRecipientCopyDisposition(effectiveGrant, invitation!, currentAdultID, scope, fetcher, clock());
      if (receipt) {
        setAcknowledgement({ key, receipt });
        setPendingReceiptScope(null);
        setReceiptLookupState("unknown");
        setRetryConfirmed(false);
      } else {
        setRetryConfirmed(false);
        setReceiptLookupState("not_found");
      }
    } catch (cause) {
      setRetryConfirmed(false);
      setReceiptLookupState("unknown");
      setError(cause instanceof Error
        ? `The exact receipt lookup failed; status remains UNKNOWN. No write was sent. ${cause.message}`
        : "The exact receipt lookup failed; status remains UNKNOWN. No write was sent.");
    } finally {
      setBusy("");
    }
  }

  async function retryReceiptWrite() {
    if (!pendingReceiptScope || pendingRestoredFromTab || !invitation || !retryConfirmed || receiptLookupState !== "not_found" || currentAcknowledgement || busy) return;
    const scope = pendingReceiptScope;
    if (!pendingReceiptMatchesCurrentReview(scope)) {
      setRetryConfirmed(false);
      setReceiptLookupState("unknown");
      setError("The exact current recipient or grant review changed. No metadata retry was sent.");
      return;
    }
    setBusy("receipt");
    setError("");
    setReceiptLookupState("checking");
    try {
      const existing = await readRecipientCopyDisposition(effectiveGrant, invitation, currentAdultID, scope, fetcher, clock());
      const receipt = existing ?? await recordRecipientCopyDisposition(effectiveGrant, invitation, currentAdultID, scope, fetcher, clock());
      setAcknowledgement({ key, receipt });
      setPendingReceiptScope(null);
      setReceiptLookupState("unknown");
      setRetryConfirmed(false);
    } catch (cause) {
      setRetryConfirmed(false);
      setReceiptLookupState("unknown");
      setError(cause instanceof Error ? cause.message : "The metadata receipt remains unconfirmed; status is UNKNOWN.");
    } finally {
      setBusy("");
    }
  }

  const validReviewBinding = overviewCurrent && familyCompartmentIDPattern.test(recipientCompartmentID) &&
    Number.isSafeInteger(overviewRevision) && overviewRevision > 0;
  const exactHouseholdExit = recipientHouseholdExitMatchesReview(
    householdExitReview.receipt, currentAdultID, recipientCompartmentID, overviewRevision, overviewCurrent,
  );
  const canRead = validReviewBinding && assessment.ok && assessment.futureReadState === "active" && !existingPanelCopy &&
    !copyIsCurrent && !currentAcknowledgement && busy === "";
  const canSurrender = canRead && surrenderConfirmed;
  const canClear = validReviewBinding && assessment.ok && (assessment.futureReadState === "revoked" || assessment.futureReadState === "surrendered") &&
    exactHouseholdExit && Boolean(recoveryStorage) && typeof onCopyCleared === "function" && copyIsCurrent && clearConfirmed && !currentAcknowledgement && !pendingReceiptScope && busy === "";
  const pendingReceiptCanRecover = Boolean(currentPendingScope && pendingReceiptMatchesCurrentReview(currentPendingScope));

  return <section className="family-sharing__entry" aria-label="Recipient copy disposition rehearsal">
    <strong>Recipient copy disposition · synthetic rehearsal</strong>
    {assessment.ok ? <>
      <div className="family-sharing__scope" aria-label="Exact accepted share under review">
        <span>Recipient <code>{effectiveGrant.recipient_adult_id}</code> | sharer <code>{effectiveGrant.sharer_adult_id}</code></span>
        <span>Grant <code>{effectiveGrant.id}</code> | invitation <code>{effectiveGrant.invitation_id}</code> | state {assessment.futureReadState}</span>
        <span>Owner compartment <code>{effectiveGrant.compartment_id}</code> | exact item <code>{effectiveGrant.item_id}</code></span>
        <span>Scope {effectiveGrant.scope} | invitation item version {Number.isSafeInteger(invitation?.item_version) && Number(invitation?.item_version) > 0 ? invitation?.item_version : "unavailable"} | digest <code>{invitation?.item_content_sha256}</code></span>
        <span>Recipient compartment <code>{recipientCompartmentID}</code> | reviewed overview revision {overviewRevision} {overviewCurrent ? "(current)" : "(stale; refresh before acting)"}</span>
      </div>
      <p className="family-sharing__state" role="status">{futureReadMessage(assessment.futureReadState)}</p>
      {assessment.futureReadState === "active" && <>
        {!existingPanelCopy && !copyIsCurrent && <button type="button" onClick={() => void readCopy()} disabled={!canRead}>
          {busy === "read" ? "Reading exact item…" : "Read this exact shared item"}
        </button>}
        <label className="family-sharing__check">
          <input type="checkbox" checked={surrenderConfirmed} onChange={(event) => setSurrenderConfirmationKey(event.target.checked ? key : "")} disabled={busy !== "" || Boolean(currentAcknowledgement)} />
          <span>I reviewed this exact recipient grant and want future BHG reads stopped. This does not clear a panel copy.</span>
        </label>
        <button className="is-danger" type="button" onClick={() => void surrenderGrant()} disabled={!canSurrender}>
          {busy === "surrender" ? "Ending future reads…" : "End future reads"}
        </button>
      </>}
      {copyIsCurrent && copy && !overviewCurrent && <p className="family-sharing__state">Cached wording is hidden until the exact permission overview is current.</p>}
      {copyIsCurrent && copy && overviewCurrent && <div className="family-sharing__readback" aria-label="Current exact item copy in this panel">
        <strong>{shouldRevealRecipientCopyWording(assessment.futureReadState, overviewCurrent)
          ? copy.item.title
          : "Previously read recipient copy · wording hidden"} | version {copy.item.version}</strong>
        <code>Compartment {copy.item.compartment_id} | item {copy.item.id} | SHA-256 {copy.item.content_sha256}</code>
        {shouldRevealRecipientCopyWording(assessment.futureReadState, overviewCurrent)
          ? <p>{copy.item.body}</p>
          : <p className="family-sharing__state">Future reads are denied. The exact retained wording is hidden here; only its item version and digest are shown for the local copy-clear review.</p>}
        {(assessment.futureReadState === "revoked" || assessment.futureReadState === "surrendered") ? <>
          <label className="family-sharing__check">
            <input type="checkbox" checked={clearConfirmed} onChange={(event) => setClearConfirmed(event.target.checked)} disabled={busy !== "" || Boolean(currentAcknowledgement)} />
            <span>I reviewed this exact ended grant, recipient compartment, item version, and digest; clear only this recipient's BHG-managed panel copy.</span>
          </label>
          {householdExitReview.status === "checking" && <p className="family-sharing__state" role="status">Checking the current recipient household-exit receipt before enabling copy removal.</p>}
          {householdExitReview.status === "missing" && <p className="family-sharing__state">A confirmed exit for this recipient adult and compartment is required before recording a local-copy acknowledgement.</p>}
          {householdExitReview.status === "stale" && <p className="family-sharing__state">The recipient overview is stale. Refresh before checking household exit or clearing this copy.</p>}
          {householdExitReview.status === "unknown" && <p className="family-sharing__state is-error" role="alert">The current household-exit receipt could not be verified. No copy was cleared.</p>}
          {!recoveryStorage && <p className="family-sharing__state is-error" role="alert">This tab cannot retain the exact operation reference for recovery. Copy clearing is unavailable.</p>}
          {exactHouseholdExit && <p className="family-sharing__state" role="status">The current exact household-exit receipt matches this recipient compartment. No copy deletion was performed by that exit.</p>}
          <button className="is-danger" type="button" onClick={() => void clearCopy()} disabled={!canClear}>
            {busy === "clear" ? "Clearing this panel copy…" : "Clear recipient panel copy and record receipt"}
          </button>
        <small>This action clears only the exact recipient panel copy at the accepted item version. The sharer's source item remains in the owner compartment. Secure erasure and remote deletion are not claimed or verified.</small>
        </> : null}
      </div>}
      {existingPanelCopy && assessment.futureReadState === "active" &&
        <p className="family-sharing__state">A copy-clear acknowledgement is available only after this exact grant is revoked or surrendered.</p>}
      {!copyIsCurrent && !currentAcknowledgement && assessment.futureReadState !== "active" && existingPanelCopy &&
        <p className="family-sharing__state">The grant is no longer readable. A retained panel copy must pass exact item digest review before this component can clear it.</p>}
      {currentAcknowledgement && <RecipientCopyDispositionAcknowledgement receipt={currentAcknowledgement} />}
      {currentAcknowledgement && <p className="family-sharing__state">{futureReadMessage(currentAcknowledgement.grant_state_at_clear)}</p>}
    </> : <p className="family-sharing__state is-error" role="alert">{assessment.message}</p>}
    {pendingRestoredFromTab && currentPendingScope && <p className="family-sharing__state" role="status">Recovered only this tab's exact redacted operation reference after reload. No prior panel wording was restored. Check the receipt by GET; a metadata retry is unavailable from this remount.</p>}
    {currentPendingScope && <RecipientCopyDispositionPendingReceipt
      scope={currentPendingScope}
      lookupState={receiptLookupState}
      retryConfirmed={retryConfirmed}
      canRecover={pendingReceiptCanRecover}
      allowRetry={!pendingRestoredFromTab}
      panelClearVerified={!pendingRestoredFromTab}
      busy={busy !== ""}
      onRetryConfirmed={setRetryConfirmed}
      onRecover={() => void recoverReceiptReadOnly()}
      onRetry={() => void retryReceiptWrite()}
    />}
    {error && <p className="family-sharing__state is-error" role="alert">{error}</p>}
    {!assessment.ok && <p className="family-sharing__state">No read, surrender, or panel-copy clear is available while exact recipient and grant state are ambiguous.</p>}
    <small>Imported and shared content remains synthetic test data here. Secure erasure and remote deletion are not claimed or verified; this rehearsal cannot verify copies in browser storage, operating-system media, backups, screenshots, or recipient-controlled locations.</small>
  </section>;
}
