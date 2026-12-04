//go:build windows

package windowsprotectedstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	legacyRestoreJournalVersion   = 3
	restoreJournalVersion         = 4
	legacyRestoreActionVersion    = 3
	restoreActionBindingVersion   = 4
	restoreRetentionPolicyID      = "bhg.portable-restore-retention"
	restoreRetentionPolicyVersion = 1
	RestoreRetentionKeepDisplaced = "keep-displaced-encrypted-generation"
	restoreJournalPrepared        = "prepared"
	restoreJournalCommitted       = "committed"
	maxRestoreJournalBytes        = 64 << 10
	maxRestoreAuthorityProofLen   = 16 << 10
	restoreCheckpointMaxAge       = 5 * time.Minute
	restoreCheckpointMaxLife      = 5 * time.Minute
	restoreClockSkew              = 30 * time.Second
)

var (
	ErrRestoreAuthorityUnavailable = errors.New("restore authorization authority is unavailable")
	ErrRestoreCheckpointInvalid    = errors.New("restore deletion checkpoint is invalid")
	ErrRestoreCheckpointStale      = errors.New("restore deletion checkpoint is stale")
	ErrRestoreCheckpointRollback   = errors.New("restore deletion checkpoint is rollbacked")
	ErrRestoreCheckpointChanged    = errors.New("restore deletion checkpoint changed during owner authorization")
	ErrRestoreApprovalInvalid      = errors.New("restore owner approval does not match the exact candidate")
	ErrRestoreJournalInvalid       = errors.New("restore transaction journal is malformed or inconsistent")
	ErrRestoreReplay               = errors.New("restore transaction or owner approval was already used")
	ErrRestoreDigestMismatch       = errors.New("restore backup or vault digest does not match the reviewed candidate")
	ErrRestoreStateUnknown         = errors.New("restore transaction state cannot be verified")
)

var restoreTokenPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
var restoreBackupIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

// RestoreVaultState describes the whole active vault. The injected file adapter
// must hash every file that affects the opened store and reject links/reparse
// points before returning this record.
type RestoreVaultState struct {
	VaultID           string `json:"vault_id"`
	BackupID          string `json:"backup_id,omitempty"`
	SHA256            string `json:"sha256"`
	KeyEnvelopeSHA256 string `json:"key_envelope_sha256"`
	DeletionSequence  uint64 `json:"deletion_sequence"`
}

// RestoreCandidateState describes the quarantined candidate and the backup
// inventory row from which it was copied.
type RestoreCandidateState struct {
	VaultID           string `json:"vault_id"`
	BackupID          string `json:"backup_id"`
	SHA256            string `json:"sha256"`
	KeyEnvelopeSHA256 string `json:"key_envelope_sha256"`
	DeletionSequence  uint64 `json:"deletion_sequence"`
}

// RestoreFileOperations must inspect complete vault snapshots and implement
// ExchangeActiveAndCandidate as one durable, atomic whole-vault exchange on
// the same volume. The exchange must compare both digests and the candidate
// deletion sequence atomically before it swaps; it must never copy files into
// the active vault in place. This interface is not implemented by the
// production opener.
type RestoreFileOperations interface {
	InspectActiveVault(context.Context) (RestoreVaultState, error)
	InspectCandidateVault(context.Context, string) (RestoreCandidateState, error)
	ExchangeActiveAndCandidate(context.Context, string, RestoreVaultState, RestoreCandidateState) error
}

// RestoreJournalOperations must use a protected location and durable atomic
// replacement: a crash during WriteAtomicAndSync may leave either the old
// complete journal or the new complete journal, never partial bytes. Its lock
// must also exclude every writer that can mutate the active vault.
type RestoreJournalOperations interface {
	// AcquireExclusive must serialize activation and recovery for the vault
	// across service processes and return a release function.
	AcquireExclusive(context.Context) (func(), error)
	ReadJournal(context.Context) ([]byte, bool, error)
	WriteAtomicAndSync(context.Context, []byte) error
}

// IndependentDeletionCheckpointAuthority must be backed by a source separate
// from the vault service and must verify rollback-resistant checkpoint proofs.
// A local timestamp or vault-local record does not satisfy this contract.
// AcquireActivationLease must verify that the exact checkpoint is still the
// latest one and prevent it from advancing through the atomic vault exchange.
type IndependentDeletionCheckpointAuthority interface {
	ProviderID() string
	FreshCheckpoint(context.Context, string) (RestoreDeletionCheckpoint, error)
	VerifyCheckpoint(context.Context, RestoreDeletionCheckpoint) error
	AcquireActivationLease(context.Context, RestoreDeletionCheckpoint) (func(), error)
}

// PortableExportConfirmationAuthority stages, registers, and commits every
// portable archive. Prepare and Register must not change the current checkpoint
// or stale older archives. Commit is called only after the owner
// has reselected the saved archive, supplied its separately held key, and the
// service has authenticated the exact payload. Verify must reject an expired
// or mismatched preparation without changing the current checkpoint. Commit
// must compare the current checkpoint and source-vault digest atomically and
// make the exact binding idempotent. The authority stores checkpoint metadata
// only, never archive bytes or recovery keys. Unconfirmed preparations must
// expire without changing the current checkpoint.
// A local BHG record is not an implementation of this contract.
type PortableExportConfirmationAuthority interface {
	PrepareFreshPortableExport(context.Context, RestoreDeletionCheckpoint, string, string) (RestoreDeletionCheckpoint, error)
	RegisterPortableArchiveDelivery(context.Context, PortableArchiveDeliveryBinding) error
	VerifyPendingPortableArchiveDelivery(context.Context, PortableArchiveDeliveryBinding) error
	CommitPortableArchiveDelivery(context.Context, PortableArchiveDeliveryBinding) error
}

