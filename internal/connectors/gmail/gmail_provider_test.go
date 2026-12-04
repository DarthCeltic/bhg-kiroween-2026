package gmail

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

type fakeBrowser struct {
	mu             sync.Mutex
	google         *fakeGoogle
	callback       bool
	replayCallback bool
	wrongState     bool
	consentError   string
	beforeCallback func()
	afterCallback  func()
	openedURL      string
	callbackStatus int
	callbackPath   string
	replayStatus   int
	replayPath     string
}

func (browser *fakeBrowser) OpenURL(ctx context.Context, target string) error {
	browser.mu.Lock()
	browser.openedURL = target
	browser.mu.Unlock()
	parsed, err := url.Parse(target)
	if err != nil {
		return err
	}
	query := parsed.Query()
	browser.google.mu.Lock()
	browser.google.challenge = query.Get("code_challenge")
	browser.google.mu.Unlock()
	if !browser.callback {
		return nil
	}
	state := query.Get("state")
	if browser.wrongState {
		state = strings.Repeat("x", len(state))
	}
	callback, err := url.Parse(query.Get("redirect_uri"))
	if err != nil {
		return err
	}
	callbackQuery := callback.Query()
	callbackQuery.Set("state", state)
	callbackQuery.Set("code", "synthetic-authorization-code")
	if browser.consentError != "" {
		callbackQuery.Set("error", browser.consentError)
	}
	callback.RawQuery = callbackQuery.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, callback.String(), nil)
	if err != nil {
		return err
	}
	if browser.beforeCallback != nil {
		browser.beforeCallback()
	}
	client := &http.Client{}
	if browser.replayCallback {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	if browser.replayCallback {
		_ = response.Body.Close()
		replayRequest, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, callback.String(), nil)
		if requestErr != nil {
			return requestErr
		}
		replay, replayErr := client.Do(replayRequest)
		if replayErr != nil {
			return replayErr
		}
		browser.mu.Lock()
		browser.replayStatus = replay.StatusCode
		browser.replayPath = replay.Request.URL.Path
		browser.mu.Unlock()
		completeURL, locationErr := replay.Location()
		_ = replay.Body.Close()
		if locationErr != nil {
			return locationErr
		}
		complete, completeErr := (&http.Client{}).Get(completeURL.String())
		if completeErr != nil {
			return completeErr
		}
		browser.mu.Lock()
		browser.callbackStatus = complete.StatusCode
		browser.callbackPath = complete.Request.URL.Path
		browser.mu.Unlock()
		_ = complete.Body.Close()
		if browser.afterCallback != nil {
			browser.afterCallback()
		}
		return nil
	}
	browser.mu.Lock()
	browser.callbackStatus = response.StatusCode
	browser.callbackPath = response.Request.URL.Path
	browser.mu.Unlock()
	_ = response.Body.Close()
	if browser.afterCallback != nil {
		browser.afterCallback()
	}
	return nil
}

type fakeGoogle struct {
	mu                          sync.Mutex
	externalCalls               int
	challenge                   string
	tokenCalls                  int
	refreshCalls                int
	profileCalls                int
	profileUnavailable          int
	threadListCalls             int
	threadListQueries           []url.Values
	threadGetCalls              int
	threadGetUnavailable        int
	permissionDeniedThreadGetAt int
	historyCalls                int
	attachmentCalls             int
	profileUnauthorized         bool
	permissionDenied            bool
	blockProfile                bool
	profileStarted              chan struct{}
	invalidGrant                bool
	tokenUnavailable            bool
	selectSecondPage            bool
	includeAttachment           bool
	expireHistory               bool
	denyThreadList              bool
	historyStatus               int
	profileHistoryID            string
	historyPages                []string
	threadResponse              string
}

func newFakeGoogle() *fakeGoogle { return &fakeGoogle{} }

