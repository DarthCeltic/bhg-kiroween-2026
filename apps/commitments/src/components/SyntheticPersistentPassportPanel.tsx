import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import {
  buildSyntheticPassportProvenance,
  syntheticPassportQuote,
  type SyntheticPassportProvenance,
  type SyntheticPassportSource,
} from "./SyntheticPassportContextPanel";
import "./synthetic-persistent-passport-panel.css";

const itemsPath = "/api/v1/continuity/items";
const candidateRetention = "persistent_database_candidate_unqualified";
const candidateRecovery = "restart_readback_unqualified";
const unqualifiedVault = "not_qualified";
const digestPattern = /^[a-f0-9]{64}$/;

type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;
type StoredPassportProvenance = Omit<
  SyntheticPassportProvenance,
  "source_kind" | "source_ref" | "message_ref" | "message_sha256" | "capture_mode" | "review_state"
> & {
  source_kind?: "" | "synthetic" | "gmail";
  source_ref?: string;
  message_ref?: string;
  message_sha256?: string;
  capture_mode: "owner_selected" | "model_reviewed";
  review_state?: "owner_reviewed" | "owner_corrected";
  model_name?: string;
  model_digest?: string;
  model_qualification_status?: "not_qualified" | "qualified";
};
type PersistedSyntheticProvenance = StoredPassportProvenance & {
  source_kind: "synthetic";
  source_ref: string;
  message_ref: string;
  message_sha256: string;
  capture_mode: "owner_selected";
  review_state: "owner_reviewed" | "owner_corrected";
};

export type PersistentPassportVersion = {
  number: number;
  title: string;
  body: string;
  saved_at: string;
  provenance?: StoredPassportProvenance;
};

export type PersistentPassportItem = {
  id: string;
  kind: "note" | "plan";
  versions: PersistentPassportVersion[];
};

export type PersistentPassportSnapshot = {
  items: PersistentPassportItem[];
  retention: string;
  recovery: string;
  vault_qualification: string;
  etag: string;
};

export type PersistentPassportForgetReceipt = {
  item_id: string;
  removed: boolean;
  absent_from_current_session: boolean;
  revision: number;
  remaining_items: number;
  retention: string;
  recovery: string;
  vault_qualification: string;
  erasure_guarantee: string;
};

export type PersistentPassportMutationAttempt = {
  operation: "save" | "correction" | "forget";
  item_id?: string;
  item_version?: number;
  source_ref?: string;
};

export class PersistentPassportRequestError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "PersistentPassportRequestError";
    this.status = status;
  }
}

export function persistentPassportMutationOutcomeUnknown(error: unknown): error is PersistentPassportRequestError {
  return error instanceof PersistentPassportRequestError && (error.status === 0 || error.status >= 500);
}

export function persistentPassportCanAcknowledgeUnknownOutcome(
  attempt: PersistentPassportMutationAttempt | null,
  readbackReady: boolean,
  confirmed: boolean,
): boolean {
  return attempt !== null && readbackReady && confirmed;
}

export function persistentPassportMutationsBlockedByUnknownOutcome(
  attempt: PersistentPassportMutationAttempt | null,
): boolean {
  return attempt !== null;
}

export function PersistentPassportUnknownOutcomeReview({
  attempt,
  readbackReady,
  revision,
  readbackItemVersion,
  onReviewed,
}: {
  attempt: PersistentPassportMutationAttempt;
  readbackReady: boolean;
  revision: string | null;
  readbackItemVersion?: number | null;
  onReviewed: (confirmed: boolean) => void;
}) {
  const action = attempt.operation === "save" ? "save" : attempt.operation === "correction" ? "correction" : "forget";
  const target = attempt.item_id
    ? `${attempt.item_id}${attempt.item_version ? ` v${attempt.item_version}` : ""}`
    : attempt.source_ref ?? "the selected synthetic source";
  return <section className="synthetic-persistent-passport__unknown" aria-label="Passport write outcome recovery" role="alert">
    <strong>{readbackReady ? "Fresh list readback loaded after an UNKNOWN result" : "UNKNOWN: Passport did not confirm the write result"}</strong>
    <p>The {action} request for <code>{target}</code> may already have reached the configured store. BHG did not retry it.</p>
    {readbackReady ? <>
      {attempt.operation === "forget" && readbackItemVersion === null
        ? <p>The exact item is absent from this current-store list at revision <code>{revision ?? "unknown"}</code>. This confirms logical removal from the current store only; it does not prove secure erasure of database media, backups, or copies. The prior request was not replayed.</p>
        : attempt.operation === "forget" && readbackItemVersion !== undefined
          ? <p>The item is still present at version {readbackItemVersion} in the current-store list at revision <code>{revision ?? "unknown"}</code>. The forget result is unverified; review this exact version before deciding on a separate action. The prior request was not replayed, and this readback does not establish secure erasure.</p>
          : <p>Inspect the current item list and wording at revision <code>{revision ?? "unknown"}</code>. This readback describes current state; it does not replay the prior request.</p>}
      <label className="synthetic-persistent-passport__confirm">
        <input type="checkbox" onChange={(event) => onReviewed(event.target.checked)} />
        <span>I reviewed the refreshed current list. Any next save, correction, or forget is a separate action that needs its own confirmation.</span>
      </label>
    </> : <p>Refresh the current Passport list, inspect the exact item state, and acknowledge that review before starting another write.</p>}
  </section>;
}

export function PersistentPassportUnavailableState({ error }: { error: string }) {
  return <div className="synthetic-persistent-passport__state is-blocked" role="alert">
    <strong>Passport is unavailable</strong>
    <span>{error || "Verify the owner and refresh before continuing."}</span>
  </div>;
}

function errorForStatus(status: number): PersistentPassportRequestError {
  if (status === 401 || status === 403) {
    return new PersistentPassportRequestError(status, "Verify the BHG owner before opening this Passport workspace.");
  }
  if (status === 409 || status === 412 || status === 428) {
    return new PersistentPassportRequestError(status, "The Passport store changed. Refresh the list and review the exact current version before retrying.");
  }
  if (status === 503) {
    return new PersistentPassportRequestError(status, "The configured Passport store is unavailable or corrupt. BHG did not switch to a memory fallback.");
  }
  return new PersistentPassportRequestError(status, `BHG could not complete the Passport request (HTTP ${status}). Source content was not added to this error.`);
}

function validETag(value: string | null): value is string {
  return value !== null && /^"continuity-.+-(0|[1-9][0-9]*)"$/.test(value);
}

