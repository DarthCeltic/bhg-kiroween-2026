package watch

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestRegisterAndClassifyExplicitSnapshotVersions(t *testing.T) {
	t.Parallel()
	registry := NewSessionRegistry()
	baseline := snapshot("src-before", strings.Repeat("a", 64))
	entry, created, err := registry.Register(" Vendor agreement ", baseline)
	if err != nil || !created {
		t.Fatalf("Register() = (%+v, %t, %v), want new record", entry, created, err)
	}
	if entry.Label != "Vendor agreement" || entry.State != StateActive || entry.CurrentVersion != 1 || entry.Revision != 1 ||
		entry.LastClassification != ClassificationBaseline || entry.Retention != RetentionSessionOnly || len(entry.Versions) != 1 {
		t.Fatalf("initial entry = %+v, want trimmed session-only baseline", entry)
	}

	unchanged, created, err := registry.AddVersion(entry.ID, entry.Revision, snapshot("src-same", strings.Repeat("a", 64)))
	if err != nil || !created || unchanged.CurrentVersion != 2 || unchanged.LastClassification != ClassificationUnchanged {
		t.Fatalf("AddVersion(same digest) = (%+v, %t, %v), want an unchanged second version", unchanged, created, err)
	}
	changed, created, err := registry.AddVersion(entry.ID, unchanged.Revision, snapshot("src-new", strings.Repeat("b", 64)))
	if err != nil || !created || changed.CurrentVersion != 3 || changed.LastClassification != ClassificationChanged {
		t.Fatalf("AddVersion(new digest) = (%+v, %t, %v), want changed third version", changed, created, err)
	}
	if !strings.EqualFold(changed.Versions[0].SHA256, strings.Repeat("a", 64)) || changed.Versions[2].SourceID != "src-new" {
		t.Fatalf("version history = %+v, want immutable source references retained", changed.Versions)
	}
}

func TestCurrentChangedPairRequiresUniqueLatestRevision(t *testing.T) {
	t.Parallel()
	registry := NewSessionRegistry()
	prior, _, err := registry.Register("Synthetic sequence", snapshot("source-prior-a", strings.Repeat("b", 64)))
	if err != nil {
		t.Fatalf("register prior A: %v", err)
	}
	baseline, _, err := registry.AddVersion(prior.ID, prior.Revision, snapshot("source-b", strings.Repeat("a", 64)))
	if err != nil {
		t.Fatalf("record B: %v", err)
	}
	latest, _, err := registry.AddVersion(prior.ID, baseline.Revision, snapshot("source-reverted-a", strings.Repeat("b", 64)))
	if err != nil {
		t.Fatalf("record reverted A: %v", err)
	}
	before, after := latest.Versions[1], latest.Versions[2]
	pair := CurrentChangedPair{
		WatchID: latest.ID, Revision: latest.Revision,
		BaselineVersionID: before.VersionID, BaselineSourceID: before.SourceID, BaselineSHA256: before.SHA256,
		ComparisonVersionID: after.VersionID, ComparisonSourceID: after.SourceID, ComparisonSHA256: after.SHA256,
	}
	actions := 0
	action := func() error { actions++; return nil }
	if err := registry.WithCurrentChangedPair(pair, action); err != nil || actions != 1 {
		t.Fatalf("exact B-to-A pair action = %v, count %d; want one", err, actions)
	}
	duplicate, _, err := registry.Register("Other synthetic sequence", snapshot(before.SourceID, before.SHA256))
	if err != nil {
		t.Fatalf("register duplicate baseline: %v", err)
	}
	duplicate, _, err = registry.AddVersion(duplicate.ID, duplicate.Revision, snapshot(after.SourceID, after.SHA256))
	if err != nil {
		t.Fatalf("record duplicate latest pair: %v", err)
	}
	if err := registry.WithCurrentChangedPair(pair, action); !errors.Is(err, ErrRevisionConflict) || actions != 1 {
		t.Fatalf("ambiguous latest pair action = %v, count %d; want denial", err, actions)
	}
	if _, err := registry.SetState(duplicate.ID, duplicate.Revision, StatePaused); err != nil {
		t.Fatalf("pause duplicate Watch: %v", err)
	}
	if err := registry.WithCurrentChangedPair(pair, action); err != nil || actions != 2 {
		t.Fatalf("unambiguous pair after pause = %v, count %d; want one further action", err, actions)
	}
	if _, _, err := registry.AddVersion(latest.ID, latest.Revision, snapshot("source-later", strings.Repeat("c", 64))); err != nil {
		t.Fatalf("record later version: %v", err)
	}
	if err := registry.WithCurrentChangedPair(pair, action); !errors.Is(err, ErrRevisionConflict) || actions != 2 {
		t.Fatalf("stale revision action = %v, count %d; want denial", err, actions)
	}
}

