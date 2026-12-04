//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

// These startup tests use a memory-only fake for the exact protected store and
// a fake Gmail service. They exercise composition and owner-gated API behavior;
// they do not connect to Google, store real credentials, or qualify SQLCipher.

type syntheticGmailStartupStore struct {
	*compositionStore
	mu             sync.Mutex
	accounts       map[string]gmail.StoredAccount
	pages          map[string]gmail.PageCursor
	selections     map[string]gmail.SelectedThread
	sources        map[string]gmail.SourceRecord
	sourceOwners   map[string]string
	history        map[string]gmail.HistoryState
	sourceSaves    int
	failSourceSave bool
}

func newSyntheticGmailStartupStore(status privatepersonal.Status) *syntheticGmailStartupStore {
	return &syntheticGmailStartupStore{
		compositionStore: &compositionStore{status: status},
		accounts:         make(map[string]gmail.StoredAccount),
		pages:            make(map[string]gmail.PageCursor),
		selections:       make(map[string]gmail.SelectedThread),
		sources:          make(map[string]gmail.SourceRecord),
		sourceOwners:     make(map[string]string),
		history:          make(map[string]gmail.HistoryState),
	}
}

func (s *syntheticGmailStartupStore) Close() error { return s.compositionStore.Close() }

func (s *syntheticGmailStartupStore) Snapshot(context.Context) (privatepersonal.Snapshot, error) {
	return privatepersonal.Snapshot{StoreID: "synthetic-startup-store", Revision: 1, Items: []agentcontext.ContinuityItem{}}, nil
}

func (s *syntheticGmailStartupStore) Create(context.Context, uint64, agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, privatepersonal.ErrUnavailable
}

func (s *syntheticGmailStartupStore) CreateBound(context.Context, string, uint64, agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, privatepersonal.ErrUnavailable
}

func (s *syntheticGmailStartupStore) Revise(context.Context, string, uint64, string, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, privatepersonal.ErrUnavailable
}

func (s *syntheticGmailStartupStore) Forget(context.Context, string, uint64, string, int) (privatepersonal.ForgetResult, error) {
	return privatepersonal.ForgetResult{}, privatepersonal.ErrUnavailable
}

func (s *syntheticGmailStartupStore) ForgetCapturedGmailSource(context.Context, string, uint64, string, string, string) (privatepersonal.GmailSourceForgetResult, error) {
	return privatepersonal.GmailSourceForgetResult{}, privatepersonal.ErrUnavailable
}

func (s *syntheticGmailStartupStore) SaveConnectedAccount(_ context.Context, ownerID string, account gmail.StoredAccount) error {
	if ownerID == "" || account.Fingerprint == "" || account.Email == "" {
		return gmail.ErrProviderResponseInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.accounts[ownerID] = account
	s.history[gmailStoreKey(ownerID, account.Fingerprint)] = account.History
	return nil
}

func (s *syntheticGmailStartupStore) LoadConnectedAccount(_ context.Context, ownerID string) (gmail.StoredAccount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	account, ok := s.accounts[ownerID]
	if !ok {
		return gmail.StoredAccount{}, credentialvault.ErrNotFound
	}
	return account, nil
}

func (s *syntheticGmailStartupStore) SetAccountPermission(_ context.Context, ownerID, fingerprint string, permission gmail.PermissionState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	account, ok := s.accounts[ownerID]
	if !ok || account.Fingerprint != fingerprint {
		return gmail.ErrNotConnected
	}
	account.Permission = permission
	s.accounts[ownerID] = account
	return nil
}

func (s *syntheticGmailStartupStore) ClearConnectionState(_ context.Context, ownerID, fingerprint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if account, ok := s.accounts[ownerID]; ok && account.Fingerprint == fingerprint {
		delete(s.accounts, ownerID)
	}
	delete(s.history, gmailStoreKey(ownerID, fingerprint))
	for key, cursor := range s.pages {
		if strings.HasPrefix(key, ownerID+"|") && cursor.AccountFingerprint == fingerprint {
			delete(s.pages, key)
		}
	}
	return nil
}

func (s *syntheticGmailStartupStore) SavePageCursor(_ context.Context, ownerID string, cursor gmail.PageCursor) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages[ownerID+"|"+cursor.Handle] = cursor
	return nil
}

