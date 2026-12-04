package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalidSyntheticSource        = errors.New("invalid synthetic session source")
	ErrSyntheticSourceImportConflict = errors.New("synthetic source ID is already linked to different content")
	ErrSyntheticSessionSourceLimit   = errors.New("synthetic session source link limit reached")
)

const maxSyntheticSessionSourceLinks = 100

// SyntheticSessionSource is a source already held by the process-memory
// evidence store. Importing it here copies its content into the local SQLite
// execution ledger and therefore requires an explicit synthetic-only choice.
type SyntheticSessionSource struct {
	SourceID     string
	Filename     string
	ContentType  string
	Content      []byte
	ByteLength   int
	SHA256       string
	Counterparty string
	ProjectID    string
	AgreementID  string
	CreatedAt    string
}

type syntheticSessionSourceLinkMaterial struct {
	SourceID               string `json:"source_id"`
	Filename               string `json:"filename"`
	ContentType            string `json:"content_type"`
	ByteLength             int    `json:"byte_length"`
	SHA256                 string `json:"sha256"`
	ExtractionState        string `json:"extraction_state"`
	CounterpartyHint       string `json:"counterparty_hint"`
	ProjectID              string `json:"project_id"`
	AgreementID            string `json:"agreement_id"`
	SourceCreatedAt        string `json:"source_created_at"`
	LinkedAt               string `json:"linked_at"`
	SyntheticOnlyConfirmed bool   `json:"synthetic_only_confirmed"`
}

type sourceExtractionStatusMaterial struct {
	EventID         string `json:"event_id"`
	SourceID        string `json:"source_id"`
	SourceSHA256    string `json:"source_sha256"`
	Version         int    `json:"version"`
	SupersedesEvent string `json:"supersedes_event_id,omitempty"`
	PreviousState   string `json:"previous_state"`
	NewState        string `json:"new_state"`
	RecordedAt      string `json:"recorded_at"`
}

// ImportSyntheticSessionSource copies one exact session source into the
// synthetic-only execution ledger. Repeated imports are idempotent and never
// replace source bytes or the original extraction state.
func (l *Ledger) ImportSyntheticSessionSource(ctx context.Context, source SyntheticSessionSource, extractionState string, confirmSyntheticOnly bool) (SourceFrontierEntry, error) {
	if l == nil || l.db == nil || l.lock == nil {
		return SourceFrontierEntry{}, ErrLedgerUnavailable
	}
	if !confirmSyntheticOnly || !validSyntheticSessionSource(source, extractionState) {
		return SourceFrontierEntry{}, ErrInvalidSyntheticSource
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("begin synthetic source sync: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifySyntheticSessionImportState(ctx, tx); err != nil {
		return SourceFrontierEntry{}, err
	}
	entry, err := importSyntheticSessionSourceTx(ctx, tx, source, extractionState)
	if err != nil {
		return SourceFrontierEntry{}, err
	}
	if err := invalidateStaleApprovedDraftsTx(ctx, tx); err != nil {
		return SourceFrontierEntry{}, err
	}
	if err := tx.Commit(); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("commit synthetic source sync: %w", err)
	}
	return entry, nil
}

