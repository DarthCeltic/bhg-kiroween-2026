package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/watch"
)

var (
	errWatchRepositoryPersistenceUnqualified = errors.New("Watch repository persistence is not qualified")
	errWatchRepositoryImpactUnavailable      = errors.New("Watch source impact reader is unavailable")
)

// WatchRepositoryPersistenceQualifier is supplied by the product persistence
// composition. It must verify the exact injected registry and report true only
// after its repository has passed the selected F13 qualification; there is
// deliberately no in-memory fallback in this API.
type WatchRepositoryPersistenceQualifier interface {
	WatchRepositoryPersistenceQualified(context.Context, *watch.RepositoryRegistry) (bool, error)
}

// WatchRepositoryImpactReader returns the exact, bounded, reference-only F20
// impact snapshot for the supplied immutable source pair. Implementations must
// not return source bodies, filenames, contacts, or excerpts.
type WatchRepositoryImpactReader interface {
	ReadWatchImpactReferences(context.Context, watch.SnapshotRef, watch.SnapshotRef) (watch.SourceImpactReferences, error)
}

type watchRepositoryRegisterRequest struct {
	Label          string `json:"label"`
	SourceID       string `json:"source_id"`
	ExpectedSHA256 string `json:"expected_sha256"`
}

type watchRepositoryClassifyRequest struct {
	ExpectedRevision uint64 `json:"expected_revision"`
	SourceID         string `json:"source_id"`
	ExpectedSHA256   string `json:"expected_sha256"`
}

type watchRepositoryStateRequest struct {
	ExpectedRevision uint64 `json:"expected_revision"`
	State            string `json:"state"`
}

type watchRepositoryRegistryResponse struct {
	Retention             string                  `json:"retention"`
	SourceTextIncluded    bool                    `json:"source_text_included"`
	ProviderWritesEnabled bool                    `json:"provider_writes_enabled"`
	Watches               []watch.RepositoryWatch `json:"watches,omitempty"`
	Watch                 *watch.RepositoryWatch  `json:"watch,omitempty"`
	Created               bool                    `json:"created,omitempty"`
	VersionAdded          bool                    `json:"version_added,omitempty"`
}

// This read-only status names the exact retained source and the two missing
// RunOnce dependencies. It does not inspect source bytes, verify a grant, or
// turn the registry into a scheduler. Product composition has neither a
// qualified exact-source reader nor a service-owned source-read verifier.
type watchRepositoryRunOnceReadinessResponse struct {
	WatchID               string `json:"watch_id"`
	Revision              uint64 `json:"revision"`
	WatchState            string `json:"watch_state"`
	SourceID              string `json:"source_id"`
	SourceSHA256          string `json:"source_sha256"`
	SourceByteLength      int    `json:"source_byte_length"`
	SourceStatus          string `json:"source_status"`
	GrantStatus           string `json:"grant_status"`
	GrantScope            string `json:"grant_scope"`
	GrantPurpose          string `json:"grant_purpose"`
	RunOnceEnabled        bool   `json:"run_once_enabled"`
	ReadOnly              bool   `json:"read_only"`
	SourceTextIncluded    bool   `json:"source_text_included"`
	WakeQueued            bool   `json:"wake_queued"`
	ProviderWritesEnabled bool   `json:"provider_writes_enabled"`
}

// registerWatchRepositoryRegistryRoutes mounts the repository-backed F19
// subhandler on a caller-owned mux. Production composition must pass the
// qualified F13 repository and its qualification reader; this method never
// constructs process-local registry state. Tests may inject synthetic
// repositories to verify behavior, which remains explicitly unqualified by
// each returned Watch record's retention label.
func (h *Handler) registerWatchRepositoryRegistryRoutes(
	mux *http.ServeMux,
	registry *watch.RepositoryRegistry,
	qualifier WatchRepositoryPersistenceQualifier,
	impactReader WatchRepositoryImpactReader,
) {
	protected := func(next http.HandlerFunc) http.HandlerFunc {
		return h.requireSensitiveAuthorizationFor(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if !h.requireQualifiedWatchRepository(w, r, registry, qualifier) {
				return
			}
			next(w, r)
		})
	}
	mux.HandleFunc("GET /api/v1/watch/repository-registry", protected(h.listWatchRepository(registry)))
	mux.HandleFunc("GET /api/v1/watch/repository-registry/{watchID}/run-once-readiness", protected(h.readWatchRepositoryRunOnceReadiness(registry)))
	mux.HandleFunc("POST /api/v1/watch/repository-registry", protected(h.registerWatchRepository(registry)))
	mux.HandleFunc("POST /api/v1/watch/repository-registry/{watchID}/classify", protected(h.classifyWatchRepository(registry, impactReader)))
	mux.HandleFunc("POST /api/v1/watch/repository-registry/{watchID}/state", protected(h.setWatchRepositoryState(registry)))
}

