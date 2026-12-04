import "./participant-family-restore-assessment.css";

const sha256Pattern = /^[0-9a-f]{64}$/;
const checkpointStatuses = new Set(["current", "stale", "missing", "not_qualified"]);

/** View-only projection for a synthetic adapter; this is not a persisted schema or API contract. */
export type ParticipantFamilyRestoreCandidateView = {
  participant_id: string;
  compartment_id: string;
  revision: number;
  backup_reference: string;
  manifest_sha256: string;
  history_chain_reference: string;
  history_chain_status: string;
  items: Array<{
    item_reference: string;
    version: number;
    content_sha256: string;
    source_reference: string;
    source_sha256: string;
  }>;
};

/** Current participant scope and deletion readback supplied by a synthetic adapter. */
export type ParticipantFamilyRestoreCheckpointView = {
  participant_id: string;
  compartment_id: string;
  revision: number;
  deletion_checkpoint_status: string;
  deleted_item_references: string[];
};

export type ParticipantFamilyRestoreAssessmentResult = {
  state: "blocked" | "synthetic_evidence_complete";
  participant_reference: string;
  compartment_reference: string;
  backup_reference: string;
  candidate_revision: number | null;
  current_revision: number | null;
  item_count: number;
  provenance_status: "complete" | "incomplete";
  source_relationships: Array<{
    item_reference: string;
    source_reference: string;
    status: "unverified";
  }>;
  deletion_checkpoint_status: string;
  activation_allowed: false;
  blockers: string[];
};

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? value as Record<string, unknown>
    : null;
}

function nonEmptyString(value: unknown): value is string {
  return typeof value === "string" && value.trim().length > 0;
}

function safeRevision(value: unknown): number | null {
  return Number.isSafeInteger(value) && (value as number) >= 0 ? value as number : null;
}

function uniqueReferences(value: unknown): value is string[] {
  return Array.isArray(value) && value.every(nonEmptyString) && new Set(value).size === value.length;
}

function addProvenanceBlocker(blockers: string[], message: string): void {
  if (!blockers.includes(message)) blockers.push(message);
}

/**
 * Compares a participant-scoped synthetic backup projection with a synthetic current checkpoint.
 * Digests are independently format-checked; their cross-object relationship remains unverified.
 */