func TestRegisterAndVersionReplayAreIdempotentAndDefensive(t *testing.T) {
	t.Parallel()
	registry := NewSessionRegistry()
	first, created, err := registry.Register("Agreement", snapshot("src-1", strings.Repeat("a", 64)))
	if err != nil || !created {
		t.Fatalf("Register() = (%+v, %t, %v), want created", first, created, err)
	}
	replay, created, err := registry.Register("Agreement", snapshot("src-1", strings.Repeat("a", 64)))
	if err != nil || created || replay.ID != first.ID {
		t.Fatalf("Register() replay = (%+v, %t, %v), want same record", replay, created, err)
	}
	second, created, err := registry.AddVersion(first.ID, first.Revision, snapshot("src-2", strings.Repeat("b", 64)))
	if err != nil || !created {
		t.Fatalf("AddVersion() = (%+v, %t, %v), want new source version", second, created, err)
	}
	replay, created, err = registry.AddVersion(first.ID, first.Revision, snapshot("src-2", strings.Repeat("b", 64)))
	if err != nil || created || replay.CurrentVersion != 2 {
		t.Fatalf("AddVersion() replay = (%+v, %t, %v), want idempotent current record", replay, created, err)
	}
	replay.Versions[0].Filename = "mutated"
	if registry.List()[0].Versions[0].Filename == "mutated" {
		t.Fatal("returned version slice mutation escaped into registry state")
	}
}

func TestRegistryRequiresCurrentRevisionAndRejectsConflictingSourceIdentity(t *testing.T) {
	t.Parallel()
	registry := NewSessionRegistry()
	entry, _, err := registry.Register("Agreement", snapshot("src-1", strings.Repeat("a", 64)))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := registry.AddVersion(entry.ID, entry.Revision+1, snapshot("src-2", strings.Repeat("b", 64))); !errors.Is(err, ErrRevisionConflict) {
		t.Errorf("AddVersion(stale revision) error = %v, want ErrRevisionConflict", err)
	}
	if _, _, err := registry.AddVersion(entry.ID, entry.Revision, snapshot("src-1", strings.Repeat("b", 64))); !errors.Is(err, ErrSourceConflict) {
		t.Errorf("AddVersion(conflicting source identity) error = %v, want ErrSourceConflict", err)
	}
}

