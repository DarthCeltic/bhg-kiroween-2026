package context

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

func continuitySnapshotForTest(t *testing.T, store *ContinuityStore) ([]ContinuityItem, uint64) {
	t.Helper()
	items, revision, err := store.Snapshot()
	if err != nil {
		t.Fatalf("ContinuityStore.Snapshot() error = %v, want nil", err)
	}
	return items, revision
}

func TestContinuityStoreImplementsSessionOnlyRepositoryContract(t *testing.T) {
	t.Parallel()

	var first ContinuitySessionRepository = NewContinuityStore()
	status := first.Status()
	if status.Persistence != ContinuityPersistenceSessionOnly || status.Durable {
		t.Fatalf("ContinuityStore.Status() = %+v, want session-only and non-durable", status)
	}
	if first.SessionID() == "" {
		t.Fatal("ContinuityStore.SessionID() is empty, want an ETag namespace")
	}
	if items, revision, err := first.Snapshot(); err != nil || len(items) != 0 || revision != 0 {
		t.Fatalf("fresh ContinuitySessionRepository.Snapshot() = %d items, revision %d, error %v; want empty revision-zero session", len(items), revision, err)
	}
	if _, err := first.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{Title: "Synthetic", Body: "Session-only contract fixture."}}); err != nil {
		t.Fatalf("ContinuitySessionRepository.Create() error = %v, want nil", err)
	}

	var second ContinuitySessionRepository = NewContinuityStore()
	if second.SessionID() == "" || second.SessionID() == first.SessionID() {
		t.Fatalf("fresh repository session ID = %q, want a new non-empty ETag namespace after restart", second.SessionID())
	}
	items, revision, err := second.Snapshot()
	if err != nil || len(items) != 0 || revision != 0 {
		t.Fatalf("fresh ContinuitySessionRepository.Snapshot() after recreation = %d items, revision %d, error %v; want no persisted item and revision zero", len(items), revision, err)
	}
}

func TestContinuityStoreCreatesRevisesDeletesAndClearsSessionItems(t *testing.T) {
	store := NewContinuityStore()
	first, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{Title: " First note ", Body: "Original wording"}})
	if err != nil {
		t.Fatalf("ContinuityStore.Create(note) error = %v, want nil", err)
	}
	if first.ID == "" || first.Kind != "note" || len(first.Versions) != 1 || first.Versions[0].Number != 1 || first.Versions[0].Title != "First note" || first.Versions[0].Body != "Original wording" {
		t.Fatalf("ContinuityStore.Create(note) = %#v, want normalized version 1", first)
	}

	revised, err := store.Revise(first.ID, ContinuityVersionInput{Title: "Updated note", Body: "Revised wording"})
	if err != nil {
		t.Fatalf("ContinuityStore.Revise(%q) error = %v, want nil", first.ID, err)
	}
	if len(revised.Versions) != 2 || revised.Versions[0].Body != "Original wording" || revised.Versions[1].Number != 2 || revised.Versions[1].Body != "Revised wording" {
		t.Fatalf("ContinuityStore.Revise(%q) = %#v, want both immutable wording versions", first.ID, revised)
	}
	if !revised.Versions[1].SavedAt.After(revised.Versions[0].SavedAt) && !revised.Versions[1].SavedAt.Equal(revised.Versions[0].SavedAt) {
		t.Errorf("ContinuityStore.Revise(%q) saved_at = %v, want timestamp no earlier than version 1 %v", first.ID, revised.Versions[1].SavedAt, revised.Versions[0].SavedAt)
	}

	second, err := store.Create(ContinuityInput{Kind: "plan", ContinuityVersionInput: ContinuityVersionInput{Title: "Plan", Body: "Step one"}})
	if err != nil {
		t.Fatalf("ContinuityStore.Create(plan) error = %v, want nil", err)
	}
	items := store.List()
	if len(items) != 2 || items[0].ID != second.ID || items[1].ID != first.ID {
		t.Fatalf("ContinuityStore.List() = %#v, want newest item first", items)
	}
	items[1].Versions[0].Body = "mutated caller copy"
	if got := store.List()[1].Versions[0].Body; got != "Original wording" {
		t.Errorf("ContinuityStore.List() returned aliased version body %q, want %q", got, "Original wording")
	}

	if err := store.Delete(first.ID); err != nil {
		t.Fatalf("ContinuityStore.Delete(%q) error = %v, want nil", first.ID, err)
	}
	if got := len(store.List()); got != 1 {
		t.Errorf("ContinuityStore.List() length after Delete = %d, want 1", got)
	}
	if got, err := store.Clear(); err != nil || got != 1 {
		t.Errorf("ContinuityStore.Clear() = %d, %v, want 1 removed item and nil error", got, err)
	}
	if got := len(store.List()); got != 0 {
		t.Errorf("ContinuityStore.List() length after Clear = %d, want 0", got)
	}
}

