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

func TestAcceptedPlanRoutesUsePackagedOwnerSessionBoundary(t *testing.T) {
	want := map[string]apiRoutePolicy{
		"GET /api/v1/accepted-plan":          apiRoutePackagedOwnerSessionRead,
		"PUT /api/v1/accepted-plan":          apiRoutePackagedOwnerSessionWrite,
		"PUT /api/v1/accepted-plan/proposal": apiRoutePackagedOwnerSessionWrite,
		"POST /api/v1/accepted-plan/forget":  apiRoutePackagedOwnerSessionWrite,
	}
	for _, route := range (&Handler{}).apiRoutes() {
		if policy, ok := want[route.pattern]; ok {
			if route.policy != policy {
				t.Errorf("accepted plan route %q policy = %d, want %d", route.pattern, route.policy, policy)
			}
			delete(want, route.pattern)
		}
	}
	for route := range want {
		t.Errorf("accepted plan route %q is missing", route)
	}
}

func TestAcceptedPlanWriteRejectsRendererOwnerAndRequiresVerifiedSession(t *testing.T) {
	factoryCalls := 0
	handler := &Handler{acceptedPlanRepositoryFactory: func(context.Context, ownerauth.OwnerSession) (agentcontext.AcceptedPlanRepository, error) {
		factoryCalls++
		return nil, errors.New("must not receive renderer-selected owner")
	}}

	ownerBody := `{"owner_id":"attacker","expected_store_id":"store-1","expected_store_revision":0,"expected_plan_revision":0,"plan":{}}`
	request := httptest.NewRequest(http.MethodPut, "/api/v1/accepted-plan", strings.NewReader(ownerBody))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.saveAcceptedPlan(response, request)
	if response.Code != http.StatusBadRequest || factoryCalls != 0 {
		t.Fatalf("PUT accepted plan with renderer owner = %d, factory calls %d; want strict-schema 400 and zero calls", response.Code, factoryCalls)
	}

	validShape := `{"expected_store_id":"store-1","expected_store_revision":0,"expected_plan_revision":0,"plan":{}}`
	request = httptest.NewRequest(http.MethodPut, "/api/v1/accepted-plan", strings.NewReader(validShape))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.saveAcceptedPlan(response, request)
	if response.Code != http.StatusUnauthorized || factoryCalls != 0 {
		t.Fatalf("PUT accepted plan without broker session = %d, factory calls %d; want 401 and no repository", response.Code, factoryCalls)
	}
}

func TestAcceptedPlanWriteResultMustBindCurrentRequest(t *testing.T) {
	plan := apiAcceptedPlanFixture()
	digest, err := agentcontext.AcceptedPlanDigest(plan)
	if err != nil {
		t.Fatalf("AcceptedPlanDigest(fixture): %v", err)
	}
	ownerBinding := agentcontext.AcceptedPlanOwnerBinding("bhg-owner:" + strings.Repeat("a", 64))
	storeID := "pp-" + strings.Repeat("b", 32)
	recordedAt := "2026-11-15T12:00:00Z"
	result := agentcontext.AcceptedPlanWriteResult{
		Snapshot: agentcontext.AcceptedPlanSnapshot{
			OwnerBinding: ownerBinding, StoreID: storeID, StoreRevision: 2, PlanStoreRevision: 1,
			PlanRevision: 1, Digest: digest, Current: &plan,
			History: []agentcontext.AcceptedPlanRevision{{PlanRevision: 1, StoreRevision: 1, RecordedAt: recordedAt, Digest: digest, Plan: plan}},
		},
		Receipt: agentcontext.AcceptedPlanReadbackReceipt{
			OwnerBinding: ownerBinding, StoreID: storeID, PlanID: plan.PlanID, CommittedStoreRevision: 1,
			PlanRevision: 1, Digest: digest, RecordedAt: recordedAt,
		},
	}
	if err := validateAcceptedPlanWriteResult(ownerBinding, storeID, 0, 0, plan, result); err != nil {
		t.Fatalf("validateAcceptedPlanWriteResult(valid receipt) error = %v", err)
	}

	wrongCurrent := result
	wrongPlan := plan
	wrongPlan.Goal.SelectedSchedule = "reserve-first"
	wrongCurrent.Snapshot.Current = &wrongPlan
	if err := validateAcceptedPlanWriteResult(ownerBinding, storeID, 0, 0, plan, wrongCurrent); !errors.Is(err, agentcontext.ErrAcceptedPlanReadbackMismatch) {
		t.Fatalf("validateAcceptedPlanWriteResult(different current plan) error = %v, want readback mismatch", err)
	}

	wrongReceipt := result
	wrongReceipt.Receipt.RecordedAt = "2026-11-15T12:00:01Z"
	if err := validateAcceptedPlanWriteResult(ownerBinding, storeID, 0, 0, plan, wrongReceipt); !errors.Is(err, agentcontext.ErrAcceptedPlanReadbackMismatch) {
		t.Fatalf("validateAcceptedPlanWriteResult(wrong timestamp receipt) error = %v, want readback mismatch", err)
	}
}

