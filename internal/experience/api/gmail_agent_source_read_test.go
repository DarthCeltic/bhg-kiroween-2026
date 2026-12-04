package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestGmailAgentSourceReadRequiresExactFreshPassageGrant(t *testing.T) {
	t.Parallel()
	fixture := newGmailAgentSourceReadAPIFixture(t, true)
	grantBody := fixture.grantBody(t)
	grantResponse := serveAgentRuntimeRequest(fixture.mux, http.MethodPost, fixture.sourceGrantPath(), grantBody)
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("POST Gmail source-read grant = %d %s, want 201", grantResponse.Code, grantResponse.Body.String())
	}
	var grant agents.SourceReadGrant
	if err := json.Unmarshal(grantResponse.Body.Bytes(), &grant); err != nil {
		t.Fatalf("decode Gmail source-read grant: %v", err)
	}
	if grant.State != agents.SourceReadGrantActive || grant.SourceRef != fixture.sourceRef || grant.SourceSHA256 != fixture.sourceDigest ||
		grant.MessageRef != fixture.messageRef || grant.StartByte != fixture.startByte || grant.EndByte != fixture.endByte || grant.PassageSHA256 != fixture.passageSHA {
		t.Fatalf("Gmail source-read grant = %+v, want exact source/message/range/digest binding", grant)
	}
	if strings.Contains(grantResponse.Body.String(), fixture.fingerprint) || strings.Contains(grantResponse.Body.String(), fixture.body) || strings.Contains(grantResponse.Body.String(), fixture.passage) {
		t.Fatalf("Gmail source-read grant exposed account fingerprint or content: %s", grantResponse.Body.String())
	}
	if fixture.service.readSourceCalls != 0 {
		t.Fatalf("Gmail source reads before exact grant consumption = %d, want 0", fixture.service.readSourceCalls)
	}

	readPath := fixture.sourceGrantPath() + "/" + grant.ID + "/read"
	readResponse := serveAgentRuntimeRequest(fixture.mux, http.MethodPost, readPath, `{"session_grant_id":"`+fixture.session.Grant.ID+`"}`)
	if readResponse.Code != http.StatusOK {
		t.Fatalf("POST exact Gmail passage read = %d %s, want 200", readResponse.Code, readResponse.Body.String())
	}
	var receipt agents.SourceReadReceipt
	if err := json.Unmarshal(readResponse.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode exact Gmail passage receipt: %v", err)
	}
	if receipt.Status != "source_read" || receipt.SourceRef != fixture.sourceRef || receipt.SourceSHA256 != fixture.sourceDigest ||
		receipt.MessageRef != fixture.messageRef || receipt.StartByte != fixture.startByte || receipt.EndByte != fixture.endByte ||
		receipt.PassageSHA256 != fixture.passageSHA || receipt.ContentSHA256 != fixture.passageSHA || receipt.ContentBytes != len(fixture.passage) {
		t.Fatalf("Gmail passage receipt = %+v, want redacted receipt for the exact selected UTF-8 bytes", receipt)
	}
	if strings.Contains(readResponse.Body.String(), fixture.fingerprint) || strings.Contains(readResponse.Body.String(), fixture.body) || strings.Contains(readResponse.Body.String(), fixture.passage) {
		t.Fatalf("Gmail passage receipt exposed private account or source content: %s", readResponse.Body.String())
	}
	if fixture.service.readSourceCalls != 1 || fixture.service.readSourceRef != fixture.sourceRef || fixture.service.readFingerprint != fixture.fingerprint || fixture.service.readOwner != fixture.owner {
		t.Fatalf("protected Gmail source read = calls %d owner %#v fingerprint %q ref %q; want one exact owner/account/source read after grant", fixture.service.readSourceCalls, fixture.service.readOwner, fixture.service.readFingerprint, fixture.service.readSourceRef)
	}

	replayed := serveAgentRuntimeRequest(fixture.mux, http.MethodPost, readPath, `{"session_grant_id":"`+fixture.session.Grant.ID+`"}`)
	if replayed.Code != http.StatusConflict || fixture.service.readSourceCalls != 1 {
		t.Fatalf("replayed Gmail source read = %d %s, source reads %d; want replay denied without another protected read", replayed.Code, replayed.Body.String(), fixture.service.readSourceCalls)
	}
}

