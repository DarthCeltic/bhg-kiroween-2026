package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestExpectedEventSourceDigestMismatchPreservesAcceptedAssertionHistory(t *testing.T) {
	t.Parallel()

	store := NewStore()
	original := []byte("Synthetic event body: the agreed rate is USD 125/hour.\r\n")
	originalHash := sha256.Sum256(original)
	expectedSourceSHA256 := hex.EncodeToString(originalHash[:])
	input := EventBodyImportInput{
		Data:                 original,
		EventID:              "evt_synthetic-assertion-source-binding-001",
		EventPayloadSHA256:   strings.Repeat("a", sha256.Size*2),
		ExpectedSourceSHA256: expectedSourceSHA256,
	}

	source, created, err := store.ImportFromEventBodyWithExpectedSourceSHA256(input)
	if err != nil || !created {
		t.Fatalf("ImportFromEventBodyWithExpectedSourceSHA256(original) = (%+v, %v, %v); want one imported source", source, created, err)
	}
	quote := []byte("USD 125/hour.")
	quoteStart := bytes.Index(original, quote)
	if quoteStart < 0 {
		t.Fatal("bytes.Index(original, quote) = -1; want the synthetic assertion quote")
	}
	span, err := store.CreateSpan(source.ID, quoteStart, quoteStart+len(quote))
	if err != nil {
		t.Fatalf("CreateSpan(%s, %d, %d) error = %v; want the exact quote span", source.ID, quoteStart, quoteStart+len(quote), err)
	}
	assertion, err := store.AcceptAssertion(AssertionInput{
		SpanID:    span.ID,
		Predicate: "Hourly rate",
		Value:     "USD 125/hour",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(%s) error = %v; want accepted synthetic assertion", span.ID, err)
	}
	if assertion.OwnerValidation != "accepted_by_owner" || assertion.SourceID != source.ID ||
		assertion.SourceSHA256 != expectedSourceSHA256 || assertion.EvidenceSpanID != span.ID {
		t.Fatalf("AcceptAssertion(%+v) binding = source %s/%s span %s owner %s; want source %s/%s span %s accepted_by_owner",
			assertion, assertion.SourceID, assertion.SourceSHA256, assertion.EvidenceSpanID, assertion.OwnerValidation,
			source.ID, expectedSourceSHA256, span.ID)
	}
	before := store.Overview()
	if len(before.Sources) != 1 || len(before.Spans) != 1 || len(before.Assertions) != 1 {
		t.Fatalf("Overview() before mismatched replay = %d sources, %d spans, %d assertions; want 1/1/1",
			len(before.Sources), len(before.Spans), len(before.Assertions))
	}

	altered := append([]byte(nil), original...)
	rateOffset := bytes.Index(altered, []byte("125"))
	if rateOffset < 0 {
		t.Fatal("bytes.Index(altered, rate) = -1; want the synthetic rate bytes")
	}
	altered[rateOffset+2] = '6'
	alteredHash := sha256.Sum256(altered)
	if alteredSHA256 := hex.EncodeToString(alteredHash[:]); alteredSHA256 == expectedSourceSHA256 {
		t.Fatalf("SHA256(altered) = %s, want a digest different from original %s", alteredSHA256, expectedSourceSHA256)
	}

	input.Data = altered
	got, alteredCreated, err := store.ImportFromEventBodyWithExpectedSourceSHA256(input)
	if !errors.Is(err, ErrSourceDigestMismatch) {
		t.Fatalf("ImportFromEventBodyWithExpectedSourceSHA256(altered, expected original %s) error = %v; want ErrSourceDigestMismatch",
			expectedSourceSHA256, err)
	}
	if alteredCreated || got.ID != "" {
		t.Fatalf("ImportFromEventBodyWithExpectedSourceSHA256(altered) = (%+v, created=%v); want no source result or mutation", got, alteredCreated)
	}
	afterMismatch := store.Overview()
	if !reflect.DeepEqual(afterMismatch, before) {
		t.Fatalf("Overview() after mismatched bytes changed accepted source/assertion history:\nbefore=%+v\nafter=%+v", before, afterMismatch)
	}
	if len(afterMismatch.Assertions) != 1 || afterMismatch.Assertions[0].ID != assertion.ID ||
		afterMismatch.Assertions[0].SourceID != source.ID || afterMismatch.Assertions[0].SourceSHA256 != expectedSourceSHA256 {
		t.Fatalf("assertion history after mismatch = %+v; want the same accepted assertion bound to original source %s/%s",
			afterMismatch.Assertions, source.ID, expectedSourceSHA256)
	}
	detail, err := store.Detail(source.ID)
	if err != nil {
		t.Fatalf("Detail(%s) after mismatched bytes error = %v; want original source readback", source.ID, err)
	}
	if !bytes.Equal([]byte(detail.Text), original) || detail.Source.SHA256 != expectedSourceSHA256 {
		t.Fatalf("Detail(%s) after mismatch = bytes %q, digest %s; want original bytes %q and digest %s",
			source.ID, detail.Text, detail.Source.SHA256, original, expectedSourceSHA256)
	}

	input.Data = append([]byte(nil), original...)
	replay, replayCreated, err := store.ImportFromEventBodyWithExpectedSourceSHA256(input)
	if err != nil || replayCreated || replay.ID != source.ID {
		t.Fatalf("ImportFromEventBodyWithExpectedSourceSHA256(original replay) = (%+v, created=%v, %v); want same source %s without creation",
			replay, replayCreated, err, source.ID)
	}
	afterReplay := store.Overview()
	if !reflect.DeepEqual(afterReplay, before) {
		t.Fatalf("Overview() after valid replay following rejection changed source/assertion history:\nbefore=%+v\nafter=%+v", before, afterReplay)
	}
}
