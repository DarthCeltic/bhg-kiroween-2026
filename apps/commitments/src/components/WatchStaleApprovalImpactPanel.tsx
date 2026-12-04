import { useEffect, useId, useRef, useState } from "react";
import "./watch-stale-approval-impact-panel.css";

export const WATCH_STALE_APPROVAL_IMPACT_MAX_OPERATIONS = 6;
export const WATCH_APPROVAL_READINESS_MAX_AGE_MS = 2 * 60 * 1000;
export const WATCH_STALE_APPROVAL_IMPACT_MAX_EVIDENCE_ROWS = 32;

const watchImpactBasis = "changed snapshot digest and current owner-declared predecessor paths; this is a potential-impact list, not a semantic judgment";

const operationIDPattern = /^op_[a-f0-9]{32}$/;
const approvalIDPattern = /^apr_[a-f0-9]{32}$/;
const readinessStatuses = new Set(["current", "missing", "expired", "revoked", "stale", "consumed", "mismatched", "unverified"]);
const authorizationStatuses = new Set(["pending", "approved", "revoked", "consumed"]);
const executionStatuses = new Set(["draft", "pending", "may_have_sent", "unknown", "verified", "mismatch", "failed_definitive", "blocked"]);
const ownerVerificationDenials = new Set([
  "sensitive owner actions are unavailable until same-user process isolation and OS-backed user verification are qualified",
  "sensitive owner action could not be verified",
]);
const approvalHistoryIntegrityDenial = "the execution ledger or owner-proof history failed integrity verification";

export type WatchStaleApprovalImpactOperation = {
  operation_id: string;
  authorization_status: string;
  execution_status: string;
};

export type WatchApprovalReadinessStatus = "current" | "missing" | "expired" | "revoked" | "stale" | "consumed" | "mismatched" | "unverified";

export type WatchApprovalReadinessRecord = {
  operation_id: string;
  account_reference: string;
  status: WatchApprovalReadinessStatus;
  current: boolean;
  owner_proof_verified: boolean;
  approval_id?: string;
  approved_at?: string;
  expires_at?: string;
  checked_at: string;
  blockers: string[];
  read_only: true;
  provider_writes_enabled: false;
  freshness: "fresh" | "stale";
};

export type WatchImpactSourcePair = {
  baseline: { id: string; sha256: string };
  comparison: { id: string; sha256: string };
};

export type WatchImpactEvidenceReference = {
  assertion_id: string;
  assertion_version: number;
  current_version: number;
  current_version_match: boolean;
  current_source_match: boolean;
  source_id: string;
  source_sha256: string;
};

export type WatchImpactOperationReference = WatchStaleApprovalImpactOperation & {
  evidence: WatchImpactEvidenceReference[];
};

export type WatchImpactAssertionReference = {
  assertion_id: string;
  version: number;
  source_id: string;
  source_sha256: string;
  path: string[];
};

export type WatchStaleApprovalImpactPreview = WatchImpactSourcePair & {
  selection_key?: string; // Workbench-only selection/lineage revision; never rendered.
  comparison_lineage_status: "declared" | "not_declared" | "unassessable";
  comparison_path?: string[];
  impact_basis: string;
  content_status: "changed";
  complete: boolean;
  lineage_verified: false;
  semantic_impact_assessed: false;
  source_text_included: false;
  provider_writes_enabled: false;
  proposal_only: true;
  affected_assertions: WatchImpactAssertionReference[];
  affected_operations: WatchImpactOperationReference[];
};

export type ValidatedWatchStaleApprovalImpactPreview = {
  revision: string;
  comparisonPath: string[];
  comparisonLineageStatus: "declared" | "not_declared" | "unassessable";
  operations: WatchImpactOperationReference[];
};

type ReadOptions = { fetcher?: typeof fetch; now?: number };

type PanelState = {
  revisionKey: string;
  busy: boolean;
  records: Record<string, WatchApprovalReadinessRecord>;
  errors: Record<string, string>;
};

