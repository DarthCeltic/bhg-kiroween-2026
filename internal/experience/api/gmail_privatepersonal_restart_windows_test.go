//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

const (
	f17SyntheticOwnerID   = "sid:S-1-5-21-100-200-300-1001"
	f17SyntheticSessionID = "synthetic-gmail-api-session"
	f17SyntheticHandle    = "synthetic-selected-thread-handle"
)

// TestF17GmailSourceRecoversAcrossSyntheticStoreReopenButPassportSaveStaysBlocked
// composes the normal owner-gated API with the candidate SQLCipher store. A
// deterministic fake mailbox supplies one synthetic selected message. This
// proves source-reference recovery only; the candidate's RealDataImportAllowed
// flag remains false, so Passport context save/list must stay unavailable.
// No Google OAuth flow, provider endpoint, real owner identity, or real mailbox
// data is used by this test.
func TestF17GmailSourceRecoversAcrossSyntheticStoreReopenButPassportSaveStaysBlocked(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-gmail-passport-reopen.sqlcipher")
	firstKey := bytes.Repeat([]byte{0x6f}, sqlcipher.RequiredKeyBytes)
	defer clear(firstKey)
	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, firstKey, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	seedF17SyntheticConnectedAccount(t, ctx, firstStore)

	owner := gmail.OwnerSession{OwnerID: f17SyntheticOwnerID, SessionID: f17SyntheticSessionID}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	browser := &f17NoOAuthBrowser{}
	firstClient := newF17CandidateGmailClient(t, firstStore, owner, browser)
	fakeMailbox := &f17SyntheticMailboxService{Client: firstClient, mailbox: firstStore, source: f17SyntheticSource(t)}
	firstHandler := newGmailAPITestHandler(t, true, fakeMailbox, sessions)
	if err := ConfigurePassportAPI(firstHandler, firstStore, owner.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(first candidate store): %v", err)
	}

	captureResponse := httptest.NewRecorder()
	captureRequest := localWriteRequest(http.MethodPost, "/api/v1/gmail/threads/"+f17SyntheticHandle+"/capture", "")
	firstHandler.ServeHTTP(captureResponse, captureRequest)
	if captureResponse.Code != http.StatusCreated || fakeMailbox.captureCalls != 1 {
		t.Fatalf("POST synthetic Gmail capture = %d %s; calls=%d, want one synthetic capture", captureResponse.Code, captureResponse.Body.String(), fakeMailbox.captureCalls)
	}
	var captured gmail.CapturedThread
	if err := json.Unmarshal(captureResponse.Body.Bytes(), &captured); err != nil || captured.SourceRef == "" || captured.SHA256 == "" || len(captured.Messages) != 1 {
		t.Fatalf("synthetic capture response = %+v, decode error %v; want source and one exact message", captured, err)
	}
	expectedBody := fakeMailbox.source.DisplayMessages[0].BodyText
	if captured.Messages[0].BodyText != expectedBody || captured.Messages[0].MessageRef == "" {
		t.Fatalf("synthetic capture message = %+v; want exact body and source-bound message reference", captured.Messages[0])
	}
	if strings.Contains(captureResponse.Body.String(), "fake-provider-thread-1") || strings.Contains(captureResponse.Body.String(), "fake-provider-message-1") {
		t.Fatalf("synthetic capture response exposed provider identifiers: %s", captureResponse.Body.String())
	}

	beforeSave, err := firstStore.Snapshot(ctx)
	if err != nil || len(beforeSave.Items) != 0 {
		t.Fatalf("Passport snapshot before save = %+v, error %v; want empty synthetic store", beforeSave, err)
	}
	quote := "exact selected synthetic passage"
	start := strings.Index(expectedBody, quote)
	if start < 0 {
		t.Fatalf("synthetic body %q does not include selected quote %q", expectedBody, quote)
	}
	saveBody, err := json.Marshal(gmailContextSaveRequest{
		Title: "Synthetic source review", Body: "Keep the exact selected synthetic wording as an untrusted draft note.",
		StartByte: start, EndByte: start + len(quote), Quote: quote, ConfirmExactPassage: true,
	})
	if err != nil {
		t.Fatalf("marshal synthetic Passport save request: %v", err)
	}
	saveRequest := localWriteRequest(http.MethodPost,
		"/api/v1/passport/context/gmail/"+captured.SourceRef+"/"+captured.Messages[0].MessageRef,
		string(saveBody))
	saveRequest.Header.Set("If-Match", passportItemsETag(beforeSave.StoreID, beforeSave.Revision))
	saveResponse := httptest.NewRecorder()
	firstHandler.ServeHTTP(saveResponse, saveRequest)
	afterSave, snapshotErr := firstStore.Snapshot(ctx)
	if saveResponse.Code != http.StatusServiceUnavailable || !strings.Contains(saveResponse.Body.String(), "not qualified") ||
		snapshotErr != nil || !reflect.DeepEqual(beforeSave, afterSave) || fakeMailbox.readSourceCalls != 0 {
		t.Fatalf("POST Passport save = %d %s; before=%+v after=%+v snapshot err=%v source reads=%d; want fail-closed with no source read or store mutation",
			saveResponse.Code, saveResponse.Body.String(), beforeSave, afterSave, snapshotErr, fakeMailbox.readSourceCalls)
	}
	if browser.calls != 0 {
		t.Fatalf("OAuth browser calls before reopen = %d; want zero", browser.calls)
	}

	firstHandler.(*closeableHandler).Close()
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first synthetic candidate store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x6f}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened synthetic candidate store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	if persisted, err := reopenedStore.Snapshot(ctx); err != nil || persisted.StoreID != beforeSave.StoreID || persisted.Revision != beforeSave.Revision || len(persisted.Items) != 0 {
		t.Fatalf("Passport snapshot after reopen = %+v, error %v; want unchanged empty unqualified store", persisted, err)
	}

	reopenedClient := newF17CandidateGmailClient(t, reopenedStore, owner, browser)
	reopenedHandler := newGmailAPITestHandler(t, true, reopenedClient, sessions)
	if err := ConfigurePassportAPI(reopenedHandler, reopenedStore, owner.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(reopened candidate store): %v", err)
	}
	defer reopenedHandler.(*closeableHandler).Close()

	readBeforeDisconnect := f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/gmail/sources/"+captured.SourceRef, "")
	assertF17ExactSourceReadback(t, readBeforeDisconnect, captured, expectedBody)
	if browser.calls != 0 {
		t.Fatalf("OAuth browser calls during source recovery = %d; want zero", browser.calls)
	}

	passportList := f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/passport/context/items", "")
	if passportList.Code != http.StatusServiceUnavailable || !strings.Contains(passportList.Body.String(), "not qualified") {
		t.Fatalf("GET Passport items after reopen = %d %s; want explicit unqualified response", passportList.Code, passportList.Body.String())
	}
	forgetBody, err := json.Marshal(passportGmailSourceForgetRequest{
		SourceSHA256: captured.SHA256, ExpectedContextItemIDs: []string{}, ConfirmExactDeletion: true,
	})
	if err != nil {
		t.Fatalf("marshal synthetic source-forget request: %v", err)
	}
	beforeForget, err := reopenedStore.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Passport snapshot before source forget: %v", err)
	}
	forgetRequest := localWriteRequest(http.MethodPost, "/api/v1/passport/gmail-sources/"+captured.SourceRef+"/forget", string(forgetBody))
	forgetRequest.Header.Set("If-Match", passportItemsETag(beforeForget.StoreID, beforeForget.Revision))
	forgetResponse := httptest.NewRecorder()
	reopenedHandler.ServeHTTP(forgetResponse, forgetRequest)
	afterForget, snapshotErr := reopenedStore.Snapshot(ctx)
	if forgetResponse.Code != http.StatusServiceUnavailable || !strings.Contains(forgetResponse.Body.String(), "not qualified") ||
		snapshotErr != nil || !reflect.DeepEqual(beforeForget, afterForget) {
		t.Fatalf("POST Passport source forget = %d %s; before=%+v after=%+v snapshot err=%v; want fail-closed with no deletion",
			forgetResponse.Code, forgetResponse.Body.String(), beforeForget, afterForget, snapshotErr)
	}

	disconnect := f17Serve(t, reopenedHandler, http.MethodDelete, "/api/v1/gmail/account", "")
	if disconnect.Code != http.StatusOK || !strings.Contains(disconnect.Body.String(), `"disconnected":true`) ||
		!strings.Contains(disconnect.Body.String(), `"retained_source_count":1`) || !strings.Contains(disconnect.Body.String(), `"imported_sources_remain":true`) {
		t.Fatalf("DELETE Gmail account = %d %s; want disconnected and one retained synthetic source", disconnect.Code, disconnect.Body.String())
	}
	retryDisconnect := f17Serve(t, reopenedHandler, http.MethodDelete, "/api/v1/gmail/account", "")
	if retryDisconnect.Code != http.StatusOK || !strings.Contains(retryDisconnect.Body.String(), `"disconnected":true`) ||
		!strings.Contains(retryDisconnect.Body.String(), `"retained_source_count":1`) || !strings.Contains(retryDisconnect.Body.String(), `"imported_sources_remain":true`) {
		t.Fatalf("DELETE already disconnected Gmail account = %d %s; want repeatable retained-source readback", retryDisconnect.Code, retryDisconnect.Body.String())
	}
	afterDisconnectAccount := f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/gmail/account", "")
	if afterDisconnectAccount.Code != http.StatusOK || !strings.Contains(afterDisconnectAccount.Body.String(), `"connected":false`) {
		t.Fatalf("GET Gmail account after disconnect = %d %s; want disconnected readback", afterDisconnectAccount.Code, afterDisconnectAccount.Body.String())
	}
	readAfterDisconnect := f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/gmail/sources/"+captured.SourceRef, "")
	assertF17ExactSourceReadback(t, readAfterDisconnect, captured, expectedBody)
	if browser.calls != 0 {
		t.Fatalf("OAuth browser calls after disconnect/source recovery = %d; want zero", browser.calls)
	}
	if fakeMailbox.captureCalls != 1 || fakeMailbox.readSourceCalls != 0 {
		t.Fatalf("synthetic mailbox calls after reopen = captures %d, reads %d; want no repeated import/capture", fakeMailbox.captureCalls, fakeMailbox.readSourceCalls)
	}
	status, err := reopenedStore.Status(ctx)
	if err != nil || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
		t.Fatalf("candidate store status after lifecycle = %+v, error %v; want real-data gate unchanged and false", status, err)
	}
}

