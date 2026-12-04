import { useRef, useState } from "react";
import "./paypal-order-read.css";

export const PAYPAL_ORDER_READ_OPERATION = "paypal.order.show.read";
export const PAYPAL_ORDER_READ_PROVIDER_OPERATION = "GET /v2/checkout/orders/{id}";
export const PAYPAL_ORDER_READ_SCOPE = "https://uri.paypal.com/services/payments/payment";
export const PAYPAL_ORDER_READ_SCOPE_DESCRIPTION = "Manage payments and checkout workflow; broader than this fixed read operation";
export const PAYPAL_ORDER_READ_MAX_UNITS = 10;
const syntheticOrderID = "SYNTHETICORDER001";
const syntheticOrderReference = "po_effc6ca5ee6192b2";
const syntheticOrderQuerySHA256 = "4bb02456da71eceac24c53d27b57165da72bed086f2df00c288d68243759809b";
const sha256Pattern = /^[a-f0-9]{64}$/;
const utcTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/;
const orderStatuses = new Set(["CREATED", "SAVED", "APPROVED", "PAYER_ACTION_REQUIRED", "VOIDED", "COMPLETED"]);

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

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasExactKeys(value: Record<string, unknown>, required: string[], optional: string[] = []): boolean {
  const keys = Object.keys(value);
  return required.every((key) => Object.hasOwn(value, key)) &&
    keys.every((key) => required.includes(key) || optional.includes(key));
}

function isUTCTimestamp(value: unknown): value is string {
  return typeof value === "string" && utcTimestampPattern.test(value) && Number.isFinite(Date.parse(value));
}

export function isSyntheticPayPalOrderReadResponse(
  value: unknown,
  query: ReturnType<typeof buildSyntheticPayPalOrderReadRequest>,
): value is SyntheticPayPalOrderReadResponse {
  if (query.order_id !== syntheticOrderID || !isRecord(value) ||
    !hasExactKeys(value, ["synthetic_only", "permission", "order", "receipt"]) || value.synthetic_only !== true) return false;
  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, [
    "operation", "provider_operation", "exact_oauth_scope", "scope_description", "access",
    "owner_confirmed", "local_execution", "provider_permission_state",
  ]) || permission.operation !== PAYPAL_ORDER_READ_OPERATION ||
    permission.provider_operation !== PAYPAL_ORDER_READ_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_ORDER_READ_SCOPE ||
    permission.scope_description !== PAYPAL_ORDER_READ_SCOPE_DESCRIPTION || permission.access !== "read_only" ||
    permission.owner_confirmed !== true || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;
  const order = value.order;
  if (!isRecord(order) || !hasExactKeys(order, [
    "order_reference", "intent", "status", "create_time", "purchase_unit_count", "purchase_units",
  ], ["update_time"]) || order.order_reference !== syntheticOrderReference ||
    (order.intent !== "CAPTURE" && order.intent !== "AUTHORIZE") ||
    typeof order.status !== "string" || !orderStatuses.has(order.status) ||
    !isUTCTimestamp(order.create_time) ||
    (order.update_time !== undefined && (!isUTCTimestamp(order.update_time) ||
      Date.parse(order.update_time) < Date.parse(order.create_time))) ||
    !Array.isArray(order.purchase_units) || order.purchase_units.length < 1 ||
    order.purchase_units.length > PAYPAL_ORDER_READ_MAX_UNITS ||
    order.purchase_unit_count !== order.purchase_units.length ||
    !order.purchase_units.every((unit) => isRecord(unit) && hasExactKeys(unit, ["currency_code", "amount"]) &&
      typeof unit.currency_code === "string" && /^[A-Z]{3}$/.test(unit.currency_code) &&
      typeof unit.amount === "string" && /^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$/.test(unit.amount))) return false;
  const receipt = value.receipt;
  if (!isRecord(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope",
    "query_sha256", "result_sha256", "result_count", "maximum_purchase_units", "provider_attempts",
    "provider", "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^por_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    typeof receipt.receipt_sha256 === "string" && sha256Pattern.test(receipt.receipt_sha256) &&
    receipt.receipt_id === `por_${receipt.receipt_sha256.slice(0, 24)}` && isUTCTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_ORDER_READ_OPERATION &&
    receipt.provider_operation === PAYPAL_ORDER_READ_PROVIDER_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_ORDER_READ_SCOPE &&
    receipt.query_sha256 === syntheticOrderQuerySHA256 &&
    typeof receipt.result_sha256 === "string" && sha256Pattern.test(receipt.result_sha256) &&
    receipt.result_count === order.purchase_units.length && receipt.maximum_purchase_units === PAYPAL_ORDER_READ_MAX_UNITS &&
    Number.isInteger(receipt.provider_attempts) && Number(receipt.provider_attempts) >= 1 &&
    Number(receipt.provider_attempts) <= 2 && receipt.provider === "deterministic_synthetic_fake" &&
    receipt.synthetic_only === true && receipt.read_only === true && receipt.external_provider_contacted === false &&
    receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalOrderRead(
  input: SyntheticPayPalOrderReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalOrderReadResponse> {
  const body = buildSyntheticPayPalOrderReadRequest(input);
  const fetcher = options.fetcher ?? fetch;
  let response: Response;
  try {
    response = await fetcher("/api/v1/execution/paypal/orders/show", {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local order lookup could not be reached; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local order lookup was denied or failed (HTTP ${response.status}); current state is UNKNOWN.`);
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The local order response was malformed; current state is UNKNOWN.");
  }
  if (!isSyntheticPayPalOrderReadResponse(payload, body)) {
    throw new Error("The local order response did not match the exact redacted contract; current state is UNKNOWN.");
  }
  return payload;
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
  const [orderID, setOrderID] = useState(syntheticOrderID);
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalOrderReadResponse | null>(null);
  const readInFlight = useRef(false);
  const deliberateConsent = useRef(false);

  function changeOrderID(value: string) {
    if (readInFlight.current) return;
    deliberateConsent.current = false;
    setConfirmed(false);
    setResult(null);
    setError("");
    setOrderID(value);
  }

  const readOrder = async () => {
    if (readInFlight.current || !confirmed || !deliberateConsent.current) return;
    readInFlight.current = true;
    deliberateConsent.current = false;
    setConfirmed(false);
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticPayPalOrderRead({ orderID, confirmReadOnlyLookup: confirmed }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic order lookup could not be completed; current state is UNKNOWN.");
    } finally {
      readInFlight.current = false;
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
        <input autoComplete="off" maxLength={36} value={orderID} disabled={busy} onChange={(event) => changeOrderID(event.target.value)} />
      </label>
      <p className="bhg-paypal-order__limit">
        Enter the included synthetic sample ID to inspect status, intent, timestamps, and at most {PAYPAL_ORDER_READ_MAX_UNITS} purchase-unit amounts. Payer, merchant, address, payment-source, item-description, and action-link fields are omitted.
      </p>
      <label className="bhg-paypal-order__consent">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => {
          if (readInFlight.current) return;
          deliberateConsent.current = event.target.checked;
          setConfirmed(event.target.checked);
        }} />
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