func verifySyntheticSessionImportState(ctx context.Context, tx *sql.Tx) error {
	if err := ensureLedgerUsable(ctx, tx); err != nil {
		return err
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
	return nil
}

func importSyntheticSessionSourceTx(ctx context.Context, tx *sql.Tx, source SyntheticSessionSource, extractionState string) (SourceFrontierEntry, error) {
	var existingSHA, existingFilename, existingContentType, existingCounterparty, existingProject, existingAgreement string
	var existingBytes []byte
	err := tx.QueryRowContext(ctx, `SELECT source.sha256, source.filename, source.content_type, source.raw_bytes,
		source.counterparty_hint, source.project_id, source.agreement_id
		FROM sources AS source JOIN synthetic_session_source_links AS link ON link.source_id=source.source_id
		WHERE source.source_id=?`, source.SourceID).Scan(&existingSHA, &existingFilename, &existingContentType, &existingBytes,
		&existingCounterparty, &existingProject, &existingAgreement)
	if err == nil {
		if existingSHA != source.SHA256 || existingFilename != source.Filename || existingContentType != source.ContentType ||
			!equalBytes(existingBytes, source.Content) || existingCounterparty != source.Counterparty ||
			existingProject != source.ProjectID || existingAgreement != source.AgreementID {
			return SourceFrontierEntry{}, ErrSyntheticSourceImportConflict
		}
		entry, readErr := readSourceFrontierEntry(ctx, tx, source.SourceID)
		if readErr != nil {
			return SourceFrontierEntry{}, readErr
		}
		return entry, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return SourceFrontierEntry{}, fmt.Errorf("check existing synthetic source link: %w", err)
	}
	var linkedSources int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM synthetic_session_source_links`).Scan(&linkedSources); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("count synthetic session source links: %w", err)
	}
	if linkedSources >= maxSyntheticSessionSourceLinks {
		return SourceFrontierEntry{}, ErrSyntheticSessionSourceLimit
	}
	var conflictingSource string
	if err := tx.QueryRowContext(ctx, `SELECT source_id FROM sources WHERE source_id=?`, source.SourceID).Scan(&conflictingSource); err == nil {
		return SourceFrontierEntry{}, ErrSyntheticSourceImportConflict
	} else if !errors.Is(err, sql.ErrNoRows) {
		return SourceFrontierEntry{}, fmt.Errorf("check existing execution source: %w", err)
	}

	linkedAt := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `INSERT INTO sources(source_id, filename, content_type, raw_bytes, byte_length, sha256,
		extraction_state, counterparty_hint, project_id, agreement_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, source.SourceID, source.Filename, source.ContentType,
		source.Content, source.ByteLength, source.SHA256, extractionState, source.Counterparty,
		source.ProjectID, source.AgreementID, source.CreatedAt); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("copy synthetic source into execution ledger: %w", err)
	}
	material := syntheticSessionSourceLinkMaterial{
		SourceID: source.SourceID, Filename: source.Filename, ContentType: source.ContentType,
		ByteLength: source.ByteLength, SHA256: source.SHA256, ExtractionState: extractionState,
		CounterpartyHint: source.Counterparty, ProjectID: source.ProjectID, AgreementID: source.AgreementID,
		SourceCreatedAt: source.CreatedAt, LinkedAt: linkedAt, SyntheticOnlyConfirmed: true,
	}
	digest, err := digestJSON(material)
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("digest synthetic source sync: %w", err)
	}
	sequence, err := appendLedgerHistory(ctx, tx, "source.session_synthetic_linked", source.SourceID, digest, linkedAt)
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("record synthetic source sync history: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO synthetic_session_source_links(source_id, source_sha256,
		initial_extraction_state, history_sequence, event_sha256, linked_at, synthetic_only)
		VALUES (?, ?, ?, ?, ?, ?, 1)`, source.SourceID, source.SHA256, extractionState, sequence, digest, linkedAt); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("append synthetic source sync receipt: %w", err)
	}
	entry, err := readSourceFrontierEntry(ctx, tx, source.SourceID)
	if err != nil {
		return SourceFrontierEntry{}, err
	}
	return entry, nil
}

// MarkSyntheticSessionSourceExtracted clears a matching blocker only after an
// explicit confirmation that the synthetic source has finished extraction.
func (l *Ledger) MarkSyntheticSessionSourceExtracted(ctx context.Context, sourceID string, confirm bool) (SourceFrontierEntry, error) {
	if l == nil || l.db == nil || l.lock == nil {
		return SourceFrontierEntry{}, ErrLedgerUnavailable
	}
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" || len(sourceID) > 128 || !confirm {
		return SourceFrontierEntry{}, ErrInvalidSyntheticSource
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("begin synthetic extraction completion: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureLedgerUsable(ctx, tx); err != nil {
		return SourceFrontierEntry{}, err
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return SourceFrontierEntry{}, err
	}
	if _, err := verifySourceScopeClassificationHistory(ctx, tx); err != nil {
		return SourceFrontierEntry{}, err
	}
	if _, err := verifySyntheticSessionSourceLinks(ctx, tx); err != nil {
		return SourceFrontierEntry{}, err
	}
	if _, err := verifySourceExtractionStatusHistory(ctx, tx); err != nil {
		return SourceFrontierEntry{}, err
	}

	var sourceSHA, previousState string
	err = tx.QueryRowContext(ctx, `SELECT source.sha256, source.extraction_state
		FROM sources AS source JOIN synthetic_session_source_links AS link ON link.source_id=source.source_id
		WHERE source.source_id=?`, sourceID).Scan(&sourceSHA, &previousState)
	if errors.Is(err, sql.ErrNoRows) {
		return SourceFrontierEntry{}, ErrSourceFrontierNotFound
	}
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("read synthetic source extraction state: %w", err)
	}
	if previousState == "extracted" {
		entry, readErr := readSourceFrontierEntry(ctx, tx, sourceID)
		if readErr != nil {
			return SourceFrontierEntry{}, readErr
		}
		if err := tx.Commit(); err != nil {
			return SourceFrontierEntry{}, fmt.Errorf("finish idempotent extraction completion: %w", err)
		}
		return entry, nil
	}
	if previousState != "pending" && previousState != "failed" {
		return SourceFrontierEntry{}, ErrSourceFrontierNotClassifiable
	}
	var previousEventID string
	var previousVersion int
	err = tx.QueryRowContext(ctx, `SELECT extraction_event_id, version FROM source_extraction_status_events
		WHERE source_id=? ORDER BY version DESC LIMIT 1`, sourceID).Scan(&previousEventID, &previousVersion)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SourceFrontierEntry{}, fmt.Errorf("read prior extraction completion event: %w", err)
	}
	if errors.Is(err, sql.ErrNoRows) {
		previousEventID = ""
		previousVersion = 0
	}
	eventID, err := newExecutionID("xtr")
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("create extraction completion event ID: %w", err)
	}
	recordedAt := time.Now().UTC().Format(time.RFC3339Nano)
	material := sourceExtractionStatusMaterial{
		EventID: eventID, SourceID: sourceID, SourceSHA256: sourceSHA, Version: previousVersion + 1,
		SupersedesEvent: previousEventID, PreviousState: previousState, NewState: "extracted", RecordedAt: recordedAt,
	}
	digest, err := digestJSON(material)
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("digest extraction completion event: %w", err)
	}
	sequence, err := appendLedgerHistory(ctx, tx, "source.extraction.completed", eventID, digest, recordedAt)
	if err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("record extraction completion history: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sources SET extraction_state='extracted' WHERE source_id=?`, sourceID); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("mark synthetic source extracted: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO source_extraction_status_events(extraction_event_id, source_id,
		history_sequence, event_sha256, version, supersedes_event_id, previous_state, new_state, recorded_at)
		VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), ?, 'extracted', ?)`, eventID, sourceID, sequence, digest,
		material.Version, previousEventID, previousState, recordedAt); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("append extraction completion event: %w", err)
	}
	entry, err := readSourceFrontierEntry(ctx, tx, sourceID)
	if err != nil {
		return SourceFrontierEntry{}, err
	}
	if err := tx.Commit(); err != nil {
		return SourceFrontierEntry{}, fmt.Errorf("commit extraction completion: %w", err)
	}
	return entry, nil
}

func validSyntheticSessionSource(source SyntheticSessionSource, extractionState string) bool {
	if source.SourceID == "" || len(source.SourceID) > 128 || source.Filename == "" || len(source.Filename) > 255 ||
		source.ContentType == "" || len(source.ContentType) > 160 || source.ByteLength != len(source.Content) ||
		source.ByteLength <= 0 || source.ByteLength > 1<<20 || !utf8.Valid(source.Content) ||
		!isSHA256Hex(source.SHA256) || extractionState != "pending" && extractionState != "failed" && extractionState != "extracted" ||
		source.CreatedAt == "" {
		return false
	}
	contentDigest := sha256.Sum256(source.Content)
	if hex.EncodeToString(contentDigest[:]) != source.SHA256 {
		return false
	}
	for _, value := range []string{source.SourceID, source.Filename, source.ContentType, source.Counterparty, source.CreatedAt} {
		if !utf8.ValidString(value) {
			return false
		}
		for _, character := range value {
			if unicode.IsControl(character) {
				return false
			}
		}
	}
	projectID, err := normalizeSourceScopeID(source.ProjectID, false)
	if err != nil || projectID != source.ProjectID {
		return false
	}
	agreementID, err := normalizeSourceScopeID(source.AgreementID, false)
	if err != nil || agreementID != source.AgreementID {
		return false
	}
	return len(source.Counterparty) <= 160
}

func verifySyntheticSessionSourceLinks(ctx context.Context, tx *sql.Tx) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT link.source_id, link.source_sha256, link.initial_extraction_state,
		link.history_sequence, link.event_sha256, link.linked_at, link.synthetic_only,
		source.filename, source.content_type, source.byte_length, source.raw_bytes, source.sha256,
		source.counterparty_hint, source.project_id, source.agreement_id, source.created_at,
		COALESCE(event.event_kind, ''), COALESCE(event.entity_id, ''), COALESCE(event.detail_sha256, ''), COALESCE(event.occurred_at, '')
		FROM synthetic_session_source_links AS link
		LEFT JOIN sources AS source ON source.source_id=link.source_id
		LEFT JOIN history_events AS event ON event.sequence=link.history_sequence
		ORDER BY link.source_id`)
	if err != nil {
		return 0, ErrLedgerUnavailable
	}
	defer rows.Close()
	checked := 0
	for rows.Next() {
		var material syntheticSessionSourceLinkMaterial
		var sequence int64
		var syntheticOnly int
		var rawBytes []byte
		var sourceSHA, eventDigest, eventKind, eventEntity, historyDigest, eventAt string
		if err := rows.Scan(&material.SourceID, &material.SHA256, &material.ExtractionState, &sequence, &eventDigest, &material.LinkedAt,
			&syntheticOnly, &material.Filename, &material.ContentType, &material.ByteLength, &rawBytes, &sourceSHA,
			&material.CounterpartyHint, &material.ProjectID, &material.AgreementID, &material.SourceCreatedAt,
			&eventKind, &eventEntity, &historyDigest, &eventAt); err != nil {
			return 0, ErrLedgerUnavailable
		}
		contentDigest := sha256.Sum256(rawBytes)
		material.SyntheticOnlyConfirmed = syntheticOnly == 1
		expected, digestErr := digestJSON(material)
		if material.SourceID == "" || !isSHA256Hex(sourceSHA) || sourceSHA != material.SHA256 || len(rawBytes) != material.ByteLength ||
			hex.EncodeToString(contentDigest[:]) != sourceSHA || syntheticOnly != 1 || digestErr != nil || expected != eventDigest ||
			eventKind != "source.session_synthetic_linked" || eventEntity != material.SourceID || historyDigest != expected || eventAt != material.LinkedAt {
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
		LEFT JOIN synthetic_session_source_links AS link ON link.history_sequence=event.sequence
		WHERE event.event_kind='source.session_synthetic_linked' AND link.source_id IS NULL`).Scan(&orphaned); err != nil {
		return 0, ErrLedgerUnavailable
	}
	if orphaned != 0 {
		return 0, ErrExecutionReceiptIntegrity
	}
	return checked, nil
}

func verifySourceExtractionStatusHistory(ctx context.Context, tx *sql.Tx) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT event.extraction_event_id, event.source_id, event.version,
		COALESCE(event.supersedes_event_id, ''), event.previous_state, event.new_state, event.recorded_at,
		event.history_sequence, event.event_sha256, COALESCE(source.sha256, ''),
		COALESCE(history.event_kind, ''), COALESCE(history.entity_id, ''), COALESCE(history.detail_sha256, ''), COALESCE(history.occurred_at, '')
		FROM source_extraction_status_events AS event
		LEFT JOIN sources AS source ON source.source_id=event.source_id
		LEFT JOIN history_events AS history ON history.sequence=event.history_sequence
		ORDER BY event.source_id, event.version`)
	if err != nil {
		return 0, ErrLedgerUnavailable
	}
	defer rows.Close()
	checked := 0
	previousSourceID, previousEventID, priorState := "", "", ""
	previousVersion := 0
	for rows.Next() {
		var material sourceExtractionStatusMaterial
		var sequence int64
		var eventSHA, sourceSHA, historyKind, historyEntity, historyDigest, historyAt string
		if err := rows.Scan(&material.EventID, &material.SourceID, &material.Version, &material.SupersedesEvent,
			&material.PreviousState, &material.NewState, &material.RecordedAt, &sequence, &eventSHA, &sourceSHA,
			&historyKind, &historyEntity, &historyDigest, &historyAt); err != nil {
			return 0, ErrLedgerUnavailable
		}
		material.SourceSHA256 = sourceSHA
		if material.SourceID != previousSourceID {
			previousEventID, previousVersion, priorState = "", 0, ""
		}
		if priorState == "" {
			if err := tx.QueryRowContext(ctx, `SELECT initial_extraction_state FROM synthetic_session_source_links WHERE source_id=?`, material.SourceID).Scan(&priorState); err != nil {
				return 0, ErrExecutionReceiptIntegrity
			}
		}
		expected, digestErr := digestJSON(material)
		if material.EventID == "" || material.SourceID == "" || material.Version != previousVersion+1 ||
			material.SupersedesEvent != previousEventID || material.PreviousState != priorState || material.NewState != "extracted" ||
			(material.PreviousState != "pending" && material.PreviousState != "failed") || !isSHA256Hex(sourceSHA) ||
			sequence <= 0 || digestErr != nil || expected != eventSHA || historyKind != "source.extraction.completed" ||
			historyEntity != material.EventID || historyDigest != eventSHA || historyAt != material.RecordedAt {
			return 0, ErrExecutionReceiptIntegrity
		}
		previousSourceID, previousEventID, previousVersion, priorState = material.SourceID, material.EventID, material.Version, material.NewState
		checked++
	}
	if err := rows.Err(); err != nil {
		return 0, ErrLedgerUnavailable
	}
	if err := rows.Close(); err != nil {
		return 0, ErrLedgerUnavailable
	}
	var rowsToCheck *sql.Rows
	rowsToCheck, err = tx.QueryContext(ctx, `SELECT link.source_id, link.initial_extraction_state, source.extraction_state,
		(SELECT count(*) FROM source_extraction_status_events AS event WHERE event.source_id=link.source_id),
		(SELECT count(*) FROM source_extraction_events AS event WHERE event.source_id=link.source_id)
		FROM synthetic_session_source_links AS link JOIN sources AS source ON source.source_id=link.source_id`)
	if err != nil {
		return 0, ErrLedgerUnavailable
	}
	for rowsToCheck.Next() {
		var sourceID, initialState, actualState string
		var hashedCount, triggerCount int
		if err := rowsToCheck.Scan(&sourceID, &initialState, &actualState, &hashedCount, &triggerCount); err != nil {
			_ = rowsToCheck.Close()
			return 0, ErrLedgerUnavailable
		}
		expectedState := initialState
		if hashedCount > 0 {
			expectedState = "extracted"
		}
		if actualState != expectedState || hashedCount != triggerCount {
			_ = rowsToCheck.Close()
			return 0, ErrExecutionReceiptIntegrity
		}
	}
	if err := rowsToCheck.Err(); err != nil {
		_ = rowsToCheck.Close()
		return 0, ErrLedgerUnavailable
	}
	if err := rowsToCheck.Close(); err != nil {
		return 0, ErrLedgerUnavailable
	}
	var orphaned int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM history_events AS event
		LEFT JOIN source_extraction_status_events AS status ON status.history_sequence=event.sequence
		WHERE event.event_kind='source.extraction.completed' AND status.extraction_event_id IS NULL`).Scan(&orphaned); err != nil {
		return 0, ErrLedgerUnavailable
	}
	if orphaned != 0 {
		return 0, ErrExecutionReceiptIntegrity
	}
	return checked, nil
}

func ensureLedgerUsable(ctx context.Context, tx *sql.Tx) error {
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil {
		return ErrLedgerUnavailable
	}
	if quarantined != 0 {
		return ErrLedgerQuarantined
	}
	return nil
}

func equalBytes(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
