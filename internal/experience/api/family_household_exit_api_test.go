package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

type familySharingHouseholdExitMemoryRepository struct {
	*familySharingMemoryRepository
}

type familySharingHouseholdExitTestPersonalStore struct {
	privatepersonal.Store
	privatepersonal.FamilySharingRepository
	privatepersonal.FamilySharingPrincipalBindingRepository
	privatepersonal.FamilySharingHouseholdExitRepository
}

func (r *familySharingHouseholdExitMemoryRepository) PreviewHouseholdExit(ctx context.Context, adultID string) (agentcontext.FamilySharingHouseholdExitImpact, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingHouseholdExitImpact{}, err
	}
	return r.store.PreviewHouseholdExit(adultID)
}

func (r *familySharingHouseholdExitMemoryRepository) ExitAdult(ctx context.Context, adultID string, reviewedRevision uint64, confirmed bool) (agentcontext.FamilySharingHouseholdExitReceipt, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingHouseholdExitReceipt{}, err
	}
	return r.store.ExitAdult(adultID, reviewedRevision, confirmed)
}

func (r *familySharingHouseholdExitMemoryRepository) ReadHouseholdExitReceipt(ctx context.Context, adultID string) (agentcontext.FamilySharingHouseholdExitReceipt, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingHouseholdExitReceipt{}, err
	}
	return r.store.ReadHouseholdExitReceipt(adultID)
}

