package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

const bhgPackageFamilyPrefix = "DarthCeltic.BHG_"

type windowsServiceOwnerSessionManager interface {
	Status(context.Context) (ownerauth.Status, error)
	ResolveOwnerSession(context.Context, string) (ownerauth.OwnerSession, error)
}

type windowsServiceOwnerActionAuthorizer struct {
	ownerSessions windowsServiceOwnerSessionManager
	packageFamily string
}

// ConfigureWindowsServiceOwnerActionAuthorizer connects the protected service
// API to its service-owned WebAuthn manager and the package identity supplied
// to the Windows named-pipe listener. Development handlers stay unqualified.
func ConfigureWindowsServiceOwnerActionAuthorizer(candidate http.Handler, ownerAuth *ownerauth.Manager, packageFamily string) error {
	if ownerAuth == nil || strings.TrimSpace(packageFamily) != packageFamily || !strings.HasPrefix(strings.ToLower(packageFamily), strings.ToLower(bhgPackageFamilyPrefix)) {
		return errors.New("a service-owned BHG owner manager and package family are required")
	}
	closeable, ok := candidate.(*closeableHandler)
	if !ok || closeable.api == nil {
		return errors.New("owner authorization requires the service-owned BHG API handler")
	}
	if closeable.api.ownerVerification != ownerAuth || closeable.api.ownerSessions != ownerAuth {
		return errors.New("BHG owner authorization must use the API handler's service-owned WebAuthn manager")
	}
	if _, ok := closeable.api.ownerActionAuthorizer.(unqualifiedWindowsServiceOwnerActionAuthorizer); !ok {
		return errors.New("BHG owner authorization is already configured or was replaced")
	}
	closeable.api.ownerActionAuthorizer = windowsServiceOwnerActionAuthorizer{
		ownerSessions: ownerAuth,
		packageFamily: packageFamily,
	}
	return nil
}

func (a windowsServiceOwnerActionAuthorizer) SecurityBoundaryStatus() SecurityBoundaryStatus {
	status := SecurityBoundaryStatus{
		RuntimeMode:                     qualifiedWindowsBrokerRuntime,
		SameUserProcessIsolation:        "qualified",
		OwnerVerification:               "not_qualified",
		SensitiveAuthorizationAvailable: false,
		ProviderWritesEnabled:           false,
		Disclosure:                      "The Windows service accepts only the configured BHG package through its verified named pipe. Enroll an owner authenticator and complete a fresh service-owned owner sign-in to use protected actions; exact provider actions still require their own approval and execution checks.",
	}
	if a.ownerSessions == nil || a.packageFamily == "" {
		status.RuntimeMode = "windows-separate-service-unqualified"
		status.SameUserProcessIsolation = "not_qualified"
		status.Disclosure = "The protected Windows owner boundary is not configured; sensitive reads, mutations, and provider actions remain unavailable."
		return status
	}
	ownerStatus, err := a.ownerSessions.Status(context.Background())
	if err != nil || !ownerStatus.Enrolled {
		return status
	}
	status.OwnerVerification = "qualified"
	status.SensitiveAuthorizationAvailable = true
	status.Disclosure = "The packaged BHG broker is authenticated by the Windows service pipe and a service-owned WebAuthn credential is enrolled. Each protected API request also requires a live owner session; exact provider actions require a separate fresh action challenge and execution qualification."
	return status
}

func (a windowsServiceOwnerActionAuthorizer) AuthorizeSensitiveAction(ctx context.Context, request *http.Request) error {
	if ctx == nil || request == nil || a.ownerSessions == nil || a.packageFamily == "" {
		return errors.New("protected Windows owner authorization is unavailable")
	}
	peer, ok := verifiedtransport.PackagedBrokerPipeClientFromContext(ctx)
	if !ok || !strings.EqualFold(peer.PackageFamily, a.packageFamily) {
		return errors.New("request did not arrive from the configured verified BHG package")
	}
	cookie, err := request.Cookie(ownerSessionCookieName)
	if err != nil || cookie.Value == "" {
		return errors.New("a current service-owned owner session is required")
	}
	if _, err := a.ownerSessions.ResolveOwnerSession(ctx, cookie.Value); err != nil {
		return errors.New("the service-owned owner session is invalid, expired, or revoked")
	}
	return nil
}
