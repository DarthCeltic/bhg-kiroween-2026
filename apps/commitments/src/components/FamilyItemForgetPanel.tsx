import { useEffect, useRef, useState } from "react";

export const familyItemForgetContractVersion = "bhg.family-item-forget.v1";
const familySharingContractVersion = "bhg.family-sharing.v1";
const familySourceForgetContractVersion = "bhg.family-source-forget.v1";
const familyAPI = "/api/v1/family-sharing/v1";
const familyItemForgetAPI = familyAPI + "/item-forget";
const recoveryKey = "bhg.family-item-forget.readback.v1";

type RecordValue = Record<string, unknown>;

export type FamilyItemForgetSummary = {
  id: string;
  compartment_id: string;
  title: string;
  content_sha256: string;
  version: number;
  created_at: string;
};

export type FamilyItemForgetOwner = {
  adultID: string;
  compartmentID: string;
  familyRevision: number;
  overviewCurrent: boolean;
  items: FamilyItemForgetSummary[];
};

export type FamilyItemSourceDisposition = "retain_for_sibling" | "remove_exclusive" | "none";

export type FamilyItemForgetPreview = {
  adult_id: string;
  compartment_id: string;
  item_id: string;
  item_title: string;
  item_version: number;
  item_created_at: string;
  item_content_sha256: string;
  item_citation_sha256: string;
  family_revision: number;
  store_id: string;
  store_revision: number;
  active_grant_ids: string[];
  pending_invitation_ids: string[];
  linked_invitation_ids: string[];
  linked_grant_ids: string[];
  copy_disposition_grant_ids: string[];
  source_id?: string;
  source_ref?: string;
  source_sha256?: string;
  source_sibling_item_ids: string[];
  source_disposition: FamilyItemSourceDisposition;
};

export type FamilyItemForgetResult = {
  adult_id: string;
  compartment_id: string;
  item_id: string;
  family_revision: number;
  closed_invitation_ids: string[];
  closed_grant_ids: string[];
  removed_copy_disposition_grant_ids: string[];
  item_absent_from_active_store: true;
  source_disposition: FamilyItemSourceDisposition;
  source_absent_from_active_store: boolean;
  store_revision: number;
  scope: "active_store_only";
  backup_claim: "not_managed_or_verified";
  erasure_claim: "not_securely_erased";
  recipient_copies: "not_claimed_or_verified";
};

export type FamilyItemForgetReadback = {
  adult_id: string;
  compartment_id: string;
  revision: number;
  items: FamilyItemForgetSummary[];
};

export type FamilyItemForgetSourceStatus = {
  adult_id: string;
  compartment_id: string;
  source_id: string;
  source_ref: string;
  store_id: string;
  store_revision: number;
  source_present: boolean;
  scope: "active_store_only";
};

export type FamilyItemForgetClient = {
  preview: (adultID: string, compartmentID: string, itemID: string) => Promise<unknown>;
  confirm: (preview: FamilyItemForgetPreview, confirmed: true) => Promise<unknown>;
  overview: () => Promise<unknown>;
  itemStatus?: (compartmentID: string, itemID: string) => Promise<number>;
  sourceStatus: (sourceID: string, sourceRef: string) => Promise<unknown>;
};

type RecoveryStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;

/** Opaque tab-session binding; item wording, quote, and source bytes stay out. */
export type FamilyItemForgetRecoveryIntent = {
  schema_version: 1;
  adult_id: string;
  compartment_id: string;
  item_id: string;
  family_revision: number;
  store_id: string;
  store_revision: number;
  source_disposition: FamilyItemSourceDisposition;
  source_id: string;
  source_ref: string;
  sibling: Pick<FamilyItemForgetSummary, "id" | "compartment_id" | "version" | "content_sha256"> | null;
};

export class FamilyItemForgetHTTPError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "FamilyItemForgetHTTPError";
    this.status = status;
  }
}

function record(value: unknown): RecordValue | null {
  return value !== null && typeof value === "object" && !Array.isArray(value) ? value as RecordValue : null;
}

function itemID(value: unknown): value is string {
  return typeof value === "string" && /^fitem_[0-9a-f]{32}$/.test(value);
}

function compartmentID(value: unknown): value is string {
  return typeof value === "string" && /^fcomp_[0-9a-f]{32}$/.test(value);
}

function adultID(value: unknown): value is string {
  return typeof value === "string" && value.startsWith("adult-synth-") && value.length > "adult-synth-".length;
}

function sourceReference(value: unknown): value is string {
  return typeof value === "string" && value.startsWith("synth-") && value.length <= 128 &&
    value.trim() === value && !/[\u0000-\u001f\u007f]/.test(value);
}

function digest(value: unknown, allowEmpty = false): value is string {
  return typeof value === "string" && (allowEmpty && value === "" || /^[0-9a-f]{64}$/.test(value));
}

function revision(value: unknown): value is number {
  return Number.isSafeInteger(value) && Number(value) >= 0;
}

function ids(value: unknown, prefix: "fitem" | "fgrant" | "finvite"): value is string[] {
  return Array.isArray(value) && value.length <= 500 &&
    value.every((id) => typeof id === "string" && new RegExp("^" + prefix + "_[0-9a-f]{32}$").test(id)) &&
    new Set(value).size === value.length;
}

function disposition(value: unknown): value is FamilyItemSourceDisposition {
  return value === "retain_for_sibling" || value === "remove_exclusive" || value === "none";
}

