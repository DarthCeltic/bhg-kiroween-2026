import { useEffect, useMemo, useRef, useState } from "react";
import {
  DECISION_CLASSIFICATION_CHOICE_LABELS,
  DECISION_CLASSIFICATION_TASK_ID,
  DECISION_CLASSIFICATION_TASK_MEANING,
  DecisionClassifierProposalReview,
  type DecisionClassifierChoiceID,
  type DecisionClassifierProposal,
  type DecisionClassifierSourceCitation,
} from "./DecisionClassifierProposalReview";
import "./decision-classification-client-panel.css";

export const DECISION_CLASSIFICATION_PREVIEW_PURPOSE = "classify_untrusted_agent_event";
export const DECISION_CLASSIFICATION_PURPOSE = "classify_agreement_commitment_change_review";
export const DECISION_CLASSIFICATION_DESTINATION = "http://127.0.0.1:11434";

const maxPacketBytes = 6 * 1024;
const maxResponseBytes = 256 * 1024;
const maxCitationBytes = 4 * 1024;
const choiceIDs: readonly DecisionClassifierChoiceID[] = ["choice_a", "choice_b"];
const validReasons = new Set(["insufficient_evidence", "ambiguous_context", "low_margin"]);

export type DecisionClassificationWakePreview = {
  wake_id: string;
  event_id: string;
  agent_id: string;
  event_kind: string;
  event_subject: string;
  source_text: string;
  source_sha256: string;
  source_size_bytes: number;
  purpose: string;
  destination: string;
  review_only: true;
};

export type DecisionClassificationLocalModel = {
  name: string;
  digest: string;
  size_bytes: number;
  family?: string;
  parameter_size?: string;
  quantization?: string;
};

export type DecisionClassificationGrant = {
  id: string;
  source_id: string;
  source_sha256: string;
  model_name: string;
  model_digest: string;
  destination: string;
  purpose: string;
  granted_at: string;
  expires_at: string;
  status: "granted";
};

export type DecisionClassificationRevokeReceipt = {
  id: string;
  status: "revoked" | "expired";
  expires_at: string;
  revoked_at?: string;
};

export type DecisionClassificationResult = {
  proposal: DecisionClassifierProposal;
  citation: DecisionClassifierSourceCitation;
  review_only: true;
  persisted: false;
  authority_created: false;
  provider_actionable: false;
};

export type DecisionClassificationClientPhase =
  | "loading"
  | "refreshing"
  | "ready"
  | "granting"
  | "grant_ready"
  | "revoking"
  | "revoked"
  | "revoke_denied"
  | "revoke_unknown"
  | "classifying"
  | "result"
  | "stale"
  | "error"
  | "grant_unknown"
  | "classification_unknown"
  | "cancelled"
  | "dismissed";

export type DecisionClassificationClientState = {
  wakeID: string;
  phase: DecisionClassificationClientPhase;
  preview: DecisionClassificationWakePreview | null;
  models: DecisionClassificationLocalModel[];
  selectedModelKey: string;
  consentChecked: boolean;
  revokeConfirmationChecked: boolean;
  grant: DecisionClassificationGrant | null;
  revokeReceipt: DecisionClassificationRevokeReceipt | null;
  result: DecisionClassificationResult | null;
  classificationAttempted: boolean;
  selectedChoice: DecisionClassifierChoiceID | null;
  error: string;
  notice: string;
};

type Catalog = {
  runtime: "ollama-local";
  available: true;
  scanned_at: string;
  models: DecisionClassificationLocalModel[];
};

type APIFailure = { status: number; code: string };
type Fetcher = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;
type Operation = { id: number; kind: "load" | "grant" | "revoke" | "classify"; controller: AbortController };
type Listener = (state: DecisionClassificationClientState) => void;

const initialState = (wakeID: string): DecisionClassificationClientState => ({
  wakeID,
  phase: "loading",
  preview: null,
  models: [],
  selectedModelKey: "",
  consentChecked: false,
  revokeConfirmationChecked: false,
  grant: null,
  revokeReceipt: null,
  result: null,
  classificationAttempted: false,
  selectedChoice: null,
  error: "",
  notice: "Loading the exact event preview and local model metadata. No classification prompt is sent during this step.",
});

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value) && Object.getPrototypeOf(value) === Object.prototype;
}

function exactKeys(value: Record<string, unknown>, required: readonly string[], optional: readonly string[] = []): boolean {
  const keys = Object.keys(value);
  return required.every((key) => Object.hasOwn(value, key)) && keys.every((key) => required.includes(key) || optional.includes(key));
}

function boundedText(value: unknown, maxBytes: number, allowNewlines = false): value is string {
  if (typeof value !== "string" || value.length === 0 || new TextEncoder().encode(value).length > maxBytes) return false;
  const controls = allowNewlines ? /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/u : /[\u0000-\u001f\u007f]/u;
  return !controls.test(value) && isWellFormedUnicode(value);
}

function isWellFormedUnicode(value: string): boolean {
  for (let index = 0; index < value.length; index += 1) {
    const unit = value.charCodeAt(index);
    if (unit >= 0xd800 && unit <= 0xdbff) {
      const next = value.charCodeAt(index + 1);
      if (!(next >= 0xdc00 && next <= 0xdfff)) return false;
      index += 1;
    } else if (unit >= 0xdc00 && unit <= 0xdfff) {
      return false;
    }
  }
  return true;
}

function validID(value: unknown, maxLength = 256): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= maxLength && /^[A-Za-z0-9._:-]+$/u.test(value);
}

function validDigest(value: unknown): value is string {
  return typeof value === "string" && /^[0-9a-f]{64}$/u.test(value);
}