func TestContinuityStoreRetainsExactSourceProvenanceAcrossCorrections(t *testing.T) {
	store := NewContinuityStore()
	provided := &ContinuityProvenance{
		SourceID: "src_synthetic", SourceKind: "gmail", SourceRef: "gsrc_synthetic", MessageRef: "gmsg_synthetic",
		SourceSHA256: strings.Repeat("a", 64), MessageSHA256: strings.Repeat("d", 64), StartByte: 12, EndByte: 28,
		QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
	}
	item, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{
		Title: "Preference", Body: "I prefer a concise update.", Provenance: provided,
	}})
	if err != nil {
		t.Fatalf("Create(source-backed context) error = %v, want nil", err)
	}
	provided.SourceID = "mutated caller"
	if item.Versions[0].Provenance == nil || item.Versions[0].Provenance.SourceID != "src_synthetic" || item.Versions[0].Provenance.SourceRef != "gsrc_synthetic" || item.Versions[0].Provenance.MessageRef != "gmsg_synthetic" {
		t.Fatalf("created item provenance aliases caller input: %#v", item.Versions[0].Provenance)
	}

	items := store.List()
	items[0].Versions[0].Provenance.SourceID = "mutated snapshot"
	if got := store.List()[0].Versions[0].Provenance.SourceID; got != "src_synthetic" {
		t.Fatalf("List() exposed mutable source provenance %q", got)
	}

	revised, err := store.Revise(item.ID, ContinuityVersionInput{Title: "Preference", Body: "I prefer a concise weekly update."})
	if err != nil {
		t.Fatalf("Revise(source-backed context) error = %v, want nil", err)
	}
	if len(revised.Versions) != 2 || revised.Versions[0].Provenance == nil || revised.Versions[1].Provenance == nil ||
		revised.Versions[1].Provenance.SourceID != "src_synthetic" || revised.Versions[1].Provenance.SourceKind != "gmail" ||
		revised.Versions[1].Provenance.SourceRef != "gsrc_synthetic" || revised.Versions[1].Provenance.MessageRef != "gmsg_synthetic" ||
		revised.Versions[1].Provenance.SourceSHA256 != strings.Repeat("a", 64) || revised.Versions[1].Provenance.MessageSHA256 != strings.Repeat("d", 64) ||
		revised.Versions[1].Provenance.StartByte != 12 || revised.Versions[1].Provenance.EndByte != 28 ||
		revised.Versions[1].Provenance.ReviewState != "owner_corrected" {
		t.Fatalf("Revised() provenance versions = %#v, want immutable source link marked owner-corrected", revised.Versions)
	}
}

