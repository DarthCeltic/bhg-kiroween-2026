package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type fakeGmailService struct {
	account          gmail.AccountView
	accountErr       error
	startFlow        gmail.OAuthFlow
	startErr         error
	startOwner       gmail.OwnerSession
	accountOwner     gmail.OwnerSession
	accountCalls     int
	listSources      []gmail.StoredSourceSummary
	listSourcesErr   error
	listSourcesLimit int
	listSourcesCalls int
	readSource       gmail.CapturedThread
	readSourceErr    error
	readSourceCalls  int
	onReadSource     func()
	readOwner        gmail.OwnerSession
	readFingerprint  string
	readSourceRef    string
	disconnectErr    error
	disconnectCalls  int
	disconnectOwner  gmail.OwnerSession
	threadPage       gmail.ThreadPage
	threadPageErr    error
	listThreadsOwner gmail.OwnerSession
	listThreadsInput gmail.Selection
	captureThread    gmail.CapturedThread
	captureThreadErr error
	capturedOwner    gmail.OwnerSession
	capturedHandle   string
	waitFlowID       string
	waitOwner        gmail.OwnerSession
	cancelFlowID     string
	cancelOwner      gmail.OwnerSession
	syncReceipt      gmail.HistoryReceipt
	syncErr          error
	syncOwner        gmail.OwnerSession
	syncSelection    gmail.Selection
	nextPageHandle   string
	nextPageOwner    gmail.OwnerSession
}

func (f *fakeGmailService) StartConnect(_ context.Context, owner gmail.OwnerSession) (gmail.OAuthFlow, error) {
	f.startOwner = owner
	return f.startFlow, f.startErr
}

func (f *fakeGmailService) WaitConnect(_ context.Context, owner gmail.OwnerSession, flowID string) (gmail.AccountView, error) {
	f.waitOwner, f.waitFlowID = owner, flowID
	return f.account, f.accountErr
}

func (f *fakeGmailService) CancelConnect(_ context.Context, owner gmail.OwnerSession, flowID string) error {
	f.cancelOwner, f.cancelFlowID = owner, flowID
	return nil
}

func (f *fakeGmailService) Account(_ context.Context, owner gmail.OwnerSession) (gmail.AccountView, error) {
	f.accountCalls++
	f.accountOwner = owner
	return f.account, f.accountErr
}

func (f *fakeGmailService) Disconnect(_ context.Context, owner gmail.OwnerSession) error {
	f.disconnectCalls++
	f.disconnectOwner = owner
	return f.disconnectErr
}

func (f *fakeGmailService) ListThreads(_ context.Context, owner gmail.OwnerSession, selection gmail.Selection) (gmail.ThreadPage, error) {
	f.listThreadsOwner, f.listThreadsInput = owner, selection
	return f.threadPage, f.threadPageErr
}

func (f *fakeGmailService) NextThreadPage(_ context.Context, owner gmail.OwnerSession, handle string) (gmail.ThreadPage, error) {
	f.nextPageOwner, f.nextPageHandle = owner, handle
	return f.threadPage, f.threadPageErr
}

func (f *fakeGmailService) CaptureThread(_ context.Context, owner gmail.OwnerSession, handle string) (gmail.CapturedThread, error) {
	f.capturedOwner, f.capturedHandle = owner, handle
	return f.captureThread, f.captureThreadErr
}

func (f *fakeGmailService) SyncHistory(_ context.Context, owner gmail.OwnerSession, selection gmail.Selection) (gmail.HistoryReceipt, error) {
	f.syncOwner, f.syncSelection = owner, selection
	return f.syncReceipt, f.syncErr
}

func (f *fakeGmailService) ListSources(_ context.Context, _ gmail.OwnerSession, limit int) ([]gmail.StoredSourceSummary, error) {
	f.listSourcesCalls++
	f.listSourcesLimit = limit
	if len(f.listSources) > limit {
		return f.listSources[:limit], f.listSourcesErr
	}
	return f.listSources, f.listSourcesErr
}

func (f *fakeGmailService) ReadSource(_ context.Context, owner gmail.OwnerSession, fingerprint, sourceRef string) (gmail.CapturedThread, error) {
	f.readSourceCalls++
	f.readOwner, f.readFingerprint, f.readSourceRef = owner, fingerprint, sourceRef
	if f.onReadSource != nil {
		f.onReadSource()
	}
	return f.readSource, f.readSourceErr
}

