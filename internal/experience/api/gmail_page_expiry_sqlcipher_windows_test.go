//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This fixture uses a synthetic-only SQLCipher store and a transport that
// fails every attempted provider read. It does not start OAuth or contact
// Gmail. The injected clock lands exactly on each persisted handle deadline.
func TestGmailSelectionExpiryAndReplayDeniedThroughSQLCipherAPI(t *testing.T) {
	ctx := context.Background()
	owner := gmail.OwnerSession{OwnerID: f17SyntheticOwnerID, SessionID: f17SyntheticSessionID}
	expiresAt := time.Date(2099, 11, 6, 12, 0, 0, 0, time.UTC)
	databasePath := filepath.Join(t.TempDir(), "synthetic-expired-selection.sqlcipher")
	key := bytes.Repeat([]byte{0x5c}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, _ := openGmailHistorySQLCipherStore(t, ctx, databasePath, key, false)
	assertGmailHistoryStoreSynthetic(t, ctx, store)
	fingerprint := strings.Repeat("a", 64)
	account := gmail.StoredAccount{
		Email: "synthetic@example.test", Fingerprint: fingerprint, Permission: gmail.PermissionConnected,
		ConnectedAt: time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC),
		History:     gmail.HistoryState{StartHistoryID: "101"},
	}
	if err := store.SaveConnectedAccount(ctx, owner.OwnerID, account); err != nil {
		t.Fatalf("seed synthetic Gmail account: %v", err)
	}
	credential := []byte(`{"access_token":"synthetic-access-token","refresh_token":"synthetic-refresh-token","expires_at":"2100-01-01T00:00:00Z","scope":"https://www.googleapis.com/auth/gmail.readonly"}`)
	if err := store.Save(ctx, syntheticGmailCredentialBinding(owner, fingerprint), credential); err != nil {
		t.Fatalf("seed synthetic read-only credential: %v", err)
	}
	clear(credential)
	selection := gmail.Selection{
		After:    time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		Before:   time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC),
		LabelIDs: []string{"INBOX"}, MaxThreads: 2, AttachmentPolicy: "excluded",
	}
	page := gmail.PageCursor{
		Handle: "page-expire-boundary", OwnerSessionID: owner.SessionID,
		AccountFingerprint: fingerprint, Selection: selection,
		ProviderPageToken: "synthetic-private-page-token", ListedTotal: 1, ExpiresAt: expiresAt,
	}
	if err := store.SavePageCursor(ctx, owner.OwnerID, page); err != nil {
		t.Fatalf("seed synthetic page cursor: %v", err)
	}
	thread := gmail.SelectedThread{
		OwnerSessionID: owner.SessionID, AccountFingerprint: fingerprint,
		ProviderThreadID: "synthetic-thread-1", Selection: selection, ExpiresAt: expiresAt,
	}
	if err := store.SaveThreadSelection(ctx, owner.OwnerID, owner.SessionID, fingerprint, "thread-expire-boundary", thread); err != nil {
		t.Fatalf("seed synthetic selected thread: %v", err)
	}
	transport := &denyExpiredGmailProviderRead{}
	previousTransport := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previousTransport })
	client, err := gmail.NewClient(gmail.Config{
		ClientID: "synthetic-test.apps.googleusercontent.com", Credentials: store, Mailbox: store,
		Browser: syntheticGmailBrowser{}, OwnerSessions: syntheticGmailSelectionCommitLease{syntheticGmailSessionValidator{owner: owner}},
		Now: func() time.Time { return expiresAt },
	})
	if err != nil {
		t.Fatalf("create normal Gmail connector with synthetic dependencies: %v", err)
	}
	handler := newGmailAPITestHandler(t, true, client, &fakeGmailOwnerSessionResolver{owner: owner})
	for replay := 0; replay < 2; replay++ {
		for _, operation := range []struct{ method, path string }{
			{http.MethodGet, "/api/v1/gmail/pages/" + page.Handle},
			{http.MethodPost, "/api/v1/gmail/threads/thread-expire-boundary/capture"},
		} {
			response := serveGmailHistoryRequest(t, handler, operation.method, operation.path, "")
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"error_code":"gmail_selection_expired"`) ||
				strings.Contains(response.Body.String(), page.ProviderPageToken) || strings.Contains(response.Body.String(), thread.ProviderThreadID) {
				t.Fatalf("expired selection replay %d %s = %d %s; want redacted 409", replay+1, operation.path, response.Code, response.Body.String())
			}
		}
	}
	if transport.calls != 0 {
		t.Fatalf("expired selection caused %d provider reads; want zero", transport.calls)
	}
	if saved, err := store.LoadPageCursor(ctx, owner.OwnerID, owner.SessionID, fingerprint, page.Handle); err != nil || saved.ProviderPageToken != page.ProviderPageToken {
		t.Fatalf("expired handle request mutated protected cursor = %+v, %v", saved, err)
	}
	if sources, err := store.ListCapturedSources(ctx, owner.OwnerID, 5); err != nil || len(sources) != 0 {
		t.Fatalf("expired capture persisted sources = %+v, %v; want none", sources, err)
	}
}

type syntheticGmailSelectionCommitLease struct{ syntheticGmailSessionValidator }

func (lease syntheticGmailSelectionCommitLease) WithValidOwnerSession(ctx context.Context, owner gmail.OwnerSession, commit func() error) error {
	if err := lease.ValidateOwnerSession(ctx, owner); err != nil {
		return err
	}
	return commit()
}

type denyExpiredGmailProviderRead struct{ calls int }

func (transport *denyExpiredGmailProviderRead) RoundTrip(*http.Request) (*http.Response, error) {
	transport.calls++
	return nil, errors.New("synthetic expired selection must not reach provider")
}
