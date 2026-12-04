package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const syntheticContinuityTestStoreID = "pp-00000000000000000000000000000001"

func TestSyntheticContinuityRepositoryAPIReturnsExactOwnerBoundary409WithoutMutation(t *testing.T) {
	state := &syntheticContinuityState{storeID: syntheticContinuityTestStoreID}
	_, repository := state.openAdapter(t)
	mux := http.NewServeMux()
	registerAPIRoutes(mux, &Handler{continuityRepository: repository})

	read := continuityAPICall(mux, http.MethodGet, "/api/v1/continuity/items", "", "")
	const expected = "sensitive owner actions are unavailable until same-user process isolation and OS-backed user verification are qualified"
	var body map[string]string
	if read.Code != http.StatusConflict || json.Unmarshal(read.Body.Bytes(), &body) != nil || body["error"] != expected {
		t.Fatalf("unqualified GET /api/v1/continuity/items = %d body %s; want exact fail-closed 409", read.Code, read.Body.String())
	}

	create := continuityAPICall(mux, http.MethodPost, "/api/v1/continuity/items", continuityItemsETag(state.storeID, 0), `{"kind":"note","title":"Synthetic only","body":"Fabricated test text."}`)
	if create.Code != http.StatusConflict {
		t.Fatalf("unqualified POST /api/v1/continuity/items = %d body %s; want owner-boundary 409", create.Code, create.Body.String())
	}
	if snapshot := state.snapshot(); snapshot.Revision != 0 || len(snapshot.Items) != 0 {
		t.Fatalf("repository after unqualified reads/writes = %d items at revision %d; want unchanged synthetic empty revision 0", len(snapshot.Items), snapshot.Revision)
	}
}

