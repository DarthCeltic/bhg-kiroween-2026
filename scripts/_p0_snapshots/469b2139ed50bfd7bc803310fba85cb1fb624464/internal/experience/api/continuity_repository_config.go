package api

import (
	"errors"
	"net/http"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

// ConfigureContinuityRepository attaches the service-owned repository before
// the handler is exposed to a listener. Protected runtime composition must
// first qualify the backing store and derive its owner from service state.
func ConfigureContinuityRepository(handler http.Handler, repository agentcontext.ContinuityRepository) error {
	if repository == nil {
		return errors.New("a qualified service-owned Continuity repository is required")
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		return errors.New("Continuity repository requires a service-owned BHG API handler")
	}
	if closeable.api.continuityRepository != nil {
		return errors.New("BHG Continuity repository is already configured")
	}
	closeable.api.continuityRepository = repository
	return nil
}
