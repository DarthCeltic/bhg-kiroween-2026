package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestOwnerGatedSyntheticSourceLinkedContinuitySaveReadAndForget(t *testing.T) {
	state := &syntheticContinuityState{storeID: syntheticContinuityTestStoreID}
	_, repository := state.openAdapter(t)
	input := syntheticSourceLinkedContinuityInput(t)
	encodedInput, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("json.Marshal(synthetic Continuity input) error = %v", err)
	}
	initialETag := continuityItemsETag(state.storeID, 0)

	deniedMux := newSyntheticContinuityOwnerAPIMux(repository, syntheticContinuityDenyAuthorizer{})
	for _, test := range []struct {
		name, method, path, body string
	}{
		{name: "read", method: http.MethodGet, path: "/api/v1/continuity/items"},
		{name: "save", method: http.MethodPost, path: "/api/v1/continuity/items", body: string(encodedInput)},
		{name: "forget", method: http.MethodPost, path: "/api/v1/continuity/items/synthetic-item/forget", body: `{"expected_version":1,"confirm_exact_item":true}`},
	} {
		t.Run("unauthorized "+test.name, func(t *testing.T) {
			response := continuityAPICall(deniedMux, test.method, test.path, initialETag, test.body)
			if response.Code != http.StatusConflict {
				t.Fatalf("unauthorized %s status = %d body %s, want 409", test.name, response.Code, response.Body.String())
			}
			for _, privateValue := range []string{input.Title, input.Body, input.Provenance.SourceRef, input.Provenance.QuoteSHA256} {
				if strings.Contains(response.Body.String(), privateValue) {
					t.Errorf("unauthorized %s response leaked %q: %s", test.name, privateValue, response.Body.String())
				}
			}
		})
	}
	if snapshot := state.snapshot(); snapshot.Revision != 0 || len(snapshot.Items) != 0 {
		t.Fatalf("repository after unauthorized operations = %d items at revision %d; want empty revision 0", len(snapshot.Items), snapshot.Revision)
	}

	ownerMux := newSyntheticContinuityOwnerAPIMux(repository, continuityLifecycleTestAuthorizer{})
	initial := continuityAPICall(ownerMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	if initial.Code != http.StatusOK || initial.Header().Get("ETag") != initialETag ||
		!strings.Contains(initial.Body.String(), agentcontext.ContinuityRetentionPersistentCandidate) ||
		!strings.Contains(initial.Body.String(), agentcontext.ContinuityVaultUnqualified) {
		t.Fatalf("owner initial read = %d ETag %q body %s; want current revision and explicit unqualified repository status", initial.Code, initial.Header().Get("ETag"), initial.Body.String())
	}

	noPrecondition := continuityAPICall(ownerMux, http.MethodPost, "/api/v1/continuity/items", "", string(encodedInput))
	if noPrecondition.Code != http.StatusPreconditionRequired || strings.Contains(noPrecondition.Body.String(), input.Body) {
		t.Fatalf("save without current revision = %d body %s; want content-free 428", noPrecondition.Code, noPrecondition.Body.String())
	}

	saved := continuityAPICall(ownerMux, http.MethodPost, "/api/v1/continuity/items", initialETag, string(encodedInput))
	if saved.Code != http.StatusCreated || saved.Header().Get("ETag") != continuityItemsETag(state.storeID, 1) {
		t.Fatalf("save synthetic source-linked item = %d ETag %q body %s; want 201 at revision 1", saved.Code, saved.Header().Get("ETag"), saved.Body.String())
	}
	var savedItem agentcontext.ContinuityItem
	if err := json.Unmarshal(saved.Body.Bytes(), &savedItem); err != nil || !sameSyntheticContinuityInput(savedItem, input) {
		t.Fatalf("saved item = %#v decode error %v; want exact owner wording and provenance", savedItem, err)
	}

	staleSave := continuityAPICall(ownerMux, http.MethodPost, "/api/v1/continuity/items", initialETag, string(encodedInput))
	if staleSave.Code != http.StatusPreconditionFailed || strings.Contains(staleSave.Body.String(), input.Body) {
		t.Errorf("save using stale revision = %d body %s; want content-free 412", staleSave.Code, staleSave.Body.String())
	}

	readback := continuityAPICall(ownerMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var items continuityItemsResponse
	if readback.Code != http.StatusOK || readback.Header().Get("ETag") != continuityItemsETag(state.storeID, 1) ||
		json.Unmarshal(readback.Body.Bytes(), &items) != nil || len(items.Items) != 1 || !sameSyntheticContinuityInput(items.Items[0], input) {
		t.Fatalf("read after save = %d ETag %q body %s; want exact item/provenance at revision 1", readback.Code, readback.Header().Get("ETag"), readback.Body.String())
	}
	if items.Retention != agentcontext.ContinuityRetentionPersistentCandidate || items.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate || items.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Errorf("repository list claims = retention %q recovery %q vault %q; want unqualified candidate labels", items.Retention, items.Recovery, items.Vault)
	}

	itemID := items.Items[0].ID
	forgetPath := "/api/v1/continuity/items/" + itemID + "/forget"
	staleVersion := continuityAPICall(ownerMux, http.MethodPost, forgetPath, readback.Header().Get("ETag"), `{"expected_version":2,"confirm_exact_item":true}`)
	if staleVersion.Code != http.StatusPreconditionFailed {
		t.Errorf("forget wrong item version = %d body %s; want 412", staleVersion.Code, staleVersion.Body.String())
	}
	for _, privateValue := range []string{input.Title, input.Body, input.Provenance.SourceRef, input.Provenance.MessageRef, input.Provenance.QuoteSHA256} {
		if strings.Contains(staleVersion.Body.String(), privateValue) {
			t.Errorf("stale-version response leaked %q: %s", privateValue, staleVersion.Body.String())
		}
	}
	if snapshot := state.snapshot(); snapshot.Revision != 1 || len(snapshot.Items) != 1 {
		t.Fatalf("repository after stale forget = %d items at revision %d; want unchanged item at revision 1", len(snapshot.Items), snapshot.Revision)
	}

	forgotten := continuityAPICall(ownerMux, http.MethodPost, forgetPath, readback.Header().Get("ETag"), `{"expected_version":1,"confirm_exact_item":true}`)
	if forgotten.Code != http.StatusOK || forgotten.Header().Get("ETag") != continuityItemsETag(state.storeID, 2) {
		t.Fatalf("forget exact synthetic item = %d ETag %q body %s; want 200 at revision 2", forgotten.Code, forgotten.Header().Get("ETag"), forgotten.Body.String())
	}
	var outcome agentcontext.ContinuityForgetOutcome
	if err := json.Unmarshal(forgotten.Body.Bytes(), &outcome); err != nil || !outcome.Removed || !outcome.AbsentFromStore ||
		outcome.Revision != 2 || outcome.Erasure != agentcontext.ContinuityForgetErasure || outcome.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("forget result = %#v decode error %v; want active-store absence with no erasure claim", outcome, err)
	}
	for _, privateValue := range []string{input.Title, input.Body, input.Provenance.SourceRef, input.Provenance.MessageRef, input.Provenance.QuoteSHA256} {
		if strings.Contains(forgotten.Body.String(), privateValue) {
			t.Errorf("forget response leaked %q: %s", privateValue, forgotten.Body.String())
		}
	}
	postForgetRead := continuityAPICall(ownerMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var empty continuityItemsResponse
	if postForgetRead.Code != http.StatusOK || postForgetRead.Header().Get("ETag") != continuityItemsETag(state.storeID, 2) ||
		json.Unmarshal(postForgetRead.Body.Bytes(), &empty) != nil || len(empty.Items) != 0 {
		t.Fatalf("read after forget = %d ETag %q body %s; want empty active repository at revision 2", postForgetRead.Code, postForgetRead.Header().Get("ETag"), postForgetRead.Body.String())
	}
}

