import { useState } from "react";
import "./paypal-catalog-products-read.css";

export const PAYPAL_CATALOG_PRODUCTS_LIST_OPERATION = "paypal.catalog.products.list.read";
export const PAYPAL_CATALOG_PRODUCTS_SHOW_OPERATION = "paypal.catalog.products.show.read";
export const PAYPAL_CATALOG_PRODUCTS_LIST_PROVIDER_OPERATION = "GET /v1/catalogs/products";
export const PAYPAL_CATALOG_PRODUCTS_SHOW_PROVIDER_OPERATION = "GET /v1/catalogs/products/{product_id}";
export const PAYPAL_CATALOG_PRODUCTS_READ_SCOPE = "https://uri.paypal.com/services/subscriptions";
export const PAYPAL_CATALOG_PRODUCTS_SCOPE_DESCRIPTION = "Create and manage products";
export const PAYPAL_CATALOG_PRODUCTS_PAGE_SIZE = 10;
export const PAYPAL_CATALOG_PRODUCTS_MAX_PAGE = 5;

export type SyntheticPayPalCatalogProduct = {
  product_id: string;
  label: string;
  type: "PHYSICAL" | "DIGITAL" | "SERVICE";
  create_time: string;
};

export type SyntheticPayPalCatalogProductSummary = {
  product_id: string;
  type: "PHYSICAL" | "DIGITAL" | "SERVICE";
  create_time: string;
  update_time?: string;
};

