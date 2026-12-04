import { useEffect, useRef, useState } from "react";
import "./paypal-partner-profile-read.css";

export const PAYPAL_PARTNER_PROFILE_READ_OPERATION = "paypal.partner_referrals.partner_profile.read";
export const PAYPAL_PARTNER_PROFILE_READ_ENDPOINT = "GET /v1/customer/partners/{id}";
export const PAYPAL_PARTNER_PROFILE_READ_SCOPE = "https://uri.paypal.com/services/customer/partner";
export const PAYPAL_PARTNER_PROFILE_READ_SCOPE_NAME = "Manage seller resources";
export const PAYPAL_PARTNER_PROFILE_READ_ROUTE = "/api/v1/execution/paypal/partner-profile/show";
export const PAYPAL_PARTNER_PROFILE_READ_ALIAS = "BHG-SYNTHETIC-PARTNER-PROFILE-001";
export const PAYPAL_PARTNER_PROFILE_READ_DISCLOSURE =
  "Synthetic fixture only. Partner Referrals v1 is deprecated and partner-only. Names, partner IDs, URLs, agreement terms, regions, credential values, and permission values are omitted; only bounded counts and presence flags are shown.";

export type SyntheticPayPalPartnerProfileReadResult = {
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
  profile: {
    reference_alias: string;
    receives_credential: boolean;
    product_selection_present: boolean;
    logo_url_present: boolean;
    notification_url_present: boolean;
    display_name_present: boolean;
    integration_preference_count: number;
    credential_type_entry_count: number;
    permission_entry_count: number;
    region_preference_count: number;
    product_preference_count: number;
    return_message_count: number;
    agreement_type_count: number;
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

export type SyntheticPayPalPartnerProfileReadInput = {
  confirmSyntheticRead: boolean;
  acknowledgeManageScope: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

const PERMISSION_KEYS = [
  "operation", "provider_operation", "exact_oauth_scope", "scope_name", "operation_access", "scope_capability",
  "scope_write_capable", "api_version_status", "owner_confirmed", "broad_scope_acknowledged", "local_execution",
  "provider_permission_state",
];
const PROFILE_KEYS = [
  "reference_alias", "receives_credential", "product_selection_present", "logo_url_present", "notification_url_present",
  "display_name_present", "integration_preference_count", "credential_type_entry_count", "permission_entry_count",
  "region_preference_count", "product_preference_count", "return_message_count", "agreement_type_count",
];
const RECEIPT_KEYS = [
  "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope", "reference_alias",
  "query_sha256", "result_sha256", "provider", "synthetic_only", "read_only", "scope_write_capable",
  "external_provider_contacted", "provider_writes_attempted",
];
const PROFILE_COUNT_LIMITS: ReadonlyArray<[string, number]> = [
  ["integration_preference_count", 32], ["credential_type_entry_count", 32], ["permission_entry_count", 1024],
  ["region_preference_count", 32], ["product_preference_count", 1024], ["return_message_count", 1024],
  ["agreement_type_count", 32],
];

export function buildSyntheticPayPalPartnerProfileReadRequest(input: SyntheticPayPalPartnerProfileReadInput) {
  if (!isRecord(input) || !hasExactKeys(input, ["confirmSyntheticRead", "acknowledgeManageScope"])) {
    throw new Error("Only the two exact partner-profile confirmations are accepted.");
  }
  if (input.confirmSyntheticRead !== true) throw new Error("Confirm one synthetic partner-profile read first.");
  if (input.acknowledgeManageScope !== true) throw new Error("Acknowledge the broad Manage seller resources scope first.");
  return { confirm_synthetic_read: true, acknowledge_manage_seller_scope: true };
}

export function isSyntheticPayPalPartnerProfileReadResult(
  value: unknown,
): value is SyntheticPayPalPartnerProfileReadResult {
  if (!isRecord(value) || !hasExactKeys(value, ["state", "synthetic_only", "disclosure", "permission", "profile", "receipt"]) ||
    value.state !== "synthetic_fixture" || value.synthetic_only !== true || value.disclosure !== PAYPAL_PARTNER_PROFILE_READ_DISCLOSURE) return false;
  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, PERMISSION_KEYS) ||
    permission.operation !== PAYPAL_PARTNER_PROFILE_READ_OPERATION ||
    permission.provider_operation !== PAYPAL_PARTNER_PROFILE_READ_ENDPOINT ||
    permission.exact_oauth_scope !== PAYPAL_PARTNER_PROFILE_READ_SCOPE ||
    permission.scope_name !== PAYPAL_PARTNER_PROFILE_READ_SCOPE_NAME || permission.operation_access !== "read_only" ||
    permission.scope_capability !== "broad_seller_management" || permission.scope_write_capable !== true ||
    permission.api_version_status !== "deprecated_partner_only" || permission.owner_confirmed !== true ||
    permission.broad_scope_acknowledged !== true || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;

  const profile = value.profile;
  if (!isRecord(profile) || !hasExactKeys(profile, PROFILE_KEYS) || profile.reference_alias !== PAYPAL_PARTNER_PROFILE_READ_ALIAS ||
    !["receives_credential", "product_selection_present", "logo_url_present", "notification_url_present", "display_name_present"]
      .every((key) => typeof profile[key] === "boolean") ||
    !PROFILE_COUNT_LIMITS.every(([key, limit]) => isBoundedCount(profile[key], limit)) ||
    (profile.credential_type_entry_count as number) > (profile.integration_preference_count as number) ||
    (profile.product_preference_count as number) > (profile.region_preference_count as number) * 32 ||
    (profile.return_message_count as number) > (profile.product_preference_count as number) * 32) return false;

  const receipt = value.receipt;
  return isRecord(receipt) && hasExactKeys(receipt, RECEIPT_KEYS) &&
    typeof receipt.receipt_id === "string" && /^pppf_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSHA256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_PARTNER_PROFILE_READ_OPERATION &&
    receipt.provider_operation === PAYPAL_PARTNER_PROFILE_READ_ENDPOINT &&
    receipt.exact_oauth_scope === PAYPAL_PARTNER_PROFILE_READ_SCOPE &&
    receipt.reference_alias === PAYPAL_PARTNER_PROFILE_READ_ALIAS && isSHA256(receipt.query_sha256) &&
    isSHA256(receipt.result_sha256) && receipt.provider === "deterministic_synthetic_fake" &&
    receipt.synthetic_only === true && receipt.read_only === true && receipt.scope_write_capable === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalPartnerProfileRead(
  input: SyntheticPayPalPartnerProfileReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalPartnerProfileReadResult> {
  const body = buildSyntheticPayPalPartnerProfileReadRequest(input);
  let response: Response;
  try {
    response = await (options.fetcher ?? fetch)(PAYPAL_PARTNER_PROFILE_READ_ROUTE, {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local partner-profile read could not be confirmed; current state is UNKNOWN.");
  }
  if (!response.ok) {
    throw new Error("The protected partner-profile read failed (HTTP " + response.status + "); current state is UNKNOWN.");
  }
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The partner-profile response was malformed; current state is UNKNOWN.");
  }
  if (!isSyntheticPayPalPartnerProfileReadResult(payload)) {
    throw new Error("The response failed the redacted synthetic contract; current state is UNKNOWN.");
  }
  return payload;
}

export async function loadSyntheticPayPalPartnerProfileRead(
  input: SyntheticPayPalPartnerProfileReadInput,
  options: RequestOptions = {},
): Promise<{ kind: "ready"; value: SyntheticPayPalPartnerProfileReadResult } | { kind: "unknown"; message: string }> {
  try {
    return { kind: "ready", value: await requestSyntheticPayPalPartnerProfileRead(input, options) };
  } catch (cause) {
    return {
      kind: "unknown",
      message: cause instanceof Error ? cause.message : "The partner-profile read failed; current state is UNKNOWN.",
    };
  }
}

export function PayPalPartnerProfileReadSummary({ result }: { result: SyntheticPayPalPartnerProfileReadResult }) {
  const rows: ReadonlyArray<[string, number]> = [
    ["Integration preferences", result.profile.integration_preference_count],
    ["Credential type entries (values omitted)", result.profile.credential_type_entry_count],
    ["Permission entries (values omitted)", result.profile.permission_entry_count],
    ["Region preferences", result.profile.region_preference_count],
    ["Product preferences", result.profile.product_preference_count],
    ["Return messages (text omitted)", result.profile.return_message_count],
    ["Agreement types (names omitted)", result.profile.agreement_type_count],
  ];
  return (
    <article className="bhg-paypal-partner-profile__result" aria-label="Redacted synthetic partner profile">
      <header><strong>Redacted profile summary</strong><span>Local synthetic fixture</span></header>
      <p>Credential delivery setting: {result.profile.receives_credential ? "present in fixture" : "absent in fixture"}. Optional product selection, logo URL, notification URL, and display name are {result.profile.product_selection_present || result.profile.logo_url_present || result.profile.notification_url_present || result.profile.display_name_present ? "present in the fixture" : "absent in the fixture"}; their values are hidden.</p>
      <dl>{rows.map(([label, count]) => <div key={label}><dt>{label}</dt><dd>{count}</dd></div>)}</dl>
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

export default function PayPalPartnerProfileReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalPartnerProfileReadResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const generation = useRef(0);
  const inFlight = useRef(false);

  useEffect(() => () => {
    generation.current += 1;
    inFlight.current = false;
  }, []);

  async function showProfile() {
    if (inFlight.current || !confirmed || !scopeAcknowledged) return;
    inFlight.current = true;
    const requestID = ++generation.current;
    setBusy(true);
    setResult(null);
    setError("");
    setConfirmed(false);
    setScopeAcknowledged(false);
    const outcome = await loadSyntheticPayPalPartnerProfileRead({ confirmSyntheticRead: true, acknowledgeManageScope: true });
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
    <section className="bhg-paypal-partner-profile" aria-labelledby="bhg-paypal-partner-profile-title">
      <header className="bhg-paypal-partner-profile__header">
        <div><p className="bhg-paypal-partner-profile__eyebrow">F21 PAYPAL PORTFOLIO / PARTNER REFERRALS</p><h2 id="bhg-paypal-partner-profile-title">Review a synthetic partner profile</h2></div>
        <span className="bhg-paypal-partner-profile__badge">Synthetic / read only</span>
      </header>
      <p className="bhg-paypal-partner-profile__disclosure">{PAYPAL_PARTNER_PROFILE_READ_DISCLOSURE} No provider credentials are loaded and no provider was contacted.</p>
      <div className="bhg-paypal-partner-profile__scope">
        <h3>Endpoint and scope</h3>
        <p><code>{PAYPAL_PARTNER_PROFILE_READ_ENDPOINT}</code></p>
        <p>OAuth scope: <code>{PAYPAL_PARTNER_PROFILE_READ_SCOPE}</code> — <strong>{PAYPAL_PARTNER_PROFILE_READ_SCOPE_NAME}</strong>. PayPal documents the same scope for partner resource management, including create and update endpoints. It is broad and write-capable even though this local operation is a GET.</p>
        <p>The Partner Referrals v1 API is deprecated and partner-only. This panel reads only a fixed local synthetic fixture. Provider permission remains <strong>not_qualified</strong>; these confirmations do not establish merchant authority or seller eligibility.</p>
        <p>The response contains bounded counts and presence flags only. Partner IDs, display names, URLs, agreement terms, credential values, permission values, regional preferences, and message text stay hidden.</p>
      </div>
      <div className="bhg-paypal-partner-profile__form">
        <label><input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => updateConsent(() => setConfirmed(event.currentTarget.checked))} />I confirm one local synthetic partner-profile read.</label>
        <label><input type="checkbox" checked={scopeAcknowledged} disabled={busy} onChange={(event) => updateConsent(() => setScopeAcknowledged(event.currentTarget.checked))} />I acknowledge the broad, write-capable Manage seller resources scope.</label>
        <button type="button" disabled={!confirmed || !scopeAcknowledged || busy} onClick={() => void showProfile()}>{busy ? "Reading local fixture..." : "Read synthetic profile summary"}</button>
      </div>
      {error && <p role="alert" className="bhg-paypal-partner-profile__error">UNKNOWN: {error} Reconfirm both choices before an explicit retry.</p>}
      {result && <PayPalPartnerProfileReadSummary result={result} />}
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

function isTimestamp(value: unknown): boolean {
  return typeof value === "string" &&
    /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) &&
    Number.isFinite(Date.parse(value));
}
