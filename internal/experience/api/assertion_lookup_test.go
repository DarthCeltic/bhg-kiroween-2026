package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestAssertionLookupReturnsExactCurrentMetadataWithoutQuoteByDefault(t *testing.T) {
	store := evidence.NewStore()
	sourceText := "Synthetic agreement. The monthly cap is USD 400. Reviewed ✅."
	quote := "The monthly cap is USD 400."
	source, assertion := createContextPacketTestAssertion(t, store, sourceText, quote, "Monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
	initialHistoryCount := len(store.Overview().History)
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler, closeHandler := assertionLookupTestHandler(store, authorizer)
	defer closeHandler()

	response := lookupAssertion(t, handler, assertion.ID, "effective_date=2026-11-03")
	if response.Code != http.StatusOK {
		t.Fatalf("GET assertion lookup = %d %s, want 200", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
	var result assertionContextLookupResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode assertion lookup: %v", err)
	}
	quoteDigest := sha256.Sum256([]byte(quote))
	assertionDigest, err := digestAssertion(assertion)
	if err != nil {
		t.Fatalf("digestAssertion() error = %v", err)
	}
	if result.Boundary != "process_session_only" || result.EffectiveDate != "2026-11-03" || !result.Current || result.Conflict {
		t.Errorf("lookup status = boundary %q/date %q/current %t/conflict %t", result.Boundary, result.EffectiveDate, result.Current, result.Conflict)
	}
	if result.Assertion.ID != assertion.ID || result.Assertion.Version != assertion.Version || result.Assertion.AssertionSHA256 != assertionDigest {
		t.Errorf("assertion provenance = %+v, want exact assertion id/version/digest", result.Assertion)
	}
	if result.Source.ID != source.ID || result.Source.SHA256 != source.SHA256 || result.Source.ByteLength != len(sourceText) {
		t.Errorf("source provenance = %+v, want exact source id/digest/byte length", result.Source)
	}
	if result.EvidenceSpan.ID != assertion.EvidenceSpanID || result.EvidenceSpan.StartByte != strings.Index(sourceText, quote) ||
		result.EvidenceSpan.EndByte != strings.Index(sourceText, quote)+len([]byte(quote)) || result.EvidenceSpan.QuoteSHA256 != hex.EncodeToString(quoteDigest[:]) ||
		result.EvidenceSpan.QuoteIncluded || result.EvidenceSpan.Quote != "" {
		t.Errorf("span provenance = %+v, want exact byte anchor and quote digest with no quote", result.EvidenceSpan)
	}
	if strings.Contains(response.Body.String(), sourceText) || strings.Contains(response.Body.String(), quote) {
		t.Errorf("default response disclosed source text/quote: %s", response.Body.String())
	}
	if !result.NoExternalSend || authorizer.calls != 1 {
		t.Errorf("external-send/call status = %t/%d, want no send and one owner authorization", result.NoExternalSend, authorizer.calls)
	}
	if got := len(store.Overview().History); got != initialHistoryCount {
		t.Errorf("lookup changed evidence history length from %d to %d", initialHistoryCount, got)
	}
}

func TestAssertionLookupIncludesOnlyExplicitlyRequestedQuote(t *testing.T) {
	store := evidence.NewStore()
	quote := "Synthetic term: seven days."
	_, assertion := createContextPacketTestAssertion(t, store, "Intro. "+quote+" Closing.", quote, "Notice period", "seven days", "2026-01-01", "2027-01-01", "")
	handler, closeHandler := assertionLookupTestHandler(store, &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()})
	defer closeHandler()

	response := lookupAssertion(t, handler, assertion.ID, "effective_date=2026-11-03&include_quote=true")
	if response.Code != http.StatusOK {
		t.Fatalf("GET assertion lookup(include_quote=true) = %d %s, want 200", response.Code, response.Body.String())
	}
	var result assertionContextLookupResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode assertion lookup: %v", err)
	}
	if !result.EvidenceSpan.QuoteIncluded || result.EvidenceSpan.Quote != quote {
		t.Errorf("explicit quote result = %+v, want exactly the selected span", result.EvidenceSpan)
	}
}

