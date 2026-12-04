import { useState } from "react";
import type { FormEvent } from "react";
import "./paypal-payout-batch-read.css";

export const PAYPAL_PAYOUT_BATCH_SHOW_OPERATION = "paypal.payouts.batch.show.read";
export const PAYPAL_PAYOUT_BATCH_SHOW_PROVIDER_OPERATION = "GET /v1/payments/payouts/{id}";
export const PAYPAL_PAYOUTS_READ_SCOPE = "https://uri.paypal.com/payments/payouts";
export const PAYPAL_PAYOUTS_SCOPE_DESCRIPTION = "Payout to a list of recipients";
export const PAYPAL_PAYOUT_BATCH_MAX_ITEMS = 10;
export const PAYPAL_PAYOUT_BATCH_SYNTHETIC_ID = "SYNTHETIC-PAYOUT-BATCH-001";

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

export type SyntheticPayPalPayoutBatchSummary = {
  batch_id: string;
  label: string;
  status: string;
  time_created: string;
  time_completed?: string;
  amount: { currency: string; value: string };
  fees: { currency: string; value: string };
  item_count: number;
  item_status_counts: Array<{ status: string; count: number }>;
};

export type SyntheticPayPalPayoutBatchReadReceipt = {
  receipt_id: string;
  receipt_sha256: string;
  created_at: string;
  operation: string;
  provider_operation: string;
  exact_oauth_scope: string;
  query_sha256: string;
  result_sha256: string;
  item_count: number;
  maximum_items: number;
  provider_attempts: number;
  provider: string;
  synthetic_only: boolean;
  read_only: boolean;
  external_provider_contacted: boolean;
  provider_writes_attempted: boolean;
};