function parsePreview(value: unknown): FamilyItemForgetPreview | null {
  const candidate = record(value);
  if (!candidate || !adultID(candidate.adult_id) || !compartmentID(candidate.compartment_id) || !itemID(candidate.item_id) ||
    typeof candidate.item_title !== "string" || !candidate.item_title.trim() || candidate.item_title.length > 120 ||
    !Number.isSafeInteger(candidate.item_version) || Number(candidate.item_version) < 1 ||
    typeof candidate.item_created_at !== "string" || !Number.isFinite(Date.parse(candidate.item_created_at)) ||
    !digest(candidate.item_content_sha256) || !digest(candidate.item_citation_sha256, true) ||
    !revision(candidate.family_revision) || !revision(candidate.store_revision) ||
    typeof candidate.store_id !== "string" || !candidate.store_id || candidate.store_id.length > 128 ||
    !ids(candidate.active_grant_ids, "fgrant") || !ids(candidate.pending_invitation_ids, "finvite") ||
    !ids(candidate.linked_invitation_ids, "finvite") || !ids(candidate.linked_grant_ids, "fgrant") ||
    !ids(candidate.copy_disposition_grant_ids, "fgrant") || !ids(candidate.source_sibling_item_ids, "fitem") ||
    !disposition(candidate.source_disposition)) return null;
  if (candidate.source_disposition === "none") {
    if (candidate.source_id !== undefined && candidate.source_id !== "" ||
      candidate.source_ref !== undefined && candidate.source_ref !== "" ||
      candidate.source_sha256 !== undefined && candidate.source_sha256 !== "" ||
      candidate.item_citation_sha256 !== "" || candidate.source_sibling_item_ids.length !== 0) return null;
  } else if (!sourceReference(candidate.source_id) || !sourceReference(candidate.source_ref) ||
    !digest(candidate.source_sha256) || candidate.item_citation_sha256 === "") return null;
  if (candidate.source_disposition === "retain_for_sibling" && candidate.source_sibling_item_ids.length === 0 ||
    candidate.source_disposition === "remove_exclusive" && candidate.source_sibling_item_ids.length !== 0) return null;
  return candidate as FamilyItemForgetPreview;
}

function parseResult(value: unknown): FamilyItemForgetResult | null {
  const candidate = record(value);
  if (!candidate || !adultID(candidate.adult_id) || !compartmentID(candidate.compartment_id) || !itemID(candidate.item_id) ||
    !revision(candidate.family_revision) || !ids(candidate.closed_invitation_ids, "finvite") ||
    !ids(candidate.closed_grant_ids, "fgrant") ||
    !ids(candidate.removed_copy_disposition_grant_ids, "fgrant") ||
    candidate.item_absent_from_active_store !== true || !disposition(candidate.source_disposition) ||
    typeof candidate.source_absent_from_active_store !== "boolean" ||
    candidate.source_absent_from_active_store !== (candidate.source_disposition === "remove_exclusive") ||
    !revision(candidate.store_revision) || candidate.scope !== "active_store_only" ||
    candidate.backup_claim !== "not_managed_or_verified" || candidate.erasure_claim !== "not_securely_erased" ||
    candidate.recipient_copies !== "not_claimed_or_verified") return null;
  return candidate as FamilyItemForgetResult;
}

function parseOverview(value: unknown): FamilyItemForgetReadback | null {
  const candidate = record(value);
  if (!candidate || candidate.contract_version !== familySharingContractVersion ||
    !adultID(candidate.adult_id) || !compartmentID(candidate.compartment_id) ||
    !revision(candidate.revision) || !Array.isArray(candidate.items) ||
    candidate.items.length > 500) return null;
  const seen = new Set<string>();
  for (const value of candidate.items) {
    const item = record(value);
    if (!item || !itemID(item.id) || !compartmentID(item.compartment_id) ||
      typeof item.title !== "string" || typeof item.created_at !== "string" ||
      !digest(item.content_sha256) ||
      !Number.isSafeInteger(item.version) || Number(item.version) < 1 || seen.has(item.id)) return null;
    seen.add(item.id);
  }
  return candidate as FamilyItemForgetReadback;
}

function parseSourceStatus(value: unknown): FamilyItemForgetSourceStatus | null {
  const candidate = record(value);
  if (!candidate || !adultID(candidate.adult_id) || !compartmentID(candidate.compartment_id) ||
    !sourceReference(candidate.source_id) || !sourceReference(candidate.source_ref) ||
    typeof candidate.store_id !== "string" || !candidate.store_id || !revision(candidate.store_revision) ||
    typeof candidate.source_present !== "boolean" || candidate.scope !== "active_store_only") return null;
  return candidate as FamilyItemForgetSourceStatus;
}

function exactEnvelope(value: unknown, version: string, field: "preview" | "result" | "status"): unknown {
  const candidate = record(value);
  if (!candidate || Object.keys(candidate).length !== 2 || candidate.contract_version !== version ||
    !Object.hasOwn(candidate, field)) throw new Error("BHG returned an unsupported family item forget response.");
  return candidate[field];
}

async function requestJSON(fetcher: typeof fetch, path: string, method: "GET" | "POST", body?: unknown, write = false): Promise<unknown> {
  let response: Response;
  try {
    response = await fetcher(path, {
      method, credentials: "same-origin", cache: "no-store",
      headers: body === undefined ? { Accept: "application/json" } :
        { Accept: "application/json", "Content-Type": "application/json" },
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    });
  } catch {
    throw new Error(write
      ? "The item forget response was lost. The request may have reached BHG; its outcome is unknown. No automatic retry was sent."
      : "Current family item state could not be read. No item forget confirmation was sent by this read.");
  }
  if (!response.ok) {
    throw new FamilyItemForgetHTTPError(response.status,
      "Family item state was unavailable (HTTP " + response.status + "). Refresh before another action; no confirmation was retried.");
  }
  return response.json();
}