function validProvenance(value: unknown): value is StoredPassportProvenance {
  if (!value || typeof value !== "object") return false;
  const item = value as Record<string, unknown>;
  if (typeof item.source_id !== "string" || item.source_id.trim() === "" || item.source_id.length > 128 ||
      typeof item.source_sha256 !== "string" || !digestPattern.test(item.source_sha256) ||
      !Number.isSafeInteger(item.start_byte) || !Number.isSafeInteger(item.end_byte) ||
      (item.start_byte as number) < 0 || (item.end_byte as number) <= (item.start_byte as number) ||
      typeof item.quote_sha256 !== "string" || !digestPattern.test(item.quote_sha256) ||
      (item.capture_mode !== "owner_selected" && item.capture_mode !== "model_reviewed") ||
      (item.review_state !== undefined && item.review_state !== "owner_reviewed" && item.review_state !== "owner_corrected")) return false;
  if (item.source_kind === "synthetic") {
    return item.source_id.startsWith("synth-") && typeof item.source_ref === "string" && item.source_ref.startsWith("synth-") &&
      typeof item.message_ref === "string" && item.message_ref.startsWith("synth-") &&
      typeof item.message_sha256 === "string" && digestPattern.test(item.message_sha256) && item.capture_mode === "owner_selected";
  }
  if (item.source_kind === "gmail") {
    return typeof item.source_ref === "string" && item.source_ref.length > 0 &&
      typeof item.message_ref === "string" && item.message_ref.length > 0 &&
      typeof item.message_sha256 === "string" && digestPattern.test(item.message_sha256);
  }
  return (item.source_kind === undefined || item.source_kind === "") && item.source_ref === undefined &&
    item.message_ref === undefined && item.message_sha256 === undefined;
}

function validSyntheticProvenance(value: StoredPassportProvenance | undefined): value is PersistedSyntheticProvenance {
  return value?.source_kind === "synthetic" && validProvenance(value) && value.source_id.startsWith("synth-") &&
    typeof value.source_ref === "string" && value.source_ref.startsWith("synth-") &&
    typeof value.message_ref === "string" && value.message_ref.startsWith("synth-") &&
    typeof value.message_sha256 === "string" && digestPattern.test(value.message_sha256) &&
    value.capture_mode === "owner_selected" &&
    (value.review_state === "owner_reviewed" || value.review_state === "owner_corrected");
}

function validSnapshot(body: unknown): body is Omit<PersistentPassportSnapshot, "etag"> {
  if (!body || typeof body !== "object") return false;
  const value = body as Record<string, unknown>;
  return Array.isArray(value.items) && value.items.every((candidate) => {
    if (!candidate || typeof candidate !== "object") return false;
    const item = candidate as Record<string, unknown>;
    return typeof item.id === "string" && item.id.length > 0 && (item.kind === "note" || item.kind === "plan") &&
      Array.isArray(item.versions) && item.versions.length > 0 && item.versions.every((entry, index) => {
        if (!entry || typeof entry !== "object") return false;
        const version = entry as Record<string, unknown>;
        return Number.isSafeInteger(version.number) && version.number === index + 1 &&
          typeof version.title === "string" && typeof version.body === "string" && typeof version.saved_at === "string" &&
          (version.provenance === undefined || validProvenance(version.provenance));
      });
  }) && typeof value.retention === "string" && typeof value.recovery === "string" && typeof value.vault_qualification === "string";
}

async function readJSON<T>(response: Response): Promise<T> {
  if (!response.ok) throw errorForStatus(response.status);
  try {
    return await response.json() as T;
  } catch {
    throw new PersistentPassportRequestError(502, "BHG returned an unreadable Passport result. Refresh before retrying.");
  }
}

export async function loadPersistentSyntheticPassport(fetcher: FetchLike = fetch): Promise<PersistentPassportSnapshot> {
  let response: Response;
  try {
    response = await fetcher(itemsPath, { method: "GET", credentials: "same-origin", cache: "no-store" });
  } catch {
    throw new PersistentPassportRequestError(0, "Could not reach BHG. No Passport action was attempted.");
  }
  const body = await readJSON<unknown>(response);
  if (!validSnapshot(body)) throw new PersistentPassportRequestError(502, "BHG returned malformed Passport state. The item list remains locked.");
  const etag = response.headers.get("ETag");
  if (!validETag(etag)) throw new PersistentPassportRequestError(502, "BHG did not return the current store revision. Reload Passport before changing an item.");
  if (body.retention !== candidateRetention || body.recovery !== candidateRecovery || body.vault_qualification !== unqualifiedVault) {
    throw new PersistentPassportRequestError(503, "This workspace requires the explicitly configured persistent-store candidate; process-only state is not accepted.");
  }
  return { ...body, etag };
}

function currentVersion(item: PersistentPassportItem): PersistentPassportVersion | undefined {
  return Array.isArray(item?.versions) && item.versions.length > 0
    ? item.versions[item.versions.length - 1]
    : undefined;
}

function canonicalPassportJSON(value: unknown): string {
  const normalize = (entry: unknown): unknown => {
    if (entry === null || typeof entry === "string" || typeof entry === "boolean") return entry;
    if (typeof entry === "number" && Number.isFinite(entry)) return entry;
    if (Array.isArray(entry)) return entry.map(normalize);
    if (typeof entry === "object") {
      const record = entry as Record<string, unknown>;
      return Object.fromEntries(Object.keys(record).sort().map((key) => [key, normalize(record[key])]));
    }
    throw new Error("Passport item is not canonical JSON.");
  };
  return JSON.stringify(normalize(value));
}

export async function persistentPassportItemReviewFingerprint(item: PersistentPassportItem): Promise<string> {
  if (!globalThis.crypto?.subtle) {
    throw new PersistentPassportRequestError(424, "Could not bind this note review to a SHA-256 fingerprint; no forget request was submitted.");
  }
  try {
    const bytes = new TextEncoder().encode(canonicalPassportJSON(item));
    const digest = new Uint8Array(await globalThis.crypto.subtle.digest("SHA-256", bytes));
    return Array.from(digest, (byte) => byte.toString(16).padStart(2, "0")).join("");
  } catch {
    throw new PersistentPassportRequestError(424, "Could not bind this note review to a SHA-256 fingerprint; no forget request was submitted.");
  }
}

export function savedSyntheticPassportItems(snapshot: PersistentPassportSnapshot): PersistentPassportItem[] {
  return snapshot.items.filter((item) => item.kind === "note" && validSyntheticProvenance(currentVersion(item)?.provenance));
}

function sameProvenance(left: StoredPassportProvenance | undefined, right: StoredPassportProvenance): boolean {
  if (!left) return false;
  return left.source_id === right.source_id && left.source_kind === right.source_kind && left.source_ref === right.source_ref &&
    left.message_ref === right.message_ref && left.source_sha256 === right.source_sha256 && left.message_sha256 === right.message_sha256 &&
    left.start_byte === right.start_byte && left.end_byte === right.end_byte && left.quote_sha256 === right.quote_sha256 &&
    left.capture_mode === right.capture_mode && left.review_state === right.review_state;
}

