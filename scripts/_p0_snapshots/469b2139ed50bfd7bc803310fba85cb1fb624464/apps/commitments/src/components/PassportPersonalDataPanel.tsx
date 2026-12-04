import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { findUniqueMessagePassage, selectedTextToUTF8Range, sha256UTF8, type GmailModelReviewDraft, type UTF8Selection } from "../personal-context-capture";
import "./passport-personal-data-panel.css";

const PassportContextCapsuleReviewPanel = lazy(() => import("./PassportContextCapsuleReview").then((module) => ({ default: module.PassportContextCapsuleReviewPanel })));

type PersonalStoreStatus = {
  state: string;
  engine_version?: string;
  locked: boolean;
  real_data_import_allowed: boolean;
  reason: string;
};

type PassportStatus = {
  storage: PersonalStoreStatus;
  configured: boolean;
  context_available: boolean;
  restart_recovery: string;
  source_backups_managed: boolean;
  real_mailbox_connected: boolean;
};

type GmailSourceSummary = {
  source_ref: string;
  sha256: string;
  retrieved_at: string;
  byte_length: number;
  message_count: number;
};

type GmailMessage = {
  from: string;
  subject: string;
  date: string;
  body_text: string;
  message_ref: string;
};

type GmailSourceDetail = {
  source: GmailSourceSummary;
  thread: { source_ref: string; sha256: string; messages: GmailMessage[] };
};

type Provenance = {
  source_id: string;
  source_kind?: string;
  source_ref?: string;
  message_ref?: string;
  source_sha256: string;
  message_sha256?: string;
  start_byte: number;
  end_byte: number;
  quote_sha256: string;
  capture_mode: string;
  review_state?: string;
  model_name?: string;
  model_digest?: string;
  model_qualification_status?: string;
};

type ContinuityVersion = {
  number: number;
  title: string;
  body: string;
  topic?: string;
  valid_from?: string;
  valid_until?: string;
  saved_at: string;
  provenance?: Provenance;
};

type ContinuityItem = { id: string; kind: "note" | "plan"; versions: ContinuityVersion[] };

type PassportItems = { store_id: string; revision: number; items: ContinuityItem[] };
type ContextMutation = { item: ContinuityItem; store_id: string; revision: number; readback_verified: boolean };
type ForgetResult = {
  item_id: string;
  removed: boolean;
  absent_from_store: boolean;
  revision: number;
  remaining_items: number;
  retention: string;
  recovery: string;
  vault_qualification: string;
  erasure_guarantee: string;
};
type PassportItemForgetRecovery = {
  state: "receipt_verified" | "absent_after_unknown_response" | "still_present_after_unknown_response";
  itemID: string;
  outcome: ForgetResult | null;
  loaded: { snapshot: PassportItems; etag: string };
};
type PassportCorrectionRecovery = {
  state: "receipt_verified" | "exact_readback_after_unknown_response" | "not_confirmed_after_unknown_response" | "item_missing_after_unknown_response";
  loaded: { snapshot: PassportItems; etag: string };
};

type SourceForgetContext = { item_id: string; title: string; body: string; version_count: number };
type SourceForgetPreview = {
  source_ref: string;
  source_sha256: string;
  retrieved_at: string;
  message_count: number;
  derived_context: SourceForgetContext[];
  blocking_context_item_ids: string[];
  safe_to_forget: boolean;
  provider_message_deleted: false;
  backup_claim: string;
  erasure_claim: string;
};
type SourceForgetResponse = {
  result: {
    source_ref: string;
    source_removed: boolean;
    source_absent_from_active_store: boolean;
    continuity_items_removed: number;
    revision: number;
    scope: string;
    provider_message_deleted: false;
    backup_claim: string;
    erasure_claim: string;
  };
  readback_verified: boolean;
  removed_context: SourceForgetContext[];
};

type WorkspaceState = "checking" | "owner_required" | "unavailable" | "ready";

type SourceForgetReview = { preview: SourceForgetPreview; etag: string };

type GmailSourceCapability =
  | { state: "available" }
  | { state: "unconfigured"; reason: string }
  | { state: "unavailable"; reason: string };

type PassportWorkspace =
  | { state: "owner_required" }
  | { state: "unavailable"; status: PassportStatus }
  | {
    state: "ready";
    status: PassportStatus;
    sources: GmailSourceSummary[];
    sourceCapability: GmailSourceCapability;
    snapshot: PassportItems;
    etag: string;
  };

