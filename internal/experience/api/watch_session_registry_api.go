package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	watchregistry "github.com/DarthCeltic/brain-housing-group/internal/watch"
)

var (
	errWatchEvidenceUnavailable = errors.New("the current BHG evidence store is unavailable")
	errWatchWakeUnavailable     = errors.New("the current BHG wake coordinator is unavailable")
)

type watchSessionSourceRequest struct {
	Label            string `json:"label,omitempty"`
	SourceID         string `json:"source_id"`
	ExpectedSHA256   string `json:"expected_sha256"`
	ExpectedRevision uint64 `json:"expected_revision,omitempty"`
}

type watchSessionStateRequest struct {
	ExpectedRevision uint64 `json:"expected_revision"`
	State            string `json:"state"`
}

type watchSessionRegistryResponse struct {
	Retention    string                     `json:"retention"`
	Watches      []watchSessionRegistryItem `json:"watches"`
	Watch        *watchSessionRegistryItem  `json:"watch,omitempty"`
	Created      bool                       `json:"created,omitempty"`
	VersionAdded bool                       `json:"version_added,omitempty"`
}

type watchSessionRegistryItem struct {
	watchregistry.SessionWatch
	WakeStatus      string `json:"wake_status"`
	QueuedWakeCount int    `json:"queued_wake_count"`
}

// registerWatchSessionRegistryRoutes exposes a metadata-only manual registry.
// Each selected source is re-read from the current evidence store and checked
// against its exact digest before the registry records it.
func (h *Handler) registerWatchSessionRegistryRoutes(mux *http.ServeMux) {
	registry := watchregistry.NewSessionRegistry()
	h.watchSessionRegistry = registry
	protected := func(next http.HandlerFunc) http.HandlerFunc {
		return h.requireSensitiveAuthorizationFor(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			next(w, r)
		})
	}
	mux.HandleFunc("GET /api/v1/watch/session-sources", protected(h.listWatchSessionSources(registry)))
	mux.HandleFunc("POST /api/v1/watch/session-sources", protected(h.registerWatchSessionSource(registry)))
	mux.HandleFunc("POST /api/v1/watch/session-sources/{watchID}/versions", protected(h.addWatchSessionSourceVersion(registry)))
	mux.HandleFunc("POST /api/v1/watch/session-sources/{watchID}/wake", protected(h.queueCurrentWatchWake(registry)))
	mux.HandleFunc("POST /api/v1/watch/session-sources/{watchID}/state", protected(h.setWatchSessionSourceState(registry)))
}

func (h *Handler) listWatchSessionSources(registry *watchregistry.SessionRegistry) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, watchSessionRegistryResponse{
			Retention: watchregistry.RetentionSessionOnly,
			Watches:   h.watchSessionRegistryItems(registry.List()),
		})
	}
}

func (h *Handler) registerWatchSessionSource(registry *watchregistry.SessionRegistry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request watchSessionSourceRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		snapshot, ok := h.watchSnapshotRef(w, request.SourceID, request.ExpectedSHA256)
		if !ok {
			return
		}
		entry, created, err := registry.Register(request.Label, snapshot)
		if err != nil {
			writeWatchSessionRegistryError(w, err)
			return
		}
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		item := h.watchSessionRegistryItem(entry)
		writeJSON(w, status, watchSessionRegistryResponse{
			Retention: watchregistry.RetentionSessionOnly,
			Watch:     &item,
			Created:   created,
		})
	}
}

