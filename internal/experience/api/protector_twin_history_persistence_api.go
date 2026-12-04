package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const protectorTwinPersistedHistorySchemaVersion = "bhg.protector-twin-history-persisted.v1"

var errProtectorTwinSyntheticSourceUnverified = errors.New("Protector Twin source is not verified as a synthetic fixture")

type protectorTwinHistoryPersistenceRequest struct {
	ExpectedStoreID      string  `json:"expected_store_id"`
	ExpectedRevision     *uint64 `json:"expected_revision"`
	ReviewedRecordSHA256 string  `json:"reviewed_record_sha256"`
}

type protectorTwinPersistedHistoryResponse struct {
	SchemaVersion            string                                     `json:"schema_version"`
	StoreID                  string                                     `json:"store_id"`
	Revision                 uint64                                     `json:"revision"`
	Record                   privatepersonal.ProtectorTwinHistoryRecord `json:"record"`
	RecordSHA256             string                                     `json:"record_sha256"`
	HistoryIntegrity         string                                     `json:"history_integrity"`
	DataBoundary             string                                     `json:"data_boundary"`
	Retention                string                                     `json:"retention"`
	Recovery                 string                                     `json:"recovery"`
	VaultQualification       string                                     `json:"vault_qualification"`
	ErasureGuarantee         string                                     `json:"erasure_guarantee"`
	RealDataImportAllowed    bool                                       `json:"real_data_import_allowed"`
	SourceTextIncluded       bool                                       `json:"source_text_included"`
	AssertionWordingIncluded bool                                       `json:"assertion_wording_included"`
	LiveModelGrantsIncluded  bool                                       `json:"live_model_grants_included"`
	ProviderWritesEnabled    bool                                       `json:"provider_writes_enabled"`
}

type protectorTwinPersistedStoreContextResponse struct {
	SchemaVersion         string `json:"schema_version"`
	StoreID               string `json:"store_id"`
	Revision              uint64 `json:"revision"`
	DataBoundary          string `json:"data_boundary"`
	Retention             string `json:"retention"`
	Recovery              string `json:"recovery"`
	VaultQualification    string `json:"vault_qualification"`
	ErasureGuarantee      string `json:"erasure_guarantee"`
	RealDataImportAllowed bool   `json:"real_data_import_allowed"`
	ProviderWritesEnabled bool   `json:"provider_writes_enabled"`
}

// ProtectorTwinSyntheticSourceVerifier must bind the exact imported source ID
// and digest to an adopted synthetic fixture. A text prefix or request claim
// alone is not sufficient for privatepersonal persistence.
type ProtectorTwinSyntheticSourceVerifier interface {
	VerifyProtectorTwinSyntheticSource(context.Context, evidence.Source, string, evidence.Assertion) bool
}

// registerProtectorTwinHistoryPersistenceRoutes mounts an owner-gated F12
// subhandler on a caller-owned mux. It is intentionally separate from the
// session-only route so root composition can inject an already-open synthetic
// privatepersonal candidate without changing the shared router here.
func (h *Handler) registerProtectorTwinHistoryPersistenceRoutes(
	mux *http.ServeMux,
	repository privatepersonal.ProtectorTwinHistoryPersistence,
	syntheticVerifier ProtectorTwinSyntheticSourceVerifier,
) {
	protected := func(next http.HandlerFunc) http.HandlerFunc {
		return h.requireSensitiveAuthorizationFor(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			next(w, r)
		})
	}
	pattern := "/api/v1/twin/persisted-history/assertions/{assertionID}/versions/{assertionVersion}"
	mux.HandleFunc("GET "+pattern, protected(h.getProtectorTwinPersistedHistory(repository)))
	mux.HandleFunc("POST "+pattern, protected(h.appendProtectorTwinPersistedHistory(repository, syntheticVerifier)))
}

