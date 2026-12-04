package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type acceptedPlanSourceReaderStub struct {
	ExecutionActivityReader
	snapshots []execution.SyntheticSessionEvidenceSnapshot
	err       error
}

func (s acceptedPlanSourceReaderStub) LoadSyntheticSessionEvidence(context.Context) ([]execution.SyntheticSessionEvidenceSnapshot, error) {
	return s.snapshots, s.err
}

func TestAcceptedPlanSourceOptionsExposeExactSyntheticPassageWithoutSourceBytes(t *testing.T) {
	snapshot, reference := acceptedPlanSourceSnapshotFixture()
	handler := &Handler{activity: acceptedPlanSourceReaderStub{snapshots: []execution.SyntheticSessionEvidenceSnapshot{snapshot}}}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/accepted-plan/source-options", nil)
	response := httptest.NewRecorder()
	handler.listAcceptedPlanSourceOptions(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("source options = %d %s, want 200", response.Code, response.Body.String())
	}
	var body acceptedPlanSourceOptionsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode source options: %v", err)
	}
	if body.DataBoundary != "synthetic-only-unqualified" || len(body.Sources) != 1 {
		t.Fatalf("source options = %+v, want one explicitly unqualified synthetic source", body)
	}
	option := body.Sources[0]
	if option.SourceID != reference.SourceID || option.Version != 1 || option.SHA256 != reference.SHA256 || option.ByteLength != len(snapshot.Source.Content) || len(option.Passages) != 1 {
		t.Fatalf("source option = %+v, want source metadata and one passage", option)
	}
	passage := option.Passages[0]
	if passage.AssertionID != reference.AssertionID || passage.AssertionVersion != reference.AssertionVersion || passage.SpanID != reference.SpanID || passage.Quote != "keep $12 in reserve" {
		t.Fatalf("source passage = %+v, want exact persisted assertion version and span", passage)
	}
	if strings.Contains(response.Body.String(), string(snapshot.Source.Content)) {
		t.Fatal("source options returned complete source bytes; only exact accepted passages may be exposed")
	}
}

func TestAcceptedPlanSourceReferencesRequireExactCurrentSyntheticCitation(t *testing.T) {
	snapshot, reference := acceptedPlanSourceSnapshotFixture()
	handler := &Handler{activity: acceptedPlanSourceReaderStub{snapshots: []execution.SyntheticSessionEvidenceSnapshot{snapshot}}}
	if err := handler.validateAcceptedPlanSourceReferences(context.Background(), "synthetic-owner", []agentcontext.AcceptedPlanSourceReference{reference}); err != nil {
		t.Fatalf("validate exact persisted citation: %v", err)
	}

	for _, test := range []struct {
		name string
		edit func(*agentcontext.AcceptedPlanSourceReference)
	}{
		{name: "source digest", edit: func(ref *agentcontext.AcceptedPlanSourceReference) { ref.SHA256 = strings.Repeat("0", 64) }},
		{name: "source version", edit: func(ref *agentcontext.AcceptedPlanSourceReference) { ref.Version++ }},
		{name: "span", edit: func(ref *agentcontext.AcceptedPlanSourceReference) { ref.SpanID = "span-other" }},
		{name: "assertion version", edit: func(ref *agentcontext.AcceptedPlanSourceReference) { ref.AssertionVersion++ }},
	} {
		t.Run(test.name, func(t *testing.T) {
			invalid := reference
			test.edit(&invalid)
			if err := handler.validateAcceptedPlanSourceReferences(context.Background(), "synthetic-owner", []agentcontext.AcceptedPlanSourceReference{invalid}); !errors.Is(err, errAcceptedPlanSourceReferenceInvalid) {
				t.Fatalf("validate modified citation error = %v, want invalid reference", err)
			}
		})
	}

	tampered := snapshot
	tampered.Source.Content = append([]byte(nil), snapshot.Source.Content...)
	tampered.Source.Content[0] ^= 1
	tamperedHandler := &Handler{activity: acceptedPlanSourceReaderStub{snapshots: []execution.SyntheticSessionEvidenceSnapshot{tampered}}}
	if err := tamperedHandler.validateAcceptedPlanSourceReferences(context.Background(), "synthetic-owner", []agentcontext.AcceptedPlanSourceReference{reference}); !errors.Is(err, errAcceptedPlanSourceReferenceInvalid) {
		t.Fatalf("validate tampered persisted bytes error = %v, want invalid reference", err)
	}
}

