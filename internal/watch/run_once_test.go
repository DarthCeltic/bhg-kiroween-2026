package watch

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRunOnceClassifiesExactImportedSnapshotWithCurrentGrant(t *testing.T) {
	t.Parallel()
	fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))

	got, err := fixture.scheduler.RunOnce(context.Background(), fixture.request)
	if err != nil {
		t.Fatalf("RunOnce(changed exact source) error = %v, want nil", err)
	}
	if got.Classification != ClassificationChanged || got.Revision != fixture.entry.Revision+1 || got.Replay ||
		got.BaselineSourceID != fixture.request.BaselineSourceID || got.BaselineSHA256 != fixture.request.BaselineSHA256 ||
		got.ComparisonSourceID != fixture.request.ComparisonSourceID || got.ComparisonSHA256 != fixture.request.ComparisonSHA256 ||
		got.Retention != RegistryRetentionLabel {
		t.Fatalf("RunOnce(changed exact source) = %+v, want changed exact references, next revision, and synthetic retention", got)
	}
	if fixture.snapshots.calls != 1 || fixture.impacts.calls != 1 || fixture.verifier.calls != 5 {
		t.Errorf("RunOnce(changed exact source) reads=(snapshot %d, impact %d), verifications=%d; want (1, 1), 5", fixture.snapshots.calls, fixture.impacts.calls, fixture.verifier.calls)
	}
	updated, err := fixture.registry.Get(context.Background(), fixture.entry.ID)
	if err != nil || updated.CurrentVersion != 2 || len(updated.Changes) != 1 {
		t.Fatalf("Get(after RunOnce) = (%+v, %v), want one retained version change", updated, err)
	}
	if updated.Changes[0].ImpactReferences == nil || !equalSourceImpactReferences(*updated.Changes[0].ImpactReferences, fixture.impact) {
		t.Errorf("RunOnce retained impact = %+v, want exact synthetic F20 references", updated.Changes[0].ImpactReferences)
	}
	if fixture.impacts.baseline.Filename != "" || fixture.impacts.comparison.Filename != "" {
		t.Errorf("ReadRunOnceImpact received filenames (%q, %q), want metadata-only snapshots", fixture.impacts.baseline.Filename, fixture.impacts.comparison.Filename)
	}
}

func TestRunOnceUnchangedSnapshotDoesNotReadImpact(t *testing.T) {
	t.Parallel()
	fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("a", 64))

	got, err := fixture.scheduler.RunOnce(context.Background(), fixture.request)
	if err != nil || got.Classification != ClassificationUnchanged || got.Revision != fixture.entry.Revision+1 {
		t.Fatalf("RunOnce(unchanged digest) = (%+v, %v), want unchanged next version", got, err)
	}
	if fixture.snapshots.calls != 1 || fixture.impacts.calls != 0 || fixture.verifier.calls != 3 {
		t.Errorf("RunOnce(unchanged digest) reads=(snapshot %d, impact %d), verifications=%d; want (1, 0), 3", fixture.snapshots.calls, fixture.impacts.calls, fixture.verifier.calls)
	}
}

func TestRunOnceDeniesMissingStaleMismatchedOrRevokedGrantBeforeRead(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(*VerifiedRunOnceGrant)
		useErr bool
	}{
		{name: "expired", mutate: func(g *VerifiedRunOnceGrant) {
			g.ExpiresAt = time.Date(2026, time.November, 6, 11, 59, 59, 0, time.UTC)
		}},
		{name: "revoked", mutate: func(g *VerifiedRunOnceGrant) { g.Active = false }},
		{name: "wrong watch", mutate: func(g *VerifiedRunOnceGrant) { g.WatchID = "watch_other" }},
		{name: "wrong source digest", mutate: func(g *VerifiedRunOnceGrant) { g.ComparisonSHA256 = strings.Repeat("c", 64) }},
		{name: "wrong scope", mutate: func(g *VerifiedRunOnceGrant) { g.Scope = "watch.source.write" }},
		{name: "wrong purpose", mutate: func(g *VerifiedRunOnceGrant) { g.Purpose = "watch.source.fetch" }},
		{name: "verifier has no current evidence", useErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
			if tt.useErr {
				fixture.verifier.err = errors.New("no current owner grant")
			} else {
				tt.mutate(&fixture.verifier.grant)
			}

			_, err := fixture.scheduler.RunOnce(context.Background(), fixture.request)
			if err == nil {
				t.Fatalf("RunOnce(%s grant) error = nil, want denial", tt.name)
			}
			if !tt.useErr && !errors.Is(err, ErrRunOnceGrantDenied) {
				t.Errorf("RunOnce(%s grant) error = %v, want ErrRunOnceGrantDenied", tt.name, err)
			}
			if fixture.snapshots.calls != 0 || fixture.impacts.calls != 0 {
				t.Errorf("RunOnce(%s grant) reads=(snapshot %d, impact %d), want (0, 0)", tt.name, fixture.snapshots.calls, fixture.impacts.calls)
			}
			updated, getErr := fixture.registry.Get(context.Background(), fixture.entry.ID)
			if getErr != nil || updated.Revision != fixture.entry.Revision || len(updated.Changes) != 0 {
				t.Errorf("Get(after %s grant denial) = (%+v, %v), want unchanged registry", tt.name, updated, getErr)
			}
		})
	}
}

