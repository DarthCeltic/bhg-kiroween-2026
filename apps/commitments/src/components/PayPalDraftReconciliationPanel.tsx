import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { assessPayPalSandboxIdentitySnapshot } from "./PayPalSandboxIdentityStatusPanel";
import { validateWatchApprovalReadiness } from "./WatchStaleApprovalImpactPanel";
import "./paypal-draft-reconciliation.css";

export const PAYPAL_DRAFT_RECONCILIATION_SCOPE = "https://uri.paypal.com/services/invoicing/invoices/read";

export type PayPalDraftReconciliationOperation = {
  operation_id: string;
  operation_type: string;
  environment: string;
  authorization_status: string;
  execution_status: string;
  attempt_status?: string;
  payload_sha256: string;
  synthetic_only_confirmed: boolean;
  receipt_id?: string;
  receipt_sha256?: string;
};

export type PayPalDraftReconciliationStatus = "verified" | "unknown" | "review_required";

export type PayPalDraftReconciliationResponse = {
  operation_id: string;
  status: PayPalDraftReconciliationStatus;
  read_only: true;
  provider_state_change_attempted: false;
};

export type PayPalDraftReconciliationReadState = {
  operationBinding: string;
  result: PayPalDraftReconciliationResponse | null;
  error: string;
};

export type PayPalDraftReconciliationReadEvent =
  | { type: "begin"; operationBinding: string }
  | { type: "resolved"; operationBinding: string; result: PayPalDraftReconciliationResponse }
  | { type: "failed"; operationBinding: string; error: string };

const useIsomorphicLayoutEffect = typeof window === "undefined" ? useEffect : useLayoutEffect;

export function buildPayPalDraftReconciliationOperationBinding(
  operation: PayPalDraftReconciliationOperation,
  available: boolean,
): string {
  return JSON.stringify([
    operation.operation_id,
    operation.operation_type,
    operation.environment,
    operation.authorization_status ?? "",
    operation.execution_status,
    operation.attempt_status ?? "",
    operation.payload_sha256 ?? "",
    operation.synthetic_only_confirmed,
    operation.receipt_id ?? null,
    operation.receipt_sha256 ?? null,
    available,
  ]);
}

export function hasExactPayPalDraftReconciliationIdentity(operation: PayPalDraftReconciliationOperation): boolean {
  return /^op_[a-f0-9]{32}$/.test(operation.operation_id) &&
    operation.authorization_status === "consumed" &&
    typeof operation.payload_sha256 === "string" && /^[a-f0-9]{64}$/.test(operation.payload_sha256) &&
    (operation.receipt_id === undefined || operation.receipt_id === "") &&
    (operation.receipt_sha256 === undefined || operation.receipt_sha256 === "");
}

export function isPayPalDraftReconciliationConfirmationCurrent(
  confirmedBinding: string | null,
  currentBinding: string,
): boolean {
  return confirmedBinding !== null && confirmedBinding === currentBinding;
}

export function isPayPalDraftReconciliationReadStateCurrent(
  readState: PayPalDraftReconciliationReadState,
  currentBinding: string,
): boolean {
  return readState.operationBinding === currentBinding;
}

export function emptyPayPalDraftReconciliationReadState(operationBinding: string): PayPalDraftReconciliationReadState {
  return { operationBinding, result: null, error: "" };
}

export function readPayPalDraftReconciliationStateForBinding(
  readState: PayPalDraftReconciliationReadState,
  currentBinding: string,
): PayPalDraftReconciliationReadState {
  return isPayPalDraftReconciliationReadStateCurrent(readState, currentBinding)
    ? readState
    : emptyPayPalDraftReconciliationReadState(currentBinding);
}

export function reducePayPalDraftReconciliationReadState(
  current: PayPalDraftReconciliationReadState,
  event: PayPalDraftReconciliationReadEvent,
): PayPalDraftReconciliationReadState {
  if (event.operationBinding !== current.operationBinding) return current;
  switch (event.type) {
    case "begin":
      return { operationBinding: event.operationBinding, result: current.result, error: "" };
    case "resolved":
      return { operationBinding: event.operationBinding, result: event.result, error: "" };
    case "failed":
      return { operationBinding: event.operationBinding, result: current.result, error: event.error };
  }
}

type RequestOptions = { fetcher?: typeof fetch };

