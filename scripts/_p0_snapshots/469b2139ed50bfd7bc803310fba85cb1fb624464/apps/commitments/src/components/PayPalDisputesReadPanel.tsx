import { useState } from "react";
import "./paypal-disputes-read.css";

export const PAYPAL_DISPUTES_LIST_OPERATION = "paypal.disputes.list.read";
export const PAYPAL_DISPUTES_SHOW_OPERATION = "paypal.disputes.show.read";
export const PAYPAL_DISPUTES_LIST_PROVIDER_OPERATION = "GET /v1/customer/disputes";
export const PAYPAL_DISPUTES_SHOW_PROVIDER_OPERATION = "GET /v1/customer/disputes/{id}";
export const PAYPAL_DISPUTES_READ_SCOPE = "https://uri.paypal.com/services/disputes/read-seller";
export const PAYPAL_DISPUTES_WRITE_SCOPE = "https://uri.paypal.com/services/disputes/update-seller";
export const PAYPAL_DISPUTES_SCOPE_DESCRIPTION = "Seller-side dispute read scope shared by list and detail";
export const PAYPAL_DISPUTES_PAGE_SIZE = 10;
export const PAYPAL_DISPUTES_MAX_PAGE = 5;

export type SyntheticPayPalDispute = {
  dispute_id: string;
  label: string;
  reason: string;
  status: string;
  dispute_state: string;
  dispute_life_cycle_stage: string;
  dispute_channel: string;
  dispute_amount: { currency_code: string; value: string };
  create_time: string;
  update_time?: string;
  seller_response_due_date?: string;
};

export type SyntheticPayPalDisputeSummary = Omit<SyntheticPayPalDispute, "label">;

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

