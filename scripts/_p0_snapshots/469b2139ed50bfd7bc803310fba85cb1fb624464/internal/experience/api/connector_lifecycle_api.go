package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

type connectorLifecycleAPI struct {
	manager *connectors.Manager
	initErr error
}

type connectorConsentRequest struct {
	SyntheticOnlyConfirmed bool `json:"synthetic_only_confirmed"`
}

// registerConnectorLifecycleRoutes mounts the isolated synthetic connector
// surface behind the same owner-verified middleware as the existing protected
// event and wake routes. The common router calls this method once.
func (h *Handler) registerConnectorLifecycleRoutes(mux *http.ServeMux) {
	manager, err := h.syntheticConnectorManager()
	api := connectorLifecycleAPI{manager: manager, initErr: err}
	mux.HandleFunc("GET /api/v1/connectors/synthetic-mailbox", h.requireSensitiveAuthorizationFor(api.status))
	mux.HandleFunc("POST /api/v1/connectors/synthetic-mailbox/connect", h.requireSensitiveAuthorizationFor(api.connect))
	mux.HandleFunc("POST /api/v1/connectors/synthetic-mailbox/disconnect", h.requireSensitiveAuthorizationFor(api.disconnect))
	mux.HandleFunc("POST /api/v1/connectors/synthetic-mailbox/sync", h.requireSensitiveAuthorizationFor(api.sync))
	mux.HandleFunc("POST /api/v1/connectors/synthetic-mailbox/reference-sync", h.requireSensitiveAuthorizationFor(api.referenceSync))
}

func (h *Handler) syntheticConnectorManager() (*connectors.Manager, error) {
	if h == nil {
		return nil, connectors.ErrInvalidConnector
	}
	h.syntheticConnectorMu.Lock()
	defer h.syntheticConnectorMu.Unlock()
	if !h.syntheticConnectorSet {
		h.syntheticConnector, h.syntheticConnectorErr = connectors.NewSyntheticMailboxManager(h.wakes)
		h.syntheticConnectorSet = true
	}
	return h.syntheticConnector, h.syntheticConnectorErr
}

func (api connectorLifecycleAPI) status(w http.ResponseWriter, r *http.Request) {
	if !api.ready(w) {
		return
	}
	snapshot, err := api.manager.RefreshStatus(r.Context())
	if err != nil {
		writeConnectorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (api connectorLifecycleAPI) connect(w http.ResponseWriter, r *http.Request) {
	if !api.ready(w) {
		return
	}
	var request connectorConsentRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.SyntheticOnlyConfirmed {
		writeError(w, http.StatusBadRequest, "explicit synthetic-only confirmation is required; no account will be connected")
		return
	}
	snapshot, err := api.manager.Connect(r.Context())
	if err != nil {
		writeConnectorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (api connectorLifecycleAPI) disconnect(w http.ResponseWriter, r *http.Request) {
	if !api.ready(w) {
		return
	}
	snapshot, err := api.manager.Disconnect(r.Context())
	if err != nil {
		writeConnectorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (api connectorLifecycleAPI) sync(w http.ResponseWriter, r *http.Request) {
	if !api.ready(w) {
		return
	}
	var request connectorConsentRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.SyntheticOnlyConfirmed {
		writeError(w, http.StatusBadRequest, "explicit synthetic-only confirmation is required; no account will be read")
		return
	}
	receipt, err := api.manager.Sync(r.Context())
	if err != nil {
		writeConnectorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

func (api connectorLifecycleAPI) referenceSync(w http.ResponseWriter, r *http.Request) {
	if !api.ready(w) {
		return
	}
	var request connectorConsentRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.SyntheticOnlyConfirmed {
		writeError(w, http.StatusBadRequest, "explicit synthetic-only confirmation is required; no message content will be copied into the wake")
		return
	}
	receipt, err := api.manager.SyncReferenceOnly(r.Context())
	if err != nil {
		writeConnectorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

func (api connectorLifecycleAPI) ready(w http.ResponseWriter) bool {
	if api.initErr != nil || api.manager == nil {
		writeError(w, http.StatusServiceUnavailable, "the synthetic connector could not be initialized in this BHG session")
		return false
	}
	return true
}

func writeConnectorError(w http.ResponseWriter, err error) {
	status := http.StatusServiceUnavailable
	message := "the synthetic connector could not complete this request"
	switch {
	case errors.Is(err, connectors.ErrNotConnected):
		status = http.StatusConflict
		message = "connect the synthetic mailbox before requesting a sync"
	case errors.Is(err, connectors.ErrPermissionRequired):
		status = http.StatusConflict
		message = "connector permission is not active; review and reconnect the synthetic mailbox"
	case errors.Is(err, connectors.ErrPermissionExpired):
		status = http.StatusConflict
		message = "connector permission expired; reconnect before syncing"
	case errors.Is(err, connectors.ErrPermissionRevoked):
		status = http.StatusConflict
		message = "connector permission was revoked; reconnect before syncing"
	case errors.Is(err, connectors.ErrPermissionUnknown):
		status = http.StatusConflict
		message = "connector permission could not be confirmed; no event was imported"
	case errors.Is(err, connectors.ErrReplayConflict):
		status = http.StatusConflict
		message = "the provider replay changed an existing event; the cursor was not advanced"
	case errors.Is(err, connectors.ErrInvalidCursor):
		status = http.StatusConflict
		message = "the provider returned an invalid cursor; no new event was trusted"
	case errors.Is(err, connectors.ErrCursorHistoryLimit):
		status = http.StatusTooManyRequests
		message = "the session connector cursor history is full; reconnect the synthetic fixture before syncing again"
	case errors.Is(err, connectors.ErrSessionLimit):
		status = http.StatusTooManyRequests
		message = "the session connector event limit is reached; review existing events before syncing again"
	case errors.Is(err, connectors.ErrSyntheticCursor):
		status = http.StatusConflict
		message = "the synthetic connector cursor is unknown; disconnect and reconnect the demo fixture"
	case errors.Is(err, connectors.ErrSyntheticFetch):
		status = http.StatusBadGateway
		message = "the synthetic provider could not return an event page; no cursor advancement was recorded"
	case errors.Is(err, agentcontext.ErrInvalidEvent):
		status = http.StatusBadGateway
		message = "the provider returned event data outside BHG's accepted shape; no cursor advancement was recorded"
	case errors.Is(err, agentcontext.ErrEventConflict):
		status = http.StatusConflict
		message = "the connector event identity conflicts with existing session content; no cursor advancement was recorded"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		status = http.StatusRequestTimeout
		message = "the connector request was cancelled or expired; retry after checking connector status"
	}
	writeError(w, status, message)
}
