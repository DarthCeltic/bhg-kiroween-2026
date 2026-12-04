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
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/googlecalendar"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/dream"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/ui"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/paypalcredentialstore"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/internal/watch"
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
	handler                      http.Handler
	api                          http.Handler
	ledger                       *execution.Ledger
	ownerAuth                    *ownerauth.Manager
	wakeCoordinator              *agentcontext.WakeCoordinator
	ledgerErr                    error
	listenAddress                string
	uiOrigins                    []string
	qualification                *execution.PayPalSandboxQualification
	gmailServiceFactory          gmailServiceFactory
	googleCalendarServiceFactory func(googlecalendar.Config) (api.GoogleCalendarService, error)

	protectedWorkflows *protectedWorkflowComposition
	// syntheticPassportStore is the fixed synthetic Passport owner workflow used
	// by the ordinary packaged service while the protected store remains
	// unqualified. It never enables real personal data, Gmail, or PayPal.
	syntheticPassportStore privatepersonal.Store
	paypalCredentialStore  *paypalcredentialstore.Store

	closeOnce sync.Once
	closeErr  error
}

// protectedWorkflowDependencies are supplied only by the service composition
// path. The owner ID must come from the same service-owned owner-auth manager
// that established the HttpOnly owner-session cookie.
type protectedWorkflowDependencies struct {
	PersonalStore privatepersonal.Store
	// PortableRecoveryOwner is optional and must come from a product opener
	// that already has independent freshness and exact owner-approval
	// authorities. Ordinary service startup leaves it unset.
	PortableRecoveryOwner privatepersonal.PortableRecoveryOwner
	OwnerID               string
	DesktopOAuthClientID  string
	Browser               gmail.BrowserOpener
	CalendarBrowser       googlecalendar.BrowserOpener
	watchOutboxRepository outbox.Repository
}

type protectedWorkflowComposition struct {
	gmailClient               api.GmailService
	googleCalendarClient      api.GoogleCalendarService
	gmailAuthorizationURLs    gmailAuthorizationURLSource
	calendarAuthorizationURLs googleCalendarAuthorizationURLSource
	store                     privatepersonal.Store
	continuityRepository      agentcontext.ContinuityRepository
	ownerID                   string
	sessions                  *serviceGmailOwnerSessionResolver
	gmailOAuthSessions        api.GmailOwnerSessionResolver
	calendarOAuthSessions     api.GoogleCalendarOwnerSessionResolver
	browser                   gmail.BrowserOpener
	calendarBrowser           googlecalendar.BrowserOpener
	paypalCredentialProvider  *execution.PayPalSandboxVaultCredentialProvider
	paypalIdentity            *execution.PayPalSandboxIdentityLinker
	paypalScopeChecker        execution.PayPalSandboxScopeChecker
	paypalCallbackURL         string
}

type gmailAuthorizationURLSource interface {
	TakeAuthorizationURLForBroker(context.Context, gmail.OwnerSession, string) (string, error)
	AcknowledgeAuthorizationURLBrokerLaunch(context.Context, gmail.OwnerSession, string) error
	RejectAuthorizationURLBrokerLaunch(context.Context, gmail.OwnerSession, string) error
}

type googleCalendarAuthorizationURLSource interface {
	TakeAuthorizationURLForBroker(context.Context, googlecalendar.OwnerSession, string) (string, error)
	AcknowledgeAuthorizationURLBrokerLaunch(context.Context, googlecalendar.OwnerSession, string) error
	RejectAuthorizationURLBrokerLaunch(context.Context, googlecalendar.OwnerSession, string) error
}

type payPalRuntimeAdapters struct {
	credentials *execution.PayPalSandboxVaultCredentialProvider
	identity    *execution.PayPalSandboxIdentityLinker
	scopes      execution.PayPalSandboxScopeChecker
	slot        *execution.PayPalSandboxCredentialSlot
	callbackURL string
}

// gmailServiceFactory keeps the packaged startup bound to gmail.NewClient
// while allowing deterministic in-process startup tests to supply a synthetic
// provider. The qualified-store gate remains in configureProtectedWorkflows
// and runs before this dependency is invoked.
type gmailServiceFactory func(gmail.Config) (api.GmailService, error)

type executionLedgerOpener func(storageRoot, markerRoot string) (*execution.Ledger, error)

func defaultGmailServiceFactory(config gmail.Config) (api.GmailService, error) {
	return gmail.NewClient(config)
}

