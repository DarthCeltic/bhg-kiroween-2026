import { useRef, useState } from "react";
import type { FormEvent } from "react";
import "./paypal-refund-read.css";

export const PAYPAL_REFUND_SHOW_OPERATION = "paypal.payments.refunds.show.read";
export const PAYPAL_REFUND_SHOW_PROVIDER_OPERATION = "GET /v2/payments/refunds/{refund_id}";
export const PAYPAL_REFUND_SCOPE = "https://uri.paypal.com/services/payments/refund";
export const PAYPAL_REFUND_SCOPE_DESCRIPTION = "Permission to initiate a refund on a capture transaction";
export const PAYPAL_REFUND_SYNTHETIC_ID = "SYNTHETIC-REFUND-001";
const syntheticRefundQuerySHA256 = "467a048ad882ee3c55ae5b058cfebc5aef4129ddceb7e989dfa7f7dc91f9e4c4";
const sha256Pattern = /^[a-f0-9]{64}$/;
const utcTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/;
const refundMoneyPattern = /^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$/;
const refundStatuses = new Set(["COMPLETED", "PENDING", "CANCELLED"]);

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

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasExactKeys(value: Record<string, unknown>, required: string[]): boolean {
  const keys = Object.keys(value);
  return keys.length === required.length &&
    required.every((key) => Object.hasOwn(value, key));
}

function isUTCTimestamp(value: unknown): value is string {
  return typeof value === "string" && utcTimestampPattern.test(value) && Number.isFinite(Date.parse(value));
}

function isMoney(value: unknown): value is Money {
  return isRecord(value) && hasExactKeys(value, ["currency_code", "value"]) &&
    typeof value.currency_code === "string" && /^[A-Z]{3}$/.test(value.currency_code) &&
    typeof value.value === "string" && refundMoneyPattern.test(value.value);
}

export function isSyntheticPayPalRefundShowResponse(value: unknown): value is SyntheticPayPalRefundShowResponse {
  if (!isRecord(value) || !hasExactKeys(value, ["synthetic_only", "permission", "refund", "receipt"]) ||
    value.synthetic_only !== true) return false;
  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, [
    "operation", "provider_operation", "exact_oauth_scope", "scope_description", "access",
    "owner_confirmed", "local_execution", "provider_permission_state",
  ]) || permission.operation !== PAYPAL_REFUND_SHOW_OPERATION ||
    permission.provider_operation !== PAYPAL_REFUND_SHOW_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_REFUND_SCOPE ||
    permission.scope_description !== PAYPAL_REFUND_SCOPE_DESCRIPTION ||
    permission.access !== "read_only" || permission.owner_confirmed !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;
  const refund = value.refund;
  if (!isRecord(refund) || !hasExactKeys(refund, [
    "refund_id", "status", "amount", "gross_amount", "paypal_fee", "net_amount",
    "total_refunded_amount", "create_time", "update_time",
  ]) || refund.refund_id !== PAYPAL_REFUND_SYNTHETIC_ID ||
    typeof refund.status !== "string" || !refundStatuses.has(refund.status) ||
    !isUTCTimestamp(refund.create_time) || !isUTCTimestamp(refund.update_time) ||
    Date.parse(refund.update_time) < Date.parse(refund.create_time)) return false;
  const baseAmount = refund.amount;
  if (!isMoney(baseAmount)) return false;
  const amounts = [refund.gross_amount, refund.paypal_fee, refund.net_amount, refund.total_refunded_amount];
  if (!amounts.every(isMoney) || !amounts.every((amount) => amount.currency_code === baseAmount.currency_code)) return false;
  const receipt = value.receipt;
  if (!isRecord(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope",
    "query_sha256", "result_sha256", "maximum_results", "provider_attempts", "provider",
    "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^prr_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    typeof receipt.receipt_sha256 === "string" && sha256Pattern.test(receipt.receipt_sha256) &&
    receipt.receipt_id === `prr_${receipt.receipt_sha256.slice(0, 24)}` &&
    isUTCTimestamp(receipt.created_at) && receipt.operation === PAYPAL_REFUND_SHOW_OPERATION &&
    receipt.provider_operation === PAYPAL_REFUND_SHOW_PROVIDER_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_REFUND_SCOPE &&
    receipt.query_sha256 === syntheticRefundQuerySHA256 &&
    typeof receipt.result_sha256 === "string" && sha256Pattern.test(receipt.result_sha256) &&
    receipt.maximum_results === 1 && receipt.provider_attempts === 1 &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true &&
    receipt.read_only === true && receipt.external_provider_contacted === false &&
    receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalRefundShow(
  input: { refundID: string; confirmReadOnlyShow: boolean },
  options: RequestOptions = {},
): Promise<SyntheticPayPalRefundShowResponse> {
  const body = buildSyntheticPayPalRefundShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  let response: Response;
  try {
    response = await fetcher("/api/v1/execution/paypal/payments/refunds/show", {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local refund read could not be reached; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local refund read was denied or failed (HTTP ${response.status}); current state is UNKNOWN.`);
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The local refund response was malformed; current state is UNKNOWN.");
  }
  if (!isSyntheticPayPalRefundShowResponse(payload)) {
    throw new Error("The local refund response did not match the exact redacted contract; current state is UNKNOWN.");
  }
  return payload;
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
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Provider endpoint</dt><dd><code>{result.receipt.provider_operation}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>Provider</dt><dd>{result.receipt.provider}</dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
          <div><dt>Provider writes attempted</dt><dd>{result.receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Response-only; not durably stored. Provider permission remains {result.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </article>
  );
}

export default function PayPalRefundReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalRefundShowResponse | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const readInFlight = useRef(false);
  const deliberateConsent = useRef(false);

  async function loadRefund(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (readInFlight.current || !confirmed || !deliberateConsent.current) return;
    readInFlight.current = true;
    deliberateConsent.current = false;
    setConfirmed(false);
    setError("");
    setResult(null);
    setBusy(true);
    try {
      setResult(await requestSyntheticPayPalRefundShow({
        refundID: PAYPAL_REFUND_SYNTHETIC_ID,
        confirmReadOnlyShow: confirmed,
      }));
    } catch {
      setError("The synthetic refund read could not be completed; current state is UNKNOWN. Confirm again before a new local read.");
    } finally {
      readInFlight.current = false;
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
          <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => {
            if (readInFlight.current) return;
            deliberateConsent.current = event.target.checked;
            setConfirmed(event.target.checked);
          }} />
          I confirm this synthetic-only read-only refund review.
        </label>
        <button type="submit" disabled={busy || !confirmed}>{busy ? "Reading…" : "Review synthetic refund"}</button>
      </form>
      <div role={error ? "alert" : "status"} aria-live="polite" className={error ? "bhg-paypal-refund__error" : "bhg-paypal-refund__status"}>{error}</div>
      {result && <PayPalRefundSummary result={result} />}
    </section>
  );
}