export function assessParticipantFamilyRestore(
  candidateValue: unknown,
  checkpointValue: unknown,
): ParticipantFamilyRestoreAssessmentResult {
  const blockers: string[] = [];
  const sourceRelationships: Array<{
    item_reference: string;
    source_reference: string;
    status: "unverified";
  }> = [];
  const candidate = asRecord(candidateValue);
  const checkpoint = asRecord(checkpointValue);
  let provenanceComplete = true;

  const participantReference = nonEmptyString(candidate?.participant_id) ? candidate.participant_id : "Unavailable";
  const compartmentReference = nonEmptyString(candidate?.compartment_id) ? candidate.compartment_id : "Unavailable";
  const backupReference = nonEmptyString(candidate?.backup_reference) ? candidate.backup_reference : "Unavailable";
  const candidateRevision = safeRevision(candidate?.revision);
  const currentRevision = safeRevision(checkpoint?.revision);

  if (!candidate) {
    provenanceComplete = false;
    blockers.push("The participant-scoped candidate manifest is missing or malformed.");
  } else {
    if (!nonEmptyString(candidate.participant_id) || !nonEmptyString(candidate.compartment_id)) {
      blockers.push("The candidate participant or compartment identity is missing.");
    }
    if (candidateRevision === null) blockers.push("The candidate revision is missing or invalid.");

    if (!nonEmptyString(candidate.backup_reference)) {
      provenanceComplete = false;
      addProvenanceBlocker(blockers, "The candidate backup provenance reference is missing.");
    }
    if (typeof candidate.manifest_sha256 !== "string" || !sha256Pattern.test(candidate.manifest_sha256)) {
      provenanceComplete = false;
      addProvenanceBlocker(blockers, "The candidate manifest digest is missing or invalid.");
    }
    if (!nonEmptyString(candidate.history_chain_reference)) {
      provenanceComplete = false;
      addProvenanceBlocker(blockers, "The candidate history-chain reference is missing.");
    }
    if (candidate.history_chain_status !== "complete") {
      provenanceComplete = false;
      addProvenanceBlocker(blockers, "The candidate history-chain evidence is incomplete or contradictory.");
    }

    if (!Array.isArray(candidate.items) || candidate.items.length === 0) {
      provenanceComplete = false;
      addProvenanceBlocker(blockers, "The participant item manifest is missing or empty.");
    } else {
      const itemReferences: string[] = [];
      for (const [index, itemValue] of candidate.items.entries()) {
        const item = asRecord(itemValue);
        if (!item || !nonEmptyString(item.item_reference) ||
          !Number.isSafeInteger(item.version) || (item.version as number) < 1) {
          provenanceComplete = false;
          addProvenanceBlocker(blockers, `Participant item ${index + 1} has an invalid reference or version.`);
          continue;
        }
        itemReferences.push(item.item_reference);
        if (nonEmptyString(item.source_reference)) {
          sourceRelationships.push({
            item_reference: item.item_reference,
            source_reference: item.source_reference,
            status: "unverified",
          });
        }
        const contentDigestValid = typeof item.content_sha256 === "string" && sha256Pattern.test(item.content_sha256);
        const sourceDigestValid = typeof item.source_sha256 === "string" && sha256Pattern.test(item.source_sha256);
        if (!nonEmptyString(item.source_reference) || !contentDigestValid || !sourceDigestValid) {
          provenanceComplete = false;
          addProvenanceBlocker(blockers, `Participant item ${item.item_reference} has incomplete source provenance.`);
        }
      }
      if (itemReferences.length !== new Set(itemReferences).size) {
        provenanceComplete = false;
        addProvenanceBlocker(blockers, "The participant item manifest contains duplicate item references.");
      }
    }
  }

  const checkpointStatus = nonEmptyString(checkpoint?.deletion_checkpoint_status)
    ? checkpoint.deletion_checkpoint_status
    : "missing";
  if (!checkpoint) {
    blockers.push("The current participant deletion checkpoint is missing or malformed.");
  } else {
    if (!nonEmptyString(checkpoint.participant_id) || !nonEmptyString(checkpoint.compartment_id)) {
      blockers.push("The current checkpoint participant or compartment identity is missing.");
    }
    if (currentRevision === null) blockers.push("The current checkpoint revision is missing or invalid.");
    if (!checkpointStatuses.has(checkpointStatus)) {
      blockers.push("The current deletion checkpoint status is unsupported.");
    } else if (checkpointStatus !== "current") {
      blockers.push(`The participant deletion checkpoint is ${checkpointStatus}; freshness is not established.`);
    }
    if (!uniqueReferences(checkpoint.deleted_item_references)) {
      blockers.push("The current deletion checkpoint item list is missing or malformed.");
    }
  }

  if (candidate && checkpoint) {
    if (nonEmptyString(candidate.participant_id) && nonEmptyString(checkpoint.participant_id) &&
      candidate.participant_id !== checkpoint.participant_id) {
      blockers.push("The candidate participant does not match the current checkpoint participant.");
    }
    if (nonEmptyString(candidate.compartment_id) && nonEmptyString(checkpoint.compartment_id) &&
      candidate.compartment_id !== checkpoint.compartment_id) {
      blockers.push("The candidate compartment does not match the current checkpoint compartment.");
    }
    if (candidateRevision !== null && currentRevision !== null && candidateRevision !== currentRevision) {
      blockers.push("The candidate revision is stale relative to the current checkpoint.");
    }
    if (Array.isArray(candidate.items) && uniqueReferences(checkpoint.deleted_item_references)) {
      const deletedItems = new Set(checkpoint.deleted_item_references);
      for (const itemValue of candidate.items) {
        const item = asRecord(itemValue);
        if (item && nonEmptyString(item.item_reference) && deletedItems.has(item.item_reference)) {
          blockers.push(`The candidate includes item ${item.item_reference} recorded as deleted in the current checkpoint.`);
        }
      }
    }
  }

  const itemCount = Array.isArray(candidate?.items) ? candidate.items.length : 0;
  return {
    state: blockers.length === 0 ? "synthetic_evidence_complete" : "blocked",
    participant_reference: participantReference,
    compartment_reference: compartmentReference,
    backup_reference: backupReference,
    candidate_revision: candidateRevision,
    current_revision: currentRevision,
    item_count: itemCount,
    provenance_status: provenanceComplete ? "complete" : "incomplete",
    source_relationships: sourceRelationships,
    deletion_checkpoint_status: checkpointStatuses.has(checkpointStatus) ? checkpointStatus : "unsupported",
    activation_allowed: false,
    blockers,
  };
}

