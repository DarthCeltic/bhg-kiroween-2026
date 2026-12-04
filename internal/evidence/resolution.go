package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	AssertionResolutionActionSelected  = "selected"
	AssertionResolutionActionWithdrawn = "withdrawn"

	AssertionResolutionStateUnresolved    = "unresolved"
	AssertionResolutionStateOwnerSelected = "owner_selected"
	AssertionResolutionStateWithdrawn     = "withdrawn"
	AssertionResolutionStateStale         = "stale"
	AssertionResolutionStateNotApplicable = "not_applicable"
)

// AssertionResolutionInput records an owner choice for one effective date.
// Claims must enumerate the exact conflicting versions shown in the review.
type AssertionResolutionInput struct {
	Scope               AssertionScope
	Predicate           string
	ValidDate           string
	Action              string
	SelectedAssertionID string
	ExpectedEventID     string
	Claims              []AssertionResolutionClaim
	ActorProof          AssertionResolutionActorProof
}

// RecordAssertionResolution appends a date-specific owner selection or
// withdrawal. The claim set is rechecked under the store lock, so a stale UI
// snapshot cannot resolve a different conflict.
func (s *Store) RecordAssertionResolution(input AssertionResolutionInput) (AssertionResolutionEvent, error) {
	projectID, err := normalizeLabel(input.Scope.ProjectID, 160)
	if err != nil {
		return AssertionResolutionEvent{}, fmt.Errorf("project id: %w", err)
	}
	agreementID, err := normalizeLabel(input.Scope.AgreementID, 160)
	if err != nil {
		return AssertionResolutionEvent{}, fmt.Errorf("agreement id: %w", err)
	}
	predicate, err := normalizeRequiredText(input.Predicate, 120)
	if err != nil {
		return AssertionResolutionEvent{}, fmt.Errorf("predicate: %w", err)
	}
	validDate, err := parseValidDate(input.ValidDate)
	if err != nil {
		return AssertionResolutionEvent{}, err
	}
	if input.Action != AssertionResolutionActionSelected && input.Action != AssertionResolutionActionWithdrawn {
		return AssertionResolutionEvent{}, fmt.Errorf("%w: action must be selected or withdrawn", ErrInvalid)
	}
	if len(input.Claims) < 2 || len(input.Claims) > MaxAssertionResolutionClaims {
		return AssertionResolutionEvent{}, fmt.Errorf("%w: resolution must bind the complete conflict claim set", ErrInvalid)
	}
	if !validSHA256(input.ActorProof.ActionSHA256) || !validResolutionChallengeID(input.ActorProof.ChallengeID) ||
		!validSHA256(input.ActorProof.CredentialSHA256) || input.ActorProof.VerifiedAt.IsZero() || input.ActorProof.ExpiresAt.IsZero() ||
		!input.ActorProof.ExpiresAt.After(input.ActorProof.VerifiedAt) || input.ActorProof.ExpiresAt.Sub(input.ActorProof.VerifiedAt) > 5*time.Minute {
		return AssertionResolutionEvent{}, fmt.Errorf("%w: resolution requires a bounded, exact-action owner challenge proof", ErrInvalid)
	}

	requestedClaims := append([]AssertionResolutionClaim(nil), input.Claims...)
	for i := range requestedClaims {
		requestedClaims[i].AssertionID, err = normalizeRequiredText(requestedClaims[i].AssertionID, 128)
		if err != nil || requestedClaims[i].AssertionVersion < 1 || !validSHA256(requestedClaims[i].AssertionSHA256) {
			return AssertionResolutionEvent{}, fmt.Errorf("%w: each resolution claim needs an assertion id, positive version, and SHA-256 digest", ErrInvalid)
		}
		requestedClaims[i].AssertionSHA256 = strings.ToLower(requestedClaims[i].AssertionSHA256)
	}
	sortResolutionClaims(requestedClaims)
	if hasDuplicateResolutionClaims(requestedClaims) {
		return AssertionResolutionEvent{}, fmt.Errorf("%w: resolution claim set contains a duplicate", ErrInvalid)
	}

	selectedAssertionID, err := normalizeLabel(input.SelectedAssertionID, 128)
	if err != nil {
		return AssertionResolutionEvent{}, fmt.Errorf("selected assertion id: %w", err)
	}
	if input.Action == AssertionResolutionActionSelected && selectedAssertionID == "" {
		return AssertionResolutionEvent{}, fmt.Errorf("%w: selected assertion id is required", ErrInvalid)
	}
	if input.Action == AssertionResolutionActionWithdrawn && selectedAssertionID != "" {
		return AssertionResolutionEvent{}, fmt.Errorf("%w: withdrawn resolution cannot select an assertion", ErrInvalid)
	}
	expectedEventID, err := normalizeLabel(input.ExpectedEventID, 128)
	if err != nil {
		return AssertionResolutionEvent{}, fmt.Errorf("expected event id: %w", err)
	}

	scope := AssertionScope{ProjectID: projectID, AgreementID: agreementID}
	s.mu.Lock()
	defer s.mu.Unlock()

	current, conflict := CurrentAssertionsForDateInScope(s.assertions, scope, predicate, validDate, s.assertionRetractions)
	if !conflict {
		return AssertionResolutionEvent{}, ErrAssertionResolutionConflict
	}
	currentClaims, err := assertionResolutionClaims(current)
	if err != nil {
		return AssertionResolutionEvent{}, err
	}
	if !sameResolutionClaims(requestedClaims, currentClaims) {
		return AssertionResolutionEvent{}, ErrAssertionResolutionConflict
	}
	if input.Action == AssertionResolutionActionSelected && !containsResolutionClaim(currentClaims, selectedAssertionID) {
		return AssertionResolutionEvent{}, fmt.Errorf("%w: selected assertion must be one of the current conflict claims", ErrInvalid)
	}

	previous, hasPrevious := latestAssertionResolution(s.assertionResolutionEvents, scope, predicate, input.ValidDate, time.Time{})
	if hasPrevious && previous.Action == input.Action && previous.SelectedAssertionID == selectedAssertionID &&
		sameResolutionClaims(previous.Claims, currentClaims) {
		return cloneAssertionResolutionEvent(previous), nil
	}
	if hasPrevious != (expectedEventID != "") || (hasPrevious && previous.ID != expectedEventID) {
		return AssertionResolutionEvent{}, ErrAssertionResolutionConflict
	}
	if _, alreadyUsed := s.assertionResolutionChallenges[input.ActorProof.ChallengeID]; alreadyUsed {
		return AssertionResolutionEvent{}, fmt.Errorf("%w: owner challenge proof was already used", ErrInvalid)
	}
	if len(s.assertionResolutionEvents) >= MaxAssertionResolutionEvents {
		return AssertionResolutionEvent{}, ErrAssertionResolutionLimit
	}
	recordedAt := time.Now().UTC()
	for _, assertion := range current {
		if !recordedAt.After(assertion.RecordedAt) {
			recordedAt = assertion.RecordedAt.Add(time.Nanosecond)
		}
	}
	if hasPrevious && !recordedAt.After(previous.RecordedAt) {
		recordedAt = previous.RecordedAt.Add(time.Nanosecond)
	}
	if input.ActorProof.VerifiedAt.After(recordedAt) || !recordedAt.Before(input.ActorProof.ExpiresAt) {
		return AssertionResolutionEvent{}, fmt.Errorf("%w: owner challenge proof is not valid at event time", ErrInvalid)
	}
	eventID, err := newID("ars")
	if err != nil {
		return AssertionResolutionEvent{}, fmt.Errorf("create assertion-resolution event id: %w", err)
	}

	event := AssertionResolutionEvent{
		ID: eventID, ProjectID: projectID, AgreementID: agreementID, Predicate: predicate,
		ValidDate: input.ValidDate, Action: input.Action, SelectedAssertionID: selectedAssertionID,
		Claims: currentClaims, Version: 1, ActorProof: input.ActorProof, RecordedAt: recordedAt,
	}
	if hasPrevious {
		event.Version = previous.Version + 1
		event.SupersedesEventID = previous.ID
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		return AssertionResolutionEvent{}, fmt.Errorf("encode assertion-resolution event digest: %w", err)
	}
	detail := sha256.Sum256(encoded)
	s.appendHistory("assertion.conflict_resolution."+event.Action, event.ID, hex.EncodeToString(detail[:]), event.RecordedAt)
	s.assertionResolutionEvents = append(s.assertionResolutionEvents, cloneAssertionResolutionEvent(event))
	s.assertionResolutionChallenges[input.ActorProof.ChallengeID] = struct{}{}
	return cloneAssertionResolutionEvent(event), nil
}

