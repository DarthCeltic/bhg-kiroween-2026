import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { selectedTextToUTF8Range, sha256UTF8, type UTF8Selection } from "../personal-context-capture";
import "./gmail-source-review-panel.css";

export type GmailPassportSource = {
  source_ref: string;
  sha256: string;
};

export type GmailPassportMessage = {
  message_ref: string;
  from: string;
  subject: string;
  date: string;
  body_text: string;
};

export type GmailAgentWakeBinding = {
  source_ref: string;
  source_sha256: string;
  event_id: string;
  wake_payload_sha256: string;
};

export type GmailAgentSourceSelection = {
  connector_id: "google_gmail";
  account_id: "gmail-current-owner-account";
  source: "gmail.connector";
  event_id: string;
  payload_sha256: string;
  source_ref: string;
  source_sha256: string;
  message_ref: string;
  start_byte: number;
  end_byte: number;
  passage_sha256: string;
};

export type GmailAgentSourceSelectionUpdate = {
  selection_key: string;
  event: GmailAgentSourceSelection | null;
};

const MAX_AGENT_SOURCE_PASSAGE_BYTES = 4096;
const SHA256_TEXT = /^[a-f0-9]{64}$/;
const VALID_AGENT_REFERENCE_TEXT = (value: string, limit: number) => value.length > 0 && value.trim() === value &&
  new TextEncoder().encode(value).byteLength <= limit && !/[\u0000-\u001f\u007f]/.test(value);

export async function buildGmailAgentSourceSelection(input: {
  source: GmailPassportSource;
  message: GmailPassportMessage;
  selection: UTF8Selection;
  wake: GmailAgentWakeBinding | null;
  ownerVerified: boolean;
  sourceReadAllowed: boolean;
}): Promise<GmailAgentSourceSelection | null> {
  const { source, message, selection, wake, ownerVerified, sourceReadAllowed } = input;
  if (!ownerVerified || !sourceReadAllowed || !wake || !VALID_AGENT_REFERENCE_TEXT(wake.event_id, 128) || wake.source_ref !== source.source_ref ||
      wake.source_sha256 !== source.sha256 || !SHA256_TEXT.test(wake.wake_payload_sha256) ||
      !SHA256_TEXT.test(source.sha256) || !VALID_AGENT_REFERENCE_TEXT(source.source_ref, 128) ||
      !VALID_AGENT_REFERENCE_TEXT(message.message_ref, 128) ||
      !Number.isSafeInteger(selection.startByte) || !Number.isSafeInteger(selection.endByte) ||
      selection.startByte < 0 || selection.endByte <= selection.startByte ||
      selection.endByte - selection.startByte > MAX_AGENT_SOURCE_PASSAGE_BYTES || !selection.quote) {
    return null;
  }
  const bodyBytes = new TextEncoder().encode(message.body_text);
  const quoteBytes = new TextEncoder().encode(selection.quote);
  if (selection.endByte > bodyBytes.length || selection.endByte - selection.startByte !== quoteBytes.length) return null;
  try {
    const decoder = new TextDecoder("utf-8", { fatal: true });
    const prefix = decoder.decode(bodyBytes.subarray(0, selection.startByte));
    const actualQuote = decoder.decode(bodyBytes.subarray(selection.startByte, selection.endByte));
    if (actualQuote !== selection.quote || prefix + actualQuote + decoder.decode(bodyBytes.subarray(selection.endByte)) !== message.body_text) return null;
  } catch {
    return null;
  }
  return {
    connector_id: "google_gmail",
    account_id: "gmail-current-owner-account",
    source: "gmail.connector",
    event_id: wake.event_id,
    payload_sha256: wake.wake_payload_sha256,
    source_ref: source.source_ref,
    source_sha256: source.sha256,
    message_ref: message.message_ref,
    start_byte: selection.startByte,
    end_byte: selection.endByte,
    passage_sha256: await sha256UTF8(selection.quote),
  };
}

type PassportStorageStatus = {
  real_data_import_allowed: boolean;
  locked: boolean;
  reason?: string;
};

type PassportStatus = {
  configured: boolean;
  context_available: boolean;
  storage: PassportStorageStatus;
};

