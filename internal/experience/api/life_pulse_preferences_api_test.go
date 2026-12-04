package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestLifePulsePreferencesRoutesUsePackagedOwnerSessionBoundary(t *testing.T) {
	want := map[string]apiRoutePolicy{
		"GET /api/v1/life-pulse/preferences":    apiRoutePackagedOwnerSessionRead,
		"PUT /api/v1/life-pulse/preferences":    apiRoutePackagedOwnerSessionWrite,
		"DELETE /api/v1/life-pulse/preferences": apiRoutePackagedOwnerSessionWrite,
	}
	for _, route := range (&Handler{}).apiRoutes() {
		if policy, ok := want[route.pattern]; ok {
			if route.policy != policy {
				t.Errorf("Life Pulse preferences route %q policy = %d, want %d", route.pattern, route.policy, policy)
			}
			delete(want, route.pattern)
		}
	}
	for route := range want {
		t.Errorf("Life Pulse preferences route %q is missing", route)
	}
}

func TestLifePulsePreferencesWritesRejectRendererIdentityAndRequireOwnerSession(t *testing.T) {
	factoryCalls := 0
	handler := &Handler{lifePulsePreferencesRepositoryFactory: func(context.Context, ownerauth.OwnerSession) (agentcontext.LifePulsePreferencesRepository, error) {
		factoryCalls++
		return nil, errors.New("must not receive renderer-selected owner")
	}}
	ownerBody := `{"owner_id":"attacker","expected_store_id":"store-1","expected_store_revision":0,"expected_preference_revision":0,"preferences":{}}`
	request := httptest.NewRequest(http.MethodPut, "/api/v1/life-pulse/preferences", strings.NewReader(ownerBody))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.saveLifePulsePreferences(response, request)
	if response.Code != http.StatusBadRequest || factoryCalls != 0 {
		t.Fatalf("PUT preferences with renderer identity = %d, factory calls %d; want strict-schema 400 and zero calls", response.Code, factoryCalls)
	}

	validShape := `{"expected_store_id":"store-1","expected_store_revision":0,"expected_preference_revision":0,"preferences":{}}`
	forgetShape := `{"expected_store_id":"store-1","expected_store_revision":0,"expected_preference_revision":0}`
	for _, operation := range []struct {
		method  string
		path    string
		body    string
		handler http.HandlerFunc
	}{
		{method: http.MethodGet, path: "/api/v1/life-pulse/preferences", handler: handler.readLifePulsePreferences},
		{method: http.MethodPut, path: "/api/v1/life-pulse/preferences", body: validShape, handler: handler.saveLifePulsePreferences},
		{method: http.MethodDelete, path: "/api/v1/life-pulse/preferences", body: forgetShape, handler: handler.forgetLifePulsePreferences},
	} {
		request := httptest.NewRequest(operation.method, operation.path, strings.NewReader(operation.body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		operation.handler(response, request)
		if response.Code != http.StatusUnauthorized || factoryCalls != 0 {
			t.Errorf("%s preferences without owner session = %d, factory calls %d; want 401 and no repository", operation.method, response.Code, factoryCalls)
		}
	}
}

func TestLifePulsePreferencesWriteReceiptBindsExactOwnerRecord(t *testing.T) {
	preferences := apiLifePulsePreferencesFixture()
	digest, err := agentcontext.LifePulsePreferencesDigest(preferences)
	if err != nil {
		t.Fatalf("LifePulsePreferencesDigest(fixture): %v", err)
	}
	ownerBinding := agentcontext.LifePulsePreferencesOwnerBinding("bhg-owner:" + strings.Repeat("a", 64))
	storeID := "pp-" + strings.Repeat("b", 32)
	request := lifePulsePreferencesWriteRequest{ExpectedStoreID: storeID, ExpectedStoreRevision: 4, ExpectedPreferenceRevision: 2, Preferences: preferences}
	result := agentcontext.LifePulsePreferencesWriteResult{
		Snapshot: agentcontext.LifePulsePreferencesSnapshot{OwnerBinding: ownerBinding, StoreID: storeID, StoreRevision: 5, PreferenceRevision: 3, Digest: digest, Preferences: &preferences},
		Receipt:  agentcontext.LifePulsePreferencesReadbackReceipt{OwnerBinding: ownerBinding, StoreID: storeID, CommittedStoreRevision: 5, PreferenceRevision: 3, Digest: digest},
	}
	if err := validateLifePulsePreferencesWriteResult(ownerBinding, request, result); err != nil {
		t.Fatalf("validateLifePulsePreferencesWriteResult(valid receipt) error = %v", err)
	}

	wrongRecord := result
	changed := preferences
	changed.Topics = append([]agentcontext.LifePulsePreferenceTopic(nil), preferences.Topics...)
	changed.Topics[0].Term = "Different synthetic topic"
	wrongRecord.Snapshot.Preferences = &changed
	if err := validateLifePulsePreferencesWriteResult(ownerBinding, request, wrongRecord); !errors.Is(err, agentcontext.ErrLifePulsePreferencesReadbackMismatch) {
		t.Fatalf("validateLifePulsePreferencesWriteResult(changed record) error = %v, want readback mismatch", err)
	}

	wrongOwner := result
	wrongOwner.Receipt.OwnerBinding = agentcontext.LifePulsePreferencesOwnerBinding("bhg-owner:" + strings.Repeat("c", 64))
	if err := validateLifePulsePreferencesWriteResult(ownerBinding, request, wrongOwner); !errors.Is(err, agentcontext.ErrLifePulsePreferencesReadbackMismatch) {
		t.Fatalf("validateLifePulsePreferencesWriteResult(wrong owner) error = %v, want readback mismatch", err)
	}
}

func apiLifePulsePreferencesFixture() agentcontext.LifePulsePreferences {
	return agentcontext.LifePulsePreferences{SchemaVersion: agentcontext.LifePulsePreferencesSchemaVersion, Topics: []agentcontext.LifePulsePreferenceTopic{
		{Category: "sports", Term: "Synthetic Seattle Storm"},
		{Category: "news", Term: "Synthetic space events"},
	}}
}
