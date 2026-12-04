import { useState } from "react";
import "./paypal-webhook-subscription-read.css";

export const PAYPAL_WEBHOOK_SUBSCRIPTION_READ_OPERATION = "paypal.webhooks.subscriptions.list.read";
export const PAYPAL_WEBHOOK_SUBSCRIPTION_READ_ENDPOINT = "GET /v1/notifications/webhooks";
export const PAYPAL_WEBHOOK_SUBSCRIPTION_READ_SCOPE = "https://uri.paypal.com/services/applications/webhooks";
export const PAYPAL_WEBHOOK_SUBSCRIPTION_READ_MAX_ROWS = 10;
export const PAYPAL_WEBHOOK_SUBSCRIPTION_READ_MAX_EVENTS = 20;

export type SyntheticPayPalWebhookSubscription = {
  synthetic_alias: string;
  callback_configured: boolean;
  event_type_names: string[];
  all_events_subscribed: boolean;
};

export type SyntheticPayPalWebhookSubscriptionReadResult = {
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
  webhooks: SyntheticPayPalWebhookSubscription[];
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    endpoint: string;
    exact_oauth_scope: string;
    query_sha256: string;
    result_sha256: string;
    webhook_count: number;
    subscription_count: number;
    maximum_rows: number;
    maximum_events_per_webhook: number;
    provider_attempts: number;
    provider: string;
    synthetic_only: boolean;
    read_only: boolean;
    external_provider_contacted: boolean;
    provider_writes_attempted: boolean;
  };
};