type fakeGmailOwnerSessionResolver struct {
	owner gmail.OwnerSession
	err   error
	calls int
}

func (f *fakeGmailOwnerSessionResolver) ResolveGmailOwnerSession(context.Context, *http.Request) (gmail.OwnerSession, error) {
	f.calls++
	return f.owner, f.err
}

func newGmailAPITestHandler(t *testing.T, authorized bool, service GmailService, sessions GmailOwnerSessionResolver) http.Handler {
	t.Helper()
	var handler http.Handler
	if authorized {
		handler = newHandlerWithSensitiveOwnerActionAuthorizer(
			evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
			&fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
		)
	} else {
		handler = NewHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
	}
	if service != nil && sessions != nil {
		if err := ConfigureGmailAPI(handler, service, sessions); err != nil {
			t.Fatalf("ConfigureGmailAPI() error = %v, want nil", err)
		}
	}
	if closeable, ok := handler.(*closeableHandler); ok {
		t.Cleanup(closeable.Close)
	}
	return handler
}

func TestGmailRoutesFailClosedBeforeConnectorWhenHostIsUnqualified(t *testing.T) {
	service := &fakeGmailService{}
	sessions := &fakeGmailOwnerSessionResolver{owner: gmail.OwnerSession{OwnerID: "owner-1", SessionID: "session-1"}}
	handler := newGmailAPITestHandler(t, false, service, sessions)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/gmail/account", ""))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
		t.Fatalf("GET Gmail account in unqualified runtime = %d %s, want fail-closed 409", response.Code, response.Body.String())
	}
	if service.accountOwner != (gmail.OwnerSession{}) || sessions.calls != 0 {
		t.Fatalf("Gmail access before qualified host touched connector/session = %#v/%d, want zero access", service.accountOwner, sessions.calls)
	}
}

func TestGmailRoutesRequireServiceResolvedOwnerSession(t *testing.T) {
	service := &fakeGmailService{accountErr: gmail.ErrNotConnected}
	sessions := &fakeGmailOwnerSessionResolver{err: errors.New("no active owner session")}
	handler := newGmailAPITestHandler(t, true, service, sessions)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/gmail/account", ""))
	if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), "verify the BHG owner session") {
		t.Fatalf("GET Gmail account without owner session = %d %s, want 401", response.Code, response.Body.String())
	}
	if sessions.calls != 1 || service.accountOwner != (gmail.OwnerSession{}) {
		t.Fatalf("Gmail account access without owner session = resolver calls %d, connector owner %#v, want one resolve and no connector call", sessions.calls, service.accountOwner)
	}
}

