package api

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const paperlessSyntheticPilotBasePath = "/api/v1/connectors/paperless-synthetic"

type paperlessSyntheticPilotAPI struct {
	mu         sync.Mutex
	wakes      *agentcontext.WakeCoordinator
	pilot      *connectors.PaperlessPilot
	initErr    error
	started    bool
	configured bool
}

// registerPaperlessSyntheticPilotRoutes mounts the isolated, owner-verified
// Paperless-shaped fixture API. The router should call this once per Handler.
// It creates no provider client and carries state only in this BHG process.
func (h *Handler) registerPaperlessSyntheticPilotRoutes(mux *http.ServeMux) {
	api := &paperlessSyntheticPilotAPI{}
	if h == nil {
		api.initErr = connectors.ErrInvalidConnector
	} else {
		api.wakes = h.wakes
		api.pilot, api.initErr = connectors.NewSyntheticPaperlessPilot(h.wakes)
		h.paperlessSyntheticPilot = api
	}
	mux.HandleFunc("GET "+paperlessSyntheticPilotBasePath, h.requireSensitiveAuthorizationFor(api.status))
	mux.HandleFunc("POST "+paperlessSyntheticPilotBasePath+"/connect", h.requireSensitiveAuthorizationFor(api.connect))
	mux.HandleFunc("POST "+paperlessSyntheticPilotBasePath+"/disconnect", h.requireSensitiveAuthorizationFor(api.disconnect))
	mux.HandleFunc("POST "+paperlessSyntheticPilotBasePath+"/sync-changes", h.requireSensitiveAuthorizationFor(api.syncChanges))
	mux.HandleFunc("GET "+paperlessSyntheticPilotBasePath+"/documents", h.requireSensitiveAuthorizationFor(api.documents))
	mux.HandleFunc("GET "+paperlessSyntheticPilotBasePath+"/documents/{documentID}/versions/{versionID}", h.requireSensitiveAuthorizationFor(api.preview))
	mux.HandleFunc("POST "+paperlessSyntheticPilotBasePath+"/imports", h.requireSensitiveAuthorizationFor(api.importSelection))
}

func (api *paperlessSyntheticPilotAPI) status(w http.ResponseWriter, _ *http.Request) {
	pilot, ok := api.ready(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, pilot.Snapshot())
}

