import { useState } from "react";
import "./paypal-invoice-read.css";

export const PAYPAL_INVOICE_LIST_READ_OPERATION = "paypal.invoice.list.read";
export const PAYPAL_INVOICE_SEARCH_READ_OPERATION = "paypal.invoice.search.read";
export const PAYPAL_INVOICE_SHOW_READ_OPERATION = "paypal.invoice.show.read";
export const PAYPAL_INVOICE_READ_SCOPE = "https://uri.paypal.com/services/invoicing/invoices/read";
export const PAYPAL_INVOICE_LIST_READ_ENDPOINT = "GET /v2/invoicing/invoices";
export const PAYPAL_INVOICE_SEARCH_READ_ENDPOINT = "POST /v2/invoicing/search-invoices";
export const PAYPAL_INVOICE_SHOW_READ_ENDPOINT = "GET /v2/invoicing/invoices/{invoice_id}";
export const PAYPAL_INVOICE_READ_PAGE_SIZE = 5;
export const PAYPAL_INVOICE_READ_MAX_PAGE = 3;
export const PAYPAL_INVOICE_READ_MAX_DETAIL_LINES = 5;
export const PAYPAL_INVOICE_READ_STATUSES = ["DRAFT", "SENT", "PAID", "CANCELLED", "UNPAID", "PARTIALLY_PAID"] as const;

const SYNTHETIC_INVOICE_NUMBER_PATTERN = /^BHG-SYNTHETIC-INV-(00[1-9]|01[0-2])$/;
const SYNTHETIC_INVOICE_ID_PATTERN = /^SYNTHETIC-INVOICE-(00[1-9]|01[0-2])$/;

export type SyntheticPayPalInvoiceReadRow = {
  invoice_id: string;
  invoice_number: string;
  label: string;
  status: string;
  invoice_date: string;
  currency_code: string;
  total_amount: string;
};

export type SyntheticPayPalInvoiceReadReceipt = {
  receipt_id: string;
  receipt_sha256: string;
  created_at: string;
  operation: string;
  provider_operation: string;
  exact_oauth_scope: string;
  query_sha256: string;
  result_sha256: string;
  result_count: number;
  maximum_results: number;
  page?: number;
  provider_attempts: number;
  provider: string;
  synthetic_only: boolean;
  read_only: boolean;
  external_provider_contacted: boolean;
  provider_writes_attempted: boolean;
  has_more: boolean;
};

export type SyntheticPayPalInvoiceReadCollection = {
  synthetic_only: boolean;
  page: number;
  page_size: number;
  has_more: boolean;
  permission: {
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    access: string;
    owner_confirmed: boolean;
    local_execution: string;
    provider_permission_state: string;
  };
  invoices: SyntheticPayPalInvoiceReadRow[];
  receipt: SyntheticPayPalInvoiceReadReceipt;
};

export type SyntheticPayPalInvoiceReadSummary = {
  invoice_id: string;
  invoice_number: string;
  status: string;
  invoice_date: string;
  due_date?: string;
  currency_code: string;
  total_amount: string;
  line_items: Array<{ label: string; currency_code: string; amount: string }>;
};

export type SyntheticPayPalInvoiceReadDetail = {
  synthetic_only: boolean;
  permission: SyntheticPayPalInvoiceReadCollection["permission"];
  invoice: SyntheticPayPalInvoiceReadSummary;
  receipt: SyntheticPayPalInvoiceReadReceipt;
};

type FetchOptions = { fetcher?: typeof fetch };
type ListInput = { page: number; confirmReadOnlyList: boolean };
type SearchInput = { page: number; status?: string; invoiceNumber?: string; confirmReadOnlySearch: boolean };
type ShowInput = { invoiceID: string; confirmReadOnlyShow: boolean };

function validatePage(page: number): void {
  if (!Number.isInteger(page) || page < 1 || page > PAYPAL_INVOICE_READ_MAX_PAGE) {
    throw new Error("Choose an invoice page from 1 through 3.");
  }
}

