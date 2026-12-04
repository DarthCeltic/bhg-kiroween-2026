package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

type syntheticQuarantineReader struct {
	quarantined bool
	err         error
}

func (r syntheticQuarantineReader) RestoreQuarantined(context.Context) (bool, error) {
	return r.quarantined, r.err
}

func TestExecutionLedgerHealthStatusReflectsQuarantine(t *testing.T) {
	for _, test := range []struct {
		name       string
		reader     restoreQuarantineReader
		openErr    error
		wantStatus string
		wantErr    bool
	}{
		{name: "ready", reader: syntheticQuarantineReader{}, wantStatus: "ready-synthetic-only"},
		{name: "quarantined", reader: syntheticQuarantineReader{quarantined: true}, wantStatus: "restore-quarantined"},
		{name: "ledger unavailable", openErr: errors.New("synthetic open failure"), wantStatus: "unavailable"},
		{name: "state read unavailable", reader: syntheticQuarantineReader{err: errors.New("synthetic read failure")}, wantStatus: "unavailable", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			gotStatus, err := executionLedgerHealthStatus(context.Background(), test.reader, test.openErr)
			if (err != nil) != test.wantErr {
				t.Fatalf("executionLedgerHealthStatus error = %v, want error %t", err, test.wantErr)
			}
			if gotStatus != test.wantStatus {
				t.Fatalf("execution ledger health status = %q, want %q", gotStatus, test.wantStatus)
			}
		})
	}
}

func TestHealthHandlerReportsRestoreQuarantinedLedger(t *testing.T) {
	response := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/healthz", nil)
	healthHandler(response, request, "restore-quarantined")

	var body map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode health response: %v", err)
	}
	if body["execution_ledger"] != "restore-quarantined" || body["provider_dispatch"] != "disabled" {
		t.Fatalf("health status = ledger %q, dispatch %q; want restore-quarantined/disabled", body["execution_ledger"], body["provider_dispatch"])
	}
	if (body["build_revision"] != "unavailable" && !validVCSRevision(body["build_revision"])) ||
		(body["build_modified"] != "true" && body["build_modified"] != "false" && body["build_modified"] != "unknown") ||
		!strings.HasPrefix(body["go_version"], "go") {
		t.Fatalf("health build identity = revision %q, modified %q, Go %q; want all three fields", body["build_revision"], body["build_modified"], body["go_version"])
	}
}

func TestClearUnqualifiedPayPalEnvironmentRemovesInheritedConfiguration(t *testing.T) {
	keys := []string{
		"BHG_PAYPAL_ENV_FILE",
		"BHG_PAYPAL_ENV",
		"BHG_PAYPAL_CLIENT_ID",
		"BHG_PAYPAL_CLIENT_SECRET",
		"BHG_PAYPAL_REDIRECT_URI",
		"BHG_PAYPAL_SANDBOX_OAUTH_PROBE",
	}
	for _, key := range keys {
		t.Setenv(key, "synthetic-test-value")
	}

	if err := clearUnqualifiedPayPalEnvironment(); err != nil {
		t.Fatalf("clearUnqualifiedPayPalEnvironment() error = %v", err)
	}
	for _, key := range keys {
		if _, ok := os.LookupEnv(key); ok {
			t.Errorf("%s remains in the process environment", key)
		}
	}
}

func TestHasExplicitCommandSeparatesCLIAndPackagedStartup(t *testing.T) {
	for _, test := range []struct {
		name      string
		arguments []string
		want      bool
	}{
		{name: "no arguments starts installed identity detection"},
		{name: "Windows activation metadata starts installed identity detection", arguments: []string{"-ServerName:synthetic"}},
		{name: "MCP command", arguments: []string{"mcp"}, want: true},
		{name: "manual package integration", arguments: []string{"packaged-ui", "--package-family", "synthetic"}, want: true},
		{name: "protected service", arguments: []string{"service"}, want: true},
		{name: "P0 preflight", arguments: []string{"preflight"}, want: true},
		{name: "P0 verification", arguments: []string{"verify"}, want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := hasExplicitCommand(test.arguments); got != test.want {
				t.Errorf("hasExplicitCommand(%q) = %t, want %t", test.arguments, got, test.want)
			}
		})
	}
}