func TestPauseResumeAndRevokeControlFurtherVersionIntake(t *testing.T) {
	t.Parallel()
	registry := NewSessionRegistry()
	entry, _, err := registry.Register("Agreement", snapshot("src-1", strings.Repeat("a", 64)))
	if err != nil {
		t.Fatal(err)
	}
	paused, err := registry.SetState(entry.ID, entry.Revision, StatePaused)
	if err != nil || paused.State != StatePaused || paused.Revision != entry.Revision+1 {
		t.Fatalf("SetState(paused) = (%+v, %v), want paused and revision increment", paused, err)
	}
	if _, _, err := registry.AddVersion(entry.ID, paused.Revision, snapshot("src-2", strings.Repeat("b", 64))); !errors.Is(err, ErrStateConflict) {
		t.Errorf("AddVersion(paused) error = %v, want ErrStateConflict", err)
	}
	active, err := registry.SetState(entry.ID, paused.Revision, StateActive)
	if err != nil || active.State != StateActive {
		t.Fatalf("SetState(active) = (%+v, %v), want resumed", active, err)
	}
	revoked, err := registry.SetState(entry.ID, active.Revision, StateRevoked)
	if err != nil || revoked.State != StateRevoked {
		t.Fatalf("SetState(revoked) = (%+v, %v), want revoked", revoked, err)
	}
	if _, err := registry.SetState(entry.ID, revoked.Revision, StateActive); !errors.Is(err, ErrStateConflict) {
		t.Errorf("SetState(active after revocation) error = %v, want ErrStateConflict", err)
	}
	if _, _, err := registry.AddVersion(entry.ID, revoked.Revision, snapshot("src-3", strings.Repeat("c", 64))); !errors.Is(err, ErrStateConflict) {
		t.Errorf("AddVersion(revoked) error = %v, want ErrStateConflict", err)
	}
}

func TestAddVersionWithLoaderRejectsInactiveOrStaleUpdatesBeforeReading(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name    string
		state   string
		stale   bool
		wantErr error
	}{
		{name: "paused", state: StatePaused, wantErr: ErrStateConflict},
		{name: "revoked", state: StateRevoked, wantErr: ErrStateConflict},
		{name: "stale revision", state: StateActive, stale: true, wantErr: ErrRevisionConflict},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			registry := NewSessionRegistry()
			entry, _, err := registry.Register("Agreement", snapshot("src-1", strings.Repeat("a", 64)))
			if err != nil {
				t.Fatal(err)
			}
			if testCase.state != StateActive {
				entry, err = registry.SetState(entry.ID, entry.Revision, testCase.state)
				if err != nil {
					t.Fatal(err)
				}
			}
			expectedRevision := entry.Revision
			if testCase.stale {
				entry, err = registry.SetState(entry.ID, entry.Revision, StatePaused)
				if err != nil {
					t.Fatal(err)
				}
				entry, err = registry.SetState(entry.ID, entry.Revision, StateActive)
				if err != nil {
					t.Fatal(err)
				}
				expectedRevision = 1
			}
			reads := 0
			_, _, err = registry.AddVersionWithLoader(entry.ID, expectedRevision, "src-2", strings.Repeat("b", 64), func() (SnapshotRef, error) {
				reads++
				return snapshot("src-2", strings.Repeat("b", 64)), nil
			})
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("AddVersionWithLoader() error = %v, want %v", err, testCase.wantErr)
			}
			if reads != 0 {
				t.Fatalf("loader called %d times, want no source read", reads)
			}
		})
	}
}

func TestAddVersionWithLoaderReadsOnlyForNewActiveVersion(t *testing.T) {
	t.Parallel()
	registry := NewSessionRegistry()
	entry, _, err := registry.Register("Agreement", snapshot("src-1", strings.Repeat("a", 64)))
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	load := func() (SnapshotRef, error) {
		reads++
		return snapshot("src-2", strings.Repeat("b", 64)), nil
	}
	added, created, err := registry.AddVersionWithLoader(entry.ID, entry.Revision, "src-2", strings.Repeat("b", 64), load)
	if err != nil || !created || added.CurrentVersion != 2 || added.LastClassification != ClassificationChanged || reads != 1 {
		t.Fatalf("AddVersionWithLoader(new) = (%+v, %t, %v), reads %d; want changed v2 with one read", added, created, err, reads)
	}
	replay, created, err := registry.AddVersionWithLoader(entry.ID, entry.Revision, "src-2", strings.Repeat("b", 64), load)
	if err != nil || created || replay.CurrentVersion != 2 || reads != 1 {
		t.Fatalf("AddVersionWithLoader(replay) = (%+v, %t, %v), reads %d; want idempotent replay without another read", replay, created, err, reads)
	}
}

