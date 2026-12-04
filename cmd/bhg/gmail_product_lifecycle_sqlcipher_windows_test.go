//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// qualifiedSyntheticGmailSQLCipherStore is a test-only composition contract.
// The embedded SQLCipher store remains synthetic-only and unqualified; only
// this wrapper's Status satisfies the service composition gate for an inert
// fake provider and synthetic owner session.
type qualifiedSyntheticGmailSQLCipherStore struct{ privatepersonal.Store }

func (store qualifiedSyntheticGmailSQLCipherStore) Status(ctx context.Context) (privatepersonal.Status, error) {
	status, err := store.Store.Status(ctx)
	if err != nil {
		return status, err
	}
	status.State = "synthetic-test-contract-only"
	status.RealDataImportAllowed = true
	return status, nil
}

func TestProductServiceSyntheticGmailDisconnectForgetAndReopenSQLCipher(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot := filepath.Join(root, "service")
	markerRoot := filepath.Join(root, "runtime")
	dataRoot := filepath.Join(root, "protected")
	for _, path := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("create synthetic service directory: %v", err)
		}
	}
	databasePath := filepath.Join(dataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x67}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	openRuntime := func(existing bool) (*workbenchRuntime, privatepersonal.Store, *sqlcipher.Connector, *syntheticGmailStartupService) {
		store, connector := openProductServicePassportSQLCipherStore(t, ctx, databasePath, key, existing)
		status, err := store.Status(ctx)
		if err != nil || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
			t.Fatalf("underlying SQLCipher qualification = %+v err=%v; want synthetic-only gate closed", status, err)
		}
		var fake *syntheticGmailStartupService
		runtime, err := newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
			serviceRoot, markerRoot, "127.0.0.1:8787",
			func(config gmail.Config) (api.GmailService, error) {
				fake = newSyntheticGmailStartupService(config.Mailbox)
				fake.now = time.Now().UTC()
				return fake, nil
			},
			syntheticQualifiedOwnerActionAuthorizer{}, "http://localhost:8787",
		)
		if err != nil {
			t.Fatalf("create synthetic product runtime: %v", err)
		}
		service := productService{
			packageFamily: "synthetic.bhg.testfamily",
			googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
				return "synthetic-desktop.apps.googleusercontent.com", nil
			}),
			protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
				if gotRoot != dataRoot {
					t.Fatalf("product service data root = %q, want %q", gotRoot, dataRoot)
				}
				return qualifiedSyntheticGmailSQLCipherStore{store}, nil
			}),
			watchOutboxRepository: compositionWatchOutboxRepository{},
		}
		if err := service.configureProtectedWorkflows(ctx, runtime, dataRoot); err != nil {
			t.Fatalf("compose synthetic Gmail product service: %v", err)
		}
		if fake == nil || runtime.protectedWorkflows == nil {
			t.Fatal("synthetic Gmail provider was not mounted through product service")
		}
		return runtime, store, connector, fake
	}

	first, firstStore, firstConnector, firstProvider := openRuntime(false)
	firstClosed := false
	closeFirst := func() {
		if firstClosed {
			return
		}
		firstClosed = true
		if err := first.Close(); err != nil {
			t.Errorf("close first product runtime: %v", err)
		}
		if err := firstStore.Close(); err != nil {
			t.Errorf("close first SQLCipher store: %v", err)
		}
		if err := firstConnector.Close(); err != nil {
			t.Errorf("close first SQLCipher connector: %v", err)
		}
	}
	t.Cleanup(closeFirst)
	authenticator, userID, sessionID := enrollProductServicePassportOwner(t, ctx, first)
	call := func(runtime *workbenchRuntime, method, path string, body []byte) *httptest.ResponseRecorder {
		return syntheticGmailRequest(t, runtime.api, method, path, body, sessionID)
	}
	if response := call(first, http.MethodGet, "/api/v1/gmail/account", nil); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"connected":false`) {
		t.Fatalf("initial account = %d %s; want disconnected", response.Code, response.Body.String())
	}
	startConsent := call(first, http.MethodPost, "/api/v1/gmail/connect", nil)
	var consent gmail.OAuthFlow
	if startConsent.Code != http.StatusAccepted || json.Unmarshal(startConsent.Body.Bytes(), &consent) != nil ||
		consent.Scope != gmail.ScopeReadOnly || consent.ID == "" {
		t.Fatalf("synthetic connect start = %d %s; want exact Gmail read-only flow", startConsent.Code, startConsent.Body.String())
	}
	finishConsent := call(first, http.MethodGet, "/api/v1/gmail/connect/"+consent.ID, nil)
	var consentReadback struct {
		Connected bool              `json:"connected"`
		Account   gmail.AccountView `json:"account"`
	}
	if finishConsent.Code != http.StatusOK || json.Unmarshal(finishConsent.Body.Bytes(), &consentReadback) != nil ||
		!consentReadback.Connected || consentReadback.Account.Scope != gmail.ScopeReadOnly ||
		consentReadback.Account.Permission != gmail.PermissionConnected {
		t.Fatalf("synthetic connect finish = %d %s; want read-only connected account", finishConsent.Code, finishConsent.Body.String())
	}
	selection := []byte(`{"after":"2026-11-01T00:00:00Z","before":"2026-11-06T12:00:00Z","max_threads":1,"attachment_policy":"excluded"}`)
	if response := call(first, http.MethodPost, "/api/v1/gmail/threads", selection); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "thread-synthetic-1") {
		t.Fatalf("synthetic list = %d %s", response.Code, response.Body.String())
	}
	capture := call(first, http.MethodPost, "/api/v1/gmail/threads/thread-synthetic-1/capture", nil)
	var source gmail.CapturedThread
	if capture.Code != http.StatusCreated || json.Unmarshal(capture.Body.Bytes(), &source) != nil || source.SourceRef == "" || source.SHA256 == "" {
		t.Fatalf("synthetic capture = %d %s", capture.Code, capture.Body.String())
	}
	if firstProvider.providerCalls != 4 {
		t.Fatalf("fake provider calls after connect/list/capture = %d, want 4", firstProvider.providerCalls)
	}
	if len(source.Messages) != 1 || source.Messages[0].MessageRef == "" {
		t.Fatalf("captured message = %+v; want one exact source-bound message", source.Messages)
	}
	message := source.Messages[0]
	quote := "source text"
	startByte := strings.Index(message.BodyText, quote)
	if startByte < 0 {
		t.Fatalf("synthetic selected passage is absent from captured message")
	}
	itemsBeforeSave := call(first, http.MethodGet, "/api/v1/passport/context/items", nil)
	var beforeSave struct {
		StoreID  string                        `json:"store_id"`
		Revision uint64                        `json:"revision"`
		Items    []agentcontext.ContinuityItem `json:"items"`
	}
	if itemsBeforeSave.Code != http.StatusOK || itemsBeforeSave.Header().Get("ETag") == "" ||
		json.Unmarshal(itemsBeforeSave.Body.Bytes(), &beforeSave) != nil || beforeSave.StoreID == "" || len(beforeSave.Items) != 0 {
		t.Fatalf("Passport before cited save = %d %s, ETag %q; want empty qualified synthetic review", itemsBeforeSave.Code, itemsBeforeSave.Body.String(), itemsBeforeSave.Header().Get("ETag"))
	}
	passageBody, err := json.Marshal(map[string]any{
		"title": "Synthetic owner-reviewed note", "body": "The selected synthetic source says source text.",
		"start_byte": startByte, "end_byte": startByte + len(quote), "quote": quote, "confirm_exact_passage": true,
	})
	if err != nil {
		t.Fatalf("marshal exact synthetic passage review: %v", err)
	}
	save := syntheticGmailRequestWithIfMatch(t, first.api,
		"/api/v1/passport/context/gmail/"+source.SourceRef+"/"+message.MessageRef,
		passageBody, sessionID, itemsBeforeSave.Header().Get("ETag"))
	var saved struct {
		Item             agentcontext.ContinuityItem `json:"item"`
		StoreID          string                      `json:"store_id"`
		Revision         uint64                      `json:"revision"`
		ReadbackVerified bool                        `json:"readback_verified"`
	}
	if save.Code != http.StatusCreated || json.Unmarshal(save.Body.Bytes(), &saved) != nil ||
		!saved.ReadbackVerified || saved.StoreID != beforeSave.StoreID || saved.Revision != beforeSave.Revision+1 ||
		saved.Item.ID == "" || len(saved.Item.Versions) != 1 {
		t.Fatalf("exact cited Passport save = %d %s; want one readback-verified derived item", save.Code, save.Body.String())
	}
	messageDigest := sha256.Sum256([]byte(message.BodyText))
	quoteDigest := sha256.Sum256([]byte(quote))
	wantProvenance := &agentcontext.ContinuityProvenance{
		SourceID: source.SourceRef, SourceKind: "gmail", SourceRef: source.SourceRef, MessageRef: message.MessageRef,
		SourceSHA256: source.SHA256, MessageSHA256: hex.EncodeToString(messageDigest[:]),
		StartByte: startByte, EndByte: startByte + len(quote), QuoteSHA256: hex.EncodeToString(quoteDigest[:]),
		CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
	}
	if version := saved.Item.Versions[0]; version.Title != "Synthetic owner-reviewed note" ||
		version.Body != "The selected synthetic source says source text." || version.Provenance == nil || *version.Provenance != *wantProvenance {
		t.Fatalf("saved Passport version = %+v; want exact reviewed wording and source/message/passage citation", version)
	}
	readSaved := call(first, http.MethodGet, "/api/v1/passport/context/items", nil)
	var savedSnapshot struct {
		StoreID  string                        `json:"store_id"`
		Revision uint64                        `json:"revision"`
		Items    []agentcontext.ContinuityItem `json:"items"`
	}
	if readSaved.Code != http.StatusOK || json.Unmarshal(readSaved.Body.Bytes(), &savedSnapshot) != nil ||
		savedSnapshot.StoreID != saved.StoreID || savedSnapshot.Revision != saved.Revision ||
		len(savedSnapshot.Items) != 1 || !reflect.DeepEqual(savedSnapshot.Items[0], saved.Item) {
		t.Fatalf("Passport saved-item readback = %d %s; want exactly one cited item", readSaved.Code, readSaved.Body.String())
	}
	if firstProvider.providerCalls != 4 {
		t.Fatalf("Passport save/readback changed fake provider calls to %d; want local protected-source use only", firstProvider.providerCalls)
	}
	ownerID, err := first.ownerAuth.OwnerID()
	if err != nil {
		t.Fatalf("read synthetic service owner: %v", err)
	}
	other, err := firstStore.LoadCapturedSource(ctx, ownerID, strings.Repeat("a", 64), source.SourceRef)
	if err != nil {
		t.Fatalf("load synthetic source for an independent retained fixture: %v", err)
	}
	other.ProviderThreadID = "synthetic-provider-thread-2"
	other.ProviderMessageIDs = []string{"message-synthetic-2"}
	clear(other.RawResponse)
	other.RawResponse = []byte(`{"provider":"synthetic","message_id":"message-synthetic-2","body":"Independent synthetic source."}`)
	defer clear(other.RawResponse)
	otherDigest := sha256.Sum256(other.RawResponse)
	other.SHA256 = hex.EncodeToString(otherDigest[:])
	other.DisplayMessages[0].BodyText = "Independent synthetic source."
	if err := gmail.BindMessageRefs(&other); err != nil {
		t.Fatalf("bind independent synthetic source: %v", err)
	}
	otherRef, duplicate, err := firstStore.SaveCapturedSource(ctx, ownerID, other)
	if err != nil || duplicate || otherRef == source.SourceRef {
		t.Fatalf("seed independent synthetic source = %q duplicate=%t err=%v", otherRef, duplicate, err)
	}
	if response := call(first, http.MethodDelete, "/api/v1/gmail/account", nil); response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `"retained_source_count":2`) || !strings.Contains(response.Body.String(), `"retained_source_count_capped":false`) {
		t.Fatalf("disconnect retained-source receipt = %d %s", response.Code, response.Body.String())
	}
	if response := call(first, http.MethodPost, "/api/v1/gmail/threads", selection); response.Code != http.StatusConflict {
		t.Fatalf("list after disconnect = %d %s; want denial", response.Code, response.Body.String())
	}
	if response := call(first, http.MethodPost, "/api/v1/gmail/threads/thread-synthetic-1/capture", nil); response.Code != http.StatusConflict {
		t.Fatalf("stale capture after disconnect = %d %s; want denial", response.Code, response.Body.String())
	}
	if response := call(first, http.MethodGet, "/api/v1/gmail/sources/"+source.SourceRef, nil); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Synthetic source text only.") {
		t.Fatalf("retained source after disconnect = %d %s", response.Code, response.Body.String())
	}
	if firstProvider.providerCalls != 4 {
		t.Fatalf("provider calls after disconnect and local readback = %d, want 4", firstProvider.providerCalls)
	}
	retainedContext := call(first, http.MethodGet, "/api/v1/passport/context/items", nil)
	if retainedContext.Code != http.StatusOK || !strings.Contains(retainedContext.Body.String(), saved.Item.ID) {
		t.Fatalf("Passport context after disconnect = %d %s; want retained cited item", retainedContext.Code, retainedContext.Body.String())
	}

	forgetPath := "/api/v1/passport/gmail-sources/" + source.SourceRef
	preview := call(first, http.MethodGet, forgetPath+"/forget-preview", nil)
	var deletionReview struct {
		SourceRef              string `json:"source_ref"`
		SourceSHA256           string `json:"source_sha256"`
		SafeToForget           bool   `json:"safe_to_forget"`
		ProviderMessageDeleted bool   `json:"provider_message_deleted"`
		DerivedContext         []struct {
			ItemID string `json:"item_id"`
		} `json:"derived_context"`
	}
	if preview.Code != http.StatusOK || preview.Header().Get("ETag") == "" ||
		json.Unmarshal(preview.Body.Bytes(), &deletionReview) != nil ||
		deletionReview.SourceRef != source.SourceRef || deletionReview.SourceSHA256 != source.SHA256 ||
		!deletionReview.SafeToForget || deletionReview.ProviderMessageDeleted ||
		len(deletionReview.DerivedContext) != 1 || deletionReview.DerivedContext[0].ItemID != saved.Item.ID {
		t.Fatalf("scoped deletion preview = %d %s, ETag %q; want exact source digest and one derived item", preview.Code, preview.Body.String(), preview.Header().Get("ETag"))
	}
	requestBody, err := json.Marshal(map[string]any{
		"source_sha256": source.SHA256, "expected_context_item_ids": []string{saved.Item.ID}, "confirm_exact_deletion": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// The service commits the exact scoped deletion, but the client loses the
	// response. Recovery must inspect only the current local source and Passport
	// state; it must not repeat the destructive request or contact Gmail.
	serverForgetResponse := syntheticGmailRequestWithIfMatch(t, first.api, forgetPath+"/forget", requestBody, sessionID, preview.Header().Get("ETag"))
	var recoveryRequests []string
	recoverByRead := func(path string) *httptest.ResponseRecorder {
		tracked := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recoveryRequests = append(recoveryRequests, r.Method+" "+r.URL.Path)
			first.api.ServeHTTP(w, r)
		})
		return syntheticGmailRequest(t, tracked, http.MethodGet, path, nil, sessionID)
	}
	contextAfterForget := recoverByRead("/api/v1/passport/context/items")
	var emptyAfterForget struct {
		Revision uint64                        `json:"revision"`
		Items    []agentcontext.ContinuityItem `json:"items"`
	}
	if contextAfterForget.Code != http.StatusOK || json.Unmarshal(contextAfterForget.Body.Bytes(), &emptyAfterForget) != nil ||
		emptyAfterForget.Revision != saved.Revision+1 || len(emptyAfterForget.Items) != 0 {
		t.Fatalf("Passport after scoped deletion = %d %s; want derived context absent at next revision", contextAfterForget.Code, contextAfterForget.Body.String())
	}
	if response := recoverByRead("/api/v1/gmail/sources/" + source.SourceRef); response.Code != http.StatusNotFound {
		t.Fatalf("deleted source readback = %d %s; want 404", response.Code, response.Body.String())
	}
	if response := recoverByRead("/api/v1/gmail/sources/" + otherRef); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Independent synthetic source.") {
		t.Fatalf("unrelated source after scoped deletion = %d %s; want retained source", response.Code, response.Body.String())
	}
	if response := recoverByRead("/api/v1/gmail/sources?limit=5"); response.Code != http.StatusOK ||
		strings.Contains(response.Body.String(), source.SourceRef) || !strings.Contains(response.Body.String(), otherRef) {
		t.Fatalf("active source index after lost deletion response = %d %s; want only sibling", response.Code, response.Body.String())
	}
	if !reflect.DeepEqual(recoveryRequests, []string{
		"GET /api/v1/passport/context/items",
		"GET /api/v1/gmail/sources/" + source.SourceRef,
		"GET /api/v1/gmail/sources/" + otherRef,
		"GET /api/v1/gmail/sources",
	}) {
		t.Fatalf("lost-response recovery requests = %v; want exact read-only scope", recoveryRequests)
	}
	if serverForgetResponse.Code != http.StatusOK || !strings.Contains(serverForgetResponse.Body.String(), `"readback_verified":true`) ||
		!strings.Contains(serverForgetResponse.Body.String(), `"source_absent_from_active_store":true`) ||
		!strings.Contains(serverForgetResponse.Body.String(), `"continuity_items_removed":1`) ||
		!strings.Contains(serverForgetResponse.Body.String(), saved.Item.ID) {
		t.Fatalf("server-side scoped deletion = %d %s; want exact readback receipt even though client response was lost", serverForgetResponse.Code, serverForgetResponse.Body.String())
	}
	if firstProvider.providerCalls != 4 {
		t.Fatalf("provider calls after local deletion = %d, want 4", firstProvider.providerCalls)
	}
	closeFirst()

	reopened, reopenedStore, reopenedConnector, reopenedProvider := openRuntime(true)
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("close reopened product runtime: %v", err)
		}
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened SQLCipher store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	})
	if response := call(reopened, http.MethodGet, "/api/v1/gmail/account", nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("pre-restart owner session = %d %s; want expired process-local session", response.Code, response.Body.String())
	}
	if response := call(reopened, http.MethodGet, "/api/v1/passport/context/items", nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("Passport readback before renewed owner session = %d %s; want owner denial", response.Code, response.Body.String())
	}
	sessionID = startProductServicePassportOwnerSession(t, ctx, reopened, authenticator, userID)
	if response := call(reopened, http.MethodGet, "/api/v1/gmail/account", nil); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"connected":false`) {
		t.Fatalf("reopened account = %d %s; want disconnected", response.Code, response.Body.String())
	}
	if response := call(reopened, http.MethodGet, "/api/v1/gmail/sources/"+source.SourceRef, nil); response.Code != http.StatusNotFound {
		t.Fatalf("reopened deleted source = %d %s; want 404", response.Code, response.Body.String())
	}
	if response := call(reopened, http.MethodGet, "/api/v1/gmail/sources/"+otherRef, nil); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Independent synthetic source.") {
		t.Fatalf("reopened unrelated source = %d %s; want retained source", response.Code, response.Body.String())
	}
	if response := call(reopened, http.MethodGet, "/api/v1/gmail/sources?limit=5", nil); response.Code != http.StatusOK || strings.Contains(response.Body.String(), source.SourceRef) || !strings.Contains(response.Body.String(), otherRef) {
		t.Fatalf("reopened source inventory = %d %s; want only unrelated source", response.Code, response.Body.String())
	}
	if response := call(reopened, http.MethodGet, "/api/v1/passport/context/items", nil); response.Code != http.StatusOK ||
		strings.Contains(response.Body.String(), saved.Item.ID) || !strings.Contains(response.Body.String(), `"items":[]`) {
		t.Fatalf("reopened Passport context = %d %s; want derived item absent after exact deletion", response.Code, response.Body.String())
	}
	if response := call(reopened, http.MethodPost, "/api/v1/gmail/threads", selection); response.Code != http.StatusConflict || reopenedProvider.providerCalls != 0 {
		t.Fatalf("reopened provider denial = %d %s, provider calls=%d; want no provider access", response.Code, response.Body.String(), reopenedProvider.providerCalls)
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.RealDataImportAllowed {
		t.Fatalf("reopened underlying SQLCipher qualification = %+v err=%v; want real-data gate closed", status, err)
	}
}

func syntheticGmailRequestWithIfMatch(t *testing.T, handler http.Handler, path string, body []byte, sessionID, etag string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787"+path, bytes.NewReader(body))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:8787")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("If-Match", etag)
	request.AddCookie(&http.Cookie{Name: serviceOwnerSessionCookieName, Value: sessionID})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
