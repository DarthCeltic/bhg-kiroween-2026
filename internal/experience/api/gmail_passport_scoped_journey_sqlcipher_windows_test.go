//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// The API sees a test-only qualified status while the underlying candidate
// remains unqualified. A deterministic fake supplies the selected capture;
// the seeded account has no OAuth token and correctly reports reconsent.
// No Gmail request, credential, or real data is involved. This composes the
// retained-source and Passport routes across a SQLCipher close/reopen,
// including deletion of one derived item only.
func TestF17SyntheticGmailPassportScopedJourneyAcrossSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-gmail-passport-journey.sqlcipher")
	key := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	first, connector := openAPIPassportSQLCipherStore(t, ctx, path, key, false)
	assertAPIPassportCandidateStatus(t, ctx, first)
	seedF17SyntheticConnectedAccount(t, ctx, first)
	owner := gmail.OwnerSession{OwnerID: f17SyntheticOwnerID, SessionID: f17SyntheticSessionID}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	browser := &f17NoOAuthBrowser{}
	mailbox := &f17SyntheticMailboxService{Client: newF17CandidateGmailClient(t, first, owner, browser), mailbox: first, source: f17SyntheticSource(t)}
	firstHandler := newGmailAPITestHandler(t, true, mailbox, sessions)
	if err := ConfigurePassportAPI(firstHandler, passportCapsuleTestStatusOverride{Store: first}, owner.OwnerID); err != nil {
		t.Fatalf("configure synthetic Passport API: %v", err)
	}
	account := f17Serve(t, firstHandler, http.MethodGet, "/api/v1/gmail/account", "")
	if account.Code != http.StatusOK || !strings.Contains(account.Body.String(), `"scope":"`+gmail.ScopeReadOnly+`"`) ||
		!strings.Contains(account.Body.String(), `"permission":"reconsent_required"`) {
		t.Fatalf("seeded account without a credential must show read-only reconsent = %d %s", account.Code, account.Body.String())
	}
	capture := f17Serve(t, firstHandler, http.MethodPost, "/api/v1/gmail/threads/"+f17SyntheticHandle+"/capture", "")
	var selected gmail.CapturedThread
	if capture.Code != http.StatusCreated || json.Unmarshal(capture.Body.Bytes(), &selected) != nil || len(selected.Messages) != 1 {
		t.Fatalf("capture selected synthetic thread = %d %s", capture.Code, capture.Body.String())
	}
	sibling := secondF17SyntheticSource(t)
	siblingRef, duplicate, err := first.SaveCapturedSource(ctx, owner.OwnerID, sibling)
	if err != nil || duplicate || siblingRef == selected.SourceRef {
		t.Fatalf("retain distinct synthetic sibling = %q duplicate %t error %v", siblingRef, duplicate, err)
	}
	siblingThread, err := mailbox.ReadSource(ctx, owner, sibling.AccountFingerprint, siblingRef)
	if err != nil || len(siblingThread.Messages) != 1 {
		t.Fatalf("read synthetic sibling for exact citation = %+v error %v", siblingThread, err)
	}
	selectedItem := saveF17JourneyPassage(t, firstHandler, first, selected, "selected synthetic passage", "Selected source note")
	siblingItem := saveF17JourneyPassage(t, firstHandler, first, siblingThread, "selected synthetic passage", "Sibling source note")
	if selectedItem.ID == siblingItem.ID || selectedItem.Versions[0].Provenance.SourceRef != selected.SourceRef ||
		siblingItem.Versions[0].Provenance.SourceRef != siblingRef {
		t.Fatalf("two cited Passport items are not bound to separate sources: selected=%+v sibling=%+v", selectedItem, siblingItem)
	}

	disconnect := f17Serve(t, firstHandler, http.MethodDelete, "/api/v1/gmail/account", "")
	if disconnect.Code != http.StatusOK || !strings.Contains(disconnect.Body.String(), `"retained_source_count":2`) {
		t.Fatalf("disconnect with retained sources = %d %s", disconnect.Code, disconnect.Body.String())
	}
	firstHandler.(*closeableHandler).Close()
	if err := first.Close(); err != nil {
		t.Fatalf("close first synthetic store: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopened, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, path, reopenKey, true)
	defer reopened.Close()
	defer reopenedConnector.Close()
	assertAPIPassportCandidateStatus(t, ctx, reopened)
	reopenedClient := newF17CandidateGmailClient(t, reopened, owner, browser)
	reopenedHandler := newGmailAPITestHandler(t, true, reopenedClient, sessions)
	if err := ConfigurePassportAPI(reopenedHandler, passportCapsuleTestStatusOverride{Store: reopened}, owner.OwnerID); err != nil {
		t.Fatalf("configure reopened synthetic Passport API: %v", err)
	}
	account = f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/gmail/account", "")
	if account.Code != http.StatusOK || !strings.Contains(account.Body.String(), `"connected":false`) {
		t.Fatalf("disconnected account after reopen = %d %s", account.Code, account.Body.String())
	}
	assertF17ExactSourceReadback(t, f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/gmail/sources/"+selected.SourceRef, ""), selected, selected.Messages[0].BodyText)
	assertF17ExactSourceReadback(t, f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/gmail/sources/"+siblingRef, ""), siblingThread, siblingThread.Messages[0].BodyText)
	beforeForget := f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/passport/context/items", "")
	var beforeItems passportPersonalItemsResponse
	if beforeForget.Code != http.StatusOK || json.Unmarshal(beforeForget.Body.Bytes(), &beforeItems) != nil || len(beforeItems.Items) != 2 {
		t.Fatalf("cited Passport readback after reopen = %d %s; want two exact items", beforeForget.Code, beforeForget.Body.String())
	}
	preview := f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/passport/gmail-sources/"+selected.SourceRef+"/forget-preview", "")
	var exact passportGmailSourceForgetPreview
	if preview.Code != http.StatusOK || json.Unmarshal(preview.Body.Bytes(), &exact) != nil || !exact.SafeToForget ||
		exact.SourceSHA256 != selected.SHA256 || len(exact.Contexts) != 1 || exact.Contexts[0].ItemID != selectedItem.ID {
		t.Fatalf("exact source deletion preview = %d %s; want selected item only", preview.Code, preview.Body.String())
	}
	forgetBody, err := json.Marshal(passportGmailSourceForgetRequest{
		SourceSHA256: selected.SHA256, ExpectedContextItemIDs: []string{selectedItem.ID}, ConfirmExactDeletion: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	forgetRequest := localWriteRequest(http.MethodPost, "/api/v1/passport/gmail-sources/"+selected.SourceRef+"/forget", string(forgetBody))
	forgetRequest.Header.Set("If-Match", preview.Header().Get("ETag"))
	sessions.err = gmail.ErrOwnerSessionInvalid
	deniedRequest := localWriteRequest(http.MethodPost, "/api/v1/passport/gmail-sources/"+selected.SourceRef+"/forget", string(forgetBody))
	deniedRequest.Header.Set("If-Match", preview.Header().Get("ETag"))
	denied := httptest.NewRecorder()
	reopenedHandler.ServeHTTP(denied, deniedRequest)
	if denied.Code != http.StatusUnauthorized {
		t.Fatalf("revoked owner session deletion = %d %s; want no mutation", denied.Code, denied.Body.String())
	}
	sessions.err = nil
	forgotten := httptest.NewRecorder()
	reopenedHandler.ServeHTTP(forgotten, forgetRequest)
	var outcome passportGmailSourceForgetResponse
	if forgotten.Code != http.StatusOK || json.Unmarshal(forgotten.Body.Bytes(), &outcome) != nil || !outcome.ReadbackVerified ||
		!outcome.Result.SourceAbsentFromActiveStore || outcome.Result.ContinuityItemsRemoved != 1 || outcome.Result.ProviderMessageDeleted {
		t.Fatalf("scoped deletion receipt = %d %s", forgotten.Code, forgotten.Body.String())
	}
	retryRequest := localWriteRequest(http.MethodPost, "/api/v1/passport/gmail-sources/"+selected.SourceRef+"/forget", string(forgetBody))
	retryRequest.Header.Set("If-Match", preview.Header().Get("ETag"))
	retry := httptest.NewRecorder()
	reopenedHandler.ServeHTTP(retry, retryRequest)
	if retry.Code != http.StatusConflict {
		t.Fatalf("stale deletion retry = %d %s; want no second mutation", retry.Code, retry.Body.String())
	}
	if absent := f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/gmail/sources/"+selected.SourceRef, ""); absent.Code != http.StatusNotFound {
		t.Fatalf("forgotten source readback = %d %s; want absent", absent.Code, absent.Body.String())
	}
	assertF17ExactSourceReadback(t, f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/gmail/sources/"+siblingRef, ""), siblingThread, siblingThread.Messages[0].BodyText)
	afterForget := f17Serve(t, reopenedHandler, http.MethodGet, "/api/v1/passport/context/items", "")
	var afterItems passportPersonalItemsResponse
	if afterForget.Code != http.StatusOK || json.Unmarshal(afterForget.Body.Bytes(), &afterItems) != nil || len(afterItems.Items) != 1 ||
		afterItems.Items[0].ID != siblingItem.ID {
		t.Fatalf("scoped Passport readback = %d %s; want cited sibling only", afterForget.Code, afterForget.Body.String())
	}
	remaining, err := reopened.Snapshot(ctx)
	if err != nil || len(remaining.Items) != 1 || remaining.Items[0].ID != siblingItem.ID ||
		remaining.Items[0].Versions[0].Provenance.SourceRef != siblingRef {
		t.Fatalf("Passport after exact deletion = %+v error %v; want cited sibling only", remaining, err)
	}
	if browser.calls != 0 || mailbox.captureCalls != 1 || mailbox.readSourceCalls != 3 {
		t.Fatalf("synthetic external/capture/local-read counts = browser %d capture %d source %d; want no OAuth or provider write", browser.calls, mailbox.captureCalls, mailbox.readSourceCalls)
	}
}

func secondF17SyntheticSource(t *testing.T) gmail.SourceRecord {
	t.Helper()
	source := f17SyntheticSource(t)
	source.ProviderThreadID = "fake-provider-thread-2"
	source.ProviderMessageIDs = []string{"fake-provider-message-2"}
	source.RawResponse = bytes.ReplaceAll(source.RawResponse, []byte("fake-provider-thread-1"), []byte("fake-provider-thread-2"))
	source.RawResponse = bytes.ReplaceAll(source.RawResponse, []byte("fake-provider-message-1"), []byte("fake-provider-message-2"))
	source.RetrievedAt = source.RetrievedAt.Add(time.Minute)
	digest := sha256.Sum256(source.RawResponse)
	source.SHA256 = hex.EncodeToString(digest[:])
	if err := gmail.BindMessageRefs(&source); err != nil {
		t.Fatalf("bind sibling synthetic source: %v", err)
	}
	return source
}

func saveF17JourneyPassage(t *testing.T, handler http.Handler, store privatepersonal.Store, thread gmail.CapturedThread, quote, title string) agentcontext.ContinuityItem {
	t.Helper()
	current, err := store.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("read synthetic Passport revision: %v", err)
	}
	start := strings.Index(thread.Messages[0].BodyText, quote)
	if start < 0 {
		t.Fatalf("synthetic selected message has no exact passage")
	}
	body, err := json.Marshal(gmailContextSaveRequest{
		Title: title, Body: "Owner reviewed synthetic context.", StartByte: start, EndByte: start + len(quote),
		Quote: quote, ConfirmExactPassage: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/passport/context/gmail/"+thread.SourceRef+"/"+thread.Messages[0].MessageRef, string(body))
	request.Header.Set("If-Match", passportItemsETag(current.StoreID, current.Revision))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var saved passportContextMutationResponse
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &saved) != nil || !saved.ReadbackVerified || saved.Replayed ||
		len(saved.Item.Versions) != 1 || saved.Item.Versions[0].Provenance == nil ||
		saved.Item.Versions[0].Provenance.QuoteSHA256 != sha256Hex([]byte(quote)) {
		t.Fatalf("save exact cited synthetic passage = %d %s", response.Code, response.Body.String())
	}
	return saved.Item
}
