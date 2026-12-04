package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type failingContinuitySnapshotRepository struct {
	agentcontext.ContinuitySessionRepository
}

func (failingContinuitySnapshotRepository) Snapshot() ([]agentcontext.ContinuityItem, uint64, error) {
	return nil, 0, errors.New("synthetic backend detail must not be returned")
}

type nonSessionContinuityRepository struct {
	agentcontext.ContinuitySessionRepository
}

func (nonSessionContinuityRepository) Status() agentcontext.ContinuityRepositoryStatus {
	return agentcontext.ContinuityRepositoryStatus{Persistence: "protected-candidate", Durable: true}
}

func TestContinuityAPIRepositoryReadFailureFailsClosed(t *testing.T) {
	closeable := newTestHandler().(*closeableHandler)
	closeable.api.continuity = failingContinuitySnapshotRepository{ContinuitySessionRepository: agentcontext.NewContinuityStore()}

	for _, path := range []string{"/api/v1/continuity/items", "/api/v1/mcp/access-requests"} {
		response := httptest.NewRecorder()
		closeable.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+path, nil))
		if response.Code != http.StatusServiceUnavailable {
			t.Errorf("GET %s with Continuity snapshot failure status = %d, want 503; body=%s", path, response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), "synthetic backend detail") || strings.Contains(response.Body.String(), `"items"`) {
			t.Errorf("GET %s exposed a failed snapshot or backend detail: %s", path, response.Body.String())
		}
		if path == "/api/v1/continuity/items" && response.Header().Get("ETag") != "" {
			t.Errorf("GET %s with failed snapshot ETag = %q, want no validator for unavailable state", path, response.Header().Get("ETag"))
		}
	}
}

