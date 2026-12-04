import { useState } from "react";
import type { FormEvent } from "react";
import "./paypal-capture-read.css";

export const PAYPAL_CAPTURE_SHOW_OPERATION = "paypal.payments.captures.show.read";
export const PAYPAL_CAPTURE_SHOW_PROVIDER_OPERATION = "GET /v2/payments/captures/{capture_id}";
export const PAYPAL_PAYMENT_AUTH_CAPTURE_SCOPE = "https://uri.paypal.com/services/payments/payment/authcapture";
export const PAYPAL_PAYMENT_AUTH_CAPTURE_SCOPE_DESCRIPTION = "Permission to do non-real time payments like capture on authorization";
export const PAYPAL_CAPTURE_SYNTHETIC_ID = "SYNTHETIC-CAPTURE-001";
export const PAYPAL_AUTHORIZATION_SHOW_OPERATION = "paypal.payments.authorizations.show.read";
export const PAYPAL_AUTHORIZATION_SHOW_PROVIDER_OPERATION = "GET /v2/payments/authorizations/{authorization_id}";
export const PAYPAL_AUTHORIZATION_SYNTHETIC_ID = "SYNTHETIC-AUTHORIZATION-001";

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

type Money = { currency_code: string; value: string };

export type SyntheticPayPalCaptureSummary = {
  capture_id: string;
  status: string;
  final_capture: boolean;
  amount: Money;
  gross_amount: Money;
  paypal_fee: Money;
  net_amount: Money;
  seller_protection_status: string;
  create_time: string;
  update_time: string;
};

export type SyntheticPayPalCaptureReadReceipt = {
  receipt_id: string;
  receipt_sha256: string;
  created_at: string;
  operation: string;
  provider_operation: string;
  exact_oauth_scope: string;
  query_sha256: string;
  result_sha256: string;
  maximum_results: number;
  provider_attempts: number;
  provider: string;
  synthetic_only: boolean;
  read_only: boolean;
  external_provider_contacted: boolean;
  provider_writes_attempted: boolean;
};

export type SyntheticPayPalCaptureShowResponse = {
  synthetic_only: boolean;
  permission: PermissionReceipt;
  capture: SyntheticPayPalCaptureSummary;
  receipt: SyntheticPayPalCaptureReadReceipt;
};

export type SyntheticPayPalAuthorizationSummary = {
  authorization_id: string;
  status: string;
  amount: Money;
  expiration_time: string;
  create_time: string;
  update_time: string;
};

export type SyntheticPayPalAuthorizationReadReceipt = {
  receipt_id: string;
  receipt_sha256: string;
  created_at: string;
  operation: string;
  provider_operation: string;
  exact_oauth_scope: string;
  query_sha256: string;
  result_sha256: string;
  maximum_results: number;
  provider_attempts: number;
  provider: string;
  synthetic_only: boolean;
  read_only: boolean;
  external_provider_contacted: boolean;
  provider_writes_attempted: boolean;
};