const safeBlockers = new Set([
  "No retained exact-action owner approval exists for this operation.",
  "The retained owner proof is bound to a different action or operation; no approval is considered current.",
  "Ledger or owner-proof integrity verification failed; this operation's approval cannot be considered current.",
  "The execution ledger did not confirm a verified owner-proof history; no approval is considered current.",
  "This approval is tombstoned and cannot authorize the operation.",
  "The approval timestamp is invalid; no exact-action approval is considered current.",
  "The approval expiry is invalid; no exact-action approval is considered current.",
  "The operation is blocked for a reason not recorded as stale evidence; approval currentness cannot be verified.",
  "The operation's prior exact-action approval has been revoked and cannot be reused.",
  "The operation is no longer awaiting this approval; the one-use authorization is not current.",
  "The stored approval does not match the operation's current immutable action binding.",
  "The approval's policy version is no longer current; review and approve a new operation.",
  "The operation's exact owner proof or current evidence could not be verified.",
  "The exact-action owner approval has passed its recorded expiry.",
  "The exact-action gate receipt does not match the verified approval envelope.",
  "The approved source evidence no longer covers the invoice date; this approval is stale.",
  "The current source-evidence versions differ from the approved action; this approval is stale.",
  "A source conflict opened after approval; this approval is stale.",
  "Approved source evidence was superseded; this approval is stale.",
  "A matching pending or failed source blocks the approved operation; this approval is stale.",
  "The source frontier exceeded its verification bound; this approval cannot be current.",
  "The source evidence or its qualification state changed after approval; this approval is stale.",
]);

const sourceDigestPattern = /^[a-f0-9]{64}$/;
const accountReferencePattern = /^acct-[a-f0-9]{16}$/;
const referenceIDPattern = /^[A-Za-z0-9._:-]{1,128}$/;

function validReferencePath(value: unknown, baselineID: string, sourceID: string, minimumLength: number): value is string[] {
  return Array.isArray(value) && value.length >= minimumLength && value.length <= 64 &&
    value[0] === baselineID && value[value.length - 1] === sourceID &&
    value.every((id) => typeof id === "string" && referenceIDPattern.test(id)) &&
    new Set(value).size === value.length;
}

