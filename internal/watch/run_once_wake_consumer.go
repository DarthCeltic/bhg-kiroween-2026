package watch

import (
	"context"
	"errors"
)

const (
	RunOnceDispositionUnchanged = "unchanged"
	RunOnceDispositionQueued    = "queued_reference_wake"
)

var (
	ErrRunOnceWakeConsumerUnavailable = errors.New("Watch RunOnce wake consumer is unavailable")
	ErrRunOnceWakeConsentDenied       = errors.New("Watch reference wake opt-in is missing or revoked")
)

// WatchRunOnceActivityGate serializes a one-shot check with pause/revoke
// transitions. Implementations must hold their per-watch transition barrier
// until action returns and reject inactive watches before running action.
// Product composition must use the same gate for Watch state changes.
type WatchRunOnceActivityGate interface {
	WithActiveWatch(context.Context, string, func() error) error
}

// WatchReferenceWakeGate requires a current, service-owned opt-in for this
// exact reference and holds its revocation barrier until delivery is committed.
// Classification consent alone is not permission to queue a wake.
type WatchReferenceWakeGate interface {
	WithAuthorizedReferenceWake(context.Context, ChangeReference, func() error) error
}

// RunOnceWakeReceipt is a redacted result for one caller-triggered scheduled
// tick. It exposes only the digest classification and optional reference-only
// wake receipt. The wake remains queued for the existing runtime; this type
// does not start an agent or perform semantic impact analysis.
type RunOnceWakeReceipt struct {
	Check       RunOnceResult           `json:"check"`
	Disposition string                  `json:"disposition"`
	WakeQueued  bool                    `json:"wake_queued"`
	Replay      bool                    `json:"replay"`
	Cursor      uint64                  `json:"cursor"`
	Retention   string                  `json:"retention"`
	Review      *CorrectionReviewResult `json:"review,omitempty"`
}

// RunOnceWakeConsumer composes the existing exact-consent one-shot classifier
// with the reference-only outbox. It consumes a single explicit caller tick;
// it does not keep a timer, choose a schedule, poll, or fetch external sources.
// The registry, outbox repository, and activity gate are synthetic unless the
// product owner separately qualifies and composes their persistence boundary.
type RunOnceWakeConsumer struct {
	scheduler  *RunOnceScheduler
	registry   *RepositoryRegistry
	references *ReferenceConsumer
	gate       WatchRunOnceActivityGate
	wakeGate   WatchReferenceWakeGate
	review     *CorrectionReviewConsumer
}

func NewRunOnceWakeConsumer(
	scheduler *RunOnceScheduler,
	registry *RepositoryRegistry,
	references *ReferenceConsumer,
	gate WatchRunOnceActivityGate,
	wakeGate WatchReferenceWakeGate,
) (*RunOnceWakeConsumer, error) {
	if scheduler == nil || registry == nil || references == nil || references.repository == nil || gate == nil || wakeGate == nil {
		return nil, ErrRunOnceWakeConsumerUnavailable
	}
	return &RunOnceWakeConsumer{scheduler: scheduler, registry: registry, references: references, gate: gate, wakeGate: wakeGate}, nil
}

// NewRunOnceWakeConsumerWithCorrectionReview opts the existing Watch service
// into synthetic correction review. The supplied approval boundary must
// independently authorize and atomically verify every exact approval hold.
func NewRunOnceWakeConsumerWithCorrectionReview(
	scheduler *RunOnceScheduler,
	registry *RepositoryRegistry,
	references *ReferenceConsumer,
	gate WatchRunOnceActivityGate,
	wakeGate WatchReferenceWakeGate,
	review *CorrectionReviewConsumer,
) (*RunOnceWakeConsumer, error) {
	if review == nil || review.blocker == nil {
		return nil, ErrCorrectionReviewUnavailable
	}
	consumer, err := NewRunOnceWakeConsumer(scheduler, registry, references, gate, wakeGate)
	if err != nil {
		return nil, err
	}
	consumer.review = review
	return consumer, nil
}

