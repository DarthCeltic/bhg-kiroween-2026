import { useEffect, useRef, useState } from "react";
import "./paypal-balance-net-summary-read.css";

export const PAYPAL_BALANCE_NET_SUMMARY_READ_OPERATION = "paypal.balance-net-summary.read";
export const PAYPAL_BALANCE_NET_SUMMARY_READ_SCOPE = "https://uri.paypal.com/services/reporting/dataapiserv/balance-net-activity/read";
export const PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_DAYS = 31;
export const PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_CURRENCIES = 8;
export const PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_ROWS_PER_CURRENCY = 31;
const allowedColumns = new Set([
  "CURRENCY", "BALANCE", "TOTAL", "AVAILABLE", "WITHHELD", "TOTALBALANCE", "NETACTIVITY",
  "FEE", "ACTIVITY", "COUNT", "AMOUNT",
]);
const numberPattern = /^-?(?:0|[1-9][0-9]{0,12})(?:\.[0-9]{1,4})?$/;
const sha256Pattern = /^[a-f0-9]{64}$/;
const utcTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/;

export type SyntheticPayPalBalanceNetActivity = {
  currency_code: string;
  net_activity_sum: string;
  fee_sum: string;
  activity_detail_rows: number;
};

export type SyntheticPayPalBalanceNetSummaryReadResult = {
  synthetic_only: boolean;
  from_date: string;
  to_date: string;
  locale: string;
  last_refresh_date: string;
  reconciliation_passed: boolean;
  balance_summary_columns: string[];
  balance_summary_rows: string[][];
  net_activity: SyntheticPayPalBalanceNetActivity[];
  permission: {
    operation: string;
    exact_oauth_scope: string;
    access: string;
    owner_confirmed: boolean;
    local_execution: string;
    provider_permission_state: string;
  };
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    exact_oauth_scope: string;
    query_sha256: string;
    result_sha256: string;
    currency_count: number;
    balance_rows: number;
    activity_detail_rows: number;
    maximum_currencies: number;
    maximum_rows_per_currency: number;
    provider_attempts: number;
    provider: string;
    synthetic_only: boolean;
    read_only: boolean;
    external_provider_contacted: boolean;
    provider_writes_attempted: boolean;
  };
};

export type SyntheticPayPalBalanceNetSummaryReadInput = {
  fromDate: string;
  toDate: string;
  locale: string;
  confirmReadOnlyRead: boolean;
};

export type PayPalBalanceNetSummarySelection = SyntheticPayPalBalanceNetSummaryReadInput;

export function updatePayPalBalanceNetSummarySelection(
  selection: PayPalBalanceNetSummarySelection,
  field: "fromDate" | "toDate" | "locale",
  value: string,
): PayPalBalanceNetSummarySelection {
  if (selection[field] === value) return selection;
  return { ...selection, [field]: value, confirmReadOnlyRead: false };
}

export function isCurrentPayPalBalanceNetSummaryRead(requestGeneration: number, currentGeneration: number): boolean {
  return requestGeneration === currentGeneration;
}

type RequestOptions = { fetcher?: typeof fetch };

function validDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00.000Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

export function buildSyntheticPayPalBalanceNetSummaryReadRequest(input: SyntheticPayPalBalanceNetSummaryReadInput) {
  if (!input.confirmReadOnlyRead) {
    throw new Error("Confirm the synthetic-only read-only balance/net summary before continuing.");
  }
  if (!validDate(input.fromDate) || !validDate(input.toDate)) {
    throw new Error("Choose valid start and end dates.");
  }
  const days = (Date.parse(`${input.toDate}T00:00:00.000Z`) - Date.parse(`${input.fromDate}T00:00:00.000Z`)) / 86_400_000 + 1;
  if (days < 1 || days > PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_DAYS) {
    throw new Error(`Choose a date range of ${PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_DAYS} days or less.`);
  }
  const locale = input.locale.trim();
  if (!/^[A-Za-z]{2}[-_][A-Za-z]{2}$/.test(locale)) {
    throw new Error("Enter a locale such as en-US.");
  }
  return {
    from_date: input.fromDate,
    to_date: input.toDate,
    locale: `${locale.slice(0, 2).toLowerCase()}${locale.slice(2, 3)}${locale.slice(3).toUpperCase()}`,
    confirm_read_only_read: true,
  };
}

