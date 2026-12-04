import { useState } from "react";
import "./paypal-daily-summary-read.css";

export const PAYPAL_DAILY_SUMMARY_READ_OPERATION = "paypal.daily-summary.read";
export const PAYPAL_DAILY_SUMMARY_READ_SCOPE = "https://uri.paypal.com/services/reporting/dataapiserv/daily/read";
export const PAYPAL_DAILY_SUMMARY_READ_MAX_DAYS = 31;
export const PAYPAL_DAILY_SUMMARY_READ_MAX_CURRENCIES = 8;
export const PAYPAL_DAILY_SUMMARY_READ_MAX_ROWS_PER_CURRENCY = 31;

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
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Daily summary request failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalDailySummaryRead(
  input: SyntheticPayPalDailySummaryReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalDailySummaryReadResult> {
  const body = buildSyntheticPayPalDailySummaryReadRequest(input);
  const response = await (options.fetcher ?? fetch)("/api/v1/execution/paypal/reporting/daily-summary/read", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalDailySummaryReadResult>(response);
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

  const readSummary = async () => {
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticPayPalDailySummaryRead({ fromDate, toDate, locale, confirmReadOnlyRead: confirmed }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic daily summary could not be loaded.");
    } finally {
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
        <label>From date<input type="date" value={fromDate} onChange={(event) => setFromDate(event.target.value)} /></label>
        <label>To date<input type="date" value={toDate} onChange={(event) => setToDate(event.target.value)} /></label>
        <label>Locale<input value={locale} maxLength={10} onChange={(event) => setLocale(event.target.value)} placeholder="en-US" /></label>
      </div>
      <p className="bhg-paypal-daily-summary__limit">
        Maximum {PAYPAL_DAILY_SUMMARY_READ_MAX_DAYS} days · {PAYPAL_DAILY_SUMMARY_READ_MAX_CURRENCIES} currencies · {PAYPAL_DAILY_SUMMARY_READ_MAX_ROWS_PER_CURRENCY} rows per currency.
      </p>
      <label className="bhg-paypal-daily-summary__consent">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => setConfirmed(event.target.checked)} />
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
