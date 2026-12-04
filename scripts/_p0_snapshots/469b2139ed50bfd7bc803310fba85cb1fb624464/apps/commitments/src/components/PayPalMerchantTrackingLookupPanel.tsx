import { useEffect, useRef, useState } from "react";
import "./paypal-merchant-tracking-lookup.css";

export const PAYPAL_MERCHANT_TRACKING_LOOKUP_OPERATION = "paypal.partner_referrals.merchant_tracking.find";
export const PAYPAL_MERCHANT_TRACKING_LOOKUP_ENDPOINT =
  "GET /v1/customer/partners/{partner_id}/merchant-integrations?tracking_id={tracking_id}";
export const PAYPAL_MERCHANT_TRACKING_LOOKUP_SCOPE = "https://uri.paypal.com/services/customer/partner";
export const PAYPAL_MERCHANT_TRACKING_LOOKUP_SCOPE_NAME = "Manage seller resources";
export const PAYPAL_MERCHANT_TRACKING_LOOKUP_ROUTE =
  "/api/v1/execution/paypal/merchant-integrations/find-seller";
export const PAYPAL_MERCHANT_TRACKING_LOOKUP_DISCLOSURE =
  "Synthetic fixture only. The Partner Referrals v1 seller-tracking list is deprecated and partner-only. It can return merchant IDs, tracking IDs, and HATEOAS links; this result hides those values. No provider account was contacted and no live seller status or eligibility is established.";
export const PAYPAL_MERCHANT_TRACKING_PARTNER_ALIAS = "SYNTHETIC-PARTNER-001";
export const PAYPAL_MERCHANT_TRACKING_ALIAS = "SYNTHETIC-TRACKING-001";

