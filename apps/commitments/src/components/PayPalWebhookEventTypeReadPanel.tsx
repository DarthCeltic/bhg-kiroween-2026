import { useEffect, useRef, useState } from "react";
import "./paypal-webhook-event-type-read.css";

export const PAYPAL_WEBHOOK_EVENT_TYPE_READ_OPERATION = "paypal.webhooks.event-types.list.read";
export const PAYPAL_WEBHOOK_EVENT_TYPE_READ_ENDPOINT = "GET /v1/notifications/webhooks-event-types";
export const PAYPAL_WEBHOOK_EVENT_TYPE_READ_SCOPE_STATUS = "not_explicitly_declared_by_operation_schema";
export const PAYPAL_WEBHOOK_EVENT_TYPE_READ_SCOPE_CANDIDATE = "https://uri.paypal.com/services/applications/webhooks";
export const PAYPAL_WEBHOOK_EVENT_TYPE_READ_MAX_ROWS = 50;

export type SyntheticPayPalWebhookEventType = {
  name: string;
  resource_version: string;
};

export type SyntheticPayPalWebhookEventTypeReadResult = {
  synthetic_only: boolean;
  permission: {
    operation: string;
    endpoint: string;
    oauth_scope_disclosure: string;
    access: string;
    synthetic_read_confirmed: boolean;
    scope_gap_acknowledged: boolean;
    local_execution: string;
    provider_permission_state: string;
  };
  event_types: SyntheticPayPalWebhookEventType[];
  receipt: {
    receipt_id: string;
    receipt_sha256: string;
    created_at: string;
    operation: string;
    endpoint: string;
    oauth_scope_disclosure: string;
    query_sha256: string;
    result_sha256: string;
    event_type_count: number;
    maximum_rows: number;
    provider_attempts: number;
    descriptions_redacted: boolean;
    provider: string;
    synthetic_only: boolean;
    read_only: boolean;
    external_provider_contacted: boolean;
    provider_writes_attempted: boolean;
  };
};

export type SyntheticPayPalWebhookEventTypeReadInput = {
  confirmSyntheticRead: boolean;
  acknowledgeUnspecifiedOAuthScope: boolean;
};

type RequestOptions = { fetcher?: typeof fetch };

const eventTypeNamePattern = /^[A-Z0-9]+(?:[._-][A-Z0-9]+)*$/;
const resourceVersionPattern = /^[0-9]+(?:\.[0-9]+){0,4}$/;
const sha256Pattern = /^[a-f0-9]{64}$/;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasExactKeys(value: Record<string, unknown>, expected: readonly string[]): boolean {
  const actual = Object.keys(value).sort();
  const sortedExpected = [...expected].sort();
  return actual.length === sortedExpected.length && actual.every((key, index) => key === sortedExpected[index]);
}

function isValidTimestamp(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/.test(value) &&
    Number.isFinite(Date.parse(value));
}

export function isCurrentPayPalWebhookEventTypeRead(requestGeneration: number, currentGeneration: number): boolean {
  return requestGeneration === currentGeneration;
}

export function buildSyntheticPayPalWebhookEventTypeReadRequest(input: SyntheticPayPalWebhookEventTypeReadInput) {
  if (!input.confirmSyntheticRead) {
    throw new Error("Confirm the synthetic-only event catalog before continuing.");
  }
  if (!input.acknowledgeUnspecifiedOAuthScope) {
    throw new Error("Acknowledge that the operation schema does not declare an exact OAuth scope.");
  }
  return {
    confirm_synthetic_read: true,
    acknowledge_unspecified_oauth_scope: true,
  };
}

async function readJSON(response: Response): Promise<unknown> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new Error("The webhook event catalog response was malformed; no results were accepted.");
  }
  if (!response.ok) {
    const message = response.status === 401 || response.status === 403
      ? "Owner verification did not pass; the event catalog was not loaded."
      : response.status === 409
        ? "The owner-protected read is unavailable in this host; no event catalog was loaded."
        : response.status === 503
          ? "No complete synthetic event catalog was returned. Refresh the workbench before trying again."
          : `Webhook event catalog request failed with HTTP ${response.status}; no result was accepted.`;
    throw new Error(message);
  }
  return body;
}

