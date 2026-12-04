package evidence

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// AssertionKnowledgeOutcome describes the values in BHG's accepted-assertion
// record for one scope, effective date, and recorded-time cutoff. It does not
// establish whether any claim is objectively true or legally authoritative.
type AssertionKnowledgeOutcome string

const (
	AssertionKnowledgeUnknown           AssertionKnowledgeOutcome = "unknown"
	AssertionKnowledgeSingleValue       AssertionKnowledgeOutcome = "single_value"
	AssertionKnowledgeConflictingValues AssertionKnowledgeOutcome = "conflicting_values"
)

// AssertionKnowledgeQuery selects accepted assertions that were known by BHG
// at one recorded time and were valid on one calendar date.
type AssertionKnowledgeQuery struct {
	Scope     AssertionScope
	Predicate string
	ValidDate string
	AsKnownAt time.Time
}

// AssertionKnowledgeResult is a read-only reconstruction of the current
// assertion chain as it was recorded at AsKnownAt for ValidDate.
type AssertionKnowledgeResult struct {
	ProjectID            string                     `json:"project_id,omitempty"`
	AgreementID          string                     `json:"agreement_id,omitempty"`
	Predicate            string                     `json:"predicate"`
	ValidDate            string                     `json:"valid_date"`
	AsKnownAt            time.Time                  `json:"as_known_at"`
	Assertions           []Assertion                `json:"assertions"`
	Outcome              AssertionKnowledgeOutcome  `json:"outcome"`
	DistinctValueCount   int                        `json:"distinct_value_count"`
	Conflict             bool                       `json:"conflict"`
	ResolutionState      string                     `json:"resolution_state"`
	ResolutionCandidates []AssertionResolutionClaim `json:"resolution_candidates"`
	Resolution           *AssertionResolutionEvent  `json:"resolution,omitempty"`
	ResolutionHistory    []AssertionResolutionEvent `json:"resolution_history"`
}

// QueryAssertionsAsKnownAt reconstructs an assertion view from the current
// process-session evidence. It is not an authenticated historical record or a
// determination of whether any accepted interpretation is true.
func (s *Store) QueryAssertionsAsKnownAt(query AssertionKnowledgeQuery) (AssertionKnowledgeResult, error) {
	overview := s.Overview()
	return AssertionsAsKnownAtWithResolutions(overview.Assertions, overview.AssertionRetractions, overview.AssertionResolutionEvents, query)
}

// AssertionsAsKnownAt applies valid-time and recorded-time cutoffs to an
// immutable snapshot. Retractions recorded after AsKnownAt do not affect this
// view. Both validity windows and recorded-time cutoffs are inclusive at their
// start instant/date; ValidUntil remains exclusive.
func AssertionsAsKnownAt(assertions []Assertion, retractions []AssertionRetraction, query AssertionKnowledgeQuery) (AssertionKnowledgeResult, error) {
	return AssertionsAsKnownAtWithResolutions(assertions, retractions, nil, query)
}

