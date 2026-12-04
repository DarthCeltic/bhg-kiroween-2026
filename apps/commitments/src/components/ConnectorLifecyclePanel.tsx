import { useCallback, useEffect, useRef, useState } from "react";
import "./connector-lifecycle.css";

type ConnectorState =
  | "disconnected"
  | "connected_synthetic"
  | "permission_required"
  | "permission_expired"
  | "permission_revoked"
  | "unavailable";

type ConnectorSnapshot = {
  id: string;
  display_name: string;
  state: ConnectorState;
  permission: string;
  session_only: boolean;
  credentials_loaded: boolean;
  cursor_available: boolean;
  accepted_event_count: number;
  duplicate_event_count: number;
  last_sync_at?: string;
  last_error_code?: string;
};

export type ConnectorEventReceipt = {
  event_id: string;
  payload_sha256: string;
  occurred_at: string;
  wake_count: number;
  duplicate: boolean;
};

export function ConnectorEventDigest({ sha256 }: { sha256: string }) {
  return <code>{sha256.slice(0, 16)}...</code>;
}

type SyncReceipt = {
  connector: ConnectorSnapshot;
  mode?: "reference_only";
  accepted: number;
  duplicates: number;
  events: ConnectorEventReceipt[];
};

const connectorURL = "/api/v1/connectors/synthetic-mailbox";

type ConnectorLifecyclePanelProps = {
  onEvents?: (events: ConnectorEventReceipt[]) => void;
  onReferenceWakeQueued?: () => void;
};

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Connector request failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

async function requestJSON<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    credentials: "same-origin",
    ...init,
    headers: {
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...init?.headers,
    },
  });
  return readJSON<T>(response);
}

function hasCurrentSyntheticPermission(snapshot: ConnectorSnapshot | null): boolean {
  return snapshot?.id === "synthetic-mailbox" &&
    snapshot.state === "connected_synthetic" &&
    snapshot.permission === "granted_synthetic" &&
    snapshot.session_only === true &&
    snapshot.credentials_loaded === false;
}

async function syncSyntheticConnectorAt(path: string, onEvents?: ConnectorLifecyclePanelProps["onEvents"]): Promise<SyncReceipt> {
  const receipt = await requestJSON<SyncReceipt>(path, {
    method: "POST",
    body: JSON.stringify({ synthetic_only_confirmed: true }),
  });
  const referenceOnlyRequest = path.endsWith("/reference-sync");
  if (referenceOnlyRequest && receipt.mode !== "reference_only") {
    throw new Error("BHG did not confirm a reference-only connector result.");
  }
  if (!referenceOnlyRequest && receipt.mode === "reference_only") {
    throw new Error("BHG returned a reference-only result for a content sync request.");
  }
  const current = await requestJSON<ConnectorSnapshot>(connectorURL);
  if (!hasCurrentSyntheticPermission(receipt.connector) || !hasCurrentSyntheticPermission(current)) {
    throw new Error("The synthetic connector permission is no longer active; review current status before another sync.");
  }
  const events = receipt.events.map(({ event_id, payload_sha256, occurred_at, wake_count, duplicate }) => ({
    event_id,
    payload_sha256,
    occurred_at,
    wake_count,
    duplicate,
  }));
  if (!referenceOnlyRequest) onEvents?.(events);
  return { ...receipt, connector: current, events };
}

export async function syncSyntheticConnector(onEvents?: ConnectorLifecyclePanelProps["onEvents"]): Promise<SyncReceipt> {
  return syncSyntheticConnectorAt(`${connectorURL}/sync`, onEvents);
}

export async function syncSyntheticReferenceConnector(onEvents?: ConnectorLifecyclePanelProps["onEvents"]): Promise<SyncReceipt> {
  return syncSyntheticConnectorAt(`${connectorURL}/reference-sync`, onEvents);
}

function stateLabel(state?: ConnectorState) {
  switch (state) {
    case "connected_synthetic": return "Synthetic fixture connected";
    case "permission_required": return "Permission required";
    case "permission_expired": return "Permission expired";
    case "permission_revoked": return "Permission revoked";
    case "unavailable": return "Unavailable";
    case "disconnected": return "Disconnected";
    default: return "Checking status";
  }
}