func TestWorkbenchRuntimeSharesRealHandlerAndKeepsProtectedRoutesLocked(t *testing.T) {
	configRoot := t.TempDir()
	t.Setenv("APPDATA", configRoot)
	t.Setenv("XDG_CONFIG_HOME", configRoot)

	runtime, err := newWorkbenchRuntime(
		"127.0.0.1:8787",
		"http://127.0.0.1:5173",
		"http://127.0.0.1:5174",
	)
	if err != nil {
		t.Fatalf("newWorkbenchRuntime() error = %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close workbench runtime: %v", err)
		}
	})

	health := httptest.NewRecorder()
	runtime.handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/healthz", nil))
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), "\"provider_dispatch\":\"disabled\"") {
		t.Fatalf("runtime health = %d %s; want live handler and disabled provider writes", health.Code, health.Body.String())
	}

	security := httptest.NewRecorder()
	runtime.handler.ServeHTTP(security, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/security-boundary", nil))
	if security.Code != http.StatusOK || !strings.Contains(security.Body.String(), "\"runtime_mode\":\"unpackaged-development\"") {
		t.Fatalf("runtime security state = %d %s; want unpackaged development disclosure", security.Code, security.Body.String())
	}

	workbench := httptest.NewRecorder()
	runtime.handler.ServeHTTP(workbench, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/workbench", nil))
	if workbench.Code != http.StatusConflict || !strings.Contains(workbench.Body.String(), "same-user process isolation") {
		t.Fatalf("protected workbench = %d %s; want fail-closed 409", workbench.Code, workbench.Body.String())
	}

	if err := runtime.Close(); err != nil {
		t.Fatalf("first Close() = %v", err)
	}
	if err := runtime.Close(); err != nil {
		t.Fatalf("second Close() = %v; want idempotent close", err)
	}
}

func TestServiceRuntimeRecoversSyntheticSourceFromItsStorageRoot(t *testing.T) {
	serviceRoot := t.TempDir()
	storageRoot := filepath.Join(serviceRoot, "BHGProtectedService")
	markerRoot := filepath.Join(serviceRoot, "BHGProtectedServiceRuntime")
	if err := os.MkdirAll(storageRoot, 0o700); err != nil {
		t.Fatalf("create service storage root: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create service runtime marker root: %v", err)
	}
	content := []byte("Synthetic service restart fixture.\n")
	digest := sha256.Sum256(content)
	first, err := newWorkbenchRuntimeWithStorageRoot(storageRoot, "127.0.0.1:8787", "http://localhost:8787")
	if err != nil {
		t.Fatalf("newWorkbenchRuntimeWithStorageRoot(%q) error = %v", storageRoot, err)
	}
	source := execution.SyntheticSessionSource{
		SourceID:    "src_service_restart_synthetic",
		Filename:    "synthetic-agreement.txt",
		ContentType: "text/plain; charset=utf-8",
		Content:     content,
		ByteLength:  len(content),
		SHA256:      hex.EncodeToString(digest[:]),
		CreatedAt:   time.Now().UTC().Format(time.RFC3339Nano),
	}
	if _, err := first.ledger.ImportSyntheticSessionSource(context.Background(), source, "pending", true); err != nil {
		_ = first.Close()
		t.Fatalf("persist synthetic source in service runtime: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first service runtime: %v", err)
	}

	second, err := newWorkbenchRuntimeWithStorageRoot(storageRoot, "127.0.0.1:8787", "http://localhost:8787")
	if err != nil {
		t.Fatalf("reopen service runtime from %q: %v", storageRoot, err)
	}
	t.Cleanup(func() {
		if err := second.Close(); err != nil {
			t.Errorf("close recovered service runtime: %v", err)
		}
	})
	snapshot, err := second.ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil {
		t.Fatalf("read recovered synthetic source frontier: %v", err)
	}
	if len(snapshot.Sources) != 1 || snapshot.Sources[0].SourceID != source.SourceID || snapshot.Sources[0].ExtractionState != "pending" {
		t.Fatalf("recovered service source frontier = %#v, want the exact pending synthetic source", snapshot.Sources)
	}
	boundary := httptest.NewRecorder()
	second.api.ServeHTTP(boundary, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/security-boundary", nil))
	if boundary.Code != http.StatusOK || !strings.Contains(boundary.Body.String(), `"runtime_mode":"windows-separate-service-unqualified"`) {
		t.Fatalf("service security boundary = %d %s, want explicit unqualified Windows service status", boundary.Code, boundary.Body.String())
	}
	if _, err := os.Stat(filepath.Join(storageRoot, "execution.db")); err != nil {
		t.Fatalf("service execution database at %q: %v", filepath.Join(storageRoot, "execution.db"), err)
	}
}

func TestServiceRuntimeExposesOnlyBoundedOwnerBootstrapAndRecoversItsStore(t *testing.T) {
	serviceRoot := t.TempDir()
	storageRoot := filepath.Join(serviceRoot, "BHGProtectedService")
	markerRoot := filepath.Join(serviceRoot, "BHGProtectedServiceRuntime")
	if err := os.MkdirAll(storageRoot, 0o700); err != nil {
		t.Fatalf("create service storage root: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create service marker root: %v", err)
	}
	first, err := newWorkbenchRuntimeWithStorageRoots(storageRoot, markerRoot, "127.0.0.1:8787", "http://localhost:8787")
	if err != nil {
		t.Fatalf("open first service runtime: %v", err)
	}
	statusRequest := authenticatedPackagedRequest(http.MethodGet, "/api/v1/owner-verification/status", "")
	status := httptest.NewRecorder()
	first.api.ServeHTTP(status, statusRequest)
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"available":true`) || !strings.Contains(status.Body.String(), `"enrolled":false`) ||
		!strings.Contains(status.Body.String(), `"rp_id":"localhost"`) || !strings.Contains(status.Body.String(), `"origin":"http://localhost:8787"`) {
		_ = first.Close()
		t.Fatalf("service owner-verification status = %d %s, want available, unenrolled, and bound to the packaged localhost origin", status.Code, status.Body.String())
	}
	registration := httptest.NewRecorder()
	first.api.ServeHTTP(registration, authenticatedPackagedRequest(http.MethodPost, "/api/v1/owner-verification/enrollment/options", ""))
	if registration.Code != http.StatusOK || !strings.Contains(registration.Body.String(), `"userVerification":"required"`) {
		_ = first.Close()
		t.Fatalf("service owner enrollment options = %d %s, want UV-required challenge", registration.Code, registration.Body.String())
	}
	locked := httptest.NewRecorder()
	first.api.ServeHTTP(locked, authenticatedPackagedRequest(http.MethodGet, "/api/v1/workbench", ""))
	if locked.Code != http.StatusConflict || !strings.Contains(locked.Body.String(), "same-user process isolation") {
		t.Fatalf("service Workbench access = %d %s, want global private API still locked", locked.Code, locked.Body.String())
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first service runtime: %v", err)
	}

	second, err := newWorkbenchRuntimeWithStorageRoots(storageRoot, markerRoot, "127.0.0.1:8787", "http://localhost:8787")
	if err != nil {
		t.Fatalf("reopen service runtime: %v", err)
	}
	t.Cleanup(func() { _ = second.Close() })
	status = httptest.NewRecorder()
	second.api.ServeHTTP(status, authenticatedPackagedRequest(http.MethodGet, "/api/v1/owner-verification/status", ""))
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"available":true`) || !strings.Contains(status.Body.String(), `"enrolled":false`) {
		t.Fatalf("recovered owner-verification status = %d %s, want persistent empty enrollment store", status.Code, status.Body.String())
	}
}

func TestLegacyPackagedOriginCannotStartOwnerEnrollment(t *testing.T) {
	serviceRoot := t.TempDir()
	storageRoot := filepath.Join(serviceRoot, "BHGProtectedService")
	markerRoot := filepath.Join(serviceRoot, "BHGProtectedServiceRuntime")
	if err := os.MkdirAll(storageRoot, 0o700); err != nil {
		t.Fatalf("create service storage root: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create service marker root: %v", err)
	}
	runtime, err := newWorkbenchRuntimeWithStorageRoots(storageRoot, markerRoot, "127.0.0.1:8787", "http://localhost:8787")
	if err != nil {
		t.Fatalf("open service runtime with packaged localhost origin: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close service runtime: %v", err)
		}
	})

	legacy := authenticatedPackagedRequest(http.MethodPost, "/api/v1/owner-verification/enrollment/options", "")
	legacy.Header.Set("Origin", "https://bhg.local")
	legacyResponse := httptest.NewRecorder()
	runtime.api.ServeHTTP(legacyResponse, legacy)
	if legacyResponse.Code != http.StatusForbidden {
		t.Fatalf("owner enrollment with certificate-error origin = %d %s; want 403 before a ceremony starts", legacyResponse.Code, legacyResponse.Body.String())
	}

	currentResponse := httptest.NewRecorder()
	runtime.api.ServeHTTP(currentResponse, authenticatedPackagedRequest(http.MethodPost, "/api/v1/owner-verification/enrollment/options", ""))
	if currentResponse.Code != http.StatusOK || !strings.Contains(currentResponse.Body.String(), `"userVerification":"required"`) {
		t.Fatalf("owner enrollment with packaged localhost origin = %d %s; want UV-required options", currentResponse.Code, currentResponse.Body.String())
	}
}