export type PayPalDraftReconciliationAccountReview = {
  operationAccountReference: string;
  linkedAccountReference: string;
  verified: boolean;
  reason: string;
};

const accountReferencePattern = /^acct-[a-f0-9]{16}$/;
const accountReviewUnavailable = "Exact owner approval or linked Sandbox account could not be verified. Reconciliation remains locked; do not create another draft.";
const linkedIdentityKeys = ["configured", "redirect_configured", "callback_url", "ledger_quarantined", "status"];
const linkedIdentityStatusKeys = ["check_id", "checked_at", "account_reference", "account_type", "verified_account", "evidence_sha256"];

function hasOnlyExpectedKeys(value: Record<string, unknown>, expected: string[]): boolean {
  return Object.keys(value).every((key) => expected.includes(key));
}

async function readAccountReviewResponse(path: string, options: RequestOptions): Promise<unknown> {
  let response: Response;
  try {
    response = await (options.fetcher ?? fetch)(path, {
      method: "GET", credentials: "same-origin", cache: "no-store",
    });
  } catch {
    throw new Error(accountReviewUnavailable);
  }
  if (!response.ok) {
    throw new Error(response.status === 401 || response.status === 403
      ? "Owner verification is required to review this exact operation and linked Sandbox account. Reconciliation remains locked."
      : accountReviewUnavailable);
  }
  try {
    return await response.json();
  } catch {
    throw new Error(accountReviewUnavailable);
  }
}

// An UNKNOWN attempt has consumed its one-use approval. "Current" would mean
// the old approval could still authorize a new action, so it is not accepted here.
export async function readPayPalDraftReconciliationAccountReview(
  operation: PayPalDraftReconciliationOperation,
  options: RequestOptions = {},
): Promise<PayPalDraftReconciliationAccountReview> {
  if (!hasExactPayPalDraftReconciliationIdentity(operation) || !isPayPalDraftReconciliationEligible(operation)) {
    throw new Error(accountReviewUnavailable);
  }
  const rawReadiness = await readAccountReviewResponse(
    `/api/v1/execution/operations/${encodeURIComponent(operation.operation_id)}/approval-readiness`, options);
  let readiness;
  try {
    readiness = validateWatchApprovalReadiness(operation.operation_id, rawReadiness);
  } catch {
    throw new Error(accountReviewUnavailable);
  }
  const operationAccountReference = readiness.account_reference;
  const rawIdentity = await readAccountReviewResponse("/api/v1/execution/paypal/sandbox-account-identity", options);
  if (typeof rawIdentity !== "object" || rawIdentity === null || Array.isArray(rawIdentity)) {
    throw new Error(accountReviewUnavailable);
  }
  const identity = rawIdentity as Record<string, unknown>;
  if (!hasOnlyExpectedKeys(identity, linkedIdentityKeys)) throw new Error(accountReviewUnavailable);
  const status = identity.status;
  const statusRecord = status && typeof status === "object" && !Array.isArray(status) &&
    hasOnlyExpectedKeys(status as Record<string, unknown>, linkedIdentityStatusKeys)
    ? status as Record<string, unknown> : null;
  const linkedAccountReference = statusRecord && typeof statusRecord.account_reference === "string" &&
    accountReferencePattern.test(statusRecord.account_reference)
    ? statusRecord.account_reference : "";
  const linkedStatusValid = linkedAccountReference !== "" &&
    assessPayPalSandboxIdentitySnapshot(rawIdentity).kind === "ready";
  const approvalConsumed = readiness.freshness === "fresh" &&
    readiness.status === "consumed" && readiness.current === false &&
    readiness.owner_proof_verified === true;
  const verified = approvalConsumed && linkedStatusValid && operationAccountReference === linkedAccountReference;
  const reason = !approvalConsumed
    ? "The exact owner approval is missing, stale, mismatched, or not consumed by this UNKNOWN attempt. Reconciliation remains locked."
    : !linkedStatusValid
      ? "The current linked Sandbox account identity is unavailable or unverified. Reconciliation remains locked."
      : operationAccountReference !== linkedAccountReference
        ? "The linked Sandbox account changed from the saved operation account. Reconciliation remains locked."
        : "";
  return { operationAccountReference, linkedAccountReference, verified, reason };
}

