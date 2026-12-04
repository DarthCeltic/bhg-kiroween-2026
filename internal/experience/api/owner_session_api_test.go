package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

type fakeOwnerSessionWorkflow struct {
	options     ownerauth.ActionOptions
	beginErr    error
	complete    ownerauth.OwnerSession
	completeErr error
	resolved    ownerauth.OwnerSession
	resolveErr  error
	revokeErr   error
	revokedID   string
}

func (f *fakeOwnerSessionWorkflow) BeginOwnerSession(context.Context) (ownerauth.ActionOptions, error) {
	return f.options, f.beginErr
}

func (f *fakeOwnerSessionWorkflow) CompleteOwnerSession(context.Context, string, []byte) (ownerauth.OwnerSession, error) {
	return f.complete, f.completeErr
}

func (f *fakeOwnerSessionWorkflow) ResolveOwnerSession(context.Context, string) (ownerauth.OwnerSession, error) {
	return f.resolved, f.resolveErr
}

func (f *fakeOwnerSessionWorkflow) RevokeOwnerSession(_ context.Context, _, sessionID string) error {
	f.revokedID = sessionID
	return f.revokeErr
}

func TestOwnerSessionOptionsExposeExactActionButNeverMintToken(t *testing.T) {
	fake := &fakeOwnerSessionWorkflow{options: ownerauth.ActionOptions{
		CeremonyID: "ceremony-1",
		Action:     authority.OwnerAction{ActionID: "bhg.owner-session.local-workbench.v1", Operation: "owner.session.establish_local_workbench"},
		Payload:    []byte(`{"purpose":"establish-local-workbench-owner-session"}`), Evidence: []byte(`{"kind":"owner-session"}`),
	}}
	handler := &Handler{ownerSessions: fake}
	response := httptest.NewRecorder()
	handler.ownerSessionOptions(response, httptest.NewRequest(http.MethodPost, "/api/v1/owner-session/options", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "owner.session.establish_local_workbench") || !strings.Contains(response.Body.String(), "establish-local-workbench-owner-session") {
		t.Fatalf("owner-session options = %d %s, want action and exact display payload", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "session_id") || strings.Contains(response.Body.String(), "owner_id") || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("owner-session options leaked identity/token material or was cacheable: headers=%v body=%s", response.Header(), response.Body.String())
	}
}

func TestOwnerSessionStatusClearsInvalidCookieWithoutEchoingIt(t *testing.T) {
	fake := &fakeOwnerSessionWorkflow{resolveErr: ownerauth.ErrOwnerSessionRejected}
	handler := &Handler{ownerSessions: fake}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/owner-session/status", nil)
	request.AddCookie(&http.Cookie{Name: ownerSessionCookieName, Value: "invalid-bearer-token"})
	response := httptest.NewRecorder()
	handler.ownerSessionStatus(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"verified":false`) || strings.Contains(response.Body.String(), "invalid-bearer-token") {
		t.Fatalf("owner-session status = %d %s, want false with no bearer echo", response.Code, response.Body.String())
	}
	cleared, err := http.ParseSetCookie(response.Header().Get("Set-Cookie"))
	if err != nil || cleared == nil || cleared.MaxAge >= 0 || cleared.Path != "/api/v1" || !cleared.HttpOnly || !cleared.Secure || cleared.SameSite != http.SameSiteStrictMode {
		t.Fatalf("invalid session cookie was not safely cleared: cookie=%+v error=%v", cleared, err)
	}
}

func TestGmailOwnerResolverNeverAcceptsRendererIdentity(t *testing.T) {
	fake := &fakeOwnerSessionWorkflow{resolveErr: errors.New("unknown token")}
	handler := &Handler{ownerSessions: fake}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/gmail/account?owner_id=attacker&session_id=attacker", nil)
	request.Header.Set("X-BHG-Owner-ID", "attacker")
	if _, err := handler.ResolveGmailOwnerSession(context.Background(), request); err == nil {
		t.Fatal("ResolveGmailOwnerSession accepted renderer-supplied identity without a service cookie")
	}
	request.AddCookie(&http.Cookie{Name: ownerSessionCookieName, Value: "opaque-cookie-token"})
	if _, err := handler.ResolveGmailOwnerSession(context.Background(), request); err == nil {
		t.Fatal("ResolveGmailOwnerSession accepted an unresolved service cookie")
	}
}

func TestOwnerSessionCookieIsSecureHttpOnlyAndNarrowlyScoped(t *testing.T) {
	expires := time.Now().Add(5 * time.Minute).UTC()
	response := httptest.NewRecorder()
	setOwnerSessionCookie(response, strings.Repeat("s", 43), expires)
	cookie, err := http.ParseSetCookie(response.Header().Get("Set-Cookie"))
	if err != nil || cookie == nil {
		t.Fatalf("ParseSetCookie() = %v, %v", cookie, err)
	}
	if cookie.Name != ownerSessionCookieName || cookie.Path != "/api/v1" || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Domain != "" || cookie.Value != strings.Repeat("s", 43) {
		t.Fatalf("owner session cookie attributes = %+v; want host-only, API-scoped, secure, HttpOnly, Strict", cookie)
	}
}

func TestOwnerSessionRoutesUseBootstrapPolicy(t *testing.T) {
	want := map[string]bool{
		"GET /api/v1/owner-session/status":    false,
		"POST /api/v1/owner-session/options":  false,
		"POST /api/v1/owner-session/complete": false,
		"POST /api/v1/owner-session/revoke":   false,
	}
	for _, route := range (&Handler{}).apiRoutes() {
		if _, ok := want[route.pattern]; ok {
			want[route.pattern] = route.policy == apiRouteOwnerBootstrap
		}
	}
	for route, bootstrap := range want {
		if !bootstrap {
			t.Errorf("owner session route %q is missing or not protected by the owner-verification bootstrap policy", route)
		}
	}
}

func TestModelOracleAdoptionRoutesRequireVerifiedOwnerSession(t *testing.T) {
	want := map[string]bool{
		"GET /api/v1/models/evaluations/oracle-adoption":           false,
		"POST /api/v1/models/evaluations/oracle-adoption/options":  false,
		"POST /api/v1/models/evaluations/oracle-adoption/complete": false,
		"POST /api/v1/models/evaluations/oracle-adoption/cancel":   false,
	}
	for _, route := range (&Handler{}).apiRoutes() {
		if _, ok := want[route.pattern]; ok {
			want[route.pattern] = route.policy == apiRouteOwnerVerified
		}
	}
	for route, protected := range want {
		if !protected {
			t.Errorf("model oracle adoption route %q is missing or not protected by the signed-in owner-session policy", route)
		}
	}
}

func TestHouseholdPlanRoutesUsePackagedOwnerSessionBoundary(t *testing.T) {
	want := map[string]apiRoutePolicy{
		"GET /api/v1/household-plan": apiRoutePackagedOwnerSessionRead,
		"PUT /api/v1/household-plan": apiRoutePackagedOwnerSessionWrite,
	}
	for _, route := range (&Handler{}).apiRoutes() {
		if policy, ok := want[route.pattern]; ok {
			if route.policy != policy {
				t.Errorf("household plan route %q policy = %d, want %d", route.pattern, route.policy, policy)
			}
			delete(want, route.pattern)
		}
	}
	for route := range want {
		t.Errorf("household plan route %q is missing", route)
	}
}

func TestHouseholdPlanUpgradeRequiredReturnsActionableConflict(t *testing.T) {
	response := httptest.NewRecorder()
	writeHouseholdPlanRepositoryError(response, agentcontext.ErrHouseholdPlanUpgradeRequired)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "reload with the current BHG version") || !strings.Contains(response.Body.String(), "nothing changed") {
		t.Fatalf("writeHouseholdPlanRepositoryError(upgrade required) = %d %s; want actionable conflict and unchanged-record notice", response.Code, response.Body.String())
	}
}

func TestHouseholdPlanWriteRejectsRendererOwnerAndRequiresVerifiedSession(t *testing.T) {
	factoryCalls := 0
	handler := &Handler{householdPlanRepositoryFactory: func(context.Context, ownerauth.OwnerSession) (agentcontext.HouseholdPlanRepository, error) {
		factoryCalls++
		return nil, errors.New("must not receive renderer-selected owner")
	}}

	ownerBody := `{"owner_id":"attacker","expected_store_id":"store-1","expected_store_revision":0,"expected_plan_revision":0,"plan":{}}`
	request := httptest.NewRequest(http.MethodPut, "/api/v1/household-plan", strings.NewReader(ownerBody))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.saveHouseholdPlan(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("PUT household plan with renderer owner = %d %s; want strict-schema 400", response.Code, response.Body.String())
	}
	if factoryCalls != 0 {
		t.Fatalf("household plan factory calls after renderer owner body = %d, want zero", factoryCalls)
	}

	validShape := `{"expected_store_id":"store-1","expected_store_revision":0,"expected_plan_revision":0,"plan":{}}`
	request = httptest.NewRequest(http.MethodPut, "/api/v1/household-plan", strings.NewReader(validShape))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.saveHouseholdPlan(response, request)
	if response.Code != http.StatusUnauthorized || factoryCalls != 0 {
		t.Fatalf("PUT household plan without broker session = %d factory calls %d body=%s; want 401 and no repository", response.Code, factoryCalls, response.Body.String())
	}
}

func TestHouseholdPlanWriteResultMustBindCurrentRequest(t *testing.T) {
	plan := apiHouseholdPlanFixture()
	digest, err := agentcontext.HouseholdPlanDigest(plan)
	if err != nil {
		t.Fatalf("HouseholdPlanDigest(fixture): %v", err)
	}
	ownerBinding := agentcontext.HouseholdPlanOwnerBinding("bhg-owner:" + strings.Repeat("a", 64))
	storeID := "pp-" + strings.Repeat("b", 32)
	result := agentcontext.HouseholdPlanWriteResult{
		Snapshot: agentcontext.HouseholdPlanSnapshot{
			OwnerBinding: ownerBinding, StoreID: storeID, StoreRevision: 2, PlanStoreRevision: 1,
			PlanRevision: 1, Digest: digest, Plan: &plan,
		},
		Receipt: agentcontext.HouseholdPlanReadbackReceipt{
			OwnerBinding: ownerBinding, StoreID: storeID, CommittedStoreRevision: 1,
			PlanRevision: 1, Digest: digest,
		},
	}
	if err := validateHouseholdPlanWriteResult(ownerBinding, storeID, 0, 0, plan, result); err != nil {
		t.Fatalf("validateHouseholdPlanWriteResult(unrelated store revision advance) error = %v, want nil", err)
	}

	oldStoreReceipt := result
	oldStoreReceipt.Snapshot.StoreID = "pp-" + strings.Repeat("c", 32)
	oldStoreReceipt.Receipt.StoreID = oldStoreReceipt.Snapshot.StoreID
	if err := validateHouseholdPlanWriteResult(ownerBinding, storeID, 0, 0, plan, oldStoreReceipt); !errors.Is(err, agentcontext.ErrHouseholdPlanReadbackMismatch) {
		t.Fatalf("validateHouseholdPlanWriteResult(self-consistent old store receipt) error = %v, want readback mismatch", err)
	}

	wrongCommitRevision := result
	wrongCommitRevision.Snapshot.PlanStoreRevision = 2
	wrongCommitRevision.Receipt.CommittedStoreRevision = 2
	if err := validateHouseholdPlanWriteResult(ownerBinding, storeID, 0, 0, plan, wrongCommitRevision); !errors.Is(err, agentcontext.ErrHouseholdPlanReadbackMismatch) {
		t.Fatalf("validateHouseholdPlanWriteResult(self-consistent wrong commit revision) error = %v, want readback mismatch", err)
	}

	oldPlan := plan
	oldTasks := append([]agentcontext.HouseholdPlanTask(nil), (*plan.HouseholdTasks)...)
	oldPlan.HouseholdTasks = &oldTasks
	oldPlan.HouseholdTask.Title = "Different synthetic owner plan"
	(*oldPlan.HouseholdTasks)[0].Title = "Different synthetic owner plan"
	oldDigest, err := agentcontext.HouseholdPlanDigest(oldPlan)
	if err != nil {
		t.Fatalf("HouseholdPlanDigest(old plan fixture): %v", err)
	}
	oldPlanReceipt := result
	oldPlanReceipt.Snapshot.Plan = &oldPlan
	oldPlanReceipt.Snapshot.Digest = oldDigest
	oldPlanReceipt.Receipt.Digest = oldDigest
	if err := validateHouseholdPlanWriteResult(ownerBinding, storeID, 0, 0, plan, oldPlanReceipt); !errors.Is(err, agentcontext.ErrHouseholdPlanReadbackMismatch) {
		t.Fatalf("validateHouseholdPlanWriteResult(self-consistent different plan) error = %v, want readback mismatch", err)
	}
}

func apiHouseholdPlanFixture() agentcontext.HouseholdPlan {
	tasks := []agentcontext.HouseholdPlanTask{
		{ID: "household-recycling", Title: "Put the recycling out", Date: "2026-11-16"},
		{ID: "household-school-form", Title: "Return school form", Date: "2026-11-17"},
	}
	return agentcontext.HouseholdPlan{
		SchemaVersion:  agentcontext.HouseholdPlanSchemaVersion,
		WorkDate:       "2026-11-16",
		HouseholdTask:  agentcontext.HouseholdPlanTask{Title: "Put the recycling out", Date: "2026-11-16"},
		HouseholdTasks: &tasks,
		WeeklyShift: agentcontext.HouseholdPlanShift{
			Title: "Afternoon shift", StartTime: "15:00", EndTime: "16:00", Source: "owner-entered",
		},
		HouseholdHandoff: agentcontext.HouseholdPlanHandoff{
			Title: "Pickup", Time: "16:00", Place: "Community school", TravelMinutes: 15,
			Source: "owner-entered", Status: "open", Responsibility: "owner",
		},
	}
}

var _ ownerSessionWorkflow = (*fakeOwnerSessionWorkflow)(nil)
var _ GmailOwnerSessionResolver = (*Handler)(nil)
