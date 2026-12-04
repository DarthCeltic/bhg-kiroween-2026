import { useEffect, useRef, useState } from "react";
import "./paypal-merchant-integration-status-read.css";

export const PAYPAL_MERCHANT_INTEGRATION_STATUS_OPERATION = "paypal.partner_referrals.merchant_status.read";
export const PAYPAL_MERCHANT_INTEGRATION_STATUS_ENDPOINT =
  "GET /v1/customer/partners/{partner_id}/merchant-integrations/{merchant_id}";
export const PAYPAL_MERCHANT_INTEGRATION_STATUS_SCOPE = "https://uri.paypal.com/services/customer/partner";
export const PAYPAL_MERCHANT_INTEGRATION_STATUS_SCOPE_NAME = "Manage seller resources";
export const PAYPAL_MERCHANT_INTEGRATION_STATUS_ROUTE =
  "/api/v1/execution/paypal/merchant-integrations/show-status";
export const PAYPAL_MERCHANT_INTEGRATION_STATUS_DISCLOSURE =
  "Synthetic fixture only. The Partner Referrals v1 seller-status API is deprecated and partner-only. Its response can contain seller identity, API credentials, OAuth tokens, scopes, and action links; this projection omits those fields. Status values do not establish seller eligibility. No provider account was contacted.";
export const PAYPAL_MERCHANT_INTEGRATION_PARTNER_ALIAS = "SYNTHETIC-PARTNER-001";
export const PAYPAL_MERCHANT_INTEGRATION_SELLER_ALIAS = "SYNTHETIC-SELLER-001";