func TestProductRuntimeUsesProtectedLedgerOpenerWithoutPlaintextFallback(t *testing.T) {
	serviceRoot := t.TempDir()
	storageRoot := filepath.Join(serviceRoot, "BHGProtectedService")
	markerRoot := filepath.Join(serviceRoot, "BHGProtectedServiceRuntime")
	if err := os.MkdirAll(storageRoot, 0o700); err != nil {
		t.Fatalf("create service storage root: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create service marker root: %v", err)
	}
	openErr := errors.New("synthetic protected-ledger refusal")
	var openerCalls int
	runtime, err := newWorkbenchRuntimeWithStorageRootsAndExecutionLedgerOpener(
		storageRoot,
		markerRoot,
		"127.0.0.1:8787",
		func(gotStorageRoot, gotMarkerRoot string) (*execution.Ledger, error) {
			openerCalls++
			if gotStorageRoot != storageRoot || gotMarkerRoot != markerRoot {
				t.Errorf("product ledger opener roots = %q / %q, want %q / %q", gotStorageRoot, gotMarkerRoot, storageRoot, markerRoot)
			}
			return nil, openErr
		},
		"http://localhost:8787",
	)
	if err != nil {
		t.Fatalf("newWorkbenchRuntimeWithStorageRootsAndExecutionLedgerOpener() error = %v, want runtime with unavailable ledger state", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close product runtime: %v", err)
		}
	})
	if openerCalls != 1 {
		t.Fatalf("product execution ledger opener calls = %d, want 1", openerCalls)
	}
	if !errors.Is(runtime.ledgerErr, openErr) || runtime.ledger != nil {
		t.Fatalf("product ledger after protected opener refusal = ledger %v, error %v; want nil ledger and retained cause", runtime.ledger, runtime.ledgerErr)
	}
	if _, err := os.Lstat(filepath.Join(storageRoot, "execution.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("product runtime plaintext fallback at execution.db = %v, want no file", err)
	}
	status, err := executionLedgerHealthStatus(context.Background(), runtime.ledger, runtime.ledgerErr)
	if err != nil || status != "unavailable" {
		t.Fatalf("product execution ledger status after protected opener refusal = %q, %v; want unavailable, nil", status, err)
	}
}