func TestContinuityAPIRejectsNonSessionRepositoryUntilExplicitlyIntegrated(t *testing.T) {
	closeable := newTestHandler().(*closeableHandler)
	backing := agentcontext.NewContinuityStore()
	closeable.api.continuity = nonSessionContinuityRepository{ContinuitySessionRepository: backing}

	request := localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"note","title":"Synthetic","body":"Candidate stores remain gated."}`)
	response := httptest.NewRecorder()
	closeable.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST with non-session repository status = %d, want 503; body=%s", response.Code, response.Body.String())
	}
	if items := backing.List(); len(items) != 0 {
		t.Fatalf("POST with non-session repository wrote %d items, want no mutation before repository integration", len(items))
	}
}

func TestContinuityAPIRejectsTypedNilRepository(t *testing.T) {
	closeable := newTestHandler().(*closeableHandler)
	var repository *agentcontext.ContinuityStore
	closeable.api.continuity = repository

	response := httptest.NewRecorder()
	closeable.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/continuity/items", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET with typed-nil ContinuitySessionRepository status = %d, want 503; body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("ETag") != "" {
		t.Fatalf("GET with typed-nil ContinuitySessionRepository ETag = %q, want none", response.Header().Get("ETag"))
	}
}

func TestContinuityAPICreatesRevisesListsAndClearsProcessMemory(t *testing.T) {
	handler := newTestHandler()
	create := localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"note","title":"Synthetic note","body":"The contact is test@example.invalid."}`)
	create.Header.Set("Origin", "http://127.0.0.1:5174")
	createdResponse := httptest.NewRecorder()
	handler.ServeHTTP(createdResponse, create)
	if createdResponse.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/continuity/items status = %d, want 201; body=%s", createdResponse.Code, createdResponse.Body.String())
	}
	var created agentcontext.ContinuityItem
	if err := json.Unmarshal(createdResponse.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode POST /api/v1/continuity/items: %v", err)
	}
	if created.ID == "" || created.Kind != "note" || len(created.Versions) != 1 || created.Versions[0].Number != 1 {
		t.Fatalf("POST /api/v1/continuity/items = %#v, want one created note version", created)
	}

	list := httptest.NewRecorder()
	handler.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/continuity/items", nil))
	if list.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/continuity/items status = %d, want 200; body=%s", list.Code, list.Body.String())
	}
	var listed continuityItemsResponse
	if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode GET /api/v1/continuity/items: %v", err)
	}
	if len(listed.Items) != 1 || listed.Items[0].ID != created.ID {
		t.Fatalf("GET /api/v1/continuity/items items = %#v, want created item %q", listed.Items, created.ID)
	}

	revise := localWriteRequest(http.MethodPut, "/api/v1/continuity/items/"+created.ID, `{"title":"Revised note","body":"A later synthetic version."}`)
	revisedResponse := httptest.NewRecorder()
	handler.ServeHTTP(revisedResponse, revise)
	if revisedResponse.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/continuity/items/%s status = %d, want 200; body=%s", created.ID, revisedResponse.Code, revisedResponse.Body.String())
	}
	var revised agentcontext.ContinuityItem
	if err := json.Unmarshal(revisedResponse.Body.Bytes(), &revised); err != nil {
		t.Fatalf("decode PUT /api/v1/continuity/items/%s: %v", created.ID, err)
	}
	if len(revised.Versions) != 2 || revised.Versions[0].Body != created.Versions[0].Body || revised.Versions[1].Number != 2 {
		t.Fatalf("PUT /api/v1/continuity/items/%s versions = %#v, want old wording plus version 2", created.ID, revised.Versions)
	}

	second := localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"plan","title":"Synthetic plan","body":"One next step."}`)
	secondResponse := httptest.NewRecorder()
	handler.ServeHTTP(secondResponse, second)
	if secondResponse.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/continuity/items second item status = %d, want 201; body=%s", secondResponse.Code, secondResponse.Body.String())
	}

	clear := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:8787/api/v1/continuity/items", nil)
	clear.Header.Set("Origin", "http://127.0.0.1:5173")
	clearResponse := httptest.NewRecorder()
	handler.ServeHTTP(clearResponse, clear)
	if clearResponse.Code != http.StatusOK {
		t.Fatalf("DELETE /api/v1/continuity/items status = %d, want 200; body=%s", clearResponse.Code, clearResponse.Body.String())
	}
	var cleared continuityClearResponse
	if err := json.Unmarshal(clearResponse.Body.Bytes(), &cleared); err != nil {
		t.Fatalf("decode DELETE /api/v1/continuity/items: %v", err)
	}
	if cleared.Removed != 2 {
		t.Errorf("DELETE /api/v1/continuity/items removed = %d, want 2", cleared.Removed)
	}
	list = httptest.NewRecorder()
	handler.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/continuity/items", nil))
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"items":[]`) {
		t.Errorf("GET /api/v1/continuity/items after clear = %d %s, want empty array", list.Code, list.Body.String())
	}
}

func TestContinuityAPIRejectsInvalidAndUnknownFields(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "unknown kind", body: `{"kind":"email","title":"Synthetic","body":"No connector is involved."}`},
		{name: "unexpected authority field", body: `{"kind":"note","title":"Synthetic","body":"Text","trusted":true}`},
		{name: "empty title", body: `{"kind":"plan","title":" ","body":"A synthetic step."}`},
		{name: "duplicate key", body: `{"kind":"note","kind":"plan","title":"Synthetic","body":"Text"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := localWriteRequest(http.MethodPost, "/api/v1/continuity/items", test.body)
			response := httptest.NewRecorder()
			newTestHandler().ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest {
				t.Errorf("POST /api/v1/continuity/items(%q) status = %d, want 400; body=%s", test.name, response.Code, response.Body.String())
			}
		})
	}
}

func TestContinuityAPIRequiresConfiguredLoopbackWriteOrigin(t *testing.T) {
	handler, err := NewHandlerWithLocalOrigins(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, "127.0.0.1:8788", "http://127.0.0.1:5173", "http://127.0.0.1:5174")
	if err != nil {
		t.Fatalf("NewHandlerWithLocalOrigins(two app origins) error = %v, want nil", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	for _, origin := range []string{"http://127.0.0.1:5173", "http://127.0.0.1:5174"} {
		request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8788/api/v1/continuity/items", strings.NewReader(`{"kind":"note","title":"Synthetic","body":"Local session."}`))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", origin)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusCreated {
			t.Errorf("POST /api/v1/continuity/items from %s status = %d, want 201; body=%s", origin, response.Code, response.Body.String())
		}
	}

	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8788/api/v1/continuity/items", strings.NewReader(`{"kind":"note","title":"Synthetic","body":"Blocked origin."}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://example.invalid")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Errorf("POST /api/v1/continuity/items from remote origin status = %d, want 403; body=%s", response.Code, response.Body.String())
	}
}

