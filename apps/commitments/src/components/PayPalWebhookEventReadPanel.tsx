import { useRef, useState } from "react";
import "./paypal-webhook-event-read.css";

export const PAYPAL_WEBHOOK_EVENT_READ_OPERATION = "paypal.webhooks.events.list.read";
export const PAYPAL_WEBHOOK_EVENT_READ_ENDPOINT = "GET /v1/notifications/webhooks-events";
export const PAYPAL_WEBHOOK_EVENT_READ_SCOPE = "https://uri.paypal.com/services/applications/webhooks";
export const PAYPAL_WEBHOOK_EVENT_READ_MAX_DAYS = 7;
export const PAYPAL_WEBHOOK_EVENT_READ_PAGE_SIZE = 10;
const sha256Pattern = /^[a-f0-9]{64}$/;
const utcTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/;
const syntheticEventResources = new Map([
  ["PAYMENT.CAPTURE.COMPLETED", "capture"],
  ["CUSTOMER.DISPUTE.CREATED", "dispute"],
  ["INVOICING.INVOICE.PAID", "invoice"],
]);

export type SyntheticPayPalWebhookEventSummary = {
  synthetic_alias: string;
  created_at: string;
  event_type: string;
  resource_type: string;
  payload_redacted: boolean;
};

export type SyntheticPayPalWebhookEventReadResult = {
  synthetic_only: boolean;
  start_time: string;
  end_time: string;
  permission: {
    operation: string;
    endpoint: string;
    exact_oauth_scope: string;
    access: string;
    scope_capability: string;
    synthetic_read_confirmed: boolean;
    broad_scope_acknowledged: boolean;
    local_execution: string;
    provider_permission_state: string;
  };
  events: SyntheticPayPalWebhookEventSummary[];
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    endpoint: string;
    exact_oauth_scope: string;
    query_sha256: string;
    result_sha256: string;
    start_time: string;
    end_time: string;
    event_count: number;
    page_size: number;
    provider_attempts: number;
    provider: string;
    payloads_redacted: boolean;
    synthetic_only: boolean;
    read_only: boolean;
    external_provider_contacted: boolean;
    provider_writes_attempted: boolean;
  };
};