async function sha256(bytes: Uint8Array): Promise<string> {
  if (!globalThis.crypto?.subtle) throw new Error("secure_digest_unavailable");
  const copy = new Uint8Array(bytes.length);
  copy.set(bytes);
  const digest = await globalThis.crypto.subtle.digest("SHA-256", copy.buffer);
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function validatePreview(value: unknown, wakeID: string): Promise<DecisionClassificationWakePreview> {
  const required = ["wake_id", "event_id", "agent_id", "event_kind", "event_subject", "source_text", "source_sha256", "source_size_bytes", "purpose", "destination", "review_only"];
  if (!isRecord(value) || !exactKeys(value, required) || value.wake_id !== wakeID || !validID(value.event_id) ||
    !validID(value.agent_id) || !boundedText(value.event_kind, 256) || !boundedText(value.event_subject, 1024, true) ||
    !boundedText(value.source_text, maxPacketBytes, true) || !validDigest(value.source_sha256) ||
    !Number.isSafeInteger(value.source_size_bytes) || (value.source_size_bytes as number) < 1 ||
    (value.source_size_bytes as number) > maxPacketBytes || value.purpose !== DECISION_CLASSIFICATION_PREVIEW_PURPOSE ||
    value.destination !== DECISION_CLASSIFICATION_DESTINATION || value.review_only !== true) {
    throw new Error("preview_invalid");
  }
  const bytes = new TextEncoder().encode(value.source_text as string);
  if (bytes.length !== value.source_size_bytes || await sha256(bytes) !== value.source_sha256) throw new Error("preview_digest_mismatch");
  return value as DecisionClassificationWakePreview;
}

function validateCatalog(value: unknown): Catalog {
  if (!isRecord(value) || !exactKeys(value, ["runtime", "available", "scanned_at", "models"]) ||
    value.runtime !== "ollama-local" || value.available !== true || typeof value.scanned_at !== "string" ||
    !Number.isFinite(Date.parse(value.scanned_at)) || !Array.isArray(value.models) || value.models.length > 128) {
    throw new Error("catalog_unavailable");
  }
  const models: DecisionClassificationLocalModel[] = [];
  for (const candidate of value.models) {
    const required = ["name", "digest", "size_bytes"];
    const optional = ["family", "parameter_size", "quantization"];
    if (!isRecord(candidate) || !exactKeys(candidate, required, optional) || !boundedText(candidate.name, 200) ||
      !validDigest(candidate.digest) || !Number.isSafeInteger(candidate.size_bytes) || (candidate.size_bytes as number) < 1 ||
      optional.some((field) => Object.hasOwn(candidate, field) && !boundedText(candidate[field], 120))) {
      throw new Error("catalog_invalid");
    }
    models.push(candidate as DecisionClassificationLocalModel);
  }
  return { runtime: "ollama-local", available: true, scanned_at: value.scanned_at, models };
}

function modelKey(model: Pick<DecisionClassificationLocalModel, "name" | "digest">): string {
  return JSON.stringify([model.name, model.digest]);
}

function goCompatibleJSON(value: unknown): string {
  return JSON.stringify(value)
    .replace(/</gu, "\\u003c")
    .replace(/>/gu, "\\u003e")
    .replace(/&/gu, "\\u0026")
    .replace(/\u2028/gu, "\\u2028")
    .replace(/\u2029/gu, "\\u2029");
}

async function goCompatibleJSONDigest(value: unknown): Promise<string> {
  return sha256(new TextEncoder().encode(goCompatibleJSON(value)));
}

async function expectedRequestID(
  wakeID: string,
  preview: DecisionClassificationWakePreview,
  model: DecisionClassificationLocalModel,
  grant: DecisionClassificationGrant,
): Promise<string> {
  const binding = {
    wake_id: wakeID,
    task_id: DECISION_CLASSIFICATION_TASK_ID,
    event_id: preview.event_id,
    source_sha256: preview.source_sha256,
    model_name: model.name,
    model_digest: model.digest,
    purpose: grant.purpose,
    destination: preview.destination,
    grant_id: grant.id,
  };
  return `decision_${await goCompatibleJSONDigest(binding)}`;
}

function findSelectedModel(state: DecisionClassificationClientState): DecisionClassificationLocalModel | null {
  return state.models.find((model) => modelKey(model) === state.selectedModelKey) ?? null;
}

function samePreview(left: DecisionClassificationWakePreview, right: DecisionClassificationWakePreview): boolean {
  return left.wake_id === right.wake_id && left.event_id === right.event_id && left.event_kind === right.event_kind &&
    left.event_subject === right.event_subject && left.source_text === right.source_text && left.source_sha256 === right.source_sha256 &&
    left.source_size_bytes === right.source_size_bytes && left.purpose === right.purpose && left.destination === right.destination;
}

class ClientAPIError extends Error implements APIFailure {
  constructor(readonly status: number, readonly code: string) {
    super(code || `http_${status}`);
    this.name = "ClientAPIError";
  }
}

async function fetchJSON(fetcher: Fetcher, url: string, init: RequestInit, signal: AbortSignal): Promise<unknown> {
  const response = await fetcher(url, { ...init, signal, cache: "no-store", credentials: "same-origin" });
  if (signal.aborted) throw new DOMException("The request was aborted.", "AbortError");
  const raw = await readBoundedResponseText(response, signal);
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    throw new Error("response_invalid_json");
  }
  if (!response.ok) {
    const code = isRecord(parsed) && typeof parsed.error_code === "string" && /^[a-z0-9_]{1,64}$/u.test(parsed.error_code)
      ? parsed.error_code
      : `http_${response.status}`;
    throw new ClientAPIError(response.status, code);
  }
  return parsed;
}

async function readBoundedResponseText(response: Response, signal: AbortSignal): Promise<string> {
  const declaredLength = Number(response.headers.get("content-length"));
  if (Number.isFinite(declaredLength) && declaredLength > maxResponseBytes) {
    void response.body?.cancel().catch(() => undefined);
    throw new Error("response_too_large");
  }
  if (!response.body) {
    const raw = await response.text();
    if (signal.aborted) throw new DOMException("The request was aborted.", "AbortError");
    if (new TextEncoder().encode(raw).length > maxResponseBytes) throw new Error("response_too_large");
    return raw;
  }

  const reader = response.body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  try {
    while (true) {
      if (signal.aborted) throw new DOMException("The request was aborted.", "AbortError");
      const next = await reader.read();
      if (next.done) break;
      total += next.value.byteLength;
      if (total > maxResponseBytes) {
        await reader.cancel().catch(() => undefined);
        throw new Error("response_too_large");
      }
      chunks.push(next.value);
    }
  } finally {
    reader.releaseLock();
  }
  if (signal.aborted) throw new DOMException("The request was aborted.", "AbortError");
  const bytes = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    bytes.set(chunk, offset);
    offset += chunk.byteLength;
  }
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    throw new Error("response_invalid_utf8");
  }
}

function validateGrant(value: unknown, preview: DecisionClassificationWakePreview, model: DecisionClassificationLocalModel): DecisionClassificationGrant {
  const required = ["id", "source_id", "source_sha256", "model_name", "model_digest", "destination", "purpose", "granted_at", "expires_at", "status"];
  const optional = ["consumed_at", "revoked_at"];
  if (!isRecord(value) || !exactKeys(value, required, optional) || !validID(value.id, 128) ||
    value.source_id !== preview.event_id || value.source_sha256 !== preview.source_sha256 ||
    value.model_name !== model.name || value.model_digest !== model.digest || value.destination !== preview.destination ||
    value.purpose !== DECISION_CLASSIFICATION_PURPOSE || value.status !== "granted" || Object.hasOwn(value, "consumed_at") || Object.hasOwn(value, "revoked_at") ||
    typeof value.granted_at !== "string" || typeof value.expires_at !== "string" ||
    !Number.isFinite(Date.parse(value.granted_at)) || !Number.isFinite(Date.parse(value.expires_at)) ||
    Date.parse(value.expires_at) <= Date.parse(value.granted_at)) {
    throw new Error("grant_binding_invalid");
  }
  return value as DecisionClassificationGrant;
}

