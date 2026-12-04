import { useEffect, useRef, useState } from "react";
import {
  FamilySharingError,
  familyItemHasExactSourceCitation,
  isReviewedFamilyItemCurrent,
  loadFamilySharingOverview,
  readLatestOwnedFamilyItem,
} from "./FamilySharingPanel";
import type { FamilySharingItem, FamilySharingOverview } from "./FamilySharingPanel";
import {
  FamilySourceForgetTargetReviewCard,
  familySourceForgetTargetReviewMatches,
  reviewFamilySourceForgetTarget,
} from "./FamilySourceForgetTargetReview";
import type { FamilySourceForgetTargetReview } from "./FamilySourceForgetTargetReview";

export const familySourceForgetContractVersion = "bhg.family-source-forget.v1";
const familyAPI = "/api/v1/family-sharing/v1";
// Keep the tab key stable so an older source-only check remains readable after an app update.
const recoveryKey = "bhg.family-source-forget.readback.v1";

export type FamilySourceForgetOwner = {
  adultID: string;
  compartmentID: string;
  familyRevision: number;
  overviewCurrent: boolean;
  /** Parent's fresh overview identity; never retained or rendered. */
  overviewSnapshot?: FamilySharingOverview;
};

export type FamilySourceForgetPreview = {
  adult_id: string;
  compartment_id: string;
  source_id: string;
  source_ref: string;
  source_sha256: string;
  store_id: string;
  store_revision: number;
  family_revision: number;
  linked_item_ids: string[];
  active_grant_ids: string[];
  pending_invitation_ids: string[];
};

export type FamilySourceForgetResult = {
  source_id: string;
  source_ref: string;
  source_removed: boolean;
  source_absent_from_active_store: boolean;
  linked_item_ids_retained: string[];
  store_revision: number;
  scope: "active_store_only";
  backup_claim: "not_managed_or_verified";
  erasure_claim: "not_securely_erased";
  recipient_copies: "not_claimed_or_verified";
};

export type FamilySourceStatus = {
  adult_id: string;
  compartment_id: string;
  source_id: string;
  source_ref: string;
  store_id: string;
  store_revision: number;
  source_present: boolean;
  scope: "active_store_only";
};

export type FamilySourceForgetClient = {
  preview: (sourceID: string, sourceRef: string) => Promise<unknown>;
  forget: (preview: FamilySourceForgetPreview, confirmed: true) => Promise<unknown>;
  status: (sourceID: string, sourceRef: string) => Promise<unknown>;
  listCitedStatuses: () => Promise<unknown>;
};

export type FamilySourceForgetJourneyClient = {
  overview: () => Promise<FamilySharingOverview>;
  item: (compartmentID: string, itemID: string) => Promise<FamilySharingItem>;
};

export function createFamilySourceForgetJourneyClient(fetcher: typeof fetch = fetch): FamilySourceForgetJourneyClient {
  return {
    overview: () => loadFamilySharingOverview(fetcher),
    item: (compartmentID, itemID) => readLatestOwnedFamilyItem(compartmentID, itemID, fetcher),
  };
}

export type FamilySourceForgetRecoveryStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;

/** Tab-session reference only; source bytes, digests, quotes, and item bodies are excluded. */
type FamilySourceForgetRecoveryIdentity = {
  adult_id: string;
  compartment_id: string;
  source_id: string;
  source_ref: string;
  store_id: string;
};

export type FamilySourceForgetRecoveryScope = {
  targetItemID: string;
  siblingItemID: string;
  revokedGrantID: string;
};

export type FamilySourceForgetRecoveryIntent = FamilySourceForgetRecoveryIdentity & (
  { schema_version: 1 } |
  { schema_version: 2; target_item_id: string; sibling_item_id: string; revoked_grant_id: string }
);

type RecordValue = Record<string, unknown>;

function record(value: unknown): RecordValue | null {
  return value !== null && typeof value === "object" && !Array.isArray(value) ? value as RecordValue : null;
}

function sourceReference(value: unknown): value is string {
  return typeof value === "string" && value.startsWith("synth-") && value.length <= 128 &&
    value.trim() === value && !/[\u0000-\u001f\u007f]/.test(value);
}

function opaqueIDs(value: unknown, prefix: string): value is string[] {
  return Array.isArray(value) && value.length <= 500 &&
    value.every((id) => typeof id === "string" && new RegExp(`^${prefix}_[0-9a-f]{32}$`).test(id)) &&
    new Set(value).size === value.length;
}

function revision(value: unknown): value is number {
  return Number.isSafeInteger(value) && Number(value) >= 0;
}

function parsePreview(value: unknown): FamilySourceForgetPreview | null {
  const candidate = record(value);
  if (!candidate || typeof candidate.adult_id !== "string" || !candidate.adult_id.startsWith("adult-synth-") ||
    typeof candidate.compartment_id !== "string" || !/^fcomp_[0-9a-f]{32}$/.test(candidate.compartment_id) ||
    !sourceReference(candidate.source_id) || !sourceReference(candidate.source_ref) ||
    typeof candidate.source_sha256 !== "string" || !/^[0-9a-f]{64}$/.test(candidate.source_sha256) ||
    typeof candidate.store_id !== "string" || !candidate.store_id || candidate.store_id.length > 128 ||
    !revision(candidate.store_revision) || !revision(candidate.family_revision) ||
    !opaqueIDs(candidate.linked_item_ids, "fitem") || !opaqueIDs(candidate.active_grant_ids, "fgrant") ||
    !opaqueIDs(candidate.pending_invitation_ids, "finvite")) return null;
  return candidate as FamilySourceForgetPreview;
}

function parseResult(value: unknown): FamilySourceForgetResult | null {
  const candidate = record(value);
  if (!candidate || !sourceReference(candidate.source_id) || !sourceReference(candidate.source_ref) ||
    candidate.source_removed !== true || candidate.source_absent_from_active_store !== true ||
    !opaqueIDs(candidate.linked_item_ids_retained, "fitem") || !revision(candidate.store_revision) ||
    candidate.scope !== "active_store_only" || candidate.backup_claim !== "not_managed_or_verified" ||
    candidate.erasure_claim !== "not_securely_erased" || candidate.recipient_copies !== "not_claimed_or_verified") return null;
  return candidate as FamilySourceForgetResult;
}

function parseStatus(value: unknown): FamilySourceStatus | null {
  const candidate = record(value);
  if (!candidate || typeof candidate.adult_id !== "string" || !candidate.adult_id.startsWith("adult-synth-") ||
    typeof candidate.compartment_id !== "string" || !/^fcomp_[0-9a-f]{32}$/.test(candidate.compartment_id) ||
    !sourceReference(candidate.source_id) || !sourceReference(candidate.source_ref) ||
    typeof candidate.store_id !== "string" || !candidate.store_id || candidate.store_id.length > 128 ||
    !revision(candidate.store_revision) || typeof candidate.source_present !== "boolean" ||
    candidate.scope !== "active_store_only") return null;
  return candidate as FamilySourceStatus;
}

function browserSessionStorage(): FamilySourceForgetRecoveryStorage | null {
  try {
    return typeof window === "undefined" ? null : window.sessionStorage;
  } catch {
    return null;
  }
}

function parseRecoveryIntent(value: unknown): FamilySourceForgetRecoveryIntent | null {
  const candidate = record(value);
  if (!candidate || typeof candidate.adult_id !== "string" ||
    !candidate.adult_id.startsWith("adult-synth-") ||
    typeof candidate.compartment_id !== "string" || !/^fcomp_[0-9a-f]{32}$/.test(candidate.compartment_id) ||
    !sourceReference(candidate.source_id) || !sourceReference(candidate.source_ref) ||
    typeof candidate.store_id !== "string" || !candidate.store_id || candidate.store_id.length > 128) return null;
  if (candidate.schema_version === 1 && Object.keys(candidate).sort().join(",") ===
    "adult_id,compartment_id,schema_version,source_id,source_ref,store_id") return candidate as FamilySourceForgetRecoveryIntent;
  if (candidate.schema_version !== 2 || Object.keys(candidate).sort().join(",") !==
    "adult_id,compartment_id,revoked_grant_id,schema_version,sibling_item_id,source_id,source_ref,store_id,target_item_id" ||
    typeof candidate.target_item_id !== "string" || !/^fitem_[0-9a-f]{32}$/.test(candidate.target_item_id) ||
    typeof candidate.sibling_item_id !== "string" || !/^fitem_[0-9a-f]{32}$/.test(candidate.sibling_item_id) ||
    candidate.target_item_id === candidate.sibling_item_id ||
    typeof candidate.revoked_grant_id !== "string" || !/^fgrant_[0-9a-f]{32}$/.test(candidate.revoked_grant_id)) return null;
  return candidate as FamilySourceForgetRecoveryIntent;
}

export function readFamilySourceForgetRecoveryIntent(
  storage: FamilySourceForgetRecoveryStorage | null,
  owner: FamilySourceForgetOwner,
): FamilySourceForgetRecoveryIntent | null {
  if (!storage) return null;
  let stored: string | null;
  try {
    stored = storage.getItem(recoveryKey);
  } catch {
    throw new Error("The saved tab check could not be read. No new source deletion was sent.");
  }
  if (stored === null) return null;
  let value: unknown;
  try {
    value = stored.length <= 1024 ? JSON.parse(stored) : null;
  } catch {
    value = null;
  }
  const intent = parseRecoveryIntent(value);
  if (!intent) throw new Error("The saved tab check is invalid. Discard it before reviewing another source; no new deletion was sent.");
  if (intent.adult_id !== owner.adultID || intent.compartment_id !== owner.compartmentID) {
    throw new Error("The saved tab check belongs to another adult or compartment. Switch back to check it; no new deletion was sent.");
  }
  return intent;
}

