import { useEffect, useRef, useState } from "react";
import "./protector-twin-history-panel.css";

type PersistedHistoryEvent = {
  sequence: number;
  kind: "source.imported" | "source.imported_from_event" | "evidence.span.recorded" | "assertion.accepted_by_owner" | "assertion.retracted";
  entity_type: "source" | "evidence_span" | "assertion";
  entity_id: string;
  occurred_at: string;
  detail_sha256: string;
  previous_event_sha256?: string;
  event_sha256: string;
};

export type ProtectorTwinPersistedHistoryRecord = {
  assertion_id: string;
  assertion_version: number;
  assertion_sha256: string;
  source_id: string;
  source_sha256: string;
  source_byte_length: number;
  span_id: string;
  span_source_id: string;
  span_start_byte: number;
  span_end_byte: number;
  quote_sha256: string;
  events: PersistedHistoryEvent[];
};

export type ProtectorTwinPersistedHistoryResponse = {
  schema_version: "bhg.protector-twin-history-persisted.v1";
  store_id: string;
  revision: number;
  record: ProtectorTwinPersistedHistoryRecord;
  record_sha256: string;
  history_integrity: "stored_event_and_snapshot_digests_verified; integrity aid only";
  data_boundary: "synthetic_privatepersonal_candidate";
  retention: "privatepersonal_candidate_unqualified";
  recovery: "recovered_from_synthetic_privatepersonal_candidate";
  vault_qualification: "not_qualified";
  erasure_guarantee: "not_securely_erased";
  real_data_import_allowed: false;
  source_text_included: false;
  assertion_wording_included: false;
  live_model_grants_included: false;
  provider_writes_enabled: false;
};

export type ProtectorTwinPersistedStoreContext =
  | { status: "ready"; storeID: string; revision: number }
  | { status: "unavailable" | "unqualified" };

export type ProtectorTwinPersistedHistoryOutcome =
  | { status: "ready"; result: ProtectorTwinPersistedHistoryResponse; created: boolean }
  | { status: "missing" | "unavailable" | "blocked" | "stale" | "error"; message: string };

type ProtectorTwinHistoryForgetReceipt = {
  schema_version: "bhg.protector-twin-history-forget.v1";
  store_id: string;
  revision: number;
  assertion_id: string;
  assertion_version: number;
  absent_from_active_store: true;
  forget_scope: "exact_redacted_twin_history_entry_in_active_candidate_only";
  other_copies_affected: false;
  data_boundary: "synthetic_privatepersonal_candidate";
  retention: "privatepersonal_candidate_unqualified";
  recovery: "candidate_only_restart_recovery_unqualified";
  vault_qualification: "not_qualified";
  erasure_guarantee: "not_securely_erased";
  real_data_import_allowed: false;
  provider_writes_enabled: false;
};

type ProtectorTwinHistoryForgetOutcome =
  | { status: "verified"; receipt: ProtectorTwinHistoryForgetReceipt }
  | { status: "uncertain" | "blocked" | "stale" | "unavailable" | "error"; message: string; receipt?: ProtectorTwinHistoryForgetReceipt };

export type ProtectorTwinSessionReviewOutcome =
  | { status: "ready"; record: ProtectorTwinPersistedHistoryRecord; recordSHA256: string }
  | { status: "unavailable" | "blocked" | "error"; message: string };

type ProtectorTwinPersistedHistoryMessage = { status: "missing" | "unavailable" | "blocked" | "stale" | "error"; message: string };

const responseSchema = "bhg.protector-twin-history-persisted.v1";
const integrityClaim = "stored_event_and_snapshot_digests_verified; integrity aid only";
const storeIDPattern = /^pp-[a-f0-9]{32}$/;
const digestPattern = /^[a-f0-9]{64}$/;
const utcTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/;
const sessionHistorySchema = "bhg.protector-twin-history.v1";
const maxSessionHistoryResponseBytes = 64 * 1024;

function isObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function hasExactKeys(value: object, keys: string[]): boolean {
  const actual = Object.keys(value);
  return actual.length === keys.length && keys.every((key) => Object.hasOwn(value, key));
}

function isDigest(value: unknown): value is string {
  return typeof value === "string" && digestPattern.test(value);
}

function hasOutcomeMessage(value: ProtectorTwinPersistedHistoryOutcome | null): value is ProtectorTwinPersistedHistoryMessage {
  return value !== null && "message" in value;
}

function validIdentifier(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= 128 && value.trim() === value &&
    ![...value].some((character) => character <= " " || character.charCodeAt(0) === 127);
}

function validStoreContext(value: ProtectorTwinPersistedStoreContext | null | undefined): value is Extract<ProtectorTwinPersistedStoreContext, { status: "ready" }> {
  return !!value && value.status === "ready" && storeIDPattern.test(value.storeID) &&
    Number.isSafeInteger(value.revision) && value.revision >= 0;
}

