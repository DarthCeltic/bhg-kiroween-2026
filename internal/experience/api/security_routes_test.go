package api

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

func TestPackagedUIOriginRequiresVerifiedPipeForReadsAndWrites(t *testing.T) {
	const coreAddress = "127.0.0.1:8787"
	core := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	localOnly := (&Handler{}).localOnly(core, coreAddress, packagedUIOrigin, "http://127.0.0.1:5173")
	client := verifiedtransport.PackagePipeClient{PID: 4321, AppContainerSID: "S-1-15-2-123"}
	verifiedPipe := verifiedtransport.WithVerifiedPackagePipeClient(localOnly, client)

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		request := httptest.NewRequest(method, "http://"+coreAddress+"/api/v1/workbench", nil)
		request.Header.Set("Origin", packagedUIOrigin)
		response := httptest.NewRecorder()
		localOnly.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden {
			t.Errorf("unverified packaged-origin %s = %d, want 403", method, response.Code)
		}

		request = httptest.NewRequest(method, "http://"+coreAddress+"/api/v1/workbench", nil)
		request.Header.Set("Origin", packagedUIOrigin)
		response = httptest.NewRecorder()
		verifiedPipe.ServeHTTP(response, request)
		if response.Code != http.StatusNoContent {
			t.Errorf("verified package-pipe %s = %d, want 204: %s", method, response.Code, response.Body.String())
		}
	}
}

func TestPackagedUIOriginAcceptsAuthenticatedBrokerPipeForReadsAndWrites(t *testing.T) {
	const coreAddress = "127.0.0.1:8787"
	core := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	localOnly := (&Handler{}).localOnly(core, coreAddress, packagedUIOrigin)
	broker := verifiedtransport.PackagedBrokerPipeClient{PID: 9876, PackageFamily: "DarthCeltic.BHG_synthetic"}

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		request := httptest.NewRequest(method, "http://"+coreAddress+"/api/v1/workbench", nil)
		request.Header.Set("Origin", packagedUIOrigin)
		request = request.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(request.Context(), broker))
		response := httptest.NewRecorder()
		localOnly.ServeHTTP(response, request)
		if response.Code != http.StatusNoContent {
			t.Errorf("authenticated broker-pipe packaged-origin %s = %d, want 204: %s", method, response.Code, response.Body.String())
		}
	}
}

func TestAPIProtectedRoutesFailClosedWithoutQualifiedBoundary(t *testing.T) {
	registry := (&Handler{}).apiRoutes()
	if len(registry) == 0 {
		t.Fatal("apiRoutes() returned no routes")
	}

	fixedSampleReads := map[string]bool{
		"GET /api/v1/weather/washington-monument/hourly": false,
		"GET /api/v1/traffic/nyc/sample-segment":         false,
	}
	seen := make(map[string]struct{}, len(registry))
	for _, route := range registry {
		if route.pattern == "" || route.handler == nil {
			t.Errorf("apiRoutes() contains incomplete route: %#v", route)
			continue
		}
		if _, duplicate := seen[route.pattern]; duplicate {
			t.Errorf("apiRoutes() repeats route %q", route.pattern)
		}
		seen[route.pattern] = struct{}{}

		switch route.policy {
		case apiRoutePublicMetadata:
			if route.pattern != "GET /api/v1/security-boundary" && route.pattern != "GET /api/v1/models/evaluations/policy" && route.pattern != "GET /api/v1/owner-verification/status" && route.pattern != "GET /api/v1/google-calendar/readiness" {
				t.Errorf("apiRoutes() exposes unexpected public route %q", route.pattern)
			}
		case apiRoutePublicFixedSampleRead:
			if _, expected := fixedSampleReads[route.pattern]; !expected {
				t.Errorf("apiRoutes() exposes unexpected anonymous fixed-sample read %q", route.pattern)
			} else {
				fixedSampleReads[route.pattern] = true
			}
		case apiRouteLocalExplicitRead:
			if route.pattern != "POST /api/v1/life-pulse/search" && route.pattern != "POST /api/v1/life-pulse/legislation" && route.pattern != "POST /api/v1/life-pulse/sports/schedule" && route.pattern != "POST /api/v1/life-pulse/sports/results" && route.pattern != "POST /api/v1/life-pulse/events" && route.pattern != "POST /api/v1/life-pulse/releases" && route.pattern != "POST /api/v1/life-pulse/weather-alerts" && route.pattern != "POST /api/v1/weather/hourly" && route.pattern != "POST /api/v1/planning-handoffs/session" && route.pattern != "POST /api/v1/planning-handoffs/session/consume" {
				t.Errorf("apiRoutes() exposes unexpected local owner-started public read %q", route.pattern)
			}
		case apiRouteOwnerVerified:
		case apiRouteExactOwnerAction:
		case apiRouteOwnerBootstrap:
		case apiRoutePackagedBrokerCallback:
		case apiRoutePackagedOwnerSessionRead:
		case apiRoutePackagedOwnerSessionWrite:
		case apiRoutePackagedExactOwnerAction:
		default:
			t.Errorf("apiRoutes() has no explicit access policy for %q", route.pattern)
		}
	}
	for route, found := range fixedSampleReads {
		if !found {
			t.Errorf("apiRoutes() is missing anonymous fixed-sample read %q", route)
		}
	}

	handler := newUnqualifiedTestHandler()
	pathParameter := regexp.MustCompile(`\{[^}]+\}`)
	for _, route := range registry {
		if route.policy != apiRouteOwnerVerified && route.policy != apiRouteExactOwnerAction && route.policy != apiRouteOwnerBootstrap && route.policy != apiRoutePackagedBrokerCallback && route.policy != apiRoutePackagedOwnerSessionRead && route.policy != apiRoutePackagedOwnerSessionWrite && route.policy != apiRoutePackagedExactOwnerAction {
			continue
		}

		method, pattern, found := strings.Cut(route.pattern, " ")
		if !found {
			t.Errorf("apiRoutes() route %q has no method/path separator", route.pattern)
			continue
		}
		path := pathParameter.ReplaceAllString(pattern, "synthetic-route-id")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, localWriteRequest(method, path, `{"synthetic":true}`))
		wantBoundaryMessage := "same-user process isolation"
		wantStatus := http.StatusConflict
		if route.policy == apiRouteOwnerBootstrap {
			wantBoundaryMessage = "service-owned owner verification"
		}
		if route.policy == apiRoutePackagedBrokerCallback {
			wantBoundaryMessage = "verified packaged broker pipe"
			wantStatus = http.StatusForbidden
		}
		if route.policy == apiRoutePackagedOwnerSessionRead || route.policy == apiRoutePackagedOwnerSessionWrite || route.policy == apiRoutePackagedExactOwnerAction {
			wantBoundaryMessage = "verified packaged broker"
			wantStatus = http.StatusForbidden
		}
		if response.Code != wantStatus || !strings.Contains(response.Body.String(), wantBoundaryMessage) {
			t.Errorf("unqualified request %s %s = %d %s, want 409 before route handling", method, path, response.Code, response.Body.String())
		}
	}
}

