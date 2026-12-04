package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type genericOnlyOwnerActionAuthorizer struct{ status securityBoundaryStatus }

func (a *genericOnlyOwnerActionAuthorizer) SecurityBoundaryStatus() securityBoundaryStatus {
	return a.status
}

func (*genericOnlyOwnerActionAuthorizer) AuthorizeSensitiveAction(context.Context, *http.Request) error {
	return nil
}

func TestAssertionResolutionRouteRequiresConfirmationAndExactCurrentClaims(t *testing.T) {
	store := evidence.NewStore()
	first := addAPIResolutionClaim(t, store, "USD 75 per hour")
	second := addAPIResolutionClaim(t, store, "USD 90 per hour")
	handler := newAuthorizedTestHandler(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
	query := evidence.AssertionKnowledgeQuery{
		Scope:     evidence.AssertionScope{ProjectID: "project-resolution", AgreementID: "agreement-resolution"},
		Predicate: "hourly rate", ValidDate: "2026-11-02", AsKnownAt: time.Now().UTC().Add(time.Second),
	}
	view, err := store.QueryAssertionsAsKnownAt(query)
	if err != nil || view.Outcome != evidence.AssertionKnowledgeConflictingValues || len(view.ResolutionCandidates) != 2 {
		t.Fatalf("QueryAssertionsAsKnownAt() = (%+v, %v), want two current candidates", view, err)
	}

	request := assertionResolutionRequest{
		ProjectID: query.Scope.ProjectID, AgreementID: query.Scope.AgreementID, Predicate: query.Predicate,
		ValidDate: query.ValidDate, Action: evidence.AssertionResolutionActionSelected,
		SelectedAssertionID: second.ID, Claims: view.ResolutionCandidates,
	}
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/assertions/resolutions", string(body)))
	if response.Code != http.StatusBadRequest || len(store.Overview().AssertionResolutionEvents) != 0 {
		t.Fatalf("resolution without confirmation status/events = %d/%d, want 400/0; body=%s", response.Code, len(store.Overview().AssertionResolutionEvents), response.Body.String())
	}

	request.Confirm = true
	body, err = json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/assertions/resolutions", string(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("confirmed resolution status = %d; body=%s, want 200", response.Code, response.Body.String())
	}
	var event evidence.AssertionResolutionEvent
	if err := json.Unmarshal(response.Body.Bytes(), &event); err != nil {
		t.Fatalf("decode resolution response: %v", err)
	}
	if event.Action != evidence.AssertionResolutionActionSelected || event.SelectedAssertionID != second.ID || event.Version != 1 || len(event.Claims) != 2 {
		t.Fatalf("confirmed resolution response = %+v, want exact selected claim and complete conflict set", event)
	}
	if len(event.ActorProof.ActionSHA256) != 64 || len(event.ActorProof.CredentialSHA256) != 64 || len(event.ActorProof.ChallengeID) != 32 || event.ActorProof.VerifiedAt.IsZero() || !event.ActorProof.ExpiresAt.After(event.ActorProof.VerifiedAt) {
		t.Fatalf("confirmed resolution actor proof = %+v, want a redacted exact-action challenge record", event.ActorProof)
	}

	query.AsKnownAt = event.RecordedAt
	view, err = store.QueryAssertionsAsKnownAt(query)
	if err != nil || view.ResolutionState != evidence.AssertionResolutionStateOwnerSelected || view.Resolution == nil || view.Resolution.ID != event.ID || len(view.ResolutionHistory) != 1 {
		t.Fatalf("history query after resolution = (%+v, %v), want visible owner selection", view, err)
	}

	staleChoice := request
	staleChoice.SelectedAssertionID = first.ID
	body, err = json.Marshal(staleChoice)
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/assertions/resolutions", string(body)))
	if response.Code != http.StatusConflict || len(store.Overview().AssertionResolutionEvents) != 1 {
		t.Fatalf("stale owner-choice status/events = %d/%d, want 409/1; body=%s", response.Code, len(store.Overview().AssertionResolutionEvents), response.Body.String())
	}

	request.Claims = append([]evidence.AssertionResolutionClaim(nil), request.Claims...)
	request.Claims[0].AssertionSHA256 = strings.Repeat("a", 64)
	body, err = json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/assertions/resolutions", string(body)))
	if response.Code != http.StatusConflict || len(store.Overview().AssertionResolutionEvents) != 1 {
		t.Fatalf("stale candidate response status/events = %d/%d, want 409/1; body=%s", response.Code, len(store.Overview().AssertionResolutionEvents), response.Body.String())
	}
}

