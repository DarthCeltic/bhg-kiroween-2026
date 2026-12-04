import { useRef, useState } from "react";
import {
  FamilySharingError,
  familyDeviceSyncContractVersion,
  loadFamilySharingOverview,
  readSyntheticFamilyDeviceSyncReceipt,
  type FamilyDeviceSyncOperationReceipt,
  type FamilySharingDevice,
  type FamilySharingOverview,
  type RememberedFamilyDeviceSyncOperation,
} from "./FamilySharingPanel";
import "./coordinated-family-restore-preview.css";

type FamilyRestoreGrantState = "active" | "revoked" | "surrendered" | "expired";
type FamilyRestoreDeviceState = "active" | "revoked";
type FamilyRestoreCheckpointStatus = "current" | "stale" | "missing" | "not_qualified";
type FamilyRestoreAssessmentCheckpointStatus = FamilyRestoreCheckpointStatus | "malformed";

/** View-only input projection for this isolated synthetic consumer, not a persisted or HTTP schema. */
export type FamilyRestoreItemView = {
  id: string;
  version: number;
  content_sha256: string;
};

export type FamilyRestoreSnapshotView = {
  revision: number;
  compartments: Array<{ id: string; items: FamilyRestoreItemView[] }>;
  grants: Array<{ id: string; compartment_id: string; state: FamilyRestoreGrantState }>;
  devices: Array<{ id: string; compartment_id: string; state: FamilyRestoreDeviceState }>;
};

/** Current checkpoint data is injected by a deterministic adapter; production freshness is unqualified. */
export type FamilyRestoreCheckpointView = FamilyRestoreSnapshotView & {
  deletion_checkpoint_status: FamilyRestoreCheckpointStatus;
  deleted_item_ids: string[];
  compartment_deletion_checkpoints: Array<{
    compartment_id: string;
    status: FamilyRestoreCheckpointStatus;
    deleted_item_ids: string[];
  }>;
};

export type CoordinatedFamilyRestoreAdapter = {
  readCandidate: () => Promise<FamilyRestoreSnapshotView>;
  readCurrentCheckpoint: () => Promise<FamilyRestoreCheckpointView>;
};

export type CoordinatedFamilyRestoreAssessment = {
  state: "matches_current" | "blocked";
  candidate_revision: number;
  current_revision: number;
  compartment_count: number;
  candidate_item_count: number;
  deletion_checkpoint_status: FamilyRestoreAssessmentCheckpointStatus;
  compartment_checkpoints: Array<{
    compartment_id: string;
    status: FamilyRestoreAssessmentCheckpointStatus;
    deleted_item_count: number;
  }>;
  activation_allowed: false;
  blockers: string[];
};

function uniqueStrings(values: unknown): values is string[] {
  return Array.isArray(values) && values.every((value) => typeof value === "string" && value.trim() !== "") &&
    new Set(values).size === values.length;
}

function isValidSnapshot(value: unknown): value is FamilyRestoreSnapshotView {
  if (typeof value !== "object" || value === null) return false;
  const snapshot = value as FamilyRestoreSnapshotView;
  if (!Number.isSafeInteger(snapshot.revision) || snapshot.revision < 0 || !Array.isArray(snapshot.compartments) ||
    !Array.isArray(snapshot.grants) || !Array.isArray(snapshot.devices) || snapshot.compartments.length === 0) return false;
  if (snapshot.compartments.some((compartment) => !compartment || typeof compartment.id !== "string" ||
    !Array.isArray(compartment.items))) return false;
  const compartmentIDs = snapshot.compartments.map((compartment) => compartment.id);
  if (!uniqueStrings(compartmentIDs)) return false;
  const allItemIDs = new Set<string>();
  for (const compartment of snapshot.compartments) {
    for (const item of compartment.items) {
      if (!item || typeof item.id !== "string" || item.id.trim() === "" || !Number.isSafeInteger(item.version) ||
        item.version < 1 || typeof item.content_sha256 !== "string" || !/^[0-9a-f]{64}$/.test(item.content_sha256) ||
        allItemIDs.has(item.id)) return false;
      allItemIDs.add(item.id);
    }
  }
  const knownCompartments = new Set(compartmentIDs);
  if (snapshot.grants.some((grant) => !grant || typeof grant.id !== "string" || typeof grant.compartment_id !== "string") ||
    snapshot.devices.some((device) => !device || typeof device.id !== "string" || typeof device.compartment_id !== "string")) return false;
  const grantIDs = snapshot.grants.map((grant) => grant.id);
  if (!uniqueStrings(grantIDs) || snapshot.grants.some((grant) => !knownCompartments.has(grant.compartment_id) ||
    !["active", "revoked", "surrendered", "expired"].includes(grant.state))) return false;
  const deviceIDs = snapshot.devices.map((device) => device.id);
  if (!uniqueStrings(deviceIDs) || snapshot.devices.some((device) => !knownCompartments.has(device.compartment_id) ||
    !["active", "revoked"].includes(device.state))) return false;
  return true;
}

function hasValidDeletionCheckpoint(value: unknown): boolean {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return false;
  const checkpoint = value as Record<string, unknown>;
  if (!Array.isArray(checkpoint.compartments) || !uniqueStrings(checkpoint.deleted_item_ids) ||
    !["current", "stale", "missing", "not_qualified"].includes(String(checkpoint.deletion_checkpoint_status)) ||
    !Array.isArray(checkpoint.compartment_deletion_checkpoints)) return false;
  const compartmentIDs = checkpoint.compartments.map((compartment) => typeof compartment === "object" && compartment !== null &&
    typeof (compartment as Record<string, unknown>).id === "string"
      ? String((compartment as Record<string, unknown>).id)
      : "");
  if (!uniqueStrings(compartmentIDs)) return false;
  const rows = checkpoint.compartment_deletion_checkpoints;
  if (rows.some((row) => !row || typeof row.compartment_id !== "string" || row.compartment_id.trim() === "" ||
    !["current", "stale", "missing", "not_qualified"].includes(row.status) || !uniqueStrings(row.deleted_item_ids))) return false;
  const rowCompartmentIDs = rows.map((row) => row.compartment_id);
  if (!uniqueStrings(rowCompartmentIDs) || !sameStrings(rowCompartmentIDs, compartmentIDs)) return false;
  const scopedDeletedItemIDs = rows.flatMap((row) => row.deleted_item_ids);
  return uniqueStrings(scopedDeletedItemIDs) && sameStrings(scopedDeletedItemIDs, checkpoint.deleted_item_ids);
}

function isValidCheckpoint(value: unknown): value is FamilyRestoreCheckpointView {
  return isValidSnapshot(value) && hasValidDeletionCheckpoint(value);
}

function addMissingAuthoritySnapshotBlockers(value: unknown, blockers: string[]): void {
  if (typeof value !== "object" || value === null) return;
  const snapshot = value as Record<string, unknown>;
  if (!Array.isArray(snapshot.grants)) blockers.push("The current grant authority snapshot is missing or malformed.");
  if (!Array.isArray(snapshot.devices)) blockers.push("The current device authority snapshot is missing or malformed.");
  if (!Array.isArray(snapshot.compartment_deletion_checkpoints)) {
    blockers.push("The per-compartment deletion checkpoint inventory is missing or malformed.");
    return;
  }
  const rows = snapshot.compartment_deletion_checkpoints;
  const expectedCompartmentIDs = Array.isArray(snapshot.compartments)
    ? snapshot.compartments.map((compartment) => typeof compartment === "object" && compartment !== null && typeof (compartment as Record<string, unknown>).id === "string"
      ? String((compartment as Record<string, unknown>).id)
      : "")
    : [];
  const rowCompartmentIDs = rows.map((row) => typeof row === "object" && row !== null && typeof (row as Record<string, unknown>).compartment_id === "string"
    ? String((row as Record<string, unknown>).compartment_id)
    : "");
  if (!uniqueStrings(rowCompartmentIDs) || !sameStrings(rowCompartmentIDs, expectedCompartmentIDs)) {
    blockers.push("The per-compartment deletion checkpoint inventory is incomplete, duplicated, or includes an unexpected compartment.");
  }
  if (rows.some((row) => typeof row !== "object" || row === null ||
    !["current", "stale", "missing", "not_qualified"].includes(String((row as Record<string, unknown>).status)) ||
    !uniqueStrings((row as Record<string, unknown>).deleted_item_ids))) {
    blockers.push("One or more per-compartment deletion checkpoint rows are malformed.");
  }
  const scopedDeletedItemIDs = rows.flatMap((row) => typeof row === "object" && row !== null && Array.isArray((row as Record<string, unknown>).deleted_item_ids)
    ? (row as Record<string, unknown>).deleted_item_ids as string[]
    : []);
  if (!uniqueStrings(snapshot.deleted_item_ids) || !uniqueStrings(scopedDeletedItemIDs) ||
    !sameStrings(scopedDeletedItemIDs, snapshot.deleted_item_ids as string[])) {
    blockers.push("Per-compartment deleted-item records do not match the aggregate deletion checkpoint list.");
  }
}

