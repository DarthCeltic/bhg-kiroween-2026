package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestContinuityLifecycleRoutesCorrectAndForgetWithCurrentReadback(t *testing.T) {
	store := agentcontext.NewContinuityStore()
	item, err := store.Create(agentcontext.ContinuityInput{Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{
		Title: "PRIVATE-ORIGINAL-TITLE", Body: "PRIVATE-ORIGINAL-BODY",
	}})
	if err != nil {
		t.Fatalf("ContinuityStore.Create() error = %v, want nil", err)
	}
	_, revision := continuityLifecycleSnapshotForTest(t, store)
	mux := newContinuityLifecycleMux(store, continuityLifecycleTestAuthorizer{})
	initialETag := continuityItemsETag(store.SessionID(), revision)

	correctionBody := `{"expected_version":1,"confirm_exact_version":true,"title":"PRIVATE-CORRECTED-TITLE","body":"PRIVATE-CORRECTED-BODY"}`
	corrected := continuityLifecycleRequest(mux, http.MethodPost, "/api/v1/continuity/items/"+item.ID+"/correction", initialETag, correctionBody)
	if corrected.Code != http.StatusOK || corrected.Header().Get("ETag") != continuityItemsETag(store.SessionID(), revision+1) {
		t.Fatalf("correction response = status %d ETag %q body %s; want 200, revision %d, and current version only", corrected.Code, corrected.Header().Get("ETag"), corrected.Body.String(), revision+1)
	}
	var correction continuityCorrectionResponse
	if err := json.Unmarshal(corrected.Body.Bytes(), &correction); err != nil {
		t.Fatalf("json.Unmarshal(correction response) error = %v, want nil", err)
	}
	if correction.ItemID != item.ID || correction.Current.Number != 2 || correction.Current.Title != "PRIVATE-CORRECTED-TITLE" || correction.Current.Body != "PRIVATE-CORRECTED-BODY" ||
		correction.Revision != revision+1 || correction.Retention != agentcontext.ContinuityRetentionSessionOnly || correction.Recovery != agentcontext.ContinuityRecoverySessionOnly || correction.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("correction response = %#v, want current version 2 with process-session retention and no restart recovery", correction)
	}
	if strings.Contains(corrected.Body.String(), "PRIVATE-ORIGINAL-") {
		t.Errorf("correction response leaked older version content: %s", corrected.Body.String())
	}

	replayedCorrection := continuityLifecycleRequest(mux, http.MethodPost, "/api/v1/continuity/items/"+item.ID+"/correction", initialETag, correctionBody)
	if replayedCorrection.Code != http.StatusPreconditionFailed || strings.Contains(replayedCorrection.Body.String(), "PRIVATE-") {
		t.Errorf("replayed correction response = status %d body %s; want content-free 412", replayedCorrection.Code, replayedCorrection.Body.String())
	}

	forgetBody := `{"expected_version":2,"confirm_exact_item":true}`
	forgetETag := corrected.Header().Get("ETag")
	forgotten := continuityLifecycleRequest(mux, http.MethodPost, "/api/v1/continuity/items/"+item.ID+"/forget", forgetETag, forgetBody)
	if forgotten.Code != http.StatusOK || forgotten.Header().Get("ETag") != continuityItemsETag(store.SessionID(), revision+2) {
		t.Fatalf("forget response = status %d ETag %q body %s; want 200 and revision %d", forgotten.Code, forgotten.Header().Get("ETag"), forgotten.Body.String(), revision+2)
	}
	var outcome agentcontext.ContinuityForgetOutcome
	if err := json.Unmarshal(forgotten.Body.Bytes(), &outcome); err != nil {
		t.Fatalf("json.Unmarshal(forget response) error = %v, want nil", err)
	}
	if !outcome.Removed || !outcome.AbsentFromStore || outcome.Revision != revision+2 || outcome.RemainingItems != 0 ||
		outcome.Retention != agentcontext.ContinuityRetentionSessionOnly || outcome.Recovery != agentcontext.ContinuityRecoverySessionOnly || outcome.Vault != agentcontext.ContinuityVaultUnqualified || outcome.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("forget response = %#v, want current-session absence with explicit non-erasure disclosure", outcome)
	}
	for _, privateValue := range []string{"PRIVATE-ORIGINAL-TITLE", "PRIVATE-ORIGINAL-BODY", "PRIVATE-CORRECTED-TITLE", "PRIVATE-CORRECTED-BODY"} {
		if strings.Contains(forgotten.Body.String(), privateValue) {
			t.Errorf("forget response leaked item content %q: %s", privateValue, forgotten.Body.String())
		}
	}
	if items, gotRevision := continuityLifecycleSnapshotForTest(t, store); len(items) != 0 || gotRevision != outcome.Revision {
		t.Errorf("store readback after forget = %d items at revision %d, want 0 at %d", len(items), gotRevision, outcome.Revision)
	}

	replayedForget := continuityLifecycleRequest(mux, http.MethodPost, "/api/v1/continuity/items/"+item.ID+"/forget", forgetETag, forgetBody)
	if replayedForget.Code != http.StatusPreconditionFailed || strings.Contains(replayedForget.Body.String(), "PRIVATE-") {
		t.Errorf("replayed forget response = status %d body %s; want content-free 412", replayedForget.Code, replayedForget.Body.String())
	}
	missing := continuityLifecycleRequest(mux, http.MethodPost, "/api/v1/continuity/items/missing/forget", forgotten.Header().Get("ETag"), `{"expected_version":1,"confirm_exact_item":true}`)
	if missing.Code != http.StatusNotFound || strings.Contains(missing.Body.String(), "PRIVATE-") {
		t.Errorf("missing item response = status %d body %s; want content-free 404", missing.Code, missing.Body.String())
	}
}