// PortableArchiveDeliveryBinding identifies one exact archive, authenticated
// snapshot, and staged checkpoint. It contains no archive bytes or recovery key.
type PortableArchiveDeliveryBinding struct {
	ArchiveID          string
	ArchiveSHA256      string
	SnapshotSHA256     string
	CheckpointSHA256   string
	CheckpointSequence uint64
	SourceVaultSHA256  string
}

// RestoreCheckpointLineageAuthority proves that a newer current checkpoint is
// a monotonic descendant of the checkpoint committed by a completed restore.
// Without that proof, startup recovery requires exact checkpoint identity.
type RestoreCheckpointLineageAuthority interface {
	VerifyCheckpointDescendant(context.Context, RestoreDeletionCheckpoint, RestoreDeletionCheckpoint) error
}

// PortableArchiveCheckpointAuthority binds an exported SQLCipher snapshot's
// physical digest to the source vault state and its deletion sequence. It must
// attest semantic snapshot equivalence; byte identity alone is insufficient.
// The returned checkpoint must be independently verifiable and leaseable as
// the current freshness state before the archive is returned to the owner.
type PortableArchiveCheckpointAuthority interface {
	AttestPortableArchiveSnapshot(context.Context, RestoreDeletionCheckpoint, string) (RestoreDeletionCheckpoint, error)
}

// RestoreDeletionCheckpoint binds a fresh deletion watermark to one vault
// digest. Proof is a public verification artifact, not a credential or bearer
// secret. The independent authority must certify that the digest includes all
// deletions through Sequence.
type RestoreDeletionCheckpoint struct {
	AuthorityID       string    `json:"authority_id"`
	CheckpointID      string    `json:"checkpoint_id"`
	VaultID           string    `json:"vault_id"`
	VaultSHA256       string    `json:"vault_sha256"`
	SourceVaultSHA256 string    `json:"source_vault_sha256,omitempty"`
	Sequence          uint64    `json:"sequence"`
	IssuedAt          time.Time `json:"issued_at"`
	ExpiresAt         time.Time `json:"expires_at"`
	SHA256            string    `json:"sha256"`
	Proof             string    `json:"proof"`
}

// RestoreActivationRequest is the exact action an owner must approve. OwnerID
// must come from the service's trusted owner-verification context.
type RestoreActivationRequest struct {
	TransactionID          string `json:"transaction_id"`
	VaultID                string `json:"vault_id"`
	CandidateID            string `json:"candidate_id"`
	BackupID               string `json:"backup_id"`
	BackupSHA256           string `json:"backup_sha256"`
	ExpectedActiveSHA256   string `json:"expected_active_sha256"`
	OwnerID                string `json:"owner_id"`
	ApprovalID             string `json:"approval_id"`
	RetentionPolicyID      string `json:"retention_policy_id"`
	RetentionPolicyVersion int    `json:"retention_policy_version"`
	RetentionChoice        string `json:"retention_choice"`
	RetentionPolicySHA256  string `json:"retention_policy_sha256"`
}

// RestoreOwnerApprovalReceipt proves one exact action was consumed by the
// owner approval authority. Proof is public signature material, not a secret.
type RestoreOwnerApprovalReceipt struct {
	ReceiptID    string    `json:"receipt_id"`
	ApprovalID   string    `json:"approval_id"`
	OwnerID      string    `json:"owner_id"`
	ActionSHA256 string    `json:"action_sha256"`
	UseCount     uint64    `json:"use_count"`
	ConsumedAt   time.Time `json:"consumed_at"`
	Proof        string    `json:"proof"`
}

// RestoreOwnerAuthorizationStatus is a read-only view from the same store that
// accepts and consumes exact owner authorizations. It is used to reconcile a
// lost response without minting or replaying an approval.
type RestoreOwnerAuthorizationStatus struct {
	State       string
	OwnerAction authority.OwnerAction
	Receipt     *RestoreOwnerApprovalReceipt
}

const (
	RestoreOwnerAuthorizationNotFound = "not-found"
	RestoreOwnerAuthorizationPending  = "pending"
	RestoreOwnerAuthorizationExpired  = "expired"
	RestoreOwnerAuthorizationConsumed = "consumed"
)

// ExactRestoreOwnerApprovalAuthority consumes a single-use approval only when
// it matches the supplied owner and action digest. Implementations must reject
// replay independently of this component. VerifyConsumedReceipt must verify
// the receipt proof without consuming it again, including after restart.
type ExactRestoreOwnerApprovalAuthority interface {
	// RecordVerifiedAuthorization durably binds one fresh owner action to the
	// exact restore action. The same authority store must enforce one-use when
	// ConsumeExact is called and verify the resulting receipt after restart.
	RecordVerifiedAuthorization(context.Context, string, authority.OwnerAction, authority.VerifiedOwnerAction) error
	ReadAuthorization(context.Context, string, string) (RestoreOwnerAuthorizationStatus, error)
	ConsumeExact(context.Context, string, string, string) (RestoreOwnerApprovalReceipt, error)
	VerifyConsumedReceipt(context.Context, RestoreOwnerApprovalReceipt) error
}

// RestoreCandidateRetentionPolicy must approve the exact pre-restore and
// candidate pair under the configured retention policy. The policy must
// account for keeping the displaced active generation and cannot claim to
// erase owner-held external archives.
type RestoreCandidateRetentionPolicy interface {
	ValidateRestoreRetention(context.Context, RestoreActivationRequest, RestoreVaultState, RestoreCandidateState) error
}