// registerConfiguredProtectorTwinHistoryPersistenceRoutes mounts the normal
// product endpoints. The repository is attached later through an explicit
// service composition hook; absent configuration stays unavailable and never
// falls back to process-session history.
func (h *Handler) registerConfiguredProtectorTwinHistoryPersistenceRoutes(mux *http.ServeMux) {
	protected := func(next http.HandlerFunc) http.HandlerFunc {
		return h.requireSensitiveAuthorizationFor(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			next(w, r)
		})
	}
	mux.HandleFunc("GET /api/v1/twin/persisted-history/store", protected(h.getProtectorTwinPersistedStoreContext))
	pattern := "/api/v1/twin/persisted-history/assertions/{assertionID}/versions/{assertionVersion}"
	mux.HandleFunc("GET "+pattern, protected(func(w http.ResponseWriter, r *http.Request) {
		repository, _ := h.configuredProtectorTwinHistory()
		h.getProtectorTwinPersistedHistory(repository)(w, r)
	}))
	mux.HandleFunc("POST "+pattern, protected(func(w http.ResponseWriter, r *http.Request) {
		repository, verifier := h.configuredProtectorTwinHistory()
		h.appendProtectorTwinPersistedHistory(repository, verifier)(w, r)
	}))
}

func (h *Handler) configuredProtectorTwinHistory() (privatepersonal.ProtectorTwinHistoryPersistence, ProtectorTwinSyntheticSourceVerifier) {
	if h == nil {
		return nil, nil
	}
	h.protectorTwinPersistenceMu.RLock()
	defer h.protectorTwinPersistenceMu.RUnlock()
	return h.protectorTwinPersistence, h.protectorTwinSyntheticSourceVerifier
}

func (h *Handler) getProtectorTwinPersistedStoreContext(w http.ResponseWriter, r *http.Request) {
	if len(r.URL.Query()) != 0 {
		writeError(w, http.StatusBadRequest, "the protected history store has no request-supplied selectors")
		return
	}
	repository, _ := h.configuredProtectorTwinHistory()
	if repository == nil || repository.PersistenceMode() != privatepersonal.ProtectorTwinHistoryPersistenceCandidate {
		writeProtectorTwinPersistenceError(w, privatepersonal.ErrProtectorTwinHistoryUnavailable)
		return
	}
	snapshot, err := repository.Snapshot(r.Context())
	if err != nil {
		writeProtectorTwinPersistenceError(w, err)
		return
	}
	if err := validateProtectorTwinHistoryRepositorySnapshot(repository, snapshot); err != nil {
		writeProtectorTwinPersistenceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, protectorTwinPersistedStoreContextResponse{
		SchemaVersion: "bhg.protector-twin-history-store.v1", StoreID: snapshot.StoreID, Revision: snapshot.Revision,
		DataBoundary: "synthetic_privatepersonal_candidate", Retention: "privatepersonal_candidate_unqualified",
		Recovery: "candidate_only_restart_recovery_unqualified", VaultQualification: "not_qualified",
		ErasureGuarantee: "not_securely_erased", RealDataImportAllowed: false, ProviderWritesEnabled: false,
	})
}

func (h *Handler) getProtectorTwinPersistedHistory(repository privatepersonal.ProtectorTwinHistoryPersistence) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Query()) != 0 {
			writeError(w, http.StatusBadRequest, "the exact assertion ID and version are the only history selectors")
			return
		}
		assertionID, assertionVersion, ok := protectorTwinHistoryPathIdentity(w, r)
		if !ok {
			return
		}
		if repository == nil {
			writeProtectorTwinPersistenceError(w, privatepersonal.ErrProtectorTwinHistoryUnavailable)
			return
		}
		snapshot, err := repository.Snapshot(r.Context())
		if err != nil {
			writeProtectorTwinPersistenceError(w, err)
			return
		}
		if err := validateProtectorTwinHistoryRepositorySnapshot(repository, snapshot); err != nil {
			writeProtectorTwinPersistenceError(w, err)
			return
		}
		record, found, ambiguous := findProtectorTwinHistoryRecord(snapshot.Records, assertionID, assertionVersion)
		if ambiguous {
			writeProtectorTwinPersistenceError(w, privatepersonal.ErrProtectorTwinHistoryCorrupt)
			return
		}
		if !found {
			writeError(w, http.StatusNotFound, "exact persisted assertion history was not found")
			return
		}
		writeJSON(w, http.StatusOK, protectorTwinPersistedHistoryPayload(snapshot.StoreID, snapshot.Revision, record))
	}
}

