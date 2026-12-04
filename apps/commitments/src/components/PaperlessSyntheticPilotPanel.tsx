import { useCallback, useEffect, useState } from "react";
import "./paperless-synthetic-pilot.css";

type ConnectorState = "disconnected" | "connected_synthetic" | "permission_required" | "permission_expired" | "permission_revoked" | "unavailable";

type VersionSummary = {
  version_id: string;
  title: string;
  source_sha256: string;
  byte_length: number;
  changed: boolean;
};

type DocumentSummary = {
  document_id: string;
  title: string;
  versions: VersionSummary[];
};

type ImportedCopy = {
  document_id: string;
  version_id: string;
  title: string;
  source_sha256: string;
  byte_length: number;
  passage_start_byte: number;
  passage_end_byte: number;
  passage_quote: string;
  imported_at: string;
  retention: string;
  synthetic_only: boolean;
  duplicate: boolean;
};

type ApprovalPreview = {
  approval_id: string;
  document_id: string;
  version_id: string;
  source_sha256: string;
  status: "current" | "stale";
  invalidated_by_version?: string;
  fixture_only: boolean;
};

type PaperlessSnapshot = {
  connector: {
    id: string;
    display_name: string;
    state: ConnectorState;
    permission: string;
    session_only: boolean;
    credentials_loaded: boolean;
    cursor_available?: boolean;
    accepted_event_count?: number;
    duplicate_event_count?: number;
  };
  checkpoint_persistence: "process-session-only" | "service-store-candidate-unqualified" | "unspecified";
  documents: DocumentSummary[];
  imported_copies: ImportedCopy[];
  approval_previews: ApprovalPreview[];
  copy_retention: "process_session_only";
  copy_disclosure: string;
  provider_contacted: false;
  provider_writes_enabled: false;
};

type SelectionPreview = {
  document_id: string;
  version_id: string;
  title: string;
  source_sha256: string;
  byte_length: number;
  source_text: string;
  passage_start_byte: number;
  passage_end_byte: number;
  passage_quote: string;
  trust: "untrusted_synthetic_document";
};

type PaperlessSelectionReviewProps = {
  preview: SelectionPreview;
  confirmImport: boolean;
  busy: boolean;
  canImport: boolean;
  onConfirmationChange: (confirmed: boolean) => void;
  onImport: () => void;
};

type ImportReceipt = {
  snapshot: PaperlessSnapshot;
  copy: ImportedCopy;
  invalidated_approval_ids: string[];
  duplicate: boolean;
};

type ChangeSyncReceipt = {
  connector: PaperlessSnapshot["connector"];
  mode: "metadata_only_source_change";
  checkpoint_persistence: PaperlessSnapshot["checkpoint_persistence"];
  accepted: number;
  duplicates: number;
  events: Array<{
    event_id: string;
    payload_sha256: string;
    occurred_at: string;
    wake_count: number;
    duplicate: boolean;
  }>;
};

const maxPaperlessChangeReceiptEvents = 256;
const maxPaperlessWakeCount = 1024;
const paperlessCheckpointModes = ["process-session-only", "service-store-candidate-unqualified", "unspecified"] as const;

const baseURL = "/api/v1/connectors/paperless-synthetic";

async function readJSON<T>(response: Response): Promise<T> {
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    throw new Error(`The synthetic Paperless request returned an unreadable response (HTTP ${response.status}).`);
  }
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `The synthetic Paperless request failed with HTTP ${response.status}.`;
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

function validateSnapshot(snapshot: PaperlessSnapshot): PaperlessSnapshot {
  if (!snapshot || typeof snapshot !== "object" || !snapshot.connector || !Array.isArray(snapshot.documents) ||
    !Array.isArray(snapshot.imported_copies) || !Array.isArray(snapshot.approval_previews) ||
    !["process-session-only", "service-store-candidate-unqualified", "unspecified"].includes(snapshot.checkpoint_persistence) ||
    snapshot.provider_contacted !== false || snapshot.provider_writes_enabled !== false ||
    snapshot.copy_retention !== "process_session_only") {
    throw new Error("BHG did not return a valid synthetic-only Paperless session snapshot.");
  }
  return snapshot;
}

export async function loadPaperlessSyntheticSnapshot(signal?: AbortSignal): Promise<PaperlessSnapshot> {
  return validateSnapshot(await requestJSON<PaperlessSnapshot>(baseURL, { signal }));
}

