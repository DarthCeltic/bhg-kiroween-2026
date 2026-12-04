import { useEffect, useRef, useState } from "react";
import "./paypal-invoice-reminder-configuration-read.css";

export const PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_OPERATION = "paypal.invoice.reminder.configuration.list.read";
export const PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_PROVIDER_OPERATION = "GET /v2/invoicing/reminders";
export const PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_MAX_RESULTS = 2;
export const PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_SCOPES = [
  "https://uri.paypal.com/services/invoicing/invoices/readwrite",
  "https://uri.paypal.com/services/invoicing/internal",
] as const;
export const PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_ROUTE = "/api/v1/execution/paypal/invoice-reminder-configurations/list";

export type PayPalInvoiceReminderConfigurationType = "" | "BEFORE_DUE" | "AFTER_DUE";

export type SyntheticPayPalInvoiceReminderConfigurationRow = {
  label: string;
  reference: string;
  type: Exclude<PayPalInvoiceReminderConfigurationType, "">;
  status: "ACTIVE" | "INACTIVE";
  interval_unit: "DAY";
  interval_value: number;
  repetition: number;
  send_to_invoicer: boolean;
};

export type SyntheticPayPalInvoiceReminderConfigurationList = {
  state: "known";
  synthetic_only: true;
  filter_type: PayPalInvoiceReminderConfigurationType;
  permission: {
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    access: "read_only";
    owner_confirmed: true;
    local_execution: "deterministic_synthetic_fake";
    provider_permission_state: "not_qualified";
  };
  configurations: SyntheticPayPalInvoiceReminderConfigurationRow[];
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    provider_operation: string;
    documented_oauth_scopes: string[];
    filter_type: PayPalInvoiceReminderConfigurationType;
    query_sha256: string;
    result_sha256: string;
    result_count: number;
    maximum_results: 2;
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

export function buildSyntheticPayPalInvoiceReminderConfigurationReadRequest(
  filterType: PayPalInvoiceReminderConfigurationType,
  confirmSyntheticRead: boolean,
) {
  if (!confirmSyntheticRead) throw new Error("Confirm this exact synthetic reminder-configuration read before continuing.");
  if (filterType !== "" && filterType !== "BEFORE_DUE" && filterType !== "AFTER_DUE") {
    throw new Error("Choose all, before-due, or after-due configurations.");
  }
  return {
    filter_type: filterType,
    confirm_synthetic_read: true,
    acknowledge_documented_scopes: [...PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_SCOPES],
  };
}

export function isSyntheticPayPalInvoiceReminderConfigurationList(
  value: unknown,
  expectedFilter: PayPalInvoiceReminderConfigurationType,
): value is SyntheticPayPalInvoiceReminderConfigurationList {
  if (!value || typeof value !== "object") return false;
  const result = value as Partial<SyntheticPayPalInvoiceReminderConfigurationList>;
  const permission = result.permission;
  const receipt = result.receipt;
  if (!hasExactKeys(result, ["state", "synthetic_only", "filter_type", "permission", "configurations", "receipt"]) ||
    result.state !== "known" || result.synthetic_only !== true || result.filter_type !== expectedFilter ||
    !permission || permission.operation !== PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_OPERATION ||
    !hasExactKeys(permission, ["operation", "provider_operation", "documented_oauth_scopes", "access", "owner_confirmed", "local_execution", "provider_permission_state"]) ||
    permission.provider_operation !== PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_PROVIDER_OPERATION ||
    !sameStrings(permission.documented_oauth_scopes, PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_SCOPES) ||
    permission.access !== "read_only" || permission.owner_confirmed !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" || permission.provider_permission_state !== "not_qualified" ||
    !Array.isArray(result.configurations) || result.configurations.length > PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_MAX_RESULTS ||
    !receipt || receipt.operation !== PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_OPERATION ||
    !hasExactKeys(receipt, ["receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "documented_oauth_scopes", "filter_type", "query_sha256", "result_sha256", "result_count", "maximum_results", "provider", "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted"]) ||
    receipt.provider_operation !== PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_PROVIDER_OPERATION ||
    !sameStrings(receipt.documented_oauth_scopes, PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_SCOPES) ||
    receipt.filter_type !== expectedFilter || !isSha256(receipt.query_sha256) || !isSha256(receipt.result_sha256) ||
    !isSha256(receipt.receipt_sha256) || !isReference(receipt.receipt_id, "prcr_") ||
    receipt.result_count !== result.configurations.length || receipt.maximum_results !== PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_MAX_RESULTS ||
    receipt.provider !== "deterministic_synthetic_fake" || receipt.synthetic_only !== true || receipt.read_only !== true ||
    receipt.external_provider_contacted !== false || receipt.provider_writes_attempted !== false ||
    typeof receipt.created_at !== "string" || !Number.isFinite(Date.parse(receipt.created_at))) return false;

  const seen = new Set<string>();
  for (const row of result.configurations) {
    if (!row || !hasExactKeys(row, ["label", "reference", "type", "status", "interval_unit", "interval_value", "repetition", "send_to_invoicer"]) ||
      (row.type !== "BEFORE_DUE" && row.type !== "AFTER_DUE") ||
      (expectedFilter !== "" && row.type !== expectedFilter) || seen.has(row.type) ||
      row.label !== (row.type === "BEFORE_DUE" ? "Before due" : "After due") ||
      !isReference(row.reference, "prc_") || (row.status !== "ACTIVE" && row.status !== "INACTIVE") ||
      row.interval_unit !== "DAY" || !Number.isInteger(row.interval_value) || row.interval_value < 1 || row.interval_value > 7 ||
      !Number.isInteger(row.repetition) || row.repetition < 1 || row.repetition > 7 ||
      (row.type === "BEFORE_DUE" && row.repetition !== 1) || typeof row.send_to_invoicer !== "boolean") return false;
    seen.add(row.type);
  }
  return true;
}

export async function requestSyntheticPayPalInvoiceReminderConfigurationRead(
  filterType: PayPalInvoiceReminderConfigurationType,
  confirmSyntheticRead: boolean,
  options: FetchOptions = {},
): Promise<SyntheticPayPalInvoiceReminderConfigurationList> {
  const body = buildSyntheticPayPalInvoiceReminderConfigurationReadRequest(filterType, confirmSyntheticRead);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher(PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_ROUTE, {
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
    throw new Error("The reminder-configuration response was malformed; current state is UNKNOWN.");
  }
  if (!response.ok) {
    const state = payload && typeof payload === "object" && "state" in payload ? (payload as { state?: unknown }).state : undefined;
    const boundary = state === "UNKNOWN" ? "The local service could not establish a safe result." : "The local service denied or failed the read.";
    throw new Error(`${boundary} HTTP ${response.status}; current state is UNKNOWN. Retry only after the read boundary is available.`);
  }
  if (!isSyntheticPayPalInvoiceReminderConfigurationList(payload, filterType)) {
    throw new Error("The reminder-configuration response did not match the exact confirmed query; current state is UNKNOWN.");
  }
  return payload;
}

export function createPayPalInvoiceReminderReadSequence(): ReadSequence {
  let generation = 0;
  let disposed = false;
  return {
    begin: () => ++generation,
    invalidate: () => { generation += 1; },
    dispose: () => { disposed = true; generation += 1; },
    isCurrent: (token) => !disposed && token === generation,
  };
}

export async function loadLatestPayPalInvoiceReminderConfigurationRead(
  sequence: ReadSequence,
  filterType: PayPalInvoiceReminderConfigurationType,
  confirmSyntheticRead: boolean,
  options: FetchOptions = {},
): Promise<{ kind: "ready"; value: SyntheticPayPalInvoiceReminderConfigurationList } | { kind: "unknown"; message: string } | null> {
  const token = sequence.begin();
  try {
    const value = await requestSyntheticPayPalInvoiceReminderConfigurationRead(filterType, confirmSyntheticRead, options);
    return sequence.isCurrent(token) ? { kind: "ready", value } : null;
  } catch (cause) {
    if (!sequence.isCurrent(token)) return null;
    return {
      kind: "unknown",
      message: cause instanceof Error ? cause.message : "The reminder-configuration read failed; current state is UNKNOWN.",
    };
  }
}

function sameStrings(got: unknown, expected: readonly string[]): boolean {
  return Array.isArray(got) && got.length === expected.length && expected.every((value, index) => got[index] === value);
}

function hasExactKeys(value: object, expected: string[]): boolean {
  const keys = Object.keys(value).sort();
  return keys.length === expected.length && keys.every((key, index) => key === [...expected].sort()[index]);
}

function isSha256(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}

function isReference(value: unknown, prefix: string): value is string {
  return typeof value === "string" && value.startsWith(prefix) && /^[a-z0-9_]+$/.test(value) && value.length <= prefix.length + 24;
}

export function PayPalInvoiceReminderConfigurationSummary({ list }: { list: SyntheticPayPalInvoiceReminderConfigurationList }) {
  return (
    <div className="bhg-paypal-reminder-read__result" aria-label="Synthetic invoice reminder configuration list">
      <header>
        <strong>Deterministic synthetic configurations</strong>
        <span>{list.configurations.length} of {PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_MAX_RESULTS}</span>
      </header>
      {list.configurations.length === 0 ? <p>No matching synthetic configuration is present.</p> : (
        <div className="bhg-paypal-reminder-read__rows">
          {list.configurations.map((configuration) => (
            <article key={configuration.reference}>
              <div><strong>{configuration.label}</strong><span>{configuration.status}</span></div>
              <code>{configuration.reference}</code>
              <p>Every {configuration.interval_value} {configuration.interval_unit.toLowerCase()}{configuration.interval_value === 1 ? "" : "s"}; repeat {configuration.repetition} time{configuration.repetition === 1 ? "" : "s"}.</p>
              <p>Copies the reminder notification to the merchant: {configuration.send_to_invoicer ? "Yes" : "No"}.</p>
            </article>
          ))}
        </div>
      )}
      <details>
        <summary>Redacted read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{list.receipt.receipt_id}</code></dd></div>
          <div><dt>Filter</dt><dd>{list.receipt.filter_type || "All reminder types"}</dd></div>
          <div><dt>Query digest</dt><dd><code>{list.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{list.receipt.result_sha256}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{list.receipt.receipt_sha256}</code></dd></div>
          <div><dt>Provider contacted</dt><dd>{list.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Response-only. Merchant permission remains {list.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </div>
  );
}

export default function PayPalInvoiceReminderConfigurationReadPanel() {
  const [filterType, setFilterType] = useState<PayPalInvoiceReminderConfigurationType>("");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [unknownMessage, setUnknownMessage] = useState("");
  const [list, setList] = useState<SyntheticPayPalInvoiceReminderConfigurationList | null>(null);
  const sequence = useRef<ReadSequence>(createPayPalInvoiceReminderReadSequence());
  const requestGeneration = useRef(0);
  const requestInFlight = useRef(false);

  useEffect(() => () => {
    sequence.current.dispose();
    requestGeneration.current += 1;
    requestInFlight.current = false;
  }, []);

  const changeFilter = (next: PayPalInvoiceReminderConfigurationType) => {
    sequence.current.invalidate();
    requestGeneration.current += 1;
    requestInFlight.current = false;
    setFilterType(next);
    setConfirmed(false);
    setBusy(false);
    setList(null);
    setUnknownMessage("");
  };

  const readConfigurations = async () => {
    if (requestInFlight.current || !confirmed) return;
    requestInFlight.current = true;
    const requestToken = ++requestGeneration.current;
    setBusy(true);
    setList(null);
    setUnknownMessage("");
    setConfirmed(false);
    const result = await loadLatestPayPalInvoiceReminderConfigurationRead(sequence.current, filterType, confirmed);
    if (requestToken !== requestGeneration.current) return;
    requestInFlight.current = false;
    if (!result) return;
    setBusy(false);
    if (result.kind === "ready") setList(result.value);
    else setUnknownMessage(result.message);
  };

  const scopeSummary = PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_SCOPES.join("; ");

  return (
    <section className="bhg-paypal-reminder-read" aria-labelledby="paypal-reminder-read-title">
      <header className="bhg-paypal-reminder-read__header">
        <div>
          <p className="bhg-paypal-reminder-read__eyebrow">F21 PAYPAL PORTFOLIO · AUTO-REMINDER CONFIGURATIONS</p>
          <h2 id="paypal-reminder-read-title">Review reminder configuration</h2>
        </div>
        <span>Read only</span>
      </header>
      <p className="bhg-paypal-reminder-read__disclosure">
        Synthetic local rehearsal only. This panel does not read credentials, contact PayPal, or alter reminders. A live read is not enabled and provider permission remains unqualified.
      </p>
      <div className="bhg-paypal-reminder-read__scope">
        <span>Operation <code>{PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_OPERATION}</code></span>
        <span>Documented endpoint <code>{PAYPAL_INVOICE_REMINDER_CONFIGURATION_READ_PROVIDER_OPERATION}</code></span>
        <span>PayPal lists these scopes <code>{scopeSummary}</code></span>
      </div>
      <p className="bhg-paypal-reminder-read__scope-warning">
        The listed scopes are not requested or checked here. <code>invoices/readwrite</code> is write-capable outside this list; the separate internal scope is also not qualified for this app.
      </p>
      <label className="bhg-paypal-reminder-read__filter">
        Configuration type
        <select value={filterType} onChange={(event) => changeFilter(event.target.value as PayPalInvoiceReminderConfigurationType)}>
          <option value="">All reminder types</option>
          <option value="BEFORE_DUE">Before due</option>
          <option value="AFTER_DUE">After due</option>
        </select>
      </label>
      <label className="bhg-paypal-reminder-read__consent">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => setConfirmed(event.target.checked)} />
        <span>I confirm this synthetic local read for <strong>{filterType || "all reminder types"}</strong> and acknowledge the documented scope set shown above.</span>
      </label>
      <div className="bhg-paypal-reminder-read__actions">
        <button type="button" onClick={() => void readConfigurations()} disabled={busy || !confirmed}>
          {busy ? "Reading synthetic configurations…" : "Read synthetic configuration"}
        </button>
      </div>
      {unknownMessage && <p className="bhg-paypal-reminder-read__unknown" role="alert"><strong>Current state: UNKNOWN.</strong> {unknownMessage}</p>}
      {list && <PayPalInvoiceReminderConfigurationSummary list={list} />}
      <p className="bhg-paypal-reminder-read__boundary">No reminder setup, update, suspend, resume, invoice reminder send, invoice send, or payment-record action is available in this slice.</p>
    </section>
  );
}
