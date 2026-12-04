import { useState } from "react";
import "./paypal-order-read.css";

export const PAYPAL_ORDER_READ_OPERATION = "paypal.order.show.read";
export const PAYPAL_ORDER_READ_PROVIDER_OPERATION = "GET /v2/checkout/orders/{id}";
export const PAYPAL_ORDER_READ_SCOPE = "https://uri.paypal.com/services/payments/payment";
export const PAYPAL_ORDER_READ_SCOPE_DESCRIPTION = "Manage payments and checkout workflow";
export const PAYPAL_ORDER_READ_MAX_UNITS = 10;

export type SyntheticPayPalOrderUnit = {
  currency_code: string;
  amount: string;
};

export type SyntheticPayPalOrderSummary = {
  order_reference: string;
  intent: string;
  status: string;
  create_time: string;
  update_time?: string;
  purchase_unit_count: number;
  purchase_units: SyntheticPayPalOrderUnit[];
};

export type SyntheticPayPalOrderReadResponse = {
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
  order: SyntheticPayPalOrderSummary;
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    query_sha256: string;
    result_sha256: string;
    result_count: number;
    maximum_purchase_units: number;
    provider_attempts: number;
    provider: string;
    synthetic_only: boolean;
    read_only: boolean;
    external_provider_contacted: boolean;
    provider_writes_attempted: boolean;
  };
};

export type SyntheticPayPalOrderReadInput = {
  orderID: string;
  confirmReadOnlyLookup: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalOrderReadRequest(input: SyntheticPayPalOrderReadInput) {
  if (!input.confirmReadOnlyLookup) {
    throw new Error("Confirm this synthetic-only read-only order lookup before continuing.");
  }
  const orderID = input.orderID.trim();
  if (!/^[A-Z0-9]{1,36}$/.test(orderID)) {
    throw new Error("Enter an uppercase alphanumeric order ID up to 36 characters.");
  }
  return { order_id: orderID, confirm_read_only_lookup: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Order lookup failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalOrderRead(
  input: SyntheticPayPalOrderReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalOrderReadResponse> {
  const body = buildSyntheticPayPalOrderReadRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/orders/show", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalOrderReadResponse>(response);
}

export function PayPalOrderReadSummary({ result }: { result: SyntheticPayPalOrderReadResponse }) {
  return (
    <div className="bhg-paypal-order__result" aria-label="Synthetic PayPal order summary">
      <div className="bhg-paypal-order__result-heading">
        <strong>Deterministic synthetic order</strong>
        <span>{result.order.status}</span>
      </div>
      <dl className="bhg-paypal-order__facts">
        <div><dt>Opaque order reference</dt><dd><code>{result.order.order_reference}</code></dd></div>
        <div><dt>Intent</dt><dd>{result.order.intent}</dd></div>
        <div><dt>Created</dt><dd><time dateTime={result.order.create_time}>{new Date(result.order.create_time).toLocaleString()}</time></dd></div>
        {result.order.update_time && <div><dt>Updated</dt><dd><time dateTime={result.order.update_time}>{new Date(result.order.update_time).toLocaleString()}</time></dd></div>}
        <div><dt>Purchase units</dt><dd>{result.order.purchase_unit_count}</dd></div>
      </dl>
      {result.order.purchase_units.length > 0 && (
        <div className="bhg-paypal-order__units" aria-label="Purchase unit amounts">
          {result.order.purchase_units.map((unit, index) => (
            <article key={`${unit.currency_code}-${index}`}>
              <span>Unit {index + 1}</span>
              <strong>{unit.amount} {unit.currency_code}</strong>
            </article>
          ))}
        </div>
      )}
      <details className="bhg-paypal-order__receipt">
        <summary>Redacted order-read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Provider operation</dt><dd><code>{result.receipt.provider_operation}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{result.receipt.receipt_sha256}</code></dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Response-only; not durably stored. Provider permission is {result.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </div>
  );
}

export default function PayPalOrderReadPanel() {
  const [orderID, setOrderID] = useState("SYNTHETICORDER001");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalOrderReadResponse | null>(null);

  const readOrder = async () => {
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticPayPalOrderRead({ orderID, confirmReadOnlyLookup: confirmed }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic order lookup could not be completed.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-order" aria-labelledby="paypal-order-title">
      <header className="bhg-paypal-order__header">
        <div>
          <p className="bhg-paypal-order__eyebrow">F21 PAYPAL PORTFOLIO · ORDER READ</p>
          <h2 id="paypal-order-title">Inspect a checkout order</h2>
        </div>
        <span>Read only</span>
      </header>
      <p className="bhg-paypal-order__disclosure">
        Synthetic rehearsal only. This standalone sample uses one deterministic local order; it does not read credentials or contact PayPal. The documented OAuth scope covers broader payment and checkout operations, so provider permission remains unqualified and this local route stays fixed to order lookup.
      </p>
      <div className="bhg-paypal-order__scope">
        <span>Operation <code>{PAYPAL_ORDER_READ_OPERATION}</code></span>
        <span>Documented provider operation <code>{PAYPAL_ORDER_READ_PROVIDER_OPERATION}</code></span>
        <span>Exact documented OAuth scope <code>{PAYPAL_ORDER_READ_SCOPE}</code></span>
        <span>PayPal scope description <code>{PAYPAL_ORDER_READ_SCOPE_DESCRIPTION}</code></span>
      </div>
      <label className="bhg-paypal-order__id">Synthetic order ID
        <input autoComplete="off" maxLength={36} value={orderID} onChange={(event) => setOrderID(event.target.value)} />
      </label>
      <p className="bhg-paypal-order__limit">
        Enter the included synthetic sample ID to inspect status, intent, timestamps, and at most {PAYPAL_ORDER_READ_MAX_UNITS} purchase-unit amounts. Payer, merchant, address, payment-source, item-description, and action-link fields are omitted.
      </p>
      <label className="bhg-paypal-order__consent">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => setConfirmed(event.target.checked)} />
        <span>I confirm this synthetic-only read-only order lookup.</span>
      </label>
      <div className="bhg-paypal-order__actions">
        <button type="button" onClick={() => void readOrder()} disabled={busy || !confirmed}>
          {busy ? "Reading synthetic order…" : "Read synthetic order"}
        </button>
      </div>
      {error && <p className="bhg-paypal-order__error" role="alert">{error}</p>}
      {result && <PayPalOrderReadSummary result={result} />}
      <p className="bhg-paypal-order__boundary">No order creation, update, authorization, capture, refund, or payment action is available in this slice.</p>
    </section>
  );
}
