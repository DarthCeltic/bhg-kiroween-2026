package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// RegisterVerifiedSourceScopeClassificationRoutes adds the owner-gated,
// assertion-backed source classification route. The central API router must
// call this method when it adopts the subhandler.
func (h *Handler) RegisterVerifiedSourceScopeClassificationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/execution/source-frontier/import-unscoped",
		h.requireSensitiveAuthorizationFor(h.importSyntheticExecutionSourceUnscoped))
	mux.HandleFunc("POST /api/v1/execution/source-frontier/{sourceID}/verified-classification",
		h.requireSensitiveAuthorizationFor(h.classifyExecutionSourceScopeFromAcceptedAssertion))
}

type unscopedSyntheticSourceImportRequest struct {
	SourceID             string                   `json:"source_id"`
	ExtractionState      string                   `json:"extraction_state"`
	ConfirmSyntheticOnly bool                     `json:"confirm_synthetic_only"`
	ExpectedSourceSHA256 string                   `json:"expected_source_sha256"`
	ExpectedFilename     string                   `json:"expected_filename"`
	ExpectedContentType  string                   `json:"expected_content_type"`
	ExpectedCounterparty string                   `json:"expected_counterparty_hint"`
	ExpectedProjectID    string                   `json:"expected_project_id"`
	ExpectedAgreementID  string                   `json:"expected_agreement_id"`
	ExpectedAssertions   []sourceAssertionVersion `json:"expected_accepted_assertions"`
}

type sourceAssertionVersion struct {
	AssertionID string `json:"assertion_id"`
	Version     int    `json:"version"`
}