func TestGmailAgentSourceReadDeniesOwnerScopeAndDigestBeforeContentRead(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		ownerErr       error
		contextScope   []string
		toolScope      []string
		mutate         func(*agentSourceReadGrantRequest)
		wantStatus     int
		wantOwnerCalls int
	}{
		{
			name:         "owner session denied",
			ownerErr:     errors.New("owner session expired"),
			contextScope: []string{agents.ScopeWakeReference, agents.ScopeSourceContent},
			toolScope:    []string{agents.ToolWakeStatusRead, agents.ToolSourceContentRead},
			wantStatus:   http.StatusConflict, wantOwnerCalls: 1,
		},
		{
			name:         "event metadata scope cannot grant Gmail content",
			contextScope: []string{agents.ScopeWakeReference, agents.ScopeEventMetadata},
			toolScope:    []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead},
			wantStatus:   http.StatusConflict, wantOwnerCalls: 0,
		},
		{
			name:         "source digest does not match metadata wake",
			contextScope: []string{agents.ScopeWakeReference, agents.ScopeSourceContent},
			toolScope:    []string{agents.ToolWakeStatusRead, agents.ToolSourceContentRead},
			mutate:       func(request *agentSourceReadGrantRequest) { request.SourceSHA256 = strings.Repeat("f", 64) },
			wantStatus:   http.StatusConflict, wantOwnerCalls: 0,
		},
		{
			name:         "wake envelope digest mismatch",
			contextScope: []string{agents.ScopeWakeReference, agents.ScopeSourceContent},
			toolScope:    []string{agents.ToolWakeStatusRead, agents.ToolSourceContentRead},
			mutate:       func(request *agentSourceReadGrantRequest) { request.PayloadSHA256 = strings.Repeat("e", 64) },
			wantStatus:   http.StatusConflict, wantOwnerCalls: 0,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			fixture := newGmailAgentSourceReadAPIFixtureWithScope(t, testCase.contextScope, testCase.toolScope)
			if testCase.ownerErr != nil {
				fixture.sessions.err = testCase.ownerErr
			}
			request, err := fixture.request()
			if err != nil {
				t.Fatalf("marshal exact Gmail request: %v", err)
			}
			if testCase.mutate != nil {
				testCase.mutate(&request)
			}
			body, err := json.Marshal(request)
			if err != nil {
				t.Fatalf("json.Marshal(Gmail grant request): %v", err)
			}
			response := serveAgentRuntimeRequest(fixture.mux, http.MethodPost, fixture.sourceGrantPath(), string(body))
			if response.Code != testCase.wantStatus || fixture.sessions.calls != testCase.wantOwnerCalls {
				t.Fatalf("POST denied Gmail source grant = %d %s, owner resolver calls %d; want status %d and owner calls %d", response.Code, response.Body.String(), fixture.sessions.calls, testCase.wantStatus, testCase.wantOwnerCalls)
			}
			if fixture.service.readSourceCalls != 0 || strings.Contains(response.Body.String(), fixture.body) || strings.Contains(response.Body.String(), fixture.passage) {
				t.Fatalf("denied Gmail source grant read/exposed source content: reads %d response %s", fixture.service.readSourceCalls, response.Body.String())
			}
			if testCase.name == "event metadata scope cannot grant Gmail content" &&
				(fixture.service.accountCalls != 0 || fixture.service.listSourcesCalls != 0) {
				t.Fatalf("metadata-only Gmail denial touched protected source account/index: account calls %d list calls %d; want 0", fixture.service.accountCalls, fixture.service.listSourcesCalls)
			}
			if testCase.name == "owner session denied" &&
				(fixture.service.accountCalls != 0 || fixture.service.listSourcesCalls != 0) {
				t.Fatalf("owner-denied Gmail grant touched protected source account/index: account calls %d list calls %d; want 0", fixture.service.accountCalls, fixture.service.listSourcesCalls)
			}
		})
	}
}