export function parseWatchImpactSourcePair(value: unknown): WatchImpactSourcePair | null {
  if (typeof value !== "string" || value.length < 1 || value.length > 512) return null;
  let parts: unknown;
  try { parts = JSON.parse(value); }
  catch { return null; }
  if (!Array.isArray(parts) || parts.length !== 4 ||
    !parts.every((part) => typeof part === "string") ||
    parts[0].length < 1 || parts[0].length > 128 || parts[2].length < 1 || parts[2].length > 128 ||
    /[\u0000-\u001f\u007f]/.test(parts[0]) || /[\u0000-\u001f\u007f]/.test(parts[2]) ||
    parts[0] === parts[2] || !sourceDigestPattern.test(parts[1]) ||
    !sourceDigestPattern.test(parts[3]) || parts[1] === parts[3]) return null;
  return {
    baseline: { id: parts[0], sha256: parts[1] },
    comparison: { id: parts[2], sha256: parts[3] },
  };
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasExactKeys(value: Record<string, unknown>, required: readonly string[], optional: readonly string[] = []): boolean {
  const allowed = new Set([...required, ...optional]);
  const actual = Object.keys(value);
  return required.every((key) => Object.hasOwn(value, key)) && actual.every((key) => allowed.has(key));
}

function validTimestamp(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/.test(value) &&
    Number.isFinite(Date.parse(value));
}

function panelRevisionKey(impactRevision: string, operationKey: string, complete: boolean, omittedCount: number): string {
  return JSON.stringify([impactRevision, operationKey, complete, omittedCount]);
}

export function validateWatchStaleApprovalImpactOperations(value: unknown): WatchStaleApprovalImpactOperation[] {
  if (!Array.isArray(value) || value.length > WATCH_STALE_APPROVAL_IMPACT_MAX_OPERATIONS) {
    throw new Error(`Review at most ${WATCH_STALE_APPROVAL_IMPACT_MAX_OPERATIONS} exact operation references at a time.`);
  }
  const seen = new Set<string>();
  const operations: WatchStaleApprovalImpactOperation[] = [];
  for (const item of value) {
    if (!isRecord(item) || !hasExactKeys(item, ["operation_id", "authorization_status", "execution_status"]) ||
      typeof item.operation_id !== "string" || !operationIDPattern.test(item.operation_id) ||
      typeof item.authorization_status !== "string" || !authorizationStatuses.has(item.authorization_status) ||
      typeof item.execution_status !== "string" || !executionStatuses.has(item.execution_status) || seen.has(item.operation_id)) {
      throw new Error("The Watch impact list contains a malformed or duplicate operation reference.");
    }
    seen.add(item.operation_id);
    operations.push({
      operation_id: item.operation_id,
      authorization_status: item.authorization_status,
      execution_status: item.execution_status,
    });
  }
  return operations;
}

export function validateWatchStaleApprovalImpactPreview(
  value: unknown,
  pair: WatchImpactSourcePair | null,
  selectedOperations: readonly WatchStaleApprovalImpactOperation[],
  complete: boolean,
  omittedCount: number,
): ValidatedWatchStaleApprovalImpactPreview {
  const malformed = () => new Error("The Watch impact evidence references are unavailable, malformed, or do not match this exact source pair. Refresh impact before reading approval status.");
  if (!pair || !isRecord(value) || !isRecord(value.baseline) || !isRecord(value.comparison) ||
    !hasExactKeys(value.baseline, ["id", "sha256"]) || !hasExactKeys(value.comparison, ["id", "sha256"]) ||
    value.baseline.id !== pair.baseline.id || value.baseline.sha256 !== pair.baseline.sha256 ||
    value.comparison.id !== pair.comparison.id || value.comparison.sha256 !== pair.comparison.sha256 ||
    !referenceIDPattern.test(pair.baseline.id) || !referenceIDPattern.test(pair.comparison.id) ||
    value.content_status !== "changed" || value.complete !== complete ||
    value.lineage_verified !== false || value.semantic_impact_assessed !== false ||
    value.source_text_included !== false || value.provider_writes_enabled !== false || value.proposal_only !== true ||
    value.impact_basis !== watchImpactBasis ||
    !["declared", "not_declared", "unassessable"].includes(String(value.comparison_lineage_status)) ||
    !Array.isArray(value.affected_assertions) || value.affected_assertions.length > 100 ||
    !Array.isArray(value.affected_operations) || value.affected_operations.length > 100 ||
    !Number.isInteger(omittedCount) || omittedCount !== value.affected_operations.length - selectedOperations.length ||
    selectedOperations.length !== Math.min(WATCH_STALE_APPROVAL_IMPACT_MAX_OPERATIONS, value.affected_operations.length)) {
    throw malformed();
  }
  const lineageStatus = value.comparison_lineage_status as ValidatedWatchStaleApprovalImpactPreview["comparisonLineageStatus"];
  if (lineageStatus === "declared"
    ? !validReferencePath(value.comparison_path, pair.baseline.id, pair.comparison.id, 2)
    : (value.comparison_path !== undefined && (!Array.isArray(value.comparison_path) || value.comparison_path.length !== 0))) {
    throw malformed();
  }
  const comparisonPath = lineageStatus === "declared" ? [...value.comparison_path as string[]] : [];
  const assertions = new Map<string, WatchImpactAssertionReference>();
  const normalizedAssertions: WatchImpactAssertionReference[] = [];
  for (const item of value.affected_assertions) {
    if (!isRecord(item) || !hasExactKeys(item,
      ["assertion_id", "version", "source_id", "source_sha256", "path"],
      ["predicate", "quote_status", "potentially_affected"]) ||
      typeof item.assertion_id !== "string" || !referenceIDPattern.test(item.assertion_id) ||
      !Number.isSafeInteger(item.version) || Number(item.version) < 1 ||
      typeof item.source_id !== "string" || !referenceIDPattern.test(item.source_id) ||
      typeof item.source_sha256 !== "string" || !sourceDigestPattern.test(item.source_sha256) ||
      !validReferencePath(item.path, pair.baseline.id, item.source_id, 1) ||
      (item.potentially_affected !== undefined && item.potentially_affected !== true) ||
      assertions.has(item.assertion_id)) throw malformed();
    const assertion = {
      assertion_id: item.assertion_id, version: Number(item.version), source_id: item.source_id,
      source_sha256: item.source_sha256, path: [...item.path],
    };
    assertions.set(assertion.assertion_id, assertion);
    normalizedAssertions.push(assertion);
  }
  const seenOperations = new Set<string>();
  const normalizedOperations: WatchImpactOperationReference[] = [];
  for (const item of value.affected_operations) {
    if (!isRecord(item) || !hasExactKeys(item, ["operation_id", "authorization_status", "execution_status", "evidence"]) ||
      typeof item.operation_id !== "string" || !operationIDPattern.test(item.operation_id) || seenOperations.has(item.operation_id) ||
      typeof item.authorization_status !== "string" || !authorizationStatuses.has(item.authorization_status) ||
      typeof item.execution_status !== "string" || !executionStatuses.has(item.execution_status) ||
      !Array.isArray(item.evidence) || item.evidence.length < 1 ||
      item.evidence.length > WATCH_STALE_APPROVAL_IMPACT_MAX_EVIDENCE_ROWS) throw malformed();
    seenOperations.add(item.operation_id);
    const seenEvidence = new Set<string>();
    const evidence: WatchImpactEvidenceReference[] = [];
    for (const ref of item.evidence) {
      if (!isRecord(ref) || !hasExactKeys(ref, [
        "assertion_id", "assertion_version", "current_version", "current_version_match",
        "current_source_match", "source_id", "source_sha256",
      ]) || typeof ref.assertion_id !== "string" || !referenceIDPattern.test(ref.assertion_id) ||
        !Number.isSafeInteger(ref.assertion_version) || Number(ref.assertion_version) < 1 ||
        !Number.isSafeInteger(ref.current_version) || Number(ref.current_version) < 1 ||
        typeof ref.source_id !== "string" || !referenceIDPattern.test(ref.source_id) ||
        typeof ref.source_sha256 !== "string" || !sourceDigestPattern.test(ref.source_sha256) ||
        typeof ref.current_version_match !== "boolean" || typeof ref.current_source_match !== "boolean" ||
        seenEvidence.has(ref.assertion_id)) throw malformed();
      const current = assertions.get(ref.assertion_id);
      if (!current || ref.current_version !== current.version ||
        ref.current_version_match !== (ref.assertion_version === current.version) ||
        ref.current_source_match !== (ref.source_id === current.source_id && ref.source_sha256 === current.source_sha256)) throw malformed();
      seenEvidence.add(ref.assertion_id);
      evidence.push({
        assertion_id: ref.assertion_id, assertion_version: Number(ref.assertion_version), current_version: Number(ref.current_version),
        current_version_match: ref.current_version_match, current_source_match: ref.current_source_match,
        source_id: ref.source_id, source_sha256: ref.source_sha256,
      });
    }
    normalizedOperations.push({
      operation_id: item.operation_id, authorization_status: item.authorization_status,
      execution_status: item.execution_status, evidence,
    });
  }
  for (let index = 0; index < selectedOperations.length; index++) {
    const selected = selectedOperations[index];
    const retained = normalizedOperations[index];
    if (selected.operation_id !== retained.operation_id ||
      selected.authorization_status !== retained.authorization_status ||
      selected.execution_status !== retained.execution_status) throw malformed();
  }
  return {
    revision: JSON.stringify([
      pair.baseline, pair.comparison, lineageStatus, comparisonPath, watchImpactBasis,
      normalizedAssertions, normalizedOperations, complete, omittedCount,
    ]),
    comparisonPath, comparisonLineageStatus: lineageStatus,
    operations: normalizedOperations.slice(0, selectedOperations.length),
  };
}

export function isCurrentWatchApprovalReadback(requestGeneration: number, currentGeneration: number): boolean {
  return requestGeneration === currentGeneration;
}

export function WatchStaleApprovalImpactRow({
  operation,
  evidence,
  record,
  error,
  now = Date.now(),
}: {
  operation: WatchStaleApprovalImpactOperation;
  evidence?: readonly WatchImpactEvidenceReference[];
  record?: WatchApprovalReadinessRecord;
  error?: string;
  now?: number;
}) {
  const operationReadbackConflict = Boolean(record && (record.operation_id !== operation.operation_id ||
    (record.current && (operation.authorization_status !== "approved" ||
      (operation.execution_status !== "draft" && operation.execution_status !== "pending")))));
  const evidenceReadbackConflict = Boolean(record?.current && !operationReadbackConflict && evidence?.some((ref) =>
    !ref.current_version_match || !ref.current_source_match));
  const readbackConflict = operationReadbackConflict || evidenceReadbackConflict;
  const safeRecord = readbackConflict || !record ? undefined : watchApprovalReadbackForDisplay(record, now);
  const approvalGuidance = evidenceReadbackConflict
    ? "The exact impact evidence and approval readback disagree. Refresh impact and re-read exact approval status; no prior approval can be used from this review. This conflict does not itself revoke the approval."
    : readbackConflict
    ? "The saved operation activity and approval readback disagree. Refresh activity and re-read exact approval status; no prior approval can be used from this review."
    : safeRecord?.current
    ? "Watch impact remains unresolved. The ledger readback says current; the Watch alert alone did not invalidate this approval. Review the changed source before relying on it."
    : safeRecord
      ? "Prior approval cannot be reused: the exact ledger readback reports it is not current."
      : operation.authorization_status !== "approved"
        ? "Prior approval cannot be reused: the operation activity does not report an active approval. Read exact ledger status to confirm why; the Watch alert alone did not change it."
        : "Approval status has not been reread. The Watch impact is provisional; the alert alone did not invalidate any approval. Read exact ledger status before relying on it.";
  return (
    <li>
      <div className="bhg-watch-stale-approval__row-heading">
        <strong><code>{operation.operation_id.slice(0, 16)}...</code></strong>
        <span>{operation.authorization_status} / {operation.execution_status}</span>
      </div>
      <p className="bhg-watch-stale-approval__reuse" role={readbackConflict ? "alert" : undefined}>{approvalGuidance}</p>
      {evidence && <details>
        <summary>Exact impact evidence references · {evidence.length}</summary>
        <ul>{evidence.map((ref) => <li key={ref.assertion_id}>
          Assertion <code>{ref.assertion_id}</code> v{ref.assertion_version} · current v{ref.current_version} ·
          {ref.current_version_match ? " version matches" : " version differs"} · source <code>{ref.source_id}</code> ·
          source SHA-256 <code>{ref.source_sha256.slice(0, 12)}</code> ·
          {ref.current_source_match ? " source matches" : " source differs"}
        </li>)}</ul>
      </details>}
      {error && <p className="bhg-watch-stale-approval__error" role="alert">{error}</p>}
      {safeRecord && <div className="bhg-watch-stale-approval__readback" role={safeRecord.current ? "status" : "alert"}>
        <strong>Readback: {safeRecord.freshness === "stale" ? "stale" : safeRecord.status.replaceAll("_", " ")}</strong>
        {safeRecord.blockers.length > 0 && <ul>{safeRecord.blockers.map((blocker, index) => <li key={`${operation.operation_id}-blocker-${index}`}>{blocker}</li>)}</ul>}
        {safeRecord.status === "missing" && <p>This operation needs its own fresh exact-action owner approval. An older operation's approval cannot transfer to it.</p>}
        {safeRecord.current && <p>The service read this approval as current. The Watch alert has not changed its authority; source impact still needs review before further action.</p>}
      </div>}
    </li>
  );
}

function watchApprovalReadbackDeadline(record: WatchApprovalReadinessRecord): number | null {
  if (!record.current || record.freshness !== "fresh" || !record.expires_at) return null;
  const checkedAt = Date.parse(record.checked_at);
  const expiresAt = Date.parse(record.expires_at);
  return Number.isFinite(checkedAt) && Number.isFinite(expiresAt)
    ? Math.min(checkedAt + WATCH_APPROVAL_READINESS_MAX_AGE_MS, expiresAt) : null;
}

function watchApprovalReadbackForDisplay(record: WatchApprovalReadinessRecord, now: number): WatchApprovalReadinessRecord {
  if (!record.current) return record;
  const deadline = watchApprovalReadbackDeadline(record);
  if (deadline !== null && Number.isFinite(now) && now < deadline) return record;
  return {
    operation_id: record.operation_id,
    account_reference: record.account_reference,
    status: "unverified",
    current: false,
    owner_proof_verified: false,
    checked_at: record.checked_at,
    blockers: ["This approval readback aged or its recorded expiry passed. Refresh exact approval status before relying on it."],
    read_only: true,
    provider_writes_enabled: false,
    freshness: "stale",
  };
}

export function validateWatchApprovalReadiness(
  operationID: string,
  body: unknown,
  now = Date.now(),
): WatchApprovalReadinessRecord {
  if (!operationIDPattern.test(operationID) || !isRecord(body) ||
    !hasExactKeys(body,
      ["operation_id", "account_reference", "status", "current", "owner_proof_verified", "checked_at", "blockers", "read_only", "provider_writes_enabled"],
      ["approval_id", "approved_at", "expires_at"]) ||
    body.operation_id !== operationID || typeof body.account_reference !== "string" ||
    !accountReferencePattern.test(body.account_reference) ||
    typeof body.status !== "string" || !readinessStatuses.has(body.status) ||
    typeof body.current !== "boolean" || body.current !== (body.status === "current") ||
    typeof body.owner_proof_verified !== "boolean" || !validTimestamp(body.checked_at) ||
    !Array.isArray(body.blockers) || body.blockers.length > 8 ||
    !body.blockers.every((blocker) => typeof blocker === "string" && safeBlockers.has(blocker)) ||
    body.read_only !== true || body.provider_writes_enabled !== false ||
    (body.approval_id !== undefined && (typeof body.approval_id !== "string" || !approvalIDPattern.test(body.approval_id))) ||
    (body.approved_at !== undefined && !validTimestamp(body.approved_at)) ||
    (body.expires_at !== undefined && !validTimestamp(body.expires_at))) {
    throw new Error("The approval readback is malformed, mismatched, or not read-only.");
  }

  if (body.current && (!body.owner_proof_verified || typeof body.approval_id !== "string" ||
    typeof body.approved_at !== "string" || typeof body.expires_at !== "string" || body.blockers.length !== 0)) {
    throw new Error("The approval readback contradicts its current status; no prior approval can be reused.");
  }
  if (!body.current && body.blockers.length === 0) {
    throw new Error("The approval readback omitted its blocker; no prior approval can be reused.");
  }

  const checkedAt = Date.parse(body.checked_at);
  const freshness: WatchApprovalReadinessRecord["freshness"] = Number.isFinite(checkedAt) &&
    checkedAt <= now + 30_000 && now - checkedAt <= WATCH_APPROVAL_READINESS_MAX_AGE_MS ? "fresh" : "stale";
  if (freshness === "stale") {
    return {
      operation_id: operationID,
      account_reference: body.account_reference,
      status: "unverified",
      current: false,
      owner_proof_verified: false,
      checked_at: body.checked_at,
      blockers: ["The approval readback is stale; refresh it before relying on its status."],
      read_only: true,
      provider_writes_enabled: false,
      freshness,
    };
  }

  if (body.current) {
    const approvedAt = Date.parse(body.approved_at as string);
    const expiresAt = Date.parse(body.expires_at as string);
    if (approvedAt > checkedAt || expiresAt <= approvedAt) {
      throw new Error("The approval readback has contradictory approval times; no prior approval can be reused.");
    }
    if (expiresAt <= now) {
      return {
        operation_id: operationID,
        account_reference: body.account_reference,
        status: "expired",
        current: false,
        owner_proof_verified: body.owner_proof_verified,
        approval_id: body.approval_id as string,
        approved_at: body.approved_at as string,
        expires_at: body.expires_at as string,
        checked_at: body.checked_at,
        blockers: ["The exact-action owner approval has passed its recorded expiry."],
        read_only: true,
        provider_writes_enabled: false,
        freshness,
      };
    }
  }

  return {
    operation_id: operationID,
    account_reference: body.account_reference,
    status: body.status as WatchApprovalReadinessStatus,
    current: body.current,
    owner_proof_verified: body.owner_proof_verified,
    ...(body.approval_id === undefined ? {} : { approval_id: body.approval_id as string }),
    ...(body.approved_at === undefined ? {} : { approved_at: body.approved_at as string }),
    ...(body.expires_at === undefined ? {} : { expires_at: body.expires_at as string }),
    checked_at: body.checked_at,
    blockers: body.blockers as string[],
    read_only: true,
    provider_writes_enabled: false,
    freshness,
  };
}

async function readJSON(response: Response): Promise<unknown> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new Error("Approval readiness returned malformed data; the previous approval remains unusable.");
  }
  if (response.ok) return body;
  if (response.status === 401 || response.status === 403) {
    throw new Error("Owner verification did not pass; prior approval remains unusable.");
  }
  if (response.status === 409 && isRecord(body) && typeof body.error === "string" && ownerVerificationDenials.has(body.error)) {
    throw new Error("Owner verification is required before approval status can be checked; prior approval remains unusable.");
  }
  if (response.status === 409 && isRecord(body) && body.error === approvalHistoryIntegrityDenial) {
    throw new Error("Approval history integrity could not be verified. Do not rely on prior approval; ask engineering to review the local ledger.");
  }
  if (response.status === 404) {
    throw new Error("This operation has no readable exact-approval record; prior approval remains unusable.");
  }
  if (response.status === 409) {
    throw new Error("Approval readiness could not be verified because operation or ledger state conflicts; prior approval remains unusable.");
  }
  throw new Error("Approval readiness is unavailable; prior approval remains unusable.");
}

