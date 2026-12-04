package watch

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	// RunOnceSourceReadScope is the narrow scope needed to inspect one exact,
	// already-imported snapshot. It does not authorize connector or URL access.
	RunOnceSourceReadScope = "watch.imported_snapshot.read"
	// RunOncePurpose binds the one-shot consent to digest classification.
	RunOncePurpose = "watch.source.classify"
)

var (
	ErrRunOnceUnavailable   = errors.New("Watch RunOnce dependencies are unavailable")
	ErrRunOnceGrantDenied   = errors.New("Watch source-read grant is missing, stale, mismatched, or revoked")
	ErrRunOnceStaleRequest  = errors.New("Watch RunOnce request does not match the current source frontier")
	ErrRunOnceReplayUnknown = errors.New("Watch RunOnce replay does not match a retained classification")
)

// RunOnceRequest binds a caller-triggered comparison to one exact Watch
// revision and an already-imported comparison snapshot. It contains no
// credential, URL, renderer-issued permission, or source content.
type RunOnceRequest struct {
	WatchID            string `json:"watch_id"`
	ExpectedRevision   uint64 `json:"expected_revision"`
	BaselineSourceID   string `json:"baseline_source_id"`
	BaselineSHA256     string `json:"baseline_sha256"`
	ComparisonSourceID string `json:"comparison_source_id"`
	ComparisonSHA256   string `json:"comparison_sha256"`
}

// VerifiedRunOnceGrant is returned only by the service-owned grant verifier.
// The API request cannot submit or override these fields.
type VerifiedRunOnceGrant struct {
	GrantID            string    `json:"-"`
	WatchID            string    `json:"-"`
	ExpectedRevision   uint64    `json:"-"`
	BaselineSourceID   string    `json:"-"`
	BaselineSHA256     string    `json:"-"`
	ComparisonSourceID string    `json:"-"`
	ComparisonSHA256   string    `json:"-"`
	Scope              string    `json:"-"`
	Purpose            string    `json:"-"`
	IssuedAt           time.Time `json:"-"`
	ExpiresAt          time.Time `json:"-"`
	Active             bool      `json:"-"`
}

// RunOnceGrantVerifier reads current service-owned consent and returns a
// grant bound to the exact request. Implementations must not trust fields
// supplied by the renderer as proof of consent.
type RunOnceGrantVerifier interface {
	VerifyRunOnceGrant(context.Context, RunOnceRequest) (VerifiedRunOnceGrant, error)
}

// RunOnceSnapshotReader reads one already-imported snapshot by the exact
// verified grant. Implementations must not fetch an external source.
type RunOnceSnapshotReader interface {
	ReadRunOnceSnapshot(context.Context, VerifiedRunOnceGrant) (SnapshotRef, error)
}

// RunOnceImpactReader supplies the exact F20 reference-only impact snapshot
// for a changed digest. It never receives source bytes.
type RunOnceImpactReader interface {
	ReadRunOnceImpact(context.Context, VerifiedRunOnceGrant, SnapshotRef, SnapshotRef) (SourceImpactReferences, error)
}

// RunOnceResult is a redacted API-facing summary. It reports byte-level
// classification and version identity only; it does not establish lineage,
// truth, semantic support, or authority.
type RunOnceResult struct {
	WatchID            string `json:"watch_id"`
	Revision           uint64 `json:"revision"`
	Classification     string `json:"classification"`
	BaselineSourceID   string `json:"baseline_source_id"`
	BaselineSHA256     string `json:"baseline_sha256"`
	ComparisonSourceID string `json:"comparison_source_id"`
	ComparisonSHA256   string `json:"comparison_sha256"`
	Replay             bool   `json:"replay"`
	Retention          string `json:"retention"`
}

// RunOnceScheduler performs one explicit, consent-bound classification. It
// is not a background scheduler and does not register, fetch, queue wakes, or
// qualify the repository as product persistence.
type RunOnceScheduler struct {
	registry  *RepositoryRegistry
	verifier  RunOnceGrantVerifier
	snapshots RunOnceSnapshotReader
	impacts   RunOnceImpactReader
	now       func() time.Time
}

