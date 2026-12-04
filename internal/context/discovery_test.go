package context

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestRankContextDiscoveryReturnsDeterministicUntrustedSuggestionsWithExactSpans(t *testing.T) {
	t.Parallel()
	firstText := "Intro. Monthly cap is USD 400. Another monthly cap applies."
	secondText := "The cap is reviewed monthly, but not together."
	sources := []ContextDiscoverySource{
		syntheticDiscoverySource("source-synthetic-b", "second.txt", secondText),
		syntheticDiscoverySource("source-synthetic-a", "first.txt", firstText),
	}

	result, err := RankContextDiscovery("monthly cap", sources, 10)
	if err != nil {
		t.Fatalf("RankContextDiscovery(query=%q, sources=%d, limit=10) error = %v, want nil", "monthly cap", len(sources), err)
	}
	if result.SchemaVersion != ContextDiscoverySchemaVersion || result.Authority != "discovery_only" || result.DataBoundary != "process_session_only" {
		t.Errorf("RankContextDiscovery() boundary = %q/%q/%q, want schema %q, discovery_only, process_session_only", result.SchemaVersion, result.Authority, result.DataBoundary, ContextDiscoverySchemaVersion)
	}
	if len(result.Candidates) != 2 || result.Candidates[0].Source.ID != "source-synthetic-a" || result.Candidates[0].Rank != 1 || result.Ambiguous {
		t.Fatalf("RankContextDiscovery() candidates = %+v ambiguous=%t, want deterministic source-synthetic-a first and no top tie", result.Candidates, result.Ambiguous)
	}
	first := result.Candidates[0]
	if !first.ContiguousTermsMatch || first.MatchedTermCount != 2 || first.OccurrenceCount != 4 || len(first.Spans) != 4 {
		t.Errorf("RankContextDiscovery() first candidate = %+v, want phrase match, 2 terms, 4 occurrences, 4 spans", first)
	}
	for _, span := range first.Spans {
		if span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(firstText) || firstText[span.StartByte:span.EndByte] != span.Text {
			t.Errorf("RankContextDiscovery() span %+v does not point to the exact source bytes", span)
		}
	}

	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("json.Marshal(discovery result) error = %v, want nil", err)
	}
	if strings.Contains(string(encoded), firstText) || strings.Contains(string(encoded), "assertion_value") {
		t.Errorf("RankContextDiscovery() JSON = %s, want matching spans only and no full source or assertion value", encoded)
	}

	reversed, err := RankContextDiscovery("monthly cap", []ContextDiscoverySource{sources[1], sources[0]}, 10)
	if err != nil {
		t.Fatalf("RankContextDiscovery(reversed input) error = %v, want nil", err)
	}
	if reversed.Candidates[0].Source.ID != result.Candidates[0].Source.ID || reversed.Candidates[0].OccurrenceCount != first.OccurrenceCount {
		t.Errorf("RankContextDiscovery(reversed input) first = %+v, want same deterministic result as %+v", reversed.Candidates[0], first)
	}
}

func TestRankContextDiscoveryMakesTiedTopSuggestionsExplicitlyAmbiguous(t *testing.T) {
	t.Parallel()
	first := syntheticDiscoverySource("source-synthetic-a", "a.txt", "Synthetic notice period is 14 days.")
	second := syntheticDiscoverySource("source-synthetic-b", "b.txt", "Synthetic notice period is 30 days.")

	result, err := RankContextDiscovery("notice period", []ContextDiscoverySource{second, first}, 1)
	if err != nil {
		t.Fatalf("RankContextDiscovery(tied query, limit=1) error = %v, want nil", err)
	}
	if !result.Ambiguous || len(result.Candidates) != 1 || result.Candidates[0].Source.ID != "source-synthetic-a" {
		t.Errorf("RankContextDiscovery(tied query) = ambiguous %t, candidates %+v, want tied status and stable first suggestion", result.Ambiguous, result.Candidates)
	}
}