func TestSyntheticContinuityRepositoryAPIClosesReopensListsCorrectsAndForgets(t *testing.T) {
	state := &syntheticContinuityState{storeID: syntheticContinuityTestStoreID}
	input := syntheticSourceLinkedContinuityInput(t)
	encodedInput, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("json.Marshal(synthetic source-linked input) error = %v", err)
	}
	firstStore, first := state.openAdapter(t)
	firstMux := newSyntheticContinuityAPIMux(first)

	initial := continuityAPICall(firstMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	if initial.Code != http.StatusOK || initial.Header().Get("ETag") != continuityItemsETag(state.storeID, 0) {
		t.Fatalf("GET initial synthetic repository = %d ETag %q body %s; want empty revision 0", initial.Code, initial.Header().Get("ETag"), initial.Body.String())
	}
	withoutPrecondition := continuityAPICall(firstMux, http.MethodPost, "/api/v1/continuity/items", "", string(encodedInput))
	if withoutPrecondition.Code != http.StatusPreconditionRequired || state.snapshot().Revision != 0 || len(state.snapshot().Items) != 0 {
		t.Fatalf("POST without If-Match = %d body %s; want 428 and unchanged empty repository", withoutPrecondition.Code, withoutPrecondition.Body.String())
	}
	createdResponse := continuityAPICall(firstMux, http.MethodPost, "/api/v1/continuity/items", initial.Header().Get("ETag"), string(encodedInput))
	if createdResponse.Code != http.StatusCreated || createdResponse.Header().Get("ETag") != continuityItemsETag(state.storeID, 1) {
		t.Fatalf("POST synthetic create = %d ETag %q body %s; want revision 1", createdResponse.Code, createdResponse.Header().Get("ETag"), createdResponse.Body.String())
	}
	var created agentcontext.ContinuityItem
	if err := json.Unmarshal(createdResponse.Body.Bytes(), &created); err != nil || created.ID == "" || !sameSyntheticContinuityInput(created, input) {
		t.Fatalf("decode created item = %+v, error %v; want the exact reviewed synthetic source passage", created, err)
	}
	wrongStore := continuityAPICall(firstMux, http.MethodPost, "/api/v1/continuity/items", continuityItemsETag("pp-00000000000000000000000000000002", 1), string(encodedInput))
	if snapshot := state.snapshot(); wrongStore.Code != http.StatusPreconditionFailed || snapshot.Revision != 1 || len(snapshot.Items) != 1 {
		t.Fatalf("POST with wrong store ID = %d body %s; want 412 and unchanged repository", wrongStore.Code, wrongStore.Body.String())
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first synthetic repository adapter: %v", err)
	}

	reopenedStore, reopened := state.openAdapter(t)
	defer reopenedStore.Close()
	reopenedMux := newSyntheticContinuityAPIMux(reopened)
	listed := continuityAPICall(reopenedMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	if listed.Code != http.StatusOK || listed.Header().Get("ETag") != continuityItemsETag(state.storeID, 1) {
		t.Fatalf("GET after synthetic close/reopen = %d ETag %q body %s; want persisted item at revision 1", listed.Code, listed.Header().Get("ETag"), listed.Body.String())
	}
	var listedItems continuityItemsResponse
	if err := json.Unmarshal(listed.Body.Bytes(), &listedItems); err != nil || len(listedItems.Items) != 1 || listedItems.Items[0].ID != created.ID ||
		listedItems.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		listedItems.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || listedItems.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("decode list after reopen = %+v, error %v; want the created item and explicit unqualified-candidate metadata", listedItems, err)
	}
	staleCorrection := continuityAPICall(reopenedMux, http.MethodPost, "/api/v1/continuity/items/"+created.ID+"/correction", initial.Header().Get("ETag"), `{"expected_version":1,"confirm_exact_version":true,"title":"Stale","body":"Must not be written."}`)
	if staleCorrection.Code != http.StatusPreconditionFailed || state.snapshot().Revision != 1 {
		t.Fatalf("correction with pre-reopen ETag = %d body %s; want stale 412 and revision 1", staleCorrection.Code, staleCorrection.Body.String())
	}

	correctionBody := `{"expected_version":1,"confirm_exact_version":true,"title":"SYNTHETIC_CORRECTED_TITLE","body":"SYNTHETIC_CORRECTED_BODY: the revised plan uses the later fabricated date."}`
	corrected := continuityAPICall(reopenedMux, http.MethodPost, "/api/v1/continuity/items/"+created.ID+"/correction", listed.Header().Get("ETag"), correctionBody)
	if corrected.Code != http.StatusOK || corrected.Header().Get("ETag") != continuityItemsETag(state.storeID, 2) {
		t.Fatalf("synthetic correction = %d ETag %q body %s; want revision 2", corrected.Code, corrected.Header().Get("ETag"), corrected.Body.String())
	}
	var correction continuityCorrectionResponse
	if err := json.Unmarshal(corrected.Body.Bytes(), &correction); err != nil || correction.Current.Number != 2 ||
		correction.Retention != agentcontext.ContinuityRetentionPersistentCandidate || correction.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate ||
		correction.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("decode synthetic correction = %+v, error %v; want version 2 and unqualified-candidate labels", correction, err)
	}
	if correction.Current.Title != "SYNTHETIC_CORRECTED_TITLE" || correction.Current.Body != "SYNTHETIC_CORRECTED_BODY: the revised plan uses the later fabricated date." ||
		correction.Current.Provenance == nil || correction.Current.Provenance.ReviewState != "owner_corrected" ||
		correction.Current.Provenance.SourceID != input.Provenance.SourceID || correction.Current.Provenance.QuoteSHA256 != input.Provenance.QuoteSHA256 {
		t.Fatalf("corrected synthetic version = %+v; want updated wording with retained source citation", correction.Current)
	}
	if strings.Contains(corrected.Body.String(), input.Body) {
		t.Errorf("correction response leaked prior version content: %s", corrected.Body.String())
	}
	correctedRead := continuityAPICall(reopenedMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var correctedItems continuityItemsResponse
	if correctedRead.Code != http.StatusOK || correctedRead.Header().Get("ETag") != continuityItemsETag(state.storeID, 2) ||
		json.Unmarshal(correctedRead.Body.Bytes(), &correctedItems) != nil || len(correctedItems.Items) != 1 || len(correctedItems.Items[0].Versions) != 2 {
		t.Fatalf("GET after correction = %d ETag %q body %s; want both synthetic versions at revision 2", correctedRead.Code, correctedRead.Header().Get("ETag"), correctedRead.Body.String())
	}
	versions := correctedItems.Items[0].Versions
	if versions[0].Title != input.Title || versions[0].Body != input.Body || versions[0].Provenance == nil || *versions[0].Provenance != *input.Provenance ||
		versions[1].Title != correction.Current.Title || versions[1].Body != correction.Current.Body || versions[1].Provenance == nil ||
		versions[1].Provenance.SourceSHA256 != input.Provenance.SourceSHA256 || versions[1].Provenance.MessageSHA256 != input.Provenance.MessageSHA256 ||
		versions[1].Provenance.QuoteSHA256 != input.Provenance.QuoteSHA256 || versions[1].Provenance.ReviewState != "owner_corrected" {
		t.Fatalf("correction history = %+v; want original passage preserved and corrected wording/citation read back", versions)
	}

	forgetBody := `{"expected_version":2,"confirm_exact_item":true}`
	forgotten := continuityAPICall(reopenedMux, http.MethodPost, "/api/v1/continuity/items/"+created.ID+"/forget", correctedRead.Header().Get("ETag"), forgetBody)
	if forgotten.Code != http.StatusOK || forgotten.Header().Get("ETag") != continuityItemsETag(state.storeID, 3) {
		t.Fatalf("synthetic forget = %d ETag %q body %s; want revision 3", forgotten.Code, forgotten.Header().Get("ETag"), forgotten.Body.String())
	}
	var outcome agentcontext.ContinuityForgetOutcome
	if err := json.Unmarshal(forgotten.Body.Bytes(), &outcome); err != nil || !outcome.Removed || !outcome.AbsentFromStore ||
		outcome.Revision != 3 || outcome.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		outcome.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || outcome.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("decode synthetic forget = %+v, error %v; want current-store absence with erasure disclaimer", outcome, err)
	}
	for _, prior := range []string{input.Title, input.Body, input.Provenance.SourceRef, input.Provenance.MessageRef, input.Provenance.QuoteSHA256, correction.Current.Title, correction.Current.Body} {
		if strings.Contains(forgotten.Body.String(), prior) {
			t.Errorf("forget response leaked content %q: %s", prior, forgotten.Body.String())
		}
	}
	final := continuityAPICall(reopenedMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	if final.Code != http.StatusOK || final.Header().Get("ETag") != continuityItemsETag(state.storeID, 3) || !strings.Contains(final.Body.String(), `"items":[]`) {
		t.Fatalf("GET after synthetic forget = %d ETag %q body %s; want empty revision 3", final.Code, final.Header().Get("ETag"), final.Body.String())
	}
}

