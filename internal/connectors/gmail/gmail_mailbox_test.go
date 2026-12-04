package gmail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

func TestSelectionPaginationHidesProviderPageTokenAndCapsResults(t *testing.T) {
	client, google, _, _, _, _, _ := newAuthenticatedTestClient(t)
	google.mu.Lock()
	google.selectSecondPage = true
	google.mu.Unlock()
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil {
		t.Fatalf("ListThreads(valid bounded selection) = %v, want nil", err)
	}
	if len(page.Threads) != 1 || page.NextPageHandle == "" || page.AttachmentPolicy != "excluded" || page.SelectionLimit != DefaultPageSize {
		t.Fatalf("ListThreads page = %+v, want one selected result and opaque next-page handle", page)
	}
	encoded, _ := json.Marshal(page)
	if strings.Contains(string(encoded), "synthetic-provider-page-token") || strings.Contains(string(encoded), "thread-1") {
		t.Fatalf("thread page leaked provider cursor or thread ID: %s", encoded)
	}
	second, err := client.NextThreadPage(context.Background(), testOwner, page.NextPageHandle)
	if err != nil {
		t.Fatalf("NextThreadPage(valid protected handle) = %v, want nil", err)
	}
	if len(second.Threads) != 1 || second.Threads[0].Subject != "[SYNTHETIC] Agreement update" || second.ListedTotal != 2 || google.threadListCalls != 2 {
		t.Fatalf("second page = %+v list calls=%d, want bounded second result", second, google.threadListCalls)
	}
	otherSession := OwnerSession{OwnerID: testOwner.OwnerID, SessionID: "other-session"}
	if _, err := client.NextThreadPage(context.Background(), otherSession, page.NextPageHandle); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("NextThreadPage(wrong owner session) = %v, want ErrOwnerSessionInvalid", err)
	}
	selection := testSelection()
	for _, invalid := range []Selection{
		{After: selection.After, Before: selection.Before, MaxThreads: MaxSelection + 1},
		{After: selection.Before, Before: selection.After, MaxThreads: 1},
		{After: selection.After, Before: selection.Before.Add(400 * 24 * time.Hour), MaxThreads: 1},
	} {
		if _, err := client.ListThreads(context.Background(), testOwner, invalid); !errors.Is(err, ErrSelectionInvalid) {
			t.Errorf("ListThreads(invalid selection %+v) = %v, want ErrSelectionInvalid", invalid, err)
		}
	}
}

func TestExpiredSelectionHandleReplayNeverReadsProvider(t *testing.T) {
	_, google, credentials, mailbox, sessions, browser, now := newAuthenticatedTestClient(t)
	// Use a fresh client so the setup flow's cleanup goroutine keeps its fixed
	// clock while this test advances only the selection client's clock.
	var selectionNow atomic.Int64
	selectionNow.Store(now.UnixNano())
	client := makeTestClient(t, browser, google, credentials, mailbox, sessions,
		func() time.Time { return time.Unix(0, selectionNow.Load()) }, 2*time.Second)
	google.mu.Lock()
	google.selectSecondPage = true
	google.mu.Unlock()
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil || len(page.Threads) != 1 || page.NextPageHandle == "" {
		t.Fatalf("initial synthetic selection = %+v, %v; want one thread and a second-page handle", page, err)
	}
	for replay := 0; replay < 2; replay++ {
		continued, err := client.NextThreadPage(context.Background(), testOwner, page.NextPageHandle)
		if err != nil || len(continued.Threads) != 1 || continued.ListedTotal != 2 {
			t.Fatalf("bounded page replay %d = %+v, %v", replay+1, continued, err)
		}
	}
	selectionNow.Store(now.Add(pageHandleTTL).UnixNano())
	google.mu.Lock()
	providerCalls := google.externalCalls
	google.mu.Unlock()
	for replay := 0; replay < 2; replay++ {
		if _, err := client.NextThreadPage(context.Background(), testOwner, page.NextPageHandle); !errors.Is(err, ErrSelectionHandleInvalid) {
			t.Fatalf("expired page replay %d error = %v; want selection-expired denial", replay+1, err)
		}
		if _, err := client.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle); !errors.Is(err, ErrSelectionHandleInvalid) {
			t.Fatalf("expired capture replay %d error = %v; want selection-expired denial", replay+1, err)
		}
	}
	google.mu.Lock()
	providerCallsAfter := google.externalCalls
	google.mu.Unlock()
	if providerCallsAfter != providerCalls || mailbox.sourceCount() != 0 {
		t.Fatalf("expired handle replay provider calls = %d -> %d, sources=%d; want no provider read or captured source", providerCalls, providerCallsAfter, mailbox.sourceCount())
	}
}

func TestCaptureStoresExactSourceDeduplicatesAndRejectsAttachments(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil {
		t.Fatal(err)
	}
	captured, err := client.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle)
	if err != nil {
		t.Fatalf("CaptureThread(selected synthetic thread) = %v, want nil", err)
	}
	if captured.SourceRef == "" || captured.SHA256 == "" || captured.Duplicate || len(captured.Messages) != 1 ||
		!strings.Contains(captured.Messages[0].BodyText, "[SYNTHETIC]") || captured.Messages[0].MessageRef == "" {
		t.Fatalf("CaptureThread result = %+v, want stored synthetic source, display text, and opaque message ref", captured)
	}
	encodedCapture, err := json.Marshal(captured)
	if err != nil {
		t.Fatalf("marshal CaptureThread DTO: %v", err)
	}
	for _, providerID := range []string{"thread-1", "message-1"} {
		if strings.Contains(string(encodedCapture), providerID) {
			t.Errorf("CaptureThread DTO exposed raw Gmail identifier %q: %s", providerID, encodedCapture)
		}
	}
	if mailbox.sourceCount() != 1 || google.attachmentCalls != 0 {
		t.Fatalf("source count=%d attachment calls=%d, want 1 and 0", mailbox.sourceCount(), google.attachmentCalls)
	}
	mailbox.mu.Lock()
	var stored SourceRecord
	for _, value := range mailbox.sources {
		stored = value
	}
	mailbox.mu.Unlock()
	digest := sha256.Sum256(stored.RawResponse)
	if len(stored.RawResponse) == 0 || stored.SHA256 != captured.SHA256 || hex.EncodeToString(digest[:]) != stored.SHA256 ||
		len(stored.DisplayMessages) != 1 || stored.DisplayMessages[0].MessageRef != captured.Messages[0].MessageRef {
		t.Fatalf("stored source hash=%q length=%d refs=%+v, want exact response hash and stable message ref", stored.SHA256, len(stored.RawResponse), stored.DisplayMessages)
	}
	again, err := client.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle)
	if err != nil || !again.Duplicate || mailbox.sourceCount() != 1 || len(again.Messages) != 1 ||
		again.Messages[0].MessageRef != captured.Messages[0].MessageRef {
		t.Fatalf("CaptureThread(exact retry) = %+v err=%v sources=%d, want dedup with the same message ref", again, err, mailbox.sourceCount())
	}

	google.mu.Lock()
	google.includeAttachment = true
	google.mu.Unlock()
	if _, err := client.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle); !errors.Is(err, ErrAttachmentsUnsupported) {
		t.Fatalf("CaptureThread(attachment-bearing thread) = %v, want ErrAttachmentsUnsupported", err)
	}
	if mailbox.sourceCount() != 1 || google.attachmentCalls != 0 {
		t.Fatalf("attachment rejection changed source count to %d or called attachment endpoint %d times", mailbox.sourceCount(), google.attachmentCalls)
	}
}

