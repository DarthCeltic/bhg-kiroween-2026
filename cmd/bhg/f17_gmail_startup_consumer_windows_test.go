//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const (
	f17StartupSyntheticSessionCookie = "bhg-test-synthetic-owner-session"
	f17StartupSyntheticThreadHandle  = "synthetic-selected-thread-handle"
	f17StartupSyntheticSourceRef     = "gm-src-0123456789abcdef0123456789abcdef0123456789abcdef"
	f17StartupSyntheticMessageRef    = "gm-msg-abcdef0123456789abcdef0123456789abcdef0123456789"
	f17StartupSyntheticBody          = "[SYNTHETIC] A selected message passage for the Gmail startup consumer test."
)

var f17StartupSyntheticRetrievedAt = time.Date(2026, 11, 6, 16, 30, 0, 0, time.UTC)

// TestProductServiceGmailStartupConsumerIsReplaySafeAndRetainsLocalReadback
// composes the service startup path with a synthetic qualified-store contract,
// then replaces the Gmail HTTP dependency with a deterministic fake before
// making requests. The replacement API authorizer and owner-session resolver
// are explicit test fixtures; they do not qualify packaged owner auth or the
// protected store. No Google OAuth, provider network, mailbox credentials, or
// real personal data are used.
func TestProductServiceGmailStartupConsumerIsReplaySafeAndRetainsLocalReadback(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	if runtime.ledger == nil || runtime.ledgerErr != nil || runtime.qualification == nil || runtime.qualification.Ledger != runtime.ledger {
		t.Fatalf("synthetic F17 startup fixture requires an opened execution ledger: available=%t, open error=%v", runtime.ledger != nil, runtime.ledgerErr)
	}
	replaceRuntimeAPIWithSyntheticAuthorization(t, runtime)
	store := qualifiedCompositionStore()
	dataRoot := t.TempDir()
	openCalls := 0
	service := productService{
		googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
			return "synthetic-desktop.apps.googleusercontent.com", nil
		}),
		protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, root string) (privatepersonal.Store, error) {
			openCalls++
			if root != dataRoot {
				t.Fatalf("service data root = %q, want %q", root, dataRoot)
			}
			return store, nil
		}),
		watchOutboxRepository: compositionWatchOutboxRepository{},
	}
	if err := service.configureProtectedWorkflows(context.Background(), runtime, dataRoot); err != nil {
		t.Fatalf("productService.configureProtectedWorkflows(): %v", err)
	}
	composition := runtime.protectedWorkflows
	if openCalls != 1 || composition == nil || composition.gmailClient == nil || composition.sessions == nil ||
		composition.sessions.ownerAuth != runtime.ownerAuth || composition.store != store || composition.ownerID == "" {
		t.Fatalf("service Gmail composition = %+v; opens=%d; want client + owner-auth-bound resolver + exact synthetic store", composition, openCalls)
	}
	if store.status.RealDataImportAllowed != true || store.status.State != "synthetic-test-contract-only" {
		t.Fatalf("test store status = %+v; want the explicit synthetic qualification contract", store.status)
	}

	owner := gmail.OwnerSession{OwnerID: composition.ownerID, SessionID: "synthetic-session-only"}
	fakeClient := newF17StartupFakeGmailService(owner)
	fakeResolver := &f17StartupSyntheticOwnerResolver{owner: owner, cookie: f17StartupSyntheticSessionCookie}
	if err := api.ConfigureGmailAPI(runtime.api, fakeClient, fakeResolver); err != nil {
		t.Fatalf("ConfigureGmailAPI(test-only deterministic adapter): %v", err)
	}

	selection := gmail.Selection{
		LabelIDs: []string{"INBOX"}, After: f17StartupSyntheticRetrievedAt.Add(-24 * time.Hour),
		Before: f17StartupSyntheticRetrievedAt, MaxThreads: 2, AttachmentPolicy: "excluded",
	}
	selectionBody, err := json.Marshal(selection)
	if err != nil {
		t.Fatalf("marshal fixed synthetic selection: %v", err)
	}
	pageResponse := f17StartupGmailRequest(runtime.api, http.MethodPost, "/api/v1/gmail/threads", string(selectionBody))
	if pageResponse.Code != http.StatusOK || !strings.Contains(pageResponse.Body.String(), f17StartupSyntheticThreadHandle) {
		t.Fatalf("owner-scoped thread selection = %d %s; want one bounded synthetic handle", pageResponse.Code, pageResponse.Body.String())
	}
	if fakeClient.lastOwnerValue() != owner || fakeResolver.calls != 1 {
		t.Fatalf("selection owner = %+v resolver calls=%d; want exact service-owner ID plus synthetic test session", fakeClient.lastOwnerValue(), fakeResolver.calls)
	}

	capturePath := "/api/v1/gmail/threads/" + f17StartupSyntheticThreadHandle + "/capture"
	captureResponse := f17StartupGmailRequest(runtime.api, http.MethodPost, capturePath, "")
	var captured gmail.CapturedThread
	if captureResponse.Code != http.StatusCreated || json.Unmarshal(captureResponse.Body.Bytes(), &captured) != nil {
		t.Fatalf("capture exact synthetic selection = %d %s; want source receipt", captureResponse.Code, captureResponse.Body.String())
	}
	wantDigest := sha256.Sum256([]byte("From: synthetic@example.test\r\nSubject: [SYNTHETIC] Selected message\r\n\r\n" + f17StartupSyntheticBody))
	if captured.SourceRef != f17StartupSyntheticSourceRef || captured.SHA256 != hex.EncodeToString(wantDigest[:]) ||
		captured.Duplicate || len(captured.Messages) != 1 || captured.Messages[0].MessageRef != f17StartupSyntheticMessageRef ||
		captured.Messages[0].BodyText != f17StartupSyntheticBody || !captured.RetrievedAt.Equal(f17StartupSyntheticRetrievedAt) {
		t.Fatalf("captured normalized source = %+v; want one exact digest-bound synthetic message and provenance reference", captured)
	}
	if strings.Contains(captureResponse.Body.String(), "provider-thread") || strings.Contains(captureResponse.Body.String(), "provider-message") {
		t.Fatalf("captured source receipt exposed synthetic provider identifiers: %s", captureResponse.Body.String())
	}
	if fakeClient.sourceCount() != 1 || fakeClient.providerCallCount() != 2 {
		t.Fatalf("fake provider/source counts after list+capture = %d/%d; want two reads and one retained source", fakeClient.providerCallCount(), fakeClient.sourceCount())
	}

	for replay := 0; replay < 2; replay++ {
		syncResponse := f17StartupGmailRequest(runtime.api, http.MethodPost, "/api/v1/gmail/sync", string(selectionBody))
		if syncResponse.Code != http.StatusOK {
			t.Fatalf("sync synthetic history replay %d = %d %s; want safe deduplicated receipt", replay+1, syncResponse.Code, syncResponse.Body.String())
		}
		var receipt gmail.HistoryReceipt
		if json.Unmarshal(syncResponse.Body.Bytes(), &receipt) != nil || receipt.Captured != 0 || receipt.Duplicates != 1 || receipt.More {
			t.Fatalf("history replay receipt %d = %+v body %s; want one duplicate and no new source", replay+1, receipt, syncResponse.Body.String())
		}
		if strings.Contains(syncResponse.Body.String(), "synthetic-event-id") || strings.Contains(syncResponse.Body.String(), "provider-cursor") {
			t.Fatalf("history receipt exposed synthetic provider event/cursor identifiers: %s", syncResponse.Body.String())
		}
	}
	if fakeClient.sourceCount() != 1 {
		t.Fatalf("source count after repeated cursor/event replay = %d; want exactly one", fakeClient.sourceCount())
	}
	if fakeClient.syncCallCount() != 2 || fakeClient.providerCallCount() != 4 {
		t.Fatalf("synthetic history replay counts = sync %d/provider %d; want two exact replay reads and no duplicate capture", fakeClient.syncCallCount(), fakeClient.providerCallCount())
	}

	fakeClient.loseConsent()
	providerCallsBeforeDeniedCapture := fakeClient.providerCallCount()
	deniedCapture := f17StartupGmailRequest(runtime.api, http.MethodPost, capturePath, "")
	if deniedCapture.Code != http.StatusConflict || !strings.Contains(deniedCapture.Body.String(), "google_read_consent_required") {
		t.Fatalf("capture after synthetic consent loss = %d %s; want explicit consent-required denial", deniedCapture.Code, deniedCapture.Body.String())
	}
	deniedSync := f17StartupGmailRequest(runtime.api, http.MethodPost, "/api/v1/gmail/sync", string(selectionBody))
	if deniedSync.Code != http.StatusConflict || !strings.Contains(deniedSync.Body.String(), "google_read_consent_required") {
		t.Fatalf("sync after synthetic consent loss = %d %s; want explicit consent-required denial", deniedSync.Code, deniedSync.Body.String())
	}
	if fakeClient.providerCallCount() != providerCallsBeforeDeniedCapture || fakeClient.sourceCount() != 1 {
		t.Fatalf("provider/source counts after revoked-consent requests = %d/%d; want no new provider read and preserved local source", fakeClient.providerCallCount(), fakeClient.sourceCount())
	}

	readback := f17StartupGmailRequest(runtime.api, http.MethodGet, "/api/v1/gmail/sources/"+captured.SourceRef, "")
	if readback.Code != http.StatusOK || !strings.Contains(readback.Body.String(), captured.SHA256) ||
		!strings.Contains(readback.Body.String(), f17StartupSyntheticMessageRef) || !strings.Contains(readback.Body.String(), f17StartupSyntheticBody) {
		t.Fatalf("local source readback after consent loss = %d %s; want exact saved synthetic source and digest", readback.Code, readback.Body.String())
	}
	if fakeClient.providerCallCount() != providerCallsBeforeDeniedCapture || fakeClient.sourceCount() != 1 {
		t.Fatalf("local readback after consent loss changed provider/source counts to %d/%d", fakeClient.providerCallCount(), fakeClient.sourceCount())
	}
}