func (h *Handler) importSyntheticExecutionSourceUnscoped(w http.ResponseWriter, r *http.Request) {
	var request unscopedSyntheticSourceImportRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticOnly || (request.ExtractionState != "pending" && request.ExtractionState != "failed") {
		writeError(w, http.StatusBadRequest, "confirm a synthetic source and select its exact pending or failed extraction state")
		return
	}
	if request.SourceID == "" || !isSHA256Text(request.ExpectedSourceSHA256) || request.ExpectedFilename == "" ||
		request.ExpectedContentType == "" || request.ExpectedAssertions == nil {
		writeError(w, http.StatusBadRequest, "the exact source digest, metadata, and accepted-assertion version list are required")
		return
	}
	writer, ok := h.activity.(ExecutionSyntheticAssertionWriter)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "synthetic source and accepted-assertion synchronization is not configured in this build")
		return
	}
	if h.evidence == nil {
		writeError(w, http.StatusServiceUnavailable, "session evidence is unavailable; no source was copied")
		return
	}
	detail, err := h.evidence.Detail(request.SourceID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if request.ExpectedSourceSHA256 != detail.Source.SHA256 || request.ExpectedFilename != detail.Source.Filename ||
		request.ExpectedContentType != detail.Source.ContentType || request.ExpectedCounterparty != detail.Source.CounterpartyHint ||
		request.ExpectedProjectID != detail.Source.ProjectID || request.ExpectedAgreementID != detail.Source.AgreementID {
		writeError(w, http.StatusConflict, "the reviewed session source changed; refresh and confirm the exact metadata before copying it")
		return
	}
	sourceBytes := []byte(detail.Text)
	sourceDigest := sha256.Sum256(sourceBytes)
	if !utf8.Valid(sourceBytes) || len(sourceBytes) != detail.Source.ByteLength || hex.EncodeToString(sourceDigest[:]) != detail.Source.SHA256 {
		writeError(w, http.StatusConflict, "the exact session source bytes no longer match their reviewed digest; no source was copied")
		return
	}

	overview := h.evidence.Overview()
	spans := make(map[string]evidence.Span, len(overview.Spans))
	for _, span := range overview.Spans {
		spans[span.ID] = span
	}
	retracted := make(map[string]struct{}, len(overview.AssertionRetractions))
	for _, retraction := range overview.AssertionRetractions {
		retracted[assertionVersionKey(retraction.AssertionID, retraction.AssertionVersion)] = struct{}{}
	}
	activeHolds := make(map[string]struct{}, len(overview.AssertionReviewHolds))
	for _, hold := range overview.AssertionReviewHolds {
		if hold.Status == "active" {
			activeHolds[assertionVersionKey(hold.AssertionID, hold.AssertionVersion)] = struct{}{}
		}
	}
	assertions := make([]execution.SyntheticSessionAssertion, 0)
	for _, assertion := range overview.Assertions {
		if assertion.SourceID != detail.Source.ID || assertion.OwnerValidation != "accepted_by_owner" {
			continue
		}
		key := assertionVersionKey(assertion.ID, assertion.Version)
		if _, ok := retracted[key]; ok {
			continue
		}
		if _, ok := activeHolds[key]; ok {
			writeError(w, http.StatusConflict, "an accepted assertion on this source is held for owner review; no source was copied")
			return
		}
		if assertion.SourceSHA256 != detail.Source.SHA256 {
			writeError(w, http.StatusConflict, "an accepted assertion cites a changed source digest; no source was copied")
			return
		}
		span, exists := spans[assertion.EvidenceSpanID]
		if !exists || span.SourceID != detail.Source.ID || span.StartByte < 0 || span.EndByte <= span.StartByte ||
			span.EndByte > detail.Source.ByteLength || !assertionLookupSpanMatchesSource(detail.Source, detail.Text, span) {
			writeError(w, http.StatusConflict, "an accepted assertion has no current exact source span; no source was copied")
			return
		}
		assertions = append(assertions, execution.SyntheticSessionAssertion{
			AssertionID: assertion.ID, Version: assertion.Version, ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID,
			Predicate: assertion.Predicate, Value: assertion.Value, ValidFrom: assertion.ValidFrom, ValidUntil: assertion.ValidUntil,
			SupersedesAssertionID: assertion.SupersedesAssertion, OwnerValidation: assertion.OwnerValidation,
			EvidenceSpanID: span.ID, SpanStartByte: span.StartByte, SpanEndByte: span.EndByte, SpanQuote: span.Quote,
			SpanCreatedAt: span.CreatedAt.UTC().Format(time.RFC3339Nano), SourceID: assertion.SourceID,
			SourceSHA256: assertion.SourceSHA256, RecordedAt: assertion.RecordedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	actualRefs := make([]sourceAssertionVersion, 0, len(assertions))
	for _, assertion := range assertions {
		actualRefs = append(actualRefs, sourceAssertionVersion{AssertionID: assertion.AssertionID, Version: assertion.Version})
	}
	wantRefs := append([]sourceAssertionVersion(nil), request.ExpectedAssertions...)
	sortSourceAssertionVersions(actualRefs)
	sortSourceAssertionVersions(wantRefs)
	if len(actualRefs) != len(wantRefs) {
		writeError(w, http.StatusConflict, "the accepted assertion list changed after review; refresh before copying the source")
		return
	}
	for index := range actualRefs {
		if actualRefs[index] != wantRefs[index] || (index > 0 && wantRefs[index] == wantRefs[index-1]) {
			writeError(w, http.StatusConflict, "the accepted assertion list is duplicate, stale, or changed; refresh before copying the source")
			return
		}
	}
	source := execution.SyntheticSessionSource{
		SourceID: detail.Source.ID, Filename: detail.Source.Filename, ContentType: detail.Source.ContentType,
		Content: []byte(detail.Text), ByteLength: detail.Source.ByteLength, SHA256: detail.Source.SHA256,
		Counterparty: detail.Source.CounterpartyHint, ProjectID: "", AgreementID: "",
		CreatedAt: detail.Source.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
	result, err := writer.ImportSyntheticSessionSourceWithAssertions(r.Context(), source, assertions, request.ExtractionState, true)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrInvalidSyntheticSource):
			writeError(w, http.StatusBadRequest, "source sync requires valid pending/failed state and explicit synthetic-only confirmation")
		case errors.Is(err, execution.ErrInvalidSyntheticAssertion):
			writeError(w, http.StatusBadRequest, "assertion sync requires exact accepted source versions, spans, and explicit synthetic-only confirmation")
		case errors.Is(err, execution.ErrSyntheticSourceImportConflict):
			writeError(w, http.StatusConflict, "this source ID is already linked to different execution-ledger content or scope")
		case errors.Is(err, execution.ErrSyntheticAssertionImportConflict):
			writeError(w, http.StatusConflict, "this accepted assertion version is already linked to different evidence")
		case errors.Is(err, execution.ErrSyntheticAssertionDependencyRequired):
			writeError(w, http.StatusConflict, "the superseded assertion source must be linked first; no source was copied")
		case errors.Is(err, execution.ErrLedgerQuarantined), errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "execution source history is unavailable or invalid; no source was copied")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic unscoped source could not be synchronized")
		}
		return
	}
	if result.Source.SourceID != detail.Source.ID || result.Source.ExtractionState != request.ExtractionState ||
		result.Source.ProjectID != "" || result.Source.AgreementID != "" || !result.Source.SessionImported {
		writeError(w, http.StatusConflict, "the source was not retained as an unscoped pending/failed import; refresh before continuing")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func assertionVersionKey(assertionID string, version int) string {
	return assertionID + "\x00" + strconv.Itoa(version)
}

func sortSourceAssertionVersions(refs []sourceAssertionVersion) {
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].AssertionID == refs[j].AssertionID {
			return refs[i].Version < refs[j].Version
		}
		return refs[i].AssertionID < refs[j].AssertionID
	})
}

