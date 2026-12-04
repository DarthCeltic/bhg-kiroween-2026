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

func TestOwnerDeclaredSourceLineageAPIRequiresLocalExplicitWritesAndRetainsCorrections(t *testing.T) {
	store := evidence.NewStore()
	predecessor, err := store.Import([]byte("Synthetic previous snapshot."), "previous.txt", "text/plain", "", "agreement-lineage")
	if err != nil {
		t.Fatal(err)
	}
	current, err := store.Import([]byte("Synthetic current snapshot."), "current.txt", "text/plain", "", "agreement-lineage")
	if err != nil {
		t.Fatal(err)
	}
	handler := newAuthorizedTestHandler(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
	path := "/api/v1/sources/" + current.ID + "/lineage"
	localOrigin := "http://127.0.0.1:5173"
	declare := func(body string, origin string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8787"+path, strings.NewReader(body))
		request.Header.Set("Origin", origin)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	response := declare(`{"predecessor_source_id":"`+predecessor.ID+`"}`, localOrigin)
	if response.Code != http.StatusOK {
		t.Fatalf("declare lineage status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var lineage evidence.SourceLineage
	if err := json.Unmarshal(response.Body.Bytes(), &lineage); err != nil {
		t.Fatalf("decode source lineage: %v", err)
	}
	if lineage.SourceID != current.ID || lineage.PredecessorSourceID != predecessor.ID || lineage.Version != 1 {
		t.Fatalf("source lineage = %#v, want owner-declared predecessor", lineage)
	}
	historyAfterDeclaration := len(store.Overview().History)

	if got := declare(`{"predecessor_source_id":"`+predecessor.ID+`","unexpected":true}`, localOrigin); got.Code != http.StatusBadRequest {
		t.Errorf("lineage write with unknown field status = %d, want 400", got.Code)
	}
	if got := declare(`{"predecessor_source_id":"`+predecessor.ID+`","predecessor_source_id":"`+predecessor.ID+`"}`, localOrigin); got.Code != http.StatusBadRequest {
		t.Errorf("lineage write with duplicate field status = %d, want 400", got.Code)
	}
	if got := declare(`{"predecessor_source_id":"`+predecessor.ID+`"}`, "https://outside.example"); got.Code != http.StatusForbidden {
		t.Errorf("cross-origin lineage write status = %d, want 403", got.Code)
	}
	if got := declare(`{"predecessor_source_id":"`+predecessor.ID+`"}`, localOrigin); got.Code != http.StatusOK {
		t.Errorf("idempotent lineage write status = %d, want 200", got.Code)
	}
	if got := len(store.Overview().History); got != historyAfterDeclaration {
		t.Errorf("idempotent lineage write changed history to %d, want %d", got, historyAfterDeclaration)
	}

	cycle := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8787/api/v1/sources/"+predecessor.ID+"/lineage", strings.NewReader(`{"predecessor_source_id":"`+current.ID+`"}`))
	cycle.Header.Set("Origin", localOrigin)
	cycle.Header.Set("Content-Type", "application/json")
	cycleResponse := httptest.NewRecorder()
	handler.ServeHTTP(cycleResponse, cycle)
	if cycleResponse.Code != http.StatusConflict {
		t.Errorf("cyclic lineage write status = %d, want 409; body=%s", cycleResponse.Code, cycleResponse.Body.String())
	}
	if got := len(store.Overview().History); got != historyAfterDeclaration {
		t.Errorf("rejected cycle changed history to %d, want %d", got, historyAfterDeclaration)
	}

	deleteRequest := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:8787"+path, nil)
	deleteRequest.Header.Set("Origin", localOrigin)
	deleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusOK || !strings.Contains(deleteResponse.Body.String(), `"removed":true`) {
		t.Fatalf("retract source lineage response = %d %s, want removed true", deleteResponse.Code, deleteResponse.Body.String())
	}
	overview := store.Overview()
	if len(overview.SourceLineage) != 0 || len(overview.SourceLineageEvents) != 2 || overview.SourceLineageEvents[1].Action != "retracted" || overview.History[len(overview.History)-1].Kind != "source.lineage.retracted" {
		t.Fatalf("source lineage after retraction = %#v", overview)
	}
}

func TestSourceLineageImpactPreviewAPIIsReadOnlyAndOmitsSourceText(t *testing.T) {
	store := evidence.NewStore()
	root, err := store.Import([]byte("UNIQUE_SYNTHETIC_ROOT_TEXT"), "root.txt", "text/plain", "", "impact-api-scope")
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.Import([]byte("UNIQUE_SYNTHETIC_CHILD_TEXT"), "child.txt", "text/plain", "", "impact-api-scope")
	if err != nil {
		t.Fatal(err)
	}
	unrelated, err := store.Import([]byte("UNIQUE_SYNTHETIC_UNRELATED_TEXT"), "unrelated.txt", "text/plain", "", "impact-api-scope")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeclareSourcePredecessor(child.ID, root.ID); err != nil {
		t.Fatal(err)
	}
	for _, source := range []evidence.Source{root, child, unrelated} {
		span, err := store.CreateSpan(source.ID, 0, source.ByteLength)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.AcceptAssertion(evidence.AssertionInput{SpanID: span.ID, Predicate: source.Filename, Value: "synthetic value"}); err != nil {
			t.Fatal(err)
		}
	}
	historyBefore := len(store.Overview().History)
	handler := newAuthorizedTestHandler(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/sources/"+root.ID+"/impact-preview", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("source lineage impact preview status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var preview evidence.SourceLineagePreview
	if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode source lineage impact preview: %v", err)
	}
	if preview.RootSourceID != root.ID || preview.LineageVerified || len(preview.Descendants) != 1 || preview.DescendantsTruncated || len(preview.Assertions) != 2 || preview.AssertionReferenceCount != 2 || preview.AssertionsTruncated {
		t.Fatalf("source lineage impact preview = %#v; want one declared descendant and two direct assertions", preview)
	}
	for _, secretLikeTestMarker := range []string{"UNIQUE_SYNTHETIC_ROOT_TEXT", "UNIQUE_SYNTHETIC_CHILD_TEXT", "UNIQUE_SYNTHETIC_UNRELATED_TEXT"} {
		if strings.Contains(response.Body.String(), secretLikeTestMarker) {
			t.Errorf("impact preview exposed imported source text %q", secretLikeTestMarker)
		}
	}
	if got := len(store.Overview().History); got != historyBefore {
		t.Errorf("read-only impact preview changed history to %d, want %d", got, historyBefore)
	}
	unknown := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/sources/src_missing/impact-preview", nil)
	unknownResponse := httptest.NewRecorder()
	handler.ServeHTTP(unknownResponse, unknown)
	if unknownResponse.Code != http.StatusNotFound {
		t.Errorf("unknown impact-preview source status = %d, want 404", unknownResponse.Code)
	}
}