func (s *syntheticGmailStartupStore) LoadPageCursor(_ context.Context, ownerID, sessionID, fingerprint, handle string) (gmail.PageCursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cursor, ok := s.pages[ownerID+"|"+handle]
	if !ok || cursor.OwnerSessionID != sessionID || cursor.AccountFingerprint != fingerprint {
		return gmail.PageCursor{}, gmail.ErrSelectionHandleInvalid
	}
	return cursor, nil
}

func (s *syntheticGmailStartupStore) SaveThreadSelection(_ context.Context, ownerID, sessionID, fingerprint, handle string, selected gmail.SelectedThread) error {
	if ownerID == "" || handle == "" || selected.OwnerSessionID != sessionID || selected.AccountFingerprint != fingerprint {
		return gmail.ErrSelectionHandleInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.selections[ownerID+"|"+sessionID+"|"+handle] = selected
	return nil
}

func (s *syntheticGmailStartupStore) LoadThreadSelection(_ context.Context, ownerID, sessionID, fingerprint, handle string) (gmail.SelectedThread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	selected, ok := s.selections[ownerID+"|"+sessionID+"|"+handle]
	if !ok || selected.OwnerSessionID != sessionID || selected.AccountFingerprint != fingerprint {
		return gmail.SelectedThread{}, gmail.ErrSelectionHandleInvalid
	}
	return selected, nil
}

func (s *syntheticGmailStartupStore) ClearSelections(_ context.Context, ownerID, fingerprint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, selected := range s.selections {
		if strings.HasPrefix(key, ownerID+"|") && selected.AccountFingerprint == fingerprint {
			delete(s.selections, key)
		}
	}
	return nil
}

func (s *syntheticGmailStartupStore) SaveCapturedSource(_ context.Context, ownerID string, source gmail.SourceRecord) (string, bool, error) {
	if ownerID == "" || gmail.ValidateMessageRefs(source) != nil {
		return "", false, gmail.ErrProviderResponseInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	account, ok := s.accounts[ownerID]
	if !ok || account.Fingerprint != source.AccountFingerprint {
		return "", false, gmail.ErrNotConnected
	}
	if s.failSourceSave {
		return "", false, gmail.ErrProtectedMailboxUnavailable
	}
	for ref, prior := range s.sources {
		if s.sourceOwners[ref] == ownerID && prior.AccountFingerprint == source.AccountFingerprint && prior.ProviderThreadID == source.ProviderThreadID && prior.SHA256 == source.SHA256 {
			return ref, true, nil
		}
	}
	digest := sha256.Sum256([]byte(ownerID + "\x00" + source.AccountFingerprint + "\x00" + source.SHA256))
	ref := "gsrc_" + hex.EncodeToString(digest[:16])
	s.sources[ref] = cloneStartupSource(source)
	s.sourceOwners[ref] = ownerID
	s.sourceSaves++
	return ref, false, nil
}

func (s *syntheticGmailStartupStore) ListCapturedSources(_ context.Context, ownerID string, limit int) ([]gmail.StoredSourceSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := make([]gmail.StoredSourceSummary, 0, len(s.sources))
	for ref, source := range s.sources {
		if s.sourceOwners[ref] == ownerID {
			rows = append(rows, gmail.StoredSourceSummary{
				SourceRef: ref, AccountFingerprint: source.AccountFingerprint, SHA256: source.SHA256,
				RetrievedAt: source.RetrievedAt, ByteLength: int64(len(source.RawResponse)), MessageCount: len(source.DisplayMessages),
			})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].RetrievedAt.After(rows[j].RetrievedAt) })
	if limit < len(rows) {
		rows = rows[:limit]
	}
	return rows, nil
}

func (s *syntheticGmailStartupStore) LoadCapturedSource(_ context.Context, ownerID, fingerprint, sourceRef string) (gmail.SourceRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	account, ok := s.accounts[ownerID]
	source, found := s.sources[sourceRef]
	if !ok || account.Fingerprint != fingerprint || !found || s.sourceOwners[sourceRef] != ownerID || source.AccountFingerprint != fingerprint {
		return gmail.SourceRecord{}, gmail.ErrSourceNotFound
	}
	return cloneStartupSource(source), nil
}

func (s *syntheticGmailStartupStore) LoadHistoryState(_ context.Context, ownerID, fingerprint string) (gmail.HistoryState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.history[gmailStoreKey(ownerID, fingerprint)]
	if !ok {
		return gmail.HistoryState{}, credentialvault.ErrNotFound
	}
	return state, nil
}

func (s *syntheticGmailStartupStore) CommitHistoryPage(_ context.Context, ownerID, fingerprint string, expected, next gmail.HistoryState, sources []gmail.SourceRecord) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := gmailStoreKey(ownerID, fingerprint)
	current, ok := s.history[key]
	if !ok || !reflect.DeepEqual(current, expected) {
		return 0, gmail.ErrHistoryCursorMissing
	}
	duplicates := 0
	for _, source := range sources {
		if gmail.ValidateMessageRefs(source) != nil {
			return 0, gmail.ErrProviderResponseInvalid
		}
		refDigest := sha256.Sum256([]byte(ownerID + "\x00" + source.AccountFingerprint + "\x00" + source.SHA256))
		ref := "gsrc_" + hex.EncodeToString(refDigest[:16])
		if _, exists := s.sources[ref]; exists {
			duplicates++
			continue
		}
		s.sources[ref] = cloneStartupSource(source)
		s.sourceOwners[ref] = ownerID
	}
	s.history[key] = next
	return duplicates, nil
}