type verifiedSourceScopeClassificationRequest struct {
	AssertionID       string `json:"assertion_id"`
	AssertionVersion  int    `json:"assertion_version"`
	ConfirmExactScope bool   `json:"confirm_exact_assertion_scope"`
}

type verifiedSourceScopeProof struct {
	Basis                 string    `json:"basis"`
	ClassifiedSourceID    string    `json:"classified_source_id"`
	ClassifiedSourceSHA   string    `json:"classified_source_sha256"`
	AssertionID           string    `json:"assertion_id"`
	AssertionVersion      int       `json:"assertion_version"`
	AssertionSHA256       string    `json:"assertion_sha256"`
	ProjectID             string    `json:"project_id"`
	AgreementID           string    `json:"agreement_id,omitempty"`
	EvidenceSourceID      string    `json:"evidence_source_id"`
	EvidenceSourceSHA     string    `json:"evidence_source_sha256"`
	EvidenceSpanID        string    `json:"evidence_span_id"`
	EvidenceSpanStartByte int       `json:"evidence_span_start_byte"`
	EvidenceSpanEndByte   int       `json:"evidence_span_end_byte"`
	EvidenceSpanSHA256    string    `json:"evidence_span_sha256"`
	ValidFrom             string    `json:"valid_from,omitempty"`
	ValidUntil            string    `json:"valid_until,omitempty"`
	CheckedAt             time.Time `json:"checked_at"`
	ProofSHA256           string    `json:"proof_sha256"`
}

type verifiedSourceScopeClassificationResponse struct {
	Source execution.SourceFrontierEntry `json:"source"`
	Proof  verifiedSourceScopeProof      `json:"scope_proof"`
}

type verifiedSourceScopeProofMaterial struct {
	Basis                 string    `json:"basis"`
	ClassifiedSourceID    string    `json:"classified_source_id"`
	ClassifiedSourceSHA   string    `json:"classified_source_sha256"`
	AssertionID           string    `json:"assertion_id"`
	AssertionVersion      int       `json:"assertion_version"`
	AssertionSHA256       string    `json:"assertion_sha256"`
	ProjectID             string    `json:"project_id"`
	AgreementID           string    `json:"agreement_id,omitempty"`
	EvidenceSourceID      string    `json:"evidence_source_id"`
	EvidenceSourceSHA     string    `json:"evidence_source_sha256"`
	EvidenceSpanID        string    `json:"evidence_span_id"`
	EvidenceSpanStartByte int       `json:"evidence_span_start_byte"`
	EvidenceSpanEndByte   int       `json:"evidence_span_end_byte"`
	EvidenceSpanSHA256    string    `json:"evidence_span_sha256"`
	ValidFrom             string    `json:"valid_from,omitempty"`
	ValidUntil            string    `json:"valid_until,omitempty"`
	CheckedAt             time.Time `json:"checked_at"`
}