func TestRunOnceRevalidatesGrantImmediatelyBeforeReadAndBeforeCommit(t *testing.T) {
	t.Parallel()
	t.Run("revoked before source read", func(t *testing.T) {
		t.Parallel()
		fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
		fixture.verifier.denyAtCall = 2

		_, err := fixture.scheduler.RunOnce(context.Background(), fixture.request)
		if !errors.Is(err, ErrRunOnceGrantDenied) {
			t.Fatalf("RunOnce(revoked before read) error = %v, want ErrRunOnceGrantDenied", err)
		}
		if fixture.snapshots.calls != 0 || fixture.impacts.calls != 0 {
			t.Errorf("RunOnce(revoked before read) reads=(snapshot %d, impact %d), want (0, 0)", fixture.snapshots.calls, fixture.impacts.calls)
		}
	})

	t.Run("revoked after source read", func(t *testing.T) {
		t.Parallel()
		fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
		fixture.verifier.denyAtCall = 3

		_, err := fixture.scheduler.RunOnce(context.Background(), fixture.request)
		if !errors.Is(err, ErrRunOnceGrantDenied) {
			t.Fatalf("RunOnce(revoked after read) error = %v, want ErrRunOnceGrantDenied", err)
		}
		if fixture.snapshots.calls != 1 || fixture.impacts.calls != 0 {
			t.Errorf("RunOnce(revoked after read) reads=(snapshot %d, impact %d), want (1, 0)", fixture.snapshots.calls, fixture.impacts.calls)
		}
		updated, getErr := fixture.registry.Get(context.Background(), fixture.entry.ID)
		if getErr != nil || updated.Revision != fixture.entry.Revision || len(updated.Changes) != 0 {
			t.Errorf("Get(after post-read revocation) = (%+v, %v), want unchanged registry", updated, getErr)
		}
	})

	t.Run("replaced grant before source read", func(t *testing.T) {
		t.Parallel()
		fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
		fixture.verifier.rotateAtCall = 2

		_, err := fixture.scheduler.RunOnce(context.Background(), fixture.request)
		if !errors.Is(err, ErrRunOnceGrantDenied) {
			t.Fatalf("RunOnce(replaced grant) error = %v, want ErrRunOnceGrantDenied", err)
		}
		if fixture.snapshots.calls != 0 || fixture.impacts.calls != 0 {
			t.Errorf("RunOnce(replaced grant) reads=(snapshot %d, impact %d), want (0, 0)", fixture.snapshots.calls, fixture.impacts.calls)
		}
	})
}

func TestRunOncePausedOrRevokedWatchDeniesBeforeGrantAndSourceRead(t *testing.T) {
	t.Parallel()
	for _, state := range []string{StatePaused, StateRevoked} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
			updated, err := fixture.registry.SetState(context.Background(), fixture.entry.ID, fixture.entry.Revision, state)
			if err != nil {
				t.Fatalf("SetState(%q) error = %v, want nil", state, err)
			}
			fixture.request.ExpectedRevision = updated.Revision

			_, err = fixture.scheduler.RunOnce(context.Background(), fixture.request)
			if !errors.Is(err, ErrStateConflict) {
				t.Fatalf("RunOnce(%q watch) error = %v, want ErrStateConflict", state, err)
			}
			if fixture.verifier.calls != 0 || fixture.snapshots.calls != 0 || fixture.impacts.calls != 0 {
				t.Errorf("RunOnce(%q watch) calls=(grant %d, snapshot %d, impact %d), want (0, 0, 0)", state, fixture.verifier.calls, fixture.snapshots.calls, fixture.impacts.calls)
			}
		})
	}
}

