import { useEffect, useRef, useState } from "react";
import "./paypal-invoice-template-detail-read.css";

export const PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_OPERATION = "paypal.invoice.template.detail.read";
export const PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_PROVIDER_OPERATION = "GET /v2/invoicing/templates/{template_id}";
export const PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_SCOPE = "https://uri.paypal.com/services/invoicing/invoices/read";
export const PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_ROUTE = "/api/v1/execution/paypal/invoice-templates/detail/read";
export const SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID = "TEMP-BHG2026SYNTH00001";

export type SyntheticPayPalInvoiceTemplateDetailProjection = {
  default_template: boolean;
  currency_code: string;
  payment_term: string;
  allow_tip: boolean;
  tax_inclusive: boolean;
  tax_calculated_after_discount: boolean;
  allow_partial_payment: boolean;
  show_additional_item_fields: boolean;
};

export type SyntheticPayPalInvoiceTemplateDetailReadResult = {
  state: "known";
  synthetic_only: true;
  template_id: string;
  permission: {
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    access: "read_only";
    owner_confirmed: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  template: SyntheticPayPalInvoiceTemplateDetailProjection;
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    template_id: string;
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

export function buildSyntheticPayPalInvoiceTemplateDetailReadRequest(templateID: string, confirmExactRead: boolean, acknowledgeScope: boolean) {
  if (templateID !== SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID) throw new Error("Select the exact fixed synthetic template ID.");
  if (!confirmExactRead) throw new Error("Confirm this exact synthetic template detail read before continuing.");
  if (!acknowledgeScope) throw new Error("Acknowledge the exact invoice-read scope before continuing.");
  return { template_id: SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID, confirm_exact_read: true, acknowledge_exact_scope: true };
}

export function isSyntheticPayPalInvoiceTemplateDetailReadResult(value: unknown): value is SyntheticPayPalInvoiceTemplateDetailReadResult {
  if (!isObject(value) || !hasExactKeys(value, ["state", "synthetic_only", "template_id", "permission", "template", "receipt"])) return false;
  const result = value as Partial<SyntheticPayPalInvoiceTemplateDetailReadResult>;
  if (result.state !== "known" || result.synthetic_only !== true || result.template_id !== SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID) return false;
  const permission = result.permission;
  if (!isObject(permission) || !hasExactKeys(permission, ["operation", "provider_operation", "exact_oauth_scope", "access", "owner_confirmed", "local_execution", "provider_permission_state"])) return false;
  if (permission.operation !== PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_OPERATION ||
    permission.provider_operation !== PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_SCOPE || permission.access !== "read_only" ||
    permission.owner_confirmed !== true || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") return false;
  if (!isTemplateProjection(result.template)) return false;
  const receipt = result.receipt;
  if (!isObject(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope", "template_id",
    "query_sha256", "result_sha256", "provider", "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^ptdr_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSha256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_OPERATION && receipt.provider_operation === PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_PROVIDER_OPERATION &&
    receipt.exact_oauth_scope === PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_SCOPE && receipt.template_id === SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID &&
    isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) && receipt.provider === "deterministic_synthetic_fake" &&
    receipt.synthetic_only === true && receipt.read_only === true && receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalInvoiceTemplateDetailRead(templateID: string, confirmExactRead: boolean, acknowledgeScope: boolean, options: FetchOptions = {}) {
  const body = buildSyntheticPayPalInvoiceTemplateDetailReadRequest(templateID, confirmExactRead, acknowledgeScope);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher(PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_ROUTE, {
    method: "POST", credentials: "same-origin", cache: "no-store",
    headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The invoice-template detail response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  if (!isSyntheticPayPalInvoiceTemplateDetailReadResult(payload)) {
    throw new Error("The response did not match the exact synthetic template ID, read scope, and redacted projection; current state is UNKNOWN.");
  }
  return payload;
}

export function createPayPalInvoiceTemplateDetailReadSequence(): ReadSequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalInvoiceTemplateDetailRead(sequence: ReadSequence, templateID: string, confirm: boolean, acknowledge: boolean, options: FetchOptions = {}) {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalInvoiceTemplateDetailRead(templateID, confirm, acknowledge, options);
    return sequence.isCurrent(token) ? { kind: "ready" as const, value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return { kind: "unknown" as const, message: cause instanceof Error ? cause.message : "The template read failed; current state is UNKNOWN." };
  }
}

function isTemplateProjection(value: unknown): value is SyntheticPayPalInvoiceTemplateDetailProjection {
  if (!isObject(value) || !hasExactKeys(value, ["default_template", "currency_code", "payment_term", "allow_tip", "tax_inclusive", "tax_calculated_after_discount", "allow_partial_payment", "show_additional_item_fields"])) return false;
  const terms = ["DUE_ON_RECEIPT", "DUE_ON_DATE_SPECIFIED", "NET_10", "NET_15", "NET_30", "NET_45", "NET_60", "NET_90", "NO_DUE_DATE"];
  return typeof value.default_template === "boolean" && typeof value.currency_code === "string" && /^[A-Z]{3}$/.test(value.currency_code) &&
    typeof value.payment_term === "string" && terms.includes(value.payment_term) && typeof value.allow_tip === "boolean" &&
    typeof value.tax_inclusive === "boolean" && typeof value.tax_calculated_after_discount === "boolean" &&
    typeof value.allow_partial_payment === "boolean" && typeof value.show_additional_item_fields === "boolean";
}

function isObject(value: unknown): value is Record<string, any> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function hasExactKeys(value: object, expected: string[]): boolean {
  const keys = Object.keys(value).sort();
  const wanted = [...expected].sort();
  return keys.length === wanted.length && keys.every((key, index) => key === wanted[index]);
}

function isTimestamp(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) && Number.isFinite(Date.parse(value));
}

function isSha256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

export function PayPalInvoiceTemplateDetailSummary({ result }: { result: SyntheticPayPalInvoiceTemplateDetailReadResult }) {
  const template = result.template;
  return (
    <div className="bhg-paypal-template-detail__result" aria-label="Synthetic invoice-template detail">
      <header><strong>Redacted template settings</strong><span>{template.default_template ? "Default template" : "Standard template"}</span></header>
      <dl>
        <div><dt>Exact template ID</dt><dd><code>{result.template_id}</code></dd></div>
        <div><dt>Currency</dt><dd>{template.currency_code}</dd></div>
        <div><dt>Payment term</dt><dd>{template.payment_term.replaceAll("_", " ")}</dd></div>
        <div><dt>Allows tip</dt><dd>{template.allow_tip ? "Yes" : "No"}</dd></div>
        <div><dt>Tax inclusive</dt><dd>{template.tax_inclusive ? "Yes" : "No"}</dd></div>
        <div><dt>Tax calculated after discount</dt><dd>{template.tax_calculated_after_discount ? "Yes" : "No"}</dd></div>
        <div><dt>Partial payment enabled</dt><dd>{template.allow_partial_payment ? "Yes" : "No"}</dd></div>
        <div><dt>Additional item fields</dt><dd>{template.show_additional_item_fields ? "Shown" : "Hidden"}</dd></div>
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

export default function PayPalInvoiceTemplateDetailReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalInvoiceTemplateDetailReadResult | null>(null);
  const sequence = useRef(createPayPalInvoiceTemplateDetailReadSequence());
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
    action();
    setBusy(false);
    setError("");
    setResult(null);
  }

  async function readExactTemplate() {
    if (requestInFlight.current || !confirmed || !scopeAcknowledged) return;
    requestInFlight.current = true;
    const requestToken = ++requestGeneration.current;
    setBusy(true);
    setError("");
    setResult(null);
    setConfirmed(false);
    setScopeAcknowledged(false);
    const loaded = await loadLatestPayPalInvoiceTemplateDetailRead(sequence.current, SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID, confirmed, scopeAcknowledged);
    if (requestToken !== requestGeneration.current) return;
    requestInFlight.current = false;
    if (!loaded) return;
    setBusy(false);
    if (loaded.kind === "ready") setResult(loaded.value);
    else setError(loaded.message);
  }

  return (
    <section className="bhg-paypal-template-detail" aria-labelledby="bhg-paypal-template-detail-title">
      <header className="bhg-paypal-template-detail__header">
        <div><p className="bhg-paypal-template-detail__eyebrow">F21 PAYPAL PORTFOLIO / READ ONLY</p><h2 id="bhg-paypal-template-detail-title">Review one invoice template</h2></div>
        <span className="bhg-paypal-template-detail__badge">Synthetic rehearsal</span>
      </header>
      <p className="bhg-paypal-template-detail__disclosure">This fixed local sample uses deterministic synthetic data only. It does not read credentials or contact PayPal. Provider permission remains unqualified.</p>
      <div className="bhg-paypal-template-detail__scope">
        <p><strong>Documented provider operation:</strong> {PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_PROVIDER_OPERATION}</p>
        <p><strong>Exact documented OAuth scope:</strong> <code>{PAYPAL_INVOICE_TEMPLATE_DETAIL_READ_SCOPE}</code></p>
      </div>
      <div className="bhg-paypal-template-detail__target">
        <p>Exact synthetic template ID: <code>{SYNTHETIC_PAYPAL_INVOICE_TEMPLATE_DETAIL_ID}</code></p>
        <p>PayPal also documents the special ID <code>@default</code>; this local reader is fixed to the synthetic ID above and does not accept caller-selected templates.</p>
      </div>
      <label className="bhg-paypal-template-detail__confirm"><input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => changeConsent(() => setConfirmed(event.target.checked))} /> I confirm reading this exact synthetic template.</label>
      <label className="bhg-paypal-template-detail__confirm"><input type="checkbox" checked={scopeAcknowledged} disabled={busy} onChange={(event) => changeConsent(() => setScopeAcknowledged(event.target.checked))} /> I acknowledge the exact invoice-read scope shown above. This does not grant provider access.</label>
      <button type="button" onClick={() => void readExactTemplate()} disabled={busy || !confirmed || !scopeAcknowledged}>{busy ? "Reading..." : "Read exact synthetic template"}</button>
      <p className="bhg-paypal-template-detail__omissions"><strong>Omitted by design:</strong> business and recipient names/contact details, addresses, tax identifiers, logos, free text, payment credentials, attachment URLs, template links, and create/replace/delete actions.</p>
      <p className="bhg-paypal-template-detail__boundary">This read-only view does not create or associate an invoice, send invoices, record payments, or change provider state.</p>
      {busy && <p role="status">Loading the local synthetic projection...</p>}
      {error && <p role="alert" className="bhg-paypal-template-detail__error">{error}</p>}
      {result && <PayPalInvoiceTemplateDetailSummary result={result} />}
    </section>
  );
}