// RestoreTransactionDependencies are injected so candidate tests can exercise
// crash boundaries without wiring activation into the production service.
type RestoreTransactionDependencies struct {
	Files       RestoreFileOperations
	Journal     RestoreJournalOperations
	Checkpoints IndependentDeletionCheckpointAuthority
	Approvals   ExactRestoreOwnerApprovalAuthority
	Retention   RestoreCandidateRetentionPolicy
	Now         func() time.Time
}

// RestoreTransactionCoordinator is an unintegrated candidate component. It
// cannot activate a vault unless every injected storage and authority boundary
// is present and verifies the exact action.
type RestoreTransactionCoordinator struct {
	deps RestoreTransactionDependencies
	mu   sync.Mutex
}

type restorePendingFullForgetGuard interface {
	requireNoPendingFullForget(context.Context) error
}

// RestoreTransactionResult reports only whether the exact prior vault or the
// exact approved candidate is active. It contains no store contents.
type RestoreTransactionResult struct {
	State         string
	ActiveVault   RestoreVaultState
	JournalSHA256 string
}

type restoreTransactionJournal struct {
	Version      int                         `json:"version"`
	State        string                      `json:"state"`
	Request      RestoreActivationRequest    `json:"request"`
	Prior        RestoreVaultState           `json:"prior"`
	Candidate    RestoreCandidateState       `json:"candidate"`
	Checkpoint   RestoreDeletionCheckpoint   `json:"checkpoint"`
	Approval     RestoreOwnerApprovalReceipt `json:"approval"`
	ActionSHA256 string                      `json:"action_sha256"`
}

type restoreActionBinding struct {
	Version                    int    `json:"version"`
	TransactionID              string `json:"transaction_id"`
	OwnerID                    string `json:"owner_id"`
	VaultID                    string `json:"vault_id"`
	CandidateID                string `json:"candidate_id"`
	BackupID                   string `json:"backup_id"`
	BackupSHA256               string `json:"backup_sha256"`
	PriorVaultID               string `json:"prior_vault_id"`
	PriorBackupID              string `json:"prior_backup_id,omitempty"`
	PriorVaultSHA256           string `json:"prior_vault_sha256"`
	PriorKeyEnvelopeSHA256     string `json:"prior_key_envelope_sha256"`
	PriorDeletionSequence      uint64 `json:"prior_deletion_sequence"`
	CandidateVaultID           string `json:"candidate_vault_id"`
	CandidateBackupID          string `json:"candidate_backup_id"`
	CandidateKeyEnvelopeSHA256 string `json:"candidate_key_envelope_sha256"`
	CheckpointAuthorityID      string `json:"checkpoint_authority_id"`
	CheckpointID               string `json:"checkpoint_id"`
	CheckpointSequence         uint64 `json:"checkpoint_sequence"`
	CheckpointSHA256           string `json:"checkpoint_sha256"`
	CandidateDeletionSequence  uint64 `json:"candidate_deletion_sequence"`
	RetentionPolicyID          string `json:"retention_policy_id,omitempty"`
	RetentionPolicyVersion     int    `json:"retention_policy_version,omitempty"`
	RetentionChoice            string `json:"retention_choice,omitempty"`
	RetentionPolicySHA256      string `json:"retention_policy_sha256,omitempty"`
}

type restoreCheckpointValidation struct {
	ProviderID string
	Request    RestoreActivationRequest
	Prior      RestoreVaultState
	Now        time.Time
}

type restoreApprovalValidation struct {
	Request      RestoreActivationRequest
	Checkpoint   RestoreDeletionCheckpoint
	ActionSHA256 string
	Now          time.Time
}

// NewRestoreTransactionCoordinator creates a disabled-by-default component.
// Missing dependencies cause activation to fail closed; no fallback authority
// or production activation path is installed here.
func NewRestoreTransactionCoordinator(deps RestoreTransactionDependencies) *RestoreTransactionCoordinator {
	return &RestoreTransactionCoordinator{deps: deps}
}

