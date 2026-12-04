import { useState } from "react";
import "./paypal-invoice-template-read.css";

export const PAYPAL_INVOICE_TEMPLATE_READ_OPERATION = "paypal.invoice.template.list.read";
export const PAYPAL_INVOICE_TEMPLATE_READ_PROVIDER_OPERATION = "GET /v2/invoicing/templates";
export const PAYPAL_INVOICE_TEMPLATE_READ_SCOPE = "https://uri.paypal.com/services/invoicing/invoices/read";
export const PAYPAL_INVOICE_TEMPLATE_READ_PAGE_SIZE = 10;
export const PAYPAL_INVOICE_TEMPLATE_READ_MAX_PAGE = 5;

export type SyntheticPayPalInvoiceTemplateRow = {
  label: string;
  reference: string;
  default_template: boolean;
};

export type SyntheticPayPalInvoiceTemplateList = {
  synthetic_only: boolean;
  page: number;
  page_size: number;
  permission: {
    operation: string;
    provider_operation: string;
    exact_oauth_scope: string;
    access: string;
    owner_confirmed: boolean;
    local_execution: string;
    provider_permission_state: string;
  };
  templates: SyntheticPayPalInvoiceTemplateRow[];
  receipt: {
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
    page: number;
    provider_attempts: number;
    provider: string;
    synthetic_only: boolean;
    read_only: boolean;
    external_provider_contacted: boolean;
    provider_writes_attempted: boolean;
    has_more: boolean;
  };
};

export type SyntheticPayPalInvoiceTemplateReadInput = {
  page?: number;
  confirmReadOnlyList: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalInvoiceTemplateReadRequest(input: SyntheticPayPalInvoiceTemplateReadInput) {
  if (!input.confirmReadOnlyList) {
    throw new Error("Confirm the synthetic-only read-only template list before continuing.");
  }
  const page = input.page ?? 1;
  if (!Number.isInteger(page) || page < 1 || page > PAYPAL_INVOICE_TEMPLATE_READ_MAX_PAGE) {
    throw new Error("Choose a template page from 1 through 5.");
  }
  return { page, confirm_read_only_list: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Template list request failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalInvoiceTemplateRead(
  input: SyntheticPayPalInvoiceTemplateReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalInvoiceTemplateList> {
  const body = buildSyntheticPayPalInvoiceTemplateReadRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/invoice-templates/list", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalInvoiceTemplateList>(response);
}

export function PayPalInvoiceTemplateListSummary({ listing }: { listing: SyntheticPayPalInvoiceTemplateList }) {
  return (
    <div className="bhg-paypal-template__result" aria-label="Synthetic PayPal invoice-template list">
      <div className="bhg-paypal-template__result-heading">
        <strong>Deterministic synthetic template sample</strong>
        <span>Page {listing.page} · {listing.templates.length} rows{listing.receipt.has_more ? " · more available" : ""}</span>
      </div>
      {listing.templates.length === 0 ? (
        <p>No synthetic templates are available on this page.</p>
      ) : (
        <div className="bhg-paypal-template__rows">
          {listing.templates.map((template) => (
            <article key={template.reference}>
              <strong>{template.label}</strong>
              <code>{template.reference}</code>
              <span>{template.default_template ? "Default" : "Not default"}</span>
            </article>
          ))}
        </div>
      )}
      <details className="bhg-paypal-template__receipt">
        <summary>Redacted template-list receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{listing.receipt.receipt_id}</code></dd></div>
          <div><dt>Operation</dt><dd><code>{listing.receipt.operation}</code></dd></div>
          <div><dt>Documented provider operation</dt><dd><code>{listing.receipt.provider_operation}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{listing.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Query digest</dt><dd><code>{listing.receipt.query_sha256}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{listing.receipt.result_sha256}</code></dd></div>
          <div><dt>Receipt digest</dt><dd><code>{listing.receipt.receipt_sha256}</code></dd></div>
          <div><dt>External provider contacted</dt><dd>{listing.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Response-only; not durably stored. Provider permission is {listing.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </div>
  );
}

export default function PayPalInvoiceTemplateReadPanel() {
  const [page, setPage] = useState(1);
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [listing, setListing] = useState<SyntheticPayPalInvoiceTemplateList | null>(null);

  const readPage = async (requestedPage: number) => {
    setBusy(true);
    setError("");
    setListing(null);
    try {
      const nextListing = await requestSyntheticPayPalInvoiceTemplateRead({ page: requestedPage, confirmReadOnlyList: confirmed });
      setPage(nextListing.page);
      setListing(nextListing);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic template list could not be loaded.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-template" aria-labelledby="paypal-template-title">
      <header className="bhg-paypal-template__header">
        <div>
          <p className="bhg-paypal-template__eyebrow">F21 PAYPAL PORTFOLIO · TEMPLATE LIST</p>
          <h2 id="paypal-template-title">Review invoice-template metadata</h2>
        </div>
        <span>Read only</span>
      </header>
      <p className="bhg-paypal-template__disclosure">
        Synthetic rehearsal only. This standalone sample uses deterministic local fixtures; it does not read credentials or contact PayPal. It is not connected to a merchant account, and provider permission remains unqualified.
      </p>
      <div className="bhg-paypal-template__scope">
        <span>Operation <code>{PAYPAL_INVOICE_TEMPLATE_READ_OPERATION}</code></span>
        <span>Documented provider operation <code>{PAYPAL_INVOICE_TEMPLATE_READ_PROVIDER_OPERATION}</code></span>
        <span>Exact OAuth scope <code>{PAYPAL_INVOICE_TEMPLATE_READ_SCOPE}</code></span>
      </div>
      <p className="bhg-paypal-template__limit">
        At most {PAYPAL_INVOICE_TEMPLATE_READ_PAGE_SIZE} rows per page, up to {PAYPAL_INVOICE_TEMPLATE_READ_MAX_PAGE} pages. The local request uses PayPal&apos;s <code>fields=none</code> mode; this view shows generic labels and one-way references only. Names and merchant contact details are omitted.
      </p>
      <label className="bhg-paypal-template__consent">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => setConfirmed(event.target.checked)} />
        <span>I confirm this synthetic-only read-only template preview.</span>
      </label>
      <div className="bhg-paypal-template__actions">
        <button type="button" onClick={() => void readPage(page)} disabled={busy || !confirmed}>
          {busy ? "Reading synthetic sample…" : `Read synthetic page ${page}`}
        </button>
        {listing?.receipt.has_more && page < PAYPAL_INVOICE_TEMPLATE_READ_MAX_PAGE && (
          <button type="button" onClick={() => void readPage(page + 1)} disabled={busy}>
            Read next page
          </button>
        )}
        {page > 1 && (
          <button type="button" onClick={() => void readPage(page - 1)} disabled={busy}>
            Previous page
          </button>
        )}
      </div>
      {error && <p className="bhg-paypal-template__error" role="alert">{error}</p>}
      {listing && <PayPalInvoiceTemplateListSummary listing={listing} />}
      <p className="bhg-paypal-template__boundary">No template create, replace, delete, invoice association, invoice sending, or payment recording action is available in this slice.</p>
    </section>
  );
}
