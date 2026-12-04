import { useRef, useState } from "react";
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
const disputeIDPattern = /^SYNTHETIC-DISPUTE-(00[1-9]|01[0-2])$/;
const sha256Pattern = /^[a-f0-9]{64}$/;
const utcTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/;
const amountPattern = /^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$/;
const disputeReasons = new Set([
  "MERCHANDISE_OR_SERVICE_NOT_RECEIVED", "MERCHANDISE_OR_SERVICE_NOT_AS_DESCRIBED", "UNAUTHORISED",
  "CREDIT_NOT_PROCESSED", "DUPLICATE_TRANSACTION", "INCORRECT_AMOUNT", "PAYMENT_BY_OTHER_MEANS",
  "CANCELED_RECURRING_BILLING", "PROBLEM_WITH_REMITTANCE", "OTHER",
]);
const disputeStatuses = new Set(["OPEN", "WAITING_FOR_BUYER_RESPONSE", "WAITING_FOR_SELLER_RESPONSE", "UNDER_REVIEW", "RESOLVED", "OTHER"]);
const disputeStates = new Set(["OPEN_INQUIRIES", "REQUIRED_ACTION", "REQUIRED_OTHER_PARTY_ACTION", "UNDER_PAYPAL_REVIEW", "APPEALABLE", "RESOLVED"]);
const disputeStages = new Set(["INQUIRY", "CHARGEBACK", "PRE_ARBITRATION", "ARBITRATION"]);
const disputeChannels = new Set(["INTERNAL", "EXTERNAL", "ALERT"]);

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
  if (!disputeIDPattern.test(input.disputeID)) {
    throw new Error("Select a dispute ID returned by the synthetic fixture list.");
  }
  return { dispute_id: input.disputeID, confirm_read_only_show: true };
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasExactKeys(value: Record<string, unknown>, required: string[], optional: string[] = []): boolean {
  const keys = Object.keys(value);
  return required.every((key) => Object.hasOwn(value, key)) &&
    keys.every((key) => required.includes(key) || optional.includes(key));
}

function isUTCTimestamp(value: unknown): value is string {
  return typeof value === "string" && utcTimestampPattern.test(value) && Number.isFinite(Date.parse(value));
}

function isDispute(value: unknown, listOrdinal?: number, expectedID?: string): boolean {
  if (!isRecord(value) || !hasExactKeys(value, [
    "dispute_id", "reason", "status", "dispute_state", "dispute_life_cycle_stage", "dispute_channel",
    "dispute_amount", "create_time", ...(listOrdinal === undefined ? [] : ["label"]),
  ], ["update_time", "seller_response_due_date"]) ||
    typeof value.dispute_id !== "string" || !disputeIDPattern.test(value.dispute_id) ||
    (expectedID !== undefined && value.dispute_id !== expectedID) ||
    (listOrdinal !== undefined && value.label !== `Dispute ${String(listOrdinal).padStart(2, "0")}`) ||
    typeof value.reason !== "string" || !disputeReasons.has(value.reason) ||
    typeof value.status !== "string" || !disputeStatuses.has(value.status) ||
    typeof value.dispute_state !== "string" || !disputeStates.has(value.dispute_state) ||
    typeof value.dispute_life_cycle_stage !== "string" || !disputeStages.has(value.dispute_life_cycle_stage) ||
    typeof value.dispute_channel !== "string" || !disputeChannels.has(value.dispute_channel) ||
    !isRecord(value.dispute_amount) || !hasExactKeys(value.dispute_amount, ["currency_code", "value"]) ||
    typeof value.dispute_amount.currency_code !== "string" || !/^[A-Z]{3}$/.test(value.dispute_amount.currency_code) ||
    typeof value.dispute_amount.value !== "string" || !amountPattern.test(value.dispute_amount.value) ||
    !isUTCTimestamp(value.create_time)) return false;
  if (value.update_time !== undefined && (!isUTCTimestamp(value.update_time) ||
    Date.parse(value.update_time) < Date.parse(value.create_time))) return false;
  return value.seller_response_due_date === undefined || isUTCTimestamp(value.seller_response_due_date);
}

function isPermission(value: unknown, operation: string, providerOperation: string): boolean {
  return isRecord(value) && hasExactKeys(value, [
    "operation", "provider_operation", "exact_oauth_scope", "scope_description", "access",
    "owner_confirmed", "local_execution", "provider_permission_state",
  ]) && value.operation === operation && value.provider_operation === providerOperation &&
    value.exact_oauth_scope === PAYPAL_DISPUTES_READ_SCOPE &&
    value.scope_description === PAYPAL_DISPUTES_SCOPE_DESCRIPTION && value.access === "read_only" &&
    value.owner_confirmed === true && value.local_execution === "deterministic_synthetic_fake" &&
    value.provider_permission_state === "not_qualified";
}