function validateRevocationReceipt(value: unknown, expected: DecisionClassificationGrant): DecisionClassificationRevokeReceipt {
  const required = ["id", "source_id", "source_sha256", "model_name", "model_digest", "destination", "purpose", "granted_at", "expires_at", "status"];
  const optional = ["consumed_at", "revoked_at"];
  if (!isRecord(value) || !exactKeys(value, required, optional) ||
    value.id !== expected.id || value.source_id !== expected.source_id || value.source_sha256 !== expected.source_sha256 ||
    value.model_name !== expected.model_name || value.model_digest !== expected.model_digest ||
    value.destination !== expected.destination || value.purpose !== DECISION_CLASSIFICATION_PURPOSE ||
    value.granted_at !== expected.granted_at || value.expires_at !== expected.expires_at ||
    Object.hasOwn(value, "consumed_at") ||
    (value.status !== "revoked" && value.status !== "expired")) {
    throw new Error("revoke_receipt_invalid");
  }
  if (value.status === "revoked") {
    if (typeof value.revoked_at !== "string" || !Number.isFinite(Date.parse(value.revoked_at))) throw new Error("revoke_receipt_invalid");
  } else if (Object.hasOwn(value, "revoked_at")) {
    throw new Error("revoke_receipt_invalid");
  }
  return {
    id: expected.id,
    status: value.status,
    expires_at: expected.expires_at,
    ...(value.status === "revoked" ? { revoked_at: value.revoked_at as string } : {}),
  };
}

function validProbabilityList(value: unknown): boolean {
  if (!Array.isArray(value) || value.length !== 2) return false;
  let total = 0;
  for (let index = 0; index < choiceIDs.length; index += 1) {
    const item = value[index];
    if (!isRecord(item) || !exactKeys(item, ["choice_id", "probability"]) || item.choice_id !== choiceIDs[index] ||
      typeof item.probability !== "number" || !Number.isFinite(item.probability) || item.probability < 0 || item.probability > 1) return false;
    total += item.probability;
  }
  return Number.isFinite(total) && Math.abs(total - 1) <= 1e-6;
}

async function validateClassificationResult(
  value: unknown,
  wakeID: string,
  preview: DecisionClassificationWakePreview,
  model: DecisionClassificationLocalModel,
  grant: DecisionClassificationGrant,
): Promise<DecisionClassificationResult> {
  if (!isRecord(value) || !exactKeys(value, ["proposal", "citation", "review_only", "persisted", "authority_created", "provider_actionable"]) ||
    value.review_only !== true || value.persisted !== false || value.authority_created !== false || value.provider_actionable !== false) {
    throw new Error("classification_response_invalid");
  }
  const proposal = value.proposal;
  const proposalRequired = ["request_id", "task_id", "request_sha256", "context_id", "context_sha256", "model_name", "model_digest", "purpose", "destination", "state", "probabilities", "status", "model_qualification_status", "session_only", "proposal_only"];
  if (!isRecord(proposal) || !exactKeys(proposal, proposalRequired, ["choice_id", "reason_code"]) ||
    !validID(proposal.request_id, 96) || !validDigest(proposal.request_sha256) ||
    proposal.task_id !== DECISION_CLASSIFICATION_TASK_ID ||
    proposal.context_id !== preview.event_id || proposal.context_sha256 !== preview.source_sha256 ||
    proposal.model_name !== model.name || proposal.model_digest !== model.digest || proposal.purpose !== DECISION_CLASSIFICATION_PURPOSE ||
    proposal.destination !== preview.destination || proposal.status !== "untrusted_proposal" ||
    proposal.model_qualification_status !== "not_qualified" || proposal.session_only !== true || proposal.proposal_only !== true) {
    throw new Error("classification_proposal_invalid");
  }
  const expectedID = await expectedRequestID(wakeID, preview, model, grant);
  const expectedSHA256 = await goCompatibleJSONDigest({
    request_id: expectedID,
    task_id: DECISION_CLASSIFICATION_TASK_ID,
    context_id: preview.event_id,
    context_sha256: preview.source_sha256,
    context: preview.source_text,
    model_name: model.name,
    model_digest: model.digest,
    model_size_bytes: model.size_bytes,
    purpose: grant.purpose,
    destination: preview.destination,
    grant_id: grant.id,
    choices: ["choice_a", "choice_b"],
  });
  if (proposal.request_id !== expectedID || proposal.request_sha256 !== expectedSHA256) throw new Error("classification_binding_invalid");
  if (proposal.state === "classified") {
    if (!choiceIDs.includes(proposal.choice_id as DecisionClassifierChoiceID) || Object.hasOwn(proposal, "reason_code") || !validProbabilityList(proposal.probabilities)) {
      throw new Error("classification_proposal_invalid");
    }
    const probabilities = proposal.probabilities as Array<{ choice_id: DecisionClassifierChoiceID; probability: number }>;
    const max = Math.max(...probabilities.map(({ probability }) => probability));
    if (probabilities.filter(({ probability }) => probability === max).length !== 1 ||
      !probabilities.some(({ choice_id, probability }) => choice_id === proposal.choice_id && probability === max)) {
      throw new Error("classification_proposal_invalid");
    }
  } else if (proposal.state === "uncertain") {
    if (Object.hasOwn(proposal, "choice_id") || typeof proposal.reason_code !== "string" || !validReasons.has(proposal.reason_code) || !validProbabilityList(proposal.probabilities)) {
      throw new Error("classification_proposal_invalid");
    }
  } else if (proposal.state === "abstained") {
    if (Object.hasOwn(proposal, "choice_id") || typeof proposal.reason_code !== "string" || !validReasons.has(proposal.reason_code) ||
      !Array.isArray(proposal.probabilities) || proposal.probabilities.length !== 0) throw new Error("classification_proposal_invalid");
  } else {
    throw new Error("classification_proposal_invalid");
  }

  const citation = value.citation;
  if (!isRecord(citation) || !exactKeys(citation, ["source_id", "source_sha256", "label", "excerpt", "start_byte", "end_byte"]) ||
    citation.source_id !== preview.event_id || citation.source_sha256 !== preview.source_sha256 ||
    !boundedText(citation.label, 256) || !citation.label.toLowerCase().includes("citation excerpt") ||
    !boundedText(citation.excerpt, maxCitationBytes, true) || !Number.isSafeInteger(citation.start_byte) ||
    !Number.isSafeInteger(citation.end_byte) || citation.start_byte !== 0 || (citation.end_byte as number) < 1 ||
    (citation.end_byte as number) > maxCitationBytes) {
    throw new Error("classification_citation_invalid");
  }
  if (!citation.label.includes(`bytes 0–${citation.end_byte} of ${preview.source_size_bytes}`)) throw new Error("classification_citation_invalid");
  const sourceBytes = new TextEncoder().encode(preview.source_text);
  const citationBytes = new TextEncoder().encode(citation.excerpt as string);
  if (citationBytes.length !== citation.end_byte || citationBytes.length > sourceBytes.length) {
    throw new Error("classification_citation_invalid");
  }
  for (let index = 0; index < citationBytes.length; index += 1) {
    if (sourceBytes[index] !== citationBytes[index]) throw new Error("classification_citation_invalid");
  }
  return value as DecisionClassificationResult;
}

