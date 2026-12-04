//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This is synthetic composition evidence only. It manually composes the Gmail
// service with a fake Google transport and the SQLCipher candidate store so
// cursor recovery can be exercised. The store must continue to report
// RealDataImportAllowed=false; this test does not qualify the vault or consent.
func TestGmailHistoryCheckpointRecoveryAndReplayAcrossSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	owner := gmail.OwnerSession{OwnerID: "sid:S-1-5-21-100-200-300-1001", SessionID: "session-synthetic-gmail"}
	provider := &syntheticGmailHistoryTransport{profileHistoryID: "101"}
	previousTransport := http.DefaultTransport
	http.DefaultTransport = provider
	t.Cleanup(func() { http.DefaultTransport = previousTransport })

	databasePath := filepath.Join(t.TempDir(), "synthetic-gmail-history.sqlcipher")
	key := bytes.Repeat([]byte{0x58}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openGmailHistorySQLCipherStore(t, ctx, databasePath, key, false)
	assertGmailHistoryStoreSynthetic(t, ctx, store)
	fingerprint := strings.Repeat("a", 64)
	account := gmail.StoredAccount{
		Email: "synthetic@example.test", Fingerprint: fingerprint, Permission: gmail.PermissionConnected,
		ConnectedAt: time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC),
		History:     gmail.HistoryState{StartHistoryID: "101", TargetHistoryID: "101"},
	}
	if err := store.SaveConnectedAccount(ctx, owner.OwnerID, account); err != nil {
		t.Fatalf("SaveConnectedAccount(synthetic fixture): %v", err)
	}
	credentials := newSyntheticGmailCredentials()
	if err := credentials.Save(ctx, syntheticGmailCredentialBinding(owner, fingerprint), []byte(`{"access_token":"synthetic-access-token","refresh_token":"synthetic-refresh-token","expires_at":"2099-11-06T12:00:00Z","scope":"https://www.googleapis.com/auth/gmail.readonly"}`)); err != nil {
		t.Fatalf("seed synthetic read-only credential: %v", err)
	}
	selection := gmail.Selection{
		After: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), Before: time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC),
		LabelIDs: []string{"INBOX"}, MaxThreads: gmail.DefaultPageSize, AttachmentPolicy: "excluded",
	}
	selectionBody, err := json.Marshal(selection)
	if err != nil {
		t.Fatalf("marshal fixed synthetic selection: %v", err)
	}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	client := newSyntheticGmailClient(t, store, credentials, owner)
	firstHandler := newGmailAPITestHandler(t, true, client, sessions)

	bootstrap := serveGmailHistoryRequest(t, firstHandler, http.MethodPost, "/api/v1/gmail/sync", string(selectionBody))
	var bootstrapReceipt gmail.HistoryReceipt
	if bootstrap.Code != http.StatusOK || json.Unmarshal(bootstrap.Body.Bytes(), &bootstrapReceipt) != nil || !bootstrapReceipt.FullResync {
		t.Fatalf("initial bounded selection sync = %d %s; want synthetic cursor binding resync", bootstrap.Code, bootstrap.Body.String())
	}
	initialState, err := store.LoadHistoryState(ctx, owner.OwnerID, fingerprint)
	if err != nil || initialState.StartHistoryID != "101" || len(initialState.SelectionSHA256) != 64 {
		t.Fatalf("history state after selection binding = %+v, %v; want cursor 101 and exact selection digest", initialState, err)
	}

	// A database checkpoint failure must not advance the cursor or retain the
	// source. The exact provider event can then be retried after the trigger is
	// removed without leaving partial state behind.
	provider.setHistoryPage("101", `{"historyId":"102","history":[{"messagesAdded":[{"message":{"id":"message-1","threadId":"thread-1"}}]}]}`)
	adminDB := connector.OpenDB()
	if _, err := adminDB.ExecContext(ctx, `CREATE TRIGGER synthetic_fail_gmail_history BEFORE UPDATE ON bhg_private_personal_gmail_history BEGIN SELECT RAISE(ABORT, 'synthetic checkpoint failure'); END`); err != nil {
		_ = adminDB.Close()
		t.Fatalf("install synthetic checkpoint failure trigger: %v", err)
	}
	if err := adminDB.Close(); err != nil {
		t.Fatalf("close synthetic trigger connection: %v", err)
	}
	provider.setProfileHistoryID("102")
	failedCheckpoint := serveGmailHistoryRequest(t, firstHandler, http.MethodPost, "/api/v1/gmail/sync", string(selectionBody))
	if failedCheckpoint.Code != http.StatusServiceUnavailable || strings.Contains(failedCheckpoint.Body.String(), "thread-1") {
		t.Fatalf("sync with failing store checkpoint = %d %s; want generic fail-closed response without provider IDs", failedCheckpoint.Code, failedCheckpoint.Body.String())
	}
	unchanged, err := store.LoadHistoryState(ctx, owner.OwnerID, fingerprint)
	if err != nil || unchanged.StartHistoryID != "101" || unchanged.TargetHistoryID != "" || len(unchanged.PendingThreadIDs) != 0 {
		t.Fatalf("history state after failed checkpoint = %+v, %v; want unchanged cursor 101 and no pending IDs", unchanged, err)
	}
	if sources, err := store.ListCapturedSources(ctx, owner.OwnerID, 10); err != nil || len(sources) != 0 {
		t.Fatalf("source rows after failed checkpoint = %+v, %v; want no partial source", sources, err)
	}
	adminDB = connector.OpenDB()
	if _, err := adminDB.ExecContext(ctx, "DROP TRIGGER synthetic_fail_gmail_history"); err != nil {
		_ = adminDB.Close()
		t.Fatalf("remove synthetic checkpoint failure trigger: %v", err)
	}
	if err := adminDB.Close(); err != nil {
		t.Fatalf("close synthetic trigger cleanup connection: %v", err)
	}

	provider.setFullThreadFailures(3)
	providerFailure := serveGmailHistoryRequest(t, firstHandler, http.MethodPost, "/api/v1/gmail/sync", string(selectionBody))
	if providerFailure.Code != http.StatusBadGateway || strings.Contains(providerFailure.Body.String(), "thread-1") {
		t.Fatalf("sync with synthetic thread outage = %d %s; want generic provider failure without IDs", providerFailure.Code, providerFailure.Body.String())
	}
	checkpoint, err := store.LoadHistoryState(ctx, owner.OwnerID, fingerprint)
	if err != nil || checkpoint.StartHistoryID != "101" || checkpoint.TargetHistoryID != "102" ||
		len(checkpoint.PendingThreadIDs) != 1 || checkpoint.PendingThreadIDs[0] != "thread-1" {
		t.Fatalf("persisted pending checkpoint = %+v, %v; want unadvanced cursor with exact pending thread", checkpoint, err)
	}
	providerCallsBeforeReopen := provider.historyCallCount()
	firstHandler.(*closeableHandler).Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close synthetic candidate store before reopen: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close first synthetic SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x58}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopened, _ := openGmailHistorySQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertGmailHistoryStoreSynthetic(t, ctx, reopened)
	provider.setFullThreadFailures(0)
	restartedClient := newSyntheticGmailClient(t, reopened, credentials, owner)
	restartedHandler := newGmailAPITestHandler(t, true, restartedClient, sessions)
	resumed := serveGmailHistoryRequest(t, restartedHandler, http.MethodPost, "/api/v1/gmail/sync", string(selectionBody))
	var resumedReceipt gmail.HistoryReceipt
	if resumed.Code != http.StatusOK || json.Unmarshal(resumed.Body.Bytes(), &resumedReceipt) != nil ||
		resumedReceipt.Captured != 1 || resumedReceipt.Duplicates != 0 || resumedReceipt.More {
		t.Fatalf("sync after SQLCipher close/reopen = %d %s; want one resumed synthetic capture", resumed.Code, resumed.Body.String())
	}
	if provider.historyCallCount() != providerCallsBeforeReopen {
		t.Fatalf("history page requests after reopen = %d, want no refetch of checkpointed provider page (%d)", provider.historyCallCount(), providerCallsBeforeReopen)
	}
	recoveredState, err := reopened.LoadHistoryState(ctx, owner.OwnerID, fingerprint)
	if err != nil || recoveredState.StartHistoryID != "102" || len(recoveredState.PendingThreadIDs) != 0 {
		t.Fatalf("history state after reopen resume = %+v, %v; want advanced cursor 102 and no pending work", recoveredState, err)
	}

	list := serveGmailHistoryRequest(t, restartedHandler, http.MethodGet, "/api/v1/gmail/sources?limit=10", "")
	var listed gmailSourceListResponse
	if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &listed) != nil || len(listed.Sources) != 1 || listed.Sources[0].SHA256 == "" {
		t.Fatalf("source list after reopen = %d %s; want one exact persisted digest", list.Code, list.Body.String())
	}
	source := listed.Sources[0]
	readback := serveGmailHistoryRequest(t, restartedHandler, http.MethodGet, "/api/v1/gmail/sources/"+source.SourceRef, "")
	var detail gmailSourceDetailResponse
	if readback.Code != http.StatusOK || json.Unmarshal(readback.Body.Bytes(), &detail) != nil || detail.Source.SHA256 != source.SHA256 ||
		len(detail.Thread.Messages) != 1 || detail.Thread.Messages[0].BodyText != "[SYNTHETIC] Recovered source passage." {
		t.Fatalf("owner source readback after reopen = %d %s; want exact synthetic source bytes and digest", readback.Code, readback.Body.String())
	}

	// A provider replay after the restart must deduplicate the immutable source
	// and advance only the new history checkpoint.
	provider.setProfileHistoryID("103")
	provider.setHistoryPage("102", `{"historyId":"103","history":[{"messagesAdded":[{"message":{"id":"message-1","threadId":"thread-1"}}]}]}`)
	replay := serveGmailHistoryRequest(t, restartedHandler, http.MethodPost, "/api/v1/gmail/sync", string(selectionBody))
	var replayReceipt gmail.HistoryReceipt
	if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &replayReceipt) != nil || replayReceipt.Captured != 0 || replayReceipt.Duplicates != 1 {
		t.Fatalf("replayed provider event after reopen = %d %s; want captured=0 duplicates=1", replay.Code, replay.Body.String())
	}
	if afterReplay, err := restartedClient.ListSources(ctx, owner, 10); err != nil || len(afterReplay) != 1 || afterReplay[0].SourceRef != source.SourceRef || afterReplay[0].SHA256 != source.SHA256 {
		t.Fatalf("source index after replay = %+v, %v; want the same one immutable source reference", afterReplay, err)
	}

	wakePath := "/api/v1/gmail/sources/" + source.SourceRef + "/wake"
	wake := serveGmailHistoryRequest(t, restartedHandler, http.MethodPost, wakePath, `{"confirm_reference_only":true}`)
	var wakeReceipt gmailSourceWakeResponse
	if wake.Code != http.StatusCreated || json.Unmarshal(wake.Body.Bytes(), &wakeReceipt) != nil || !wakeReceipt.SessionOnly ||
		wakeReceipt.SourceRef != source.SourceRef || wakeReceipt.SourceSHA256 != source.SHA256 ||
		strings.Contains(wake.Body.String(), "Recovered source passage") || strings.Contains(wake.Body.String(), "thread-1") {
		t.Fatalf("reference-only wake for reopened source = %d %s; want exact digest metadata without message content or provider ID", wake.Code, wake.Body.String())
	}
	duplicateWake := serveGmailHistoryRequest(t, restartedHandler, http.MethodPost, wakePath, `{"confirm_reference_only":true}`)
	var duplicateWakeReceipt gmailSourceWakeResponse
	if duplicateWake.Code != http.StatusOK || json.Unmarshal(duplicateWake.Body.Bytes(), &duplicateWakeReceipt) != nil ||
		!duplicateWakeReceipt.Duplicate || duplicateWakeReceipt.EventID != wakeReceipt.EventID {
		t.Fatalf("same-session reference wake replay = %d %s; want same event ID and duplicate receipt", duplicateWake.Code, duplicateWake.Body.String())
	}
	wakes := restartedHandler.(*closeableHandler).api.wakes.Overview()
	if len(wakes.Events) != 1 || wakes.Events[0].Kind != "email.message.received" || wakes.Events[0].Source != "gmail.connector" ||
		wakes.Events[0].ExternalID != source.SourceRef || wakes.Events[0].Body != "" || !wakes.Events[0].ReferenceOnly ||
		wakes.Events[0].ReferencedPayloadSHA256 != source.SHA256 || strings.Contains(wakes.Events[0].Subject, "Recovered source passage") {
		t.Fatalf("wake coordinator after persisted-source handoff = %+v; want one metadata-only event bound to the exact source digest", wakes.Events)
	}
	if _, err := restartedHandler.(*closeableHandler).api.wakes.WakeAnalysisPacket(wakes.WakeRequests[0].ID); err != agentcontext.ErrWakeAnalysisReferenceOnly {
		t.Fatalf("reference wake analysis packet error = %v, want reference-only refusal", err)
	}
	if status, err := reopened.Status(ctx); err != nil || status.RealDataImportAllowed {
		t.Fatalf("candidate store status after synthetic Gmail flow = %+v, %v; real-data import must remain disabled", status, err)
	}
}

