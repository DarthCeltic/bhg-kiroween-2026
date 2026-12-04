package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/googlecalendar"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

var (
	_ api.GmailService              = (*gmail.Client)(nil)
	_ api.GmailOwnerSessionResolver = (*serviceGmailOwnerSessionResolver)(nil)
	_ gmail.OwnerSessionValidator   = (*serviceGmailOwnerSessionResolver)(nil)
	_ api.PassportPersonalStore     = (privatepersonal.Store)(nil)
)

func isZeroPayPalSandboxScopeChecker(checker execution.PayPalSandboxScopeChecker) bool {
	return reflect.ValueOf(checker).IsZero()
}

type compositionStore struct {
	privatepersonal.Store
	status      privatepersonal.Status
	statusErr   error
	statusCalls int
	closeCalls  int
}

func (s *compositionStore) Status(context.Context) (privatepersonal.Status, error) {
	s.statusCalls++
	return s.status, s.statusErr
}

func (s *compositionStore) Close() error {
	s.closeCalls++
	return nil
}

type compositionBrowser struct {
	openCalls int
}

type compositionRoundTripper struct {
	calls int
}

func (transport *compositionRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	transport.calls++
	return nil, errors.New("synthetic composition transport must not be called")
}

type compositionWatchOutboxRepository struct{}

func (compositionWatchOutboxRepository) Enqueue(context.Context, outbox.Event) (outbox.Event, bool, error) {
	return outbox.Event{}, false, outbox.ErrRepositoryUnavailable
}

func (compositionWatchOutboxRepository) Pending(context.Context, int) ([]outbox.Event, error) {
	return nil, outbox.ErrRepositoryUnavailable
}

func (compositionWatchOutboxRepository) MarkDelivered(context.Context, string, string, outbox.WakeDelivery, time.Time) (outbox.Event, error) {
	return outbox.Event{}, outbox.ErrRepositoryUnavailable
}

// Test composition only needs a contract implementation so runtime setup can
// reach later dependency assertions. Product startup still derives the real
// repository and grant store from the SQLCipher-managed protected store.
func (compositionWatchOutboxRepository) CreateWatchWakeGrant(context.Context, outbox.WatchWakeGrant) error {
	return outbox.ErrRepositoryUnavailable
}

func (compositionWatchOutboxRepository) WithActiveWatchWakeGrant(context.Context, string, string, string, string, time.Time, func() error) error {
	return outbox.ErrGrantNotFound
}

func (compositionWatchOutboxRepository) RevokeWatchWakeGrant(context.Context, string, string) error {
	return outbox.ErrGrantNotFound
}

var _ outbox.WatchWakeGrantStore = compositionWatchOutboxRepository{}

func (b *compositionBrowser) OpenURL(context.Context, string) error {
	b.openCalls++
	return nil
}

func newProtectedCompositionRuntime(t *testing.T) *workbenchRuntime {
	t.Helper()
	root := t.TempDir()
	storageRoot := filepath.Join(root, "service")
	markerRoot := filepath.Join(root, "runtime")
	for _, path := range []string{storageRoot, markerRoot} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("create test runtime directory: %v", err)
		}
	}
	runtime, err := newWorkbenchRuntimeWithStorageRoots(storageRoot, markerRoot, "127.0.0.1:8787", "http://localhost:8787")
	if err != nil {
		t.Fatalf("create service runtime: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close service runtime: %v", err)
		}
	})
	return runtime
}

func qualifiedCompositionStore() *compositionStore {
	return &compositionStore{status: privatepersonal.Status{
		State: "synthetic-test-contract-only", Locked: false, RealDataImportAllowed: true,
	}}
}

func compositionDependencies(t *testing.T, runtime *workbenchRuntime, store privatepersonal.Store, browser gmail.BrowserOpener) protectedWorkflowDependencies {
	t.Helper()
	ownerID, err := runtime.ownerAuth.OwnerID()
	if err != nil {
		t.Fatalf("derive service owner ID: %v", err)
	}
	return protectedWorkflowDependencies{
		PersonalStore: store, OwnerID: ownerID,
		DesktopOAuthClientID:  "synthetic-desktop.apps.googleusercontent.com",
		Browser:               browser,
		CalendarBrowser:       browser,
		watchOutboxRepository: compositionWatchOutboxRepository{},
	}
}

