import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { hasExactComparisonPath } from "./watch-correction-draft-contract";
import {
  getOwnerWebAuthnCredential,
  isSerializedOwnerWebAuthnCredential,
  isWebAuthnCancellationOrTimeoutError,
  isWebAuthnOriginCertificateError,
  type SerializedOwnerWebAuthnCredential,
} from "./ownerWebAuthn";
export { hasExactComparisonPath } from "./watch-correction-draft-contract";
import "./watch-correction-draft.css";

export type WatchCorrectionAssertion = {
  assertion_id: string;
  source_id: string;
  source_sha256: string;
  predicate: string;
  version: number;
  path: string[];
  quote_status: string;
  potentially_affected: true;
};

export type WatchCorrectionImpact = {
  baseline: { id: string; sha256: string };
  comparison: { id: string; sha256: string };
  // Exact current owner-declared path from baseline to comparison. Missing or
  // malformed paths fail closed because status="declared" alone is not a binding.
  comparison_path?: string[];
  content_status: "changed" | "unchanged";
  comparison_lineage_status: "declared" | "not_declared" | "unassessable" | "not_required";
  complete: boolean;
  blockers: string[];
  affected_assertions: WatchCorrectionAssertion[];
  lineage_verified: false;
  semantic_impact_assessed: false;
  source_text_included: false;
  provider_writes_enabled: false;
  proposal_only: true;
};

export type WatchCorrectionDraftPanelProps = {
  impact: WatchCorrectionImpact;
  sensitiveAuthorizationAvailable: boolean;
};

type CurrentChangedWatchPair = {
  watch_id: string;
  revision: number;
  baseline_version_id: string;
  baseline_source_id: string;
  baseline_sha256: string;
  comparison_version_id: string;
  comparison_source_id: string;
  comparison_sha256: string;
};

type SourceDetail = {
  source: { id: string; sha256: string };
  text: string;
};

type CorrectionDraft = {
  id: string;
  status: "pending_owner_review" | "stale" | "rejected";
  stale_reason?: string;
  created_at: string;
  session_only: true;
  proposal_only: true;
  proposed_wording: string;
  watch_pair?: CurrentChangedWatchPair;
  baseline: { id: string; sha256: string };
  comparison: { id: string; sha256: string };
  lineage_history_sha256: string;
  assertion_id: string;
  assertion_version: number;
  assertion_sha256: string;
  assertion_source_id: string;
  assertion_source_sha256: string;
  assertion_path: string[];
  comparison_path: string[];
  evidence_anchor: {
    source_id: string;
    source_sha256: string;
    start_byte: number;
    byte_length: number;
    quote_sha256: string;
  };
  source_text_included: false;
  evidence_quote_included: false;
  lineage_verified: false;
  semantic_support_assessed: false;
  accepted_assertion_changed: false;
  approvals_invalidated: false;
  send_authorized: false;
  provider_writes_enabled: false;
  review_disposition?: "rejected";
  reviewed_at?: string;
  review_action_sha256?: string;
  review_action_evidence?: {
    action_sha256: string;
    challenge_id: string;
    credential_sha256: string;
    verified_at: string;
    expires_at: string;
  };
};

type CorrectionReviewActionOptions = {
  ceremony_id: string;
  action: {
    action_id: string;
    operation: string;
    account_identity: string;
    payload_sha256: string;
    evidence_sha256: string;
    policy_id: string;
    policy_version: number;
  };
  action_sha256: string;
  options: { publicKey: WebAuthnRequestOptionsJSON };
  payload: { draft_id: string; decision: "reject"; proposed_wording_sha256: string; effect: string };
  evidence: {
    watch_pair?: CurrentChangedWatchPair;
    baseline: { id: string; sha256: string };
    comparison: { id: string; sha256: string };
    assertion_id: string;
    assertion_version: number;
    assertion_sha256: string;
    assertion_source_id: string;
    assertion_source_sha256: string;
    assertion_path: string[];
    comparison_path: string[];
    lineage_history_sha256: string;
    evidence_anchor: CorrectionDraft["evidence_anchor"];
  };
  expires_at: string;
};

type WebAuthnRequestOptionsJSON = Omit<PublicKeyCredentialRequestOptions, "challenge" | "allowCredentials"> & {
  challenge: string;
  allowCredentials?: Array<Omit<PublicKeyCredentialDescriptor, "id"> & { id: string }>;
};

type SerializedOwnerAssertion = {
  id: string;
  rawId: string;
  type: string;
  authenticatorAttachment: string | null;
  clientExtensionResults: AuthenticationExtensionsClientOutputs;
  response: Record<string, unknown>;
};

export type SelectedQuote = {
  text: string;
  startByte: number;
  byteLength: number;
  unique: boolean;
};

class CorrectionDraftRequestError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
    this.name = "CorrectionDraftRequestError";
  }
}

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  headers.set("Accept", "application/json");
  if (init?.body !== undefined && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }
  const response = await fetch(url, { ...init, headers, credentials: "same-origin" });
  const payload: unknown = await response.json().catch(() => ({}));
  if (!response.ok) {
    const detail = typeof payload === "object" && payload !== null && "error" in payload && typeof payload.error === "string"
      ? payload.error
      : `Request failed (${response.status})`;
    throw new CorrectionDraftRequestError(detail, response.status);
  }
  return payload as T;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function readSafeWatchPair(value: unknown): CurrentChangedWatchPair | null {
  if (!isRecord(value) || typeof value.watch_id !== "string" || !value.watch_id ||
    typeof value.revision !== "number" || !Number.isSafeInteger(value.revision) || value.revision < 2 ||
    typeof value.baseline_version_id !== "string" || !value.baseline_version_id ||
    typeof value.comparison_version_id !== "string" || !value.comparison_version_id ||
    typeof value.baseline_source_id !== "string" || !value.baseline_source_id ||
    typeof value.comparison_source_id !== "string" || !value.comparison_source_id ||
    typeof value.baseline_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(value.baseline_sha256) ||
    typeof value.comparison_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(value.comparison_sha256) ||
    value.baseline_sha256 === value.comparison_sha256) return null;
  return {
    watch_id: value.watch_id, revision: value.revision,
    baseline_version_id: value.baseline_version_id, baseline_source_id: value.baseline_source_id,
    baseline_sha256: value.baseline_sha256, comparison_version_id: value.comparison_version_id,
    comparison_source_id: value.comparison_source_id, comparison_sha256: value.comparison_sha256,
  };
}

function sameWatchPair(left: CurrentChangedWatchPair | undefined, right: CurrentChangedWatchPair | undefined): boolean {
  return left === undefined ? right === undefined : right !== undefined &&
    left.watch_id === right.watch_id && left.revision === right.revision &&
    left.baseline_version_id === right.baseline_version_id && left.baseline_source_id === right.baseline_source_id &&
    left.baseline_sha256 === right.baseline_sha256 && left.comparison_version_id === right.comparison_version_id &&
    left.comparison_source_id === right.comparison_source_id && left.comparison_sha256 === right.comparison_sha256;
}

// The Workbench handoff currently carries source IDs, not a Watch identity.
// Use only a unique active latest pair; no match or competing matches deny.
export function latestWatchPairForCorrection(value: unknown, impact: WatchCorrectionImpact): CurrentChangedWatchPair | null {
  if (!isRecord(value) || containsUnredactedSource(value) || value.retention !== "process_session_only" || !Array.isArray(value.watches)) return null;
  const matches: CurrentChangedWatchPair[] = [];
  for (const candidate of value.watches) {
    if (!isRecord(candidate) || candidate.state !== "active" || candidate.last_classification !== "changed" ||
      typeof candidate.current_version !== "number" || !Number.isSafeInteger(candidate.current_version) ||
      !Array.isArray(candidate.versions) || candidate.versions.length !== candidate.current_version || candidate.versions.length < 2) continue;
    const baseline = candidate.versions[candidate.versions.length - 2];
    const comparison = candidate.versions[candidate.versions.length - 1];
    if (!isRecord(baseline) || !isRecord(comparison) || typeof baseline.number !== "number" ||
      typeof comparison.number !== "number" || baseline.number + 1 !== comparison.number ||
      comparison.number !== candidate.current_version) continue;
    const pair = readSafeWatchPair({
      watch_id: candidate.id, revision: candidate.revision,
      baseline_version_id: baseline.version_id, baseline_source_id: baseline.source_id, baseline_sha256: baseline.sha256,
      comparison_version_id: comparison.version_id, comparison_source_id: comparison.source_id, comparison_sha256: comparison.sha256,
    });
    if (pair && pair.baseline_source_id === impact.baseline.id && pair.baseline_sha256 === impact.baseline.sha256 &&
      pair.comparison_source_id === impact.comparison.id && pair.comparison_sha256 === impact.comparison.sha256) matches.push(pair);
  }
  return matches.length === 1 ? matches[0] : null;
}

function isStringArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((item) => typeof item === "string");
}

function samePath(left: string[], right: string[]): boolean {
  return left.length === right.length && left.every((item, index) => item === right[index]);
}

function assertionChoiceKey(assertion: WatchCorrectionAssertion): string {
  return JSON.stringify([assertion.assertion_id, assertion.version]);
}

function containsUnredactedSource(value: unknown): boolean {
  if (Array.isArray(value)) return value.some(containsUnredactedSource);
  if (!isRecord(value)) return false;
  const forbidden = new Set(["source_text", "source_content", "comparison_text", "evidence_quote", "quote", "quote_text", "text"]);
  return Object.entries(value).some(([key, item]) => forbidden.has(key) || containsUnredactedSource(item));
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

export function readSafeCorrectionDraft(value: unknown): CorrectionDraft | null {
  if (!isRecord(value) || containsUnredactedSource(value) || !isRecord(value.baseline) || !isRecord(value.comparison) || !isRecord(value.evidence_anchor)) return null;
  const anchor = value.evidence_anchor;
  const watchPair = value.watch_pair === undefined ? undefined : readSafeWatchPair(value.watch_pair);
  if (value.watch_pair !== undefined && (!watchPair || watchPair.baseline_source_id !== value.baseline.id ||
    watchPair.baseline_sha256 !== value.baseline.sha256 || watchPair.comparison_source_id !== value.comparison.id ||
    watchPair.comparison_sha256 !== value.comparison.sha256)) return null;
  if (
    typeof value.id !== "string" || (value.status !== "pending_owner_review" && value.status !== "stale" && value.status !== "rejected") || typeof value.created_at !== "string" ||
    typeof value.proposed_wording !== "string" || typeof value.assertion_id !== "string" ||
    typeof value.assertion_version !== "number" || typeof value.assertion_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(value.assertion_sha256) ||
    typeof value.assertion_source_id !== "string" ||
    typeof value.assertion_source_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(value.assertion_source_sha256) ||
    !isStringArray(value.assertion_path) || !isStringArray(value.comparison_path) ||
    typeof value.baseline.id !== "string" || typeof value.baseline.sha256 !== "string" || !/^[a-f0-9]{64}$/.test(value.baseline.sha256) ||
    typeof value.comparison.id !== "string" || typeof value.comparison.sha256 !== "string" || !/^[a-f0-9]{64}$/.test(value.comparison.sha256) ||
    typeof value.lineage_history_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(value.lineage_history_sha256) ||
    anchor.source_id !== value.comparison.id || anchor.source_sha256 !== value.comparison.sha256 ||
    typeof anchor.start_byte !== "number" || !Number.isSafeInteger(anchor.start_byte) || anchor.start_byte < 0 ||
    typeof anchor.byte_length !== "number" || !Number.isSafeInteger(anchor.byte_length) || anchor.byte_length < 1 || anchor.byte_length > 2048 ||
    typeof anchor.quote_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(anchor.quote_sha256) ||
    value.session_only !== true || value.proposal_only !== true || value.source_text_included !== false ||
    value.evidence_quote_included !== false || value.lineage_verified !== false || value.semantic_support_assessed !== false ||
    value.accepted_assertion_changed !== false || value.approvals_invalidated !== false ||
    value.send_authorized !== false || value.provider_writes_enabled !== false ||
    (value.stale_reason !== undefined && typeof value.stale_reason !== "string")
  ) return null;

  let reviewDisposition: CorrectionDraft["review_disposition"];
  let reviewedAt: string | undefined;
  let reviewActionSHA256: string | undefined;
  let reviewActionEvidence: CorrectionDraft["review_action_evidence"];
  if (value.status === "rejected") {
    const proof = value.review_action_evidence;
    if (value.review_disposition !== "rejected" || typeof value.reviewed_at !== "string" || !Number.isFinite(Date.parse(value.reviewed_at)) ||
      typeof value.review_action_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(value.review_action_sha256) || !isRecord(proof) ||
      typeof proof.action_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(proof.action_sha256) ||
      typeof proof.challenge_id !== "string" || proof.challenge_id.length === 0 ||
      typeof proof.credential_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(proof.credential_sha256) ||
      typeof proof.verified_at !== "string" || !Number.isFinite(Date.parse(proof.verified_at)) ||
      typeof proof.expires_at !== "string" || !Number.isFinite(Date.parse(proof.expires_at)) ||
      Date.parse(proof.expires_at) <= Date.parse(proof.verified_at) || value.review_action_sha256 !== proof.action_sha256) return null;
    reviewDisposition = "rejected";
    reviewedAt = value.reviewed_at;
    reviewActionSHA256 = value.review_action_sha256;
    reviewActionEvidence = {
      action_sha256: proof.action_sha256,
      challenge_id: proof.challenge_id,
      credential_sha256: proof.credential_sha256,
      verified_at: proof.verified_at,
      expires_at: proof.expires_at,
    };
  } else if (value.review_disposition !== undefined || value.reviewed_at !== undefined || value.review_action_sha256 !== undefined || value.review_action_evidence !== undefined) {
    return null;
  }

  // Keep only the documented redacted response fields. Unknown fields, including
  // any accidental source or quote material, are never rendered by this panel.
  return {
    id: value.id,
    status: value.status,
    ...(typeof value.stale_reason === "string" ? { stale_reason: value.stale_reason } : {}),
    created_at: value.created_at,
    session_only: true,
    proposal_only: true,
    proposed_wording: value.proposed_wording,
    ...(watchPair ? { watch_pair: watchPair } : {}),
    baseline: { id: value.baseline.id, sha256: value.baseline.sha256 },
    comparison: { id: value.comparison.id, sha256: value.comparison.sha256 },
    lineage_history_sha256: value.lineage_history_sha256,
    assertion_id: value.assertion_id,
    assertion_version: value.assertion_version,
    assertion_sha256: value.assertion_sha256,
    assertion_source_id: value.assertion_source_id,
    assertion_source_sha256: value.assertion_source_sha256,
    assertion_path: [...value.assertion_path],
    comparison_path: [...value.comparison_path],
    evidence_anchor: {
      source_id: anchor.source_id,
      source_sha256: anchor.source_sha256,
      start_byte: anchor.start_byte,
      byte_length: anchor.byte_length,
      quote_sha256: anchor.quote_sha256,
    },
    source_text_included: false,
    evidence_quote_included: false,
    lineage_verified: false,
    semantic_support_assessed: false,
    accepted_assertion_changed: false,
    approvals_invalidated: false,
    send_authorized: false,
    provider_writes_enabled: false,
    ...(reviewDisposition ? { review_disposition: reviewDisposition } : {}),
    ...(reviewedAt ? { reviewed_at: reviewedAt } : {}),
    ...(reviewActionSHA256 ? { review_action_sha256: reviewActionSHA256 } : {}),
    ...(reviewActionEvidence ? { review_action_evidence: reviewActionEvidence } : {}),
  };
}

function textOffsetWithin(root: HTMLElement, target: Node, offset: number): number | null {
  if (target !== root && !root.contains(target)) return null;
  try {
    const range = document.createRange();
    range.selectNodeContents(root);
    range.setEnd(target, offset);
    return range.toString().length;
  } catch {
    return null;
  }
}

export function readableStaleReason(reason?: string): string {
  const labels: Record<string, string> = {
    watch_version_pair_changed: "A newer Watch revision or version replaced this exact source pair. Refresh Watch before reviewing the proposal.",
    watch_registry_unavailable: "The process-session Watch registry is unavailable. This version-bound proposal cannot be reviewed.",
    source_pair_changed_or_unassessable: "The selected source pair changed or can no longer be assessed.",
    lineage_changed_or_unassessable: "The owner-declared source path changed or can no longer be assessed.",
    lineage_history_changed: "The owner-declared lineage history changed after this proposal was made. Review the source path again.",
    comparison_no_longer_linked: "The comparison snapshot is no longer linked to the baseline.",
    comparison_lineage_changed: "The comparison path changed after this proposal was made.",
    affected_assertion_changed_or_unlinked: "The affected assertion or its source path changed.",
    affected_assertion_no_longer_current: "This assertion is no longer the current accepted version.",
    affected_assertion_changed: "The accepted assertion changed after this proposal was made.",
    assertion_evidence_unavailable: "The original assertion evidence is unavailable.",
    evidence_anchor_source_changed: "The comparison source backing the selected quote changed.",
    evidence_anchor_changed_or_unassessable: "The selected quote can no longer be checked.",
    evidence_anchor_changed_or_ambiguous: "The selected quote changed or is no longer unique.",
  };
  return reason ? labels[reason] ?? `The proposal is stale (${reason.replaceAll("_", " ")}).` : "The proposal is current for this session.";
}

export function selectExactQuote(sourceText: string, start: number, end: number): SelectedQuote | null {
  if (!isWellFormedUnicode(sourceText) || !Number.isInteger(start) || !Number.isInteger(end) || start < 0 || end <= start || end > sourceText.length) {
    return null;
  }
  const text = sourceText.slice(start, end);
  if (!text || !isWellFormedUnicode(text)) return null;
  const first = sourceText.indexOf(text);
  return {
    text,
    startByte: new TextEncoder().encode(sourceText.slice(0, start)).length,
    byteLength: new TextEncoder().encode(text).length,
    unique: first === start && sourceText.indexOf(text, first + 1) < 0,
  };
}

function encodeBase64URL(value: ArrayBuffer): string {
  const bytes = new Uint8Array(value);
  let binary = "";
  for (let offset = 0; offset < bytes.length; offset += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(offset, Math.min(offset + 0x8000, bytes.length)));
  }
  return window.btoa(binary).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/u, "");
}