func newF17CandidateGmailClient(t *testing.T, store privatepersonal.Store, owner gmail.OwnerSession, browser gmail.BrowserOpener) *gmail.Client {
	t.Helper()
	client, err := gmail.NewClient(gmail.Config{
		ClientID: "synthetic-test-client.apps.googleusercontent.com", Credentials: store, Mailbox: store,
		Browser: browser, OwnerSessions: f17OwnerSessionValidator{owner: owner},
	})
	if err != nil {
		t.Fatalf("gmail.NewClient(synthetic SQLCipher dependencies): %v", err)
	}
	return client
}

func seedF17SyntheticConnectedAccount(t *testing.T, ctx context.Context, store privatepersonal.Store) {
	t.Helper()
	account := gmail.StoredAccount{
		Email: "synthetic-owner@example.test", Fingerprint: strings.Repeat("a", 64),
		Permission: gmail.PermissionConnected, ConnectedAt: time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC),
		History: gmail.HistoryState{StartHistoryID: "synthetic-history-1", TargetHistoryID: "synthetic-history-1"},
	}
	if err := store.SaveConnectedAccount(ctx, f17SyntheticOwnerID, account); err != nil {
		t.Fatalf("seed fixed synthetic Gmail connection state: %v", err)
	}
}

func f17SyntheticSource(t *testing.T) gmail.SourceRecord {
	t.Helper()
	body := "Synthetic provider message: exact selected synthetic passage is retained only as a review source."
	retrievedAt := time.Date(2026, 11, 6, 12, 1, 0, 0, time.UTC)
	dateHeader := retrievedAt.Format(time.RFC1123Z)
	internalDate := strconv.FormatInt(retrievedAt.UnixMilli(), 10)
	encodedBody := base64.RawURLEncoding.EncodeToString([]byte(body))
	raw := []byte(fmt.Sprintf(`{"id":"fake-provider-thread-1","historyId":"synthetic-history-1","snippet":"[SYNTHETIC] fixed mailbox fixture","messages":[{"id":"fake-provider-message-1","threadId":"fake-provider-thread-1","labelIds":["INBOX"],"internalDate":%q,"historyId":"synthetic-history-1","payload":{"mimeType":"text/plain","headers":[{"name":"From","value":"Synthetic Sender <sender@example.test>"},{"name":"Subject","value":"[SYNTHETIC] Exact source fixture"},{"name":"Date","value":%q}],"body":{"data":%q,"size":%d}}}]}`,
		internalDate, dateHeader, encodedBody, len(body)))
	digest := sha256.Sum256(raw)
	source := gmail.SourceRecord{
		ProviderID: gmail.ProviderID, AccountFingerprint: strings.Repeat("a", 64), ProviderThreadID: "fake-provider-thread-1",
		ProviderMessageIDs: []string{"fake-provider-message-1"}, RetrievedAt: retrievedAt,
		SHA256: hex.EncodeToString(digest[:]), RawResponse: raw,
		DisplayMessages: []gmail.MessageView{{From: "Synthetic Sender <sender@example.test>", Subject: "[SYNTHETIC] Exact source fixture", Date: retrievedAt, BodyText: body}},
	}
	if err := gmail.BindMessageRefs(&source); err != nil {
		t.Fatalf("bind fixed synthetic source message reference: %v", err)
	}
	return source
}

