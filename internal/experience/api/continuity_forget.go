package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

type continuityCorrectionRequest struct {
	ExpectedVersion     int    `json:"expected_version"`
	ConfirmExactVersion bool   `json:"confirm_exact_version"`
	Title               string `json:"title"`
	Body                string `json:"body"`
	Topic               string `json:"topic,omitempty"`
	ValidFrom           string `json:"valid_from,omitempty"`
	ValidUntil          string `json:"valid_until,omitempty"`
}

func (r continuityCorrectionRequest) versionInput() agentcontext.ContinuityVersionInput {
	return agentcontext.ContinuityVersionInput{
		Title:      r.Title,
		Body:       r.Body,
		Topic:      r.Topic,
		ValidFrom:  r.ValidFrom,
		ValidUntil: r.ValidUntil,
	}
}

type continuityForgetRequest struct {
	ExpectedVersion  int  `json:"expected_version"`
	ConfirmExactItem bool `json:"confirm_exact_item"`
}

type continuityCorrectionResponse struct {
	ItemID    string                         `json:"item_id"`
	Kind      string                         `json:"kind"`
	Current   agentcontext.ContinuityVersion `json:"current_version"`
	Revision  uint64                         `json:"revision"`
	Retention string                         `json:"retention"`
	Recovery  string                         `json:"recovery"`
	Vault     string                         `json:"vault_qualification"`
}

// registerContinuityLifecycleRoutes adds revision-bound correction and
// forget actions without changing the existing Continuity route contracts.
// The integration owner must mount these routes inside the existing local API
// boundary; each action also checks the qualified sensitive-owner boundary.
func (h *Handler) registerContinuityLifecycleRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/continuity/items/{itemID}/correction", h.continuityLifecycleProtected(h.correctContinuityItem))
	mux.Handle("POST /api/v1/continuity/items/{itemID}/forget", h.continuityLifecycleProtected(h.forgetContinuityItem))
}

func (h *Handler) continuityLifecycleProtected(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !h.requireSensitiveAuthorization(w, r) {
			return
		}
		next(w, r)
	})
}

func (h *Handler) correctContinuityItem(w http.ResponseWriter, r *http.Request) {
	if h.continuity == nil && h.continuityRepository == nil {
		writeError(w, http.StatusServiceUnavailable, "the process-session Continuity store is unavailable")
		return
	}
	var request continuityCorrectionRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	expectedSessionID, expectedRevision, ok := continuityMutationPrecondition(w, r)
	if !ok {
		return
	}
	var item agentcontext.ContinuityItem
	var revision uint64
	var err error
	if h.continuityRepository != nil {
		item, revision, err = h.continuityRepository.Correct(
			r.Context(), expectedSessionID, expectedRevision, r.PathValue("itemID"), request.ExpectedVersion, request.ConfirmExactVersion, request.versionInput(),
		)
	} else {
		item, revision, err = h.continuity.Correct(
			r.PathValue("itemID"), expectedSessionID, expectedRevision, request.ExpectedVersion, request.ConfirmExactVersion, request.versionInput(),
		)
	}
	if err != nil {
		writeContinuityRepositoryError(w, err)
		return
	}
	if len(item.Versions) == 0 {
		writeError(w, http.StatusInternalServerError, "the correction result could not be read back")
		return
	}
	retention := agentcontext.ContinuityRetentionSessionOnly
	recovery := agentcontext.ContinuityRecoverySessionOnly
	if h.continuityRepository != nil {
		retention = agentcontext.ContinuityRetentionPersistentCandidate
		recovery = agentcontext.ContinuityRecoveryPersistentCandidate
	}
	w.Header().Set("ETag", continuityItemsETag(expectedSessionID, revision))
	writeJSON(w, http.StatusOK, continuityCorrectionResponse{
		ItemID:    item.ID,
		Kind:      item.Kind,
		Current:   item.Versions[len(item.Versions)-1],
		Revision:  revision,
		Retention: retention,
		Recovery:  recovery,
		Vault:     agentcontext.ContinuityVaultUnqualified,
	})
}

