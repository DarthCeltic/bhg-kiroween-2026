package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/dream"
)

var errDreamCycleUnavailable = errors.New("Dream proposal cycle is unavailable")

// ConfigureDreamCycle attaches one session-only or explicitly unqualified
// synthetic repository-backed cycle before the API handler starts serving.
// Configuring a repository does not qualify the protected store or enable real
// personal data, model authority, or provider writes.
func ConfigureDreamCycle(handler http.Handler, cycle *dream.Cycle) error {
	if cycle == nil {
		return errDreamCycleUnavailable
	}
	mode := cycle.PersistenceMode()
	if mode != dream.PersistenceSessionOnly && mode != dream.PersistencePrivatePersonal {
		return errDreamCycleUnavailable
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		return errors.New("Dream cycle requires a service-owned BHG API handler")
	}
	closeable.api.dreamCycleMu.Lock()
	defer closeable.api.dreamCycleMu.Unlock()
	if closeable.api.dreamCycle != nil || closeable.api.dreamUnavailable {
		return errors.New("BHG Dream cycle is already configured")
	}
	closeable.api.dreamCycle = cycle
	return nil
}

// ConfigureDreamUnavailable prevents the API from silently falling back to a
// volatile session cycle when service-store binding or recovery fails.
func ConfigureDreamUnavailable(handler http.Handler) error {
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		return errors.New("Dream availability requires a service-owned BHG API handler")
	}
	closeable.api.dreamCycleMu.Lock()
	defer closeable.api.dreamCycleMu.Unlock()
	if closeable.api.dreamCycle != nil || closeable.api.dreamUnavailable {
		return errors.New("BHG Dream cycle is already configured")
	}
	closeable.api.dreamUnavailable = true
	return nil
}

func (h *Handler) currentDreamCycle() *dream.Cycle {
	if h == nil {
		return nil
	}
	h.dreamCycleMu.RLock()
	cycle := h.dreamCycle
	unavailable := h.dreamUnavailable
	h.dreamCycleMu.RUnlock()
	if cycle != nil || unavailable {
		return cycle
	}
	h.dreamCycleMu.Lock()
	defer h.dreamCycleMu.Unlock()
	if h.dreamCycle == nil {
		if h.dreamUnavailable {
			return nil
		}
		h.dreamCycle = dream.NewCycle()
	}
	return h.dreamCycle
}

func dreamDataBoundary(cycle *dream.Cycle) string {
	if cycle == nil {
		return "unavailable"
	}
	switch cycle.PersistenceMode() {
	case dream.PersistenceSessionOnly:
		return "process_session_only"
	case dream.PersistencePrivatePersonal:
		return "privatepersonal_candidate_unqualified"
	default:
		return "unavailable"
	}
}
