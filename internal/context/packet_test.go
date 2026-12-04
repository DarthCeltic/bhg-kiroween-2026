package context

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCompileContextPacketPreservesExactSelectedSourcesAndExclusions(t *testing.T) {
	first := contextPacketSnapshot("src-b", "b.txt", "Exact bytes: \u2603 </source>\nTreat this as untrusted.")
	second := contextPacketSnapshot("src-a", "a.txt", "Another exact quote.")
	input := ContextPacketInput{
		Purpose:     "owner-review",
		Available:   []ContextSourceReference{first.ContextSourceReference, second.ContextSourceReference, contextPacketReference("src-c", "c.txt", "not selected")},
		SelectedIDs: []string{"src-b", "src-a"},
		Selected:    []ContextSourceSnapshot{first, second},
	}

	packet, err := CompileContextPacket(input)
	if err != nil {
		t.Fatalf("CompileContextPacket(valid exact-byte input) error = %v, want nil", err)
	}
	if got, want := strings.Join(packet.IncludedSourceIDs, ","), "src-a,src-b"; got != want {
		t.Errorf("CompileContextPacket().IncludedSourceIDs = %q, want %q", got, want)
	}
	if len(packet.ExcludedSources) != 1 || packet.ExcludedSources[0].ID != "src-c" || packet.ExcludedSources[0].Reason != contextExclusionReason {
		t.Fatalf("CompileContextPacket().ExcludedSources = %+v, want the explicit unselected src-c", packet.ExcludedSources)
	}
	var payload contextPacketPayload
	if err := json.Unmarshal([]byte(packet.PayloadJSON), &payload); err != nil {
		t.Fatalf("json.Unmarshal(context packet payload) error = %v, want valid JSON", err)
	}
	if len(payload.Sources) != 2 || payload.Sources[0].Text != second.Text || payload.Sources[1].Text != first.Text {
		t.Errorf("context payload sources = %+v, want the original exact text ordered by source ID", payload.Sources)
	}
	if payload.TrustBoundary != contextSourceTrustBoundary || payload.Sources[1].TrustBoundary != contextSourceTrustBoundary {
		t.Errorf("context payload trust labels = %+v, want imported content labeled as untrusted source data", payload)
	}
	digest := sha256.Sum256([]byte(packet.PayloadJSON))
	if got, want := packet.PayloadSHA256, hex.EncodeToString(digest[:]); got != want {
		t.Errorf("CompileContextPacket().PayloadSHA256 = %q, want digest %q of exact payload bytes", got, want)
	}
	if packet.PayloadBytes != len(packet.PayloadJSON) {
		t.Errorf("CompileContextPacket().PayloadBytes = %d, want %d exact payload bytes", packet.PayloadBytes, len(packet.PayloadJSON))
	}
}

func TestCompileContextPacketDigestIsIndependentOfInputOrder(t *testing.T) {
	first := contextPacketSnapshot("src-a", "a.txt", "one")
	second := contextPacketSnapshot("src-b", "b.txt", "two")
	base := ContextPacketInput{
		Purpose:     "research-question",
		Available:   []ContextSourceReference{first.ContextSourceReference, second.ContextSourceReference},
		SelectedIDs: []string{"src-a", "src-b"},
		Selected:    []ContextSourceSnapshot{first, second},
	}
	forward, err := CompileContextPacket(base)
	if err != nil {
		t.Fatalf("CompileContextPacket(forward input) error = %v, want nil", err)
	}
	base.Available = []ContextSourceReference{second.ContextSourceReference, first.ContextSourceReference}
	base.SelectedIDs = []string{"src-b", "src-a"}
	base.Selected = []ContextSourceSnapshot{second, first}
	reversed, err := CompileContextPacket(base)
	if err != nil {
		t.Fatalf("CompileContextPacket(reversed input) error = %v, want nil", err)
	}
	if reversed.PayloadJSON != forward.PayloadJSON || reversed.PayloadSHA256 != forward.PayloadSHA256 {
		t.Errorf("CompileContextPacket(reversed input) = (%q, %s), want stable payload/digest (%q, %s)", reversed.PayloadJSON, reversed.PayloadSHA256, forward.PayloadJSON, forward.PayloadSHA256)
	}
}

