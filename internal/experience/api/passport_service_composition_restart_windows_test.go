//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This exercises the normal API constructor and Continuity repository
// composition with a synthetic-only SQLCipher candidate. The service handler
// and store are both recreated; its test authorizer is not physical owner
// verification or installed-service qualification.
func TestSyntheticPassportServiceCompositionRecoversCitationAfterRestart(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-passport-service-restart.sqlcipher")
	firstKey := bytes.Repeat([]byte{0x61}, sqlcipher.RequiredKeyBytes)
	defer clear(firstKey)

	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, firstKey, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	firstRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(firstStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(first) error = %v", err)
	}
	firstService := newSyntheticPassportCompositionService(t, firstRepository, continuityLifecycleTestAuthorizer{})
	initial := passportServiceCompositionRequest(firstService, http.MethodGet, "/api/v1/continuity/items", "", "", nil)
	if initial.Code != http.StatusOK || initial.Header().Get("ETag") == "" {
		t.Fatalf("initial composed service readback = %d ETag %q body %s; want empty synthetic store", initial.Code, initial.Header().Get("ETag"), initial.Body.String())
	}
	var initialItems continuityItemsResponse
	if err := json.Unmarshal(initial.Body.Bytes(), &initialItems); err != nil || len(initialItems.Items) != 0 ||
		initialItems.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		initialItems.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || initialItems.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("initial composed snapshot = %+v, decode error %v; want empty synthetic candidate with qualification open", initialItems, err)
	}

	input := syntheticSourceLinkedContinuityInput(t)
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal synthetic source-cited item: %v", err)
	}
	saved := passportServiceCompositionRequest(firstService, http.MethodPost, "/api/v1/continuity/items", initial.Header().Get("ETag"), string(encoded), nil)
	if saved.Code != http.StatusCreated || saved.Header().Get("ETag") == "" || saved.Header().Get("ETag") == initial.Header().Get("ETag") {
		t.Fatalf("composed service save = %d ETag %q body %s; want one new revision", saved.Code, saved.Header().Get("ETag"), saved.Body.String())
	}
	var savedItem agentcontext.ContinuityItem
	if err := json.Unmarshal(saved.Body.Bytes(), &savedItem); err != nil || !sameSyntheticContinuityInput(savedItem, input) {
		t.Fatalf("saved item = %+v, decode error %v; want exact synthetic source citation", savedItem, err)
	}
	if len(savedItem.Versions) != 1 || savedItem.Versions[0].Number != 1 || savedItem.Versions[0].Provenance == nil ||
		*savedItem.Versions[0].Provenance != *input.Provenance {
		t.Fatalf("saved version = %+v; want version 1 and exact source citation", savedItem.Versions)
	}
	if strings.Contains(saved.Body.String(), "Synthetic source record:") || strings.Contains(saved.Body.String(), "Synthetic message body:") {
		t.Fatalf("save response exposed source text instead of citation metadata: %s", saved.Body.String())
	}

	firstService.Close()
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first synthetic store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x61}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened synthetic store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	reopenedRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(reopenedStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(reopened) error = %v", err)
	}

	deniedService := newSyntheticPassportCompositionService(t, reopenedRepository, syntheticContinuityDenyAuthorizer{})
	var deniedRequests []string
	denied := passportServiceCompositionRequest(deniedService, http.MethodGet, "/api/v1/continuity/items", "", "", &deniedRequests)
	if denied.Code != http.StatusConflict || strings.Contains(denied.Body.String(), savedItem.Versions[0].Body) ||
		strings.Contains(denied.Body.String(), input.Provenance.SourceRef) {
		t.Fatalf("denied re-opened service read = %d body %s; want owner denial without item or citation disclosure", denied.Code, denied.Body.String())
	}
	deniedService.Close()

	reopenedService := newSyntheticPassportCompositionService(t, reopenedRepository, continuityLifecycleTestAuthorizer{})
	var recoveredRequests []string
	readback := passportServiceCompositionRequest(reopenedService, http.MethodGet, "/api/v1/continuity/items", "", "", &recoveredRequests)
	var recovered continuityItemsResponse
	if readback.Code != http.StatusOK || readback.Header().Get("ETag") != saved.Header().Get("ETag") ||
		json.Unmarshal(readback.Body.Bytes(), &recovered) != nil || len(recovered.Items) != 1 ||
		recovered.Items[0].ID != savedItem.ID || !sameSyntheticContinuityInput(recovered.Items[0], input) {
		t.Fatalf("authorized service read after restart = %d ETag %q body %s; want same item and citation with no revision change", readback.Code, readback.Header().Get("ETag"), readback.Body.String())
	}
	if len(recovered.Items[0].Versions) != 1 || recovered.Items[0].Versions[0].Number != 1 ||
		recovered.Items[0].Versions[0].Provenance == nil || *recovered.Items[0].Versions[0].Provenance != *input.Provenance ||
		recovered.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		recovered.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || recovered.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("recovered service snapshot = %+v; want exact version/citation and synthetic unqualified labels", recovered)
	}
	if strings.Contains(readback.Body.String(), "Synthetic source record:") || strings.Contains(readback.Body.String(), "Synthetic message body:") {
		t.Fatalf("re-opened service read exposed source text instead of citation metadata: %s", readback.Body.String())
	}
	if len(deniedRequests) != 1 || deniedRequests[0] != "GET /api/v1/continuity/items" ||
		len(recoveredRequests) != 1 || recoveredRequests[0] != "GET /api/v1/continuity/items" {
		t.Fatalf("requests after service recreation: denied=%v authorized=%v; want read-only GETs and no repeated save", deniedRequests, recoveredRequests)
	}
}

func newSyntheticPassportCompositionService(
	t *testing.T,
	repository agentcontext.ContinuityRepository,
	authorizer SensitiveOwnerActionAuthorizer,
) *closeableHandler {
	t.Helper()
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizer(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		nil, nil, nil, nil, nil, nil, authorizer,
		"127.0.0.1:8787", "http://127.0.0.1:5173", "http://127.0.0.1:5174",
	)
	if err != nil {
		t.Fatalf("construct synthetic service API handler: %v", err)
	}
	if err := ConfigureContinuityRepository(handler, repository); err != nil {
		t.Fatalf("ConfigureContinuityRepository(): %v", err)
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatalf("constructed service handler has type %T; want closeable product API handler", handler)
	}
	t.Cleanup(closeable.Close)
	return closeable
}

func passportServiceCompositionRequest(
	handler http.Handler,
	method, path, ifMatch, body string,
	recordedRequests *[]string,
) *httptest.ResponseRecorder {
	if recordedRequests != nil {
		*recordedRequests = append(*recordedRequests, method+" "+path)
	}
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
	if ifMatch != "" {
		request.Header.Set("If-Match", ifMatch)
	}
	request.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet {
		request.Header.Set("Origin", "http://127.0.0.1:5173")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
