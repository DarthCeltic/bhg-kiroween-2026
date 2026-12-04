package privatepersonal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

var ErrManagedLocalBackupNotFound = errors.New("protected local backup was not found")
var ErrPortableRecoveryInvalid = errors.New("portable recovery action is invalid")

// ManagedLocalBackup contains only non-sensitive inventory metadata for one
// BHG-managed encrypted local snapshot. Its digest is an integrity check, not
// an authenticated origin claim.
type ManagedLocalBackup struct {
	ID                 string                     `json:"id"`
	CreatedAt          time.Time                  `json:"created_at"`
	SizeBytes          int64                      `json:"size_bytes"`
	SHA256             string                     `json:"sha256"`
	EngineVersion      string                     `json:"engine_version"`
	Availability       string                     `json:"availability"`
	AvailabilityReason string                     `json:"availability_reason,omitempty"`
	Receipt            *ManagedLocalBackupReceipt `json:"receipt,omitempty"`
}

// ManagedLocalBackupReceipt is a durable, secret-free readback and retention
// record. Its digest detects accidental change; it is not authenticated origin
// evidence or an independent rollback-resistant authority.
type ManagedLocalBackupReceipt struct {
	FileSHA256              string    `json:"-"`
	Version                 int       `json:"version"`
	ReceiptID               string    `json:"receipt_id"`
	BackupID                string    `json:"backup_id"`
	CreatedAt               time.Time `json:"created_at"`
	SizeBytes               int64     `json:"size_bytes"`
	SHA256                  string    `json:"sha256"`
	EngineVersion           string    `json:"engine_version"`
	Status                  string    `json:"status"`
	FailureCode             string    `json:"failure_code,omitempty"`
	RecordedAt              time.Time `json:"recorded_at"`
	RetentionPolicyID       string    `json:"retention_policy_id"`
	RetentionMaxEntries     int       `json:"retention_max_entries"`
	RetentionMaxBackupBytes int64     `json:"retention_max_backup_bytes"`
	RetentionMaxTotalBytes  int64     `json:"retention_max_total_bytes"`
	RetentionEntryCount     int       `json:"retention_entry_count"`
	RetentionPayloadBytes   int64     `json:"retention_payload_bytes"`
}