func TestContinuityProvenanceRejectsIncompleteProviderBindings(t *testing.T) {
	tests := []struct {
		name       string
		provenance ContinuityProvenance
	}{
		{
			name: "gmail missing source reference",
			provenance: ContinuityProvenance{
				SourceID: "src_synthetic", SourceKind: "gmail", MessageRef: "gmsg_synthetic",
				SourceSHA256: strings.Repeat("a", 64), StartByte: 0, EndByte: 1,
				QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "owner_selected",
			},
		},
		{
			name: "gmail missing message body digest",
			provenance: ContinuityProvenance{
				SourceID: "src_synthetic", SourceKind: "gmail", SourceRef: "gsrc_synthetic", MessageRef: "gmsg_synthetic",
				SourceSHA256: strings.Repeat("a", 64), StartByte: 0, EndByte: 1,
				QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "owner_selected",
			},
		},
		{
			name: "unknown source kind",
			provenance: ContinuityProvenance{
				SourceID: "src_synthetic", SourceKind: "unknown", SourceSHA256: strings.Repeat("a", 64),
				StartByte: 0, EndByte: 1, QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "owner_selected",
			},
		},
		{
			name: "synthetic missing source reference",
			provenance: ContinuityProvenance{
				SourceID: "synth-source-001", SourceKind: "synthetic", MessageRef: "synth-message-001",
				SourceSHA256: strings.Repeat("a", 64), MessageSHA256: strings.Repeat("d", 64), StartByte: 0, EndByte: 1,
				QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "owner_selected",
			},
		},
		{
			name: "synthetic metadata cannot use provider-looking references",
			provenance: ContinuityProvenance{
				SourceID: "provider-source-001", SourceKind: "synthetic", SourceRef: "provider-source-ref-001", MessageRef: "provider-message-001",
				SourceSHA256: strings.Repeat("a", 64), MessageSHA256: strings.Repeat("d", 64), StartByte: 0, EndByte: 1,
				QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "owner_selected",
			},
		},
		{
			name: "synthetic missing message digest",
			provenance: ContinuityProvenance{
				SourceID: "synth-source-001", SourceKind: "synthetic", SourceRef: "synth-source-ref-001", MessageRef: "synth-message-001",
				SourceSHA256: strings.Repeat("a", 64), StartByte: 0, EndByte: 1,
				QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "owner_selected",
			},
		},
		{
			name: "partial model identity",
			provenance: ContinuityProvenance{
				SourceID: "src_synthetic", SourceKind: "gmail", SourceRef: "gsrc_synthetic", MessageRef: "gmsg_synthetic",
				SourceSHA256: strings.Repeat("a", 64), MessageSHA256: strings.Repeat("d", 64), StartByte: 0, EndByte: 1,
				QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "model_reviewed", ModelName: "synthetic-qwen",
			},
		},
		{
			name: "model identity on manual capture",
			provenance: ContinuityProvenance{
				SourceID: "src_synthetic", SourceKind: "gmail", SourceRef: "gsrc_synthetic", MessageRef: "gmsg_synthetic",
				SourceSHA256: strings.Repeat("a", 64), MessageSHA256: strings.Repeat("d", 64), StartByte: 0, EndByte: 1,
				QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "owner_selected", ModelName: "synthetic-qwen",
				ModelDigest: strings.Repeat("c", 64), ModelQualificationStatus: "not_qualified",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := NewContinuityStore()
			_, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{
				Title: "Source-backed note", Body: "Synthetic note", Provenance: &test.provenance,
			}})
			if !errors.Is(err, ErrContinuityInvalid) {
				t.Fatalf("ContinuityStore.Create(%s provenance) error = %v, want ErrContinuityInvalid", test.name, err)
			}
		})
	}
}

func TestContinuityStoreAcceptsSyntheticSourceProvenanceWithoutClaimingVerification(t *testing.T) {
	store := NewContinuityStore()
	provenance := &ContinuityProvenance{
		SourceID: "synth-source-001", SourceKind: "synthetic", SourceRef: "synth-source-ref-001", MessageRef: "synth-message-001",
		SourceSHA256: strings.Repeat("a", 64), MessageSHA256: strings.Repeat("d", 64), StartByte: 3, EndByte: 17,
		QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
	}
	item, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{
		Title: "Synthetic source-linked note", Body: "Owner-authored synthetic summary.", Provenance: provenance,
	}})
	if err != nil {
		t.Fatalf("ContinuityStore.Create(synthetic source link) error = %v, want nil", err)
	}
	if item.Versions[0].Provenance == nil || item.Versions[0].Provenance.SourceKind != "synthetic" ||
		item.Versions[0].Provenance.SourceRef != provenance.SourceRef || item.Versions[0].Provenance.MessageRef != provenance.MessageRef ||
		item.Versions[0].Provenance.SourceSHA256 != provenance.SourceSHA256 || item.Versions[0].Provenance.MessageSHA256 != provenance.MessageSHA256 ||
		item.Versions[0].Provenance.QuoteSHA256 != provenance.QuoteSHA256 || item.Versions[0].Provenance.ReviewState != "owner_reviewed" {
		t.Fatalf("created synthetic provenance = %#v, want exact unverified fixture references and digests", item.Versions[0].Provenance)
	}
	items, revision := continuitySnapshotForTest(t, store)
	if revision != 1 || len(items) != 1 || items[0].ID != item.ID || items[0].Versions[0].Provenance == nil ||
		items[0].Versions[0].Provenance.SourceKind != "synthetic" {
		t.Fatalf("session snapshot after synthetic save = %d items at revision %d, want item at process revision 1", len(items), revision)
	}
}

func TestContinuityStoreRetainsExactModelReviewProvenance(t *testing.T) {
	store := NewContinuityStore()
	provenance := &ContinuityProvenance{
		SourceID: "src_synthetic", SourceKind: "gmail", SourceRef: "gsrc_synthetic", MessageRef: "gmsg_synthetic",
		SourceSHA256: strings.Repeat("a", 64), MessageSHA256: strings.Repeat("d", 64), StartByte: 0, EndByte: 12,
		QuoteSHA256: strings.Repeat("b", 64), CaptureMode: "model_reviewed", ReviewState: "owner_corrected",
		ModelName: "synthetic-qwen", ModelDigest: strings.Repeat("c", 64), ModelQualificationStatus: "not_qualified",
	}
	item, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{
		Title: "Reviewed context", Body: "Owner wording", Provenance: provenance,
	}})
	if err != nil {
		t.Fatalf("Create(model-reviewed context) error = %v, want nil", err)
	}
	got := item.Versions[0].Provenance
	if got == nil || got.CaptureMode != "model_reviewed" || got.ReviewState != "owner_corrected" ||
		got.ModelName != "synthetic-qwen" || got.ModelDigest != strings.Repeat("c", 64) || got.ModelQualificationStatus != "not_qualified" {
		t.Fatalf("stored model provenance = %+v, want exact model identity and qualification status", got)
	}
}