func TestCaptureRevokedOwnerDuringFullReadDoesNotPersistOrReplay(t *testing.T) {
	client, google, credentials, mailbox, sessions, browser, now := newAuthenticatedTestClient(t)
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil || len(page.Threads) != 1 {
		t.Fatalf("ListThreads(synthetic selection) = %+v, %v", page, err)
	}
	delayed := &delayedFullThreadTransport{inner: google, started: make(chan struct{}, 1), release: make(chan struct{})}
	defer func() {
		select {
		case <-delayed.release:
		default:
			close(delayed.release)
		}
	}()
	captureClient, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: sessions, FlowTimeout: 2 * time.Second, HTTPTimeout: 2 * time.Second,
		Now: func() time.Time { return now },
	}, delayed)
	if err != nil {
		t.Fatalf("newClient(delayed synthetic full read) = %v", err)
	}
	captureDone := make(chan error, 1)
	go func() {
		_, captureErr := captureClient.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle)
		captureDone <- captureErr
	}()
	select {
	case <-delayed.started:
	case <-time.After(2 * time.Second):
		t.Fatal("capture did not reach the selected full message read")
	}
	sessions.setValid(testOwner, false)
	close(delayed.release)
	select {
	case err := <-captureDone:
		if !errors.Is(err, ErrOwnerSessionInvalid) {
			t.Fatalf("CaptureThread(owner revoked during full read) = %v, want ErrOwnerSessionInvalid", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("capture did not finish after the synthetic provider response")
	}
	if mailbox.sourceCount() != 0 {
		t.Fatal("revoked owner capture persisted exact message bytes")
	}
	google.mu.Lock()
	providerCalls := google.externalCalls
	google.mu.Unlock()
	if _, err := captureClient.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("CaptureThread(revoked session replay) = %v, want owner denial", err)
	}
	restartedOwner := OwnerSession{OwnerID: testOwner.OwnerID, SessionID: "fresh-synthetic-session"}
	sessions.setValid(restartedOwner, true)
	if _, err := captureClient.CaptureThread(context.Background(), restartedOwner, page.Threads[0].Handle); !errors.Is(err, ErrSelectionHandleInvalid) {
		t.Fatalf("CaptureThread(other session replay) = %v, want exact-session handle denial", err)
	}
	if sources, err := captureClient.ListSources(context.Background(), restartedOwner, 10); err != nil || len(sources) != 0 {
		t.Fatalf("ListSources(after denied capture) = %+v, %v, want no retained message", sources, err)
	}
	google.mu.Lock()
	providerCallsAfter := google.externalCalls
	google.mu.Unlock()
	if providerCallsAfter != providerCalls {
		t.Fatalf("revoked/other-session replay reached Gmail: calls %d to %d", providerCalls, providerCallsAfter)
	}
}

func TestCaptureRevocationWinsBeforeFinalSourceCommitLease(t *testing.T) {
	client, google, credentials, mailbox, sessions, browser, now := newAuthenticatedTestClient(t)
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil || len(page.Threads) != 1 {
		t.Fatalf("ListThreads(synthetic selection) = %+v, %v", page, err)
	}
	gate := &gatedCommitSessions{inner: sessions, entered: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(func() {
		select {
		case <-gate.release:
		default:
			close(gate.release)
		}
	})
	captureClient, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: gate, FlowTimeout: 2 * time.Second, HTTPTimeout: 2 * time.Second,
		Now: func() time.Time { return now },
	}, google)
	if err != nil {
		t.Fatalf("newClient(gated synthetic capture) = %v", err)
	}
	captureDone := make(chan error, 1)
	go func() {
		_, captureErr := captureClient.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle)
		captureDone <- captureErr
	}()
	select {
	case <-gate.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("capture did not reach the final owner lease")
	}
	sessions.setValid(testOwner, false)
	close(gate.release)
	select {
	case err := <-captureDone:
		if !errors.Is(err, ErrOwnerSessionInvalid) {
			t.Fatalf("CaptureThread(revocation wins) = %v, want owner denial", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("revoked capture did not finish")
	}
	if mailbox.sourceCount() != 0 {
		t.Fatal("revoked owner retained captured message bytes")
	}
	google.mu.Lock()
	providerCalls := google.externalCalls
	google.mu.Unlock()
	if _, err := captureClient.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("CaptureThread(revoked replay) = %v, want owner denial", err)
	}
	google.mu.Lock()
	providerCallsAfter := google.externalCalls
	google.mu.Unlock()
	if providerCallsAfter != providerCalls {
		t.Fatalf("revoked capture replay reached fake provider: %d to %d calls", providerCalls, providerCallsAfter)
	}
}

func TestCaptureWithoutOwnerCommitLeaseDoesNotReadProviderOrPersistSource(t *testing.T) {
	client, google, credentials, mailbox, sessions, browser, now := newAuthenticatedTestClient(t)
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil || len(page.Threads) != 1 {
		t.Fatalf("ListThreads(synthetic selection) = %+v, %v", page, err)
	}
	noLeaseClient, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: validatorWithoutCommitLease{sessions},
		FlowTimeout: 2 * time.Second, HTTPTimeout: 2 * time.Second, Now: func() time.Time { return now },
	}, google)
	if err != nil {
		t.Fatalf("newClient(without owner commit lease) = %v", err)
	}
	google.mu.Lock()
	providerCalls := google.externalCalls
	google.mu.Unlock()
	if _, err := noLeaseClient.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("CaptureThread(without owner commit lease) = %v, want unavailable", err)
	}
	google.mu.Lock()
	providerCallsAfter := google.externalCalls
	google.mu.Unlock()
	if providerCallsAfter != providerCalls || mailbox.sourceCount() != 0 {
		t.Fatalf("missing lease caused fake provider calls %d -> %d or stored %d sources; want neither", providerCalls, providerCallsAfter, mailbox.sourceCount())
	}
}

type blockingCapturedSourceStore struct {
	ProtectedMailboxStore
	started chan struct{}
	release chan struct{}
}

func (store *blockingCapturedSourceStore) SaveCapturedSource(ctx context.Context, ownerID string, source SourceRecord) (string, bool, error) {
	close(store.started)
	<-store.release
	return store.ProtectedMailboxStore.SaveCapturedSource(ctx, ownerID, source)
}

func TestCaptureCommitWinsBeforeOwnerRevocationAndFreshSessionReadsExactSource(t *testing.T) {
	client, google, credentials, mailbox, sessions, browser, now := newAuthenticatedTestClient(t)
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil || len(page.Threads) != 1 {
		t.Fatalf("ListThreads(synthetic selection) = %+v, %v", page, err)
	}
	blocking := &blockingCapturedSourceStore{ProtectedMailboxStore: mailbox, started: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(func() {
		select {
		case <-blocking.release:
		default:
			close(blocking.release)
		}
	})
	captureClient, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: blocking,
		Browser: browser, OwnerSessions: sessions, FlowTimeout: 2 * time.Second, HTTPTimeout: 2 * time.Second,
		Now: func() time.Time { return now },
	}, google)
	if err != nil {
		t.Fatalf("newClient(blocked synthetic source store) = %v", err)
	}
	type captureResult struct {
		thread CapturedThread
		err    error
	}
	captureDone := make(chan captureResult, 1)
	go func() {
		thread, captureErr := captureClient.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle)
		captureDone <- captureResult{thread: thread, err: captureErr}
	}()
	select {
	case <-blocking.started:
	case <-time.After(2 * time.Second):
		t.Fatal("capture did not enter protected source commit")
	}
	revoked := make(chan struct{})
	go func() { sessions.setValid(testOwner, false); close(revoked) }()
	close(blocking.release)
	var committed captureResult
	select {
	case committed = <-captureDone:
		if committed.err != nil || committed.thread.SourceRef == "" {
			t.Fatalf("CaptureThread(commit wins) = %+v, %v", committed.thread, committed.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("capture did not finish after source-store release")
	}
	select {
	case <-revoked:
	case <-time.After(2 * time.Second):
		t.Fatal("owner session revocation did not finish after source commit")
	}
	if mailbox.sourceCount() != 1 {
		t.Fatalf("source count after commit-wins revocation = %d, want one exact captured source", mailbox.sourceCount())
	}
	if _, err := captureClient.ListSources(context.Background(), testOwner, 10); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("ListSources(revoked initiating session) = %v, want owner denial", err)
	}
	freshOwner := OwnerSession{OwnerID: testOwner.OwnerID, SessionID: "fresh-synthetic-owner-session"}
	sessions.setValid(freshOwner, true)
	sources, err := captureClient.ListSources(context.Background(), freshOwner, 10)
	if err != nil || len(sources) != 1 || sources[0].SourceRef != committed.thread.SourceRef || sources[0].SHA256 != committed.thread.SHA256 {
		t.Fatalf("ListSources(fresh owner) = %+v, %v; want exactly committed digest/ref", sources, err)
	}
}

type delayedFullThreadTransport struct {
	inner   http.RoundTripper
	started chan struct{}
	release chan struct{}
}

func (transport *delayedFullThreadTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Path == "/gmail/v1/users/me/threads/thread-1" && request.URL.Query().Get("format") == "full" {
		select {
		case transport.started <- struct{}{}:
		default:
		}
		<-transport.release
	}
	return transport.inner.RoundTrip(request)
}