func authenticatedPackagedRequest(method, path, body string) *http.Request {
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
	request.Header.Set("Origin", "http://localhost:8787")
	broker := verifiedtransport.PackagedBrokerPipeClient{PID: 9876, PackageFamily: "DarthCeltic.BHG_synthetic"}
	return request.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(request.Context(), broker))
}

func TestLocalDevEndpointsFromEnvDefaultsToLoopback(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "")
	t.Setenv("BHG_UI_ORIGIN", "")
	t.Setenv("BHG_UI_ORIGINS", "")
	listenAddr, uiOrigins, err := localDevEndpointsFromEnv()
	if err != nil {
		t.Fatalf("localDevEndpointsFromEnv() error = %v", err)
	}
	if listenAddr != "127.0.0.1:8787" || strings.Join(uiOrigins, ",") != "http://127.0.0.1:5173,http://127.0.0.1:5174" {
		t.Fatalf("local endpoints = %q / %q, want both default loopback apps", listenAddr, strings.Join(uiOrigins, ","))
	}
}

func TestLocalDevEndpointsFromEnvAllowsAlternateLoopbackPorts(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:8788")
	t.Setenv("BHG_UI_ORIGIN", "http://127.0.0.1:5175")
	t.Setenv("BHG_UI_ORIGINS", "")
	listenAddr, uiOrigins, err := localDevEndpointsFromEnv()
	if err != nil {
		t.Fatalf("localDevEndpointsFromEnv() error = %v", err)
	}
	if listenAddr != "127.0.0.1:8788" || strings.Join(uiOrigins, ",") != "http://127.0.0.1:5175" {
		t.Fatalf("local endpoints = %q / %q, want configured loopback endpoint", listenAddr, strings.Join(uiOrigins, ","))
	}
}

