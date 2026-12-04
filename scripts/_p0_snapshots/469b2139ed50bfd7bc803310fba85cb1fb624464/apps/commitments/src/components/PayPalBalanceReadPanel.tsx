import { useState } from "react";
import "./paypal-balance-read.css";

export const PAYPAL_BALANCE_READ_OPERATION = "paypal.balance.read";
export const PAYPAL_BALANCE_READ_SCOPE = "https://uri.paypal.com/services/reporting/balances/read";
export const PAYPAL_BALANCE_READ_MAX_ROWS = 10;

export type SyntheticPayPalBalanceRow = {
  currency_code: string;
  primary: boolean;
  total_balance: string;
  available_balance: string;
  withheld_balance: string;
};

export type SyntheticPayPalBalanceSnapshot = {
  synthetic_only: boolean;
  as_of_time: string;
  last_refresh_time: string;
  permission: {
    operation: string;
    exact_oauth_scope: string;
    access: string;
    owner_confirmed: boolean;
    local_execution: string;
    provider_permission_state: string;
  };
  balances: SyntheticPayPalBalanceRow[];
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

export type SyntheticPayPalBalanceReadInput = {
  currencyCode?: string;
  confirmReadOnlyRead: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalBalanceReadRequest(input: SyntheticPayPalBalanceReadInput) {
  if (!input.confirmReadOnlyRead) {
    throw new Error("Confirm the synthetic-only read-only balance snapshot before continuing.");
  }
  const currencyCode = input.currencyCode?.trim().toUpperCase() ?? "";
  if (currencyCode && !/^[A-Z]{3}$/.test(currencyCode)) {
    throw new Error("Enter a three-letter currency code.");
  }
  return { currency_code: currencyCode, confirm_read_only_read: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Balance snapshot request failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalBalanceRead(
  input: SyntheticPayPalBalanceReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalBalanceSnapshot> {
  const body = buildSyntheticPayPalBalanceReadRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/balances/read", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalBalanceSnapshot>(response);
}

export function PayPalBalanceSnapshotSummary({ snapshot }: { snapshot: SyntheticPayPalBalanceSnapshot }) {
  return (
    <div className="bhg-paypal-balance__snapshot" aria-label="Synthetic PayPal balance snapshot">
      <div className="bhg-paypal-balance__summary-heading">
        <strong>Deterministic synthetic balance sample</strong>
        <span>{snapshot.balances.length} currencies{snapshot.receipt.has_more ? " · more available" : ""}</span>
      </div>
      <p>Snapshot as of {new Date(snapshot.as_of_time).toLocaleString()} · refreshed {new Date(snapshot.last_refresh_time).toLocaleString()}</p>
      {snapshot.balances.length === 0 ? (
        <p>No synthetic balances matched this currency filter.</p>
      ) : (
        <div className="bhg-paypal-balance__rows">
          {snapshot.balances.map((balance) => (
            <article key={balance.currency_code}>
              <div><strong>{balance.currency_code}</strong>{balance.primary && <span>Primary</span>}</div>
              <dl>
                <div><dt>Total</dt><dd>{balance.total_balance}</dd></div>
                <div><dt>Available</dt><dd>{balance.available_balance}</dd></div>
                <div><dt>Withheld</dt><dd>{balance.withheld_balance}</dd></div>
              </dl>
            </article>
          ))}
        </div>
      )}
      <details className="bhg-paypal-balance__receipt">
        <summary>Redacted balance receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{snapshot.receipt.receipt_id}</code></dd></div>
          <div><dt>Operation</dt><dd><code>{snapshot.receipt.operation}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{snapshot.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Query digest</dt><dd><code>{snapshot.receipt.query_sha256}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{snapshot.receipt.receipt_sha256}</code></dd></div>
          <div><dt>External provider contacted</dt><dd>{snapshot.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Response-only; not durably stored. Provider permission is {snapshot.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </div>
  );
}

export default function PayPalBalanceReadPanel() {
  const [currencyCode, setCurrencyCode] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [snapshot, setSnapshot] = useState<SyntheticPayPalBalanceSnapshot | null>(null);

  const readSnapshot = async () => {
    setBusy(true);
    setError("");
    setSnapshot(null);
    try {
      setSnapshot(await requestSyntheticPayPalBalanceRead({ currencyCode, confirmReadOnlyRead: confirmed }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic balance snapshot could not be loaded.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-balance" aria-labelledby="paypal-balance-title">
      <header className="bhg-paypal-balance__header">
        <div>
          <p className="bhg-paypal-balance__eyebrow">F21 PAYPAL PORTFOLIO · BALANCE READ</p>
          <h2 id="paypal-balance-title">Inspect a balance snapshot</h2>
        </div>
        <span>Read only</span>
      </header>
      <p className="bhg-paypal-balance__disclosure">
        Synthetic demo only. This separate operation uses a deterministic local fake; it does not read credentials or contact PayPal. Provider permission remains unqualified.
      </p>
      <div className="bhg-paypal-balance__scope">
        <span>Operation <code>{PAYPAL_BALANCE_READ_OPERATION}</code></span>
        <span>Exact OAuth scope <code>{PAYPAL_BALANCE_READ_SCOPE}</code></span>
      </div>
      <label className="bhg-paypal-balance__currency">Currency filter (optional)
        <input maxLength={3} value={currencyCode} onChange={(event) => setCurrencyCode(event.target.value.toUpperCase())} placeholder="USD" />
      </label>
      <p className="bhg-paypal-balance__limit">At most {PAYPAL_BALANCE_READ_MAX_ROWS} currency rows · account identifiers are discarded · no payment action is available.</p>
      <label className="bhg-paypal-balance__consent">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => setConfirmed(event.target.checked)} />
        <span>I confirm this synthetic-only read-only balance preview.</span>
      </label>
      <div className="bhg-paypal-balance__actions">
        <button type="button" onClick={() => void readSnapshot()} disabled={busy || !confirmed}>
          {busy ? "Reading synthetic sample…" : "Read synthetic balance"}
        </button>
      </div>
      {error && <p className="bhg-paypal-balance__error" role="alert">{error}</p>}
      {snapshot && <PayPalBalanceSnapshotSummary snapshot={snapshot} />}
      <p className="bhg-paypal-balance__write-boundary">This read does not record payments, issue refunds, capture orders, or change account state.</p>
    </section>
  );
}
