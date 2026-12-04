import { useState } from "react";
import "./paypal-webhook-event-detail-read.css";

export const PAYPAL_WEBHOOK_EVENT_DETAIL_READ_OPERATION = "paypal.webhooks.events.detail.read";
export const PAYPAL_WEBHOOK_EVENT_DETAIL_READ_ENDPOINT = "GET /v1/notifications/webhooks-events/{event_id}";
export const PAYPAL_WEBHOOK_EVENT_DETAIL_READ_SCOPE = "https://uri.paypal.com/services/applications/webhooks";

export const PAYPAL_SYNTHETIC_WEBHOOK_EVENT_ALIASES = [
  "SYNTHETIC-EVENT-001",
  "SYNTHETIC-EVENT-002",
  "SYNTHETIC-EVENT-003",
] as const;

export type SyntheticPayPalWebhookEventAlias = typeof PAYPAL_SYNTHETIC_WEBHOOK_EVENT_ALIASES[number];

export type SyntheticPayPalWebhookEventDetailResult = {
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
  event: {
    synthetic_alias: SyntheticPayPalWebhookEventAlias;
    created_at: string;
    event_type: string;
    resource_type: string;
    event_version?: string;
    resource_version?: string;
    resource_sha256: string;
    payload_redacted: boolean;
  };
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    endpoint: string;
    exact_oauth_scope: string;
    synthetic_alias: string;
    result_sha256: string;
    provider_attempts: number;
    provider: string;
    payload_redacted: boolean;
    synthetic_only: boolean;
    read_only: boolean;
    external_provider_contacted: boolean;
    provider_writes_attempted: boolean;
  };
};

