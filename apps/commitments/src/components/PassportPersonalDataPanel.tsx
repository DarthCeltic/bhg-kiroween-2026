import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { findUniqueMessagePassage, selectedTextToUTF8Range, sha256UTF8, type GmailModelReviewDraft, type UTF8Selection } from "../personal-context-capture";
import { GmailPassportPassageReview, type GmailPassportSaveReceipt } from "./GmailPassportPassageReview";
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
type ContextMutation = { item: ContinuityItem; store_id: string; revision: number; readback_verified: boolean; replayed?: boolean };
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

type WorkspaceState = "checking" | "owner_required" | "unavailable" | "item_readback_required" | "ready";

type SourceForgetReview = {
  preview: SourceForgetPreview;
  etag: string;
  siblingSources: { source_ref: string; sha256: string }[];
  siblingContext: { item_id: string; sha256: string }[];
};
type SourceForgetRecovery =
  | { state: "receipt_verified"; response: SourceForgetResponse; workspace: Extract<PassportWorkspace, { state: "ready" }> }
  | { state: "absent_after_unknown_response" | "still_present_after_unknown_response"; response: null; workspace: Extract<PassportWorkspace, { state: "ready" }> };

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
    sourceListLimit: number | null;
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
      requestJSON<{ sources: GmailSourceSummary[]; limit?: number }>("/api/v1/gmail/sources?limit=100", { signal }, fetcher),
    ]);
    if (loadedResult.status === "rejected") throw loadedResult.reason;
    const loaded = loadedResult.value;
    let sources: GmailSourceSummary[] = [];
    let sourceListLimit: number | null = null;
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
      sourceListLimit = typeof sourceListResult.value.limit === "number" && Number.isSafeInteger(sourceListResult.value.limit)
        ? sourceListResult.value.limit : null;
      sourceCapability = { state: "available" };
    } else {
      sourceCapability = { state: "unavailable", reason: "BHG did not return a complete Gmail source list." };
    }
    return { state: "ready", status, sources, sourceCapability, sourceListLimit, snapshot: loaded.snapshot, etag: loaded.etag };
  } catch (cause) {
    if (cause instanceof PersonalDataError && cause.status === 401) return { state: "owner_required" };
    throw cause;
  }
}

export function commitPassportWorkspaceRefresh<T>(
  requestGeneration: number,
  currentGeneration: number,
  signal: AbortSignal | undefined,
  apply: () => T,
): T | undefined {
  if (requestGeneration !== currentGeneration || signal?.aborted) return undefined;
  return apply();
}

/** Submit a CAS-bound context mutation and require its immediate store receipt. */
export async function writePassportContextMutation(args: {
  path: string;
  method: "POST" | "PUT";
  etag: string;
  payload: Record<string, unknown>;
  storeID: string;
  expectedRevision: number;
  replayItemIDs?: readonly string[];
  idempotencyKey?: string;
  fetcher?: typeof fetch;
}): Promise<ContextMutation> {
  const response = await (args.fetcher ?? fetch)(args.path, {
    credentials: "same-origin",
    cache: "no-store",
    method: args.method,
    headers: { "Content-Type": "application/json", "If-Match": args.etag,
      ...(args.idempotencyKey ? { "Idempotency-Key": args.idempotencyKey } : {}) },
    body: JSON.stringify(args.payload),
  });
  const result = await readJSON<ContextMutation>(response);
  const replayed = args.method === "POST" && args.replayItemIDs !== undefined && response.status === 200 &&
    result.replayed === true && Number.isSafeInteger(result.revision) && result.revision >= 1 &&
    result.revision <= args.expectedRevision && isValidPassportItem(result.item) &&
    args.replayItemIDs.includes(result.item.id);
  if (!result.readback_verified || result.store_id !== args.storeID ||
    (!replayed && (result.replayed === true || result.revision !== args.expectedRevision + 1))) {
    throw new PersonalDataError("BHG did not verify this exact Passport mutation. Refresh the list before retrying.");
  }
  return result;
}

function sourceForgetCheckpoint(etag: string): { storeID: string; revision: number } | null {
  const match = /^"passport-(.+)-(0|[1-9][0-9]*)"$/u.exec(etag);
  if (!match || !isPassportReference(match[1])) return null;
  const revision = Number(match[2]);
  return Number.isSafeInteger(revision) ? { storeID: match[1], revision } : null;
}

function requireCompleteSourceForgetReadback(
  workspace: PassportWorkspace,
  review: Pick<SourceForgetReview, "etag">,
): asserts workspace is Extract<PassportWorkspace, { state: "ready" }> {
  const checkpoint = sourceForgetCheckpoint(review.etag);
  const current = workspace.state === "ready" ? sourceForgetCheckpoint(workspace.etag) : null;
  if (!checkpoint || workspace.state !== "ready" || workspace.sourceCapability.state !== "available" ||
    workspace.sourceListLimit !== 100 || workspace.sources.length >= 100 || !current ||
    current.storeID !== checkpoint.storeID || workspace.snapshot.store_id !== checkpoint.storeID ||
    current.revision !== workspace.snapshot.revision || current.revision < checkpoint.revision ||
    workspace.sources.some((source) => !isPassportReference(source?.source_ref) || !sha256Pattern.test(source?.sha256 ?? "")) ||
    new Set(workspace.sources.map((source) => source.source_ref)).size !== workspace.sources.length) {
    throw new PersonalDataError("Fresh Passport readback did not confirm a complete exact source index and store checkpoint. The outcome is unknown; no retry was sent.");
  }
}

function passportSourceRelatedItem(item: ContinuityItem, sourceRef: string): boolean {
  return item.versions.some((version) => version.provenance?.source_kind === "gmail" && version.provenance.source_ref === sourceRef);
}

function passportVersionMatchesGmailSource(version: ContinuityVersion, source: Pick<GmailSourceSummary, "source_ref" | "sha256">): boolean {
  const provenance = version.provenance;
  return provenance?.source_kind === "gmail" && provenance.source_id === source.source_ref &&
    provenance.source_ref === source.source_ref && provenance.source_sha256 === source.sha256;
}

function exactSourceForgetPreviewMatches(preview: SourceForgetPreview, items: ContinuityItem[]): boolean {
  const related = items.filter((item) => passportSourceRelatedItem(item, preview.source_ref));
  const expectedContexts = related.map((item) => {
    const current = currentVersion(item)!;
    return [item.id, current.title, current.body, item.versions.length];
  }).sort((left, right) => String(left[0]).localeCompare(String(right[0])));
  const actualContexts = preview.derived_context.map((item) =>
    [item.item_id, item.title, item.body, item.version_count]).sort((left, right) => String(left[0]).localeCompare(String(right[0])));
  const expectedBlockers = related.filter((item) => !item.versions.every((version) =>
    version.provenance?.source_kind === "gmail" && version.provenance.source_ref === preview.source_ref)).map((item) => item.id).sort();
  const actualBlockers = [...preview.blocking_context_item_ids].sort();
  return JSON.stringify(actualContexts) === JSON.stringify(expectedContexts) &&
    JSON.stringify(actualBlockers) === JSON.stringify(expectedBlockers) &&
    preview.safe_to_forget === (expectedBlockers.length === 0);
}

async function requireSiblingSourceForgetReadback(workspace: Extract<PassportWorkspace, { state: "ready" }>, review: SourceForgetReview): Promise<void> {
  const sources = new Map(workspace.sources.map((source) => [source.source_ref, source.sha256]));
  if (review.siblingSources.some((source) => sources.get(source.source_ref) !== source.sha256)) {
    throw new PersonalDataError("Fresh readback did not preserve every sibling Gmail source and digest. The exact deletion outcome is unknown; no retry was sent.");
  }
  const items = new Map(workspace.snapshot.items.map((item) => [item.id, item]));
  for (const sibling of review.siblingContext) {
    const item = items.get(sibling.item_id);
    if (!item || await sha256UTF8(JSON.stringify(item)) !== sibling.sha256) {
      throw new PersonalDataError("Fresh readback did not preserve every sibling Passport item and version. The exact deletion outcome is unknown; no retry was sent.");
    }
  }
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
  if (preview.source_ref !== source.source_ref || preview.source_sha256 !== source.sha256 || !sourceForgetCheckpoint(etag) ||
    preview.provider_message_deleted !== false || preview.backup_claim !== "not_managed_or_verified" || preview.erasure_claim !== "not_securely_erased" ||
    !Array.isArray(preview.derived_context) || !Array.isArray(preview.blocking_context_item_ids) ||
    typeof preview.safe_to_forget !== "boolean" ||
    preview.derived_context.some((item) => !isRecord(item) || !isPassportReference(item.item_id) ||
      !isPassportText(item.title, 120) || !isPassportText(item.body, 8000) ||
      !Number.isSafeInteger(item.version_count) || item.version_count < 1) ||
    preview.blocking_context_item_ids.some((itemID) => !isPassportReference(itemID))) {
    throw new PersonalDataError("The deletion preview did not match the selected source and current Passport revision.");
  }
  const workspace = await loadPassportWorkspace(fetcher);
  requireCompleteSourceForgetReadback(workspace, { etag });
  if (workspace.etag !== etag ||
    !workspace.sources.some((candidate) => candidate.source_ref === source.source_ref && candidate.sha256 === source.sha256) ||
    !exactSourceForgetPreviewMatches(preview, workspace.snapshot.items)) {
    throw new PersonalDataError("The deletion preview did not match a fresh exact source, derived-item list, and Passport checkpoint. Reopen it before confirming.");
  }
  const siblingContext = await Promise.all(workspace.snapshot.items.filter((item) =>
    !passportSourceRelatedItem(item, source.source_ref)).map(async (item) => ({
    item_id: item.id, sha256: await sha256UTF8(JSON.stringify(item)),
  })));
  return {
    preview, etag,
    siblingSources: workspace.sources.filter((candidate) => candidate.source_ref !== source.source_ref).map((candidate) => ({
      source_ref: candidate.source_ref, sha256: candidate.sha256,
    })),
    siblingContext,
  };
}

