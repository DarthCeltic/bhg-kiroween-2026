package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxUnresolvedSourceFrontierRows = 100

var (
	ErrSourceFrontierNotFound        = errors.New("unresolved source was not found")
	ErrSourceFrontierNotClassifiable = errors.New("source extraction is no longer pending or failed")
	ErrInvalidSourceScope            = errors.New("invalid source classification scope")
)

// SourceFrontierEntry contains source metadata and its effective owner-declared
// scope. It intentionally never includes source bytes or extracted text.
type SourceFrontierEntry struct {
	SourceID                 string `json:"source_id"`
	SourceSHA256             string `json:"source_sha256"`
	Filename                 string `json:"filename"`
	ExtractionState          string `json:"extraction_state"`
	OriginalProjectID        string `json:"original_project_id,omitempty"`
	OriginalAgreementID      string `json:"original_agreement_id,omitempty"`
	ProjectID                string `json:"project_id,omitempty"`
	AgreementID              string `json:"agreement_id,omitempty"`
	ClassificationEventID    string `json:"classification_event_id,omitempty"`
	SupersedesEventID        string `json:"supersedes_event_id,omitempty"`
	ClassificationVersion    int    `json:"classification_version,omitempty"`
	ClassificationRecordedAt string `json:"classification_recorded_at,omitempty"`
	ScopeProofReceiptID      string `json:"scope_proof_receipt_id,omitempty"`
	ScopeProofStatus         string `json:"scope_proof_status"`
	Tombstoned               bool   `json:"tombstoned"`
	SessionImported          bool   `json:"session_imported"`
}

// SourceFrontierSnapshot is a bounded, metadata-only view of unresolved rows
// in the synthetic-only execution ledger.
type SourceFrontierSnapshot struct {
	Sources   []SourceFrontierEntry `json:"sources"`
	Truncated bool                  `json:"truncated"`
	Limit     int                   `json:"limit"`
	ReadOnly  bool                  `json:"read_only"`
}

type sourceScopeClassificationMaterial struct {
	EventID         string `json:"event_id"`
	SourceID        string `json:"source_id"`
	SourceSHA256    string `json:"source_sha256"`
	Version         int    `json:"version"`
	SupersedesEvent string `json:"supersedes_event_id,omitempty"`
	ProjectID       string `json:"project_id"`
	AgreementID     string `json:"agreement_id,omitempty"`
	RecordedAt      string `json:"recorded_at"`
}

type sourceFrontierQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// ListUnresolvedSourceFrontier returns pending/failed sources and their latest
// owner-declared scopes. A quarantined execution ledger is not read for this
// purpose because its source metadata is not trusted for decisions.
func (l *Ledger) ListUnresolvedSourceFrontier(ctx context.Context) (SourceFrontierSnapshot, error) {
	if l == nil || l.db == nil {
		return SourceFrontierSnapshot{}, ErrLedgerUnavailable
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return SourceFrontierSnapshot{}, fmt.Errorf("begin source frontier snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil {
		return SourceFrontierSnapshot{}, fmt.Errorf("read execution ledger quarantine state: %w", err)
	}
	if quarantined != 0 {
		return SourceFrontierSnapshot{}, ErrLedgerQuarantined
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return SourceFrontierSnapshot{}, fmt.Errorf("verify execution ledger history: %w", err)
	}
	if _, err := verifySourceScopeClassificationHistory(ctx, tx); err != nil {
		return SourceFrontierSnapshot{}, fmt.Errorf("verify source scope history: %w", err)
	}
	if _, err := verifySyntheticSessionSourceLinks(ctx, tx); err != nil {
		return SourceFrontierSnapshot{}, fmt.Errorf("verify synthetic session source links: %w", err)
	}
	if _, err := verifySourceExtractionStatusHistory(ctx, tx); err != nil {
		return SourceFrontierSnapshot{}, fmt.Errorf("verify source extraction history: %w", err)
	}

	rows, err := tx.QueryContext(ctx, `SELECT source.source_id, source.sha256, source.filename,
		COALESCE(extraction.new_state, source.extraction_state),
		source.project_id, source.agreement_id,
		CASE WHEN COALESCE(extraction.new_state, source.extraction_state)='extracted' THEN source.project_id
			WHEN EXISTS(SELECT 1 FROM source_scope_proof_receipts AS proof
			LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.proof_receipt_id=proof.proof_receipt_id
			WHERE proof.scope_event_id=scope.scope_event_id AND invalidation.invalidation_id IS NULL)
			THEN scope.project_id ELSE '' END,
		CASE WHEN COALESCE(extraction.new_state, source.extraction_state)='extracted' THEN source.agreement_id
			WHEN EXISTS(SELECT 1 FROM source_scope_proof_receipts AS proof
			LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.proof_receipt_id=proof.proof_receipt_id
			WHERE proof.scope_event_id=scope.scope_event_id AND invalidation.invalidation_id IS NULL)
			THEN scope.agreement_id ELSE '' END,
		COALESCE(scope.scope_event_id, ''), COALESCE(scope.supersedes_event_id, ''), COALESCE(scope.version, 0), COALESCE(scope.recorded_at, ''),
		COALESCE((SELECT proof.proof_receipt_id FROM source_scope_proof_receipts AS proof
			LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.proof_receipt_id=proof.proof_receipt_id
			WHERE proof.scope_event_id=scope.scope_event_id AND invalidation.invalidation_id IS NULL), ''),
		CASE WHEN scope.scope_event_id IS NULL THEN 'unclassified'
			WHEN EXISTS(SELECT 1 FROM source_scope_proof_receipts AS proof WHERE proof.scope_event_id=scope.scope_event_id)
				AND EXISTS(SELECT 1 FROM source_scope_proof_invalidations AS invalidation
					JOIN source_scope_proof_receipts AS proof ON proof.proof_receipt_id=invalidation.proof_receipt_id
					WHERE proof.scope_event_id=scope.scope_event_id) THEN 'invalidated'
			WHEN EXISTS(SELECT 1 FROM source_scope_proof_receipts AS proof WHERE proof.scope_event_id=scope.scope_event_id) THEN 'recorded'
			ELSE 'missing' END,
		COALESCE(source.tombstoned_at, '') <> '', EXISTS(SELECT 1 FROM synthetic_session_source_links AS link WHERE link.source_id=source.source_id)
		FROM sources AS source
		LEFT JOIN source_extraction_status_events AS extraction ON extraction.source_id=source.source_id AND extraction.version=(
			SELECT MAX(latest.version) FROM source_extraction_status_events AS latest WHERE latest.source_id=source.source_id
		)
		LEFT JOIN source_scope_events AS scope ON scope.source_id=source.source_id AND scope.version=(
			SELECT MAX(latest.version) FROM source_scope_events AS latest WHERE latest.source_id=source.source_id
		)
		WHERE COALESCE(extraction.new_state, source.extraction_state) IN ('pending', 'failed')
		ORDER BY source.created_at, source.source_id LIMIT ?`, maxUnresolvedSourceFrontierRows+1)
	if err != nil {
		return SourceFrontierSnapshot{}, fmt.Errorf("list unresolved source frontiers: %w", err)
	}
	defer rows.Close()

	snapshot := SourceFrontierSnapshot{Sources: make([]SourceFrontierEntry, 0), Limit: maxUnresolvedSourceFrontierRows, ReadOnly: true}
	for rows.Next() {
		var source SourceFrontierEntry
		if err := rows.Scan(&source.SourceID, &source.SourceSHA256, &source.Filename, &source.ExtractionState,
			&source.OriginalProjectID, &source.OriginalAgreementID,
			&source.ProjectID, &source.AgreementID, &source.ClassificationEventID, &source.SupersedesEventID,
			&source.ClassificationVersion, &source.ClassificationRecordedAt, &source.ScopeProofReceiptID, &source.ScopeProofStatus,
			&source.Tombstoned, &source.SessionImported); err != nil {
			return SourceFrontierSnapshot{}, fmt.Errorf("read unresolved source frontier: %w", err)
		}
		if len(snapshot.Sources) == maxUnresolvedSourceFrontierRows {
			snapshot.Truncated = true
			break
		}
		snapshot.Sources = append(snapshot.Sources, source)
	}
	if err := rows.Err(); err != nil {
		return SourceFrontierSnapshot{}, fmt.Errorf("iterate unresolved source frontiers: %w", err)
	}
	if err := rows.Close(); err != nil {
		return SourceFrontierSnapshot{}, fmt.Errorf("close unresolved source frontier rows: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return SourceFrontierSnapshot{}, fmt.Errorf("finish source frontier snapshot: %w", err)
	}
	return snapshot, nil
}

// requireDraftSourceFrontierClear repeats the Workbench preview's unresolved
// source scope check inside the same immediate transaction that inserts the
// local draft. The UI preflight is advisory; this check closes the race where
// a pending/failed source is imported or reclassified after preview.
func requireDraftSourceFrontierClear(ctx context.Context, tx *sql.Tx, bindings []evidenceBinding) error {
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil {
		return ErrLedgerUnavailable
	}
	if quarantined != 0 {
		return ErrLedgerQuarantined
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return err
	}
	if _, err := verifySourceScopeClassificationHistory(ctx, tx); err != nil {
		return err
	}
	if _, err := verifySyntheticSessionSourceLinks(ctx, tx); err != nil {
		return err
	}
	if _, err := verifySyntheticSessionAssertionLinks(ctx, tx); err != nil {
		return err
	}
	if _, err := verifySourceExtractionStatusHistory(ctx, tx); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT source.source_id,
		COALESCE(extraction.new_state, source.extraction_state),
		CASE WHEN COALESCE(extraction.new_state, source.extraction_state)='extracted' THEN source.project_id
			WHEN EXISTS(SELECT 1 FROM source_scope_proof_receipts AS proof
			LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.proof_receipt_id=proof.proof_receipt_id
			WHERE proof.scope_event_id=scope.scope_event_id AND invalidation.invalidation_id IS NULL)
			THEN scope.project_id ELSE '' END,
		CASE WHEN COALESCE(extraction.new_state, source.extraction_state)='extracted' THEN source.agreement_id
			WHEN EXISTS(SELECT 1 FROM source_scope_proof_receipts AS proof
			LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.proof_receipt_id=proof.proof_receipt_id
			WHERE proof.scope_event_id=scope.scope_event_id AND invalidation.invalidation_id IS NULL)
			THEN scope.agreement_id ELSE '' END
		FROM sources AS source
		LEFT JOIN source_extraction_status_events AS extraction ON extraction.source_id=source.source_id AND extraction.version=(
			SELECT MAX(latest.version) FROM source_extraction_status_events AS latest WHERE latest.source_id=source.source_id
		)
		LEFT JOIN source_scope_events AS scope ON scope.source_id=source.source_id AND scope.version=(
			SELECT MAX(latest.version) FROM source_scope_events AS latest WHERE latest.source_id=source.source_id
		)
		WHERE COALESCE(extraction.new_state, source.extraction_state) IN ('pending', 'failed')
		ORDER BY source.created_at, source.source_id LIMIT ?`, maxUnresolvedSourceFrontierRows+1)
	if err != nil {
		return ErrLedgerUnavailable
	}
	defer rows.Close()
	sources := make([]SourceFrontierEntry, 0)
	for rows.Next() {
		var source SourceFrontierEntry
		if err := rows.Scan(&source.SourceID, &source.ExtractionState, &source.ProjectID, &source.AgreementID); err != nil {
			return ErrLedgerUnavailable
		}
		sources = append(sources, source)
	}
	if err := rows.Err(); err != nil {
		return ErrLedgerUnavailable
	}
	if err := rows.Close(); err != nil {
		return ErrLedgerUnavailable
	}
	if len(sources) > maxUnresolvedSourceFrontierRows {
		return staleDraftEvidenceError("unresolved_frontier_overflow")
	}
	for _, source := range sources {
		for _, binding := range bindings {
			if unresolvedSourceBlocksEvidence(source, binding) {
				return staleDraftEvidenceError("matching_unresolved_source")
			}
		}
	}
	return nil
}

func unresolvedSourceBlocksEvidence(source SourceFrontierEntry, binding evidenceBinding) bool {
	if source.SourceID == binding.SourceID || source.ProjectID == "" || binding.ProjectID == "" {
		return true
	}
	if source.ProjectID != binding.ProjectID {
		return false
	}
	if source.AgreementID == "" || binding.AgreementID == "" {
		return true
	}
	return source.AgreementID == binding.AgreementID
}

// ClassifyUnresolvedSourceScope is retained for compatibility with older local
// callers. It records an unverified legacy event that never narrows effective
// scope. Product callers must use ClassifyUnresolvedSourceScopeWithProof.
func (l *Ledger) ClassifyUnresolvedSourceScope(ctx context.Context, sourceID, projectID, agreementID string) (SourceFrontierEntry, error) {
	return l.classifyUnresolvedSourceScope(ctx, sourceID, projectID, agreementID, nil)
}

// ClassifyUnresolvedSourceScopeWithProof appends a currentness-bound scope
// classification and its exact linked assertion receipt in one ledger
// transaction. The trusted API must call it while holding the Evidence store
// read lock used to produce proof.
func (l *Ledger) ClassifyUnresolvedSourceScopeWithProof(ctx context.Context, sourceID string, proof SourceScopeProof) (SourceFrontierEntry, error) {
	if err := proof.validate(sourceID, proof.ProjectID, proof.AgreementID); err != nil {
		return SourceFrontierEntry{}, err
	}
	return l.classifyUnresolvedSourceScope(ctx, sourceID, proof.ProjectID, proof.AgreementID, &proof)
}

func (l *Ledger) classifyUnresolvedSourceScope(ctx context.Context, sourceID, projectID, agreementID string, proof *SourceScopeProof) (SourceFrontierEntry, error) {
	if l == nil || l.db == nil || l.lock == nil {
		return SourceFrontierEntry{}, ErrLedgerUnavailable
	}
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" || len(sourceID) > 128 {
		return SourceFrontierEntry{}, ErrInvalidSourceScope
	}
	projectID, err := normalizeSourceScopeID(projectID, true)
	if err != nil {
		return SourceFrontierEntry{}, err
	}
	agreementID, err = normalizeSourceScopeID(agreementID, false)
	if err != nil {
		return SourceFrontierEntry{}, err
	}

	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("begin source scope classification: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("read source classification quarantine state: %w", err)
	}
	if quarantined != 0 {
		return SourceFrontierEntry{}, ErrLedgerQuarantined
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("verify execution ledger history before classification: %w", err)
	}
	if _, err := verifySourceScopeClassificationHistory(ctx, tx); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("verify source scope history before classification: %w", err)
	}
	if _, err := verifySyntheticSessionSourceLinks(ctx, tx); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("verify synthetic session source links before classification: %w", err)
	}
	if _, err := verifySyntheticSessionAssertionLinks(ctx, tx); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("verify synthetic session assertion links before classification: %w", err)
	}
	if _, err := verifySourceExtractionStatusHistory(ctx, tx); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("verify source extraction history before classification: %w", err)
	}

	var filename, extractionState, sourceSHA string
	var originalProjectID, originalAgreementID, tombstonedAt string
	if err := tx.QueryRowContext(ctx, `SELECT filename, COALESCE((SELECT status.new_state FROM source_extraction_status_events AS status
		WHERE status.source_id=sources.source_id ORDER BY status.version DESC LIMIT 1), extraction_state),
		sha256, project_id, agreement_id, COALESCE(tombstoned_at, '')
		FROM sources WHERE source_id=?`, sourceID).Scan(&filename, &extractionState, &sourceSHA,
		&originalProjectID, &originalAgreementID, &tombstonedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SourceFrontierEntry{}, ErrSourceFrontierNotFound
		}
		return SourceFrontierEntry{}, fmt.Errorf("load source for scope classification: %w", err)
	}
	if extractionState != "pending" && extractionState != "failed" {
		return SourceFrontierEntry{}, ErrSourceFrontierNotClassifiable
	}

	var previousEventID, currentProjectID, currentAgreementID string
	var previousVersion int
	err = tx.QueryRowContext(ctx, `SELECT scope_event_id, version, project_id, agreement_id FROM source_scope_events
		WHERE source_id=? ORDER BY version DESC LIMIT 1`, sourceID).Scan(
		&previousEventID, &previousVersion, &currentProjectID, &currentAgreementID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SourceFrontierEntry{}, fmt.Errorf("load prior source scope classification: %w", err)
	}
	if errors.Is(err, sql.ErrNoRows) {
		currentProjectID = originalProjectID
		currentAgreementID = originalAgreementID
		previousEventID = ""
		previousVersion = 0
	}
	previousProofActive := false
	if previousEventID != "" {
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM source_scope_proof_receipts AS proof
			LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.proof_receipt_id=proof.proof_receipt_id
			WHERE proof.scope_event_id=? AND invalidation.invalidation_id IS NULL)`, previousEventID).Scan(&previousProofActive); err != nil {
			return SourceFrontierEntry{}, ErrLedgerUnavailable
		}
	}
	if previousProofActive && (projectID != currentProjectID || currentAgreementID != "" && agreementID != currentAgreementID) {
		return SourceFrontierEntry{}, ErrInvalidSourceScope
	}
	if proof == nil && previousProofActive && projectID == currentProjectID && agreementID == currentAgreementID {
		entry, err := readSourceFrontierEntry(ctx, tx, sourceID)
		if err != nil {
			return SourceFrontierEntry{}, err
		}
		if err := invalidateStaleApprovedDraftsTx(ctx, tx); err != nil {
			return SourceFrontierEntry{}, err
		}
		if err := tx.Commit(); err != nil {
			return SourceFrontierEntry{}, fmt.Errorf("commit compatibility scope check: %w", err)
		}
		return entry, nil
	}
	if proof != nil && previousProofActive && projectID == currentProjectID && agreementID == currentAgreementID {
		var existing SourceScopeProofReceipt
		var checkedAt string
		err := tx.QueryRowContext(ctx, `SELECT receipt.proof_receipt_id, receipt.scope_event_id,
			receipt.classified_source_id, receipt.classified_source_sha256, receipt.evidence_source_id, receipt.evidence_source_sha256,
			receipt.assertion_id, receipt.assertion_version, receipt.assertion_sha256,
			receipt.project_id, receipt.agreement_id, receipt.span_id, receipt.span_start_byte, receipt.span_end_byte,
			receipt.span_sha256, receipt.valid_from, receipt.valid_until, receipt.checked_at, receipt.proof_sha256
			FROM source_scope_proof_receipts AS receipt LEFT JOIN source_scope_proof_invalidations AS invalidation
			ON invalidation.proof_receipt_id=receipt.proof_receipt_id
			WHERE receipt.scope_event_id=? AND invalidation.invalidation_id IS NULL`, previousEventID).Scan(
			&existing.ReceiptID, &existing.ScopeEventID, &existing.ClassifiedSourceID, &existing.ClassifiedSourceSHA256,
			&existing.EvidenceSourceID, &existing.EvidenceSourceSHA256, &existing.AssertionID,
			&existing.AssertionVersion, &existing.AssertionSHA256, &existing.ProjectID, &existing.AgreementID, &existing.SpanID,
			&existing.SpanStartByte, &existing.SpanEndByte, &existing.SpanSHA256, &existing.ValidFrom, &existing.ValidUntil,
			&checkedAt, &existing.ProofSHA256)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return SourceFrontierEntry{}, ErrLedgerUnavailable
		}
		if err == nil {
			existing.CheckedAt, _ = time.Parse(time.RFC3339Nano, checkedAt)
			if sourceScopeProofReceiptMatches(existing, *proof) {
				entry, err := readSourceFrontierEntry(ctx, tx, sourceID)
				if err != nil {
					return SourceFrontierEntry{}, err
				}
				if err := tx.Commit(); err != nil {
					return SourceFrontierEntry{}, fmt.Errorf("commit idempotent proof scope check: %w", err)
				}
				return entry, nil
			}
		}
	}
	if proof == nil && previousEventID == "" && projectID == originalProjectID && agreementID == originalAgreementID {
		entry, err := readSourceFrontierEntry(ctx, tx, sourceID)
		if err != nil {
			return SourceFrontierEntry{}, err
		}
		if err := invalidateStaleApprovedDraftsTx(ctx, tx); err != nil {
			return SourceFrontierEntry{}, err
		}
		if err := tx.Commit(); err != nil {
			return SourceFrontierEntry{}, fmt.Errorf("commit idempotent scope freshness check: %w", err)
		}
		return entry, nil
	}

	eventID, err := newExecutionID("sco")
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("create source classification event id: %w", err)
	}
	recordedAt := time.Now().UTC().Format(time.RFC3339Nano)
	material := sourceScopeClassificationMaterial{
		EventID: eventID, SourceID: sourceID, SourceSHA256: sourceSHA,
		Version: previousVersion + 1, SupersedesEvent: previousEventID,
		ProjectID: projectID, AgreementID: agreementID, RecordedAt: recordedAt,
	}
	canonical, err := json.Marshal(material)
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("encode source scope classification: %w", err)
	}
	digest := sha256.Sum256(canonical)
	digestHex := hex.EncodeToString(digest[:])
	historySequence, err := appendLedgerHistory(ctx, tx, "source.scope.classified", eventID, digestHex, recordedAt)
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("record source scope classification history: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO source_scope_events(
		scope_event_id, source_id, history_sequence, event_sha256, version, supersedes_event_id, project_id, agreement_id, recorded_at
	) VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?)`, eventID, sourceID, historySequence, digestHex, material.Version,
		previousEventID, projectID, agreementID, recordedAt); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("append source scope classification: %w", err)
	}
	if proof != nil {
		if _, err := insertSourceScopeProofReceipt(ctx, tx, eventID, *proof); err != nil {
			if errors.Is(err, ErrInvalidSourceScopeProof) {
				return SourceFrontierEntry{}, err
			}
			return SourceFrontierEntry{}, fmt.Errorf("append source scope proof receipt: %w", err)
		}
	}
	if err := invalidateStaleApprovedDraftsTx(ctx, tx); err != nil {
		return SourceFrontierEntry{}, err
	}
	classified, err := readSourceFrontierEntry(ctx, tx, sourceID)
	if err != nil {
		return SourceFrontierEntry{}, err
	}
	if err := tx.Commit(); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("commit source scope classification: %w", err)
	}
	return classified, nil
}

func readSourceFrontierEntry(ctx context.Context, queryer sourceFrontierQueryer, sourceID string) (SourceFrontierEntry, error) {
	var source SourceFrontierEntry
	// A current proof-backed classification remains the effective source scope
	// after extraction completes. If its proof is later invalidated, an
	// extracted source falls back to its originally imported scope; an
	// unresolved source remains unscoped and blocks conservatively.
	err := queryer.QueryRowContext(ctx, `SELECT source.source_id, source.sha256, source.filename,
		COALESCE(extraction.new_state, source.extraction_state),
		source.project_id, source.agreement_id,
		CASE WHEN EXISTS(SELECT 1 FROM source_scope_proof_receipts AS proof
			LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.proof_receipt_id=proof.proof_receipt_id
			WHERE proof.scope_event_id=scope.scope_event_id AND invalidation.invalidation_id IS NULL)
			THEN scope.project_id
			WHEN COALESCE(extraction.new_state, source.extraction_state)='extracted' THEN source.project_id ELSE '' END,
		CASE WHEN EXISTS(SELECT 1 FROM source_scope_proof_receipts AS proof
			LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.proof_receipt_id=proof.proof_receipt_id
			WHERE proof.scope_event_id=scope.scope_event_id AND invalidation.invalidation_id IS NULL)
			THEN scope.agreement_id
			WHEN COALESCE(extraction.new_state, source.extraction_state)='extracted' THEN source.agreement_id ELSE '' END,
		COALESCE(scope.scope_event_id, ''), COALESCE(scope.supersedes_event_id, ''), COALESCE(scope.version, 0), COALESCE(scope.recorded_at, ''),
		COALESCE((SELECT proof.proof_receipt_id FROM source_scope_proof_receipts AS proof
			LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.proof_receipt_id=proof.proof_receipt_id
			WHERE proof.scope_event_id=scope.scope_event_id AND invalidation.invalidation_id IS NULL), ''),
		CASE WHEN scope.scope_event_id IS NULL THEN 'unclassified'
			WHEN EXISTS(SELECT 1 FROM source_scope_proof_receipts AS proof WHERE proof.scope_event_id=scope.scope_event_id)
				AND EXISTS(SELECT 1 FROM source_scope_proof_invalidations AS invalidation
					JOIN source_scope_proof_receipts AS proof ON proof.proof_receipt_id=invalidation.proof_receipt_id
					WHERE proof.scope_event_id=scope.scope_event_id) THEN 'invalidated'
			WHEN EXISTS(SELECT 1 FROM source_scope_proof_receipts AS proof WHERE proof.scope_event_id=scope.scope_event_id) THEN 'recorded'
			ELSE 'missing' END,
		COALESCE(source.tombstoned_at, '') <> '', EXISTS(SELECT 1 FROM synthetic_session_source_links AS link WHERE link.source_id=source.source_id)
		FROM sources AS source
		LEFT JOIN source_extraction_status_events AS extraction ON extraction.source_id=source.source_id AND extraction.version=(
			SELECT MAX(latest.version) FROM source_extraction_status_events AS latest WHERE latest.source_id=source.source_id
		)
		LEFT JOIN source_scope_events AS scope ON scope.source_id=source.source_id AND scope.version=(
			SELECT MAX(latest.version) FROM source_scope_events AS latest WHERE latest.source_id=source.source_id
		)
		WHERE source.source_id=?`, sourceID).Scan(
		&source.SourceID, &source.SourceSHA256, &source.Filename, &source.ExtractionState,
		&source.OriginalProjectID, &source.OriginalAgreementID,
		&source.ProjectID, &source.AgreementID, &source.ClassificationEventID, &source.SupersedesEventID,
		&source.ClassificationVersion, &source.ClassificationRecordedAt, &source.ScopeProofReceiptID, &source.ScopeProofStatus,
		&source.Tombstoned, &source.SessionImported)
	if errors.Is(err, sql.ErrNoRows) {
		return SourceFrontierEntry{}, ErrSourceFrontierNotFound
	}
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("read classified source scope: %w", err)
	}
	return source, nil
}

func normalizeSourceScopeID(value string, required bool) (string, error) {
	value = strings.TrimSpace(value)
	if !utf8.ValidString(value) || len(value) > 160 || required && value == "" {
		return "", ErrInvalidSourceScope
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", ErrInvalidSourceScope
		}
	}
	return value, nil
}
