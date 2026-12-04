package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestImportPreservesUTF8BytesAndValidatesExactSpan(t *testing.T) {
	data := []byte("Rate 🔥 is $10 per hour.\r\n")
	store := NewStore()
	source, err := store.Import(data, "agreement.md", "text/markdown", "Northwind", "agreement-7")
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	if source.SHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("source digest = %s, want %x", source.SHA256, digest)
	}
	detail, err := store.Detail(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(hex.EncodeToString([]byte(detail.Text)), hex.EncodeToString(data)) {
		t.Fatal("decoded source text did not round-trip to the imported bytes")
	}

	start := strings.Index(string(data), "🔥")
	end := start + len([]byte("🔥 is $10"))
	span, err := store.CreateSpan(source.ID, start, end)
	if err != nil {
		t.Fatal(err)
	}
	if span.Quote != "🔥 is $10" || string(data[span.StartByte:span.EndByte]) != span.Quote {
		t.Fatalf("span quote does not match exact bytes: %#v", span)
	}
	if _, err := store.CreateSpan(source.ID, start+1, end); !errors.Is(err, ErrInvalid) {
		t.Fatalf("mid-codepoint span error = %v, want ErrInvalid", err)
	}
}

func TestImportFromEventBodyPreservesOriginAndIsIdempotent(t *testing.T) {
	store := NewStore()
	body := []byte("Synthetic amended rate: USD 42/hour.\r\n")
	eventID := "evt_synthetic-001"
	eventPayloadSHA256 := strings.Repeat("a", sha256.Size*2)

	source, created, err := store.ImportFromEventBody(body, eventID, eventPayloadSHA256)
	if err != nil || !created {
		t.Fatalf("ImportFromEventBody(first) = (%+v, %v, %v), want new source", source, created, err)
	}
	if source.Origin == nil || source.Origin.Type != "event" || source.Origin.ID != eventID || source.Origin.PayloadSHA256 != eventPayloadSHA256 {
		t.Fatalf("source origin = %+v, want exact event identity and digest", source.Origin)
	}
	if source.ProjectID != "" || source.AgreementID != "" || source.CounterpartyHint != "" {
		t.Fatalf("event import invented a business scope: %+v", source)
	}
	if source.Filename != "event-evt_synthetic-001.txt" || source.ByteLength != len(body) {
		t.Fatalf("event source metadata = %+v, want generated plain-text name and exact byte length", source)
	}
	detail, err := store.Detail(source.ID)
	if err != nil || !bytes.Equal([]byte(detail.Text), body) {
		t.Fatalf("stored event text = %q, err %v; want exact original bytes %q", detail.Text, err, body)
	}
	if detail.Source.Origin == nil || detail.Source.Origin.ID != eventID {
		t.Fatalf("source detail lost its event origin: %+v", detail.Source.Origin)
	}
	encoded, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, body) {
		t.Fatal("public source summary leaked the event body")
	}

	historyBeforeReplay := len(store.Overview().History)
	replayed, replayCreated, err := store.ImportFromEventBody(body, eventID, eventPayloadSHA256)
	if err != nil || replayCreated || replayed.ID != source.ID {
		t.Fatalf("ImportFromEventBody(replay) = (%+v, %v, %v), want same source without creation", replayed, replayCreated, err)
	}
	if got := len(store.Overview().Sources); got != 1 {
		t.Fatalf("source count after replay = %d, want 1", got)
	}
	if got := len(store.Overview().History); got != historyBeforeReplay {
		t.Fatalf("history count after replay = %d, want unchanged %d", got, historyBeforeReplay)
	}

	if _, _, err := store.ImportFromEventBody([]byte("Changed synthetic body."), eventID, eventPayloadSHA256); !errors.Is(err, ErrSourceOriginConflict) {
		t.Fatalf("changed body under same event identity = %v, want ErrSourceOriginConflict", err)
	}
	if _, _, err := store.ImportFromEventBody(body, eventID, strings.Repeat("b", sha256.Size*2)); !errors.Is(err, ErrSourceOriginConflict) {
		t.Fatalf("changed event payload digest under same event identity = %v, want ErrSourceOriginConflict", err)
	}
}

func TestCreateSpanRejectsOutOfRangeByteOffsets(t *testing.T) {
	store := NewStore()
	source, err := store.Import([]byte("synthetic source"), "source.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("Import(synthetic source) error = %v", err)
	}
	historyBefore := len(store.Overview().History)

	if _, err := store.CreateSpan(source.ID, 0, source.ByteLength+1); !errors.Is(err, ErrInvalid) {
		t.Fatalf("CreateSpan(out-of-range end) error = %v, want ErrInvalid", err)
	}
	if got := len(store.Overview().History); got != historyBefore {
		t.Fatalf("history after rejected span = %d entries, want unchanged %d", got, historyBefore)
	}
	if got := len(store.Overview().Spans); got != 0 {
		t.Fatalf("stored spans after rejected range = %d, want 0", got)
	}
}

func TestCreateSpanRejectsEmptyByteRange(t *testing.T) {
	store := NewStore()
	source, err := store.Import([]byte("synthetic source"), "source.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("Import(synthetic source) error = %v", err)
	}
	historyBefore := len(store.Overview().History)

	if _, err := store.CreateSpan(source.ID, 4, 4); !errors.Is(err, ErrInvalid) {
		t.Fatalf("CreateSpan(empty range) error = %v, want ErrInvalid", err)
	}
	if got := len(store.Overview().History); got != historyBefore {
		t.Fatalf("history after rejected span = %d entries, want unchanged %d", got, historyBefore)
	}
	if got := len(store.Overview().Spans); got != 0 {
		t.Fatalf("stored spans after rejected empty range = %d, want 0", got)
	}
}

func TestImportRejectsMalformedUTF8AndPaths(t *testing.T) {
	store := NewStore()
	if _, err := store.Import([]byte{0xff, 0xfe}, "bad.txt", "text/plain", "", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid UTF-8 error = %v, want ErrInvalid", err)
	}
	if _, err := store.Import([]byte("safe"), "../outside.txt", "text/plain", "", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("path filename error = %v, want ErrInvalid", err)
	}
}