func TestProtectedWorkflowCompositionRejectsInvalidDependenciesWithoutRegistration(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*protectedWorkflowDependencies)
		store  *compositionStore
	}{
		{name: "nil store", store: qualifiedCompositionStore(), mutate: func(d *protectedWorkflowDependencies) { d.PersonalStore = nil }},
		{name: "unqualified store", store: &compositionStore{status: privatepersonal.Status{State: "synthetic-only-unqualified"}}},
		{name: "locked store", store: &compositionStore{status: privatepersonal.Status{Locked: true, RealDataImportAllowed: true}}},
		{name: "store status error", store: &compositionStore{statusErr: errors.New("synthetic status failure")}},
		{name: "missing owner", store: qualifiedCompositionStore(), mutate: func(d *protectedWorkflowDependencies) { d.OwnerID = "" }},
		{name: "owner mismatch", store: qualifiedCompositionStore(), mutate: func(d *protectedWorkflowDependencies) { d.OwnerID = "bhg-owner:wrong" }},
		{name: "invalid client ID", store: qualifiedCompositionStore(), mutate: func(d *protectedWorkflowDependencies) { d.DesktopOAuthClientID = " client-id " }},
		{name: "missing browser", store: qualifiedCompositionStore(), mutate: func(d *protectedWorkflowDependencies) { d.Browser = nil }},
		{name: "typed nil store", store: qualifiedCompositionStore(), mutate: func(d *protectedWorkflowDependencies) { var nilStore *compositionStore; d.PersonalStore = nilStore }},
		{name: "typed nil browser", store: qualifiedCompositionStore(), mutate: func(d *protectedWorkflowDependencies) { var nilBrowser *compositionBrowser; d.Browser = nilBrowser }},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runtime := newProtectedCompositionRuntime(t)
			browser := &compositionBrowser{}
			dependencies := compositionDependencies(t, runtime, test.store, browser)
			if test.mutate != nil {
				test.mutate(&dependencies)
			}
			if err := runtime.configureProtectedWorkflows(context.Background(), dependencies); err == nil {
				t.Fatal("configureProtectedWorkflows() succeeded with an invalid dependency")
			}
			if runtime.protectedWorkflows != nil {
				t.Fatal("invalid protected workflow dependencies registered a partial composition")
			}
			if test.store.statusCalls > 3 {
				t.Fatalf("store Status() calls = %d, want at most three startup qualification checks", test.store.statusCalls)
			}
			if browser.openCalls != 0 {
				t.Fatalf("browser OpenURL() calls = %d, want no browser launch during configuration", browser.openCalls)
			}
			assertProtectedEndpointsUnavailable(t, runtime.api)
		})
	}
}

