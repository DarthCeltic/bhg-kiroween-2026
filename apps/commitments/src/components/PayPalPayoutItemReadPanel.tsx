import { useEffect, useRef, useState } from "react";
import "./paypal-payout-item-read.css";

export const PAYPAL_PAYOUT_ITEM_SHOW_OPERATION = "paypal.payouts.item.show.read";
export const PAYPAL_PAYOUT_ITEM_SHOW_PROVIDER_OPERATION = "GET /v1/payments/payouts-item/{payout_item_id}";
export const PAYPAL_PAYOUT_ITEM_READ_SCOPE = "https://uri.paypal.com/payments/payouts";
export const PAYPAL_PAYOUT_ITEM_READ_SCOPE_DESCRIPTION = "Payout to a list of recipients";
export const PAYPAL_PAYOUT_ITEM_READ_ROUTE = "/api/v1/execution/paypal/payouts/item/show";
export const PAYPAL_PAYOUT_ITEM_READ_ID = "SYNTHETIC-PAYOUT-ITEM-001";

export type SyntheticPayPalPayoutItemDetail = {
  payout_item_id: string;
  transaction_status: "SUCCESS" | "FAILED" | "PENDING" | "UNCLAIMED" | "RETURNED" | "ONHOLD" | "BLOCKED" | "REFUNDED" | "REVERSED";
  amount: { currency: string; value: string };
  payout_item_fee: { currency: string; value: string };
  recipient_type: "EMAIL" | "PHONE" | "PAYPAL_ID";
  recipient_wallet?: "PAYPAL" | "VENMO";
  time_processed?: string;
};