func TestAcceptAssertionChecksScopeAndRecordsLinkedOwnerHistory(t *testing.T) {
	store := NewStore()
	source, err := store.Import([]byte("Rate is $1,500 per month."), "rate.txt", "text/plain", "Client A", "agreement-A")
	if err != nil {
		t.Fatal(err)
	}
	span, err := store.CreateSpan(source.ID, 0, len([]byte("Rate is $1,500 per month.")))
	if err != nil {
		t.Fatal(err)
	}
	input := AssertionInput{
		SpanID:      span.ID,
		AgreementID: "agreement-B",
		Predicate:   "monthly_rate",
		Value:       "USD 1500",
		ValidFrom:   "2026-11-01",
	}
	if _, err := store.AcceptAssertion(input); !errors.Is(err, ErrScope) {
		t.Fatalf("mismatched scope error = %v, want ErrScope", err)
	}
	input.AgreementID = "agreement-A"
	input.ValidUntil = "2027-01-31"
	assertion, err := store.AcceptAssertion(input)
	if err != nil {
		t.Fatal(err)
	}
	if assertion.OwnerValidation != "accepted_by_owner" || assertion.Version != 1 || assertion.RecordedAt.IsZero() {
		t.Fatalf("assertion metadata = %#v", assertion)
	}
	overview := store.Overview()
	if len(overview.History) != 3 {
		t.Fatalf("history entries = %d, want source, span, assertion", len(overview.History))
	}
	for i, event := range overview.History {
		if event.Sequence != uint64(i+1) || event.Hash == "" {
			t.Fatalf("history event %d is not sequenced or hashed: %#v", i, event)
		}
		if i > 0 && event.PreviousHash != overview.History[i-1].Hash {
			t.Fatalf("history event %d does not link to prior event", i)
		}
	}
}

func TestOverviewReportsOverlappingAssertionConflictsWithoutChoosingLatest(t *testing.T) {
	tests := []struct {
		name          string
		secondScope   string
		secondTerm    string
		secondValue   string
		secondFrom    string
		secondUntil   string
		supersedes    bool
		wantConflicts int
	}{
		{name: "overlapping different values", secondScope: "agreement-A", secondTerm: "hourly rate", secondValue: "USD 90", secondFrom: "2026-04-01", secondUntil: "2026-09-30", wantConflicts: 1},
		{name: "disjoint validity windows", secondScope: "agreement-A", secondTerm: "hourly rate", secondValue: "USD 90", secondFrom: "2026-07-01", secondUntil: "2026-09-30"},
		{name: "adjacent half-open windows", secondScope: "agreement-A", secondTerm: "hourly rate", secondValue: "USD 90", secondFrom: "2026-06-30", secondUntil: "2026-09-30"},
		{name: "separate agreement scope", secondScope: "agreement-B", secondTerm: "hourly rate", secondValue: "USD 90", secondFrom: "2026-04-01", secondUntil: "2026-09-30"},
		{name: "separate predicate", secondScope: "agreement-A", secondTerm: "monthly rate", secondValue: "USD 90", secondFrom: "2026-04-01", secondUntil: "2026-09-30"},
		{name: "same accepted value", secondScope: "agreement-A", secondTerm: "hourly rate", secondValue: "USD 75", secondFrom: "2026-04-01", secondUntil: "2026-09-30"},
		{name: "explicit supersession", secondScope: "agreement-A", secondTerm: "hourly rate", secondValue: "USD 90", secondFrom: "2026-04-01", secondUntil: "2026-09-30", supersedes: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := NewStore()
			first := mustAddEvidenceClaim(t, store, "agreement-A", "hourly rate", "USD 75", "2026-01-01", "2026-06-30", "")
			supersedes := ""
			if test.supersedes {
				supersedes = first.ID
			}
			mustAddEvidenceClaim(t, store, test.secondScope, test.secondTerm, test.secondValue, test.secondFrom, test.secondUntil, supersedes)

			conflicts := store.Overview().Conflicts
			if len(conflicts) != test.wantConflicts {
				t.Fatalf("Overview().Conflicts length = %d, want %d: %#v", len(conflicts), test.wantConflicts, conflicts)
			}
			if test.wantConflicts == 1 {
				conflict := conflicts[0]
				if conflict.Scope != "agreement-A" || conflict.Predicate != "hourly rate" || conflict.OverlapFrom != "2026-04-01" || conflict.OverlapUntil != "2026-06-30" || len(conflict.Claims) != 2 {
					t.Fatalf("conflict detail = %#v, want both claims and the exact overlap window", conflict)
				}
			}
		})
	}
}

func TestProjectIdentityIsIndependentFromAgreementAndScopesAssertions(t *testing.T) {
	store := NewStore()
	add := func(projectID, value string) Assertion {
		content := []byte("Synthetic agreement evidence: " + value)
		source, err := store.ImportWithScope(content, "synthetic-claim.txt", "text/plain", "Synthetic counterparty", projectID, "shared-agreement-id")
		if err != nil {
			t.Fatalf("ImportWithScope(project %q) error = %v", projectID, err)
		}
		span, err := store.CreateSpan(source.ID, 0, len(content))
		if err != nil {
			t.Fatalf("CreateSpan(project %q) error = %v", projectID, err)
		}
		assertion, err := store.AcceptAssertion(AssertionInput{
			SpanID: span.ID, Predicate: "hourly rate", Value: value,
			ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		})
		if err != nil {
			t.Fatalf("AcceptAssertion(project %q) error = %v", projectID, err)
		}
		return assertion
	}

	first := add("project-alpha", "USD 75")
	second := add("project-alpha", "USD 90")
	otherProject := add("project-beta", "USD 120")
	if first.ProjectID != "project-alpha" || first.AgreementID != "shared-agreement-id" {
		t.Fatalf("first project/agreement identity = %q/%q, want separate values", first.ProjectID, first.AgreementID)
	}
	if first.Version != 1 || second.Version != 2 || otherProject.Version != 1 {
		t.Fatalf("project-scoped versions = %d, %d, %d; want 1, 2, 1", first.Version, second.Version, otherProject.Version)
	}

	conflicts := store.Overview().Conflicts
	if len(conflicts) != 1 {
		t.Fatalf("Overview().Conflicts = %#v, want only the within-project conflict", conflicts)
	}
	conflict := conflicts[0]
	if conflict.ProjectID != "project-alpha" || conflict.AgreementID != "shared-agreement-id" || len(conflict.Claims) != 2 {
		t.Fatalf("conflict identity = %#v, want project-alpha/shared-agreement-id and two claims", conflict)
	}

	date := time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	projectAssertions, hasProjectConflict := CurrentAssertionsForDateInScope(store.Overview().Assertions,
		AssertionScope{ProjectID: "project-alpha", AgreementID: "shared-agreement-id"}, "hourly rate", date, nil)
	if !hasProjectConflict || len(projectAssertions) != 2 {
		t.Fatalf("project-alpha date review = %#v, conflict %t; want both claims and conflict", projectAssertions, hasProjectConflict)
	}
	otherAssertions, otherProjectConflict := CurrentAssertionsForDateInScope(store.Overview().Assertions,
		AssertionScope{ProjectID: "project-beta", AgreementID: "shared-agreement-id"}, "hourly rate", date, nil)
	if otherProjectConflict || len(otherAssertions) != 1 || otherAssertions[0].ID != otherProject.ID {
		t.Fatalf("project-beta date review = %#v, conflict %t; want its single claim without conflict", otherAssertions, otherProjectConflict)
	}

	otherSource, err := store.ImportWithScope([]byte("Synthetic cross-project assertion."), "other.txt", "text/plain", "", "project-beta", "shared-agreement-id")
	if err != nil {
		t.Fatal(err)
	}
	otherSpan, err := store.CreateSpan(otherSource.ID, 0, len("Synthetic cross-project assertion."))
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.AcceptAssertion(AssertionInput{
		SpanID: otherSpan.ID, ProjectID: "project-beta", AgreementID: "different-agreement",
		Predicate: "hourly rate", Value: "USD 130",
	})
	if !errors.Is(err, ErrScope) {
		t.Fatalf("cross-agreement assertion error = %v, want ErrScope", err)
	}
	_, err = store.AcceptAssertion(AssertionInput{
		SpanID: otherSpan.ID, ProjectID: "project-beta", AgreementID: "shared-agreement-id",
		Predicate: "hourly rate", Value: "USD 130", SupersedesAssertionID: first.ID,
	})
	if !errors.Is(err, ErrScope) {
		t.Fatalf("cross-project supersession error = %v, want ErrScope", err)
	}
}

