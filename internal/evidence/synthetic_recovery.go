package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"
)

// RecoveredSyntheticSource contains one exact source copy previously accepted
// through the explicit synthetic-only execution-ledger synchronization path.
// Content is copied into the Store and is never included by Source JSON.
type RecoveredSyntheticSource struct {
	Source          Source
	Content         []byte
	ExtractionState string
}

// RecoveredSyntheticAssertion binds one exact owner-accepted assertion to its
// saved source span after the execution ledger has verified its link receipt.
type RecoveredSyntheticAssertion struct {
	Assertion Assertion
	Span      Span
}

// RestoreSyntheticSessionEvidence reconstructs the source and citation view
// for integrity-verified, explicitly synthetic records after a process
// restart. The method is startup-only: it refuses to merge a recovered
// snapshot into a Store that already contains session evidence.
func (s *Store) RestoreSyntheticSessionEvidence(sources []RecoveredSyntheticSource, assertions []RecoveredSyntheticAssertion) error {
	if s == nil {
		return ErrInvalid
	}
	recoveredSources := make(map[string]Source, len(sources))
	for _, recovered := range sources {
		source := recovered.Source
		content := append([]byte(nil), recovered.Content...)
		if err := validateRecoveredSyntheticSource(source, content, recovered.ExtractionState); err != nil {
			return err
		}
		if _, duplicate := recoveredSources[source.ID]; duplicate {
			return fmt.Errorf("%w: duplicate recovered source ID", ErrInvalid)
		}
		source.content = content
		source.ExtractionState = recovered.ExtractionState
		source.Origin = nil
		recoveredSources[source.ID] = source
	}

	recoveredSpans := make(map[string]Span, len(assertions))
	recoveredAssertions := make([]Assertion, 0, len(assertions))
	recoveredVersions := make(map[assertionVersionKey]int)
	assertionIDs := make(map[string]Assertion, len(assertions))
	assertionVersions := make(map[assertionVersionKey]map[int]struct{})
	for _, recovered := range assertions {
		assertion := recovered.Assertion
		span := recovered.Span
		source, ok := recoveredSources[assertion.SourceID]
		if !ok || !validRecoveredSyntheticAssertion(source, assertion, span) {
			return fmt.Errorf("%w: recovered assertion does not match its source citation", ErrInvalid)
		}
		if prior, duplicate := assertionIDs[assertion.ID]; duplicate && prior != assertion {
			return fmt.Errorf("%w: recovered assertion ID has conflicting versions", ErrInvalid)
		}
		assertionIDs[assertion.ID] = assertion
		if prior, duplicate := recoveredSpans[span.ID]; duplicate && prior != span {
			return fmt.Errorf("%w: recovered span ID has conflicting citations", ErrInvalid)
		}
		recoveredSpans[span.ID] = span
		key := assertionVersionKey{ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID, Predicate: strings.ToLower(assertion.Predicate)}
		if assertionVersions[key] == nil {
			assertionVersions[key] = make(map[int]struct{})
		}
		if _, duplicate := assertionVersions[key][assertion.Version]; duplicate {
			return fmt.Errorf("%w: recovered assertion version is duplicated", ErrInvalid)
		}
		assertionVersions[key][assertion.Version] = struct{}{}
		if assertion.Version > recoveredVersions[key] {
			recoveredVersions[key] = assertion.Version
		}
		recoveredAssertions = append(recoveredAssertions, assertion)
	}
	for _, assertion := range recoveredAssertions {
		if assertion.SupersedesAssertion != "" {
			predecessor, ok := assertionIDs[assertion.SupersedesAssertion]
			if !ok || !assertionChainCompatible(assertion, predecessor) {
				return fmt.Errorf("%w: recovered assertion supersession is incomplete", ErrInvalid)
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sources) != 0 || len(s.spans) != 0 || len(s.assertions) != 0 {
		return fmt.Errorf("%w: synthetic recovery can only initialize an empty evidence store", ErrInvalid)
	}
	for id, source := range recoveredSources {
		s.sources[id] = source
	}
	for id, span := range recoveredSpans {
		s.spans[id] = span
	}
	s.assertions = append(s.assertions, recoveredAssertions...)
	for key, version := range recoveredVersions {
		s.versions[key] = version
	}
	return nil
}

func validateRecoveredSyntheticSource(source Source, content []byte, extractionState string) error {
	if source.ID == "" || len(source.ID) > 128 || source.ByteLength != len(content) || len(content) == 0 ||
		len(content) > MaxSourceBytes || !utf8.Valid(content) || source.CreatedAt.IsZero() ||
		(extractionState != "pending" && extractionState != "failed" && extractionState != "extracted") {
		return fmt.Errorf("%w: invalid recovered source fields", ErrInvalid)
	}
	filename, contentType, err := normalizeFilename(source.Filename)
	if err != nil || filename != source.Filename || contentType != source.ContentType {
		return fmt.Errorf("%w: invalid recovered source filename or content type", ErrInvalid)
	}
	digest := sha256.Sum256(content)
	if hex.EncodeToString(digest[:]) != source.SHA256 || !validSHA256(source.SHA256) {
		return ErrSourceDigestMismatch
	}
	for _, value := range []string{source.ID, source.CounterpartyHint, source.ProjectID, source.AgreementID} {
		if normalized, err := normalizeLabel(value, 160); err != nil || normalized != value {
			return fmt.Errorf("%w: invalid recovered source metadata", ErrInvalid)
		}
	}
	return nil
}

func validRecoveredSyntheticAssertion(source Source, assertion Assertion, span Span) bool {
	if assertion.ID == "" || len(assertion.ID) > 128 || assertion.Version <= 0 || assertion.OwnerValidation != "accepted_by_owner" ||
		assertion.SourceID != source.ID || assertion.SourceSHA256 != source.SHA256 || assertion.EvidenceSpanID != span.ID ||
		span.SourceID != source.ID || span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(source.content) ||
		span.ID == "" || span.Quote == "" || !utf8.ValidString(span.Quote) || !utf8.Valid(source.content[:span.StartByte]) ||
		!utf8.Valid(source.content[:span.EndByte]) || string(source.content[span.StartByte:span.EndByte]) != span.Quote ||
		span.CreatedAt.IsZero() || assertion.RecordedAt.IsZero() ||
		(source.ProjectID != "" && assertion.ProjectID != source.ProjectID) ||
		(source.AgreementID != "" && assertion.AgreementID != source.AgreementID) {
		return false
	}
	if normalize, err := normalizeRequiredText(assertion.Predicate, 120); err != nil || normalize != assertion.Predicate {
		return false
	}
	if normalize, err := normalizeRequiredText(assertion.Value, 1000); err != nil || normalize != assertion.Value {
		return false
	}
	for _, value := range []string{assertion.ID, assertion.ProjectID, assertion.AgreementID, assertion.SupersedesAssertion, assertion.EvidenceSpanID} {
		if normalized, err := normalizeLabel(value, 160); err != nil || normalized != value {
			return false
		}
	}
	if validateDateWindow(assertion.ValidFrom, assertion.ValidUntil) != nil {
		return false
	}
	return true
}
