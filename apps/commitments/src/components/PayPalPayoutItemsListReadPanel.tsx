import { useEffect, useRef, useState } from "react";
import "./paypal-payout-items-list-read.css";

export const PAYPAL_PAYOUT_ITEMS_LIST_OPERATION = "paypal.payouts.items.list.read";
export const PAYPAL_PAYOUT_ITEMS_LIST_PROVIDER_OPERATION = "GET /v1/payments/payouts/{id}";
export const PAYPAL_PAYOUT_ITEMS_LIST_SCOPE = "https://uri.paypal.com/payments/payouts";
export const PAYPAL_PAYOUT_ITEMS_LIST_SCOPE_DESCRIPTION = "Payout to a list of recipients";
export const PAYPAL_PAYOUT_ITEMS_LIST_ROUTE = "/api/v1/execution/paypal/payouts/items/list";
export const PAYPAL_PAYOUT_ITEMS_LIST_BATCH_ID = "SYNTHETIC-PAYOUT-BATCH-001";
export const PAYPAL_PAYOUT_ITEMS_LIST_MAX_ITEMS = 10;

export type SyntheticPayPalPayoutItemsListRow = {
  reference: string;
  status: "SUCCESS" | "FAILED" | "PENDING" | "UNCLAIMED" | "RETURNED" | "ONHOLD" | "BLOCKED" | "REFUNDED" | "REVERSED";
  amount: { currency: string; value: string };
  fee: { currency: string; value: string };
  recipient_type: "EMAIL" | "PHONE" | "PAYPAL_ID";
  recipient_wallet?: "PAYPAL" | "VENMO";
  time_processed?: string;
};

export type SyntheticPayPalPayoutItemsListResponse = {
  synthetic_only: true;
  permission: {
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    scope_description: string;
    access: "read_only";
    owner_confirmed: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  batch_id: string;
  items: SyntheticPayPalPayoutItemsListRow[];
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    batch_id: string;
    query_sha256: string;
    result_sha256: string;
    item_count: number;
    maximum_items: number;
    provider_attempts: number;
    provider: "deterministic_synthetic_fake";
    synthetic_only: true;
    read_only: true;
    external_provider_contacted: false;
    provider_writes_attempted: false;
  };
};

type ReadOptions = { fetcher?: typeof fetch };
type Sequence = {
  begin: () => number;
  invalidate: () => void;
  dispose: () => void;
  isCurrent: (token: number) => boolean;
};

export function buildSyntheticPayPalPayoutItemsListRequest(input: {
  batchID: string;
  confirmReadOnlyList: boolean;
  acknowledgePayoutScope: boolean;
}) {
  if (!input.confirmReadOnlyList) throw new Error("Confirm this exact synthetic payout-items list before continuing.");
  if (input.batchID !== PAYPAL_PAYOUT_ITEMS_LIST_BATCH_ID) throw new Error("Select the exact fixed synthetic payout batch ID.");
  if (!input.acknowledgePayoutScope) throw new Error("Acknowledge the payout scope and its create/cancel capability before continuing.");
  return {
    batch_id: PAYPAL_PAYOUT_ITEMS_LIST_BATCH_ID,
    confirm_read_only_list: true,
    acknowledge_payout_scope: true,
  };
}

