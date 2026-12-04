import { useEffect, useRef, useState } from "react";
import "./paypal-invoice-conditional-rule-detail-read.css";

export const PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_OPERATION = "paypal.invoice.conditional_rule.detail.read";
export const PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_PROVIDER_OPERATION = "GET /v2/invoicing/invoices/{id}/conditional-rules/{conditional_rule_id}";
export const PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_SCOPES = [
  "https://uri.paypal.com/services/invoicing/invoices/read",
] as const;
export const PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_ROUTE = "/api/v1/execution/paypal/invoices/conditional-rules/detail/read";
export const SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_INVOICE_ID = "INV2-BHG1-SYN1-DEMO-0001";
export const SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_RULE_ID = "CR-11FF-A725-27C6999C-A699-33CD614E75ED";

export type SyntheticPayPalInvoiceConditionalRuleDetail = {
  reference: string;
  type: "EARLY_PAYMENT_DISCOUNT" | "AUTO_CANCEL";
  value_type?: "PERCENT" | "AMOUNT";
  value?: string;
  expiry_condition: "SEVEN_DAYS_AFTER_ISSUE_DATE" | "SPECIFIC_DATE";
  end_date?: string;
  created_at: string;
  updated_at: string;
};

export type SyntheticPayPalInvoiceConditionalRuleDetailReadResult = {
  state: "known";
  synthetic_only: true;
  invoice_id: string;
  conditional_rule_id: string;
  permission: {
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    access: "read_only";
    owner_confirmed: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  rule: SyntheticPayPalInvoiceConditionalRuleDetail;
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    invoice_id: string;
    conditional_rule_id: string;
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

export function buildSyntheticPayPalInvoiceConditionalRuleDetailReadRequest(
  confirmSyntheticRead: boolean,
  invoiceID: string,
  conditionalRuleID: string,
  acknowledgeScope: boolean,
) {
  if (!confirmSyntheticRead) throw new Error("Confirm this exact synthetic conditional-rule read before continuing.");
  if (invoiceID !== SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_INVOICE_ID || conditionalRuleID !== SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_RULE_ID) {
    throw new Error("Select the exact fixed synthetic invoice and conditional-rule IDs.");
  }
  if (!acknowledgeScope) throw new Error("Acknowledge the documented invoice-read scope before continuing.");
  return {
    invoice_id: SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_INVOICE_ID,
    conditional_rule_id: SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_RULE_ID,
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: [...PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_SCOPES],
  };
}

export function isSyntheticPayPalInvoiceConditionalRuleDetailReadResult(
  value: unknown,
): value is SyntheticPayPalInvoiceConditionalRuleDetailReadResult {
  if (!isObject(value) || !hasExactKeys(value, ["state", "synthetic_only", "invoice_id", "conditional_rule_id", "permission", "rule", "receipt"])) return false;
  const result = value as Partial<SyntheticPayPalInvoiceConditionalRuleDetailReadResult>;
  if (result.state !== "known" || result.synthetic_only !== true ||
    result.invoice_id !== SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_INVOICE_ID ||
    result.conditional_rule_id !== SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_RULE_ID) return false;
  const permission = result.permission;
  if (!isObject(permission) || !hasExactKeys(permission, ["operation", "provider_operation", "documented_oauth_scopes", "access", "owner_confirmed", "local_execution", "provider_permission_state"])) return false;
  if (permission.operation !== PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_OPERATION ||
    permission.provider_operation !== PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_PROVIDER_OPERATION ||
    !sameStrings(permission.documented_oauth_scopes, PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_SCOPES) ||
    permission.access !== "read_only" || permission.owner_confirmed !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified") return false;
  if (!isConditionalRule(result.rule)) return false;
  const receipt = result.receipt;
  if (!isObject(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "documented_oauth_scopes",
    "invoice_id", "conditional_rule_id", "query_sha256", "result_sha256", "provider", "synthetic_only", "read_only",
    "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^picrd_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSha256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_OPERATION &&
    receipt.provider_operation === PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_PROVIDER_OPERATION &&
    sameStrings(receipt.documented_oauth_scopes, PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_SCOPES) &&
    receipt.invoice_id === SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_INVOICE_ID &&
    receipt.conditional_rule_id === SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_RULE_ID &&
    isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) &&
    receipt.provider === "deterministic_synthetic_fake" && receipt.synthetic_only === true && receipt.read_only === true &&
    receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalInvoiceConditionalRuleDetailRead(
  confirmSyntheticRead: boolean,
  invoiceID: string,
  conditionalRuleID: string,
  acknowledgeScope: boolean,
  options: FetchOptions = {},
): Promise<SyntheticPayPalInvoiceConditionalRuleDetailReadResult> {
  const body = buildSyntheticPayPalInvoiceConditionalRuleDetailReadRequest(confirmSyntheticRead, invoiceID, conditionalRuleID, acknowledgeScope);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher(PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_ROUTE, {
    method: "POST", credentials: "same-origin", cache: "no-store",
    headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The conditional-rule detail response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  if (!isSyntheticPayPalInvoiceConditionalRuleDetailReadResult(payload)) {
    throw new Error("The response did not match the exact synthetic invoice/rule pair and scope; current state is UNKNOWN.");
  }
  return payload;
}

export function createPayPalInvoiceConditionalRuleDetailReadSequence(): ReadSequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalInvoiceConditionalRuleDetailRead(
  sequence: ReadSequence,
  confirmSyntheticRead: boolean,
  invoiceID: string,
  conditionalRuleID: string,
  acknowledgeScope: boolean,
  options: FetchOptions = {},
): Promise<{ kind: "ready"; value: SyntheticPayPalInvoiceConditionalRuleDetailReadResult } | { kind: "unknown"; message: string } | null> {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalInvoiceConditionalRuleDetailRead(confirmSyntheticRead, invoiceID, conditionalRuleID, acknowledgeScope, options);
    return sequence.isCurrent(token) ? { kind: "ready", value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return { kind: "unknown", message: cause instanceof Error ? cause.message : "The conditional-rule detail read failed; current state is UNKNOWN." };
  }
}

function isConditionalRule(value: unknown): value is SyntheticPayPalInvoiceConditionalRuleDetail {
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
  const numeric = Number(value.value);
  return Number.isFinite(numeric) && numeric > 0 && numeric <= 1000000000 && (value.value_type !== "PERCENT" || numeric <= 100);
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

export function PayPalInvoiceConditionalRuleDetailSummary({ result }: { result: SyntheticPayPalInvoiceConditionalRuleDetailReadResult }) {
  return (
    <div className="bhg-paypal-invoice-rule-detail__result" aria-label="Synthetic invoice conditional-rule detail">
      <header><strong>Exact synthetic rule detail</strong><span>{result.rule.type.replaceAll("_", " ")}</span></header>
      <dl>
        <div><dt>Invoice</dt><dd><code>{result.invoice_id}</code></dd></div>
        <div><dt>Conditional rule ID</dt><dd><code>{result.conditional_rule_id}</code></dd></div>
        <div><dt>Rule value</dt><dd>{result.rule.value}{result.rule.value_type === "PERCENT" ? "%" : result.rule.value_type ? ` (${result.rule.value_type})` : ""}</dd></div>
        <div><dt>Expiry condition</dt><dd>{result.rule.expiry_condition.replaceAll("_", " ")}{result.rule.end_date ? ` (${result.rule.end_date})` : ""}</dd></div>
        <div><dt>Created / updated</dt><dd>{result.rule.created_at} / {result.rule.updated_at}</dd></div>
      </dl>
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

export default function PayPalInvoiceConditionalRuleDetailReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalInvoiceConditionalRuleDetailReadResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const sequence = useRef(createPayPalInvoiceConditionalRuleDetailReadSequence());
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
    if (requestInFlight.current || !confirmed || !scopeAcknowledged) return;
    requestInFlight.current = true;
    const requestToken = ++requestGeneration.current;
    setBusy(true);
    setResult(null);
    setError("");
    setConfirmed(false);
    setScopeAcknowledged(false);
    const outcome = await loadLatestPayPalInvoiceConditionalRuleDetailRead(
      sequence.current, confirmed, SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_INVOICE_ID,
      SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_RULE_ID, scopeAcknowledged,
    );
    if (requestToken !== requestGeneration.current) return;
    requestInFlight.current = false;
    if (!outcome) return;
    setBusy(false);
    if (outcome.kind === "ready") setResult(outcome.value);
    else setError(outcome.message);
  }

  return (
    <section className="bhg-paypal-invoice-rule-detail" aria-labelledby="bhg-paypal-invoice-rule-detail-title">
      <header className="bhg-paypal-invoice-rule-detail__header">
        <div><p className="bhg-paypal-invoice-rule-detail__eyebrow">PAYPAL · INVOICING</p><h2 id="bhg-paypal-invoice-rule-detail-title">Invoice conditional-rule detail</h2></div>
        <span className="bhg-paypal-invoice-rule-detail__badge">Synthetic · read only</span>
      </header>
      <p className="bhg-paypal-invoice-rule-detail__disclosure">This local example uses a deterministic synthetic fixture. It does not contact PayPal, use credentials, or send provider writes.</p>
      <p className="bhg-paypal-invoice-rule-detail__boundary">The route is intended to sit behind BHG owner verification. The provider permission remains not qualified; invoice sending, payment recording, and rule mutations are unavailable here.</p>
      <p className="bhg-paypal-invoice-rule-detail__scope"><strong>Documented provider operation:</strong> <code>{PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_PROVIDER_OPERATION}</code><br /><strong>Required OAuth scope:</strong> <code>{PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_READ_SCOPES[0]}</code></p>
      <p className="bhg-paypal-invoice-rule-detail__ids">Exact synthetic invoice ID: <code>{SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_INVOICE_ID}</code><br />Exact synthetic conditional-rule ID: <code>{SYNTHETIC_PAYPAL_INVOICE_CONDITIONAL_RULE_DETAIL_RULE_ID}</code></p>
      <p className="bhg-paypal-invoice-rule-detail__scope-warning">The scope above permits invoice reads. Acknowledging it here is local synthetic consent only and does not prove that a connected PayPal account has this permission.</p>
      <div className="bhg-paypal-invoice-rule-detail__form">
        <label className="bhg-paypal-invoice-rule-detail__confirm"><input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => changeConsent(() => setConfirmed(event.currentTarget.checked))} />I confirm reading this exact local synthetic invoice and rule.</label>
        <label className="bhg-paypal-invoice-rule-detail__confirm"><input type="checkbox" checked={scopeAcknowledged} disabled={busy} onChange={(event) => changeConsent(() => setScopeAcknowledged(event.currentTarget.checked))} />I acknowledge the documented invoice-read scope.</label>
        <button type="button" disabled={!confirmed || !scopeAcknowledged || busy} onClick={() => void read()}>{busy ? "Reading..." : "Read exact rule detail"}</button>
      </div>
      {error && <p role="alert" className="bhg-paypal-invoice-rule-detail__error">{error}</p>}
      {result && <PayPalInvoiceConditionalRuleDetailSummary result={result} />}
    </section>
  );
}