func TestPublicMetadataRoutesRemainAvailableWithoutOwnerAuthorization(t *testing.T) {
	handler := newUnqualifiedTestHandler()
	for _, path := range []string{
		"/api/v1/security-boundary",
		"/api/v1/models/evaluations/policy",
		"/api/v1/owner-verification/status",
		"/api/v1/google-calendar/readiness",
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+path, nil))
		if response.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want public metadata response 200: %s", path, response.Code, response.Body.String())
		}
	}
}

func TestUnqualifiedWindowsServiceReportsItsActualRuntimeAndKeepsProtectedRoutesLocked(t *testing.T) {
	handler := newHandlerWithSensitiveOwnerActionAuthorizer(
		evidence.NewStore(),
		agentcontext.NewWakeCoordinator(),
		authority.NewLocalModelGrantStore(),
		learning.NewOllama(),
		nil,
		NewUnqualifiedWindowsServiceOwnerActionAuthorizer(),
	)
	boundary := httptest.NewRecorder()
	handler.ServeHTTP(boundary, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/security-boundary", nil))
	wantStorage := `"protected_storage":"not-qualified"`
	if runtime.GOOS == "windows" {
		wantStorage = `"protected_storage":"service-owned-synthetic-only-unqualified"`
	}
	if boundary.Code != http.StatusOK ||
		!strings.Contains(boundary.Body.String(), `"runtime_mode":"windows-separate-service-unqualified"`) ||
		!strings.Contains(boundary.Body.String(), `"same_user_process_isolation":"component-only"`) ||
		!strings.Contains(boundary.Body.String(), `"execution_location":"current-host"`) ||
		!strings.Contains(boundary.Body.String(), wantStorage) {
		t.Fatalf("Windows service boundary = %d %s, want explicit unqualified service status", boundary.Code, boundary.Body.String())
	}
	protected := httptest.NewRecorder()
	handler.ServeHTTP(protected, localWriteRequest(http.MethodGet, "/api/v1/workbench", ""))
	if protected.Code != http.StatusConflict || !strings.Contains(protected.Body.String(), "same-user process isolation and OS-backed user verification") {
		t.Fatalf("protected workbench in unqualified service = %d %s, want fail-closed 409", protected.Code, protected.Body.String())
	}
}

func TestProtectedRoutesRemainBlockedOutsidePackagedBrokerRuntime(t *testing.T) {
	status := qualifiedTestSecurityBoundary()
	status.RuntimeMode = "unpackaged-development"
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: status}
	handler := &Handler{ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)
	registerFamilySharingRoutes(mux, handler)

	protectedRoutes := []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/api/v1/workbench"},
		{method: http.MethodPost, path: "/api/v1/execution/paypal/transactions/reconciliation-preview"},
		{method: http.MethodPost, path: "/api/v1/execution/paypal/shipping/trackers/show"},
		{method: http.MethodPost, path: "/api/v1/execution/paypal/reporting/daily-summary/read"},
		{method: http.MethodPost, path: "/api/v1/execution/paypal/reporting/balance-net-summary/read"},
		{method: http.MethodPost, path: "/api/v1/execution/paypal/webhooks/subscriptions/read"},
		{method: http.MethodPost, path: "/api/v1/execution/paypal/webhooks/event-types/read"},
		{method: http.MethodPost, path: "/api/v1/execution/paypal/webhooks/events/read"},
		{method: http.MethodPost, path: "/api/v1/execution/paypal/webhooks/events/detail/read"},
		{method: http.MethodGet, path: "/api/v1/family-sharing/v1/devices/fdevice_00000000000000000000000000000000/operations/fsyncop_00000000000000000000000000000000"},
	}
	for _, route := range protectedRoutes {
		t.Run(route.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, httptest.NewRequest(route.method, "http://127.0.0.1:8787"+route.path, nil))
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Fatalf("protected route in unpackaged runtime = %d %s, want fail-closed 409", response.Code, response.Body.String())
			}
		})
	}
	if authorizer.calls != 0 {
		t.Fatalf("sensitive authorizer calls = %d, want 0 outside the qualified packaged broker runtime", authorizer.calls)
	}
}
