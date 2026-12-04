package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

func TestProtectorTwinHistoryForgetAPIBindsOwnerActionToExactReviewedRecord(t *testing.T) {
	evidenceStore := evidence.NewStore()
	marker := "SYNTHETIC Twin history passage marker: no private content in receipt."
	quote := "no private content in receipt."
	source, assertion := createContextPacketTestAssertion(t, evidenceStore, marker, quote, "Synthetic predicate", "synthetic value", "2026-01-01", "2027-01-01", "")
	verifier := newAPIFakeProtectorTwinSyntheticSourceVerifier(source, assertion)
	api := &Handler{evidence: evidenceStore, ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}
	record, err := api.currentProtectorTwinHistoryRecord(context.Background(), assertion.ID, verifier)
	if err != nil {
		t.Fatalf("currentProtectorTwinHistoryRecord() = %v", err)
	}
	storeID := "pp-" + strings.Repeat("a", 32)
	repository := &apiFakeProtectorTwinHistoryForgetPersistence{
		snapshot: privatepersonal.ProtectorTwinHistorySnapshot{
			SchemaVersion: 1, StoreID: storeID, Revision: 9,
			Records: []privatepersonal.ProtectorTwinHistoryRecord{record},
		},
	}
	mux := http.NewServeMux()
	api.registerProtectorTwinHistoryForgetRoutes(mux, repository)
	path := fmt.Sprintf("/api/v1/twin/persisted-history/assertions/%s/versions/%d", assertion.ID, assertion.Version)
	body, err := json.Marshal(protectorTwinHistoryForgetRequest{
		ExpectedStoreID: storeID, ExpectedRevision: uint64Pointer(9), ReviewedRecordSHA256: protectorTwinHistoryRecordSHA256(record), Confirmed: true,
	})
	if err != nil {
		t.Fatalf("marshal exact forget request: %v", err)
	}
	response := protectorTwinHistoryForgetAPIRequest(mux, http.MethodDelete, path, string(body))
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("DELETE exact persisted history = %d headers=%v body=%s; want 200/no-store/nosniff", response.Code, response.Header(), response.Body.String())
	}
	var forgotten protectorTwinHistoryForgetResponse
	if err := json.Unmarshal(response.Body.Bytes(), &forgotten); err != nil {
		t.Fatalf("decode logical forget receipt: %v", err)
	}
	if forgotten.SchemaVersion != "bhg.protector-twin-history-forget.v1" || forgotten.StoreID != storeID || forgotten.Revision != 10 ||
		forgotten.AssertionID != assertion.ID || forgotten.AssertionVersion != assertion.Version || !forgotten.AbsentFromActiveStore ||
		forgotten.ForgetScope != "exact_redacted_twin_history_entry_in_active_candidate_only" || forgotten.OtherCopiesAffected ||
		forgotten.DataBoundary != "synthetic_privatepersonal_candidate" || forgotten.VaultQualification != "not_qualified" ||
		forgotten.ErasureGuarantee != "not_securely_erased" || forgotten.RealDataImportAllowed || forgotten.ProviderWritesEnabled {
		t.Fatalf("logical forget receipt = %+v; want exact active-candidate absence and explicit erasure/qualification limits", forgotten)
	}
	if strings.Contains(response.Body.String(), marker) || strings.Contains(response.Body.String(), quote) || strings.Contains(response.Body.String(), "synthetic value") ||
		repository.forgets != 1 || repository.lastStoreID != storeID || repository.lastRevision != 9 || repository.lastAssertionID != assertion.ID ||
		repository.lastVersion != assertion.Version || repository.lastRecordSHA256 != protectorTwinHistoryRecordSHA256(record) || !repository.lastConfirmed {
		t.Fatalf("DELETE request/receipt leaks or binds incorrectly: body=%s repository=%+v", response.Body.String(), repository)
	}
	if len(repository.snapshot.Records) != 0 || repository.snapshot.Revision != 10 {
		t.Fatalf("fake active snapshot after forget = %+v; want exact record absent at revision 10", repository.snapshot)
	}
}

