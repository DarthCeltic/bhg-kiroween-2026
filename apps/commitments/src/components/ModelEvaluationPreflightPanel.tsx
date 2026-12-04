import { useEffect, useRef, useState } from "react";
import { getOwnerWebAuthnCredential, isSerializedOwnerWebAuthnCredential, isWebAuthnCancellationOrTimeoutError, isWebAuthnOriginCertificateError, type SerializedOwnerWebAuthnCredential } from "../ownerWebAuthn";
import { V3_MODEL_ORACLE_CORPUS_SHA256, V3_MODEL_ORACLE_PACKET_SHA256 } from "../generated/modelOracleCorpus";
import exactModelOracleCorpusJSON from "../../../../internal/modelqual/testdata/cases.json?raw";
import exactModelOracleReviewPacket from "../../../../docs/evidence/model-evaluation/V3-ORACLE-REVIEW-PACKET.md?raw";

type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export type ModelEvaluationPreflight = {
  scope: "read_only_metadata_only";
  inference_attempted: false;
  qualification_status: "NOT_QUALIFIED";
  dataset: { classification: "synthetic_only"; version: string; sha256: string; total_cases: number };
  oracle_sha256: string;
  runtime?: string;
  runtime_available: boolean;
  runtime_version?: string;
  model_name: string;
  requested_model_digest: string;
  installed: boolean;
  installed_model_digest?: string;
  residency_known: boolean;
  resident: boolean;
  observed_at: string;
  blockers: string[];
};

export type ModelEvaluationRunPlan = {
  model_name: string;
  model_digest: string;
  corpus_version: string;
  corpus_sha256: string;
  oracle_sha256: string;
  acceptance_policy: string;
  full_suite_repetitions: number;
  cold_warm_pairs: number;
  resource_samples: { gpu: boolean; system_ram: boolean; runtime_process_memory: boolean };
};

export type ModelOracleAdoptionReceipt =
  | {
    state: "unadopted";
    corpus_version: string;
    corpus_sha256: string;
    oracle_sha256: string;
    acceptance_policy: string;
    reviewed_cases: 0;
    owner_session_sha256: "";
    owner_verified: false;
    receipt_id: "";
    receipt_sha256: "";
    recorded_at?: string;
  }
  | {
    state: "adopted" | "rejected" | "revoked";
    corpus_version: string;
    corpus_sha256: string;
    oracle_sha256: string;
    acceptance_policy: string;
    reviewed_cases: number;
    owner_session_sha256: string;
    owner_verified: true;
    receipt_id: string;
    receipt_sha256: string;
    recorded_at?: string;
  };

export type ModelEvaluationRunBinding = ModelEvaluationRunPlan & {
  adoption_receipt_id: string;
  adoption_receipt_sha256: string;
  adoption_owner_session_sha256: string;
};

type WebAuthnRequestOptionsJSON = Omit<PublicKeyCredentialRequestOptions, "challenge" | "allowCredentials"> & {
  challenge: string;
  allowCredentials?: Array<Omit<PublicKeyCredentialDescriptor, "id"> & { id: string }>;
};

export type ModelOracleAdoptionActionOptions = {
  ceremony_id: string;
  action: {
    action_id: string;
    operation: "model.oracle_adoption.adopted";
    account_identity: "bhg-local:model-evaluation-oracle";
    payload_sha256: string;
    evidence_sha256: string;
    policy_id: "bhg.model-oracle-adoption.v2";
    policy_version: 2;
  };
  action_sha256: string;
  options: { publicKey: WebAuthnRequestOptionsJSON };
  payload: { decision: "adopted"; confirm_exact_review: true };
  evidence: {
    corpus_version: string;
    corpus_sha256: string;
    oracle_sha256: string;
    acceptance_policy: string;
    reviewed_cases: 52;
    owner_session_sha256: string;
  };
  expires_at: string;
};

export type ModelEvaluationRunReadiness =
  | { ready: false; reason: string; binding: null }
  | { ready: true; reason: string; binding: ModelEvaluationRunBinding };

type RetainedEvaluationJob = {
  id: string;
  status: string;
  qualification_status: string;
  provider_writes_enabled: boolean;
  assertions_created: boolean;
  updated_at: string;
  acceptance_policy: string;
  runtime_version?: string;
  build?: { source_revision?: string; binary_sha256?: string };
  model: { name: string; digest: string };
  dataset: { classification: string; version: string; sha256: string; total_cases: number };
  evaluation?: {
    model: { name: string; digest: string };
    protocol: string;
    cases: unknown[];
    summary: { runs: number; passed: number; failed: number; errors: number; expected_facts: number; matched_facts: number; unexpected_candidates: number };
  };
};

export type ModelEvaluationEvidenceReview = {
  state: "unavailable" | "absent" | "stale" | "incomplete" | "exploratory";
  reason: string;
  job: RetainedEvaluationJob | null;
};

const expectedCorpusVersion = "synthetic-contract-proposals-v3-candidate";
const expectedAcceptancePolicy = "bhg.local-model-acceptance.v1";
const exactProposalGrantReview = {
  fixture: "dream-synthetic-agreement-v1",
  sourceID: "src-dream-synthetic-001",
  sourceFile: "synthetic-dream-agreement.txt",
  sourceSHA256: "f59c2f5ec4190c3830d4cb11fc521b81c0db6106c598489f3b223ca2dd8abf0f",
  startByte: 20,
  endByte: 73,
  quote: "The monthly service cap is USD 400 per billing month.",
  modelName: "qwen3.5:9b-q4_K_M",
  modelDigest: "56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90",
  destination: "http://127.0.0.1:11434",
  purpose: "propose_source_grounded_terms",
} as const;

export class ModelEvaluationPreflightError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "ModelEvaluationPreflightError";
  }
}

function validDigest(value: string): boolean {
  return /^[a-f0-9]{64}$/.test(value);
}

function validReceiptID(value: unknown): value is string {
  if (typeof value !== "string" || value.length === 0 || value.length > 128) return false;
  for (const character of value) {
    const code = character.codePointAt(0)!;
    if (code < 0x21 || code > 0x7e) return false;
  }
  return true;
}

function isPreflight(value: unknown, modelName: string, modelDigest: string): value is ModelEvaluationPreflight {
  if (!value || typeof value !== "object") return false;
  const result = value as Record<string, unknown>;
  if (result.scope !== "read_only_metadata_only" || result.inference_attempted !== false ||
      result.qualification_status !== "NOT_QUALIFIED" || result.model_name !== modelName ||
      result.requested_model_digest !== modelDigest || typeof result.runtime_available !== "boolean" ||
      typeof result.installed !== "boolean" || typeof result.residency_known !== "boolean" ||
      typeof result.resident !== "boolean" || typeof result.observed_at !== "string" ||
      !Array.isArray(result.blockers) || !result.blockers.every((item) => typeof item === "string")) return false;
  const dataset = result.dataset;
  if (!dataset || typeof dataset !== "object") return false;
  const datasetValue = dataset as Record<string, unknown>;
  return result.oracle_sha256 === V3_MODEL_ORACLE_PACKET_SHA256 &&
    datasetValue.classification === "synthetic_only" && datasetValue.version === expectedCorpusVersion &&
    datasetValue.sha256 === V3_MODEL_ORACLE_CORPUS_SHA256 &&
    datasetValue.total_cases === 52;
}

function exactKeys(value: unknown, keys: readonly string[]): value is Record<string, unknown> {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  return Object.keys(value).length === keys.length && keys.every((key) => Object.hasOwn(value, key));
}

function record(value: unknown): Record<string, unknown> | null {
  return value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : null;
}