func TestGmailConnectUsesTrustedOwnerAndReturnsOnlySafeFlow(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	service := &fakeGmailService{startFlow: gmail.OAuthFlow{ID: "opaque-flow", Scope: gmail.ScopeReadOnly, ExpiresAt: time.Now().Add(time.Minute)}}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, service, sessions)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/connect", ""))
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"flow_id":"opaque-flow"`) || strings.Contains(response.Body.String(), "accounts.google.com") || strings.Contains(response.Body.String(), "verifier") {
		t.Fatalf("POST Gmail connect = %d %s, want only the safe flow ID/scope/expiry DTO", response.Code, response.Body.String())
	}
	if service.startOwner != owner {
		t.Fatalf("StartConnect owner = %#v, want trusted service session %#v", service.startOwner, owner)
	}
}

func TestGmailWaitConnectReturnsBoundedConsentDeniedGuidance(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	service := &fakeGmailService{accountErr: gmail.ErrConsentDenied}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, service, sessions)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/gmail/connect/synthetic-flow", ""))
	body := response.Body.String()
	if response.Code != http.StatusConflict || !strings.Contains(body, `"error_code":"google_consent_flow_ended"`) ||
		!strings.Contains(body, "flow ended without a connection; start a new owner-approved flow") ||
		strings.Contains(body, "synthetic-authorization-code") || strings.Contains(body, "verifier") || strings.Contains(body, "state") {
		t.Fatalf("GET Gmail consent result after denial = %d %s; want bounded owner-consent guidance without OAuth material", response.Code, body)
	}
	if service.waitOwner != owner || service.waitFlowID != "synthetic-flow" || sessions.calls != 1 {
		t.Fatalf("WaitConnect binding = owner %+v flow %q resolver calls %d; want exact service-resolved owner and opaque flow ID", service.waitOwner, service.waitFlowID, sessions.calls)
	}
}

func TestGmailConnectInProgressIsNotReportedAsEnded(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	service := &fakeGmailService{startErr: gmail.ErrConnectInProgress}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, service, sessions)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/connect", ""))
	body := response.Body.String()
	if response.Code != http.StatusConflict || !strings.Contains(body, `"error_code":"google_consent_flow_in_progress"`) ||
		strings.Contains(body, "flow ended") || strings.Contains(body, "synthetic-authorization-code") ||
		strings.Contains(body, "verifier") || strings.Contains(body, "state") {
		t.Fatalf("POST Gmail connect during existing flow = %d %s; want bounded in-progress guidance", response.Code, body)
	}
	if service.startOwner != owner || sessions.calls != 1 {
		t.Fatalf("start binding = owner %+v resolver calls %d; want trusted owner session", service.startOwner, sessions.calls)
	}
}

func TestGmailAccountResponseOmitsServiceBindingAndCredentialState(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	fingerprint := strings.Repeat("f", 64)
	service := &fakeGmailService{account: gmail.AccountView{
		Email: "owner@example.invalid", Scope: gmail.ScopeReadOnly, Permission: gmail.PermissionConnected,
		ConnectedAt: time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC), Fingerprint: fingerprint, RefreshStored: true,
	}}
	handler := newGmailAPITestHandler(t, true, service, &fakeGmailOwnerSessionResolver{owner: owner})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/gmail/account", ""))
	body := response.Body.String()
	if response.Code != http.StatusOK || !strings.Contains(body, "owner@example.invalid") || !strings.Contains(body, gmail.ScopeReadOnly) {
		t.Fatalf("GET Gmail account = %d %s, want owner-visible account and exact scope", response.Code, body)
	}
	if strings.Contains(body, fingerprint) || strings.Contains(body, "fingerprint") || strings.Contains(body, "refresh_stored") {
		t.Fatalf("GET Gmail account exposed internal binding or credential state: %s", body)
	}
}

func TestGmailReconsentStatusAndDisconnectReadbackStayOwnerBound(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	fingerprint := strings.Repeat("f", 64)
	sourceDigest := strings.Repeat("b", 64)
	sourceBody := "[SYNTHETIC] previously reviewed passage remains available until separately deleted"
	service := &fakeGmailService{
		account: gmail.AccountView{
			Email: "owner@example.test", Scope: gmail.ScopeReadOnly, Permission: gmail.PermissionReconsentRequired,
			ConnectedAt: time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC), Fingerprint: fingerprint,
		},
		threadPageErr: gmail.ErrConsentRequired,
		listSources: []gmail.StoredSourceSummary{{
			SourceRef: "source-opaque", AccountFingerprint: fingerprint, SHA256: sourceDigest,
			RetrievedAt: time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC), ByteLength: 120, MessageCount: 1,
		}},
		readSource: gmail.CapturedThread{
			SourceRef: "source-opaque", SHA256: sourceDigest,
			Messages: []gmail.MessageView{{BodyText: sourceBody, MessageRef: "message-opaque"}},
		},
	}
	handler := newGmailAPITestHandler(t, true, service, &fakeGmailOwnerSessionResolver{owner: owner})

	accountResponse := httptest.NewRecorder()
	handler.ServeHTTP(accountResponse, localWriteRequest(http.MethodGet, "/api/v1/gmail/account", ""))
	if accountResponse.Code != http.StatusOK || !strings.Contains(accountResponse.Body.String(), `"connected":true`) ||
		!strings.Contains(accountResponse.Body.String(), `"permission":"reconsent_required"`) || strings.Contains(accountResponse.Body.String(), fingerprint) {
		t.Fatalf("GET Gmail account after consent loss = %d %s; want owner-visible reconsent status without internal binding", accountResponse.Code, accountResponse.Body.String())
	}
	if service.accountOwner != owner {
		t.Fatalf("Gmail account owner = %+v, want trusted owner %+v", service.accountOwner, owner)
	}

	selection := `{"after":"2026-11-01T00:00:00Z","before":"2026-11-02T00:00:00Z","label_ids":["INBOX"],"max_threads":2,"attachment_policy":"excluded"}`
	readResponse := httptest.NewRecorder()
	handler.ServeHTTP(readResponse, localWriteRequest(http.MethodPost, "/api/v1/gmail/threads", selection))
	if readResponse.Code != http.StatusConflict || !strings.Contains(readResponse.Body.String(), `"error_code":"google_read_consent_required"`) ||
		strings.Contains(readResponse.Body.String(), fingerprint) {
		t.Fatalf("POST Gmail threads after consent loss = %d %s; want typed consent conflict without internal binding", readResponse.Code, readResponse.Body.String())
	}
	if service.listThreadsOwner != owner {
		t.Fatalf("Gmail read owner = %+v, want trusted owner %+v", service.listThreadsOwner, owner)
	}

	disconnectResponse := httptest.NewRecorder()
	handler.ServeHTTP(disconnectResponse, localWriteRequest(http.MethodDelete, "/api/v1/gmail/account", ""))
	if disconnectResponse.Code != http.StatusOK || !strings.Contains(disconnectResponse.Body.String(), `"disconnected":true`) ||
		!strings.Contains(disconnectResponse.Body.String(), `"retained_source_count":1`) || !strings.Contains(disconnectResponse.Body.String(), `"imported_sources_remain":true`) {
		t.Fatalf("DELETE Gmail account after consent loss = %d %s; want owner-scoped disconnect and retained-source readback", disconnectResponse.Code, disconnectResponse.Body.String())
	}
	if service.disconnectOwner != owner || service.disconnectCalls != 1 || service.listSourcesLimit != gmail.MaxSelection {
		t.Fatalf("Disconnect/readback = owner %+v calls %d source limit %d; want trusted owner, one disconnect, and bounded source readback", service.disconnectOwner, service.disconnectCalls, service.listSourcesLimit)
	}
	retainedReadResponse := httptest.NewRecorder()
	handler.ServeHTTP(retainedReadResponse, localWriteRequest(http.MethodGet, "/api/v1/gmail/sources/source-opaque", ""))
	if retainedReadResponse.Code != http.StatusOK || !strings.Contains(retainedReadResponse.Body.String(), `"source_ref":"source-opaque"`) ||
		!strings.Contains(retainedReadResponse.Body.String(), sourceDigest) || !strings.Contains(retainedReadResponse.Body.String(), sourceBody) {
		t.Fatalf("GET exact Gmail source after disconnect = %d %s; want exact retained source readback pending a separate deletion action", retainedReadResponse.Code, retainedReadResponse.Body.String())
	}
	if service.readOwner != owner || service.readFingerprint != fingerprint || service.readSourceRef != "source-opaque" {
		t.Fatalf("post-disconnect source read binding = owner %+v fingerprint %q ref %q; want exact owner/account/source scope", service.readOwner, service.readFingerprint, service.readSourceRef)
	}
}

func TestGmailSourceReadUsesStoredAccountBindingAndRedactsFingerprint(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	fingerprint := strings.Repeat("a", 64)
	digest := strings.Repeat("b", 64)
	service := &fakeGmailService{
		listSources: []gmail.StoredSourceSummary{{SourceRef: "source-opaque", AccountFingerprint: fingerprint, SHA256: digest, RetrievedAt: time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC), ByteLength: 456, MessageCount: 1}},
		readSource:  gmail.CapturedThread{SourceRef: "source-opaque", SHA256: digest, Messages: []gmail.MessageView{{From: "sender@example.invalid", Subject: "Synthetic subject", BodyText: "Synthetic message body"}}},
	}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, service, sessions)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/gmail/sources/source-opaque", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Synthetic message body") || strings.Contains(response.Body.String(), fingerprint) {
		t.Fatalf("GET Gmail source = %d %s, want owner-readable message without internal account fingerprint", response.Code, response.Body.String())
	}
	if service.readOwner != owner || service.readFingerprint != fingerprint || service.readSourceRef != "source-opaque" {
		t.Fatalf("ReadSource binding = owner %#v fingerprint %q ref %q, want trusted owner, stored fingerprint, and exact source ref", service.readOwner, service.readFingerprint, service.readSourceRef)
	}
}

func TestGmailSourceWakeQueuesOnlyProtectedReferenceAfterOwnerVerification(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	fingerprint := strings.Repeat("a", 64)
	digest := strings.Repeat("b", 64)
	service := &fakeGmailService{
		listSources: []gmail.StoredSourceSummary{{
			SourceRef:          "gm-src-0123456789abcdef0123456789abcdef0123456789abcdef",
			AccountFingerprint: fingerprint, SHA256: digest,
			RetrievedAt: time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC), ByteLength: 456, MessageCount: 1,
		}},
		readSource: gmail.CapturedThread{Messages: []gmail.MessageView{{
			Subject: "PRIVATE SUBJECT MUST NOT ENTER WAKE QUEUE", BodyText: "PRIVATE BODY MUST NOT ENTER WAKE QUEUE",
		}}},
	}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, service, sessions)
	path := "/api/v1/gmail/sources/gm-src-0123456789abcdef0123456789abcdef0123456789abcdef/wake"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, `{"confirm_reference_only":true}`))
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"session_only":true`) ||
		!strings.Contains(response.Body.String(), `"wake_count":2`) || strings.Contains(response.Body.String(), fingerprint) ||
		strings.Contains(response.Body.String(), "PRIVATE SUBJECT") || strings.Contains(response.Body.String(), "PRIVATE BODY") {
		t.Fatalf("POST Gmail source wake = %d %s; want owner-authorized session receipt with two matching wakes and no source content or account fingerprint", response.Code, response.Body.String())
	}
	var wakeResponse gmailSourceWakeResponse
	if err := json.Unmarshal(response.Body.Bytes(), &wakeResponse); err != nil || wakeResponse.EventID == "" || wakeResponse.WakePayloadSHA256 == "" {
		t.Fatalf("decode Gmail source wake receipt = %+v, error %v; want event-envelope digest for the exact runtime binding", wakeResponse, err)
	}
	if service.listSourcesLimit != gmail.MaxSelection || service.readSourceRef != "" || sessions.calls != 1 {
		t.Fatalf("Gmail source wake consulted list limit %d, ReadSource ref %q, and owner resolver %d times; want bounded metadata lookup only and one trusted owner resolution", service.listSourcesLimit, service.readSourceRef, sessions.calls)
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatal("Gmail source wake test handler is not closeable")
	}
	overview := closeable.api.wakes.Overview()
	if len(overview.Events) != 1 || overview.Events[0].Body != "" || !overview.Events[0].ReferenceOnly ||
		overview.Events[0].ReferencedPayloadSHA256 != digest || overview.Events[0].PayloadHash != wakeResponse.WakePayloadSHA256 || strings.Contains(overview.Events[0].Subject, "PRIVATE") {
		t.Fatalf("WakeCoordinator.Overview() after Gmail source wake = %+v; want one content-free reference event bound to the source digest", overview)
	}
	if _, err := closeable.api.wakes.WakeAnalysisPacket(overview.WakeRequests[0].ID); !errors.Is(err, agentcontext.ErrWakeAnalysisReferenceOnly) {
		t.Fatalf("WakeCoordinator.WakeAnalysisPacket(%q) error = %v; want reference-only event refused for model analysis", overview.WakeRequests[0].ID, err)
	}
	analysisResponse := httptest.NewRecorder()
	handler.ServeHTTP(analysisResponse, localWriteRequest(http.MethodGet, "/api/v1/wake-requests/"+overview.WakeRequests[0].ID+"/analysis-preview", ""))
	if analysisResponse.Code != http.StatusConflict || !strings.Contains(analysisResponse.Body.String(), "source_reference_only") {
		t.Fatalf("GET wake analysis preview for Gmail source = %d %s; want a clear refusal for reference-only events", analysisResponse.Code, analysisResponse.Body.String())
	}
	evidenceResponse := httptest.NewRecorder()
	handler.ServeHTTP(evidenceResponse, localWriteRequest(http.MethodGet, "/api/v1/events/"+overview.Events[0].ID+"/evidence-preview", ""))
	if evidenceResponse.Code != http.StatusConflict || !strings.Contains(evidenceResponse.Body.String(), "event_has_no_source_text") || strings.Contains(evidenceResponse.Body.String(), "PRIVATE BODY") {
		t.Fatalf("GET evidence preview for Gmail source = %d %s; want a clear refusal without source text", evidenceResponse.Code, evidenceResponse.Body.String())
	}
	noConsentResponse := httptest.NewRecorder()
	handler.ServeHTTP(noConsentResponse, localWriteRequest(http.MethodPost, path, `{"confirm_reference_only":false}`))
	if noConsentResponse.Code != http.StatusBadRequest || len(closeable.api.wakes.Overview().Events) != 1 {
		t.Fatalf("POST Gmail source wake without explicit reference-only confirmation = %d, queued events %d; want 400 and no additional wake", noConsentResponse.Code, len(closeable.api.wakes.Overview().Events))
	}

	deniedSessions := &fakeGmailOwnerSessionResolver{owner: owner}
	deniedHandler := newGmailAPITestHandler(t, false, service, deniedSessions)
	deniedResponse := httptest.NewRecorder()
	deniedHandler.ServeHTTP(deniedResponse, localWriteRequest(http.MethodPost, path, `{"confirm_reference_only":true}`))
	if deniedResponse.Code != http.StatusConflict || deniedSessions.calls != 0 {
		t.Fatalf("POST Gmail source wake without a qualified host = %d resolver calls %d; want fail-closed 409 before owner or source access", deniedResponse.Code, deniedSessions.calls)
	}
}

