package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
)

type assertionContextLookupAssertion struct {
	ID              string    `json:"id"`
	Version         int       `json:"version"`
	ProjectID       string    `json:"project_id,omitempty"`
	AgreementID     string    `json:"agreement_id,omitempty"`
	Predicate       string    `json:"predicate"`
	Value           string    `json:"value"`
	OwnerValidation string    `json:"owner_validation"`
	ValidFrom       string    `json:"valid_from,omitempty"`
	ValidUntil      string    `json:"valid_until,omitempty"`
	RecordedAt      time.Time `json:"recorded_at"`
	EvidenceSpanID  string    `json:"evidence_span_id"`
	AssertionSHA256 string    `json:"assertion_sha256"`
}

type assertionContextLookupSource struct {
	ID              string `json:"source_id"`
	Filename        string `json:"filename"`
	ContentType     string `json:"content_type"`
	ByteLength      int    `json:"byte_length"`
	SHA256          string `json:"source_sha256"`
	ExtractionState string `json:"extraction_state"`
}

type assertionContextLookupSpan struct {
	ID            string `json:"span_id"`
	SourceID      string `json:"source_id"`
	StartByte     int    `json:"start_byte"`
	EndByte       int    `json:"end_byte"`
	QuoteSHA256   string `json:"quote_sha256"`
	QuoteIncluded bool   `json:"quote_included"`
	Quote         string `json:"quote,omitempty"`
}

type assertionContextLookupResponse struct {
	Boundary       string                          `json:"data_boundary"`
	EffectiveDate  string                          `json:"effective_date"`
	Current        bool                            `json:"current_for_effective_date"`
	Conflict       bool                            `json:"conflict"`
	Assertion      assertionContextLookupAssertion `json:"assertion"`
	Source         assertionContextLookupSource    `json:"source"`
	EvidenceSpan   assertionContextLookupSpan      `json:"evidence_span"`
	TrustBoundary  string                          `json:"assertion_trust_boundary"`
	QuoteBoundary  string                          `json:"quote_trust_boundary"`
	NoExternalSend bool                            `json:"no_external_send"`
}

// registerAssertionLookupRoutes adds the exact-ID, read-only F10 context lookup.
// The outer route is owner-gated and marks even denial responses as non-cacheable.
func (h *Handler) registerAssertionLookupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/context/assertions/{assertionID}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.requireSensitiveAuthorizationFor(h.lookupCurrentAssertion)(w, r)
	})
}