func TestImportedSourceIndexAndReadRecoverAfterOwnerSessionRestart(t *testing.T) {
	client, _, _, mailbox, sessions, _, _ := newAuthenticatedTestClient(t)
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil {
		t.Fatal(err)
	}
	captured, err := client.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle)
	if err != nil {
		t.Fatal(err)
	}

	restartedOwner := OwnerSession{OwnerID: testOwner.OwnerID, SessionID: "session-after-restart"}
	sessions.setValid(restartedOwner, true)
	index, err := client.ListSources(context.Background(), restartedOwner, 10)
	if err != nil || len(index) != 1 || index[0].ByteLength == 0 || index[0].MessageCount != 1 {
		t.Fatalf("ListSources(after owner-session restart) = %+v err=%v, want one bounded recovery entry", index, err)
	}
	encodedIndex, _ := json.Marshal(index)
	if strings.Contains(string(encodedIndex), "[SYNTHETIC]") || strings.Contains(string(encodedIndex), "thread-1") || strings.Contains(string(encodedIndex), "synthetic-access-token") {
		t.Fatalf("source index leaked content, provider IDs, or tokens: %s", encodedIndex)
	}
	recovered, err := client.ReadSource(context.Background(), restartedOwner, index[0].AccountFingerprint, index[0].SourceRef)
	if err != nil || recovered.SourceRef != index[0].SourceRef || recovered.SHA256 != index[0].SHA256 ||
		len(recovered.Messages) != 1 || !strings.Contains(recovered.Messages[0].BodyText, "[SYNTHETIC]") ||
		recovered.Messages[0].MessageRef == "" || recovered.Messages[0].MessageRef != captured.Messages[0].MessageRef {
		t.Fatalf("ReadSource(after owner-session restart) = %+v err=%v, want exact body and stable message ref", recovered, err)
	}
	encodedRead, _ := json.Marshal(recovered)
	if strings.Contains(string(encodedRead), "thread-1") || strings.Contains(string(encodedRead), "synthetic-access-token") || strings.Contains(string(encodedRead), "RawResponse") {
		t.Fatalf("read response leaked provider identifiers or credentials: %s", encodedRead)
	}
	if _, err := client.ReadSource(context.Background(), restartedOwner, strings.Repeat("0", 64), index[0].SourceRef); !errors.Is(err, ErrSourceNotFound) {
		t.Fatalf("ReadSource(wrong account binding) = %v, want indistinguishable not-found", err)
	}
	if _, err := client.ListSources(context.Background(), restartedOwner, MaxSelection+1); !errors.Is(err, ErrSelectionInvalid) {
		t.Fatalf("ListSources(over-bound limit) = %v, want bounded-selection failure", err)
	}

	mailbox.mu.Lock()
	for key, source := range mailbox.sources {
		if strings.HasPrefix(key, testOwner.OwnerID+"|") {
			source.RawResponse[0] ^= 0xff
			mailbox.sources[key] = source
			break
		}
	}
	mailbox.mu.Unlock()
	if _, err := client.ReadSource(context.Background(), restartedOwner, index[0].AccountFingerprint, index[0].SourceRef); !errors.Is(err, ErrProviderResponseInvalid) {
		t.Fatalf("ReadSource(tampered persisted bytes) = %v, want digest failure", err)
	}
}

func TestMultiMessageReferencesRecoverExactOrderedBodiesAfterRestart(t *testing.T) {
	client, google, _, mailbox, sessions, _, _ := newAuthenticatedTestClient(t)
	google.mu.Lock()
	google.threadResponse = fullMultiMessageThreadJSON("thread-1")
	google.mu.Unlock()
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil {
		t.Fatal(err)
	}
	captured, err := client.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle)
	if err != nil {
		t.Fatalf("CaptureThread(two-message synthetic thread) = %v, want nil", err)
	}
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatalf("LoadConnectedAccount(after capture) = %v, want synthetic account", err)
	}
	wantBodies := []string{"[SYNTHETIC] First exact plain-text body.", "[SYNTHETIC] Second exact plain-text body."}
	if len(captured.Messages) != len(wantBodies) {
		t.Fatalf("CaptureThread(two-message) returned %d messages, want %d", len(captured.Messages), len(wantBodies))
	}
	for index, want := range wantBodies {
		if captured.Messages[index].BodyText != want || captured.Messages[index].MessageRef == "" {
			t.Fatalf("captured message %d = body %q ref %q, want exact body %q and stable ref", index, captured.Messages[index].BodyText, captured.Messages[index].MessageRef, want)
		}
		if index > 0 && captured.Messages[index].MessageRef == captured.Messages[index-1].MessageRef {
			t.Fatalf("captured messages %d and %d share message_ref %q", index-1, index, captured.Messages[index].MessageRef)
		}
	}
	encodedCapture, err := json.Marshal(captured)
	if err != nil {
		t.Fatalf("marshal two-message captured DTO: %v", err)
	}
	for _, providerID := range []string{"thread-1", "message-a", "message-b"} {
		if strings.Contains(string(encodedCapture), providerID) {
			t.Errorf("two-message owner DTO exposed provider ID %q: %s", providerID, encodedCapture)
		}
	}

	restartedOwner := OwnerSession{OwnerID: testOwner.OwnerID, SessionID: "two-message-restart"}
	sessions.setValid(restartedOwner, true)
	recovered, err := client.ReadSource(context.Background(), restartedOwner, account.Fingerprint, captured.SourceRef)
	if err != nil {
		t.Fatalf("ReadSource(after restart) = %v, want exact synthetic recovery", err)
	}
	if len(recovered.Messages) != len(wantBodies) {
		t.Fatalf("ReadSource(after restart) returned %d messages, want %d", len(recovered.Messages), len(wantBodies))
	}
	for index, want := range wantBodies {
		if recovered.Messages[index].BodyText != want || recovered.Messages[index].MessageRef != captured.Messages[index].MessageRef {
			t.Errorf("recovered message %d = body %q ref %q, want body %q with original ref %q", index, recovered.Messages[index].BodyText, recovered.Messages[index].MessageRef, want, captured.Messages[index].MessageRef)
		}
	}

	mailbox.mu.Lock()
	for key, source := range mailbox.sources {
		if strings.HasSuffix(key, "|"+captured.SHA256) {
			source.DisplayMessages[0], source.DisplayMessages[1] = source.DisplayMessages[1], source.DisplayMessages[0]
			mailbox.sources[key] = source
			break
		}
	}
	mailbox.mu.Unlock()
	if _, err := client.ReadSource(context.Background(), restartedOwner, account.Fingerprint, captured.SourceRef); !errors.Is(err, ErrProviderResponseInvalid) {
		t.Fatalf("ReadSource(reordered stored message projection) = %v, want fail-closed exact-order rejection", err)
	}
}

func TestSourceRecoveryRechecksOwnerAndFailsClosedWhenProtectedStoreUnavailable(t *testing.T) {
	client, _, _, mailbox, sessions, _, _ := newAuthenticatedTestClient(t)
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil {
		t.Fatal(err)
	}
	captured, err := client.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle)
	if err != nil {
		t.Fatal(err)
	}
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	unauthorized := OwnerSession{OwnerID: testOwner.OwnerID, SessionID: "revoked-session"}
	sessions.setValid(unauthorized, false)
	if _, err := client.ListSources(context.Background(), unauthorized, 10); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("ListSources(revoked same-owner session) = %v, want owner denial", err)
	}
	if _, err := client.ReadSource(context.Background(), unauthorized, account.Fingerprint, captured.SourceRef); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("ReadSource(revoked same-owner session) = %v, want owner denial", err)
	}

	mailbox.mu.Lock()
	mailbox.err = errors.New("synthetic protected store unavailable")
	mailbox.mu.Unlock()
	if _, err := client.ListSources(context.Background(), testOwner, 10); !errors.Is(err, ErrProtectedMailboxUnavailable) {
		t.Fatalf("ListSources(locked protected store) = %v, want fail-closed unavailable", err)
	}
	if _, err := client.ReadSource(context.Background(), testOwner, account.Fingerprint, captured.SourceRef); !errors.Is(err, ErrProtectedMailboxUnavailable) {
		t.Fatalf("ReadSource(locked protected store) = %v, want fail-closed unavailable", err)
	}
}

