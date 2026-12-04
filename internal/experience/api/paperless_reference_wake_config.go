package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
)

// ConfigurePaperlessReferenceWakeRepository binds the synthetic document
// pilot's digest-only cursor to a service-owned repository before the handler
// starts serving. It does not enable a real Paperless connector or qualify the
// backing store for personal data.
func ConfigurePaperlessReferenceWakeRepository(handler http.Handler, repository connectors.ReferenceWakeStateRepository) error {
	wrapped, ok := handler.(*closeableHandler)
	if !ok || wrapped.api == nil || wrapped.api.paperlessSyntheticPilot == nil || repository == nil {
		return errors.New("synthetic Paperless checkpoint requires a local BHG handler and service-owned repository")
	}
	return wrapped.api.paperlessSyntheticPilot.configureReferenceWakeRepository(repository)
}
