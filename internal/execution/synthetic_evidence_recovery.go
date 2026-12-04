package execution

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// SyntheticSessionEvidenceSnapshot is the exact synthetic source and accepted
// assertions retained by the explicit P0 synchronization path. It excludes
// tombstoned sources so recovery cannot resurrect forgotten evidence.
type SyntheticSessionEvidenceSnapshot struct {
	Source          SyntheticSessionSource
	ExtractionState string
	Assertions      []SyntheticSessionAssertion
}

// LoadSyntheticSessionEvidence returns only integrity-verified, explicitly
// synthetic source links and their linked accepted assertion versions. It is
// intended to hydrate the session evidence view after a product service
// restart; it does not qualify the store for personal data.
func (l *Ledger) LoadSyntheticSessionEvidence(ctx context.Context) ([]SyntheticSessionEvidenceSnapshot, error) {
	if l == nil || l.db == nil || ctx == nil {
		return nil, ErrLedgerUnavailable
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin synthetic evidence recovery read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureLedgerUsable(ctx, tx); err != nil {
		return nil, err
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return nil, err
	}
	if _, err := verifySyntheticSessionSourceLinks(ctx, tx); err != nil {
		return nil, err
	}
	if _, err := verifySyntheticSessionAssertionLinks(ctx, tx); err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, `SELECT source.source_id, source.filename, source.content_type,
		source.raw_bytes, source.byte_length, source.sha256, source.counterparty_hint,
		source.project_id, source.agreement_id, source.created_at, source.extraction_state
		FROM sources AS source
		JOIN synthetic_session_source_links AS link ON link.source_id=source.source_id
		WHERE link.synthetic_only=1 AND COALESCE(source.tombstoned_at, '')=''
		ORDER BY source.created_at, source.source_id`)
	if err != nil {
		return nil, fmt.Errorf("read synthetic evidence recovery sources: %w", err)
	}
	snapshots := make([]SyntheticSessionEvidenceSnapshot, 0)
	bySource := make(map[string]int)
	for rows.Next() {
		var snapshot SyntheticSessionEvidenceSnapshot
		if err := rows.Scan(&snapshot.Source.SourceID, &snapshot.Source.Filename, &snapshot.Source.ContentType,
			&snapshot.Source.Content, &snapshot.Source.ByteLength, &snapshot.Source.SHA256,
			&snapshot.Source.Counterparty, &snapshot.Source.ProjectID, &snapshot.Source.AgreementID,
			&snapshot.Source.CreatedAt, &snapshot.ExtractionState); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan synthetic evidence recovery source: %w", err)
		}
		snapshot.Source.Content = append([]byte(nil), snapshot.Source.Content...)
		if len(snapshots) >= maxSyntheticSessionSourceLinks || !validSyntheticSessionSource(snapshot.Source, snapshot.ExtractionState) {
			_ = rows.Close()
			return nil, ErrExecutionReceiptIntegrity
		}
		bySource[snapshot.Source.SourceID] = len(snapshots)
		snapshot.Assertions = make([]SyntheticSessionAssertion, 0)
		snapshots = append(snapshots, snapshot)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("iterate synthetic evidence recovery sources: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close synthetic evidence recovery sources: %w", err)
	}

	assertionRows, err := tx.QueryContext(ctx, `SELECT link.source_id, assertion.assertion_id, assertion.version,
		assertion.project_id, assertion.agreement_id, assertion.predicate, assertion.value_text,
		assertion.valid_from, assertion.valid_until, COALESCE(assertion.supersedes_assertion_id, ''),
		assertion.owner_validation, assertion.evidence_span_id, span.start_byte, span.end_byte,
		span.quote_text, span.created_at, assertion.source_id, assertion.source_sha256, assertion.recorded_at
		FROM synthetic_session_assertion_links AS link
		JOIN assertions AS assertion ON assertion.assertion_id=link.assertion_id AND assertion.version=link.assertion_version
		JOIN source_spans AS span ON span.span_id=link.span_id
		JOIN sources AS source ON source.source_id=link.source_id
		JOIN synthetic_session_source_links AS source_link ON source_link.source_id=source.source_id
		WHERE source_link.synthetic_only=1 AND COALESCE(source.tombstoned_at, '')=''
		ORDER BY link.source_id, assertion.recorded_at, assertion.assertion_id, assertion.version`)
	if err != nil {
		return nil, fmt.Errorf("read synthetic evidence recovery assertions: %w", err)
	}
	for assertionRows.Next() {
		var sourceID string
		var assertion SyntheticSessionAssertion
		if err := assertionRows.Scan(&sourceID, &assertion.AssertionID, &assertion.Version,
			&assertion.ProjectID, &assertion.AgreementID, &assertion.Predicate, &assertion.Value,
			&assertion.ValidFrom, &assertion.ValidUntil, &assertion.SupersedesAssertionID,
			&assertion.OwnerValidation, &assertion.EvidenceSpanID, &assertion.SpanStartByte, &assertion.SpanEndByte,
			&assertion.SpanQuote, &assertion.SpanCreatedAt, &assertion.SourceID, &assertion.SourceSHA256, &assertion.RecordedAt); err != nil {
			_ = assertionRows.Close()
			return nil, fmt.Errorf("scan synthetic evidence recovery assertion: %w", err)
		}
		index, ok := bySource[sourceID]
		if !ok || assertion.SourceID != sourceID || len(snapshots[index].Assertions) >= maxSyntheticSessionAssertionsPerSource ||
			!validSyntheticSessionAssertion(snapshots[index].Source, assertion) {
			_ = assertionRows.Close()
			return nil, ErrExecutionReceiptIntegrity
		}
		snapshots[index].Assertions = append(snapshots[index].Assertions, assertion)
	}
	if err := assertionRows.Err(); err != nil {
		_ = assertionRows.Close()
		return nil, fmt.Errorf("iterate synthetic evidence recovery assertions: %w", err)
	}
	if err := assertionRows.Close(); err != nil {
		return nil, fmt.Errorf("close synthetic evidence recovery assertions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		if errors.Is(err, sql.ErrTxDone) {
			return nil, ErrLedgerUnavailable
		}
		return nil, fmt.Errorf("finish synthetic evidence recovery read: %w", err)
	}
	return snapshots, nil
}
