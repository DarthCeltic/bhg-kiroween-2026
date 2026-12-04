import { useState } from "react";
import type { FormEvent } from "react";
import "./paypal-billing-plan-read.css";

export const PAYPAL_BILLING_PLAN_LIST_OPERATION = "paypal.billing_plans.list.read";
export const PAYPAL_BILLING_PLAN_SHOW_OPERATION = "paypal.billing_plans.show.read";
export const PAYPAL_BILLING_PLAN_LIST_PROVIDER_OPERATION = "GET /v1/billing/plans";
export const PAYPAL_BILLING_PLAN_SHOW_PROVIDER_OPERATION = "GET /v1/billing/plans/{id}";
export const PAYPAL_BILLING_PLAN_READ_SCOPE = "https://uri.paypal.com/services/subscriptions";
export const PAYPAL_BILLING_PLAN_SCOPE_DESCRIPTION = "Manage plan & subscription";
export const PAYPAL_BILLING_PLAN_PAGE_SIZE = 10;
export const PAYPAL_BILLING_PLAN_MAX_PAGE = 5;

export type SyntheticPayPalBillingPlan = {
  plan_id: string;
  product_id: string;
  label: string;
  status: string;
  billing_cycle_count: number;
  create_time: string;
  update_time?: string;
};

export type SyntheticPayPalBillingPlanCycle = {
  sequence: number;
  tenure_type: "TRIAL" | "REGULAR";
  interval_unit: "DAY" | "WEEK" | "MONTH" | "YEAR";
  interval_count: number;
  total_cycles: number;
  currency_code: string;
  price: string;
};

