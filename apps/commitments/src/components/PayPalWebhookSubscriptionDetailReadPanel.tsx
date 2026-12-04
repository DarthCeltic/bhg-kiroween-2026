import { useState } from "react";
import "./paypal-webhook-subscription-detail-read.css";

export const PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_OPERATION = "paypal.webhooks.subscriptions.show.read";
export const PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_ENDPOINT = "GET /v1/notifications/webhooks/{webhook_id}";
export const PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_SCOPE = "https://uri.paypal.com/services/applications/webhooks";
export const PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_SCOPE_DESCRIPTION = "Access/update Webhooks; includes create, update, and delete";
export const PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_ALIAS = "SYNTHETIC-WEBHOOK-001";
export const PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_MAX_EVENTS = 20;

export type SyntheticPayPalWebhookSubscriptionDetail = {
  synthetic_alias: string;
  callback_configured: boolean;
  event_type_names: string[];
  all_events_subscribed: boolean;
};

export type SyntheticPayPalWebhookSubscriptionDetailReadResult = {
  synthetic_only: boolean;
  permission: {
    operation: string;
    endpoint: string;
    exact_oauth_scope: string;
    access: string;
    scope_capability: string;
    synthetic_read_confirmed: boolean;
    broad_scope_acknowledged: boolean;
    local_execution: string;
    provider_permission_state: string;
  };
  webhook: SyntheticPayPalWebhookSubscriptionDetail;
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    endpoint: string;
    exact_oauth_scope: string;
    synthetic_alias: string;
    query_sha256: string;
    result_sha256: string;
    event_type_count: number;
    maximum_event_types: number;
    provider_attempts: number;
    provider: string;
    synthetic_only: boolean;
    read_only: boolean;
    external_provider_contacted: boolean;
    provider_writes_attempted: boolean;
  };
};

