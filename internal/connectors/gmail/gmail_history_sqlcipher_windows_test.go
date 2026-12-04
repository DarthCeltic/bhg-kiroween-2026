//go:build windows && cgo && bhg_sqlcipher

package gmail_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

const (
	syntheticGmailOwnerID   = "sid:S-1-5-21-100-200-300-1001"
	syntheticGmailSessionID = "synthetic-history-reopen-session"
	syntheticThreadID       = "synthetic-history-thread-001"
	syntheticMessageID      = "synthetic-history-message-001"
)

// TestF17GmailHistoryCursorAndSourceSurviveSQLCipherReopen verifies the
// connector's cursor and exact source recovery against the synthetic-only
// SQLCipher privatepersonal store. Its provider is an in-process RoundTripper;
// the browser fake calls only the connector's 127.0.0.1 callback. This is not
// Google consent, a real mailbox run, or product-vault qualification.
func TestF17GmailHistoryCursorAndSourceSurviveSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-gmail-history-reopen.sqlcipher")
	firstKey := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer wipeSyntheticBytes(firstKey)
	firstStore, firstDB, firstConnector := openSyntheticGmailStore(t, ctx, databasePath, firstKey, false)
	assertSyntheticGmailStoreStatus(t, ctx, firstStore)

	provider := &syntheticGmailProvider{
		profileHistoryID: "101",
		historyResponse:  `{"historyId":"102","history":[{"messagesAdded":[{"message":{"id":"synthetic-history-message-001","threadId":"synthetic-history-thread-001"}}]}]}`,
	}
	priorTransport := http.DefaultTransport
	http.DefaultTransport = provider
	t.Cleanup(func() { http.DefaultTransport = priorTransport })

	now := time.Date(2026, time.November, 3, 9, 0, 0, 0, time.UTC)
	owner := gmail.OwnerSession{OwnerID: syntheticGmailOwnerID, SessionID: syntheticGmailSessionID}
	sessions := syntheticGmailOwnerSessions{owner: owner}
	browser := &syntheticLoopbackBrowser{}
	firstClient := newSyntheticSQLCipherGmailClient(t, firstStore, browser, sessions, func() time.Time { return now })
	flow, err := firstClient.StartConnect(ctx, owner)
	if err != nil {
		t.Fatalf("StartConnect(synthetic owner) = %v, want a local callback flow", err)
	}
	connected, err := firstClient.WaitConnect(ctx, owner, flow.ID)
	if err != nil || connected.Permission != gmail.PermissionConnected || connected.Scope != gmail.ScopeReadOnly || !connected.RefreshStored {
		t.Fatalf("WaitConnect(synthetic PKCE callback) = %+v, %v; want read-only synthetic account", connected, err)
	}
	selection := gmail.Selection{
		After:            time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
		Before:           time.Date(2026, time.November, 4, 0, 0, 0, 0, time.UTC),
		LabelIDs:         []string{"INBOX"},
		MaxThreads:       gmail.DefaultPageSize,
		AttachmentPolicy: "excluded",
	}

	initial, err := firstClient.SyncHistory(ctx, owner, selection)
	if err != nil || initial.Captured != 1 || initial.Duplicates != 0 || initial.More {
		t.Fatalf("SyncHistory(initial bounded synthetic selection) = %+v, %v; want one selected source and complete cursor", initial, err)
	}
	provider.setHistory("102", `{"historyId":"102","history":[{"messagesAdded":[{"message":{"id":"synthetic-history-message-001","threadId":"synthetic-history-thread-001"}}]}]}`)
	firstReplay, err := firstClient.SyncHistory(ctx, owner, selection)
	if err != nil || firstReplay.Captured != 0 || firstReplay.Duplicates != 1 || firstReplay.More {
		t.Fatalf("SyncHistory(repeated synthetic event before restart) = %+v, %v; want one deduplicated source", firstReplay, err)
	}
	stateBeforeRestart, err := firstStore.LoadHistoryState(ctx, owner.OwnerID, connected.Fingerprint)
	if err != nil || stateBeforeRestart.StartHistoryID != "102" || stateBeforeRestart.PageToken != "" ||
		stateBeforeRestart.NextPageToken != "" || stateBeforeRestart.TargetHistoryID != "" || len(stateBeforeRestart.PendingThreadIDs) != 0 || stateBeforeRestart.SelectionSHA256 == "" {
		t.Fatalf("LoadHistoryState(before restart) = %+v, %v; want exact completed cursor 102 bound to selection", stateBeforeRestart, err)
	}
	sourcesBeforeRestart, err := firstClient.ListSources(ctx, owner, 10)
	if err != nil || len(sourcesBeforeRestart) != 1 {
		t.Fatalf("ListSources(before restart) = %+v, %v; want one captured synthetic source", sourcesBeforeRestart, err)
	}
	sourceBeforeRestart, err := firstClient.ReadSource(ctx, owner, connected.Fingerprint, sourcesBeforeRestart[0].SourceRef)
	if err != nil || len(sourceBeforeRestart.Messages) != 1 || sourceBeforeRestart.SHA256 != sourcesBeforeRestart[0].SHA256 {
		t.Fatalf("ReadSource(before restart) = %+v, %v; want exact source digest and one message", sourceBeforeRestart, err)
	}
	if !strings.Contains(sourceBeforeRestart.Messages[0].BodyText, "[SYNTHETIC] Exact history recovery passage.") {
		t.Fatalf("ReadSource(before restart) body = %q; want the fixed synthetic passage", sourceBeforeRestart.Messages[0].BodyText)
	}
	assertSyntheticGmailStoreStatus(t, ctx, firstStore)

	closeSyntheticGmailStore(t, firstStore, firstDB, firstConnector)

	reopenKey := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer wipeSyntheticBytes(reopenKey)
	reopenedStore, reopenedDB, reopenedConnector := openSyntheticGmailStore(t, ctx, databasePath, reopenKey, true)
	assertSyntheticGmailStoreStatus(t, ctx, reopenedStore)
	reopenedClient := newSyntheticSQLCipherGmailClient(t, reopenedStore, browser, sessions, func() time.Time { return now })
	stateAfterRestart, err := reopenedStore.LoadHistoryState(ctx, owner.OwnerID, connected.Fingerprint)
	if err != nil || !reflect.DeepEqual(stateAfterRestart, stateBeforeRestart) {
		t.Fatalf("LoadHistoryState(after reopen) = %+v, %v; want exact cursor and selection binding %+v", stateAfterRestart, err, stateBeforeRestart)
	}
	sourcesAfterRestart, err := reopenedClient.ListSources(ctx, owner, 10)
	if err != nil || !reflect.DeepEqual(sourcesAfterRestart, sourcesBeforeRestart) {
		t.Fatalf("ListSources(after reopen) = %+v, %v; want exact source reference/digest metadata %+v", sourcesAfterRestart, err, sourcesBeforeRestart)
	}
	sourceAfterRestart, err := reopenedClient.ReadSource(ctx, owner, connected.Fingerprint, sourcesBeforeRestart[0].SourceRef)
	if err != nil || !reflect.DeepEqual(sourceAfterRestart, sourceBeforeRestart) {
		t.Fatalf("ReadSource(after reopen) = %+v, %v; want exact synthetic source and byte-derived digest %+v", sourceAfterRestart, err, sourceBeforeRestart)
	}

	provider.setHistory("103", `{"historyId":"103","history":[{"messagesAdded":[{"message":{"id":"synthetic-history-message-001","threadId":"synthetic-history-thread-001"}}]}]}`)
	replayAfterRestart, err := reopenedClient.SyncHistory(ctx, owner, selection)
	if err != nil || replayAfterRestart.Captured != 0 || replayAfterRestart.Duplicates != 1 || replayAfterRestart.More {
		t.Fatalf("SyncHistory(exact event replay after SQLCipher reopen) = %+v, %v; want deduplicated source without a second capture", replayAfterRestart, err)
	}
	stateAfterReplay, err := reopenedStore.LoadHistoryState(ctx, owner.OwnerID, connected.Fingerprint)
	if err != nil || stateAfterReplay.StartHistoryID != "103" || stateAfterReplay.SelectionSHA256 != stateBeforeRestart.SelectionSHA256 ||
		stateAfterReplay.PageToken != "" || stateAfterReplay.NextPageToken != "" || stateAfterReplay.TargetHistoryID != "" || len(stateAfterReplay.PendingThreadIDs) != 0 {
		t.Fatalf("LoadHistoryState(after replay) = %+v, %v; want cursor 103 and unchanged selection binding", stateAfterReplay, err)
	}
	sourcesAfterReplay, err := reopenedClient.ListSources(ctx, owner, 10)
	if err != nil || !reflect.DeepEqual(sourcesAfterReplay, sourcesBeforeRestart) {
		t.Fatalf("ListSources(after replay) = %+v, %v; want one unchanged source reference and digest", sourcesAfterReplay, err)
	}

	// A checkpointed page token must survive another store reopen. If the
	// provider returns that same token as its successor, reject the loop before
	// committing any of the repeated page's sources or advancing the cursor.
	repeatedPageState := stateAfterReplay
	repeatedPageState.PageToken = "synthetic-repeated-history-token"
	repeatedPageState.TargetHistoryID = "104"
	if _, err := reopenedStore.CommitHistoryPage(ctx, owner.OwnerID, connected.Fingerprint, stateAfterReplay, repeatedPageState, nil); err != nil {
		t.Fatalf("checkpoint first synthetic history page token: %v", err)
	}
	closeSyntheticGmailStore(t, reopenedStore, reopenedDB, reopenedConnector)
	thirdKey := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer wipeSyntheticBytes(thirdKey)
	reopenedStore, reopenedDB, reopenedConnector = openSyntheticGmailStore(t, ctx, databasePath, thirdKey, true)
	reopenedClient = newSyntheticSQLCipherGmailClient(t, reopenedStore, browser, sessions, func() time.Time { return now })
	provider.setHistory("104", `{"historyId":"104","nextPageToken":"synthetic-repeated-history-token","history":[{"messagesAdded":[{"message":{"id":"synthetic-history-message-001","threadId":"synthetic-history-thread-001"}}]}]}`)
	if receipt, err := reopenedClient.SyncHistory(ctx, owner, selection); !errors.Is(err, gmail.ErrProviderResponseInvalid) || receipt != (gmail.HistoryReceipt{}) {
		t.Fatalf("SyncHistory(repeated token after SQLCipher reopen) = %+v, %v; want fail-closed empty receipt", receipt, err)
	}
	stateAfterRejectedPage, err := reopenedStore.LoadHistoryState(ctx, owner.OwnerID, connected.Fingerprint)
	if err != nil || !reflect.DeepEqual(stateAfterRejectedPage, repeatedPageState) {
		t.Fatalf("LoadHistoryState(after repeated token) = %+v, %v; want unchanged checkpoint %+v", stateAfterRejectedPage, err, repeatedPageState)
	}
	if sources, err := reopenedClient.ListSources(ctx, owner, 10); err != nil || !reflect.DeepEqual(sources, sourcesBeforeRestart) {
		t.Fatalf("ListSources(after repeated token) = %+v, %v; want only the original captured source", sources, err)
	}

	// A later well-formed page resumes from the same protected token and
	// deduplicates the existing source exactly once.
	provider.setHistory("104", `{"historyId":"104","history":[{"messagesAdded":[{"message":{"id":"synthetic-history-message-001","threadId":"synthetic-history-thread-001"}}]}]}`)
	recoveredPage, err := reopenedClient.SyncHistory(ctx, owner, selection)
	if err != nil || recoveredPage.Captured != 0 || recoveredPage.Duplicates != 1 || recoveredPage.More || recoveredPage.FullResync {
		t.Fatalf("SyncHistory(valid page after rejected replay) = %+v, %v; want one deduplicated source and completed incremental cursor", recoveredPage, err)
	}
	stateAfterRecovery, err := reopenedStore.LoadHistoryState(ctx, owner.OwnerID, connected.Fingerprint)
	if err != nil || stateAfterRecovery.StartHistoryID != "104" || stateAfterRecovery.PageToken != "" ||
		stateAfterRecovery.NextPageToken != "" || stateAfterRecovery.TargetHistoryID != "" || len(stateAfterRecovery.PendingThreadIDs) != 0 ||
		stateAfterRecovery.SelectionSHA256 != stateBeforeRestart.SelectionSHA256 {
		t.Fatalf("LoadHistoryState(after valid page) = %+v, %v; want completed cursor 104 with the same selection binding", stateAfterRecovery, err)
	}
	if sources, err := reopenedClient.ListSources(ctx, owner, 10); err != nil || !reflect.DeepEqual(sources, sourcesBeforeRestart) {
		t.Fatalf("ListSources(after valid page) = %+v, %v; want the same one immutable source", sources, err)
	}

	providerCallsBeforeRevocation := provider.callCount()
	if err := reopenedStore.SetAccountPermission(ctx, owner.OwnerID, connected.Fingerprint, gmail.PermissionReconsentRequired); err != nil {
		t.Fatalf("SetAccountPermission(synthetic revoked/expired state) = %v", err)
	}
	if _, err := reopenedClient.SyncHistory(ctx, owner, selection); !errors.Is(err, gmail.ErrConsentRequired) {
		t.Fatalf("SyncHistory(after persisted permission loss) = %v, want ErrConsentRequired", err)
	}
	if got := provider.callCount(); got != providerCallsBeforeRevocation {
		t.Fatalf("SyncHistory(after persisted permission loss) reached provider: calls %d -> %d", providerCallsBeforeRevocation, got)
	}
	if err := reopenedStore.SetAccountPermission(ctx, owner.OwnerID, connected.Fingerprint, gmail.PermissionConnected); err != nil {
		t.Fatalf("SetAccountPermission(temporary synthetic readback) = %v", err)
	}
	stateAfterDeniedSync, err := reopenedStore.LoadHistoryState(ctx, owner.OwnerID, connected.Fingerprint)
	if err != nil || !reflect.DeepEqual(stateAfterDeniedSync, stateAfterRecovery) {
		t.Fatalf("LoadHistoryState(after denied sync) = %+v, %v; want no cursor or pending-page mutation %+v", stateAfterDeniedSync, err, stateAfterRecovery)
	}
	if err := reopenedStore.SetAccountPermission(ctx, owner.OwnerID, connected.Fingerprint, gmail.PermissionReconsentRequired); err != nil {
		t.Fatalf("SetAccountPermission(restore synthetic permission-loss state) = %v", err)
	}
	assertSyntheticGmailStoreStatus(t, ctx, reopenedStore)
	if browser.callCount() != 1 {
		t.Fatalf("synthetic browser calls = %d; want one test-only OAuth callback and no post-reopen/revocation relaunch", browser.callCount())
	}
	closeSyntheticGmailStore(t, reopenedStore, reopenedDB, reopenedConnector)
}