func gmailStoreKey(ownerID, fingerprint string) string { return ownerID + "|" + fingerprint }

func cloneStartupSource(source gmail.SourceRecord) gmail.SourceRecord {
	source.RawResponse = append([]byte(nil), source.RawResponse...)
	source.ProviderMessageIDs = append([]string(nil), source.ProviderMessageIDs...)
	source.DisplayMessages = append([]gmail.MessageView(nil), source.DisplayMessages...)
	return source
}

type syntheticGmailStartupService struct {
	store         gmail.ProtectedMailboxStore
	providerCalls int
	now           time.Time
}

// syntheticQualifiedOwnerActionAuthorizer exists only to exercise the
// protected API composition contract in this test. It is never used by normal
// startup and it does not assert physical owner presence or qualify a host.
type syntheticQualifiedOwnerActionAuthorizer struct{}

func (syntheticQualifiedOwnerActionAuthorizer) SecurityBoundaryStatus() api.SecurityBoundaryStatus {
	return api.SecurityBoundaryStatus{
		RuntimeMode:                     "windows-packaged-broker",
		SameUserProcessIsolation:        "qualified",
		OwnerVerification:               "qualified",
		SensitiveAuthorizationAvailable: true,
		ProviderWritesEnabled:           false,
		Disclosure:                      "Synthetic API composition test only; no host or owner qualification is claimed.",
	}
}

func (syntheticQualifiedOwnerActionAuthorizer) AuthorizeSensitiveAction(context.Context, *http.Request) error {
	return nil
}

func newSyntheticGmailStartupService(store gmail.ProtectedMailboxStore) *syntheticGmailStartupService {
	return &syntheticGmailStartupService{store: store, now: time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)}
}

func (s *syntheticGmailStartupService) StartConnect(_ context.Context, owner gmail.OwnerSession) (gmail.OAuthFlow, error) {
	if owner.OwnerID == "" || owner.SessionID == "" {
		return gmail.OAuthFlow{}, gmail.ErrOwnerSessionInvalid
	}
	s.providerCalls++
	return gmail.OAuthFlow{ID: "flow-synthetic-startup", Scope: gmail.ScopeReadOnly, ExpiresAt: s.now.Add(5 * time.Minute)}, nil
}

func (s *syntheticGmailStartupService) WaitConnect(ctx context.Context, owner gmail.OwnerSession, flowID string) (gmail.AccountView, error) {
	if flowID != "flow-synthetic-startup" || owner.OwnerID == "" || owner.SessionID == "" {
		return gmail.AccountView{}, gmail.ErrConnectFlowNotFound
	}
	s.providerCalls++
	account := gmail.StoredAccount{
		Email: "owner@example.test", Fingerprint: strings.Repeat("a", 64),
		Permission: gmail.PermissionConnected, ConnectedAt: s.now,
		History: gmail.HistoryState{StartHistoryID: "synthetic-history-1"},
	}
	if err := s.store.SaveConnectedAccount(ctx, owner.OwnerID, account); err != nil {
		return gmail.AccountView{}, err
	}
	return startupAccountView(account), nil
}

func (s *syntheticGmailStartupService) CancelConnect(context.Context, gmail.OwnerSession, string) error {
	return nil
}

func (s *syntheticGmailStartupService) Account(ctx context.Context, owner gmail.OwnerSession) (gmail.AccountView, error) {
	account, err := s.store.LoadConnectedAccount(ctx, owner.OwnerID)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return gmail.AccountView{}, gmail.ErrNotConnected
	}
	if err != nil {
		return gmail.AccountView{}, err
	}
	return startupAccountView(account), nil
}