func (h *Handler) addWatchSessionSourceVersion(registry *watchregistry.SessionRegistry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		consumer := h.watchOutboxConsumer()
		ownerID := ""
		if consumer != nil {
			var ownerErr error
			ownerID, ownerErr = h.watchOutboxOwnerID(r)
			if ownerErr != nil {
				writeWatchOutboxOwnerError(w, ownerErr)
				return
			}
		}
		var request watchSessionSourceRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		var releaseTransition func()
		if consumer != nil {
			var gateErr error
			releaseTransition, gateErr = consumer.BeginWatchTransition(ownerID, r.PathValue("watchID"))
			if gateErr != nil {
				writeWatchOutboxQueueError(w, gateErr)
				return
			}
			defer releaseTransition()
		}
		var capturedChange *outbox.WatchChange
		notify := h.queueWatchChange
		if consumer != nil {
			notify = func(entry watchregistry.SessionWatch, previous, current watchregistry.SourceVersion) error {
				change := outboxWatchChange(entry, previous, current)
				capturedChange = &change
				return nil
			}
		}
		entry, changed, queueErr, err := registry.AddVersionWithLoaderAndNotify(
			r.PathValue("watchID"), request.ExpectedRevision, request.SourceID, request.ExpectedSHA256,
			func() (watchregistry.SnapshotRef, error) {
				return h.readWatchSnapshotRef(request.SourceID)
			},
			notify,
		)
		if err != nil {
			switch {
			case errors.Is(err, errWatchEvidenceUnavailable):
				writeError(w, http.StatusServiceUnavailable, "the current BHG evidence store is unavailable; no Watch source was recorded")
				return
			case errors.Is(err, evidence.ErrNotFound):
				writeStoreError(w, err)
				return
			case errors.Is(err, watchregistry.ErrSnapshotMismatch):
				writeError(w, http.StatusPreconditionFailed, "the imported snapshot digest changed; refresh the source list before recording it")
				return
			}
			writeWatchSessionRegistryError(w, err)
			return
		}
		if queueErr != nil {
			writeError(w, http.StatusServiceUnavailable, "the exact changed snapshot was recorded, but its wake could not be queued; retry the Watch change notification")
			return
		}
		if capturedChange != nil {
			if _, queueErr := consumer.QueueWatchChange(r.Context(), ownerID, *capturedChange); queueErr != nil {
				writeWatchOutboxQueueError(w, queueErr)
				return
			}
		}
		item := h.watchSessionRegistryItem(entry)
		writeJSON(w, http.StatusOK, watchSessionRegistryResponse{
			Retention:    watchregistry.RetentionSessionOnly,
			Watch:        &item,
			VersionAdded: changed,
		})
	}
}

func (h *Handler) setWatchSessionSourceState(registry *watchregistry.SessionRegistry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.watchStateMu.Lock()
		defer h.watchStateMu.Unlock()
		consumer := h.watchOutboxConsumer()
		ownerID := ""
		if consumer != nil {
			var ownerErr error
			ownerID, ownerErr = h.watchOutboxOwnerID(r)
			if ownerErr != nil {
				writeWatchOutboxOwnerError(w, ownerErr)
				return
			}
		}
		var request watchSessionStateRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		gateWasBlocked := false
		gatePrepared := false
		if consumer != nil && request.State != watchregistry.StateActive {
			var gateErr error
			gateWasBlocked, gateErr = consumer.BlockWatchTransitions(r.Context(), ownerID, r.PathValue("watchID"))
			if gateErr != nil {
				writeError(w, http.StatusServiceUnavailable, "Watch state could not safely drain its in-flight local wake operation; retry the state change")
				return
			}
			gatePrepared = true
		}
		entry, err := registry.SetState(r.PathValue("watchID"), request.ExpectedRevision, request.State)
		if err != nil {
			if gatePrepared {
				consumer.RestoreWatchTransitions(ownerID, r.PathValue("watchID"), gateWasBlocked)
			}
			writeWatchSessionRegistryError(w, err)
			return
		}
		if consumer != nil {
			if err := consumer.ConfirmWatchState(ownerID, entry.ID, string(entry.State)); err != nil {
				writeError(w, http.StatusServiceUnavailable, "Watch state changed, but its local intake gate could not be confirmed; close BHG to invalidate the session")
				return
			}
		}
		if entry.State == watchregistry.StatePaused || entry.State == watchregistry.StateRevoked {
			if consumer != nil {
				if err := consumer.RevokeWatchWakeGrants(ownerID, entry.ID); err != nil {
					writeError(w, http.StatusServiceUnavailable, "Watch intake is stopped, but its pending wake authority could not be revoked; retry or close BHG to invalidate the session")
					return
				}
			}
			if err := h.cancelWatchChangedWakes(entry); err != nil {
				writeError(w, http.StatusServiceUnavailable, "Watch intake is stopped, but an earlier queued wake could not be cancelled; inspect the Events & Agents queue")
				return
			}
		}
		item := h.watchSessionRegistryItem(entry)
		writeJSON(w, http.StatusOK, watchSessionRegistryResponse{
			Retention: watchregistry.RetentionSessionOnly,
			Watch:     &item,
		})
	}
}