func TestAccessRefreshRevocationAndDisconnectBoundary(t *testing.T) {
	client, google, credentials, mailbox, _, _, now := newAuthenticatedTestClient(t)
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	bundle := tokenBundle{AccessToken: "synthetic-expired-token", RefreshToken: "synthetic-refresh-token", ExpiresAt: now.Add(-time.Minute), Scope: ScopeReadOnly}
	if err := client.saveTokenBundle(context.Background(), testOwner.OwnerID, account.Fingerprint, bundle); err != nil {
		t.Fatal(err)
	}
	page, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil || len(page.Threads) != 1 || google.refreshCalls != 1 {
		t.Fatalf("ListThreads(expired access token) = page=%+v err=%v refreshes=%d, want refreshed result", page, err, google.refreshCalls)
	}
	google.mu.Lock()
	google.profileUnauthorized = true
	google.mu.Unlock()
	if _, err := client.ListThreads(context.Background(), testOwner, testSelection()); err != nil || google.refreshCalls != 2 {
		t.Fatalf("ListThreads(use-time 401) err=%v refreshes=%d, want one forced refresh", err, google.refreshCalls)
	}

	bundle = tokenBundle{AccessToken: "synthetic-expired-token", RefreshToken: "synthetic-refresh-token", ExpiresAt: now.Add(-time.Minute), Scope: ScopeReadOnly}
	if err := client.saveTokenBundle(context.Background(), testOwner.OwnerID, account.Fingerprint, bundle); err != nil {
		t.Fatal(err)
	}
	google.mu.Lock()
	google.invalidGrant = true
	google.mu.Unlock()
	if _, err := client.ListThreads(context.Background(), testOwner, testSelection()); !errors.Is(err, ErrConsentRequired) {
		t.Fatalf("ListThreads(invalid_grant) = %v, want ErrConsentRequired", err)
	}
	updated, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil || updated.Permission != PermissionReconsentRequired || len(credentials.raw(credentialBinding(testOwner.OwnerID, account.Fingerprint))) != 0 {
		t.Fatalf("after invalid_grant account=%q err=%v credential-bytes=%d, want reconsent and deleted token", updated.Permission, err, len(credentials.raw(credentialBinding(testOwner.OwnerID, account.Fingerprint))))
	}
	accountView, err := client.Account(context.Background(), testOwner)
	if err != nil || accountView.Email != "owner@example.test" || accountView.Scope != ScopeReadOnly || accountView.Permission != PermissionReconsentRequired || accountView.RefreshStored {
		t.Fatalf("Account(after invalid_grant) = %+v, %v; want owner-visible reconsent status without stored credentials", accountView, err)
	}
	google.mu.Lock()
	google.invalidGrant = false
	google.mu.Unlock()
	if err := client.saveTokenBundle(context.Background(), testOwner.OwnerID, account.Fingerprint, tokenBundle{AccessToken: "synthetic-access-token", RefreshToken: "synthetic-refresh-token", ExpiresAt: now.Add(time.Hour), Scope: ScopeReadOnly}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListThreads(context.Background(), testOwner, testSelection()); !errors.Is(err, ErrConsentRequired) {
		t.Fatalf("ListThreads(reconsent state) = %v, want ErrConsentRequired", err)
	}
	if err := mailbox.SetAccountPermission(context.Background(), testOwner.OwnerID, account.Fingerprint, PermissionConnected); err != nil {
		t.Fatal(err)
	}
	page, err = client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle); err != nil {
		t.Fatal(err)
	}
	if err := client.Disconnect(context.Background(), testOwner); err != nil {
		t.Fatalf("Disconnect(owner) = %v, want nil", err)
	}
	if _, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID); !errors.Is(err, credentialvault.ErrNotFound) || mailbox.sourceCount() != 1 {
		t.Fatalf("after Disconnect account error=%v sources=%d, want no link and retained imported source", err, mailbox.sourceCount())
	}
	if len(credentials.raw(credentialBinding(testOwner.OwnerID, account.Fingerprint))) != 0 {
		t.Fatal("credential remains after Disconnect")
	}
	google.mu.Lock()
	externalCallsBeforePostDisconnectSync := google.externalCalls
	google.mu.Unlock()
	if _, err := client.SyncHistory(context.Background(), testOwner, testSelection()); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("SyncHistory(after Disconnect) = %v, want ErrNotConnected", err)
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.externalCalls != externalCallsBeforePostDisconnectSync {
		t.Fatalf("SyncHistory(after Disconnect) issued provider requests: %d -> %d", externalCallsBeforePostDisconnectSync, google.externalCalls)
	}
}

func TestDisconnectRemovesOnlyTargetOwnersConnectionAndKeepsSourceReadback(t *testing.T) {
	client, google, credentials, mailbox, sessions, _, _ := newAuthenticatedTestClient(t)
	selection := testSelection()
	ownerOneAccount, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatalf("LoadConnectedAccount(owner one) = %v", err)
	}
	ownerOnePage, err := client.ListThreads(context.Background(), testOwner, selection)
	if err != nil || len(ownerOnePage.Threads) != 1 {
		t.Fatalf("ListThreads(owner one) = %+v, %v; want one synthetic source candidate", ownerOnePage, err)
	}
	ownerOneSource, err := client.CaptureThread(context.Background(), testOwner, ownerOnePage.Threads[0].Handle)
	if err != nil || ownerOneSource.SourceRef == "" || ownerOneSource.SHA256 == "" {
		t.Fatalf("CaptureThread(owner one) = %+v, %v; want retained exact source", ownerOneSource, err)
	}

	ownerTwo := OwnerSession{OwnerID: "owner-two", SessionID: "session-two"}
	sessions.setValid(ownerTwo, true)
	flow, err := client.StartConnect(context.Background(), ownerTwo)
	if err != nil {
		t.Fatalf("StartConnect(owner two) = %v", err)
	}
	if _, err := client.WaitConnect(context.Background(), ownerTwo, flow.ID); err != nil {
		t.Fatalf("WaitConnect(owner two) = %v", err)
	}
	ownerTwoAccount, err := mailbox.LoadConnectedAccount(context.Background(), ownerTwo.OwnerID)
	if err != nil {
		t.Fatalf("LoadConnectedAccount(owner two) = %v", err)
	}
	ownerTwoPage, err := client.ListThreads(context.Background(), ownerTwo, selection)
	if err != nil || len(ownerTwoPage.Threads) != 1 {
		t.Fatalf("ListThreads(owner two) = %+v, %v; want one synthetic source candidate", ownerTwoPage, err)
	}
	ownerTwoSource, err := client.CaptureThread(context.Background(), ownerTwo, ownerTwoPage.Threads[0].Handle)
	if err != nil || ownerTwoSource.SourceRef == "" || ownerTwoSource.SHA256 == "" {
		t.Fatalf("CaptureThread(owner two) = %+v, %v; want separate retained source", ownerTwoSource, err)
	}
	ownerTwoCredential := credentials.raw(credentialBinding(ownerTwo.OwnerID, ownerTwoAccount.Fingerprint))
	if len(ownerTwoCredential) == 0 {
		t.Fatal("owner two connection has no synthetic protected credential")
	}
	ownerTwoHistory, err := mailbox.LoadHistoryState(context.Background(), ownerTwo.OwnerID, ownerTwoAccount.Fingerprint)
	if err != nil {
		t.Fatalf("LoadHistoryState(owner two before disconnect) = %v", err)
	}

	if err := client.Disconnect(context.Background(), testOwner); err != nil {
		t.Fatalf("Disconnect(owner one) = %v", err)
	}
	if _, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("LoadConnectedAccount(owner one after disconnect) = %v; want removed connection", err)
	}
	if _, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, ownerOneAccount.Fingerprint); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("LoadHistoryState(owner one after disconnect) = %v; want only that owner's cursor removed", err)
	}
	if len(credentials.raw(credentialBinding(testOwner.OwnerID, ownerOneAccount.Fingerprint))) != 0 {
		t.Fatal("owner one credential remains after disconnect")
	}
	remainingOwnerTwoCredential := credentials.raw(credentialBinding(ownerTwo.OwnerID, ownerTwoAccount.Fingerprint))
	if string(remainingOwnerTwoCredential) != string(ownerTwoCredential) {
		t.Fatalf("owner two credential changed across owner one disconnect: bytes %d -> %d", len(ownerTwoCredential), len(remainingOwnerTwoCredential))
	}
	remainingOwnerTwoAccount, err := mailbox.LoadConnectedAccount(context.Background(), ownerTwo.OwnerID)
	if err != nil || remainingOwnerTwoAccount.Fingerprint != ownerTwoAccount.Fingerprint || remainingOwnerTwoAccount.Permission != PermissionConnected {
		t.Fatalf("LoadConnectedAccount(owner two after disconnect) = %+v, %v; want same connected account", remainingOwnerTwoAccount, err)
	}
	remainingOwnerTwoHistory, err := mailbox.LoadHistoryState(context.Background(), ownerTwo.OwnerID, ownerTwoAccount.Fingerprint)
	if err != nil || !reflect.DeepEqual(remainingOwnerTwoHistory, ownerTwoHistory) {
		t.Fatalf("LoadHistoryState(owner two after disconnect) = %+v, %v; want unchanged state %+v", remainingOwnerTwoHistory, err, ownerTwoHistory)
	}
	if mailbox.sourceCount() != 2 {
		t.Fatalf("source records after owner one disconnect = %d; want both owners' records retained", mailbox.sourceCount())
	}
	for _, source := range []struct {
		owner   OwnerSession
		account StoredAccount
		want    CapturedThread
	}{{testOwner, ownerOneAccount, ownerOneSource}, {ownerTwo, ownerTwoAccount, ownerTwoSource}} {
		readback, err := client.ReadSource(context.Background(), source.owner, source.account.Fingerprint, source.want.SourceRef)
		if err != nil || readback.SourceRef != source.want.SourceRef || readback.SHA256 != source.want.SHA256 || len(readback.Messages) != 1 ||
			readback.Messages[0].BodyText != "[SYNTHETIC] Hello from a bounded local fixture." {
			t.Errorf("ReadSource(%s after owner one disconnect) = %+v, %v; want exact retained source readback", source.owner.OwnerID, readback, err)
		}
	}

	google.mu.Lock()
	externalCallsBefore := google.externalCalls
	google.mu.Unlock()
	if _, err := client.SyncHistory(context.Background(), testOwner, selection); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("SyncHistory(owner one after disconnect) = %v; want reconnect required", err)
	}
	google.mu.Lock()
	if google.externalCalls != externalCallsBefore {
		google.mu.Unlock()
		t.Fatalf("SyncHistory(owner one while disconnected) made provider calls: %d -> %d", externalCallsBefore, google.externalCalls)
	}
	google.mu.Unlock()
	newFlow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(owner one fresh consent) = %v", err)
	}
	if _, err := client.WaitConnect(context.Background(), testOwner, newFlow.ID); err != nil {
		t.Fatalf("WaitConnect(owner one fresh consent) = %v", err)
	}
	if page, err := client.ListThreads(context.Background(), testOwner, selection); err != nil || len(page.Threads) != 1 {
		t.Fatalf("ListThreads(owner one after fresh consent) = %+v, %v; want reads restored only after new owner consent", page, err)
	}
	if string(credentials.raw(credentialBinding(ownerTwo.OwnerID, ownerTwoAccount.Fingerprint))) != string(ownerTwoCredential) {
		t.Fatal("owner one reconnect changed owner two's credential")
	}
}

