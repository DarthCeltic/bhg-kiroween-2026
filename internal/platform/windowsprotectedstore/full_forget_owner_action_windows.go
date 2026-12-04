//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

const (
	fullForgetOwnerActionID      = "bhg.storage.full-forget.v1"
	fullForgetOwnerOperation     = "storage.full_forget_exact_scope"
	fullForgetOwnerPolicyID      = "bhg.storage.full-forget.exact-scope.v1"
	fullForgetOwnerApprovalLife  = 5 * time.Minute
	fullForgetApprovalIDByteSize = 32
)

// OwnerActionFullForgetWorkflow is a service-owned adapter over the durable
// full-forget journal. It remains optional and does not qualify production
// owner authority, trusted display, freshness, or installed-owner behavior.
type OwnerActionFullForgetWorkflow struct {
	coordinator *fullForgetCoordinator
}

// NewOwnerActionFullForgetWorkflow creates an uncomposed SQLCipher full-
// forget adapter. Runtime startup must keep it unavailable until the separate
// owner-approval and installed-owner qualification gates pass.
func NewOwnerActionFullForgetWorkflow(opener *Opener, requireLocalService bool) (*OwnerActionFullForgetWorkflow, error) {
	journalOperations, err := NewProductRestoreJournalOperations()
	if err != nil {
		return nil, err
	}
	journal, ok := journalOperations.(*fileRestoreJournalOperations)
	if !ok || journal == nil {
		return nil, ErrRestoreJournalPathInvalid
	}
	root := journal.root
	storage, err := newSQLCipherFullForgetStorage(opener, root, journal, requireLocalService)
	if err != nil {
		return nil, err
	}
	coordinator, err := newProofBackedFullForgetCoordinator(storage, journal, requireLocalService)
	if err != nil {
		return nil, err
	}
	return &OwnerActionFullForgetWorkflow{coordinator: coordinator}, nil
}

// Review returns a metadata-only exact-scope review for one active item.
func (workflow *OwnerActionFullForgetWorkflow) Review(ctx context.Context, operationID, ownerSessionID, itemID string) (FullForgetReview, error) {
	if workflow == nil || workflow.coordinator == nil {
		return FullForgetReview{}, ErrFullForgetInvalid
	}
	return workflow.coordinator.Review(ctx, operationID, ownerSessionID, itemID)
}

// Confirm binds the already consumed owner-action proof to one random
// approval ID in the durable operation journal before any storage mutation.
func (workflow *OwnerActionFullForgetWorkflow) Confirm(
	ctx context.Context,
	ownerSessionID string,
	ownerBindingSHA256 string,
	review FullForgetReview,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) (FullForgetCompletionReceipt, error) {
	if workflow == nil || workflow.coordinator == nil {
		return FullForgetCompletionReceipt{}, ErrFullForgetInvalid
	}
	return workflow.coordinator.ConfirmOwnerActionProof(ctx, ownerSessionID, ownerBindingSHA256, review, action, proof)
}

// OperationStatus returns the exact durable operation only to the same stable
// BHG owner binding. It does not resume interrupted work.
func (workflow *OwnerActionFullForgetWorkflow) OperationStatus(ctx context.Context, ownerBindingSHA256, operationID string) (FullForgetOperationStatus, error) {
	if workflow == nil || workflow.coordinator == nil {
		return FullForgetOperationStatus{}, ErrFullForgetInvalid
	}
	return workflow.coordinator.OperationStatus(ctx, ownerBindingSHA256, operationID)
}

// Reconcile resumes only after validating a fresh proof for this exact saved
// operation and recording its redacted evidence before protected mutation.
func (workflow *OwnerActionFullForgetWorkflow) Reconcile(
	ctx context.Context,
	ownerBindingSHA256 string,
	operationID string,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) (FullForgetCompletionReceipt, error) {
	if workflow == nil || workflow.coordinator == nil {
		return FullForgetCompletionReceipt{}, ErrFullForgetInvalid
	}
	return workflow.coordinator.Reconcile(ctx, ownerBindingSHA256, operationID, action, proof)
}

func fullForgetOwnerAction(review FullForgetReview) authority.OwnerAction {
	return authority.OwnerAction{
		ActionID: fullForgetOwnerActionID, Operation: fullForgetOwnerOperation,
		AccountIdentity: "bhg-protected-vault:" + review.StoreID,
		PayloadSHA256:   review.ActionSHA256, EvidenceSHA256: review.InventorySHA256,
		PolicyID: fullForgetOwnerPolicyID, PolicyVersion: 1,
	}
}

func newFullForgetApprovalID() (string, error) {
	var value [fullForgetApprovalIDByteSize]byte
	if _, err := io.ReadFull(rand.Reader, value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func validFullForgetOwnerActionEvidence(review FullForgetReview, evidence *authority.VerifiedActionEvidence) bool {
	if evidence == nil {
		return true
	}
	ownerAction := fullForgetOwnerAction(review)
	actionSHA256, err := ownerAction.DigestSHA256()
	if err != nil || evidence.ActionSHA256 != actionSHA256 || !isLocalBackupSHA256(evidence.CredentialSHA256) ||
		!validFullForgetChallengeID(evidence.ChallengeID) || evidence.VerifiedAt.IsZero() || evidence.ExpiresAt.IsZero() ||
		!evidence.ExpiresAt.After(evidence.VerifiedAt) || evidence.ExpiresAt.Sub(evidence.VerifiedAt) > fullForgetOwnerApprovalLife {
		return false
	}
	return true
}

func validFullForgetChallengeID(value string) bool {
	if len(value) != 32 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 16
}