func startupAccountView(account gmail.StoredAccount) gmail.AccountView {
	return gmail.AccountView{
		Email: account.Email, Scope: gmail.ScopeReadOnly, Permission: account.Permission,
		ConnectedAt: account.ConnectedAt, Fingerprint: account.Fingerprint,
	}
}

func (s *syntheticGmailStartupService) Disconnect(ctx context.Context, owner gmail.OwnerSession) error {
	account, err := s.store.LoadConnectedAccount(ctx, owner.OwnerID)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.store.ClearConnectionState(ctx, owner.OwnerID, account.Fingerprint); err != nil {
		return err
	}
	return s.store.ClearSelections(ctx, owner.OwnerID, account.Fingerprint)
}

func (s *syntheticGmailStartupService) ListThreads(ctx context.Context, owner gmail.OwnerSession, selection gmail.Selection) (gmail.ThreadPage, error) {
	account, err := s.store.LoadConnectedAccount(ctx, owner.OwnerID)
	if err != nil {
		return gmail.ThreadPage{}, gmail.ErrNotConnected
	}
	if selection.MaxThreads < 1 || selection.MaxThreads > gmail.MaxPageSize || selection.AttachmentPolicy != "excluded" {
		return gmail.ThreadPage{}, gmail.ErrSelectionInvalid
	}
	s.providerCalls++
	handle := "thread-synthetic-1"
	selected := gmail.SelectedThread{
		OwnerSessionID: owner.SessionID, AccountFingerprint: account.Fingerprint,
		ProviderThreadID: "synthetic-provider-thread-1", Selection: selection, ExpiresAt: s.now.Add(15 * time.Minute),
	}
	if err := s.store.SaveThreadSelection(ctx, owner.OwnerID, owner.SessionID, account.Fingerprint, handle, selected); err != nil {
		return gmail.ThreadPage{}, err
	}
	option := gmail.ThreadOption{Handle: handle, Subject: "[SYNTHETIC] Source review", From: "Synthetic Sender <sender@example.test>", Date: s.now}
	return gmail.ThreadPage{Threads: []gmail.ThreadOption{option}, Selection: selection, ListedTotal: 1, SelectionLimit: selection.MaxThreads, AttachmentPolicy: "excluded"}, nil
}

func (s *syntheticGmailStartupService) NextThreadPage(context.Context, gmail.OwnerSession, string) (gmail.ThreadPage, error) {
	return gmail.ThreadPage{}, gmail.ErrSelectionHandleInvalid
}

func (s *syntheticGmailStartupService) CaptureThread(ctx context.Context, owner gmail.OwnerSession, handle string) (gmail.CapturedThread, error) {
	account, err := s.store.LoadConnectedAccount(ctx, owner.OwnerID)
	if err != nil {
		return gmail.CapturedThread{}, gmail.ErrNotConnected
	}
	selected, err := s.store.LoadThreadSelection(ctx, owner.OwnerID, owner.SessionID, account.Fingerprint, handle)
	if err != nil || selected.ProviderThreadID != "synthetic-provider-thread-1" {
		return gmail.CapturedThread{}, gmail.ErrSelectionHandleInvalid
	}
	s.providerCalls++
	raw := []byte(`{"provider":"synthetic","message_id":"message-synthetic-1","body":"Synthetic source text only."}`)
	digest := sha256.Sum256(raw)
	message := gmail.MessageView{
		From: "Synthetic Sender <sender@example.test>", Subject: "[SYNTHETIC] Source review",
		Date: s.now, BodyText: "Synthetic source text only.",
	}
	source := gmail.SourceRecord{
		ProviderID: gmail.ProviderID, AccountFingerprint: account.Fingerprint,
		ProviderThreadID: selected.ProviderThreadID, ProviderMessageIDs: []string{"message-synthetic-1"},
		RetrievedAt: s.now, SHA256: hex.EncodeToString(digest[:]), RawResponse: raw,
		DisplayMessages: []gmail.MessageView{message},
	}
	if err := gmail.BindMessageRefs(&source); err != nil {
		return gmail.CapturedThread{}, err
	}
	ref, duplicate, err := s.store.SaveCapturedSource(ctx, owner.OwnerID, source)
	if err != nil {
		return gmail.CapturedThread{}, err
	}
	return gmail.CapturedThread{
		SourceRef: ref, SHA256: source.SHA256, RetrievedAt: source.RetrievedAt,
		Messages: source.DisplayMessages, Duplicate: duplicate,
	}, nil
}