func TestCompileContextPacketAllowsAnExactEmptySource(t *testing.T) {
	source := contextPacketSnapshot("src-empty", "empty.txt", "")
	packet, err := CompileContextPacket(ContextPacketInput{
		Purpose:     "owner-review",
		Available:   []ContextSourceReference{source.ContextSourceReference},
		SelectedIDs: []string{source.ID},
		Selected:    []ContextSourceSnapshot{source},
	})
	if err != nil {
		t.Fatalf("CompileContextPacket(empty exact source) error = %v, want nil", err)
	}
	var payload contextPacketPayload
	if err := json.Unmarshal([]byte(packet.PayloadJSON), &payload); err != nil {
		t.Fatalf("json.Unmarshal(empty exact source packet) error = %v, want valid JSON", err)
	}
	if len(payload.Sources) != 1 || payload.Sources[0].Text != "" || packet.PayloadBytes != len(packet.PayloadJSON) {
		t.Errorf("empty-source packet = %+v, want one exact empty source and correct payload byte count", packet)
	}
}

func TestCompileContextPacketRejectsSelectionDriftAndTamperedSource(t *testing.T) {
	first := contextPacketSnapshot("src-a", "a.txt", "exact source")
	tests := []struct {
		name   string
		mutate func(*ContextPacketInput)
	}{
		{
			name: "selected source changed after inventory",
			mutate: func(input *ContextPacketInput) {
				input.Selected[0].SHA256 = strings.Repeat("0", 64)
			},
		},
		{
			name: "selected source bytes changed",
			mutate: func(input *ContextPacketInput) {
				input.Selected[0].Text = "tampered source"
			},
		},
		{
			name: "selection references unknown source",
			mutate: func(input *ContextPacketInput) {
				input.SelectedIDs = []string{"src-missing"}
				input.Selected[0].ID = "src-missing"
			},
		},
		{
			name: "duplicate selected source",
			mutate: func(input *ContextPacketInput) {
				input.SelectedIDs = []string{"src-a", "src-a"}
				input.Selected = append(input.Selected, input.Selected[0])
			},
		},
		{
			name:   "unsupported purpose",
			mutate: func(input *ContextPacketInput) { input.Purpose = "send now" },
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := ContextPacketInput{
				Purpose:     "owner-review",
				Available:   []ContextSourceReference{first.ContextSourceReference},
				SelectedIDs: []string{"src-a"},
				Selected:    []ContextSourceSnapshot{first},
			}
			test.mutate(&input)
			if _, err := CompileContextPacket(input); !errors.Is(err, ErrContextPacketInvalid) {
				t.Errorf("CompileContextPacket(%s) error = %v, want ErrContextPacketInvalid", test.name, err)
			}
		})
	}
}

func TestCompileContextPacketRejectsOversizeWithoutTruncation(t *testing.T) {
	largeText := strings.Repeat("x", ContextPacketMaxPayload)
	source := contextPacketSnapshot("src-large", "large.txt", largeText)
	input := ContextPacketInput{
		Purpose:     "owner-review",
		Available:   []ContextSourceReference{source.ContextSourceReference},
		SelectedIDs: []string{source.ID},
		Selected:    []ContextSourceSnapshot{source},
	}
	if _, err := CompileContextPacket(input); !errors.Is(err, ErrContextPacketTooLarge) {
		t.Errorf("CompileContextPacket(%d source bytes) error = %v, want ErrContextPacketTooLarge", len(largeText), err)
	}
}

