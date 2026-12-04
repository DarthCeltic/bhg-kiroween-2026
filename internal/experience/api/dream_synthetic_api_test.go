package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/dream"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestDreamSyntheticOwnerFlowRecordsOnlyProposalDecision(t *testing.T) {
	t.Parallel()
	store := evidence.NewStore()
	createContextPacketTestAssertion(t, store, "SYNTHETIC AGREEMENT\nThe monthly cap is USD 400.\n", "The monthly cap is USD 400.", "Monthly cap", "USD 400", "2026-01-01", "", "")
	before := store.Overview()
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{evidence: store, ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	handler.registerDreamSyntheticRoutes(mux)

	list := serveDreamSyntheticRequest(mux, http.MethodGet, "/api/v1/dream/synthetic/proposals", "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"data_boundary":"process_session_only"`) {
		t.Fatalf("GET Dream proposal list = %d %s, want empty process-session list", list.Code, list.Body.String())
	}

	create := serveDreamSyntheticRequest(mux, http.MethodPost, "/api/v1/dream/synthetic/proposals", `{"fixture_id":"dream-synthetic-agreement-v1","confirm_proposal_only":true}`)
	if create.Code != http.StatusCreated {
		t.Fatalf("POST Dream synthetic proposal = %d %s, want 201", create.Code, create.Body.String())
	}
	var result dreamSyntheticProposalResponse
	if err := json.Unmarshal(create.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode created Dream proposal: %v, body %s", err, create.Body.String())
	}
	if result.Proposal.State != dream.StatePending || !result.Proposal.ProposalOnly || !result.Proposal.SessionOnly {
		t.Errorf("created proposal state = %+v, want session-only pending proposal", result.Proposal)
	}
	if result.Proposal.Evidence.OwnerValidation != "accepted_by_owner" || result.Proposal.Evidence.SourceFilename != "synthetic-dream-agreement.txt" ||
		result.Proposal.Evidence.AssertionVersion != 1 || result.Proposal.Evidence.SourceSHA256 == "" || result.Proposal.Evidence.StartByte < 0 || result.Proposal.Evidence.EndByte <= result.Proposal.Evidence.StartByte {
		t.Errorf("created proposal evidence = %+v, want source/assertion/version/quote provenance", result.Proposal.Evidence)
	}
	if result.Proposal.ReviewSHA256 == "" {
		t.Fatal("created proposal has no review SHA-256 binding")
	}
	if !strings.Contains(create.Body.String(), result.Proposal.Evidence.Quote) || strings.Contains(create.Body.String(), "This training fixture is not a real agreement") {
		t.Errorf("created proposal response quote/redaction is incorrect: %s", create.Body.String())
	}
	assertDreamEffectsFalse(t, result.Effects)
	if got := store.Overview(); !reflect.DeepEqual(got, before) {
		t.Errorf("proposal generation changed trusted Evidence Store: got %+v, want unchanged %+v", got, before)
	}

	decisionPath := "/api/v1/dream/synthetic/proposals/" + result.Proposal.ID + "/decision"
	stale := serveDreamSyntheticRequest(mux, http.MethodPost, decisionPath, `{"decision":"accepted_as_proposal","expected_review_sha256":"`+strings.Repeat("f", 64)+`"}`)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "review changed") {
		t.Fatalf("POST Dream proposal with stale review = %d %s, want 409 stale-review refusal", stale.Code, stale.Body.String())
	}
	unchanged := serveDreamSyntheticRequest(mux, http.MethodGet, "/api/v1/dream/synthetic/proposals", "")
	if unchanged.Code != http.StatusOK || !strings.Contains(unchanged.Body.String(), `"state":"pending_owner_review"`) {
		t.Fatalf("GET after stale Dream decision = %d %s, want unchanged pending proposal", unchanged.Code, unchanged.Body.String())
	}
	acceptBody, err := json.Marshal(dreamSyntheticDecisionRequest{Decision: "accepted_as_proposal", ExpectedReviewSHA256: result.Proposal.ReviewSHA256})
	if err != nil {
		t.Fatalf("marshal exact Dream review decision: %v", err)
	}
	accept := serveDreamSyntheticRequest(mux, http.MethodPost, decisionPath, string(acceptBody))
	if accept.Code != http.StatusOK {
		t.Fatalf("POST Dream proposal decision = %d %s, want 200", accept.Code, accept.Body.String())
	}
	if err := json.Unmarshal(accept.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode accepted-as-proposal decision: %v, body %s", err, accept.Body.String())
	}
	if result.Proposal.State != dream.StateAccepted || result.Proposal.DecisionAt == nil {
		t.Errorf("accept-as-proposal result = %+v, want explicit accepted_as_proposal session decision", result.Proposal)
	}
	assertDreamEffectsFalse(t, result.Effects)
	if got := store.Overview(); !reflect.DeepEqual(got, before) {
		t.Errorf("accept-as-proposal changed trusted Evidence Store: got %+v, want unchanged %+v", got, before)
	}

	replay := serveDreamSyntheticRequest(mux, http.MethodPost, "/api/v1/dream/synthetic/proposals", `{"fixture_id":"dream-synthetic-agreement-v1","confirm_proposal_only":true}`)
	if replay.Code != http.StatusOK || !strings.Contains(replay.Body.String(), `"state":"accepted_as_proposal"`) {
		t.Errorf("POST Dream synthetic proposal replay = %d %s, want same accepted proposal without duplication", replay.Code, replay.Body.String())
	}
	conflict := serveDreamSyntheticRequest(mux, http.MethodPost, decisionPath, `{"decision":"rejected_as_proposal"}`)
	if conflict.Code != http.StatusConflict {
		t.Errorf("conflicting proposal decision = %d %s, want 409", conflict.Code, conflict.Body.String())
	}
	if authorizer.calls != 7 {
		t.Errorf("owner authorization calls = %d, want one owner check for each of seven requests", authorizer.calls)
	}

	newProcess := http.NewServeMux()
	(&Handler{ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}).registerDreamSyntheticRoutes(newProcess)
	restarted := serveDreamSyntheticRequest(newProcess, http.MethodGet, "/api/v1/dream/synthetic/proposals", "")
	if !strings.Contains(restarted.Body.String(), `"proposals":[]`) {
		t.Errorf("proposal list after a new process-session cycle = %s, want empty session-only list", restarted.Body.String())
	}
}