func TestContinuityStoreWithItemSnapshotHoldsReadLockAndCopiesItem(t *testing.T) {
	store := NewContinuityStore()
	created, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{Title: "Snapshot", Body: "Current version"}})
	if err != nil {
		t.Fatalf("ContinuityStore.Create() error = %v, want nil", err)
	}
	_, wantRevision := continuitySnapshotForTest(t, store)
	called := false
	err = store.WithItemSnapshot(created.ID, func(item ContinuityItem, sessionID string, revision uint64) error {
		called = true
		if item.ID != created.ID || item.Versions[0].Body != "Current version" || sessionID != store.SessionID() || revision != wantRevision {
			t.Fatalf("WithItemSnapshot() = %#v, %q, %d; want current item, session, and revision %d", item, sessionID, revision, wantRevision)
		}
		item.Versions[0].Body = "mutated callback copy"
		if store.mu.TryLock() {
			store.mu.Unlock()
			t.Fatal("WithItemSnapshot() callback ran without holding the read lock")
		}
		return nil
	})
	if err != nil || !called {
		t.Fatalf("WithItemSnapshot() error = %v, callback called = %v; want callback success", err, called)
	}
	if got := store.List()[0].Versions[0].Body; got != "Current version" {
		t.Fatalf("WithItemSnapshot() exposed mutable store data: body = %q", got)
	}
}

func TestContinuityStoreRejectsInvalidValuesAndUnknownIDs(t *testing.T) {
	store := NewContinuityStore()
	tests := []struct {
		name  string
		input ContinuityInput
	}{
		{name: "unknown kind", input: ContinuityInput{Kind: "email", ContinuityVersionInput: ContinuityVersionInput{Title: "Title", Body: "Body"}}},
		{name: "empty title", input: ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{Body: "Body"}}},
		{name: "oversized title", input: ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{Title: strings.Repeat("x", MaxContinuityTitleRunes+1), Body: "Body"}}},
		{name: "oversized body", input: ContinuityInput{Kind: "plan", ContinuityVersionInput: ContinuityVersionInput{Title: "Title", Body: strings.Repeat("x", MaxContinuityBodyRunes+1)}}},
		{name: "invalid utf8", input: ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{Title: "Title", Body: string([]byte{0xff})}}},
		{name: "control character", input: ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{Title: "Title", Body: "bad\x01text"}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := store.Create(test.input); !errors.Is(err, ErrContinuityInvalid) {
				t.Errorf("ContinuityStore.Create(%q) error = %v, want ErrContinuityInvalid", test.name, err)
			}
		})
	}

	if _, err := store.Revise("missing", ContinuityVersionInput{Title: "Title", Body: "Body"}); !errors.Is(err, ErrContinuityNotFound) {
		t.Errorf("ContinuityStore.Revise(missing) error = %v, want ErrContinuityNotFound", err)
	}
	if err := store.Delete("missing"); !errors.Is(err, ErrContinuityNotFound) {
		t.Errorf("ContinuityStore.Delete(missing) error = %v, want ErrContinuityNotFound", err)
	}
}

func TestContinuityStoreVersionsOwnerEnteredTopicAndValidTime(t *testing.T) {
	store := NewContinuityStore()
	item, err := store.Create(ContinuityInput{Kind: "plan", ContinuityVersionInput: ContinuityVersionInput{
		Title: "Plan", Body: "Original steps", Topic: "  Morning routine  ", ValidFrom: "2026-11-01", ValidUntil: "2026-11-30",
	}})
	if err != nil {
		t.Fatalf("ContinuityStore.Create(with valid time) error = %v, want nil", err)
	}
	if got := item.Versions[0]; got.Topic != "Morning routine" || got.ValidFrom != "2026-11-01" || got.ValidUntil != "2026-11-30" {
		t.Fatalf("created version metadata = %#v, want normalized topic and inclusive ISO dates", got)
	}

	revised, err := store.Revise(item.ID, ContinuityVersionInput{Title: "Updated plan", Body: "New steps", Topic: "Morning routine", ValidFrom: "2026-12-01"})
	if err != nil {
		t.Fatalf("ContinuityStore.Revise(with changed valid time) error = %v, want nil", err)
	}
	if len(revised.Versions) != 2 || revised.Versions[0].ValidUntil != "2026-11-30" || revised.Versions[1].ValidFrom != "2026-12-01" || revised.Versions[1].ValidUntil != "" {
		t.Fatalf("version metadata after revision = %#v, want immutable earlier dates and an open-ended new version", revised.Versions)
	}
}