function isReceipt(value: unknown, operation: string, providerOperation: string,
  count: number, maximum: number, hasMore: boolean, page?: number): boolean {
  return isRecord(value) && hasExactKeys(value, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "provider_operation", "exact_oauth_scope",
    "query_sha256", "result_sha256", "result_count", "maximum_results", "provider_attempts", "provider",
    "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted", "has_more",
    ...(page === undefined ? [] : ["page"]),
  ]) && typeof value.receipt_id === "string" && /^pdr_[a-f0-9]{24}$/.test(value.receipt_id) &&
    typeof value.receipt_sha256 === "string" && sha256Pattern.test(value.receipt_sha256) &&
    value.receipt_id === `pdr_${value.receipt_sha256.slice(0, 24)}` &&
    isUTCTimestamp(value.created_at) && value.operation === operation &&
    value.provider_operation === providerOperation && value.exact_oauth_scope === PAYPAL_DISPUTES_READ_SCOPE &&
    typeof value.query_sha256 === "string" && sha256Pattern.test(value.query_sha256) &&
    typeof value.result_sha256 === "string" && sha256Pattern.test(value.result_sha256) &&
    value.result_count === count && value.maximum_results === maximum && value.page === page &&
    Number.isInteger(value.provider_attempts) && Number(value.provider_attempts) >= 1 &&
    Number(value.provider_attempts) <= 2 && value.provider === "deterministic_synthetic_fake" &&
    value.synthetic_only === true && value.read_only === true &&
    value.external_provider_contacted === false && value.provider_writes_attempted === false &&
    value.has_more === hasMore;
}

function isListResponse(value: unknown, page: number): value is SyntheticPayPalDisputesListResponse {
  if (!isRecord(value) || !hasExactKeys(value, ["synthetic_only", "page", "page_size", "has_more", "permission", "items", "receipt"]) ||
    value.synthetic_only !== true || value.page !== page || value.page_size !== PAYPAL_DISPUTES_PAGE_SIZE ||
    typeof value.has_more !== "boolean" || !Array.isArray(value.items) ||
    value.items.length > PAYPAL_DISPUTES_PAGE_SIZE ||
    !value.items.every((item, index) => isDispute(item, index + 1)) ||
    new Set(value.items.map((item) => item.dispute_id)).size !== value.items.length) return false;
  return isPermission(value.permission, PAYPAL_DISPUTES_LIST_OPERATION, PAYPAL_DISPUTES_LIST_PROVIDER_OPERATION) &&
    isReceipt(value.receipt, PAYPAL_DISPUTES_LIST_OPERATION, PAYPAL_DISPUTES_LIST_PROVIDER_OPERATION,
      value.items.length, PAYPAL_DISPUTES_PAGE_SIZE, value.has_more, page);
}

function isShowResponse(value: unknown, disputeID: string): value is SyntheticPayPalDisputesShowResponse {
  return isRecord(value) && hasExactKeys(value, ["synthetic_only", "permission", "dispute", "receipt"]) &&
    value.synthetic_only === true && isDispute(value.dispute, undefined, disputeID) &&
    isPermission(value.permission, PAYPAL_DISPUTES_SHOW_OPERATION, PAYPAL_DISPUTES_SHOW_PROVIDER_OPERATION) &&
    isReceipt(value.receipt, PAYPAL_DISPUTES_SHOW_OPERATION, PAYPAL_DISPUTES_SHOW_PROVIDER_OPERATION, 1, 1, false);
}

