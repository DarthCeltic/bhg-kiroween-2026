import { useRef, useState } from "react";
import "./paypal-transaction-search.css";

export const PAYPAL_TRANSACTION_SEARCH_OPERATION = "paypal.transaction.search.read";
export const PAYPAL_TRANSACTION_SEARCH_SCOPE = "https://uri.paypal.com/services/reporting/search/read";
export const PAYPAL_TRANSACTION_SEARCH_MAX_DAYS = 31;
export const PAYPAL_TRANSACTION_SEARCH_MAX_RESULTS = 25;
const transactionStatuses = new Set(["D", "P", "S", "V"]);
const sha256Pattern = /^[a-f0-9]{64}$/;
const utcTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/;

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
  const copy = new Uint8Array(bytes.length);
  copy.set(bytes);
  const digest = await globalThis.crypto.subtle.digest("SHA-256", copy.buffer);
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function exactTransactionSearchQuerySHA256(
  query: ReturnType<typeof buildSyntheticPayPalTransactionSearchRequest>,
): Promise<string> {
  // The search subhandler supplies an empty transaction ID. Match the execution receipt's v2 canonical query.
  const identifierSHA256 = await sha256Hex("bhg/paypal-transaction-search-id/v1\n");
  return sha256Hex([
    "bhg/paypal-transaction-search-query/v2", query.start_date, query.end_date,
    query.transaction_status, query.currency_code, identifierSHA256, String(query.limit),
  ].join("\n"));
}

export function isSyntheticPayPalTransactionSearchResponse(
  value: unknown,
  query: ReturnType<typeof buildSyntheticPayPalTransactionSearchRequest>,
): value is SyntheticPayPalTransactionSearchResponse {
  if (!isRecord(value) || !hasExactKeys(value, ["synthetic_only", "permission", "transactions", "receipt"]) ||
    value.synthetic_only !== true || !Array.isArray(value.transactions) ||
    value.transactions.length > PAYPAL_TRANSACTION_SEARCH_MAX_RESULTS ||
    !value.transactions.every((row) => {
      if (!isRecord(row) || !hasExactKeys(row, ["occurred_at", "status", "gross_amount", "currency_code"]) ||
        !isUTCTimestamp(row.occurred_at) || typeof row.status !== "string" || !transactionStatuses.has(row.status) ||
        typeof row.gross_amount !== "string" || !/^-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$/.test(row.gross_amount) ||
        typeof row.currency_code !== "string" || !/^[A-Z]{3}$/.test(row.currency_code)) return false;
      const occurredAt = Date.parse(row.occurred_at);
      return occurredAt >= Date.parse(query.start_date) && occurredAt <= Date.parse(query.end_date) &&
        (!query.transaction_status || row.status === query.transaction_status) &&
        (!query.currency_code || row.currency_code === query.currency_code);
    })) return false;

  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, [
    "operation", "exact_oauth_scope", "access", "owner_confirmed", "local_execution", "provider_permission_state",
  ]) || permission.operation !== PAYPAL_TRANSACTION_SEARCH_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_TRANSACTION_SEARCH_SCOPE || permission.access !== "read_only" ||
    permission.owner_confirmed !== true || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;

  const receipt = value.receipt;
  if (!isRecord(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "exact_oauth_scope", "query_sha256",
    "result_sha256", "result_count", "maximum_results", "provider_attempts", "provider", "synthetic_only",
    "read_only", "external_provider_contacted", "provider_writes_attempted", "has_more",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^tss_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    typeof receipt.receipt_sha256 === "string" && sha256Pattern.test(receipt.receipt_sha256) &&
    receipt.receipt_id === `tss_${receipt.receipt_sha256.slice(0, 24)}` && isUTCTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_TRANSACTION_SEARCH_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_TRANSACTION_SEARCH_SCOPE &&
    typeof receipt.query_sha256 === "string" && sha256Pattern.test(receipt.query_sha256) &&
    typeof receipt.result_sha256 === "string" && sha256Pattern.test(receipt.result_sha256) &&
    receipt.result_count === value.transactions.length && receipt.maximum_results === query.limit &&
    Number.isInteger(receipt.provider_attempts) && Number(receipt.provider_attempts) >= 1 &&
    Number(receipt.provider_attempts) <= 2 && receipt.provider === "deterministic_synthetic_fake" &&
    receipt.synthetic_only === true && receipt.read_only === true && receipt.external_provider_contacted === false &&
    receipt.provider_writes_attempted === false && typeof receipt.has_more === "boolean";
}

export async function requestSyntheticPayPalTransactionSearch(
  input: SyntheticPayPalTransactionSearchInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalTransactionSearchResponse> {
  const body = buildSyntheticPayPalTransactionSearchRequest(input);
  const fetcher = options.fetcher ?? fetch;
  let response: Response;
  try {
    response = await fetcher("/api/v1/execution/paypal/transactions/search", {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local transaction search could not be reached; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local transaction search was denied or failed (HTTP ${response.status}); current state is UNKNOWN.`);
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The local transaction search response was malformed; current state is UNKNOWN.");
  }
  if (!isSyntheticPayPalTransactionSearchResponse(payload, body)) {
    throw new Error("The local transaction search response did not match the exact read-only contract; current state is UNKNOWN.");
  }
  let exactQueryMatches = false;
  try {
    exactQueryMatches = payload.receipt.query_sha256 === await exactTransactionSearchQuerySHA256(body);
  } catch {
    // Without a secure digest, the receipt cannot be bound to this exact selection.
  }
  if (!exactQueryMatches) {
    throw new Error("The local transaction search response did not match the exact read-only contract; current state is UNKNOWN.");
  }
  return payload;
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
  const searchInFlight = useRef(false);
  const deliberateConsent = useRef(false);

  function changeQuery(update: () => void) {
    if (searchInFlight.current) return;
    deliberateConsent.current = false;
    setConfirmed(false);
    setError("");
    setResult(null);
    update();
  }

  const search = async () => {
    if (searchInFlight.current || !confirmed || !deliberateConsent.current || !startDate || !endDate) return;
    searchInFlight.current = true;
    deliberateConsent.current = false;
    setConfirmed(false);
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
      setError(cause instanceof Error ? cause.message : "The synthetic transaction search could not be completed; current state is UNKNOWN.");
    } finally {
      searchInFlight.current = false;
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
        <label>Start date<input type="date" value={startDate} disabled={busy} onChange={(event) => changeQuery(() => setStartDate(event.target.value))} /></label>
        <label>End date<input type="date" value={endDate} disabled={busy} onChange={(event) => changeQuery(() => setEndDate(event.target.value))} /></label>
        <label>Transaction status
          <select value={transactionStatus} disabled={busy} onChange={(event) => changeQuery(() => setTransactionStatus(event.target.value))}>
            <option value="">Any status</option>
            <option value="S">Successful</option>
            <option value="P">Pending</option>
            <option value="D">Denied</option>
            <option value="V">Reversed</option>
          </select>
        </label>
        <label>Currency (optional)<input maxLength={3} value={currencyCode} disabled={busy} onChange={(event) => changeQuery(() => setCurrencyCode(event.target.value.toUpperCase()))} placeholder="USD" /></label>
      </div>
      <p className="bhg-paypal-search__limit">Date range: at most 31 days · Results: at most {PAYPAL_TRANSACTION_SEARCH_MAX_RESULTS} · Search only reads transaction summary fields.</p>

      <label className="bhg-paypal-search__consent">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => {
          if (searchInFlight.current) return;
          deliberateConsent.current = event.target.checked;
          setConfirmed(event.target.checked);
        }} />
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