export function validateSyntheticPayPalWebhookEventTypeReadResult(body: unknown): SyntheticPayPalWebhookEventTypeReadResult {
  if (!isRecord(body) || !hasExactKeys(body, ["synthetic_only", "permission", "event_types", "receipt"]) ||
    body.synthetic_only !== true || !isRecord(body.permission) || !Array.isArray(body.event_types) || !isRecord(body.receipt)) {
    throw new Error("The webhook event catalog did not match the bounded synthetic read contract.");
  }

  const permission = body.permission;
  if (!hasExactKeys(permission, ["operation", "endpoint", "oauth_scope_disclosure", "access", "synthetic_read_confirmed", "scope_gap_acknowledged", "local_execution", "provider_permission_state"]) ||
    permission.operation !== PAYPAL_WEBHOOK_EVENT_TYPE_READ_OPERATION ||
    permission.endpoint !== PAYPAL_WEBHOOK_EVENT_TYPE_READ_ENDPOINT ||
    permission.oauth_scope_disclosure !== PAYPAL_WEBHOOK_EVENT_TYPE_READ_SCOPE_STATUS ||
    permission.access !== "synthetic_read_only_only" || permission.synthetic_read_confirmed !== true ||
    permission.scope_gap_acknowledged !== true || permission.local_execution !== "deterministic_synthetic_fake" ||
    permission.provider_permission_state !== "not_qualified") {
    throw new Error("The event catalog permission receipt did not match the synthetic-only scope disclosure.");
  }

  if (body.event_types.length > PAYPAL_WEBHOOK_EVENT_TYPE_READ_MAX_ROWS) {
    throw new Error("The event catalog exceeded its 50-row limit; no results were accepted.");
  }
  const seen = new Set<string>();
  const eventTypes: SyntheticPayPalWebhookEventType[] = [];
  for (const item of body.event_types) {
    if (!isRecord(item) || !hasExactKeys(item, ["name", "resource_version"]) ||
      typeof item.name !== "string" || item.name.length > 160 || !eventTypeNamePattern.test(item.name) ||
      typeof item.resource_version !== "string" || item.resource_version.length > 32 || !resourceVersionPattern.test(item.resource_version)) {
      throw new Error("The event catalog contains a malformed or unredacted row; no results were accepted.");
    }
    const key = `${item.name}\u0000${item.resource_version}`;
    if (seen.has(key)) throw new Error("The event catalog contains a duplicate row; no results were accepted.");
    seen.add(key);
    eventTypes.push({ name: item.name, resource_version: item.resource_version });
  }

  const receipt = body.receipt;
  if (!hasExactKeys(receipt, ["receipt_id", "receipt_sha256", "created_at", "operation", "endpoint", "oauth_scope_disclosure", "query_sha256", "result_sha256", "event_type_count", "maximum_rows", "provider_attempts", "descriptions_redacted", "provider", "synthetic_only", "read_only", "external_provider_contacted", "provider_writes_attempted"]) ||
    typeof receipt.receipt_id !== "string" || !/^pwet_[a-f0-9]{24}$/.test(receipt.receipt_id) ||
    typeof receipt.receipt_sha256 !== "string" || !sha256Pattern.test(receipt.receipt_sha256) ||
    !isValidTimestamp(receipt.created_at) || receipt.operation !== PAYPAL_WEBHOOK_EVENT_TYPE_READ_OPERATION ||
    receipt.endpoint !== PAYPAL_WEBHOOK_EVENT_TYPE_READ_ENDPOINT || receipt.oauth_scope_disclosure !== PAYPAL_WEBHOOK_EVENT_TYPE_READ_SCOPE_STATUS ||
    typeof receipt.query_sha256 !== "string" || !sha256Pattern.test(receipt.query_sha256) ||
    typeof receipt.result_sha256 !== "string" || !sha256Pattern.test(receipt.result_sha256) ||
    receipt.event_type_count !== eventTypes.length || receipt.maximum_rows !== PAYPAL_WEBHOOK_EVENT_TYPE_READ_MAX_ROWS ||
    !Number.isInteger(receipt.provider_attempts) || Number(receipt.provider_attempts) < 1 || Number(receipt.provider_attempts) > 2 ||
    receipt.descriptions_redacted !== true || receipt.provider !== "deterministic_synthetic_fake" ||
    receipt.synthetic_only !== true || receipt.read_only !== true || receipt.external_provider_contacted !== false ||
    receipt.provider_writes_attempted !== false) {
    throw new Error("The event catalog receipt was malformed or inconsistent; no results were accepted.");
  }

  return body as unknown as SyntheticPayPalWebhookEventTypeReadResult;
}