export type SyntheticPayPalWebhookEventReadInput = {
  fromDate: string;
  toDate: string;
  confirmSyntheticRead: boolean;
  acknowledgeBroadWriteCapableScope: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

function validDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00.000Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

export function buildSyntheticPayPalWebhookEventReadRequest(input: SyntheticPayPalWebhookEventReadInput) {
  if (!input.confirmSyntheticRead) {
    throw new Error("Confirm the synthetic-only event preview before continuing.");
  }
  if (!input.acknowledgeBroadWriteCapableScope) {
    throw new Error("Acknowledge that the exact PayPal scope is broader and write-capable before continuing.");
  }
  if (!validDate(input.fromDate) || !validDate(input.toDate)) {
    throw new Error("Choose valid start and end dates.");
  }
  const days = (Date.parse(`${input.toDate}T00:00:00.000Z`) - Date.parse(`${input.fromDate}T00:00:00.000Z`)) / 86_400_000 + 1;
  if (days < 1 || days > PAYPAL_WEBHOOK_EVENT_READ_MAX_DAYS) {
    throw new Error(`Choose a date range of ${PAYPAL_WEBHOOK_EVENT_READ_MAX_DAYS} days or less.`);
  }
  return {
    start_time: `${input.fromDate}T00:00:00Z`,
    end_time: `${input.toDate}T23:59:59Z`,
    confirm_synthetic_read: true,
    acknowledge_broad_write_capable_scope: true,
  };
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

export function isSyntheticPayPalWebhookEventReadResult(
  value: unknown,
  query: ReturnType<typeof buildSyntheticPayPalWebhookEventReadRequest>,
): value is SyntheticPayPalWebhookEventReadResult {
  if (!isRecord(value) || !hasExactKeys(value, ["synthetic_only", "start_time", "end_time", "permission", "events", "receipt"]) ||
    value.synthetic_only !== true || value.start_time !== query.start_time || value.end_time !== query.end_time ||
    !Array.isArray(value.events) || value.events.length > PAYPAL_WEBHOOK_EVENT_READ_PAGE_SIZE ||
    !value.events.every((event, index) => isRecord(event) &&
      hasExactKeys(event, ["synthetic_alias", "created_at", "event_type", "resource_type", "payload_redacted"]) &&
      event.synthetic_alias === `SYNTHETIC-EVENT-${String(index + 1).padStart(3, "0")}` &&
      isUTCTimestamp(event.created_at) && Date.parse(event.created_at) >= Date.parse(query.start_time) &&
      Date.parse(event.created_at) <= Date.parse(query.end_time) &&
      typeof event.event_type === "string" &&
      syntheticEventResources.get(event.event_type) === event.resource_type && event.payload_redacted === true)) return false;

  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, [
    "operation", "endpoint", "exact_oauth_scope", "access", "scope_capability", "synthetic_read_confirmed",
    "broad_scope_acknowledged", "local_execution", "provider_permission_state",
  ]) || permission.operation !== PAYPAL_WEBHOOK_EVENT_READ_OPERATION ||
    permission.endpoint !== PAYPAL_WEBHOOK_EVENT_READ_ENDPOINT ||
    permission.exact_oauth_scope !== PAYPAL_WEBHOOK_EVENT_READ_SCOPE ||
    permission.access !== "synthetic_read_only_only" || permission.scope_capability !== "broader_write_capable_scope" ||
    permission.synthetic_read_confirmed !== true || permission.broad_scope_acknowledged !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified") return false;

  const receipt = value.receipt;
  if (!isRecord(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "endpoint", "exact_oauth_scope",
    "query_sha256", "result_sha256", "start_time", "end_time", "event_count", "page_size",
    "provider_attempts", "provider", "payloads_redacted", "synthetic_only", "read_only",
    "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^pwer_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    typeof receipt.receipt_sha256 === "string" && sha256Pattern.test(receipt.receipt_sha256) &&
    receipt.receipt_id === `pwer_${receipt.receipt_sha256.slice(0, 24)}` && isUTCTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_WEBHOOK_EVENT_READ_OPERATION && receipt.endpoint === PAYPAL_WEBHOOK_EVENT_READ_ENDPOINT &&
    receipt.exact_oauth_scope === PAYPAL_WEBHOOK_EVENT_READ_SCOPE &&
    typeof receipt.query_sha256 === "string" && sha256Pattern.test(receipt.query_sha256) &&
    typeof receipt.result_sha256 === "string" && sha256Pattern.test(receipt.result_sha256) &&
    receipt.start_time === query.start_time && receipt.end_time === query.end_time &&
    receipt.event_count === value.events.length && receipt.page_size === PAYPAL_WEBHOOK_EVENT_READ_PAGE_SIZE &&
    Number.isInteger(receipt.provider_attempts) && Number(receipt.provider_attempts) >= 1 &&
    Number(receipt.provider_attempts) <= 2 && receipt.provider === "deterministic_synthetic_fake" &&
    receipt.payloads_redacted === true && receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalWebhookEventRead(
  input: SyntheticPayPalWebhookEventReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalWebhookEventReadResult> {
  const body = buildSyntheticPayPalWebhookEventReadRequest(input);
  let response: Response;
  try {
    response = await (options.fetcher ?? fetch)("/api/v1/execution/paypal/webhooks/events/read", {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local webhook-event read could not be reached; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local webhook-event read was denied or failed (HTTP ${response.status}); current state is UNKNOWN.`);
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The local webhook-event response was malformed; current state is UNKNOWN.");
  }
  if (!isSyntheticPayPalWebhookEventReadResult(payload, body)) {
    throw new Error("The local webhook-event response did not match the exact redacted contract; current state is UNKNOWN.");
  }
  return payload;
}

export function PayPalWebhookEventReadSummary({ result }: { result: SyntheticPayPalWebhookEventReadResult }) {
  return (
    <div className="bhg-paypal-webhook-event__result" aria-label="Synthetic PayPal webhook event preview">
      <div className="bhg-paypal-webhook-event__result-heading">
        <strong>Deterministic synthetic event metadata</strong>
        <span>{result.events.length} events · {result.start_time} to {result.end_time}</span>
      </div>
      {result.events.length === 0 ? (
        <p>No synthetic events matched this time range.</p>
      ) : (
        <ul className="bhg-paypal-webhook-event__rows">
          {result.events.map((event) => (
            <li key={event.synthetic_alias}>
              <h3>{event.synthetic_alias}</h3>
              <p>{event.created_at} · {event.event_type} · {event.resource_type}</p>
              <span>Event ID, summary, links, and payload redacted</span>
            </li>
          ))}
        </ul>
      )}
      <details className="bhg-paypal-webhook-event__receipt">
        <summary>Redacted read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Provider endpoint</dt><dd><code>{result.receipt.endpoint}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Response-only; not durably stored. Merchant permission is {result.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </div>
  );
}

export default function PayPalWebhookEventReadPanel() {
  const [fromDate, setFromDate] = useState("2026-11-01");
  const [toDate, setToDate] = useState("2026-11-04");
  const [syntheticConfirmed, setSyntheticConfirmed] = useState(false);
  const [broadScopeAcknowledged, setBroadScopeAcknowledged] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalWebhookEventReadResult | null>(null);
  const readInFlight = useRef(false);
  const deliberateConsent = useRef({ synthetic: false, broadScope: false });

  function changeDates(update: () => void) {
    if (readInFlight.current) return;
    deliberateConsent.current = { synthetic: false, broadScope: false };
    setSyntheticConfirmed(false);
    setBroadScopeAcknowledged(false);
    setResult(null);
    setError("");
    update();
  }

  const readEvents = async () => {
    if (readInFlight.current || !syntheticConfirmed || !broadScopeAcknowledged ||
      !deliberateConsent.current.synthetic || !deliberateConsent.current.broadScope) return;
    readInFlight.current = true;
    deliberateConsent.current = { synthetic: false, broadScope: false };
    setSyntheticConfirmed(false);
    setBroadScopeAcknowledged(false);
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticPayPalWebhookEventRead({
        fromDate,
        toDate,
        confirmSyntheticRead: syntheticConfirmed,
        acknowledgeBroadWriteCapableScope: broadScopeAcknowledged,
      }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic webhook event preview could not be loaded; current state is UNKNOWN.");
    } finally {
      readInFlight.current = false;
      setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-webhook-event" aria-labelledby="paypal-webhook-event-title">
      <header className="bhg-paypal-webhook-event__header">
        <div>
          <p className="bhg-paypal-webhook-event__eyebrow">F21 PAYPAL PORTFOLIO · WEBHOOK EVENTS</p>
          <h2 id="paypal-webhook-event-title">Review webhook event notifications</h2>
        </div>
        <span>Synthetic read</span>
      </header>
      <p className="bhg-paypal-webhook-event__disclosure">
        Synthetic demo only. A deterministic local fake supplies these rows. This does not read credentials, contact PayPal, resend notifications, deliver events, or verify signatures.
      </p>
      <div className="bhg-paypal-webhook-event__scope">
        <span>Operation <code>{PAYPAL_WEBHOOK_EVENT_READ_OPERATION}</code></span>
        <span>Provider endpoint <code>{PAYPAL_WEBHOOK_EVENT_READ_ENDPOINT}</code></span>
        <span>Exact OAuth scope <code>{PAYPAL_WEBHOOK_EVENT_READ_SCOPE}</code></span>
      </div>
      <p className="bhg-paypal-webhook-event__scope-warning" role="note">
        Scope warning: PayPal also uses this broader write-capable scope for webhook create, update, delete, and event resend operations. This preview invokes none of them; merchant permission for the scope is not qualified.
      </p>
      <p className="bhg-paypal-webhook-event__limit">
        Event summaries can contain sensitive transaction or customer details, so this projection omits event IDs, summaries, links, and resources. The {PAYPAL_WEBHOOK_EVENT_READ_PAGE_SIZE}-row page is bounded to {PAYPAL_WEBHOOK_EVENT_READ_MAX_DAYS} days. It does not report delivery status.
      </p>
      <div className="bhg-paypal-webhook-event__filters">
        <label>From date<input type="date" value={fromDate} disabled={busy} onChange={(event) => changeDates(() => setFromDate(event.target.value))} /></label>
        <label>To date<input type="date" value={toDate} disabled={busy} onChange={(event) => changeDates(() => setToDate(event.target.value))} /></label>
      </div>
      <label className="bhg-paypal-webhook-event__consent">
        <input type="checkbox" checked={syntheticConfirmed} disabled={busy} onChange={(event) => {
          if (readInFlight.current) return;
          deliberateConsent.current.synthetic = event.target.checked;
          setSyntheticConfirmed(event.target.checked);
        }} />
        <span>I confirm this is a synthetic-only event preview.</span>
      </label>
      <label className="bhg-paypal-webhook-event__consent">
        <input type="checkbox" checked={broadScopeAcknowledged} disabled={busy} onChange={(event) => {
          if (readInFlight.current) return;
          deliberateConsent.current.broadScope = event.target.checked;
          setBroadScopeAcknowledged(event.target.checked);
        }} />
        <span>I acknowledge the exact PayPal scope is broader and write-capable, even though this preview is read-only.</span>
      </label>
      <div className="bhg-paypal-webhook-event__actions">
        <button type="button" onClick={() => void readEvents()} disabled={busy || !syntheticConfirmed || !broadScopeAcknowledged}>
          {busy ? "Reading synthetic events…" : "Read synthetic event preview"}
        </button>
      </div>
      {error && <p className="bhg-paypal-webhook-event__error" role="alert">{error}</p>}
      {result && <PayPalWebhookEventReadSummary result={result} />}
      <p className="bhg-paypal-webhook-event__boundary">This is not a delivery receipt or signature verification result. It does not resend or alter any event.</p>
    </section>
  );
}