func TestAddVersionWithNotifyQueuesOnlyChangedCurrentVersionAndReplaysWithoutRead(t *testing.T) {
	t.Parallel()
	registry := NewSessionRegistry()
	baseline, _, err := registry.Register("Agreement", snapshot("src-1", strings.Repeat("a", 64)))
	if err != nil {
		t.Fatalf("Register(baseline) error = %v, want nil", err)
	}
	if !strings.HasPrefix(baseline.Versions[0].VersionID, "version-") || len(baseline.Versions[0].VersionID) != len("version-")+32 {
		t.Fatalf("Register(baseline) version ID = %q, want opaque random version ID", baseline.Versions[0].VersionID)
	}
	reads := 0
	notifications := 0
	var notifiedVersionID string
	notify := func(got SessionWatch, previous, current SourceVersion) error {
		notifications++
		if got.State != StateActive || got.LastClassification != ClassificationChanged || current.Number != got.CurrentVersion || previous.SHA256 == current.SHA256 {
			t.Errorf("notify(%+v, %+v, %+v) saw non-current or unchanged state", got, previous, current)
		}
		notifiedVersionID = current.VersionID
		return nil
	}
	loadChanged := func() (SnapshotRef, error) {
		reads++
		return snapshot("src-2", strings.Repeat("b", 64)), nil
	}
	changed, added, notifyErr, err := registry.AddVersionWithLoaderAndNotify(baseline.ID, baseline.Revision, "src-2", strings.Repeat("b", 64), loadChanged, notify)
	if err != nil || notifyErr != nil || !added || notifications != 1 || reads != 1 || changed.LastClassification != ClassificationChanged {
		t.Fatalf("AddVersionWithLoaderAndNotify(changed) = (%+v, %t, %v, %v), notifications %d reads %d; want one changed version and notification", changed, added, notifyErr, err, notifications, reads)
	}
	firstVersionID := changed.Versions[len(changed.Versions)-1].VersionID
	if notifiedVersionID != firstVersionID {
		t.Fatalf("notify current version ID = %q, want %q", notifiedVersionID, firstVersionID)
	}

	replay, added, notifyErr, err := registry.AddVersionWithLoaderAndNotify(baseline.ID, baseline.Revision, "src-2", strings.Repeat("b", 64), loadChanged, notify)
	if err != nil || notifyErr != nil || added || notifications != 2 || reads != 1 || replay.CurrentVersion != 2 || len(replay.Versions) != 2 || replay.Versions[1].VersionID != firstVersionID {
		t.Fatalf("AddVersionWithLoaderAndNotify(replay) = (%+v, %t, %v, %v), notifications %d reads %d; want same version retried without reread", replay, added, notifyErr, err, notifications, reads)
	}

	unchanged, added, notifyErr, err := registry.AddVersionWithLoaderAndNotify(changed.ID, changed.Revision, "src-3", strings.Repeat("b", 64), func() (SnapshotRef, error) {
		reads++
		return snapshot("src-3", strings.Repeat("b", 64)), nil
	}, notify)
	if err != nil || notifyErr != nil || !added || notifications != 2 || unchanged.LastClassification != ClassificationUnchanged {
		t.Fatalf("AddVersionWithLoaderAndNotify(unchanged) = (%+v, %t, %v, %v), notifications %d; want no notification", unchanged, added, notifyErr, err, notifications)
	}
	if _, _, err := registry.NotifyCurrentChanged(unchanged.ID, notify); !errors.Is(err, ErrNoChangedVersion) {
		t.Fatalf("NotifyCurrentChanged(unchanged current) error = %v, want ErrNoChangedVersion", err)
	}
}