func TestAcceptAssertionRejectsEmptyAndReversedValidityWindows(t *testing.T) {
	tests := []struct {
		name      string
		validFrom string
		validTo   string
	}{
		{name: "empty interval", validFrom: "2026-06-30", validTo: "2026-06-30"},
		{name: "reversed interval", validFrom: "2026-07-01", validTo: "2026-06-30"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := NewStore()
			source, err := store.Import([]byte("Synthetic agreement term."), "synthetic.txt", "text/plain", "", "agreement-A")
			if err != nil {
				t.Fatalf("Import(synthetic source) error = %v", err)
			}
			span, err := store.CreateSpan(source.ID, 0, len("Synthetic agreement term."))
			if err != nil {
				t.Fatalf("CreateSpan(synthetic source) error = %v", err)
			}
			historyCount := len(store.Overview().History)
			_, err = store.AcceptAssertion(AssertionInput{
				SpanID: span.ID, AgreementID: "agreement-A", Predicate: "payment term", Value: "Synthetic value",
				ValidFrom: test.validFrom, ValidUntil: test.validTo,
			})
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("AcceptAssertion(validity [%s, %s)) error = %v, want ErrInvalid", test.validFrom, test.validTo, err)
			}
			if got := len(store.Overview().History); got != historyCount {
				t.Errorf("history entries after rejected validity [%s, %s) = %d, want unchanged %d", test.validFrom, test.validTo, got, historyCount)
			}
		})
	}
}

func TestCurrentAssertionsForDateUsesHalfOpenValidity(t *testing.T) {
	store := NewStore()
	first := mustAddEvidenceClaim(t, store, "agreement-boundary", "hourly rate", "USD 75", "2026-06-01", "2026-06-30", "")
	second := mustAddEvidenceClaim(t, store, "agreement-boundary", "hourly rate", "USD 90", "2026-06-30", "2026-07-10", "")
	assertions := store.Overview().Assertions
	if conflicts := store.Overview().Conflicts; len(conflicts) != 0 {
		t.Fatalf("Overview().Conflicts for adjacent windows = %#v, want none", conflicts)
	}

	tests := []struct {
		date    string
		wantID  string
		wantLen int
	}{
		{date: "2026-06-01", wantID: first.ID, wantLen: 1},
		{date: "2026-06-29", wantID: first.ID, wantLen: 1},
		{date: "2026-06-30", wantID: second.ID, wantLen: 1},
		{date: "2026-07-10", wantLen: 0},
	}
	for _, test := range tests {
		t.Run(test.date, func(t *testing.T) {
			date, err := time.Parse("2006-01-02", test.date)
			if err != nil {
				t.Fatalf("time.Parse(%q) error = %v", test.date, err)
			}
			got, conflict := CurrentAssertionsForDate(assertions, "agreement-boundary", "hourly rate", date, nil)
			if conflict {
				t.Errorf("CurrentAssertionsForDate(%s) conflict = true, want false", test.date)
			}
			if len(got) != test.wantLen {
				t.Fatalf("CurrentAssertionsForDate(%s) = %#v, want %d assertions", test.date, got, test.wantLen)
			}
			if test.wantLen == 1 && got[0].ID != test.wantID {
				t.Errorf("CurrentAssertionsForDate(%s) assertion ID = %q, want %q", test.date, got[0].ID, test.wantID)
			}
		})
	}
}

func TestAcceptAssertionRejectsInvalidSupersessionTarget(t *testing.T) {
	tests := []struct {
		name        string
		targetScope string
		targetTerm  string
		newScope    string
		newTerm     string
		wantErr     error
	}{
		{name: "unknown assertion", targetScope: "agreement-A", targetTerm: "hourly rate", newScope: "agreement-A", newTerm: "hourly rate", wantErr: ErrNotFound},
		{name: "different agreement scope", targetScope: "agreement-A", targetTerm: "hourly rate", newScope: "agreement-B", newTerm: "hourly rate", wantErr: ErrScope},
		{name: "different predicate", targetScope: "agreement-A", targetTerm: "hourly rate", newScope: "agreement-A", newTerm: "payment terms", wantErr: ErrScope},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := NewStore()
			targetID := "ast_missing"
			if test.name != "unknown assertion" {
				target := mustAddEvidenceClaim(t, store, test.targetScope, test.targetTerm, "synthetic target", "", "", "")
				targetID = target.ID
			}
			_, err := addEvidenceClaim(store, test.newScope, test.newTerm, "synthetic replacement", "", "", targetID)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("AcceptAssertion(supersession target) error = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestCurrentAssertionsForDateUsesOnlyExplicitSupersession(t *testing.T) {
	store := NewStore()
	first := mustAddEvidenceClaim(t, store, "agreement-A", "hourly rate", "USD 75", "2026-01-01", "2026-12-31", "")
	second := mustAddEvidenceClaim(t, store, "agreement-A", "hourly rate", "USD 90", "2026-06-01", "2026-12-31", first.ID)
	third := mustAddEvidenceClaim(t, store, "agreement-A", "hourly rate", "USD 110", "2026-06-01", "2026-12-31", "")
	assertions := store.Overview().Assertions

	beforeTerm, conflict := CurrentAssertionsForDate(assertions, "agreement-A", "hourly rate", time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), nil)
	if conflict || len(beforeTerm) != 1 || beforeTerm[0].ID != first.ID {
		t.Fatalf("assertions before the amendment = %#v, conflict=%v, want only the original", beforeTerm, conflict)
	}

	duringConflict, conflict := CurrentAssertionsForDate(assertions, "agreement-A", "hourly rate", time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), nil)
	if !conflict || len(duringConflict) != 2 {
		t.Fatalf("assertions during unresolved overlap = %#v, conflict=%v, want two current claims and conflict", duringConflict, conflict)
	}
	if duringConflict[0].ID != second.ID && duringConflict[1].ID != second.ID {
		t.Fatalf("current assertions %#v omit explicit successor %s", duringConflict, second.ID)
	}
	if duringConflict[0].ID != third.ID && duringConflict[1].ID != third.ID {
		t.Fatalf("current assertions %#v omit unresolved claim %s", duringConflict, third.ID)
	}
}