const receiptVerificationCounts = [
  "receipts_checked", "history_events_checked", "source_scope_classifications_checked",
  "source_scope_proof_receipts_checked", "source_scope_proof_invalidations_checked",
  "synthetic_session_sources_checked", "synthetic_session_assertions_checked",
  "source_extraction_events_checked", "approvals_checked", "terminal_attempts_without_receipts",
] as const;

export async function verifyPayPalDraftReconciliationReceiptHistory(options: RequestOptions = {}): Promise<void> {
  let response: Response;
  try {
    response = await (options.fetcher ?? fetch)("/api/v1/execution/receipts/verify", {
      method: "GET", credentials: "same-origin", cache: "no-store",
    });
  } catch {
    throw new Error("Local receipt history is unavailable. Reconciliation remains locked until a fresh read-only integrity check succeeds.");
  }
  if (!response.ok) {
    throw new Error("Local receipt or history integrity could not be verified. Reconciliation remains locked; do not create another draft.");
  }
  let value: unknown;
  try {
    value = await response.json();
  } catch {
    throw new Error("Local receipt verification returned an invalid response. Reconciliation remains locked.");
  }
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw new Error("Local receipt verification did not match the read-only integrity contract. Reconciliation remains locked.");
  }
  const verification = value as Record<string, unknown>;
  if (!hasOnlyExpectedKeys(verification, ["verified", "read_only", ...receiptVerificationCounts]) ||
    verification.verified !== true || verification.read_only !== true ||
    verification.terminal_attempts_without_receipts !== 0 ||
    receiptVerificationCounts.some((key) => !Number.isSafeInteger(verification[key]) || Number(verification[key]) < 0)) {
    throw new Error("Local receipt verification did not match the read-only integrity contract. Reconciliation remains locked.");
  }
}

export function isPayPalDraftReconciliationEligible(operation: PayPalDraftReconciliationOperation): boolean {
  return operation.operation_type === "invoice.draft.create" &&
    operation.environment === "sandbox" &&
    operation.synthetic_only_confirmed === true &&
    operation.execution_status === "unknown" &&
    operation.attempt_status === "unknown";
}

export function isCurrentPayPalDraftReconciliation(
  requestGeneration: number,
  currentGeneration: number,
  requestBinding: string,
  currentBinding: string,
): boolean {
  return requestGeneration === currentGeneration && requestBinding === currentBinding;
}

export function canRequestPayPalDraftReconciliation(
  available: boolean,
  receiptHistoryVerified: boolean,
  accountBindingVerified: boolean,
  confirmed: boolean,
  busy: boolean,
  result: PayPalDraftReconciliationResponse | null,
): boolean {
  return available && receiptHistoryVerified && accountBindingVerified && confirmed && !busy &&
    (result === null || result.status === "unknown");
}

export function buildPayPalDraftReconciliationRequest(operation: PayPalDraftReconciliationOperation, confirmed: boolean) {
  if (!isPayPalDraftReconciliationEligible(operation)) {
    throw new Error("Only an exact synthetic Sandbox draft with one current UNKNOWN attempt can be reconciled.");
  }
  if (!confirmed) {
    throw new Error("Confirm this exact operation's read-only Sandbox search and readback before continuing.");
  }
  if (!/^op_[a-f0-9]{32}$/.test(operation.operation_id)) {
    throw new Error("The local operation ID is invalid; refresh execution activity before continuing.");
  }
  if (!hasExactPayPalDraftReconciliationIdentity(operation)) {
    throw new Error("The saved draft fingerprint or one-use authorization state changed. Refresh activity before reconciling this exact operation.");
  }
  return { confirm: true };
}

async function readJSON(response: Response): Promise<unknown> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new Error(`PayPal Sandbox reconciliation returned an invalid response (HTTP ${response.status}). Refresh activity before another explicit read-only check; do not create another draft.`);
  }
  if (!response.ok) {
    const message = response.status === 401 || response.status === 403
      ? "Owner verification did not pass; no reconciliation was performed."
      : response.status === 409
        ? "The operation, account binding, ledger, or current read scope is not eligible. Refresh activity before continuing."
        : response.status === 502 || response.status === 503
          ? "The read-only Sandbox check did not return a complete result. Keep the operation UNKNOWN and do not create another draft."
          : `PayPal Sandbox reconciliation failed with HTTP ${response.status}; no result was accepted.`;
    throw new Error(message);
  }
  return body;
}