func (h *Handler) queueCurrentWatchWake(registry *watchregistry.SessionRegistry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		consumer := h.watchOutboxConsumer()
		ownerID := ""
		if consumer != nil {
			var ownerErr error
			ownerID, ownerErr = h.watchOutboxOwnerID(r)
			if ownerErr != nil {
				writeWatchOutboxOwnerError(w, ownerErr)
				return
			}
		}
		var releaseTransition func()
		if consumer != nil {
			var gateErr error
			releaseTransition, gateErr = consumer.BeginWatchTransition(ownerID, r.PathValue("watchID"))
			if gateErr != nil {
				writeWatchOutboxQueueError(w, gateErr)
				return
			}
			defer releaseTransition()
		}
		var capturedChange *outbox.WatchChange
		notify := h.queueWatchChange
		if consumer != nil {
			notify = func(entry watchregistry.SessionWatch, previous, current watchregistry.SourceVersion) error {
				change := outboxWatchChange(entry, previous, current)
				capturedChange = &change
				return nil
			}
		}
		entry, queueErr, err := registry.NotifyCurrentChanged(r.PathValue("watchID"), notify)
		if err != nil {
			writeWatchSessionRegistryError(w, err)
			return
		}
		if queueErr != nil {
			writeError(w, http.StatusServiceUnavailable, "the exact Watch change could not be queued; retry after the local wake coordinator is available")
			return
		}
		if capturedChange != nil {
			if _, queueErr := consumer.QueueWatchChange(r.Context(), ownerID, *capturedChange); queueErr != nil {
				writeWatchOutboxQueueError(w, queueErr)
				return
			}
		}
		item := h.watchSessionRegistryItem(entry)
		writeJSON(w, http.StatusOK, watchSessionRegistryResponse{
			Retention: watchregistry.RetentionSessionOnly,
			Watch:     &item,
		})
	}
}

func outboxWatchChange(entry watchregistry.SessionWatch, previous, current watchregistry.SourceVersion) outbox.WatchChange {
	return outbox.WatchChange{
		WatchID: entry.ID, BaselineVersionID: previous.VersionID, BaselineSourceID: previous.SourceID, BaselineSHA256: previous.SHA256,
		CurrentVersionID: current.VersionID, CurrentSourceID: current.SourceID, CurrentSHA256: current.SHA256,
	}
}

func writeWatchOutboxOwnerError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrWatchOutboxConsumerUnavailable) {
		writeError(w, http.StatusServiceUnavailable, "the local reference-only Watch wake consumer is unavailable")
		return
	}
	writeError(w, http.StatusConflict, "a live service-owned owner session is required for Watch wake grants")
}

func writeWatchOutboxQueueError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errWatchTransitionBlocked), errors.Is(err, authority.ErrWatchWakeGrantOwnerMismatch), errors.Is(err, outbox.ErrEventConflict), errors.Is(err, outbox.ErrGrantExpired), errors.Is(err, outbox.ErrGrantRevoked):
		writeError(w, http.StatusConflict, "the exact Watch event is bound to changed or inactive wake authority; refresh the Watch entry")
	case errors.Is(err, outbox.ErrInvalidEvent):
		writeError(w, http.StatusBadRequest, "the exact Watch source and version references are invalid")
	default:
		writeError(w, http.StatusServiceUnavailable, "the exact Watch change was recorded, but its local outbox wake could not be confirmed; retry the Watch change notification")
	}
}