func (h *Handler) appendProtectorTwinPersistedHistory(repository privatepersonal.ProtectorTwinHistoryPersistence, syntheticVerifier ProtectorTwinSyntheticSourceVerifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		assertionID, assertionVersion, ok := protectorTwinHistoryPathIdentity(w, r)
		if !ok {
			return
		}
		if repository == nil || h.evidence == nil {
			writeProtectorTwinPersistenceError(w, privatepersonal.ErrProtectorTwinHistoryUnavailable)
			return
		}
		var request protectorTwinHistoryPersistenceRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !validProtectorTwinPersistenceRequest(request) {
			writeError(w, http.StatusBadRequest, "provide the exact privatepersonal store revision and reviewed history digest")
			return
		}
		current, err := h.currentProtectorTwinHistoryRecord(r.Context(), assertionID, syntheticVerifier)
		if err != nil {
			if errors.Is(err, errProtectorTwinSyntheticSourceUnverified) || errors.Is(err, privatepersonal.ErrProtectorTwinHistoryUnavailable) {
				writeProtectorTwinPersistenceError(w, err)
				return
			}
			writeProtectorTwinHistoryError(w, err)
			return
		}
		if current.AssertionVersion != assertionVersion || protectorTwinHistoryRecordSHA256(current) != request.ReviewedRecordSHA256 {
			writeError(w, http.StatusPreconditionFailed, "the reviewed assertion history changed; inspect the exact current version again")
			return
		}
		stored, err := repository.Snapshot(r.Context())
		if err != nil {
			writeProtectorTwinPersistenceError(w, err)
			return
		}
		if err := validateProtectorTwinHistoryRepositorySnapshot(repository, stored); err != nil {
			writeProtectorTwinPersistenceError(w, err)
			return
		}
		if stored.StoreID != request.ExpectedStoreID || stored.Revision != *request.ExpectedRevision {
			writeError(w, http.StatusPreconditionFailed, "the protected history store changed; refresh and review its exact revision")
			return
		}
		// Re-read the source-linked history immediately before the append. The
		// event is a redacted snapshot; this comparison prevents an obviously
		// stale reviewed record from being persisted after session evidence moves.
		latest, err := h.currentProtectorTwinHistoryRecord(r.Context(), assertionID, syntheticVerifier)
		if err != nil || !sameProtectorTwinHistoryRecord(current, latest) {
			writeError(w, http.StatusPreconditionFailed, "the exact source-linked history changed during persistence; inspect it again")
			return
		}
		next, err := repository.Append(r.Context(), request.ExpectedStoreID, *request.ExpectedRevision, current)
		if err != nil {
			writeProtectorTwinPersistenceError(w, err)
			return
		}
		if err := validateProtectorTwinHistoryRepositorySnapshot(repository, next); err != nil {
			writeProtectorTwinPersistenceError(w, err)
			return
		}
		status := http.StatusCreated
		if next.Revision == stored.Revision {
			status = http.StatusOK
		}
		writeJSON(w, status, protectorTwinPersistedHistoryPayload(next.StoreID, next.Revision, current))
	}
}

func validateProtectorTwinHistoryRepositorySnapshot(
	repository privatepersonal.ProtectorTwinHistoryPersistence,
	snapshot privatepersonal.ProtectorTwinHistorySnapshot,
) error {
	if repository == nil || repository.PersistenceMode() != privatepersonal.ProtectorTwinHistoryPersistenceCandidate {
		return privatepersonal.ErrProtectorTwinHistoryUnavailable
	}
	return privatepersonal.ValidateProtectorTwinHistorySnapshot(snapshot)
}

