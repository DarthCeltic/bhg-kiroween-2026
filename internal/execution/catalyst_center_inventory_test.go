package execution

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type catalystRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn catalystRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestCatalystCenterInventoryReadProjectsOnlyApprovedFields(t *testing.T) {
	t.Parallel()

	var authRequests int
	var inventoryRequests int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == catalystCenterAuthPath:
			authRequests++
			username, password, ok := r.BasicAuth()
			if !ok || username != "synthetic-user" || password != "synthetic-password" {
				t.Errorf("Catalyst Center auth request credentials = %q/%q/%t, want the supplied test credentials", username, password, ok)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Token":"test-token"}`))
		case r.Method == http.MethodGet && r.URL.Path == catalystCenterDevicePath:
			inventoryRequests++
			if got := r.URL.Query().Get("limit"); got != "1" {
				t.Errorf("Catalyst Center inventory limit = %q, want 1", got)
			}
			if got := r.Header.Get("X-Auth-Token"); got != "test-token" {
				t.Errorf("Catalyst Center inventory token = %q, want the returned test token", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"response":[{"id":"SYNTHETIC-DEVICE-001","hostname":"synthetic-one.example.invalid","family":"Routers","softwareVersion":"17.9.4a"}],"version":1}`)
		default:
			t.Errorf("unexpected Catalyst Center request = %s %s, want only token POST and inventory GET", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service := NewCatalystCenterInventoryReadService()
	service.baseURL = server.URL
	service.allowedURL = server.URL
	service.httpClient = server.Client()
	service.now = func() time.Time { return time.Date(2026, time.November, 14, 21, 30, 0, 0, time.UTC) }
	got, err := service.Read(context.Background(), "synthetic-user", "synthetic-password")
	if err != nil {
		t.Fatalf("CatalystCenterInventoryReadService.Read(test credentials) error = %v, want nil", err)
	}
	if authRequests != 1 || inventoryRequests != 1 {
		t.Fatalf("CatalystCenterInventoryReadService.Read request counts = auth %d / inventory %d, want 1 / 1", authRequests, inventoryRequests)
	}
	if len(got.Observations) != 1 || got.Observations[0].Family != "Routers" || got.Observations[0].SoftwareVersion != "17.9.4a" {
		t.Fatalf("CatalystCenterInventoryReadService.Read projections = %+v, want one approved family/version observation", got.Observations)
	}
	if got.Observations[0].ObservedAt != "2026-11-14T21:30:00Z" ||
		got.Observations[0].SourceScope != CatalystCenterInventoryScope {
		t.Fatalf("CatalystCenterInventoryReadService.Read metadata = %+v, want one UTC observation time and the fixed one-record scope", got.Observations)
	}
	serialized, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal Catalyst Center read result: %v", err)
	}
	for _, privateValue := range []string{"SYNTHETIC-DEVICE-001", "synthetic-one.example.invalid", "ignored.example.invalid", "synthetic-password", "test-token"} {
		if strings.Contains(string(serialized), privateValue) {
			t.Errorf("Catalyst Center read result exposed provider or credential value %q", privateValue)
		}
	}
	if got.Receipt.ProviderWritesAttempted || got.Receipt.CredentialsRetained || got.Receipt.RawResponseRetained ||
		!got.Receipt.ReadOnly || got.Receipt.InventoryReadRequests != 1 || got.Receipt.ProjectedObservations != 1 || got.Receipt.ResultSHA256 == "" {
		t.Errorf("Catalyst Center redacted receipt = %+v, want one read-only request and no retained credentials/raw response", got.Receipt)
	}
	if got.Receipt.DocumentedAPIVersion != "2.3.7.6" || got.Receipt.ProviderResponseVersion != "1" {
		t.Errorf("Catalyst Center contract/response versions = %q/%q, want documented 2.3.7.6 separately from provider response field 1", got.Receipt.DocumentedAPIVersion, got.Receipt.ProviderResponseVersion)
	}
	projection, err := json.Marshal(got.Observations)
	if err != nil {
		t.Fatalf("marshal Catalyst Center observation projection: %v", err)
	}
	digest := sha256.Sum256(projection)
	if got.Receipt.ResultSHA256 != hex.EncodeToString(digest[:]) {
		t.Errorf("Catalyst Center receipt result digest = %q, want SHA-256 of the redacted projection", got.Receipt.ResultSHA256)
	}
}

func TestCatalystCenterInventoryReadRejectsMoreThanOneProjectedRecord(t *testing.T) {
	t.Parallel()

	var inventoryRequests int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == catalystCenterAuthPath:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"Token": "test-token"})
		case r.Method == http.MethodGet && r.URL.Path == catalystCenterDevicePath:
			inventoryRequests++
			if got := r.URL.Query().Get("limit"); got != "1" {
				t.Errorf("Catalyst Center inventory limit = %q, want 1", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"response": []map[string]string{
					{"family": "Routers", "softwareVersion": "17.9.4a"},
					{"family": "Switches", "softwareVersion": "17.12.4"},
				},
				"version": 1,
			})
		default:
			t.Errorf("unexpected Catalyst Center request = %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service := NewCatalystCenterInventoryReadService()
	service.baseURL = server.URL
	service.allowedURL = server.URL
	service.httpClient = server.Client()
	_, err := service.Read(context.Background(), "synthetic-user", "synthetic-password")
	if !errors.Is(err, ErrCatalystCenterInventoryResult) {
		t.Fatalf("CatalystCenterInventoryReadService.Read(two-record response) error = %v, want invalid-response sentinel", err)
	}
	if inventoryRequests != 1 {
		t.Errorf("CatalystCenterInventoryReadService.Read(two-record response) inventory calls = %d, want exactly one", inventoryRequests)
	}
}

func TestCatalystCenterInventoryReadRejectsMissingResponseArray(t *testing.T) {
	t.Parallel()

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == catalystCenterAuthPath {
			_ = json.NewEncoder(w).Encode(map[string]string{"Token": "test-token"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"version": 1})
	}))
	defer server.Close()

	service := NewCatalystCenterInventoryReadService()
	service.baseURL = server.URL
	service.allowedURL = server.URL
	service.httpClient = server.Client()
	_, err := service.Read(context.Background(), "synthetic-user", "synthetic-password")
	if !errors.Is(err, ErrCatalystCenterInventoryResult) {
		t.Fatalf("CatalystCenterInventoryReadService.Read(missing response array) error = %v, want invalid-response sentinel", err)
	}
}

func TestCatalystCenterInventoryReadReturnsRedactedErrorsAndRejectsDuplicateKeys(t *testing.T) {
	t.Parallel()

	t.Run("provider authentication refusal", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != catalystCenterAuthPath {
				t.Errorf("Catalyst Center request path = %q, want token endpoint after authentication refusal", r.URL.Path)
			}
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"synthetic credential echo"}`))
		}))
		defer server.Close()

		service := NewCatalystCenterInventoryReadService()
		service.baseURL = server.URL
		service.allowedURL = server.URL
		service.httpClient = server.Client()
		_, err := service.Read(context.Background(), "synthetic-user", "synthetic-password")
		if !errors.Is(err, ErrCatalystCenterInventoryCredentials) || strings.Contains(err.Error(), "synthetic credential echo") {
			t.Errorf("CatalystCenterInventoryReadService.Read(invalid credentials) error = %v, want redacted credentials sentinel", err)
		}
	})

	t.Run("duplicate provider field", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == catalystCenterAuthPath {
				_, _ = w.Write([]byte(`{"Token":"test-token"}`))
				return
			}
			_, _ = w.Write([]byte(`{"response":[{"family":"Routers","family":"Other","softwareVersion":"17.9.4a"}]}`))
		}))
		defer server.Close()

		service := NewCatalystCenterInventoryReadService()
		service.baseURL = server.URL
		service.allowedURL = server.URL
		service.httpClient = server.Client()
		_, err := service.Read(context.Background(), "synthetic-user", "synthetic-password")
		if !errors.Is(err, ErrCatalystCenterInventoryResult) {
			t.Errorf("CatalystCenterInventoryReadService.Read(duplicate provider field) error = %v, want invalid-response sentinel", err)
		}
	})

	t.Run("empty inventory", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == catalystCenterAuthPath {
				_, _ = w.Write([]byte(`{"Token":"test-token"}`))
				return
			}
			_, _ = w.Write([]byte(`{"response":[],"version":1}`))
		}))
		defer server.Close()

		service := NewCatalystCenterInventoryReadService()
		service.baseURL = server.URL
		service.allowedURL = server.URL
		service.httpClient = server.Client()
		got, err := service.Read(context.Background(), "synthetic-user", "synthetic-password")
		if err != nil {
			t.Fatalf("CatalystCenterInventoryReadService.Read(empty response) error = %v, want nil with an honest empty result", err)
		}
		if len(got.Observations) != 0 || got.Receipt.ProjectedObservations != 0 || got.Receipt.ProviderResponseVersion != "1" {
			t.Errorf("CatalystCenterInventoryReadService.Read(empty response) = %+v, want zero observations with separately reported response version", got)
		}
	})
}

