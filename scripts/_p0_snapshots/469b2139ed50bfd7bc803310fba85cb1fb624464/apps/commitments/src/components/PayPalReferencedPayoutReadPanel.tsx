import { useEffect, useRef, useState } from "react";
import "./paypal-referenced-payout-read.css";

export const PAYPAL_REFERENCED_PAYOUT_SHOW_OPERATION = "paypal.referenced_payouts.item.show.read";
export const PAYPAL_REFERENCED_PAYOUT_PROVIDER_OPERATION = "GET /v1/payments/referenced-payouts-items/{payouts_item_id}";
export const PAYPAL_REFERENCED_PAYOUT_READ_SCOPE = "https://uri.paypal.com/services/payments/referenced-payouts-items/read";
export const PAYPAL_REFERENCED_PAYOUT_READ_ROUTE = "/api/v1/execution/paypal/referenced-payouts/item/show";
export const PAYPAL_REFERENCED_PAYOUT_ITEM_ID = "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001";

export type SyntheticPayPalReferencedPayoutItem = {
  payout_item_id: string;
  status: "PENDING" | "PROCESSING" | "COMPLETED" | "FAILED";
  reference_type: "TRANSACTION_ID";
  reference_fingerprint: string;
  amount: { currency: string; value: string };
  time_created?: string;
  time_last_updated?: string;
};