func TestGmailDisconnectConfirmsRetainedSources(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	service := &fakeGmailService{listSources: []gmail.StoredSourceSummary{{SourceRef: "source-opaque", AccountFingerprint: strings.Repeat("a", 64), SHA256: strings.Repeat("b", 64), RetrievedAt: time.Now(), ByteLength: 120, MessageCount: 1}}}
	handler := newGmailAPITestHandler(t, true, service, &fakeGmailOwnerSessionResolver{owner: owner})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodDelete, "/api/v1/gmail/account", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"disconnected":true`) || !strings.Contains(response.Body.String(), `"imported_sources_remain":true`) || !strings.Contains(response.Body.String(), `"retained_source_count_capped":false`) {
		t.Fatalf("DELETE Gmail account = %d %s, want disconnected state and source-retention readback", response.Code, response.Body.String())
	}
	if service.disconnectCalls != 1 || service.listSourcesLimit != gmail.MaxSelection {
		t.Fatalf("Disconnect/readback calls = %d/%d, want one disconnect and bounded source readback", service.disconnectCalls, service.listSourcesLimit)
	}
}

func TestGmailDisconnectRetryAfterReadbackFailure(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-session"}
	service := &fakeGmailService{
		listSources: []gmail.StoredSourceSummary{{
			SourceRef: "synthetic-source-ref", AccountFingerprint: strings.Repeat("a", 64),
			SHA256: strings.Repeat("b", 64), RetrievedAt: time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC),
			ByteLength: 120, MessageCount: 1,
		}},
		listSourcesErr: gmail.ErrProtectedMailboxUnavailable,
	}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, service, sessions)
	path := "/api/v1/gmail/account"

	first := httptest.NewRecorder()
	handler.ServeHTTP(first, localWriteRequest(http.MethodDelete, path, ""))
	if first.Code != http.StatusServiceUnavailable || !strings.Contains(first.Body.String(), "Gmail was disconnected, but retained-source readback is unavailable") {
		t.Fatalf("first disconnect with failed source readback = %d %s; want explicit uncertain receipt", first.Code, first.Body.String())
	}
	service.disconnectErr = gmail.ErrNotConnected
	service.listSourcesErr = nil

	retry := httptest.NewRecorder()
	handler.ServeHTTP(retry, localWriteRequest(http.MethodDelete, path, ""))
	var report gmailDisconnectResponse
	if retry.Code != http.StatusOK || json.Unmarshal(retry.Body.Bytes(), &report) != nil ||
		!report.Disconnected || report.RetainedSourceCount != 1 || report.RetainedSourceCountCapped || !report.ImportedSourcesRemain {
		t.Fatalf("disconnect retry after completed disconnect = %d %s; want verified disconnected state and one retained BHG source", retry.Code, retry.Body.String())
	}
	if service.disconnectCalls != 2 || service.disconnectOwner != owner || service.listSourcesCalls != 2 ||
		service.listSourcesLimit != gmail.MaxSelection || sessions.calls != 2 || service.readSourceCalls != 0 {
		t.Fatalf("disconnect retry scope = disconnect %d owner %+v source reads %d limit %d session resolves %d content reads %d; want two owner-bound disconnect/readback attempts and no content read",
			service.disconnectCalls, service.disconnectOwner, service.listSourcesCalls, service.listSourcesLimit, sessions.calls, service.readSourceCalls)
	}
}

func TestGmailDisconnectReportsCappedRetainedSourceCount(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	sources := make([]gmail.StoredSourceSummary, gmail.MaxSelection+1)
	for index := range sources {
		sources[index] = gmail.StoredSourceSummary{SourceRef: "synthetic-source", SHA256: strings.Repeat("b", 64)}
	}
	service := &fakeGmailService{listSources: sources}
	handler := newGmailAPITestHandler(t, true, service, &fakeGmailOwnerSessionResolver{owner: owner})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodDelete, "/api/v1/gmail/account", ""))
	var report struct {
		Disconnected              bool `json:"disconnected"`
		RetainedSourceCount       int  `json:"retained_source_count"`
		RetainedSourceCountCapped bool `json:"retained_source_count_capped"`
		ImportedSourcesRemain     bool `json:"imported_sources_remain"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &report) != nil ||
		!report.Disconnected || report.RetainedSourceCount != gmail.MaxSelection || !report.RetainedSourceCountCapped || !report.ImportedSourcesRemain {
		t.Fatalf("DELETE Gmail account with >%d retained sources = %d %s; want explicit lower-bound count", gmail.MaxSelection, response.Code, response.Body.String())
	}
	if service.disconnectCalls != 1 || service.listSourcesCalls != 1 || service.listSourcesLimit != gmail.MaxSelection {
		t.Fatalf("bounded disconnect readback calls = disconnect %d sources %d limit %d", service.disconnectCalls, service.listSourcesCalls, service.listSourcesLimit)
	}
}