func (api *paperlessSyntheticPilotAPI) connect(w http.ResponseWriter, r *http.Request) {
	pilot, ok := api.ready(w)
	if !ok {
		return
	}
	var request struct {
		SyntheticOnlyConfirmed bool `json:"synthetic_only_confirmed"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	snapshot, err := pilot.Connect(r.Context(), request.SyntheticOnlyConfirmed)
	if err != nil {
		writePaperlessPilotError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (api *paperlessSyntheticPilotAPI) disconnect(w http.ResponseWriter, r *http.Request) {
	pilot, ok := api.ready(w)
	if !ok {
		return
	}
	snapshot, err := pilot.Disconnect(r.Context())
	if err != nil {
		writePaperlessPilotError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (api *paperlessSyntheticPilotAPI) syncChanges(w http.ResponseWriter, r *http.Request) {
	pilot, ok := api.ready(w)
	if !ok {
		return
	}
	// The client chooses neither a document nor a version. The fixture owns its
	// exact synthetic page and checks active subscriptions before it reads it.
	var request struct{}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	receipt, err := pilot.SyncDocumentChanges(r.Context())
	if err != nil {
		writePaperlessPilotError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

func (api *paperlessSyntheticPilotAPI) documents(w http.ResponseWriter, r *http.Request) {
	pilot, ok := api.ready(w)
	if !ok {
		return
	}
	documents, err := pilot.ListDocuments(r.Context())
	if err != nil {
		writePaperlessPilotError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Documents []connectors.PaperlessDocumentSummary `json:"documents"`
	}{Documents: documents})
}

func (api *paperlessSyntheticPilotAPI) preview(w http.ResponseWriter, r *http.Request) {
	pilot, ok := api.ready(w)
	if !ok {
		return
	}
	preview, err := pilot.PreviewSelection(r.Context(), r.PathValue("documentID"), r.PathValue("versionID"))
	if err != nil {
		writePaperlessPilotError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (api *paperlessSyntheticPilotAPI) importSelection(w http.ResponseWriter, r *http.Request) {
	pilot, ok := api.ready(w)
	if !ok {
		return
	}
	var request connectors.PaperlessImportRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	receipt, err := pilot.ImportSelection(r.Context(), request)
	if err != nil {
		writePaperlessPilotError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

func (api *paperlessSyntheticPilotAPI) ready(w http.ResponseWriter) (*connectors.PaperlessPilot, bool) {
	if api == nil {
		writeError(w, http.StatusServiceUnavailable, "the synthetic Paperless fixture is unavailable in this BHG process session")
		return nil, false
	}
	api.mu.Lock()
	api.started = true
	pilot, err := api.pilot, api.initErr
	api.mu.Unlock()
	if err != nil || pilot == nil {
		writeError(w, http.StatusServiceUnavailable, "the synthetic Paperless fixture is unavailable in this BHG process session")
		return nil, false
	}
	return pilot, true
}

func (api *paperlessSyntheticPilotAPI) configureReferenceWakeRepository(repository connectors.ReferenceWakeStateRepository) error {
	if api == nil || repository == nil {
		return errors.New("synthetic Paperless checkpoint repository is required")
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if api.started {
		return errors.New("synthetic Paperless checkpoint repository must be configured before the API serves requests")
	}
	if api.configured {
		return errors.New("synthetic Paperless checkpoint repository is already configured")
	}
	pilot, err := connectors.NewSyntheticPaperlessPilotWithReferenceWakeRepository(api.wakes, repository)
	if err != nil {
		api.initErr = err
		return err
	}
	api.pilot = pilot
	api.initErr = nil
	api.configured = true
	return nil
}

func writePaperlessPilotError(w http.ResponseWriter, err error) {
	status := http.StatusServiceUnavailable
	message := "the synthetic Paperless fixture could not complete this request"
	switch {
	case errors.Is(err, connectors.ErrPaperlessSyntheticConfirmation):
		status = http.StatusBadRequest
		message = "confirm the synthetic Paperless fixture before continuing; no account or real document will be accessed"
	case errors.Is(err, connectors.ErrPaperlessInvalidSelection):
		status = http.StatusBadRequest
		message = "the selected synthetic document passage is invalid"
	case errors.Is(err, connectors.ErrPaperlessVersionNotFound):
		status = http.StatusNotFound
		message = "the selected synthetic document version was not found"
	case errors.Is(err, connectors.ErrPaperlessSelectionMismatch):
		status = http.StatusConflict
		message = "the synthetic document changed or the selected passage no longer matches; review the current version again"
	case errors.Is(err, connectors.ErrPaperlessPreviousVersionRequired):
		status = http.StatusConflict
		message = "import the synthetic V1 document before reviewing its V2 change"
	case errors.Is(err, connectors.ErrPaperlessImportConflict):
		status = http.StatusConflict
		message = "this synthetic document version was already imported with different reviewed passage data"
	case errors.Is(err, connectors.ErrPaperlessChangeNoSubscribers):
		status = http.StatusConflict
		message = "subscribe at least one agent to Snapshot comparison changed before checking; no document change event was created"
	case errors.Is(err, connectors.ErrPaperlessChangeMalformed):
		status = http.StatusBadRequest
		message = "the synthetic document change did not match the expected version and digest format"
	case errors.Is(err, connectors.ErrReplayConflict):
		status = http.StatusConflict
		message = "the synthetic document change replay conflicts with an earlier version digest; the cursor did not advance"
	case errors.Is(err, connectors.ErrNotConnected):
		status = http.StatusConflict
		message = "connect the synthetic Paperless fixture before reading documents"
	case errors.Is(err, connectors.ErrPermissionRequired), errors.Is(err, connectors.ErrPermissionExpired), errors.Is(err, connectors.ErrPermissionRevoked), errors.Is(err, connectors.ErrPermissionUnknown):
		status = http.StatusConflict
		message = "synthetic connector permission is not active; no document was read or imported"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		status = http.StatusRequestTimeout
		message = "the synthetic document request was cancelled or expired"
	}
	writeError(w, status, message)
}