async function sha256Hex(text: string): Promise<string> {
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function readJSON(path: string, body: object, fetcher: typeof fetch): Promise<unknown> {
  let response: Response;
  try {
    response = await fetcher(path, {
      method: "POST", credentials: "same-origin", cache: "no-store",
      headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The local dispute read could not be reached; current state is UNKNOWN.");
  }
  if (!response.ok) throw new Error(`The local dispute read was denied or failed (HTTP ${response.status}); current state is UNKNOWN.`);
  try {
    return await response.json();
  } catch {
    throw new Error("The local dispute response was malformed; current state is UNKNOWN.");
  }
}

export async function requestSyntheticPayPalDisputesList(
  input: { page: number; confirmReadOnlyList: boolean }, options: RequestOptions = {},
): Promise<SyntheticPayPalDisputesListResponse> {
  const body = buildSyntheticPayPalDisputesListRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const result = await readJSON("/api/v1/execution/paypal/disputes/list", body, fetcher);
  if (!isListResponse(result, body.page)) throw new Error("The local dispute list did not match the redacted contract; current state is UNKNOWN.");
  try {
    const query = `bhg/paypal-disputes-list-query/v1\n${PAYPAL_DISPUTES_LIST_PROVIDER_OPERATION}\n${body.page}\n${PAYPAL_DISPUTES_PAGE_SIZE}`;
    const resultJSON = JSON.stringify({ page: result.page, items: result.items, has_more: result.has_more });
    if (result.receipt.query_sha256 !== await sha256Hex(query) ||
      result.receipt.result_sha256 !== await sha256Hex(resultJSON)) throw new Error("digest mismatch");
  } catch {
    throw new Error("The local dispute list digests did not match the exact query and rows; current state is UNKNOWN.");
  }
  return result;
}

export async function requestSyntheticPayPalDisputeShow(
  input: { disputeID: string; confirmReadOnlyShow: boolean }, options: RequestOptions = {},
): Promise<SyntheticPayPalDisputesShowResponse> {
  const body = buildSyntheticPayPalDisputeShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const result = await readJSON("/api/v1/execution/paypal/disputes/show", body, fetcher);
  if (!isShowResponse(result, body.dispute_id)) throw new Error("The local dispute detail did not match the redacted contract; current state is UNKNOWN.");
  try {
    const identifier = await sha256Hex(`bhg/paypal-dispute-query-id/v1\n${body.dispute_id}`);
    const query = `bhg/paypal-dispute-show-query/v1\n${PAYPAL_DISPUTES_SHOW_PROVIDER_OPERATION}\n${identifier}`;
    if (result.receipt.query_sha256 !== await sha256Hex(query) ||
      result.receipt.result_sha256 !== await sha256Hex(JSON.stringify(result.dispute))) throw new Error("digest mismatch");
  } catch {
    throw new Error("The local dispute detail digests did not match the exact query and case; current state is UNKNOWN.");
  }
  return result;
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
  const readInFlight = useRef(false);
  const deliberateListConsent = useRef(false);
  const deliberateShowConsent = useRef(false);
  const currentListIDs = useRef(new Set<string>());
  const currentListPage = useRef<number | null>(null);

  const loadPage = async (requestedPage: number) => {
    if (readInFlight.current || !listConfirmed || !deliberateListConsent.current ||
      (requestedPage !== 1 && (currentListPage.current === null ||
        Math.abs(requestedPage - currentListPage.current) !== 1))) return;
    readInFlight.current = true;
    deliberateListConsent.current = false;
    deliberateShowConsent.current = false;
    currentListIDs.current = new Set();
    currentListPage.current = null;
    setListConfirmed(false);
    setShowConfirmed(false);
    setBusy(true); setError(""); setListResult(null); setShowResult(null);
    try {
      const result = await requestSyntheticPayPalDisputesList({ page: requestedPage, confirmReadOnlyList: listConfirmed });
      currentListIDs.current = new Set(result.items.map((item) => item.dispute_id));
      currentListPage.current = result.page;
      setPage(result.page); setListResult(result);
    } catch {
      setError("The synthetic dispute list could not be completed; current state is UNKNOWN. Confirm again before another local read.");
    } finally { readInFlight.current = false; setBusy(false); }
  };

  const showDispute = async (disputeID: string) => {
    if (readInFlight.current || !showConfirmed || !deliberateShowConsent.current ||
      !currentListIDs.current.has(disputeID)) return;
    readInFlight.current = true;
    deliberateShowConsent.current = false;
    setShowConfirmed(false);
    setShowing(disputeID); setError(""); setShowResult(null);
    try {
      setShowResult(await requestSyntheticPayPalDisputeShow({ disputeID, confirmReadOnlyShow: showConfirmed }));
    } catch {
      setError("The synthetic dispute detail could not be completed; current state is UNKNOWN. Confirm again before another local read.");
    } finally { readInFlight.current = false; setShowing(""); }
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
        <input type="checkbox" checked={listConfirmed} disabled={busy || Boolean(showing)} onChange={(event) => {
          if (readInFlight.current) return;
          deliberateListConsent.current = event.target.checked;
          setListConfirmed(event.target.checked);
        }} />
        <span>I confirm this synthetic-only read-only dispute list.</span>
      </label>
      <div className="bhg-paypal-disputes__actions">
        <button type="button" onClick={() => void loadPage(1)} disabled={busy || Boolean(showing) || !listConfirmed}>{busy ? "Reading…" : "List synthetic disputes"}</button>
        {listResult && <>
          <button type="button" onClick={() => void loadPage(page - 1)} disabled={busy || Boolean(showing) || !listConfirmed || page <= 1}>Previous page</button>
          <button type="button" onClick={() => void loadPage(page + 1)} disabled={busy || Boolean(showing) || !listConfirmed || !listResult.has_more || page >= PAYPAL_DISPUTES_MAX_PAGE}>Next page</button>
        </>}
      </div>
      {listResult && <>
        <label className="bhg-paypal-disputes__consent">
          <input type="checkbox" checked={showConfirmed} disabled={busy || Boolean(showing)} onChange={(event) => {
            if (readInFlight.current) return;
            deliberateShowConsent.current = event.target.checked;
            setShowConfirmed(event.target.checked);
          }} />
          <span>I confirm this synthetic-only read-only dispute detail.</span>
        </label>
        <PayPalDisputesListSummary result={listResult} onShow={showDispute} showConfirmed={showConfirmed} showBusy={busy || Boolean(showing)} />
      </>}
      {error && <p className="bhg-paypal-disputes__error" role="alert">{error}</p>}
      {showResult && <PayPalDisputeShowSummary result={showResult} />}
      <p className="bhg-paypal-disputes__boundary">This slice cannot submit evidence, message a buyer, respond to a claim, or modify dispute state.</p>
    </section>
  );
}
