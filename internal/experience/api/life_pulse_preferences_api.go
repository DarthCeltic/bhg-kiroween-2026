package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const maxLifePulsePreferencesAPIJSONBody = 16 << 10

type lifePulsePreferencesWriteRequest struct {
	ExpectedStoreID            string                            `json:"expected_store_id"`
	ExpectedStoreRevision      uint64                            `json:"expected_store_revision"`
	ExpectedPreferenceRevision uint64                            `json:"expected_preference_revision"`
	Preferences                agentcontext.LifePulsePreferences `json:"preferences"`
}

type lifePulsePreferencesForgetRequest struct {
	ExpectedStoreID            string `json:"expected_store_id"`
	ExpectedStoreRevision      uint64 `json:"expected_store_revision"`
	ExpectedPreferenceRevision uint64 `json:"expected_preference_revision"`
}

func (h *Handler) readLifePulsePreferences(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	repository, session, ok := h.lifePulsePreferencesRepositoryForRequest(w, r)
	if !ok {
		return
	}
	snapshot, err := repository.Snapshot(r.Context())
	if err != nil {
		writeLifePulsePreferencesRepositoryError(w, err)
		return
	}
	if err := validateLifePulsePreferencesSnapshot(agentcontext.LifePulsePreferencesOwnerBinding(session.OwnerID()), snapshot); err != nil {
		writeError(w, http.StatusServiceUnavailable, "Life Pulse preferences could not be verified for the current owner")
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (h *Handler) saveLifePulsePreferences(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request lifePulsePreferencesWriteRequest
	if !decodeStrictJSONLimit(w, r, &request, maxLifePulsePreferencesAPIJSONBody) {
		return
	}
	repository, session, ok := h.lifePulsePreferencesRepositoryForRequest(w, r)
	if !ok {
		return
	}
	result, err := repository.Save(r.Context(), request.ExpectedStoreID, request.ExpectedStoreRevision, request.ExpectedPreferenceRevision, request.Preferences)
	if err != nil {
		writeLifePulsePreferencesRepositoryError(w, err)
		return
	}
	if err := validateLifePulsePreferencesWriteResult(agentcontext.LifePulsePreferencesOwnerBinding(session.OwnerID()), request, result); err != nil {
		writeError(w, http.StatusServiceUnavailable, "Life Pulse preference write did not return a matching readback receipt")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) forgetLifePulsePreferences(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request lifePulsePreferencesForgetRequest
	if !decodeStrictJSONLimit(w, r, &request, maxLifePulsePreferencesAPIJSONBody) {
		return
	}
	repository, session, ok := h.lifePulsePreferencesRepositoryForRequest(w, r)
	if !ok {
		return
	}
	result, err := repository.Forget(r.Context(), request.ExpectedStoreID, request.ExpectedStoreRevision, request.ExpectedPreferenceRevision)
	if err != nil {
		writeLifePulsePreferencesRepositoryError(w, err)
		return
	}
	if result.OwnerBinding != agentcontext.LifePulsePreferencesOwnerBinding(session.OwnerID()) || result.StoreID != request.ExpectedStoreID ||
		result.StoreRevision <= request.ExpectedStoreRevision || !result.Removed || !result.AbsentFromStore || result.BackupsInspected || result.Complete {
		writeError(w, http.StatusServiceUnavailable, "Life Pulse preference removal could not verify its current-store scope")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func validateLifePulsePreferencesSnapshot(wantOwnerBinding string, snapshot agentcontext.LifePulsePreferencesSnapshot) error {
	if wantOwnerBinding == "" || snapshot.OwnerBinding != wantOwnerBinding || snapshot.StoreID == "" || snapshot.StoreRevision > uint64(^uint64(0)>>1) {
		return agentcontext.ErrLifePulsePreferencesReadbackMismatch
	}
	if snapshot.Preferences == nil {
		if snapshot.PreferenceRevision != 0 || snapshot.Digest != "" {
			return agentcontext.ErrLifePulsePreferencesReadbackMismatch
		}
		return nil
	}
	if snapshot.PreferenceRevision == 0 || snapshot.Digest == "" {
		return agentcontext.ErrLifePulsePreferencesReadbackMismatch
	}
	digest, err := agentcontext.LifePulsePreferencesDigest(*snapshot.Preferences)
	if err != nil || digest != snapshot.Digest {
		return agentcontext.ErrLifePulsePreferencesReadbackMismatch
	}
	return nil
}

func validateLifePulsePreferencesWriteResult(wantOwnerBinding string, request lifePulsePreferencesWriteRequest, result agentcontext.LifePulsePreferencesWriteResult) error {
	maxRevision := uint64(^uint64(0) >> 1)
	if wantOwnerBinding == "" || request.ExpectedStoreID == "" || request.ExpectedStoreRevision >= maxRevision || request.ExpectedPreferenceRevision >= maxRevision {
		return agentcontext.ErrLifePulsePreferencesReadbackMismatch
	}
	wantDigest, err := agentcontext.LifePulsePreferencesDigest(request.Preferences)
	if err != nil {
		return err
	}
	snapshot := result.Snapshot
	receipt := result.Receipt
	if err := validateLifePulsePreferencesSnapshot(wantOwnerBinding, snapshot); err != nil {
		return err
	}
	if snapshot.StoreID != request.ExpectedStoreID || snapshot.StoreRevision < request.ExpectedStoreRevision+1 ||
		snapshot.PreferenceRevision != request.ExpectedPreferenceRevision+1 || snapshot.Digest != wantDigest || snapshot.Preferences == nil ||
		receipt.OwnerBinding != wantOwnerBinding || receipt.StoreID != request.ExpectedStoreID ||
		receipt.CommittedStoreRevision != request.ExpectedStoreRevision+1 || receipt.PreferenceRevision != snapshot.PreferenceRevision || receipt.Digest != wantDigest {
		return agentcontext.ErrLifePulsePreferencesReadbackMismatch
	}
	requestedJSON, requestedErr := json.Marshal(request.Preferences)
	readbackJSON, readbackErr := json.Marshal(snapshot.Preferences)
	if requestedErr != nil || readbackErr != nil || !bytes.Equal(requestedJSON, readbackJSON) {
		return agentcontext.ErrLifePulsePreferencesReadbackMismatch
	}
	return nil
}

func (h *Handler) lifePulsePreferencesRepositoryForRequest(w http.ResponseWriter, r *http.Request) (agentcontext.LifePulsePreferencesRepository, ownerauth.OwnerSession, bool) {
	session, ok := r.Context().Value(activeOwnerSessionContextKey{}).(ownerauth.OwnerSession)
	if !ok || session.OwnerID() == "" || session.SessionID() == "" {
		writeError(w, http.StatusUnauthorized, "a current BHG owner session is required for Life Pulse preferences")
		return nil, ownerauth.OwnerSession{}, false
	}
	if h == nil || h.lifePulsePreferencesRepositoryFactory == nil {
		writeError(w, http.StatusServiceUnavailable, "protected Life Pulse preference storage is unavailable in this runtime")
		return nil, ownerauth.OwnerSession{}, false
	}
	repository, err := h.lifePulsePreferencesRepositoryFactory(r.Context(), session)
	if err != nil || repository == nil {
		writeLifePulsePreferencesRepositoryError(w, err)
		return nil, ownerauth.OwnerSession{}, false
	}
	return repository, session, true
}

func writeLifePulsePreferencesRepositoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, agentcontext.ErrLifePulsePreferencesInvalid):
		writeError(w, http.StatusBadRequest, "Life Pulse preferences are invalid")
	case errors.Is(err, agentcontext.ErrLifePulsePreferencesStale), errors.Is(err, agentcontext.ErrLifePulsePreferencesStoreMismatch):
		writeError(w, http.StatusConflict, "Life Pulse preferences changed; load the current record before saving")
	case errors.Is(err, agentcontext.ErrLifePulsePreferencesOwnerMismatch):
		writeError(w, http.StatusForbidden, "Life Pulse preferences are bound to a different owner session")
	case errors.Is(err, agentcontext.ErrLifePulsePreferencesCorrupt), errors.Is(err, agentcontext.ErrLifePulsePreferencesReadbackMismatch):
		writeError(w, http.StatusServiceUnavailable, "Life Pulse preference storage could not verify a consistent readback")
	default:
		writeError(w, http.StatusServiceUnavailable, "protected Life Pulse preference storage is unavailable in this runtime")
	}
}
