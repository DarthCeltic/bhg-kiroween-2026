package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

// HouseholdPlanRepositoryFactory creates an owner-bound repository from the
// current service-authenticated session. A configured synthetic fixture does
// not qualify real personal-data persistence or broker key custody.
type HouseholdPlanRepositoryFactory func(context.Context, ownerauth.OwnerSession) (agentcontext.HouseholdPlanRepository, error)

// ConfigureHouseholdPlanRepository attaches a typed repository factory before
// the service handler is exposed. The factory receives only an owner session
// resolved by the broker boundary; renderer identity fields are never used.
func ConfigureHouseholdPlanRepository(handler http.Handler, factory HouseholdPlanRepositoryFactory) error {
	if factory == nil {
		return errors.New("a service-owned household plan repository factory is required")
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		return errors.New("household plan repository requires a service-owned BHG API handler")
	}
	if closeable.api.householdPlanRepositoryFactory != nil {
		return errors.New("BHG household plan repository is already configured")
	}
	closeable.api.householdPlanRepositoryFactory = factory
	return nil
}