func (h *Handler) currentProtectorTwinHistoryRecord(ctx context.Context, assertionID string, syntheticVerifier ProtectorTwinSyntheticSourceVerifier) (privatepersonal.ProtectorTwinHistoryRecord, error) {
	if ctx != nil && ctx.Err() != nil {
		return privatepersonal.ProtectorTwinHistoryRecord{}, ctx.Err()
	}
	if syntheticVerifier == nil {
		return privatepersonal.ProtectorTwinHistoryRecord{}, privatepersonal.ErrProtectorTwinHistoryUnavailable
	}
	if h.evidence == nil {
		return privatepersonal.ProtectorTwinHistoryRecord{}, errProtectorTwinHistoryInvalid
	}
	initial := h.evidence.Overview()
	if len(initial.History) > maxProtectorTwinHistoryEvents {
		return privatepersonal.ProtectorTwinHistoryRecord{}, errProtectorTwinHistoryLarge
	}
	assertion, ok := uniqueTwinHistoryAssertion(initial.Assertions, assertionID)
	if !ok {
		return privatepersonal.ProtectorTwinHistoryRecord{}, evidence.ErrNotFound
	}
	source, ok := findSourceInOverview(initial.Sources, assertion.SourceID)
	if !ok {
		return privatepersonal.ProtectorTwinHistoryRecord{}, errProtectorTwinHistoryInvalid
	}
	detail, err := h.evidence.Detail(source.ID)
	if err != nil {
		return privatepersonal.ProtectorTwinHistoryRecord{}, errProtectorTwinHistoryInvalid
	}
	if !syntheticVerifier.VerifyProtectorTwinSyntheticSource(ctx, source, detail.Text, assertion) {
		return privatepersonal.ProtectorTwinHistoryRecord{}, errProtectorTwinSyntheticSourceUnverified
	}
	response, err := buildProtectorTwinHistoryResponse(initial, detail.Text, assertionID)
	if err != nil {
		return privatepersonal.ProtectorTwinHistoryRecord{}, err
	}
	latest := h.evidence.Overview()
	latestResponse, err := buildProtectorTwinHistoryResponse(latest, detail.Text, assertionID)
	if err != nil || !sameProtectorTwinHistorySnapshot(response, latestResponse) {
		return privatepersonal.ProtectorTwinHistoryRecord{}, errProtectorTwinHistoryInvalid
	}
	record := protectorTwinHistoryRecordFromResponse(response)
	if privatepersonal.ValidateProtectorTwinHistoryRecord(record) != nil {
		return privatepersonal.ProtectorTwinHistoryRecord{}, errProtectorTwinHistoryInvalid
	}
	return record, nil
}

func protectorTwinHistoryRecordFromResponse(response protectorTwinHistoryResponse) privatepersonal.ProtectorTwinHistoryRecord {
	events := make([]privatepersonal.ProtectorTwinHistoryEvent, 0, len(response.HistoryEvents))
	for _, event := range response.HistoryEvents {
		events = append(events, privatepersonal.ProtectorTwinHistoryEvent{
			Sequence: event.Sequence, Kind: event.Kind, EntityType: event.EntityType, EntityID: event.EntityID,
			OccurredAt: event.OccurredAt.UTC(), DetailSHA256: event.DetailSHA256, PreviousHash: event.PreviousHash, Hash: event.Hash,
		})
	}
	return privatepersonal.ProtectorTwinHistoryRecord{
		AssertionID: response.Assertion.ID, AssertionVersion: response.Assertion.Version, AssertionSHA256: response.Assertion.SHA256,
		SourceID: response.Source.ID, SourceSHA256: response.Source.VersionSHA, SourceByteLength: response.Source.ByteLength,
		SpanID: response.EvidenceSpan.ID, SpanSourceID: response.EvidenceSpan.SourceID,
		SpanStartByte: response.EvidenceSpan.StartByte, SpanEndByte: response.EvidenceSpan.EndByte,
		QuoteSHA256: response.EvidenceSpan.QuoteSHA256, Events: events,
	}
}