function errorCode(error: unknown): string {
  return error instanceof ClientAPIError ? error.code : error instanceof Error ? error.message : "request_failed";
}

function isStaleCode(code: string): boolean {
  return ["source_changed", "model_changed", "model_unavailable", "destination_changed", "grant_revoked", "grant_expired", "grant_consumed", "grant_mismatch"].includes(code);
}

function friendlyError(code: string, status?: number): string {
  if (code === "owner_verification_required" || code === "owner_verification_unavailable" || status === 401 || status === 403) return "Owner verification is required or the exact review grant was denied. No proposal is shown.";
  if (code === "source_changed" || code === "preview_digest_mismatch") return "The exact event source changed or failed digest verification. No proposal is shown; refresh the preview and review it again.";
  if (code === "model_changed" || code === "model_unavailable" || code === "destination_changed") return "The selected local model or fixed loopback destination no longer matches this review. No proposal is shown.";
  if (code === "grant_revoked" || code === "grant_expired" || code === "grant_consumed" || code === "grant_mismatch") return "The exact session grant is no longer usable. No proposal is shown.";
  if (status === 503 || code === "runtime_unavailable" || code === "catalog_unavailable") return "The local model runtime or owner-gated review service is unavailable. No prompt was sent.";
  if (code.startsWith("classification_") || code === "response_invalid_json" || code === "response_too_large") return "The response did not match the bounded review contract. No proposal is shown.";
  return "The exact local review could not be completed. No proposal is shown.";
}

export class DecisionClassificationClient {
  private current: DecisionClassificationClientState;
  private readonly listeners = new Set<Listener>();
  private nextOperationID = 0;
  private activeOperation: Operation | null = null;
  private started = false;
  private disposed = false;

  constructor(readonly wakeID: string, private readonly fetcher: Fetcher = globalThis.fetch.bind(globalThis)) {
    this.current = initialState(wakeID);
  }

  snapshot(): DecisionClassificationClientState {
    return this.current;
  }

  subscribe(listener: Listener): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  start(): Promise<void> {
    if (this.disposed) {
      this.disposed = false;
      this.current = initialState(this.wakeID);
      this.started = false;
    }
    if (this.started) return Promise.resolve();
    this.started = true;
    return this.loadInputs(false);
  }

  dispose(): void {
    const grantAtClose = this.current.grant;
    const revokeInFlight = this.activeOperation?.kind === "revoke";
    const classificationAttempted = this.current.classificationAttempted;
    const classificationReturned = ["result", "dismissed"].includes(this.current.phase);
    this.disposed = true;
    this.nextOperationID += 1;
    this.activeOperation?.controller.abort();
    this.activeOperation = null;
    this.started = false;
    this.current = initialState(this.wakeID);
    this.current.phase = "cancelled";
    this.current.notice = grantAtClose?.status === "granted"
      ? revokeInFlight
        ? `This panel closed while revocation was pending. Closing did not revoke grant ${grantAtClose.id}; its status is unknown and it may remain active until expiry. No classification will be replayed.`
        : classificationAttempted && classificationReturned
          ? `This panel closed after its one-use classification grant ${grantAtClose.id} was used. Closing did not change or replay that grant.`
          : classificationAttempted
            ? `This panel closed after classification was submitted. Grant ${grantAtClose.id} may have been consumed or may remain active until expiry; closing did not revoke it and the request will not be replayed.`
            : `This panel closed without revoking grant ${grantAtClose.id}. Closing does not revoke it; it may remain active until used or its expiry time. Revoke it explicitly before closing if you want to end it early.`
      : "This review panel closed. No proposal was retained and closing did not revoke any grant.";
    this.listeners.clear();
  }

  selectModel(selection: string): void {
    if (this.disposed || this.current.phase !== "ready" || this.current.grant || this.activeOperation) return;
    const model = this.current.models.find((candidate) => modelKey(candidate) === selection);
    if (!model) return;
    this.update({ selectedModelKey: selection, consentChecked: false, result: null, selectedChoice: null, error: "", notice: "Model selection changed. Review the exact disclosure and consent again." });
  }

  setConsent(checked: boolean): void {
    if (this.disposed || this.activeOperation || !["ready", "grant_ready"].includes(this.current.phase)) return;
    if (!this.previewAndModelMatch()) return;
    this.update({ consentChecked: checked, error: "" });
  }

  setRevokeConfirmation(checked: boolean): void {
    if (this.disposed || this.activeOperation || !this.current.grant ||
      !["grant_ready", "revoke_denied", "revoke_unknown"].includes(this.current.phase)) return;
    this.update({ revokeConfirmationChecked: checked, consentChecked: false, error: "" });
  }

  async refreshInputs(): Promise<void> {
    if (this.disposed || this.activeOperation || this.current.grant || ["grant_unknown", "classification_unknown", "dismissed"].includes(this.current.phase)) return;
    await this.loadInputs(true);
  }

  acceptFreshInputs(): void {
    if (this.disposed || this.current.phase !== "stale" || !this.current.preview) return;
    this.update({
      phase: "ready", selectedModelKey: "", consentChecked: false, revokeConfirmationChecked: false,
      grant: null, revokeReceipt: null, result: null,
      classificationAttempted: false, selectedChoice: null, error: "",
      notice: "Updated exact inputs are ready. Select a model and give fresh consent before creating a new session grant.",
    });
  }