func TestProductServiceGmailStartupLeavesRoutesClosedWhenExecutionLedgerOpenFails(t *testing.T) {
	root := t.TempDir()
	storageRoot := filepath.Join(root, "service")
	markerRoot := filepath.Join(root, "runtime")
	for _, path := range []string{storageRoot, markerRoot} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("create synthetic runtime directory: %v", err)
		}
	}
	openErr := errors.New("synthetic execution ledger open failure")
	runtime, err := newWorkbenchRuntimeWithStorageRootsAndExecutionLedgerOpener(
		storageRoot, markerRoot, "127.0.0.1:8787",
		func(gotStorageRoot, gotMarkerRoot string) (*execution.Ledger, error) {
			if gotStorageRoot != storageRoot || gotMarkerRoot != markerRoot {
				t.Errorf("ledger opener roots = %q / %q; want %q / %q", gotStorageRoot, gotMarkerRoot, storageRoot, markerRoot)
			}
			return nil, openErr
		},
		"http://localhost:8787",
	)
	if err != nil {
		t.Fatalf("create synthetic runtime with unavailable ledger: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close synthetic runtime: %v", err)
		}
	})
	if runtime.ledger != nil || !errors.Is(runtime.ledgerErr, openErr) {
		t.Fatalf("runtime ledger = %v, open error = %v; want retained failure and no fallback ledger", runtime.ledger, runtime.ledgerErr)
	}
	factoryCalls := 0
	runtime.gmailServiceFactory = func(gmail.Config) (api.GmailService, error) {
		factoryCalls++
		return nil, errors.New("synthetic Gmail factory must stay closed")
	}
	store := qualifiedCompositionStore()
	storeOpens := 0
	service := productService{
		googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
			return "synthetic-desktop.apps.googleusercontent.com", nil
		}),
		protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
			storeOpens++
			return store, nil
		}),
		watchOutboxRepository: compositionWatchOutboxRepository{},
	}
	err = service.configureProtectedWorkflows(context.Background(), runtime, storageRoot)
	if !errors.Is(err, execution.ErrLedgerUnavailable) {
		t.Fatalf("protected workflow setup after ledger failure = %v; want the ledger-unavailable gate", err)
	}
	if runtime.protectedWorkflows != nil || storeOpens != 1 || store.closeCalls != 1 || factoryCalls != 0 {
		t.Fatalf("failed startup mounted Gmail or retained protected store: composition=%t, store opens=%d, closes=%d, Gmail factory calls=%d",
			runtime.protectedWorkflows != nil, storeOpens, store.closeCalls, factoryCalls)
	}
	assertServiceProtectedGatesStayClosed(t, runtime.api)
}