// ConsumeScheduledCheck handles one explicit scheduled-check tick after the
// caller has selected an already-imported snapshot and obtained the exact
// RunOnce grant. It classifies first, queues only changed digests, and relies
// on registry history plus the outbox cursor to replay a cancelled/failed
// delivery without rereading or creating a duplicate wake.
func (c *RunOnceWakeConsumer) ConsumeScheduledCheck(ctx context.Context, request RunOnceRequest) (RunOnceWakeReceipt, error) {
	if c == nil || c.scheduler == nil || c.registry == nil || c.references == nil || c.references.repository == nil || c.gate == nil || c.wakeGate == nil || ctx == nil {
		return RunOnceWakeReceipt{}, ErrRunOnceWakeConsumerUnavailable
	}
	if err := validateRunOnceRequest(request); err != nil {
		return RunOnceWakeReceipt{}, err
	}
	if err := ctx.Err(); err != nil {
		return RunOnceWakeReceipt{}, err
	}

	var receipt RunOnceWakeReceipt
	err := c.gate.WithActiveWatch(ctx, request.WatchID, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		check, err := c.scheduler.RunOnce(ctx, request)
		if err != nil {
			return err
		}
		receipt = RunOnceWakeReceipt{Check: check, Retention: RegistryRetentionLabel}
		if check.Classification == ClassificationUnchanged {
			receipt.Disposition = RunOnceDispositionUnchanged
			receipt.Replay = check.Replay
			return nil
		}
		if check.Classification != ClassificationChanged {
			return ErrMalformedCheckpoint
		}

		entry, err := c.registry.Get(ctx, request.WatchID)
		if err != nil {
			return err
		}
		if entry.State != StateActive {
			return ErrStateConflict
		}
		if entry.Revision != check.Revision {
			return ErrRunOnceStaleRequest
		}
		reference, err := changedReferenceForResult(entry, check)
		if err != nil {
			return err
		}
		if c.review != nil {
			// A retained RunOnce result skips grant verification. Revalidate it
			// before any approval containment, including exact replay.
			if _, err := c.scheduler.verifyGrant(ctx, request, ""); err != nil {
				return err
			}
			review, err := c.review.Consume(ctx, entry, check, reference)
			if err != nil {
				return err
			}
			receipt.Review = &review
		}

		cursor, err := c.references.repository.Cursor(ctx, request.WatchID)
		if err != nil {
			return err
		}
		if cursor.State != StateActive {
			return ErrWatchUnavailable
		}
		if reference.Sequence > cursor.Sequence && reference.Sequence-cursor.Sequence > 1 {
			return ErrCursorConflict
		}
		// RunOnce can return a retained result without consulting the current
		// grant. Queueing is a separate capability, so revalidate the exact
		// source-classification grant and then require explicit wake opt-in.
		if _, err := c.scheduler.verifyGrant(ctx, request, ""); err != nil {
			return err
		}
		return c.wakeGate.WithAuthorizedReferenceWake(ctx, reference, func() error {
			delivery, err := c.references.Consume(ctx, reference)
			if err != nil {
				return err
			}
			receipt.Disposition = RunOnceDispositionQueued
			receipt.WakeQueued = true
			receipt.Replay = check.Replay || delivery.Replay
			receipt.Cursor = delivery.Cursor.Sequence
			return nil
		})
	})
	if err != nil {
		return RunOnceWakeReceipt{}, err
	}
	return receipt, nil
}

func changedReferenceForResult(entry RepositoryWatch, result RunOnceResult) (ChangeReference, error) {
	if entry.ID != result.WatchID || entry.Revision != result.Revision || entry.State != StateActive ||
		result.Classification != ClassificationChanged || entry.Retention != RegistryRetentionLabel {
		return ChangeReference{}, ErrMalformedCheckpoint
	}
	changedSequence := uint64(0)
	for _, change := range entry.Changes {
		if change.Classification == ClassificationChanged {
			changedSequence++
		}
		if !changeMatchesRunOnce(change, RunOnceRequest{
			BaselineSourceID: result.BaselineSourceID, BaselineSHA256: result.BaselineSHA256,
			ComparisonSourceID: result.ComparisonSourceID, ComparisonSHA256: result.ComparisonSHA256,
		}) {
			continue
		}
		if change.Classification != ClassificationChanged || changedSequence == 0 ||
			change.Comparison.SourceID != result.ComparisonSourceID || change.Comparison.SHA256 != result.ComparisonSHA256 {
			return ChangeReference{}, ErrRunOnceReplayUnknown
		}
		return ChangeReference{
			WatchID: result.WatchID, SourceID: change.Comparison.SourceID,
			VersionID: change.Comparison.VersionID, Sequence: changedSequence,
			SourceSHA256: change.Comparison.SHA256,
		}, nil
	}
	return ChangeReference{}, ErrRunOnceReplayUnknown
}