export type SyntheticPayPalWebhookSubscriptionReadInput = {
  confirmSyntheticRead: boolean;
  acknowledgeBroadWriteCapableScope: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

export function buildSyntheticPayPalWebhookSubscriptionReadRequest(input: SyntheticPayPalWebhookSubscriptionReadInput) {
  if (!input.confirmSyntheticRead) {
    throw new Error("Confirm the synthetic-only webhook inventory before continuing.");
  }
  if (!input.acknowledgeBroadWriteCapableScope) {
    throw new Error("Acknowledge that PayPal's webhook scope is broader and write-capable before continuing.");
  }
  return {
    confirm_synthetic_read: true,
    acknowledge_broad_write_capable_scope: true,
  };
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Webhook inventory request failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalWebhookSubscriptionRead(
  input: SyntheticPayPalWebhookSubscriptionReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalWebhookSubscriptionReadResult> {
  const body = buildSyntheticPayPalWebhookSubscriptionReadRequest(input);
  const response = await (options.fetcher ?? fetch)("/api/v1/execution/paypal/webhooks/subscriptions/read", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalWebhookSubscriptionReadResult>(response);
}

export function PayPalWebhookSubscriptionReadSummary({ result }: { result: SyntheticPayPalWebhookSubscriptionReadResult }) {
  return (
    <div className="bhg-paypal-webhook-read__result" aria-label="Synthetic PayPal webhook subscription inventory">
      <div className="bhg-paypal-webhook-read__result-heading">
        <strong>Deterministic synthetic inventory</strong>
        <span>{result.webhooks.length} callbacks · {result.receipt.subscription_count} subscriptions</span>
      </div>
      {result.webhooks.length === 0 ? (
        <p>No synthetic webhook subscriptions are configured.</p>
      ) : (
        <ul className="bhg-paypal-webhook-read__rows">
          {result.webhooks.map((webhook) => (
            <li key={webhook.synthetic_alias}>
              <h3>{webhook.synthetic_alias}</h3>
              <p>Callback target: {webhook.callback_configured ? "configured (URL redacted)" : "not configured"}</p>
              {webhook.all_events_subscribed ? (
                <p>Event coverage: all current and future event types (wildcard fixture)</p>
              ) : (
                <p>Event coverage: {webhook.event_type_names.length === 0 ? "none" : webhook.event_type_names.join(", ")}</p>
              )}
            </li>
          ))}
        </ul>
      )}
      <details className="bhg-paypal-webhook-read__receipt">
        <summary>Redacted read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Endpoint</dt><dd><code>{result.receipt.endpoint}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Response-only; not durably stored. Merchant permission is {result.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </div>
  );
}

export default function PayPalWebhookSubscriptionReadPanel() {
  const [syntheticConfirmed, setSyntheticConfirmed] = useState(false);
  const [broadScopeAcknowledged, setBroadScopeAcknowledged] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalWebhookSubscriptionReadResult | null>(null);

  const readInventory = async () => {
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticPayPalWebhookSubscriptionRead({
        confirmSyntheticRead: syntheticConfirmed,
        acknowledgeBroadWriteCapableScope: broadScopeAcknowledged,
      }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic webhook inventory could not be loaded.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-webhook-read" aria-labelledby="paypal-webhook-read-title">
      <header className="bhg-paypal-webhook-read__header">
        <div>
          <p className="bhg-paypal-webhook-read__eyebrow">F21 PAYPAL PORTFOLIO · WEBHOOK SUBSCRIPTIONS</p>
          <h2 id="paypal-webhook-read-title">Review webhook subscriptions</h2>
        </div>
        <span>Synthetic read</span>
      </header>
      <p className="bhg-paypal-webhook-read__disclosure">
        Synthetic demo only. A deterministic local fake supplies these rows. This component does not read credentials, contact PayPal, or deliver/verify webhook events. Real merchant authorization, callback delivery, and signature verification remain unqualified.
      </p>
      <div className="bhg-paypal-webhook-read__scope">
        <span>Operation <code>{PAYPAL_WEBHOOK_SUBSCRIPTION_READ_OPERATION}</code></span>
        <span>Provider endpoint <code>{PAYPAL_WEBHOOK_SUBSCRIPTION_READ_ENDPOINT}</code></span>
        <span>Exact OAuth scope <code>{PAYPAL_WEBHOOK_SUBSCRIPTION_READ_SCOPE}</code></span>
      </div>
      <p className="bhg-paypal-webhook-read__scope-warning" role="note">
        Scope warning: PayPal labels this scope “Access/update Webhooks.” The same scope also covers webhook create, update, and delete operations. This preview invokes none of them; its local execution is read-only, and merchant permission for this scope is not qualified.
      </p>
      <p className="bhg-paypal-webhook-read__limit">
        Local fixture bounds: at most {PAYPAL_WEBHOOK_SUBSCRIPTION_READ_MAX_ROWS} callbacks and {PAYPAL_WEBHOOK_SUBSCRIPTION_READ_MAX_EVENTS} event types per callback. Callback URLs and provider webhook IDs are always redacted.
      </p>
      <label className="bhg-paypal-webhook-read__consent">
        <input type="checkbox" checked={syntheticConfirmed} disabled={busy} onChange={(event) => setSyntheticConfirmed(event.target.checked)} />
        <span>I confirm this is a synthetic-only webhook inventory preview.</span>
      </label>
      <label className="bhg-paypal-webhook-read__consent">
        <input type="checkbox" checked={broadScopeAcknowledged} disabled={busy} onChange={(event) => setBroadScopeAcknowledged(event.target.checked)} />
        <span>I acknowledge the exact PayPal scope is broader and write-capable, even though this component is read-only.</span>
      </label>
      <div className="bhg-paypal-webhook-read__actions">
        <button type="button" onClick={() => void readInventory()} disabled={busy || !syntheticConfirmed || !broadScopeAcknowledged}>
          {busy ? "Reading synthetic inventory…" : "Read synthetic subscriptions"}
        </button>
      </div>
      {error && <p className="bhg-paypal-webhook-read__error" role="alert">{error}</p>}
      {result && <PayPalWebhookSubscriptionReadSummary result={result} />}
      <p className="bhg-paypal-webhook-read__boundary">This is a synthetic preview only; it does not create, update, delete, deliver, or verify webhook events.</p>
    </section>
  );
}
