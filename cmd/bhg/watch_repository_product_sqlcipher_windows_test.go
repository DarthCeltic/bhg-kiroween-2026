//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/internal/watch"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// The status wrapper only opens the composition seam for synthetic evidence.
// The underlying SQLCipher store remains synthetic-only and unqualified.
type productWatchSyntheticStore struct {
	qualifiedSyntheticGmailSQLCipherStore
}

func (store productWatchSyntheticStore) WatchRegistryRepository() (*privatepersonal.WatchRegistryRepository, error) {
	return privatepersonal.NewWatchRegistryRepository(store.Store)
}

func (store productWatchSyntheticStore) WatchOutboxRepository() (*privatepersonal.WatchOutboxRepository, error) {
	return privatepersonal.NewWatchOutboxRepository(store.Store)
}

type productWatchRegistryResponse struct {
	Retention             string                  `json:"retention"`
	SourceTextIncluded    bool                    `json:"source_text_included"`
	ProviderWritesEnabled bool                    `json:"provider_writes_enabled"`
	Watches               []watch.RepositoryWatch `json:"watches"`
	Watch                 *watch.RepositoryWatch  `json:"watch"`
	Created               bool                    `json:"created"`
	VersionAdded          bool                    `json:"version_added"`
}

func TestProductServiceWatchRegistryRetainsSyntheticChangeAndDeniesMissingSourceAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot, markerRoot, dataRoot := filepath.Join(root, "service"), filepath.Join(root, "runtime"), filepath.Join(root, "protected")
	for _, path := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	openProduct := func(existing bool) (*workbenchRuntime, privatepersonal.Store, *sqlcipher.Connector) {
		t.Helper()
		store, connector := openProductServicePassportSQLCipherStore(t, ctx, path, key, existing)
		runtime, err := newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
			serviceRoot, markerRoot, "127.0.0.1:8787",
			func(config gmail.Config) (api.GmailService, error) {
				return newSyntheticGmailStartupService(config.Mailbox), nil
			},
			syntheticQualifiedOwnerActionAuthorizer{}, "http://localhost:8787", "http://127.0.0.1:5173",
		)
		if err != nil {
			t.Fatal(err)
		}
		qualified := productWatchSyntheticStore{qualifiedSyntheticGmailSQLCipherStore{Store: store}}
		service := productService{
			packageFamily: productServicePassportTestPackageFamily,
			googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
				return "synthetic-desktop.apps.googleusercontent.com", nil
			}),
			protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
				return qualified, nil
			}),
		}
		if err := service.configureProtectedWorkflows(ctx, runtime, dataRoot); err != nil {
			_ = runtime.Close()
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = runtime.Close(); _ = connector.Close() })
		return runtime, store, connector
	}

	first, firstStore, firstConnector := openProduct(false)
	authenticator, userID, firstSession := enrollProductServicePassportOwner(t, ctx, first)
	call := func(runtime *workbenchRuntime, session, method, route string, payload any) *httptest.ResponseRecorder {
		t.Helper()
		return productServicePassportRequest(t, runtime.api, productServicePassportTestPackageFamily,
			method, route, payload, session, nil)
	}
	if unowned := call(first, "", http.MethodGet, "/api/v1/watch/repository-registry", nil); unowned.Code != http.StatusUnauthorized {
		t.Fatalf("repository registry without current owner session = %d; want 401", unowned.Code)
	}
	firstList := call(first, firstSession, http.MethodGet, "/api/v1/watch/repository-registry", nil)
	if firstList.Code != http.StatusOK {
		t.Fatalf("product-mounted Watch registry = %d %s; want owner-gated empty synthetic repository", firstList.Code, firstList.Body.String())
	}
	baseline := importProductWatchSource(t, first, firstSession, "synthetic-private-a.txt", "SYNTHETIC private A")
	comparison := importProductWatchSource(t, first, firstSession, "synthetic-private-b.txt", "SYNTHETIC private B")
	lineage := call(first, firstSession, http.MethodPut, "/api/v1/sources/"+comparison.ID+"/lineage",
		map[string]any{"predecessor_source_id": baseline.ID})
	if lineage.Code != http.StatusOK {
		t.Fatalf("declare synthetic source lineage = %d %s", lineage.Code, lineage.Body.String())
	}
	registered := call(first, firstSession, http.MethodPost, "/api/v1/watch/repository-registry",
		map[string]any{"label": "Synthetic private watch", "source_id": baseline.ID, "expected_sha256": baseline.SHA256})
	var registration productWatchRegistryResponse
	if registered.Code != http.StatusCreated || json.Unmarshal(registered.Body.Bytes(), &registration) != nil ||
		registration.Watch == nil || !registration.Created || registration.Watch.Revision != 1 {
		t.Fatalf("owner-triggered register = %d %s; want exact version one", registered.Code, registered.Body.String())
	}
	watchID := registration.Watch.ID
	wrongDigest := call(first, firstSession, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/classify",
		map[string]any{"expected_revision": 1, "source_id": comparison.ID, "expected_sha256": strings.Repeat("0", 64)})
	if wrongDigest.Code != http.StatusPreconditionFailed {
		t.Fatalf("changed source with mismatched digest = %d %s; want 412 before registry mutation", wrongDigest.Code, wrongDigest.Body.String())
	}
	changed := call(first, firstSession, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/classify",
		map[string]any{"expected_revision": 1, "source_id": comparison.ID, "expected_sha256": comparison.SHA256})
	var classification productWatchRegistryResponse
	if changed.Code != http.StatusOK || json.Unmarshal(changed.Body.Bytes(), &classification) != nil ||
		classification.Watch == nil || !classification.VersionAdded || classification.Watch.LastClassification != watch.ClassificationChanged ||
		classification.Watch.Revision != 2 || len(classification.Watch.Changes) != 1 {
		t.Fatalf("owner-triggered changed classification = %d %s", changed.Code, changed.Body.String())
	}
	impact := classification.Watch.Changes[0].ImpactReferences
	if impact == nil || impact.Complete || impact.BaselineSourceID != baseline.ID || impact.BaselineSHA256 != baseline.SHA256 ||
		impact.ComparisonSourceID != comparison.ID || impact.ComparisonSHA256 != comparison.SHA256 ||
		len(impact.LineagePath) != 2 || impact.LineagePath[0] != baseline.ID || impact.LineagePath[1] != comparison.ID {
		t.Fatalf("retained changed-pair references = %+v; want exact owner-declared path, visibly incomplete F20 impact", impact)
	}
	for _, response := range []productWatchRegistryResponse{registration, classification} {
		if response.Retention != watch.RegistryRetentionLabel || response.SourceTextIncluded || response.ProviderWritesEnabled {
			t.Fatalf("Watch response elevated synthetic retention or provider authority: %+v", response)
		}
	}
	for _, body := range []string{registered.Body.String(), changed.Body.String()} {
		for _, private := range []string{"SYNTHETIC private", "synthetic-private-a.txt", "synthetic-private-b.txt"} {
			if strings.Contains(body, private) {
				t.Fatalf("repository response disclosed source content or filename: %s", body)
			}
		}
	}
	outboxRepository, err := privatepersonal.NewWatchOutboxRepository(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	if pending, err := outboxRepository.Pending(ctx, 10); err != nil || len(pending) != 0 {
		t.Fatalf("owner-triggered registry classification queued a wake: %v, %+v", err, pending)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, reopenedStore, _ := openProduct(true)
	if staleOwner := call(reopened, firstSession, http.MethodGet, "/api/v1/watch/repository-registry", nil); staleOwner.Code != http.StatusUnauthorized {
		t.Fatalf("prior process owner session after restart = %d; want 401", staleOwner.Code)
	}
	secondSession := startProductServicePassportOwnerSession(t, ctx, reopened, authenticator, userID)
	secondList := call(reopened, secondSession, http.MethodGet, "/api/v1/watch/repository-registry", nil)
	var response productWatchRegistryResponse
	if secondList.Code != http.StatusOK || json.Unmarshal(secondList.Body.Bytes(), &response) != nil ||
		response.Retention != watch.RegistryRetentionLabel || len(response.Watches) != 1 ||
		response.Watches[0].ID != watchID || response.Watches[0].Revision != 2 ||
		response.Watches[0].LastClassification != watch.ClassificationChanged || len(response.Watches[0].Changes) != 1 ||
		response.Watches[0].Changes[0].ImpactReferences == nil || response.Watches[0].Changes[0].ImpactReferences.Complete {
		t.Fatalf("reopened synthetic Watch registry = status %d result %+v; want exact retained changed pair", secondList.Code, response)
	}
	if staleSource := call(reopened, secondSession, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/classify",
		map[string]any{"expected_revision": 2, "source_id": comparison.ID, "expected_sha256": comparison.SHA256}); staleSource.Code != http.StatusNotFound {
		t.Fatalf("replay of source missing from fresh runtime = %d %s; want 404 before idempotent replay", staleSource.Code, staleSource.Body.String())
	}
	if staleRevision := call(reopened, secondSession, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/state",
		map[string]any{"expected_revision": 1, "state": "paused"}); staleRevision.Code != http.StatusConflict {
		t.Fatalf("stale revision state change = %d %s; want 409", staleRevision.Code, staleRevision.Body.String())
	}
	paused := call(reopened, secondSession, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/state",
		map[string]any{"expected_revision": 2, "state": "paused"})
	if paused.Code != http.StatusOK || !strings.Contains(paused.Body.String(), `"state":"paused"`) {
		t.Fatalf("owner-triggered pause = %d %s", paused.Code, paused.Body.String())
	}
	revoked := call(reopened, secondSession, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/state",
		map[string]any{"expected_revision": 3, "state": "revoked"})
	if revoked.Code != http.StatusOK || !strings.Contains(revoked.Body.String(), `"state":"revoked"`) {
		t.Fatalf("owner-triggered revoke = %d %s", revoked.Code, revoked.Body.String())
	}
	reopenedOutbox, err := privatepersonal.NewWatchOutboxRepository(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if pending, err := reopenedOutbox.Pending(ctx, 10); err != nil || len(pending) != 0 {
		t.Fatalf("reopened registry state changes queued a wake: %v, %+v", err, pending)
	}
}

func importProductWatchSource(t *testing.T, runtime *workbenchRuntime, session, filename, body string) evidence.Source {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/sources", strings.NewReader(body))
	request.Header.Set("Content-Type", "text/plain; charset=utf-8")
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("X-BHG-Filename", filename)
	request.Header.Set("X-BHG-Project-ID", "synthetic-watch-project")
	request.Header.Set("X-BHG-Agreement-ID", "synthetic-watch-agreement")
	request.AddCookie(&http.Cookie{Name: serviceOwnerSessionCookieName, Value: session})
	request = request.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(request.Context(),
		verifiedtransport.PackagedBrokerPipeClient{PID: 4242, PackageFamily: productServicePassportTestPackageFamily}))
	response := httptest.NewRecorder()
	runtime.api.ServeHTTP(response, request)
	var source evidence.Source
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &source) != nil || source.ID == "" {
		t.Fatalf("import synthetic Watch source = %d %s", response.Code, response.Body.String())
	}
	return source
}