func TestContinuityStoreRejectsInvalidTopicAndValidTime(t *testing.T) {
	store := NewContinuityStore()
	base := ContinuityVersionInput{Title: "Title", Body: "Body"}
	tests := []struct {
		name  string
		input ContinuityVersionInput
	}{
		{name: "topic too long", input: ContinuityVersionInput{Title: base.Title, Body: base.Body, Topic: strings.Repeat("x", MaxContinuityTopicRunes+1)}},
		{name: "topic line break", input: ContinuityVersionInput{Title: base.Title, Body: base.Body, Topic: "two\nlines"}},
		{name: "invalid start date", input: ContinuityVersionInput{Title: base.Title, Body: base.Body, ValidFrom: "2026-2-01"}},
		{name: "invalid end date", input: ContinuityVersionInput{Title: base.Title, Body: base.Body, ValidUntil: "not-a-date"}},
		{name: "reversed valid window", input: ContinuityVersionInput{Title: base.Title, Body: base.Body, ValidFrom: "2026-12-01", ValidUntil: "2026-11-30"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: test.input}); !errors.Is(err, ErrContinuityInvalid) {
				t.Errorf("ContinuityStore.Create(%q) error = %v, want ErrContinuityInvalid", test.name, err)
			}
		})
	}
}

func TestContinuityStoreConcurrentCreateListAndRevise(t *testing.T) {
	store := NewContinuityStore()
	const count = 24
	items := make([]ContinuityItem, count)
	for index := range count {
		item, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{Title: "Concurrent", Body: "Version 1"}})
		if err != nil {
			t.Fatalf("ContinuityStore.Create(concurrent seed %d) error = %v, want nil", index, err)
		}
		items[index] = item
	}

	var wait sync.WaitGroup
	for _, item := range items {
		wait.Add(1)
		go func(item ContinuityItem) {
			defer wait.Done()
			if _, err := store.Revise(item.ID, ContinuityVersionInput{Title: "Concurrent", Body: "Version 2"}); err != nil {
				t.Errorf("ContinuityStore.Revise(%q) error = %v, want nil", item.ID, err)
			}
			_ = store.List()
		}(item)
	}
	wait.Wait()

	got := store.List()
	if len(got) != count {
		t.Fatalf("ContinuityStore.List() length after concurrent updates = %d, want %d", len(got), count)
	}
	for _, item := range got {
		if len(item.Versions) != 2 || item.Versions[1].Body != "Version 2" {
			t.Errorf("ContinuityStore.List() item %q = %#v, want two complete versions", item.ID, item)
		}
	}
}

func TestContinuityStoreSnapshotRevisionTracksMutations(t *testing.T) {
	store := NewContinuityStore()
	if store.SessionID() == "" || store.SessionID() == NewContinuityStore().SessionID() {
		t.Fatalf("continuity session IDs must be non-empty and unique across stores")
	}
	if _, revision := continuitySnapshotForTest(t, store); revision != 0 {
		t.Fatalf("initial snapshot revision = %d, want 0", revision)
	}
	item, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{Title: "Title", Body: "Version one"}})
	if err != nil {
		t.Fatalf("ContinuityStore.Create() error = %v, want nil", err)
	}
	if _, revision := continuitySnapshotForTest(t, store); revision != 1 {
		t.Errorf("revision after create = %d, want 1", revision)
	}
	if _, err := store.Revise(item.ID, ContinuityVersionInput{Title: "Title", Body: "Version two"}); err != nil {
		t.Fatalf("ContinuityStore.Revise() error = %v, want nil", err)
	}
	if _, revision := continuitySnapshotForTest(t, store); revision != 2 {
		t.Errorf("revision after revise = %d, want 2", revision)
	}
	if removed, err := store.Clear(); err != nil || removed != 1 {
		t.Fatalf("ContinuityStore.Clear() = %d, %v, want 1 and nil error", removed, err)
	}
	if _, revision := continuitySnapshotForTest(t, store); revision != 3 {
		t.Errorf("revision after clear = %d, want 3", revision)
	}
	if removed, err := store.Clear(); err != nil || removed != 0 {
		t.Fatalf("empty ContinuityStore.Clear() = %d, %v, want 0 and nil error", removed, err)
	}
	if _, revision := continuitySnapshotForTest(t, store); revision != 3 {
		t.Errorf("revision after empty clear = %d, want unchanged 3", revision)
	}
}

