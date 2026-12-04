import { useEffect, useRef, useState } from "react";
import "./paypal-invoice-reminder-configuration-detail-read.css";

export const PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_OPERATION = "paypal.invoice.reminder.configuration.detail.read";
export const PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_PROVIDER_OPERATION = "GET /v2/invoicing/reminders/{id}";
export const PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_SCOPES = [
  "https://uri.paypal.com/services/invoicing/invoices/readwrite",
  "https://uri.paypal.com/services/invoicing/internal",
] as const;
export const PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_ROUTE = "/api/v1/execution/paypal/invoice-reminder-configurations/detail/read";
export const SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID = "RC-SYNTHREMINDER0001";

export type SyntheticPayPalInvoiceReminderConfigurationDetail = {
  type: "BEFORE_DUE" | "AFTER_DUE";
  status: "ACTIVE" | "INACTIVE";
  interval_unit: "DAY";
  interval_value: number;
  repetition: number;
  send_to_invoicer: boolean;
  created_time: string;
  updated_time: string;
};

export type SyntheticPayPalInvoiceReminderConfigurationDetailReadResult = {
  state: "known";
  synthetic_only: true;
  configuration_id: string;
  permission: {
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    access: "read_only";
    owner_confirmed: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  configuration: SyntheticPayPalInvoiceReminderConfigurationDetail;
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    configuration_id: string;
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

export function buildSyntheticPayPalInvoiceReminderConfigurationDetailReadRequest(
  configurationID: string,
  confirmExactRead: boolean,
  acknowledgeScopes: boolean,
) {
  if (configurationID !== SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID) throw new Error("Select the exact fixed synthetic reminder configuration ID.");
  if (!confirmExactRead) throw new Error("Confirm this exact synthetic reminder-configuration detail read before continuing.");
  if (!acknowledgeScopes) throw new Error("Acknowledge both documented scopes, including the write-capable invoices/readwrite scope.");
  return {
    configuration_id: SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID,
    confirm_exact_read: true,
    acknowledge_documented_scopes: [...PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_SCOPES],
  };
}

export function isSyntheticPayPalInvoiceReminderConfigurationDetailReadResult(
  value: unknown,
): value is SyntheticPayPalInvoiceReminderConfigurationDetailReadResult {
  if (!isObject(value) || !hasExactKeys(value, ["state", "synthetic_only", "configuration_id", "permission", "configuration", "receipt"])) return false;
  const result = value as Partial<SyntheticPayPalInvoiceReminderConfigurationDetailReadResult>;
  if (result.state !== "known" || result.synthetic_only !== true || result.configuration_id !== SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID) return false;
  const permission = result.permission;
  if (!isObject(permission) || !hasExactKeys(permission, ["operation", "provider_operation", "documented_oauth_scopes", "access", "owner_confirmed", "local_execution", "provider_permission_state"])) return false;
  if (permission.operation !== PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_OPERATION ||
    permission.provider_operation !== PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_PROVIDER_OPERATION ||
    !sameStrings(permission.documented_oauth_scopes, PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_SCOPES) ||
    permission.access !== "read_only" || permission.owner_confirmed !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified") return false;
  if (!isConfiguration(result.configuration)) return false;
  const receipt = result.receipt;
  if (!isObject(receipt) || !hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "documented_oauth_scopes",
    "configuration_id", "query_sha256", "result_sha256", "provider", "synthetic_only", "read_only",
    "external_provider_contacted", "provider_writes_attempted",
  ])) return false;
  return typeof receipt.receipt_id === "string" && /^prcd_[a-f0-9]{24}$/.test(receipt.receipt_id) &&
    isSha256(receipt.receipt_sha256) && isTimestamp(receipt.created_at) &&
    receipt.operation === PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_OPERATION &&
    receipt.provider_operation === PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_PROVIDER_OPERATION &&
    sameStrings(receipt.documented_oauth_scopes, PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_SCOPES) &&
    receipt.configuration_id === SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID &&
    isSha256(receipt.query_sha256) && isSha256(receipt.result_sha256) && receipt.provider === "deterministic_synthetic_fake" &&
    receipt.synthetic_only === true && receipt.read_only === true && receipt.external_provider_contacted === false && receipt.provider_writes_attempted === false;
}

export async function requestSyntheticPayPalInvoiceReminderConfigurationDetailRead(
  configurationID: string,
  confirmExactRead: boolean,
  acknowledgeScopes: boolean,
  options: FetchOptions = {},
): Promise<SyntheticPayPalInvoiceReminderConfigurationDetailReadResult> {
  const body = buildSyntheticPayPalInvoiceReminderConfigurationDetailReadRequest(configurationID, confirmExactRead, acknowledgeScopes);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher(PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_ROUTE, {
    method: "POST", credentials: "same-origin", cache: "no-store",
    headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error("The reminder-configuration detail response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local service denied or failed the read. HTTP ${response.status}; current state is UNKNOWN.`);
  if (!isSyntheticPayPalInvoiceReminderConfigurationDetailReadResult(payload)) {
    throw new Error("The response did not match the exact synthetic configuration, scope set, and redacted detail; current state is UNKNOWN.");
  }
  return payload;
}

export function createPayPalInvoiceReminderConfigurationDetailReadSequence(): ReadSequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalInvoiceReminderConfigurationDetailRead(
  sequence: ReadSequence,
  configurationID: string,
  confirm: boolean,
  acknowledgeScopes: boolean,
  options: FetchOptions = {},
) {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalInvoiceReminderConfigurationDetailRead(configurationID, confirm, acknowledgeScopes, options);
    return sequence.isCurrent(token) ? { kind: "ready" as const, value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return { kind: "unknown" as const, message: cause instanceof Error ? cause.message : "The reminder-configuration detail read failed; current state is UNKNOWN." };
  }
}

function isConfiguration(value: unknown): value is SyntheticPayPalInvoiceReminderConfigurationDetail {
  if (!isObject(value) || !hasExactKeys(value, ["type", "status", "interval_unit", "interval_value", "repetition", "send_to_invoicer", "created_time", "updated_time"])) return false;
  return (value.type === "BEFORE_DUE" || value.type === "AFTER_DUE") &&
    (value.status === "ACTIVE" || value.status === "INACTIVE") && value.interval_unit === "DAY" &&
    Number.isInteger(value.interval_value) && value.interval_value >= 1 && value.interval_value <= 7 &&
    Number.isInteger(value.repetition) && value.repetition >= 1 && value.repetition <= 7 &&
    typeof value.send_to_invoicer === "boolean" && isTimestamp(value.created_time) && isTimestamp(value.updated_time) &&
    Date.parse(value.updated_time) >= Date.parse(value.created_time);
}

function isObject(value: unknown): value is Record<string, any> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function hasExactKeys(value: object, expected: string[]): boolean {
  const keys = Object.keys(value).sort();
  const wanted = [...expected].sort();
  return keys.length === wanted.length && keys.every((key, index) => key === wanted[index]);
}

function sameStrings(got: unknown, expected: readonly string[]): boolean {
  return Array.isArray(got) && got.length === expected.length && expected.every((value, index) => got[index] === value);
}

function isTimestamp(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) && Number.isFinite(Date.parse(value));
}

function isSha256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

export function PayPalInvoiceReminderConfigurationDetailSummary({ result }: { result: SyntheticPayPalInvoiceReminderConfigurationDetailReadResult }) {
  const configuration = result.configuration;
  return (
    <div className="bhg-paypal-reminder-detail__result" aria-label="Synthetic invoice reminder configuration detail">
      <header><strong>Exact redacted reminder configuration</strong><span>{configuration.status}</span></header>
      <dl>
        <div><dt>Configuration ID</dt><dd><code>{result.configuration_id}</code></dd></div>
        <div><dt>Reminder type</dt><dd>{configuration.type.replaceAll("_", " ")}</dd></div>
        <div><dt>Interval</dt><dd>Every {configuration.interval_value} {configuration.interval_unit.toLowerCase()}{configuration.interval_value === 1 ? "" : "s"}</dd></div>
        <div><dt>Repetition</dt><dd>{configuration.repetition}</dd></div>
        <div><dt>Copy to invoicer</dt><dd>{configuration.send_to_invoicer ? "Yes" : "No"}</dd></div>
        <div><dt>Created / updated</dt><dd>{configuration.created_time} / {configuration.updated_time}</dd></div>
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

export default function PayPalInvoiceReminderConfigurationDetailReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [scopesAcknowledged, setScopesAcknowledged] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalInvoiceReminderConfigurationDetailReadResult | null>(null);
  const sequence = useRef(createPayPalInvoiceReminderConfigurationDetailReadSequence());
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

  async function readExactConfiguration() {
    if (requestInFlight.current || !confirmed || !scopesAcknowledged) return;
    requestInFlight.current = true;
    const requestToken = ++requestGeneration.current;
    setBusy(true);
    setError("");
    setResult(null);
    setConfirmed(false);
    setScopesAcknowledged(false);
    const loaded = await loadLatestPayPalInvoiceReminderConfigurationDetailRead(
      sequence.current, SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID, confirmed, scopesAcknowledged,
    );
    if (requestToken !== requestGeneration.current) return;
    requestInFlight.current = false;
    if (!loaded) return;
    setBusy(false);
    if (loaded.kind === "ready") setResult(loaded.value);
    else setError(loaded.message);
  }

  return (
    <section className="bhg-paypal-reminder-detail" aria-labelledby="bhg-paypal-reminder-detail-title">
      <header className="bhg-paypal-reminder-detail__header">
        <div><p className="bhg-paypal-reminder-detail__eyebrow">F21 PAYPAL PORTFOLIO / READ ONLY</p><h2 id="bhg-paypal-reminder-detail-title">Review one reminder configuration</h2></div>
        <span className="bhg-paypal-reminder-detail__badge">Synthetic rehearsal</span>
      </header>
      <p className="bhg-paypal-reminder-detail__disclosure">This fixed local detail uses deterministic synthetic data only. It does not read credentials, contact PayPal, or alter reminders. Live permission remains unqualified.</p>
      <div className="bhg-paypal-reminder-detail__scope">
        <p><strong>Documented provider operation:</strong> {PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_PROVIDER_OPERATION}</p>
        <p><strong>Exact documented scopes:</strong></p>
        {PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_READ_SCOPES.map((scope) => <code key={scope}>{scope}</code>)}
      </div>
      <p className="bhg-paypal-reminder-detail__scope-warning"><strong>Broad scope notice:</strong> <code>invoicing/invoices/readwrite</code> also permits create, update, and delete operations. <code>invoicing/internal</code> is an internal-client scope. This local acknowledgement grants neither scope and the panel exposes no write action.</p>
      <p className="bhg-paypal-reminder-detail__target">Exact synthetic configuration ID: <code>{SYNTHETIC_PAYPAL_INVOICE_REMINDER_CONFIGURATION_DETAIL_ID}</code></p>
      <label className="bhg-paypal-reminder-detail__confirm"><input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => changeConsent(() => setConfirmed(event.target.checked))} /> I confirm reading this exact local synthetic configuration.</label>
      <label className="bhg-paypal-reminder-detail__confirm"><input type="checkbox" checked={scopesAcknowledged} disabled={busy} onChange={(event) => changeConsent(() => setScopesAcknowledged(event.target.checked))} /> I acknowledge both exact documented scopes, including the write-capable invoices/readwrite scope.</label>
      <button type="button" onClick={() => void readExactConfiguration()} disabled={busy || !confirmed || !scopesAcknowledged}>{busy ? "Reading..." : "Read exact synthetic configuration"}</button>
      <p className="bhg-paypal-reminder-detail__boundary">This panel has no setup, update, suspend, resume, invoice reminder send, invoice send, or payment-record action. Provider changes are not made.</p>
      {busy && <p role="status">Loading local synthetic configuration...</p>}
      {error && <p role="alert" className="bhg-paypal-reminder-detail__error">{error}</p>}
      {result && <PayPalInvoiceReminderConfigurationDetailSummary result={result} />}
    </section>
  );
}