func TestProtectedWorkflowCompositionKeepsPassportAvailableWhenGmailIsUnconfigured(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	store := qualifiedCompositionStore()
	dependencies := compositionDependencies(t, runtime, store, &compositionBrowser{})
	dependencies.DesktopOAuthClientID = ""
	dependencies.Browser = nil
	if err := runtime.configureProtectedWorkflows(context.Background(), dependencies); err != nil {
		t.Fatalf("configure protected local workflows without optional Gmail setup: %v", err)
	}
	composition := runtime.protectedWorkflows
	if composition == nil || composition.store != store || composition.continuityRepository == nil {
		t.Fatal("missing Google OAuth setup prevented the qualified-store local workflow composition")
	}
	if composition.paypalCredentialProvider != nil || composition.paypalIdentity != nil || !isZeroPayPalSandboxScopeChecker(composition.paypalScopeChecker) || composition.paypalCallbackURL != "" {
		t.Fatal("PayPal routes were composed without the protected LocalService credential slot")
	}
	if composition.gmailClient != nil {
		t.Fatal("Gmail client was created without a configured public client ID")
	}
	accountResponse := runtimeRequest(runtime.api, http.MethodGet, "/api/v1/gmail/account")
	if accountResponse.Code != http.StatusConflict || !strings.Contains(accountResponse.Body.String(), "same-user process isolation") {
		t.Fatalf("Gmail account without qualified owner boundary = %d %s, want fail-closed denial", accountResponse.Code, accountResponse.Body.String())
	}
	// The service owner resolver exists for Passport, but this request has no
	// verified session; optional Gmail setup must not weaken that boundary.
	assertProtectedEndpointsUnavailable(t, runtime.api)
	boundaryResponse := runtimeRequest(runtime.api, http.MethodGet, "/api/v1/security-boundary")
	var boundary api.SecurityBoundaryStatus
	if err := json.Unmarshal(boundaryResponse.Body.Bytes(), &boundary); err != nil {
		t.Fatalf("decode service security boundary: %v", err)
	}
	if boundary.SensitiveAuthorizationAvailable || boundary.ProviderWritesEnabled {
		t.Fatalf("optional Gmail setup changed the protected authorization boundary: %+v", boundary)
	}
}

func TestProtectedWorkflowCompositionRegistersGmailAndPassportContracts(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	store := qualifiedCompositionStore()
	browser := &compositionBrowser{}
	dependencies := compositionDependencies(t, runtime, store, browser)
	if err := runtime.configureProtectedWorkflows(context.Background(), dependencies); err != nil {
		t.Fatalf("configure protected workflows: %v", err)
	}
	composition := runtime.protectedWorkflows
	if composition == nil || composition.gmailClient == nil || composition.sessions == nil || composition.continuityRepository == nil {
		t.Fatal("successful configuration did not retain the real Gmail client, trusted session resolver, and qualified Continuity repository")
	}
	if composition.paypalCredentialProvider != nil || composition.paypalIdentity != nil || !isZeroPayPalSandboxScopeChecker(composition.paypalScopeChecker) || composition.paypalCallbackURL != "" {
		t.Fatal("PayPal adapters were composed without an opened protected LocalService credential slot")
	}
	if composition.store != store || composition.ownerID != dependencies.OwnerID || composition.browser != browser {
		t.Fatal("Gmail and Passport composition did not preserve the exact shared store, service owner, and browser dependencies")
	}
	if composition.sessions.ownerAuth != runtime.ownerAuth {
		t.Fatal("Gmail resolver is not bound to the runtime owner-auth manager")
	}
	watchOutboxConfigurer, ok := runtime.api.(interface {
		SetWatchOutboxConsumer(*api.WatchOutboxConsumer) error
	})
	if !ok {
		t.Fatal("service API does not expose its protected Watch outbox composition seam")
	}
	replacement, err := api.NewWatchOutboxConsumer(compositionWatchOutboxRepository{}, runtime.wakeCoordinator, runtime.ownerAuth)
	if err != nil {
		t.Fatalf("construct second synthetic Watch consumer: %v", err)
	}
	if err := watchOutboxConfigurer.SetWatchOutboxConsumer(replacement); !errors.Is(err, api.ErrWatchOutboxAlreadyConfigured) {
		t.Fatalf("replace the service Watch outbox consumer = %v, want already-configured rejection", err)
	}
	if store.statusCalls != 3 {
		t.Fatalf("store Status() calls = %d, want three startup qualification checks", store.statusCalls)
	}
	if browser.openCalls != 0 {
		t.Fatal("composition opened the browser before an owner-initiated OAuth request")
	}
	if err := runtime.configureProtectedWorkflows(context.Background(), dependencies); err == nil {
		t.Fatal("second configuration succeeded; expected duplicate registration to fail")
	}
	// The adapter and resolver satisfy the real consumer contracts, but the
	// service authorizer remains unqualified. Composition therefore must not
	// open protected reads even when synthetic test dependencies say ready.
	boundaryResponse := runtimeRequest(runtime.api, http.MethodGet, "/api/v1/security-boundary")
	if boundaryResponse.Code != http.StatusOK {
		t.Fatalf("security boundary status = %d %s", boundaryResponse.Code, boundaryResponse.Body.String())
	}
	var boundary api.SecurityBoundaryStatus
	if err := json.Unmarshal(boundaryResponse.Body.Bytes(), &boundary); err != nil {
		t.Fatalf("decode security boundary: %v", err)
	}
	if boundary.SensitiveAuthorizationAvailable || boundary.ProviderWritesEnabled {
		t.Fatalf("service gate opened after dependency composition: %+v", boundary)
	}
	assertProtectedEndpointsUnavailable(t, runtime.api)
	if err := runtime.Close(); err != nil {
		t.Fatalf("close composed runtime: %v", err)
	}
	if store.closeCalls != 1 {
		t.Fatalf("composed store Close() calls = %d, want one runtime-owned close", store.closeCalls)
	}
}

