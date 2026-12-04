package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/watch"
)

func TestWatchRepositoryRegistryAPIRecordsExactReferencesAndHonorsPauseRevocation(t *testing.T) {
	store := evidence.NewStore()
	baseline, err := store.Import([]byte("SYNTHETIC private body marker A."), "synthetic-private-baseline-name.txt", "text/plain", "Synthetic Contact", "agreement")
	if err != nil {
		t.Fatal(err)
	}
	changed, err := store.Import([]byte("SYNTHETIC private body marker B."), "synthetic-private-changed-name.txt", "text/plain", "Synthetic Contact", "agreement")
	if err != nil {
		t.Fatal(err)
	}
	blockedSource, err := store.Import([]byte("SYNTHETIC private body marker C."), "synthetic-private-blocked-name.txt", "text/plain", "Synthetic Contact", "agreement")
	if err != nil {
		t.Fatal(err)
	}

	repository := &apiSyntheticWatchRepository{checkpoint: watch.RegistryCheckpoint{
		SchemaVersion: watch.RegistryCheckpointVersion, Watches: []watch.RepositoryWatch{},
	}}
	registry, err := watch.OpenRepositoryRegistry(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	qualifier := &apiWatchRepositoryQualifier{qualified: true}
	impactReader := &apiWatchImpactReader{}
	handler := &Handler{evidence: store, ownerActionAuthorizer: continuityLifecycleTestAuthorizer{}}
	mux := http.NewServeMux()
	handler.registerWatchRepositoryRegistryRoutes(mux, registry, qualifier, impactReader)

	register := watchRepositoryAPIRequest(mux, http.MethodPost, "/api/v1/watch/repository-registry",
		fmt.Sprintf(`{"label":"Synthetic agreement","source_id":%q,"expected_sha256":%q}`, baseline.ID, baseline.SHA256))
	if register.Code != http.StatusCreated {
		t.Fatalf("Register() = %d %s, want 201", register.Code, register.Body.String())
	}
	if register.Header().Get("Cache-Control") != "no-store" || register.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("Register() safety headers = Cache-Control %q, X-Content-Type-Options %q; want no-store/nosniff", register.Header().Get("Cache-Control"), register.Header().Get("X-Content-Type-Options"))
	}
	var registered watchRepositoryRegistryResponse
	if err := json.Unmarshal(register.Body.Bytes(), &registered); err != nil || registered.Watch == nil {
		t.Fatalf("decode Register() = (%+v, %v), want a Watch", registered, err)
	}
	if registered.Retention != watch.RegistryRetentionLabel || registered.Watch.Retention != watch.RegistryRetentionLabel ||
		registered.SourceTextIncluded || registered.ProviderWritesEnabled ||
		strings.Contains(register.Body.String(), "SYNTHETIC private body") || strings.Contains(register.Body.String(), "synthetic-private-baseline-name.txt") {
		t.Fatalf("Register() disclosure/record = %s, want synthetic-unqualified retention and no content/name/provider write", register.Body.String())
	}
	watchID := registered.Watch.ID

	classify := watchRepositoryAPIRequest(mux, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/classify",
		fmt.Sprintf(`{"expected_revision":1,"source_id":%q,"expected_sha256":%q}`, changed.ID, changed.SHA256))
	if classify.Code != http.StatusOK {
		t.Fatalf("Classify(changed) = %d %s, want 200", classify.Code, classify.Body.String())
	}
	var changedResponse watchRepositoryRegistryResponse
	if err := json.Unmarshal(classify.Body.Bytes(), &changedResponse); err != nil || changedResponse.Watch == nil {
		t.Fatalf("decode Classify(changed) = (%+v, %v), want Watch", changedResponse, err)
	}
	if !changedResponse.VersionAdded || changedResponse.Watch.LastClassification != watch.ClassificationChanged || len(changedResponse.Watch.Changes) != 1 || impactReader.calls != 1 {
		t.Fatalf("Classify(changed) state=%+v reader calls=%d; want one exact changed version and impact read", changedResponse.Watch, impactReader.calls)
	}
	impact := changedResponse.Watch.Changes[0].ImpactReferences
	if impact == nil || impact.ComparisonSourceID != changed.ID || impact.ComparisonSHA256 != changed.SHA256 ||
		len(impact.Assertions) != 2 || len(impact.Operations) != 1 || impact.Operations[0].OperationID != "op_synthetic_draft" {
		t.Fatalf("retained changed-impact references = %+v; want exact source/assertion/operation references", impact)
	}
	for _, forbidden := range []string{"SYNTHETIC private body", "synthetic-private-changed-name.txt", "Synthetic Contact"} {
		if strings.Contains(classify.Body.String(), forbidden) {
			t.Errorf("Classify(changed) leaked %q: %s", forbidden, classify.Body.String())
		}
	}

	pause := watchRepositoryAPIRequest(mux, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/state", `{"expected_revision":2,"state":"paused"}`)
	if pause.Code != http.StatusOK || !strings.Contains(pause.Body.String(), `"state":"paused"`) {
		t.Fatalf("Pause() = %d %s, want persisted paused state", pause.Code, pause.Body.String())
	}
	pausedClassify := watchRepositoryAPIRequest(mux, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/classify",
		fmt.Sprintf(`{"expected_revision":3,"source_id":%q,"expected_sha256":%q}`, blockedSource.ID, blockedSource.SHA256))
	if pausedClassify.Code != http.StatusConflict || impactReader.calls != 1 {
		t.Fatalf("Classify(paused) = %d %s, impact reads=%d; want 409 before another impact read", pausedClassify.Code, pausedClassify.Body.String(), impactReader.calls)
	}
	var pausedState watchRepositoryRegistryResponse
	listPaused := watchRepositoryAPIRequest(mux, http.MethodGet, "/api/v1/watch/repository-registry", "")
	if listPaused.Code != http.StatusOK || json.Unmarshal(listPaused.Body.Bytes(), &pausedState) != nil ||
		len(pausedState.Watches) != 1 || pausedState.Watches[0].Revision != 3 || pausedState.Watches[0].CurrentVersion != 2 {
		t.Fatalf("List(after denied paused classify) = %d %s; want unchanged revision 3 and source version 2", listPaused.Code, listPaused.Body.String())
	}

	resume := watchRepositoryAPIRequest(mux, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/state", `{"expected_revision":3,"state":"active"}`)
	if resume.Code != http.StatusOK {
		t.Fatalf("Resume() = %d %s, want 200", resume.Code, resume.Body.String())
	}
	revoke := watchRepositoryAPIRequest(mux, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/state", `{"expected_revision":4,"state":"revoked"}`)
	if revoke.Code != http.StatusOK || !strings.Contains(revoke.Body.String(), `"state":"revoked"`) {
		t.Fatalf("Revoke() = %d %s, want persisted revoked state", revoke.Code, revoke.Body.String())
	}
	revokedClassify := watchRepositoryAPIRequest(mux, http.MethodPost, "/api/v1/watch/repository-registry/"+watchID+"/classify",
		fmt.Sprintf(`{"expected_revision":5,"source_id":%q,"expected_sha256":%q}`, blockedSource.ID, blockedSource.SHA256))
	if revokedClassify.Code != http.StatusConflict || impactReader.calls != 1 {
		t.Fatalf("Classify(revoked) = %d %s, impact reads=%d; want 409 before impact read", revokedClassify.Code, revokedClassify.Body.String(), impactReader.calls)
	}
	list := watchRepositoryAPIRequest(mux, http.MethodGet, "/api/v1/watch/repository-registry", "")
	var listed watchRepositoryRegistryResponse
	if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &listed) != nil || len(listed.Watches) != 1 ||
		listed.Watches[0].State != watch.StateRevoked || listed.Watches[0].Changes[0].ImpactReferences.Operations[0].OperationID != "op_synthetic_draft" {
		t.Fatalf("List(after revoke) = %d %s; want one revoked record with its exact impact references", list.Code, list.Body.String())
	}
}

func TestWatchRepositoryRegistryAPIFailsClosedWithoutQualifiedPersistence(t *testing.T) {
	t.Run("missing dependencies", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: continuityLifecycleTestAuthorizer{}}
		mux := http.NewServeMux()
		handler.registerWatchRepositoryRegistryRoutes(mux, nil, nil, nil)
		response := watchRepositoryAPIRequest(mux, http.MethodGet, "/api/v1/watch/repository-registry", "")
		if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "has not passed its required qualification") {
			t.Fatalf("GET without dependencies = %d %s; want closed 503", response.Code, response.Body.String())
		}
	})

	t.Run("unqualified store", func(t *testing.T) {
		repository := &apiSyntheticWatchRepository{checkpoint: watch.RegistryCheckpoint{SchemaVersion: watch.RegistryCheckpointVersion, Watches: []watch.RepositoryWatch{}}}
		registry, err := watch.OpenRepositoryRegistry(context.Background(), repository)
		if err != nil {
			t.Fatal(err)
		}
		repository.resetCounters()
		qualifier := &apiWatchRepositoryQualifier{qualified: false}
		handler := &Handler{ownerActionAuthorizer: continuityLifecycleTestAuthorizer{}}
		mux := http.NewServeMux()
		handler.registerWatchRepositoryRegistryRoutes(mux, registry, qualifier, &apiWatchImpactReader{})
		response := watchRepositoryAPIRequest(mux, http.MethodGet, "/api/v1/watch/repository-registry", "")
		if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "has not passed its required qualification") {
			t.Fatalf("GET with unqualified store = %d %s; want closed 503", response.Code, response.Body.String())
		}
		if repository.loads != 0 || repository.writes != 0 {
			t.Fatalf("unqualified request touched repository: loads=%d writes=%d, want neither", repository.loads, repository.writes)
		}
	})

	t.Run("missing impact reader", func(t *testing.T) {
		store := evidence.NewStore()
		baseline, err := store.Import([]byte("SYNTHETIC baseline."), "synthetic-baseline.txt", "text/plain", "", "")
		if err != nil {
			t.Fatal(err)
		}
		changed, err := store.Import([]byte("SYNTHETIC changed."), "synthetic-changed.txt", "text/plain", "", "")
		if err != nil {
			t.Fatal(err)
		}
		repository := &apiSyntheticWatchRepository{checkpoint: watch.RegistryCheckpoint{SchemaVersion: watch.RegistryCheckpointVersion, Watches: []watch.RepositoryWatch{}}}
		registry, err := watch.OpenRepositoryRegistry(context.Background(), repository)
		if err != nil {
			t.Fatal(err)
		}
		handler := &Handler{evidence: store, ownerActionAuthorizer: continuityLifecycleTestAuthorizer{}}
		mux := http.NewServeMux()
		handler.registerWatchRepositoryRegistryRoutes(mux, registry, &apiWatchRepositoryQualifier{qualified: true}, nil)
		register := watchRepositoryAPIRequest(mux, http.MethodPost, "/api/v1/watch/repository-registry",
			fmt.Sprintf(`{"label":"Synthetic no impact reader","source_id":%q,"expected_sha256":%q}`, baseline.ID, baseline.SHA256))
		var registered watchRepositoryRegistryResponse
		if register.Code != http.StatusCreated || json.Unmarshal(register.Body.Bytes(), &registered) != nil || registered.Watch == nil {
			t.Fatalf("Register() = %d %s; want 201 Watch", register.Code, register.Body.String())
		}
		classify := watchRepositoryAPIRequest(mux, http.MethodPost, "/api/v1/watch/repository-registry/"+registered.Watch.ID+"/classify",
			fmt.Sprintf(`{"expected_revision":1,"source_id":%q,"expected_sha256":%q}`, changed.ID, changed.SHA256))
		if classify.Code != http.StatusServiceUnavailable || !strings.Contains(classify.Body.String(), "exact F20 source-impact reader is unavailable") {
			t.Fatalf("Classify(no impact reader) = %d %s; want fail-closed 503", classify.Code, classify.Body.String())
		}
		current, err := registry.Get(context.Background(), registered.Watch.ID)
		if err != nil || current.Revision != 1 || current.CurrentVersion != 1 || len(current.Changes) != 0 {
			t.Fatalf("Watch after missing impact reader = (%+v,%v); want unchanged baseline", current, err)
		}
	})
}