func (h *Handler) lookupCurrentAssertion(w http.ResponseWriter, r *http.Request) {
	if h.evidence == nil {
		writeError(w, http.StatusServiceUnavailable, "session evidence is unavailable")
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, http.StatusBadRequest, "query string is malformed")
		return
	}
	for key := range query {
		if key != "effective_date" && key != "include_quote" {
			writeError(w, http.StatusBadRequest, "use only effective_date and optional include_quote")
			return
		}
	}
	effectiveDates := query["effective_date"]
	if len(effectiveDates) != 1 {
		writeError(w, http.StatusBadRequest, "effective_date must be one exact ISO calendar date")
		return
	}
	effectiveDate, err := time.Parse("2006-01-02", effectiveDates[0])
	if err != nil || effectiveDate.Format("2006-01-02") != effectiveDates[0] {
		writeError(w, http.StatusBadRequest, "effective_date must be one exact ISO calendar date")
		return
	}
	includeQuote := false
	if values, exists := query["include_quote"]; exists {
		if len(values) != 1 || (values[0] != "true" && values[0] != "false") {
			writeError(w, http.StatusBadRequest, "include_quote must be true or false and appear once")
			return
		}
		includeQuote = values[0] == "true"
	}
	assertionID := r.PathValue("assertionID")
	if assertionID == "" || len(assertionID) > 128 || strings.TrimSpace(assertionID) != assertionID {
		writeError(w, http.StatusBadRequest, "choose one exact assertion ID")
		return
	}

	overview := h.evidence.Overview()
	var assertion evidence.Assertion
	assertionMatches := 0
	for _, candidate := range overview.Assertions {
		if candidate.ID == assertionID {
			assertion = candidate
			assertionMatches++
		}
	}
	if assertionMatches == 0 {
		writeError(w, http.StatusNotFound, "assertion ID was not found in this session")
		return
	}
	if assertionMatches != 1 {
		writeError(w, http.StatusConflict, "assertion ID is ambiguous in the current session")
		return
	}
	if assertion.OwnerValidation != "accepted_by_owner" {
		writeError(w, http.StatusConflict, "only an owner-accepted interpretation can be looked up")
		return
	}
	for _, retraction := range overview.AssertionRetractions {
		if retraction.AssertionID == assertion.ID && retraction.AssertionVersion == assertion.Version {
			writeError(w, http.StatusConflict, "assertion is retracted and is unavailable for current context")
			return
		}
	}
	for _, hold := range overview.AssertionReviewHolds {
		if hold.AssertionID == assertion.ID && hold.AssertionVersion == assertion.Version && hold.Status == "active" {
			writeError(w, http.StatusConflict, "assertion is held for owner review")
			return
		}
	}

	currentAssertions, conflict := evidence.CurrentAssertionsForDateInScope(
		overview.Assertions,
		evidence.AssertionScope{ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID},
		assertion.Predicate,
		effectiveDate,
		overview.AssertionRetractions,
	)
	if conflict {
		writeError(w, http.StatusConflict, "assertion has an unresolved conflict on the effective date")
		return
	}
	current := false
	for _, candidate := range currentAssertions {
		if candidate.ID == assertion.ID && candidate.Version == assertion.Version {
			current = true
			break
		}
	}
	if !current {
		writeError(w, http.StatusConflict, "assertion is not current on the effective date")
		return
	}

	source, sourceExists := findSourceInOverview(overview.Sources, assertion.SourceID)
	if !sourceExists || source.ExtractionState != "extracted" || source.SHA256 != assertion.SourceSHA256 {
		writeError(w, http.StatusConflict, "assertion source version is unavailable, not extracted, or changed")
		return
	}
	sourceDetail, detailErr := h.evidence.Detail(source.ID)
	if detailErr != nil || sourceDetail.Source.ID != source.ID || sourceDetail.Source.Filename != source.Filename ||
		sourceDetail.Source.ContentType != source.ContentType || sourceDetail.Source.ByteLength != source.ByteLength ||
		sourceDetail.Source.SHA256 != source.SHA256 || sourceDetail.Source.ExtractionState != source.ExtractionState {
		writeError(w, http.StatusConflict, "assertion source version is unavailable or changed")
		return
	}
	span, spanExists := findSpanInOverview(overview.Spans, assertion.EvidenceSpanID)
	if !spanExists || span.SourceID != source.ID || span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > source.ByteLength {
		writeError(w, http.StatusConflict, "assertion evidence span is unavailable or invalid")
		return
	}
	if !assertionLookupSpanMatchesSource(sourceDetail.Source, sourceDetail.Text, span) {
		writeError(w, http.StatusConflict, "assertion evidence span does not match its exact UTF-8 source byte range")
		return
	}
	assertionDigest, err := digestAssertion(assertion)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not bind the assertion digest")
		return
	}
	if !lookupAssertionStillCurrent(h.evidence, assertion, assertionDigest, source, span, effectiveDate) {
		writeError(w, http.StatusConflict, "assertion or evidence changed during lookup; refresh and review the exact current version")
		return
	}
	quoteDigest := sha256.Sum256([]byte(span.Quote))
	response := assertionContextLookupResponse{
		Boundary:      "process_session_only",
		EffectiveDate: effectiveDates[0],
		Current:       true,
		Conflict:      false,
		Assertion: assertionContextLookupAssertion{
			ID: assertion.ID, Version: assertion.Version, ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID,
			Predicate: assertion.Predicate, Value: assertion.Value, OwnerValidation: assertion.OwnerValidation,
			ValidFrom: assertion.ValidFrom, ValidUntil: assertion.ValidUntil, RecordedAt: assertion.RecordedAt,
			EvidenceSpanID: span.ID, AssertionSHA256: assertionDigest,
		},
		Source: assertionContextLookupSource{
			ID: source.ID, Filename: source.Filename, ContentType: source.ContentType, ByteLength: source.ByteLength,
			SHA256: source.SHA256, ExtractionState: source.ExtractionState,
		},
		EvidenceSpan: assertionContextLookupSpan{
			ID: span.ID, SourceID: span.SourceID, StartByte: span.StartByte, EndByte: span.EndByte,
			QuoteSHA256: hex.EncodeToString(quoteDigest[:]), QuoteIncluded: includeQuote,
		},
		TrustBoundary:  "owner-recorded interpretation; not independent proof, truth, legal authority, or permission",
		QuoteBoundary:  "untrusted imported source text",
		NoExternalSend: true,
	}
	if includeQuote {
		response.EvidenceSpan.Quote = span.Quote
	}
	writeJSON(w, http.StatusOK, response)
}

