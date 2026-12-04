package api

import (
	"context"
	"errors"
	"reflect"

	"github.com/DarthCeltic/brain-housing-group/internal/watch"
)

// currentWatchRepositoryImpactReader retains only the exact owner-declared
// source path. The operation and assertion reference set is deliberately
// incomplete until a durable F20 impact reader can be composed; the UI must
// show that omitted items may be affected. No source bytes enter the registry.
type currentWatchRepositoryImpactReader struct{ handler *Handler }

func (reader currentWatchRepositoryImpactReader) ReadWatchImpactReferences(
	ctx context.Context, baseline, comparison watch.SnapshotRef,
) (watch.SourceImpactReferences, error) {
	if reader.handler == nil || reader.handler.evidence == nil || ctx == nil || ctx.Err() != nil {
		return watch.SourceImpactReferences{}, errWatchRepositoryImpactUnavailable
	}
	initialBaseline, err := reader.handler.readWatchSnapshotRef(baseline.SourceID)
	if err != nil {
		return watch.SourceImpactReferences{}, errors.Join(errWatchRepositoryImpactUnavailable, err)
	}
	initialComparison, err := reader.handler.readWatchSnapshotRef(comparison.SourceID)
	if err != nil {
		return watch.SourceImpactReferences{}, errors.Join(errWatchRepositoryImpactUnavailable, err)
	}
	if initialBaseline.SHA256 != baseline.SHA256 || initialComparison.SHA256 != comparison.SHA256 ||
		initialBaseline.ByteLength != baseline.ByteLength || initialComparison.ByteLength != comparison.ByteLength {
		return watch.SourceImpactReferences{}, watch.ErrSnapshotMismatch
	}
	lineage, err := reader.handler.evidence.PreviewSourceLineage(baseline.SourceID)
	if err != nil || lineage.DescendantsTruncated || lineage.AssertionsTruncated {
		return watch.SourceImpactReferences{}, errWatchRepositoryImpactUnavailable
	}
	var path []string
	for _, descendant := range lineage.Descendants {
		if descendant.SourceID == comparison.SourceID {
			path = append([]string(nil), descendant.Path...)
			break
		}
	}
	if !validSourceComparisonPath(path, baseline.SourceID, comparison.SourceID) || len(path) > watch.RegistryPathLimit {
		return watch.SourceImpactReferences{}, errWatchRepositoryImpactUnavailable
	}
	currentBaseline, baselineErr := reader.handler.readWatchSnapshotRef(baseline.SourceID)
	currentComparison, comparisonErr := reader.handler.readWatchSnapshotRef(comparison.SourceID)
	currentLineage, lineageErr := reader.handler.evidence.PreviewSourceLineage(baseline.SourceID)
	if baselineErr != nil || comparisonErr != nil || lineageErr != nil ||
		!reflect.DeepEqual(initialBaseline, currentBaseline) || !reflect.DeepEqual(initialComparison, currentComparison) ||
		!reflect.DeepEqual(lineage, currentLineage) {
		return watch.SourceImpactReferences{}, watch.ErrSnapshotMismatch
	}
	return watch.SourceImpactReferences{
		BaselineSourceID: baseline.SourceID, BaselineSHA256: baseline.SHA256,
		ComparisonSourceID: comparison.SourceID, ComparisonSHA256: comparison.SHA256,
		LineagePath: path, Complete: false,
		Assertions: []watch.ImpactAssertionReference{}, Operations: []watch.ImpactOperationReference{},
	}, nil
}
