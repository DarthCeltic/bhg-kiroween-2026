package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestSourceComparisonAPIIsLocalReadOnlyAndDoesNotReturnFullComparisonText(t *testing.T) {
	store := evidence.NewStore()
	baselineText := "Synthetic rate: USD 150 per hour."
	comparisonText := "Candidate contains an unrelated private sentence."
	baseline, err := store.Import([]byte(baselineText), "baseline.txt", "text/plain", "Synthetic", "agreement-demo")
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := store.Import([]byte(comparisonText), "comparison.txt", "text/plain", "Synthetic", "agreement-demo")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(baselineText, "USD 150 per hour")
	span, err := store.CreateSpan(baseline.ID, start, start+len("USD 150 per hour"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, AgreementID: "agreement-demo", Predicate: "hourly_rate", Value: "USD 150 per hour",
	}); err != nil {
		t.Fatal(err)
	}
	historyBefore := len(store.Overview().History)
	handler := newAuthorizedTestHandler(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
	path := "/api/v1/sources/" + baseline.ID + "/compare/" + comparison.ID
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+path, nil)
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("source comparison status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var result evidence.SourceComparison
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode source comparison response: %v", err)
	}
	if result.ContentStatus != "changed" || result.Baseline.ID != baseline.ID || result.Comparison.ID != comparison.ID || result.TotalBaselineAssertions != 1 || len(result.BaselineAssertions) != 1 || result.BaselineAssertions[0].QuoteStatus != "missing" {
		t.Fatalf("source comparison response = %#v, want changed pair and missing direct quote", result)
	}
	if strings.Contains(response.Body.String(), comparisonText) {
		t.Fatal("source comparison response returned full comparison source content")
	}
	if got := len(store.Overview().History); got != historyBefore {
		t.Errorf("GET source comparison changed history to %d events, want %d", got, historyBefore)
	}

	badOrigin := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+path, nil)
	badOrigin.Header.Set("Origin", "https://outside.example")
	badResponse := httptest.NewRecorder()
	handler.ServeHTTP(badResponse, badOrigin)
	if badResponse.Code != http.StatusOK || badResponse.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("cross-origin source comparison response = status %d, allow-origin %q; want readable only through the same-origin browser policy", badResponse.Code, badResponse.Header().Get("Access-Control-Allow-Origin"))
	}
	badHost := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+path, nil)
	badHost.Host = "localhost:8787"
	badHostResponse := httptest.NewRecorder()
	handler.ServeHTTP(badHostResponse, badHost)
	if badHostResponse.Code != http.StatusForbidden {
		t.Errorf("source comparison with an unapproved Host status = %d, want 403", badHostResponse.Code)
	}

	missing := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/sources/"+baseline.ID+"/compare/src_missing", nil)
	missing.Header.Set("Origin", "http://127.0.0.1:5173")
	missingResponse := httptest.NewRecorder()
	handler.ServeHTTP(missingResponse, missing)
	if missingResponse.Code != http.StatusNotFound {
		t.Errorf("comparison with missing source status = %d, want 404; body=%s", missingResponse.Code, missingResponse.Body.String())
	}
}