// AssertionsAsKnownAtWithResolutions reconstructs current claims and any
// owner-resolution event that was recorded by the selected as-known cutoff.
// A resolution remains applicable only while its exact claim set is current.
func AssertionsAsKnownAtWithResolutions(assertions []Assertion, retractions []AssertionRetraction, resolutions []AssertionResolutionEvent, query AssertionKnowledgeQuery) (AssertionKnowledgeResult, error) {
	projectID, err := normalizeLabel(query.Scope.ProjectID, 160)
	if err != nil {
		return AssertionKnowledgeResult{}, fmt.Errorf("project id: %w", err)
	}
	agreementID, err := normalizeLabel(query.Scope.AgreementID, 160)
	if err != nil {
		return AssertionKnowledgeResult{}, fmt.Errorf("agreement id: %w", err)
	}
	predicate, err := normalizeRequiredText(query.Predicate, 120)
	if err != nil {
		return AssertionKnowledgeResult{}, fmt.Errorf("predicate: %w", err)
	}
	validDate, err := parseValidDate(query.ValidDate)
	if err != nil {
		return AssertionKnowledgeResult{}, err
	}
	if query.AsKnownAt.IsZero() {
		return AssertionKnowledgeResult{}, fmt.Errorf("%w: as-known-at time is required", ErrInvalid)
	}
	asKnownAt := query.AsKnownAt.UTC()

	knownAssertions := make([]Assertion, 0, len(assertions))
	for _, assertion := range assertions {
		if !assertion.RecordedAt.After(asKnownAt) {
			knownAssertions = append(knownAssertions, assertion)
		}
	}
	knownRetractions := make([]AssertionRetraction, 0, len(retractions))
	for _, retraction := range retractions {
		if !retraction.RetractedAt.After(asKnownAt) {
			knownRetractions = append(knownRetractions, retraction)
		}
	}
	knownResolutions := make([]AssertionResolutionEvent, 0, len(resolutions))
	for _, resolution := range resolutions {
		if !resolution.RecordedAt.After(asKnownAt) {
			knownResolutions = append(knownResolutions, resolution)
		}
	}

	scope := AssertionScope{ProjectID: projectID, AgreementID: agreementID}
	current, conflict := CurrentAssertionsForDateInScope(knownAssertions, scope, predicate, validDate, knownRetractions)
	sort.Slice(current, func(i, j int) bool {
		if !current[i].RecordedAt.Equal(current[j].RecordedAt) {
			return current[i].RecordedAt.Before(current[j].RecordedAt)
		}
		return current[i].ID < current[j].ID
	})
	outcome, distinctValueCount := assertionKnowledgeOutcome(current, conflict)
	resolutionCandidates, err := assertionResolutionClaims(current)
	if err != nil {
		return AssertionKnowledgeResult{}, err
	}
	resolutionState := AssertionResolutionStateNotApplicable
	if conflict {
		resolutionState = AssertionResolutionStateUnresolved
	}
	var resolution *AssertionResolutionEvent
	if event, ok := latestAssertionResolution(knownResolutions, scope, predicate, query.ValidDate, asKnownAt); ok {
		resolution = &event
		switch {
		case !sameResolutionClaims(event.Claims, resolutionCandidates):
			resolutionState = AssertionResolutionStateStale
		case !conflict:
			resolutionState = AssertionResolutionStateStale
		case event.Action == AssertionResolutionActionSelected && containsResolutionClaim(resolutionCandidates, event.SelectedAssertionID):
			resolutionState = AssertionResolutionStateOwnerSelected
		case event.Action == AssertionResolutionActionWithdrawn && event.SelectedAssertionID == "":
			resolutionState = AssertionResolutionStateWithdrawn
		default:
			resolutionState = AssertionResolutionStateStale
		}
	}
	return AssertionKnowledgeResult{
		ProjectID:            projectID,
		AgreementID:          agreementID,
		Predicate:            predicate,
		ValidDate:            query.ValidDate,
		AsKnownAt:            asKnownAt,
		Assertions:           current,
		Outcome:              outcome,
		DistinctValueCount:   distinctValueCount,
		Conflict:             conflict,
		ResolutionState:      resolutionState,
		ResolutionCandidates: resolutionCandidates,
		Resolution:           resolution,
		ResolutionHistory:    assertionResolutionHistory(knownResolutions, scope, predicate, query.ValidDate),
	}, nil
}

func assertionKnowledgeOutcome(assertions []Assertion, conflict bool) (AssertionKnowledgeOutcome, int) {
	values := make(map[string]struct{}, len(assertions))
	for _, assertion := range assertions {
		values[strings.TrimSpace(assertion.Value)] = struct{}{}
	}

	switch {
	case len(assertions) == 0:
		return AssertionKnowledgeUnknown, 0
	case conflict:
		return AssertionKnowledgeConflictingValues, len(values)
	default:
		return AssertionKnowledgeSingleValue, len(values)
	}
}