func (h *Handler) queueWatchChange(entry watchregistry.SessionWatch, previous, current watchregistry.SourceVersion) error {
	if h.wakes == nil {
		return errWatchWakeUnavailable
	}
	_, err := h.wakes.ReceiveWatchSourceChanged(watchChangeInput(entry, previous, current))
	if errors.Is(err, agentcontext.ErrNoWakeSubscribers) {
		return nil
	}
	return err
}

func watchChangeInput(entry watchregistry.SessionWatch, previous, current watchregistry.SourceVersion) agentcontext.WatchSourceChangedInput {
	return agentcontext.WatchSourceChangedInput{
		WatchID: entry.ID, BaselineVersionID: previous.VersionID, BaselineSourceID: previous.SourceID, BaselineSHA256: previous.SHA256,
		CurrentVersionID: current.VersionID, CurrentSourceID: current.SourceID, CurrentSHA256: current.SHA256,
	}
}

func (h *Handler) watchSessionRegistryItems(entries []watchregistry.SessionWatch) []watchSessionRegistryItem {
	items := make([]watchSessionRegistryItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, h.watchSessionRegistryItem(entry))
	}
	return items
}

func (h *Handler) watchSessionRegistryItem(entry watchregistry.SessionWatch) watchSessionRegistryItem {
	status, queued := h.watchWakeStatus(entry)
	return watchSessionRegistryItem{SessionWatch: entry, WakeStatus: status, QueuedWakeCount: queued}
}

func (h *Handler) watchWakeStatus(entry watchregistry.SessionWatch) (string, int) {
	if len(entry.Versions) < 2 {
		return "not_applicable", 0
	}
	currentChanged := entry.LastClassification == watchregistry.ClassificationChanged && entry.Versions[len(entry.Versions)-2].SHA256 != entry.Versions[len(entry.Versions)-1].SHA256
	changed := make([]agentcontext.WatchSourceChangedInput, 0, len(entry.Versions)-1)
	for index := 1; index < len(entry.Versions); index++ {
		previous, current := entry.Versions[index-1], entry.Versions[index]
		if previous.SHA256 != current.SHA256 {
			changed = append(changed, watchChangeInput(entry, previous, current))
		}
	}
	if len(changed) == 0 {
		return "not_applicable", 0
	}
	if h.wakes == nil {
		if entry.State == watchregistry.StatePaused || entry.State == watchregistry.StateRevoked {
			return string(entry.State), 0
		}
		return "unavailable", 0
	}
	queued := 0
	currentEvent := false
	anyEvent := false
	for _, input := range changed {
		receipt, found, err := h.wakes.FindWatchSourceChanged(input)
		if err != nil {
			return "unavailable", queued
		}
		if !found {
			continue
		}
		anyEvent = true
		if input.CurrentVersionID == entry.Versions[len(entry.Versions)-1].VersionID {
			currentEvent = true
		}
		for _, wake := range receipt.WakeRequests {
			if wake.State == agentcontext.WakeStateQueued && wake.SessionState == agentcontext.WakeSessionInitialized {
				queued++
			}
		}
	}
	if queued > 0 {
		if entry.State == watchregistry.StatePaused || entry.State == watchregistry.StateRevoked {
			return string(entry.State) + "_wake_pending_cancellation", queued
		}
		return "queued", queued
	}
	if entry.State == watchregistry.StatePaused || entry.State == watchregistry.StateRevoked {
		return string(entry.State), 0
	}
	if !currentChanged {
		if anyEvent {
			return "cancelled", 0
		}
		return "not_applicable", 0
	}
	if currentEvent {
		return "cancelled", 0
	}
	preview, err := h.wakes.PreviewRecipients(agentcontext.EventKindWatchSourceChanged)
	if err != nil {
		return "unavailable", 0
	}
	for _, profile := range preview.Profiles {
		if profile.WillMatch {
			return "pending_retry", 0
		}
	}
	return "no_subscribers", 0
}

