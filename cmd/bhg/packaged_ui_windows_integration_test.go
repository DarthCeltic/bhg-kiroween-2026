//go:build windows && windowsisolationintegration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
)

func TestInstalledPackagedUIUsesVerifiedBrokerPipe(t *testing.T) {
	packageFamilyName := strings.TrimSpace(os.Getenv("BHG_ISOLATION_PROBE_PFN"))
	appUserModelID := strings.TrimSpace(os.Getenv("BHG_PACKAGED_UI_AUMID"))
	if packageFamilyName == "" || appUserModelID == "" {
		t.Skip("register the synthetic BHG app host with scripts/test-windows-isolation-package.ps1")
	}

	packageSID, err := windowsisolation.DeriveAppContainerSIDForPackageFamily(packageFamilyName)
	if err != nil {
		t.Fatalf("derive synthetic package SID: %v", err)
	}
	pipe, err := windowsisolation.NewPackagePipe(packageSID)
	if err != nil {
		t.Fatalf("create package-scoped UI pipe: %v", err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package-scoped UI pipe: %v", err)
		}
	})

	configRoot := t.TempDir()
	t.Setenv("APPDATA", configRoot)
	t.Setenv("XDG_CONFIG_HOME", configRoot)
	runtime, err := newWorkbenchRuntime("127.0.0.1:8787", api.PackagedUIOrigin)
	if err != nil {
		t.Fatalf("create shared BHG application runtime: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close shared BHG application runtime: %v", err)
		}
	})

	packageProfile, err := windowsisolation.AppContainerProfileFolderPath(packageSID)
	if err != nil {
		t.Fatalf("resolve synthetic AppContainer profile: %v", err)
	}
	testDirectory := filepath.Join(packageProfile, "Temp")
	if err := os.MkdirAll(testDirectory, 0o700); err != nil {
		t.Fatalf("prepare synthetic package test directory: %v", err)
	}
	reportPath := filepath.Join(testDirectory, fmt.Sprintf("bhg-ui-acceptance-%d.json", time.Now().UnixNano()))
	t.Cleanup(func() {
		if err := os.Remove(reportPath); err != nil && !os.IsNotExist(err) {
			t.Errorf("remove synthetic UI acceptance report: %v", err)
		}
	})

	process, err := windowsisolation.LaunchPackagedAppContainer(
		packageFamilyName,
		appUserModelID,
		[]string{pipe.Name(), "--acceptance-smoke", reportPath},
	)
	if err != nil {
		t.Fatalf("launch AppContainer WebView2 host: %v", err)
	}
	t.Cleanup(func() {
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := process.Wait(waitCtx); err != nil {
			_ = process.Terminate(1)
			t.Errorf("wait for packaged UI host cleanup: %v", err)
		}
		if err := process.Close(); err != nil {
			t.Errorf("close packaged UI process binding: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	testStarted := time.Now()
	var cookieBridgeRequestCount atomic.Int32
	var cookieBridgeRequestsWithoutClose atomic.Int32
	var weatherProbeRequestCount atomic.Int32
	var noVaultPreflightProbeRequestCount atomic.Int32
	var noVaultInitializeProbeRequestCount atomic.Int32
	server := &http.Server{
		Handler: http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
			t.Logf("verified WebView2 request: method=%s path=%s connection=%q close=%t", request.Method, request.URL.RequestURI(), request.Header.Get("Connection"), request.Close)
			switch request.URL.Path {
			case "/api/v1/weather/hourly":
				weatherProbeRequestCount.Add(1)
			case "/api/v1/storage/first-run/portable-preflight":
				noVaultPreflightProbeRequestCount.Add(1)
			case "/api/v1/storage/first-run/initialize-empty":
				noVaultInitializeProbeRequestCount.Add(1)
			}
			if servePackagedUIRequestHeaderProbe(response, request) {
				return
			}
			if request.URL.Path == "/api/v1/_acceptance/cookie-bridge" {
				cookieBridgeRequestCount.Add(1)
				if !request.Close {
					cookieBridgeRequestsWithoutClose.Add(1)
				}
				name := request.URL.Query().Get("name")
				_, cookieErr := request.Cookie(name)
				nameValid := strings.HasPrefix(name, "bhg_cookie_probe_") && len(name) <= 80 && !strings.ContainsAny(name, ";=, \t\r\n")
				t.Logf("synthetic WebView2 cookie probe: method=%q phase=%q name_length=%d name_valid=%t request_cookie_received=%t", request.Method, request.URL.Query().Get("phase"), len(name), nameValid, cookieErr == nil)
			}
			if servePackagedUICookieBridgeProbe(response, request) {
				return
			}
			runtime.handler.ServeHTTP(response, request)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       5 * time.Second,
		MaxHeaderBytes:    64 * 1024,
		ConnState: func(connection net.Conn, state http.ConnState) {
			t.Logf("verified WebView2 HTTP connection: elapsed=%s remote=%s state=%s", time.Since(testStarted).Round(time.Millisecond), connection.RemoteAddr(), state)
		},
	}
	serveResult := make(chan error, 1)
	requestLines := &packagedUIRequestLineCapture{}
	go func() {
		serveResult <- pipe.ServeHTTPWithReadObserver(ctx, process, server, requestLines.Observe)
	}()

	reportBytes := waitForPackagedUIReport(t, ctx, reportPath)
	var report struct {
		Origin                         string `json:"origin"`
		Path                           string `json:"path"`
		View                           string `json:"view"`
		Title                          string `json:"title"`
		UIRoot                         bool   `json:"uiRoot"`
		LogoLoaded                     bool   `json:"logoLoaded"`
		LogoSrc                        string `json:"logoSrc"`
		Theme                          string `json:"theme"`
		SecurityStatus                 int    `json:"securityStatus"`
		OwnerVerificationStatus        int    `json:"ownerVerificationStatus"`
		OwnerVerificationAvailable     bool   `json:"ownerVerificationAvailable"`
		OwnerEnrollmentOptionsStatus   int    `json:"ownerEnrollmentOptionsStatus"`
		OwnerPanelRendered             bool   `json:"ownerPanelRendered"`
		OwnerPanelTitle                string `json:"ownerPanelTitle"`
		OwnerPanelText                 string `json:"ownerPanelText"`
		OwnerPanelEnrollmentReady      bool   `json:"ownerPanelEnrollmentReady"`
		OwnerPanelStatusMatchesService bool   `json:"ownerPanelStatusMatchesService"`
		CookieBridge                   struct {
			Error                           string `json:"error"`
			Phase                           string `json:"phase"`
			FirstStatus                     int    `json:"first_status"`
			SecondStatus                    int    `json:"second_status"`
			RequestCookieForwarded          bool   `json:"request_cookie_forwarded"`
			SetCookieRoundTrip              bool   `json:"set_cookie_round_trip"`
			HTTPOnlyCookieHidden            bool   `json:"http_only_cookie_hidden"`
			UnrelatedOwnerStartedBlocked    bool   `json:"unrelated_owner_started_blocked"`
			UnrelatedRecoveryKeyBlocked     bool   `json:"unrelated_recovery_key_blocked"`
			WeatherStatus                   int    `json:"weather_status"`
			WeatherOwnerStartedForwarded    bool   `json:"weather_owner_started_forwarded"`
			WeatherRequestBodyForwarded     bool   `json:"weather_request_body_forwarded"`
			WeatherExternalProviderTraffic  bool   `json:"weather_external_provider_traffic"`
			PreflightStatus                 int    `json:"preflight_status"`
			PreflightOwnerStartedForwarded  bool   `json:"preflight_owner_started_forwarded"`
			PreflightRecoveryKeyForwarded   bool   `json:"preflight_recovery_key_forwarded"`
			InitializeStatus                int    `json:"initialize_status"`
			InitializeOwnerStartedForwarded bool   `json:"initialize_owner_started_forwarded"`
			InitializeRecoveryKeyBlocked    bool   `json:"initialize_recovery_key_blocked"`
		} `json:"cookieBridge"`
		CookieBridgeBrowserMethod    string `json:"cookieBridgeBrowserMethod"`
		CookieBridgeBrowserPath      string `json:"cookieBridgeBrowserPath"`
		CookieBridgeWireMethod       string `json:"cookieBridgeWireMethod"`
		CookieBridgeWirePath         string `json:"cookieBridgeWirePath"`
		WorkbenchBundleBrowserMethod string `json:"workbenchBundleBrowserMethod"`
		WorkbenchBundleBrowserPath   string `json:"workbenchBundleBrowserPath"`
		WorkbenchBundleWireMethod    string `json:"workbenchBundleWireMethod"`
		WorkbenchBundleWirePath      string `json:"workbenchBundleWirePath"`
		CookieBridgeReadMethod       string `json:"-"`
		CookieBridgeReadPath         string `json:"-"`
		WorkbenchBundleReadMethod    string `json:"-"`
		WorkbenchBundleReadPath      string `json:"-"`
		FailureStage                 string `json:"failureStage"`
		FailureError                 string `json:"failureError"`
		FailureMessage               string `json:"failureMessage"`
		RuntimeMode                  string `json:"runtimeMode"`
		SensitiveAvailable           bool   `json:"sensitiveAvailable"`
		WorkbenchStatus              int    `json:"workbenchStatus"`
		BridgeFailure                string `json:"bridgeFailure"`
		BridgeRequest                string `json:"bridgeRequest"`
		BrokerConnectionClose        *bool  `json:"brokerConnectionClose"`
		PipeConnectCount             int    `json:"pipeConnectCount"`
		WorkbenchBody                string `json:"workbenchBody"`
		Error                        string `json:"error"`
	}
	if err := json.Unmarshal(reportBytes, &report); err != nil {
		t.Fatalf("decode WebView2 acceptance report %q: %v", reportBytes, err)
	}
	report.CookieBridgeReadMethod, report.CookieBridgeReadPath,
		report.WorkbenchBundleReadMethod, report.WorkbenchBundleReadPath = requestLines.Snapshot()
	if report.Error != "" {
		t.Fatalf("packaged UI acceptance failed: report=%+v incomplete_bridge_requests=%s", report, packagedUIIncompleteBridgeRequests(reportBytes))
	}
	if report.Origin != api.PackagedUIOrigin || report.Path != "/commitments/" || report.View != "workbench" || !report.UIRoot || !report.LogoLoaded ||
		(!strings.HasPrefix(report.LogoSrc, api.PackagedUIOrigin+"/commitments/assets/") && report.LogoSrc != "inline-bhg-mark-svg") || report.Theme == "" || report.SecurityStatus != http.StatusOK {
		t.Fatalf("packaged app shell did not render through the verified bridge: %+v", report)
	}
	if report.RuntimeMode != "unpackaged-development" || report.SensitiveAvailable || report.WorkbenchStatus != http.StatusConflict {
		t.Fatalf("synthetic package protected-workflow and bridge result = %+v, want locked conflict without bridge failure", report)
	}
	if report.OwnerVerificationStatus != http.StatusOK || !report.OwnerPanelRendered || report.OwnerPanelTitle != "Owner verification and recovery" || !report.OwnerPanelStatusMatchesService ||
		report.OwnerPanelEnrollmentReady || report.OwnerVerificationAvailable || report.OwnerEnrollmentOptionsStatus != http.StatusConflict ||
		!strings.Contains(report.OwnerPanelText, "Owner verification is available only through the installed BHG broker and service. This development runtime stays locked.") ||
		strings.Contains(report.OwnerPanelText, "Set up Windows Hello or a security key") {
		t.Fatalf("rendered owner panel does not match the live unavailable service status: %+v", report)
	}
	if !report.CookieBridge.RequestCookieForwarded || !report.CookieBridge.SetCookieRoundTrip || !report.CookieBridge.HTTPOnlyCookieHidden ||
		!report.CookieBridge.UnrelatedOwnerStartedBlocked || !report.CookieBridge.UnrelatedRecoveryKeyBlocked ||
		report.CookieBridge.WeatherStatus != http.StatusOK || !report.CookieBridge.WeatherOwnerStartedForwarded ||
		!report.CookieBridge.WeatherRequestBodyForwarded || report.CookieBridge.WeatherExternalProviderTraffic ||
		report.CookieBridge.PreflightStatus != http.StatusOK || !report.CookieBridge.PreflightOwnerStartedForwarded ||
		!report.CookieBridge.PreflightRecoveryKeyForwarded || report.CookieBridge.InitializeStatus != http.StatusOK ||
		!report.CookieBridge.InitializeOwnerStartedForwarded || !report.CookieBridge.InitializeRecoveryKeyBlocked {
		t.Fatalf("packaged bridge did not keep explicit-read and recovery headers route-scoped while forwarding weather and first-run requests: %+v", report.CookieBridge)
	}
	if weatherProbeRequestCount.Load() != 1 || noVaultPreflightProbeRequestCount.Load() != 1 || noVaultInitializeProbeRequestCount.Load() != 1 {
		t.Fatalf("packaged bridge request probes = weather %d, preflight %d, initialize %d; want one each and no provider calls", weatherProbeRequestCount.Load(), noVaultPreflightProbeRequestCount.Load(), noVaultInitializeProbeRequestCount.Load())
	}
	if report.CookieBridgeBrowserMethod != http.MethodGet || report.CookieBridgeBrowserPath != "/api/v1/_acceptance/cookie-bridge" ||
		report.CookieBridgeWireMethod != http.MethodGet || report.CookieBridgeWirePath != report.CookieBridgeBrowserPath {
		t.Fatalf("cookie probe method/path changed between WebView2 and the AppHost named-pipe write: browser=%s %s pipe=%s %s", report.CookieBridgeBrowserMethod, report.CookieBridgeBrowserPath, report.CookieBridgeWireMethod, report.CookieBridgeWirePath)
	}
	if cookieBridgeRequestCount.Load() < 2 || cookieBridgeRequestsWithoutClose.Load() != 0 {
		t.Fatalf("packaged broker did not close each HTTP connection before re-arming the named pipe: cookie_requests=%d without_connection_close=%d", cookieBridgeRequestCount.Load(), cookieBridgeRequestsWithoutClose.Load())
	}
	if report.CookieBridgeReadMethod != http.MethodGet || report.CookieBridgeReadPath != report.CookieBridgeBrowserPath {
		t.Fatalf("cookie probe method/path changed between the AppHost named-pipe write and bytes returned by VerifiedPipe.Read: client=%s %s read=%s %s", report.CookieBridgeWireMethod, report.CookieBridgeWirePath, report.CookieBridgeReadMethod, report.CookieBridgeReadPath)
	}
	if report.WorkbenchBundleBrowserMethod != http.MethodGet || report.WorkbenchBundleWireMethod != http.MethodGet ||
		!strings.HasPrefix(report.WorkbenchBundleBrowserPath, "/commitments/assets/index-") || !strings.HasSuffix(report.WorkbenchBundleBrowserPath, ".js") ||
		report.WorkbenchBundleWirePath != report.WorkbenchBundleBrowserPath {
		t.Fatalf("Workbench bundle method/path changed between WebView2 and the AppHost named-pipe write: browser=%s %s pipe=%s %s", report.WorkbenchBundleBrowserMethod, report.WorkbenchBundleBrowserPath, report.WorkbenchBundleWireMethod, report.WorkbenchBundleWirePath)
	}
	if report.WorkbenchBundleReadMethod != http.MethodGet || report.WorkbenchBundleReadPath != report.WorkbenchBundleBrowserPath {
		t.Fatalf("Workbench bundle method/path changed between the AppHost named-pipe write and bytes returned by VerifiedPipe.Read: client=%s %s read=%s %s", report.WorkbenchBundleWireMethod, report.WorkbenchBundleWirePath, report.WorkbenchBundleReadMethod, report.WorkbenchBundleReadPath)
	}
	if report.PipeConnectCount < 2 {
		t.Fatalf("packaged WebView2 pipe connections = %d, want at least 2 after explicit per-request HTTP close", report.PipeConnectCount)
	}

	exitCode, err := process.Wait(ctx)
	if err != nil || exitCode != 0 {
		t.Fatalf("packaged WebView2 host exit = (%d, %v), want (0, nil)", exitCode, err)
	}
	select {
	case err := <-serveResult:
		if err != nil {
			t.Fatalf("serve WebView2 requests through the verified pipe: %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("verified pipe server did not close after the UI host exited: %v", ctx.Err())
	}
	t.Logf("packaged WebView2 acceptance: origin=%s path=%s view=%s title=%q theme=%s logo_loaded=%t logo_src=%s public_boundary=%d protected_workbench=%d owner_panel_rendered=%t owner_panel_title=%q owner_available=%t owner_enrollment_options=%d owner_panel_enrollment_ready=%t cookie_browser=%s:%s cookie_apphost=%s:%s cookie_verified_pipe_read=%s:%s bundle_browser=%s:%s bundle_apphost=%s:%s bundle_verified_pipe_read=%s:%s cookie_request_forwarded=%t cookie_set_cookie_round_trip=%t httponly_hidden=%t owner_panel_text=%q pipe_connects=%d bridge_failure=%q", report.Origin, report.Path, report.View, report.Title, report.Theme, report.LogoLoaded, report.LogoSrc, report.SecurityStatus, report.WorkbenchStatus, report.OwnerPanelRendered, report.OwnerPanelTitle, report.OwnerVerificationAvailable, report.OwnerEnrollmentOptionsStatus, report.OwnerPanelEnrollmentReady, report.CookieBridgeBrowserMethod, report.CookieBridgeBrowserPath, report.CookieBridgeWireMethod, report.CookieBridgeWirePath, report.CookieBridgeReadMethod, report.CookieBridgeReadPath, report.WorkbenchBundleBrowserMethod, report.WorkbenchBundleBrowserPath, report.WorkbenchBundleWireMethod, report.WorkbenchBundleWirePath, report.WorkbenchBundleReadMethod, report.WorkbenchBundleReadPath, report.CookieBridge.RequestCookieForwarded, report.CookieBridge.SetCookieRoundTrip, report.CookieBridge.HTTPOnlyCookieHidden, report.OwnerPanelText, report.PipeConnectCount, report.BridgeFailure)
}

func servePackagedUIRequestHeaderProbe(response http.ResponseWriter, request *http.Request) bool {
	path := request.URL.Path
	if path != "/api/v1/weather/hourly" && path != "/api/v1/storage/first-run/portable-preflight" &&
		path != "/api/v1/storage/first-run/initialize-empty" {
		return false
	}
	response.Header().Set("Cache-Control", "no-store")
	response.Header().Set("Content-Type", "application/json")
	if request.Method != http.MethodPost {
		http.Error(response, "synthetic packaged bridge probe accepts POST only", http.StatusMethodNotAllowed)
		return true
	}
	body, _ := io.ReadAll(io.LimitReader(request.Body, 1024))
	ownerStarted := request.Header.Get("X-BHG-Owner-Started") == "true"
	recoveryKey := request.Header.Get("X-BHG-Recovery-Key")
	switch path {
	case "/api/v1/weather/hourly":
		_ = json.NewEncoder(response).Encode(map[string]any{
			"owner_started_forwarded":   ownerStarted,
			"request_body_forwarded":    len(body) > 0,
			"external_provider_traffic": false,
		})
	case "/api/v1/storage/first-run/portable-preflight":
		_ = json.NewEncoder(response).Encode(map[string]bool{
			"owner_started_forwarded": ownerStarted,
			"recovery_key_forwarded":  len(recoveryKey) == 64 && strings.Trim(recoveryKey, "a") == "",
		})
	case "/api/v1/storage/first-run/initialize-empty":
		_ = json.NewEncoder(response).Encode(map[string]bool{
			"owner_started_forwarded":     ownerStarted,
			"recovery_key_header_blocked": recoveryKey == "",
		})
	}
	return true
}

func servePackagedUICookieBridgeProbe(response http.ResponseWriter, request *http.Request) bool {
	if request.URL.Path != "/api/v1/_acceptance/cookie-bridge" {
		return false
	}
	response.Header().Set("Cache-Control", "no-store")
	response.Header().Set("Content-Type", "application/json")
	if request.Method != http.MethodGet {
		http.Error(response, "synthetic cookie bridge probe accepts GET only", http.StatusMethodNotAllowed)
		return true
	}
	name := request.URL.Query().Get("name")
	if !strings.HasPrefix(name, "bhg_cookie_probe_") || len(name) > 80 || strings.ContainsAny(name, ";=, \t\r\n") {
		http.Error(response, "synthetic cookie bridge probe name is invalid", http.StatusBadRequest)
		return true
	}
	switch request.URL.Query().Get("phase") {
	case "first":
		cookie, err := request.Cookie(name)
		response.Header().Add("Set-Cookie", (&http.Cookie{
			Name: name + "_http_only", Value: "round-trip", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
		}).String())
		_ = json.NewEncoder(response).Encode(map[string]bool{
			"request_cookie_received":      err == nil && cookie.Value == "request-cookie",
			"owner_started_header_blocked": request.Header.Get("X-BHG-Owner-Started") == "",
			"recovery_key_header_blocked":  request.Header.Get("X-BHG-Recovery-Key") == "",
		})
	case "second":
		cookie, err := request.Cookie(name + "_http_only")
		response.Header().Add("Set-Cookie", (&http.Cookie{
			Name: name + "_http_only", Value: "", Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
		}).String())
		_ = json.NewEncoder(response).Encode(map[string]bool{
			"http_only_cookie_received":    err == nil && cookie.Value == "round-trip",
			"owner_started_header_blocked": request.Header.Get("X-BHG-Owner-Started") == "",
			"recovery_key_header_blocked":  request.Header.Get("X-BHG-Recovery-Key") == "",
		})
	default:
		http.Error(response, "synthetic cookie bridge probe phase is invalid", http.StatusBadRequest)
	}
	return true
}

func TestPackagedUICookieBridgeProbeRoundTrip(t *testing.T) {
	name := "bhg_cookie_probe_focused_test"
	firstRequest := httptest.NewRequest(http.MethodGet, "/api/v1/_acceptance/cookie-bridge?name="+name+"&phase=first", nil)
	firstRequest.AddCookie(&http.Cookie{Name: name, Value: "request-cookie"})
	firstResponse := httptest.NewRecorder()
	if !servePackagedUICookieBridgeProbe(firstResponse, firstRequest) {
		t.Fatal("cookie bridge probe handler did not recognize its test path")
	}
	if firstResponse.Code != http.StatusOK || !strings.Contains(firstResponse.Body.String(), `"request_cookie_received":true`) {
		t.Fatalf("first cookie probe response = %d %s, want forwarded request cookie", firstResponse.Code, firstResponse.Body.String())
	}
	issuedCookies := firstResponse.Result().Cookies()
	if len(issuedCookies) != 1 || issuedCookies[0].Name != name+"_http_only" || !issuedCookies[0].Secure || !issuedCookies[0].HttpOnly || issuedCookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("first cookie probe Set-Cookie = %+v, want Secure, HttpOnly, SameSite=Strict", issuedCookies)
	}

	secondRequest := httptest.NewRequest(http.MethodGet, "/api/v1/_acceptance/cookie-bridge?name="+name+"&phase=second", nil)
	secondRequest.AddCookie(issuedCookies[0])
	secondResponse := httptest.NewRecorder()
	if !servePackagedUICookieBridgeProbe(secondResponse, secondRequest) {
		t.Fatal("cookie bridge probe handler did not recognize its follow-up path")
	}
	if secondResponse.Code != http.StatusOK || !strings.Contains(secondResponse.Body.String(), `"http_only_cookie_received":true`) {
		t.Fatalf("second cookie probe response = %d %s, want the prior HttpOnly cookie", secondResponse.Code, secondResponse.Body.String())
	}
}

func waitForPackagedUIReport(t *testing.T, ctx context.Context, path string) []byte {
	t.Helper()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	var incompleteSince time.Time
	var incompleteReport []byte
	for {
		if report, err := os.ReadFile(path); err == nil {
			if len(report) > 0 && json.Valid(report) {
				return report
			}
			if incompleteSince.IsZero() {
				incompleteSince = time.Now()
			}
			incompleteReport = report
			if time.Since(incompleteSince) >= 5*time.Second {
				t.Fatalf("packaged UI acceptance report remained empty or invalid JSON for %s: bytes=%q", time.Since(incompleteSince).Round(time.Millisecond), incompleteReport)
			}
		} else if !os.IsNotExist(err) {
			t.Fatalf("read packaged UI acceptance report: %v", err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("packaged UI host did not retain a complete acceptance report: %v; last incomplete bytes=%q", ctx.Err(), incompleteReport)
		case <-ticker.C:
		}
	}
}

func TestWaitForPackagedUIReportWaitsForCompleteJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acceptance-report.json")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	writeResult := make(chan error, 1)
	go func() {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			writeResult <- err
			return
		}
		time.Sleep(100 * time.Millisecond)
		writeResult <- os.WriteFile(path, []byte(`{"complete":true}`), 0o600)
	}()

	report := waitForPackagedUIReport(t, ctx, path)
	if err := <-writeResult; err != nil {
		t.Fatalf("complete acceptance report: %v", err)
	}
	if string(report) != `{"complete":true}` {
		t.Fatalf("acceptance report = %q, want complete JSON", report)
	}
}

// packagedUIIncompleteBridgeRequests returns the app host's per-request bridge diagnostics that did
// not complete, so a failed acceptance run shows the stage and HTTP error of the failing request.
func packagedUIIncompleteBridgeRequests(reportBytes []byte) string {
	var raw struct {
		Diagnostics []map[string]any `json:"bridgeRequestDiagnostics"`
	}
	if err := json.Unmarshal(reportBytes, &raw); err != nil {
		return fmt.Sprintf("unreadable: %v", err)
	}
	incomplete := make([]map[string]any, 0, len(raw.Diagnostics))
	for _, diagnostic := range raw.Diagnostics {
		if diagnostic["stage"] != "completed" {
			incomplete = append(incomplete, diagnostic)
		}
	}
	encoded, err := json.Marshal(incomplete)
	if err != nil {
		return fmt.Sprintf("unencodable: %v", err)
	}
	return string(encoded)
}