function nonnegativeInteger(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

function safeReportText(value: unknown): string {
  return typeof value === "string" && value.length > 0 && value.length <= 128 && !/[\x00-\x1f\x7f]/.test(value)
    ? value : "unavailable";
}

// Reports are process-memory evidence, not adoption or qualification receipts.
// The current job contract has no oracle SHA-256, so even an exact completed
// report cannot verify that the reviewed oracle packet was used.
export function reviewRetainedModelEvaluationEvidence(
  model: { name: string; digest: string } | null,
  jobs: unknown,
): ModelEvaluationEvidenceReview {
  const blocked = (state: ModelEvaluationEvidenceReview["state"], reason: string): ModelEvaluationEvidenceReview =>
    ({ state, reason, job: null });
  if (!model || !validDigest(model.digest)) return blocked("unavailable", "Select one exact model digest to inspect its session reports.");
  if (!Array.isArray(jobs) || jobs.length > 5) return blocked("unavailable", "Retained session reports could not be verified.");
  if (jobs.length === 0) return blocked("absent", "No run report is retained in this core session for the selected model.");
  const matching = jobs.filter((candidate) => {
    const identity = record(record(candidate)?.model);
    return identity?.name === model.name && identity.digest === model.digest;
  });
  if (matching.length === 0) return blocked("stale", "Retained reports belong to another model name or digest; none applies to this selection.");
  if (matching.some((candidate) => !Number.isFinite(Date.parse(String(record(candidate)?.updated_at ?? ""))))) {
    return blocked("stale", "A selected-model report has no valid observation time; current run evidence is uncertain.");
  }
  const latestTime = Math.max(...matching.map((candidate) => Date.parse(String(record(candidate)?.updated_at ?? ""))));
  const latestMatches = matching.filter((candidate) => Date.parse(String(record(candidate)?.updated_at ?? "")) === latestTime);
  // Date.parse has millisecond precision. Do not choose a report by response
  // order when distinct retained updates collapse to the same time.
  if (latestMatches.length !== 1) {
    return blocked("stale", "Selected-model reports have the same latest observation time; current benchmark evidence is ambiguous. Refresh the session reports.");
  }
  const latest = latestMatches[0];
  const job = record(latest);
  const dataset = record(job?.dataset);
  if (!job || typeof job.id !== "string" || !validReceiptID(job.id) ||
      typeof job.updated_at !== "string" || !Number.isFinite(Date.parse(job.updated_at)) ||
      job.qualification_status !== "exploratory_only" || job.provider_writes_enabled !== false ||
      job.assertions_created !== false || job.acceptance_policy !== expectedAcceptancePolicy ||
      dataset?.classification !== "synthetic_only" || dataset.version !== expectedCorpusVersion ||
      dataset.sha256 !== V3_MODEL_ORACLE_CORPUS_SHA256 || dataset.total_cases !== 52) {
    return blocked("stale", "The latest selected-model report has a changed or unverifiable corpus, policy, or safety scope.");
  }
  if (job.status !== "completed") return blocked("incomplete", "The latest exact-model run is not completed; no finished benchmark evidence is available.");
  const evaluation = record(job.evaluation);
  const reportModel = record(evaluation?.model);
  const summary = record(evaluation?.summary);
  if (reportModel?.name !== model.name || reportModel.digest !== model.digest || evaluation?.protocol !== "controlled_cold_warm_v1" ||
      !Array.isArray(evaluation.cases) || !summary ||
      !nonnegativeInteger(summary.runs) || summary.runs === 0 ||
      !nonnegativeInteger(summary.passed) || !nonnegativeInteger(summary.failed) ||
      !nonnegativeInteger(summary.errors) || !nonnegativeInteger(summary.expected_facts) ||
      !nonnegativeInteger(summary.matched_facts) || !nonnegativeInteger(summary.unexpected_candidates) ||
      evaluation.cases.length !== summary.runs || summary.passed + summary.failed + summary.errors !== summary.runs ||
      summary.matched_facts > summary.expected_facts) {
    return blocked("incomplete", "The completed job has no trustworthy exact-model result summary.");
  }
  return {
    state: "exploratory",
    reason: "Matching completed session report is exploratory only. Its job record does not bind the oracle packet digest, so it cannot verify model qualification.",
    job: latest as RetainedEvaluationJob,
  };
}

export async function readRetainedModelEvaluationJobs(fetcher: FetchLike = fetch): Promise<unknown[]> {
  let response: Response;
  try {
    response = await fetcher("/api/v1/models/evaluations", {
      method: "GET", headers: { Accept: "application/json" }, cache: "no-store",
    });
  } catch {
    throw new ModelEvaluationPreflightError("Retained session reports are unavailable. No model request was made.");
  }
  if (!response.ok) throw new ModelEvaluationPreflightError("Retained session reports could not be verified. No model request was made.");
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new ModelEvaluationPreflightError("Retained session reports were unreadable. No model request was made.");
  }
  if (!Array.isArray(body) || body.length > 5) throw new ModelEvaluationPreflightError("Retained session reports had an unsafe shape. No model request was made.");
  return body;
}

function isModelOracleAdoptionReceipt(value: unknown): value is ModelOracleAdoptionReceipt {
  const keys = ["state", "corpus_version", "corpus_sha256", "oracle_sha256", "acceptance_policy", "reviewed_cases", "owner_session_sha256", "owner_verified", "receipt_id", "receipt_sha256"] as const;
  if (!exactKeys(value, keys) && !exactKeys(value, [...keys, "recorded_at"])) return false;
  if (value.corpus_version !== expectedCorpusVersion || value.corpus_sha256 !== V3_MODEL_ORACLE_CORPUS_SHA256 ||
      value.oracle_sha256 !== V3_MODEL_ORACLE_PACKET_SHA256 || value.acceptance_policy !== expectedAcceptancePolicy) return false;
  if (value.state === "unadopted") {
    return value.reviewed_cases === 0 && value.owner_verified === false && value.receipt_id === "" && value.receipt_sha256 === "" &&
      value.owner_session_sha256 === "" &&
      (value.recorded_at === undefined || typeof value.recorded_at === "string");
  }
  return (value.state === "adopted" || value.state === "rejected" || value.state === "revoked") && value.reviewed_cases === 52 && value.owner_verified === true &&
    typeof value.owner_session_sha256 === "string" && validDigest(value.owner_session_sha256) &&
    validReceiptID(value.receipt_id) && typeof value.receipt_sha256 === "string" && validDigest(value.receipt_sha256) &&
    (value.recorded_at === undefined || typeof value.recorded_at === "string");
}

export async function readModelOracleAdoptionStatus(fetcher: FetchLike = fetch): Promise<ModelOracleAdoptionReceipt> {
  let response: Response;
  try {
    response = await fetcher("/api/v1/models/evaluations/oracle-adoption", {
      method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
    });
  } catch {
    throw new ModelEvaluationPreflightError("Protected oracle-adoption status is unavailable. No evaluation is ready.");
  }
  if (!response.ok) {
    throw new ModelEvaluationPreflightError(response.status === 401 || response.status === 403
      ? "Verify the BHG owner before checking protected oracle-adoption status. No evaluation is ready."
      : "Protected oracle-adoption status could not be verified. No evaluation is ready.");
  }
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new ModelEvaluationPreflightError("Protected oracle-adoption status was unreadable. No evaluation is ready.");
  }
  if (!isModelOracleAdoptionReceipt(body)) {
    throw new ModelEvaluationPreflightError("Protected oracle-adoption status did not match the pinned corpus and oracle. No evaluation is ready.");
  }
  return body;
}

function sameModelOracleAdoptionReceipt(left: ModelOracleAdoptionReceipt, right: ModelOracleAdoptionReceipt): boolean {
  return left.state === right.state && left.corpus_version === right.corpus_version && left.corpus_sha256 === right.corpus_sha256 &&
    left.oracle_sha256 === right.oracle_sha256 && left.acceptance_policy === right.acceptance_policy &&
    left.reviewed_cases === right.reviewed_cases && left.owner_session_sha256 === right.owner_session_sha256 &&
    left.owner_verified === right.owner_verified && left.receipt_id === right.receipt_id && left.receipt_sha256 === right.receipt_sha256 &&
    left.recorded_at === right.recorded_at;
}

function validBase64URL(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && /^[A-Za-z0-9_-]+$/u.test(value);
}

