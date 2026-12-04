//go:build windows

package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"golang.org/x/sys/windows/registry"
)

func TestProductServiceStartupComposesSyntheticStoreBeforeServing(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	store := qualifiedCompositionStore()
	dataRoot := t.TempDir()
	openerCalls := 0
	opener := productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
		openerCalls++
		if gotRoot != dataRoot {
			t.Fatalf("opener data root = %q, want %q", gotRoot, dataRoot)
		}
		return store, nil
	})
	clientIDSource := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
		return "synthetic-desktop.apps.googleusercontent.com", nil
	})
	service := productService{
		googleClientIDSource:    clientIDSource,
		protectedWorkflowOpener: opener,
		watchOutboxRepository:   compositionWatchOutboxRepository{},
	}

	// This is the same helper called by productService.Execute before it opens
	// the pipe listener and starts http.Server.Serve. The fake store is synthetic
	// contract evidence only and does not qualify production personal storage.
	if err := service.configureProtectedWorkflows(context.Background(), runtime, dataRoot); err != nil {
		t.Fatalf("productService.configureProtectedWorkflows(): %v", err)
	}
	if openerCalls != 1 {
		t.Fatalf("protected store opener calls = %d, want one", openerCalls)
	}
	if runtime.protectedWorkflows == nil || runtime.protectedWorkflows.gmailClient == nil || runtime.protectedWorkflows.sessions == nil {
		t.Fatal("service startup did not compose the Gmail client and trusted session resolver before serving")
	}
	if runtime.protectedWorkflows.store != store || runtime.protectedWorkflows.ownerID == "" || runtime.protectedWorkflows.browser == nil {
		t.Fatal("service startup did not bind the supplied store, service owner, and system browser opener")
	}
	if store.closeCalls != 0 {
		t.Fatalf("store Close() calls before runtime shutdown = %d, want runtime ownership", store.closeCalls)
	}
	assertServiceProtectedGatesStayClosed(t, runtime.api)
	if err := runtime.Close(); err != nil {
		t.Fatalf("close runtime: %v", err)
	}
	if store.closeCalls != 1 {
		t.Fatalf("store Close() calls after runtime shutdown = %d, want one", store.closeCalls)
	}
}

func TestProductServiceStartupKeepsProtectedRoutesUnavailableAndClosesRejectedStore(t *testing.T) {
	tests := []struct {
		name  string
		setup func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int)
	}{
		{
			name: "missing opener", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				source := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-desktop.apps.googleusercontent.com", nil })
				return source, nil, nil, nil, 0, 0
			},
		},
		{
			name: "unqualified store", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				store := &compositionStore{status: privatepersonal.Status{State: "synthetic-only-unqualified"}}
				openCalls := new(int)
				opener := productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					(*openCalls)++
					return store, nil
				})
				source := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-desktop.apps.googleusercontent.com", nil })
				return source, opener, store, openCalls, 1, 1
			},
		},
		{
			name: "unqualified store without Google setup", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				store := &compositionStore{status: privatepersonal.Status{State: "synthetic-only-unqualified"}}
				openCalls := new(int)
				opener := productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					(*openCalls)++
					return store, nil
				})
				return nil, opener, store, openCalls, 1, 1
			},
		},
		{
			name: "locked store", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				store := &compositionStore{status: privatepersonal.Status{State: "unavailable", Locked: true}}
				openCalls := new(int)
				opener := productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					(*openCalls)++
					return store, nil
				})
				source := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-desktop.apps.googleusercontent.com", nil })
				return source, opener, store, openCalls, 1, 1
			},
		},
		{
			name: "store status error", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				store := &compositionStore{statusErr: errors.New("synthetic status failure")}
				openCalls := new(int)
				opener := productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					(*openCalls)++
					return store, nil
				})
				source := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-desktop.apps.googleusercontent.com", nil })
				return source, opener, store, openCalls, 1, 1
			},
		},
		{
			name: "opener error with returned store", setup: func() (productServiceGoogleOAuthClientIDSource, productServiceProtectedWorkflowOpener, *compositionStore, *int, int, int) {
				store := qualifiedCompositionStore()
				openCalls := new(int)
				opener := productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					(*openCalls)++
					return store, errors.New("synthetic open failure")
				})
				source := productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-desktop.apps.googleusercontent.com", nil })
				return source, opener, store, openCalls, 1, 1
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runtime := newProtectedCompositionRuntime(t)
			clientIDSource, opener, returnedStore, openCalls, wantOpenCalls, wantClosed := test.setup()
			service := productService{googleClientIDSource: clientIDSource, protectedWorkflowOpener: opener}
			err := service.configureProtectedWorkflows(context.Background(), runtime, t.TempDir())
			if err == nil {
				t.Fatal("startup helper succeeded without a valid protected-store opener result")
			}
			wantErrorText := map[string]string{
				"missing opener":                         "no service-owned protected-store opener",
				"unqualified store":                      "outside the pinned synthetic-only candidate",
				"unqualified store without Google setup": "outside the pinned synthetic-only candidate",
				"locked store":                           "locked or outside the pinned",
				"store status error":                     "read BHG service protected personal store status",
				"opener error with returned store":       "open BHG service protected personal store",
			}[test.name]
			if !strings.Contains(err.Error(), wantErrorText) {
				t.Fatalf("startup error = %q, want recovery guidance containing %q", err, wantErrorText)
			}
			if runtime.protectedWorkflows != nil {
				t.Fatal("rejected startup dependencies partially registered Gmail or Passport")
			}
			if openCalls != nil && *openCalls != wantOpenCalls {
				t.Fatalf("protected-store opener calls = %d, want %d", *openCalls, wantOpenCalls)
			}
			if returnedStore != nil && returnedStore.closeCalls != wantClosed {
				t.Fatalf("rejected store Close() calls = %d, want %d", returnedStore.closeCalls, wantClosed)
			}
			assertServiceProtectedGatesStayClosed(t, runtime.api)
		})
	}
}