export type SyntheticPayPalAuthorizationShowResponse = {
  synthetic_only: boolean;
  permission: PermissionReceipt;
  authorization: SyntheticPayPalAuthorizationSummary;
  receipt: SyntheticPayPalAuthorizationReadReceipt;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalCaptureShowRequest(input: { captureID: string; confirmReadOnlyShow: boolean }) {
  if (!input.confirmReadOnlyShow) {
    throw new Error("Confirm this synthetic-only read-only capture review before continuing.");
  }
  if (input.captureID !== PAYPAL_CAPTURE_SYNTHETIC_ID) {
    throw new Error("Only the fixed synthetic capture can be reviewed.");
  }
  return { capture_id: input.captureID, confirm_read_only_show: true };
}

async function readJSON<T>(response: Response, subject = "PayPal capture read"): Promise<T> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new Error(`${subject} returned an invalid response (HTTP ${response.status}).`);
  }
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `${subject} failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

function assertSafeCaptureResponse(result: SyntheticPayPalCaptureShowResponse) {
  const permission = result.permission;
  const receipt = result.receipt;
  const capture = result.capture;
  if (!result.synthetic_only || permission.operation !== PAYPAL_CAPTURE_SHOW_OPERATION ||
    permission.provider_operation !== PAYPAL_CAPTURE_SHOW_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_PAYMENT_AUTH_CAPTURE_SCOPE || permission.access !== "read_only" ||
    !permission.owner_confirmed || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified" ||
    receipt.operation !== PAYPAL_CAPTURE_SHOW_OPERATION || receipt.provider_operation !== PAYPAL_CAPTURE_SHOW_PROVIDER_OPERATION ||
    receipt.exact_oauth_scope !== PAYPAL_PAYMENT_AUTH_CAPTURE_SCOPE || receipt.provider !== "deterministic_synthetic_fake" ||
    !receipt.synthetic_only || !receipt.read_only || receipt.external_provider_contacted || receipt.provider_writes_attempted ||
    receipt.maximum_results !== 1 || capture.capture_id !== PAYPAL_CAPTURE_SYNTHETIC_ID ||
    capture.amount.currency_code !== capture.gross_amount.currency_code ||
    capture.amount.currency_code !== capture.paypal_fee.currency_code ||
    capture.amount.currency_code !== capture.net_amount.currency_code) {
    throw new Error("PayPal capture response did not match the synthetic read-only contract.");
  }
}

export async function requestSyntheticPayPalCaptureShow(
  input: { captureID: string; confirmReadOnlyShow: boolean },
  options: RequestOptions = {},
): Promise<SyntheticPayPalCaptureShowResponse> {
  const body = buildSyntheticPayPalCaptureShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/payments/captures/show", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const result = await readJSON<SyntheticPayPalCaptureShowResponse>(response);
  assertSafeCaptureResponse(result);
  return result;
}

export function buildSyntheticPayPalAuthorizationShowRequest(input: { authorizationID: string; confirmReadOnlyShow: boolean }) {
  if (!input.confirmReadOnlyShow) {
    throw new Error("Confirm this synthetic-only read-only authorized-payment review before continuing.");
  }
  if (input.authorizationID !== PAYPAL_AUTHORIZATION_SYNTHETIC_ID) {
    throw new Error("Only the fixed synthetic authorization can be reviewed.");
  }
  return { authorization_id: input.authorizationID, confirm_read_only_show: true };
}

function assertSafeAuthorizationResponse(result: SyntheticPayPalAuthorizationShowResponse) {
  const permission = result.permission;
  const receipt = result.receipt;
  const authorization = result.authorization;
  const createdAt = Date.parse(authorization.create_time);
  const updatedAt = Date.parse(authorization.update_time);
  const expiresAt = Date.parse(authorization.expiration_time);
  if (!result.synthetic_only || permission.operation !== PAYPAL_AUTHORIZATION_SHOW_OPERATION ||
    permission.provider_operation !== PAYPAL_AUTHORIZATION_SHOW_PROVIDER_OPERATION ||
    permission.exact_oauth_scope !== PAYPAL_PAYMENT_AUTH_CAPTURE_SCOPE || permission.access !== "read_only" ||
    permission.scope_description !== PAYPAL_PAYMENT_AUTH_CAPTURE_SCOPE_DESCRIPTION ||
    !permission.owner_confirmed || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified" || receipt.operation !== PAYPAL_AUTHORIZATION_SHOW_OPERATION ||
    receipt.provider_operation !== PAYPAL_AUTHORIZATION_SHOW_PROVIDER_OPERATION ||
    receipt.exact_oauth_scope !== PAYPAL_PAYMENT_AUTH_CAPTURE_SCOPE || receipt.provider !== "deterministic_synthetic_fake" ||
    !receipt.synthetic_only || !receipt.read_only || receipt.external_provider_contacted || receipt.provider_writes_attempted ||
    receipt.maximum_results !== 1 || authorization.authorization_id !== PAYPAL_AUTHORIZATION_SYNTHETIC_ID ||
    !["CREATED", "CAPTURED", "DENIED", "EXPIRED", "PARTIALLY_CAPTURED", "VOIDED"].includes(authorization.status) ||
    !/^[A-Z]{3}$/.test(authorization.amount.currency_code) || !/^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$/.test(authorization.amount.value) ||
    !Number.isFinite(createdAt) || !Number.isFinite(updatedAt) || !Number.isFinite(expiresAt) ||
    updatedAt < createdAt || expiresAt < createdAt || !/^par_[0-9a-f]{24}$/.test(receipt.receipt_id) ||
    !/^[0-9a-f]{64}$/.test(receipt.receipt_sha256) || !/^[0-9a-f]{64}$/.test(receipt.query_sha256) ||
    !/^[0-9a-f]{64}$/.test(receipt.result_sha256)) {
    throw new Error("PayPal authorization response did not match the synthetic read-only contract.");
  }
}

export async function requestSyntheticPayPalAuthorizationShow(
  input: { authorizationID: string; confirmReadOnlyShow: boolean },
  options: RequestOptions = {},
): Promise<SyntheticPayPalAuthorizationShowResponse> {
  const body = buildSyntheticPayPalAuthorizationShowRequest(input);
  const fetcher = options.fetcher ?? fetch;
  const response = await fetcher("/api/v1/execution/paypal/payments/authorizations/show", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const result = await readJSON<SyntheticPayPalAuthorizationShowResponse>(response, "PayPal authorization read");
  assertSafeAuthorizationResponse(result);
  return result;
}

export function PayPalCaptureSummary({ result }: { result: SyntheticPayPalCaptureShowResponse }) {
  return (
    <article className="bhg-paypal-capture__summary" aria-labelledby="paypal-capture-summary-title">
      <header>
        <div><p className="bhg-paypal-capture__eyebrow">Synthetic capture</p><h3 id="paypal-capture-summary-title">{result.capture.status}</h3></div>
        <span>{result.capture.final_capture ? "Final capture" : "Partial capture"}</span>
      </header>
      <dl>
        <div><dt>Capture fixture</dt><dd><code>{result.capture.capture_id}</code></dd></div>
        <div><dt>Captured amount</dt><dd>{result.capture.amount.currency_code} {result.capture.amount.value}</dd></div>
        <div><dt>Gross amount</dt><dd>{result.capture.gross_amount.currency_code} {result.capture.gross_amount.value}</dd></div>
        <div><dt>PayPal fee</dt><dd>{result.capture.paypal_fee.currency_code} {result.capture.paypal_fee.value}</dd></div>
        <div><dt>Net amount</dt><dd>{result.capture.net_amount.currency_code} {result.capture.net_amount.value}</dd></div>
        <div><dt>Seller protection</dt><dd>{result.capture.seller_protection_status}</dd></div>
        <div><dt>Created</dt><dd>{result.capture.create_time}</dd></div>
        <div><dt>Updated</dt><dd>{result.capture.update_time}</dd></div>
      </dl>
      <p className="bhg-paypal-capture__redaction">Payee identity, invoice/order/authorization IDs, protection categories, and provider action links are omitted. This summary does not reconcile itself with an invoice or ledger.</p>
      <details className="bhg-paypal-capture__receipt">
        <summary>Redacted local read receipt</summary>
        <dl>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Provider endpoint</dt><dd><code>{result.receipt.provider_operation}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Provider</dt><dd>{result.receipt.provider}</dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
          <div><dt>Provider writes attempted</dt><dd>{result.receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
        </dl>
      </details>
    </article>
  );
}

export function PayPalAuthorizationSummary({ result }: { result: SyntheticPayPalAuthorizationShowResponse }) {
  return (
    <article className="bhg-paypal-capture__summary" aria-labelledby="paypal-authorization-summary-title">
      <header>
        <div><p className="bhg-paypal-capture__eyebrow">Synthetic authorization</p><h3 id="paypal-authorization-summary-title">{result.authorization.status}</h3></div>
        <span>Read only</span>
      </header>
      <dl>
        <div><dt>Authorization fixture</dt><dd><code>{result.authorization.authorization_id}</code></dd></div>
        <div><dt>Authorized amount</dt><dd>{result.authorization.amount.currency_code} {result.authorization.amount.value}</dd></div>
        <div><dt>Expires</dt><dd>{result.authorization.expiration_time}</dd></div>
        <div><dt>Created</dt><dd>{result.authorization.create_time}</dd></div>
        <div><dt>Updated</dt><dd>{result.authorization.update_time}</dd></div>
      </dl>
      <p className="bhg-paypal-capture__redaction">Payee identity, invoice/order IDs, and provider action links are omitted. Reading this summary neither captures nor voids the authorization.</p>
      <details className="bhg-paypal-capture__receipt">
        <summary>Redacted local read receipt</summary>
        <dl>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Provider endpoint</dt><dd><code>{result.receipt.provider_operation}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Provider</dt><dd>{result.receipt.provider}</dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
          <div><dt>Provider writes attempted</dt><dd>{result.receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
        </dl>
      </details>
    </article>
  );
}

export function PayPalAuthorizationReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalAuthorizationShowResponse | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function loadAuthorization(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    setResult(null);
    setBusy(true);
    try {
      setResult(await requestSyntheticPayPalAuthorizationShow({
        authorizationID: PAYPAL_AUTHORIZATION_SYNTHETIC_ID,
        confirmReadOnlyShow: confirmed,
      }));
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "The synthetic authorization could not be read.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="bhg-paypal-capture__authorization" aria-labelledby="paypal-authorization-title">
      <header className="bhg-paypal-capture__header">
        <div><p className="bhg-paypal-capture__eyebrow">F21 PAYPAL PORTFOLIO · PAYMENTS</p><h3 id="paypal-authorization-title">Review authorized-payment details</h3></div>
        <span>Synthetic only</span>
      </header>
      <p className="bhg-paypal-capture__disclosure">This shows one deterministic local authorization fixture. It does not read credentials, contact PayPal, or change payment state.</p>
      <div className="bhg-paypal-capture__scope">
        <h4>Documented read contract</h4>
        <p><code>{PAYPAL_AUTHORIZATION_SHOW_OPERATION}</code> · <code>{PAYPAL_AUTHORIZATION_SHOW_PROVIDER_OPERATION}</code></p>
        <p>The documented OAuth scope is <code>{PAYPAL_PAYMENT_AUTH_CAPTURE_SCOPE}</code>. That scope also supports payment capture and related writes, so this local reader does not qualify provider permission. BHG exposes no capture or void control here.</p>
      </div>
      <form className="bhg-paypal-capture__form" onSubmit={(event) => void loadAuthorization(event)}>
        <p><span>Authorization fixture</span> <code>{PAYPAL_AUTHORIZATION_SYNTHETIC_ID}</code></p>
        <label className="bhg-paypal-capture__confirm">
          <input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} />
          I confirm this synthetic-only read-only authorization review.
        </label>
        <button type="submit" disabled={busy || !confirmed}>{busy ? "Reading..." : "Review synthetic authorization"}</button>
      </form>
      <div role={error ? "alert" : "status"} aria-live="polite" className={error ? "bhg-paypal-capture__error" : "bhg-paypal-capture__status"}>{error}</div>
      {result && <PayPalAuthorizationSummary result={result} />}
    </section>
  );
}

export default function PayPalCaptureReadPanel() {
  const [confirmed, setConfirmed] = useState(false);
  const [result, setResult] = useState<SyntheticPayPalCaptureShowResponse | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function loadCapture(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    setResult(null);
    setBusy(true);
    try {
      setResult(await requestSyntheticPayPalCaptureShow({
        captureID: PAYPAL_CAPTURE_SYNTHETIC_ID,
        confirmReadOnlyShow: confirmed,
      }));
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "The synthetic capture could not be read.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="bhg-paypal-capture" aria-labelledby="paypal-capture-title">
      <header className="bhg-paypal-capture__header">
        <div><p className="bhg-paypal-capture__eyebrow">F21 PAYPAL PORTFOLIO · PAYMENTS</p><h2 id="paypal-capture-title">Review captured-payment details</h2></div>
        <span>Synthetic only</span>
      </header>
      <p className="bhg-paypal-capture__disclosure">Synthetic rehearsal only. This panel reads one deterministic local fixture. It does not read credentials, contact PayPal, store merchant payment data, or change provider state.</p>
      <div className="bhg-paypal-capture__scope">
        <h3>Documented read contract</h3>
        <p><code>{PAYPAL_CAPTURE_SHOW_OPERATION}</code> · <code>{PAYPAL_CAPTURE_SHOW_PROVIDER_OPERATION}</code></p>
        <p>PayPal documents OAuth scope <code>{PAYPAL_PAYMENT_AUTH_CAPTURE_SCOPE}</code> as “{PAYPAL_PAYMENT_AUTH_CAPTURE_SCOPE_DESCRIPTION}.” PayPal also requires this scope for capture-on-authorization writes, so it is broader than a read-only permission. This local fixture performs no provider request. It does not create, capture, void, or refund a payment; merchant permission remains unqualified.</p>
        <p>Only the fixed synthetic capture ID is accepted. This shows summary amounts/status only; payee identity, invoice/order/authorization IDs, protection categories, and provider action links are omitted.</p>
      </div>
      <form className="bhg-paypal-capture__form" onSubmit={(event) => void loadCapture(event)}>
        <p><span>Capture fixture</span> <code>{PAYPAL_CAPTURE_SYNTHETIC_ID}</code></p>
        <label className="bhg-paypal-capture__confirm">
          <input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} />
          I confirm this synthetic-only read-only capture review.
        </label>
        <button type="submit" disabled={busy || !confirmed}>{busy ? "Reading…" : "Review synthetic capture"}</button>
      </form>
      <div role={error ? "alert" : "status"} aria-live="polite" className={error ? "bhg-paypal-capture__error" : "bhg-paypal-capture__status"}>{error}</div>
      {result && <PayPalCaptureSummary result={result} />}
      <PayPalAuthorizationReadPanel />
    </section>
  );
}
