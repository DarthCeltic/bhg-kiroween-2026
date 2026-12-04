//go:build windows

package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
)

const productServiceName = windowsisolation.ProductServiceName

func runProductServiceCommand(arguments []string) error {
	packageFamily, brokerImagePath, ownerSID, appContainerSID, err := parseProductServiceArguments(arguments)
	if err != nil {
		return err
	}
	isService, err := svc.IsWindowsService()
	if err != nil {
		return fmt.Errorf("check Windows service process context: %w", err)
	}
	if !isService {
		return errors.New("bhg service must be started by the Windows Service Control Manager")
	}
	return svc.Run(productServiceName, productService{
		packageFamily: packageFamily, brokerImagePath: brokerImagePath, ownerSID: ownerSID, appContainerSID: appContainerSID,
		protectedWorkflowOpener: newWindowsProductServiceProtectedWorkflowOpener(ownerSID),
		googleClientIDSource:    productServiceRegistryGoogleOAuthClientIDSource{},
	})
}

func parseProductServiceArguments(arguments []string) (string, string, string, string, error) {
	if len(arguments) != 8 || arguments[0] != "--package-family" || arguments[2] != "--broker-image-path" || arguments[4] != "--owner-sid" || arguments[6] != "--appcontainer-sid" {
		return "", "", "", "", errors.New("bhg service requires --package-family <installed-family>, --broker-image-path <installed-bhg.exe>, --owner-sid <windows-user-sid>, and --appcontainer-sid <package-sid>")
	}
	packageFamily := strings.TrimSpace(arguments[1])
	if !strings.HasPrefix(strings.ToLower(packageFamily), strings.ToLower(bhgPackageFamilyPrefix)) || strings.ContainsAny(packageFamily, "\\/\x00\r\n\t ") {
		return "", "", "", "", errors.New("bhg service requires a valid installed BHG package family")
	}
	brokerImagePath := filepath.Clean(strings.TrimSpace(arguments[3]))
	if !filepath.IsAbs(brokerImagePath) || !strings.EqualFold(filepath.Base(brokerImagePath), "bhg.exe") {
		return "", "", "", "", errors.New("bhg service requires the absolute installed BHG broker executable path")
	}
	ownerSID, err := windows.StringToSid(strings.TrimSpace(arguments[5]))
	if err != nil || ownerSID == nil || !ownerSID.IsValid() {
		return "", "", "", "", errors.New("bhg service requires a valid Windows owner SID")
	}
	ownerSIDText := ownerSID.String()
	if ownerSIDText == "S-1-5-18" || ownerSIDText == "S-1-5-19" || ownerSIDText == "S-1-5-20" {
		return "", "", "", "", errors.New("bhg service owner SID must identify an interactive user account")
	}
	appContainerSID, err := windows.StringToSid(strings.TrimSpace(arguments[7]))
	if err != nil || appContainerSID == nil || !appContainerSID.IsValid() || !strings.HasPrefix(appContainerSID.String(), "S-1-15-2-") || appContainerSID.String() == "S-1-15-2-1" || appContainerSID.String() == "S-1-15-2-2" {
		return "", "", "", "", errors.New("bhg service requires a valid BHG AppContainer package SID")
	}
	return packageFamily, brokerImagePath, ownerSIDText, appContainerSID.String(), nil
}

type productService struct {
	packageFamily              string
	brokerImagePath            string
	ownerSID                   string
	appContainerSID            string
	protectedWorkflowOpener    productServiceProtectedWorkflowOpener
	googleClientIDSource       productServiceGoogleOAuthClientIDSource
	payPalCredentialSlotOpener func(*workbenchRuntime, string) error // Synthetic startup-test seam; production uses the runtime opener.
	watchOutboxRepository      outbox.Repository                     // Synthetic test seam; product startup derives this from its qualified store.
}

// productServiceProtectedWorkflowOpener is the service-only source for the
// SQLCipher store. The untagged Windows development binary intentionally has
// no opener; the private product package is built with bhg_sqlcipher. An
// unqualified store may mount only the fixed synthetic Passport acceptance
// flow, while real-data workflows stay fail-closed.
type productServiceProtectedWorkflowOpener interface {
	OpenProtectedStore(context.Context, string) (privatepersonal.Store, error)
}

