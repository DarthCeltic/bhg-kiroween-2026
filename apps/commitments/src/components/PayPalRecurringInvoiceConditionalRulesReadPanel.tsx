import { useEffect, useRef, useState } from "react";
import "./paypal-recurring-invoice-conditional-rules-read.css";

export const PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_OPERATION = "paypal.invoice.recurring.conditional_rules.list.read";
export const PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_PROVIDER_OPERATION = "GET /v2/invoicing/recurring-invoices/{id}/conditional-rules";
export const PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_SCOPES = [
  "https://uri.paypal.com/services/invoicing/invoices/read",
  "https://uri.paypal.com/services/invoicing/internal",
  "https://uri.paypal.com/services/invoicing",
] as const;
export const PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_ROUTE = "/api/v1/execution/paypal/recurring-invoices/conditional-rules/read";
export const SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULES_SERIES_ID = "RI-BHG1SYNTHETIC0001";
export const PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_MAX_RESULTS = 10;

export type SyntheticPayPalRecurringInvoiceConditionalRule = {
  reference: string;
  type: "EARLY_PAYMENT_DISCOUNT" | "AUTO_CANCEL";
  value_type?: "PERCENT" | "AMOUNT";
  value?: string;
  expiry_condition: "SEVEN_DAYS_AFTER_ISSUE_DATE" | "SPECIFIC_DATE";
  end_date?: string;
  created_at: string;
  updated_at: string;
};