export function validatePayPalDraftReconciliationResponse(
  operationID: string,
  body: unknown,
): PayPalDraftReconciliationResponse {
  if (typeof body !== "object" || body === null ||
    Object.keys(body).length !== 4 ||
    !Object.keys(body).every((key) => ["operation_id", "status", "read_only", "provider_state_change_attempted"].includes(key)) ||
    !("operation_id" in body) || body.operation_id !== operationID ||
    !("status" in body) || typeof body.status !== "string" ||
    !["verified", "unknown", "review_required"].includes(body.status) ||
    !("read_only" in body) || body.read_only !== true ||
    !("provider_state_change_attempted" in body) || body.provider_state_change_attempted !== false) {
    throw new Error("The core returned a result that does not match this exact read-only reconciliation. Keep the operation UNKNOWN and refresh saved activity.");
  }
  return body as PayPalDraftReconciliationResponse;
}

export async function requestPayPalDraftReconciliation(
  operation: PayPalDraftReconciliationOperation,
  confirmed: boolean,
  options: RequestOptions = {},
): Promise<PayPalDraftReconciliationResponse> {
  const requestBody = buildPayPalDraftReconciliationRequest(operation, confirmed);
  let response: Response;
  try {
    response = await (options.fetcher ?? fetch)(
      `/api/v1/execution/operations/${encodeURIComponent(operation.operation_id)}/reconcile`,
      {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(requestBody),
      },
    );
  } catch {
    throw new Error("The read-only Sandbox check returned no response. Its saved outcome may have changed; refresh activity before another explicit read-only check. Do not create another draft.");
  }
  return validatePayPalDraftReconciliationResponse(operation.operation_id, await readJSON(response));
}

export async function requestPayPalDraftReconciliationAndRefreshActivity(
  operation: PayPalDraftReconciliationOperation,
  confirmed: boolean,
  options: RequestOptions,
  refreshActivity: () => void,
): Promise<PayPalDraftReconciliationResponse> {
  try {
    return await requestPayPalDraftReconciliation(operation, confirmed, options);
  } finally {
    // A lost response can follow a durable readback, so the saved operation must be reread.
    refreshActivity();
  }
}

export async function requestPayPalDraftReconciliationAfterReceiptVerification(
  operation: PayPalDraftReconciliationOperation,
  confirmed: boolean,
  options: RequestOptions,
  refreshActivity: () => void,
): Promise<PayPalDraftReconciliationResponse> {
  try {
    buildPayPalDraftReconciliationRequest(operation, confirmed);
    await verifyPayPalDraftReconciliationReceiptHistory(options);
    return await requestPayPalDraftReconciliation(operation, confirmed, options);
  } finally {
    // Even a failed integrity preflight may follow a changed durable operation.
    refreshActivity();
  }
}

function resultMessage(status: PayPalDraftReconciliationStatus): string {
  switch (status) {
    case "verified":
      return "The Sandbox readback matched the stored draft fields. Refresh activity and open saved result and receipt review. This confirms invoice details only; it does not establish payment.";
    case "unknown":
      return "The operation remains UNKNOWN. Do not create another draft. Refresh activity and use a new explicit read-only reconciliation if it is still eligible.";
    case "review_required":
      return "The search or readback needs owner review. Inspect saved activity and receipt before further action. Do not create another draft or take another provider action.";
  }
}

export function PayPalDraftReconciliationResult({ result }: { result: PayPalDraftReconciliationResponse }) {
  return (
    <div className="bhg-paypal-draft-recon__result" role={result.status === "review_required" ? "alert" : "status"}>
      <strong>{result.status.replaceAll("_", " ").toUpperCase()}</strong>
      <p>{resultMessage(result.status)}</p>
      <small>Redacted reconciliation result for operation {result.operation_id} | read only | no provider state change attempted.</small>
    </div>
  );
}