func newSyntheticSQLCipherGmailClient(t *testing.T, store privatepersonal.Store, browser gmail.BrowserOpener, sessions gmail.OwnerSessionValidator, now func() time.Time) *gmail.Client {
	t.Helper()
	client, err := gmail.NewClient(gmail.Config{
		ClientID:      "synthetic-desktop-client.apps.googleusercontent.com",
		Credentials:   store,
		Mailbox:       store,
		Browser:       browser,
		OwnerSessions: sessions,
		FlowTimeout:   2 * time.Second,
		HTTPTimeout:   2 * time.Second,
		Now:           now,
	})
	if err != nil {
		t.Fatalf("NewClient(synthetic SQLCipher dependencies) = %v", err)
	}
	return client
}

func openSyntheticGmailStore(t *testing.T, ctx context.Context, path string, key []byte, existing bool) (privatepersonal.Store, *sql.DB, *sqlcipher.Connector) {
	t.Helper()
	var connector *sqlcipher.Connector
	var err error
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(path, key)
	} else {
		connector, err = sqlcipher.NewConnector(path, key)
	}
	if err != nil {
		t.Fatalf("SQLCipher connector(existing=%t) = %v", existing, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("privatepersonal.Open(synthetic SQLCipher store) = %v", err)
	}
	t.Cleanup(func() { _ = store.Close(); _ = database.Close(); _ = connector.Close() })
	return store, database, connector
}