export async function connectPaperlessSynthetic(): Promise<PaperlessSnapshot> {
  return validateSnapshot(await requestJSON<PaperlessSnapshot>(`${baseURL}/connect`, {
    method: "POST",
    body: JSON.stringify({ synthetic_only_confirmed: true }),
  }));
}

export async function disconnectPaperlessSynthetic(): Promise<PaperlessSnapshot> {
  return validateSnapshot(await requestJSON<PaperlessSnapshot>(`${baseURL}/disconnect`, {
    method: "POST",
    body: "{}",
  }));
}

export async function syncPaperlessSyntheticChanges(): Promise<ChangeSyncReceipt> {
  const candidate = await requestJSON<unknown>(`${baseURL}/sync-changes`, {
    method: "POST",
    body: JSON.stringify({}),
  });
  if (!isRecord(candidate) || !hasExactKeys(candidate, ["connector", "mode", "checkpoint_persistence", "accepted", "duplicates", "events"]) ||
    candidate.mode !== "metadata_only_source_change" || !paperlessCheckpointModes.includes(candidate.checkpoint_persistence as typeof paperlessCheckpointModes[number]) ||
    !isRecord(candidate.connector) || !validPaperlessChangeConnectorSnapshot(candidate.connector) ||
    !Number.isSafeInteger(candidate.accepted) || (candidate.accepted as number) < 0 || (candidate.accepted as number) > maxPaperlessChangeReceiptEvents ||
    !Number.isSafeInteger(candidate.duplicates) || (candidate.duplicates as number) < 0 || (candidate.duplicates as number) > maxPaperlessChangeReceiptEvents ||
    !Array.isArray(candidate.events) || candidate.events.length > maxPaperlessChangeReceiptEvents ||
    candidate.events.some((event) => !isRecord(event) || !hasExactKeys(event, ["event_id", "payload_sha256", "occurred_at", "wake_count", "duplicate"]) ||
      typeof event.event_id !== "string" || !/^evt_[a-f0-9]{32}$/.test(event.event_id) ||
      typeof event.payload_sha256 !== "string" || !/^[a-f0-9]{64}$/.test(event.payload_sha256) ||
      !validPaperlessUTCDate(event.occurred_at) || !Number.isSafeInteger(event.wake_count) ||
      (event.wake_count as number) < 1 || (event.wake_count as number) > maxPaperlessWakeCount || typeof event.duplicate !== "boolean") ||
    (candidate.events as Array<{ duplicate: boolean }>).filter((event) => !event.duplicate).length !== candidate.accepted ||
    (candidate.events as Array<{ duplicate: boolean }>).filter((event) => event.duplicate).length !== candidate.duplicates) {
    throw new Error("BHG returned an invalid synthetic document-change receipt.");
  }
  return candidate as ChangeSyncReceipt;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function hasExactKeys(value: Record<string, unknown>, expected: string[]): boolean {
  const actual = Object.keys(value).sort();
  const wanted = [...expected].sort();
  return actual.length === wanted.length && actual.every((key, index) => key === wanted[index]);
}

function validPaperlessChangeConnectorSnapshot(value: Record<string, unknown>): boolean {
  const allowed = ["id", "display_name", "state", "permission", "session_only", "credentials_loaded", "cursor_available", "accepted_event_count", "duplicate_event_count", "last_sync_at", "last_error_code"];
  if (Object.keys(value).some((key) => !allowed.includes(key)) || value.id !== "paperless-ngx-synthetic" ||
    value.display_name !== "Synthetic Paperless-ngx fixture" || value.state !== "connected_synthetic" ||
    value.permission !== "granted_synthetic" || value.session_only !== true || value.credentials_loaded !== false ||
    typeof value.cursor_available !== "boolean" || !Number.isSafeInteger(value.accepted_event_count) ||
    (value.accepted_event_count as number) < 0 || (value.accepted_event_count as number) > maxPaperlessChangeReceiptEvents * 4 ||
    !Number.isSafeInteger(value.duplicate_event_count) || (value.duplicate_event_count as number) < 0 ||
    (value.duplicate_event_count as number) > maxPaperlessChangeReceiptEvents * 4) return false;
  if (Object.hasOwn(value, "last_sync_at") && !validPaperlessUTCDate(value.last_sync_at)) return false;
  return !Object.hasOwn(value, "last_error_code") || (typeof value.last_error_code === "string" && value.last_error_code.length <= 64);
}

function validPaperlessUTCDate(value: unknown): value is string {
  return typeof value === "string" && value.length <= 40 &&
    /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/.test(value) && Number.isFinite(Date.parse(value));
}

function checkpointDisclosure(mode: PaperlessSnapshot["checkpoint_persistence"] | undefined): string {
  if (mode === "service-store-candidate-unqualified") return "service-store candidate, still unqualified; only synthetic version digests and replay receipts persist.";
  if (mode === "process-session-only") return "process-session-only; the cursor and replay receipts reset when BHG restarts.";
  return "persistence is unspecified; restart recovery is not qualified.";
}

export async function previewPaperlessSynthetic(documentID: string, versionID: string): Promise<SelectionPreview> {
  const preview = await requestJSON<SelectionPreview>(`${baseURL}/documents/${encodeURIComponent(documentID)}/versions/${encodeURIComponent(versionID)}`);
  const source = new TextEncoder().encode(preview.source_text);
  const passage = source.slice(preview.passage_start_byte, preview.passage_end_byte);
  const quote = new TextDecoder().decode(passage);
  if (preview.trust !== "untrusted_synthetic_document" || !/^[a-f0-9]{64}$/.test(preview.source_sha256) ||
    source.byteLength !== preview.byte_length || preview.passage_start_byte < 0 ||
    preview.passage_end_byte <= preview.passage_start_byte || preview.passage_end_byte > source.byteLength || quote !== preview.passage_quote) {
    throw new Error("BHG returned a Paperless passage that does not match its exact synthetic source bytes.");
  }
  return preview;
}

export async function importPaperlessSyntheticSelection(preview: SelectionPreview): Promise<ImportReceipt> {
  const receipt = await requestJSON<ImportReceipt>(`${baseURL}/imports`, {
    method: "POST",
    body: JSON.stringify({
      document_id: preview.document_id,
      version_id: preview.version_id,
      expected_source_sha256: preview.source_sha256,
      passage_start_byte: preview.passage_start_byte,
      passage_end_byte: preview.passage_end_byte,
      passage_quote: preview.passage_quote,
      confirm_synthetic_only: true,
    }),
  });
  validateSnapshot(receipt.snapshot);
  if (!receipt.copy?.synthetic_only || receipt.copy.source_sha256 !== preview.source_sha256 ||
    receipt.copy.document_id !== preview.document_id || receipt.copy.version_id !== preview.version_id) {
    throw new Error("BHG returned an import receipt that does not match the reviewed synthetic source version.");
  }
  return receipt;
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

export function PaperlessSelectionReview({ preview, confirmImport, busy, canImport, onConfirmationChange, onImport }: PaperlessSelectionReviewProps) {
  return (
    <article className="bhg-paperless-pilot__preview">
      <h3>{preview.title} · {preview.version_id.toUpperCase()}</h3>
      <p>Trust: <strong>untrusted synthetic document</strong></p>
      <dl>
        <div><dt>Source SHA-256</dt><dd><code>{preview.source_sha256}</code></dd></div>
        <div><dt>Source size</dt><dd>{preview.byte_length} UTF-8 bytes</dd></div>
        <div><dt>Selected passage bytes</dt><dd>{preview.passage_start_byte}–{preview.passage_end_byte}</dd></div>
      </dl>
      <label className="bhg-paperless-pilot__source-label" htmlFor="paperless-source-text">Synthetic source text</label>
      <pre id="paperless-source-text">{preview.source_text}</pre>
      <label className="bhg-paperless-pilot__source-label" htmlFor="paperless-passage">Exact passage to copy</label>
      <blockquote id="paperless-passage">{preview.passage_quote}</blockquote>
      <label className="bhg-paperless-pilot__confirm">
        <input type="checkbox" checked={confirmImport} disabled={busy} onChange={(event) => onConfirmationChange(event.target.checked)} />
        <span>I reviewed this exact synthetic source digest and passage and confirm importing only this fixture.</span>
      </label>
      <button type="button" onClick={onImport} disabled={busy || !confirmImport || !canImport}>
        Import reviewed synthetic passage
      </button>
    </article>
  );
}

export function PaperlessChangeReceiptReview({ receipt }: { receipt: ChangeSyncReceipt }) {
  return (
    <section className="bhg-paperless-pilot__change-receipts" aria-label="Last successful synthetic change check">
      <h3>Last successful synthetic change check</h3>
      <p>These receipts expose only event IDs, payload digests, times, and scoped wake counts. Document content is not included.</p>
      {receipt.events.length === 0
        ? <p>No new synthetic change references were returned.</p>
        : <ul>
          {receipt.events.map((event) => (
            <li key={event.event_id}>
              <strong>{event.duplicate ? "Duplicate replay" : "New reference"}</strong>
              <code>{event.event_id}</code>
              <code>{event.payload_sha256}</code>
              <time dateTime={event.occurred_at}>{event.occurred_at}</time>
              <span>{event.duplicate
                ? `Original scoped wake count: ${event.wake_count}; replay created no second wake.`
                : `${event.wake_count} scoped wake${event.wake_count === 1 ? "" : "s"} queued; no agent ran.`}</span>
            </li>
          ))}
        </ul>}
      <p>Cursor persistence: {checkpointDisclosure(receipt.checkpoint_persistence)}</p>
    </section>
  );
}

export default function PaperlessSyntheticPilotPanel() {
  const [snapshot, setSnapshot] = useState<PaperlessSnapshot | null>(null);
  const [lastChangeReceipt, setLastChangeReceipt] = useState<ChangeSyncReceipt | null>(null);
  const [preview, setPreview] = useState<SelectionPreview | null>(null);
  const [selectedDocument, setSelectedDocument] = useState("");
  const [selectedVersion, setSelectedVersion] = useState("");
  const [confirmImport, setConfirmImport] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const refresh = useCallback(async (signal?: AbortSignal) => {
    try {
      setSnapshot(await loadPaperlessSyntheticSnapshot(signal));
      setError("");
    } catch (cause) {
      if (signal?.aborted) return;
      setError(cause instanceof Error ? cause.message : "The Paperless fixture status could not be loaded.");
    }
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    void refresh(controller.signal);
    return () => controller.abort();
  }, [refresh]);

  const connected = snapshot?.connector.state === "connected_synthetic";

  const chooseVersion = async (documentID: string, versionID: string) => {
    setBusy(true);
    setError("");
    setNotice("");
    setPreview(null);
    setConfirmImport(false);
    setSelectedDocument(documentID);
    setSelectedVersion(versionID);
    try {
      setPreview(await previewPaperlessSynthetic(documentID, versionID));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic passage could not be previewed.");
      await refresh();
    } finally {
      setBusy(false);
    }
  };

  const runAction = async (action: "connect" | "disconnect" | "import" | "sync-changes") => {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      if (action === "connect") {
        setSnapshot(await connectPaperlessSynthetic());
        setNotice("The fixed synthetic fixture is connected. No Paperless account or real document was accessed.");
      } else if (action === "disconnect") {
        const next = await disconnectPaperlessSynthetic();
        setSnapshot(next);
        setLastChangeReceipt(null);
        setPreview(null);
        setConfirmImport(false);
        setNotice("The fixture is disconnected. The copies listed below remain in this BHG process session.");
      } else if (action === "sync-changes") {
        setLastChangeReceipt(null);
        const receipt = await syncPaperlessSyntheticChanges();
        setLastChangeReceipt(receipt);
        setSnapshot((current) => current ? { ...current, connector: receipt.connector } : current);
        const wakeCount = receipt.events.reduce((total, event) => total + event.wake_count, 0);
        setNotice(receipt.accepted > 0
          ? `${receipt.accepted} synthetic document change event${receipt.accepted === 1 ? "" : "s"} queued ${wakeCount} scoped wake${wakeCount === 1 ? "" : "s"}. Only version IDs and digests were included; no source text was sent and no agent ran.`
          : receipt.duplicates > 0
            ? "The synthetic change was already recorded. Replay did not queue another event."
            : "No new synthetic document changes were found; no wake was queued.");
      } else if (preview) {
        const receipt = await importPaperlessSyntheticSelection(preview);
        setSnapshot(receipt.snapshot);
        setNotice(receipt.duplicate
          ? "This exact source version and passage were already imported; the replay did not create another copy."
          : receipt.invalidated_approval_ids.length > 0
            ? `Synthetic V2 imported. ${receipt.invalidated_approval_ids.length} dependent fixture approval became stale; unrelated approvals remain unchanged.`
            : "The reviewed synthetic source version and passage were copied into this BHG process session.");
        setConfirmImport(false);
      }
    } catch (cause) {
      const actionError = cause instanceof Error ? cause.message : "The synthetic Paperless action failed.";
      await refresh();
      setError(actionError);
    } finally {
      setBusy(false);
    }
  };

  const selectedDoc = snapshot?.documents.find((document) => document.document_id === selectedDocument);

  return (
    <section className="bhg-paperless-pilot" aria-labelledby="paperless-pilot-title">
      <header className="bhg-paperless-pilot__header">
        <div>
          <p className="bhg-paperless-pilot__eyebrow">SYNTHETIC CONNECTOR PILOT</p>
          <h2 id="paperless-pilot-title">Paperless document review</h2>
        </div>
        <span className={`bhg-paperless-pilot__state is-${snapshot?.connector.state ?? "loading"}`} role="status">
          {stateLabel(snapshot?.connector.state)}
        </span>
      </header>

      <p className="bhg-paperless-pilot__disclosure">
        This is a fixed in-process Paperless-ngx-shaped fixture. It uses only labeled synthetic documents, with no OAuth, credentials, network access, real documents, Paperless account, or provider writes. Imported copies and approval examples are synthetic and last only in this BHG process session. Disconnect blocks further fixture reads but retains those BHG copies; it does not delete Paperless-side files or claim secure erasure. Document text is untrusted evidence and never authorizes an action.
      </p>

      <div className="bhg-paperless-pilot__actions">
        <button type="button" onClick={() => void runAction("connect")} disabled={busy || connected}>Connect synthetic fixture</button>
        <button type="button" className="is-secondary" onClick={() => void runAction("disconnect")} disabled={busy || !connected}>Disconnect</button>
      </div>
      <p className="bhg-paperless-pilot__disclosure" aria-label="Synthetic change checkpoint retention">
        Change checkpoint: {checkpointDisclosure(snapshot?.checkpoint_persistence)}
      </p>
      <p className="bhg-paperless-pilot__disclosure">
        Change checks require an explicit “Snapshot comparison changed” subscription in Events &amp; Agents. They queue a scoped event reference only; they do not run an agent or send document text.
      </p>

      {error && <p className="bhg-paperless-pilot__message is-error" role="alert">{error}</p>}
      {notice && <p className="bhg-paperless-pilot__message" role="status">{notice}</p>}
      {lastChangeReceipt && <PaperlessChangeReceiptReview receipt={lastChangeReceipt} />}

      {connected && (
        <div className="bhg-paperless-pilot__documents">
          <h3>Fixed synthetic documents</h3>
          <button type="button" className="is-secondary" onClick={() => void runAction("sync-changes")} disabled={busy}>
            Check for synthetic document changes
          </button>
          {snapshot.documents.map((document) => (
            <article key={document.document_id} className="bhg-paperless-pilot__document">
              <h4>{document.title}</h4>
              <div className="bhg-paperless-pilot__versions" aria-label={`${document.title} versions`}>
                {document.versions.map((version) => (
                  <button
                    key={version.version_id}
                    type="button"
                    className="is-secondary"
                    disabled={busy}
                    aria-pressed={selectedDocument === document.document_id && selectedVersion === version.version_id}
                    onClick={() => void chooseVersion(document.document_id, version.version_id)}
                  >
                    Review {version.version_id.toUpperCase()}{version.changed ? " change" : ""}
                  </button>
                ))}
              </div>
            </article>
          ))}
        </div>
      )}

      {preview && (
        <PaperlessSelectionReview
          preview={preview}
          confirmImport={confirmImport}
          busy={busy}
          canImport={Boolean(selectedDoc && connected)}
          onConfirmationChange={setConfirmImport}
          onImport={() => void runAction("import")}
        />
      )}

      <div className="bhg-paperless-pilot__copies">
        <h3>Copies retained in this BHG session</h3>
        <p>{snapshot?.copy_disclosure ?? "Checking synthetic copy retention…"}</p>
        {(snapshot?.imported_copies ?? []).length === 0
          ? <p>No synthetic document copy has been imported in this session.</p>
          : snapshot?.imported_copies.map((copy) => (
            <article key={`${copy.document_id}:${copy.version_id}`}>
              <strong>{copy.title} · {copy.version_id.toUpperCase()}</strong>
              <span>SHA-256 {copy.source_sha256.slice(0, 16)}… · passage “{copy.passage_quote}”</span>
            </article>
          ))}
      </div>

      {(snapshot?.approval_previews.length ?? 0) > 0 && (
        <div className="bhg-paperless-pilot__approvals">
          <h3>Synthetic dependency examples</h3>
          <p>These fixture-only approval labels demonstrate source-version invalidation. They are not product approvals or execution authority.</p>
          {snapshot?.approval_previews.map((approval) => (
            <p key={approval.approval_id}><code>{approval.approval_id}</code>: {approval.status} ({approval.fixture_only ? "fixture only" : "invalid fixture"})</p>
          ))}
        </div>
      )}
    </section>
  );
}