function decodeBase64URL(value: string): ArrayBuffer {
  const base64 = value.replaceAll("-", "+").replaceAll("_", "/");
  const binary = window.atob(base64 + "=".repeat((4 - (base64.length % 4)) % 4));
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return bytes.buffer;
}

function prepareOwnerRequestOptions(value: WebAuthnRequestOptionsJSON): PublicKeyCredentialRequestOptions {
  return {
    ...value,
    challenge: decodeBase64URL(value.challenge),
    allowCredentials: value.allowCredentials?.map((credential) => ({ ...credential, id: decodeBase64URL(credential.id) })),
  };
}

function serializeOwnerAssertion(credential: PublicKeyCredential | SerializedOwnerWebAuthnCredential): SerializedOwnerAssertion {
  if (isSerializedOwnerWebAuthnCredential(credential)) return credential as SerializedOwnerAssertion;
  const response = credential.response;
  if (!(response instanceof AuthenticatorAssertionResponse)) throw new Error("The authenticator did not return a public-key assertion.");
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

async function sha256Hex(bytes: Uint8Array<ArrayBuffer>): Promise<string> {
  const digest = await globalThis.crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

export async function correctionReviewOptionsMatchDraft(value: unknown, draft: CorrectionDraft): Promise<boolean> {
  if (!isRecord(value) || !isRecord(value.action) || !isRecord(value.options) || !isRecord(value.options.publicKey) ||
    !isRecord(value.payload) || !isRecord(value.evidence)) return false;
  const action = value.action;
  const payload = value.payload;
  const evidence = value.evidence;
  const baseline = evidence.baseline;
  const comparison = evidence.comparison;
  const anchor = evidence.evidence_anchor;
  const evidenceWatchPair = evidence.watch_pair === undefined ? undefined : readSafeWatchPair(evidence.watch_pair);
  if (!isRecord(baseline) || !isRecord(comparison) || !isRecord(anchor) ||
    (evidence.watch_pair !== undefined && !evidenceWatchPair) ||
    !isStringArray(evidence.assertion_path) || !isStringArray(evidence.comparison_path) ||
    typeof value.ceremony_id !== "string" || !value.ceremony_id ||
    typeof value.action_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(value.action_sha256) ||
    typeof action.action_id !== "string" || action.action_id !== `watch-correction:${draft.id}:reject` ||
    action.operation !== "watch.correction.reject" || action.account_identity !== `assertion:${draft.assertion_id}` ||
    action.policy_id !== "bhg.watch.correction-disposition.v1" || action.policy_version !== 1 ||
    typeof action.payload_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(action.payload_sha256) ||
    typeof action.evidence_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(action.evidence_sha256) ||
    payload.draft_id !== draft.id || payload.decision !== "reject" ||
    payload.effect !== "reject proposal only; accepted assertion, history, approvals, and provider state remain unchanged" ||
    typeof payload.proposed_wording_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(payload.proposed_wording_sha256) ||
    typeof value.expires_at !== "string" || !Number.isFinite(Date.parse(value.expires_at)) || Date.parse(value.expires_at) <= Date.now()) return false;
  try {
    const wordingDigest = await sha256Hex(new TextEncoder().encode(draft.proposed_wording));
    if (payload.proposed_wording_sha256 !== wordingDigest) return false;
    const payloadBytes = new TextEncoder().encode(JSON.stringify(payload));
    const evidenceBytes = new TextEncoder().encode(JSON.stringify(evidence));
    if (await sha256Hex(payloadBytes) !== action.payload_sha256 || await sha256Hex(evidenceBytes) !== action.evidence_sha256) return false;
    const canonicalAction = {
      action_id: action.action_id,
      operation: action.operation,
      account_identity: action.account_identity,
      payload_sha256: action.payload_sha256,
      evidence_sha256: action.evidence_sha256,
      policy_id: action.policy_id,
      policy_version: action.policy_version,
    };
    if (await sha256Hex(new TextEncoder().encode(`BHG-OWNER-ACTION-V1\n${JSON.stringify(canonicalAction)}`)) !== value.action_sha256) return false;
  } catch {
    return false;
  }
  return baseline.id === draft.baseline.id && baseline.sha256 === draft.baseline.sha256 &&
    comparison.id === draft.comparison.id && comparison.sha256 === draft.comparison.sha256 &&
    sameWatchPair(evidenceWatchPair ?? undefined, draft.watch_pair) &&
    evidence.assertion_id === draft.assertion_id && evidence.assertion_version === draft.assertion_version &&
    evidence.assertion_sha256 === draft.assertion_sha256 && evidence.assertion_source_id === draft.assertion_source_id &&
    evidence.assertion_source_sha256 === draft.assertion_source_sha256 && samePath(evidence.assertion_path, draft.assertion_path) &&
    samePath(evidence.comparison_path, draft.comparison_path) && evidence.lineage_history_sha256 === draft.lineage_history_sha256 &&
    anchor.source_id === draft.evidence_anchor.source_id && anchor.source_sha256 === draft.evidence_anchor.source_sha256 &&
    anchor.start_byte === draft.evidence_anchor.start_byte && anchor.byte_length === draft.evidence_anchor.byte_length &&
    anchor.quote_sha256 === draft.evidence_anchor.quote_sha256 &&
    typeof value.options.publicKey.challenge === "string";
}

export function rejectedCorrectionResponseMatches(value: unknown, draft: CorrectionDraft, options: CorrectionReviewActionOptions): boolean {
  const response = readSafeCorrectionDraft(value);
  const proof = response?.review_action_evidence;
  return Boolean(response && response.id === draft.id && response.status === "rejected" &&
    response.review_disposition === "rejected" && response.review_action_sha256 === options.action_sha256 &&
    proof?.challenge_id === options.ceremony_id && proof.action_sha256 === options.action_sha256 &&
    !response.accepted_assertion_changed && !response.approvals_invalidated && !response.send_authorized && !response.provider_writes_enabled);
}

function correctionReviewDraftKey(draft: CorrectionDraft): string {
  return JSON.stringify([draft.id, draft.status, draft.baseline, draft.comparison, draft.assertion_id, draft.assertion_version,
    draft.assertion_sha256, draft.assertion_source_id, draft.assertion_source_sha256, draft.assertion_path, draft.comparison_path,
    draft.lineage_history_sha256, draft.evidence_anchor, draft.proposed_wording]);
}

export function eligibleCorrectionAssertions(impact: Pick<WatchCorrectionImpact, "baseline" | "comparison" | "affected_assertions">): WatchCorrectionAssertion[] {
  return impact.affected_assertions.filter((assertion) =>
    assertion.assertion_id !== "" && assertion.source_id !== "" && assertion.source_sha256 !== "" && assertion.version > 0 &&
    assertion.path.length > 0 && assertion.path[0] === impact.baseline.id &&
    (assertion.path.length === 1 || assertion.path.includes(impact.comparison.id)) &&
    assertion.potentially_affected === true,
  );
}

export function lineageUnavailableMessage(status: WatchCorrectionImpact["comparison_lineage_status"]): string {
  switch (status) {
    case "not_declared":
      return "The comparison snapshot is not linked by a complete owner-declared path. Correction proposals are unavailable.";
    case "unassessable":
      return "The comparison path could not be assessed from the available source data. Correction proposals are unavailable until the impact review is complete.";
    case "not_required":
      return "This source pair has no declared comparison path for correction review. Correction proposals are unavailable.";
    case "declared":
      return "The declared comparison path is unavailable. Refresh the Watch impact review before proceeding.";
  }
}

export function correctionDraftErrorMessage(message: string, status: number): string {
  if (status === 409) {
    return `${message} No new proposal was created. Refresh the Watch registry and impact preview, then review the exact source pair and assertion again.`;
  }
  if (status === 422) {
    return `${message} No new proposal was created. Select a unique exact quote from the comparison source and check that the assertion is still affected.`;
  }
  return `${message} No accepted evidence was changed and no external send was attempted.`;
}

export function canApplyDraftResponse(controller: AbortController, active: AbortController | null, authorized: boolean): boolean {
  return authorized && active === controller && !controller.signal.aborted;
}

export function correctionReviewKey(impact: WatchCorrectionImpact): string {
  const assertions = impact.affected_assertions.map((assertion) => [
    assertion.assertion_id,
    assertion.source_id,
    assertion.source_sha256,
    assertion.predicate,
    assertion.version,
    assertion.path,
    assertion.quote_status,
    assertion.potentially_affected,
  ]);
  return JSON.stringify([
    impact.baseline.id,
    impact.baseline.sha256,
    impact.comparison.id,
    impact.comparison.sha256,
    impact.comparison_path ?? null,
    impact.content_status,
    impact.comparison_lineage_status,
    impact.complete,
    impact.blockers,
    impact.lineage_verified,
    impact.semantic_impact_assessed,
    impact.source_text_included,
    impact.provider_writes_enabled,
    impact.proposal_only,
    assertions,
  ]);
}

export function canApplyReviewResponse(
  controller: AbortController,
  active: AbortController | null,
  authorized: boolean,
  responseReviewKey: string,
  currentReviewKey: string,
): boolean {
  return canApplyDraftResponse(controller, active, authorized) && responseReviewKey === currentReviewKey;
}

export function hasCurrentCorrectionReviewData(dataReviewKey: string, currentReviewKey: string): boolean {
  return dataReviewKey !== "" && dataReviewKey === currentReviewKey;
}

export function correctionReviewReadyForCreate(formReviewKey: string, sourceReviewKey: string, currentReviewKey: string): boolean {
  return hasCurrentCorrectionReviewData(formReviewKey, currentReviewKey) &&
    hasCurrentCorrectionReviewData(sourceReviewKey, currentReviewKey);
}

export function draftMatchesCorrectionReview(draft: CorrectionDraft | null, impact: WatchCorrectionImpact): boolean {
  if (!draft || !hasExactComparisonPath(impact) || !samePath(draft.comparison_path, impact.comparison_path!) ||
    draft.baseline.id !== impact.baseline.id || draft.baseline.sha256 !== impact.baseline.sha256 ||
    draft.comparison.id !== impact.comparison.id || draft.comparison.sha256 !== impact.comparison.sha256 ||
    draft.evidence_anchor.source_id !== impact.comparison.id || draft.evidence_anchor.source_sha256 !== impact.comparison.sha256) {
    return false;
  }
  return eligibleCorrectionAssertions(impact).some((assertion) =>
    draft.assertion_id === assertion.assertion_id && draft.assertion_version === assertion.version &&
    draft.assertion_source_id === assertion.source_id && draft.assertion_source_sha256 === assertion.source_sha256 &&
    samePath(draft.assertion_path, assertion.path),
  );
}

export async function exactCreatedCorrectionDraft(
  value: unknown,
  impact: WatchCorrectionImpact,
  assertion: WatchCorrectionAssertion,
  quote: SelectedQuote,
  proposedWording: string,
  watchPair?: CurrentChangedWatchPair,
): Promise<CorrectionDraft | null> {
  const created = readSafeCorrectionDraft(value);
  if (!created || created.status !== "pending_owner_review" || !draftMatchesCorrectionReview(created, impact) ||
    !sameWatchPair(created.watch_pair, watchPair) ||
    created.baseline.id !== impact.baseline.id || created.baseline.sha256 !== impact.baseline.sha256 ||
    created.comparison.id !== impact.comparison.id || created.comparison.sha256 !== impact.comparison.sha256 ||
    created.assertion_id !== assertion.assertion_id || created.assertion_version !== assertion.version ||
    created.assertion_source_id !== assertion.source_id || created.assertion_source_sha256 !== assertion.source_sha256 ||
    !samePath(created.assertion_path, assertion.path) || created.evidence_anchor.source_id !== impact.comparison.id ||
    created.evidence_anchor.source_sha256 !== impact.comparison.sha256 || created.evidence_anchor.start_byte !== quote.startByte ||
    created.evidence_anchor.byte_length !== quote.byteLength || created.proposed_wording !== proposedWording.trim() ||
    !quote.unique || quote.text.length === 0) return null;
  try {
    const selectedQuoteSHA256 = await sha256Hex(new TextEncoder().encode(quote.text));
    return created.evidence_anchor.quote_sha256 === selectedQuoteSHA256 ? created : null;
  } catch {
    return null;
  }
}

export function WatchSelectedCorrectionCitation({ source, quote }: {
  source: WatchCorrectionImpact["comparison"];
  quote: SelectedQuote;
}) {
  return <div className={`watch-correction__quote${quote.unique ? " is-unique" : " is-ambiguous"}`} role="status">
    <span>{quote.unique ? "Unique exact quote selected" : "This quote repeats in the comparison source"}</span>
    <blockquote>{quote.text}</blockquote>
    <small>Selected citation: source {source.id} / SHA-256 {source.sha256} / UTF-8 byte offset {quote.startByte} / {quote.byteLength} bytes {quote.byteLength > 2048 ? "/ exceeds the 2,048-byte limit" : ""}</small>
  </div>;
}

function CorrectionDraftSummary({ draft }: { draft: CorrectionDraft }) {
  return <article className="watch-correction__draft" key={draft.id}>
    <div className="watch-correction__draft-title">
      <strong>{draft.status === "stale" ? "Needs refreshed review" : draft.status === "rejected" ? "Rejected by owner" : "Pending owner review"}</strong>
      <code>{draft.id}</code>
    </div>
    <p>{draft.proposed_wording}</p>
    <small>Source pair: {draft.baseline.id} / SHA-256 {draft.baseline.sha256} → {draft.comparison.id} / SHA-256 {draft.comparison.sha256}</small>
    <small>Assertion {draft.assertion_id} v{draft.assertion_version} / source {draft.assertion_source_id} / SHA-256 {draft.assertion_source_sha256}</small>
    {draft.watch_pair && <small>Recorded Watch {draft.watch_pair.watch_id} / revision {draft.watch_pair.revision} / baseline version {draft.watch_pair.baseline_version_id} / comparison version {draft.watch_pair.comparison_version_id}</small>}
    <small>Assertion record SHA-256 {draft.assertion_sha256}</small>
    <small>Owner-declared path: {draft.assertion_path.join(" > ")}</small>
    <small>Lineage history SHA-256 {draft.lineage_history_sha256}</small>
    <small>Quote anchor: {draft.evidence_anchor.source_id} / SHA-256 {draft.evidence_anchor.source_sha256} / byte {draft.evidence_anchor.start_byte}, {draft.evidence_anchor.byte_length} bytes / quote SHA-256 {draft.evidence_anchor.quote_sha256}. Quote content is not returned.</small>
    <small>Created {new Date(draft.created_at).toLocaleString()}</small>
    {draft.status === "stale" && <p className="watch-correction__alert" role="status">{readableStaleReason(draft.stale_reason)}</p>}
    {draft.status === "rejected" && <p className="watch-correction__success" role="status">
      Rejected at {draft.reviewed_at ? new Date(draft.reviewed_at).toLocaleString() : "an unknown time"}. This is a session-only disposition; no accepted assertion, evidence history, approval, or provider state changed.
    </p>}
    <p className="watch-correction__draft-boundary">Owner review required / proposal only / session only / no accepted assertion change / no approval invalidation / no send.</p>
  </article>;
}

export function WatchCorrectionDraftCard({ draft, sensitiveAuthorizationAvailable = false, onReviewed }: {
  draft: CorrectionDraft;
  sensitiveAuthorizationAvailable?: boolean;
  onReviewed?: () => void | Promise<void>;
}) {
  const draftKey = correctionReviewDraftKey(draft);
  const draftIdentity = useRef({ key: draftKey, authorized: sensitiveAuthorizationAvailable, epoch: 0 });
  if (draftIdentity.current.key !== draftKey || draftIdentity.current.authorized !== sensitiveAuthorizationAvailable) {
    draftIdentity.current = { key: draftKey, authorized: sensitiveAuthorizationAvailable, epoch: draftIdentity.current.epoch + 1 };
  }
  const challengeKey = JSON.stringify([draftKey, draftIdentity.current.epoch]);
  const currentDraftRef = useRef(draft);
  currentDraftRef.current = draft;
  const currentDraftKeyRef = useRef(challengeKey);
  currentDraftKeyRef.current = challengeKey;
  const authorizationRef = useRef(sensitiveAuthorizationAvailable);
  authorizationRef.current = sensitiveAuthorizationAvailable;
  const [reviewStateKey, setReviewStateKey] = useState(challengeKey);
  const [actionOptions, setActionOptions] = useState<CorrectionReviewActionOptions | null>(null);
  const [exactActionReviewed, setExactActionReviewed] = useState(false);
  const [reviewBusy, setReviewBusy] = useState(false);
  const [reviewError, setReviewError] = useState("");
  const [reviewNotice, setReviewNotice] = useState("");
  const canReview = sensitiveAuthorizationAvailable && draft.status === "pending_owner_review";
  const reviewStateCurrent = reviewStateKey === challengeKey;
  const visibleOptions = reviewStateCurrent ? actionOptions : null;
  const visibleReviewed = reviewStateCurrent && exactActionReviewed;
  const visibleBusy = reviewStateCurrent && reviewBusy;

  useEffect(() => {
    setReviewStateKey(challengeKey);
    setActionOptions(null);
    setExactActionReviewed(false);
    setReviewBusy(false);
    setReviewError("");
    setReviewNotice("");
  }, [challengeKey]);

  async function prepareExactRejection() {
    if (!canReview || !reviewStateCurrent || reviewBusy || currentDraftKeyRef.current !== challengeKey) return;
    const requestDraftKey = challengeKey;
    setReviewBusy(true);
    setReviewError("");
    setReviewNotice("");
    setActionOptions(null);
    setExactActionReviewed(false);
    try {
      const value = await requestJSON<unknown>(`/api/v1/watch/correction-drafts/${encodeURIComponent(draft.id)}/review/options`, {
        method: "POST",
        body: JSON.stringify({ decision: "reject", confirm_exact_action: true }),
      });
      if (currentDraftKeyRef.current !== requestDraftKey || !authorizationRef.current) return;
      if (!(await correctionReviewOptionsMatchDraft(value, currentDraftRef.current))) {
        throw new Error("BHG returned an incomplete or differently bound correction rejection challenge. No action was confirmed.");
      }
      setActionOptions(value as CorrectionReviewActionOptions);
    } catch (cause) {
      if (currentDraftKeyRef.current === requestDraftKey && authorizationRef.current) {
        setReviewError(cause instanceof Error ? cause.message : "The exact correction review challenge could not be prepared.");
      }
    } finally {
      if (currentDraftKeyRef.current === requestDraftKey) setReviewBusy(false);
    }
  }

  async function cancelExactRejection(options: CorrectionReviewActionOptions) {
    try {
      await requestJSON<unknown>(`/api/v1/watch/correction-drafts/${encodeURIComponent(draft.id)}/review/cancel`, {
        method: "POST",
        body: JSON.stringify({ decision: "reject", ceremony_id: options.ceremony_id }),
      });
    } catch {
      // The service expires an abandoned challenge automatically.
    }
  }

  async function rejectProposal() {
    const options = visibleOptions;
    const requestDraftKey = challengeKey;
    if (!canReview || !reviewStateCurrent || !options || !visibleReviewed || reviewBusy ||
      currentDraftKeyRef.current !== requestDraftKey) return;
    if (!(await correctionReviewOptionsMatchDraft(options, draft))) {
      setActionOptions(null);
      setExactActionReviewed(false);
      setReviewError("This exact correction challenge no longer matches the proposal. Refresh the proposal and prepare a new challenge.");
      return;
    }
    if (!window.PublicKeyCredential || !navigator.credentials?.get) {
      setReviewError("This packaged browser does not expose a supported Windows Hello or FIDO authenticator. No disposition was recorded.");
      return;
    }
    setReviewBusy(true);
    setReviewError("");
    setReviewNotice("");
    try {
      const credential = await getOwnerWebAuthnCredential(navigator.credentials, prepareOwnerRequestOptions(options.options.publicKey));
      if (currentDraftKeyRef.current !== requestDraftKey || !authorizationRef.current) {
        await cancelExactRejection(options);
        return;
      }
      const assertion = serializeOwnerAssertion(credential);
      const response = await requestJSON<unknown>(`/api/v1/watch/correction-drafts/${encodeURIComponent(draft.id)}/review/complete`, {
        method: "POST",
        body: JSON.stringify({ decision: "reject", ceremony_id: options.ceremony_id, assertion }),
      });
      if (currentDraftKeyRef.current !== requestDraftKey || !authorizationRef.current) return;
      if (!rejectedCorrectionResponseMatches(response, draft, options)) {
        throw new Error("BHG did not return the exact rejected proposal and action receipt. Refresh the protected proposal list before continuing.");
      }
      setActionOptions(null);
      setExactActionReviewed(false);
      setReviewNotice("The proposal was rejected for this BHG process session. The accepted assertion, source history, approvals, and provider state were not changed.");
      await onReviewed?.();
    } catch (cause) {
      if (currentDraftKeyRef.current === requestDraftKey && authorizationRef.current) {
        await cancelExactRejection(options);
        setReviewError(correctionRejectionFailureMessage(cause));
      }
      setActionOptions(null);
      setExactActionReviewed(false);
    } finally {
      if (currentDraftKeyRef.current === requestDraftKey) setReviewBusy(false);
    }
  }

  return <>
    <CorrectionDraftSummary draft={draft} />
    {canReview && <aside className="watch-correction__review">
      <p className="watch-correction__alert" role="note">
        Acceptance is unavailable until the evidence service can atomically retain exact owner proof with the new assertion and selective approval invalidation. Rejection only records this proposal's session disposition.
      </p>
      {!visibleOptions && <button type="button" onClick={() => void prepareExactRejection()} disabled={!reviewStateCurrent || visibleBusy}>
        {visibleBusy ? "Preparing fresh challenge…" : "Review exact rejection"}
      </button>}
      {visibleOptions && <div className="watch-correction__exact-action" aria-live="polite">
        <strong>Exact action from the service</strong>
        <code>{visibleOptions.action.action_id}</code>
        <small>Action SHA-256 {visibleOptions.action_sha256} / expires {new Date(visibleOptions.expires_at).toLocaleString()}</small>
        <label>
          <input type="checkbox" checked={visibleReviewed} onChange={(event) => {
            if (currentDraftKeyRef.current === challengeKey) setExactActionReviewed(event.target.checked);
          }} disabled={visibleBusy} />
          I reviewed this exact rejection for proposal {draft.id}. It does not change the accepted assertion or history.
        </label>
        <div className="watch-correction__review-buttons">
          <button type="button" onClick={() => void rejectProposal()} disabled={!visibleReviewed || visibleBusy}>
            {visibleBusy ? "Waiting for authenticator…" : "Reject with Windows Hello or FIDO"}
          </button>
          <button type="button" className="watch-correction__secondary" onClick={() => {
            if (currentDraftKeyRef.current !== challengeKey || !authorizationRef.current) return;
            void cancelExactRejection(visibleOptions);
            setActionOptions(null);
            setExactActionReviewed(false);
          }} disabled={visibleBusy}>
            Cancel
          </button>
        </div>
      </div>}
      {reviewStateCurrent && reviewError && <p className="watch-correction__alert" role="alert">{reviewError}</p>}
      {reviewStateCurrent && reviewNotice && <p className="watch-correction__success" role="status">{reviewNotice}</p>}
    </aside>}
  </>;
}

export function correctionRejectionFailureMessage(cause: unknown): string {
  if (isWebAuthnOriginCertificateError(cause)) {
    return "Windows refused WebAuthn because the BHG origin has a TLS certificate error. No authenticator assertion was sent and no correction disposition was recorded. Repair the local BHG origin/certificate, then prepare a fresh exact rejection action.";
  }
  if (isWebAuthnCancellationOrTimeoutError(cause)) {
    return "Authenticator confirmation was canceled or timed out. No correction disposition was recorded; prepare a fresh exact action when ready.";
  }
  return cause instanceof Error ? cause.message : "The correction rejection could not be verified.";
}

export default function WatchCorrectionDraftPanel({ impact, sensitiveAuthorizationAvailable }: WatchCorrectionDraftPanelProps) {
  const reviewKey = correctionReviewKey(impact);
  const currentReviewKeyRef = useRef(reviewKey);
  currentReviewKeyRef.current = reviewKey;
  const reviewGenerationRef = useRef({ key: reviewKey, generation: 0 });
  if (reviewGenerationRef.current.key !== reviewKey) {
    reviewGenerationRef.current = { key: reviewKey, generation: reviewGenerationRef.current.generation + 1 };
  }
  const currentImpactRef = useRef(impact);
  currentImpactRef.current = impact;
  const [sourceText, setSourceText] = useState<string | null>(null);
  const [sourceDataReviewKey, setSourceDataReviewKey] = useState("");
  const [sourceBusy, setSourceBusy] = useState(false);
  const [sourceError, setSourceError] = useState("");
  const [sourceRetryNonce, setSourceRetryNonce] = useState(0);
  const [drafts, setDrafts] = useState<CorrectionDraft[]>([]);
  const [draftsReviewKey, setDraftsReviewKey] = useState("");
  const [draftsBusy, setDraftsBusy] = useState(false);
  const [draftsError, setDraftsError] = useState("");
  const [selectedAssertionKey, setSelectedAssertionKey] = useState("");
  const [selectedQuote, setSelectedQuote] = useState<SelectedQuote | null>(null);
  const [proposedWording, setProposedWording] = useState("");
  const [formReviewKey, setFormReviewKey] = useState(reviewKey);
  const [createBusy, setCreateBusy] = useState(false);
  const createInFlightRef = useRef(false);
  const [createRequestReviewKey, setCreateRequestReviewKey] = useState("");
  const [createError, setCreateError] = useState("");
  const [notice, setNotice] = useState("");
  const sourceRef = useRef<HTMLPreElement>(null);
  const sourceRequestRef = useRef<AbortController | null>(null);
  const draftsRequestRef = useRef<AbortController | null>(null);
  const authorizationAvailableRef = useRef(sensitiveAuthorizationAvailable);
  authorizationAvailableRef.current = sensitiveAuthorizationAvailable;
  const formIsCurrent = hasCurrentCorrectionReviewData(formReviewKey, reviewKey);
  const sourceDataIsCurrent = hasCurrentCorrectionReviewData(sourceDataReviewKey, reviewKey);
  const reviewReadyForCreate = correctionReviewReadyForCreate(formReviewKey, sourceDataReviewKey, reviewKey);
  const draftsAreCurrent = hasCurrentCorrectionReviewData(draftsReviewKey, reviewKey);
  const sourceTextForReview = sourceDataIsCurrent ? sourceText : null;
  const selectedQuoteForReview = formIsCurrent ? selectedQuote : null;
  const proposedWordingForReview = formIsCurrent ? proposedWording : "";

  const lineageIsUsable = impact.comparison_lineage_status === "declared";
  const pairIsUsable = impact.content_status === "changed" && impact.baseline.id !== "" && impact.comparison.id !== "";
  const eligibleAssertions = eligibleCorrectionAssertions(impact);
  const impactSignalsSafe = impact.lineage_verified === false && impact.semantic_impact_assessed === false &&
    impact.source_text_included === false && impact.provider_writes_enabled === false && impact.proposal_only === true;
  const comparisonPathIsUsable = hasExactComparisonPath(impact);
  const impactIsUsable = impactSignalsSafe && impact.complete && lineageIsUsable && comparisonPathIsUsable && pairIsUsable && eligibleAssertions.length > 0;
  const selectedAssertion = useMemo(
    () => formIsCurrent ? eligibleAssertions.find((assertion) => assertionChoiceKey(assertion) === selectedAssertionKey) ?? null : null,
    [eligibleAssertions, formIsCurrent, selectedAssertionKey],
  );
  const wordingBytes = new TextEncoder().encode(proposedWordingForReview).length;
  const wordingRunes = [...proposedWordingForReview].length;
  const wordingWellFormed = isWellFormedUnicode(proposedWordingForReview);
  const canCreate = sensitiveAuthorizationAvailable && impactIsUsable && reviewReadyForCreate && selectedAssertion !== null &&
    sourceTextForReview !== null && selectedQuoteForReview !== null && selectedQuoteForReview.unique && selectedQuoteForReview.byteLength > 0 &&
    selectedQuoteForReview.byteLength <= 2048 && isWellFormedUnicode(selectedQuoteForReview.text) && proposedWordingForReview.trim().length > 0 &&
    wordingWellFormed && wordingBytes <= 4096 && wordingRunes <= 1000 && !createBusy;

  const refreshDrafts = useCallback(async () => {
    const requestReviewKey = reviewKey;
    if (currentReviewKeyRef.current !== requestReviewKey) return;
    if (!sensitiveAuthorizationAvailable || !impactIsUsable) {
      draftsRequestRef.current?.abort();
      draftsRequestRef.current = null;
      setDraftsReviewKey("");
      setDrafts([]);
      setDraftsError("");
      setDraftsBusy(false);
      return;
    }
    draftsRequestRef.current?.abort();
    const controller = new AbortController();
    draftsRequestRef.current = controller;
    setDraftsReviewKey(requestReviewKey);
    setDrafts([]);
    setDraftsBusy(true);
    setDraftsError("");
    try {
      const payload = await requestJSON<unknown>("/api/v1/watch/correction-drafts", { signal: controller.signal });
      if (!canApplyReviewResponse(controller, draftsRequestRef.current, authorizationAvailableRef.current, requestReviewKey, currentReviewKeyRef.current)) return;
      if (!Array.isArray(payload)) throw new Error("BHG returned an invalid correction-draft list.");
      const next = payload.map(readSafeCorrectionDraft);
      if (next.some((draft) => draft === null)) throw new Error("BHG returned a correction draft with invalid or unredacted fields. This panel hid the response.");
      setDrafts((next as CorrectionDraft[]).filter((draft) => draftMatchesCorrectionReview(draft, currentImpactRef.current)));
    } catch (cause) {
      if (canApplyReviewResponse(controller, draftsRequestRef.current, authorizationAvailableRef.current, requestReviewKey, currentReviewKeyRef.current)) {
        setDraftsError(cause instanceof Error ? cause.message : "Could not refresh session correction drafts.");
      }
    } finally {
      if (draftsRequestRef.current === controller) {
        draftsRequestRef.current = null;
        setDraftsBusy(false);
      }
    }
  }, [reviewKey, sensitiveAuthorizationAvailable, impactIsUsable]);

  useEffect(() => {
    void refreshDrafts();
  }, [refreshDrafts]);

  useEffect(() => () => draftsRequestRef.current?.abort(), []);

  useEffect(() => {
    setFormReviewKey(reviewKey);
    setSelectedAssertionKey("");
    setSelectedQuote(null);
    setProposedWording("");
    setCreateError("");
    setNotice("");
    setSourceText(null);
    setSourceDataReviewKey("");
    setSourceError("");
    sourceRequestRef.current?.abort();
    sourceRequestRef.current = null;

    if (!sensitiveAuthorizationAvailable || !impactIsUsable) {
      setSourceBusy(false);
      return;
    }

    const controller = new AbortController();
    sourceRequestRef.current = controller;
    setSourceBusy(true);
    void requestJSON<SourceDetail>(`/api/v1/sources/${encodeURIComponent(impact.comparison.id)}`, { signal: controller.signal })
      .then((detail) => {
        if (!canApplyReviewResponse(controller, sourceRequestRef.current, authorizationAvailableRef.current, reviewKey, currentReviewKeyRef.current)) return;
        if (detail.source.id !== impact.comparison.id || detail.source.sha256 !== impact.comparison.sha256 || typeof detail.text !== "string") {
          throw new Error("The comparison source no longer matches the impact preview. Refresh Watch before preparing a proposal.");
        }
        setSourceText(detail.text);
        setSourceDataReviewKey(reviewKey);
      })
      .catch(() => {
        if (!canApplyReviewResponse(controller, sourceRequestRef.current, authorizationAvailableRef.current, reviewKey, currentReviewKeyRef.current)) return;
        setSourceError("The exact comparison source could not be read or did not match this impact. Retry the exact source read or refresh Watch; no proposal was created.");
      })
      .finally(() => {
        if (sourceRequestRef.current === controller) {
          sourceRequestRef.current = null;
          setSourceBusy(false);
        }
      });

    return () => {
      controller.abort();
      if (sourceRequestRef.current === controller) sourceRequestRef.current = null;
    };
  }, [reviewKey, impactIsUsable, sensitiveAuthorizationAvailable, sourceRetryNonce]);

  function handleSourceSelection() {
    const root = sourceRef.current;
    const selection = window.getSelection();
    if (!formIsCurrent || !sourceDataIsCurrent || !root || sourceTextForReview === null || root.textContent !== sourceTextForReview || !selection || selection.rangeCount !== 1 || selection.isCollapsed) {
      setSelectedQuote(null);
      return;
    }
    const range = selection.getRangeAt(0);
    const start = textOffsetWithin(root, range.startContainer, range.startOffset);
    const end = textOffsetWithin(root, range.endContainer, range.endOffset);
    if (start === null || end === null || end <= start || end > sourceTextForReview.length) {
      setSelectedQuote(null);
      return;
    }
    const quote = selectExactQuote(sourceTextForReview, start, end);
    if (!quote || quote.text !== selection.toString()) {
      setSelectedQuote(null);
      return;
    }
    setSelectedQuote(quote);
    setCreateError("");
    setNotice("");
  }

  function selectAssertion(assertionKey: string) {
    setSelectedAssertionKey(assertionKey);
    setSelectedQuote(null);
    setProposedWording("");
    setCreateError("");
    setNotice("");
  }

  async function createDraft() {
    const requestReviewKey = reviewKey;
    const requestGeneration = reviewGenerationRef.current.generation;
    const requestIsCurrent = () => currentReviewKeyRef.current === requestReviewKey &&
      reviewGenerationRef.current.generation === requestGeneration && authorizationAvailableRef.current;
    const requestImpact = impact;
    const requestAssertion = selectedAssertion ? { ...selectedAssertion, path: [...selectedAssertion.path] } : null;
    const requestQuote = selectedQuoteForReview ? { ...selectedQuoteForReview } : null;
    const requestWording = proposedWordingForReview;
    if (createInFlightRef.current || !canCreate || !requestAssertion || !requestQuote || !requestIsCurrent()) return;
    createInFlightRef.current = true;
    setSelectedQuote(null);
    setProposedWording("");
    setCreateBusy(true);
    setCreateRequestReviewKey(requestReviewKey);
    setCreateError("");
    setNotice("");
    const path = `/api/v1/sources/${encodeURIComponent(requestImpact.baseline.id)}/compare/${encodeURIComponent(requestImpact.comparison.id)}/assertions/${encodeURIComponent(requestAssertion.assertion_id)}/correction-drafts`;
    try {
      const registry = await requestJSON<unknown>("/api/v1/watch/session-sources");
      if (!requestIsCurrent()) return;
      const watchPair = latestWatchPairForCorrection(registry, requestImpact);
      if (!watchPair) {
        throw new Error("No unique active latest Watch version pair matches this exact source review. Refresh Watch and select the latest changed pair before preparing a proposal.");
      }
      const payload = await requestJSON<unknown>(path, {
        method: "POST",
        body: JSON.stringify({
          watch_pair: watchPair,
          baseline_sha256: requestImpact.baseline.sha256,
          comparison_sha256: requestImpact.comparison.sha256,
          assertion_version: requestAssertion.version,
          assertion_source_id: requestAssertion.source_id,
          assertion_source_sha256: requestAssertion.source_sha256,
          assertion_path: requestAssertion.path,
          evidence_start_byte: requestQuote.startByte,
          evidence_quote: requestQuote.text,
          proposed_wording: requestWording,
        }),
      });
      if (!requestIsCurrent()) return;
      const created = await exactCreatedCorrectionDraft(payload, requestImpact, requestAssertion, requestQuote, requestWording, watchPair);
      if (!requestIsCurrent()) return;
      if (!created) {
        throw new Error("BHG returned an invalid, unredacted, or differently bound correction-draft response. This panel hid the response; refresh the session list to reconcile it.");
      }
      setNotice(`Proposal ${created.id} was created for this BHG session. The accepted assertion and approvals were not changed, and nothing was sent.`);
      setSelectedQuote(null);
      setProposedWording("");
      await refreshDrafts();
    } catch (cause) {
      if (!requestIsCurrent()) return;
      const message = cause instanceof Error ? cause.message : "The correction draft could not be prepared.";
      const status = cause instanceof CorrectionDraftRequestError ? cause.status : 0;
      setCreateError(status === 0
        ? `${correctionDraftErrorMessage(message, status)} The proposal result may be uncertain; refresh session proposal status before preparing another.`
        : correctionDraftErrorMessage(message, status));
    } finally {
      createInFlightRef.current = false;
      setCreateBusy(false);
      setCreateRequestReviewKey("");
    }
  }

  const eligibleDrafts = sensitiveAuthorizationAvailable && draftsAreCurrent && impactIsUsable
    ? drafts.filter((draft) => draftMatchesCorrectionReview(draft, impact))
    : [];
  const visibleSourceError = formIsCurrent ? sourceError : "";
  const visibleDraftsError = draftsAreCurrent ? draftsError : "";
  const visibleCreateError = formIsCurrent ? createError : "";
  const visibleNotice = formIsCurrent ? notice : "";

  return (
    <section className="watch-correction" aria-label="Watch correction proposal drafts">
      <div className="watch-correction__heading">
        <div>
          <span className="watch-correction__eyebrow">WATCH / OWNER REVIEW</span>
          <h3>Prepare a correction proposal</h3>
        </div>
        <span className="watch-correction__session">SESSION ONLY</span>
      </div>

      <p className="watch-correction__intro">
        This creates an owner-written proposal tied to the exact changed source pair and affected assertion. It does not assess whether the new wording is supported.
      </p>

      <div className="watch-correction__boundary" role="note">
        No accepted assertion or approval changes. No provider operation or external message is sent. Drafts exist only until this BHG process stops.
      </div>

      {!sensitiveAuthorizationAvailable && (
        <p className="watch-correction__alert" role="status">Session owner authorization is unavailable. The protected draft list and create action are disabled.</p>
      )}

      {(!impactIsUsable || !sensitiveAuthorizationAvailable) && (
        <p className="watch-correction__muted" role="status">
          {!sensitiveAuthorizationAvailable
            ? "Complete the configured owner-verification flow before reviewing or creating correction proposals."
            : !pairIsUsable
              ? "Select and compare a changed source pair to prepare a proposal."
              : !impactSignalsSafe
                ? "The impact response did not confirm the required proposal-only and no-provider-write boundaries. Refresh the Watch impact review before proceeding."
                : !impact.complete
                  ? `The impact review is incomplete. ${impact.blockers.join("; ") || "Refresh the bounded impact review before proceeding."}`
                  : !lineageIsUsable
                    ? lineageUnavailableMessage(impact.comparison_lineage_status)
                  : !comparisonPathIsUsable
                    ? "The exact owner-declared path for this source pair is unavailable or invalid. Refresh the Watch impact review before preparing a proposal."
                  : "No affected assertion is available for this changed source pair."}
        </p>
      )}

      {impactIsUsable && sensitiveAuthorizationAvailable && (
        <div className="watch-correction__scope">
          <div><span>Baseline</span><code>{impact.baseline.id}</code><small>SHA-256 {impact.baseline.sha256}</small></div>
          <div><span>Comparison</span><code>{impact.comparison.id}</code><small>SHA-256 {impact.comparison.sha256}</small></div>
        </div>
      )}

      {impactIsUsable && sensitiveAuthorizationAvailable && <div className="watch-correction__builder">
        <label className="watch-correction__field">
          <span>Affected assertion</span>
          <select value={formIsCurrent ? selectedAssertionKey : ""} onChange={(event) => selectAssertion(event.target.value)}>
            <option value="">Choose a current impact reference</option>
            {eligibleAssertions.map((assertion) => (
              <option key={assertionChoiceKey(assertion)} value={assertionChoiceKey(assertion)}>
                {assertion.predicate} / {assertion.assertion_id.slice(0, 14)} / v{assertion.version}
              </option>
            ))}
          </select>
        </label>

        {selectedAssertion && <div className="watch-correction__assertion" aria-live="polite">
          <strong>{selectedAssertion.predicate}</strong>
          <span>Assertion {selectedAssertion.assertion_id} / version {selectedAssertion.version}</span>
          <span>Assertion source {selectedAssertion.source_id} / SHA-256 {selectedAssertion.source_sha256}</span>
          <span>Owner-declared path: {selectedAssertion.path.join(" > ")}</span>
        </div>}

        <div className="watch-correction__source-heading">
          <div><strong>Comparison source</strong><span>Select one unique exact quote to bind the proposal.</span></div>
          {(!sourceDataIsCurrent || sourceBusy) && !visibleSourceError && <span role="status">Loading current source…</span>}
        </div>
        {visibleSourceError && <p className="watch-correction__alert" role="alert">{visibleSourceError}</p>}
        {visibleSourceError && !sourceBusy && <button type="button" onClick={() => setSourceRetryNonce((value) => value + 1)}>
          Retry exact source read
        </button>}
        {sourceTextForReview !== null && !sourceBusy && <pre
          className="watch-correction__source"
          aria-label="Comparison source text; select an exact quote"
          ref={sourceRef}
          tabIndex={0}
          onMouseUp={handleSourceSelection}
          onKeyUp={handleSourceSelection}
        >{sourceTextForReview}</pre>}
        {sourceTextForReview === null && !sourceBusy && !visibleSourceError && formIsCurrent && <p className="watch-correction__muted">The exact comparison source is not available.</p>}

        {selectedQuoteForReview && <WatchSelectedCorrectionCitation source={impact.comparison} quote={selectedQuoteForReview} />}

        <label className="watch-correction__field">
          <span>Proposed wording</span>
          <textarea
            value={proposedWordingForReview}
            onChange={(event) => { setProposedWording(event.target.value); setCreateError(""); setNotice(""); }}
            rows={3}
            placeholder="Write the wording you want reviewed. BHG will not accept it automatically."
          />
          <small>{wordingRunes}/1,000 characters / {wordingBytes}/4,096 UTF-8 bytes</small>
        </label>

        <div className="watch-correction__actions">
          <button type="button" onClick={() => void createDraft()} disabled={!canCreate}>
            {createBusy ? createRequestReviewKey === reviewKey ? "Checking exact evidence…" : "Earlier proposal request finishing…" : "Create session proposal"}
          </button>
          <small>The request is checked again by BHG's protected owner route before the draft is stored.</small>
          <small>A unique active latest Watch version pair is required. A newer revision blocks this proposal.</small>
        </div>
        {visibleCreateError && <p className="watch-correction__alert" role="alert">{visibleCreateError}</p>}
        {visibleNotice && <p className="watch-correction__success" role="status">{visibleNotice}</p>}
      </div>}

      <div className="watch-correction__drafts">
        <div className="watch-correction__drafts-heading">
          <div><h4>Current session proposals</h4><span>GET responses contain quote digests and offsets only, never source or quote text.</span></div>
          <button type="button" className="watch-correction__refresh" onClick={() => void refreshDrafts()} disabled={!sensitiveAuthorizationAvailable || draftsBusy}>
            {draftsBusy ? "Refreshing…" : "Refresh status"}
          </button>
        </div>
        {!sensitiveAuthorizationAvailable && <p className="watch-correction__muted" role="status">The protected session proposal list remains hidden until owner verification is available.</p>}
        {sensitiveAuthorizationAvailable && !impactIsUsable && <p className="watch-correction__muted" role="status">The protected proposal list stays hidden until an exact, complete source-pair and lineage review is available.</p>}
        {sensitiveAuthorizationAvailable && visibleDraftsError && <p className="watch-correction__alert" role="alert">{visibleDraftsError}</p>}
        {sensitiveAuthorizationAvailable && draftsAreCurrent && draftsBusy && <p className="watch-correction__muted" role="status">Checking proposals for this exact source and assertion review…</p>}
        {sensitiveAuthorizationAvailable && draftsAreCurrent && !draftsBusy && !visibleDraftsError && eligibleDrafts.length === 0 && <p className="watch-correction__muted" role="status">No correction proposals are saved for this exact source and assertion review.</p>}
        {eligibleDrafts.map((draft) => <WatchCorrectionDraftCard draft={draft} key={draft.id} sensitiveAuthorizationAvailable={sensitiveAuthorizationAvailable} onReviewed={refreshDrafts} />)}
      </div>
    </section>
  );
}