func (h *Handler) readWatchRepositoryRunOnceReadiness(registry *watch.RepositoryRegistry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		entry, err := registry.Get(r.Context(), r.PathValue("watchID"))
		if err != nil {
			writeWatchRepositoryRegistryError(w, err)
			return
		}
		if len(entry.Versions) == 0 {
			writeWatchRepositoryRegistryError(w, watch.ErrMalformedCheckpoint)
			return
		}
		current := entry.Versions[len(entry.Versions)-1]
		writeJSON(w, http.StatusOK, watchRepositoryRunOnceReadinessResponse{
			WatchID: entry.ID, Revision: entry.Revision, WatchState: entry.State,
			SourceID: current.SourceID, SourceSHA256: current.SHA256, SourceByteLength: current.ByteLength,
			SourceStatus: "durable_exact_source_unverified", GrantStatus: "service_grant_verifier_unavailable",
			GrantScope: watch.RunOnceSourceReadScope, GrantPurpose: watch.RunOncePurpose,
			RunOnceEnabled: false, ReadOnly: true, SourceTextIncluded: false, WakeQueued: false, ProviderWritesEnabled: false,
		})
	}
}

func (h *Handler) requireQualifiedWatchRepository(
	w http.ResponseWriter,
	r *http.Request,
	registry *watch.RepositoryRegistry,
	qualifier WatchRepositoryPersistenceQualifier,
) bool {
	if registry == nil || qualifier == nil {
		writeWatchRepositoryRegistryError(w, errWatchRepositoryPersistenceUnqualified)
		return false
	}
	qualified, err := qualifier.WatchRepositoryPersistenceQualified(r.Context(), registry)
	if err != nil || !qualified {
		writeWatchRepositoryRegistryError(w, errWatchRepositoryPersistenceUnqualified)
		return false
	}
	return true
}

func (h *Handler) listWatchRepository(registry *watch.RepositoryRegistry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		entries, err := registry.List(r.Context())
		if err != nil {
			writeWatchRepositoryRegistryError(w, err)
			return
		}
		writeWatchRepositoryRegistry(w, http.StatusOK, watchRepositoryRegistryResponse{Watches: entries})
	}
}

func (h *Handler) registerWatchRepository(registry *watch.RepositoryRegistry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request watchRepositoryRegisterRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if request.SourceID == "" || request.ExpectedSHA256 == "" {
			writeError(w, http.StatusBadRequest, "select an imported snapshot and confirm its exact digest")
			return
		}
		snapshot, err := h.readWatchSnapshotRef(request.SourceID)
		if err != nil {
			writeWatchRepositorySourceError(w, err)
			return
		}
		if snapshot.SHA256 != request.ExpectedSHA256 {
			writeError(w, http.StatusPreconditionFailed, "the imported snapshot digest changed; refresh the source list before recording it")
			return
		}
		entry, created, err := registry.Register(r.Context(), request.Label, snapshot)
		if err != nil {
			writeWatchRepositoryRegistryError(w, err)
			return
		}
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		writeWatchRepositoryRegistry(w, status, watchRepositoryRegistryResponse{Watch: &entry, Created: created})
	}
}

