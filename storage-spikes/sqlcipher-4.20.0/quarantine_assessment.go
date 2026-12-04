package sqlcipher

import (
	"encoding/hex"
	"strings"
)

// QuarantineReport contains only non-sensitive metadata from a synthetic
// privatepersonal database copied into a new, read-only candidate path. This
// spike deliberately has no activation operation.
type QuarantineReport struct {
	State                   string   `json:"state"`
	RecoveryComplete        bool     `json:"recovery_complete"`
	DeletionCheckpointState string   `json:"deletion_checkpoint_state"`
	SourceSnapshotSHA256    string   `json:"source_snapshot_sha256"`
	QuarantineSHA256        string   `json:"quarantine_sha256"`
	SchemaVersion           int64    `json:"schema_version"`
	StoreID                 string   `json:"store_id"`
	Revision                int64    `json:"revision"`
	GmailSourceCount        int64    `json:"gmail_source_count"`
	ContinuityItemCount     int64    `json:"continuity_item_count"`
	CipherIntegrityPassed   bool     `json:"cipher_integrity_passed"`
	ReadOnly                bool     `json:"read_only"`
	ActivationAllowed       bool     `json:"activation_allowed"`
	ActivationBlockers      []string `json:"activation_blockers"`
}

// SyntheticDeletionCheckpointObservation is an untrusted synthetic value used
// only to compare a quarantined candidate's store identity and revision. It
// does not provide an authenticated or rollback-resistant authority.
type SyntheticDeletionCheckpointObservation struct {
	StoreID  string
	Revision int64
}

// AssessSyntheticDeletionCheckpoint reports whether an untrusted synthetic
// checkpoint observation matches a verified candidate. An exact match remains
// unqualified; this function never marks recovery complete or enables activation.
func AssessSyntheticDeletionCheckpoint(report QuarantineReport, observation *SyntheticDeletionCheckpointObservation) QuarantineReport {
	report.RecoveryComplete = false
	report.ActivationAllowed = false

	candidateVerified := report.State == "verified-quarantined" &&
		report.CipherIntegrityPassed && report.ReadOnly &&
		validCandidateStoreID(report.StoreID) && report.Revision >= 0
	if !candidateVerified {
		report.DeletionCheckpointState = "candidate-unverified"
		return report
	}
	if observation == nil {
		report.DeletionCheckpointState = "unavailable"
		return report
	}
	if !validCandidateStoreID(observation.StoreID) || observation.Revision < 0 {
		report.DeletionCheckpointState = "malformed-observation"
		return report
	}
	if observation.StoreID != report.StoreID {
		report.DeletionCheckpointState = "store-mismatch"
		return report
	}

	switch {
	case observation.Revision > report.Revision:
		report.DeletionCheckpointState = "candidate-behind-checkpoint"
	case observation.Revision < report.Revision:
		report.DeletionCheckpointState = "checkpoint-behind-candidate"
	default:
		report.DeletionCheckpointState = "matching-unqualified"
	}
	return report
}

func validCandidateStoreID(value string) bool {
	if len(value) != 35 || !strings.HasPrefix(value, "pp-") {
		return false
	}
	decoded, err := hex.DecodeString(value[3:])
	return err == nil && len(decoded) == 16
}