func TestGmailAgentSourceReadRefusesPermissionLossAfterGrant(t *testing.T) {
	t.Parallel()
	fixture := newGmailAgentSourceReadAPIFixture(t, true)
	grantResponse := fixture.postGrant(t, mustGmailAgentRequest(t, fixture))
	var grant agents.SourceReadGrant
	if grantResponse.Code != http.StatusCreated || json.Unmarshal(grantResponse.Body.Bytes(), &grant) != nil {
		t.Fatalf("POST exact Gmail grant = %d %s; want a decodable active grant", grantResponse.Code, grantResponse.Body.String())
	}
	fixture.service.account.Permission = gmail.PermissionDisconnected
	read := serveAgentRuntimeRequest(fixture.mux, http.MethodPost, fixture.sourceGrantPath()+"/"+grant.ID+"/read", `{"session_grant_id":"`+fixture.session.Grant.ID+`"}`)
	if read.Code != http.StatusConflict || fixture.service.readSourceCalls != 0 || strings.Contains(read.Body.String(), fixture.body) || strings.Contains(read.Body.String(), fixture.passage) {
		t.Fatalf("POST Gmail source read after permission loss = %d %s, source reads %d; want denial before content access", read.Code, read.Body.String(), fixture.service.readSourceCalls)
	}
}

func TestGmailAgentSourceReadDiscardsFetchedPassageWhenPermissionIsLostDuringRead(t *testing.T) {
	t.Parallel()
	fixture := newGmailAgentSourceReadAPIFixture(t, true)
	grantResponse := fixture.postGrant(t, mustGmailAgentRequest(t, fixture))
	var grant agents.SourceReadGrant
	if grantResponse.Code != http.StatusCreated || json.Unmarshal(grantResponse.Body.Bytes(), &grant) != nil {
		t.Fatalf("POST exact Gmail grant = %d %s; want a decodable active grant", grantResponse.Code, grantResponse.Body.String())
	}

	fixture.service.onReadSource = func() {
		fixture.service.onReadSource = nil
		fixture.service.account.Permission = gmail.PermissionDisconnected
	}
	readPath := fixture.sourceGrantPath() + "/" + grant.ID + "/read"
	read := serveAgentRuntimeRequest(fixture.mux, http.MethodPost, readPath, `{"session_grant_id":"`+fixture.session.Grant.ID+`"}`)
	if read.Code != http.StatusConflict || fixture.service.readSourceCalls != 1 ||
		strings.Contains(read.Body.String(), fixture.body) || strings.Contains(read.Body.String(), fixture.passage) || strings.Contains(read.Body.String(), `"source_read"`) {
		t.Fatalf("POST Gmail source read after permission loss during provider fetch = %d %s, reads %d; want denied, no passage/receipt, and one fetch", read.Code, read.Body.String(), fixture.service.readSourceCalls)
	}

	readback := serveAgentRuntimeRequest(fixture.mux, http.MethodGet, "/api/v1/agent-runtime/sessions/"+fixture.session.ID, "")
	if readback.Code != http.StatusOK || strings.Contains(readback.Body.String(), `"source_read"`) ||
		strings.Contains(readback.Body.String(), fixture.body) || strings.Contains(readback.Body.String(), fixture.passage) {
		t.Fatalf("GET runtime after permission loss during source fetch = %d %s; want no retained passage or receipt", readback.Code, readback.Body.String())
	}

	replay := serveAgentRuntimeRequest(fixture.mux, http.MethodPost, readPath, `{"session_grant_id":"`+fixture.session.Grant.ID+`"}`)
	if replay.Code != http.StatusConflict || fixture.service.readSourceCalls != 1 ||
		strings.Contains(replay.Body.String(), fixture.body) || strings.Contains(replay.Body.String(), fixture.passage) {
		t.Fatalf("replayed Gmail read after permission loss = %d %s, reads %d; want denial without a second provider read or content", replay.Code, replay.Body.String(), fixture.service.readSourceCalls)
	}
}