/** Reconcile an uncertain source removal with only owner-authorized GETs. */
export async function reconcilePassportSourceForget(
  review: SourceForgetReview,
  fetcher: typeof fetch = fetch,
): Promise<Extract<SourceForgetRecovery, { state: "absent_after_unknown_response" | "still_present_after_unknown_response" }>> {
  let workspace: PassportWorkspace;
  try {
    workspace = await loadPassportWorkspace(fetcher);
  } catch {
    throw new PersonalDataError("The exact source-forget outcome is unknown because fresh Passport readback is unavailable. No retry was sent; recheck the same source and store checkpoint.");
  }
  requireCompleteSourceForgetReadback(workspace, review);
  await requireSiblingSourceForgetReadback(workspace, review);
  const source = workspace.sources.find((candidate) => candidate.source_ref === review.preview.source_ref);
  if (source) {
    if (source.sha256 !== review.preview.source_sha256) {
      throw new PersonalDataError("The exact source-forget outcome is unknown because the source reference now has a different digest. No retry was sent.");
    }
    return { state: "still_present_after_unknown_response", response: null, workspace };
  }
  const checkpoint = sourceForgetCheckpoint(review.etag)!;
  const expectedIDs = new Set(review.preview.derived_context.map((item) => item.item_id));
  if (workspace.snapshot.revision <= checkpoint.revision || workspace.snapshot.items.some((item) =>
    expectedIDs.has(item.id) || item.versions.some((version) =>
      version.provenance?.source_kind === "gmail" && version.provenance.source_ref === review.preview.source_ref))) {
    throw new PersonalDataError("The exact source-forget outcome is unknown because absence lacks a newer complete source and context checkpoint. No retry was sent.");
  }
  return { state: "absent_after_unknown_response", response: null, workspace };
}

/** Confirm exact source removal, then re-read the authorized workspace and verify absence. */
export async function confirmPassportSourceForgetAndReadBack(
  review: SourceForgetReview,
  fetcher: typeof fetch = fetch,
): Promise<SourceForgetRecovery> {
  const { preview } = review;
  if (!preview.safe_to_forget) throw new PersonalDataError("This source cannot be forgotten until every provenance blocker is resolved.");
  const checkpoint = sourceForgetCheckpoint(review.etag);
  if (!checkpoint || checkpoint.revision >= Number.MAX_SAFE_INTEGER) {
    throw new PersonalDataError("The exact source-forget store checkpoint is invalid. Reopen the deletion preview before confirming.");
  }
  let response: SourceForgetResponse;
  try {
    response = await requestJSON<SourceForgetResponse>(`/api/v1/passport/gmail-sources/${encodeURIComponent(preview.source_ref)}/forget`, {
      method: "POST",
      headers: { "If-Match": review.etag },
      body: JSON.stringify({
        source_sha256: preview.source_sha256,
        expected_context_item_ids: preview.derived_context.map((item) => item.item_id),
        confirm_exact_deletion: true,
      }),
    }, fetcher);
  } catch (cause) {
    if (cause instanceof PersonalDataError && cause.status !== undefined && cause.status >= 400 && cause.status < 500) throw cause;
    return reconcilePassportSourceForget(review, fetcher);
  }
  const expectedIDs = preview.derived_context.map((item) => item.item_id).sort();
  const removedIDs = Array.isArray(response.removed_context) ? response.removed_context.map((item) => item.item_id).sort() : [];
  if (!response.result || !response.readback_verified || response.result.source_ref !== preview.source_ref || !response.result.source_removed ||
    !response.result.source_absent_from_active_store || response.result.provider_message_deleted !== false ||
    response.result.scope !== "active_store_only" || response.result.backup_claim !== "not_managed_or_verified" ||
    response.result.erasure_claim !== "not_securely_erased" || response.result.revision !== checkpoint.revision + 1 ||
    response.result.continuity_items_removed !== expectedIDs.length || !Array.isArray(response.removed_context) ||
    response.removed_context.length !== expectedIDs.length ||
    !removedIDs.every((id) => typeof id === "string" && isPassportReference(id)) || expectedIDs.join("\n") !== removedIDs.join("\n")) {
    throw new PersonalDataError("BHG did not verify removal of this exact source from the active store. The outcome is unknown; no retry was sent.");
  }

  let workspace: PassportWorkspace;
  try {
    workspace = await loadPassportWorkspace(fetcher);
  } catch {
    throw new PersonalDataError("Fresh Passport readback did not confirm the exact source removal. The outcome is unknown; no retry was sent.");
  }
  requireCompleteSourceForgetReadback(workspace, review);
  await requireSiblingSourceForgetReadback(workspace, review);
  if (workspace.snapshot.revision !== response.result.revision ||
    workspace.sources.some((source) => source.source_ref === preview.source_ref) ||
    workspace.snapshot.items.some((item) => expectedIDs.includes(item.id))) {
    throw new PersonalDataError("Fresh Passport readback did not confirm the exact source and derived items are absent from the active store. The outcome is unknown; no retry was sent.");
  }
  return { state: "receipt_verified", response, workspace };
}

