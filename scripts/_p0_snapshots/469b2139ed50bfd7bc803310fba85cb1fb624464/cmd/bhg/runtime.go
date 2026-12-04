package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/dream"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/ui"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

// Keep this service adapter's cookie name aligned with the private cookie
// contract used by api.Handler's owner-session endpoints.
const serviceOwnerSessionCookieName = "bhg_owner_session"

var errProtectedWorkflowUnavailable = errors.New("BHG protected workflows are unavailable")

// workbenchRuntime owns the application handler and every process-scoped
// resource it depends on. Keeping construction separate from transport lets
// the development listener and the Windows broker use the same real routes
// without accidentally changing the authorization mode.
type workbenchRuntime struct {
	handler             http.Handler
	api                 http.Handler
	ledger              *execution.Ledger
	ownerAuth           *ownerauth.Manager
	wakeCoordinator     *agentcontext.WakeCoordinator
	ledgerErr           error
	listenAddress       string
	qualification       *execution.PayPalSandboxQualification
	gmailServiceFactory gmailServiceFactory

	protectedWorkflows *protectedWorkflowComposition
	// syntheticPassportStore is the fixed synthetic Passport owner workflow used
	// by the ordinary packaged service while the protected store remains
	// unqualified. It never enables real personal data, Gmail, or PayPal.
	syntheticPassportStore privatepersonal.Store

	closeOnce sync.Once
	closeErr  error
}

// protectedWorkflowDependencies are supplied only by the service composition
// path. The owner ID must come from the same service-owned owner-auth manager
// that established the HttpOnly owner-session cookie.
type protectedWorkflowDependencies struct {
	PersonalStore         privatepersonal.Store
	OwnerID               string
	DesktopOAuthClientID  string
	Browser               gmail.BrowserOpener
	watchOutboxRepository outbox.Repository
}

type protectedWorkflowComposition struct {
	gmailClient              api.GmailService
	store                    privatepersonal.Store
	continuityRepository     agentcontext.ContinuityRepository
	ownerID                  string
	sessions                 *serviceGmailOwnerSessionResolver
	browser                  gmail.BrowserOpener
	paypalCredentialProvider *execution.PayPalSandboxVaultCredentialProvider
	paypalIdentity           *execution.PayPalSandboxIdentityLinker
	paypalScopeChecker       execution.PayPalSandboxScopeChecker
	paypalCallbackURL        string
}

// gmailServiceFactory keeps the packaged startup bound to gmail.NewClient
// while allowing deterministic in-process startup tests to supply a synthetic
// provider. The qualified-store gate remains in configureProtectedWorkflows
// and runs before this dependency is invoked.
type gmailServiceFactory func(gmail.Config) (api.GmailService, error)

func defaultGmailServiceFactory(config gmail.Config) (api.GmailService, error) {
	return gmail.NewClient(config)
}