// RestoreDeletionCheckpointDigest hashes the canonical public checkpoint
// fields. The independent authority must sign these exact fields separately.
func RestoreDeletionCheckpointDigest(checkpoint RestoreDeletionCheckpoint) string {
	canonical := struct {
		AuthorityID       string    `json:"authority_id"`
		CheckpointID      string    `json:"checkpoint_id"`
		VaultID           string    `json:"vault_id"`
		VaultSHA256       string    `json:"vault_sha256"`
		SourceVaultSHA256 string    `json:"source_vault_sha256,omitempty"`
		Sequence          uint64    `json:"sequence"`
		IssuedAt          time.Time `json:"issued_at"`
		ExpiresAt         time.Time `json:"expires_at"`
	}{
		AuthorityID:       checkpoint.AuthorityID,
		CheckpointID:      checkpoint.CheckpointID,
		VaultID:           checkpoint.VaultID,
		VaultSHA256:       checkpoint.VaultSHA256,
		SourceVaultSHA256: checkpoint.SourceVaultSHA256,
		Sequence:          checkpoint.Sequence,
		IssuedAt:          checkpoint.IssuedAt.UTC(),
		ExpiresAt:         checkpoint.ExpiresAt.UTC(),
	}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

// RestoreApprovalActionDigest returns the exact action digest that the owner
// ceremony must bind to a single-use approval.
func RestoreApprovalActionDigest(request RestoreActivationRequest, prior RestoreVaultState, candidate RestoreCandidateState, checkpoint RestoreDeletionCheckpoint) string {
	if validateRestoreRetentionSelection(request) != nil {
		return ""
	}
	return restoreApprovalActionDigest(request, prior, candidate, checkpoint, restoreActionBindingVersion)
}

func restoreApprovalActionDigestV3(request RestoreActivationRequest, prior RestoreVaultState, candidate RestoreCandidateState, checkpoint RestoreDeletionCheckpoint) string {
	return restoreApprovalActionDigest(request, prior, candidate, checkpoint, legacyRestoreActionVersion)
}

func restoreApprovalActionDigest(request RestoreActivationRequest, prior RestoreVaultState, candidate RestoreCandidateState, checkpoint RestoreDeletionCheckpoint, bindingVersion int) string {
	binding := restoreActionBinding{
		Version:                    bindingVersion,
		TransactionID:              request.TransactionID,
		OwnerID:                    request.OwnerID,
		VaultID:                    request.VaultID,
		CandidateID:                request.CandidateID,
		BackupID:                   request.BackupID,
		BackupSHA256:               request.BackupSHA256,
		PriorVaultID:               prior.VaultID,
		PriorBackupID:              prior.BackupID,
		PriorVaultSHA256:           prior.SHA256,
		PriorKeyEnvelopeSHA256:     prior.KeyEnvelopeSHA256,
		PriorDeletionSequence:      prior.DeletionSequence,
		CandidateVaultID:           candidate.VaultID,
		CandidateBackupID:          candidate.BackupID,
		CandidateKeyEnvelopeSHA256: candidate.KeyEnvelopeSHA256,
		CheckpointAuthorityID:      checkpoint.AuthorityID,
		CheckpointID:               checkpoint.CheckpointID,
		CheckpointSequence:         checkpoint.Sequence,
		CheckpointSHA256:           checkpoint.SHA256,
		CandidateDeletionSequence:  candidate.DeletionSequence,
		RetentionPolicyID:          request.RetentionPolicyID,
		RetentionPolicyVersion:     request.RetentionPolicyVersion,
		RetentionChoice:            request.RetentionChoice,
		RetentionPolicySHA256:      request.RetentionPolicySHA256,
	}
	encoded, err := json.Marshal(binding)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

// RestoreRetentionSelectionDigest returns a versioned digest for the exact
// owner-selected retention policy. The only currently supported choice keeps
// the displaced encrypted generation in protected quarantine; retirement is a
// separate future owner action and is not part of restore activation.
func RestoreRetentionSelectionDigest(policyID string, policyVersion int, choice string) string {
	if policyID != restoreRetentionPolicyID || policyVersion != restoreRetentionPolicyVersion || choice != RestoreRetentionKeepDisplaced {
		return ""
	}
	canonical := struct {
		PolicyID      string `json:"policy_id"`
		PolicyVersion int    `json:"policy_version"`
		Choice        string `json:"choice"`
	}{PolicyID: policyID, PolicyVersion: policyVersion, Choice: choice}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func validateRestoreRetentionSelection(request RestoreActivationRequest) error {
	if request.RetentionPolicySHA256 == "" ||
		request.RetentionPolicySHA256 != RestoreRetentionSelectionDigest(
			request.RetentionPolicyID,
			request.RetentionPolicyVersion,
			request.RetentionChoice,
		) {
		return ErrRestoreApprovalInvalid
	}
	return nil
}

// Activate validates independent authorities, writes a durable prepared
// journal, atomically exchanges whole vaults, and commits the journal. It is
// not connected to Opener or managedStore and does not enable production use.
func (coordinator *RestoreTransactionCoordinator) Activate(ctx context.Context, request RestoreActivationRequest) (RestoreTransactionResult, error) {
	if err := coordinator.validateDependencies(ctx); err != nil {
		return RestoreTransactionResult{}, err
	}
	if err := validateRestoreActivationRequest(request); err != nil {
		return RestoreTransactionResult{}, err
	}
	coordinator.mu.Lock()
	defer coordinator.mu.Unlock()
	release, err := coordinator.deps.Journal.AcquireExclusive(ctx)
	if err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("lock restore transaction: %w", err)
	}
	if release == nil {
		return RestoreTransactionResult{}, ErrRestoreAuthorityUnavailable
	}
	defer release()
	if guard, ok := coordinator.deps.Journal.(restorePendingFullForgetGuard); ok {
		if err := guard.requireNoPendingFullForget(ctx); err != nil {
			return RestoreTransactionResult{}, err
		}
	}
	if _, exists, err := coordinator.deps.Journal.ReadJournal(ctx); err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("read restore transaction journal: %w", err)
	} else if exists {
		return RestoreTransactionResult{}, ErrRestoreReplay
	}

	prior, err := coordinator.deps.Files.InspectActiveVault(ctx)
	if err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("inspect active vault before restore: %w", err)
	}
	candidate, err := coordinator.deps.Files.InspectCandidateVault(ctx, request.CandidateID)
	if err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("inspect quarantined restore candidate: %w", err)
	}
	if err := validateRestoreVaultPair(request, prior, candidate); err != nil {
		return RestoreTransactionResult{}, err
	}

	checkpoint, err := coordinator.deps.Checkpoints.FreshCheckpoint(ctx, request.VaultID)
	if err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("read fresh independent deletion checkpoint: %w", err)
	}
	now := coordinator.now()
	if err := validateFreshRestoreCheckpoint(checkpoint, restoreCheckpointValidation{
		ProviderID: coordinator.deps.Checkpoints.ProviderID(),
		Request:    request,
		Prior:      prior,
		Now:        now,
	}); err != nil {
		return RestoreTransactionResult{}, err
	}
	if candidate.DeletionSequence != checkpoint.Sequence {
		return RestoreTransactionResult{}, ErrRestoreCheckpointRollback
	}
	if err := coordinator.deps.Checkpoints.VerifyCheckpoint(ctx, checkpoint); err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("verify independent deletion checkpoint proof: %w", errors.Join(ErrRestoreCheckpointInvalid, err))
	}
	if err := coordinator.deps.Retention.ValidateRestoreRetention(ctx, request, prior, candidate); err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("validate restore retention policy: %w", err)
	}

	actionDigest := RestoreApprovalActionDigest(request, prior, candidate, checkpoint)
	if !isRestoreSHA256(actionDigest) {
		return RestoreTransactionResult{}, ErrRestoreApprovalInvalid
	}
	approval, err := coordinator.deps.Approvals.ConsumeExact(ctx, request.ApprovalID, request.OwnerID, actionDigest)
	if err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("consume exact single-use restore owner approval: %w", err)
	}
	if err := validateRestoreApproval(approval, restoreApprovalValidation{
		Request:      request,
		Checkpoint:   checkpoint,
		ActionSHA256: actionDigest,
		Now:          coordinator.now(),
	}); err != nil {
		return RestoreTransactionResult{}, err
	}
	if err := coordinator.deps.Approvals.VerifyConsumedReceipt(ctx, approval); err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("verify consumed restore owner approval: %w", errors.Join(ErrRestoreApprovalInvalid, err))
	}
	checkpointLease, err := coordinator.deps.Checkpoints.AcquireActivationLease(ctx, checkpoint)
	if err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("reserve current deletion checkpoint through activation: %w", err)
	}
	if checkpointLease == nil {
		return RestoreTransactionResult{}, ErrRestoreAuthorityUnavailable
	}
	defer checkpointLease()

	journal := restoreTransactionJournal{
		Version:      restoreJournalVersion,
		State:        restoreJournalPrepared,
		Request:      request,
		Prior:        prior,
		Candidate:    candidate,
		Checkpoint:   checkpoint,
		Approval:     approval,
		ActionSHA256: actionDigest,
	}
	if err := coordinator.writeJournal(ctx, journal); err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("persist prepared restore journal: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return RestoreTransactionResult{}, err
	}
	if err := coordinator.deps.Files.ExchangeActiveAndCandidate(ctx, request.CandidateID, prior, candidate); err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("atomically exchange active and candidate vaults: %w", err)
	}

	journal.State = restoreJournalCommitted
	if err := coordinator.writeJournal(ctx, journal); err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("persist committed restore journal: %w", err)
	}
	active, err := coordinator.deps.Files.InspectActiveVault(ctx)
	if err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("verify active candidate after restore: %w", err)
	}
	if active.VaultID != request.VaultID || active.SHA256 != request.BackupSHA256 || active.DeletionSequence != checkpoint.Sequence {
		return RestoreTransactionResult{}, ErrRestoreStateUnknown
	}
	return RestoreTransactionResult{State: restoreJournalCommitted, ActiveVault: active}, nil
}