func TestProtectorTwinHistoryForgetUsesConfiguredCoreAPIRoute(t *testing.T) {
	evidenceStore := evidence.NewStore()
	source, assertion := createContextPacketTestAssertion(t, evidenceStore,
		"SYNTHETIC Twin history core-route fixture.", "core-route fixture", "Predicate", "value", "2026-01-01", "2027-01-01", "")
	verifier := newAPIFakeProtectorTwinSyntheticSourceVerifier(source, assertion)
	api := &Handler{
		evidence:              evidenceStore,
		ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
	}
	record, err := api.currentProtectorTwinHistoryRecord(context.Background(), assertion.ID, verifier)
	if err != nil {
		t.Fatalf("currentProtectorTwinHistoryRecord() = %v", err)
	}
	storeID := "pp-" + strings.Repeat("c", 32)
	repository := apiNewTwinForgetFake(storeID, 12, record)
	api.protectorTwinPersistence = repository
	mux := http.NewServeMux()
	registerAPIRoutes(mux, api)
	path := fmt.Sprintf("/api/v1/twin/persisted-history/assertions/%s/versions/%d", assertion.ID, assertion.Version)
	body, err := json.Marshal(protectorTwinHistoryForgetRequest{
		ExpectedStoreID: storeID, ExpectedRevision: uint64Pointer(12),
		ReviewedRecordSHA256: protectorTwinHistoryRecordSHA256(record), Confirmed: true,
	})
	if err != nil {
		t.Fatalf("marshal exact forget request: %v", err)
	}
	response := protectorTwinHistoryForgetAPIRequest(mux, http.MethodDelete, path, string(body))
	if response.Code != http.StatusOK || repository.forgets != 1 || len(repository.snapshot.Records) != 0 || repository.snapshot.Revision != 13 {
		t.Fatalf("core API forget route = %d body=%s repository=%+v; want owner-gated exact removal", response.Code, response.Body.String(), repository)
	}
}

func TestProtectorTwinHistoryForgetAPIFailsClosedBeforeMutation(t *testing.T) {
	evidenceStore := evidence.NewStore()
	source, assertion := createContextPacketTestAssertion(t, evidenceStore, "SYNTHETIC Twin history source.", "history source", "Predicate", "value", "2026-01-01", "2027-01-01", "")
	verifier := newAPIFakeProtectorTwinSyntheticSourceVerifier(source, assertion)
	api := &Handler{evidence: evidenceStore, ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}
	record, err := api.currentProtectorTwinHistoryRecord(context.Background(), assertion.ID, verifier)
	if err != nil {
		t.Fatalf("currentProtectorTwinHistoryRecord() = %v", err)
	}
	storeID := "pp-" + strings.Repeat("b", 32)
	path := fmt.Sprintf("/api/v1/twin/persisted-history/assertions/%s/versions/%d", assertion.ID, assertion.Version)
	newMux := func(authorizer *fakeSensitiveOwnerActionAuthorizer, repository *apiFakeProtectorTwinHistoryForgetPersistence) *http.ServeMux {
		api := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		api.registerProtectorTwinHistoryForgetRoutes(mux, repository)
		return mux
	}
	request := protectorTwinHistoryForgetRequest{
		ExpectedStoreID: storeID, ExpectedRevision: uint64Pointer(4), ReviewedRecordSHA256: protectorTwinHistoryRecordSHA256(record), Confirmed: true,
	}
	validBody, _ := json.Marshal(request)

	t.Run("owner denied before repository call", func(t *testing.T) {
		repository := apiNewTwinForgetFake(storeID, 4, record)
		mux := newMux(&fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), err: http.ErrNoCookie}, repository)
		response := protectorTwinHistoryForgetAPIRequest(mux, http.MethodDelete, path, string(validBody))
		if response.Code != http.StatusConflict || repository.forgets != 0 || len(repository.snapshot.Records) != 1 {
			t.Fatalf("DELETE without owner verification = %d calls=%d snapshot=%+v; want denied without mutation", response.Code, repository.forgets, repository.snapshot)
		}
	})

	t.Run("missing confirmation", func(t *testing.T) {
		repository := apiNewTwinForgetFake(storeID, 4, record)
		mux := newMux(&fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}, repository)
		request.Confirmed = false
		body, _ := json.Marshal(request)
		response := protectorTwinHistoryForgetAPIRequest(mux, http.MethodDelete, path, string(body))
		if response.Code != http.StatusBadRequest || repository.forgets != 0 || len(repository.snapshot.Records) != 1 {
			t.Fatalf("DELETE without separate confirmation = %d calls=%d; want 400 and no mutation", response.Code, repository.forgets)
		}
	})

	t.Run("stale exact digest", func(t *testing.T) {
		repository := apiNewTwinForgetFake(storeID, 4, record)
		repository.forgetErr = privatepersonal.ErrProtectorTwinHistoryConflict
		mux := newMux(&fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}, repository)
		request.Confirmed = true
		request.ReviewedRecordSHA256 = strings.Repeat("0", 64)
		body, _ := json.Marshal(request)
		response := protectorTwinHistoryForgetAPIRequest(mux, http.MethodDelete, path, string(body))
		if response.Code != http.StatusPreconditionFailed || repository.forgets != 1 || len(repository.snapshot.Records) != 1 {
			t.Fatalf("DELETE stale digest = %d calls=%d; want 412 and unchanged record", response.Code, repository.forgets)
		}
	})

	t.Run("unknown query selector", func(t *testing.T) {
		repository := apiNewTwinForgetFake(storeID, 4, record)
		mux := newMux(&fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}, repository)
		response := protectorTwinHistoryForgetAPIRequest(mux, http.MethodDelete, path+"?all=true", string(validBody))
		if response.Code != http.StatusBadRequest || repository.forgets != 0 {
			t.Fatalf("DELETE with query selector = %d calls=%d; want 400 and no repository call", response.Code, repository.forgets)
		}
	})
}