export type SyntheticPayPalWebhookEventDetailInput = {
  syntheticAlias: string;
  confirmSyntheticRead: boolean;
  acknowledgeBroadWriteCapableScope: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

function isSyntheticAlias(value: string): value is SyntheticPayPalWebhookEventAlias {
  return (PAYPAL_SYNTHETIC_WEBHOOK_EVENT_ALIASES as readonly string[]).includes(value);
}

export function buildSyntheticPayPalWebhookEventDetailRequest(input: SyntheticPayPalWebhookEventDetailInput) {
  if (!isSyntheticAlias(input.syntheticAlias)) {
    throw new Error("Choose one of the fixed synthetic webhook event aliases.");
  }
  if (!input.confirmSyntheticRead) {
    throw new Error("Confirm the synthetic-only event detail preview before continuing.");
  }
  if (!input.acknowledgeBroadWriteCapableScope) {
    throw new Error("Acknowledge that the exact PayPal scope is broader and write-capable before continuing.");
  }
  return {
    synthetic_alias: input.syntheticAlias,
    confirm_synthetic_read: true,
    acknowledge_broad_write_capable_scope: true,
  };
}

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Webhook event detail request failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticPayPalWebhookEventDetailRead(
  input: SyntheticPayPalWebhookEventDetailInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalWebhookEventDetailResult> {
  const body = buildSyntheticPayPalWebhookEventDetailRequest(input);
  const response = await (options.fetcher ?? fetch)("/api/v1/execution/paypal/webhooks/events/detail/read", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return readJSON<SyntheticPayPalWebhookEventDetailResult>(response);
}

export function PayPalWebhookEventDetailReadSummary({ result }: { result: SyntheticPayPalWebhookEventDetailResult }) {
  return (
    <div className="bhg-paypal-webhook-event-detail__result" aria-label="Synthetic PayPal webhook event detail preview">
      <div className="bhg-paypal-webhook-event-detail__result-heading">
        <strong>Redacted event detail</strong>
        <span>{result.event.synthetic_alias}</span>
      </div>
      <dl className="bhg-paypal-webhook-event-detail__metadata">
        <div><dt>Created</dt><dd>{result.event.created_at}</dd></div>
        <div><dt>Event</dt><dd><code>{result.event.event_type}</code></dd></div>
        <div><dt>Resource type</dt><dd>{result.event.resource_type}</dd></div>
        {result.event.event_version && <div><dt>Event version</dt><dd>{result.event.event_version}</dd></div>}
        {result.event.resource_version && <div><dt>Resource version</dt><dd>{result.event.resource_version}</dd></div>}
        <div><dt>Resource digest</dt><dd><code>{result.event.resource_sha256}</code></dd></div>
      </dl>
      <p>Event ID, summary, resource contents, and links are omitted.</p>
      <details className="bhg-paypal-webhook-event-detail__receipt">
        <summary>Redacted read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Provider endpoint</dt><dd><code>{result.receipt.endpoint}</code></dd></div>
          <div><dt>Exact OAuth scope</dt><dd><code>{result.receipt.exact_oauth_scope}</code></dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Response-only; not durably stored. Merchant permission is {result.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </div>
  );
}

export default function PayPalWebhookEventDetailReadPanel() {
  const [syntheticAlias, setSyntheticAlias] = useState<SyntheticPayPalWebhookEventAlias>(PAYPAL_SYNTHETIC_WEBHOOK_EVENT_ALIASES[0]);
  const [syntheticConfirmed, setSyntheticConfirmed] = useState(false);
  const [broadScopeAcknowledged, setBroadScopeAcknowledged] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalWebhookEventDetailResult | null>(null);

  const readDetail = async () => {
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticPayPalWebhookEventDetailRead({
        syntheticAlias,
        confirmSyntheticRead: syntheticConfirmed,
        acknowledgeBroadWriteCapableScope: broadScopeAcknowledged,
      }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic webhook event detail preview could not be loaded.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-webhook-event-detail" aria-labelledby="paypal-webhook-event-detail-title">
      <header className="bhg-paypal-webhook-event-detail__header">
        <div>
          <p className="bhg-paypal-webhook-event-detail__eyebrow">F21 PAYPAL PORTFOLIO · WEBHOOK EVENTS</p>
          <h2 id="paypal-webhook-event-detail-title">Inspect a webhook event</h2>
        </div>
        <span>Synthetic read</span>
      </header>
      <p className="bhg-paypal-webhook-event-detail__disclosure">
        Synthetic demo only. A deterministic local fake supplies these details. This does not read credentials, contact PayPal, resend or deliver an event, or verify a signature.
      </p>
      <div className="bhg-paypal-webhook-event-detail__scope">
        <span>Operation <code>{PAYPAL_WEBHOOK_EVENT_DETAIL_READ_OPERATION}</code></span>
        <span>Provider endpoint <code>{PAYPAL_WEBHOOK_EVENT_DETAIL_READ_ENDPOINT}</code></span>
        <span>Exact OAuth scope <code>{PAYPAL_WEBHOOK_EVENT_DETAIL_READ_SCOPE}</code></span>
      </div>
      <p className="bhg-paypal-webhook-event-detail__scope-warning" role="note">
        Scope warning: PayPal also uses this broader write-capable scope for webhook create, update, delete, and event resend operations. This read invokes none of them; merchant permission for the scope is not qualified.
      </p>
      <p className="bhg-paypal-webhook-event-detail__limit">
        Only three fixed synthetic aliases are accepted. Event ID, summary, full resource contents, and related links are omitted. A detail response does not report delivery status, prove delivery, or verify a signature.
      </p>
      <label className="bhg-paypal-webhook-event-detail__select">
        Synthetic event alias
        <select value={syntheticAlias} disabled={busy} onChange={(event) => setSyntheticAlias(event.target.value as SyntheticPayPalWebhookEventAlias)}>
          {PAYPAL_SYNTHETIC_WEBHOOK_EVENT_ALIASES.map((alias) => <option key={alias} value={alias}>{alias}</option>)}
        </select>
      </label>
      <label className="bhg-paypal-webhook-event-detail__consent">
        <input type="checkbox" checked={syntheticConfirmed} disabled={busy} onChange={(event) => setSyntheticConfirmed(event.target.checked)} />
        <span>I confirm this is a synthetic-only event detail preview.</span>
      </label>
      <label className="bhg-paypal-webhook-event-detail__consent">
        <input type="checkbox" checked={broadScopeAcknowledged} disabled={busy} onChange={(event) => setBroadScopeAcknowledged(event.target.checked)} />
        <span>I acknowledge the exact PayPal scope is broader and write-capable, even though this detail preview is read-only.</span>
      </label>
      <div className="bhg-paypal-webhook-event-detail__actions">
        <button type="button" onClick={() => void readDetail()} disabled={busy || !syntheticConfirmed || !broadScopeAcknowledged}>
          {busy ? "Reading synthetic event…" : "Read synthetic event detail"}
        </button>
      </div>
      {error && <p className="bhg-paypal-webhook-event-detail__error" role="alert">{error}</p>}
      {result && <PayPalWebhookEventDetailReadSummary result={result} />}
      <p className="bhg-paypal-webhook-event-detail__boundary">This is not a delivery receipt, delivery status, or signature verification result.</p>
    </section>
  );
}