type f17SyntheticMailboxService struct {
	*gmail.Client
	mailbox         gmail.ProtectedMailboxStore
	source          gmail.SourceRecord
	captureCalls    int
	readSourceCalls int
}

func (service *f17SyntheticMailboxService) CaptureThread(ctx context.Context, owner gmail.OwnerSession, handle string) (gmail.CapturedThread, error) {
	if owner.OwnerID != f17SyntheticOwnerID || owner.SessionID != f17SyntheticSessionID || handle != f17SyntheticHandle {
		return gmail.CapturedThread{}, gmail.ErrSelectionHandleInvalid
	}
	service.captureCalls++
	sourceRef, duplicate, err := service.mailbox.SaveCapturedSource(ctx, owner.OwnerID, service.source)
	if err != nil {
		return gmail.CapturedThread{}, err
	}
	return gmail.CapturedThread{
		SourceRef: sourceRef, SHA256: service.source.SHA256, RetrievedAt: service.source.RetrievedAt,
		Messages: append([]gmail.MessageView(nil), service.source.DisplayMessages...), Duplicate: duplicate,
	}, nil
}

func (service *f17SyntheticMailboxService) ReadSource(ctx context.Context, owner gmail.OwnerSession, fingerprint, sourceRef string) (gmail.CapturedThread, error) {
	service.readSourceCalls++
	return service.Client.ReadSource(ctx, owner, fingerprint, sourceRef)
}

