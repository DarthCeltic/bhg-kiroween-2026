package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestConnectorLifecycleRoutesRemainOwnerVerified(t *testing.T) {
	handler := newUnqualifiedTestHandler().(*closeableHandler).api
	mux := http.NewServeMux()
	handler.registerConnectorLifecycleRoutes(mux)
	for _, test := range []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodGet, path: "/api/v1/connectors/synthetic-mailbox"},
		{method: http.MethodPost, path: "/api/v1/connectors/synthetic-mailbox/connect", body: `{"synthetic_only_confirmed":true}`},
		{method: http.MethodPost, path: "/api/v1/connectors/synthetic-mailbox/sync", body: `{"synthetic_only_confirmed":true}`},
		{method: http.MethodPost, path: "/api/v1/connectors/synthetic-mailbox/reference-sync", body: `{"synthetic_only_confirmed":true}`},
		{method: http.MethodPost, path: "/api/v1/connectors/synthetic-mailbox/disconnect", body: `{}`},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, localWriteRequest(test.method, test.path, test.body))
			if recorder.Code != http.StatusConflict {
				t.Errorf("%s without a qualified owner boundary status = %d, want %d", test.method, recorder.Code, http.StatusConflict)
			}
			if !strings.Contains(recorder.Body.String(), "same-user process isolation") {
				t.Errorf("%s denial = %q, want the existing owner-boundary recovery message", test.method, recorder.Body.String())
			}
		})
	}
}

func TestConnectorLifecycleUnavailableInitializationFailsClosed(t *testing.T) {
	handler := newTestHandler().(*closeableHandler).api
	handler.wakes = nil
	// The normal handler has already registered routes and cached its
	// connector dependency. Reset only this test fixture to exercise the
	// missing-coordinator initialization path directly.
	handler.syntheticConnector = nil
	handler.syntheticConnectorErr = nil
	handler.syntheticConnectorSet = false
	mux := http.NewServeMux()
	handler.registerConnectorLifecycleRoutes(mux)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, localWriteRequest(http.MethodGet, "/api/v1/connectors/synthetic-mailbox", ""))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Errorf("GET connector status with missing wake coordinator = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
	if !strings.Contains(recorder.Body.String(), "could not be initialized") {
		t.Errorf("GET connector status initialization failure = %q, want an understandable unavailable response", recorder.Body.String())
	}
}

