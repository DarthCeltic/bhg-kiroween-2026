import { useState } from "react";
import "./paypal-authorization-read.css";

export const PAYPAL_AUTHORIZATION_SHOW_OPERATION = "paypal.payments.authorizations.show.read";
export const PAYPAL_AUTHORIZATION_SHOW_PROVIDER_OPERATION = "GET /v2/payments/authorizations/{authorization_id}";
export const PAYPAL_AUTHORIZATION_SHOW_SCOPE = "https://uri.paypal.com/services/payments/payment/authcapture";
export const PAYPAL_AUTHORIZATION_SHOW_SCOPE_DESCRIPTION = "Permission to do non-real time payments like capture on authorization";
export const PAYPAL_AUTHORIZATION_SHOW_ID = "SYNTHETIC-AUTHORIZATION-001";
export const PAYPAL_AUTHORIZATION_SHOW_ROUTE = "/api/v1/execution/paypal/payments/authorizations/show";

export type SyntheticPayPalAuthorizationReadResult = {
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
  authorization: {
    authorization_id: string;
    status: "CREATED" | "CAPTURED" | "DENIED" | "EXPIRED" | "PARTIALLY_CAPTURED" | "VOIDED";
    amount: { currency_code: "USD"; value: string };
    expiration_time: string;
    create_time: string;
    update_time: string;
  };
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    query_sha256: string;
    result_sha256: string;
    maximum_results: 1;
    provider_attempts: 1;
    provider: "deterministic_synthetic_fake";
    synthetic_only: true;
    read_only: true;
    external_provider_contacted: false;
    provider_writes_attempted: false;
  };
};

type FetchOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalAuthorizationShowRequest(input: {
  confirmReadOnlyShow: boolean;
  acknowledgeAuthCaptureScope: boolean;
}) {
  if (!input.confirmReadOnlyShow) throw new Error("Confirm this exact synthetic authorization detail before continuing.");
  if (!input.acknowledgeAuthCaptureScope) throw new Error("Acknowledge that the authcapture scope can also capture, reauthorize, and void payments before continuing.");
  return {
    authorization_id: PAYPAL_AUTHORIZATION_SHOW_ID,
    confirm_read_only_show: true,
  } as const;
}

