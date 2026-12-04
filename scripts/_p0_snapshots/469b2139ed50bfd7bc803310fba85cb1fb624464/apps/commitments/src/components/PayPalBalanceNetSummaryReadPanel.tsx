import { useEffect, useRef, useState } from "react";
import "./paypal-balance-net-summary-read.css";

export const PAYPAL_BALANCE_NET_SUMMARY_READ_OPERATION = "paypal.balance-net-summary.read";
export const PAYPAL_BALANCE_NET_SUMMARY_READ_SCOPE = "https://uri.paypal.com/services/reporting/dataapiserv/balance-net-activity/read";
export const PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_DAYS = 31;
export const PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_CURRENCIES = 8;
export const PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_ROWS_PER_CURRENCY = 31;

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
  let body: T | { error?: string } | undefined;
  try {
    body = (await response.json()) as T | { error?: string };
  } catch {
    body = undefined;
  }
  if (!response.ok) {
    if (response.status === 503) {
      throw new Error("UNKNOWN: a complete safe report was not returned. No BHG records changed.");
    }
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Balance and net activity request failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalBalanceNetSummaryRead(
  input: SyntheticPayPalBalanceNetSummaryReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalBalanceNetSummaryReadResult> {
  const body = buildSyntheticPayPalBalanceNetSummaryReadRequest(input);
  const response = await (options.fetcher ?? fetch)("/api/v1/execution/paypal/reporting/balance-net-summary/read", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalBalanceNetSummaryReadResult>(response);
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

  useEffect(() => () => { requestGeneration.current += 1; }, []);

  const updateQuery = (field: "fromDate" | "toDate" | "locale", value: string) => {
    const next = updatePayPalBalanceNetSummarySelection(selection, field, value);
    if (next === selection) return;
    requestGeneration.current += 1;
    setSelection(next);
    setBusy(false);
    setError("");
    setResult(null);
  };

  const readSummary = async () => {
    const generation = ++requestGeneration.current;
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
        <label>From date<input type="date" value={selection.fromDate} onChange={(event) => updateQuery("fromDate", event.target.value)} /></label>
        <label>To date<input type="date" value={selection.toDate} onChange={(event) => updateQuery("toDate", event.target.value)} /></label>
        <label>Locale<input value={selection.locale} maxLength={10} onChange={(event) => updateQuery("locale", event.target.value)} placeholder="en-US" /></label>
      </div>
      <p className="bhg-paypal-balance-net__limit">
        Maximum {PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_DAYS} days · {PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_CURRENCIES} currencies · {PAYPAL_BALANCE_NET_SUMMARY_READ_MAX_ROWS_PER_CURRENCY} detail rows per currency.
      </p>
      <label className="bhg-paypal-balance-net__consent">
        <input type="checkbox" checked={selection.confirmReadOnlyRead} disabled={busy} onChange={(event) => setSelection((current) => ({ ...current, confirmReadOnlyRead: event.target.checked }))} />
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