// configureProtectedWorkflows wires the Gmail, Passport, and PayPal API
// contracts after the service has proved that its shared personal store is
// qualified for real-data use. On success the runtime owns the supplied store
// and closes it from Close. It is called during runtime construction, before
// the handler is exposed to a listener; on failure the caller retains it.
func (r *workbenchRuntime) configureProtectedWorkflows(ctx context.Context, dependencies protectedWorkflowDependencies) error {
	if r == nil || ctx == nil || r.api == nil || r.ownerAuth == nil {
		return errProtectedWorkflowUnavailable
	}
	if r.protectedWorkflows != nil {
		return errors.New("BHG protected workflows are already configured")
	}
	if nilProtectedDependency(dependencies.PersonalStore) ||
		dependencies.OwnerID == "" || strings.TrimSpace(dependencies.OwnerID) != dependencies.OwnerID ||
		strings.TrimSpace(dependencies.DesktopOAuthClientID) != dependencies.DesktopOAuthClientID {
		return errProtectedWorkflowUnavailable
	}
	if dependencies.DesktopOAuthClientID != "" && nilProtectedDependency(dependencies.Browser) {
		return errProtectedWorkflowUnavailable
	}
	serviceOwnerID, err := r.ownerAuth.OwnerID()
	if err != nil || serviceOwnerID != dependencies.OwnerID {
		return errProtectedWorkflowUnavailable
	}
	storeStatus, err := dependencies.PersonalStore.Status(ctx)
	if err != nil || storeStatus.Locked || !storeStatus.RealDataImportAllowed {
		return errProtectedWorkflowUnavailable
	}
	continuityRepository, err := privatepersonal.NewQualifiedContinuityRepositoryAdapter(ctx, dependencies.PersonalStore)
	if err != nil {
		return fmt.Errorf("configure qualified service-owned Continuity storage: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.qualification == nil {
		return errProtectedWorkflowUnavailable
	}
	paypalCallbackURL, err := execution.PayPalSandboxIdentityCallbackURL(r.listenAddress)
	if err != nil {
		return fmt.Errorf("configure the fixed BHG Sandbox callback for this service listener: %w", err)
	}
	paypalCredentials, err := execution.NewPayPalSandboxVaultCredentialProvider(
		dependencies.PersonalStore, dependencies.OwnerID, paypalCallbackURL,
	)
	if err != nil {
		return fmt.Errorf("configure service-owned PayPal Sandbox credential access: %w", err)
	}
	paypalIdentity, err := execution.NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
		r.ledger, dependencies.OwnerID, paypalCredentials, paypalCallbackURL,
	)
	if err != nil {
		return fmt.Errorf("configure service-owned PayPal Sandbox identity: %w", err)
	}
	paypalScopes := execution.PayPalSandboxScopeChecker{
		Ledger: r.ledger, OwnerID: dependencies.OwnerID,
		CredentialProvider: paypalCredentials, RedirectURI: paypalCallbackURL,
	}
	if err := r.qualification.ConfigureCredentialProvider(dependencies.OwnerID, paypalCredentials, paypalCallbackURL); err != nil {
		return fmt.Errorf("configure service-owned PayPal Sandbox qualification credentials: %w", err)
	}

	// The resolver reads only the service's HttpOnly session cookie and resolves
	// it through this runtime's owner-auth manager. Renderer-provided identity is
	// never accepted. Keeping validation on the same manager also makes session
	// expiry, revocation, close, and restart authoritative for Gmail operations.
	sessions := &serviceGmailOwnerSessionResolver{ownerAuth: r.ownerAuth}
	var client api.GmailService
	gmailUnavailableMessage := "Gmail is unconfigured on this BHG service. Add a valid public Google Desktop OAuth client ID before connecting an account; no mailbox data has been accessed."
	if dependencies.DesktopOAuthClientID != "" {
		factory := r.gmailServiceFactory
		if factory == nil {
			factory = defaultGmailServiceFactory
		}
		client, err = factory(gmail.Config{
			ClientID:      dependencies.DesktopOAuthClientID,
			Credentials:   dependencies.PersonalStore,
			Mailbox:       dependencies.PersonalStore,
			Browser:       dependencies.Browser,
			OwnerSessions: sessions,
		})
		if err != nil {
			return fmt.Errorf("configure protected Gmail API: %w", err)
		}
		if nilProtectedDependency(client) {
			return errors.New("configure protected Gmail API: client factory returned no service")
		}
		gmailUnavailableMessage = ""
	}
	watchOutboxRepository := dependencies.watchOutboxRepository
	if watchOutboxRepository == nil {
		watchOutboxRepository, err = privatepersonal.NewWatchOutboxRepository(dependencies.PersonalStore)
		if err != nil {
			return fmt.Errorf("configure protected reference-only Watch outbox: %w", err)
		}
	}
	watchOutbox, err := api.NewWatchOutboxConsumer(watchOutboxRepository, r.wakeCoordinator, r.ownerAuth)
	if err != nil {
		return fmt.Errorf("configure protected reference-only Watch wake consumer: %w", err)
	}
	watchOutboxConfigurer, ok := r.api.(interface {
		SetWatchOutboxConsumer(*api.WatchOutboxConsumer) error
	})
	if !ok {
		return errors.New("BHG API handler does not support protected Watch outbox composition")
	}
	composition := &protectedWorkflowComposition{
		gmailClient: client, store: dependencies.PersonalStore,
		ownerID: dependencies.OwnerID, sessions: sessions, browser: dependencies.Browser,
		paypalCredentialProvider: paypalCredentials, paypalIdentity: paypalIdentity,
		paypalScopeChecker: paypalScopes, paypalCallbackURL: paypalCallbackURL,
		continuityRepository: continuityRepository,
	}
	if err := api.ConfigurePayPalAPI(r.api, paypalScopes, paypalIdentity); err != nil {
		return fmt.Errorf("configure protected PayPal API: %w", err)
	}
	if client != nil {
		if err := api.ConfigureGmailAPI(r.api, client, sessions); err != nil {
			return fmt.Errorf("configure protected Gmail API: %w", err)
		}
	} else if err := api.ConfigureGmailUnavailable(r.api, sessions, gmailUnavailableMessage); err != nil {
		return fmt.Errorf("configure Gmail-unavailable status: %w", err)
	}
	if err := api.ConfigurePassportAPI(r.api, dependencies.PersonalStore, dependencies.OwnerID); err != nil {
		// The API helpers validate the same handler and dependencies before
		// mutation. This branch is defensive; service startup still fails closed.
		return fmt.Errorf("configure protected Passport API: %w", err)
	}
	if provider, ok := dependencies.PersonalStore.(privatepersonal.ProtectorTwinHistoryPersistenceProvider); ok {
		if repository, err := provider.ProtectorTwinHistoryPersistence(ctx); err == nil {
			if err := api.ConfigureProtectorTwinHistoryPersistence(r.api, repository, nil); err != nil {
				log.Printf("Protector Twin persistence candidate remains unavailable; no process-session history fallback is enabled")
			}
		} else {
			log.Printf("Protector Twin persistence candidate remains unavailable; no process-session history fallback is enabled")
		}
	}
	if err := api.ConfigureContinuityRepository(r.api, continuityRepository); err != nil {
		return fmt.Errorf("configure protected Continuity repository: %w", err)
	}
	if provider, ok := dependencies.PersonalStore.(privatepersonal.PaperlessReferenceWakeRepositoryProvider); ok {
		repository, err := provider.PaperlessReferenceWakeRepository()
		if err != nil {
			return fmt.Errorf("configure synthetic Paperless reference-wake checkpoint: %w", err)
		}
		if err := api.ConfigurePaperlessReferenceWakeRepository(r.api, repository); err != nil {
			return fmt.Errorf("attach synthetic Paperless reference-wake checkpoint: %w", err)
		}
	}
	if err := watchOutboxConfigurer.SetWatchOutboxConsumer(watchOutbox); err != nil {
		return fmt.Errorf("configure protected Watch outbox consumer: %w", err)
	}
	r.protectedWorkflows = composition
	return nil
}