export function rememberFamilySourceForgetRecoveryIntent(
  storage: FamilySourceForgetRecoveryStorage | null,
  owner: FamilySourceForgetOwner,
  value: FamilySourceForgetPreview,
  scope?: FamilySourceForgetRecoveryScope,
): FamilySourceForgetRecoveryIntent {
  const preview = parsePreview(value);
  if (!storage || !owner.overviewCurrent || !preview || preview.adult_id !== owner.adultID ||
    preview.compartment_id !== owner.compartmentID || preview.family_revision !== owner.familyRevision) {
    throw new Error("An exact saved tab check is required before source deletion. No new deletion request was sent.");
  }
  const identity: FamilySourceForgetRecoveryIdentity = {
    adult_id: preview.adult_id, compartment_id: preview.compartment_id,
    source_id: preview.source_id, source_ref: preview.source_ref, store_id: preview.store_id,
  };
  if (scope && (preview.linked_item_ids.length !== 1 || preview.linked_item_ids[0] !== scope.targetItemID ||
    !/^fitem_[0-9a-f]{32}$/.test(scope.siblingItemID) || scope.siblingItemID === scope.targetItemID ||
    !/^fgrant_[0-9a-f]{32}$/.test(scope.revokedGrantID))) {
    throw new Error("The saved tab check did not match the exact reviewed target, sibling, and revoked grant. No deletion request was sent.");
  }
  const intent: FamilySourceForgetRecoveryIntent = scope
    ? { ...identity, schema_version: 2, target_item_id: scope.targetItemID,
      sibling_item_id: scope.siblingItemID, revoked_grant_id: scope.revokedGrantID }
    : { ...identity, schema_version: 1 };
  const existing = readFamilySourceForgetRecoveryIntent(storage, owner);
  if (existing && (existing.source_id !== intent.source_id || existing.source_ref !== intent.source_ref ||
    existing.store_id !== intent.store_id || existing.schema_version !== intent.schema_version ||
    (existing.schema_version === 2 && intent.schema_version === 2 &&
      (existing.target_item_id !== intent.target_item_id || existing.sibling_item_id !== intent.sibling_item_id ||
        existing.revoked_grant_id !== intent.revoked_grant_id)))) {
    throw new Error("Resolve or discard the prior exact saved tab check before deleting another source. No new deletion request was sent.");
  }
  try {
    storage.setItem(recoveryKey, JSON.stringify(intent));
  } catch {
    throw new Error("The exact source reference could not be saved in this tab. No new deletion request was sent.");
  }
  const retained = readFamilySourceForgetRecoveryIntent(storage, owner);
  if (!retained || retained.source_id !== intent.source_id || retained.source_ref !== intent.source_ref ||
    retained.store_id !== intent.store_id || retained.schema_version !== intent.schema_version ||
    (retained.schema_version === 2 && intent.schema_version === 2 &&
      (retained.target_item_id !== intent.target_item_id || retained.sibling_item_id !== intent.sibling_item_id ||
        retained.revoked_grant_id !== intent.revoked_grant_id))) {
    throw new Error("The exact source reference was not retained in this tab. No new deletion request was sent.");
  }
  return intent;
}

export async function checkSavedFamilySourceStatus(
  client: FamilySourceForgetClient,
  storage: FamilySourceForgetRecoveryStorage | null,
  owner: FamilySourceForgetOwner,
): Promise<FamilySourceStatus> {
  const intent = readFamilySourceForgetRecoveryIntent(storage, owner);
  if (!intent) throw new Error("There is no saved exact source check in this tab. No new deletion request was sent.");
  return checkFamilySourceStatus(client, owner, intent.source_id, intent.source_ref, intent.store_id);
}

/** A lost write response is reconciled only from the saved source scope and fresh reads. */
export async function reconcileSavedFamilySourceForgetJourney(
  client: FamilySourceForgetClient,
  journey: FamilySourceForgetJourneyClient,
  storage: FamilySourceForgetRecoveryStorage | null,
  owner: FamilySourceForgetOwner,
  targetItemID: string,
  siblingItemID: string,
  revokedGrantID: string,
): Promise<FamilySourceForgetJourneyReadback> {
  const intent = readFamilySourceForgetRecoveryIntent(storage, owner);
  if (!intent) throw new Error("No saved exact source check is available. The prior deletion outcome remains unknown.");
  if (intent.schema_version !== 2) {
    throw new Error("This older saved check binds only the source. Read its status; the original target, sibling, and grant cannot be attributed to it. The deletion outcome remains UNKNOWN.");
  }
  if (targetItemID !== intent.target_item_id || siblingItemID !== intent.sibling_item_id ||
    revokedGrantID !== intent.revoked_grant_id) {
    throw new Error("The entered target, sibling, or revoked grant differs from the saved exact review. The deletion outcome remains UNKNOWN; no read or write was sent.");
  }
  const status = await checkSavedFamilySourceStatus(client, storage, owner);
  if (status.source_present) {
    throw new Error("The saved source is still present. The prior deletion outcome remains unknown; no new deletion request was sent.");
  }
  const readback = await readFamilySourceForgetJourney(client, journey, owner,
    intent.source_id, intent.source_ref, targetItemID, siblingItemID, revokedGrantID);
  if (readback.targetSource.store_id !== intent.store_id ||
    readback.targetSource.store_revision < status.store_revision) {
    throw new Error("The current source and sibling readback does not match the saved store. The prior deletion outcome remains unknown.");
  }
  return readback;
}

function exactEnvelope(value: unknown, field: "preview" | "result" | "status" | "cited_sources"): unknown {
  const candidate = record(value);
  if (!candidate || Object.keys(candidate).length !== 2 || candidate.contract_version !== familySourceForgetContractVersion ||
    !Object.hasOwn(candidate, field)) {
    throw new Error("The synthetic source-custody response was not recognized. Refresh before continuing.");
  }
  return candidate[field];
}

function sourcePath(sourceID: string, sourceRef: string): string {
  if (!sourceReference(sourceID) || !sourceReference(sourceRef)) {
    throw new Error("Enter one exact synthetic source ID and reference before review.");
  }
  return `${familyAPI}/sources/${encodeURIComponent(sourceID)}/references/${encodeURIComponent(sourceRef)}`;
}

async function readJSON(fetcher: typeof fetch, path: string, init: RequestInit): Promise<unknown> {
  let response: Response;
  try {
    response = await fetcher(path, init);
  } catch {
    throw new Error(init.method === "POST"
      ? "The source deletion response was lost. The request may have reached BHG; its outcome is unknown and no automatic retry was sent."
      : "The current source-custody state could not be read. No deletion request was sent by this read.");
  }
  if (!response.ok) throw new Error(`Synthetic source custody is unavailable (HTTP ${response.status}). Refresh the current family state; no deletion was retried.`);
  return response.json();
}

export function createFamilySourceForgetClient(fetcher: typeof fetch = fetch): FamilySourceForgetClient {
  const headers = { Accept: "application/json" };
  return {
    async preview(sourceID, sourceRef) {
      return exactEnvelope(await readJSON(fetcher, `${sourcePath(sourceID, sourceRef)}/forget/preview`, {
        method: "GET", credentials: "same-origin", cache: "no-store", headers,
      }), "preview");
    },
    async forget(preview, confirmed) {
      if (confirmed !== true) throw new Error("Confirm the exact reviewed synthetic source before deletion.");
      return exactEnvelope(await readJSON(fetcher, `${sourcePath(preview.source_id, preview.source_ref)}/forget`, {
        method: "POST", credentials: "same-origin", cache: "no-store",
        headers: { ...headers, "Content-Type": "application/json" },
        body: JSON.stringify({
          contract_version: familySourceForgetContractVersion,
          preview,
          confirm_exact_source_forget: true,
        }),
      }), "result");
    },
    async status(sourceID, sourceRef) {
      return exactEnvelope(await readJSON(fetcher, `${sourcePath(sourceID, sourceRef)}/status`, {
        method: "GET", credentials: "same-origin", cache: "no-store", headers,
      }), "status");
    },
    async listCitedStatuses() {
      return exactEnvelope(await readJSON(fetcher, `${familyAPI}/sources/cited-status`, {
        method: "GET", credentials: "same-origin", cache: "no-store", headers,
      }), "cited_sources");
    },
  };
}

export type FamilySourceForgetAssessment = {
  state: "reviewable" | "blocked";
  preview: FamilySourceForgetPreview | null;
  reviewKey: string | null;
  message: string;
};

function previewKey(preview: FamilySourceForgetPreview): string {
  return JSON.stringify([
    preview.adult_id, preview.compartment_id, preview.source_id, preview.source_ref, preview.source_sha256,
    preview.store_id, preview.store_revision, preview.family_revision, preview.linked_item_ids,
    preview.active_grant_ids, preview.pending_invitation_ids,
  ]);
}

export function assessFamilySourceForget(value: unknown, owner: FamilySourceForgetOwner, sourceID: string, sourceRef: string): FamilySourceForgetAssessment {
  const preview = parsePreview(value);
  if (!owner.overviewCurrent || !preview || preview.adult_id !== owner.adultID ||
    preview.compartment_id !== owner.compartmentID || preview.family_revision !== owner.familyRevision ||
    preview.source_id !== sourceID || preview.source_ref !== sourceRef) {
    return { state: "blocked", preview: null, reviewKey: null, message: "The exact authenticated adult, compartment, source, or family revision could not be verified. Refresh and review again." };
  }
  return { state: "reviewable", preview, reviewKey: previewKey(preview), message: "Review the exact linked items and current share state before confirming." };
}