func replaceRuntimeAPIWithSyntheticAuthorization(t *testing.T, runtime *workbenchRuntime) {
	t.Helper()
	if runtime == nil {
		t.Fatal("service runtime is nil")
	}
	if old, ok := runtime.api.(interface{ Close() }); ok {
		old.Close()
	}
	apiHandler, err := api.NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerification(
		evidence.NewStore(), runtime.wakeCoordinator, authority.NewLocalModelGrantStore(), learning.NewOllama(),
		execution.PayPalSandboxScopeChecker{Ledger: runtime.ledger}, runtime.ledger,
		execution.NewPayPalSandboxIdentityLinker(runtime.ledger), runtime.qualification, scrollresearch.NewFromEnvironment("http://"+runtime.listenAddress),
		f17StartupSyntheticAuthorizer{}, runtime.ownerAuth, runtime.listenAddress, "http://localhost:8787",
	)
	if err != nil {
		t.Fatalf("create test-only authorized API handler: %v", err)
	}
	runtime.api = apiHandler
}

func f17StartupGmailRequest(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
	request.AddCookie(&http.Cookie{Name: "bhg_test_synthetic_owner_session", Value: f17StartupSyntheticSessionCookie})
	request.Header.Set("Origin", "http://127.0.0.1:8787")
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	handler.ServeHTTP(recorder, request)
	return recorder
}