func findSourceInOverview(sources []evidence.Source, sourceID string) (evidence.Source, bool) {
	var found evidence.Source
	matches := 0
	for _, source := range sources {
		if source.ID == sourceID {
			found = source
			matches++
		}
	}
	return found, matches == 1
}

func findSpanInOverview(spans []evidence.Span, spanID string) (evidence.Span, bool) {
	var found evidence.Span
	matches := 0
	for _, span := range spans {
		if span.ID == spanID {
			found = span
			matches++
		}
	}
	return found, matches == 1
}

func assertionLookupSpanMatchesSource(source evidence.Source, sourceText string, span evidence.Span) bool {
	if source.ID == "" || span.SourceID != source.ID || !utf8.ValidString(sourceText) || !utf8.ValidString(span.Quote) {
		return false
	}
	sourceBytes := []byte(sourceText)
	if source.ByteLength != len(sourceBytes) || span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(sourceBytes) {
		return false
	}
	sourceDigest := sha256.Sum256(sourceBytes)
	if hex.EncodeToString(sourceDigest[:]) != source.SHA256 {
		return false
	}
	return bytes.Equal(sourceBytes[span.StartByte:span.EndByte], []byte(span.Quote))
}

func lookupAssertionStillCurrent(store *evidence.Store, assertion evidence.Assertion, expectedDigest string, source evidence.Source, span evidence.Span, effectiveDate time.Time) bool {
	latest := store.Overview()
	var latestAssertion evidence.Assertion
	assertionMatches := 0
	for _, candidate := range latest.Assertions {
		if candidate.ID == assertion.ID {
			latestAssertion = candidate
			assertionMatches++
		}
	}
	if assertionMatches != 1 || latestAssertion.Version != assertion.Version || latestAssertion.OwnerValidation != "accepted_by_owner" {
		return false
	}
	latestDigest, err := digestAssertion(latestAssertion)
	if err != nil || latestDigest != expectedDigest {
		return false
	}
	for _, retraction := range latest.AssertionRetractions {
		if retraction.AssertionID == assertion.ID && retraction.AssertionVersion == assertion.Version {
			return false
		}
	}
	for _, hold := range latest.AssertionReviewHolds {
		if hold.AssertionID == assertion.ID && hold.AssertionVersion == assertion.Version && hold.Status == "active" {
			return false
		}
	}
	currentAssertions, conflict := evidence.CurrentAssertionsForDateInScope(
		latest.Assertions,
		evidence.AssertionScope{ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID},
		assertion.Predicate,
		effectiveDate,
		latest.AssertionRetractions,
	)
	if conflict {
		return false
	}
	current := false
	for _, candidate := range currentAssertions {
		if candidate.ID == assertion.ID && candidate.Version == assertion.Version {
			current = true
			break
		}
	}
	if !current {
		return false
	}
	latestSource, sourceExists := findSourceInOverview(latest.Sources, source.ID)
	latestSpan, spanExists := findSpanInOverview(latest.Spans, span.ID)
	return sourceExists && spanExists && latestSource.SHA256 == source.SHA256 && latestSource.ByteLength == source.ByteLength &&
		latestSource.ExtractionState == source.ExtractionState && latestSpan.SourceID == span.SourceID &&
		latestSpan.StartByte == span.StartByte && latestSpan.EndByte == span.EndByte && latestSpan.Quote == span.Quote
}