function validEventShape(value: unknown): value is PersistedHistoryEvent {
  if (!isObject(value)) return false;
  const hasPrevious = Object.hasOwn(value, "previous_event_sha256");
  if (!(hasPrevious
    ? hasExactKeys(value, ["sequence", "kind", "entity_type", "entity_id", "occurred_at", "detail_sha256", "previous_event_sha256", "event_sha256"])
    : hasExactKeys(value, ["sequence", "kind", "entity_type", "entity_id", "occurred_at", "detail_sha256", "event_sha256"]))) return false;
  return Number.isSafeInteger(value.sequence) && (value.sequence as number) > 0 &&
    (value.kind === "source.imported" || value.kind === "source.imported_from_event" || value.kind === "evidence.span.recorded" ||
      value.kind === "assertion.accepted_by_owner" || value.kind === "assertion.retracted") &&
    (value.entity_type === "source" || value.entity_type === "evidence_span" || value.entity_type === "assertion") &&
    validIdentifier(value.entity_id) && typeof value.occurred_at === "string" && utcTimestampPattern.test(value.occurred_at) &&
    Number.isFinite(Date.parse(value.occurred_at)) && isDigest(value.detail_sha256) &&
    (!hasPrevious || isDigest(value.previous_event_sha256)) && isDigest(value.event_sha256);
}

function validRecordShape(value: unknown, assertionID: string, assertionVersion: number): value is ProtectorTwinPersistedHistoryRecord {
  if (!isObject(value) || !hasExactKeys(value, [
    "assertion_id", "assertion_version", "assertion_sha256", "source_id", "source_sha256", "source_byte_length",
    "span_id", "span_source_id", "span_start_byte", "span_end_byte", "quote_sha256", "events",
  ])) return false;
  if (value.assertion_id !== assertionID || value.assertion_version !== assertionVersion || !isDigest(value.assertion_sha256) ||
      !validIdentifier(value.source_id) || !isDigest(value.source_sha256) || !Number.isSafeInteger(value.source_byte_length) ||
      (value.source_byte_length as number) < 1 || (value.source_byte_length as number) > 1 << 20 ||
      !validIdentifier(value.span_id) || value.span_source_id !== value.source_id ||
      !Number.isSafeInteger(value.span_start_byte) || !Number.isSafeInteger(value.span_end_byte) ||
      (value.span_start_byte as number) < 0 || (value.span_end_byte as number) <= (value.span_start_byte as number) ||
      (value.span_end_byte as number) > (value.source_byte_length as number) || !isDigest(value.quote_sha256) ||
      !Array.isArray(value.events) || (value.events.length !== 3 && value.events.length !== 4)) return false;
  return value.events.every(validEventShape);
}

function canonicalRecordJSON(record: ProtectorTwinPersistedHistoryRecord): string {
  const canonical = {
    assertion_id: record.assertion_id,
    assertion_version: record.assertion_version,
    assertion_sha256: record.assertion_sha256,
    source_id: record.source_id,
    source_sha256: record.source_sha256,
    source_byte_length: record.source_byte_length,
    span_id: record.span_id,
    span_source_id: record.span_source_id,
    span_start_byte: record.span_start_byte,
    span_end_byte: record.span_end_byte,
    quote_sha256: record.quote_sha256,
    events: record.events.map((event) => {
      const canonicalEvent: Record<string, string | number> = {
        sequence: event.sequence,
        kind: event.kind,
        entity_type: event.entity_type,
        entity_id: event.entity_id,
        occurred_at: event.occurred_at,
        detail_sha256: event.detail_sha256,
      };
      if (event.previous_event_sha256 !== undefined) canonicalEvent.previous_event_sha256 = event.previous_event_sha256;
      canonicalEvent.event_sha256 = event.event_sha256;
      return canonicalEvent;
    }),
  };
  // Match encoding/json's default HTML escaping so the digest binds the same bytes as the Go API.
  return JSON.stringify(canonical)
    .replaceAll("&", "\\u0026")
    .replaceAll("<", "\\u003c")
    .replaceAll(">", "\\u003e")
    .replaceAll("\u2028", "\\u2028")
    .replaceAll("\u2029", "\\u2029");
}

async function sha256Hex(value: string): Promise<string | null> {
  try {
    if (!globalThis.crypto?.subtle) return null;
    const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
    return [...new Uint8Array(digest)].map((byte) => byte.toString(16).padStart(2, "0")).join("");
  } catch {
    return null;
  }
}

async function readBoundedUTF8Body(response: Response, maxBytes: number): Promise<string | null> {
  const reader = response.body?.getReader();
  if (!reader) return null;
  const chunks: Uint8Array[] = [];
  let size = 0;
  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.byteLength;
    if (size > maxBytes) {
      await reader.cancel();
      return null;
    }
    chunks.push(value);
  }
  const bytes = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) {
    bytes.set(chunk, offset);
    offset += chunk.byteLength;
  }
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    return null;
  }
}

export async function protectorTwinPersistedRecordSHA256(record: ProtectorTwinPersistedHistoryRecord): Promise<string | null> {
  return sha256Hex(canonicalRecordJSON(record));
}

export function protectorTwinSessionHistoryURL(assertionID: string): string {
  return `/api/v1/twin/assertions/${encodeURIComponent(assertionID)}/history`;
}