export function createFamilyItemForgetClient(fetcher: typeof fetch = fetch): FamilyItemForgetClient {
  return {
    async preview(adult, compartment, item) {
      return exactEnvelope(await requestJSON(fetcher, familyItemForgetAPI + "/preview", "POST", {
        adult_id: adult, compartment_id: compartment, item_id: item,
      }), familyItemForgetContractVersion, "preview");
    },
    async confirm(preview, confirmed) {
      if (confirmed !== true) throw new Error("Confirm the exact reviewed item before forgetting it.");
      return exactEnvelope(await requestJSON(fetcher, familyItemForgetAPI + "/confirm", "POST", {
        contract_version: familyItemForgetContractVersion, preview, confirmed: true,
      }, true), familyItemForgetContractVersion, "result");
    },
    async overview() {
      return requestJSON(fetcher, familyAPI + "/me", "GET");
    },
    async itemStatus(compartment, item) {
      if (!compartmentID(compartment) || !itemID(item)) throw new Error("The exact item readback identity is invalid.");
      let response: Response;
      try {
        response = await fetcher(familyAPI + "/compartments/" + encodeURIComponent(compartment) +
          "/items/" + encodeURIComponent(item), {
          method: "GET", credentials: "same-origin", cache: "no-store",
          headers: { Accept: "application/json" },
        });
      } catch {
        throw new Error("The exact item readback is unavailable. No confirmation was retried.");
      }
      // Never parse a returned item body. Only a current 404 can support absence.
      return response.status;
    },
    async sourceStatus(sourceID, sourceRef) {
      if (!sourceReference(sourceID) || !sourceReference(sourceRef)) throw new Error("The exact source reference is invalid.");
      return exactEnvelope(await requestJSON(fetcher,
        familyAPI + "/sources/" + encodeURIComponent(sourceID) + "/references/" + encodeURIComponent(sourceRef) + "/status",
        "GET"), familySourceForgetContractVersion, "status");
    },
  };
}

function browserRecoveryStorage(): RecoveryStorage | null {
  try { return typeof window === "undefined" ? null : window.sessionStorage; }
  catch { return null; }
}

function parseRecoveryIntent(value: unknown): FamilyItemForgetRecoveryIntent | null {
  const intent = record(value);
  if (!intent || Object.keys(intent).sort().join(",") !==
    "adult_id,compartment_id,family_revision,item_id,schema_version,sibling,source_disposition,source_id,source_ref,store_id,store_revision" ||
    intent.schema_version !== 1 || !adultID(intent.adult_id) || !compartmentID(intent.compartment_id) ||
    !itemID(intent.item_id) || !revision(intent.family_revision) || !revision(intent.store_revision) ||
    typeof intent.store_id !== "string" || !intent.store_id || intent.store_id.length > 128 ||
    !disposition(intent.source_disposition)) return null;
  const invalidSource = intent.source_disposition === "none"
    ? intent.source_id !== "" || intent.source_ref !== ""
    : !sourceReference(intent.source_id) || !sourceReference(intent.source_ref);
  if (invalidSource) return null;
  if (intent.sibling !== null) {
    const sibling = record(intent.sibling);
    if (!sibling || Object.keys(sibling).sort().join(",") !== "compartment_id,content_sha256,id,version" ||
      !itemID(sibling.id) || sibling.id === intent.item_id || sibling.compartment_id !== intent.compartment_id ||
      !digest(sibling.content_sha256) || !Number.isSafeInteger(sibling.version) || Number(sibling.version) < 1) return null;
  }
  return intent as FamilyItemForgetRecoveryIntent;
}

export function readFamilyItemForgetRecoveryIntent(storage: RecoveryStorage | null): FamilyItemForgetRecoveryIntent | null {
  if (!storage) return null;
  let encoded: string | null;
  try { encoded = storage.getItem(recoveryKey); }
  catch { throw new Error("The saved item check could not be read; no new forget request is available."); }
  if (encoded === null) return null;
  let value: unknown;
  try { value = encoded.length <= 2048 ? JSON.parse(encoded) : null; }
  catch { value = null; }
  const intent = parseRecoveryIntent(value);
  if (!intent) throw new Error("The saved item check is malformed. No new forget request is available.");
  return intent;
}

export function rememberFamilyItemForgetRecoveryIntent(
  storage: RecoveryStorage | null, owner: FamilyItemForgetOwner, preview: FamilyItemForgetPreview,
): FamilyItemForgetRecoveryIntent {
  const target = owner.items.find((item) => item.id === preview.item_id);
  if (!storage || !owner.overviewCurrent || !parsePreview(preview) ||
    preview.adult_id !== owner.adultID || preview.compartment_id !== owner.compartmentID ||
    preview.family_revision !== owner.familyRevision || !target ||
    target.compartment_id !== preview.compartment_id || target.version !== preview.item_version ||
    target.content_sha256 !== preview.item_content_sha256 || target.title !== preview.item_title ||
    target.created_at !== preview.item_created_at) {
    throw new Error("An exact tab-only item check must be saved before confirmation. No forget request was sent.");
  }
  const sibling = owner.items.find((item) => item.id !== preview.item_id &&
    item.compartment_id === owner.compartmentID);
  const intent: FamilyItemForgetRecoveryIntent = {
    schema_version: 1, adult_id: preview.adult_id, compartment_id: preview.compartment_id,
    item_id: preview.item_id, family_revision: preview.family_revision,
    store_id: preview.store_id, store_revision: preview.store_revision,
    source_disposition: preview.source_disposition,
    source_id: preview.source_id ?? "", source_ref: preview.source_ref ?? "",
    sibling: sibling ? { id: sibling.id, compartment_id: sibling.compartment_id,
      version: sibling.version, content_sha256: sibling.content_sha256 } : null,
  };
  if (!parseRecoveryIntent(intent)) throw new Error("The reviewed item or sibling identity is invalid. No forget request was sent.");
  const existing = readFamilyItemForgetRecoveryIntent(storage);
  if (existing) {
    throw new Error("Resolve the previous exact saved item check before another forget request. No request was sent.");
  }
  try {
    storage.setItem(recoveryKey, JSON.stringify(intent));
    if (JSON.stringify(readFamilyItemForgetRecoveryIntent(storage)) !== JSON.stringify(intent))
      throw new Error("Saved item check changed");
  } catch {
    throw new Error("The exact item check could not be retained in this tab. No forget request was sent.");
  }
  return intent;
}