export type SyntheticPayPalWebhookSubscriptionDetailReadInput = {
  confirmSyntheticRead: boolean;
  acknowledgeBroadWriteCapableScope: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

function hasExactKeys(value: unknown, keys: readonly string[]): value is Record<string, unknown> {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return false;
  const actual = Object.keys(value).sort();
  const expected = [...keys].sort();
  return actual.length === expected.length && actual.every((key, index) => key === expected[index]);
}

export function buildSyntheticPayPalWebhookSubscriptionDetailReadRequest(input: SyntheticPayPalWebhookSubscriptionDetailReadInput) {
  if (!input.confirmSyntheticRead) {
    throw new Error("Confirm this exact synthetic webhook detail read before continuing.");
  }
  if (!input.acknowledgeBroadWriteCapableScope) {
    throw new Error("Acknowledge that the Webhooks OAuth scope is broader and write-capable before continuing.");
  }
  return {
    synthetic_alias: PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_ALIAS,
    confirm_synthetic_read: true,
    acknowledge_broad_write_capable_scope: true,
  };
}

export function isSyntheticPayPalWebhookSubscriptionDetailReadResult(
  value: unknown,
): value is SyntheticPayPalWebhookSubscriptionDetailReadResult {
  if (!hasExactKeys(value, ["synthetic_only", "permission", "webhook", "receipt"]) || value.synthetic_only !== true) return false;
  const permission = value.permission;
  if (!hasExactKeys(permission, [
    "operation", "endpoint", "exact_oauth_scope", "access", "scope_capability", "synthetic_read_confirmed",
    "broad_scope_acknowledged", "local_execution", "provider_permission_state",
  ]) || permission.operation !== PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_OPERATION ||
    permission.endpoint !== PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_ENDPOINT ||
    permission.exact_oauth_scope !== PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_SCOPE ||
    permission.access !== "synthetic_read_only_only" ||
    permission.scope_capability !== "broader_write_capable_scope" ||
    permission.synthetic_read_confirmed !== true || permission.broad_scope_acknowledged !== true ||
    permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") {
    return false;
  }
  const webhook = value.webhook;
  if (!hasExactKeys(webhook, ["synthetic_alias", "callback_configured", "event_type_names", "all_events_subscribed"]) ||
    webhook.synthetic_alias !== PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_ALIAS ||
    webhook.callback_configured !== true ||
    typeof webhook.all_events_subscribed !== "boolean" ||
    !Array.isArray(webhook.event_type_names) ||
    webhook.event_type_names.length > PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_MAX_EVENTS ||
    !webhook.event_type_names.every((eventType) => typeof eventType === "string" && /^[A-Z0-9]+(?:[._-][A-Z0-9]+)*$/.test(eventType)) ||
    (webhook.all_events_subscribed && webhook.event_type_names.length !== 0)) {
    return false;
  }
  const receipt = value.receipt;
  if (!hasExactKeys(receipt, [
    "receipt_id", "receipt_sha256", "created_at", "operation", "endpoint", "exact_oauth_scope",
    "synthetic_alias", "query_sha256", "result_sha256", "event_type_count", "maximum_event_types",
    "provider_attempts", "provider", "synthetic_only", "read_only", "external_provider_contacted",
    "provider_writes_attempted",
  ]) || typeof receipt.receipt_id !== "string" || !/^pwsdr_[a-f0-9]{24}$/.test(receipt.receipt_id) ||
    typeof receipt.receipt_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(receipt.receipt_sha256) ||
    typeof receipt.query_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(receipt.query_sha256) ||
    typeof receipt.result_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(receipt.result_sha256) ||
    typeof receipt.created_at !== "string" || Number.isNaN(Date.parse(receipt.created_at)) ||
    receipt.operation !== PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_OPERATION ||
    receipt.endpoint !== PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_ENDPOINT ||
    receipt.exact_oauth_scope !== PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_SCOPE ||
    receipt.synthetic_alias !== PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_ALIAS ||
    receipt.event_type_count !== webhook.event_type_names.length ||
    receipt.maximum_event_types !== PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_MAX_EVENTS ||
    receipt.provider_attempts !== 1 || receipt.provider !== "deterministic_synthetic_fake" ||
    receipt.synthetic_only !== true || receipt.read_only !== true ||
    receipt.external_provider_contacted !== false || receipt.provider_writes_attempted !== false) {
    return false;
  }
  return true;
}

async function readJSON<T>(response: Response): Promise<T> {
  const body: unknown = await response.json();
  if (!response.ok) {
    throw new Error("Webhook detail outcome is UNKNOWN (HTTP " + response.status + "). Review before choosing to retry.");
  }
  if (!isSyntheticPayPalWebhookSubscriptionDetailReadResult(body)) {
    throw new Error("The synthetic webhook detail response was malformed or exceeded its redaction contract.");
  }
  return body as T;
}

export async function requestSyntheticPayPalWebhookSubscriptionDetailRead(
  input: SyntheticPayPalWebhookSubscriptionDetailReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalWebhookSubscriptionDetailReadResult> {
  const body = buildSyntheticPayPalWebhookSubscriptionDetailReadRequest(input);
  const response = await (options.fetcher ?? fetch)("/api/v1/execution/paypal/webhooks/subscriptions/show", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalWebhookSubscriptionDetailReadResult>(response);
}

export function PayPalWebhookSubscriptionDetailReadSummary({ result }: { result: SyntheticPayPalWebhookSubscriptionDetailReadResult }) {
  return (
    <div className="bhg-paypal-webhook-detail__result" aria-label="Synthetic webhook subscription detail">
      <h3>{result.webhook.synthetic_alias}</h3>
      <dl>
        <div><dt>Callback</dt><dd>{result.webhook.callback_configured ? "Configured; destination redacted" : "Not configured"}</dd></div>
        <div><dt>Event coverage</dt><dd>{result.webhook.all_events_subscribed ? "All current and future event types" : String(result.webhook.event_type_names.length) + " selected event types"}</dd></div>
      </dl>
      {!result.webhook.all_events_subscribed && (
        <ul aria-label="Subscribed event types">
          {result.webhook.event_type_names.map((eventType) => <li key={eventType}><code>{eventType}</code></li>)}
        </ul>
      )}
      <details className="bhg-paypal-webhook-detail__receipt">
        <summary>Redacted read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Endpoint</dt><dd><code>{result.receipt.endpoint}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>Provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
          <div><dt>Provider writes attempted</dt><dd>{result.receipt.provider_writes_attempted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Response-only; not durable. Provider permission is {result.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </div>
  );
}

export function PayPalWebhookSubscriptionDetailReadErrorNotice({ message }: { message: string }) {
  return <p className="bhg-paypal-webhook-detail__error" role="alert">Outcome UNKNOWN: {message} No automatic retry occurred; review before choosing to retry.</p>;
}

export default function PayPalWebhookSubscriptionDetailReadPanel() {
  const [syntheticConfirmed, setSyntheticConfirmed] = useState(false);
  const [scopeAcknowledged, setScopeAcknowledged] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalWebhookSubscriptionDetailReadResult | null>(null);

  const showDetail = async () => {
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticPayPalWebhookSubscriptionDetailRead({
        confirmSyntheticRead: syntheticConfirmed,
        acknowledgeBroadWriteCapableScope: scopeAcknowledged,
      }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic webhook detail is UNKNOWN.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-webhook-detail" aria-labelledby="paypal-webhook-detail-title">
      <header className="bhg-paypal-webhook-detail__header">
        <div>
          <p className="bhg-paypal-webhook-detail__eyebrow">F21 PAYPAL PORTFOLIO · WEBHOOKS</p>
          <h2 id="paypal-webhook-detail-title">Inspect one webhook subscription</h2>
        </div>
        <span>Synthetic read</span>
      </header>
      <p className="bhg-paypal-webhook-detail__disclosure">
        This fixed local detail is synthetic only. It does not read credentials, contact PayPal, deliver events, or change a webhook.
      </p>
      <div className="bhg-paypal-webhook-detail__scope" aria-label="Exact operation and scope">
        <span>Operation <code>{PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_OPERATION}</code></span>
        <span>Provider endpoint <code>{PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_ENDPOINT}</code></span>
        <span>Exact OAuth scope <code>{PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_SCOPE}</code></span>
      </div>
      <p className="bhg-paypal-webhook-detail__scope-warning" role="note">
        Scope warning: PayPal describes this as “{PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_SCOPE_DESCRIPTION}.” This scope also permits webhook creation, update, and deletion. This read uses none of those operations; merchant permission remains not qualified.
      </p>
      <p className="bhg-paypal-webhook-detail__selection">
        Selected synthetic webhook: <strong>{PAYPAL_WEBHOOK_SUBSCRIPTION_DETAIL_READ_ALIAS}</strong>. Callback URL, provider webhook ID, and action links stay hidden.
      </p>
      <label className="bhg-paypal-webhook-detail__consent">
        <input type="checkbox" checked={syntheticConfirmed} disabled={busy} onChange={(event) => setSyntheticConfirmed(event.target.checked)} />
        <span>I confirm this exact synthetic webhook detail read.</span>
      </label>
      <label className="bhg-paypal-webhook-detail__consent">
        <input type="checkbox" checked={scopeAcknowledged} disabled={busy} onChange={(event) => setScopeAcknowledged(event.target.checked)} />
        <span>I acknowledge this OAuth scope is write-capable beyond the read shown here.</span>
      </label>
      <div className="bhg-paypal-webhook-detail__actions">
        <button type="button" onClick={() => void showDetail()} disabled={busy || !syntheticConfirmed || !scopeAcknowledged}>
          {busy ? "Reading synthetic detail..." : "Show synthetic webhook detail"}
        </button>
        <span>Provider permission: <strong>not qualified</strong></span>
      </div>
      {error && <PayPalWebhookSubscriptionDetailReadErrorNotice message={error} />}
      {result && <PayPalWebhookSubscriptionDetailReadSummary result={result} />}
      <p className="bhg-paypal-webhook-detail__boundary">
        Read only. No create, update, delete, resend, delivery, or signature-verification action is available here.
      </p>
    </section>
  );
}
