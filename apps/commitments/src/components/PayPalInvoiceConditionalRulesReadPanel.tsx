import { useEffect, useRef, useState } from "react";
import "./paypal-invoice-conditional-rules-read.css";

export const PAYPAL_INVOICE_CONDITIONAL_RULES_READ_OPERATION = "paypal.invoice.conditional_rules.list.read";
export const PAYPAL_INVOICE_CONDITIONAL_RULES_READ_PROVIDER_OPERATION = "GET /v2/invoicing/invoices/{id}/conditional-rules";
export const PAYPAL_INVOICE_CONDITIONAL_RULES_READ_SCOPE = "https://uri.paypal.com/services/invoicing/invoices/read";
export const PAYPAL_INVOICE_CONDITIONAL_RULES_READ_ROUTE = "/api/v1/execution/paypal/invoices/conditional-rules/read";
export const PAYPAL_INVOICE_CONDITIONAL_RULES_READ_MAX_RULES = 10;
export const SYNTHETIC_CONDITIONAL_RULES_INVOICE_ID = "INV2-BHG1-SYN1-DEMO-0001";

export type SyntheticPayPalInvoiceConditionalRule = {
  reference: string;
  type: "EARLY_PAYMENT_DISCOUNT" | "AUTO_CANCEL";
  value_type?: "PERCENT" | "AMOUNT";
  value?: string;
  expiry_condition: "SEVEN_DAYS_AFTER_ISSUE_DATE" | "SPECIFIC_DATE";
  end_date?: string;
  created_at: string;
  updated_at: string;
};