// configureInteractiveServiceProtectedWorkflows is the real interactive-host
// composition path. It derives the owner identity from service state and uses
// the system browser opener. Default and unpackaged runtimes never call it.
func (r *workbenchRuntime) configureInteractiveServiceProtectedWorkflows(ctx context.Context, store privatepersonal.Store, desktopOAuthClientID string) error {
	return r.configureInteractiveServiceProtectedWorkflowsWithWatchOutboxRepository(ctx, store, desktopOAuthClientID, nil)
}

// configureInteractiveServiceProtectedWorkflowsWithWatchOutboxRepository is
// the synthetic composition seam used by tests. Product startup always leaves
// the repository unset so it is derived from the qualified private store.
func (r *workbenchRuntime) configureInteractiveServiceProtectedWorkflowsWithWatchOutboxRepository(
	ctx context.Context,
	store privatepersonal.Store,
	desktopOAuthClientID string,
	watchOutboxRepository outbox.Repository,
) error {
	if r == nil || r.ownerAuth == nil {
		return errProtectedWorkflowUnavailable
	}
	ownerID, err := r.ownerAuth.OwnerID()
	if err != nil {
		return errProtectedWorkflowUnavailable
	}
	return r.configureProtectedWorkflows(ctx, protectedWorkflowDependencies{
		PersonalStore: store, OwnerID: ownerID,
		DesktopOAuthClientID:  desktopOAuthClientID,
		Browser:               gmail.NewSystemBrowserOpener(),
		watchOutboxRepository: watchOutboxRepository,
	})
}