  async createGrant(): Promise<void> {
    if (this.disposed || this.activeOperation || this.current.phase !== "ready" || !this.current.consentChecked || !this.previewAndModelMatch()) return;
    const preview = this.current.preview!;
    const model = findSelectedModel(this.current)!;
    const operation = this.beginOperation("grant", "granting", { consentChecked: false, error: "", notice: "Creating a process-session grant for these exact inputs. No model prompt is sent by grant creation." });
    if (!operation) return;
    try {
      const value = await fetchJSON(this.fetcher, `/api/v1/wake-requests/${encodeURIComponent(this.wakeID)}/analysis-grants`, {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ source_sha256: preview.source_sha256, model_name: model.name, model_digest: model.digest, task_id: DECISION_CLASSIFICATION_TASK_ID }),
      }, operation.controller.signal);
      if (!this.isCurrent(operation)) return;
      const grant = validateGrant(value, preview, model);
      this.finishOperation(operation, {
        phase: "grant_ready", grant, revokeConfirmationChecked: false, revokeReceipt: null,
        consentChecked: false, result: null, classificationAttempted: false,
        notice: "The exact session grant is ready. The model has not received a prompt. Review the disclosure again and separately confirm one classification.",
      });
    } catch (error) {
      if (!this.isCurrent(operation)) return;
      const code = errorCode(error);
      const status = error instanceof ClientAPIError ? error.status : undefined;
      if (isStaleCode(code)) {
        this.finishOperation(operation, { phase: "error", grant: null, result: null, consentChecked: false, selectedChoice: null, error: friendlyError(code, status), notice: "Refresh the exact packet and model inventory before creating another grant. Any earlier grant is not reused and may remain active until expiry or revocation." });
      } else if (!status || status >= 500 || code === "grant_binding_invalid") {
        this.finishOperation(operation, { phase: "grant_unknown", grant: null, result: null, consentChecked: false, error: "", notice: "The grant response is unknown or malformed. No classification was sent. This panel will not retry grant creation for this binding." });
      } else {
        this.finishOperation(operation, { phase: "error", grant: null, result: null, consentChecked: false, error: friendlyError(code, status), notice: "The grant was not confirmed. Review the exact inputs before trying again." });
      }
    }
  }

  async revokeGrant(): Promise<void> {
    if (this.disposed || this.activeOperation || !this.current.revokeConfirmationChecked || !this.current.grant ||
      !["grant_ready", "revoke_denied", "revoke_unknown"].includes(this.current.phase) ||
      this.current.classificationAttempted) return;
    const grant = this.current.grant;
    if (grant.status !== "granted" || grant.purpose !== DECISION_CLASSIFICATION_PURPOSE) return;
    const operation = this.beginOperation("revoke", "revoking", {
      revokeConfirmationChecked: false, consentChecked: false, result: null, selectedChoice: null, error: "",
      notice: `Revoking only exact session grant ${grant.id}. No classification will be sent by this panel.`,
    });
    if (!operation) return;
    try {
      const value = await fetchJSON(this.fetcher, `/api/v1/permissions/model-grants/${encodeURIComponent(grant.id)}`, {
        method: "DELETE",
      }, operation.controller.signal);
      if (!this.isCurrent(operation)) return;
      const revokeReceipt = validateRevocationReceipt(value, grant);
      this.finishOperation(operation, {
        phase: "revoked", grant: null, revokeReceipt, revokeConfirmationChecked: false,
        consentChecked: false, result: null, selectedChoice: null, error: "",
        notice: revokeReceipt.status === "revoked"
          ? `Exact grant ${grant.id} was revoked. No classification was sent.`
          : `Exact grant ${grant.id} was already expired and is inactive. No classification was sent.`,
      });
    } catch (error) {
      if (!this.isCurrent(operation)) return;
      const status = error instanceof ClientAPIError ? error.status : undefined;
      const code = errorCode(error);
      const denied = status !== undefined && status >= 400 && status < 500 && status !== 404;
      this.finishOperation(operation, {
        phase: denied ? "revoke_denied" : "revoke_unknown",
        revokeConfirmationChecked: false, consentChecked: false, result: null, selectedChoice: null,
        error: "",
        notice: denied
          ? `Revocation was denied for exact grant ${grant.id}. It may remain active until used or expiry; classification is blocked in this panel.`
          : `No exact revocation receipt was confirmed for grant ${grant.id} (${code}). It may remain active or may already be inactive; classification is blocked in this panel.`,
      });
    }
  }

  async classify(): Promise<void> {
    if (this.disposed || this.activeOperation || this.current.phase !== "grant_ready" || !this.current.consentChecked ||
      !this.current.grant || this.current.classificationAttempted || !this.previewAndModelMatch()) return;
    const preview = this.current.preview!;
    const model = findSelectedModel(this.current)!;
    const grant = this.current.grant;
    if (grant.source_id !== preview.event_id || grant.source_sha256 !== preview.source_sha256 || grant.model_name !== model.name ||
      grant.model_digest !== model.digest || grant.destination !== preview.destination || grant.purpose !== DECISION_CLASSIFICATION_PURPOSE || grant.status !== "granted") {
      this.update({ phase: "error", grant: null, result: null, consentChecked: false, selectedChoice: null, error: "The current selection does not match the exact session grant. No proposal is shown; refresh before creating another grant." });
      return;
    }
    const operation = this.beginOperation("classify", "classifying", {
      consentChecked: false, error: "", result: null, selectedChoice: null, classificationAttempted: true,
      notice: "One explicit fixed-choice local classification is running. You can cancel; untrusted output will not be retained.",
    });
    if (!operation) return;
    try {
      const value = await fetchJSON(this.fetcher, `/api/v1/wake-requests/${encodeURIComponent(this.wakeID)}/decision-classification`, {
        method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ grant_id: grant.id }),
      }, operation.controller.signal);
      if (!this.isCurrent(operation)) return;
      const result = await validateClassificationResult(value, this.wakeID, preview, model, grant);
      this.finishOperation(operation, { phase: "result", result, consentChecked: false, error: "", notice: "Untrusted proposal returned for manual review only. No memory, authority, approval, or provider action was created." });
    } catch (error) {
      if (!this.isCurrent(operation)) return;
      const code = errorCode(error);
      const status = error instanceof ClientAPIError ? error.status : undefined;
      if (isStaleCode(code)) {
        this.finishOperation(operation, { phase: "error", grant: null, result: null, consentChecked: false, selectedChoice: null, error: friendlyError(code, status), notice: "Refresh the exact packet and model inventory before continuing. The earlier grant will not be reused and may remain active until expiry or revocation." });
      } else if (error instanceof DOMException && error.name === "AbortError") {
        this.finishOperation(operation, { phase: "cancelled", result: null, consentChecked: false, selectedChoice: null, notice: "Classification was cancelled. No proposal is shown; this panel will not replay the request with the same grant." });
      } else if (!status || status >= 500 || code.startsWith("classification_") || code.startsWith("response_")) {
        this.finishOperation(operation, { phase: "classification_unknown", result: null, consentChecked: false, selectedChoice: null, error: friendlyError(code, status), notice: "The classification outcome is unknown or invalid. No result is shown and this grant will not be replayed by the panel." });
      } else {
        this.finishOperation(operation, { phase: "error", result: null, consentChecked: false, selectedChoice: null, error: friendlyError(code, status), notice: "The classification did not return a reviewable result. This grant will not be replayed by the panel." });
      }
    }
  }

  cancel(): void {
    const operation = this.activeOperation;
    if (!operation) return;
    this.nextOperationID += 1;
    this.activeOperation = null;
    operation.controller.abort();
    if (operation.kind === "grant") {
      this.update({ phase: "grant_unknown", grant: null, result: null, consentChecked: false, error: "", notice: "Grant creation was cancelled after submission. Its outcome is unknown, so no classification was sent and this panel will not retry." });
    } else if (operation.kind === "revoke") {
      this.update({ phase: "revoke_unknown", revokeConfirmationChecked: false, result: null, consentChecked: false, error: "", notice: `Revocation for grant ${this.current.grant?.id ?? "the exact session grant"} was cancelled after submission. Its outcome is unknown, classification is blocked, and closing does not imply revocation.` });
    } else {
      this.update({ phase: "cancelled", result: null, consentChecked: false, selectedChoice: null, error: "", notice: operation.kind === "classify"
        ? "Classification was cancelled. No proposal is shown; this panel will not replay the request with the same grant."
        : "Preview loading was cancelled. No source or model result is shown." });
    }
  }

  chooseForSession(action: { action: "select_choice"; choice_id: DecisionClassifierChoiceID; request_id: string; request_sha256: string; context_id: string; context_sha256: string; source_id: string; source_sha256: string; start_byte: number; end_byte: number; session_only: true }): void {
    if (this.disposed || this.current.phase !== "result" || !this.current.result || !this.reviewActionMatches(action)) return;
    this.update({ selectedChoice: action.choice_id, notice: `You selected ${action.choice_id} for this panel session only. Nothing was saved or authorized.` });
  }

  dismissForSession(action: { action: "dismiss"; request_id: string; request_sha256: string; context_id: string; context_sha256: string; source_id: string; source_sha256: string; start_byte: number; end_byte: number; session_only: true }): void {
    if (this.disposed || this.current.phase !== "result" || !this.current.result || !this.reviewActionMatches(action)) return;
    this.update({ phase: "dismissed", result: null, selectedChoice: null, notice: "Proposal dismissed for this panel session only. Nothing was saved or authorized." });
  }

  private async loadInputs(refresh: boolean): Promise<void> {
    if (!validID(this.wakeID, 128)) {
      this.update({ phase: "error", error: "A valid selected wake ID is required before local review." });
      return;
    }
    const previous = this.current;
    const operation = this.beginOperation("load", refresh ? "refreshing" : "loading", {
      error: "", result: null, selectedChoice: null, consentChecked: false,
      revokeConfirmationChecked: false, revokeReceipt: null,
      notice: refresh ? "Refreshing the exact event packet and local model inventory. Any result from the earlier view is hidden." : this.current.notice,
    });
    if (!operation) return;
    try {
      const wakePath = `/api/v1/wake-requests/${encodeURIComponent(this.wakeID)}/analysis-preview`;
      const previewValue = await fetchJSON(this.fetcher, wakePath, { method: "GET" }, operation.controller.signal);
      if (!this.isCurrent(operation)) return;
      const preview = await validatePreview(previewValue, this.wakeID);
      if (!this.isCurrent(operation)) return;
      const catalogValue = await fetchJSON(this.fetcher, "/api/v1/models", { method: "GET" }, operation.controller.signal);
      if (!this.isCurrent(operation)) return;
      const catalog = validateCatalog(catalogValue);
      const oldModel = previous.models.find((model) => modelKey(model) === previous.selectedModelKey);
      const modelStillExact = !oldModel || catalog.models.some((model) => model.name === oldModel.name && model.digest === oldModel.digest);
      const sourceStillExact = !previous.preview || samePreview(previous.preview, preview);
      const stale = refresh && (!sourceStillExact || !modelStillExact);
      this.finishOperation(operation, {
        phase: stale ? "stale" : "ready", preview, models: catalog.models,
        selectedModelKey: stale || !oldModel || !modelStillExact ? "" : modelKey(oldModel),
        grant: null, revokeReceipt: null, revokeConfirmationChecked: false,
        result: null, consentChecked: false, classificationAttempted: false, selectedChoice: null,
        error: stale ? "The source or installed-model digest changed. Review the updated exact inputs before continuing." : "",
        notice: stale
          ? "The earlier grant and any proposal are discarded by this panel. A prior session grant, if created, is not revoked here and remains bound to its old digest until expiry or revocation."
          : catalog.models.length === 0 ? "Exact source preview is ready, but no installed local model is available." : "Exact source preview and local model metadata are ready. No prompt was sent.",
      });
    } catch (error) {
      if (!this.isCurrent(operation)) return;
      const code = errorCode(error);
      const status = error instanceof ClientAPIError ? error.status : undefined;
      if (error instanceof DOMException && error.name === "AbortError") {
        this.finishOperation(operation, { phase: "cancelled", preview: null, models: [], grant: null, revokeReceipt: null, revokeConfirmationChecked: false, result: null, selectedModelKey: "", error: "", notice: "Preview loading was cancelled. No source or model result is shown." });
      } else {
        this.finishOperation(operation, { phase: "error", preview: null, models: [], grant: null, revokeReceipt: null, revokeConfirmationChecked: false, result: null, selectedModelKey: "", error: friendlyError(code, status), notice: "No consent or classification action is available until fresh exact inputs load." });
      }
    }
  }

  private beginOperation(kind: Operation["kind"], phase: DecisionClassificationClientPhase, patch: Partial<DecisionClassificationClientState>): Operation | null {
    if (this.disposed || this.activeOperation) return null;
    const operation: Operation = { id: ++this.nextOperationID, kind, controller: new AbortController() };
    this.activeOperation = operation;
    this.update({ ...patch, phase });
    return operation;
  }

  private isCurrent(operation: Operation): boolean {
    return !this.disposed && this.activeOperation?.id === operation.id && !operation.controller.signal.aborted;
  }

  private finishOperation(operation: Operation, patch: Partial<DecisionClassificationClientState>): void {
    if (!this.isCurrent(operation)) return;
    this.activeOperation = null;
    this.update(patch);
  }

  private update(patch: Partial<DecisionClassificationClientState>): void {
    if (this.disposed) return;
    this.current = { ...this.current, ...patch, wakeID: this.wakeID };
    for (const listener of this.listeners) listener(this.current);
  }

  private previewAndModelMatch(): boolean {
    const preview = this.current.preview;
    const model = findSelectedModel(this.current);
    return Boolean(preview && preview.wake_id === this.wakeID && preview.destination === DECISION_CLASSIFICATION_DESTINATION &&
      preview.purpose === DECISION_CLASSIFICATION_PREVIEW_PURPOSE && model && this.current.models.some((candidate) => modelKey(candidate) === modelKey(model)));
  }

  private reviewActionMatches(action: { request_id: string; request_sha256: string; context_id: string; context_sha256: string; source_id: string; source_sha256: string; start_byte: number; end_byte: number; session_only: true }): boolean {
    const result = this.current.result;
    const citation = result?.citation;
    return Boolean(result && citation && action.session_only === true &&
      action.request_id === result.proposal.request_id && action.request_sha256 === result.proposal.request_sha256 &&
      action.context_id === result.proposal.context_id && action.context_sha256 === result.proposal.context_sha256 &&
      action.source_id === citation.source_id && action.source_sha256 === citation.source_sha256 &&
      action.start_byte === citation.start_byte && action.end_byte === citation.end_byte);
  }
}