func TestDreamSyntheticConfiguredRepositoryRecoversDecisionAfterHandlerRecreation(t *testing.T) {
	repository := &apiDreamRepository{}
	makeHandler := func() http.Handler {
		handler := newAuthorizedTestHandler(evidence.NewStore(), nil, authority.NewLocalModelGrantStore(), nil, nil)
		cycle, err := dream.NewCycleWithRepository(context.Background(), repository)
		if err != nil {
			t.Fatalf("restore synthetic Dream cycle: %v", err)
		}
		if err := ConfigureDreamCycle(handler, cycle); err != nil {
			t.Fatalf("ConfigureDreamCycle(): %v", err)
		}
		return handler
	}

	handler := makeHandler()
	create := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/proposals", `{"fixture_id":"dream-synthetic-agreement-v1","confirm_proposal_only":true}`))
	if create.Code != http.StatusCreated || !strings.Contains(create.Body.String(), `"data_boundary":"privatepersonal_candidate_unqualified"`) ||
		!strings.Contains(create.Body.String(), `"session_only":false`) {
		t.Fatalf("create persistent candidate proposal = %d %s; want explicitly unqualified durable candidate boundary", create.Code, create.Body.String())
	}
	var created dreamSyntheticProposalResponse
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode Dream synthetic proposal: %v", err)
	}
	decisionBody, err := json.Marshal(dreamSyntheticDecisionRequest{Decision: dream.StateAccepted, ExpectedReviewSHA256: created.Proposal.ReviewSHA256})
	if err != nil {
		t.Fatalf("marshal Dream synthetic decision: %v", err)
	}
	decision := httptestRequest(t, handler, localWriteRequest(http.MethodPost,
		"/api/v1/dream/synthetic/proposals/"+created.Proposal.ID+"/decision", string(decisionBody)))
	if decision.Code != http.StatusOK || !strings.Contains(decision.Body.String(), `"state":"accepted_as_proposal"`) {
		t.Fatalf("accept as proposal = %d %s; want proposal-only decision", decision.Code, decision.Body.String())
	}

	restarted := makeHandler()
	list := httptestRequest(t, restarted, localWriteRequest(http.MethodGet, "/api/v1/dream/synthetic/proposals", ""))
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"data_boundary":"privatepersonal_candidate_unqualified"`) ||
		!strings.Contains(list.Body.String(), `"state":"accepted_as_proposal"`) || !strings.Contains(list.Body.String(), `"session_only":false`) {
		t.Fatalf("GET after handler recreation = %d %s; want same durable synthetic-only proposal decision", list.Code, list.Body.String())
	}
}

type apiDreamRepository struct {
	mu       sync.Mutex
	snapshot dream.CycleSnapshot
}

func (*apiDreamRepository) PersistenceMode() string { return dream.PersistencePrivatePersonal }

func (repository *apiDreamRepository) Snapshot(ctx context.Context) (dream.CycleSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return dream.CycleSnapshot{}, err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	if repository.snapshot.SchemaVersion == 0 {
		repository.snapshot = dream.CycleSnapshot{
			SchemaVersion: dream.CycleSnapshotSchemaVersion, StoreID: "api-test-store",
			Persistence: dream.PersistencePrivatePersonal, Proposals: []dream.Proposal{}, ModelProposals: []dream.ModelProposal{},
		}
	}
	return cloneAPIDreamSnapshot(repository.snapshot), nil
}

func (repository *apiDreamRepository) Commit(ctx context.Context, storeID string, revision uint64, next dream.CycleSnapshot) (dream.CycleSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return dream.CycleSnapshot{}, err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	if repository.snapshot.SchemaVersion == 0 || repository.snapshot.StoreID != storeID || repository.snapshot.Revision != revision ||
		next.StoreID != storeID || next.Revision != revision || next.Persistence != dream.PersistencePrivatePersonal {
		return dream.CycleSnapshot{}, dream.ErrRepositoryConflict
	}
	next.Revision++
	if err := dream.ValidateCycleSnapshot(next); err != nil {
		return dream.CycleSnapshot{}, err
	}
	repository.snapshot = cloneAPIDreamSnapshot(next)
	return cloneAPIDreamSnapshot(repository.snapshot), nil
}

func cloneAPIDreamSnapshot(snapshot dream.CycleSnapshot) dream.CycleSnapshot {
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return dream.CycleSnapshot{}
	}
	var copy dream.CycleSnapshot
	if json.Unmarshal(encoded, &copy) != nil {
		return dream.CycleSnapshot{}
	}
	return copy
}

func TestDreamSyntheticOwnerCanRejectWithoutChangingEvidence(t *testing.T) {
	t.Parallel()
	store := evidence.NewStore()
	createContextPacketTestAssertion(t, store, "SYNTHETIC AGREEMENT\nThe retention term is 30 days.\n", "The retention term is 30 days.", "Retention term", "30 days", "2026-01-01", "", "")
	before := store.Overview()
	mux := http.NewServeMux()
	(&Handler{evidence: store, ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}).registerDreamSyntheticRoutes(mux)
	created := serveDreamSyntheticRequest(mux, http.MethodPost, "/api/v1/dream/synthetic/proposals", `{"fixture_id":"dream-synthetic-agreement-v1","confirm_proposal_only":true}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("POST synthetic proposal before rejection = %d %s, want 201", created.Code, created.Body.String())
	}
	var proposalResult dreamSyntheticProposalResponse
	if err := json.Unmarshal(created.Body.Bytes(), &proposalResult); err != nil {
		t.Fatalf("decode synthetic proposal before rejection: %v", err)
	}
	decisionBody, err := json.Marshal(dreamSyntheticDecisionRequest{Decision: "rejected_as_proposal", ExpectedReviewSHA256: proposalResult.Proposal.ReviewSHA256})
	if err != nil {
		t.Fatalf("marshal exact rejection decision: %v", err)
	}
	decision := serveDreamSyntheticRequest(mux, http.MethodPost, "/api/v1/dream/synthetic/proposals/"+proposalResult.Proposal.ID+"/decision", string(decisionBody))
	if decision.Code != http.StatusOK {
		t.Fatalf("POST synthetic proposal rejection = %d %s, want 200", decision.Code, decision.Body.String())
	}
	if err := json.Unmarshal(decision.Body.Bytes(), &proposalResult); err != nil {
		t.Fatalf("decode rejected-as-proposal decision: %v", err)
	}
	if proposalResult.Proposal.State != dream.StateRejected {
		t.Errorf("rejected proposal state = %q, want %q", proposalResult.Proposal.State, dream.StateRejected)
	}
	assertDreamEffectsFalse(t, proposalResult.Effects)
	if got := store.Overview(); !reflect.DeepEqual(got, before) {
		t.Errorf("reject-as-proposal changed trusted Evidence Store: got %+v, want unchanged %+v", got, before)
	}
}