func (h *Handler) classifyExecutionSourceScopeFromAcceptedAssertion(w http.ResponseWriter, r *http.Request) {
	var request verifiedSourceScopeClassificationRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.AssertionID == "" || request.AssertionVersion < 1 {
		writeError(w, http.StatusBadRequest, "select an exact accepted assertion ID and version")
		return
	}
	if !request.ConfirmExactScope {
		writeError(w, http.StatusBadRequest, "confirm that this pending or failed source belongs to the selected assertion's exact project and agreement scope")
		return
	}
	writer, ok := h.activity.(ExecutionSourceFrontierReader)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "execution source classification is not configured in this build")
		return
	}
	proofWriter, ok := h.activity.(ExecutionSourceScopeProofManager)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "trusted source-scope proof receipts are not configured; source scope remains unclassified")
		return
	}
	if h.evidence == nil {
		writeError(w, http.StatusServiceUnavailable, "current assertion evidence is unavailable; source scope remains unclassified")
		return
	}

	h.sourceScopeProofMu.Lock()
	defer h.sourceScopeProofMu.Unlock()
	sourceID := r.PathValue("sourceID")
	snapshot, err := writer.ListUnresolvedSourceFrontier(r.Context())
	if err != nil {
		writeSourceScopeFrontierReadError(w, err)
		return
	}
	frontierSource, found := findUnresolvedSource(snapshot, sourceID)
	if !found {
		writeError(w, http.StatusNotFound, "pending or failed source was not found in the execution ledger")
		return
	}
	if !frontierSource.SessionImported || frontierSource.Tombstoned {
		writeError(w, http.StatusConflict, "only a current imported session source can receive this classification")
		return
	}
	if frontierSource.ExtractionState != "pending" && frontierSource.ExtractionState != "failed" {
		writeError(w, http.StatusConflict, "source classification does not change extraction state; only pending or failed sources are eligible")
		return
	}

	checkedAt := time.Now().UTC()
	var proof verifiedSourceScopeProof
	var classified execution.SourceFrontierEntry
	err = h.evidence.WithCurrentAcceptedAssertionScopeProof(request.AssertionID, request.AssertionVersion, checkedAt, func(current evidence.CurrentAssertionScopeProof) error {
		proof = verifiedSourceScopeProof{
			Basis: "current_owner_accepted_assertion_scope", ClassifiedSourceID: sourceID,
			ClassifiedSourceSHA: frontierSource.SourceSHA256, AssertionID: current.AssertionID,
			AssertionVersion: current.AssertionVersion, AssertionSHA256: current.AssertionSHA256,
			ProjectID: current.ProjectID, AgreementID: current.AgreementID,
			EvidenceSourceID: current.SourceID, EvidenceSourceSHA: current.SourceSHA256,
			EvidenceSpanID: current.SpanID, EvidenceSpanStartByte: current.SpanStartByte,
			EvidenceSpanEndByte: current.SpanEndByte, EvidenceSpanSHA256: current.SpanSHA256,
			ValidFrom: current.ValidFrom, ValidUntil: current.ValidUntil, CheckedAt: checkedAt,
		}
		material := verifiedSourceScopeProofMaterial{
			Basis: proof.Basis, ClassifiedSourceID: proof.ClassifiedSourceID,
			ClassifiedSourceSHA: proof.ClassifiedSourceSHA, AssertionID: proof.AssertionID, AssertionVersion: proof.AssertionVersion,
			AssertionSHA256: proof.AssertionSHA256, ProjectID: proof.ProjectID, AgreementID: proof.AgreementID,
			EvidenceSourceID: proof.EvidenceSourceID, EvidenceSourceSHA: proof.EvidenceSourceSHA,
			EvidenceSpanID: proof.EvidenceSpanID, EvidenceSpanStartByte: proof.EvidenceSpanStartByte,
			EvidenceSpanEndByte: proof.EvidenceSpanEndByte, EvidenceSpanSHA256: proof.EvidenceSpanSHA256,
			ValidFrom: proof.ValidFrom, ValidUntil: proof.ValidUntil, CheckedAt: proof.CheckedAt,
		}
		encoded, marshalErr := json.Marshal(material)
		if marshalErr != nil {
			return marshalErr
		}
		digest := sha256.Sum256(encoded)
		proof.ProofSHA256 = hex.EncodeToString(digest[:])
		classified, err = proofWriter.ClassifyUnresolvedSourceScopeWithProof(r.Context(), sourceID, execution.SourceScopeProof{
			ClassifiedSourceID: sourceID, ClassifiedSourceSHA256: frontierSource.SourceSHA256,
			AssertionID: proof.AssertionID, AssertionVersion: proof.AssertionVersion, AssertionSHA256: proof.AssertionSHA256,
			ProjectID: proof.ProjectID, AgreementID: proof.AgreementID,
			SourceID: proof.EvidenceSourceID, SourceSHA256: proof.EvidenceSourceSHA,
			SpanID: proof.EvidenceSpanID, SpanStartByte: proof.EvidenceSpanStartByte,
			SpanEndByte: proof.EvidenceSpanEndByte, SpanSHA256: proof.EvidenceSpanSHA256,
			ValidFrom: proof.ValidFrom, ValidUntil: proof.ValidUntil, CheckedAt: proof.CheckedAt,
		})
		return err
	})
	if err != nil {
		switch {
		case errors.Is(err, evidence.ErrScopeProofAssertionNotFound):
			writeError(w, http.StatusNotFound, "the selected accepted assertion was not found")
		case errors.Is(err, evidence.ErrScopeProofNotCurrent):
			writeSourceScopeAssertionNotCurrentError(w, err)
		case errors.Is(err, execution.ErrInvalidSourceScopeProof):
			writeError(w, http.StatusConflict, "the exact source, assertion, span, or scope proof changed; no classification was accepted")
		case errors.Is(err, execution.ErrInvalidSourceScope):
			writeError(w, http.StatusConflict, "the accepted assertion does not contain a classifiable project/agreement scope")
		case errors.Is(err, execution.ErrSourceFrontierNotFound):
			writeError(w, http.StatusNotFound, "pending or failed source was not found")
		case errors.Is(err, execution.ErrSourceFrontierNotClassifiable):
			writeError(w, http.StatusConflict, "source extraction changed before classification; no extraction failure was cleared")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; source scope remains unchanged")
		case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "execution source-scope history is invalid; no classification was accepted")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "source scope classification could not be recorded")
		}
		return
	}
	if classified.SourceID != sourceID || classified.ExtractionState != frontierSource.ExtractionState ||
		classified.ProjectID != proof.ProjectID || classified.AgreementID != proof.AgreementID ||
		classified.ClassificationVersion < 1 || classified.ScopeProofReceiptID == "" || classified.ScopeProofStatus != "recorded" {
		writeError(w, http.StatusConflict, "the source scope or extraction state changed during classification; refresh the frontier before continuing")
		return
	}
	writeJSON(w, http.StatusOK, verifiedSourceScopeClassificationResponse{Source: classified, Proof: proof})
}