export type DecisionClassificationClientSurfaceProps = {
  state: DecisionClassificationClientState;
  client: DecisionClassificationClient;
};

export function DecisionClassificationClientSurface({ state, client }: DecisionClassificationClientSurfaceProps) {
  const preview = state.preview;
  const selectedModel = findSelectedModel(state);
  const busy = ["loading", "refreshing", "granting", "classifying"].includes(state.phase);
  const canGrant = state.phase === "ready" && Boolean(preview && selectedModel && state.consentChecked);
  const canClassify = state.phase === "grant_ready" && Boolean(preview && selectedModel && state.grant && state.consentChecked && !state.classificationAttempted);

  return (
    <section className="decision-classification-client" aria-label="Exact local decision classification">
      <header className="decision-classification-client__header">
        <p className="decision-classification-client__eyebrow">F09 · owner-triggered local review</p>
        <h2>Fixed-choice event review</h2>
      </header>
      <p className="decision-classification-client__boundary">
        <strong>Unqualified local model · untrusted proposal only.</strong> This panel sends one explicitly reviewed event packet to the fixed loopback model only after separate exact consent. It cannot save memory, create authority, approve an action, or contact a provider.
      </p>
      <p className="decision-classification-client__state" role="status">{state.notice}</p>
      {state.error && <p className="decision-classification-client__error" role="alert">{state.error}</p>}

      {preview && (
        <section className="decision-classification-client__packet" aria-label="Exact event packet preview">
          <h3>Exact event packet</h3>
          <dl>
            <div><dt>Event ID</dt><dd><code>{preview.event_id}</code></dd></div>
            <div><dt>Event kind</dt><dd>{preview.event_kind}</dd></div>
            <div><dt>Subject</dt><dd>{preview.event_subject}</dd></div>
            <div><dt>Complete packet digest</dt><dd><code>{preview.source_sha256}</code></dd></div>
            <div><dt>Packet size</dt><dd>{preview.source_size_bytes} bytes</dd></div>
          </dl>
          <p>The digest covers the complete event packet shown below. This is the exact bounded text that will be sent if you later confirm classification.</p>
          <pre>{preview.source_text}</pre>
        </section>
      )}

      {state.phase === "ready" && (
        <section className="decision-classification-client__controls" aria-label="Select local model and consent">
          <label>
            <span>Installed local model</span>
            <select value={state.selectedModelKey} onChange={(event) => client.selectModel(event.currentTarget.value)} disabled={busy || state.models.length === 0}>
              <option value="">Choose one installed model</option>
              {state.models.map((model) => <option key={modelKey(model)} value={modelKey(model)}>{model.name} · {model.digest}</option>)}
            </select>
          </label>
          {selectedModel && preview && <ExactDecisionDisclosure preview={preview} model={selectedModel} />}
          <label className="decision-classification-client__consent">
            <input type="checkbox" checked={state.consentChecked} disabled={!selectedModel || !preview || busy} onChange={(event) => client.setConsent(event.currentTarget.checked)} />
            <span>I reviewed the exact event, model name and digest, purpose, and loopback destination. Create one process-session grant bound to this exact packet; no classification starts yet.</span>
          </label>
          <button type="button" disabled={!canGrant} onClick={() => void client.createGrant()}>Create exact session grant</button>
        </section>
      )}

      {state.phase === "granting" && preview && selectedModel && <ExactDecisionDisclosure preview={preview} model={selectedModel} />}
      {state.phase === "granting" && <div className="decision-classification-client__busy"><p role="status">Creating the exact process-session grant…</p><button type="button" onClick={() => client.cancel()}>Cancel</button></div>}

      {["loading", "refreshing"].includes(state.phase) && <div className="decision-classification-client__busy"><p role="status">{state.phase === "loading" ? "Loading exact event and model metadata…" : "Refreshing exact event and model metadata…"}</p><button type="button" onClick={() => client.cancel()}>Cancel</button></div>}

      {state.phase === "grant_ready" && preview && selectedModel && state.grant && (
        <section className="decision-classification-client__controls" aria-label="Confirm one local classification">
          <ExactDecisionDisclosure preview={preview} model={selectedModel} />
          <p>The grant is session-only and expires at <time dateTime={state.grant.expires_at}>{state.grant.expires_at}</time>. Creating it did not send the event to the model.</p>
          <label className="decision-classification-client__consent">
            <input type="checkbox" checked={state.consentChecked} disabled={busy} onChange={(event) => client.setConsent(event.currentTarget.checked)} />
            <span>I confirm this exact event and model binding, and authorize one fixed-choice classification now.</span>
          </label>
          <button type="button" disabled={!canClassify} onClick={() => void client.classify()}>Classify this event once</button>
          <p className="decision-classification-client__fineprint">Destination: <code>{preview.destination}</code> · Purpose: <code>{DECISION_CLASSIFICATION_PURPOSE}</code></p>
        </section>
      )}

      {state.phase === "grant_ready" && state.grant && (
        <section className="decision-classification-client__controls" aria-label="Revoke exact session grant">
          <label className="decision-classification-client__consent">
            <input type="checkbox" checked={state.revokeConfirmationChecked} disabled={busy} onChange={(event) => client.setRevokeConfirmation(event.currentTarget.checked)} />
            <span>I confirm revocation of this exact session grant: <code>{state.grant.id}</code>. Revocation blocks classification through this grant.</span>
          </label>
          <button type="button" disabled={!state.revokeConfirmationChecked || busy} onClick={() => void client.revokeGrant()}>Revoke this exact session grant</button>
        </section>
      )}

      {state.phase === "revoking" && <div className="decision-classification-client__busy"><p role="status">Requesting revocation of the exact session grant. Classification is blocked while the outcome is pending.</p><button type="button" onClick={() => client.cancel()}>Stop waiting</button></div>}

      {["revoke_denied", "revoke_unknown"].includes(state.phase) && state.grant && (
        <section className="decision-classification-client__controls" aria-label="Retry exact grant revocation">
          <p className="decision-classification-client__warning" role="alert">{state.notice}</p>
          <label className="decision-classification-client__consent">
            <input type="checkbox" checked={state.revokeConfirmationChecked} disabled={busy} onChange={(event) => client.setRevokeConfirmation(event.currentTarget.checked)} />
            <span>Retry revocation for the same exact grant ID <code>{state.grant.id}</code>. No replacement grant will be created.</span>
          </label>
          <button type="button" disabled={!state.revokeConfirmationChecked || busy} onClick={() => void client.revokeGrant()}>Retry exact grant revocation</button>
        </section>
      )}

      {state.phase === "revoked" && state.revokeReceipt && (
        <section className="decision-classification-client__state" role="status" aria-label="Exact grant revocation receipt">
          <h3>{state.revokeReceipt.status === "revoked" ? "Grant revocation confirmed" : "Grant expiry confirmed"}</h3>
          <p>Exact grant ID: <code>{state.revokeReceipt.id}</code></p>
          <p>Server status: <code>{state.revokeReceipt.status}</code></p>
          {state.revokeReceipt.revoked_at && <p>Revoked at: <time dateTime={state.revokeReceipt.revoked_at}>{state.revokeReceipt.revoked_at}</time></p>}
          <p>Expires at: <time dateTime={state.revokeReceipt.expires_at}>{state.revokeReceipt.expires_at}</time></p>
          <p>No classification was sent by the revoke action, and this grant cannot be used again by this panel.</p>
        </section>
      )}

      {state.phase === "classifying" && preview && selectedModel && <ExactDecisionDisclosure preview={preview} model={selectedModel} />}
      {state.phase === "classifying" && <div className="decision-classification-client__busy"><p role="status">Running one bounded fixed-choice classification…</p><button type="button" onClick={() => client.cancel()}>Cancel classification</button></div>}

      {state.phase === "result" && state.result && (
        <DecisionClassifierProposalReview
          proposal={state.result.proposal}
          citation={state.result.citation}
          onSelectChoice={(action) => client.chooseForSession(action)}
          onDismiss={(action) => client.dismissForSession(action)}
        />
      )}
      {state.phase === "result" && state.selectedChoice && <p className="decision-classification-client__state" role="status">Session-only manual choice recorded: {DECISION_CLASSIFICATION_CHOICE_LABELS[state.selectedChoice]}. No write or authority change occurred.</p>}
      {state.phase === "dismissed" && <p className="decision-classification-client__state" role="status">Proposal dismissed for this panel session. No write or authority change occurred.</p>}
      {state.phase === "stale" && preview && <button type="button" onClick={() => client.acceptFreshInputs()}>Review updated exact inputs</button>}
      {["error", "cancelled"].includes(state.phase) && !preview && <button type="button" onClick={() => void client.refreshInputs()}>Load exact preview</button>}
      {["ready", "error", "stale"].includes(state.phase) && !state.grant && <button type="button" className="decision-classification-client__refresh" disabled={busy} onClick={() => void client.refreshInputs()}>Refresh exact preview and model list</button>}
      {state.phase === "grant_unknown" && <p className="decision-classification-client__warning" role="alert">No classification was sent. The grant creation response is unknown; do not retry this binding from this panel.</p>}
      {state.phase === "classification_unknown" && <p className="decision-classification-client__warning" role="alert">No proposal is shown. The classification outcome is unknown or failed validation; this panel will not replay the grant.</p>}
      {state.phase === "cancelled" && preview && <p className="decision-classification-client__warning" role="status">No proposal is shown. This cancelled review cannot be replayed from this panel.</p>}

      <footer className="decision-classification-client__footer">
        <p>Local review is optional and unqualified. Manual selection or dismissal is held only in this mounted panel session; closing it clears the result.</p>
        {state.grant?.status === "granted" && ["grant_ready", "revoking", "revoke_denied", "revoke_unknown"].includes(state.phase) && <p className="decision-classification-client__warning" role="note">Grant <code>{state.grant.id}</code> may remain active until used or <time dateTime={state.grant.expires_at}>{state.grant.expires_at}</time>. Closing or unmounting this panel does not revoke it. Use the explicit revoke control before dismissal if you want to end it early.</p>}
        {state.grant?.status === "granted" && state.classificationAttempted && ["classifying", "classification_unknown", "cancelled", "error"].includes(state.phase) && <p className="decision-classification-client__warning" role="note">Classification was submitted but no confirmed completion state is shown. Grant <code>{state.grant.id}</code> may have been consumed or may remain active until expiry; closing does not revoke it, and this panel will not replay the request.</p>}
      </footer>
    </section>
  );
}