func TestHistorySyncCheckpointsBoundedPagesAndDeduplicatesSources(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	selection := testSelection()
	google.mu.Lock()
	google.profileHistoryID = "102"
	google.historyPages = []string{
		`{"historyId":"102","nextPageToken":"synthetic-history-page-token","history":[{"messagesAdded":[{"message":{"id":"message-1","threadId":"thread-1"}},{"message":{"id":"message-2","threadId":"thread-1"}}]}]}`,
		`{"historyId":"102","history":[]}`,
	}
	google.mu.Unlock()

	receipt, err := client.SyncHistory(context.Background(), testOwner, selection)
	if err != nil || receipt.Captured != 1 || receipt.Duplicates != 0 || receipt.More {
		t.Fatalf("SyncHistory(two synthetic pages) = %+v err=%v, want one exact capture, no duplicates, complete cursor", receipt, err)
	}
	if mailbox.sourceCount() != 1 || google.historyCalls != 2 {
		t.Fatalf("history calls=%d stored sources=%d, want two pages and one deduplicated thread", google.historyCalls, mailbox.sourceCount())
	}
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || state.StartHistoryID != "102" || state.PageToken != "" || state.NextPageToken != "" || len(state.PendingThreadIDs) != 0 {
		t.Fatalf("history state after page commit = %+v err=%v, want fully advanced protected cursor 102", state, err)
	}
	encoded, _ := json.Marshal(receipt)
	if strings.Contains(string(encoded), "synthetic-history-page-token") || strings.Contains(string(encoded), "thread-1") {
		t.Fatalf("history receipt leaked provider cursor or thread ID: %s", encoded)
	}

	google.mu.Lock()
	google.profileHistoryID = "103"
	google.historyPages = []string{`{"historyId":"103","history":[{"messagesAdded":[{"message":{"id":"message-1","threadId":"thread-1"}}]}]}`}
	google.mu.Unlock()
	replay, err := client.SyncHistory(context.Background(), testOwner, selection)
	if err != nil || replay.Captured != 0 || replay.Duplicates != 1 || mailbox.sourceCount() != 1 {
		t.Fatalf("SyncHistory(replayed thread) = %+v err=%v sources=%d, want exact source deduplication", replay, err, mailbox.sourceCount())
	}
}