func TestNewContinuityHandlerHasEmptyProcessSession(t *testing.T) {
	firstHandler := newTestHandler()
	create := localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"note","title":"Synthetic","body":"This belongs to one core instance."}`)
	created := httptest.NewRecorder()
	firstHandler.ServeHTTP(created, create)
	if created.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/continuity/items on first handler status = %d, want 201; body=%s", created.Code, created.Body.String())
	}
	secondHandler := newTestHandler()
	second := httptest.NewRecorder()
	secondHandler.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/continuity/items", nil))
	if second.Code != http.StatusOK || !strings.Contains(second.Body.String(), `"items":[]`) {
		t.Fatalf("GET on fresh handler = %d %s, want an empty separate process session", second.Code, second.Body.String())
	}
}

func TestContinuityAPIUsesRevisionEntityTags(t *testing.T) {
	handler := newTestHandler()
	initial := httptest.NewRecorder()
	handler.ServeHTTP(initial, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/continuity/items", nil))
	if initial.Code != http.StatusOK {
		t.Fatalf("initial GET status = %d, want 200", initial.Code)
	}
	initialTag := initial.Header().Get("ETag")
	if initialTag == "" || !strings.HasSuffix(initialTag, `-0"`) {
		t.Fatalf("initial ETag = %q, want a session-scoped revision zero tag", initialTag)
	}

	for _, condition := range []string{initialTag, "W/" + initialTag, `"other", W/` + initialTag, "*"} {
		request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/continuity/items", nil)
		request.Header.Set("If-None-Match", condition)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusNotModified {
			t.Errorf("GET with If-None-Match %q status = %d, want 304", condition, response.Code)
		}
		if response.Body.Len() != 0 {
			t.Errorf("GET with If-None-Match %q body = %q, want empty", condition, response.Body.String())
		}
	}

	create := localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"note","title":"Synthetic","body":"A revision changes the tag."}`)
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, create)
	if created.Code != http.StatusCreated {
		t.Fatalf("POST status = %d, want 201; body=%s", created.Code, created.Body.String())
	}
	changed := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/continuity/items", nil)
	changed.Header.Set("If-None-Match", initialTag)
	changedResponse := httptest.NewRecorder()
	handler.ServeHTTP(changedResponse, changed)
	if changedResponse.Code != http.StatusOK || changedResponse.Header().Get("ETag") == initialTag {
		t.Fatalf("GET after create = %d with ETag %q, want changed 200 response", changedResponse.Code, changedResponse.Header().Get("ETag"))
	}

	restarted := httptest.NewRecorder()
	newTestHandler().ServeHTTP(restarted, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/continuity/items", nil))
	if restarted.Code != http.StatusOK || restarted.Header().Get("ETag") == initialTag {
		t.Fatalf("GET from fresh core = %d with ETag %q, want a new process-session tag", restarted.Code, restarted.Header().Get("ETag"))
	}
}

func TestContinuityAPIReturnsInsufficientStorageAtItemLimit(t *testing.T) {
	handler := newTestHandler()
	for range agentcontext.MaxContinuityItems {
		seed := localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"note","title":"Synthetic","body":"Bounded session."}`)
		seedResponse := httptest.NewRecorder()
		handler.ServeHTTP(seedResponse, seed)
		if seedResponse.Code != http.StatusCreated {
			t.Fatalf("seed Continuity item status = %d, want 201; body=%s", seedResponse.Code, seedResponse.Body.String())
		}
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"note","title":"Extra","body":"Over limit."}`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusInsufficientStorage {
		t.Fatalf("POST at item limit status = %d, want 507; body=%s", response.Code, response.Body.String())
	}
}

func TestContinuityAPIDeletesOneItemAndReportsMissingItems(t *testing.T) {
	handler := newTestHandler()
	create := localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"note","title":"Synthetic","body":"Delete this item."}`)
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, create)
	if created.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/continuity/items status = %d, want 201; body=%s", created.Code, created.Body.String())
	}
	var item agentcontext.ContinuityItem
	if err := json.Unmarshal(created.Body.Bytes(), &item); err != nil {
		t.Fatalf("decode created continuity item: %v", err)
	}

	request := localWriteRequest(http.MethodDelete, "/api/v1/continuity/items/"+item.ID, "")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/v1/continuity/items/%s status = %d, want 204; body=%s", item.ID, response.Code, response.Body.String())
	}
	readback := httptest.NewRecorder()
	handler.ServeHTTP(readback, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/continuity/items", nil))
	if readback.Code != http.StatusOK {
		t.Fatalf("GET after delete status = %d, want 200; body=%s", readback.Code, readback.Body.String())
	}
	var snapshot struct {
		Items []agentcontext.ContinuityItem `json:"items"`
	}
	if err := json.Unmarshal(readback.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("decode Continuity readback after delete: %v", err)
	}
	for _, remaining := range snapshot.Items {
		if remaining.ID == item.ID {
			t.Fatalf("deleted item %s is still present in the fresh Continuity list", item.ID)
		}
	}

	missing := localWriteRequest(http.MethodDelete, "/api/v1/continuity/items/missing", "")
	missingResponse := httptest.NewRecorder()
	handler.ServeHTTP(missingResponse, missing)
	if missingResponse.Code != http.StatusNotFound {
		t.Errorf("DELETE /api/v1/continuity/items/missing status = %d, want 404; body=%s", missingResponse.Code, missingResponse.Body.String())
	}
}