// Recover inspects a prior journal after restart. It never exchanges vaults:
// a prepared transaction with the old vault active remains there, while an
// already-exchanged candidate can only have its journal finalized after both
// approval and checkpoint proofs verify.
func (coordinator *RestoreTransactionCoordinator) Recover(ctx context.Context) (RestoreTransactionResult, error) {
	if err := coordinator.validateDependencies(ctx); err != nil {
		return RestoreTransactionResult{}, err
	}
	coordinator.mu.Lock()
	defer coordinator.mu.Unlock()
	release, err := coordinator.deps.Journal.AcquireExclusive(ctx)
	if err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("lock restore recovery: %w", err)
	}
	if release == nil {
		return RestoreTransactionResult{}, ErrRestoreAuthorityUnavailable
	}
	defer release()
	if guard, ok := coordinator.deps.Journal.(restorePendingFullForgetGuard); ok {
		if err := guard.requireNoPendingFullForget(ctx); err != nil {
			return RestoreTransactionResult{}, err
		}
	}
	encoded, exists, err := coordinator.deps.Journal.ReadJournal(ctx)
	if err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("read restore transaction journal: %w", err)
	}
	active, err := coordinator.deps.Files.InspectActiveVault(ctx)
	if err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("inspect active vault during restore recovery: %w", err)
	}
	if !exists {
		return RestoreTransactionResult{State: "no-transaction", ActiveVault: active}, nil
	}
	journal, err := decodeRestoreJournal(encoded)
	if err != nil {
		return RestoreTransactionResult{}, err
	}
	if err := coordinator.validateJournalProofs(ctx, journal); err != nil {
		return RestoreTransactionResult{}, err
	}
	candidateSlot, err := coordinator.deps.Files.InspectCandidateVault(ctx, journal.Request.CandidateID)
	if err != nil {
		return RestoreTransactionResult{}, fmt.Errorf("inspect restore candidate slot during recovery: %w", err)
	}
	activeIsPrior := active == journal.Prior
	activeIsCandidate := active.VaultID == journal.Candidate.VaultID && active.SHA256 == journal.Candidate.SHA256 &&
		active.KeyEnvelopeSHA256 == journal.Candidate.KeyEnvelopeSHA256 &&
		active.DeletionSequence == journal.Candidate.DeletionSequence && active.BackupID == journal.Candidate.BackupID &&
		candidateSlot.VaultID == journal.Prior.VaultID && candidateSlot.BackupID == journal.Prior.BackupID &&
		candidateSlot.SHA256 == journal.Prior.SHA256 && candidateSlot.KeyEnvelopeSHA256 == journal.Prior.KeyEnvelopeSHA256 &&
		candidateSlot.DeletionSequence == journal.Prior.DeletionSequence
	if !activeIsPrior && !activeIsCandidate {
		return RestoreTransactionResult{}, ErrRestoreStateUnknown
	}
	var checkpointLease func()
	if activeIsCandidate {
		checkpointLease, err = coordinator.acquireCurrentCheckpointLease(ctx, journal)
		if err != nil {
			return RestoreTransactionResult{}, err
		}
		defer checkpointLease()
	}

	switch journal.State {
	case restoreJournalPrepared:
		if activeIsPrior {
			if candidateSlot != journal.Candidate {
				return RestoreTransactionResult{}, ErrRestoreStateUnknown
			}
			return RestoreTransactionResult{State: "prior-retained", ActiveVault: active, JournalSHA256: restoreJournalSHA256(encoded)}, nil
		}
		journal.State = restoreJournalCommitted
		if err := coordinator.writeJournal(ctx, journal); err != nil {
			return RestoreTransactionResult{}, fmt.Errorf("finalize recovered restore journal: %w", err)
		}
		committed, err := json.Marshal(journal)
		if err != nil {
			return RestoreTransactionResult{}, errors.Join(ErrRestoreJournalInvalid, err)
		}
		return RestoreTransactionResult{State: restoreJournalCommitted, ActiveVault: active, JournalSHA256: restoreJournalSHA256(committed)}, nil
	case restoreJournalCommitted:
		if !activeIsCandidate {
			return RestoreTransactionResult{}, ErrRestoreStateUnknown
		}
		return RestoreTransactionResult{State: restoreJournalCommitted, ActiveVault: active, JournalSHA256: restoreJournalSHA256(encoded)}, nil
	default:
		return RestoreTransactionResult{}, ErrRestoreJournalInvalid
	}
}

