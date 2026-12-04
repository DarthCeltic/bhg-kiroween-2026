package evidence

import (
	"errors"
	"testing"
)

func TestAssertionReviewHoldIsExplicitVersionBoundAndReversible(t *testing.T) {
	store, baseline, comparison, assertion := syntheticReviewHoldFixture(t)
	historyBefore := len(store.Overview().History)

	hold, err := store.PlaceAssertionReviewHold(baseline.ID, comparison.ID, assertion.ID, assertion.Version)
	if err != nil {
		t.Fatalf("PlaceAssertionReviewHold() error = %v, want nil", err)
	}
	if hold.AssertionID != assertion.ID || hold.AssertionVersion != assertion.Version || hold.BaselineSourceID != baseline.ID || hold.BaselineSHA256 != baseline.SHA256 || hold.ComparisonSourceID != comparison.ID || hold.ComparisonSHA256 != comparison.SHA256 || hold.Status != "active" || hold.HeldAt.IsZero() {
		t.Fatalf("placed review hold = %#v, want assertion version and both changed snapshot digests", hold)
	}
	activeOverview := store.Overview()
	if len(activeOverview.AssertionReviewHolds) != 1 || activeOverview.AssertionReviewHolds[0].Status != "active" || len(activeOverview.AssertionReviewHoldEvents) != 1 || activeOverview.AssertionReviewHoldEvents[0].Action != "held" {
		t.Fatalf("active hold overview = %#v, want one active hold and held event", activeOverview)
	}
	if got := activeOverview.History[len(activeOverview.History)-1]; got.Kind != "assertion.review_hold.held" || got.EntityID != hold.ID || got.Sequence != uint64(historyBefore+1) {
		t.Errorf("hold history event = %#v, want append-only hold event", got)
	}

	repeated, err := store.PlaceAssertionReviewHold(baseline.ID, comparison.ID, assertion.ID, assertion.Version)
	if err != nil || repeated.ID != hold.ID {
		t.Fatalf("repeated PlaceAssertionReviewHold() = %#v, %v; want original hold", repeated, err)
	}
	if got := len(store.Overview().History); got != historyBefore+1 {
		t.Errorf("idempotent hold appended history count %d, want %d", got, historyBefore+1)
	}
	if _, err := store.PlaceAssertionReviewHold(baseline.ID, baseline.ID, assertion.ID, assertion.Version); !errors.Is(err, ErrInvalid) {
		t.Errorf("hold on unchanged source pair error = %v, want ErrInvalid", err)
	}
	if _, err := store.ReleaseAssertionReviewHold(assertion.ID, hold.ID, assertion.Version+1); !errors.Is(err, ErrScope) {
		t.Errorf("release with stale assertion version error = %v, want ErrScope", err)
	}
	if _, err := store.ReleaseAssertionReviewHold(assertion.ID, "arh_missing", assertion.Version); !errors.Is(err, ErrNotFound) {
		t.Errorf("release with unknown hold ID error = %v, want ErrNotFound", err)
	}

	released, err := store.ReleaseAssertionReviewHold(assertion.ID, hold.ID, assertion.Version)
	if err != nil {
		t.Fatalf("ReleaseAssertionReviewHold() error = %v, want nil", err)
	}
	if released.Status != "released" || released.ReleasedAt == nil || released.ReleasedAt.Before(hold.HeldAt) {
		t.Fatalf("released hold = %#v, want timestamped release", released)
	}
	releasedOverview := store.Overview()
	if len(releasedOverview.AssertionReviewHolds) != 1 || releasedOverview.AssertionReviewHolds[0].Status != "released" || len(releasedOverview.AssertionReviewHoldEvents) != 2 {
		t.Fatalf("released hold overview = %#v, want retained hold and two transition events", releasedOverview)
	}
	releaseEvent := releasedOverview.AssertionReviewHoldEvents[1]
	if releaseEvent.Action != "released" || releaseEvent.Version != 2 || releaseEvent.SupersedesEventID != releasedOverview.AssertionReviewHoldEvents[0].ID {
		t.Errorf("release event = %#v, want versioned release linked to hold event", releaseEvent)
	}
	if got := releasedOverview.History[len(releasedOverview.History)-1].Kind; got != "assertion.review_hold.released" {
		t.Errorf("last history kind = %q, want assertion.review_hold.released", got)
	}
	if _, err := store.ReleaseAssertionReviewHold(assertion.ID, hold.ID, assertion.Version); err != nil {
		t.Errorf("idempotent release error = %v, want nil", err)
	}
	if got := len(store.Overview().AssertionReviewHoldEvents); got != 2 {
		t.Errorf("idempotent release event count = %d, want 2", got)
	}

	secondHold, err := store.PlaceAssertionReviewHold(baseline.ID, comparison.ID, assertion.ID, assertion.Version)
	if err != nil || secondHold.ID == hold.ID {
		t.Fatalf("re-hold after explicit release = %#v, %v; want a new hold identity", secondHold, err)
	}
	finalOverview := store.Overview()
	if len(finalOverview.AssertionReviewHolds) != 2 || finalOverview.AssertionReviewHolds[1].Status != "active" || len(finalOverview.AssertionReviewHoldEvents) != 3 {
		t.Fatalf("re-held overview = %#v, want prior release and new active hold", finalOverview)
	}
}

