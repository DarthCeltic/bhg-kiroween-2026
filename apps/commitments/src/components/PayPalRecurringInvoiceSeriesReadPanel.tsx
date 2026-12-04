import { useEffect, useRef, useState } from "react";
import "./paypal-recurring-invoice-series-read.css";

export const PAYPAL_RECURRING_INVOICE_SERIES_READ_OPERATION = "paypal.invoice.recurring.series.show.read";
export const PAYPAL_RECURRING_INVOICE_SERIES_READ_PROVIDER_OPERATION = "GET /v2/invoicing/recurring-invoices/{id}";
export const PAYPAL_RECURRING_INVOICE_SERIES_READ_SCOPES = [
  "https://uri.paypal.com/services/invoicing/invoices/readwrite",
  "https://uri.paypal.com/services/invoicing/internal",
] as const;
export const PAYPAL_RECURRING_INVOICE_SERIES_READ_ROUTE = "/api/v1/execution/paypal/recurring-invoices/show";
export const SYNTHETIC_RECURRING_INVOICE_SERIES_ID = "RI-BHG1SYNTHETIC0001";

export type SyntheticPayPalRecurringInvoiceSeriesReadResult = {
  state: "known";
  synthetic_only: true;
  series_id: string;
  status: "DRAFT" | "ACTIVE" | "CANCELLED" | "EXPIRED";
  schedule: {
    frequency_unit: "DAY" | "WEEK" | "MONTH" | "YEAR";
    frequency_count: number;
    start_date: string;
    total_cycles?: number;
    completed_cycles: number;
    next_occurrence_date?: string;
  };
  amount: { currency_code: string; value: string };
  permission: {
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    access: "read_only";
    owner_confirmed: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    series_id: string;
    query_sha256: string;
    result_sha256: string;
    provider: "deterministic_synthetic_fake";
    synthetic_only: true;
    read_only: true;
    external_provider_contacted: false;
    provider_writes_attempted: false;
  };
};

type FetchOptions = { fetcher?: typeof fetch };
type ReadSequence = {
  begin: () => number;
  invalidate: () => void;
  dispose: () => void;
  isCurrent: (token: number) => boolean;
};

export function buildSyntheticPayPalRecurringInvoiceSeriesReadRequest(seriesID: string, confirmSyntheticRead: boolean, acknowledgeScopes: boolean) {
  if (!isSeriesID(seriesID)) throw new Error("Enter the exact synthetic 20-character recurring-series ID.");
  if (!confirmSyntheticRead) throw new Error("Confirm this exact synthetic recurring-series read before continuing.");
  if (!acknowledgeScopes) throw new Error("Acknowledge both documented scopes, including the write-capable invoice scope.");
  return {
    series_id: seriesID,
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: [...PAYPAL_RECURRING_INVOICE_SERIES_READ_SCOPES],
  };
}

