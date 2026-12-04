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
  created_at?: string;
  size_bytes?: number;
  sha256?: string;
  engine_version?: string;
  availability: "verified" | "unavailable";
  availability_reason?: string;
  receipt?: ManagedLocalBackupReceipt;
};

export type ManagedLocalBackupReceipt = {
  version: number;
  receipt_id: string;
  backup_id: string;
  created_at: string;
  size_bytes: number;
  sha256: string;
  engine_version: string;
  status: string;
  failure_code?: string;
  recorded_at: string;
  retention_policy_id: string;
  retention_max_entries: number;
  retention_max_backup_bytes: number;
  retention_max_total_bytes: number;
  retention_entry_count: number;
  retention_payload_bytes: number;
};

export type ManagedLocalBackupPendingStage = {
  backup_id: string;
  snapshot_present: boolean;
  snapshot_size_bytes: number;
  snapshot_sha256: string;
  receipt_present: boolean;
  receipt_size_bytes: number;
  receipt_sha256: string;
};

export type ManagedLocalBackupRetention = {
  policy_id: string;
  automatic_deletion: boolean;
  max_entries: number;
  max_backup_bytes: number;
  max_total_bytes: number;
  entry_count: number;
  payload_bytes: number;
  remaining_bytes: number;
  can_create: boolean;
};

export type ManagedLocalBackupsResult = {
  synthetic_only: boolean;
  activation_allowed: boolean;
  inventory_complete: boolean;
  inventory_issue?: string;
  unavailable_count: number;
  backups: ManagedLocalBackup[];
  pending_stages: ManagedLocalBackupPendingStage[];
  retention: ManagedLocalBackupRetention;
};

export type ManagedLocalBackupCreateResult = {
  synthetic_only: boolean;
  activation_allowed: boolean;
  location: "service-owned-local-vault";
  backup: ManagedLocalBackup;
};

export const maxManagedLocalBackupInventoryEntries = 64;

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

export async function requestManagedLocalBackupCreate(): Promise<ManagedLocalBackupCreateResult> {
  const response = await fetch("/api/v1/storage/managed-backups", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ confirm_synthetic_only: true, confirm_local_snapshot: true }),
    cache: "no-store",
  });
  return readJSON<ManagedLocalBackupCreateResult>(response);
}

export async function requestManagedLocalBackupStageDiscard(stage: ManagedLocalBackupPendingStage): Promise<unknown> {
  const response = await fetch(`/api/v1/storage/managed-backups/stages/${encodeURIComponent(stage.backup_id)}/discard`, {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      confirm_synthetic_only: true,
      confirm_exact_stage: true,
      expected_snapshot_sha256: stage.snapshot_sha256,
      expected_receipt_sha256: stage.receipt_sha256,
    }),
    cache: "no-store",
  });
  return readJSON<unknown>(response);
}

export function managedLocalBackupStageDiscardMatches(value: unknown, stage: ManagedLocalBackupPendingStage): boolean {
  if (!value || typeof value !== "object" || Array.isArray(value) ||
      !hasExactKeys(value, ["synthetic_only", "activation_allowed", "backup_id", "snapshot_sha256", "receipt_sha256", "snapshot_removed", "receipt_removed", "readback_verified", "remaining_stage_count"])) return false;
  const result = value as Record<string, unknown>;
  return result.synthetic_only === true && result.activation_allowed === false && result.backup_id === stage.backup_id &&
    result.snapshot_sha256 === stage.snapshot_sha256 && result.receipt_sha256 === stage.receipt_sha256 &&
    result.snapshot_removed === stage.snapshot_present && result.receipt_removed === stage.receipt_present &&
    result.readback_verified === true && Number.isSafeInteger(result.remaining_stage_count) && Number(result.remaining_stage_count) >= 0;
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
  if (!value || typeof value !== "object" || Array.isArray(value) ||
      !hasOnlyKeys(value, ["id", "created_at", "size_bytes", "sha256", "engine_version", "availability", "availability_reason", "receipt"])) return false;
  const backup = value as Partial<ManagedLocalBackup>;
  if (typeof backup.id !== "string" || !/^[0-9a-f]{32}$/.test(backup.id) ||
      (backup.availability !== "verified" && backup.availability !== "unavailable")) return false;
  const hasValidCreatedAt = backup.created_at === undefined || (typeof backup.created_at === "string" && Number.isFinite(Date.parse(backup.created_at)));
  const hasValidSize = backup.size_bytes === undefined || (Number.isSafeInteger(backup.size_bytes) && Number(backup.size_bytes) > 0);
  const hasValidDigest = backup.sha256 === undefined || (typeof backup.sha256 === "string" && /^[0-9a-f]{64}$/.test(backup.sha256));
  const hasValidEngine = backup.engine_version === undefined || (typeof backup.engine_version === "string" && Boolean(backup.engine_version.trim()));
  if (!hasValidCreatedAt || !hasValidSize || !hasValidDigest || !hasValidEngine ||
      (backup.availability_reason !== undefined && (typeof backup.availability_reason !== "string" || !backup.availability_reason.trim()))) return false;
  if (backup.availability === "unavailable") return backup.availability_reason !== undefined;
  return backup.created_at !== undefined && backup.size_bytes !== undefined && backup.sha256 !== undefined &&
    backup.engine_version !== undefined && isManagedLocalBackupReceipt(backup.receipt) &&
    backup.receipt.backup_id === backup.id && backup.receipt.created_at === backup.created_at &&
    backup.receipt.size_bytes === backup.size_bytes && backup.receipt.sha256 === backup.sha256 &&
    backup.receipt.engine_version === backup.engine_version && backup.receipt.status === "verified" &&
    backup.receipt.receipt_id.length === 64;
}