export default function PayPalDraftReconciliationPanel({
  operation,
  available = false,
  unavailableReason = "Read-only reconciliation is unavailable until the packaged credential and same-user boundary qualifies.",
  onReconciled,
  fetcher,
}: {
  operation: PayPalDraftReconciliationOperation;
  available?: boolean;
  unavailableReason?: string;
  onReconciled?: () => void;
  fetcher?: typeof fetch;
}) {
  const exactOperationBinding = buildPayPalDraftReconciliationOperationBinding(operation, available);
  const bindingEpoch = useRef({ exactOperationBinding, revision: 0 });
  if (bindingEpoch.current.exactOperationBinding !== exactOperationBinding) {
    bindingEpoch.current = { exactOperationBinding, revision: bindingEpoch.current.revision + 1 };
  }
  // A -> B -> A must not give the old A request the same render binding again.
  const operationBinding = JSON.stringify([exactOperationBinding, bindingEpoch.current.revision]);
  const exactIdentity = hasExactPayPalDraftReconciliationIdentity(operation);
  const [confirmedBinding, setConfirmedBinding] = useState<string | null>(null);
  const [busyBinding, setBusyBinding] = useState<string | null>(null);
  const [readState, setReadState] = useState<PayPalDraftReconciliationReadState>(
    () => emptyPayPalDraftReconciliationReadState(operationBinding),
  );
  const [receiptGate, setReceiptGate] = useState({ operationBinding, verified: false, busy: false, error: "" });
  const [receiptCheckAttempt, setReceiptCheckAttempt] = useState(0);
  const [accountGate, setAccountGate] = useState<PayPalDraftReconciliationAccountReview & { operationBinding: string; busy: boolean }>(
    { operationBinding, operationAccountReference: "", linkedAccountReference: "", verified: false, reason: "", busy: false },
  );
  const [accountCheckAttempt, setAccountCheckAttempt] = useState(0);
  const generation = useRef(0);
  const currentBinding = useRef(operationBinding);
  currentBinding.current = operationBinding;
  const reconciliationInFlight = useRef(false);
  const deliberateConsent = useRef(false);
  const confirmed = isPayPalDraftReconciliationConfirmationCurrent(confirmedBinding, operationBinding);
  const busy = busyBinding === operationBinding;
  const visibleReadState = readPayPalDraftReconciliationStateForBinding(readState, operationBinding);
  const receiptHistoryVerified = receiptGate.operationBinding === operationBinding && receiptGate.verified;
  const receiptHistoryBusy = receiptGate.operationBinding === operationBinding && receiptGate.busy;
  const receiptHistoryError = receiptGate.operationBinding === operationBinding ? receiptGate.error : "";
  const visibleAccountGate = accountGate.operationBinding === operationBinding ? accountGate : null;
  const accountBindingVerified = visibleAccountGate?.verified === true;
  const terminalResult = visibleReadState.result !== null && visibleReadState.result.status !== "unknown";

  useIsomorphicLayoutEffect(() => {
    if (currentBinding.current !== operationBinding) return;
    generation.current += 1;
    reconciliationInFlight.current = false;
    deliberateConsent.current = false;
    setConfirmedBinding(null);
    setBusyBinding(null);
    setReadState(emptyPayPalDraftReconciliationReadState(operationBinding));
    setReceiptGate({ operationBinding, verified: false, busy: false, error: "" });
    setAccountGate({ operationBinding, operationAccountReference: "", linkedAccountReference: "", verified: false, reason: "", busy: false });
    return () => { generation.current += 1; };
  }, [operationBinding]);

  useEffect(() => {
    if (!available || !exactIdentity || !isPayPalDraftReconciliationEligible(operation)) return;
    let active = true;
    setReceiptGate({ operationBinding, verified: false, busy: true, error: "" });
    void verifyPayPalDraftReconciliationReceiptHistory({ fetcher }).then(() => {
      if (active && currentBinding.current === operationBinding) {
        setReceiptGate({ operationBinding, verified: true, busy: false, error: "" });
      }
    }).catch((cause) => {
      if (active && currentBinding.current === operationBinding) {
        setReceiptGate({ operationBinding, verified: false, busy: false,
          error: cause instanceof Error ? cause.message : "Local receipt history is unavailable. Reconciliation remains locked." });
      }
    });
    return () => { active = false; };
  }, [available, exactIdentity, fetcher, operationBinding, receiptCheckAttempt]);

  useEffect(() => {
    if (!available || !exactIdentity || !isPayPalDraftReconciliationEligible(operation)) return;
    let active = true;
    setAccountGate({ operationBinding, operationAccountReference: "", linkedAccountReference: "", verified: false, reason: "", busy: true });
    void readPayPalDraftReconciliationAccountReview(operation, { fetcher }).then((review) => {
      if (active && currentBinding.current === operationBinding) {
        setAccountGate({ operationBinding, ...review, busy: false });
      }
    }).catch((cause) => {
      if (active && currentBinding.current === operationBinding) {
        setAccountGate({ operationBinding, operationAccountReference: "", linkedAccountReference: "", verified: false,
          reason: cause instanceof Error ? cause.message : accountReviewUnavailable, busy: false });
      }
    });
    return () => { active = false; };
  }, [available, exactIdentity, fetcher, operationBinding, accountCheckAttempt]);

  if (!isPayPalDraftReconciliationEligible(operation)) return null;

  async function reconcile() {
    if (currentBinding.current !== operationBinding || reconciliationInFlight.current || !deliberateConsent.current ||
      !exactIdentity || !canRequestPayPalDraftReconciliation(
        available, receiptHistoryVerified, accountBindingVerified, confirmed, busy, visibleReadState.result)) return;
    reconciliationInFlight.current = true;
    deliberateConsent.current = false;
    setConfirmedBinding(null);
    const requestGeneration = ++generation.current;
    const requestBinding = operationBinding;
    setBusyBinding(requestBinding);
    setReadState((current) => reducePayPalDraftReconciliationReadState(current, {
      type: "begin",
      operationBinding: requestBinding,
    }));
    try {
      const freshAccountReview = await readPayPalDraftReconciliationAccountReview(operation, { fetcher });
      if (!isCurrentPayPalDraftReconciliation(requestGeneration, generation.current, requestBinding, currentBinding.current)) return;
      setAccountGate({ operationBinding: requestBinding, ...freshAccountReview, busy: false });
      if (!freshAccountReview.verified) throw new Error(freshAccountReview.reason);
      const next = await requestPayPalDraftReconciliationAfterReceiptVerification(operation, true, { fetcher }, () => {
        if (isCurrentPayPalDraftReconciliation(
          requestGeneration,
          generation.current,
          requestBinding,
          currentBinding.current,
        )) onReconciled?.();
      });
      if (!isCurrentPayPalDraftReconciliation(
        requestGeneration,
        generation.current,
        requestBinding,
        currentBinding.current,
      )) return;
      setReadState((current) => reducePayPalDraftReconciliationReadState(current, {
        type: "resolved",
        operationBinding: requestBinding,
        result: next,
      }));
    } catch (cause) {
      if (isCurrentPayPalDraftReconciliation(
        requestGeneration,
        generation.current,
        requestBinding,
        currentBinding.current,
      )) {
        setReceiptGate({ operationBinding: requestBinding, verified: false, busy: false,
          error: "Refresh local receipt integrity before another read-only reconciliation." });
        setAccountGate((current) => current.operationBinding === requestBinding
          ? { ...current, verified: false, reason: current.reason || accountReviewUnavailable, busy: false } : current);
        setReadState((current) => reducePayPalDraftReconciliationReadState(current, {
          type: "failed",
          operationBinding: requestBinding,
          error: cause instanceof Error ? cause.message : "The exact read-only reconciliation could not complete.",
        }));
      }
    } finally {
      if (isCurrentPayPalDraftReconciliation(
        requestGeneration,
        generation.current,
        requestBinding,
        currentBinding.current,
      )) {
        // Each read-only attempt needs its own explicit confirmation, even after a lost response.
        reconciliationInFlight.current = false;
        setConfirmedBinding(null);
        setBusyBinding(null);
      }
    }
  }

  return (
    <section className="bhg-paypal-draft-recon" aria-labelledby={`draft-recon-${operation.operation_id}`}>
      <header className="bhg-paypal-draft-recon__header">
        <div><p className="bhg-paypal-draft-recon__eyebrow">F21 · INVOICE RECOVERY</p><h3 id={`draft-recon-${operation.operation_id}`}>Reconcile this UNKNOWN draft</h3></div>
        <span>Sandbox · read only</span>
      </header>
      <p className="bhg-paypal-draft-recon__disclosure">This saved operation is synthetic-only. The confirmed check searches for this operation's stored invoice criteria and reads back one exact match. It never repeats draft creation, sends an invoice, records payment, or changes provider state.</p>
      <dl className="bhg-paypal-draft-recon__facts">
        <div><dt>Exact local operation</dt><dd><code>{operation.operation_id}</code></dd></div>
        <div><dt>Saved draft SHA-256</dt><dd><code>{exactIdentity ? operation.payload_sha256 : "unavailable"}</code></dd></div>
        <div><dt>Saved operation account</dt><dd><code>{visibleAccountGate?.operationAccountReference || "unavailable"}</code></dd></div>
        <div><dt>Current linked Sandbox account</dt><dd><code>{visibleAccountGate?.linkedAccountReference || "unavailable"}</code></dd></div>
        <div><dt>One-use authorization</dt><dd>{exactIdentity ? "consumed" : "unverified"}</dd></div>
        <div><dt>Attempt state</dt><dd>UNKNOWN · creation must not be retried</dd></div>
        <div><dt>Provider read scope</dt><dd><code>{PAYPAL_DRAFT_RECONCILIATION_SCOPE}</code></dd></div>
      </dl>
      {!exactIdentity && <p className="bhg-paypal-draft-recon__blocked" role="alert">The exact operation ID, saved draft fingerprint, consumed authorization, or UNKNOWN receipt state is inconsistent. Refresh activity before any read-only reconciliation; do not create another draft.</p>}
      {!available && <p className="bhg-paypal-draft-recon__blocked" role="status">{unavailableReason}</p>}
      {available && exactIdentity && receiptHistoryBusy && <p className="bhg-paypal-draft-recon__blocked" role="status">Checking local receipt history before enabling reconciliation…</p>}
      {available && exactIdentity && receiptHistoryError && <div className="bhg-paypal-draft-recon__blocked" role="alert"><p>{receiptHistoryError}</p><button type="button" onClick={() => setReceiptCheckAttempt((attempt) => attempt + 1)}>Retry local receipt verification</button></div>}
      {available && exactIdentity && visibleAccountGate?.busy && <p className="bhg-paypal-draft-recon__blocked" role="status">Checking exact owner approval and current linked Sandbox account…</p>}
      {available && exactIdentity && visibleAccountGate?.reason && <div className="bhg-paypal-draft-recon__blocked" role="alert"><p>{visibleAccountGate.reason}</p><button type="button" onClick={() => {
        deliberateConsent.current = false;
        setConfirmedBinding(null);
        setAccountGate((current) => current.operationBinding === operationBinding ? { ...current, verified: false, busy: true, reason: "" } : current);
        setAccountCheckAttempt((attempt) => attempt + 1);
      }}>Refresh exact account binding</button></div>}
      {available && exactIdentity && accountBindingVerified && <p className="bhg-paypal-draft-recon__blocked" role="status">The consumed owner approval and current linked Sandbox account match this exact operation. This read-only comparison does not authorize another draft.</p>}
      <label className="bhg-paypal-draft-recon__confirm">
        <input
          type="checkbox"
          checked={confirmed}
          disabled={!available || !exactIdentity || !receiptHistoryVerified || !accountBindingVerified || busy || terminalResult}
          onChange={(event) => {
            if (currentBinding.current !== operationBinding || reconciliationInFlight.current) return;
            if (exactIdentity && accountBindingVerified) {
              deliberateConsent.current = event.target.checked;
              setConfirmedBinding(event.target.checked ? operationBinding : null);
            }
          }}
        />
        <span>I authorize only a read-only Sandbox invoice search and exact invoice readback for operation <code>{operation.operation_id}</code>, saved draft SHA-256 <code>{exactIdentity ? operation.payload_sha256 : "unavailable"}</code>, and linked Sandbox account <code>{accountBindingVerified ? visibleAccountGate?.linkedAccountReference : "unavailable"}</code>, using the invoice-read scope shown above.</span>
      </label>
      <button type="button" disabled={!exactIdentity || !canRequestPayPalDraftReconciliation(available, receiptHistoryVerified, accountBindingVerified, confirmed, busy, visibleReadState.result)} onClick={() => void reconcile()}>
        {busy ? "Checking this Sandbox draft..." : "Reconcile this exact draft"}
      </button>
      {visibleReadState.error && <p className="bhg-paypal-draft-recon__error" role="alert">{visibleReadState.error}</p>}
      {visibleReadState.result && <PayPalDraftReconciliationResult result={visibleReadState.result} />}
      {terminalResult && <p className="bhg-paypal-draft-recon__blocked" role="status">This read result is terminal. Reconciliation controls are closed while saved activity and receipt are reviewed.</p>}
      <p className="bhg-paypal-draft-recon__boundary">A verified draft readback is not proof of payment or recipient notification. Invoice send and payment recording remain unavailable.</p>
    </section>
  );
}