func assertionResolutionClaims(assertions []Assertion) ([]AssertionResolutionClaim, error) {
	claims := make([]AssertionResolutionClaim, 0, len(assertions))
	for _, assertion := range assertions {
		encoded, err := json.Marshal(assertion)
		if err != nil {
			return nil, fmt.Errorf("encode assertion %q for conflict resolution: %w", assertion.ID, err)
		}
		digest := sha256.Sum256(encoded)
		claims = append(claims, AssertionResolutionClaim{
			AssertionID: assertion.ID, AssertionVersion: assertion.Version,
			AssertionSHA256: hex.EncodeToString(digest[:]),
		})
	}
	sortResolutionClaims(claims)
	return claims, nil
}

func sortResolutionClaims(claims []AssertionResolutionClaim) {
	sort.Slice(claims, func(i, j int) bool {
		if claims[i].AssertionID != claims[j].AssertionID {
			return claims[i].AssertionID < claims[j].AssertionID
		}
		return claims[i].AssertionVersion < claims[j].AssertionVersion
	})
}

func hasDuplicateResolutionClaims(claims []AssertionResolutionClaim) bool {
	for i := 1; i < len(claims); i++ {
		if claims[i-1].AssertionID == claims[i].AssertionID && claims[i-1].AssertionVersion == claims[i].AssertionVersion {
			return true
		}
	}
	return false
}