export type SyntheticPayPalPayoutBatchShowResponse = {
  synthetic_only: boolean;
  permission: PermissionReceipt;
  batch: SyntheticPayPalPayoutBatchSummary;
  receipt: SyntheticPayPalPayoutBatchReadReceipt;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalPayoutBatchShowRequest(input: {
  batchID: string;
  confirmReadOnlyShow: boolean;
}) {
  if (!input.confirmReadOnlyShow) {
    throw new Error("Confirm this synthetic-only read-only payout batch review before continuing.");
  }
  if (input.batchID !== PAYPAL_PAYOUT_BATCH_SYNTHETIC_ID) {
    throw new Error("Only the fixed synthetic payout batch can be reviewed.");
  }
  return { batch_id: input.batchID, confirm_read_only_show: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new Error(`PayPal payout batch read returned an invalid response (HTTP ${response.status}).`);
  }
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `PayPal payout batch read failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

function assertSafePayoutBatchResponse(result: SyntheticPayPalPayoutBatchShowResponse) {
  const permission = result.permission;
  const receipt = result.receipt;
  if (!result.synthetic_only || permission.operation !== PAYPAL_PAYOUT_BATCH_SHOW_OPERATION ||
    permission.provider_operation !== PAYPAL_PAYOUT_BATCH_SHOW_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_PAYOUTS_READ_SCOPE || permission.access !== "read_only" ||
    !permission.owner_confirmed || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified" ||
    receipt.operation !== PAYPAL_PAYOUT_BATCH_SHOW_OPERATION ||
    receipt.provider_operation !== PAYPAL_PAYOUT_BATCH_SHOW_PROVIDER_OPERATION ||
    receipt.exact_oauth_scope !== PAYPAL_PAYOUTS_READ_SCOPE || receipt.provider !== "deterministic_synthetic_fake" ||
    !receipt.synthetic_only || !receipt.read_only || receipt.external_provider_contacted || receipt.provider_writes_attempted ||
    receipt.item_count !== result.batch.item_count || result.batch.batch_id !== PAYPAL_PAYOUT_BATCH_SYNTHETIC_ID ||
    result.batch.item_count > PAYPAL_PAYOUT_BATCH_MAX_ITEMS ||
    result.batch.item_status_counts.reduce((total, item) => total + item.count, 0) !== result.batch.item_count) {
    throw new Error("PayPal payout batch response did not match the synthetic read-only contract.");
  }
}

export async function requestSyntheticPayPalPayoutBatchShow(
  input: { batchID: string; confirmReadOnlyShow: boolean },
  options: RequestOptions = {},
): Promise<SyntheticPayPalPayoutBatchShowResponse> {
  const body = buildSyntheticPayPalPayoutBatchShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/payouts/batch/show", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const result = await readJSON<SyntheticPayPalPayoutBatchShowResponse>(response);
  assertSafePayoutBatchResponse(result);
  return result;
}

export function PayPalPayoutBatchSummary({ result }: { result: SyntheticPayPalPayoutBatchShowResponse }) {
  return (
    <article className="bhg-paypal-payout-batch__summary" aria-labelledby="paypal-payout-batch-summary-title">
      <header>
        <div><p className="bhg-paypal-payout-batch__eyebrow">Synthetic payout batch</p><h3 id="paypal-payout-batch-summary-title">{result.batch.label}</h3></div>
        <span>{result.batch.status}</span>
      </header>
      <dl>
        <div><dt>Batch fixture</dt><dd><code>{result.batch.batch_id}</code></dd></div>
        <div><dt>Total amount</dt><dd>{result.batch.amount.currency} {result.batch.amount.value}</dd></div>
        <div><dt>Fees</dt><dd>{result.batch.fees.currency} {result.batch.fees.value}</dd></div>
        <div><dt>Items in fixture</dt><dd>{result.batch.item_count}</dd></div>
        <div><dt>Created</dt><dd>{result.batch.time_created}</dd></div>
        {result.batch.time_completed && <div><dt>Completed</dt><dd>{result.batch.time_completed}</dd></div>}
      </dl>
      <h4>Item status totals</h4>
      <ul>{result.batch.item_status_counts.map((item) => <li key={item.status}><strong>{item.status}</strong><span>{item.count}</span></li>)}</ul>
      <p className="bhg-paypal-payout-batch__redaction">Recipient identity, per-item transaction IDs, notes, error text, and action links are omitted.</p>
      <details className="bhg-paypal-payout-batch__receipt">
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

export default function PayPalPayoutBatchReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalPayoutBatchShowResponse | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function loadBatch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    setResult(null);
    setBusy(true);
    try {
      setResult(await requestSyntheticPayPalPayoutBatchShow({
        batchID: PAYPAL_PAYOUT_BATCH_SYNTHETIC_ID,
        confirmReadOnlyShow: confirmed,
      }));
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "The synthetic payout batch could not be read.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="bhg-paypal-payout-batch" aria-labelledby="paypal-payout-batch-title">
      <header className="bhg-paypal-payout-batch__header">
        <div><p className="bhg-paypal-payout-batch__eyebrow">F21 PAYPAL PORTFOLIO · PAYOUTS</p><h2 id="paypal-payout-batch-title">Review a payout batch</h2></div>
        <span>Synthetic only</span>
      </header>
      <p className="bhg-paypal-payout-batch__disclosure">Synthetic rehearsal only. This panel reads one deterministic local fixture. It does not read credentials, contact PayPal, store merchant payout data, or change provider state.</p>
      <div className="bhg-paypal-payout-batch__scope">
        <h3>Documented read contract</h3>
        <p><code>{PAYPAL_PAYOUT_BATCH_SHOW_OPERATION}</code> · <code>{PAYPAL_PAYOUT_BATCH_SHOW_PROVIDER_OPERATION}</code></p>
        <p>PayPal documents OAuth scope <code>{PAYPAL_PAYOUTS_READ_SCOPE}</code> as “{PAYPAL_PAYOUTS_SCOPE_DESCRIPTION}.” PayPal describes Payouts as sending disbursements to multiple recipients, so this permission is payout-capable and broader than a read-only grant. The local fixture review performs no provider request or write. Merchant permission remains unqualified.</p>
        <p>Only the fixed synthetic batch ID is accepted. At most {PAYPAL_PAYOUT_BATCH_MAX_ITEMS} item statuses are summarized; recipient details, messages, errors, transaction IDs, and action links are omitted.</p>
      </div>
      <form className="bhg-paypal-payout-batch__form" onSubmit={(event) => void loadBatch(event)}>
        <p><span>Batch fixture</span> <code>{PAYPAL_PAYOUT_BATCH_SYNTHETIC_ID}</code></p>
        <label className="bhg-paypal-payout-batch__confirm">
          <input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} />
          I confirm this synthetic-only read-only payout batch review.
        </label>
        <button type="submit" disabled={busy || !confirmed}>{busy ? "Reading…" : "Review synthetic batch"}</button>
      </form>
      <div role={error ? "alert" : "status"} aria-live="polite" className={error ? "bhg-paypal-payout-batch__error" : "bhg-paypal-payout-batch__status"}>{error}</div>
      {result && <PayPalPayoutBatchSummary result={result} />}
    </section>
  );
}