func NewRunOnceScheduler(registry *RepositoryRegistry, verifier RunOnceGrantVerifier, snapshots RunOnceSnapshotReader, impacts RunOnceImpactReader) (*RunOnceScheduler, error) {
	if registry == nil || verifier == nil || snapshots == nil || impacts == nil {
		return nil, ErrRunOnceUnavailable
	}
	return &RunOnceScheduler{
		registry: registry, verifier: verifier, snapshots: snapshots, impacts: impacts,
		now: func() time.Time { return time.Now().UTC() },
	}, nil
}

// RunOnce reads and classifies one exact imported snapshot after current
// scope verification. Registry state/revision is rechecked under its lock
// before the snapshot reader runs. An exact retry returns the retained result
// without another read or mutation.
func (s *RunOnceScheduler) RunOnce(ctx context.Context, request RunOnceRequest) (RunOnceResult, error) {
	if s == nil || s.registry == nil || s.verifier == nil || s.snapshots == nil || s.impacts == nil {
		return RunOnceResult{}, ErrRunOnceUnavailable
	}
	if err := validateRunOnceRequest(request); err != nil {
		return RunOnceResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return RunOnceResult{}, err
	}

	entry, err := s.registry.Get(ctx, request.WatchID)
	if err != nil {
		return RunOnceResult{}, err
	}
	if entry.State != StateActive {
		return RunOnceResult{}, ErrStateConflict
	}
	if result, ok := retainedRunOnceResult(entry, request); ok {
		return result, nil
	}
	if entry.Revision != request.ExpectedRevision || len(entry.Versions) == 0 {
		return RunOnceResult{}, ErrRunOnceStaleRequest
	}
	baseline := entry.Versions[len(entry.Versions)-1]
	if baseline.SourceID != request.BaselineSourceID || baseline.SHA256 != request.BaselineSHA256 {
		return RunOnceResult{}, ErrRunOnceStaleRequest
	}
	if request.ComparisonSourceID == baseline.SourceID {
		return RunOnceResult{}, ErrRunOnceStaleRequest
	}

	initialGrant, err := s.verifyGrant(ctx, request, "")
	if err != nil {
		return RunOnceResult{}, err
	}
	updated, added, err := s.registry.ClassifySourceWithImpactReader(
		ctx,
		request.WatchID,
		request.ExpectedRevision,
		request.ComparisonSourceID,
		request.ComparisonSHA256,
		func() (SnapshotRef, error) {
			grant, verifyErr := s.verifyGrant(ctx, request, initialGrant.GrantID)
			if verifyErr != nil {
				return SnapshotRef{}, verifyErr
			}
			snapshot, readErr := s.snapshots.ReadRunOnceSnapshot(ctx, grant)
			if readErr != nil {
				return SnapshotRef{}, readErr
			}
			if !validSnapshot(snapshot) || snapshot.SourceID != request.ComparisonSourceID || snapshot.SHA256 != request.ComparisonSHA256 {
				return SnapshotRef{}, ErrSnapshotMismatch
			}
			if _, verifyErr = s.verifyGrant(ctx, request, initialGrant.GrantID); verifyErr != nil {
				return SnapshotRef{}, verifyErr
			}
			return snapshot, nil
		},
		func(base, comparison SnapshotRef) (SourceImpactReferences, error) {
			grant, verifyErr := s.verifyGrant(ctx, request, initialGrant.GrantID)
			if verifyErr != nil {
				return SourceImpactReferences{}, verifyErr
			}
			impact, impactErr := s.impacts.ReadRunOnceImpact(ctx, grant, metadataOnlySnapshot(base), metadataOnlySnapshot(comparison))
			if impactErr != nil {
				return SourceImpactReferences{}, impactErr
			}
			if _, verifyErr = s.verifyGrant(ctx, request, initialGrant.GrantID); verifyErr != nil {
				return SourceImpactReferences{}, verifyErr
			}
			return impact, nil
		},
	)
	if err != nil {
		return RunOnceResult{}, err
	}
	if !added {
		if result, ok := retainedRunOnceResult(updated, request); ok {
			return result, nil
		}
		return RunOnceResult{}, ErrRunOnceReplayUnknown
	}
	if len(updated.Changes) == 0 {
		return RunOnceResult{}, ErrMalformedCheckpoint
	}
	change := updated.Changes[len(updated.Changes)-1]
	if !changeMatchesRunOnce(change, request) {
		return RunOnceResult{}, ErrMalformedCheckpoint
	}
	return resultFromChange(updated, change, false), nil
}

