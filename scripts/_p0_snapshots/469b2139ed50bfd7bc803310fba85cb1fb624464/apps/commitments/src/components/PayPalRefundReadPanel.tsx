import { useState } from "react";
import type { FormEvent } from "react";
import "./paypal-refund-read.css";

export const PAYPAL_REFUND_SHOW_OPERATION = "paypal.payments.refunds.show.read";
export const PAYPAL_REFUND_SHOW_PROVIDER_OPERATION = "GET /v2/payments/refunds/{refund_id}";
export const PAYPAL_REFUND_SCOPE = "https://uri.paypal.com/services/payments/refund";
export const PAYPAL_REFUND_SCOPE_DESCRIPTION = "Permission to initiate a refund on a capture transaction";
export const PAYPAL_REFUND_SYNTHETIC_ID = "SYNTHETIC-REFUND-001";

type PermissionReceipt = {
  operation: string;
  provider_operation: string;
  exact_oauth_scope: string;
  scope_description: string;
  access: string;
  owner_confirmed: boolean;
  local_execution: string;
  provider_permission_state: string;
};

type Money = { currency_code: string; value: string };

export type SyntheticPayPalRefundSummary = {
  refund_id: string;
  status: string;
  amount: Money;
  gross_amount: Money;
  paypal_fee: Money;
  net_amount: Money;
  total_refunded_amount: Money;
  create_time: string;
  update_time: string;
};

export type SyntheticPayPalRefundReadReceipt = {
  receipt_id: string;
  receipt_sha256: string;
  created_at: string;
  operation: string;
  provider_operation: string;
  exact_oauth_scope: string;
  query_sha256: string;
  result_sha256: string;
  maximum_results: number;
  provider_attempts: number;
  provider: string;
  synthetic_only: boolean;
  read_only: boolean;
  external_provider_contacted: boolean;
  provider_writes_attempted: boolean;
};