async function parseSessionHistoryRecord(
  value: unknown,
  assertionID: string,
  assertionVersion: number,
): Promise<ProtectorTwinPersistedHistoryRecord | null> {
  if (!isObject(value) || !hasExactKeys(value, [
    "schema_version", "assertion", "source", "evidence_span", "history_events", "history_integrity", "data_boundary", "retention",
    "recovery", "vault_qualification", "erasure_guarantee", "integrity_note", "no_external_send",
  ]) || value.schema_version !== sessionHistorySchema || value.history_integrity !== "verified_in_current_process_snapshot" ||
      value.data_boundary !== "process_session_only" || value.retention !== "process_session_only" ||
      value.recovery !== "not_recovered_after_restart" || value.vault_qualification !== "not_qualified" ||
      value.erasure_guarantee !== "not_securely_erased" || value.integrity_note !== "The local hash chain is an integrity aid, not independently authenticated proof or durable storage." ||
      value.no_external_send !== true || !isObject(value.assertion) || !hasExactKeys(value.assertion, ["assertion_id", "assertion_version", "assertion_sha256"]) ||
      value.assertion.assertion_id !== assertionID || value.assertion.assertion_version !== assertionVersion || !isDigest(value.assertion.assertion_sha256) ||
      !isObject(value.source) || !hasExactKeys(value.source, ["source_id", "version_sha256", "byte_length"]) ||
      !validIdentifier(value.source.source_id) || !isDigest(value.source.version_sha256) || !Number.isSafeInteger(value.source.byte_length) ||
      (value.source.byte_length as number) < 1 || (value.source.byte_length as number) > 1 << 20 ||
      !isObject(value.evidence_span) || !hasExactKeys(value.evidence_span, ["span_id", "source_id", "start_byte", "end_byte", "quote_sha256"]) ||
      !validIdentifier(value.evidence_span.span_id) || value.evidence_span.source_id !== value.source.source_id ||
      !Number.isSafeInteger(value.evidence_span.start_byte) || !Number.isSafeInteger(value.evidence_span.end_byte) ||
      (value.evidence_span.start_byte as number) < 0 || (value.evidence_span.end_byte as number) <= (value.evidence_span.start_byte as number) ||
      (value.evidence_span.end_byte as number) > (value.source.byte_length as number) || !isDigest(value.evidence_span.quote_sha256) ||
      !Array.isArray(value.history_events) || (value.history_events.length !== 3 && value.history_events.length !== 4)) return null;

  const sourceID = value.source.source_id;
  const spanID = value.evidence_span.span_id;
  const events = value.history_events as unknown[];
  let previousSequence = 0;
  for (let index = 0; index < events.length; index += 1) {
    const event = events[index];
    if (!validEventShape(event)) return null;
    const expectedKind = index === 0
      ? event.kind === "source.imported" || event.kind === "source.imported_from_event"
      : index === 1 ? event.kind === "evidence.span.recorded"
        : index === 2 ? event.kind === "assertion.accepted_by_owner" : event.kind === "assertion.retracted";
    const expectedEntityType = index === 0 ? "source" : index === 1 ? "evidence_span" : "assertion";
    const expectedEntityID = index === 0 ? sourceID : index === 1 ? spanID : assertionID;
    const previous = index === 0 ? undefined : (events[index - 1] as PersistedHistoryEvent).event_sha256;
    const material = `${event.sequence}\n${event.kind}\n${event.entity_id}\n${event.detail_sha256}\n${event.occurred_at}\n${event.previous_event_sha256 ?? ""}`;
    if (!expectedKind || event.entity_type !== expectedEntityType || event.entity_id !== expectedEntityID ||
        event.sequence <= previousSequence || (index === 0 ? event.previous_event_sha256 !== undefined : event.previous_event_sha256 !== previous) ||
        await sha256Hex(material) !== event.event_sha256) return null;
    previousSequence = event.sequence;
  }
  const record: ProtectorTwinPersistedHistoryRecord = {
    assertion_id: assertionID,
    assertion_version: assertionVersion,
    assertion_sha256: value.assertion.assertion_sha256,
    source_id: sourceID,
    source_sha256: value.source.version_sha256,
    source_byte_length: value.source.byte_length as number,
    span_id: spanID,
    span_source_id: sourceID,
    span_start_byte: value.evidence_span.start_byte as number,
    span_end_byte: value.evidence_span.end_byte as number,
    quote_sha256: value.evidence_span.quote_sha256,
    events: events as PersistedHistoryEvent[],
  };
  return validRecordShape(record, assertionID, assertionVersion) ? record : null;
}

export async function reviewProtectorTwinSessionHistory(
  assertionID: string | null,
  assertionVersion: number | null,
  fetcher: typeof fetch = fetch,
): Promise<ProtectorTwinSessionReviewOutcome> {
  if (!validSelection(assertionID, assertionVersion)) {
    return { status: "blocked", message: "Select one exact assertion ID and version before reviewing its current source history." };
  }
  try {
    const response = await fetcher(protectorTwinSessionHistoryURL(assertionID), {
      method: "GET", credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" },
    });
    if (response.status === 404 || response.status === 503) {
      return { status: "unavailable", message: "The exact current session history is unavailable. No persisted write is enabled." };
    }
    if (response.status === 401 || response.status === 403 || response.status === 409) {
      return { status: "blocked", message: "Owner verification or exact source-history validation blocked review. Refresh the assertion before persisting." };
    }
    if (!response.ok) return { status: "error", message: `BHG could not review current source history (HTTP ${response.status}).` };
    const responseBody = await readBoundedUTF8Body(response, maxSessionHistoryResponseBytes);
    if (responseBody === null) {
      return { status: "blocked", message: "The current session response is missing, invalid UTF-8, or exceeds the bounded source-history size. No persistence is enabled." };
    }
    let payload: unknown;
    try { payload = JSON.parse(responseBody); } catch {
      return { status: "blocked", message: "The current session response was not valid JSON. No persistence is enabled." };
    }
    const record = await parseSessionHistoryRecord(payload, assertionID, assertionVersion as number);
    if (!record) return { status: "blocked", message: "The current session response did not match the exact assertion, source, and redacted history contract." };
    const recordSHA256 = await protectorTwinPersistedRecordSHA256(record);
    if (!recordSHA256) return { status: "unavailable", message: "Local digest verification is unavailable. No persisted write is enabled." };
    return { status: "ready", record, recordSHA256 };
  } catch {
    return { status: "error", message: "The local service could not be reached for this exact session-history review." };
  }
}