func TestRunOnceRejectsStaleFrontierAndMismatchedSnapshotWithoutMutation(t *testing.T) {
	t.Parallel()
	t.Run("stale revision", func(t *testing.T) {
		t.Parallel()
		fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
		fixture.request.ExpectedRevision++

		_, err := fixture.scheduler.RunOnce(context.Background(), fixture.request)
		if !errors.Is(err, ErrRunOnceStaleRequest) {
			t.Fatalf("RunOnce(stale revision) error = %v, want ErrRunOnceStaleRequest", err)
		}
		if fixture.verifier.calls != 0 || fixture.snapshots.calls != 0 {
			t.Errorf("RunOnce(stale revision) calls=(grant %d, snapshot %d), want (0, 0)", fixture.verifier.calls, fixture.snapshots.calls)
		}
	})

	t.Run("loader digest mismatch", func(t *testing.T) {
		t.Parallel()
		fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
		fixture.snapshots.snapshot.SHA256 = strings.Repeat("c", 64)

		_, err := fixture.scheduler.RunOnce(context.Background(), fixture.request)
		if !errors.Is(err, ErrSnapshotMismatch) {
			t.Fatalf("RunOnce(loader digest mismatch) error = %v, want ErrSnapshotMismatch", err)
		}
		updated, getErr := fixture.registry.Get(context.Background(), fixture.entry.ID)
		if getErr != nil || updated.Revision != fixture.entry.Revision || len(updated.Changes) != 0 {
			t.Errorf("Get(after loader mismatch) = (%+v, %v), want unchanged registry", updated, getErr)
		}
	})

	t.Run("impact reader failure", func(t *testing.T) {
		t.Parallel()
		fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
		fixture.impacts.err = errors.New("synthetic impact read failed")

		_, err := fixture.scheduler.RunOnce(context.Background(), fixture.request)
		if err == nil {
			t.Fatal("RunOnce(impact failure) error = nil, want fail-closed error")
		}
		updated, getErr := fixture.registry.Get(context.Background(), fixture.entry.ID)
		if getErr != nil || updated.Revision != fixture.entry.Revision || len(updated.Changes) != 0 {
			t.Errorf("Get(after impact failure) = (%+v, %v), want unchanged registry", updated, getErr)
		}
	})
}

func TestRunOnceExactRetryReturnsRetainedResultWithoutDuplicateReadOrVersion(t *testing.T) {
	t.Parallel()
	fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
	first, err := fixture.scheduler.RunOnce(context.Background(), fixture.request)
	if err != nil {
		t.Fatalf("RunOnce(first attempt) error = %v, want nil", err)
	}
	firstVerifierCalls := fixture.verifier.calls

	retry, err := fixture.scheduler.RunOnce(context.Background(), fixture.request)
	if err != nil || !retry.Replay || retry.Revision != first.Revision || retry.Classification != first.Classification {
		t.Fatalf("RunOnce(exact retry) = (%+v, %v), want retained replay of first result %+v", retry, err, first)
	}
	if fixture.verifier.calls != firstVerifierCalls || fixture.snapshots.calls != 1 || fixture.impacts.calls != 1 {
		t.Errorf("RunOnce(exact retry) calls=(grant %d, snapshot %d, impact %d), want no additional calls after first grant count %d", fixture.verifier.calls, fixture.snapshots.calls, fixture.impacts.calls, firstVerifierCalls)
	}
	updated, getErr := fixture.registry.Get(context.Background(), fixture.entry.ID)
	if getErr != nil || updated.CurrentVersion != 2 || len(updated.Changes) != 1 {
		t.Errorf("Get(after exact retry) = (%+v, %v), want exactly one retained version change", updated, getErr)
	}
}

func TestRunOnceCancelledContextDoesNotVerifyOrRead(t *testing.T) {
	t.Parallel()
	fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := fixture.scheduler.RunOnce(ctx, fixture.request)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("RunOnce(cancelled context) error = %v, want context.Canceled", err)
	}
	if fixture.verifier.calls != 0 || fixture.snapshots.calls != 0 || fixture.impacts.calls != 0 {
		t.Errorf("RunOnce(cancelled context) calls=(grant %d, snapshot %d, impact %d), want (0, 0, 0)", fixture.verifier.calls, fixture.snapshots.calls, fixture.impacts.calls)
	}
}

func TestRunOnceCancellationDuringSnapshotReadDoesNotCommit(t *testing.T) {
	t.Parallel()
	fixture := newRunOnceFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
	ctx, cancel := context.WithCancel(context.Background())
	fixture.snapshots.onRead = cancel

	_, err := fixture.scheduler.RunOnce(ctx, fixture.request)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("RunOnce(cancelled during read) error = %v, want context.Canceled", err)
	}
	if fixture.snapshots.calls != 1 || fixture.impacts.calls != 0 {
		t.Errorf("RunOnce(cancelled during read) reads=(snapshot %d, impact %d), want (1, 0)", fixture.snapshots.calls, fixture.impacts.calls)
	}
	updated, getErr := fixture.registry.Get(context.Background(), fixture.entry.ID)
	if getErr != nil || updated.Revision != fixture.entry.Revision || len(updated.Changes) != 0 {
		t.Errorf("Get(after cancellation during read) = (%+v, %v), want unchanged registry", updated, getErr)
	}
}

