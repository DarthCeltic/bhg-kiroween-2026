import { useState } from "react";
import { ParticipantFamilyRestoreAssessment } from "./ParticipantFamilyRestoreAssessment";
import type {
  ParticipantFamilyRestoreCandidateView,
  ParticipantFamilyRestoreCheckpointView,
} from "./ParticipantFamilyRestoreAssessment";
import "./restore-preview.css";

export type SyntheticRestorePreviewEntry = {
  path: string;
  size: number;
  sha256: string;
};

export type SyntheticRestorePreview = {
  state: string;
  schema_version: number;
  archive_bytes: number;
  archive_sha256: string;
  payload_digests_verified: boolean;
  payload_entry_count: number;
  payload_bytes: number;
  entries: SyntheticRestorePreviewEntry[];
};

export type SyntheticRestorePreviewResult = {
  synthetic_only: boolean;
  restored: boolean;
  activation_allowed: boolean;
  authentication_status: string;
  deletion_checkpoint_status: string;
  preview: SyntheticRestorePreview;
  restore_blockers: string[];
  // The current route omits participant-scoped evidence; absent fields must stay unavailable in the UI.
  participant_restore_candidate?: ParticipantFamilyRestoreCandidateView | null;
  participant_restore_checkpoint?: ParticipantFamilyRestoreCheckpointView | null;
};

export type ManagedLocalBackup = {
  id: string;
  created_at: string;
  size_bytes: number;
  sha256: string;
  engine_version: string;
};

export type ManagedLocalBackupsResult = {
  synthetic_only: boolean;
  activation_allowed: boolean;
  backups: ManagedLocalBackup[];
};

export const maxManagedLocalBackupInventoryEntries = 32;

export type ManagedLocalRestorePreview = {
  quarantine_id: string;
  backup: ManagedLocalBackup;
  quarantined_at: string;
  state: string;
  database_integrity: string;
  schema_version: number;
  store_revision: number;
  item_count: number;
  deletion_checkpoint_status: string;
  activation_allowed: boolean;
  restored: boolean;
  synthetic_only: boolean;
  blockers: string[];
};

async function readJSON<T>(response: Response): Promise<T> {
  const body = (await response.json()) as T | { error?: string };
  if (!response.ok) {
    const message = typeof body === "object" && body !== null && "error" in body && typeof body.error === "string"
      ? body.error
      : `Restore preview request failed with HTTP ${response.status}.`;
    throw new Error(message);
  }
  return body as T;
}

export async function requestSyntheticRestorePreview(): Promise<SyntheticRestorePreviewResult> {
  const response = await fetch("/api/v1/storage/restore-preview", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ synthetic_only_confirmed: true }),
  });
  return readJSON<SyntheticRestorePreviewResult>(response);
}

export async function listManagedLocalBackups(): Promise<ManagedLocalBackupsResult> {
  const response = await fetch("/api/v1/storage/managed-backups", {
    method: "GET",
    credentials: "same-origin",
    headers: { Accept: "application/json" },
    cache: "no-store",
  });
  return readJSON<ManagedLocalBackupsResult>(response);
}

export async function requestManagedLocalRestorePreview(backupID: string): Promise<ManagedLocalRestorePreview> {
  const response = await fetch(`/api/v1/storage/managed-backups/${encodeURIComponent(backupID)}/restore-preview`, {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ confirm_synthetic_only: true }),
    cache: "no-store",
  });
  return readJSON<ManagedLocalRestorePreview>(response);
}

export function isManagedLocalBackupMetadata(value: unknown): value is ManagedLocalBackup {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, ["id", "created_at", "size_bytes", "sha256", "engine_version"])) return false;
  const backup = value as Partial<ManagedLocalBackup>;
  return typeof backup.id === "string" && /^[0-9a-f]{32}$/.test(backup.id) &&
    typeof backup.created_at === "string" && Number.isFinite(Date.parse(backup.created_at)) &&
    Number.isSafeInteger(backup.size_bytes) && Number(backup.size_bytes) > 0 &&
    typeof backup.sha256 === "string" && /^[0-9a-f]{64}$/.test(backup.sha256) &&
    typeof backup.engine_version === "string" && Boolean(backup.engine_version.trim());
}

