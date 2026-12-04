import { useState } from "react";
import "./paypal-tracking-read.css";

export const PAYPAL_TRACKING_SHOW_OPERATION = "paypal.shipping.trackers.show.read";
export const PAYPAL_TRACKING_SHOW_PROVIDER_OPERATION = "GET /v1/shipping/trackers/{id}";
export const PAYPAL_TRACKING_READ_SCOPE = "https://uri.paypal.com/services/shipping/trackers/read";
export const PAYPAL_TRACKING_READWRITE_SCOPE = "https://uri.paypal.com/services/shipping/trackers/readwrite";
export const PAYPAL_TRACKING_SCOPE_DESCRIPTION = "Retrieve tracking information";
export const PAYPAL_TRACKING_SYNTHETIC_ID = "SYNTHETICTXN001-SYNTHETICTRACK001";
export const PAYPAL_TRACKING_SYNTHETIC_LABEL = "SYNTHETIC-TRACKER-001";

export type SyntheticPayPalTrackingShowResponse = {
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
  tracking: {
    tracker_id: string;
    status: string;
    tracking_number_type: string;
    shipment_date: string;
    carrier: string;
    quantity: number;
    tracking_number_validated: boolean;
    last_updated_time: string;
    shipment_direction: string;
  };
  receipt: {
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
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalTrackingShowRequest(input: { trackerID: string; confirmReadOnlyShow: boolean }) {
  if (!input.confirmReadOnlyShow) {
    throw new Error("Confirm this synthetic-only read-only tracking review before continuing.");
  }
  if (input.trackerID !== PAYPAL_TRACKING_SYNTHETIC_ID) {
    throw new Error("Only the fixed synthetic tracker can be reviewed.");
  }
  return { tracker_id: input.trackerID, confirm_read_only_show: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new Error(`PayPal tracking read returned an invalid response (HTTP ${response.status}).`);
  }
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `PayPal tracking read failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

function assertSafeTrackingResponse(result: SyntheticPayPalTrackingShowResponse) {
  if (typeof result !== "object" || result === null || !result.permission || !result.tracking || !result.receipt) {
    throw new Error("PayPal tracking response did not match the synthetic read-only contract.");
  }
  const permission = result.permission;
  const receipt = result.receipt;
  const tracking = result.tracking;
  const validStatuses = [
    "CANCELLED", "DELIVERED", "LOCAL_PICKUP", "ON_HOLD", "SHIPPED", "SHIPMENT_CREATED", "DROPPED_OFF",
    "IN_TRANSIT", "RETURNED", "LABEL_PRINTED", "ERROR", "UNCONFIRMED", "PICKUP_FAILED", "DELIVERY_DELAYED",
    "DELIVERY_SCHEDULED", "DELIVERY_FAILED", "INRETURN", "IN_PROCESS", "NEW", "VOID", "PROCESSED",
    "NOT_SHIPPED", "COMPLETED",
  ];
  if (!result.synthetic_only || permission.operation !== PAYPAL_TRACKING_SHOW_OPERATION ||
    permission.provider_operation !== PAYPAL_TRACKING_SHOW_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_TRACKING_READ_SCOPE ||
    permission.scope_description !== PAYPAL_TRACKING_SCOPE_DESCRIPTION || permission.access !== "read_only" ||
    !permission.owner_confirmed || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified" || tracking.tracker_id !== PAYPAL_TRACKING_SYNTHETIC_LABEL ||
    !validStatuses.includes(tracking.status) || tracking.tracking_number_type !== "CARRIER_PROVIDED" ||
    !/^\d{4}-\d{2}-\d{2}$/.test(tracking.shipment_date) || tracking.carrier !== "UPS" ||
    !Number.isInteger(tracking.quantity) || tracking.quantity < 1 || tracking.quantity > 20 ||
    typeof tracking.tracking_number_validated !== "boolean" || Number.isNaN(Date.parse(tracking.last_updated_time)) ||
    !["FORWARD", "RETURN"].includes(tracking.shipment_direction) ||
    receipt.operation !== PAYPAL_TRACKING_SHOW_OPERATION || receipt.provider_operation !== PAYPAL_TRACKING_SHOW_PROVIDER_OPERATION ||
    receipt.exact_oauth_scope !== PAYPAL_TRACKING_READ_SCOPE || receipt.provider !== "deterministic_synthetic_fake" ||
    !receipt.synthetic_only || !receipt.read_only || receipt.external_provider_contacted || receipt.provider_writes_attempted ||
    receipt.maximum_results !== 1 || receipt.provider_attempts !== 1) {
    throw new Error("PayPal tracking response did not match the synthetic read-only contract.");
  }
}

export async function requestSyntheticPayPalTrackingShow(
  input: { trackerID: string; confirmReadOnlyShow: boolean },
  options: RequestOptions = {},
): Promise<SyntheticPayPalTrackingShowResponse> {
  const body = buildSyntheticPayPalTrackingShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/shipping/trackers/show", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const result = await readJSON<SyntheticPayPalTrackingShowResponse>(response);
  assertSafeTrackingResponse(result);
  return result;
}

export function PayPalTrackingSummary({ result }: { result: SyntheticPayPalTrackingShowResponse }) {
  return (
    <article className="bhg-paypal-tracking__summary" aria-labelledby="paypal-tracking-summary-title">
      <header>
        <div><p className="bhg-paypal-tracking__eyebrow">Synthetic tracker status</p><h3 id="paypal-tracking-summary-title">{result.tracking.status}</h3></div>
        <span>{result.tracking.carrier}</span>
      </header>
      <dl>
        <div><dt>Tracker fixture</dt><dd>{PAYPAL_TRACKING_SYNTHETIC_LABEL}</dd></div>
        <div><dt>Shipment date</dt><dd>{result.tracking.shipment_date}</dd></div>
        <div><dt>Quantity</dt><dd>{result.tracking.quantity}</dd></div>
        <div><dt>Validated by carrier</dt><dd>{result.tracking.tracking_number_validated ? "Yes" : "No"}</dd></div>
        <div><dt>Direction</dt><dd>{result.tracking.shipment_direction}</dd></div>
        <div><dt>Last updated</dt><dd>{result.tracking.last_updated_time}</dd></div>
      </dl>
      <p className="bhg-paypal-tracking__redaction">Tracking number, buyer/account identity, postage details, free text, notification fields, and action links are omitted.</p>
      <details className="bhg-paypal-tracking__receipt">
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

export default function PayPalTrackingReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalTrackingShowResponse | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function loadTracker() {
    setError("");
    setResult(null);
    setBusy(true);
    try {
      setResult(await requestSyntheticPayPalTrackingShow({
        trackerID: PAYPAL_TRACKING_SYNTHETIC_ID,
        confirmReadOnlyShow: confirmed,
      }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic tracking detail could not be read.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="bhg-paypal-tracking" aria-labelledby="paypal-tracking-title">
      <header className="bhg-paypal-tracking__header">
        <div><p className="bhg-paypal-tracking__eyebrow">F21 PAYPAL PORTFOLIO · ADD TRACKING</p><h2 id="paypal-tracking-title">Review shipment status</h2></div>
        <span>Synthetic only</span>
      </header>
      <p className="bhg-paypal-tracking__disclosure">Synthetic rehearsal only. This panel reads one fixed deterministic fixture. It does not read credentials, contact PayPal, store merchant tracking data, or change provider state.</p>
      <div className="bhg-paypal-tracking__scope">
        <h3>Documented read contract</h3>
        <p><code>{PAYPAL_TRACKING_SHOW_OPERATION}</code> · <code>{PAYPAL_TRACKING_SHOW_PROVIDER_OPERATION}</code></p>
        <p>PayPal documents the exact read scope <code>{PAYPAL_TRACKING_READ_SCOPE}</code> as “{PAYPAL_TRACKING_SCOPE_DESCRIPTION}”. A separate scope <code>{PAYPAL_TRACKING_READWRITE_SCOPE}</code> allows tracking creation and updates. This preview uses only the read contract; merchant permission remains unqualified.</p>
        <p>Only the fixed synthetic tracker {PAYPAL_TRACKING_SYNTHETIC_LABEL} is accepted. Tracking numbers, buyer/account identity, postage details, free text, notification fields, URLs, and provider action links are omitted.</p>
      </div>
      <label className="bhg-paypal-tracking__confirm">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => setConfirmed(event.target.checked)} />
        <span>I confirm this synthetic-only read-only tracking review.</span>
      </label>
      <button type="button" onClick={() => void loadTracker()} disabled={busy || !confirmed}>
        {busy ? "Reading synthetic fixture…" : "Review synthetic tracker"}
      </button>
      {error && <p role="alert" className="bhg-paypal-tracking__error">{error}</p>}
      {result && <PayPalTrackingSummary result={result} />}
    </section>
  );
}
