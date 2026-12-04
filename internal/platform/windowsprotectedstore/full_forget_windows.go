//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
	"golang.org/x/sys/windows"
)

const (
	fullForgetRecordVersion           = 3
	legacyFullForgetRecordVersion     = 2
	fullForgetMaxReconciliationProofs = 32
	fullForgetScope                   = "one-active-continuity-item-and-all-bhg-managed-backup-and-retained-generation-copies"
)

var (
	ErrFullForgetInvalid                       = errors.New("full-forget operation is invalid")
	ErrFullForgetJournalReverificationRequired = errors.New("legacy full-forget journal requires owner review and inventory reverification before storage can resume")
	ErrFullForgetInventoryIncomplete           = errors.New("full-forget requires a complete verified managed-backup inventory")
	ErrFullForgetApproval                      = errors.New("exact owner confirmation for full-forget is unavailable or invalid")
	ErrFullForgetConflict                      = errors.New("full-forget target or managed backup scope changed")
)

// FullForgetBackupRef identifies one exact managed backup and its published
// receipt. A concrete SQLCipher adapter must preserve this lineage when it
// rewrites a backup on a staged copy; removing the whole backup is outside this
// interface's semantics.
type FullForgetBackupRef struct {
	BackupID      string    `json:"backup_id"`
	CreatedAt     time.Time `json:"created_at"`
	SizeBytes     int64     `json:"size_bytes"`
	SHA256        string    `json:"sha256"`
	ReceiptID     string    `json:"receipt_id"`
	ReceiptSHA256 string    `json:"receipt_sha256"`
	EngineVersion string    `json:"engine_version"`
}