func openGmailHistorySQLCipherStore(t *testing.T, ctx context.Context, databasePath string, key []byte, existing bool) (privatepersonal.Store, *sqlcipher.Connector) {
	t.Helper()
	var connector *sqlcipher.Connector
	var err error
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("create synthetic SQLCipher connector(existing=%t): %v", existing, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("open synthetic-only SQLCipher candidate(existing=%t): %v", existing, err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close synthetic privatepersonal store: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Errorf("close synthetic SQLCipher connector: %v", err)
		}
	})
	return store, connector
}

func assertGmailHistoryStoreSynthetic(t *testing.T, ctx context.Context, store privatepersonal.Store) {
	t.Helper()
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed ||
		!strings.HasPrefix(status.EngineVersion, privatepersonal.RequiredSQLCipherVersion) {
		t.Fatalf("privatepersonal.Status() = %+v, %v; want SQLCipher candidate, synthetic-only, and real-data import disabled", status, err)
	}
}

func newSyntheticGmailClient(t *testing.T, store gmail.ProtectedMailboxStore, credentials credentialvault.Store, owner gmail.OwnerSession) *gmail.Client {
	t.Helper()
	client, err := gmail.NewClient(gmail.Config{
		ClientID: "synthetic-owner-consent.apps.googleusercontent.com", Credentials: credentials, Mailbox: store,
		Browser: syntheticGmailBrowser{}, OwnerSessions: syntheticGmailSessionValidator{owner: owner},
		HTTPTimeout: 2 * time.Second, Now: func() time.Time { return time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("construct fake-provider Gmail client: %v", err)
	}
	return client
}

func serveGmailHistoryRequest(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(method, path, body))
	return response
}

type syntheticGmailBrowser struct{}

func (syntheticGmailBrowser) OpenURL(context.Context, string) error { return nil }

type syntheticGmailSessionValidator struct{ owner gmail.OwnerSession }

func (validator syntheticGmailSessionValidator) ValidateOwnerSession(_ context.Context, owner gmail.OwnerSession) error {
	if owner != validator.owner {
		return gmail.ErrOwnerSessionInvalid
	}
	return nil
}

type syntheticGmailCredentials struct {
	mu    sync.Mutex
	items map[credentialvault.Binding][]byte
}

func newSyntheticGmailCredentials() *syntheticGmailCredentials {
	return &syntheticGmailCredentials{items: make(map[credentialvault.Binding][]byte)}
}

func syntheticGmailCredentialBinding(owner gmail.OwnerSession, fingerprint string) credentialvault.Binding {
	return credentialvault.Binding{OwnerID: owner.OwnerID, ProviderID: gmail.ProviderID, AccountFingerprint: fingerprint, Purpose: "gmail_oauth_token_bundle"}
}

func (credentials *syntheticGmailCredentials) Load(_ context.Context, binding credentialvault.Binding) ([]byte, error) {
	if err := binding.Validate(); err != nil {
		return nil, err
	}
	credentials.mu.Lock()
	defer credentials.mu.Unlock()
	value, ok := credentials.items[binding]
	if !ok {
		return nil, credentialvault.ErrNotFound
	}
	return append([]byte(nil), value...), nil
}

func (credentials *syntheticGmailCredentials) Save(_ context.Context, binding credentialvault.Binding, value []byte) error {
	if err := binding.Validate(); err != nil {
		return err
	}
	credentials.mu.Lock()
	defer credentials.mu.Unlock()
	credentials.items[binding] = append([]byte(nil), value...)
	return nil
}

func (credentials *syntheticGmailCredentials) Delete(_ context.Context, binding credentialvault.Binding) error {
	if err := binding.Validate(); err != nil {
		return err
	}
	credentials.mu.Lock()
	defer credentials.mu.Unlock()
	if _, ok := credentials.items[binding]; !ok {
		return credentialvault.ErrNotFound
	}
	delete(credentials.items, binding)
	return nil
}

type syntheticGmailHistoryTransport struct {
	mu                 sync.Mutex
	profileHistoryID   string
	historyPages       map[string]string
	historyCalls       int
	fullThreadFailures int
}

func (provider *syntheticGmailHistoryTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := request.Context().Err(); err != nil {
		return nil, err
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if request.URL.Host != "gmail.googleapis.com" || request.Method != http.MethodGet {
		return nil, fmt.Errorf("synthetic transport rejected unexpected request %s %s", request.Method, request.URL.Redacted())
	}
	if request.Header.Get("Authorization") != "Bearer synthetic-access-token" || request.URL.Query().Has("access_token") {
		return syntheticGmailResponse(request, http.StatusUnauthorized, `{}`), nil
	}
	switch request.URL.Path {
	case "/gmail/v1/users/me/profile":
		return syntheticGmailResponse(request, http.StatusOK, fmt.Sprintf(`{"emailAddress":"synthetic@example.test","historyId":%q}`, provider.profileHistoryID)), nil
	case "/gmail/v1/users/me/threads":
		return syntheticGmailResponse(request, http.StatusOK, `{"threads":[]}`), nil
	case "/gmail/v1/users/me/history":
		provider.historyCalls++
		page, ok := provider.historyPages[request.URL.Query().Get("startHistoryId")]
		if !ok {
			return syntheticGmailResponse(request, http.StatusOK, fmt.Sprintf(`{"historyId":%q,"history":[]}`, provider.profileHistoryID)), nil
		}
		return syntheticGmailResponse(request, http.StatusOK, page), nil
	case "/gmail/v1/users/me/threads/thread-1":
		switch request.URL.Query().Get("format") {
		case "metadata":
			return syntheticGmailResponse(request, http.StatusOK, syntheticGmailMetadataThread()), nil
		case "full":
			if provider.fullThreadFailures > 0 {
				provider.fullThreadFailures--
				response := syntheticGmailResponse(request, http.StatusServiceUnavailable, `{}`)
				response.Header.Set("Retry-After", "0")
				return response, nil
			}
			return syntheticGmailResponse(request, http.StatusOK, syntheticGmailFullThread()), nil
		}
	}
	return syntheticGmailResponse(request, http.StatusNotFound, `{}`), nil
}

func (provider *syntheticGmailHistoryTransport) setProfileHistoryID(value string) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	provider.profileHistoryID = value
}

func (provider *syntheticGmailHistoryTransport) setHistoryPage(startID, page string) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if provider.historyPages == nil {
		provider.historyPages = make(map[string]string)
	}
	provider.historyPages[startID] = page
}