export function passportSourceForgetRecoveryNotice(result: SourceForgetRecovery, review: SourceForgetReview): string {
  const siblings = `${review.siblingSources.length} sibling source(s) and ${review.siblingContext.length} sibling context item(s)`;
  if (result.state === "receipt_verified") {
    return `Removed the selected source and its exclusively derived context from the active BHG store at revision ${result.response.result.revision}; fresh readback preserved ${siblings}. Gmail was not changed; unmanaged backups and secure erasure are not verified.`;
  }
  if (result.state === "absent_after_unknown_response") {
    return `The source-forget result was uncertain, but a fresh exact read shows source ${review.preview.source_ref} and its exclusively derived context absent from the active BHG store at revision ${result.workspace.snapshot.revision}; ${siblings} were preserved. No retry was sent. This does not identify which operation removed them, change Gmail, or prove secure erasure.`;
  }
  return `The source-forget result was uncertain. A fresh exact read still shows source ${review.preview.source_ref} at revision ${result.workspace.snapshot.revision}; ${siblings} were preserved. No retry was sent; review a new deletion preview before deciding. Gmail was not changed.`;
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

export function passportGmailSaveNotice(replayed: boolean, modelReviewed: boolean): string {
  if (replayed) {
    return "Previously saved exact Passport item and Gmail source citation verified by a fresh readback. No new item or revision was created. Real Gmail import still requires protected-vault qualification and explicit owner consent.";
  }
  return modelReviewed
    ? "Saved the owner-reviewed model-assisted context to the protected Passport store. Its source and model digest are retained; the model remains unqualified and this is not PayPal authority."
    : "Saved to the protected Passport store and verified by a fresh readback. The Gmail source remains unchanged.";
}

type PassportModelSaveInput = {
  source: GmailSourceSummary;
  detail: GmailSourceDetail;
  message: GmailMessage;
  selection: UTF8Selection;
  draft: GmailModelReviewDraft;
  title: string;
  body: string;
  storeID: string;
  revision: number;
  etag: string;
  acceptedIdentity?: string;
  fetcher?: typeof fetch;
};

type PassportModelSaveMarker = {
  version: 1;
  storeID: string;
  beforeRevision: number;
  requestSHA256: string;
  sourceSHA256: string;
  messageSHA256: string;
  quoteSHA256: string;
  modelDigest: string;
};

type PassportModelMarkerState =
  | { state: "none" }
  | { state: "ready"; marker: PassportModelSaveMarker }
  | { state: "invalid" };

type PassportModelSaveResult =
  | { state: "unknown" }
  | { state: "observed_exact_item"; item: ContinuityItem; loaded: { snapshot: PassportItems; etag: string } };

type ModelMarkerStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;
const passportModelMarkerKey = "bhg.passport.model-save-pending.v1";
const maxPassportModelMarkerBytes = 1024;

function defaultModelMarkerStorage(): ModelMarkerStorage {
  if (typeof window === "undefined") {
    const values = new Map<string, string>();
    return {
      getItem: (key) => values.get(key) ?? null,
      setItem: (key, value) => { values.set(key, value); },
      removeItem: (key) => { values.delete(key); },
    };
  }
  try { return window.sessionStorage; } catch {
    return {
      getItem: () => { throw new Error("Passport recovery storage unavailable"); },
      setItem: () => { throw new Error("Passport recovery storage unavailable"); },
      removeItem: () => { throw new Error("Passport recovery storage unavailable"); },
    };
  }
}

function readModelMarker(storage: ModelMarkerStorage): PassportModelMarkerState {
  let serialized: string | null;
  try { serialized = storage.getItem(passportModelMarkerKey); } catch { return { state: "invalid" }; }
  if (serialized === null) return { state: "none" };
  if (new TextEncoder().encode(serialized).byteLength > maxPassportModelMarkerBytes) return { state: "invalid" };
  try {
    const value: unknown = JSON.parse(serialized);
    if (isRecord(value) && Object.keys(value).length === 8 && value.version === 1 &&
      isPassportReference(value.storeID) && Number.isSafeInteger(value.beforeRevision) &&
      (value.beforeRevision as number) >= 0 &&
      [value.requestSHA256, value.sourceSHA256, value.messageSHA256, value.quoteSHA256, value.modelDigest]
        .every((digest) => typeof digest === "string" && sha256Pattern.test(digest))) {
      return { state: "ready", marker: value as PassportModelSaveMarker };
    }
  } catch { /* A damaged marker blocks another create. */ }
  return { state: "invalid" };
}

/** Exact owner acceptance is bound to the displayed source, proposal, passage, wording, and store checkpoint. */
export function passportModelReviewIdentity(input: PassportModelSaveInput): string {
  if (!input.source?.source_ref || !input.message?.message_ref || !input.selection?.quote ||
    !input.draft?.grantID || !input.title.trim() || !input.body.trim() || !input.storeID || !input.etag) return "";
  return JSON.stringify([
    input.storeID, input.revision, input.etag, input.source.source_ref, input.source.sha256,
    input.detail.source.source_ref, input.detail.source.sha256, input.detail.thread.source_ref, input.detail.thread.sha256,
    input.message.message_ref, input.message.body_text, input.selection.startByte, input.selection.endByte, input.selection.quote,
    input.draft.sourceRef, input.draft.sourceSHA256, input.draft.grantID, input.draft.modelName, input.draft.modelDigest,
    input.draft.predicate, input.draft.proposedValue, input.draft.quote, input.title.trim(), input.body.trim(),
  ]);
}

async function modelSaveExpectation(input: PassportModelSaveInput) {
  const { source, detail, message, selection, draft } = input;
  const matches = detail.thread.messages.filter((candidate) => candidate.message_ref === message.message_ref);
  if (!isPassportReference(source.source_ref) || !sha256Pattern.test(source.sha256) ||
    detail.source.source_ref !== source.source_ref || detail.source.sha256 !== source.sha256 ||
    detail.thread.source_ref !== source.source_ref || detail.thread.sha256 !== source.sha256 ||
    matches.length !== 1 || matches[0].body_text !== message.body_text ||
    draft.sourceRef !== source.source_ref || draft.sourceSHA256 !== source.sha256 ||
    draft.quote !== selection.quote || draft.modelQualificationStatus !== "not_qualified" ||
    !isPassportReference(draft.grantID) || !isPassportReference(draft.modelName) || !sha256Pattern.test(draft.modelDigest) ||
    !isPassportText(input.title.trim(), 120) || !isPassportText(input.body.trim(), 8000) ||
    !Number.isSafeInteger(selection.startByte) || !Number.isSafeInteger(selection.endByte) ||
    selection.startByte < 0 || selection.endByte <= selection.startByte) {
    throw new PersonalDataError("The exact model proposal, source, passage, or owner wording changed. No Passport create was sent.");
  }
  const bytes = new TextEncoder().encode(message.body_text);
  let selected = "";
  try { selected = new TextDecoder("utf-8", { fatal: true }).decode(bytes.slice(selection.startByte, selection.endByte)); } catch { /* Not a complete UTF-8 passage. */ }
  if (new TextDecoder("utf-8", { fatal: true }).decode(bytes) !== message.body_text ||
    selection.endByte > bytes.byteLength || selected !== selection.quote) {
    throw new PersonalDataError("The selected model citation no longer matches complete message bytes. No Passport create was sent.");
  }
  return {
    title: input.title.trim(), body: input.body.trim(), source, message, selection,
    messageSHA256: await sha256UTF8(message.body_text), quoteSHA256: await sha256UTF8(selection.quote),
    captureMode: "model_reviewed", modelName: draft.modelName, modelDigest: draft.modelDigest,
    modelQualificationStatus: "not_qualified", reviewState: input.title.trim() === titleFromPredicate(draft.predicate) &&
      input.body.trim() === draft.proposedValue ? "owner_reviewed" : "owner_corrected",
  };
}

async function modelSaveMarker(input: PassportModelSaveInput, expected: Awaited<ReturnType<typeof modelSaveExpectation>>,
  storeID: string, beforeRevision: number): Promise<PassportModelSaveMarker> {
  const requestSHA256 = await sha256UTF8(JSON.stringify([
    "bhg/passport/model-reviewed-create/v1", storeID, beforeRevision,
    expected.source.source_ref, expected.source.sha256, expected.message.message_ref,
    expected.messageSHA256, expected.selection.startByte, expected.selection.endByte, expected.quoteSHA256,
    expected.title, expected.body, input.draft.grantID, input.draft.modelName, input.draft.modelDigest,
    titleFromPredicate(input.draft.predicate), input.draft.proposedValue,
  ]));
  return { version: 1, storeID, beforeRevision, requestSHA256, sourceSHA256: expected.source.sha256,
    messageSHA256: expected.messageSHA256, quoteSHA256: expected.quoteSHA256, modelDigest: input.draft.modelDigest };
}

function exactModelReadback(item: ContinuityItem, expected: Awaited<ReturnType<typeof modelSaveExpectation>>): boolean {
  return item.kind === "note" && item.versions.length === 1 && item.versions[0].number === 1 &&
    passportItemReadbackMatches(item, expected);
}

async function requireModelSaveAccess(fetcher: typeof fetch): Promise<void> {
  const owner = await requestJSON<{ verified: boolean }>("/api/v1/owner-session/status", {}, fetcher);
  if (owner.verified !== true) throw new PersonalDataError("Verify the owner session before model-assisted Passport review.", 401);
  const status = await requestJSON<PassportStatus>("/api/v1/passport/data/status", {}, fetcher);
  if (!status.configured || !status.context_available || status.storage?.locked !== false ||
    status.storage?.real_data_import_allowed !== true) {
    throw new PersonalDataError("The qualified Passport store is unavailable for model-assisted review.", 503);
  }
}

/** The marker blocks another model-reviewed POST across remount; the server does not yet journal this capture mode. */
export class PassportModelSaveSession {
  private inFlight = false;

  constructor(private readonly storage: ModelMarkerStorage = defaultModelMarkerStorage()) {}

  markerState(): PassportModelMarkerState { return readModelMarker(this.storage); }

  private persist(marker: PassportModelSaveMarker): void {
    if (this.markerState().state !== "none") throw new PersonalDataError("A model-assisted Passport save outcome is pending; no second POST was sent.");
    const serialized = JSON.stringify(marker);
    if (new TextEncoder().encode(serialized).byteLength > maxPassportModelMarkerBytes) {
      throw new PersonalDataError("The exact model save fingerprint exceeded the session bound. No POST was sent.");
    }
    try { this.storage.setItem(passportModelMarkerKey, serialized); } catch {
      throw new PersonalDataError("BHG could not retain the model save fingerprint. No POST was sent.");
    }
    const retained = this.markerState();
    if (retained.state !== "ready" || retained.marker.requestSHA256 !== marker.requestSHA256) {
      throw new PersonalDataError("BHG could not verify the model save fingerprint. No POST was sent.");
    }
  }

  private clear(marker: PassportModelSaveMarker): void {
    const retained = this.markerState();
    if (retained.state === "ready" && retained.marker.requestSHA256 === marker.requestSHA256) {
      try { this.storage.removeItem(passportModelMarkerKey); } catch { /* Remain locked if session storage fails. */ }
    }
  }

  async save(input: PassportModelSaveInput): Promise<{ item: ContinuityItem; loaded: { snapshot: PassportItems; etag: string } }> {
    if (this.inFlight || this.markerState().state !== "none") {
      throw new PersonalDataError("A model-assisted Passport save outcome is pending or unknown; no second POST was sent.");
    }
    if (!input.acceptedIdentity || input.acceptedIdentity !== passportModelReviewIdentity(input)) {
      throw new PersonalDataError("Exact owner acceptance is required before model-assisted Passport save. No POST was sent.");
    }
    this.inFlight = true;
    try {
      const expected = await modelSaveExpectation(input);
      const fetcher = input.fetcher ?? fetch;
      await requireModelSaveAccess(fetcher);
      const before = await loadPassportContextItems(fetcher);
      if (before.snapshot.store_id !== input.storeID || before.snapshot.revision !== input.revision ||
        before.etag !== input.etag || before.etag !== `"passport-${input.storeID}-${input.revision}"` ||
        before.snapshot.items.some((item) => exactModelReadback(item, expected))) {
        throw new PersonalDataError("Passport changed or already contains this exact model-reviewed item. Reopen the current review; no POST was sent.");
      }
      const marker = await modelSaveMarker(input, expected, before.snapshot.store_id, before.snapshot.revision);
      this.persist(marker);
      try {
        const mutation = await writePassportContextMutation({
          path: `/api/v1/passport/context/gmail/${encodeURIComponent(input.source.source_ref)}/${encodeURIComponent(input.message.message_ref)}`,
          method: "POST", etag: before.etag, storeID: before.snapshot.store_id,
          expectedRevision: before.snapshot.revision, idempotencyKey: marker.requestSHA256,
          payload: {
            title: expected.title, body: expected.body, start_byte: input.selection.startByte,
            end_byte: input.selection.endByte, quote: input.selection.quote, confirm_exact_passage: true,
            capture_mode: "model_reviewed", model_grant_id: input.draft.grantID,
            model_name: input.draft.modelName, model_digest: input.draft.modelDigest,
            model_proposed_title: titleFromPredicate(input.draft.predicate), model_proposed_body: input.draft.proposedValue,
          }, fetcher,
        });
        const loaded = await loadPassportContextItems(fetcher);
        const matches = loaded.snapshot.items.filter((item) => exactModelReadback(item, expected));
        if (!exactModelReadback(mutation.item, expected) || mutation.item.id !== matches[0]?.id ||
          loaded.snapshot.store_id !== marker.storeID || loaded.snapshot.revision !== marker.beforeRevision + 1 ||
          loaded.etag !== `"passport-${loaded.snapshot.store_id}-${loaded.snapshot.revision}"` || matches.length !== 1) {
          throw new Error("Exact model-reviewed Passport readback was not confirmed.");
        }
        this.clear(marker);
        if (this.markerState().state !== "none") throw new Error("The model save marker could not be cleared.");
        return { item: matches[0], loaded };
      } catch {
        throw new PersonalDataError("Model-assisted Passport save outcome is unknown. Read exact status; no second POST was sent.");
      }
    } finally {
      this.inFlight = false;
    }
  }

  async recheck(input: PassportModelSaveInput): Promise<PassportModelSaveResult> {
    if (this.inFlight) return { state: "unknown" };
    const pending = this.markerState();
    if (pending.state !== "ready") return { state: "unknown" };
    this.inFlight = true;
    try {
      const expected = await modelSaveExpectation(input);
      const marker = await modelSaveMarker(input, expected, pending.marker.storeID, pending.marker.beforeRevision);
      if (JSON.stringify(marker) !== JSON.stringify(pending.marker)) return { state: "unknown" };
      const fetcher = input.fetcher ?? fetch;
      await requireModelSaveAccess(fetcher);
      const loaded = await loadPassportContextItems(fetcher);
      const matches = loaded.snapshot.items.filter((item) => exactModelReadback(item, expected));
      if (loaded.snapshot.store_id !== marker.storeID || loaded.snapshot.revision !== marker.beforeRevision + 1 ||
        loaded.etag !== `"passport-${loaded.snapshot.store_id}-${loaded.snapshot.revision}"` || matches.length !== 1) {
        return { state: "unknown" };
      }
      this.clear(marker);
      if (this.markerState().state !== "none") return { state: "unknown" };
      return { state: "observed_exact_item", item: matches[0], loaded };
    } finally {
      this.inFlight = false;
    }
  }
}

function titleFromPredicate(predicate: string): string {
  const words = predicate.replace(/[_-]+/gu, " ").trim();
  return words ? words[0].toUpperCase() + words.slice(1) : "Reviewed source context";
}

function passportCorrectionReviewIdentity(item: ContinuityItem, storeID: string, revision: number, etag: string, title: string, body: string): string {
  const version = currentVersion(item);
  if (!version || !storeID || !etag || !title.trim() || !body.trim()) return "";
  return JSON.stringify([storeID, revision, etag, item.id, version, title.trim(), body.trim()]);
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

export function PassportSelectedGmailSourceContext({ source, items }: { source: GmailSourceSummary; items: ContinuityItem[] }) {
  const related = items.filter((item) => passportSourceRelatedItem(item, source.source_ref));
  return <section className="bhg-passport-data__source-context" aria-label="Passport context linked to selected Gmail source">
    <h4>Passport context linked to this source</h4>
    <p>Source <code>{source.source_ref}</code> · SHA-256 <code>{source.sha256}</code>. This is the retained BHG copy; the Gmail message is unchanged.</p>
    {related.length === 0 && <p>No Passport item currently cites this selected source.</p>}
    {related.map((item) => {
      const version = currentVersion(item);
      const exact = !!version && passportVersionMatchesGmailSource(version, source);
      return <article key={item.id}>
        <p>Item <code>{item.id}</code> · version {version?.number ?? "unavailable"} · {version?.title ?? "Source citation unavailable"}</p>
        {exact && version?.provenance ? <PassportProvenanceFields provenance={version.provenance} />
          : <p role="alert">The current item citation does not match this source and digest. Refresh Passport before reviewing a scoped deletion.</p>}
      </article>;
    })}
  </section>;
}

export function PassportMailboxConnectionNotice({ realMailboxConnected, sourceCapability }: {
  realMailboxConnected: boolean;
  sourceCapability: GmailSourceCapability;
}) {
  if (sourceCapability.state !== "available" || realMailboxConnected) return null;
  return <p className="bhg-passport-data__notice" role="status">No Gmail account is connected. Any retained BHG sources and saved Passport citations remain reviewable under the current owner and protected-store gates. Reconnect only to read new Gmail messages or import a new bounded selection.</p>;
}

export function PassportOwnerSelectedGmailSave({ source, detail, message, ownerVerified, storageAllowed, onSaveVerified }: {
  source: GmailSourceSummary;
  detail: GmailSourceDetail;
  message: GmailMessage;
  ownerVerified: boolean;
  storageAllowed: boolean;
  onSaveVerified: (receipt: GmailPassportSaveReceipt) => void;
}) {
  const matchingMessages = detail.thread.messages.filter((candidate) => candidate.message_ref === message.message_ref);
  const exactSource = detail.source.source_ref === source.source_ref && detail.source.sha256 === source.sha256 &&
    detail.thread.source_ref === source.source_ref && detail.thread.sha256 === source.sha256 &&
    matchingMessages.length === 1 && matchingMessages[0].body_text === message.body_text;
  return <GmailPassportPassageReview
    source={source} message={message} ownerVerified={ownerVerified}
    sourceReadAllowed={exactSource} passportSaveAllowed={ownerVerified && storageAllowed && exactSource}
    onSaveVerified={onSaveVerified}
  />;
}

export function PassportModelSavePendingNotice({ marker, revealScope, canRecheck, busy, onRecheck }: {
  marker: Exclude<PassportModelMarkerState, { state: "none" }>;
  revealScope: boolean;
  canRecheck: boolean;
  busy: boolean;
  onRecheck: () => void;
}) {
  return <section className="bhg-passport-data__notice" role="alert" aria-label="Model-assisted Passport save outcome unknown">
    <strong>Model-assisted Passport save outcome unknown.</strong>
    <p>No second create POST is allowed in this browser session. Read-only reconciliation requires the original exact owner wording, source passage, model identity, and store checkpoint. The server does not yet journal model-reviewed creates for durable replay.</p>
    {!revealScope ? <p>Verify the owner and reopen the protected Passport workspace before source or model digests can be reviewed.</p> : marker.state === "ready" ? <>
      <p>Protected store <code>{marker.marker.storeID}</code> at revision {marker.marker.beforeRevision}; request SHA-256 <code>{marker.marker.requestSHA256}</code>.</p>
      <p>Source SHA-256 <code>{marker.marker.sourceSHA256}</code> · message SHA-256 <code>{marker.marker.messageSHA256}</code> · quote SHA-256 <code>{marker.marker.quoteSHA256}</code> · model SHA-256 <code>{marker.marker.modelDigest}</code>.</p>
      <button className="wb-button secondary" type="button" disabled={!canRecheck || busy} onClick={onRecheck}>Read exact Passport status</button>
      {!canRecheck && <p>Reopen the original model proposal and exact selected passage to run a GET-only status check. No model or Gmail call is made by this control.</p>}
    </> : <p>The bounded browser fingerprint is unavailable or invalid. New model-assisted creates remain locked; inspect the protected Passport list with the owner session.</p>}
  </section>;
}

export function PassportModelSaveAcceptance({ accepted, canAccept, busy, onAccept }: {
  accepted: boolean;
  canAccept: boolean;
  busy: boolean;
  onAccept: (accepted: boolean) => void;
}) {
  return <>
    <label><input type="checkbox" checked={accepted} onChange={(event) => onAccept(event.target.checked)}
      disabled={busy || !canAccept} />I accept this exact source passage, model identity, and final owner wording for one Passport note.</label>
    <button className="wb-button primary" type="submit" disabled={busy || !canAccept || !accepted}>{busy ? "Saving and verifying…" : "Save accepted model review to Passport"}</button>
  </>;
}

export function PassportSourceForgetPendingReview({ review, busy, onRecheck }: {
  review: SourceForgetReview;
  busy: boolean;
  onRecheck: () => void;
}) {
  return <section className="bhg-passport-data__source-forget" aria-label="Uncertain Gmail source removal" role="alert">
    <h3>Source removal needs readback</h3>
    <p>The result of the exact active-store deletion is uncertain. No deletion retry is available until a fresh read resolves this source and Passport checkpoint.</p>
    <p>Source <code>{review.preview.source_ref}</code> · SHA-256 <code>{review.preview.source_sha256}</code> · review checkpoint <code>{review.etag}</code></p>
    <button className="wb-button secondary" type="button" onClick={onRecheck} disabled={busy}>{busy ? "Checking exact source removal…" : "Recheck exact source removal"}</button>
  </section>;
}

export function canConfirmPassportSourceForget(
  review: SourceForgetReview | null,
  pending: SourceForgetReview | null,
  selectedSource: GmailSourceSummary | undefined,
  busy: boolean,
  currentEtag: string,
  items: ContinuityItem[],
): boolean {
  return review !== null && pending === null && !busy && review.preview.safe_to_forget &&
    passportSourceForgetReviewMatchesWorkspace(review, selectedSource, currentEtag, items);
}

function passportSourceForgetReviewMatchesWorkspace(
  review: SourceForgetReview, selectedSource: GmailSourceSummary | undefined, currentEtag: string, items: ContinuityItem[],
): boolean {
  if (!selectedSource || selectedSource.source_ref !== review.preview.source_ref ||
    selectedSource.sha256 !== review.preview.source_sha256 || currentEtag !== review.etag ||
    !exactSourceForgetPreviewMatches(review.preview, items)) return false;
  return items.filter((item) => passportSourceRelatedItem(item, selectedSource.source_ref))
    .every((item) => item.versions.every((version) => passportVersionMatchesGmailSource(version, selectedSource)));
}

export function PassportSourceForgetReviewPanel({ review, pending, selectedSource, currentEtag, items, busy, onClose, onConfirm }: {
  review: SourceForgetReview;
  pending: SourceForgetReview | null;
  selectedSource: GmailSourceSummary | undefined;
  currentEtag: string;
  items: ContinuityItem[];
  busy: boolean;
  onClose: () => void;
  onConfirm: () => void;
}) {
  const preview = review.preview;
  const currentBinding = passportSourceForgetReviewMatchesWorkspace(review, selectedSource, currentEtag, items);
  return <section className="bhg-passport-data__source-forget" aria-labelledby="passport-source-forget-title">
    <header><div><span className="wb-overline">REVIEW BEFORE DELETION</span><h3 id="passport-source-forget-title">Forget this Gmail source?</h3></div><button className="wb-button secondary" type="button" disabled={busy} onClick={onClose}>Close</button></header>
    <p>Remove the retained BHG copy of this thread and the listed context items only if every saved version is derived exclusively from this source.</p>
    <p>Exact source <code>{preview.source_ref}</code> · SHA-256 <code>{preview.source_sha256}</code> · Passport checkpoint <code>{review.etag}</code>.</p>
    {preview.derived_context.length === 0 ? <p>No saved Passport context is linked to this source.</p> : <ul>{preview.derived_context.map((context) => {
      const item = items.find((candidate) => candidate.id === context.item_id);
      const citation = currentVersion(item)?.provenance;
      return <li key={context.item_id}><strong>{context.title}</strong><span>Item <code>{context.item_id}</code> · {context.version_count} saved version{context.version_count === 1 ? "" : "s"}</span><p>{context.body}</p>
        {currentBinding && citation && <details open><summary>Exact current source citation</summary><PassportProvenanceFields provenance={citation} /></details>}
      </li>;
    })}</ul>}
    {!currentBinding && <p className="wb-alert warning" role="alert">The selected source, saved item citation, or Passport checkpoint changed. Reopen the exact deletion preview before confirming.</p>}
    {preview.blocking_context_item_ids.length > 0 && <p className="wb-alert warning">Deletion is blocked because {preview.blocking_context_item_ids.length} context item(s) also contain other or missing source provenance. Correct or separate those versions first.</p>}
    <p>The fresh readback must preserve {review.siblingSources.length} sibling source(s) and {review.siblingContext.length} sibling context item(s).</p>
    <p className="bhg-passport-data__fineprint">This never deletes the original Gmail message. Managed backup removal is not verified and secure erasure is not claimed.</p>
    <button className="wb-button secondary is-danger" type="button" disabled={!canConfirmPassportSourceForget(review, pending, selectedSource, busy, currentEtag, items)} onClick={onConfirm}>{busy ? "Removing and verifying…" : "Confirm removal from BHG"}</button>
  </section>;
}

export function PassportModelProposalReviewOnly({ draft, blockedReason, onClose }: {
  draft: GmailModelReviewDraft;
  blockedReason: string;
  onClose?: () => void;
}) {
  return <section className="bhg-passport-data__model-review" aria-label="Untrusted model proposal review">
    <div><span className="wb-overline">CONSUMED GRANT | PROVENANCE ONLY</span><strong>{draft.predicate}: {draft.proposedValue}</strong>
      <small>Model {draft.modelName} | digest <code>{draft.modelDigest}</code> | qualification {draft.modelQualificationStatus}</small></div>
    <dl>
      <div><dt>Gmail source</dt><dd><code>{draft.sourceRef}</code></dd></div>
      <div><dt>Source SHA-256</dt><dd><code>{draft.sourceSHA256}</code></dd></div>
      <div><dt>Proposal source ID</dt><dd><code>{draft.sourceID}</code></dd></div>
      <div><dt>Model-input SHA-256</dt><dd><code>{draft.transcriptSHA256}</code></dd></div>
      <div><dt>Model-input quote bytes</dt><dd>{draft.startByte}-{draft.endByte}</dd></div>
      <div><dt>Grant</dt><dd><code>{draft.grantID}</code> | {draft.grantState}</dd></div>
      <div><dt>Purpose</dt><dd><code>{draft.grantPurpose}</code></dd></div>
      <div><dt>Destination</dt><dd><code>{draft.grantDestination}</code></dd></div>
      <div><dt>Grant expiry</dt><dd>{draft.grantExpiresAt}</dd></div>
    </dl>
    <blockquote>{draft.quote}</blockquote>
    <p>This is an untrusted review result. Save is closed: {blockedReason} The consumed one-use grant records provenance only; it cannot authorize a Passport write. A separate service-owned oracle-adoption decision is still required.</p>
    {onClose && <button className="wb-button secondary" type="button" onClick={onClose}>Close review</button>}
  </section>;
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
  const [correctionReviewIdentity, setCorrectionReviewIdentity] = useState("");
  const [forgetID, setForgetID] = useState("");
  const [sourceForgetPreview, setSourceForgetPreview] = useState<SourceForgetReview | null>(null);
  const [pendingSourceForget, setPendingSourceForget] = useState<SourceForgetReview | null>(null);
  const [busy, setBusy] = useState("");
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [modelAssistance, setModelAssistance] = useState<GmailModelReviewDraft | null>(null);
  const [modelSaveSession] = useState(() => new PassportModelSaveSession());
  const [modelMarker, setModelMarker] = useState(() => modelSaveSession.markerState());
  const [modelAcceptedIdentity, setModelAcceptedIdentity] = useState("");
  const [capsuleReviewOpen, setCapsuleReviewOpen] = useState(false);
  const messageTextRef = useRef<HTMLTextAreaElement | null>(null);
  const workspaceRefreshGeneration = useRef(0);
  const forgetReviewGeneration = useRef(0);

  const selectedSource = useMemo(() => sources.find((source) => source.source_ref === sourceRef), [sources, sourceRef]);
  // A fresh source index can remove or replace the selected source before the
  // detail effect runs. Never render detail from the previous selection.
  const selectedDetail = selectedSource && detail?.source.source_ref === selectedSource.source_ref &&
    detail.source.sha256 === selectedSource.sha256 && detail.thread.source_ref === selectedSource.source_ref &&
    detail.thread.sha256 === selectedSource.sha256 ? detail : null;
  const selectedMessage = useMemo(() => selectedDetail?.thread.messages.find((message) => message.message_ref === messageRef), [selectedDetail, messageRef]);
  const modelSaveInput = modelAssistance && selectedSource && selectedDetail && selectedMessage && selection
    ? { source: selectedSource, detail: selectedDetail, message: selectedMessage, selection, draft: modelAssistance,
      title, body, storeID, revision, etag }
    : null;
  const modelReviewIdentity = modelSaveInput ? passportModelReviewIdentity(modelSaveInput) : "";
  const modelAccepted = !!modelReviewIdentity && modelAcceptedIdentity === modelReviewIdentity;

  const invalidateItemForgetReview = useCallback(() => {
    forgetReviewGeneration.current += 1;
    setForgetID("");
  }, []);

  const clearProtectedView = useCallback(() => {
    setSources([]);
    setItems([]);
    setStoreID("");
    setRevision(0);
    setEtag("");
    setSourceRef("");
    setDetail(null);
    setMessageRef("");
    setSelection(null);
    setTitle("");
    setBody("");
    setEditingID("");
    setEditTitle("");
    setEditBody("");
    invalidateItemForgetReview();
    setSourceForgetPreview(null);
    // Keep an uncertain source-forget for GET-only reconciliation after owner access returns.
    setModelAssistance(null);
    setModelAcceptedIdentity("");
    setCapsuleReviewOpen(false);
    setLoadingDetail(false);
    setNotice("");
  }, [invalidateItemForgetReview]);

  const refresh = useCallback(async (signal?: AbortSignal) => {
    const requestGeneration = ++workspaceRefreshGeneration.current;
    invalidateItemForgetReview();
    setCorrectionReviewIdentity("");
    setWorkspaceState("checking");
    setError("");
    setNotice("");
    try {
      const workspace = await loadPassportWorkspace(fetch, signal);
      commitPassportWorkspaceRefresh(requestGeneration, workspaceRefreshGeneration.current, signal, () => {
        if (workspace.state === "owner_required") {
          setWorkspaceState("owner_required");
          setStatus(null);
          setSourceCapability({ state: "unavailable", reason: "Owner verification is required before Gmail sources can be read." });
          clearProtectedView();
          return;
        }
        setStatus(workspace.status);
        if (workspace.state === "unavailable") {
          setWorkspaceState("unavailable");
          setSourceCapability({ state: "unavailable", reason: "The protected Passport store is unavailable." });
          clearProtectedView();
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
      });
    } catch (cause) {
      commitPassportWorkspaceRefresh(requestGeneration, workspaceRefreshGeneration.current, signal, () => {
        setWorkspaceState(cause instanceof PersonalDataError && cause.status === 401 ? "owner_required" : "unavailable");
        setStatus(null);
        setSourceCapability({ state: "unavailable", reason: "The protected Passport workspace is unavailable." });
        clearProtectedView();
        setError(errorMessage(cause));
      });
    }
  }, [clearProtectedView, invalidateItemForgetReview]);

  useEffect(() => {
    const controller = new AbortController();
    void refresh(controller.signal);
    return () => {
      controller.abort();
      workspaceRefreshGeneration.current += 1;
    };
  }, [refresh]);

  // Consumed model grants are carried to Passport for provenance review only.
  // They never populate the editable model-assisted save form.

  useEffect(() => {
    if (workspaceState !== "ready" || !sourceRef || !selectedSource) {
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
        if (next.source.source_ref !== sourceRef || next.source.sha256 !== selectedSource.sha256 ||
          next.thread.source_ref !== sourceRef || next.thread.sha256 !== selectedSource.sha256 ||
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
  }, [workspaceState, sourceRef, selectedSource?.sha256]);

  useEffect(() => {
    if (!modelAssistance || !selectedDetail || selectedDetail.source.source_ref !== modelAssistance.sourceRef) return;
    if (selectedDetail.source.sha256 !== modelAssistance.sourceSHA256) {
      setSelection(null);
      setError("The Gmail source changed after this model proposal. Reopen the current source and review a new proposal.");
      return;
    }
    const passage = findUniqueMessagePassage(selectedDetail.thread.messages, modelAssistance.quote);
    if (!passage) {
      setSelection(null);
      setError("The model citation is missing or ambiguous in the current Gmail messages. Select the exact passage manually before saving.");
      return;
    }
    const message = selectedDetail.thread.messages.find((candidate) => candidate.message_ref === passage.messageRef);
    setMessageRef(passage.messageRef);
    setSelection(passage.selection);
    setNotice("The model citation maps to one exact Gmail message passage. Read it in context, edit or keep the wording, and confirm before saving.");
    window.requestAnimationFrame(() => {
      const textarea = messageTextRef.current;
      if (textarea && textarea.value === message?.body_text) textarea.setSelectionRange(passage.startUTF16, passage.endUTF16);
    });
  }, [selectedDetail, modelAssistance]);

  function updateSelection() {
    const textarea = messageTextRef.current;
    if (!selectedMessage || !textarea) return;
    const next = selectedTextToUTF8Range(selectedMessage.body_text, textarea.selectionStart, textarea.selectionEnd);
    setSelection(next);
    setError(next ? "" : "Select a nonempty complete passage from the current message.");
  }

  async function reloadItems() {
    invalidateItemForgetReview();
    const requestGeneration = workspaceRefreshGeneration.current;
    const loaded = await loadPassportContextItems();
    // A selected-passage save may finish after a fresh owner/workspace read.
    // Its older item response must never replace the newer scoped citation list.
    if (requestGeneration !== workspaceRefreshGeneration.current) return;
    setItems(loaded.snapshot.items);
    setStoreID(loaded.snapshot.store_id);
    setRevision(loaded.snapshot.revision);
    setEtag(loaded.etag);
    return loaded.snapshot;
  }

  async function saveContext(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (modelReviewDraft || !modelSaveInput || !modelAccepted || modelMarker.state !== "none" || busy || pendingSourceForget ||
      sourceCapability.state !== "available" || status?.storage.real_data_import_allowed !== true) return;
    invalidateItemForgetReview();
    setBusy("save");
    setError("");
    setNotice("");
    try {
      const result = await modelSaveSession.save({ ...modelSaveInput, acceptedIdentity: modelAcceptedIdentity });
      setItems(result.loaded.snapshot.items);
      setStoreID(result.loaded.snapshot.store_id);
      setRevision(result.loaded.snapshot.revision);
      setEtag(result.loaded.etag);
      setSelection(null);
      setTitle("");
      setBody("");
      setModelAssistance(null);
      setModelAcceptedIdentity("");
      setModelMarker(modelSaveSession.markerState());
      onModelReviewDraftConsumed?.();
      setNotice(`Model-assisted Passport item ${result.item.id} and its exact source/model digest citation were verified by a fresh read. The model remains unqualified; this grants no authority.`);
    } catch (cause) {
      const pending = modelSaveSession.markerState();
      setModelMarker(pending);
      setError(pending.state === "none" ? errorMessage(cause) :
        "Model-assisted Passport save outcome is unknown. No second POST will be sent; read the exact status with the original review.");
    } finally {
      setBusy("");
    }
  }

  async function recheckModelSave() {
    if (modelReviewDraft || !modelSaveInput || modelMarker.state !== "ready" || busy) return;
    invalidateItemForgetReview();
    setBusy("model-recheck");
    setError("");
    try {
      const result = await modelSaveSession.recheck(modelSaveInput);
      setModelMarker(modelSaveSession.markerState());
      if (result.state !== "observed_exact_item") {
        setError("The exact model-assisted save is still unknown or this review changed. No POST was retried.");
        return;
      }
      setItems(result.loaded.snapshot.items);
      setStoreID(result.loaded.snapshot.store_id);
      setRevision(result.loaded.snapshot.revision);
      setEtag(result.loaded.etag);
      setSelection(null);
      setTitle("");
      setBody("");
      setModelAssistance(null);
      setModelAcceptedIdentity("");
      onModelReviewDraftConsumed?.();
      setNotice(`One exact model-assisted Passport item ${result.item.id} was observed at the next store revision with its source/model digest citation. This read does not prove which request created it. No second POST was sent; the model remains unqualified.`);
    } catch {
      setModelMarker(modelSaveSession.markerState());
      setError("Exact model-assisted Passport readback is unavailable. The outcome remains unknown; no POST was retried.");
    } finally {
      setBusy("");
    }
  }

  function startEdit(item: ContinuityItem) {
    const current = currentVersion(item);
    if (!current) return;
    invalidateItemForgetReview();
    setEditingID(item.id);
    setEditTitle(current.title);
    setEditBody(current.body);
    setCorrectionReviewIdentity("");
    setForgetID("");
    setError("");
  }

  async function saveCorrection(event: React.FormEvent<HTMLFormElement>, item: ContinuityItem) {
    event.preventDefault();
    if (!etag || !editTitle.trim() || !editBody.trim() || busy || pendingSourceForget) return;
    const reviewedIdentity = passportCorrectionReviewIdentity(item, storeID, revision, etag, editTitle, editBody);
    if (!reviewedIdentity || correctionReviewIdentity !== reviewedIdentity) {
      setError("Review and confirm the exact current Passport version, source citation, and proposed correction before saving.");
      return;
    }
    if (!currentVersion(item)) {
      setError("This Passport item has no current version. Refresh before correcting it.");
      return;
    }
    invalidateItemForgetReview();
    setBusy("correct");
    setCorrectionReviewIdentity("");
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

  async function forgetItem(item: ContinuityItem, reviewedGeneration: number) {
    const current = currentVersion(item);
    if (!current || !etag || busy || pendingSourceForget || workspaceState !== "ready" ||
      forgetID !== item.id || reviewedGeneration !== forgetReviewGeneration.current) return;
    const requestGeneration = workspaceRefreshGeneration.current;
    invalidateItemForgetReview();
    const actionGeneration = forgetReviewGeneration.current;
    const superseded = () => {
      // A queued owner refresh or item selection must not receive this earlier
      // item's readback or its deletion notice. Re-read the current owner when
      // only the local item selection changed.
      if (requestGeneration !== workspaceRefreshGeneration.current) return true;
      if (actionGeneration !== forgetReviewGeneration.current) {
        void refresh();
        return true;
      }
      return false;
    };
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
      if (superseded()) return;
      const { loaded } = result;
      setItems(loaded.snapshot.items);
      setStoreID(loaded.snapshot.store_id);
      setRevision(loaded.snapshot.revision);
      setEtag(loaded.etag);
      setForgetID("");
      setNotice(passportForgetRecoveryNotice(result));
    } catch (cause) {
      if (superseded()) return;
      setWorkspaceState("item_readback_required");
      setStatus(null);
      setSourceCapability({ state: "unavailable", reason: "The current Passport item list needs a fresh owner read." });
      clearProtectedView();
      setError(errorMessage(cause));
    } finally {
      setBusy("");
    }
  }

  async function previewSourceForget() {
    if (!selectedSource || busy || pendingSourceForget) return;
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

  function applySourceForgetRecovery(result: SourceForgetRecovery, review: SourceForgetReview) {
    const { workspace } = result;
    invalidateItemForgetReview();
    setPendingSourceForget(null);
    setSourceForgetPreview(null);
    setWorkspaceState("ready");
    setStatus(workspace.status);
    setSources(workspace.sources);
    setSourceCapability(workspace.sourceCapability);
    setItems(workspace.snapshot.items);
    setStoreID(workspace.snapshot.store_id);
    setRevision(workspace.snapshot.revision);
    setEtag(workspace.etag);
    setSourceRef(result.state === "still_present_after_unknown_response" ? review.preview.source_ref : workspace.sources[0]?.source_ref ?? "");
    setDetail(null);
    setSelection(null);
    setNotice(passportSourceForgetRecoveryNotice(result, review));
  }

  async function confirmSourceForget() {
    if (!sourceForgetPreview || !canConfirmPassportSourceForget(sourceForgetPreview, pendingSourceForget, selectedSource, !!busy, etag, items)) return;
    const review = sourceForgetPreview;
    invalidateItemForgetReview();
    setSourceForgetPreview(null);
    setPendingSourceForget(review);
    setDetail(null);
    setSelection(null);
    setBusy("source-forget");
    setError("");
    setNotice("");
    try {
      applySourceForgetRecovery(await confirmPassportSourceForgetAndReadBack(review), review);
    } catch (cause) {
      if (cause instanceof PersonalDataError && cause.status !== undefined && cause.status >= 400 && cause.status < 500) {
        setPendingSourceForget(null);
      }
      setError(errorMessage(cause));
    } finally {
      setBusy("");
    }
  }

  async function recheckSourceForget() {
    if (!pendingSourceForget || busy) return;
    const review = pendingSourceForget;
    setBusy("source-reconcile");
    setError("");
    try {
      applySourceForgetRecovery(await reconcilePassportSourceForget(review), review);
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
        <div className={`bhg-passport-data__state is-${workspaceState === "item_readback_required" ? "unavailable" : workspaceState}`} role="status">{workspaceState === "ready" ? "PROTECTED STORE AVAILABLE" : workspaceState === "checking" ? "CHECKING ACCESS" : workspaceState === "owner_required" ? "OWNER VERIFICATION REQUIRED" : workspaceState === "item_readback_required" ? "ITEM READBACK REQUIRED" : "PRIVATE STORE UNAVAILABLE"}</div>
      </header>

      {workspaceState === "checking" && <p className="bhg-passport-data__notice" role="status">Checking owner session and protected Passport state…</p>}
      {workspaceState === "owner_required" && <div className="bhg-passport-data__gate">
        <p>Verify the owner in Gmail source review first. Passport data stays closed until BHG has a current service-owned owner session.</p>
        {pendingSourceForget && <p role="status">An exact source removal remains unresolved in this open Passport view. Its source and item details stay hidden until a fresh owner read succeeds. No deletion retry is available.</p>}
        <button className="wb-button primary" type="button" onClick={onOpenGmail}>Open owner verification</button>
        {pendingSourceForget && <button className="wb-button secondary" type="button" onClick={() => void refresh()}>Check owner again for source readback</button>}
      </div>}
      {workspaceState === "unavailable" && <div className="bhg-passport-data__gate">
        <strong>{status?.storage.state.replaceAll("-", " ") ?? "Protected storage unavailable"}</strong>
        <p>{error || status?.storage.reason || "The service-owned protected store is not configured. BHG did not read or save personal context."}</p>
        <dl><div><dt>Real Gmail context</dt><dd>{status?.storage.real_data_import_allowed ? "available" : "blocked"}</dd></div><div><dt>Restart recovery</dt><dd>{status?.restart_recovery ?? "unavailable"}</dd></div><div><dt>Managed backup scope</dt><dd>{status?.source_backups_managed ? "qualified" : "not verified"}</dd></div></dl>
        <button className="wb-button secondary" type="button" onClick={() => void refresh()}>Check again</button>
      </div>}
      {workspaceState === "unavailable" && modelReviewDraft && <PassportModelProposalReviewOnly
        draft={modelReviewDraft}
        blockedReason={status?.storage.reason || "The service-owned protected store is unavailable."}
        onClose={onModelReviewDraftConsumed}
      />}
      {workspaceState === "item_readback_required" && <div className="bhg-passport-data__gate">
        <strong>Current item state is unconfirmed</strong>
        <p>{error || "The exact item-forget result needs a fresh owner read."} Cached Passport items and delete controls stay hidden until then. No deletion request was retried.</p>
        <button className="wb-button secondary" type="button" onClick={() => void refresh()}>Check again</button>
      </div>}
      {modelMarker.state !== "none" && <PassportModelSavePendingNotice marker={modelMarker}
        revealScope={workspaceState === "ready"}
        canRecheck={workspaceState === "ready" && !!modelSaveInput} busy={!!busy}
        onRecheck={() => void recheckModelSave()} />}
      {workspaceState === "ready" && pendingSourceForget && <PassportSourceForgetPendingReview review={pendingSourceForget} busy={!!busy} onRecheck={() => void recheckSourceForget()} />}

      {workspaceState === "ready" && <>
        {modelReviewDraft && <PassportModelProposalReviewOnly
          draft={modelReviewDraft}
          blockedReason="the local-model proposal is unqualified and its separate service-owned oracle-adoption gate is not satisfied."
          onClose={onModelReviewDraftConsumed}
        />}
        <p className="bhg-passport-data__boundary">Selected messages remain inside BHG. Saving context does not send content to Gmail or PayPal. Local-model review is a separate opt-in step; email text remains untrusted evidence and never grants permission.</p>
        {modelAssistance && <section className="bhg-passport-data__model-review" aria-label="Model proposal review">
          <div><span className="wb-overline">OWNER REVIEW REQUIRED</span><strong>{modelAssistance.modelName}</strong><small>Model digest {modelAssistance.modelDigest} · qualification {modelAssistance.modelQualificationStatus}</small></div>
          <p>This untrusted proposal is only a starting point. Review the exact Gmail message passage, edit or keep the wording, then explicitly save it as your own context. An unqualified model result cannot authorize or populate a PayPal draft.</p>
          <blockquote>{modelAssistance.quote}</blockquote>
          <button className="wb-button secondary" type="button" disabled={!!busy || modelMarker.state !== "none"} onClick={() => { setModelAssistance(null); setModelAcceptedIdentity(""); setTitle(""); setBody(""); setSelection(null); onModelReviewDraftConsumed?.(); setNotice("Discarded the model-assisted draft. No Passport context was saved."); }}>Discard model draft</button>
        </section>}
        <PassportGmailSourceCapabilityNotice capability={sourceCapability} />
        <PassportMailboxConnectionNotice realMailboxConnected={status?.real_mailbox_connected ?? false} sourceCapability={sourceCapability} />
        {sources.length === 0 ? <div className="bhg-passport-data__empty"><p>No imported Gmail sources are available in the protected store.</p><button className="wb-button secondary" type="button" onClick={onOpenGmail}>Open Gmail source review</button></div> : <div className="bhg-passport-data__source-flow">
          <label htmlFor="passport-gmail-source">Imported source</label>
          <select id="passport-gmail-source" value={sourceRef} disabled={!!busy || !!pendingSourceForget} onChange={(event) => { setSourceRef(event.target.value); setSourceForgetPreview(null); setSelection(null); setNotice(""); }}>
            {sources.map((source) => <option key={source.source_ref} value={source.source_ref}>{new Date(source.retrieved_at).toLocaleString()} · {source.message_count} message{source.message_count === 1 ? "" : "s"} · {source.byte_length.toLocaleString()} bytes</option>)}
          </select>
          {selectedSource && <p className="bhg-passport-data__digest">Source SHA-256 · <code>{selectedSource.sha256}</code></p>}
          {selectedSource && <PassportSelectedGmailSourceContext source={selectedSource} items={items} />}
          {selectedSource && <button className="wb-button secondary is-danger" type="button" disabled={!!busy || !!pendingSourceForget} onClick={() => void previewSourceForget()}>{busy === "source-preview" ? "Checking affected context…" : "Review source deletion"}</button>}
          {sourceForgetPreview && sourceForgetPreview.preview.source_ref === selectedSource?.source_ref && <PassportSourceForgetReviewPanel
            review={sourceForgetPreview} pending={pendingSourceForget} selectedSource={selectedSource} currentEtag={etag} items={items} busy={!!busy}
            onClose={() => setSourceForgetPreview(null)} onConfirm={() => void confirmSourceForget()}
          />}
          {loadingDetail && <p role="status">Opening exact retained Gmail source…</p>}
          {selectedDetail && <>
            <label htmlFor="passport-gmail-message">Message</label>
            <select id="passport-gmail-message" value={messageRef} disabled={!!busy} onChange={(event) => { setMessageRef(event.target.value); setSelection(null); }}>
              {selectedDetail.thread.messages.map((message) => <option key={message.message_ref} value={message.message_ref}>{message.subject || "(no subject)"} · {message.from} · {new Date(message.date).toLocaleString()}</option>)}
            </select>
            {selectedMessage && modelAssistance && <div className="bhg-passport-data__message">
              <p><strong>{selectedMessage.subject || "(no subject)"}</strong><span>{selectedMessage.from} · {new Date(selectedMessage.date).toLocaleString()}</span></p>
              <textarea ref={messageTextRef} aria-label="Select an exact message passage" value={selectedMessage.body_text} readOnly onSelect={updateSelection} onKeyUp={updateSelection} onMouseUp={updateSelection} />
              <small>Select one complete passage above. BHG verifies its UTF-8 byte range against the same retained message before saving.</small>
            </div>}
            {selectedSource && selectedMessage && !modelAssistance && !modelReviewDraft && <PassportOwnerSelectedGmailSave
              key={`${selectedSource.source_ref}|${selectedSource.sha256}|${selectedMessage.message_ref}`}
              source={selectedSource} detail={selectedDetail} message={selectedMessage}
              ownerVerified={workspaceState === "ready"}
              storageAllowed={sourceCapability.state === "available" && status?.storage.real_data_import_allowed === true && !busy && !pendingSourceForget && modelMarker.state === "none"}
              onSaveVerified={() => { void reloadItems().catch(() => { void refresh(); }); }}
            />}
            {selection && modelAssistance && <form className="bhg-passport-data__form" onSubmit={(event) => void saveContext(event)}>
              <blockquote><span>SELECTED MESSAGE BYTES {selection.startByte}–{selection.endByte}</span>{selection.quote}</blockquote>
              <label htmlFor="passport-context-title">Context title</label><input id="passport-context-title" maxLength={120} value={title} onChange={(event) => setTitle(event.target.value)} disabled={!!busy || !!pendingSourceForget} required />
              <label htmlFor="passport-context-body">Your reviewed context</label><textarea id="passport-context-body" maxLength={8000} value={body} onChange={(event) => setBody(event.target.value)} disabled={!!busy || !!pendingSourceForget} required />
              <p>This untrusted model suggestion grants no authority. Check the exact source, model digest, selected passage, and your final wording before accepting this separate Passport save.</p>
              <PassportModelSaveAcceptance accepted={modelAccepted}
                canAccept={!modelReviewDraft && !pendingSourceForget && modelMarker.state === "none" && !!modelReviewIdentity &&
                  sourceCapability.state === "available" && status?.storage.real_data_import_allowed === true}
                busy={!!busy} onAccept={(accepted) => setModelAcceptedIdentity(accepted ? modelReviewIdentity : "")} />
            </form>}
          </>}
        </div>}

        <section className="bhg-passport-data__saved" aria-labelledby="passport-saved-context-title">
          <header><div><span className="wb-overline">SERVICE-BACKED PASSPORT CANDIDATE</span><h3 id="passport-saved-context-title">Saved to Passport</h3></div><button className="wb-button secondary" type="button" disabled={!!busy} onClick={() => void refresh()}>Refresh</button></header>
          {items.length === 0 ? <p>No reviewed context items are saved.</p> : items.map((item) => {
            const version = currentVersion(item);
            if (!version) return null;
            const reviewIdentity = passportCorrectionReviewIdentity(item, storeID, revision, etag, editTitle, editBody);
            const correctionConfirmed = reviewIdentity !== "" && correctionReviewIdentity === reviewIdentity;
            const renderedForgetGeneration = forgetReviewGeneration.current;
            return <article className="bhg-passport-data__item" key={item.id}>
              <PassportSavedContextItemView item={item} actions={<>
                <button className="wb-button secondary" type="button" onClick={() => startEdit(item)} disabled={!!busy || !!pendingSourceForget}>Correct</button>
                <button className="wb-button secondary is-danger" type="button" onClick={() => { invalidateItemForgetReview(); setForgetID(item.id); setEditingID(""); setCorrectionReviewIdentity(""); }} disabled={!!busy || !!pendingSourceForget}>Forget</button>
              </>} />
              {editingID === item.id && <form className="bhg-passport-data__edit" onSubmit={(event) => void saveCorrection(event, item)}>
                <label htmlFor={`passport-edit-title-${item.id}`}>Correct title</label><input id={`passport-edit-title-${item.id}`} maxLength={120} value={editTitle} onChange={(event) => { setEditTitle(event.target.value); setCorrectionReviewIdentity(""); }} required />
                <label htmlFor={`passport-edit-body-${item.id}`}>Corrected context</label><textarea id={`passport-edit-body-${item.id}`} maxLength={8000} value={editBody} onChange={(event) => { setEditBody(event.target.value); setCorrectionReviewIdentity(""); }} required />
                <section aria-label="Review exact Passport correction">
                  <p>Review item <code>{item.id}</code>, current version {version.number}, Passport store <code>{storeID}</code> at revision {revision}, and the proposed wording before confirming.</p>
                  <p><strong>Current title and wording</strong> · {version.title} · {version.body}</p>
                  {version.provenance && <details open><summary>Source citation for correction review</summary><PassportProvenanceFields provenance={version.provenance} /></details>}
                  {!version.provenance && <p>This current version has no source citation attached.</p>}
                  <p><strong>Proposed title and wording</strong> · {editTitle} · {editBody}</p>
                  <label><input type="checkbox" checked={correctionConfirmed} onChange={(event) => setCorrectionReviewIdentity(event.target.checked ? reviewIdentity : "")} disabled={!!busy || !!pendingSourceForget || !reviewIdentity} />I reviewed this exact current version, its source citation if present, and the proposed correction.</label>
                </section>
                <div><button className="wb-button primary" type="submit" disabled={!!busy || !!pendingSourceForget || !correctionConfirmed}>{busy === "correct" ? "Saving correction…" : "Save reviewed correction"}</button><button className="wb-button secondary" type="button" disabled={!!busy} onClick={() => { setEditingID(""); setCorrectionReviewIdentity(""); }}>Cancel</button></div>
              </form>}
              {forgetID === item.id && <PassportForgetItemReview
                item={item}
                version={version}
                storeID={storeID}
                revision={revision}
                busy={!!busy || !!pendingSourceForget}
                onConfirm={() => void forgetItem(item, renderedForgetGeneration)}
                onCancel={invalidateItemForgetReview}
              />}
            </article>;
          })}
          <p className="bhg-passport-data__store-note">Store {storeID} · revision {revision} · {status?.restart_recovery}. This is a current service-backed Passport readback. Continuity's separate view is session-only. Installed durable restart recovery is not qualified. Protected-vault qualification, export, and full backup recovery remain open.</p>
        </section>
        <section className="bhg-passport-data__saved" aria-labelledby="passport-capsule-launch-title">
          <header><div><span className="wb-overline">PORTABLE CONTEXT</span><h3 id="passport-capsule-launch-title">Review a BHG packet</h3></div><button className="wb-button secondary" type="button" aria-expanded={capsuleReviewOpen} onClick={() => setCapsuleReviewOpen((open) => !open)}>{capsuleReviewOpen ? "Close packet review" : "Inspect packet"}</button></header>
          <p>Open a local packet for strict validation and read-only review. Imported content is never adopted automatically.</p>
        </section>
        {capsuleReviewOpen && <Suspense fallback={<p className="bhg-passport-data__notice" role="status">Opening packet review…</p>}><PassportContextCapsuleReviewPanel /></Suspense>}
      </>}
      {error && workspaceState !== "unavailable" && workspaceState !== "item_readback_required" && <p className="wb-alert error" role="alert">{error}</p>}
      {notice && <p className="wb-alert success" role="status">{notice}</p>}
    </section>
  );
}