func (s *syntheticGmailStartupService) SyncHistory(context.Context, gmail.OwnerSession, gmail.Selection) (gmail.HistoryReceipt, error) {
	return gmail.HistoryReceipt{SyncedAt: s.now}, nil
}

func (s *syntheticGmailStartupService) ListSources(ctx context.Context, owner gmail.OwnerSession, limit int) ([]gmail.StoredSourceSummary, error) {
	return s.store.ListCapturedSources(ctx, owner.OwnerID, limit)
}

func (s *syntheticGmailStartupService) ReadSource(ctx context.Context, owner gmail.OwnerSession, fingerprint, sourceRef string) (gmail.CapturedThread, error) {
	record, err := s.store.LoadCapturedSource(ctx, owner.OwnerID, fingerprint, sourceRef)
	if err != nil || gmail.ValidateMessageRefs(record) != nil {
		return gmail.CapturedThread{}, gmail.ErrSourceNotFound
	}
	return gmail.CapturedThread{
		SourceRef: sourceRef, SHA256: record.SHA256, RetrievedAt: record.RetrievedAt,
		Messages: record.DisplayMessages,
	}, nil
}

func TestProductServiceSyntheticGmailUsesProtectedStoreContractOnlyAfterQualifiedTestGate(t *testing.T) {
	store := newSyntheticGmailStartupStore(privatepersonal.Status{
		State: "synthetic-test-contract-only", Locked: false, RealDataImportAllowed: true,
	})
	var gmailService *syntheticGmailStartupService
	factoryCalls := 0
	var received gmail.Config
	factory := func(config gmail.Config) (api.GmailService, error) {
		factoryCalls++
		received = config
		mailbox, ok := config.Mailbox.(gmail.ProtectedMailboxStore)
		if !ok {
			return nil, errors.New("Gmail factory did not receive a protected mailbox store")
		}
		gmailService = newSyntheticGmailStartupService(mailbox)
		return gmailService, nil
	}
	runtime := newSyntheticGmailRuntime(t, factory, syntheticQualifiedOwnerActionAuthorizer{})
	dataRoot := t.TempDir()
	serviceOpener := productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, root string) (privatepersonal.Store, error) {
		if root != dataRoot {
			t.Fatalf("startup data root = %q, want %q", root, dataRoot)
		}
		return store, nil
	})
	clientIDReads := 0
	productServiceInstance := productService{
		packageFamily: "synthetic.bhg.testfamily",
		googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
			clientIDReads++
			return "synthetic-desktop.apps.googleusercontent.com", nil
		}),
		protectedWorkflowOpener: serviceOpener,
		watchOutboxRepository:   compositionWatchOutboxRepository{},
	}
	if err := productServiceInstance.configureProtectedWorkflows(context.Background(), runtime, dataRoot); err != nil {
		t.Fatalf("configure product-service protected workflows: %v", err)
	}
	if factoryCalls != 1 || clientIDReads != 1 || runtime.protectedWorkflows == nil || gmailService == nil {
		t.Fatalf("qualified synthetic contract composition calls factory=%d clientID=%d composition=%v service=%v, want one each and configured service", factoryCalls, clientIDReads, runtime.protectedWorkflows != nil, gmailService != nil)
	}
	if received.Mailbox != store || received.Credentials != store || received.OwnerSessions != runtime.protectedWorkflows.sessions || received.Browser == nil || received.ClientID != "synthetic-desktop.apps.googleusercontent.com" {
		t.Fatal("startup did not pass the exact protected-store interfaces, trusted session resolver, and public client ID into the synthetic factory")
	}
	if store.closeCalls != 0 {
		t.Fatalf("qualified test store closed before runtime shutdown %d times, want 0", store.closeCalls)
	}

	sessionID := syntheticOwnerSessionCookie(t, runtime)
	accountResponse := syntheticGmailRequest(t, runtime.api, http.MethodGet, "/api/v1/gmail/account", nil, sessionID)
	if accountResponse.Code != http.StatusOK || accountResponse.Body.String() != "{\"connected\":false}\n" {
		t.Fatalf("initial Gmail account read = %d %s, want disconnected owner-visible state", accountResponse.Code, accountResponse.Body.String())
	}
	connectResponse := syntheticGmailRequest(t, runtime.api, http.MethodPost, "/api/v1/gmail/connect", nil, sessionID)
	if connectResponse.Code != http.StatusAccepted || !strings.Contains(connectResponse.Body.String(), "flow-synthetic-startup") {
		t.Fatalf("synthetic OAuth start = %d %s, want one opaque synthetic flow", connectResponse.Code, connectResponse.Body.String())
	}
	connectedResponse := syntheticGmailRequest(t, runtime.api, http.MethodGet, "/api/v1/gmail/connect/flow-synthetic-startup", nil, sessionID)
	if connectedResponse.Code != http.StatusOK || !strings.Contains(connectedResponse.Body.String(), "owner@example.test") || strings.Contains(connectedResponse.Body.String(), strings.Repeat("a", 64)) || strings.Contains(connectedResponse.Body.String(), "refresh") {
		t.Fatalf("synthetic OAuth completion response = %d %s, want redacted account metadata", connectedResponse.Code, connectedResponse.Body.String())
	}
	selection := []byte(`{"after":"2026-11-01T00:00:00Z","before":"2026-11-06T12:00:00Z","max_threads":1,"attachment_policy":"excluded"}`)
	listResponse := syntheticGmailRequest(t, runtime.api, http.MethodPost, "/api/v1/gmail/threads", selection, sessionID)
	if listResponse.Code != http.StatusOK || !strings.Contains(listResponse.Body.String(), "thread-synthetic-1") {
		t.Fatalf("bounded synthetic thread list = %d %s, want the exact one-row selection", listResponse.Code, listResponse.Body.String())
	}
	store.mu.Lock()
	store.failSourceSave = true
	store.mu.Unlock()
	failedCapture := syntheticGmailRequest(t, runtime.api, http.MethodPost, "/api/v1/gmail/threads/thread-synthetic-1/capture", nil, sessionID)
	if failedCapture.Code != http.StatusServiceUnavailable {
		t.Fatalf("synthetic source capture during store failure = %d %s, want 503", failedCapture.Code, failedCapture.Body.String())
	}
	failedList := syntheticGmailRequest(t, runtime.api, http.MethodGet, "/api/v1/gmail/sources?limit=5", nil, sessionID)
	if failedList.Code != http.StatusOK || strings.Contains(failedList.Body.String(), "gsrc_") {
		t.Fatalf("source list after failed persistence = %d %s, want no uncommitted source", failedList.Code, failedList.Body.String())
	}
	store.mu.Lock()
	store.failSourceSave = false
	store.mu.Unlock()
	captureResponse := syntheticGmailRequest(t, runtime.api, http.MethodPost, "/api/v1/gmail/threads/thread-synthetic-1/capture", nil, sessionID)
	if captureResponse.Code != http.StatusCreated || !strings.Contains(captureResponse.Body.String(), "Synthetic source text only.") {
		t.Fatalf("synthetic source capture = %d %s, want inert synthetic source preview", captureResponse.Code, captureResponse.Body.String())
	}
	var captured gmail.CapturedThread
	if err := json.Unmarshal(captureResponse.Body.Bytes(), &captured); err != nil {
		t.Fatalf("decode synthetic captured source: %v", err)
	}
	if captured.SourceRef == "" || captured.SHA256 == "" || len(captured.Messages) != 1 || captured.Messages[0].MessageRef == "" {
		t.Fatalf("synthetic source receipt is missing reference/digest binding: %+v", captured)
	}
	replayedCapture := syntheticGmailRequest(t, runtime.api, http.MethodPost, "/api/v1/gmail/threads/thread-synthetic-1/capture", nil, sessionID)
	var replayed gmail.CapturedThread
	if replayedCapture.Code != http.StatusCreated || json.Unmarshal(replayedCapture.Body.Bytes(), &replayed) != nil || !replayed.Duplicate || replayed.SourceRef != captured.SourceRef || replayed.SHA256 != captured.SHA256 {
		t.Fatalf("exact synthetic capture replay = %d %s, want same reference/digest marked duplicate", replayedCapture.Code, replayedCapture.Body.String())
	}
	listSources := syntheticGmailRequest(t, runtime.api, http.MethodGet, "/api/v1/gmail/sources?limit=5", nil, sessionID)
	if listSources.Code != http.StatusOK || !strings.Contains(listSources.Body.String(), captured.SourceRef) || strings.Contains(listSources.Body.String(), "Synthetic source text only.") {
		t.Fatalf("source inventory = %d %s, want reference and digest only", listSources.Code, listSources.Body.String())
	}
	readSource := syntheticGmailRequest(t, runtime.api, http.MethodGet, "/api/v1/gmail/sources/"+captured.SourceRef, nil, sessionID)
	if readSource.Code != http.StatusOK || !strings.Contains(readSource.Body.String(), "Synthetic source text only.") || !strings.Contains(readSource.Body.String(), captured.SHA256) {
		t.Fatalf("source readback = %d %s, want the exact synthetic source and digest", readSource.Code, readSource.Body.String())
	}
	stored, err := store.LoadCapturedSource(context.Background(), runtime.protectedWorkflows.ownerID, strings.Repeat("a", 64), captured.SourceRef)
	if err != nil || string(stored.RawResponse) != `{"provider":"synthetic","message_id":"message-synthetic-1","body":"Synthetic source text only."}` {
		t.Fatalf("protected-store source bytes = %q err=%v, want exact synthetic provider fixture", stored.RawResponse, err)
	}
	if store.sourceSaves != 1 || gmailService.providerCalls != 6 {
		t.Fatalf("synthetic persistence/provider calls = %d/%d, want one committed store save and six fake read operations including retry/replay", store.sourceSaves, gmailService.providerCalls)
	}
	forged := syntheticGmailRequest(t, runtime.api, http.MethodGet, "/api/v1/gmail/account?owner_id=attacker&session_id=attacker", nil, "")
	if forged.Code != http.StatusUnauthorized || gmailService.providerCalls != 6 {
		t.Fatalf("renderer-supplied identity reached Gmail service: status=%d calls=%d", forged.Code, gmailService.providerCalls)
	}
	ownerID, err := runtime.ownerAuth.OwnerID()
	if err != nil {
		t.Fatalf("get service owner before synthetic session revocation: %v", err)
	}
	if err := runtime.ownerAuth.RevokeOwnerSession(context.Background(), ownerID, sessionID); err != nil {
		t.Fatalf("revoke synthetic owner session: %v", err)
	}
	revoked := syntheticGmailRequest(t, runtime.api, http.MethodGet, "/api/v1/gmail/account", nil, sessionID)
	if revoked.Code != http.StatusUnauthorized || gmailService.providerCalls != 6 {
		t.Fatalf("revoked owner session reached Gmail service: status=%d calls=%d", revoked.Code, gmailService.providerCalls)
	}
	if err := runtime.Close(); err != nil {
		t.Fatalf("close synthetic Gmail runtime: %v", err)
	}
	if store.closeCalls != 1 {
		t.Fatalf("runtime-owned protected store close count = %d, want 1", store.closeCalls)
	}
}