func TestCatalystCenterInventoryReadClientKeepsTLSVerificationEnabled(t *testing.T) {
	t.Parallel()
	service := NewCatalystCenterInventoryReadService()
	transport, ok := service.httpClient.Transport.(*http.Transport)
	if !ok || transport.TLSClientConfig == nil || transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatalf("CatalystCenterInventoryReadService TLS transport = %#v, want an explicit transport with certificate verification enabled", service.httpClient.Transport)
	}
}

func TestCatalystCenterInventoryReadPinsTheExactAlwaysOnOrigin(t *testing.T) {
	t.Parallel()
	service := NewCatalystCenterInventoryReadService()
	endpoint, err := service.endpoint(catalystCenterAuthPath)
	if err != nil || endpoint != catalystCenterAlwaysOnBaseURL+catalystCenterAuthPath {
		t.Fatalf("Catalyst Center auth endpoint = %q, %v; want %q", endpoint, err, catalystCenterAlwaysOnBaseURL+catalystCenterAuthPath)
	}

	for _, arbitraryOrigin := range []string{
		"https://untrusted.example",
		"https://sandboxdnac2.cisco.com:444",
		"https://sandboxdnac2.cisco.com/other-root",
		"https://user@sandboxdnac2.cisco.com:443",
	} {
		service.baseURL = arbitraryOrigin
		if _, err := service.endpoint(catalystCenterAuthPath); !errors.Is(err, ErrCatalystCenterInventoryUnavailable) {
			t.Errorf("Catalyst Center endpoint for %q error = %v, want pinned-origin rejection", arbitraryOrigin, err)
		}
	}
}

