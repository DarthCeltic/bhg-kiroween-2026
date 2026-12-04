//go:build windows

package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestProductServiceMountsOnlyPayPalInternalAPIPrefix(t *testing.T) {
	var seen []string
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	})
	mux := http.NewServeMux()
	registerProductServiceAPIRoutes(mux, api)
	for _, path := range []string{"/api/v1/workbench", "/internal/paypal/sandbox-account-identity/start"} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://service"+path, nil))
		if response.Code != http.StatusNoContent {
			t.Errorf("service route %s status = %d, want 204", path, response.Code)
		}
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://service/internal/other", nil))
	if response.Code != http.StatusNotFound {
		t.Errorf("unrelated internal route status = %d, want 404", response.Code)
	}
	if len(seen) != 2 || seen[0] != "/api/v1/workbench" || seen[1] != "/internal/paypal/sandbox-account-identity/start" {
		t.Fatalf("API handler received routes %#v, want only API and PayPal internal prefixes", seen)
	}
}

func TestParseProductServiceArguments(t *testing.T) {
	validFamily := "DarthCeltic.BHG_testpublisher"
	validBroker := `C:\Program Files\WindowsApps\DarthCeltic.BHG_testpublisher\bhg.exe`
	validOwner := "S-1-5-21-100-200-300-1001"
	validAppContainerSID := "S-1-15-2-123-456-789"
	tests := []struct {
		name                string
		arguments           []string
		wantFamily          string
		wantPath            string
		wantOwner           string
		wantAppContainerSID string
		wantError           bool
	}{
		{
			name:                "valid installed package and broker",
			arguments:           []string{"--package-family", validFamily, "--broker-image-path", validBroker, "--owner-sid", validOwner, "--appcontainer-sid", validAppContainerSID},
			wantFamily:          validFamily,
			wantPath:            filepath.Clean(validBroker),
			wantOwner:           validOwner,
			wantAppContainerSID: validAppContainerSID,
		},
		{name: "missing values", arguments: []string{"--package-family", validFamily}, wantError: true},
		{name: "foreign package", arguments: []string{"--package-family", "Other.App_family", "--broker-image-path", validBroker, "--owner-sid", validOwner, "--appcontainer-sid", validAppContainerSID}, wantError: true},
		{name: "relative broker path", arguments: []string{"--package-family", validFamily, "--broker-image-path", `WindowsApps\BHG\bhg.exe`, "--owner-sid", validOwner, "--appcontainer-sid", validAppContainerSID}, wantError: true},
		{name: "unexpected executable", arguments: []string{"--package-family", validFamily, "--broker-image-path", `C:\Program Files\BHG\other.exe`, "--owner-sid", validOwner, "--appcontainer-sid", validAppContainerSID}, wantError: true},
		{name: "invalid owner SID", arguments: []string{"--package-family", validFamily, "--broker-image-path", validBroker, "--owner-sid", "not-a-sid", "--appcontainer-sid", validAppContainerSID}, wantError: true},
		{name: "service owner SID", arguments: []string{"--package-family", validFamily, "--broker-image-path", validBroker, "--owner-sid", "S-1-5-19", "--appcontainer-sid", validAppContainerSID}, wantError: true},
		{name: "invalid AppContainer SID", arguments: []string{"--package-family", validFamily, "--broker-image-path", validBroker, "--owner-sid", validOwner, "--appcontainer-sid", "S-1-5-21-123"}, wantError: true},
		{name: "all applications AppContainer SID", arguments: []string{"--package-family", validFamily, "--broker-image-path", validBroker, "--owner-sid", validOwner, "--appcontainer-sid", "S-1-15-2-1"}, wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			family, brokerPath, ownerSID, appContainerSID, err := parseProductServiceArguments(test.arguments)
			if (err != nil) != test.wantError {
				t.Fatalf("parseProductServiceArguments() error = %v, wantError %t", err, test.wantError)
			}
			if err != nil {
				return
			}
			if family != test.wantFamily || brokerPath != test.wantPath || ownerSID != test.wantOwner || appContainerSID != test.wantAppContainerSID {
				t.Fatalf("parseProductServiceArguments() = (%q, %q, %q, %q), want (%q, %q, %q, %q)", family, brokerPath, ownerSID, appContainerSID, test.wantFamily, test.wantPath, test.wantOwner, test.wantAppContainerSID)
			}
		})
	}
}