export type SyntheticPayPalCatalogProductsReadReceipt = {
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

type PermissionReceipt = {
  operation: string;
  provider_operation: string;
  exact_oauth_scope: string;
  scope_description: string;
  access: string;
  owner_confirmed: boolean;
  local_execution: string;
  provider_permission_state: string;
};

export type SyntheticPayPalCatalogProductsListResponse = {
  synthetic_only: boolean;
  page: number;
  page_size: number;
  has_more: boolean;
  permission: PermissionReceipt;
  products: SyntheticPayPalCatalogProduct[];
  receipt: SyntheticPayPalCatalogProductsReadReceipt;
};

export type SyntheticPayPalCatalogProductsShowResponse = {
  synthetic_only: boolean;
  permission: PermissionReceipt;
  product: SyntheticPayPalCatalogProductSummary;
  receipt: SyntheticPayPalCatalogProductsReadReceipt;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalCatalogProductsListRequest(input: { page: number; confirmReadOnlyList: boolean }) {
  if (!input.confirmReadOnlyList) {
    throw new Error("Confirm this synthetic-only read-only product list before continuing.");
  }
  if (!Number.isInteger(input.page) || input.page < 1 || input.page > PAYPAL_CATALOG_PRODUCTS_MAX_PAGE) {
    throw new Error(`Choose a product-list page from 1 through ${PAYPAL_CATALOG_PRODUCTS_MAX_PAGE}.`);
  }
  return { page: input.page, confirm_read_only_list: true };
}

export function buildSyntheticPayPalCatalogProductsShowRequest(input: { productID: string; confirmReadOnlyShow: boolean }) {
  if (!input.confirmReadOnlyShow) {
    throw new Error("Confirm this synthetic-only read-only product detail before continuing.");
  }
  if (!/^SYNTHETIC-PRODUCT-(00[1-9]|01[0-2])$/.test(input.productID)) {
    throw new Error("Select a product ID returned by the synthetic catalog list.");
  }
  return { product_id: input.productID, confirm_read_only_show: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Catalog Products read failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalCatalogProductsList(
  input: { page: number; confirmReadOnlyList: boolean },
  options: RequestOptions = {},
): Promise<SyntheticPayPalCatalogProductsListResponse> {
  const body = buildSyntheticPayPalCatalogProductsListRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/catalog/products/list", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalCatalogProductsListResponse>(response);
}

export async function requestSyntheticPayPalCatalogProductShow(
  input: { productID: string; confirmReadOnlyShow: boolean },
  options: RequestOptions = {},
): Promise<SyntheticPayPalCatalogProductsShowResponse> {
  const body = buildSyntheticPayPalCatalogProductsShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/catalog/products/show", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalCatalogProductsShowResponse>(response);
}

function CatalogProductsReceipt({ receipt, permission }: { receipt: SyntheticPayPalCatalogProductsReadReceipt; permission: PermissionReceipt }) {
  return (
    <details className="bhg-paypal-catalog__receipt">
      <summary>Redacted read receipt</summary>
      <dl>
        <div><dt>Operation</dt><dd><code>{receipt.operation}</code></dd></div>
        <div><dt>Provider endpoint</dt><dd><code>{receipt.provider_operation}</code></dd></div>
        <div><dt>OAuth scope</dt><dd><code>{receipt.exact_oauth_scope}</code></dd></div>
        <div><dt>Receipt digest</dt><dd><code>{receipt.receipt_sha256}</code></dd></div>
        <div><dt>Query digest</dt><dd><code>{receipt.query_sha256}</code></dd></div>
        <div><dt>Result digest</dt><dd><code>{receipt.result_sha256}</code></dd></div>
        <div><dt>Rows returned</dt><dd>{receipt.result_count} of at most {receipt.maximum_results}</dd></div>
        <div><dt>Local attempts</dt><dd>{receipt.provider_attempts}</dd></div>
        <div><dt>External provider contacted</dt><dd>{receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        <div><dt>Provider writes attempted</dt><dd>{receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
      </dl>
      <p>Response-only; not durably stored. Provider permission is {permission.provider_permission_state.replaceAll("_", " ")}.</p>
    </details>
  );
}

export function PayPalCatalogProductsListSummary({
  result,
  onShow,
  showConfirmed,
  showBusy,
}: {
  result: SyntheticPayPalCatalogProductsListResponse;
  onShow: (productID: string) => void;
  showConfirmed: boolean;
  showBusy: boolean;
}) {
  return (
    <div className="bhg-paypal-catalog__result" aria-label="Synthetic catalog product list">
      <header className="bhg-paypal-catalog__result-heading">
        <strong>Synthetic products · page {result.page}</strong>
        <span>{result.products.length} rows · maximum {result.page_size}</span>
      </header>
      {result.products.length === 0 ? <p>No products are present on this synthetic page.</p> : (
        <ul className="bhg-paypal-catalog__products">
          {result.products.map((product) => (
            <li key={product.product_id}>
              <div>
                <strong>{product.label}</strong>
                <span>{product.type} · created <time dateTime={product.create_time}>{new Date(product.create_time).toLocaleDateString()}</time></span>
                <code>{product.product_id}</code>
              </div>
              <button type="button" onClick={() => onShow(product.product_id)} disabled={!showConfirmed || showBusy}>
                {showBusy ? "Reading…" : `Show ${product.label} details`}
              </button>
            </li>
          ))}
        </ul>
      )}
      {result.has_more && <p>More synthetic rows are available on the next page; this panel stops after page {PAYPAL_CATALOG_PRODUCTS_MAX_PAGE}.</p>}
      <CatalogProductsReceipt receipt={result.receipt} permission={result.permission} />
    </div>
  );
}

export function PayPalCatalogProductShowSummary({ result }: { result: SyntheticPayPalCatalogProductsShowResponse }) {
  return (
    <div className="bhg-paypal-catalog__detail" aria-label="Synthetic catalog product detail">
      <h3>Redacted product detail</h3>
      <dl>
        <div><dt>Synthetic product ID</dt><dd><code>{result.product.product_id}</code></dd></div>
        <div><dt>Type</dt><dd>{result.product.type}</dd></div>
        <div><dt>Created</dt><dd><time dateTime={result.product.create_time}>{new Date(result.product.create_time).toLocaleString()}</time></dd></div>
        {result.product.update_time && <div><dt>Updated</dt><dd><time dateTime={result.product.update_time}>{new Date(result.product.update_time).toLocaleString()}</time></dd></div>}
      </dl>
      <p>Names, descriptions, categories, URLs, and action links are omitted.</p>
      <CatalogProductsReceipt receipt={result.receipt} permission={result.permission} />
    </div>
  );
}

export default function PayPalCatalogProductsReadPanel() {
  const [page, setPage] = useState(1);
  const [listConfirmed, setListConfirmed] = useState(false);
  const [showConfirmed, setShowConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [showing, setShowing] = useState("");
  const [error, setError] = useState("");
  const [listResult, setListResult] = useState<SyntheticPayPalCatalogProductsListResponse | null>(null);
  const [showResult, setShowResult] = useState<SyntheticPayPalCatalogProductsShowResponse | null>(null);

  const loadPage = async (requestedPage: number) => {
    setBusy(true);
    setError("");
    setListResult(null);
    setShowResult(null);
    try {
      const result = await requestSyntheticPayPalCatalogProductsList({ page: requestedPage, confirmReadOnlyList: listConfirmed });
      setPage(result.page);
      setListResult(result);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic product list could not be loaded.");
    } finally {
      setBusy(false);
    }
  };

  const showProduct = async (productID: string) => {
    setShowing(productID);
    setError("");
    setShowResult(null);
    try {
      setShowResult(await requestSyntheticPayPalCatalogProductShow({ productID, confirmReadOnlyShow: showConfirmed }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic product detail could not be loaded.");
    } finally {
      setShowing("");
    }
  };

  return (
    <section className="bhg-paypal-catalog" aria-labelledby="paypal-catalog-title">
      <header className="bhg-paypal-catalog__header">
        <div>
          <p className="bhg-paypal-catalog__eyebrow">F21 PAYPAL PORTFOLIO · CATALOG PRODUCTS</p>
          <h2 id="paypal-catalog-title">Review catalog products</h2>
        </div>
        <span>Read only</span>
      </header>
      <p className="bhg-paypal-catalog__disclosure">
        Synthetic rehearsal only. This panel reads deterministic local fixtures; it does not read credentials, contact PayPal, or change provider state. The documented OAuth scope can create and manage products, so its merchant permission is broader than these two fixed reads and remains unqualified. This does not enable provider access or change the P0 provider allowlist.
      </p>
      <div className="bhg-paypal-catalog__scope" aria-label="Documented PayPal operations and scope">
        <span>List operation <code>{PAYPAL_CATALOG_PRODUCTS_LIST_OPERATION}</code></span>
        <span>List endpoint <code>{PAYPAL_CATALOG_PRODUCTS_LIST_PROVIDER_OPERATION}</code></span>
        <span>Show operation <code>{PAYPAL_CATALOG_PRODUCTS_SHOW_OPERATION}</code></span>
        <span>Show endpoint <code>{PAYPAL_CATALOG_PRODUCTS_SHOW_PROVIDER_OPERATION}</code></span>
        <span>Exact documented OAuth scope <code>{PAYPAL_CATALOG_PRODUCTS_READ_SCOPE}</code></span>
        <span>PayPal scope description <code>{PAYPAL_CATALOG_PRODUCTS_SCOPE_DESCRIPTION}</code></span>
      </div>
      <p className="bhg-paypal-catalog__limits">
        Lists at most {PAYPAL_CATALOG_PRODUCTS_PAGE_SIZE} rows per page and stops at page {PAYPAL_CATALOG_PRODUCTS_MAX_PAGE}. Only generic labels, synthetic fixture IDs, product type, and timestamps are returned. Free text, categories, URLs, and action links are discarded.
      </p>
      <label className="bhg-paypal-catalog__consent">
        <input type="checkbox" checked={listConfirmed} disabled={busy} onChange={(event) => setListConfirmed(event.target.checked)} />
        <span>I confirm this synthetic-only read-only product list.</span>
      </label>
      <div className="bhg-paypal-catalog__actions">
        <button type="button" onClick={() => void loadPage(1)} disabled={busy || !listConfirmed}>
          {busy ? "Reading…" : "List synthetic products"}
        </button>
        {listResult && (
          <>
            <button type="button" onClick={() => void loadPage(page - 1)} disabled={busy || page <= 1}>Previous page</button>
            <button type="button" onClick={() => void loadPage(page + 1)} disabled={busy || !listResult.has_more || page >= PAYPAL_CATALOG_PRODUCTS_MAX_PAGE}>Next page</button>
          </>
        )}
      </div>
      {listResult && (
        <>
          <label className="bhg-paypal-catalog__consent">
            <input type="checkbox" checked={showConfirmed} disabled={Boolean(showing)} onChange={(event) => setShowConfirmed(event.target.checked)} />
            <span>I confirm this synthetic-only read-only product detail.</span>
          </label>
          <PayPalCatalogProductsListSummary result={listResult} onShow={showProduct} showConfirmed={showConfirmed} showBusy={Boolean(showing)} />
        </>
      )}
      {error && <p className="bhg-paypal-catalog__error" role="alert">{error}</p>}
      {showResult && <PayPalCatalogProductShowSummary result={showResult} />}
      <p className="bhg-paypal-catalog__boundary">No product creation, update, deletion, or subscription action is available in this slice.</p>
    </section>
  );
}