func TestCatalystCenterInventoryReadSendsNoCredentialsWhenTLSVerificationFails(t *testing.T) {
	t.Parallel()

	var httpRequests int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpRequests++
		t.Errorf("untrusted test TLS server received HTTP request %s %s; request must stop before credentials are sent", r.Method, r.URL.Path)
	}))
	defer server.Close()

	service := NewCatalystCenterInventoryReadService()
	service.baseURL = server.URL
	service.allowedURL = server.URL
	_, err := service.Read(context.Background(), "synthetic-user", "synthetic-password")
	if !errors.Is(err, ErrCatalystCenterAuthTLS) {
		t.Fatalf("CatalystCenterInventoryReadService.Read(untrusted TLS certificate) error = %v, want TLS verification sentinel", err)
	}
	if httpRequests != 0 {
		t.Errorf("Catalyst Center HTTP requests after TLS verification failure = %d, want 0", httpRequests)
	}
}

func TestCatalystCenterInventoryReadReportsInventoryTLSFailureAfterAuthentication(t *testing.T) {
	t.Parallel()

	var authRequests int
	var inventoryTLSAttempts int
	var authUser string
	var authPassword string
	var inventoryToken string
	service := NewCatalystCenterInventoryReadService()
	service.httpClient.Transport = catalystRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch {
		case request.Method == http.MethodPost && request.URL.Path == catalystCenterAuthPath:
			authRequests++
			authUser, authPassword, _ = request.BasicAuth()
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"Token":"synthetic-token"}`)),
				Request:    request,
			}, nil
		case request.Method == http.MethodGet && request.URL.Path == catalystCenterDevicePath:
			inventoryTLSAttempts++
			inventoryToken = request.Header.Get("X-Auth-Token")
			return nil, &url.Error{
				Op:  "Get",
				URL: request.URL.String(),
				Err: &tls.CertificateVerificationError{Err: errors.New("synthetic certificate name mismatch")},
			}
		default:
			return nil, fmt.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})

	_, err := service.Read(context.Background(), "synthetic-user", "synthetic-password")
	if !errors.Is(err, ErrCatalystCenterInventoryTLS) {
		t.Fatalf("CatalystCenterInventoryReadService.Read(inventory TLS failure) error = %v, want inventory-phase TLS sentinel", err)
	}
	if errors.Is(err, ErrCatalystCenterAuthTLS) {
		t.Fatalf("CatalystCenterInventoryReadService.Read error = %v, want distinct from pre-auth TLS failure", err)
	}
	if authRequests != 1 || authUser != "synthetic-user" || authPassword != "synthetic-password" {
		t.Errorf("authentication calls=%d credentials=%q/%q, want one successful synthetic auth phase", authRequests, authUser, authPassword)
	}
	if inventoryTLSAttempts != 1 || inventoryToken != "synthetic-token" {
		t.Errorf("inventory TLS attempts=%d token=%q, want one transport failure after successful token acquisition", inventoryTLSAttempts, inventoryToken)
	}
}