func TestGmailUnavailableWithoutProtectedDependencies(t *testing.T) {
	handler := newGmailAPITestHandler(t, true, nil, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/connect", ""))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "protected connector") {
		t.Fatalf("POST Gmail connect without protected dependencies = %d %s, want unavailable", response.Code, response.Body.String())
	}
}

func TestGmailUnconfiguredStatusIsExplicitAfterOwnerBoundaryIsQualified(t *testing.T) {
	sessions := &fakeGmailOwnerSessionResolver{owner: gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}}
	handler := newGmailAPITestHandler(t, true, nil, nil)
	message := "Gmail is unconfigured on this BHG service; add a public Desktop OAuth client ID before connecting an account."
	if err := ConfigureGmailUnavailable(handler, sessions, message); err != nil {
		t.Fatalf("ConfigureGmailUnavailable(): %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/gmail/account", ""))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), message) {
		t.Fatalf("GET Gmail account = %d %s, want explicit unconfigured status", response.Code, response.Body.String())
	}
	if sessions.calls != 0 {
		t.Fatalf("Gmail unavailable status resolved an owner session %d times; no connector operation should run", sessions.calls)
	}
}

func TestGmailConnectRefusesLiveAccountReplacementWithRecoveryGuidance(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	service := &fakeGmailService{startErr: gmail.ErrDisconnectRequired}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, service, sessions)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/connect", ""))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"error_code":"gmail_disconnect_required"`) || !strings.Contains(response.Body.String(), "disconnect it before connecting a different Google account") {
		t.Fatalf("POST Gmail connect with active account = %d %s; want conflict with explicit disconnect guidance", response.Code, response.Body.String())
	}
	if service.startOwner != owner || sessions.calls != 1 {
		t.Fatalf("Gmail connect refusal owner=%+v owner resolutions=%d; want one trusted owner resolution", service.startOwner, sessions.calls)
	}
}