export async function requestSyntheticPayPalAuthorizationShow(
  input: { confirmReadOnlyShow: boolean; acknowledgeAuthCaptureScope: boolean },
  options: FetchOptions = {},
): Promise<SyntheticPayPalAuthorizationReadResult> {
  const body = buildSyntheticPayPalAuthorizationShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  let response: Response;
  try {
    response = await fetcher(PAYPAL_AUTHORIZATION_SHOW_ROUTE, {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local authorization-detail service could not be reached; current state is UNKNOWN.");
  }

  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The authorization-detail response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  if (!isSyntheticPayPalAuthorizationReadResult(payload)) {
    throw new Error("The response did not match the exact synthetic authorization-detail contract; current state is UNKNOWN.");
  }
  return payload;
}

export function isSyntheticPayPalAuthorizationReadResult(value: unknown): value is SyntheticPayPalAuthorizationReadResult {
  if (!isRecord(value) || !hasExactKeys(value, ["synthetic_only", "permission", "authorization", "receipt"]) || value.synthetic_only !== true) return false;

  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, [
    "operation", "provider_operation", "exact_oauth_scope", "scope_description", "access", "owner_confirmed",
    "local_execution", "provider_permission_state",
  ])) return false;
  if (permission.operation !== PAYPAL_AUTHORIZATION_SHOW_OPERATION ||
    permission.provider_operation !== PAYPAL_AUTHORIZATION_SHOW_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_AUTHORIZATION_SHOW_SCOPE ||
    permission.scope_description !== PAYPAL_AUTHORIZATION_SHOW_SCOPE_DESCRIPTION || permission.access !== "read_only" ||
    permission.owner_confirmed !== true || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;

  const authorization = value.authorization;
  if (!isRecord(authorization) || !hasExactKeys(authorization, [
    "authorization_id", "status", "amount", "expiration_time", "create_time", "update_time",
  ]) || authorization.authorization_id !== PAYPAL_AUTHORIZATION_SHOW_ID ||
    !["CREATED", "CAPTURED", "DENIED", "EXPIRED", "PARTIALLY_CAPTURED", "VOIDED"].includes(String(authorization.status)) ||
    !isRecord(authorization.amount) || !hasExactKeys(authorization.amount, ["currency_code", "value"]) ||
    authorization.amount.currency_code !== "USD" || authorization.amount.value !== "82.50" ||
    !isTimestamp(authorization.expiration_time) || !isTimestamp(authorization.create_time) || !isTimestamp(authorization.update_time) ||
    Date.parse(authorization.expiration_time) < Date.parse(authorization.create_time) ||
    Date.parse(authorization.update_time) < Date.parse(authorization.create_time)) return false;

  const receipt = value.receipt;
  if (!isRecord(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope",
    "query_sha256", "result_sha256", "maximum_results", "provider_attempts", "provider", "synthetic_only",
    "read_only", "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^par_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSha256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_AUTHORIZATION_SHOW_OPERATION &&
    receipt.provider_operation === PAYPAL_AUTHORIZATION_SHOW_PROVIDER_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_AUTHORIZATION_SHOW_SCOPE &&
    isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) &&
    receipt.maximum_results === 1 && receipt.provider_attempts === 1 &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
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

export function PayPalAuthorizationReadSummary({ result }: { result: SyntheticPayPalAuthorizationReadResult }) {
  const authorization = result.authorization;
  return (
    <div className="bhg-paypal-authorization-read__result" aria-label="Synthetic authorized payment summary">
      <div className="bhg-paypal-authorization-read__result-head"><strong>{authorization.authorization_id}</strong><span>{authorization.status}</span></div>
      <dl>
        <div><dt>Authorized amount</dt><dd>{authorization.amount.value} {authorization.amount.currency_code}</dd></div>
        <div><dt>Created</dt><dd>{authorization.create_time}</dd></div>
        <div><dt>Updated</dt><dd>{authorization.update_time}</dd></div>
        <div><dt>Authorization expires</dt><dd>{authorization.expiration_time}</dd></div>
      </dl>
      <p className="bhg-paypal-authorization-read__receipt">Local receipt {result.receipt.receipt_id} · {result.receipt.receipt_sha256.slice(0, 16)}</p>
      <p className="bhg-paypal-authorization-read__boundary">Provider permission: <strong>not qualified</strong>. This is not a real authorization or approval to capture, reauthorize, or void it.</p>
    </div>
  );
}

export default function PayPalAuthorizationReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalAuthorizationReadResult | null>(null);
  const [error, setError] = useState("");

  async function showAuthorization() {
    setLoading(true);
    setResult(null);
    setError("");
    try {
      const loaded = await requestSyntheticPayPalAuthorizationShow({
        confirmReadOnlyShow: confirmed,
        acknowledgeAuthCaptureScope: scopeAcknowledged,
      });
      setResult(loaded);
      setConfirmed(false);
      setScopeAcknowledged(false);
    } catch (caught) {
      setConfirmed(false);
      setScopeAcknowledged(false);
      setError(caught instanceof Error ? caught.message : "The authorization detail read failed; current state is UNKNOWN.");
    } finally {
      setLoading(false);
    }
  }

  const canSubmit = confirmed && scopeAcknowledged && !loading;
  return (
    <section className="bhg-paypal-authorization-read" aria-labelledby="bhg-paypal-authorization-read-title">
      <header className="bhg-paypal-authorization-read__header">
        <div><p className="bhg-paypal-authorization-read__eyebrow">F21 PAYPAL PORTFOLIO / READ ONLY</p><h2 id="bhg-paypal-authorization-read-title">Inspect an authorized payment</h2></div>
        <span className="bhg-paypal-authorization-read__badge">Synthetic rehearsal</span>
      </header>
      <p className="bhg-paypal-authorization-read__disclosure">This fixed local read shows only a redacted synthetic authorization. It does not load credentials, contact PayPal, change provider state, or qualify merchant permission.</p>
      <div className="bhg-paypal-authorization-read__scope">
        <strong>Provider endpoint:</strong> {PAYPAL_AUTHORIZATION_SHOW_PROVIDER_OPERATION}<br />
        <strong>Exact OAuth scope:</strong> <code>{PAYPAL_AUTHORIZATION_SHOW_SCOPE}</code><br />
        <strong>Scope warning:</strong> PayPal also uses this scope to capture, reauthorize, and void authorizations. The local route below exposes none of those actions.
      </div>
      <div className="bhg-paypal-authorization-read__query"><span>Selected authorization</span><strong>{PAYPAL_AUTHORIZATION_SHOW_ID}</strong></div>
      <label className="bhg-paypal-authorization-read__confirm"><input type="checkbox" checked={confirmed} disabled={loading} onChange={(event) => setConfirmed(event.target.checked)} /> I confirm this exact synthetic authorization detail.</label>
      <label className="bhg-paypal-authorization-read__confirm"><input type="checkbox" checked={scopeAcknowledged} disabled={loading} onChange={(event) => setScopeAcknowledged(event.target.checked)} /> I understand the scope also permits capture, reauthorization, and void operations.</label>
      <p className="bhg-paypal-authorization-read__omissions"><strong>Omitted by design:</strong> payee email, merchant/account identifiers, invoice/order IDs, action links, and credentials.</p>
      <div className="bhg-paypal-authorization-read__actions"><button type="button" disabled={!canSubmit} onClick={() => void showAuthorization()}>{loading ? "Reading local fixture…" : "Show synthetic authorization"}</button><span>Provider permission: <strong>not qualified</strong></span></div>
      {error && <p role="alert" className="bhg-paypal-authorization-read__error">{error}</p>}
      {result && <PayPalAuthorizationReadSummary result={result} />}
    </section>
  );
}