func (service *f17SyntheticMailboxService) ListSources(ctx context.Context, owner gmail.OwnerSession, limit int) ([]gmail.StoredSourceSummary, error) {
	return service.Client.ListSources(ctx, owner, limit)
}

type f17OwnerSessionValidator struct{ owner gmail.OwnerSession }

func (validator f17OwnerSessionValidator) ValidateOwnerSession(_ context.Context, owner gmail.OwnerSession) error {
	if owner != validator.owner {
		return gmail.ErrOwnerSessionInvalid
	}
	return nil
}

type f17NoOAuthBrowser struct{ calls int }

func (browser *f17NoOAuthBrowser) OpenURL(context.Context, string) error {
	browser.calls++
	return nil
}

func f17Serve(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(method, path, body))
	return response
}

func assertF17ExactSourceReadback(t *testing.T, response *httptest.ResponseRecorder, captured gmail.CapturedThread, body string) {
	t.Helper()
	var detail gmailSourceDetailResponse
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &detail) != nil ||
		detail.Source.SourceRef != captured.SourceRef || detail.Source.SHA256 != captured.SHA256 ||
		detail.Source.Messages != 1 || len(detail.Thread.Messages) != 1 ||
		detail.Thread.SourceRef != captured.SourceRef || detail.Thread.SHA256 != captured.SHA256 ||
		detail.Thread.Messages[0].MessageRef != captured.Messages[0].MessageRef || detail.Thread.Messages[0].BodyText != body {
		t.Fatalf("GET recovered Gmail source = %d %s; want same opaque source reference, digest, message citation, and exact synthetic passage", response.Code, response.Body.String())
	}
	for _, forbidden := range []string{"fake-provider-thread-1", "fake-provider-message-1", "synthetic-owner@example.test", "access_token", "refresh_token", "account_fingerprint"} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Errorf("GET recovered Gmail source exposed protected field %q: %s", forbidden, response.Body.String())
		}
	}
}

var _ GmailService = (*f17SyntheticMailboxService)(nil)
