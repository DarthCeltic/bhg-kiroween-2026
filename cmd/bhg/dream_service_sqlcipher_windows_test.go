//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/dream"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

const (
	f18SyntheticPackageFamily = "synthetic.bhg.testfamily"
	f18DreamFixtureID         = "dream-synthetic-agreement-v1"
)

type f18DreamProposalResponse struct {
	DataBoundary string         `json:"data_boundary"`
	Proposal     dream.Proposal `json:"proposal"`
	Effects      dream.Effects  `json:"effects"`
}

type f18DreamProposalListResponse struct {
	DataBoundary string           `json:"data_boundary"`
	Proposals    []dream.Proposal `json:"proposals"`
	Effects      dream.Effects    `json:"effects"`
}

// TestProductServiceDreamSyntheticDecisionSurvivesStoreAndServiceReopen proves
// the normal service's synthetic-only fallback composes Dream through its
// current privatepersonal SQLCipher store. A test-only API authorizer stands in
// for the packaged owner ceremony; no real agreement, personal data, model,
// Google account, or external service is used. This does not qualify the vault.
func TestProductServiceDreamSyntheticDecisionSurvivesStoreAndServiceReopen(t *testing.T) {
	ctx := context.Background()
	serviceDataRoot := t.TempDir()
	databasePath := filepath.Join(serviceDataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x5d}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	firstStore, firstConnector := openF18DreamServiceStore(t, ctx, databasePath, key, false)
	firstRuntime := newProtectedCompositionRuntime(t)
	replaceRuntimeAPIWithSyntheticAuthorization(t, firstRuntime)
	composeF18DreamService(t, ctx, firstRuntime, serviceDataRoot, firstStore)
	assertF18SyntheticOnlyStore(t, ctx, firstStore)

	create := f18DreamServiceRequest(firstRuntime.api, http.MethodPost, "/api/v1/dream/synthetic/proposals",
		`{"fixture_id":"`+f18DreamFixtureID+`","confirm_proposal_only":true}`)
	if create.Code != http.StatusCreated {
		t.Fatalf("create synthetic proposal through service API = %d %s; want 201", create.Code, create.Body.String())
	}
	var created f18DreamProposalResponse
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode service-created synthetic proposal: %v; body %s", err, create.Body.String())
	}
	if created.DataBoundary != "privatepersonal_candidate_unqualified" || created.Proposal.State != dream.StatePending ||
		created.Proposal.SessionOnly || !created.Proposal.ProposalOnly || created.Proposal.ReviewSHA256 == "" ||
		created.Proposal.Evidence.SourceFilename != "synthetic-dream-agreement.txt" || created.Proposal.Evidence.SourceSHA256 == "" {
		t.Fatalf("created service-store proposal = %+v; want pending exact synthetic evidence in unqualified store candidate", created)
	}
	if created.Effects.TrustedMemoryChanged || created.Effects.PolicyChanged || created.Effects.ApprovalChanged ||
		created.Effects.OperationCreated || created.Effects.ExternalOperationAttempted || created.Effects.ModelCalled {
		t.Fatalf("creating deterministic proposal reported non-review effects: %+v", created.Effects)
	}

	decisionBody, err := json.Marshal(struct {
		Decision             string `json:"decision"`
		ExpectedReviewSHA256 string `json:"expected_review_sha256"`
	}{Decision: dream.StateAccepted, ExpectedReviewSHA256: created.Proposal.ReviewSHA256})
	if err != nil {
		t.Fatalf("marshal exact owner decision: %v", err)
	}
	decision := f18DreamServiceRequest(firstRuntime.api, http.MethodPost,
		"/api/v1/dream/synthetic/proposals/"+created.Proposal.ID+"/decision", string(decisionBody))
	if decision.Code != http.StatusOK {
		t.Fatalf("record explicit proposal-only owner decision = %d %s; want 200", decision.Code, decision.Body.String())
	}
	var decided f18DreamProposalResponse
	if err := json.Unmarshal(decision.Body.Bytes(), &decided); err != nil {
		t.Fatalf("decode proposal-only owner decision: %v; body %s", err, decision.Body.String())
	}
	if decided.DataBoundary != created.DataBoundary || decided.Proposal.State != dream.StateAccepted ||
		decided.Proposal.SessionOnly || !decided.Proposal.ProposalOnly || len(decided.Proposal.DecisionHistory) != 1 {
		t.Fatalf("service-store owner decision = %+v; want accepted-as-proposal with one durable-candidate event", decided)
	}
	event := decided.Proposal.DecisionHistory[0]
	if event.ProposalID != decided.Proposal.ID || event.Sequence != 1 || event.Decision != dream.StateAccepted ||
		event.ReviewSHA256 != created.Proposal.ReviewSHA256 || event.SessionOnly || !event.ProposalOnly {
		t.Fatalf("persisted decision event = %+v; want exact review-bound proposal-only event", event)
	}
	if decided.Effects.TrustedMemoryChanged || decided.Effects.PolicyChanged || decided.Effects.ApprovalChanged ||
		decided.Effects.OperationCreated || decided.Effects.ExternalOperationAttempted || decided.Effects.ModelCalled {
		t.Fatalf("decision response reported non-review effects: %+v", decided.Effects)
	}
	decisionJSON, err := json.Marshal(decided.Proposal)
	if err != nil {
		t.Fatalf("marshal committed proposal for exact recovery comparison: %v", err)
	}

	if err := firstRuntime.Close(); err != nil {
		t.Fatalf("close first service runtime/store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x5d}, sqlcipher.RequiredKeyBytes)
	secondStore, secondConnector := openF18DreamServiceStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	secondRuntime := newProtectedCompositionRuntime(t)
	replaceRuntimeAPIWithSyntheticAuthorization(t, secondRuntime)
	composeF18DreamService(t, ctx, secondRuntime, serviceDataRoot, secondStore)
	assertF18SyntheticOnlyStore(t, ctx, secondStore)

	readback := f18DreamServiceRequest(secondRuntime.api, http.MethodGet, "/api/v1/dream/synthetic/proposals", "")
	if readback.Code != http.StatusOK {
		t.Fatalf("read recovered proposal through recreated service API = %d %s; want 200", readback.Code, readback.Body.String())
	}
	var recovered f18DreamProposalListResponse
	if err := json.Unmarshal(readback.Body.Bytes(), &recovered); err != nil {
		t.Fatalf("decode recovered proposal list: %v; body %s", err, readback.Body.String())
	}
	if recovered.DataBoundary != "privatepersonal_candidate_unqualified" || len(recovered.Proposals) != 1 {
		t.Fatalf("recovered service-store list = %+v; want one proposal in explicit unqualified synthetic candidate", recovered)
	}
	recoveredJSON, err := json.Marshal(recovered.Proposals[0])
	if err != nil {
		t.Fatalf("marshal recovered proposal: %v", err)
	}
	if !bytes.Equal(recoveredJSON, decisionJSON) || recovered.Proposals[0].State != dream.StateAccepted ||
		len(recovered.Proposals[0].DecisionHistory) != 1 || recovered.Proposals[0].DecisionHistory[0] != event {
		t.Fatalf("proposal after service/store reopen = %s; want byte-equivalent owner decision and exact history %s", recoveredJSON, decisionJSON)
	}
	if recovered.Effects.TrustedMemoryChanged || recovered.Effects.PolicyChanged || recovered.Effects.ApprovalChanged ||
		recovered.Effects.OperationCreated || recovered.Effects.ExternalOperationAttempted || recovered.Effects.ModelCalled {
		t.Fatalf("recovered proposal list reported non-review effects: %+v", recovered.Effects)
	}
	if err := secondRuntime.Close(); err != nil {
		t.Fatalf("close second service runtime/store: %v", err)
	}
	if err := secondConnector.Close(); err != nil {
		t.Fatalf("close second SQLCipher connector: %v", err)
	}
}

func composeF18DreamService(t *testing.T, ctx context.Context, runtime *workbenchRuntime, serviceDataRoot string, store privatepersonal.Store) {
	t.Helper()
	openCalls := 0
	service := productService{
		packageFamily: f18SyntheticPackageFamily,
		protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
			openCalls++
			if gotRoot != serviceDataRoot {
				t.Fatalf("service data root = %q; want the directory containing the synthetic test store %q", gotRoot, serviceDataRoot)
			}
			return store, nil
		}),
	}
	if err := service.configureProtectedWorkflows(ctx, runtime, serviceDataRoot); err != nil {
		t.Fatalf("productService.configureProtectedWorkflows(synthetic SQLCipher store): %v", err)
	}
	if openCalls != 1 || runtime.syntheticPassportStore != store || runtime.protectedWorkflows != nil {
		t.Fatalf("service synthetic-only composition = opens %d, store-bound %t, protected workflows %t; want one store open and no real-data connector composition",
			openCalls, runtime.syntheticPassportStore == store, runtime.protectedWorkflows != nil)
	}
}

func openF18DreamServiceStore(t *testing.T, ctx context.Context, databasePath string, key []byte, existing bool) (privatepersonal.Store, *sqlcipher.Connector) {
	t.Helper()
	var connector *sqlcipher.Connector
	var err error
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("create SQLCipher connector(existing=%t): %v", existing, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("open synthetic-only privatepersonal store(existing=%t): %v", existing, err)
	}
	t.Cleanup(func() {
		_ = store.Close()
		_ = connector.Close()
	})
	return store, connector
}

func assertF18SyntheticOnlyStore(t *testing.T, ctx context.Context, store privatepersonal.Store) {
	t.Helper()
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed ||
		!strings.HasPrefix(status.EngineVersion, privatepersonal.RequiredSQLCipherVersion) {
		t.Fatalf("privatepersonal status = %+v, %v; want pinned SQLCipher candidate with real-data import disabled", status, err)
	}
}

func f18DreamServiceRequest(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
	request.Host = "127.0.0.1:8787"
	if method != http.MethodGet {
		request.Header.Set("Origin", "http://127.0.0.1:8787")
		request.Header.Set("Content-Type", "application/json")
	}
	handler.ServeHTTP(recorder, request)
	return recorder
}