func TestWatchRepositoryRegistryAPIRequiresOwnerBeforePersistenceOrImpactReads(t *testing.T) {
	repository := &apiSyntheticWatchRepository{checkpoint: watch.RegistryCheckpoint{SchemaVersion: watch.RegistryCheckpointVersion, Watches: []watch.RepositoryWatch{}}}
	registry, err := watch.OpenRepositoryRegistry(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	repository.resetCounters()
	// The fake status allows this unit test to exercise the handler contract.
	// Its backing repository is synthetic, and each returned record keeps the
	// explicit unqualified retention label; this is not F13 qualification evidence.
	qualifier := &apiWatchRepositoryQualifier{qualified: true}
	impactReader := &apiWatchImpactReader{}
	owner := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), err: errors.New("synthetic owner denial")}
	handler := &Handler{ownerActionAuthorizer: owner}
	mux := http.NewServeMux()
	handler.registerWatchRepositoryRegistryRoutes(mux, registry, qualifier, impactReader)
	response := watchRepositoryAPIRequest(mux, http.MethodGet, "/api/v1/watch/repository-registry", "")
	if response.Code != http.StatusConflict || owner.calls != 1 || qualifier.calls != 0 || repository.loads != 0 || repository.writes != 0 || impactReader.calls != 0 {
		t.Fatalf("unauthorized registry read = status %d owner=%d qualifier=%d repo=(%d,%d) impact=%d; want owner denial before every data dependency", response.Code, owner.calls, qualifier.calls, repository.loads, repository.writes, impactReader.calls)
	}
}