type f17StartupSyntheticAuthorizer struct{}

func (f17StartupSyntheticAuthorizer) SecurityBoundaryStatus() api.SecurityBoundaryStatus {
	return api.SecurityBoundaryStatus{
		RuntimeMode: "windows-packaged-broker", SameUserProcessIsolation: "qualified",
		OwnerVerification: "qualified", SensitiveAuthorizationAvailable: true,
		ProviderWritesEnabled: false, Disclosure: "synthetic test fixture only; not a qualified product boundary",
	}
}

func (f17StartupSyntheticAuthorizer) AuthorizeSensitiveAction(context.Context, *http.Request) error {
	return nil
}

type f17StartupSyntheticOwnerResolver struct {
	owner  gmail.OwnerSession
	cookie string
	calls  int
}

func (resolver *f17StartupSyntheticOwnerResolver) ResolveGmailOwnerSession(_ context.Context, request *http.Request) (gmail.OwnerSession, error) {
	resolver.calls++
	cookie, err := request.Cookie("bhg_test_synthetic_owner_session")
	if err != nil || cookie.Value != resolver.cookie {
		return gmail.OwnerSession{}, errors.New("synthetic owner session is missing")
	}
	return resolver.owner, nil
}

type f17StartupFakeGmailService struct {
	mu            sync.Mutex
	owner         gmail.OwnerSession
	consent       bool
	eventSeen     bool
	source        *gmail.CapturedThread
	providerCalls int
	syncCalls     int
	lastOwner     gmail.OwnerSession
	account       gmail.AccountView
	threadPage    gmail.ThreadPage
	sourceSummary gmail.StoredSourceSummary
}

