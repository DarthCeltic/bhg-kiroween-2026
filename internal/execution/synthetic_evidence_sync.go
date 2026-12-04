package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalidSyntheticAssertion            = errors.New("invalid synthetic session assertion")
	ErrSyntheticAssertionImportConflict     = errors.New("synthetic assertion version is already linked to different evidence")
	ErrSyntheticAssertionDependencyRequired = errors.New("the superseded assertion source must be linked first")
)

const maxSyntheticSessionAssertionsPerSource = 256

// SyntheticSessionAssertion is an owner-accepted assertion and exact source
// span copied from the process-memory Evidence store. The caller must confirm
// that the source and assertion data are synthetic before this is retained.
type SyntheticSessionAssertion struct {
	AssertionID           string
	Version               int
	ProjectID             string
	AgreementID           string
	Predicate             string
	Value                 string
	ValidFrom             string
	ValidUntil            string
	SupersedesAssertionID string
	OwnerValidation       string
	EvidenceSpanID        string
	SpanStartByte         int
	SpanEndByte           int
	SpanQuote             string
	SpanCreatedAt         string
	SourceID              string
	SourceSHA256          string
	RecordedAt            string
}

// SyntheticSessionEvidenceImportResult reports the bounded metadata retained
// by one explicit synthetic-only source-and-assertion copy.
type SyntheticSessionEvidenceImportResult struct {
	Source                  SourceFrontierEntry `json:"source"`
	AssertionVersionsLinked int                 `json:"assertion_versions_linked"`
	AssertionEvidenceSHA256 string              `json:"assertion_evidence_sha256,omitempty"`
}

type syntheticSessionAssertionLinkMaterial struct {
	Domain                string `json:"domain"`
	Version               int    `json:"version"`
	AssertionID           string `json:"assertion_id"`
	AssertionVersion      int    `json:"assertion_version"`
	ProjectID             string `json:"project_id"`
	AgreementID           string `json:"agreement_id"`
	Predicate             string `json:"predicate"`
	PredicateKey          string `json:"predicate_key"`
	Value                 string `json:"value"`
	ValidFrom             string `json:"valid_from"`
	ValidUntil            string `json:"valid_until"`
	SupersedesAssertionID string `json:"supersedes_assertion_id"`
	OwnerValidation       string `json:"owner_validation"`
	EvidenceSpanID        string `json:"evidence_span_id"`
	SpanStartByte         int    `json:"span_start_byte"`
	SpanEndByte           int    `json:"span_end_byte"`
	SpanQuote             string `json:"span_quote"`
	SpanCreatedAt         string `json:"span_created_at"`
	SourceID              string `json:"source_id"`
	SourceSHA256          string `json:"source_sha256"`
	RecordedAt            string `json:"recorded_at"`
	LinkedAt              string `json:"linked_at"`
}

type syntheticSessionAssertionLinkDigest struct {
	AssertionID string `json:"assertion_id"`
	Version     int    `json:"version"`
	SHA256      string `json:"sha256"`
}

