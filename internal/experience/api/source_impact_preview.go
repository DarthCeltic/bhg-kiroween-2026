package api

import (
	"errors"
	"net/http"
	"reflect"
	"sort"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const sourceImpactOperationLimit = 100

const sourceImpactOperationScope = "synthetic_invoice_draft_operations_only"

type sourceImpactSource struct {
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
}

type sourceImpactAssertion struct {
	AssertionID         string   `json:"assertion_id"`
	SourceID            string   `json:"source_id"`
	SourceSHA256        string   `json:"source_sha256"`
	Predicate           string   `json:"predicate"`
	Version             int      `json:"version"`
	Path                []string `json:"path"`
	QuoteStatus         string   `json:"quote_status"`
	PotentiallyAffected bool     `json:"potentially_affected"`
}

type sourceImpactOperationEvidence struct {
	AssertionID         string `json:"assertion_id"`
	AssertionVersion    int    `json:"assertion_version"`
	CurrentVersion      int    `json:"current_version"`
	CurrentVersionMatch bool   `json:"current_version_match"`
	CurrentSourceMatch  bool   `json:"current_source_match"`
	SourceID            string `json:"source_id"`
	SourceSHA256        string `json:"source_sha256"`
}

type sourceImpactOperation struct {
	OperationID         string                          `json:"operation_id"`
	AuthorizationStatus string                          `json:"authorization_status"`
	ExecutionStatus     string                          `json:"execution_status"`
	Evidence            []sourceImpactOperationEvidence `json:"evidence"`
}

// sourceImpactCoverage makes the bounded operation scan explicit. It does not
// claim graph-wide source-impact coverage across other artifact classes.
type sourceImpactCoverage struct {
	OperationScope               string `json:"operation_scope"`
	OtherArtifactClassesIncluded bool   `json:"other_artifact_classes_included"`
	RecipientLookbackIncluded    bool   `json:"recipient_lookback_included"`
}

type sourceImpactPreview struct {
	Baseline                sourceImpactSource      `json:"baseline"`
	Comparison              sourceImpactSource      `json:"comparison"`
	ComparisonPath          []string                `json:"comparison_path,omitempty"`
	ContentStatus           string                  `json:"content_status"`
	ComparisonLineageStatus string                  `json:"comparison_lineage_status"`
	ImpactBasis             string                  `json:"impact_basis"`
	LineageVerified         bool                    `json:"lineage_verified"`
	SemanticImpactAssessed  bool                    `json:"semantic_impact_assessed"`
	SourceTextIncluded      bool                    `json:"source_text_included"`
	ProviderWritesEnabled   bool                    `json:"provider_writes_enabled"`
	ProposalOnly            bool                    `json:"proposal_only"`
	Complete                bool                    `json:"complete"`
	Blockers                []string                `json:"blockers"`
	AffectedAssertions      []sourceImpactAssertion `json:"affected_assertions"`
	AffectedOperations      []sourceImpactOperation `json:"affected_operations"`
	OperationReferenceLimit int                     `json:"operation_reference_limit"`
	Coverage                sourceImpactCoverage    `json:"coverage"`
}

func (h *Handler) previewSourceImpact(w http.ResponseWriter, r *http.Request) {
	comparison, err := h.evidence.CompareSources(r.PathValue("sourceID"), r.PathValue("comparisonID"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	preview := sourceImpactPreview{
		Baseline:      sourceImpactSource{ID: comparison.Baseline.ID, SHA256: comparison.Baseline.SHA256},
		Comparison:    sourceImpactSource{ID: comparison.Comparison.ID, SHA256: comparison.Comparison.SHA256},
		ContentStatus: comparison.ContentStatus, ComparisonLineageStatus: "unassessable",
		ImpactBasis:     "changed snapshot digest and current owner-declared predecessor paths; this is a potential-impact list, not a semantic judgment",
		LineageVerified: false, SemanticImpactAssessed: false, SourceTextIncluded: false,
		ProviderWritesEnabled: false, ProposalOnly: true, Complete: true,
		Blockers: []string{}, AffectedAssertions: []sourceImpactAssertion{}, AffectedOperations: []sourceImpactOperation{},
		OperationReferenceLimit: execution.OperationEvidenceDependencyLimit,
		Coverage: sourceImpactCoverage{
			OperationScope:               sourceImpactOperationScope,
			OtherArtifactClassesIncluded: false,
			RecipientLookbackIncluded:    false,
		},
	}
	if comparison.ContentStatus == "unchanged" {
		preview.ComparisonLineageStatus = "not_required"
		writeJSON(w, http.StatusOK, preview)
		return
	}

	lineage, err := h.evidence.PreviewSourceLineage(comparison.Baseline.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	var comparisonPath []string
	comparisonFound := false
	for _, descendant := range lineage.Descendants {
		if descendant.SourceID == comparison.Comparison.ID {
			comparisonFound = true
			comparisonPath = append([]string(nil), descendant.Path...)
			break
		}
	}
	if validSourceComparisonPath(comparisonPath, comparison.Baseline.ID, comparison.Comparison.ID) {
		preview.ComparisonLineageStatus = "declared"
		preview.ComparisonPath = comparisonPath
	} else if comparisonFound {
		preview.ComparisonLineageStatus = "unassessable"
		preview.Complete = false
		preview.Blockers = append(preview.Blockers, "the exact owner-declared path for this source pair is invalid or exceeds the bounded review limit")
	} else if !lineage.DescendantsTruncated {
		preview.ComparisonLineageStatus = "not_declared"
		preview.Complete = false
		preview.Blockers = append(preview.Blockers, "selected comparison snapshot is not connected to the baseline by an owner-declared source path")
	} else {
		preview.ComparisonLineageStatus = "unassessable"
	}
	quoteStatus := make(map[string]string, len(comparison.BaselineAssertions))
	for _, assertion := range comparison.BaselineAssertions {
		quoteStatus[assertion.AssertionID] = assertion.QuoteStatus
	}
	currentAssertions := make(map[string]sourceImpactAssertion, len(lineage.Assertions))
	for _, assertion := range lineage.Assertions {
		status := quoteStatus[assertion.AssertionID]
		if status == "" {
			status = "not_compared"
		}
		currentAssertions[assertion.AssertionID] = sourceImpactAssertion{
			AssertionID: assertion.AssertionID, SourceID: assertion.SourceID, SourceSHA256: assertion.SourceSHA256, Predicate: assertion.Predicate,
			Version: assertion.Version, Path: append([]string(nil), assertion.Path...), QuoteStatus: status,
			PotentiallyAffected: true,
		}
	}
	assertionIDs := make([]string, 0, len(currentAssertions))
	for assertionID := range currentAssertions {
		assertionIDs = append(assertionIDs, assertionID)
	}
	sort.Strings(assertionIDs)
	for _, assertionID := range assertionIDs {
		preview.AffectedAssertions = append(preview.AffectedAssertions, currentAssertions[assertionID])
	}
	if lineage.DescendantsTruncated {
		preview.Complete = false
		preview.Blockers = append(preview.Blockers, "owner-declared source paths exceeded the lineage preview limit")
	}
	if lineage.AssertionsTruncated {
		preview.Complete = false
		preview.Blockers = append(preview.Blockers, "accepted assertion references exceeded the lineage preview limit")
	}

	reader, ok := h.activity.(ExecutionOperationEvidenceDependencyReader)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "synthetic operation evidence references are not configured in this build")
		return
	}
	dependencies, err := reader.ListSyntheticOperationEvidenceDependencies(r.Context(), execution.OperationEvidenceDependencyLimit)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; operation impact references are unavailable")
		case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "execution history integrity failed; no operation impact references are trusted")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "synthetic operation evidence references could not be read")
		}
		return
	}
	if !dependencies.ReadOnly || dependencies.Limit <= 0 || dependencies.Limit > execution.OperationEvidenceDependencyLimit || len(dependencies.References) > dependencies.Limit {
		writeError(w, http.StatusConflict, "synthetic operation evidence reader returned an invalid or write-enabled snapshot")
		return
	}
	preview.OperationReferenceLimit = dependencies.Limit
	if dependencies.Truncated {
		preview.Complete = false
		preview.Blockers = append(preview.Blockers, "synthetic operation evidence references exceeded the ledger preview limit")
	}
	byOperation := make(map[string]int)
	operationDisplayTruncated := false
	for _, dependency := range dependencies.References {
		current, affected := currentAssertions[dependency.AssertionID]
		if !affected {
			continue
		}
		index, exists := byOperation[dependency.OperationID]
		if !exists {
			if len(preview.AffectedOperations) >= sourceImpactOperationLimit {
				preview.Complete = false
				if !operationDisplayTruncated && len(preview.Blockers) < 4 {
					preview.Blockers = append(preview.Blockers, "potentially affected operations exceeded the displayed operation limit")
					operationDisplayTruncated = true
				}
				continue
			}
			index = len(preview.AffectedOperations)
			byOperation[dependency.OperationID] = index
			preview.AffectedOperations = append(preview.AffectedOperations, sourceImpactOperation{
				OperationID: dependency.OperationID, AuthorizationStatus: dependency.AuthorizationStatus,
				ExecutionStatus: dependency.ExecutionStatus, Evidence: []sourceImpactOperationEvidence{},
			})
		}
		operation := &preview.AffectedOperations[index]
		operation.Evidence = append(operation.Evidence, sourceImpactOperationEvidence{
			AssertionID: dependency.AssertionID, AssertionVersion: dependency.AssertionVersion,
			CurrentVersion: current.Version, CurrentVersionMatch: dependency.AssertionVersion == current.Version,
			CurrentSourceMatch: dependency.SourceID == current.SourceID && dependency.SourceSHA256 == current.SourceSHA256,
			SourceID:           dependency.SourceID, SourceSHA256: dependency.SourceSHA256,
		})
	}
	currentComparison, comparisonErr := h.evidence.CompareSources(comparison.Baseline.ID, comparison.Comparison.ID)
	currentLineage, lineageErr := h.evidence.PreviewSourceLineage(comparison.Baseline.ID)
	if comparisonErr != nil || lineageErr != nil ||
		!reflect.DeepEqual(comparison, currentComparison) || !reflect.DeepEqual(lineage, currentLineage) {
		writeError(w, http.StatusConflict, "the selected source pair or owner-declared lineage changed while this impact preview was assembled; refresh Watch and review again")
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func validSourceComparisonPath(path []string, baselineID, comparisonID string) bool {
	if len(path) < 2 || len(path) > 64 || baselineID == "" || comparisonID == "" ||
		path[0] != baselineID || path[len(path)-1] != comparisonID {
		return false
	}
	seen := make(map[string]struct{}, len(path))
	for _, sourceID := range path {
		if sourceID == "" {
			return false
		}
		if _, duplicate := seen[sourceID]; duplicate {
			return false
		}
		seen[sourceID] = struct{}{}
	}
	return true
}