/** GET-only current absence. It cannot attribute a lost confirmation or erase copies. */
export async function checkSavedFamilyItemForgetReadback(
  client: FamilyItemForgetClient, intent: FamilyItemForgetRecoveryIntent, owner: FamilyItemForgetOwner,
): Promise<FamilyItemForgetReadbackResult> {
  if (!parseRecoveryIntent(intent) || !client.itemStatus || !owner.overviewCurrent ||
    owner.adultID !== intent.adult_id || owner.compartmentID !== intent.compartment_id ||
    owner.familyRevision <= intent.family_revision) {
    throw new Error("The saved item check needs a fresh matching owner and later family revision. Outcome remains UNKNOWN.");
  }
  const exactOverview = (value: unknown, expectedRevision: number): FamilyItemForgetReadback => {
    const current = parseOverview(value);
    const sibling = intent.sibling;
    if (!current || current.adult_id !== intent.adult_id || current.compartment_id !== intent.compartment_id ||
      current.revision !== expectedRevision || current.items.some((item) => item.id === intent.item_id) ||
      (sibling !== null && !current.items.some((item) => item.id === sibling.id &&
        item.compartment_id === sibling.compartment_id && item.version === sibling.version &&
        item.content_sha256 === sibling.content_sha256))) {
      throw new Error("The current owner item inventory does not verify exact target absence and unchanged sibling. Outcome remains UNKNOWN.");
    }
    return current;
  };
  exactOverview(await client.overview(), owner.familyRevision);
  if (await client.itemStatus(intent.compartment_id, intent.item_id) !== 404) {
    throw new Error("The exact item GET did not return 404. Outcome remains UNKNOWN.");
  }
  let sourceStatus: FamilyItemForgetSourceStatus | null = null;
  if (intent.source_disposition !== "none") {
    sourceStatus = parseSourceStatus(await client.sourceStatus(intent.source_id, intent.source_ref));
    if (!sourceStatus || sourceStatus.adult_id !== intent.adult_id ||
      sourceStatus.compartment_id !== intent.compartment_id ||
      sourceStatus.source_id !== intent.source_id || sourceStatus.source_ref !== intent.source_ref ||
      sourceStatus.store_id !== intent.store_id || sourceStatus.store_revision < intent.store_revision ||
      intent.source_disposition === "remove_exclusive" &&
        (sourceStatus.source_present || sourceStatus.store_revision === intent.store_revision) ||
      intent.source_disposition === "retain_for_sibling" && !sourceStatus.source_present) {
      throw new Error("The exact source disposition is unverified. Outcome remains UNKNOWN.");
    }
  }
  const overview = exactOverview(await client.overview(), owner.familyRevision);
  return { overview, sourceStatus };
}

export type FamilyItemForgetAssessment = {
  state: "reviewable" | "blocked";
  preview: FamilyItemForgetPreview | null;
  reviewKey: string | null;
  message: string;
};

function previewKey(preview: FamilyItemForgetPreview): string {
  return JSON.stringify([
    preview.adult_id, preview.compartment_id, preview.item_id, preview.item_title, preview.item_version,
    preview.item_created_at, preview.item_content_sha256, preview.item_citation_sha256, preview.family_revision,
    preview.store_id, preview.store_revision, preview.active_grant_ids, preview.pending_invitation_ids,
    preview.linked_invitation_ids, preview.linked_grant_ids, preview.copy_disposition_grant_ids,
    preview.source_id ?? "", preview.source_ref ?? "", preview.source_sha256 ?? "",
    preview.source_sibling_item_ids, preview.source_disposition,
  ]);
}

export function assessFamilyItemForget(value: unknown, owner: FamilyItemForgetOwner, selectedItemID: string): FamilyItemForgetAssessment {
  const preview = parsePreview(value);
  const summary = owner.items.find((item) => item.id === selectedItemID);
  if (!owner.overviewCurrent || !preview || !summary || preview.adult_id !== owner.adultID ||
    preview.compartment_id !== owner.compartmentID || preview.item_id !== selectedItemID ||
    summary.compartment_id !== owner.compartmentID || preview.item_title !== summary.title ||
    preview.item_created_at !== summary.created_at ||
    preview.item_version !== summary.version || preview.item_content_sha256 !== summary.content_sha256 ||
    preview.family_revision !== owner.familyRevision) {
    return { state: "blocked", preview: null, reviewKey: null,
      message: "The exact owner, compartment, item version, citation, or family revision could not be verified. Refresh and review again." };
  }
  return { state: "reviewable", preview, reviewKey: previewKey(preview),
    message: "Review this item's exact version, citation digest, sharing state, and source disposition before confirming." };
}

export type FamilyItemForgetReadbackResult = {
  overview: FamilyItemForgetReadback;
  sourceStatus: FamilyItemForgetSourceStatus | null;
};