async function validPersistedResponse(value: unknown, assertionID: string, assertionVersion: number): Promise<boolean> {
  if (!isObject(value) || !hasExactKeys(value, [
    "schema_version", "store_id", "revision", "record", "record_sha256", "history_integrity", "data_boundary", "retention", "recovery",
    "vault_qualification", "erasure_guarantee", "real_data_import_allowed", "source_text_included", "assertion_wording_included",
    "live_model_grants_included", "provider_writes_enabled",
  ]) || value.schema_version !== responseSchema || !storeIDPattern.test(String(value.store_id)) ||
      !Number.isSafeInteger(value.revision) || (value.revision as number) < 0 || !isDigest(value.record_sha256) ||
      value.history_integrity !== integrityClaim || value.data_boundary !== "synthetic_privatepersonal_candidate" ||
      value.retention !== "privatepersonal_candidate_unqualified" || value.recovery !== "recovered_from_synthetic_privatepersonal_candidate" ||
      value.vault_qualification !== "not_qualified" || value.erasure_guarantee !== "not_securely_erased" ||
      value.real_data_import_allowed !== false || value.source_text_included !== false || value.assertion_wording_included !== false ||
      value.live_model_grants_included !== false || value.provider_writes_enabled !== false ||
      !validRecordShape(value.record, assertionID, assertionVersion)) return false;
  const record = value.record;
  let previousSequence = 0;
  for (let index = 0; index < record.events.length; index += 1) {
    const event = record.events[index];
    const expectedEntityType = index === 0 ? "source" : index === 1 ? "evidence_span" : "assertion";
    const expectedEntityID = index === 0 ? record.source_id : index === 1 ? record.span_id : assertionID;
    const expectedKind = index === 0 ? event.kind === "source.imported" || event.kind === "source.imported_from_event"
      : index === 1 ? event.kind === "evidence.span.recorded"
        : index === 2 ? event.kind === "assertion.accepted_by_owner" : event.kind === "assertion.retracted";
    const previous = index === 0 ? undefined : record.events[index - 1].event_sha256;
    if (event.sequence <= previousSequence || event.entity_type !== expectedEntityType || event.entity_id !== expectedEntityID || !expectedKind ||
        (index === 0 ? event.previous_event_sha256 !== undefined : event.previous_event_sha256 !== previous)) return false;
    const material = `${event.sequence}\n${event.kind}\n${event.entity_id}\n${event.detail_sha256}\n${event.occurred_at}\n${event.previous_event_sha256 ?? ""}`;
    if (await sha256Hex(material) !== event.event_sha256) return false;
    previousSequence = event.sequence;
  }
  const kinds = record.events.map((event) => event.kind);
  if (kinds[0] !== "source.imported" && kinds[0] !== "source.imported_from_event") return false;
  if (kinds[1] !== "evidence.span.recorded" || kinds[2] !== "assertion.accepted_by_owner" ||
      (kinds.length === 4 && kinds[3] !== "assertion.retracted")) return false;
  return await protectorTwinPersistedRecordSHA256(record) === value.record_sha256;
}

function validSelection(assertionID: string | null, assertionVersion: number | null): assertionID is string {
  return typeof assertionID === "string" && validIdentifier(assertionID) && Number.isSafeInteger(assertionVersion) &&
    (assertionVersion as number) > 0;
}

export function protectorTwinPersistedHistoryURL(assertionID: string, assertionVersion: number): string {
  return `/api/v1/twin/persisted-history/assertions/${encodeURIComponent(assertionID)}/versions/${assertionVersion}`;
}

function noStoreContextOutcome(context: ProtectorTwinPersistedStoreContext | null | undefined): { status: "unavailable"; message: string } | null {
  if (validStoreContext(context)) return null;
  return { status: "unavailable", message: "The synthetic privatepersonal repository is unavailable or unqualified. No session-only history fallback is shown." };
}

async function parsePersistedResponse(response: Response, assertionID: string, assertionVersion: number): Promise<ProtectorTwinPersistedHistoryResponse | null> {
  try {
    const payload: unknown = await response.json();
    return await validPersistedResponse(payload, assertionID, assertionVersion) ? payload as ProtectorTwinPersistedHistoryResponse : null;
  } catch {
    return null;
  }
}

