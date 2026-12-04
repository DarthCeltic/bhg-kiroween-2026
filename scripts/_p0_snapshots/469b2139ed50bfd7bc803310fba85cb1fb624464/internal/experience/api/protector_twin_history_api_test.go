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

func TestProtectorTwinHistoryReturnsExactRedactedSessionTimeline(t *testing.T) {
	store := evidence.NewStore()
	marker := "SYNTHETIC PRIVATE SOURCE MARKER: The monthly cap is USD 400."
	quote := "The monthly cap is USD 400."
	source, assertion := createContextPacketTestAssertion(t, store, marker, quote, "Monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
	if _, err := store.RetractAssertion(assertion.ID, assertion.Version); err != nil {
		t.Fatalf("evidence.Store.RetractAssertion(%q, %d) error = %v, want one session history event", assertion.ID, assertion.Version, err)
	}
	before := store.Overview()
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler, closeHandler := protectorTwinHistoryTestHandler(store, authorizer)
	defer closeHandler()

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/twin/assertions/"+assertion.ID+"/history", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("GET exact Twin history = %d %s, want 200", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("GET exact Twin history Cache-Control = %q, want no-store", got)
	}
	var result protectorTwinHistoryResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode exact Twin history: %v", err)
	}
	if result.SchemaVersion != "bhg.protector-twin-history.v1" || result.DataBoundary != "process_session_only" ||
		result.Retention != "process_session_only" || result.Recovery != "not_recovered_after_restart" ||
		result.Vault != "not_qualified" || result.Erasure != "not_securely_erased" ||
		result.HistoryIntegrity != "verified_in_current_process_snapshot" || !result.NoExternalSend {
		t.Errorf("GET exact Twin history boundary = %+v, want in-session verified hash chain, no external send, and explicit F13 limits", result)
	}
	if result.Assertion.ID != assertion.ID || result.Assertion.Version != assertion.Version ||
		result.Source.ID != source.ID || result.Source.VersionSHA != source.SHA256 || result.EvidenceSpan.SourceID != source.ID ||
		result.EvidenceSpan.ID != assertion.EvidenceSpanID || result.EvidenceSpan.EndByte-result.EvidenceSpan.StartByte != len([]byte(quote)) {
		t.Errorf("GET exact Twin history source binding = assertion %+v source %+v span %+v, want exact source/version/span binding", result.Assertion, result.Source, result.EvidenceSpan)
	}
	wantKinds := []string{"source.imported", "evidence.span.recorded", "assertion.accepted_by_owner", "assertion.retracted"}
	if len(result.HistoryEvents) != len(wantKinds) {
		t.Fatalf("GET exact Twin history events = %+v, want %v", result.HistoryEvents, wantKinds)
	}
	for index, event := range result.HistoryEvents {
		if event.Kind != wantKinds[index] || event.Sequence != before.History[index].Sequence || event.Hash != before.History[index].Hash {
			t.Errorf("GET exact Twin history event %d = %+v, want exact ordered event %q", index, event, wantKinds[index])
		}
	}
	if strings.Contains(response.Body.String(), marker) || strings.Contains(response.Body.String(), quote) ||
		strings.Contains(response.Body.String(), "USD 400") {
		t.Errorf("GET exact Twin history disclosed source or assertion content: %s", response.Body.String())
	}
	if authorizer.calls != 1 {
		t.Errorf("GET exact Twin history owner authorization calls = %d, want 1", authorizer.calls)
	}
	if got := len(store.Overview().History); got != len(before.History) {
		t.Errorf("GET exact Twin history changed session history length from %d to %d, want read-only", len(before.History), got)
	}
}

func TestProtectorTwinHistoryRequiresOwnerAndExactID(t *testing.T) {
	store := evidence.NewStore()
	_, assertion := createContextPacketTestAssertion(t, store, "Synthetic fee is USD 18.", "Synthetic fee is USD 18.", "Fee", "USD 18", "2026-01-01", "2027-01-01", "")
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), err: http.ErrNoCookie}
	handler, closeHandler := protectorTwinHistoryTestHandler(store, authorizer)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/twin/assertions/"+assertion.ID+"/history", ""))
	closeHandler()
	if response.Code != http.StatusConflict || authorizer.calls != 1 {
		t.Fatalf("GET Twin history without owner verification = %d/calls=%d, want 409/1", response.Code, authorizer.calls)
	}

	qualified := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	unknownHandler, closeUnknown := protectorTwinHistoryTestHandler(store, qualified)
	defer closeUnknown()
	response = httptest.NewRecorder()
	unknownHandler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/twin/assertions/missing-assertion/history", ""))
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "not found") {
		t.Errorf("GET Twin history for unknown exact ID = %d %s, want 404", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	unknownHandler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/twin/assertions/"+assertion.ID+"/history?scope=other", ""))
	if response.Code != http.StatusBadRequest {
		t.Errorf("GET Twin history with request-supplied scope = %d %s, want 400", response.Code, response.Body.String())
	}
}

func TestProtectorTwinHistoryRejectsTamperedSourceSpanAndHistory(t *testing.T) {
	t.Parallel()
	store := evidence.NewStore()
	source, assertion := createContextPacketTestAssertion(t, store, "Synthetic note has an exact retained span.", "exact retained span", "Fact", "exact retained span", "2026-01-01", "2027-01-01", "")
	detail, err := store.Detail(source.ID)
	if err != nil {
		t.Fatalf("evidence.Store.Detail(%q) error = %v", source.ID, err)
	}
	valid := store.Overview()
	if _, err := buildProtectorTwinHistoryResponse(valid, detail.Text, assertion.ID); err != nil {
		t.Fatalf("buildProtectorTwinHistoryResponse(valid exact record) error = %v, want nil", err)
	}

	tamperedHistory := store.Overview()
	tamperedHistory.History[0].Hash = strings.Repeat("0", 64)
	if _, err := buildProtectorTwinHistoryResponse(tamperedHistory, detail.Text, assertion.ID); err == nil {
		t.Error("buildProtectorTwinHistoryResponse(tampered event hash) error = nil, want fail-closed integrity refusal")
	}
	tamperedSpan := store.Overview()
	tamperedSpan.Spans[0].EndByte--
	if _, err := buildProtectorTwinHistoryResponse(tamperedSpan, detail.Text, assertion.ID); err == nil {
		t.Error("buildProtectorTwinHistoryResponse(changed source span) error = nil, want fail-closed exact-span refusal")
	}
	tamperedSource := store.Overview()
	tamperedSource.Sources[0].SHA256 = strings.Repeat("a", 64)
	if _, err := buildProtectorTwinHistoryResponse(tamperedSource, detail.Text, assertion.ID); err == nil {
		t.Error("buildProtectorTwinHistoryResponse(changed source digest) error = nil, want fail-closed source binding refusal")
	}
}

func protectorTwinHistoryTestHandler(store *evidence.Store, authorizer *fakeSensitiveOwnerActionAuthorizer) (http.Handler, func()) {
	raw := newHandlerWithSensitiveOwnerActionAuthorizer(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, authorizer)
	closeable, ok := raw.(*closeableHandler)
	if !ok {
		panic("test handler does not expose its API instance")
	}
	mux := http.NewServeMux()
	closeable.api.registerProtectorTwinHistoryRoutes(mux)
	return closeable.api.localOnly(mux, "127.0.0.1:8787", "http://127.0.0.1:5173"), closeable.Close
}