// configureSyntheticPassportRestartAcceptance keeps the ordinary installed
// service usable for one fixed, synthetic Passport action while the underlying
// SQLCipher store remains unqualified for real data. The verified package
// boundary and fresh owner action challenge remain mandatory; no general
// Continuity repository or external connector is mounted by this path.
func (r *workbenchRuntime) configureSyntheticPassportRestartAcceptance(ctx context.Context, store privatepersonal.Store, packageFamily string) error {
	if r == nil || ctx == nil || r.api == nil || r.ownerAuth == nil || nilProtectedDependency(store) ||
		r.syntheticPassportStore != nil || r.protectedWorkflows != nil || strings.TrimSpace(packageFamily) == "" || strings.TrimSpace(packageFamily) != packageFamily {
		return errors.New("BHG fixed synthetic Passport workflow is unavailable")
	}
	ownerID, err := r.ownerAuth.OwnerID()
	if err != nil || ownerID == "" {
		return errors.New("BHG service-owned owner identity is unavailable for the synthetic Passport workflow")
	}
	base, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(store)
	if err != nil {
		return fmt.Errorf("create synthetic-only Continuity adapter: %w", err)
	}
	repository, err := privatepersonal.NewSyntheticPassportRestartAcceptanceRepository(base)
	if err != nil {
		return fmt.Errorf("create fixed synthetic Passport repository: %w", err)
	}
	dreamRepository, err := privatepersonal.NewDreamProposalRepository(ctx, store)
	if err == nil {
		var dreamCycle *dream.Cycle
		dreamCycle, err = dream.NewCycleWithRepository(ctx, dreamRepository)
		if err == nil {
			err = api.ConfigureDreamCycle(r.api, dreamCycle)
		}
	}
	if err != nil {
		log.Printf("BHG Dream proposal review remains unavailable because its synthetic proposal store could not be opened")
		if unavailableErr := api.ConfigureDreamUnavailable(r.api); unavailableErr != nil {
			return fmt.Errorf("mark the unavailable Dream proposal store: %w", unavailableErr)
		}
	}
	if err := api.ConfigurePassportRestartAcceptance(r.api, repository, ownerID, packageFamily); err != nil {
		return fmt.Errorf("attach the package-bound synthetic Passport workflow: %w", err)
	}
	r.syntheticPassportStore = store
	return nil
}

func nilProtectedDependency(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}

type serviceGmailOwnerSessionResolver struct {
	ownerAuth *ownerauth.Manager
}

