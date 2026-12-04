//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/dream"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// TestDreamSyntheticDecisionSurvivesSQLCipherAndHandlerRecreation exercises
// the owner-gated Dream API against a synthetic-only SQLCipher privatepersonal
// candidate. It records only the fixed proposal fixture and an explicit
// accept-as-proposal decision. No model provider, real owner session, external
// service, provider write, or real-data import is used.
func TestDreamSyntheticDecisionSurvivesSQLCipherAndHandlerRecreation(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-dream-proposals.sqlcipher")
	key := bytes.Repeat([]byte{0x7b}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	firstEvidence := evidence.NewStore()
	firstEvidenceBefore := firstEvidence.Overview()
	firstService, firstCycle, firstAuthorizer := newDreamSQLCipherCandidateService(t, ctx, firstStore, firstEvidence)
	firstServiceClosed := false
	t.Cleanup(func() {
		if !firstServiceClosed {
			firstService.Close()
		}
	})

	create := httptestRequest(t, firstService, localWriteRequest(http.MethodPost, "/api/v1/dream/synthetic/proposals",
		`{"fixture_id":"dream-synthetic-agreement-v1","confirm_proposal_only":true}`))
	if create.Code != http.StatusCreated || !strings.Contains(create.Body.String(), `"data_boundary":"privatepersonal_candidate_unqualified"`) {
		t.Fatalf("POST synthetic Dream proposal = %d %s, want created proposal on unqualified privatepersonal candidate", create.Code, create.Body.String())
	}
	var pending dreamSyntheticProposalResponse
	if err := json.Unmarshal(create.Body.Bytes(), &pending); err != nil {
		t.Fatalf("decode synthetic Dream proposal response: %v; body %s", err, create.Body.String())
	}
	if pending.Proposal.State != dream.StatePending || pending.Proposal.SessionOnly || !pending.Proposal.ProposalOnly ||
		pending.Proposal.Evidence.SourceSHA256 == "" || pending.Proposal.ReviewSHA256 == "" {
		t.Fatalf("created proposal = %+v, want exact synthetic pending proposal with source/review bindings and candidate persistence", pending.Proposal)
	}
	assertDreamEffectsFalse(t, pending.Effects)

	decisionBody, err := json.Marshal(dreamSyntheticDecisionRequest{
		Decision: dream.StateAccepted, ExpectedReviewSHA256: pending.Proposal.ReviewSHA256,
	})
	if err != nil {
		t.Fatalf("marshal exact owner decision: %v", err)
	}
	decisionPath := "/api/v1/dream/synthetic/proposals/" + pending.Proposal.ID + "/decision"
	decision := httptestRequest(t, firstService, localWriteRequest(http.MethodPost, decisionPath, string(decisionBody)))
	if decision.Code != http.StatusOK {
		t.Fatalf("POST exact Dream decision = %d %s, want accepted-as-proposal", decision.Code, decision.Body.String())
	}
	var accepted dreamSyntheticProposalResponse
	if err := json.Unmarshal(decision.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("decode accepted Dream decision: %v; body %s", err, decision.Body.String())
	}
	if accepted.Proposal.State != dream.StateAccepted || accepted.Proposal.DecisionAt == nil ||
		len(accepted.Proposal.DecisionHistory) != 1 || accepted.Proposal.DecisionHistory[0].ReviewSHA256 != pending.Proposal.ReviewSHA256 ||
		accepted.Proposal.DecisionHistory[0].SessionOnly || !accepted.Proposal.DecisionHistory[0].ProposalOnly {
		t.Fatalf("accepted Dream proposal = %+v, want one exact persisted proposal-only decision", accepted.Proposal)
	}
	assertDreamEffectsFalse(t, accepted.Effects)

	wantSnapshot := firstCycle.Snapshot()
	if wantSnapshot.Persistence != dream.PersistencePrivatePersonal || wantSnapshot.Revision == 0 || len(wantSnapshot.Proposals) != 1 {
		t.Fatalf("first Dream repository snapshot = %+v, want one decision at a nonzero candidate revision", wantSnapshot)
	}
	if got := firstEvidence.Overview(); !reflect.DeepEqual(got, firstEvidenceBefore) {
		t.Fatalf("Dream create/decision changed trusted Evidence Store: got %+v, want unchanged %+v", got, firstEvidenceBefore)
	}
	if modelProposals := firstCycle.ListModelProposals(); len(modelProposals) != 0 {
		t.Fatalf("Dream fixture flow retained model proposals: %+v, want none and no inference", modelProposals)
	}
	if firstAuthorizer.calls != 2 {
		t.Fatalf("first service owner-authorization calls = %d, want exact owner check for create and decision", firstAuthorizer.calls)
	}

	firstService.Close()
	firstServiceClosed = true
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first synthetic SQLCipher store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x7b}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened synthetic SQLCipher store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()

	reopenedEvidence := evidence.NewStore()
	reopenedService, reopenedCycle, reopenedAuthorizer := newDreamSQLCipherCandidateService(t, ctx, reopenedStore, reopenedEvidence)
	defer reopenedService.Close()
	if gotSnapshot := reopenedCycle.Snapshot(); !reflect.DeepEqual(gotSnapshot, wantSnapshot) {
		t.Fatalf("Dream cycle snapshot after SQLCipher/server recreation = %+v, want exact recovered snapshot %+v", gotSnapshot, wantSnapshot)
	}

	list := httptestRequest(t, reopenedService, localWriteRequest(http.MethodGet, "/api/v1/dream/synthetic/proposals", ""))
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"data_boundary":"privatepersonal_candidate_unqualified"`) {
		t.Fatalf("GET Dream proposals after SQLCipher/server recreation = %d %s, want candidate-bound recovery", list.Code, list.Body.String())
	}
	var recovered dreamSyntheticProposalListResponse
	if err := json.Unmarshal(list.Body.Bytes(), &recovered); err != nil {
		t.Fatalf("decode reopened Dream proposal list: %v; body %s", err, list.Body.String())
	}
	if len(recovered.Proposals) != 1 || !reflect.DeepEqual(recovered.Proposals[0], accepted.Proposal) {
		t.Fatalf("GET after recreation proposals = %+v, want the exact reviewed decision %+v", recovered.Proposals, accepted.Proposal)
	}
	assertDreamEffectsFalse(t, recovered.Effects)
	if reopenedAuthorizer.calls != 1 {
		t.Fatalf("reopened service owner-authorization calls = %d, want one exact owner check for proposal readback", reopenedAuthorizer.calls)
	}
	if recovered.Proposals[0].ReviewSHA256 != pending.Proposal.ReviewSHA256 ||
		recovered.Proposals[0].DecisionHistory[0].ReviewSHA256 != pending.Proposal.ReviewSHA256 {
		t.Fatalf("recovered Dream review binding = proposal %q / decision %q, want original review %q",
			recovered.Proposals[0].ReviewSHA256, recovered.Proposals[0].DecisionHistory[0].ReviewSHA256, pending.Proposal.ReviewSHA256)
	}
}

func newDreamSQLCipherCandidateService(
	t *testing.T,
	ctx context.Context,
	store privatepersonal.Store,
	evidenceStore *evidence.Store,
) (*closeableHandler, *dream.Cycle, *fakeSensitiveOwnerActionAuthorizer) {
	t.Helper()
	repository, err := privatepersonal.NewDreamProposalRepository(ctx, store)
	if err != nil {
		t.Fatalf("NewDreamProposalRepository(synthetic SQLCipher candidate): %v", err)
	}
	cycle, err := dream.NewCycleWithRepository(ctx, repository)
	if err != nil {
		t.Fatalf("NewCycleWithRepository(synthetic SQLCipher candidate): %v", err)
	}
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	raw := newHandlerWithSensitiveOwnerActionAuthorizer(
		evidenceStore, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), nil, nil, authorizer,
	)
	service, ok := raw.(*closeableHandler)
	if !ok || service.api == nil {
		t.Fatalf("newHandlerWithSensitiveOwnerActionAuthorizer() = %T, want service-owned closeable handler", raw)
	}
	if err := ConfigureDreamCycle(service, cycle); err != nil {
		service.Close()
		t.Fatalf("ConfigureDreamCycle(synthetic SQLCipher repository): %v", err)
	}
	return service, cycle, authorizer
}
