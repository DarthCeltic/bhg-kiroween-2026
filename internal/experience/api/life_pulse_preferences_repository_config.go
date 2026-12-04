package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

// LifePulsePreferencesRepositoryFactory creates a preferences repository for
// the service-authenticated owner. Renderer input never selects the owner.
type LifePulsePreferencesRepositoryFactory func(context.Context, ownerauth.OwnerSession) (agentcontext.LifePulsePreferencesRepository, error)

// ConfigureLifePulsePreferencesRepository attaches the typed preferences
// repository before the service handler is exposed.
func ConfigureLifePulsePreferencesRepository(handler http.Handler, factory LifePulsePreferencesRepositoryFactory) error {
	if factory == nil {
		return errors.New("a service-owned Life Pulse preferences repository factory is required")
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		return errors.New("Life Pulse preferences require a service-owned BHG API handler")
	}
	if closeable.api.lifePulsePreferencesRepositoryFactory != nil {
		return errors.New("BHG Life Pulse preferences repository is already configured")
	}
	closeable.api.lifePulsePreferencesRepositoryFactory = factory
	return nil
}
