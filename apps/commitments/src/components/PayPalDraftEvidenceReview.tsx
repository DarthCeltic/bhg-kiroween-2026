import { useEffect, useRef, useState } from "react";

export type PayPalDraftEvidenceReference = {
  assertion_id: string;
  version: number;
  predicate: string;
  value: string;
  source_id: string;
  source_name: string;
  source_sha256: string;
  quote: string;
};

export type PayPalDraftLineSupport = {
  line_item_index: number;
  item_name: string;
  owner_reviewed: boolean;
  evidence: Array<{
    assertion_id: string;
    value_marker_status: string;
  }>;
};

export type PayPalDraftEvidenceReviewProps = {
  operationID: string;
  evidence: PayPalDraftEvidenceReference[];
  lineSupport: PayPalDraftLineSupport[];
  // Exact preview.payload.items.length; omission blocks review until the parent supplies it.
  expectedLineCount?: number;
  currentEvidence: PayPalDraftEvidenceReference[];
  approvalReadiness?: unknown;
  approvalReadinessBusy?: boolean;
  approvalReadinessError?: string;
  onRefreshApprovalReadiness?: () => void;
};

export type PayPalDraftApprovalReadinessStatus =
  | "current"
  | "missing"
  | "expired"
  | "revoked"
  | "stale"
  | "consumed"
  | "mismatched"
  | "unverified";

type PayPalDraftApprovalReadiness = {
  operation_id: string;
  status: PayPalDraftApprovalReadinessStatus;
  current: boolean;
  owner_proof_verified: boolean;
  approval_id?: string;
  approved_at?: string;
  expires_at?: string;
  checked_at: string;
  blockers: string[];
  read_only: true;
  provider_writes_enabled: false;
};

const approvalReadinessStatuses = new Set<PayPalDraftApprovalReadinessStatus>([
  "current", "missing", "expired", "revoked", "stale", "consumed", "mismatched", "unverified",
]);
const approvalIDPattern = /^apr_[a-f0-9]{32}$/u;
const approvalReadbackMaxAgeMs = 2 * 60 * 1000;
const approvalReadbackFutureSkewMs = 30 * 1000;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isTimestamp(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/u.test(value) &&
    Number.isFinite(Date.parse(value));
}

function approvalCheckedAt(value: unknown): number | null {
  return isRecord(value) && isTimestamp(value.checked_at) ? Date.parse(value.checked_at) : null;
}

export function validatePayPalDraftApprovalReadiness(
  operationID: string,
  value: unknown,
  now = Date.now(),
): PayPalDraftApprovalReadiness | undefined {
  if (!isRecord(value) || value.operation_id !== operationID || typeof value.status !== "string" ||
    !approvalReadinessStatuses.has(value.status as PayPalDraftApprovalReadinessStatus) ||
    typeof value.current !== "boolean" || value.current !== (value.status === "current") ||
    typeof value.owner_proof_verified !== "boolean" || !isTimestamp(value.checked_at) ||
    !Array.isArray(value.blockers) || value.blockers.length > 8 ||
    !value.blockers.every((blocker) => typeof blocker === "string" && blocker.length > 0 && blocker.length <= 500 && !/[\u0000-\u001f\u007f]/u.test(blocker)) ||
    value.read_only !== true || value.provider_writes_enabled !== false ||
    (value.approval_id !== undefined && (typeof value.approval_id !== "string" || !approvalIDPattern.test(value.approval_id))) ||
    (value.approved_at !== undefined && !isTimestamp(value.approved_at)) ||
    (value.expires_at !== undefined && !isTimestamp(value.expires_at))) {
    return undefined;
  }

  if (value.current && (!value.owner_proof_verified || typeof value.approval_id !== "string" ||
    !isTimestamp(value.approved_at) || !isTimestamp(value.expires_at) || value.blockers.length !== 0)) {
    return undefined;
  }
  if (!value.current && value.blockers.length === 0) return undefined;

  if (value.current) {
    const approvedAt = Date.parse(value.approved_at as string);
    const checkedAt = Date.parse(value.checked_at as string);
    const expiresAt = Date.parse(value.expires_at as string);
    if (approvedAt > checkedAt || expiresAt <= approvedAt) return undefined;
    if (expiresAt <= now) return {
      ...value, status: "expired", current: false,
      blockers: ["The exact-action owner approval passed its recorded expiry. Refresh exact approval status before relying on it."],
    } as PayPalDraftApprovalReadiness;
    if (checkedAt > now + approvalReadbackFutureSkewMs || now - checkedAt >= approvalReadbackMaxAgeMs) return {
      ...value, status: "unverified", current: false, owner_proof_verified: false,
      blockers: ["The approval readback aged. Refresh exact approval status before relying on it."],
    } as PayPalDraftApprovalReadiness;
  }

  return value as PayPalDraftApprovalReadiness;
}