// FullForgetItemObservation contains only an item identity, version and digest.
// The item body is never persisted in the operation record or receipt.
type FullForgetItemObservation struct {
	Present bool   `json:"present"`
	Version int    `json:"version,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
}

// FullForgetBackupObservation reports the exact backup and whether the target
// item is present in it. A missing or unreadable backup must make the inventory
// incomplete; it must not be represented as an absent target.
type FullForgetBackupObservation struct {
	Backup     FullForgetBackupRef       `json:"backup"`
	TargetItem FullForgetItemObservation `json:"target_item"`
}

// FullForgetGenerationRef identifies one retained immutable restore
// generation. It contains only the generation metadata and digests needed to
// bind owner review; database contents and keys are never persisted here.
type FullForgetGenerationRef struct {
	SlotID            string `json:"slot_id"`
	GenerationID      string `json:"generation_id"`
	VaultID           string `json:"vault_id"`
	BackupID          string `json:"backup_id,omitempty"`
	DatabaseSHA256    string `json:"database_sha256"`
	KeyEnvelopeSHA256 string `json:"key_envelope_sha256"`
	DeletionSequence  uint64 `json:"deletion_sequence"`
	DatabaseBytes     int64  `json:"database_bytes"`
	KeyEnvelopeBytes  int64  `json:"key_envelope_bytes"`
}

// FullForgetGenerationObservation reports whether the target item is present
// in one exact retained generation. Every referenced generation must be
// readable and verified for the inventory to be complete.
type FullForgetGenerationObservation struct {
	Generation FullForgetGenerationRef   `json:"generation"`
	TargetItem FullForgetItemObservation `json:"target_item"`
}

// FullForgetStorageSnapshot is the read-only scope used for owner review and
// final readback. InventoryComplete must be false for any missing, unreadable,
// corrupt, pending, or otherwise unknown managed storage copy.
type FullForgetStorageSnapshot struct {
	StoreID             string                            `json:"store_id"`
	StoreRevision       uint64                            `json:"store_revision"`
	ActiveItem          FullForgetItemObservation         `json:"active_item"`
	InventoryComplete   bool                              `json:"inventory_complete"`
	InventoryIssue      string                            `json:"inventory_issue,omitempty"`
	Backups             []FullForgetBackupObservation     `json:"backups"`
	RetainedGenerations []FullForgetGenerationObservation `json:"retained_generations"`
}

// FullForgetStorage is the required storage seam. Implementations must mutate
// only the selected active item and that item's copies in each exact backup.
// Backup rewrites must occur on a staged SQLCipher copy, preserve unrelated
// rows and receipt lineage, verify the resulting snapshot and inventory, then
// atomically replace the original. All methods must be idempotently
// reconcilable after interruption by operation ID.
type FullForgetStorage interface {
	InspectFullForget(context.Context, string) (FullForgetStorageSnapshot, error)
	RemoveActiveFullForgetItem(context.Context, FullForgetReview) (FullForgetActiveResult, error)
	RecoverFullForgetStages(context.Context, string) error
	EnsureFullForgetBackupTargetAbsent(context.Context, string, FullForgetBackupRef, string, string) (FullForgetBackupRewriteResult, error)
}

// FullForgetOwnerApprovalAuthority consumes one approval bound to the owner
// session and exact action digest. Production qualification and composition of
// such an authority remain separate gates.
type FullForgetOwnerApprovalAuthority interface {
	ConsumeExactFullForgetApproval(context.Context, string, string, string) error
}

type FullForgetActiveResult struct {
	StoreID                      string `json:"store_id"`
	StoreRevision                uint64 `json:"store_revision"`
	TargetAbsent                 bool   `json:"target_absent"`
	ReadbackVerified             bool   `json:"readback_verified"`
	RetainedGenerationsReviewed  int    `json:"retained_generations_reviewed"`
	RetainedGenerationsRewritten int    `json:"retained_generations_rewritten"`
}

type FullForgetBackupRewriteResult struct {
	Backup           FullForgetBackupRef `json:"backup"`
	TargetAbsent     bool                `json:"target_absent"`
	ReadbackVerified bool                `json:"readback_verified"`
	ReceiptLineageID string              `json:"receipt_lineage_id"`
}

// FullForgetReview binds one owner confirmation to the exact active store
// revision, target item digest, and complete managed-backup inventory.
type FullForgetReview struct {
	OperationID                   string `json:"operation_id"`
	OwnerSessionSHA256            string `json:"owner_session_sha256"`
	StoreID                       string `json:"store_id"`
	StoreRevision                 uint64 `json:"store_revision"`
	ItemID                        string `json:"item_id"`
	ItemVersion                   int    `json:"item_version"`
	ItemSHA256                    string `json:"item_sha256"`
	InventorySHA256               string `json:"inventory_sha256"`
	BackupCount                   int    `json:"backup_count"`
	RetainedGenerationCount       int    `json:"retained_generation_count"`
	RetainedGenerationTargetCount int    `json:"retained_generation_target_count"`
	ActionSHA256                  string `json:"action_sha256"`
	Scope                         string `json:"scope"`
}

type FullForgetConfirmation struct {
	Review             FullForgetReview `json:"review"`
	OwnerSessionID     string           `json:"owner_session_id"`
	OwnerBindingSHA256 string           `json:"owner_binding_sha256,omitempty"`
	ApprovalID         string           `json:"approval_id"`
	ConfirmExactScope  bool             `json:"confirm_exact_scope"`
}

// FullForgetOperationStatus is a redacted snapshot of one durable operation.
// An incomplete state has no receipt; a complete state includes the verified
// receipt. Reading status never resumes or mutates the operation.
type FullForgetOperationStatus struct {
	State              string                       `json:"state"`
	Review             FullForgetReview             `json:"review"`
	Receipt            *FullForgetCompletionReceipt `json:"receipt,omitempty"`
	OwnerBindingSHA256 string                       `json:"-"`
}

// FullForgetCompletionReceipt is a stable, secret-free report of the exact
// logical removal verified in the active store and BHG-managed backup copies.
// It does not claim secure erasure, rollback protection, or removal of external
// copies, and it does not qualify an independent freshness authority.
type FullForgetCompletionReceipt struct {
	Version                                 int       `json:"version"`
	OperationID                             string    `json:"operation_id"`
	Scope                                   string    `json:"scope"`
	StoreID                                 string    `json:"store_id"`
	StoreRevisionBefore                     uint64    `json:"store_revision_before"`
	StoreRevisionAfter                      uint64    `json:"store_revision_after"`
	ItemID                                  string    `json:"item_id"`
	ItemSHA256                              string    `json:"item_sha256"`
	InventorySHA256Before                   string    `json:"inventory_sha256_before"`
	InventorySHA256After                    string    `json:"inventory_sha256_after"`
	BackupCopiesReviewed                    int       `json:"backup_copies_reviewed"`
	BackupCopiesRewritten                   int       `json:"backup_copies_rewritten"`
	RetainedGenerationsReviewed             int       `json:"retained_generations_reviewed"`
	RetainedGenerationsRewritten            int       `json:"retained_generations_rewritten"`
	ActiveItemAbsent                        bool      `json:"active_item_absent"`
	TargetAbsentFromEveryBackup             bool      `json:"target_absent_from_every_backup"`
	TargetAbsentFromEveryRetainedGeneration bool      `json:"target_absent_from_every_retained_generation"`
	InventoryComplete                       bool      `json:"inventory_complete"`
	ExternalCopiesAffected                  bool      `json:"external_copies_affected"`
	SecureErasure                           bool      `json:"secure_erasure"`
	RollbackProtection                      bool      `json:"rollback_protection"`
	IndependentFreshnessQualified           bool      `json:"independent_freshness_qualified"`
	CompletedAt                             time.Time `json:"completed_at"`
	ReceiptSHA256                           string    `json:"receipt_sha256"`
}

type fullForgetBackupProgress struct {
	Original         FullForgetBackupRef `json:"original"`
	Current          FullForgetBackupRef `json:"current"`
	TargetWasPresent bool                `json:"target_was_present"`
	TargetAbsent     bool                `json:"target_absent"`
	ReadbackVerified bool                `json:"readback_verified"`
	ReceiptLineageID string              `json:"receipt_lineage_id,omitempty"`
}

type fullForgetOperationRecord struct {
	Version            int              `json:"version"`
	State              string           `json:"state"`
	Review             FullForgetReview `json:"review"`
	ApprovalID         string           `json:"approval_id"`
	OwnerBindingSHA256 string           `json:"owner_binding_sha256,omitempty"`
	// OwnerActionEvidence is redacted audit metadata retained with the durable
	// journal commit; it is never reconstructed into a reusable owner proof.
	OwnerActionEvidence          *authority.VerifiedActionEvidence  `json:"owner_action_evidence,omitempty"`
	ReconciliationActionEvidence []authority.VerifiedActionEvidence `json:"reconciliation_action_evidence,omitempty"`
	ActiveRemoved                bool                               `json:"active_removed"`
	ActiveRevisionAfter          uint64                             `json:"active_revision_after,omitempty"`
	Backups                      []fullForgetBackupProgress         `json:"backups"`
	RetainedGenerationsReviewed  int                                `json:"retained_generations_reviewed"`
	RetainedGenerationsRewritten int                                `json:"retained_generations_rewritten"`
	InventorySHA256After         string                             `json:"inventory_sha256_after,omitempty"`
	CompletedAt                  time.Time                          `json:"completed_at,omitempty"`
	ReceiptSHA256                string                             `json:"receipt_sha256,omitempty"`
	IntegritySHA256              string                             `json:"integrity_sha256"`
}

type fullForgetCoordinator struct {
	storage             FullForgetStorage
	approvals           FullForgetOwnerApprovalAuthority
	journal             *fileRestoreJournalOperations
	requireLocalService bool
	proofApproval       bool
	now                 func() time.Time
	fault               func(string) error
}

func newFullForgetCoordinator(storage FullForgetStorage, approvals FullForgetOwnerApprovalAuthority, journal *fileRestoreJournalOperations, requireLocalService bool) (*fullForgetCoordinator, error) {
	if storage == nil || isNilRestoreDependency(approvals) || journal == nil || journal.root == "" {
		return nil, ErrFullForgetInvalid
	}
	return &fullForgetCoordinator{storage: storage, approvals: approvals, journal: journal, requireLocalService: requireLocalService, now: time.Now}, nil
}

func newProofBackedFullForgetCoordinator(storage FullForgetStorage, journal *fileRestoreJournalOperations, requireLocalService bool) (*fullForgetCoordinator, error) {
	if storage == nil || journal == nil || journal.root == "" {
		return nil, ErrFullForgetInvalid
	}
	return &fullForgetCoordinator{
		storage: storage, journal: journal, requireLocalService: requireLocalService,
		proofApproval: true, now: time.Now,
	}, nil
}

func (coordinator *fullForgetCoordinator) Review(ctx context.Context, operationID, ownerSessionID, itemID string) (FullForgetReview, error) {
	if err := coordinator.validate(ctx); err != nil {
		return FullForgetReview{}, err
	}
	if !validLocalBackupID(operationID) || !validFullForgetOwnerValue(ownerSessionID) || !validFullForgetOwnerValue(itemID) {
		return FullForgetReview{}, ErrFullForgetInvalid
	}
	release, err := coordinator.journal.acquireSharedLease(ctx)
	if err != nil {
		return FullForgetReview{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	if err := requireNoPendingFullForget(ctx, coordinator.journal.root); err != nil {
		return FullForgetReview{}, err
	}
	snapshot, err := coordinator.storage.InspectFullForget(ctx, itemID)
	if err != nil {
		return FullForgetReview{}, err
	}
	return buildFullForgetReview(operationID, ownerSessionID, itemID, snapshot)
}

func (coordinator *fullForgetCoordinator) Confirm(ctx context.Context, confirmation FullForgetConfirmation) (FullForgetCompletionReceipt, error) {
	if coordinator == nil || isNilRestoreDependency(coordinator.approvals) {
		return FullForgetCompletionReceipt{}, ErrFullForgetApproval
	}
	return coordinator.confirm(ctx, confirmation, nil)
}

func (coordinator *fullForgetCoordinator) ConfirmOwnerActionProof(
	ctx context.Context,
	ownerSessionID string,
	ownerBindingSHA256 string,
	review FullForgetReview,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) (FullForgetCompletionReceipt, error) {
	if coordinator == nil || !coordinator.proofApproval || !validFullForgetOwnerValue(ownerSessionID) || !isLocalBackupSHA256(ownerBindingSHA256) ||
		!validFullForgetReview(review) || fullForgetOwnerSessionDigest(ownerSessionID) != review.OwnerSessionSHA256 ||
		action != fullForgetOwnerAction(review) || !coordinator.validFreshOwnerActionProof(review, action, proof) {
		return FullForgetCompletionReceipt{}, ErrFullForgetApproval
	}
	evidence := proof.Evidence()
	if !validFullForgetOwnerActionEvidence(review, &evidence) {
		return FullForgetCompletionReceipt{}, ErrFullForgetApproval
	}
	approvalID, err := newFullForgetApprovalID()
	if err != nil {
		return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetApproval, err)
	}
	confirmation := FullForgetConfirmation{
		Review: review, OwnerSessionID: ownerSessionID, OwnerBindingSHA256: ownerBindingSHA256,
		ApprovalID: approvalID, ConfirmExactScope: true,
	}
	return coordinator.confirm(ctx, confirmation, &evidence)
}

func (coordinator *fullForgetCoordinator) confirm(
	ctx context.Context,
	confirmation FullForgetConfirmation,
	ownerEvidence *authority.VerifiedActionEvidence,
) (FullForgetCompletionReceipt, error) {
	if err := coordinator.validate(ctx); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	if ownerEvidence != nil && !coordinator.proofApproval {
		return FullForgetCompletionReceipt{}, ErrFullForgetApproval
	}
	if !confirmation.ConfirmExactScope || !validFullForgetOwnerValue(confirmation.OwnerSessionID) ||
		ownerEvidence != nil && !isLocalBackupSHA256(confirmation.OwnerBindingSHA256) ||
		fullForgetOwnerSessionDigest(confirmation.OwnerSessionID) != confirmation.Review.OwnerSessionSHA256 ||
		!validFullForgetOwnerValue(confirmation.ApprovalID) ||
		!validFullForgetReview(confirmation.Review) {
		return FullForgetCompletionReceipt{}, ErrFullForgetInvalid
	}
	release, err := coordinator.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return FullForgetCompletionReceipt{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	if err := recoverFullForgetStage(ctx, coordinator.journal.root); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	prior, exists, err := readFullForgetOperationRecord(ctx, coordinator.journal.root, true)
	if err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	if exists && prior.State != "complete" {
		if prior.Review.OperationID != confirmation.Review.OperationID {
			return FullForgetCompletionReceipt{}, ErrFullForgetPending
		}
		if !sameFullForgetReview(prior.Review, confirmation.Review) {
			return FullForgetCompletionReceipt{}, ErrFullForgetConflict
		}
		if ownerEvidence != nil {
			if prior.OwnerBindingSHA256 != confirmation.OwnerBindingSHA256 || prior.OwnerActionEvidence == nil || *prior.OwnerActionEvidence != *ownerEvidence {
				return FullForgetCompletionReceipt{}, ErrFullForgetApproval
			}
		} else if prior.ApprovalID != confirmation.ApprovalID {
			return FullForgetCompletionReceipt{}, ErrFullForgetPending
		}
		return coordinator.resumeLocked(ctx, prior)
	}
	if exists && prior.State == "complete" && prior.Review.OperationID == confirmation.Review.OperationID {
		if !sameFullForgetReview(prior.Review, confirmation.Review) {
			return FullForgetCompletionReceipt{}, ErrFullForgetConflict
		}
		if ownerEvidence != nil {
			if prior.OwnerBindingSHA256 != confirmation.OwnerBindingSHA256 || prior.OwnerActionEvidence == nil || *prior.OwnerActionEvidence != *ownerEvidence {
				return FullForgetCompletionReceipt{}, ErrFullForgetApproval
			}
		} else if prior.ApprovalID != confirmation.ApprovalID {
			return FullForgetCompletionReceipt{}, ErrFullForgetConflict
		}
		receipt, err := readFullForgetCompletionReceipt(ctx, coordinator.journal.root, confirmation.Review.OperationID)
		if err != nil || !fullForgetReceiptMatchesRecord(prior, receipt) {
			return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetJournalInvalid, err)
		}
		return receipt, nil
	}
	if err := requireNoPendingFullForget(ctx, coordinator.journal.root); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	snapshot, err := coordinator.storage.InspectFullForget(ctx, confirmation.Review.ItemID)
	if err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	current, err := buildFullForgetReview(confirmation.Review.OperationID, confirmation.OwnerSessionID, confirmation.Review.ItemID, snapshot)
	if err != nil || !sameFullForgetReview(current, confirmation.Review) {
		return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetConflict, err)
	}
	if ownerEvidence != nil && (coordinator.now == nil || !coordinator.now().Before(ownerEvidence.ExpiresAt)) {
		return FullForgetCompletionReceipt{}, ErrFullForgetApproval
	}
	if ownerEvidence == nil {
		if isNilRestoreDependency(coordinator.approvals) {
			return FullForgetCompletionReceipt{}, ErrFullForgetApproval
		}
		if err := coordinator.approvals.ConsumeExactFullForgetApproval(ctx, confirmation.OwnerSessionID, confirmation.ApprovalID, confirmation.Review.ActionSHA256); err != nil {
			return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetApproval, err)
		}
	} else if !validFullForgetOwnerActionEvidence(confirmation.Review, ownerEvidence) {
		return FullForgetCompletionReceipt{}, ErrFullForgetApproval
	}
	record := fullForgetOperationRecord{
		Version: fullForgetRecordVersion, State: "prepared", Review: confirmation.Review, ApprovalID: confirmation.ApprovalID,
		OwnerBindingSHA256:           confirmation.OwnerBindingSHA256,
		OwnerActionEvidence:          ownerEvidence,
		Backups:                      make([]fullForgetBackupProgress, len(snapshot.Backups)),
		RetainedGenerationsReviewed:  len(snapshot.RetainedGenerations),
		RetainedGenerationsRewritten: countFullForgetTargetGenerations(snapshot.RetainedGenerations),
	}
	for index, observed := range snapshot.Backups {
		record.Backups[index] = fullForgetBackupProgress{
			Original: observed.Backup, Current: observed.Backup, TargetWasPresent: observed.TargetItem.Present,
			TargetAbsent: !observed.TargetItem.Present, ReadbackVerified: !observed.TargetItem.Present,
		}
		if !observed.TargetItem.Present {
			record.Backups[index].ReceiptLineageID = observed.Backup.ReceiptID
		}
	}
	if err := writeFullForgetOperationRecord(ctx, coordinator.journal.root, record); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	if coordinator.fault != nil {
		if err := coordinator.fault("after-prepared"); err != nil {
			return FullForgetCompletionReceipt{}, err
		}
	}
	return coordinator.resumeLocked(ctx, record)
}

func (coordinator *fullForgetCoordinator) Resume(ctx context.Context, operationID string) (FullForgetCompletionReceipt, error) {
	if err := coordinator.validate(ctx); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	if !validLocalBackupID(operationID) {
		return FullForgetCompletionReceipt{}, ErrFullForgetInvalid
	}
	release, err := coordinator.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return FullForgetCompletionReceipt{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	if err := recoverFullForgetStage(ctx, coordinator.journal.root); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	record, exists, err := readFullForgetOperationRecord(ctx, coordinator.journal.root, true)
	if err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	if !exists || record.Review.OperationID != operationID {
		return FullForgetCompletionReceipt{}, ErrFullForgetInvalid
	}
	if record.State == "complete" {
		receipt, err := readFullForgetCompletionReceipt(ctx, coordinator.journal.root, operationID)
		if err != nil || !fullForgetReceiptMatchesRecord(record, receipt) {
			return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetJournalInvalid, err)
		}
		return receipt, nil
	}
	return coordinator.resumeLocked(ctx, record)
}

// OperationStatus discovers the current journal record for the stable BHG
// owner binding when operationID is empty, or requires an exact operation-ID
// match when one is supplied. It never resumes an operation or changes storage.
func (coordinator *fullForgetCoordinator) OperationStatus(ctx context.Context, ownerBindingSHA256, operationID string) (FullForgetOperationStatus, error) {
	if err := coordinator.validate(ctx); err != nil {
		return FullForgetOperationStatus{}, err
	}
	if !isLocalBackupSHA256(ownerBindingSHA256) || (operationID != "" && !validLocalBackupID(operationID)) {
		return FullForgetOperationStatus{}, ErrFullForgetApproval
	}
	release, err := coordinator.journal.acquireSharedLease(ctx)
	if err != nil {
		return FullForgetOperationStatus{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	record, exists, err := readFullForgetOperationRecord(ctx, coordinator.journal.root, true)
	if err != nil {
		return FullForgetOperationStatus{}, err
	}
	stageExists, err := restoreJournalPathExists(fullForgetStagePath(coordinator.journal.root))
	if err != nil {
		return FullForgetOperationStatus{}, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	state := ""
	if stageExists {
		stage, err := readFullForgetRecordFile(ctx, fullForgetStagePath(coordinator.journal.root))
		if err != nil {
			return FullForgetOperationStatus{}, err
		}
		if err := validateFullForgetRecordTransition(record, exists, stage); err != nil {
			return FullForgetOperationStatus{}, errors.Join(ErrFullForgetJournalInvalid, err)
		}
		record = stage
		state = "journal-recovery-pending"
	} else if !exists {
		return FullForgetOperationStatus{}, ErrFullForgetInvalid
	}
	if record.OwnerBindingSHA256 == "" || record.OwnerBindingSHA256 != ownerBindingSHA256 ||
		(operationID != "" && record.Review.OperationID != operationID) {
		return FullForgetOperationStatus{}, ErrFullForgetApproval
	}
	if state == "" {
		state = record.State
	}
	status := FullForgetOperationStatus{State: state, Review: record.Review, OwnerBindingSHA256: record.OwnerBindingSHA256}
	if !stageExists && record.State == "complete" {
		receipt, err := readFullForgetCompletionReceipt(ctx, coordinator.journal.root, record.Review.OperationID)
		if err != nil || !fullForgetReceiptMatchesRecord(record, receipt) {
			return FullForgetOperationStatus{}, errors.Join(ErrFullForgetJournalInvalid, err)
		}
		status.Receipt = &receipt
	}
	return status, nil
}

// Reconcile persists fresh, exact-scope owner proof before resuming the exact
// journaled operation. The journaled evidence is audit metadata; every
// reconciliation still requires a new in-memory proof from the owner ceremony.
func (coordinator *fullForgetCoordinator) Reconcile(
	ctx context.Context,
	ownerBindingSHA256 string,
	operationID string,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) (FullForgetCompletionReceipt, error) {
	if coordinator == nil || !coordinator.proofApproval || !isLocalBackupSHA256(ownerBindingSHA256) ||
		!validLocalBackupID(operationID) || !proof.Matches(action) {
		return FullForgetCompletionReceipt{}, ErrFullForgetApproval
	}
	if err := coordinator.validate(ctx); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	release, err := coordinator.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return FullForgetCompletionReceipt{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	if err := recoverFullForgetStage(ctx, coordinator.journal.root); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	record, exists, err := readFullForgetOperationRecord(ctx, coordinator.journal.root, true)
	if err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	if !exists || record.Review.OperationID != operationID || record.OwnerBindingSHA256 != ownerBindingSHA256 ||
		record.OwnerActionEvidence == nil || action != fullForgetOwnerAction(record.Review) ||
		!coordinator.validFreshOwnerActionProof(record.Review, action, proof) {
		return FullForgetCompletionReceipt{}, ErrFullForgetApproval
	}
	evidence := proof.Evidence()
	if !validFullForgetOwnerActionEvidence(record.Review, &evidence) ||
		fullForgetEvidenceChallengeUsed(record, evidence.ChallengeID) || len(record.ReconciliationActionEvidence) >= fullForgetMaxReconciliationProofs {
		return FullForgetCompletionReceipt{}, ErrFullForgetApproval
	}
	if record.State == "complete" {
		receipt, err := readFullForgetCompletionReceipt(ctx, coordinator.journal.root, operationID)
		if err != nil || !fullForgetReceiptMatchesRecord(record, receipt) {
			return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetJournalInvalid, err)
		}
		return receipt, nil
	}
	record.ReconciliationActionEvidence = append(record.ReconciliationActionEvidence, evidence)
	if err := writeFullForgetOperationRecord(ctx, coordinator.journal.root, record); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	return coordinator.resumeLocked(ctx, record)
}

func (coordinator *fullForgetCoordinator) validFreshOwnerActionProof(
	review FullForgetReview,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) bool {
	if coordinator == nil || coordinator.now == nil || action != fullForgetOwnerAction(review) || !proof.Matches(action) {
		return false
	}
	now := coordinator.now().UTC()
	verifiedAt := proof.VerifiedAt().UTC()
	expiresAt := proof.ExpiresAt().UTC()
	if now.IsZero() || verifiedAt.IsZero() || expiresAt.IsZero() || verifiedAt.After(now) || !now.Before(expiresAt) {
		return false
	}
	evidence := proof.Evidence()
	return validFullForgetOwnerActionEvidence(review, &evidence)
}

func fullForgetEvidenceChallengeUsed(record fullForgetOperationRecord, challengeID string) bool {
	if record.OwnerActionEvidence != nil && record.OwnerActionEvidence.ChallengeID == challengeID {
		return true
	}
	for _, evidence := range record.ReconciliationActionEvidence {
		if evidence.ChallengeID == challengeID {
			return true
		}
	}
	return false
}

func (coordinator *fullForgetCoordinator) resumeLocked(ctx context.Context, record fullForgetOperationRecord) (FullForgetCompletionReceipt, error) {
	if err := coordinator.storage.RecoverFullForgetStages(ctx, record.Review.OperationID); err != nil {
		return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetInventoryIncomplete, err)
	}
	if !record.ActiveRemoved {
		active, err := coordinator.storage.RemoveActiveFullForgetItem(ctx, record.Review)
		if err != nil || !active.ReadbackVerified || !active.TargetAbsent || active.StoreID != record.Review.StoreID ||
			active.StoreRevision <= record.Review.StoreRevision ||
			active.RetainedGenerationsReviewed != record.Review.RetainedGenerationCount ||
			active.RetainedGenerationsRewritten != record.Review.RetainedGenerationTargetCount {
			return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetConflict, err)
		}
		record.ActiveRemoved = true
		record.ActiveRevisionAfter = active.StoreRevision
		record.RetainedGenerationsReviewed = active.RetainedGenerationsReviewed
		record.RetainedGenerationsRewritten = active.RetainedGenerationsRewritten
		record.State = "active-removed"
		if err := writeFullForgetOperationRecord(ctx, coordinator.journal.root, record); err != nil {
			return FullForgetCompletionReceipt{}, err
		}
		if coordinator.fault != nil {
			if err := coordinator.fault("after-active-removed"); err != nil {
				return FullForgetCompletionReceipt{}, err
			}
		}
	}
	for index := range record.Backups {
		progress := &record.Backups[index]
		if progress.TargetAbsent && progress.ReadbackVerified {
			continue
		}
		rewritten, err := coordinator.storage.EnsureFullForgetBackupTargetAbsent(ctx, record.Review.OperationID,
			progress.Original, record.Review.ItemID, record.Review.ItemSHA256)
		if err != nil || !rewritten.TargetAbsent || !rewritten.ReadbackVerified || !validFullForgetBackupRef(rewritten.Backup) || rewritten.Backup.BackupID != progress.Original.BackupID ||
			rewritten.ReceiptLineageID != progress.Original.ReceiptID {
			return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetConflict, err)
		}
		progress.Current = rewritten.Backup
		progress.TargetAbsent = true
		progress.ReadbackVerified = true
		progress.ReceiptLineageID = rewritten.ReceiptLineageID
		record.State = "backups-rewriting"
		if err := writeFullForgetOperationRecord(ctx, coordinator.journal.root, record); err != nil {
			return FullForgetCompletionReceipt{}, err
		}
		if coordinator.fault != nil {
			if err := coordinator.fault("after-backup-rewrite"); err != nil {
				return FullForgetCompletionReceipt{}, err
			}
		}
	}
	final, err := coordinator.storage.InspectFullForget(ctx, record.Review.ItemID)
	if err != nil || !final.InventoryComplete || final.InventoryIssue != "" || final.StoreID != record.Review.StoreID ||
		final.StoreRevision != record.ActiveRevisionAfter || final.ActiveItem.Present || len(final.Backups) != len(record.Backups) ||
		len(final.RetainedGenerations) != record.Review.RetainedGenerationCount {
		return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetInventoryIncomplete, err)
	}
	if err := verifyFullForgetFinalBackups(record.Backups, final.Backups); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	if err := verifyFullForgetFinalGenerations(record.Review.RetainedGenerationCount, final.RetainedGenerations); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	afterDigest, err := fullForgetCompleteInventoryDigest(final.Backups, final.RetainedGenerations)
	if err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	completedAt := record.CompletedAt
	if completedAt.IsZero() {
		completedAt = coordinator.now().UTC().Round(0)
		if completedAt.IsZero() {
			return FullForgetCompletionReceipt{}, ErrFullForgetInvalid
		}
	}
	record.State = "verified"
	record.InventorySHA256After = afterDigest
	record.CompletedAt = completedAt
	if err := writeFullForgetOperationRecord(ctx, coordinator.journal.root, record); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	if coordinator.fault != nil {
		if err := coordinator.fault("after-verified"); err != nil {
			return FullForgetCompletionReceipt{}, err
		}
	}
	receipt := FullForgetCompletionReceipt{
		Version: fullForgetRecordVersion, OperationID: record.Review.OperationID, Scope: fullForgetScope,
		StoreID: record.Review.StoreID, StoreRevisionBefore: record.Review.StoreRevision,
		StoreRevisionAfter: record.ActiveRevisionAfter, ItemID: record.Review.ItemID,
		ItemSHA256: record.Review.ItemSHA256, InventorySHA256Before: record.Review.InventorySHA256,
		InventorySHA256After: afterDigest, BackupCopiesReviewed: len(record.Backups),
		BackupCopiesRewritten:        countFullForgetRewritten(record.Backups),
		RetainedGenerationsReviewed:  record.RetainedGenerationsReviewed,
		RetainedGenerationsRewritten: record.RetainedGenerationsRewritten,
		ActiveItemAbsent:             true, TargetAbsentFromEveryBackup: true,
		TargetAbsentFromEveryRetainedGeneration: true, InventoryComplete: true, ExternalCopiesAffected: false,
		SecureErasure: false, RollbackProtection: false, IndependentFreshnessQualified: false,
		CompletedAt: completedAt,
	}
	if err := writeFullForgetCompletionReceipt(ctx, coordinator.journal.root, receipt); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	receipt, err = readFullForgetCompletionReceipt(ctx, coordinator.journal.root, record.Review.OperationID)
	if err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	record.ReceiptSHA256 = receipt.ReceiptSHA256
	record.State = "complete"
	if err := writeFullForgetOperationRecord(ctx, coordinator.journal.root, record); err != nil {
		return FullForgetCompletionReceipt{}, err
	}
	return receipt, nil
}

func (coordinator *fullForgetCoordinator) validate(ctx context.Context) error {
	if coordinator == nil || coordinator.storage == nil ||
		(isNilRestoreDependency(coordinator.approvals) && !coordinator.proofApproval) || coordinator.journal == nil || ctx == nil {
		return ErrFullForgetInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if coordinator.requireLocalService {
		return requireLocalServiceIdentity()
	}
	return nil
}

func buildFullForgetReview(operationID, ownerSessionID, itemID string, snapshot FullForgetStorageSnapshot) (FullForgetReview, error) {
	if !validLocalBackupID(operationID) || !validFullForgetOwnerValue(ownerSessionID) || !validFullForgetOwnerValue(itemID) ||
		!validFullForgetStoreID(snapshot.StoreID) || snapshot.StoreRevision == 0 || !snapshot.InventoryComplete || snapshot.InventoryIssue != "" ||
		!snapshot.ActiveItem.Present || snapshot.ActiveItem.Version < 1 || !isLocalBackupSHA256(snapshot.ActiveItem.SHA256) {
		return FullForgetReview{}, ErrFullForgetInventoryIncomplete
	}
	inventoryDigest, err := fullForgetCompleteInventoryDigest(snapshot.Backups, snapshot.RetainedGenerations)
	if err != nil {
		return FullForgetReview{}, err
	}
	ownerDigest := fullForgetOwnerSessionDigest(ownerSessionID)
	review := FullForgetReview{
		OperationID: operationID, OwnerSessionSHA256: ownerDigest, StoreID: snapshot.StoreID,
		StoreRevision: snapshot.StoreRevision, ItemID: itemID, ItemVersion: snapshot.ActiveItem.Version,
		ItemSHA256: snapshot.ActiveItem.SHA256, InventorySHA256: inventoryDigest,
		BackupCount:                   len(snapshot.Backups),
		RetainedGenerationCount:       len(snapshot.RetainedGenerations),
		RetainedGenerationTargetCount: countFullForgetTargetGenerations(snapshot.RetainedGenerations),
		Scope:                         fullForgetScope,
	}
	review.ActionSHA256 = fullForgetActionDigest(review)
	if !validFullForgetReview(review) {
		return FullForgetReview{}, ErrFullForgetInvalid
	}
	return review, nil
}

func validFullForgetReview(review FullForgetReview) bool {
	return validLocalBackupID(review.OperationID) && isLocalBackupSHA256(review.OwnerSessionSHA256) &&
		validFullForgetStoreID(review.StoreID) && review.StoreRevision > 0 && validFullForgetOwnerValue(review.ItemID) &&
		review.ItemVersion > 0 && isLocalBackupSHA256(review.ItemSHA256) && isLocalBackupSHA256(review.InventorySHA256) &&
		review.BackupCount >= 0 && review.BackupCount <= maxLocalBackupCount &&
		review.RetainedGenerationCount >= 0 && review.RetainedGenerationCount <= maxRestoreExchangeCandidates &&
		review.RetainedGenerationTargetCount >= 0 && review.RetainedGenerationTargetCount <= review.RetainedGenerationCount && review.Scope == fullForgetScope &&
		isLocalBackupSHA256(review.ActionSHA256) && review.ActionSHA256 == fullForgetActionDigest(review)
}

func sameFullForgetReview(left, right FullForgetReview) bool {
	return left == right
}

func fullForgetActionDigest(review FullForgetReview) string {
	canonical := struct {
		Version                       int    `json:"version"`
		OperationID                   string `json:"operation_id"`
		OwnerSessionSHA256            string `json:"owner_session_sha256"`
		StoreID                       string `json:"store_id"`
		StoreRevision                 uint64 `json:"store_revision"`
		ItemID                        string `json:"item_id"`
		ItemVersion                   int    `json:"item_version"`
		ItemSHA256                    string `json:"item_sha256"`
		InventorySHA256               string `json:"inventory_sha256"`
		BackupCount                   int    `json:"backup_count"`
		RetainedGenerationCount       int    `json:"retained_generation_count"`
		RetainedGenerationTargetCount int    `json:"retained_generation_target_count"`
		Scope                         string `json:"scope"`
	}{
		Version: fullForgetRecordVersion, OperationID: review.OperationID,
		OwnerSessionSHA256: review.OwnerSessionSHA256, StoreID: review.StoreID,
		StoreRevision: review.StoreRevision, ItemID: review.ItemID, ItemVersion: review.ItemVersion,
		ItemSHA256: review.ItemSHA256, InventorySHA256: review.InventorySHA256,
		BackupCount: review.BackupCount, RetainedGenerationCount: review.RetainedGenerationCount,
		RetainedGenerationTargetCount: review.RetainedGenerationTargetCount, Scope: review.Scope,
	}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func fullForgetInventoryDigest(backups []FullForgetBackupObservation) (string, error) {
	copyOf := append([]FullForgetBackupObservation(nil), backups...)
	sort.Slice(copyOf, func(i, j int) bool { return copyOf[i].Backup.BackupID < copyOf[j].Backup.BackupID })
	seen := make(map[string]bool, len(copyOf))
	for _, backup := range copyOf {
		if !validFullForgetBackupRef(backup.Backup) || seen[backup.Backup.BackupID] ||
			(backup.TargetItem.Present && (backup.TargetItem.Version < 1 || !isLocalBackupSHA256(backup.TargetItem.SHA256))) ||
			(!backup.TargetItem.Present && (backup.TargetItem.Version != 0 || backup.TargetItem.SHA256 != "")) {
			return "", ErrFullForgetInventoryIncomplete
		}
		seen[backup.Backup.BackupID] = true
	}
	encoded, err := json.Marshal(copyOf)
	if err != nil {
		return "", fmt.Errorf("encode verified full-forget inventory binding: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func fullForgetCompleteInventoryDigest(
	backups []FullForgetBackupObservation,
	retained []FullForgetGenerationObservation,
) (string, error) {
	if _, err := fullForgetInventoryDigest(backups); err != nil {
		return "", err
	}
	backupsCopy := append([]FullForgetBackupObservation(nil), backups...)
	retainedCopy := append([]FullForgetGenerationObservation(nil), retained...)
	sort.Slice(backupsCopy, func(i, j int) bool { return backupsCopy[i].Backup.BackupID < backupsCopy[j].Backup.BackupID })
	sort.Slice(retainedCopy, func(i, j int) bool {
		return retainedCopy[i].Generation.SlotID < retainedCopy[j].Generation.SlotID
	})
	seenSlots := make(map[string]bool, len(retainedCopy))
	seenIDs := make(map[string]bool, len(retainedCopy))
	for _, observed := range retainedCopy {
		generation := observed.Generation
		if !validFullForgetGenerationRef(generation) || seenSlots[generation.SlotID] || seenIDs[generation.GenerationID] ||
			(observed.TargetItem.Present && (observed.TargetItem.Version < 1 || !isLocalBackupSHA256(observed.TargetItem.SHA256))) ||
			(!observed.TargetItem.Present && (observed.TargetItem.Version != 0 || observed.TargetItem.SHA256 != "")) {
			return "", ErrFullForgetInventoryIncomplete
		}
		seenSlots[generation.SlotID] = true
		seenIDs[generation.GenerationID] = true
	}
	encoded, err := json.Marshal(struct {
		Backups             []FullForgetBackupObservation     `json:"backups"`
		RetainedGenerations []FullForgetGenerationObservation `json:"retained_generations"`
	}{Backups: backupsCopy, RetainedGenerations: retainedCopy})
	if err != nil {
		return "", fmt.Errorf("encode verified full-forget storage inventory binding: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func validFullForgetGenerationRef(generation FullForgetGenerationRef) bool {
	return validLocalBackupID(generation.SlotID) && validLocalBackupID(generation.GenerationID) &&
		validFullForgetOwnerValue(generation.VaultID) &&
		(generation.BackupID == "" || validLocalBackupID(generation.BackupID)) &&
		isLocalBackupSHA256(generation.DatabaseSHA256) && isLocalBackupSHA256(generation.KeyEnvelopeSHA256) &&
		generation.DatabaseBytes > 0 && generation.DatabaseBytes <= maxRestoreExchangeFileBytes &&
		generation.KeyEnvelopeBytes > 0 && generation.KeyEnvelopeBytes <= restoreExchangeKeyEnvelopeLimit
}

func countFullForgetTargetGenerations(generations []FullForgetGenerationObservation) int {
	count := 0
	for _, generation := range generations {
		if generation.TargetItem.Present {
			count++
		}
	}
	return count
}

func verifyFullForgetFinalGenerations(expectedCount int, actual []FullForgetGenerationObservation) error {
	if expectedCount < 0 || len(actual) != expectedCount {
		return ErrFullForgetInventoryIncomplete
	}
	if _, err := fullForgetCompleteInventoryDigest(nil, actual); err != nil {
		return err
	}
	for _, observed := range actual {
		if observed.TargetItem.Present {
			return ErrFullForgetInventoryIncomplete
		}
	}
	return nil
}

func validFullForgetBackupRef(ref FullForgetBackupRef) bool {
	return validLocalBackupID(ref.BackupID) && !ref.CreatedAt.IsZero() && ref.SizeBytes > 0 && ref.SizeBytes <= maxLocalBackupBytes &&
		isLocalBackupSHA256(ref.SHA256) && isLocalBackupSHA256(ref.ReceiptID) && isLocalBackupSHA256(ref.ReceiptSHA256) &&
		strings.TrimSpace(ref.EngineVersion) != ""
}

func isLocalBackupSHA256(value string) bool {
	return validArchiveSHA256(value)
}

func verifyFullForgetFinalBackups(expected []fullForgetBackupProgress, actual []FullForgetBackupObservation) error {
	if len(expected) != len(actual) {
		return ErrFullForgetInventoryIncomplete
	}
	byID := make(map[string]FullForgetBackupObservation, len(actual))
	for _, observed := range actual {
		if !validFullForgetBackupRef(observed.Backup) || observed.TargetItem.Present {
			return ErrFullForgetInventoryIncomplete
		}
		if _, duplicate := byID[observed.Backup.BackupID]; duplicate {
			return ErrFullForgetInventoryIncomplete
		}
		byID[observed.Backup.BackupID] = observed
	}
	for _, progress := range expected {
		observed, ok := byID[progress.Original.BackupID]
		if !ok || !progress.TargetAbsent || !progress.ReadbackVerified || observed.Backup != progress.Current {
			return ErrFullForgetInventoryIncomplete
		}
		delete(byID, progress.Original.BackupID)
	}
	if len(byID) != 0 {
		return ErrFullForgetInventoryIncomplete
	}
	return nil
}

func countFullForgetRewritten(backups []fullForgetBackupProgress) int {
	count := 0
	for _, backup := range backups {
		if backup.TargetWasPresent {
			count++
		}
	}
	return count
}

func validFullForgetOwnerValue(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && len(value) <= 256 && !strings.ContainsAny(value, "\x00\r\n")
}

func validFullForgetStoreID(value string) bool {
	return value != "" && len(value) <= 128 && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\x00\r\n")
}

func fullForgetOwnerSessionDigest(ownerSessionID string) string {
	digest := sha256.Sum256([]byte(ownerSessionID))
	return hex.EncodeToString(digest[:])
}

func fullForgetRecordPath(root string) string { return filepath.Join(root, fullForgetRecordName) }
func fullForgetStagePath(root string) string  { return filepath.Join(root, fullForgetStageName) }

func requireNoPendingFullForget(ctx context.Context, root string) error {
	if ctx == nil || root == "" {
		return ErrFullForgetJournalInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	record, exists, err := readFullForgetOperationRecord(ctx, root, false)
	if err != nil {
		return err
	}
	if exists && record.State != "complete" {
		return ErrFullForgetPending
	}
	if exists {
		receipt, err := readFullForgetCompletionReceipt(ctx, root, record.Review.OperationID)
		if err != nil || receipt.ReceiptSHA256 != record.ReceiptSHA256 || !fullForgetReceiptMatchesRecord(record, receipt) {
			return errors.Join(ErrFullForgetJournalInvalid, err)
		}
	}
	return nil
}

func (operations *fileRestoreJournalOperations) requireNoPendingFullForget(ctx context.Context) error {
	if operations == nil || operations.root == "" {
		return ErrFullForgetJournalInvalid
	}
	return requireNoPendingFullForget(ctx, operations.root)
}

func readFullForgetOperationRecord(ctx context.Context, root string, allowStage bool) (fullForgetOperationRecord, bool, error) {
	if ctx == nil || ctx.Err() != nil || strings.TrimSpace(root) != root || root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		if ctx != nil && ctx.Err() != nil {
			return fullForgetOperationRecord{}, false, ctx.Err()
		}
		return fullForgetOperationRecord{}, false, ErrFullForgetJournalInvalid
	}
	if err := verifyRestoreJournalDirectory(root); err != nil {
		return fullForgetOperationRecord{}, false, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	stageExists, err := restoreJournalPathExists(fullForgetStagePath(root))
	if err != nil || (stageExists && !allowStage) {
		return fullForgetOperationRecord{}, false, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	path := fullForgetRecordPath(root)
	file, info, err := openRestoreJournalFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return fullForgetOperationRecord{}, false, nil
	}
	if err != nil {
		return fullForgetOperationRecord{}, false, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	defer file.Close()
	if err := validateRestoreJournalFileInformation(info, false); err != nil {
		return fullForgetOperationRecord{}, false, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	size := restoreJournalFileSize(info)
	if size < 1 || size > maxRestoreJournalBytes {
		return fullForgetOperationRecord{}, false, ErrFullForgetJournalInvalid
	}
	encoded, err := io.ReadAll(io.LimitReader(file, maxRestoreJournalBytes+1))
	if err != nil || len(encoded) != int(size) || len(encoded) > maxRestoreJournalBytes {
		return fullForgetOperationRecord{}, false, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	var record fullForgetOperationRecord
	if err := strictjson.Decode(encoded, &record); err != nil {
		return fullForgetOperationRecord{}, false, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	if record.Version == legacyFullForgetRecordVersion {
		return fullForgetOperationRecord{}, false, ErrFullForgetJournalReverificationRequired
	}
	if !validFullForgetOperationRecord(record) {
		return fullForgetOperationRecord{}, false, ErrFullForgetJournalInvalid
	}
	return record, true, nil
}

func writeFullForgetOperationRecord(ctx context.Context, root string, next fullForgetOperationRecord) error {
	if ctx == nil || ctx.Err() != nil {
		if ctx != nil {
			return ctx.Err()
		}
		return ErrFullForgetJournalInvalid
	}
	if !validFullForgetOperationRecordWithoutIntegrity(next) {
		return ErrFullForgetJournalInvalid
	}
	previous, exists, err := readFullForgetOperationRecord(ctx, root, false)
	if err != nil {
		return err
	}
	if err := validateFullForgetRecordTransition(previous, exists, next); err != nil {
		return err
	}
	next.IntegritySHA256 = fullForgetRecordDigest(next)
	encoded, err := json.Marshal(next)
	if err != nil || len(encoded) == 0 || len(encoded) > maxRestoreJournalBytes {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	stagePath := fullForgetStagePath(root)
	if exists, err := restoreJournalPathExists(stagePath); err != nil || exists {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	if err := createRestoreJournalStage(ctx, stagePath, encoded); err != nil {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	if err := verifyRestoreJournalPath(stagePath, false); err != nil {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	if err := publishRestoreJournalStage(stagePath, fullForgetRecordPath(root), exists); err != nil {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	readback, readbackExists, err := readFullForgetOperationRecord(ctx, root, false)
	if err != nil || !readbackExists || !reflect.DeepEqual(readback, next) {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	return nil
}

func recoverFullForgetStage(ctx context.Context, root string) error {
	stageExists, err := restoreJournalPathExists(fullForgetStagePath(root))
	if err != nil {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	if !stageExists {
		return nil
	}
	stage, err := readFullForgetRecordFile(ctx, fullForgetStagePath(root))
	if err != nil {
		return err
	}
	previous, exists, err := readFullForgetOperationRecord(ctx, root, true)
	if err != nil {
		return err
	}
	if err := validateFullForgetRecordTransition(previous, exists, stage); err != nil {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	if err := publishRestoreJournalStage(fullForgetStagePath(root), fullForgetRecordPath(root), exists); err != nil {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	readback, readbackExists, err := readFullForgetOperationRecord(ctx, root, false)
	if err != nil || !readbackExists || !reflect.DeepEqual(readback, stage) {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	return nil
}

func readFullForgetRecordFile(ctx context.Context, path string) (fullForgetOperationRecord, error) {
	file, info, err := openRestoreJournalFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN)
	if err != nil {
		return fullForgetOperationRecord{}, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	defer file.Close()
	if err := validateRestoreJournalFileInformation(info, false); err != nil {
		return fullForgetOperationRecord{}, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	size := restoreJournalFileSize(info)
	if size < 1 || size > maxRestoreJournalBytes {
		return fullForgetOperationRecord{}, ErrFullForgetJournalInvalid
	}
	encoded, err := io.ReadAll(io.LimitReader(file, maxRestoreJournalBytes+1))
	if err != nil || len(encoded) != int(size) || len(encoded) > maxRestoreJournalBytes {
		return fullForgetOperationRecord{}, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	var record fullForgetOperationRecord
	if err := strictjson.Decode(encoded, &record); err != nil {
		return fullForgetOperationRecord{}, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	if record.Version == legacyFullForgetRecordVersion {
		return fullForgetOperationRecord{}, ErrFullForgetJournalReverificationRequired
	}
	if !validFullForgetOperationRecord(record) {
		return fullForgetOperationRecord{}, ErrFullForgetJournalInvalid
	}
	return record, nil
}

func validFullForgetOperationRecordWithoutIntegrity(record fullForgetOperationRecord) bool {
	if record.Version != fullForgetRecordVersion || !validFullForgetReview(record.Review) || !validFullForgetOwnerValue(record.ApprovalID) ||
		!validFullForgetOwnerActionEvidence(record.Review, record.OwnerActionEvidence) ||
		!validFullForgetReconciliationEvidence(record) ||
		(record.OwnerBindingSHA256 != "" && !isLocalBackupSHA256(record.OwnerBindingSHA256)) ||
		(record.OwnerActionEvidence != nil && !isLocalBackupSHA256(record.OwnerBindingSHA256)) ||
		len(record.Backups) != record.Review.BackupCount ||
		record.RetainedGenerationsReviewed != record.Review.RetainedGenerationCount ||
		record.RetainedGenerationsRewritten != record.Review.RetainedGenerationTargetCount || record.State == "" {
		return false
	}
	seen := make(map[string]bool, len(record.Backups))
	for _, progress := range record.Backups {
		if !validFullForgetBackupRef(progress.Original) || !validFullForgetBackupRef(progress.Current) ||
			progress.Original.BackupID != progress.Current.BackupID || seen[progress.Original.BackupID] ||
			!progress.Original.CreatedAt.Equal(progress.Current.CreatedAt) || progress.Original.EngineVersion != progress.Current.EngineVersion ||
			(progress.TargetAbsent && !progress.ReadbackVerified) || (!progress.TargetAbsent && progress.ReadbackVerified) ||
			(progress.TargetWasPresent && ((!progress.TargetAbsent && progress.ReceiptLineageID != "") ||
				(progress.TargetAbsent && (!progress.ReadbackVerified || progress.ReceiptLineageID != progress.Original.ReceiptID ||
					progress.Current.SHA256 == progress.Original.SHA256 || progress.Current.ReceiptID == progress.Original.ReceiptID ||
					progress.Current.ReceiptSHA256 == progress.Original.ReceiptSHA256)))) ||
			(!progress.TargetWasPresent && (progress.ReceiptLineageID != progress.Original.ReceiptID || progress.Current != progress.Original)) {
			return false
		}
		seen[progress.Original.BackupID] = true
	}
	if record.State != "prepared" && record.State != "active-removed" && record.State != "backups-rewriting" && record.State != "verified" && record.State != "complete" {
		return false
	}
	if record.State != "prepared" && (!record.ActiveRemoved || record.ActiveRevisionAfter <= record.Review.StoreRevision) {
		return false
	}
	if record.State == "verified" || record.State == "complete" {
		if record.CompletedAt.IsZero() || !isLocalBackupSHA256(record.InventorySHA256After) {
			return false
		}
		for _, progress := range record.Backups {
			if !progress.TargetAbsent || !progress.ReadbackVerified {
				return false
			}
		}
	}
	if record.State == "complete" && !isLocalBackupSHA256(record.ReceiptSHA256) {
		return false
	}
	if record.State != "complete" && record.ReceiptSHA256 != "" {
		return false
	}
	if record.State != "verified" && record.State != "complete" && record.InventorySHA256After != "" {
		return false
	}
	return true
}

func validFullForgetReconciliationEvidence(record fullForgetOperationRecord) bool {
	if len(record.ReconciliationActionEvidence) > fullForgetMaxReconciliationProofs ||
		(len(record.ReconciliationActionEvidence) > 0 && record.OwnerActionEvidence == nil) {
		return false
	}
	seen := make(map[string]struct{}, len(record.ReconciliationActionEvidence)+1)
	if record.OwnerActionEvidence != nil {
		seen[record.OwnerActionEvidence.ChallengeID] = struct{}{}
	}
	for index := range record.ReconciliationActionEvidence {
		evidence := &record.ReconciliationActionEvidence[index]
		if !validFullForgetOwnerActionEvidence(record.Review, evidence) {
			return false
		}
		if _, exists := seen[evidence.ChallengeID]; exists {
			return false
		}
		seen[evidence.ChallengeID] = struct{}{}
	}
	return true
}

func validFullForgetOperationRecord(record fullForgetOperationRecord) bool {
	return validFullForgetOperationRecordWithoutIntegrity(record) && isLocalBackupSHA256(record.IntegritySHA256) &&
		record.IntegritySHA256 == fullForgetRecordDigest(record)
}

func fullForgetRecordDigest(record fullForgetOperationRecord) string {
	record.IntegritySHA256 = ""
	encoded, err := json.Marshal(record)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func validateFullForgetRecordTransition(previous fullForgetOperationRecord, exists bool, next fullForgetOperationRecord) error {
	if !validFullForgetOperationRecordWithoutIntegrity(next) {
		return ErrFullForgetJournalInvalid
	}
	if !exists {
		if next.State != "prepared" || next.ActiveRemoved || next.ActiveRevisionAfter != 0 || len(next.ReconciliationActionEvidence) != 0 {
			return ErrFullForgetJournalInvalid
		}
		return nil
	}
	if !validFullForgetOperationRecord(previous) {
		return ErrFullForgetJournalInvalid
	}
	if previous.State == "complete" {
		if next.State != "prepared" || previous.Review.OperationID == next.Review.OperationID || len(next.ReconciliationActionEvidence) != 0 {
			return ErrFullForgetJournalInvalid
		}
		return nil
	}
	if previous.Review.ActionSHA256 != next.Review.ActionSHA256 || previous.ApprovalID != next.ApprovalID ||
		previous.OwnerBindingSHA256 != next.OwnerBindingSHA256 ||
		!reflect.DeepEqual(previous.OwnerActionEvidence, next.OwnerActionEvidence) ||
		!verifiedActionEvidencePrefix(previous.ReconciliationActionEvidence, next.ReconciliationActionEvidence) ||
		previous.Review.OperationID != next.Review.OperationID || previous.Review != next.Review ||
		previous.ActiveRemoved && !next.ActiveRemoved || previous.ActiveRemoved && previous.ActiveRevisionAfter != next.ActiveRevisionAfter ||
		len(previous.Backups) != len(next.Backups) {
		return ErrFullForgetJournalInvalid
	}
	previousRank, nextRank := fullForgetStateRank(previous.State), fullForgetStateRank(next.State)
	if nextRank < previousRank {
		return ErrFullForgetJournalInvalid
	}
	if next.State == "prepared" {
		if previous.State != "prepared" || !onlyFullForgetReconciliationEvidenceAdvanced(previous, next) {
			return ErrFullForgetJournalInvalid
		}
		return nil
	}
	for index, before := range previous.Backups {
		after := next.Backups[index]
		if before.Original != after.Original || before.TargetWasPresent != after.TargetWasPresent ||
			before.TargetAbsent && !after.TargetAbsent || before.ReadbackVerified && !after.ReadbackVerified {
			return ErrFullForgetJournalInvalid
		}
		if before.TargetAbsent && (before.Current != after.Current || before.ReceiptLineageID != after.ReceiptLineageID) {
			return ErrFullForgetJournalInvalid
		}
		if !before.TargetAbsent && !after.TargetAbsent && before.Current != after.Current {
			return ErrFullForgetJournalInvalid
		}
		if after.TargetWasPresent && after.TargetAbsent && (!after.ReadbackVerified || after.ReceiptLineageID != after.Original.ReceiptID) {
			return ErrFullForgetJournalInvalid
		}
		if !after.TargetWasPresent && (after.ReceiptLineageID != after.Original.ReceiptID || after.Current != after.Original) {
			return ErrFullForgetJournalInvalid
		}
	}
	if previous.CompletedAt.IsZero() && !next.CompletedAt.IsZero() && next.State != "verified" && next.State != "complete" {
		return ErrFullForgetJournalInvalid
	}
	if !previous.CompletedAt.IsZero() && previous.CompletedAt != next.CompletedAt {
		return ErrFullForgetJournalInvalid
	}
	if previous.InventorySHA256After == "" {
		if next.InventorySHA256After != "" && next.State != "verified" {
			return ErrFullForgetJournalInvalid
		}
	} else if previous.InventorySHA256After != next.InventorySHA256After {
		return ErrFullForgetJournalInvalid
	}
	return nil
}

func onlyFullForgetReconciliationEvidenceAdvanced(previous, next fullForgetOperationRecord) bool {
	if len(next.ReconciliationActionEvidence) <= len(previous.ReconciliationActionEvidence) ||
		!verifiedActionEvidencePrefix(previous.ReconciliationActionEvidence, next.ReconciliationActionEvidence) {
		return false
	}
	expected := previous
	expected.ReconciliationActionEvidence = append([]authority.VerifiedActionEvidence(nil), next.ReconciliationActionEvidence...)
	expected.IntegritySHA256 = next.IntegritySHA256
	return reflect.DeepEqual(expected, next)
}

func verifiedActionEvidencePrefix(previous, next []authority.VerifiedActionEvidence) bool {
	if len(next) < len(previous) || len(next) > fullForgetMaxReconciliationProofs {
		return false
	}
	for index := range previous {
		if previous[index] != next[index] {
			return false
		}
	}
	return true
}

func fullForgetStateRank(state string) int {
	switch state {
	case "prepared":
		return 0
	case "active-removed":
		return 1
	case "backups-rewriting":
		return 2
	case "verified":
		return 3
	case "complete":
		return 4
	default:
		return -1
	}
}

func writeFullForgetCompletionReceipt(ctx context.Context, root string, receipt FullForgetCompletionReceipt) error {
	if ctx == nil || ctx.Err() != nil {
		if ctx != nil {
			return ctx.Err()
		}
		return ErrFullForgetJournalInvalid
	}
	if !validFullForgetCompletionReceiptWithoutDigest(receipt) {
		return ErrFullForgetJournalInvalid
	}
	receipt.ReceiptSHA256 = fullForgetCompletionReceiptDigest(receipt)
	encoded, err := json.Marshal(receipt)
	if err != nil || len(encoded) == 0 || len(encoded) > maxRestoreJournalBytes {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	finalPath := fullForgetReceiptPath(root, receipt.OperationID)
	finalExists, err := restoreJournalPathExists(finalPath)
	if err != nil {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	if finalExists {
		readback, err := readFullForgetCompletionReceipt(ctx, root, receipt.OperationID)
		if err != nil || readback != receipt {
			return errors.Join(ErrFullForgetJournalInvalid, err)
		}
		return nil
	}
	stagePath := finalPath + ".tmp"
	stageExists, err := restoreJournalPathExists(stagePath)
	if err != nil {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	if stageExists {
		staged, err := readFullForgetCompletionReceiptFile(ctx, stagePath)
		if err != nil || staged != receipt {
			return errors.Join(ErrFullForgetJournalInvalid, err)
		}
	} else {
		if err := createRestoreJournalStage(ctx, stagePath, encoded); err != nil {
			return errors.Join(ErrFullForgetJournalInvalid, err)
		}
		if err := verifyRestoreJournalPath(stagePath, false); err != nil {
			return errors.Join(ErrFullForgetJournalInvalid, err)
		}
	}
	if err := publishRestoreJournalStage(stagePath, finalPath, false); err != nil {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	readback, err := readFullForgetCompletionReceipt(ctx, root, receipt.OperationID)
	if err != nil || readback != receipt {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	return nil
}

func readFullForgetCompletionReceipt(ctx context.Context, root, operationID string) (FullForgetCompletionReceipt, error) {
	if ctx == nil || !validLocalBackupID(operationID) || strings.TrimSpace(root) != root || root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return FullForgetCompletionReceipt{}, ErrFullForgetJournalInvalid
	}
	path := fullForgetReceiptPath(root, operationID)
	receipt, err := readFullForgetCompletionReceiptFile(ctx, path)
	if err != nil || receipt.OperationID != operationID {
		return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	return receipt, nil
}

func readFullForgetCompletionReceiptFile(ctx context.Context, path string) (FullForgetCompletionReceipt, error) {
	if ctx == nil || ctx.Err() != nil {
		if ctx != nil {
			return FullForgetCompletionReceipt{}, ctx.Err()
		}
		return FullForgetCompletionReceipt{}, ErrFullForgetJournalInvalid
	}
	file, info, err := openRestoreJournalFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN)
	if err != nil {
		return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	defer file.Close()
	if err := validateRestoreJournalFileInformation(info, false); err != nil {
		return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	size := restoreJournalFileSize(info)
	if size < 1 || size > maxRestoreJournalBytes {
		return FullForgetCompletionReceipt{}, ErrFullForgetJournalInvalid
	}
	encoded, err := io.ReadAll(io.LimitReader(file, maxRestoreJournalBytes+1))
	if err != nil || len(encoded) != int(size) || len(encoded) > maxRestoreJournalBytes {
		return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	var receipt FullForgetCompletionReceipt
	if err := strictjson.Decode(encoded, &receipt); err != nil || !validFullForgetCompletionReceipt(receipt) {
		return FullForgetCompletionReceipt{}, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	return receipt, nil
}

func fullForgetReceiptPath(root, operationID string) string {
	return filepath.Join(root, ".bhg-full-forget-receipt-"+operationID+".json")
}

func validFullForgetCompletionReceiptWithoutDigest(receipt FullForgetCompletionReceipt) bool {
	return receipt.Version == fullForgetRecordVersion && validLocalBackupID(receipt.OperationID) && receipt.Scope == fullForgetScope &&
		validFullForgetStoreID(receipt.StoreID) && receipt.StoreRevisionBefore > 0 && receipt.StoreRevisionAfter > receipt.StoreRevisionBefore &&
		validFullForgetOwnerValue(receipt.ItemID) && isLocalBackupSHA256(receipt.ItemSHA256) &&
		isLocalBackupSHA256(receipt.InventorySHA256Before) && isLocalBackupSHA256(receipt.InventorySHA256After) &&
		receipt.BackupCopiesReviewed >= 0 && receipt.BackupCopiesReviewed <= maxLocalBackupCount &&
		receipt.BackupCopiesRewritten >= 0 && receipt.BackupCopiesRewritten <= receipt.BackupCopiesReviewed &&
		receipt.RetainedGenerationsReviewed >= 0 && receipt.RetainedGenerationsReviewed <= maxRestoreExchangeCandidates &&
		receipt.RetainedGenerationsRewritten >= 0 && receipt.RetainedGenerationsRewritten <= receipt.RetainedGenerationsReviewed &&
		receipt.ActiveItemAbsent && receipt.TargetAbsentFromEveryBackup && receipt.TargetAbsentFromEveryRetainedGeneration && receipt.InventoryComplete &&
		!receipt.ExternalCopiesAffected && !receipt.SecureErasure && !receipt.RollbackProtection && !receipt.IndependentFreshnessQualified &&
		!receipt.CompletedAt.IsZero()
}

func validFullForgetCompletionReceipt(receipt FullForgetCompletionReceipt) bool {
	return validFullForgetCompletionReceiptWithoutDigest(receipt) && isLocalBackupSHA256(receipt.ReceiptSHA256) &&
		receipt.ReceiptSHA256 == fullForgetCompletionReceiptDigest(receipt)
}

func fullForgetCompletionReceiptDigest(receipt FullForgetCompletionReceipt) string {
	receipt.ReceiptSHA256 = ""
	encoded, err := json.Marshal(receipt)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}