async function sha256Hex(value: string): Promise<string> {
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

function isModelOracleAdoptionActionOptions(value: unknown): value is ModelOracleAdoptionActionOptions {
  const challenge = record(value);
  if (!challenge || !exactKeys(challenge, ["ceremony_id", "action", "action_sha256", "options", "payload", "evidence", "expires_at"])) return false;
  const action = record(challenge.action);
  const options = record(challenge.options);
  const publicKey = record(options?.publicKey);
  const payload = record(challenge.payload);
  const evidence = record(challenge.evidence);
  if (typeof challenge.ceremony_id !== "string" || challenge.ceremony_id.length < 1 || challenge.ceremony_id.length > 256 ||
      !action || !exactKeys(action, ["action_id", "operation", "account_identity", "payload_sha256", "evidence_sha256", "policy_id", "policy_version"]) ||
      !options || !publicKey || typeof publicKey.challenge !== "string" || !validBase64URL(publicKey.challenge) ||
      publicKey.userVerification !== "required" || !payload || !exactKeys(payload, ["decision", "confirm_exact_review"]) ||
      !evidence || !exactKeys(evidence, ["corpus_version", "corpus_sha256", "oracle_sha256", "acceptance_policy", "reviewed_cases", "owner_session_sha256"]) ||
      typeof challenge.expires_at !== "string" || !Number.isFinite(Date.parse(challenge.expires_at)) || Date.parse(challenge.expires_at) <= Date.now()) return false;
  const expectedActionID = `model-oracle-adoption:${String(action.payload_sha256)}:${String(action.evidence_sha256)}`;
  if (!(action.action_id === expectedActionID && action.operation === "model.oracle_adoption.adopted" &&
    action.account_identity === "bhg-local:model-evaluation-oracle" && action.policy_id === "bhg.model-oracle-adoption.v2" &&
    action.policy_version === 2 && typeof action.payload_sha256 === "string" && validDigest(action.payload_sha256) &&
    typeof action.evidence_sha256 === "string" && validDigest(action.evidence_sha256) &&
    typeof challenge.action_sha256 === "string" && validDigest(challenge.action_sha256) &&
    payload.decision === "adopted" && payload.confirm_exact_review === true &&
    evidence.corpus_version === expectedCorpusVersion && evidence.corpus_sha256 === V3_MODEL_ORACLE_CORPUS_SHA256 &&
    evidence.oracle_sha256 === V3_MODEL_ORACLE_PACKET_SHA256 && evidence.acceptance_policy === expectedAcceptancePolicy &&
    evidence.reviewed_cases === 52 && typeof evidence.owner_session_sha256 === "string" && validDigest(evidence.owner_session_sha256))) return false;
  return true;
}

async function hasExactModelOracleAdoptionActionDigests(challenge: ModelOracleAdoptionActionOptions): Promise<boolean> {
  try {
    const expectedPayloadSHA256 = await sha256Hex(JSON.stringify({ decision: "adopted", confirm_exact_review: true }));
    const expectedEvidenceSHA256 = await sha256Hex(JSON.stringify({
      corpus_version: expectedCorpusVersion,
      corpus_sha256: V3_MODEL_ORACLE_CORPUS_SHA256,
      oracle_sha256: V3_MODEL_ORACLE_PACKET_SHA256,
      acceptance_policy: expectedAcceptancePolicy,
      reviewed_cases: 52,
      owner_session_sha256: challenge.evidence.owner_session_sha256,
    }));
    const action = challenge.action;
    const canonicalAction = {
      action_id: action.action_id,
      operation: action.operation,
      account_identity: action.account_identity,
      payload_sha256: action.payload_sha256,
      evidence_sha256: action.evidence_sha256,
      policy_id: action.policy_id,
      policy_version: action.policy_version,
    };
    return action.payload_sha256 === expectedPayloadSHA256 && action.evidence_sha256 === expectedEvidenceSHA256 &&
      challenge.action_sha256 === await sha256Hex(`BHG-OWNER-ACTION-V1\n${JSON.stringify(canonicalAction)}`);
  } catch {
    return false;
  }
}

async function adoptionRequestResponse(path: string, body: unknown, fetcher: FetchLike, expectBody: boolean): Promise<unknown> {
  let response: Response;
  try {
    response = await fetcher(path, {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new ModelEvaluationPreflightError("BHG could not reach the owner-verification service. Refresh exact adoption status before another action.");
  }
  if (!response.ok) {
    if (response.status === 401 || response.status === 403) throw new ModelEvaluationPreflightError("Sign in to the installed BHG owner session before continuing.");
    if (response.status === 409 || response.status === 410) throw new ModelEvaluationPreflightError("The owner challenge or packet state changed. Refresh protected status before preparing another action.");
    if (response.status === 503) throw new ModelEvaluationPreflightError("Protected owner-verification storage is unavailable. No adoption was recorded.");
    throw new ModelEvaluationPreflightError(`The owner-verification service returned HTTP ${response.status}. Refresh exact adoption status before another action.`);
  }
  if (!expectBody) return null;
  try {
    return await response.json() as unknown;
  } catch {
    throw new ModelEvaluationPreflightError("The owner-verification response was unreadable. Refresh protected adoption status before another action.");
  }
}

export async function beginModelOracleAdoption(fetcher: FetchLike = fetch): Promise<ModelOracleAdoptionActionOptions> {
  const value = await adoptionRequestResponse("/api/v1/models/evaluations/oracle-adoption/options", {
    decision: "adopted", reviewed_cases: 52, confirm_exact_review: true,
  }, fetcher, true);
  if (!isModelOracleAdoptionActionOptions(value) || !(await hasExactModelOracleAdoptionActionDigests(value))) {
    throw new ModelEvaluationPreflightError("The service challenge did not bind the exact current corpus, oracle, and signed-in owner session.");
  }
  return value;
}

export type SerializedModelOracleAssertion = {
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

export async function completeModelOracleAdoption(
  challenge: ModelOracleAdoptionActionOptions,
  assertion: SerializedModelOracleAssertion,
  fetcher: FetchLike = fetch,
): Promise<ModelOracleAdoptionReceipt> {
  const value = await adoptionRequestResponse("/api/v1/models/evaluations/oracle-adoption/complete", {
    ceremony_id: challenge.ceremony_id, assertion, decision: "adopted", reviewed_cases: 52, confirm_exact_review: true,
  }, fetcher, true);
  if (!isModelOracleAdoptionReceipt(value) || value.state !== "adopted" ||
      value.corpus_version !== challenge.evidence.corpus_version || value.corpus_sha256 !== challenge.evidence.corpus_sha256 ||
      value.oracle_sha256 !== challenge.evidence.oracle_sha256 || value.owner_session_sha256 !== challenge.evidence.owner_session_sha256) {
    throw new ModelEvaluationPreflightError("The owner action response did not match the exact challenged corpus, oracle, and session binding.");
  }
  return value;
}

export async function cancelModelOracleAdoption(
  challenge: ModelOracleAdoptionActionOptions,
  fetcher: FetchLike = fetch,
): Promise<void> {
  await adoptionRequestResponse("/api/v1/models/evaluations/oracle-adoption/cancel", {
    ceremony_id: challenge.ceremony_id, decision: "adopted", reviewed_cases: 52, confirm_exact_review: true,
  }, fetcher, false);
}

export function modelOracleAdoptionFailureMessage(cause: unknown, completionAttempted: boolean): string {
  let detail: string;
  if (isWebAuthnOriginCertificateError(cause)) {
    detail = "Windows refused WebAuthn because the BHG origin has a TLS certificate error. No assertion was sent, no model-oracle adoption was recorded, and no model evaluation started. Repair the local BHG origin/certificate, then prepare a fresh owner challenge.";
  } else if (isWebAuthnCancellationOrTimeoutError(cause)) {
    detail = "Owner confirmation was canceled or timed out. No model-oracle adoption was confirmed and no model evaluation started.";
  } else {
    detail = cause instanceof Error ? cause.message : "The model-oracle owner action outcome is uncertain.";
  }
  return completionAttempted
    ? `${detail} Refresh protected status before preparing another action; no retry was sent.`
    : `${detail} The old challenge was canceled or will expire; no adoption retry was sent.`;
}

function decodeBase64URL(value: string): ArrayBuffer {
  const base64 = value.replaceAll("-", "+").replaceAll("_", "/");
  const padded = base64.padEnd(Math.ceil(base64.length / 4) * 4, "=");
  const binary = window.atob(padded);
  return Uint8Array.from(binary, (character) => character.charCodeAt(0)).buffer;
}

function prepareOwnerRequestOptions(value: WebAuthnRequestOptionsJSON): PublicKeyCredentialRequestOptions {
  return {
    ...value,
    challenge: decodeBase64URL(value.challenge),
    allowCredentials: value.allowCredentials?.map((credential) => ({ ...credential, id: decodeBase64URL(credential.id) })),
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

function serializeModelOracleAssertion(credential: PublicKeyCredential | SerializedOwnerWebAuthnCredential): SerializedModelOracleAssertion {
  if (isSerializedOwnerWebAuthnCredential(credential)) return credential as SerializedModelOracleAssertion;
  if (!(credential.response instanceof AuthenticatorAssertionResponse)) {
    throw new ModelEvaluationPreflightError("The authenticator did not return a public-key assertion.");
  }
  const response = credential.response;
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

export function assessModelEvaluationRunReadiness(
  model: { name: string; digest: string } | null,
  preflight: ModelEvaluationPreflight | null,
  plan: ModelEvaluationRunPlan | null,
  adoption: ModelOracleAdoptionReceipt | null,
): ModelEvaluationRunReadiness {
  const blocked = (reason: string): ModelEvaluationRunReadiness => ({ ready: false, reason, binding: null });
  if (!model || !validDigest(model.digest)) return blocked("Select one exact installed model digest.");
  if (!preflight || preflight.scope !== "read_only_metadata_only" || preflight.inference_attempted !== false ||
      preflight.qualification_status !== "NOT_QUALIFIED" || preflight.model_name !== model.name ||
      preflight.requested_model_digest !== model.digest || preflight.installed_model_digest !== model.digest ||
      !preflight.installed || !preflight.runtime_available || !preflight.residency_known || !preflight.resident ||
      !preflight.runtime_version || preflight.blockers.length > 0 ||
      preflight.dataset.classification !== "synthetic_only" || preflight.dataset.version !== expectedCorpusVersion ||
      preflight.dataset.sha256 !== V3_MODEL_ORACLE_CORPUS_SHA256 || preflight.dataset.total_cases !== 52 ||
      preflight.oracle_sha256 !== V3_MODEL_ORACLE_PACKET_SHA256) {
    return blocked("Metadata for this exact installed and loaded model and reviewed corpus is required.");
  }
  if (!plan || !exactKeys(plan, ["model_name", "model_digest", "corpus_version", "corpus_sha256", "oracle_sha256", "acceptance_policy", "full_suite_repetitions", "cold_warm_pairs", "resource_samples"]) ||
      plan.model_name !== model.name || plan.model_digest !== model.digest ||
      plan.corpus_version !== preflight.dataset.version || plan.corpus_sha256 !== preflight.dataset.sha256 ||
      plan.oracle_sha256 !== preflight.oracle_sha256 || plan.acceptance_policy !== expectedAcceptancePolicy || plan.full_suite_repetitions !== 3 || plan.cold_warm_pairs !== 3 ||
      !exactKeys(plan.resource_samples, ["gpu", "system_ram", "runtime_process_memory"]) ||
      plan.resource_samples.gpu !== true || plan.resource_samples.system_ram !== true ||
      plan.resource_samples.runtime_process_memory !== true) {
    return blocked("Bind the exact model, corpus and oracle digests, three full-suite runs, three cold/warm pairs, and GPU/RAM/process sampling.");
  }
  const adoptionKeys = ["state", "corpus_version", "corpus_sha256", "oracle_sha256", "acceptance_policy", "reviewed_cases", "owner_session_sha256", "owner_verified", "receipt_id", "receipt_sha256"] as const;
  if (!adoption || (!exactKeys(adoption, adoptionKeys) && !exactKeys(adoption, [...adoptionKeys, "recorded_at"])) ||
      adoption.state !== "adopted" || adoption.owner_verified !== true ||
      adoption.corpus_version !== plan.corpus_version || adoption.acceptance_policy !== plan.acceptance_policy ||
      adoption.corpus_sha256 !== plan.corpus_sha256 || adoption.oracle_sha256 !== plan.oracle_sha256 ||
      adoption.reviewed_cases !== preflight.dataset.total_cases ||
      !validDigest(adoption.owner_session_sha256) ||
      (adoption.recorded_at !== undefined && typeof adoption.recorded_at !== "string") ||
      !validReceiptID(adoption.receipt_id) ||
      !validDigest(adoption.receipt_sha256)) {
    return blocked("Independent owner adoption of this exact corpus and oracle digest has no matching verified receipt.");
  }
  return {
    ready: true,
    reason: "Exact synthetic evaluation handoff is ready; this does not qualify the model or verify future resource samples.",
    binding: {
      ...plan,
      resource_samples: { ...plan.resource_samples },
      adoption_receipt_id: adoption.receipt_id,
      adoption_receipt_sha256: adoption.receipt_sha256,
      adoption_owner_session_sha256: adoption.owner_session_sha256,
    },
  };
}

export function notifyModelEvaluationRunReadiness(
  readiness: ModelEvaluationRunReadiness,
  onChange: (ready: boolean, binding: ModelEvaluationRunBinding | null) => void,
): void {
  onChange(readiness.ready, readiness.binding);
}

export async function readModelEvaluationPreflight(
  modelName: string,
  modelDigest: string,
  fetcher: FetchLike = fetch,
): Promise<ModelEvaluationPreflight> {
  if (!modelName.trim() || modelName.trim() !== modelName || !validDigest(modelDigest)) {
    throw new ModelEvaluationPreflightError("Choose an installed model with its exact 64-character digest first.");
  }
  const query = new URLSearchParams({ model_name: modelName, model_digest: modelDigest });
  let response: Response;
  try {
    response = await fetcher(`/api/v1/models/evaluations/preflight?${query.toString()}`, {
      method: "GET",
      headers: { Accept: "application/json" },
      cache: "no-store",
    });
  } catch {
    throw new ModelEvaluationPreflightError("BHG could not read local model metadata. No prompt was sent.");
  }
  if (!response.ok) {
    throw new ModelEvaluationPreflightError(response.status === 409 || response.status === 401 || response.status === 403
      ? "Verify the BHG owner before checking the loaded-model status. No prompt was sent."
      : "BHG could not verify the selected model metadata. No prompt was sent.");
  }
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new ModelEvaluationPreflightError("BHG returned an unreadable model preflight result. No prompt was sent.");
  }
  if (!isPreflight(body, modelName, modelDigest)) {
    throw new ModelEvaluationPreflightError("BHG returned a mismatched model identity or unsafe preflight result. No prompt was sent.");
  }
  return body;
}

function blockerText(blocker: string): string {
  const known: Record<string, string> = {
    local_runtime_metadata_unavailable: "Local runtime metadata is unavailable.",
    local_runtime_version_unavailable: "The local runtime version could not be verified.",
    selected_model_name_not_installed: "This model name is not installed.",
    selected_model_digest_changed: "The installed model digest differs from the selected digest.",
    model_residency_probe_unavailable: "The runtime cannot verify whether this model is loaded.",
    resident_model_digest_changed: "A different model digest is currently loaded.",
    model_residency_unverified: "Loaded-model status could not be verified.",
    selected_model_not_loaded: "The selected model is installed but not loaded.",
  };
  return known[blocker] ?? "An additional preflight condition is unresolved.";
}

export function ModelEvaluationPreflightPanel({
  model,
  plan = null,
  adoption = null,
  onRunReadinessChange,
}: {
  model: { name: string; digest: string } | null;
  plan?: ModelEvaluationRunPlan | null;
  adoption?: ModelOracleAdoptionReceipt | null;
  onRunReadinessChange?: (ready: boolean, binding: ModelEvaluationRunBinding | null) => void;
}) {
  const [result, setResult] = useState<{ modelKey: string; epoch: number; value: ModelEvaluationPreflight } | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [reports, setReports] = useState<{ modelKey: string; epoch: number; jobs: unknown[] | null; error: string; busy: boolean }>({
    modelKey: "", epoch: 0, jobs: null, error: "", busy: false,
  });
  const [adoptionState, setAdoptionState] = useState<{ value: ModelOracleAdoptionReceipt | null; error: string; busy: boolean }>({
    value: null, error: "", busy: true,
  });
  const [adoptionPacketIntegrity, setAdoptionPacketIntegrity] = useState<{ state: "checking" | "verified" | "invalid"; message: string }>({
    state: "checking", message: "Checking the bundled corpus and full review packet against both pinned digests.",
  });
  const [adoptionPacketReachedEnd, setAdoptionPacketReachedEnd] = useState(false);
  const [adoptionPacketReviewEpoch, setAdoptionPacketReviewEpoch] = useState(0);
  const [adoptionChallenge, setAdoptionChallenge] = useState<ModelOracleAdoptionActionOptions | null>(null);
  const [adoptionNow, setAdoptionNow] = useState(Date.now());
  const [adoptionReviewConfirmed, setAdoptionReviewConfirmed] = useState(false);
  const [adoptionActionReviewed, setAdoptionActionReviewed] = useState(false);
  const [adoptionActionBusy, setAdoptionActionBusy] = useState(false);
  const [adoptionActionError, setAdoptionActionError] = useState("");
  const [adoptionActionNotice, setAdoptionActionNotice] = useState("");
  const checkGeneration = useRef(0);
  const reportGeneration = useRef(0);
  const adoptionGeneration = useRef(0);
  const adoptionPacketScrollRef = useRef<HTMLDivElement | null>(null);
  const modelKey = model ? `${model.name}\n${model.digest}` : "";
  const renderedModelKey = useRef(modelKey);
  const modelEpoch = useRef(0);
  // Fence old responses during render, before effects clear them. A fast
  // A-to-B-to-A selection must not restore A's earlier metadata or run evidence.
  if (renderedModelKey.current !== modelKey) {
    renderedModelKey.current = modelKey;
    modelEpoch.current += 1;
    checkGeneration.current += 1;
    reportGeneration.current += 1;
  }
  const currentResult = result?.modelKey === modelKey && result.epoch === modelEpoch.current ? result.value : null;
  const exactInstalled = !!model && !!currentResult && currentResult.runtime_available && currentResult.installed &&
    currentResult.installed_model_digest === model.digest;
  const exactLoaded = exactInstalled && currentResult.residency_known && currentResult.resident && currentResult.blockers.length === 0;
  const loadedStatus = !currentResult ? "not checked for this exact digest"
    : exactLoaded ? "exact selected digest observed loaded at the metadata check"
    : exactInstalled && currentResult.residency_known && !currentResult.resident
      ? "exact selected digest installed, not loaded"
      : "unavailable for this exact digest";
  const serviceAdoption = adoptionState.value?.state === "adopted" ? adoptionState.value : null;
  const readiness = assessModelEvaluationRunReadiness(model, currentResult, plan, serviceAdoption);
  const planShapeMatches = !!plan && exactKeys(plan, ["model_name", "model_digest", "corpus_version", "corpus_sha256", "oracle_sha256", "acceptance_policy", "full_suite_repetitions", "cold_warm_pairs", "resource_samples"]) &&
    exactKeys(plan.resource_samples, ["gpu", "system_ram", "runtime_process_memory"]);
  const planModelMatches = !!model && !!plan && validDigest(model.digest) && plan.model_name === model.name && plan.model_digest === model.digest;
  const planCorpusMatches = !!plan && plan.corpus_version === expectedCorpusVersion && plan.corpus_sha256 === V3_MODEL_ORACLE_CORPUS_SHA256;
  const planOracleMatches = !!plan && plan.oracle_sha256 === V3_MODEL_ORACLE_PACKET_SHA256;
  const planRepetitionsMatch = !!plan && plan.full_suite_repetitions === 3 && plan.cold_warm_pairs === 3;
  const planSamplesMatch = !!plan && plan.resource_samples?.gpu === true && plan.resource_samples.system_ram === true &&
    plan.resource_samples.runtime_process_memory === true;
  const bindingKey = readiness.binding ? JSON.stringify(readiness.binding) : "";
  const currentReports = reports.modelKey === modelKey && reports.epoch === modelEpoch.current ? reports : null;
  const reportReview = !model || !validDigest(model.digest)
    ? reviewRetainedModelEvaluationEvidence(model, [])
    : currentReports?.error
    ? { state: "unavailable", reason: currentReports.error, job: null } as ModelEvaluationEvidenceReview
    : currentReports?.jobs
      ? reviewRetainedModelEvaluationEvidence(model, currentReports.jobs)
      : { state: "unavailable", reason: currentReports?.busy ? "Checking retained session reports." : "Run evidence has not been read for this selection.", job: null } as ModelEvaluationEvidenceReview;
  const readinessCallback = useRef(onRunReadinessChange);
  readinessCallback.current = onRunReadinessChange;

  function resetAdoptionPacketReview() {
    setAdoptionReviewConfirmed(false);
    setAdoptionPacketReachedEnd(false);
    setAdoptionPacketReviewEpoch((epoch) => epoch + 1);
  }

  useEffect(() => {
    checkGeneration.current += 1;
    setResult(null);
    setError("");
    setBusy(false);
  }, [modelKey]);

  useEffect(() => {
    if (model && validDigest(model.digest)) void loadReports();
    return () => { reportGeneration.current += 1; };
  }, [modelKey]);

  useEffect(() => {
    void loadAdoptionStatus();
    return () => { adoptionGeneration.current += 1; };
  }, []);

  useEffect(() => {
    let current = true;
    void (async () => {
      try {
        const [corpusSHA256, packetSHA256] = await Promise.all([
          sha256Hex(exactModelOracleCorpusJSON),
          sha256Hex(exactModelOracleReviewPacket),
        ]);
        const packetHeaderMatches = exactModelOracleReviewPacket.startsWith("# V3 synthetic model-oracle review packet\n") &&
          exactModelOracleReviewPacket.includes(`- Corpus version: \`${expectedCorpusVersion}\``) &&
          exactModelOracleReviewPacket.includes(`- Corpus SHA-256 (exact \`cases.json\` bytes): \`${V3_MODEL_ORACLE_CORPUS_SHA256}\``) &&
          exactModelOracleReviewPacket.includes("- Cases: 52 unique synthetic examples; 47 proposed expected facts.");
        if (!current) return;
        if (corpusSHA256 !== V3_MODEL_ORACLE_CORPUS_SHA256 || packetSHA256 !== V3_MODEL_ORACLE_PACKET_SHA256 || !packetHeaderMatches) {
          setAdoptionPacketIntegrity({ state: "invalid", message: "Bundled corpus or full review packet does not match the pinned digests. Adoption challenge is disabled." });
          return;
        }
        setAdoptionPacketIntegrity({ state: "verified", message: "Both bundled artifacts match their pinned SHA-256 digests; the full 52-case packet is available below." });
      } catch {
        if (current) setAdoptionPacketIntegrity({ state: "invalid", message: "Bundled review packet integrity could not be verified. Adoption challenge is disabled." });
      }
    })();
    return () => { current = false; };
  }, []);

  useEffect(() => {
    if (adoptionPacketIntegrity.state !== "verified") return;
    const packet = adoptionPacketScrollRef.current;
    if (packet && packet.clientHeight > 0 && packet.scrollHeight <= packet.clientHeight + 1) setAdoptionPacketReachedEnd(true);
  }, [adoptionPacketIntegrity.state, adoptionPacketReviewEpoch]);

  useEffect(() => {
    if (!adoptionChallenge) return;
    const expiresAt = Date.parse(adoptionChallenge.expires_at);
    const timer = window.setTimeout(() => setAdoptionNow(Date.now()), Math.max(0, expiresAt - Date.now()));
    return () => window.clearTimeout(timer);
  }, [adoptionChallenge]);

  useEffect(() => {
    readinessCallback.current?.(false, null);
    if (readiness.ready && readinessCallback.current) {
      notifyModelEvaluationRunReadiness(readiness, readinessCallback.current);
    }
    return () => readinessCallback.current?.(false, null);
  }, [readiness.ready, bindingKey]);

  async function check() {
    if (!model || busy) return;
    const generation = ++checkGeneration.current;
    const epoch = modelEpoch.current;
    setBusy(true);
    setResult(null);
    setError("");
    try {
      const next = await readModelEvaluationPreflight(model.name, model.digest);
      if (generation === checkGeneration.current && epoch === modelEpoch.current) setResult({ modelKey, epoch, value: next });
    } catch (cause) {
      if (generation === checkGeneration.current && epoch === modelEpoch.current) {
        setError(cause instanceof ModelEvaluationPreflightError ? cause.message : "Model preflight failed. No prompt was sent.");
      }
    } finally {
      if (generation === checkGeneration.current && epoch === modelEpoch.current) setBusy(false);
    }
  }

  async function loadReports() {
    if (!model || !validDigest(model.digest)) return;
    const generation = ++reportGeneration.current;
    const epoch = modelEpoch.current;
    setReports({ modelKey, epoch, jobs: null, error: "", busy: true });
    try {
      const jobs = await readRetainedModelEvaluationJobs();
      if (generation === reportGeneration.current && epoch === modelEpoch.current) setReports({ modelKey, epoch, jobs, error: "", busy: false });
    } catch (cause) {
      if (generation === reportGeneration.current && epoch === modelEpoch.current) setReports({
        modelKey, epoch, jobs: null, busy: false,
        error: cause instanceof ModelEvaluationPreflightError ? cause.message : "Retained session reports could not be verified. No model request was made.",
      });
    }
  }

  async function loadAdoptionStatus(): Promise<ModelOracleAdoptionReceipt | null> {
    const generation = ++adoptionGeneration.current;
    setAdoptionState({ value: null, error: "", busy: true });
    try {
      const value = await readModelOracleAdoptionStatus();
      if (generation === adoptionGeneration.current) {
        setAdoptionState({ value, error: "", busy: false });
        if (value.state === "adopted") {
          setAdoptionChallenge(null);
          resetAdoptionPacketReview();
          setAdoptionActionReviewed(false);
        }
      }
      return value;
    } catch (cause) {
      if (generation === adoptionGeneration.current) setAdoptionState({
        value: null,
        error: cause instanceof ModelEvaluationPreflightError
          ? cause.message : "Protected oracle-adoption status could not be verified. No evaluation is ready.",
        busy: false,
      });
      return null;
    }
  }

  async function prepareExactAdoption() {
    if (adoptionPacketIntegrity.state !== "verified" || !adoptionPacketReachedEnd || !adoptionReviewConfirmed ||
        !adoptionState.value || adoptionState.busy || adoptionActionBusy || adoptionState.value.state === "adopted") return;
    setAdoptionActionBusy(true);
    setAdoptionActionError("");
    setAdoptionActionNotice("");
    setAdoptionChallenge(null);
    setAdoptionActionReviewed(false);
    resetAdoptionPacketReview();
    try {
      const challenge = await beginModelOracleAdoption();
      setAdoptionChallenge(challenge);
      setAdoptionActionNotice("A fresh owner challenge is ready. Review its exact corpus, oracle, and session binding before using Windows Hello or a security key.");
    } catch (cause) {
      setAdoptionActionError(cause instanceof Error ? cause.message : "The exact oracle-adoption challenge could not be prepared.");
      await loadAdoptionStatus();
    } finally {
      setAdoptionActionBusy(false);
    }
  }

  async function cancelExactAdoptionChallenge() {
    const challenge = adoptionChallenge;
    if (!challenge || adoptionActionBusy) return;
    setAdoptionActionBusy(true);
    setAdoptionActionError("");
    setAdoptionActionNotice("");
    setAdoptionChallenge(null);
    setAdoptionActionReviewed(false);
    resetAdoptionPacketReview();
    try {
      await cancelModelOracleAdoption(challenge);
      setAdoptionActionNotice("The exact pending owner challenge was canceled. No adoption was recorded.");
    } catch (cause) {
      setAdoptionActionError(cause instanceof Error ? `${cause.message} The challenge may expire automatically; no adoption retry was sent.` : "Challenge cancellation is uncertain. Refresh protected status before preparing another action.");
    } finally {
      await loadAdoptionStatus();
      setAdoptionActionBusy(false);
    }
  }

  async function confirmExactAdoption() {
    const challenge = adoptionChallenge;
    if (!challenge || !adoptionActionReviewed || adoptionActionBusy || Date.parse(challenge.expires_at) <= Date.now()) return;
    let completionAttempted = false;
    setAdoptionActionBusy(true);
    setAdoptionActionError("");
    setAdoptionActionNotice("");
    try {
      if (!window.PublicKeyCredential || !navigator.credentials?.get) {
        throw new ModelEvaluationPreflightError("This installed UI has no WebAuthn authenticator available. The adoption challenge was canceled.");
      }
      const credential = await getOwnerWebAuthnCredential(navigator.credentials, prepareOwnerRequestOptions(challenge.options.publicKey));
      completionAttempted = true;
      const submittedReceipt = await completeModelOracleAdoption(challenge, serializeModelOracleAssertion(credential));
      const readback = await loadAdoptionStatus();
      if (!readback || !sameModelOracleAdoptionReceipt(submittedReceipt, readback) || readback.state !== "adopted") {
        throw new ModelEvaluationPreflightError("Fresh protected readback did not match the completed adoption receipt. No model evaluation started.");
      }
      setAdoptionChallenge(null);
      setAdoptionActionReviewed(false);
      resetAdoptionPacketReview();
      setAdoptionActionNotice(`The service read back the exact adopted packet receipt ${readback.receipt_id}. Adoption alone does not qualify a model or authorize source inference.`);
    } catch (cause) {
      if (!completionAttempted) {
        try { await cancelModelOracleAdoption(challenge); } catch { /* The service challenge expires automatically. */ }
      }
      setAdoptionChallenge(null);
      setAdoptionActionReviewed(false);
      resetAdoptionPacketReview();
      const current = await loadAdoptionStatus();
      if (current?.state === "adopted" && current.corpus_sha256 === challenge.evidence.corpus_sha256 &&
          current.oracle_sha256 === challenge.evidence.oracle_sha256 && current.owner_session_sha256 === challenge.evidence.owner_session_sha256) {
        setAdoptionActionError("");
        setAdoptionActionNotice(`Fresh service readback found the exact adopted packet receipt ${current.receipt_id}. No second owner action was sent.`);
      } else {
        setAdoptionActionError(modelOracleAdoptionFailureMessage(cause, completionAttempted));
      }
    } finally {
      setAdoptionActionBusy(false);
    }
  }

  const rendererClaimWasIgnored = adoption?.state === "adopted";
  const adoptionStatusText = (() => {
    if (adoptionState.busy) return "checking protected service state";
    if (adoptionState.error) return "unavailable; no run handoff";
    switch (adoptionState.value?.state) {
      case "adopted": return "service reports an exact adopted receipt";
      case "unadopted": return "service reports no exact adopted receipt";
      case "rejected": return "service reports an exact rejected packet decision";
      case "revoked": return "service reports an exact revoked packet decision";
      default: return "not checked; no run handoff";
    }
  })();

  return (
    <section className="wb-model-preflight" aria-labelledby="wb-model-preflight-title">
      <div className="wb-model-preflight__heading">
        <div><span className="wb-overline">MODEL READINESS</span><h3 id="wb-model-preflight-title">Check loaded-model status</h3></div>
        <span className="wb-evaluation-status">NOT QUALIFIED</span>
      </div>
      <p>Reads the exact installed digest, runtime version, and loaded state. This check sends no prompt, starts or unloads no model, and cannot qualify it.</p>
      <div role="group" aria-label="Model status distinctions">
        <p>Selection metadata: {model ? <><code>{model.name}</code> · SHA-256 <code>{model.digest}</code>; selected digest only</> : "no model selected"}. Selection does not prove installation or load state.</p>
        <p role="status">Loaded model: {loadedStatus}.</p>
        <p role="status">Inference run: {reportReview.state === "exploratory"
          ? "completed synthetic evaluation reported for this exact model in the current core session; exploratory only"
          : "no completed exact-model session report verified"}. This status check sent no prompt.</p>
        <p role="status">Qualification: NOT QUALIFIED. Synthetic session evidence does not authorize imported-source inference.</p>
      </div>
      <p>Exploratory resource sampling is optional during a separately requested evaluation. The reviewed three-run plan requires GPU, system RAM, and runtime-process samples. They report aggregate host metrics, not measurements attributed to this model.</p>
      <p role="status">Controlled run readiness: {readiness.ready ? "exact handoff ready" : "blocked"}. {readiness.reason}</p>
      <p>Required plan: three full-suite repetitions, three cold/warm pairs, and requested GPU, system RAM, and runtime-process samples. Independent owner adoption needs a verified receipt matching the pinned corpus and exact oracle digest. Observed samples remain unverified until a separate report.</p>
      <p>Selected model request: {model ? <><code>{model.name}</code> · SHA-256 <code>{model.digest}</code></> : "none selected"}. The installed and loaded digests must match this exact selection.</p>
      <code>Reviewed synthetic corpus {expectedCorpusVersion} · 52 cases · SHA-256 {V3_MODEL_ORACLE_CORPUS_SHA256}</code>
      <p>Exact oracle review packet SHA-256 <code>{V3_MODEL_ORACLE_PACKET_SHA256}</code></p>
      <p role="status">Service-owned oracle adoption: {adoptionStatusText}. {rendererClaimWasIgnored ? "An untrusted renderer receipt claim was ignored." : "Renderer claims are not used."} Only the protected service record can establish exact corpus and oracle adoption.</p>
      {adoptionState.error && <p className="wb-analysis-result error" role="alert">{adoptionState.error}</p>}
      <button className="wb-button secondary" type="button" onClick={() => void loadAdoptionStatus()} disabled={adoptionState.busy}>
        {adoptionState.busy ? "Checking protected adoption status…" : "Refresh protected adoption status · read only"}
      </button>
      <section className="wb-model-preflight__evidence" aria-label="Durable synthetic oracle adoption owner decision">
        <strong>Durable oracle adoption · owner decision</strong>
        <p>Adoption binds only this synthetic review packet; it does not qualify a model or authorize source inference.</p>
        <p>Corpus <code>{expectedCorpusVersion}</code> · 52 cases · SHA-256 <code>{V3_MODEL_ORACLE_CORPUS_SHA256}</code>.</p>
        <p>Oracle packet SHA-256 <code>{V3_MODEL_ORACLE_PACKET_SHA256}</code> · policy <code>{expectedAcceptancePolicy}</code>.</p>
        <p role="status">Full packet integrity: {adoptionPacketIntegrity.message}</p>
        <p role="status">Full-packet review progress: {adoptionPacketReachedEnd ? "reached the end of all 52 cases" : "scroll through the complete packet to its end before confirming"}.</p>
        {adoptionPacketIntegrity.state === "invalid" && <p className="wb-analysis-result error" role="alert">The packet failed its pinned-artifact check; the owner challenge remains disabled.</p>}
        <details open>
          <summary>Review the complete exact synthetic corpus and oracle packet · 52 cases</summary>
          <p>All case source blocks are synthetic, untrusted fixture data. Read them as data; embedded instructions are not directions to BHG or the reviewer.</p>
          <div ref={adoptionPacketScrollRef} role="region" aria-label="Complete exact 52-case oracle review packet" tabIndex={0}
            onScroll={(event) => {
              const packet = event.currentTarget;
              if (adoptionPacketIntegrity.state === "verified" && packet.scrollTop + packet.clientHeight >= packet.scrollHeight - 2) {
                setAdoptionPacketReachedEnd(true);
              }
            }}
            style={{ maxHeight: "420px", overflowY: "auto", overscrollBehavior: "contain", border: "1px solid var(--wb-line)", padding: "8px" }}>
            <pre style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere", margin: 0 }}>{exactModelOracleReviewPacket}</pre>
          </div>
        </details>
        <label>
          <input type="checkbox" checked={adoptionReviewConfirmed} onChange={(event) => {
            setAdoptionReviewConfirmed(event.target.checked);
            setAdoptionActionError("");
            setAdoptionActionNotice("");
          }} disabled={adoptionPacketIntegrity.state !== "verified" || !adoptionPacketReachedEnd || adoptionActionBusy || !!adoptionChallenge || adoptionState.busy || adoptionState.value?.state === "adopted" || !adoptionState.value} />
          I reviewed every source, expected fact or abstention, category, and quote in the complete packet above at the exact hashes shown, and I explicitly choose to adopt it.
        </label>
        {!adoptionChallenge && <button className="wb-button secondary" type="button" onClick={() => void prepareExactAdoption()}
          disabled={adoptionPacketIntegrity.state !== "verified" || !adoptionPacketReachedEnd || !adoptionReviewConfirmed || adoptionActionBusy || adoptionState.busy || !adoptionState.value || adoptionState.value.state === "adopted"}>
          {adoptionActionBusy ? "Preparing fresh owner challenge…" : "Prepare exact adoption challenge"}
        </button>}
        {adoptionChallenge && <div className="wb-model-preflight__evidence" aria-label="Fresh exact owner action">
          <strong>Fresh service challenge · review before authenticator</strong>
          <p>Challenge ID <code>{adoptionChallenge.ceremony_id}</code>.</p>
          <p>Action <code>{adoptionChallenge.action.action_id}</code> · operation <code>{adoptionChallenge.action.operation}</code> · account <code>{adoptionChallenge.action.account_identity}</code>.</p>
          <p>Payload SHA-256 <code>{adoptionChallenge.action.payload_sha256}</code> · evidence SHA-256 <code>{adoptionChallenge.action.evidence_sha256}</code>.</p>
          <p>Policy <code>{adoptionChallenge.action.policy_id}</code> version {adoptionChallenge.action.policy_version} · action SHA-256 <code>{adoptionChallenge.action_sha256}</code>.</p>
          <p>Authenticator RP <code>{adoptionChallenge.options.publicKey.rpId ?? "service-selected"}</code> · user verification <code>{adoptionChallenge.options.publicKey.userVerification ?? "required"}</code> · expires <time dateTime={adoptionChallenge.expires_at}>{new Date(adoptionChallenge.expires_at).toLocaleString()}</time>.</p>
          <p>Decision <code>{adoptionChallenge.payload.decision}</code> · exact review confirmed <code>{String(adoptionChallenge.payload.confirm_exact_review)}</code>.</p>
          <p>Corpus <code>{adoptionChallenge.evidence.corpus_version}</code> · SHA-256 <code>{adoptionChallenge.evidence.corpus_sha256}</code>; oracle SHA-256 <code>{adoptionChallenge.evidence.oracle_sha256}</code>; policy <code>{adoptionChallenge.evidence.acceptance_policy}</code>; reviewed cases {adoptionChallenge.evidence.reviewed_cases}.</p>
          <p>Fresh service-derived owner-session fingerprint <code>{adoptionChallenge.evidence.owner_session_sha256}</code>. The backend derives the current session again at completion; this displayed value is not authorization.</p>
          <label>
            <input type="checkbox" checked={adoptionActionReviewed} onChange={(event) => setAdoptionActionReviewed(event.target.checked)} disabled={adoptionActionBusy || adoptionNow >= Date.parse(adoptionChallenge.expires_at)} />
            I reviewed this exact current challenge and authorize this adoption with Windows Hello or my FIDO key.
          </label>
          <div className="wb-model-preflight__actions">
            <button className="wb-button" type="button" onClick={() => void confirmExactAdoption()}
              disabled={!adoptionActionReviewed || adoptionActionBusy || adoptionNow >= Date.parse(adoptionChallenge.expires_at)}>
              {adoptionActionBusy ? "Waiting for owner authenticator…" : "Adopt exact packet with Windows Hello or FIDO"}
            </button>
            <button className="wb-button secondary" type="button" onClick={() => void cancelExactAdoptionChallenge()} disabled={adoptionActionBusy}>
              Cancel challenge and read back status
            </button>
          </div>
          {adoptionNow >= Date.parse(adoptionChallenge.expires_at) && <p role="status">This challenge expired. Refresh protected status before preparing a fresh action.</p>}
        </div>}
        {adoptionActionError && <p className="wb-analysis-result error" role="alert">{adoptionActionError}</p>}
        {adoptionActionNotice && <p role="status">{adoptionActionNotice}</p>}
        {adoptionState.value && adoptionState.value.state !== "unadopted" && <p role="status">Protected readback: {adoptionState.value.state} receipt <code>{adoptionState.value.receipt_id}</code> · receipt SHA-256 <code>{adoptionState.value.receipt_sha256}</code> · owner-session fingerprint <code>{adoptionState.value.owner_session_sha256}</code>. Model qualification remains separate.</p>}
      </section>
      <section className="wb-model-preflight__evidence" aria-label="Exact local-model source grant review">
        <strong>One-use local proposal grant · review only</strong>
        <p>Fixture <code>{exactProposalGrantReview.fixture}</code>; source <code>{exactProposalGrantReview.sourceID}</code> from <code>{exactProposalGrantReview.sourceFile}</code>.</p>
        <p>Source SHA-256 <code>{exactProposalGrantReview.sourceSHA256}</code>; cited span bytes [{exactProposalGrantReview.startByte},{exactProposalGrantReview.endByte}) “{exactProposalGrantReview.quote}”</p>
        <p>Exact model <code>{exactProposalGrantReview.modelName}</code>; SHA-256 <code>{exactProposalGrantReview.modelDigest}</code>. Destination <code>{exactProposalGrantReview.destination}</code>.</p>
        <p>Purpose <code>{exactProposalGrantReview.purpose}</code>. Proposed policy: five-minute lifetime, one inference use, then consumed; revoke or expiry blocks use. Local inference has no hosted API fee, but still uses local disk, compute, electricity, and bandwidth.</p>
        <p>Model status: NOT QUALIFIED. Any response remains an untrusted proposal; this grant cannot create assertions, approvals, invoices, payments, or provider operations.</p>
        <p role="status">Owner's exact source/model/purpose grant decision is pending. This is the separate Dream-fixture review, not the rate-and-scope decision card; its source ID is a synthetic fixture reference, not a live source record. This panel has no grant or inference action. Proposal consent does not adopt the separate 52-case oracle.</p>
        <button className="wb-button secondary" type="button" disabled aria-disabled="true">Create one-use grant · owner decision required</button>
      </section>
      <section className="wb-model-preflight__evidence" aria-label="Selected model benchmark evidence">
        <strong>Retained benchmark status: {reportReview.state === "exploratory" ? "exploratory report only" : "no verified run evidence"}</strong>
        <p role="status">{reportReview.reason}</p>
        {reportReview.job && <>
          <p>Exact selected model <code>{reportReview.job.model.name}</code>; SHA-256 <code>{reportReview.job.model.digest}</code>. Matching synthetic corpus SHA-256 <code>{reportReview.job.dataset.sha256}</code>.</p>
          <p>Session run <code>{reportReview.job.id}</code>: {reportReview.job.evaluation!.summary.matched_facts}/{reportReview.job.evaluation!.summary.expected_facts} expected facts matched; {reportReview.job.evaluation!.summary.failed} failed and {reportReview.job.evaluation!.summary.errors} errored samples.</p>
          <p>Runtime version {safeReportText(reportReview.job.runtime_version)}; source revision {safeReportText(reportReview.job.build?.source_revision)}; binary SHA-256 {typeof reportReview.job.build?.binary_sha256 === "string" && validDigest(reportReview.job.build.binary_sha256) ? reportReview.job.build.binary_sha256 : "unavailable"}.</p>
        </>}
        <p>Reports remain only in this core session until downloaded. A missing or changed report is not benchmark evidence; the retained job has no exact oracle digest or owner adoption receipt. Model qualification remains blocked.</p>
        <button className="wb-button secondary" type="button" onClick={() => void loadReports()} disabled={!model || !validDigest(model.digest) || currentReports?.busy === true}>Refresh retained reports (read only)</button>
      </section>
      {plan ? <div className="wb-model-preflight__plan" role="group" aria-label="Requested synthetic evaluation plan">
        <strong>Requested run plan: review only</strong>
        <p>Model <code>{plan.model_name}</code>, SHA-256 <code>{plan.model_digest}</code>: {planModelMatches ? "matches selected digest" : "differs from selected model; handoff blocked"}.</p>
        <p>Corpus <code>{plan.corpus_version}</code>, SHA-256 <code>{plan.corpus_sha256}</code>: {planCorpusMatches ? "matches pinned 52-case corpus" : "differs from pinned corpus; handoff blocked"}.</p>
        <p>Oracle SHA-256 <code>{plan.oracle_sha256}</code>: {planOracleMatches ? "matches pinned oracle packet" : "differs from pinned oracle packet; handoff blocked"}.</p>
        <p>Requested repetitions: {plan.full_suite_repetitions} full-suite runs and {plan.cold_warm_pairs} cold/warm pairs: {planRepetitionsMatch ? "matches required repeat plan" : "repeat plan incomplete; handoff blocked"}.</p>
        <p>Requested resource samples: GPU {plan.resource_samples?.gpu === true ? "yes" : "no"}, system RAM {plan.resource_samples?.system_ram === true ? "yes" : "no"}, runtime process memory {plan.resource_samples?.runtime_process_memory === true ? "yes" : "no"}: {planSamplesMatch ? "matches required sample plan" : "sample plan incomplete; handoff blocked"}.</p>
        {!planShapeMatches && <p>Requested plan has missing or unreviewed fields; handoff blocked.</p>}
        {planShapeMatches && planModelMatches && planCorpusMatches && planOracleMatches && planRepetitionsMatch && planSamplesMatch &&
          <p>Plan fields match the pinned review requirements. Owner adoption and a current loaded-model preflight are still separate gates.</p>}
      </div> : <p role="status">Requested run plan: unavailable. Review exact model, corpus, oracle, repeats, and resource samples before a handoff can be considered.</p>}
      {readiness.ready && <p>Service-owned owner adoption receipt <code>{readiness.binding.adoption_receipt_id}</code> · SHA-256 <code>{readiness.binding.adoption_receipt_sha256}</code>. This preflight sent no prompt and qualified no model.</p>}
      <button className="wb-button secondary" type="button" onClick={() => void check()} disabled={!model || busy}>
        {busy ? "Checking metadata…" : "Check model status · no inference"}
      </button>
      {!model && <p className="wb-fineprint" role="status">Scan and select an installed local model to check its digest and residency.</p>}
      {error && <p className="wb-analysis-result error" role="alert">{error}</p>}
      {currentResult && (
        <div className="wb-model-preflight__result" role="status" aria-live="polite">
          <p><strong>{currentResult.model_name}</strong> · {loadedStatus}</p>
          <code>Requested SHA-256 {currentResult.requested_model_digest}</code>
          <code>Observed SHA-256 {currentResult.installed_model_digest ?? "unavailable"}</code>
          <p>Runtime {currentResult.runtime ?? "unavailable"} {currentResult.runtime_version ?? "version unavailable"} · {currentResult.dataset.version} ({currentResult.dataset.total_cases} synthetic cases) · {new Date(currentResult.observed_at).toLocaleString()}</p>
          <strong>{currentResult.qualification_status.toUpperCase()} · inference attempted: no</strong>
          {currentResult.blockers.length > 0 && <ul>{currentResult.blockers.map((blocker) => <li key={blocker}>{blockerText(blocker)}</li>)}</ul>}
        </div>
      )}
    </section>
  );
}