func restoreJournalSHA256(encoded []byte) string {
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func (coordinator *RestoreTransactionCoordinator) validateDependencies(ctx context.Context) error {
	if coordinator == nil || ctx == nil || ctx.Err() != nil {
		return ErrRestoreAuthorityUnavailable
	}
	if isNilRestoreDependency(coordinator.deps.Files) || isNilRestoreDependency(coordinator.deps.Journal) ||
		isNilRestoreDependency(coordinator.deps.Checkpoints) || isNilRestoreDependency(coordinator.deps.Approvals) ||
		isNilRestoreDependency(coordinator.deps.Retention) ||
		!restoreTokenPattern.MatchString(coordinator.deps.Checkpoints.ProviderID()) {
		return ErrRestoreAuthorityUnavailable
	}
	return nil
}

func isNilRestoreDependency(dependency any) bool {
	if dependency == nil {
		return true
	}
	value := reflect.ValueOf(dependency)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice, reflect.UnsafePointer:
		return value.IsNil()
	default:
		return false
	}
}

func (coordinator *RestoreTransactionCoordinator) now() time.Time {
	if coordinator.deps.Now == nil {
		return time.Now().UTC()
	}
	return coordinator.deps.Now().UTC()
}

func (coordinator *RestoreTransactionCoordinator) writeJournal(ctx context.Context, journal restoreTransactionJournal) error {
	encoded, err := json.Marshal(journal)
	if err != nil {
		return errors.Join(ErrRestoreJournalInvalid, err)
	}
	if len(encoded) == 0 || len(encoded) > maxRestoreJournalBytes {
		return ErrRestoreJournalInvalid
	}
	return coordinator.deps.Journal.WriteAtomicAndSync(ctx, encoded)
}

func validateRestoreActivationRequest(request RestoreActivationRequest) error {
	if validateRestoreActivationRequestFields(request) != nil || validateRestoreRetentionSelection(request) != nil {
		return ErrRestoreApprovalInvalid
	}
	return nil
}

func validateRestoreActivationRequestLegacy(request RestoreActivationRequest) error {
	if validateRestoreActivationRequestFields(request) != nil || request.RetentionPolicyID != "" ||
		request.RetentionPolicyVersion != 0 || request.RetentionChoice != "" || request.RetentionPolicySHA256 != "" {
		return ErrRestoreApprovalInvalid
	}
	return nil
}

func validateRestoreActivationRequestFields(request RestoreActivationRequest) error {
	if !restoreTokenPattern.MatchString(request.TransactionID) || !restoreTokenPattern.MatchString(request.VaultID) ||
		!restoreBackupIDPattern.MatchString(request.CandidateID) || !restoreBackupIDPattern.MatchString(request.BackupID) ||
		!restoreTokenPattern.MatchString(request.OwnerID) || !restoreTokenPattern.MatchString(request.ApprovalID) ||
		!isRestoreSHA256(request.BackupSHA256) || !isRestoreSHA256(request.ExpectedActiveSHA256) {
		return ErrRestoreApprovalInvalid
	}
	return nil
}

func validateRestoreVaultPair(request RestoreActivationRequest, prior RestoreVaultState, candidate RestoreCandidateState) error {
	if prior.VaultID != request.VaultID || prior.SHA256 != request.ExpectedActiveSHA256 ||
		candidate.VaultID != request.VaultID || candidate.BackupID != request.BackupID || candidate.SHA256 != request.BackupSHA256 ||
		!isRestoreSHA256(prior.SHA256) || !isRestoreSHA256(prior.KeyEnvelopeSHA256) ||
		!isRestoreSHA256(candidate.SHA256) || !isRestoreSHA256(candidate.KeyEnvelopeSHA256) {
		return ErrRestoreDigestMismatch
	}
	return nil
}