export function isSyntheticPayPalPayoutItemsListResponse(value: unknown): value is SyntheticPayPalPayoutItemsListResponse {
  if (!isObject(value) || !hasExactKeys(value, ["synthetic_only", "permission", "batch_id", "items", "receipt"]) ||
    value.synthetic_only !== true || value.batch_id !== PAYPAL_PAYOUT_ITEMS_LIST_BATCH_ID || !Array.isArray(value.items) || value.items.length > PAYPAL_PAYOUT_ITEMS_LIST_MAX_ITEMS) return false;
  const permission = value.permission;
  if (!isObject(permission) || !hasExactKeys(permission, [
    "operation", "provider_operation", "exact_oauth_scope", "scope_description", "access", "owner_confirmed", "local_execution", "provider_permission_state",
  ]) || permission.operation !== PAYPAL_PAYOUT_ITEMS_LIST_OPERATION || permission.provider_operation !== PAYPAL_PAYOUT_ITEMS_LIST_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_PAYOUT_ITEMS_LIST_SCOPE || permission.scope_description !== PAYPAL_PAYOUT_ITEMS_LIST_SCOPE_DESCRIPTION ||
    permission.access !== "read_only" || permission.owner_confirmed !== true || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;
  if (!value.items.every(isPayoutItemRow) || new Set(value.items.map((item) => item.reference)).size !== value.items.length) return false;
  const receipt = value.receipt;
  if (!isObject(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope", "batch_id", "query_sha256", "result_sha256",
    "item_count", "maximum_items", "provider_attempts", "provider", "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^ppil_[a-f0-9]{24}$/.test(receipt.receipt_id) && isSha256(receipt.receipt_sha256) &&
    isTimestamp(receipt.created_at) && receipt.operation === PAYPAL_PAYOUT_ITEMS_LIST_OPERATION && receipt.provider_operation === PAYPAL_PAYOUT_ITEMS_LIST_PROVIDER_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_PAYOUT_ITEMS_LIST_SCOPE && receipt.batch_id === PAYPAL_PAYOUT_ITEMS_LIST_BATCH_ID &&
    isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) && receipt.item_count === value.items.length &&
    receipt.maximum_items === PAYPAL_PAYOUT_ITEMS_LIST_MAX_ITEMS && receipt.provider_attempts === 1 && receipt.provider === "deterministic_synthetic_fake" &&
    receipt.synthetic_only === true && receipt.read_only === true && receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalPayoutItemsList(
  input: { batchID: string; confirmReadOnlyList: boolean; acknowledgePayoutScope: boolean },
  options: ReadOptions = {},
): Promise<SyntheticPayPalPayoutItemsListResponse> {
  const body = buildSyntheticPayPalPayoutItemsListRequest(input);
  const response = await (options.fetcher ?? fetch)(PAYPAL_PAYOUT_ITEMS_LIST_ROUTE, {
    method: "POST", credentials: "same-origin", cache: "no-store", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The payout-items response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  if (!isSyntheticPayPalPayoutItemsListResponse(payload)) throw new Error("The response did not match the exact synthetic payout-items contract; current state is UNKNOWN.");
  return payload;
}

export function createPayPalPayoutItemsListSequence(): Sequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalPayoutItemsList(
  sequence: Sequence,
  input: { batchID: string; confirmReadOnlyList: boolean; acknowledgePayoutScope: boolean },
  options: ReadOptions = {},
): Promise<{ kind: "ready"; value: SyntheticPayPalPayoutItemsListResponse } | { kind: "unknown"; message: string } | null> {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalPayoutItemsList(input, options);
    return sequence.isCurrent(token) ? { kind: "ready", value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return { kind: "unknown", message: cause instanceof Error ? cause.message : "The payout-items read failed; current state is UNKNOWN." };
  }
}

export function PayPalPayoutItemsListSummary({ result }: { result: SyntheticPayPalPayoutItemsListResponse }) {
  return (
    <article className="bhg-paypal-payout-items-list__summary" aria-label="Synthetic payout items">
      <header><strong>Items in exact synthetic batch</strong><span>{result.items.length} / {result.receipt.maximum_items}</span></header>
      <div className="bhg-paypal-payout-items-list__table-wrap">
        <table>
          <thead><tr><th>Opaque item</th><th>Status</th><th>Amount</th><th>Fee</th><th>Recipient class</th></tr></thead>
          <tbody>{result.items.map((item) => <tr key={item.reference}>
            <td><code>{item.reference}</code></td><td>{item.status}</td>
            <td>{item.amount.currency} {item.amount.value}</td><td>{item.fee.currency} {item.fee.value}</td>
            <td>{item.recipient_type}{item.recipient_wallet ? ` / ${item.recipient_wallet}` : ""}</td>
          </tr>)}</tbody>
        </table>
      </div>
      <p>Recipient identity, provider item IDs, transaction/activity IDs, sender metadata, notes, errors, conversion details, and action links are omitted.</p>
      <details>
        <summary>Redacted local read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>Scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Provider permission</dt><dd>{result.permission.provider_permission_state}</dd></div>
          <div><dt>Provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
          <div><dt>Provider writes attempted</dt><dd>{result.receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
        </dl>
      </details>
    </article>
  );
}

export default function PayPalPayoutItemsListReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalPayoutItemsListResponse | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const sequence = useRef(createPayPalPayoutItemsListSequence());
  const readInFlight = useRef(false);
  const consentGeneration = useRef(0);
  const consentToken = consentGeneration.current;

  useEffect(() => () => {
    sequence.current.dispose();
    readInFlight.current = false;
    consentGeneration.current += 1;
  }, []);

  function changeConsent(action: () => void) {
    if (readInFlight.current) return;
    sequence.current.invalidate();
    consentGeneration.current += 1;
    setResult(null);
    setError("");
    setBusy(false);
    action();
  }

  async function read() {
    if (readInFlight.current || consentToken !== consentGeneration.current || !confirmed || !scopeAcknowledged) return;
    readInFlight.current = true;
    consentGeneration.current += 1;
    setConfirmed(false);
    setScopeAcknowledged(false);
    setBusy(true);
    setResult(null);
    setError("");
    const outcome = await loadLatestPayPalPayoutItemsList(sequence.current, {
      batchID: PAYPAL_PAYOUT_ITEMS_LIST_BATCH_ID, confirmReadOnlyList: confirmed, acknowledgePayoutScope: scopeAcknowledged,
    });
    readInFlight.current = false;
    if (!outcome) return;
    setBusy(false);
    if (outcome.kind === "ready") setResult(outcome.value);
    else setError(outcome.message);
  }

  return (
    <section className="bhg-paypal-payout-items-list" aria-labelledby="bhg-paypal-payout-items-list-title">
      <header className="bhg-paypal-payout-items-list__header">
        <div><p className="bhg-paypal-payout-items-list__eyebrow">F21 PAYPAL PORTFOLIO / PAYOUTS</p><h2 id="bhg-paypal-payout-items-list-title">Review payout items</h2></div>
        <span className="bhg-paypal-payout-items-list__badge">Synthetic / read only</span>
      </header>
      <p className="bhg-paypal-payout-items-list__disclosure">This local example lists deterministic synthetic items only. It does not read credentials, contact PayPal, retain merchant payout data, or change provider state.</p>
      <div className="bhg-paypal-payout-items-list__scope">
        <h3>Documented read contract</h3>
        <p><code>{PAYPAL_PAYOUT_ITEMS_LIST_OPERATION}</code> / <code>{PAYPAL_PAYOUT_ITEMS_LIST_PROVIDER_OPERATION}</code></p>
        <p>PayPal documents OAuth scope <code>{PAYPAL_PAYOUT_ITEMS_LIST_SCOPE}</code> as &quot;{PAYPAL_PAYOUT_ITEMS_LIST_SCOPE_DESCRIPTION}.&quot; The same scope permits payout batch creation and cancellation of an unclaimed payout item. This panel only reads a local fixture; scope acknowledgment does not establish connected-account permission. Provider permission remains unqualified.</p>
        <p>At most {PAYPAL_PAYOUT_ITEMS_LIST_MAX_ITEMS} opaque rows are shown. Recipient identity, provider IDs, transaction details, notes, errors, conversion data, and action links are omitted.</p>
      </div>
      <p className="bhg-paypal-payout-items-list__id">Exact synthetic batch ID: <code>{PAYPAL_PAYOUT_ITEMS_LIST_BATCH_ID}</code></p>
      <div className="bhg-paypal-payout-items-list__form">
        <label><input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => changeConsent(() => setConfirmed(event.currentTarget.checked))} />I confirm listing items for this exact local synthetic payout batch.</label>
        <label><input type="checkbox" checked={scopeAcknowledged} disabled={busy} onChange={(event) => changeConsent(() => setScopeAcknowledged(event.currentTarget.checked))} />I acknowledge this payout scope also permits payout creation and unclaimed-item cancellation.</label>
        <button type="button" disabled={!confirmed || !scopeAcknowledged || busy} onClick={() => void read()}>{busy ? "Reading..." : "Read payout items"}</button>
      </div>
      {error && <p role="alert" className="bhg-paypal-payout-items-list__error">{error}</p>}
      {result && <PayPalPayoutItemsListSummary result={result} />}
    </section>
  );
}

function isPayoutItemRow(value: unknown): value is SyntheticPayPalPayoutItemsListRow {
  if (!isObject(value)) return false;
  const allowed = ["reference", "status", "amount", "fee", "recipient_type", "recipient_wallet", "time_processed"];
  if (Object.keys(value).some((key) => !allowed.includes(key)) || typeof value.reference !== "string" || !/^ppitem_[a-f0-9]{16}$/.test(value.reference)) return false;
  const statuses = ["SUCCESS", "FAILED", "PENDING", "UNCLAIMED", "RETURNED", "ONHOLD", "BLOCKED", "REFUNDED", "REVERSED"];
  if (typeof value.status !== "string" || !statuses.includes(value.status) || !isMoney(value.amount) || !isMoney(value.fee)) return false;
  if (value.recipient_type !== "EMAIL" && value.recipient_type !== "PHONE" && value.recipient_type !== "PAYPAL_ID") return false;
  if (value.recipient_wallet !== undefined && value.recipient_wallet !== "PAYPAL" && value.recipient_wallet !== "VENMO") return false;
  return value.time_processed === undefined || isTimestamp(value.time_processed);
}

function isMoney(value: unknown): value is { currency: string; value: string } {
  return isObject(value) && hasExactKeys(value, ["currency", "value"]) && typeof value.currency === "string" && /^[A-Z]{3}$/.test(value.currency) &&
    typeof value.value === "string" && /^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$/.test(value.value);
}

function isObject(value: unknown): value is Record<string, any> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function hasExactKeys(value: object, expected: string[]): boolean {
  const keys = Object.keys(value).sort();
  const wanted = [...expected].sort();
  return keys.length === wanted.length && keys.every((key, index) => key === wanted[index]);
}

function isSha256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

function isTimestamp(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) && Number.isFinite(Date.parse(value));
}
