package watch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

var (
	ErrCorrectionReviewUnavailable = errors.New("Watch correction review boundary is unavailable")
	ErrCorrectionReviewIncomplete  = errors.New("Watch impact is incomplete; selective approval containment is unavailable")
)

// ApprovalReviewBlock is an exact, reference-only containment request. It
// carries no approval credential, invoice payload, source text, or recipient.
type ApprovalReviewBlock struct {
	ProposalID         string                             `json:"proposal_id"`
	WatchID            string                             `json:"watch_id"`
	WatchRevision      uint64                             `json:"watch_revision"`
	ChangeEventID      string                             `json:"change_event_id"`
	OperationID        string                             `json:"operation_id"`
	BaselineSourceID   string                             `json:"baseline_source_id"`
	BaselineSHA256     string                             `json:"baseline_sha256"`
	ComparisonSourceID string                             `json:"comparison_source_id"`
	ComparisonSHA256   string                             `json:"comparison_sha256"`
	LineagePath        []string                           `json:"lineage_path"`
	Citations          []ImpactAssertionReference         `json:"citations"`
	Evidence           []ImpactOperationEvidenceReference `json:"evidence"`
}

// ApprovalReviewBlocker is an injected authority boundary. A real adapter
// must independently authorize the hold, re-read the exact operation and
// evidence, atomically block only its still-approved/pending approval, and
// return nil for an exact idempotent replay. It must never call a provider.
// This package supplies no qualified product adapter.
type ApprovalReviewBlocker interface {
	BlockPendingApprovalForReview(context.Context, ApprovalReviewBlock) error
}

// CorrectionReviewProposal preserves the source/version path and assertion
// citation references behind a changed Watch result. It proposes owner review
// only; it contains no replacement wording or claim of semantic invalidity.
type CorrectionReviewProposal struct {
	ProposalID              string                     `json:"proposal_id"`
	WatchID                 string                     `json:"watch_id"`
	WatchRevision           uint64                     `json:"watch_revision"`
	ChangeEventID           string                     `json:"change_event_id"`
	BaselineSourceID        string                     `json:"baseline_source_id"`
	BaselineSHA256          string                     `json:"baseline_sha256"`
	ComparisonSourceID      string                     `json:"comparison_source_id"`
	ComparisonSHA256        string                     `json:"comparison_sha256"`
	LineagePath             []string                   `json:"lineage_path"`
	Citations               []ImpactAssertionReference `json:"citations"`
	AffectedOperations      []ImpactOperationReference `json:"affected_operations"`
	LineageVerified         bool                       `json:"lineage_verified"`
	SemanticSupportAssessed bool                       `json:"semantic_support_assessed"`
	ReviewOnly              bool                       `json:"review_only"`
	Retention               string                     `json:"retention"`
}

type CorrectionReviewResult struct {
	Proposal            CorrectionReviewProposal `json:"proposal"`
	BlockedOperationIDs []string                 `json:"blocked_operation_ids"`
}

// CorrectionReviewConsumer derives a review proposal from the retained F20
// snapshot and asks the injected boundary to contain only affected approvals
// that remain approved and pending. The exact proposal ID makes a failed or
// cancelled partial pass safe to retry through an idempotent blocker.
type CorrectionReviewConsumer struct {
	blocker ApprovalReviewBlocker
}

func NewCorrectionReviewConsumer(blocker ApprovalReviewBlocker) (*CorrectionReviewConsumer, error) {
	if blocker == nil {
		return nil, ErrCorrectionReviewUnavailable
	}
	return &CorrectionReviewConsumer{blocker: blocker}, nil
}