func TestAcceptedPlanProposalWriteResultMustBindCurrentRequest(t *testing.T) {
	plan := apiAcceptedPlanFixture()
	proposalPlan := plan
	proposalPlan.Origin = "owner-entered"
	proposalPlan.Goal.SelectedSchedule = "reserve-first"
	proposal := agentcontext.AcceptedPlanProposal{
		SchemaVersion: agentcontext.AcceptedPlanProposalSchemaVersion,
		PlanID:        plan.PlanID, BasePlanRevision: 2, Reason: "Review this synthetic proposal.", Plan: proposalPlan,
	}
	digest, err := agentcontext.AcceptedPlanProposalDigest(proposal)
	if err != nil {
		t.Fatalf("AcceptedPlanProposalDigest(fixture): %v", err)
	}
	ownerBinding := agentcontext.AcceptedPlanOwnerBinding("bhg-owner:" + strings.Repeat("c", 64))
	storeID := "pp-" + strings.Repeat("d", 32)
	recordedAt := "2026-11-16T12:00:00Z"
	result := agentcontext.AcceptedPlanProposalWriteResult{
		Snapshot: agentcontext.AcceptedPlanSnapshot{
			OwnerBinding: ownerBinding, StoreID: storeID, StoreRevision: 5, PlanStoreRevision: 3,
			PlanRevision: 2, History: []agentcontext.AcceptedPlanRevision{{PlanRevision: 2, StoreRevision: 3, RecordedAt: recordedAt, Digest: strings.Repeat("a", 64), Plan: plan}},
			Proposal: &agentcontext.AcceptedPlanProposalRevision{
				Status: "proposed", ProposalRevision: 1, StoreRevision: 5, BasePlanRevision: 2,
				RecordedAt: recordedAt, Digest: digest, Proposal: proposal,
			},
		},
		Receipt: agentcontext.AcceptedPlanProposalReadbackReceipt{
			OwnerBinding: ownerBinding, StoreID: storeID, PlanID: proposal.PlanID, CommittedStoreRevision: 5,
			PlanRevision: 2, ProposalRevision: 1, BasePlanRevision: 2, Digest: digest, RecordedAt: recordedAt,
		},
	}
	if err := validateAcceptedPlanProposalWriteResult(ownerBinding, storeID, 4, 2, 0, proposal, result); err != nil {
		t.Fatalf("validateAcceptedPlanProposalWriteResult(valid receipt) error = %v", err)
	}

	wrongProposal := result
	wrongProposal.Snapshot.Proposal.Proposal.Plan.Goal.SelectedSchedule = "earlier"
	if err := validateAcceptedPlanProposalWriteResult(ownerBinding, storeID, 4, 2, 0, proposal, wrongProposal); !errors.Is(err, agentcontext.ErrAcceptedPlanReadbackMismatch) {
		t.Fatalf("validateAcceptedPlanProposalWriteResult(different proposal) error = %v, want readback mismatch", err)
	}
}

func TestAcceptedPlanProposalWriteRequiresPackagedOwnerSession(t *testing.T) {
	factoryCalls := 0
	handler := &Handler{acceptedPlanRepositoryFactory: func(context.Context, ownerauth.OwnerSession) (agentcontext.AcceptedPlanRepository, error) {
		factoryCalls++
		return nil, errors.New("must not receive renderer-selected owner")
	}}
	request := httptest.NewRequest(http.MethodPut, "/api/v1/accepted-plan/proposal", strings.NewReader(`{"expected_store_id":"store-1","expected_store_revision":0,"expected_plan_revision":0,"expected_proposal_revision":0,"proposal":{}}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.saveAcceptedPlanProposal(response, request)
	if response.Code != http.StatusUnauthorized || factoryCalls != 0 {
		t.Fatalf("PUT accepted plan proposal without broker session = %d, factory calls %d; want 401 and no repository", response.Code, factoryCalls)
	}
}

func apiAcceptedPlanFixture() agentcontext.AcceptedPlan {
	return agentcontext.AcceptedPlan{
		SchemaVersion: agentcontext.AcceptedPlanSchemaVersion,
		PlanID:        "today-plan-api-synthetic",
		WorkDate:      "2026-11-16",
		Origin:        "owner-entered",
		Goal: agentcontext.AcceptedPlanGoal{
			Name: "Synthetic cushion", TargetCents: 100000, SavedCents: 5000, DueDate: "2027-04-01", CadenceDays: 14,
			SelectedSchedule: "earlier",
		},
		LongTermGoals: []agentcontext.AcceptedPlanLongTermGoal{{ID: "training-goal-api", Kind: "training", Title: "Finish synthetic class", TargetDate: "2027-01-15"}},
		Decisions:     []agentcontext.AcceptedPlanDecision{{At: "2026-11-15T12:00:00Z", Action: "accepted", Note: "Owner accepted this synthetic plan."}},
	}
}
