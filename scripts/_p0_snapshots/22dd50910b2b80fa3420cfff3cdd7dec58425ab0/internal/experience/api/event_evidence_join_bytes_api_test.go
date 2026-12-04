package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
)

func TestEventEvidenceImportRejectsCallerBytesWithoutChangingAcceptedHistory(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	handler := newAuthorizedTestHandler(store, wakes, authority.NewLocalModelGrantStore(), &fakeLocalModels{}, nil)
	const eventBody = "Synthetic event body: the agreed rate is USD 125/hour."
	createPayload, err := json.Marshal(agentcontext.EventInput{
		Kind: "agreement.amended", Source: "local.manual", ExternalID: "synthetic-byte-join-001",
		Subject: "Synthetic rate update", Body: eventBody,
	})
	if err != nil {
		t.Fatal(err)
	}
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, localWriteRequest(http.MethodPost, "/api/v1/events", string(createPayload)))
	if created.Code != http.StatusCreated {
		t.Fatalf("POST synthetic event = %d %s; want 201", created.Code, created.Body.String())
	}
	var receipt agentcontext.WakeReceipt
	if err := json.Unmarshal(created.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode synthetic event receipt: %v", err)
	}

	previewResponse := httptest.NewRecorder()
	handler.ServeHTTP(previewResponse, localWriteRequest(http.MethodGet,
		"/api/v1/events/"+receipt.Event.ID+"/evidence-preview", ""))
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("GET event Evidence preview = %d %s; want 200", previewResponse.Code, previewResponse.Body.String())
	}
	var preview eventEvidencePreviewResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode event Evidence preview: %v", err)
	}
	if preview.EventID != receipt.Event.ID || preview.Body != eventBody {
		t.Fatalf("preview event/source bytes = %q / %q; want exact server-retained event %s", preview.EventID, preview.Body, receipt.Event.ID)
	}

	importJSON, err := json.Marshal(eventEvidenceImportRequest{
		EventPayloadSHA256: preview.EventPayloadSHA256,
		BodySHA256:         preview.BodySHA256,
	})
	if err != nil {
		t.Fatal(err)
	}
	importPath := "/api/v1/events/" + receipt.Event.ID + "/evidence-source"
	importResponse := httptest.NewRecorder()
	handler.ServeHTTP(importResponse, localWriteRequest(http.MethodPost, importPath, string(importJSON)))
	if importResponse.Code != http.StatusCreated {
		t.Fatalf("POST exact event import = %d %s; want 201", importResponse.Code, importResponse.Body.String())
	}
	var imported eventEvidenceImportResponse
	if err := json.Unmarshal(importResponse.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode imported event source: %v", err)
	}
	if !imported.Created || imported.Source.SHA256 != preview.BodySHA256 ||
		imported.Source.Origin == nil || imported.Source.Origin.ID != receipt.Event.ID {
		t.Fatalf("event source = %+v; want newly created exact digest-bound origin", imported.Source)
	}

	quote := []byte("USD 125/hour.")
	start := bytes.Index([]byte(eventBody), quote)
	if start < 0 {
		t.Fatal("synthetic quote was not found in the source body")
	}
	span, err := store.CreateSpan(imported.Source.ID, start, start+len(quote))
	if err != nil {
		t.Fatalf("create exact source span: %v", err)
	}
	assertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, Predicate: "Hourly rate", Value: "USD 125/hour",
	})
	if err != nil {
		t.Fatalf("accept exact synthetic assertion: %v", err)
	}
	if assertion.OwnerValidation != "accepted_by_owner" || assertion.SourceID != imported.Source.ID ||
		assertion.SourceSHA256 != preview.BodySHA256 || assertion.EvidenceSpanID != span.ID {
		t.Fatalf("accepted assertion = %+v; want exact source digest/span binding", assertion)
	}

	before := store.Overview()
	beforeDetail, err := store.Detail(imported.Source.ID)
	if err != nil {
		t.Fatalf("read imported source before attacks: %v", err)
	}
	alteredBody := "Synthetic event body: the agreed rate is USD 126/hour."
	callerBodyJSON, err := json.Marshal(map[string]string{
		"event_payload_sha256": preview.EventPayloadSHA256,
		"body_sha256":          preview.BodySHA256,
		"body":                 alteredBody,
	})
	if err != nil {
		t.Fatal(err)
	}
	callerBodyResponse := httptest.NewRecorder()
	handler.ServeHTTP(callerBodyResponse, localWriteRequest(http.MethodPost, importPath, string(callerBodyJSON)))
	if callerBodyResponse.Code != http.StatusBadRequest {
		t.Fatalf("POST event import with caller-supplied body = %d %s; want strict unknown-field rejection",
			callerBodyResponse.Code, callerBodyResponse.Body.String())
	}
	if after := store.Overview(); !reflect.DeepEqual(after, before) {
		t.Fatalf("caller-supplied body changed accepted source/assertion history:\nbefore=%+v\nafter=%+v", before, after)
	}

	alteredDigest := sha256.Sum256([]byte(alteredBody))
	staleJSON, err := json.Marshal(eventEvidenceImportRequest{
		EventPayloadSHA256: preview.EventPayloadSHA256,
		BodySHA256:         hex.EncodeToString(alteredDigest[:]),
	})
	if err != nil {
		t.Fatal(err)
	}
	staleResponse := httptest.NewRecorder()
	handler.ServeHTTP(staleResponse, localWriteRequest(http.MethodPost, importPath, string(staleJSON)))
	if staleResponse.Code != http.StatusConflict {
		t.Fatalf("POST event import with altered-byte digest = %d %s; want 409", staleResponse.Code, staleResponse.Body.String())
	}
	if after := store.Overview(); !reflect.DeepEqual(after, before) {
		t.Fatalf("altered-byte digest changed accepted source/assertion history:\nbefore=%+v\nafter=%+v", before, after)
	}
	afterDetail, err := store.Detail(imported.Source.ID)
	if err != nil || !bytes.Equal([]byte(afterDetail.Text), []byte(beforeDetail.Text)) ||
		afterDetail.Source.SHA256 != beforeDetail.Source.SHA256 {
		t.Fatalf("source bytes after rejected imports = %q/%s, err=%v; want original %q/%s",
			afterDetail.Text, afterDetail.Source.SHA256, err, beforeDetail.Text, beforeDetail.Source.SHA256)
	}

	replayResponse := httptest.NewRecorder()
	handler.ServeHTTP(replayResponse, localWriteRequest(http.MethodPost, importPath, string(importJSON)))
	if replayResponse.Code != http.StatusOK {
		t.Fatalf("POST original event import replay = %d %s; want idempotent 200", replayResponse.Code, replayResponse.Body.String())
	}
	var replay eventEvidenceImportResponse
	if err := json.Unmarshal(replayResponse.Body.Bytes(), &replay); err != nil {
		t.Fatalf("decode original import replay: %v", err)
	}
	if replay.Created || replay.Source.ID != imported.Source.ID || !reflect.DeepEqual(store.Overview(), before) {
		t.Fatalf("exact replay changed source/assertion history: replay=%+v; want original source %s and unchanged history",
			replay, imported.Source.ID)
	}
}