export function isManagedLocalBackupsResult(value: unknown): value is ManagedLocalBackupsResult {
  if (!value || typeof value !== "object" || Array.isArray(value) ||
      !hasOnlyKeys(value, ["synthetic_only", "activation_allowed", "inventory_complete", "inventory_issue", "unavailable_count", "backups", "pending_stages", "retention"])) return false;
  const result = value as Partial<ManagedLocalBackupsResult>;
  if (!(result.synthetic_only === true && result.activation_allowed === false && typeof result.inventory_complete === "boolean" &&
    (result.inventory_issue === undefined || typeof result.inventory_issue === "string") &&
    Number.isSafeInteger(result.unavailable_count) && Number(result.unavailable_count) >= 0 &&
    Array.isArray(result.backups) && Array.isArray(result.pending_stages) && isManagedLocalBackupRetention(result.retention))) return false;
  return result.backups.length <= maxManagedLocalBackupInventoryEntries && result.pending_stages.length <= maxManagedLocalBackupInventoryEntries &&
    result.backups.every(isManagedLocalBackupMetadata) &&
    result.pending_stages.every(isManagedLocalBackupPendingStage) &&
    new Set(result.backups.map((backup) => backup.id)).size === result.backups.length &&
    (result.inventory_complete !== true || (result.unavailable_count === 0 && result.pending_stages.length === 0 &&
      result.backups.every((backup) => backup.availability === "verified")));
}

export function isManagedLocalBackupCreateResult(value: unknown): value is ManagedLocalBackupCreateResult {
  if (!value || typeof value !== "object" || Array.isArray(value) ||
      !hasExactKeys(value, ["synthetic_only", "activation_allowed", "location", "backup"])) return false;
  const result = value as Partial<ManagedLocalBackupCreateResult>;
  return result.synthetic_only === true && result.activation_allowed === false &&
    result.location === "service-owned-local-vault" && isManagedLocalBackupMetadata(result.backup);
}

export function managedCreatedBackupMatchesInventory(
  createdValue: unknown,
  inventoryValue: unknown,
): createdValue is ManagedLocalBackupCreateResult {
  return isManagedLocalBackupCreateResult(createdValue) &&
    isManagedLocalBackupsResult(inventoryValue) &&
    inventoryValue.inventory_complete &&
    inventoryValue.backups.some((backup) => sameManagedLocalBackup(backup, createdValue.backup));
}

function hasExactKeys(value: object, keys: string[]): boolean {
  const actual = Object.keys(value);
  return actual.length === keys.length && keys.every((key) => Object.hasOwn(value, key));
}

function hasOnlyKeys(value: object, keys: string[]): boolean {
  return Object.keys(value).every((key) => keys.includes(key));
}