func TestRankContextDiscoveryUsesUTF8ByteOffsetsAndRejectsUnverifiableSources(t *testing.T) {
	t.Parallel()
	text := "Préface: montant réglé le 8 août."
	source := syntheticDiscoverySource("source-synthetic-utf8", "utf8.txt", text)
	result, err := RankContextDiscovery("montant réglé", []ContextDiscoverySource{source}, 5)
	if err != nil {
		t.Fatalf("RankContextDiscovery(UTF-8 query) error = %v, want nil", err)
	}
	if len(result.Candidates) != 1 || len(result.Candidates[0].Spans) != 2 {
		t.Fatalf("RankContextDiscovery(UTF-8 query) candidates = %+v, want exact two token spans", result.Candidates)
	}
	for _, span := range result.Candidates[0].Spans {
		if text[span.StartByte:span.EndByte] != span.Text {
			t.Errorf("RankContextDiscovery(UTF-8 query) span %+v does not match source byte range", span)
		}
	}

	changed := source
	changed.Text += " changed"
	if _, err := RankContextDiscovery("montant", []ContextDiscoverySource{changed}, 5); !errors.Is(err, ErrContextDiscoveryInvalid) {
		t.Errorf("RankContextDiscovery(source digest mismatch) error = %v, want ErrContextDiscoveryInvalid", err)
	}
	if _, err := RankContextDiscovery("montant", []ContextDiscoverySource{source, source}, 5); !errors.Is(err, ErrContextDiscoveryInvalid) {
		t.Errorf("RankContextDiscovery(duplicate source ID) error = %v, want ErrContextDiscoveryInvalid", err)
	}
}

func TestRankContextDiscoveryRejectsInvalidAndOversizedQueriesOrScans(t *testing.T) {
	t.Parallel()
	validSource := syntheticDiscoverySource("source-synthetic-valid", "valid.txt", "A synthetic test document.")
	largeSources := make([]ContextDiscoverySource, 0, 17)
	largeText := strings.Repeat("x", 1<<20)
	for index := 0; index < 17; index++ {
		largeSources = append(largeSources, syntheticDiscoverySource("source-synthetic-large-"+strings.Repeat("x", index+1), "large.txt", largeText))
	}
	tests := []struct {
		name    string
		query   string
		sources []ContextDiscoverySource
		limit   int
		wantErr error
	}{
		{name: "empty query", query: " ", sources: []ContextDiscoverySource{validSource}, limit: 1, wantErr: ErrContextDiscoveryInvalid},
		{name: "control character", query: "synthetic\ntext", sources: []ContextDiscoverySource{validSource}, limit: 1, wantErr: ErrContextDiscoveryInvalid},
		{name: "too many terms", query: "one two three four five six seven eight nine", sources: []ContextDiscoverySource{validSource}, limit: 1, wantErr: ErrContextDiscoveryInvalid},
		{name: "bad limit", query: "synthetic", sources: []ContextDiscoverySource{validSource}, limit: ContextDiscoveryMaxResults + 1, wantErr: ErrContextDiscoveryInvalid},
		{name: "source count bound", query: "synthetic", sources: makeDiscoverySources(ContextDiscoveryMaxSources + 1), limit: 1, wantErr: ErrContextDiscoveryInvalid},
		{name: "scan byte bound", query: "synthetic", sources: largeSources, limit: 1, wantErr: ErrContextDiscoveryTooLarge},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			_, err := RankContextDiscovery(testCase.query, testCase.sources, testCase.limit)
			if !errors.Is(err, testCase.wantErr) {
				t.Errorf("RankContextDiscovery(query=%q, sources=%d, limit=%d) error = %v, want %v", testCase.query, len(testCase.sources), testCase.limit, err, testCase.wantErr)
			}
		})
	}
}

func syntheticDiscoverySource(id, filename, text string) ContextDiscoverySource {
	digest := sha256.Sum256([]byte(text))
	return ContextDiscoverySource{
		Reference: ContextSourceReference{
			ID: id, Filename: filename, ContentType: "text/plain; charset=utf-8",
			ByteLength: len(text), SHA256: hex.EncodeToString(digest[:]),
		},
		Text: text,
	}
}

func makeDiscoverySources(count int) []ContextDiscoverySource {
	sources := make([]ContextDiscoverySource, 0, count)
	for index := 0; index < count; index++ {
		sources = append(sources, syntheticDiscoverySource("source-synthetic-"+strings.Repeat("x", index+1), "source.txt", "synthetic"))
	}
	return sources
}