func TestGmailHistoryCursorConflictHasBusinessErrorCode(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	service := &fakeGmailService{syncErr: gmail.ErrHistoryCursorExpired}
	handler := newGmailAPITestHandler(t, true, service, &fakeGmailOwnerSessionResolver{owner: owner})
	selection := `{"label_ids":["INBOX"],"after":"2026-11-01T00:00:00Z","before":"2026-11-02T00:00:00Z","max_threads":2,"attachment_policy":"excluded"}`
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/sync", selection))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"error_code":"gmail_history_cursor_expired"`) || !strings.Contains(response.Body.String(), "new bounded selection sync") {
		t.Fatalf("POST Gmail sync after expired history cursor = %d %s, want typed selection-recovery conflict", response.Code, response.Body.String())
	}
}

func TestGmailHistoryPermissionLossReturnsBoundedReconsentGuidance(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	providerDetail := "[SYNTHETIC] permission expired during sync; private page and message detail must not escape"
	service := &fakeGmailService{syncErr: errors.Join(gmail.ErrPermissionDenied, errors.New(providerDetail))}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, service, sessions)
	selection := `{"label_ids":["INBOX"],"after":"2026-11-01T00:00:00Z","before":"2026-11-02T00:00:00Z","max_threads":2,"attachment_policy":"excluded"}`
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/sync", selection))
	body := response.Body.String()
	if response.Code != http.StatusConflict || !strings.Contains(body, `"error_code":"google_read_consent_required"`) ||
		!strings.Contains(body, "reconnect through Google consent") || strings.Contains(body, providerDetail) {
		t.Fatalf("POST Gmail sync after mid-sync permission loss = %d %s; want bounded re-consent guidance without provider detail", response.Code, body)
	}
	if service.syncOwner != owner || service.syncSelection.Query != "" ||
		!service.syncSelection.After.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) ||
		!service.syncSelection.Before.Equal(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)) ||
		strings.Join(service.syncSelection.LabelIDs, ",") != "INBOX" || service.syncSelection.MaxThreads != 2 ||
		service.syncSelection.AttachmentPolicy != "excluded" {
		t.Fatalf("SyncHistory called with owner=%+v selection=%+v; want trusted owner and the exact bounded selection", service.syncOwner, service.syncSelection)
	}
	if sessions.calls != 1 {
		t.Fatalf("Gmail sync owner resolution calls=%d; want exactly one service-resolved owner", sessions.calls)
	}
}