func TestProductServiceSyntheticOnlyStartupNeverInvokesGmailFactory(t *testing.T) {
	store := newSyntheticGmailStartupStore(privatepersonal.Status{
		State: "synthetic-only-unqualified", EngineVersion: privatepersonal.RequiredSQLCipherVersion + " community",
	})
	factoryCalls := 0
	runtime := newSyntheticGmailRuntime(t, func(gmail.Config) (api.GmailService, error) {
		factoryCalls++
		return nil, errors.New("synthetic Gmail factory must not be invoked for an unqualified store")
	}, nil)
	clientIDReads := 0
	service := productService{
		packageFamily: "synthetic.bhg.testfamily",
		googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
			clientIDReads++
			return "synthetic-desktop.apps.googleusercontent.com", nil
		}),
		protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
			return store, nil
		}),
	}
	if err := service.configureProtectedWorkflows(context.Background(), runtime, t.TempDir()); err != nil {
		t.Fatalf("configure fixed synthetic Passport path: %v", err)
	}
	if runtime.syntheticPassportStore != store || runtime.protectedWorkflows != nil || factoryCalls != 0 || clientIDReads != 0 {
		t.Fatalf("unqualified startup state: passport=%v protected=%v factory=%d clientID=%d; want only fixed Passport, no Gmail configuration", runtime.syntheticPassportStore == store, runtime.protectedWorkflows != nil, factoryCalls, clientIDReads)
	}
	assertServiceProtectedGatesStayClosed(t, runtime.api)
	if err := runtime.Close(); err != nil {
		t.Fatalf("close synthetic-only runtime: %v", err)
	}
	if store.closeCalls != 1 {
		t.Fatalf("synthetic-only store close count = %d, want 1", store.closeCalls)
	}
}