func TestContinuityStoreCorrectAppendsOnlyAgainstExactCurrentRevision(t *testing.T) {
	store := NewContinuityStore()
	item, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{
		Title: "Original title", Body: "PRIVATE-ORIGINAL-CONTENT",
	}})
	if err != nil {
		t.Fatalf("ContinuityStore.Create() error = %v, want nil", err)
	}
	_, revision := continuitySnapshotForTest(t, store)

	corrected, newRevision, err := store.Correct(item.ID, store.SessionID(), revision, 1, true, ContinuityVersionInput{
		Title: "Corrected title", Body: "PRIVATE-CORRECTED-CONTENT",
	})
	if err != nil || newRevision != revision+1 {
		t.Fatalf("ContinuityStore.Correct() revision = %d error = %v, want revision %d and nil", newRevision, err, revision+1)
	}
	if len(corrected.Versions) != 2 || corrected.Versions[0].Body != "PRIVATE-ORIGINAL-CONTENT" || corrected.Versions[1].Number != 2 || corrected.Versions[1].Body != "PRIVATE-CORRECTED-CONTENT" {
		t.Fatalf("ContinuityStore.Correct() = %#v, want append-only version 2 with original retained", corrected)
	}
	if _, gotRevision := continuitySnapshotForTest(t, store); gotRevision != newRevision {
		t.Fatalf("revision after correction = %d, want %d", gotRevision, newRevision)
	}

	if _, gotRevision, err := store.Correct(item.ID, store.SessionID(), revision, 1, true, ContinuityVersionInput{Title: "Replay", Body: "Replay body"}); !errors.Is(err, ErrContinuityStale) || gotRevision != newRevision {
		t.Errorf("ContinuityStore.Correct(replayed snapshot) revision = %d error = %v, want unchanged %d and ErrContinuityStale", gotRevision, err, newRevision)
	}
	if _, _, err := store.Correct(item.ID, "other-session", newRevision, 2, true, ContinuityVersionInput{Title: "Wrong session", Body: "No write"}); !errors.Is(err, ErrContinuityStale) {
		t.Errorf("ContinuityStore.Correct(wrong session) error = %v, want ErrContinuityStale", err)
	}
	if _, _, err := store.Correct(item.ID, store.SessionID(), newRevision, 1, true, ContinuityVersionInput{Title: "Old version", Body: "No write"}); !errors.Is(err, ErrContinuityStale) {
		t.Errorf("ContinuityStore.Correct(wrong item version) error = %v, want ErrContinuityStale", err)
	}
	if _, _, err := store.Correct("missing", store.SessionID(), newRevision, 1, true, ContinuityVersionInput{Title: "Missing", Body: "No write"}); !errors.Is(err, ErrContinuityNotFound) {
		t.Errorf("ContinuityStore.Correct(missing ID) error = %v, want ErrContinuityNotFound", err)
	}
	if _, _, err := store.Correct(item.ID, store.SessionID(), newRevision, 2, false, ContinuityVersionInput{Title: "Unconfirmed", Body: "No write"}); !errors.Is(err, ErrContinuityInvalid) {
		t.Errorf("ContinuityStore.Correct(unconfirmed) error = %v, want ErrContinuityInvalid", err)
	}
	if _, gotRevision := continuitySnapshotForTest(t, store); gotRevision != newRevision {
		t.Errorf("revision after rejected corrections = %d, want unchanged %d", gotRevision, newRevision)
	}
}