// productServicePortableRecoveryOwnerProvider is an optional capability
// supplied by an opener only after independent recovery authorities have been
// qualified. The service keeps the synthetic-only store boundary in force.
type productServicePortableRecoveryOwnerProvider interface {
	NewPortableRecoveryOwner(context.Context, string, privatepersonal.Store) (privatepersonal.PortableRecoveryOwner, error)
}

type productServiceProtectedWorkflowOpenerFunc func(context.Context, string) (privatepersonal.Store, error)

func (opener productServiceProtectedWorkflowOpenerFunc) OpenProtectedStore(ctx context.Context, dataRoot string) (privatepersonal.Store, error) {
	return opener(ctx, dataRoot)
}

type productServiceGoogleOAuthClientIDSource interface {
	LoadPublicGoogleDesktopOAuthClientID() (string, error)
}

type productServiceGoogleOAuthClientIDSourceFunc func() (string, error)

func (source productServiceGoogleOAuthClientIDSourceFunc) LoadPublicGoogleDesktopOAuthClientID() (string, error) {
	return source()
}

type productServiceRegistryGoogleOAuthClientIDSource struct{}

func (productServiceRegistryGoogleOAuthClientIDSource) LoadPublicGoogleDesktopOAuthClientID() (string, error) {
	return readProductServiceGoogleDesktopOAuthClientID()
}

func configureProductServiceProtectedWorkflows(ctx context.Context, runtime *workbenchRuntime, dataRoot, packageFamily string, clientIDSource productServiceGoogleOAuthClientIDSource, opener productServiceProtectedWorkflowOpener, payPalCredentialSlotOpener func(*workbenchRuntime, string) error, watchOutboxRepository outbox.Repository) (resultErr error) {
	if ctx == nil || runtime == nil {
		return errors.New("BHG service protected workflows are unavailable: runtime and startup context are required")
	}
	if nilProtectedDependency(opener) {
		return errors.New("BHG service protected workflows are unavailable: no service-owned protected-store opener is configured")
	}
	var store privatepersonal.Store
	var openErr error
	if lifecycle, ok := opener.(productServiceProtectedStoreLifecycle); ok {
		store, openErr = lifecycle.OpenExistingProtectedStore(ctx, dataRoot)
	} else {
		store, openErr = opener.OpenProtectedStore(ctx, dataRoot)
	}
	if nilProtectedDependency(store) {
		if openErr != nil {
			return fmt.Errorf("open BHG service protected personal store: %w", openErr)
		}
		return errors.New("BHG service protected workflows are unavailable: opener returned no protected store")
	}
	transferred := false
	defer func() {
		if transferred {
			return
		}
		if runtime.paypalCredentialStore != nil {
			runtime.paypalCredentialStore.Close()
			runtime.paypalCredentialStore = nil
		}
		if closeErr := store.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close rejected BHG service protected personal store: %w", closeErr))
		}
	}()
	if openErr != nil {
		return fmt.Errorf("open BHG service protected personal store: %w", openErr)
	}
	storeStatus, statusErr := store.Status(ctx)
	if statusErr != nil {
		return fmt.Errorf("read BHG service protected personal store status: %w", statusErr)
	}
	if !storeStatus.RealDataImportAllowed {
		if storeStatus.Locked || storeStatus.State != "synthetic-only-unqualified" || !pinnedSyntheticStoreEngine(storeStatus.EngineVersion) {
			return errors.New("BHG service protected store is locked or outside the pinned synthetic-only candidate; no Passport action was exposed")
		}
		portableRecoveryOwner := productServicePortableRecoveryOwner(ctx, dataRoot, store, opener)
		if err := runtime.configureSyntheticPassportRestartAcceptance(ctx, store, packageFamily, portableRecoveryOwner); err != nil {
			return fmt.Errorf("configure the fixed synthetic Passport owner workflow: %w", err)
		}
		if err := runtime.openPayPalCredentialSlot(dataRoot); err != nil {
			log.Printf("BHG PayPal read-only workflows remain unavailable because the fixed LocalService credential slot is unavailable")
		} else if err := runtime.configureSyntheticPayPalReadOnly(ctx); err != nil {
			runtime.paypalCredentialStore.Close()
			runtime.paypalCredentialStore = nil
			log.Printf("BHG PayPal read-only workflows remain unavailable because protected runtime composition failed")
		}
		transferred = true
		return nil
	}
	// Gmail setup is an independent capability. Open and qualify the service
	// store first so a missing Google client ID cannot disable local Passport
	// or other workflows that use the same protected store.
	clientID := ""
	var gmailConfigurationErr error
	if nilProtectedDependency(clientIDSource) {
		gmailConfigurationErr = errors.New("Google Desktop OAuth client ID source is not configured")
	} else {
		clientID, gmailConfigurationErr = clientIDSource.LoadPublicGoogleDesktopOAuthClientID()
		if gmailConfigurationErr != nil {
			clientID = ""
		} else if !validPublicGoogleDesktopOAuthClientID(clientID) {
			gmailConfigurationErr = errors.New("configure a valid REG_SZ GoogleDesktopOAuthClientID under the BHGProtectedState service Parameters key")
			clientID = ""
		}
	}
	if gmailConfigurationErr != nil {
		// Do not log the client ID or any provider data. The message is setup
		// guidance only; no OAuth flow or Gmail request has been started.
		log.Printf("BHG Gmail remains unconfigured because its public Desktop OAuth client ID is unavailable; protected local workflows may continue")
	}
	if payPalCredentialSlotOpener == nil {
		payPalCredentialSlotOpener = func(runtime *workbenchRuntime, root string) error {
			return runtime.openPayPalCredentialSlot(root)
		}
	}
	if err := payPalCredentialSlotOpener(runtime, dataRoot); err != nil {
		// PayPal is an independent optional integration. Do not let an absent
		// LocalService credential slot prevent qualified local workflows or
		// separately configured Gmail from starting; no PayPal adapters are
		// attached unless the slot opens successfully.
		log.Printf("BHG PayPal read-only workflows remain unavailable because the fixed LocalService credential slot is unavailable")
	}
	if err := runtime.configureInteractiveServiceProtectedWorkflowsWithWatchOutboxRepository(ctx, store, clientID, watchOutboxRepository); err != nil {
		return fmt.Errorf("BHG protected personal store is locked or unqualified for real-data import; qualify service-owned encryption, key ownership, same-user isolation, and recovery before enabling Gmail or Passport: %w", err)
	}
	transferred = true
	return nil
}