func (google *fakeGoogle) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := request.Context().Err(); err != nil {
		return nil, err
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	google.externalCalls++
	if request.URL.RawQuery != "" {
		query := request.URL.Query()
		if query.Has("access_token") || query.Has("refresh_token") || query.Has("client_secret") {
			return responseFor(request, http.StatusBadRequest, `{}`), nil
		}
	}
	if request.URL.Host == "oauth2.googleapis.com" && request.URL.Path == "/token" {
		return google.tokenResponse(request)
	}
	if request.URL.Host != "gmail.googleapis.com" {
		return nil, fmt.Errorf("unexpected external request host %q", request.URL.Host)
	}
	if request.Method != http.MethodGet {
		return responseFor(request, http.StatusMethodNotAllowed, `{}`), nil
	}
	if request.Header.Get("Authorization") == "" || request.Header.Get("Authorization") == "Bearer " {
		return responseFor(request, http.StatusUnauthorized, `{}`), nil
	}
	if google.permissionDenied {
		google.permissionDenied = false
		return responseFor(request, http.StatusForbidden, `{"error":{"status":"PERMISSION_DENIED","reason":"insufficientPermissions","message":"[SYNTHETIC] provider detail must not escape"}}`), nil
	}
	if strings.Contains(request.URL.Path, "/attachments/") {
		google.attachmentCalls++
		return responseFor(request, http.StatusNotFound, `{}`), nil
	}
	switch request.URL.Path {
	case "/gmail/v1/users/me/profile":
		google.profileCalls++
		if google.profileUnavailable > 0 {
			google.profileUnavailable--
			return responseFor(request, http.StatusServiceUnavailable, `{}`), nil
		}
		if google.blockProfile {
			if google.profileStarted != nil {
				select {
				case <-google.profileStarted:
				default:
					close(google.profileStarted)
				}
			}
			<-request.Context().Done()
			return nil, request.Context().Err()
		}
		if google.profileUnauthorized {
			google.profileUnauthorized = false
			return responseFor(request, http.StatusUnauthorized, `{"error":{"status":"UNAUTHENTICATED"}}`), nil
		}
		historyID := google.profileHistoryID
		if historyID == "" {
			historyID = "101"
		}
		return responseFor(request, http.StatusOK, fmt.Sprintf(`{"emailAddress":"owner@example.test","historyId":%q}`, historyID)), nil
	case "/gmail/v1/users/me/threads":
		google.threadListCalls++
		query := request.URL.Query()
		google.threadListQueries = append(google.threadListQueries, query)
		if google.denyThreadList {
			google.denyThreadList = false
			return responseFor(request, http.StatusForbidden, `{"error":{"status":"PERMISSION_DENIED","reason":"insufficientPermissions","message":"[SYNTHETIC] permission revoked during resync"}}`), nil
		}
		if query.Get("q") == "" || query.Get("maxResults") == "" || !strings.Contains(query.Get("q"), "after:") || !strings.Contains(query.Get("q"), "before:") {
			return responseFor(request, http.StatusBadRequest, `{}`), nil
		}
		maxResults, _ := strconv.Atoi(query.Get("maxResults"))
		if maxResults < 1 || maxResults > MaxPageSize {
			return responseFor(request, http.StatusBadRequest, `{}`), nil
		}
		if query.Get("pageToken") != "" {
			return responseFor(request, http.StatusOK, `{"threads":[{"id":"thread-2"}]}`), nil
		}
		if google.selectSecondPage {
			return responseFor(request, http.StatusOK, `{"threads":[{"id":"thread-1"}],"nextPageToken":"synthetic-provider-page-token"}`), nil
		}
		return responseFor(request, http.StatusOK, `{"threads":[{"id":"thread-1"}]}`), nil
	case "/gmail/v1/users/me/threads/thread-1", "/gmail/v1/users/me/threads/thread-2":
		google.threadGetCalls++
		threadID := strings.TrimPrefix(request.URL.Path, "/gmail/v1/users/me/threads/")
		if google.permissionDeniedThreadGetAt > 0 && google.threadGetCalls == google.permissionDeniedThreadGetAt {
			google.permissionDeniedThreadGetAt = 0
			return responseFor(request, http.StatusForbidden, `{"error":{"status":"PERMISSION_DENIED","reason":"insufficientPermissions","message":"[SYNTHETIC] permission expired during sync; private detail must not escape"}}`), nil
		}
		if request.URL.Query().Get("format") == "metadata" {
			if google.threadGetUnavailable > 0 {
				google.threadGetUnavailable--
				return responseFor(request, http.StatusServiceUnavailable, `{}`), nil
			}
			return responseFor(request, http.StatusOK, metadataThreadJSON(threadID)), nil
		}
		if request.URL.Query().Get("format") == "full" {
			if google.threadResponse != "" {
				return responseFor(request, http.StatusOK, google.threadResponse), nil
			}
			return responseFor(request, http.StatusOK, fullThreadJSON(threadID, google.includeAttachment)), nil
		}
		return responseFor(request, http.StatusBadRequest, `{}`), nil
	case "/gmail/v1/users/me/history":
		google.historyCalls++
		if google.expireHistory {
			status := google.historyStatus
			if status == 0 {
				status = http.StatusNotFound
			}
			return responseFor(request, status, `{"error":{"status":"NOT_FOUND"}}`), nil
		}
		if len(google.historyPages) > 0 {
			payload := google.historyPages[0]
			google.historyPages = google.historyPages[1:]
			return responseFor(request, http.StatusOK, payload), nil
		}
		return responseFor(request, http.StatusOK, `{"historyId":"101","history":[]}`), nil
	default:
		return responseFor(request, http.StatusNotFound, `{}`), nil
	}
}