func TestOwnerGatedSyntheticSourceLinkedProcessSessionSaveRejectsStaleRevision(t *testing.T) {
	store := agentcontext.NewContinuityStore()
	input := syntheticSourceLinkedContinuityInput(t)
	encodedInput, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("json.Marshal(synthetic Continuity input) error = %v", err)
	}
	initialETag := continuityItemsETag(store.SessionID(), 0)
	ownerMux := newProcessSessionSyntheticContinuityOwnerAPIMux(store, continuityLifecycleTestAuthorizer{})
	deniedMux := newProcessSessionSyntheticContinuityOwnerAPIMux(store, syntheticContinuityDenyAuthorizer{})

	deniedRead := continuityAPICall(deniedMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	deniedSave := continuityAPICall(deniedMux, http.MethodPost, "/api/v1/continuity/items", initialETag, string(encodedInput))
	if deniedRead.Code != http.StatusConflict || deniedSave.Code != http.StatusConflict {
		t.Fatalf("unauthorized process-session read/save = %d/%d; want owner-verification denial", deniedRead.Code, deniedSave.Code)
	}
	if items, revision := continuityLifecycleSnapshotForTest(t, store); revision != 0 || len(items) != 0 {
		t.Fatalf("process-session store after denied requests = %d items at revision %d; want empty revision 0", len(items), revision)
	}

	initial := continuityAPICall(ownerMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	if initial.Code != http.StatusOK || initial.Header().Get("ETag") != initialETag ||
		!strings.Contains(initial.Body.String(), `"retention":"`+agentcontext.ContinuityRetentionSessionOnly+`"`) ||
		!strings.Contains(initial.Body.String(), `"recovery":"`+agentcontext.ContinuityRecoverySessionOnly+`"`) ||
		!strings.Contains(initial.Body.String(), `"vault_qualification":"`+agentcontext.ContinuityVaultUnqualified+`"`) {
		t.Fatalf("initial process-session read = %d ETag %q body %s; want session-only markers at revision 0", initial.Code, initial.Header().Get("ETag"), initial.Body.String())
	}

	saved := continuityAPICall(ownerMux, http.MethodPost, "/api/v1/continuity/items", initialETag, string(encodedInput))
	if saved.Code != http.StatusCreated || saved.Header().Get("ETag") != continuityItemsETag(store.SessionID(), 1) {
		t.Fatalf("process-session source-linked save = %d ETag %q body %s; want revision 1", saved.Code, saved.Header().Get("ETag"), saved.Body.String())
	}
	staleSave := continuityAPICall(ownerMux, http.MethodPost, "/api/v1/continuity/items", initialETag, string(encodedInput))
	if staleSave.Code != http.StatusPreconditionFailed || strings.Contains(staleSave.Body.String(), input.Body) {
		t.Fatalf("stale process-session save = %d body %s; want content-free 412", staleSave.Code, staleSave.Body.String())
	}
	if items, revision := continuityLifecycleSnapshotForTest(t, store); revision != 1 || len(items) != 1 || !sameSyntheticContinuityInput(items[0], input) {
		t.Fatalf("process-session store after stale retry = %d items at revision %d; want one exact source-linked item at revision 1", len(items), revision)
	}

	readback := continuityAPICall(ownerMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	var listed continuityItemsResponse
	if readback.Code != http.StatusOK || readback.Header().Get("ETag") != continuityItemsETag(store.SessionID(), 1) ||
		json.Unmarshal(readback.Body.Bytes(), &listed) != nil || len(listed.Items) != 1 || !sameSyntheticContinuityInput(listed.Items[0], input) ||
		listed.Retention != agentcontext.ContinuityRetentionSessionOnly || listed.Recovery != agentcontext.ContinuityRecoverySessionOnly || listed.Vault != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("process-session readback = %d ETag %q body %s; want exact item and process-only status", readback.Code, readback.Header().Get("ETag"), readback.Body.String())
	}
	itemID := listed.Items[0].ID
	forgetPath := "/api/v1/continuity/items/" + itemID + "/forget"
	staleForget := continuityAPICall(ownerMux, http.MethodPost, forgetPath, initialETag, `{"expected_version":1,"confirm_exact_item":true}`)
	if staleForget.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale process-session forget = %d body %s; want 412", staleForget.Code, staleForget.Body.String())
	}
	forgotten := continuityAPICall(ownerMux, http.MethodPost, forgetPath, readback.Header().Get("ETag"), `{"expected_version":1,"confirm_exact_item":true}`)
	var receipt agentcontext.ContinuityForgetOutcome
	if forgotten.Code != http.StatusOK || forgotten.Header().Get("ETag") != continuityItemsETag(store.SessionID(), 2) ||
		json.Unmarshal(forgotten.Body.Bytes(), &receipt) != nil || !receipt.Removed || !receipt.AbsentFromStore ||
		receipt.Retention != agentcontext.ContinuityRetentionSessionOnly || receipt.Recovery != agentcontext.ContinuityRecoverySessionOnly ||
		receipt.Vault != agentcontext.ContinuityVaultUnqualified || receipt.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("process-session forget = %d ETag %q body %s; want exact active-session absence and no secure-erasure claim", forgotten.Code, forgotten.Header().Get("ETag"), forgotten.Body.String())
	}
	final := continuityAPICall(ownerMux, http.MethodGet, "/api/v1/continuity/items", "", "")
	if final.Code != http.StatusOK || final.Header().Get("ETag") != continuityItemsETag(store.SessionID(), 2) || !strings.Contains(final.Body.String(), `"items":[]`) {
		t.Fatalf("read after process-session forget = %d ETag %q body %s; want empty revision 2", final.Code, final.Header().Get("ETag"), final.Body.String())
	}
}

