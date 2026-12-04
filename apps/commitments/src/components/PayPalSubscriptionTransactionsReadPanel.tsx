import { useRef, useState } from "react";
import "./paypal-subscription-transactions-read.css";

export const PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_OPERATION = "paypal.subscriptions.transactions.list.read";
export const PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_PROVIDER_OPERATION = "GET /v1/billing/subscriptions/{id}/transactions";
export const PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_SCOPE = "https://uri.paypal.com/services/subscriptions";
export const PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_SCOPE_DESCRIPTION = "Manage plan & subscription. PayPal documents this scope for plan/subscription management, including create, update, revise, suspend, cancel, activate, and capture operations; this local history read has no mutation transport.";
export const PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_ID = "SYNTHETIC-SUBSCRIPTION-001";
export const PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_START = "2026-10-01T00:00:00Z";
export const PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_END = "2026-11-01T00:00:00Z";
export const PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_MAX_ROWS = 10;
export const PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_ROUTE = "/api/v1/execution/paypal/subscriptions/transactions/list";
export const PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_DISCLOSURE = "Synthetic fixture only. This subscription-scoped transaction history is not a real merchant record or payment reconciliation result. Transaction IDs, payer identity/contact, payment references, free text, and provider links are omitted. No provider was contacted.";

export type SyntheticPayPalSubscriptionTransactionsReadResult = {
  state: "synthetic_fixture";
  synthetic_only: true;
  disclosure: string;
  subscription_id: string;
  start_time: string;
  end_time: string;
  permission: {
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    operation_access: "read_only";
    scope_write_capable: true;
    scope_description: string;
    owner_confirmed: true;
    scope_acknowledged: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  transactions: Array<{
    ordinal: number;
    status: "COMPLETED" | "DECLINED" | "PARTIALLY_REFUNDED" | "PENDING" | "REFUNDED" | "FAILED";
    amount: string;
    currency: "USD";
    time: string;
  }>;
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    subscription_id: string;
    start_time: string;
    end_time: string;
    query_sha256: string;
    result_sha256: string;
    result_count: number;
    maximum_results: number;
    provider: "deterministic_synthetic_fake";
    synthetic_only: true;
    read_only: true;
    scope_write_capable: true;
    external_provider_contacted: false;
    provider_writes_attempted: false;
  };
};

type FetchOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalSubscriptionTransactionsReadRequest(input: {
  confirmReadOnlyList: boolean;
  acknowledgeBroadScope: boolean;
}) {
  if (!input.confirmReadOnlyList) throw new Error("Confirm this exact synthetic subscription history before continuing.");
  if (!input.acknowledgeBroadScope) throw new Error("Acknowledge that the subscriptions scope also authorizes plan and subscription management operations before continuing.");
  return {
    subscription_id: PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_ID,
    start_time: PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_START,
    end_time: PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_END,
    confirm_read_only_list: true,
    acknowledge_broad_scope: true,
  } as const;
}