func TestContinuityLifecycleRoutesFailClosedForStaleUnconfirmedAndUnauthorizedActions(t *testing.T) {
	store := agentcontext.NewContinuityStore()
	item, err := store.Create(agentcontext.ContinuityInput{Kind: "plan", ContinuityVersionInput: agentcontext.ContinuityVersionInput{
		Title: "PRIVATE-OWNER-ONLY-TITLE", Body: "PRIVATE-OWNER-ONLY-BODY",
	}})
	if err != nil {
		t.Fatalf("ContinuityStore.Create() error = %v, want nil", err)
	}
	_, revision := continuityLifecycleSnapshotForTest(t, store)
	path := "/api/v1/continuity/items/" + item.ID + "/forget"
	body := `{"expected_version":1,"confirm_exact_item":true}`

	lockedMux := newContinuityLifecycleMux(store, nil)
	locked := continuityLifecycleRequest(lockedMux, http.MethodPost, path, continuityItemsETag(store.SessionID(), revision), body)
	if locked.Code != http.StatusConflict || strings.Contains(locked.Body.String(), "PRIVATE-OWNER-ONLY-") {
		t.Errorf("locked forget response = status %d body %s; want content-free 409", locked.Code, locked.Body.String())
	}
	if items, gotRevision := continuityLifecycleSnapshotForTest(t, store); len(items) != 1 || gotRevision != revision {
		t.Fatalf("store after locked request = %d items at revision %d; want unchanged item at %d", len(items), gotRevision, revision)
	}

	authorizedMux := newContinuityLifecycleMux(store, continuityLifecycleTestAuthorizer{})
	noPrecondition := continuityLifecycleRequest(authorizedMux, http.MethodPost, path, "", body)
	if noPrecondition.Code != http.StatusPreconditionRequired || strings.Contains(noPrecondition.Body.String(), "PRIVATE-OWNER-ONLY-") {
		t.Errorf("missing If-Match response = status %d body %s; want content-free 428", noPrecondition.Code, noPrecondition.Body.String())
	}
	unconfirmed := continuityLifecycleRequest(authorizedMux, http.MethodPost, path, continuityItemsETag(store.SessionID(), revision), `{"expected_version":1,"confirm_exact_item":false}`)
	if unconfirmed.Code != http.StatusBadRequest || strings.Contains(unconfirmed.Body.String(), "PRIVATE-OWNER-ONLY-") {
		t.Errorf("unconfirmed forget response = status %d body %s; want content-free 400", unconfirmed.Code, unconfirmed.Body.String())
	}
	staleItemVersion := continuityLifecycleRequest(authorizedMux, http.MethodPost, path, continuityItemsETag(store.SessionID(), revision), `{"expected_version":2,"confirm_exact_item":true}`)
	if staleItemVersion.Code != http.StatusPreconditionFailed || strings.Contains(staleItemVersion.Body.String(), "PRIVATE-OWNER-ONLY-") {
		t.Errorf("stale item version response = status %d body %s; want content-free 412", staleItemVersion.Code, staleItemVersion.Body.String())
	}
	nonCanonicalETag := `"continuity-` + store.SessionID() + `-0` + strconv.FormatUint(revision, 10) + `"`
	nonCanonical := continuityLifecycleRequest(authorizedMux, http.MethodPost, path, nonCanonicalETag, body)
	if nonCanonical.Code != http.StatusPreconditionFailed || strings.Contains(nonCanonical.Body.String(), "PRIVATE-OWNER-ONLY-") {
		t.Errorf("noncanonical If-Match response = status %d body %s; want content-free 412", nonCanonical.Code, nonCanonical.Body.String())
	}
	multiplePreconditions := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	multiplePreconditions.Header.Set("Content-Type", "application/json")
	multiplePreconditions.Header.Add("If-Match", continuityItemsETag(store.SessionID(), revision))
	multiplePreconditions.Header.Add("If-Match", continuityItemsETag(store.SessionID(), revision))
	multipleResponse := httptest.NewRecorder()
	authorizedMux.ServeHTTP(multipleResponse, multiplePreconditions)
	if multipleResponse.Code != http.StatusPreconditionFailed || strings.Contains(multipleResponse.Body.String(), "PRIVATE-OWNER-ONLY-") {
		t.Errorf("multiple If-Match response = status %d body %s; want content-free 412", multipleResponse.Code, multipleResponse.Body.String())
	}
	if items, gotRevision := continuityLifecycleSnapshotForTest(t, store); len(items) != 1 || gotRevision != revision {
		t.Errorf("store after rejected requests = %d items at revision %d; want unchanged item at %d", len(items), gotRevision, revision)
	}
}