export type FamilySourceForgetConfirmation = {
  state: "blocked" | "changed" | "verified";
  assessment: FamilySourceForgetAssessment;
  result: FamilySourceForgetResult | null;
  status: FamilySourceStatus | null;
  message: string;
};

// A separate read-only check supports recovery after a lost write response or
// panel reload. Absence never attributes the deletion to a specific request.
export async function checkFamilySourceStatus(
  client: FamilySourceForgetClient,
  owner: FamilySourceForgetOwner,
  sourceID: string,
  sourceRef: string,
  expectedStoreID?: string,
): Promise<FamilySourceStatus> {
  if (!owner.overviewCurrent || !sourceReference(sourceID) || !sourceReference(sourceRef)) {
    throw new Error("Refresh this authenticated adult compartment and enter one exact synthetic source before checking status.");
  }
  const status = parseStatus(await client.status(sourceID, sourceRef));
  if (!status || status.adult_id !== owner.adultID || status.compartment_id !== owner.compartmentID ||
    status.source_id !== sourceID || status.source_ref !== sourceRef ||
    (expectedStoreID !== undefined && status.store_id !== expectedStoreID)) {
    throw new Error("The exact authenticated adult, compartment, source, or store status could not be verified.");
  }
  return status;
}

// A fresh app session can discover retained owner citations without relying on
// tab storage. Presence/absence is current state, never a deletion receipt.
export async function readFamilyCitedSourceStatuses(
  client: FamilySourceForgetClient,
  owner: FamilySourceForgetOwner,
): Promise<FamilySourceStatus[]> {
  if (!owner.overviewCurrent) throw new Error("Refresh this authenticated adult compartment before reading cited source status.");
  const value = await client.listCitedStatuses();
  if (!Array.isArray(value) || value.length > 100) throw new Error("The protected cited-source status list is invalid.");
  const statuses: FamilySourceStatus[] = [];
  const seen = new Set<string>();
  let storeID = "";
  let storeRevision = -1;
  for (const entry of value) {
    const metadata = record(entry);
    if (!metadata || Object.keys(metadata).sort().join(",") !==
      "adult_id,compartment_id,scope,source_id,source_present,source_ref,store_id,store_revision") {
      throw new Error("The protected cited-source status list contains unexpected fields.");
    }
    const status = parseStatus(entry);
    if (!status || status.adult_id !== owner.adultID || status.compartment_id !== owner.compartmentID ||
      (storeID && status.store_id !== storeID) || (storeRevision >= 0 && status.store_revision !== storeRevision)) {
      throw new Error("The protected cited-source status list does not match this adult, compartment, or store.");
    }
    const key = JSON.stringify([status.source_id, status.source_ref]);
    if (seen.has(key)) throw new Error("The protected cited-source status list contains an ambiguous reference.");
    seen.add(key);
    storeID = status.store_id;
    storeRevision = status.store_revision;
    statuses.push(status);
  }
  return statuses;
}

export type FamilySourceForgetJourneyReadback = {
  adultID: string;
  compartmentID: string;
  familyRevision: number;
  targetSource: FamilySourceStatus;
  targetItemID: string;
  targetItemVersion: number;
  targetItemDigest: string;
  siblingSource: FamilySourceStatus;
  siblingItemID: string;
  siblingItemVersion: number;
  siblingItemDigest: string;
  siblingSourceDigest: string;
  siblingCitationDigest: string;
  siblingCitationStartByte: number;
  siblingCitationEndByte: number;
  revokedGrantID: string;
  recipientAdultID: string;
};

/** Manual, owner-scoped reads after restart. No grant is minted or source deletion retried. */
export async function readFamilySourceForgetJourney(
  client: FamilySourceForgetClient,
  journey: FamilySourceForgetJourneyClient,
  owner: FamilySourceForgetOwner,
  targetSourceID: string,
  targetSourceRef: string,
  targetItemID: string,
  siblingItemID: string,
  revokedGrantID: string,
): Promise<FamilySourceForgetJourneyReadback> {
  if (!owner.overviewCurrent || !sourceReference(targetSourceID) || !sourceReference(targetSourceRef) ||
    !/^fitem_[0-9a-f]{32}$/.test(targetItemID) || !/^fitem_[0-9a-f]{32}$/.test(siblingItemID) ||
    targetItemID === siblingItemID || !/^fgrant_[0-9a-f]{32}$/.test(revokedGrantID)) {
    throw new Error("Select one exact target source and item, distinct cited sibling item, and revoked grant before the read-only check.");
  }
  const first = await journey.overview();
  if (first.adult_id !== owner.adultID || first.compartment_id !== owner.compartmentID ||
    first.revision !== owner.familyRevision) {
    throw new Error("The current synthetic adult, compartment, or family revision differs. No item read was sent.");
  }
  const targetSummary = first.items.find((item) => item.id === targetItemID && item.compartment_id === owner.compartmentID);
  const siblingSummary = first.items.find((item) => item.id === siblingItemID && item.compartment_id === owner.compartmentID);
  const matchingGrants = first.outgoing_grants.filter((entry) => entry.id === revokedGrantID);
  const grant = matchingGrants.length === 1 ? matchingGrants[0] : null;
  const grantedAt = Date.parse(grant?.granted_at ?? "");
  const expiresAt = Date.parse(grant?.expires_at ?? "");
  const revokedAt = Date.parse(grant?.revoked_at ?? "");
  if (!targetSummary || !siblingSummary || !grant || grant.state !== "revoked" ||
    grant.sharer_adult_id !== owner.adultID || grant.compartment_id !== owner.compartmentID ||
    grant.item_id !== targetItemID ||
    grant.scope !== "passport.item.read" || typeof grant.recipient_adult_id !== "string" ||
    !grant.recipient_adult_id.startsWith("adult-synth-") || grant.recipient_adult_id === owner.adultID ||
    !Number.isFinite(grantedAt) || !Number.isFinite(expiresAt) || !Number.isFinite(revokedAt) ||
    grantedAt > revokedAt || revokedAt >= expiresAt || grant.surrendered_at ||
    !Number.isSafeInteger(targetSummary.version) || targetSummary.version < 1 ||
    !/^[0-9a-f]{64}$/.test(targetSummary.content_sha256)) {
    throw new Error("The exact retained target, sibling, or revoked recipient grant is not in this adult compartment.");
  }
  const recipientHasNewGrant = (current: FamilySharingOverview) => current.outgoing_grants.some((entry) =>
    entry.item_id === targetItemID && entry.recipient_adult_id === grant.recipient_adult_id &&
    entry.scope === grant.scope && entry.state === "active");
  if (recipientHasNewGrant(first)) {
    throw new Error("The former recipient has a current grant for this target. The revoked-grant readback is not current.");
  }
  let targetReadDenied = false;
  try { await journey.item(owner.compartmentID, targetItemID); }
  catch (error) { targetReadDenied = error instanceof FamilySharingError && error.status === 503; }
  if (!targetReadDenied) {
    throw new Error("The target cited item read was not confirmed blocked while source custody is absent.");
  }
  const sibling = await journey.item(owner.compartmentID, siblingItemID);
  if (!isReviewedFamilyItemCurrent(sibling, siblingSummary) || !familyItemHasExactSourceCitation(sibling) ||
    !sourceReference(sibling.source_id) || !sourceReference(sibling.source_ref) ||
    (sibling.source_id === targetSourceID && sibling.source_ref === targetSourceRef)) {
    throw new Error("The distinct sibling item's exact current citation could not be recovered.");
  }
  const statuses = await readFamilyCitedSourceStatuses(client, owner);
  const target = statuses.filter((entry) => entry.source_id === targetSourceID && entry.source_ref === targetSourceRef);
  const siblingStatus = statuses.filter((entry) => entry.source_id === sibling.source_id && entry.source_ref === sibling.source_ref);
  if (target.length !== 1 || siblingStatus.length !== 1 || target[0].source_present || !siblingStatus[0].source_present ||
    target[0].store_id !== siblingStatus[0].store_id || target[0].store_revision !== siblingStatus[0].store_revision) {
    throw new Error("The target source absence and sibling source presence were not recovered from one exact store revision.");
  }
  const familyStateMatches = (current: FamilySharingOverview) =>
    current.adult_id === first.adult_id && current.compartment_id === first.compartment_id &&
    current.revision === first.revision && !recipientHasNewGrant(current) &&
    isReviewedFamilyItemCurrent(sibling, current.items.find((item) => item.id === siblingItemID)) &&
    current.items.some((item) => item.id === targetItemID && item.compartment_id === owner.compartmentID &&
      item.version === targetSummary.version && item.content_sha256 === targetSummary.content_sha256) &&
    current.outgoing_grants.filter((entry) => entry.id === grant.id).length === 1 &&
    current.outgoing_grants.some((entry) => entry.id === grant.id && entry.state === "revoked" &&
      entry.sharer_adult_id === grant.sharer_adult_id && entry.compartment_id === grant.compartment_id &&
      entry.item_id === targetItemID && entry.recipient_adult_id === grant.recipient_adult_id &&
      entry.scope === grant.scope && entry.invitation_id === grant.invitation_id &&
      entry.purpose === grant.purpose && entry.granted_at === grant.granted_at &&
      entry.expires_at === grant.expires_at && entry.revoked_at === grant.revoked_at &&
      !entry.surrendered_at);
  const last = await journey.overview();
  if (!familyStateMatches(last)) {
    throw new Error("The family item or revoked-grant state changed during the read-only check. Refresh and review again.");
  }
  const finalStatuses = await readFamilyCitedSourceStatuses(client, owner);
  const finalTarget = finalStatuses.filter((entry) => entry.source_id === targetSourceID && entry.source_ref === targetSourceRef);
  const finalSibling = finalStatuses.filter((entry) => entry.source_id === sibling.source_id && entry.source_ref === sibling.source_ref);
  if (finalTarget.length !== 1 || finalSibling.length !== 1 ||
    finalTarget[0].store_id !== target[0].store_id || finalTarget[0].store_revision !== target[0].store_revision ||
    finalTarget[0].source_present || finalSibling[0].store_id !== siblingStatus[0].store_id ||
    finalSibling[0].store_revision !== siblingStatus[0].store_revision || !finalSibling[0].source_present) {
    throw new Error("The source store changed during the target and sibling readback. Refresh and check both citations again.");
  }
  const finalOwner = await journey.overview();
  if (!familyStateMatches(finalOwner)) {
    throw new Error("The family item or revoked-grant state changed during the final source check. Refresh and review again.");
  }
  return {
    adultID: owner.adultID, compartmentID: owner.compartmentID, familyRevision: finalOwner.revision,
    targetSource: target[0], targetItemID, targetItemVersion: targetSummary.version,
    targetItemDigest: targetSummary.content_sha256, siblingSource: siblingStatus[0], siblingItemID,
    siblingItemVersion: sibling.version, siblingItemDigest: sibling.content_sha256,
    siblingSourceDigest: sibling.source_sha256!, siblingCitationDigest: sibling.citation_sha256!,
    siblingCitationStartByte: sibling.citation_start_byte!, siblingCitationEndByte: sibling.citation_end_byte!,
    revokedGrantID: grant.id, recipientAdultID: grant.recipient_adult_id,
  };
}

