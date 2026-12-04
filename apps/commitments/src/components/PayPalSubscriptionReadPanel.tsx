import { useState } from "react";
import "./paypal-subscription-read.css";

export const PAYPAL_SUBSCRIPTION_LIST_OPERATION = "paypal.subscriptions.list.read";
export const PAYPAL_SUBSCRIPTION_SHOW_OPERATION = "paypal.subscriptions.show.read";
export const PAYPAL_SUBSCRIPTION_LIST_PROVIDER_OPERATION = "GET /v1/billing/subscriptions";
export const PAYPAL_SUBSCRIPTION_SHOW_PROVIDER_OPERATION = "GET /v1/billing/subscriptions/{id}";
export const PAYPAL_SUBSCRIPTION_READ_SCOPE = "https://uri.paypal.com/services/subscriptions";
export const PAYPAL_SUBSCRIPTION_SCOPE_DESCRIPTION = "Manage plan and subscription";
export const PAYPAL_SUBSCRIPTION_PAGE_SIZE = 10;
export const PAYPAL_SUBSCRIPTION_MAX_PAGE = 5;

export type SyntheticPayPalSubscription = {
  subscription_id: string;
  label: string;
  status: string;
  plan_id: string;
  create_time: string;
  status_update_time?: string;
};

export type SyntheticPayPalSubscriptionSummary = {
  subscription_id: string;
  status: string;
  plan_id: string;
  quantity: string;
  start_time: string;
  create_time: string;
  update_time?: string;
  next_billing_time?: string;
  failed_payments_count: number;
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

export type SyntheticPayPalSubscriptionReadReceipt = {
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

export type SyntheticPayPalSubscriptionListResponse = {
  synthetic_only: boolean;
  page: number;
  page_size: number;
  has_more: boolean;
  permission: PermissionReceipt;
  items: SyntheticPayPalSubscription[];
  receipt: SyntheticPayPalSubscriptionReadReceipt;
};

export type SyntheticPayPalSubscriptionShowResponse = {
  synthetic_only: boolean;
  permission: PermissionReceipt;
  subscription: SyntheticPayPalSubscriptionSummary;
  receipt: SyntheticPayPalSubscriptionReadReceipt;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalSubscriptionListRequest(input: { page: number; confirmReadOnlyList: boolean }) {
  if (!input.confirmReadOnlyList) throw new Error("Confirm this synthetic-only read-only subscription list before continuing.");
  if (!Number.isInteger(input.page) || input.page < 1 || input.page > PAYPAL_SUBSCRIPTION_MAX_PAGE) {
    throw new Error(`Choose a subscription-list page from 1 through ${PAYPAL_SUBSCRIPTION_MAX_PAGE}.`);
  }
  return { page: input.page, confirm_read_only_list: true };
}

export function buildSyntheticPayPalSubscriptionShowRequest(input: { subscriptionID: string; confirmReadOnlyShow: boolean }) {
  if (!input.confirmReadOnlyShow) throw new Error("Confirm this synthetic-only read-only subscription detail before continuing.");
  if (!/^SYNTHETIC-SUBSCRIPTION-(00[1-9]|01[0-2])$/.test(input.subscriptionID)) {
    throw new Error("Select a subscription ID returned by the synthetic fixture list.");
  }
  return { subscription_id: input.subscriptionID, confirm_read_only_show: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `PayPal subscription read failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalSubscriptionList(
  input: { page: number; confirmReadOnlyList: boolean }, options: RequestOptions = {},
): Promise<SyntheticPayPalSubscriptionListResponse> {
  const body = buildSyntheticPayPalSubscriptionListRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/subscriptions/list", {
    method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalSubscriptionListResponse>(response);
}

export async function requestSyntheticPayPalSubscriptionShow(
  input: { subscriptionID: string; confirmReadOnlyShow: boolean }, options: RequestOptions = {},
): Promise<SyntheticPayPalSubscriptionShowResponse> {
  const body = buildSyntheticPayPalSubscriptionShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/subscriptions/show", {
    method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalSubscriptionShowResponse>(response);
}

function SubscriptionReceipt({ receipt, permission }: { receipt: SyntheticPayPalSubscriptionReadReceipt; permission: PermissionReceipt }) {
  return (
    <details className="bhg-paypal-subscription__receipt">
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
      <p>Response-only; not durably stored. Merchant permission is {permission.provider_permission_state.replaceAll("_", " ")}.</p>
    </details>
  );
}

export function PayPalSubscriptionListSummary({
  result, onShow, showConfirmed, showBusy,
}: {
  result: SyntheticPayPalSubscriptionListResponse;
  onShow: (subscriptionID: string) => void;
  showConfirmed: boolean;
  showBusy: boolean;
}) {
  return (
    <div className="bhg-paypal-subscription__result" aria-label="Synthetic subscription list">
      <header className="bhg-paypal-subscription__result-heading">
        <strong>Synthetic subscriptions · page {result.page}</strong><span>{result.items.length} rows · maximum {result.page_size}</span>
      </header>
      {result.items.length === 0 ? <p>No subscriptions are present on this synthetic page.</p> : (
        <ul className="bhg-paypal-subscription__items">
          {result.items.map((item) => (
            <li key={item.subscription_id}>
              <div>
                <strong>{item.label}</strong><span>{item.status} · plan <code>{item.plan_id}</code></span>
                <span>Created <time dateTime={item.create_time}>{new Date(item.create_time).toLocaleDateString()}</time></span>
                <code>{item.subscription_id}</code>
              </div>
              <button type="button" onClick={() => onShow(item.subscription_id)} disabled={!showConfirmed || showBusy}>
                {showBusy ? "Reading…" : `Review ${item.label}`}
              </button>
            </li>
          ))}
        </ul>
      )}
      {result.has_more && <p>More synthetic subscriptions are available; this panel stops after page {PAYPAL_SUBSCRIPTION_MAX_PAGE}.</p>}
      <SubscriptionReceipt receipt={result.receipt} permission={result.permission} />
    </div>
  );
}

export function PayPalSubscriptionShowSummary({ result }: { result: SyntheticPayPalSubscriptionShowResponse }) {
  const subscription = result.subscription;
  return (
    <div className="bhg-paypal-subscription__detail" aria-label="Synthetic subscription detail">
      <h3>Redacted subscription detail</h3>
      <dl>
        <div><dt>Synthetic subscription ID</dt><dd><code>{subscription.subscription_id}</code></dd></div>
        <div><dt>Status</dt><dd>{subscription.status}</dd></div>
        <div><dt>Synthetic plan ID</dt><dd><code>{subscription.plan_id}</code></dd></div>
        <div><dt>Quantity</dt><dd>{subscription.quantity}</dd></div>
        <div><dt>Created</dt><dd><time dateTime={subscription.create_time}>{new Date(subscription.create_time).toLocaleString()}</time></dd></div>
        {subscription.next_billing_time && <div><dt>Next billing time</dt><dd><time dateTime={subscription.next_billing_time}>{new Date(subscription.next_billing_time).toLocaleString()}</time></dd></div>}
        <div><dt>Failed payment count</dt><dd>{subscription.failed_payments_count}</dd></div>
      </dl>
      <p>Subscriber data, payment-source details, amounts, plan text, custom IDs, and action links are omitted.</p>
      <SubscriptionReceipt receipt={result.receipt} permission={result.permission} />
    </div>
  );
}

export default function PayPalSubscriptionReadPanel() {
  const [page, setPage] = useState(1);
  const [listConfirmed, setListConfirmed] = useState(false);
  const [showConfirmed, setShowConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [showing, setShowing] = useState("");
  const [error, setError] = useState("");
  const [listResult, setListResult] = useState<SyntheticPayPalSubscriptionListResponse | null>(null);
  const [showResult, setShowResult] = useState<SyntheticPayPalSubscriptionShowResponse | null>(null);

  const loadPage = async (requestedPage: number) => {
    setBusy(true); setError(""); setListResult(null); setShowResult(null);
    try {
      const result = await requestSyntheticPayPalSubscriptionList({ page: requestedPage, confirmReadOnlyList: listConfirmed });
      setPage(result.page); setListResult(result);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic subscription list could not be loaded.");
    } finally { setBusy(false); }
  };

  const showSubscription = async (subscriptionID: string) => {
    setShowing(subscriptionID); setError(""); setShowResult(null);
    try {
      setShowResult(await requestSyntheticPayPalSubscriptionShow({ subscriptionID, confirmReadOnlyShow: showConfirmed }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic subscription detail could not be loaded.");
    } finally { setShowing(""); }
  };

  return (
    <section className="bhg-paypal-subscription" aria-labelledby="paypal-subscription-title">
      <header className="bhg-paypal-subscription__header">
        <div><p className="bhg-paypal-subscription__eyebrow">F21 PAYPAL PORTFOLIO · SUBSCRIPTIONS</p><h2 id="paypal-subscription-title">Review subscriptions</h2></div>
        <span>Read only</span>
      </header>
      <p className="bhg-paypal-subscription__disclosure">
        Synthetic rehearsal only. This panel reads deterministic local fixtures; it does not read credentials, contact PayPal, or change provider state. The documented scope, “Manage plan &amp; subscription,” is shared by these reads and broader create, update, suspend, cancel, and capture operations. Merchant permission remains unqualified; none of those operations is available here.
      </p>
      <div className="bhg-paypal-subscription__scope" aria-label="Documented PayPal operations and scope">
        <span>List operation <code>{PAYPAL_SUBSCRIPTION_LIST_OPERATION}</code></span>
        <span>List endpoint <code>{PAYPAL_SUBSCRIPTION_LIST_PROVIDER_OPERATION}</code></span>
        <span>Detail operation <code>{PAYPAL_SUBSCRIPTION_SHOW_OPERATION}</code></span>
        <span>Detail endpoint <code>{PAYPAL_SUBSCRIPTION_SHOW_PROVIDER_OPERATION}</code></span>
        <span>Exact documented OAuth scope <code>{PAYPAL_SUBSCRIPTION_READ_SCOPE}</code></span>
        <span>PayPal scope description <code>{PAYPAL_SUBSCRIPTION_SCOPE_DESCRIPTION}</code></span>
      </div>
      <p className="bhg-paypal-subscription__limits">Lists at most {PAYPAL_SUBSCRIPTION_PAGE_SIZE} rows per page and stops at page {PAYPAL_SUBSCRIPTION_MAX_PAGE}. Detail accepts only fixed synthetic fixture IDs. Only status, synthetic IDs, quantity, dates, and failed-payment count are returned; subscriber data, payment-source details, amounts, plan text, custom IDs, and HATEOAS links are discarded.</p>
      <label className="bhg-paypal-subscription__consent">
        <input type="checkbox" checked={listConfirmed} disabled={busy} onChange={(event) => setListConfirmed(event.target.checked)} />
        <span>I confirm this synthetic-only read-only subscription list.</span>
      </label>
      <div className="bhg-paypal-subscription__actions">
        <button type="button" onClick={() => void loadPage(1)} disabled={busy || !listConfirmed}>{busy ? "Reading…" : "List synthetic subscriptions"}</button>
        {listResult && <>
          <button type="button" onClick={() => void loadPage(page - 1)} disabled={busy || page <= 1}>Previous page</button>
          <button type="button" onClick={() => void loadPage(page + 1)} disabled={busy || !listResult.has_more || page >= PAYPAL_SUBSCRIPTION_MAX_PAGE}>Next page</button>
        </>}
      </div>
      {listResult && <>
        <label className="bhg-paypal-subscription__consent">
          <input type="checkbox" checked={showConfirmed} disabled={Boolean(showing)} onChange={(event) => setShowConfirmed(event.target.checked)} />
          <span>I confirm this synthetic-only read-only subscription detail.</span>
        </label>
        <PayPalSubscriptionListSummary result={listResult} onShow={showSubscription} showConfirmed={showConfirmed} showBusy={Boolean(showing)} />
      </>}
      {error && <p className="bhg-paypal-subscription__error" role="alert">{error}</p>}
      {showResult && <PayPalSubscriptionShowSummary result={showResult} />}
      <p className="bhg-paypal-subscription__boundary">No subscription create, update, activation, suspension, cancellation, payment capture, or transaction listing is available in this slice.</p>
    </section>
  );
}