export type SyntheticPayPalDisputesReadReceipt = {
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

export type SyntheticPayPalDisputesListResponse = {
  synthetic_only: boolean;
  page: number;
  page_size: number;
  has_more: boolean;
  permission: PermissionReceipt;
  items: SyntheticPayPalDispute[];
  receipt: SyntheticPayPalDisputesReadReceipt;
};

export type SyntheticPayPalDisputesShowResponse = {
  synthetic_only: boolean;
  permission: PermissionReceipt;
  dispute: SyntheticPayPalDisputeSummary;
  receipt: SyntheticPayPalDisputesReadReceipt;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalDisputesListRequest(input: { page: number; confirmReadOnlyList: boolean }) {
  if (!input.confirmReadOnlyList) throw new Error("Confirm this synthetic-only read-only dispute list before continuing.");
  if (!Number.isInteger(input.page) || input.page < 1 || input.page > PAYPAL_DISPUTES_MAX_PAGE) {
    throw new Error(`Choose a dispute-list page from 1 through ${PAYPAL_DISPUTES_MAX_PAGE}.`);
  }
  return { page: input.page, confirm_read_only_list: true };
}

export function buildSyntheticPayPalDisputeShowRequest(input: { disputeID: string; confirmReadOnlyShow: boolean }) {
  if (!input.confirmReadOnlyShow) throw new Error("Confirm this synthetic-only read-only dispute detail before continuing.");
  if (!/^SYNTHETIC-DISPUTE-(00[1-9]|01[0-2])$/.test(input.disputeID)) {
    throw new Error("Select a dispute ID returned by the synthetic fixture list.");
  }
  return { dispute_id: input.disputeID, confirm_read_only_show: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `PayPal Disputes read failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalDisputesList(
  input: { page: number; confirmReadOnlyList: boolean }, options: RequestOptions = {},
): Promise<SyntheticPayPalDisputesListResponse> {
  const body = buildSyntheticPayPalDisputesListRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/disputes/list", {
    method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalDisputesListResponse>(response);
}

export async function requestSyntheticPayPalDisputeShow(
  input: { disputeID: string; confirmReadOnlyShow: boolean }, options: RequestOptions = {},
): Promise<SyntheticPayPalDisputesShowResponse> {
  const body = buildSyntheticPayPalDisputeShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/disputes/show", {
    method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalDisputesShowResponse>(response);
}

function DisputesReceipt({ receipt, permission }: { receipt: SyntheticPayPalDisputesReadReceipt; permission: PermissionReceipt }) {
  return (
    <details className="bhg-paypal-disputes__receipt">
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

export function PayPalDisputesListSummary({
  result, onShow, showConfirmed, showBusy,
}: {
  result: SyntheticPayPalDisputesListResponse;
  onShow: (disputeID: string) => void;
  showConfirmed: boolean;
  showBusy: boolean;
}) {
  return (
    <div className="bhg-paypal-disputes__result" aria-label="Synthetic dispute list">
      <header className="bhg-paypal-disputes__result-heading">
        <strong>Synthetic disputes · page {result.page}</strong><span>{result.items.length} rows · maximum {result.page_size}</span>
      </header>
      {result.items.length === 0 ? <p>No disputes are present on this synthetic page.</p> : (
        <ul className="bhg-paypal-disputes__items">
          {result.items.map((item) => (
            <li key={item.dispute_id}>
              <div>
                <strong>{item.label}</strong><span>{item.status} · {item.reason.replaceAll("_", " ")}</span>
                <span>{item.dispute_amount.currency_code} {item.dispute_amount.value} · created <time dateTime={item.create_time}>{new Date(item.create_time).toLocaleDateString()}</time></span>
                {item.seller_response_due_date && <span>Seller response due <time dateTime={item.seller_response_due_date}>{new Date(item.seller_response_due_date).toLocaleDateString()}</time></span>}
                <code>{item.dispute_id}</code>
              </div>
              <button type="button" disabled={!showConfirmed || showBusy} onClick={() => onShow(item.dispute_id)}>
                {showBusy ? "Reading…" : `Review ${item.label}`}
              </button>
            </li>
          ))}
        </ul>
      )}
      {result.has_more && <p>More synthetic cases are available; this panel stops after page {PAYPAL_DISPUTES_MAX_PAGE}.</p>}
      <DisputesReceipt receipt={result.receipt} permission={result.permission} />
    </div>
  );
}

export function PayPalDisputeShowSummary({ result }: { result: SyntheticPayPalDisputesShowResponse }) {
  const dispute = result.dispute;
  return (
    <div className="bhg-paypal-disputes__detail" aria-label="Synthetic dispute detail">
      <h3>Redacted dispute detail</h3>
      <dl>
        <div><dt>Synthetic dispute ID</dt><dd><code>{dispute.dispute_id}</code></dd></div>
        <div><dt>Status</dt><dd>{dispute.status}</dd></div>
        <div><dt>Reason</dt><dd>{dispute.reason.replaceAll("_", " ")}</dd></div>
        <div><dt>Lifecycle stage</dt><dd>{dispute.dispute_life_cycle_stage}</dd></div>
        <div><dt>State</dt><dd>{dispute.dispute_state}</dd></div>
        <div><dt>Amount</dt><dd>{dispute.dispute_amount.currency_code} {dispute.dispute_amount.value}</dd></div>
        {dispute.seller_response_due_date && <div><dt>Seller response due</dt><dd><time dateTime={dispute.seller_response_due_date}>{new Date(dispute.seller_response_due_date).toLocaleString()}</time></dd></div>}
      </dl>
      <p>Party and transaction data, messages, evidence, documents, and action links are omitted.</p>
      <DisputesReceipt receipt={result.receipt} permission={result.permission} />
    </div>
  );
}

export default function PayPalDisputesReadPanel() {
  const [page, setPage] = useState(1);
  const [listConfirmed, setListConfirmed] = useState(false);
  const [showConfirmed, setShowConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [showing, setShowing] = useState("");
  const [error, setError] = useState("");
  const [listResult, setListResult] = useState<SyntheticPayPalDisputesListResponse | null>(null);
  const [showResult, setShowResult] = useState<SyntheticPayPalDisputesShowResponse | null>(null);

  const loadPage = async (requestedPage: number) => {
    setBusy(true); setError(""); setListResult(null); setShowResult(null);
    try {
      const result = await requestSyntheticPayPalDisputesList({ page: requestedPage, confirmReadOnlyList: listConfirmed });
      setPage(result.page); setListResult(result);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic dispute list could not be loaded.");
    } finally { setBusy(false); }
  };

  const showDispute = async (disputeID: string) => {
    setShowing(disputeID); setError(""); setShowResult(null);
    try {
      setShowResult(await requestSyntheticPayPalDisputeShow({ disputeID, confirmReadOnlyShow: showConfirmed }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic dispute detail could not be loaded.");
    } finally { setShowing(""); }
  };

  return (
    <section className="bhg-paypal-disputes" aria-labelledby="paypal-disputes-title">
      <header className="bhg-paypal-disputes__header">
        <div><p className="bhg-paypal-disputes__eyebrow">F21 PAYPAL PORTFOLIO · DISPUTES</p><h2 id="paypal-disputes-title">Review disputes</h2></div>
        <span>Read only</span>
      </header>
      <p className="bhg-paypal-disputes__disclosure">
        Synthetic rehearsal only. This panel reads deterministic local fixtures; it does not read credentials, contact PayPal, or change provider state. The seller read scope is shared by list and detail and can expose broader dispute case data such as messages and evidence. Merchant permission is unqualified. Seller updates use a separate scope and are unavailable here.
      </p>
      <div className="bhg-paypal-disputes__scope" aria-label="Documented PayPal operations and scope">
        <span>List operation <code>{PAYPAL_DISPUTES_LIST_OPERATION}</code></span>
        <span>List endpoint <code>{PAYPAL_DISPUTES_LIST_PROVIDER_OPERATION}</code></span>
        <span>Detail operation <code>{PAYPAL_DISPUTES_SHOW_OPERATION}</code></span>
        <span>Detail endpoint <code>{PAYPAL_DISPUTES_SHOW_PROVIDER_OPERATION}</code></span>
        <span>Exact seller-read OAuth scope <code>{PAYPAL_DISPUTES_READ_SCOPE}</code></span>
        <span>Scope relationship <code>{PAYPAL_DISPUTES_SCOPE_DESCRIPTION}</code></span>
        <span>Separate seller-update OAuth scope (not used) <code>{PAYPAL_DISPUTES_WRITE_SCOPE}</code></span>
      </div>
      <p className="bhg-paypal-disputes__limits">At most {PAYPAL_DISPUTES_PAGE_SIZE} rows per page, page cap {PAYPAL_DISPUTES_MAX_PAGE}, and only fixed synthetic IDs are accepted. The list and detail expose allowlisted case status, reason, dates, and amount; messages, party data, transaction identifiers, evidence, document URLs, and action links are discarded.</p>
      <label className="bhg-paypal-disputes__consent">
        <input type="checkbox" checked={listConfirmed} disabled={busy} onChange={(event) => setListConfirmed(event.target.checked)} />
        <span>I confirm this synthetic-only read-only dispute list.</span>
      </label>
      <div className="bhg-paypal-disputes__actions">
        <button type="button" onClick={() => void loadPage(1)} disabled={busy || !listConfirmed}>{busy ? "Reading…" : "List synthetic disputes"}</button>
        {listResult && <>
          <button type="button" onClick={() => void loadPage(page - 1)} disabled={busy || page <= 1}>Previous page</button>
          <button type="button" onClick={() => void loadPage(page + 1)} disabled={busy || !listResult.has_more || page >= PAYPAL_DISPUTES_MAX_PAGE}>Next page</button>
        </>}
      </div>
      {listResult && <>
        <label className="bhg-paypal-disputes__consent">
          <input type="checkbox" checked={showConfirmed} disabled={Boolean(showing)} onChange={(event) => setShowConfirmed(event.target.checked)} />
          <span>I confirm this synthetic-only read-only dispute detail.</span>
        </label>
        <PayPalDisputesListSummary result={listResult} onShow={showDispute} showConfirmed={showConfirmed} showBusy={Boolean(showing)} />
      </>}
      {error && <p className="bhg-paypal-disputes__error" role="alert">{error}</p>}
      {showResult && <PayPalDisputeShowSummary result={showResult} />}
      <p className="bhg-paypal-disputes__boundary">This slice cannot submit evidence, message a buyer, respond to a claim, or modify dispute state.</p>
    </section>
  );
}