func (google *fakeGoogle) tokenResponse(request *http.Request) (*http.Response, error) {
	google.tokenCalls++
	data, _ := io.ReadAll(request.Body)
	defer wipe(data)
	form, _ := url.ParseQuery(string(data))
	if form.Has("client_secret") || form.Get("client_id") != "test-client.apps.googleusercontent.com" {
		return responseFor(request, http.StatusBadRequest, `{"error":"invalid_request"}`), nil
	}
	if google.tokenUnavailable {
		return responseFor(request, http.StatusServiceUnavailable, `{}`), nil
	}
	switch form.Get("grant_type") {
	case "authorization_code":
		verifier := form.Get("code_verifier")
		digest := sha256.Sum256([]byte(verifier))
		challenge := base64.RawURLEncoding.EncodeToString(digest[:])
		if form.Get("code") != "synthetic-authorization-code" || challenge != google.challenge || form.Get("redirect_uri") == "" {
			return responseFor(request, http.StatusBadRequest, `{"error":"invalid_grant"}`), nil
		}
		return responseFor(request, http.StatusOK, `{"access_token":"synthetic-access-token","refresh_token":"synthetic-refresh-token","token_type":"Bearer","expires_in":3600,"scope":"https://www.googleapis.com/auth/gmail.readonly"}`), nil
	case "refresh_token":
		google.refreshCalls++
		if google.invalidGrant {
			return responseFor(request, http.StatusBadRequest, `{"error":"invalid_grant"}`), nil
		}
		return responseFor(request, http.StatusOK, `{"access_token":"synthetic-refreshed-token","token_type":"Bearer","expires_in":3600}`), nil
	default:
		return responseFor(request, http.StatusBadRequest, `{"error":"unsupported_grant_type"}`), nil
	}
}

func TestOAuthTokenExchangeDoesNotRetryAmbiguousPost(t *testing.T) {
	google := &fakeGoogle{tokenUnavailable: true}
	client := makeTestClient(t, &fakeBrowser{google: google}, google, newFakeCredentialStore(), newFakeMailboxStore(), newFakeSessions(), time.Now, time.Second)
	_, err := client.requestToken(context.Background(), url.Values{
		"client_id":  {"test-client.apps.googleusercontent.com"},
		"code":       {"synthetic-authorization-code"},
		"grant_type": {"authorization_code"},
	})
	if err != ErrProviderUnavailable {
		t.Fatalf("requestToken(temporary provider failure) = %v, want ErrProviderUnavailable", err)
	}
	if google.tokenCalls != 1 {
		t.Fatalf("OAuth token POST calls = %d, want one non-retried request", google.tokenCalls)
	}
}

func TestGmailReadRetriesTemporaryGetStatus(t *testing.T) {
	google := &fakeGoogle{profileUnavailable: 1}
	client := makeTestClient(t, &fakeBrowser{google: google}, google, newFakeCredentialStore(), newFakeMailboxStore(), newFakeSessions(), time.Now, time.Second)
	profile, err := client.getProfileWithToken(context.Background(), "synthetic-access-token")
	if err != nil || profile.EmailAddress != "owner@example.test" {
		t.Fatalf("getProfileWithToken(temporary 503) = %+v, %v; want recovered synthetic profile", profile, err)
	}
	if google.profileCalls != 2 {
		t.Fatalf("Gmail profile GET calls = %d, want one retry", google.profileCalls)
	}
}

func responseFor(request *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: request}
}

func metadataThreadJSON(threadID string) string {
	date := time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC).Format(time.RFC1123Z)
	internalDate := strconv.FormatInt(time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC).UnixMilli(), 10)
	return fmt.Sprintf(`{"id":%q,"snippet":"[SYNTHETIC] example","messages":[{"id":"message-%s","threadId":%q,"labelIds":["INBOX"],"internalDate":%q,"payload":{"headers":[{"name":"From","value":"Synthetic Sender <sender@example.test>"},{"name":"Subject","value":"[SYNTHETIC] Agreement update"},{"name":"Date","value":%q}]}}]}`, threadID, threadID, threadID, internalDate, date)
}

