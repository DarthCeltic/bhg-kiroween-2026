package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
)

func TestEventEvidencePreviewAndImportAreExplicitExactAndIdempotent(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	models := &fakeLocalModels{}
	handler := newAuthorizedTestHandler(store, wakes, authority.NewLocalModelGrantStore(), models, nil)
	eventBody := "Synthetic amendment: the hourly rate is USD 42."
	create := localWriteRequest(http.MethodPost, "/api/v1/events", `{"kind":"agreement.amended","source":"local.manual","external_id":"synthetic-amendment-001","subject":"Synthetic rate update","body":"`+eventBody+`"}`)
	createdEvent := httptest.NewRecorder()
	handler.ServeHTTP(createdEvent, create)
	if createdEvent.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/events = %d %s, want 201", createdEvent.Code, createdEvent.Body.String())
	}
	var receipt agentcontext.WakeReceipt
	if err := json.Unmarshal(createdEvent.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode event receipt: %v", err)
	}
	if receipt.Event.Body != eventBody || receipt.Event.Trust != "untrusted_event_content" || len(receipt.WakeRequests) == 0 {
		t.Fatalf("event receipt = %+v, want exact untrusted event and subscribed wakes", receipt)
	}

	previewResponse := httptest.NewRecorder()
	handler.ServeHTTP(previewResponse, localWriteRequest(http.MethodGet, "/api/v1/events/"+receipt.Event.ID+"/evidence-preview", ""))
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("GET event Evidence preview = %d %s, want 200", previewResponse.Code, previewResponse.Body.String())
	}
	var preview eventEvidencePreviewResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode event Evidence preview: %v", err)
	}
	bodyDigest := sha256.Sum256([]byte(eventBody))
	if preview.EventID != receipt.Event.ID || preview.Body != eventBody || preview.EventPayloadSHA256 != receipt.Event.PayloadHash ||
		preview.BodySHA256 != hex.EncodeToString(bodyDigest[:]) || preview.BodySizeBytes != len([]byte(eventBody)) ||
		preview.Destination != "session-only Evidence" || preview.Scope != "unclassified; no project or agreement ID" ||
		preview.Trust != "untrusted event text" || !preview.SessionOnly || preview.ModelPromptPrepared {
		t.Fatalf("event Evidence preview = %+v, want exact session-only untrusted body without model preparation", preview)
	}
	if got := len(store.Overview().Sources); got != 0 {
		t.Fatalf("preview created %d evidence sources, want none", got)
	}

	requestBody, err := json.Marshal(eventEvidenceImportRequest{EventPayloadSHA256: preview.EventPayloadSHA256, BodySHA256: preview.BodySHA256})
	if err != nil {
		t.Fatal(err)
	}
	importPath := "/api/v1/events/" + receipt.Event.ID + "/evidence-source"
	importResponse := httptest.NewRecorder()
	handler.ServeHTTP(importResponse, localWriteRequest(http.MethodPost, importPath, string(requestBody)))
	if importResponse.Code != http.StatusCreated {
		t.Fatalf("POST event Evidence import = %d %s, want 201", importResponse.Code, importResponse.Body.String())
	}
	var imported eventEvidenceImportResponse
	if err := json.Unmarshal(importResponse.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode imported event source: %v", err)
	}
	if !imported.Created || imported.Source.Origin == nil || imported.Source.Origin.Type != "event" ||
		imported.Source.Origin.ID != receipt.Event.ID || imported.Source.Origin.PayloadSHA256 != receipt.Event.PayloadHash ||
		imported.Source.ProjectID != "" || imported.Source.AgreementID != "" || imported.Source.SHA256 != preview.BodySHA256 {
		t.Fatalf("imported event source = %+v, want exact origin, unscoped body digest, and new-source status", imported)
	}
	detail, err := store.Detail(imported.Source.ID)
	if err != nil || detail.Text != eventBody {
		t.Fatalf("stored event source text = %q, err %v; want exact original event body", detail.Text, err)
	}
	historyCount := len(store.Overview().History)

	replayResponse := httptest.NewRecorder()
	handler.ServeHTTP(replayResponse, localWriteRequest(http.MethodPost, importPath, string(requestBody)))
	if replayResponse.Code != http.StatusOK {
		t.Fatalf("replayed event Evidence import = %d %s, want 200", replayResponse.Code, replayResponse.Body.String())
	}
	var replay eventEvidenceImportResponse
	if err := json.Unmarshal(replayResponse.Body.Bytes(), &replay); err != nil {
		t.Fatalf("decode replayed event source: %v", err)
	}
	if replay.Created || replay.Source.ID != imported.Source.ID || len(store.Overview().Sources) != 1 || len(store.Overview().History) != historyCount {
		t.Fatalf("event import replay changed source/history: response %+v, sources %d, history %d", replay, len(store.Overview().Sources), len(store.Overview().History))
	}
	if models.scanCalls != 0 {
		t.Fatalf("event-to-Evidence handoff scanned or invoked model metadata %d times", models.scanCalls)
	}

	staleBody, err := json.Marshal(eventEvidenceImportRequest{EventPayloadSHA256: preview.EventPayloadSHA256, BodySHA256: strings.Repeat("0", sha256.Size*2)})
	if err != nil {
		t.Fatal(err)
	}
	staleResponse := httptest.NewRecorder()
	handler.ServeHTTP(staleResponse, localWriteRequest(http.MethodPost, importPath, string(staleBody)))
	if staleResponse.Code != http.StatusConflict || !strings.Contains(staleResponse.Body.String(), "event_changed") {
		t.Fatalf("stale event Evidence import = %d %s, want 409 event_changed", staleResponse.Code, staleResponse.Body.String())
	}
}

func TestSnapshotComparisonEventCannotBeImportedAsSourceText(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "source.snapshot_comparison.changed", Source: "local.manual", ExternalID: "synthetic-comparison-event",
		Subject: "Synthetic comparison changed", Body: `{"baseline":"src_a","comparison":"src_b","digest":"synthetic-only"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := newAuthorizedTestHandler(store, wakes, authority.NewLocalModelGrantStore(), &fakeLocalModels{}, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/events/"+receipt.Event.ID+"/evidence-preview", ""))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "event_has_no_source_text") {
		t.Fatalf("comparison Evidence preview = %d %s, want 409 event_has_no_source_text", response.Code, response.Body.String())
	}
	if got := len(store.Overview().Sources); got != 0 {
		t.Fatalf("comparison event created %d evidence sources, want none", got)
	}
}

func TestEventEvidenceRoutesRemainBlockedWithoutQualifiedSensitiveBoundary(t *testing.T) {
	handler := newUnqualifiedTestHandler()
	for _, request := range []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodGet, path: "/api/v1/events/evt_not-present/evidence-preview"},
		{method: http.MethodPost, path: "/api/v1/events/evt_not-present/evidence-source", body: `{"event_payload_sha256":"` + strings.Repeat("a", sha256.Size*2) + `","body_sha256":"` + strings.Repeat("b", sha256.Size*2) + `"}`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, localWriteRequest(request.method, request.path, request.body))
		if response.Code != http.StatusConflict {
			t.Errorf("%s %s without qualified boundary = %d %s, want fail-closed 409", request.method, request.path, response.Code, response.Body.String())
		}
	}
}