export type SyntheticPayPalRefundShowResponse = {
  synthetic_only: boolean;
  permission: PermissionReceipt;
  refund: SyntheticPayPalRefundSummary;
  receipt: SyntheticPayPalRefundReadReceipt;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalRefundShowRequest(input: { refundID: string; confirmReadOnlyShow: boolean }) {
  if (!input.confirmReadOnlyShow) {
    throw new Error("Confirm this synthetic-only read-only refund review before continuing.");
  }
  if (input.refundID !== PAYPAL_REFUND_SYNTHETIC_ID) {
    throw new Error("Only the fixed synthetic refund can be reviewed.");
  }
  return { refund_id: input.refundID, confirm_read_only_show: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new Error(`PayPal refund read returned an invalid response (HTTP ${response.status}).`);
  }
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `PayPal refund read failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

function assertSafeRefundResponse(result: SyntheticPayPalRefundShowResponse) {
  const permission = result.permission;
  const receipt = result.receipt;
  const refund = result.refund;
  if (!result.synthetic_only || permission.operation !== PAYPAL_REFUND_SHOW_OPERATION ||
    permission.provider_operation !== PAYPAL_REFUND_SHOW_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_REFUND_SCOPE || permission.access !== "read_only" ||
    !permission.owner_confirmed || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified" ||
    receipt.operation !== PAYPAL_REFUND_SHOW_OPERATION || receipt.provider_operation !== PAYPAL_REFUND_SHOW_PROVIDER_OPERATION ||
    receipt.exact_oauth_scope !== PAYPAL_REFUND_SCOPE || receipt.provider !== "deterministic_synthetic_fake" ||
    !receipt.synthetic_only || !receipt.read_only || receipt.external_provider_contacted || receipt.provider_writes_attempted ||
    receipt.maximum_results !== 1 || refund.refund_id !== PAYPAL_REFUND_SYNTHETIC_ID ||
    refund.amount.currency_code !== refund.gross_amount.currency_code ||
    refund.amount.currency_code !== refund.paypal_fee.currency_code ||
    refund.amount.currency_code !== refund.net_amount.currency_code ||
    refund.amount.currency_code !== refund.total_refunded_amount.currency_code) {
    throw new Error("PayPal refund response did not match the synthetic read-only contract.");
  }
}

export async function requestSyntheticPayPalRefundShow(
  input: { refundID: string; confirmReadOnlyShow: boolean },
  options: RequestOptions = {},
): Promise<SyntheticPayPalRefundShowResponse> {
  const body = buildSyntheticPayPalRefundShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/payments/refunds/show", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const result = await readJSON<SyntheticPayPalRefundShowResponse>(response);
  assertSafeRefundResponse(result);
  return result;
}

export function PayPalRefundSummary({ result }: { result: SyntheticPayPalRefundShowResponse }) {
  return (
    <article className="bhg-paypal-refund__summary" aria-labelledby="paypal-refund-summary-title">
      <header>
        <div><p className="bhg-paypal-refund__eyebrow">Synthetic refund</p><h3 id="paypal-refund-summary-title">{result.refund.status}</h3></div>
        <span>{result.refund.refund_id}</span>
      </header>
      <dl>
        <div><dt>Refund amount</dt><dd>{result.refund.amount.currency_code} {result.refund.amount.value}</dd></div>
        <div><dt>Gross amount</dt><dd>{result.refund.gross_amount.currency_code} {result.refund.gross_amount.value}</dd></div>
        <div><dt>PayPal fee</dt><dd>{result.refund.paypal_fee.currency_code} {result.refund.paypal_fee.value}</dd></div>
        <div><dt>Net amount</dt><dd>{result.refund.net_amount.currency_code} {result.refund.net_amount.value}</dd></div>
        <div><dt>Total refunded amount</dt><dd>{result.refund.total_refunded_amount.currency_code} {result.refund.total_refunded_amount.value}</dd></div>
        <div><dt>Created</dt><dd>{result.refund.create_time}</dd></div>
        <div><dt>Updated</dt><dd>{result.refund.update_time}</dd></div>
      </dl>
      <p className="bhg-paypal-refund__redaction">Refund notes, payee identity, invoice/custom/capture IDs, and provider action links are omitted. This summary is not an approval or reconciliation decision.</p>
      <details className="bhg-paypal-refund__receipt">
        <summary>Redacted local read receipt</summary>
        <dl>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Provider endpoint</dt><dd><code>{result.receipt.provider_operation}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Provider</dt><dd>{result.receipt.provider}</dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
          <div><dt>Provider writes attempted</dt><dd>{result.receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
        </dl>
      </details>
    </article>
  );
}

export default function PayPalRefundReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalRefundShowResponse | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function loadRefund(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    setResult(null);
    setBusy(true);
    try {
      setResult(await requestSyntheticPayPalRefundShow({
        refundID: PAYPAL_REFUND_SYNTHETIC_ID,
        confirmReadOnlyShow: confirmed,
      }));
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "The synthetic refund could not be read.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="bhg-paypal-refund" aria-labelledby="paypal-refund-title">
      <header className="bhg-paypal-refund__header">
        <div><p className="bhg-paypal-refund__eyebrow">F21 PAYPAL PORTFOLIO · PAYMENTS</p><h2 id="paypal-refund-title">Review refund status</h2></div>
        <span>Synthetic only</span>
      </header>
      <p className="bhg-paypal-refund__disclosure">Synthetic rehearsal only. This panel reads one deterministic local fixture. It does not read credentials, contact PayPal, store merchant refund data, or change provider state.</p>
      <div className="bhg-paypal-refund__scope">
        <h3>Documented read contract</h3>
        <p><code>{PAYPAL_REFUND_SHOW_OPERATION}</code> · <code>{PAYPAL_REFUND_SHOW_PROVIDER_OPERATION}</code></p>
        <p>PayPal documents OAuth scope <code>{PAYPAL_REFUND_SCOPE}</code> as “{PAYPAL_REFUND_SCOPE_DESCRIPTION}.” The same scope appears on refund-initiation, so it is broader than a read-only permission. This local fixture performs no provider request. It does not create or issue a refund; merchant permission remains unqualified.</p>
        <p>Only the fixed synthetic refund ID is accepted. Amounts and status are shown for later review; notes, payee identity, invoice/custom/capture IDs, and action links are omitted.</p>
      </div>
      <form className="bhg-paypal-refund__form" onSubmit={(event) => void loadRefund(event)}>
        <p><span>Refund fixture</span> <code>{PAYPAL_REFUND_SYNTHETIC_ID}</code></p>
        <label className="bhg-paypal-refund__confirm">
          <input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} />
          I confirm this synthetic-only read-only refund review.
        </label>
        <button type="submit" disabled={busy || !confirmed}>{busy ? "Reading…" : "Review synthetic refund"}</button>
      </form>
      <div role={error ? "alert" : "status"} aria-live="polite" className={error ? "bhg-paypal-refund__error" : "bhg-paypal-refund__status"}>{error}</div>
      {result && <PayPalRefundSummary result={result} />}
    </section>
  );
}