export function ParticipantFamilyRestoreAssessment({
  candidate,
  currentCheckpoint,
}: {
  // Runtime validation is deliberate: an adapter may return missing or malformed evidence.
  candidate: unknown;
  currentCheckpoint: unknown;
}) {
  const assessment = assessParticipantFamilyRestore(candidate, currentCheckpoint);
  const status = assessment.state === "blocked"
    ? "Blocked · participant backup remains quarantined"
    : "Synthetic evidence fields complete · candidate remains quarantined";

  return <section className="participant-family-restore" aria-label="Participant family restore assessment">
    <header>
      <p className="participant-family-restore__eyebrow">F24 · SYNTHETIC PARTICIPANT RESTORE</p>
      <h2>Review one participant compartment</h2>
    </header>
    <p className={`participant-family-restore__status is-${assessment.state}`} role="status">{status}</p>
    <dl className="participant-family-restore__facts">
      <div><dt>Participant reference</dt><dd>{assessment.participant_reference}</dd></div>
      <div><dt>Compartment reference</dt><dd>{assessment.compartment_reference}</dd></div>
      <div><dt>Backup reference</dt><dd>{assessment.backup_reference}</dd></div>
      <div><dt>Candidate revision</dt><dd>{assessment.candidate_revision ?? "Unavailable"}</dd></div>
      <div><dt>Current revision</dt><dd>{assessment.current_revision ?? "Unavailable"}</dd></div>
      <div><dt>Candidate items</dt><dd>{assessment.item_count}</dd></div>
      <div><dt>Provenance fields</dt><dd>{assessment.provenance_status}</dd></div>
      <div><dt>Source relationship</dt><dd>unverified</dd></div>
      <div><dt>Deletion checkpoint</dt><dd>{assessment.deletion_checkpoint_status.replaceAll("_", " ")}</dd></div>
      <div><dt>Activation</dt><dd>Disabled</dd></div>
    </dl>
    {assessment.source_relationships.length > 0 && <div className="participant-family-restore__source-evidence">
      <h3>Source references</h3>
      <ul>{assessment.source_relationships.map((relationship) => <li key={`${relationship.item_reference}:${relationship.source_reference}`}>
        <code>{relationship.item_reference}</code> cites <code>{relationship.source_reference}</code>; relationship is unverified.
      </li>)}</ul>
      <p>The saved-item digest and cited-source digest describe different objects. No separately hashed quote or provenance object was supplied to verify their relationship.</p>
    </div>}
    {assessment.blockers.length > 0 && <div className="participant-family-restore__blockers" role="alert">
      <h3>Why this candidate stays quarantined</h3>
      <ul>{assessment.blockers.map((blocker, index) => <li key={`${index}-${blocker}`}>{blocker}</li>)}</ul>
    </div>}
    <p className="participant-family-restore__disclosure">
      This synthetic assessment checks reference completeness and each digest's format independently. Source-to-item relationships remain unverified without a separately hashed quote or provenance object. It does not authenticate archive origin, establish rollback-resistant freshness, open a protected store, or activate a restore. Secure deletion is not claimed.
    </p>
  </section>;
}
