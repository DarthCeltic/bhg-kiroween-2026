import { useState } from "react";
import "./paypal-transaction-search.css";

export const PAYPAL_TRANSACTION_SEARCH_OPERATION = "paypal.transaction.search.read";
export const PAYPAL_TRANSACTION_SEARCH_SCOPE = "https://uri.paypal.com/services/reporting/search/read";
export const PAYPAL_TRANSACTION_SEARCH_MAX_DAYS = 31;
export const PAYPAL_TRANSACTION_SEARCH_MAX_RESULTS = 25;

export function transactionSearchButtonLabel(busy: boolean): string {
  return busy ? "Searching synthetic fixture..." : "Search synthetic activity";
}

export type SyntheticPayPalTransactionRow = {
  occurred_at: string;
  status: string;
  gross_amount: string;
  currency_code: string;
};

export type SyntheticPayPalTransactionSearchResponse = {
  synthetic_only: boolean;
  permission: {
    operation: string;
    exact_oauth_scope: string;
    access: string;
    owner_confirmed: boolean;
    local_execution: string;
    provider_permission_state: string;
  };
  transactions: SyntheticPayPalTransactionRow[];
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    exact_oauth_scope: string;
    query_sha256: string;
    result_sha256: string;
    result_count: number;
    maximum_results: number;
    provider_attempts: number;
    provider: string;
    synthetic_only: boolean;
    read_only: boolean;
    external_provider_contacted: boolean;
    provider_writes_attempted: boolean;
    has_more: boolean;
  };
};

export type SyntheticPayPalTransactionSearchInput = {
  startDate: string;
  endDate: string;
  transactionStatus?: string;
  currencyCode?: string;
  confirmReadOnlySearch: boolean;
};

type RequestOptions = {
  fetcher?: typeof fetch;
};

function toUTCDateTime(date: string, endOfDay: boolean): string {
  const parsedDate = new Date(`${date}T00:00:00Z`);
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date) || Number.isNaN(parsedDate.getTime()) || parsedDate.toISOString().slice(0, 10) !== date) {
    throw new Error("Enter valid start and end dates.");
  }
  return `${date}T${endOfDay ? "23:59:59" : "00:00:00"}Z`;
}

