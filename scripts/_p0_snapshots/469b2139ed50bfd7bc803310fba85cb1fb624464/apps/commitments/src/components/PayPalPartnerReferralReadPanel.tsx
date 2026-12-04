import { useEffect, useRef, useState } from "react";
import "./paypal-payment-experience-profiles-read.css";

export const PAYPAL_PARTNER_REFERRAL_SHOW_OPERATION = "paypal.partner_referrals.show.read";
export const PAYPAL_PARTNER_REFERRAL_SHOW_PROVIDER_OPERATION = "GET /v2/customer/partner-referrals/{partner_referral_id}";
export const PAYPAL_PARTNER_REFERRAL_READWRITE_SCOPE = "https://uri.paypal.com/services/customer/partner-referrals/readwrite";
export const PAYPAL_PARTNER_REFERRAL_SHOW_ROUTE = "/api/v1/execution/paypal/partner-referrals/show";
export const PAYPAL_PARTNER_REFERRAL_SYNTHETIC_ALIAS = "BHG-SYNTHETIC-PARTNER-REFERRAL-0001";
export const PAYPAL_PARTNER_REFERRAL_SCOPE_DESCRIPTION =
  "PayPal requires a scope named readwrite for this GET; this local operation makes one read only and never uses write methods.";
export const PAYPAL_PARTNER_REFERRAL_DISCLOSURE =
  "Synthetic example only. This is a redacted record-shape preview, not a live referral, merchant eligibility result, or account permission proof. Names, contact values, owner identifiers, documents, financial-instrument values, consent details, and provider links are omitted.";