export default function ConnectorLifecyclePanel({ onEvents, onReferenceWakeQueued }: ConnectorLifecyclePanelProps) {
  const [connector, setConnector] = useState<ConnectorSnapshot | null>(null);
  const [latestEvents, setLatestEvents] = useState<ConnectorEventReceipt[]>([]);
  const [latestMode, setLatestMode] = useState<"content" | "reference_only">("content");
  const [confirmSyntheticOnly, setConfirmSyntheticOnly] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const onEventsRef = useRef(onEvents);
  onEventsRef.current = onEvents;
  const forwardedEventsRef = useRef(false);

  const dropCurrentReceipts = useCallback(() => {
    setLatestEvents([]);
    if (forwardedEventsRef.current) {
      forwardedEventsRef.current = false;
      onEventsRef.current?.([]);
    }
  }, []);

  const refresh = useCallback(async (signal?: AbortSignal) => {
    try {
      const status = await requestJSON<ConnectorSnapshot>(connectorURL, { signal });
      if (!hasCurrentSyntheticPermission(status)) {
        dropCurrentReceipts();
        setNotice("");
      }
      setConnector(status);
      setError("");
    } catch (cause) {
      if (signal?.aborted) return;
      dropCurrentReceipts();
      setConnector(null);
      setNotice("");
      setError(cause instanceof Error ? cause.message : "Connector status could not be loaded.");
    }
  }, [dropCurrentReceipts]);

  useEffect(() => {
    const controller = new AbortController();
    void refresh(controller.signal);
    return () => controller.abort();
  }, [refresh]);

  const runAction = async (action: "connect" | "disconnect" | "sync" | "reference-sync") => {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      if (action === "disconnect") {
        const status = await requestJSON<ConnectorSnapshot>(`${connectorURL}/disconnect`, { method: "POST", body: "{}" });
        dropCurrentReceipts();
        setConnector(status);
        setNotice("The synthetic connector is disconnected. Prior event provenance remains in this BHG session; the active receipt view is cleared.");
      } else if (action === "connect") {
        const status = await requestJSON<ConnectorSnapshot>(`${connectorURL}/connect`, {
          method: "POST",
          body: JSON.stringify({ synthetic_only_confirmed: true }),
        });
        setConnector(status);
        setNotice("The synthetic mailbox fixture is ready. No account or credential was connected.");
      } else {
        const referenceOnly = action === "reference-sync";
        const sync = referenceOnly ? syncSyntheticReferenceConnector : syncSyntheticConnector;
        const receipt = await sync(referenceOnly ? undefined : (events) => {
          forwardedEventsRef.current = true;
          onEventsRef.current?.(events);
        });
        setConnector(receipt.connector);
        setLatestEvents(receipt.events);
        setLatestMode(referenceOnly ? "reference_only" : "content");
        if (referenceOnly) onReferenceWakeQueued?.();
        setNotice(referenceOnly
          ? `Reference-only sync complete: ${receipt.accepted} source reference${receipt.accepted === 1 ? "" : "s"} queued; message text was not copied into the wake.`
          : `Sync complete: ${receipt.accepted} new synthetic event${receipt.accepted === 1 ? "" : "s"}, ${receipt.duplicates} replay duplicate${receipt.duplicates === 1 ? "" : "s"}.`);
      }
    } catch (cause) {
      const actionError = cause instanceof Error ? cause.message : "The connector action failed.";
      await refresh();
      setError(actionError);
    } finally {
      setBusy(false);
    }
  };

  const connected = hasCurrentSyntheticPermission(connector);

  return (
    <section className="bhg-connector-lifecycle" aria-labelledby="connector-lifecycle-title">
      <header className="bhg-connector-lifecycle__header">
        <div>
          <p className="bhg-connector-lifecycle__eyebrow">SYNTHETIC CONNECTOR</p>
          <h2 id="connector-lifecycle-title">Email event intake</h2>
        </div>
        <span className={`bhg-connector-lifecycle__state is-${connector?.state ?? "loading"}`} role="status">
          {stateLabel(connector?.state)}
        </span>
      </header>

      <p className="bhg-connector-lifecycle__disclosure">
        This is a local fake mailbox for workflow testing. It does not connect an account, request operating-system permissions, load credentials, or contact an email provider. Connector state and event history last only for this BHG process session.
      </p>

      <label className="bhg-connector-lifecycle__consent">
        <input
          type="checkbox"
          checked={confirmSyntheticOnly}
          disabled={busy}
          onChange={(event) => setConfirmSyntheticOnly(event.target.checked)}
        />
        <span>I confirm that this action uses the synthetic fixture only.</span>
      </label>

      <div className="bhg-connector-lifecycle__actions">
        <button type="button" onClick={() => void runAction("connect")} disabled={busy || connected || !confirmSyntheticOnly}>
          Connect synthetic fixture
        </button>
        <button type="button" onClick={() => void runAction("sync")} disabled={busy || !connected || !confirmSyntheticOnly}>
          Sync content into session
        </button>
        <button type="button" onClick={() => void runAction("reference-sync")} disabled={busy || !connected || !confirmSyntheticOnly}>
          Queue reference only
        </button>
        <button type="button" className="is-secondary" onClick={() => void runAction("disconnect")} disabled={busy || !connected}>
          Disconnect
        </button>
      </div>

      {error && <p className="bhg-connector-lifecycle__message is-error" role="alert">{error}</p>}
      {notice && <p className="bhg-connector-lifecycle__message" role="status">{notice}</p>}

      <dl className="bhg-connector-lifecycle__facts">
        <div><dt>Permission</dt><dd>{connector?.permission ?? "Not checked"}</dd></div>
        <div><dt>New events</dt><dd>{connector?.accepted_event_count ?? 0}</dd></div>
        <div><dt>Replays detected</dt><dd>{connector?.duplicate_event_count ?? 0}</dd></div>
        <div><dt>Cursor</dt><dd>{connector?.cursor_available ? "Saved in this session" : "Not established"}</dd></div>
      </dl>

      {connected && latestEvents.length > 0 && (
        <div className="bhg-connector-lifecycle__events" aria-label="Latest synthetic event receipts">
          <h3>{latestMode === "reference_only" ? "Latest reference-only wake" : "Latest synthetic event receipt"}</h3>
          {latestEvents.map((event) => (
            <article className="bhg-connector-lifecycle__event" key={`${event.event_id}-${event.payload_sha256}`}>
              <div><strong>{event.duplicate ? "Replay recognized" : latestMode === "reference_only" ? "Reference-only wake queued" : "Event routed"}</strong><span>{event.wake_count} scoped wake reference{event.wake_count === 1 ? "" : "s"}</span></div>
              <ConnectorEventDigest sha256={event.payload_sha256} />
            </article>
          ))}
          <p>{latestMode === "reference_only"
            ? "The wake contains only a source reference and digest. Reading the message still requires a separate exact-source grant. This does not authorize an action or call an external provider."
            : "Imported content is marked untrusted and no message text is shown here. This session event does not authorize an action or call an external provider."}</p>
        </div>
      )}
    </section>
  );
}