export async function requestSyntheticPayPalWebhookEventTypeRead(
  input: SyntheticPayPalWebhookEventTypeReadInput,
  options: RequestOptions = {},
): Promise<SyntheticPayPalWebhookEventTypeReadResult> {
  const body = buildSyntheticPayPalWebhookEventTypeReadRequest(input);
  const response = await (options.fetcher ?? fetch)("/api/v1/execution/paypal/webhooks/event-types/read", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return validateSyntheticPayPalWebhookEventTypeReadResult(await readJSON(response));
}

export function PayPalWebhookEventTypeReadSummary({ result }: { result: SyntheticPayPalWebhookEventTypeReadResult }) {
  return (
    <div className="bhg-paypal-webhook-event-type__result" aria-label="Synthetic PayPal webhook event type catalog">
      <div className="bhg-paypal-webhook-event-type__result-heading">
        <strong>Deterministic synthetic event catalog</strong>
        <span>{result.event_types.length} event types</span>
      </div>
      {result.event_types.length === 0 ? (
        <p>No synthetic event types are listed.</p>
      ) : (
        <div className="bhg-paypal-webhook-event-type__table-wrap">
          <table>
            <thead><tr><th>Event name</th><th>Resource version</th></tr></thead>
            <tbody>
              {result.event_types.map((eventType) => (
                <tr key={`${eventType.name}-${eventType.resource_version}`}>
                  <td><code>{eventType.name}</code></td><td>{eventType.resource_version}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <details className="bhg-paypal-webhook-event-type__receipt">
        <summary>Redacted read receipt</summary>
        <dl>
          <div><dt>Receipt</dt><dd><code>{result.receipt.receipt_id}</code></dd></div>
          <div><dt>Operation</dt><dd><code>{result.receipt.operation}</code></dd></div>
          <div><dt>Endpoint</dt><dd><code>{result.receipt.endpoint}</code></dd></div>
          <div><dt>OAuth scope metadata</dt><dd>{result.receipt.oauth_scope_disclosure}</dd></div>
          <div><dt>Result digest</dt><dd><code>{result.receipt.result_sha256}</code></dd></div>
          <div><dt>External provider contacted</dt><dd>{result.receipt.external_provider_contacted ? "Yes" : "No"}</dd></div>
        </dl>
        <p>Response-only; not durably stored. Merchant permission is {result.permission.provider_permission_state.replaceAll("_", " ")}.</p>
      </details>
    </div>
  );
}

export function PayPalWebhookEventTypeReadError({ message }: { message: string }) {
  return <p className="bhg-paypal-webhook-event-type__error" role="alert">{message}</p>;
}

export default function PayPalWebhookEventTypeReadPanel() {
  const [syntheticConfirmed, setSyntheticConfirmed] = useState(false);
  const [scopeGapAcknowledged, setScopeGapAcknowledged] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticPayPalWebhookEventTypeReadResult | null>(null);
  const requestGeneration = useRef(0);

  useEffect(() => () => { requestGeneration.current += 1; }, []);

  const readCatalog = async () => {
    const generation = ++requestGeneration.current;
    setBusy(true);
    setError("");
    setResult(null);
    try {
      const next = await requestSyntheticPayPalWebhookEventTypeRead({
        confirmSyntheticRead: syntheticConfirmed,
        acknowledgeUnspecifiedOAuthScope: scopeGapAcknowledged,
      });
      if (isCurrentPayPalWebhookEventTypeRead(generation, requestGeneration.current)) setResult(next);
    } catch (cause) {
      if (isCurrentPayPalWebhookEventTypeRead(generation, requestGeneration.current)) {
        setError(cause instanceof Error ? cause.message : "The synthetic webhook event catalog could not be loaded.");
      }
    } finally {
      if (isCurrentPayPalWebhookEventTypeRead(generation, requestGeneration.current)) setBusy(false);
    }
  };

  return (
    <section className="bhg-paypal-webhook-event-type" aria-labelledby="paypal-webhook-event-type-title">
      <header className="bhg-paypal-webhook-event-type__header">
        <div>
          <p className="bhg-paypal-webhook-event-type__eyebrow">F21 PAYPAL PORTFOLIO · WEBHOOK EVENT TYPES</p>
          <h2 id="paypal-webhook-event-type-title">Review available webhook events</h2>
        </div>
        <span>Synthetic read</span>
      </header>
      <p className="bhg-paypal-webhook-event-type__disclosure">
        Synthetic demo only. A deterministic local fake supplies these event names and versions. This does not read credentials, contact PayPal, change subscriptions, deliver events, or verify signatures.
      </p>
      <div className="bhg-paypal-webhook-event-type__scope">
        <span>Operation <code>{PAYPAL_WEBHOOK_EVENT_TYPE_READ_OPERATION}</code></span>
        <span>Provider endpoint <code>{PAYPAL_WEBHOOK_EVENT_TYPE_READ_ENDPOINT}</code></span>
        <span>Webhook-family scope candidate <code>{PAYPAL_WEBHOOK_EVENT_TYPE_READ_SCOPE_CANDIDATE}</code></span>
      </div>
      <p className="bhg-paypal-webhook-event-type__scope-warning" role="note">
        The webhook-family scope shown here is broad and also covers create, update, and delete. The event-types OpenAPI operation does not declare its own exact scope, so this family-scope association is a candidate only; it does not qualify live permission or merchant eligibility.
      </p>
      <p className="bhg-paypal-webhook-event-type__limit">
        Local fixture bound: at most {PAYPAL_WEBHOOK_EVENT_TYPE_READ_MAX_ROWS} event names. Descriptions and provider-supplied free text are omitted. This catalog is not a merchant-specific subscription or eligibility result.
      </p>
      <label className="bhg-paypal-webhook-event-type__consent">
        <input type="checkbox" checked={syntheticConfirmed} disabled={busy} onChange={(event) => setSyntheticConfirmed(event.target.checked)} />
        <span>I confirm this is a synthetic-only event catalog preview.</span>
      </label>
      <label className="bhg-paypal-webhook-event-type__consent">
        <input type="checkbox" checked={scopeGapAcknowledged} disabled={busy} onChange={(event) => setScopeGapAcknowledged(event.target.checked)} />
        <span>I acknowledge that the candidate scope above is write-capable and that the event-types endpoint has no operation-specific scope declaration.</span>
      </label>
      <div className="bhg-paypal-webhook-event-type__actions">
        <button type="button" onClick={() => void readCatalog()} disabled={busy || !syntheticConfirmed || !scopeGapAcknowledged}>
          {busy ? "Reading synthetic catalog…" : "Read synthetic event catalog"}
        </button>
      </div>
      {error && <PayPalWebhookEventTypeReadError message={error} />}
      {result && <PayPalWebhookEventTypeReadSummary result={result} />}
      <p className="bhg-paypal-webhook-event-type__boundary">This synthetic reader has no provider write path: it cannot create, update, or delete subscriptions, deliver events, verify signatures, or contact PayPal.</p>
    </section>
  );
}