// One fresh preview must still match the reviewed source and share scope.
// The result is verified only after an independent metadata-only status read.
export async function confirmFamilySourceForget(
  client: FamilySourceForgetClient,
  reviewed: FamilySourceForgetAssessment,
  owner: FamilySourceForgetOwner,
  confirmed: boolean,
  beforeForget?: (preview: FamilySourceForgetPreview) => void,
): Promise<FamilySourceForgetConfirmation> {
  if (!confirmed || reviewed.state !== "reviewable" || !reviewed.preview || !reviewed.reviewKey ||
    reviewed.reviewKey !== previewKey(reviewed.preview) || !owner.overviewCurrent ||
    reviewed.preview.adult_id !== owner.adultID || reviewed.preview.compartment_id !== owner.compartmentID ||
    reviewed.preview.family_revision !== owner.familyRevision) {
    return { state: "blocked", assessment: reviewed, result: null, status: null, message: "Review and confirm this exact source from the current adult compartment before deleting it. No request was sent." };
  }
  const selected = reviewed.preview;
  const fresh = assessFamilySourceForget(await client.preview(selected.source_id, selected.source_ref), owner, selected.source_id, selected.source_ref);
  if (fresh.state !== "reviewable" || !fresh.preview || !fresh.reviewKey) {
    return { state: "blocked", assessment: fresh, result: null, status: null, message: "The current source preview could not be verified. No deletion request was sent." };
  }
  if (fresh.reviewKey !== reviewed.reviewKey) {
    return { state: "changed", assessment: fresh, result: null, status: null, message: "The source, linked items, or share state changed. Review the new preview and confirm again; no deletion request was sent." };
  }
  if (fresh.preview.active_grant_ids.length || fresh.preview.pending_invitation_ids.length) {
    return { state: "blocked", assessment: fresh, result: null, status: null, message: "Revoke each active grant and cancel each pending invitation in the current Family controls first. No deletion request was sent." };
  }
  beforeForget?.(fresh.preview);
  const result = parseResult(await client.forget(fresh.preview, true));
  if (!result || result.source_id !== selected.source_id || result.source_ref !== selected.source_ref ||
    result.store_revision <= selected.store_revision ||
    JSON.stringify(result.linked_item_ids_retained) !== JSON.stringify(selected.linked_item_ids)) {
    throw new Error("The source deletion response was not verified. Its outcome is unknown; no automatic retry was made.");
  }
  let status: FamilySourceStatus;
  try {
    status = await checkFamilySourceStatus(client, owner, selected.source_id, selected.source_ref, selected.store_id);
  } catch {
    throw new Error("The deletion response was received, but source absence could not be re-read. Its outcome is unverified; no retry was sent.");
  }
  if (status.store_revision < result.store_revision || status.source_present) {
    throw new Error("The source row was not verified absent on readback. Refresh its status; no deletion was retried.");
  }
  return { state: "verified", assessment: fresh, result, status, message: "The exact source row is absent from this active store. Cited family items remain retained and unreadable while custody is missing." };
}

export type FamilySourceForgetTargetSelection = {
  targetItemID: string;
  siblingItemID: string;
  revokedGrantID: string;
  review: FamilySourceForgetTargetReview | null;
};

/** The mounted panel uses this exact guard before the existing preview, POST, and status path. */
export async function confirmFamilySourceForgetWithTargetReview(
  client: FamilySourceForgetClient,
  journeyClient: FamilySourceForgetJourneyClient,
  assessment: FamilySourceForgetAssessment,
  owner: FamilySourceForgetOwner,
  confirmed: boolean,
  selection: FamilySourceForgetTargetSelection,
  beforeForget?: (preview: FamilySourceForgetPreview) => void,
): Promise<FamilySourceForgetConfirmation> {
  if (!confirmed) return confirmFamilySourceForget(client, assessment, owner, false, beforeForget);
  if (selection.targetItemID || selection.siblingItemID || selection.revokedGrantID || selection.review) {
    if (!selection.review || !familySourceForgetTargetReviewMatches(selection.review, owner, assessment) ||
      selection.review.targetItemID !== selection.targetItemID ||
      selection.review.siblingItemID !== selection.siblingItemID ||
      selection.review.revokedGrantID !== selection.revokedGrantID) {
      throw new Error("Complete the exact cited-target review for the selected IDs before source removal. No deletion was sent.");
    }
    const currentTarget = await reviewFamilySourceForgetTarget(journeyClient, owner, assessment,
      selection.targetItemID, selection.siblingItemID, selection.revokedGrantID);
    if (JSON.stringify(currentTarget) !== JSON.stringify(selection.review)) {
      throw new Error("The cited target, sibling, or revoked grant changed after review. No deletion was sent.");
    }
  }
  return confirmFamilySourceForget(client, assessment, owner, true, beforeForget);
}

export function FamilySourceForgetReviewCard({ assessment, confirmed, busy, onConfirm, onForget }: {
  assessment: FamilySourceForgetAssessment;
  confirmed: boolean;
  busy: boolean;
  onConfirm: (confirmed: boolean) => void;
  onForget: () => void;
}) {
  const preview = assessment.preview;
  if (assessment.state !== "reviewable" || !preview) return <p role="alert">{assessment.message}</p>;
  const blocked = preview.active_grant_ids.length > 0 || preview.pending_invitation_ids.length > 0;
  return <div className="family-sharing__entry">
    <p>{assessment.message}</p>
    <dl>
      <dt>Source ID</dt><dd><code>{preview.source_id}</code></dd>
      <dt>Source reference</dt><dd><code>{preview.source_ref}</code></dd>
      <dt>Source digest</dt><dd><code>{preview.source_sha256}</code></dd>
      <dt>Reviewed family revision</dt><dd>{preview.family_revision}</dd>
      <dt>Linked private items retained</dt><dd>{preview.linked_item_ids.length}</dd>
      <dt>Active grants</dt><dd>{preview.active_grant_ids.length}</dd>
      <dt>Pending invitations</dt><dd>{preview.pending_invitation_ids.length}</dd>
    </dl>
    {preview.linked_item_ids.length > 0 && <p>Linked item IDs: {preview.linked_item_ids.map((id) => <code key={id}>{id} </code>)}</p>}
    {preview.active_grant_ids.length > 0 && <p>Revoke these exact grants in <a href="#family-sharing-grants-outgoing">My active shares</a>: {preview.active_grant_ids.map((id) => <code key={id}>{id} </code>)}</p>}
    {preview.pending_invitation_ids.length > 0 && <p>Cancel these exact invitations in <a href="#family-sharing-invitations-outgoing">Pending invitations I sent</a>: {preview.pending_invitation_ids.map((id) => <code key={id}>{id} </code>)}</p>}
    <p>Only the separate source row will be removed from this active store. Family item bodies and citation quotes remain in the protected snapshot, but cited reads will be blocked while source custody is absent. Previously received copies and backups are outside this readback. Secure erasure is not claimed.</p>
    <label className="family-sharing__check"><input type="checkbox" checked={confirmed} onChange={(event) => onConfirm(event.target.checked)} disabled={busy || blocked} /> <span>I reviewed this exact source reference, retained item IDs, and ended shares; remove its active-store source row.</span></label>
    <button type="button" className="is-danger" onClick={onForget} disabled={busy || blocked || !confirmed}>Forget exact synthetic source row</button>
  </div>;
}