func productServicePortableRecoveryOwner(
	ctx context.Context,
	dataRoot string,
	store privatepersonal.Store,
	opener productServiceProtectedWorkflowOpener,
) privatepersonal.PortableRecoveryOwner {
	provider, ok := opener.(productServicePortableRecoveryOwnerProvider)
	if !ok || nilProtectedDependency(provider) {
		return nil
	}
	owner, err := provider.NewPortableRecoveryOwner(ctx, dataRoot, store)
	if err != nil || nilProtectedDependency(owner) {
		log.Printf("BHG portable recovery remains unavailable because its service-owned authorities are not configured")
		return nil
	}
	return owner
}

func pinnedSyntheticStoreEngine(value string) bool {
	return value == privatepersonal.RequiredSQLCipherVersion || strings.HasPrefix(value, privatepersonal.RequiredSQLCipherVersion+" ")
}

const (
	productServiceParametersKey      = `SYSTEM\CurrentControlSet\Services\` + productServiceName + `\Parameters`
	productServiceGoogleClientIDName = "GoogleDesktopOAuthClientID"
	maxRegistryStringBytes           = 512
)

// readProductServiceGoogleDesktopOAuthClientID reads only the non-secret
// public client identifier from the service's HKLM Parameters key. It accepts
// REG_SZ only, so no environment expansion or secret/config fallback occurs.
func readProductServiceGoogleDesktopOAuthClientID() (string, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, productServiceParametersKey, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return "", fmt.Errorf("Google Desktop OAuth client ID is not configured; set HKLM\\%s\\%s to the public Desktop client ID as REG_SZ", productServiceParametersKey, productServiceGoogleClientIDName)
		}
		return "", errors.New("cannot read the BHG service Parameters registry key")
	}
	defer key.Close()

	length, valueType, err := key.GetValue(productServiceGoogleClientIDName, nil)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return "", fmt.Errorf("Google Desktop OAuth client ID is not configured; set HKLM\\%s\\%s to the public Desktop client ID as REG_SZ", productServiceParametersKey, productServiceGoogleClientIDName)
		}
		return "", errors.New("cannot read the BHG service Google Desktop OAuth client ID")
	}
	if length < 2 || length > maxRegistryStringBytes || length%2 != 0 {
		return "", errors.New("BHG service Google Desktop OAuth client ID registry value has an invalid size")
	}
	data := make([]byte, length)
	read, readType, err := key.GetValue(productServiceGoogleClientIDName, data)
	if err != nil || read != length || readType != valueType {
		return "", errors.New("BHG service Google Desktop OAuth client ID changed or could not be read consistently")
	}
	return parseProductServiceGoogleDesktopOAuthClientID(data, valueType)
}

func parseProductServiceGoogleDesktopOAuthClientID(data []byte, valueType uint32) (string, error) {
	if valueType != registry.SZ || len(data) < 2 || len(data) > maxRegistryStringBytes || len(data)%2 != 0 {
		return "", errors.New("BHG service Google Desktop OAuth client ID must be a bounded REG_SZ value")
	}
	units := make([]uint16, len(data)/2)
	for index := range units {
		units[index] = binary.LittleEndian.Uint16(data[index*2 : index*2+2])
		if index < len(units)-1 && units[index] == 0 {
			return "", errors.New("BHG service Google Desktop OAuth client ID contains an embedded terminator")
		}
	}
	if units[len(units)-1] != 0 {
		return "", errors.New("BHG service Google Desktop OAuth client ID is not NUL-terminated")
	}
	value := windows.UTF16ToString(units)
	if !validPublicGoogleDesktopOAuthClientID(value) {
		return "", errors.New("BHG service Google Desktop OAuth client ID is malformed; use a public Google Desktop OAuth client ID")
	}
	return value, nil
}

func (service productService) configureProtectedWorkflows(ctx context.Context, runtime *workbenchRuntime, dataRoot string) error {
	return configureProductServiceProtectedWorkflows(ctx, runtime, dataRoot, service.packageFamily, service.googleClientIDSource, service.protectedWorkflowOpener, service.payPalCredentialSlotOpener, service.watchOutboxRepository)
}

func validPublicGoogleDesktopOAuthClientID(value string) bool {
	const suffix = ".apps.googleusercontent.com"
	if strings.TrimSpace(value) != value || len(value) > 255 {
		return false
	}
	prefix := strings.TrimSuffix(value, suffix)
	if prefix == "" || prefix == value {
		return false
	}
	for _, character := range prefix {
		if (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') || character == '.' || character == '_' || character == '-' {
			continue
		}
		return false
	}
	return true
}

func (service productService) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending, WaitHint: 30_000}
	if err := windowsisolation.GrantProductServiceOwnerProcessQuery(productServiceName, service.ownerSID); err != nil {
		log.Printf("grant configured owner query-only access to the BHG service process: %v", err)
		return true, 1
	}
	dataRoot, err := windowsisolation.PrepareProductServiceDataRoot(productServiceName)
	if err != nil {
		log.Printf("prepare service-owned state root: %v", err)
		return true, 1
	}
	markerRoot, err := windowsisolation.PrepareProductServiceRuntimeMarkerRoot(productServiceName)
	if err != nil {
		log.Printf("prepare service-owned runtime marker root: %v", err)
		return true, 1
	}
	runtime, err := newWorkbenchRuntimeWithStorageRootsAndExecutionLedgerOpener(
		dataRoot,
		markerRoot,
		"127.0.0.1:8787",
		newWindowsProductExecutionLedgerOpener(service.ownerSID),
		api.PackagedUIOrigin,
	)
	if err != nil {
		log.Printf("create BHG service runtime: %v", err)
		return true, 1
	}
	defer func() {
		if closeErr := runtime.Close(); closeErr != nil {
			log.Printf("close BHG service runtime: %v", closeErr)
		}
	}()
	startupContext, cancelStartup := context.WithTimeout(context.Background(), 30*time.Second)
	configureErr := service.configureProtectedWorkflows(startupContext, runtime, dataRoot)
	cancelStartup()
	if errors.Is(configureErr, privatepersonal.ErrStoreUninitialized) {
		log.Printf("BHG personal vault is absent; waiting for a current owner session to inspect an archive or initialize an empty vault")
	} else if configureErr != nil {
		// Gmail, Passport, and PayPal stay unavailable unless the service
		// supplies a qualified store and the registry contains its public client
		// ID. The ordinary service remains usable with protected workflows locked.
		log.Printf("BHG service protected workflows remain unavailable: %v", configureErr)
	}
	listener, err := windowsisolation.ListenProductServicePipe(productServiceName, service.packageFamily, service.ownerSID, service.brokerImagePath)
	if err != nil {
		log.Printf("create owner-scoped service pipe: %v", err)
		return true, 1
	}
	defer listener.Close()
	if err := api.ConfigureWindowsServiceOwnerActionAuthorizer(runtime.api, runtime.ownerAuth, service.packageFamily); err != nil {
		log.Printf("configure service-owned Windows owner authorization: %v", err)
		return true, 1
	}
	windowsisolation.RecordProductServiceLedgerDiagnostic(listener, "ledger_open", runtime.ledgerErr)

	apiMux := http.NewServeMux()
	registerProductServiceAPIRoutes(apiMux, runtime.api)
	if noVaultGate := newProductServiceNoVaultGate(service, runtime, dataRoot, configureErr); noVaultGate != nil {
		noVaultGate.register(apiMux)
	}
	apiMux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ledgerStatus, healthErr := executionLedgerHealthStatus(r.Context(), runtime.ledger, runtime.ledgerErr)
		if healthErr != nil {
			log.Printf("BHG service ledger health check failed: %v", healthErr)
			windowsisolation.RecordProductServiceLedgerDiagnostic(listener, "ledger_health", healthErr)
		}
		healthHandler(w, r, ledgerStatus)
	})
	apiMux.HandleFunc("GET /internal/packaged-identity", func(w http.ResponseWriter, r *http.Request) {
		peer, ok := verifiedtransport.PackagedBrokerPipeClientFromContext(r.Context())
		if !ok || !strings.EqualFold(peer.PackageFamily, service.packageFamily) {
			http.Error(w, "BHG packaged broker identity is not verified", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(struct {
			PackageFamily string `json:"package_family"`
			PackageSID    string `json:"appcontainer_sid"`
		}{PackageFamily: service.packageFamily, PackageSID: service.appContainerSID}); err != nil {
			log.Printf("write BHG packaged identity response: %v", err)
		}
	})
	apiMux.HandleFunc("POST "+bhgGoogleOAuthBrokerPath, func(w http.ResponseWriter, r *http.Request) {
		googleOAuthAuthorizationURLFromService(w, r, runtime, service.packageFamily)
	})
	apiMux.HandleFunc("POST "+bhgGoogleOAuthOpenedPath, func(w http.ResponseWriter, r *http.Request) {
		googleOAuthHandoffOpenedFromService(w, r, runtime, service.packageFamily)
	})
	apiMux.HandleFunc("POST "+bhgGoogleOAuthFailedPath, func(w http.ResponseWriter, r *http.Request) {
		googleOAuthHandoffFailedFromService(w, r, runtime, service.packageFamily)
	})
	server := &http.Server{
		Handler:           apiMux,
		ConnContext:       windowsisolation.ProductServicePipeConnContext,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Minute,
		WriteTimeout:      30 * time.Minute,
		IdleTimeout:       12 * time.Hour,
		MaxHeaderBytes:    64 * 1024,
	}
	serveResult := make(chan error, 1)
	go func() {
		serveResult <- server.Serve(listener)
	}()
	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	if runtime.ledgerErr != nil {
		log.Printf("synthetic execution ledger unavailable; provider dispatch remains disabled: %v", runtime.ledgerErr)
	}

	for {
		select {
		case request, ok := <-requests:
			if !ok {
				return true, 1
			}
			switch request.Cmd {
			case svc.Interrogate:
				changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending, WaitHint: 10_000}
				shutdownErr := shutdownProductService(server, listener)
				serveErr := <-serveResult
				if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) && !errors.Is(serveErr, net.ErrClosed) {
					shutdownErr = errors.Join(shutdownErr, serveErr)
				}
				if shutdownErr != nil {
					log.Printf("BHG service shutdown: %v", shutdownErr)
					return true, 1
				}
				return false, 0
			}
		case serveErr := <-serveResult:
			if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				log.Printf("BHG service HTTP transport stopped: %v", serveErr)
				return true, 1
			}
			return false, 0
		}
	}
}

func registerProductServiceAPIRoutes(apiMux *http.ServeMux, api http.Handler) {
	apiMux.Handle("/api/", api)
	apiMux.Handle("/internal/paypal/", api)
}

func shutdownProductService(server *http.Server, listener interface{ Close() error }) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	shutdownErr := server.Shutdown(ctx)
	if closeErr := listener.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
		shutdownErr = errors.Join(shutdownErr, closeErr)
	}
	return shutdownErr
}