// A 404 from the independent preview is paired with an authenticated owner
// overview. It establishes current absence, not attribution to one request.
export async function checkFamilyItemForgetReadback(
  client: FamilyItemForgetClient,
  reviewed: FamilyItemForgetPreview,
  owner: FamilyItemForgetOwner,
  minimumStoreRevision = reviewed.store_revision,
): Promise<FamilyItemForgetReadbackResult> {
  let absent = false;
  try {
    await client.preview(reviewed.adult_id, reviewed.compartment_id, reviewed.item_id);
  } catch (error) {
    absent = error instanceof FamilyItemForgetHTTPError && error.status === 404;
    if (!absent) throw new Error("The item absence preview could not be verified. No confirmation was retried.");
  }
  if (!absent) throw new Error("The selected item is still present on readback. No confirmation was retried.");
  const overview = parseOverview(await client.overview());
  if (!overview || !owner.overviewCurrent || overview.adult_id !== owner.adultID ||
    overview.compartment_id !== owner.compartmentID || overview.revision <= reviewed.family_revision ||
    overview.items.some((item) => item.id === reviewed.item_id)) {
    throw new Error("The exact owner overview did not verify item absence after the reviewed revision.");
  }
  for (const sibling of owner.items) {
    if (sibling.id === reviewed.item_id) continue;
    if (!overview.items.some((item) => item.id === sibling.id && item.compartment_id === sibling.compartment_id &&
      item.version === sibling.version && item.content_sha256 === sibling.content_sha256)) {
      throw new Error("A sibling item was not verified unchanged on readback.");
    }
  }
  let sourceStatus: FamilyItemForgetSourceStatus | null = null;
  if (reviewed.source_disposition !== "none") {
    sourceStatus = parseSourceStatus(await client.sourceStatus(reviewed.source_id ?? "", reviewed.source_ref ?? ""));
    const shouldRemain = reviewed.source_disposition === "retain_for_sibling";
    if (!sourceStatus || sourceStatus.adult_id !== owner.adultID ||
      sourceStatus.compartment_id !== owner.compartmentID || sourceStatus.source_id !== reviewed.source_id ||
      sourceStatus.source_ref !== reviewed.source_ref || sourceStatus.store_id !== reviewed.store_id ||
      sourceStatus.store_revision < minimumStoreRevision || sourceStatus.source_present !== shouldRemain) {
      throw new Error("The exact source retention or removal was not verified on readback.");
    }
  }
  return { overview, sourceStatus };
}

export type FamilyItemForgetOutcome = {
  state: "blocked" | "changed" | "verified";
  assessment: FamilyItemForgetAssessment;
  result: FamilyItemForgetResult | null;
  readback: FamilyItemForgetReadbackResult | null;
  message: string;
};

export async function confirmFamilyItemForget(
  client: FamilyItemForgetClient,
  reviewed: FamilyItemForgetAssessment,
  owner: FamilyItemForgetOwner,
  confirmed: boolean,
): Promise<FamilyItemForgetOutcome> {
  if (!confirmed || reviewed.state !== "reviewable" || !reviewed.preview || !reviewed.reviewKey ||
    reviewed.reviewKey !== previewKey(reviewed.preview) || !owner.overviewCurrent ||
    reviewed.preview.adult_id !== owner.adultID || reviewed.preview.compartment_id !== owner.compartmentID ||
    reviewed.preview.family_revision !== owner.familyRevision) {
    return { state: "blocked", assessment: reviewed, result: null, readback: null,
      message: "Review and confirm this exact current item before forgetting it. No confirmation was sent." };
  }
  const selected = reviewed.preview;
  const fresh = assessFamilyItemForget(
    await client.preview(selected.adult_id, selected.compartment_id, selected.item_id), owner, selected.item_id);
  if (fresh.state !== "reviewable" || !fresh.preview || !fresh.reviewKey) {
    return { state: "blocked", assessment: fresh, result: null, readback: null,
      message: "The current item preview could not be verified. No confirmation was sent." };
  }
  if (fresh.reviewKey !== reviewed.reviewKey) {
    return { state: "changed", assessment: fresh, result: null, readback: null,
      message: "The item, citation, source, or sharing state changed. Review the new preview; no confirmation was sent." };
  }
  if (fresh.preview.active_grant_ids.length || fresh.preview.pending_invitation_ids.length) {
    return { state: "blocked", assessment: fresh, result: null, readback: null,
      message: "Revoke the listed active grants and cancel the listed pending invitations in Family controls first. No confirmation was sent." };
  }
  const result = parseResult(await client.confirm(fresh.preview, true));
  if (!result || result.adult_id !== owner.adultID || result.compartment_id !== owner.compartmentID ||
    result.item_id !== selected.item_id || result.source_disposition !== selected.source_disposition ||
    result.family_revision <= selected.family_revision ||
    result.store_revision < selected.store_revision ||
    selected.source_disposition === "remove_exclusive" && result.store_revision <= selected.store_revision ||
    JSON.stringify(result.closed_invitation_ids) !== JSON.stringify(selected.linked_invitation_ids) ||
    JSON.stringify(result.closed_grant_ids) !== JSON.stringify(selected.linked_grant_ids) ||
    JSON.stringify(result.removed_copy_disposition_grant_ids) !== JSON.stringify(selected.copy_disposition_grant_ids)) {
    throw new Error("The item forget response did not verify the exact item and source. Its outcome is unknown; no retry was sent.");
  }
  let readback: FamilyItemForgetReadbackResult;
  try {
    readback = await checkFamilyItemForgetReadback(client, selected, owner, result.store_revision);
  } catch {
    throw new Error("The item forget response was received, but target and source readback was unverified. No retry was sent.");
  }
  return { state: "verified", assessment: fresh, result, readback,
    message: "The selected item is absent from this active store. Sibling items and the exact source disposition were checked separately." };
}