export async function readProtectorTwinPersistedHistory(
  assertionID: string | null,
  assertionVersion: number | null,
  context: ProtectorTwinPersistedStoreContext | null | undefined,
  fetcher: typeof fetch = fetch,
): Promise<ProtectorTwinPersistedHistoryOutcome> {
  if (!validSelection(assertionID, assertionVersion)) {
    return { status: "blocked", message: "Select one exact assertion ID and version before reading persisted history." };
  }
  if (!validStoreContext(context)) return noStoreContextOutcome(context)!;
  const exactID = assertionID as string;
  const exactVersion = assertionVersion as number;
  const storeContext = context;
  try {
    const response = await fetcher(protectorTwinPersistedHistoryURL(exactID, exactVersion), {
      method: "GET", credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" },
    });
    if (response.status === 404) {
      return { status: "missing", message: "The active candidate has no persisted record for this exact assertion version. This does not establish whether it was never stored or was forgotten. Session history is not substituted." };
    }
    if (response.status === 503) {
      return { status: "unavailable", message: "The persisted synthetic candidate is unavailable or unqualified. No session history fallback is shown." };
    }
    if (response.status === 401 || response.status === 403 || response.status === 409) {
      return { status: "blocked", message: "Owner verification or persisted-history integrity checks blocked this read." };
    }
    if (!response.ok) return { status: "error", message: `BHG could not read persisted history (HTTP ${response.status}).` };
    const result = await parsePersistedResponse(response, exactID, exactVersion);
    if (!result) return { status: "blocked", message: "The persisted response did not match the exact assertion or synthetic-only contract." };
    if (result.store_id !== storeContext.storeID || result.revision !== storeContext.revision) {
      return { status: "stale", message: "The persisted store identity or revision differs from the supplied current review. Refresh the exact store state." };
    }
    return { status: "ready", result, created: false };
  } catch {
    return { status: "error", message: "The local service could not be reached for this exact persisted-history read." };
  }
}

export async function persistProtectorTwinHistory(
  assertionID: string | null,
  assertionVersion: number | null,
  context: ProtectorTwinPersistedStoreContext | null | undefined,
  reviewedRecordSHA256: string | null | undefined,
  fetcher: typeof fetch = fetch,
): Promise<ProtectorTwinPersistedHistoryOutcome> {
  if (!validSelection(assertionID, assertionVersion)) {
    return { status: "blocked", message: "Select one exact assertion ID and version before persisting history." };
  }
  if (!validStoreContext(context)) return noStoreContextOutcome(context)!;
  const exactID = assertionID as string;
  const exactVersion = assertionVersion as number;
  const storeContext = context;
  if (!isDigest(reviewedRecordSHA256)) {
    return { status: "unavailable", message: "The exact current source-history review digest is absent. No persistence request was sent." };
  }
  try {
    const response = await fetcher(protectorTwinPersistedHistoryURL(exactID, exactVersion), {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { Accept: "application/json", "Content-Type": "application/json" },
      body: JSON.stringify({
        expected_store_id: storeContext.storeID,
        expected_revision: storeContext.revision,
        reviewed_record_sha256: reviewedRecordSHA256,
      }),
    });
    if (response.status === 503) return { status: "unavailable", message: "The synthetic repository or exact fixture verifier is unavailable. No history was persisted." };
    if (response.status === 401 || response.status === 403 || response.status === 409) {
      return { status: "blocked", message: "Owner verification, the exact synthetic fixture verifier, or stored-history integrity checks blocked persistence." };
    }
    if (response.status === 412) return { status: "stale", message: "The exact store revision or reviewed source-history digest changed. No history was persisted." };
    if (response.status === 413) return { status: "blocked", message: "The bounded synthetic history store is full. No history was persisted." };
    if (!response.ok) return { status: "error", message: `BHG could not persist exact history (HTTP ${response.status}).` };
    const result = await parsePersistedResponse(response, exactID, exactVersion);
    if (!result || result.store_id !== storeContext.storeID || result.record_sha256 !== reviewedRecordSHA256) {
      return { status: "blocked", message: "The persistence receipt did not match the exact reviewed record and store." };
    }
    const created = response.status === 201;
    const expectedRevision = created ? storeContext.revision + 1 : storeContext.revision;
    if ((response.status !== 200 && response.status !== 201) || result.revision !== expectedRevision) {
      return { status: "stale", message: "The persistence receipt revision did not match the expected append or exact retry." };
    }
    return { status: "ready", result, created };
  } catch {
    return { status: "error", message: "The local service could not be reached for this exact persistence request." };
  }
}

function validForgetReceipt(
  value: unknown,
  assertionID: string,
  assertionVersion: number,
  context: Extract<ProtectorTwinPersistedStoreContext, { status: "ready" }>,
): value is ProtectorTwinHistoryForgetReceipt {
  if (!isObject(value) || !hasExactKeys(value, [
    "schema_version", "store_id", "revision", "assertion_id", "assertion_version", "absent_from_active_store",
    "forget_scope", "other_copies_affected", "data_boundary", "retention", "recovery", "vault_qualification",
    "erasure_guarantee", "real_data_import_allowed", "provider_writes_enabled",
  ])) return false;
  return Number.isSafeInteger(value.revision) && context.revision < Number.MAX_SAFE_INTEGER &&
    value.schema_version === "bhg.protector-twin-history-forget.v1" && value.store_id === context.storeID &&
    value.revision === context.revision + 1 && value.assertion_id === assertionID && value.assertion_version === assertionVersion &&
    value.absent_from_active_store === true && value.forget_scope === "exact_redacted_twin_history_entry_in_active_candidate_only" &&
    value.other_copies_affected === false && value.data_boundary === "synthetic_privatepersonal_candidate" &&
    value.retention === "privatepersonal_candidate_unqualified" && value.recovery === "candidate_only_restart_recovery_unqualified" &&
    value.vault_qualification === "not_qualified" && value.erasure_guarantee === "not_securely_erased" &&
    value.real_data_import_allowed === false && value.provider_writes_enabled === false;
}

