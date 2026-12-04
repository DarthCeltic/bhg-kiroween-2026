package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRepositoryRegistryReopenRecoversChangedDigestAndExactF20References(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	disk := &syntheticRegistryDisk{}
	repository := openSyntheticRegistryRepository(disk)
	registry, err := OpenRepositoryRegistry(ctx, repository)
	if err != nil {
		t.Fatalf("OpenRepositoryRegistry(empty): %v", err)
	}
	registry.now = func() time.Time { return time.Date(2026, time.November, 5, 19, 0, 0, 0, time.UTC) }
	baseline := snapshot("src_before", strings.Repeat("a", 64))
	entry, created, err := registry.Register(ctx, "Synthetic agreement", baseline)
	if err != nil || !created || entry.Retention != RegistryRetentionLabel {
		t.Fatalf("Register(baseline) = (%+v, %t, %v), want new synthetic-repository record", entry, created, err)
	}
	changed := snapshot("src_amended", strings.Repeat("b", 64))
	impact := testSourceImpactReferences(baseline, changed)
	updated, added, err := registry.ClassifySource(ctx, entry.ID, entry.Revision, changed, &impact)
	if err != nil || !added || updated.LastClassification != ClassificationChanged || updated.CurrentVersion != 2 || len(updated.Changes) != 1 {
		t.Fatalf("ClassifySource(changed) = (%+v, %t, %v), want one changed source version", updated, added, err)
	}
	if updated.Changes[0].ImpactReferences == nil || !equalSourceImpactReferences(*updated.Changes[0].ImpactReferences, impact) {
		t.Fatalf("retained F20 impact references = %+v, want exact synthetic F20 snapshot %+v", updated.Changes[0].ImpactReferences, impact)
	}
	encoded, err := json.Marshal(updated)
	if err != nil {
		t.Fatalf("marshal synthetic Watch result: %v", err)
	}
	for _, forbidden := range []string{baseline.Filename, changed.Filename, "Synthetic amendment body", "private quote", "recipient@example.test"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("repository Watch projection exposed %q: %s", forbidden, encoded)
		}
	}
	if err := repository.Close(); err != nil {
		t.Fatalf("close synthetic Watch repository: %v", err)
	}

	reopenedRepository := openSyntheticRegistryRepository(disk)
	reopened, err := OpenRepositoryRegistry(ctx, reopenedRepository)
	if err != nil {
		t.Fatalf("OpenRepositoryRegistry(reopen): %v", err)
	}
	reopened.now = func() time.Time { return time.Date(2026, time.November, 5, 19, 1, 0, 0, time.UTC) }
	recovered, err := reopened.Get(ctx, entry.ID)
	if err != nil || recovered.LastClassification != ClassificationChanged || recovered.CurrentVersion != 2 || len(recovered.Versions) != 2 || len(recovered.Changes) != 1 {
		t.Fatalf("Get(after reopen) = (%+v, %v), want changed source and one retained impact record", recovered, err)
	}
	recoveredImpact := recovered.Changes[0].ImpactReferences
	if recoveredImpact == nil || !equalSourceImpactReferences(*recoveredImpact, impact) ||
		recovered.Versions[0].SourceID != baseline.SourceID || recovered.Versions[0].SHA256 != baseline.SHA256 ||
		recovered.Versions[1].SourceID != changed.SourceID || recovered.Versions[1].SHA256 != changed.SHA256 {
		t.Fatalf("recovered source/impact references = %+v / %+v, want exact baseline, changed digest, assertion, and operation links", recovered.Versions, recoveredImpact)
	}
	beforeReplay := syntheticRegistryRevision(t, disk)
	replay, added, err := reopened.ClassifySource(ctx, entry.ID, recovered.Revision, changed, recoveredImpact)
	if err != nil || added || replay.CurrentVersion != 2 || !equalSourceImpactReferences(*replay.Changes[0].ImpactReferences, impact) {
		t.Fatalf("ClassifySource(replay after reopen) = (%+v, %t, %v), want idempotent retained change", replay, added, err)
	}
	if afterReplay := syntheticRegistryRevision(t, disk); afterReplay != beforeReplay {
		t.Errorf("repository checkpoint revision changed on exact replay: %d -> %d", beforeReplay, afterReplay)
	}
	revoked, err := reopened.SetState(ctx, entry.ID, replay.Revision, StateRevoked)
	if err != nil || revoked.State != StateRevoked {
		t.Fatalf("SetState(revoked) = (%+v, %v), want persisted revoked state", revoked, err)
	}
	if err := reopenedRepository.Close(); err != nil {
		t.Fatalf("close reopened synthetic Watch repository: %v", err)
	}
	revokedRepository := openSyntheticRegistryRepository(disk)
	revokedRegistry, err := OpenRepositoryRegistry(ctx, revokedRepository)
	if err != nil {
		t.Fatalf("OpenRepositoryRegistry(revoked reopen): %v", err)
	}
	revokedAfterReopen, err := revokedRegistry.Get(ctx, entry.ID)
	if err != nil || revokedAfterReopen.State != StateRevoked || revokedAfterReopen.Revision != revoked.Revision {
		t.Fatalf("Get(revoked after reopen) = (%+v, %v), want exact revoked checkpoint", revokedAfterReopen, err)
	}
	newSnapshot := snapshot("src_later", strings.Repeat("c", 64))
	if _, _, err := revokedRegistry.ClassifySource(ctx, entry.ID, revokedAfterReopen.Revision, newSnapshot, nil); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("ClassifySource(after persisted revoke) error = %v, want ErrStateConflict", err)
	}
	if err := revokedRepository.Close(); err != nil {
		t.Fatalf("close revoked synthetic Watch repository: %v", err)
	}
}