func TestContinuityStoreForgetReadsBackAbsenceWithoutSecureErasureClaim(t *testing.T) {
	store := NewContinuityStore()
	item, err := store.Create(ContinuityInput{Kind: "plan", ContinuityVersionInput: ContinuityVersionInput{
		Title: "PRIVATE-FORGET-TITLE", Body: "PRIVATE-FORGET-BODY",
	}})
	if err != nil {
		t.Fatalf("ContinuityStore.Create() error = %v, want nil", err)
	}
	item, err = store.Revise(item.ID, ContinuityVersionInput{Title: "PRIVATE-CURRENT-TITLE", Body: "PRIVATE-CURRENT-BODY"})
	if err != nil {
		t.Fatalf("ContinuityStore.Revise() error = %v, want nil", err)
	}
	_, revision := continuitySnapshotForTest(t, store)

	outcome, err := store.Forget(item.ID, store.SessionID(), revision, 2, true)
	if err != nil {
		t.Fatalf("ContinuityStore.Forget() error = %v, want nil", err)
	}
	if !outcome.Removed || !outcome.AbsentFromStore || outcome.Revision != revision+1 || outcome.RemainingItems != 0 ||
		outcome.Retention != ContinuityRetentionSessionOnly || outcome.Recovery != ContinuityRecoverySessionOnly || outcome.Vault != ContinuityVaultUnqualified || outcome.Erasure != ContinuityForgetErasure {
		t.Fatalf("ContinuityStore.Forget() = %#v, want session-only current-store absence and no secure-erasure claim", outcome)
	}
	items, gotRevision := continuitySnapshotForTest(t, store)
	if len(items) != 0 || gotRevision != outcome.Revision {
		t.Fatalf("ContinuityStore.Snapshot() after forget = %d items at revision %d, want 0 at %d", len(items), gotRevision, outcome.Revision)
	}
	encoded, err := json.Marshal(outcome)
	if err != nil {
		t.Fatalf("json.Marshal(forget outcome) error = %v, want nil", err)
	}
	for _, privateValue := range []string{"PRIVATE-FORGET-TITLE", "PRIVATE-FORGET-BODY", "PRIVATE-CURRENT-TITLE", "PRIVATE-CURRENT-BODY"} {
		if strings.Contains(string(encoded), privateValue) {
			t.Errorf("forget outcome leaked item content %q: %s", privateValue, encoded)
		}
	}

	if _, err := store.Forget(item.ID, store.SessionID(), revision, 2, true); !errors.Is(err, ErrContinuityStale) {
		t.Errorf("ContinuityStore.Forget(replayed snapshot) error = %v, want ErrContinuityStale", err)
	}
	if _, err := store.Forget("missing", store.SessionID(), outcome.Revision, 1, true); !errors.Is(err, ErrContinuityNotFound) {
		t.Errorf("ContinuityStore.Forget(missing ID) error = %v, want ErrContinuityNotFound", err)
	}
	if _, err := store.Forget("", store.SessionID(), outcome.Revision, 1, true); !errors.Is(err, ErrContinuityInvalid) {
		t.Errorf("ContinuityStore.Forget(empty ID) error = %v, want ErrContinuityInvalid", err)
	}
	if _, err := store.Forget(item.ID, store.SessionID(), outcome.Revision, 2, false); !errors.Is(err, ErrContinuityInvalid) {
		t.Errorf("ContinuityStore.Forget(unconfirmed) error = %v, want ErrContinuityInvalid", err)
	}
}

func TestContinuityStoreEnforcesItemAndVersionLimits(t *testing.T) {
	store := NewContinuityStore()
	input := ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{Title: "Title", Body: "Text"}}
	items := make([]ContinuityItem, 0, MaxContinuityItems)
	for range MaxContinuityItems {
		item, err := store.Create(input)
		if err != nil {
			t.Fatalf("ContinuityStore.Create() before item limit error = %v, want nil", err)
		}
		items = append(items, item)
	}
	if _, err := store.Create(input); !errors.Is(err, ErrContinuityLimit) {
		t.Fatalf("ContinuityStore.Create() at item limit error = %v, want ErrContinuityLimit", err)
	}
	if err := store.Delete(items[0].ID); err != nil {
		t.Fatalf("ContinuityStore.Delete() after item limit error = %v, want nil", err)
	}
	if _, err := store.Create(input); err != nil {
		t.Fatalf("ContinuityStore.Create() after freeing item capacity error = %v, want nil", err)
	}

	versioned := NewContinuityStore()
	item, err := versioned.Create(input)
	if err != nil {
		t.Fatalf("versioned ContinuityStore.Create() error = %v, want nil", err)
	}
	for range MaxContinuityVersions - 1 {
		item, err = versioned.Revise(item.ID, ContinuityVersionInput{Title: "Title", Body: "Updated"})
		if err != nil {
			t.Fatalf("ContinuityStore.Revise() before version limit error = %v, want nil", err)
		}
	}
	_, revision := continuitySnapshotForTest(t, versioned)
	if len(item.Versions) != MaxContinuityVersions {
		t.Fatalf("version count = %d, want %d", len(item.Versions), MaxContinuityVersions)
	}
	if _, err := versioned.Revise(item.ID, ContinuityVersionInput{Title: "Title", Body: "Version limit"}); !errors.Is(err, ErrContinuityLimit) {
		t.Fatalf("ContinuityStore.Revise() at version limit error = %v, want ErrContinuityLimit", err)
	}
	if _, currentRevision := continuitySnapshotForTest(t, versioned); currentRevision != revision {
		t.Errorf("revision after rejected version = %d, want unchanged %d", currentRevision, revision)
	}
}

