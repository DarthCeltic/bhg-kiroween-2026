//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"context"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsprotectedstore"
)

type windowsContinuityFullForgetWorkflow struct {
	workflow *windowsprotectedstore.OwnerActionFullForgetWorkflow
}

var _ api.ContinuityFullForgetWorkflow = (*windowsContinuityFullForgetWorkflow)(nil)

// newWindowsContinuityFullForgetWorkflow builds the service adapter without
// configuring it on the product handler. Runtime composition stays disabled
// until the installed-owner, trusted-display, and independent-freshness gates
// are qualified.
func newWindowsContinuityFullForgetWorkflow(ownerSID string) (api.ContinuityFullForgetWorkflow, error) {
	workflow, err := windowsprotectedstore.NewOwnerActionFullForgetWorkflow(windowsprotectedstore.New(ownerSID), true)
	if err != nil {
		return nil, err
	}
	return &windowsContinuityFullForgetWorkflow{workflow: workflow}, nil
}

func (workflow *windowsContinuityFullForgetWorkflow) Status(context.Context) (api.ContinuityFullForgetStatus, error) {
	return api.ContinuityFullForgetStatus{
		Available: false, StorageQualified: false, OwnerApprovalQualified: false,
		Blockers: []string{
			"installed-owner approval and trusted-display qualification are outstanding",
			"independent freshness authority is not configured",
		},
	}, nil
}

func (workflow *windowsContinuityFullForgetWorkflow) Review(
	ctx context.Context,
	operationID, ownerSessionID, itemID string,
) (api.ContinuityFullForgetReview, error) {
	if workflow == nil || workflow.workflow == nil {
		return api.ContinuityFullForgetReview{}, windowsprotectedstore.ErrFullForgetInvalid
	}
	review, err := workflow.workflow.Review(ctx, operationID, ownerSessionID, itemID)
	if err != nil {
		return api.ContinuityFullForgetReview{}, err
	}
	return continuityFullForgetReviewToAPI(review), nil
}

func (workflow *windowsContinuityFullForgetWorkflow) Confirm(
	ctx context.Context,
	ownerSessionID string,
	ownerBindingSHA256 string,
	apiReview api.ContinuityFullForgetReview,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) (api.ContinuityFullForgetReceipt, error) {
	if workflow == nil || workflow.workflow == nil {
		return api.ContinuityFullForgetReceipt{}, windowsprotectedstore.ErrFullForgetInvalid
	}
	receipt, err := workflow.workflow.Confirm(ctx, ownerSessionID, ownerBindingSHA256, continuityFullForgetReviewFromAPI(apiReview), action, proof)
	if err != nil {
		return api.ContinuityFullForgetReceipt{}, err
	}
	return continuityFullForgetReceiptToAPI(receipt), nil
}

func (workflow *windowsContinuityFullForgetWorkflow) OperationStatus(
	ctx context.Context,
	ownerBindingSHA256 string,
	operationID string,
) (api.ContinuityFullForgetOperationStatus, error) {
	if workflow == nil || workflow.workflow == nil {
		return api.ContinuityFullForgetOperationStatus{}, windowsprotectedstore.ErrFullForgetInvalid
	}
	status, err := workflow.workflow.OperationStatus(ctx, ownerBindingSHA256, operationID)
	if err != nil {
		return api.ContinuityFullForgetOperationStatus{}, err
	}
	result := api.ContinuityFullForgetOperationStatus{
		State: status.State, Review: continuityFullForgetReviewToAPI(status.Review), OwnerBindingSHA256: status.OwnerBindingSHA256,
	}
	if status.Receipt != nil {
		receipt := continuityFullForgetReceiptToAPI(*status.Receipt)
		result.Receipt = &receipt
	}
	return result, nil
}