func TestFamilySharingHouseholdExitAPIUsesAuthenticatedAdultAndExactRevision(t *testing.T) {
	now := time.Date(2026, time.November, 6, 9, 0, 0, 0, time.UTC)
	state := agentcontext.NewFamilySharingStoreWithClock(func() time.Time { return now })
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a",
		"test-session-b": "adult-synth-b",
	}}
	mux := http.NewServeMux()
	repository := &familySharingHouseholdExitMemoryRepository{
		familySharingMemoryRepository: &familySharingMemoryRepository{store: state},
	}
	personalStore := &familySharingHouseholdExitTestPersonalStore{
		FamilySharingRepository:                 repository,
		FamilySharingPrincipalBindingRepository: repository,
		FamilySharingHouseholdExitRepository:    repository,
	}
	registerFamilySharingRoutes(mux, &Handler{passportStore: personalStore, ownerActionAuthorizer: authenticator})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}

	itemResponse := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "title": "SYNTHETIC EXIT PRESERVES PRIVATE ITEM",
		"body": "Synthetic private content retained inside the exiting adult's compartment.", "confirm_synthetic_only": true,
	})
	if itemResponse.Code != http.StatusCreated {
		t.Fatalf("POST synthetic family item = %d body=%s; want 201", itemResponse.Code, itemResponse.Body.String())
	}

	impactResponse := familySharingAPICall(t, clientA, http.MethodGet, familySharingAPIPrefix+"/household-exit/impact", nil)
	if impactResponse.Code != http.StatusOK {
		t.Fatalf("GET household-exit impact as adult A = %d body=%s; want authenticated owner preview", impactResponse.Code, impactResponse.Body.String())
	}
	var impactEnvelope familySharingHouseholdExitImpactResponse
	if err := json.Unmarshal(impactResponse.Body.Bytes(), &impactEnvelope); err != nil {
		t.Fatalf("decode household-exit impact: %v", err)
	}
	impact := impactEnvelope.Impact
	if impactEnvelope.ContractVersion != agentcontext.FamilySharingHouseholdExitContractVersion || impact.AdultID != "adult-synth-a" || impact.PrivateItemsPreserved != 1 {
		t.Fatalf("GET household-exit impact = %+v; want adult A, versioned preview, and one private item preserved", impactEnvelope)
	}

	readReceipt := func(client familySharingTestClient) (*agentcontext.FamilySharingHouseholdExitReceipt, int) {
		t.Helper()
		response := familySharingAPICall(t, client, http.MethodGet, familySharingAPIPrefix+"/household-exit/receipt", nil)
		var envelope familySharingHouseholdExitReceiptResponse
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("decode household-exit receipt response: %v", err)
		}
		if envelope.ContractVersion != agentcontext.FamilySharingHouseholdExitContractVersion {
			t.Fatalf("GET household-exit receipt contract = %q; want %q", envelope.ContractVersion, agentcontext.FamilySharingHouseholdExitContractVersion)
		}
		return envelope.Receipt, response.Code
	}
	if receipt, status := readReceipt(clientA); status != http.StatusOK || receipt != nil {
		t.Fatalf("GET household-exit receipt before exit = (%+v, %d); want (null, 200)", receipt, status)
	}
	if receipt, status := readReceipt(clientB); status != http.StatusOK || receipt != nil {
		t.Fatalf("GET household-exit receipt as unrelated adult B = (%+v, %d); want (null, 200)", receipt, status)
	}
	// Binding adult B to a distinct private compartment changes the candidate
	// state revision, so the exit action must review the refreshed revision.
	refreshedImpactResponse := familySharingAPICall(t, clientA, http.MethodGet, familySharingAPIPrefix+"/household-exit/impact", nil)
	var refreshedImpactEnvelope familySharingHouseholdExitImpactResponse
	if refreshedImpactResponse.Code != http.StatusOK || json.Unmarshal(refreshedImpactResponse.Body.Bytes(), &refreshedImpactEnvelope) != nil {
		t.Fatalf("GET refreshed household-exit impact after adult B binding = %d body=%s; want current review snapshot", refreshedImpactResponse.Code, refreshedImpactResponse.Body.String())
	}
	impact = refreshedImpactEnvelope.Impact

	path := familySharingAPIPrefix + "/household-exit"
	unknownAdult := familySharingAPICall(t, clientA, http.MethodPost, path, map[string]any{
		"contract_version": agentcontext.FamilySharingHouseholdExitContractVersion, "adult_id": "adult-synth-b",
		"reviewed_revision": impact.Revision, "confirm_exact_exit": true,
	})
	if unknownAdult.Code != http.StatusBadRequest {
		t.Fatalf("POST household exit with caller-selected adult ID = %d body=%s; want strict-schema 400", unknownAdult.Code, unknownAdult.Body.String())
	}
	queryOverride := familySharingAPICall(t, clientA, http.MethodGet, path+"/impact?adult_id=adult-synth-b", nil)
	if queryOverride.Code != http.StatusBadRequest {
		t.Fatalf("GET household-exit impact with caller-selected adult ID = %d body=%s; want 400", queryOverride.Code, queryOverride.Body.String())
	}

	stale := familySharingAPICall(t, clientA, http.MethodPost, path, map[string]any{
		"contract_version":  agentcontext.FamilySharingHouseholdExitContractVersion,
		"reviewed_revision": impact.Revision + 1, "confirm_exact_exit": true,
	})
	if stale.Code != http.StatusConflict {
		t.Fatalf("POST household exit with stale revision = %d body=%s; want 409", stale.Code, stale.Body.String())
	}
	if receipt, status := readReceipt(clientA); status != http.StatusOK || receipt != nil {
		t.Fatalf("GET household-exit receipt after stale refusal = (%+v, %d); want no mutation", receipt, status)
	}

	confirmed := familySharingAPICall(t, clientA, http.MethodPost, path, map[string]any{
		"contract_version":  agentcontext.FamilySharingHouseholdExitContractVersion,
		"reviewed_revision": impact.Revision, "confirm_exact_exit": true,
	})
	if confirmed.Code != http.StatusOK {
		t.Fatalf("POST household exit for exact reviewed revision = %d body=%s; want 200", confirmed.Code, confirmed.Body.String())
	}
	var confirmedEnvelope familySharingHouseholdExitReceiptResponse
	if err := json.Unmarshal(confirmed.Body.Bytes(), &confirmedEnvelope); err != nil {
		t.Fatalf("decode confirmed household-exit receipt: %v", err)
	}
	if confirmedEnvelope.Receipt == nil || confirmedEnvelope.Receipt.AdultID != "adult-synth-a" || confirmedEnvelope.Receipt.ReviewedRevision != impact.Revision ||
		confirmedEnvelope.Receipt.PrivateItemsPreserved != 1 || confirmedEnvelope.Receipt.SecureErasureStatus != agentcontext.FamilySharingHouseholdExitSecureErasureNotClaimed {
		t.Fatalf("POST household exit receipt = %+v; want exact adult A receipt preserving private item without erasure claim", confirmedEnvelope.Receipt)
	}
	readback, status := readReceipt(clientA)
	if status != http.StatusOK || readback == nil || *readback != *confirmedEnvelope.Receipt {
		t.Fatalf("GET household-exit receipt readback = (%+v, %d); want exact POST receipt", readback, status)
	}
	replay := familySharingAPICall(t, clientA, http.MethodPost, path, map[string]any{
		"contract_version":  agentcontext.FamilySharingHouseholdExitContractVersion,
		"reviewed_revision": impact.Revision, "confirm_exact_exit": true,
	})
	var replayEnvelope familySharingHouseholdExitReceiptResponse
	if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &replayEnvelope) != nil || replayEnvelope.Receipt == nil || *replayEnvelope.Receipt != *confirmedEnvelope.Receipt {
		t.Fatalf("POST same household-exit confirmation = %d body=%s; want idempotent exact receipt", replay.Code, replay.Body.String())
	}
	if receipt, status := readReceipt(clientB); status != http.StatusOK || receipt != nil {
		t.Fatalf("GET household-exit receipt after adult A exits as adult B = (%+v, %d); want no cross-adult disclosure", receipt, status)
	}
}