export async function forgetProtectorTwinPersistedHistory(
  assertionID: string | null,
  assertionVersion: number | null,
  context: ProtectorTwinPersistedStoreContext | null | undefined,
  reviewedRecordSHA256: string | null | undefined,
  confirmed: boolean,
  fetcher: typeof fetch = fetch,
): Promise<ProtectorTwinHistoryForgetOutcome> {
  if (!validSelection(assertionID, assertionVersion) || !isDigest(reviewedRecordSHA256) || !confirmed) {
    return { status: "blocked", message: "Review and confirm the exact persisted assertion version before removing it from the active synthetic candidate." };
  }
  if (!validStoreContext(context)) {
    return { status: "unavailable", message: "The synthetic privatepersonal repository is unavailable or unqualified. No forget request was sent." };
  }
  if (context.revision >= Number.MAX_SAFE_INTEGER) {
    return { status: "blocked", message: "The current store revision cannot be represented safely for an exact removal request. No request was sent." };
  }
  const exactID = assertionID as string;
  const exactVersion = assertionVersion as number;
  const storeContext = context;
  let response: Response;
  try {
    response = await fetcher(protectorTwinPersistedHistoryURL(exactID, exactVersion), {
      method: "DELETE", credentials: "same-origin", cache: "no-store",
      headers: { Accept: "application/json", "Content-Type": "application/json" },
      body: JSON.stringify({
        expected_store_id: storeContext.storeID,
        expected_revision: storeContext.revision,
        reviewed_record_sha256: reviewedRecordSHA256,
        confirmed: true,
      }),
    });
  } catch {
    return { status: "uncertain", message: "The forget result is unknown because the local service could not be reached. Do not repeat the action; read the exact persisted record to reconcile." };
  }
  if (response.status === 503) return { status: "unavailable", message: "The synthetic history repository is unavailable. No forget receipt was returned." };
  if (response.status === 401 || response.status === 403 || response.status === 409) {
    return { status: "blocked", message: "Owner verification or persisted-history integrity checks blocked the forget request." };
  }
  if (response.status === 412) return { status: "stale", message: "The exact store revision or reviewed record changed. Review the current persisted record again before any removal." };
  if (response.status === 404) return { status: "uncertain", message: "The service returned no forget receipt. Read the exact persisted record to determine whether it is already absent." };
  if (response.status !== 200) return { status: "error", message: `BHG could not confirm removal (HTTP ${response.status}). Read the exact persisted record to reconcile.` };

  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    return { status: "uncertain", message: "The service response could not be verified. Read the exact persisted record to reconcile." };
  }
  if (!validForgetReceipt(payload, exactID, exactVersion, storeContext)) {
    return { status: "blocked", message: "The forget receipt did not match the exact assertion, store revision, and limited active-candidate scope." };
  }
  const receipt = payload;
  const recovered = await readProtectorTwinPersistedHistory(exactID, exactVersion, {
    status: "ready", storeID: receipt.store_id, revision: receipt.revision,
  }, fetcher);
  if (recovered.status !== "missing") {
    return {
      status: "uncertain", receipt,
      message: "The service returned a valid candidate-only forget receipt, but a follow-up read did not verify absence. Read the exact record again before treating the result as complete.",
    };
  }
  return { status: "verified", receipt };
}

export function ProtectorTwinPersistedHistoryReadout({ result }: { result: ProtectorTwinPersistedHistoryResponse }) {
  const terminalKind = result.record.events.at(-1)?.kind;
  const terminalState = terminalKind === "assertion.retracted"
    ? "retracted or retired"
    : terminalKind === "assertion.accepted_by_owner" ? "owner accepted" : "unverified";
  return (
    <section className="protector-twin-history__readout" aria-labelledby="protector-twin-persisted-title">
      <h3 id="protector-twin-persisted-title">Persisted source-linked history</h3>
      <p className="protector-twin-history__binding">Assertion <strong>{result.record.assertion_id} / version {result.record.assertion_version}</strong> · source <code>{result.record.source_id}</code></p>
      <p className="protector-twin-history__binding">Assertion digest <code>{result.record.assertion_sha256}</code> · source digest <code>{result.record.source_sha256}</code></p>
      <p className="protector-twin-history__binding">Span <code>{result.record.span_id}</code> · bytes {result.record.span_start_byte}–{result.record.span_end_byte} · quote digest <code>{result.record.quote_sha256}</code></p>
      <p className="protector-twin-history__binding">Record digest <code>{result.record_sha256}</code></p>
      <p className="protector-twin-history__state">Recorded terminal state: {terminalState}. This verified stored event sequence does not prove current source authority or whether a correction exists. Review each exact version separately.</p>
      <ol className="protector-twin-history__events">
        {result.record.events.map((event) => <li key={`${event.sequence}-${event.event_sha256}`}><div><strong>{event.kind}</strong><span>Sequence {event.sequence} · {event.occurred_at}</span></div><code aria-label="Event digest">{event.event_sha256}</code></li>)}
      </ol>
      <p className="protector-twin-history__integrity">Stored event and snapshot digests were verified. These are integrity aids, not authenticated proof or rollback protection.</p>
      <p className="protector-twin-history__boundary">Store <code>{result.store_id}</code> · revision {result.revision} · synthetic privatepersonal candidate · vault not qualified · no secure-erasure claim.</p>
    </section>
  );
}