func (l *Ledger) ImportSyntheticSessionSourceWithAssertions(ctx context.Context, source SyntheticSessionSource, assertions []SyntheticSessionAssertion, extractionState string, confirmSyntheticOnly bool) (SyntheticSessionEvidenceImportResult, error) {
	if l == nil || l.db == nil || l.lock == nil {
		return SyntheticSessionEvidenceImportResult{}, ErrLedgerUnavailable
	}
	if !confirmSyntheticOnly || !validSyntheticSessionSource(source, extractionState) {
		return SyntheticSessionEvidenceImportResult{}, ErrInvalidSyntheticSource
	}
	if len(assertions) > maxSyntheticSessionAssertionsPerSource {
		return SyntheticSessionEvidenceImportResult{}, ErrInvalidSyntheticAssertion
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return SyntheticSessionEvidenceImportResult{}, fmt.Errorf("begin synthetic source and assertion sync: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifySyntheticSessionImportState(ctx, tx); err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	entry, err := importSyntheticSessionSourceTx(ctx, tx, source, extractionState)
	if err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	linked, digest, err := importSyntheticSessionAssertionsTx(ctx, tx, source, assertions)
	if err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	if _, err := verifySyntheticSessionAssertionLinks(ctx, tx); err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	if err := invalidateStaleApprovedDraftsTx(ctx, tx); err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	entry, err = readSourceFrontierEntry(ctx, tx, source.SourceID)
	if err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return SyntheticSessionEvidenceImportResult{}, fmt.Errorf("commit synthetic source and assertion sync: %w", err)
	}
	return SyntheticSessionEvidenceImportResult{
		Source: entry, AssertionVersionsLinked: linked, AssertionEvidenceSHA256: digest,
	}, nil
}

// ImportSyntheticSessionAssertions links exact owner-accepted versions and
// source spans to a source already copied through the explicit synthetic-only
// path. Replays are idempotent; mismatches and unlinked supersession targets
// fail closed.
func (l *Ledger) ImportSyntheticSessionAssertions(ctx context.Context, sourceID string, assertions []SyntheticSessionAssertion, confirmSyntheticOnly bool) (SyntheticSessionEvidenceImportResult, error) {
	if l == nil || l.db == nil || l.lock == nil {
		return SyntheticSessionEvidenceImportResult{}, ErrLedgerUnavailable
	}
	sourceID = strings.TrimSpace(sourceID)
	if !confirmSyntheticOnly || sourceID == "" || len(sourceID) > 128 || len(assertions) > maxSyntheticSessionAssertionsPerSource {
		return SyntheticSessionEvidenceImportResult{}, ErrInvalidSyntheticAssertion
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return SyntheticSessionEvidenceImportResult{}, fmt.Errorf("begin synthetic assertion sync: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureLedgerUsable(ctx, tx); err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	if _, err := verifySyntheticSessionSourceLinks(ctx, tx); err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	if _, err := verifySyntheticSessionAssertionLinks(ctx, tx); err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	var source SyntheticSessionSource
	var rawBytes []byte
	var sourceSHA, extractionState, tombstonedAt string
	err = tx.QueryRowContext(ctx, `SELECT source.source_id, source.filename, source.content_type, source.raw_bytes,
		source.byte_length, source.sha256, source.counterparty_hint, source.project_id, source.agreement_id,
		source.created_at, source.extraction_state, COALESCE(source.tombstoned_at, '')
		FROM sources AS source JOIN synthetic_session_source_links AS link ON link.source_id=source.source_id
		WHERE source.source_id=? AND link.synthetic_only=1`, sourceID).Scan(
		&source.SourceID, &source.Filename, &source.ContentType, &rawBytes, &source.ByteLength, &sourceSHA,
		&source.Counterparty, &source.ProjectID, &source.AgreementID, &source.CreatedAt, &extractionState, &tombstonedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return SyntheticSessionEvidenceImportResult{}, ErrSourceFrontierNotFound
	}
	if err != nil {
		return SyntheticSessionEvidenceImportResult{}, fmt.Errorf("load synthetic source for assertion sync: %w", err)
	}
	source.Content = rawBytes
	source.SHA256 = sourceSHA
	if tombstonedAt != "" || !validSyntheticSessionSource(source, extractionState) {
		return SyntheticSessionEvidenceImportResult{}, ErrInvalidSyntheticAssertion
	}
	linked, digest, err := importSyntheticSessionAssertionsTx(ctx, tx, source, assertions)
	if err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	entry, err := readSourceFrontierEntry(ctx, tx, sourceID)
	if err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	if _, err := verifySyntheticSessionAssertionLinks(ctx, tx); err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	if err := invalidateStaleApprovedDraftsTx(ctx, tx); err != nil {
		return SyntheticSessionEvidenceImportResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return SyntheticSessionEvidenceImportResult{}, fmt.Errorf("commit synthetic assertion sync: %w", err)
	}
	return SyntheticSessionEvidenceImportResult{
		Source: entry, AssertionVersionsLinked: linked, AssertionEvidenceSHA256: digest,
	}, nil
}

func importSyntheticSessionAssertionsTx(ctx context.Context, tx *sql.Tx, source SyntheticSessionSource, assertions []SyntheticSessionAssertion) (int, string, error) {
	assertions = append([]SyntheticSessionAssertion(nil), assertions...)
	sort.Slice(assertions, func(i, j int) bool {
		if assertions[i].Version == assertions[j].Version {
			return assertions[i].AssertionID < assertions[j].AssertionID
		}
		return assertions[i].Version < assertions[j].Version
	})
	digests := make([]syntheticSessionAssertionLinkDigest, 0, len(assertions))
	for index, assertion := range assertions {
		if !validSyntheticSessionAssertion(source, assertion) || index > 0 && assertions[index-1].AssertionID == assertion.AssertionID && assertions[index-1].Version == assertion.Version {
			return 0, "", ErrInvalidSyntheticAssertion
		}
		spanDigest := sha256.Sum256([]byte(assertion.SpanQuote))
		spanSHA := hex.EncodeToString(spanDigest[:])
		if err := ensureSyntheticSourceSpan(ctx, tx, assertion); err != nil {
			return 0, "", err
		}
		if err := ensureSyntheticAssertionRow(ctx, tx, assertion); err != nil {
			return 0, "", err
		}
		var existingSHA, existingLinkedAt string
		linkErr := tx.QueryRowContext(ctx, `SELECT assertion_sha256, linked_at FROM synthetic_session_assertion_links
			WHERE assertion_id=? AND assertion_version=?`, assertion.AssertionID, assertion.Version).Scan(&existingSHA, &existingLinkedAt)
		if linkErr != nil && !errors.Is(linkErr, sql.ErrNoRows) {
			return 0, "", fmt.Errorf("read synthetic assertion link: %w", linkErr)
		}
		alreadyLinked := linkErr == nil
		linkedAt := time.Now().UTC().Format(time.RFC3339Nano)
		if alreadyLinked {
			linkedAt = existingLinkedAt
		}
		predicateKey := syntheticPredicateKey(assertion.Predicate)
		if predicateKey == "" {
			return 0, "", ErrInvalidSyntheticAssertion
		}
		material := syntheticSessionAssertionLinkMaterial{
			Domain: "bhg.evidence.synthetic-session-assertion", Version: 1,
			AssertionID: assertion.AssertionID, AssertionVersion: assertion.Version,
			ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID,
			Predicate: assertion.Predicate, PredicateKey: predicateKey,
			Value: assertion.Value, ValidFrom: assertion.ValidFrom, ValidUntil: assertion.ValidUntil,
			SupersedesAssertionID: assertion.SupersedesAssertionID, OwnerValidation: assertion.OwnerValidation,
			EvidenceSpanID: assertion.EvidenceSpanID, SpanStartByte: assertion.SpanStartByte,
			SpanEndByte: assertion.SpanEndByte, SpanQuote: assertion.SpanQuote, SpanCreatedAt: assertion.SpanCreatedAt,
			SourceID: assertion.SourceID, SourceSHA256: assertion.SourceSHA256,
			RecordedAt: assertion.RecordedAt, LinkedAt: linkedAt,
		}
		evidenceSHA, err := digestJSON(material)
		if err != nil {
			return 0, "", fmt.Errorf("digest synthetic assertion link: %w", err)
		}
		if alreadyLinked {
			if existingSHA != evidenceSHA {
				return 0, "", ErrSyntheticAssertionImportConflict
			}
			digests = append(digests, syntheticSessionAssertionLinkDigest{AssertionID: assertion.AssertionID, Version: assertion.Version, SHA256: evidenceSHA})
			continue
		}
		if linkErr != nil && !errors.Is(linkErr, sql.ErrNoRows) {
			return 0, "", fmt.Errorf("read synthetic assertion link: %w", linkErr)
		}
		if assertion.SupersedesAssertionID != "" {
			var dependencyCount int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM assertions AS old
				JOIN synthetic_session_assertion_links AS old_link ON old_link.assertion_id=old.assertion_id AND old_link.assertion_version=old.version
				WHERE old.assertion_id=?`, assertion.SupersedesAssertionID).Scan(&dependencyCount); err != nil {
				return 0, "", fmt.Errorf("check synthetic assertion supersession dependency: %w", err)
			}
			if dependencyCount != 1 {
				return 0, "", ErrSyntheticAssertionDependencyRequired
			}
		}
		historySequence, err := appendLedgerHistory(ctx, tx, "assertion.session_synthetic_linked", assertion.AssertionID, evidenceSHA, linkedAt)
		if err != nil {
			return 0, "", fmt.Errorf("record synthetic assertion link history: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO synthetic_session_assertion_links(
			assertion_id, assertion_version, source_id, source_sha256, assertion_sha256, span_id,
			span_sha256, history_sequence, linked_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, assertion.AssertionID, assertion.Version, assertion.SourceID,
			assertion.SourceSHA256, evidenceSHA, assertion.EvidenceSpanID, spanSHA, historySequence, linkedAt); err != nil {
			return 0, "", fmt.Errorf("store synthetic assertion link: %w", err)
		}
		digests = append(digests, syntheticSessionAssertionLinkDigest{AssertionID: assertion.AssertionID, Version: assertion.Version, SHA256: evidenceSHA})
	}
	if len(digests) == 0 {
		return 0, "", nil
	}
	canonical, err := json.Marshal(digests)
	if err != nil {
		return 0, "", fmt.Errorf("encode synthetic assertion link summary: %w", err)
	}
	digest := sha256.Sum256(canonical)
	return len(digests), hex.EncodeToString(digest[:]), nil
}

func syntheticPredicateKey(predicate string) string {
	return strings.ToLower(strings.TrimSpace(predicate))
}

func validSyntheticSessionAssertion(source SyntheticSessionSource, assertion SyntheticSessionAssertion) bool {
	if assertion.AssertionID == "" || len(assertion.AssertionID) > 128 || assertion.Version <= 0 ||
		assertion.SourceID != source.SourceID || assertion.SourceSHA256 != source.SHA256 ||
		assertion.OwnerValidation != "accepted_by_owner" || assertion.EvidenceSpanID == "" || len(assertion.EvidenceSpanID) > 128 ||
		assertion.Predicate == "" || len(assertion.Predicate) > 120 || assertion.Value == "" || len(assertion.Value) > 1000 ||
		assertion.SpanStartByte < 0 || assertion.SpanEndByte <= assertion.SpanStartByte || assertion.SpanEndByte > len(source.Content) ||
		assertion.SpanQuote == "" || assertion.SpanCreatedAt == "" || assertion.RecordedAt == "" ||
		!utf8.ValidString(assertion.SpanQuote) || !utf8.Valid(source.Content[:assertion.SpanStartByte]) ||
		!utf8.Valid(source.Content[:assertion.SpanEndByte]) || string(source.Content[assertion.SpanStartByte:assertion.SpanEndByte]) != assertion.SpanQuote {
		return false
	}
	if source.ProjectID != "" && assertion.ProjectID != source.ProjectID || source.AgreementID != "" && assertion.AgreementID != source.AgreementID {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, assertion.SpanCreatedAt); err != nil {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, assertion.RecordedAt); err != nil {
		return false
	}
	if assertion.ValidFrom != "" {
		if parsed, err := time.Parse("2006-01-02", assertion.ValidFrom); err != nil || parsed.Format("2006-01-02") != assertion.ValidFrom {
			return false
		}
	}
	if assertion.ValidUntil != "" {
		if parsed, err := time.Parse("2006-01-02", assertion.ValidUntil); err != nil || parsed.Format("2006-01-02") != assertion.ValidUntil {
			return false
		}
	}
	if assertion.ValidFrom != "" && assertion.ValidUntil != "" && assertion.ValidUntil <= assertion.ValidFrom {
		return false
	}
	for _, value := range []string{assertion.AssertionID, assertion.ProjectID, assertion.AgreementID, assertion.Predicate,
		assertion.Value, assertion.SupersedesAssertionID, assertion.EvidenceSpanID} {
		if !utf8.ValidString(value) {
			return false
		}
		for _, character := range value {
			if unicode.IsControl(character) {
				return false
			}
		}
	}
	return true
}

func ensureSyntheticSourceSpan(ctx context.Context, tx *sql.Tx, assertion SyntheticSessionAssertion) error {
	var sourceID, quote, createdAt string
	var startByte, endByte int
	err := tx.QueryRowContext(ctx, `SELECT source_id, start_byte, end_byte, quote_text, created_at FROM source_spans WHERE span_id=?`, assertion.EvidenceSpanID).
		Scan(&sourceID, &startByte, &endByte, &quote, &createdAt)
	if err == nil {
		if sourceID != assertion.SourceID || startByte != assertion.SpanStartByte || endByte != assertion.SpanEndByte ||
			quote != assertion.SpanQuote || createdAt != assertion.SpanCreatedAt {
			return ErrSyntheticAssertionImportConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read synthetic source span: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO source_spans(span_id, source_id, start_byte, end_byte, quote_text, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, assertion.EvidenceSpanID, assertion.SourceID, assertion.SpanStartByte,
		assertion.SpanEndByte, assertion.SpanQuote, assertion.SpanCreatedAt); err != nil {
		return fmt.Errorf("copy synthetic source span: %w", err)
	}
	return nil
}

func ensureSyntheticAssertionRow(ctx context.Context, tx *sql.Tx, assertion SyntheticSessionAssertion) error {
	var projectID, agreementID, predicate, predicateKey, value, validFrom, validUntil, supersedesID string
	var ownerValidation, spanID, sourceID, sourceSHA, recordedAt string
	var version int
	err := tx.QueryRowContext(ctx, `SELECT project_id, agreement_id, predicate, predicate_key, value_text,
		version, valid_from, valid_until, COALESCE(supersedes_assertion_id, ''), owner_validation,
		evidence_span_id, source_id, source_sha256, recorded_at
		FROM assertions WHERE assertion_id=? AND version=?`, assertion.AssertionID, assertion.Version).Scan(
		&projectID, &agreementID, &predicate, &predicateKey, &value, &version, &validFrom, &validUntil,
		&supersedesID, &ownerValidation, &spanID, &sourceID, &sourceSHA, &recordedAt)
	if err == nil {
		if projectID != assertion.ProjectID || agreementID != assertion.AgreementID || predicate != assertion.Predicate ||
			predicateKey != syntheticPredicateKey(assertion.Predicate) || value != assertion.Value || version != assertion.Version ||
			validFrom != assertion.ValidFrom || validUntil != assertion.ValidUntil || supersedesID != assertion.SupersedesAssertionID ||
			ownerValidation != assertion.OwnerValidation || spanID != assertion.EvidenceSpanID || sourceID != assertion.SourceID ||
			sourceSHA != assertion.SourceSHA256 || recordedAt != assertion.RecordedAt {
			return ErrSyntheticAssertionImportConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read synthetic assertion version: %w", err)
	}
	if assertion.SupersedesAssertionID != "" {
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM assertions WHERE assertion_id=?)", assertion.SupersedesAssertionID).Scan(&exists); err != nil {
			return fmt.Errorf("check superseded assertion row: %w", err)
		}
		if exists == 0 {
			return ErrSyntheticAssertionDependencyRequired
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO assertions(
		assertion_id, project_id, agreement_id, predicate, predicate_key, value_text, version,
		valid_from, valid_until, supersedes_assertion_id, owner_validation, evidence_span_id,
		source_id, source_sha256, recorded_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?)`,
		assertion.AssertionID, assertion.ProjectID, assertion.AgreementID, assertion.Predicate,
		syntheticPredicateKey(assertion.Predicate), assertion.Value, assertion.Version, assertion.ValidFrom,
		assertion.ValidUntil, assertion.SupersedesAssertionID, assertion.OwnerValidation,
		assertion.EvidenceSpanID, assertion.SourceID, assertion.SourceSHA256, assertion.RecordedAt)
	if err != nil {
		return fmt.Errorf("copy synthetic accepted assertion version: %w", err)
	}
	return nil
}

func verifySyntheticSessionAssertionLinks(ctx context.Context, tx *sql.Tx) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT link.assertion_id, link.assertion_version, link.source_id,
		link.source_sha256, link.assertion_sha256, link.span_id, link.span_sha256, link.history_sequence, link.linked_at,
		COALESCE(assertion.project_id, ''), COALESCE(assertion.agreement_id, ''), COALESCE(assertion.predicate, ''),
		COALESCE(assertion.predicate_key, ''), COALESCE(assertion.value_text, ''), COALESCE(assertion.valid_from, ''),
		COALESCE(assertion.valid_until, ''), COALESCE(assertion.supersedes_assertion_id, ''), COALESCE(assertion.owner_validation, ''),
		COALESCE(assertion.evidence_span_id, ''), COALESCE(assertion.source_id, ''), COALESCE(assertion.source_sha256, ''),
		COALESCE(assertion.recorded_at, ''), COALESCE(span.source_id, ''), COALESCE(span.start_byte, -1),
		COALESCE(span.end_byte, -1), COALESCE(span.quote_text, ''), COALESCE(span.created_at, ''),
		COALESCE(source.raw_bytes, X''), COALESCE(source.sha256, ''), COALESCE(source.filename, ''),
		COALESCE(source.content_type, ''), COALESCE(source.byte_length, -1), COALESCE(source.counterparty_hint, ''),
		COALESCE(source.project_id, ''), COALESCE(source.agreement_id, ''), COALESCE(source.created_at, ''),
		COALESCE(source.extraction_state, ''), COALESCE(source_link.synthetic_only, -1),
		COALESCE(event.event_kind, ''), COALESCE(event.entity_id, ''), COALESCE(event.detail_sha256, ''), COALESCE(event.occurred_at, '')
		FROM synthetic_session_assertion_links AS link
		LEFT JOIN assertions AS assertion ON assertion.assertion_id=link.assertion_id AND assertion.version=link.assertion_version
		LEFT JOIN source_spans AS span ON span.span_id=link.span_id
		LEFT JOIN sources AS source ON source.source_id=link.source_id
		LEFT JOIN synthetic_session_source_links AS source_link ON source_link.source_id=link.source_id
		LEFT JOIN history_events AS event ON event.sequence=link.history_sequence
		ORDER BY link.source_id, link.assertion_id, link.assertion_version`)
	if err != nil {
		return 0, ErrLedgerUnavailable
	}
	defer rows.Close()
	checked := 0
	for rows.Next() {
		var assertion SyntheticSessionAssertion
		var sourceID, linkSourceSHA, sourceSHA, assertionSHA, linkSpanID, spanSHA, linkedAt string
		var predicateKey, spanSourceID, spanQuote string
		var sourceExtractionState string
		var sourceBytes []byte
		var sourceSyntheticOnly int
		var sourceCounterparty, sourceProjectID, sourceAgreementID, sourceCreatedAt, sourceFilename, sourceContentType string
		var sourceByteLength int
		var historySequence int64
		var eventKind, eventEntity, eventDigest, eventAt string
		if err := rows.Scan(&assertion.AssertionID, &assertion.Version, &sourceID, &linkSourceSHA, &assertionSHA,
			&linkSpanID, &spanSHA, &historySequence, &linkedAt,
			&assertion.ProjectID, &assertion.AgreementID, &assertion.Predicate, &predicateKey, &assertion.Value,
			&assertion.ValidFrom, &assertion.ValidUntil, &assertion.SupersedesAssertionID, &assertion.OwnerValidation,
			&assertion.EvidenceSpanID, &assertion.SourceID, &assertion.SourceSHA256, &assertion.RecordedAt,
			&spanSourceID, &assertion.SpanStartByte, &assertion.SpanEndByte, &spanQuote, &assertion.SpanCreatedAt,
			&sourceBytes, &sourceSHA, &sourceFilename, &sourceContentType, &sourceByteLength, &sourceCounterparty,
			&sourceProjectID, &sourceAgreementID, &sourceCreatedAt, &sourceExtractionState, &sourceSyntheticOnly,
			&eventKind, &eventEntity, &eventDigest, &eventAt); err != nil {
			return 0, ErrLedgerUnavailable
		}
		assertion.SpanQuote = spanQuote
		source := SyntheticSessionSource{
			SourceID: sourceID, Filename: sourceFilename, ContentType: sourceContentType, Content: sourceBytes,
			ByteLength: sourceByteLength, SHA256: sourceSHA, Counterparty: sourceCounterparty,
			ProjectID: sourceProjectID, AgreementID: sourceAgreementID, CreatedAt: sourceCreatedAt,
		}
		material := syntheticSessionAssertionLinkMaterial{
			Domain: "bhg.evidence.synthetic-session-assertion", Version: 1,
			AssertionID: assertion.AssertionID, AssertionVersion: assertion.Version,
			ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID,
			Predicate: assertion.Predicate, PredicateKey: predicateKey, Value: assertion.Value,
			ValidFrom: assertion.ValidFrom, ValidUntil: assertion.ValidUntil,
			SupersedesAssertionID: assertion.SupersedesAssertionID, OwnerValidation: assertion.OwnerValidation,
			EvidenceSpanID: assertion.EvidenceSpanID, SpanStartByte: assertion.SpanStartByte,
			SpanEndByte: assertion.SpanEndByte, SpanQuote: assertion.SpanQuote, SpanCreatedAt: assertion.SpanCreatedAt,
			SourceID: assertion.SourceID, SourceSHA256: assertion.SourceSHA256,
			RecordedAt: assertion.RecordedAt, LinkedAt: linkedAt,
		}
		expectedSHA, digestErr := digestJSON(material)
		quoteDigest := sha256.Sum256([]byte(assertion.SpanQuote))
		if linkSourceSHA != sourceSHA || sourceSHA != assertion.SourceSHA256 || linkSpanID != assertion.EvidenceSpanID ||
			sourceSyntheticOnly != 1 || spanSourceID != sourceID ||
			predicateKey != syntheticPredicateKey(assertion.Predicate) || !validSyntheticSessionSource(source, sourceExtractionState) ||
			!validSyntheticSessionAssertion(source, assertion) || hex.EncodeToString(quoteDigest[:]) != spanSHA ||
			digestErr != nil || expectedSHA != assertionSHA || historySequence <= 0 ||
			eventKind != "assertion.session_synthetic_linked" || eventEntity != assertion.AssertionID ||
			eventDigest != assertionSHA || eventAt != linkedAt {
			return 0, ErrExecutionReceiptIntegrity
		}
		checked++
	}
	if err := rows.Err(); err != nil {
		return 0, ErrLedgerUnavailable
	}
	if err := rows.Close(); err != nil {
		return 0, ErrLedgerUnavailable
	}
	var orphaned int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM history_events AS event
		LEFT JOIN synthetic_session_assertion_links AS link ON link.history_sequence=event.sequence
		WHERE event.event_kind='assertion.session_synthetic_linked' AND link.assertion_id IS NULL`).Scan(&orphaned); err != nil {
		return 0, ErrLedgerUnavailable
	}
	if orphaned != 0 {
		return 0, ErrExecutionReceiptIntegrity
	}
	return checked, nil
}