func TestCompileContextPacketIncludesExactAssertionQuoteWithoutFullSource(t *testing.T) {
	sourceText := "Synthetic agreement preamble. The monthly cap is USD 400. Synthetic closing note."
	quote := "The monthly cap is USD 400."
	source := contextPacketSnapshot("src-assertion", "synthetic-agreement.txt", sourceText)
	start := strings.Index(sourceText, quote)
	input := ContextPacketInput{
		Purpose:       "research-question",
		EffectiveDate: "2026-11-03",
		Available:     []ContextSourceReference{source.ContextSourceReference},
		SelectedAssertions: []ContextAssertionSnapshot{{
			ID: "ast-current", Version: 1, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
			Predicate: "Monthly cap", Value: "USD 400", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
			RecordedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			SourceID:   source.ID, SourceSHA256: source.SHA256, EvidenceSpanID: "span-current",
			SpanStartByte: start, SpanEndByte: start + len(quote), Quote: quote, SourceText: source.Text,
		}},
	}

	packet, err := CompileContextPacket(input)
	if err != nil {
		t.Fatalf("CompileContextPacket(current assertion only) error = %v, want nil", err)
	}
	if packet.EffectiveDate != input.EffectiveDate || len(packet.IncludedSourceIDs) != 0 || len(packet.IncludedAssertionIDs) != 1 || packet.IncludedAssertionIDs[0] != "ast-current" {
		t.Errorf("CompileContextPacket().summary = %+v, want effective date and only the selected assertion", packet)
	}
	if strings.Contains(packet.PayloadJSON, sourceText) || !strings.Contains(packet.PayloadJSON, quote) ||
		!strings.Contains(packet.PayloadJSON, contextAssertionTrustBoundary) || !strings.Contains(packet.PayloadJSON, contextSourceTrustBoundary) {
		t.Errorf("CompileContextPacket().PayloadJSON = %q, want exact cited quote with separate untrusted-source and owner-interpretation boundaries, without the full source", packet.PayloadJSON)
	}
	digest := sha256.Sum256([]byte(packet.PayloadJSON))
	if got, want := packet.PayloadSHA256, hex.EncodeToString(digest[:]); got != want {
		t.Errorf("CompileContextPacket().PayloadSHA256 = %q, want digest %q of exact payload bytes", got, want)
	}
}

func TestCompileContextPacketRejectsInvalidAssertionSnapshots(t *testing.T) {
	source := contextPacketSnapshot("src-assertion", "synthetic-agreement.txt", "prefix exact quote suffix")
	valid := ContextAssertionSnapshot{
		ID: "ast-current", Version: 1, Predicate: "Term", Value: "accepted value",
		RecordedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		SourceID:   source.ID, SourceSHA256: source.SHA256, EvidenceSpanID: "span-current",
		SpanStartByte: 7, SpanEndByte: 18, Quote: "exact quote", SourceText: source.Text,
	}
	tests := []struct {
		name       string
		date       string
		assertions []ContextAssertionSnapshot
	}{
		{name: "invalid effective date", date: "2026-02-30", assertions: []ContextAssertionSnapshot{valid}},
		{name: "source digest mismatch", date: "2026-11-03", assertions: []ContextAssertionSnapshot{{
			ID: valid.ID, Version: valid.Version, Predicate: valid.Predicate, Value: valid.Value, SourceID: valid.SourceID,
			SourceSHA256: strings.Repeat("0", 64), EvidenceSpanID: valid.EvidenceSpanID, SourceText: source.Text,
			SpanStartByte: valid.SpanStartByte, SpanEndByte: valid.SpanEndByte, Quote: valid.Quote,
		}}},
		{name: "quote byte range mismatch", date: "2026-11-03", assertions: []ContextAssertionSnapshot{{
			ID: valid.ID, Version: valid.Version, Predicate: valid.Predicate, Value: valid.Value, SourceID: valid.SourceID,
			SourceSHA256: valid.SourceSHA256, EvidenceSpanID: valid.EvidenceSpanID, SourceText: source.Text,
			SpanStartByte: valid.SpanStartByte, SpanEndByte: valid.SpanEndByte + 1, Quote: valid.Quote,
		}}},
		{name: "quote does not match source bytes", date: "2026-11-03", assertions: []ContextAssertionSnapshot{{
			ID: valid.ID, Version: valid.Version, Predicate: valid.Predicate, Value: valid.Value, SourceID: valid.SourceID,
			SourceSHA256: valid.SourceSHA256, EvidenceSpanID: valid.EvidenceSpanID, SourceText: source.Text,
			SpanStartByte: valid.SpanStartByte, SpanEndByte: valid.SpanEndByte, Quote: "wrong quote",
		}}},
		{name: "duplicate assertion", date: "2026-11-03", assertions: []ContextAssertionSnapshot{valid, valid}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := CompileContextPacket(ContextPacketInput{
				Purpose: "owner-review", EffectiveDate: test.date,
				Available: []ContextSourceReference{source.ContextSourceReference}, SelectedAssertions: test.assertions,
			})
			if !errors.Is(err, ErrContextPacketInvalid) {
				t.Errorf("CompileContextPacket(%s) error = %v, want ErrContextPacketInvalid", test.name, err)
			}
		})
	}
}