export async function requestWatchApprovalReadiness(
  operationID: string,
  options: ReadOptions = {},
): Promise<WatchApprovalReadinessRecord> {
  if (!operationIDPattern.test(operationID)) throw new Error("The operation ID is invalid.");
  const response = await (options.fetcher ?? fetch)(
    `/api/v1/execution/operations/${encodeURIComponent(operationID)}/approval-readiness`,
    { method: "GET", credentials: "same-origin", cache: "no-store" },
  );
  return validateWatchApprovalReadiness(operationID, await readJSON(response), options.now ?? Date.now());
}

export default function WatchStaleApprovalImpactPanel({
  impactRevision,
  impactPreview,
  operations,
  complete,
  omittedCount = 0,
  fetcher,
}: {
  impactRevision: string;
  impactPreview?: WatchStaleApprovalImpactPreview;
  operations: readonly WatchStaleApprovalImpactOperation[];
  complete: boolean;
  omittedCount?: number;
  fetcher?: typeof fetch;
}) {
  const titleID = useId();
  const [state, setState] = useState<PanelState>({ revisionKey: "", busy: false, records: {}, errors: {} });
  const [, setClockRevision] = useState(0);
  const generation = useRef(0);
  const inFlight = useRef(false);
  let safeOperations: WatchStaleApprovalImpactOperation[] = [];
  let safeImpact: ValidatedWatchStaleApprovalImpactPreview | null = null;
  let inputError = "";
  const sourcePair = parseWatchImpactSourcePair(impactRevision);
  try {
    safeOperations = validateWatchStaleApprovalImpactOperations(operations);
    if (!sourcePair) {
      throw new Error("The exact changed Watch source pair is missing or malformed. Refresh impact before reading approval status.");
    }
    if (!Number.isInteger(omittedCount) || omittedCount < 0 || omittedCount > 100) {
      throw new Error("The Watch omitted-operation count is invalid.");
    }
    if (typeof complete !== "boolean") throw new Error("The Watch impact completeness state is malformed.");
    safeImpact = validateWatchStaleApprovalImpactPreview(impactPreview, sourcePair, safeOperations, complete, omittedCount);
  } catch (cause) {
    inputError = cause instanceof Error ? cause.message : "The Watch operation list is invalid.";
    safeOperations = [];
  }
  const reviewReady = safeImpact !== null && complete && omittedCount === 0;

  const operationKey = safeOperations.map((operation) =>
    `${operation.operation_id}:${operation.authorization_status}:${operation.execution_status}`).join("|");
  const revisionInput = panelRevisionKey(
    safeImpact?.revision ?? "invalid",
    operationKey,
    complete,
    omittedCount,
  );
  const priorRevisionInput = useRef(revisionInput);
  const revisionEpoch = useRef(0);
  if (priorRevisionInput.current !== revisionInput) {
    priorRevisionInput.current = revisionInput;
    revisionEpoch.current += 1;
    generation.current += 1;
    inFlight.current = false;
  }
  // A-B-A impact snapshots must not revive an earlier approval readback.
  const currentRevisionKey = JSON.stringify([revisionInput, revisionEpoch.current]);
  const currentRevision = useRef(currentRevisionKey);
  currentRevision.current = currentRevisionKey;
  const currentState: PanelState = state.revisionKey === currentRevisionKey
    ? state
    : { revisionKey: currentRevisionKey, busy: false, records: {}, errors: {} };
  const currentTime = Date.now();
  const nextReadbackDeadline = Object.values(currentState.records).reduce<number | null>((next, record) => {
    const deadline = watchApprovalReadbackDeadline(record);
    return deadline !== null && deadline > currentTime && (next === null || deadline < next) ? deadline : next;
  }, null);

  useEffect(() => {
    if (nextReadbackDeadline === null) return;
    const timer = setTimeout(() => setClockRevision((revision) => revision + 1),
      Math.max(1, nextReadbackDeadline - Date.now() + 1));
    return () => clearTimeout(timer);
  }, [currentRevisionKey, nextReadbackDeadline]);

  useEffect(() => {
    setState((previous) => previous.revisionKey === currentRevisionKey ? previous
      : { revisionKey: currentRevisionKey, busy: false, records: {}, errors: {} });
  }, [currentRevisionKey]);

  useEffect(() => () => { generation.current += 1; inFlight.current = false; }, []);

  async function readCurrentReadiness() {
    if (currentRevision.current !== currentRevisionKey || inFlight.current || currentState.busy ||
      !reviewReady || inputError || safeOperations.length === 0) return;
    inFlight.current = true;
    const requestGeneration = ++generation.current;
    setState({ revisionKey: currentRevisionKey, busy: true, records: {}, errors: {} });
    const results = await Promise.all(safeOperations.map(async (operation) => {
      try {
        const record = await requestWatchApprovalReadiness(operation.operation_id, { fetcher });
        return { operationID: operation.operation_id, record };
      } catch (cause) {
        return {
          operationID: operation.operation_id,
          error: cause instanceof Error ? cause.message : "Approval readiness is unavailable; prior approval remains unusable.",
        };
      }
    }));
    if (!isCurrentWatchApprovalReadback(requestGeneration, generation.current) ||
      currentRevision.current !== currentRevisionKey) return;
    const nextRecords: Record<string, WatchApprovalReadinessRecord> = {};
    const nextErrors: Record<string, string> = {};
    for (const result of results) {
      if ("record" in result && result.record) nextRecords[result.operationID] = result.record;
      else nextErrors[result.operationID] = result.error;
    }
    inFlight.current = false;
    setState({ revisionKey: currentRevisionKey, busy: false, records: nextRecords, errors: nextErrors });
  }

  return (
    <section className="bhg-watch-stale-approval" aria-labelledby={titleID}>
      <header className="bhg-watch-stale-approval__header">
        <div><p className="bhg-watch-stale-approval__eyebrow">F20 / APPROVAL IMPACT CHECK</p><h3 id={titleID}>Verify affected approval status</h3></div>
        <span>Read only</span>
      </header>
      <p className="bhg-watch-stale-approval__notice">A changed source may affect these saved operations. The alert alone does not hold, revoke, or stale an approval. Read exact ledger status and review affected source evidence before relying on it. Any corrected operation needs its own fresh exact-action owner approval. This panel only re-reads approval status; it cannot approve, send, dispatch, or change an operation. A current status does not clear the Watch impact; review exact source evidence before deciding whether a corrected operation and new approval are needed.</p>
      {safeImpact && sourcePair && <p className="bhg-watch-stale-approval__notice" aria-label="Exact changed source pair">Baseline <code>{sourcePair.baseline.id}</code> · SHA-256 <code>{sourcePair.baseline.sha256.slice(0, 12)}</code> → comparison <code>{sourcePair.comparison.id}</code> · SHA-256 <code>{sourcePair.comparison.sha256.slice(0, 12)}</code>.</p>}
      {safeImpact && <p className="bhg-watch-stale-approval__notice" aria-label="Impact path and basis">Basis: {watchImpactBasis}. {safeImpact.comparisonLineageStatus === "declared"
        ? <>Owner-declared comparison path: {safeImpact.comparisonPath.map((id, index) => <span key={id}>{index > 0 ? " → " : ""}<code>{id}</code></span>)}.</>
        : `Comparison path ${safeImpact.comparisonLineageStatus.replaceAll("_", " ")}; references remain a potential-impact list.`}</p>}
      {inputError && <p className="bhg-watch-stale-approval__error" role="alert">{inputError}</p>}
      {!complete || omittedCount > 0 ? <p className="bhg-watch-stale-approval__partial" role="status">The Watch impact list is incomplete. {omittedCount > 0 ? `${omittedCount} operation${omittedCount === 1 ? " was" : "s were"} omitted.` : "Some impact references were not verified."} Omitted operations are not unaffected. Refresh the exact impact before reviewing approval status.</p> : null}
      {!reviewReady && <p className="bhg-watch-stale-approval__error" role="alert">Do not rely on any prior approval from this panel while impact readback is unavailable or incomplete. Refresh the exact source-pair impact, then read current ledger approval status for each operation before further review. This notice does not revoke an approval.</p>}
      {reviewReady && safeOperations.length === 0 && !inputError ? <p className="bhg-watch-stale-approval__empty">No impacted operation references were returned for this source pair.</p> : null}
      <button type="button" onClick={() => void readCurrentReadiness()} disabled={currentState.busy || !reviewReady || Boolean(inputError) || safeOperations.length === 0}>
        {currentState.busy ? "Reading exact approval status..." : "Read approval status for listed operations"}
      </button>
      {reviewReady && safeOperations.length > 0 && <ul className="bhg-watch-stale-approval__rows">
        {safeOperations.map((operation, index) => (
          <WatchStaleApprovalImpactRow
            key={operation.operation_id}
            operation={operation}
            evidence={safeImpact?.operations[index]?.evidence}
            record={currentState.records[operation.operation_id]}
            error={currentState.errors[operation.operation_id]}
            now={currentTime}
          />
        ))}
      </ul>}
      <p className="bhg-watch-stale-approval__boundary">Operation IDs are shortened for display. No source text, quotes, recipient data, account details, payloads, or approval credentials are loaded or shown.</p>
    </section>
  );
}