export function buildSyntheticPayPalTransactionSearchRequest(input: SyntheticPayPalTransactionSearchInput) {
  if (!input.confirmReadOnlySearch) {
    throw new Error("Confirm the synthetic-only read-only search before continuing.");
  }
  const startDate = toUTCDateTime(input.startDate, false);
  const endDate = toUTCDateTime(input.endDate, true);
  const rangeMilliseconds = Date.parse(endDate) - Date.parse(startDate);
  if (rangeMilliseconds < 0 || rangeMilliseconds > PAYPAL_TRANSACTION_SEARCH_MAX_DAYS * 24 * 60 * 60 * 1000) {
    throw new Error("Choose a date window no longer than 31 days.");
  }
  const transactionStatus = input.transactionStatus?.trim() ?? "";
  if (transactionStatus && !["D", "P", "S", "V"].includes(transactionStatus)) {
    throw new Error("Choose a supported transaction status.");
  }
  const currencyCode = input.currencyCode?.trim().toUpperCase() ?? "";
  if (currencyCode && !/^[A-Z]{3}$/.test(currencyCode)) {
    throw new Error("Enter a three-letter currency code.");
  }
  return {
    start_date: startDate,
    end_date: endDate,
    transaction_status: transactionStatus,
    currency_code: currencyCode,
    limit: PAYPAL_TRANSACTION_SEARCH_MAX_RESULTS,
    confirm_read_only_search: true,
  };
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Transaction search request failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalTransactionSearch(
  input: SyntheticPayPalTransactionSearchInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalTransactionSearchResponse> {
  const body = buildSyntheticPayPalTransactionSearchRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/transactions/search", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalTransactionSearchResponse>(response);
}

export function PayPalTransactionSearchSummary({ result }: { result: SyntheticPayPalTransactionSearchResponse }) {
  return (
    <div className="bhg-paypal-search__result" aria-label="Synthetic transaction search result">
      <div className="bhg-paypal-search__result-heading">
        <strong>Deterministic synthetic results</strong>
        <span>{result.receipt.result_count} rows{result.receipt.has_more ? " · more available" : ""}</span>
      </div>
      {result.transactions.length === 0 ? (
        <p>No synthetic transactions matched this window.</p>
      ) : (
        <div className="bhg-paypal-search__rows">
          {result.transactions.map((transaction, index) => (
            <article key={`${transaction.occurred_at}-${index}`}>
              <time dateTime={transaction.occurred_at}>{new Date(transaction.occurred_at).toLocaleString()}</time>
              <span>{transaction.status}</span>
              <strong>{transaction.gross_amount} {transaction.currency_code}</strong>
            </article>
          ))}
        </div>
      )}
      <details className="bhg-paypal-search__receipt">
        <summary>Redacted search receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{result.receipt.receipt_sha256}</code></dd></div>
          <div><dt>Provider attempts</dt><dd>{result.receipt.provider_attempts}</dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>This receipt is response-only and not durably stored.</p>
      </details>
    </div>
  );
}

export default function PayPalTransactionSearchPanel() {
  const [startDate, setStartDate] = useState("");
  const [endDate, setEndDate] = useState("");
  const [transactionStatus, setTransactionStatus] = useState("");
  const [currencyCode, setCurrencyCode] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalTransactionSearchResponse | null>(null);

  const search = async () => {
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticPayPalTransactionSearch({
        startDate,
        endDate,
        transactionStatus,
        currencyCode,
        confirmReadOnlySearch: confirmed,
      }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic transaction search could not be completed.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-search" aria-labelledby="paypal-search-title">
      <header className="bhg-paypal-search__header">
        <div>
          <p className="bhg-paypal-search__eyebrow">F21 PAYPAL PORTFOLIO · TRANSACTION SEARCH</p>
          <h2 id="paypal-search-title">Inspect transaction activity</h2>
        </div>
        <span className="bhg-paypal-search__badge">Read only</span>
      </header>

      <div className="bhg-paypal-search__disclosure">
        <strong>Synthetic demo only.</strong> This separate F21 read-only preview calls a deterministic local fake. It does not expand the P0 invoice adapter, read PayPal credentials, or contact PayPal; provider permission remains unqualified.
      </div>

      <div className="bhg-paypal-search__scope">
        <span>Operation <code>{PAYPAL_TRANSACTION_SEARCH_OPERATION}</code></span>
        <span>Exact OAuth scope <code>{PAYPAL_TRANSACTION_SEARCH_SCOPE}</code></span>
      </div>

      <div className="bhg-paypal-search__filters">
        <label>Start date<input type="date" value={startDate} onChange={(event) => setStartDate(event.target.value)} /></label>
        <label>End date<input type="date" value={endDate} onChange={(event) => setEndDate(event.target.value)} /></label>
        <label>Transaction status
          <select value={transactionStatus} onChange={(event) => setTransactionStatus(event.target.value)}>
            <option value="">Any status</option>
            <option value="S">Successful</option>
            <option value="P">Pending</option>
            <option value="D">Denied</option>
            <option value="V">Reversed</option>
          </select>
        </label>
        <label>Currency (optional)<input maxLength={3} value={currencyCode} onChange={(event) => setCurrencyCode(event.target.value.toUpperCase())} placeholder="USD" /></label>
      </div>
      <p className="bhg-paypal-search__limit">Date range: at most 31 days · Results: at most {PAYPAL_TRANSACTION_SEARCH_MAX_RESULTS} · Search only reads transaction summary fields.</p>

      <label className="bhg-paypal-search__consent">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => setConfirmed(event.target.checked)} />
        <span>I confirm I want this synthetic-only read-only search preview.</span>
      </label>

      <div className="bhg-paypal-search__actions">
        <button type="button" onClick={() => void search()} disabled={busy || !confirmed || !startDate || !endDate}>
          {transactionSearchButtonLabel(busy)}
        </button>
      </div>

      {error && <p className="bhg-paypal-search__error" role="alert">{error}</p>}
      {result && <PayPalTransactionSearchSummary result={result} />}

      <p className="bhg-paypal-search__write-boundary">Invoice sending, payment recording, refunds, and order capture are not available here.</p>
    </section>
  );
}