export type SyntheticPayPalRecurringInvoiceConditionalRulesReadResult = {
  state: "known";
  synthetic_only: true;
  series_id: string;
  permission: {
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    access: "read_only";
    owner_confirmed: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  rules: SyntheticPayPalRecurringInvoiceConditionalRule[];
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    series_id: string;
    query_sha256: string;
    result_sha256: string;
    result_count: number;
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

export function buildSyntheticPayPalRecurringInvoiceConditionalRulesReadRequest(confirmSyntheticRead: boolean, acknowledgeScopes: boolean) {
  if (!confirmSyntheticRead) throw new Error("Confirm this exact synthetic recurring-series rule read before continuing.");
  if (!acknowledgeScopes) throw new Error("Acknowledge all three documented scopes, including the legacy invoicing scope.");
  return {
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: [...PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_SCOPES],
  };
}

export function isSyntheticPayPalRecurringInvoiceConditionalRulesReadResult(
  value: unknown,
): value is SyntheticPayPalRecurringInvoiceConditionalRulesReadResult {
  if (!isObject(value) || !hasExactKeys(value, ["state", "synthetic_only", "series_id", "permission", "rules", "receipt"])) return false;
  const result = value as Partial<SyntheticPayPalRecurringInvoiceConditionalRulesReadResult>;
  if (result.state !== "known" || result.synthetic_only !== true || result.series_id !== SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULES_SERIES_ID) return false;
  const permission = result.permission;
  if (!isObject(permission) || !hasExactKeys(permission, ["operation", "provider_operation", "documented_oauth_scopes", "access", "owner_confirmed", "local_execution", "provider_permission_state"])) return false;
  if (
    permission.operation !== PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_OPERATION ||
    permission.provider_operation !== PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_PROVIDER_OPERATION ||
    !sameStrings(permission.documented_oauth_scopes, PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_SCOPES) ||
    permission.access !== "read_only" || permission.owner_confirmed !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified"
  ) return false;
  if (!Array.isArray(result.rules) || result.rules.length > PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_MAX_RESULTS) return false;
  const references = new Set<string>();
  for (const rule of result.rules) {
    if (!isConditionalRule(rule) || references.has(rule.reference)) return false;
    references.add(rule.reference);
  }
  const receipt = result.receipt;
  if (!isObject(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "documented_oauth_scopes",
    "series_id", "query_sha256", "result_sha256", "result_count", "provider", "synthetic_only", "read_only",
    "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^prcrr_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSha256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_OPERATION &&
    receipt.provider_operation === PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_PROVIDER_OPERATION &&
    sameStrings(receipt.documented_oauth_scopes, PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_SCOPES) &&
    receipt.series_id === SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULES_SERIES_ID &&
    isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) && receipt.result_count === result.rules.length &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalRecurringInvoiceConditionalRulesRead(
  confirmSyntheticRead: boolean,
  acknowledgeScopes: boolean,
  options: FetchOptions = {},
): Promise<SyntheticPayPalRecurringInvoiceConditionalRulesReadResult> {
  const body = buildSyntheticPayPalRecurringInvoiceConditionalRulesReadRequest(confirmSyntheticRead, acknowledgeScopes);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher(PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_ROUTE, {
    method: "POST",
    credentials: "same-origin",
    cache: "no-store",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The recurring conditional-rules response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) {
    throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  }
  if (!isSyntheticPayPalRecurringInvoiceConditionalRulesReadResult(payload)) {
    throw new Error("The recurring conditional-rules response did not match the fixed synthetic series and scope set; current state is UNKNOWN.");
  }
  return payload;
}

export function createPayPalRecurringInvoiceConditionalRulesReadSequence(): ReadSequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalRecurringInvoiceConditionalRulesRead(
  sequence: ReadSequence,
  confirmSyntheticRead: boolean,
  acknowledgeScopes: boolean,
  options: FetchOptions = {},
): Promise<{ kind: "ready"; value: SyntheticPayPalRecurringInvoiceConditionalRulesReadResult } | { kind: "unknown"; message: string } | null> {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalRecurringInvoiceConditionalRulesRead(confirmSyntheticRead, acknowledgeScopes, options);
    return sequence.isCurrent(token) ? { kind: "ready", value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return { kind: "unknown", message: cause instanceof Error ? cause.message : "The recurring rule read failed; current state is UNKNOWN." };
  }
}

function isConditionalRule(value: unknown): value is SyntheticPayPalRecurringInvoiceConditionalRule {
  if (!isObject(value)) return false;
  const allowed = ["reference", "type", "value_type", "value", "expiry_condition", "end_date", "created_at", "updated_at"];
  if (Object.keys(value).some((key) => !allowed.includes(key))) return false;
  if (typeof value.reference !== "string" || !/^rrcr_[a-f0-9]{16}$/.test(value.reference)) return false;
  if (value.type !== "EARLY_PAYMENT_DISCOUNT" && value.type !== "AUTO_CANCEL") return false;
  if (value.expiry_condition !== "SEVEN_DAYS_AFTER_ISSUE_DATE" && value.expiry_condition !== "SPECIFIC_DATE") return false;
  if (!isTimestamp(value.created_at) || !isTimestamp(value.updated_at)) return false;
  if (value.end_date !== undefined && !isDateOnly(value.end_date)) return false;
  if (value.expiry_condition === "SPECIFIC_DATE" && !isDateOnly(value.end_date)) return false;
  if (value.type === "AUTO_CANCEL") return value.value_type === undefined && value.value === undefined;
  if ((value.value_type !== "PERCENT" && value.value_type !== "AMOUNT") || typeof value.value !== "string" || !/^(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$/.test(value.value)) return false;
  const numeric = Number(value.value);
  if (!Number.isFinite(numeric) || numeric <= 0 || numeric > 1000000000) return false;
  return value.value_type !== "PERCENT" || numeric <= 100;
}

function isObject(value: unknown): value is Record<string, any> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isDateOnly(value: unknown): value is string {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

function isTimestamp(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) && Number.isFinite(Date.parse(value));
}

function sameStrings(got: unknown, expected: readonly string[]): boolean {
  return Array.isArray(got) && got.length === expected.length && expected.every((value, index) => got[index] === value);
}

function hasExactKeys(value: object, expected: string[]): boolean {
  const keys = Object.keys(value).sort();
  const expectedKeys = [...expected].sort();
  return keys.length === expectedKeys.length && keys.every((key, index) => key === expectedKeys[index]);
}

function isSha256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

export function PayPalRecurringInvoiceConditionalRulesSummary({ result }: { result: SyntheticPayPalRecurringInvoiceConditionalRulesReadResult }) {
  return (
    <div className="bhg-paypal-recurring-rules__result" aria-label="Synthetic recurring invoice conditional rules">
      <header><strong>Deterministic synthetic rules</strong><span>{result.rules.length} rule{result.rules.length === 1 ? "" : "s"}</span></header>
      <p>Fixed example series <code>{result.series_id}</code>.</p>
      {result.rules.length === 0 ? <p>No rules are present for this synthetic series example.</p> : (
        <div className="bhg-paypal-recurring-rules__rows">
          {result.rules.map((rule) => (
            <article key={rule.reference}>
              <div><strong>{rule.type.replaceAll("_", " ")}</strong><code>{rule.reference}</code></div>
              {rule.value_type && rule.value && <p>Value: {rule.value}{rule.value_type === "PERCENT" ? "%" : " amount (currency not shown)"}.</p>}
              <p>Expires: {rule.expiry_condition.replaceAll("_", " ")}{rule.end_date ? ` · ${rule.end_date}` : ""}.</p>
              <p>Updated {rule.updated_at}.</p>
              {rule.type === "AUTO_CANCEL" && <p className="bhg-paypal-recurring-rules__effect">This rule describes a recurring-series cancellation condition. This panel only reads it.</p>}
            </article>
          ))}
        </div>
      )}
      <details>
        <summary>Redacted read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Query digest</dt><dd><code>{result.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{result.receipt.receipt_sha256}</code></dd></div>
          <div><dt>Provider permission</dt><dd>{result.permission.provider_permission_state}</dd></div>
          <div><dt>Provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
      </details>
    </div>
  );
}

export default function PayPalRecurringInvoiceConditionalRulesReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopesAcknowledged, setScopesAcknowledged] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalRecurringInvoiceConditionalRulesReadResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const sequence = useRef(createPayPalRecurringInvoiceConditionalRulesReadSequence());
  const readInFlight = useRef(false);
  const consentGeneration = useRef(0);
  const consentToken = consentGeneration.current;

  useEffect(() => () => {
    sequence.current.dispose();
    readInFlight.current = false;
    consentGeneration.current += 1;
  }, []);

  function changeConsent(action: () => void) {
    if (readInFlight.current || consentToken !== consentGeneration.current) return;
    sequence.current.invalidate();
    consentGeneration.current += 1;
    action();
    setResult(null);
    setError("");
    setBusy(false);
  }

  async function runRead() {
    if (readInFlight.current || consentToken !== consentGeneration.current || !confirmed || !scopesAcknowledged) return;
    readInFlight.current = true;
    consentGeneration.current += 1;
    setConfirmed(false);
    setScopesAcknowledged(false);
    setResult(null);
    setError("");
    setBusy(true);
    const loaded = await loadLatestPayPalRecurringInvoiceConditionalRulesRead(sequence.current, confirmed, scopesAcknowledged);
    readInFlight.current = false;
    if (!loaded) return;
    setBusy(false);
    if (loaded.kind === "ready") setResult(loaded.value);
    else setError(loaded.message);
  }

  return (
    <section className="bhg-paypal-recurring-rules" aria-labelledby="bhg-paypal-recurring-rules-title">
      <header className="bhg-paypal-recurring-rules__header">
        <div><p className="bhg-paypal-recurring-rules__eyebrow">INVOICING · READ ONLY</p><h2 id="bhg-paypal-recurring-rules-title">Recurring-series conditional rules</h2></div>
        <span className="bhg-paypal-recurring-rules__badge">Synthetic rehearsal</span>
      </header>
      <p className="bhg-paypal-recurring-rules__disclosure">This fixed local sample previews early-payment discount and auto-cancel rules. It uses no credentials, does not contact PayPal, makes no network/provider request, and stores no data. Live permission remains unqualified.</p>
      <p className="bhg-paypal-recurring-rules__scope"><strong>Documented provider operation:</strong> {PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_PROVIDER_OPERATION}<br /><strong>Exact documented scopes:</strong><br />{PAYPAL_RECURRING_INVOICE_CONDITIONAL_RULES_READ_SCOPES.map((scope) => <code key={scope}>{scope}<br /></code>)}</p>
      <p className="bhg-paypal-recurring-rules__scope-warning"><strong>Scope note:</strong> `invoices/readwrite` is write-capable; `invoicing/internal` is an internal-client scope; the third `invoicing` scope is a legacy V1 scope retained for V2 backward compatibility. This local acknowledgement grants none of them.</p>
      <form className="bhg-paypal-recurring-rules__form" onSubmit={(event) => { event.preventDefault(); void runRead(); }}>
        <p>Fixed synthetic series ID: <code>{SYNTHETIC_RECURRING_INVOICE_CONDITIONAL_RULES_SERIES_ID}</code></p>
        <label className="bhg-paypal-recurring-rules__confirm"><input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => changeConsent(() => setConfirmed(event.target.checked))} /> I confirm this local read of the fixed synthetic series.</label>
        <label className="bhg-paypal-recurring-rules__confirm"><input type="checkbox" checked={scopesAcknowledged} disabled={busy} onChange={(event) => changeConsent(() => setScopesAcknowledged(event.target.checked))} /> I acknowledge the exact three-scope set above, including the legacy scope.</label>
        <button type="submit" disabled={busy || !confirmed || !scopesAcknowledged}>{busy ? "Reading synthetic example…" : "Review synthetic rules"}</button>
      </form>
      <p className="bhg-paypal-recurring-rules__boundary">This panel has no create, update, or delete action. Rule visibility is synthetic only; it does not qualify account access or authorize recurring billing changes.</p>
      {busy && <p role="status">Loading local synthetic rules…</p>}
      {error && <p role="alert" className="bhg-paypal-recurring-rules__error">{error}</p>}
      {result && <PayPalRecurringInvoiceConditionalRulesSummary result={result} />}
    </section>
  );
}
