package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestSourceImpactPreviewReturnsIndependentPotentialAffectedSet(t *testing.T) {
	store := evidence.NewStore()
	baselineText := []byte("Synthetic agreement rate is USD 75.25 per hour.")
	baseline, baselineAssertion := importSourceImpactAssertion(t, store, baselineText, "Hourly rate", "USD 75.25 per hour")
	intermediate, err := store.ImportWithScope([]byte("Synthetic agreement intermediate revision."), "synthetic-intermediate.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(intermediate): %v", err)
	}
	if _, err := store.DeclareSourcePredecessor(intermediate.ID, baseline.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(intermediate): %v", err)
	}
	comparison, err := store.ImportWithScope([]byte("Synthetic agreement rate changed to USD 90.00 per hour."), "synthetic-comparison.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(comparison): %v", err)
	}
	if _, err := store.DeclareSourcePredecessor(comparison.ID, intermediate.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(comparison): %v", err)
	}
	descendantText := []byte("Synthetic amendment sets a later rate of USD 90.00 per hour.")
	descendant, descendantAssertion := importSourceImpactAssertion(t, store, descendantText, "Hourly rate", "USD 90.00 per hour")
	if _, err := store.DeclareSourcePredecessor(descendant.ID, baseline.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(descendant): %v", err)
	}
	unrelated, unrelatedAssertion := importSourceImpactAssertion(t, store, []byte("Unrelated synthetic agreement covers office cleaning."), "Service", "Office cleaning")
	if unrelated.ID == baseline.ID || unrelatedAssertion.ID == baselineAssertion.ID || unrelatedAssertion.ID == descendantAssertion.ID {
		t.Fatal("synthetic fixture IDs unexpectedly overlap")
	}

	reader := &sourceImpactReaderStub{snapshot: execution.OperationEvidenceDependencySnapshot{
		References: []execution.OperationEvidenceDependency{
			{OperationID: "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AuthorizationStatus: "consumed", ExecutionStatus: "verified", AssertionID: baselineAssertion.ID, AssertionVersion: baselineAssertion.Version, SourceID: baseline.ID, SourceSHA256: baseline.SHA256},
			{OperationID: "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AuthorizationStatus: "consumed", ExecutionStatus: "verified", AssertionID: descendantAssertion.ID, AssertionVersion: descendantAssertion.Version, SourceID: descendant.ID, SourceSHA256: descendant.SHA256},
			{OperationID: "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", AuthorizationStatus: "pending", ExecutionStatus: "draft", AssertionID: unrelatedAssertion.ID, AssertionVersion: unrelatedAssertion.Version, SourceID: unrelated.ID, SourceSHA256: unrelated.SHA256},
		}, Limit: execution.OperationEvidenceDependencyLimit, ReadOnly: true,
	}}
	handler := newSourceImpactTestHandler(t, store, reader)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet,
		"http://127.0.0.1:8787/api/v1/sources/"+baseline.ID+"/compare/"+comparison.ID+"/impact", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET source impact preview = %d %s; want 200", response.Code, response.Body.String())
	}
	var actual sourceImpactPreview
	if err := json.Unmarshal(response.Body.Bytes(), &actual); err != nil {
		t.Fatalf("decode source impact preview: %v", err)
	}
	wantComparisonPath := []string{baseline.ID, intermediate.ID, comparison.ID}
	if actual.ContentStatus != "changed" || actual.ComparisonLineageStatus != "declared" || !reflect.DeepEqual(actual.ComparisonPath, wantComparisonPath) || !actual.Complete || actual.LineageVerified || actual.SemanticImpactAssessed ||
		actual.SourceTextIncluded || actual.ProviderWritesEnabled || !actual.ProposalOnly || reader.calls != 1 {
		t.Fatalf("source impact contract/path/calls = %#v/%v/%d; want exact bounded lineage path %v and one ledger read", actual, actual.ComparisonPath, reader.calls, wantComparisonPath)
	}
	assertBoundedSourceImpactCoverage(t, actual)
	wantAssertions := map[string]bool{baselineAssertion.ID: true, descendantAssertion.ID: true}
	gotAssertions := make(map[string]bool, len(actual.AffectedAssertions))
	for _, assertion := range actual.AffectedAssertions {
		gotAssertions[assertion.AssertionID] = true
		if !assertion.PotentiallyAffected {
			t.Errorf("assertion %q was not labeled as potential impact", assertion.AssertionID)
		}
		if assertion.AssertionID == baselineAssertion.ID && assertion.SourceSHA256 != baseline.SHA256 {
			t.Errorf("baseline assertion source digest = %q, want %q", assertion.SourceSHA256, baseline.SHA256)
		}
	}
	if len(gotAssertions) != len(wantAssertions) || !gotAssertions[baselineAssertion.ID] || !gotAssertions[descendantAssertion.ID] {
		t.Fatalf("potential affected assertion set = %v, want exact independent set %v", gotAssertions, wantAssertions)
	}
	if len(actual.AffectedOperations) != 1 || actual.AffectedOperations[0].OperationID != "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" ||
		len(actual.AffectedOperations[0].Evidence) != 2 || actual.AffectedOperations[0].AuthorizationStatus != "consumed" ||
		actual.AffectedOperations[0].ExecutionStatus != "verified" || !actual.AffectedOperations[0].Evidence[0].CurrentVersionMatch ||
		!actual.AffectedOperations[0].Evidence[0].CurrentSourceMatch || !actual.AffectedOperations[0].Evidence[1].CurrentSourceMatch {
		t.Fatalf("potential affected operations = %#v, want only the operation citing the two affected assertions", actual.AffectedOperations)
	}
	for _, forbidden := range []string{"USD 75.25 per hour", "USD 90.00 per hour", "office cleaning", "Synthetic agreement", "canonical_payload", "account_identity"} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Errorf("source impact response exposed %q: %s", forbidden, response.Body.String())
		}
	}
}