func TestDreamSyntheticRoutesRequireOwnerVerificationForEveryMethod(t *testing.T) {
	t.Parallel()
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), err: errors.New("synthetic owner verification denied")}
	mux := http.NewServeMux()
	(&Handler{ownerActionAuthorizer: authorizer}).registerDreamSyntheticRoutes(mux)
	for _, request := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/dream/synthetic/proposals", nil),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/dream/synthetic/proposals", strings.NewReader(`{"fixture_id":"dream-synthetic-agreement-v1","confirm_proposal_only":true}`)),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/dream/synthetic/proposals/p/decision", strings.NewReader(`{"decision":"accepted_as_proposal"}`)),
		httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/dream/synthetic/model-proposals", nil),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/dream/synthetic/model-preview", strings.NewReader(`{"model_name":"qwen-local","model_digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`)),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/dream/synthetic/model-grants", strings.NewReader(`{}`)),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/dream/synthetic/model-proposals", strings.NewReader(`{"grant_id":"missing"}`)),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/dream/synthetic/model-proposals/p/edit", strings.NewReader(`{}`)),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/dream/synthetic/model-proposals/p/decision", strings.NewReader(`{"decision":"accepted_as_proposal"}`)),
	} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "could not be verified") {
			t.Errorf("protected Dream request %s %s = %d %s, want owner-verification denial", request.Method, request.URL.Path, response.Code, response.Body.String())
		}
	}
	if authorizer.calls != 9 {
		t.Errorf("AuthorizeSensitiveAction calls = %d, want one check for each deterministic and local-model route request", authorizer.calls)
	}
}

func TestDreamSyntheticCreateFailsClosedWithoutExactFixtureConfirmation(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	(&Handler{ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}).registerDreamSyntheticRoutes(mux)
	for _, body := range []string{
		`{"fixture_id":"other","confirm_proposal_only":true}`,
		`{"fixture_id":"dream-synthetic-agreement-v1","confirm_proposal_only":false}`,
	} {
		response := serveDreamSyntheticRequest(mux, http.MethodPost, "/api/v1/dream/synthetic/proposals", body)
		if response.Code != http.StatusBadRequest {
			t.Errorf("POST Dream create with %s = %d %s, want 400", body, response.Code, response.Body.String())
		}
	}
	list := serveDreamSyntheticRequest(mux, http.MethodGet, "/api/v1/dream/synthetic/proposals", "")
	if !strings.Contains(list.Body.String(), `"proposals":[]`) {
		t.Errorf("proposal list after rejected create = %s, want no proposal created", list.Body.String())
	}
}

