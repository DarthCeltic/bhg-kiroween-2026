package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

type protectorTwinHistoryForgetPersistence interface {
	PersistenceMode() string
	ForgetReviewed(context.Context, string, uint64, string, int, string, bool) (privatepersonal.ProtectorTwinHistorySnapshot, error)
}

type protectorTwinHistoryForgetRequest struct {
	ExpectedStoreID      string  `json:"expected_store_id"`
	ExpectedRevision     *uint64 `json:"expected_revision"`
	ReviewedRecordSHA256 string  `json:"reviewed_record_sha256"`
	Confirmed            bool    `json:"confirmed"`
}

type protectorTwinHistoryForgetResponse struct {
	SchemaVersion         string `json:"schema_version"`
	StoreID               string `json:"store_id"`
	Revision              uint64 `json:"revision"`
	AssertionID           string `json:"assertion_id"`
	AssertionVersion      int    `json:"assertion_version"`
	AbsentFromActiveStore bool   `json:"absent_from_active_store"`
	ForgetScope           string `json:"forget_scope"`
	OtherCopiesAffected   bool   `json:"other_copies_affected"`
	DataBoundary          string `json:"data_boundary"`
	Retention             string `json:"retention"`
	Recovery              string `json:"recovery"`
	VaultQualification    string `json:"vault_qualification"`
	ErasureGuarantee      string `json:"erasure_guarantee"`
	RealDataImportAllowed bool   `json:"real_data_import_allowed"`
	ProviderWritesEnabled bool   `json:"provider_writes_enabled"`
}

// registerProtectorTwinHistoryForgetRoutes mounts the synthetic Twin-history
// forget consumer on a caller-owned mux. Root composition can register this
// isolated method without changing the shared route table in this slice.
func (h *Handler) registerProtectorTwinHistoryForgetRoutes(
	mux *http.ServeMux,
	repository protectorTwinHistoryForgetPersistence,
) {
	mux.HandleFunc("DELETE /api/v1/twin/persisted-history/assertions/{assertionID}/versions/{assertionVersion}",
		h.requireSensitiveAuthorizationFor(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			h.forgetProtectorTwinPersistedHistory(repository)(w, r)
		}))
}

// registerConfiguredProtectorTwinHistoryForgetRoutes is the one-call root
// composition hook. An absent or incompatible repository stays unavailable.
func (h *Handler) registerConfiguredProtectorTwinHistoryForgetRoutes(mux *http.ServeMux) {
	mux.HandleFunc("DELETE /api/v1/twin/persisted-history/assertions/{assertionID}/versions/{assertionVersion}",
		h.requireSensitiveAuthorizationFor(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			repository, _ := h.configuredProtectorTwinHistory()
			forgetRepository, _ := repository.(protectorTwinHistoryForgetPersistence)
			h.forgetProtectorTwinPersistedHistory(forgetRepository)(w, r)
		}))
}

func (h *Handler) forgetProtectorTwinPersistedHistory(repository protectorTwinHistoryForgetPersistence) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Query()) != 0 {
			writeError(w, http.StatusBadRequest, "the exact assertion ID and version are the only forget selectors")
			return
		}
		assertionID, assertionVersion, ok := protectorTwinHistoryPathIdentity(w, r)
		if !ok {
			return
		}
		if repository == nil || repository.PersistenceMode() != privatepersonal.ProtectorTwinHistoryPersistenceCandidate {
			writeProtectorTwinForgetError(w, privatepersonal.ErrProtectorTwinHistoryUnavailable)
			return
		}
		var request protectorTwinHistoryForgetRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if request.ExpectedRevision == nil || *request.ExpectedRevision >= uint64(1<<63-1) || !request.Confirmed ||
			!validProtectorTwinPersistenceRequest(protectorTwinHistoryPersistenceRequest{
				ExpectedStoreID: request.ExpectedStoreID, ExpectedRevision: request.ExpectedRevision,
				ReviewedRecordSHA256: request.ReviewedRecordSHA256,
			}) {
			writeError(w, http.StatusBadRequest, "confirm forgetting the exact reviewed Twin history record at its current store revision")
			return
		}
		next, err := repository.ForgetReviewed(r.Context(), request.ExpectedStoreID, *request.ExpectedRevision,
			assertionID, assertionVersion, request.ReviewedRecordSHA256, request.Confirmed)
		if err != nil {
			writeProtectorTwinForgetError(w, err)
			return
		}
		if repository.PersistenceMode() != privatepersonal.ProtectorTwinHistoryPersistenceCandidate || privatepersonal.ValidateProtectorTwinHistorySnapshot(next) != nil ||
			next.StoreID != request.ExpectedStoreID || next.Revision != *request.ExpectedRevision+1 {
			writeProtectorTwinForgetError(w, privatepersonal.ErrProtectorTwinHistoryCorrupt)
			return
		}
		for _, record := range next.Records {
			if record.AssertionID == assertionID && record.AssertionVersion == assertionVersion {
				writeProtectorTwinForgetError(w, privatepersonal.ErrProtectorTwinHistoryCorrupt)
				return
			}
		}
		writeJSON(w, http.StatusOK, protectorTwinHistoryForgetResponse{
			SchemaVersion: "bhg.protector-twin-history-forget.v1", StoreID: next.StoreID, Revision: next.Revision,
			AssertionID: assertionID, AssertionVersion: assertionVersion, AbsentFromActiveStore: true,
			ForgetScope:           "exact_redacted_twin_history_entry_in_active_candidate_only",
			OtherCopiesAffected:   false,
			DataBoundary:          "synthetic_privatepersonal_candidate",
			Retention:             "privatepersonal_candidate_unqualified",
			Recovery:              "candidate_only_restart_recovery_unqualified",
			VaultQualification:    "not_qualified",
			ErasureGuarantee:      "not_securely_erased",
			RealDataImportAllowed: false,
			ProviderWritesEnabled: false,
		})
	}
}

func writeProtectorTwinForgetError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, privatepersonal.ErrProtectorTwinHistoryReviewRequired):
		writeError(w, http.StatusBadRequest, "a separate exact-record review confirmation is required")
	case errors.Is(err, privatepersonal.ErrProtectorTwinHistoryNotFound):
		writeError(w, http.StatusNotFound, "exact persisted Twin history was not found")
	case errors.Is(err, privatepersonal.ErrProtectorTwinHistoryConflict), errors.Is(err, privatepersonal.ErrStoreMismatch):
		writeError(w, http.StatusPreconditionFailed, "the exact reviewed Twin history or store revision changed; review it again")
	case errors.Is(err, privatepersonal.ErrProtectorTwinHistoryCorrupt):
		writeError(w, http.StatusConflict, "the persisted Twin history is corrupt or unsupported")
	default:
		writeError(w, http.StatusServiceUnavailable, "the synthetic Twin history store is unavailable")
	}
}
