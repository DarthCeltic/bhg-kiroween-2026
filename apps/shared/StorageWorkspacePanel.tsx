import { useRef, useState } from "react";
import { FullForgetReviewPanel, type FullForgetCandidate } from "./FullForgetReviewPanel";
import { LegacyPortableZipPreviewPanel } from "./LegacyPortableZipPreviewPanel";
import "./storage-workspace.css";

type ManagedBackup = {
  id: string;
  created_at?: string;
  size_bytes?: number;
  sha256?: string;
  engine_version?: string;
  availability: "verified" | "unavailable";
  availability_reason?: string;
  receipt?: ManagedBackupReceipt;
};

type ManagedBackupReceipt = {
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

type ManagedBackupPendingStage = {
  backup_id: string;
  snapshot_present: boolean;
  snapshot_size_bytes: number;
  snapshot_sha256: string;
  receipt_present: boolean;
  receipt_size_bytes: number;
  receipt_sha256: string;
};

type BackupRetention = {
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

type BackupInventory = {
  synthetic_only: true;
  activation_allowed: false;
  inventory_complete: boolean;
  inventory_issue?: string;
  unavailable_count: number;
  backups: ManagedBackup[];
  pending_stages: ManagedBackupPendingStage[];
  retention: BackupRetention;
};

type RestorePreview = {
  quarantine_id: string;
  backup: ManagedBackup;
  quarantined_at: string;
  state: "quarantined";
  database_integrity: "verified-read-only";
  schema_version: number;
  store_revision: number;
  item_count: number;
  deletion_checkpoint_status: "not-qualified";
  activation_allowed: false;
  restored: false;
  synthetic_only: true;
  blockers: string[];
};

type APIError = { error?: string };
const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855";
type PendingSnapshotCreate =
  | { kind: "unattributed" }
  | { kind: "identified"; backupID: string; snapshotSHA256: string; receiptID: string };

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isBackup(value: unknown): value is ManagedBackup {
  if (!isRecord(value) || typeof value.id !== "string" || !/^[0-9a-f]{32}$/.test(value.id) ||
    !hasOnlyKeys(value, ["id", "created_at", "size_bytes", "sha256", "engine_version", "availability", "availability_reason", "receipt"]) ||
    (value.availability !== "verified" && value.availability !== "unavailable")) return false;
  if (value.availability === "unavailable") return typeof value.availability_reason === "string" && value.availability_reason.trim().length > 0;
  if (typeof value.created_at !== "string" || !Number.isFinite(Date.parse(value.created_at)) ||
    typeof value.size_bytes !== "number" || !Number.isSafeInteger(value.size_bytes) || value.size_bytes <= 0 ||
    typeof value.sha256 !== "string" || !/^[0-9a-f]{64}$/.test(value.sha256) ||
    typeof value.engine_version !== "string" || value.engine_version.trim().length === 0 || !isRecord(value.receipt)) return false;
  const receipt = value.receipt;
  return hasOnlyKeys(receipt, ["version", "receipt_id", "backup_id", "created_at", "size_bytes", "sha256", "engine_version", "status", "failure_code", "recorded_at", "retention_policy_id", "retention_max_entries", "retention_max_backup_bytes", "retention_max_total_bytes", "retention_entry_count", "retention_payload_bytes"]) &&
    receipt.version === 1 && typeof receipt.receipt_id === "string" && /^[0-9a-f]{64}$/.test(receipt.receipt_id) &&
    receipt.backup_id === value.id && receipt.created_at === value.created_at &&
    receipt.size_bytes === value.size_bytes && receipt.sha256 === value.sha256 &&
    receipt.engine_version === value.engine_version && receipt.status === "verified" &&
    (receipt.failure_code === undefined || receipt.failure_code === "") &&
    typeof receipt.recorded_at === "string" && Number.isFinite(Date.parse(receipt.recorded_at)) &&
    receipt.retention_policy_id === "managed-local-7-4-3-v1" &&
    receipt.retention_max_entries === 64 && receipt.retention_max_backup_bytes === 128 * 1024 * 1024 &&
    receipt.retention_max_total_bytes === 512 * 1024 * 1024 &&
    typeof receipt.retention_entry_count === "number" && Number.isSafeInteger(receipt.retention_entry_count) && receipt.retention_entry_count >= 1 && receipt.retention_entry_count <= 64 &&
    typeof receipt.retention_payload_bytes === "number" && Number.isSafeInteger(receipt.retention_payload_bytes) && receipt.retention_payload_bytes >= value.size_bytes && receipt.retention_payload_bytes <= 512 * 1024 * 1024;
}

function isInventory(value: unknown): value is BackupInventory {
  if (!isRecord(value) || !hasOnlyKeys(value, ["synthetic_only", "activation_allowed", "inventory_complete", "inventory_issue", "unavailable_count", "backups", "pending_stages", "retention"]) ||
    value.synthetic_only !== true || value.activation_allowed !== false || typeof value.inventory_complete !== "boolean" ||
    !Number.isSafeInteger(value.unavailable_count) || Number(value.unavailable_count) < 0 ||
    (value.inventory_issue !== undefined && typeof value.inventory_issue !== "string") ||
    !Array.isArray(value.backups) || !value.backups.every(isBackup) ||
    new Set(value.backups.map((backup) => backup.id)).size !== value.backups.length ||
    !Array.isArray(value.pending_stages) || !value.pending_stages.every(isPendingStage) ||
    new Set(value.pending_stages.map((stage) => stage.backup_id)).size !== value.pending_stages.length ||
    !isBackupRetention(value.retention)) return false;

  const retention = value.retention;
  const backups = value.backups as ManagedBackup[];
  const stages = value.pending_stages as ManagedBackupPendingStage[];
  const unavailableCount = backups.filter((backup) => backup.availability === "unavailable").length;
  const knownIDs = new Set([...backups.map((backup) => backup.id), ...stages.map((stage) => stage.backup_id)]);
  const verifiedPayloadBytes = backups.reduce((total, backup) =>
    total + (backup.availability === "verified" ? backup.size_bytes ?? 0 : 0), 0);
  const normalizedIssue = typeof value.inventory_issue === "string" ? value.inventory_issue.trim() : "";
  if (unavailableCount !== value.unavailable_count || retention.entry_count !== knownIDs.size ||
    retention.payload_bytes < verifiedPayloadBytes ||
    retention.payload_bytes + retention.remaining_bytes !== retention.max_total_bytes ||
    (value.inventory_complete && normalizedIssue !== "") || (!value.inventory_complete && normalizedIssue === "")) return false;
  if (value.inventory_complete) {
    return unavailableCount === 0 && stages.length === 0 &&
      backups.every((backup) => backup.availability === "verified" && backup.size_bytes! <= retention.max_backup_bytes) &&
      retention.entry_count === backups.length &&
      retention.payload_bytes === verifiedPayloadBytes &&
      retention.can_create === (retention.entry_count < retention.max_entries && retention.payload_bytes < retention.max_total_bytes);
  }
  return retention.can_create === false;
}

function isBackupRetention(value: unknown): value is BackupRetention {
  if (!isRecord(value) || !hasOnlyKeys(value, ["policy_id", "automatic_deletion", "max_entries", "max_backup_bytes", "max_total_bytes", "entry_count", "payload_bytes", "remaining_bytes", "can_create"])) return false;
  return value.policy_id === "managed-local-7-4-3-v1" && value.automatic_deletion === true &&
    Number.isSafeInteger(value.max_entries) && Number(value.max_entries) === 64 &&
    Number.isSafeInteger(value.max_backup_bytes) && Number(value.max_backup_bytes) === 128 * 1024 * 1024 &&
    Number.isSafeInteger(value.max_total_bytes) && Number(value.max_total_bytes) === 512 * 1024 * 1024 &&
    Number.isSafeInteger(value.entry_count) && Number(value.entry_count) >= 0 && Number(value.entry_count) <= 64 &&
    Number.isSafeInteger(value.payload_bytes) && Number(value.payload_bytes) >= 0 && Number(value.payload_bytes) <= 512 * 1024 * 1024 &&
    Number.isSafeInteger(value.remaining_bytes) && Number(value.remaining_bytes) >= 0 &&
    typeof value.can_create === "boolean";
}

function isPendingStage(value: unknown): value is ManagedBackupPendingStage {
  if (!isRecord(value) || !hasOnlyKeys(value, ["backup_id", "snapshot_present", "snapshot_size_bytes", "snapshot_sha256", "receipt_present", "receipt_size_bytes", "receipt_sha256"])) return false;
  const snapshotSizeBytes = value.snapshot_size_bytes;
  const receiptSizeBytes = value.receipt_size_bytes;
  if (typeof snapshotSizeBytes !== "number" || !Number.isSafeInteger(snapshotSizeBytes) || snapshotSizeBytes < 0 ||
    snapshotSizeBytes > 128 * 1024 * 1024 || typeof receiptSizeBytes !== "number" || !Number.isSafeInteger(receiptSizeBytes) ||
    receiptSizeBytes < 0 || receiptSizeBytes > 16 * 1024) return false;
  return typeof value.backup_id === "string" && /^[0-9a-f]{32}$/.test(value.backup_id) &&
    typeof value.snapshot_present === "boolean" &&
    typeof value.snapshot_sha256 === "string" && (value.snapshot_sha256 === "" || /^[0-9a-f]{64}$/.test(value.snapshot_sha256)) &&
    typeof value.receipt_present === "boolean" &&
    typeof value.receipt_sha256 === "string" && (value.receipt_sha256 === "" || /^[0-9a-f]{64}$/.test(value.receipt_sha256)) &&
    (value.snapshot_present || value.receipt_present) &&
    (value.snapshot_present ? (snapshotSizeBytes === 0 ? value.snapshot_sha256 === emptySHA256 : value.snapshot_sha256 !== "") : snapshotSizeBytes === 0 && value.snapshot_sha256 === "") &&
    (value.receipt_present ? (receiptSizeBytes === 0 ? value.receipt_sha256 === emptySHA256 : value.receipt_sha256 !== "") : receiptSizeBytes === 0 && value.receipt_sha256 === "");
}

function pendingStageConfirmationKey(stage: ManagedBackupPendingStage) {
  return [stage.backup_id, stage.snapshot_present, stage.snapshot_size_bytes, stage.snapshot_sha256,
    stage.receipt_present, stage.receipt_size_bytes, stage.receipt_sha256].join("|");
}

function hasOnlyKeys(value: Record<string, unknown>, allowed: string[]) {
  return Object.keys(value).every((key) => allowed.includes(key));
}

function isRestorePreview(value: unknown, backupID: string): value is RestorePreview {
  return isRecord(value) && value.quarantine_id === backupID && isBackup(value.backup) && value.backup.availability === "verified" && value.backup.id === backupID &&
    typeof value.quarantined_at === "string" && Number.isFinite(Date.parse(value.quarantined_at)) &&
    value.state === "quarantined" && value.database_integrity === "verified-read-only" &&
    Number.isSafeInteger(value.schema_version) && Number(value.schema_version) > 0 &&
    Number.isSafeInteger(value.store_revision) && Number(value.store_revision) >= 0 &&
    Number.isSafeInteger(value.item_count) && Number(value.item_count) >= 0 &&
    value.deletion_checkpoint_status === "not-qualified" && value.activation_allowed === false &&
    value.restored === false && value.synthetic_only === true && Array.isArray(value.blockers) &&
    value.blockers.length > 0 && value.blockers.every((item) => typeof item === "string" && item.trim().length > 0);
}

async function requestJSON<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  headers.set("Accept", "application/json");
  if (init?.body) headers.set("Content-Type", "application/json");
  const response = await fetch(path, { ...init, headers, cache: "no-store", credentials: "same-origin", redirect: "error" });
  if (!response.ok) {
    let message = `The protected storage service returned ${response.status}.`;
    try {
      const body = await response.json() as APIError;
      if (typeof body.error === "string" && body.error.trim()) message = body.error;
    } catch {
      // Keep the status-based error when a response is not JSON.
    }
    throw new Error(message);
  }
  return await response.json() as T;
}

function formatDate(value: string) {
  const date = new Date(value);
  return Number.isFinite(date.valueOf()) ? date.toLocaleString() : "Date unavailable";
}

function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} bytes`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let size = bytes;
  let unit = -1;
  do {
    size /= 1024;
    unit += 1;
  } while (size >= 1024 && unit < units.length - 1);
  return `${size.toFixed(size >= 10 ? 0 : 1)} ${units[unit]}`;
}

function canCreateSnapshot(
  inventory: BackupInventory | null,
  pendingCreates: PendingSnapshotCreate[],
  allowCreateAfterUnresolved: boolean,
) {
  return inventory !== null && inventory.inventory_complete && inventory.retention.can_create &&
    (pendingCreates.length === 0 || allowCreateAfterUnresolved);
}

function inventoryMatchesPendingCreate(inventory: BackupInventory, pendingCreate: PendingSnapshotCreate) {
  if (pendingCreate.kind !== "identified") return false;
  return inventory.backups.some((backup) => backup.availability === "verified" && backup.id === pendingCreate.backupID &&
    backup.sha256 === pendingCreate.snapshotSHA256 && backup.receipt?.receipt_id === pendingCreate.receiptID);
}

export function StorageWorkspacePanel({ forgetCandidates = [], onFullForgetCompleted }: {
  forgetCandidates?: FullForgetCandidate[];
  onFullForgetCompleted?: () => void | Promise<void>;
} = {}) {
  const [backups, setBackups] = useState<BackupInventory | null>(null);
  const [preview, setPreview] = useState<RestorePreview | null>(null);
  const [confirmSynthetic, setConfirmSynthetic] = useState(false);
  const [confirmLocal, setConfirmLocal] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [confirmedStageKey, setConfirmedStageKey] = useState("");
  const [pendingCreateAttempts, setPendingCreateAttempts] = useState<PendingSnapshotCreate[]>([]);
  const [allowCreateAfterUnresolved, setAllowCreateAfterUnresolved] = useState(false);
  const requestInFlight = useRef(false);

  async function readInventory() {
    const value = await requestJSON<unknown>("/api/v1/storage/managed-backups");
    if (!isInventory(value)) throw new Error("The storage service returned an invalid or non-synthetic backup inventory. No backup details are shown.");
    return value;
  }

  async function refreshInventory() {
    if (requestInFlight.current) return;
    requestInFlight.current = true;
    setBusy(true);
    setError("");
    setNotice("");
    setConfirmedStageKey("");
    setAllowCreateAfterUnresolved(false);
    try {
      const fresh = await readInventory();
      setBackups(fresh);
      setPreview(null);
      if (pendingCreateAttempts.length > 0) {
        const stillUnresolved = pendingCreateAttempts.filter((attempt) =>
          !fresh.inventory_complete || !inventoryMatchesPendingCreate(fresh, attempt));
        setPendingCreateAttempts(stillUnresolved);
        if (stillUnresolved.length === 0) {
          setNotice("The exact snapshot from the earlier create attempt is now present in the complete verified inventory.");
        } else {
          const identified = stillUnresolved.filter((attempt) => attempt.kind === "identified");
          if (!fresh.inventory_complete) {
            setError("The inventory is still incomplete, so BHG cannot reconcile the earlier create attempt(s). Creation remains blocked.");
          } else if (identified.length > 0) {
            const backupIDs = identified.map((attempt) => attempt.kind === "identified" ? attempt.backupID : "").join(", ");
            setError(`The complete inventory does not contain the exact earlier snapshot(s) ${backupIDs} with their recorded digest and receipt. Creation remains blocked until they are matched or you explicitly choose another create.`);
          } else {
            setError("Inventory refreshed, but the earlier create response was lost, so BHG cannot attribute a new snapshot to that attempt. Creation remains blocked unless you explicitly choose another create.");
          }
        }
      } else {
        setNotice(fresh.inventory_complete
          ? `Verified ${fresh.backups.length} synthetic local ${fresh.backups.length === 1 ? "snapshot" : "snapshots"}.`
          : "");
      }
    } catch (cause) {
      setBackups(null);
      setPreview(null);
      setConfirmedStageKey("");
      setError(cause instanceof Error ? cause.message : "The protected backup inventory could not be verified.");
    } finally {
      requestInFlight.current = false;
      setBusy(false);
    }
  }

  async function createSnapshot() {
    if (!confirmSynthetic || !confirmLocal || !canCreateSnapshot(backups, pendingCreateAttempts, allowCreateAfterUnresolved) || requestInFlight.current) return;
    const continuingAfterUnresolved = pendingCreateAttempts.length > 0;
    let expectedCreateAttempt: Extract<PendingSnapshotCreate, { kind: "identified" }> | null = null;
    requestInFlight.current = true;
    setBusy(true);
    setError("");
    setNotice("");
    setPreview(null);
    setAllowCreateAfterUnresolved(false);
    let requestMayHaveReachedService = false;
    try {
      requestMayHaveReachedService = true;
      const created = await requestJSON<unknown>("/api/v1/storage/managed-backups", {
        method: "POST",
        body: JSON.stringify({ confirm_synthetic_only: true, confirm_local_snapshot: true }),
      });
      const createdBackup = isRecord(created) ? created.backup : undefined;
      if (!isRecord(created) || created.synthetic_only !== true || created.activation_allowed !== false ||
        created.location !== "service-owned-local-vault" || !isBackup(createdBackup) || createdBackup.availability !== "verified") {
        throw new Error("The create response did not match the synthetic local snapshot contract.");
      }
      const createdSnapshotSHA256 = createdBackup.sha256;
      const createdReceiptID = createdBackup.receipt?.receipt_id;
      if (typeof createdSnapshotSHA256 !== "string" || !/^[0-9a-f]{64}$/.test(createdSnapshotSHA256) ||
        typeof createdReceiptID !== "string" || !/^[0-9a-f]{64}$/.test(createdReceiptID)) {
        throw new Error("The create response did not include an exact snapshot digest and receipt identity.");
      }
      expectedCreateAttempt = {
        kind: "identified",
        backupID: createdBackup.id,
        snapshotSHA256: createdSnapshotSHA256,
        receiptID: createdReceiptID,
      };
      const fresh = await readInventory();
      if (!fresh.inventory_complete || !fresh.backups.some((backup) => backup.id === createdBackup.id && backup.sha256 === createdSnapshotSHA256 && backup.availability === "verified" && backup.receipt?.receipt_id === createdReceiptID)) {
        throw new Error("The snapshot response was received, but a fresh inventory did not verify that exact snapshot.");
      }
      setBackups(fresh);
      const stillUnresolved = pendingCreateAttempts.filter((attempt) =>
        attempt.kind === "identified" && (!fresh.inventory_complete || !inventoryMatchesPendingCreate(fresh, attempt)));
      setPendingCreateAttempts(stillUnresolved);
      setNotice(continuingAfterUnresolved
        ? stillUnresolved.length > 0
          ? "The new synthetic snapshot is verified, but the earlier identified snapshot is still unresolved. A duplicate may exist; review and match the listed snapshot before another unacknowledged create."
          : "The new synthetic snapshot is verified. You chose to continue while an earlier outcome was unresolved, so a duplicate snapshot may exist."
        : "The synthetic local snapshot was created and matched the fresh verified inventory.");
    } catch (cause) {
      setBackups(null);
      if (requestMayHaveReachedService) {
        const attempt: PendingSnapshotCreate = expectedCreateAttempt
          ? expectedCreateAttempt
          : { kind: "unattributed" };
        setPendingCreateAttempts((current) => [...current, attempt]);
      }
      setError(requestMayHaveReachedService
        ? `${cause instanceof Error ? cause.message : "The snapshot result is unknown."} Refresh the inventory to reconcile this attempt before another create.`
        : "The synthetic local snapshot could not be confirmed. Refresh the inventory before retrying.");
    } finally {
      requestInFlight.current = false;
      setBusy(false);
    }
  }

  async function previewRestore(backupID: string) {
    if (!confirmSynthetic || !backups?.inventory_complete || !backups.backups.some((backup) => backup.id === backupID && backup.availability === "verified") || requestInFlight.current || !/^[0-9a-f]{32}$/.test(backupID)) return;
    requestInFlight.current = true;
    setBusy(true);
    setError("");
    setNotice("");
    setPreview(null);
    try {
      const value = await requestJSON<unknown>(`/api/v1/storage/managed-backups/${backupID}/restore-preview`, {
        method: "POST",
        body: JSON.stringify({ confirm_synthetic_only: true }),
      });
      if (!isRestorePreview(value, backupID)) throw new Error("The restore preview did not satisfy the quarantined, read-only, non-activation contract.");
      setPreview(value);
      setNotice("Read-only quarantine preview verified. Nothing was restored or activated.");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The restore preview could not be verified.");
    } finally {
      requestInFlight.current = false;
      setBusy(false);
    }
  }

  async function discardPendingStage(stage: ManagedBackupPendingStage) {
    const stageKey = pendingStageConfirmationKey(stage);
    if (!confirmSynthetic || confirmedStageKey !== stageKey || requestInFlight.current) return;
    requestInFlight.current = true;
    setBusy(true);
    setConfirmedStageKey("");
    setError("");
    setNotice("");
    try {
      const response = await requestJSON<unknown>(`/api/v1/storage/managed-backups/stages/${stage.backup_id}/discard`, {
        method: "POST",
        body: JSON.stringify({
          confirm_synthetic_only: true,
          confirm_exact_stage: true,
          expected_snapshot_sha256: stage.snapshot_sha256,
          expected_receipt_sha256: stage.receipt_sha256,
        }),
      });
      if (!isRecord(response) || !hasOnlyKeys(response, ["synthetic_only", "activation_allowed", "backup_id", "snapshot_sha256", "receipt_sha256", "snapshot_removed", "receipt_removed", "readback_verified", "remaining_stage_count"]) ||
        response.synthetic_only !== true || response.activation_allowed !== false || response.backup_id !== stage.backup_id ||
        response.snapshot_sha256 !== stage.snapshot_sha256 || response.receipt_sha256 !== stage.receipt_sha256 ||
        response.snapshot_removed !== stage.snapshot_present || response.receipt_removed !== stage.receipt_present ||
        response.readback_verified !== true || !Number.isSafeInteger(response.remaining_stage_count)) {
        throw new Error("The service did not confirm removal of the exact pending artifacts.");
      }
      const fresh = await readInventory();
      if (fresh.pending_stages.some((candidate) => candidate.backup_id === stage.backup_id)) {
        throw new Error("The pending stage remains in the fresh inventory. Refresh before taking another action.");
      }
      setBackups(fresh);
      setConfirmedStageKey("");
      setNotice("The exact incomplete stage was removed and its absence was verified. Published snapshots were not changed.");
    } catch (cause) {
      setBackups(null);
      setPreview(null);
      setConfirmedStageKey("");
      setError(cause instanceof Error ? cause.message : "The pending backup stage could not be verified after discard.");
    } finally {
      requestInFlight.current = false;
      setBusy(false);
    }
  }

  return <section id="continuity-storage-workspace" tabIndex={-1} className="sw-panel" aria-labelledby="sw-title">
      <div className="sw-heading">
        <div><p className="cw-eyebrow">PROTECTED STORAGE · SYNTHETIC CANDIDATE</p><h2 id="sw-title">Backups and recovery</h2></div>
        <span className="sw-status">ACTIVATION DISABLED</span>
      </div>
      <p className="sw-intro">Review BHG’s local snapshot inventory and inspect a restore candidate in quarantine. This workspace accepts synthetic test data only.</p>
      <div className="sw-boundary" role="note">
        <strong>Current boundary</strong>
        <p>Local snapshots remain in BHG’s protected vault. Restore preview is read-only; activation stays unavailable while independent freshness and owner-approval authorities remain unqualified.</p>
      </div>
      <div className="sw-retention">
        <span>LOCAL RETENTION POLICY</span>
        <strong>7 daily · 4 weekly · 3 monthly verified snapshots</strong>
        <small>Automatic pruning is allowed only after the complete inventory and each snapshot receipt verify. Device cap: 64 snapshots, 128 MiB per snapshot, 512 MiB total.</small>
        {backups && (backups.inventory_complete
          ? <small aria-label="Current local retention status">
            Current inventory: {backups.retention.entry_count} of {backups.retention.max_entries} snapshots · {formatSize(backups.retention.payload_bytes)} used · {formatSize(backups.retention.remaining_bytes)} remaining.
            {" "}New snapshot: {backups.retention.can_create ? "available" : "blocked by the current retention limit"}.
          </small>
          : <small aria-label="Incomplete local retention status">
            Incomplete inventory: {backups.retention.entry_count} known backup entries, including pending stages · {formatSize(backups.retention.payload_bytes)} known published payload bytes. Exact remaining capacity is unavailable until the inventory is complete.
          </small>)}
      </div>
      <div className="sw-actions">
        <button type="button" onClick={() => void refreshInventory()} disabled={busy}>Load local snapshot inventory</button>
        <button type="button" onClick={() => void createSnapshot()} disabled={busy || !confirmSynthetic || !confirmLocal || !canCreateSnapshot(backups, pendingCreateAttempts, allowCreateAfterUnresolved)}>Create synthetic snapshot</button>
      </div>
      <div className="sw-confirmations">
        <label><input type="checkbox" checked={confirmSynthetic} onChange={(event) => setConfirmSynthetic(event.currentTarget.checked)} /> I confirm this workspace contains synthetic test data only.</label>
        <label><input type="checkbox" checked={confirmLocal} onChange={(event) => setConfirmLocal(event.currentTarget.checked)} /> I confirm the new snapshot stays in BHG’s protected local vault.</label>
        {pendingCreateAttempts.length > 0 && <p className="sw-message error" role="alert">
          {pendingCreateAttempts.some((attempt) => attempt.kind === "identified")
            ? `Earlier create attempt(s) remain unresolved. Exact snapshot ID(s): ${pendingCreateAttempts.filter((attempt) => attempt.kind === "identified").map((attempt) => attempt.kind === "identified" ? attempt.backupID : "").join(", ") || "none"}. BHG keeps each ID, snapshot digest, and receipt ID until an exact inventory match.`
            : "An earlier create response was lost. The next inventory cannot identify whether it created a snapshot."}
        </p>}
        {pendingCreateAttempts.length > 0 && backups?.inventory_complete && <label><input type="checkbox" checked={allowCreateAfterUnresolved} disabled={busy}
          onChange={(event) => setAllowCreateAfterUnresolved(event.currentTarget.checked)} /> I reviewed the complete inventory and deliberately choose one new snapshot even though the earlier attempt may already have created one.</label>}
      </div>
      {busy && <p className="sw-message" role="status">Checking the protected local storage service…</p>}
      {notice && <p className="sw-message success" role="status">{notice}</p>}
      {error && <p className="sw-message error" role="alert">{error}</p>}
      {backups === null ? <p className="sw-empty">Load the inventory to see verified snapshot metadata. No backup is opened during this read.</p> : (
        <>
          {!backups.inventory_complete && <p className="sw-message error" role="alert">Inventory incomplete{backups.inventory_issue ? ` (${backups.inventory_issue.replaceAll("_", " ")})` : ""}: {backups.unavailable_count} unavailable backup(s), {backups.pending_stages.length} pending stage(s). Creation, retention, and restore preview are blocked.</p>}
          {backups.pending_stages.map((stage) => <article className="sw-backup" key={`stage-${stage.backup_id}`}>
            <div>
              <strong>Incomplete backup stage · {stage.backup_id}</strong>
              <span>{stage.snapshot_present ? `Snapshot ${formatSize(stage.snapshot_size_bytes)}` : "No snapshot stage"} · {stage.receipt_present ? `Receipt ${formatSize(stage.receipt_size_bytes)}` : "No receipt stage"}</span>
              {stage.snapshot_present && <code>Snapshot SHA-256 {stage.snapshot_sha256}</code>}
              {stage.receipt_present && <code>Receipt SHA-256 {stage.receipt_sha256}</code>}
            </div>
            <div>
              <label><input type="checkbox" checked={confirmedStageKey === pendingStageConfirmationKey(stage)} disabled={busy || !confirmSynthetic}
                onChange={(event) => setConfirmedStageKey(event.currentTarget.checked ? pendingStageConfirmationKey(stage) : "")} /> Confirm discard of only these exact staged artifacts</label>
              <button type="button" onClick={() => void discardPendingStage(stage)} disabled={busy || !confirmSynthetic || confirmedStageKey !== pendingStageConfirmationKey(stage)}>Discard exact stage</button>
            </div>
          </article>)}
          {backups.backups.filter((backup) => backup.availability === "verified").length === 0 && backups.unavailable_count === 0 && backups.pending_stages.length === 0 ?
            <p className="sw-empty">No verified synthetic snapshots are currently listed.</p> : (
              <div className="sw-list" aria-label="Synthetic local snapshot inventory">
                {backups.backups.map((backup) => <article className="sw-backup" key={backup.id}>
                  <div>
                    <strong>{backup.availability === "verified" ? formatDate(backup.created_at ?? "") : "Snapshot unavailable"}</strong>
                    <span>{backup.availability === "verified" ? `${formatSize(backup.size_bytes ?? 0)} · ${backup.engine_version}` : (backup.availability_reason ?? "Metadata unavailable")}</span>
                    <code>Snapshot {backup.id}</code>
                  </div>
                  <button type="button" onClick={() => void previewRestore(backup.id)} disabled={busy || !confirmSynthetic || !backups.inventory_complete || backup.availability !== "verified"} aria-label={`Preview snapshot ${backup.id} in quarantine`}>Preview in quarantine</button>
                </article>)}
              </div>
            )}
        </>
      )}
      {preview && <section className="sw-preview" aria-labelledby="sw-preview-title" aria-live="polite">
        <div><p className="cw-eyebrow">ISOLATED RESTORE CANDIDATE</p><h3 id="sw-preview-title">Quarantine preview verified</h3></div>
        <dl>
          <div><dt>Database check</dt><dd>Verified read-only</dd></div>
          <div><dt>Quarantine state</dt><dd>Quarantined</dd></div>
          <div><dt>Deletion freshness</dt><dd>Not qualified</dd></div>
          <div><dt>Restore or activation</dt><dd>Unavailable · nothing restored</dd></div>
          <div><dt>Records in candidate</dt><dd>{preview.item_count}</dd></div>
          <div><dt>Schema version</dt><dd>{preview.schema_version}</dd></div>
        </dl>
        <div className="sw-blockers"><strong>Open before activation</strong><ul>{preview.blockers.map((blocker, index) => <li key={`${index}-${blocker}`}>{blocker}</li>)}</ul></div>
      </section>}
      <FullForgetReviewPanel candidates={forgetCandidates} onCompleted={onFullForgetCompleted} />
      <LegacyPortableZipPreviewPanel />
    </section>;
}

export default StorageWorkspacePanel;
