import { useRef, useState } from "react";
import "./storage-workspace.css";

type LegacyPortableZIPPreview = {
  archive_id: string;
  vault_id: string;
  generation: number;
  archive_sha256: string;
  vault_payload_sha256: string;
  quarantine_id: string;
  quarantined_at: string;
  state: "quarantined";
  database_integrity: "verified-read-only";
  engine_version: string;
  schema_version: number;
  store_revision: number;
  item_count: number;
  content_classification: "unverified";
  deletion_checkpoint_status: "not-qualified";
  activation_allowed: false;
  blockers: string[];
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isLegacyPortableZIPPreview(value: unknown, archiveSHA256: string): value is LegacyPortableZIPPreview {
  return isRecord(value) && typeof value.archive_id === "string" && /^[0-9a-f]{32}$/u.test(value.archive_id) &&
    typeof value.vault_id === "string" && value.vault_id.trim().length > 0 && value.vault_id.length <= 128 &&
    Number.isSafeInteger(value.generation) && Number(value.generation) > 0 &&
    value.archive_sha256 === archiveSHA256 && typeof value.vault_payload_sha256 === "string" && /^[0-9a-f]{64}$/u.test(value.vault_payload_sha256) &&
    value.quarantine_id === value.archive_id && typeof value.quarantined_at === "string" && Number.isFinite(Date.parse(value.quarantined_at)) &&
    value.state === "quarantined" && value.database_integrity === "verified-read-only" &&
    typeof value.engine_version === "string" && value.engine_version.trim().length > 0 &&
    Number.isSafeInteger(value.schema_version) && Number(value.schema_version) > 0 &&
    Number.isSafeInteger(value.store_revision) && Number(value.store_revision) >= 0 &&
    Number.isSafeInteger(value.item_count) && Number(value.item_count) >= 0 &&
    value.content_classification === "unverified" && value.deletion_checkpoint_status === "not-qualified" &&
    value.activation_allowed === false && Array.isArray(value.blockers) && value.blockers.length > 0 &&
    value.blockers.every((blocker) => typeof blocker === "string" && blocker.trim().length > 0 && blocker.length <= 512);
}

async function requestLegacyZIPPreview(file: File, recoveryKey: string): Promise<LegacyPortableZIPPreview> {
  if (file.size <= 0 || file.size > 32 * 1024 * 1024) throw new Error("Choose a non-empty earlier BHG ZIP export within the 32 MiB archive limit.");
  if (!/^[A-Za-z0-9_-]{43}$/u.test(recoveryKey)) throw new Error("Enter the 43-character key saved with this earlier ZIP export.");

  const response = await fetch("/api/v1/storage/legacy-zip/preview", {
    method: "POST",
    headers: {
      Accept: "application/json",
      "Content-Type": "application/zip",
      "X-BHG-Recovery-Key": recoveryKey,
      "X-BHG-Synthetic-Only": "true",
    },
    body: file,
    cache: "no-store",
    credentials: "same-origin",
    redirect: "error",
  });
  if (!response.ok) {
    let message = `The protected storage service returned ${response.status}.`;
    try {
      const body = await response.json() as { error?: unknown };
      if (typeof body.error === "string" && body.error.trim()) message = body.error;
    } catch {
      // Preserve the status-based error when a response is not JSON.
    }
    throw new Error(message);
  }

  const preview = await response.json() as unknown;
  const bytes = new Uint8Array(await file.arrayBuffer());
  try {
    const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
    const archiveSHA256 = [...digest].map((part) => part.toString(16).padStart(2, "0")).join("");
    if (!isLegacyPortableZIPPreview(preview, archiveSHA256)) {
      throw new Error("The service did not return a matching, read-only preview for this exact legacy ZIP file.");
    }
    return preview;
  } finally {
    bytes.fill(0);
  }
}

export function LegacyPortableZipPreviewPanel() {
  const fileInput = useRef<HTMLInputElement | null>(null);
  const requestInFlight = useRef(false);
  const [file, setFile] = useState<File | null>(null);
  const [recoveryKey, setRecoveryKey] = useState("");
  const [syntheticConfirmed, setSyntheticConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [preview, setPreview] = useState<LegacyPortableZIPPreview | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function previewLegacyZIP() {
    if (!syntheticConfirmed || !file || !/^[A-Za-z0-9_-]{43}$/u.test(recoveryKey) || requestInFlight.current) return;
    const selectedFile = file;
    const selectedKey = recoveryKey;
    requestInFlight.current = true;
    setBusy(true);
    setError("");
    setNotice("");
    setPreview(null);
    setRecoveryKey("");
    try {
      const result = await requestLegacyZIPPreview(selectedFile, selectedKey);
      setPreview(result);
      setNotice("The earlier ZIP export passed authentication and read-only quarantine checks. Nothing was restored or activated.");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The earlier ZIP export could not be authenticated for read-only preview.");
    } finally {
      setRecoveryKey("");
      setFile(null);
      setSyntheticConfirmed(false);
      if (fileInput.current) fileInput.current.value = "";
      requestInFlight.current = false;
      setBusy(false);
    }
  }

  function clearPage() {
    setRecoveryKey("");
    setFile(null);
    setPreview(null);
    setSyntheticConfirmed(false);
    setError("");
    setNotice("The legacy ZIP, recovery key, and preview were cleared from this page. Any protected quarantine copy remains unchanged.");
    if (fileInput.current) fileInput.current.value = "";
  }

  return <section className="sw-legacy-zip" aria-labelledby="sw-legacy-zip-title">
    <div className="sw-legacy-zip__heading">
      <div><p className="cw-eyebrow">EARLIER FORMAT · READ-ONLY PREVIEW</p><h3 id="sw-legacy-zip-title">Inspect an existing BHG ZIP export</h3></div>
      <span>NO ACTIVATION</span>
    </div>
    <p>For earlier <code>BHG-portable-*.zip</code> exports with a 43-character recovery key. This format is separate from the new <code>.bhgpr</code> workflow. BHG can authenticate it and inspect it in protected quarantine on this device; it cannot activate the ZIP, establish deletion freshness, or invalidate other copies.</p>
    <label className="sw-legacy-zip__field">Earlier BHG ZIP archive
      <input ref={fileInput} type="file" accept=".zip,application/zip" aria-label="Select an earlier BHG ZIP export" disabled={busy} onChange={(event) => {
        setFile(event.currentTarget.files?.item(0) ?? null);
        setPreview(null);
        setError("");
        setNotice("");
      }} />
    </label>
    <label className="sw-legacy-zip__field">Recovery key saved separately from this ZIP
      <input type="password" value={recoveryKey} maxLength={43} autoComplete="off" spellCheck={false} aria-label="Earlier ZIP recovery key" disabled={busy} onChange={(event) => {
        setRecoveryKey(event.currentTarget.value);
        setPreview(null);
        setError("");
        setNotice("");
      }} />
    </label>
    <label className="sw-legacy-zip__confirm"><input type="checkbox" checked={syntheticConfirmed} disabled={busy} onChange={(event) => setSyntheticConfirmed(event.currentTarget.checked)} /> I confirm this earlier archive contains synthetic test data only.</label>
    <div className="sw-legacy-zip__actions">
      <button type="button" onClick={() => void previewLegacyZIP()} disabled={busy || !syntheticConfirmed || !file || !/^[A-Za-z0-9_-]{43}$/u.test(recoveryKey)}>{busy ? "Verifying in quarantine…" : "Verify legacy ZIP in read-only quarantine"}</button>
      <button type="button" className="quiet" onClick={clearPage} disabled={busy || (!file && !recoveryKey && !preview)}>Clear page fields and preview</button>
    </div>
    {file && <small>Selected: {file.name} · {(file.size / 1024 / 1024).toFixed(2)} MiB</small>}
    {notice && <p className="sw-message success" role="status">{notice}</p>}
    {error && <p className="sw-message error" role="alert">{error}</p>}
    {preview && <div className="sw-legacy-zip__preview" aria-live="polite">
      <strong>Legacy ZIP authenticated · read-only quarantine</strong>
      <dl>
        <div><dt>Archive</dt><dd>{preview.archive_id}</dd></div>
        <div><dt>Vault generation</dt><dd>{preview.vault_id} · {preview.generation}</dd></div>
        <div><dt>Archive SHA-256</dt><dd>{preview.archive_sha256}</dd></div>
        <div><dt>Database</dt><dd>{preview.engine_version} · verified read-only</dd></div>
        <div><dt>Schema and revision</dt><dd>{preview.schema_version} · {preview.store_revision}</dd></div>
        <div><dt>Records</dt><dd>{preview.item_count}</dd></div>
        <div><dt>Freshness</dt><dd>Not qualified</dd></div>
        <div><dt>Activation</dt><dd>Unavailable · nothing restored</dd></div>
      </dl>
      <div className="sw-blockers"><strong>What this preview establishes</strong><ul>{preview.blockers.map((blocker, index) => <li key={`${index}-${blocker}`}>{blocker}</li>)}</ul></div>
    </div>}
  </section>;
}