func newF17StartupFakeGmailService(owner gmail.OwnerSession) *f17StartupFakeGmailService {
	raw := []byte("From: synthetic@example.test\r\nSubject: [SYNTHETIC] Selected message\r\n\r\n" + f17StartupSyntheticBody)
	digest := sha256.Sum256(raw)
	accountFingerprint := strings.Repeat("a", 64)
	return &f17StartupFakeGmailService{
		owner: owner, consent: true,
		account: gmail.AccountView{Email: "synthetic-owner@example.test", Scope: gmail.ScopeReadOnly, Permission: gmail.PermissionConnected, ConnectedAt: f17StartupSyntheticRetrievedAt, Fingerprint: accountFingerprint, RefreshStored: true},
		threadPage: gmail.ThreadPage{Threads: []gmail.ThreadOption{{
			Handle: f17StartupSyntheticThreadHandle, Subject: "[SYNTHETIC] Selected message", From: "synthetic@example.test", Date: f17StartupSyntheticRetrievedAt,
		}}, ListedTotal: 1, SelectionLimit: gmail.DefaultPageSize, AttachmentPolicy: "excluded"},
		sourceSummary: gmail.StoredSourceSummary{
			SourceRef: f17StartupSyntheticSourceRef, AccountFingerprint: accountFingerprint,
			SHA256: hex.EncodeToString(digest[:]), RetrievedAt: f17StartupSyntheticRetrievedAt,
			ByteLength: int64(len(raw)), MessageCount: 1,
		},
	}
}

func (service *f17StartupFakeGmailService) StartConnect(_ context.Context, owner gmail.OwnerSession) (gmail.OAuthFlow, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.lastOwner = owner
	return gmail.OAuthFlow{ID: "synthetic-flow", Scope: gmail.ScopeReadOnly, ExpiresAt: f17StartupSyntheticRetrievedAt.Add(time.Minute)}, nil
}

func (service *f17StartupFakeGmailService) WaitConnect(_ context.Context, owner gmail.OwnerSession, _ string) (gmail.AccountView, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.lastOwner = owner
	return service.account, nil
}

func (service *f17StartupFakeGmailService) CancelConnect(_ context.Context, owner gmail.OwnerSession, _ string) error {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.lastOwner = owner
	return nil
}

func (service *f17StartupFakeGmailService) Account(_ context.Context, owner gmail.OwnerSession) (gmail.AccountView, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.lastOwner = owner
	account := service.account
	if !service.consent {
		account.Permission = gmail.PermissionReconsentRequired
		account.RefreshStored = false
	}
	return account, nil
}

func (service *f17StartupFakeGmailService) Disconnect(_ context.Context, owner gmail.OwnerSession) error {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.lastOwner = owner
	service.consent = false
	service.account.Permission = gmail.PermissionDisconnected
	service.account.RefreshStored = false
	return nil
}

func (service *f17StartupFakeGmailService) ListThreads(_ context.Context, owner gmail.OwnerSession, selection gmail.Selection) (gmail.ThreadPage, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.lastOwner = owner
	if owner != service.owner {
		return gmail.ThreadPage{}, gmail.ErrOwnerSessionInvalid
	}
	if !service.consent {
		return gmail.ThreadPage{}, gmail.ErrConsentRequired
	}
	service.providerCalls++
	page := service.threadPage
	page.Selection = cloneF17StartupSelection(selection)
	return page, nil
}

func (service *f17StartupFakeGmailService) NextThreadPage(_ context.Context, owner gmail.OwnerSession, _ string) (gmail.ThreadPage, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.lastOwner = owner
	if owner != service.owner {
		return gmail.ThreadPage{}, gmail.ErrOwnerSessionInvalid
	}
	return gmail.ThreadPage{}, gmail.ErrSelectionHandleInvalid
}

func (service *f17StartupFakeGmailService) CaptureThread(_ context.Context, owner gmail.OwnerSession, handle string) (gmail.CapturedThread, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.lastOwner = owner
	if owner != service.owner {
		return gmail.CapturedThread{}, gmail.ErrOwnerSessionInvalid
	}
	if !service.consent {
		return gmail.CapturedThread{}, gmail.ErrConsentRequired
	}
	if handle != f17StartupSyntheticThreadHandle {
		return gmail.CapturedThread{}, gmail.ErrSelectionHandleInvalid
	}
	service.providerCalls++
	return service.ensureSyntheticSourceLocked(), nil
}