func TestContinuityStoreEnforcesTotalContentByteLimit(t *testing.T) {
	store := NewContinuityStore()
	body := strings.Repeat("x", MaxContinuityBodyRunes)
	items := make([]ContinuityItem, 0, MaxContinuityItems)
	input := ContinuityInput{Kind: "note", ContinuityVersionInput: ContinuityVersionInput{Title: "T", Body: body}}
	for range MaxContinuityItems {
		item, err := store.Create(input)
		if err != nil {
			t.Fatalf("ContinuityStore.Create() while filling bounded store error = %v, want nil", err)
		}
		items = append(items, item)
	}

	for {
		progressed := false
		for _, item := range items {
			if len(item.Versions) >= MaxContinuityVersions {
				continue
			}
			_, beforeRevision := continuitySnapshotForTest(t, store)
			_, err := store.Revise(item.ID, ContinuityVersionInput{Title: "T", Body: body})
			if errors.Is(err, ErrContinuityLimit) {
				if store.contentBytes > MaxContinuityStoreBytes {
					t.Fatalf("contentBytes = %d, exceeds limit %d", store.contentBytes, MaxContinuityStoreBytes)
				}
				if store.contentBytes+continuityVersionBytes(ContinuityVersionInput{Title: "T", Body: body}) <= MaxContinuityStoreBytes {
					t.Fatalf("store stopped at %d bytes before the total-byte limit", store.contentBytes)
				}
				if _, afterRevision := continuitySnapshotForTest(t, store); afterRevision != beforeRevision {
					t.Errorf("revision changed after rejected content addition: before %d, after %d", beforeRevision, afterRevision)
				}
				return
			}
			if err != nil {
				t.Fatalf("ContinuityStore.Revise() before byte limit error = %v, want nil", err)
			}
			progressed = true
		}
		if !progressed {
			t.Fatalf("all items reached their version limits before the total byte limit")
		}
	}
}

func TestContinuityStoreDeleteReleasesAllVersionContentCapacity(t *testing.T) {
	store := NewContinuityStore()
	input := ContinuityVersionInput{
		Title:      "T",
		Body:       strings.Repeat("x", MaxContinuityBodyRunes),
		Topic:      strings.Repeat("t", MaxContinuityTopicRunes),
		ValidFrom:  "2026-11-01",
		ValidUntil: "2026-12-31",
	}
	first, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: input})
	if err != nil {
		t.Fatalf("ContinuityStore.Create(first) error = %v, want nil", err)
	}
	for range MaxContinuityVersions - 1 {
		first, err = store.Revise(first.ID, input)
		if err != nil {
			t.Fatalf("ContinuityStore.Revise(%q) before first-item version limit error = %v, want nil", first.ID, err)
		}
	}

	var stoppedAtByteLimit bool
fillStore:
	for range MaxContinuityItems {
		item, createErr := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: input})
		if errors.Is(createErr, ErrContinuityLimit) {
			stoppedAtByteLimit = store.contentBytes+continuityVersionBytes(input) > MaxContinuityStoreBytes
			break
		}
		if createErr != nil {
			t.Fatalf("ContinuityStore.Create(filler) error = %v, want nil or byte-limit error", createErr)
		}
		for range MaxContinuityVersions - 1 {
			item, err = store.Revise(item.ID, input)
			if errors.Is(err, ErrContinuityLimit) {
				stoppedAtByteLimit = store.contentBytes+continuityVersionBytes(input) > MaxContinuityStoreBytes
				break fillStore
			}
			if err != nil {
				t.Fatalf("ContinuityStore.Revise(%q, filler) error = %v, want nil or byte-limit error", item.ID, err)
			}
		}
	}
	if !stoppedAtByteLimit {
		t.Fatalf("ContinuityStore reached its item limit before the total content byte limit")
	}

	if err := store.Delete(first.ID); err != nil {
		t.Fatalf("ContinuityStore.Delete(%q) at the content byte limit error = %v, want nil", first.ID, err)
	}
	replacement, err := store.Create(ContinuityInput{Kind: "note", ContinuityVersionInput: input})
	if err != nil {
		t.Fatalf("ContinuityStore.Create(replacement after delete) error = %v, want nil", err)
	}
	for range MaxContinuityVersions - 1 {
		replacement, err = store.Revise(replacement.ID, input)
		if err != nil {
			t.Fatalf("ContinuityStore.Revise(%q, replacement) after deleting a %d-version item error = %v, want nil", replacement.ID, MaxContinuityVersions, err)
		}
	}
}