func assertSyntheticGmailStoreStatus(t *testing.T, ctx context.Context, store privatepersonal.Store) {
	t.Helper()
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("SQLCipher store status = %+v, %v; want synthetic-only unqualified and real-data import disabled", status, err)
	}
}

func closeSyntheticGmailStore(t *testing.T, store privatepersonal.Store, database *sql.DB, connector *sqlcipher.Connector) {
	t.Helper()
	if err := store.Close(); err != nil {
		t.Fatalf("privatepersonal store.Close() = %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("sql.DB.Close() = %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("SQLCipher connector.Close() = %v", err)
	}
}

func wipeSyntheticBytes(value []byte) {
	for index := range value {
		value[index] = 0
	}
}

type syntheticGmailOwnerSessions struct{ owner gmail.OwnerSession }

func (sessions syntheticGmailOwnerSessions) ValidateOwnerSession(_ context.Context, owner gmail.OwnerSession) error {
	if owner != sessions.owner {
		return gmail.ErrOwnerSessionInvalid
	}
	return nil
}

func (sessions syntheticGmailOwnerSessions) WithValidOwnerSession(ctx context.Context, owner gmail.OwnerSession, commit func() error) error {
	if err := sessions.ValidateOwnerSession(ctx, owner); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return commit()
}

type syntheticLoopbackBrowser struct {
	mu    sync.Mutex
	calls int
}

func (browser *syntheticLoopbackBrowser) OpenURL(ctx context.Context, target string) error {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "accounts.google.com" || parsed.Path != "/o/oauth2/v2/auth" {
		return fmt.Errorf("unexpected synthetic authorization URL")
	}
	query := parsed.Query()
	if query.Get("scope") != gmail.ScopeReadOnly || query.Get("code_challenge_method") != "S256" ||
		query.Get("state") == "" || query.Get("code_challenge") == "" {
		return fmt.Errorf("synthetic OAuth request did not use read-only PKCE state")
	}
	callback, err := url.Parse(query.Get("redirect_uri"))
	if err != nil || callback.Scheme != "http" || callback.Hostname() != "127.0.0.1" || callback.Path != "/oauth2callback" {
		return fmt.Errorf("synthetic OAuth callback is not loopback-bound")
	}
	callbackQuery := callback.Query()
	callbackQuery.Set("state", query.Get("state"))
	callbackQuery.Set("code", "synthetic-authorization-code")
	callback.RawQuery = callbackQuery.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, callback.String(), nil)
	if err != nil {
		return err
	}
	localClient := &http.Client{
		Transport:     &http.Transport{Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       2 * time.Second,
	}
	response, err := localClient.Do(request)
	if err != nil {
		return fmt.Errorf("synthetic loopback callback failed: %w", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		return fmt.Errorf("synthetic loopback callback status = %d", response.StatusCode)
	}
	browser.mu.Lock()
	browser.calls++
	browser.mu.Unlock()
	return nil
}

func (browser *syntheticLoopbackBrowser) callCount() int {
	browser.mu.Lock()
	defer browser.mu.Unlock()
	return browser.calls
}

type syntheticGmailProvider struct {
	mu               sync.Mutex
	calls            int
	historyCalls     int
	profileHistoryID string
	historyResponse  string
}

func (provider *syntheticGmailProvider) setHistory(profileHistoryID, historyResponse string) {
	provider.mu.Lock()
	provider.profileHistoryID = profileHistoryID
	provider.historyResponse = historyResponse
	provider.mu.Unlock()
}

func (provider *syntheticGmailProvider) callCount() int {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	return provider.calls
}

func (provider *syntheticGmailProvider) RoundTrip(request *http.Request) (*http.Response, error) {
	provider.mu.Lock()
	provider.calls++
	defer provider.mu.Unlock()
	if request.URL.Host == "oauth2.googleapis.com" && request.URL.Path == "/token" && request.Method == http.MethodPost {
		body, err := io.ReadAll(io.LimitReader(request.Body, 4096))
		if err != nil {
			return nil, err
		}
		values, err := url.ParseQuery(string(body))
		if err != nil || values.Get("client_secret") != "" || values.Get("client_id") != "synthetic-desktop-client.apps.googleusercontent.com" {
			return nil, fmt.Errorf("unexpected synthetic OAuth token request")
		}
		if values.Get("grant_type") != "authorization_code" || values.Get("code_verifier") == "" || values.Get("code") != "synthetic-authorization-code" {
			return nil, fmt.Errorf("synthetic OAuth exchange did not bind the loopback code to PKCE")
		}
		return syntheticHTTPResponse(request, http.StatusOK,
			`{"access_token":"synthetic-access-token","refresh_token":"synthetic-refresh-token","token_type":"Bearer","expires_in":3600,"scope":"https://www.googleapis.com/auth/gmail.readonly"}`), nil
	}
	if request.URL.Host != "gmail.googleapis.com" || request.Method != http.MethodGet ||
		request.Header.Get("Authorization") != "Bearer synthetic-access-token" {
		return nil, fmt.Errorf("unexpected synthetic provider request")
	}
	switch request.URL.Path {
	case "/gmail/v1/users/me/profile":
		return syntheticHTTPResponse(request, http.StatusOK, fmt.Sprintf(`{"emailAddress":"synthetic-owner@example.test","historyId":%q}`, provider.profileHistoryID)), nil
	case "/gmail/v1/users/me/threads":
		return syntheticHTTPResponse(request, http.StatusOK, `{"threads":[{"id":"synthetic-history-thread-001"}]}`), nil
	case "/gmail/v1/users/me/threads/" + syntheticThreadID:
		switch request.URL.Query().Get("format") {
		case "metadata":
			return syntheticHTTPResponse(request, http.StatusOK, syntheticMetadataThreadJSON()), nil
		case "full":
			return syntheticHTTPResponse(request, http.StatusOK, syntheticFullThreadJSON()), nil
		default:
			return syntheticHTTPResponse(request, http.StatusBadRequest, `{}`), nil
		}
	case "/gmail/v1/users/me/history":
		provider.historyCalls++
		if provider.historyResponse == "" {
			return nil, fmt.Errorf("synthetic history response was not configured")
		}
		return syntheticHTTPResponse(request, http.StatusOK, provider.historyResponse), nil
	default:
		return nil, fmt.Errorf("unexpected synthetic Gmail endpoint %q", request.URL.Path)
	}
}

func syntheticHTTPResponse(request *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    request,
	}
}

func syntheticMetadataThreadJSON() string {
	date := time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC)
	return fmt.Sprintf(`{"id":%q,"messages":[{"id":%q,"threadId":%q,"labelIds":["INBOX"],"internalDate":%q,"payload":{"headers":[{"name":"From","value":"Synthetic Sender <sender@example.test>"},{"name":"Subject","value":"[SYNTHETIC] Agreement update"},{"name":"Date","value":"Mon, 02 Nov 2026 12:00:00 +0000"}]}}]}`,
		syntheticThreadID, syntheticMessageID, syntheticThreadID, fmt.Sprintf("%d", date.UnixMilli()))
}

func syntheticFullThreadJSON() string {
	date := time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC)
	body := "[SYNTHETIC] Exact history recovery passage."
	encoded := base64.RawURLEncoding.EncodeToString([]byte(body))
	return fmt.Sprintf(`{"id":%q,"historyId":"101","messages":[{"id":%q,"threadId":%q,"labelIds":["INBOX"],"internalDate":%q,"payload":{"mimeType":"text/plain","headers":[{"name":"From","value":"Synthetic Sender <sender@example.test>"},{"name":"Subject","value":"[SYNTHETIC] Agreement update"},{"name":"Date","value":"Mon, 02 Nov 2026 12:00:00 +0000"}],"body":{"data":%q,"size":%d}}}]}`,
		syntheticThreadID, syntheticMessageID, syntheticThreadID, fmt.Sprintf("%d", date.UnixMilli()), encoded, len(body))
}