func TestAssertionResolutionRequiresExactActionAuthorizer(t *testing.T) {
	store := evidence.NewStore()
	first := addAPIResolutionClaim(t, store, "USD 75 per hour")
	addAPIResolutionClaim(t, store, "USD 90 per hour")
	view, err := store.QueryAssertionsAsKnownAt(evidence.AssertionKnowledgeQuery{
		Scope:     evidence.AssertionScope{ProjectID: "project-resolution", AgreementID: "agreement-resolution"},
		Predicate: "hourly rate", ValidDate: "2026-11-02", AsKnownAt: time.Now().UTC().Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	request := assertionResolutionRequest{
		ProjectID: view.ProjectID, AgreementID: view.AgreementID, Predicate: view.Predicate,
		ValidDate: view.ValidDate, Action: evidence.AssertionResolutionActionSelected,
		SelectedAssertionID: first.ID, Claims: view.ResolutionCandidates, Confirm: true,
	}
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	genericOnly := &genericOnlyOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := newHandlerWithSensitiveOwnerActionAuthorizer(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, genericOnly)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/assertions/resolutions", string(body)))
	if response.Code != http.StatusConflict || len(store.Overview().AssertionResolutionEvents) != 0 {
		t.Fatalf("generic-only owner authorization = %d/%d, want fail-closed 409 with no proof or event; body=%s", response.Code, len(store.Overview().AssertionResolutionEvents), response.Body.String())
	}
}

func TestAssertionResolutionRejectsProofForDifferentAction(t *testing.T) {
	store := evidence.NewStore()
	first := addAPIResolutionClaim(t, store, "USD 75 per hour")
	addAPIResolutionClaim(t, store, "USD 90 per hour")
	view, err := store.QueryAssertionsAsKnownAt(evidence.AssertionKnowledgeQuery{
		Scope:     evidence.AssertionScope{ProjectID: "project-resolution", AgreementID: "agreement-resolution"},
		Predicate: "hourly rate", ValidDate: "2026-11-02", AsKnownAt: time.Now().UTC().Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	request := assertionResolutionRequest{
		ProjectID: view.ProjectID, AgreementID: view.AgreementID, Predicate: view.Predicate,
		ValidDate: view.ValidDate, Action: evidence.AssertionResolutionActionSelected,
		SelectedAssertionID: first.ID, Claims: view.ResolutionCandidates, Confirm: true,
	}
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), mismatchExactAction: true}
	handler := newHandlerWithSensitiveOwnerActionAuthorizer(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, authorizer)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/assertions/resolutions", string(body)))
	if response.Code != http.StatusConflict || len(store.Overview().AssertionResolutionEvents) != 0 || authorizer.exactCalls != 1 {
		t.Fatalf("mismatched exact-action proof = %d/%d/%d, want 409, no event, one proof check; body=%s", response.Code, len(store.Overview().AssertionResolutionEvents), authorizer.exactCalls, response.Body.String())
	}
}

func TestAssertionResolutionOwnerActionCanonicalizesClaimsAndBindsChoice(t *testing.T) {
	base := assertionResolutionRequest{
		ProjectID: "project", AgreementID: "agreement", Predicate: "hourly rate", ValidDate: "2026-11-02",
		Action: evidence.AssertionResolutionActionSelected, SelectedAssertionID: "assertion-b", Confirm: true,
		Claims: []evidence.AssertionResolutionClaim{
			{AssertionID: "assertion-b", AssertionVersion: 2, AssertionSHA256: strings.Repeat("b", 64)},
			{AssertionID: "assertion-a", AssertionVersion: 1, AssertionSHA256: strings.Repeat("a", 64)},
		},
	}
	first, err := assertionResolutionOwnerAction(base)
	if err != nil {
		t.Fatal(err)
	}
	base.Claims[0], base.Claims[1] = base.Claims[1], base.Claims[0]
	second, err := assertionResolutionOwnerAction(base)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("owner action depends on claim input order: first=%+v second=%+v", first, second)
	}
	base.SelectedAssertionID = "assertion-a"
	changed, err := assertionResolutionOwnerAction(base)
	if err != nil {
		t.Fatal(err)
	}
	if changed == first {
		t.Fatal("owner action digest did not change when the selected claim changed")
	}
}

func addAPIResolutionClaim(t *testing.T, store *evidence.Store, value string) evidence.Assertion {
	t.Helper()
	content := []byte("Synthetic agreement states rate " + value + ".")
	source, err := store.ImportWithScope(content, "synthetic-rate.txt", "text/plain; charset=utf-8", "", "project-resolution", "agreement-resolution")
	if err != nil {
		t.Fatalf("ImportWithScope() error = %v", err)
	}
	span, err := store.CreateSpan(source.ID, 0, len(content))
	if err != nil {
		t.Fatalf("CreateSpan() error = %v", err)
	}
	assertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-resolution", AgreementID: "agreement-resolution",
		Predicate: "hourly rate", Value: value, ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(%q) error = %v", value, err)
	}
	return assertion
}