func TestDreamLocalModelGrantRunsSyntheticOnlyAndRetainsOwnerReviewOutcomes(t *testing.T) {
	store := evidence.NewStore()
	before := store.Overview()
	model := learning.Model{Name: "qwen-local", Digest: strings.Repeat("a", 64), SizeBytes: 2048}
	source := dream.SyntheticSource()
	quote := "The monthly service cap is USD 400 per billing month."
	start := strings.Index(string(source), quote)
	models := &fakeLocalModels{catalog: learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{model}}}
	models.proposal = learning.ProposalBatch{
		ModelName: model.Name,
		Candidates: []learning.Proposal{
			{
				Predicate: "monthly service cap", Value: "USD 400 per billing month", Quote: quote,
				StartByte: start, EndByte: start + len([]byte(quote)), ValueCheckStatus: learning.ValueMarkersMatch,
				SourceID: "src-dream-synthetic-001", SourceSHA256: digestLocalModelInput(source),
				ModelName: model.Name, ModelDigest: model.Digest, Status: "untrusted_proposal",
			},
			{
				Predicate: "monthly cap amount", Value: "USD 400", Quote: quote,
				StartByte: start, EndByte: start + len([]byte(quote)), ValueCheckStatus: learning.ValueMarkersMatch,
				SourceID: "src-dream-synthetic-001", SourceSHA256: digestLocalModelInput(source),
				ModelName: model.Name, ModelDigest: model.Digest, Status: "untrusted_proposal",
			},
		},
	}
	handler := newAuthorizedTestHandler(store, nil, authority.NewLocalModelGrantStore(), models, nil)
	grantResponse := createDreamLocalModelGrant(t, handler, model)
	if models.proposeCalls != 0 {
		t.Fatalf("preview/grant performed local inference %d times, want zero before separate Analyze", models.proposeCalls)
	}
	if grantResponse.Grant.SourceID != "src-dream-synthetic-001" || grantResponse.Grant.SourceSHA256 != digestLocalModelInput(source) ||
		grantResponse.Grant.ModelName != model.Name || grantResponse.Grant.ModelDigest != model.Digest ||
		grantResponse.Grant.Destination != learning.OllamaBaseURL || grantResponse.Grant.Purpose != authority.LocalModelPurpose ||
		grantResponse.ModelQualificationStatus != "not_qualified" || !grantResponse.ReviewOnly {
		t.Fatalf("Dream model grant = %+v, want exact synthetic source/model/destination, unqualified review-only binding", grantResponse)
	}
	response := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/model-proposals", `{"grant_id":"`+grantResponse.Grant.ID+`"}`))
	if response.Code != http.StatusOK || models.proposeCalls != 1 || models.lastSource != string(source) {
		t.Fatalf("Dream local inference = %d, calls %d, exact synthetic input %t, body %s; want one authorized proposal call on only the fixed source", response.Code, models.proposeCalls, models.lastSource == string(source), response.Body.String())
	}
	var analyzed dreamLocalModelProposalResponse
	if err := json.Unmarshal(response.Body.Bytes(), &analyzed); err != nil {
		t.Fatalf("decode Dream local proposals: %v, body %s", err, response.Body.String())
	}
	if analyzed.DataBoundary != "process_session_only" || !analyzed.ReviewOnly || analyzed.Accepted || analyzed.Persisted ||
		analyzed.ModelQualificationStatus != "not_qualified" || !analyzed.Effects.ModelCalled ||
		analyzed.Effects.TrustedMemoryChanged || analyzed.Effects.PolicyChanged || analyzed.Effects.ApprovalChanged ||
		analyzed.Effects.OperationCreated || analyzed.Effects.ExternalOperationAttempted || len(analyzed.Proposals) != 2 {
		t.Fatalf("Dream model result = %+v, want two retained session proposals, local call only, and no trusted/provider effects", analyzed)
	}
	for _, proposal := range analyzed.Proposals {
		if proposal.State != dream.StatePending || !proposal.SessionOnly || !proposal.ProposalOnly ||
			proposal.SourceID != grantResponse.Grant.SourceID || proposal.SourceSHA256 != grantResponse.Grant.SourceSHA256 ||
			proposal.ModelName != model.Name || proposal.ModelDigest != model.Digest || proposal.ModelQualificationStatus != "not_qualified" ||
			string(source[proposal.StartByte:proposal.EndByte]) != proposal.Quote || proposal.ReviewSHA256 == "" {
			t.Errorf("Dream retained proposal = %+v, want exact synthetic source/model/span and unqualified pending review state", proposal)
		}
	}
	staleBody, err := json.Marshal(dreamSyntheticDecisionRequest{Decision: dream.StateAccepted, ExpectedReviewSHA256: strings.Repeat("f", 64)})
	if err != nil {
		t.Fatalf("marshal stale model proposal decision: %v", err)
	}
	stale := httptestRequest(t, handler, localWriteRequest(http.MethodPost,
		"/api/v1/dream/synthetic/model-proposals/"+analyzed.Proposals[0].ID+"/decision", string(staleBody)))
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "review changed") {
		t.Fatalf("stale model proposal review = %d %s, want 409 with refresh guidance", stale.Code, stale.Body.String())
	}
	unchanged := httptestRequest(t, handler, localWriteRequest(http.MethodGet, "/api/v1/dream/synthetic/model-proposals", ""))
	var unchangedList dreamLocalModelProposalListResponse
	if unchanged.Code != http.StatusOK || json.Unmarshal(unchanged.Body.Bytes(), &unchangedList) != nil ||
		len(unchangedList.Proposals) != 2 || unchangedList.Proposals[0].State != dream.StatePending {
		t.Fatalf("model proposal after stale review = %d %s, want unchanged pending state", unchanged.Code, unchanged.Body.String())
	}
	acceptBody, err := json.Marshal(dreamSyntheticDecisionRequest{Decision: dream.StateAccepted, ExpectedReviewSHA256: analyzed.Proposals[0].ReviewSHA256})
	if err != nil {
		t.Fatalf("marshal exact model proposal decision: %v", err)
	}
	accept := httptestRequest(t, handler, localWriteRequest(http.MethodPost,
		"/api/v1/dream/synthetic/model-proposals/"+analyzed.Proposals[0].ID+"/decision", string(acceptBody)))
	if accept.Code != http.StatusOK {
		t.Fatalf("accept model proposal as proposal = %d %s, want 200", accept.Code, accept.Body.String())
	}
	rejectBody, err := json.Marshal(dreamSyntheticDecisionRequest{Decision: dream.StateRejected, ExpectedReviewSHA256: analyzed.Proposals[1].ReviewSHA256})
	if err != nil {
		t.Fatalf("marshal exact model proposal rejection: %v", err)
	}
	reject := httptestRequest(t, handler, localWriteRequest(http.MethodPost,
		"/api/v1/dream/synthetic/model-proposals/"+analyzed.Proposals[1].ID+"/decision", string(rejectBody)))
	if reject.Code != http.StatusOK {
		t.Fatalf("reject model proposal = %d %s, want 200", reject.Code, reject.Body.String())
	}
	list := httptestRequest(t, handler, localWriteRequest(http.MethodGet, "/api/v1/dream/synthetic/model-proposals", ""))
	if list.Code != http.StatusOK {
		t.Fatalf("GET retained Dream model proposals = %d %s, want 200", list.Code, list.Body.String())
	}
	var retained dreamLocalModelProposalListResponse
	if err := json.Unmarshal(list.Body.Bytes(), &retained); err != nil {
		t.Fatalf("decode retained Dream model decisions: %v, body %s", err, list.Body.String())
	}
	if len(retained.Proposals) != 2 || retained.Proposals[0].State != dream.StateAccepted || retained.Proposals[1].State != dream.StateRejected ||
		retained.Proposals[0].DecisionAt == nil || retained.Proposals[1].DecisionAt == nil {
		t.Fatalf("retained Dream model review outcomes = %+v, want accepted-as-proposal and rejected session decisions", retained.Proposals)
	}
	replay := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/model-proposals", `{"grant_id":"`+grantResponse.Grant.ID+`"}`))
	if replay.Code != http.StatusConflict || models.proposeCalls != 1 {
		t.Fatalf("Dream model grant replay = %d, calls %d, body %s; want conflict/no second inference", replay.Code, models.proposeCalls, replay.Body.String())
	}
	if got := store.Overview(); !reflect.DeepEqual(got, before) {
		t.Errorf("Dream local proposals changed trusted Evidence Store: got %+v, want unchanged %+v", got, before)
	}
}

