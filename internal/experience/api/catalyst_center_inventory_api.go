package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

var ErrCatalystCenterInventoryRouteUnavailable = errors.New("Catalyst Center inventory route is unavailable")

type catalystCenterInventoryReadRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// ConfigureCatalystCenterInventoryReader attaches the execution-plane reader
// to an already registered local API. The route remains behind the standard
// owner-verification middleware.
func ConfigureCatalystCenterInventoryReader(candidate http.Handler, reader execution.CatalystCenterInventoryReader) error {
	handler, ok := candidate.(*closeableHandler)
	if !ok || handler == nil || handler.api == nil || handler.Handler == nil || reader == nil {
		return ErrCatalystCenterInventoryRouteUnavailable
	}
	handler.api.catalystInventory = reader
	return nil
}

func (h *Handler) readCatalystCenterInventory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.catalystInventory == nil {
		writeError(w, http.StatusServiceUnavailable, "the BHG Catalyst Center execution adapter is unavailable")
		return
	}
	var body catalystCenterInventoryReadRequest
	if !decodeStrictJSON(w, r, &body) {
		return
	}
	if len(body.Username) == 0 || len(body.Username) > 256 || len(body.Password) == 0 || len(body.Password) > 256 ||
		strings.ContainsAny(body.Username, "\r\n\x00") || strings.ContainsAny(body.Password, "\r\n\x00") {
		writeError(w, http.StatusBadRequest, "the Catalyst Center credentials are invalid")
		return
	}
	result, err := h.catalystInventory.Read(r.Context(), body.Username, body.Password)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrCatalystCenterInventoryCredentials):
			writeError(w, http.StatusUnauthorized, "Cisco Catalyst Center authentication was refused")
		case errors.Is(err, execution.ErrCatalystCenterInventoryResult):
			writeError(w, http.StatusBadGateway, "Cisco Catalyst Center returned an unsupported bounded inventory response")
		case errors.Is(err, execution.ErrCatalystCenterAuthTLS):
			writeError(w, http.StatusBadGateway, "BHG could not verify Cisco's TLS certificate before authentication; no credentials or inventory request were sent")
		case errors.Is(err, execution.ErrCatalystCenterInventoryTLS):
			writeError(w, http.StatusBadGateway, "BHG could not verify TLS for the inventory read. Cisco authentication already succeeded and received the credentials; the inventory request was not sent over the unverified connection")
		default:
			writeError(w, http.StatusBadGateway, "the BHG read-only Catalyst Center request could not be completed")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
