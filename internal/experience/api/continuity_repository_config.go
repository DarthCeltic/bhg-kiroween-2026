package api

import (
	"errors"
	"net/http"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

// ConfigureContinuityRepository attaches the service-owned synthetic-only
// candidate repository before the handler is exposed to a listener. This does
// not qualify the store for personal data; protected runtime composition must
// bind access to service-owned owner state before attaching it.
func ConfigureContinuityRepository(handler http.Handler, repository agentcontext.ContinuityRepository) error {
	if repository == nil {
		return errors.New("a service-owned synthetic Continuity repository is required")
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
