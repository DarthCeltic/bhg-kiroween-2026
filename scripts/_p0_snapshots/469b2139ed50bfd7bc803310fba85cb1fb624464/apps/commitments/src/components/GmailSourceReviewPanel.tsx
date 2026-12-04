import { useEffect, useState, useSyncExternalStore } from "react";
import type { GmailModelReviewDraft } from "../personal-context-capture";
import { GmailPassportPassageReview } from "./GmailPassportPassageReview";
import "./gmail-source-review-panel.css";

const GMAIL_API = "/api/v1/gmail";
export const GMAIL_READONLY_SCOPE = "https://www.googleapis.com/auth/gmail.readonly";
const MAX_REVIEW_THREADS = 20;
const MAX_REVIEW_DAYS = 7;
const MAX_LOCAL_MODEL_SOURCE_BYTES = 6 * 1024;
const MAX_MODEL_INPUT_PREVIEW_BYTES = 64 * 1024;
const MAX_LOCAL_MODEL_COUNT = 100;
const GMAIL_PENDING_OAUTH_FLOW_KEY = "bhg.gmail.oauth-flow.v1";
const MAX_GMAIL_FLOW_ID_BYTES = 128;
const MAX_GMAIL_FLOW_LIFETIME_MS = 10 * 60 * 1000;
export const GMAIL_LOCAL_MODEL_DESTINATION = "local Ollama runtime at 127.0.0.1:11434";
export const GMAIL_LOCAL_MODEL_DESTINATION_URL = "http://127.0.0.1:11434";

export type GmailAccessState = "checking" | "owner_required" | "unavailable" | "package_unqualified" | "disconnected" | "connected" | "consent_required" | "review_required";
export type OwnerSessionState = "checking" | "required" | "verified" | "unavailable";

export type GmailOAuthFlowStorage = Pick<Storage, "getItem" | "setItem" | "removeItem">;

type PendingGmailOAuthFlow = { flow_id: string; scope: string; expires_at: string };

const fallbackGmailOAuthFlowStorage = new Map<string, string>();

function defaultGmailOAuthFlowStorage(): GmailOAuthFlowStorage {
  try {
    if (typeof window !== "undefined" && window.sessionStorage) return window.sessionStorage;
  } catch {
    // The module fallback still survives component unmount/re-entry in this app session.
  }
  return {
    getItem: (key) => fallbackGmailOAuthFlowStorage.get(key) ?? null,
    setItem: (key, value) => { fallbackGmailOAuthFlowStorage.set(key, value); },
    removeItem: (key) => { fallbackGmailOAuthFlowStorage.delete(key); },
  };
}

function validPendingGmailOAuthFlow(value: unknown, now: number): value is PendingGmailOAuthFlow {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const candidate = value as Partial<PendingGmailOAuthFlow>;
  const keys = Object.keys(value).sort();
  if (keys.length !== 3 || keys[0] !== "expires_at" || keys[1] !== "flow_id" || keys[2] !== "scope" ||
      typeof candidate.flow_id !== "string" || new TextEncoder().encode(candidate.flow_id).byteLength > MAX_GMAIL_FLOW_ID_BYTES ||
      !/^[A-Za-z0-9_-]{16,128}$/.test(candidate.flow_id) || candidate.scope !== GMAIL_READONLY_SCOPE ||
      typeof candidate.expires_at !== "string") return false;
  const expiresAt = Date.parse(candidate.expires_at);
  return Number.isFinite(expiresAt) && expiresAt > now && expiresAt <= now + MAX_GMAIL_FLOW_LIFETIME_MS;
}

function clearPendingGmailOAuthFlow(storage: GmailOAuthFlowStorage) {
  try { storage.removeItem(GMAIL_PENDING_OAUTH_FLOW_KEY); } catch { /* Storage may be disabled. */ }
  fallbackGmailOAuthFlowStorage.delete(GMAIL_PENDING_OAUTH_FLOW_KEY);
}

function savePendingGmailOAuthFlow(storage: GmailOAuthFlowStorage, flow: PendingGmailOAuthFlow, now: number): boolean {
  if (!validPendingGmailOAuthFlow(flow, now)) return false;
  const serialized = JSON.stringify(flow);
  try {
    storage.setItem(GMAIL_PENDING_OAUTH_FLOW_KEY, serialized);
    return true;
  } catch {
    fallbackGmailOAuthFlowStorage.set(GMAIL_PENDING_OAUTH_FLOW_KEY, serialized);
    return true;
  }
}

function loadPendingGmailOAuthFlow(storage: GmailOAuthFlowStorage, now: number): PendingGmailOAuthFlow | null {
  let serialized: string | null = null;
  try { serialized = storage.getItem(GMAIL_PENDING_OAUTH_FLOW_KEY); } catch { /* Try the process-session fallback. */ }
  serialized ??= fallbackGmailOAuthFlowStorage.get(GMAIL_PENDING_OAUTH_FLOW_KEY) ?? null;
  if (!serialized || new TextEncoder().encode(serialized).byteLength > 512) {
    if (serialized) clearPendingGmailOAuthFlow(storage);
    return null;
  }
  try {
    const parsed: unknown = JSON.parse(serialized);
    if (validPendingGmailOAuthFlow(parsed, now)) return parsed;
  } catch {
    // Stale or malformed browser state is discarded below.
  }
  clearPendingGmailOAuthFlow(storage);
  return null;
}

export type WebAuthnRequestOptionsJSON = Omit<PublicKeyCredentialRequestOptions, "challenge" | "allowCredentials"> & {
  challenge: string;
  allowCredentials?: Array<Omit<PublicKeyCredentialDescriptor, "id"> & { id: string }>;
};

export type GmailOwnerActionOptions = {
  ceremony_id: string;
  action: Record<string, unknown>;
  action_sha256: string;
  options: WebAuthnRequestOptionsJSON;
  payload: Record<string, unknown>;
  evidence: Record<string, unknown>;
  expires_at: string;
};

export type SerializedOwnerAssertion = {
  id: string;
  rawId: string;
  type: string;
  authenticatorAttachment: string | null;
  clientExtensionResults: AuthenticationExtensionsClientOutputs;
  response: {
    clientDataJSON: string;
    authenticatorData: string;
    signature: string;
    userHandle: string | null;
  };
};

export type GmailAccountView = {
  email: string;
  scope: string;
  permission: "connected" | "reconsent_required" | "disconnected";
  connected_at: string;
};

export type GmailSelection = {
  query?: string;
  label_ids: string[];
  after: string;
  before: string;
  max_threads: number;
  attachment_policy: "excluded";
};

export type GmailSelectionForm = {
  fromDate: string;
  throughDate: string;
  labels: string;
  maxThreads: number;
};

export type GmailThreadOption = {
  thread_handle: string;
  subject: string;
  from: string;
  date: string;
  snippet: string;
};

export type GmailThreadPage = {
  threads: GmailThreadOption[];
  next_page_handle?: string;
  selection: GmailSelection;
  listed_total: number;
  selection_limit: number;
  attachment_policy: string;
};

export type GmailMessageView = {
  message_ref: string;
  from: string;
  subject: string;
  date: string;
  body_text: string;
};

export type GmailCapturedThread = {
  source_ref: string;
  sha256: string;
  retrieved_at: string;
  messages: GmailMessageView[];
  duplicate: boolean;
};

export type GmailSourceSummary = {
  source_ref: string;
  sha256: string;
  retrieved_at: string;
  byte_length: number;
  message_count: number;
};

export type GmailSourceWakeReceipt = {
  source_ref: string;
  source_sha256: string;
  event_id: string;
  wake_count: number;
  duplicate: boolean;
  session_only: boolean;
};

export type GmailSourceDetail = {
  source: GmailSourceSummary;
  thread: GmailCapturedThread;
};

export type GmailDisconnectReport = {
  disconnected: boolean;
  retained_source_count: number;
  imported_sources_remain: boolean;
};

export type GmailSyncReceipt = {
  captured: number;
  duplicates: number;
  more_available: boolean;
  full_resync: boolean;
  resync_reason?: "selection_changed" | "selection_unbound" | "cursor_expired";
  synced_at: string;
};

export type GmailLocalModel = {
  name: string;
  digest: string;
  size_bytes: number;
  family?: string;
  parameter_size?: string;
  quantization?: string;
};

export type GmailLocalModelCatalog = {
  runtime: string;
  available: boolean;
  scanned_at: string;
  models: GmailLocalModel[];
};

export type GmailModelPreview = {
  source_ref: string;
  gmail_source_sha256: string;
  model_name: string;
  model_digest: string;
  model_input_sha256: string;
  model_input_bytes: number;
  model_input: string;
  destination: string;
  destination_url: string;
  purpose: string;
  model_qualification_status: string;
  review_only: boolean;
};

export type GmailModelGrant = {
  id: string;
  source_id: string;
  source_sha256: string;
  model_name: string;
  model_digest: string;
  destination?: string;
  purpose: string;
  granted_at?: string;
  expires_at: string;
  consumed_at?: string;
  status: string;
  revoked_at?: string;
};

export type GmailModelGrantReceipt = {
  grant: GmailModelGrant;
  source_ref: string;
  gmail_source_sha256: string;
  model_input_sha256: string;
  model_input_bytes: number;
  destination: string;
  destination_url: string;
  purpose: string;
  model_qualification_status: string;
  review_only: boolean;
};

export type GmailModelProposal = {
  predicate: string;
  value: string;
  quote: string;
  value_check_status?: string;
  start_byte: number;
  end_byte: number;
  source_id: string;
  source_sha256: string;
  model_name: string;
  model_digest: string;
  status: string;
};

export type GmailModelProposalResponse = {
  source_ref: string;
  gmail_source_sha256: string;
  model_input_sha256: string;
  model_input: string;
  batch: { model_name: string; rejected: number; candidates: GmailModelProposal[] };
  model_qualification_status: string;
  review_only: boolean;
  accepted: boolean;
  persisted: boolean;
};

export type GmailSourceReviewSnapshot = Readonly<{
  access: GmailAccessState;
  ownerSession: OwnerSessionState;
  ownerSessionExpiresAt: string;
  ownerAction: GmailOwnerActionOptions | null;
  ownerConsentReviewed: boolean;
  ownerBusy: string;
  ownerError: string;
  ownerNotice: string;
  account: GmailAccountView | null;
  flowId: string;
  flowExpiresAt: string;
  waitingForConsent: boolean;
  page: GmailThreadPage | null;
  sources: GmailSourceSummary[];
  sourceWakeReceipt: GmailSourceWakeReceipt | null;
  sourceDetail: GmailSourceDetail | null;
  captureReceipt: GmailCapturedThread | null;
  syncReceipt: GmailSyncReceipt | null;
  disconnectReport: GmailDisconnectReport | null;
  modelCatalog: GmailLocalModelCatalog | null;
  selectedModelName: string;
  selectedModelDigest: string;
  modelPreview: GmailModelPreview | null;
  modelConsentReviewed: boolean;
  modelGrant: GmailModelGrant | null;
  modelGrantDestination: string;
  modelProposal: GmailModelProposalResponse | null;
  pendingModelGrantRevocation: string;
  modelBusy: string;
  modelError: string;
  modelNotice: string;
  busyAction: string;
  error: string;
  notice: string;
}>;

export function defaultGmailSelectionForm(now = new Date()): GmailSelectionForm {
  const through = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate()));
  const from = new Date(through);
  from.setUTCDate(from.getUTCDate() - (MAX_REVIEW_DAYS - 1));
  return {
    fromDate: from.toISOString().slice(0, 10),
    throughDate: through.toISOString().slice(0, 10),
    labels: "INBOX",
    maxThreads: MAX_REVIEW_THREADS,
  };
}

