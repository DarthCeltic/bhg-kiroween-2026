package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFullForgetRoutesRequirePackagedOwnerAndExactActionPolicies(t *testing.T) {
	want := map[string]apiRoutePolicy{
		"GET /api/v1/storage/full-forget/status":              apiRoutePackagedOwnerSessionRead,
		"POST /api/v1/storage/full-forget/review":             apiRoutePackagedOwnerSessionRead,
		"POST /api/v1/storage/full-forget/options":            apiRoutePackagedExactOwnerAction,
		"POST /api/v1/storage/full-forget/complete":           apiRoutePackagedExactOwnerAction,
		"POST /api/v1/storage/full-forget/cancel":             apiRoutePackagedExactOwnerAction,
		"GET /api/v1/storage/full-forget/operation":           apiRoutePackagedOwnerSessionRead,
		"POST /api/v1/storage/full-forget/reconcile/options":  apiRoutePackagedExactOwnerAction,
		"POST /api/v1/storage/full-forget/reconcile/complete": apiRoutePackagedExactOwnerAction,
	}
	for _, route := range (&Handler{}).apiRoutes() {
		if policy, ok := want[route.pattern]; ok {
			if route.policy != policy {
				t.Errorf("full-forget route %q policy = %d, want %d", route.pattern, route.policy, policy)
			}
			delete(want, route.pattern)
		}
	}
	for route := range want {
		t.Errorf("full-forget route %q is missing", route)
	}
}

func TestFullForgetDefaultStatusAndReviewRemainUnavailable(t *testing.T) {
	const sessionID = "synthetic-owner-session-for-full-forget"
	handler := &Handler{}
	requestWithSession := func(method, path, body string) *http.Request {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		return request.WithContext(context.WithValue(request.Context(), activeOwnerSessionIDContextKey{}, sessionID))
	}

	status := httptest.NewRecorder()
	handler.fullForgetStatus(status, requestWithSession(http.MethodGet, "/api/v1/storage/full-forget/status", ""))
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"available":false`) ||
		!strings.Contains(status.Body.String(), `"owner_approval_qualified":false`) ||
		!strings.Contains(status.Body.String(), "exact production owner-approval authority is not qualified") ||
		strings.Contains(status.Body.String(), sessionID) {
		t.Fatalf("full-forget status = %d %s; want redacted, explicitly unavailable status", status.Code, status.Body.String())
	}

	review := httptest.NewRecorder()
	handler.reviewFullForget(review, requestWithSession(http.MethodPost, "/api/v1/storage/full-forget/review",
		`{"item_id":"synthetic-item-01","expected_version":2,"confirm_exact_scope":true}`))
	if review.Code != http.StatusServiceUnavailable || !strings.Contains(review.Body.String(), "coordinator and qualified owner-approval authority are unavailable") {
		t.Fatalf("full-forget review without a configured workflow = %d %s; want fail-closed 503", review.Code, review.Body.String())
	}
	if strings.Contains(review.Body.String(), sessionID) {
		t.Fatalf("full-forget failure response exposed the owner session: %s", review.Body.String())
	}
}

func TestFullForgetOwnerBindingIsStablePerOwnerAndOperationStatusIsBound(t *testing.T) {
	ownerOne := fullForgetOwnerBindingDigest("synthetic-owner-one")
	ownerOneAfterNewSession := fullForgetOwnerBindingDigest("synthetic-owner-one")
	ownerTwo := fullForgetOwnerBindingDigest("synthetic-owner-two")
	if !validSHA256(ownerOne) || ownerOne != ownerOneAfterNewSession || ownerOne == ownerTwo {
		t.Fatalf("owner binding digests = %q, %q, %q; want stable per synthetic owner and distinct across owners", ownerOne, ownerOneAfterNewSession, ownerTwo)
	}
	review := ContinuityFullForgetReview{
		OperationID: "0123456789abcdef0123456789abcdef", OwnerSessionSHA256: strings.Repeat("a", 64),
		StoreID: "synthetic-store-001", StoreRevision: 9, ItemID: "synthetic-item-01", ItemVersion: 2,
		ItemSHA256: strings.Repeat("b", 64), InventorySHA256: strings.Repeat("c", 64),
		BackupCount: 2, RetainedGenerationCount: 3, RetainedGenerationTargetCount: 1,
		ActionSHA256: strings.Repeat("d", 64), Scope: continuityFullForgetScope,
	}
	status := ContinuityFullForgetOperationStatus{
		State: "active-removed", Review: review, OwnerBindingSHA256: ownerOne,
	}
	if !validContinuityFullForgetOperationStatus(status, ownerOne, "") {
		t.Fatalf("validContinuityFullForgetOperationStatus(exact owner) rejected synthetic pending status: %+v", status)
	}
	if !validContinuityFullForgetOperationStatus(status, ownerOne, review.OperationID) {
		t.Fatalf("validContinuityFullForgetOperationStatus(exact operation) rejected synthetic pending status: %+v", status)
	}
	if validContinuityFullForgetOperationStatus(status, ownerOne, "ffffffffffffffffffffffffffffffff") {
		t.Fatalf("validContinuityFullForgetOperationStatus accepted a different exact operation ID")
	}
	if validContinuityFullForgetOperationStatus(status, ownerTwo, "") {
		t.Fatalf("validContinuityFullForgetOperationStatus(another owner) accepted the synthetic operation")
	}
	status.State = "complete"
	if validContinuityFullForgetOperationStatus(status, ownerOne, "") {
		t.Fatalf("validContinuityFullForgetOperationStatus accepted complete operation without its verified receipt")
	}
}