export async function requestSyntheticPayPalSubscriptionTransactionsRead(
  input: { confirmReadOnlyList: boolean; acknowledgeBroadScope: boolean },
  options: FetchOptions = {},
): Promise<SyntheticPayPalSubscriptionTransactionsReadResult> {
  const body = buildSyntheticPayPalSubscriptionTransactionsReadRequest(input);
  const fetcher = options.fetcher ?? fetch;
  let response: Response;
  try {
    response = await fetcher(PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_ROUTE, {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local subscription-history service could not be reached; current state is UNKNOWN.");
  }

  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The subscription-history response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  if (!isSyntheticPayPalSubscriptionTransactionsReadResult(payload)) {
    throw new Error("The response did not match the exact synthetic subscription-history contract; current state is UNKNOWN.");
  }
  return payload;
}

export function isSyntheticPayPalSubscriptionTransactionsReadResult(value: unknown): value is SyntheticPayPalSubscriptionTransactionsReadResult {
  if (!isRecord(value) || !hasExactKeys(value, ["state", "synthetic_only", "disclosure", "subscription_id", "start_time", "end_time", "permission", "transactions", "receipt"])) return false;
  if (value.state !== "synthetic_fixture" || value.synthetic_only !== true ||
    value.disclosure !== PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_DISCLOSURE ||
    value.subscription_id !== PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_ID ||
    value.start_time !== PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_START || value.end_time !== PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_END ||
    !Array.isArray(value.transactions) || value.transactions.length > PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_MAX_ROWS ||
    !value.transactions.every((transaction, index) => isTransaction(transaction) && transaction.ordinal === index + 1)) return false;

  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, [
    "operation", "provider_operation", "exact_oauth_scope", "operation_access", "scope_write_capable",
    "scope_description", "owner_confirmed", "scope_acknowledged", "local_execution", "provider_permission_state",
  ])) return false;
  if (permission.operation !== PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_OPERATION ||
    permission.provider_operation !== PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_SCOPE ||
    permission.operation_access !== "read_only" || permission.scope_write_capable !== true ||
    permission.scope_description !== PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_SCOPE_DESCRIPTION ||
    permission.owner_confirmed !== true || permission.scope_acknowledged !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified") return false;

  const receipt = value.receipt;
  if (!isRecord(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope",
    "subscription_id", "start_time", "end_time", "query_sha256", "result_sha256", "result_count",
    "maximum_results", "provider", "synthetic_only", "read_only", "scope_write_capable",
    "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^ppstr_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSha256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_OPERATION &&
    receipt.provider_operation === PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_PROVIDER_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_SCOPE &&
    receipt.subscription_id === PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_ID &&
    receipt.start_time === PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_START && receipt.end_time === PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_END &&
    isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) &&
    Number.isInteger(receipt.result_count) && receipt.result_count === value.transactions.length &&
    receipt.maximum_results === PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_MAX_ROWS &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.scope_write_capable === true && receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

function isTransaction(value: unknown): value is SyntheticPayPalSubscriptionTransactionsReadResult["transactions"][number] {
  if (!isRecord(value) || !hasExactKeys(value, ["ordinal", "status", "amount", "currency", "time"])) return false;
  return Number.isInteger(value.ordinal) && Number(value.ordinal) > 0 &&
    ["COMPLETED", "DECLINED", "PARTIALLY_REFUNDED", "PENDING", "REFUNDED", "FAILED"].includes(String(value.status)) &&
    typeof value.amount === "string" && /^(?:0|[1-9][0-9]{0,8})\.[0-9]{2}$/.test(value.amount) &&
    value.currency === "USD" && isTimestamp(value.time) &&
    value.time >= PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_START && value.time <= PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_END;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasExactKeys(value: Record<string, unknown>, keys: string[]): boolean {
  const actual = Object.keys(value).sort();
  const expected = [...keys].sort();
  return actual.length === expected.length && actual.every((key, index) => key === expected[index]);
}

function isSha256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

function isTimestamp(value: unknown): value is string {
  return typeof value === "string" && Number.isFinite(Date.parse(value));
}

export function PayPalSubscriptionTransactionsReadSummary({ result }: { result: SyntheticPayPalSubscriptionTransactionsReadResult }) {
  return (
    <div className="bhg-paypal-subscription-transactions__result" aria-label="Synthetic subscription transaction history">
      <div className="bhg-paypal-subscription-transactions__result-head">
        <strong>{result.subscription_id}</strong>
        <span>{result.transactions.length} synthetic transactions</span>
      </div>
      <p className="bhg-paypal-subscription-transactions__window">{result.start_time} through {result.end_time}</p>
      {result.transactions.length === 0 ? <p>No transactions in this synthetic time window.</p> : (
        <div className="bhg-paypal-subscription-transactions__rows">
          {result.transactions.map((transaction) => (
            <div className="bhg-paypal-subscription-transactions__row" key={transaction.ordinal}>
              <strong>{transaction.status}</strong>
              <span>{transaction.amount} {transaction.currency}</span>
              <time dateTime={transaction.time}>{transaction.time}</time>
            </div>
          ))}
        </div>
      )}
      <p className="bhg-paypal-subscription-transactions__receipt">Local receipt {result.receipt.receipt_id} · {result.receipt.receipt_sha256.slice(0, 16)}</p>
      <p className="bhg-paypal-subscription-transactions__boundary">Provider permission: <strong>not qualified</strong>. Synthetic history is not a real payment outcome or reconciliation record.</p>
    </div>
  );
}

export default function PayPalSubscriptionTransactionsReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalSubscriptionTransactionsReadResult | null>(null);
  const [error, setError] = useState("");
  const readInFlight = useRef(false);
  const deliberateConsent = useRef({ confirmed: false, scopeAcknowledged: false });

  async function listHistory() {
    if (readInFlight.current || !confirmed || !scopeAcknowledged ||
      !deliberateConsent.current.confirmed || !deliberateConsent.current.scopeAcknowledged) return;
    readInFlight.current = true;
    deliberateConsent.current = { confirmed: false, scopeAcknowledged: false };
    setLoading(true);
    setResult(null);
    setError("");
    try {
      const loaded = await requestSyntheticPayPalSubscriptionTransactionsRead({
        confirmReadOnlyList: confirmed,
        acknowledgeBroadScope: scopeAcknowledged,
      });
      setResult(loaded);
      setConfirmed(false);
      setScopeAcknowledged(false);
    } catch (caught) {
      setConfirmed(false);
      setScopeAcknowledged(false);
      setError(caught instanceof Error ? caught.message : "The subscription-history read failed; current state is UNKNOWN.");
    } finally {
      readInFlight.current = false;
      setLoading(false);
    }
  }

  const canSubmit = confirmed && scopeAcknowledged && !loading;
  return (
    <section className="bhg-paypal-subscription-transactions" aria-labelledby="bhg-paypal-subscription-transactions-title">
      <header className="bhg-paypal-subscription-transactions__header">
        <div><p className="bhg-paypal-subscription-transactions__eyebrow">F21 PAYPAL PORTFOLIO / READ ONLY</p><h2 id="bhg-paypal-subscription-transactions-title">Review subscription payment history</h2></div>
        <span className="bhg-paypal-subscription-transactions__badge">Synthetic rehearsal</span>
      </header>
      <p className="bhg-paypal-subscription-transactions__disclosure">This fixed local history uses only a synthetic subscription and a 31-day time window. It does not load credentials, contact PayPal, change provider state, or qualify merchant permission.</p>
      <div className="bhg-paypal-subscription-transactions__scope">
        <strong>Provider endpoint:</strong> {PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_PROVIDER_OPERATION}<br />
        <strong>Exact OAuth scope:</strong> <code>{PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_SCOPE}</code><br />
        <strong>Scope warning:</strong> this scope manages plans and subscriptions, including create, update, revise, suspend, cancel, activate, and capture. BHG's local read path has none of those mutation calls.
      </div>
      <div className="bhg-paypal-subscription-transactions__query">
        <div><span>Subscription</span><strong>{PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_ID}</strong></div>
        <div><span>Time window</span><strong>{PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_START} — {PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_END}</strong></div>
        <div><span>Maximum shown</span><strong>{PAYPAL_SUBSCRIPTION_TRANSACTIONS_READ_MAX_ROWS}</strong></div>
      </div>
      <label className="bhg-paypal-subscription-transactions__confirm"><input type="checkbox" checked={confirmed} disabled={loading} onChange={(event) => {
        deliberateConsent.current.confirmed = event.target.checked;
        setConfirmed(event.target.checked);
      }} /> I confirm this exact synthetic subscription-history read.</label>
      <label className="bhg-paypal-subscription-transactions__confirm"><input type="checkbox" checked={scopeAcknowledged} disabled={loading} onChange={(event) => {
        deliberateConsent.current.scopeAcknowledged = event.target.checked;
        setScopeAcknowledged(event.target.checked);
      }} /> I understand this broad scope includes subscription and plan management, including payment capture.</label>
      <p className="bhg-paypal-subscription-transactions__omissions"><strong>Omitted by design:</strong> transaction IDs, payer name/email, payment references, free text, and provider links.</p>
      <div className="bhg-paypal-subscription-transactions__actions">
        <button type="button" disabled={!canSubmit} onClick={() => void listHistory()}>{loading ? "Reading local fixture…" : "Show synthetic history"}</button>
        <span>Provider permission: <strong>not qualified</strong></span>
      </div>
      {error && <p role="alert" className="bhg-paypal-subscription-transactions__error">{error}</p>}
      {result && <PayPalSubscriptionTransactionsReadSummary result={result} />}
    </section>
  );
}