func (r *serviceGmailOwnerSessionResolver) ResolveGmailOwnerSession(ctx context.Context, request *http.Request) (gmail.OwnerSession, error) {
	if r == nil || r.ownerAuth == nil || ctx == nil || request == nil {
		return gmail.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	cookie, err := request.Cookie(serviceOwnerSessionCookieName)
	if err != nil || cookie.Value == "" {
		return gmail.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	session, err := r.ownerAuth.ResolveOwnerSession(ctx, cookie.Value)
	if err != nil || session.OwnerID() == "" || session.SessionID() == "" {
		return gmail.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	return gmail.OwnerSession{OwnerID: session.OwnerID(), SessionID: session.SessionID()}, nil
}

func (r *serviceGmailOwnerSessionResolver) ValidateOwnerSession(ctx context.Context, owner gmail.OwnerSession) error {
	if r == nil || r.ownerAuth == nil || ctx == nil || owner.OwnerID == "" || owner.SessionID == "" {
		return ownerauth.ErrOwnerSessionRejected
	}
	session, err := r.ownerAuth.ResolveOwnerSession(ctx, owner.SessionID)
	if err != nil || session.OwnerID() != owner.OwnerID {
		return ownerauth.ErrOwnerSessionRejected
	}
	return nil
}

func newWorkbenchRuntime(coreAddress string, uiOrigins ...string) (*workbenchRuntime, error) {
	return newWorkbenchRuntimeWithStorageRoot("", coreAddress, uiOrigins...)
}

// newWorkbenchRuntimeWithStorageRoot creates the shared API runtime. A
// non-empty storage root is reserved for a qualified Windows service process;
// unpackaged and ordinary development runtimes continue to use the user's
// synthetic execution ledger path.
func newWorkbenchRuntimeWithStorageRoot(storageRoot, coreAddress string, uiOrigins ...string) (*workbenchRuntime, error) {
	markerRoot := ""
	if storageRoot != "" {
		markerRoot = filepath.Join(filepath.Dir(storageRoot), "BHGProtectedServiceRuntime")
	}
	return newWorkbenchRuntimeWithStorageRoots(storageRoot, markerRoot, coreAddress, uiOrigins...)
}

func newWorkbenchRuntimeWithStorageRoots(storageRoot, markerRoot, coreAddress string, uiOrigins ...string) (*workbenchRuntime, error) {
	return newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
		storageRoot, markerRoot, coreAddress, defaultGmailServiceFactory, nil, uiOrigins...,
	)
}

// newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory is the private
// dependency-injection constructor for deterministic startup tests. Normal
// development, packaged, and Windows service callers use
// newWorkbenchRuntimeWithStorageRoots, which pins defaultGmailServiceFactory
// and the unqualified service authorizer.
func newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
	storageRoot, markerRoot, coreAddress string,
	factory gmailServiceFactory,
	testOwnerActionAuthorizer api.SensitiveOwnerActionAuthorizer,
	uiOrigins ...string,
) (*workbenchRuntime, error) {
	if factory == nil {
		return nil, errors.New("BHG runtime requires a Gmail service factory")
	}
	if testOwnerActionAuthorizer != nil && storageRoot == "" {
		return nil, errors.New("synthetic owner-action test authorizer requires the service runtime")
	}
	evidenceStore := evidence.NewStore()
	wakeCoordinator := agentcontext.NewWakeCoordinator()
	modelGrants := authority.NewLocalModelGrantStore()
	localModels := learning.NewOllama()
	var ledger *execution.Ledger
	var ledgerErr error
	if storageRoot == "" {
		ledger, ledgerErr = openExecutionLedger()
	} else {
		ledger, ledgerErr = openExecutionLedgerAt(storageRoot, markerRoot)
	}

	closeLedgerOnError := true
	defer func() {
		if closeLedgerOnError && ledger != nil {
			_ = ledger.Close()
		}
	}()
	var ownerAuth *ownerauth.Manager
	closeOwnerAuthOnError := true
	defer func() {
		if closeOwnerAuthOnError && ownerAuth != nil {
			_ = ownerAuth.Close()
		}
	}()
	if storageRoot != "" {
		var err error
		ownerAuth, err = ownerauth.Open(filepath.Join(storageRoot, "owner-auth.db"), "bhg.local", "https://bhg.local")
		if err != nil {
			return nil, fmt.Errorf("open service-owned BHG owner-verification store: %w", err)
		}
	}

	qualificationRoot := filepath.Join(storageRoot, "paypal-sandbox-qualification")
	if storageRoot == "" {
		var err error
		qualificationRoot, err = payPalQualificationRoot()
		if err != nil {
			return nil, fmt.Errorf("resolve PayPal Sandbox qualification receipt root: %w", err)
		}
	}
	qualification := execution.NewPayPalSandboxQualification(ledger, qualificationRoot, api.WorkbenchAPIContractVersion)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ledgerStatus, err := executionLedgerHealthStatus(r.Context(), ledger, ledgerErr)
		if err != nil {
			log.Printf("execution ledger health check failed: %v", err)
		}
		healthHandler(w, r, ledgerStatus)
	})
	var apiHandler http.Handler
	var err error
	if storageRoot == "" {
		apiHandler, err = api.NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualification(
			evidenceStore,
			wakeCoordinator,
			modelGrants,
			localModels,
			execution.PayPalSandboxScopeChecker{Ledger: ledger},
			ledger,
			execution.NewPayPalSandboxIdentityLinker(ledger),
			qualification,
			scrollresearch.NewFromEnvironment("http://"+coreAddress),
			coreAddress,
			uiOrigins...,
		)
	} else {
		apiHandler, err = api.NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerification(
			evidenceStore,
			wakeCoordinator,
			modelGrants,
			localModels,
			execution.PayPalSandboxScopeChecker{Ledger: ledger},
			ledger,
			execution.NewPayPalSandboxIdentityLinker(ledger),
			qualification,
			scrollresearch.NewFromEnvironment("http://"+coreAddress),
			serviceOwnerAuthorizer(testOwnerActionAuthorizer),
			ownerAuth,
			coreAddress,
			uiOrigins...,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("create BHG API handler: %w", err)
	}
	closeOwnerAuthOnError = false
	mux.Handle("/api/", apiHandler)
	mux.Handle("/", ui.Handler())

	closeLedgerOnError = false
	return &workbenchRuntime{
		handler:             mux,
		api:                 apiHandler,
		ledger:              ledger,
		ownerAuth:           ownerAuth,
		wakeCoordinator:     wakeCoordinator,
		ledgerErr:           ledgerErr,
		listenAddress:       coreAddress,
		qualification:       qualification,
		gmailServiceFactory: factory,
	}, nil
}