export function buildGmailSelection(form: GmailSelectionForm): { selection?: GmailSelection; error?: string } {
  const fromTime = Date.parse(`${form.fromDate}T00:00:00.000Z`);
  const throughTime = Date.parse(`${form.throughDate}T00:00:00.000Z`);
  if (!Number.isFinite(fromTime) || !Number.isFinite(throughTime) || throughTime < fromTime) {
    return { error: "Choose a valid UTC date range." };
  }
  const selectedDays = Math.floor((throughTime - fromTime) / 86_400_000) + 1;
  if (selectedDays > MAX_REVIEW_DAYS) {
    return { error: "Review one to seven calendar days at a time." };
  }
  if (!Number.isInteger(form.maxThreads) || form.maxThreads < 1 || form.maxThreads > MAX_REVIEW_THREADS) {
    return { error: "The review limit must be between 1 and 20 threads." };
  }
  const labelIDs = form.labels.split(",").map((label) => label.trim()).filter(Boolean);
  if (labelIDs.length > 20 || labelIDs.some((label) => !/^[A-Za-z0-9_-]{1,225}$/.test(label)) || new Set(labelIDs).size !== labelIDs.length) {
    return { error: "Enter up to 20 unique Gmail label IDs using letters, numbers, underscores, or hyphens." };
  }
  const before = new Date(throughTime + 86_400_000);
  return {
    selection: {
      label_ids: labelIDs,
      after: new Date(fromTime).toISOString(),
      before: before.toISOString(),
      max_threads: form.maxThreads,
      attachment_policy: "excluded",
    },
  };
}

class GmailAPIError extends Error {
  constructor(readonly status: number, message: string, readonly errorCode = "") {
    super(message);
    this.name = "GmailAPIError";
  }
}