export function isSyntheticPayPalRecurringInvoiceSeriesReadResult(
  value: unknown,
  expectedSeriesID: string,
): value is SyntheticPayPalRecurringInvoiceSeriesReadResult {
  if (!isObject(value) || !hasExactKeys(value, ["state", "synthetic_only", "series_id", "status", "schedule", "amount", "permission", "receipt"])) return false;
  const result = value as Partial<SyntheticPayPalRecurringInvoiceSeriesReadResult>;
  if (!isSeriesID(result.series_id) || result.series_id !== expectedSeriesID || result.state !== "known" || result.synthetic_only !== true) return false;
  if (result.status !== "DRAFT" && result.status !== "ACTIVE" && result.status !== "CANCELLED" && result.status !== "EXPIRED") return false;
  if (!isSchedule(result.schedule) || !isAmount(result.amount)) return false;
  const permission = result.permission;
  if (!isObject(permission) || !hasExactKeys(permission, ["operation", "provider_operation", "documented_oauth_scopes", "access", "owner_confirmed", "local_execution", "provider_permission_state"])) return false;
  if (
    permission.operation !== PAYPAL_RECURRING_INVOICE_SERIES_READ_OPERATION ||
    permission.provider_operation !== PAYPAL_RECURRING_INVOICE_SERIES_READ_PROVIDER_OPERATION ||
    !sameStrings(permission.documented_oauth_scopes, PAYPAL_RECURRING_INVOICE_SERIES_READ_SCOPES) ||
    permission.access !== "read_only" || permission.owner_confirmed !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified"
  ) return false;
  const receipt = result.receipt;
  if (!isObject(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "documented_oauth_scopes",
    "series_id", "query_sha256", "result_sha256", "provider", "synthetic_only", "read_only",
    "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^prisd_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSha256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_RECURRING_INVOICE_SERIES_READ_OPERATION &&
    receipt.provider_operation === PAYPAL_RECURRING_INVOICE_SERIES_READ_PROVIDER_OPERATION &&
    sameStrings(receipt.documented_oauth_scopes, PAYPAL_RECURRING_INVOICE_SERIES_READ_SCOPES) &&
    receipt.series_id === expectedSeriesID && isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalRecurringInvoiceSeriesRead(
  seriesID: string,
  confirmSyntheticRead: boolean,
  acknowledgeScopes: boolean,
  options: FetchOptions = {},
): Promise<SyntheticPayPalRecurringInvoiceSeriesReadResult> {
  const body = buildSyntheticPayPalRecurringInvoiceSeriesReadRequest(seriesID, confirmSyntheticRead, acknowledgeScopes);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher(PAYPAL_RECURRING_INVOICE_SERIES_READ_ROUTE, {
    method: "POST",
    credentials: "same-origin",
    cache: "no-store",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The recurring-series detail response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) {
    throw new Error(`The local service denied or failed the detail read. HTTP ${response.status}; current state is UNKNOWN.`);
  }
  if (!isSyntheticPayPalRecurringInvoiceSeriesReadResult(payload, seriesID)) {
    throw new Error("The recurring-series detail response did not match the exact confirmed ID and scope set; current state is UNKNOWN.");
  }
  return payload;
}

export function createPayPalRecurringInvoiceSeriesReadSequence(): ReadSequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalRecurringInvoiceSeriesRead(
  sequence: ReadSequence,
  seriesID: string,
  confirmSyntheticRead: boolean,
  acknowledgeScopes: boolean,
  options: FetchOptions = {},
): Promise<{ kind: "ready"; value: SyntheticPayPalRecurringInvoiceSeriesReadResult } | { kind: "unknown"; message: string } | null> {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalRecurringInvoiceSeriesRead(seriesID, confirmSyntheticRead, acknowledgeScopes, options);
    return sequence.isCurrent(token) ? { kind: "ready", value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return { kind: "unknown", message: cause instanceof Error ? cause.message : "The recurring-series detail read failed; current state is UNKNOWN." };
  }
}

function isSchedule(value: unknown): value is SyntheticPayPalRecurringInvoiceSeriesReadResult["schedule"] {
  if (!isObject(value)) return false;
  const expected = ["frequency_unit", "frequency_count", "start_date", "completed_cycles"];
  const allowed = [...expected, "total_cycles", "next_occurrence_date"];
  if (expected.some((key) => !(key in value)) || Object.keys(value).some((key) => !allowed.includes(key))) return false;
  if (value.frequency_unit !== "DAY" && value.frequency_unit !== "WEEK" && value.frequency_unit !== "MONTH" && value.frequency_unit !== "YEAR") return false;
  if (!Number.isInteger(value.frequency_count) || value.frequency_count < 1 || value.frequency_count > 52) return false;
  if (!isDateOnly(value.start_date)) return false;
  if (!Number.isInteger(value.completed_cycles) || value.completed_cycles < 0 || value.completed_cycles > 2147483647) return false;
  if (value.total_cycles !== undefined && (!Number.isInteger(value.total_cycles) || value.total_cycles < 0 || value.total_cycles > 99 || (value.total_cycles > 0 && value.completed_cycles > value.total_cycles))) return false;
  if (value.next_occurrence_date !== undefined && !isDateOnly(value.next_occurrence_date)) return false;
  return true;
}

function isAmount(value: unknown): value is SyntheticPayPalRecurringInvoiceSeriesReadResult["amount"] {
  if (!isObject(value) || !hasExactKeys(value, ["currency_code", "value"])) return false;
  return typeof value.currency_code === "string" && /^[A-Z]{3}$/.test(value.currency_code) &&
    typeof value.value === "string" && /^(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$/.test(value.value) &&
    Number.isFinite(Number(value.value)) && Number(value.value) >= 0 && Number(value.value) <= 1000000000;
}

function isObject(value: unknown): value is Record<string, any> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isSeriesID(value: unknown): value is string {
  return typeof value === "string" && /^RI-[A-Z0-9]{17}$/.test(value);
}

function isDateOnly(value: unknown): value is string {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

function isTimestamp(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) && Number.isFinite(Date.parse(value));
}

function sameStrings(got: unknown, expected: readonly string[]): boolean {
  return Array.isArray(got) && got.length === expected.length && expected.every((value, index) => got[index] === value);
}

function hasExactKeys(value: object, expected: string[]): boolean {
  const keys = Object.keys(value).sort();
  const expectedKeys = [...expected].sort();
  return keys.length === expectedKeys.length && keys.every((key, index) => key === expectedKeys[index]);
}

function isSha256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

export function PayPalRecurringInvoiceSeriesReadSummary({ result }: { result: SyntheticPayPalRecurringInvoiceSeriesReadResult }) {
  const { schedule } = result;
  return (
    <div className="bhg-paypal-recurring-detail__result" aria-label="Synthetic recurring invoice series detail">
      <header><strong>{result.status}</strong><code>{result.series_id}</code></header>
      <p>Every {schedule.frequency_count} {schedule.frequency_unit.toLowerCase()}{schedule.frequency_count === 1 ? "" : "s"}, starting {schedule.start_date}.</p>
      <p>{schedule.completed_cycles} completed{schedule.total_cycles === undefined ? "; no cycle total supplied" : ` of ${schedule.total_cycles} configured cycles`}.</p>
      {schedule.next_occurrence_date && <p>Next occurrence: {schedule.next_occurrence_date} (synthetic).</p>}
      <p>Recurring amount: {result.amount.currency_code} {result.amount.value} (synthetic).</p>
      <p className="bhg-paypal-recurring-detail__caution">PayPal documents write-capable <code>invoices/readwrite</code> and <code>invoicing/internal</code> scopes for this GET. This rehearsal grants neither scope and is not live account permission.</p>
      <details>
        <summary>Redacted detail receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{result.receipt.receipt_sha256}</code></dd></div>
          <div><dt>Provider permission</dt><dd>{result.permission.provider_permission_state}</dd></div>
          <div><dt>Provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
      </details>
    </div>
  );
}

export default function PayPalRecurringInvoiceSeriesReadPanel() {
  const [seriesID, setSeriesID] = useState(SYNTHETIC_RECURRING_INVOICE_SERIES_ID);
  const [confirmed, setConfirmed] = useState(false);
  const [scopesAcknowledged, setScopesAcknowledged] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalRecurringInvoiceSeriesReadResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const sequence = useRef(createPayPalRecurringInvoiceSeriesReadSequence());
  const requestGeneration = useRef(0);
  const requestInFlight = useRef(false);

  useEffect(() => () => {
    sequence.current.dispose();
    requestGeneration.current += 1;
    requestInFlight.current = false;
  }, []);

  function changeQuery(action: () => void, resetConfirmation = false) {
    sequence.current.invalidate();
    requestGeneration.current += 1;
    requestInFlight.current = false;
    action();
    if (resetConfirmation) setConfirmed(false);
    setResult(null);
    setError("");
    setBusy(false);
  }

  async function runRead() {
    if (requestInFlight.current || !confirmed || !scopesAcknowledged || !isSeriesID(seriesID)) return;
    requestInFlight.current = true;
    const requestToken = ++requestGeneration.current;
    setResult(null);
    setError("");
    setBusy(true);
    setConfirmed(false);
    setScopesAcknowledged(false);
    const loaded = await loadLatestPayPalRecurringInvoiceSeriesRead(sequence.current, seriesID, confirmed, scopesAcknowledged);
    if (requestToken !== requestGeneration.current) return;
    requestInFlight.current = false;
    if (!loaded) return;
    setBusy(false);
    if (loaded.kind === "ready") setResult(loaded.value);
    else setError(loaded.message);
  }

  return (
    <section className="bhg-paypal-recurring-detail" aria-labelledby="bhg-paypal-recurring-detail-title">
      <header className="bhg-paypal-recurring-detail__header">
        <div><p className="bhg-paypal-recurring-detail__eyebrow">INVOICING · READ ONLY</p><h2 id="bhg-paypal-recurring-detail-title">Recurring invoice details</h2></div>
        <span className="bhg-paypal-recurring-detail__badge">Synthetic rehearsal</span>
      </header>
      <p className="bhg-paypal-recurring-detail__disclosure">This local example previews a recurring series schedule and amount. It reads no credentials, does not contact PayPal, makes no network/provider request, and stores no data. The live detail operation remains unavailable until the exact account permission is qualified.</p>
      <p className="bhg-paypal-recurring-detail__scope"><strong>Documented provider operation:</strong> {PAYPAL_RECURRING_INVOICE_SERIES_READ_PROVIDER_OPERATION}<br />Required scopes:<br />{PAYPAL_RECURRING_INVOICE_SERIES_READ_SCOPES.map((scope) => <code key={scope}>{scope}<br /></code>)}The first scope can authorize invoice writes elsewhere in Invoicing.</p>
      <form className="bhg-paypal-recurring-detail__form" onSubmit={(event) => { event.preventDefault(); void runRead(); }}>
        <label>Exact synthetic series ID
          <input value={seriesID} maxLength={20} spellCheck={false} onChange={(event) => changeQuery(() => setSeriesID(event.target.value), true)} aria-describedby="bhg-paypal-recurring-detail-id-help" />
        </label>
        <small id="bhg-paypal-recurring-detail-id-help">Use only synthetic IDs. Example: {SYNTHETIC_RECURRING_INVOICE_SERIES_ID}.</small>
        <label className="bhg-paypal-recurring-detail__confirm"><input type="checkbox" checked={confirmed} onChange={(event) => changeQuery(() => setConfirmed(event.target.checked))} /> I confirm a local synthetic detail read for this exact series ID.</label>
        <label className="bhg-paypal-recurring-detail__confirm"><input type="checkbox" checked={scopesAcknowledged} onChange={(event) => changeQuery(() => setScopesAcknowledged(event.target.checked))} /> I acknowledge both documented scopes, including the write-capable invoice scope.</label>
        <button type="submit" disabled={busy || !confirmed || !scopesAcknowledged || !isSeriesID(seriesID)}>{busy ? "Reading synthetic example…" : "Review synthetic details"}</button>
      </form>
      <p className="bhg-paypal-recurring-detail__boundary">This component has no create, update, activate, cancel, or delete action. Provider permission remains not qualified.</p>
      {busy && <p role="status">Loading local synthetic series…</p>}
      {error && <p role="alert" className="bhg-paypal-recurring-detail__error">{error}</p>}
      {result && <PayPalRecurringInvoiceSeriesReadSummary result={result} />}
    </section>
  );
}