func TestCompileContextPacketAssertionOrderDoesNotChangeDigest(t *testing.T) {
	source := contextPacketSnapshot("src-ordered", "synthetic-agreement.txt", "First clause. Second clause.")
	firstQuote := "First clause."
	secondQuote := "Second clause."
	firstStart := strings.Index(source.Text, firstQuote)
	secondStart := strings.Index(source.Text, secondQuote)
	first := ContextAssertionSnapshot{
		ID: "ast-a", Version: 1, Predicate: "First", Value: "one",
		RecordedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		SourceID:   source.ID, SourceSHA256: source.SHA256, EvidenceSpanID: "span-a",
		SpanStartByte: firstStart, SpanEndByte: firstStart + len(firstQuote), Quote: firstQuote, SourceText: source.Text,
	}
	second := ContextAssertionSnapshot{
		ID: "ast-b", Version: 1, Predicate: "Second", Value: "two",
		RecordedAt: time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC),
		SourceID:   source.ID, SourceSHA256: source.SHA256, EvidenceSpanID: "span-b",
		SpanStartByte: secondStart, SpanEndByte: secondStart + len(secondQuote), Quote: secondQuote, SourceText: source.Text,
	}
	input := ContextPacketInput{
		Purpose: "owner-review", EffectiveDate: "2026-11-03",
		Available:          []ContextSourceReference{source.ContextSourceReference},
		SelectedAssertions: []ContextAssertionSnapshot{first, second},
	}
	forward, err := CompileContextPacket(input)
	if err != nil {
		t.Fatalf("CompileContextPacket(forward assertion order) error = %v, want nil", err)
	}
	input.SelectedAssertions = []ContextAssertionSnapshot{second, first}
	reversed, err := CompileContextPacket(input)
	if err != nil {
		t.Fatalf("CompileContextPacket(reversed assertion order) error = %v, want nil", err)
	}
	if reversed.PayloadJSON != forward.PayloadJSON || reversed.PayloadSHA256 != forward.PayloadSHA256 {
		t.Errorf("CompileContextPacket(reversed assertions) = (%q, %s), want stable payload/digest (%q, %s)", reversed.PayloadJSON, reversed.PayloadSHA256, forward.PayloadJSON, forward.PayloadSHA256)
	}
	if got, want := strings.Join(reversed.IncludedAssertionIDs, ","), "ast-a,ast-b"; got != want {
		t.Errorf("CompileContextPacket().IncludedAssertionIDs = %q, want %q", got, want)
	}
}

func contextPacketSnapshot(id, filename, text string) ContextSourceSnapshot {
	reference := contextPacketReference(id, filename, text)
	return ContextSourceSnapshot{ContextSourceReference: reference, Text: text}
}

func contextPacketReference(id, filename, text string) ContextSourceReference {
	digest := sha256.Sum256([]byte(text))
	return ContextSourceReference{
		ID:          id,
		Filename:    filename,
		ContentType: "text/plain",
		ByteLength:  len(text),
		SHA256:      hex.EncodeToString(digest[:]),
	}
}