func TestLocalDevEndpointsFromEnvAllowsConfiguredAppOrigins(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:8788")
	t.Setenv("BHG_UI_ORIGIN", "http://127.0.0.1:5175")
	t.Setenv("BHG_UI_ORIGINS", "http://127.0.0.1:5175, http://127.0.0.1:5176")
	listenAddr, uiOrigins, err := localDevEndpointsFromEnv()
	if err != nil {
		t.Fatalf("localDevEndpointsFromEnv() error = %v", err)
	}
	if listenAddr != "127.0.0.1:8788" || strings.Join(uiOrigins, ",") != "http://127.0.0.1:5175,http://127.0.0.1:5176" {
		t.Fatalf("local endpoints = %q / %q, want two configured loopback origins", listenAddr, strings.Join(uiOrigins, ","))
	}
}

func TestLocalDevEndpointsFromEnvRejectsNonLoopbackAndMalformedEndpoints(t *testing.T) {
	tests := []struct {
		name       string
		listenAddr string
		uiOrigin   string
	}{
		{name: "wildcard listen", listenAddr: "0.0.0.0:8788", uiOrigin: "http://127.0.0.1:5175"},
		{name: "hostname listen", listenAddr: "localhost:8788", uiOrigin: "http://127.0.0.1:5175"},
		{name: "zero listen port", listenAddr: "127.0.0.1:0", uiOrigin: "http://127.0.0.1:5175"},
		{name: "remote origin", listenAddr: "127.0.0.1:8788", uiOrigin: "https://example.com"},
		{name: "origin path", listenAddr: "127.0.0.1:8788", uiOrigin: "http://127.0.0.1:5175/path"},
		{name: "invalid origin port", listenAddr: "127.0.0.1:8788", uiOrigin: "http://127.0.0.1:65536"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("BHG_LISTEN_ADDR", test.listenAddr)
			t.Setenv("BHG_UI_ORIGIN", test.uiOrigin)
			t.Setenv("BHG_UI_ORIGINS", "")
			if _, _, err := localDevEndpointsFromEnv(); err == nil || !strings.Contains(err.Error(), "127.0.0.1") {
				t.Fatalf("localDevEndpointsFromEnv() error = %v, want loopback validation failure", err)
			}
		})
	}
}