export function FamilyItemForgetReviewCard({ assessment, confirmed, busy, onConfirm, onForget }: {
  assessment: FamilyItemForgetAssessment;
  confirmed: boolean;
  busy: boolean;
  onConfirm: (confirmed: boolean) => void;
  onForget: () => void;
}) {
  const preview = assessment.preview;
  if (assessment.state !== "reviewable" || !preview) return <p role="alert">{assessment.message}</p>;
  const blocked = preview.active_grant_ids.length > 0 || preview.pending_invitation_ids.length > 0;
  const sourceText = preview.source_disposition === "remove_exclusive"
    ? "Its exclusive synthetic source row will also be removed from the active store."
    : preview.source_disposition === "retain_for_sibling"
      ? "Its synthetic source row will remain because another item uses it."
      : "No separate source row is linked to this item.";
  return <div className="family-sharing__entry">
    <p>{assessment.message}</p>
    <dl>
      <dt>Exact item</dt><dd>{preview.item_title} <code>{preview.item_id}</code></dd>
      <dt>Version</dt><dd>{preview.item_version}</dd>
      <dt>Saved at</dt><dd>{preview.item_created_at}</dd>
      <dt>Content digest</dt><dd><code>{preview.item_content_sha256}</code></dd>
      <dt>Citation digest</dt><dd><code>{preview.item_citation_sha256 || "No source citation"}</code></dd>
      <dt>Reviewed family revision</dt><dd>{preview.family_revision}</dd>
      <dt>Active grants</dt><dd>{preview.active_grant_ids.length}</dd>
      <dt>Pending invitations</dt><dd>{preview.pending_invitation_ids.length}</dd>
      <dt>Linked invitation records removed</dt><dd>{preview.linked_invitation_ids.length}</dd>
      <dt>Linked grant records removed</dt><dd>{preview.linked_grant_ids.length}</dd>
      <dt>Copy disposition receipts removed</dt><dd>{preview.copy_disposition_grant_ids.length}</dd>
      <dt>Source-linked sibling items retained</dt><dd>{preview.source_sibling_item_ids.length}</dd>
      <dt>Source disposition</dt><dd>{sourceText}</dd>
      {preview.source_disposition !== "none" && <>
        <dt>Exact source</dt><dd><code>{preview.source_id}</code> / <code>{preview.source_ref}</code></dd>
        <dt>Source digest</dt><dd><code>{preview.source_sha256}</code></dd>
      </>}
    </dl>
    {preview.active_grant_ids.length > 0 && <p>Revoke these exact grants in <a href="#family-sharing-grants-outgoing">My active shares</a>: {preview.active_grant_ids.map((id) => <code key={id}>{id} </code>)}</p>}
    {preview.pending_invitation_ids.length > 0 && <p>Cancel these exact invitations in <a href="#family-sharing-invitations-outgoing">Pending invitations I sent</a>: {preview.pending_invitation_ids.map((id) => <code key={id}>{id} </code>)}</p>}
    {preview.source_sibling_item_ids.length > 0 && <p>These source-linked sibling items remain private: {preview.source_sibling_item_ids.map((id) => <code key={id}>{id} </code>)}</p>}
    <p>This removes the selected item's wording and citation quote from the active family store only. Previously received copies and backups are outside this readback. Secure erasure is not claimed.</p>
    <label className="family-sharing__check"><input type="checkbox" checked={confirmed} onChange={(event) => onConfirm(event.target.checked)} disabled={busy || blocked} /> <span>I reviewed this exact item, source disposition, and ended shares; forget it from this active store.</span></label>
    <button type="button" className="is-danger" onClick={onForget} disabled={busy || blocked || !confirmed}>Forget exact synthetic family item</button>
  </div>;
}

