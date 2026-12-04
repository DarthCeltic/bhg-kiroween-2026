import { useEffect, useRef, useState } from "react";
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
const sha256Pattern = /^[a-f0-9]{64}$/;
const utcTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/;
const validStatuses = new Set([
  "CANCELLED", "DELIVERED", "LOCAL_PICKUP", "ON_HOLD", "SHIPPED", "SHIPMENT_CREATED", "DROPPED_OFF",
  "IN_TRANSIT", "RETURNED", "LABEL_PRINTED", "ERROR", "UNCONFIRMED", "PICKUP_FAILED", "DELIVERY_DELAYED",
  "DELIVERY_SCHEDULED", "DELIVERY_FAILED", "INRETURN", "IN_PROCESS", "NEW", "VOID", "PROCESSED",
  "NOT_SHIPPED", "COMPLETED",
]);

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
  let body: T;
  try { body = await response.json() as T; }
  catch { throw new Error("The local tracking response was malformed; current state is UNKNOWN."); }
  if (!response.ok) throw new Error(`The local tracking read failed (HTTP ${response.status}); current state is UNKNOWN.`);
  return body;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasExactKeys(value: Record<string, unknown>, keys: string[]): boolean {
  const actual = Object.keys(value).sort();
  const expected = [...keys].sort();
  return actual.length === expected.length && actual.every((key, index) => key === expected[index]);
}

function isUTCTimestamp(value: unknown): value is string {
  return typeof value === "string" && utcTimestampPattern.test(value) && Number.isFinite(Date.parse(value));
}

function validDate(value: unknown): value is string {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

async function sha256Hex(value: string): Promise<string> {
  if (!globalThis.crypto?.subtle) throw new Error("secure_digest_unavailable");
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

function assertSafeTrackingResponse(result: unknown): asserts result is SyntheticPayPalTrackingShowResponse {
  if (!isRecord(result) || !hasExactKeys(result, ["synthetic_only", "permission", "tracking", "receipt"]) ||
    !isRecord(result.permission) || !isRecord(result.tracking) || !isRecord(result.receipt)) {
    throw new Error("PayPal tracking response did not match the synthetic read-only contract; current state is UNKNOWN.");
  }
  const permission = result.permission;
  const receipt = result.receipt;
  const tracking = result.tracking;
  if (!hasExactKeys(permission, [
    "operation", "provider_operation", "exact_oauth_scope", "scope_description", "access", "owner_confirmed",
    "local_execution", "provider_permission_state",
  ]) || !hasExactKeys(tracking, [
    "tracker_id", "status", "tracking_number_type", "shipment_date", "carrier", "quantity",
    "tracking_number_validated", "last_updated_time", "shipment_direction",
  ]) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope",
    "query_sha256", "result_sha256", "maximum_results", "provider_attempts", "provider", "synthetic_only",
    "read_only", "external_provider_contacted", "provider_writes_attempted",
  ]) || result.synthetic_only !== true || permission.operation !== PAYPAL_TRACKING_SHOW_OPERATION ||
    permission.provider_operation !== PAYPAL_TRACKING_SHOW_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_TRACKING_READ_SCOPE ||
    permission.scope_description !== PAYPAL_TRACKING_SCOPE_DESCRIPTION || permission.access !== "read_only" ||
    permission.owner_confirmed !== true || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified" || tracking.tracker_id !== PAYPAL_TRACKING_SYNTHETIC_LABEL ||
    typeof tracking.status !== "string" || !validStatuses.has(tracking.status) || tracking.tracking_number_type !== "CARRIER_PROVIDED" ||
    !validDate(tracking.shipment_date) || tracking.carrier !== "UPS" ||
    !Number.isInteger(tracking.quantity) || Number(tracking.quantity) < 1 || Number(tracking.quantity) > 20 ||
    typeof tracking.tracking_number_validated !== "boolean" || !isUTCTimestamp(tracking.last_updated_time) ||
    Date.parse(tracking.last_updated_time) < Date.parse(`${tracking.shipment_date}T00:00:00Z`) ||
    typeof tracking.shipment_direction !== "string" || !["FORWARD", "RETURN"].includes(tracking.shipment_direction) ||
    receipt.operation !== PAYPAL_TRACKING_SHOW_OPERATION || receipt.provider_operation !== PAYPAL_TRACKING_SHOW_PROVIDER_OPERATION ||
    receipt.exact_oauth_scope !== PAYPAL_TRACKING_READ_SCOPE || receipt.provider !== "deterministic_synthetic_fake" ||
    typeof receipt.receipt_id !== "string" || typeof receipt.receipt_sha256 !== "string" ||
    !sha256Pattern.test(receipt.receipt_sha256) || receipt.receipt_id !== `ptr_${receipt.receipt_sha256.slice(0, 24)}` ||
    !isUTCTimestamp(receipt.created_at) || typeof receipt.query_sha256 !== "string" ||
    !sha256Pattern.test(receipt.query_sha256) || typeof receipt.result_sha256 !== "string" ||
    !sha256Pattern.test(receipt.result_sha256) || receipt.synthetic_only !== true || receipt.read_only !== true ||
    receipt.external_provider_contacted !== false || receipt.provider_writes_attempted !== false ||
    receipt.maximum_results !== 1 || receipt.provider_attempts !== 1) {
    throw new Error("PayPal tracking response did not match the synthetic read-only contract; current state is UNKNOWN.");
  }
}