func TestAssertionLookupRechecksCurrentEvidenceBeforeReturning(t *testing.T) {
	store := evidence.NewStore()
	baseline, assertion := createContextPacketTestAssertion(t, store, "Synthetic cap USD 400.", "Synthetic cap USD 400.", "Monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
	span := store.Overview().Spans[0]
	digest, err := digestAssertion(assertion)
	if err != nil {
		t.Fatalf("digestAssertion() error = %v", err)
	}
	date := time.Date(2026, time.November, 3, 0, 0, 0, 0, time.UTC)
	if !lookupAssertionStillCurrent(store, assertion, digest, baseline, span, date) {
		t.Fatal("lookupAssertionStillCurrent() = false before a change, want true")
	}
	driftedSource := baseline
	driftedSource.SHA256 = strings.Repeat("0", 64)
	if lookupAssertionStillCurrent(store, assertion, digest, driftedSource, span, date) {
		t.Error("lookupAssertionStillCurrent(source digest changed) = true, want false")
	}
	driftedSpan := span
	driftedSpan.EndByte--
	if lookupAssertionStillCurrent(store, assertion, digest, baseline, driftedSpan, date) {
		t.Error("lookupAssertionStillCurrent(source span changed) = true, want false")
	}
	comparison, err := store.ImportWithScope([]byte("Synthetic changed agreement."), "comparison.txt", "text/plain", "Synthetic client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(comparison) error = %v", err)
	}
	if _, err := store.PlaceAssertionReviewHold(baseline.ID, comparison.ID, assertion.ID, assertion.Version); err != nil {
		t.Fatalf("PlaceAssertionReviewHold() error = %v", err)
	}
	if lookupAssertionStillCurrent(store, assertion, digest, baseline, span, date) {
		t.Fatal("lookupAssertionStillCurrent() = true after review hold, want false")
	}
}

func TestAssertionLookupValidatesSourceDigestAndExactSpanBytes(t *testing.T) {
	store := evidence.NewStore()
	sourceText := "Synthetic agreement. The monthly cap is USD 400."
	quote := "The monthly cap is USD 400."
	source, _ := createContextPacketTestAssertion(t, store, sourceText, quote, "Monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
	detail, err := store.Detail(source.ID)
	if err != nil {
		t.Fatalf("evidence.Store.Detail(%q) error = %v, want nil", source.ID, err)
	}
	span := store.Overview().Spans[0]
	if !assertionLookupSpanMatchesSource(detail.Source, detail.Text, span) {
		t.Fatal("assertionLookupSpanMatchesSource(valid source, valid span) = false, want true")
	}

	wrongSpan := span
	wrongSpan.StartByte++
	if assertionLookupSpanMatchesSource(detail.Source, detail.Text, wrongSpan) {
		t.Error("assertionLookupSpanMatchesSource(shifted span) = true, want false")
	}
	mutatedSourceText := "X" + detail.Text[1:]
	if assertionLookupSpanMatchesSource(detail.Source, mutatedSourceText, span) {
		t.Error("assertionLookupSpanMatchesSource(source text with same-length digest drift) = true, want false")
	}
}

func TestAssertionLookupRequiresOwnerAuthorizationAndQualifiedBoundary(t *testing.T) {
	store := evidence.NewStore()
	_, assertion := createContextPacketTestAssertion(t, store, "Synthetic term: seven days.", "Synthetic term: seven days.", "Notice period", "seven days", "2026-01-01", "2027-01-01", "")

	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), err: http.ErrNoCookie}
	handler, closeHandler := assertionLookupTestHandler(store, authorizer)
	response := lookupAssertion(t, handler, assertion.ID, "effective_date=2026-11-03")
	closeHandler()
	if response.Code != http.StatusConflict || authorizer.calls != 1 {
		t.Fatalf("owner authorization failure = %d/calls %d, want 409/1", response.Code, authorizer.calls)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control on owner-gate denial = %q, want no-store", got)
	}

	locked := unpackagedDevelopmentSecurityBoundary()
	lockedHandler, closeLockedHandler := assertionLookupTestHandler(store, &fakeSensitiveOwnerActionAuthorizer{status: locked})
	defer closeLockedHandler()
	response = lookupAssertion(t, lockedHandler, assertion.ID, "effective_date=2026-11-03")
	if response.Code != http.StatusConflict {
		t.Fatalf("unqualified owner boundary status = %d, want 409", response.Code)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control on unqualified owner-gate denial = %q, want no-store", got)
	}
}

