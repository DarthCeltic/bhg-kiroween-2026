import { useEffect, useRef, useState } from "react";
import "./paypal-recurring-invoice-series-search.css";

export const PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_OPERATION = "paypal.invoice.recurring.series.search.read";
export const PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_PROVIDER_OPERATION = "POST /v2/invoicing/search-recurring-invoices";
export const PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_MAX_RESULTS = 10;
export const PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_SCOPES = [
  "https://uri.paypal.com/services/invoicing/invoices/readwrite",
  "https://uri.paypal.com/services/invoicing/internal",
] as const;
export const PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_ROUTE = "/api/v1/execution/paypal/recurring-invoices/search";

export type PayPalRecurringInvoiceSeriesStatus = "" | "DRAFT" | "ACTIVE" | "CANCELLED" | "EXPIRED";

export type SyntheticPayPalRecurringInvoiceSeriesRow = {
  reference: string;
  status: Exclude<PayPalRecurringInvoiceSeriesStatus, "">;
  frequency_unit: "DAY" | "WEEK" | "MONTH" | "YEAR";
  frequency_count: number;
  total_cycles?: number;
  completed_cycles: number;
  next_occurrence_date?: string;
};

export type SyntheticPayPalRecurringInvoiceSeriesSearchResult = {
  state: "known";
  synthetic_only: true;
  filter_status: PayPalRecurringInvoiceSeriesStatus;
  page: 1;
  page_size: 10;
  may_have_more: true;
  permission: {
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    access: "read_only";
    owner_confirmed: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  recurring_invoices: SyntheticPayPalRecurringInvoiceSeriesRow[];
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    filter_status: PayPalRecurringInvoiceSeriesStatus;
    page: 1;
    page_size: 10;
    query_sha256: string;
    result_sha256: string;
    result_count: number;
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

export function buildSyntheticPayPalRecurringInvoiceSeriesSearchRequest(
  filterStatus: PayPalRecurringInvoiceSeriesStatus,
  confirmSyntheticRead: boolean,
) {
  if (!confirmSyntheticRead) throw new Error("Confirm this exact synthetic recurring-series search before continuing.");
  if (!isRecurringInvoiceStatusFilter(filterStatus)) throw new Error("Choose all, draft, active, cancelled, or expired series.");
  return {
    filter_status: filterStatus,
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: [...PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_SCOPES],
  };
}

export function isSyntheticPayPalRecurringInvoiceSeriesSearchResult(
  value: unknown,
  expectedFilter: PayPalRecurringInvoiceSeriesStatus,
): value is SyntheticPayPalRecurringInvoiceSeriesSearchResult {
  if (!value || typeof value !== "object") return false;
  const result = value as Partial<SyntheticPayPalRecurringInvoiceSeriesSearchResult>;
  const permission = result.permission;
  const receipt = result.receipt;
  if (!hasExactKeys(result, ["state", "synthetic_only", "filter_status", "page", "page_size", "may_have_more", "permission", "recurring_invoices", "receipt"]) ||
    result.state !== "known" || result.synthetic_only !== true || result.filter_status !== expectedFilter ||
    result.page !== 1 || result.page_size !== PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_MAX_RESULTS || result.may_have_more !== true ||
    !permission || !hasExactKeys(permission, ["operation", "provider_operation", "documented_oauth_scopes", "access", "owner_confirmed", "local_execution", "provider_permission_state"]) ||
    permission.operation !== PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_OPERATION ||
    permission.provider_operation !== PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_PROVIDER_OPERATION ||
    !sameStrings(permission.documented_oauth_scopes, PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_SCOPES) ||
    permission.access !== "read_only" || permission.owner_confirmed !== true || permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified" ||
    !Array.isArray(result.recurring_invoices) || result.recurring_invoices.length > PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_MAX_RESULTS ||
    !receipt || !hasExactKeys(receipt, ["receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "documented_oauth_scopes", "filter_status", "page", "page_size", "query_sha256", "result_sha256", "result_count", "provider", "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted"]) ||
    receipt.operation !== PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_OPERATION || receipt.provider_operation !== PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_PROVIDER_OPERATION ||
    !sameStrings(receipt.documented_oauth_scopes, PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_SCOPES) || receipt.filter_status !== expectedFilter || receipt.page !== 1 || receipt.page_size !== PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_MAX_RESULTS ||
    !isSha256(receipt.query_sha256) || !isSha256(receipt.result_sha256) || !isSha256(receipt.receipt_sha256) || !isReference(receipt.receipt_id, "prsr_") ||
    receipt.result_count !== result.recurring_invoices.length || receipt.provider !== "deterministic_synthetic_fake" || receipt.synthetic_only !== true || receipt.read_only !== true ||
    receipt.external_provider_contacted !== false || receipt.provider_writes_attempted !== false ||
    typeof receipt.created_at !== "string" || !Number.isFinite(Date.parse(receipt.created_at))) return false;

  const seen = new Set<string>();
  for (const row of result.recurring_invoices) {
    if (!row || !hasExactKeys(row, ["reference", "status", "frequency_unit", "frequency_count", "completed_cycles", ...(row.total_cycles === undefined ? [] : ["total_cycles"]), ...(row.next_occurrence_date === undefined ? [] : ["next_occurrence_date"])]) ||
      !isRecurringInvoiceStatus(row.status) || (expectedFilter !== "" && row.status !== expectedFilter) || seen.has(row.reference) ||
      !isReference(row.reference, "pris_") || !isRecurringInvoiceFrequency(row.frequency_unit) ||
      !Number.isInteger(row.frequency_count) || row.frequency_count < 1 || row.frequency_count > 52 ||
      !Number.isInteger(row.completed_cycles) || row.completed_cycles < 0 || row.completed_cycles > 2147483647 ||
      (row.total_cycles !== undefined && (!Number.isInteger(row.total_cycles) || row.total_cycles < 0 || row.total_cycles > 99)) ||
      (row.next_occurrence_date !== undefined && !isDateOnly(row.next_occurrence_date))) return false;
    seen.add(row.reference);
  }
  return true;
}

export async function requestSyntheticPayPalRecurringInvoiceSeriesSearch(
  filterStatus: PayPalRecurringInvoiceSeriesStatus,
  confirmSyntheticRead: boolean,
  options: FetchOptions = {},
): Promise<SyntheticPayPalRecurringInvoiceSeriesSearchResult> {
  const body = buildSyntheticPayPalRecurringInvoiceSeriesSearchRequest(filterStatus, confirmSyntheticRead);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher(PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_ROUTE, {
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
    throw new Error("The recurring-series search response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) {
    throw new Error(`The local service denied or failed the search. HTTP ${response.status}; current state is UNKNOWN. Retry only after the read boundary is available.`);
  }
  if (!isSyntheticPayPalRecurringInvoiceSeriesSearchResult(payload, filterStatus)) {
    throw new Error("The recurring-series search response did not match the exact confirmed query; current state is UNKNOWN.");
  }
  return payload;
}

export function createPayPalRecurringInvoiceSeriesSearchSequence(): ReadSequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalRecurringInvoiceSeriesSearch(
  sequence: ReadSequence,
  filterStatus: PayPalRecurringInvoiceSeriesStatus,
  confirmSyntheticRead: boolean,
  options: FetchOptions = {},
): Promise<{ kind: "ready"; value: SyntheticPayPalRecurringInvoiceSeriesSearchResult } | { kind: "unknown"; message: string } | null> {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalRecurringInvoiceSeriesSearch(filterStatus, confirmSyntheticRead, options);
    return sequence.isCurrent(token) ? { kind: "ready", value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return { kind: "unknown", message: cause instanceof Error ? cause.message : "The recurring-series search failed; current state is UNKNOWN." };
  }
}

function isRecurringInvoiceStatusFilter(value: unknown): value is PayPalRecurringInvoiceSeriesStatus {
  return value === "" || isRecurringInvoiceStatus(value);
}

function isRecurringInvoiceStatus(value: unknown): value is Exclude<PayPalRecurringInvoiceSeriesStatus, ""> {
  return value === "DRAFT" || value === "ACTIVE" || value === "CANCELLED" || value === "EXPIRED";
}

function isRecurringInvoiceFrequency(value: unknown): value is SyntheticPayPalRecurringInvoiceSeriesRow["frequency_unit"] {
  return value === "DAY" || value === "WEEK" || value === "MONTH" || value === "YEAR";
}

function isDateOnly(value: unknown): value is string {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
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

function isReference(value: unknown, prefix: string): value is string {
  return typeof value === "string" && value.startsWith(prefix) && /^[a-z0-9_]+$/.test(value) && value.length <= prefix.length + 24;
}

export function PayPalRecurringInvoiceSeriesSearchSummary({ result }: { result: SyntheticPayPalRecurringInvoiceSeriesSearchResult }) {
  return (
    <div className="bhg-paypal-recurring-search__result" aria-label="Synthetic recurring invoice series search result">
      <header><strong>Deterministic synthetic series</strong><span>{result.recurring_invoices.length} of {result.page_size}; more may exist</span></header>
      {result.recurring_invoices.length === 0 ? <p>No matching synthetic series is present in this sample.</p> : (
        <div className="bhg-paypal-recurring-search__rows">
          {result.recurring_invoices.map((series) => (
            <article key={series.reference}>
              <div><strong>{series.status}</strong><code>{series.reference}</code></div>
              <p>Every {series.frequency_count} {series.frequency_unit.toLowerCase()}{series.frequency_count === 1 ? "" : "s"}.</p>
              <p>{series.completed_cycles} completed{series.total_cycles === undefined ? "; no cycle total supplied" : ` of ${series.total_cycles} configured cycles`}.</p>
              {series.next_occurrence_date && <p>Next occurrence: {series.next_occurrence_date} (synthetic).</p>}
            </article>
          ))}
        </div>
      )}
      <details>
        <summary>Redacted search receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Status filter</dt><dd>{result.filter_status || "All statuses"}</dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{result.receipt.receipt_sha256}</code></dd></div>
          <div><dt>Provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Provider permission remains {result.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </div>
  );
}

export default function PayPalRecurringInvoiceSeriesSearchPanel() {
  const [filterStatus, setFilterStatus] = useState<PayPalRecurringInvoiceSeriesStatus>("");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [unknownMessage, setUnknownMessage] = useState("");
  const [result, setResult] = useState<SyntheticPayPalRecurringInvoiceSeriesSearchResult | null>(null);
  const sequence = useRef<ReadSequence>(createPayPalRecurringInvoiceSeriesSearchSequence());

  useEffect(() => () => sequence.current.dispose(), []);

  const changeStatus = (next: PayPalRecurringInvoiceSeriesStatus) => {
    sequence.current.invalidate();
    setFilterStatus(next);
    setConfirmed(false);
    setBusy(false);
    setResult(null);
    setUnknownMessage("");
  };

  const searchSeries = async () => {
    setBusy(true);
    setResult(null);
    setUnknownMessage("");
    const response = await loadLatestPayPalRecurringInvoiceSeriesSearch(sequence.current, filterStatus, confirmed);
    if (!response) return;
    setBusy(false);
    if (response.kind === "ready") setResult(response.value);
    else setUnknownMessage(response.message);
  };

  const scopeSummary = PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_SCOPES.join("; ");

  return (
    <section className="bhg-paypal-recurring-search" aria-labelledby="paypal-recurring-search-title">
      <header className="bhg-paypal-recurring-search__header">
        <div>
          <p className="bhg-paypal-recurring-search__eyebrow">F21 PAYPAL PORTFOLIO | RECURRING INVOICE SERIES</p>
          <h2 id="paypal-recurring-search-title">Review recurring series</h2>
        </div>
        <span>Search only</span>
      </header>
      <p className="bhg-paypal-recurring-search__disclosure">
        Synthetic local rehearsal only. The PayPal operation uses HTTP POST for search, but this panel sends no provider request, reads no credentials, and does not create or change a series. Provider permission remains unqualified.
      </p>
      <div className="bhg-paypal-recurring-search__scope">
        <span>Operation <code>{PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_OPERATION}</code></span>
        <span>Documented search endpoint <code>{PAYPAL_RECURRING_INVOICE_SERIES_SEARCH_PROVIDER_OPERATION}</code></span>
        <span>PayPal lists both scopes <code>{scopeSummary}</code></span>
      </div>
      <p className="bhg-paypal-recurring-search__scope-warning">
        The listed scopes are not requested or checked. <code>invoices/readwrite</code> covers create, update, and delete; the separate internal scope also remains unqualified for this app.
      </p>
      <label className="bhg-paypal-recurring-search__filter">
        Lifecycle status
        <select value={filterStatus} onChange={(event) => changeStatus(event.target.value as PayPalRecurringInvoiceSeriesStatus)}>
          <option value="">All statuses</option>
          <option value="DRAFT">Draft</option>
          <option value="ACTIVE">Active</option>
          <option value="CANCELLED">Cancelled</option>
          <option value="EXPIRED">Expired</option>
        </select>
      </label>
      <label className="bhg-paypal-recurring-search__consent">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => setConfirmed(event.target.checked)} />
        <span>I confirm this synthetic search for <strong>{filterStatus || "all statuses"}</strong> and acknowledge the two documented scopes shown above.</span>
      </label>
      <div className="bhg-paypal-recurring-search__actions">
        <button type="button" onClick={() => void searchSeries()} disabled={busy || !confirmed}>
          {busy ? "Searching synthetic series..." : "Search synthetic series"}
        </button>
      </div>
      {unknownMessage && <p className="bhg-paypal-recurring-search__unknown" role="alert"><strong>Current state: UNKNOWN.</strong> {unknownMessage}</p>}
      {result && <PayPalRecurringInvoiceSeriesSearchSummary result={result} />}
      <p className="bhg-paypal-recurring-search__boundary">No series create, update, activate, cancel, delete, invoice generation, invoice send, payment recording, or external provider action is available here.</p>
    </section>
  );
}