func TestCurrentAssertionsForDateRestoresBaseAfterBoundedSupersession(t *testing.T) {
	store := NewStore()
	base := mustAddEvidenceClaim(t, store, "agreement-temporary", "hourly rate", "USD 100", "2026-01-01", "2027-01-01", "")
	override := mustAddEvidenceClaim(t, store, "agreement-temporary", "hourly rate", "USD 125", "2026-06-01", "2026-07-01", base.ID)
	assertions := store.Overview().Assertions

	tests := []struct {
		date   string
		wantID string
	}{
		{date: "2026-05-31", wantID: base.ID},
		{date: "2026-06-01", wantID: override.ID},
		{date: "2026-06-30", wantID: override.ID},
		{date: "2026-07-01", wantID: base.ID},
		{date: "2026-07-02", wantID: base.ID},
	}
	for _, test := range tests {
		t.Run(test.date, func(t *testing.T) {
			date, err := time.Parse("2006-01-02", test.date)
			if err != nil {
				t.Fatalf("time.Parse(%q) error = %v", test.date, err)
			}
			got, conflict := CurrentAssertionsForDate(assertions, "agreement-temporary", "hourly rate", date, nil)
			if conflict {
				t.Errorf("CurrentAssertionsForDate(%s) conflict = true, want false", test.date)
			}
			if len(got) != 1 {
				t.Fatalf("CurrentAssertionsForDate(%s) = %#v, want exactly assertion %s", test.date, got, test.wantID)
			}
			if got[0].ID != test.wantID {
				t.Errorf("CurrentAssertionsForDate(%s) assertion ID = %q, want %q", test.date, got[0].ID, test.wantID)
			}
		})
	}
}

func TestCurrentAssertionsForDatePreservesSupersessionChainAcrossValidityWindows(t *testing.T) {
	store := NewStore()
	first := mustAddEvidenceClaim(t, store, "agreement-chain", "hourly_rate", "USD 75", "2026-01-01", "2026-12-31", "")
	second := mustAddEvidenceClaim(t, store, "agreement-chain", "hourly_rate", "USD 90", "2026-04-01", "2026-06-30", first.ID)
	third := mustAddEvidenceClaim(t, store, "agreement-chain", "hourly_rate", "USD 110", "2026-07-01", "2026-12-31", second.ID)

	current, conflict := CurrentAssertionsForDate(store.Overview().Assertions, "agreement-chain", "hourly_rate", time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), nil)
	if conflict || len(current) != 1 || current[0].ID != third.ID {
		t.Fatalf("current assertions/conflict after bounded supersession chain = %#v/%v, want only final assertion %s and no conflict", current, conflict, third.ID)
	}
}

func TestCurrentAssertionsForDateBreaksSupersessionChainAtRetractedAssertion(t *testing.T) {
	store := NewStore()
	first := mustAddEvidenceClaim(t, store, "agreement-retracted-chain", "hourly_rate", "USD 75", "2026-01-01", "2026-12-31", "")
	second := mustAddEvidenceClaim(t, store, "agreement-retracted-chain", "hourly_rate", "USD 90", "2026-04-01", "2026-06-30", first.ID)
	third := mustAddEvidenceClaim(t, store, "agreement-retracted-chain", "hourly_rate", "USD 110", "2026-07-01", "2026-12-31", second.ID)
	if _, err := store.RetractAssertion(second.ID, second.Version); err != nil {
		t.Fatalf("RetractAssertion(middle chain assertion) error = %v", err)
	}

	overview := store.Overview()
	current, conflict := CurrentAssertionsForDate(overview.Assertions, "agreement-retracted-chain", "hourly_rate", time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), overview.AssertionRetractions)
	if !conflict || len(current) != 2 {
		t.Fatalf("current assertions/conflict after middle retraction = %#v/%v, want first and final claims to remain in conflict", current, conflict)
	}
	if current[0].ID != first.ID && current[1].ID != first.ID {
		t.Fatalf("current assertions %#v omit unblocked predecessor %s", current, first.ID)
	}
	if current[0].ID != third.ID && current[1].ID != third.ID {
		t.Fatalf("current assertions %#v omit final claim %s", current, third.ID)
	}
}

func TestRetractAssertionRetainsHistoryAndExcludesItFromCurrentAuthority(t *testing.T) {
	store := NewStore()
	original := mustAddEvidenceClaim(t, store, "agreement-retract", "hourly_rate", "USD 75", "2026-01-01", "2026-12-31", "")
	retracted := mustAddEvidenceClaim(t, store, "agreement-retract", "hourly_rate", "USD 90", "2026-01-01", "2026-12-31", "")
	historyBefore := len(store.Overview().History)

	if _, err := store.RetractAssertion(retracted.ID, retracted.Version+1); !errors.Is(err, ErrAssertionVersionConflict) {
		t.Fatalf("RetractAssertion(stale version) error = %v, want ErrAssertionVersionConflict", err)
	}
	if got := len(store.Overview().History); got != historyBefore {
		t.Fatalf("history after stale retraction = %d entries, want unchanged %d", got, historyBefore)
	}

	event, err := store.RetractAssertion(retracted.ID, retracted.Version)
	if err != nil {
		t.Fatalf("RetractAssertion(current version) error = %v", err)
	}
	afterFirstRetraction := store.Overview()
	if len(afterFirstRetraction.Assertions) != 2 || afterFirstRetraction.Assertions[1].ID != retracted.ID {
		t.Fatalf("retained assertions = %#v, want both original assertion records", afterFirstRetraction.Assertions)
	}
	if len(afterFirstRetraction.AssertionRetractions) != 1 || afterFirstRetraction.AssertionRetractions[0] != event {
		t.Fatalf("assertion_retractions = %#v, want the recorded event %#v", afterFirstRetraction.AssertionRetractions, event)
	}
	if len(afterFirstRetraction.Conflicts) != 0 {
		t.Fatalf("conflicts after retraction = %#v, want none", afterFirstRetraction.Conflicts)
	}
	active, conflict := CurrentAssertionsForDate(afterFirstRetraction.Assertions, "agreement-retract", "hourly_rate", time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), afterFirstRetraction.AssertionRetractions)
	if conflict || len(active) != 1 || active[0].ID != original.ID {
		t.Fatalf("current assertions/conflict after retraction = %#v/%v, want original only and no conflict", active, conflict)
	}
	lastHistory := afterFirstRetraction.History[len(afterFirstRetraction.History)-1]
	if lastHistory.Kind != "assertion.retracted" || lastHistory.EntityID != retracted.ID || lastHistory.PreviousHash == "" || lastHistory.Hash == "" {
		t.Fatalf("retraction history event = %#v, want hash-linked assertion.retracted event", lastHistory)
	}

	if repeated, err := store.RetractAssertion(retracted.ID, retracted.Version); err != nil || repeated != event {
		t.Fatalf("repeated RetractAssertion() = %#v, %v; want same event %#v", repeated, err, event)
	}
	if got := len(store.Overview().History); got != historyBefore+1 {
		t.Fatalf("history after idempotent retraction = %d entries, want %d", got, historyBefore+1)
	}
}