func TestAcceptedPlanSourceOptionsFailClosedOnUnavailableOrTamperedEvidence(t *testing.T) {
	snapshot, _ := acceptedPlanSourceSnapshotFixture()
	tests := []struct {
		name    string
		reader  ExecutionActivityReader
		wantErr int
	}{
		{name: "reader unavailable", reader: nil, wantErr: http.StatusServiceUnavailable},
		{name: "bytes do not match digest", reader: acceptedPlanSourceReaderStub{snapshots: []execution.SyntheticSessionEvidenceSnapshot{{Source: execution.SyntheticSessionSource{SourceID: snapshot.Source.SourceID, Filename: snapshot.Source.Filename, Content: []byte("tampered"), ByteLength: len("tampered"), SHA256: snapshot.Source.SHA256}}}}, wantErr: http.StatusServiceUnavailable},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler := &Handler{activity: test.reader}
			response := httptest.NewRecorder()
			handler.listAcceptedPlanSourceOptions(response, httptest.NewRequest(http.MethodGet, "/api/v1/accepted-plan/source-options", nil))
			if response.Code != test.wantErr {
				t.Fatalf("source options status = %d %s, want %d", response.Code, response.Body.String(), test.wantErr)
			}
		})
	}
}

func TestAcceptedPlanSourceOptionsRouteRequiresPackagedOwnerSession(t *testing.T) {
	for _, route := range (&Handler{}).apiRoutes() {
		if route.pattern == "GET /api/v1/accepted-plan/source-options" {
			if route.policy != apiRoutePackagedOwnerSessionRead {
				t.Fatalf("source options route policy = %d, want packaged owner-session read", route.policy)
			}
			return
		}
	}
	t.Fatal("accepted-plan source-options route is missing")
}

func acceptedPlanSourceSnapshotFixture() (execution.SyntheticSessionEvidenceSnapshot, agentcontext.AcceptedPlanSourceReference) {
	content := []byte("Synthetic planning note: keep $12 in reserve for the repair kit.")
	digest := sha256.Sum256(content)
	sourceID := "synth-source-plan-001"
	sha := hex.EncodeToString(digest[:])
	span := "keep $12 in reserve"
	start := strings.Index(string(content), span)
	assertion := execution.SyntheticSessionAssertion{
		AssertionID: "synth-assertion-plan-001", Version: 2, EvidenceSpanID: "synth-span-plan-001",
		OwnerValidation: "accepted_by_owner", Predicate: "savings.intent", Value: "keep $12",
		SpanStartByte: start, SpanEndByte: start + len(span), SpanQuote: span,
		SourceID: sourceID, SourceSHA256: sha,
	}
	snapshot := execution.SyntheticSessionEvidenceSnapshot{
		Source:          execution.SyntheticSessionSource{SourceID: sourceID, Filename: "synthetic-plan.txt", Content: content, ByteLength: len(content), SHA256: sha},
		ExtractionState: "extracted",
		Assertions:      []execution.SyntheticSessionAssertion{assertion},
	}
	reference := agentcontext.AcceptedPlanSourceReference{
		SourceID: sourceID, Version: 1, SHA256: sha, SpanID: assertion.EvidenceSpanID,
		AssertionID: assertion.AssertionID, AssertionVersion: uint64(assertion.Version),
	}
	return snapshot, reference
}