func fullThreadJSON(threadID string, attachment bool) string {
	date := time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC).Format(time.RFC1123Z)
	internalDate := strconv.FormatInt(time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC).UnixMilli(), 10)
	body := base64.RawURLEncoding.EncodeToString([]byte("[SYNTHETIC] Hello from a bounded local fixture."))
	parts := ""
	if attachment {
		parts = `,"parts":[{"mimeType":"text/plain","filename":"fixture.txt","body":{"attachmentId":"synthetic-attachment-id","size":64}}]`
	}
	return fmt.Sprintf(`{"id":%q,"historyId":"101","messages":[{"id":"message-%s","threadId":%q,"labelIds":["INBOX"],"internalDate":%q,"payload":{"mimeType":"text/plain","headers":[{"name":"From","value":"Synthetic Sender <sender@example.test>"},{"name":"Subject","value":"[SYNTHETIC] Agreement update"},{"name":"Date","value":%q}],"body":{"data":%q,"size":%d}%s}}]}`, threadID, threadID, threadID, internalDate, date, body, len("[SYNTHETIC] Hello from a bounded local fixture."), parts)
}

func fullMultiMessageThreadJSON(threadID string) string {
	date := time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC).Format(time.RFC1123Z)
	internalDate := strconv.FormatInt(time.Date(2026, time.November, 2, 12, 0, 0, 0, time.UTC).UnixMilli(), 10)
	firstBody := "[SYNTHETIC] First exact plain-text body."
	secondBody := "[SYNTHETIC] Second exact plain-text body."
	firstEncoded := base64.RawURLEncoding.EncodeToString([]byte(firstBody))
	secondEncoded := base64.RawURLEncoding.EncodeToString([]byte(secondBody))
	return fmt.Sprintf(`{"id":%q,"historyId":"101","messages":[{"id":"message-a","threadId":%q,"labelIds":["INBOX"],"internalDate":%q,"payload":{"mimeType":"text/plain","headers":[{"name":"From","value":"Synthetic Sender A <a@example.test>"},{"name":"Subject","value":"[SYNTHETIC] First"},{"name":"Date","value":%q}],"body":{"data":%q,"size":%d}}},{"id":"message-b","threadId":%q,"labelIds":["INBOX"],"internalDate":%q,"payload":{"mimeType":"text/plain","headers":[{"name":"From","value":"Synthetic Sender B <b@example.test>"},{"name":"Subject","value":"[SYNTHETIC] Second"},{"name":"Date","value":%q}],"body":{"data":%q,"size":%d}}}]}`,
		threadID, threadID, internalDate, date, firstEncoded, len(firstBody),
		threadID, internalDate, date, secondEncoded, len(secondBody))
}

func makeTestClient(t *testing.T, browser *fakeBrowser, google *fakeGoogle, credentials *fakeCredentialStore, mailbox *fakeMailboxStore, sessions *fakeSessions, now func() time.Time, flowTimeout time.Duration) *Client {
	t.Helper()
	client, err := newClient(Config{ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox, Browser: browser, OwnerSessions: sessions, FlowTimeout: flowTimeout, HTTPTimeout: 2 * time.Second, Now: now}, google)
	if err != nil {
		t.Fatalf("newClient(valid synthetic dependencies) = %v, want nil", err)
	}
	return client
}

func newAuthenticatedTestClient(t *testing.T) (*Client, *fakeGoogle, *fakeCredentialStore, *fakeMailboxStore, *fakeSessions, *fakeBrowser, time.Time) {
	t.Helper()
	now := time.Date(2026, time.November, 3, 9, 0, 0, 0, time.UTC)
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := newFakeMailboxStore()
	sessions := &fakeSessions{valid: map[string]bool{sessionKey(testOwner): true}}
	browser := &fakeBrowser{google: google, callback: true}
	client := makeTestClient(t, browser, google, credentials, mailbox, sessions, func() time.Time { return now }, 2*time.Second)
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(synthetic callback) = %v, want nil", err)
	}
	if _, err := client.WaitConnect(context.Background(), testOwner, flow.ID); err != nil {
		t.Fatalf("WaitConnect(synthetic callback) = %v, want nil", err)
	}
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatalf("LoadConnectedAccount(synthetic test setup) = %v", err)
	}
	account.History.SelectionSHA256 = historySelectionSHA256(testSelection())
	if err := mailbox.SaveConnectedAccount(context.Background(), testOwner.OwnerID, account); err != nil {
		t.Fatalf("SaveConnectedAccount(selection-bound synthetic setup) = %v", err)
	}
	return client, google, credentials, mailbox, sessions, browser, now
}

func testSelection() Selection {
	return Selection{After: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), Before: time.Date(2026, time.November, 4, 0, 0, 0, 0, time.UTC), LabelIDs: []string{"INBOX"}, MaxThreads: DefaultPageSize}
}

var _ credentialvault.Store = (*fakeCredentialStore)(nil)
var _ ProtectedMailboxStore = (*fakeMailboxStore)(nil)
var _ OwnerSessionValidator = (*fakeSessions)(nil)