func (h *Handler) cancelWatchChangedWakes(entry watchregistry.SessionWatch) error {
	if h.wakes == nil {
		return nil
	}
	for index := 1; index < len(entry.Versions); index++ {
		previous, current := entry.Versions[index-1], entry.Versions[index]
		if previous.SHA256 == current.SHA256 {
			continue
		}
		receipt, found, err := h.wakes.FindWatchSourceChanged(watchChangeInput(entry, previous, current))
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		for _, wake := range receipt.WakeRequests {
			if wake.State != agentcontext.WakeStateQueued || wake.SessionState != agentcontext.WakeSessionInitialized {
				continue
			}
			if _, err := h.wakes.CancelWakeRequest(wake.ID); err != nil && !errors.Is(err, agentcontext.ErrWakeNotQueued) {
				return err
			}
		}
	}
	return nil
}

func (h *Handler) watchSnapshotRef(w http.ResponseWriter, sourceID, expectedSHA256 string) (watchregistry.SnapshotRef, bool) {
	if sourceID == "" || expectedSHA256 == "" {
		writeError(w, http.StatusBadRequest, "select an imported snapshot and confirm its exact digest")
		return watchregistry.SnapshotRef{}, false
	}
	snapshot, err := h.readWatchSnapshotRef(sourceID)
	if err != nil {
		if errors.Is(err, errWatchEvidenceUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "the current BHG evidence store is unavailable; no Watch source was recorded")
		} else {
			writeStoreError(w, err)
		}
		return watchregistry.SnapshotRef{}, false
	}
	if snapshot.SHA256 != expectedSHA256 {
		writeError(w, http.StatusPreconditionFailed, "the imported snapshot digest changed; refresh the source list before recording it")
		return watchregistry.SnapshotRef{}, false
	}
	return snapshot, true
}

func (h *Handler) readWatchSnapshotRef(sourceID string) (watchregistry.SnapshotRef, error) {
	if h.evidence == nil {
		return watchregistry.SnapshotRef{}, errWatchEvidenceUnavailable
	}
	detail, err := h.evidence.Detail(sourceID)
	if err != nil {
		return watchregistry.SnapshotRef{}, err
	}
	return watchregistry.SnapshotRef{
		SourceID: detail.Source.ID, SHA256: detail.Source.SHA256,
		Filename: detail.Source.Filename, ByteLength: detail.Source.ByteLength,
		ImportedAt: detail.Source.CreatedAt,
	}, nil
}

func writeWatchSessionRegistryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, watchregistry.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "the Watch session request is invalid; check the label, source digest, and current revision")
	case errors.Is(err, watchregistry.ErrNotFound):
		writeError(w, http.StatusNotFound, "the Watch session record was not found")
	case errors.Is(err, watchregistry.ErrRevisionConflict):
		writeError(w, http.StatusConflict, "the Watch session changed; refresh it and review the current revision before retrying")
	case errors.Is(err, watchregistry.ErrSourceConflict), errors.Is(err, watchregistry.ErrStateConflict):
		writeError(w, http.StatusConflict, "the Watch session no longer accepts this source or state change")
	case errors.Is(err, watchregistry.ErrSnapshotMismatch):
		writeError(w, http.StatusPreconditionFailed, "the imported snapshot digest changed; refresh the source list before recording it")
	case errors.Is(err, watchregistry.ErrNoChangedVersion):
		writeError(w, http.StatusConflict, "there is no current exact-digest change to queue; refresh the Watch entry")
	case errors.Is(err, watchregistry.ErrRegistryFull), errors.Is(err, watchregistry.ErrVersionFull):
		writeError(w, http.StatusInsufficientStorage, "the in-session Watch limit was reached; remove no evidence and use a fresh BHG session after reviewing what will not carry over")
	default:
		writeError(w, http.StatusServiceUnavailable, "the Watch session registry is unavailable")
	}
}