func TestHistorySyncRejectsRepeatedProviderPageTokenBeforeCheckpoint(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	google.mu.Lock()
	google.profileHistoryID = "102"
	google.historyPages = make([]string, MaxHistoryPages)
	for index := range google.historyPages {
		google.historyPages[index] = `{"historyId":"102","nextPageToken":"synthetic-repeated-history-token","history":[{"messagesAdded":[{"message":{"id":"message-1","threadId":"thread-1"}}]}]}`
	}
	google.mu.Unlock()

	if receipt, err := client.SyncHistory(context.Background(), testOwner, testSelection()); !errors.Is(err, ErrProviderResponseInvalid) || receipt != (HistoryReceipt{}) {
		t.Fatalf("SyncHistory(repeated provider page token) = %+v, %v; want a fail-closed empty receipt", receipt, err)
	}
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || state.StartHistoryID != "101" || state.PageToken != "synthetic-repeated-history-token" ||
		state.NextPageToken != "" || state.TargetHistoryID != "102" || len(state.PendingThreadIDs) != 0 || mailbox.sourceCount() != 1 {
		t.Fatalf("history after repeated page token = %+v, %v sources=%d; want only the first committed page", state, err, mailbox.sourceCount())
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.historyCalls != 2 {
		t.Fatalf("history calls after repeated page token = %d; want one accepted page and one rejected replay", google.historyCalls)
	}
}

func TestHistorySyncPermissionLossMidBatchPreservesSourceAndPendingCursor(t *testing.T) {
	client, google, credentials, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	selection := testSelection()
	page, err := client.ListThreads(context.Background(), testOwner, selection)
	if err != nil || len(page.Threads) != 1 {
		t.Fatalf("ListThreads(existing synthetic source) = %+v, %v; want one selected thread", page, err)
	}
	existing, err := client.CaptureThread(context.Background(), testOwner, page.Threads[0].Handle)
	if err != nil || existing.SourceRef == "" || existing.SHA256 == "" {
		t.Fatalf("CaptureThread(existing synthetic source) = %+v, %v; want one exact retained source", existing, err)
	}
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatalf("LoadConnectedAccount(before history sync) = %v", err)
	}
	before, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil {
		t.Fatalf("LoadHistoryState(before history sync) = %v", err)
	}
	google.mu.Lock()
	threadGetsBefore := google.threadGetCalls
	historyCallsBefore := google.historyCalls
	google.profileHistoryID = "102"
	google.historyPages = []string{
		`{"historyId":"102","nextPageToken":"synthetic-history-page-token","history":[{"messagesAdded":[{"message":{"id":"message-1","threadId":"thread-1"}},{"message":{"id":"message-2","threadId":"thread-2"}}]}]}`,
		`{"historyId":"102","history":[]}`,
	}
	google.permissionDeniedThreadGetAt = threadGetsBefore + 3 // thread-1 metadata/full succeed; thread-2 metadata is denied.
	google.mu.Unlock()

	receipt, syncErr := client.SyncHistory(context.Background(), testOwner, selection)
	if !errors.Is(syncErr, ErrPermissionDenied) {
		t.Fatalf("SyncHistory(permission loss during second thread) = %+v, %v; want ErrPermissionDenied", receipt, syncErr)
	}
	if receipt != (HistoryReceipt{}) {
		t.Fatalf("SyncHistory(permission loss) returned partial receipt %+v; want empty receipt", receipt)
	}
	if strings.Contains(syncErr.Error(), "permission expired during sync") || strings.Contains(syncErr.Error(), "private detail") {
		t.Fatalf("SyncHistory(permission loss) leaked provider detail: %v", syncErr)
	}

	wantPending := cloneHistoryState(before)
	wantPending.NextPageToken = "synthetic-history-page-token"
	wantPending.TargetHistoryID = "102"
	wantPending.PendingThreadIDs = []string{"thread-1", "thread-2"}
	after, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || !reflect.DeepEqual(after, wantPending) {
		t.Fatalf("history checkpoint after permission loss = %+v, %v; want unchanged base cursor plus exact pending batch %+v", after, err, wantPending)
	}
	if mailbox.sourceCount() != 1 {
		t.Fatalf("retained sources after permission loss = %d; want the one pre-existing source and no partial batch writes", mailbox.sourceCount())
	}
	storedSources, err := client.ListSources(context.Background(), testOwner, 10)
	if err != nil || len(storedSources) != 1 || storedSources[0].SourceRef != existing.SourceRef || storedSources[0].SHA256 != existing.SHA256 {
		t.Fatalf("ListSources(after permission loss) = %+v, %v; want exact prior source only", storedSources, err)
	}
	readback, err := client.ReadSource(context.Background(), testOwner, account.Fingerprint, existing.SourceRef)
	if err != nil || readback.SHA256 != existing.SHA256 || len(readback.Messages) != 1 ||
		readback.Messages[0].BodyText != "[SYNTHETIC] Hello from a bounded local fixture." {
		t.Fatalf("ReadSource(prior source after permission loss) = %+v, %v; want exact prior source still readable locally", readback, err)
	}
	updated, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil || updated.Permission != PermissionReconsentRequired {
		t.Fatalf("account after mid-sync permission loss = %+v, %v; want reconsent required", updated, err)
	}
	if credentials.raw(credentialBinding(testOwner.OwnerID, account.Fingerprint)) != nil {
		t.Fatalf("Google credential remains after mid-sync permission loss; want it cleared pending owner re-consent")
	}
	google.mu.Lock()
	threadGetsAfter := google.threadGetCalls
	historyCallsAfter := google.historyCalls
	remainingPages := len(google.historyPages)
	externalCallsBeforeRetry := google.externalCalls
	google.mu.Unlock()
	if threadGetsAfter != threadGetsBefore+3 || historyCallsAfter != historyCallsBefore+1 || remainingPages != 1 {
		t.Fatalf("provider work after mid-sync permission loss: thread GETs %d->%d, history pages %d->%d, queued pages %d; want stop on denied metadata before full thread/next page", threadGetsBefore, threadGetsAfter, historyCallsBefore, historyCallsAfter, remainingPages)
	}
	if _, err := client.SyncHistory(context.Background(), testOwner, selection); !errors.Is(err, ErrConsentRequired) {
		t.Fatalf("SyncHistory(after permission loss) = %v; want fail-closed ErrConsentRequired", err)
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.externalCalls != externalCallsBeforeRetry || google.threadGetCalls != threadGetsAfter || google.historyCalls != historyCallsAfter {
		t.Fatalf("provider activity after reconsent-required sync: external %d->%d, thread GETs %d->%d, history %d->%d; want no further provider call", externalCallsBeforeRetry, google.externalCalls, threadGetsAfter, google.threadGetCalls, historyCallsAfter, google.historyCalls)
	}
}

func TestHistorySyncResumesCheckpointedThreadAfterProviderFailureAndClientRestart(t *testing.T) {
	client, google, credentials, mailbox, sessions, browser, now := newAuthenticatedTestClient(t)
	google.mu.Lock()
	google.profileHistoryID = "102"
	google.historyPages = []string{`{"historyId":"102","history":[{"messagesAdded":[{"message":{"id":"message-1","threadId":"thread-1"}}]}]}`}
	google.threadGetUnavailable = 3
	google.mu.Unlock()

	if _, err := client.SyncHistory(context.Background(), testOwner, testSelection()); !errors.Is(err, ErrProviderUnavailable) {
		google.mu.Lock()
		threadCalls, historyCalls, remainingFailures := google.threadGetCalls, google.historyCalls, google.threadGetUnavailable
		google.mu.Unlock()
		t.Fatalf("SyncHistory(transient thread outage) = %v, want a bounded provider-unavailable error (thread GETs=%d history GETs=%d remaining failures=%d sources=%d)", err, threadCalls, historyCalls, remainingFailures, mailbox.sourceCount())
	}
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || checkpoint.StartHistoryID != "101" || checkpoint.TargetHistoryID != "102" ||
		strings.Join(checkpoint.PendingThreadIDs, "\x00") != "thread-1" || mailbox.sourceCount() != 0 {
		t.Fatalf("checkpoint after provider outage = %+v, err=%v, sources=%d; want unadvanced cursor with exact pending thread", checkpoint, err, mailbox.sourceCount())
	}
	google.mu.Lock()
	historyCallsAfterFailure := google.historyCalls
	google.mu.Unlock()

	// A new Client models a process restart while retaining only the injected
	// synthetic stores. The provider history page must not be fetched again;
	// the exact checkpointed thread is resumed and committed with its source.
	restarted := makeTestClient(t, browser, google, credentials, mailbox, sessions, func() time.Time { return now }, 2*time.Second)
	receipt, err := restarted.SyncHistory(context.Background(), testOwner, testSelection())
	if err != nil || receipt.Captured != 1 || receipt.Duplicates != 0 || receipt.More {
		t.Fatalf("SyncHistory(after synthetic client restart) = %+v, err=%v; want one recovered capture and a complete cursor", receipt, err)
	}
	finalState, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || finalState.StartHistoryID != "102" || finalState.PageToken != "" || finalState.NextPageToken != "" ||
		finalState.TargetHistoryID != "" || len(finalState.PendingThreadIDs) != 0 || mailbox.sourceCount() != 1 {
		t.Fatalf("history state after restart recovery = %+v, err=%v, sources=%d; want cursor 102 and one exact source", finalState, err, mailbox.sourceCount())
	}
	sources, err := restarted.ListSources(context.Background(), testOwner, 10)
	if err != nil || len(sources) != 1 {
		t.Fatalf("ListSources(after synthetic client restart) = %+v, err=%v; want one imported source", sources, err)
	}
	readback, err := restarted.ReadSource(context.Background(), testOwner, account.Fingerprint, sources[0].SourceRef)
	if err != nil || readback.SHA256 != sources[0].SHA256 || len(readback.Messages) != 1 ||
		readback.Messages[0].BodyText != "[SYNTHETIC] Hello from a bounded local fixture." {
		t.Fatalf("ReadSource(after history recovery) = %+v, err=%v; want exact synthetic content and digest", readback, err)
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.historyCalls != historyCallsAfterFailure {
		t.Fatalf("history page fetches after restart = %d, want no replay of the committed page (%d)", google.historyCalls, historyCallsAfterFailure)
	}
}

func TestHistorySyncCancellationBeforeSourceCheckpointKeepsPendingCursorAndRetriesSafely(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatalf("LoadConnectedAccount(synthetic Gmail owner) = %v, want nil", err)
	}
	before, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil {
		t.Fatalf("LoadHistoryState(before cancellation) = %v, want nil", err)
	}
	google.mu.Lock()
	google.profileHistoryID = "102"
	google.historyPages = []string{`{"historyId":"102","history":[{"messagesAdded":[{"message":{"id":"message-1","threadId":"thread-1"}}]}]}`}
	google.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mailbox.mu.Lock()
	mailbox.cancelBeforeHistoryCommit = cancel
	mailbox.mu.Unlock()
	failedReceipt, syncErr := client.SyncHistory(ctx, testOwner, testSelection())
	if !errors.Is(syncErr, ErrProtectedMailboxUnavailable) {
		t.Fatalf("SyncHistory(cancel at source checkpoint) = %+v, %v; want generic protected-store failure", failedReceipt, syncErr)
	}
	if failedReceipt.Captured != 0 || failedReceipt.Duplicates != 0 || failedReceipt.SyncedAt != (time.Time{}) {
		t.Fatalf("SyncHistory(cancel at source checkpoint) returned a partial receipt: %+v", failedReceipt)
	}
	afterCancel, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	wantPending := cloneHistoryState(before)
	wantPending.TargetHistoryID = "102"
	wantPending.PendingThreadIDs = []string{"thread-1"}
	if err != nil || !reflect.DeepEqual(afterCancel, wantPending) || mailbox.sourceCount() != 0 {
		t.Fatalf("cancelled source checkpoint changed captured state: before=%+v after=%+v err=%v sources=%d; want original cursor, pending thread, and no content", before, afterCancel, err, mailbox.sourceCount())
	}
	if strings.Contains(syncErr.Error(), "Hello from a bounded local fixture") {
		t.Fatalf("cancelled source checkpoint exposed synthetic body in its error: %v", syncErr)
	}

	google.mu.Lock()
	historyCallsAfterCancel := google.historyCalls
	google.mu.Unlock()
	recovered, err := client.SyncHistory(context.Background(), testOwner, testSelection())
	if err != nil || recovered.Captured != 1 || recovered.Duplicates != 0 || recovered.More {
		t.Fatalf("SyncHistory(retry exact pending thread) = %+v, %v; want one recovered source and completed cursor", recovered, err)
	}
	final, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || final.StartHistoryID != "102" || final.TargetHistoryID != "" || len(final.PendingThreadIDs) != 0 || mailbox.sourceCount() != 1 {
		t.Fatalf("history after safe retry = %+v, %v sources=%d; want cursor 102 and one exact source", final, err, mailbox.sourceCount())
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.historyCalls != historyCallsAfterCancel {
		t.Fatalf("safe retry fetched a new history page: calls %d -> %d; want resume from the already checkpointed thread", historyCallsAfterCancel, google.historyCalls)
	}
}

func TestHistorySelectionChangeResyncsBeforeResumingPendingCheckpoint(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	priorSelection := testSelection()
	priorSelection.After = priorSelection.After.Add(-24 * time.Hour)
	checkpoint := cloneHistoryState(state)
	checkpoint.SelectionSHA256 = historySelectionSHA256(priorSelection)
	checkpoint.PageToken = "synthetic-prior-selection-page"
	checkpoint.TargetHistoryID = "102"
	checkpoint.PendingThreadIDs = []string{"thread-2"}
	if _, err := mailbox.CommitHistoryPage(context.Background(), testOwner.OwnerID, account.Fingerprint, state, checkpoint, nil); err != nil {
		t.Fatalf("CommitHistoryPage(prior selection checkpoint) = %v", err)
	}
	google.mu.Lock()
	google.profileHistoryID = "103"
	historyCallsBefore := google.historyCalls
	google.mu.Unlock()

	selection := testSelection()
	receipt, err := client.SyncHistory(context.Background(), testOwner, selection)
	if err != nil || !receipt.FullResync || receipt.ResyncReason != HistoryResyncSelectionChanged || receipt.Captured != 1 {
		t.Fatalf("SyncHistory(changed selection with pending page) = %+v, %v; want bounded selection resync before pending-page continuation", receipt, err)
	}
	final, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || final.StartHistoryID != "103" || final.SelectionSHA256 != historySelectionSHA256(selection) ||
		final.PageToken != "" || final.NextPageToken != "" || final.TargetHistoryID != "" || len(final.PendingThreadIDs) != 0 {
		t.Fatalf("history state after changed-selection resync = %+v, %v; want cursor 103 bound to new selection with no old pending page", final, err)
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.historyCalls != historyCallsBefore {
		t.Fatalf("provider history page was continued across a selection change: calls %d -> %d", historyCallsBefore, google.historyCalls)
	}
	if len(google.threadListQueries) != 1 {
		t.Fatalf("bounded selection resync list calls = %d, want exactly one", len(google.threadListQueries))
	}
	wantQuery, err := selectionQuery(selection)
	if err != nil || google.threadListQueries[0].Get("q") != wantQuery || google.threadListQueries[0].Get("labelIds") != "INBOX" {
		t.Fatalf("resync query = %v, want exact current date/label selection %q", google.threadListQueries[0], wantQuery)
	}
}

func TestFirstHistorySyncBindsUnqualifiedCursorToExplicitSelection(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	unbound := cloneHistoryState(state)
	unbound.SelectionSHA256 = ""
	if _, err := mailbox.CommitHistoryPage(context.Background(), testOwner.OwnerID, account.Fingerprint, state, unbound, nil); err != nil {
		t.Fatalf("CommitHistoryPage(unbound initial cursor) = %v", err)
	}
	google.mu.Lock()
	google.profileHistoryID = "102"
	historyCallsBefore := google.historyCalls
	google.mu.Unlock()

	selection := testSelection()
	receipt, err := client.SyncHistory(context.Background(), testOwner, selection)
	if err != nil || !receipt.FullResync || receipt.ResyncReason != HistoryResyncSelectionUnbound || receipt.Captured != 1 {
		t.Fatalf("SyncHistory(first explicit selection) = %+v, %v; want bounded resync to bind the cursor", receipt, err)
	}
	final, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || final.StartHistoryID != "102" || final.SelectionSHA256 != historySelectionSHA256(selection) {
		t.Fatalf("bound history state = %+v, %v; want cursor 102 and exact selection digest", final, err)
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.historyCalls != historyCallsBefore || google.threadListCalls != 1 {
		t.Fatalf("first bound sync calls history=%d (before %d), bounded list=%d; want no unbound history continuation and one list", google.historyCalls, historyCallsBefore, google.threadListCalls)
	}
}

func TestHistorySelectionDigestUsesNormalizedSelection(t *testing.T) {
	after := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	before := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	first := Selection{
		After: after, Before: before, LabelIDs: []string{"INBOX", "STARRED"},
		MaxThreads: 20, AttachmentPolicy: "excluded",
	}
	second := Selection{
		After:    after.In(time.FixedZone("synthetic-offset", -4*60*60)),
		Before:   before.In(time.FixedZone("synthetic-offset", -4*60*60)),
		LabelIDs: []string{"STARRED", "INBOX"}, MaxThreads: 20, AttachmentPolicy: "ignored-input",
	}
	if firstDigest, secondDigest := historySelectionSHA256(first), historySelectionSHA256(second); firstDigest == "" || firstDigest != secondDigest {
		t.Fatalf("normalized selection digests differ: %q != %q", firstDigest, secondDigest)
	}
}

func TestHistoryCursorExpiryAndUnsupportedSelectionFailClosed(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	google.mu.Lock()
	google.selectSecondPage = true
	google.mu.Unlock()
	initialPage, err := client.ListThreads(context.Background(), testOwner, testSelection())
	if err != nil || len(initialPage.Threads) != 1 {
		t.Fatalf("ListThreads(before expired-cursor resync) = %+v, %v; want one synthetic source candidate", initialPage, err)
	}
	initialSource, err := client.CaptureThread(context.Background(), testOwner, initialPage.Threads[0].Handle)
	if err != nil || initialSource.SourceRef == "" {
		t.Fatalf("CaptureThread(before expired-cursor resync) = %+v, %v; want one existing source for deduplication", initialSource, err)
	}
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	before, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	google.mu.Lock()
	google.expireHistory = true
	google.profileHistoryID = "102"
	google.threadListQueries = nil
	google.mu.Unlock()
	selection := testSelection()
	wantQuery, err := selectionQuery(selection)
	if err != nil {
		t.Fatalf("selectionQuery(testSelection()) = %v, want nil", err)
	}
	receipt, err := client.SyncHistory(context.Background(), testOwner, selection)
	if err != nil || !receipt.FullResync || receipt.Captured != 1 || receipt.Duplicates != 1 || receipt.More {
		t.Fatalf("SyncHistory(expired provider cursor) = %+v, %v; want one new and one deduplicated source from the bounded selection", receipt, err)
	}
	after, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || after.StartHistoryID != "102" || after.PageToken != "" || after.NextPageToken != "" || after.TargetHistoryID != "" || len(after.PendingThreadIDs) != 0 || mailbox.sourceCount() != 2 {
		t.Fatalf("expired cursor full-resync state: before=%+v after=%+v err=%v sources=%d", before, after, err, mailbox.sourceCount())
	}
	google.mu.Lock()
	if len(google.threadListQueries) != 2 {
		google.mu.Unlock()
		t.Fatalf("full resync thread-list query count = %d, want two bounded pages", len(google.threadListQueries))
	}
	selectionQueriesMatch := true
	for _, query := range google.threadListQueries {
		if query.Get("q") != wantQuery || len(query["labelIds"]) != 1 || query.Get("labelIds") != "INBOX" || query.Get("includeSpamTrash") != "false" {
			selectionQueriesMatch = false
			break
		}
	}
	google.mu.Unlock()
	if !selectionQueriesMatch {
		t.Errorf("full resync did not preserve exact current date/label selection %q and INBOX exclusion", wantQuery)
	}
	encoded, _ := json.Marshal(receipt)
	if strings.Contains(string(encoded), "thread-1") || strings.Contains(string(encoded), "synthetic-provider-page-token") || strings.Contains(string(encoded), "Hello from a bounded local fixture") {
		t.Errorf("full resync receipt leaked provider IDs, source content, or page tokens: %s", encoded)
	}
	replay, err := client.SyncHistory(context.Background(), testOwner, selection)
	if err != nil || !replay.FullResync || replay.Captured != 0 || replay.Duplicates != 2 || mailbox.sourceCount() != 2 {
		t.Fatalf("SyncHistory(replayed expired cursor full resync) = %+v, %v sources=%d; want two duplicates and no new source", replay, err, mailbox.sourceCount())
	}
	selection.Query = "from:sender@example.test"
	google.mu.Lock()
	google.expireHistory = false
	callsBefore := google.historyCalls
	listCallsBefore := google.threadListCalls
	google.mu.Unlock()
	if _, err := client.SyncHistory(context.Background(), testOwner, selection); !errors.Is(err, ErrHistorySelectionUnsupported) {
		t.Fatalf("SyncHistory(free-form query) = %v, want explicit unsupported-selection error", err)
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.historyCalls != callsBefore || google.threadListCalls != listCallsBefore {
		t.Fatalf("provider called for unsupported query: history %d->%d threads %d->%d", callsBefore, google.historyCalls, listCallsBefore, google.threadListCalls)
	}
}

func TestHistoryCursorGone410PermissionLossLeavesCursorUnadvanced(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatalf("LoadConnectedAccount(synthetic Gmail owner) = %v, want nil", err)
	}
	before, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil {
		t.Fatalf("LoadHistoryState(before 410) = %v, want nil", err)
	}
	google.mu.Lock()
	google.expireHistory = true
	google.historyStatus = http.StatusGone
	google.profileHistoryID = "202"
	google.denyThreadList = true
	callsBefore := google.historyCalls
	google.mu.Unlock()

	if _, err := client.SyncHistory(context.Background(), testOwner, testSelection()); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("SyncHistory(history 410 Gone followed by permission revocation) = %v, want permission denial", err)
	}
	after, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || after.StartHistoryID != before.StartHistoryID || after.PageToken != before.PageToken ||
		after.NextPageToken != before.NextPageToken || after.TargetHistoryID != before.TargetHistoryID ||
		strings.Join(after.PendingThreadIDs, "\x00") != strings.Join(before.PendingThreadIDs, "\x00") || mailbox.sourceCount() != 0 {
		t.Fatalf("SyncHistory(history 410 Gone plus permission loss) changed protected state: before=%+v after=%+v err=%v sources=%d", before, after, err, mailbox.sourceCount())
	}
	updated, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil || updated.Permission != PermissionReconsentRequired {
		t.Fatalf("account permission after resync revocation = %+v, %v; want reconsent required", updated, err)
	}
	google.mu.Lock()
	callsAfter := google.historyCalls
	listCalls := google.threadListCalls
	google.mu.Unlock()
	if callsAfter != callsBefore+1 || listCalls != 1 {
		t.Fatalf("SyncHistory(history 410 Gone plus permission loss) calls: history=%d (before %d), thread-list=%d; want one cursor probe and one denied bounded fallback", callsAfter, callsBefore, listCalls)
	}
}

func TestFailedFullResyncKeepsExpiredCursorForRetry(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	before, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	google.mu.Lock()
	google.expireHistory = true
	google.profileHistoryID = "303"
	google.threadGetUnavailable = 3
	google.mu.Unlock()
	if _, err := client.SyncHistory(context.Background(), testOwner, testSelection()); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("SyncHistory(full resync provider failure) = %v, want provider unavailable", err)
	}
	afterFailure, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || !reflect.DeepEqual(afterFailure, before) || mailbox.sourceCount() != 0 {
		t.Fatalf("history state after failed full resync = %+v err=%v sources=%d; want exact expired cursor and no source", afterFailure, err, mailbox.sourceCount())
	}
	receipt, err := client.SyncHistory(context.Background(), testOwner, testSelection())
	if err != nil || !receipt.FullResync || receipt.Captured != 1 || receipt.Duplicates != 0 {
		t.Fatalf("SyncHistory(retry full resync) = %+v, %v; want one captured selected source", receipt, err)
	}
	final, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || final.StartHistoryID != "303" || final.TargetHistoryID != "" || mailbox.sourceCount() != 1 {
		t.Fatalf("history state after successful retry = %+v err=%v sources=%d; want current cursor and one source", final, err, mailbox.sourceCount())
	}
}

func TestCorruptPersistedHistoryStateFailsClosedBeforeProviderCall(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	mailbox.mu.Lock()
	state := mailbox.history[testOwner.OwnerID+"|"+account.Fingerprint]
	state.TargetHistoryID = "not-a-google-history-id"
	mailbox.history[testOwner.OwnerID+"|"+account.Fingerprint] = state
	mailbox.mu.Unlock()
	google.mu.Lock()
	historyCalls := google.historyCalls
	google.mu.Unlock()
	if _, err := client.SyncHistory(context.Background(), testOwner, testSelection()); !errors.Is(err, ErrProtectedMailboxUnavailable) {
		t.Fatalf("SyncHistory(corrupt protected cursor) = %v, want fail-closed protected-store error", err)
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.historyCalls != historyCalls {
		t.Fatalf("provider called with corrupt protected cursor: before=%d after=%d", historyCalls, google.historyCalls)
	}
}

func TestCorruptSelectionBindingFailsBeforeAnyProviderCall(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	mailbox.mu.Lock()
	state := mailbox.history[testOwner.OwnerID+"|"+account.Fingerprint]
	state.SelectionSHA256 = "not-a-sha256"
	mailbox.history[testOwner.OwnerID+"|"+account.Fingerprint] = state
	mailbox.mu.Unlock()
	google.mu.Lock()
	profileCalls, historyCalls, listCalls := google.profileCalls, google.historyCalls, google.threadListCalls
	google.mu.Unlock()
	if _, err := client.SyncHistory(context.Background(), testOwner, testSelection()); !errors.Is(err, ErrProtectedMailboxUnavailable) {
		t.Fatalf("SyncHistory(corrupt selection binding) = %v, want fail-closed protected-store error", err)
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.profileCalls != profileCalls || google.historyCalls != historyCalls || google.threadListCalls != listCalls {
		t.Fatalf("provider called with corrupt selection binding: profile %d->%d history %d->%d list %d->%d", profileCalls, google.profileCalls, historyCalls, google.historyCalls, listCalls, google.threadListCalls)
	}
}

func TestCancelledReadDoesNotIssueProviderRequestOrAdvanceState(t *testing.T) {
	client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	before, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	google.mu.Lock()
	profileCalls := google.profileCalls
	google.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.SyncHistory(ctx, testOwner, testSelection()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("SyncHistory(cancelled context) = %v, want cancellation surfaced as unavailable", err)
	}
	after, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || after.StartHistoryID != before.StartHistoryID || after.PageToken != before.PageToken || after.NextPageToken != before.NextPageToken || len(after.PendingThreadIDs) != 0 {
		t.Fatalf("cancelled operation advanced history: before=%+v after=%+v err=%v", before, after, err)
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.profileCalls != profileCalls {
		t.Fatalf("cancelled operation reached provider: profile calls before=%d after=%d", profileCalls, google.profileCalls)
	}
}

func TestDisconnectCancelsAndDrainsActiveProviderRead(t *testing.T) {
	client, google, credentials, mailbox, _, _, _ := newAuthenticatedTestClient(t)
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	google.mu.Lock()
	google.blockProfile = true
	google.profileStarted = make(chan struct{})
	started := google.profileStarted
	google.mu.Unlock()
	readResult := make(chan error, 1)
	go func() {
		_, readErr := client.ListThreads(context.Background(), testOwner, testSelection())
		readResult <- readErr
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("provider read did not reach its cancellable profile request")
	}
	disconnectCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Disconnect(disconnectCtx, testOwner); err != nil {
		t.Fatalf("Disconnect(during provider read) = %v, want cancel, drain, and clear", err)
	}
	select {
	case err := <-readResult:
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("in-flight read after Disconnect = %v, want cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Disconnect returned before in-flight provider request drained")
	}
	if _, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("account remains after disconnect: %v", err)
	}
	if len(credentials.raw(credentialBinding(testOwner.OwnerID, account.Fingerprint))) != 0 {
		t.Fatal("credential remains after disconnect cancelled active read")
	}
}

func TestHTMLProjectionRemovesActiveContentAndKeepsInertText(t *testing.T) {
	got := sanitizeHTML(`<p>visible</p><script>steal()</script><style>background:url(https://tracker.invalid)</style><iframe>hidden frame</iframe><object>object payload</object><embed>embed payload</embed><img src="https://tracker.invalid/pixel">end`)
	for _, forbidden := range []string{"steal()", "tracker.invalid", "hidden frame", "object payload", "embed payload", "<script", "<iframe", "<img"} {
		if strings.Contains(strings.ToLower(got), strings.ToLower(forbidden)) {
			t.Errorf("sanitized inert projection contains %q: %q", forbidden, got)
		}
	}
	if !strings.Contains(got, "visible") || !strings.Contains(got, "end") {
		t.Fatalf("sanitized projection lost ordinary text: %q", got)
	}
}