function ExactDecisionDisclosure({ preview, model }: {
  preview: DecisionClassificationWakePreview;
  model: DecisionClassificationLocalModel;
}) {
  return (
    <section className="decision-classification-client__disclosure" aria-label="Exact consent disclosure">
      <h3>Review before consent</h3>
      <dl>
        <div><dt>Event/source ID</dt><dd><code>{preview.event_id}</code></dd></div>
        <div><dt>Complete source SHA-256</dt><dd><code>{preview.source_sha256}</code></dd></div>
        <div><dt>Selected model</dt><dd>{model.name}</dd></div>
        <div><dt>Model SHA-256</dt><dd><code>{model.digest}</code></dd></div>
        <div><dt>Purpose</dt><dd><code>{DECISION_CLASSIFICATION_PURPOSE}</code></dd></div>
        <div><dt>Fixed loopback destination</dt><dd><code>{preview.destination}</code></dd></div>
        <div><dt>Task profile ID</dt><dd><code>{DECISION_CLASSIFICATION_TASK_ID}</code></dd></div>
        <div><dt>Fixed task</dt><dd>{DECISION_CLASSIFICATION_TASK_MEANING}</dd></div>
        <div><dt>Choice A</dt><dd>{DECISION_CLASSIFICATION_CHOICE_LABELS.choice_a}</dd></div>
        <div><dt>Choice B</dt><dd>{DECISION_CLASSIFICATION_CHOICE_LABELS.choice_b}</dd></div>
      </dl>
    </section>
  );
}

export type DecisionClassificationClientPanelProps = {
  wakeID: string;
  fetcher?: Fetcher;
};

export function DecisionClassificationClientPanel({ wakeID, fetcher }: DecisionClassificationClientPanelProps) {
  const fetcherRef = useRef<Fetcher>(fetcher ?? globalThis.fetch.bind(globalThis));
  fetcherRef.current = fetcher ?? globalThis.fetch.bind(globalThis);
  const client = useMemo(() => new DecisionClassificationClient(wakeID, (input, init) => fetcherRef.current(input, init)), [wakeID]);
  const [state, setState] = useState(client.snapshot());

  useEffect(() => {
    setState(client.snapshot());
    const unsubscribe = client.subscribe(setState);
    void client.start();
    return () => {
      unsubscribe();
      client.dispose();
    };
  }, [client]);

  const visibleState = state.wakeID === wakeID ? state : initialState(wakeID);
  return <DecisionClassificationClientSurface state={visibleState} client={client} />;
}

export default DecisionClassificationClientPanel;