function isManagedLocalBackupReceipt(value: unknown): value is ManagedLocalBackupReceipt {
  if (!value || typeof value !== "object" || Array.isArray(value) ||
      !hasOnlyKeys(value, ["version", "receipt_id", "backup_id", "created_at", "size_bytes", "sha256", "engine_version", "status", "failure_code", "recorded_at", "retention_policy_id", "retention_max_entries", "retention_max_backup_bytes", "retention_max_total_bytes", "retention_entry_count", "retention_payload_bytes"])) return false;
  const receipt = value as Partial<ManagedLocalBackupReceipt>;
  return receipt.version === 1 && typeof receipt.receipt_id === "string" && /^[0-9a-f]{64}$/.test(receipt.receipt_id) &&
    typeof receipt.backup_id === "string" && /^[0-9a-f]{32}$/.test(receipt.backup_id) &&
    typeof receipt.created_at === "string" && Number.isFinite(Date.parse(receipt.created_at)) &&
    Number.isSafeInteger(receipt.size_bytes) && Number(receipt.size_bytes) > 0 &&
    typeof receipt.sha256 === "string" && /^[0-9a-f]{64}$/.test(receipt.sha256) &&
    typeof receipt.engine_version === "string" && Boolean(receipt.engine_version.trim()) &&
    typeof receipt.status === "string" && (receipt.failure_code === undefined || typeof receipt.failure_code === "string") &&
    typeof receipt.recorded_at === "string" && Number.isFinite(Date.parse(receipt.recorded_at)) &&
    typeof receipt.retention_policy_id === "string" && Boolean(receipt.retention_policy_id.trim()) &&
    Number.isSafeInteger(receipt.retention_max_entries) && Number(receipt.retention_max_entries) > 0 &&
    Number.isSafeInteger(receipt.retention_max_backup_bytes) && Number(receipt.retention_max_backup_bytes) > 0 &&
    Number.isSafeInteger(receipt.retention_max_total_bytes) && Number(receipt.retention_max_total_bytes) > 0 &&
    Number.isSafeInteger(receipt.retention_entry_count) && Number(receipt.retention_entry_count) > 0 &&
    Number.isSafeInteger(receipt.retention_payload_bytes) && Number(receipt.retention_payload_bytes) >= Number(receipt.size_bytes);
}

function isManagedLocalBackupPendingStage(value: unknown): value is ManagedLocalBackupPendingStage {
  if (!value || typeof value !== "object" || Array.isArray(value) ||
      !hasExactKeys(value, ["backup_id", "snapshot_present", "snapshot_size_bytes", "snapshot_sha256", "receipt_present", "receipt_size_bytes", "receipt_sha256"])) return false;
  const stage = value as Partial<ManagedLocalBackupPendingStage>;
  return typeof stage.backup_id === "string" && /^[0-9a-f]{32}$/.test(stage.backup_id) &&
    typeof stage.snapshot_present === "boolean" && Number.isSafeInteger(stage.snapshot_size_bytes) && Number(stage.snapshot_size_bytes) >= 0 &&
    typeof stage.snapshot_sha256 === "string" && (stage.snapshot_sha256 === "" || /^[0-9a-f]{64}$/.test(stage.snapshot_sha256)) &&
    typeof stage.receipt_present === "boolean" && Number.isSafeInteger(stage.receipt_size_bytes) && Number(stage.receipt_size_bytes) >= 0 &&
    typeof stage.receipt_sha256 === "string" && (stage.receipt_sha256 === "" || /^[0-9a-f]{64}$/.test(stage.receipt_sha256));
}

function isManagedLocalBackupRetention(value: unknown): value is ManagedLocalBackupRetention {
  if (!value || typeof value !== "object" || Array.isArray(value) ||
      !hasExactKeys(value, ["policy_id", "automatic_deletion", "max_entries", "max_backup_bytes", "max_total_bytes", "entry_count", "payload_bytes", "remaining_bytes", "can_create"])) return false;
  const retention = value as Partial<ManagedLocalBackupRetention>;
  return typeof retention.policy_id === "string" && Boolean(retention.policy_id.trim()) &&
    typeof retention.automatic_deletion === "boolean" && Number.isSafeInteger(retention.max_entries) && Number(retention.max_entries) > 0 &&
    Number.isSafeInteger(retention.max_backup_bytes) && Number(retention.max_backup_bytes) > 0 &&
    Number.isSafeInteger(retention.max_total_bytes) && Number(retention.max_total_bytes) > 0 &&
    Number.isSafeInteger(retention.entry_count) && Number(retention.entry_count) >= 0 &&
    Number.isSafeInteger(retention.payload_bytes) && Number(retention.payload_bytes) >= 0 &&
    Number.isSafeInteger(retention.remaining_bytes) && Number(retention.remaining_bytes) >= 0 && typeof retention.can_create === "boolean";
}