func TestAssertionReviewHoldRejectsUnchangedWrongBaselineAndStaleVersions(t *testing.T) {
	store, baseline, comparison, assertion := syntheticReviewHoldFixture(t)
	unchanged, err := store.Import([]byte("Synthetic contract says a rate may change later."), "unchanged.txt", "text/plain", "", "review-hold")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.Import([]byte("Unrelated synthetic document."), "other.txt", "text/plain", "", "review-hold")
	if err != nil {
		t.Fatal(err)
	}
	unchangedCopy, err := store.Import([]byte("Synthetic contract says a rate may change later."), "unchanged-copy.txt", "text/plain", "", "review-hold")
	if err != nil {
		t.Fatal(err)
	}
	otherSpan, err := store.CreateSpan(other.ID, 0, other.ByteLength)
	if err != nil {
		t.Fatal(err)
	}
	otherAssertion, err := store.AcceptAssertion(AssertionInput{SpanID: otherSpan.ID, Predicate: "Other", Value: "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name             string
		baselineID       string
		comparisonID     string
		assertionID      string
		assertionVersion int
		wantErr          error
	}{
		{name: "unchanged snapshots", baselineID: unchanged.ID, comparisonID: unchangedCopy.ID, assertionID: assertion.ID, assertionVersion: assertion.Version, wantErr: ErrInvalid},
		{name: "wrong source baseline", baselineID: other.ID, comparisonID: comparison.ID, assertionID: assertion.ID, assertionVersion: assertion.Version, wantErr: ErrScope},
		{name: "assertion from another source", baselineID: baseline.ID, comparisonID: comparison.ID, assertionID: otherAssertion.ID, assertionVersion: otherAssertion.Version, wantErr: ErrScope},
		{name: "stale assertion version", baselineID: baseline.ID, comparisonID: comparison.ID, assertionID: assertion.ID, assertionVersion: assertion.Version + 1, wantErr: ErrNotFound},
		{name: "unknown comparison", baselineID: baseline.ID, comparisonID: "src_missing", assertionID: assertion.ID, assertionVersion: assertion.Version, wantErr: ErrNotFound},
	}
	historyBefore := len(store.Overview().History)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := store.PlaceAssertionReviewHold(test.baselineID, test.comparisonID, test.assertionID, test.assertionVersion); !errors.Is(err, test.wantErr) {
				t.Errorf("PlaceAssertionReviewHold() error = %v, want %v", err, test.wantErr)
			}
		})
	}
	if got := len(store.Overview().History); got != historyBefore {
		t.Errorf("rejected hold requests appended %d history events, want none", got-historyBefore)
	}
	if got := len(store.Overview().AssertionReviewHoldEvents); got != 0 {
		t.Errorf("rejected hold requests retained %d hold events, want none", got)
	}
}