func TestRetractAssertionIfCurrentRejectsStaleDigestsWithoutChangingHistory(t *testing.T) {
	store := NewStore()
	assertion := mustAddEvidenceClaim(t, store, "agreement-retract-digest", "monthly cap", "USD 125", "2026-01-01", "2026-12-31", "")
	assertionSHA256 := testAssertionSHA256(t, assertion)
	before := store.Overview()
	badSourceSHA256 := differentSHA256(assertion.SourceSHA256)
	badAssertionSHA256 := differentSHA256(assertionSHA256)

	tests := []struct {
		name          string
		version       int
		assertionHash string
		sourceHash    string
		wantErr       error
	}{
		{name: "stale assertion version", version: assertion.Version + 1, assertionHash: assertionSHA256, sourceHash: assertion.SourceSHA256, wantErr: ErrAssertionVersionConflict},
		{name: "changed assertion digest", version: assertion.Version, assertionHash: badAssertionSHA256, sourceHash: assertion.SourceSHA256, wantErr: ErrAssertionRetractionPrecondition},
		{name: "changed source digest", version: assertion.Version, assertionHash: assertionSHA256, sourceHash: badSourceSHA256, wantErr: ErrAssertionRetractionPrecondition},
		{name: "malformed source digest", version: assertion.Version, assertionHash: assertionSHA256, sourceHash: "not-a-sha256", wantErr: ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := store.RetractAssertionIfCurrent(assertion.ID, tt.version, tt.assertionHash, tt.sourceHash); !errors.Is(err, tt.wantErr) {
				t.Fatalf("RetractAssertionIfCurrent() error = %v, want %v", err, tt.wantErr)
			}
			after := store.Overview()
			if len(after.AssertionRetractions) != 0 || !reflect.DeepEqual(after.History, before.History) || !reflect.DeepEqual(after.Assertions, before.Assertions) {
				t.Fatalf("mismatched precondition changed store: retractions=%#v history=%#v assertions=%#v", after.AssertionRetractions, after.History, after.Assertions)
			}
		})
	}

	store.mu.Lock()
	source := store.sources[assertion.SourceID]
	source.content = []byte("corrupted synthetic source bytes")
	store.sources[assertion.SourceID] = source
	store.mu.Unlock()
	if _, err := store.RetractAssertionIfCurrent(assertion.ID, assertion.Version, assertionSHA256, assertion.SourceSHA256); !errors.Is(err, ErrAssertionRetractionPrecondition) {
		t.Fatalf("RetractAssertionIfCurrent(corrupt retained bytes) error = %v, want %v", err, ErrAssertionRetractionPrecondition)
	}
	corrupt := store.Overview()
	if len(corrupt.AssertionRetractions) != 0 || !reflect.DeepEqual(corrupt.History, before.History) {
		t.Fatal("corrupt retained source bytes changed retraction or history state")
	}
}

func TestRetractAssertionIfCurrentAppendsOneEventForConcurrentExactCalls(t *testing.T) {
	store := NewStore()
	assertion := mustAddEvidenceClaim(t, store, "agreement-retract-race", "monthly cap", "USD 125", "2026-01-01", "2026-12-31", "")
	assertionSHA256 := testAssertionSHA256(t, assertion)
	historyBefore := len(store.Overview().History)

	const callers = 12
	events := make([]AssertionRetraction, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	wg.Add(callers)
	for i := 0; i < callers; i++ {
		go func(index int) {
			defer wg.Done()
			events[index], errs[index] = store.RetractAssertionIfCurrent(assertion.ID, assertion.Version, assertionSHA256, assertion.SourceSHA256)
		}(i)
	}
	wg.Wait()
	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("concurrent RetractAssertionIfCurrent() caller %d error = %v", i, errs[i])
		}
		if events[i] != events[0] {
			t.Fatalf("concurrent event %d = %#v, want original event %#v", i, events[i], events[0])
		}
	}

	after := store.Overview()
	if len(after.Assertions) != 1 || after.Assertions[0] != assertion || len(after.AssertionRetractions) != 1 || after.AssertionRetractions[0] != events[0] {
		t.Fatalf("concurrent exact retirement changed original assertion/history unexpectedly: %#v", after)
	}
	if len(after.History) != historyBefore+1 || after.History[len(after.History)-1].Kind != "assertion.retracted" {
		t.Fatalf("history after concurrent retirement = %#v, want exactly one appended assertion.retracted event", after.History)
	}
}