func TestSyntheticConnectorConsentSyncAndDisconnectUIAPI(t *testing.T) {
	handler := newTestHandler().(*closeableHandler).api
	mux := http.NewServeMux()
	handler.registerConnectorLifecycleRoutes(mux)
	get := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, localWriteRequest(http.MethodGet, path, ""))
		return recorder
	}
	post := func(path, body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, localWriteRequest(http.MethodPost, path, body))
		return recorder
	}
	const statusPath = "/api/v1/connectors/synthetic-mailbox"
	const connectPath = statusPath + "/connect"
	const disconnectPath = statusPath + "/disconnect"
	const syncPath = statusPath + "/sync"
	const referenceSyncPath = statusPath + "/reference-sync"

	initial := get(statusPath)
	if initial.Code != http.StatusOK {
		t.Fatalf("GET connector status = %d, want %d: %s", initial.Code, http.StatusOK, initial.Body.String())
	}
	var initialStatus connectors.Snapshot
	if err := json.Unmarshal(initial.Body.Bytes(), &initialStatus); err != nil {
		t.Fatalf("decode initial connector status: %v", err)
	}
	if initialStatus.State != connectors.StateDisconnected || !initialStatus.SessionOnly || initialStatus.CredentialsLoaded {
		t.Errorf("initial connector status = %+v, want disconnected, session-only, and no credentials", initialStatus)
	}

	noConsent := post(connectPath, `{"synthetic_only_confirmed":false}`)
	if noConsent.Code != http.StatusBadRequest {
		t.Errorf("POST connector connect without synthetic confirmation = %d, want %d", noConsent.Code, http.StatusBadRequest)
	}
	if got := get(statusPath); got.Code != http.StatusOK || strings.Contains(got.Body.String(), `"state":"connected_synthetic"`) {
		t.Errorf("GET connector status after missing consent = %d %s, want still disconnected", got.Code, got.Body.String())
	}

	connected := post(connectPath, `{"synthetic_only_confirmed":true}`)
	if connected.Code != http.StatusOK || !strings.Contains(connected.Body.String(), `"state":"connected_synthetic"`) {
		t.Fatalf("POST connector connect with synthetic confirmation = %d %s, want connected", connected.Code, connected.Body.String())
	}
	noReferenceConsent := post(referenceSyncPath, `{"synthetic_only_confirmed":false}`)
	if noReferenceConsent.Code != http.StatusBadRequest || !strings.Contains(noReferenceConsent.Body.String(), "explicit synthetic-only confirmation") {
		t.Fatalf("POST connector reference sync without synthetic confirmation = %d %s, want an explicit consent error", noReferenceConsent.Code, noReferenceConsent.Body.String())
	}
	referenceSynced := post(referenceSyncPath, `{"synthetic_only_confirmed":true}`)
	if referenceSynced.Code != http.StatusOK {
		t.Fatalf("POST connector reference sync = %d %s, want %d", referenceSynced.Code, referenceSynced.Body.String(), http.StatusOK)
	}
	var referenceReceipt connectors.SyncReceipt
	if err := json.Unmarshal(referenceSynced.Body.Bytes(), &referenceReceipt); err != nil {
		t.Fatalf("decode reference-only connector receipt: %v", err)
	}
	if referenceReceipt.Mode != "reference_only" || referenceReceipt.Accepted != 1 || len(referenceReceipt.Events) != 1 {
		t.Fatalf("POST connector reference sync receipt = %+v, want one content-free source reference", referenceReceipt)
	}
	if strings.Contains(referenceSynced.Body.String(), "BHG connector lifecycle sample") || strings.Contains(referenceSynced.Body.String(), `"body"`) {
		t.Fatalf("POST connector reference sync exposed message content: %s", referenceSynced.Body.String())
	}
	referenceEvent, err := handler.wakes.EventByID(referenceReceipt.Events[0].EventID)
	if err != nil || !referenceEvent.ReferenceOnly || referenceEvent.Body != "" || referenceEvent.ReferencedPayloadSHA256 == "" {
		t.Fatalf("reference-only wake = (%+v, %v), want reference flag, digest, and empty body", referenceEvent, err)
	}
	synced := post(syncPath, `{"synthetic_only_confirmed":true}`)
	if synced.Code != http.StatusOK {
		t.Fatalf("POST connector sync = %d %s, want %d", synced.Code, synced.Body.String(), http.StatusOK)
	}
	var syncReceipt connectors.SyncReceipt
	if err := json.Unmarshal(synced.Body.Bytes(), &syncReceipt); err != nil {
		t.Fatalf("decode connector sync receipt: %v", err)
	}
	if syncReceipt.Accepted != 1 || len(syncReceipt.Events) != 1 || syncReceipt.Connector.AcceptedEventCount != 2 {
		t.Errorf("POST connector sync receipt = %+v, want one content event plus the earlier reference-only event", syncReceipt)
	}
	if strings.Contains(synced.Body.String(), "No personal data or live provider content") || strings.Contains(synced.Body.String(), `"body"`) {
		t.Errorf("POST connector sync exposed synthetic message content: %s", synced.Body.String())
	}
	if got := get(statusPath); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"cursor_available":true`) {
		t.Errorf("GET connector status after sync = %d %s, want a retained opaque cursor indicator", got.Code, got.Body.String())
	}
	disconnected := post(disconnectPath, "{}")
	if disconnected.Code != http.StatusOK || !strings.Contains(disconnected.Body.String(), `"state":"disconnected"`) {
		t.Errorf("POST connector disconnect = %d %s, want disconnected", disconnected.Code, disconnected.Body.String())
	}
	blocked := post(syncPath, `{"synthetic_only_confirmed":true}`)
	if blocked.Code != http.StatusConflict || !strings.Contains(blocked.Body.String(), "connect the synthetic mailbox") {
		t.Errorf("POST connector sync after disconnect = %d %s, want actionable not-connected conflict", blocked.Code, blocked.Body.String())
	}
}

func TestSyntheticConnectorRejectsUnexpectedRequestShape(t *testing.T) {
	handler := newTestHandler().(*closeableHandler).api
	mux := http.NewServeMux()
	handler.registerConnectorLifecycleRoutes(mux)
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/connectors/synthetic-mailbox/connect", strings.NewReader(`{"synthetic_only_confirmed":true,"account":"real"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Errorf("POST connector connect with unexpected account field status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}

func TestConnectorStatusRefreshesCurrentProviderPermission(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		permission connectors.PermissionState
		wantState  connectors.State
		wantError  string
	}{
		{name: "revoked", permission: connectors.PermissionRevoked, wantState: connectors.StateRevoked, wantError: "permission_revoked"},
		{name: "expired", permission: connectors.PermissionExpired, wantState: connectors.StateExpired, wantError: "permission_expired"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			wakes := agentcontext.NewWakeCoordinator()
			provider := &emptyPagePermissionChangingConnectorProvider{permission: connectors.PermissionNotConnected}
			manager, err := connectors.NewManager(provider, wakes)
			if err != nil {
				t.Fatalf("NewManager(fake provider) error = %v", err)
			}
			if _, err := manager.Connect(context.Background()); err != nil {
				t.Fatalf("Manager.Connect() error = %v", err)
			}
			provider.permission = testCase.permission

			api := connectorLifecycleAPI{manager: manager}
			request := httptest.NewRequest(http.MethodGet, "/api/v1/connectors/synthetic-mailbox", nil)
			recorder := httptest.NewRecorder()
			api.status(recorder, request)

			var snapshot connectors.Snapshot
			if recorder.Code != http.StatusOK || json.Unmarshal(recorder.Body.Bytes(), &snapshot) != nil {
				t.Fatalf("GET connector status = %d %s; want refreshed snapshot", recorder.Code, recorder.Body.String())
			}
			if snapshot.State != testCase.wantState || snapshot.Permission != testCase.permission || snapshot.LastErrorCode != testCase.wantError {
				t.Errorf("GET connector status snapshot = %+v; want current %s permission", snapshot, testCase.permission)
			}
			if len(wakes.Overview().Events) != 0 || len(wakes.Overview().WakeRequests) != 0 {
				t.Error("GET connector status dispatched an event or wake")
			}
		})
	}
}

