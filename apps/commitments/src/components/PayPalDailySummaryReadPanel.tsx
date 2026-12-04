import { useRef, useState } from "react";
import "./paypal-daily-summary-read.css";

export const PAYPAL_DAILY_SUMMARY_READ_OPERATION = "paypal.daily-summary.read";
export const PAYPAL_DAILY_SUMMARY_READ_SCOPE = "https://uri.paypal.com/services/reporting/dataapiserv/daily/read";
export const PAYPAL_DAILY_SUMMARY_READ_MAX_DAYS = 31;
export const PAYPAL_DAILY_SUMMARY_READ_MAX_CURRENCIES = 8;
export const PAYPAL_DAILY_SUMMARY_READ_MAX_ROWS_PER_CURRENCY = 31;
const allowedActivities = new Set(["PAYMENT", "REFUND", "FEE", "CHARGEBACK"]);
const sha256Pattern = /^[a-f0-9]{64}$/;
const utcTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/;

export type SyntheticPayPalDailySummaryCurrency = {
  currency_code: string;
  activities: string[];
  rows: string[][];
};

export type SyntheticPayPalDailySummaryReadResult = {
  synthetic_only: boolean;
  from_date: string;
  to_date: string;
  locale: string;
  permission: {
    operation: string;
    exact_oauth_scope: string;
    access: string;
    owner_confirmed: boolean;
    local_execution: string;
    provider_permission_state: string;
  };
  currencies: SyntheticPayPalDailySummaryCurrency[];
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    exact_oauth_scope: string;
    query_sha256: string;
    result_sha256: string;
    currency_count: number;
    result_rows: number;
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

export type SyntheticPayPalDailySummaryReadInput = {
  fromDate: string;
  toDate: string;
  locale: string;
  confirmReadOnlyRead: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

function validDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00.000Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

export function buildSyntheticPayPalDailySummaryReadRequest(input: SyntheticPayPalDailySummaryReadInput) {
  if (!input.confirmReadOnlyRead) {
    throw new Error("Confirm the synthetic-only read-only daily summary before continuing.");
  }
  if (!validDate(input.fromDate) || !validDate(input.toDate)) {
    throw new Error("Choose valid start and end dates.");
  }
  const days = (Date.parse(`${input.toDate}T00:00:00.000Z`) - Date.parse(`${input.fromDate}T00:00:00.000Z`)) / 86_400_000 + 1;
  if (days < 1 || days > PAYPAL_DAILY_SUMMARY_READ_MAX_DAYS) {
    throw new Error(`Choose a date range of ${PAYPAL_DAILY_SUMMARY_READ_MAX_DAYS} days or less.`);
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
  catch { throw new Error("The local daily summary response was malformed; current state is UNKNOWN."); }
  if (!response.ok) throw new Error(`The local daily summary was denied or failed (HTTP ${response.status}); current state is UNKNOWN.`);
  return body as T;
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
  const bytes = new TextEncoder().encode(value);
  const digest = await globalThis.crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

function isSyntheticPayPalDailySummaryReadResult(
  value: unknown,
  query: ReturnType<typeof buildSyntheticPayPalDailySummaryReadRequest>,
): value is SyntheticPayPalDailySummaryReadResult {
  if (!isRecord(value) || !hasExactKeys(value, ["synthetic_only", "from_date", "to_date", "locale", "permission", "currencies", "receipt"]) ||
    value.synthetic_only !== true || value.from_date !== query.from_date || value.to_date !== query.to_date || value.locale !== query.locale ||
    !Array.isArray(value.currencies) || value.currencies.length > PAYPAL_DAILY_SUMMARY_READ_MAX_CURRENCIES) return false;

  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, [
    "operation", "exact_oauth_scope", "access", "owner_confirmed", "local_execution", "provider_permission_state",
  ]) || permission.operation !== PAYPAL_DAILY_SUMMARY_READ_OPERATION || permission.exact_oauth_scope !== PAYPAL_DAILY_SUMMARY_READ_SCOPE ||
    permission.access !== "read_only" || permission.owner_confirmed !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified") return false;

  const seenCurrencies = new Set<string>();
  let rowCount = 0;
  for (const currency of value.currencies) {
    if (!isRecord(currency) || !hasExactKeys(currency, ["currency_code", "activities", "rows"]) ||
      typeof currency.currency_code !== "string" || !/^[A-Z]{3}$/.test(currency.currency_code) ||
      seenCurrencies.has(currency.currency_code) || !Array.isArray(currency.activities) ||
      currency.activities.length < 1 || currency.activities.length > 16 ||
      !currency.activities.every((activity: unknown) => typeof activity === "string" && allowedActivities.has(activity)) ||
      new Set(currency.activities).size !== currency.activities.length || !Array.isArray(currency.rows) ||
      currency.rows.length < 1 || currency.rows.length > PAYPAL_DAILY_SUMMARY_READ_MAX_ROWS_PER_CURRENCY) return false;
    seenCurrencies.add(currency.currency_code);
    for (const row of currency.rows) {
      if (!Array.isArray(row) || row.length !== 4 ||
        !row.every((cell) => typeof cell === "string" && cell.length > 0 && cell.length <= 32) ||
        !validDate(row[0]) || row[0] < query.from_date || row[0] > query.to_date ||
        !allowedActivities.has(row[1]) || !/^(?:0|[1-9][0-9]{0,5})$/.test(row[2]) ||
        !/^-?(?:0|[1-9][0-9]{0,12})(?:\.[0-9]{1,4})?$/.test(row[3])) return false;
      rowCount += 1;
    }
  }

  const receipt = value.receipt;
  if (!isRecord(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "exact_oauth_scope", "query_sha256",
    "result_sha256", "currency_count", "result_rows", "maximum_currencies", "maximum_rows_per_currency",
    "provider_attempts", "provider", "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && typeof receipt.receipt_sha256 === "string" &&
    sha256Pattern.test(receipt.receipt_sha256) && receipt.receipt_id === `pdsr_${receipt.receipt_sha256.slice(0, 24)}` &&
    isUTCTimestamp(receipt.created_at) && receipt.operation === PAYPAL_DAILY_SUMMARY_READ_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_DAILY_SUMMARY_READ_SCOPE && typeof receipt.query_sha256 === "string" &&
    sha256Pattern.test(receipt.query_sha256) && typeof receipt.result_sha256 === "string" &&
    sha256Pattern.test(receipt.result_sha256) && receipt.currency_count === value.currencies.length &&
    receipt.result_rows === rowCount && receipt.maximum_currencies === PAYPAL_DAILY_SUMMARY_READ_MAX_CURRENCIES &&
    receipt.maximum_rows_per_currency === PAYPAL_DAILY_SUMMARY_READ_MAX_ROWS_PER_CURRENCY &&
    Number.isInteger(receipt.provider_attempts) && Number(receipt.provider_attempts) >= 1 && Number(receipt.provider_attempts) <= 2 &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

async function hasExactDailySummaryDigests(
  result: SyntheticPayPalDailySummaryReadResult,
  query: ReturnType<typeof buildSyntheticPayPalDailySummaryReadRequest>,
): Promise<boolean> {
  const querySHA256 = await sha256Hex(["bhg/paypal-daily-summary-query/v1", query.from_date, query.to_date, query.locale].join("\n"));
  const resultSHA256 = await sha256Hex(JSON.stringify(result.currencies));
  const receiptSHA256 = await sha256Hex([
    "bhg/paypal-daily-summary-receipt/v1", PAYPAL_DAILY_SUMMARY_READ_OPERATION, PAYPAL_DAILY_SUMMARY_READ_SCOPE,
    querySHA256, resultSHA256, String(result.receipt.currency_count), String(result.receipt.result_rows),
    String(result.receipt.provider_attempts), result.receipt.created_at,
  ].join("\n"));
  return result.receipt.query_sha256 === querySHA256 && result.receipt.result_sha256 === resultSHA256 &&
    result.receipt.receipt_sha256 === receiptSHA256;
}

export async function requestSyntheticPayPalDailySummaryRead(
  input: SyntheticPayPalDailySummaryReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalDailySummaryReadResult> {
  const body = buildSyntheticPayPalDailySummaryReadRequest(input);
  let response: Response;
  try {
    response = await (options.fetcher ?? fetch)("/api/v1/execution/paypal/reporting/daily-summary/read", {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local daily summary could not be reached; current state is UNKNOWN.");
  }
  const payload = await readJSON<unknown>(response);
  if (!isSyntheticPayPalDailySummaryReadResult(payload, body)) {
    throw new Error("The local daily summary response did not match the exact read-only contract; current state is UNKNOWN.");
  }
  let exactDigests = false;
  try { exactDigests = await hasExactDailySummaryDigests(payload, body); }
  catch { /* Digest failure is an unavailable result. */ }
  if (!exactDigests) {
    throw new Error("The local daily summary receipt did not match the exact read; current state is UNKNOWN.");
  }
  return payload;
}

export function PayPalDailySummaryReadSummary({ result }: { result: SyntheticPayPalDailySummaryReadResult }) {
  return (
    <div className="bhg-paypal-daily-summary__result" aria-label="Synthetic PayPal daily summary result">
      <div className="bhg-paypal-daily-summary__result-heading">
        <strong>Deterministic synthetic daily summary</strong>
        <span>{result.from_date} to {result.to_date} · {result.currencies.length} currencies</span>
      </div>
      {result.currencies.length === 0 ? (
        <p>No synthetic rows matched this date range.</p>
      ) : (
        <div className="bhg-paypal-daily-summary__currencies">
          {result.currencies.map((currency) => (
            <article key={currency.currency_code}>
              <h3>{currency.currency_code}</h3>
              <p>Activity labels: {currency.activities.join(", ")}</p>
              <p className="bhg-paypal-daily-summary__fixture-label">Illustrative fixture columns · not a verified live PayPal field mapping</p>
              <div className="bhg-paypal-daily-summary__table-wrap">
                <table>
                  <thead><tr><th>Date</th><th>Activity</th><th>Count</th><th>Amount</th></tr></thead>
                  <tbody>
                    {currency.rows.map((row, index) => (
                      <tr key={`${currency.currency_code}-${index}`}>
                        <td>{row[0]}</td><td>{row[1]}</td><td>{row[2]}</td><td>{row[3]}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </article>
          ))}
        </div>
      )}
      <details className="bhg-paypal-daily-summary__receipt">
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

export default function PayPalDailySummaryReadPanel() {
  const [fromDate, setFromDate] = useState("2026-11-01");
  const [toDate, setToDate] = useState("2026-11-04");
  const [locale, setLocale] = useState("en-US");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalDailySummaryReadResult | null>(null);
  const readInFlight = useRef(false);
  const deliberateConsent = useRef(false);
  const actionGeneration = useRef(0);
  const actionToken = actionGeneration.current;

  function changeQuery(update: () => void) {
    if (readInFlight.current || actionToken !== actionGeneration.current) return;
    actionGeneration.current += 1;
    deliberateConsent.current = false;
    setConfirmed(false);
    setError("");
    setResult(null);
    update();
  }

  const readSummary = async () => {
    if (readInFlight.current || actionToken !== actionGeneration.current || !confirmed || !deliberateConsent.current) return;
    readInFlight.current = true;
    actionGeneration.current += 1;
    deliberateConsent.current = false;
    setConfirmed(false);
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticPayPalDailySummaryRead({ fromDate, toDate, locale, confirmReadOnlyRead: confirmed }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic daily summary could not be loaded; current state is UNKNOWN.");
    } finally {
      readInFlight.current = false;
      setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-daily-summary" aria-labelledby="paypal-daily-summary-title">
      <header className="bhg-paypal-daily-summary__header">
        <div>
          <p className="bhg-paypal-daily-summary__eyebrow">F21 PAYPAL PORTFOLIO · DAILY SUMMARY</p>
          <h2 id="paypal-daily-summary-title">Review a daily report</h2>
        </div>
        <span>Read only</span>
      </header>
      <p className="bhg-paypal-daily-summary__disclosure">
        Synthetic demo only. This uses a deterministic local fake and does not read credentials or contact PayPal. Merchant permission and the live mapping of PayPal's unlabeled summary columns remain unqualified.
      </p>
      <div className="bhg-paypal-daily-summary__scope">
        <span>Operation <code>{PAYPAL_DAILY_SUMMARY_READ_OPERATION}</code></span>
        <span>Exact OAuth scope <code>{PAYPAL_DAILY_SUMMARY_READ_SCOPE}</code></span>
      </div>
      <div className="bhg-paypal-daily-summary__filters">
        <label>From date<input type="date" value={fromDate} disabled={busy} onChange={(event) => changeQuery(() => setFromDate(event.target.value))} /></label>
        <label>To date<input type="date" value={toDate} disabled={busy} onChange={(event) => changeQuery(() => setToDate(event.target.value))} /></label>
        <label>Locale<input value={locale} maxLength={10} disabled={busy} onChange={(event) => changeQuery(() => setLocale(event.target.value))} placeholder="en-US" /></label>
      </div>
      <p className="bhg-paypal-daily-summary__limit">
        Maximum {PAYPAL_DAILY_SUMMARY_READ_MAX_DAYS} days · {PAYPAL_DAILY_SUMMARY_READ_MAX_CURRENCIES} currencies · {PAYPAL_DAILY_SUMMARY_READ_MAX_ROWS_PER_CURRENCY} rows per currency.
      </p>
      <label className="bhg-paypal-daily-summary__consent">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => {
          if (readInFlight.current || actionToken !== actionGeneration.current) return;
          actionGeneration.current += 1;
          deliberateConsent.current = event.target.checked;
          setConfirmed(event.target.checked);
          setError("");
          setResult(null);
        }} />
        <span>I confirm this synthetic-only read-only daily summary.</span>
      </label>
      <div className="bhg-paypal-daily-summary__actions">
        <button type="button" onClick={() => void readSummary()} disabled={busy || !confirmed}>
          {busy ? "Reading synthetic report…" : "Read synthetic daily summary"}
        </button>
      </div>
      {error && <p className="bhg-paypal-daily-summary__error" role="alert">{error}</p>}
      {result && <PayPalDailySummaryReadSummary result={result} />}
      <p className="bhg-paypal-daily-summary__boundary">This read does not record payments, issue refunds, capture orders, or change account state.</p>
    </section>
  );
}