func (workflow *windowsContinuityFullForgetWorkflow) Reconcile(
	ctx context.Context,
	ownerBindingSHA256 string,
	operationID string,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) (api.ContinuityFullForgetReceipt, error) {
	if workflow == nil || workflow.workflow == nil {
		return api.ContinuityFullForgetReceipt{}, windowsprotectedstore.ErrFullForgetInvalid
	}
	receipt, err := workflow.workflow.Reconcile(ctx, ownerBindingSHA256, operationID, action, proof)
	if err != nil {
		return api.ContinuityFullForgetReceipt{}, err
	}
	return continuityFullForgetReceiptToAPI(receipt), nil
}

func continuityFullForgetReviewToAPI(review windowsprotectedstore.FullForgetReview) api.ContinuityFullForgetReview {
	return api.ContinuityFullForgetReview{
		OperationID: review.OperationID, OwnerSessionSHA256: review.OwnerSessionSHA256,
		StoreID: review.StoreID, StoreRevision: review.StoreRevision,
		ItemID: review.ItemID, ItemVersion: review.ItemVersion, ItemSHA256: review.ItemSHA256,
		InventorySHA256: review.InventorySHA256, BackupCount: review.BackupCount,
		RetainedGenerationCount:       review.RetainedGenerationCount,
		RetainedGenerationTargetCount: review.RetainedGenerationTargetCount,
		ActionSHA256:                  review.ActionSHA256, Scope: review.Scope,
	}
}

func continuityFullForgetReviewFromAPI(review api.ContinuityFullForgetReview) windowsprotectedstore.FullForgetReview {
	return windowsprotectedstore.FullForgetReview{
		OperationID: review.OperationID, OwnerSessionSHA256: review.OwnerSessionSHA256,
		StoreID: review.StoreID, StoreRevision: review.StoreRevision,
		ItemID: review.ItemID, ItemVersion: review.ItemVersion, ItemSHA256: review.ItemSHA256,
		InventorySHA256: review.InventorySHA256, BackupCount: review.BackupCount,
		RetainedGenerationCount:       review.RetainedGenerationCount,
		RetainedGenerationTargetCount: review.RetainedGenerationTargetCount,
		ActionSHA256:                  review.ActionSHA256, Scope: review.Scope,
	}
}

func continuityFullForgetReceiptToAPI(receipt windowsprotectedstore.FullForgetCompletionReceipt) api.ContinuityFullForgetReceipt {
	return api.ContinuityFullForgetReceipt{
		Version: receipt.Version, OperationID: receipt.OperationID, Scope: receipt.Scope,
		StoreID: receipt.StoreID, StoreRevisionBefore: receipt.StoreRevisionBefore,
		StoreRevisionAfter: receipt.StoreRevisionAfter, ItemID: receipt.ItemID,
		ItemSHA256: receipt.ItemSHA256, InventorySHA256Before: receipt.InventorySHA256Before,
		InventorySHA256After: receipt.InventorySHA256After, BackupCopiesReviewed: receipt.BackupCopiesReviewed,
		BackupCopiesRewritten:        receipt.BackupCopiesRewritten,
		RetainedGenerationsReviewed:  receipt.RetainedGenerationsReviewed,
		RetainedGenerationsRewritten: receipt.RetainedGenerationsRewritten,
		ActiveItemAbsent:             receipt.ActiveItemAbsent, TargetAbsentFromEveryBackup: receipt.TargetAbsentFromEveryBackup,
		TargetAbsentFromEveryRetainedGeneration: receipt.TargetAbsentFromEveryRetainedGeneration,
		InventoryComplete:                       receipt.InventoryComplete, ExternalCopiesAffected: receipt.ExternalCopiesAffected,
		SecureErasure: receipt.SecureErasure, RollbackProtection: receipt.RollbackProtection,
		IndependentFreshnessQualified: receipt.IndependentFreshnessQualified,
		CompletedAt:                   receipt.CompletedAt, ReceiptSHA256: receipt.ReceiptSHA256,
	}
}
