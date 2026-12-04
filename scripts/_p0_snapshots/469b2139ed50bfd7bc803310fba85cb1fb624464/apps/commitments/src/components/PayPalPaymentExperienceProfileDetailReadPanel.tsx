import { useState } from "react";
import "./paypal-payment-experience-profile-detail-read.css";

export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_OPERATION = "paypal.payment_experience.web_profiles.show.read";
export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_PROVIDER_OPERATION = "GET /v1/payment-experience/web-profiles/{id}";
export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_SCOPE = "https://uri.paypal.com/services/payments/payment";
export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_SCOPE_DESCRIPTION = "The payments/payment OAuth scope is documented for internal clients and is also used by profile create and update operations; this local read path has no mutation transport.";
export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_ID = "BHG-SYNTH-PROFILE-0001";
export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_ROUTE = "/api/v1/execution/paypal/payment-experience/profiles/show";
export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_DISCLOSURE = "Synthetic fixture only. This redacted profile-settings preview is not a real merchant profile or provider-permission proof. Profile names, brand text, logo and return URLs, mutation links, and account identifiers are omitted. No provider was contacted.";

export type SyntheticPayPalPaymentExperienceProfileDetailResult = {
  state: "synthetic_fixture";
  synthetic_only: true;
  disclosure: string;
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
  profile: {
    profile_id: string;
    temporary: boolean;
    landing_page_type: "login";
    payment_action: "commit";
    shipping_address_mode: "display";
    address_override_mode: "request-address";
    locale_code: "US";
  };
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    profile_id: string;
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

type FetchOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalPaymentExperienceProfileDetailRequest(input: {
  confirmReadOnlyShow: boolean;
  acknowledgePaymentScope: boolean;
}) {
  if (!input.confirmReadOnlyShow) throw new Error("Confirm this exact synthetic profile detail before continuing.");
  if (!input.acknowledgePaymentScope) throw new Error("Acknowledge that the payments/payment scope also supports profile creation and updates before continuing.");
  return {
    profile_id: PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_ID,
    confirm_read_only_show: true,
    acknowledge_payment_scope: true,
  } as const;
}

export async function requestSyntheticPayPalPaymentExperienceProfileDetail(
  input: { confirmReadOnlyShow: boolean; acknowledgePaymentScope: boolean },
  options: FetchOptions = {},
): Promise<SyntheticPayPalPaymentExperienceProfileDetailResult> {
  const body = buildSyntheticPayPalPaymentExperienceProfileDetailRequest(input);
  const fetcher = options.fetcher ?? fetch;
  let response: Response;
  try {
    response = await fetcher(PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_ROUTE, {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local profile-detail service could not be reached; current state is UNKNOWN.");
  }

  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The profile-detail response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  if (!isSyntheticPayPalPaymentExperienceProfileDetailResult(payload)) {
    throw new Error("The response did not match the exact synthetic profile-detail contract; current state is UNKNOWN.");
  }
  return payload;
}

export function isSyntheticPayPalPaymentExperienceProfileDetailResult(value: unknown): value is SyntheticPayPalPaymentExperienceProfileDetailResult {
  if (!isRecord(value) || !hasExactKeys(value, ["state", "synthetic_only", "disclosure", "permission", "profile", "receipt"])) return false;
  if (value.state !== "synthetic_fixture" || value.synthetic_only !== true || value.disclosure !== PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_DISCLOSURE) return false;

  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, [
    "operation", "provider_operation", "exact_oauth_scope", "operation_access", "scope_write_capable",
    "scope_description", "owner_confirmed", "scope_acknowledged", "local_execution", "provider_permission_state",
  ])) return false;
  if (permission.operation !== PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_OPERATION ||
    permission.provider_operation !== PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_SCOPE ||
    permission.operation_access !== "read_only" || permission.scope_write_capable !== true ||
    permission.scope_description !== PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_SCOPE_DESCRIPTION ||
    permission.owner_confirmed !== true || permission.scope_acknowledged !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified") return false;

  const profile = value.profile;
  if (!isRecord(profile) || !hasExactKeys(profile, [
    "profile_id", "temporary", "landing_page_type", "payment_action", "shipping_address_mode",
    "address_override_mode", "locale_code",
  ]) || profile.profile_id !== PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_ID || typeof profile.temporary !== "boolean" ||
    profile.landing_page_type !== "login" || profile.payment_action !== "commit" ||
    profile.shipping_address_mode !== "display" || profile.address_override_mode !== "request-address" || profile.locale_code !== "US") return false;

  const receipt = value.receipt;
  if (!isRecord(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope",
    "profile_id", "query_sha256", "result_sha256", "provider", "synthetic_only", "read_only",
    "scope_write_capable", "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^ppepd_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSha256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_OPERATION &&
    receipt.provider_operation === PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_PROVIDER_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_SCOPE &&
    receipt.profile_id === PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_ID &&
    isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.scope_write_capable === true && receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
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

export function PayPalPaymentExperienceProfileDetailSummary({ result }: { result: SyntheticPayPalPaymentExperienceProfileDetailResult }) {
  return (
    <div className="bhg-paypal-payment-experience-detail__result" aria-label="Synthetic Payment Experience profile detail">
      <div className="bhg-paypal-payment-experience-detail__result-head">
        <strong>{result.profile.profile_id}</strong>
        <span>{result.profile.temporary ? "Temporary" : "Persistent"}</span>
      </div>
      <dl>
        <div><dt>Landing page</dt><dd>{result.profile.landing_page_type}</dd></div>
        <div><dt>Payment action</dt><dd>{result.profile.payment_action}</dd></div>
        <div><dt>Shipping address</dt><dd>{result.profile.shipping_address_mode}</dd></div>
        <div><dt>Address source</dt><dd>{result.profile.address_override_mode}</dd></div>
        <div><dt>Locale</dt><dd>{result.profile.locale_code}</dd></div>
      </dl>
      <p className="bhg-paypal-payment-experience-detail__receipt">Local receipt {result.receipt.receipt_id} · {result.receipt.receipt_sha256.slice(0, 16)}</p>
      <p className="bhg-paypal-payment-experience-detail__boundary">Provider permission: <strong>not qualified</strong>. This is a local synthetic fixture, not a real merchant profile.</p>
    </div>
  );
}

export default function PayPalPaymentExperienceProfileDetailReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalPaymentExperienceProfileDetailResult | null>(null);
  const [error, setError] = useState("");

  async function showDetail() {
    setLoading(true);
    setResult(null);
    setError("");
    try {
      const loaded = await requestSyntheticPayPalPaymentExperienceProfileDetail({
        confirmReadOnlyShow: confirmed,
        acknowledgePaymentScope: scopeAcknowledged,
      });
      setResult(loaded);
      setConfirmed(false);
      setScopeAcknowledged(false);
    } catch (caught) {
      setConfirmed(false);
      setScopeAcknowledged(false);
      setError(caught instanceof Error ? caught.message : "The profile-detail read failed; current state is UNKNOWN.");
    } finally {
      setLoading(false);
    }
  }

  const canSubmit = confirmed && scopeAcknowledged && !loading;
  return (
    <section className="bhg-paypal-payment-experience-detail" aria-labelledby="bhg-paypal-payment-experience-detail-title">
      <header className="bhg-paypal-payment-experience-detail__header">
        <div><p className="bhg-paypal-payment-experience-detail__eyebrow">F21 PAYPAL PORTFOLIO / READ ONLY</p><h2 id="bhg-paypal-payment-experience-detail-title">Inspect a checkout profile</h2></div>
        <span className="bhg-paypal-payment-experience-detail__badge">Synthetic rehearsal</span>
      </header>
      <p className="bhg-paypal-payment-experience-detail__disclosure">This fixed local detail read describes only <code>{PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_ID}</code>. It does not load credentials, contact PayPal, change provider state, or qualify account permission.</p>
      <div className="bhg-paypal-payment-experience-detail__scope">
        <strong>Provider endpoint:</strong> {PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_PROVIDER_OPERATION}<br />
        <strong>Exact OAuth scope:</strong> <code>{PAYPAL_PAYMENT_EXPERIENCE_PROFILE_DETAIL_SCOPE}</code><br />
        <strong>Scope warning:</strong> this scope is documented for internal clients and is also used by profile create and update operations. This local route has no mutation transport.
      </div>
      <label className="bhg-paypal-payment-experience-detail__confirm"><input type="checkbox" checked={confirmed} disabled={loading} onChange={(event) => setConfirmed(event.target.checked)} /> I confirm this exact synthetic profile detail.</label>
      <label className="bhg-paypal-payment-experience-detail__confirm"><input type="checkbox" checked={scopeAcknowledged} disabled={loading} onChange={(event) => setScopeAcknowledged(event.target.checked)} /> I understand the scope also supports profile creation and updates.</label>
      <p className="bhg-paypal-payment-experience-detail__omissions"><strong>Omitted by design:</strong> profile name, brand text, logo and return URLs, mutation links, account identifiers, and credentials.</p>
      <div className="bhg-paypal-payment-experience-detail__actions">
        <button type="button" disabled={!canSubmit} onClick={() => void showDetail()}>{loading ? "Reading local fixture…" : "Show synthetic profile detail"}</button>
        <span>Provider permission: <strong>not qualified</strong></span>
      </div>
      {error && <p role="alert" className="bhg-paypal-payment-experience-detail__error">{error}</p>}
      {result && <PayPalPaymentExperienceProfileDetailSummary result={result} />}
    </section>
  );
}