export function isManagedLocalBackupsResult(value: unknown): value is ManagedLocalBackupsResult {
  if (!value || typeof value !== "object" || Array.isArray(value) || !hasExactKeys(value, ["synthetic_only", "activation_allowed", "backups"])) return false;
  const result = value as Partial<ManagedLocalBackupsResult>;
  return result.synthetic_only === true && result.activation_allowed === false && Array.isArray(result.backups) &&
    result.backups.length <= maxManagedLocalBackupInventoryEntries && result.backups.every(isManagedLocalBackupMetadata) &&
    new Set(result.backups.map((backup) => backup.id)).size === result.backups.length;
}

function hasExactKeys(value: object, keys: string[]): boolean {
  const actual = Object.keys(value);
  return actual.length === keys.length && keys.every((key) => Object.hasOwn(value, key));
}

function sameManagedLocalBackup(left: ManagedLocalBackup, right: ManagedLocalBackup): boolean {
  return left.id === right.id && left.created_at === right.created_at && left.size_bytes === right.size_bytes &&
    left.sha256 === right.sha256 && left.engine_version === right.engine_version;
}

export function managedLocalRestorePreviewMatchesSelection(
  previewValue: unknown,
  selectedBackup: ManagedLocalBackup,
): previewValue is ManagedLocalRestorePreview {
  if (!isManagedLocalBackupMetadata(selectedBackup) || !previewValue || typeof previewValue !== "object") return false;
  const preview = previewValue as Partial<ManagedLocalRestorePreview>;
  return preview.quarantine_id === selectedBackup.id && isManagedLocalBackupMetadata(preview.backup) &&
    sameManagedLocalBackup(preview.backup, selectedBackup) &&
    typeof preview.quarantined_at === "string" && Number.isFinite(Date.parse(preview.quarantined_at)) &&
    preview.state === "quarantined" && preview.database_integrity === "verified-read-only" &&
    Number.isSafeInteger(preview.schema_version) && Number(preview.schema_version) >= 1 &&
    Number.isSafeInteger(preview.store_revision) && Number(preview.store_revision) >= 0 &&
    Number.isSafeInteger(preview.item_count) && Number(preview.item_count) >= 0 &&
    preview.deletion_checkpoint_status === "not-qualified" && preview.activation_allowed === false &&
    preview.restored === false && preview.synthetic_only === true && Array.isArray(preview.blockers) &&
    preview.blockers.length > 0 && preview.blockers.every((blocker) => typeof blocker === "string" && Boolean(blocker.trim()));
}