func TestGmailHistoryResyncReasonIsReturnedWithoutCursorDetails(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	service := &fakeGmailService{syncReceipt: gmail.HistoryReceipt{
		Captured: 2, Duplicates: 1, FullResync: true,
		ResyncReason: gmail.HistoryResyncSelectionChanged,
		SyncedAt:     time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC),
	}}
	handler := newGmailAPITestHandler(t, true, service, &fakeGmailOwnerSessionResolver{owner: owner})
	selection := `{"label_ids":["INBOX"],"after":"2026-11-01T00:00:00Z","before":"2026-11-02T00:00:00Z","max_threads":2,"attachment_policy":"excluded"}`
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/gmail/sync", selection))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"full_resync":true`) ||
		!strings.Contains(response.Body.String(), `"resync_reason":"selection_changed"`) ||
		strings.Contains(response.Body.String(), "page_token") || strings.Contains(response.Body.String(), "thread_id") {
		t.Fatalf("POST Gmail selection resync = %d %s; want owner-visible bounded reason without provider cursors or IDs", response.Code, response.Body.String())
	}
}

func TestGmailExpiredPageConflictHasBusinessErrorCode(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "service-owner", SessionID: "service-session"}
	service := &fakeGmailService{threadPageErr: gmail.ErrSelectionHandleInvalid}
	handler := newGmailAPITestHandler(t, true, service, &fakeGmailOwnerSessionResolver{owner: owner})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/gmail/pages/expired-page", ""))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"error_code":"gmail_selection_expired"`) || !strings.Contains(response.Body.String(), "selected Gmail page or thread expired") {
		t.Fatalf("GET expired Gmail page = %d %s, want typed page-recovery conflict", response.Code, response.Body.String())
	}
}