func TestSyntheticContinuityRepositoryAPIFailsClosedWithoutMemoryFallback(t *testing.T) {
	state := &syntheticContinuityState{storeID: syntheticContinuityTestStoreID}
	store, repository := state.openAdapter(t)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	memory := agentcontext.NewContinuityStore()
	if _, err := memory.Create(agentcontext.ContinuityInput{Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{Title: "Memory fallback", Body: "Must not be served."}}); err != nil {
		t.Fatal(err)
	}
	handler := &Handler{continuity: memory, continuityRepository: repository}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/continuity/items", handler.listContinuityItems)
	response := continuityAPICall(mux, http.MethodGet, "/api/v1/continuity/items", "", "")
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "Memory fallback") {
		t.Fatalf("GET with unavailable configured repository = %d body %s; want 503 with no process-memory fallback", response.Code, response.Body.String())
	}
}

func TestSyntheticContinuityRepositoryAPIFailsClosedForMissingOrCorruptState(t *testing.T) {
	for _, test := range []struct {
		name  string
		state *syntheticContinuityState
	}{
		{name: "missing store identity", state: &syntheticContinuityState{store: agentcontext.NewContinuityStore()}},
		{name: "corrupt store snapshot", state: &syntheticContinuityState{storeID: syntheticContinuityTestStoreID, store: agentcontext.NewContinuityStore(), snapshotErr: agentcontext.ErrContinuityRepositoryCorrupt}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, repository := test.state.openAdapter(t)
			handler := &Handler{continuityRepository: repository}
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/v1/continuity/items", handler.listContinuityItems)
			response := continuityAPICall(mux, http.MethodGet, "/api/v1/continuity/items", "", "")
			if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), `"items":[]`) {
				t.Fatalf("GET invalid repository state = %d body %s; want 503 without an empty-store fallback", response.Code, response.Body.String())
			}
		})
	}
}

func newSyntheticContinuityAPIMux(repository agentcontext.ContinuityRepository) *http.ServeMux {
	// This test-only authorizer lets the route contract exercise the shared protected API.
	// It is a fixture, not a production authentication implementation or bypass.
	return newSyntheticContinuityOwnerAPIMux(repository, continuityLifecycleTestAuthorizer{})
}

func continuityAPICall(mux *http.ServeMux, method, path, ifMatch, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if ifMatch != "" {
		request.Header.Set("If-Match", ifMatch)
	}
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	return response
}

type syntheticContinuityState struct {
	mu          sync.Mutex
	storeID     string
	store       *agentcontext.ContinuityStore
	snapshotErr error
}

func (s *syntheticContinuityState) openAdapter(t *testing.T) (*syntheticPrivatePersonalStore, agentcontext.ContinuityRepository) {
	t.Helper()
	s.mu.Lock()
	if s.store == nil {
		s.store = agentcontext.NewContinuityStore()
	}
	s.mu.Unlock()
	store := &syntheticPrivatePersonalStore{Store: nil, state: s}
	adapter, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(store)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter() error = %v", err)
	}
	return store, adapter
}