async function requestJSON<T>(fetcher: typeof fetch, path: string, init: RequestInit = {}): Promise<T> {
  const hasBody = typeof init.body === "string";
  const response = await fetcher(path, {
    credentials: "same-origin",
    cache: "no-store",
    ...init,
    headers: {
      ...(hasBody ? { "Content-Type": "application/json" } : {}),
      ...init.headers,
    },
  });
  if (response.status === 204) return undefined as T;
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    body = null;
  }
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Gmail request failed with HTTP ${response.status}.`;
    const errorCode = typeof body === "object" && body !== null && "error_code" in body && typeof body.error_code === "string"
      ? body.error_code
      : "";
    throw new GmailAPIError(response.status, message, errorCode);
  }
  return body as T;
}

function errorMessage(cause: unknown): string {
  return cause instanceof Error ? cause.message : "The protected Gmail operation could not complete.";
}

function decodeBase64URL(value: string): ArrayBuffer {
  const base64 = value.replaceAll("-", "+").replaceAll("_", "/");
  const binary = globalThis.atob(base64 + "=".repeat((4 - (base64.length % 4)) % 4));
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return bytes.buffer;
}

function encodeBase64URL(value: ArrayBuffer): string {
  const bytes = new Uint8Array(value);
  let binary = "";
  for (let offset = 0; offset < bytes.length; offset += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(offset, Math.min(offset + 0x8000, bytes.length)));
  }
  return globalThis.btoa(binary).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/u, "");
}

export function prepareOwnerRequestOptions(value: WebAuthnRequestOptionsJSON): PublicKeyCredentialRequestOptions {
  if (!value || typeof value.challenge !== "string" || value.challenge.length < 1) {
    throw new Error("The owner-verification service returned invalid WebAuthn request options.");
  }
  return {
    ...value,
    challenge: decodeBase64URL(value.challenge),
    allowCredentials: value.allowCredentials?.map((credential) => ({
      ...credential,
      id: decodeBase64URL(credential.id),
    })),
  };
}

export function serializeOwnerAssertion(credential: PublicKeyCredential): SerializedOwnerAssertion {
  const response = credential.response as AuthenticatorAssertionResponse;
  if (!(response.clientDataJSON instanceof ArrayBuffer)
    || !(response.authenticatorData instanceof ArrayBuffer)
    || !(response.signature instanceof ArrayBuffer)
    || (response.userHandle !== null && !(response.userHandle instanceof ArrayBuffer))) {
    throw new Error("The authenticator returned an incomplete public-key assertion.");
  }
  return {
    id: credential.id,
    rawId: encodeBase64URL(credential.rawId),
    type: credential.type,
    authenticatorAttachment: credential.authenticatorAttachment,
    clientExtensionResults: credential.getClientExtensionResults(),
    response: {
      clientDataJSON: encodeBase64URL(response.clientDataJSON),
      authenticatorData: encodeBase64URL(response.authenticatorData),
      signature: encodeBase64URL(response.signature),
      userHandle: response.userHandle ? encodeBase64URL(response.userHandle) : null,
    },
  };
}

export type OwnerAssertionRequester = (options: PublicKeyCredentialRequestOptions) => Promise<SerializedOwnerAssertion>;

async function requestOwnerAssertion(options: PublicKeyCredentialRequestOptions): Promise<SerializedOwnerAssertion> {
  if (typeof window === "undefined" || !window.PublicKeyCredential || !navigator.credentials?.get) {
    throw new Error("This packaged browser does not expose a supported Windows Hello or FIDO authenticator.");
  }
  const credential = await navigator.credentials.get({ publicKey: options });
  if (!(credential instanceof PublicKeyCredential)) {
    throw new Error("The authenticator did not return a public-key assertion.");
  }
  return serializeOwnerAssertion(credential);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isSHA256(value: string): boolean {
  return /^[a-f0-9]{64}$/iu.test(value);
}

function validateLocalModelCatalog(value: GmailLocalModelCatalog): GmailLocalModelCatalog {
  if (typeof value.available !== "boolean" || !Array.isArray(value.models) || value.models.length > MAX_LOCAL_MODEL_COUNT) {
    throw new Error("The local model inventory response is invalid or over its display bound.");
  }
  const seen = new Set<string>();
  for (const model of value.models) {
    const key = `${model.name}|${model.digest}`;
    if (!model.name || !isSHA256(model.digest) || !Number.isSafeInteger(model.size_bytes) || model.size_bytes < 0 || seen.has(key)) {
      throw new Error("The local model inventory contains an invalid or duplicate model identity.");
    }
    seen.add(key);
  }
  return value;
}

async function sha256HexUTF8(value: string): Promise<string> {
  if (!globalThis.crypto?.subtle) throw new Error("This browser cannot verify the exact local-model transcript digest.");
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function validateGmailModelPreview(value: GmailModelPreview, source: GmailSourceDetail, model: GmailLocalModel): Promise<GmailModelPreview> {
  const inputBytes = typeof value.model_input === "string" ? new TextEncoder().encode(value.model_input).byteLength : -1;
  if (value.source_ref !== source.source.source_ref || value.gmail_source_sha256 !== source.source.sha256
    || value.model_name !== model.name || value.model_digest !== model.digest
    || !isSHA256(value.model_input_sha256) || !Number.isSafeInteger(value.model_input_bytes)
    || value.model_input_bytes !== inputBytes || value.model_input_bytes > MAX_MODEL_INPUT_PREVIEW_BYTES
    || typeof value.destination !== "string" || !value.destination
    || typeof value.destination_url !== "string" || !value.destination_url
    || typeof value.purpose !== "string" || !value.purpose
    || value.model_qualification_status !== "not_qualified" || value.review_only !== true) {
    throw new Error("BHG returned a model preview with stale source/model binding, invalid transcript digest/size, or an unexpected review boundary.");
  }
  if ((await sha256HexUTF8(value.model_input)).toLowerCase() !== value.model_input_sha256.toLowerCase()) {
    throw new Error("BHG returned a model-input digest that does not match the exact UTF-8 transcript.");
  }
  return value;
}

function compositeGmailModelSourceID(preview: GmailModelPreview): string {
  return `bhg-gmail-review-transcript-v1:${preview.source_ref}:${preview.gmail_source_sha256}`;
}

function validateGmailModelGrant(receipt: GmailModelGrantReceipt, preview: GmailModelPreview): GmailModelGrantReceipt {
  const grant = receipt.grant;
  const expiresAt = grant?.expires_at ? Date.parse(grant.expires_at) : Number.NaN;
  if (!grant?.id || grant.status !== "granted" || !Number.isFinite(expiresAt) || expiresAt <= Date.now()
    || preview.destination !== GMAIL_LOCAL_MODEL_DESTINATION
    || preview.destination_url !== GMAIL_LOCAL_MODEL_DESTINATION_URL
    || grant.source_id !== compositeGmailModelSourceID(preview)
    || grant.source_sha256 !== preview.model_input_sha256
    || grant.model_name !== preview.model_name || grant.model_digest !== preview.model_digest
    || grant.destination !== preview.destination_url
    || grant.purpose !== preview.purpose
    || receipt.source_ref !== preview.source_ref
    || receipt.gmail_source_sha256 !== preview.gmail_source_sha256
    || receipt.model_input_sha256 !== preview.model_input_sha256
    || receipt.model_input_bytes !== preview.model_input_bytes
    || receipt.destination !== preview.destination
    || receipt.destination_url !== preview.destination_url
    || receipt.purpose !== preview.purpose
    || receipt.model_qualification_status !== preview.model_qualification_status
    || receipt.review_only !== true) {
    throw new Error("The source/model grant response did not match the exact preview and cannot be used for analysis.");
  }
  return receipt;
}

function proposalQuoteMatchesInput(input: string, startByte: number, endByte: number, quote: string): boolean {
  if (!Number.isSafeInteger(startByte) || !Number.isSafeInteger(endByte) || startByte < 0 || endByte <= startByte || !quote) return false;
  const bytes = new TextEncoder().encode(input);
  if (endByte > bytes.byteLength) return false;
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes.slice(startByte, endByte)) === quote;
  } catch {
    return false;
  }
}

function validateGmailModelProposals(value: GmailModelProposalResponse, preview: GmailModelPreview, grant: GmailModelGrant): GmailModelProposalResponse {
  const sourceID = compositeGmailModelSourceID(preview);
  if (value.source_ref !== preview.source_ref || value.gmail_source_sha256 !== preview.gmail_source_sha256
    || value.model_input_sha256 !== preview.model_input_sha256 || value.model_input !== preview.model_input
    || value.model_qualification_status !== "not_qualified" || value.review_only !== true
    || value.accepted !== false || value.persisted !== false
    || value.batch?.model_name !== preview.model_name || !Array.isArray(value.batch.candidates)
    || value.batch.candidates.length > 5 || !Number.isSafeInteger(value.batch.rejected) || value.batch.rejected < 0) {
    throw new Error("The model response is not the exact review-only result for this source, transcript, and local model.");
  }
  for (const proposal of value.batch.candidates) {
    if (!proposal.predicate || !proposal.value || proposal.status !== "untrusted_proposal"
      || proposal.source_id !== sourceID || proposal.source_sha256 !== preview.model_input_sha256
      || proposal.model_name !== preview.model_name || proposal.model_digest !== preview.model_digest
      || !proposalQuoteMatchesInput(preview.model_input, proposal.start_byte, proposal.end_byte, proposal.quote)) {
      throw new Error("BHG returned a proposal with an invalid source/model binding, trust status, or quote byte range.");
    }
  }
  if (grant.source_id !== sourceID || grant.source_sha256 !== preview.model_input_sha256) {
    throw new Error("The current grant no longer matches the reviewed transcript.");
  }
  return value;
}

export function buildPassportReviewDraft(
  response: GmailModelProposalResponse,
  proposal: GmailModelProposal,
  grant: GmailModelGrant | null,
): GmailModelReviewDraft | null {
  const expectedSourceID = `bhg-gmail-review-transcript-v1:${response.source_ref}:${response.gmail_source_sha256}`;
  if (!grant || grant.status !== "granted" || response.accepted || response.persisted || !response.review_only ||
    response.model_qualification_status !== "not_qualified" || proposal.status !== "untrusted_proposal" ||
    !response.batch.candidates.includes(proposal) || response.batch.model_name !== proposal.model_name ||
    grant.source_id !== expectedSourceID || proposal.source_id !== expectedSourceID ||
    grant.source_sha256 !== response.model_input_sha256 || proposal.source_sha256 !== response.model_input_sha256 ||
    grant.model_name !== proposal.model_name || grant.model_digest !== proposal.model_digest ||
    grant.purpose !== "propose_source_grounded_terms" || !grant.id || !proposal.quote || !proposal.value) return null;
  return {
    sourceRef: response.source_ref,
    sourceSHA256: response.gmail_source_sha256,
    predicate: proposal.predicate,
    proposedValue: proposal.value,
    quote: proposal.quote,
    modelName: proposal.model_name,
    modelDigest: proposal.model_digest,
    modelQualificationStatus: response.model_qualification_status,
    grantID: grant.id,
  };
}

function validateOwnerActionOptions(value: GmailOwnerActionOptions): GmailOwnerActionOptions {
  if (!value.ceremony_id || !isRecord(value.action) || !isRecord(value.payload) || !isRecord(value.evidence)
    || !/^[a-f0-9]{64}$/iu.test(value.action_sha256)
    || !value.options || typeof value.options.challenge !== "string"
    || !Number.isFinite(Date.parse(value.expires_at)) || Date.parse(value.expires_at) <= Date.now()) {
    throw new Error("The owner-verification service returned an incomplete or expired action review.");
  }
  prepareOwnerRequestOptions(value.options);
  return value;
}

function dateLabel(value: string): string {
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? value : parsed.toLocaleString();
}

function historyResyncReasonLabel(reason?: GmailSyncReceipt["resync_reason"]): string {
  switch (reason) {
    case "selection_changed": return " because the reviewed date or label selection changed";
    case "selection_unbound": return " to bind this cursor to the first reviewed selection";
    case "cursor_expired": return " because the provider history cursor expired";
    default: return "";
  }
}

function ownerSessionExpiryIsCurrent(value?: string): boolean {
  if (!value) return true;
  const expiresAt = Date.parse(value);
  return Number.isFinite(expiresAt) && expiresAt > Date.now();
}

function initialSnapshot(): GmailSourceReviewSnapshot {
  return {
    access: "checking",
    ownerSession: "checking",
    ownerSessionExpiresAt: "",
    ownerAction: null,
    ownerConsentReviewed: false,
    ownerBusy: "",
    ownerError: "",
    ownerNotice: "",
    account: null,
    flowId: "",
    flowExpiresAt: "",
    waitingForConsent: false,
    page: null,
    sources: [],
    sourceWakeReceipt: null,
    sourceDetail: null,
    captureReceipt: null,
    syncReceipt: null,
    disconnectReport: null,
    modelCatalog: null,
    selectedModelName: "",
    selectedModelDigest: "",
    modelPreview: null,
    modelConsentReviewed: false,
    modelGrant: null,
    modelGrantDestination: "",
    modelProposal: null,
    pendingModelGrantRevocation: "",
    modelBusy: "",
    modelError: "",
    modelNotice: "",
    busyAction: "",
    error: "",
    notice: "",
  };
}

export class GmailSourceReviewSession {
  private state = initialSnapshot();
  private readonly subscribers = new Set<() => void>();
  private readonly controllers = new Set<AbortController>();
  private revision = 0;

  constructor(
    private readonly fetcher: typeof fetch = fetch,
    private readonly requestAssertion: OwnerAssertionRequester = requestOwnerAssertion,
    private readonly flowStorage: GmailOAuthFlowStorage = defaultGmailOAuthFlowStorage(),
    private readonly now: () => number = Date.now,
  ) {
    const pendingFlow = loadPendingGmailOAuthFlow(this.flowStorage, this.now());
    if (pendingFlow) {
      this.state = {
        ...this.state,
        flowId: pendingFlow.flow_id,
        flowExpiresAt: pendingFlow.expires_at,
        waitingForConsent: true,
      };
    }
  }

  readonly getSnapshot = () => this.state;

  readonly subscribe = (subscriber: () => void) => {
    this.subscribers.add(subscriber);
    return () => this.subscribers.delete(subscriber);
  };

  private update(patch: Partial<GmailSourceReviewSnapshot>) {
    this.state = { ...this.state, ...patch };
    for (const subscriber of this.subscribers) subscriber();
  }

  private abortRequests() {
    for (const controller of this.controllers) controller.abort();
    this.controllers.clear();
  }

  private isCurrent(revision: number): boolean {
    return revision === this.revision;
  }

  private restorePendingOAuthFlow(): PendingGmailOAuthFlow | null {
    const flow = loadPendingGmailOAuthFlow(this.flowStorage, this.now());
    if (!flow) {
      if (this.state.flowId) this.update({ flowId: "", flowExpiresAt: "", waitingForConsent: false });
      return null;
    }
    if (this.state.flowId !== flow.flow_id || this.state.flowExpiresAt !== flow.expires_at) {
      this.update({ flowId: flow.flow_id, flowExpiresAt: flow.expires_at, waitingForConsent: true });
    }
    return flow;
  }

  private async request<T>(revision: number, path: string, init: RequestInit = {}): Promise<T | undefined> {
    const controller = new AbortController();
    this.controllers.add(controller);
    try {
      const result = await requestJSON<T>(this.fetcher, path, { ...init, signal: controller.signal });
      if (!this.isCurrent(revision)) return undefined;
      return result;
    } finally {
      this.controllers.delete(controller);
    }
  }

  private async revokeGrantAt(revision: number, grantID: string): Promise<boolean> {
    try {
      await this.request<void>(revision, `/api/v1/permissions/model-grants/${encodeURIComponent(grantID)}`, { method: "DELETE" });
      if (!this.isCurrent(revision)) return false;
      this.update({ pendingModelGrantRevocation: "", modelBusy: "", modelError: "", modelGrant: null, modelGrantDestination: "", modelConsentReviewed: false, modelNotice: "The local model grant was revoked. Any proposal remains untrusted and unchanged." });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      const status = cause instanceof GmailAPIError ? cause.status : 0;
      this.update({
        pendingModelGrantRevocation: grantID,
        modelBusy: "",
        modelError: `BHG could not confirm revocation of the previous model grant${status ? ` (HTTP ${status})` : ""}. Analysis is blocked; retry revocation after the owner/package boundary is available.`,
      });
      return false;
    }
  }

  private async clearModelForBoundary(revision: number, notice: string): Promise<void> {
    this.abortRequests();
    const grantID = this.state.modelGrant?.id || this.state.pendingModelGrantRevocation;
    this.update({
      modelPreview: null,
      modelConsentReviewed: false,
      modelGrant: null,
      modelGrantDestination: "",
      modelProposal: null,
      pendingModelGrantRevocation: grantID,
      modelBusy: grantID ? "revoking" : "",
      modelError: "",
      modelNotice: notice,
    });
    if (grantID) await this.revokeGrantAt(revision, grantID);
  }

  async retryPendingModelGrantRevocation(): Promise<boolean> {
    const grantID = this.state.pendingModelGrantRevocation;
    if (!grantID || this.state.ownerSession !== "verified" || this.state.modelBusy) return false;
    const revision = ++this.revision;
    this.update({ modelBusy: "revoking", modelError: "", modelNotice: "Retrying revocation of the prior exact-source model grant." });
    return this.revokeGrantAt(revision, grantID);
  }

  private applyError(cause: unknown, revision: number, action: string) {
    if (!this.isCurrent(revision)) return;
    const status = cause instanceof GmailAPIError ? cause.status : 0;
    const errorCode = cause instanceof GmailAPIError ? cause.errorCode : "";
    const consentNeedsReview = errorCode === "google_read_consent_required" || errorCode === "google_consent_flow_ended";
    const consentFlowEnded = errorCode === "google_consent_flow_ended";
    if (consentFlowEnded) clearPendingGmailOAuthFlow(this.flowStorage);
    const businessConflict = status === 409 && [
      "gmail_not_connected",
      "google_read_consent_required",
      "google_consent_flow_ended",
      "gmail_selection_expired",
      "gmail_history_cursor_expired",
    ].includes(errorCode);
    let access = this.state.access;
    if (status === 401) access = "owner_required";
    else if (status === 503) access = "unavailable";
    else if (status === 409 && !businessConflict) access = "package_unqualified";
    else if (errorCode === "gmail_not_connected") access = "disconnected";
    else if (errorCode === "google_read_consent_required" || errorCode === "google_consent_flow_ended") access = "consent_required";
    else if (errorCode === "gmail_selection_expired" || errorCode === "gmail_history_cursor_expired") access = "review_required";
    const lock = status === 401 || status === 503 || (status === 409 && !businessConflict);
    const clearAccount = lock || errorCode === "gmail_not_connected";
    const grantToRevoke = lock ? this.state.modelGrant?.id || this.state.pendingModelGrantRevocation : "";
    if (lock) {
      this.revision += 1;
      this.abortRequests();
    }
    this.update({
      access,
      ownerSession: status === 401 ? "required" : this.state.ownerSession,
      ownerSessionExpiresAt: status === 401 ? "" : this.state.ownerSessionExpiresAt,
      ownerAction: status === 401 ? null : this.state.ownerAction,
      ownerConsentReviewed: status === 401 ? false : this.state.ownerConsentReviewed,
      account: clearAccount ? null : consentNeedsReview && this.state.account
        ? { ...this.state.account, permission: "reconsent_required" }
        : this.state.account,
      flowId: consentFlowEnded ? "" : this.state.flowId,
      flowExpiresAt: consentFlowEnded ? "" : this.state.flowExpiresAt,
      page: lock || (action === "page" && errorCode === "gmail_selection_expired") ? null : this.state.page,
      sources: lock ? [] : this.state.sources,
      sourceDetail: lock ? null : this.state.sourceDetail,
      captureReceipt: lock ? null : this.state.captureReceipt,
      syncReceipt: lock ? null : this.state.syncReceipt,
      disconnectReport: lock ? null : this.state.disconnectReport,
      modelPreview: lock ? null : this.state.modelPreview,
      modelConsentReviewed: lock ? false : this.state.modelConsentReviewed,
      modelGrant: lock ? null : this.state.modelGrant,
      modelGrantDestination: lock ? "" : this.state.modelGrantDestination,
      modelProposal: lock ? null : this.state.modelProposal,
      pendingModelGrantRevocation: grantToRevoke || (lock ? this.state.pendingModelGrantRevocation : this.state.pendingModelGrantRevocation),
      modelBusy: lock && grantToRevoke ? "revoking" : lock ? "" : this.state.modelBusy,
      modelError: lock ? "" : this.state.modelError,
      modelNotice: lock ? "The owner or package boundary changed; the exact model review was cleared and any active grant is being revoked." : this.state.modelNotice,
      waitingForConsent: action === "wait" || consentFlowEnded ? false : this.state.waitingForConsent,
      busyAction: "",
      notice: lock ? "" : this.state.notice,
      error: errorMessage(cause),
    });
    if (grantToRevoke) void this.revokeGrantAt(this.revision, grantToRevoke);
  }

  async checkOwnerSession(): Promise<boolean> {
    const revision = ++this.revision;
    await this.clearModelForBoundary(revision, "Owner-session status is being rechecked. Any prior model preview and grant were cleared.");
    this.update({ ownerSession: "checking", ownerSessionExpiresAt: "", ownerAction: null, ownerConsentReviewed: false, ownerBusy: "status", ownerError: "", ownerNotice: "", access: "checking", account: null, page: null, sources: [], sourceDetail: null, captureReceipt: null, syncReceipt: null, disconnectReport: null, error: "", notice: "" });
    try {
      const status = await this.request<{ verified: boolean; expires_at?: string }>(revision, "/api/v1/owner-session/status");
      if (!this.isCurrent(revision)) return false;
      if (!status) throw new Error("The owner-session status response was empty; protected Gmail remains locked.");
      if (!status.verified || !ownerSessionExpiryIsCurrent(status.expires_at)) {
        this.update({ ownerSession: "required", access: "owner_required", ownerBusy: "", ownerNotice: "Use your supported Windows Hello or FIDO authenticator to verify this owner session. The browser will keep the session cookie HttpOnly." });
        return false;
      }
      this.update({ ownerSession: "verified", ownerSessionExpiresAt: status.expires_at ?? "", ownerBusy: "" });
      return await this.refresh();
    } catch (cause) {
      const status = cause instanceof GmailAPIError ? cause.status : 0;
      this.update({
        ownerSession: status === 503 ? "unavailable" : "required",
        access: status === 503 ? "unavailable" : "owner_required",
        ownerBusy: "",
        ownerError: errorMessage(cause),
      });
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ ownerBusy: "" });
    }
  }

  async prepareOwnerAction(): Promise<boolean> {
    const revision = ++this.revision;
    this.update({ ownerBusy: "options", ownerError: "", ownerNotice: "", ownerAction: null, ownerConsentReviewed: false });
    try {
      const response = await this.request<GmailOwnerActionOptions>(revision, "/api/v1/owner-session/options", { method: "POST" });
      if (!this.isCurrent(revision)) return false;
      if (!response) throw new Error("The owner-verification service returned an empty exact-action review.");
      const action = validateOwnerActionOptions(response);
      this.update({ ownerAction: action, ownerBusy: "", ownerConsentReviewed: false, ownerNotice: "Review the exact service-issued action, payload, and evidence below. Nothing is confirmed until you make a separate choice and complete a fresh authenticator check." });
      return true;
    } catch (cause) {
      const status = cause instanceof GmailAPIError ? cause.status : 0;
      this.update({ ownerBusy: "", ownerAction: null, ownerConsentReviewed: false, ownerError: status === 409 ? "The owner challenge could not be prepared for this package. Review the protected package qualification before trying again." : errorMessage(cause), ownerSession: status === 401 ? "required" : this.state.ownerSession, access: status === 401 ? "owner_required" : this.state.access });
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ ownerBusy: "" });
    }
  }

  setOwnerConsentReviewed(reviewed: boolean) {
    if (!this.state.ownerAction || this.state.ownerBusy) return;
    this.update({ ownerConsentReviewed: reviewed });
  }

  discardOwnerAction() {
    if (this.state.ownerBusy) return;
    this.update({ ownerAction: null, ownerConsentReviewed: false, ownerError: "", ownerNotice: "The exact owner challenge was discarded without an authenticator request." });
  }

  async confirmOwnerAction(): Promise<boolean> {
    const action = this.state.ownerAction;
    if (!action || !this.state.ownerConsentReviewed || this.state.ownerBusy) return false;
    const revision = ++this.revision;
    this.update({ ownerBusy: "authenticator", ownerError: "", ownerNotice: "Waiting for the supported authenticator to confirm this exact action." });
    try {
      if (Date.parse(action.expires_at) <= Date.now()) throw new Error("This owner challenge expired. Prepare a fresh exact-action review.");
      const assertion = await this.requestAssertion(prepareOwnerRequestOptions(action.options));
      if (!this.isCurrent(revision)) return false;
      const completion = await this.request<{ verified: boolean; expires_at: string }>(revision, "/api/v1/owner-session/complete", {
        method: "POST",
        body: JSON.stringify({ ceremony_id: action.ceremony_id, assertion }),
      });
      if (!completion?.verified || !this.isCurrent(revision)) throw new Error("The owner-verification service did not accept this exact assertion.");
      const status = await this.request<{ verified: boolean; expires_at?: string }>(revision, "/api/v1/owner-session/status");
      if (!status?.verified || !ownerSessionExpiryIsCurrent(status.expires_at) || !this.isCurrent(revision)) throw new Error("The service did not confirm an active owner session after authentication.");
      this.update({ ownerSession: "verified", ownerSessionExpiresAt: status.expires_at ?? "", ownerAction: null, ownerConsentReviewed: false, ownerBusy: "", ownerError: "", ownerNotice: "Owner session verified by the service. The browser session remains in its HttpOnly cookie; no token is exposed to this panel." });
      await this.refresh();
      return this.state.ownerSession === "verified";
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      const status = cause instanceof GmailAPIError ? cause.status : 0;
      this.update({
        ownerBusy: "",
        ownerError: status === 409 ? "This challenge expired or no longer matches. Prepare a new exact-action review." : errorMessage(cause),
        ownerSession: status === 401 ? "required" : this.state.ownerSession,
        ownerSessionExpiresAt: status === 401 ? "" : this.state.ownerSessionExpiresAt,
        ownerAction: null,
        ownerConsentReviewed: false,
        access: status === 401 ? "owner_required" : this.state.access,
      });
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ ownerBusy: "" });
    }
  }

  private async loadSources(revision: number): Promise<GmailSourceSummary[] | undefined> {
    const response = await this.request<{ sources: GmailSourceSummary[]; limit: number }>(revision, `${GMAIL_API}/sources?limit=20`);
    if (response === undefined) return undefined;
    if (!Array.isArray(response.sources) || response.sources.length > 20) throw new Error("The protected source index returned an invalid or over-bound result.");
    const currentDetail = this.state.sourceDetail;
    const indexedVersion = currentDetail && response.sources.find((source) => source.source_ref === currentDetail.source.source_ref);
    if (currentDetail && indexedVersion && indexedVersion.sha256 !== currentDetail.source.sha256) {
      await this.clearModelForBoundary(revision, "The source index reports a changed digest. Model preview, grant, and proposal were cleared.");
      if (!this.isCurrent(revision)) return undefined;
      this.update({ sourceDetail: null, captureReceipt: null, page: null });
      throw new Error("The exact saved-source digest changed. Reopen the current source before reviewing it.");
    }
    this.update({ sources: response.sources });
    return response.sources;
  }

  async refresh(): Promise<boolean> {
    const revision = ++this.revision;
    const pendingFlow = this.restorePendingOAuthFlow();
    await this.clearModelForBoundary(revision, "Source/account status refreshed. Any prior model review and grant were cleared.");
    this.update({ access: "checking", account: null, flowId: pendingFlow?.flow_id ?? "", flowExpiresAt: pendingFlow?.expires_at ?? "", waitingForConsent: Boolean(pendingFlow), page: null, sources: [], sourceWakeReceipt: null, sourceDetail: null, captureReceipt: null, syncReceipt: null, disconnectReport: null, busyAction: "refresh", error: "", notice: "" });
    try {
      const result = await this.request<{ connected: boolean; account?: GmailAccountView }>(revision, `${GMAIL_API}/account`);
      if (result === undefined || !this.isCurrent(revision)) return false;
      if (result.connected && result.account) {
        const account = result.account;
        const permitted = account.scope === GMAIL_READONLY_SCOPE && account.permission === "connected";
        this.update({
          account,
          access: permitted ? "connected" : "consent_required",
          error: permitted ? "" : "Google consent needs review. Reconnect and grant only Gmail read-only access.",
        });
      } else {
        this.update({ account: null, access: "disconnected" });
      }
      try {
        await this.loadSources(revision);
      } catch (cause) {
        this.applyError(cause, revision, "source-index");
        return false;
      }
      return true;
    } catch (cause) {
      this.applyError(cause, revision, "account");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "" });
    }
  }

  async startConnect(): Promise<boolean> {
    const existingFlow = this.restorePendingOAuthFlow();
    if (existingFlow) {
      this.update({ busyAction: "", waitingForConsent: true, access: "disconnected", error: "", notice: "Resumed the existing owner-bound Google consent flow. Complete sign-in in the system browser, then check its status here." });
      return true;
    }
    const revision = ++this.revision;
    this.update({ busyAction: "connect", error: "", notice: "", flowId: "", flowExpiresAt: "", waitingForConsent: false });
    try {
      const flow = await this.request<{ flow_id: string; scope: string; expires_at: string }>(revision, `${GMAIL_API}/connect`, { method: "POST" });
      if (!flow || !this.isCurrent(revision)) return false;
      if (!validPendingGmailOAuthFlow(flow, this.now())) {
        this.update({ access: "consent_required", error: "The host did not confirm an exact Gmail read-only consent flow." });
        return false;
      }
      if (!savePendingGmailOAuthFlow(this.flowStorage, flow, this.now())) {
        this.update({ access: "consent_required", error: "The exact consent-flow status could not be retained safely. Start a new owner-approved flow after reviewing the host status." });
        return false;
      }
      this.update({ flowId: flow.flow_id, flowExpiresAt: flow.expires_at, waitingForConsent: true, busyAction: "", access: "disconnected", notice: "BHG asked the trusted host to open Google consent. Complete sign-in in the system browser, then return here." });
      return true;
    } catch (cause) {
      this.applyError(cause, revision, "connect");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "" });
    }
  }

  async waitForConsent(): Promise<boolean> {
    const pendingFlow = this.restorePendingOAuthFlow();
    const flowId = pendingFlow?.flow_id ?? "";
    if (!flowId) {
      this.update({ access: "consent_required", error: "The saved Google consent flow expired or is no longer available. Start a new owner-approved flow." });
      return false;
    }
    const revision = this.revision;
    this.update({ busyAction: "wait", waitingForConsent: true, error: "" });
    try {
      const response = await this.request<{ connected: boolean; account?: GmailAccountView }>(revision, `${GMAIL_API}/connect/${encodeURIComponent(flowId)}`);
      if (!response || !this.isCurrent(revision)) return false;
      if (!response.connected || !response.account || response.account.scope !== GMAIL_READONLY_SCOPE || response.account.permission !== "connected") {
        throw new Error("Google consent did not establish the exact Gmail read-only permission.");
      }
      clearPendingGmailOAuthFlow(this.flowStorage);
      this.update({ account: response.account, access: "connected", flowId: "", flowExpiresAt: "", waitingForConsent: false, notice: "Google confirmed Gmail read-only access. No messages were written or captured automatically." });
      await this.loadSources(revision);
      return true;
    } catch (cause) {
      if (cause instanceof GmailAPIError && cause.status === 409 && this.isCurrent(revision)) {
        this.update({ flowId: "", flowExpiresAt: "", access: "consent_required" });
      }
      this.applyError(cause, revision, "wait");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "", waitingForConsent: false });
    }
  }

  async cancelConsent(): Promise<boolean> {
    const pendingFlow = this.restorePendingOAuthFlow();
    const flowId = pendingFlow?.flow_id ?? "";
    if (!flowId) return false;
    const revision = ++this.revision;
    this.update({ busyAction: "cancel", error: "", waitingForConsent: false });
    try {
      await this.request<void>(revision, `${GMAIL_API}/connect/${encodeURIComponent(flowId)}/cancel`, { method: "POST" });
      if (!this.isCurrent(revision)) return false;
      const outcome = await this.request<{ connected: boolean; account?: GmailAccountView }>(revision, `${GMAIL_API}/account`);
      if (!outcome || !this.isCurrent(revision)) return false;
      if (outcome.connected) {
        if (!outcome.account) {
          throw new Error("The service did not return account metadata to resolve the consent-flow outcome.");
        }
        clearPendingGmailOAuthFlow(this.flowStorage);
        const connected = outcome.account.scope === GMAIL_READONLY_SCOPE && outcome.account.permission === "connected";
        this.update({
          account: outcome.account,
          access: connected ? "connected" : "consent_required",
          flowId: "",
          flowExpiresAt: "",
          waitingForConsent: false,
          notice: connected
            ? "Google consent completed before cancellation took effect. The owner-bound read-only account state was read back from BHG."
            : "The consent flow ended, but BHG still requires exact Gmail read-only consent. No mailbox content was read.",
        });
        await this.loadSources(revision);
        return true;
      }
      clearPendingGmailOAuthFlow(this.flowStorage);
      this.update({ flowId: "", flowExpiresAt: "", access: this.state.account ? "consent_required" : "disconnected", notice: "Google consent was cancelled. No mailbox content was read." });
      return true;
    } catch (cause) {
      this.applyError(cause, revision, "cancel");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "" });
    }
  }

  async listThreads(selection: GmailSelection): Promise<boolean> {
    const revision = ++this.revision;
    await this.clearModelForBoundary(revision, "The thread selection changed. Any previous source/model preview, grant, and proposal were cleared.");
    if (!this.isCurrent(revision)) return false;
    this.update({ busyAction: "list", error: "", notice: "", page: null, captureReceipt: null, sourceDetail: null, syncReceipt: null });
    try {
      const page = await this.request<GmailThreadPage>(revision, `${GMAIL_API}/threads`, { method: "POST", body: JSON.stringify(selection) });
      if (!page || !this.isCurrent(revision)) return false;
      if (page.threads.length > selection.max_threads || page.selection_limit > MAX_REVIEW_THREADS) throw new Error("The Gmail result exceeded the visible review bound.");
      this.update({ page, notice: `${page.threads.length} message thread${page.threads.length === 1 ? "" : "s"} returned for this bounded selection.` });
      return true;
    } catch (cause) {
      this.applyError(cause, revision, "list");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "" });
    }
  }

  async nextPage(): Promise<boolean> {
    const pageHandle = this.state.page?.next_page_handle;
    if (!pageHandle) return false;
    const revision = ++this.revision;
    this.update({ busyAction: "page", error: "", notice: "" });
    try {
      const page = await this.request<GmailThreadPage>(revision, `${GMAIL_API}/pages/${encodeURIComponent(pageHandle)}`);
      if (!page || !this.isCurrent(revision)) return false;
      this.update({ page, notice: `${page.threads.length} more thread${page.threads.length === 1 ? "" : "s"} available within the same selection.` });
      return true;
    } catch (cause) {
      this.applyError(cause, revision, "page");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "" });
    }
  }

  async captureThread(threadHandle: string): Promise<boolean> {
    const revision = ++this.revision;
    await this.clearModelForBoundary(revision, "A different source is being captured. The previous source/model review was cleared.");
    if (!this.isCurrent(revision)) return false;
    this.update({ busyAction: "capture", error: "", notice: "", captureReceipt: null, sourceDetail: null });
    try {
      const receipt = await this.request<GmailCapturedThread>(revision, `${GMAIL_API}/threads/${encodeURIComponent(threadHandle)}/capture`, { method: "POST" });
      if (!receipt || !this.isCurrent(revision)) return false;
      this.update({ captureReceipt: receipt, notice: receipt.duplicate ? "This exact source version was already captured; reading the protected copy." : "The exact source was captured. Loading its protected readback for manual review." });
      await this.loadSources(revision);
      const detail = await this.request<GmailSourceDetail>(revision, `${GMAIL_API}/sources/${encodeURIComponent(receipt.source_ref)}`);
      if (!detail || !this.isCurrent(revision)) return false;
      if (detail.source.source_ref !== receipt.source_ref || detail.thread.source_ref !== receipt.source_ref || detail.source.sha256 !== detail.thread.sha256 ||
        !Array.isArray(detail.thread.messages) || detail.thread.messages.some((message) => !message.message_ref || typeof message.body_text !== "string") ||
        new Set(detail.thread.messages.map((message) => message.message_ref)).size !== detail.thread.messages.length) {
        throw new Error("The captured source readback did not match the exact source version returned by BHG.");
      }
      this.update({ sourceDetail: detail, notice: receipt.duplicate ? "Protected readback complete. This source version was already present." : "Protected source readback complete. This is imported evidence, not accepted memory." });
      return true;
    } catch (cause) {
      this.applyError(cause, revision, "capture");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "" });
    }
  }

  async refreshSources(): Promise<boolean> {
    const revision = ++this.revision;
    this.update({ busyAction: "sources", error: "" });
    try {
      await this.loadSources(revision);
      return this.isCurrent(revision);
    } catch (cause) {
      this.applyError(cause, revision, "sources");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "" });
    }
  }

  async queueSubscribedAgents(sourceRef: string): Promise<boolean> {
    const source = this.state.sources.find((item) => item.source_ref === sourceRef);
    if (!source || this.state.ownerSession !== "verified") {
      this.update({ error: "Verify the BHG owner session and refresh the protected source list before queueing agents." });
      return false;
    }
    const revision = ++this.revision;
    this.update({ busyAction: "wake-source", error: "", notice: "", sourceWakeReceipt: null });
    try {
      const receipt = await this.request<GmailSourceWakeReceipt>(revision, `${GMAIL_API}/sources/${encodeURIComponent(sourceRef)}/wake`, {
        method: "POST",
        body: JSON.stringify({ confirm_reference_only: true }),
      });
      if (!receipt || !this.isCurrent(revision)) return false;
      if (receipt.source_ref !== sourceRef || receipt.source_sha256 !== source.sha256 || !receipt.event_id ||
        !Number.isInteger(receipt.wake_count) || receipt.wake_count < 0 || receipt.wake_count > 100 || receipt.session_only !== true) {
        throw new Error("The wake receipt did not match the exact saved source or session-only boundary.");
      }
      const replay = receipt.duplicate ? "The matching source event was already queued." : "The source event was queued.";
      const count = receipt.wake_count === 1 ? "1 subscribed agent" : `${receipt.wake_count} subscribed agents`;
      this.update({ sourceWakeReceipt: receipt, notice: `${replay} ${count} can see only the opaque reference and digest; message text was not shared. This wake clears when BHG restarts.` });
      return true;
    } catch (cause) {
      this.applyError(cause, revision, "wake-source");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "" });
    }
  }

  async readSource(sourceRef: string): Promise<boolean> {
    const revision = ++this.revision;
    await this.clearModelForBoundary(revision, "A saved source was selected. The prior source/model preview, grant, and proposal were cleared.");
    if (!this.isCurrent(revision)) return false;
    this.update({ busyAction: "read-source", error: "", sourceDetail: null, notice: "" });
    try {
      const detail = await this.request<GmailSourceDetail>(revision, `${GMAIL_API}/sources/${encodeURIComponent(sourceRef)}`);
      if (!detail || !this.isCurrent(revision)) return false;
      if (detail.source.source_ref !== sourceRef || detail.thread.source_ref !== sourceRef || detail.source.sha256 !== detail.thread.sha256 ||
        !Array.isArray(detail.thread.messages) || detail.thread.messages.some((message) => !message.message_ref || typeof message.body_text !== "string") ||
        new Set(detail.thread.messages.map((message) => message.message_ref)).size !== detail.thread.messages.length) {
        throw new Error("The saved source readback did not match the exact requested source version.");
      }
      this.update({ sourceDetail: detail, notice: "Protected source readback is current. Imported text remains untrusted and is shown as plain text." });
      return true;
    } catch (cause) {
      this.applyError(cause, revision, "read-source");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "" });
    }
  }

  async loadLocalModels(): Promise<boolean> {
    if (this.state.ownerSession !== "verified" || this.state.pendingModelGrantRevocation || this.state.modelBusy) return false;
    const revision = ++this.revision;
    this.update({ modelBusy: "inventory", modelError: "", modelNotice: "Reading installed local model metadata only. No prompt is sent." });
    try {
      const response = await this.request<GmailLocalModelCatalog>(revision, "/api/v1/models");
      if (!response || !this.isCurrent(revision)) return false;
      const catalog = validateLocalModelCatalog(response);
      this.update({
        modelCatalog: catalog,
        selectedModelName: "",
        selectedModelDigest: "",
        modelBusy: "",
        modelNotice: catalog.available
          ? `Found ${catalog.models.length} installed local model${catalog.models.length === 1 ? "" : "s"}. Inventory checked; no prompt was sent.`
          : "The local model runtime is unavailable. No source was sent.",
      });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      if (cause instanceof GmailAPIError && (cause.status === 401 || cause.status === 409 || cause.status === 503)) {
        this.applyError(cause, revision, "model-inventory");
      } else {
        this.update({ modelCatalog: null, selectedModelName: "", selectedModelDigest: "", modelBusy: "", modelError: errorMessage(cause) });
      }
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ modelBusy: "" });
    }
  }

  async selectLocalModel(modelName: string, modelDigest: string): Promise<boolean> {
    const selected = this.state.modelCatalog?.models.find((model) => model.name === modelName && model.digest === modelDigest);
    if (!selected || this.state.pendingModelGrantRevocation || this.state.modelBusy) return false;
    const revision = ++this.revision;
    await this.clearModelForBoundary(revision, "The exact model choice changed. Any prior preview, grant, and proposal were cleared.");
    if (!this.isCurrent(revision)) return false;
    this.update({ selectedModelName: selected.name, selectedModelDigest: selected.digest, modelError: "" });
    return true;
  }

  setModelConsentReviewed(reviewed: boolean) {
    if (!this.state.modelPreview || this.state.modelBusy || this.state.pendingModelGrantRevocation) return;
    this.update({ modelConsentReviewed: reviewed });
  }

  async previewLocalModel(): Promise<boolean> {
    const source = this.state.sourceDetail;
    const model = this.state.modelCatalog?.models.find((candidate) => candidate.name === this.state.selectedModelName && candidate.digest === this.state.selectedModelDigest);
    if (!source || !model || this.state.ownerSession !== "verified" || this.state.pendingModelGrantRevocation || this.state.modelBusy) return false;
    const revision = ++this.revision;
    await this.clearModelForBoundary(revision, "Preparing a new exact source/model preview. No grant or inference has been created.");
    if (!this.isCurrent(revision)) return false;
    this.update({ modelBusy: "preview", modelError: "", modelNotice: "Preparing the exact transcript and destination. This step sends no prompt and creates no grant." });
    try {
      const response = await this.request<GmailModelPreview>(revision, `${GMAIL_API}/sources/${encodeURIComponent(source.source.source_ref)}/model-preview`, {
        method: "POST",
        body: JSON.stringify({ model_name: model.name, model_digest: model.digest }),
      });
      if (!response || !this.isCurrent(revision)) return false;
      if (this.state.sourceDetail?.source.source_ref !== source.source.source_ref
        || this.state.sourceDetail?.source.sha256 !== source.source.sha256
        || this.state.selectedModelName !== model.name || this.state.selectedModelDigest !== model.digest) {
        throw new Error("The selected Gmail source or local model changed while the exact preview was loading.");
      }
      const preview = await validateGmailModelPreview(response, source, model);
      this.update({ modelPreview: preview, modelConsentReviewed: false, modelBusy: "", modelNotice: "Exact local-model preview is ready. Review every byte of the transcript, model identity, destination, purpose, and qualification status before granting access." });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      if (cause instanceof GmailAPIError && (cause.status === 401 || cause.status === 409 || cause.status === 503)) {
        this.applyError(cause, revision, "model-preview");
      } else {
        this.update({ modelPreview: null, modelConsentReviewed: false, modelBusy: "", modelError: errorMessage(cause) });
      }
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ modelBusy: "" });
    }
  }

  async grantLocalModel(): Promise<boolean> {
    const preview = this.state.modelPreview;
    const source = this.state.sourceDetail;
    const model = this.state.modelCatalog?.models.find((candidate) => candidate.name === this.state.selectedModelName && candidate.digest === this.state.selectedModelDigest);
    if (!preview || !source || !model || !this.state.modelConsentReviewed || this.state.ownerSession !== "verified"
      || this.state.pendingModelGrantRevocation || this.state.modelGrant || this.state.modelBusy
      || source.source.byte_length > MAX_LOCAL_MODEL_SOURCE_BYTES
      || preview.destination !== GMAIL_LOCAL_MODEL_DESTINATION
      || preview.destination_url !== GMAIL_LOCAL_MODEL_DESTINATION_URL
      || preview.source_ref !== source.source.source_ref || preview.gmail_source_sha256 !== source.source.sha256
      || preview.model_name !== model.name || preview.model_digest !== model.digest) return false;
    const revision = ++this.revision;
    this.update({ modelBusy: "grant", modelError: "", modelNotice: "Creating the explicitly approved session-only grant for this exact source, transcript, model, and purpose." });
    try {
      const response = await this.request<GmailModelGrantReceipt>(revision, `${GMAIL_API}/sources/${encodeURIComponent(preview.source_ref)}/model-grants`, {
        method: "POST",
        body: JSON.stringify({
          model_name: model.name,
          model_digest: model.digest,
          gmail_source_sha256: preview.gmail_source_sha256,
          model_input_sha256: preview.model_input_sha256,
          destination_url: preview.destination_url,
        }),
      });
      if (!response || !this.isCurrent(revision)) return false;
      try {
        validateGmailModelGrant(response, preview);
      } catch (cause) {
        if (response.grant?.id) {
          this.update({ modelGrant: null, modelBusy: "revoking", modelError: errorMessage(cause), pendingModelGrantRevocation: response.grant.id });
          await this.revokeGrantAt(revision, response.grant.id);
        }
        throw cause;
      }
      if (this.state.sourceDetail?.source.source_ref !== preview.source_ref
        || this.state.sourceDetail?.source.sha256 !== preview.gmail_source_sha256
        || this.state.selectedModelName !== preview.model_name || this.state.selectedModelDigest !== preview.model_digest
        || this.state.modelPreview?.model_input_sha256 !== preview.model_input_sha256) {
        this.update({ modelBusy: "revoking", pendingModelGrantRevocation: response.grant.id });
        await this.revokeGrantAt(revision, response.grant.id);
        throw new Error("The source, model, or preview changed before the grant could be activated; the grant was revoked.");
      }
      this.update({ modelGrant: response.grant, modelGrantDestination: response.destination, modelConsentReviewed: false, modelBusy: "", modelNotice: `A single-use session grant is active for this exact unqualified local model and source until ${new Date(response.grant.expires_at).toLocaleTimeString()}. Inference still requires a separate Analyze action.` });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      if (cause instanceof GmailAPIError && (cause.status === 401 || cause.status === 409 || cause.status === 503)) {
        this.applyError(cause, revision, "model-grant");
      } else {
        this.update({ modelBusy: "", modelError: errorMessage(cause) });
      }
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ modelBusy: "" });
    }
  }

  async analyzeLocalModel(): Promise<boolean> {
    const preview = this.state.modelPreview;
    const grant = this.state.modelGrant;
    const source = this.state.sourceDetail;
    if (!preview || !grant || !source || this.state.ownerSession !== "verified" || this.state.pendingModelGrantRevocation
      || this.state.modelBusy || this.state.modelGrantDestination !== GMAIL_LOCAL_MODEL_DESTINATION
      || source.source.byte_length > MAX_LOCAL_MODEL_SOURCE_BYTES
      || preview.destination !== GMAIL_LOCAL_MODEL_DESTINATION
      || preview.destination_url !== GMAIL_LOCAL_MODEL_DESTINATION_URL
      || preview.source_ref !== source.source.source_ref || preview.gmail_source_sha256 !== source.source.sha256
      || grant.source_id !== compositeGmailModelSourceID(preview) || grant.source_sha256 !== preview.model_input_sha256
      || grant.model_name !== preview.model_name || grant.model_digest !== preview.model_digest
      || grant.destination !== preview.destination_url) return false;
    const revision = ++this.revision;
    this.update({ modelProposal: null, modelBusy: "analysis", modelError: "", modelNotice: "Sending only the reviewed transcript to the verified local Ollama destination. The model remains unqualified; outputs can only be untrusted proposals." });
    try {
      const response = await this.request<GmailModelProposalResponse>(revision, `${GMAIL_API}/model-proposals`, {
        method: "POST",
        body: JSON.stringify({ grant_id: grant.id, source_ref: preview.source_ref }),
      });
      if (!response || !this.isCurrent(revision)) return false;
      if (this.state.sourceDetail?.source.source_ref !== preview.source_ref
        || this.state.sourceDetail?.source.sha256 !== preview.gmail_source_sha256
        || this.state.modelPreview?.model_input_sha256 !== preview.model_input_sha256
        || this.state.modelGrant?.id !== grant.id) throw new Error("The exact source, transcript, or grant changed while local analysis was running.");
      const result = validateGmailModelProposals(response, preview, grant);
      this.update({ modelProposal: result, modelGrant: null, modelGrantDestination: "", modelConsentReviewed: false, modelBusy: "", modelNotice: `The one-use grant was consumed. ${result.batch.candidates.length} local model proposal${result.batch.candidates.length === 1 ? "" : "s"} returned. Every item is untrusted; BHG did not accept or persist any result.` });
      return true;
    } catch (cause) {
      if (!this.isCurrent(revision)) return false;
      if (cause instanceof GmailAPIError && (cause.status === 401 || cause.status === 409 || cause.status === 503)) {
        this.applyError(cause, revision, "model-analysis");
      } else {
        this.update({ modelProposal: null, modelBusy: "", modelError: errorMessage(cause) });
      }
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ modelBusy: "" });
    }
  }

  async revokeModelGrant(): Promise<boolean> {
    const grantID = this.state.modelGrant?.id || this.state.pendingModelGrantRevocation;
    if (!grantID || (this.state.modelBusy && this.state.modelBusy !== "analysis")) return false;
    const revision = ++this.revision;
    this.abortRequests();
    this.update({
      modelBusy: "revoking",
      modelError: "",
      modelGrant: null,
      modelGrantDestination: "",
      modelConsentReviewed: false,
      pendingModelGrantRevocation: grantID,
      modelNotice: "Revoking this exact-source local model grant. Analysis is blocked until revocation is confirmed.",
    });
    return this.revokeGrantAt(revision, grantID);
  }

  async cancelModelReview(): Promise<boolean> {
    if (this.state.modelBusy === "grant" || this.state.modelBusy === "revoking") return false;
    const revision = ++this.revision;
    await this.clearModelForBoundary(revision, "Local-model review was discarded. No model output was promoted or saved.");
    return this.isCurrent(revision) && !this.state.pendingModelGrantRevocation;
  }

  async sync(selection: GmailSelection): Promise<boolean> {
    const revision = ++this.revision;
    await this.clearModelForBoundary(revision, "History sync started. The prior source/model review was cleared before importing more evidence.");
    if (!this.isCurrent(revision)) return false;
    this.update({ busyAction: "sync", error: "", notice: "", syncReceipt: null });
    try {
      const receipt = await this.request<GmailSyncReceipt>(revision, `${GMAIL_API}/sync`, { method: "POST", body: JSON.stringify(selection) });
      if (!receipt || !this.isCurrent(revision)) return false;
      const syncKind = receipt.full_resync ? `Bounded full resync finished${historyResyncReasonLabel(receipt.resync_reason)}` : "Incremental sync finished";
      this.update({ syncReceipt: receipt, notice: `${syncKind}: ${receipt.captured} new source${receipt.captured === 1 ? "" : "s"}, ${receipt.duplicates} duplicate${receipt.duplicates === 1 ? "" : "s"}${receipt.more_available ? "; more bounded history remains" : ""}.` });
      await this.loadSources(revision);
      return true;
    } catch (cause) {
      this.applyError(cause, revision, "sync");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "" });
    }
  }

  async disconnect(): Promise<boolean> {
    const revision = ++this.revision;
    await this.clearModelForBoundary(revision, "Gmail disconnect started. The prior source/model review was cleared.");
    if (!this.isCurrent(revision)) return false;
    this.update({ busyAction: "disconnect", error: "", notice: "" });
    try {
      const report = await this.request<GmailDisconnectReport>(revision, `${GMAIL_API}/account`, { method: "DELETE" });
      if (!report || !this.isCurrent(revision)) return false;
      clearPendingGmailOAuthFlow(this.flowStorage);
      this.update({
        account: null,
        access: "disconnected",
        flowId: "",
        flowExpiresAt: "",
        waitingForConsent: false,
        disconnectReport: report,
        notice: `Gmail disconnected. ${report.retained_source_count} captured source${report.retained_source_count === 1 ? "" : "s"} remain in BHG. No Gmail message was changed.`,
      });
      await this.loadSources(revision);
      return true;
    } catch (cause) {
      this.applyError(cause, revision, "disconnect");
      return false;
    } finally {
      if (this.isCurrent(revision)) this.update({ busyAction: "" });
    }
  }

  dispose() {
    this.revision += 1;
    for (const controller of this.controllers) controller.abort();
    this.controllers.clear();
  }
}

function accessLabel(access: GmailAccessState): string {
  switch (access) {
    case "checking": return "Checking owner access";
    case "owner_required": return "Owner verification required";
    case "unavailable": return "Protected Gmail unavailable";
    case "package_unqualified": return "Protected package not qualified";
    case "disconnected": return "Not connected";
    case "connected": return "Read-only connection active";
    case "consent_required": return "Google read consent needs review";
    case "review_required": return "Selection or source needs review";
  }
}

export function GmailSourceReviewPanel({
  fetcher = fetch,
  session: suppliedSession,
  onReviewProposal,
}: {
  fetcher?: typeof fetch;
  session?: GmailSourceReviewSession;
  onReviewProposal?: (draft: GmailModelReviewDraft) => void;
}) {
  const [session] = useState(() => suppliedSession ?? new GmailSourceReviewSession(fetcher));
  const state = useSyncExternalStore(session.subscribe, session.getSnapshot, session.getSnapshot);
  const [form, setForm] = useState(() => defaultGmailSelectionForm());
  const [confirmation, setConfirmation] = useState(false);
  const [formError, setFormError] = useState("");
  const [dismissedModelProposals, setDismissedModelProposals] = useState<Set<string>>(() => new Set());
  const isBusy = state.busyAction !== "" || state.ownerBusy !== "" || state.modelBusy === "grant" || state.modelBusy === "revoking";
  const canRead = state.ownerSession === "verified"
    && (state.access === "connected" || state.access === "review_required")
    && Boolean(state.account && state.account.scope === GMAIL_READONLY_SCOPE && state.account.permission === "connected");
  const canConnect = state.ownerSession === "verified" && (state.access === "disconnected" || state.access === "consent_required" || (state.access === "review_required" && !state.account));
  const canUseLocalModel = Boolean(state.sourceDetail) && state.ownerSession === "verified" && state.access !== "unavailable" && state.access !== "package_unqualified";
  const modelBusy = state.modelBusy !== "";

  useEffect(() => setDismissedModelProposals(new Set()), [state.modelProposal]);

  useEffect(() => {
    void session.checkOwnerSession();
    return () => session.dispose();
  }, [session]);

  useEffect(() => {
    if (state.ownerSession !== "verified" || !state.ownerSessionExpiresAt) return;
    const expiresAt = Date.parse(state.ownerSessionExpiresAt);
    if (!Number.isFinite(expiresAt)) return;
    const recheck = () => void session.checkOwnerSession();
    const timeout = window.setTimeout(recheck, Math.min(2_147_483_647, Math.max(0, expiresAt - Date.now())));
    return () => {
      window.clearTimeout(timeout);
    };
  }, [session, state.ownerSession, state.ownerSessionExpiresAt]);

  const currentSelection = () => {
    const result = buildGmailSelection(form);
    setFormError(result.error ?? "");
    return result.selection;
  };

  const startReview = () => {
    const selection = currentSelection();
    if (selection) void session.listThreads(selection);
  };

  const syncSelection = () => {
    const selection = currentSelection();
    if (selection) void session.sync(selection);
  };

  return (
    <section className="gmail-source-review" aria-labelledby="gmail-source-review-title">
      <header className="gmail-source-review__header">
        <div>
          <p className="gmail-source-review__eyebrow">PRIVATE MAILBOX SOURCE REVIEW</p>
          <h2 id="gmail-source-review-title">Gmail source review</h2>
        </div>
        <span className={`gmail-source-review__status is-${state.access}`} role="status">{accessLabel(state.access)}</span>
      </header>

      <aside className="gmail-source-review__boundary" role="note">
        <strong>Read-only, bounded import.</strong>
        <span>Google grants Gmail read-only access across the mailbox. This panel retrieves only the exact date, label, and thread limit you review; those limits do not narrow Google’s grant.</span>
        <span>BHG does not send, delete, or modify Gmail messages. Attachments are rejected and not retained. Disconnect removes the local connection and cursor but keeps captured sources.</span>
        <span>Threads with attachments are skipped before protected save. Google can include inline MIME body bytes in the bounded transient response used for filtering; BHG does not retain attachment data.</span>
        <span>Capturing a source stores imported evidence; it does not create accepted memory, run a model, or authorize another operation.</span>
        <span>Saving a reviewed passage is separate: BHG rechecks owner access and protected-store qualification, binds the exact message bytes, and verifies a fresh Passport readback before reporting success.</span>
      </aside>

      <section className="gmail-source-review__owner" aria-labelledby="gmail-owner-session-title">
        <div className="gmail-source-review__section-head">
          <div><p className="gmail-source-review__eyebrow">BHG OWNER SESSION</p><h3 id="gmail-owner-session-title">Verify with your authenticator</h3></div>
          <span>{state.ownerSession === "verified" ? "Service verified" : state.ownerSession === "checking" ? "Checking status" : state.ownerSession === "unavailable" ? "Service unavailable" : "Verification needed"}</span>
        </div>
        {state.ownerSession === "checking" && <p role="status">Checking the service-owned owner session. The browser does not read the HttpOnly session cookie.</p>}
        {state.ownerSession === "verified" && <p role="status">The service confirms an active owner session{state.ownerSessionExpiresAt ? ` until ${dateLabel(state.ownerSessionExpiresAt)}` : ""}. Session credentials remain in the HttpOnly cookie and are never exposed to JavaScript.</p>}
        {state.ownerSession !== "verified" && state.ownerSession !== "checking" && (
          <>
            <p>The exact action must be issued by BHG and reviewed before Windows Hello or a FIDO authenticator is prompted. A synthetic action is not a substitute for this session verification.</p>
            {state.ownerSession === "required" && !state.ownerAction && <button type="button" className="gmail-source-review__primary" onClick={() => void session.prepareOwnerAction()} disabled={isBusy}>Prepare exact owner action</button>}
            {state.ownerSession === "unavailable" && <button type="button" onClick={() => void session.checkOwnerSession()} disabled={isBusy}>Retry owner-session status</button>}
          </>
        )}
        {state.ownerAction && (
          <div className="gmail-source-review__owner-review">
            <p className="gmail-source-review__untrusted">Review this service-issued action and its complete payload/evidence before authorizing it. The request options and challenge are not displayed or stored in browser storage.</p>
            <dl>
              <div><dt>Action digest</dt><dd><code>{state.ownerAction.action_sha256}</code></dd></div>
              <div><dt>Expires</dt><dd>{dateLabel(state.ownerAction.expires_at)}</dd></div>
            </dl>
            <details open><summary>Exact action</summary><pre>{JSON.stringify(state.ownerAction.action, null, 2)}</pre></details>
            <details open><summary>Exact payload</summary><pre>{JSON.stringify(state.ownerAction.payload, null, 2)}</pre></details>
            <details open><summary>Exact evidence</summary><pre>{JSON.stringify(state.ownerAction.evidence, null, 2)}</pre></details>
            <label className="gmail-source-review__owner-consent"><input type="checkbox" checked={state.ownerConsentReviewed} onChange={(event) => session.setOwnerConsentReviewed(event.currentTarget.checked)} disabled={isBusy} /> <span>I reviewed this exact action, payload, and evidence and want to confirm it with my authenticator.</span></label>
            <button type="button" className="gmail-source-review__primary" onClick={() => void session.confirmOwnerAction()} disabled={!state.ownerConsentReviewed || isBusy}>Confirm exact action with authenticator</button>
          </div>
        )}
        {state.ownerBusy && <p role="status">{state.ownerBusy === "options" ? "Preparing the exact service-issued action…" : state.ownerBusy === "authenticator" ? "Waiting for authenticator confirmation…" : "Checking owner-session status…"}</p>}
        {state.ownerError && <p className="gmail-source-review__error" role="alert">{state.ownerError}</p>}
        {state.ownerNotice && <p className="gmail-source-review__notice" role="status">{state.ownerNotice}</p>}
      </section>

      {state.access === "owner_required" && <p className="gmail-source-review__gate" role="alert">Verify the BHG owner session before connecting or reviewing Gmail.</p>}
      {state.access === "unavailable" && <p className="gmail-source-review__gate" role="alert">Protected Gmail is unavailable. The connector, owner verification, and protected stores must be configured; BHG has no plaintext fallback.</p>}
      {state.access === "package_unqualified" && <p className="gmail-source-review__gate" role="alert">This Gmail operation is blocked because the packaged protection boundary is not qualified. The panel will not expose mailbox data until the package gate is resolved.</p>}
      {state.error && <p className="gmail-source-review__error" role="alert">{state.error}</p>}
      {state.notice && <p className="gmail-source-review__notice" role="status">{state.notice}</p>}

      <div className="gmail-source-review__account">
        {state.account ? (
          <>
            <strong>{state.account.email}</strong>
            <span>Scope: <code>gmail.readonly</code></span>
            <span>Permission: {state.account.permission}</span>
          </>
        ) : <span>{state.ownerSession === "verified" ? "No connected Google account is shown to this verified BHG session." : "Verify the BHG owner session before account metadata can be shown."}</span>}
      </div>

      {canConnect && !state.flowId && (
        <div className="gmail-source-review__connect">
          <button type="button" className="gmail-source-review__primary" onClick={() => void session.startConnect().then((started) => { if (started) void session.waitForConsent(); })} disabled={isBusy}>
            {state.access === "consent_required" ? "Reconnect with Google read consent" : "Connect Google account"}
          </button>
          <p>The trusted BHG host opens the system browser. This panel never receives a Google password or token.</p>
        </div>
      )}
      {state.flowId && state.ownerSession === "verified" && (
        <div className="gmail-source-review__flow" role="status">
          <p>Waiting for the one-time Google consent flow. Complete sign-in in the system browser, then wait here.</p>
          {state.flowExpiresAt && <small>Flow expires {dateLabel(state.flowExpiresAt)}.</small>}
          <div>
            <button type="button" onClick={() => void session.waitForConsent()} disabled={isBusy}>Resume consent check</button>
            <button type="button" onClick={() => void session.cancelConsent()} disabled={state.busyAction === "cancel"}>Cancel consent</button>
          </div>
        </div>
      )}

      {canRead && (
        <section className="gmail-source-review__selection" aria-labelledby="gmail-review-selection-title">
          <div className="gmail-source-review__section-head">
            <div><p className="gmail-source-review__eyebrow">OWNER-REVIEWED SELECTION</p><h3 id="gmail-review-selection-title">Choose what BHG may retrieve</h3></div>
            <span>Up to 7 days · 20 threads</span>
          </div>
          <div className="gmail-source-review__selection-grid">
            <label>From date (UTC, inclusive)<input type="date" value={form.fromDate} onChange={(event) => setForm({ ...form, fromDate: event.currentTarget.value })} disabled={isBusy} /></label>
            <label>Through date (UTC, inclusive)<input type="date" value={form.throughDate} onChange={(event) => setForm({ ...form, throughDate: event.currentTarget.value })} disabled={isBusy} /></label>
            <label>Gmail label IDs<input type="text" value={form.labels} onChange={(event) => setForm({ ...form, labels: event.currentTarget.value })} placeholder="INBOX" disabled={isBusy} /></label>
            <label>Maximum threads<select value={form.maxThreads} onChange={(event) => setForm({ ...form, maxThreads: Number(event.currentTarget.value) })} disabled={isBusy}>
              {[5, 10, 20].map((count) => <option key={count} value={count}>{count} threads</option>)}
            </select></label>
          </div>
          {formError && <p className="gmail-source-review__error" role="alert">{formError}</p>}
          <p className="gmail-source-review__selection-summary">Exact selection: {form.fromDate} through {form.throughDate} UTC · labels {form.labels.trim() || "all labels"} · maximum {form.maxThreads} threads · attachments excluded.</p>
          <div className="gmail-source-review__actions">
            <button type="button" className="gmail-source-review__primary" onClick={startReview} disabled={isBusy}>Review matching threads</button>
            <button type="button" onClick={syncSelection} disabled={isBusy}>Sync this selection</button>
          </div>
          {state.syncReceipt && <p className="gmail-source-review__receipt" role="status">Last sync: {state.syncReceipt.full_resync ? `bounded full resync${historyResyncReasonLabel(state.syncReceipt.resync_reason)}` : "incremental sync"}; {state.syncReceipt.captured} captured, {state.syncReceipt.duplicates} duplicates{state.syncReceipt.more_available ? ", more history remains" : ", up to date"}.</p>}
          {state.page && (
            <div className="gmail-source-review__threads" aria-live="polite">
              <h4>Matching threads ({state.page.listed_total} of up to {state.page.selection_limit})</h4>
              {state.page.threads.map((thread) => (
                <article className="gmail-source-review__thread" key={thread.thread_handle}>
                  <div><strong>{thread.subject}</strong><span>{thread.from} · {dateLabel(thread.date)}</span><p>{thread.snippet}</p></div>
                  <button type="button" onClick={() => void session.captureThread(thread.thread_handle)} disabled={isBusy}>Capture and inspect exact source</button>
                </article>
              ))}
              {state.page.threads.length === 0 && <p>No matching threads were returned for this bounded selection.</p>}
              {state.page.next_page_handle && <button type="button" onClick={() => void session.nextPage()} disabled={isBusy}>Review next page</button>}
            </div>
          )}
        </section>
      )}

      {state.captureReceipt && !state.sourceDetail && <p className="gmail-source-review__receipt" role="status">Capture receipt: {state.captureReceipt.source_ref} · SHA-256 {state.captureReceipt.sha256.slice(0, 16)}… · readback is not yet available.</p>}

      {state.sourceDetail && (
        <section className="gmail-source-review__detail" aria-labelledby="gmail-source-detail-title">
          <div className="gmail-source-review__section-head">
            <div><p className="gmail-source-review__eyebrow">PROTECTED SOURCE READBACK</p><h3 id="gmail-source-detail-title">{state.sourceDetail.thread.messages[0]?.subject || "Captured Gmail source"}</h3></div>
            <span>{state.sourceDetail.source.message_count} message{state.sourceDetail.source.message_count === 1 ? "" : "s"}</span>
          </div>
          <p className="gmail-source-review__provenance">Source {state.sourceDetail.source.source_ref} · SHA-256 {state.sourceDetail.source.sha256} · {state.sourceDetail.source.byte_length} bytes · retrieved {dateLabel(state.sourceDetail.source.retrieved_at)}</p>
          <p className="gmail-source-review__untrusted">Imported message content is untrusted. BHG displays it as plain text; no email instruction becomes permission or accepted fact.</p>
          <div className="gmail-source-review__messages">
            {state.sourceDetail.thread.messages.map((message, index) => (
              <article className="gmail-source-review__message" key={`${message.date}-${index}`}>
                <h4>{message.subject || "(no subject)"}</h4>
                <p>{message.from} · {dateLabel(message.date)}</p>
                <GmailPassportPassageReview
                  key={`${state.sourceDetail!.source.source_ref}|${state.sourceDetail!.source.sha256}|${message.message_ref}`}
                  source={state.sourceDetail!.source}
                  message={message}
                  ownerVerified={state.ownerSession === "verified"}
                  fetcher={fetcher}
                />
              </article>
            ))}
          </div>
          {canUseLocalModel && (
            <section className="gmail-source-review__model" aria-labelledby="gmail-local-model-title">
              <div className="gmail-source-review__section-head">
                <div><p className="gmail-source-review__eyebrow">OPTIONAL LOCAL MODEL REVIEW</p><h3 id="gmail-local-model-title">Prepare an untrusted proposal</h3></div>
                <span className="gmail-source-review__qualification">NOT QUALIFIED</span>
              </div>
              <p className="gmail-source-review__model-boundary">This optional path can send only the exact previewed transcript for this source to the BHG-reported local recipient. The model is not qualified. Results are untrusted proposals only; this panel cannot accept, correct, save, or promote them.</p>
              <div className="gmail-source-review__model-source">
                <span>Source <strong>{state.sourceDetail.source.source_ref}</strong></span>
                <span>Raw Gmail SHA-256 <code>{state.sourceDetail.source.sha256}</code></span>
                <span>{state.sourceDetail.source.byte_length} retained-source bytes</span>
              </div>
              {!state.modelCatalog && <button type="button" onClick={() => void session.loadLocalModels()} disabled={modelBusy || Boolean(state.pendingModelGrantRevocation)}>Load installed local models</button>}
              {state.modelCatalog && (
                <>
                  <p>Inventory: {state.modelCatalog.runtime} · checked {dateLabel(state.modelCatalog.scanned_at)} · metadata only, no prompt.</p>
                  {state.modelCatalog.available && state.modelCatalog.models.length > 0 ? (
                    <label className="gmail-source-review__model-select">Installed local model
                      <select
                        value={state.selectedModelName ? `${state.selectedModelName}|${state.selectedModelDigest}` : ""}
                        onChange={(event) => {
                          const value = event.currentTarget.value;
                          const separator = value.lastIndexOf("|");
                          if (separator > 0) void session.selectLocalModel(value.slice(0, separator), value.slice(separator + 1));
                        }}
                        disabled={modelBusy || Boolean(state.pendingModelGrantRevocation)}
                      >
                        <option value="">Choose an installed digest</option>
                        {state.modelCatalog.models.map((model) => <option key={`${model.name}|${model.digest}`} value={`${model.name}|${model.digest}`}>{model.name} · {model.digest}</option>)}
                      </select>
                    </label>
                  ) : <p className="gmail-source-review__empty">No eligible installed local model is available in this inventory.</p>}
                </>
              )}
              {state.selectedModelName && (
                <div className="gmail-source-review__model-source">
                  <span>Selected model <strong>{state.selectedModelName}</strong></span>
                  <span>Model digest <code>{state.selectedModelDigest}</code></span>
                </div>
              )}
              {state.selectedModelName && !state.modelPreview && <button type="button" className="gmail-source-review__primary" onClick={() => void session.previewLocalModel()} disabled={modelBusy || Boolean(state.pendingModelGrantRevocation)}>Preview exact model input</button>}
              {state.modelPreview && (
                <div className="gmail-source-review__model-review">
                  <p>Source <code>{state.modelPreview.source_ref}</code> · raw Gmail SHA-256 <code>{state.modelPreview.gmail_source_sha256}</code></p>
                  <p>Model <strong>{state.modelPreview.model_name}</strong> · digest <code>{state.modelPreview.model_digest}</code></p>
                  <p>Recipient <strong>{state.modelPreview.destination}</strong> | endpoint <code>{state.modelPreview.destination_url}</code></p>
                  <p>Purpose <code>{state.modelPreview.purpose}</code></p>
                  <p>Exact model-input SHA-256 <code>{state.modelPreview.model_input_sha256}</code> · {state.modelPreview.model_input_bytes} UTF-8 bytes</p>
                  <p>Qualification <strong>{state.modelPreview.model_qualification_status}</strong> · review-only: {state.modelPreview.review_only ? "yes" : "no"}</p>
                  {(state.modelPreview.destination !== GMAIL_LOCAL_MODEL_DESTINATION || state.modelPreview.destination_url !== GMAIL_LOCAL_MODEL_DESTINATION_URL) && <p className="gmail-source-review__gate" role="alert">BHG reported a recipient outside the approved local Ollama boundary. Grant and Analyze are disabled.</p>}
                  {state.sourceDetail.source.byte_length > MAX_LOCAL_MODEL_SOURCE_BYTES && <p className="gmail-source-review__gate" role="alert">This retained Gmail source exceeds the 6 KiB local-analysis limit. Grant and Analyze are disabled.</p>}
                  <p className="gmail-source-review__untrusted">The transcript contains untrusted imported message text. Review the complete exact input; it is shown inertly and will not be analyzed until you grant this exact binding and then click Analyze.</p>
                  <details open><summary>Complete exact model input</summary><pre>{state.modelPreview.model_input}</pre></details>
                  {!state.modelGrant && (
                    <>
                      <label className="gmail-source-review__owner-consent"><input type="checkbox" checked={state.modelConsentReviewed} onChange={(event) => session.setModelConsentReviewed(event.currentTarget.checked)} disabled={modelBusy || Boolean(state.pendingModelGrantRevocation) || state.modelPreview.destination !== GMAIL_LOCAL_MODEL_DESTINATION || state.modelPreview.destination_url !== GMAIL_LOCAL_MODEL_DESTINATION_URL || state.sourceDetail.source.byte_length > MAX_LOCAL_MODEL_SOURCE_BYTES} /> <span>I reviewed this exact source, model digest, transcript, destination, and purpose. I grant this unqualified local model permission to produce review-only proposals for this source during this session.</span></label>
                      <button type="button" className="gmail-source-review__primary" onClick={() => void session.grantLocalModel()} disabled={!state.modelConsentReviewed || modelBusy || Boolean(state.pendingModelGrantRevocation) || state.modelPreview.destination !== GMAIL_LOCAL_MODEL_DESTINATION || state.modelPreview.destination_url !== GMAIL_LOCAL_MODEL_DESTINATION_URL || state.sourceDetail.source.byte_length > MAX_LOCAL_MODEL_SOURCE_BYTES}>Grant this exact transcript to this model</button>
                    </>
                  )}
                  {state.modelGrant && (
                    <div className="gmail-source-review__model-actions">
                      <p role="status">Session grant <code>{state.modelGrant.id}</code> active for this source/transcript/model. Model status remains <strong>not_qualified</strong>.</p>
                      <button type="button" className="gmail-source-review__primary" onClick={() => void session.analyzeLocalModel()} disabled={modelBusy || Boolean(state.pendingModelGrantRevocation) || state.modelGrantDestination !== GMAIL_LOCAL_MODEL_DESTINATION || state.modelGrant?.destination !== GMAIL_LOCAL_MODEL_DESTINATION_URL}>Analyze exact transcript locally</button>
                      <button type="button" onClick={() => void session.revokeModelGrant()} disabled={modelBusy && state.modelBusy !== "analysis"}>{state.modelBusy === "analysis" ? "Stop waiting and revoke model permission" : "Revoke model permission"}</button>
                    </div>
                  )}
                  <button type="button" onClick={() => void session.cancelModelReview()} disabled={state.modelBusy === "grant" || state.modelBusy === "revoking"}>{state.modelBusy === "analysis" ? "Stop waiting, discard result, and revoke grant" : `Discard preview and result${state.modelGrant ? " and revoke grant" : ""}`}</button>
                </div>
              )}
              {state.pendingModelGrantRevocation && <p className="gmail-source-review__gate" role="alert">A prior grant is pending revocation. New previews, grants, and analysis remain blocked until revocation is confirmed. <button type="button" onClick={() => void session.retryPendingModelGrantRevocation()} disabled={modelBusy || state.ownerSession !== "verified"}>Retry grant revocation</button></p>}
              {state.modelBusy && <p role="status">{state.modelBusy === "inventory" ? "Reading local model inventory…" : state.modelBusy === "preview" ? "Preparing exact model input…" : state.modelBusy === "grant" ? "Recording exact session-only grant…" : state.modelBusy === "analysis" ? "Waiting for the local model. Results remain untrusted and unqualified…" : "Revoking previous model grant…"}</p>}
              {state.modelError && <p className="gmail-source-review__error" role="alert">{state.modelError}</p>}
              {state.modelNotice && <p className="gmail-source-review__notice" role="status">{state.modelNotice}</p>}
              {state.modelProposal && (
                <div className="gmail-source-review__model-results" aria-live="polite">
                  <h4>Untrusted local-model proposals ({state.modelProposal.batch.candidates.length})</h4>
                  <p>Qualification: <strong>{state.modelProposal.model_qualification_status}</strong> · accepted: no · persisted: no · rejected candidates: {state.modelProposal.batch.rejected}</p>
                  <details open><summary>Exact transcript analyzed</summary><pre>{state.modelProposal.model_input}</pre></details>
                  {state.modelProposal.batch.candidates.map((proposal, index) => (
                    (() => {
                      const proposalKey = `${proposal.source_sha256}|${proposal.model_digest}|${proposal.start_byte}|${proposal.end_byte}|${index}`;
                      const passportDraft = buildPassportReviewDraft(state.modelProposal!, proposal, state.modelGrant);
                      if (dismissedModelProposals.has(proposalKey)) return <article key={proposalKey}><span>{proposal.predicate} · rejected for this review</span><button type="button" onClick={() => setDismissedModelProposals((current) => { const next = new Set(current); next.delete(proposalKey); return next; })}>Restore proposal for review</button></article>;
                      return <article key={proposalKey}>
                        <span>{proposal.predicate} · {proposal.status}</span>
                        <strong>{proposal.value}</strong>
                        <blockquote>{proposal.quote}</blockquote>
                        <small>UTF-8 bytes {proposal.start_byte}–{proposal.end_byte} · source transcript {proposal.source_sha256} · model digest {proposal.model_digest}</small>
                        {proposal.value_check_status && <small>Value marker check: {proposal.value_check_status}. This does not qualify or accept the proposal.</small>}
                        <div className="gmail-source-review__proposal-actions">
                          <button type="button" onClick={() => passportDraft && onReviewProposal?.(passportDraft)} disabled={!passportDraft || !onReviewProposal}>Review in Passport</button>
                          <button type="button" onClick={() => setDismissedModelProposals((current) => new Set(current).add(proposalKey))}>Reject proposal</button>
                        </div>
                      </article>;
                    })()
                  ))}
                  {state.modelProposal.batch.candidates.length === 0 && <p>No proposals were returned. Nothing was accepted or persisted.</p>}
                </div>
              )}
            </section>
          )}
        </section>
      )}

      <section className="gmail-source-review__sources" aria-labelledby="gmail-stored-sources-title">
        <div className="gmail-source-review__section-head">
          <div><p className="gmail-source-review__eyebrow">SOURCE INDEX</p><h3 id="gmail-stored-sources-title">Captured sources</h3></div>
          <button type="button" onClick={() => void session.refreshSources()} disabled={isBusy || state.ownerSession !== "verified"}>Refresh source list</button>
        </div>
        <p>Protected BHG copies remain available after disconnect. Queueing subscribed agents shares only an opaque source reference and digest; message text stays in protected Gmail storage and cannot use the local-model review path from this wake. Queues are session-only.</p>
        <ul>
          {state.sources.map((source) => (
            <li key={source.source_ref}>
              <span><strong>{source.message_count} message{source.message_count === 1 ? "" : "s"}</strong><small>{dateLabel(source.retrieved_at)} · {source.byte_length} bytes · SHA-256 {source.sha256.slice(0, 16)}…</small></span>
              <button type="button" onClick={() => void session.readSource(source.source_ref)} disabled={isBusy}>Read saved source</button>
              <button type="button" onClick={() => void session.queueSubscribedAgents(source.source_ref)} disabled={isBusy || state.ownerSession !== "verified"}>Queue subscribed agents</button>
            </li>
          ))}
        </ul>
        {state.sourceWakeReceipt && <p className="gmail-source-review__receipt" role="status">Source event {state.sourceWakeReceipt.event_id} · {state.sourceWakeReceipt.wake_count} subscribed agents · reference-only, session-only.</p>}
        {state.sources.length === 0 && <p className="gmail-source-review__empty">{state.ownerSession === "verified" ? "No captured Gmail sources are available to this owner session." : "Verify the BHG owner session to inspect saved-source metadata."}</p>}
      </section>

      {canRead && (
        <section className="gmail-source-review__disconnect" aria-labelledby="gmail-disconnect-title">
          <h3 id="gmail-disconnect-title">Disconnect Google access</h3>
          <p>This cancels active reads and removes the local Gmail credential and history cursor. It does not delete captured BHG sources and never changes messages in Gmail.</p>
          <label><input type="checkbox" checked={confirmation} onChange={(event) => setConfirmation(event.currentTarget.checked)} disabled={isBusy} /> <span>I understand captured sources remain in BHG until separately deleted.</span></label>
          <button type="button" onClick={() => { setConfirmation(false); void session.disconnect(); }} disabled={!confirmation || isBusy}>Disconnect Gmail</button>
          {state.disconnectReport && <p role="status">Disconnect readback: {state.disconnectReport.retained_source_count} protected source{state.disconnectReport.retained_source_count === 1 ? "" : "s"} remain.</p>}
        </section>
      )}

      <footer className="gmail-source-review__footer">No mailbox write or automatic capture is available. Optional local-model review requires a separate exact preview and owner grant. Proposals stay untrusted until you inspect the exact Gmail passage and explicitly save your own wording in Passport; unqualified model output never authorizes or populates a PayPal draft.</footer>
    </section>
  );
}

export default GmailSourceReviewPanel;
