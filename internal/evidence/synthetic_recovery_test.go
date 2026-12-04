package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"
)

func TestRestoreSyntheticSessionEvidenceReopensExactCitationAndVersion(t *testing.T) {
	content := []byte("Synthetic agreement: rate USD 75.25 per hour.")
	digest := sha256.Sum256(content)
	createdAt := time.Date(2026, time.November, 8, 12, 0, 0, 0, time.UTC)
	source := Source{
		ID: "src_recovery_test", Filename: "synthetic-agreement.txt", ContentType: "text/plain; charset=utf-8",
		ByteLength: len(content), SHA256: hex.EncodeToString(digest[:]), CreatedAt: createdAt,
		CounterpartyHint: "Synthetic Client", ProjectID: "project-recovery", AgreementID: "agreement-recovery",
	}
	span := Span{
		ID: "spn_recovery_test", SourceID: source.ID,
		StartByte: len("Synthetic agreement: rate "), EndByte: len(content),
		Quote: "USD 75.25 per hour.", CreatedAt: createdAt,
	}
	assertion := Assertion{
		ID: "ast_recovery_test", ProjectID: source.ProjectID, AgreementID: source.AgreementID,
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", Version: 1,
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: span.ID, SourceID: source.ID,
		SourceSHA256: source.SHA256, RecordedAt: createdAt,
	}
	store := NewStore()
	if err := store.RestoreSyntheticSessionEvidence(
		[]RecoveredSyntheticSource{{Source: source, Content: content, ExtractionState: "extracted"}},
		[]RecoveredSyntheticAssertion{{Assertion: assertion, Span: span}},
	); err != nil {
		t.Fatalf("RestoreSyntheticSessionEvidence(exact source and citation) = %v, want nil", err)
	}
	detail, err := store.Detail(source.ID)
	if err != nil || detail.Text != string(content) || detail.Source.SHA256 != source.SHA256 {
		t.Fatalf("Detail(%q) = digest %q, text %q, error %v; want exact recovered bytes and digest",
			source.ID, detail.Source.SHA256, detail.Text, err)
	}
	overview := store.Overview()
	if len(overview.Assertions) != 1 || overview.Assertions[0] != assertion || len(overview.Spans) != 1 || overview.Spans[0] != span {
		t.Fatalf("Overview() recovered assertions/spans = %+v / %+v; want exact accepted assertion and cited span",
			overview.Assertions, overview.Spans)
	}
	current, conflict := CurrentAssertionsForDateInScope(overview.Assertions,
		AssertionScope{ProjectID: source.ProjectID, AgreementID: source.AgreementID}, "Hourly rate", createdAt, nil)
	if conflict || len(current) != 1 || current[0].ID != assertion.ID {
		t.Fatalf("CurrentAssertionsForDateInScope(recovered assertion) = %+v, conflict %t; want the exact current claim", current, conflict)
	}
}

func TestRestoreSyntheticSessionEvidenceRejectsBadCitationWithoutPartialState(t *testing.T) {
	content := []byte("Synthetic agreement: rate USD 75.25 per hour.")
	digest := sha256.Sum256(content)
	createdAt := time.Date(2026, time.November, 8, 12, 0, 0, 0, time.UTC)
	source := Source{
		ID: "src_recovery_bad_citation", Filename: "synthetic-agreement.txt", ContentType: "text/plain; charset=utf-8",
		ByteLength: len(content), SHA256: hex.EncodeToString(digest[:]), CreatedAt: createdAt,
	}
	span := Span{ID: "spn_recovery_bad_citation", SourceID: source.ID, StartByte: 0, EndByte: len(content),
		Quote: "not the source bytes", CreatedAt: createdAt}
	assertion := Assertion{ID: "ast_recovery_bad_citation", Version: 1, Predicate: "Hourly rate", Value: "USD 75.25 per hour",
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: span.ID, SourceID: source.ID, SourceSHA256: source.SHA256, RecordedAt: createdAt}
	store := NewStore()
	err := store.RestoreSyntheticSessionEvidence(
		[]RecoveredSyntheticSource{{Source: source, Content: content, ExtractionState: "extracted"}},
		[]RecoveredSyntheticAssertion{{Assertion: assertion, Span: span}},
	)
	if err == nil {
		t.Fatal("RestoreSyntheticSessionEvidence(mismatched citation) = nil, want fail-closed error")
	}
	if got := len(store.Overview().Sources); got != 0 {
		t.Fatalf("Overview().Sources after rejected recovery = %d, want 0 with no partial state", got)
	}
}