func validateFreshRestoreCheckpoint(checkpoint RestoreDeletionCheckpoint, validation restoreCheckpointValidation) error {
	issuedAt := checkpoint.IssuedAt.UTC()
	expiresAt := checkpoint.ExpiresAt.UTC()
	if checkpoint.AuthorityID != validation.ProviderID || checkpoint.VaultID != validation.Request.VaultID ||
		!restoreTokenPattern.MatchString(checkpoint.CheckpointID) || checkpoint.Sequence == 0 ||
		!isRestoreSHA256(checkpoint.VaultSHA256) || !isRestoreSHA256(checkpoint.SHA256) || !validRestoreProof(checkpoint.Proof) ||
		(checkpoint.SourceVaultSHA256 != "" && !isRestoreSHA256(checkpoint.SourceVaultSHA256)) ||
		checkpoint.SHA256 != RestoreDeletionCheckpointDigest(checkpoint) {
		return ErrRestoreCheckpointInvalid
	}
	if checkpoint.VaultSHA256 != validation.Request.BackupSHA256 {
		return ErrRestoreDigestMismatch
	}
	if checkpoint.Sequence < validation.Prior.DeletionSequence {
		return ErrRestoreCheckpointRollback
	}
	if issuedAt.After(validation.Now.Add(restoreClockSkew)) || !expiresAt.After(validation.Now) || !expiresAt.After(issuedAt) ||
		validation.Now.Sub(issuedAt) > restoreCheckpointMaxAge || expiresAt.Sub(issuedAt) > restoreCheckpointMaxLife {
		return ErrRestoreCheckpointStale
	}
	return nil
}

func validateRestoreApproval(approval RestoreOwnerApprovalReceipt, validation restoreApprovalValidation) error {
	consumedAt := approval.ConsumedAt.UTC()
	if !restoreTokenPattern.MatchString(approval.ReceiptID) || approval.ApprovalID != validation.Request.ApprovalID ||
		approval.OwnerID != validation.Request.OwnerID || approval.ActionSHA256 != validation.ActionSHA256 || approval.UseCount != 1 ||
		!validRestoreProof(approval.Proof) || consumedAt.Before(validation.Checkpoint.IssuedAt.UTC()) ||
		!consumedAt.Before(validation.Checkpoint.ExpiresAt.UTC()) || consumedAt.After(validation.Now.Add(restoreClockSkew)) {
		return ErrRestoreApprovalInvalid
	}
	return nil
}

func decodeRestoreJournal(encoded []byte) (restoreTransactionJournal, error) {
	if len(encoded) == 0 || len(encoded) > maxRestoreJournalBytes {
		return restoreTransactionJournal{}, ErrRestoreJournalInvalid
	}
	var journal restoreTransactionJournal
	if err := strictjson.Decode(encoded, &journal); err != nil {
		return restoreTransactionJournal{}, errors.Join(ErrRestoreJournalInvalid, err)
	}
	if err := validateRestoreJournalShape(journal); err != nil {
		return restoreTransactionJournal{}, errors.Join(ErrRestoreJournalInvalid, err)
	}
	return journal, nil
}

func validateRestoreJournalShape(journal restoreTransactionJournal) error {
	legacy := journal.Version == legacyRestoreJournalVersion
	if (!legacy && journal.Version != restoreJournalVersion) ||
		(journal.State != restoreJournalPrepared && journal.State != restoreJournalCommitted) ||
		(legacy && validateRestoreActivationRequestLegacy(journal.Request) != nil) ||
		(!legacy && validateRestoreActivationRequest(journal.Request) != nil) ||
		journal.Prior.VaultID != journal.Request.VaultID || !isRestoreSHA256(journal.Prior.SHA256) ||
		journal.Prior.SHA256 != journal.Request.ExpectedActiveSHA256 || !isRestoreSHA256(journal.Prior.KeyEnvelopeSHA256) ||
		(journal.Prior.BackupID != "" && !restoreBackupIDPattern.MatchString(journal.Prior.BackupID)) ||
		journal.Candidate.VaultID != journal.Request.VaultID || journal.Candidate.BackupID != journal.Request.BackupID ||
		journal.Candidate.SHA256 != journal.Request.BackupSHA256 || !isRestoreSHA256(journal.Candidate.KeyEnvelopeSHA256) ||
		journal.Checkpoint.VaultID != journal.Request.VaultID || !restoreTokenPattern.MatchString(journal.Checkpoint.AuthorityID) ||
		journal.Checkpoint.VaultSHA256 != journal.Candidate.SHA256 ||
		(journal.Checkpoint.SourceVaultSHA256 != "" && !isRestoreSHA256(journal.Checkpoint.SourceVaultSHA256)) ||
		!restoreTokenPattern.MatchString(journal.Checkpoint.CheckpointID) || journal.Checkpoint.Sequence == 0 ||
		journal.Checkpoint.Sequence < journal.Prior.DeletionSequence ||
		journal.Candidate.DeletionSequence != journal.Checkpoint.Sequence ||
		journal.Checkpoint.IssuedAt.IsZero() || journal.Checkpoint.ExpiresAt.IsZero() ||
		!journal.Checkpoint.ExpiresAt.After(journal.Checkpoint.IssuedAt) ||
		journal.Checkpoint.SHA256 != RestoreDeletionCheckpointDigest(journal.Checkpoint) ||
		!isRestoreSHA256(journal.Checkpoint.SHA256) || !validRestoreProof(journal.Checkpoint.Proof) {
		return ErrRestoreJournalInvalid
	}
	actionDigest := RestoreApprovalActionDigest(journal.Request, journal.Prior, journal.Candidate, journal.Checkpoint)
	if legacy {
		actionDigest = restoreApprovalActionDigestV3(journal.Request, journal.Prior, journal.Candidate, journal.Checkpoint)
	}
	if journal.ActionSHA256 != actionDigest || !isRestoreSHA256(journal.ActionSHA256) ||
		journal.Approval.ApprovalID != journal.Request.ApprovalID || journal.Approval.OwnerID != journal.Request.OwnerID ||
		journal.Approval.ActionSHA256 != journal.ActionSHA256 || journal.Approval.UseCount != 1 ||
		!restoreTokenPattern.MatchString(journal.Approval.ReceiptID) || !validRestoreProof(journal.Approval.Proof) ||
		journal.Approval.ConsumedAt.Before(journal.Checkpoint.IssuedAt) || !journal.Approval.ConsumedAt.Before(journal.Checkpoint.ExpiresAt) {
		return ErrRestoreJournalInvalid
	}
	return nil
}

