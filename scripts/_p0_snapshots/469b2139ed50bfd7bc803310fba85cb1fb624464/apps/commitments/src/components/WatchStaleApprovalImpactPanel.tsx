import { useEffect, useRef, useState } from "react";
import "./watch-stale-approval-impact-panel.css";

export const WATCH_STALE_APPROVAL_IMPACT_MAX_OPERATIONS = 6;
export const WATCH_APPROVAL_READINESS_MAX_AGE_MS = 2 * 60 * 1000;

const operationIDPattern = /^op_[a-f0-9]{32}$/;
const approvalIDPattern = /^apr_[a-f0-9]{32}$/;
const readinessStatuses = new Set(["current", "missing", "expired", "revoked", "stale", "consumed", "mismatched", "unverified"]);
const authorizationStatuses = new Set(["pending", "approved", "revoked", "consumed"]);
const executionStatuses = new Set(["draft", "pending", "may_have_sent", "unknown", "verified", "mismatch", "failed_definitive", "blocked"]);

export type WatchStaleApprovalImpactOperation = {
  operation_id: string;
  authorization_status: string;
  execution_status: string;
};

export type WatchApprovalReadinessStatus = "current" | "missing" | "expired" | "revoked" | "stale" | "consumed" | "mismatched" | "unverified";

