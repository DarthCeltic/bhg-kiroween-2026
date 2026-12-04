package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type draftEvidenceConflictResponse struct {
	Error                   string                          `json:"error"`
	ErrorCode               string                          `json:"error_code"`
	Conflict                execution.DraftEvidenceConflict `json:"conflict"`
	NextAction              string                          `json:"next_action"`
	ProviderActionAttempted bool                            `json:"provider_action_attempted"`
}

func writeDraftEvidenceConflictError(w http.ResponseWriter, err error) bool {
	conflict, ok := execution.DraftEvidenceConflictFromError(err)
	if !ok {
		return false
	}
	writeDraftEvidenceConflict(w, conflict)
	return true
}

func writeDraftEvidenceConflict(w http.ResponseWriter, conflict execution.DraftEvidenceConflict) {
	sourceIDs := make([]string, 0, len(conflict.Claims))
	seen := make(map[string]struct{}, len(conflict.Claims))
	for _, claim := range conflict.Claims {
		if claim.SourceID == "" {
			continue
		}
		if _, exists := seen[claim.SourceID]; exists {
			continue
		}
		seen[claim.SourceID] = struct{}{}
		sourceIDs = append(sourceIDs, claim.SourceID)
	}
	sort.Strings(sourceIDs)

	scope := strings.Trim(strings.Join([]string{conflict.ProjectID, conflict.AgreementID}, "/"), "/")
	writeJSON(w, http.StatusConflict, draftEvidenceConflictResponse{
		Error: fmt.Sprintf("This exact draft is blocked by conflicting linked evidence for %q in %s on %s, known as of %s. Conflicting source IDs: %s. Resolve the source conflict and prepare a fresh draft review; no provider action was attempted.",
			conflict.Predicate, scope, conflict.ValidDate, conflict.AsKnownAt.UTC().Format("2006-01-02T15:04:05Z07:00"), strings.Join(sourceIDs, ", ")),
		ErrorCode: "bitemporal_evidence_conflict", Conflict: conflict,
		NextAction:              "Review the cited source records, resolve the overlapping assertion conflict with an explicit correction or supersession, then build and review a fresh draft.",
		ProviderActionAttempted: false,
	})
}
