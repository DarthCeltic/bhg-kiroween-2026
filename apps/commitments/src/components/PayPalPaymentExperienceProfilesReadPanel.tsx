import { useEffect, useRef, useState } from "react";
import "./paypal-payment-experience-profiles-read.css";

export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_OPERATION = "paypal.payment_experience.web_profiles.list.read";
export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_PROVIDER_OPERATION = "GET /v1/payment-experience/web-profiles";
export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_SCOPE_ALTERNATIVES = [
  "https://uri.paypal.com/services/payments/payment",
  "https://uri.paypal.com/services/payments/realtimepayment",
] as const;
export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_SCOPE_DESCRIPTION = "Either alternative is broader than this fixed read: the special payments/payment scope is available to internal clients only; payments/realtimepayment also permits real-time payment intents and profile management.";
export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_MAX_RESULTS = 20;
export const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_ROUTE = "/api/v1/execution/paypal/payment-experience/profiles/list";

const PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LOCALES = new Set([
  "AU", "AT", "BE", "BR", "CA", "CH", "CN", "DE", "ES", "GB", "FR", "IT", "NL", "PL", "PT", "RU", "US",
  "da_DK", "he_IL", "id_ID", "ja_JP", "no_NO", "pt_BR", "ru_RU", "sv_SE", "th_TH", "zh_CN", "zh_HK", "zh_TW",
]);

export type SyntheticPayPalPaymentExperienceProfile = {
  profile_id: string;
  temporary: boolean;
  landing_page_type: "login" | "billing";
  payment_action: "commit" | "unspecified";
  shipping_address_mode: "display" | "hide" | "account-default";
  address_override_mode: "account-address" | "request-address";
  locale_code: string;
};