export type WatchApprovalReadinessRecord = {
  operation_id: string;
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

export function isCurrentWatchApprovalReadback(requestGeneration: number, currentGeneration: number): boolean {
  return requestGeneration === currentGeneration;
}

export function WatchStaleApprovalImpactRow({
  operation,
  record,
  error,
}: {
  operation: WatchStaleApprovalImpactOperation;
  record?: WatchApprovalReadinessRecord;
  error?: string;
}) {
  return (
    <li>
      <div className="bhg-watch-stale-approval__row-heading">
        <strong><code>{operation.operation_id.slice(0, 16)}...</code></strong>
        <span>{operation.authorization_status} / {operation.execution_status}</span>
      </div>
      <p className="bhg-watch-stale-approval__reuse">Prior approval cannot be reused for this Watch impact review.</p>
      {error && <p className="bhg-watch-stale-approval__error" role="alert">{error}</p>}
      {record && <div className="bhg-watch-stale-approval__readback" role={record.current ? "status" : "alert"}>
        <strong>Readback: {record.freshness === "stale" ? "stale" : record.status.replaceAll("_", " ")}</strong>
        {record.blockers.length > 0 && <ul>{record.blockers.map((blocker, index) => <li key={`${operation.operation_id}-blocker-${index}`}>{blocker}</li>)}</ul>}
        {record.current && <p>The service read this approval as current, but that does not resolve a potential source impact. Obtain fresh exact review before any new approval.</p>}
      </div>}
    </li>
  );
}

export function validateWatchApprovalReadiness(
  operationID: string,
  body: unknown,
  now = Date.now(),
): WatchApprovalReadinessRecord {
  if (!operationIDPattern.test(operationID) || !isRecord(body) ||
    !hasExactKeys(body,
      ["operation_id", "status", "current", "owner_proof_verified", "checked_at", "blockers", "read_only", "provider_writes_enabled"],
      ["approval_id", "approved_at", "expires_at"]) ||
    body.operation_id !== operationID || typeof body.status !== "string" || !readinessStatuses.has(body.status) ||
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
  try {
    const body: unknown = await response.json();
    if (response.ok) return body;
  } catch {
    throw new Error("Approval readiness returned malformed data; the previous approval remains unusable.");
  }
  if (response.status === 401 || response.status === 403) {
    throw new Error("Owner verification did not pass; prior approval remains unusable.");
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
  operations,
  complete,
  omittedCount = 0,
  fetcher,
}: {
  impactRevision: string;
  operations: readonly WatchStaleApprovalImpactOperation[];
  complete: boolean;
  omittedCount?: number;
  fetcher?: typeof fetch;
}) {
  const [state, setState] = useState<PanelState>({ revisionKey: "", busy: false, records: {}, errors: {} });
  const generation = useRef(0);
  const inFlight = useRef(false);
  let safeOperations: WatchStaleApprovalImpactOperation[] = [];
  let inputError = "";
  try {
    safeOperations = validateWatchStaleApprovalImpactOperations(operations);
    if (typeof impactRevision !== "string" || impactRevision.length < 1 || impactRevision.length > 512 || /[\u0000-\u001f\u007f]/.test(impactRevision)) {
      throw new Error("The Watch impact revision is missing or malformed.");
    }
    if (!Number.isInteger(omittedCount) || omittedCount < 0 || omittedCount > 100) {
      throw new Error("The Watch omitted-operation count is invalid.");
    }
    if (typeof complete !== "boolean") throw new Error("The Watch impact completeness state is malformed.");
  } catch (cause) {
    inputError = cause instanceof Error ? cause.message : "The Watch operation list is invalid.";
  }

  const operationKey = safeOperations.map((operation) =>
    `${operation.operation_id}:${operation.authorization_status}:${operation.execution_status}`).join("|");
  const currentRevisionKey = panelRevisionKey(
    typeof impactRevision === "string" ? impactRevision : "invalid",
    operationKey,
    complete,
    omittedCount,
  );
  const currentState: PanelState = state.revisionKey === currentRevisionKey
    ? state
    : { revisionKey: currentRevisionKey, busy: false, records: {}, errors: {} };

  useEffect(() => {
    generation.current += 1;
    inFlight.current = false;
    setState({ revisionKey: currentRevisionKey, busy: false, records: {}, errors: {} });
  }, [currentRevisionKey]);

  useEffect(() => () => { generation.current += 1; inFlight.current = false; }, []);

  async function readCurrentReadiness() {
    if (inFlight.current || currentState.busy || inputError || safeOperations.length === 0) return;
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
    if (!isCurrentWatchApprovalReadback(requestGeneration, generation.current)) return;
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
    <section className="bhg-watch-stale-approval" aria-labelledby="watch-stale-approval-title">
      <header className="bhg-watch-stale-approval__header">
        <div><p className="bhg-watch-stale-approval__eyebrow">F20 / APPROVAL IMPACT CHECK</p><h3 id="watch-stale-approval-title">Verify affected approval status</h3></div>
        <span>Read only</span>
      </header>
      <p className="bhg-watch-stale-approval__notice">A changed source may affect these saved operations. Do not reuse an older approval. This panel only re-reads approval status; it cannot approve, send, dispatch, or change an operation. A status marked current does not clear the Watch impact or remove the need for fresh exact review.</p>
      {inputError && <p className="bhg-watch-stale-approval__error" role="alert">{inputError}</p>}
      {!complete || omittedCount > 0 ? <p className="bhg-watch-stale-approval__partial" role="status">The Watch impact list is incomplete. {omittedCount > 0 ? `${omittedCount} operations were omitted.` : "Some impact references were not verified."} Omitted operations are not unaffected.</p> : null}
      {safeOperations.length === 0 && !inputError ? <p className="bhg-watch-stale-approval__empty">No impacted operation references were returned for this source pair.</p> : null}
      <button type="button" onClick={() => void readCurrentReadiness()} disabled={currentState.busy || Boolean(inputError) || safeOperations.length === 0}>
        {currentState.busy ? "Reading exact approval status..." : "Read approval status for listed operations"}
      </button>
      {safeOperations.length > 0 && <ul className="bhg-watch-stale-approval__rows">
        {safeOperations.map((operation) => (
          <WatchStaleApprovalImpactRow
            key={operation.operation_id}
            operation={operation}
            record={currentState.records[operation.operation_id]}
            error={currentState.errors[operation.operation_id]}
          />
        ))}
      </ul>}
      <p className="bhg-watch-stale-approval__boundary">Operation IDs are shortened for display. No source text, quotes, recipient data, account details, payloads, or approval credentials are loaded or shown.</p>
    </section>
  );
}