func TestValidSourceComparisonPath(t *testing.T) {
	valid := []string{"source-baseline", "source-intermediate", "source-comparison"}
	tooLong := make([]string, 65)
	for index := range tooLong {
		tooLong[index] = "source-" + string(rune('a'+index))
	}
	tooLong[0] = "source-baseline"
	tooLong[len(tooLong)-1] = "source-comparison"
	tests := []struct {
		name string
		path []string
		want bool
	}{
		{name: "bounded exact path", path: valid, want: true},
		{name: "requires at least one edge", path: []string{"source-baseline"}},
		{name: "requires exact start", path: []string{"source-other", "source-comparison"}},
		{name: "requires exact end", path: []string{"source-baseline", "source-other"}},
		{name: "rejects empty node", path: []string{"source-baseline", "", "source-comparison"}},
		{name: "rejects cycle", path: []string{"source-baseline", "source-intermediate", "source-baseline", "source-comparison"}},
		{name: "rejects overlong path", path: tooLong},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := validSourceComparisonPath(test.path, "source-baseline", "source-comparison"); got != test.want {
				t.Fatalf("validSourceComparisonPath(%v) = %t, want %t", test.path, got, test.want)
			}
		})
	}
}

func TestSourceImpactPreviewUnchangedReturnsEmptySetWithoutLedgerRead(t *testing.T) {
	store := evidence.NewStore()
	text := []byte("Synthetic unchanged agreement.")
	baseline, err := store.ImportWithScope(text, "baseline.txt", "text/plain; charset=utf-8", "", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(baseline): %v", err)
	}
	comparison, err := store.ImportWithScope(text, "comparison.txt", "text/plain; charset=utf-8", "", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(comparison): %v", err)
	}
	reader := &sourceImpactReaderStub{}
	handler := newSourceImpactTestHandler(t, store, reader)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet,
		"http://127.0.0.1:8787/api/v1/sources/"+baseline.ID+"/compare/"+comparison.ID+"/impact", nil))
	var actual sourceImpactPreview
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &actual) != nil || actual.ContentStatus != "unchanged" ||
		actual.ComparisonLineageStatus != "not_required" || !actual.Complete || reader.calls != 0 || len(actual.AffectedAssertions) != 0 || len(actual.AffectedOperations) != 0 {
		t.Fatalf("unchanged source impact = %d calls=%d/%+v %s; want a complete empty set without ledger access", response.Code, reader.calls, actual, response.Body.String())
	}
	assertBoundedSourceImpactCoverage(t, actual)
}

