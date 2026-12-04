import { useEffect, useRef, useState } from "react";
import "./paypal-draft-reconciliation.css";

export const PAYPAL_DRAFT_RECONCILIATION_SCOPE = "https://uri.paypal.com/services/invoicing/invoices/read";

export type PayPalDraftReconciliationOperation = {
  operation_id: string;
  operation_type: string;
  environment: string;
  execution_status: string;
  attempt_status?: string;
  synthetic_only_confirmed: boolean;
};

export type PayPalDraftReconciliationStatus = "verified" | "unknown" | "review_required";

export type PayPalDraftReconciliationResponse = {
  operation_id: string;
  status: PayPalDraftReconciliationStatus;
  read_only: true;
  provider_state_change_attempted: false;
};

type RequestOptions = { fetcher?: typeof fetch };

export function isPayPalDraftReconciliationEligible(operation: PayPalDraftReconciliationOperation): boolean {
  return operation.operation_type === "invoice.draft.create" &&
    operation.environment === "sandbox" &&
    operation.synthetic_only_confirmed === true &&
    operation.execution_status === "unknown" &&
    operation.attempt_status === "unknown";
}

export function isCurrentPayPalDraftReconciliation(requestGeneration: number, currentGeneration: number): boolean {
  return requestGeneration === currentGeneration;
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
  return { confirm: true };
}

async function readJSON(response: Response): Promise<unknown> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new Error(`PayPal Sandbox reconciliation returned an invalid response (HTTP ${response.status}).`);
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
    !("operation_id" in body) || body.operation_id !== operationID ||
    !("status" in body) || !["verified", "unknown", "review_required"].includes(String(body.status)) ||
    !("read_only" in body) || body.read_only !== true ||
    !("provider_state_change_attempted" in body) || body.provider_state_change_attempted !== false) {
    throw new Error("The core returned a result that does not match this exact read-only reconciliation.");
  }
  return body as PayPalDraftReconciliationResponse;
}

export async function requestPayPalDraftReconciliation(
  operation: PayPalDraftReconciliationOperation,
  confirmed: boolean,
  options: RequestOptions = {},
): Promise<PayPalDraftReconciliationResponse> {
  const requestBody = buildPayPalDraftReconciliationRequest(operation, confirmed);
  const response = await (options.fetcher ?? fetch)(
    `/api/v1/execution/operations/${encodeURIComponent(operation.operation_id)}/reconcile`,
    {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(requestBody),
    },
  );
  return validatePayPalDraftReconciliationResponse(operation.operation_id, await readJSON(response));
}

function resultMessage(status: PayPalDraftReconciliationStatus): string {
  switch (status) {
    case "verified":
      return "The Sandbox readback matched the stored draft fields. This confirms invoice details only; it does not establish payment.";
    case "unknown":
      return "The operation remains UNKNOWN. Do not create another draft. Refresh activity and use a new explicit read-only reconciliation if it is still eligible.";
    case "review_required":
      return "The search or readback needs owner review. Do not create another draft or take another provider action.";
  }
}

export function PayPalDraftReconciliationResult({ result }: { result: PayPalDraftReconciliationResponse }) {
  return (
    <div className="bhg-paypal-draft-recon__result" role={result.status === "review_required" ? "alert" : "status"}>
      <strong>{result.status.replaceAll("_", " ").toUpperCase()}</strong>
      <p>{resultMessage(result.status)}</p>
      <small>Operation {result.operation_id} · read only · no provider state change attempted.</small>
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
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<PayPalDraftReconciliationResponse | null>(null);
  const generation = useRef(0);

  useEffect(() => {
    generation.current += 1;
    setConfirmed(false);
    setBusy(false);
    setError("");
    setResult(null);
    return () => { generation.current += 1; };
  }, [available, operation.operation_id, operation.operation_type, operation.environment,
    operation.execution_status, operation.attempt_status, operation.synthetic_only_confirmed]);

  if (!isPayPalDraftReconciliationEligible(operation)) return null;

  async function reconcile() {
    if (!available || !confirmed || busy) return;
    const requestGeneration = ++generation.current;
    setBusy(true);
    setError("");
    setResult(null);
    try {
      const next = await requestPayPalDraftReconciliation(operation, true, { fetcher });
      if (!isCurrentPayPalDraftReconciliation(requestGeneration, generation.current)) return;
      setResult(next);
      setConfirmed(false);
      onReconciled?.();
    } catch (cause) {
      if (isCurrentPayPalDraftReconciliation(requestGeneration, generation.current)) {
        setError(cause instanceof Error ? cause.message : "The exact read-only reconciliation could not complete.");
      }
    } finally {
      if (isCurrentPayPalDraftReconciliation(requestGeneration, generation.current)) setBusy(false);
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
        <div><dt>Attempt state</dt><dd>UNKNOWN · creation must not be retried</dd></div>
        <div><dt>Provider read scope</dt><dd><code>{PAYPAL_DRAFT_RECONCILIATION_SCOPE}</code></dd></div>
      </dl>
      {!available && <p className="bhg-paypal-draft-recon__blocked" role="status">{unavailableReason}</p>}
      <label className="bhg-paypal-draft-recon__confirm">
        <input type="checkbox" checked={confirmed} disabled={!available || busy} onChange={(event) => setConfirmed(event.target.checked)} />
        <span>I authorize a read-only Sandbox search and exact readback for operation <code>{operation.operation_id}</code>.</span>
      </label>
      <button type="button" disabled={!available || !confirmed || busy} onClick={() => void reconcile()}>
        {busy ? "Checking this Sandbox draft..." : "Reconcile this exact draft"}
      </button>
      {error && <p className="bhg-paypal-draft-recon__error" role="alert">{error}</p>}
      {result && <PayPalDraftReconciliationResult result={result} />}
      <p className="bhg-paypal-draft-recon__boundary">A verified draft readback is not proof of payment or recipient notification. Invoice send and payment recording remain unavailable.</p>
    </section>
  );
}