type PassportProvenance = {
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

type PassportItem = {
  id: string;
  kind: string;
  versions: Array<{
    number: number;
    title: string;
    body: string;
    saved_at: string;
    provenance?: PassportProvenance;
  }>;
};

type PassportSnapshot = {
  store_id: string;
  revision: number;
  items: PassportItem[];
};

type PassportMutation = {
  item: PassportItem;
  store_id: string;
  revision: number;
  readback_verified: boolean;
  replayed?: boolean;
};

export type GmailPassportSaveReceipt = {
  item_id: string;
  store_id: string;
  revision: number;
  source_ref: string;
  source_sha256: string;
  message_ref: string;
  message_sha256: string;
  start_byte: number;
  end_byte: number;
  quote_sha256: string;
  replayed?: boolean;
};

type GmailPassportSaveInput = {
  source: GmailPassportSource;
  message: GmailPassportMessage;
  selection: UTF8Selection;
  title: string;
  body: string;
  fetcher?: JSONFetch;
  reviewStillCurrent?: () => boolean;
};

type GmailPassportSaveExpectation = {
  title: string;
  body: string;
  sourceRef: string;
  sourceSHA256: string;
  messageRef: string;
  messageSHA256: string;
  startByte: number;
  endByte: number;
  quoteSHA256: string;
};

export type GmailPassportPendingSave = GmailPassportSaveExpectation & {
  storeID: string;
  beforeRevision: number;
  beforeETag: string;
  beforeItemIDs: readonly string[];
};

export type GmailPassportPendingRecovery = Readonly<{
  version: 1;
  storeID: string;
  beforeRevision: number;
  sourceSHA256: string;
  messageSHA256: string;
  quoteSHA256: string;
  reviewSHA256: string;
}>;

export type GmailPassportRecoveryState =
  | { state: "none" }
  | { state: "ready"; review: GmailPassportPendingRecovery }
  | { state: "invalid" };

type GmailPassportRecoveryStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;
const GMAIL_PASSPORT_RECOVERY_KEY = "bhg.gmail.passport-pending.v1";
const MAX_GMAIL_PASSPORT_RECOVERY_BYTES = 2048;

function memoryRecoveryStorage(): GmailPassportRecoveryStorage {
  const values = new Map<string, string>();
  return {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => { values.set(key, value); },
    removeItem: (key) => { values.delete(key); },
  };
}

const unavailableRecoveryStorage: GmailPassportRecoveryStorage = {
  getItem: () => { throw new Error("Passport recovery session storage is unavailable"); },
  setItem: () => { throw new Error("Passport recovery session storage is unavailable"); },
  removeItem: () => { throw new Error("Passport recovery session storage is unavailable"); },
};

function defaultRecoveryStorage(): GmailPassportRecoveryStorage {
  if (typeof window === "undefined") return memoryRecoveryStorage();
  try {
    if (window.sessionStorage) return window.sessionStorage;
  } catch {
    // Without the digest marker, a lost create response cannot be bound after remount.
  }
  return unavailableRecoveryStorage;
}

function validRecoveryMarker(value: unknown): value is GmailPassportPendingRecovery {
  if (!isRecord(value)) return false;
  const keys = ["version", "storeID", "beforeRevision", "sourceSHA256", "messageSHA256", "quoteSHA256", "reviewSHA256"];
  if (Object.keys(value).length !== keys.length || keys.some((key) => !(key in value))) return false;
  const validRef = (ref: unknown) => typeof ref === "string" && ref.length > 0 && new TextEncoder().encode(ref).byteLength <= 128 && !/[\u0000-\u001f\u007f]/.test(ref);
  return value.version === 1 && validRef(value.storeID) &&
    isSHA256(value.sourceSHA256) && isSHA256(value.messageSHA256) && isSHA256(value.quoteSHA256) && isSHA256(value.reviewSHA256) &&
    typeof value.beforeRevision === "number" && Number.isSafeInteger(value.beforeRevision) && value.beforeRevision >= 0;
}

function readRecoveryMarker(storage: GmailPassportRecoveryStorage): GmailPassportRecoveryState {
  let serialized: string | null;
  try { serialized = storage.getItem(GMAIL_PASSPORT_RECOVERY_KEY); } catch { return { state: "invalid" }; }
  if (serialized === null) return { state: "none" };
  if (new TextEncoder().encode(serialized).byteLength > MAX_GMAIL_PASSPORT_RECOVERY_BYTES) return { state: "invalid" };
  try {
    const parsed: unknown = JSON.parse(serialized);
    if (validRecoveryMarker(parsed)) return { state: "ready", review: parsed };
  } catch {
    // An invalid browser marker must block a new create rather than silently clear it.
  }
  return { state: "invalid" };
}

type JSONFetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

class PassportSaveError extends Error {
  constructor(message: string, readonly status = 0) {
    super(message);
    this.name = "PassportSaveError";
  }
}

class PassportSaveOutcomeUnknown extends Error {
  constructor(readonly review: GmailPassportPendingSave, reason = "Passport save response was not confirmed.") {
    super(`${reason} The save outcome is unknown; no second create request was sent.`);
    this.name = "PassportSaveOutcomeUnknown";
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isSHA256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/iu.test(value);
}

async function recoveryMarkerFor(review: GmailPassportSaveExpectation & { storeID: string; beforeRevision: number }): Promise<GmailPassportPendingRecovery> {
  const reviewSHA256 = await sha256UTF8(JSON.stringify([
    "bhg/passport/gmail-review-recovery/v1", review.storeID, review.beforeRevision,
    review.sourceRef, review.sourceSHA256, review.messageRef, review.messageSHA256,
    review.startByte, review.endByte, review.quoteSHA256, review.title, review.body,
  ]));
  return {
    version: 1, storeID: review.storeID, beforeRevision: review.beforeRevision,
    sourceSHA256: review.sourceSHA256, messageSHA256: review.messageSHA256,
    quoteSHA256: review.quoteSHA256, reviewSHA256,
  };
}

async function requestJSON<T>(fetcher: JSONFetch, path: string, init: RequestInit = {}): Promise<{ value: T; response: Response }> {
  const headers = new Headers(init.headers);
  if (typeof init.body === "string" && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  const response = await fetcher(path, {
    credentials: "same-origin",
    cache: "no-store",
    ...init,
    headers,
  });
  const body = await response.json().catch(() => null) as unknown;
  if (!response.ok) {
    const message = isRecord(body) && typeof body.error === "string"
      ? body.error
      : `Passport request failed with HTTP ${response.status}.`;
    throw new PassportSaveError(message, response.status);
  }
  if (!isRecord(body)) throw new PassportSaveError("BHG returned an incomplete Passport response.", response.status);
  return { value: body as T, response };
}

async function loadPassportSnapshot(fetcher: JSONFetch): Promise<{ snapshot: PassportSnapshot; etag: string }> {
  const { value, response } = await requestJSON<PassportSnapshot>(fetcher, "/api/v1/passport/context/items");
  const etag = response.headers.get("ETag") ?? "";
  if (!value.store_id || !Number.isSafeInteger(value.revision) || value.revision < 0 ||
      !Array.isArray(value.items) || etag !== `"passport-${value.store_id}-${value.revision}"` ||
      value.items.some((item) => !item || typeof item.id !== "string" || !item.id) ||
      new Set(value.items.map((item) => item.id)).size !== value.items.length) {
    throw new PassportSaveError("BHG did not return a complete protected Passport snapshot and revision.", 503);
  }
  return { snapshot: value, etag };
}

function currentVersion(item: PassportItem | undefined): PassportItem["versions"][number] | undefined {
  return item && Array.isArray(item.versions) ? item.versions[item.versions.length - 1] : undefined;
}

function matchesExactReadback(item: PassportItem | undefined, expected: GmailPassportSaveExpectation): boolean {
  const version = currentVersion(item);
  const provenance = version?.provenance;
  return item?.kind === "note" && Array.isArray(item.versions) && item.versions.length === 1 && version?.number === 1 &&
    version.title === expected.title && version.body === expected.body &&
    provenance?.source_kind === "gmail" && provenance.source_id === expected.sourceRef &&
    provenance.source_ref === expected.sourceRef && provenance.source_sha256 === expected.sourceSHA256 &&
    provenance.message_ref === expected.messageRef && provenance.message_sha256 === expected.messageSHA256 &&
    provenance.start_byte === expected.startByte && provenance.end_byte === expected.endByte &&
    provenance.quote_sha256 === expected.quoteSHA256 && provenance.capture_mode === "owner_selected" &&
    provenance.review_state === "owner_reviewed" && provenance.model_name === undefined &&
    provenance.model_digest === undefined && provenance.model_qualification_status === undefined;
}

function receiptForExactItem(item: PassportItem, review: GmailPassportSaveExpectation, storeID: string, revision: number): GmailPassportSaveReceipt {
  return {
    item_id: item.id,
    store_id: storeID,
    revision,
    source_ref: review.sourceRef,
    source_sha256: review.sourceSHA256,
    message_ref: review.messageRef,
    message_sha256: review.messageSHA256,
    start_byte: review.startByte,
    end_byte: review.endByte,
    quote_sha256: review.quoteSHA256,
  };
}

async function exactSaveExpectation(input: GmailPassportSaveInput): Promise<GmailPassportSaveExpectation> {
  const title = input.title.trim();
  const body = input.body.trim();
  const { source, message, selection } = input;
  if (!source.source_ref || !isSHA256(source.sha256) || !message.message_ref || typeof message.body_text !== "string" ||
      !title || title.length > 120 || !body || body.length > 8000 ||
      !Number.isSafeInteger(selection.startByte) || !Number.isSafeInteger(selection.endByte) ||
      selection.startByte < 0 || selection.endByte <= selection.startByte || !selection.quote) {
    throw new Error("Choose one exact Gmail passage and enter owner-authored Passport wording first.");
  }

  const messageBytes = new TextEncoder().encode(message.body_text);
  const roundTrippedMessage = new TextDecoder("utf-8", { fatal: true }).decode(messageBytes);
  if (roundTrippedMessage !== message.body_text || selection.endByte > messageBytes.byteLength ||
      new TextDecoder("utf-8", { fatal: true }).decode(messageBytes.slice(selection.startByte, selection.endByte)) !== selection.quote) {
    throw new Error("The selected passage does not match complete UTF-8 bytes in this exact Gmail message.");
  }
  const sourceSHA256 = source.sha256.toLowerCase();
  const messageSHA256 = await sha256UTF8(message.body_text);
  const quoteSHA256 = await sha256UTF8(selection.quote);
  return {
    title, body, sourceRef: source.source_ref, sourceSHA256,
    messageRef: message.message_ref, messageSHA256,
    startByte: selection.startByte, endByte: selection.endByte, quoteSHA256,
  };
}

export async function saveGmailPassageToPassport(input: GmailPassportSaveInput): Promise<GmailPassportSaveReceipt> {
  return saveGmailPassageBound(input);
}

async function saveGmailPassageBound(
  input: GmailPassportSaveInput,
  options: {
    expectedStoreID?: string;
    onPrepared?: (review: GmailPassportPendingSave) => Promise<string>;
    recoveryKey?: string;
  } = {},
): Promise<GmailPassportSaveReceipt> {
  const fetcher = input.fetcher ?? fetch;
  const expected = await exactSaveExpectation(input);
  const { title, body } = expected;
  const { source, message, selection } = input;

  const { value: owner } = await requestJSON<{ verified: boolean }>(fetcher, "/api/v1/owner-session/status");
  if (owner.verified !== true) throw new PassportSaveError("Verify the BHG owner session before saving Gmail context to Passport.", 401);

  const { value: status } = await requestJSON<PassportStatus>(fetcher, "/api/v1/passport/data/status");
  if (!status.configured || !status.context_available || status.storage?.locked !== false ||
      status.storage?.real_data_import_allowed !== true) {
    const reason = status.storage?.reason || "The service-owned protected Passport store is unavailable or not qualified.";
    throw new PassportSaveError(`${reason} BHG did not save personal context.`, 503);
  }

  const before = await loadPassportSnapshot(fetcher);
  if (input.reviewStillCurrent && !input.reviewStillCurrent()) {
    throw new PassportSaveError("Owner, protected-store, source, or passage review scope changed before Passport create. Reopen the exact review; no create POST was sent.");
  }
  if (options.expectedStoreID && before.snapshot.store_id !== options.expectedStoreID) {
    throw new PassportSaveError("The protected Passport store changed since this exact pending save. No create request was sent.");
  }
  const review: GmailPassportPendingSave = {
    ...expected,
    storeID: before.snapshot.store_id, beforeRevision: before.snapshot.revision,
    beforeETag: before.etag, beforeItemIDs: before.snapshot.items.map((item) => item.id),
  };
  const idempotencyKey = options.onPrepared ? await options.onPrepared(review) : options.recoveryKey;
  if (input.reviewStillCurrent && !input.reviewStillCurrent()) {
    throw new PassportSaveError("Owner, protected-store, source, or passage review scope changed before Passport create. Reopen the exact review; no create POST was sent.");
  }
  const savePath = `/api/v1/passport/context/gmail/${encodeURIComponent(source.source_ref)}/${encodeURIComponent(message.message_ref)}`;
  let mutation: PassportMutation;
  let replayed = false;
  try {
    const posted = await requestJSON<PassportMutation>(fetcher, savePath, {
      method: "POST",
      headers: { "If-Match": before.etag, ...(idempotencyKey ? { "Idempotency-Key": idempotencyKey } : {}) },
      body: JSON.stringify({
        title,
        body,
        start_byte: selection.startByte,
        end_byte: selection.endByte,
        quote: selection.quote,
        confirm_exact_passage: true,
      }),
    });
    if (posted.response.status !== 201 && (posted.response.status !== 200 || posted.value.replayed !== true)) {
      throw new PassportSaveOutcomeUnknown(review);
    }
    mutation = posted.value;
    replayed = posted.response.status === 200;
  } catch (cause) {
    if (cause instanceof PassportSaveError && cause.status >= 400 && cause.status < 500 && cause.status !== 408) throw cause;
    if (cause instanceof PassportSaveOutcomeUnknown) throw cause;
    throw new PassportSaveOutcomeUnknown(review);
  }
  if (input.reviewStillCurrent && !input.reviewStillCurrent()) {
    throw new PassportSaveOutcomeUnknown(review, "Owner access or the exact source or passage review changed during Passport create.");
  }
  if (!mutation.readback_verified || !mutation.item?.id || !matchesExactReadback(mutation.item, review) ||
      mutation.store_id !== review.storeID ||
      (replayed ? mutation.revision < 1 || mutation.revision > review.beforeRevision || !review.beforeItemIDs.includes(mutation.item.id)
        : mutation.replayed === true || review.beforeItemIDs.includes(mutation.item.id) || mutation.revision !== review.beforeRevision + 1)) {
    throw new PassportSaveOutcomeUnknown(review, "Passport did not verify the exact save response.");
  }

  let after: { snapshot: PassportSnapshot; etag: string };
  try {
    after = await loadPassportSnapshot(fetcher);
  } catch {
    throw new PassportSaveOutcomeUnknown(review, "Fresh Passport readback was unavailable.");
  }
  if (input.reviewStillCurrent && !input.reviewStillCurrent()) {
    throw new PassportSaveOutcomeUnknown(review, "Owner access or the exact source or passage review changed during Passport readback.");
  }
  const matches = after.snapshot.items.filter((item) => item.id === mutation.item.id && matchesExactReadback(item, review));
  if (after.snapshot.store_id !== review.storeID || after.snapshot.revision < mutation.revision ||
      !replayed && after.snapshot.revision !== mutation.revision || matches.length !== 1) {
    throw new PassportSaveOutcomeUnknown(review, "Fresh Passport readback did not match the exact Gmail passage and wording.");
  }
  const receipt = receiptForExactItem(matches[0], review, after.snapshot.store_id, after.snapshot.revision);
  return replayed ? { ...receipt, replayed: true } : receipt;
}

export type GmailPassportSaveRecovery =
  | { state: "unknown" }
  | { state: "observed_exact_item"; receipt: GmailPassportSaveReceipt };

/** An unknown create is checked by reads only; a matching item is an observation, not proof of which POST made it. */
export async function reconcileGmailPassportSave(review: GmailPassportPendingSave, fetcher: JSONFetch = fetch): Promise<GmailPassportSaveRecovery> {
  const { value: owner } = await requestJSON<{ verified: boolean }>(fetcher, "/api/v1/owner-session/status");
  if (owner.verified !== true) throw new PassportSaveError("Verify the BHG owner session before reading the uncertain Passport save.", 401);
  const { value: status } = await requestJSON<PassportStatus>(fetcher, "/api/v1/passport/data/status");
  if (!status.configured || !status.context_available || status.storage?.locked !== false ||
      status.storage?.real_data_import_allowed !== true) {
    throw new PassportSaveError("The protected Passport store is unavailable for exact save readback.", 503);
  }
  const after = await loadPassportSnapshot(fetcher);
  if (review.beforeETag !== `"passport-${review.storeID}-${review.beforeRevision}"` ||
      after.snapshot.store_id !== review.storeID || after.snapshot.revision !== review.beforeRevision + 1) {
    return { state: "unknown" };
  }
  const priorIDs = new Set(review.beforeItemIDs);
  const afterIDs = new Set(after.snapshot.items.map((item) => item.id));
  const newItems = after.snapshot.items.filter((item) => !priorIDs.has(item.id));
  if (after.snapshot.items.length !== priorIDs.size + 1 ||
      !review.beforeItemIDs.every((id) => afterIDs.has(id)) ||
      newItems.length !== 1 || !matchesExactReadback(newItems[0], review)) {
    return { state: "unknown" };
  }
  return { state: "observed_exact_item", receipt: receiptForExactItem(newItems[0], review, after.snapshot.store_id, after.snapshot.revision) };
}

/** The in-memory lock prevents a second create while this exact mounted review remains alive. */
export class GmailPassportSaveSession {
  private pending: GmailPassportPendingSave | null = null;
  private inFlight = false;

  constructor(private readonly recoveryStorage: GmailPassportRecoveryStorage = defaultRecoveryStorage()) {}

  pendingReview(): GmailPassportPendingSave | null {
    return this.pending ? { ...this.pending, beforeItemIDs: [...this.pending.beforeItemIDs] } : null;
  }

  recoveryState(): GmailPassportRecoveryState {
    return readRecoveryMarker(this.recoveryStorage);
  }

  private persistRecovery(review: GmailPassportPendingRecovery) {
    if (this.recoveryState().state !== "none") {
      throw new PassportSaveError("Another exact Passport save has an unresolved outcome. No distinct create request was sent.");
    }
    const serialized = JSON.stringify(review);
    if (new TextEncoder().encode(serialized).byteLength > MAX_GMAIL_PASSPORT_RECOVERY_BYTES) {
      throw new PassportSaveError("The exact Passport recovery marker exceeded its private session bound. No create request was sent.");
    }
    try { this.recoveryStorage.setItem(GMAIL_PASSPORT_RECOVERY_KEY, serialized); } catch {
      throw new PassportSaveError("BHG could not retain the exact save fingerprint for recovery. No create request was sent.");
    }
    const retained = this.recoveryState();
    if (retained.state !== "ready" || retained.review.reviewSHA256 !== review.reviewSHA256) {
      throw new PassportSaveError("BHG could not verify the exact save fingerprint before writing. No create request was sent.");
    }
  }

  private clearRecovery(review: GmailPassportPendingRecovery) {
    const current = this.recoveryState();
    if (current.state === "ready" && current.review.storeID === review.storeID && current.review.reviewSHA256 === review.reviewSHA256) {
      try { this.recoveryStorage.removeItem(GMAIL_PASSPORT_RECOVERY_KEY); } catch { /* Keep the marker fail-closed if storage removal fails. */ }
    }
  }

  async save(input: GmailPassportSaveInput): Promise<GmailPassportSaveReceipt> {
    if (this.pending || this.inFlight) {
      throw new PassportSaveError("Another Passport create is blocked while this save outcome is unknown. Read exact status; no retry was sent.");
    }
    if (this.recoveryState().state !== "none") {
      throw new PassportSaveError("A pending exact Passport save blocks a new request. Recover the original reviewed request first; no create POST was sent.");
    }
    this.inFlight = true;
    let prepared: GmailPassportPendingRecovery | null = null;
    try {
      const saved = await saveGmailPassageBound(input, { onPrepared: async (review) => {
        const marker = await recoveryMarkerFor(review);
        this.persistRecovery(marker);
        prepared = marker;
        return marker.reviewSHA256;
      } });
      if (prepared) this.clearRecovery(prepared);
      return saved;
    } catch (cause) {
      if (cause instanceof PassportSaveOutcomeUnknown) this.pending = cause.review;
      else if (prepared) this.clearRecovery(prepared);
      throw cause;
    } finally {
      this.inFlight = false;
    }
  }

  async recoverExact(input: GmailPassportSaveInput): Promise<GmailPassportSaveReceipt> {
    if (this.pending || this.inFlight) {
      throw new PassportSaveError("The mounted unknown save requires read-only status reconciliation; no second create POST was sent.");
    }
    const recovery = this.recoveryState();
    if (recovery.state !== "ready") {
      throw new PassportSaveError("No valid exact Passport recovery fingerprint is available. No create POST was sent.");
    }
    const expected = await exactSaveExpectation(input);
    const candidate = await recoveryMarkerFor({ ...expected, storeID: recovery.review.storeID, beforeRevision: recovery.review.beforeRevision });
    if (JSON.stringify(candidate) !== JSON.stringify(recovery.review)) {
      throw new PassportSaveError("This source, passage, or owner wording differs from the pending exact save. No new create POST was sent.");
    }
    this.inFlight = true;
    try {
      const saved = await saveGmailPassageBound(input, {
        expectedStoreID: recovery.review.storeID,
        recoveryKey: recovery.review.reviewSHA256,
      });
      this.clearRecovery(recovery.review);
      return saved;
    } catch (cause) {
      if (cause instanceof PassportSaveOutcomeUnknown) this.pending = cause.review;
      throw cause;
    } finally {
      this.inFlight = false;
    }
  }

  async recheck(fetcher: JSONFetch = fetch, reviewStillCurrent: () => boolean = () => true): Promise<GmailPassportSaveRecovery> {
    if (!this.pending || this.inFlight) throw new PassportSaveError("There is no available exact Passport save review to recheck.");
    this.inFlight = true;
    try {
      const result = await reconcileGmailPassportSave(this.pending, fetcher);
      if (result.state === "observed_exact_item") {
        if (!reviewStillCurrent()) return { state: "unknown" };
        this.pending = null;
        const recovery = this.recoveryState();
        if (recovery.state === "ready") this.clearRecovery(recovery.review);
      }
      return result;
    } finally {
      this.inFlight = false;
    }
  }
}

export function GmailPassportSavePendingNotice({ review, busy, canRecheck = true, onRecheck }: {
  review: GmailPassportPendingSave;
  busy: boolean;
  canRecheck?: boolean;
  onRecheck: () => void;
}) {
  return (
    <section className="gmail-source-review__gate" role="alert" aria-label="Passport save outcome unknown">
      <strong>Save outcome unknown.</strong>
      <p>The create response or its readback was not confirmed. Another save is blocked for this mounted review; no create POST will be retried.</p>
      <p>Exact review: source <code>{review.sourceRef}</code> · SHA-256 <code>{review.sourceSHA256}</code>, message <code>{review.messageRef}</code> · SHA-256 <code>{review.messageSHA256}</code>, bytes {review.startByte}–{review.endByte}, quote SHA-256 <code>{review.quoteSHA256}</code>. Passport checkpoint <code>{review.storeID}</code> revision {review.beforeRevision}.</p>
      <button type="button" onClick={onRecheck} disabled={busy || !canRecheck}>{busy ? "Reading exact status…" : "Read exact Passport status"}</button>
      {!canRecheck && <p>Verify the owner session and reopen the exact source review before checking this pending save.</p>}
      <p>This mounted review uses read-only status checks while the outcome is unknown. A bounded fingerprint, with no message text or owner wording, remains in this browser session for deliberate recovery after remount. The protected store keeps a durable exact-request create journal. After reopening, reselect the same passage and re-enter the same wording; BHG checks the fingerprint before any recovery POST and requires fresh exact readback. A different request stays blocked.</p>
    </section>
  );
}

function GmailPassportRemountRecoveryNotice({ review, matchesMessage }: { review: GmailPassportPendingRecovery; matchesMessage: boolean }) {
  return (
    <section className="gmail-source-review__gate" role="alert" aria-label="Recover pending Passport save">
      <strong>Previous Passport save outcome unknown.</strong>
      <p>The protected create journal can safely replay only the original exact request. Reselect the same passage and re-enter the identical title and wording, then deliberately recover it. BHG compares the stored digest before any POST and verifies the returned item and citation with a fresh Passport read.</p>
      <p>Pending review: source SHA-256 <code>{review.sourceSHA256}</code>, message SHA-256 <code>{review.messageSHA256}</code>, quote SHA-256 <code>{review.quoteSHA256}</code>. Protected store <code>{review.storeID}</code> at revision {review.beforeRevision}.</p>
      {!matchesMessage && <p>Open the exact saved source and message before recovery. Other Passport creates remain blocked in this browser session.</p>}
      <p>The browser retains only this bounded fingerprint, not message text, the selected quote, title, or owner wording.</p>
    </section>
  );
}

function errorMessage(cause: unknown): string {
  if (cause instanceof PassportSaveError && cause.status === 401) return cause.message;
  if (cause instanceof PassportSaveError && cause.status === 403) return "This private Passport belongs to a different BHG owner.";
  if (cause instanceof PassportSaveError && cause.status === 503) return cause.message;
  return cause instanceof Error ? cause.message : "BHG could not complete the protected Passport save.";
}

function selectedPassageKey(selection: UTF8Selection | null): string | null {
  return selection ? JSON.stringify([selection.startByte, selection.endByte, selection.quote]) : null;
}

export function GmailPassportPassageReview({
  source,
  message,
  ownerVerified,
  sourceReadAllowed = false,
  passportSaveAllowed = false,
  saveBlockedReason,
  wakeBinding = null,
  onAgentSourceSelection,
  onSaveVerified,
  fetcher,
  recoveryStorage,
}: {
  source: GmailPassportSource;
  message: GmailPassportMessage;
  ownerVerified: boolean;
  sourceReadAllowed?: boolean;
  passportSaveAllowed?: boolean;
  saveBlockedReason?: string;
  wakeBinding?: GmailAgentWakeBinding | null;
  onAgentSourceSelection?: (update: GmailAgentSourceSelectionUpdate) => void;
  onSaveVerified?: (receipt: GmailPassportSaveReceipt) => void;
  fetcher?: JSONFetch;
  recoveryStorage?: GmailPassportRecoveryStorage;
}) {
  const reviewKey = JSON.stringify([source.source_ref, source.sha256, message.message_ref, message.body_text]);
  const [selectedReview, setSelectedReview] = useState<{ key: string; selection: UTF8Selection } | null>(null);
  const selection = selectedReview?.key === reviewKey ? selectedReview.selection : null;
  const selectionKey = selectedPassageKey(selection);
  const exactSelectionReviewKey = JSON.stringify([reviewKey, selectionKey]);
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [savedReceipt, setSavedReceipt] = useState<{ key: string; receipt: GmailPassportSaveReceipt } | null>(null);
  const receipt = savedReceipt?.key === reviewKey ? savedReceipt.receipt : null;
  const [receiptObservedAfterUnknown, setReceiptObservedAfterUnknown] = useState(false);
  const [pendingSave, setPendingSave] = useState<GmailPassportPendingSave | null>(null);
  const [pendingReviewKey, setPendingReviewKey] = useState<string | null>(null);
  const [saveSession] = useState(() => new GmailPassportSaveSession(recoveryStorage));
  const [recoveryState, setRecoveryState] = useState(() => saveSession.recoveryState());
  const [recoveryCandidate, setRecoveryCandidate] = useState<{ key: string; matches: boolean } | null>(null);
  const [messageDigest, setMessageDigest] = useState<{ key: string; sha256: string } | null>(null);
  const messageSHA256 = messageDigest?.key === reviewKey ? messageDigest.sha256 : null;
  const recoveryInputRevision = useRef(0);
  const publishedSelection = useRef(false);
  const currentReview = useRef({ reviewKey, selectionKey, messageSHA256, ownerVerified, sourceReadAllowed, passportSaveAllowed, mounted: true, generation: 0 });
  if (currentReview.current.reviewKey !== reviewKey || currentReview.current.selectionKey !== selectionKey ||
      currentReview.current.messageSHA256 !== messageSHA256 || currentReview.current.ownerVerified !== ownerVerified ||
      currentReview.current.sourceReadAllowed !== sourceReadAllowed || currentReview.current.passportSaveAllowed !== passportSaveAllowed) {
    currentReview.current.generation += 1;
  }
  currentReview.current = { reviewKey, selectionKey, messageSHA256, ownerVerified, sourceReadAllowed, passportSaveAllowed,
    mounted: true, generation: currentReview.current.generation };
  const recoveryCandidateKey = JSON.stringify([currentReview.current.generation, recoveryInputRevision.current,
    recoveryState.state === "ready" ? recoveryState.review.reviewSHA256 : ""]);
  const recoveryMatchesRequest = recoveryCandidate?.key === recoveryCandidateKey && recoveryCandidate.matches;
  const recoveryMatchesMessage = recoveryState.state === "ready" &&
    recoveryState.review.sourceSHA256 === source.sha256.toLowerCase() &&
    recoveryState.review.messageSHA256 === messageSHA256;

  useEffect(() => {
    currentReview.current.mounted = true;
    return () => { currentReview.current.mounted = false; };
  }, []);

  useEffect(() => {
    setSelectedReview(null);
    setTitle("");
    setBody("");
    setError("");
    setSavedReceipt(null);
  }, [reviewKey]);

  useEffect(() => {
    let active = true;
    setMessageDigest(null);
    void sha256UTF8(message.body_text).then((digest) => {
      if (active) setMessageDigest({ key: reviewKey, sha256: digest });
    }).catch(() => {
      if (active) setMessageDigest(null);
    });
    return () => { active = false; };
  }, [reviewKey, message.body_text]);

  useEffect(() => {
    if (recoveryState.state !== "ready" || !recoveryMatchesMessage || !selection || !title.trim() || !body.trim()) return;
    let active = true;
    void exactSaveExpectation({ source, message, selection, title, body })
      .then((expected) => recoveryMarkerFor({ ...expected, storeID: recoveryState.review.storeID,
        beforeRevision: recoveryState.review.beforeRevision }))
      .then((candidate) => {
        if (active) setRecoveryCandidate({ key: recoveryCandidateKey,
          matches: JSON.stringify(candidate) === JSON.stringify(recoveryState.review) });
      }).catch(() => {
        if (active) setRecoveryCandidate({ key: recoveryCandidateKey, matches: false });
      });
    return () => { active = false; };
  }, [recoveryState, recoveryMatchesMessage, recoveryCandidateKey, source, message, selection, title, body]);

  useEffect(() => {
    let active = true;
    const selectionKey = JSON.stringify([source.source_ref, message.message_ref]);
    if (!onAgentSourceSelection) return () => { active = false; };
    if (!selection) {
      if (publishedSelection.current) onAgentSourceSelection({ selection_key: selectionKey, event: null });
      publishedSelection.current = false;
    } else {
      void buildGmailAgentSourceSelection({
        source,
        message,
        selection,
        wake: wakeBinding,
        ownerVerified,
        sourceReadAllowed,
      }).then((event) => {
        if (!active) return;
        if (event) {
          publishedSelection.current = true;
          onAgentSourceSelection({ selection_key: selectionKey, event });
        } else if (publishedSelection.current) {
          publishedSelection.current = false;
          onAgentSourceSelection({ selection_key: selectionKey, event: null });
        }
      }).catch(() => {
        if (!active || !publishedSelection.current) return;
        publishedSelection.current = false;
        onAgentSourceSelection({ selection_key: selectionKey, event: null });
      });
    }
    return () => {
      active = false;
      if (publishedSelection.current) {
        publishedSelection.current = false;
        onAgentSourceSelection({ selection_key: selectionKey, event: null });
      }
    };
  }, [source, message, selection, ownerVerified, sourceReadAllowed, wakeBinding, onAgentSourceSelection]);

  function updateSelection(textarea: HTMLTextAreaElement) {
    if (saveSession.pendingReview()) return;
    const next = selectedTextToUTF8Range(message.body_text, textarea.selectionStart, textarea.selectionEnd);
    const nextKey = selectedPassageKey(next);
    if (currentReview.current.selectionKey !== nextKey) {
      currentReview.current.selectionKey = nextKey;
      currentReview.current.generation += 1;
      setTitle("");
      setBody("");
    }
    setSelectedReview(next ? { key: reviewKey, selection: next } : null);
    setSavedReceipt(null);
    setError(next ? "" : "Select one nonempty complete passage from this message.");
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!ownerVerified || !sourceReadAllowed || !passportSaveAllowed || !selection || !messageSHA256 || busy ||
        saveSession.pendingReview() || recoveryState.state === "invalid" ||
        (recoveryState.state === "ready" && !recoveryMatchesRequest)) return;
    setBusy(true);
    setError("");
    setSavedReceipt(null);
    try {
      const generation = currentReview.current.generation;
      const input = { source, message, selection, title, body, fetcher, reviewStillCurrent: () => {
        const current = currentReview.current;
        return current.mounted && current.ownerVerified && current.sourceReadAllowed && current.passportSaveAllowed &&
          current.reviewKey === reviewKey && current.selectionKey === selectionKey && current.messageSHA256 === messageSHA256 &&
          current.generation === generation;
      } };
      const saved = recoveryState.state === "ready" ? await saveSession.recoverExact(input) : await saveSession.save(input);
      if (currentReview.current.mounted && currentReview.current.ownerVerified && currentReview.current.sourceReadAllowed &&
          currentReview.current.passportSaveAllowed && currentReview.current.reviewKey === reviewKey &&
          currentReview.current.selectionKey === selectionKey && currentReview.current.messageSHA256 === messageSHA256 &&
          currentReview.current.generation === generation) {
        setSavedReceipt({ key: reviewKey, receipt: saved });
        onSaveVerified?.(saved);
      }
      setReceiptObservedAfterUnknown(false);
      setRecoveryState(saveSession.recoveryState());
      setSelectedReview(null);
      setTitle("");
      setBody("");
    } catch (cause) {
      const pending = saveSession.pendingReview();
      setPendingSave(pending);
      setPendingReviewKey(pending ? exactSelectionReviewKey : null);
      setRecoveryState(saveSession.recoveryState());
      setError(errorMessage(cause));
    } finally {
      setBusy(false);
    }
  }

  async function recheckSave() {
    if (!saveSession.pendingReview() || busy || pendingReviewKey !== exactSelectionReviewKey ||
        !currentReview.current.mounted || currentReview.current.reviewKey !== reviewKey ||
        currentReview.current.selectionKey !== selectionKey ||
        !ownerVerified || !sourceReadAllowed || !passportSaveAllowed) return;
    const generation = currentReview.current.generation;
    const reviewStillCurrent = () => {
      const current = currentReview.current;
      return current.mounted && current.ownerVerified && current.sourceReadAllowed && current.passportSaveAllowed &&
        current.reviewKey === reviewKey && current.selectionKey === selectionKey &&
        current.messageSHA256 === messageSHA256 && current.generation === generation;
    };
    setBusy(true);
    setError("");
    try {
      const result = await saveSession.recheck(fetcher, reviewStillCurrent);
      if (result.state === "observed_exact_item") {
        if (reviewStillCurrent()) {
          setSavedReceipt({ key: reviewKey, receipt: result.receipt });
          onSaveVerified?.(result.receipt);
        }
        setReceiptObservedAfterUnknown(true);
        setPendingSave(null);
        setPendingReviewKey(null);
        setRecoveryState(saveSession.recoveryState());
        setSelectedReview(null);
        setTitle("");
        setBody("");
      } else {
        setError("The exact save outcome is still unknown. No create request was retried; this review remains locked.");
      }
    } catch (cause) {
      setError(`${errorMessage(cause)} The save outcome remains unknown; no create request was retried.`);
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="gmail-source-review__passport" aria-label={`Save a selected passage from ${message.subject || "Gmail message"} to Passport`}>
      <h5>Save reviewed passage to Passport</h5>
      <p>Source <code>{source.source_ref}</code> · SHA-256 <code>{source.sha256}</code>. Message <code>{message.message_ref || "reference unavailable"}</code> · displayed text SHA-256 <code>{messageSHA256 ?? "calculating exact message digest"}</code>. Select an exact passage below, then enter your own wording. Owner access and the qualified protected store are checked again before saving; there is no memory fallback.</p>
      {ownerVerified && sourceReadAllowed && passportSaveAllowed && <p className="gmail-source-review__notice" role="status">Exact protected source readback is current for manual Passport review. A retained BHG copy can be reviewed after Gmail disconnect; the owner and qualified Passport store are checked again before save.</p>}
      <textarea
        aria-label={`Select an exact passage from ${message.subject || "Gmail message"}`}
        value={message.body_text}
        readOnly
        disabled={!!pendingSave || recoveryState.state === "invalid" || (recoveryState.state === "ready" && !recoveryMatchesMessage)}
        onSelect={(event) => updateSelection(event.currentTarget)}
        onKeyUp={(event) => updateSelection(event.currentTarget)}
        onMouseUp={(event) => updateSelection(event.currentTarget)}
      />
      {!ownerVerified && <p className="gmail-source-review__gate" role="status">Verify the BHG owner session before Passport save is available.</p>}
      {ownerVerified && !passportSaveAllowed && <p className="gmail-source-review__gate" role="status">{saveBlockedReason || "This source review is no longer current for Passport save. Refresh protected sources and reopen the exact source. A retained BHG copy can be reviewed after Gmail disconnect."}</p>}
      {recoveryState.state === "invalid" && <p className="gmail-source-review__gate" role="alert">BHG cannot retain or verify the exact save fingerprint in this browser session. New Passport creates are blocked; inspect the protected Passport item before taking another action.</p>}
      {recoveryState.state === "ready" && !pendingSave && <GmailPassportRemountRecoveryNotice review={recoveryState.review} matchesMessage={recoveryMatchesMessage} />}
      {recoveryState.state === "ready" && recoveryMatchesMessage && selection && title.trim() && body.trim() && !recoveryMatchesRequest &&
        <p className="gmail-source-review__gate" role="status">The complete original source, message, passage, and owner wording fingerprint is not confirmed. Recovery remains locked; no create request was sent.</p>}
      {!selection && <p className="gmail-source-review__selection-hint">Select one complete passage from the message. Its exact quote and UTF-8 byte range are shown before save; provenance digests are verified in the save readback.</p>}
      {selection && <form onSubmit={(event) => void submit(event)}>
        <blockquote><span>SELECTED MESSAGE BYTES {selection.startByte}–{selection.endByte}</span>{selection.quote}</blockquote>
        <label>Context title<input maxLength={120} value={title} onChange={(event) => { recoveryInputRevision.current += 1; setTitle(event.currentTarget.value); }} disabled={busy || !!pendingSave} required /></label>
        <label>Your reviewed context<textarea maxLength={8000} value={body} onChange={(event) => { recoveryInputRevision.current += 1; setBody(event.currentTarget.value); }} disabled={busy || !!pendingSave} required /></label>
        <p>This creates an owner-reviewed note linked to the exact Gmail source, message, and selected bytes. The service verifies the source again and reads the item back before the UI reports success.</p>
        <button type="submit" disabled={!ownerVerified || !sourceReadAllowed || !passportSaveAllowed || !messageSHA256 || busy || !!pendingSave || recoveryState.state === "invalid" ||
          (recoveryState.state === "ready" && !recoveryMatchesRequest) || !title.trim() || !body.trim() || !message.message_ref}>
          {busy ? "Saving and verifying readback…" : recoveryState.state === "ready" ? "Recover exact prior save" : "Save to protected Passport"}
        </button>
      </form>}
      {error && <p className="gmail-source-review__error" role="alert">{error}</p>}
      {pendingSave && pendingReviewKey !== exactSelectionReviewKey && <p className="gmail-source-review__gate" role="alert">A Passport save for another exact source, message, or passage has an unknown outcome. Reopen that exact review before a read-only status check. No new create is available.</p>}
      {pendingSave && pendingReviewKey === exactSelectionReviewKey && <GmailPassportSavePendingNotice review={pendingSave} busy={busy}
        canRecheck={ownerVerified && sourceReadAllowed && passportSaveAllowed} onRecheck={() => void recheckSave()} />}
      {receipt && <div className="gmail-source-review__passport-receipt" role="status" aria-live="polite">
        <strong>{receiptObservedAfterUnknown ? "Exact matching Passport item observed after an unknown save response." : receipt.replayed ? "Existing exact Passport item verified after idempotent replay." : "Passport save and fresh readback verified."}</strong>
        <dl>
          <div><dt>Item</dt><dd><code>{receipt.item_id}</code></dd></div>
          <div><dt>Store revision</dt><dd><code>{receipt.store_id}</code> · {receipt.revision}</dd></div>
          <div><dt>Source</dt><dd><code>{receipt.source_ref}</code> · SHA-256 <code>{receipt.source_sha256}</code></dd></div>
          <div><dt>Message</dt><dd><code>{receipt.message_ref}</code> · SHA-256 <code>{receipt.message_sha256}</code></dd></div>
          <div><dt>Selected bytes</dt><dd>{receipt.start_byte}–{receipt.end_byte} · quote SHA-256 <code>{receipt.quote_sha256}</code></dd></div>
        </dl>
        <p>{receiptObservedAfterUnknown ? "A read-only check found one new exact matching item at the next revision. It does not prove which request created it; no second create POST was sent. " : receipt.replayed ? "The protected create journal reported an exact replay of the original item, and fresh Passport readback verified the same citation without a second item. " : ""}The source remains untrusted evidence. Saving context does not change the Gmail message, qualify storage outside its reported contract, or authorize another action.</p>
      </div>}
    </section>
  );
}