func TestDreamLocalModelOwnerEditRequiresFreshReviewAndHasNoTrustedEffects(t *testing.T) {
	store := evidence.NewStore()
	before := store.Overview()
	model := learning.Model{Name: "qwen-local", Digest: strings.Repeat("f", 64), SizeBytes: 2048}
	source := dream.SyntheticSource()
	quote := dream.SyntheticAcceptedEvidence().Quote
	start := strings.Index(string(source), quote)
	models := &fakeLocalModels{catalog: learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{model}}}
	models.proposal = learning.ProposalBatch{ModelName: model.Name, Candidates: []learning.Proposal{dreamLocalCandidate(model, learning.ProposalInput{
		Source: source, SourceID: dream.SyntheticAcceptedEvidence().SourceID, SourceSHA256: digestLocalModelInput(source),
	})}}
	handler := newAuthorizedTestHandler(store, nil, authority.NewLocalModelGrantStore(), models, nil)
	grant := createDreamLocalModelGrant(t, handler, model)
	analyzedResponse := httptestRequest(t, handler, localWriteRequest(http.MethodPost,
		"/api/v1/dream/synthetic/model-proposals", `{"grant_id":"`+grant.Grant.ID+`"}`))
	if analyzedResponse.Code != http.StatusOK {
		t.Fatalf("POST Dream local analysis = %d %s, want one synthetic proposal", analyzedResponse.Code, analyzedResponse.Body.String())
	}
	var analyzed dreamLocalModelProposalResponse
	if err := json.Unmarshal(analyzedResponse.Body.Bytes(), &analyzed); err != nil || len(analyzed.Proposals) != 1 {
		t.Fatalf("decode Dream local proposal = %+v, %v; want one", analyzed, err)
	}
	original := analyzed.Proposals[0]
	if original.StartByte != start || original.Quote != quote {
		t.Fatalf("initial proposal quote/span = %q at %d:%d, want fixed synthetic quote at %d", original.Quote, original.StartByte, original.EndByte, start)
	}

	editPath := "/api/v1/dream/synthetic/model-proposals/" + original.ID + "/edit"
	editRequest := dreamLocalModelEditRequest{
		ExpectedReviewSHA256: original.ReviewSHA256,
		Predicate:            "Owner-reviewed monthly service cap",
		Value:                "USD 900 per billing month",
	}
	editBody, err := json.Marshal(editRequest)
	if err != nil {
		t.Fatalf("marshal exact owner Dream edit: %v", err)
	}
	editResponse := httptestRequest(t, handler, localWriteRequest(http.MethodPost, editPath, string(editBody)))
	if editResponse.Code != http.StatusOK {
		t.Fatalf("POST owner Dream edit = %d %s, want 200 fresh pending review", editResponse.Code, editResponse.Body.String())
	}
	var edited dreamLocalModelProposalResponse
	if err := json.Unmarshal(editResponse.Body.Bytes(), &edited); err != nil || len(edited.Proposals) != 1 {
		t.Fatalf("decode owner Dream edit = %+v, %v; want one revised proposal", edited, err)
	}
	current := edited.Proposals[0]
	if current.Predicate != editRequest.Predicate || current.Value != editRequest.Value || current.ReviewSHA256 == original.ReviewSHA256 ||
		current.ValueCheckStatus != learning.ValueMarkersMissing || current.State != dream.StatePending || len(current.EditHistory) != 1 ||
		!edited.ReviewOnly || edited.ModelQualificationStatus != "not_qualified" || edited.Accepted || edited.Persisted {
		t.Errorf("edited response = %+v; want fresh owner review, recalculated value warning, and no qualification/persistence", edited)
	}
	if current.Quote != original.Quote || current.StartByte != original.StartByte || current.EndByte != original.EndByte ||
		current.SourceID != original.SourceID || current.SourceSHA256 != original.SourceSHA256 || current.ModelName != original.ModelName ||
		current.ModelDigest != original.ModelDigest || current.ModelQualificationStatus != original.ModelQualificationStatus {
		t.Errorf("owner Dream edit changed fixed quote/source/model binding: got %+v, original %+v", current, original)
	}
	assertDreamEffectsFalse(t, edited.Effects)
	if event := current.EditHistory[0]; event.PreviousReviewSHA256 != original.ReviewSHA256 || event.ReviewSHA256 != current.ReviewSHA256 ||
		event.PreviousPredicate != original.Predicate || event.PreviousValue != original.Value || event.Predicate != editRequest.Predicate ||
		event.Value != editRequest.Value || event.Sequence != 1 || !event.SessionOnly || !event.ProposalOnly {
		t.Errorf("owner Dream edit event = %+v; want append-only exact old/new review receipt", event)
	}

	replay := httptestRequest(t, handler, localWriteRequest(http.MethodPost, editPath, string(editBody)))
	var replayed dreamLocalModelProposalResponse
	if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &replayed) != nil || len(replayed.Proposals) != 1 ||
		!reflect.DeepEqual(replayed.Proposals[0], current) {
		t.Errorf("POST exact Dream edit retry = %d %+v, want identical single edit result %+v", replay.Code, replayed.Proposals, current)
	}
	assertDreamEffectsFalse(t, replayed.Effects)

	mismatchedRetry, _ := json.Marshal(dreamLocalModelEditRequest{
		ExpectedReviewSHA256: original.ReviewSHA256, Predicate: editRequest.Predicate, Value: "USD 400 per billing month",
	})
	conflict := httptestRequest(t, handler, localWriteRequest(http.MethodPost, editPath, string(mismatchedRetry)))
	if conflict.Code != http.StatusConflict {
		t.Errorf("POST mismatched stale Dream edit retry = %d %s, want 409 and no mutation", conflict.Code, conflict.Body.String())
	}
	wrongDigestBody, _ := json.Marshal(dreamLocalModelEditRequest{
		ExpectedReviewSHA256: strings.Repeat("0", 64), Predicate: "Other owner wording", Value: "USD 400",
	})
	stale := httptestRequest(t, handler, localWriteRequest(http.MethodPost, editPath, string(wrongDigestBody)))
	if stale.Code != http.StatusConflict {
		t.Errorf("POST stale Dream edit = %d %s, want 409", stale.Code, stale.Body.String())
	}

	for _, field := range []string{"quote", "source_id", "source_sha256", "model_name", "model_digest", "model_qualification_status"} {
		t.Run("immutable "+field, func(t *testing.T) {
			body, marshalErr := json.Marshal(map[string]any{
				"expected_review_sha256": current.ReviewSHA256,
				"predicate":              "Owner-approved field",
				"value":                  "USD 400",
				field:                    "caller override",
			})
			if marshalErr != nil {
				t.Fatalf("marshal immutable Dream edit field %q: %v", field, marshalErr)
			}
			response := httptestRequest(t, handler, localWriteRequest(http.MethodPost, editPath, string(body)))
			if response.Code != http.StatusBadRequest {
				t.Errorf("POST Dream edit with immutable %q = %d %s, want 400", field, response.Code, response.Body.String())
			}
		})
	}

	listResponse := httptestRequest(t, handler, localWriteRequest(http.MethodGet, "/api/v1/dream/synthetic/model-proposals", ""))
	var listed dreamLocalModelProposalListResponse
	if listResponse.Code != http.StatusOK || json.Unmarshal(listResponse.Body.Bytes(), &listed) != nil || len(listed.Proposals) != 1 ||
		!reflect.DeepEqual(listed.Proposals[0], current) {
		t.Fatalf("GET Dream model proposals after rejected retries = %d %+v; want unchanged exact edit result %+v", listResponse.Code, listed.Proposals, current)
	}
	assertDreamEffectsFalse(t, listed.Effects)

	oldDecisionBody, _ := json.Marshal(dreamSyntheticDecisionRequest{Decision: dream.StateAccepted, ExpectedReviewSHA256: original.ReviewSHA256})
	oldDecision := httptestRequest(t, handler, localWriteRequest(http.MethodPost,
		"/api/v1/dream/synthetic/model-proposals/"+original.ID+"/decision", string(oldDecisionBody)))
	if oldDecision.Code != http.StatusConflict {
		t.Errorf("POST decision with pre-edit digest = %d %s, want stale-review denial", oldDecision.Code, oldDecision.Body.String())
	}
	freshDecisionBody, _ := json.Marshal(dreamSyntheticDecisionRequest{Decision: dream.StateAccepted, ExpectedReviewSHA256: current.ReviewSHA256})
	freshDecision := httptestRequest(t, handler, localWriteRequest(http.MethodPost,
		"/api/v1/dream/synthetic/model-proposals/"+original.ID+"/decision", string(freshDecisionBody)))
	var decided dreamLocalModelProposalResponse
	if freshDecision.Code != http.StatusOK || json.Unmarshal(freshDecision.Body.Bytes(), &decided) != nil ||
		len(decided.Proposals) != 1 || decided.Proposals[0].State != dream.StateAccepted || len(decided.Proposals[0].EditHistory) != 1 ||
		decided.Proposals[0].DecisionHistory[0].ReviewSHA256 != current.ReviewSHA256 {
		t.Fatalf("POST fresh separate Dream decision = %d %+v; want accepted proposal bound to revised review", freshDecision.Code, decided.Proposals)
	}
	assertDreamEffectsFalse(t, decided.Effects)
	if got := store.Overview(); !reflect.DeepEqual(got, before) {
		t.Errorf("owner Dream edit/decision changed trusted Evidence Store: got %+v, want unchanged %+v", got, before)
	}
	if models.proposeCalls != 1 {
		t.Errorf("owner Dream edit made %d local model calls, want none beyond the single initial synthetic inference", models.proposeCalls)
	}
}