export type SyntheticPayPalPaymentExperienceProfilesReadResult = {
  state: "known";
  synthetic_only: true;
  profiles: SyntheticPayPalPaymentExperienceProfile[];
  permission: {
    operation: string;
    provider_operation: string;
    oauth_scope_alternatives: string[];
    scope_description: string;
    access: "read_only";
    owner_confirmed: true;
    scope_alternatives_acknowledged: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    oauth_scope_alternatives: string[];
    query_sha256: string;
    result_sha256: string;
    result_count: number;
    maximum_results: number;
    provider_attempts: number;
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

export function buildSyntheticPayPalPaymentExperienceProfilesListRequest(input: {
  confirmReadOnlyList: boolean;
  acknowledgeScopeAlternatives: boolean;
}) {
  if (!input.confirmReadOnlyList) throw new Error("Confirm the synthetic-only profile list before continuing.");
  if (!input.acknowledgeScopeAlternatives) throw new Error("Acknowledge both documented scope alternatives and their broader capabilities before continuing.");
  return { confirm_read_only_list: true, acknowledge_scope_alternatives: true } as const;
}

export async function requestSyntheticPayPalPaymentExperienceProfilesList(
  input: { confirmReadOnlyList: boolean; acknowledgeScopeAlternatives: boolean },
  options: FetchOptions = {},
): Promise<SyntheticPayPalPaymentExperienceProfilesReadResult> {
  const body = buildSyntheticPayPalPaymentExperienceProfilesListRequest(input);
  const fetcher = options.fetcher ?? fetch;
  let response: Response;
  try {
    response = await fetcher(PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_ROUTE, {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local profile-list service could not be reached; current state is UNKNOWN.");
  }

  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The profile-list response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  if (!isSyntheticPayPalPaymentExperienceProfilesReadResult(payload)) {
    throw new Error("The response did not match the exact synthetic profile-list contract; current state is UNKNOWN.");
  }
  return payload;
}

export function isSyntheticPayPalPaymentExperienceProfilesReadResult(value: unknown): value is SyntheticPayPalPaymentExperienceProfilesReadResult {
  if (!isRecord(value) || !hasExactKeys(value, ["state", "synthetic_only", "profiles", "permission", "receipt"])) return false;
  if (value.state !== "known" || value.synthetic_only !== true || !Array.isArray(value.profiles) || value.profiles.length < 1 || value.profiles.length > PAYPAL_PAYMENT_EXPERIENCE_PROFILE_MAX_RESULTS) return false;
  const profiles = value.profiles;
  if (!profiles.every(isProfile) || new Set(profiles.map((profile) => profile.profile_id)).size !== profiles.length) return false;

  const permission = value.permission;
  if (!isRecord(permission) || !hasExactKeys(permission, [
    "operation", "provider_operation", "oauth_scope_alternatives", "scope_description", "access", "owner_confirmed",
    "scope_alternatives_acknowledged", "local_execution", "provider_permission_state",
  ])) return false;
  if (permission.operation !== PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_OPERATION ||
    permission.provider_operation !== PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_PROVIDER_OPERATION ||
    !sameScopes(permission.oauth_scope_alternatives) || permission.scope_description !== PAYPAL_PAYMENT_EXPERIENCE_PROFILE_SCOPE_DESCRIPTION ||
    permission.access !== "read_only" || permission.owner_confirmed !== true || permission.scope_alternatives_acknowledged !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified") return false;

  const receipt = value.receipt;
  if (!isRecord(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "oauth_scope_alternatives",
    "query_sha256", "result_sha256", "result_count", "maximum_results", "provider_attempts", "provider",
    "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^ppepr_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSha256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_OPERATION &&
    receipt.provider_operation === PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_PROVIDER_OPERATION &&
    sameScopes(receipt.oauth_scope_alternatives) && isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) &&
    receipt.result_count === profiles.length && receipt.maximum_results === PAYPAL_PAYMENT_EXPERIENCE_PROFILE_MAX_RESULTS &&
    receipt.provider_attempts === 1 && receipt.provider === "deterministic_synthetic_fake" &&
    receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

function isProfile(value: unknown): value is SyntheticPayPalPaymentExperienceProfile {
  if (!isRecord(value) || !hasExactKeys(value, [
    "profile_id", "temporary", "landing_page_type", "payment_action", "shipping_address_mode", "address_override_mode", "locale_code",
  ])) return false;
  return typeof value.profile_id === "string" && /^BHG-SYNTH-PROFILE-[0-9]{4}$/.test(value.profile_id) &&
    typeof value.temporary === "boolean" && (value.landing_page_type === "login" || value.landing_page_type === "billing") &&
    (value.payment_action === "commit" || value.payment_action === "unspecified") &&
    (value.shipping_address_mode === "display" || value.shipping_address_mode === "hide" || value.shipping_address_mode === "account-default") &&
    (value.address_override_mode === "account-address" || value.address_override_mode === "request-address") &&
    typeof value.locale_code === "string" && PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LOCALES.has(value.locale_code);
}

function sameScopes(value: unknown): value is string[] {
  return Array.isArray(value) && value.length === PAYPAL_PAYMENT_EXPERIENCE_PROFILE_SCOPE_ALTERNATIVES.length &&
    value.every((scope, index) => scope === PAYPAL_PAYMENT_EXPERIENCE_PROFILE_SCOPE_ALTERNATIVES[index]);
}

function isRecord(value: unknown): value is Record<string, any> {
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

export function createPayPalPaymentExperienceProfilesReadSequence(): ReadSequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalPaymentExperienceProfilesRead(
  sequence: ReadSequence,
  input: { confirmReadOnlyList: boolean; acknowledgeScopeAlternatives: boolean },
  options: FetchOptions = {},
) {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalPaymentExperienceProfilesList(input, options);
    return sequence.isCurrent(token) ? { kind: "ready" as const, value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return { kind: "unknown" as const, message: cause instanceof Error ? cause.message : "The profile list failed; current state is UNKNOWN." };
  }
}

export function PayPalPaymentExperienceProfilesSummary({ result }: { result: SyntheticPayPalPaymentExperienceProfilesReadResult }) {
  return (
    <div className="bhg-paypal-payment-experience__result" aria-label="Synthetic Payment Experience profiles">
      <header><strong>Redacted checkout-profile settings</strong><span>{result.profiles.length} local fixtures</span></header>
      <ul>
        {result.profiles.map((profile) => (
          <li key={profile.profile_id}>
            <h3><code>{profile.profile_id}</code></h3>
            <dl>
              <div><dt>Retention</dt><dd>{profile.temporary ? "Temporary (three hours)" : "Permanent"}</dd></div>
              <div><dt>Landing page</dt><dd>{profile.landing_page_type}</dd></div>
              <div><dt>Pay Now behavior</dt><dd>{profile.payment_action === "commit" ? "Configured; a future checkout could process payment immediately" : "Not set in this profile"}</dd></div>
              <div><dt>Shipping address</dt><dd>{profile.shipping_address_mode}</dd></div>
              <div><dt>Address source</dt><dd>{profile.address_override_mode}</dd></div>
              <div><dt>Locale</dt><dd>{profile.locale_code}</dd></div>
            </dl>
          </li>
        ))}
      </ul>
      <details>
        <summary>Redacted read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{result.receipt.receipt_sha256}</code></dd></div>
          <div><dt>Provider permission</dt><dd>{result.permission.provider_permission_state}</dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
          <div><dt>Provider writes attempted</dt><dd>{result.receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
        </dl>
      </details>
    </div>
  );
}

export default function PayPalPaymentExperienceProfilesReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalPaymentExperienceProfilesReadResult | null>(null);
  const sequence = useRef(createPayPalPaymentExperienceProfilesReadSequence());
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
    action();
    setBusy(false);
    setError("");
    setResult(null);
  }

  async function readProfiles() {
    if (readInFlight.current || consentToken !== consentGeneration.current || !confirmed || !scopeAcknowledged) return;
    readInFlight.current = true;
    consentGeneration.current += 1;
    setConfirmed(false);
    setScopeAcknowledged(false);
    setBusy(true);
    setError("");
    setResult(null);
    const loaded = await loadLatestPayPalPaymentExperienceProfilesRead(sequence.current, {
      confirmReadOnlyList: confirmed,
      acknowledgeScopeAlternatives: scopeAcknowledged,
    });
    readInFlight.current = false;
    if (!loaded) return;
    setBusy(false);
    if (loaded.kind === "ready") setResult(loaded.value);
    else setError(loaded.message);
  }

  return (
    <section className="bhg-paypal-payment-experience" aria-labelledby="bhg-paypal-payment-experience-title">
      <header className="bhg-paypal-payment-experience__header">
        <div><p className="bhg-paypal-payment-experience__eyebrow">F21 PAYPAL PORTFOLIO / READ ONLY</p><h2 id="bhg-paypal-payment-experience-title">Review checkout experience profiles</h2></div>
        <span className="bhg-paypal-payment-experience__badge">Synthetic rehearsal</span>
      </header>
      <p className="bhg-paypal-payment-experience__disclosure">This fixed local list uses deterministic synthetic fixtures only. It does not load credentials, contact PayPal, change provider state, or qualify account permission.</p>
      <div className="bhg-paypal-payment-experience__scope">
        <p><strong>Documented provider operation:</strong> <code>{PAYPAL_PAYMENT_EXPERIENCE_PROFILE_LIST_PROVIDER_OPERATION}</code></p>
        <p><strong>PayPal OpenAPI authorization alternatives:</strong></p>
        <ul>
          <li><code>{PAYPAL_PAYMENT_EXPERIENCE_PROFILE_SCOPE_ALTERNATIVES[0]}</code> — special privileged scope; available to internal clients only.</li>
          <li><code>{PAYPAL_PAYMENT_EXPERIENCE_PROFILE_SCOPE_ALTERNATIVES[1]}</code> — also covers real-time payment intents and profile management.</li>
        </ul>
        <p>These alternatives are broader than this read. The second includes sale, authorize, and order payment intents. BHG sends neither scope to PayPal in this synthetic preview.</p>
      </div>
      <label className="bhg-paypal-payment-experience__confirm"><input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => changeConsent(() => setConfirmed(event.target.checked))} /> I confirm this exact synthetic-only profile list.</label>
      <label className="bhg-paypal-payment-experience__confirm"><input type="checkbox" checked={scopeAcknowledged} disabled={busy} onChange={(event) => changeConsent(() => setScopeAcknowledged(event.target.checked))} /> I understand the documented scope alternatives can authorize broader payment and profile-management actions.</label>
      <button type="button" onClick={() => void readProfiles()} disabled={busy || !confirmed || !scopeAcknowledged}>{busy ? "Reading..." : "Read latest synthetic profile list"}</button>
      <p className="bhg-paypal-payment-experience__omissions"><strong>Omitted by design:</strong> profile names, brand labels, logo and return URLs, raw free text, merchant/customer contact information, credentials, and provider action links.</p>
      <p className="bhg-paypal-payment-experience__boundary">A profile with the “Pay Now” (COMMIT) action can configure a future checkout to process payment immediately. This panel only describes synthetic local fixtures; it cannot create, update, delete, or apply any profile.</p>
      {busy && <p role="status">Reading the local synthetic projection...</p>}
      {error && <p role="alert" className="bhg-paypal-payment-experience__error">{error}</p>}
      {result && <PayPalPaymentExperienceProfilesSummary result={result} />}
    </section>
  );
}