export function FamilySourceForgetReadback({ outcome, current = true }: { outcome: FamilySourceForgetConfirmation; current?: boolean }) {
  const selected = outcome.assessment.preview;
  const result = outcome.result;
  const status = outcome.status;
  if (outcome.state !== "verified" || !selected || !result || !status) return null;
  if (result.source_id !== selected.source_id || result.source_ref !== selected.source_ref ||
    status.source_id !== selected.source_id || status.source_ref !== selected.source_ref ||
    status.adult_id !== selected.adult_id || status.compartment_id !== selected.compartment_id ||
    status.store_id !== selected.store_id || status.source_present ||
    status.store_revision < result.store_revision ||
    JSON.stringify(result.linked_item_ids_retained) !== JSON.stringify(selected.linked_item_ids)) {
    return <p role="alert">The exact source removal readback no longer matches this review. Refresh its status before relying on it.</p>;
  }
  return <section className="family-sharing__entry" aria-label="Exact synthetic source removal readback" role="status">
    <strong>{current ? "Selected source row absent from this active store" : "Last checked selected source row absent from this active store"}</strong>
    {!current && <p>The family overview changed after this check. Re-read the exact source and sibling status before treating the absence as current.</p>}
    <p>Source <code>{selected.source_id}</code> · reference <code>{selected.source_ref}</code> · store revision {status.store_revision}</p>
    <p>Linked family items retained: {result.linked_item_ids_retained.length}. {current ? "Their cited reads are blocked while this source custody is absent." : "Their cited reads were blocked at the recorded absence check; refresh status before relying on a current denial."}</p>
    {result.linked_item_ids_retained.length > 0 && <p>Retained item IDs: {result.linked_item_ids_retained.map((id) => <code key={id}>{id} </code>)}</p>}
    <p>This exact-source readback does not verify sibling sources, recipient-held copies, or backups. Secure erasure is not claimed.</p>
  </section>;
}

export function familySourceForgetReadbackIsCurrent(
  outcome: FamilySourceForgetConfirmation, owner: FamilySourceForgetOwner, observed: FamilySourceStatus | null,
): boolean {
  const selected = outcome.assessment.preview;
  const result = outcome.result;
  const checked = outcome.status;
  if (!owner.overviewCurrent || outcome.state !== "verified" || !selected || !result || !checked ||
    selected.adult_id !== owner.adultID || selected.compartment_id !== owner.compartmentID ||
    checked.store_id !== selected.store_id) return false;
  if (observed) {
    return observed.adult_id === owner.adultID && observed.compartment_id === owner.compartmentID &&
      observed.source_id === result.source_id && observed.source_ref === result.source_ref &&
      observed.store_id === checked.store_id && !observed.source_present &&
      observed.store_revision >= result.store_revision;
  }
  return selected.family_revision === owner.familyRevision;
}

export function FamilySourceForgetJourneyCard({ readback, owner }: {
  readback: FamilySourceForgetJourneyReadback; owner: FamilySourceForgetOwner;
}) {
  if (!owner.overviewCurrent || readback.adultID !== owner.adultID ||
    readback.compartmentID !== owner.compartmentID || readback.familyRevision !== owner.familyRevision) {
    return <p role="alert">The exact source, sibling, and revoked-grant readback is stale for this adult. Run the read-only check again.</p>;
  }
  return <section className="family-sharing__entry" role="status" aria-label="Exact source, sibling citation, and revoked grant after restart">
    <strong>Selected source absent; cited sibling recovered</strong>
    <p>Source <code>{readback.targetSource.source_id}</code> and reference <code>{readback.targetSource.source_ref}</code> are absent from the active store at revision {readback.targetSource.store_revision}.</p>
    <p>Target family item <code>{readback.targetItemID}</code> v{readback.targetItemVersion} remains in owner metadata with digest <code>{readback.targetItemDigest}</code>. Its cited owner read returned 503 while source custody was absent. This source-forget action did not delete the item body or citation metadata from the protected snapshot.</p>
    <p>Sibling item <code>{readback.siblingItemID}</code> v{readback.siblingItemVersion} remains readable under this owner, digest <code>{readback.siblingItemDigest}</code>. Its distinct source <code>{readback.siblingSource.source_id}</code> and reference <code>{readback.siblingSource.source_ref}</code> are present at the same store revision; source digest <code>{readback.siblingSourceDigest}</code>, citation bytes {readback.siblingCitationStartByte} to {readback.siblingCitationEndByte}, citation digest <code>{readback.siblingCitationDigest}</code>.</p>
    <p>Grant <code>{readback.revokedGrantID}</code> to synthetic adult <code>{readback.recipientAdultID}</code> is revoked in the owner overview. A fresh recipient read must be checked in that recipient's separate session; this owner readback does not impersonate them.</p>
    <p>Prior recipient-held copies and backups are outside this check. Secure erasure is not claimed.</p>
  </section>;
}

export function FamilySourceForgetRecoveryCard({ intent, status, busy, reconciled = false, onCheck, onDiscard }: {
  intent: FamilySourceForgetRecoveryIntent;
  status: FamilySourceStatus | null;
  busy: boolean;
  reconciled?: boolean;
  onCheck: () => void;
  onDiscard: () => void;
}) {
  const exactStatus = status && status.adult_id === intent.adult_id &&
    status.compartment_id === intent.compartment_id && status.source_id === intent.source_id &&
    status.source_ref === intent.source_ref && status.store_id === intent.store_id &&
    status.scope === "active_store_only";
  return <section className="family-sharing__entry" aria-label="Saved exact source status check">
    <strong>Recover an exact source status check from this tab</strong>
    <p>A prior deletion response may have been lost. Source <code>{intent.source_id}</code> · reference <code>{intent.source_ref}</code> · store <code>{intent.store_id}</code>.</p>
    {intent.schema_version === 2 && <p>Saved guided review: target <code>{intent.target_item_id}</code>, cited sibling <code>{intent.sibling_item_id}</code>, revoked grant <code>{intent.revoked_grant_id}</code>. Entered IDs must match before reconciliation reads.</p>}
    <p role="status">{intent.schema_version === 1
      ? "This older tab check saved only the source identity. Its status can be read, but target, sibling, and grant attribution remains UNKNOWN. No repeat deletion is enabled."
      : reconciled
      ? "Current exact source absence, distinct cited sibling, and revoked grant were verified by fresh reads. Which request caused the absence remains unknown; no repeat deletion is enabled."
      : "The prior request outcome remains UNKNOWN until this exact source, a distinct cited sibling, and the revoked grant are checked from current owner state. Source status alone is not enough. No repeat deletion is enabled."}</p>
    <button type="button" onClick={onCheck} disabled={busy}>Check saved exact source status</button>
    <button type="button" onClick={onDiscard} disabled={busy || !(reconciled || (intent.schema_version === 1 && exactStatus))}>Discard saved tab check</button>
    {status && !exactStatus && <p role="alert">The status does not match this saved adult, compartment, source, and store. No deletion result is verified.</p>}
    {exactStatus && <p role="status">Read-only status: this exact source row is {status.source_present ? "present" : "absent"} in the active store at revision {status.store_revision}. This does not establish which request caused the state. Retained item wording, recipient copies, and backups are not removed by this check; secure erasure is not claimed.</p>}
  </section>;
}

export function FamilyCitedSourceStatusList({ statuses, onSelect, disabled = false }: {
  statuses: FamilySourceStatus[];
  onSelect?: (status: FamilySourceStatus) => void;
  disabled?: boolean;
}) {
  return <section className="family-sharing__entry" aria-label="Protected cited-source status after restart">
    <strong>Retained cited-source references for this adult</strong>
    <p>These references came from protected family items. Each row shows active-store state at the last read and its store revision; recheck before relying on it. This is not a deletion receipt or proof of what caused it. No source bytes, item wording, or citation quote is shown.</p>
    {statuses.length === 0 && <p>No retained cited-source references were found in this adult compartment.</p>}
    {statuses.map((status) => <div key={JSON.stringify([status.source_id, status.source_ref])}>
      <p>Source <code>{status.source_id}</code> · reference <code>{status.source_ref}</code>: <strong>{status.source_present ? "present" : "absent"}</strong> in this active store at revision {status.store_revision}.</p>
      {onSelect && <button type="button" disabled={disabled} onClick={() => onSelect(status)}>Use exact source {status.source_ref} for check</button>}
    </div>)}
    <p>Recipient-held copies and backups are outside this status. Secure erasure is not claimed.</p>
  </section>;
}