func TestOwnerGatedContinuityRejectsMalformedSyntheticCitationWithoutMutation(t *testing.T) {
	t.Parallel()
	state := &syntheticContinuityState{storeID: syntheticContinuityTestStoreID}
	_, repository := state.openAdapter(t)
	input := syntheticSourceLinkedContinuityInput(t)
	input.Provenance.SourceRef = "gmail://live-source-must-not-enter-synthetic-store"
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("json.Marshal(malformed source-linked input) error = %v", err)
	}
	mux := newSyntheticContinuityOwnerAPIMux(repository, continuityLifecycleTestAuthorizer{})
	response := continuityAPICall(mux, http.MethodPost, "/api/v1/continuity/items", continuityItemsETag(state.storeID, 0), string(encoded))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("POST malformed synthetic citation = %d body %s, want 400", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), input.Body) || strings.Contains(response.Body.String(), input.Provenance.SourceRef) {
		t.Fatalf("malformed-citation response disclosed note/source content: %s", response.Body.String())
	}
	if snapshot := state.snapshot(); snapshot.Revision != 0 || len(snapshot.Items) != 0 {
		t.Fatalf("store after malformed citation = %d items at revision %d, want empty revision 0", len(snapshot.Items), snapshot.Revision)
	}
}

func newSyntheticContinuityOwnerAPIMux(repository agentcontext.ContinuityRepository, authorizer sensitiveOwnerActionAuthorizer) *http.ServeMux {
	mux := http.NewServeMux()
	registerAPIRoutes(mux, &Handler{continuityRepository: repository, ownerActionAuthorizer: authorizer})
	return mux
}