export type SyntheticPayPalMerchantIntegrationStatusResult = {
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
  seller: {
    partner_alias: string;
    seller_alias: string;
    payments_receivable: boolean;
    primary_email_confirmed: boolean;
    product_count: number;
    active_product_count: number;
    product_capability_count: number;
    granted_permission_count: number;
    api_credential_method_count: number;
    oauth_integration_count: number;
    active_oauth_integration_count: number;
    oauth_scope_count: number;
    capability_count: number;
    active_capability_count: number;
    limitation_count: number;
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

export type SyntheticPayPalMerchantIntegrationStatusInput = {
  confirmSyntheticRead: boolean;
  acknowledgeManageScope: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

const PERMISSION_KEYS = [
  "operation", "provider_operation", "exact_oauth_scope", "scope_name", "operation_access", "scope_capability",
  "scope_write_capable", "api_version_status", "owner_confirmed", "broad_scope_acknowledged", "local_execution",
  "provider_permission_state",
];
const SELLER_KEYS = [
  "partner_alias", "seller_alias", "payments_receivable", "primary_email_confirmed", "product_count",
  "active_product_count", "product_capability_count", "granted_permission_count", "api_credential_method_count",
  "oauth_integration_count", "active_oauth_integration_count", "oauth_scope_count", "capability_count",
  "active_capability_count", "limitation_count",
];
const RECEIPT_KEYS = [
  "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope",
  "query_sha256", "result_sha256", "provider", "synthetic_only", "read_only", "scope_write_capable",
  "external_provider_contacted", "provider_writes_attempted",
];

export function buildSyntheticPayPalMerchantIntegrationStatusRequest(
  input: SyntheticPayPalMerchantIntegrationStatusInput,
) {
  if (!isRecord(input) || !hasExactKeys(input, ["confirmSyntheticRead", "acknowledgeManageScope"])) {
    throw new Error("Only the two exact seller-status confirmations are accepted.");
  }
  if (input.confirmSyntheticRead !== true) {
    throw new Error("Confirm this one synthetic seller-status read first.");
  }
  if (input.acknowledgeManageScope !== true) {
    throw new Error("Acknowledge the broad Manage seller resources scope first.");
  }
  return { confirm_synthetic_read: true, acknowledge_manage_seller_scope: true };
}

export function isSyntheticPayPalMerchantIntegrationStatusResult(
  value: unknown,
): value is SyntheticPayPalMerchantIntegrationStatusResult {
  if (!isRecord(value) || !hasExactKeys(value, ["state", "synthetic_only", "disclosure", "permission", "seller", "receipt"]) ||
    value.state !== "synthetic_fixture" || value.synthetic_only !== true ||
    value.disclosure !== PAYPAL_MERCHANT_INTEGRATION_STATUS_DISCLOSURE) return false;

  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, PERMISSION_KEYS) ||
    permission.operation !== PAYPAL_MERCHANT_INTEGRATION_STATUS_OPERATION ||
    permission.provider_operation !== PAYPAL_MERCHANT_INTEGRATION_STATUS_ENDPOINT ||
    permission.exact_oauth_scope !== PAYPAL_MERCHANT_INTEGRATION_STATUS_SCOPE ||
    permission.scope_name !== PAYPAL_MERCHANT_INTEGRATION_STATUS_SCOPE_NAME ||
    permission.operation_access !== "read_only" ||
    permission.scope_capability !== "broad_seller_management" ||
    permission.scope_write_capable !== true ||
    permission.api_version_status !== "deprecated_partner_only" ||
    permission.owner_confirmed !== true || permission.broad_scope_acknowledged !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;

  const seller = value.seller;
  if (!isRecord(seller) || !hasExactKeys(seller, SELLER_KEYS) ||
    seller.partner_alias !== PAYPAL_MERCHANT_INTEGRATION_PARTNER_ALIAS ||
    seller.seller_alias !== PAYPAL_MERCHANT_INTEGRATION_SELLER_ALIAS ||
    typeof seller.payments_receivable !== "boolean" ||
    typeof seller.primary_email_confirmed !== "boolean") return false;
  const counts: ReadonlyArray<[string, number]> = [
    ["product_count", 32], ["active_product_count", 32], ["product_capability_count", 1024],
    ["granted_permission_count", 32], ["api_credential_method_count", 2], ["oauth_integration_count", 32],
    ["active_oauth_integration_count", 32], ["oauth_scope_count", 1024], ["capability_count", 32],
    ["active_capability_count", 32], ["limitation_count", 32],
  ];
  if (!counts.every(([key, maximum]) => isBoundedCount(seller[key], maximum))) return false;
  if ((seller.active_product_count as number) > (seller.product_count as number) ||
    (seller.active_oauth_integration_count as number) > (seller.oauth_integration_count as number) ||
    (seller.active_capability_count as number) > (seller.capability_count as number)) return false;

  const receipt = value.receipt;
  return isRecord(receipt) && hasExactKeys(receipt, RECEIPT_KEYS) &&
    typeof receipt.receipt_id === "string" && /^pmsr_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSHA256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_MERCHANT_INTEGRATION_STATUS_OPERATION &&
    receipt.provider_operation === PAYPAL_MERCHANT_INTEGRATION_STATUS_ENDPOINT &&
    receipt.exact_oauth_scope === PAYPAL_MERCHANT_INTEGRATION_STATUS_SCOPE &&
    isSHA256(receipt.query_sha256) && isSHA256(receipt.result_sha256) &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true &&
    receipt.read_only === true && receipt.scope_write_capable === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalMerchantIntegrationStatus(
  input: SyntheticPayPalMerchantIntegrationStatusInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalMerchantIntegrationStatusResult> {
  const body = buildSyntheticPayPalMerchantIntegrationStatusRequest(input);
  let response: Response;
  try {
    response = await (options.fetcher ?? fetch)(PAYPAL_MERCHANT_INTEGRATION_STATUS_ROUTE, {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The seller-status read could not be confirmed; current state is UNKNOWN.");
  }
  if (!response.ok) {
    throw new Error("The protected seller-status read failed (HTTP " + response.status + "); current state is UNKNOWN.");
  }

  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The seller-status response was malformed; current state is UNKNOWN.");
  }
  if (!isSyntheticPayPalMerchantIntegrationStatusResult(payload)) {
    throw new Error("The seller-status response failed its redacted synthetic contract; current state is UNKNOWN.");
  }
  return payload;
}

export async function loadSyntheticPayPalMerchantIntegrationStatus(
  input: SyntheticPayPalMerchantIntegrationStatusInput,
  options: RequestOptions = {},
): Promise<
  | { kind: "ready"; value: SyntheticPayPalMerchantIntegrationStatusResult }
  | { kind: "unknown"; message: string }
> {
  try {
    return { kind: "ready", value: await requestSyntheticPayPalMerchantIntegrationStatus(input, options) };
  } catch (cause) {
    return {
      kind: "unknown",
      message: cause instanceof Error ? cause.message : "The seller-status read failed; current state is UNKNOWN.",
    };
  }
}

export function PayPalMerchantIntegrationStatusSummary({
  result,
}: {
  result: SyntheticPayPalMerchantIntegrationStatusResult;
}) {
  const counters: ReadonlyArray<[string, number]> = [
    ["Products", result.seller.product_count],
    ["Active products", result.seller.active_product_count],
    ["Product capabilities", result.seller.product_capability_count],
    ["Granted-permission entries", result.seller.granted_permission_count],
    ["Credential methods present (values omitted)", result.seller.api_credential_method_count],
    ["OAuth integrations", result.seller.oauth_integration_count],
    ["Active OAuth integrations", result.seller.active_oauth_integration_count],
    ["OAuth scope entries (values omitted)", result.seller.oauth_scope_count],
    ["Capabilities", result.seller.capability_count],
    ["Active capabilities", result.seller.active_capability_count],
    ["Limitations", result.seller.limitation_count],
  ];
  return (
    <article className="bhg-paypal-merchant-status__result" aria-label="Redacted synthetic seller status">
      <header><strong>Redacted seller status</strong><span>Local synthetic fixture</span></header>
      <p>Partner alias <code>{result.seller.partner_alias}</code> / seller alias <code>{result.seller.seller_alias}</code>. Seller {result.seller.payments_receivable ? "can receive payments in this fixture" : "cannot receive payments in this fixture"}; primary email confirmation is {result.seller.primary_email_confirmed ? "true" : "false"} in the fixture. These indicators do not establish eligibility.</p>
      <dl>
        {counters.map(([label, count]) => <div key={label}><dt>{label}</dt><dd>{count}</dd></div>)}
      </dl>
      <details>
        <summary>Local synthetic receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{result.receipt.receipt_sha256}</code></dd></div>
          <div><dt>Created</dt><dd>{result.receipt.created_at}</dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>Provider permission</dt><dd>{result.permission.provider_permission_state}</dd></div>
          <div><dt>Provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
          <div><dt>Provider writes attempted</dt><dd>{result.receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
          <div><dt>API version</dt><dd>{result.permission.api_version_status}</dd></div>
        </dl>
      </details>
    </article>
  );
}

export default function PayPalMerchantIntegrationStatusReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalMerchantIntegrationStatusResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const generation = useRef(0);
  const inFlight = useRef(false);

  useEffect(() => () => {
    generation.current += 1;
    inFlight.current = false;
  }, []);

  async function showStatus() {
    if (inFlight.current || !confirmed || !scopeAcknowledged) return;
    inFlight.current = true;
    const requestID = ++generation.current;
    setBusy(true);
    setResult(null);
    setError("");
    setConfirmed(false);
    setScopeAcknowledged(false);
    const outcome = await loadSyntheticPayPalMerchantIntegrationStatus({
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
    <section className="bhg-paypal-merchant-status" aria-labelledby="bhg-paypal-merchant-status-title">
      <header className="bhg-paypal-merchant-status__header">
        <div>
          <p className="bhg-paypal-merchant-status__eyebrow">F21 PAYPAL PORTFOLIO / PARTNER REFERRALS</p>
          <h2 id="bhg-paypal-merchant-status-title">Review synthetic seller status</h2>
        </div>
        <span className="bhg-paypal-merchant-status__badge">Synthetic / read only</span>
      </header>

      <p className="bhg-paypal-merchant-status__disclosure">{PAYPAL_MERCHANT_INTEGRATION_STATUS_DISCLOSURE}</p>

      <div className="bhg-paypal-merchant-status__scope">
        <h3>Exact endpoint and scope</h3>
        <p><code>{PAYPAL_MERCHANT_INTEGRATION_STATUS_ENDPOINT}</code></p>
        <p>OAuth scope: <code>{PAYPAL_MERCHANT_INTEGRATION_STATUS_SCOPE}</code> - <strong>{PAYPAL_MERCHANT_INTEGRATION_STATUS_SCOPE_NAME}</strong>. This is broad seller management scope. BHG makes no provider call or write in this synthetic example.</p>
        <p>This API v1 is marked deprecated. The response can include API credentials, OAuth tokens, and seller contact data; this panel shows only status booleans, counts, and a local receipt.</p>
        <p>Provider permission remains <strong>not_qualified</strong>. A local synthetic status is not proof of merchant permission, current seller status, or eligibility.</p>
      </div>

      <div className="bhg-paypal-merchant-status__form">
        <label>
          <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => updateConsent(() => setConfirmed(event.currentTarget.checked))} />
          I confirm one local synthetic seller-status read.
        </label>
        <label>
          <input type="checkbox" checked={scopeAcknowledged} disabled={busy} onChange={(event) => updateConsent(() => setScopeAcknowledged(event.currentTarget.checked))} />
          I acknowledge the exact Manage seller resources scope is broad and write-capable.
        </label>
        <button type="button" disabled={!confirmed || !scopeAcknowledged || busy} onClick={() => void showStatus()}>
          {busy ? "Reading local fixture..." : "Read synthetic seller status"}
        </button>
      </div>

      {error && <p role="alert" className="bhg-paypal-merchant-status__error">UNKNOWN: {error} Reconfirm both choices before an explicit retry.</p>}
      {result && <PayPalMerchantIntegrationStatusSummary result={result} />}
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

function isSHA256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

function isTimestamp(value: unknown): value is string {
  return typeof value === "string" &&
    /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) &&
    Number.isFinite(Date.parse(value));
}