function sorted(values: string[]): string[] {
  return [...values].sort();
}

function sameStrings(left: string[], right: string[]): boolean {
  return JSON.stringify(sorted(left)) === JSON.stringify(sorted(right));
}

function projectCompartmentCheckpoints(value: unknown): CoordinatedFamilyRestoreAssessment["compartment_checkpoints"] {
  if (typeof value !== "object" || value === null) return [];
  const snapshot = value as Record<string, unknown>;
  if (!Array.isArray(snapshot.compartments)) return [];
  const checkpointRows = Array.isArray(snapshot.compartment_deletion_checkpoints)
    ? snapshot.compartment_deletion_checkpoints
    : [];
  const checkpointByCompartment = new Map<string, Record<string, unknown>>();
  const duplicateCheckpointCompartments = new Set<string>();
  const knownCompartmentIDs = new Set(snapshot.compartments.flatMap((compartment) =>
    typeof compartment === "object" && compartment !== null && typeof (compartment as Record<string, unknown>).id === "string"
      ? [String((compartment as Record<string, unknown>).id)]
      : []));
  for (const row of checkpointRows) {
    if (typeof row === "object" && row !== null && typeof (row as Record<string, unknown>).compartment_id === "string") {
      const typedRow = row as Record<string, unknown>;
      const compartmentID = String(typedRow.compartment_id);
      if (checkpointByCompartment.has(compartmentID)) duplicateCheckpointCompartments.add(compartmentID);
      checkpointByCompartment.set(compartmentID, typedRow);
    }
  }
  const scopedDeletedItemIDs = checkpointRows.flatMap((row) => typeof row === "object" && row !== null &&
    Array.isArray((row as Record<string, unknown>).deleted_item_ids)
      ? (row as Record<string, unknown>).deleted_item_ids as string[]
      : []);
  const aggregateDeletedItemIDsAreConsistent = uniqueStrings(snapshot.deleted_item_ids) && uniqueStrings(scopedDeletedItemIDs) &&
    sameStrings(snapshot.deleted_item_ids, scopedDeletedItemIDs);
  const compartmentRows = snapshot.compartments.flatMap((compartment) => {
    if (typeof compartment !== "object" || compartment === null || typeof (compartment as Record<string, unknown>).id !== "string") return [];
    const compartmentID = String((compartment as Record<string, unknown>).id);
    const checkpoint = checkpointByCompartment.get(compartmentID);
    const status: FamilyRestoreAssessmentCheckpointStatus = !aggregateDeletedItemIDsAreConsistent || duplicateCheckpointCompartments.has(compartmentID)
      ? "malformed"
      : checkpoint && ["current", "stale", "missing", "not_qualified"].includes(String(checkpoint.status)) && uniqueStrings(checkpoint.deleted_item_ids)
      ? checkpoint.status as FamilyRestoreCheckpointStatus
      : checkpoint ? "malformed" : "missing";
    const deletedItemCount = checkpoint && Array.isArray(checkpoint.deleted_item_ids)
      ? checkpoint.deleted_item_ids.length
      : 0;
    return [{ compartment_id: compartmentID, status, deleted_item_count: deletedItemCount }];
  });
  const unexpectedRows = checkpointRows.flatMap((row) => {
    if (typeof row !== "object" || row === null) return [{ compartment_id: "Unknown checkpoint compartment", status: "malformed" as const, deleted_item_count: 0 }];
    const typedRow = row as Record<string, unknown>;
    if (typeof typedRow.compartment_id !== "string" || typedRow.compartment_id.trim() === "") {
      return [{ compartment_id: "Unknown checkpoint compartment", status: "malformed" as const, deleted_item_count: 0 }];
    }
    const compartmentID = String(typedRow.compartment_id);
    if (knownCompartmentIDs.has(compartmentID)) return [];
    const deletedItemCount = Array.isArray(typedRow.deleted_item_ids) ? typedRow.deleted_item_ids.length : 0;
    return [{ compartment_id: compartmentID, status: "malformed" as const, deleted_item_count: deletedItemCount }];
  });
  return [...compartmentRows, ...unexpectedRows];
}

function projectGlobalCheckpointStatus(value: unknown): FamilyRestoreAssessmentCheckpointStatus {
  if (value === null || value === undefined) return "missing";
  if (typeof value !== "object" || Array.isArray(value)) return "malformed";
  if (!("deletion_checkpoint_status" in value)) return "missing";
  const status = (value as Record<string, unknown>).deletion_checkpoint_status;
  return ["current", "stale", "missing", "not_qualified"].includes(String(status))
    ? status as FamilyRestoreCheckpointStatus
    : "malformed";
}

function compareAuthorityStates<T extends { id: string; compartment_id: string; state: string }>(
  label: string,
  candidateRecords: T[],
  currentRecords: T[],
  blockers: string[],
): void {
  const candidateByID = new Map(candidateRecords.map((record) => [record.id, record]));
  const currentByID = new Map(currentRecords.map((record) => [record.id, record]));
  for (const current of currentRecords) {
    const candidate = candidateByID.get(current.id);
    if (!candidate) {
      blockers.push(`The candidate omits current ${label} ${current.id}.`);
      continue;
    }
    if (candidate.state !== current.state) {
      const staleActive = candidate.state === "active" && current.state !== "active";
      blockers.push(staleActive
        ? `The candidate reintroduces ${label} ${current.id} after current state marked it ${current.state}.`
        : `The candidate ${label} ${current.id} state differs from current state.`);
    }
    if (candidate.compartment_id !== current.compartment_id) {
      blockers.push(`The candidate ${label} ${current.id} changes compartment scope from ${current.compartment_id} to ${candidate.compartment_id}.`);
    }
  }
  for (const candidate of candidateRecords) {
    if (!currentByID.has(candidate.id)) blockers.push(`The candidate contains unknown ${label} ${candidate.id}.`);
  }
}