func writeSourceScopeAssertionNotCurrentError(w http.ResponseWriter, err error) {
	switch {
	case strings.Contains(err.Error(), "assertion_retracted"):
		writeError(w, http.StatusConflict, "the selected assertion is retracted; source scope remains unclassified")
	case strings.Contains(err.Error(), "assertion_held"):
		writeError(w, http.StatusConflict, "the selected assertion is held for owner review; source scope remains unclassified")
	case strings.Contains(err.Error(), "assertion_conflict"):
		writeError(w, http.StatusConflict, "the selected assertion has a current unresolved conflict; source scope remains unclassified")
	case strings.Contains(err.Error(), "assertion_not_current"):
		writeError(w, http.StatusConflict, "the selected assertion is superseded or outside its valid dates; source scope remains unclassified")
	case strings.Contains(err.Error(), "source_mismatch") || strings.Contains(err.Error(), "source_missing"):
		writeError(w, http.StatusConflict, "the assertion's exact extracted source is unavailable or changed; source scope remains unclassified")
	case strings.Contains(err.Error(), "span_mismatch"):
		writeError(w, http.StatusConflict, "the assertion's exact evidence span is unavailable or changed; source scope remains unclassified")
	case strings.Contains(err.Error(), "scope_mismatch"):
		writeError(w, http.StatusConflict, "the selected assertion does not prove this exact project/agreement scope")
	default:
		writeError(w, http.StatusConflict, "the selected assertion version is ambiguous or stale; source scope remains unclassified")
	}
}

func findUnresolvedSource(snapshot execution.SourceFrontierSnapshot, sourceID string) (execution.SourceFrontierEntry, bool) {
	var found execution.SourceFrontierEntry
	matches := 0
	for _, source := range snapshot.Sources {
		if source.SourceID == sourceID {
			found = source
			matches++
		}
	}
	return found, matches == 1
}

func writeSourceScopeFrontierReadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, execution.ErrLedgerQuarantined):
		writeError(w, http.StatusConflict, "the execution ledger is quarantined; source scope remains unchanged")
	case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
		writeError(w, http.StatusConflict, "execution source history is invalid; source scope remains unchanged")
	case errors.Is(err, execution.ErrLedgerUnavailable):
		writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
	default:
		writeError(w, http.StatusServiceUnavailable, "execution source frontier could not be verified")
	}
}