type runOnceFixture struct {
	registry  *RepositoryRegistry
	scheduler *RunOnceScheduler
	entry     RepositoryWatch
	request   RunOnceRequest
	impact    SourceImpactReferences
	verifier  *runOnceGrantVerifier
	snapshots *runOnceSnapshotReader
	impacts   *runOnceImpactReader
}

func newRunOnceFixture(t *testing.T, baselineDigest, comparisonDigest string) runOnceFixture {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, time.November, 6, 12, 0, 0, 0, time.UTC)
	disk := &syntheticRegistryDisk{}
	registry, err := OpenRepositoryRegistry(ctx, openSyntheticRegistryRepository(disk))
	if err != nil {
		t.Fatalf("OpenRepositoryRegistry(empty synthetic): %v", err)
	}
	registry.now = func() time.Time { return now }
	entry, created, err := registry.Register(ctx, "Synthetic agreement", snapshot("src_baseline", baselineDigest))
	if err != nil || !created {
		t.Fatalf("Register(baseline) = (%+v, %t, %v), want created Watch", entry, created, err)
	}
	request := RunOnceRequest{
		WatchID: entry.ID, ExpectedRevision: entry.Revision,
		BaselineSourceID: "src_baseline", BaselineSHA256: baselineDigest,
		ComparisonSourceID: "src_comparison", ComparisonSHA256: comparisonDigest,
	}
	verifier := &runOnceGrantVerifier{grant: VerifiedRunOnceGrant{
		GrantID: "grant_exact_watch_read", WatchID: request.WatchID, ExpectedRevision: request.ExpectedRevision,
		BaselineSourceID: request.BaselineSourceID, BaselineSHA256: request.BaselineSHA256,
		ComparisonSourceID: request.ComparisonSourceID, ComparisonSHA256: request.ComparisonSHA256,
		Scope: RunOnceSourceReadScope, Purpose: RunOncePurpose,
		IssuedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Minute), Active: true,
	}}
	snapshots := &runOnceSnapshotReader{snapshot: snapshot(request.ComparisonSourceID, comparisonDigest)}
	impact := testSourceImpactReferences(snapshot(request.BaselineSourceID, baselineDigest), snapshots.snapshot)
	impacts := &runOnceImpactReader{impact: impact}
	scheduler, err := NewRunOnceScheduler(registry, verifier, snapshots, impacts)
	if err != nil {
		t.Fatalf("NewRunOnceScheduler() error = %v, want nil", err)
	}
	scheduler.now = func() time.Time { return now }
	return runOnceFixture{registry: registry, scheduler: scheduler, entry: entry, request: request,
		impact: impact, verifier: verifier, snapshots: snapshots, impacts: impacts}
}

type runOnceGrantVerifier struct {
	grant        VerifiedRunOnceGrant
	err          error
	calls        int
	denyAtCall   int
	rotateAtCall int
}

func (v *runOnceGrantVerifier) VerifyRunOnceGrant(_ context.Context, request RunOnceRequest) (VerifiedRunOnceGrant, error) {
	v.calls++
	if v.err != nil {
		return VerifiedRunOnceGrant{}, v.err
	}
	grant := v.grant
	if v.denyAtCall == v.calls {
		grant.Active = false
	}
	if v.rotateAtCall == v.calls {
		grant.GrantID = "grant_replaced_during_run"
	}
	return grant, nil
}

type runOnceSnapshotReader struct {
	snapshot SnapshotRef
	err      error
	calls    int
	onRead   func()
}

func (r *runOnceSnapshotReader) ReadRunOnceSnapshot(_ context.Context, _ VerifiedRunOnceGrant) (SnapshotRef, error) {
	r.calls++
	if r.onRead != nil {
		r.onRead()
	}
	return r.snapshot, r.err
}

type runOnceImpactReader struct {
	impact     SourceImpactReferences
	err        error
	calls      int
	baseline   SnapshotRef
	comparison SnapshotRef
}

func (r *runOnceImpactReader) ReadRunOnceImpact(_ context.Context, _ VerifiedRunOnceGrant, baseline, comparison SnapshotRef) (SourceImpactReferences, error) {
	r.calls++
	r.baseline = baseline
	r.comparison = comparison
	return r.impact, r.err
}