export type SyntheticPayPalBillingPlanSummary = {
  plan_id: string;
  product_id: string;
  label: string;
  status: string;
  create_time: string;
  update_time?: string;
  billing_cycles: SyntheticPayPalBillingPlanCycle[];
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

export type SyntheticPayPalBillingPlanReadReceipt = {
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

export type SyntheticPayPalBillingPlanListResponse = {
  synthetic_only: boolean;
  page: number;
  page_size: number;
  has_more: boolean;
  permission: PermissionReceipt;
  items: SyntheticPayPalBillingPlan[];
  receipt: SyntheticPayPalBillingPlanReadReceipt;
};

export type SyntheticPayPalBillingPlanShowResponse = {
  synthetic_only: boolean;
  permission: PermissionReceipt;
  plan: SyntheticPayPalBillingPlanSummary;
  receipt: SyntheticPayPalBillingPlanReadReceipt;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalBillingPlanListRequest(input: { page: number; confirmReadOnlyList: boolean }) {
  if (!input.confirmReadOnlyList) throw new Error("Confirm this synthetic-only read-only billing plan list before continuing.");
  if (!Number.isInteger(input.page) || input.page < 1 || input.page > PAYPAL_BILLING_PLAN_MAX_PAGE) {
    throw new Error(`Choose a billing plan page from 1 through ${PAYPAL_BILLING_PLAN_MAX_PAGE}.`);
  }
  return { page: input.page, confirm_read_only_list: true };
}

export function buildSyntheticPayPalBillingPlanShowRequest(input: { planID: string; confirmReadOnlyShow: boolean }) {
  if (!input.confirmReadOnlyShow) throw new Error("Confirm this synthetic-only read-only billing plan detail before continuing.");
  if (!/^SYNTHETIC-PLAN-(00[1-9]|01[0-2])$/.test(input.planID)) {
    throw new Error("Select a billing plan ID returned by the synthetic fixture list.");
  }
  return { plan_id: input.planID, confirm_read_only_show: true };
}

async function readJSON<T>(response: Response): Promise<T> {
  if (!response.ok) {
    const reason = response.status === 401 || response.status === 403 || response.status === 409
      ? `Owner verification or the local read boundary denied the synthetic billing plan read (HTTP ${response.status}).`
      : `The synthetic billing plan read failed (HTTP ${response.status}).`;
    throw new Error(`${reason} No result was accepted; current state is UNKNOWN.`);
  }
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new Error("The synthetic billing plan read returned malformed data; current state is UNKNOWN.");
  }
  return body as T;
}

function assertSafePlanRead(permission: PermissionReceipt, receipt: SyntheticPayPalBillingPlanReadReceipt, operation: string, providerOperation: string) {
  if (permission.operation !== operation || permission.provider_operation !== providerOperation ||
    permission.exact_oauth_scope !== PAYPAL_BILLING_PLAN_READ_SCOPE || permission.access !== "read_only" ||
    !permission.owner_confirmed || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified" || receipt.operation !== operation ||
    receipt.provider_operation !== providerOperation || receipt.exact_oauth_scope !== PAYPAL_BILLING_PLAN_READ_SCOPE ||
    receipt.provider !== "deterministic_synthetic_fake" || receipt.provider_attempts < 1 || receipt.provider_attempts > 2 ||
    !receipt.synthetic_only || !receipt.read_only || receipt.external_provider_contacted || receipt.provider_writes_attempted) {
    throw new Error("The response did not match the synthetic read-only billing plan contract.");
  }
}

export async function requestSyntheticPayPalBillingPlanList(
  input: { page: number; confirmReadOnlyList: boolean }, options: RequestOptions = {},
): Promise<SyntheticPayPalBillingPlanListResponse> {
  const body = buildSyntheticPayPalBillingPlanListRequest(input);
  const fetcher = options.fetcher ?? fetch;
  let response: Response;
  try {
    response = await fetcher("/api/v1/execution/paypal/billing-plans/list", {
      method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The synthetic billing plan list returned no response; current state is UNKNOWN.");
  }
  const result = await readJSON<SyntheticPayPalBillingPlanListResponse>(response);
  assertSafePlanRead(result.permission, result.receipt, PAYPAL_BILLING_PLAN_LIST_OPERATION, PAYPAL_BILLING_PLAN_LIST_PROVIDER_OPERATION);
  if (!result.synthetic_only || !Array.isArray(result.items) || result.page !== input.page || result.page_size !== PAYPAL_BILLING_PLAN_PAGE_SIZE ||
    result.items.length > PAYPAL_BILLING_PLAN_PAGE_SIZE || result.receipt.result_count !== result.items.length ||
    result.receipt.maximum_results !== PAYPAL_BILLING_PLAN_PAGE_SIZE || result.receipt.page !== input.page ||
    result.receipt.has_more !== result.has_more) {
    throw new Error("The billing plan list exceeded its synthetic result bounds.");
  }
  return result;
}

export async function requestSyntheticPayPalBillingPlanShow(
  input: { planID: string; confirmReadOnlyShow: boolean }, options: RequestOptions = {},
): Promise<SyntheticPayPalBillingPlanShowResponse> {
  const body = buildSyntheticPayPalBillingPlanShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  let response: Response;
  try {
    response = await fetcher("/api/v1/execution/paypal/billing-plans/show", {
      method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
    });
  } catch {
    throw new Error("The synthetic billing plan detail returned no response; current state is UNKNOWN.");
  }
  const result = await readJSON<SyntheticPayPalBillingPlanShowResponse>(response);
  assertSafePlanRead(result.permission, result.receipt, PAYPAL_BILLING_PLAN_SHOW_OPERATION, PAYPAL_BILLING_PLAN_SHOW_PROVIDER_OPERATION);
  if (!result.synthetic_only || result.plan.plan_id !== input.planID || !Array.isArray(result.plan.billing_cycles) ||
    result.plan.billing_cycles.length < 1 || result.plan.billing_cycles.length > 12 ||
    result.receipt.result_count !== 1 || result.receipt.maximum_results !== 1) {
    throw new Error("The billing plan detail did not match the requested synthetic fixture or result bounds.");
  }
  return result;
}

function ReadReceipt({ receipt }: { receipt: SyntheticPayPalBillingPlanReadReceipt }) {
  return (
    <section className="paypal-billing-plan-read__receipt" aria-label="Redacted read receipt">
      <h4>Redacted read receipt</h4>
      <dl>
        <div><dt>Receipt</dt><dd>{receipt.receipt_id}</dd></div>
        <div><dt>Operation</dt><dd>{receipt.operation}</dd></div>
        <div><dt>Results</dt><dd>{receipt.result_count} / {receipt.maximum_results}</dd></div>
        <div><dt>Query digest</dt><dd><code>{receipt.query_sha256.slice(0, 16)}…</code></dd></div>
        <div><dt>Provider</dt><dd>{receipt.provider}</dd></div>
        <div><dt>External provider contacted</dt><dd>{receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        <div><dt>Provider writes attempted</dt><dd>{receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
      </dl>
    </section>
  );
}

export function PayPalBillingPlanListSummary({ result }: { result: SyntheticPayPalBillingPlanListResponse }) {
  return (
    <section className="paypal-billing-plan-read__result" aria-label="Synthetic billing plan list">
      <h3>Billing plans · page {result.page}</h3>
      <p>{result.items.length} synthetic plans returned{result.has_more ? "; more fixture rows are available." : "; end of fixture list."}</p>
      <div className="paypal-billing-plan-read__table-wrap">
        <table>
          <caption>Redacted billing plan metadata</caption>
          <thead><tr><th scope="col">Plan</th><th scope="col">Product</th><th scope="col">Status</th><th scope="col">Billing cycles</th></tr></thead>
          <tbody>{result.items.map((plan) => (
            <tr key={plan.plan_id}><th scope="row">{plan.label}<br /><code>{plan.plan_id}</code></th><td><code>{plan.product_id}</code></td><td>{plan.status}</td><td>{plan.billing_cycle_count}</td></tr>
          ))}</tbody>
        </table>
      </div>
      <p className="paypal-billing-plan-read__privacy">Plan names, descriptions, merchant return/cancel URLs, and provider links are omitted. Prices and billing cadence appear only in fixed synthetic fixtures.</p>
      <ReadReceipt receipt={result.receipt} />
    </section>
  );
}

export function PayPalBillingPlanShowSummary({ result }: { result: SyntheticPayPalBillingPlanShowResponse }) {
  return (
    <section className="paypal-billing-plan-read__result" aria-label="Synthetic billing plan detail">
      <h3>Redacted billing plan detail</h3>
      <dl className="paypal-billing-plan-read__details">
        <div><dt>Plan</dt><dd>{result.plan.label} <code>{result.plan.plan_id}</code></dd></div>
        <div><dt>Product</dt><dd><code>{result.plan.product_id}</code></dd></div>
        <div><dt>Status</dt><dd>{result.plan.status}</dd></div>
        <div><dt>Created</dt><dd>{new Date(result.plan.create_time).toLocaleString()}</dd></div>
      </dl>
      <div className="paypal-billing-plan-read__table-wrap">
        <table>
          <caption>Fixed synthetic billing cycles</caption>
          <thead><tr><th scope="col">Sequence</th><th scope="col">Tenure</th><th scope="col">Frequency</th><th scope="col">Amount</th><th scope="col">Cycles</th></tr></thead>
          <tbody>{result.plan.billing_cycles.map((cycle) => (
            <tr key={cycle.sequence}><th scope="row">{cycle.sequence}</th><td>{cycle.tenure_type}</td><td>Every {cycle.interval_count} {cycle.interval_unit.toLowerCase()}</td><td>{cycle.currency_code} {cycle.price}</td><td>{cycle.total_cycles === 0 ? "Ongoing" : cycle.total_cycles}</td></tr>
          ))}</tbody>
        </table>
      </div>
      <p className="paypal-billing-plan-read__privacy">Plan names, descriptions, tax data, setup fees, merchant URLs, payer data, and provider links are omitted.</p>
      <ReadReceipt receipt={result.receipt} />
    </section>
  );
}

export default function PayPalBillingPlanReadPanel() {
  const [page, setPage] = useState(1);
  const [listConfirmed, setListConfirmed] = useState(false);
  const [showConfirmed, setShowConfirmed] = useState(false);
  const [selectedPlanID, setSelectedPlanID] = useState("");
  const [listResult, setListResult] = useState<SyntheticPayPalBillingPlanListResponse | null>(null);
  const [showResult, setShowResult] = useState<SyntheticPayPalBillingPlanShowResponse | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function loadList(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError(""); setShowResult(null); setBusy(true);
    try {
      const result = await requestSyntheticPayPalBillingPlanList({ page, confirmReadOnlyList: listConfirmed });
      setListResult(result);
      setSelectedPlanID(result.items[0]?.plan_id ?? "");
    } catch (caught) {
      setListResult(null);
      setError(caught instanceof Error ? caught.message : "The synthetic billing plan list could not be read.");
    } finally { setBusy(false); }
  }

  async function loadShow(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError(""); setShowResult(null); setBusy(true);
    try {
      const result = await requestSyntheticPayPalBillingPlanShow({ planID: selectedPlanID, confirmReadOnlyShow: showConfirmed });
      setShowResult(result);
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "The synthetic billing plan detail could not be read.");
    } finally { setBusy(false); }
  }

  return (
    <section className="paypal-billing-plan-read" aria-labelledby="paypal-billing-plan-read-title">
      <header className="paypal-billing-plan-read__header">
        <div><p className="paypal-billing-plan-read__eyebrow">PayPal · Subscriptions</p><h2 id="paypal-billing-plan-read-title">Billing plan review</h2></div>
        <span className="paypal-billing-plan-read__badge">Synthetic only</span>
      </header>
      <p className="paypal-billing-plan-read__disclosure">Synthetic rehearsal only. This panel reads deterministic local fixtures; it does not read credentials, contact PayPal, store merchant plans, or change provider state.</p>
      <div className="paypal-billing-plan-read__scope">
        <h3>Documented read contract</h3>
        <p><code>{PAYPAL_BILLING_PLAN_LIST_OPERATION}</code> · <code>{PAYPAL_BILLING_PLAN_LIST_PROVIDER_OPERATION}</code></p>
        <p><code>{PAYPAL_BILLING_PLAN_SHOW_OPERATION}</code> · <code>{PAYPAL_BILLING_PLAN_SHOW_PROVIDER_OPERATION}</code></p>
        <p>PayPal documents the exact OAuth scope as <code>{PAYPAL_BILLING_PLAN_READ_SCOPE}</code> (“{PAYPAL_BILLING_PLAN_SCOPE_DESCRIPTION}”). It is shared with plan create, update, activate, deactivate, pricing changes, and subscription-management operations. This panel requests list and detail reads only. Merchant permission remains unqualified.</p>
        <p>At most {PAYPAL_BILLING_PLAN_PAGE_SIZE} rows per page; local page selection is capped at {PAYPAL_BILLING_PLAN_MAX_PAGE}. Only fixed synthetic plan IDs can be opened.</p>
      </div>

      <form className="paypal-billing-plan-read__form" onSubmit={(event) => void loadList(event)}>
        <label>Fixture page<select value={page} onChange={(event) => setPage(Number(event.target.value))}>{Array.from({ length: PAYPAL_BILLING_PLAN_MAX_PAGE }, (_, index) => <option key={index + 1} value={index + 1}>{index + 1}</option>)}</select></label>
        <label className="paypal-billing-plan-read__confirm"><input type="checkbox" checked={listConfirmed} onChange={(event) => setListConfirmed(event.target.checked)} />I confirm the synthetic read-only billing plan list.</label>
        <button type="submit" disabled={busy || !listConfirmed}>{busy ? "Reading…" : "List synthetic plans"}</button>
      </form>

      {listResult && <PayPalBillingPlanListSummary result={listResult} />}

      {listResult && listResult.items.length > 0 && <form className="paypal-billing-plan-read__form" onSubmit={(event) => void loadShow(event)}>
        <label>Plan fixture<select value={selectedPlanID} onChange={(event) => setSelectedPlanID(event.target.value)}>{listResult.items.map((plan) => <option key={plan.plan_id} value={plan.plan_id}>{plan.label} · {plan.plan_id}</option>)}</select></label>
        <label className="paypal-billing-plan-read__confirm"><input type="checkbox" checked={showConfirmed} onChange={(event) => setShowConfirmed(event.target.checked)} />I confirm the synthetic read-only plan detail.</label>
        <button type="submit" disabled={busy || !showConfirmed || !selectedPlanID}>{busy ? "Reading…" : "Show synthetic plan"}</button>
      </form>}

      <div role="status" aria-live="polite" className={error ? "paypal-billing-plan-read__error" : "paypal-billing-plan-read__status"}>{error}</div>
      {showResult && <PayPalBillingPlanShowSummary result={showResult} />}
    </section>
  );
}
