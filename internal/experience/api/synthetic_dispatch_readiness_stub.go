//go:build !bhg_synthetic_integration

package api

import "github.com/DarthCeltic/brain-housing-group/internal/execution"

// syntheticDispatchReadinessForTest is deliberately inert in production
// builds. Synthetic integration readiness exists only in the explicitly
// tagged test build and cannot be supplied over HTTP or configuration.
func syntheticDispatchReadinessForTest(*Handler) (execution.DispatchReadiness, bool) {
	return execution.DispatchReadiness{}, false
}