func newProcessSessionSyntheticContinuityOwnerAPIMux(store *agentcontext.ContinuityStore, authorizer sensitiveOwnerActionAuthorizer) *http.ServeMux {
	mux := http.NewServeMux()
	registerAPIRoutes(mux, &Handler{continuity: store, ownerActionAuthorizer: authorizer})
	return mux
}

type syntheticContinuityDenyAuthorizer struct{}

func (syntheticContinuityDenyAuthorizer) SecurityBoundaryStatus() SecurityBoundaryStatus {
	return SecurityBoundaryStatus{
		RuntimeMode: qualifiedWindowsBrokerRuntime, SameUserProcessIsolation: "qualified",
		OwnerVerification: "qualified", SensitiveAuthorizationAvailable: true,
	}
}

func (syntheticContinuityDenyAuthorizer) AuthorizeSensitiveAction(context.Context, *http.Request) error {
	return errors.New("synthetic owner verification denied")
}

func syntheticSourceLinkedContinuityInput(t *testing.T) agentcontext.ContinuityInput {
	t.Helper()
	sourceBytes := []byte("Synthetic source record: retain the selected context only for this test.")
	messageBytes := []byte("Synthetic message body: retain the selected context only for this test.")
	quote := []byte("retain the selected context")
	start := bytes.Index(messageBytes, quote)
	if start < 0 {
		t.Fatal("synthetic quote was not found in the synthetic message")
	}
	return agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "SYNTHETIC_PRIVATE_TITLE",
			Body:  "SYNTHETIC_PRIVATE_BODY: Owner reviewed a selected fixture passage.",
			Provenance: &agentcontext.ContinuityProvenance{
				SourceID: "synth-source-001", SourceKind: "synthetic", SourceRef: "synth-source-ref-001", MessageRef: "synth-message-ref-001",
				SourceSHA256: syntheticContinuityDigest(sourceBytes), MessageSHA256: syntheticContinuityDigest(messageBytes),
				StartByte: start, EndByte: start + len(quote), QuoteSHA256: syntheticContinuityDigest(quote),
				CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
			},
		},
	}
}

func syntheticContinuityDigest(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func sameSyntheticContinuityInput(item agentcontext.ContinuityItem, input agentcontext.ContinuityInput) bool {
	if item.Kind != input.Kind || len(item.Versions) != 1 {
		return false
	}
	version := item.Versions[0]
	return version.Number == 1 && version.Title == input.Title && version.Body == input.Body && version.Provenance != nil &&
		*version.Provenance == *input.Provenance
}