func TestRepositoryRegistryRejectsMissingOrMismatchedImpactWithoutMutation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	disk := &syntheticRegistryDisk{}
	repository := openSyntheticRegistryRepository(disk)
	registry, err := OpenRepositoryRegistry(ctx, repository)
	if err != nil {
		t.Fatal(err)
	}
	baseline := snapshot("src_before", strings.Repeat("c", 64))
	entry, _, err := registry.Register(ctx, "Synthetic agreement", baseline)
	if err != nil {
		t.Fatal(err)
	}
	changed := snapshot("src_changed", strings.Repeat("d", 64))
	if _, _, err := registry.ClassifySource(ctx, entry.ID, entry.Revision, changed, nil); !errors.Is(err, ErrImpactReferencesNeeded) {
		t.Fatalf("ClassifySource(changed without F20 refs) error = %v, want ErrImpactReferencesNeeded", err)
	}
	badImpact := testSourceImpactReferences(baseline, changed)
	badImpact.Operations[0].Evidence[0].SourceSHA256 = strings.Repeat("e", 64)
	if _, _, err := registry.ClassifySource(ctx, entry.ID, entry.Revision, changed, &badImpact); !errors.Is(err, ErrInvalidImpactReferences) {
		t.Fatalf("ClassifySource(mismatched operation evidence) error = %v, want ErrInvalidImpactReferences", err)
	}
	unchanged := snapshot("src_same", baseline.SHA256)
	if _, _, err := registry.ClassifySource(ctx, entry.ID, entry.Revision, unchanged, &badImpact); !errors.Is(err, ErrInvalidImpactReferences) {
		t.Fatalf("ClassifySource(unchanged with stale F20 refs) error = %v, want ErrInvalidImpactReferences", err)
	}
	current, err := registry.Get(ctx, entry.ID)
	if err != nil || current.Revision != entry.Revision || current.CurrentVersion != 1 || len(current.Changes) != 0 {
		t.Fatalf("Watch after rejected impact input = (%+v, %v), want unchanged baseline", current, err)
	}
}