class PersonalDataError extends Error {
  constructor(message: string, readonly status?: number) {
    super(message);
    this.name = "PersonalDataError";
  }
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = await response.json().catch(() => null) as unknown;
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Passport request failed with HTTP ${response.status}.`;
    throw new PersonalDataError(message, response.status);
  }
  if (!body || typeof body !== "object") throw new PersonalDataError("BHG returned an invalid Passport response.");
  return body as T;
}

async function requestJSON<T>(path: string, init: RequestInit = {}, fetcher: typeof fetch = fetch): Promise<T> {
  return readJSON<T>(await fetcher(path, {
    credentials: "same-origin",
    cache: "no-store",
    ...init,
    headers: {
      ...(typeof init.body === "string" ? { "Content-Type": "application/json" } : {}),
      ...init.headers,
    },
  }));
}

export async function loadPassportContextItems(
  fetcher: (input: RequestInfo | URL, init?: RequestInit) => Promise<Response> = fetch,
  signal?: AbortSignal,
): Promise<{ snapshot: PassportItems; etag: string }> {
  const response = await fetcher("/api/v1/passport/context/items", { credentials: "same-origin", cache: "no-store", signal });
  const snapshot = await readJSON<unknown>(response);
  const etag = response.headers.get("ETag") ?? "";
  if (!isValidPassportSnapshot(snapshot) || !etag) {
    throw new PersonalDataError("BHG did not return a complete, valid protected Passport snapshot. The current item list is unavailable until it can be reviewed safely.");
  }
  return { snapshot, etag };
}

const maxPassportItems = 200;
const maxPassportVersions = 50;
const sha256Pattern = /^[0-9a-f]{64}$/u;
const passportTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/u;
const passportControlPattern = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/u;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isPassportReference(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= 128 && value.trim() === value && !passportControlPattern.test(value);
}

function isPassportText(value: unknown, maxCodePoints: number): value is string {
  return typeof value === "string" && value.trim().length > 0 && value.trim() === value && Array.from(value).length <= maxCodePoints &&
    !value.includes("\u0000") && !passportControlPattern.test(value);
}

function isOptionalPassportText(value: unknown, maxCodePoints: number): boolean {
  return value === undefined || value === "" || (typeof value === "string" && value.trim() === value && Array.from(value).length <= maxCodePoints &&
    !value.includes("\u0000") && !passportControlPattern.test(value));
}

function isPassportDate(value: unknown): value is string {
  if (value === undefined || value === "") return true;
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/u.test(value)) return false;
  const parsed = new Date(`${value}T00:00:00Z`);
  return Number.isFinite(parsed.valueOf()) && parsed.toISOString().slice(0, 10) === value;
}

function isValidPassportProvenance(value: unknown): value is Provenance {
  if (value === undefined) return true;
  if (!isRecord(value)) return false;
  const sourceKind = value.source_kind;
  const sourceRef = value.source_ref;
  const messageRef = value.message_ref;
  const messageDigest = value.message_sha256;
  const reviewState = value.review_state;
  const modelName = value.model_name;
  const modelDigest = value.model_digest;
  const modelStatus = value.model_qualification_status;
  if (!isPassportReference(value.source_id) || typeof value.source_sha256 !== "string" || !sha256Pattern.test(value.source_sha256) ||
    typeof value.quote_sha256 !== "string" || !sha256Pattern.test(value.quote_sha256) ||
    !Number.isSafeInteger(value.start_byte) || (value.start_byte as number) < 0 ||
    !Number.isSafeInteger(value.end_byte) || (value.end_byte as number) <= (value.start_byte as number) ||
    (value.capture_mode !== "owner_selected" && value.capture_mode !== "model_reviewed") ||
    (reviewState !== undefined && reviewState !== "" && reviewState !== "owner_reviewed" && reviewState !== "owner_corrected") ||
    !isOptionalPassportText(value.source_kind, 32) || !isOptionalPassportText(sourceRef, 128) || !isOptionalPassportText(messageRef, 128) ||
    !isOptionalPassportText(value.message_sha256, 64) || !isOptionalPassportText(value.review_state, 32) ||
    !isOptionalPassportText(modelName, 128) || !isOptionalPassportText(modelDigest, 64) || !isOptionalPassportText(modelStatus, 32)) return false;

  if (sourceKind === "gmail") {
    if (!isPassportReference(sourceRef) || !isPassportReference(messageRef) || typeof messageDigest !== "string" || !sha256Pattern.test(messageDigest)) return false;
  } else if (sourceKind === "synthetic") {
    if (!isPassportReference(value.source_id) || !value.source_id.startsWith("synth-") ||
      !isPassportReference(sourceRef) || !sourceRef.startsWith("synth-") ||
      !isPassportReference(messageRef) || !messageRef.startsWith("synth-") ||
      typeof messageDigest !== "string" || !sha256Pattern.test(messageDigest)) return false;
  } else if ((sourceKind === undefined || sourceKind === "") && (sourceRef || messageRef || messageDigest)) {
    return false;
  } else if (sourceKind !== undefined && sourceKind !== "") {
    return false;
  }

  const hasModelFields = !!modelName || !!modelDigest || !!modelStatus;
  if (hasModelFields && (value.capture_mode !== "model_reviewed" || !isPassportReference(modelName) ||
    typeof modelDigest !== "string" || !sha256Pattern.test(modelDigest) ||
    (modelStatus !== "not_qualified" && modelStatus !== "qualified"))) return false;
  return true;
}

function isValidPassportVersion(value: unknown, expectedNumber: number): value is ContinuityVersion {
  if (!isRecord(value) || value.number !== expectedNumber ||
    !isPassportText(value.title, 120) || !isPassportText(value.body, 8000) ||
    !isOptionalPassportText(value.topic, 80) || !isPassportDate(value.valid_from) || !isPassportDate(value.valid_until) ||
    (typeof value.valid_from === "string" && typeof value.valid_until === "string" && value.valid_from && value.valid_until && value.valid_from > value.valid_until) ||
    typeof value.saved_at !== "string" || !passportTimestampPattern.test(value.saved_at) || !isPassportDate(value.saved_at.slice(0, 10)) || !Number.isFinite(Date.parse(value.saved_at)) ||
    !isValidPassportProvenance(value.provenance)) return false;
  return true;
}

function isValidPassportItem(value: unknown): value is ContinuityItem {
  if (!isRecord(value) || !isPassportReference(value.id) || (value.kind !== "note" && value.kind !== "plan") ||
    !Array.isArray(value.versions) || value.versions.length < 1 || value.versions.length > maxPassportVersions) return false;
  return value.versions.every((version, index) => isValidPassportVersion(version, index + 1));
}

function isValidPassportSnapshot(value: unknown): value is PassportItems {
  if (!isRecord(value) || !isPassportReference(value.store_id) || !Number.isSafeInteger(value.revision) ||
    (value.revision as number) < 0 || !Array.isArray(value.items) || value.items.length > maxPassportItems) return false;
  const itemIDs = new Set<string>();
  for (const item of value.items) {
    if (!isValidPassportItem(item) || itemIDs.has(item.id)) return false;
    itemIDs.add(item.id);
  }
  return true;
}

/** Load only the owner-authorized Passport workspace; no in-memory substitute is used. */
export async function loadPassportWorkspace(fetcher: typeof fetch = fetch, signal?: AbortSignal): Promise<PassportWorkspace> {
  try {
    const owner = await requestJSON<{ verified: boolean }>("/api/v1/owner-session/status", { signal }, fetcher);
    if (!owner.verified) return { state: "owner_required" };

    const status = await requestJSON<PassportStatus>("/api/v1/passport/data/status", { signal }, fetcher);
    if (!status.context_available || status.storage.locked || !status.storage.real_data_import_allowed) {
      return { state: "unavailable", status };
    }

    const [loadedResult, sourceListResult] = await Promise.allSettled([
      loadPassportContextItems(fetcher, signal),
      requestJSON<{ sources: GmailSourceSummary[] }>("/api/v1/gmail/sources?limit=100", { signal }, fetcher),
    ]);
    if (loadedResult.status === "rejected") throw loadedResult.reason;
    const loaded = loadedResult.value;
    let sources: GmailSourceSummary[] = [];
    let sourceCapability: GmailSourceCapability;
    if (sourceListResult.status === "rejected") {
      const cause = sourceListResult.reason;
      if (cause instanceof PersonalDataError && cause.status === 401) return { state: "owner_required" };
      sourceCapability = {
        state: cause instanceof PersonalDataError && cause.status === 503 ? "unconfigured" : "unavailable",
        reason: cause instanceof PersonalDataError ? cause.message : "The Gmail source list request did not complete.",
      };
    } else if (Array.isArray(sourceListResult.value.sources)) {
      sources = sourceListResult.value.sources;
      sourceCapability = { state: "available" };
    } else {
      sourceCapability = { state: "unavailable", reason: "BHG did not return a complete Gmail source list." };
    }
    return { state: "ready", status, sources, sourceCapability, snapshot: loaded.snapshot, etag: loaded.etag };
  } catch (cause) {
    if (cause instanceof PersonalDataError && cause.status === 401) return { state: "owner_required" };
    throw cause;
  }
}

/** Submit a CAS-bound context mutation and require its immediate store receipt. */
export async function writePassportContextMutation(args: {
  path: string;
  method: "POST" | "PUT";
  etag: string;
  payload: Record<string, unknown>;
  storeID: string;
  expectedRevision: number;
  fetcher?: typeof fetch;
}): Promise<ContextMutation> {
  const result = await requestJSON<ContextMutation>(args.path, {
    method: args.method,
    headers: { "If-Match": args.etag },
    body: JSON.stringify(args.payload),
  }, args.fetcher);
  if (!result.readback_verified || result.store_id !== args.storeID || result.revision !== args.expectedRevision + 1) {
    throw new PersonalDataError("BHG did not verify this exact Passport mutation. Refresh the list before retrying.");
  }
  return result;
}

/** Preview and bind source removal to the exact currently selected Gmail copy. */
export async function previewPassportSourceForget(
  source: GmailSourceSummary,
  fetcher: typeof fetch = fetch,
): Promise<SourceForgetReview> {
  const response = await fetcher(`/api/v1/passport/gmail-sources/${encodeURIComponent(source.source_ref)}/forget-preview`, {
    credentials: "same-origin", cache: "no-store",
  });
  const preview = await readJSON<SourceForgetPreview>(response);
  const etag = response.headers.get("ETag") ?? "";
  if (preview.source_ref !== source.source_ref || preview.source_sha256 !== source.sha256 || !etag ||
    preview.provider_message_deleted !== false || preview.backup_claim !== "not_managed_or_verified" || preview.erasure_claim !== "not_securely_erased" ||
    !Array.isArray(preview.derived_context) || !Array.isArray(preview.blocking_context_item_ids)) {
    throw new PersonalDataError("The deletion preview did not match the selected source and current Passport revision.");
  }
  return { preview, etag };
}

/** Confirm exact source removal, then re-read the authorized workspace and verify absence. */
export async function confirmPassportSourceForgetAndReadBack(
  review: SourceForgetReview,
  fetcher: typeof fetch = fetch,
): Promise<{ response: SourceForgetResponse; workspace: Extract<PassportWorkspace, { state: "ready" }> }> {
  const { preview } = review;
  if (!preview.safe_to_forget) throw new PersonalDataError("This source cannot be forgotten until every provenance blocker is resolved.");
  const response = await requestJSON<SourceForgetResponse>(`/api/v1/passport/gmail-sources/${encodeURIComponent(preview.source_ref)}/forget`, {
    method: "POST",
    headers: { "If-Match": review.etag },
    body: JSON.stringify({
      source_sha256: preview.source_sha256,
      expected_context_item_ids: preview.derived_context.map((item) => item.item_id),
      confirm_exact_deletion: true,
    }),
  }, fetcher);
  const expectedIDs = preview.derived_context.map((item) => item.item_id).sort();
  const removedIDs = response.removed_context.map((item) => item.item_id).sort();
  if (!response.readback_verified || response.result.source_ref !== preview.source_ref || !response.result.source_removed ||
    !response.result.source_absent_from_active_store || response.result.provider_message_deleted !== false ||
    response.result.scope !== "active_store_only" || response.result.backup_claim !== "not_managed_or_verified" ||
    response.result.erasure_claim !== "not_securely_erased" || !Number.isInteger(response.result.revision) ||
    response.result.continuity_items_removed !== expectedIDs.length || expectedIDs.join("\n") !== removedIDs.join("\n")) {
    throw new PersonalDataError("BHG did not verify removal of this exact source from the active store. The original Gmail message was not deleted.");
  }

  const workspace = await loadPassportWorkspace(fetcher);
  if (workspace.state !== "ready" || workspace.snapshot.revision !== response.result.revision ||
    workspace.sources.some((source) => source.source_ref === preview.source_ref) ||
    workspace.snapshot.items.some((item) => expectedIDs.includes(item.id))) {
    throw new PersonalDataError("Fresh Passport readback did not confirm the exact source and derived items are absent from the active store.");
  }
  return { response, workspace };
}

/** Forget one reviewed item and reconcile an ambiguous response through a read-only current-list check. */
export async function forgetPassportItemAndReadBack(args: {
  item: ContinuityItem;
  etag: string;
  storeID: string;
  revision: number;
  fetcher?: typeof fetch;
}): Promise<PassportItemForgetRecovery> {
  const version = currentVersion(args.item);
  if (!version) throw new PersonalDataError("This Passport item has no current version. Refresh before forgetting it.");
  let outcome: ForgetResult;
  try {
    outcome = await requestJSON<ForgetResult>(`/api/v1/passport/context/items/${encodeURIComponent(args.item.id)}/forget`, {
      method: "POST",
      headers: { "If-Match": args.etag },
      body: JSON.stringify({ expected_version: version.number, confirm_exact_item: true }),
    }, args.fetcher);
  } catch (cause) {
    const knownDenial = cause instanceof PersonalDataError && cause.status !== undefined && cause.status >= 400 && cause.status < 500;
    if (knownDenial) throw cause;

    let loaded: { snapshot: PassportItems; etag: string };
    try {
      loaded = await loadPassportContextItems(args.fetcher);
    } catch {
      throw new PersonalDataError("The forget response was not received and a fresh Passport list is unavailable. The outcome is unknown; no retry was sent. Refresh before deciding.");
    }
    if (loaded.snapshot.store_id !== args.storeID || loaded.snapshot.revision < args.revision) {
      throw new PersonalDataError("The forget response was not received and the fresh Passport snapshot does not match the reviewed store checkpoint. The outcome is unknown; no retry was sent.");
    }
    const itemStillListed = loaded.snapshot.items.some((candidate) => candidate.id === args.item.id);
    if (!itemStillListed && loaded.snapshot.revision <= args.revision) {
      throw new PersonalDataError("The forget response was not received and the item is absent without a newer store revision. The outcome is unknown; no retry was sent.");
    }
    return {
      state: itemStillListed ? "still_present_after_unknown_response" : "absent_after_unknown_response",
      itemID: args.item.id,
      outcome: null,
      loaded,
    };
  }
  if (outcome.item_id !== args.item.id || !outcome.removed || !outcome.absent_from_store || outcome.revision !== args.revision + 1) {
    throw new PersonalDataError("BHG could not verify removal of this exact Passport version from the active store.");
  }
  const loaded = await loadPassportContextItems(args.fetcher);
  if (loaded.snapshot.store_id !== args.storeID || loaded.snapshot.revision !== outcome.revision ||
    loaded.snapshot.items.some((item) => item.id === args.item.id)) {
    throw new PersonalDataError("Fresh Passport readback did not confirm that this exact item is absent from the active store.");
  }
  return { state: "receipt_verified", itemID: args.item.id, outcome, loaded };
}

export function passportForgetRecoveryNotice(result: PassportItemForgetRecovery): string {
  if (result.state === "receipt_verified") {
    return "Removed from the active Passport store. This does not delete the original Gmail message or claim erasure from unmanaged backups or storage media.";
  }
  if (result.state === "absent_after_unknown_response") {
    return `The forget response was lost, but a fresh list confirms exact item ${result.itemID} is absent from the active Passport store at revision ${result.loaded.snapshot.revision}. No retry was sent. This does not identify which operation removed it, delete the original Gmail message, or prove secure erasure.`;
  }
  const latest = result.loaded.snapshot.items.find((candidate) => candidate.id === result.itemID);
  const latestVersion = currentVersion(latest)?.number;
  return `The forget response was lost. A fresh list still shows exact item ${result.itemID}${latestVersion ? ` at version ${latestVersion}` : ""}. No retry was sent; review the current item before deciding. This is active-store readback only.`;
}

function currentVersion(item: ContinuityItem | undefined): ContinuityVersion | undefined {
  return item && Array.isArray(item.versions) ? item.versions[item.versions.length - 1] : undefined;
}

const provenanceFieldsPreservedByCorrection: readonly (keyof Provenance)[] = [
  "source_id",
  "source_kind",
  "source_ref",
  "message_ref",
  "source_sha256",
  "message_sha256",
  "start_byte",
  "end_byte",
  "quote_sha256",
  "capture_mode",
  "model_name",
  "model_digest",
  "model_qualification_status",
];

function sameProvenance(expected: Provenance | undefined, actual: Provenance | undefined): boolean {
  if (!expected) return actual === undefined;
  if (!actual || expected.review_state !== actual.review_state) return false;
  return provenanceFieldsPreservedByCorrection.every((field) => expected[field] === actual[field]);
}

function sameHistoricalVersion(expected: ContinuityVersion, actual: ContinuityVersion): boolean {
  return expected.number === actual.number && expected.title === actual.title && expected.body === actual.body &&
    expected.topic === actual.topic && expected.valid_from === actual.valid_from && expected.valid_until === actual.valid_until &&
    expected.saved_at === actual.saved_at && sameProvenance(expected.provenance, actual.provenance);
}

export function passportCorrectionReadbackError(
  readback: ContinuityItem | undefined,
  previousItem: ContinuityItem,
  expectedTitle: string,
  expectedBody: string,
): string | null {
  const previous = currentVersion(previousItem);
  if (!previous || !readback || readback.id !== previousItem.id || readback.kind !== previousItem.kind || !Array.isArray(readback.versions) ||
    readback.versions.length !== previousItem.versions.length + 1 ||
    !previousItem.versions.every((version, index) => {
      const candidate = readback.versions[index];
      return candidate !== undefined && sameHistoricalVersion(version, candidate);
    })) {
    return "Fresh Passport readback did not preserve the exact version history. The correction is not confirmed; refresh before retrying.";
  }

  const corrected = currentVersion(readback);
  if (!corrected || corrected.number !== previous.number + 1 || corrected.title !== expectedTitle || corrected.body !== expectedBody ||
    (previous.provenance
      ? !corrected.provenance || corrected.provenance.review_state !== "owner_corrected" ||
        !provenanceFieldsPreservedByCorrection.every((field) => previous.provenance?.[field] === corrected.provenance?.[field])
      : corrected.provenance !== undefined)) {
    return "Fresh Passport readback did not preserve the corrected wording, next version, or exact source citation. The correction is not confirmed; refresh before retrying.";
  }
  return null;
}

/** Apply one exact CAS correction and reconcile an ambiguous response by reading the current item list only. */
export async function correctPassportContextItemAndReadBack(args: {
  item: ContinuityItem;
  title: string;
  body: string;
  etag: string;
  storeID: string;
  revision: number;
  fetcher?: typeof fetch;
}): Promise<PassportCorrectionRecovery> {
  const title = args.title.trim();
  const body = args.body.trim();
  if (!title || !body || !args.etag || !currentVersion(args.item)) {
    throw new PersonalDataError("Review a current Passport item and nonempty correction before saving.");
  }

  let mutation: ContextMutation;
  try {
    mutation = await writePassportContextMutation({
      path: `/api/v1/passport/context/items/${encodeURIComponent(args.item.id)}`,
      method: "PUT",
      etag: args.etag,
      storeID: args.storeID,
      expectedRevision: args.revision,
      payload: { title, body },
      fetcher: args.fetcher,
    });
  } catch (cause) {
    const knownDenial = cause instanceof PersonalDataError && cause.status !== undefined && cause.status >= 400 && cause.status < 500;
    if (knownDenial) throw cause;

    let loaded: { snapshot: PassportItems; etag: string };
    try {
      loaded = await loadPassportContextItems(args.fetcher);
    } catch {
      throw new PersonalDataError("The correction response was not received and the current Passport list is unavailable. The outcome is unknown; no retry was sent.");
    }
    if (loaded.snapshot.store_id !== args.storeID || loaded.snapshot.revision < args.revision) {
      throw new PersonalDataError("The correction response was not received and the fresh Passport snapshot does not match the reviewed store checkpoint. The outcome is unknown; no retry was sent.");
    }

    const currentItem = loaded.snapshot.items.find((candidate) => candidate.id === args.item.id);
    if (!currentItem) {
      if (loaded.snapshot.revision <= args.revision) {
        throw new PersonalDataError("The correction response was not received and the item is absent without a newer store revision. The outcome is unknown; no retry was sent.");
      }
      return { state: "item_missing_after_unknown_response", loaded };
    }
    const readbackError = passportCorrectionReadbackError(currentItem, args.item, title, body);
    if (loaded.snapshot.revision > args.revision && !readbackError) {
      return { state: "exact_readback_after_unknown_response", loaded };
    }
    return { state: "not_confirmed_after_unknown_response", loaded };
  }

  const loaded = await loadPassportContextItems(args.fetcher);
  if (loaded.snapshot.store_id !== args.storeID || loaded.snapshot.revision !== mutation.revision) {
    throw new PersonalDataError("Fresh Passport readback did not match the exact store revision for this correction. Refresh before retrying.");
  }
  const readback = loaded.snapshot.items.find((candidate) => candidate.id === args.item.id);
  const readbackError = passportCorrectionReadbackError(readback, args.item, title, body);
  if (readbackError) throw new PersonalDataError(readbackError);
  return { state: "receipt_verified", loaded };
}

export function passportCorrectionRecoveryNotice(result: PassportCorrectionRecovery, itemID: string): string {
  if (result.state === "receipt_verified") {
    return "Correction saved as a new version in this active session. Its exact Gmail source citation remains attached; durable restart recovery is not qualified.";
  }
  const currentItem = result.loaded.snapshot.items.find((candidate) => candidate.id === itemID);
  const currentItemVersion = currentVersion(currentItem)?.number;
  if (result.state === "exact_readback_after_unknown_response") {
    return `The correction response was lost, but a fresh list shows exact item ${itemID} at the requested next version${currentItemVersion ? ` ${currentItemVersion}` : ""} with its source citation preserved. No retry was sent. This confirms current active-store content, not which request created it or durable recovery.`;
  }
  if (result.state === "item_missing_after_unknown_response") {
    return `The correction response was lost. A fresh list shows exact item ${itemID} is absent from the active Passport store; the correction is not confirmed. No retry was sent.`;
  }
  return `The correction response was lost. A fresh list does not confirm the requested next version for exact item ${itemID}${currentItemVersion ? `; current version is ${currentItemVersion}` : ""}. No retry was sent; review the current item before deciding.`;
}

function errorMessage(error: unknown): string {
  if (error instanceof PersonalDataError && error.status === 401) return "Verify the BHG owner session before opening personal data.";
  if (error instanceof PersonalDataError && error.status === 403) return "This private Passport belongs to a different owner account.";
  if (error instanceof PersonalDataError && error.status === 503) return error.message;
  return error instanceof Error ? error.message : "BHG could not complete the personal-data request.";
}

export function passportItemReadbackMatches(item: ContinuityItem | undefined, expected: {
  title: string;
  body: string;
  source: GmailSourceSummary;
  message: GmailMessage;
  selection: UTF8Selection;
  messageSHA256: string;
  quoteSHA256: string;
  captureMode: string;
  modelName?: string;
  modelDigest?: string;
  modelQualificationStatus?: string;
  reviewState: string;
}): boolean {
  const version = currentVersion(item);
  const provenance = version?.provenance;
  return !!version && version.title === expected.title && version.body === expected.body &&
    provenance?.source_kind === "gmail" && provenance.source_ref === expected.source.source_ref &&
    provenance.source_id === expected.source.source_ref && provenance.source_sha256 === expected.source.sha256 &&
    provenance.message_ref === expected.message.message_ref && provenance.message_sha256 === expected.messageSHA256 &&
    provenance.start_byte === expected.selection.startByte && provenance.end_byte === expected.selection.endByte &&
    provenance.quote_sha256 === expected.quoteSHA256 && provenance.capture_mode === expected.captureMode &&
    provenance.review_state === expected.reviewState && provenance.model_name === expected.modelName && provenance.model_digest === expected.modelDigest &&
    provenance.model_qualification_status === expected.modelQualificationStatus;
}

function titleFromPredicate(predicate: string): string {
  const words = predicate.replace(/[_-]+/gu, " ").trim();
  return words ? words[0].toUpperCase() + words.slice(1) : "Reviewed source context";
}

export function PassportSavedContextItemView({ item, actions }: { item: ContinuityItem; actions?: ReactNode }) {
  if (!isValidPassportItem(item)) {
    return <p className="wb-alert error" role="alert">This Passport record is incomplete or corrupt and cannot be reviewed. Refresh the owner-authorized list. No content or actions are available.</p>;
  }
  const version = currentVersion(item);
  if (!version) return null;
  const provenance = version.provenance;
  const earlierVersions = item.versions.slice(0, -1);
  return <>
    <header>
      <div><h4>{version.title}</h4><span>Version {version.number} · {new Date(version.saved_at).toLocaleString()}</span></div>
      {actions && <div className="bhg-passport-data__item-actions">{actions}</div>}
    </header>
    <p>{version.body}</p>
    {provenance && <details><summary>Current source and review details</summary><PassportProvenanceFields provenance={provenance} /></details>}
    {earlierVersions.length > 0 && <details className="bhg-passport-data__version-history">
      <summary>Earlier versions ({earlierVersions.length})</summary>
      <ol>
        {earlierVersions.map((earlier) => <li key={earlier.number}>
          <article aria-label={`Passport version ${earlier.number}`}>
            <h5>{earlier.title}</h5>
            <span>Version {earlier.number} · {new Date(earlier.saved_at).toLocaleString()}</span>
            <p>{earlier.body}</p>
            {earlier.provenance && <details>
              <summary>Source citation for version {earlier.number}</summary>
              <PassportProvenanceFields provenance={earlier.provenance} />
            </details>}
          </article>
        </li>)}
      </ol>
    </details>}
  </>;
}

function PassportProvenanceFields({ provenance }: { provenance: Provenance }) {
  return <dl>
    <div><dt>Source kind</dt><dd>{provenance.source_kind ?? "Evidence"}</dd></div>
    <div><dt>Source</dt><dd><code>{provenance.source_ref ?? provenance.source_id}</code></dd></div>
    <div><dt>Message</dt><dd><code>{provenance.message_ref ?? "not applicable"}</code></dd></div>
    <div><dt>Source SHA-256</dt><dd><code>{provenance.source_sha256}</code></dd></div>
    {provenance.message_sha256 && <div><dt>Message SHA-256</dt><dd><code>{provenance.message_sha256}</code></dd></div>}
    <div><dt>Passage bytes</dt><dd>{provenance.start_byte}–{provenance.end_byte}</dd></div>
    {provenance.quote_sha256 && <div><dt>Quote SHA-256</dt><dd><code>{provenance.quote_sha256}</code></dd></div>}
    <div><dt>Review</dt><dd>{provenance.review_state?.replaceAll("_", " ") ?? "owner-entered"}</dd></div>
    {provenance.model_name && <>
      <div><dt>Assisting model</dt><dd>{provenance.model_name}</dd></div>
      <div><dt>Model digest</dt><dd><code>{provenance.model_digest}</code></dd></div>
      <div><dt>Model qualification</dt><dd>{provenance.model_qualification_status?.replaceAll("_", " ")}</dd></div>
    </>}
  </dl>;
}

export function PassportForgetItemReview({
  item,
  version,
  storeID,
  revision,
  busy,
  onConfirm,
  onCancel,
}: {
  item: ContinuityItem;
  version: ContinuityVersion;
  storeID: string;
  revision: number;
  busy: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const provenance = version.provenance;
  return <div className="bhg-passport-data__forget" role="group" aria-label={`Forget ${version.title}`}>
    <strong>Review exact item removal</strong>
    <p>{version.title} · version {version.number} · item <code>{item.id}</code></p>
    {provenance && <p>Source <code>{provenance.source_ref ?? provenance.source_id}</code> · SHA-256 <code>{provenance.source_sha256}</code></p>}
    <p>Confirmation uses Passport store {storeID}, revision {revision}, and version {version.number}. BHG will re-read the list and verify this item is absent before reporting it removed.</p>
    <p>This removes the item from the active BHG store. It does not delete the Gmail message; managed-backup cleanup and secure erasure are not verified.</p>
    <div><button className="wb-button secondary is-danger" type="button" disabled={busy} onClick={onConfirm}>{busy ? "Verifying removal…" : "Confirm forget"}</button><button className="wb-button secondary" type="button" disabled={busy} onClick={onCancel}>Keep item</button></div>
  </div>;
}

export function PassportGmailSourceCapabilityNotice({ capability }: { capability: GmailSourceCapability }) {
  if (capability.state === "available") return null;
  const label = capability.state === "unconfigured" ? "Gmail source import is not configured" : "Gmail source list is unavailable";
  return <p className="bhg-passport-data__notice" role="status">
    {label}: {capability.reason} No source was imported. Existing Passport items remain available for review.
  </p>;
}

export function PassportMailboxConnectionNotice({ realMailboxConnected, sourceCapability }: {
  realMailboxConnected: boolean;
  sourceCapability: GmailSourceCapability;
}) {
  if (sourceCapability.state !== "available" || realMailboxConnected) return null;
  return <p className="bhg-passport-data__notice" role="status">No Gmail account is connected. Connect the intended account and import a bounded selection in Gmail source review.</p>;
}

export function PassportPersonalDataPanel({
  onOpenGmail,
  modelReviewDraft = null,
  onModelReviewDraftConsumed,
}: {
  onOpenGmail: () => void;
  modelReviewDraft?: GmailModelReviewDraft | null;
  onModelReviewDraftConsumed?: () => void;
}) {
  const [workspaceState, setWorkspaceState] = useState<WorkspaceState>("checking");
  const [status, setStatus] = useState<PassportStatus | null>(null);
  const [sourceCapability, setSourceCapability] = useState<GmailSourceCapability>({
    state: "unavailable", reason: "Gmail source availability has not been checked.",
  });
  const [sources, setSources] = useState<GmailSourceSummary[]>([]);
  const [items, setItems] = useState<ContinuityItem[]>([]);
  const [storeID, setStoreID] = useState("");
  const [revision, setRevision] = useState(0);
  const [etag, setEtag] = useState("");
  const [sourceRef, setSourceRef] = useState("");
  const [detail, setDetail] = useState<GmailSourceDetail | null>(null);
  const [messageRef, setMessageRef] = useState("");
  const [selection, setSelection] = useState<UTF8Selection | null>(null);
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [editingID, setEditingID] = useState("");
  const [editTitle, setEditTitle] = useState("");
  const [editBody, setEditBody] = useState("");
  const [forgetID, setForgetID] = useState("");
  const [sourceForgetPreview, setSourceForgetPreview] = useState<{ preview: SourceForgetPreview; etag: string } | null>(null);
  const [busy, setBusy] = useState("");
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [modelAssistance, setModelAssistance] = useState<GmailModelReviewDraft | null>(null);
  const [capsuleReviewOpen, setCapsuleReviewOpen] = useState(false);
  const messageTextRef = useRef<HTMLTextAreaElement | null>(null);

  const selectedSource = useMemo(() => sources.find((source) => source.source_ref === sourceRef), [sources, sourceRef]);
  const selectedMessage = useMemo(() => detail?.thread.messages.find((message) => message.message_ref === messageRef), [detail, messageRef]);

  const refresh = useCallback(async (signal?: AbortSignal) => {
    setWorkspaceState("checking");
    setError("");
    try {
      const workspace = await loadPassportWorkspace(fetch, signal);
      if (workspace.state === "owner_required") {
        setWorkspaceState("owner_required");
        setStatus(null);
        setSources([]);
        setSourceCapability({ state: "unavailable", reason: "Owner verification is required before Gmail sources can be read." });
        setItems([]);
        setDetail(null);
        return;
      }
      setStatus(workspace.status);
      if (workspace.state === "unavailable") {
        setWorkspaceState("unavailable");
        setSources([]);
        setSourceCapability({ state: "unavailable", reason: "The protected Passport store is unavailable." });
        setItems([]);
        setDetail(null);
        return;
      }
      setWorkspaceState("ready");
      setSources(workspace.sources);
      setSourceCapability(workspace.sourceCapability);
      setItems(workspace.snapshot.items);
      setStoreID(workspace.snapshot.store_id);
      setRevision(workspace.snapshot.revision);
      setEtag(workspace.etag);
      setSourceRef((current) => workspace.sources.some((source) => source.source_ref === current) ? current : workspace.sources[0]?.source_ref ?? "");
    } catch (cause) {
      if (signal?.aborted) return;
      setWorkspaceState(cause instanceof PersonalDataError && cause.status === 401 ? "owner_required" : "unavailable");
      setStatus(null);
      setSources([]);
      setSourceCapability({ state: "unavailable", reason: "The protected Passport workspace is unavailable." });
      setItems([]);
      setDetail(null);
      setError(errorMessage(cause));
    }
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    void refresh(controller.signal);
    return () => controller.abort();
  }, [refresh]);

  useEffect(() => {
    if (!modelReviewDraft || modelAssistance === modelReviewDraft) return;
    setModelAssistance(modelReviewDraft);
    setSourceRef(modelReviewDraft.sourceRef);
    setTitle(titleFromPredicate(modelReviewDraft.predicate));
    setBody(modelReviewDraft.proposedValue);
    setMessageRef("");
    setSelection(null);
    setError("");
    setNotice(`Untrusted ${modelReviewDraft.modelName} proposal loaded as an editable draft. Verify its exact Gmail passage and decide what wording, if any, belongs in Passport.`);
  }, [modelAssistance, modelReviewDraft]);

  useEffect(() => {
    if (workspaceState !== "ready" || !sourceRef) {
      setDetail(null);
      setMessageRef("");
      setSelection(null);
      return;
    }
    const controller = new AbortController();
    setLoadingDetail(true);
    setDetail(null);
    setMessageRef("");
    setSelection(null);
    void requestJSON<GmailSourceDetail>(`/api/v1/gmail/sources/${encodeURIComponent(sourceRef)}`, { signal: controller.signal })
      .then((next) => {
        if (next.source.source_ref !== sourceRef || next.thread.source_ref !== sourceRef || next.thread.sha256 !== next.source.sha256 ||
          !Array.isArray(next.thread.messages) || next.thread.messages.some((message) => !message.message_ref || typeof message.body_text !== "string")) {
          throw new PersonalDataError("The protected source did not match the selected Gmail record; BHG did not expose a passage for saving.");
        }
        setDetail(next);
        setMessageRef(next.thread.messages[0]?.message_ref ?? "");
      })
      .catch((cause: unknown) => {
        if (!controller.signal.aborted) {
          setDetail(null);
          setError(errorMessage(cause));
        }
      })
      .finally(() => { if (!controller.signal.aborted) setLoadingDetail(false); });
    return () => controller.abort();
  }, [workspaceState, sourceRef]);

  useEffect(() => {
    if (!modelAssistance || !detail || detail.source.source_ref !== modelAssistance.sourceRef) return;
    if (detail.source.sha256 !== modelAssistance.sourceSHA256) {
      setSelection(null);
      setError("The Gmail source changed after this model proposal. Reopen the current source and review a new proposal.");
      return;
    }
    const passage = findUniqueMessagePassage(detail.thread.messages, modelAssistance.quote);
    if (!passage) {
      setSelection(null);
      setError("The model citation is missing or ambiguous in the current Gmail messages. Select the exact passage manually before saving.");
      return;
    }
    const message = detail.thread.messages.find((candidate) => candidate.message_ref === passage.messageRef);
    setMessageRef(passage.messageRef);
    setSelection(passage.selection);
    setNotice("The model citation maps to one exact Gmail message passage. Read it in context, edit or keep the wording, and confirm before saving.");
    window.requestAnimationFrame(() => {
      const textarea = messageTextRef.current;
      if (textarea && textarea.value === message?.body_text) textarea.setSelectionRange(passage.startUTF16, passage.endUTF16);
    });
  }, [detail, modelAssistance]);

  function updateSelection() {
    const textarea = messageTextRef.current;
    if (!selectedMessage || !textarea) return;
    const next = selectedTextToUTF8Range(selectedMessage.body_text, textarea.selectionStart, textarea.selectionEnd);
    setSelection(next);
    setError(next ? "" : "Select a nonempty complete passage from the current message.");
  }

  async function reloadItems() {
    const loaded = await loadPassportContextItems();
    setItems(loaded.snapshot.items);
    setStoreID(loaded.snapshot.store_id);
    setRevision(loaded.snapshot.revision);
    setEtag(loaded.etag);
    return loaded.snapshot;
  }

  async function saveContext(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!selectedSource || !selectedMessage || !selection || !title.trim() || !body.trim() || !etag || busy) return;
    setBusy("save");
    setError("");
    setNotice("");
    const captureMode = modelAssistance ? "model_reviewed" : "owner_selected";
    const reviewState = modelAssistance && (title.trim() !== titleFromPredicate(modelAssistance.predicate) || body.trim() !== modelAssistance.proposedValue)
      ? "owner_corrected"
      : "owner_reviewed";
    try {
      const messageSHA256 = await sha256UTF8(selectedMessage.body_text);
      const quoteSHA256 = await sha256UTF8(selection.quote);
      const expected = {
        title: title.trim(), body: body.trim(), source: selectedSource, message: selectedMessage, selection,
        messageSHA256, quoteSHA256,
        captureMode, modelName: modelAssistance?.modelName, modelDigest: modelAssistance?.modelDigest,
        modelQualificationStatus: modelAssistance ? "not_qualified" : undefined, reviewState,
      };
      const result = await writePassportContextMutation({
        path: `/api/v1/passport/context/gmail/${encodeURIComponent(selectedSource.source_ref)}/${encodeURIComponent(selectedMessage.message_ref)}`,
        method: "POST",
        etag,
        storeID,
        expectedRevision: revision,
        payload: {
          title: expected.title, body: expected.body, start_byte: selection.startByte, end_byte: selection.endByte,
          quote: selection.quote, confirm_exact_passage: true,
          ...(modelAssistance ? {
            capture_mode: "model_reviewed",
            model_grant_id: modelAssistance.grantID,
            model_name: modelAssistance.modelName,
            model_digest: modelAssistance.modelDigest,
            model_proposed_title: titleFromPredicate(modelAssistance.predicate),
            model_proposed_body: modelAssistance.proposedValue,
          } : {}),
        },
      });
      const snapshot = await reloadItems();
      const readback = snapshot.items.find((item) => item.id === result.item.id);
      if (!passportItemReadbackMatches(readback, expected)) {
        throw new PersonalDataError("Fresh Passport readback did not match the selected source passage and wording. Review the current list before trying again.");
      }
      setSelection(null);
      setTitle("");
      setBody("");
      if (modelAssistance) {
        setModelAssistance(null);
        onModelReviewDraftConsumed?.();
      }
      setNotice(modelAssistance
        ? "Saved the owner-reviewed model-assisted context to the protected Passport store. Its source and model digest are retained; the model remains unqualified and this is not PayPal authority."
        : "Saved to the protected Passport store and verified by a fresh readback. The Gmail source remains unchanged.");
    } catch (cause) {
      setError(errorMessage(cause));
    } finally {
      setBusy("");
    }
  }

  function startEdit(item: ContinuityItem) {
    const current = currentVersion(item);
    if (!current) return;
    setEditingID(item.id);
    setEditTitle(current.title);
    setEditBody(current.body);
    setForgetID("");
    setError("");
  }

  async function saveCorrection(event: React.FormEvent<HTMLFormElement>, item: ContinuityItem) {
    event.preventDefault();
    if (!etag || !editTitle.trim() || !editBody.trim() || busy) return;
    if (!currentVersion(item)) {
      setError("This Passport item has no current version. Refresh before correcting it.");
      return;
    }
    setBusy("correct");
    setError("");
    setNotice("");
    try {
      const result = await correctPassportContextItemAndReadBack({
        item,
        title: editTitle,
        body: editBody,
        etag,
        storeID,
        revision,
      });
      const { loaded } = result;
      setItems(loaded.snapshot.items);
      setStoreID(loaded.snapshot.store_id);
      setRevision(loaded.snapshot.revision);
      setEtag(loaded.etag);
      setEditingID("");
      setNotice(passportCorrectionRecoveryNotice(result, item.id));
    } catch (cause) {
      setError(errorMessage(cause));
    } finally {
      setBusy("");
    }
  }

  async function forgetItem(item: ContinuityItem) {
    const current = currentVersion(item);
    if (!current || !etag || busy) return;
    setBusy("forget");
    setError("");
    setNotice("");
    try {
      const result = await forgetPassportItemAndReadBack({
        item,
        etag,
        storeID,
        revision,
      });
      const { loaded } = result;
      setItems(loaded.snapshot.items);
      setStoreID(loaded.snapshot.store_id);
      setRevision(loaded.snapshot.revision);
      setEtag(loaded.etag);
      setForgetID("");
      setNotice(passportForgetRecoveryNotice(result));
    } catch (cause) {
      setError(errorMessage(cause));
    } finally {
      setBusy("");
    }
  }

  async function previewSourceForget() {
    if (!selectedSource || busy) return;
    setBusy("source-preview");
    setError("");
    setNotice("");
    try {
      setSourceForgetPreview(await previewPassportSourceForget(selectedSource));
    } catch (cause) {
      setError(errorMessage(cause));
    } finally {
      setBusy("");
    }
  }

  async function confirmSourceForget() {
    if (!sourceForgetPreview || !selectedSource || busy || !sourceForgetPreview.preview.safe_to_forget) return;
    const { preview: expected, etag: previewETag } = sourceForgetPreview;
    setBusy("source-forget");
    setError("");
    setNotice("");
    try {
      const { response, workspace } = await confirmPassportSourceForgetAndReadBack({ preview: expected, etag: previewETag });
      setSourceForgetPreview(null);
      setStatus(workspace.status);
      setSources(workspace.sources);
      setSourceCapability(workspace.sourceCapability);
      setItems(workspace.snapshot.items);
      setStoreID(workspace.snapshot.store_id);
      setRevision(workspace.snapshot.revision);
      setEtag(workspace.etag);
      setSourceRef(workspace.sources[0]?.source_ref ?? "");
      setDetail(null);
      setNotice(`Removed the selected source and its exclusively derived context from the active BHG store at revision ${response.result.revision}. Gmail was not changed; unmanaged backups and secure erasure are not verified.`);
    } catch (cause) {
      setError(errorMessage(cause));
    } finally {
      setBusy("");
    }
  }

  return (
    <section className="bhg-passport-data" aria-labelledby="passport-data-title">
      <header className="bhg-passport-data__header">
        <div><span className="wb-overline">PASSPORT · PRIVATE DATA</span><h2 id="passport-data-title">Your reviewed context</h2><p>Save a selected Gmail passage with your own wording, then inspect, correct, or forget it from the owner-only Passport store.</p></div>
        <div className={`bhg-passport-data__state is-${workspaceState}`} role="status">{workspaceState === "ready" ? "PROTECTED STORE AVAILABLE" : workspaceState === "checking" ? "CHECKING ACCESS" : workspaceState === "owner_required" ? "OWNER VERIFICATION REQUIRED" : "PRIVATE STORE UNAVAILABLE"}</div>
      </header>

      {workspaceState === "checking" && <p className="bhg-passport-data__notice" role="status">Checking owner session and protected Passport state…</p>}
      {workspaceState === "owner_required" && <div className="bhg-passport-data__gate"><p>Verify the owner in Gmail source review first. Passport data stays closed until BHG has a current service-owned owner session.</p><button className="wb-button primary" type="button" onClick={onOpenGmail}>Open owner verification</button></div>}
      {workspaceState === "unavailable" && <div className="bhg-passport-data__gate">
        <strong>{status?.storage.state.replaceAll("-", " ") ?? "Protected storage unavailable"}</strong>
        <p>{error || status?.storage.reason || "The service-owned protected store is not configured. BHG did not read or save personal context."}</p>
        <dl><div><dt>Real Gmail context</dt><dd>{status?.storage.real_data_import_allowed ? "available" : "blocked"}</dd></div><div><dt>Restart recovery</dt><dd>{status?.restart_recovery ?? "unavailable"}</dd></div><div><dt>Managed backup scope</dt><dd>{status?.source_backups_managed ? "qualified" : "not verified"}</dd></div></dl>
        <button className="wb-button secondary" type="button" onClick={() => void refresh()}>Check again</button>
      </div>}

      {workspaceState === "ready" && <>
        <p className="bhg-passport-data__boundary">Selected messages remain inside BHG. Saving context does not send content to Gmail or PayPal. Local-model review is a separate opt-in step; email text remains untrusted evidence and never grants permission.</p>
        {modelAssistance && <section className="bhg-passport-data__model-review" aria-label="Model proposal review">
          <div><span className="wb-overline">OWNER REVIEW REQUIRED</span><strong>{modelAssistance.modelName}</strong><small>Model digest {modelAssistance.modelDigest} · qualification {modelAssistance.modelQualificationStatus}</small></div>
          <p>This untrusted proposal is only a starting point. Review the exact Gmail message passage, edit or keep the wording, then explicitly save it as your own context. An unqualified model result cannot authorize or populate a PayPal draft.</p>
          <blockquote>{modelAssistance.quote}</blockquote>
          <button className="wb-button secondary" type="button" disabled={!!busy} onClick={() => { setModelAssistance(null); setTitle(""); setBody(""); setSelection(null); onModelReviewDraftConsumed?.(); setNotice("Discarded the model-assisted draft. No Passport context was saved."); }}>Discard model draft</button>
        </section>}
        <PassportGmailSourceCapabilityNotice capability={sourceCapability} />
        <PassportMailboxConnectionNotice realMailboxConnected={status?.real_mailbox_connected ?? false} sourceCapability={sourceCapability} />
        {sources.length === 0 ? <div className="bhg-passport-data__empty"><p>No imported Gmail sources are available in the protected store.</p><button className="wb-button secondary" type="button" onClick={onOpenGmail}>Open Gmail source review</button></div> : <div className="bhg-passport-data__source-flow">
          <label htmlFor="passport-gmail-source">Imported source</label>
          <select id="passport-gmail-source" value={sourceRef} disabled={!!busy} onChange={(event) => { setSourceRef(event.target.value); setSelection(null); setNotice(""); }}>
            {sources.map((source) => <option key={source.source_ref} value={source.source_ref}>{new Date(source.retrieved_at).toLocaleString()} · {source.message_count} message{source.message_count === 1 ? "" : "s"} · {source.byte_length.toLocaleString()} bytes</option>)}
          </select>
          {selectedSource && <p className="bhg-passport-data__digest">Source SHA-256 · <code>{selectedSource.sha256}</code></p>}
          {selectedSource && <button className="wb-button secondary is-danger" type="button" disabled={!!busy} onClick={() => void previewSourceForget()}>{busy === "source-preview" ? "Checking affected context…" : "Review source deletion"}</button>}
          {sourceForgetPreview && sourceForgetPreview.preview.source_ref === selectedSource?.source_ref && <section className="bhg-passport-data__source-forget" aria-labelledby="passport-source-forget-title">
            <header><div><span className="wb-overline">REVIEW BEFORE DELETION</span><h3 id="passport-source-forget-title">Forget this Gmail source?</h3></div><button className="wb-button secondary" type="button" disabled={!!busy} onClick={() => setSourceForgetPreview(null)}>Close</button></header>
            <p>Remove the retained BHG copy of this thread and the listed context items only if every saved version is derived exclusively from this source.</p>
            {sourceForgetPreview.preview.derived_context.length === 0 ? <p>No saved Passport context is linked to this source.</p> : <ul>{sourceForgetPreview.preview.derived_context.map((context) => <li key={context.item_id}><strong>{context.title}</strong><span>{context.version_count} saved version{context.version_count === 1 ? "" : "s"}</span><p>{context.body}</p></li>)}</ul>}
            {sourceForgetPreview.preview.blocking_context_item_ids.length > 0 && <p className="wb-alert warning">Deletion is blocked because {sourceForgetPreview.preview.blocking_context_item_ids.length} context item(s) also contain other or missing source provenance. Correct or separate those versions first.</p>}
            <p className="bhg-passport-data__fineprint">This never deletes the original Gmail message. Managed backup removal is not verified and secure erasure is not claimed.</p>
            <button className="wb-button secondary is-danger" type="button" disabled={!!busy || !sourceForgetPreview.preview.safe_to_forget} onClick={() => void confirmSourceForget()}>{busy === "source-forget" ? "Removing and verifying…" : "Confirm removal from BHG"}</button>
          </section>}
          {loadingDetail && <p role="status">Opening exact retained Gmail source…</p>}
          {detail && <>
            <label htmlFor="passport-gmail-message">Message</label>
            <select id="passport-gmail-message" value={messageRef} disabled={!!busy} onChange={(event) => { setMessageRef(event.target.value); setSelection(null); }}>
              {detail.thread.messages.map((message) => <option key={message.message_ref} value={message.message_ref}>{message.subject || "(no subject)"} · {message.from} · {new Date(message.date).toLocaleString()}</option>)}
            </select>
            {selectedMessage && <div className="bhg-passport-data__message">
              <p><strong>{selectedMessage.subject || "(no subject)"}</strong><span>{selectedMessage.from} · {new Date(selectedMessage.date).toLocaleString()}</span></p>
              <textarea ref={messageTextRef} aria-label="Select an exact message passage" value={selectedMessage.body_text} readOnly onSelect={updateSelection} onKeyUp={updateSelection} onMouseUp={updateSelection} />
              <small>Select one complete passage above. BHG verifies its UTF-8 byte range against the same retained message before saving.</small>
            </div>}
            {selection && <form className="bhg-passport-data__form" onSubmit={(event) => void saveContext(event)}>
              <blockquote><span>SELECTED MESSAGE BYTES {selection.startByte}–{selection.endByte}</span>{selection.quote}</blockquote>
              <label htmlFor="passport-context-title">Context title</label><input id="passport-context-title" maxLength={120} value={title} onChange={(event) => setTitle(event.target.value)} disabled={!!busy} required />
              <label htmlFor="passport-context-body">Your reviewed context</label><textarea id="passport-context-body" maxLength={8000} value={body} onChange={(event) => setBody(event.target.value)} disabled={!!busy} required />
              <p>This wording is saved as an owner-reviewed note linked to this exact source and message. BHG will read the item back before confirming.</p>
              <button className="wb-button primary" type="submit" disabled={!!busy || !title.trim() || !body.trim() || !etag}>{busy === "save" ? "Saving and verifying…" : "Save to Passport"}</button>
            </form>}
          </>}
        </div>}

        <section className="bhg-passport-data__saved" aria-labelledby="passport-saved-context-title">
          <header><div><span className="wb-overline">ACTIVE SESSION CONTEXT</span><h3 id="passport-saved-context-title">Saved to Passport</h3></div><button className="wb-button secondary" type="button" disabled={!!busy} onClick={() => void refresh()}>Refresh</button></header>
          {items.length === 0 ? <p>No reviewed context items are saved.</p> : items.map((item) => {
            const version = currentVersion(item);
            if (!version) return null;
            return <article className="bhg-passport-data__item" key={item.id}>
              <PassportSavedContextItemView item={item} actions={<>
                <button className="wb-button secondary" type="button" onClick={() => startEdit(item)} disabled={!!busy}>Correct</button>
                <button className="wb-button secondary is-danger" type="button" onClick={() => { setForgetID(item.id); setEditingID(""); }} disabled={!!busy}>Forget</button>
              </>} />
              {editingID === item.id && <form className="bhg-passport-data__edit" onSubmit={(event) => void saveCorrection(event, item)}><label htmlFor={`passport-edit-title-${item.id}`}>Correct title</label><input id={`passport-edit-title-${item.id}`} maxLength={120} value={editTitle} onChange={(event) => setEditTitle(event.target.value)} required /><label htmlFor={`passport-edit-body-${item.id}`}>Corrected context</label><textarea id={`passport-edit-body-${item.id}`} maxLength={8000} value={editBody} onChange={(event) => setEditBody(event.target.value)} required /><div><button className="wb-button primary" type="submit" disabled={!!busy}>{busy === "correct" ? "Saving correction…" : "Save correction"}</button><button className="wb-button secondary" type="button" disabled={!!busy} onClick={() => setEditingID("")}>Cancel</button></div></form>}
              {forgetID === item.id && <PassportForgetItemReview
                item={item}
                version={version}
                storeID={storeID}
                revision={revision}
                busy={!!busy}
                onConfirm={() => void forgetItem(item)}
                onCancel={() => setForgetID("")}
              />}
            </article>;
          })}
          <p className="bhg-passport-data__store-note">Store {storeID} · revision {revision} · {status?.restart_recovery}. This save/readback evidence is limited to the active session; durable restart recovery is not qualified. Export and full backup recovery are separate controls and remain unqualified.</p>
        </section>
        <section className="bhg-passport-data__saved" aria-labelledby="passport-capsule-launch-title">
          <header><div><span className="wb-overline">PORTABLE CONTEXT</span><h3 id="passport-capsule-launch-title">Review a BHG packet</h3></div><button className="wb-button secondary" type="button" aria-expanded={capsuleReviewOpen} onClick={() => setCapsuleReviewOpen((open) => !open)}>{capsuleReviewOpen ? "Close packet review" : "Inspect packet"}</button></header>
          <p>Open a local packet for strict validation and read-only review. Imported content is never adopted automatically.</p>
        </section>
        {capsuleReviewOpen && <Suspense fallback={<p className="bhg-passport-data__notice" role="status">Opening packet review…</p>}><PassportContextCapsuleReviewPanel /></Suspense>}
      </>}
      {error && workspaceState !== "unavailable" && <p className="wb-alert error" role="alert">{error}</p>}
      {notice && <p className="wb-alert success" role="status">{notice}</p>}
    </section>
  );
}