func TestProtectedWorkflowCompositionRequiresStoreBackedWatchOutbox(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	store := qualifiedCompositionStore()
	browser := &compositionBrowser{}
	dependencies := compositionDependencies(t, runtime, store, browser)
	dependencies.watchOutboxRepository = nil
	if err := runtime.configureProtectedWorkflows(context.Background(), dependencies); err == nil {
		t.Fatal("configure protected workflows without the exact privatepersonal Watch outbox repository succeeded")
	}
	if runtime.protectedWorkflows != nil {
		t.Fatal("failed Watch repository composition registered a partial protected workflow")
	}
	assertProtectedEndpointsUnavailable(t, runtime.api)
}

func TestInteractiveServiceCompositionDefersProviderBrowserLaunchToBroker(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	store := qualifiedCompositionStore()
	if err := runtime.configureInteractiveServiceProtectedWorkflowsWithWatchOutboxRepository(
		context.Background(), store, "synthetic-desktop.apps.googleusercontent.com", compositionWatchOutboxRepository{},
	); err != nil {
		t.Fatalf("configure interactive service workflows: %v", err)
	}
	if runtime.protectedWorkflows == nil || runtime.protectedWorkflows.browser == nil || runtime.protectedWorkflows.calendarBrowser == nil {
		t.Fatal("interactive service composition did not wire both provider-specific brokered openers")
	}
	if runtime.paypalCredentialStore != nil || runtime.protectedWorkflows.paypalIdentity != nil ||
		runtime.protectedWorkflows.paypalCredentialProvider != nil || !isZeroPayPalSandboxScopeChecker(runtime.protectedWorkflows.paypalScopeChecker) {
		t.Fatal("interactive service composition exposed PayPal without the protected LocalService credential slot")
	}
	if _, ok := runtime.protectedWorkflows.browser.(gmail.BrokeredAuthorizationURLHandoff); !ok {
		t.Fatalf("interactive service BrowserOpener type = %s, want a Gmail brokered handoff", reflect.TypeOf(runtime.protectedWorkflows.browser))
	}
	if _, ok := runtime.protectedWorkflows.calendarBrowser.(googlecalendar.BrokeredAuthorizationURLHandoff); !ok {
		t.Fatalf("interactive service CalendarBrowser type = %s, want a Google Calendar brokered handoff", reflect.TypeOf(runtime.protectedWorkflows.calendarBrowser))
	}
	if store.statusCalls != 3 {
		t.Fatalf("store Status() calls = %d, want three startup qualification checks", store.statusCalls)
	}
}