func TestSourceImpactPreviewRejectsLineageChangeDuringAssembly(t *testing.T) {
	t.Parallel()
	store := evidence.NewStore()
	baseline, assertion := importSourceImpactAssertion(t, store, []byte("Synthetic baseline rate is USD 75."), "Rate", "USD 75")
	comparison, err := store.ImportWithScope([]byte("Synthetic amendment changes the rate to USD 80."), "synthetic-amendment.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(comparison) error = %v, want nil", err)
	}
	if _, err := store.DeclareSourcePredecessor(comparison.ID, baseline.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(comparison) error = %v, want nil", err)
	}
	reader := &sourceImpactReaderStub{
		snapshot: execution.OperationEvidenceDependencySnapshot{
			References: []execution.OperationEvidenceDependency{{
				OperationID: "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AssertionID: assertion.ID,
				AssertionVersion: assertion.Version, SourceID: baseline.ID, SourceSHA256: baseline.SHA256,
			}},
			Limit: execution.OperationEvidenceDependencyLimit, ReadOnly: true,
		},
		onRead: func() {
			if _, err := store.RetractSourcePredecessor(comparison.ID); err != nil {
				t.Errorf("RetractSourcePredecessor(comparison during impact read) error = %v, want nil", err)
			}
		},
	}
	response := httptest.NewRecorder()
	newSourceImpactTestHandler(t, store, reader).ServeHTTP(response, httptest.NewRequest(http.MethodGet,
		"http://127.0.0.1:8787/api/v1/sources/"+baseline.ID+"/compare/"+comparison.ID+"/impact", nil))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "changed while this impact preview was assembled") || reader.calls != 1 {
		t.Fatalf("GET source impact after lineage changes during assembly = %d calls=%d %s; want fail-closed 409", response.Code, reader.calls, response.Body.String())
	}
}

func TestSourceImpactPreviewMarksUnlinkedComparisonIncomplete(t *testing.T) {
	store := evidence.NewStore()
	baseline, _ := importSourceImpactAssertion(t, store, []byte("Synthetic baseline has rate USD 75."), "Rate", "USD 75")
	comparison, err := store.ImportWithScope([]byte("Synthetic unrelated revision has rate USD 80."), "unlinked-revision.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(comparison): %v", err)
	}
	reader := &sourceImpactReaderStub{snapshot: execution.OperationEvidenceDependencySnapshot{References: []execution.OperationEvidenceDependency{}, Limit: execution.OperationEvidenceDependencyLimit, ReadOnly: true}}
	response := httptest.NewRecorder()
	newSourceImpactTestHandler(t, store, reader).ServeHTTP(response, httptest.NewRequest(http.MethodGet,
		"http://127.0.0.1:8787/api/v1/sources/"+baseline.ID+"/compare/"+comparison.ID+"/impact", nil))
	var actual sourceImpactPreview
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &actual) != nil || actual.ContentStatus != "changed" ||
		actual.ComparisonLineageStatus != "not_declared" || len(actual.ComparisonPath) != 0 || actual.Complete || len(actual.Blockers) == 0 || reader.calls != 1 {
		t.Fatalf("unlinked comparison impact = %d calls=%d/%+v %s; want explicit incomplete result", response.Code, reader.calls, actual, response.Body.String())
	}
	assertBoundedSourceImpactCoverage(t, actual)
}

func TestSourceImpactPreviewMarksTruncatedEvidenceIncompleteAndFailsClosedOnQuarantine(t *testing.T) {
	store := evidence.NewStore()
	baseline, _ := importSourceImpactAssertion(t, store, []byte("Synthetic baseline has rate USD 75."), "Rate", "USD 75")
	comparison, err := store.ImportWithScope([]byte("Synthetic revised rate USD 80."), "revised.txt", "text/plain; charset=utf-8", "", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(comparison): %v", err)
	}
	if _, err := store.DeclareSourcePredecessor(comparison.ID, baseline.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(comparison): %v", err)
	}
	truncatedReader := &sourceImpactReaderStub{snapshot: execution.OperationEvidenceDependencySnapshot{References: []execution.OperationEvidenceDependency{}, Limit: 1, Truncated: true, ReadOnly: true}}
	response := httptest.NewRecorder()
	newSourceImpactTestHandler(t, store, truncatedReader).ServeHTTP(response, httptest.NewRequest(http.MethodGet,
		"http://127.0.0.1:8787/api/v1/sources/"+baseline.ID+"/compare/"+comparison.ID+"/impact", nil))
	var truncated sourceImpactPreview
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &truncated) != nil || truncated.Complete || len(truncated.Blockers) == 0 {
		t.Fatalf("truncated source impact = %d/%s; want explicit incomplete response", response.Code, response.Body.String())
	}
	assertBoundedSourceImpactCoverage(t, truncated)

	quarantinedReader := &sourceImpactReaderStub{err: execution.ErrLedgerQuarantined}
	response = httptest.NewRecorder()
	newSourceImpactTestHandler(t, store, quarantinedReader).ServeHTTP(response, httptest.NewRequest(http.MethodGet,
		"http://127.0.0.1:8787/api/v1/sources/"+baseline.ID+"/compare/"+comparison.ID+"/impact", nil))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "ledger is quarantined") {
		t.Fatalf("quarantined source impact = %d %s; want fail-closed 409", response.Code, response.Body.String())
	}
}