func (c *CorrectionReviewConsumer) Consume(ctx context.Context, entry RepositoryWatch, result RunOnceResult, reference ChangeReference) (CorrectionReviewResult, error) {
	if c == nil || c.blocker == nil || ctx == nil {
		return CorrectionReviewResult{}, ErrCorrectionReviewUnavailable
	}
	if err := ctx.Err(); err != nil {
		return CorrectionReviewResult{}, err
	}
	if entry.ID != result.WatchID || entry.Revision != result.Revision || entry.State != StateActive ||
		result.Classification != ClassificationChanged || entry.Retention != RegistryRetentionLabel || reference.Validate() != nil ||
		reference.WatchID != entry.ID || reference.SourceID != result.ComparisonSourceID ||
		reference.SourceSHA256 != result.ComparisonSHA256 {
		return CorrectionReviewResult{}, ErrMalformedCheckpoint
	}
	wantReference, err := changedReferenceForResult(entry, result)
	if err != nil || wantReference != reference {
		return CorrectionReviewResult{}, ErrMalformedCheckpoint
	}
	var change *ClassifiedSourceChange
	for i := range entry.Changes {
		if changeMatchesRunOnce(entry.Changes[i], RunOnceRequest{
			BaselineSourceID: result.BaselineSourceID, BaselineSHA256: result.BaselineSHA256,
			ComparisonSourceID: result.ComparisonSourceID, ComparisonSHA256: result.ComparisonSHA256,
		}) {
			change = &entry.Changes[i]
			break
		}
	}
	if change == nil || change.ImpactReferences == nil ||
		!validSourceImpactReferences(*change.ImpactReferences, change.Baseline, snapshotRefFromRepositoryVersion(change.Comparison)) {
		return CorrectionReviewResult{}, ErrMalformedCheckpoint
	}
	if !change.ImpactReferences.Complete {
		return CorrectionReviewResult{}, ErrCorrectionReviewIncomplete
	}
	impact := cloneSourceImpactReferences(*change.ImpactReferences)
	material, err := json.Marshal(struct {
		ReferenceDigest string                 `json:"reference_digest"`
		Impact          SourceImpactReferences `json:"impact"`
	}{reference.ReferenceDigest(), impact})
	if err != nil {
		return CorrectionReviewResult{}, fmt.Errorf("encode Watch review references: %w", err)
	}
	digest := sha256.Sum256(material)
	proposal := CorrectionReviewProposal{
		ProposalID: "watch-review-" + hex.EncodeToString(digest[:]),
		WatchID:    entry.ID, WatchRevision: entry.Revision, ChangeEventID: reference.EventID(),
		BaselineSourceID: impact.BaselineSourceID, BaselineSHA256: impact.BaselineSHA256,
		ComparisonSourceID: impact.ComparisonSourceID, ComparisonSHA256: impact.ComparisonSHA256,
		LineagePath: impact.LineagePath, Citations: impact.Assertions, AffectedOperations: impact.Operations,
		ReviewOnly: true, Retention: RegistryRetentionLabel,
	}
	review := CorrectionReviewResult{Proposal: proposal}
	for _, operation := range impact.Operations {
		if operation.AuthorizationStatus != "approved" || operation.ExecutionStatus != "pending" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return CorrectionReviewResult{}, err
		}
		block := ApprovalReviewBlock{
			ProposalID: proposal.ProposalID, OperationID: operation.OperationID,
			WatchID: proposal.WatchID, WatchRevision: proposal.WatchRevision, ChangeEventID: proposal.ChangeEventID,
			BaselineSourceID: impact.BaselineSourceID, BaselineSHA256: impact.BaselineSHA256,
			ComparisonSourceID: impact.ComparisonSourceID, ComparisonSHA256: impact.ComparisonSHA256,
			LineagePath: append([]string(nil), impact.LineagePath...),
			Citations:   cloneSourceImpactReferences(impact).Assertions,
			Evidence:    append([]ImpactOperationEvidenceReference(nil), operation.Evidence...),
		}
		if err := c.blocker.BlockPendingApprovalForReview(ctx, block); err != nil {
			return CorrectionReviewResult{}, fmt.Errorf("block affected Watch approval %s: %w", operation.OperationID, err)
		}
		review.BlockedOperationIDs = append(review.BlockedOperationIDs, operation.OperationID)
	}
	return review, nil
}