export function assessCoordinatedFamilyRestore(
  candidate: FamilyRestoreSnapshotView,
  current: FamilyRestoreCheckpointView,
): CoordinatedFamilyRestoreAssessment {
  const blockers: string[] = [];
  const candidateValid = isValidSnapshot(candidate);
  const currentValid = isValidCheckpoint(current);
  if (!candidateValid) blockers.push("The candidate compartment manifest is malformed or incomplete.");
  if (!currentValid) {
    blockers.push("The current checkpoint is malformed or incomplete.");
    addMissingAuthoritySnapshotBlockers(current, blockers);
  }

  if (candidateValid && currentValid) {
    if (candidate.revision !== current.revision) blockers.push("Candidate and current revisions differ; keep the restore quarantined.");
    const candidateCompartmentIDs = candidate.compartments.map((compartment) => compartment.id);
    const currentCompartmentIDs = current.compartments.map((compartment) => compartment.id);
    if (!sameStrings(candidateCompartmentIDs, currentCompartmentIDs)) {
      blockers.push("The candidate compartment set is partial or differs from current state.");
    }
    const currentByCompartment = new Map(current.compartments.map((compartment) => [compartment.id, compartment]));
    for (const candidateCompartment of candidate.compartments) {
      const currentCompartment = currentByCompartment.get(candidateCompartment.id);
      if (!currentCompartment) continue;
      const candidateItems = candidateCompartment.items.map((item) => item.id);
      const currentItems = currentCompartment.items.map((item) => item.id);
      if (!sameStrings(candidateItems, currentItems)) {
        blockers.push(`Compartment ${candidateCompartment.id} item membership differs from current state.`);
        continue;
      }
      const currentByItemID = new Map(currentCompartment.items.map((item) => [item.id, item]));
      for (const candidateItem of candidateCompartment.items) {
        const currentItem = currentByItemID.get(candidateItem.id);
        if (!currentItem) continue;
        if (candidateItem.version !== currentItem.version) {
          blockers.push(`Candidate item ${candidateItem.id} version differs from the current checkpoint.`);
        }
        if (candidateItem.content_sha256 !== currentItem.content_sha256) {
          blockers.push(`Candidate item ${candidateItem.id} content digest differs from the current checkpoint.`);
        }
      }
    }
    compareAuthorityStates("grant", candidate.grants, current.grants, blockers);
    compareAuthorityStates("device", candidate.devices, current.devices, blockers);

    const candidateItemCompartment = new Map(candidate.compartments.flatMap((compartment) =>
      compartment.items.map((item) => [item.id, compartment.id] as const)));
    const deletedItemCompartment = new Map(current.compartment_deletion_checkpoints.flatMap((checkpoint) =>
      checkpoint.deleted_item_ids.map((itemID) => [itemID, checkpoint.compartment_id] as const)));
    for (const deletedItemID of current.deleted_item_ids) {
      const candidateCompartmentID = candidateItemCompartment.get(deletedItemID);
      if (candidateCompartmentID) {
        const checkpointCompartmentID = deletedItemCompartment.get(deletedItemID);
        blockers.push(checkpointCompartmentID
          ? `The candidate compartment ${candidateCompartmentID} contains deleted item ${deletedItemID} listed under current checkpoint for compartment ${checkpointCompartmentID}.`
          : `The candidate contains item ${deletedItemID} listed by the current deletion checkpoint.`);
      }
    }
  }

  const reportedCheckpointStatus = projectGlobalCheckpointStatus(current);
  const checkpointStatus = !hasValidDeletionCheckpoint(current) && reportedCheckpointStatus !== "missing"
    ? "malformed"
    : reportedCheckpointStatus;
  if (checkpointStatus !== "current") {
    blockers.push(`Current deletion checkpoint is ${checkpointStatus}; freshness is not established.`);
  }
  const compartmentCheckpoints = projectCompartmentCheckpoints(current);
  for (const checkpoint of compartmentCheckpoints) {
    if (checkpoint.status !== "current") {
      blockers.push(`Deletion checkpoint for compartment ${checkpoint.compartment_id} is ${checkpoint.status}; freshness is not established.`);
    }
  }

  const candidateProjection = candidate && typeof candidate === "object" ? candidate as FamilyRestoreSnapshotView : undefined;
  const candidateItems = Array.isArray(candidateProjection?.compartments)
    ? candidateProjection.compartments.reduce((count, compartment) => count + (compartment && Array.isArray(compartment.items) ? compartment.items.length : 0), 0)
    : 0;
  const compartmentCount = Array.isArray(candidateProjection?.compartments) ? candidateProjection.compartments.length : 0;
  return {
    state: blockers.length === 0 ? "matches_current" : "blocked",
    candidate_revision: typeof candidateProjection?.revision === "number" && Number.isSafeInteger(candidateProjection.revision)
      ? candidateProjection.revision
      : 0,
    current_revision: Number.isSafeInteger(current?.revision) ? current.revision : 0,
    compartment_count: compartmentCount,
    candidate_item_count: candidateItems,
    deletion_checkpoint_status: checkpointStatus,
    compartment_checkpoints: compartmentCheckpoints,
    activation_allowed: false,
    blockers,
  };
}

export async function previewCoordinatedFamilyRestore(
  adapter: CoordinatedFamilyRestoreAdapter,
): Promise<CoordinatedFamilyRestoreAssessment> {
  const candidate = await adapter.readCandidate();
  const current = await adapter.readCurrentCheckpoint();
  return assessCoordinatedFamilyRestore(candidate, current);
}