func TestProductServiceStartupMountsOnlyTheFixedSyntheticPassportWorkflowForPinnedCandidate(t *testing.T) {
	runtime := newProtectedCompositionRuntime(t)
	store := &compositionStore{status: privatepersonal.Status{
		State: "synthetic-only-unqualified", EngineVersion: privatepersonal.RequiredSQLCipherVersion + " community",
	}}
	openCalls := 0
	service := productService{
		packageFamily: "synthetic.bhg.testfamily",
		googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
			t.Fatal("synthetic-only startup must not initialize OAuth or read a mailbox")
			return "", nil
		}),
		protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
			openCalls++
			return store, nil
		}),
	}
	if err := service.configureProtectedWorkflows(context.Background(), runtime, t.TempDir()); err != nil {
		t.Fatalf("configure fixed synthetic Passport workflow: %v", err)
	}
	if openCalls != 1 || runtime.syntheticPassportStore != store || runtime.protectedWorkflows != nil {
		t.Fatalf("synthetic-only composition = opens %d, store %T, general workflows %v; want one pinned store, fixed synthetic route only", openCalls, runtime.syntheticPassportStore, runtime.protectedWorkflows != nil)
	}
	if store.closeCalls != 0 {
		t.Fatalf("synthetic Passport store closed before runtime shutdown %d times, want 0", store.closeCalls)
	}
	assertServiceProtectedGatesStayClosed(t, runtime.api)
	if err := runtime.Close(); err != nil {
		t.Fatalf("close runtime: %v", err)
	}
	if store.closeCalls != 1 {
		t.Fatalf("synthetic Passport store close count = %d, want one", store.closeCalls)
	}
}

func TestPinnedSyntheticStoreEngineRequiresExactSQLCipherBaseline(t *testing.T) {
	for _, test := range []struct {
		version string
		want    bool
	}{
		{version: privatepersonal.RequiredSQLCipherVersion, want: true},
		{version: privatepersonal.RequiredSQLCipherVersion + " community", want: true},
		{version: "4.19.0 community", want: false},
		{version: "4.20.01 community", want: false},
		{version: "4.20.0-unverified", want: false},
		{version: "", want: false},
	} {
		t.Run(test.version, func(t *testing.T) {
			if got := pinnedSyntheticStoreEngine(test.version); got != test.want {
				t.Fatalf("pinnedSyntheticStoreEngine(%q) = %t, want %t", test.version, got, test.want)
			}
		})
	}
}