func protectorTwinHistoryRecordSHA256(record privatepersonal.ProtectorTwinHistoryRecord) string {
	encoded, err := json.Marshal(record)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func sameProtectorTwinHistoryRecord(left, right privatepersonal.ProtectorTwinHistoryRecord) bool {
	return protectorTwinHistoryRecordSHA256(left) != "" && protectorTwinHistoryRecordSHA256(left) == protectorTwinHistoryRecordSHA256(right)
}

func validProtectorTwinPersistenceRequest(request protectorTwinHistoryPersistenceRequest) bool {
	if request.ExpectedStoreID == "" || len(request.ExpectedStoreID) > 128 || strings.TrimSpace(request.ExpectedStoreID) != request.ExpectedStoreID ||
		request.ExpectedRevision == nil || !canonicalProtectorTwinSHA256(request.ReviewedRecordSHA256) {
		return false
	}
	for _, character := range request.ExpectedStoreID {
		if character <= 0x20 || character == 0x7f {
			return false
		}
	}
	return true
}

func protectorTwinHistoryPathIdentity(w http.ResponseWriter, r *http.Request) (string, int, bool) {
	assertionID := r.PathValue("assertionID")
	versionText := r.PathValue("assertionVersion")
	if assertionID == "" || len(assertionID) > 128 || strings.TrimSpace(assertionID) != assertionID {
		writeError(w, http.StatusBadRequest, "choose one exact assertion ID")
		return "", 0, false
	}
	version, err := strconv.Atoi(versionText)
	if err != nil || version < 1 || strconv.Itoa(version) != versionText {
		writeError(w, http.StatusBadRequest, "choose one exact positive assertion version")
		return "", 0, false
	}
	return assertionID, version, true
}

func findProtectorTwinHistoryRecord(records []privatepersonal.ProtectorTwinHistoryRecord, assertionID string, version int) (privatepersonal.ProtectorTwinHistoryRecord, bool, bool) {
	var found privatepersonal.ProtectorTwinHistoryRecord
	matches := 0
	for _, record := range records {
		if record.AssertionID == assertionID && record.AssertionVersion == version {
			found = record
			matches++
		}
	}
	return found, matches == 1, matches > 1
}

func protectorTwinPersistedHistoryPayload(storeID string, revision uint64, record privatepersonal.ProtectorTwinHistoryRecord) protectorTwinPersistedHistoryResponse {
	return protectorTwinPersistedHistoryResponse{
		SchemaVersion: protectorTwinPersistedHistorySchemaVersion, StoreID: storeID, Revision: revision,
		Record: record, RecordSHA256: protectorTwinHistoryRecordSHA256(record),
		HistoryIntegrity: "stored_event_and_snapshot_digests_verified; integrity aid only",
		DataBoundary:     "synthetic_privatepersonal_candidate", Retention: "privatepersonal_candidate_unqualified",
		Recovery: "recovered_from_synthetic_privatepersonal_candidate", VaultQualification: "not_qualified",
		ErasureGuarantee: "not_securely_erased", RealDataImportAllowed: false, SourceTextIncluded: false,
		AssertionWordingIncluded: false, LiveModelGrantsIncluded: false, ProviderWritesEnabled: false,
	}
}

func writeProtectorTwinPersistenceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errProtectorTwinSyntheticSourceUnverified):
		writeError(w, http.StatusConflict, "the exact source and assertion are not verified synthetic fixtures; no history was persisted")
	case errors.Is(err, privatepersonal.ErrProtectorTwinHistoryLimit):
		writeError(w, http.StatusRequestEntityTooLarge, "the bounded synthetic Twin history store is full")
	case errors.Is(err, privatepersonal.ErrProtectorTwinHistoryConflict), errors.Is(err, privatepersonal.ErrStoreMismatch),
		errors.Is(err, privatepersonal.ErrProtectorTwinHistoryCorrupt):
		writeError(w, http.StatusConflict, "the exact synthetic Twin history is stale, corrupt, or bound to another store")
	default:
		writeError(w, http.StatusServiceUnavailable, "the synthetic Twin history store is unavailable")
	}
}