func TestWatchRepositoryRegistryAPIRejectsMisboundImpactWithoutMutation(t *testing.T) {
	store := evidence.NewStore()
	baseline, err := store.Import([]byte("SYNTHETIC baseline."), "synthetic-baseline.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	changed, err := store.Import([]byte("SYNTHETIC changed."), "synthetic-changed.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	repository := &apiSyntheticWatchRepository{checkpoint: watch.RegistryCheckpoint{SchemaVersion: watch.RegistryCheckpointVersion, Watches: []watch.RepositoryWatch{}}}
	registry, err := watch.OpenRepositoryRegistry(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	handler := &Handler{evidence: store, ownerActionAuthorizer: continuityLifecycleTestAuthorizer{}}
	mux := http.NewServeMux()
	impactReader := &apiWatchImpactReader{misbindComparison: true}
	handler.registerWatchRepositoryRegistryRoutes(mux, registry, &apiWatchRepositoryQualifier{qualified: true}, impactReader)
	register := watchRepositoryAPIRequest(mux, http.MethodPost, "/api/v1/watch/repository-registry",
		fmt.Sprintf(`{"label":"Synthetic mismatch","source_id":%q,"expected_sha256":%q}`, baseline.ID, baseline.SHA256))
	var registered watchRepositoryRegistryResponse
	if register.Code != http.StatusCreated || json.Unmarshal(register.Body.Bytes(), &registered) != nil || registered.Watch == nil {
		t.Fatalf("Register() = %d %s; want 201 Watch", register.Code, register.Body.String())
	}
	classify := watchRepositoryAPIRequest(mux, http.MethodPost, "/api/v1/watch/repository-registry/"+registered.Watch.ID+"/classify",
		fmt.Sprintf(`{"expected_revision":1,"source_id":%q,"expected_sha256":%q}`, changed.ID, changed.SHA256))
	if classify.Code != http.StatusConflict || impactReader.calls != 1 {
		t.Fatalf("Classify(misbound impact) = %d %s calls=%d; want conflict after one exact impact read", classify.Code, classify.Body.String(), impactReader.calls)
	}
	current, err := registry.Get(context.Background(), registered.Watch.ID)
	if err != nil || current.Revision != 1 || current.CurrentVersion != 1 || len(current.Changes) != 0 {
		t.Fatalf("Watch after misbound impact = (%+v,%v); want unchanged baseline", current, err)
	}
}

type apiWatchRepositoryQualifier struct {
	qualified bool
	err       error
	calls     int
	registry  *watch.RepositoryRegistry
}

func (q *apiWatchRepositoryQualifier) WatchRepositoryPersistenceQualified(_ context.Context, registry *watch.RepositoryRegistry) (bool, error) {
	q.calls++
	q.registry = registry
	return q.qualified, q.err
}

type apiWatchImpactReader struct {
	calls             int
	err               error
	misbindComparison bool
}

func (reader *apiWatchImpactReader) ReadWatchImpactReferences(_ context.Context, baseline, comparison watch.SnapshotRef) (watch.SourceImpactReferences, error) {
	reader.calls++
	if reader.err != nil {
		return watch.SourceImpactReferences{}, reader.err
	}
	impact := apiWatchImpactReferences(baseline, comparison)
	if reader.misbindComparison {
		impact.ComparisonSHA256 = strings.Repeat("f", 64)
	}
	return impact, nil
}

func apiWatchImpactReferences(baseline, comparison watch.SnapshotRef) watch.SourceImpactReferences {
	return watch.SourceImpactReferences{
		BaselineSourceID: baseline.SourceID, BaselineSHA256: baseline.SHA256,
		ComparisonSourceID: comparison.SourceID, ComparisonSHA256: comparison.SHA256,
		LineagePath: []string{baseline.SourceID, comparison.SourceID}, Complete: true,
		Assertions: []watch.ImpactAssertionReference{
			{AssertionID: "ast_synthetic_original", Version: 1, SourceID: baseline.SourceID, SourceSHA256: baseline.SHA256, Path: []string{baseline.SourceID}, QuoteStatus: "unique", PotentiallyAffected: true},
			{AssertionID: "ast_synthetic_amended", Version: 2, SourceID: comparison.SourceID, SourceSHA256: comparison.SHA256, Path: []string{baseline.SourceID, comparison.SourceID}, QuoteStatus: "not_compared", PotentiallyAffected: true},
		},
		Operations: []watch.ImpactOperationReference{{
			OperationID: "op_synthetic_draft", AuthorizationStatus: "revoked", ExecutionStatus: "blocked",
			Evidence: []watch.ImpactOperationEvidenceReference{{
				AssertionID: "ast_synthetic_original", Version: 1, CurrentVersion: 1,
				CurrentVersionMatch: true, CurrentSourceMatch: true,
				SourceID: baseline.SourceID, SourceSHA256: baseline.SHA256,
			}},
		}},
	}
}

type apiSyntheticWatchRepository struct {
	mu         sync.Mutex
	checkpoint watch.RegistryCheckpoint
	loads      int
	writes     int
}

func (repository *apiSyntheticWatchRepository) Load(context.Context) (watch.RegistryCheckpoint, error) {
	repository.mu.Lock()
	defer repository.mu.Unlock()
	repository.loads++
	return repository.checkpoint, nil
}

func (repository *apiSyntheticWatchRepository) CompareAndSwap(_ context.Context, expected uint64, next watch.RegistryCheckpoint) error {
	repository.mu.Lock()
	defer repository.mu.Unlock()
	if repository.checkpoint.Revision != expected {
		return errors.New("synthetic Watch CAS conflict")
	}
	repository.writes++
	repository.checkpoint = next
	return nil
}

func (repository *apiSyntheticWatchRepository) resetCounters() {
	repository.mu.Lock()
	defer repository.mu.Unlock()
	repository.loads = 0
	repository.writes = 0
}

func watchRepositoryAPIRequest(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	return response
}