func TestAssertionLookupRejectsInvalidDateQueryAndUnknownIDs(t *testing.T) {
	store := evidence.NewStore()
	_, assertion := createContextPacketTestAssertion(t, store, "Synthetic term: seven days.", "Synthetic term: seven days.", "Notice period", "seven days", "2026-01-01", "2027-01-01", "")
	handler, closeHandler := assertionLookupTestHandler(store, &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()})
	defer closeHandler()

	for _, test := range []struct {
		name  string
		id    string
		query string
		want  int
	}{
		{name: "missing date", id: assertion.ID, query: "", want: http.StatusBadRequest},
		{name: "invalid calendar date", id: assertion.ID, query: "effective_date=2026-02-30", want: http.StatusBadRequest},
		{name: "duplicate date", id: assertion.ID, query: "effective_date=2026-11-03&effective_date=2026-11-04", want: http.StatusBadRequest},
		{name: "unknown query", id: assertion.ID, query: "effective_date=2026-11-03&search=cap", want: http.StatusBadRequest},
		{name: "invalid quote flag", id: assertion.ID, query: "effective_date=2026-11-03&include_quote=1", want: http.StatusBadRequest},
		{name: "oversized id", id: strings.Repeat("x", 129), query: "effective_date=2026-11-03", want: http.StatusBadRequest},
		{name: "unknown id", id: "missing-assertion", query: "effective_date=2026-11-03", want: http.StatusNotFound},
		{name: "outside validity window", id: assertion.ID, query: "effective_date=2028-01-01", want: http.StatusConflict},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := lookupAssertion(t, handler, test.id, test.query)
			if response.Code != test.want {
				t.Errorf("lookup status = %d %s, want %d", response.Code, response.Body.String(), test.want)
			}
		})
	}
}

func TestAssertionLookupRejectsMalformedRawQueryEncoding(t *testing.T) {
	store := evidence.NewStore()
	_, assertion := createContextPacketTestAssertion(t, store, "Synthetic term: seven days.", "Synthetic term: seven days.", "Notice period", "seven days", "2026-01-01", "2027-01-01", "")
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler, closeHandler := assertionLookupTestHandler(store, authorizer)
	defer closeHandler()

	request := localWriteRequest(http.MethodGet, "/api/v1/context/assertions/"+assertion.ID, "")
	request.URL.RawQuery = "effective_date=2026-11-03&%zz=private"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "query string is malformed") {
		t.Fatalf("assertion lookup with malformed raw query = %d %s, want 400", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "private") || authorizer.calls != 1 || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("malformed assertion query response leaked data or skipped policy: body=%s auth=%d cache=%q", response.Body.String(), authorizer.calls, response.Header().Get("Cache-Control"))
	}
}