func TestDefaultProductServiceSyntheticOnlyStartupDeniesGmailAfterSyntheticOwnerSession(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	store := &compositionStore{status: privatepersonal.Status{
		State: "synthetic-only-unqualified", EngineVersion: privatepersonal.RequiredSQLCipherVersion + " community",
	}}
	service := productService{
		packageFamily: "synthetic.bhg.testfamily",
		googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
			t.Fatal("synthetic-only startup must not read OAuth configuration")
			return "", nil
		}),
		protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
			return store, nil
		}),
	}
	if err := service.configureProtectedWorkflows(context.Background(), runtime, t.TempDir()); err != nil {
		t.Fatalf("configure fixed synthetic Passport path: %v", err)
	}
	if runtime.syntheticPassportStore != store || runtime.protectedWorkflows != nil {
		t.Fatal("default synthetic-only startup did not keep Gmail outside the fixed Passport-only composition")
	}
	sessionID := syntheticOwnerSessionCookie(t, runtime)
	response := syntheticGmailRequest(t, runtime.api, http.MethodGet, "/api/v1/gmail/account", nil, sessionID)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "sensitive owner actions are unavailable") {
		t.Fatalf("default synthetic-only Gmail account request = %d %s, want denial even with a synthetic owner session", response.Code, response.Body.String())
	}
	assertServiceProtectedGatesStayClosed(t, runtime.api)
	if err := runtime.Close(); err != nil {
		t.Fatalf("close default synthetic-only runtime: %v", err)
	}
	if store.closeCalls != 1 {
		t.Fatalf("default synthetic-only store close count = %d, want 1", store.closeCalls)
	}
}