func TestRepositoryRegistryClassifiesUnchangedDigestWithoutImpactSnapshot(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	disk := &syntheticRegistryDisk{}
	repository := openSyntheticRegistryRepository(disk)
	registry, err := OpenRepositoryRegistry(ctx, repository)
	if err != nil {
		t.Fatal(err)
	}
	baseline := snapshot("src_baseline", strings.Repeat("4", 64))
	entry, _, err := registry.Register(ctx, "Synthetic unchanged", baseline)
	if err != nil {
		t.Fatal(err)
	}
	sameDigest := snapshot("src_reimported", baseline.SHA256)
	updated, added, err := registry.ClassifySource(ctx, entry.ID, entry.Revision, sameDigest, nil)
	if err != nil || !added || updated.LastClassification != ClassificationUnchanged ||
		updated.CurrentVersion != 2 || len(updated.Changes) != 1 || updated.Changes[0].ImpactReferences != nil {
		t.Fatalf("ClassifySource(same digest) = (%+v, %t, %v), want an unchanged reference without F20 impact data", updated, added, err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenRepositoryRegistry(ctx, openSyntheticRegistryRepository(disk))
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopened.Get(ctx, entry.ID)
	if err != nil || recovered.LastClassification != ClassificationUnchanged || recovered.Changes[0].Classification != ClassificationUnchanged ||
		recovered.Changes[0].ImpactReferences != nil {
		t.Fatalf("Get(unchanged after reopen) = (%+v, %v), want unchanged classification and no stale impact references", recovered, err)
	}
}

func TestRepositoryRegistryChecksStateAndExactDigestBeforeCommittingSourceRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	disk := &syntheticRegistryDisk{}
	repository := openSyntheticRegistryRepository(disk)
	registry, err := OpenRepositoryRegistry(ctx, repository)
	if err != nil {
		t.Fatal(err)
	}
	baseline := snapshot("src_baseline", strings.Repeat("6", 64))
	entry, _, err := registry.Register(ctx, "Synthetic gated reader", baseline)
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	changed := snapshot("src_changed", strings.Repeat("7", 64))
	if _, _, err := registry.ClassifySourceWithLoader(ctx, entry.ID, entry.Revision, changed.SourceID, changed.SHA256,
		func() (SnapshotRef, error) {
			reads++
			loaded := changed
			loaded.SHA256 = strings.Repeat("8", 64)
			return loaded, nil
		}, nil); !errors.Is(err, ErrSnapshotMismatch) {
		t.Fatalf("ClassifySourceWithLoader(mismatched digest) error = %v, want ErrSnapshotMismatch", err)
	}
	if reads != 1 {
		t.Fatalf("source loader calls after active exact selection = %d, want one", reads)
	}
	paused, err := registry.SetState(ctx, entry.ID, entry.Revision, StatePaused)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := registry.ClassifySourceWithLoader(ctx, entry.ID, paused.Revision, "src_after_pause", strings.Repeat("9", 64),
		func() (SnapshotRef, error) {
			reads++
			return snapshot("src_after_pause", strings.Repeat("9", 64)), nil
		}, nil); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("ClassifySourceWithLoader(paused) error = %v, want ErrStateConflict", err)
	}
	if reads != 1 {
		t.Fatalf("source loader calls after pause = %d, want no additional local read", reads)
	}
	current, err := registry.Get(ctx, entry.ID)
	if err != nil || current.CurrentVersion != 1 || len(current.Changes) != 0 {
		t.Fatalf("Watch after rejected source reads = (%+v, %v), want baseline unchanged", current, err)
	}
}

