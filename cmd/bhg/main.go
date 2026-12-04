package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func main() {
	closeAcceptanceDiagnostics, err := configurePackagedUIAcceptanceDiagnostics(os.Args[1:])
	if err != nil {
		log.Fatal("configure packaged UI acceptance diagnostics:", err)
	}
	defer closeAcceptanceDiagnostics()

	if err := clearUnqualifiedPayPalEnvironment(); err != nil {
		log.Fatal("clear inherited PayPal configuration before startup:", err)
	}
	if !hasExplicitCommand(os.Args[1:]) {
		packaged, err := runInstalledPackageUIBrokerIfPackaged()
		if err != nil {
			log.Fatal("BHG packaged application stopped:", err)
		}
		if packaged {
			return
		}
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if len(os.Args) != 2 {
			log.Fatal("bhg mcp does not accept command-line arguments")
		}
		if err := runMCPCommand(); err != nil {
			log.Fatal("BHG MCP server stopped:", err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "packaged-ui" {
		if err := runPackagedUIBrokerCommand(os.Args[2:]); err != nil {
			log.Fatal("BHG packaged UI broker stopped:", err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "service" {
		if err := runProductServiceCommand(os.Args[2:]); err != nil {
			log.Fatal("BHG protected service stopped:", err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "preflight" {
		err := runP0PreflightCommand(os.Args[2:], os.Stdout, os.Stderr)
		if errors.Is(err, errP0PreflightBlocked) {
			os.Exit(2)
		}
		if err != nil {
			log.Fatal("P0 preflight failed:", err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "verify" {
		err := runP0AcceptanceCommand(os.Args[2:], os.Stdout, os.Stderr)
		if errors.Is(err, errP0PreflightBlocked) {
			os.Exit(2)
		}
		if errors.Is(err, errP0AcceptanceFailed) {
			os.Exit(1)
		}
		if err != nil {
			log.Fatal("P0 verification failed:", err)
		}
		return
	}

	listenAddr, uiOrigins, err := localDevEndpointsFromEnv()
	if err != nil {
		log.Fatal(err)
	}

	runtime, err := newWorkbenchRuntime(listenAddr, uiOrigins...)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Addr:              listenAddr,
		Handler:           runtime.handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful shutdown failed: %v", err)
		}
	}()

	log.Printf("BHG local workbench listening on http://%s", server.Addr)
	log.Printf("Session data is held in memory and cleared when this process exits")
	log.Printf("Local-model discovery is manual; inference requires a source-specific session grant")
	if runtime.ledgerErr != nil {
		log.Printf("Execution ledger unavailable; provider dispatch is disabled: %v", runtime.ledgerErr)
	} else {
		log.Printf("Synthetic-only execution ledger is ready; provider dispatch remains disabled")
	}
	log.Printf("No external connectors or agent runtime are configured")
	serveErr := server.ListenAndServe()
	if err := runtime.Close(); err != nil {
		log.Printf("workbench runtime shutdown failed: %v", err)
	}
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		log.Fatal(serveErr)
	}
}

func hasExplicitCommand(arguments []string) bool {
	if len(arguments) == 0 {
		return false
	}
	switch arguments[0] {
	case "mcp", "packaged-ui", "service", "preflight", "verify":
		return true
	default:
		return false
	}
}

func clearUnqualifiedPayPalEnvironment() error {
	for _, key := range []string{
		"BHG_PAYPAL_ENV_FILE",
		"BHG_PAYPAL_ENV",
		"BHG_PAYPAL_CLIENT_ID",
		"BHG_PAYPAL_CLIENT_SECRET",
		"BHG_PAYPAL_REDIRECT_URI",
		"BHG_PAYPAL_SANDBOX_OAUTH_PROBE",
	} {
		if err := os.Unsetenv(key); err != nil {
			return fmt.Errorf("unset %s: %w", key, err)
		}
	}
	return nil
}

func localDevEndpointsFromEnv() (listenAddr string, uiOrigins []string, err error) {
	listenAddr = os.Getenv("BHG_LISTEN_ADDR")
	if listenAddr == "" {
		listenAddr = "127.0.0.1:8787"
	}
	if !validLoopbackAddress(listenAddr) {
		return "", nil, errors.New("BHG_LISTEN_ADDR must use 127.0.0.1 with a valid port")
	}

	configuredOrigins := os.Getenv("BHG_UI_ORIGINS")
	if configuredOrigins == "" {
		configuredOrigins = os.Getenv("BHG_UI_ORIGIN")
	}
	if configuredOrigins == "" {
		configuredOrigins = "http://127.0.0.1:5173,http://127.0.0.1:5174"
	}
	for _, candidate := range strings.Split(configuredOrigins, ",") {
		origin := strings.TrimSpace(candidate)
		if !validLoopbackOrigin(origin) {
			return "", nil, errors.New("BHG_UI_ORIGINS must contain only http origins on 127.0.0.1 with valid ports")
		}
		uiOrigins = append(uiOrigins, origin)
	}
	return listenAddr, uiOrigins, nil
}

func validLoopbackAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		return false
	}
	return validPort(port)
}

func validLoopbackOrigin(origin string) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	port := parsed.Port()
	if !validPort(port) {
		return false
	}
	return origin == "http://127.0.0.1:"+port
}

func validPort(value string) bool {
	port, err := strconv.Atoi(value)
	return err == nil && port > 0 && port <= 65535 && strconv.Itoa(port) == value
}

func openExecutionLedger() (*execution.Ledger, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return execution.OpenLedger(filepath.Join(configDir, "BrainHousingGroup", "execution.db"))
}

// openDevelopmentExecutionLedgerAt keeps SQLite-backed storage available to
// synthetic runtime tests. Packaged Windows service startup must inject the
// LocalService SQLCipher opener and never calls this helper.
func openDevelopmentExecutionLedgerAt(storageRoot, markerRoot string) (*execution.Ledger, error) {
	if strings.TrimSpace(storageRoot) == "" {
		return nil, errors.New("execution ledger storage root is required")
	}
	ledgerPath := filepath.Join(storageRoot, "execution.db")
	return execution.OpenLedgerWithRuntimeMarkerRoot(ledgerPath, markerRoot)
}

func payPalQualificationRoot() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDir, "BrainHousingGroup", "paypal-sandbox-qualification"), nil
}

type restoreQuarantineReader interface {
	RestoreQuarantined(context.Context) (bool, error)
}

func executionLedgerHealthStatus(ctx context.Context, ledger restoreQuarantineReader, openErr error) (string, error) {
	if openErr != nil || ledger == nil {
		return "unavailable", nil
	}
	quarantined, err := ledger.RestoreQuarantined(ctx)
	if err != nil {
		return "unavailable", err
	}
	if quarantined {
		return "restore-quarantined", nil
	}
	return "ready-synthetic-only", nil
}

func healthHandler(w http.ResponseWriter, _ *http.Request, ledgerStatus string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	build := currentBuildIdentity()
	if err := json.NewEncoder(w).Encode(map[string]string{
		"status":              "local-session-workbench",
		"evidence_storage":    "session-memory-only",
		"execution_ledger":    ledgerStatus,
		"provider_dispatch":   "disabled",
		"agent_runtime":       "not-configured",
		"external_connectors": "not-configured",
		"local_model_use":     "explicit-per-source-grant-required",
		"build_revision":      build.revision,
		"build_modified":      build.modified,
		"go_version":          build.goVersion,
	}); err != nil {
		log.Printf("write health response: %v", err)
	}
}