export type SyntheticPayPalPayoutItemShowResponse = {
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
  item: SyntheticPayPalPayoutItemDetail;
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    payout_item_id: string;
    query_sha256: string;
    result_sha256: string;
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

export function buildSyntheticPayPalPayoutItemReadRequest(input: {
  payoutItemID: string;
  confirmReadOnlyShow: boolean;
  acknowledgePayoutScope: boolean;
}) {
  if (!input.confirmReadOnlyShow) throw new Error("Confirm this exact synthetic payout-item read before continuing.");
  if (input.payoutItemID !== PAYPAL_PAYOUT_ITEM_READ_ID) throw new Error("Select the exact fixed synthetic payout-item ID.");
  if (!input.acknowledgePayoutScope) throw new Error("Acknowledge the payout scope and its write-capable permissions before continuing.");
  return {
    payout_item_id: PAYPAL_PAYOUT_ITEM_READ_ID,
    confirm_read_only_show: true,
    acknowledge_payout_scope: true,
  };
}

export function isSyntheticPayPalPayoutItemShowResponse(value: unknown): value is SyntheticPayPalPayoutItemShowResponse {
  if (!isObject(value) || !hasExactKeys(value, ["synthetic_only", "permission", "item", "receipt"]) || value.synthetic_only !== true) return false;
  const permission = value.permission;
  if (!isObject(permission) || !hasExactKeys(permission, [
    "operation", "provider_operation", "exact_oauth_scope", "scope_description", "access", "owner_confirmed", "local_execution", "provider_permission_state",
  ])) return false;
  if (permission.operation !== PAYPAL_PAYOUT_ITEM_SHOW_OPERATION || permission.provider_operation !== PAYPAL_PAYOUT_ITEM_SHOW_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_PAYOUT_ITEM_READ_SCOPE || permission.scope_description !== PAYPAL_PAYOUT_ITEM_READ_SCOPE_DESCRIPTION ||
    permission.access !== "read_only" || permission.owner_confirmed !== true || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;
  if (!isPayoutItem(value.item)) return false;
  const receipt = value.receipt;
  if (!isObject(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope", "payout_item_id",
    "query_sha256", "result_sha256", "provider", "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^ppir_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSha256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_PAYOUT_ITEM_SHOW_OPERATION && receipt.provider_operation === PAYPAL_PAYOUT_ITEM_SHOW_PROVIDER_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_PAYOUT_ITEM_READ_SCOPE && receipt.payout_item_id === PAYPAL_PAYOUT_ITEM_READ_ID &&
    isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) && receipt.provider === "deterministic_synthetic_fake" &&
    receipt.synthetic_only === true && receipt.read_only === true && receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalPayoutItemShow(
  input: { payoutItemID: string; confirmReadOnlyShow: boolean; acknowledgePayoutScope: boolean },
  options: FetchOptions = {},
): Promise<SyntheticPayPalPayoutItemShowResponse> {
  const body = buildSyntheticPayPalPayoutItemReadRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher(PAYPAL_PAYOUT_ITEM_READ_ROUTE, {
    method: "POST", credentials: "same-origin", cache: "no-store",
    headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The payout-item response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  if (!isSyntheticPayPalPayoutItemShowResponse(payload)) throw new Error("The response did not match the exact synthetic payout-item contract; current state is UNKNOWN.");
  return payload;
}

export function createPayPalPayoutItemReadSequence(): ReadSequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalPayoutItemRead(
  sequence: ReadSequence,
  input: { payoutItemID: string; confirmReadOnlyShow: boolean; acknowledgePayoutScope: boolean },
  options: FetchOptions = {},
): Promise<{ kind: "ready"; value: SyntheticPayPalPayoutItemShowResponse } | { kind: "unknown"; message: string } | null> {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalPayoutItemShow(input, options);
    return sequence.isCurrent(token) ? { kind: "ready", value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return { kind: "unknown", message: cause instanceof Error ? cause.message : "The payout-item read failed; current state is UNKNOWN." };
  }
}

function isPayoutItem(value: unknown): value is SyntheticPayPalPayoutItemDetail {
  if (!isObject(value)) return false;
  const allowed = ["payout_item_id", "transaction_status", "amount", "payout_item_fee", "recipient_type", "recipient_wallet", "time_processed"];
  if (Object.keys(value).some((key) => !allowed.includes(key)) || value.payout_item_id !== PAYPAL_PAYOUT_ITEM_READ_ID) return false;
  const statuses = ["SUCCESS", "FAILED", "PENDING", "UNCLAIMED", "RETURNED", "ONHOLD", "BLOCKED", "REFUNDED", "REVERSED"];
  if (typeof value.transaction_status !== "string" || !statuses.includes(value.transaction_status)) return false;
  if (!isMoney(value.amount) || !isMoney(value.payout_item_fee)) return false;
  if (value.recipient_type !== "EMAIL" && value.recipient_type !== "PHONE" && value.recipient_type !== "PAYPAL_ID") return false;
  if (value.recipient_wallet !== undefined && value.recipient_wallet !== "PAYPAL" && value.recipient_wallet !== "VENMO") return false;
  return value.time_processed === undefined || isTimestamp(value.time_processed);
}

function isMoney(value: unknown): value is { currency: string; value: string } {
  if (!isObject(value) || !hasExactKeys(value, ["currency", "value"])) return false;
  return typeof value.currency === "string" && /^[A-Z]{3}$/.test(value.currency) && typeof value.value === "string" && /^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$/.test(value.value);
}

function isObject(value: unknown): value is Record<string, any> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function hasExactKeys(value: object, expected: string[]): boolean {
  const keys = Object.keys(value).sort();
  const expectedKeys = [...expected].sort();
  return keys.length === expectedKeys.length && keys.every((key, index) => key === expectedKeys[index]);
}

function isSha256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

function isTimestamp(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) && Number.isFinite(Date.parse(value));
}

export function PayPalPayoutItemSummary({ result }: { result: SyntheticPayPalPayoutItemShowResponse }) {
  return (
    <article className="bhg-paypal-payout-item__summary" aria-label="Synthetic payout item detail">
      <header><strong>Exact synthetic payout item</strong><span>{result.item.transaction_status}</span></header>
      <dl>
        <div><dt>Item fixture</dt><dd><code>{result.item.payout_item_id}</code></dd></div>
        <div><dt>Amount</dt><dd>{result.item.amount.currency} {result.item.amount.value}</dd></div>
        <div><dt>Fee</dt><dd>{result.item.payout_item_fee.currency} {result.item.payout_item_fee.value}</dd></div>
        <div><dt>Recipient classification</dt><dd>{result.item.recipient_type}{result.item.recipient_wallet ? ` / ${result.item.recipient_wallet}` : ""}</dd></div>
        {result.item.time_processed && <div><dt>Processed</dt><dd>{result.item.time_processed}</dd></div>}
      </dl>
      <p>Recipient address/name, transaction and activity identifiers, sender metadata, notes, errors, conversion data, and action links are omitted.</p>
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

export default function PayPalPayoutItemReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalPayoutItemShowResponse | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const sequence = useRef(createPayPalPayoutItemReadSequence());
  const requestGeneration = useRef(0);
  const requestInFlight = useRef(false);

  useEffect(() => () => {
    sequence.current.dispose();
    requestGeneration.current += 1;
    requestInFlight.current = false;
  }, []);

  function changeConsent(action: () => void) {
    sequence.current.invalidate();
    requestGeneration.current += 1;
    requestInFlight.current = false;
    setResult(null);
    setError("");
    setBusy(false);
    action();
  }

  async function read() {
    if (requestInFlight.current || !confirmed || !scopeAcknowledged) return;
    requestInFlight.current = true;
    const requestToken = ++requestGeneration.current;
    setBusy(true);
    setResult(null);
    setError("");
    setConfirmed(false);
    setScopeAcknowledged(false);
    const outcome = await loadLatestPayPalPayoutItemRead(sequence.current, {
      payoutItemID: PAYPAL_PAYOUT_ITEM_READ_ID,
      confirmReadOnlyShow: confirmed,
      acknowledgePayoutScope: scopeAcknowledged,
    });
    if (requestToken !== requestGeneration.current) return;
    requestInFlight.current = false;
    if (!outcome) return;
    setBusy(false);
    if (outcome.kind === "ready") setResult(outcome.value);
    else setError(outcome.message);
  }

  return (
    <section className="bhg-paypal-payout-item" aria-labelledby="bhg-paypal-payout-item-title">
      <header className="bhg-paypal-payout-item__header">
        <div><p className="bhg-paypal-payout-item__eyebrow">F21 PAYPAL PORTFOLIO / PAYOUTS</p><h2 id="bhg-paypal-payout-item-title">Review one payout item</h2></div>
        <span className="bhg-paypal-payout-item__badge">Synthetic / read only</span>
      </header>
      <p className="bhg-paypal-payout-item__disclosure">This local example reads one deterministic synthetic fixture. It does not read credentials, contact PayPal, retain merchant payout data, or change provider state.</p>
      <div className="bhg-paypal-payout-item__scope">
        <h3>Documented read contract</h3>
        <p><code>{PAYPAL_PAYOUT_ITEM_SHOW_OPERATION}</code> / <code>{PAYPAL_PAYOUT_ITEM_SHOW_PROVIDER_OPERATION}</code></p>
        <p>PayPal documents OAuth scope <code>{PAYPAL_PAYOUT_ITEM_READ_SCOPE}</code> as &quot;{PAYPAL_PAYOUT_ITEM_READ_SCOPE_DESCRIPTION}.&quot; The same scope covers batch payout creation and cancellation of an unclaimed payout item. This panel only reads a local fixture; the scope acknowledgment does not establish connected-account permission. Provider permission remains unqualified.</p>
        <p>The result omits recipient identity, transaction/activity IDs, sender metadata, notes, errors, currency conversion, and action links.</p>
      </div>
      <p className="bhg-paypal-payout-item__id">Exact synthetic payout-item ID: <code>{PAYPAL_PAYOUT_ITEM_READ_ID}</code></p>
      <div className="bhg-paypal-payout-item__form">
        <label className="bhg-paypal-payout-item__confirm"><input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => changeConsent(() => setConfirmed(event.currentTarget.checked))} />I confirm reading this exact local synthetic payout item.</label>
        <label className="bhg-paypal-payout-item__confirm"><input type="checkbox" checked={scopeAcknowledged} disabled={busy} onChange={(event) => changeConsent(() => setScopeAcknowledged(event.currentTarget.checked))} />I acknowledge the payout scope also permits batch payouts and unclaimed-item cancellation.</label>
        <button type="button" disabled={!confirmed || !scopeAcknowledged || busy} onClick={() => void read()}>{busy ? "Reading..." : "Read exact payout item"}</button>
      </div>
      {error && <p role="alert" className="bhg-paypal-payout-item__error">{error}</p>}
      {result && <PayPalPayoutItemSummary result={result} />}
    </section>
  );
}