func TestInteractiveServiceCompositionUsesInertProviderSpecificLaunchersWithoutGoogleCalls(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	store := qualifiedCompositionStore()
	gmailBrowser := &compositionBrowser{}
	calendarBrowser := &compositionBrowser{}
	transport := &compositionRoundTripper{}
	runtime.googleCalendarServiceFactory = func(config googlecalendar.Config) (api.GoogleCalendarService, error) {
		config.HTTPTransport = transport
		return googlecalendar.NewClient(config)
	}
	if err := runtime.configureInteractiveServiceProtectedWorkflowsWithBrowserOpeners(
		context.Background(), store, "synthetic-desktop.apps.googleusercontent.com",
		gmailBrowser, calendarBrowser, compositionWatchOutboxRepository{},
	); err != nil {
		t.Fatalf("configure service workflows with inert provider launchers: %v", err)
	}
	if runtime.protectedWorkflows == nil || runtime.protectedWorkflows.gmailClient == nil ||
		runtime.protectedWorkflows.googleCalendarClient == nil ||
		runtime.protectedWorkflows.browser != gmailBrowser || runtime.protectedWorkflows.calendarBrowser != calendarBrowser {
		t.Fatal("interactive composition did not bind each connector to its own inert browser launcher")
	}
	if gmailBrowser.openCalls != 0 || calendarBrowser.openCalls != 0 || transport.calls != 0 {
		t.Fatalf("composition performed external interaction: Gmail launches=%d Calendar launches=%d Google HTTP calls=%d; want zero", gmailBrowser.openCalls, calendarBrowser.openCalls, transport.calls)
	}
}

func TestUnpackagedProtectedWorkflowCompositionRemainsDisabled(t *testing.T) {
	runtime := &workbenchRuntime{api: http.NotFoundHandler()}
	store := qualifiedCompositionStore()
	dependencies := protectedWorkflowDependencies{
		PersonalStore: store, OwnerID: "bhg-owner:test",
		DesktopOAuthClientID: "synthetic-desktop.apps.googleusercontent.com",
		Browser:              &compositionBrowser{},
	}
	if err := runtime.configureProtectedWorkflows(context.Background(), dependencies); err == nil {
		t.Fatal("unpackaged runtime without service owner authentication configured protected workflows")
	}
	if runtime.protectedWorkflows != nil || store.statusCalls != 0 {
		t.Fatal("unpackaged runtime touched the store or registered protected workflows")
	}
}

func TestPayPalCallbackURLUsesExplicitListenerInsteadOfInheritedEnvironment(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:59999")
	got, err := execution.PayPalSandboxIdentityCallbackURL("127.0.0.1:8787")
	if err != nil {
		t.Fatalf("derive PayPal Sandbox callback from explicit service listener: %v", err)
	}
	want := "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity/callback"
	if got != want {
		t.Fatalf("PayPal callback = %q, want explicit service listener callback %q", got, want)
	}
}

func TestServiceGmailResolverAcceptsOnlyManagerSessionsFromCookie(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	resolver := &serviceGmailOwnerSessionResolver{ownerAuth: runtime.ownerAuth}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/gmail/account?owner_id=attacker&session_id=attacker", nil)
	if _, err := resolver.ResolveGmailOwnerSession(context.Background(), request); !errors.Is(err, ownerauth.ErrOwnerSessionRejected) {
		t.Fatalf("resolver accepted renderer query identity: %v", err)
	}
	request.AddCookie(&http.Cookie{Name: serviceOwnerSessionCookieName, Value: "not-a-manager-session"})
	if _, err := resolver.ResolveGmailOwnerSession(context.Background(), request); !errors.Is(err, ownerauth.ErrOwnerSessionRejected) {
		t.Fatalf("resolver accepted an unresolved cookie: %v", err)
	}
	if err := resolver.ValidateOwnerSession(context.Background(), gmail.OwnerSession{OwnerID: "bhg-owner:attacker", SessionID: "attacker"}); !errors.Is(err, ownerauth.ErrOwnerSessionRejected) {
		t.Fatalf("resolver accepted a caller-built owner session: %v", err)
	}
}

func assertProtectedEndpointsUnavailable(t *testing.T, handler http.Handler) {
	t.Helper()
	for _, path := range []string{"/api/v1/gmail/account", "/api/v1/passport/data/status", "/api/v1/continuity/items"} {
		response := runtimeRequest(handler, http.MethodGet, path)
		if response.Code != http.StatusConflict {
			t.Errorf("GET %s status = %d, want 409 while service authorization is unqualified: %s", path, response.Code, response.Body.String())
		}
	}
}

func runtimeRequest(handler http.Handler, method, path string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, nil)
	request.Host = "127.0.0.1:8787"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