func (service *f17StartupFakeGmailService) SyncHistory(_ context.Context, owner gmail.OwnerSession, selection gmail.Selection) (gmail.HistoryReceipt, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.lastOwner = owner
	if owner != service.owner {
		return gmail.HistoryReceipt{}, gmail.ErrOwnerSessionInvalid
	}
	if !service.consent {
		return gmail.HistoryReceipt{}, gmail.ErrConsentRequired
	}
	if len(selection.LabelIDs) != 1 || selection.LabelIDs[0] != "INBOX" || selection.MaxThreads != 2 || selection.AttachmentPolicy != "excluded" {
		return gmail.HistoryReceipt{}, gmail.ErrHistorySelectionUnsupported
	}
	service.providerCalls++
	service.syncCalls++
	duplicate := service.eventSeen || service.source != nil
	service.eventSeen = true
	service.ensureSyntheticSourceLocked()
	receipt := gmail.HistoryReceipt{Duplicates: 1, SyncedAt: f17StartupSyntheticRetrievedAt}
	if !duplicate {
		receipt.Captured = 1
		receipt.Duplicates = 0
	}
	return receipt, nil
}

func (service *f17StartupFakeGmailService) ListSources(_ context.Context, owner gmail.OwnerSession, limit int) ([]gmail.StoredSourceSummary, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.lastOwner = owner
	if owner != service.owner {
		return nil, gmail.ErrOwnerSessionInvalid
	}
	if service.source == nil {
		return []gmail.StoredSourceSummary{}, nil
	}
	if limit < 1 || limit > gmail.MaxSelection {
		return nil, gmail.ErrSelectionInvalid
	}
	return []gmail.StoredSourceSummary{service.sourceSummary}, nil
}

func (service *f17StartupFakeGmailService) ReadSource(_ context.Context, owner gmail.OwnerSession, fingerprint, sourceRef string) (gmail.CapturedThread, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.lastOwner = owner
	if owner != service.owner || fingerprint != service.sourceSummary.AccountFingerprint {
		return gmail.CapturedThread{}, gmail.ErrOwnerSessionInvalid
	}
	if service.source == nil || sourceRef != service.sourceSummary.SourceRef {
		return gmail.CapturedThread{}, gmail.ErrSourceNotFound
	}
	return cloneF17StartupCapturedThread(*service.source), nil
}

func (service *f17StartupFakeGmailService) ensureSyntheticSourceLocked() gmail.CapturedThread {
	if service.source == nil {
		service.source = &gmail.CapturedThread{
			SourceRef: service.sourceSummary.SourceRef, SHA256: service.sourceSummary.SHA256,
			RetrievedAt: service.sourceSummary.RetrievedAt,
			Messages: []gmail.MessageView{{
				Subject: "[SYNTHETIC] Selected message", From: "synthetic@example.test",
				Date: f17StartupSyntheticRetrievedAt, BodyText: f17StartupSyntheticBody, MessageRef: f17StartupSyntheticMessageRef,
			}},
		}
	}
	return cloneF17StartupCapturedThread(*service.source)
}

func (service *f17StartupFakeGmailService) loseConsent() {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.consent = false
	service.account.Permission = gmail.PermissionReconsentRequired
	service.account.RefreshStored = false
}

func (service *f17StartupFakeGmailService) sourceCount() int {
	service.mu.Lock()
	defer service.mu.Unlock()
	if service.source == nil {
		return 0
	}
	return 1
}

func (service *f17StartupFakeGmailService) providerCallCount() int {
	service.mu.Lock()
	defer service.mu.Unlock()
	return service.providerCalls
}

func (service *f17StartupFakeGmailService) syncCallCount() int {
	service.mu.Lock()
	defer service.mu.Unlock()
	return service.syncCalls
}

func (service *f17StartupFakeGmailService) lastOwnerValue() gmail.OwnerSession {
	service.mu.Lock()
	defer service.mu.Unlock()
	return service.lastOwner
}

func cloneF17StartupSelection(selection gmail.Selection) gmail.Selection {
	selection.LabelIDs = append([]string(nil), selection.LabelIDs...)
	return selection
}

func cloneF17StartupCapturedThread(thread gmail.CapturedThread) gmail.CapturedThread {
	thread.Messages = append([]gmail.MessageView(nil), thread.Messages...)
	return thread
}

var _ api.GmailService = (*f17StartupFakeGmailService)(nil)