// configureProtectedWorkflows wires the Gmail, Passport, PayPal, Continuity,
// and household-plan API contracts after the service has proved that its
// shared personal store is qualified for real-data use. On success the runtime
// owns the supplied store and closes it from Close. It is called during runtime
// construction, before the handler is exposed to a listener; on failure the
// caller retains it.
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
	if dependencies.DesktopOAuthClientID != "" &&
		(nilProtectedDependency(dependencies.Browser) || nilProtectedDependency(dependencies.CalendarBrowser)) {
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
	if err := api.ConfigureHouseholdPlanRepository(r.api, func(factoryCtx context.Context, session ownerauth.OwnerSession) (agentcontext.HouseholdPlanRepository, error) {
		if session.OwnerID() != dependencies.OwnerID || session.SessionID() == "" {
			return nil, agentcontext.ErrHouseholdPlanOwnerMismatch
		}
		return privatepersonal.NewQualifiedHouseholdPlanRepositoryAdapter(factoryCtx, dependencies.PersonalStore, session)
	}); err != nil {
		return fmt.Errorf("configure qualified service-owned household plan storage: %w", err)
	}
	if err := api.ConfigureAcceptedPlanRepository(r.api, func(factoryCtx context.Context, session ownerauth.OwnerSession) (agentcontext.AcceptedPlanRepository, error) {
		if session.OwnerID() != dependencies.OwnerID || session.SessionID() == "" {
			return nil, agentcontext.ErrAcceptedPlanOwnerMismatch
		}
		return privatepersonal.NewQualifiedAcceptedPlanRepositoryAdapter(factoryCtx, dependencies.PersonalStore, session)
	}); err != nil {
		return fmt.Errorf("configure qualified service-owned accepted plan storage: %w", err)
	}
	if err := api.ConfigureLifePulsePreferencesRepository(r.api, func(factoryCtx context.Context, session ownerauth.OwnerSession) (agentcontext.LifePulsePreferencesRepository, error) {
		if session.OwnerID() != dependencies.OwnerID || session.SessionID() == "" {
			return nil, agentcontext.ErrLifePulsePreferencesOwnerMismatch
		}
		return privatepersonal.NewQualifiedLifePulsePreferencesRepositoryAdapter(factoryCtx, dependencies.PersonalStore, session)
	}); err != nil {
		return fmt.Errorf("configure qualified service-owned Life Pulse preference storage: %w", err)
	}
	plaidStore, plaidStoreErr := privatepersonal.NewQualifiedPlaidSandboxSyncStoreAdapterForServiceOwner(ctx, dependencies.PersonalStore, dependencies.OwnerID)
	if plaidStoreErr == nil {
		plaidCredentials, err := execution.NewPlaidSandboxVaultCredentialProvider(dependencies.PersonalStore, dependencies.OwnerID)
		if err != nil {
			return fmt.Errorf("configure protected Plaid Sandbox app credentials: %w", err)
		}
		plaidClient, err := execution.NewPlaidSandboxClient(http.DefaultClient, plaidCredentials, plaidStore)
		if err != nil {
			return fmt.Errorf("configure Plaid Sandbox execution client: %w", err)
		}
		plaidOwnerFlow, err := execution.NewPlaidSandboxOwnerFlow(dependencies.OwnerID, plaidClient, plaidStore)
		if err != nil {
			return fmt.Errorf("configure owner-bound Plaid Sandbox flow: %w", err)
		}
		if err := api.ConfigurePlaidSandboxOwnerFlow(r.api, plaidOwnerFlow); err != nil {
			return fmt.Errorf("attach owner-authorized Plaid Sandbox routes: %w", err)
		}
		plaidCredentialSlot, err := execution.NewPlaidSandboxCredentialSlot(dependencies.PersonalStore, dependencies.OwnerID)
		if err != nil {
			return fmt.Errorf("configure exact-owner-action Plaid Sandbox credential slot: %w", err)
		}
		if err := api.ConfigurePlaidSandboxCredentialSlot(r.api, plaidCredentialSlot); err != nil {
			return fmt.Errorf("attach exact-owner-action Plaid Sandbox credential routes: %w", err)
		}
	} else if !errors.Is(plaidStoreErr, privatepersonal.ErrUnavailable) {
		return fmt.Errorf("configure owner-bound protected Plaid transaction storage: %w", plaidStoreErr)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.qualification == nil {
		return errProtectedWorkflowUnavailable
	}
	var paypalAdapters *payPalRuntimeAdapters
	if r.paypalCredentialStore != nil {
		paypalAdapters, err = r.configurePayPalCredentialSlotRuntime(ctx, dependencies.OwnerID, true)
		if err != nil {
			return fmt.Errorf("configure service-owned PayPal Sandbox read-only capability: %w", err)
		}
	}

	// The resolver reads only the service's HttpOnly session cookie and resolves
	// it through this runtime's owner-auth manager. Renderer-provided identity is
	// never accepted. Keeping validation on the same manager also makes session
	// expiry, revocation, close, and restart authoritative for Gmail operations.
	sessions := &serviceGmailOwnerSessionResolver{ownerAuth: r.ownerAuth}
	var client api.GmailService
	gmailUnavailableMessage := "Gmail is unconfigured on this BHG service. Add a valid public Google Desktop OAuth client ID before connecting an account; no mailbox data has been accessed."
	if dependencies.DesktopOAuthClientID != "" {
		if r.ledger == nil || r.ledgerErr != nil {
			return fmt.Errorf("configure protected Gmail API: %w", execution.ErrLedgerUnavailable)
		}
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
	googleCalendarSessions := &serviceGoogleCalendarOwnerSessionResolver{ownerAuth: r.ownerAuth}
	var googleCalendarClient api.GoogleCalendarService
	googleCalendarUnavailableMessage := "Google Calendar is unconfigured on this BHG service. Add a valid public Google Desktop OAuth client ID before connecting an account; no calendar data has been accessed."
	if dependencies.DesktopOAuthClientID != "" {
		factory := r.googleCalendarServiceFactory
		if factory == nil {
			factory = func(config googlecalendar.Config) (api.GoogleCalendarService, error) {
				return googlecalendar.NewClient(config)
			}
		}
		googleCalendarClient, err = factory(googlecalendar.Config{
			ClientID:      dependencies.DesktopOAuthClientID,
			Credentials:   dependencies.PersonalStore,
			Browser:       dependencies.CalendarBrowser,
			OwnerSessions: googleCalendarSessions,
		})
		if err != nil {
			return fmt.Errorf("configure protected Google Calendar API: %w", err)
		}
		if nilProtectedDependency(googleCalendarClient) {
			return errors.New("configure protected Google Calendar API: client factory returned no service")
		}
		googleCalendarUnavailableMessage = ""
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
		googleCalendarClient: googleCalendarClient,
		ownerID:              dependencies.OwnerID, sessions: sessions, gmailOAuthSessions: sessions,
		calendarOAuthSessions: googleCalendarSessions, browser: dependencies.Browser,
		calendarBrowser:      dependencies.CalendarBrowser,
		continuityRepository: continuityRepository,
	}
	if source, ok := client.(gmailAuthorizationURLSource); ok {
		composition.gmailAuthorizationURLs = source
	}
	if source, ok := googleCalendarClient.(googleCalendarAuthorizationURLSource); ok {
		composition.calendarAuthorizationURLs = source
	}
	if paypalAdapters != nil {
		composition.paypalCredentialProvider = paypalAdapters.credentials
		composition.paypalIdentity = paypalAdapters.identity
		composition.paypalScopeChecker = paypalAdapters.scopes
		composition.paypalCallbackURL = paypalAdapters.callbackURL
	}
	if client != nil {
		if err := api.ConfigureGmailAPI(r.api, client, sessions); err != nil {
			return fmt.Errorf("configure protected Gmail API: %w", err)
		}
	} else if err := api.ConfigureGmailUnavailable(r.api, sessions, gmailUnavailableMessage); err != nil {
		return fmt.Errorf("configure Gmail-unavailable status: %w", err)
	}
	if googleCalendarClient != nil {
		if err := api.ConfigureGoogleCalendarAPI(r.api, googleCalendarClient, googleCalendarSessions); err != nil {
			return fmt.Errorf("configure protected Google Calendar API: %w", err)
		}
	} else if err := api.ConfigureGoogleCalendarUnavailable(r.api, googleCalendarSessions, googleCalendarUnavailableMessage); err != nil {
		return fmt.Errorf("configure Google Calendar-unavailable status: %w", err)
	}
	if err := api.ConfigurePassportAPI(r.api, dependencies.PersonalStore, dependencies.OwnerID); err != nil {
		// The API helpers validate the same handler and dependencies before
		// mutation. This branch is defensive; service startup still fails closed.
		return fmt.Errorf("configure protected Passport API: %w", err)
	}
	if !nilProtectedDependency(dependencies.PortableRecoveryOwner) {
		if err := api.ConfigurePortableRecoveryOwner(r.api, dependencies.PortableRecoveryOwner); err != nil {
			return fmt.Errorf("configure protected portable recovery owner workflow: %w", err)
		}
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
	// The repository registry is owner-triggered and reference-only. A missing
	// adapter mounts an explicit unavailable surface; it never falls back to
	// the process-local session registry or starts a Watch tick/agent wake.
	var registry *watch.RepositoryRegistry
	var qualifier api.WatchRepositoryPersistenceQualifier
	if repository, repositoryErr := privatepersonal.NewWatchRegistryRepository(dependencies.PersonalStore); repositoryErr == nil {
		registry, err = watch.OpenRepositoryRegistry(ctx, repository)
		if err != nil {
			return fmt.Errorf("open protected synthetic Watch registry: %w", err)
		}
		qualifier = productWatchRepositoryQualifier{store: dependencies.PersonalStore, registry: registry}
	}
	if err := api.ConfigureWatchRepositoryRegistryRoutes(r.api, r.listenAddress, r.uiOrigins, dependencies.OwnerID, registry, qualifier); err != nil {
		return fmt.Errorf("configure protected synthetic Watch registry routes: %w", err)
	}
	r.protectedWorkflows = composition
	return nil
}

func (r *workbenchRuntime) openPayPalCredentialSlot(root string) error {
	if r == nil || r.ownerAuth == nil || r.paypalCredentialStore != nil {
		return paypalcredentialstore.ErrUnavailable
	}
	ownerID, err := r.ownerAuth.OwnerID()
	if err != nil {
		return paypalcredentialstore.ErrUnavailable
	}
	binding, err := execution.PayPalSandboxCredentialVaultBinding(ownerID)
	if err != nil {
		return paypalcredentialstore.ErrUnavailable
	}
	store, err := paypalcredentialstore.Open(root, binding)
	if err != nil {
		return paypalcredentialstore.ErrUnavailable
	}
	r.paypalCredentialStore = store
	return nil
}

func (r *workbenchRuntime) configurePayPalCredentialSlotRuntime(
	ctx context.Context,
	ownerID string,
	configureQualificationCredentialProvider bool,
) (*payPalRuntimeAdapters, error) {
	if r == nil || ctx == nil || ctx.Err() != nil || r.api == nil || r.ownerAuth == nil ||
		r.paypalCredentialStore == nil || r.qualification == nil || r.ledger == nil {
		return nil, errProtectedWorkflowUnavailable
	}
	serviceOwnerID, err := r.ownerAuth.OwnerID()
	if err != nil || serviceOwnerID != ownerID {
		return nil, errProtectedWorkflowUnavailable
	}
	callbackURL, err := execution.PayPalSandboxIdentityCallbackURL(r.listenAddress)
	if err != nil {
		return nil, fmt.Errorf("configure the fixed BHG Sandbox callback for this service listener: %w", err)
	}
	credentials, err := execution.NewPayPalSandboxVaultCredentialProvider(
		r.paypalCredentialStore, ownerID, callbackURL,
	)
	if err != nil {
		return nil, fmt.Errorf("configure service-owned PayPal Sandbox credential access: %w", err)
	}
	identity, err := execution.NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
		r.ledger, ownerID, credentials, callbackURL,
	)
	if err != nil {
		return nil, fmt.Errorf("configure service-owned PayPal Sandbox identity: %w", err)
	}
	identity.RequireQualificationEvidence(r.qualification)
	scopes := execution.PayPalSandboxScopeChecker{
		Ledger: r.ledger, OwnerID: ownerID,
		CredentialProvider: credentials, RedirectURI: callbackURL,
	}
	slot, err := execution.NewPayPalSandboxCredentialSlot(r.paypalCredentialStore, ownerID, callbackURL)
	if err != nil {
		return nil, fmt.Errorf("configure service-owned PayPal Sandbox credential slot: %w", err)
	}
	if configureQualificationCredentialProvider {
		if err := r.configurePayPalQualificationCredentialProvider(ownerID, credentials, callbackURL); err != nil {
			return nil, fmt.Errorf("configure service-owned PayPal Sandbox qualification credential provider: %w", err)
		}
	}
	if err := api.ConfigurePayPalRuntimeAPI(r.api, scopes, identity, slot); err != nil {
		return nil, fmt.Errorf("configure protected PayPal runtime API: %w", err)
	}
	return &payPalRuntimeAdapters{credentials: credentials, identity: identity, scopes: scopes, slot: slot, callbackURL: callbackURL}, nil
}

func (r *workbenchRuntime) configurePayPalQualificationCredentialProvider(
	ownerID string,
	provider execution.PayPalSandboxCredentialProvider,
	callbackURL string,
) error {
	if r == nil || r.qualification == nil || r.ownerAuth == nil {
		return errProtectedWorkflowUnavailable
	}
	serviceOwnerID, err := r.ownerAuth.OwnerID()
	if err != nil || serviceOwnerID != ownerID {
		return errProtectedWorkflowUnavailable
	}
	return r.qualification.ConfigureCredentialProvider(ownerID, provider, callbackURL)
}

func (r *workbenchRuntime) configureSyntheticPayPalReadOnly(ctx context.Context) error {
	if r == nil || r.ownerAuth == nil {
		return errProtectedWorkflowUnavailable
	}
	ownerID, err := r.ownerAuth.OwnerID()
	if err != nil {
		return errProtectedWorkflowUnavailable
	}
	// This wires the service-owned vault provider only. Qualification and normal
	// provider access remain default-closed; operation proof uses its own exact
	// owner action and one-use execution capability.
	_, err = r.configurePayPalCredentialSlotRuntime(ctx, ownerID, true)
	return err
}

// configureInteractiveServiceProtectedWorkflows is the real service
// composition path. It derives the owner identity from service state and
// defers browser launch to the verified interactive package broker. Default
// and unpackaged runtimes never call it.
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
	portableRecoveryOwners ...privatepersonal.PortableRecoveryOwner,
) error {
	if len(portableRecoveryOwners) > 1 {
		return errors.New("configure protected portable recovery: at most one service owner workflow may be supplied")
	}
	return r.configureInteractiveServiceProtectedWorkflowsWithBrowserOpeners(
		ctx, store, desktopOAuthClientID,
		gmail.NewBrokeredBrowserOpener(), googlecalendar.NewBrokeredBrowserOpener(), watchOutboxRepository,
		portableRecoveryOwners...,
	)
}

// configureInteractiveServiceProtectedWorkflowsWithBrowserOpeners keeps the
// per-provider scope validators attached to their own OAuth clients. Tests
// supply inert openers here; installed startup supplies each connector's
// brokered validation-only opener above.
func (r *workbenchRuntime) configureInteractiveServiceProtectedWorkflowsWithBrowserOpeners(
	ctx context.Context,
	store privatepersonal.Store,
	desktopOAuthClientID string,
	gmailBrowser gmail.BrowserOpener,
	calendarBrowser googlecalendar.BrowserOpener,
	watchOutboxRepository outbox.Repository,
	portableRecoveryOwners ...privatepersonal.PortableRecoveryOwner,
) error {
	if r == nil || r.ownerAuth == nil {
		return errProtectedWorkflowUnavailable
	}
	if len(portableRecoveryOwners) > 1 {
		return errors.New("configure protected portable recovery: at most one service owner workflow may be supplied")
	}
	ownerID, err := r.ownerAuth.OwnerID()
	if err != nil {
		return errProtectedWorkflowUnavailable
	}
	var portableRecoveryOwner privatepersonal.PortableRecoveryOwner
	if len(portableRecoveryOwners) == 1 && !nilProtectedDependency(portableRecoveryOwners[0]) {
		portableRecoveryOwner = portableRecoveryOwners[0]
	}
	return r.configureProtectedWorkflows(ctx, protectedWorkflowDependencies{
		PersonalStore: store, OwnerID: ownerID, PortableRecoveryOwner: portableRecoveryOwner,
		DesktopOAuthClientID:  desktopOAuthClientID,
		Browser:               gmailBrowser,
		CalendarBrowser:       calendarBrowser,
		watchOutboxRepository: watchOutboxRepository,
	})
}

// configureSyntheticPassportRestartAcceptance keeps the ordinary installed
// service usable for fixed synthetic Passport and Continuity demonstrations
// while the SQLCipher store remains unqualified for real data. The Continuity
// repository is isolated to one cited fixture and rejects general note content.
// The verified package boundary and owner action challenge remain mandatory.
func (r *workbenchRuntime) configureSyntheticPassportRestartAcceptance(
	ctx context.Context,
	store privatepersonal.Store,
	packageFamily string,
	portableRecoveryOwners ...privatepersonal.PortableRecoveryOwner,
) error {
	if r == nil || ctx == nil || r.api == nil || r.ownerAuth == nil || nilProtectedDependency(store) ||
		r.syntheticPassportStore != nil || r.protectedWorkflows != nil || strings.TrimSpace(packageFamily) == "" || strings.TrimSpace(packageFamily) != packageFamily {
		return errors.New("BHG fixed synthetic Passport workflow is unavailable")
	}
	if len(portableRecoveryOwners) > 1 {
		return errors.New("configure synthetic portable recovery: at most one service owner workflow may be supplied")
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
	continuityDemo, err := fixedSyntheticContinuityDemoRepositoryFrom(store)
	if err != nil {
		log.Printf("BHG fixed synthetic Continuity demo remains unavailable because its service-owned repository provider is unavailable")
	}
	if err := api.ConfigureContinuityRepository(r.api, continuityDemo); err != nil {
		return fmt.Errorf("attach fixed synthetic Continuity demo repository: %w", err)
	}
	if err := api.ConfigurePassportRestartAcceptance(r.api, repository, ownerID, packageFamily); err != nil {
		return fmt.Errorf("attach the package-bound synthetic Passport workflow: %w", err)
	}
	if len(portableRecoveryOwners) == 1 && !nilProtectedDependency(portableRecoveryOwners[0]) {
		if err := api.ConfigureSyntheticPortableRecoveryOwner(r.api, store, portableRecoveryOwners[0]); err != nil {
			return fmt.Errorf("attach the synthetic-only portable recovery workflow: %w", err)
		}
	}
	r.syntheticPassportStore = store
	return nil
}

func fixedSyntheticContinuityDemoRepositoryFrom(candidate any) (agentcontext.ContinuityRepository, error) {
	unavailable := privatepersonal.NewUnavailableSyntheticContinuityDemoRepository()
	provider, ok := candidate.(privatepersonal.SyntheticContinuityDemoRepositoryProvider)
	if !ok || nilProtectedDependency(provider) {
		return unavailable, agentcontext.ErrContinuityRepositoryUnavailable
	}
	repository, err := provider.FixedSyntheticContinuityDemoRepository()
	if err != nil {
		return unavailable, errors.Join(agentcontext.ErrContinuityRepositoryUnavailable, err)
	}
	if nilProtectedDependency(repository) {
		return unavailable, agentcontext.ErrContinuityRepositoryUnavailable
	}
	return repository, nil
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

func (r *serviceGmailOwnerSessionResolver) WithValidOwnerSession(ctx context.Context, owner gmail.OwnerSession, commit func() error) error {
	if r == nil || r.ownerAuth == nil || ctx == nil || owner.OwnerID == "" || owner.SessionID == "" || commit == nil {
		return gmail.ErrOwnerSessionInvalid
	}
	err := r.ownerAuth.WithValidOwnerSession(ctx, owner.OwnerID, owner.SessionID, commit)
	if errors.Is(err, ownerauth.ErrOwnerSessionRejected) || errors.Is(err, ownerauth.ErrUnavailable) {
		return gmail.ErrOwnerSessionInvalid
	}
	return err
}

var _ gmail.OwnerSessionCommitLease = (*serviceGmailOwnerSessionResolver)(nil)

type serviceGoogleCalendarOwnerSessionResolver struct {
	ownerAuth *ownerauth.Manager
}

func (r *serviceGoogleCalendarOwnerSessionResolver) ResolveGoogleCalendarOwnerSession(ctx context.Context, request *http.Request) (googlecalendar.OwnerSession, error) {
	if r == nil || r.ownerAuth == nil || ctx == nil || request == nil {
		return googlecalendar.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	cookie, err := request.Cookie(serviceOwnerSessionCookieName)
	if err != nil || cookie.Value == "" {
		return googlecalendar.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	session, err := r.ownerAuth.ResolveOwnerSession(ctx, cookie.Value)
	if err != nil || session.OwnerID() == "" || session.SessionID() == "" {
		return googlecalendar.OwnerSession{}, ownerauth.ErrOwnerSessionRejected
	}
	return googlecalendar.OwnerSession{OwnerID: session.OwnerID(), SessionID: session.SessionID()}, nil
}

func (r *serviceGoogleCalendarOwnerSessionResolver) ValidateOwnerSession(ctx context.Context, owner googlecalendar.OwnerSession) error {
	if r == nil || r.ownerAuth == nil || ctx == nil || owner.OwnerID == "" || owner.SessionID == "" {
		return ownerauth.ErrOwnerSessionRejected
	}
	session, err := r.ownerAuth.ResolveOwnerSession(ctx, owner.SessionID)
	if err != nil || session.OwnerID() != owner.OwnerID {
		return ownerauth.ErrOwnerSessionRejected
	}
	return nil
}

func (r *serviceGoogleCalendarOwnerSessionResolver) WithValidOwnerSession(ctx context.Context, owner googlecalendar.OwnerSession, commit func() error) error {
	if r == nil || r.ownerAuth == nil || ctx == nil || owner.OwnerID == "" || owner.SessionID == "" || commit == nil {
		return googlecalendar.ErrOwnerSessionInvalid
	}
	err := r.ownerAuth.WithValidOwnerSession(ctx, owner.OwnerID, owner.SessionID, commit)
	if errors.Is(err, ownerauth.ErrOwnerSessionRejected) || errors.Is(err, ownerauth.ErrUnavailable) {
		return googlecalendar.ErrOwnerSessionInvalid
	}
	return err
}

var _ googlecalendar.OwnerSessionCommitLease = (*serviceGoogleCalendarOwnerSessionResolver)(nil)

func newWorkbenchRuntime(coreAddress string, uiOrigins ...string) (*workbenchRuntime, error) {
	return newWorkbenchRuntimeWithStorageRoot("", coreAddress, uiOrigins...)
}

// newWorkbenchRuntimeWithStorageRoot creates the unpackaged local runtime.
// Packaged Windows service startup uses the explicit protected-ledger
// constructor below.
func newWorkbenchRuntimeWithStorageRoot(storageRoot, coreAddress string, uiOrigins ...string) (*workbenchRuntime, error) {
	markerRoot := ""
	if storageRoot != "" {
		markerRoot = filepath.Join(filepath.Dir(storageRoot), "BHGProtectedServiceRuntime")
	}
	return newWorkbenchRuntimeWithStorageRoots(storageRoot, markerRoot, coreAddress, uiOrigins...)
}

// newWorkbenchRuntimeWithStorageRoots is the synthetic service test
// constructor. It uses the development SQLite opener; packaged Windows
// service startup must use newWorkbenchRuntimeWithStorageRootsAndExecutionLedgerOpener.
func newWorkbenchRuntimeWithStorageRoots(storageRoot, markerRoot, coreAddress string, uiOrigins ...string) (*workbenchRuntime, error) {
	return newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
		storageRoot, markerRoot, coreAddress, defaultGmailServiceFactory, nil, uiOrigins...,
	)
}

// newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory is the private
// dependency-injection constructor for deterministic startup tests. The
// product service supplies its protected ledger opener through
// newWorkbenchRuntimeWithStorageRootsAndExecutionLedgerOpener.
func newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
	storageRoot, markerRoot, coreAddress string,
	factory gmailServiceFactory,
	testOwnerActionAuthorizer api.SensitiveOwnerActionAuthorizer,
	uiOrigins ...string,
) (*workbenchRuntime, error) {
	return newWorkbenchRuntimeWithStorageRootsAndDependencies(
		storageRoot, markerRoot, coreAddress, factory, testOwnerActionAuthorizer, openDevelopmentExecutionLedgerAt, uiOrigins...,
	)
}

func newWorkbenchRuntimeWithStorageRootsAndExecutionLedgerOpener(
	storageRoot, markerRoot, coreAddress string,
	ledgerOpener executionLedgerOpener,
	uiOrigins ...string,
) (*workbenchRuntime, error) {
	if strings.TrimSpace(storageRoot) == "" {
		return nil, errors.New("BHG product runtime requires the service-owned storage root")
	}
	if ledgerOpener == nil {
		return nil, errors.New("BHG product runtime requires a protected execution ledger opener")
	}
	return newWorkbenchRuntimeWithStorageRootsAndDependencies(
		storageRoot, markerRoot, coreAddress, defaultGmailServiceFactory, nil, ledgerOpener, uiOrigins...,
	)
}

func newWorkbenchRuntimeWithStorageRootsAndDependencies(
	storageRoot, markerRoot, coreAddress string,
	factory gmailServiceFactory,
	testOwnerActionAuthorizer api.SensitiveOwnerActionAuthorizer,
	ledgerOpener executionLedgerOpener,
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
		if ledgerOpener == nil {
			return nil, errors.New("BHG service runtime requires an execution ledger opener")
		}
		ledger, ledgerErr = ledgerOpener(storageRoot, markerRoot)
	}
	closeLedgerOnError := true
	defer func() {
		if closeLedgerOnError && ledger != nil {
			_ = ledger.Close()
		}
	}()
	if storageRoot != "" && ledgerErr == nil {
		if err := restoreSyntheticEvidenceFromExecutionLedger(context.Background(), evidenceStore, ledger); err != nil {
			return nil, fmt.Errorf("restore verified synthetic source evidence from the service ledger: %w", err)
		}
	}
	var ownerAuth *ownerauth.Manager
	closeOwnerAuthOnError := true
	defer func() {
		if closeOwnerAuthOnError && ownerAuth != nil {
			_ = ownerAuth.Close()
		}
	}()
	if storageRoot != "" {
		var err error
		ownerAuth, err = ownerauth.Open(filepath.Join(storageRoot, "owner-auth.db"), "localhost", api.PackagedUIOrigin)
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
	paypalIdentity := execution.NewPayPalSandboxIdentityLinker(ledger)
	paypalIdentity.RequireQualificationEvidence(qualification)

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
			paypalIdentity,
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
			paypalIdentity,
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
	if err := api.ConfigureCatalystCenterInventoryReader(apiHandler, execution.NewCatalystCenterInventoryReadService()); err != nil {
		return nil, fmt.Errorf("configure BHG Catalyst Center inventory reader: %w", err)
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
		uiOrigins:           append([]string(nil), uiOrigins...),
		qualification:       qualification,
		gmailServiceFactory: factory,
	}, nil
}

func restoreSyntheticEvidenceFromExecutionLedger(ctx context.Context, target *evidence.Store, ledger *execution.Ledger) error {
	snapshots, err := ledger.LoadSyntheticSessionEvidence(ctx)
	if err != nil {
		return err
	}
	sources := make([]evidence.RecoveredSyntheticSource, 0, len(snapshots))
	assertions := make([]evidence.RecoveredSyntheticAssertion, 0)
	for _, snapshot := range snapshots {
		createdAt, err := time.Parse(time.RFC3339Nano, snapshot.Source.CreatedAt)
		if err != nil {
			return fmt.Errorf("parse recovered source creation time: %w", err)
		}
		source := evidence.Source{
			ID: snapshot.Source.SourceID, Filename: snapshot.Source.Filename, ContentType: snapshot.Source.ContentType,
			ByteLength: snapshot.Source.ByteLength, SHA256: snapshot.Source.SHA256, CreatedAt: createdAt,
			ExtractionState: snapshot.ExtractionState, CounterpartyHint: snapshot.Source.Counterparty,
			ProjectID: snapshot.Source.ProjectID, AgreementID: snapshot.Source.AgreementID,
		}
		sources = append(sources, evidence.RecoveredSyntheticSource{
			Source: source, Content: append([]byte(nil), snapshot.Source.Content...), ExtractionState: snapshot.ExtractionState,
		})
		for _, recovered := range snapshot.Assertions {
			recordedAt, err := time.Parse(time.RFC3339Nano, recovered.RecordedAt)
			if err != nil {
				return fmt.Errorf("parse recovered assertion recorded time: %w", err)
			}
			spanCreatedAt, err := time.Parse(time.RFC3339Nano, recovered.SpanCreatedAt)
			if err != nil {
				return fmt.Errorf("parse recovered citation creation time: %w", err)
			}
			assertions = append(assertions, evidence.RecoveredSyntheticAssertion{
				Assertion: evidence.Assertion{
					ID: recovered.AssertionID, ProjectID: recovered.ProjectID, AgreementID: recovered.AgreementID,
					Predicate: recovered.Predicate, Value: recovered.Value, Version: recovered.Version,
					ValidFrom: recovered.ValidFrom, ValidUntil: recovered.ValidUntil,
					SupersedesAssertion: recovered.SupersedesAssertionID, OwnerValidation: recovered.OwnerValidation,
					EvidenceSpanID: recovered.EvidenceSpanID, SourceID: recovered.SourceID,
					SourceSHA256: recovered.SourceSHA256, RecordedAt: recordedAt,
				},
				Span: evidence.Span{
					ID: recovered.EvidenceSpanID, SourceID: recovered.SourceID,
					StartByte: recovered.SpanStartByte, EndByte: recovered.SpanEndByte,
					Quote: recovered.SpanQuote, CreatedAt: spanCreatedAt,
				},
			})
		}
	}
	if err := target.RestoreSyntheticSessionEvidence(sources, assertions); err != nil {
		return fmt.Errorf("initialize evidence store with verified synthetic records: %w", err)
	}
	return nil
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
		if r.protectedWorkflows != nil {
			if closer, ok := r.protectedWorkflows.googleCalendarClient.(interface{ Close() }); ok {
				closer.Close()
			}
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
		if r.paypalCredentialStore != nil {
			r.paypalCredentialStore.Close()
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