func sameResolutionClaims(first, second []AssertionResolutionClaim) bool {
	if len(first) != len(second) {
		return false
	}
	left := append([]AssertionResolutionClaim(nil), first...)
	right := append([]AssertionResolutionClaim(nil), second...)
	sortResolutionClaims(left)
	sortResolutionClaims(right)
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func containsResolutionClaim(claims []AssertionResolutionClaim, assertionID string) bool {
	for _, claim := range claims {
		if claim.AssertionID == assertionID {
			return true
		}
	}
	return false
}

func assertionResolutionHistory(events []AssertionResolutionEvent, scope AssertionScope, predicate, validDate string) []AssertionResolutionEvent {
	history := make([]AssertionResolutionEvent, 0)
	for _, event := range events {
		if event.ProjectID != scope.ProjectID || event.AgreementID != scope.AgreementID ||
			!strings.EqualFold(event.Predicate, predicate) || event.ValidDate != validDate {
			continue
		}
		history = append(history, cloneAssertionResolutionEvent(event))
	}
	sort.Slice(history, func(i, j int) bool {
		if history[i].Version != history[j].Version {
			return history[i].Version < history[j].Version
		}
		if !history[i].RecordedAt.Equal(history[j].RecordedAt) {
			return history[i].RecordedAt.Before(history[j].RecordedAt)
		}
		return history[i].ID < history[j].ID
	})
	return history
}

func latestAssertionResolution(events []AssertionResolutionEvent, scope AssertionScope, predicate, validDate string, asKnownAt time.Time) (AssertionResolutionEvent, bool) {
	var latest AssertionResolutionEvent
	found := false
	for _, event := range events {
		if event.ProjectID != scope.ProjectID || event.AgreementID != scope.AgreementID ||
			!strings.EqualFold(event.Predicate, predicate) || event.ValidDate != validDate ||
			(!asKnownAt.IsZero() && event.RecordedAt.After(asKnownAt)) {
			continue
		}
		if !found || event.Version > latest.Version ||
			(event.Version == latest.Version && event.RecordedAt.After(latest.RecordedAt)) {
			latest = event
			found = true
		}
	}
	if !found {
		return AssertionResolutionEvent{}, false
	}
	return cloneAssertionResolutionEvent(latest), true
}

func cloneAssertionResolutionEvent(event AssertionResolutionEvent) AssertionResolutionEvent {
	event.Claims = append([]AssertionResolutionClaim(nil), event.Claims...)
	return event
}

func cloneAssertionResolutionEvents(events []AssertionResolutionEvent) []AssertionResolutionEvent {
	cloned := make([]AssertionResolutionEvent, 0, len(events))
	for _, event := range events {
		cloned = append(cloned, cloneAssertionResolutionEvent(event))
	}
	return cloned
}

func validSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func validResolutionChallengeID(value string) bool {
	if len(value) != 32 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 16
}

func parseValidDate(value string) (time.Time, error) {
	date, err := time.Parse("2006-01-02", value)
	if err != nil || date.Format("2006-01-02") != value {
		return time.Time{}, fmt.Errorf("%w: valid date must be YYYY-MM-DD", ErrInvalid)
	}
	return date, nil
}