export function FamilyItemForgetPanel({ owner, onForgot, client = createFamilyItemForgetClient(), recoveryStorage = browserRecoveryStorage() }: {
  owner: FamilyItemForgetOwner;
  onForgot: (result: FamilyItemForgetResult) => void | Promise<void>;
  client?: FamilyItemForgetClient;
  recoveryStorage?: RecoveryStorage | null;
}) {
  const [selectedItemID, setSelectedItemID] = useState("");
  const [assessment, setAssessment] = useState<FamilyItemForgetAssessment | null>(null);
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [verified, setVerified] = useState<FamilyItemForgetOutcome | null>(null);
  const [verifiedGeneration, setVerifiedGeneration] = useState(-1);
  const [recoveryIntent, setRecoveryIntent] = useState<FamilyItemForgetRecoveryIntent | null>(null);
  const [recoveryReadback, setRecoveryReadback] = useState<FamilyItemForgetReadbackResult | null>(null);
  const [recoveryReadbackGeneration, setRecoveryReadbackGeneration] = useState(-1);
  const [recoveryError, setRecoveryError] = useState("");
  const ownerReviewKey = JSON.stringify(owner);
  const previousOwnerReviewKey = useRef(ownerReviewKey);
  const ownerScopeGeneration = useRef(0);
  if (previousOwnerReviewKey.current !== ownerReviewKey) {
    previousOwnerReviewKey.current = ownerReviewKey;
    ownerScopeGeneration.current += 1;
  }
  const renderedOwnerScopeGeneration = ownerScopeGeneration.current;
  const latestOwnerReviewKey = useRef(ownerReviewKey);
  latestOwnerReviewKey.current = ownerReviewKey;
  const ownerScopeStillCurrent = () => latestOwnerReviewKey.current === ownerReviewKey &&
    ownerScopeGeneration.current === renderedOwnerScopeGeneration;
  const selectedReviewKey = JSON.stringify([ownerReviewKey, selectedItemID]);
  const latestSelectedReviewKey = useRef(selectedReviewKey);
  latestSelectedReviewKey.current = selectedReviewKey;
  const selectionEpoch = useRef(0);
  const currentAssessment = assessment?.preview
    ? assessFamilyItemForget(assessment.preview, owner, selectedItemID) : null;
  const scopedAssessment = assessment && currentAssessment?.reviewKey === assessment.reviewKey &&
    currentAssessment?.state === "reviewable" ? assessment : null;
  const scopedVerified = verified && verifiedGeneration === renderedOwnerScopeGeneration &&
    owner.overviewCurrent && verified.result && verified.readback &&
    verified.result.adult_id === owner.adultID && verified.result.compartment_id === owner.compartmentID &&
    verified.result.item_id === selectedItemID &&
    verified.readback.overview.adult_id === owner.adultID &&
    verified.readback.overview.compartment_id === owner.compartmentID &&
    verified.readback.overview.revision >= owner.familyRevision ? verified : null;
  const selectedCurrent = itemID(selectedItemID) && owner.items.some((item) => item.id === selectedItemID &&
    item.compartment_id === owner.compartmentID);
  const scopedRecovery = recoveryIntent && owner.overviewCurrent &&
    recoveryIntent.adult_id === owner.adultID && recoveryIntent.compartment_id === owner.compartmentID
    ? recoveryIntent : null;
  const recoveryVerified = Boolean(scopedRecovery && recoveryReadback &&
    recoveryReadbackGeneration === renderedOwnerScopeGeneration &&
    recoveryReadback.overview.adult_id === owner.adultID &&
    recoveryReadback.overview.compartment_id === owner.compartmentID &&
    recoveryReadback.overview.revision === owner.familyRevision);
  const recoveryUnresolved = recoveryIntent !== null || recoveryError !== "";

  useEffect(() => {
    setRecoveryIntent(null); setRecoveryReadback(null); setRecoveryError("");
    try { setRecoveryIntent(readFamilyItemForgetRecoveryIntent(recoveryStorage)); }
    catch (error) { setRecoveryError(error instanceof Error ? error.message : "The saved item check is unavailable."); }
  }, [owner.adultID, owner.compartmentID, recoveryStorage]);

  useEffect(() => {
    setAssessment(null); setConfirmed(false); setVerified(null); setMessage("");
    setRecoveryReadback(null);
  }, [owner.adultID, owner.compartmentID, owner.familyRevision, owner.overviewCurrent]);

  async function review() {
    if (!ownerScopeStillCurrent() || latestSelectedReviewKey.current !== selectedReviewKey ||
      !owner.overviewCurrent || !selectedCurrent) return;
    const startedSelectionEpoch = selectionEpoch.current;
    try {
      if (readFamilyItemForgetRecoveryIntent(recoveryStorage)) {
        setMessage("Resolve the saved exact item check before reviewing another forget request. No request was sent.");
        return;
      }
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "The saved item check is unavailable.");
      return;
    }
    setBusy(true); setAssessment(null); setConfirmed(false); setVerified(null); setMessage("");
    try {
      const response = await client.preview(owner.adultID, owner.compartmentID, selectedItemID);
      if (!ownerScopeStillCurrent() || latestSelectedReviewKey.current !== selectedReviewKey ||
        selectionEpoch.current !== startedSelectionEpoch) return;
      const assessed = assessFamilyItemForget(response, owner, selectedItemID);
      setAssessment(assessed);
      setMessage(assessed.message);
    } catch (error) {
      if (ownerScopeStillCurrent() && latestSelectedReviewKey.current === selectedReviewKey &&
        selectionEpoch.current === startedSelectionEpoch)
        setMessage(error instanceof Error ? error.message : "The item preview is unavailable. No confirmation was sent.");
    } finally {
      setBusy(false);
    }
  }

  async function forget() {
    if (!ownerScopeStillCurrent() || latestSelectedReviewKey.current !== selectedReviewKey ||
      !scopedAssessment || busy || recoveryUnresolved) return;
    const startedSelectionEpoch = selectionEpoch.current;
    setBusy(true); setMessage("");
    try {
      const guardedClient: FamilyItemForgetClient = {
        ...client,
        confirm: async (preview, exact) => {
          if (!ownerScopeStillCurrent() || latestSelectedReviewKey.current !== selectedReviewKey ||
            selectionEpoch.current !== startedSelectionEpoch) {
            throw new Error("The selected item changed before confirmation. No item forget request was sent.");
          }
          const intent = rememberFamilyItemForgetRecoveryIntent(recoveryStorage, owner, preview);
          setRecoveryIntent(intent);
          return client.confirm(preview, exact);
        },
      };
      const outcome = await confirmFamilyItemForget(guardedClient, scopedAssessment, owner, confirmed);
      if (!ownerScopeStillCurrent() || latestSelectedReviewKey.current !== selectedReviewKey ||
        selectionEpoch.current !== startedSelectionEpoch) {
        setAssessment(null);
        setConfirmed(false);
        setMessage("The selected item changed during confirmation. Refresh this adult's Family view; any dispatched confirmation remains UNKNOWN until its saved exact item is checked with GET only. No confirmation was repeated.");
        return;
      }
      setAssessment(outcome.assessment);
      setConfirmed(false);
      setMessage(outcome.message);
      if (outcome.state === "verified" && outcome.result) {
        setVerified(outcome);
        setVerifiedGeneration(renderedOwnerScopeGeneration);
        try { await onForgot(outcome.result); }
        catch { setMessage("Item absence was verified, but the Family panel could not reload. Refresh before another action."); }
      }
    } catch (error) {
      if (!ownerScopeStillCurrent() || latestSelectedReviewKey.current !== selectedReviewKey ||
        selectionEpoch.current !== startedSelectionEpoch) return;
      setAssessment(null);
      setConfirmed(false);
      setMessage(error instanceof Error ? error.message : "Item forget outcome is unknown. No automatic retry was sent.");
    } finally {
      setBusy(false);
    }
  }

  async function checkSavedStatus() {
    if (!ownerScopeStillCurrent() || !scopedRecovery || busy) return;
    const scopedRead = async <T,>(read: () => Promise<T>): Promise<T> => {
      if (!ownerScopeStillCurrent()) throw new Error("The owner view changed during readback. Outcome remains UNKNOWN.");
      const value = await read();
      if (!ownerScopeStillCurrent()) throw new Error("The owner view changed during readback. Outcome remains UNKNOWN.");
      return value;
    };
    const itemStatus = client.itemStatus;
    const guardedClient: FamilyItemForgetClient = {
      ...client,
      overview: () => scopedRead(() => client.overview()),
      itemStatus: itemStatus ? (compartment, item) => scopedRead(() => itemStatus(compartment, item)) : undefined,
      sourceStatus: (source, ref) => scopedRead(() => client.sourceStatus(source, ref)),
    };
    setBusy(true); setRecoveryReadback(null); setMessage("");
    try {
      if (JSON.stringify(readFamilyItemForgetRecoveryIntent(recoveryStorage)) !== JSON.stringify(scopedRecovery))
        throw new Error("The exact saved tab reference changed. Outcome remains UNKNOWN.");
      const readback = await checkSavedFamilyItemForgetReadback(guardedClient, scopedRecovery, owner);
      if (JSON.stringify(readFamilyItemForgetRecoveryIntent(recoveryStorage)) !== JSON.stringify(scopedRecovery))
        throw new Error("The exact saved tab reference changed during readback. Outcome remains UNKNOWN.");
      if (!ownerScopeStillCurrent()) return;
      setRecoveryReadback(readback);
      setRecoveryReadbackGeneration(renderedOwnerScopeGeneration);
    } catch (error) {
      if (ownerScopeStillCurrent())
        setMessage(error instanceof Error ? error.message : "Outcome remains UNKNOWN. Exact readback is unavailable.");
    } finally { setBusy(false); }
  }

  function discardSavedStatus() {
    if (!ownerScopeStillCurrent() || !scopedRecovery || !recoveryVerified || !recoveryStorage || busy) return;
    try {
      if (JSON.stringify(readFamilyItemForgetRecoveryIntent(recoveryStorage)) !== JSON.stringify(scopedRecovery))
        throw new Error("Saved reference changed");
      recoveryStorage.removeItem(recoveryKey);
      if (recoveryStorage.getItem(recoveryKey) !== null) throw new Error("Saved reference remains");
      setRecoveryIntent(null); setRecoveryReadback(null); setAssessment(null); setConfirmed(false);
      setMessage("Discarded only this tab's exact item check. No family item or source changed.");
    } catch { setMessage("The saved exact item check could not be discarded. No service request was sent."); }
  }

  async function checkStatus() {
    if (!ownerScopeStillCurrent() || latestSelectedReviewKey.current !== selectedReviewKey ||
      !scopedAssessment?.preview || busy) return;
    const startedSelectionEpoch = selectionEpoch.current;
    setBusy(true); setMessage("");
    try {
      await checkFamilyItemForgetReadback(client, scopedAssessment.preview, owner);
      if (!ownerScopeStillCurrent() || latestSelectedReviewKey.current !== selectedReviewKey ||
        selectionEpoch.current !== startedSelectionEpoch) return;
      setMessage("The exact item is currently absent from this active store. This read does not establish which request removed it or erase recipient copies or backups.");
    } catch (error) {
      if (ownerScopeStillCurrent() && latestSelectedReviewKey.current === selectedReviewKey &&
        selectionEpoch.current === startedSelectionEpoch)
        setMessage(error instanceof Error ? error.message : "The exact item status could not be verified.");
    } finally {
      setBusy(false);
    }
  }

  return <details className="family-sharing__list" aria-label="Synthetic family item forget controls">
    <summary>F14 | Review exact synthetic family item removal</summary>
    <p>Select an item from this adult's current compartment. This removes one selected item from the active family store after its shares have ended; source custody is removed only when exclusive to that item. An adult with synthetic device history cannot use this removal path because replay records must remain consistent.</p>
    <label>Exact owned item<select value={selectedItemID} onChange={(event) => {
      selectionEpoch.current += 1;
      setSelectedItemID(event.target.value); setAssessment(null); setConfirmed(false); setVerified(null); setMessage("");
    }} disabled={busy || recoveryUnresolved || !owner.overviewCurrent || owner.items.length === 0}>
      <option value="">Select an item to review</option>
      {owner.items.map((item) => <option key={item.id} value={item.id}>{item.title} | {item.content_sha256.slice(0, 12)}</option>)}
    </select></label>
    <button type="button" onClick={() => void review()} disabled={busy || recoveryUnresolved || !owner.overviewCurrent || !selectedCurrent}>Preview exact item, source, and shares</button>
    {scopedAssessment && !recoveryUnresolved && <FamilyItemForgetReviewCard assessment={scopedAssessment} confirmed={confirmed} busy={busy} onConfirm={setConfirmed} onForget={() => void forget()} />}
    {scopedAssessment?.preview && !recoveryUnresolved && <button type="button" onClick={() => void checkStatus()} disabled={busy || !owner.overviewCurrent}>Check current item absence without retry</button>}
    {recoveryIntent && !scopedRecovery && <p role="alert">A saved exact item check belongs to another adult or this owner view is stale. No item or source IDs are shown and no new forget request is available.</p>}
    {recoveryError && <p role="alert">{recoveryError}</p>}
    {scopedRecovery && <section className="family-sharing__entry" aria-label="Saved exact family item status check">
      <strong>Recover one exact item check from this tab</strong>
      <p>Item <code>{scopedRecovery.item_id}</code> in compartment <code>{scopedRecovery.compartment_id}</code>; source <code>{scopedRecovery.source_id || "none"}</code> / <code>{scopedRecovery.source_ref || "none"}</code>; disposition {scopedRecovery.source_disposition}.</p>
      <p>{recoveryVerified
        ? "Current absence is verified. Which request caused it remains UNKNOWN; this check used GET only."
        : "Outcome remains UNKNOWN until fresh owner item, available sibling, and source reads match. This check uses GET only and cannot attribute the prior request."}</p>
      <button type="button" disabled={busy} onClick={() => void checkSavedStatus()}>Check saved item and source with GET only</button>
      <button type="button" disabled={busy || !recoveryVerified} onClick={discardSavedStatus}>Discard verified tab check</button>
      {recoveryVerified && <p role="status">The selected item returned HTTP 404 at family revision {recoveryReadback?.overview.revision}; {scopedRecovery.sibling ? "the reviewed sibling summary is unchanged" : "no sibling baseline was available"} and the exact source disposition matches. This is active-store logical absence only. Recipient-held copies and backups were not removed; secure erasure is not claimed.</p>}
    </section>}
    {message && (!assessment?.preview || scopedAssessment) && (!verified || scopedVerified) &&
      (!recoveryIntent || scopedRecovery) && <p role={scopedVerified ? "status" : "alert"}>{message}</p>}
    {scopedVerified?.readback && <p role="status">Readback: target item absent at family revision {scopedVerified.readback.overview.revision}; sibling summaries remain. Source disposition: {scopedVerified.result?.source_disposition}. Prior recipient copies and backups were not removed.</p>}
  </details>;
}