export function canSubmitProtectorTwinForget(
  outcome: ProtectorTwinPersistedHistoryOutcome | null,
  forgetOutcome: ProtectorTwinHistoryForgetOutcome | null,
  confirmed: boolean,
): boolean {
  return outcome?.status === "ready" && forgetOutcome === null && confirmed && isDigest(outcome.result.record_sha256);
}

export default function ProtectorTwinPersistedHistoryPanel({
  assertionID,
  assertionVersion,
  storeContext,
  reviewedRecordSHA256,
}: {
  assertionID: string | null;
  assertionVersion: number | null;
  storeContext: ProtectorTwinPersistedStoreContext | null;
  reviewedRecordSHA256?: string | null;
}) {
  const [busy, setBusy] = useState<"review" | "read" | "persist" | "forget" | null>(null);
  const [outcome, setOutcome] = useState<ProtectorTwinPersistedHistoryOutcome | null>(null);
  const [forgetOutcome, setForgetOutcome] = useState<ProtectorTwinHistoryForgetOutcome | null>(null);
  const [forgetConfirmed, setForgetConfirmed] = useState(false);
  const [reviewOutcome, setReviewOutcome] = useState<ProtectorTwinSessionReviewOutcome | null>(null);
  const [reviewInvalidated, setReviewInvalidated] = useState(false);
  const [currentRevision, setCurrentRevision] = useState<number | null>(validStoreContext(storeContext) ? storeContext.revision : null);
  const generation = useRef(0);
  const reviewKey = `${assertionID ?? ""}:${assertionVersion ?? ""}:${storeContext?.status ?? "missing"}:${validStoreContext(storeContext) ? `${storeContext.storeID}:${storeContext.revision}` : ""}:${reviewedRecordSHA256 ?? ""}`;

  useEffect(() => {
    generation.current += 1;
    setBusy(null);
    setOutcome(null);
    setForgetOutcome(null);
    setForgetConfirmed(false);
    setReviewOutcome(null);
    setReviewInvalidated(false);
    setCurrentRevision(validStoreContext(storeContext) ? storeContext.revision : null);
  }, [reviewKey]);

  const readyContext = validStoreContext(storeContext) && currentRevision !== null
    ? { ...storeContext, revision: currentRevision }
    : null;
  const selectionValid = validSelection(assertionID, assertionVersion);
  const canRead = selectionValid && readyContext !== null && busy === null;
  const currentReviewedDigest = reviewOutcome?.status === "ready"
    ? reviewOutcome.recordSHA256
    : !reviewInvalidated && isDigest(reviewedRecordSHA256) ? reviewedRecordSHA256 : null;
  const canReview = canRead;
  const canPersist = canRead && isDigest(currentReviewedDigest);
  const loadedRecordDigest = outcome?.status === "ready" ? outcome.result.record_sha256 : null;
  const canForget = canRead && canSubmitProtectorTwinForget(outcome, forgetOutcome, forgetConfirmed);

  const run = async (operation: "review" | "read" | "persist") => {
    if ((operation === "review" && !canReview) || (operation === "read" && !canRead) ||
        (operation === "persist" && !canPersist) || !readyContext) return;
    const requestGeneration = ++generation.current;
    setBusy(operation);
    setOutcome(null);
    setForgetConfirmed(false);
    if (operation === "review") {
      setReviewOutcome(null);
      setReviewInvalidated(true);
      const reviewed = await reviewProtectorTwinSessionHistory(assertionID, assertionVersion);
      if (generation.current !== requestGeneration) return;
      setReviewOutcome(reviewed);
      if (reviewed.status === "ready") setReviewInvalidated(false);
      setBusy(null);
      return;
    }
    const next = operation === "read"
      ? await readProtectorTwinPersistedHistory(assertionID, assertionVersion, readyContext)
      : await persistProtectorTwinHistory(assertionID, assertionVersion, readyContext, currentReviewedDigest);
    if (generation.current !== requestGeneration) return;
    setOutcome(next);
    if (operation === "read" && (next.status === "ready" || next.status === "missing")) setForgetOutcome(null);
    if (operation === "persist" && next.status === "ready") setCurrentRevision(next.result.revision);
    if (operation === "persist" && next.status === "stale") {
      setReviewInvalidated(true);
      setReviewOutcome(null);
    }
    setBusy(null);
  };

  const runForget = async () => {
    if (!canForget || !readyContext || !isDigest(loadedRecordDigest)) return;
    const requestGeneration = ++generation.current;
    setBusy("forget");
    setOutcome(null);
    setForgetConfirmed(false);
    const next = await forgetProtectorTwinPersistedHistory(
      assertionID, assertionVersion, readyContext, loadedRecordDigest, forgetConfirmed,
    );
    if (generation.current !== requestGeneration) return;
    setForgetOutcome(next);
    if (next.status === "verified") {
      setCurrentRevision(next.receipt.revision);
      setOutcome(null);
    } else if (next.receipt) {
      setCurrentRevision(next.receipt.revision);
    }
    setForgetConfirmed(false);
    setBusy(null);
  };

  const unavailable = noStoreContextOutcome(storeContext);
  return (
    <section className="protector-twin-history" aria-labelledby="protector-twin-persisted-panel-title">
      <header className="protector-twin-history__header">
        <div><p className="protector-twin-history__eyebrow">F12 · PERSISTED HISTORY</p><h2 id="protector-twin-persisted-panel-title">Review Twin history recovery</h2></div>
        <span className="protector-twin-history__badge">Owner-gated</span>
      </header>
      <p className="protector-twin-history__disclosure">Reads or appends redacted event metadata for one exact assertion version through the synthetic privatepersonal candidate. Persistence requires the caller to supply the exact store identity, revision, and current reviewed-record digest; POST also requires the service-composed synthetic fixture verifier. This panel never substitutes process-session history.</p>
      <p className="protector-twin-history__boundary">Synthetic privatepersonal candidate · vault not qualified · real-data import disabled · no secure-erasure or rollback-protection claim · source excerpts, assertion wording, live grants, and provider-write credentials are not included.</p>
      {readyContext && <p className="protector-twin-history__binding">Store <code>{readyContext.storeID}</code> · current revision {readyContext.revision}{isDigest(currentReviewedDigest) ? <> · reviewed record <code>{currentReviewedDigest}</code></> : " · current reviewed-record digest unavailable"}</p>}
      <div>
        <button type="button" onClick={() => void run("review")} disabled={!canReview}>{busy === "review" ? "Reviewing current source history…" : "Review current session record"}</button>{" "}
        <button type="button" onClick={() => void run("read")} disabled={!canRead}>{busy === "read" ? "Reading persisted history…" : "Read persisted history"}</button>{" "}
        <button type="button" onClick={() => void run("persist")} disabled={!canPersist}>{busy === "persist" ? "Persisting exact review…" : "Persist reviewed history"}</button>
      </div>
      {!selectionValid && <p className="protector-twin-history__state" role="status">Select one exact assertion ID and version.</p>}
      {unavailable && <p className="protector-twin-history__state is-unavailable" role="status">{unavailable.message}</p>}
      {reviewOutcome?.status === "ready" && <div className="protector-twin-history__binding" role="status">
        <strong>Current session record reviewed for exact persistence.</strong>
        <p>Assertion digest <code>{reviewOutcome.record.assertion_sha256}</code> · source <code>{reviewOutcome.record.source_id}</code> / <code>{reviewOutcome.record.source_sha256}</code></p>
        <p>Span bytes {reviewOutcome.record.span_start_byte}–{reviewOutcome.record.span_end_byte} · quote digest <code>{reviewOutcome.record.quote_sha256}</code> · record digest <code>{reviewOutcome.recordSHA256}</code></p>
        <p>This review read only redacted process-session metadata. The service still verifies the exact synthetic fixture before persistence.</p>
      </div>}
      {reviewOutcome && reviewOutcome.status !== "ready" && <p className={`protector-twin-history__state is-${reviewOutcome.status}`} role={reviewOutcome.status === "blocked" || reviewOutcome.status === "error" ? "alert" : "status"}>{reviewOutcome.message}</p>}
      {!unavailable && readyContext && !isDigest(currentReviewedDigest) && !reviewOutcome && !reviewInvalidated && <p className="protector-twin-history__state is-unavailable" role="status">The store is available for exact persisted reads. Review the current source-linked session record before persistence is enabled.</p>}
      {!unavailable && readyContext && !isDigest(currentReviewedDigest) && reviewInvalidated && !reviewOutcome && <p className="protector-twin-history__state is-unavailable" role="status">The previous review is stale. Review the current source-linked session record again before persisting.</p>}
      {outcome?.status === "ready" && <><p className="protector-twin-history__state" role="status">{outcome.created ? "The exact reviewed history was appended." : "The exact persisted history was read or confirmed idempotently."}</p><ProtectorTwinPersistedHistoryReadout result={outcome.result} /></>}
      {outcome?.status === "ready" && <fieldset className="protector-twin-history__forget" disabled={busy !== null}>
        <legend>Remove this exact synthetic history entry</legend>
        <label><input type="checkbox" checked={forgetConfirmed} onChange={(event) => setForgetConfirmed(event.currentTarget.checked)} /> I reviewed assertion {outcome.result.record.assertion_id} version {outcome.result.record.assertion_version}. Remove only this record from the active candidate; backups and other copies are not securely erased.</label>
        <button type="button" onClick={() => void runForget()} disabled={!canForget}>{busy === "forget" ? "Verifying removal…" : "Remove exact active-candidate record"}</button>
      </fieldset>}
      {forgetOutcome?.status === "verified" && <p className="protector-twin-history__state" role="status">The exact record is absent from the active synthetic candidate, confirmed by a follow-up read at revision {forgetOutcome.receipt.revision}. Other copies were not affected; this is not secure erasure.</p>}
      {forgetOutcome && forgetOutcome.status !== "verified" && <p className={`protector-twin-history__state is-${forgetOutcome.status}`} role={forgetOutcome.status === "uncertain" || forgetOutcome.status === "blocked" || forgetOutcome.status === "error" ? "alert" : "status"}>{forgetOutcome.message}</p>}
      {hasOutcomeMessage(outcome) && <p className={`protector-twin-history__state is-${outcome.status}`} role={outcome.status === "error" || outcome.status === "blocked" || outcome.status === "stale" ? "alert" : "status"}>{outcome.message}</p>}
    </section>
  );
}