func TestDreamLocalModelAnalyzeRejectsCallerSuppliedContextExpansion(t *testing.T) {
	model := learning.Model{Name: "qwen-local", Digest: strings.Repeat("9", 64), SizeBytes: 1024}
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{model}}}
	grants := authority.NewLocalModelGrantStore()
	handler := newAuthorizedTestHandler(evidence.NewStore(), nil, grants, models, nil)
	grant := createDreamLocalModelGrant(t, handler, model)
	modelScansBefore := models.scanCalls

	for _, field := range []string{"source_text", "source_id", "context", "additional_context"} {
		t.Run(field, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{
				"grant_id": grant.Grant.ID,
				field:      "[SYNTHETIC] caller-supplied material outside the exact authorized source",
			})
			if err != nil {
				t.Fatalf("marshal context-expansion request: %v", err)
			}
			response := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/model-proposals", string(body)))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("Dream analyze with caller-supplied %q = %d %s, want 400 before inference", field, response.Code, response.Body.String())
			}
			if models.proposeCalls != 0 || models.scanCalls != modelScansBefore {
				t.Errorf("Dream analyze with caller-supplied %q reached model: scans %d->%d, proposals %d; want unchanged metadata scans and zero inference", field, modelScansBefore, models.scanCalls, models.proposeCalls)
			}
			current, active := grants.Active(grant.Grant.ID)
			if !active || current.Status != "granted" {
				t.Errorf("grant after rejected %q expansion = %+v, active %t; want unchanged one-use grant", field, current, active)
			}
		})
	}
	list := httptestRequest(t, handler, localWriteRequest(http.MethodGet, "/api/v1/dream/synthetic/model-proposals", ""))
	var proposals dreamLocalModelProposalListResponse
	if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &proposals) != nil || len(proposals.Proposals) != 0 {
		t.Fatalf("Dream proposal list after rejected context expansion = %d %s, want no retained candidate", list.Code, list.Body.String())
	}
}

func TestDreamLocalModelInferenceDeniesMissingRevokedAndInFlightRevokedGrants(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		revoke     string
		wantStatus int
	}{
		{name: "missing grant", wantStatus: http.StatusForbidden},
		{name: "revoked before analysis", revoke: "before", wantStatus: http.StatusForbidden},
		{name: "revoked while inference runs", revoke: "during", wantStatus: http.StatusForbidden},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			model := learning.Model{Name: "qwen-local", Digest: strings.Repeat("b", 64), SizeBytes: 1024}
			models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{model}}}
			grants := authority.NewLocalModelGrantStore()
			handler := newAuthorizedTestHandler(evidence.NewStore(), nil, grants, models, nil)
			grantID := "missing"
			if testCase.revoke != "" {
				grantResponse := createDreamLocalModelGrant(t, handler, model)
				grantID = grantResponse.Grant.ID
				if testCase.revoke == "before" {
					if _, err := grants.Revoke(grantID); err != nil {
						t.Fatalf("revoke Dream grant before inference: %v", err)
					}
				}
				if testCase.revoke == "during" {
					models.onPropose = func(_ context.Context, input learning.ProposalInput) (learning.ProposalBatch, error) {
						if _, err := grants.Revoke(grantID); err != nil {
							t.Fatalf("revoke Dream grant during inference: %v", err)
						}
						return learning.ProposalBatch{ModelName: model.Name, Candidates: []learning.Proposal{dreamLocalCandidate(model, input)}}, nil
					}
				}
			}
			body, _ := json.Marshal(dreamLocalModelAnalyzeRequest{GrantID: grantID})
			response := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/model-proposals", string(body)))
			wantCalls := 0
			if testCase.revoke == "during" {
				wantCalls = 1
			}
			if response.Code != testCase.wantStatus || models.proposeCalls != wantCalls {
				t.Fatalf("Dream analysis with %s = %d, inference calls %d, body %s; want %d and %d", testCase.name, response.Code, models.proposeCalls, response.Body.String(), testCase.wantStatus, wantCalls)
			}
			var listed dreamLocalModelProposalListResponse
			list := httptestRequest(t, handler, localWriteRequest(http.MethodGet, "/api/v1/dream/synthetic/model-proposals", ""))
			if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil || len(listed.Proposals) != 0 {
				t.Errorf("Dream proposals after %s = %+v, decode error %v; want no retained result", testCase.name, listed.Proposals, err)
			}
		})
	}
}