func TestRepositoryRegistryImpactReaderRunsOnlyForActiveExactChangedSnapshot(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repository := openSyntheticRegistryRepository(&syntheticRegistryDisk{})
	registry, err := OpenRepositoryRegistry(ctx, repository)
	if err != nil {
		t.Fatal(err)
	}
	baseline := snapshot("src_impact_gate_baseline", strings.Repeat("a", 64))
	entry, _, err := registry.Register(ctx, "Synthetic impact gate", baseline)
	if err != nil {
		t.Fatal(err)
	}
	changed := snapshot("src_impact_gate_changed", strings.Repeat("b", 64))
	loadCalls, impactCalls := 0, 0
	updated, added, err := registry.ClassifySourceWithImpactReader(ctx, entry.ID, entry.Revision, changed.SourceID, changed.SHA256,
		func() (SnapshotRef, error) {
			loadCalls++
			return changed, nil
		}, func(gotBaseline, gotComparison SnapshotRef) (SourceImpactReferences, error) {
			impactCalls++
			if gotBaseline.SourceID != baseline.SourceID || gotBaseline.SHA256 != baseline.SHA256 ||
				gotComparison.SourceID != changed.SourceID || gotComparison.SHA256 != changed.SHA256 {
				t.Fatalf("impact query pair = (%+v, %+v), want exact baseline/comparison references", gotBaseline, gotComparison)
			}
			impact := testSourceImpactReferences(baseline, changed)
			return impact, nil
		})
	if err != nil || !added || updated.LastClassification != ClassificationChanged || loadCalls != 1 || impactCalls != 1 {
		t.Fatalf("ClassifySourceWithImpactReader(active) = (%+v, %t, %v), reads=(%d,%d); want one exact source and impact read", updated, added, err, loadCalls, impactCalls)
	}

	paused, err := registry.SetState(ctx, entry.ID, updated.Revision, StatePaused)
	if err != nil {
		t.Fatal(err)
	}
	blocked := snapshot("src_impact_gate_after_pause", strings.Repeat("c", 64))
	_, _, err = registry.ClassifySourceWithImpactReader(ctx, entry.ID, paused.Revision, blocked.SourceID, blocked.SHA256,
		func() (SnapshotRef, error) {
			loadCalls++
			return blocked, nil
		}, func(SnapshotRef, SnapshotRef) (SourceImpactReferences, error) {
			impactCalls++
			return SourceImpactReferences{}, nil
		})
	if !errors.Is(err, ErrStateConflict) || loadCalls != 1 || impactCalls != 1 {
		t.Fatalf("ClassifySourceWithImpactReader(paused) error=%v reads=(%d,%d); want state conflict before any source or impact read", err, loadCalls, impactCalls)
	}
}