func TestNotifyCurrentChangedRejectsPausedAndRevokedEntries(t *testing.T) {
	t.Parallel()
	for _, state := range []string{StatePaused, StateRevoked} {
		t.Run(state, func(t *testing.T) {
			registry := NewSessionRegistry()
			entry, _, err := registry.Register("Agreement", snapshot("src-1", strings.Repeat("a", 64)))
			if err != nil {
				t.Fatalf("Register(baseline) error = %v, want nil", err)
			}
			entry, added, err := registry.AddVersion(entry.ID, entry.Revision, snapshot("src-2", strings.Repeat("b", 64)))
			if err != nil || !added {
				t.Fatalf("AddVersion(changed) = (%+v, %t, %v), want current changed version", entry, added, err)
			}
			entry, err = registry.SetState(entry.ID, entry.Revision, state)
			if err != nil {
				t.Fatalf("SetState(%q) error = %v, want nil", state, err)
			}
			notifications := 0
			_, notifyErr, err := registry.NotifyCurrentChanged(entry.ID, func(SessionWatch, SourceVersion, SourceVersion) error {
				notifications++
				return nil
			})
			if !errors.Is(err, ErrStateConflict) || notifyErr != nil || notifications != 0 {
				t.Fatalf("NotifyCurrentChanged(%q) = notify error %v, state error %v, callbacks %d; want state conflict and no callback", state, notifyErr, err, notifications)
			}
		})
	}
}

func TestAddVersionWithLoaderRejectsLoadedIdentityOrDigestMismatch(t *testing.T) {
	t.Parallel()
	registry := NewSessionRegistry()
	entry, _, err := registry.Register("Agreement", snapshot("src-1", strings.Repeat("a", 64)))
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = registry.AddVersionWithLoader(entry.ID, entry.Revision, "src-2", strings.Repeat("b", 64), func() (SnapshotRef, error) {
		return snapshot("src-2", strings.Repeat("c", 64)), nil
	})
	if !errors.Is(err, ErrSnapshotMismatch) {
		t.Fatalf("AddVersionWithLoader(mismatched digest) error = %v, want ErrSnapshotMismatch", err)
	}
	if got := registry.List()[0]; got.Revision != entry.Revision || got.CurrentVersion != 1 || len(got.Versions) != 1 {
		t.Fatalf("mismatched read changed registry state: %+v", got)
	}
}

func TestRegistryLimitsAndInvalidInputsFailClosed(t *testing.T) {
	t.Parallel()
	registry := NewSessionRegistry()
	if _, _, err := registry.Register("  ", snapshot("src-1", strings.Repeat("a", 64))); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("Register(blank label) error = %v, want ErrInvalidRequest", err)
	}
	if _, _, err := registry.Register("Agreement", snapshot("src-1", "not-a-digest")); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("Register(invalid digest) error = %v, want ErrInvalidRequest", err)
	}
	var entry SessionWatch
	for i := 0; i < MaxSessionWatches; i++ {
		var err error
		entry, _, err = registry.Register(fmt.Sprintf("Agreement %d", i), snapshot(fmt.Sprintf("src-%d", i), strings.Repeat("a", 64)))
		if err != nil {
			t.Fatalf("Register(%d) error = %v", i, err)
		}
	}
	if _, _, err := registry.Register("Overflow", snapshot("src-overflow", strings.Repeat("b", 64))); !errors.Is(err, ErrRegistryFull) {
		t.Errorf("Register(overflow) error = %v, want ErrRegistryFull", err)
	}
	for i := 2; i <= MaxSourceVersions; i++ {
		var err error
		entry, _, err = registry.AddVersion(entry.ID, entry.Revision, snapshot(fmt.Sprintf("src-overflow-%d", i), strings.Repeat(fmt.Sprintf("%x", i%16), 64)))
		if err != nil {
			t.Fatalf("AddVersion(%d) error = %v", i, err)
		}
	}
	if _, _, err := registry.AddVersion(entry.ID, entry.Revision, snapshot("src-version-overflow", strings.Repeat("f", 64))); !errors.Is(err, ErrVersionFull) {
		t.Errorf("AddVersion(overflow) error = %v, want ErrVersionFull", err)
	}
}

func snapshot(sourceID, digest string) SnapshotRef {
	return SnapshotRef{SourceID: sourceID, SHA256: digest, Filename: sourceID + ".txt", ByteLength: 42, ImportedAt: time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC)}
}