func TestGmailAgentSourceReadConsumesBadPassageGrantWithoutResultAndCanBeRevoked(t *testing.T) {
	t.Parallel()
	t.Run("passage digest mismatch", func(t *testing.T) {
		t.Parallel()
		fixture := newGmailAgentSourceReadAPIFixture(t, true)
		request, err := fixture.request()
		if err != nil {
			t.Fatalf("marshal exact Gmail request: %v", err)
		}
		request.PassageSHA256 = strings.Repeat("f", 64)
		grantResponse := fixture.postGrant(t, request)
		if grantResponse.Code != http.StatusCreated {
			t.Fatalf("POST Gmail grant with owner-reviewed passage digest = %d %s, want 201 before content read", grantResponse.Code, grantResponse.Body.String())
		}
		var grant agents.SourceReadGrant
		if err := json.Unmarshal(grantResponse.Body.Bytes(), &grant); err != nil {
			t.Fatalf("decode Gmail grant: %v", err)
		}
		read := serveAgentRuntimeRequest(fixture.mux, http.MethodPost, fixture.sourceGrantPath()+"/"+grant.ID+"/read", `{"session_grant_id":"`+fixture.session.Grant.ID+`"}`)
		if read.Code != http.StatusConflict || fixture.service.readSourceCalls != 1 || strings.Contains(read.Body.String(), fixture.body) {
			t.Fatalf("POST Gmail read with changed passage digest = %d %s, source reads %d; want mismatch, one protected read, and no content", read.Code, read.Body.String(), fixture.service.readSourceCalls)
		}
		readback := serveAgentRuntimeRequest(fixture.mux, http.MethodGet, "/api/v1/agent-runtime/sessions/"+fixture.session.ID, "")
		if readback.Code != http.StatusOK || strings.Contains(readback.Body.String(), `"source_read"`) {
			t.Fatalf("GET runtime after passage mismatch = %d %s; want no retained read receipt", readback.Code, readback.Body.String())
		}
	})
	t.Run("revocation before read", func(t *testing.T) {
		t.Parallel()
		fixture := newGmailAgentSourceReadAPIFixture(t, true)
		grantResponse := fixture.postGrant(t, mustGmailAgentRequest(t, fixture))
		var grant agents.SourceReadGrant
		if grantResponse.Code != http.StatusCreated || json.Unmarshal(grantResponse.Body.Bytes(), &grant) != nil {
			t.Fatalf("POST exact Gmail grant = %d %s; want a decodable active grant", grantResponse.Code, grantResponse.Body.String())
		}
		revoke := serveAgentRuntimeRequest(fixture.mux, http.MethodPost, fixture.sourceGrantPath()+"/"+grant.ID+"/revoke", `{"session_grant_id":"`+fixture.session.Grant.ID+`"}`)
		read := serveAgentRuntimeRequest(fixture.mux, http.MethodPost, fixture.sourceGrantPath()+"/"+grant.ID+"/read", `{"session_grant_id":"`+fixture.session.Grant.ID+`"}`)
		if revoke.Code != http.StatusOK || read.Code != http.StatusConflict || fixture.service.readSourceCalls != 0 {
			t.Fatalf("revoke/read Gmail grant = %d %s / %d %s; source reads %d; want revoked and no source access", revoke.Code, revoke.Body.String(), read.Code, read.Body.String(), fixture.service.readSourceCalls)
		}
	})
}

type gmailAgentSourceReadAPIFixture struct {
	mux          *http.ServeMux
	service      *fakeGmailService
	sessions     *fakeGmailOwnerSessionResolver
	owner        gmail.OwnerSession
	session      agents.Session
	event        agentcontext.Event
	sourceRef    string
	sourceDigest string
	fingerprint  string
	messageRef   string
	body         string
	passage      string
	startByte    int
	endByte      int
	passageSHA   string
}

func newGmailAgentSourceReadAPIFixture(t *testing.T, exactScopes bool) *gmailAgentSourceReadAPIFixture {
	t.Helper()
	contextScope := []string{agents.ScopeWakeReference, agents.ScopeSourceContent}
	toolScope := []string{agents.ToolWakeStatusRead, agents.ToolSourceContentRead}
	if !exactScopes {
		contextScope = []string{agents.ScopeWakeReference, agents.ScopeEventMetadata}
		toolScope = []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead}
	}
	return newGmailAgentSourceReadAPIFixtureWithScope(t, contextScope, toolScope)
}