func TestRepositoryRegistryRejectsMalformedCheckpointInsteadOfStartingEmpty(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	disk := &syntheticRegistryDisk{}
	repository := openSyntheticRegistryRepository(disk)
	registry, err := OpenRepositoryRegistry(ctx, repository)
	if err != nil {
		t.Fatal(err)
	}
	baseline := snapshot("src_before", strings.Repeat("f", 64))
	entry, _, err := registry.Register(ctx, "Synthetic agreement", baseline)
	if err != nil {
		t.Fatal(err)
	}
	changed := snapshot("src_after", strings.Repeat("1", 64))
	impact := testSourceImpactReferences(baseline, changed)
	if _, _, err := registry.ClassifySource(ctx, entry.ID, entry.Revision, changed, &impact); err != nil {
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	disk.mu.Lock()
	var checkpoint RegistryCheckpoint
	if err := json.Unmarshal(disk.data, &checkpoint); err != nil {
		disk.mu.Unlock()
		t.Fatalf("decode synthetic checkpoint for corruption fixture: %v", err)
	}
	checkpoint.Watches[0].Changes[0].ImpactReferences.Operations[0].Evidence[0].SourceSHA256 = strings.Repeat("2", 64)
	checkpoint.Watches[0].Versions[1].SHA256 = strings.Repeat("3", 64)
	disk.data, err = json.Marshal(checkpoint)
	disk.mu.Unlock()
	if err != nil {
		t.Fatalf("encode malformed synthetic checkpoint fixture: %v", err)
	}
	if _, err := OpenRepositoryRegistry(ctx, openSyntheticRegistryRepository(disk)); !errors.Is(err, ErrMalformedCheckpoint) {
		t.Fatalf("OpenRepositoryRegistry(malformed impact binding) error = %v, want ErrMalformedCheckpoint and no empty fallback", err)
	}
	disk.mu.Lock()
	disk.data = []byte("{malformed checkpoint")
	disk.mu.Unlock()
	if _, err := OpenRepositoryRegistry(ctx, openSyntheticRegistryRepository(disk)); !errors.Is(err, ErrMalformedCheckpoint) {
		t.Fatalf("OpenRepositoryRegistry(invalid checkpoint encoding) error = %v, want ErrMalformedCheckpoint and no empty fallback", err)
	}
}

func testSourceImpactReferences(baseline, comparison SnapshotRef) SourceImpactReferences {
	return SourceImpactReferences{
		BaselineSourceID: baseline.SourceID, BaselineSHA256: baseline.SHA256,
		ComparisonSourceID: comparison.SourceID, ComparisonSHA256: comparison.SHA256,
		LineagePath: []string{baseline.SourceID, comparison.SourceID}, Complete: true,
		Assertions: []ImpactAssertionReference{
			{AssertionID: "ast_original", Version: 1, SourceID: baseline.SourceID, SourceSHA256: baseline.SHA256,
				Path: []string{baseline.SourceID}, QuoteStatus: "unique", PotentiallyAffected: true},
			{AssertionID: "ast_amended", Version: 2, SourceID: comparison.SourceID, SourceSHA256: comparison.SHA256,
				Path: []string{baseline.SourceID, comparison.SourceID}, QuoteStatus: "not_compared", PotentiallyAffected: true},
		},
		Operations: []ImpactOperationReference{{
			OperationID: "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AuthorizationStatus: "revoked", ExecutionStatus: "blocked",
			Evidence: []ImpactOperationEvidenceReference{{
				AssertionID: "ast_original", Version: 1, CurrentVersion: 1, CurrentVersionMatch: true, CurrentSourceMatch: true,
				SourceID: baseline.SourceID, SourceSHA256: baseline.SHA256,
			}},
		}},
	}
}

func equalSourceImpactReferences(left, right SourceImpactReferences) bool {
	return reflect.DeepEqual(left, right)
}

func syntheticRegistryRevision(t *testing.T, disk *syntheticRegistryDisk) uint64 {
	t.Helper()
	disk.mu.Lock()
	defer disk.mu.Unlock()
	var checkpoint RegistryCheckpoint
	if err := json.Unmarshal(disk.data, &checkpoint); err != nil {
		t.Fatalf("decode synthetic Watch checkpoint: %v", err)
	}
	return checkpoint.Revision
}

type syntheticRegistryDisk struct {
	mu   sync.Mutex
	data []byte
}

type syntheticRegistryRepository struct {
	disk   *syntheticRegistryDisk
	closed bool
}

var _ RegistryRepository = (*syntheticRegistryRepository)(nil)

func openSyntheticRegistryRepository(disk *syntheticRegistryDisk) *syntheticRegistryRepository {
	return &syntheticRegistryRepository{disk: disk}
}

func (r *syntheticRegistryRepository) Load(_ context.Context) (RegistryCheckpoint, error) {
	if r == nil || r.disk == nil || r.closed {
		return RegistryCheckpoint{}, ErrRegistryUnavailable
	}
	r.disk.mu.Lock()
	defer r.disk.mu.Unlock()
	if len(r.disk.data) == 0 {
		return RegistryCheckpoint{SchemaVersion: RegistryCheckpointVersion, Watches: []RepositoryWatch{}}, nil
	}
	var checkpoint RegistryCheckpoint
	if err := json.Unmarshal(r.disk.data, &checkpoint); err != nil {
		return RegistryCheckpoint{}, fmt.Errorf("%w: decode synthetic checkpoint: %v", ErrMalformedCheckpoint, err)
	}
	return checkpoint, nil
}

func (r *syntheticRegistryRepository) CompareAndSwap(_ context.Context, expectedRevision uint64, next RegistryCheckpoint) error {
	if r == nil || r.disk == nil || r.closed {
		return ErrRegistryUnavailable
	}
	r.disk.mu.Lock()
	defer r.disk.mu.Unlock()
	currentRevision := uint64(0)
	if len(r.disk.data) > 0 {
		var current RegistryCheckpoint
		if err := json.Unmarshal(r.disk.data, &current); err != nil {
			return ErrMalformedCheckpoint
		}
		currentRevision = current.Revision
	}
	if currentRevision != expectedRevision || next.Revision != expectedRevision+1 {
		return ErrRevisionConflict
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return err
	}
	r.disk.data = encoded
	return nil
}

func (r *syntheticRegistryRepository) Close() error {
	if r == nil {
		return nil
	}
	r.closed = true
	return nil
}