async function hasExactTrackingDigests(result: SyntheticPayPalTrackingShowResponse, trackerID: string): Promise<boolean> {
  const idSHA256 = await sha256Hex(`bhg/paypal-tracking-query-id/v1\n${trackerID}`);
  const querySHA256 = await sha256Hex(`bhg/paypal-tracking-show-query/v1\n${PAYPAL_TRACKING_SHOW_PROVIDER_OPERATION}\n${idSHA256}`);
  const resultSHA256 = await sha256Hex(JSON.stringify(result.tracking));
  const receiptSHA256 = await sha256Hex([
    "bhg/paypal-tracking-read-receipt/v1", PAYPAL_TRACKING_SHOW_OPERATION, PAYPAL_TRACKING_SHOW_PROVIDER_OPERATION,
    PAYPAL_TRACKING_READ_SCOPE, querySHA256, resultSHA256, result.receipt.created_at,
  ].join("\n"));
  return result.receipt.query_sha256 === querySHA256 && result.receipt.result_sha256 === resultSHA256 &&
    result.receipt.receipt_sha256 === receiptSHA256;
}

export async function requestSyntheticPayPalTrackingShow(
  input: { trackerID: string; confirmReadOnlyShow: boolean },
  options: RequestOptions = {},
): Promise<SyntheticPayPalTrackingShowResponse> {
  const body = buildSyntheticPayPalTrackingShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  let response: Response;
  try {
    response = await fetcher("/api/v1/execution/paypal/shipping/trackers/show", {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local tracking read could not be reached; current state is UNKNOWN.");
  }
  const result = await readJSON<unknown>(response);
  assertSafeTrackingResponse(result);
  let exactDigests = false;
  try { exactDigests = await hasExactTrackingDigests(result, input.trackerID); }
  catch { /* Digest failure leaves the result unavailable. */ }
  if (!exactDigests) throw new Error("The local tracking receipt did not match the exact read; current state is UNKNOWN.");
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
  const readInFlight = useRef(false);
  const deliberateConsent = useRef(false);
  const actionGeneration = useRef(0);
  const actionToken = actionGeneration.current;

  useEffect(() => () => {
    actionGeneration.current += 1;
    deliberateConsent.current = false;
  }, []);

  async function loadTracker() {
    if (readInFlight.current || actionToken !== actionGeneration.current || !confirmed || !deliberateConsent.current) return;
    readInFlight.current = true;
    actionGeneration.current += 1;
    const generation = actionGeneration.current;
    deliberateConsent.current = false;
    setConfirmed(false);
    setError("");
    setResult(null);
    setBusy(true);
    try {
      const next = await requestSyntheticPayPalTrackingShow({
        trackerID: PAYPAL_TRACKING_SYNTHETIC_ID,
        confirmReadOnlyShow: confirmed,
      });
      if (generation === actionGeneration.current) setResult(next);
    } catch (cause) {
      if (generation === actionGeneration.current) {
        setError(cause instanceof Error ? cause.message : "The synthetic tracking detail could not be read; current state is UNKNOWN.");
      }
    } finally {
      readInFlight.current = false;
      if (generation === actionGeneration.current) setBusy(false);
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
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => {
          if (readInFlight.current || actionToken !== actionGeneration.current) return;
          actionGeneration.current += 1;
          deliberateConsent.current = event.target.checked;
          setConfirmed(event.target.checked);
          setError("");
          setResult(null);
        }} />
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