export function FamilySourceForgetPanel({ owner, suggestedSource, onForgot, client = createFamilySourceForgetClient(), journeyClient = createFamilySourceForgetJourneyClient(), recoveryStorage = browserSessionStorage() }: {
  owner: FamilySourceForgetOwner;
  suggestedSource?: { sourceID: string; sourceRef: string } | null;
  onForgot: (result: FamilySourceForgetResult) => boolean | void | Promise<boolean | void>;
  client?: FamilySourceForgetClient;
  journeyClient?: FamilySourceForgetJourneyClient;
  recoveryStorage?: FamilySourceForgetRecoveryStorage | null;
}) {
  const scopeKey = JSON.stringify([owner.adultID, owner.compartmentID]);
  const [stateScopeKey, setStateScopeKey] = useState(scopeKey);
  const [stateOverviewSnapshot, setStateOverviewSnapshot] = useState(owner.overviewSnapshot);
  const [sourceID, setSourceID] = useState("");
  const [sourceRef, setSourceRef] = useState("");
  const [assessment, setAssessment] = useState<FamilySourceForgetAssessment | null>(null);
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [verified, setVerified] = useState<FamilySourceForgetConfirmation | null>(null);
  const [observedStatus, setObservedStatus] = useState<FamilySourceStatus | null>(null);
  const [observedStatusKey, setObservedStatusKey] = useState("");
  const [recoveryIntent, setRecoveryIntent] = useState<FamilySourceForgetRecoveryIntent | null>(null);
  const [recoveredStatus, setRecoveredStatus] = useState<FamilySourceStatus | null>(null);
  const [recoveredStatusFamilyRevision, setRecoveredStatusFamilyRevision] = useState<number | null>(null);
  const [recoveryError, setRecoveryError] = useState("");
  const [citedStatuses, setCitedStatuses] = useState<FamilySourceStatus[] | null>(null);
  const [citedMessage, setCitedMessage] = useState("");
  const [citedStatusKey, setCitedStatusKey] = useState("");
  const [targetItemID, setTargetItemID] = useState("");
  const [siblingItemID, setSiblingItemID] = useState("");
  const [revokedGrantID, setRevokedGrantID] = useState("");
  const [journeyReadback, setJourneyReadback] = useState<FamilySourceForgetJourneyReadback | null>(null);
  const [journeyMessage, setJourneyMessage] = useState("");
  const [targetReview, setTargetReview] = useState<FamilySourceForgetTargetReview | null>(null);
  const [targetReviewMessage, setTargetReviewMessage] = useState("");
  const [recoveryReconciled, setRecoveryReconciled] = useState(false);
  // A fresh parent GET can replace an item or revoked grant without changing
  // the reported revision. Its prior source/citation readback needs a new GET.
  const overviewGeneration = useRef({ snapshot: owner.overviewSnapshot, value: 0 });
  if (overviewGeneration.current.snapshot !== owner.overviewSnapshot) {
    overviewGeneration.current = { snapshot: owner.overviewSnapshot, value: overviewGeneration.current.value + 1 };
  }
  const statusKey = JSON.stringify([owner.adultID, owner.compartmentID, owner.familyRevision, overviewGeneration.current.value]);
  const ownerViewKey = JSON.stringify([statusKey, owner.overviewCurrent]);
  const latestOwnerView = useRef({ key: ownerViewKey, generation: 0 });
  if (latestOwnerView.current.key !== ownerViewKey) {
    latestOwnerView.current = { key: ownerViewKey, generation: latestOwnerView.current.generation + 1 };
  }
  const previewScopeKey = JSON.stringify([statusKey, owner.overviewCurrent, sourceID, sourceRef]);
  const latestPreviewScopeKey = useRef(previewScopeKey);
  latestPreviewScopeKey.current = previewScopeKey;
  const journeyScopeKey = JSON.stringify([previewScopeKey, targetItemID, siblingItemID, revokedGrantID]);
  const latestJourneyScopeKey = useRef(journeyScopeKey);
  latestJourneyScopeKey.current = journeyScopeKey;
  const currentAssessment = assessment?.preview?.adult_id === owner.adultID &&
    assessment.preview.compartment_id === owner.compartmentID &&
    assessment.preview.family_revision === owner.familyRevision &&
    assessment.preview.source_id === sourceID && assessment.preview.source_ref === sourceRef &&
    owner.overviewCurrent ? assessment : null;
  const scopedVerified = owner.overviewCurrent &&
    verified?.assessment.preview?.adult_id === owner.adultID &&
    verified.assessment.preview.compartment_id === owner.compartmentID &&
    verified.assessment.preview.family_revision === owner.familyRevision &&
    verified.assessment.preview.source_id === sourceID &&
    verified.assessment.preview.source_ref === sourceRef &&
    verified.result?.source_id === sourceID && verified.result.source_ref === sourceRef ? verified : null;
  const currentCitedStatuses = owner.overviewCurrent && citedStatusKey === statusKey ? citedStatuses : null;
  const suggestedStatus = suggestedSource && currentCitedStatuses?.find((status) =>
    status.adult_id === owner.adultID && status.compartment_id === owner.compartmentID &&
    status.source_id === suggestedSource.sourceID && status.source_ref === suggestedSource.sourceRef) || null;
  const suggestedStatusKey = suggestedStatus ? JSON.stringify([statusKey, suggestedStatus.source_id,
    suggestedStatus.source_ref, suggestedStatus.store_id, suggestedStatus.store_revision]) : "";
  const latestSuggestedStatusKey = useRef(suggestedStatusKey);
  latestSuggestedStatusKey.current = suggestedStatusKey;
  const currentObservedStatus = owner.overviewCurrent && observedStatusKey === statusKey ? observedStatus : null;
  const recoveryUnresolved = recoveryIntent !== null || recoveryError !== "";
  const currentJourneyReadback = journeyReadback && owner.overviewCurrent &&
    journeyReadback.adultID === owner.adultID && journeyReadback.compartmentID === owner.compartmentID &&
    journeyReadback.familyRevision === owner.familyRevision &&
    journeyReadback.targetItemID === targetItemID && journeyReadback.siblingItemID === siblingItemID &&
    journeyReadback.revokedGrantID === revokedGrantID &&
    (recoveryReconciled && recoveryIntent?.schema_version === 2
      ? journeyReadback.targetSource.source_id === recoveryIntent.source_id &&
        journeyReadback.targetSource.source_ref === recoveryIntent.source_ref &&
        journeyReadback.targetSource.store_id === recoveryIntent.store_id
      : journeyReadback.targetSource.source_id === sourceID &&
        journeyReadback.targetSource.source_ref === sourceRef) ? journeyReadback : null;
  const currentTargetReview = targetReview && currentAssessment &&
    familySourceForgetTargetReviewMatches(targetReview, owner, currentAssessment) &&
    targetReview.targetItemID === targetItemID && targetReview.siblingItemID === siblingItemID &&
    targetReview.revokedGrantID === revokedGrantID ? targetReview : null;
  const recoveryVerified = Boolean(recoveryReconciled && currentJourneyReadback && recoveryIntent?.schema_version === 2 &&
    currentJourneyReadback.targetItemID === recoveryIntent.target_item_id &&
    currentJourneyReadback.siblingItemID === recoveryIntent.sibling_item_id &&
    currentJourneyReadback.revokedGrantID === recoveryIntent.revoked_grant_id);
  const legacyStatusReviewed = Boolean(owner.overviewCurrent && recoveryIntent?.schema_version === 1 &&
    recoveredStatusFamilyRevision === owner.familyRevision && recoveredStatus &&
    recoveredStatus.adult_id === owner.adultID && recoveredStatus.compartment_id === owner.compartmentID &&
    recoveredStatus.source_id === recoveryIntent.source_id && recoveredStatus.source_ref === recoveryIntent.source_ref &&
    recoveredStatus.store_id === recoveryIntent.store_id && recoveredStatus.scope === "active_store_only");

  useEffect(() => {
    setSourceID(""); setSourceRef(""); setTargetItemID(""); setSiblingItemID(""); setRevokedGrantID("");
    setAssessment(null); setConfirmed(false); setVerified(null); setObservedStatus(null); setObservedStatusKey(""); setMessage("");
    setRecoveryIntent(null); setRecoveredStatus(null); setRecoveredStatusFamilyRevision(null); setRecoveryError(""); setRecoveryReconciled(false);
    setCitedStatuses(null); setCitedMessage(""); setCitedStatusKey("");
    setJourneyReadback(null); setJourneyMessage(""); setTargetReview(null); setTargetReviewMessage("");
    try {
      const saved = readFamilySourceForgetRecoveryIntent(recoveryStorage, owner);
      setRecoveryIntent(saved);
      if (saved?.schema_version === 2) {
        setTargetItemID(saved.target_item_id); setSiblingItemID(saved.sibling_item_id);
        setRevokedGrantID(saved.revoked_grant_id);
      }
    } catch (error) {
      setRecoveryError(error instanceof Error ? error.message : "The saved tab check could not be verified.");
    }
    setStateScopeKey(scopeKey);
  }, [owner.adultID, owner.compartmentID, recoveryStorage]);

  useEffect(() => {
    setAssessment(null); setConfirmed(false); setVerified(null); setObservedStatus(null); setObservedStatusKey(""); setRecoveredStatus(null);
    setRecoveredStatusFamilyRevision(null); setMessage("");
    setCitedStatuses(null); setCitedMessage(""); setCitedStatusKey("");
    setJourneyReadback(null); setJourneyMessage(""); setTargetReview(null); setTargetReviewMessage("");
    setRecoveryReconciled(false);
    setStateOverviewSnapshot(owner.overviewSnapshot);
  }, [owner.familyRevision, owner.overviewCurrent, owner.overviewSnapshot]);

  async function readRecoveredStatus() {
    const generation = latestOwnerView.current.generation;
    setBusy(true); setRecoveredStatus(null); setRecoveredStatusFamilyRevision(null);
    setMessage(""); setJourneyReadback(null); setRecoveryReconciled(false);
    try {
      const current = await checkSavedFamilySourceStatus(client, recoveryStorage, owner);
      if (generation !== latestOwnerView.current.generation || latestPreviewScopeKey.current !== previewScopeKey) return;
      setRecoveredStatus(current);
      setRecoveredStatusFamilyRevision(owner.familyRevision);
    } catch (error) {
      if (generation === latestOwnerView.current.generation && latestPreviewScopeKey.current === previewScopeKey)
        setMessage(error instanceof Error ? error.message : "The saved exact source status could not be verified.");
    } finally {
      setBusy(false);
    }
  }

  async function reconcileSavedJourney() {
    const generation = latestOwnerView.current.generation;
    setBusy(true); setRecoveredStatus(null); setRecoveredStatusFamilyRevision(null);
    setJourneyReadback(null); setJourneyMessage(""); setRecoveryReconciled(false);
    try {
      const readback = await reconcileSavedFamilySourceForgetJourney(client, journeyClient, recoveryStorage,
        owner, targetItemID, siblingItemID, revokedGrantID);
      if (generation !== latestOwnerView.current.generation || latestJourneyScopeKey.current !== journeyScopeKey) return;
      setRecoveredStatus(readback.targetSource);
      setRecoveredStatusFamilyRevision(owner.familyRevision);
      setJourneyReadback(readback);
      setRecoveryReconciled(true);
      setJourneyMessage("Fresh owner and sibling reads show this exact source absent and the independent citation present. The lost request itself is not attributed or retried.");
    } catch (error) {
      if (generation === latestOwnerView.current.generation && latestJourneyScopeKey.current === journeyScopeKey)
        setJourneyMessage(`Outcome remains UNKNOWN. ${error instanceof Error ? error.message : "The exact readback is unavailable."} No new deletion request was sent.`);
    } finally {
      setBusy(false);
    }
  }

  function discardSavedCheck() {
    if (recoveryIntent && !recoveryVerified && !legacyStatusReviewed) {
      setMessage("Keep the saved uncertain source reference until exact source, sibling, and grant readback succeeds. No deletion request was sent.");
      return;
    }
    try {
      if (!recoveryStorage) throw new Error("Tab storage unavailable");
      recoveryStorage.removeItem(recoveryKey);
      setRecoveryIntent(null); setRecoveredStatus(null); setRecoveredStatusFamilyRevision(null);
      setRecoveryError(""); setRecoveryReconciled(false);
      setAssessment(null); setConfirmed(false); setTargetReview(null);
      setJourneyReadback(null); setJourneyMessage("");
      setMessage(legacyStatusReviewed
        ? "The older source-only tab check was discarded after a fresh status read. Its prior deletion outcome and item/grant attribution remain UNKNOWN. No source was deleted or restored by this action."
        : "The tab-only status reference was discarded. This did not delete or restore a source.");
    } catch {
      setMessage("The saved tab check could not be discarded. No source deletion was sent.");
    }
  }

  async function loadCitedStatuses() {
    const generation = latestOwnerView.current.generation;
    setBusy(true); setCitedStatuses(null); setCitedMessage(""); setCitedStatusKey(""); setJourneyReadback(null);
    try {
      const statuses = await readFamilyCitedSourceStatuses(client, owner);
      if (generation !== latestOwnerView.current.generation) {
        setCitedStatusKey(statusKey); // Only show the generic stale-read notice, never the old references.
        return;
      }
      setCitedStatuses(statuses);
      setCitedStatusKey(statusKey);
    } catch (error) {
      if (generation !== latestOwnerView.current.generation) {
        setCitedStatusKey(statusKey);
        return;
      }
      setCitedMessage(error instanceof Error ? error.message : "Protected cited-source status could not be verified.");
      setCitedStatusKey(statusKey);
    } finally {
      setBusy(false);
    }
  }

  async function checkJourney() {
    setBusy(true); setJourneyReadback(null); setJourneyMessage("");
    try {
      const readback = await readFamilySourceForgetJourney(client, journeyClient, owner,
        sourceID, sourceRef, targetItemID, siblingItemID, revokedGrantID);
      if (latestJourneyScopeKey.current === journeyScopeKey) setJourneyReadback(readback);
    } catch (error) {
      if (latestJourneyScopeKey.current === journeyScopeKey)
        setJourneyMessage(error instanceof Error ? error.message : "The exact source and sibling readback could not be verified.");
    } finally {
      setBusy(false);
    }
  }

  async function reviewTarget() {
    if (latestPreviewScopeKey.current !== previewScopeKey) return;
    setBusy(true); setTargetReview(null); setTargetReviewMessage("");
    try {
      if (!currentAssessment) throw new Error("Preview the exact source before reviewing its cited target.");
      const reviewed = await reviewFamilySourceForgetTarget(journeyClient, owner, currentAssessment,
        targetItemID, siblingItemID, revokedGrantID);
      if (latestJourneyScopeKey.current === journeyScopeKey) setTargetReview(reviewed);
    } catch (error) {
      if (latestJourneyScopeKey.current === journeyScopeKey)
        setTargetReviewMessage(error instanceof Error ? error.message : "The exact cited target could not be reviewed.");
    } finally {
      setBusy(false);
    }
  }

  function selectSuggestedSource() {
    if (!suggestedStatus || !suggestedStatusKey || latestSuggestedStatusKey.current !== suggestedStatusKey) return;
    selectCitedSource(suggestedStatus);
  }

  function selectCitedSource(status: FamilySourceStatus) {
    if (!owner.overviewCurrent || status.adult_id !== owner.adultID || status.compartment_id !== owner.compartmentID ||
      citedStatusKey !== statusKey || !currentCitedStatuses?.some((entry) => entry.source_id === status.source_id && entry.source_ref === status.source_ref &&
        entry.store_id === status.store_id && entry.store_revision === status.store_revision)) return;
    setSourceID(status.source_id);
    setSourceRef(status.source_ref);
    setAssessment(null); setConfirmed(false); setVerified(null); setObservedStatus(null);
    setJourneyReadback(null); setJourneyMessage(""); setTargetReview(null); setTargetReviewMessage("");
    setMessage("Selected this exact protected source reference for a fresh read-only check. The listed status alone is not a deletion receipt.");
  }

  async function review() {
    if (latestPreviewScopeKey.current !== previewScopeKey) return;
    if (recoveryUnresolved) {
      setMessage("Resolve or discard the saved uncertain source check before preparing another deletion. No request was sent.");
      return;
    }
    setBusy(true); setAssessment(null); setConfirmed(false); setVerified(null); setObservedStatus(null); setMessage(""); setJourneyReadback(null); setTargetReview(null); setTargetReviewMessage("");
    try {
      const reviewed = assessFamilySourceForget(await client.preview(sourceID, sourceRef), owner, sourceID, sourceRef);
      if (latestPreviewScopeKey.current !== previewScopeKey) return;
      setAssessment(reviewed);
      setMessage(reviewed.message);
    } catch (error) {
      if (latestPreviewScopeKey.current === previewScopeKey)
        setMessage(error instanceof Error ? error.message : "The exact source preview is unavailable. No deletion was sent.");
    } finally {
      setBusy(false);
    }
  }

  async function readStatus() {
    if (latestPreviewScopeKey.current !== previewScopeKey) return;
    setBusy(true); setObservedStatus(null); setMessage(""); setJourneyReadback(null);
    try {
      const status = await checkFamilySourceStatus(client, owner, sourceID, sourceRef, currentAssessment?.preview?.store_id);
      if (latestPreviewScopeKey.current !== previewScopeKey) return;
      setObservedStatus(status);
      setObservedStatusKey(statusKey);
      setMessage(status.source_present
        ? "The exact source row is present in this active store. No deletion result is inferred from this read."
        : "The exact source row is absent from this active store. This read does not establish which request removed it, erase retained item wording, or remove prior copies or backups.");
    } catch (error) {
      if (latestPreviewScopeKey.current === previewScopeKey)
        setMessage(error instanceof Error ? error.message : "The exact source status could not be verified.");
    } finally {
      setBusy(false);
    }
  }

  async function forget() {
    if (latestPreviewScopeKey.current !== previewScopeKey || !currentAssessment || busy || recoveryUnresolved) return;
    setBusy(true); setMessage(""); setJourneyReadback(null);
    setCitedStatuses(null); setCitedStatusKey(""); setObservedStatus(null); setObservedStatusKey("");
    try {
      const outcome = await confirmFamilySourceForgetWithTargetReview(client, journeyClient, currentAssessment, owner,
        confirmed, { targetItemID, siblingItemID, revokedGrantID, review: targetReview }, (fresh) => {
        const scope = targetReview ? { targetItemID, siblingItemID, revokedGrantID } : undefined;
        setRecoveryIntent(rememberFamilySourceForgetRecoveryIntent(recoveryStorage, owner, fresh, scope));
        setRecoveredStatus(null);
        setRecoveredStatusFamilyRevision(null);
      });
      // A request may have reached the service while the visible adult changed.
      // Its redacted tab reference remains recoverable under the original scope;
      // do not hand the old result or source ID to the new adult's parent panel.
      if (latestPreviewScopeKey.current !== previewScopeKey) return;
      setAssessment(outcome.assessment);
      setConfirmed(false);
      setMessage(outcome.message);
      if (outcome.state === "verified" && outcome.result) {
        setVerified(outcome);
        let freshOwnerOverview = false;
        try {
          freshOwnerOverview = await onForgot(outcome.result) === true;
        } catch {
          // Source absence was already verified; keep the redacted recovery
          // reference when the parent cannot recheck this exact owner.
        }
        if (freshOwnerOverview) {
          try {
            const saved = readFamilySourceForgetRecoveryIntent(recoveryStorage, owner);
            if (saved && saved.source_id === outcome.result.source_id && saved.source_ref === outcome.result.source_ref &&
              saved.store_id === outcome.assessment.preview?.store_id) {
              recoveryStorage?.removeItem(recoveryKey);
              setRecoveryIntent(null);
            }
          } catch {
            // Keep the tab-only reference available when clearing it fails.
          }
        } else {
          setMessage("The exact source row was verified absent, but this adult's Family overview could not be rechecked. The redacted tab reference remains for GET-only source, sibling, and revoked-grant recovery after refresh. No deletion was retried.");
        }
      }
    } catch (error) {
      if (latestPreviewScopeKey.current === previewScopeKey) {
        setConfirmed(false);
        setMessage(error instanceof Error ? error.message : "Source deletion status is unknown. No automatic retry was made.");
      }
    } finally {
      setBusy(false);
    }
  }

  function cancelReview() {
    setAssessment(null); setConfirmed(false); setTargetReview(null); setVerified(null);
    setTargetReviewMessage(""); setMessage("Cancelling this review sends no deletion request. Any earlier uncertain request remains unresolved with its saved read-only check.");
  }

  if (stateScopeKey !== scopeKey) return <p role="status">Checking the current synthetic adult compartment before showing source references...</p>;
  if (stateOverviewSnapshot !== owner.overviewSnapshot) return <p role="status">Checking the fresh Family overview before showing source and citation readback...</p>;
  if (!owner.overviewCurrent) return <p role="status">The current synthetic adult compartment could not be verified. Source references and prior readback are hidden until a fresh Family overview succeeds. A saved tab check remains available for read-only recovery; this locked view sends no source deletion.</p>;

  return <details className="family-sharing__list" aria-label="Synthetic family source custody controls">
    <summary>F14 | Review exact synthetic source removal{recoveryIntent && recoveryIntent.adult_id === owner.adultID &&
      recoveryIntent.compartment_id === owner.compartmentID ? " · Saved status check available" : recoveryError ? " · Saved check needs attention" : ""}</summary>
    <p>Use an exact synthetic source ID and reference already saved by BHG. This panel does not import a source. Removal is separate from grant revocation, invitation cancellation, item retention, and recipient copy acknowledgement.</p>
    <button type="button" onClick={() => void loadCitedStatuses()} disabled={busy || !owner.overviewCurrent}>Read protected cited-source status after restart</button>
    {citedStatusKey && citedStatusKey !== statusKey && <p role="status">The family overview changed after the last cited-source read. Read current protected status again before selecting a source.</p>}
    {citedStatusKey === statusKey && citedMessage && <p role="alert">{citedMessage}</p>}
    {currentCitedStatuses && currentCitedStatuses.every((status) => status.adult_id === owner.adultID && status.compartment_id === owner.compartmentID) &&
      <FamilyCitedSourceStatusList statuses={currentCitedStatuses} onSelect={selectCitedSource} disabled={busy || !owner.overviewCurrent} />}
    {suggestedSource?.sourceID && <>
      {!suggestedStatus && <p>Read this adult compartment's protected cited-source status before using the suggested reference. A prior item review alone does not establish current source scope.</p>}
      <button type="button" onClick={selectSuggestedSource} disabled={busy || !suggestedStatus}>Use source reference from the reviewed cited item</button>
    </>}
    <label>Source ID<input value={sourceID} onChange={(event) => { setSourceID(event.target.value); setAssessment(null); setConfirmed(false); setVerified(null); setObservedStatus(null); setMessage(""); setJourneyReadback(null); setJourneyMessage(""); setTargetReview(null); }} maxLength={128} disabled={busy} placeholder="synth-..." /></label>
    <label>Source reference<input value={sourceRef} onChange={(event) => { setSourceRef(event.target.value); setAssessment(null); setConfirmed(false); setVerified(null); setObservedStatus(null); setMessage(""); setJourneyReadback(null); setJourneyMessage(""); setTargetReview(null); }} maxLength={128} disabled={busy} placeholder="synth-..." /></label>
    <button type="button" onClick={() => void review()} disabled={busy || recoveryUnresolved || !owner.overviewCurrent || !sourceReference(sourceID) || !sourceReference(sourceRef)}>Preview exact source and share state</button>
    <button type="button" onClick={() => void readStatus()} disabled={busy || !owner.overviewCurrent || !sourceReference(sourceID) || !sourceReference(sourceRef)}>Check exact source status</button>
    <section className="family-sharing__entry" aria-label="Exact cited target and sibling review">
      <h3>Review one cited target before source removal</h3>
      <p>Use the exact item and revoked grant IDs from this adult's Family controls. This guided review is available when the source preview links only the selected target. If you enter these IDs, complete the review before confirming removal. A distinct sibling citation stays outside the source removal.</p>
      <label>Target item ID<input value={targetItemID} onChange={(event) => { setTargetItemID(event.target.value); setJourneyReadback(null); setJourneyMessage(""); setTargetReview(null); setTargetReviewMessage(""); }} placeholder="fitem_..." maxLength={64} disabled={busy} /></label>
      <label>Surviving cited sibling item ID<input value={siblingItemID} onChange={(event) => { setSiblingItemID(event.target.value); setJourneyReadback(null); setJourneyMessage(""); setTargetReview(null); setTargetReviewMessage(""); }} placeholder="fitem_..." maxLength={64} disabled={busy} /></label>
      <label>Revoked recipient grant ID<input value={revokedGrantID} onChange={(event) => { setRevokedGrantID(event.target.value); setJourneyReadback(null); setJourneyMessage(""); setTargetReview(null); setTargetReviewMessage(""); }} placeholder="fgrant_..." maxLength={64} disabled={busy} /></label>
      <button type="button" onClick={() => void reviewTarget()} disabled={busy || !currentAssessment || currentAssessment.state !== "reviewable" ||
        !/^fitem_[0-9a-f]{32}$/.test(targetItemID) || !/^fitem_[0-9a-f]{32}$/.test(siblingItemID) ||
        targetItemID === siblingItemID || !/^fgrant_[0-9a-f]{32}$/.test(revokedGrantID)}>Review exact cited target before source removal</button>
      {targetReviewMessage && <p role="alert">{targetReviewMessage}</p>}
      {currentTargetReview && currentAssessment && <FamilySourceForgetTargetReviewCard review={currentTargetReview} owner={owner} assessment={currentAssessment} />}
    </section>
    {currentAssessment && <FamilySourceForgetReviewCard assessment={currentAssessment} confirmed={confirmed} busy={busy || recoveryUnresolved} onConfirm={setConfirmed} onForget={() => void forget()} />}
    {currentAssessment && <button type="button" onClick={cancelReview} disabled={busy}>Cancel source removal review</button>}
    {message && (!assessment?.preview || currentAssessment) && (!verified || scopedVerified) &&
      (!observedStatus || observedStatusKey === statusKey) && <p role={scopedVerified ? "status" : "alert"}>{message}</p>}
    {currentObservedStatus && <p role="status">Read-only status: exact source row {currentObservedStatus.source_present ? "present" : "absent"} in this active store at revision {currentObservedStatus.store_revision}. No request attribution or erasure is claimed.</p>}
    {scopedVerified && <FamilySourceForgetReadback outcome={scopedVerified}
      current={familySourceForgetReadbackIsCurrent(scopedVerified, owner, currentObservedStatus)} />}
    <section className="family-sharing__entry" aria-label="Fresh-session exact source and sibling check">
      <h3>Read-only source, sibling, and grant check after restart</h3>
      <p>Use the selected target, sibling, and revoked grant IDs above. This reads the current owner scope, cited item, and source status without repeating deletion. The target item remains stored; missing source custody blocks its cited read.</p>
      <button type="button" onClick={() => void checkJourney()} disabled={busy || recoveryUnresolved || !owner.overviewCurrent ||
        !sourceReference(sourceID) || !sourceReference(sourceRef) || !/^fitem_[0-9a-f]{32}$/.test(targetItemID) ||
        !/^fitem_[0-9a-f]{32}$/.test(siblingItemID) || targetItemID === siblingItemID ||
        !/^fgrant_[0-9a-f]{32}$/.test(revokedGrantID)}>Read exact active-store state</button>
      {journeyMessage && <p role="alert">{journeyMessage}</p>}
      {currentJourneyReadback && <FamilySourceForgetJourneyCard readback={currentJourneyReadback} owner={owner} />}
    </section>
    {recoveryIntent && recoveryIntent.adult_id === owner.adultID && recoveryIntent.compartment_id === owner.compartmentID &&
      <>
        <FamilySourceForgetRecoveryCard intent={recoveryIntent}
          status={recoveredStatusFamilyRevision === owner.familyRevision ? recoveredStatus : null}
          busy={busy || !owner.overviewCurrent} reconciled={recoveryVerified} onCheck={() => void readRecoveredStatus()} onDiscard={discardSavedCheck} />
        <button type="button" onClick={() => void reconcileSavedJourney()} disabled={busy || !owner.overviewCurrent ||
          recoveryIntent.schema_version !== 2 || targetItemID !== recoveryIntent.target_item_id ||
          siblingItemID !== recoveryIntent.sibling_item_id || revokedGrantID !== recoveryIntent.revoked_grant_id ||
          !/^fitem_[0-9a-f]{32}$/.test(targetItemID) || !/^fitem_[0-9a-f]{32}$/.test(siblingItemID) ||
          targetItemID === siblingItemID || !/^fgrant_[0-9a-f]{32}$/.test(revokedGrantID)}>
          Reconcile saved source, sibling, and revoked grant by GET
        </button>
      </>}
    {recoveryError && <p role="alert">{recoveryError} <button type="button" onClick={discardSavedCheck} disabled={busy}>Discard saved tab check</button></p>}
  </details>;
}