export function syntheticPassportCitationMatches(
  stored: StoredPassportProvenance | undefined,
  reviewed: SyntheticPassportProvenance,
): boolean {
  if (!stored) return false;
  return stored.source_id.startsWith("synth-") && stored.source_id === reviewed.source_id && stored.source_kind === reviewed.source_kind &&
    stored.source_ref === reviewed.source_ref && stored.message_ref === reviewed.message_ref &&
    stored.source_sha256 === reviewed.source_sha256 && stored.message_sha256 === reviewed.message_sha256 &&
    stored.start_byte === reviewed.start_byte && stored.end_byte === reviewed.end_byte &&
    stored.quote_sha256 === reviewed.quote_sha256 && stored.capture_mode === reviewed.capture_mode &&
    (stored.review_state === "owner_reviewed" || stored.review_state === "owner_corrected");
}

function etagRevision(etag: string): number | null {
  const match = etag.match(/-(0|[1-9][0-9]*)"$/);
  if (!match) return null;
  const revision = Number(match[1]);
  return Number.isSafeInteger(revision) ? revision : null;
}

async function writeJSON<T>(fetcher: FetchLike, method: "POST" | "PUT", path: string, etag: string, body: unknown): Promise<{ value: T; etag: string | null }> {
  if (!validETag(etag)) throw new PersistentPassportRequestError(428, "Load the current Passport list before changing an item.");
  let response: Response;
  try {
    response = await fetcher(path, {
      method, credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json", "If-Match": etag }, body: JSON.stringify(body),
    });
  } catch {
    throw new PersistentPassportRequestError(0, "BHG did not confirm the write result. It may have reached the store; refresh Passport before deciding on another action.");
  }
  return { value: await readJSON<T>(response), etag: response.headers.get("ETag") };
}

function postJSON<T>(fetcher: FetchLike, path: string, etag: string, body: unknown) {
  return writeJSON<T>(fetcher, "POST", path, etag, body);
}

function putJSON<T>(fetcher: FetchLike, path: string, etag: string, body: unknown) {
  return writeJSON<T>(fetcher, "PUT", path, etag, body);
}

function matchingSourceItems(snapshot: PersistentPassportSnapshot, provenance: SyntheticPassportProvenance): PersistentPassportItem[] {
  return snapshot.items.filter((item) => {
    const source = currentVersion(item)?.provenance;
    return source?.source_kind === "synthetic" && source.source_ref === provenance.source_ref && source.message_ref === provenance.message_ref;
  });
}

export async function savePersistentSyntheticPassportNote(
  source: SyntheticPassportSource,
  titleInput: string,
  bodyInput: string,
  snapshot: PersistentPassportSnapshot,
  confirmedExactSource: boolean,
  fetcher: FetchLike = fetch,
): Promise<{ item: PersistentPassportItem; snapshot: PersistentPassportSnapshot }> {
  const title = titleInput.trim();
  const body = bodyInput.trim();
  if (!confirmedExactSource) throw new PersistentPassportRequestError(400, "Review the exact synthetic passage and confirm before saving.");
  if (!title || !body || title.length > 120 || body.length > 8000) throw new PersistentPassportRequestError(400, "Add a valid title and owner-written wording before saving.");
  const provenance = await buildSyntheticPassportProvenance(source);
  if (matchingSourceItems(snapshot, provenance).length !== 0) throw new PersistentPassportRequestError(409, "An item already references this synthetic source. Reopen that exact item before creating another.");
  const created = await postJSON<PersistentPassportItem>(fetcher, itemsPath, snapshot.etag, {
    kind: "note", title, body, provenance,
  });
  const beforeRevision = etagRevision(snapshot.etag);
  const writeRevision = created.etag && validETag(created.etag) ? etagRevision(created.etag) : null;
  if (!created.value?.id || created.value.kind !== "note" || created.value.versions.length !== 1 ||
      created.value.versions[0].title !== title || created.value.versions[0].body !== body ||
      !sameProvenance(created.value.versions[0].provenance, provenance) || beforeRevision === null ||
      writeRevision !== beforeRevision + 1) {
    throw new PersistentPassportRequestError(502, "BHG did not return the exact note and provenance you reviewed. Refresh before retrying.");
  }
  const readback = await loadPersistentSyntheticPassport(fetcher);
  const recovered = readback.items.find((item) => item.id === created.value.id);
  const afterRevision = etagRevision(readback.etag);
  const linked = matchingSourceItems(readback, provenance);
  if (afterRevision === null || afterRevision !== writeRevision || readback.etag !== created.etag || linked.length !== 1 ||
      linked[0].id !== created.value.id || !recovered || recovered.versions.length !== 1 ||
      recovered.versions[0].title !== title || recovered.versions[0].body !== body ||
      !sameProvenance(recovered.versions[0].provenance, provenance)) {
    throw new PersistentPassportRequestError(503, "The saved note could not be matched in a fresh persistent-store readback. Refresh before retrying.");
  }
  return { item: recovered, snapshot: readback };
}

export async function correctPersistentSyntheticPassportNote(
  item: PersistentPassportItem,
  titleInput: string,
  bodyInput: string,
  snapshot: PersistentPassportSnapshot,
  confirmedExactVersion: boolean,
  fetcher: FetchLike = fetch,
): Promise<{ item: PersistentPassportItem; snapshot: PersistentPassportSnapshot }> {
  const title = titleInput.trim();
  const body = bodyInput.trim();
  const previous = currentVersion(item);
  if (!confirmedExactVersion) throw new PersistentPassportRequestError(400, "Review the exact saved version and confirm before correcting it.");
  if (!previous || !validSyntheticProvenance(previous.provenance)) {
    throw new PersistentPassportRequestError(409, "Only a source-linked synthetic note with a valid current version can be corrected here.");
  }
  if (item.versions.length !== previous.number) throw new PersistentPassportRequestError(409, "The saved version history is stale or incomplete. Refresh before correcting it.");
  if (!title || !body || title.length > 120 || body.length > 8000) throw new PersistentPassportRequestError(400, "Add valid owner-corrected wording before saving.");
  const expectedProvenance: PersistedSyntheticProvenance = { ...previous.provenance, review_state: "owner_corrected" };
  const correction = await putJSON<PersistentPassportItem>(
    fetcher,
    `${itemsPath}/${encodeURIComponent(item.id)}`,
    snapshot.etag,
    { title, body, provenance: expectedProvenance },
  );
  const beforeRevision = etagRevision(snapshot.etag);
  const writeRevision = correction.etag && validETag(correction.etag) ? etagRevision(correction.etag) : null;
  const correctedVersion = currentVersion(correction.value);
  if (correction.value.id !== item.id || correction.value.kind !== item.kind || !Array.isArray(correction.value.versions) ||
      correction.value.versions.length !== previous.number + 1 ||
      !correctedVersion || correctedVersion.number !== previous.number + 1 || correctedVersion.title !== title || correctedVersion.body !== body ||
      !sameProvenance(correctedVersion.provenance, expectedProvenance) || beforeRevision === null || writeRevision !== beforeRevision + 1) {
    throw new PersistentPassportRequestError(502, "BHG did not return the exact corrected version and retained citation. Refresh before retrying.");
  }
  const readback = await loadPersistentSyntheticPassport(fetcher);
  const recovered = readback.items.find((candidate) => candidate.id === item.id);
  const afterRevision = etagRevision(readback.etag);
  const versions = recovered?.versions ?? [];
  if (afterRevision === null || afterRevision !== writeRevision || readback.etag !== correction.etag || !recovered || recovered.kind !== item.kind ||
      versions.length !== previous.number + 1 || versions[previous.number - 1].title !== previous.title ||
      versions[previous.number - 1].body !== previous.body || !sameProvenance(versions[previous.number - 1].provenance, previous.provenance) ||
      versions[previous.number].title !== title || versions[previous.number].body !== body ||
      !sameProvenance(versions[previous.number].provenance, expectedProvenance)) {
    throw new PersistentPassportRequestError(503, "The corrected note or its history could not be matched in a fresh persistent-store readback.");
  }
  return { item: recovered, snapshot: readback };
}

export async function forgetPersistentSyntheticPassportNote(
  item: PersistentPassportItem,
  snapshot: PersistentPassportSnapshot,
  confirmedExactItem: boolean,
  expectedReviewFingerprint: string,
  fetcher: FetchLike = fetch,
): Promise<{ receipt: PersistentPassportForgetReceipt; snapshot: PersistentPassportSnapshot }> {
  const previous = currentVersion(item);
  const snapshotItem = snapshot.items.find((candidate) => candidate.id === item.id);
  const snapshotVersion = snapshotItem ? currentVersion(snapshotItem) : undefined;
  if (!confirmedExactItem) throw new PersistentPassportRequestError(400, "Review the exact source-linked Passport note and confirm before forgetting it.");
  if (item.kind !== "note" || !previous || !validSyntheticProvenance(previous.provenance) || item.versions.length !== previous.number ||
      !snapshotItem || snapshotItem.kind !== item.kind || snapshotItem.versions.length !== item.versions.length ||
      !snapshotVersion || snapshotVersion.number !== previous.number || snapshotVersion.title !== previous.title ||
      snapshotVersion.body !== previous.body || !sameProvenance(snapshotVersion.provenance, previous.provenance)) {
    throw new PersistentPassportRequestError(409, "Only the exact current source-linked synthetic note from this Passport readback can be forgotten.");
  }
  const reviewedFingerprint = await persistentPassportItemReviewFingerprint(item);
  const snapshotFingerprint = await persistentPassportItemReviewFingerprint(snapshotItem);
  if (!digestPattern.test(expectedReviewFingerprint) || reviewedFingerprint !== expectedReviewFingerprint || snapshotFingerprint !== expectedReviewFingerprint) {
    throw new PersistentPassportRequestError(409, "The note content, version history, or source citation changed after review. No forget request was submitted.");
  }
  let currentSnapshot: PersistentPassportSnapshot;
  try {
    currentSnapshot = await loadPersistentSyntheticPassport(fetcher);
  } catch {
    throw new PersistentPassportRequestError(424, "Could not re-read the current Passport item before forgetting it. No forget request was submitted; refresh and review again.");
  }
  const currentItem = currentSnapshot.items.find((candidate) => candidate.id === item.id);
  if (!currentItem || await persistentPassportItemReviewFingerprint(currentItem) !== expectedReviewFingerprint) {
    throw new PersistentPassportRequestError(409, "The current note content, version history, or source citation differs from the reviewed item. No forget request was submitted.");
  }
  const beforeRevision = etagRevision(currentSnapshot.etag);
  if (beforeRevision === null) throw new PersistentPassportRequestError(428, "Load the current Passport list before forgetting this note.");
  const forgotten = await postJSON<unknown>(
    fetcher,
    `${itemsPath}/${encodeURIComponent(item.id)}/forget`,
    currentSnapshot.etag,
    { expected_version: previous.number, confirm_exact_item: true },
  );
  const outcome = forgotten.value as Partial<PersistentPassportForgetReceipt> | null;
  const writeRevision = forgotten.etag && validETag(forgotten.etag) ? etagRevision(forgotten.etag) : null;
  if (!outcome || outcome.item_id !== item.id || outcome.removed !== true || outcome.absent_from_current_session !== true ||
      !Number.isSafeInteger(outcome.revision) || outcome.revision !== beforeRevision + 1 ||
      !Number.isSafeInteger(outcome.remaining_items) || (outcome.remaining_items as number) < 0 ||
      outcome.retention !== candidateRetention || outcome.recovery !== candidateRecovery ||
      outcome.vault_qualification !== unqualifiedVault || outcome.erasure_guarantee !== "not_securely_erased" ||
      writeRevision !== beforeRevision + 1) {
    throw new PersistentPassportRequestError(502, "BHG did not return the exact current-store forget receipt. Refresh before taking another action.");
  }
  const readback = await loadPersistentSyntheticPassport(fetcher);
  if (readback.etag !== forgotten.etag || etagRevision(readback.etag) !== outcome.revision ||
      readback.items.some((candidate) => candidate.id === item.id) || readback.items.length !== outcome.remaining_items) {
    throw new PersistentPassportRequestError(503, "The note's absence could not be matched in a fresh Passport readback. The forget may have completed; refresh before retrying.");
  }
  return { receipt: outcome as PersistentPassportForgetReceipt, snapshot: readback };
}

function userError(cause: unknown): string {
  return cause instanceof PersistentPassportRequestError ? cause.message : "The synthetic Passport operation failed. Refresh the item list before continuing.";
}

export function PersistentPassportSavedItemList({
  items,
  selectedItemID,
  busy = false,
  onSelect,
}: {
  items: PersistentPassportItem[];
  selectedItemID: string;
  busy?: boolean;
  onSelect: (item: PersistentPassportItem) => void;
}) {
  return (
    <section className="synthetic-persistent-passport__saved-list" aria-label="Saved synthetic Passport notes">
      <div className="synthetic-persistent-passport__saved-heading">
        <div><span>Configured store readback</span><h3>Saved synthetic notes</h3></div>
        <span className="synthetic-persistent-passport__badge">{items.length} items</span>
      </div>
      {items.length === 0
        ? <p>No source-linked synthetic notes were returned by the configured store.</p>
        : <ul>{items.map((item) => {
          const savedVersion = currentVersion(item);
          const savedProvenance = savedVersion?.provenance;
          if (!savedVersion || !validSyntheticProvenance(savedProvenance)) return null;
          const selected = item.id === selectedItemID;
          return (
            <li key={item.id}>
              <button
                type="button"
                className={selected ? "is-selected" : ""}
                aria-pressed={selected}
                onClick={() => onSelect(item)}
                disabled={busy}
              >
                <strong>{savedVersion.title}</strong>
                <span>v{savedVersion.number} · {savedProvenance.review_state} · {savedProvenance.source_ref} · {savedProvenance.start_byte}–{savedProvenance.end_byte}</span>
              </button>
            </li>
          );
        })}</ul>}
    </section>
  );
}

export function PersistentPassportSavedItemCard({
  item,
  currentSource,
  busy = false,
  onCorrect,
  onForget,
}: {
  item: PersistentPassportItem;
  currentSource: SyntheticPassportProvenance | null;
  busy?: boolean;
  onCorrect?: () => void;
  onForget?: () => void;
}) {
  const version = currentVersion(item);
  const saved = version?.provenance;
  if (!version || !validSyntheticProvenance(saved)) return null;
  const matchesCurrentSource = currentSource !== null && syntheticPassportCitationMatches(saved, currentSource);

  return (
    <section className="synthetic-persistent-passport__saved" aria-label="Reopened source-linked Passport note">
      <div className="synthetic-persistent-passport__saved-heading">
        <div><span>Read from configured store</span><h3>{version.title}</h3></div>
        <span className="synthetic-persistent-passport__badge">Version {version.number}</span>
      </div>
      <p>{version.body}</p>
      <dl>
        <div><dt>Item</dt><dd><code>{item.id}</code></dd></div>
        <div><dt>Source</dt><dd><code>{saved.source_id} · {saved.source_kind} · {saved.source_ref}</code></dd></div>
        <div><dt>Message</dt><dd><code>{saved.message_ref}</code></dd></div>
        <div><dt>Source digest</dt><dd><code>{saved.source_sha256}</code></dd></div>
        <div><dt>Message digest</dt><dd><code>{saved.message_sha256}</code></dd></div>
        <div><dt>Selected bytes</dt><dd><code>{saved.start_byte}–{saved.end_byte}</code></dd></div>
        <div><dt>Quote digest</dt><dd><code>{saved.quote_sha256}</code></dd></div>
        <div><dt>Capture mode</dt><dd>{saved.capture_mode}</dd></div>
        <div><dt>Review state</dt><dd>{saved.review_state}</dd></div>
      </dl>
      <p className={`synthetic-persistent-passport__citation-state${matchesCurrentSource ? " is-current" : " is-unverified"}`} role="status">
        {matchesCurrentSource
          ? "The stored citation matches the current synthetic source and exact byte range."
          : "The stored citation is shown, but the current synthetic source is missing or differs; its quote was not revalidated in this session."}
      </p>
      {item.versions.length > 1 && <details><summary>Earlier versions ({item.versions.length - 1})</summary><ol>{item.versions.slice(0, -1).map((older) => {
        const historicalCitation = older.provenance;
        const validCitation = validSyntheticProvenance(historicalCitation);
        const matchesSelectedSource = validCitation && currentSource !== null &&
          syntheticPassportCitationMatches(historicalCitation, currentSource);
        return <li key={older.number}>
          <p>v{older.number}: {older.title} — {older.body}</p>
          {validCitation ? <details><summary>Source citation for version {older.number}</summary>
            <dl>
              <div><dt>Source</dt><dd><code>{historicalCitation.source_id} · {historicalCitation.source_kind} · {historicalCitation.source_ref}</code></dd></div>
              <div><dt>Message</dt><dd><code>{historicalCitation.message_ref}</code></dd></div>
              <div><dt>Source digest</dt><dd><code>{historicalCitation.source_sha256}</code></dd></div>
              <div><dt>Message digest</dt><dd><code>{historicalCitation.message_sha256}</code></dd></div>
              <div><dt>Selected bytes</dt><dd><code>{historicalCitation.start_byte}–{historicalCitation.end_byte}</code></dd></div>
              <div><dt>Quote digest</dt><dd><code>{historicalCitation.quote_sha256}</code></dd></div>
              <div><dt>Capture / review</dt><dd>{historicalCitation.capture_mode} / {historicalCitation.review_state}</dd></div>
            </dl>
            <p role="status">{matchesSelectedSource
              ? "This historical citation matches the selected synthetic source and exact byte range."
              : "Stored historical citation only: the selected synthetic source is missing or differs. Its quote was not revalidated in this session."}</p>
          </details> : <p role="status">No valid historical source citation was returned for this version.</p>}
        </li>;
      })}</ol></details>}
      {(onCorrect || onForget) && <div className="synthetic-persistent-passport__actions">
        {onCorrect && <button type="button" onClick={onCorrect} disabled={busy}>Correct this version</button>}
        {onForget && <button className="is-danger" type="button" onClick={onForget} disabled={busy}>Forget this synthetic note</button>}
      </div>}
    </section>
  );
}

export function PersistentPassportSourceCitation({
  provenance,
  quote,
}: {
  provenance: SyntheticPassportProvenance;
  quote: string;
}) {
  return <section className="synthetic-persistent-passport__source" aria-label="Exact synthetic source citation">
    <div><span>Source</span><code>{provenance.source_ref}</code></div>
    <div><span>Message</span><code>{provenance.message_ref}</code></div>
    <div><span>Selected bytes</span><code>{provenance.start_byte}–{provenance.end_byte}</code></div>
    <blockquote>{quote}</blockquote>
    <dl>
      <div><dt>Source digest</dt><dd><code>{provenance.source_sha256}</code></dd></div>
      <div><dt>Message digest</dt><dd><code>{provenance.message_sha256}</code></dd></div>
      <div><dt>Quote digest</dt><dd><code>{provenance.quote_sha256}</code></dd></div>
    </dl>
    <small>These hashes and byte offsets preserve the reviewed citation. They do not prove the source is authentic or that its contents are true.</small>
  </section>;
}

export function PersistentPassportForgetReview({ item, reviewFingerprint, confirmed, busy, onConfirm, onForget, onCancel }: {
  item: PersistentPassportItem;
  reviewFingerprint: string;
  confirmed: boolean;
  busy: boolean;
  onConfirm: (confirmed: boolean) => void;
  onForget: () => void;
  onCancel: () => void;
}) {
  const version = currentVersion(item);
  if (!version) return null;
  const provenance = version.provenance;
  return <section className="synthetic-persistent-passport__forget-review" aria-label="Confirm exact Passport note forget">
    <strong>Review this exact note before forgetting it</strong>
    <p><strong>Current wording</strong></p>
    <blockquote>{version.body}</blockquote>
    {provenance && <dl>
      <div><dt>Source ID</dt><dd><code>{provenance.source_id}</code></dd></div>
      <div><dt>Source reference</dt><dd><code>{provenance.source_ref ?? "unavailable"}</code></dd></div>
      <div><dt>Message reference</dt><dd><code>{provenance.message_ref ?? "unavailable"}</code></dd></div>
      <div><dt>Source SHA-256</dt><dd><code>{provenance.source_sha256}</code></dd></div>
      <div><dt>Message SHA-256</dt><dd><code>{provenance.message_sha256 ?? "unavailable"}</code></dd></div>
      <div><dt>Selected bytes</dt><dd><code>{provenance.start_byte} to {provenance.end_byte}</code></dd></div>
      <div><dt>Quote SHA-256</dt><dd><code>{provenance.quote_sha256}</code></dd></div>
      <div><dt>Review state</dt><dd>{provenance.review_state ?? "unknown"}</dd></div>
    </dl>}
    <p><code>{item.id}</code> · {version.title} · version {version.number}</p>
    <p>Local exact-item review fingerprint SHA-256: <code>{reviewFingerprint}</code></p>
    <p>This removes the note from the current configured store. It does not prove secure erasure of database media, backups, or copies already made.</p>
    <label className="synthetic-persistent-passport__confirm">
      <input type="checkbox" checked={confirmed} onChange={(event) => onConfirm(event.target.checked)} disabled={busy} />
      <span>I reviewed this exact source-linked synthetic note and confirm forgetting it from the current store.</span>
    </label>
    <div className="synthetic-persistent-passport__actions">
      <button className="is-danger" type="button" onClick={onForget} disabled={busy || !confirmed}>Forget reviewed note</button>
      <button type="button" onClick={onCancel} disabled={busy}>Cancel</button>
    </div>
  </section>;
}

export function PersistentPassportForgetReceipt({ receipt }: { receipt: PersistentPassportForgetReceipt }) {
  return <section className="synthetic-persistent-passport__forget-receipt" aria-label="Passport forget receipt">
    <strong>Current-store forget readback confirmed</strong>
    <p>The separate Passport list readback no longer contains this note. This receipt reports current-store absence, not secure erasure.</p>
    <dl>
      <div><dt>Item</dt><dd><code>{receipt.item_id}</code></dd></div>
      <div><dt>Repository revision</dt><dd>{receipt.revision}</dd></div>
      <div><dt>Remaining items</dt><dd>{receipt.remaining_items}</dd></div>
      <div><dt>Retention / recovery</dt><dd>{receipt.retention} / {receipt.recovery}</dd></div>
      <div><dt>Vault</dt><dd>{receipt.vault_qualification}</dd></div>
      <div><dt>Erasure</dt><dd>{receipt.erasure_guarantee}</dd></div>
    </dl>
  </section>;
}

export function SyntheticPersistentPassportPanel({ source }: { source: SyntheticPassportSource }) {
  const sourceScopeKey = JSON.stringify([
    source.source_id, source.source_ref, source.message_ref, source.source_text, source.message_text,
    source.start_byte, source.end_byte, source.model_proposal,
  ]);
  const [snapshot, setSnapshot] = useState<PersistentPassportSnapshot | null>(null);
  const [readScopeKey, setReadScopeKey] = useState(sourceScopeKey);
  const [provenance, setProvenance] = useState<SyntheticPassportProvenance | null>(null);
  const [selectedSavedItemID, setSelectedSavedItemID] = useState("");
  const [state, setState] = useState<"checking" | "ready" | "blocked">("checking");
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [editing, setEditing] = useState(false);
  const [forgetTarget, setForgetTarget] = useState<{ itemID: string; version: number; title: string; reviewFingerprint: string } | null>(null);
  const [forgetConfirmed, setForgetConfirmed] = useState(false);
  const [forgetReceipt, setForgetReceipt] = useState<PersistentPassportForgetReceipt | null>(null);
  const [unknownAttempt, setUnknownAttempt] = useState<PersistentPassportMutationAttempt | null>(null);
  const [unknownAttemptScopeKey, setUnknownAttemptScopeKey] = useState<string | null>(null);
  const [unknownReadbackReady, setUnknownReadbackReady] = useState(false);
  const [busy, setBusy] = useState(false);
  const busyRef = useRef(false);
  const readGeneration = useRef(0);
  const activeSourceScopeKey = useRef(sourceScopeKey);
  // Fence pending forget work as soon as selection changes, before its read effect runs.
  activeSourceScopeKey.current = sourceScopeKey;
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function refresh() {
    if (busyRef.current) return null;
    const requestedScopeKey = sourceScopeKey;
    const requestedGeneration = ++readGeneration.current;
    busyRef.current = true;
    setBusy(true);
    setSnapshot(null);
    setProvenance(null);
    setState("checking");
    setEditing(false);
    setForgetTarget(null);
    setForgetConfirmed(false);
    setConfirmed(false);
    setError("");
    setNotice("");
    setForgetReceipt(null);
    try {
      const [proof, next] = await Promise.all([buildSyntheticPassportProvenance(source), loadPersistentSyntheticPassport()]);
      if (readGeneration.current !== requestedGeneration) return null;
      setProvenance(proof);
      setSnapshot(next);
      setReadScopeKey(requestedScopeKey);
      setState("ready");
      setUnknownReadbackReady(unknownAttempt !== null && unknownAttemptScopeKey === requestedScopeKey);
      const savedItems = savedSyntheticPassportItems(next);
      setSelectedSavedItemID((selected) => savedItems.some((item) => item.id === selected) ? selected : savedItems[0]?.id ?? "");
      setEditing(false);
      setForgetTarget(null);
      setForgetConfirmed(false);
      setConfirmed(false);
      setTitle("");
      setBody("");
      return next;
    } catch (cause) {
      if (readGeneration.current !== requestedGeneration) return null;
      setSnapshot(null);
      setSelectedSavedItemID("");
      setState("blocked");
      setError(userError(cause));
      return null;
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }

  useEffect(() => {
    let current = true;
    const requestedGeneration = ++readGeneration.current;
    setSnapshot(null);
    setProvenance(null);
    setSelectedSavedItemID("");
    setState("checking");
    setConfirmed(false);
    setEditing(false);
    setForgetTarget(null);
    setForgetConfirmed(false);
    setForgetReceipt(null);
    setUnknownReadbackReady(false);
    setError("");
    setNotice("");
    void Promise.all([buildSyntheticPassportProvenance(source), loadPersistentSyntheticPassport()]).then(([proof, loaded]) => {
      if (!current || readGeneration.current !== requestedGeneration) return;
      setProvenance(proof);
      setSnapshot(loaded);
      setReadScopeKey(sourceScopeKey);
      setUnknownReadbackReady(unknownAttempt !== null && unknownAttemptScopeKey === sourceScopeKey);
      const exact = matchingSourceItems(loaded, proof).filter((item) => syntheticPassportCitationMatches(currentVersion(item)?.provenance, proof));
      const savedItems = savedSyntheticPassportItems(loaded);
      setSelectedSavedItemID(exact.length === 1 ? exact[0].id : savedItems[0]?.id ?? "");
      setState("ready");
    }).catch((cause) => {
      if (!current || readGeneration.current !== requestedGeneration) return;
      setReadScopeKey(sourceScopeKey);
      setState("blocked");
      setError(userError(cause));
    });
    return () => { current = false; };
  }, [sourceScopeKey]);

  const savedItems = snapshot ? savedSyntheticPassportItems(snapshot) : [];
  const linked = snapshot && provenance ? matchingSourceItems(snapshot, provenance) : [];
  const currentSourceItem = linked?.length === 1 && provenance && syntheticPassportCitationMatches(currentVersion(linked[0])?.provenance, provenance) ? linked[0] : undefined;
  const selectedSavedItem = savedItems.find((item) => item.id === selectedSavedItemID);
  const displayedItem = selectedSavedItem ?? (selectedSavedItemID === "" ? currentSourceItem : undefined);
  const missingSelectedItem = state === "ready" && selectedSavedItemID !== "" && !selectedSavedItem;
  const version = displayedItem ? currentVersion(displayedItem) : undefined;
  let quote = "The synthetic passage is invalid or unavailable.";
  try { quote = syntheticPassportQuote(source); } catch { /* The blocked state below prevents actions. */ }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busyRef.current || !snapshot || !provenance || !confirmed) return;
    busyRef.current = true;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const result = editing && displayedItem
        ? await correctPersistentSyntheticPassportNote(displayedItem, title, body, snapshot, true)
        : await savePersistentSyntheticPassportNote(source, title, body, snapshot, true);
      setSnapshot(result.snapshot);
      setSelectedSavedItemID(result.item.id);
      setTitle("");
      setBody("");
      setConfirmed(false);
      setEditing(false);
      setNotice(editing
        ? `Correction v${currentVersion(result.item)?.number ?? "?"} was matched in a fresh configured-store readback at revision ${etagRevision(result.snapshot.etag) ?? "unknown"}. The earlier wording and source citation remain in the current item history.`
        : "Synthetic note saved and matched in a fresh read from the configured store candidate.");
    } catch (cause) {
      setError(userError(cause));
      if (persistentPassportMutationOutcomeUnknown(cause)) {
        setUnknownAttempt({
          operation: editing ? "correction" : "save",
          item_id: editing ? displayedItem?.id : undefined,
          item_version: editing ? version?.number : undefined,
          source_ref: provenance.source_ref,
        });
        setUnknownAttemptScopeKey(sourceScopeKey);
        setUnknownReadbackReady(false);
      }
      if (cause instanceof PersistentPassportRequestError && [409, 412, 428].includes(cause.status)) {
        try {
          const fresh = await loadPersistentSyntheticPassport();
          setSnapshot(fresh);
          setState("ready");
          const freshItems = savedSyntheticPassportItems(fresh);
          setSelectedSavedItemID((selected) => freshItems.some((item) => item.id === selected) ? selected : freshItems[0]?.id ?? "");
          setEditing(false);
          setConfirmed(false);
          setTitle("");
          setBody("");
        } catch (refreshError) {
          setSnapshot(null);
          setSelectedSavedItemID("");
          setState("blocked");
          setError(userError(refreshError));
        }
      } else if (cause instanceof PersistentPassportRequestError && (cause.status === 0 || cause.status === 401 || cause.status === 403 || cause.status >= 500)) {
        setSnapshot(null);
        setSelectedSavedItemID("");
        setState("blocked");
      }
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }

  function beginCorrection() {
    if (!displayedItem || !version) return;
    setTitle(version.title);
    setBody(version.body);
    setEditing(true);
    setForgetTarget(null);
    setForgetConfirmed(false);
    setForgetReceipt(null);
    setConfirmed(false);
    setError("");
    setNotice("");
  }

  async function beginForget() {
    if (busyRef.current || !displayedItem || !version) return;
    busyRef.current = true;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const reviewFingerprint = await persistentPassportItemReviewFingerprint(displayedItem);
      setForgetTarget({ itemID: displayedItem.id, version: version.number, title: version.title, reviewFingerprint });
      setForgetConfirmed(false);
      setForgetReceipt(null);
      setEditing(false);
      setConfirmed(false);
      setTitle("");
      setBody("");
    } catch (cause) {
      setError(userError(cause));
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }

  async function forgetSelectedNote() {
    const target = forgetTarget;
    if (busyRef.current || !target || !snapshot || !displayedItem || !forgetConfirmed) return;
    const reviewedScopeKey = sourceScopeKey;
    const reviewedReadGeneration = readGeneration.current;
    const reviewIsCurrent = () => activeSourceScopeKey.current === reviewedScopeKey && readGeneration.current === reviewedReadGeneration;
    const current = currentVersion(displayedItem);
    if (displayedItem.id !== target.itemID || current?.number !== target.version || current.title !== target.title) {
      setForgetTarget(null);
      setForgetConfirmed(false);
      setNotice("");
      setError("The selected note changed after review. Refresh and review the exact current version before forgetting it.");
      return;
    }
    busyRef.current = true;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const currentFingerprint = await persistentPassportItemReviewFingerprint(displayedItem);
      if (!reviewIsCurrent()) return;
      if (currentFingerprint !== target.reviewFingerprint) {
        setForgetTarget(null);
        setForgetConfirmed(false);
        setError("The note content, version history, or source citation changed after review. Refresh and review the exact current item before forgetting it.");
        return;
      }
      // Keep a submitted write's readback, but never submit under a changed review scope.
      const reviewedFetcher: FetchLike = (input, init) => init?.method !== "POST" || reviewIsCurrent()
        ? fetch(input, init)
        : Promise.reject(new PersistentPassportRequestError(409, "The selected source changed after review. Refresh and review the exact note again."));
      const result = await forgetPersistentSyntheticPassportNote(displayedItem, snapshot, true, target.reviewFingerprint, reviewedFetcher);
      if (!reviewIsCurrent()) return;
      setSnapshot(result.snapshot);
      const remaining = savedSyntheticPassportItems(result.snapshot);
      setSelectedSavedItemID(remaining[0]?.id ?? "");
      setForgetTarget(null);
      setForgetConfirmed(false);
      setEditing(false);
      setTitle("");
      setBody("");
      setConfirmed(false);
      setForgetReceipt(result.receipt);
      setNotice(`The exact note is absent from a separate configured-store readback at revision ${result.receipt.revision}. This is not a secure-erasure claim.`);
    } catch (cause) {
      if (persistentPassportMutationOutcomeUnknown(cause)) {
        setUnknownAttempt({ operation: "forget", item_id: target.itemID, item_version: target.version });
        setUnknownAttemptScopeKey(reviewedScopeKey);
        setUnknownReadbackReady(false);
      }
      if (!reviewIsCurrent()) return;
      setError(userError(cause));
      if (cause instanceof PersistentPassportRequestError && [404, 409, 412, 428].includes(cause.status)) {
        try {
          const fresh = await loadPersistentSyntheticPassport();
          setSnapshot(fresh);
          setState("ready");
          const freshItems = savedSyntheticPassportItems(fresh);
          setSelectedSavedItemID((selected) => freshItems.some((item) => item.id === selected) ? selected : freshItems[0]?.id ?? "");
          setForgetTarget(null);
          setForgetConfirmed(false);
        } catch (refreshError) {
          setSnapshot(null);
          setSelectedSavedItemID("");
          setState("blocked");
          setForgetTarget(null);
          setForgetConfirmed(false);
          setError(userError(refreshError));
        }
      } else if (cause instanceof PersistentPassportRequestError && (cause.status === 0 || cause.status === 401 || cause.status === 403 || cause.status >= 500)) {
        setSnapshot(null);
        setSelectedSavedItemID("");
        setState("blocked");
        setForgetTarget(null);
        setForgetConfirmed(false);
      }
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }

  if (readScopeKey !== sourceScopeKey) {
    return <section className="synthetic-persistent-passport" aria-label="Synthetic Passport source check">
      <p className="synthetic-persistent-passport__state" role="status">Checking the selected synthetic source and current owner store…</p>
    </section>;
  }

  return (
    <section className="synthetic-persistent-passport" aria-labelledby="synthetic-persistent-passport-title">
      <header className="synthetic-persistent-passport__header">
        <div>
          <p className="synthetic-persistent-passport__eyebrow">F14 · SYNTHETIC PASSPORT</p>
          <h2 id="synthetic-persistent-passport-title">Source-linked notes</h2>
          <p>Save owner-written wording with an exact synthetic source citation, then read it back from the configured store.</p>
        </div>
        <button type="button" onClick={() => void refresh()} disabled={busy}>Refresh</button>
      </header>

      <aside className="synthetic-persistent-passport__boundary" aria-label="Storage and data boundary">
        <strong>Persistent database candidate · not qualified</strong>
        <span>Restart readback, encryption, same-user isolation, backup/restore, and deletion remain unqualified. Synthetic data only; no real mailbox, model disclosure, or provider writes.</span>
      </aside>

      {unknownAttempt && unknownAttemptScopeKey !== sourceScopeKey && state === "ready" &&
        <p className="synthetic-persistent-passport__state is-blocked" role="alert">An earlier Passport write has an unresolved result. Return to its reviewed source and refresh before another change.</p>}
      {unknownAttempt && unknownAttemptScopeKey === sourceScopeKey && state === "ready" && <PersistentPassportUnknownOutcomeReview
        attempt={unknownAttempt}
        readbackReady={unknownReadbackReady && state === "ready" && snapshot !== null}
        revision={snapshot?.etag ?? null}
        readbackItemVersion={unknownAttempt.operation === "forget" && unknownAttempt.item_id
          ? snapshot?.items.find((item) => item.id === unknownAttempt.item_id)?.versions.slice(-1)[0]?.number ?? null
          : undefined}
        onReviewed={(confirmed) => {
          if (!persistentPassportCanAcknowledgeUnknownOutcome(unknownAttempt, unknownReadbackReady && state === "ready", confirmed)) return;
          const operation = unknownAttempt.operation;
          setUnknownAttempt(null);
          setUnknownAttemptScopeKey(null);
          setUnknownReadbackReady(false);
          setError("");
          setNotice(`You reviewed the current Passport list after the unknown ${operation} result. Any next change is a new, separately confirmed action.`);
        }}
      />}

      {state === "checking" && <p className="synthetic-persistent-passport__state" role="status">Checking owner authorization and configured Passport store…</p>}
      {state === "blocked" && <PersistentPassportUnavailableState error={error} />}
      {state === "ready" && snapshot && provenance && (
        <>
          <PersistentPassportSourceCitation provenance={provenance} quote={quote} />

          {(linked?.length ?? 0) > 1 && <p className="synthetic-persistent-passport__state is-blocked" role="alert">Multiple items use these source references. BHG blocked edits so the exact item can be reviewed first.</p>}
          {linked?.length === 1 && !currentSourceItem && <p className="synthetic-persistent-passport__state is-blocked" role="alert">An item uses these source references with a different digest or byte range. BHG blocked a duplicate save and correction.</p>}

          <PersistentPassportSavedItemList
            items={savedItems}
            selectedItemID={selectedSavedItemID}
            busy={busy}
            onSelect={(item) => {
              setSelectedSavedItemID(item.id);
              setEditing(false);
              setConfirmed(false);
              setTitle("");
              setBody("");
              setForgetTarget(null);
              setForgetConfirmed(false);
              setForgetReceipt(null);
              setError("");
              setNotice("");
            }}
          />
          {forgetReceipt && <PersistentPassportForgetReceipt receipt={forgetReceipt} />}

          {missingSelectedItem && <p className="synthetic-persistent-passport__state is-blocked" role="alert">The selected note is missing from the current store readback. Refresh the saved list before continuing.</p>}
          {displayedItem && <PersistentPassportSavedItemCard item={displayedItem} currentSource={provenance} busy={busy || persistentPassportMutationsBlockedByUnknownOutcome(unknownAttempt)} onCorrect={!editing && !forgetTarget && !persistentPassportMutationsBlockedByUnknownOutcome(unknownAttempt) ? beginCorrection : undefined} onForget={!editing && !forgetTarget && !persistentPassportMutationsBlockedByUnknownOutcome(unknownAttempt) ? beginForget : undefined} />}
          {forgetTarget && displayedItem?.id === forgetTarget.itemID && <PersistentPassportForgetReview
            item={displayedItem}
            reviewFingerprint={forgetTarget.reviewFingerprint}
            confirmed={forgetConfirmed}
            busy={busy}
            onConfirm={setForgetConfirmed}
            onForget={() => void forgetSelectedNote()}
            onCancel={() => { setForgetTarget(null); setForgetConfirmed(false); }}
          />}

          {(!displayedItem || editing) && !missingSelectedItem && !persistentPassportMutationsBlockedByUnknownOutcome(unknownAttempt) && (linked?.length ?? 0) < 2 && !(linked?.length === 1 && !currentSourceItem) && (
            <form className="synthetic-persistent-passport__form" onSubmit={(event) => void submit(event)}>
              <label>Note title<input value={title} onChange={(event) => setTitle(event.target.value)} maxLength={120} required disabled={busy} /></label>
              <label>Owner-written context<textarea value={body} onChange={(event) => setBody(event.target.value)} maxLength={8000} rows={4} required disabled={busy} /></label>
              <label className="synthetic-persistent-passport__confirm">
                <input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} disabled={busy} />
                <span>{editing ? "I reviewed this exact saved version and confirm this correction." : "I reviewed this exact synthetic passage and confirm this note uses synthetic data only."}</span>
              </label>
              <div className="synthetic-persistent-passport__actions">
                <button type="submit" disabled={busy || !confirmed || !title.trim() || !body.trim()}>{busy ? "Saving…" : editing ? "Save correction as new version" : "Save source-linked note"}</button>
                {editing && <button type="button" onClick={() => { setEditing(false); setConfirmed(false); setTitle(""); setBody(""); }} disabled={busy}>Cancel correction</button>}
              </div>
            </form>
          )}

          {error && <p className="synthetic-persistent-passport__state is-blocked" role="alert">{error}</p>}
          {notice && <p className="synthetic-persistent-passport__state" role="status">{notice}</p>}
          <p className="synthetic-persistent-passport__revision">Current candidate revision: <code>{snapshot.etag}</code></p>
        </>
      )}
    </section>
  );
}