func (h *Handler) classifyWatchRepository(registry *watch.RepositoryRegistry, impactReader WatchRepositoryImpactReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request watchRepositoryClassifyRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if request.ExpectedRevision == 0 || request.SourceID == "" || request.ExpectedSHA256 == "" {
			writeWatchRepositoryRegistryError(w, watch.ErrInvalidRequest)
			return
		}
		// Registry replay is idempotent before its loader callback runs. Re-read
		// the selected source on every owner-triggered request so an exact prior
		// version cannot be claimed after the process-local source disappears.
		current, err := h.readWatchSnapshotRef(request.SourceID)
		if err != nil {
			writeWatchRepositorySourceError(w, err)
			return
		}
		if current.SHA256 != request.ExpectedSHA256 {
			writeError(w, http.StatusPreconditionFailed, "the imported snapshot digest changed; refresh the source list before recording it")
			return
		}
		entry, added, err := registry.ClassifySourceWithImpactReader(
			r.Context(), r.PathValue("watchID"), request.ExpectedRevision, request.SourceID, request.ExpectedSHA256,
			func() (watch.SnapshotRef, error) {
				return h.readWatchSnapshotRef(request.SourceID)
			},
			func(baseline, comparison watch.SnapshotRef) (watch.SourceImpactReferences, error) {
				if impactReader == nil {
					return watch.SourceImpactReferences{}, errWatchRepositoryImpactUnavailable
				}
				impact, readErr := impactReader.ReadWatchImpactReferences(r.Context(), baseline, comparison)
				if readErr != nil {
					return watch.SourceImpactReferences{}, readErr
				}
				return impact, nil
			},
		)
		if err != nil {
			writeWatchRepositoryRegistryError(w, err)
			return
		}
		writeWatchRepositoryRegistry(w, http.StatusOK, watchRepositoryRegistryResponse{Watch: &entry, VersionAdded: added})
	}
}

func (h *Handler) setWatchRepositoryState(registry *watch.RepositoryRegistry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request watchRepositoryStateRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		entry, err := registry.SetState(r.Context(), r.PathValue("watchID"), request.ExpectedRevision, request.State)
		if err != nil {
			writeWatchRepositoryRegistryError(w, err)
			return
		}
		writeWatchRepositoryRegistry(w, http.StatusOK, watchRepositoryRegistryResponse{Watch: &entry})
	}
}

func writeWatchRepositoryRegistry(w http.ResponseWriter, status int, response watchRepositoryRegistryResponse) {
	response.Retention = watch.RegistryRetentionLabel
	response.SourceTextIncluded = false
	response.ProviderWritesEnabled = false
	writeJSON(w, status, response)
}

func writeWatchRepositorySourceError(w http.ResponseWriter, err error) {
	if errors.Is(err, errWatchEvidenceUnavailable) {
		writeError(w, http.StatusServiceUnavailable, "the current BHG evidence store is unavailable; no Watch source was recorded")
		return
	}
	writeStoreError(w, err)
}

func writeWatchRepositoryRegistryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errWatchRepositoryPersistenceUnqualified):
		writeError(w, http.StatusServiceUnavailable, "Watch repository persistence has not passed its required qualification; no Watch data was read or changed")
	case errors.Is(err, errWatchRepositoryImpactUnavailable):
		writeError(w, http.StatusServiceUnavailable, "the exact F20 source-impact reader is unavailable; the changed Watch version was not recorded")
	case errors.Is(err, watch.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "the Watch repository request is invalid; check the label, exact source digest, and current revision")
	case errors.Is(err, watch.ErrNotFound):
		writeError(w, http.StatusNotFound, "the Watch repository record was not found")
	case errors.Is(err, watch.ErrRevisionConflict), errors.Is(err, watch.ErrSourceConflict), errors.Is(err, watch.ErrStateConflict), errors.Is(err, watch.ErrInvalidImpactReferences):
		writeError(w, http.StatusConflict, "the Watch record or exact impact references changed; refresh and review the current source pair")
	case errors.Is(err, watch.ErrSnapshotMismatch):
		writeError(w, http.StatusPreconditionFailed, "the imported snapshot digest changed; refresh the source list before recording it")
	case errors.Is(err, watch.ErrImpactReferencesNeeded):
		writeError(w, http.StatusServiceUnavailable, "a complete exact F20 impact read is required before recording this changed source")
	case errors.Is(err, watch.ErrRegistryFull), errors.Is(err, watch.ErrVersionFull):
		writeError(w, http.StatusInsufficientStorage, "the bounded Watch repository limit was reached; review the current records before retrying")
	case errors.Is(err, watch.ErrMalformedCheckpoint):
		writeError(w, http.StatusConflict, "retained Watch state failed integrity validation; no empty replacement was created")
	default:
		writeError(w, http.StatusServiceUnavailable, "the qualified Watch repository is unavailable; no Watch change was confirmed")
	}
}