func metadataOnlySnapshot(snapshot SnapshotRef) SnapshotRef {
	return SnapshotRef{
		SourceID: snapshot.SourceID, SHA256: snapshot.SHA256,
		ByteLength: snapshot.ByteLength, ImportedAt: snapshot.ImportedAt,
	}
}

func (s *RunOnceScheduler) verifyGrant(ctx context.Context, request RunOnceRequest, expectedGrantID string) (VerifiedRunOnceGrant, error) {
	if err := ctx.Err(); err != nil {
		return VerifiedRunOnceGrant{}, err
	}
	grant, err := s.verifier.VerifyRunOnceGrant(ctx, request)
	if err != nil {
		return VerifiedRunOnceGrant{}, fmt.Errorf("verify Watch source-read grant: %w", err)
	}
	now := s.now().UTC()
	if !validRunOnceGrant(grant, request, now) || (expectedGrantID != "" && grant.GrantID != expectedGrantID) {
		return VerifiedRunOnceGrant{}, ErrRunOnceGrantDenied
	}
	return grant, nil
}

func validateRunOnceRequest(request RunOnceRequest) error {
	if !validOpaqueReference(request.WatchID, 160) || request.ExpectedRevision == 0 ||
		!validSourceIdentity(request.BaselineSourceID, request.BaselineSHA256) ||
		!validSourceIdentity(request.ComparisonSourceID, request.ComparisonSHA256) {
		return ErrInvalidRequest
	}
	return nil
}

func validRunOnceGrant(grant VerifiedRunOnceGrant, request RunOnceRequest, now time.Time) bool {
	return validOpaqueReference(grant.GrantID, 160) && grant.Active &&
		grant.WatchID == request.WatchID && grant.ExpectedRevision == request.ExpectedRevision &&
		grant.BaselineSourceID == request.BaselineSourceID && grant.BaselineSHA256 == request.BaselineSHA256 &&
		grant.ComparisonSourceID == request.ComparisonSourceID && grant.ComparisonSHA256 == request.ComparisonSHA256 &&
		grant.Scope == RunOnceSourceReadScope && grant.Purpose == RunOncePurpose &&
		!grant.IssuedAt.IsZero() && !grant.ExpiresAt.IsZero() && !grant.IssuedAt.After(now) && grant.ExpiresAt.After(now) && grant.ExpiresAt.After(grant.IssuedAt)
}

func retainedRunOnceResult(entry RepositoryWatch, request RunOnceRequest) (RunOnceResult, bool) {
	for _, change := range entry.Changes {
		if changeMatchesRunOnce(change, request) {
			return resultFromChange(entry, change, true), true
		}
	}
	return RunOnceResult{}, false
}

func changeMatchesRunOnce(change ClassifiedSourceChange, request RunOnceRequest) bool {
	return change.Baseline.SourceID == request.BaselineSourceID && change.Baseline.SHA256 == request.BaselineSHA256 &&
		change.Comparison.SourceID == request.ComparisonSourceID && change.Comparison.SHA256 == request.ComparisonSHA256
}

func resultFromChange(entry RepositoryWatch, change ClassifiedSourceChange, replay bool) RunOnceResult {
	return RunOnceResult{
		WatchID: entry.ID, Revision: entry.Revision, Classification: change.Classification,
		BaselineSourceID: change.Baseline.SourceID, BaselineSHA256: change.Baseline.SHA256,
		ComparisonSourceID: change.Comparison.SourceID, ComparisonSHA256: change.Comparison.SHA256,
		Replay: replay, Retention: RegistryRetentionLabel,
	}
}