function validateCollection(result: SyntheticPayPalInvoiceReadCollection, operation: string, endpoint: string, page: number) {
  const receipt = result?.receipt;
  if (!result?.synthetic_only || result.page !== page || result.page_size !== PAYPAL_INVOICE_READ_PAGE_SIZE ||
    !Array.isArray(result.invoices) || result.invoices.length > PAYPAL_INVOICE_READ_PAGE_SIZE ||
    result.permission?.operation !== operation || result.permission?.provider_operation !== endpoint ||
    result.permission?.exact_oauth_scope !== PAYPAL_INVOICE_READ_SCOPE || result.permission?.access !== "read_only" ||
    result.permission?.owner_confirmed !== true || result.permission?.provider_permission_state !== "not_qualified" ||
    receipt?.operation !== operation || receipt?.provider_operation !== endpoint ||
    receipt?.exact_oauth_scope !== PAYPAL_INVOICE_READ_SCOPE || receipt?.provider !== "deterministic_synthetic_fake" ||
    receipt?.synthetic_only !== true || receipt?.read_only !== true || receipt?.external_provider_contacted !== false ||
    receipt?.provider_writes_attempted !== false || receipt?.maximum_results !== PAYPAL_INVOICE_READ_PAGE_SIZE ||
    receipt?.result_count !== result.invoices.length || receipt?.page !== page || receipt?.has_more !== result.has_more ||
    receipt?.provider_attempts !== 1 || result.permission?.local_execution !== "deterministic_synthetic_fake" ||
    !/^[a-f0-9]{64}$/.test(receipt?.receipt_sha256 ?? "") ||
    !/^[a-f0-9]{64}$/.test(receipt?.query_sha256 ?? "") || !/^[a-f0-9]{64}$/.test(receipt?.result_sha256 ?? "")) {
    throw new Error("The invoice read did not return a valid synthetic, read-only receipt.");
  }
  for (const invoice of result.invoices) {
    const suffix = invoice?.invoice_id?.slice("SYNTHETIC-INVOICE-".length);
    if (!invoice || !SYNTHETIC_INVOICE_ID_PATTERN.test(invoice.invoice_id) ||
      !SYNTHETIC_INVOICE_NUMBER_PATTERN.test(invoice.invoice_number) ||
      invoice.invoice_number !== `BHG-SYNTHETIC-INV-${suffix}` || invoice.label !== `Invoice ${suffix}` ||
      !PAYPAL_INVOICE_READ_STATUSES.includes(invoice.status as typeof PAYPAL_INVOICE_READ_STATUSES[number]) ||
      !/^[A-Z]{3}$/.test(invoice.currency_code) || !/^(?:0|[1-9][0-9]{0,8})(?:\.[0-9]{1,2})?$/.test(invoice.total_amount) ||
      !Number.isFinite(Date.parse(invoice.invoice_date))) {
      throw new Error("The invoice list contained a row outside the synthetic allowlist.");
    }
  }
  return result;
}

