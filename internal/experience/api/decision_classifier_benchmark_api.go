package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/modelqual"
)

// syntheticDecisionClassifierConformance returns only the deterministic,
// in-process fixture-adapter report. It does not inspect an installed model,
// invoke inference, sample hardware, or authorize the real classifier route.
func (h *Handler) syntheticDecisionClassifierConformance(w http.ResponseWriter, r *http.Request) {
	if r == nil {
		writeModelError(w, http.StatusBadRequest, "invalid_request", "a request is required")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	report, err := modelqual.RunSyntheticDecisionClassifierBenchmark(r.Context(), modelqual.DecisionClassifierBenchmarkOptions{})
	if err != nil {
		if errors.Is(err, r.Context().Err()) && r.Context().Err() != nil {
			return
		}
		writeModelError(w, http.StatusInternalServerError, "synthetic_conformance_unavailable", "the fixed synthetic classifier conformance report is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, report)
}