function sameEvidenceVersion(
  preview: PayPalDraftEvidenceReference,
  current: PayPalDraftEvidenceReference | undefined,
): boolean {
  return current !== undefined &&
    preview.assertion_id === current.assertion_id &&
    preview.version === current.version &&
    preview.predicate === current.predicate &&
    preview.value === current.value &&
    preview.source_id === current.source_id &&
    preview.source_name === current.source_name &&
    preview.source_sha256 === current.source_sha256 &&
    preview.quote === current.quote;
}

export function isPayPalDraftEvidenceCurrent(
  evidence: PayPalDraftEvidenceReference[],
  lineSupport: PayPalDraftLineSupport[],
  currentEvidence: PayPalDraftEvidenceReference[],
): boolean {
  if (evidence.length === 0 || lineSupport.length === 0) return false;

  const previewByID = new Map<string, PayPalDraftEvidenceReference>();
  for (const item of evidence) {
    if (!item.assertion_id || !Number.isInteger(item.version) || item.version < 1 ||
      !item.source_id || !/^[0-9a-f]{64}$/iu.test(item.source_sha256) || typeof item.quote !== "string") return false;
    if (previewByID.has(item.assertion_id)) return false;
    previewByID.set(item.assertion_id, item);
  }

  const currentByID = new Map(currentEvidence.map((item) => [item.assertion_id, item]));
  if (currentByID.size !== currentEvidence.length) return false;
  for (const [assertionID, item] of previewByID) {
    if (!sameEvidenceVersion(item, currentByID.get(assertionID))) return false;
  }

  return lineSupport.every((line) => line.evidence.length > 0 &&
    line.evidence.every((support) => previewByID.has(support.assertion_id)));
}