export type SyntheticPayPalMerchantTrackingLookupResult = {
  state: "synthetic_fixture";
  synthetic_only: true;
  disclosure: string;
  permission: {
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    scope_name: string;
    operation_access: "read_only";
    scope_capability: "broad_seller_management";
    scope_write_capable: true;
    api_version_status: "deprecated_partner_only";
    owner_confirmed: true;
    broad_scope_acknowledged: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  sellers: {
    partner_alias: string;
    tracking_alias: string;
    match_count: number;
    match_state: "no_match" | "matched" | "multiple_matches";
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
    provider: "deterministic_synthetic_fake";
    synthetic_only: true;
    read_only: true;
    scope_write_capable: true;
    external_provider_contacted: false;
    provider_writes_attempted: false;
  };
};

export type SyntheticPayPalMerchantTrackingLookupInput = {
  confirmSyntheticRead: boolean;
  acknowledgeManageScope: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

const PERMISSION_KEYS = [
  "operation", "provider_operation", "exact_oauth_scope", "scope_name", "operation_access",
  "scope_capability", "scope_write_capable", "api_version_status", "owner_confirmed",
  "broad_scope_acknowledged", "local_execution", "provider_permission_state",
];
const SELLERS_KEYS = ["partner_alias", "tracking_alias", "match_count", "match_state"];
const RECEIPT_KEYS = [
  "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope",
  "query_sha256", "result_sha256", "provider", "synthetic_only", "read_only", "scope_write_capable",
  "external_provider_contacted", "provider_writes_attempted",
];

export function buildSyntheticPayPalMerchantTrackingLookupRequest(
  input: SyntheticPayPalMerchantTrackingLookupInput,
) {
  if (!isRecord(input) || !hasExactKeys(input, ["confirmSyntheticRead", "acknowledgeManageScope"])) {
    throw new Error("Only the two exact seller tracking confirmations are accepted.");
  }
  if (input.confirmSyntheticRead !== true) {
    throw new Error("Confirm this one synthetic seller tracking lookup first.");
  }
  if (input.acknowledgeManageScope !== true) {
    throw new Error("Acknowledge the broad Manage seller resources scope first.");
  }
  return { confirm_synthetic_read: true, acknowledge_manage_seller_scope: true };
}

export function isSyntheticPayPalMerchantTrackingLookupResult(
  value: unknown,
): value is SyntheticPayPalMerchantTrackingLookupResult {
  if (!isRecord(value) || !hasExactKeys(value, ["state", "synthetic_only", "disclosure", "permission", "sellers", "receipt"]) ||
    value.state !== "synthetic_fixture" || value.synthetic_only !== true ||
    value.disclosure !== PAYPAL_MERCHANT_TRACKING_LOOKUP_DISCLOSURE) return false;

  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, PERMISSION_KEYS) ||
    permission.operation !== PAYPAL_MERCHANT_TRACKING_LOOKUP_OPERATION ||
    permission.provider_operation !== PAYPAL_MERCHANT_TRACKING_LOOKUP_ENDPOINT ||
    permission.exact_oauth_scope !== PAYPAL_MERCHANT_TRACKING_LOOKUP_SCOPE ||
    permission.scope_name !== PAYPAL_MERCHANT_TRACKING_LOOKUP_SCOPE_NAME ||
    permission.operation_access !== "read_only" ||
    permission.scope_capability !== "broad_seller_management" ||
    permission.scope_write_capable !== true ||
    permission.api_version_status !== "deprecated_partner_only" ||
    permission.owner_confirmed !== true || permission.broad_scope_acknowledged !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;

  const sellers = value.sellers;
  if (!isRecord(sellers) || !hasExactKeys(sellers, SELLERS_KEYS) ||
    sellers.partner_alias !== PAYPAL_MERCHANT_TRACKING_PARTNER_ALIAS ||
    sellers.tracking_alias !== PAYPAL_MERCHANT_TRACKING_ALIAS ||
    !isBoundedCount(sellers.match_count, 32) ||
    (sellers.match_state !== "no_match" && sellers.match_state !== "matched" && sellers.match_state !== "multiple_matches")) return false;
  if ((sellers.match_state === "no_match" && sellers.match_count !== 0) ||
    (sellers.match_state === "matched" && sellers.match_count !== 1) ||
    (sellers.match_state === "multiple_matches" && (sellers.match_count < 2 || sellers.match_count > 32))) return false;

  const receipt = value.receipt;
  return isRecord(receipt) && hasExactKeys(receipt, RECEIPT_KEYS) &&
    typeof receipt.receipt_id === "string" && /^pmtf_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSHA256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_MERCHANT_TRACKING_LOOKUP_OPERATION &&
    receipt.provider_operation === PAYPAL_MERCHANT_TRACKING_LOOKUP_ENDPOINT &&
    receipt.exact_oauth_scope === PAYPAL_MERCHANT_TRACKING_LOOKUP_SCOPE &&
    isSHA256(receipt.query_sha256) && isSHA256(receipt.result_sha256) &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true &&
    receipt.read_only === true && receipt.scope_write_capable === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalMerchantTrackingLookup(
  input: SyntheticPayPalMerchantTrackingLookupInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalMerchantTrackingLookupResult> {
  const body = buildSyntheticPayPalMerchantTrackingLookupRequest(input);
  let response: Response;
  try {
    response = await (options.fetcher ?? fetch)(PAYPAL_MERCHANT_TRACKING_LOOKUP_ROUTE, {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The seller tracking lookup could not be confirmed; current state is UNKNOWN.");
  }
  if (!response.ok) {
    throw new Error("The protected seller tracking lookup failed (HTTP " + response.status + "); current state is UNKNOWN.");
  }

  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The seller tracking response was malformed; current state is UNKNOWN.");
  }
  if (!isSyntheticPayPalMerchantTrackingLookupResult(payload)) {
    throw new Error("The seller tracking response failed its redacted synthetic contract; current state is UNKNOWN.");
  }
  return payload;
}

export async function loadSyntheticPayPalMerchantTrackingLookup(
  input: SyntheticPayPalMerchantTrackingLookupInput,
  options: RequestOptions = {},
): Promise<
  | { kind: "ready"; value: SyntheticPayPalMerchantTrackingLookupResult }
  | { kind: "unknown"; message: string }
> {
  try {
    return { kind: "ready", value: await requestSyntheticPayPalMerchantTrackingLookup(input, options) };
  } catch (cause) {
    return {
      kind: "unknown",
      message: cause instanceof Error ? cause.message : "The seller tracking lookup failed; current state is UNKNOWN.",
    };
  }
}

export function PayPalMerchantTrackingLookupSummary({
  result,
}: {
  result: SyntheticPayPalMerchantTrackingLookupResult;
}) {
  const stateLabel = result.sellers.match_state === "matched"
    ? "One synthetic seller reference matched."
    : result.sellers.match_state === "multiple_matches"
      ? "Multiple synthetic references matched; exact seller identity is withheld."
      : "No synthetic seller reference matched.";
  return (
    <article className="bhg-paypal-merchant-tracking__result" aria-label="Redacted synthetic seller tracking result">
      <header><strong>Redacted seller lookup</strong><span>Local synthetic fixture</span></header>
      <p>{stateLabel}</p>
      <dl>
        <div><dt>Partner alias</dt><dd><code>{result.sellers.partner_alias}</code></dd></div>
        <div><dt>Tracking alias</dt><dd><code>{result.sellers.tracking_alias}</code></dd></div>
        <div><dt>Match count</dt><dd>{result.sellers.match_count}</dd></div>
        <div><dt>Provider permission</dt><dd>{result.permission.provider_permission_state}</dd></div>
      </dl>
      <details>
        <summary>Local synthetic receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{result.receipt.receipt_sha256}</code></dd></div>
          <div><dt>Created</dt><dd>{result.receipt.created_at}</dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>Provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
          <div><dt>Provider writes attempted</dt><dd>{result.receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
        </dl>
      </details>
    </article>
  );
}

export default function PayPalMerchantTrackingLookupPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalMerchantTrackingLookupResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const generation = useRef(0);
  const inFlight = useRef(false);

  useEffect(() => () => {
    generation.current += 1;
    inFlight.current = false;
  }, []);

  async function find() {
    if (inFlight.current || !confirmed || !scopeAcknowledged) return;
    inFlight.current = true;
    const requestID = ++generation.current;
    setBusy(true);
    setResult(null);
    setError("");
    setConfirmed(false);
    setScopeAcknowledged(false);
    const outcome = await loadSyntheticPayPalMerchantTrackingLookup({
      confirmSyntheticRead: true,
      acknowledgeManageScope: true,
    });
    if (requestID !== generation.current) return;
    inFlight.current = false;
    setBusy(false);
    if (outcome.kind === "ready") setResult(outcome.value);
    else setError(outcome.message);
  }

  function updateConsent(update: () => void) {
    if (inFlight.current) return;
    setResult(null);
    setError("");
    update();
  }

  return (
    <section className="bhg-paypal-merchant-tracking" aria-labelledby="bhg-paypal-merchant-tracking-title">
      <header className="bhg-paypal-merchant-tracking__header">
        <div>
          <p className="bhg-paypal-merchant-tracking__eyebrow">F21 PAYPAL PORTFOLIO / PARTNER REFERRALS</p>
          <h2 id="bhg-paypal-merchant-tracking-title">Find a synthetic seller tracking reference</h2>
        </div>
        <span className="bhg-paypal-merchant-tracking__badge">Synthetic / read only</span>
      </header>

      <p className="bhg-paypal-merchant-tracking__disclosure">{PAYPAL_MERCHANT_TRACKING_LOOKUP_DISCLOSURE}</p>

      <div className="bhg-paypal-merchant-tracking__scope">
        <h3>Exact endpoint and scope</h3>
        <p><code>{PAYPAL_MERCHANT_TRACKING_LOOKUP_ENDPOINT}</code></p>
        <p>OAuth scope: <code>{PAYPAL_MERCHANT_TRACKING_LOOKUP_SCOPE}</code> - <strong>{PAYPAL_MERCHANT_TRACKING_LOOKUP_SCOPE_NAME}</strong>. This is broad seller management scope. The required tracking ID is fixed inside the local synthetic service; no ID or query value is accepted from the UI.</p>
        <p>The Partner Referrals v1 API is deprecated and partner-only. The documented response includes merchant IDs, tracking IDs, and HATEOAS links; BHG hides them. No provider call or write occurs here.</p>
        <p>Provider permission remains <strong>not_qualified</strong>. This synthetic lookup does not establish seller identity, current status, merchant authority, or eligibility.</p>
      </div>

      <div className="bhg-paypal-merchant-tracking__form">
        <label>
          <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => updateConsent(() => setConfirmed(event.currentTarget.checked))} />
          I confirm one local synthetic seller tracking lookup.
        </label>
        <label>
          <input type="checkbox" checked={scopeAcknowledged} disabled={busy} onChange={(event) => updateConsent(() => setScopeAcknowledged(event.currentTarget.checked))} />
          I acknowledge the exact Manage seller resources scope is broad and write-capable.
        </label>
        <button type="button" disabled={!confirmed || !scopeAcknowledged || busy} onClick={() => void find()}>
          {busy ? "Reading local fixture..." : "Find synthetic seller reference"}
        </button>
      </div>

      {error && <p role="alert" className="bhg-paypal-merchant-tracking__error">UNKNOWN: {error} Reconfirm both choices before an explicit retry.</p>}
      {result && <PayPalMerchantTrackingLookupSummary result={result} />}
    </section>
  );
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function hasExactKeys(value: object, expected: string[]): boolean {
  const keys = Object.keys(value).sort();
  const wanted = [...expected].sort();
  return keys.length === wanted.length && keys.every((key, index) => key === wanted[index]);
}

function isBoundedCount(value: unknown, maximum: number): value is number {
  return typeof value === "number" && Number.isInteger(value) && value >= 0 && value <= maximum;
}

function isSHA256(value: unknown): boolean {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

function isTimestamp(value: unknown): boolean {
  return typeof value === "string" &&
    /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) &&
    Number.isFinite(Date.parse(value));
}