async function readJSON<T>(response: Response): Promise<T> {
  let body: T;
  try { body = await response.json() as T; }
  catch { throw new Error("The local balance and net activity response was malformed; current state is UNKNOWN."); }
  if (!response.ok) throw new Error(`The local balance and net activity read failed (HTTP ${response.status}); current state is UNKNOWN.`);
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

async function sha256Hex(value: string): Promise<string> {
  if (!globalThis.crypto?.subtle) throw new Error("secure_digest_unavailable");
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

function isSyntheticPayPalBalanceNetSummaryReadResult(
  value: unknown,
  query: ReturnType<typeof buildSyntheticPayPalBalanceNetSummaryReadRequest>,
): value is SyntheticPayPalBalanceNetSummaryReadResult {
  if (!isRecord(value) || !hasExactKeys(value, [
    "synthetic_only", "from_date", "to_date", "locale", "last_refresh_date", "reconciliation_passed",
    "balance_summary_columns", "balance_summary_rows", "net_activity", "permission", "receipt",
  ]) || value.synthetic_only !== true || value.from_date !== query.from_date || value.to_date !== query.to_date ||
    value.locale !== query.locale || typeof value.last_refresh_date !== "string" || !validDate(value.last_refresh_date) ||
    typeof value.reconciliation_passed !== "boolean" || !Array.isArray(value.balance_summary_columns) ||
    !Array.isArray(value.balance_summary_rows) || !Array.isArray(value.net_activity) ||
    value.balance_summary_columns.length > 8 || value.balance_summary_rows.length > PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_CURRENCIES ||
    value.net_activity.length > PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_CURRENCIES ||
    (value.balance_summary_columns.length === 0 && value.balance_summary_rows.length !== 0) ||
    !value.balance_summary_columns.every((column: unknown) => typeof column === "string" && allowedColumns.has(column))) return false;
  const columns = value.balance_summary_columns;

  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, [
    "operation", "exact_oauth_scope", "access", "owner_confirmed", "local_execution", "provider_permission_state",
  ]) || permission.operation !== PAYPAL_BALANCE_NET_SUMMARY_READ_OPERATION || permission.exact_oauth_scope !== PAYPAL_BALANCE_NET_SUMMARY_READ_SCOPE ||
    permission.access !== "read_only" || permission.owner_confirmed !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified") return false;

  const knownCurrencies = new Set<string>();
  let detailRows = 0;
  for (const activity of value.net_activity) {
    if (!isRecord(activity) || !hasExactKeys(activity, ["currency_code", "net_activity_sum", "fee_sum", "activity_detail_rows"]) ||
      typeof activity.currency_code !== "string" || !/^[A-Z]{3}$/.test(activity.currency_code) ||
      knownCurrencies.has(activity.currency_code) || typeof activity.net_activity_sum !== "string" ||
      !numberPattern.test(activity.net_activity_sum) || typeof activity.fee_sum !== "string" ||
      !numberPattern.test(activity.fee_sum) || !Number.isInteger(activity.activity_detail_rows) ||
      Number(activity.activity_detail_rows) < 0 || Number(activity.activity_detail_rows) > PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_ROWS_PER_CURRENCY) return false;
    knownCurrencies.add(activity.currency_code);
    detailRows += Number(activity.activity_detail_rows);
  }
  for (const row of value.balance_summary_rows) {
    if (!Array.isArray(row) || row.length !== columns.length || !row.every((cell, index) => {
      if (typeof cell !== "string" || cell.length < 1 || cell.length > 32) return false;
      return columns[index] === "CURRENCY"
        ? /^[A-Z]{3}$/.test(cell) && knownCurrencies.has(cell)
        : numberPattern.test(cell);
    })) return false;
  }

  const receipt = value.receipt;
  if (!isRecord(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "exact_oauth_scope", "query_sha256", "result_sha256",
    "currency_count", "balance_rows", "activity_detail_rows", "maximum_currencies", "maximum_rows_per_currency",
    "provider_attempts", "provider", "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && typeof receipt.receipt_sha256 === "string" &&
    sha256Pattern.test(receipt.receipt_sha256) && receipt.receipt_id === `pbnr_${receipt.receipt_sha256.slice(0, 24)}` &&
    isUTCTimestamp(receipt.created_at) && receipt.operation === PAYPAL_BALANCE_NET_SUMMARY_READ_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_BALANCE_NET_SUMMARY_READ_SCOPE && typeof receipt.query_sha256 === "string" &&
    sha256Pattern.test(receipt.query_sha256) && typeof receipt.result_sha256 === "string" &&
    sha256Pattern.test(receipt.result_sha256) && receipt.currency_count === value.net_activity.length &&
    receipt.balance_rows === value.balance_summary_rows.length && receipt.activity_detail_rows === detailRows &&
    receipt.maximum_currencies === PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_CURRENCIES &&
    receipt.maximum_rows_per_currency === PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_ROWS_PER_CURRENCY &&
    Number.isInteger(receipt.provider_attempts) && Number(receipt.provider_attempts) >= 1 && Number(receipt.provider_attempts) <= 2 &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

async function hasExactBalanceNetSummaryDigests(
  result: SyntheticPayPalBalanceNetSummaryReadResult,
  query: ReturnType<typeof buildSyntheticPayPalBalanceNetSummaryReadRequest>,
): Promise<boolean> {
  const querySHA256 = await sha256Hex(["bhg/paypal-balance-net-summary-query/v1", query.from_date, query.to_date, query.locale].join("\n"));
  const resultSHA256 = await sha256Hex(JSON.stringify({
    LastRefreshDate: result.last_refresh_date, ReconciliationPassed: result.reconciliation_passed,
    BalanceColumns: result.balance_summary_columns, BalanceRows: result.balance_summary_rows, NetActivity: result.net_activity,
  }));
  const receiptSHA256 = await sha256Hex([
    "bhg/paypal-balance-net-summary-receipt/v1", PAYPAL_BALANCE_NET_SUMMARY_READ_OPERATION, PAYPAL_BALANCE_NET_SUMMARY_READ_SCOPE,
    querySHA256, resultSHA256, String(result.receipt.currency_count), String(result.receipt.balance_rows),
    String(result.receipt.activity_detail_rows), String(result.receipt.provider_attempts), result.receipt.created_at,
  ].join("\n"));
  return result.receipt.query_sha256 === querySHA256 && result.receipt.result_sha256 === resultSHA256 &&
    result.receipt.receipt_sha256 === receiptSHA256;
}

export async function requestSyntheticPayPalBalanceNetSummaryRead(
  input: SyntheticPayPalBalanceNetSummaryReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalBalanceNetSummaryReadResult> {
  const body = buildSyntheticPayPalBalanceNetSummaryReadRequest(input);
  let response: Response;
  try {
    response = await (options.fetcher ?? fetch)("/api/v1/execution/paypal/reporting/balance-net-summary/read", {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local balance and net activity read could not be reached; current state is UNKNOWN.");
  }
  const payload = await readJSON<unknown>(response);
  if (!isSyntheticPayPalBalanceNetSummaryReadResult(payload, body)) {
    throw new Error("The local balance and net activity response did not match the exact read-only contract; current state is UNKNOWN.");
  }
  let exactDigests = false;
  try { exactDigests = await hasExactBalanceNetSummaryDigests(payload, body); }
  catch { /* An unavailable digest is an unavailable result. */ }
  if (!exactDigests) {
    throw new Error("The local balance and net activity receipt did not match the exact read; current state is UNKNOWN.");
  }
  return payload;
}

export function PayPalBalanceNetSummaryResult({ result }: { result: SyntheticPayPalBalanceNetSummaryReadResult }) {
  return (
    <div className="bhg-paypal-balance-net__result" aria-label="Synthetic PayPal balance and net activity summary">
      <div className="bhg-paypal-balance-net__result-heading">
        <strong>Deterministic synthetic accounting summary</strong>
        <span>{result.from_date} to {result.to_date} · refreshed {result.last_refresh_date}</span>
      </div>
      <p className={result.reconciliation_passed ? "bhg-paypal-balance-net__signal is-passed" : "bhg-paypal-balance-net__signal is-review"}>
        Synthetic provider reconciliation signal: {result.reconciliation_passed ? "passed" : "not passed"}. Advisory only; no BHG records are changed.
      </p>
      {result.balance_summary_rows.length === 0 ? (
        <p>No synthetic balance rows matched this range.</p>
      ) : (
        <section aria-label="Synthetic balance summary">
          <h3>Balance summary</h3>
          <p className="bhg-paypal-balance-net__fixture-label">Illustrative synthetic columns · live column mapping is unqualified</p>
          <div className="bhg-paypal-balance-net__table-wrap">
            <table>
              <thead><tr>{result.balance_summary_columns.map((column) => <th key={column}>{column}</th>)}</tr></thead>
              <tbody>
                {result.balance_summary_rows.map((row, index) => (
                  <tr key={`balance-${index}`}>{row.map((cell, cellIndex) => <td key={cellIndex}>{cell}</td>)}</tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}
      <section aria-label="Synthetic net activity by currency">
        <h3>Net activity by currency</h3>
        {result.net_activity.length === 0 ? <p>No synthetic activity rows matched this range.</p> : (
          <div className="bhg-paypal-balance-net__activity-grid">
            {result.net_activity.map((activity) => (
              <article key={activity.currency_code}>
                <h4>{activity.currency_code}</h4>
                <dl>
                  <div><dt>Net activity</dt><dd>{activity.net_activity_sum}</dd></div>
                  <div><dt>Fees</dt><dd>{activity.fee_sum}</dd></div>
                  <div><dt>Detail rows</dt><dd>{activity.activity_detail_rows}</dd></div>
                </dl>
              </article>
            ))}
          </div>
        )}
      </section>
      <details className="bhg-paypal-balance-net__receipt">
        <summary>Redacted read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{result.receipt.receipt_sha256}</code></dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Response-only; not durably stored. Merchant permission is {result.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </div>
  );
}

export default function PayPalBalanceNetSummaryReadPanel() {
  const [selection, setSelection] = useState<PayPalBalanceNetSummarySelection>({
    fromDate: "2026-11-01",
    toDate: "2026-11-04",
    locale: "en-US",
    confirmReadOnlyRead: false,
  });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalBalanceNetSummaryReadResult | null>(null);
  const requestGeneration = useRef(0);
  const readInFlight = useRef(false);
  const deliberateConsent = useRef(false);
  const actionGeneration = useRef(0);
  const actionToken = actionGeneration.current;

  useEffect(() => () => {
    requestGeneration.current += 1;
    actionGeneration.current += 1;
    deliberateConsent.current = false;
  }, []);

  const updateQuery = (field: "fromDate" | "toDate" | "locale", value: string) => {
    if (readInFlight.current || actionToken !== actionGeneration.current) return;
    const next = updatePayPalBalanceNetSummarySelection(selection, field, value);
    if (next === selection) return;
    requestGeneration.current += 1;
    actionGeneration.current += 1;
    deliberateConsent.current = false;
    setSelection(next);
    setError("");
    setResult(null);
  };

  const readSummary = async () => {
    if (readInFlight.current || actionToken !== actionGeneration.current ||
      !selection.confirmReadOnlyRead || !deliberateConsent.current) return;
    readInFlight.current = true;
    const generation = ++requestGeneration.current;
    actionGeneration.current += 1;
    deliberateConsent.current = false;
    setSelection((current) => ({ ...current, confirmReadOnlyRead: false }));
    setBusy(true);
    setError("");
    setResult(null);
    try {
      const next = await requestSyntheticPayPalBalanceNetSummaryRead(selection);
      if (isCurrentPayPalBalanceNetSummaryRead(generation, requestGeneration.current)) setResult(next);
    } catch (cause) {
      if (isCurrentPayPalBalanceNetSummaryRead(generation, requestGeneration.current)) {
        setError(cause instanceof Error ? cause.message : "The synthetic balance and net activity summary could not be loaded.");
      }
    } finally {
      readInFlight.current = false;
      if (isCurrentPayPalBalanceNetSummaryRead(generation, requestGeneration.current)) setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-balance-net" aria-labelledby="paypal-balance-net-title">
      <header className="bhg-paypal-balance-net__header">
        <div>
          <p className="bhg-paypal-balance-net__eyebrow">F21 PAYPAL PORTFOLIO · REPORTING</p>
          <h2 id="paypal-balance-net-title">Review balance and net activity</h2>
        </div>
        <span>Read only</span>
      </header>
      <p className="bhg-paypal-balance-net__disclosure">
        Synthetic demo only. This uses a deterministic local fake and does not read credentials or contact PayPal. Merchant permission and live report mapping remain unqualified. The reconciliation flag is advisory and never updates BHG records.
      </p>
      <div className="bhg-paypal-balance-net__scope">
        <span>Operation <code>{PAYPAL_BALANCE_NET_SUMMARY_READ_OPERATION}</code></span>
        <span>Exact OAuth scope <code>{PAYPAL_BALANCE_NET_SUMMARY_READ_SCOPE}</code></span>
      </div>
      <div className="bhg-paypal-balance-net__filters">
        <label>From date<input type="date" value={selection.fromDate} disabled={busy} onChange={(event) => updateQuery("fromDate", event.target.value)} /></label>
        <label>To date<input type="date" value={selection.toDate} disabled={busy} onChange={(event) => updateQuery("toDate", event.target.value)} /></label>
        <label>Locale<input value={selection.locale} maxLength={10} disabled={busy} onChange={(event) => updateQuery("locale", event.target.value)} placeholder="en-US" /></label>
      </div>
      <p className="bhg-paypal-balance-net__limit">
        Maximum {PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_DAYS} days · {PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_CURRENCIES} currencies · {PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_ROWS_PER_CURRENCY} detail rows per currency.
      </p>
      <label className="bhg-paypal-balance-net__consent">
        <input type="checkbox" checked={selection.confirmReadOnlyRead} disabled={busy} onChange={(event) => {
          if (readInFlight.current || actionToken !== actionGeneration.current) return;
          actionGeneration.current += 1;
          deliberateConsent.current = event.target.checked;
          setSelection((current) => ({ ...current, confirmReadOnlyRead: event.target.checked }));
          setError("");
          setResult(null);
        }} />
        <span>
          I confirm the synthetic read-only report for {selection.fromDate || "an unset start date"} through {selection.toDate || "an unset end date"} in {selection.locale || "an unset locale"}, under the exact scope shown above.
        </span>
      </label>
      <div className="bhg-paypal-balance-net__actions">
        <button type="button" onClick={() => void readSummary()} disabled={busy || !selection.confirmReadOnlyRead}>
          {busy ? "Reading synthetic report…" : "Read synthetic report"}
        </button>
      </div>
      {error && <p className="bhg-paypal-balance-net__error" role="alert">{error}</p>}
      {result && <PayPalBalanceNetSummaryResult result={result} />}
      <p className="bhg-paypal-balance-net__boundary">This read does not record payments, issue refunds, capture orders, or change account state.</p>
    </section>
  );
}