func TestConnectorLifecycleSyncSurfacesPermissionLossOnEmptyPage(t *testing.T) {
	for _, test := range []struct {
		name             string
		permission       connectors.PermissionState
		wantState        connectors.State
		wantErrorCode    string
		wantErrorMessage string
	}{
		{name: "revoked", permission: connectors.PermissionRevoked, wantState: connectors.StateRevoked, wantErrorCode: "permission_revoked", wantErrorMessage: "permission was revoked"},
		{name: "expired", permission: connectors.PermissionExpired, wantState: connectors.StateExpired, wantErrorCode: "permission_expired", wantErrorMessage: "permission expired"},
	} {
		t.Run(test.name, func(t *testing.T) {
			wakes := agentcontext.NewWakeCoordinator()
			provider := &emptyPagePermissionChangingConnectorProvider{
				permission:           connectors.PermissionNotConnected,
				permissionAfterFetch: test.permission,
			}
			manager, err := connectors.NewManager(provider, wakes)
			if err != nil {
				t.Fatalf("NewManager(fake provider) error = %v", err)
			}
			if _, err := manager.Connect(context.Background()); err != nil {
				t.Fatalf("Manager.Connect() error = %v", err)
			}
			api := connectorLifecycleAPI{manager: manager}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/connectors/synthetic-mailbox/sync", strings.NewReader(`{"synthetic_only_confirmed":true}`))
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()

			api.sync(recorder, request)

			if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), test.wantErrorMessage) {
				t.Fatalf("connector sync response = %d %s; want actionable %s conflict", recorder.Code, recorder.Body.String(), test.name)
			}
			if got := manager.Snapshot(); got.State != test.wantState || got.CursorAvailable || got.LastErrorCode != test.wantErrorCode {
				t.Errorf("manager status after API sync = %+v; want %s, no cursor, and %s", got, test.wantState, test.wantErrorCode)
			}
			if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
				t.Errorf("wake overview after API sync has %d events and %d requests; want none", len(overview.Events), len(overview.WakeRequests))
			}
		})
	}
}

type emptyPagePermissionChangingConnectorProvider struct {
	permission           connectors.PermissionState
	permissionAfterFetch connectors.PermissionState
}

func (provider *emptyPagePermissionChangingConnectorProvider) ID() string {
	return connectors.SyntheticMailboxID
}
func (provider *emptyPagePermissionChangingConnectorProvider) DisplayName() string {
	return "Synthetic permission-change fixture"
}
func (provider *emptyPagePermissionChangingConnectorProvider) EventSource() string {
	return connectors.SyntheticEventSource
}

func (provider *emptyPagePermissionChangingConnectorProvider) Connect(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	provider.permission = connectors.PermissionGranted
	return nil
}

func (provider *emptyPagePermissionChangingConnectorProvider) Disconnect(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	provider.permission = connectors.PermissionNotConnected
	return nil
}

func (provider *emptyPagePermissionChangingConnectorProvider) CheckPermission(ctx context.Context) (connectors.PermissionState, error) {
	if err := ctx.Err(); err != nil {
		return connectors.PermissionUnknown, err
	}
	return provider.permission, nil
}

func (provider *emptyPagePermissionChangingConnectorProvider) Fetch(ctx context.Context, _ string) (connectors.Page, error) {
	if err := ctx.Err(); err != nil {
		return connectors.Page{}, err
	}
	provider.permission = provider.permissionAfterFetch
	return connectors.Page{Messages: []connectors.Message{}, NextCursor: "cursor-after-empty-page"}, nil
}
