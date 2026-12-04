package ui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandlerRootOpensWorkbench(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()

	Handler().ServeHTTP(response, request)

	if response.Code != http.StatusFound {
		t.Fatalf("GET / status = %d, want %d", response.Code, http.StatusFound)
	}
	if got, want := response.Header().Get("Location"), "/commitments/?view=workbench"; got != want {
		t.Fatalf("GET / Location = %q, want %q", got, want)
	}
}

func TestHandlerRootPreservesEditionPreview(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/?edition=halloween", nil)
	response := httptest.NewRecorder()

	Handler().ServeHTTP(response, request)

	if response.Code != http.StatusFound {
		t.Fatalf("GET / with edition status = %d, want %d", response.Code, http.StatusFound)
	}
	if got, want := response.Header().Get("Location"), "/commitments/?edition=halloween"; got != want {
		t.Fatalf("GET / with edition Location = %q, want %q", got, want)
	}
}

func TestHandlerServesCommitmentsIndex(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/commitments/?view=workbench", nil)
	response := httptest.NewRecorder()

	Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("GET /commitments/ status = %d, want %d", response.Code, http.StatusOK)
	}
	if got, want := response.Header().Get("Content-Type"), "text/html; charset=utf-8"; got != want {
		t.Fatalf("GET /commitments/ Content-Type = %q, want %q", got, want)
	}
}