export function PayPalDraftEvidenceReview({
  operationID,
  evidence,
  lineSupport,
  expectedLineCount,
  currentEvidence,
  approvalReadiness: rawApprovalReadiness,
  approvalReadinessBusy = false,
  approvalReadinessError = "",
  onRefreshApprovalReadiness,
}: PayPalDraftEvidenceReviewProps) {
  const [, setClockRevision] = useState(0);
  const evidenceCurrent = isPayPalDraftEvidenceCurrent(evidence, lineSupport, currentEvidence);
  const lineReferencesComplete = typeof expectedLineCount === "number" &&
    Number.isSafeInteger(expectedLineCount) && expectedLineCount >= 1 && expectedLineCount <= 100 &&
    lineSupport.length === expectedLineCount &&
    lineSupport.every((line, index) => line.line_item_index === index);
  const lineReviewComplete = lineReferencesComplete && lineSupport.every((line) =>
    line.owner_reviewed === true && line.evidence.length > 0 &&
    line.evidence.every((item) => item.value_marker_status === "markers_match"));
  const citedAssertionIDs = new Set(evidence.map((item) => item.assertion_id));
  const currentCitedEvidence = currentEvidence.filter((item) => citedAssertionIDs.has(item.assertion_id));
  const reviewKey = JSON.stringify([operationID, evidence, lineSupport, currentCitedEvidence, evidenceCurrent]);
  const checkedAt = approvalCheckedAt(rawApprovalReadiness);
  const approvalReadbackUnavailable = approvalReadinessBusy || approvalReadinessError !== "";
  // Fence during render so an A-B-A source change cannot briefly revive an
  // earlier approval, or let a completed refresh reuse its cached response.
  const readbackFence = useRef({
    reviewKey, observedCheckedAt: checkedAt,
    refreshRequired: approvalReadbackUnavailable, wasUnavailable: approvalReadbackUnavailable,
  });
  if (readbackFence.current.reviewKey !== reviewKey) {
    readbackFence.current = { reviewKey, observedCheckedAt: checkedAt, refreshRequired: true,
      wasUnavailable: approvalReadbackUnavailable };
  } else if (approvalReadbackUnavailable && !readbackFence.current.wasUnavailable) {
    readbackFence.current = { ...readbackFence.current, refreshRequired: true, wasUnavailable: true };
  } else if (checkedAt !== null && readbackFence.current.observedCheckedAt !== null &&
    checkedAt < readbackFence.current.observedCheckedAt) {
    readbackFence.current = { ...readbackFence.current, refreshRequired: true,
      wasUnavailable: approvalReadbackUnavailable };
  } else if (readbackFence.current.refreshRequired && !approvalReadbackUnavailable && checkedAt !== null &&
    (readbackFence.current.observedCheckedAt === null || checkedAt > readbackFence.current.observedCheckedAt)) {
    // The service's newer checked_at marks a fresh owner-gated GET. Cloning an
    // old response cannot revive it after a changed review or failed GET.
    readbackFence.current = { reviewKey, observedCheckedAt: checkedAt, refreshRequired: false,
      wasUnavailable: false };
  } else {
    readbackFence.current = {
      ...readbackFence.current,
      observedCheckedAt: !readbackFence.current.refreshRequired && checkedAt !== null &&
        (readbackFence.current.observedCheckedAt === null || checkedAt > readbackFence.current.observedCheckedAt)
        ? checkedAt : readbackFence.current.observedCheckedAt,
      wasUnavailable: approvalReadbackUnavailable,
    };
  }
  const approvalRefreshRequired = readbackFence.current.refreshRequired;
  const approvalReadiness = rawApprovalReadiness === undefined || approvalRefreshRequired || approvalReadbackUnavailable
    ? undefined
    : validatePayPalDraftApprovalReadiness(operationID, rawApprovalReadiness);
  const readbackDeadline = approvalReadiness?.current && approvalReadiness.expires_at
    ? Math.min(Date.parse(approvalReadiness.checked_at) + approvalReadbackMaxAgeMs,
      Date.parse(approvalReadiness.expires_at)) : null;
  useEffect(() => {
    if (readbackDeadline === null) return;
    const timer = setTimeout(() => setClockRevision((revision) => revision + 1),
      Math.max(1, readbackDeadline - Date.now() + 1));
    return () => clearTimeout(timer);
  }, [readbackDeadline]);
  const approvalNotRead = rawApprovalReadiness === undefined;
  const approvalReadbackInvalid = rawApprovalReadiness !== undefined && !approvalRefreshRequired &&
    !approvalReadbackUnavailable && approvalReadiness === undefined;
  const approvalContradictsEvidence = Boolean(approvalReadiness?.current && (!evidenceCurrent || !lineReviewComplete));
  const conflictStaledApproval = approvalReadiness?.status === "stale" &&
    approvalReadiness.blockers.includes("A source conflict opened after approval; this approval is stale.");
  const evidenceByID = new Map(evidence.map((item) => [item.assertion_id, item]));

  return (
    <div
      className="wb-invoice-evidence-result"
      data-operation-id={operationID}
      data-evidence-current={evidenceCurrent ? "true" : "false"}
      data-approval-blocked={(!evidenceCurrent || !lineReviewComplete || approvalNotRead || approvalRefreshRequired || approvalReadbackUnavailable || approvalReadbackInvalid || approvalContradictsEvidence || approvalReadiness?.current === false) ? "true" : "false"}
    >
      {!evidenceCurrent && <p className="wb-alert error" role="alert">
        Evidence for operation {operationID} is stale. An accepted assertion, source citation, or line link changed after this preview. Do not save or proceed with this preview; review the current passage and build a fresh preview.
      </p>}
      {!lineReferencesComplete && <p className="wb-alert error" role="alert">
        The draft line review does not match the exact preview item count and ordered line references. Refresh the corrected draft preview and review every line again; the earlier approval readback cannot qualify this result.
      </p>}
      {!lineReviewComplete && <p className="wb-alert error" role="alert">
        This draft line review is incomplete. Review every invoice line and its exact value markers before relying on approval status. No provider action is available here.
      </p>}
      {approvalReadbackInvalid && <p className="wb-alert error" role="alert">
        Exact-action approval readback is malformed or belongs to a different operation. Treat this preview as blocked; no approval can be reused.
      </p>}
      {approvalReadinessBusy && <p className="wb-fineprint" role="status">
        Checking this operation&apos;s exact approval status. The earlier approval readback stays hidden until this check returns.
      </p>}
      {approvalRefreshRequired && !approvalNotRead && <p className="wb-alert warning" role="alert">
        The exact review or approval readback changed since the saved approval was checked. Refresh saved approval status for this exact review before relying on it; the earlier readback cannot be reused.
      </p>}
      {approvalNotRead && <p className="wb-fineprint" role="status">
        No exact-action approval has been verified for this preview. A saved draft requires its own fresh owner approval; no approval transfers from another operation.
      </p>}
      {onRefreshApprovalReadiness && <div className="wb-invoice-blockers">
        <button className="wb-button secondary" type="button" onClick={onRefreshApprovalReadiness} disabled={approvalReadinessBusy}>
          {approvalReadinessBusy ? "Checking saved approval…" : approvalNotRead ? "Check saved approval status" : approvalReadiness || approvalRefreshRequired ? "Refresh saved approval status" : "Check saved approval status"}
        </button>
        {approvalReadinessError && <p className="wb-alert error" role="alert">{approvalReadinessError}</p>}
      </div>}
      {approvalContradictsEvidence && <p className="wb-alert error" role="alert">
        The service approval readback conflicts with stale evidence or incomplete line review. Treat the approval as unusable and create a fresh preview before any review.
      </p>}
      {conflictStaledApproval && <p className="wb-alert warning" role="alert">
        Resolve the conflicting accepted assertions before building a corrected draft preview. This old operation cannot be reserved or approved again.
      </p>}
      {approvalReadiness && !approvalContradictsEvidence && <div
        className="wb-invoice-blockers"
        role={approvalReadiness.current && evidenceCurrent ? "status" : "alert"}
        data-approval-status={approvalReadiness.current && evidenceCurrent ? "current" : approvalReadiness.status}
      >
        <strong>{approvalReadiness.current && evidenceCurrent
          ? "Exact-action approval " + approvalReadiness.approval_id + " is current for operation " + operationID + "."
          : "Approval " + (approvalReadiness.approval_id ?? "(none)") + " is " + approvalReadiness.status.replaceAll("_", " ") + " for operation " + operationID + "."}</strong>
        {!approvalReadiness.current && <p>{approvalReadiness.status === "missing" && evidenceCurrent
          ? "No exact-action approval exists for this operation. If the other preview and frontier checks pass, save this corrected draft for local review, then complete a fresh exact owner approval. No prior approval transfers."
          : "This approval cannot be reused. The preview cannot proceed to approval or execution; review the changed source and create a fresh preview."}</p>}
        {approvalReadiness.blockers.length > 0 && <ul>{approvalReadiness.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul>}
        <p>Checked {approvalReadiness.checked_at}. Read only; provider writes remain disabled.</p>
      </div>}
      <h4>Line-by-line evidence review</h4>
      {lineSupport.map((line) => {
        const markerMatch = line.evidence.some((item) => item.value_marker_status === "markers_match");
        return <article key={line.line_item_index}>
          <strong>Line {line.line_item_index + 1}: {line.item_name} · {line.owner_reviewed ? "owner reviewed" : "review missing"}</strong>
          <p>Literal amount/currency markers: {markerMatch ? "found in at least one linked exact quote" : "not found together in the linked exact quotes"}. This does not verify units or semantic support.</p>
          {line.evidence.map((support) => {
            const source = evidenceByID.get(support.assertion_id);
            return <div className="wb-line-support-result" key={support.assertion_id}>
              <small>{source?.predicate} · {support.value_marker_status.replaceAll("_", " ")}</small>
              {source && <>
                <blockquote>{source.quote}</blockquote>
                <code>Source {source.source_id} · {source.source_name} · SHA-256 {source.source_sha256}</code>
              </>}
            </div>;
          })}
        </article>;
      })}
    </div>
  );
}