func TestSourceImpactPreviewRejectsMissingPendingDraftEvidence(t *testing.T) {
	store := evidence.NewStore()
	baseline, _ := importSourceImpactAssertion(t, store, []byte("Synthetic baseline rate is USD 75."), "Rate", "USD 75")
	comparison, err := store.ImportWithScope([]byte("Synthetic amendment changes the rate to USD 80."),
		"synthetic-amendment.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeclareSourcePredecessor(comparison.ID, baseline.ID); err != nil {
		t.Fatal(err)
	}
	reader := &sourceImpactReaderStub{err: execution.ErrExecutionReceiptIntegrity}
	response := httptest.NewRecorder()
	newSourceImpactTestHandler(t, store, reader).ServeHTTP(response, httptest.NewRequest(http.MethodGet,
		"http://127.0.0.1:8787/api/v1/sources/"+baseline.ID+"/compare/"+comparison.ID+"/impact", nil))
	if response.Code != http.StatusConflict || reader.calls != 1 ||
		!strings.Contains(response.Body.String(), "execution history integrity failed") ||
		strings.Contains(response.Body.String(), "affected_operations") {
		t.Fatalf("GET impact with missing draft evidence = %d calls=%d %s; want a reviewable 409 without a complete-empty matrix",
			response.Code, reader.calls, response.Body.String())
	}
}

func assertBoundedSourceImpactCoverage(t *testing.T, preview sourceImpactPreview) {
	t.Helper()
	want := sourceImpactCoverage{
		OperationScope:               sourceImpactOperationScope,
		OtherArtifactClassesIncluded: false,
		RecipientLookbackIncluded:    false,
	}
	if preview.Coverage != want {
		t.Fatalf("source impact coverage = %#v, want explicit bounded coverage %#v", preview.Coverage, want)
	}
}

func importSourceImpactAssertion(t *testing.T, store *evidence.Store, text []byte, predicate, value string) (evidence.Source, evidence.Assertion) {
	t.Helper()
	source, err := store.ImportWithScope(text, "synthetic-source.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(assertion source): %v", err)
	}
	span, err := store.CreateSpan(source.ID, 0, len(text))
	if err != nil {
		t.Fatalf("CreateSpan(assertion source): %v", err)
	}
	assertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, ProjectID: source.ProjectID, AgreementID: source.AgreementID,
		Predicate: predicate, Value: value, ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(assertion source): %v", err)
	}
	return source, assertion
}

func newSourceImpactTestHandler(t *testing.T, store *evidence.Store, reader *sourceImpactReaderStub) http.Handler {
	t.Helper()
	handler := newHandlerWithIdentity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		learning.NewOllama(), nil, reader, nil, nil, "127.0.0.1:8787", "http://127.0.0.1:5173")
	return qualifyAPIHandlerForTest(handler)
}

type sourceImpactReaderStub struct {
	snapshot execution.OperationEvidenceDependencySnapshot
	err      error
	calls    int
	onRead   func()
}

func (*sourceImpactReaderStub) ListOperationActivity(context.Context, int) ([]execution.OperationActivity, error) {
	return nil, nil
}

func (reader *sourceImpactReaderStub) ListSyntheticOperationEvidenceDependencies(context.Context, int) (execution.OperationEvidenceDependencySnapshot, error) {
	reader.calls++
	if reader.onRead != nil {
		reader.onRead()
	}
	return reader.snapshot, reader.err
}

var _ ExecutionActivityReader = (*sourceImpactReaderStub)(nil)
var _ ExecutionOperationEvidenceDependencyReader = (*sourceImpactReaderStub)(nil)

func TestSourceImpactPreviewAPIUsesCurrentRouteOwnerVerification(t *testing.T) {
	store := evidence.NewStore()
	baseline, err := store.Import([]byte("Synthetic source A."), "a.txt", "text/plain; charset=utf-8", "", "agreement")
	if err != nil {
		t.Fatalf("Import(baseline): %v", err)
	}
	comparison, err := store.Import([]byte("Synthetic source B."), "b.txt", "text/plain; charset=utf-8", "", "agreement")
	if err != nil {
		t.Fatalf("Import(comparison): %v", err)
	}
	reader := &sourceImpactReaderStub{}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		learning.NewOllama(), nil, reader, "127.0.0.1:8787", "http://127.0.0.1:5173")
	if err != nil {
		t.Fatalf("construct unqualified API handler: %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet,
		"http://127.0.0.1:8787/api/v1/sources/"+baseline.ID+"/compare/"+comparison.ID+"/impact", nil))
	if response.Code != http.StatusConflict || reader.calls != 0 || !strings.Contains(response.Body.String(), "same-user process isolation and OS-backed user verification") {
		t.Fatalf("unauthorized source impact = %d calls=%d %s; want owner-verification block before any ledger read", response.Code, reader.calls, response.Body.String())
	}
}