// ManagedLocalBackupReceiptDigest returns the canonical digest used by the
// local storage owner to validate receipt contents. FileSHA256 is deliberately
// excluded because it describes the serialized receipt file itself.
func ManagedLocalBackupReceiptDigest(receipt ManagedLocalBackupReceipt) string {
	receipt.ReceiptID = ""
	receipt.FileSHA256 = ""
	encoded, err := json.Marshal(receipt)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

type ManagedLocalBackupRetention struct {
	PolicyID          string `json:"policy_id"`
	AutomaticDeletion bool   `json:"automatic_deletion"`
	MaxEntries        int    `json:"max_entries"`
	MaxBackupBytes    int64  `json:"max_backup_bytes"`
	MaxTotalBytes     int64  `json:"max_total_bytes"`
	EntryCount        int    `json:"entry_count"`
	PayloadBytes      int64  `json:"payload_bytes"`
	RemainingBytes    int64  `json:"remaining_bytes"`
	CanCreate         bool   `json:"can_create"`
}

// ManagedLocalBackupInventory distinguishes an incomplete read from a valid
// empty inventory so callers cannot treat missing or unreadable copies as gone.
type ManagedLocalBackupInventory struct {
	Complete         bool                             `json:"complete"`
	Issue            string                           `json:"issue,omitempty"`
	UnavailableCount int                              `json:"unavailable_count"`
	Backups          []ManagedLocalBackup             `json:"backups"`
	PendingStages    []ManagedLocalBackupPendingStage `json:"pending_stages"`
	Retention        ManagedLocalBackupRetention      `json:"retention"`
}

// ManagedLocalBackupPendingStage identifies incomplete artifacts that are not
// published or restorable backups. Each present file is digest-bound before
// any explicit discard can be considered.
type ManagedLocalBackupPendingStage struct {
	BackupID          string `json:"backup_id"`
	SnapshotPresent   bool   `json:"snapshot_present"`
	SnapshotSizeBytes int64  `json:"snapshot_size_bytes"`
	SnapshotSHA256    string `json:"snapshot_sha256"`
	ReceiptPresent    bool   `json:"receipt_present"`
	ReceiptSizeBytes  int64  `json:"receipt_size_bytes"`
	ReceiptSHA256     string `json:"receipt_sha256"`
}

type ManagedLocalBackupStageDiscardResult struct {
	BackupID            string `json:"backup_id"`
	SnapshotSHA256      string `json:"snapshot_sha256"`
	ReceiptSHA256       string `json:"receipt_sha256"`
	SnapshotRemoved     bool   `json:"snapshot_removed"`
	ReceiptRemoved      bool   `json:"receipt_removed"`
	ReadbackVerified    bool   `json:"readback_verified"`
	RemainingStageCount int    `json:"remaining_stage_count"`
}

// LocalRestorePreview describes a read-only, isolated candidate. It never
// claims the backup is activated or protected from rollback. The product
// store remains synthetic-only and unqualified while those gates are open.
type LocalRestorePreview struct {
	QuarantineID             string             `json:"quarantine_id"`
	Backup                   ManagedLocalBackup `json:"backup"`
	QuarantinedAt            time.Time          `json:"quarantined_at"`
	State                    string             `json:"state"`
	DatabaseIntegrity        string             `json:"database_integrity"`
	SchemaVersion            int                `json:"schema_version"`
	StoreRevision            uint64             `json:"store_revision"`
	ItemCount                int                `json:"item_count"`
	DeletionCheckpointStatus string             `json:"deletion_checkpoint_status"`
	ActivationAllowed        bool               `json:"activation_allowed"`
	Restored                 bool               `json:"restored"`
	SyntheticOnly            bool               `json:"synthetic_only"`
	Blockers                 []string           `json:"blockers"`
}

// LocalBackupRestorePreviewer is an optional service-owned capability. A
// renderer can request metadata and a quarantined read-only preview without
// receiving a database handle, key, or path.
type LocalBackupRestorePreviewer interface {
	ListManagedLocalBackups(context.Context) (ManagedLocalBackupInventory, error)
	PreviewManagedLocalBackup(context.Context, string) (LocalRestorePreview, error)
}

// PortableArchivePreview contains metadata from authenticating and opening a
// portable SQLCipher snapshot in read-only quarantine. It deliberately omits
// the recovery key, unwrapped database key, database handle, and filesystem
// path. Archive authentication does not establish content provenance or
// deletion freshness, so this preview never authorizes activation.
type PortableArchivePreview struct {
	ArchiveID                string    `json:"archive_id"`
	VaultID                  string    `json:"vault_id"`
	Generation               uint64    `json:"generation"`
	ArchiveSHA256            string    `json:"archive_sha256"`
	VaultPayloadSHA256       string    `json:"vault_payload_sha256"`
	QuarantineID             string    `json:"quarantine_id"`
	QuarantinedAt            time.Time `json:"quarantined_at"`
	State                    string    `json:"state"`
	DatabaseIntegrity        string    `json:"database_integrity"`
	EngineVersion            string    `json:"engine_version"`
	SchemaVersion            int       `json:"schema_version"`
	StoreRevision            uint64    `json:"store_revision"`
	ItemCount                int       `json:"item_count"`
	ContentClassification    string    `json:"content_classification"`
	DeletionCheckpointStatus string    `json:"deletion_checkpoint_status"`
	ActivationAllowed        bool      `json:"activation_allowed"`
	Blockers                 []string  `json:"blockers"`
}

// PortableArchivePreviewer is a service-owned capability. Implementations
// consume the owner-supplied recovery key transiently, keep the unwrapped
// database key inside the protected storage implementation, and return only
// PortableArchivePreview metadata.
type PortableArchivePreviewer interface {
	PreviewManagedPortableArchive(context.Context, []byte, []byte) (PortableArchivePreview, error)
}

// LocalBackupCreator is an optional service-owned synthetic snapshot capability.
// It returns only verified encrypted-backup metadata, never a key or file path.
// A caller must separately enforce owner verification and synthetic-only use.
type LocalBackupCreator interface {
	CreateManagedLocalBackup(context.Context) (ManagedLocalBackup, error)
}

type ManagedLocalBackupForgetResult struct {
	BackupID                   string `json:"backup_id"`
	SHA256                     string `json:"sha256"`
	Removed                    bool   `json:"removed"`
	ActiveVaultChanged         bool   `json:"active_vault_changed"`
	SecureErasure              bool   `json:"secure_erasure"`
	ReadbackVerified           bool   `json:"readback_verified"`
	RemainingInventoryComplete bool   `json:"remaining_inventory_complete"`
	RemainingUnavailableCount  int    `json:"remaining_unavailable_count"`
	RemainingBackupCount       int    `json:"remaining_backup_count"`
}

type LocalBackupForgetter interface {
	ForgetManagedLocalBackup(context.Context, string, string) (ManagedLocalBackupForgetResult, error)
}

type LocalBackupStageDiscarder interface {
	DiscardPendingManagedLocalBackupStage(context.Context, string, string, string) (ManagedLocalBackupStageDiscardResult, error)
}

// PortableArchiveMetadata contains nonsensitive metadata for one owner-created
// encrypted archive. The recovery key is deliberately not part of this type or
// any BHG-managed inventory row.
type PortableArchiveMetadata struct {
	ID                        string    `json:"id"`
	CreatedAt                 time.Time `json:"created_at"`
	ArchiveSizeBytes          int64     `json:"archive_size_bytes"`
	ArchiveSHA256             string    `json:"archive_sha256"`
	SnapshotSizeBytes         int64     `json:"snapshot_size_bytes"`
	SnapshotSHA256            string    `json:"snapshot_sha256"`
	EngineVersion             string    `json:"engine_version"`
	CheckpointSequence        uint64    `json:"checkpoint_sequence"`
	CheckpointSHA256          string    `json:"checkpoint_sha256"`
	SourceVaultSHA256         string    `json:"source_vault_sha256"`
	FreshnessStatus           string    `json:"freshness_status"`
	OwnerActionRequired       bool      `json:"owner_action_required"`
	OwnerConfirmationRequired bool      `json:"owner_confirmation_required"`
}

// PortableArchivePreflight describes an ephemeral read-only inspection made
// before a device-local vault exists. It does not establish archive origin,
// deletion freshness, owner identity, or restore eligibility. Implementations
// must not retain a candidate or activate a vault as part of this preflight.
type PortableArchivePreflight struct {
	Archive                  PortableArchiveMetadata `json:"archive"`
	State                    string                  `json:"state"`
	DatabaseIntegrity        string                  `json:"database_integrity"`
	EngineVersion            string                  `json:"engine_version"`
	SchemaVersion            int                     `json:"schema_version"`
	StoreRevision            uint64                  `json:"store_revision"`
	ItemCount                int                     `json:"item_count"`
	ContentClassification    string                  `json:"content_classification"`
	DeletionCheckpointStatus string                  `json:"deletion_checkpoint_status"`
	CandidatePersisted       bool                    `json:"candidate_persisted"`
	ActivationAllowed        bool                    `json:"activation_allowed"`
	Blockers                 []string                `json:"blockers"`
}

// PortableArchiveExport is a one-time owner delivery. Archive and
// RecoveryKey are returned to the caller only; implementations must not write
// either to a BHG database, log, backup inventory, or local file. Every export
// uses a new random key. Callers should present the key once and let the owner
// save it outside BHG.
type PortableArchiveExport struct {
	Metadata    PortableArchiveMetadata `json:"metadata"`
	Archive     []byte                  `json:"archive"`
	RecoveryKey []byte                  `json:"recovery_key_once"`
}

// PortableArchiveDeliveryProof binds one owner-reselected archive and key to
// the exact pending freshness checkpoint. It is an in-memory proof only; the
// archive and recovery key are never retained in BHG storage.
type PortableArchiveDeliveryProof struct {
	Metadata          PortableArchiveMetadata
	CheckpointSHA256  string
	SourceVaultSHA256 string
}

// PortableRecoveryCheckpointStatus reports a fresh read from the checkpoint
// authority. Unverified means the caller could not establish the current
// authority state; it must not be interpreted as the prior checkpoint still
// being current.
type PortableRecoveryCheckpointStatus struct {
	State    string `json:"state"`
	Sequence uint64 `json:"sequence,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
}

// PortableRecoveryCheckpointStatusReader is an optional owner-workflow
// capability used to report checkpoint state after an operation fails or its
// response may have been lost.
type PortableRecoveryCheckpointStatusReader interface {
	ReadPortableRecoveryCheckpointStatus(context.Context) (PortableRecoveryCheckpointStatus, error)
}

// PortableRestoreCandidate is a metadata-only view of a quarantined restore
// generation. It contains no filesystem path, key material, or database
// handle. A candidate may be discarded only while its role is
// quarantined-unactivated and the exact BHG-managed quarantine copies still
// match these digests.
type PortableRestoreCandidate struct {
	CandidateID                 string   `json:"candidate_id"`
	Role                        string   `json:"role"`
	DatabaseSHA256              string   `json:"database_sha256"`
	DatabaseSizeBytes           int64    `json:"database_size_bytes"`
	KeyEnvelopeSHA256           string   `json:"key_envelope_sha256"`
	KeyEnvelopeSizeBytes        int64    `json:"key_envelope_size_bytes"`
	QuarantineDatabasePresent   bool     `json:"quarantine_database_present"`
	QuarantineDatabaseSHA256    string   `json:"quarantine_database_sha256"`
	QuarantineDatabaseSizeBytes int64    `json:"quarantine_database_size_bytes"`
	QuarantineKeyPresent        bool     `json:"quarantine_key_present"`
	QuarantineKeySHA256         string   `json:"quarantine_key_sha256"`
	QuarantineKeySizeBytes      int64    `json:"quarantine_key_size_bytes"`
	CanDiscard                  bool     `json:"can_discard"`
	DiscardBlockers             []string `json:"discard_blockers"`
}

// PortableRestoreCandidateInventory is complete only when the state pointer,
// every generation, and the full quarantine directory were read successfully.
type PortableRestoreCandidateInventory struct {
	Complete   bool                       `json:"complete"`
	Candidates []PortableRestoreCandidate `json:"candidates"`
}

type PortableRestoreCandidateDiscardResult struct {
	CandidateID              string `json:"candidate_id"`
	DatabaseSHA256           string `json:"database_sha256"`
	QuarantineKeySHA256      string `json:"quarantine_key_sha256"`
	Removed                  bool   `json:"removed"`
	ReadbackVerified         bool   `json:"readback_verified"`
	ActiveVaultChanged       bool   `json:"active_vault_changed"`
	SecureErasure            bool   `json:"secure_erasure"`
	ExternalArchivesAffected bool   `json:"external_archives_affected"`
	RemainingCandidateCount  int    `json:"remaining_candidate_count"`
}

// PortableRestoreCandidateInventoryReader is an optional metadata-only owner
// workflow capability for quarantined restore copies.
type PortableRestoreCandidateInventoryReader interface {
	ReadPortableRestoreCandidateInventory(context.Context) (PortableRestoreCandidateInventory, error)
}

// PortableRestoreCandidateDiscarder removes only an exact, never-activated
// candidate after a caller has shown the exact candidate and digest fields.
type PortableRestoreCandidateDiscarder interface {
	DiscardPortableRestoreCandidate(context.Context, string, string, string) (PortableRestoreCandidateDiscardResult, error)
}

// PortableRestorePreview describes an authenticated portable archive that was
// opened into read-only quarantine. It does not claim that activation is
// available or that old external archives have been invalidated.
type PortableRestorePreview struct {
	Archive             PortableArchiveMetadata `json:"archive"`
	Preview             LocalRestorePreview     `json:"preview"`
	State               string                  `json:"state"`
	OlderArchivesStatus string                  `json:"older_archives_status"`
	FreshExportRequired bool                    `json:"fresh_export_required"`
	ActivationAllowed   bool                    `json:"activation_allowed"`
	Blockers            []string                `json:"blockers"`
}

// PortableRestoreReview is the exact owner-reviewed action summary. The owner
// approval authority, not the renderer, decides whether the action is approved.
type PortableRestoreReview struct {
	CandidateID            string    `json:"candidate_id"`
	VaultID                string    `json:"vault_id"`
	SnapshotSHA256         string    `json:"snapshot_sha256"`
	PriorVaultSHA256       string    `json:"prior_vault_sha256"`
	PriorVaultSizeBytes    int64     `json:"prior_vault_size_bytes"`
	CandidateSizeBytes     int64     `json:"candidate_size_bytes"`
	CheckpointSequence     uint64    `json:"checkpoint_sequence"`
	CheckpointSHA256       string    `json:"checkpoint_sha256"`
	RetentionPolicyID      string    `json:"retention_policy_id"`
	RetentionPolicyVersion int       `json:"retention_policy_version"`
	RetentionChoice        string    `json:"retention_choice"`
	RetentionPolicySHA256  string    `json:"retention_policy_sha256"`
	ActionSHA256           string    `json:"action_sha256"`
	ActivationAllowed      bool      `json:"activation_allowed"`
	ReviewedAt             time.Time `json:"reviewed_at"`
}

// PortableRestoreOwnerAction binds the fresh owner challenge to the exact
// restore digest and independent checkpoint shown in the review.
func PortableRestoreOwnerAction(ownerID, transactionID string, review PortableRestoreReview) (authority.OwnerAction, error) {
	if ownerID == "" || len(ownerID) > 128 || transactionID == "" || len(transactionID) > 128 ||
		review.CandidateID == "" || review.VaultID == "" || review.CheckpointSequence == 0 ||
		review.PriorVaultSizeBytes <= 0 || review.CandidateSizeBytes <= 0 ||
		!isPortableRecoverySHA256(review.SnapshotSHA256) || !isPortableRecoverySHA256(review.PriorVaultSHA256) ||
		!isPortableRecoverySHA256(review.ActionSHA256) || !isPortableRecoverySHA256(review.CheckpointSHA256) ||
		!isPortableRecoverySHA256(review.RetentionPolicySHA256) || review.RetentionPolicyID != "bhg.portable-restore-retention" ||
		review.RetentionPolicyVersion != 1 || review.RetentionChoice != "keep-displaced-encrypted-generation" ||
		review.ActivationAllowed {
		return authority.OwnerAction{}, ErrPortableRecoveryInvalid
	}
	evidence, err := json.Marshal(struct {
		CandidateID            string `json:"candidate_id"`
		VaultID                string `json:"vault_id"`
		SnapshotSHA256         string `json:"snapshot_sha256"`
		CandidateSizeBytes     int64  `json:"candidate_size_bytes"`
		PriorVaultSHA256       string `json:"prior_vault_sha256"`
		PriorVaultSizeBytes    int64  `json:"prior_vault_size_bytes"`
		CheckpointSequence     uint64 `json:"checkpoint_sequence"`
		CheckpointSHA256       string `json:"checkpoint_sha256"`
		RetentionPolicyID      string `json:"retention_policy_id"`
		RetentionPolicyVersion int    `json:"retention_policy_version"`
		RetentionChoice        string `json:"retention_choice"`
		RetentionPolicySHA256  string `json:"retention_policy_sha256"`
		ActionSHA256           string `json:"action_sha256"`
	}{
		CandidateID: review.CandidateID, VaultID: review.VaultID, SnapshotSHA256: review.SnapshotSHA256,
		CandidateSizeBytes: review.CandidateSizeBytes, PriorVaultSHA256: review.PriorVaultSHA256,
		PriorVaultSizeBytes: review.PriorVaultSizeBytes, CheckpointSequence: review.CheckpointSequence,
		CheckpointSHA256: review.CheckpointSHA256, RetentionPolicyID: review.RetentionPolicyID,
		RetentionPolicyVersion: review.RetentionPolicyVersion, RetentionChoice: review.RetentionChoice,
		RetentionPolicySHA256: review.RetentionPolicySHA256, ActionSHA256: review.ActionSHA256,
	})
	if err != nil {
		return authority.OwnerAction{}, errors.Join(ErrPortableRecoveryInvalid, err)
	}
	evidenceDigest := sha256.Sum256(evidence)
	return authority.OwnerAction{
		ActionID: "portable-restore:" + transactionID, Operation: "activate_portable_restore",
		AccountIdentity: ownerID, PayloadSHA256: review.ActionSHA256,
		EvidenceSHA256: hex.EncodeToString(evidenceDigest[:]),
		PolicyID:       "portable-recovery-owner-restore-v1", PolicyVersion: 1,
	}, nil
}

func isPortableRecoverySHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if !(character >= '0' && character <= '9' || character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}

// PortableRestoreActivation reports the committed candidate and the required
// post-restore export. Old external archives are stale only after an
// independent checkpoint advance is verified; BHG cannot delete copies held
// outside the device.
type PortableRestoreActivation struct {
	State                        string `json:"state"`
	VaultID                      string `json:"vault_id"`
	CandidateID                  string `json:"candidate_id"`
	SnapshotSHA256               string `json:"snapshot_sha256"`
	FreshExportRequired          bool   `json:"fresh_export_required"`
	OlderArchivesInvalidated     bool   `json:"older_archives_invalidated"`
	OlderArchivesStatus          string `json:"older_archives_status"`
	RetentionChoice              string `json:"retention_choice"`
	RetentionPolicySHA256        string `json:"retention_policy_sha256"`
	DisplacedGenerationRetained  bool   `json:"displaced_generation_retained"`
	ActivationAvailableInProduct bool   `json:"activation_available_in_product"`
}

// PortableRecoveryOwner is a service-owned owner workflow. Implementations
// keep the recovery key out of BHG storage and make preview read-only. The
// activation endpoint consumes a single-use approval for the exact review
// digest; implementations without qualified independent authorities fail
// closed.
type PortableRecoveryOwner interface {
	CreatePortableArchive(context.Context) (PortableArchiveExport, error)
	VerifyPortableArchiveDelivery(context.Context, string, string, []byte, []byte) (PortableArchiveDeliveryProof, error)
	ConfirmPortableArchiveExport(context.Context, PortableArchiveDeliveryProof) error
	PreviewPortableArchive(context.Context, []byte, []byte) (PortableRestorePreview, error)
	ReviewPortableRestore(context.Context, string, string, string, string, string) (PortableRestoreReview, error)
	ActivatePortableRestore(context.Context, string, string, string, string, string) (PortableRestoreActivation, error)
}

// PortableRestoreOwnerAuthorizationRecorder persists the verified owner proof
// in the same authority store that will later consume the exact restore digest.
// It is deliberately separate from the UI-facing recovery workflow.
type PortableRestoreOwnerAuthorizationRecorder interface {
	RecordPortableRestoreOwnerAuthorization(context.Context, string, string, string, string, string, authority.OwnerAction, authority.VerifiedOwnerAction) error
}

// PortableRestoreOwnerActionStatus exposes read-only transaction reconciliation
// for one server-generated owner action.
type PortableRestoreOwnerActionStatus struct {
	CandidateID       string                     `json:"candidate_id"`
	TransactionID     string                     `json:"transaction_id"`
	ApprovalID        string                     `json:"approval_id"`
	State             string                     `json:"state"`
	ActionSHA256      string                     `json:"action_sha256,omitempty"`
	ActiveVaultSHA256 string                     `json:"active_vault_sha256,omitempty"`
	Activation        *PortableRestoreActivation `json:"activation,omitempty"`
}

type PortableRestoreOwnerActionStatusReader interface {
	ReadPortableRestoreOwnerActionStatus(context.Context, string, string, string, string, string) (PortableRestoreOwnerActionStatus, error)
}

// PortableRestoreOwnerActionReconciler resumes only the exact already
// authorized transaction shown by the read-only status response.
type PortableRestoreOwnerActionReconciler interface {
	ReconcilePortableRestoreOwnerAction(context.Context, string, string, string, string, string) (PortableRestoreActivation, error)
}