export type SyntheticPayPalReferencedPayoutShowResponse = {
  synthetic_only: true;
  permission: {
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    access: "read_only";
    owner_confirmed: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  item: SyntheticPayPalReferencedPayoutItem;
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

export function buildSyntheticPayPalReferencedPayoutReadRequest(input: {
  payoutItemID: string;
  confirmExactRead: boolean;
  acknowledgeReadScope: boolean;
}) {
  if (!input.confirmExactRead) throw new Error("Confirm this exact synthetic referenced-payout read before continuing.");
  if (input.payoutItemID !== PAYPAL_REFERENCED_PAYOUT_ITEM_ID) throw new Error("Select the exact fixed synthetic referenced-payout ID.");
  if (!input.acknowledgeReadScope) throw new Error("Acknowledge the referenced-payout read scope before continuing.");
  return {
    payout_item_id: PAYPAL_REFERENCED_PAYOUT_ITEM_ID,
    confirm_exact_read: true,
    acknowledge_read_scope: true,
  };
}

export function isSyntheticPayPalReferencedPayoutShowResponse(value: unknown): value is SyntheticPayPalReferencedPayoutShowResponse {
  if (!isObject(value) || !hasExactKeys(value, ["synthetic_only", "permission", "item", "receipt"]) || value.synthetic_only !== true) return false;
  const permission = value.permission;
  if (!isObject(permission) || !hasExactKeys(permission, [
    "operation", "provider_operation", "exact_oauth_scope", "access", "owner_confirmed", "local_execution", "provider_permission_state",
  ]) || permission.operation !== PAYPAL_REFERENCED_PAYOUT_SHOW_OPERATION ||
    permission.provider_operation !== PAYPAL_REFERENCED_PAYOUT_PROVIDER_OPERATION || permission.exact_oauth_scope !== PAYPAL_REFERENCED_PAYOUT_READ_SCOPE ||
    permission.access !== "read_only" || permission.owner_confirmed !== true || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;
  if (!isReferencedPayoutItem(value.item)) return false;
  const receipt = value.receipt;
  if (!isObject(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope", "payout_item_id",
    "query_sha256", "result_sha256", "provider", "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^pprp_[a-f0-9]{24}$/.test(receipt.receipt_id) && isSha256(receipt.receipt_sha256) &&
    isTimestamp(receipt.created_at) && receipt.operation === PAYPAL_REFERENCED_PAYOUT_SHOW_OPERATION &&
    receipt.provider_operation === PAYPAL_REFERENCED_PAYOUT_PROVIDER_OPERATION && receipt.exact_oauth_scope === PAYPAL_REFERENCED_PAYOUT_READ_SCOPE &&
    receipt.payout_item_id === PAYPAL_REFERENCED_PAYOUT_ITEM_ID && isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalReferencedPayoutShow(
  input: { payoutItemID: string; confirmExactRead: boolean; acknowledgeReadScope: boolean },
  options: FetchOptions = {},
): Promise<SyntheticPayPalReferencedPayoutShowResponse> {
  const body = buildSyntheticPayPalReferencedPayoutReadRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher(PAYPAL_REFERENCED_PAYOUT_READ_ROUTE, {
    method: "POST", credentials: "same-origin", cache: "no-store",
    headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The referenced-payout response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  if (!isSyntheticPayPalReferencedPayoutShowResponse(payload)) {
    throw new Error("The response did not match the exact synthetic referenced-payout contract; current state is UNKNOWN.");
  }
  return payload;
}

export function createPayPalReferencedPayoutReadSequence(): ReadSequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalReferencedPayoutRead(
  sequence: ReadSequence,
  input: { payoutItemID: string; confirmExactRead: boolean; acknowledgeReadScope: boolean },
  options: FetchOptions = {},
): Promise<{ kind: "ready"; value: SyntheticPayPalReferencedPayoutShowResponse } | { kind: "unknown"; message: string } | null> {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalReferencedPayoutShow(input, options);
    return sequence.isCurrent(token) ? { kind: "ready", value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return { kind: "unknown", message: cause instanceof Error ? cause.message : "The referenced-payout read failed; current state is UNKNOWN." };
  }
}

function isReferencedPayoutItem(value: unknown): value is SyntheticPayPalReferencedPayoutItem {
  if (!isObject(value)) return false;
  const allowed = ["payout_item_id", "status", "reference_type", "reference_fingerprint", "amount", "time_created", "time_last_updated"];
  if (Object.keys(value).some((key) => !allowed.includes(key)) || value.payout_item_id !== PAYPAL_REFERENCED_PAYOUT_ITEM_ID) return false;
  if (value.status !== "PENDING" && value.status !== "PROCESSING" && value.status !== "COMPLETED" && value.status !== "FAILED") return false;
  if (value.reference_type !== "TRANSACTION_ID" || typeof value.reference_fingerprint !== "string" || !/^[a-f0-9]{16}$/.test(value.reference_fingerprint)) return false;
  if (!isMoney(value.amount)) return false;
  return (value.time_created === undefined || isTimestamp(value.time_created)) &&
    (value.time_last_updated === undefined || isTimestamp(value.time_last_updated)) &&
    (value.time_created === undefined || value.time_last_updated === undefined || Date.parse(value.time_last_updated) >= Date.parse(value.time_created));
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

export function PayPalReferencedPayoutSummary({ result }: { result: SyntheticPayPalReferencedPayoutShowResponse }) {
  return (
    <article className="bhg-paypal-referenced-payout__summary" aria-label="Synthetic referenced payout detail">
      <header><strong>Exact synthetic referenced payout</strong><span>{result.item.status}</span></header>
      <dl>
        <div><dt>Item fixture</dt><dd><code>{result.item.payout_item_id}</code></dd></div>
        <div><dt>Reference type</dt><dd>{result.item.reference_type}</dd></div>
        <div><dt>Reference fingerprint</dt><dd><code>{result.item.reference_fingerprint}</code></dd></div>
        <div><dt>Amount</dt><dd>{result.item.amount.currency} {result.item.amount.value}</dd></div>
        {result.item.time_created && <div><dt>Created</dt><dd>{result.item.time_created}</dd></div>}
        {result.item.time_last_updated && <div><dt>Last updated</dt><dd>{result.item.time_last_updated}</dd></div>}
      </dl>
      <p>Source transaction ID, payee identity and destination, notes, error details, and action links are omitted.</p>
      <details>
        <summary>Redacted local read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>Provider permission</dt><dd>{result.permission.provider_permission_state}</dd></div>
          <div><dt>Provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
          <div><dt>Provider writes attempted</dt><dd>{result.receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
        </dl>
      </details>
    </article>
  );
}

export default function PayPalReferencedPayoutReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalReferencedPayoutShowResponse | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const sequence = useRef(createPayPalReferencedPayoutReadSequence());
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
    if (requestInFlight.current) return;
    requestInFlight.current = true;
    const requestToken = ++requestGeneration.current;
    const input = {
      payoutItemID: PAYPAL_REFERENCED_PAYOUT_ITEM_ID,
      confirmExactRead: confirmed,
      acknowledgeReadScope: scopeAcknowledged,
    };
    setBusy(true);
    setResult(null);
    setError("");
    setConfirmed(false);
    setScopeAcknowledged(false);
    const outcome = await loadLatestPayPalReferencedPayoutRead(sequence.current, input);
    if (requestToken !== requestGeneration.current) return;
    requestInFlight.current = false;
    if (!outcome) return;
    setBusy(false);
    if (outcome.kind === "ready") setResult(outcome.value);
    else setError(outcome.message);
  }

  return (
    <section className="bhg-paypal-referenced-payout" aria-labelledby="bhg-paypal-referenced-payout-title">
      <header className="bhg-paypal-referenced-payout__header">
        <div><p className="bhg-paypal-referenced-payout__eyebrow">F21 PAYPAL PORTFOLIO / REFERENCED PAYOUTS</p><h2 id="bhg-paypal-referenced-payout-title">Review one referenced payout</h2></div>
        <span className="bhg-paypal-referenced-payout__badge">Synthetic / read only</span>
      </header>
      <p className="bhg-paypal-referenced-payout__disclosure">This local example reads one deterministic synthetic fixture. It does not read credentials, contact PayPal, retain merchant payout data, release held funds, or change provider state.</p>
      <div className="bhg-paypal-referenced-payout__scope">
        <h3>Synthetic read contract</h3>
        <p><code>{PAYPAL_REFERENCED_PAYOUT_SHOW_OPERATION}</code> / <code>{PAYPAL_REFERENCED_PAYOUT_PROVIDER_OPERATION}</code></p>
        <p>Per-read scope acknowledgment: <code>{PAYPAL_REFERENCED_PAYOUT_READ_SCOPE}</code>. This scope label appears in PayPal&apos;s public API workspace. The older Referenced Payouts API reference currently redirects, so live endpoint availability and endpoint-to-scope mapping remain unverified. Separate referenced-payout write scopes can create or release payouts; this panel invokes no write operation. This local confirmation does not prove connected-account permission, which remains unqualified.</p>
        <p>The result omits source transaction IDs, payee identity/destination, notes, errors, and provider action links.</p>
      </div>
      <p className="bhg-paypal-referenced-payout__id">Exact synthetic item ID: <code>{PAYPAL_REFERENCED_PAYOUT_ITEM_ID}</code></p>
      <div className="bhg-paypal-referenced-payout__form">
        <label className="bhg-paypal-referenced-payout__confirm"><input type="checkbox" checked={confirmed} onChange={(event) => changeConsent(() => setConfirmed(event.currentTarget.checked))} />I confirm reading this exact synthetic referenced payout once.</label>
        <label className="bhg-paypal-referenced-payout__confirm"><input type="checkbox" checked={scopeAcknowledged} onChange={(event) => changeConsent(() => setScopeAcknowledged(event.currentTarget.checked))} />I acknowledge the referenced-payout read scope for this read.</label>
        <button type="button" disabled={!confirmed || !scopeAcknowledged || busy} onClick={() => void read()}>{busy ? "Reading..." : "Read exact referenced payout"}</button>
      </div>
      {error && <p role="alert" className="bhg-paypal-referenced-payout__error">{error}</p>}
      {result && <PayPalReferencedPayoutSummary result={result} />}
    </section>
  );
}