func newSyntheticGmailRuntime(t *testing.T, factory gmailServiceFactory, authorizer api.SensitiveOwnerActionAuthorizer) *workbenchRuntime {
	t.Helper()
	root := t.TempDir()
	storageRoot := filepath.Join(root, "service")
	markerRoot := filepath.Join(root, "runtime")
	for _, path := range []string{storageRoot, markerRoot} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("create synthetic startup directory: %v", err)
		}
	}
	runtime, err := newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
		storageRoot, markerRoot, "127.0.0.1:8787", factory, authorizer, "http://localhost:8787",
	)
	if err != nil {
		t.Fatalf("create runtime with synthetic Gmail factory: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close synthetic startup runtime: %v", err)
		}
	})
	return runtime
}

func syntheticOwnerSessionCookie(t *testing.T, runtime *workbenchRuntime) string {
	t.Helper()
	ctx := context.Background()
	authenticator, err := newSyntheticWebAuthnAuthenticator()
	if err != nil {
		t.Fatalf("create synthetic software authenticator: %v", err)
	}
	registration, err := runtime.ownerAuth.BeginRegistration(ctx)
	if err != nil {
		t.Fatalf("begin synthetic owner registration: %v", err)
	}
	userID, err := base64.RawURLEncoding.DecodeString(fmt.Sprint(registration.Options.Response.User.ID))
	if err != nil {
		t.Fatalf("decode synthetic service user id: %v", err)
	}
	registrationResponse, err := authenticator.registrationResponse(
		registration.Options.Response.RelyingParty.ID, "http://localhost:8787", registration.Options.Response.Challenge.String(),
	)
	if err != nil {
		t.Fatalf("make synthetic WebAuthn registration response: %v", err)
	}
	if _, err := runtime.ownerAuth.FinishRegistration(ctx, registration.CeremonyID, registrationResponse); err != nil {
		t.Fatalf("finish synthetic owner registration: %v", err)
	}
	sessionOptions, err := runtime.ownerAuth.BeginOwnerSession(ctx)
	if err != nil {
		t.Fatalf("begin synthetic owner session: %v", err)
	}
	assertion, err := authenticator.assertionResponse(
		"localhost", "http://localhost:8787", sessionOptions.Options.Response.Challenge.String(), userID,
	)
	if err != nil {
		t.Fatalf("make synthetic owner assertion: %v", err)
	}
	session, err := runtime.ownerAuth.CompleteOwnerSession(ctx, sessionOptions.CeremonyID, assertion)
	if err != nil {
		t.Fatalf("complete synthetic owner session: %v", err)
	}
	return session.SessionID()
}

func syntheticGmailRequest(t *testing.T, handler http.Handler, method, path string, body []byte, sessionID string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, bytes.NewReader(body))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:8787")
	if len(body) > 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	if sessionID != "" {
		request.AddCookie(&http.Cookie{Name: serviceOwnerSessionCookieName, Value: sessionID})
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

var _ privatepersonal.Store = (*syntheticGmailStartupStore)(nil)
var _ gmail.ProtectedMailboxStore = (*syntheticGmailStartupStore)(nil)
var _ api.GmailService = (*syntheticGmailStartupService)(nil)