func TestAssertionLookupFailsClosedForRetractedHeldConflictingAndSupersededClaims(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*testing.T, *evidence.Store) evidence.Assertion
	}{
		{
			name: "retracted",
			setup: func(t *testing.T, store *evidence.Store) evidence.Assertion {
				_, assertion := createContextPacketTestAssertion(t, store, "Synthetic cap USD 400.", "Synthetic cap USD 400.", "Monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
				if _, err := store.RetractAssertion(assertion.ID, assertion.Version); err != nil {
					t.Fatalf("RetractAssertion() error = %v", err)
				}
				return assertion
			},
		},
		{
			name: "held",
			setup: func(t *testing.T, store *evidence.Store) evidence.Assertion {
				baseline, assertion := createContextPacketTestAssertion(t, store, "Synthetic cap USD 400.", "Synthetic cap USD 400.", "Monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
				comparison, err := store.ImportWithScope([]byte("Synthetic comparison."), "comparison.txt", "text/plain", "Synthetic client", "project-synthetic", "agreement-synthetic")
				if err != nil {
					t.Fatalf("ImportWithScope() error = %v", err)
				}
				if _, err := store.PlaceAssertionReviewHold(baseline.ID, comparison.ID, assertion.ID, assertion.Version); err != nil {
					t.Fatalf("PlaceAssertionReviewHold() error = %v", err)
				}
				return assertion
			},
		},
		{
			name: "conflicting",
			setup: func(t *testing.T, store *evidence.Store) evidence.Assertion {
				_, first := createContextPacketTestAssertion(t, store, "Synthetic cap USD 400.", "Synthetic cap USD 400.", "Monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
				createContextPacketTestAssertion(t, store, "Synthetic cap USD 500.", "Synthetic cap USD 500.", "Monthly cap", "USD 500", "2026-01-01", "2027-01-01", "")
				return first
			},
		},
		{
			name: "superseded",
			setup: func(t *testing.T, store *evidence.Store) evidence.Assertion {
				_, original := createContextPacketTestAssertion(t, store, "Synthetic cap USD 400.", "Synthetic cap USD 400.", "Monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
				createContextPacketTestAssertion(t, store, "Amended synthetic cap USD 500.", "Amended synthetic cap USD 500.", "Monthly cap", "USD 500", "2026-01-01", "2027-01-01", original.ID)
				return original
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := evidence.NewStore()
			assertion := test.setup(t, store)
			handler, closeHandler := assertionLookupTestHandler(store, &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()})
			defer closeHandler()
			response := lookupAssertion(t, handler, assertion.ID, "effective_date=2026-11-03")
			if response.Code != http.StatusConflict {
				t.Errorf("lookup status = %d %s, want 409", response.Code, response.Body.String())
			}
		})
	}
}

func assertionLookupTestHandler(store *evidence.Store, authorizer *fakeSensitiveOwnerActionAuthorizer) (http.Handler, func()) {
	raw := newHandlerWithSensitiveOwnerActionAuthorizer(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, authorizer)
	closeable, ok := raw.(*closeableHandler)
	if !ok {
		panic("test handler does not expose its API instance")
	}
	mux := http.NewServeMux()
	closeable.api.registerAssertionLookupRoutes(mux)
	return closeable.api.localOnly(mux, "127.0.0.1:8787", "http://127.0.0.1:5173"), closeable.Close
}

func TestProductionRouterMountsAssertionLookupBehindOwnerGate(t *testing.T) {
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	raw := newHandlerWithSensitiveOwnerActionAuthorizer(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil, authorizer)
	closeable, ok := raw.(*closeableHandler)
	if !ok {
		t.Fatal("test handler does not expose its API instance")
	}
	t.Cleanup(closeable.Close)

	mux := http.NewServeMux()
	registerAPIRoutes(mux, closeable.api)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/context/assertions/not-in-session?effective_date=2026-11-04", ""))
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "assertion ID was not found") {
		t.Fatalf("production assertion lookup route = %d %s, want mounted owner-gated route with missing assertion", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("production assertion lookup Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
	if authorizer.calls != 1 {
		t.Errorf("production assertion lookup owner authorization calls = %d, want 1", authorizer.calls)
	}
}

func lookupAssertion(t *testing.T, handler http.Handler, assertionID, query string) *httptest.ResponseRecorder {
	t.Helper()
	path := "/api/v1/context/assertions/" + assertionID
	if query != "" {
		path += "?" + query
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodGet, path, ""))
	return response
}
