package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

// AcceptedPlanRepositoryFactory creates a repository bound to the current
// service-authenticated owner session. Renderer data never selects the owner.
type AcceptedPlanRepositoryFactory func(context.Context, ownerauth.OwnerSession) (agentcontext.AcceptedPlanRepository, error)

// ConfigureAcceptedPlanRepository attaches the typed accepted-plan repository
// before the service handler is exposed.
func ConfigureAcceptedPlanRepository(handler http.Handler, factory AcceptedPlanRepositoryFactory) error {
	if factory == nil {
		return errors.New("a service-owned accepted plan repository factory is required")
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		return errors.New("accepted plan repository requires a service-owned BHG API handler")
	}
	if closeable.api.acceptedPlanRepositoryFactory != nil {
		return errors.New("BHG accepted plan repository is already configured")
	}
	closeable.api.acceptedPlanRepositoryFactory = factory
	return nil
}
