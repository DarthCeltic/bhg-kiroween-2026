import { useRef, useState } from "react";
import type { SyntheticPayPalTransactionRow } from "./PayPalTransactionSearchPanel";
import "./paypal-transaction-reconciliation-preview.css";

export const PAYPAL_TRANSACTION_RECONCILIATION_OPERATION = "paypal.transaction.reconciliation.preview";
export const PAYPAL_TRANSACTION_RECONCILIATION_PROVIDER_OPERATION = "GET /v1/reporting/transactions";
export const PAYPAL_TRANSACTION_RECONCILIATION_SCOPE = "https://uri.paypal.com/services/reporting/search/read";
export const PAYPAL_TRANSACTION_RECONCILIATION_REFERENCE = "SYNTHETIC00000001";

export type SyntheticPayPalTransactionReconciliationPreview = {
  synthetic_only: boolean;
  permission: {
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    scope_description: string;
    access: string;
    owner_confirmed: boolean;
    local_execution: string;
    provider_permission_state: string;
  };
  state: "MATCHED_SYNTHETIC_FIXTURE" | "MISMATCH_REVIEW" | "UNKNOWN";
  reason: string;
  next_action: "none_synthetic_evidence_only" | "owner_review" | "refresh_read_only_search";
  expected: {
    transaction_id: string;
    occurred_at: string;
    status: string;
    gross_amount: string;
    currency_code: string;
  };
  observed?: SyntheticPayPalTransactionRow;
  search_receipt?: {
    receipt_id: string;
    receipt_sha256: string;
    operation: string;
    exact_oauth_scope: string;
    result_count: number;
    maximum_results: number;
    provider_attempts: number;
    provider: string;
    synthetic_only: boolean;
    read_only: boolean;
    external_provider_contacted: boolean;
    provider_writes_attempted: boolean;
    has_more: boolean;
  };
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    outcome: string;
    provider: string;
    synthetic_only: boolean;
    read_only: boolean;
    external_provider_contacted: boolean;
    provider_writes_attempted: boolean;
    persisted: boolean;
    automatic_action: string;
  };
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalTransactionReconciliationPreviewRequest(confirmReadOnlyReconciliation: boolean) {
  if (!confirmReadOnlyReconciliation) {
    throw new Error("Confirm this synthetic-only read-only reconciliation preview before continuing.");
  }
  return { confirm_read_only_reconciliation: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new Error(`Transaction reconciliation preview returned an invalid response (HTTP ${response.status}).`);
  }
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Transaction reconciliation preview failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

function assertSafePreview(result: SyntheticPayPalTransactionReconciliationPreview) {
  if (typeof result !== "object" || result === null || !result.permission || !result.expected || !result.receipt ||
    (result.observed !== undefined && (typeof result.observed !== "object" || result.observed === null)) ||
    (result.search_receipt !== undefined && (typeof result.search_receipt !== "object" || result.search_receipt === null))) {
    throw new Error("Transaction reconciliation response did not match the synthetic read-only contract.");
  }
  const permission = result.permission;
  const receipt = result.receipt;
  const expected = result.expected;
  const observedMatches = result.observed !== undefined && result.observed.occurred_at === expected.occurred_at &&
    result.observed.status === expected.status && result.observed.gross_amount === expected.gross_amount &&
    result.observed.currency_code === expected.currency_code;
  const stateActionMatches =
    (result.state === "MATCHED_SYNTHETIC_FIXTURE" && result.next_action === "none_synthetic_evidence_only" && observedMatches) ||
    (result.state === "MISMATCH_REVIEW" && result.next_action === "owner_review" && result.observed !== undefined && !observedMatches) ||
    (result.state === "UNKNOWN" && result.next_action === "refresh_read_only_search" && result.observed === undefined);
  if (!result.synthetic_only || !stateActionMatches ||
    permission.operation !== PAYPAL_TRANSACTION_RECONCILIATION_OPERATION ||
    permission.provider_operation !== PAYPAL_TRANSACTION_RECONCILIATION_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_TRANSACTION_RECONCILIATION_SCOPE || permission.access !== "read_only" ||
    !permission.owner_confirmed || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified" ||
    expected.transaction_id !== PAYPAL_TRANSACTION_RECONCILIATION_REFERENCE || expected.occurred_at !== "2026-11-03T14:00:00Z" || expected.status !== "S" ||
    expected.gross_amount !== "24.50" || expected.currency_code !== "USD" ||
    receipt.operation !== PAYPAL_TRANSACTION_RECONCILIATION_OPERATION ||
    receipt.provider_operation !== PAYPAL_TRANSACTION_RECONCILIATION_PROVIDER_OPERATION ||
    receipt.exact_oauth_scope !== PAYPAL_TRANSACTION_RECONCILIATION_SCOPE || receipt.outcome !== result.state ||
    receipt.provider !== "deterministic_synthetic_fake" || !receipt.synthetic_only || !receipt.read_only ||
    receipt.external_provider_contacted || receipt.provider_writes_attempted || receipt.persisted || receipt.automatic_action !== "none") {
    throw new Error("Transaction reconciliation response did not match the synthetic read-only contract.");
  }
  if (result.observed && (!/^[DPSV]$/.test(result.observed.status) || Number.isNaN(Date.parse(result.observed.occurred_at)) ||
    !/^-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$/.test(result.observed.gross_amount) ||
    !/^[A-Z]{3}$/.test(result.observed.currency_code))) {
    throw new Error("Transaction reconciliation response contained an invalid summary row.");
  }
  if (result.search_receipt && (result.search_receipt.operation !== "paypal.transaction.search.read" ||
    result.search_receipt.exact_oauth_scope !== PAYPAL_TRANSACTION_RECONCILIATION_SCOPE ||
    result.search_receipt.provider !== "deterministic_synthetic_fake" || !result.search_receipt.synthetic_only ||
    !result.search_receipt.read_only || result.search_receipt.external_provider_contacted ||
    result.search_receipt.provider_writes_attempted || result.search_receipt.maximum_results !== 2 ||
    !Number.isInteger(result.search_receipt.result_count) || result.search_receipt.result_count < 0 || result.search_receipt.result_count > 2 ||
    !Number.isInteger(result.search_receipt.provider_attempts) || result.search_receipt.provider_attempts < 1 || result.search_receipt.provider_attempts > 2 ||
    ((result.state === "MATCHED_SYNTHETIC_FIXTURE" || result.state === "MISMATCH_REVIEW") &&
      (result.search_receipt.result_count !== 1 || result.search_receipt.has_more)) ||
    (result.state === "UNKNOWN" && result.search_receipt.result_count === 1 && !result.search_receipt.has_more))) {
    throw new Error("Transaction search receipt did not match the synthetic read-only contract.");
  }
}

export async function requestSyntheticPayPalTransactionReconciliationPreview(
  confirmReadOnlyReconciliation: boolean,
  options: RequestOptions = {},
): Promise<SyntheticPayPalTransactionReconciliationPreview> {
  const body = buildSyntheticPayPalTransactionReconciliationPreviewRequest(confirmReadOnlyReconciliation);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/transactions/reconciliation-preview", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const result = await readJSON<SyntheticPayPalTransactionReconciliationPreview>(response);
  assertSafePreview(result);
  return result;
}

function formatState(state: SyntheticPayPalTransactionReconciliationPreview["state"]) {
  if (state === "MATCHED_SYNTHETIC_FIXTURE") return "Matched synthetic fixture";
  if (state === "MISMATCH_REVIEW") return "Mismatch needs owner review";
  return "UNKNOWN: read-only verification needed";
}

export function PayPalTransactionReconciliationSummary({ result }: { result: SyntheticPayPalTransactionReconciliationPreview }) {
  return (
    <article className="bhg-paypal-recon__summary" aria-labelledby="paypal-recon-summary-title">
      <header>
        <div><p className="bhg-paypal-recon__eyebrow">Advisory comparison</p><h3 id="paypal-recon-summary-title">{formatState(result.state)}</h3></div>
        <span>{result.expected.transaction_id}</span>
      </header>
      <p>{result.reason}</p>
      <dl>
        <div><dt>Expected fixture</dt><dd>{result.expected.status} · {result.expected.gross_amount} {result.expected.currency_code}</dd></div>
        {result.observed && <div><dt>Observed synthetic row</dt><dd>{result.observed.status} · {result.observed.gross_amount} {result.observed.currency_code}</dd></div>}
        <div><dt>Next step</dt><dd>{result.next_action.replaceAll("_", " ")}</dd></div>
      </dl>
      <p className="bhg-paypal-recon__notice">No payment record changed. UNKNOWN remains unresolved and can only be checked again with a new read-only search.</p>
      <details className="bhg-paypal-recon__receipt">
        <summary>Redacted preview receipt</summary>
        <dl>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Provider operation</dt><dd><code>{result.receipt.provider_operation}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Provider</dt><dd>{result.receipt.provider}</dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
          <div><dt>Provider writes attempted</dt><dd>{result.receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
          <div><dt>Persisted</dt><dd>{result.receipt.persisted ? "Yes" : "No"}</dd></div>
          <div><dt>Automatic action</dt><dd>{result.receipt.automatic_action}</dd></div>
        </dl>
      </details>
    </article>
  );
}

export default function PayPalTransactionReconciliationPreviewPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalTransactionReconciliationPreview | null>(null);
  const inFlight = useRef(false);
  const deliberateConsent = useRef(false);

  async function preview() {
    if (inFlight.current || !deliberateConsent.current || !confirmed) return;
    inFlight.current = true;
    deliberateConsent.current = false;
    setConfirmed(false);
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticPayPalTransactionReconciliationPreview(true));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic reconciliation preview could not be completed.");
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }

  return (
    <section className="bhg-paypal-recon" aria-labelledby="paypal-recon-title">
      <header className="bhg-paypal-recon__header">
        <div><p className="bhg-paypal-recon__eyebrow">F21 PAYPAL PORTFOLIO · TRANSACTION SEARCH</p><h2 id="paypal-recon-title">Compare one synthetic transaction</h2></div>
        <span>Synthetic only</span>
      </header>
      <p className="bhg-paypal-recon__disclosure">This local preview checks one fixed synthetic reference against a deterministic fake. It does not read credentials, contact PayPal, save a reconciliation result, or change a payment record. Merchant permission remains unqualified.</p>
      <div className="bhg-paypal-recon__scope">
        <h3>Documented read contract</h3>
        <p><code>{PAYPAL_TRANSACTION_RECONCILIATION_OPERATION}</code> · <code>{PAYPAL_TRANSACTION_RECONCILIATION_PROVIDER_OPERATION}</code></p>
        <p>PayPal documents the exact scope <code>{PAYPAL_TRANSACTION_RECONCILIATION_SCOPE}</code> as Transactions Search. The call uses the read endpoint only; no payment recording, refund, capture, or other provider write is available here.</p>
        <p>The PayPal reference is fixed to <code>{PAYPAL_TRANSACTION_RECONCILIATION_REFERENCE}</code>. A missing, duplicate, truncated, or unavailable read stays UNKNOWN and requires another read-only search; this preview never retries a write or infers that no payment occurred.</p>
      </div>
      <label className="bhg-paypal-recon__confirm">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => {
          if (inFlight.current) return;
          deliberateConsent.current = event.target.checked;
          setConfirmed(event.target.checked);
        }} />
        <span>I confirm this synthetic-only read-only reconciliation preview.</span>
      </label>
      <button type="button" onClick={() => void preview()} disabled={busy || !confirmed}>
        {busy ? "Comparing synthetic fixture…" : "Preview synthetic comparison"}
      </button>
      {error && <p role="alert" className="bhg-paypal-recon__error">{error}</p>}
      {result && <PayPalTransactionReconciliationSummary result={result} />}
    </section>
  );
}