export type SyntheticPayPalPartnerReferralShowResponse = {
  state: "synthetic_fixture";
  synthetic_only: true;
  disclosure: string;
  permission: {
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    operation_access: "read_only";
    scope_access: "readwrite";
    scope_write_capable: true;
    scope_description: string;
    owner_confirmed: true;
    scope_acknowledged: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  referral: {
    reference_alias: string;
    referral_data_present: true;
    business_entity_present: boolean;
    individual_owner_record_count: number;
    business_name_record_count: number;
    contact_record_count: number;
    address_record_count: number;
    phone_record_count: number;
    document_record_count: number;
    financial_instrument_record_count: number;
    operation_record_count: number;
    product_record_count: number;
    capability_record_count: number;
    legal_consent_record_count: number;
    link_count: number;
  };
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    reference_alias: string;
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

type CountField =
  | "individual_owner_record_count"
  | "business_name_record_count"
  | "contact_record_count"
  | "address_record_count"
  | "phone_record_count"
  | "document_record_count"
  | "financial_instrument_record_count"
  | "operation_record_count"
  | "product_record_count"
  | "capability_record_count"
  | "legal_consent_record_count"
  | "link_count";

const COUNT_LABELS: ReadonlyArray<{ key: CountField; label: string }> = [
  { key: "individual_owner_record_count", label: "Owner records" },
  { key: "business_name_record_count", label: "Business-name records" },
  { key: "contact_record_count", label: "Contact records" },
  { key: "address_record_count", label: "Address records" },
  { key: "phone_record_count", label: "Phone records" },
  { key: "document_record_count", label: "Document records" },
  { key: "financial_instrument_record_count", label: "Financial-instrument records" },
  { key: "operation_record_count", label: "Operation records" },
  { key: "product_record_count", label: "Product records" },
  { key: "capability_record_count", label: "Capability records" },
  { key: "legal_consent_record_count", label: "Legal-consent records" },
  { key: "link_count", label: "Provider links" },
];

export function buildSyntheticPayPalPartnerReferralReadRequest(input: {
  confirmSyntheticRead: boolean;
  acknowledgeReadwriteScope: boolean;
}) {
  if (!input.confirmSyntheticRead) throw new Error("Confirm this one synthetic Partner Referral read first.");
  if (!input.acknowledgeReadwriteScope) throw new Error("Acknowledge the write-capable readwrite scope first.");
  return { confirm_read_only_show: true, acknowledge_readwrite_scope: true };
}

export function isSyntheticPayPalPartnerReferralShowResponse(value: unknown): value is SyntheticPayPalPartnerReferralShowResponse {
  if (!isRecord(value) || !hasExactKeys(value, ["state", "synthetic_only", "disclosure", "permission", "referral", "receipt"]) ||
    value.state !== "synthetic_fixture" || value.synthetic_only !== true || value.disclosure !== PAYPAL_PARTNER_REFERRAL_DISCLOSURE) return false;

  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, [
    "operation", "provider_operation", "exact_oauth_scope", "operation_access", "scope_access", "scope_write_capable",
    "scope_description", "owner_confirmed", "scope_acknowledged", "local_execution", "provider_permission_state",
  ]) || permission.operation !== PAYPAL_PARTNER_REFERRAL_SHOW_OPERATION ||
    permission.provider_operation !== PAYPAL_PARTNER_REFERRAL_SHOW_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_PARTNER_REFERRAL_READWRITE_SCOPE ||
    permission.operation_access !== "read_only" || permission.scope_access !== "readwrite" ||
    permission.scope_write_capable !== true || permission.scope_description !== PAYPAL_PARTNER_REFERRAL_SCOPE_DESCRIPTION ||
    permission.owner_confirmed !== true || permission.scope_acknowledged !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;

  const referral = value.referral;
  if (!isRecord(referral) || !hasExactKeys(referral, [
    "reference_alias", "referral_data_present", "business_entity_present", ...COUNT_LABELS.map(({ key }) => key),
  ]) || referral.reference_alias !== PAYPAL_PARTNER_REFERRAL_SYNTHETIC_ALIAS ||
    referral.referral_data_present !== true || typeof referral.business_entity_present !== "boolean") return false;
  if (!COUNT_LABELS.every(({ key }) => isBoundedCount(referral[key], key === "link_count" ? 10 : 100))) return false;

  const receipt = value.receipt;
  if (!isRecord(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope", "reference_alias",
    "query_sha256", "result_sha256", "provider", "synthetic_only", "read_only", "scope_write_capable",
    "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^pppr_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSHA256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_PARTNER_REFERRAL_SHOW_OPERATION &&
    receipt.provider_operation === PAYPAL_PARTNER_REFERRAL_SHOW_PROVIDER_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_PARTNER_REFERRAL_READWRITE_SCOPE &&
    receipt.reference_alias === PAYPAL_PARTNER_REFERRAL_SYNTHETIC_ALIAS &&
    isSHA256(receipt.query_sha256) && isSHA256(receipt.result_sha256) &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true &&
    receipt.read_only === true && receipt.scope_write_capable === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalPartnerReferralShow(
  input: { confirmSyntheticRead: boolean; acknowledgeReadwriteScope: boolean },
  options: FetchOptions = {},
): Promise<SyntheticPayPalPartnerReferralShowResponse> {
  const body = buildSyntheticPayPalPartnerReferralReadRequest(input);
  let response: Response;
  try {
    response = await (options.fetcher ?? fetch)(PAYPAL_PARTNER_REFERRAL_SHOW_ROUTE, {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local read could not be confirmed; current state is UNKNOWN.");
  }

  if (!response.ok) {
    throw new Error("The local read failed (HTTP " + response.status + "); current state is UNKNOWN.");
  }

  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The local read response was malformed; current state is UNKNOWN.");
  }
  if (!isSyntheticPayPalPartnerReferralShowResponse(payload)) {
    throw new Error("The response did not match the redacted synthetic contract; current state is UNKNOWN.");
  }
  return payload;
}

export async function loadSyntheticPayPalPartnerReferralShow(
  input: { confirmSyntheticRead: boolean; acknowledgeReadwriteScope: boolean },
  options: FetchOptions = {},
): Promise<{ kind: "ready"; value: SyntheticPayPalPartnerReferralShowResponse } | { kind: "unknown"; message: string }> {
  try {
    return { kind: "ready", value: await requestSyntheticPayPalPartnerReferralShow(input, options) };
  } catch (cause) {
    return {
      kind: "unknown",
      message: cause instanceof Error ? cause.message : "The local read failed; current state is UNKNOWN.",
    };
  }
}

export function PayPalPartnerReferralReadSummary({ result }: { result: SyntheticPayPalPartnerReferralShowResponse }) {
  return (
    <article className="bhg-paypal-payment-experience__result" aria-label="Redacted synthetic Partner Referral result">
      <header><strong>Redacted record counts</strong><span>Local synthetic fixture</span></header>
      <dl>
        {COUNT_LABELS.map(({ key, label }) => <div key={key}><dt>{label}</dt><dd>{result.referral[key]}</dd></div>)}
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
        </dl>
      </details>
    </article>
  );
}

export default function PayPalPartnerReferralReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalPartnerReferralShowResponse | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const requestGeneration = useRef(0);
  const requestInFlight = useRef(false);

  useEffect(() => () => {
    requestGeneration.current += 1;
    requestInFlight.current = false;
  }, []);

  async function show() {
    if (requestInFlight.current || !confirmed || !scopeAcknowledged) return;
    requestInFlight.current = true;
    const token = ++requestGeneration.current;
    setBusy(true);
    setResult(null);
    setError("");
    setConfirmed(false);
    setScopeAcknowledged(false);

    const outcome = await loadSyntheticPayPalPartnerReferralShow({
      confirmSyntheticRead: true,
      acknowledgeReadwriteScope: true,
    });
    if (token !== requestGeneration.current) return;
    requestInFlight.current = false;
    setBusy(false);
    if (outcome.kind === "ready") setResult(outcome.value);
    else setError(outcome.message);
  }

  function updateConsent(update: () => void) {
    if (requestInFlight.current) return;
    setResult(null);
    setError("");
    update();
  }

  return (
    <section className="bhg-paypal-payment-experience" aria-labelledby="bhg-paypal-partner-referral-title">
      <header className="bhg-paypal-payment-experience__header">
        <div>
          <p className="bhg-paypal-payment-experience__eyebrow">F21 PAYPAL PORTFOLIO / PARTNER REFERRALS</p>
          <h2 id="bhg-paypal-partner-referral-title">Review a synthetic Partner Referral</h2>
        </div>
        <span className="bhg-paypal-payment-experience__badge">Synthetic / read only</span>
      </header>

      <p className="bhg-paypal-payment-experience__disclosure">This deterministic example uses only a local synthetic fixture. No provider credentials are loaded and no provider was contacted.</p>

      <div className="bhg-paypal-payment-experience__scope">
        <h3>Scope and authority</h3>
        <p><code>{PAYPAL_PARTNER_REFERRAL_SHOW_PROVIDER_OPERATION}</code></p>
        <p>Exact OAuth scope: <code>{PAYPAL_PARTNER_REFERRAL_READWRITE_SCOPE}</code>. The documented scope is named <strong>readwrite</strong> and is write-capable even though this operation is a GET. This panel can request only one local synthetic read; it contains no provider connection or write path.</p>
        <p>Provider permission remains <strong>not_qualified</strong>. These local confirmations do not establish connected-account permission, seller eligibility, consent, or onboarding status.</p>
        <p>The response contains only redacted counts and a local synthetic receipt. Referral IDs, names, contact details, documents, financial-instrument values, consent content, and provider links are not displayed.</p>
      </div>

      <div className="bhg-paypal-payment-experience__form">
        <label className="bhg-paypal-payment-experience__confirm">
          <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => updateConsent(() => setConfirmed(event.currentTarget.checked))} />
          I confirm one local synthetic Partner Referral read.
        </label>
        <label className="bhg-paypal-payment-experience__confirm">
          <input type="checkbox" checked={scopeAcknowledged} disabled={busy} onChange={(event) => updateConsent(() => setScopeAcknowledged(event.currentTarget.checked))} />
          I acknowledge the exact OAuth scope is readwrite and is write-capable.
        </label>
        <button type="button" disabled={!confirmed || !scopeAcknowledged || busy} onClick={() => void show()}>
          {busy ? "Reading local fixture..." : "Read synthetic referral counts"}
        </button>
      </div>

      {error && <p role="alert" className="bhg-paypal-payment-experience__error">UNKNOWN: {error} Reconfirm both choices before an explicit retry.</p>}
      {result && <PayPalPartnerReferralReadSummary result={result} />}
    </section>
  );
}

function isRecord(value: unknown): value is Record<string, any> {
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