func TestProductServiceStartupKeepsPassportCompositionWhenGoogleSetupIsMissing(t *testing.T) {
	tests := []struct {
		name   string
		source productServiceGoogleOAuthClientIDSource
	}{
		{name: "missing source"},
		{name: "empty client ID", source: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "", nil })},
		{name: "invalid client ID", source: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "synthetic-client-secret", nil })},
		{name: "registry failure", source: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) { return "", errors.New("Google OAuth client ID is not configured") })},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runtime := newProtectedCompositionRuntime(t)
			store := qualifiedCompositionStore()
			openCalls := 0
			service := productService{
				googleClientIDSource: test.source,
				protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(context.Context, string) (privatepersonal.Store, error) {
					openCalls++
					return store, nil
				}),
				watchOutboxRepository: compositionWatchOutboxRepository{},
			}
			if err := service.configureProtectedWorkflows(context.Background(), runtime, t.TempDir()); err != nil {
				t.Fatalf("configure service with independent Gmail setup unavailable: %v", err)
			}
			if openCalls != 1 {
				t.Fatalf("protected store opener calls = %d, want one before optional Gmail setup", openCalls)
			}
			if runtime.protectedWorkflows == nil || runtime.protectedWorkflows.store != store || runtime.protectedWorkflows.continuityRepository == nil {
				t.Fatal("missing Google setup prevented protected local workflow composition")
			}
			if runtime.protectedWorkflows.gmailClient != nil {
				t.Fatal("Gmail client was configured without a valid public Google Desktop client ID")
			}
			account := runtimeRequest(runtime.api, http.MethodGet, "/api/v1/gmail/account")
			if account.Code != http.StatusConflict || !strings.Contains(account.Body.String(), "same-user process isolation") {
				t.Fatalf("Gmail account without qualified owner boundary = %d %s, want fail-closed denial", account.Code, account.Body.String())
			}
			boundaryResponse := runtimeRequest(runtime.api, http.MethodGet, "/api/v1/security-boundary")
			var boundary struct {
				SensitiveAuthorizationAvailable bool `json:"sensitive_authorization_available"`
				ProviderWritesEnabled           bool `json:"provider_writes_enabled"`
			}
			if err := json.NewDecoder(boundaryResponse.Body).Decode(&boundary); err != nil {
				t.Fatalf("decode service security boundary: %v", err)
			}
			if boundary.SensitiveAuthorizationAvailable || boundary.ProviderWritesEnabled {
				t.Fatalf("missing Google setup changed the protected authorization boundary: %+v", boundary)
			}
			if store.closeCalls != 0 {
				t.Fatalf("qualified store Close() calls before runtime shutdown = %d, want runtime ownership", store.closeCalls)
			}
			if err := runtime.Close(); err != nil {
				t.Fatalf("close runtime: %v", err)
			}
			if store.closeCalls != 1 {
				t.Fatalf("store Close() calls after runtime shutdown = %d, want one", store.closeCalls)
			}
		})
	}
}

func assertServiceProtectedGatesStayClosed(t *testing.T, handler http.Handler) {
	t.Helper()
	boundaryResponse := runtimeRequest(handler, http.MethodGet, "/api/v1/security-boundary")
	if boundaryResponse.Code != http.StatusOK {
		t.Fatalf("security boundary status = %d %s", boundaryResponse.Code, boundaryResponse.Body.String())
	}
	var boundary struct {
		SensitiveAuthorizationAvailable bool `json:"sensitive_authorization_available"`
		ProviderWritesEnabled           bool `json:"provider_writes_enabled"`
	}
	if err := json.NewDecoder(boundaryResponse.Body).Decode(&boundary); err != nil {
		t.Fatalf("decode security boundary: %v", err)
	}
	if boundary.SensitiveAuthorizationAvailable || boundary.ProviderWritesEnabled {
		t.Fatalf("protected service gates opened during startup composition: %+v", boundary)
	}
	assertProtectedEndpointsUnavailable(t, handler)
}

func TestParseProductServiceGoogleDesktopOAuthClientID(t *testing.T) {
	valid := "synthetic-desktop.apps.googleusercontent.com"
	validData := encodeRegistryString(valid)
	unterminated := append([]byte(nil), validData[:len(validData)-2]...)
	oversized := make([]byte, maxRegistryStringBytes+2)
	tests := []struct {
		name      string
		data      []byte
		valueType uint32
		want      string
		wantError bool
	}{
		{name: "valid public client ID", data: validData, valueType: registry.SZ, want: valid},
		{name: "environment expansion is rejected", data: validData, valueType: registry.EXPAND_SZ, wantError: true},
		{name: "unterminated value is rejected", data: unterminated, valueType: registry.SZ, wantError: true},
		{name: "embedded terminator is rejected", data: encodeRegistryString("synthetic\x00client.apps.googleusercontent.com"), valueType: registry.SZ, wantError: true},
		{name: "non-public client value is rejected", data: encodeRegistryString("synthetic-client-secret"), valueType: registry.SZ, wantError: true},
		{name: "oversized value is rejected", data: oversized, valueType: registry.SZ, wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseProductServiceGoogleDesktopOAuthClientID(test.data, test.valueType)
			if (err != nil) != test.wantError {
				t.Fatalf("parseProductServiceGoogleDesktopOAuthClientID() error = %v, wantError %t", err, test.wantError)
			}
			if err == nil && got != test.want {
				t.Fatalf("parseProductServiceGoogleDesktopOAuthClientID() = %q, want %q", got, test.want)
			}
		})
	}
}

func encodeRegistryString(value string) []byte {
	units := utf16.Encode([]rune(value + "\x00"))
	data := make([]byte, len(units)*2)
	for index, unit := range units {
		binary.LittleEndian.PutUint16(data[index*2:index*2+2], unit)
	}
	return data
}