func (provider *syntheticGmailHistoryTransport) setFullThreadFailures(count int) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	provider.fullThreadFailures = count
}

func (provider *syntheticGmailHistoryTransport) historyCallCount() int {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	return provider.historyCalls
}

func syntheticGmailResponse(request *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: request}
}

func syntheticGmailMetadataThread() string {
	date := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC).Format(time.RFC1123Z)
	internalDate := fmt.Sprintf("%d", time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC).UnixMilli())
	return fmt.Sprintf(`{"id":"thread-1","messages":[{"id":"message-1","threadId":"thread-1","labelIds":["INBOX"],"internalDate":%q,"payload":{"headers":[{"name":"From","value":"Synthetic sender <sender@example.test>"},{"name":"Subject","value":"[SYNTHETIC] Resume checkpoint"},{"name":"Date","value":%q}]}}]}`, internalDate, date)
}

func syntheticGmailFullThread() string {
	date := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC).Format(time.RFC1123Z)
	internalDate := fmt.Sprintf("%d", time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC).UnixMilli())
	body := "[SYNTHETIC] Recovered source passage."
	encodedBody := base64.RawURLEncoding.EncodeToString([]byte(body))
	return fmt.Sprintf(`{"id":"thread-1","historyId":"102","messages":[{"id":"message-1","threadId":"thread-1","labelIds":["INBOX"],"internalDate":%q,"payload":{"mimeType":"text/plain","headers":[{"name":"From","value":"Synthetic sender <sender@example.test>"},{"name":"Subject","value":"[SYNTHETIC] Resume checkpoint"},{"name":"Date","value":%q}],"body":{"data":%q,"size":%d}}}]}`, internalDate, date, encodedBody, len(body))
}

var _ credentialvault.Store = (*syntheticGmailCredentials)(nil)
var _ http.RoundTripper = (*syntheticGmailHistoryTransport)(nil)