export type SyntheticPayPalInvoiceConditionalRulesReadResult = {
  state: "known";
  synthetic_only: true;
  invoice_id: string;
  permission: {
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    access: "read_only";
    owner_confirmed: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  rules: SyntheticPayPalInvoiceConditionalRule[];
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    invoice_id: string;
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

export function buildSyntheticPayPalInvoiceConditionalRulesReadRequest(
  invoiceID: string,
  confirmSyntheticRead: boolean,
  acknowledgeScope: boolean,
) {
  if (!isInvoiceID(invoiceID)) throw new Error("Enter the exact synthetic invoice ID shown for this local example.");
  if (!confirmSyntheticRead) throw new Error("Confirm this exact synthetic invoice read before continuing.");
  if (!acknowledgeScope) throw new Error("Acknowledge the documented invoice-read scope before continuing.");
  return {
    invoice_id: invoiceID,
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: [PAYPAL_INVOICE_CONDITIONAL_RULES_READ_SCOPE],
  };
}

export function isSyntheticPayPalInvoiceConditionalRulesReadResult(
  value: unknown,
  expectedInvoiceID: string,
): value is SyntheticPayPalInvoiceConditionalRulesReadResult {
  if (!isObject(value) || !hasExactKeys(value, ["state", "synthetic_only", "invoice_id", "permission", "rules", "receipt"])) return false;
  const result = value as Partial<SyntheticPayPalInvoiceConditionalRulesReadResult>;
  if (result.state !== "known" || result.synthetic_only !== true || result.invoice_id !== expectedInvoiceID || !isInvoiceID(result.invoice_id)) return false;
  const permission = result.permission;
  const receipt = result.receipt;
  if (!isObject(permission) || !hasExactKeys(permission, ["operation", "provider_operation", "documented_oauth_scopes", "access", "owner_confirmed", "local_execution", "provider_permission_state"])) return false;
  if (
    permission.operation !== PAYPAL_INVOICE_CONDITIONAL_RULES_READ_OPERATION ||
    permission.provider_operation !== PAYPAL_INVOICE_CONDITIONAL_RULES_READ_PROVIDER_OPERATION ||
    !sameStrings(permission.documented_oauth_scopes, [PAYPAL_INVOICE_CONDITIONAL_RULES_READ_SCOPE]) ||
    permission.access !== "read_only" || permission.owner_confirmed !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified"
  ) return false;
  if (!Array.isArray(result.rules) || result.rules.length > PAYPAL_INVOICE_CONDITIONAL_RULES_READ_MAX_RULES) return false;
  const references = new Set<string>();
  for (const rule of result.rules) {
    if (!isConditionalRule(rule)) return false;
    if (references.has(rule.reference)) return false;
    references.add(rule.reference);
  }
  if (!isObject(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "documented_oauth_scopes",
    "invoice_id", "query_sha256", "result_sha256", "result_count", "provider", "synthetic_only", "read_only",
    "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^picrr_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSha256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_INVOICE_CONDITIONAL_RULES_READ_OPERATION &&
    receipt.provider_operation === PAYPAL_INVOICE_CONDITIONAL_RULES_READ_PROVIDER_OPERATION &&
    sameStrings(receipt.documented_oauth_scopes, [PAYPAL_INVOICE_CONDITIONAL_RULES_READ_SCOPE]) &&
    receipt.invoice_id === expectedInvoiceID && isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) &&
    receipt.result_count === result.rules.length && receipt.provider === "deterministic_synthetic_fake" &&
    receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalInvoiceConditionalRulesRead(
  invoiceID: string,
  confirmSyntheticRead: boolean,
  acknowledgeScope: boolean,
  options: FetchOptions = {},
): Promise<SyntheticPayPalInvoiceConditionalRulesReadResult> {
  const body = buildSyntheticPayPalInvoiceConditionalRulesReadRequest(invoiceID, confirmSyntheticRead, acknowledgeScope);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher(PAYPAL_INVOICE_CONDITIONAL_RULES_READ_ROUTE, {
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
    throw new Error("The conditional-rules response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) {
    throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  }
  if (!isSyntheticPayPalInvoiceConditionalRulesReadResult(payload, invoiceID)) {
    throw new Error("The conditional-rules response did not match the exact confirmed invoice and read scope; current state is UNKNOWN.");
  }
  return payload;
}

export function createPayPalInvoiceConditionalRulesReadSequence(): ReadSequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalInvoiceConditionalRulesRead(
  sequence: ReadSequence,
  invoiceID: string,
  confirmSyntheticRead: boolean,
  acknowledgeScope: boolean,
  options: FetchOptions = {},
): Promise<{ kind: "ready"; value: SyntheticPayPalInvoiceConditionalRulesReadResult } | { kind: "unknown"; message: string } | null> {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalInvoiceConditionalRulesRead(invoiceID, confirmSyntheticRead, acknowledgeScope, options);
    return sequence.isCurrent(token) ? { kind: "ready", value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return { kind: "unknown", message: cause instanceof Error ? cause.message : "The read failed; current state is UNKNOWN." };
  }
}

function isConditionalRule(value: unknown): value is SyntheticPayPalInvoiceConditionalRule {
  if (!isObject(value)) return false;
  const allowed = ["reference", "type", "value_type", "value", "expiry_condition", "end_date", "created_at", "updated_at"];
  if (Object.keys(value).some((key) => !allowed.includes(key))) return false;
  if (typeof value.reference !== "string" || !/^crr_[a-f0-9]{16}$/.test(value.reference)) return false;
  if (value.type !== "EARLY_PAYMENT_DISCOUNT" && value.type !== "AUTO_CANCEL") return false;
  if (value.expiry_condition !== "SEVEN_DAYS_AFTER_ISSUE_DATE" && value.expiry_condition !== "SPECIFIC_DATE") return false;
  if (!isTimestamp(value.created_at) || !isTimestamp(value.updated_at)) return false;
  if (value.end_date !== undefined && !isDateOnly(value.end_date)) return false;
  if (value.expiry_condition === "SPECIFIC_DATE" && !isDateOnly(value.end_date)) return false;
  if (value.type === "AUTO_CANCEL") return value.value_type === undefined && value.value === undefined;
  if ((value.value_type !== "PERCENT" && value.value_type !== "AMOUNT") || typeof value.value !== "string" || !/^(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$/.test(value.value)) return false;
  const parsed = Number(value.value);
  if (!Number.isFinite(parsed) || parsed <= 0 || parsed > 1000000000) return false;
  return value.value_type !== "PERCENT" || parsed <= 100;
}

function isObject(value: unknown): value is Record<string, any> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isInvoiceID(value: unknown): value is string {
  return typeof value === "string" && /^INV2-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$/.test(value);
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

export function PayPalInvoiceConditionalRulesReadSummary({ result }: { result: SyntheticPayPalInvoiceConditionalRulesReadResult }) {
  return (
    <div className="bhg-paypal-conditional-rules__result" aria-label="Synthetic invoice conditional rules">
      <header><strong>Deterministic synthetic rules</strong><span>{result.rules.length} rule{result.rules.length === 1 ? "" : "s"}</span></header>
      <p>Invoice <code>{result.invoice_id}</code> · This local sample does not contact PayPal.</p>
      {result.rules.length === 0 ? <p>No rules are present for this synthetic invoice example.</p> : (
        <div className="bhg-paypal-conditional-rules__rows">
          {result.rules.map((rule) => (
            <article key={rule.reference}>
              <div><strong>{rule.type.replaceAll("_", " ")}</strong><code>{rule.reference}</code></div>
              {rule.value_type && rule.value && <p>Value: {rule.value}{rule.value_type === "PERCENT" ? "%" : " amount (currency not shown)"}.</p>}
              <p>Expires: {rule.expiry_condition.replaceAll("_", " ")}{rule.end_date ? ` · ${rule.end_date}` : ""}.</p>
              <p>Updated {rule.updated_at}.</p>
              {rule.type === "AUTO_CANCEL" && <p className="bhg-paypal-conditional-rules__effect">This rule describes an invoice cancellation condition. This panel only reads it and does not create or change it.</p>}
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

export default function PayPalInvoiceConditionalRulesReadPanel() {
  const [invoiceID, setInvoiceID] = useState(SYNTHETIC_CONDITIONAL_RULES_INVOICE_ID);
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalInvoiceConditionalRulesReadResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const sequence = useRef(createPayPalInvoiceConditionalRulesReadSequence());
  const readInFlight = useRef(false);
  const consentGeneration = useRef(0);
  const consentToken = consentGeneration.current;

  useEffect(() => () => {
    sequence.current.dispose();
    readInFlight.current = false;
    consentGeneration.current += 1;
  }, []);

  function changeQuery(action: () => void, resetConsent = false) {
    if (readInFlight.current || consentToken !== consentGeneration.current) return;
    sequence.current.invalidate();
    consentGeneration.current += 1;
    action();
    if (resetConsent) {
      setConfirmed(false);
      setScopeAcknowledged(false);
    }
    setResult(null);
    setError("");
    setBusy(false);
  }

  async function runRead() {
    if (readInFlight.current || consentToken !== consentGeneration.current ||
      !confirmed || !scopeAcknowledged || !isInvoiceID(invoiceID)) return;
    readInFlight.current = true;
    consentGeneration.current += 1;
    setConfirmed(false);
    setScopeAcknowledged(false);
    setResult(null);
    setError("");
    setBusy(true);
    const loaded = await loadLatestPayPalInvoiceConditionalRulesRead(sequence.current, invoiceID, confirmed, scopeAcknowledged);
    readInFlight.current = false;
    if (!loaded) return;
    setBusy(false);
    if (loaded.kind === "ready") setResult(loaded.value);
    else setError(loaded.message);
  }

  return (
    <section className="bhg-paypal-conditional-rules" aria-labelledby="bhg-paypal-conditional-rules-title">
      <header className="bhg-paypal-conditional-rules__header">
        <div><p className="bhg-paypal-conditional-rules__eyebrow">INVOICING · READ ONLY</p><h2 id="bhg-paypal-conditional-rules-title">Invoice conditional rules</h2></div>
        <span className="bhg-paypal-conditional-rules__badge">Synthetic rehearsal</span>
      </header>
      <p className="bhg-paypal-conditional-rules__disclosure">This local sample shows invoice-specific rules such as early-payment discounts or automatic cancellation. It uses no PayPal credentials, does not contact PayPal, makes no external provider request, and stores no data. A live read remains unavailable until account permission is independently qualified.</p>
      <p className="bhg-paypal-conditional-rules__scope"><strong>Documented provider operation:</strong> {PAYPAL_INVOICE_CONDITIONAL_RULES_READ_PROVIDER_OPERATION}<br />Required scope: <code>{PAYPAL_INVOICE_CONDITIONAL_RULES_READ_SCOPE}</code></p>
      <form className="bhg-paypal-conditional-rules__form" onSubmit={(event) => { event.preventDefault(); void runRead(); }}>
        <label>Exact synthetic invoice ID
          <input value={invoiceID} maxLength={24} spellCheck={false} disabled={busy} onChange={(event) => changeQuery(() => setInvoiceID(event.target.value), true)} aria-describedby="bhg-paypal-conditional-rules-id-help" />
        </label>
        <small id="bhg-paypal-conditional-rules-id-help">Use only synthetic IDs in this rehearsal. Example: {SYNTHETIC_CONDITIONAL_RULES_INVOICE_ID}.</small>
        <label className="bhg-paypal-conditional-rules__confirm"><input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => changeQuery(() => setConfirmed(event.target.checked))} /> I confirm a local synthetic read for this exact invoice ID.</label>
        <label className="bhg-paypal-conditional-rules__confirm"><input type="checkbox" checked={scopeAcknowledged} disabled={busy} onChange={(event) => changeQuery(() => setScopeAcknowledged(event.target.checked))} /> I acknowledge the documented invoice-read scope above.</label>
        <button type="submit" disabled={busy || !confirmed || !scopeAcknowledged || !isInvoiceID(invoiceID)}>{busy ? "Reading synthetic example…" : "Review synthetic rules"}</button>
      </form>
      <p className="bhg-paypal-conditional-rules__boundary">Rules may affect invoice outcomes when used by PayPal. This component is a local read rehearsal only; there are no create, update, or delete actions here.</p>
      {busy && <p role="status">Loading local synthetic rules…</p>}
      {error && <p role="alert" className="bhg-paypal-conditional-rules__error">{error}</p>}
      {result && <PayPalInvoiceConditionalRulesReadSummary result={result} />}
    </section>
  );
}