function validateDetail(result: SyntheticPayPalInvoiceReadDetail, requestedID: string) {
  const receipt = result?.receipt;
  if (!result?.synthetic_only || result.invoice?.invoice_id !== requestedID ||
    result.permission?.operation !== PAYPAL_INVOICE_SHOW_READ_OPERATION ||
    result.permission?.provider_operation !== PAYPAL_INVOICE_SHOW_READ_ENDPOINT ||
    result.permission?.exact_oauth_scope !== PAYPAL_INVOICE_READ_SCOPE || result.permission?.access !== "read_only" ||
    result.permission?.owner_confirmed !== true || result.permission?.provider_permission_state !== "not_qualified" ||
    receipt?.operation !== PAYPAL_INVOICE_SHOW_READ_OPERATION || receipt?.provider_operation !== PAYPAL_INVOICE_SHOW_READ_ENDPOINT ||
    receipt?.exact_oauth_scope !== PAYPAL_INVOICE_READ_SCOPE || receipt?.provider !== "deterministic_synthetic_fake" ||
    receipt?.synthetic_only !== true || receipt?.read_only !== true || receipt?.external_provider_contacted !== false ||
    receipt?.provider_writes_attempted !== false || receipt?.provider_attempts !== 1 || receipt?.result_count !== 1 || receipt?.maximum_results !== 1 ||
    result.permission?.local_execution !== "deterministic_synthetic_fake" ||
    !/^[a-f0-9]{64}$/.test(receipt?.receipt_sha256 ?? "") || !/^[a-f0-9]{64}$/.test(receipt?.query_sha256 ?? "") ||
    !/^[a-f0-9]{64}$/.test(receipt?.result_sha256 ?? "") || !Array.isArray(result.invoice.line_items) ||
    result.invoice.line_items.length > PAYPAL_INVOICE_READ_MAX_DETAIL_LINES) {
    throw new Error("The invoice detail did not return a valid synthetic, read-only receipt.");
  }
  const suffix = result.invoice.invoice_id.slice("SYNTHETIC-INVOICE-".length);
  if (!SYNTHETIC_INVOICE_ID_PATTERN.test(result.invoice.invoice_id) ||
    !SYNTHETIC_INVOICE_NUMBER_PATTERN.test(result.invoice.invoice_number) || result.invoice.invoice_number !== `BHG-SYNTHETIC-INV-${suffix}` ||
    !PAYPAL_INVOICE_READ_STATUSES.includes(result.invoice.status as typeof PAYPAL_INVOICE_READ_STATUSES[number]) ||
    !/^[A-Z]{3}$/.test(result.invoice.currency_code) ||
    !/^(?:0|[1-9][0-9]{0,8})(?:\.[0-9]{1,2})?$/.test(result.invoice.total_amount) ||
    !Number.isFinite(Date.parse(result.invoice.invoice_date)) ||
    result.invoice.line_items.some((line, index) => line.label !== `Line ${String(index + 1).padStart(2, "0")}` ||
      !/^[A-Z]{3}$/.test(line.currency_code) || !/^(?:0|[1-9][0-9]{0,8})(?:\.[0-9]{1,2})?$/.test(line.amount))) {
    throw new Error("The invoice detail contained fields outside the synthetic allowlist.");
  }
  return result;
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Invoice read failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

async function postJSON<T>(path: string, body: object, fetcher: typeof fetch): Promise<T> {
  const response = await fetcher(path, {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<T>(response);
}

export async function requestSyntheticPayPalInvoiceList(input: ListInput, options: FetchOptions = {}) {
  if (!input.confirmReadOnlyList) throw new Error("Confirm this exact synthetic-only invoice list read first.");
  validatePage(input.page);
  const result = await postJSON<SyntheticPayPalInvoiceReadCollection>("/api/v1/execution/paypal/invoices/list", {
    page: input.page,
    confirm_read_only_list: true,
  }, options.fetcher ?? fetch);
  return validateCollection(result, PAYPAL_INVOICE_LIST_READ_OPERATION, PAYPAL_INVOICE_LIST_READ_ENDPOINT, input.page);
}

export async function requestSyntheticPayPalInvoiceSearch(input: SearchInput, options: FetchOptions = {}) {
  if (!input.confirmReadOnlySearch) throw new Error("Confirm this exact synthetic-only invoice search first.");
  validatePage(input.page);
  const status = input.status?.trim().toUpperCase() ?? "";
  const invoiceNumber = input.invoiceNumber?.trim() ?? "";
  if (status && !PAYPAL_INVOICE_READ_STATUSES.includes(status as typeof PAYPAL_INVOICE_READ_STATUSES[number])) {
    throw new Error("Choose one of the displayed invoice statuses.");
  }
  if (invoiceNumber && !SYNTHETIC_INVOICE_NUMBER_PATTERN.test(invoiceNumber)) {
    throw new Error("Choose an invoice number returned by the synthetic list.");
  }
  if (!status && !invoiceNumber) throw new Error("Choose a status or synthetic invoice number to search.");
  const result = await postJSON<SyntheticPayPalInvoiceReadCollection>("/api/v1/execution/paypal/invoices/search", {
    page: input.page,
    status,
    invoice_number: invoiceNumber,
    confirm_read_only_search: true,
  }, options.fetcher ?? fetch);
  return validateCollection(result, PAYPAL_INVOICE_SEARCH_READ_OPERATION, PAYPAL_INVOICE_SEARCH_READ_ENDPOINT, input.page);
}

export async function requestSyntheticPayPalInvoiceShow(input: ShowInput, options: FetchOptions = {}) {
  if (!input.confirmReadOnlyShow) throw new Error("Confirm this exact synthetic-only invoice detail read first.");
  if (!SYNTHETIC_INVOICE_ID_PATTERN.test(input.invoiceID)) throw new Error("Select an invoice ID returned by the synthetic list.");
  const result = await postJSON<SyntheticPayPalInvoiceReadDetail>("/api/v1/execution/paypal/invoices/show", {
    invoice_id: input.invoiceID,
    confirm_read_only_show: true,
  }, options.fetcher ?? fetch);
  return validateDetail(result, input.invoiceID);
}

export function PayPalInvoiceReadCollectionSummary({ collection, onShow, showConfirmed, busy }: {
  collection: SyntheticPayPalInvoiceReadCollection;
  onShow: (invoiceID: string) => void;
  showConfirmed: boolean;
  busy: boolean;
}) {
  return (
    <div className="bhg-paypal-invoice-read__collection" aria-label="Synthetic invoice rows">
      <header><strong>{collection.permission.operation === PAYPAL_INVOICE_SEARCH_READ_OPERATION ? "Synthetic search results" : "Synthetic invoice list"}</strong><span>Page {collection.page} · {collection.invoices.length} rows</span></header>
      {collection.invoices.length === 0 ? <p>No synthetic invoices matched these filters.</p> : (
        <div className="bhg-paypal-invoice-read__rows">
          {collection.invoices.map((invoice) => (
            <article key={invoice.invoice_id}>
              <div><strong>{invoice.label}</strong><span>{invoice.invoice_number} · {invoice.status}</span><time dateTime={invoice.invoice_date}>{new Date(invoice.invoice_date).toLocaleDateString()}</time></div>
              <strong>{invoice.total_amount} {invoice.currency_code}</strong>
              <button type="button" disabled={!showConfirmed || busy} onClick={() => onShow(invoice.invoice_id)}>Review detail</button>
            </article>
          ))}
        </div>
      )}
      {collection.has_more && <p>More synthetic invoices are available; this panel stops at page {PAYPAL_INVOICE_READ_MAX_PAGE}.</p>}
      <Receipt receipt={collection.receipt} />
    </div>
  );
}

export function PayPalInvoiceReadDetailSummary({ detail }: { detail: SyntheticPayPalInvoiceReadDetail }) {
  return (
    <div className="bhg-paypal-invoice-read__detail" aria-label="Redacted synthetic invoice detail">
      <h3>Redacted invoice detail</h3>
      <dl>
        <div><dt>Invoice</dt><dd><code>{detail.invoice.invoice_number}</code></dd></div>
        <div><dt>Status</dt><dd>{detail.invoice.status}</dd></div>
        <div><dt>Invoice date</dt><dd><time dateTime={detail.invoice.invoice_date}>{new Date(detail.invoice.invoice_date).toLocaleDateString()}</time></dd></div>
        {detail.invoice.due_date && <div><dt>Due date</dt><dd><time dateTime={detail.invoice.due_date}>{new Date(detail.invoice.due_date).toLocaleDateString()}</time></dd></div>}
        <div><dt>Total</dt><dd>{detail.invoice.total_amount} {detail.invoice.currency_code}</dd></div>
        <div><dt>Line count</dt><dd>{detail.invoice.line_items.length}</dd></div>
      </dl>
      {detail.invoice.line_items.length > 0 && (
        <ul>{detail.invoice.line_items.map((line, index) => <li key={`${line.label}-${index}`}>{line.label}: {line.amount} {line.currency_code}</li>)}</ul>
      )}
      <p>Recipient, merchant contact, memo, note, item descriptions, payment URLs, and action links are omitted.</p>
      <Receipt receipt={detail.receipt} />
    </div>
  );
}

function Receipt({ receipt }: { receipt: SyntheticPayPalInvoiceReadReceipt }) {
  return (
    <details className="bhg-paypal-invoice-read__receipt">
      <summary>Redacted read receipt</summary>
      <dl>
        <div><dt>Operation</dt><dd><code>{receipt.operation}</code></dd></div>
        <div><dt>Endpoint</dt><dd><code>{receipt.provider_operation}</code></dd></div>
        <div><dt>Exact OAuth scope</dt><dd><code>{receipt.exact_oauth_scope}</code></dd></div>
        <div><dt>Query digest</dt><dd><code>{receipt.query_sha256}</code></dd></div>
        <div><dt>Result digest</dt><dd><code>{receipt.result_sha256}</code></dd></div>
        <div><dt>Receipt digest</dt><dd><code>{receipt.receipt_sha256}</code></dd></div>
        <div><dt>Provider attempts</dt><dd>{receipt.provider_attempts}</dd></div>
        <div><dt>External provider contacted</dt><dd>{receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        <div><dt>Provider writes attempted</dt><dd>{receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
      </dl>
      <p>Response-only; not durably stored. Merchant permission remains unqualified.</p>
    </details>
  );
}

export default function PayPalInvoiceReadPanel() {
  const [page, setPage] = useState(1);
  const [status, setStatus] = useState("");
  const [invoiceNumber, setInvoiceNumber] = useState("");
  const [listConfirmed, setListConfirmed] = useState(false);
  const [searchConfirmed, setSearchConfirmed] = useState(false);
  const [showConfirmed, setShowConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [collection, setCollection] = useState<SyntheticPayPalInvoiceReadCollection | null>(null);
  const [detail, setDetail] = useState<SyntheticPayPalInvoiceReadDetail | null>(null);

  const runList = async (requestedPage: number) => {
    setBusy(true); setError(""); setCollection(null); setDetail(null); setShowConfirmed(false); setSearchConfirmed(false);
    try {
      const result = await requestSyntheticPayPalInvoiceList({ page: requestedPage, confirmReadOnlyList: listConfirmed });
      setPage(result.page); setCollection(result);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic invoice list could not be loaded.");
    } finally { setBusy(false); setListConfirmed(false); }
  };

  const runSearch = async (requestedPage: number) => {
    setBusy(true); setError(""); setCollection(null); setDetail(null); setShowConfirmed(false); setListConfirmed(false);
    try {
      const result = await requestSyntheticPayPalInvoiceSearch({ page: requestedPage, status, invoiceNumber, confirmReadOnlySearch: searchConfirmed });
      setPage(result.page); setCollection(result);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic invoice search could not be completed.");
    } finally { setBusy(false); setSearchConfirmed(false); }
  };

  const runShow = async (invoiceID: string) => {
    setBusy(true); setError(""); setDetail(null); setListConfirmed(false); setSearchConfirmed(false);
    try {
      setDetail(await requestSyntheticPayPalInvoiceShow({ invoiceID, confirmReadOnlyShow: showConfirmed }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic invoice detail could not be loaded.");
    } finally { setBusy(false); setShowConfirmed(false); }
  };

  const changeSearch = (change: () => void) => {
    change(); setPage(1); setCollection(null); setDetail(null); setError(""); setListConfirmed(false); setSearchConfirmed(false); setShowConfirmed(false);
  };

  const pageConfirmed = collection?.permission.operation === PAYPAL_INVOICE_SEARCH_READ_OPERATION ? searchConfirmed : listConfirmed;

  return (
    <section className="bhg-paypal-invoice-read" aria-labelledby="paypal-invoice-read-title">
      <header className="bhg-paypal-invoice-read__header">
        <div><p className="bhg-paypal-invoice-read__eyebrow">F21 PAYPAL PORTFOLIO · INVOICES</p><h2 id="paypal-invoice-read-title">Review invoice records</h2></div>
        <span>Read only</span>
      </header>
      <p className="bhg-paypal-invoice-read__disclosure"><strong>Synthetic rehearsal only.</strong> These list, search, and detail actions read local fixed fixtures. They do not load credentials, contact PayPal, or change provider state. Merchant permission is not qualified.</p>
      <div className="bhg-paypal-invoice-read__scope" aria-label="Exact invoice read operations and scope">
        <span>List <code>{PAYPAL_INVOICE_LIST_READ_OPERATION}</code> · <code>{PAYPAL_INVOICE_LIST_READ_ENDPOINT}</code></span>
        <span>Search <code>{PAYPAL_INVOICE_SEARCH_READ_OPERATION}</code> · <code>{PAYPAL_INVOICE_SEARCH_READ_ENDPOINT}</code></span>
        <span>Detail <code>{PAYPAL_INVOICE_SHOW_READ_OPERATION}</code> · <code>{PAYPAL_INVOICE_SHOW_READ_ENDPOINT}</code></span>
        <span>Exact read scope <code>{PAYPAL_INVOICE_READ_SCOPE}</code></span>
      </div>
      <p className="bhg-paypal-invoice-read__limits">At most {PAYPAL_INVOICE_READ_PAGE_SIZE} rows per page and {PAYPAL_INVOICE_READ_MAX_PAGE} pages. Detail includes at most {PAYPAL_INVOICE_READ_MAX_DETAIL_LINES} generic line labels. Recipient/contact data, memo, note, descriptions, payment URLs, and action links are omitted.</p>
      <div className="bhg-paypal-invoice-read__actions">
        <label><input type="checkbox" checked={listConfirmed} disabled={busy} onChange={(event) => setListConfirmed(event.target.checked)} />Confirm this exact synthetic-only list read.</label>
        <button type="button" disabled={busy || !listConfirmed} onClick={() => void runList(1)}>{busy ? "Reading synthetic invoices..." : "List synthetic invoices"}</button>
      </div>
      <section className="bhg-paypal-invoice-read__search" aria-label="Search synthetic invoices">
        <h3>Search local invoice fixtures</h3>
        <label>Status filter
          <select value={status} disabled={busy} onChange={(event) => changeSearch(() => setStatus(event.target.value))}>
            <option value="">Choose status</option>
            {PAYPAL_INVOICE_READ_STATUSES.map((value) => <option key={value} value={value}>{value.replaceAll("_", " ")}</option>)}
          </select>
        </label>
        <label>Synthetic invoice number
          <select value={invoiceNumber} disabled={busy} onChange={(event) => changeSearch(() => setInvoiceNumber(event.target.value))}>
            <option value="">Optional</option>
            {Array.from({ length: 12 }, (_, index) => `BHG-SYNTHETIC-INV-${String(index + 1).padStart(3, "0")}`).map((value) => <option key={value} value={value}>{value}</option>)}
          </select>
        </label>
        <label><input type="checkbox" checked={searchConfirmed} disabled={busy} onChange={(event) => setSearchConfirmed(event.target.checked)} />Confirm this exact synthetic-only search.</label>
        <button type="button" disabled={busy || !searchConfirmed || (!status && !invoiceNumber)} onClick={() => void runSearch(1)}>{busy ? "Searching synthetic invoices..." : "Search synthetic invoices"}</button>
      </section>
      <label><input type="checkbox" checked={showConfirmed} disabled={busy || !collection} onChange={(event) => setShowConfirmed(event.target.checked)} />Confirm one exact synthetic invoice detail read from the selected list.</label>
      {error && <p className="bhg-paypal-invoice-read__error" role="alert">{error}</p>}
      {collection && <>
        <div className="bhg-paypal-invoice-read__paging">
          <button type="button" disabled={busy || !pageConfirmed || page <= 1} onClick={() => void (collection.permission.operation === PAYPAL_INVOICE_SEARCH_READ_OPERATION ? runSearch(page - 1) : runList(page - 1))}>Previous page</button>
          <span>Page {page} of at most {PAYPAL_INVOICE_READ_MAX_PAGE}</span>
          <button type="button" disabled={busy || !pageConfirmed || !collection.has_more || page >= PAYPAL_INVOICE_READ_MAX_PAGE} onClick={() => void (collection.permission.operation === PAYPAL_INVOICE_SEARCH_READ_OPERATION ? runSearch(page + 1) : runList(page + 1))}>Next page</button>
        </div>
        <PayPalInvoiceReadCollectionSummary collection={collection} onShow={runShow} showConfirmed={showConfirmed} busy={busy} />
      </>}
      {detail && <PayPalInvoiceReadDetailSummary detail={detail} />}
      <p className="bhg-paypal-invoice-read__boundary">This panel cannot create, update, send, schedule, cancel, delete, record payment, refund, or generate a QR code.</p>
    </section>
  );
}
