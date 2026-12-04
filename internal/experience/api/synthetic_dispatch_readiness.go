//go:build bhg_synthetic_integration

package api

import (
	"sync"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

var syntheticDispatchReadinessFixtures = struct {
	sync.RWMutex
	byHandler map[*Handler]execution.DispatchReadiness
}{byHandler: make(map[*Handler]execution.DispatchReadiness)}

// setSyntheticDispatchReadinessForTest installs an in-memory fixture for one
// handler instance in the explicitly tagged integration-test build. It has no
// HTTP, environment, or persisted configuration surface.
func setSyntheticDispatchReadinessForTest(handler *Handler, readiness execution.DispatchReadiness) {
	if handler == nil {
		return
	}
	syntheticDispatchReadinessFixtures.Lock()
	syntheticDispatchReadinessFixtures.byHandler[handler] = readiness
	syntheticDispatchReadinessFixtures.Unlock()
}

func clearSyntheticDispatchReadinessForTest(handler *Handler) {
	if handler == nil {
		return
	}
	syntheticDispatchReadinessFixtures.Lock()
	delete(syntheticDispatchReadinessFixtures.byHandler, handler)
	syntheticDispatchReadinessFixtures.Unlock()
}

func syntheticDispatchReadinessForTest(handler *Handler) (execution.DispatchReadiness, bool) {
	if handler == nil {
		return execution.DispatchReadiness{}, false
	}
	syntheticDispatchReadinessFixtures.RLock()
	readiness, ok := syntheticDispatchReadinessFixtures.byHandler[handler]
	syntheticDispatchReadinessFixtures.RUnlock()
	if !ok {
		return execution.DispatchReadiness{}, false
	}
	readiness.Gates = append([]execution.DispatchGate(nil), readiness.Gates...)
	for index := range readiness.Gates {
		readiness.Gates[index].Evidence = append([]execution.DispatchGateEvidence(nil), readiness.Gates[index].Evidence...)
	}
	return readiness, true
}