export function CoordinatedFamilyRestoreAssessmentView({ assessment }: { assessment: CoordinatedFamilyRestoreAssessment }) {
  return <div className="coordinated-family-restore__assessment" aria-label="Coordinated restore assessment">
    <p className={`coordinated-family-restore__result is-${assessment.state}`} role="status">
      {assessment.state === "blocked" ? "Blocked · remains quarantined" : "Matches synthetic checkpoint · remains quarantined"}
    </p>
    <dl>
      <div><dt>Candidate revision</dt><dd>{assessment.candidate_revision}</dd></div>
      <div><dt>Current revision</dt><dd>{assessment.current_revision}</dd></div>
      <div><dt>Current deletion checkpoint</dt><dd>{assessment.deletion_checkpoint_status}</dd></div>
      <div><dt>Compartments</dt><dd>{assessment.compartment_count}</dd></div>
      <div><dt>Candidate items</dt><dd>{assessment.candidate_item_count}</dd></div>
      <div><dt>Activation</dt><dd>Disabled</dd></div>
    </dl>
    <section className="coordinated-family-restore__compartment-checkpoints" aria-label="Per-compartment deletion checkpoints">
      <h3>Per-compartment deletion checkpoints</h3>
      {assessment.compartment_checkpoints.length === 0
        ? <p>No per-compartment checkpoint detail is available; the restore remains quarantined.</p>
        : <ul>{assessment.compartment_checkpoints.map((checkpoint, index) => <li key={`${checkpoint.compartment_id}-${index}`}>
          <code>{checkpoint.compartment_id}</code> · checkpoint {checkpoint.status} · {checkpoint.deleted_item_count} deleted-item {checkpoint.deleted_item_count === 1 ? "record" : "records"}
        </li>)}</ul>}
      <p>These are injected synthetic checkpoint labels; they do not establish a qualified witness authority.</p>
    </section>
    {assessment.blockers.length > 0 && <div className="coordinated-family-restore__blockers" role="alert">
      <h3>Recovery blockers</h3>
      <ul>{assessment.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul>
    </div>}
    <p className="coordinated-family-restore__disclosure">A matching synthetic view does not qualify archive authenticity, deletion freshness, native recovery, or activation.</p>
  </div>;
}

export function CoordinatedFamilyRestorePreview({ adapter }: { adapter: CoordinatedFamilyRestoreAdapter }) {
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const busyRef = useRef(false);
  const [error, setError] = useState("");
  const [assessment, setAssessment] = useState<CoordinatedFamilyRestoreAssessment | null>(null);
  const [staged, setStaged] = useState<{
    candidate: FamilyRestoreSnapshotView;
    candidateJSON: string;
    rollback: FamilyRestoreCheckpointView;
    rollbackJSON: string;
  } | null>(null);
  const [disposition, setDisposition] = useState("");

  async function preview() {
    if (busyRef.current || !confirmed) return;
    busyRef.current = true;
    setBusy(true);
    setError("");
    setAssessment(null);
    setStaged(null);
    setDisposition("");
    try {
      // These copies are metadata-only and live only in this mounted page.
      const candidate = structuredClone(await adapter.readCandidate());
      const rollback = structuredClone(await adapter.readCurrentCheckpoint());
      const compared = assessCoordinatedFamilyRestore(candidate, rollback);
      setAssessment(compared);
      if (!isValidSnapshot(candidate) || !isValidCheckpoint(rollback)) {
        setError("A malformed candidate or checkpoint cannot establish an in-memory rollback point. No restore was activated.");
        return;
      }
      setStaged({ candidate, candidateJSON: JSON.stringify(candidate), rollback, rollbackJSON: JSON.stringify(rollback) });
      setConfirmed(false);
    } catch {
      setError("The synthetic candidate or current checkpoint could not be read. No restore was activated.");
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }

  async function discardStaged(reason: "rejected" | "cancelled" | "integrity_failure") {
    if (busyRef.current || !staged) return;
    busyRef.current = true;
    setBusy(true);
    setError("");
    setDisposition("");
    try {
      // A fresh read is required before saying the original checkpoint survived.
      const current = structuredClone(await adapter.readCurrentCheckpoint());
      const unchanged = isValidCheckpoint(current) && JSON.stringify(current) === staged.rollbackJSON;
      setStaged(null);
      setAssessment(null);
      setConfirmed(false);
      if (!unchanged) {
        setError("The current checkpoint changed or is malformed. The local candidate was discarded; current data is unverified and no restore was activated.");
        return;
      }
      const action = reason === "integrity_failure"
        ? "Simulated candidate integrity failure rejected"
        : reason === "rejected" ? "Rejected" : "Cancelled";
      setDisposition(`${action} the quarantined synthetic candidate. The current checkpoint still matches rollback point revision ${staged.rollback.revision}; no restore ran.`);
    } catch {
      setStaged(null);
      setAssessment(null);
      setConfirmed(false);
      setError("The current checkpoint could not be re-read. The local candidate was discarded; current data is unverified and no restore was activated.");
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }

  function simulateIntegrityFailure() {
    if (!staged || busyRef.current) return;
    const corrupted = structuredClone(staged.candidate);
    const firstItem = corrupted.compartments.find((compartment) => compartment.items.length > 0)?.items[0];
    if (!firstItem) {
      setError("No candidate item digest is available for the local integrity-failure simulation. The preview remains quarantined.");
      return;
    }
    firstItem.content_sha256 = firstItem.content_sha256 === "0".repeat(64) ? "1".repeat(64) : "0".repeat(64);
    if (JSON.stringify(corrupted) === staged.candidateJSON) {
      setError("The local integrity-failure simulation did not change the staged candidate. The preview remains quarantined.");
      return;
    }
    void discardStaged("integrity_failure");
  }

  return <section className="coordinated-family-restore" aria-labelledby="coordinated-family-restore-title">
    <header>
      <p className="coordinated-family-restore__eyebrow">F24 · SYNTHETIC COORDINATED RESTORE</p>
      <h2 id="coordinated-family-restore-title">Compare a family restore candidate</h2>
    </header>
    <p className="coordinated-family-restore__disclosure">This isolated consumer reads synthetic compartment, grant, device, and deletion-checkpoint metadata through an injected adapter. It stages only a page-memory preview; it does not restore or activate records.</p>
    <label className="coordinated-family-restore__confirm">
      <input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => setConfirmed(event.target.checked)} />
      I select the configured candidate and confirm this preview uses synthetic state only.
    </label>
    <button type="button" disabled={busy || !confirmed} onClick={() => void preview()}>
      {busy ? "Comparing synthetic state…" : "Compare candidate with current checkpoint"}
    </button>
    {error && <p role="alert" className="coordinated-family-restore__error">{error}</p>}
    {disposition && <p role="status">{disposition}</p>}
    {staged && <section aria-label="Quarantined restore rehearsal">
      <h3>Quarantined in-memory candidate</h3>
      <p>Rollback point: current synthetic checkpoint revision {staged.rollback.revision}, with {staged.rollback.compartments.length} compartments. This is a captured metadata comparison; unchanged current state is checked again on rejection or cancellation.</p>
      <p>Candidate revision {staged.candidate.revision} is held only in this page. Conflicts below keep activation disabled; even a match is not F13 authority or backup qualification.</p>
      <button type="button" disabled={busy} onClick={() => void discardStaged("rejected")}>Reject candidate and verify current checkpoint</button>
      <button type="button" disabled={busy} onClick={() => void discardStaged("cancelled")}>Cancel rehearsal and verify current checkpoint</button>
      <button type="button" disabled={busy} onClick={simulateIntegrityFailure}>Simulate candidate integrity failure</button>
      <p>This changes a copied synthetic digest in page memory only. It is not archive-integrity qualification.</p>
    </section>}
    {assessment && <CoordinatedFamilyRestoreAssessmentView assessment={assessment} />}
  </section>;
}

export function createSyntheticCoordinatedFamilyRestoreAdapter(): CoordinatedFamilyRestoreAdapter {
  return {
    async readCandidate() {
      return {
        revision: 8,
        compartments: [
          { id: "fcomp-a-synthetic", items: [{ id: "fitem-a-01", version: 3, content_sha256: "a".repeat(64) }] },
          { id: "fcomp-b-synthetic", items: [{ id: "fitem-b-01", version: 2, content_sha256: "b".repeat(64) }] },
        ],
        grants: [
          { id: "fgrant-a-synthetic", compartment_id: "fcomp-a-synthetic", state: "active" },
          { id: "fgrant-b-synthetic", compartment_id: "fcomp-b-synthetic", state: "active" },
        ],
        devices: [
          { id: "fdevice-a-synthetic", compartment_id: "fcomp-a-synthetic", state: "active" },
          { id: "fdevice-b-synthetic", compartment_id: "fcomp-b-synthetic", state: "active" },
        ],
      };
    },
    async readCurrentCheckpoint() {
      return {
        revision: 8,
        compartments: [
          { id: "fcomp-a-synthetic", items: [{ id: "fitem-a-01", version: 3, content_sha256: "a".repeat(64) }] },
          { id: "fcomp-b-synthetic", items: [{ id: "fitem-b-01", version: 2, content_sha256: "b".repeat(64) }] },
        ],
        grants: [
          { id: "fgrant-a-synthetic", compartment_id: "fcomp-a-synthetic", state: "active" },
          { id: "fgrant-b-synthetic", compartment_id: "fcomp-b-synthetic", state: "active" },
        ],
        devices: [
          { id: "fdevice-a-synthetic", compartment_id: "fcomp-a-synthetic", state: "active" },
          { id: "fdevice-b-synthetic", compartment_id: "fcomp-b-synthetic", state: "active" },
        ],
        deletion_checkpoint_status: "current",
        deleted_item_ids: [],
        compartment_deletion_checkpoints: [
          { compartment_id: "fcomp-a-synthetic", status: "current", deleted_item_ids: [] },
          { compartment_id: "fcomp-b-synthetic", status: "current", deleted_item_ids: [] },
        ],
      };
    },
  };
}

export function SyntheticCoordinatedFamilyRestorePreview() {
  return <CoordinatedFamilyRestorePreview adapter={createSyntheticCoordinatedFamilyRestoreAdapter()} />;
}

type SyncRecoveryFetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export type FamilyDeviceSyncReloadRecoveryAdapter = {
  readCurrentOverview: () => Promise<FamilySharingOverview>;
  readReceipt: (device: FamilySharingDevice, operation: RememberedFamilyDeviceSyncOperation) => Promise<FamilyDeviceSyncOperationReceipt>;
};

export type FamilyDeviceSyncReloadRecoveryAssessment = {
  state: "receipt_found" | "needs_review" | "blocked";
  receipt_status: "found" | "not_found" | "not_checked";
  operation_id: string;
  service_revision: number | null;
  sync_cursor: number | null;
  current_adult_id: string;
  owner_compartment_id: string;
  device_id: string | null;
  device_state: "active" | "revoked" | "unavailable";
  device_compartment_id: string | null;
  device_cursor: number | null;
  item_id: string;
  item_compartment_id: string | null;
  item_version: number | null;
  item_content_sha256: string | null;
  current_scope_matches: boolean;
  replay_scope_matches: boolean;
  request_dispatched: false;
  receipt: FamilyDeviceSyncOperationReceipt | null;
  blockers: string[];
};

/** Uses only the existing read-only F24 overview and operation receipt routes. */
export function createFamilyDeviceSyncReloadRecoveryAdapter(fetcher: SyncRecoveryFetch = fetch): FamilyDeviceSyncReloadRecoveryAdapter {
  return {
    readCurrentOverview: () => loadFamilySharingOverview(fetcher),
    readReceipt: (device, operation) => readSyntheticFamilyDeviceSyncReceipt(
      device, operation.operationID, operation.itemID, operation.baseVersion, fetcher,
    ),
  };
}

function isRememberedSyncOperation(value: unknown): value is RememberedFamilyDeviceSyncOperation {
  if (!value || typeof value !== "object") return false;
  const operation = value as RememberedFamilyDeviceSyncOperation;
  return typeof operation.adultID === "string" && operation.adultID.startsWith("adult-synth-") &&
    /^fdevice_[0-9a-f]{32}$/.test(operation.deviceID) &&
    (operation.compartmentID === "" || /^fcomp_[0-9a-f]{32}$/.test(operation.compartmentID)) &&
    /^fsyncop_[0-9a-f]{32}$/.test(operation.operationID) && /^fitem_[0-9a-f]{32}$/.test(operation.itemID) &&
    Number.isSafeInteger(operation.baseVersion) && operation.baseVersion > 0 && typeof operation.draftAvailable === "boolean";
}

function hasExactFamilyDeviceSyncPayload(operation: RememberedFamilyDeviceSyncOperation): boolean {
  return operation.draftAvailable && typeof operation.title === "string" && operation.title.trim().length > 0 &&
    operation.title.length <= 120 && typeof operation.body === "string" && operation.body.trim().length > 0 &&
    operation.body.length <= 8000;
}

/** A local equality binding for the exact session-retained operation, not a credential or action digest. */
export function familyDeviceSyncReloadOperationBinding(value: unknown): string | null {
  if (!isRememberedSyncOperation(value)) return null;
  const operation = value;
  return JSON.stringify([
    operation.adultID,
    operation.deviceID,
    operation.compartmentID,
    operation.operationID,
    operation.itemID,
    operation.baseVersion,
    typeof operation.title === "string" ? operation.title : null,
    typeof operation.body === "string" ? operation.body : null,
    operation.draftAvailable,
  ]);
}

async function familyDeviceSyncResultDigest(operation: RememberedFamilyDeviceSyncOperation): Promise<string | null> {
  if (!hasExactFamilyDeviceSyncPayload(operation) || !globalThis.crypto?.subtle || typeof TextEncoder === "undefined") return null;
  const bytes = new TextEncoder().encode(`${operation.title}\0${operation.body}`);
  const digest = new Uint8Array(await globalThis.crypto.subtle.digest("SHA-256", bytes));
  return Array.from(digest, (value) => value.toString(16).padStart(2, "0")).join("");
}

function exactSyncReceiptMatchesOperation(
  receipt: FamilyDeviceSyncOperationReceipt,
  operation: RememberedFamilyDeviceSyncOperation,
): boolean {
  return receipt.contract_version === familyDeviceSyncContractVersion && receipt.operation_id === operation.operationID &&
    receipt.device_id === operation.deviceID && receipt.item_id === operation.itemID &&
    receipt.base_version === operation.baseVersion && receipt.item_version === operation.baseVersion + 1 &&
    Number.isSafeInteger(receipt.cursor) && receipt.cursor > 0 && /^[0-9a-f]{64}$/.test(receipt.content_sha256) &&
    Number.isFinite(Date.parse(receipt.committed_at));
}

type FamilyDeviceSyncRecoveryCheckpoint = {
  adultID: string;
  compartmentID: string;
  serviceRevision: number;
  syncCursor: number;
  deviceID: string;
  deviceAdultID: string;
  deviceState: "active" | "revoked";
  deviceCompartmentID: string;
  deviceCursor: number;
  itemID: string;
  itemCompartmentID: string;
  itemVersion: number;
  itemContentSHA256: string;
};

function familyDeviceSyncRecoveryCheckpoint(
  operation: RememberedFamilyDeviceSyncOperation,
  overviewValue: unknown,
): FamilyDeviceSyncRecoveryCheckpoint | null {
  if (!overviewValue || typeof overviewValue !== "object" || !isRememberedSyncOperation(operation) || !operation.compartmentID) return null;
  const overview = overviewValue as Partial<FamilySharingOverview>;
  const device = Array.isArray(overview.devices)
    ? overview.devices.find((candidate) => candidate?.id === operation.deviceID && candidate?.adult_id === operation.adultID)
    : undefined;
  const item = Array.isArray(overview.items) ? overview.items.find((candidate) => candidate?.id === operation.itemID) : undefined;
  if (overview.adult_id !== operation.adultID || overview.compartment_id !== operation.compartmentID ||
    !Number.isSafeInteger(overview.revision) || overview.revision! < 0 ||
    !Number.isSafeInteger(overview.sync_cursor) || overview.sync_cursor! < 0 ||
    !device || (device.state !== "active" && device.state !== "revoked") || device.compartment_id !== operation.compartmentID ||
    !Number.isSafeInteger(device.cursor) || device.cursor < 0 ||
    !item || item.compartment_id !== operation.compartmentID || !Number.isSafeInteger(item.version) || item.version < 1 ||
    !/^[0-9a-f]{64}$/.test(item.content_sha256)) return null;

  return {
    adultID: overview.adult_id,
    compartmentID: overview.compartment_id,
    serviceRevision: overview.revision!,
    syncCursor: overview.sync_cursor!,
    deviceID: device.id,
    deviceAdultID: device.adult_id,
    deviceState: device.state,
    deviceCompartmentID: device.compartment_id,
    deviceCursor: device.cursor,
    itemID: item.id,
    itemCompartmentID: item.compartment_id,
    itemVersion: item.version,
    itemContentSHA256: item.content_sha256,
  };
}

function sameFamilyDeviceSyncRecoveryCheckpoint(
  left: FamilyDeviceSyncRecoveryCheckpoint,
  right: FamilyDeviceSyncRecoveryCheckpoint,
): boolean {
  return left.adultID === right.adultID && left.compartmentID === right.compartmentID &&
    left.serviceRevision === right.serviceRevision && left.syncCursor === right.syncCursor &&
    left.deviceID === right.deviceID && left.deviceAdultID === right.deviceAdultID && left.deviceState === right.deviceState &&
    left.deviceCompartmentID === right.deviceCompartmentID && left.deviceCursor === right.deviceCursor &&
    left.itemID === right.itemID && left.itemCompartmentID === right.itemCompartmentID &&
    left.itemVersion === right.itemVersion && left.itemContentSHA256 === right.itemContentSHA256;
}

function blockedFamilyDeviceSyncReloadAssessment(
  operation: RememberedFamilyDeviceSyncOperation,
  overview: unknown,
  receiptStatus: FamilyDeviceSyncReloadRecoveryAssessment["receipt_status"],
  blocker: string,
): FamilyDeviceSyncReloadRecoveryAssessment {
  const assessment = assessFamilyDeviceSyncReloadRecovery(operation, overview, null, receiptStatus);
  assessment.state = "blocked";
  assessment.receipt = null;
  assessment.replay_scope_matches = false;
  assessment.blockers.push(blocker);
  return assessment;
}

export function assessFamilyDeviceSyncReloadRecovery(
  operation: RememberedFamilyDeviceSyncOperation,
  overviewValue: unknown,
  receipt: FamilyDeviceSyncOperationReceipt | null,
  receiptStatus: FamilyDeviceSyncReloadRecoveryAssessment["receipt_status"],
): FamilyDeviceSyncReloadRecoveryAssessment {
  const blockers: string[] = [];
  const overview = overviewValue && typeof overviewValue === "object" ? overviewValue as FamilySharingOverview : undefined;
  const overviewItems = Array.isArray(overview?.items) ? overview.items : [];
  const overviewDevices = Array.isArray(overview?.devices) ? overview.devices : [];
  const device = overviewDevices.find((candidate) => candidate?.id === operation.deviceID && candidate?.adult_id === operation.adultID);
  const item = overviewItems.find((candidate) => candidate?.id === operation.itemID);
  const serviceRevision = Number.isSafeInteger(overview?.revision) && overview!.revision >= 0 ? overview!.revision : null;
  const syncCursor = Number.isSafeInteger(overview?.sync_cursor) && overview!.sync_cursor >= 0 ? overview!.sync_cursor : null;
  const deviceCursor = device && Number.isSafeInteger(device.cursor) && device.cursor >= 0 ? device.cursor : null;
  const itemVersion = item && Number.isSafeInteger(item.version) && item.version >= 1 ? item.version : null;
  const itemDigest = item && /^[0-9a-f]{64}$/.test(item.content_sha256) ? item.content_sha256 : null;

  if (!isRememberedSyncOperation(operation)) blockers.push("The remembered operation is malformed; no retry review is available.");
  if (!overview) blockers.push("The current service overview is missing or malformed.");
  if (serviceRevision === null) blockers.push("The current service overview revision is missing or invalid.");
  if (syncCursor === null) blockers.push("The current sync cursor is missing or invalid.");
  if (!overview || overview.adult_id !== operation.adultID) blockers.push("The current adult session does not match the remembered operation.");
  if (!device) blockers.push("The exact operation device is not present in the current adult overview.");
  if (device && deviceCursor === null) blockers.push("The current device cursor is missing or invalid.");
  if (!item) blockers.push("The exact operation item is not present in the current overview.");
  if (item && (itemVersion === null || itemDigest === null)) blockers.push("The current item version or digest is missing or invalid.");
  if (syncCursor !== null && deviceCursor !== null && deviceCursor > syncCursor) {
    blockers.push("The exact device cursor is ahead of the service cursor; this checkpoint is contradictory and retry is blocked.");
  }

  const expectedCompartment = operation.compartmentID;
  const currentScopeMatches = Boolean(overview && device && item && expectedCompartment &&
    overview.adult_id === operation.adultID && overview.compartment_id === expectedCompartment &&
    device.adult_id === operation.adultID && device.compartment_id === expectedCompartment &&
    item.compartment_id === expectedCompartment);
  if (!expectedCompartment) blockers.push("This older operation reference did not retain its original compartment, so exact replay scope cannot be re-reviewed.");
  else if (!currentScopeMatches) blockers.push("The current owner, device, or item compartment differs from the remembered operation scope.");

  const validReceipt = receipt && exactSyncReceiptMatchesOperation(receipt, operation) ? receipt : null;
  if (receipt && !validReceipt) blockers.push("The returned receipt does not match the exact remembered operation.");
  if (receiptStatus === "not_checked") blockers.push("The current owner/device scope did not permit an exact receipt lookup.");
  let receiptMatchesCheckpoint = Boolean(validReceipt);
  if (validReceipt && syncCursor !== null && validReceipt.cursor > syncCursor) {
    receiptMatchesCheckpoint = false;
    blockers.push("The committed receipt cursor is beyond the current service cursor; the recovered checkpoint is contradictory.");
  }
  if (validReceipt && itemVersion !== null && itemVersion < validReceipt.item_version) {
    receiptMatchesCheckpoint = false;
    blockers.push("The current item checkpoint is older than the committed receipt.");
  }
  if (validReceipt && itemVersion === validReceipt.item_version && itemDigest !== validReceipt.content_sha256) {
    receiptMatchesCheckpoint = false;
    blockers.push("The current item digest differs from the committed receipt at the same version.");
  }
  if (receiptStatus === "not_found" && !hasExactFamilyDeviceSyncPayload(operation)) {
    blockers.push("The exact title and wording are not retained; same-operation replay cannot be reviewed safely.");
  }

  const replayScopeMatches = Boolean(receiptStatus === "not_found" && !validReceipt && currentScopeMatches &&
    device?.state === "active" && itemVersion === operation.baseVersion && serviceRevision !== null && syncCursor !== null && deviceCursor !== null &&
    deviceCursor <= syncCursor && itemDigest && hasExactFamilyDeviceSyncPayload(operation));
  if (receiptStatus === "not_found" && device && device.state !== "active") {
    blockers.push("No committed receipt is visible and the exact device is no longer active; retry remains blocked.");
  } else if (receiptStatus === "not_found" && item && itemVersion !== operation.baseVersion) {
    blockers.push("No committed receipt is visible and the current item version differs from the remembered base.");
  }

  const state = validReceipt && receiptMatchesCheckpoint ? "receipt_found" : replayScopeMatches ? "needs_review" : "blocked";
  return {
    state,
    receipt_status: validReceipt ? "found" : receiptStatus,
    operation_id: operation.operationID,
    service_revision: serviceRevision,
    sync_cursor: syncCursor,
    current_adult_id: typeof overview?.adult_id === "string" ? overview.adult_id : "Unavailable",
    owner_compartment_id: typeof overview?.compartment_id === "string" ? overview.compartment_id : "Unavailable",
    device_id: device?.id ?? null,
    device_state: device?.state === "active" || device?.state === "revoked" ? device.state : "unavailable",
    device_compartment_id: device?.compartment_id ?? null,
    device_cursor: deviceCursor,
    item_id: operation.itemID,
    item_compartment_id: item?.compartment_id ?? null,
    item_version: itemVersion,
    item_content_sha256: itemDigest,
    current_scope_matches: currentScopeMatches,
    replay_scope_matches: replayScopeMatches,
    request_dispatched: false,
    receipt: receiptMatchesCheckpoint ? validReceipt : null,
    blockers,
  };
}

export async function inspectFamilyDeviceSyncAfterReload(
  operation: RememberedFamilyDeviceSyncOperation,
  adapter: FamilyDeviceSyncReloadRecoveryAdapter,
): Promise<FamilyDeviceSyncReloadRecoveryAssessment> {
  const overview = await adapter.readCurrentOverview();
  const currentDevices = overview && Array.isArray(overview.devices) ? overview.devices : [];
  const canReadExactReceipt = overview && overview.adult_id === operation.adultID &&
    currentDevices.some((device) => device?.id === operation.deviceID && device?.adult_id === operation.adultID);
  if (!canReadExactReceipt) return assessFamilyDeviceSyncReloadRecovery(operation, overview, null, "not_checked");
  const exactDevice = currentDevices.find((device) => device?.id === operation.deviceID && device?.adult_id === operation.adultID);
  if (!exactDevice) return assessFamilyDeviceSyncReloadRecovery(operation, overview, null, "not_checked");
  let receipt: FamilyDeviceSyncOperationReceipt | null;
  let receiptStatus: "found" | "not_found";
  try {
    receipt = await adapter.readReceipt(exactDevice, operation);
    receiptStatus = "found";
  } catch (cause) {
    if (cause instanceof FamilySharingError && cause.status === 404) {
      receipt = null;
      receiptStatus = "not_found";
    } else {
      throw cause;
    }
  }

  let currentOverview: FamilySharingOverview;
  try {
    currentOverview = await adapter.readCurrentOverview();
  } catch {
    return blockedFamilyDeviceSyncReloadAssessment(
      operation,
      overview,
      receiptStatus,
      "The service overview could not be re-read after receipt lookup; receipt and retry review are blocked.",
    );
  }

  const initialCheckpoint = familyDeviceSyncRecoveryCheckpoint(operation, overview);
  const currentCheckpoint = familyDeviceSyncRecoveryCheckpoint(operation, currentOverview);
  if (!initialCheckpoint || !currentCheckpoint) {
    return blockedFamilyDeviceSyncReloadAssessment(
      operation,
      currentOverview,
      receiptStatus,
      "Required adult, compartment, revision/cursor, device, or exact item checkpoint fields were incomplete before or after receipt lookup; receipt and retry review are blocked.",
    );
  }
  if (!sameFamilyDeviceSyncRecoveryCheckpoint(initialCheckpoint, currentCheckpoint)) {
    return blockedFamilyDeviceSyncReloadAssessment(
      operation,
      currentOverview,
      receiptStatus,
      "The adult, compartment, service/device cursor, device state, or exact item checkpoint changed during receipt lookup; receipt and retry review are blocked.",
    );
  }
  const assessment = assessFamilyDeviceSyncReloadRecovery(operation, currentOverview, receipt, receiptStatus);
  if (assessment.receipt && hasExactFamilyDeviceSyncPayload(operation)) {
    const expectedDigest = await familyDeviceSyncResultDigest(operation);
    if (!expectedDigest || expectedDigest !== assessment.receipt.content_sha256) {
      assessment.state = "blocked";
      assessment.receipt = null;
      assessment.replay_scope_matches = false;
      assessment.blockers.push(expectedDigest
        ? "The recovered receipt digest differs from the exact retained action; the receipt cannot be confirmed for this payload."
        : "The exact retained action digest could not be verified; the recovered receipt cannot be confirmed.");
    }
  }
  return assessment;
}

function sameFamilyDeviceSyncReloadAssessment(
  left: FamilyDeviceSyncReloadRecoveryAssessment,
  right: FamilyDeviceSyncReloadRecoveryAssessment,
): boolean {
  const leftReceipt = left.receipt;
  const rightReceipt = right.receipt;
  const sameReceipt = leftReceipt === null && rightReceipt === null || Boolean(leftReceipt && rightReceipt &&
    leftReceipt.contract_version === rightReceipt.contract_version && leftReceipt.operation_id === rightReceipt.operation_id &&
    leftReceipt.device_id === rightReceipt.device_id && leftReceipt.item_id === rightReceipt.item_id &&
    leftReceipt.base_version === rightReceipt.base_version && leftReceipt.item_version === rightReceipt.item_version &&
    leftReceipt.cursor === rightReceipt.cursor && leftReceipt.content_sha256 === rightReceipt.content_sha256 &&
    leftReceipt.committed_at === rightReceipt.committed_at);
  return left.state === right.state && left.receipt_status === right.receipt_status && left.operation_id === right.operation_id &&
    left.service_revision === right.service_revision && left.sync_cursor === right.sync_cursor &&
    left.current_adult_id === right.current_adult_id && left.owner_compartment_id === right.owner_compartment_id &&
    left.device_id === right.device_id && left.device_state === right.device_state &&
    left.device_compartment_id === right.device_compartment_id && left.device_cursor === right.device_cursor &&
    left.item_id === right.item_id && left.item_compartment_id === right.item_compartment_id &&
    left.item_version === right.item_version && left.item_content_sha256 === right.item_content_sha256 &&
    left.current_scope_matches === right.current_scope_matches && left.replay_scope_matches === right.replay_scope_matches &&
    left.request_dispatched === false && right.request_dispatched === false && sameReceipt &&
    left.blockers.length === right.blockers.length && left.blockers.every((blocker, index) => blocker === right.blockers[index]);
}

export type FamilyDeviceSyncReloadReviewConfirmation = {
  confirmed: boolean;
  assessment: FamilyDeviceSyncReloadRecoveryAssessment;
  reason?: string;
};

/** Re-reads the exact receipt and checkpoint at the explicit review click; it never submits a sync. */
export async function revalidateFamilyDeviceSyncReloadReview(
  operation: RememberedFamilyDeviceSyncOperation,
  reviewedOperationBinding: string | null,
  assessment: FamilyDeviceSyncReloadRecoveryAssessment,
  confirmed: boolean,
  adapter: FamilyDeviceSyncReloadRecoveryAdapter,
  onConfirmed?: (assessment: FamilyDeviceSyncReloadRecoveryAssessment) => void,
): Promise<FamilyDeviceSyncReloadReviewConfirmation> {
  const currentBinding = familyDeviceSyncReloadOperationBinding(operation);
  if (!confirmed || !canConfirmFamilyDeviceSyncReloadReview(assessment, true, false)) {
    return { confirmed: false, assessment, reason: "Explicit current-scope confirmation is required before re-review." };
  }
  if (!currentBinding || currentBinding !== reviewedOperationBinding) {
    return { confirmed: false, assessment, reason: "The remembered action changed after review; read and review the exact operation again." };
  }

  const fresh = await inspectFamilyDeviceSyncAfterReload(operation, adapter);
  if (familyDeviceSyncReloadOperationBinding(operation) !== currentBinding) {
    return { confirmed: false, assessment: fresh, reason: "The remembered action changed during re-review; no retry review was confirmed." };
  }
  if (!sameFamilyDeviceSyncReloadAssessment(assessment, fresh)) {
    return { confirmed: false, assessment: fresh, reason: "The receipt or exact service/device/item checkpoint changed after review; review the current state again." };
  }
  if (!canConfirmFamilyDeviceSyncReloadReview(fresh, true, false)) {
    return { confirmed: false, assessment: fresh, reason: "The exact current scope is no longer eligible for retry review." };
  }
  onConfirmed?.(fresh);
  return { confirmed: true, assessment: fresh };
}

function familyDeviceCursorRelation(assessment: FamilyDeviceSyncReloadRecoveryAssessment): string {
  if (assessment.device_cursor === null || assessment.sync_cursor === null) return "Cursor relationship unavailable; review is blocked.";
  if (assessment.device_cursor === assessment.sync_cursor) return "Device and service cursors match.";
  if (assessment.device_cursor < assessment.sync_cursor) {
    return `Device cursor ${assessment.device_cursor} is behind service cursor ${assessment.sync_cursor} by ${assessment.sync_cursor - assessment.device_cursor}; this divergence is shown for explicit review.`;
  }
  return `Device cursor ${assessment.device_cursor} is ahead of service cursor ${assessment.sync_cursor}; this contradictory state is blocked.`;
}

export function canConfirmFamilyDeviceSyncReloadReview(assessment: FamilyDeviceSyncReloadRecoveryAssessment, confirmed: boolean, busy: boolean): boolean {
  const reviewableResult = assessment.state === "receipt_found"
    ? assessment.receipt_status === "found" && assessment.receipt !== null
    : assessment.state === "needs_review" && assessment.receipt_status === "not_found" && assessment.receipt === null && assessment.replay_scope_matches;
  return !busy && confirmed && reviewableResult && assessment.blockers.length === 0 && assessment.current_scope_matches &&
    assessment.service_revision !== null && assessment.sync_cursor !== null && assessment.device_cursor !== null &&
    assessment.item_version !== null && assessment.item_content_sha256 !== null;
}

export function FamilyDeviceSyncReloadRecoveryAssessmentView({ assessment, operation, confirmed, disabled, onConfirm, onReviewConfirmed }: {
  assessment: FamilyDeviceSyncReloadRecoveryAssessment;
  operation?: RememberedFamilyDeviceSyncOperation;
  confirmed: boolean;
  disabled: boolean;
  onConfirm: (confirmed: boolean) => void;
  onReviewConfirmed: () => void;
}) {
  const hasReceipt = assessment.state === "receipt_found" && assessment.receipt !== null;
  const exactAction = assessment.state === "needs_review" && operation?.operationID === assessment.operation_id &&
    hasExactFamilyDeviceSyncPayload(operation);
  const canConfirm = canConfirmFamilyDeviceSyncReloadReview(assessment, confirmed, disabled);
  return <div className="coordinated-family-restore__assessment" aria-label="Reloaded device sync recovery review">
    <p className={`coordinated-family-restore__result is-${assessment.state === "blocked" ? "blocked" : "matches_current"}`} role="status">
      {hasReceipt ? "Committed operation receipt recovered · no sync was resent" : assessment.state === "needs_review"
        ? "No receipt found · review the current exact scope before any same-operation retry"
        : "Blocked · no sync was resent"}
    </p>
    <dl>
      <div><dt>Operation</dt><dd><code>{assessment.operation_id}</code></dd></div>
      <div><dt>Current service revision</dt><dd>{assessment.service_revision ?? "Unavailable"}</dd></div>
      <div><dt>Current sync cursor</dt><dd>{assessment.sync_cursor ?? "Unavailable"}</dd></div>
      <div><dt>Adult</dt><dd><code>{assessment.current_adult_id}</code></dd></div>
      <div><dt>Owner compartment</dt><dd><code>{assessment.owner_compartment_id}</code></dd></div>
      <div><dt>Device</dt><dd><code>{assessment.device_id ?? "Unavailable"}</code> · {assessment.device_state} · cursor {assessment.device_cursor ?? "Unavailable"}</dd></div>
      <div><dt>Device compartment</dt><dd><code>{assessment.device_compartment_id ?? "Unavailable"}</code></dd></div>
      <div><dt>Exact item</dt><dd><code>{assessment.item_id}</code> · current v{assessment.item_version ?? "Unavailable"}</dd></div>
      <div><dt>Current item digest</dt><dd><code>{assessment.item_content_sha256 ?? "Unavailable"}</code></dd></div>
    </dl>
    <p aria-label="Service and device cursor relationship">{familyDeviceCursorRelation(assessment)}</p>
    {exactAction && <section aria-label="Exact retained action for retry review">
      <h3>Exact synthetic action</h3>
      <dl>
        <div><dt>Title</dt><dd>{operation.title}</dd></div>
        <div><dt>Wording</dt><dd>{operation.body}</dd></div>
      </dl>
      <p>The exact wording digest is checked against a recovered receipt. This review refers only to the same operation ID, device, item, and base version.</p>
    </section>}
    {assessment.receipt && <div aria-label="Redacted recovered sync receipt">
      <strong>Already committed · no retry required</strong>
      <p>Item v{assessment.receipt.item_version} · cursor {assessment.receipt.cursor} · SHA-256 <code>{assessment.receipt.content_sha256}</code></p>
      <p>Recorded {assessment.receipt.committed_at}</p>
    </div>}
    {assessment.blockers.length > 0 && <div className="coordinated-family-restore__blockers" role="alert">
      <h3>Recovery blockers</h3>
      <ul>{assessment.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul>
    </div>}
    {assessment.state !== "blocked" && <>
      <label className="coordinated-family-restore__confirm">
        <input type="checkbox" checked={confirmed} disabled={disabled} onChange={(event) => onConfirm(event.target.checked)} />
        {hasReceipt
          ? "I reviewed the current service checkpoint, exact device, compartment, item version/digest, and committed receipt. No replay is needed."
          : "I reviewed the exact action above, current service checkpoint, active device, compartment, item base version/digest, and want a same-operation retry review only."}
      </label>
      <button type="button" disabled={!canConfirm} onClick={onReviewConfirmed}>
        {hasReceipt ? "Confirm receipt and current-scope review" : "Confirm current scope for retry review"}
      </button>
    </>}
    <p className="coordinated-family-restore__disclosure">This synthetic tab-session preview cannot dispatch or replay a sync. A separate retry control requires another explicit confirmation and rechecks the same operation ID and payload. Service revision/cursor fields do not establish rollback-resistant deletion freshness or real device identity.</p>
  </div>;
}

/**
 * Read-only reload recovery. A parent supplies the exact operation retained by
 * the tab session and may enable its separate replay UI only after the callback.
 */
export function FamilyDeviceSyncReloadRecoveryPreview({
  operation,
  adapter,
  onReviewConfirmed,
}: {
  operation: RememberedFamilyDeviceSyncOperation;
  adapter: FamilyDeviceSyncReloadRecoveryAdapter;
  onReviewConfirmed?: (assessment: FamilyDeviceSyncReloadRecoveryAssessment) => void;
}) {
  const currentOperationBinding = familyDeviceSyncReloadOperationBinding(operation);
  const latestOperationBinding = useRef(currentOperationBinding);
  latestOperationBinding.current = currentOperationBinding;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [assessment, setAssessment] = useState<FamilyDeviceSyncReloadRecoveryAssessment | null>(null);
  const [assessmentOperationBinding, setAssessmentOperationBinding] = useState<string | null>(null);

  async function checkCurrentState() {
    const checkedBinding = currentOperationBinding;
    setBusy(true);
    setError("");
    setAssessment(null);
    setAssessmentOperationBinding(checkedBinding);
    setConfirmed(false);
    try {
      const currentAssessment = await inspectFamilyDeviceSyncAfterReload(operation, adapter);
      setAssessment(currentAssessment);
      if (latestOperationBinding.current !== checkedBinding) {
        setError("The remembered action changed while state was being read. Read and review the current operation again.");
      }
    } catch {
      setError("The current device checkpoint or exact operation receipt could not be read. No sync was resent.");
    } finally {
      setBusy(false);
    }
  }

  async function confirmCurrentReview() {
    if (!assessment || busy) return;
    if (currentOperationBinding !== assessmentOperationBinding) {
      setConfirmed(false);
      setError("The remembered action changed after review. Read and review the current operation again.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const result = await revalidateFamilyDeviceSyncReloadReview(
        operation, assessmentOperationBinding, assessment, confirmed, adapter, (freshAssessment) => {
          if (latestOperationBinding.current !== assessmentOperationBinding) {
            throw new Error("remembered action changed during re-review");
          }
          onReviewConfirmed?.(freshAssessment);
        },
      );
      setAssessment(result.assessment);
      if (latestOperationBinding.current !== assessmentOperationBinding) {
        setConfirmed(false);
        setError("The remembered action changed during re-review. No retry review was confirmed.");
        return;
      }
      if (!result.confirmed) {
        setConfirmed(false);
        setError(result.reason ?? "The current checkpoint changed; read and review again.");
        return;
      }
      setConfirmed(false);
    } catch {
      setConfirmed(false);
      setError("The receipt and current checkpoint could not be re-read at confirmation. No retry review was confirmed.");
    } finally {
      setBusy(false);
    }
  }

  const operationChangedAfterReview = assessment !== null && assessmentOperationBinding !== currentOperationBinding;

  return <section className="coordinated-family-restore" aria-label="Reloaded synthetic device sync recovery">
    <p className="coordinated-family-restore__eyebrow">F24 · SYNTHETIC SYNC RELOAD RECOVERY</p>
    <h3>Check the earlier sync without resending it</h3>
    <p className="coordinated-family-restore__disclosure">The remembered operation is a tab-session reference. This step reads the current service overview and exact operation receipt only; it does not dispatch or replay the sync.</p>
    <div><code>Operation {operation.operationID}</code><br /><code>Device {operation.deviceID} · compartment {operation.compartmentID || "not retained"} · item {operation.itemID} · base v{operation.baseVersion}</code></div>
    <button type="button" disabled={busy} onClick={() => void checkCurrentState()}>
      {busy ? "Reading current state…" : "Read current checkpoint and operation receipt"}
    </button>
    {error && <p role="alert" className="coordinated-family-restore__error">{error}</p>}
    {operationChangedAfterReview && <p role="alert">The current action differs from the action that was reviewed. Re-read the current operation before proceeding.</p>}
    {assessment && <FamilyDeviceSyncReloadRecoveryAssessmentView
      assessment={assessment}
      operation={operationChangedAfterReview ? undefined : operation}
      confirmed={confirmed}
      disabled={busy || operationChangedAfterReview}
      onConfirm={setConfirmed}
      onReviewConfirmed={() => void confirmCurrentReview()}
    />}
  </section>;
}
