package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

type householdPlanWriteRequest struct {
	ExpectedStoreID       string                     `json:"expected_store_id"`
	ExpectedStoreRevision uint64                     `json:"expected_store_revision"`
	ExpectedPlanRevision  uint64                     `json:"expected_plan_revision"`
	Plan                  agentcontext.HouseholdPlan `json:"plan"`
}

func (h *Handler) readHouseholdPlan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	repository, session, ok := h.householdPlanRepositoryForRequest(w, r)
	if !ok {
		return
	}
	snapshot, err := repository.Snapshot(r.Context())
	if err != nil {
		writeHouseholdPlanRepositoryError(w, err)
		return
	}
	if snapshot.OwnerBinding != agentcontext.HouseholdPlanOwnerBinding(session.OwnerID()) {
		writeError(w, http.StatusServiceUnavailable, "household plan repository returned a different owner binding")
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (h *Handler) saveHouseholdPlan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request householdPlanWriteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	repository, session, ok := h.householdPlanRepositoryForRequest(w, r)
	if !ok {
		return
	}
	result, err := repository.Save(r.Context(), request.ExpectedStoreID, request.ExpectedStoreRevision, request.ExpectedPlanRevision, request.Plan)
	if err != nil {
		writeHouseholdPlanRepositoryError(w, err)
		return
	}
	wantOwnerBinding := agentcontext.HouseholdPlanOwnerBinding(session.OwnerID())
	if err := validateHouseholdPlanWriteResult(
		wantOwnerBinding,
		request.ExpectedStoreID,
		request.ExpectedStoreRevision,
		request.ExpectedPlanRevision,
		request.Plan,
		result,
	); err != nil {
		writeError(w, http.StatusServiceUnavailable, "household plan write did not return a matching readback receipt")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func validateHouseholdPlanWriteResult(
	wantOwnerBinding string,
	expectedStoreID string,
	expectedStoreRevision uint64,
	expectedPlanRevision uint64,
	requestedPlan agentcontext.HouseholdPlan,
	result agentcontext.HouseholdPlanWriteResult,
) error {
	maxRevision := uint64(^uint64(0) >> 1)
	if wantOwnerBinding == "" || expectedStoreID == "" || expectedStoreRevision >= maxRevision || expectedPlanRevision >= maxRevision {
		return agentcontext.ErrHouseholdPlanReadbackMismatch
	}
	wantDigest, err := agentcontext.HouseholdPlanDigest(requestedPlan)
	if err != nil {
		return err
	}
	wantCommittedStoreRevision := expectedStoreRevision + 1
	wantPlanRevision := expectedPlanRevision + 1
	if result.Snapshot.OwnerBinding != wantOwnerBinding || result.Receipt.OwnerBinding != wantOwnerBinding ||
		result.Snapshot.StoreID != expectedStoreID || result.Receipt.StoreID != expectedStoreID ||
		result.Snapshot.StoreRevision < wantCommittedStoreRevision || result.Snapshot.StoreRevision < result.Snapshot.PlanStoreRevision ||
		result.Snapshot.PlanStoreRevision != wantCommittedStoreRevision || result.Receipt.CommittedStoreRevision != wantCommittedStoreRevision ||
		result.Snapshot.PlanRevision != wantPlanRevision || result.Receipt.PlanRevision != wantPlanRevision ||
		result.Snapshot.Digest != wantDigest || result.Receipt.Digest != wantDigest || result.Snapshot.Plan == nil {
		return agentcontext.ErrHouseholdPlanReadbackMismatch
	}
	readbackDigest, err := agentcontext.HouseholdPlanDigest(*result.Snapshot.Plan)
	if err != nil || readbackDigest != wantDigest {
		return agentcontext.ErrHouseholdPlanReadbackMismatch
	}
	return nil
}

func (h *Handler) householdPlanRepositoryForRequest(
	w http.ResponseWriter,
	r *http.Request,
) (agentcontext.HouseholdPlanRepository, ownerauth.OwnerSession, bool) {
	session, ok := r.Context().Value(activeOwnerSessionContextKey{}).(ownerauth.OwnerSession)
	if !ok || session.OwnerID() == "" || session.SessionID() == "" {
		writeError(w, http.StatusUnauthorized, "a current BHG owner session is required for household planning")
		return nil, ownerauth.OwnerSession{}, false
	}
	if h == nil || h.householdPlanRepositoryFactory == nil {
		writeError(w, http.StatusServiceUnavailable, "protected household plan storage is unavailable in this runtime")
		return nil, ownerauth.OwnerSession{}, false
	}
	repository, err := h.householdPlanRepositoryFactory(r.Context(), session)
	if err != nil || repository == nil {
		writeHouseholdPlanRepositoryError(w, err)
		return nil, ownerauth.OwnerSession{}, false
	}
	return repository, session, true
}

func writeHouseholdPlanRepositoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, agentcontext.ErrHouseholdPlanUpgradeRequired):
		writeError(w, http.StatusConflict, "the saved household plan contains dated tasks this client cannot represent; reload with the current BHG version before saving; nothing changed")
	case errors.Is(err, agentcontext.ErrHouseholdPlanInvalid):
		writeError(w, http.StatusBadRequest, "household plan is incomplete or invalid")
	case errors.Is(err, agentcontext.ErrHouseholdPlanStale), errors.Is(err, agentcontext.ErrHouseholdPlanStoreMismatch):
		writeError(w, http.StatusConflict, "household plan changed; read the current plan before saving")
	case errors.Is(err, agentcontext.ErrHouseholdPlanOwnerMismatch):
		writeError(w, http.StatusForbidden, "household plan owner binding did not match the current owner session")
	case errors.Is(err, agentcontext.ErrHouseholdPlanCorrupt), errors.Is(err, agentcontext.ErrHouseholdPlanReadbackMismatch):
		writeError(w, http.StatusServiceUnavailable, "household plan storage could not verify a consistent readback")
	case err == nil:
		writeError(w, http.StatusServiceUnavailable, "protected household plan storage is unavailable in this runtime")
	default:
		writeError(w, http.StatusServiceUnavailable, "protected household plan storage is unavailable in this runtime")
	}
}