func newGmailAgentSourceReadAPIFixtureWithScope(t *testing.T, contextScope, toolScope []string) *gmailAgentSourceReadAPIFixture {
	t.Helper()
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	sourceRef := "gm-src-synthetic-0123456789abcdef"
	sourceDigest := strings.Repeat("a", 64)
	fingerprint := strings.Repeat("b", 64)
	messageRef := "gm-msg-synthetic-0123456789abcdef"
	body := "Reviewed synthetic passage: café cost $17 per month."
	passage := "café"
	startByte := strings.Index(body, passage)
	endByte := startByte + len(passage)
	passageDigest := sha256.Sum256([]byte(passage))
	wakes := agentcontext.NewWakeCoordinator()
	wake, err := wakes.ReceiveSourceReference(agentcontext.SourceReferenceInput{SourceRef: sourceRef, SourceSHA256: sourceDigest})
	if err != nil || len(wake.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.ReceiveSourceReference(synthetic Gmail) = (%+v, %v); want one metadata-only source wake", wake, err)
	}
	runtime := agents.NewRuntime(wakes, agents.SyntheticAdapter{})
	session, err := runtime.Queue(agents.QueueRequest{
		WakeID: wake.WakeRequests[0].ID, ContextScope: contextScope, ToolScope: toolScope, ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("Runtime.Queue(synthetic Gmail wake) error = %v, want nil", err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(synthetic Gmail wake) error = %v, want nil", err)
	}
	service := &fakeGmailService{
		account: gmail.AccountView{Fingerprint: fingerprint, Permission: gmail.PermissionConnected},
		listSources: []gmail.StoredSourceSummary{{SourceRef: sourceRef, AccountFingerprint: fingerprint, SHA256: sourceDigest,
			RetrievedAt: time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC), ByteLength: 512, MessageCount: 1}},
		readSource: gmail.CapturedThread{SourceRef: sourceRef, SHA256: sourceDigest, Messages: []gmail.MessageView{{
			MessageRef: messageRef, Subject: "Synthetic Gmail subject", BodyText: body, Date: time.Date(2026, 11, 7, 11, 0, 0, 0, time.UTC),
		}}},
	}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := &Handler{
		wakes: wakes, ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
		agentRuntime: runtime, gmail: service, gmailSessions: sessions,
	}
	mux := http.NewServeMux()
	handler.registerAgentRuntimeRoutes(mux)
	return &gmailAgentSourceReadAPIFixture{
		mux: mux, service: service, sessions: sessions, owner: owner, session: session, event: wake.Event,
		sourceRef: sourceRef, sourceDigest: sourceDigest, fingerprint: fingerprint, messageRef: messageRef,
		body: body, passage: passage, startByte: startByte, endByte: endByte, passageSHA: hex.EncodeToString(passageDigest[:]),
	}
}

func (fixture *gmailAgentSourceReadAPIFixture) request() (agentSourceReadGrantRequest, error) {
	return agentSourceReadGrantRequest{
		SessionGrantID: fixture.session.Grant.ID, ConnectorID: agents.GmailSourceConnectorID, AccountID: agents.GmailOwnerAccountID,
		Source: agents.GmailSourceReferenceSource, EventID: fixture.event.ID, PayloadSHA256: fixture.event.PayloadHash,
		SourceRef: fixture.sourceRef, SourceSHA256: fixture.sourceDigest, MessageRef: fixture.messageRef,
		StartByte: fixture.startByte, EndByte: fixture.endByte, PassageSHA256: fixture.passageSHA, ConfirmExactSource: true,
	}, nil
}

func (fixture *gmailAgentSourceReadAPIFixture) grantBody(t *testing.T) string {
	t.Helper()
	request, err := fixture.request()
	if err != nil {
		t.Fatalf("create Gmail grant request: %v", err)
	}
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("json.Marshal(Gmail grant request): %v", err)
	}
	return string(body)
}

func (fixture *gmailAgentSourceReadAPIFixture) postGrant(t *testing.T, request agentSourceReadGrantRequest) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("json.Marshal(Gmail agent source grant request): %v", err)
	}
	return serveAgentRuntimeRequest(fixture.mux, http.MethodPost, fixture.sourceGrantPath(), string(body))
}

func (fixture *gmailAgentSourceReadAPIFixture) sourceGrantPath() string {
	return "/api/v1/agent-runtime/sessions/" + fixture.session.ID + "/source-read-grants"
}

func mustGmailAgentRequest(t *testing.T, fixture *gmailAgentSourceReadAPIFixture) agentSourceReadGrantRequest {
	t.Helper()
	request, err := fixture.request()
	if err != nil {
		t.Fatalf("create exact Gmail request: %v", err)
	}
	return request
}