func (h *Handler) forgetContinuityItem(w http.ResponseWriter, r *http.Request) {
	if h.continuity == nil && h.continuityRepository == nil {
		writeError(w, http.StatusServiceUnavailable, "the process-session Continuity store is unavailable")
		return
	}
	var request continuityForgetRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	expectedSessionID, expectedRevision, ok := continuityMutationPrecondition(w, r)
	if !ok {
		return
	}
	var outcome agentcontext.ContinuityForgetOutcome
	var err error
	if h.continuityRepository != nil {
		outcome, err = h.continuityRepository.Forget(
			r.Context(), expectedSessionID, expectedRevision, r.PathValue("itemID"), request.ExpectedVersion, request.ConfirmExactItem,
		)
	} else {
		outcome, err = h.continuity.Forget(
			r.PathValue("itemID"), expectedSessionID, expectedRevision, request.ExpectedVersion, request.ConfirmExactItem,
		)
	}
	if err != nil {
		writeContinuityRepositoryError(w, err)
		return
	}
	w.Header().Set("ETag", continuityItemsETag(expectedSessionID, outcome.Revision))
	writeJSON(w, http.StatusOK, outcome)
}

func continuityMutationPrecondition(w http.ResponseWriter, r *http.Request) (string, uint64, bool) {
	ifMatches := r.Header.Values("If-Match")
	if len(ifMatches) == 0 || strings.TrimSpace(ifMatches[0]) == "" {
		writeError(w, http.StatusPreconditionRequired, "load the current Continuity item list and confirm its ETag before changing an item")
		return "", 0, false
	}
	if len(ifMatches) != 1 {
		writeError(w, http.StatusPreconditionFailed, "the Continuity session changed; reload the item list before trying again")
		return "", 0, false
	}
	ifMatch := strings.TrimSpace(ifMatches[0])
	if len(ifMatch) < 3 || ifMatch[0] != '"' || ifMatch[len(ifMatch)-1] != '"' {
		writeError(w, http.StatusPreconditionFailed, "the Continuity session changed; reload the item list before trying again")
		return "", 0, false
	}
	tag := ifMatch[1 : len(ifMatch)-1]
	if !strings.HasPrefix(tag, "continuity-") {
		writeError(w, http.StatusPreconditionFailed, "the Continuity session changed; reload the item list before trying again")
		return "", 0, false
	}
	remainder := strings.TrimPrefix(tag, "continuity-")
	separator := strings.LastIndexByte(remainder, '-')
	if separator <= 0 || separator == len(remainder)-1 {
		writeError(w, http.StatusPreconditionFailed, "the Continuity session changed; reload the item list before trying again")
		return "", 0, false
	}
	sessionID := remainder[:separator]
	revision, err := strconv.ParseUint(remainder[separator+1:], 10, 64)
	if err != nil || sessionID == "" {
		writeError(w, http.StatusPreconditionFailed, "the Continuity session changed; reload the item list before trying again")
		return "", 0, false
	}
	if continuityItemsETag(sessionID, revision) != ifMatch {
		writeError(w, http.StatusPreconditionFailed, "the Continuity session changed; reload the item list before trying again")
		return "", 0, false
	}
	return sessionID, revision, true
}

func continuityItemsETag(sessionID string, revision uint64) string {
	return `"continuity-` + sessionID + `-` + strconv.FormatUint(revision, 10) + `"`
}

func writeContinuityRepositoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, agentcontext.ErrContinuityInvalid):
		writeError(w, http.StatusBadRequest, "the Continuity request is invalid")
	case errors.Is(err, agentcontext.ErrContinuityNotFound):
		writeError(w, http.StatusNotFound, "the requested Continuity item is not present")
	case errors.Is(err, agentcontext.ErrContinuityStale), errors.Is(err, agentcontext.ErrContinuityStoreMismatch):
		writeError(w, http.StatusPreconditionFailed, "the Continuity store changed; reload the current list and review the exact version")
	case errors.Is(err, agentcontext.ErrContinuityLimit):
		writeError(w, http.StatusInsufficientStorage, "the Continuity capacity limit was reached; no change was recorded")
	default:
		writeError(w, http.StatusServiceUnavailable, "the Continuity repository is unavailable; no change was recorded")
	}
}