func testAssertionSHA256(t *testing.T, assertion Assertion) string {
	t.Helper()
	encoded, err := json.Marshal(assertion)
	if err != nil {
		t.Fatalf("json.Marshal(assertion) error = %v", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func differentSHA256(value string) string {
	if strings.HasPrefix(value, "0") {
		return "1" + value[1:]
	}
	return "0" + value[1:]
}

func TestCompareSourcesReviewsBaselineAssertionQuotesWithoutJudgingSupport(t *testing.T) {
	store := NewStore()
	baselineText := "Rate is USD 150 per hour.\nDeposit due by the fifth business day.\nNotice is 30 days.\n"
	comparisonText := "Rate is USD 200 per hour.\nDeposit due by the fifth business day.\nSecond reminder repeats the fifth business day.\nNotice is 30 days.\n"
	baseline, err := store.Import([]byte(baselineText), "baseline.txt", "text/plain", "Synthetic client", "agreement-synthetic")
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := store.Import([]byte(comparisonText), "comparison.txt", "text/plain", "Synthetic client", "agreement-synthetic")
	if err != nil {
		t.Fatal(err)
	}
	acceptQuotedAssertion := func(predicate, value, quote string) Assertion {
		t.Helper()
		start := strings.Index(baselineText, quote)
		if start < 0 {
			t.Fatalf("baseline quote %q is missing from test text", quote)
		}
		span, err := store.CreateSpan(baseline.ID, start, start+len(quote))
		if err != nil {
			t.Fatalf("CreateSpan(%q): %v", quote, err)
		}
		assertion, err := store.AcceptAssertion(AssertionInput{
			SpanID: span.ID, AgreementID: baseline.AgreementID, Predicate: predicate, Value: value,
		})
		if err != nil {
			t.Fatalf("AcceptAssertion(%q): %v", predicate, err)
		}
		return assertion
	}
	missing := acceptQuotedAssertion("hourly_rate", "USD 150 per hour", "USD 150 per hour")
	repeated := acceptQuotedAssertion("deposit_due", "fifth business day", "the fifth business day")
	unique := acceptQuotedAssertion("notice_period", "30 days", "30 days")
	historyBefore := len(store.Overview().History)

	result, err := store.CompareSources(baseline.ID, comparison.ID)
	if err != nil {
		t.Fatalf("CompareSources() error = %v, want nil", err)
	}
	if result.ContentStatus != "changed" || result.Baseline.ID != baseline.ID || result.Comparison.ID != comparison.ID || result.TotalBaselineAssertions != 3 || result.BaselineAssertionsCapped {
		t.Fatalf("comparison summary = %#v, want changed content and three baseline assertions", result)
	}
	if len(result.BaselineAssertions) != 3 {
		t.Fatalf("baseline assertion rows = %d, want 3", len(result.BaselineAssertions))
	}
	byID := make(map[string]SourceAssertionReview, len(result.BaselineAssertions))
	for _, review := range result.BaselineAssertions {
		byID[review.AssertionID] = review
	}
	if got := byID[missing.ID]; got.QuoteStatus != "missing" || got.Quote != "USD 150 per hour" || got.ComparisonStartByte != nil {
		t.Errorf("missing quote review = %#v, want exact quote marked missing", got)
	}
	if got := byID[repeated.ID]; got.QuoteStatus != "repeated" || got.Quote != "the fifth business day" || got.ComparisonStartByte != nil {
		t.Errorf("repeated quote review = %#v, want multiple exact occurrences", got)
	}
	if got := byID[unique.ID]; got.QuoteStatus != "unique" || got.Quote != "30 days" || got.ComparisonStartByte == nil || *got.ComparisonStartByte != strings.Index(comparisonText, "30 days") {
		t.Errorf("unique quote review = %#v, want its exact comparison byte offset", got)
	}
	if got := len(store.Overview().History); got != historyBefore {
		t.Errorf("read-only comparison changed history length to %d, want %d", got, historyBefore)
	}

	identical, err := store.Import([]byte(baselineText), "copy.txt", "text/plain", "Synthetic client", "agreement-synthetic")
	if err != nil {
		t.Fatal(err)
	}
	unchanged, err := store.CompareSources(baseline.ID, identical.ID)
	if err != nil || unchanged.ContentStatus != "unchanged" {
		t.Errorf("CompareSources(identical bytes) = status %q, error %v; want unchanged", unchanged.ContentStatus, err)
	}
	if _, err := store.CompareSources(baseline.ID, baseline.ID); !errors.Is(err, ErrInvalid) {
		t.Errorf("CompareSources(same id) error = %v, want ErrInvalid", err)
	}
	if _, err := store.CompareSources(baseline.ID, "src_missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("CompareSources(missing candidate) error = %v, want ErrNotFound", err)
	}
}

func TestCompareSourcesBoundsAssertionRowsAndQuoteBytes(t *testing.T) {
	store := NewStore()
	content := strings.Repeat("x", MaxSourceComparisonQuoteBytes+1)
	baseline, err := store.Import([]byte(content), "baseline.txt", "text/plain", "", "agreement-cap")
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := store.Import([]byte(content), "comparison.txt", "text/plain", "", "agreement-cap")
	if err != nil {
		t.Fatal(err)
	}
	span, err := store.CreateSpan(baseline.ID, 0, len(content))
	if err != nil {
		t.Fatal(err)
	}
	for range MaxSourceComparisonAssertionRows + 1 {
		if _, err := store.AcceptAssertion(AssertionInput{SpanID: span.ID, AgreementID: "agreement-cap", Predicate: "bounded", Value: "synthetic"}); err != nil {
			t.Fatalf("AcceptAssertion() error = %v", err)
		}
	}
	result, err := store.CompareSources(baseline.ID, comparison.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.TotalBaselineAssertions != MaxSourceComparisonAssertionRows+1 || len(result.BaselineAssertions) != MaxSourceComparisonAssertionRows || !result.BaselineAssertionsCapped {
		t.Fatalf("comparison row bounds = total %d, rows %d, capped %v", result.TotalBaselineAssertions, len(result.BaselineAssertions), result.BaselineAssertionsCapped)
	}
	if result.BaselineAssertions[0].QuoteStatus != "quote_too_large_to_compare" || result.BaselineAssertions[0].Quote != "" || result.BaselineAssertions[0].QuoteByteLength != len(content) {
		t.Fatalf("oversized quote review = %#v, want bounded status without quote contents", result.BaselineAssertions[0])
	}
}

func TestOwnerDeclaredSourcePredecessorsAreAcyclicAndCorrectable(t *testing.T) {
	store := NewStore()
	importSource := func(name string) Source {
		t.Helper()
		source, err := store.Import([]byte("Synthetic snapshot: "+name), name+".txt", "text/plain", "", "agreement-lineage")
		if err != nil {
			t.Fatalf("Import(%s): %v", name, err)
		}
		return source
	}
	first, second, third := importSource("first"), importSource("second"), importSource("third")

	declared, err := store.DeclareSourcePredecessor(second.ID, first.ID)
	if err != nil {
		t.Fatalf("DeclareSourcePredecessor() error = %v", err)
	}
	if declared.SourceID != second.ID || declared.PredecessorSourceID != first.ID || declared.Version != 1 || declared.EventID == "" {
		t.Fatalf("initial lineage = %#v, want owner-declared first version", declared)
	}
	historyAfterDeclare := len(store.Overview().History)
	duplicate, err := store.DeclareSourcePredecessor(second.ID, first.ID)
	if err != nil || duplicate.EventID != declared.EventID || len(store.Overview().History) != historyAfterDeclare {
		t.Errorf("same predecessor declaration = %#v, error %v, history %d; want idempotent unchanged link", duplicate, err, len(store.Overview().History))
	}
	if _, err := store.DeclareSourcePredecessor(first.ID, second.ID); !errors.Is(err, ErrLineageConflict) {
		t.Errorf("cyclic predecessor declaration error = %v, want ErrLineageConflict", err)
	}
	branch, err := store.DeclareSourcePredecessor(third.ID, first.ID)
	if err != nil || branch.PredecessorSourceID != first.ID {
		t.Errorf("second successor of the same source = %#v, error %v; want valid branch", branch, err)
	}

	replacement, err := store.DeclareSourcePredecessor(second.ID, third.ID)
	if err != nil {
		t.Fatalf("replace predecessor: %v", err)
	}
	overview := store.Overview()
	if replacement.Version != 2 || replacement.PredecessorSourceID != third.ID || replacement.EventID == declared.EventID || len(overview.SourceLineageEvents) != 3 {
		t.Fatalf("replacement = %#v; events = %#v", replacement, overview.SourceLineageEvents)
	}
	var replacementEvent SourceLineageEvent
	for _, event := range overview.SourceLineageEvents {
		if event.ID == replacement.EventID {
			replacementEvent = event
			break
		}
	}
	if replacementEvent.Action != "replaced" || replacementEvent.PreviousPredecessorSourceID != first.ID || replacementEvent.PredecessorSourceID != third.ID || replacementEvent.SupersedesEventID != declared.EventID {
		t.Errorf("replacement history = %#v, want previous declaration retained", replacementEvent)
	}
	if len(overview.SourceLineage) != 2 {
		t.Errorf("current source lineage count = %d, want two active links", len(overview.SourceLineage))
	}

	removed, err := store.RetractSourcePredecessor(second.ID)
	if err != nil || !removed {
		t.Fatalf("RetractSourcePredecessor() = removed %v, error %v; want removed link", removed, err)
	}
	removedAgain, err := store.RetractSourcePredecessor(second.ID)
	if err != nil || removedAgain {
		t.Errorf("repeated retraction = removed %v, error %v; want idempotent no-op", removedAgain, err)
	}
	overview = store.Overview()
	if len(overview.SourceLineage) != 1 || len(overview.SourceLineageEvents) != 4 || overview.SourceLineageEvents[3].Action != "retracted" || overview.SourceLineageEvents[3].PreviousPredecessorSourceID != third.ID || overview.SourceLineageEvents[3].SupersedesEventID != replacement.EventID {
		t.Fatalf("retracted lineage overview = %#v", overview)
	}
	if overview.History[len(overview.History)-1].Kind != "source.lineage.retracted" {
		t.Errorf("last history kind = %q, want source.lineage.retracted", overview.History[len(overview.History)-1].Kind)
	}
}

func TestOwnerDeclaredSourcePredecessorCannotCrossProjectOrAgreementScope(t *testing.T) {
	store := NewStore()
	makeSource := func(filename, projectID, agreementID string) Source {
		t.Helper()
		source, err := store.ImportWithScope([]byte("Synthetic source: "+filename), filename, "text/plain", "", projectID, agreementID)
		if err != nil {
			t.Fatalf("ImportWithScope(%s) error = %v", filename, err)
		}
		return source
	}
	base := makeSource("base.txt", "project-alpha", "agreement-alpha")
	sameScope := makeSource("same-scope.txt", "project-alpha", "agreement-alpha")
	otherProject := makeSource("other-project.txt", "project-beta", "agreement-alpha")
	otherAgreement := makeSource("other-agreement.txt", "project-alpha", "agreement-beta")

	if _, err := store.DeclareSourcePredecessor(sameScope.ID, base.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(same scope) error = %v, want nil", err)
	}
	historyCount := len(store.Overview().History)
	for _, child := range []Source{otherProject, otherAgreement} {
		if _, err := store.DeclareSourcePredecessor(child.ID, base.ID); !errors.Is(err, ErrScope) {
			t.Errorf("DeclareSourcePredecessor(%s across scope) error = %v, want ErrScope", child.Filename, err)
		}
	}
	if got := len(store.Overview().History); got != historyCount {
		t.Fatalf("history after rejected cross-scope declarations = %d, want unchanged %d", got, historyCount)
	}
}

func TestOwnerDeclaredSourcePredecessorRejectsInvalidAndCapsHistory(t *testing.T) {
	store := NewStore()
	first, err := store.Import([]byte("Synthetic first"), "first.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Import([]byte("Synthetic second"), "second.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeclareSourcePredecessor(first.ID, first.ID); !errors.Is(err, ErrInvalid) {
		t.Errorf("same-source predecessor error = %v, want ErrInvalid", err)
	}
	if _, err := store.DeclareSourcePredecessor(first.ID, "src_missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing predecessor error = %v, want ErrNotFound", err)
	}
	if _, err := store.RetractSourcePredecessor("src_missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("retract missing source error = %v, want ErrNotFound", err)
	}
	store.sourceLineageEvents = make([]SourceLineageEvent, MaxSourceLineageEvents)
	if _, err := store.DeclareSourcePredecessor(second.ID, first.ID); !errors.Is(err, ErrLineageLimit) {
		t.Errorf("lineage event cap error = %v, want ErrLineageLimit", err)
	}
}

func TestPreviewSourceLineageShowsOnlyDirectAssertionsOnDeclaredDescendantPaths(t *testing.T) {
	store := NewStore()
	importSnapshot := func(filename, body string) Source {
		t.Helper()
		source, err := store.Import([]byte(body), filename, "text/plain", "", "lineage-impact-scope")
		if err != nil {
			t.Fatalf("import synthetic snapshot %s: %v", filename, err)
		}
		return source
	}
	root := importSnapshot("impact-root.txt", "hidden synthetic root source text")
	branchA := importSnapshot("impact-branch-a.txt", "hidden synthetic branch a source text")
	branchB := importSnapshot("impact-branch-b.txt", "hidden synthetic branch b source text")
	grandchild := importSnapshot("impact-grandchild.txt", "hidden synthetic descendant source text")
	unrelated := importSnapshot("impact-unrelated.txt", "hidden synthetic unrelated source text")
	for _, relation := range [][2]string{{branchA.ID, root.ID}, {branchB.ID, root.ID}, {grandchild.ID, branchA.ID}} {
		if _, err := store.DeclareSourcePredecessor(relation[0], relation[1]); err != nil {
			t.Fatalf("declare synthetic source relation %s -> %s: %v", relation[0], relation[1], err)
		}
	}
	acceptOnSource := func(source Source, predicate, value string) Assertion {
		t.Helper()
		span, err := store.CreateSpan(source.ID, 0, source.ByteLength)
		if err != nil {
			t.Fatalf("create exact synthetic span for %s: %v", source.ID, err)
		}
		assertion, err := store.AcceptAssertion(AssertionInput{SpanID: span.ID, Predicate: predicate, Value: value})
		if err != nil {
			t.Fatalf("accept synthetic assertion on %s: %v", source.ID, err)
		}
		return assertion
	}
	rootAssertion := acceptOnSource(root, "root term", "root value")
	branchAssertion := acceptOnSource(branchA, "branch term", "branch value")
	grandchildAssertion := acceptOnSource(grandchild, "descendant term", "descendant value")
	unrelatedAssertion := acceptOnSource(unrelated, "unrelated term", "unrelated value")
	historyBefore := len(store.Overview().History)

	preview, err := store.PreviewSourceLineage(root.ID)
	if err != nil {
		t.Fatalf("preview source lineage: %v", err)
	}
	if preview.RootSourceID != root.ID || preview.LineageVerified || len(preview.Descendants) != 3 || len(preview.Assertions) != 3 {
		t.Fatalf("source lineage preview = %#v; want three owner-declared descendants and only their three direct assertions", preview)
	}
	paths := make(map[string][]string)
	for _, node := range preview.Descendants {
		paths[node.SourceID] = node.Path
	}
	wantGrandchildPath := []string{root.ID, branchA.ID, grandchild.ID}
	if !reflect.DeepEqual(paths[grandchild.ID], wantGrandchildPath) {
		t.Errorf("grandchild path = %v, want %v", paths[grandchild.ID], wantGrandchildPath)
	}
	assertionPaths := make(map[string][]string)
	for _, reference := range preview.Assertions {
		assertionPaths[reference.AssertionID] = reference.Path
	}
	if !reflect.DeepEqual(assertionPaths[rootAssertion.ID], []string{root.ID}) || !reflect.DeepEqual(assertionPaths[branchAssertion.ID], []string{root.ID, branchA.ID}) || !reflect.DeepEqual(assertionPaths[grandchildAssertion.ID], wantGrandchildPath) {
		t.Errorf("direct assertion paths = %#v", assertionPaths)
	}
	for _, reference := range preview.Assertions {
		if reference.AssertionID == unrelatedAssertion.ID || reference.SourceID == unrelated.ID {
			t.Errorf("unrelated assertion appeared in preview: %#v", reference)
		}
	}
	encoded, err := json.Marshal(preview)
	if err != nil {
		t.Fatalf("marshal source lineage preview: %v", err)
	}
	if strings.Contains(string(encoded), "hidden synthetic") {
		t.Errorf("lineage preview returned imported source text: %s", encoded)
	}
	if got := len(store.Overview().History); got != historyBefore {
		t.Errorf("read-only lineage preview changed history to %d, want %d", got, historyBefore)
	}
	if _, err := store.PreviewSourceLineage("src_missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown lineage preview error = %v, want ErrNotFound", err)
	}
}

func TestPreviewSourceLineageReportsDescendantDepthAndAssertionTruncation(t *testing.T) {
	store := NewStore()
	importSnapshot := func(filename string) Source {
		t.Helper()
		source, err := store.Import([]byte("Synthetic bounded snapshot."), filename, "text/plain", "", "bounded-lineage-scope")
		if err != nil {
			t.Fatalf("import synthetic snapshot %s: %v", filename, err)
		}
		return source
	}
	wideRoot := importSnapshot("wide-root.txt")
	span, err := store.CreateSpan(wideRoot.ID, 0, wideRoot.ByteLength)
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < MaxSourceLineagePreviewAssertions+1; index++ {
		if _, err := store.AcceptAssertion(AssertionInput{SpanID: span.ID, Predicate: fmt.Sprintf("claim-%03d", index), Value: "synthetic value"}); err != nil {
			t.Fatalf("accept bounded synthetic assertion %d: %v", index, err)
		}
	}
	for index := 0; index < MaxSourceLineagePreviewDescendants+1; index++ {
		child := importSnapshot(fmt.Sprintf("wide-child-%03d.txt", index))
		if _, err := store.DeclareSourcePredecessor(child.ID, wideRoot.ID); err != nil {
			t.Fatalf("declare wide synthetic descendant %d: %v", index, err)
		}
	}
	wide, err := store.PreviewSourceLineage(wideRoot.ID)
	if err != nil {
		t.Fatalf("preview wide synthetic graph: %v", err)
	}
	if len(wide.Descendants) != MaxSourceLineagePreviewDescendants || !wide.DescendantsTruncated {
		t.Errorf("wide descendant preview = %d rows, truncated %v; want cap %d and truncation", len(wide.Descendants), wide.DescendantsTruncated, MaxSourceLineagePreviewDescendants)
	}
	if wide.AssertionReferenceCount != MaxSourceLineagePreviewAssertions+1 || len(wide.Assertions) != MaxSourceLineagePreviewAssertions || !wide.AssertionsTruncated {
		t.Errorf("wide assertion preview = count %d, rows %d, truncated %v; want total 101, cap %d, and truncation", wide.AssertionReferenceCount, len(wide.Assertions), wide.AssertionsTruncated, MaxSourceLineagePreviewAssertions)
	}
	if len(wide.Assertions) > 0 && (wide.Assertions[0].Predicate != "claim-000" || wide.Assertions[len(wide.Assertions)-1].Predicate != "claim-099") {
		t.Errorf("bounded assertions are not the deterministic first 100 predicates: first=%q last=%q", wide.Assertions[0].Predicate, wide.Assertions[len(wide.Assertions)-1].Predicate)
	}

	deepRoot := importSnapshot("deep-root.txt")
	previous := deepRoot
	for index := 1; index <= MaxSourceLineagePreviewPathNodes; index++ {
		child := importSnapshot(fmt.Sprintf("deep-child-%03d.txt", index))
		if _, err := store.DeclareSourcePredecessor(child.ID, previous.ID); err != nil {
			t.Fatalf("declare deep synthetic descendant %d: %v", index, err)
		}
		previous = child
	}
	deep, err := store.PreviewSourceLineage(deepRoot.ID)
	if err != nil {
		t.Fatalf("preview deep synthetic graph: %v", err)
	}
	if len(deep.Descendants) != MaxSourceLineagePreviewPathNodes-1 || !deep.DescendantsTruncated {
		t.Errorf("deep descendant preview = %d rows, truncated %v; want %d rows and truncation", len(deep.Descendants), deep.DescendantsTruncated, MaxSourceLineagePreviewPathNodes-1)
	}
}

func mustAddEvidenceClaim(t *testing.T, store *Store, scope, predicate, value, validFrom, validUntil, supersedes string) Assertion {
	t.Helper()
	assertion, err := addEvidenceClaim(store, scope, predicate, value, validFrom, validUntil, supersedes)
	if err != nil {
		t.Fatalf("add synthetic evidence claim: %v", err)
	}
	return assertion
}

func addEvidenceClaim(store *Store, scope, predicate, value, validFrom, validUntil, supersedes string) (Assertion, error) {
	content := []byte("Synthetic agreement evidence: " + value)
	source, err := store.Import(content, "synthetic-claim.txt", "text/plain", "Synthetic counterparty", scope)
	if err != nil {
		return Assertion{}, err
	}
	span, err := store.CreateSpan(source.ID, 0, len(content))
	if err != nil {
		return Assertion{}, err
	}
	return store.AcceptAssertion(AssertionInput{
		SpanID: span.ID, AgreementID: scope, Predicate: predicate, Value: value,
		ValidFrom: validFrom, ValidUntil: validUntil, SupersedesAssertionID: supersedes,
	})
}
