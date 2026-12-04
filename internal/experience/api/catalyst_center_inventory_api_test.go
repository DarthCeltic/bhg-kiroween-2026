package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type fakeCatalystCenterInventoryReader struct {
	calls int
}

type failingCatalystCenterInventoryReader struct{ err error }

func (reader failingCatalystCenterInventoryReader) Read(context.Context, string, string) (execution.CatalystCenterInventoryReadResult, error) {
	return execution.CatalystCenterInventoryReadResult{}, reader.err
}

func (reader *fakeCatalystCenterInventoryReader) Read(
	context.Context,
	string,
	string,
) (execution.CatalystCenterInventoryReadResult, error) {
	reader.calls++
	return execution.CatalystCenterInventoryReadResult{}, nil
}

func TestCatalystCenterInventoryReadRequiresQualifiedOwnerBoundary(t *testing.T) {
	t.Parallel()

	reader := &fakeCatalystCenterInventoryReader{}
	handler, err := NewHandlerWithLocalOrigins(
		evidence.NewStore(),
		agentcontext.NewWakeCoordinator(),
		authority.NewLocalModelGrantStore(),
		learning.NewOllama(),
		nil,
		"127.0.0.1:8788",
		"http://127.0.0.1:5175",
	)
	if err != nil {
		t.Fatalf("NewHandlerWithLocalOrigins() error = %v, want nil", err)
	}
	if closer, ok := handler.(interface{ Close() }); ok {
		t.Cleanup(closer.Close)
	}
	if err := ConfigureCatalystCenterInventoryReader(handler, reader); err != nil {
		t.Fatalf("ConfigureCatalystCenterInventoryReader() error = %v, want nil", err)
	}

	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8788/api/v1/catalyst/inventory-read", strings.NewReader(`{"username":"synthetic-user","password":"synthetic-password"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:5175")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "sensitive owner actions are unavailable until same-user process isolation and OS-backed user verification are qualified") {
		t.Fatalf("Catalyst Center read without qualified owner boundary = %d %s, want the installed fail-closed 409", response.Code, response.Body.String())
	}
	if reader.calls != 0 {
		t.Errorf("Catalyst Center read calls without qualified owner boundary = %d, want 0", reader.calls)
	}
	if strings.Contains(response.Body.String(), "synthetic-user") || strings.Contains(response.Body.String(), "synthetic-password") {
		t.Errorf("Catalyst Center owner-gate response exposed request credentials: %s", response.Body.String())
	}
}

func TestCatalystCenterInventoryReadTLSMessagesDescribeTheFailedPhase(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name string
		err  error
		want string
	}{
		{
			name: "before authentication",
			err:  execution.ErrCatalystCenterAuthTLS,
			want: "before authentication; no credentials or inventory request were sent",
		},
		{
			name: "after successful authentication",
			err:  execution.ErrCatalystCenterInventoryTLS,
			want: "Cisco authentication already succeeded and received the credentials; the inventory request was not sent over the unverified connection",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			handler := &Handler{catalystInventory: failingCatalystCenterInventoryReader{err: testCase.err}}
			request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8788/api/v1/catalyst/inventory-read", strings.NewReader(`{"username":"synthetic-user","password":"synthetic-password"}`))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.readCatalystCenterInventory(response, request)
			if response.Code != http.StatusBadGateway || !strings.Contains(response.Body.String(), testCase.want) {
				t.Fatalf("TLS phase response = %d %s, want 502 with %q", response.Code, response.Body.String(), testCase.want)
			}
			if strings.Contains(response.Body.String(), "synthetic-user") || strings.Contains(response.Body.String(), "synthetic-password") {
				t.Errorf("TLS phase response exposed credentials: %s", response.Body.String())
			}
		})
	}
}
