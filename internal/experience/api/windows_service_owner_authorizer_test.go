package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

type windowsServiceOwnerSessionResolverFake struct {
	status       ownerauth.Status
	statusErr    error
	resolveErr   error
	resolvedID   string
	resolveCalls int
}

func (f *windowsServiceOwnerSessionResolverFake) Status(context.Context) (ownerauth.Status, error) {
	return f.status, f.statusErr
}

func (f *windowsServiceOwnerSessionResolverFake) ResolveOwnerSession(_ context.Context, sessionID string) (ownerauth.OwnerSession, error) {
	f.resolveCalls++
	f.resolvedID = sessionID
	return ownerauth.OwnerSession{}, f.resolveErr
}

func TestWindowsServiceOwnerActionAuthorizerRequiresVerifiedPackageAndLiveSession(t *testing.T) {
	const packageFamily = "DarthCeltic.BHG_testpublisher"
	const sessionID = "service-created-session-id"

	tests := []struct {
		name       string
		peer       verifiedtransport.PackagedBrokerPipeClient
		cookie     string
		resolveErr error
		wantErr    bool
	}{
		{name: "missing verified peer", cookie: sessionID, wantErr: true},
		{name: "wrong package family", peer: verifiedtransport.PackagedBrokerPipeClient{PID: 4, PackageFamily: "Other.App_testpublisher"}, cookie: sessionID, wantErr: true},
		{name: "missing session", peer: verifiedtransport.PackagedBrokerPipeClient{PID: 4, PackageFamily: packageFamily}, wantErr: true},
		{name: "revoked session", peer: verifiedtransport.PackagedBrokerPipeClient{PID: 4, PackageFamily: packageFamily}, cookie: sessionID, resolveErr: ownerauth.ErrOwnerSessionRejected, wantErr: true},
		{name: "current session", peer: verifiedtransport.PackagedBrokerPipeClient{PID: 4, PackageFamily: packageFamily}, cookie: sessionID},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			resolver := &windowsServiceOwnerSessionResolverFake{resolveErr: test.resolveErr}
			authorizer := windowsServiceOwnerActionAuthorizer{ownerSessions: resolver, packageFamily: packageFamily}
			request := httptest.NewRequest("GET", "http://bhg.local/api/v1/continuity/items", nil)
			if test.cookie != "" {
				request.AddCookie(&http.Cookie{Name: ownerSessionCookieName, Value: test.cookie})
			}
			ctx := request.Context()
			if test.peer.PID != 0 {
				ctx = verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(ctx, test.peer)
			}
			err := authorizer.AuthorizeSensitiveAction(ctx, request.WithContext(ctx))
			if (err != nil) != test.wantErr {
				t.Fatalf("AuthorizeSensitiveAction(%s) error = %v, want error %t", test.name, err, test.wantErr)
			}
			if test.name == "current session" && (resolver.resolveCalls != 1 || resolver.resolvedID != sessionID) {
				t.Errorf("ResolveOwnerSession calls/id = %d/%q, want 1/%q", resolver.resolveCalls, resolver.resolvedID, sessionID)
			}
		})
	}
}

func TestWindowsServiceOwnerActionAuthorizerStatusRequiresEnrolledCredential(t *testing.T) {
	resolver := &windowsServiceOwnerSessionResolverFake{status: ownerauth.Status{Enrolled: true}}
	authorizer := windowsServiceOwnerActionAuthorizer{
		ownerSessions: resolver,
		packageFamily: "DarthCeltic.BHG_testpublisher",
	}
	status := authorizer.SecurityBoundaryStatus()
	if status.RuntimeMode != qualifiedWindowsBrokerRuntime || status.SameUserProcessIsolation != "qualified" ||
		status.OwnerVerification != "qualified" || !status.SensitiveAuthorizationAvailable || status.ProviderWritesEnabled {
		t.Fatalf("SecurityBoundaryStatus() = %+v, want qualified service identity and owner verification with provider writes disabled", status)
	}

	resolver.status = ownerauth.Status{}
	status = authorizer.SecurityBoundaryStatus()
	if status.OwnerVerification == "qualified" || status.SensitiveAuthorizationAvailable {
		t.Fatalf("SecurityBoundaryStatus() without enrolled credential = %+v, want owner verification unavailable", status)
	}
	resolver.statusErr = errors.New("synthetic status failure")
	status = authorizer.SecurityBoundaryStatus()
	if status.OwnerVerification == "qualified" || status.SensitiveAuthorizationAvailable {
		t.Fatalf("SecurityBoundaryStatus() with manager error = %+v, want fail-closed owner verification", status)
	}
}
