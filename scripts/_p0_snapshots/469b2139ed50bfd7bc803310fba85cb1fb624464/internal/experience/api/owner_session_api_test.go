package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
)

type fakeOwnerSessionWorkflow struct {
	options     ownerauth.ActionOptions
	beginErr    error
	complete    ownerauth.OwnerSession
	completeErr error
	resolved    ownerauth.OwnerSession
	resolveErr  error
	revokeErr   error
	revokedID   string
}

func (f *fakeOwnerSessionWorkflow) BeginOwnerSession(context.Context) (ownerauth.ActionOptions, error) {
	return f.options, f.beginErr
}

func (f *fakeOwnerSessionWorkflow) CompleteOwnerSession(context.Context, string, []byte) (ownerauth.OwnerSession, error) {
	return f.complete, f.completeErr
}

func (f *fakeOwnerSessionWorkflow) ResolveOwnerSession(context.Context, string) (ownerauth.OwnerSession, error) {
	return f.resolved, f.resolveErr
}

func (f *fakeOwnerSessionWorkflow) RevokeOwnerSession(_ context.Context, _, sessionID string) error {
	f.revokedID = sessionID
	return f.revokeErr
}

func TestOwnerSessionOptionsExposeExactActionButNeverMintToken(t *testing.T) {
	fake := &fakeOwnerSessionWorkflow{options: ownerauth.ActionOptions{
		CeremonyID: "ceremony-1",
		Action:     authority.OwnerAction{ActionID: "bhg.owner-session.gmail-binding.v1", Operation: "owner.session.establish_gmail_binding"},
		Payload:    []byte(`{"purpose":"gmail-read-only"}`), Evidence: []byte(`{"kind":"owner-session"}`),
	}}
	handler := &Handler{ownerSessions: fake}
	response := httptest.NewRecorder()
	handler.ownerSessionOptions(response, httptest.NewRequest(http.MethodPost, "/api/v1/owner-session/options", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "owner.session.establish_gmail_binding") || !strings.Contains(response.Body.String(), "gmail-read-only") {
		t.Fatalf("owner-session options = %d %s, want action and exact display payload", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "session_id") || strings.Contains(response.Body.String(), "owner_id") || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("owner-session options leaked identity/token material or was cacheable: headers=%v body=%s", response.Header(), response.Body.String())
	}
}

func TestOwnerSessionStatusClearsInvalidCookieWithoutEchoingIt(t *testing.T) {
	fake := &fakeOwnerSessionWorkflow{resolveErr: ownerauth.ErrOwnerSessionRejected}
	handler := &Handler{ownerSessions: fake}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/owner-session/status", nil)
	request.AddCookie(&http.Cookie{Name: ownerSessionCookieName, Value: "invalid-bearer-token"})
	response := httptest.NewRecorder()
	handler.ownerSessionStatus(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"verified":false`) || strings.Contains(response.Body.String(), "invalid-bearer-token") {
		t.Fatalf("owner-session status = %d %s, want false with no bearer echo", response.Code, response.Body.String())
	}
	cleared, err := http.ParseSetCookie(response.Header().Get("Set-Cookie"))
	if err != nil || cleared == nil || cleared.MaxAge >= 0 || cleared.Path != "/api/v1" || !cleared.HttpOnly || !cleared.Secure || cleared.SameSite != http.SameSiteStrictMode {
		t.Fatalf("invalid session cookie was not safely cleared: cookie=%+v error=%v", cleared, err)
	}
}

func TestGmailOwnerResolverNeverAcceptsRendererIdentity(t *testing.T) {
	fake := &fakeOwnerSessionWorkflow{resolveErr: errors.New("unknown token")}
	handler := &Handler{ownerSessions: fake}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/gmail/account?owner_id=attacker&session_id=attacker", nil)
	request.Header.Set("X-BHG-Owner-ID", "attacker")
	if _, err := handler.ResolveGmailOwnerSession(context.Background(), request); err == nil {
		t.Fatal("ResolveGmailOwnerSession accepted renderer-supplied identity without a service cookie")
	}
	request.AddCookie(&http.Cookie{Name: ownerSessionCookieName, Value: "opaque-cookie-token"})
	if _, err := handler.ResolveGmailOwnerSession(context.Background(), request); err == nil {
		t.Fatal("ResolveGmailOwnerSession accepted an unresolved service cookie")
	}
}

func TestOwnerSessionCookieIsSecureHttpOnlyAndNarrowlyScoped(t *testing.T) {
	expires := time.Now().Add(5 * time.Minute).UTC()
	response := httptest.NewRecorder()
	setOwnerSessionCookie(response, strings.Repeat("s", 43), expires)
	cookie, err := http.ParseSetCookie(response.Header().Get("Set-Cookie"))
	if err != nil || cookie == nil {
		t.Fatalf("ParseSetCookie() = %v, %v", cookie, err)
	}
	if cookie.Name != ownerSessionCookieName || cookie.Path != "/api/v1" || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Domain != "" || cookie.Value != strings.Repeat("s", 43) {
		t.Fatalf("owner session cookie attributes = %+v; want host-only, API-scoped, secure, HttpOnly, Strict", cookie)
	}
}

func TestOwnerSessionRoutesUseBootstrapPolicy(t *testing.T) {
	want := map[string]bool{
		"GET /api/v1/owner-session/status":    false,
		"POST /api/v1/owner-session/options":  false,
		"POST /api/v1/owner-session/complete": false,
		"POST /api/v1/owner-session/revoke":   false,
	}
	for _, route := range (&Handler{}).apiRoutes() {
		if _, ok := want[route.pattern]; ok {
			want[route.pattern] = route.policy == apiRouteOwnerBootstrap
		}
	}
	for route, bootstrap := range want {
		if !bootstrap {
			t.Errorf("owner session route %q is missing or not protected by the owner-verification bootstrap policy", route)
		}
	}
}

var _ ownerSessionWorkflow = (*fakeOwnerSessionWorkflow)(nil)
var _ GmailOwnerSessionResolver = (*Handler)(nil)