func TestAssertionReviewHoldRequiresReleasingAConflictingSnapshotPair(t *testing.T) {
	store, baseline, comparison, assertion := syntheticReviewHoldFixture(t)
	otherComparison, err := store.Import([]byte("Synthetic revised agreement with a different term."), "contract-after-two.txt", "text/plain", "", "review-hold")
	if err != nil {
		t.Fatal(err)
	}
	hold, err := store.PlaceAssertionReviewHold(baseline.ID, comparison.ID, assertion.ID, assertion.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PlaceAssertionReviewHold(baseline.ID, otherComparison.ID, assertion.ID, assertion.Version); !errors.Is(err, ErrReviewHoldConflict) {
		t.Fatalf("PlaceAssertionReviewHold() with another active pair error = %v, want ErrReviewHoldConflict", err)
	}
	if _, err := store.ReleaseAssertionReviewHold(assertion.ID, hold.ID, assertion.Version); err != nil {
		t.Fatalf("ReleaseAssertionReviewHold() error = %v", err)
	}
	if _, err := store.PlaceAssertionReviewHold(baseline.ID, otherComparison.ID, assertion.ID, assertion.Version); err != nil {
		t.Errorf("PlaceAssertionReviewHold() after release error = %v, want nil", err)
	}
}

func TestAssertionReviewHoldTransitionLimitFailsClosed(t *testing.T) {
	store, baseline, comparison, assertion := syntheticReviewHoldFixture(t)
	for transition := 0; transition < MaxAssertionReviewHoldEvents/2; transition++ {
		hold, err := store.PlaceAssertionReviewHold(baseline.ID, comparison.ID, assertion.ID, assertion.Version)
		if err != nil {
			t.Fatalf("PlaceAssertionReviewHold() at cycle %d error = %v", transition, err)
		}
		if _, err := store.ReleaseAssertionReviewHold(assertion.ID, hold.ID, assertion.Version); err != nil {
			t.Fatalf("ReleaseAssertionReviewHold() at cycle %d error = %v", transition, err)
		}
	}
	historyBefore := len(store.Overview().History)
	if _, err := store.PlaceAssertionReviewHold(baseline.ID, comparison.ID, assertion.ID, assertion.Version); !errors.Is(err, ErrReviewHoldLimit) {
		t.Fatalf("PlaceAssertionReviewHold() at event cap error = %v, want ErrReviewHoldLimit", err)
	}
	if got := len(store.Overview().History); got != historyBefore {
		t.Errorf("rejected event-cap hold appended history count %d, want %d", got, historyBefore)
	}
	if got := len(store.Overview().AssertionReviewHoldEvents); got != MaxAssertionReviewHoldEvents {
		t.Errorf("hold transition count = %d, want cap %d", got, MaxAssertionReviewHoldEvents)
	}
}

func syntheticReviewHoldFixture(t *testing.T) (*Store, Source, Source, Assertion) {
	t.Helper()
	store := NewStore()
	baselineBytes := []byte("Synthetic contract says the hourly rate is seventy-five dollars.")
	baseline, err := store.Import(baselineBytes, "contract-before.txt", "text/plain", "", "review-hold")
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := store.Import([]byte("Synthetic contract says the hourly rate is eighty dollars."), "contract-after.txt", "text/plain", "", "review-hold")
	if err != nil {
		t.Fatal(err)
	}
	span, err := store.CreateSpan(baseline.ID, 0, len(baselineBytes))
	if err != nil {
		t.Fatal(err)
	}
	assertion, err := store.AcceptAssertion(AssertionInput{SpanID: span.ID, AgreementID: "review-hold", Predicate: "Hourly rate", Value: "USD 75 per hour"})
	if err != nil {
		t.Fatal(err)
	}
	return store, baseline, comparison, assertion
}