function sameManagedLocalBackup(left: ManagedLocalBackup, right: ManagedLocalBackup): boolean {
  return left.id === right.id && left.created_at === right.created_at && left.size_bytes === right.size_bytes &&
    left.sha256 === right.sha256 && left.engine_version === right.engine_version && left.availability === right.availability &&
    left.receipt?.receipt_id === right.receipt?.receipt_id;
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
  const [managedCreateConfirmed, setManagedCreateConfirmed] = useState(false);
  const [managedCreatedBackup, setManagedCreatedBackup] = useState<ManagedLocalBackup | null>(null);
  const [managedCreateUnknown, setManagedCreateUnknown] = useState(false);
  const [managedStageID, setManagedStageID] = useState("");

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
      setManagedBackupID(loaded.backups.find((backup) => backup.availability === "verified")?.id ?? "");
      setManagedCreateUnknown(false);
      setManagedCreateConfirmed(false);
    } catch (cause) {
      setManagedBackups(null);
      setManagedBackupID("");
      setManagedError(cause instanceof Error ? cause.message : "The protected local backup inventory is unavailable.");
    } finally {
      setManagedBusy(false);
    }
  };

  const createManagedBackup = async () => {
    if (!managedCreateConfirmed || managedCreateUnknown) return;
    setManagedBusy(true);
    setManagedError("");
    setManagedCreatedBackup(null);
    try {
      const created = await requestManagedLocalBackupCreate();
      const inventory = await listManagedLocalBackups();
      if (!managedCreatedBackupMatchesInventory(created, inventory)) {
        throw new Error("The new backup could not be confirmed in the protected inventory.");
      }
      setManagedBackups(inventory);
      setManagedBackupID(created.backup.id);
      setManagedCreatedBackup(created.backup);
      setManagedCreateConfirmed(false);
    } catch (cause) {
      setManagedCreateUnknown(true);
      setManagedCreateConfirmed(false);
      setManagedError(`${cause instanceof Error ? cause.message : "The backup result is uncertain."} Check protected local backups before deciding whether to try again; BHG will not retry creation automatically.`);
    } finally {
      setManagedBusy(false);
    }
  };

  const previewManagedBackup = async () => {
    if (!managedBackupID) return;
    const selectedBackup = managedBackups?.backups.find((backup) => backup.id === managedBackupID && backup.availability === "verified");
    if (!managedBackups?.inventory_complete || !selectedBackup) {
      setManagedPreview(null);
      setManagedError("The selected backup is unavailable or the inventory is incomplete. Refresh and resolve the inventory before previewing it.");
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

  const discardManagedStage = async (stage: ManagedLocalBackupPendingStage) => {
    if (!syntheticOnlyConfirmed || managedStageID !== stage.backup_id || managedBusy) return;
    setManagedBusy(true);
    setManagedError("");
    setManagedPreview(null);
    try {
      const result = await requestManagedLocalBackupStageDiscard(stage);
      if (!managedLocalBackupStageDiscardMatches(result, stage)) throw new Error("The service did not confirm removal of the exact pending artifacts.");
      const fresh = await listManagedLocalBackups();
      if (!isManagedLocalBackupsResult(fresh) || fresh.pending_stages.some((candidate) => candidate.backup_id === stage.backup_id)) {
        throw new Error("The pending stage remains in the fresh inventory. Refresh before taking another action.");
      }
      setManagedBackups(fresh);
      setManagedBackupID(fresh.backups.find((backup) => backup.availability === "verified")?.id ?? "");
      setManagedStageID("");
    } catch (cause) {
      setManagedError(cause instanceof Error ? cause.message : "The exact pending artifacts could not be verified after discard.");
    } finally {
      setManagedBusy(false);
    }
  };

  const selectManagedBackup = (backupID: string) => {
    setManagedBackupID(backupID);
    setManagedPreview(null);
    setManagedError("");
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
          In the protected Windows SQLCipher host, you can create a device-local encrypted snapshot of the synthetic store, inspect its verified inventory, and copy a selected backup into isolated read-only quarantine. Activation and real-data backup remain unavailable.
        </p>
        <p>This previews one local vault candidate. Coordinated family compartment restore has a separate synthetic review.</p>
        <label className="bhg-restore-preview__consent">
          <input type="checkbox" checked={managedCreateConfirmed} disabled={managedBusy || managedCreateUnknown}
            onChange={(event) => setManagedCreateConfirmed(event.target.checked)} />
          <span>I confirm this is the synthetic test store and want one encrypted snapshot in BHG's protected local vault.</span>
        </label>
        <div className="bhg-restore-preview__actions">
          <button type="button" onClick={() => void createManagedBackup()}
            disabled={managedBusy || !managedCreateConfirmed || managedCreateUnknown || managedBackups?.inventory_complete === false}>
            {managedBusy ? "Checking protected storage..." : "Create one protected local backup"}
          </button>
          <button type="button" onClick={() => void loadManagedBackups()} disabled={managedBusy}>
            {managedBusy ? "Checking protected storage..." : "Check protected local backups"}
          </button>
        </div>
        {managedCreatedBackup && (
          <p role="status">Created and verified one encrypted synthetic snapshot in the service-owned local vault: <code>{managedCreatedBackup.id}</code>, {managedCreatedBackup.size_bytes} bytes, {managedCreatedBackup.engine_version}. SHA-256: <code>{managedCreatedBackup.sha256}</code>. This backup is not a portable export and cannot be activated here.</p>
        )}
        {managedError && <p className="bhg-restore-preview__message is-error" role="alert">{managedError}</p>}
        {managedBackups && (
          <>
            {!managedBackups.inventory_complete && (
              <p className="bhg-restore-preview__message is-error" role="alert">
                Backup inventory is incomplete{managedBackups.inventory_issue ? ` (${managedBackups.inventory_issue.replaceAll("_", " ")})` : ""}. {managedBackups.unavailable_count} unavailable backup(s), {managedBackups.pending_stages.length} pending stage(s). Creation, retention, and restore preview are blocked until every backup is verified.
              </p>
            )}
            {managedBackups.pending_stages.map((stage) => (
              <div className="bhg-restore-preview__blockers" key={stage.backup_id}>
                <strong>Incomplete backup stage · <code>{stage.backup_id}</code></strong>
                {stage.snapshot_present && <p>Snapshot stage · {stage.snapshot_size_bytes} bytes · SHA-256 <code>{stage.snapshot_sha256}</code></p>}
                {stage.receipt_present && <p>Receipt stage · {stage.receipt_size_bytes} bytes · SHA-256 <code>{stage.receipt_sha256}</code></p>}
                <label className="bhg-restore-preview__consent">
                  <input type="checkbox" checked={managedStageID === stage.backup_id} disabled={managedBusy || !syntheticOnlyConfirmed}
                    onChange={(event) => setManagedStageID(event.target.checked ? stage.backup_id : "")} />
                  <span>Confirm discard of only these exact staged artifacts</span>
                </label>
                <button type="button" onClick={() => void discardManagedStage(stage)}
                  disabled={managedBusy || !syntheticOnlyConfirmed || managedStageID !== stage.backup_id}>Discard exact stage</button>
              </div>
            ))}
            <p role="status">Retention: {managedBackups.retention.max_entries} maximum snapshots, {managedBackups.retention.max_backup_bytes} bytes per snapshot, {managedBackups.retention.max_total_bytes} bytes total. Automatic 7 daily / 4 weekly / 3 monthly retention is {managedBackups.retention.automatic_deletion ? "enabled" : "disabled"}.</p>
            {managedBackups.backups.filter((backup) => backup.availability === "verified").length === 0 ? (
              <p role="status">No verified synthetic local backups are available. {managedBackups.unavailable_count > 0 ? `${managedBackups.unavailable_count} backup(s) need review.` : ""}</p>
            ) : (
              <>
                <label className="bhg-restore-preview__managed-select">
                  <span>Choose a verified synthetic backup</span>
                  <select value={managedBackupID} disabled={managedBusy} onChange={(event) => selectManagedBackup(event.target.value)}>
                    {managedBackups.backups.filter((backup) => backup.availability === "verified").map((backup) => (
                      <option value={backup.id} key={backup.id}>
                        {new Date(backup.created_at ?? "").toLocaleString()} | {backup.size_bytes} bytes | {backup.engine_version}
                      </option>
                    ))}
                  </select>
                </label>
                <div className="bhg-restore-preview__actions">
                  <button type="button" onClick={() => void previewManagedBackup()} disabled={managedBusy || !managedBackupID || !managedBackups.inventory_complete}>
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
              <div><dt>Created</dt><dd>{managedPreview.backup.created_at ? new Date(managedPreview.backup.created_at).toLocaleString() : "Unavailable"}</dd></div>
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