func TestContinuityAPIAcceptsOwnerEnteredTemporalMetadata(t *testing.T) {
	handler := newTestHandler()
	request := localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"plan","title":"Synthetic plan","body":"Synthetic steps.","topic":"Morning routine","valid_from":"2026-11-01","valid_until":"2026-11-30"}`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("POST with valid topic/time metadata status = %d, want 201; body=%s", response.Code, response.Body.String())
	}
	var created agentcontext.ContinuityItem
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode Continuity plan with time metadata: %v", err)
	}
	if len(created.Versions) != 1 || created.Versions[0].Topic != "Morning routine" || created.Versions[0].ValidFrom != "2026-11-01" || created.Versions[0].ValidUntil != "2026-11-30" {
		t.Fatalf("created Continuity version metadata = %#v, want exact owner-entered topic and dates", created.Versions)
	}

	invalid := localWriteRequest(http.MethodPost, "/api/v1/continuity/items", `{"kind":"plan","title":"Invalid dates","body":"Must be rejected.","topic":"Morning routine","valid_from":"2026-12-01","valid_until":"2026-11-30"}`)
	invalidResponse := httptest.NewRecorder()
	handler.ServeHTTP(invalidResponse, invalid)
	if invalidResponse.Code != http.StatusBadRequest {
		t.Fatalf("POST with reversed date range status = %d, want 400; body=%s", invalidResponse.Code, invalidResponse.Body.String())
	}
}
