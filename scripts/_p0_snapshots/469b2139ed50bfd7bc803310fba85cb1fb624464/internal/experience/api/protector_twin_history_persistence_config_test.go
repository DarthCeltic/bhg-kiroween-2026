package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

func TestConfiguredProtectorTwinHistoryRoutesExposeOnlyExactCandidateContext(t *testing.T) {
	const storeID = "pp-" + "a1b2c3d4e5f60718293a4b5c6d7e8f90"
	repository := &apiFakeProtectorTwinHistoryPersistence{snapshot: apiEmptyProtectorTwinHistorySnapshot(storeID)}
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	raw := newHandlerWithSensitiveOwnerActionAuthorizer(nil, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, authorizer)
	wrapped, ok := raw.(*closeableHandler)
	if !ok {
		t.Fatal("newHandlerWithSensitiveOwnerActionAuthorizer() did not return a closeable API handler")
	}
	defer wrapped.Close()
	if err := ConfigureProtectorTwinHistoryPersistence(wrapped, repository, nil); err != nil {
		t.Fatalf("ConfigureProtectorTwinHistoryPersistence() error = %v, want nil", err)
	}

	response := httptest.NewRecorder()
	wrapped.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/twin/persisted-history/store", ""))
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" ||
		response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("GET persisted store context = %d headers=%v body=%s; want no-store exact candidate context", response.Code, response.Header(), response.Body.String())
	}
	var contextResponse protectorTwinPersistedStoreContextResponse
	if err := json.Unmarshal(response.Body.Bytes(), &contextResponse); err != nil {
		t.Fatalf("decode persisted store context: %v", err)
	}
	if contextResponse.SchemaVersion != "bhg.protector-twin-history-store.v1" || contextResponse.StoreID != storeID || contextResponse.Revision != 0 ||
		contextResponse.DataBoundary != "synthetic_privatepersonal_candidate" || contextResponse.Retention != "privatepersonal_candidate_unqualified" ||
		contextResponse.Recovery != "candidate_only_restart_recovery_unqualified" || contextResponse.VaultQualification != "not_qualified" ||
		contextResponse.ErasureGuarantee != "not_securely_erased" || contextResponse.RealDataImportAllowed || contextResponse.ProviderWritesEnabled {
		t.Fatalf("persisted store context = %+v; want explicit unqualified synthetic-only boundary", contextResponse)
	}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &shape); err != nil || len(shape) != 10 {
		t.Fatalf("persisted store context shape has %d fields, err=%v; want exact 10-field contract", len(shape), err)
	}
	if repository.snapshots != 1 || authorizer.calls != 1 {
		t.Fatalf("GET persisted store context performed %d snapshots and %d owner checks; want 1/1", repository.snapshots, authorizer.calls)
	}

	response = httptest.NewRecorder()
	wrapped.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/twin/persisted-history/assertions/assertion-synthetic/versions/1", `{"expected_store_id":"`+storeID+`","expected_revision":0,"reviewed_record_sha256":"`+strings.Repeat("b", 64)+`"}`))
	if response.Code != http.StatusServiceUnavailable || repository.snapshots != 1 || repository.appends != 0 {
		t.Fatalf("POST persisted history without exact fixture verifier = %d snapshots=%d appends=%d body=%s; want 503/1/0", response.Code, repository.snapshots, repository.appends, response.Body.String())
	}
}

func TestConfiguredProtectorTwinHistoryRemainsUnavailableWithoutComposition(t *testing.T) {
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	raw := newHandlerWithSensitiveOwnerActionAuthorizer(nil, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, authorizer)
	wrapped := raw.(*closeableHandler)
	defer wrapped.Close()

	response := httptest.NewRecorder()
	wrapped.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/twin/persisted-history/store", ""))
	if response.Code != http.StatusServiceUnavailable || authorizer.calls != 1 || strings.Contains(response.Body.String(), "store_id") {
		t.Fatalf("GET persisted store without service composition = %d calls=%d body=%s; want owner-gated content-free 503", response.Code, authorizer.calls, response.Body.String())
	}
}

func TestConfigureProtectorTwinHistoryRequiresCandidateRepository(t *testing.T) {
	wrapped := &closeableHandler{Handler: http.NotFoundHandler(), api: &Handler{}}
	if err := ConfigureProtectorTwinHistoryPersistence(wrapped, nil, nil); err == nil {
		t.Fatal("ConfigureProtectorTwinHistoryPersistence(nil repository) error = nil, want rejection")
	}
	var wrongMode privatepersonal.ProtectorTwinHistoryPersistence = &apiWrongModeProtectorTwinHistoryPersistence{}
	if err := ConfigureProtectorTwinHistoryPersistence(wrapped, wrongMode, nil); err == nil {
		t.Fatal("ConfigureProtectorTwinHistoryPersistence(wrong persistence mode) error = nil, want rejection")
	}
}

type apiWrongModeProtectorTwinHistoryPersistence struct{}

func (*apiWrongModeProtectorTwinHistoryPersistence) PersistenceMode() string { return "session_only" }

func (*apiWrongModeProtectorTwinHistoryPersistence) Snapshot(_ context.Context) (privatepersonal.ProtectorTwinHistorySnapshot, error) {
	return privatepersonal.ProtectorTwinHistorySnapshot{}, nil
}

func (*apiWrongModeProtectorTwinHistoryPersistence) Append(_ context.Context, _ string, _ uint64, _ privatepersonal.ProtectorTwinHistoryRecord) (privatepersonal.ProtectorTwinHistorySnapshot, error) {
	return privatepersonal.ProtectorTwinHistorySnapshot{}, nil
}

var _ privatepersonal.ProtectorTwinHistoryPersistence = (*apiWrongModeProtectorTwinHistoryPersistence)(nil)