func TestDreamLocalModelRejectsExpiredOrMismatchedGrantBeforeInference(t *testing.T) {
	model := learning.Model{Name: "qwen-local", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	tests := []struct {
		name          string
		sourceID      string
		sourceDigest  string
		modelName     string
		modelDigest   string
		purpose       string
		expire        bool
		wantStatus    int
		wantScanCalls int
	}{
		{name: "changed source digest", sourceID: dream.SyntheticAcceptedEvidence().SourceID, sourceDigest: strings.Repeat("f", 64), modelName: model.Name, modelDigest: model.Digest, purpose: authority.LocalModelPurpose, wantStatus: http.StatusConflict},
		{name: "changed model digest", sourceID: dream.SyntheticAcceptedEvidence().SourceID, sourceDigest: digestLocalModelInput(dream.SyntheticSource()), modelName: model.Name, modelDigest: strings.Repeat("e", 64), purpose: authority.LocalModelPurpose, wantStatus: http.StatusConflict, wantScanCalls: 1},
		{name: "wrong purpose", sourceID: dream.SyntheticAcceptedEvidence().SourceID, sourceDigest: digestLocalModelInput(dream.SyntheticSource()), modelName: model.Name, modelDigest: model.Digest, purpose: authority.WakeTriageModelPurpose, wantStatus: http.StatusForbidden},
		{name: "expired before proposal request", sourceID: dream.SyntheticAcceptedEvidence().SourceID, sourceDigest: digestLocalModelInput(dream.SyntheticSource()), modelName: model.Name, modelDigest: model.Digest, purpose: authority.LocalModelPurpose, expire: true, wantStatus: http.StatusGone},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			now := time.Date(2026, time.November, 9, 12, 0, 0, 0, time.UTC)
			grants := authority.NewLocalModelGrantStoreWithClock(func() time.Time { return now })
			grant, err := grants.GrantForPurposeAtDestination(testCase.sourceID, testCase.sourceDigest,
				testCase.modelName, testCase.modelDigest, testCase.purpose, learning.OllamaBaseURL)
			if err != nil {
				t.Fatalf("create synthetic test grant: %v", err)
			}
			if testCase.expire {
				now = grant.ExpiresAt
			}
			models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{model}}}
			handler := newAuthorizedTestHandler(evidence.NewStore(), nil, grants, models, nil)
			response := httptestRequest(t, handler, localWriteRequest(http.MethodPost,
				"/api/v1/dream/synthetic/model-proposals", `{"grant_id":"`+grant.ID+`"}`))
			if response.Code != testCase.wantStatus || models.scanCalls != testCase.wantScanCalls || models.proposeCalls != 0 {
				t.Fatalf("Dream proposal with %s grant = %d, scans %d, proposals %d, body %s; want status %d, scans %d, no inference",
					testCase.name, response.Code, models.scanCalls, models.proposeCalls, response.Body.String(), testCase.wantStatus, testCase.wantScanCalls)
			}
			list := httptestRequest(t, handler, localWriteRequest(http.MethodGet, "/api/v1/dream/synthetic/model-proposals", ""))
			var listed dreamLocalModelProposalListResponse
			if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &listed) != nil || len(listed.Proposals) != 0 {
				t.Fatalf("Dream proposal readback after %s grant = %d %+v; want empty proposal list", testCase.name, list.Code, listed.Proposals)
			}
		})
	}
}

func TestDreamLocalModelLateCanceledResultIsNotRetained(t *testing.T) {
	model := learning.Model{Name: "qwen-local", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{model}}}
	grants := authority.NewLocalModelGrantStore()
	handler := newAuthorizedTestHandler(evidence.NewStore(), nil, grants, models, nil)
	grant := createDreamLocalModelGrant(t, handler, model)

	requestCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	models.onPropose = func(_ context.Context, input learning.ProposalInput) (learning.ProposalBatch, error) {
		// Synthetic fault injection: emulate a provider that returns a completed
		// result after the caller has disconnected, despite its canceled context.
		cancel()
		return learning.ProposalBatch{
			ModelName:  model.Name,
			Candidates: []learning.Proposal{dreamLocalCandidate(model, input)},
		}, nil
	}

	request := localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/model-proposals", `{"grant_id":"`+grant.Grant.ID+`"}`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request.WithContext(requestCtx))
	if response.Body.Len() != 0 || models.proposeCalls != 1 {
		t.Fatalf("late result response = %d %s, inference calls %d; want disconnected request with one synthetic call and no response", response.Code, response.Body.String(), models.proposeCalls)
	}

	list := httptestRequest(t, handler, localWriteRequest(http.MethodGet, "/api/v1/dream/synthetic/model-proposals", ""))
	var listed dreamLocalModelProposalListResponse
	if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &listed) != nil || len(listed.Proposals) != 0 {
		t.Fatalf("Dream proposals after late canceled result = %d %+v; want no retained proposal", list.Code, listed.Proposals)
	}
	if used, active := grants.Active(grant.Grant.ID); active || used.Status != "consumed" {
		t.Fatalf("grant after late canceled result = %+v / active %t; want consumed one-use grant with no result", used, active)
	}
}

func TestDreamLocalModelBlockingInferenceAndRetentionRespectGrantRevocationOrder(t *testing.T) {
	model := learning.Model{Name: "qwen-local", Digest: strings.Repeat("f", 64), SizeBytes: 1024}
	started := make(chan struct{})
	release := make(chan struct{})
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{model}}}
	models.onPropose = func(_ context.Context, input learning.ProposalInput) (learning.ProposalBatch, error) {
		close(started)
		<-release
		return learning.ProposalBatch{ModelName: model.Name, Candidates: []learning.Proposal{dreamLocalCandidate(model, input)}}, nil
	}
	grants := authority.NewLocalModelGrantStore()
	handler := newAuthorizedTestHandler(evidence.NewStore(), nil, grants, models, nil)
	grant := createDreamLocalModelGrant(t, handler, model)
	request := localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/model-proposals", `{"grant_id":"`+grant.Grant.ID+`"}`)
	responseDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		responseDone <- response
	}()
	<-started
	if _, err := grants.Revoke(grant.Grant.ID); err != nil {
		t.Fatalf("revoke while the fake model is blocked: %v", err)
	}
	close(release)
	response := <-responseDone
	if response.Code != http.StatusForbidden || models.proposeCalls != 1 {
		t.Fatalf("blocked Dream run after revocation = %d, calls %d, body %s; want 403 after one inference", response.Code, models.proposeCalls, response.Body.String())
	}
	list := httptestRequest(t, handler, localWriteRequest(http.MethodGet, "/api/v1/dream/synthetic/model-proposals", ""))
	var revokedList dreamLocalModelProposalListResponse
	if err := json.Unmarshal(list.Body.Bytes(), &revokedList); err != nil || len(revokedList.Proposals) != 0 {
		t.Fatalf("proposals after revoke-during-inference = %+v, decode error %v; want no retained proposal", revokedList.Proposals, err)
	}

	// A retention commit that wins the shared authority lock is final for this
	// process-session result. A later revoke changes the grant state but cannot
	// retroactively remove a proposal that was already committed for review.
	afterModel := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{model}}}
	afterHandler := newAuthorizedTestHandler(evidence.NewStore(), nil, authority.NewLocalModelGrantStore(), afterModel, nil)
	afterGrant := createDreamLocalModelGrant(t, afterHandler, model)
	afterModel.onPropose = func(_ context.Context, input learning.ProposalInput) (learning.ProposalBatch, error) {
		return learning.ProposalBatch{ModelName: model.Name, Candidates: []learning.Proposal{dreamLocalCandidate(model, input)}}, nil
	}
	committed := httptestRequest(t, afterHandler, localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/model-proposals", `{"grant_id":"`+afterGrant.Grant.ID+`"}`))
	if committed.Code != http.StatusOK {
		t.Fatalf("Dream run that reaches retention first = %d %s, want 200", committed.Code, committed.Body.String())
	}
	if _, err := afterHandler.(*closeableHandler).api.grants.Revoke(afterGrant.Grant.ID); err != nil {
		t.Fatalf("revoke after committed retention: %v", err)
	}
	retained := httptestRequest(t, afterHandler, localWriteRequest(http.MethodGet, "/api/v1/dream/synthetic/model-proposals", ""))
	var retainedList dreamLocalModelProposalListResponse
	if err := json.Unmarshal(retained.Body.Bytes(), &retainedList); err != nil || len(retainedList.Proposals) != 1 ||
		!retainedList.Proposals[0].SessionOnly || !retainedList.Proposals[0].ProposalOnly {
		t.Fatalf("proposal after commit-then-revoke = %+v, decode error %v; want one session-only, proposal-only result", retainedList.Proposals, err)
	}
}

