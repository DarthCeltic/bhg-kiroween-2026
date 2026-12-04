package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestLifePulseContinuityIndexHidesBodyAndReadBindsExactVersion(t *testing.T) {
	store := agentcontext.NewContinuityStore()
	created, err := store.Create(agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic Seattle Storm season note", Topic: "sports and family",
			Body: "SYNTHETIC_PRIVATE_CONTINUITY_BODY: the owner plans to follow a fictional game with family.",
		},
	})
	if err != nil {
		t.Fatalf("create synthetic Continuity note: %v", err)
	}
	handler := &Handler{continuity: store}

	indexRequest := httptest.NewRequest(http.MethodGet, "/api/v1/life-pulse/continuity-index", nil)
	indexResponse := httptest.NewRecorder()
	handler.lifePulseContinuityIndex(indexResponse, indexRequest)
	var index lifePulseContinuityIndexResponse
	if err := json.Unmarshal(indexResponse.Body.Bytes(), &index); indexResponse.Code != http.StatusOK || err != nil ||
		index.StoreID != store.SessionID() || index.Revision != 1 || len(index.Items) != 1 ||
		indexResponse.Header().Get("ETag") != continuityItemsETag(index.StoreID, index.Revision) ||
		indexResponse.Header().Get("Cache-Control") != "no-store" || strings.Contains(indexResponse.Body.String(), "SYNTHETIC_PRIVATE_CONTINUITY_BODY") {
		t.Fatalf("Life Pulse Continuity index = %d %s; want text-free current item and exact session ETag; error %v", indexResponse.Code, indexResponse.Body.String(), err)
	}
	indexed := index.Items[0]
	if indexed.ID != created.ID || indexed.Version != 1 || indexed.Title != "Synthetic Seattle Storm season note" ||
		indexed.Topic != "sports and family" || indexed.BodySHA256 != lifePulseContinuityBodySHA256(created.Versions[0].Body) {
		t.Fatalf("text-free Continuity index item = %+v; want exact current title/topic/version and body digest", indexed)
	}

	readRequest := httptest.NewRequest(http.MethodGet, "/api/v1/life-pulse/continuity-items/"+created.ID, nil)
	readRequest.SetPathValue("itemID", created.ID)
	readRequest.Header.Set("If-Match", indexResponse.Header().Get("ETag"))
	readRequest.Header.Set("X-BHG-Continuity-Version", "1")
	readRequest.Header.Set("X-BHG-Continuity-Body-SHA256", indexed.BodySHA256)
	readResponse := httptest.NewRecorder()
	handler.readLifePulseContinuityContextItem(readResponse, readRequest)
	var opened lifePulseContinuityContextItemResponse
	if err := json.Unmarshal(readResponse.Body.Bytes(), &opened); readResponse.Code != http.StatusOK || err != nil ||
		opened.ItemID != created.ID || opened.Version != 1 || opened.Body != created.Versions[0].Body || opened.BodySHA256 != indexed.BodySHA256 ||
		readResponse.Header().Get("ETag") != indexResponse.Header().Get("ETag") || readResponse.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("exact Continuity item open = %d %s; want only the reviewed current version; error %v", readResponse.Code, readResponse.Body.String(), err)
	}

	if _, err := store.Revise(created.ID, agentcontext.ContinuityVersionInput{
		Title: "Synthetic Seattle Storm revised note", Topic: "sports",
		Body: "SYNTHETIC_REVISED_BODY: current plan changed.",
	}); err != nil {
		t.Fatalf("revise synthetic Continuity note: %v", err)
	}
	staleRequest := httptest.NewRequest(http.MethodGet, "/api/v1/life-pulse/continuity-items/"+created.ID, nil)
	staleRequest.SetPathValue("itemID", created.ID)
	staleRequest.Header.Set("If-Match", indexResponse.Header().Get("ETag"))
	staleRequest.Header.Set("X-BHG-Continuity-Version", "1")
	staleRequest.Header.Set("X-BHG-Continuity-Body-SHA256", indexed.BodySHA256)
	staleResponse := httptest.NewRecorder()
	handler.readLifePulseContinuityContextItem(staleResponse, staleRequest)
	if staleResponse.Code != http.StatusPreconditionFailed || strings.Contains(staleResponse.Body.String(), "SYNTHETIC_REVISED_BODY") {
		t.Fatalf("stale Continuity item open = %d %s; want 412 and no current body", staleResponse.Code, staleResponse.Body.String())
	}
}

func TestLifePulseContinuityContextReadRequiresIndexAndBoundsBodyProjection(t *testing.T) {
	store := agentcontext.NewContinuityStore()
	created, err := store.Create(agentcontext.ContinuityInput{
		Kind: "plan",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic long note", Body: strings.Repeat("x", lifePulseContinuityBodyRuneLimit+500),
		},
	})
	if err != nil {
		t.Fatalf("create bounded synthetic Continuity note: %v", err)
	}
	handler := &Handler{continuity: store}
	indexResponse := httptest.NewRecorder()
	handler.lifePulseContinuityIndex(indexResponse, httptest.NewRequest(http.MethodGet, "/api/v1/life-pulse/continuity-index", nil))
	if indexResponse.Code != http.StatusOK {
		t.Fatalf("Life Pulse Continuity index = %d %s", indexResponse.Code, indexResponse.Body.String())
	}
	var index lifePulseContinuityIndexResponse
	if err := json.Unmarshal(indexResponse.Body.Bytes(), &index); err != nil || len(index.Items) != 1 {
		t.Fatalf("decode text-free Continuity index: %+v, error %v", index, err)
	}
	item := index.Items[0]
	request := httptest.NewRequest(http.MethodGet, "/api/v1/life-pulse/continuity-items/"+created.ID, nil)
	request.SetPathValue("itemID", created.ID)
	request.Header.Set("X-BHG-Continuity-Version", "1")
	request.Header.Set("X-BHG-Continuity-Body-SHA256", item.BodySHA256)
	missingETag := httptest.NewRecorder()
	handler.readLifePulseContinuityContextItem(missingETag, request)
	if missingETag.Code != http.StatusPreconditionRequired {
		t.Fatalf("open without exact index ETag = %d %s; want 428", missingETag.Code, missingETag.Body.String())
	}

	request.Header.Set("If-Match", indexResponse.Header().Get("ETag"))
	response := httptest.NewRecorder()
	handler.readLifePulseContinuityContextItem(response, request)
	var opened lifePulseContinuityContextItemResponse
	if err := json.Unmarshal(response.Body.Bytes(), &opened); response.Code != http.StatusOK || err != nil ||
		utf8.RuneCountInString(opened.Body) != lifePulseContinuityBodyRuneLimit || !opened.Truncated || opened.BodySHA256 != item.BodySHA256 {
		t.Fatalf("bounded Continuity read = %d body runes=%d truncated=%v digest=%q error=%v; want 4,000 rune projection with full source digest", response.Code, utf8.RuneCountInString(opened.Body), opened.Truncated, opened.BodySHA256, err)
	}
}