func serviceOwnerAuthorizer(testAuthorizer api.SensitiveOwnerActionAuthorizer) api.SensitiveOwnerActionAuthorizer {
	if testAuthorizer != nil {
		return testAuthorizer
	}
	return api.NewUnqualifiedWindowsServiceOwnerActionAuthorizer()
}

func (r *workbenchRuntime) Close() error {
	if r == nil {
		return nil
	}
	r.closeOnce.Do(func() {
		if closer, ok := r.api.(interface{ Close() }); ok {
			closer.Close()
		}
		if r.protectedWorkflows != nil && r.protectedWorkflows.store != nil {
			if err := r.protectedWorkflows.store.Close(); err != nil {
				r.closeErr = err
			}
		}
		if r.syntheticPassportStore != nil {
			if err := r.syntheticPassportStore.Close(); err != nil {
				if r.closeErr == nil {
					r.closeErr = err
				} else {
					r.closeErr = errors.Join(r.closeErr, err)
				}
			}
		}
		if r.ownerAuth != nil {
			if err := r.ownerAuth.Close(); err != nil {
				if r.closeErr == nil {
					r.closeErr = err
				} else {
					r.closeErr = errors.Join(r.closeErr, err)
				}
			}
		}
		if r.ledger != nil {
			if err := r.ledger.Close(); err != nil {
				if r.closeErr == nil {
					r.closeErr = err
				} else {
					r.closeErr = errors.Join(r.closeErr, err)
				}
			}
		}
	})
	if r.closeErr != nil {
		return fmt.Errorf("close BHG runtime: %w", r.closeErr)
	}
	return nil
}