type apiFakeProtectorTwinHistoryForgetPersistence struct {
	snapshot         privatepersonal.ProtectorTwinHistorySnapshot
	forgets          int
	forgetErr        error
	lastStoreID      string
	lastRevision     uint64
	lastAssertionID  string
	lastVersion      int
	lastRecordSHA256 string
	lastConfirmed    bool
}

func apiNewTwinForgetFake(storeID string, revision uint64, record privatepersonal.ProtectorTwinHistoryRecord) *apiFakeProtectorTwinHistoryForgetPersistence {
	return &apiFakeProtectorTwinHistoryForgetPersistence{snapshot: privatepersonal.ProtectorTwinHistorySnapshot{
		SchemaVersion: 1, StoreID: storeID, Revision: revision, Records: []privatepersonal.ProtectorTwinHistoryRecord{record},
	}}
}

func (*apiFakeProtectorTwinHistoryForgetPersistence) PersistenceMode() string {
	return privatepersonal.ProtectorTwinHistoryPersistenceCandidate
}

func (repository *apiFakeProtectorTwinHistoryForgetPersistence) Snapshot(context.Context) (privatepersonal.ProtectorTwinHistorySnapshot, error) {
	return apiCloneProtectorTwinHistorySnapshot(repository.snapshot), nil
}

func (*apiFakeProtectorTwinHistoryForgetPersistence) Append(context.Context, string, uint64, privatepersonal.ProtectorTwinHistoryRecord) (privatepersonal.ProtectorTwinHistorySnapshot, error) {
	return privatepersonal.ProtectorTwinHistorySnapshot{}, privatepersonal.ErrProtectorTwinHistoryUnavailable
}

func (repository *apiFakeProtectorTwinHistoryForgetPersistence) ForgetReviewed(_ context.Context, expectedStoreID string, expectedRevision uint64, assertionID string, assertionVersion int, reviewedRecordSHA256 string, confirmed bool) (privatepersonal.ProtectorTwinHistorySnapshot, error) {
	repository.forgets++
	repository.lastStoreID = expectedStoreID
	repository.lastRevision = expectedRevision
	repository.lastAssertionID = assertionID
	repository.lastVersion = assertionVersion
	repository.lastRecordSHA256 = reviewedRecordSHA256
	repository.lastConfirmed = confirmed
	if repository.forgetErr != nil {
		return privatepersonal.ProtectorTwinHistorySnapshot{}, repository.forgetErr
	}
	if !confirmed {
		return privatepersonal.ProtectorTwinHistorySnapshot{}, privatepersonal.ErrProtectorTwinHistoryReviewRequired
	}
	if expectedStoreID != repository.snapshot.StoreID || expectedRevision != repository.snapshot.Revision {
		return privatepersonal.ProtectorTwinHistorySnapshot{}, privatepersonal.ErrProtectorTwinHistoryConflict
	}
	index := -1
	for candidate := range repository.snapshot.Records {
		record := repository.snapshot.Records[candidate]
		if record.AssertionID == assertionID && record.AssertionVersion == assertionVersion {
			if protectorTwinHistoryRecordSHA256(record) != reviewedRecordSHA256 {
				return privatepersonal.ProtectorTwinHistorySnapshot{}, privatepersonal.ErrProtectorTwinHistoryConflict
			}
			index = candidate
			break
		}
	}
	if index < 0 {
		return privatepersonal.ProtectorTwinHistorySnapshot{}, privatepersonal.ErrProtectorTwinHistoryNotFound
	}
	repository.snapshot.Records = append(repository.snapshot.Records[:index], repository.snapshot.Records[index+1:]...)
	repository.snapshot.Revision++
	if err := privatepersonal.ValidateProtectorTwinHistorySnapshot(repository.snapshot); err != nil {
		return privatepersonal.ProtectorTwinHistorySnapshot{}, err
	}
	return apiCloneProtectorTwinHistorySnapshot(repository.snapshot), nil
}

func protectorTwinHistoryForgetAPIRequest(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(method, path, body))
	return response
}

var _ protectorTwinHistoryForgetPersistence = (*apiFakeProtectorTwinHistoryForgetPersistence)(nil)