func (s *syntheticContinuityState) snapshot() privatepersonal.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, revision, err := s.store.Snapshot()
	if err != nil {
		panic(err)
	}
	return privatepersonal.Snapshot{StoreID: s.storeID, Revision: revision, Items: items}
}

type syntheticPrivatePersonalStore struct {
	privatepersonal.Store
	state  *syntheticContinuityState
	closed bool
}

func (s *syntheticPrivatePersonalStore) Snapshot(ctx context.Context) (privatepersonal.Snapshot, error) {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if err := s.ensureOpen(ctx); err != nil {
		return privatepersonal.Snapshot{}, err
	}
	if s.state.snapshotErr != nil {
		return privatepersonal.Snapshot{}, s.state.snapshotErr
	}
	items, revision, err := s.state.store.Snapshot()
	if err != nil {
		return privatepersonal.Snapshot{}, err
	}
	return privatepersonal.Snapshot{StoreID: s.state.storeID, Revision: revision, Items: items}, nil
}

func (s *syntheticPrivatePersonalStore) CreateBound(ctx context.Context, expectedStoreID string, expectedRevision uint64, input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if err := s.checkSnapshot(ctx, expectedStoreID, expectedRevision); err != nil {
		_, revision, snapshotErr := s.state.store.Snapshot()
		if snapshotErr != nil {
			return agentcontext.ContinuityItem{}, 0, snapshotErr
		}
		return agentcontext.ContinuityItem{}, revision, err
	}
	item, err := s.state.store.Create(input)
	_, revision, snapshotErr := s.state.store.Snapshot()
	if snapshotErr != nil {
		return agentcontext.ContinuityItem{}, 0, snapshotErr
	}
	return item, revision, err
}

func (s *syntheticPrivatePersonalStore) Revise(ctx context.Context, expectedStoreID string, expectedRevision uint64, itemID string, input agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if err := s.checkSnapshot(ctx, expectedStoreID, expectedRevision); err != nil {
		_, revision, snapshotErr := s.state.store.Snapshot()
		if snapshotErr != nil {
			return agentcontext.ContinuityItem{}, 0, snapshotErr
		}
		return agentcontext.ContinuityItem{}, revision, err
	}
	item, err := s.state.store.Revise(itemID, input)
	_, revision, snapshotErr := s.state.store.Snapshot()
	if snapshotErr != nil {
		return agentcontext.ContinuityItem{}, 0, snapshotErr
	}
	return item, revision, err
}

func (s *syntheticPrivatePersonalStore) Forget(ctx context.Context, expectedStoreID string, expectedRevision uint64, itemID string, expectedVersion int) (privatepersonal.ForgetResult, error) {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if err := s.checkSnapshot(ctx, expectedStoreID, expectedRevision); err != nil {
		return privatepersonal.ForgetResult{}, err
	}
	outcome, err := s.state.store.Forget(itemID, s.state.store.SessionID(), expectedRevision, expectedVersion, true)
	if err != nil {
		return privatepersonal.ForgetResult{}, err
	}
	return privatepersonal.ForgetResult{
		ItemID: outcome.ItemID, Removed: outcome.Removed, AbsentFromStore: outcome.AbsentFromStore, Revision: outcome.Revision,
		RemainingItems: outcome.RemainingItems, Retention: agentcontext.ContinuityRetentionPersistentCandidate,
		Recovery: agentcontext.ContinuityRecoveryPersistentCandidate, Vault: agentcontext.ContinuityVaultUnqualified, Erasure: agentcontext.ContinuityForgetErasure,
	}, nil
}

func (s *syntheticPrivatePersonalStore) Close() error {
	s.closed = true
	return nil
}

func (s *syntheticPrivatePersonalStore) ensureOpen(ctx context.Context) error {
	if s == nil || s.state == nil || s.closed || ctx == nil {
		return agentcontext.ErrContinuityRepositoryUnavailable
	}
	return ctx.Err()
}

func (s *syntheticPrivatePersonalStore) checkSnapshot(ctx context.Context, expectedStoreID string, expectedRevision uint64) error {
	if err := s.ensureOpen(ctx); err != nil {
		return err
	}
	if expectedStoreID != s.state.storeID {
		return agentcontext.ErrContinuityStoreMismatch
	}
	_, revision, err := s.state.store.Snapshot()
	if err != nil {
		return err
	}
	if expectedRevision != revision {
		return agentcontext.ErrContinuityStale
	}
	return nil
}

var _ agentcontext.ContinuityRepository = (*privatepersonal.ContinuityRepositoryAdapter)(nil)
var _ privatepersonal.Store = (*syntheticPrivatePersonalStore)(nil)