export function RestorePreviewSummary({ result }: { result: SyntheticRestorePreviewResult }) {
  return (
    <div className="bhg-restore-preview__summary" aria-label="Synthetic backup quarantine preview">
      <div className="bhg-restore-preview__status">
        <strong>Quarantine preview only · not restored</strong>
        <span>{result.preview.state}</span>
      </div>
      <dl className="bhg-restore-preview__facts">
        <div><dt>Backup identity</dt><dd>Built-in synthetic fixture · age not applicable</dd></div>
        <div><dt>Schema</dt><dd>Version {result.preview.schema_version}</dd></div>
        <div><dt>Archive size</dt><dd>{result.preview.archive_bytes} bytes</dd></div>
        <div><dt>Payload entries</dt><dd>{result.preview.payload_entry_count} · {result.preview.payload_bytes} bytes</dd></div>
        <div><dt>Archive origin</dt><dd>{result.authentication_status.replaceAll("_", " ")}</dd></div>
        <div><dt>Deletion checkpoint</dt><dd>{result.deletion_checkpoint_status.replaceAll("_", " ")}</dd></div>
        <div className="bhg-restore-preview__digest"><dt>Archive SHA-256</dt><dd><code>{result.preview.archive_sha256}</code></dd></div>
      </dl>

      <div className="bhg-restore-preview__entries">
        <h3>Payload metadata</h3>
        {result.preview.entries.map((entry) => (
          <article key={entry.path}>
            <strong>{entry.path}</strong>
            <span>{entry.size} bytes</span>
            <code>{entry.sha256}</code>
          </article>
        ))}
        <p>
          Member digests {result.preview.payload_digests_verified ? "match the manifest" : "were not verified"}; they do not authenticate archive origin.
        </p>
      </div>

      <div className="bhg-restore-preview__blockers">
        <h3>Why it is not restored</h3>
        <ul>{result.restore_blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul>
        <p>No file was extracted or written, no database was opened, and activation is disabled.</p>
      </div>

      <ParticipantFamilyRestoreAssessment
        candidate={result.participant_restore_candidate ?? null}
        currentCheckpoint={result.participant_restore_checkpoint ?? null}
      />
    </div>
  );
}

export default function RestorePreviewPanel() {
  const [syntheticOnlyConfirmed, setSyntheticOnlyConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<SyntheticRestorePreviewResult | null>(null);
  const [managedBackups, setManagedBackups] = useState<ManagedLocalBackupsResult | null>(null);
  const [managedBackupID, setManagedBackupID] = useState("");
  const [managedPreview, setManagedPreview] = useState<ManagedLocalRestorePreview | null>(null);
  const [managedBusy, setManagedBusy] = useState(false);
  const [managedError, setManagedError] = useState("");

  const previewSyntheticBackup = async () => {
    setBusy(true);
    setError("");
    setResult(null);
    try {
      setResult(await requestSyntheticRestorePreview());
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The synthetic restore preview could not be loaded.");
    } finally {
      setBusy(false);
    }
  };

  const loadManagedBackups = async () => {
    setManagedBusy(true);
    setManagedError("");
    setManagedPreview(null);
    try {
      const loaded = await listManagedLocalBackups();
      if (!isManagedLocalBackupsResult(loaded)) {
        throw new Error(`The host did not return an exact, unique synthetic backup inventory of at most ${maxManagedLocalBackupInventoryEntries} metadata-only rows with activation disabled.`);
      }
      setManagedBackups(loaded);
      setManagedBackupID(loaded.backups[0]?.id ?? "");
    } catch (cause) {
      setManagedBackups(null);
      setManagedBackupID("");
      setManagedError(cause instanceof Error ? cause.message : "The protected local backup inventory is unavailable.");
    } finally {
      setManagedBusy(false);
    }
  };

  const previewManagedBackup = async () => {
    if (!managedBackupID) return;
    const selectedBackup = managedBackups?.backups.find((backup) => backup.id === managedBackupID);
    if (!selectedBackup) {
      setManagedPreview(null);
      setManagedError("The selected backup is no longer in the verified inventory. Refresh the list before previewing it.");
      return;
    }
    setManagedBusy(true);
    setManagedError("");
    setManagedPreview(null);
    try {
      const preview = await requestManagedLocalRestorePreview(managedBackupID);
      if (!managedLocalRestorePreviewMatchesSelection(preview, selectedBackup)) {
        throw new Error("The host did not return complete quarantine evidence for the exact selected backup. No candidate was shown.");
      }
      setManagedPreview(preview);
    } catch (cause) {
      setManagedError(cause instanceof Error ? cause.message : "The selected backup could not be verified in quarantine.");
    } finally {
      setManagedBusy(false);
    }
  };

  return (
    <section className="bhg-restore-preview" aria-labelledby="restore-preview-title">
      <header className="bhg-restore-preview__header">
        <div>
          <p className="bhg-restore-preview__eyebrow">SYNTHETIC RESTORE PREVIEW</p>
          <h2 id="restore-preview-title">Inspect a quarantined backup sample</h2>
        </div>
        <span className="bhg-restore-preview__state" role="status">Preview only</span>
      </header>

      <p className="bhg-restore-preview__disclosure">
        This opens a built-in in-memory synthetic archive. It does not select or read a backup file, access a product vault, or restore real data.
      </p>

      <label className="bhg-restore-preview__consent">
        <input
          type="checkbox"
          checked={syntheticOnlyConfirmed}
          disabled={busy}
          onChange={(event) => setSyntheticOnlyConfirmed(event.target.checked)}
        />
        <span>I confirm this preview uses only the synthetic fixture.</span>
      </label>

      <div className="bhg-restore-preview__actions">
        <button type="button" onClick={() => void previewSyntheticBackup()} disabled={busy || !syntheticOnlyConfirmed}>
          {busy ? "Preparing preview…" : "Preview synthetic backup"}
        </button>
      </div>

      {error && <p className="bhg-restore-preview__message is-error" role="alert">{error}</p>}
      {result && <RestorePreviewSummary result={result} />}

      <section className="bhg-restore-preview__managed" aria-labelledby="managed-restore-title">
        <h3 id="managed-restore-title">Protected local backup candidate</h3>
        <p>
          This option appears only in the opt-in Windows SQLCipher host with a service-owned synthetic store. BHG copies the selected managed backup into an isolated read-only quarantine. It cannot activate or replace the current store.
        </p>
        <div className="bhg-restore-preview__actions">
          <button type="button" onClick={() => void loadManagedBackups()} disabled={managedBusy}>
            {managedBusy ? "Checking protected storage..." : "Check protected local backups"}
          </button>
        </div>
        {managedError && <p className="bhg-restore-preview__message is-error" role="alert">{managedError}</p>}
        {managedBackups && (
          <>
            {managedBackups.backups.length === 0 ? (
              <p role="status">No verified synthetic local backups are available.</p>
            ) : (
              <>
                <label className="bhg-restore-preview__managed-select">
                  <span>Choose a verified synthetic backup</span>
                  <select value={managedBackupID} disabled={managedBusy} onChange={(event) => setManagedBackupID(event.target.value)}>
                    {managedBackups.backups.map((backup) => (
                      <option value={backup.id} key={backup.id}>
                        {new Date(backup.created_at).toLocaleString()} | {backup.size_bytes} bytes | {backup.engine_version}
                      </option>
                    ))}
                  </select>
                </label>
                <div className="bhg-restore-preview__actions">
                  <button type="button" onClick={() => void previewManagedBackup()} disabled={managedBusy || !managedBackupID}>
                    {managedBusy ? "Verifying in quarantine..." : "Preview selected backup in quarantine"}
                  </button>
                </div>
              </>
            )}
          </>
        )}
        {managedPreview && (
          <div className="bhg-restore-preview__summary" aria-label="Protected local restore quarantine preview">
            <div className="bhg-restore-preview__status">
              <strong>Verified candidate; remains quarantined</strong>
              <span>{managedPreview.database_integrity}</span>
            </div>
            <dl className="bhg-restore-preview__facts">
              <div><dt>Backup ID</dt><dd><code>{managedPreview.backup.id}</code></dd></div>
              <div><dt>Created</dt><dd>{new Date(managedPreview.backup.created_at).toLocaleString()}</dd></div>
              <div><dt>Engine</dt><dd>{managedPreview.backup.engine_version}</dd></div>
              <div><dt>Schema</dt><dd>{managedPreview.schema_version}</dd></div>
              <div><dt>Revision</dt><dd>{managedPreview.store_revision}</dd></div>
              <div><dt>Items</dt><dd>{managedPreview.item_count}</dd></div>
              <div><dt>Deletion checkpoint</dt><dd>{managedPreview.deletion_checkpoint_status.replaceAll("_", " ")}</dd></div>
              <div className="bhg-restore-preview__digest"><dt>Backup SHA-256</dt><dd><code>{managedPreview.backup.sha256}</code></dd></div>
            </dl>
            <div className="bhg-restore-preview__blockers">
              <h3>Why activation is unavailable</h3>
              <ul>{managedPreview.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul>
              <p>No active-store replacement or provider action was attempted.</p>
            </div>
          </div>
        )}
      </section>
    </section>
  );
}