func continuityLifecycleSnapshotForTest(t *testing.T, store *agentcontext.ContinuityStore) ([]agentcontext.ContinuityItem, uint64) {
	t.Helper()
	items, revision, err := store.Snapshot()
	if err != nil {
		t.Fatalf("ContinuityStore.Snapshot() error = %v, want nil", err)
	}
	return items, revision
}

func newContinuityLifecycleMux(store *agentcontext.ContinuityStore, authorizer sensitiveOwnerActionAuthorizer) *http.ServeMux {
	handler := &Handler{continuity: store, ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	handler.registerContinuityLifecycleRoutes(mux)
	return mux
}

func continuityLifecycleRequest(mux *http.ServeMux, method, path, ifMatch, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if ifMatch != "" {
		request.Header.Set("If-Match", ifMatch)
	}
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	return response
}

type continuityLifecycleTestAuthorizer struct{}

func (continuityLifecycleTestAuthorizer) SecurityBoundaryStatus() SecurityBoundaryStatus {
	return SecurityBoundaryStatus{
		RuntimeMode:                     qualifiedWindowsBrokerRuntime,
		SameUserProcessIsolation:        "qualified",
		OwnerVerification:               "qualified",
		SensitiveAuthorizationAvailable: true,
	}
}

func (continuityLifecycleTestAuthorizer) AuthorizeSensitiveAction(context.Context, *http.Request) error {
	return nil
}