func TestDreamLocalModelPreviewGrantAndAnalyzeRejectDestinationDrift(t *testing.T) {
	model := learning.Model{Name: "qwen-local", Digest: strings.Repeat("c", 64), SizeBytes: 1024}
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{model}}}
	handler := newAuthorizedTestHandler(evidence.NewStore(), nil, authority.NewLocalModelGrantStore(), models, nil)
	grant := createDreamLocalModelGrant(t, handler, model)
	models.destination = "http://127.0.0.1:11435"
	response := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/model-proposals", `{"grant_id":"`+grant.Grant.ID+`"}`))
	if response.Code != http.StatusConflict || models.proposeCalls != 0 {
		t.Fatalf("Dream inference after destination drift = %d, calls %d, body %s; want 409/no inference", response.Code, models.proposeCalls, response.Body.String())
	}
	if revoked, active := handler.(*closeableHandler).api.grants.Active(grant.Grant.ID); active || revoked.Status != "revoked" {
		t.Errorf("Dream grant after destination drift = %+v / active %t; want revoked", revoked, active)
	}
}

func TestDreamLocalModelNeverUsesCloudNamedCatalogEntries(t *testing.T) {
	for _, name := range []string{"qwen-local", "qwen-cloud:latest", "cloud-model:latest"} {
		model := learning.Model{Name: name, Digest: strings.Repeat("d", 64), SizeBytes: 1024}
		got := isDreamLocalModel(model)
		want := name == "qwen-local"
		if got != want {
			t.Errorf("isDreamLocalModel(%q) = %t, want %t", name, got, want)
		}
	}
}

func TestDreamLocalModelGrantRequiresExactRequestConfirmation(t *testing.T) {
	model := learning.Model{Name: "qwen-local", Digest: strings.Repeat("e", 64), SizeBytes: 1024}
	models := &fakeLocalModels{catalog: learning.Catalog{Available: true, Models: []learning.Model{model}}}
	grants := authority.NewLocalModelGrantStore()
	handler := newAuthorizedTestHandler(evidence.NewStore(), nil, grants, models, nil)
	body, err := json.Marshal(dreamLocalModelGrantRequest{
		SourceSHA256: dream.SyntheticAcceptedEvidence().SourceSHA256, ModelName: model.Name,
		ModelDigest: model.Digest, DestinationURL: learning.OllamaBaseURL,
	})
	if err != nil {
		t.Fatal(err)
	}
	response := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/model-grants", string(body)))
	if response.Code != http.StatusBadRequest || models.scanCalls != 0 || models.proposeCalls != 0 {
		t.Fatalf("grant without exact-request confirmation = %d, metadata scans %d, inference calls %d, body %s; want 400 before scan or inference", response.Code, models.scanCalls, models.proposeCalls, response.Body.String())
	}
}

func createDreamLocalModelGrant(t *testing.T, handler http.Handler, model learning.Model) dreamLocalModelGrantResponse {
	t.Helper()
	previewBody, _ := json.Marshal(dreamLocalModelPreviewRequest{ModelName: model.Name, ModelDigest: model.Digest})
	previewResponse := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/model-preview", string(previewBody)))
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("Dream model preview = %d %s, want 200", previewResponse.Code, previewResponse.Body.String())
	}
	var preview dreamLocalModelPreviewResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode Dream model preview: %v", err)
	}
	if preview.FixtureID != dream.SyntheticFixtureID || preview.SourceID != dream.SyntheticAcceptedEvidence().SourceID ||
		preview.SourceSHA256 != digestLocalModelInput(dream.SyntheticSource()) || preview.SourceText != string(dream.SyntheticSource()) ||
		preview.SelectedQuote != dream.SyntheticAcceptedEvidence().Quote || preview.SelectedStartByte != 20 || preview.SelectedEndByte != 73 ||
		preview.ModelName != model.Name || preview.ModelDigest != model.Digest || preview.DestinationURL != learning.OllamaBaseURL ||
		preview.Purpose != authority.LocalModelPurpose || preview.ModelQualificationStatus != "not_qualified" || !preview.ReviewOnly {
		t.Fatalf("Dream exact source/model preview = %+v, want fixed synthetic source, exact model, local destination, and unqualified review-only boundary", preview)
	}
	grantBody, _ := json.Marshal(dreamLocalModelGrantRequest{
		SourceSHA256: preview.SourceSHA256, ModelName: preview.ModelName, ModelDigest: preview.ModelDigest, DestinationURL: preview.DestinationURL,
		ConfirmExactRequest: true,
	})
	grantResponseRecorder := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/model-grants", string(grantBody)))
	if grantResponseRecorder.Code != http.StatusCreated {
		t.Fatalf("Dream exact model grant = %d %s, want 201", grantResponseRecorder.Code, grantResponseRecorder.Body.String())
	}
	var granted dreamLocalModelGrantResponse
	if err := json.Unmarshal(grantResponseRecorder.Body.Bytes(), &granted); err != nil {
		t.Fatalf("decode Dream local model grant: %v", err)
	}
	return granted
}

func dreamLocalCandidate(model learning.Model, input learning.ProposalInput) learning.Proposal {
	quote := "The monthly service cap is USD 400 per billing month."
	start := strings.Index(string(input.Source), quote)
	return learning.Proposal{
		Predicate: "monthly service cap", Value: "USD 400 per billing month", Quote: quote,
		StartByte: start, EndByte: start + len([]byte(quote)), ValueCheckStatus: learning.ValueMarkersMatch,
		SourceID: input.SourceID, SourceSHA256: input.SourceSHA256,
		ModelName: model.Name, ModelDigest: model.Digest, Status: "untrusted_proposal",
	}
}

func assertDreamEffectsFalse(t *testing.T, effects dream.Effects) {
	t.Helper()
	if effects != (dream.Effects{}) {
		t.Errorf("Dream proposal effect report = %+v, want trusted memory, policy, approval, operation, model and external effects all false", effects)
	}
}

func serveDreamSyntheticRequest(mux http.Handler, method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
	if method != http.MethodGet {
		request.Header.Set("Content-Type", "application/json")
	}
	mux.ServeHTTP(response, request)
	return response
}