func (coordinator *RestoreTransactionCoordinator) validateJournalProofs(ctx context.Context, journal restoreTransactionJournal) error {
	if coordinator.deps.Checkpoints.ProviderID() != journal.Checkpoint.AuthorityID {
		return ErrRestoreAuthorityUnavailable
	}
	if err := coordinator.deps.Checkpoints.VerifyCheckpoint(ctx, journal.Checkpoint); err != nil {
		return fmt.Errorf("verify journaled deletion checkpoint: %w", errors.Join(ErrRestoreCheckpointInvalid, err))
	}
	if err := coordinator.deps.Approvals.VerifyConsumedReceipt(ctx, journal.Approval); err != nil {
		return fmt.Errorf("verify journaled consumed owner approval: %w", errors.Join(ErrRestoreApprovalInvalid, err))
	}
	retentionRequest := journal.Request
	if journal.Version == legacyRestoreJournalVersion {
		retentionRequest.RetentionPolicyID = restoreRetentionPolicyID
		retentionRequest.RetentionPolicyVersion = restoreRetentionPolicyVersion
		retentionRequest.RetentionChoice = RestoreRetentionKeepDisplaced
		retentionRequest.RetentionPolicySHA256 = RestoreRetentionSelectionDigest(
			retentionRequest.RetentionPolicyID,
			retentionRequest.RetentionPolicyVersion,
			retentionRequest.RetentionChoice,
		)
	}
	if err := coordinator.deps.Retention.ValidateRestoreRetention(ctx, retentionRequest, journal.Prior, journal.Candidate); err != nil {
		return fmt.Errorf("revalidate journaled restore retention policy: %w", err)
	}
	return nil
}

func (coordinator *RestoreTransactionCoordinator) acquireCurrentCheckpointLease(ctx context.Context, journal restoreTransactionJournal) (func(), error) {
	_, lease, err := coordinator.currentCheckpointLease(ctx, journal)
	return lease, err
}

func (coordinator *RestoreTransactionCoordinator) currentCheckpointLease(
	ctx context.Context,
	journal restoreTransactionJournal,
) (RestoreDeletionCheckpoint, func(), error) {
	checkpoint, err := coordinator.deps.Checkpoints.FreshCheckpoint(ctx, journal.Request.VaultID)
	if err != nil {
		return RestoreDeletionCheckpoint{}, nil, fmt.Errorf("recheck independent deletion checkpoint during restore recovery: %w", errors.Join(ErrRestoreCheckpointChanged, err))
	}
	checkpointRequest := journal.Request
	exactCandidateDigest := checkpoint.VaultSHA256 == journal.Candidate.SHA256
	attestedDescendant := checkpoint.SourceVaultSHA256 == journal.Candidate.SHA256 && checkpoint.Sequence > journal.Checkpoint.Sequence
	if !exactCandidateDigest && !attestedDescendant {
		return RestoreDeletionCheckpoint{}, nil, ErrRestoreCheckpointChanged
	}
	if !exactCandidateDigest {
		checkpointRequest.BackupSHA256 = checkpoint.VaultSHA256
	}
	if err := validateFreshRestoreCheckpoint(checkpoint, restoreCheckpointValidation{
		ProviderID: coordinator.deps.Checkpoints.ProviderID(),
		Request:    checkpointRequest,
		Prior:      journal.Prior,
		Now:        coordinator.now(),
	}); err != nil {
		return RestoreDeletionCheckpoint{}, nil, fmt.Errorf("revalidate deletion checkpoint during restore recovery: %w", errors.Join(ErrRestoreCheckpointChanged, err))
	}
	if exactCandidateDigest {
		if checkpoint.CheckpointID != journal.Checkpoint.CheckpointID || checkpoint.Sequence != journal.Checkpoint.Sequence ||
			checkpoint.SHA256 != journal.Checkpoint.SHA256 {
			return RestoreDeletionCheckpoint{}, nil, ErrRestoreCheckpointChanged
		}
	} else {
		lineage, ok := coordinator.deps.Checkpoints.(RestoreCheckpointLineageAuthority)
		if !ok || lineage.VerifyCheckpointDescendant(ctx, journal.Checkpoint, checkpoint) != nil {
			return RestoreDeletionCheckpoint{}, nil, ErrRestoreCheckpointChanged
		}
	}
	if err := coordinator.deps.Checkpoints.VerifyCheckpoint(ctx, checkpoint); err != nil {
		return RestoreDeletionCheckpoint{}, nil, fmt.Errorf("verify current deletion checkpoint during restore recovery: %w", errors.Join(ErrRestoreCheckpointChanged, ErrRestoreCheckpointInvalid, err))
	}
	lease, err := coordinator.deps.Checkpoints.AcquireActivationLease(ctx, checkpoint)
	if err != nil {
		return RestoreDeletionCheckpoint{}, nil, fmt.Errorf("reserve current deletion checkpoint during restore recovery: %w", errors.Join(ErrRestoreCheckpointChanged, err))
	}
	if lease == nil {
		return RestoreDeletionCheckpoint{}, nil, ErrRestoreAuthorityUnavailable
	}
	return checkpoint, lease, nil
}

func validRestoreProof(value string) bool {
	return strings.TrimSpace(value) == value && value != "" && len(value) <= maxRestoreAuthorityProofLen
}

func isRestoreSHA256(value string) bool {
	if len(value) != sha256.Size*2 || strings.ToLower(value) != value {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}
