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
)

// SourceScopeProof is supplied only by the trusted API adapter after it has
// validated the exact accepted assertion under the Evidence store read lock.
// It contains hashes and coordinates, never source text or assertion values.
type SourceScopeProof struct {
	ClassifiedSourceID     string
	ClassifiedSourceSHA256 string
	AssertionID            string
	AssertionVersion       int
	AssertionSHA256        string
	ProjectID              string
	AgreementID            string
	SourceID               string
	SourceSHA256           string
	SpanID                 string
	SpanStartByte          int
	SpanEndByte            int
	SpanSHA256             string
	ValidFrom              string
	ValidUntil             string
	CheckedAt              time.Time
}

// SourceScopeProofReceipt is an append-only classification-proof reference.
// Currentness is never inferred from this receipt: the API must revalidate it
// against Evidence before any scope-dependent use.
type SourceScopeProofReceipt struct {
	ReceiptID              string    `json:"proof_receipt_id"`
	ScopeEventID           string    `json:"scope_event_id"`
	ClassifiedSourceID     string    `json:"classified_source_id"`
	ClassifiedSourceSHA256 string    `json:"classified_source_sha256"`
	EvidenceSourceID       string    `json:"evidence_source_id"`
	EvidenceSourceSHA256   string    `json:"evidence_source_sha256"`
	AssertionID            string    `json:"assertion_id"`
	AssertionVersion       int       `json:"assertion_version"`
	AssertionSHA256        string    `json:"assertion_sha256"`
	ProjectID              string    `json:"project_id"`
	AgreementID            string    `json:"agreement_id,omitempty"`
	SpanID                 string    `json:"span_id"`
	SpanStartByte          int       `json:"span_start_byte"`
	SpanEndByte            int       `json:"span_end_byte"`
	SpanSHA256             string    `json:"span_sha256"`
	ValidFrom              string    `json:"valid_from,omitempty"`
	ValidUntil             string    `json:"valid_until,omitempty"`
	CheckedAt              time.Time `json:"checked_at"`
	ProofSHA256            string    `json:"proof_sha256"`
}

type sourceScopeProofMaterial struct {
	Domain                 string    `json:"domain"`
	Version                int       `json:"version"`
	ScopeEventID           string    `json:"scope_event_id"`
	ClassifiedSourceID     string    `json:"classified_source_id"`
	ClassifiedSourceSHA256 string    `json:"classified_source_sha256"`
	EvidenceSourceID       string    `json:"evidence_source_id"`
	EvidenceSourceSHA256   string    `json:"evidence_source_sha256"`
	AssertionID            string    `json:"assertion_id"`
	AssertionVersion       int       `json:"assertion_version"`
	AssertionSHA256        string    `json:"assertion_sha256"`
	ProjectID              string    `json:"project_id"`
	AgreementID            string    `json:"agreement_id"`
	SpanID                 string    `json:"span_id"`
	SpanStartByte          int       `json:"span_start_byte"`
	SpanEndByte            int       `json:"span_end_byte"`
	SpanSHA256             string    `json:"span_sha256"`
	ValidFrom              string    `json:"valid_from"`
	ValidUntil             string    `json:"valid_until"`
	CheckedAt              time.Time `json:"checked_at"`
}

type sourceScopeProofInvalidationMaterial struct {
	Domain       string    `json:"domain"`
	Version      int       `json:"version"`
	Invalidation string    `json:"invalidation_id"`
	ReceiptID    string    `json:"proof_receipt_id"`
	Reason       string    `json:"reason"`
	Invalidated  time.Time `json:"invalidated_at"`
}

type sourceScopeAssertionDigestMaterial struct {
	ID                  string    `json:"id"`
	ProjectID           string    `json:"project_id,omitempty"`
	AgreementID         string    `json:"agreement_id,omitempty"`
	Predicate           string    `json:"predicate"`
	Value               string    `json:"value"`
	Version             int       `json:"version"`
	ValidFrom           string    `json:"valid_from,omitempty"`
	ValidUntil          string    `json:"valid_until,omitempty"`
	SupersedesAssertion string    `json:"supersedes_assertion_id,omitempty"`
	OwnerValidation     string    `json:"owner_validation"`
	EvidenceSpanID      string    `json:"evidence_span_id"`
	SourceID            string    `json:"source_id"`
	SourceSHA256        string    `json:"source_sha256"`
	RecordedAt          time.Time `json:"recorded_at"`
}

var sourceScopeProofInvalidationReasons = map[string]struct{}{
	"assertion_missing": {}, "assertion_mismatch": {}, "assertion_retracted": {}, "assertion_held": {},
	"assertion_superseded": {}, "assertion_not_current": {}, "assertion_conflict": {},
	"source_missing": {}, "source_mismatch": {}, "span_mismatch": {}, "scope_mismatch": {},
	"evidence_unavailable": {},
}

// ListActiveSourceScopeProofs returns current ledger receipts that have not
// already been invalidated. A caller still must check every row against the
// live Evidence store while holding its read lock.
func (l *Ledger) ListActiveSourceScopeProofs(ctx context.Context) ([]SourceScopeProofReceipt, error) {
	if l == nil || l.db == nil {
		return nil, ErrLedgerUnavailable
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin source scope proof read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil {
		return nil, ErrLedgerUnavailable
	}
	if quarantined != 0 {
		return nil, ErrLedgerQuarantined
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return nil, err
	}
	if _, err := verifySourceScopeClassificationHistory(ctx, tx); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT receipt.proof_receipt_id, receipt.scope_event_id,
		receipt.classified_source_id, receipt.classified_source_sha256, receipt.evidence_source_id, receipt.evidence_source_sha256,
		receipt.assertion_id, receipt.assertion_version, receipt.assertion_sha256,
		receipt.project_id, receipt.agreement_id, receipt.span_id, receipt.span_start_byte, receipt.span_end_byte,
		receipt.span_sha256, receipt.valid_from, receipt.valid_until, receipt.checked_at, receipt.proof_sha256
		FROM source_scope_proof_receipts AS receipt
		JOIN source_scope_events AS scope ON scope.scope_event_id=receipt.scope_event_id
		LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.proof_receipt_id=receipt.proof_receipt_id
		WHERE invalidation.invalidation_id IS NULL AND scope.version=(
			SELECT MAX(latest.version) FROM source_scope_events AS latest WHERE latest.source_id=scope.source_id
		) ORDER BY receipt.classified_source_id, receipt.history_sequence`)
	if err != nil {
		return nil, ErrLedgerUnavailable
	}
	defer rows.Close()
	proofs := make([]SourceScopeProofReceipt, 0)
	for rows.Next() {
		var proof SourceScopeProofReceipt
		var checkedAt string
		if err := rows.Scan(&proof.ReceiptID, &proof.ScopeEventID, &proof.ClassifiedSourceID, &proof.ClassifiedSourceSHA256,
			&proof.EvidenceSourceID, &proof.EvidenceSourceSHA256,
			&proof.AssertionID, &proof.AssertionVersion, &proof.AssertionSHA256, &proof.ProjectID, &proof.AgreementID,
			&proof.SpanID, &proof.SpanStartByte, &proof.SpanEndByte, &proof.SpanSHA256, &proof.ValidFrom,
			&proof.ValidUntil, &checkedAt, &proof.ProofSHA256); err != nil {
			return nil, ErrLedgerUnavailable
		}
		proof.CheckedAt, err = time.Parse(time.RFC3339Nano, checkedAt)
		if err != nil {
			return nil, ErrExecutionReceiptIntegrity
		}
		proofs = append(proofs, proof)
	}
	if err := rows.Err(); err != nil {
		return nil, ErrLedgerUnavailable
	}
	if err := rows.Close(); err != nil {
		return nil, ErrLedgerUnavailable
	}
	if err := tx.Commit(); err != nil {
		return nil, ErrLedgerUnavailable
	}
	return proofs, nil
}

func sourceScopeProofReceiptMatches(receipt SourceScopeProofReceipt, proof SourceScopeProof) bool {
	return receipt.ClassifiedSourceID == proof.ClassifiedSourceID && receipt.ClassifiedSourceSHA256 == proof.ClassifiedSourceSHA256 &&
		receipt.EvidenceSourceID == proof.SourceID && receipt.EvidenceSourceSHA256 == proof.SourceSHA256 &&
		receipt.AssertionID == proof.AssertionID && receipt.AssertionVersion == proof.AssertionVersion &&
		receipt.AssertionSHA256 == proof.AssertionSHA256 && receipt.ProjectID == proof.ProjectID &&
		receipt.AgreementID == proof.AgreementID && receipt.SpanID == proof.SpanID &&
		receipt.SpanStartByte == proof.SpanStartByte && receipt.SpanEndByte == proof.SpanEndByte &&
		receipt.SpanSHA256 == proof.SpanSHA256 && receipt.ValidFrom == proof.ValidFrom && receipt.ValidUntil == proof.ValidUntil
}

func (p SourceScopeProof) validate(sourceID, projectID, agreementID string) error {
	if p.ClassifiedSourceID == "" || p.ClassifiedSourceID != sourceID || !isSHA256Hex(p.ClassifiedSourceSHA256) ||
		p.AssertionID == "" || p.AssertionVersion < 1 || !isSHA256Hex(p.AssertionSHA256) ||
		p.ProjectID == "" || p.ProjectID != projectID || p.AgreementID != agreementID ||
		p.SourceID == "" || !isSHA256Hex(p.SourceSHA256) ||
		p.SpanID == "" || p.SpanStartByte < 0 || p.SpanEndByte <= p.SpanStartByte || !isSHA256Hex(p.SpanSHA256) ||
		p.CheckedAt.IsZero() {
		return ErrInvalidSourceScopeProof
	}
	for _, value := range []string{p.ClassifiedSourceID, p.AssertionID, p.ProjectID, p.AgreementID, p.SourceID, p.SpanID, p.ValidFrom, p.ValidUntil} {
		if strings.TrimSpace(value) != value || len(value) > 256 || strings.ContainsAny(value, "\x00\r\n") {
			return ErrInvalidSourceScopeProof
		}
	}
	if p.ValidFrom != "" {
		date, err := time.Parse("2006-01-02", p.ValidFrom)
		if err != nil || date.Format("2006-01-02") != p.ValidFrom {
			return ErrInvalidSourceScopeProof
		}
	}
	if p.ValidUntil != "" {
		date, err := time.Parse("2006-01-02", p.ValidUntil)
		if err != nil || date.Format("2006-01-02") != p.ValidUntil {
			return ErrInvalidSourceScopeProof
		}
	}
	if p.ValidFrom != "" && p.ValidUntil != "" && p.ValidUntil <= p.ValidFrom {
		return ErrInvalidSourceScopeProof
	}
	if p.CheckedAt.UTC().After(time.Now().UTC().Add(time.Second)) {
		return ErrInvalidSourceScopeProof
	}
	return nil
}

func sourceScopeProofMaterialFor(scopeEventID string, proof SourceScopeProof) sourceScopeProofMaterial {
	return sourceScopeProofMaterial{
		Domain: "bhg.execution.source-scope-proof", Version: 1,
		ScopeEventID: scopeEventID, ClassifiedSourceID: proof.ClassifiedSourceID, ClassifiedSourceSHA256: proof.ClassifiedSourceSHA256,
		EvidenceSourceID: proof.SourceID, EvidenceSourceSHA256: proof.SourceSHA256,
		AssertionID: proof.AssertionID, AssertionVersion: proof.AssertionVersion, AssertionSHA256: proof.AssertionSHA256,
		ProjectID: proof.ProjectID, AgreementID: proof.AgreementID,
		SpanID: proof.SpanID, SpanStartByte: proof.SpanStartByte, SpanEndByte: proof.SpanEndByte,
		SpanSHA256: proof.SpanSHA256, ValidFrom: proof.ValidFrom, ValidUntil: proof.ValidUntil,
		CheckedAt: proof.CheckedAt.UTC(),
	}
}

func insertSourceScopeProofReceipt(ctx context.Context, tx *sql.Tx, scopeEventID string, proof SourceScopeProof) (string, error) {
	if err := proof.validate(proof.ClassifiedSourceID, proof.ProjectID, proof.AgreementID); err != nil {
		return "", err
	}
	if err := verifySourceScopeProofBinding(ctx, tx, scopeEventID, proof); err != nil {
		return "", err
	}
	receiptID, err := newExecutionID("ssp")
	if err != nil {
		return "", err
	}
	material := sourceScopeProofMaterialFor(scopeEventID, proof)
	digest, err := digestJSON(material)
	if err != nil {
		return "", err
	}
	checkedAt := proof.CheckedAt.UTC().Format(time.RFC3339Nano)
	sequence, err := appendLedgerHistory(ctx, tx, "source.scope.proof.recorded", receiptID, digest, checkedAt)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO source_scope_proof_receipts(
		proof_receipt_id, scope_event_id, classified_source_id, classified_source_sha256,
		evidence_source_id, evidence_source_sha256, assertion_id, assertion_version, assertion_sha256,
		project_id, agreement_id, span_id, span_start_byte, span_end_byte, span_sha256, valid_from, valid_until,
		checked_at, proof_sha256, history_sequence
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		receiptID, scopeEventID, proof.ClassifiedSourceID, proof.ClassifiedSourceSHA256, proof.SourceID, proof.SourceSHA256,
		proof.AssertionID, proof.AssertionVersion,
		proof.AssertionSHA256, proof.ProjectID, proof.AgreementID, proof.SpanID, proof.SpanStartByte, proof.SpanEndByte,
		proof.SpanSHA256, proof.ValidFrom, proof.ValidUntil, checkedAt, digest, sequence)
	if err != nil {
		return "", err
	}
	return receiptID, nil
}

func verifySourceScopeProofBinding(ctx context.Context, tx *sql.Tx, scopeEventID string, proof SourceScopeProof) error {
	var scopeSourceID, scopeProjectID, scopeAgreementID, scopeSourceSHA string
	if err := tx.QueryRowContext(ctx, `SELECT scope.source_id, scope.project_id, scope.agreement_id, source.sha256
		FROM source_scope_events AS scope JOIN sources AS source ON source.source_id=scope.source_id
		WHERE scope.scope_event_id=?`, scopeEventID).Scan(&scopeSourceID, &scopeProjectID, &scopeAgreementID, &scopeSourceSHA); err != nil {
		return ErrExecutionReceiptIntegrity
	}
	if proof.ClassifiedSourceID != scopeSourceID || proof.ClassifiedSourceSHA256 != scopeSourceSHA ||
		proof.ProjectID != scopeProjectID || proof.AgreementID != scopeAgreementID {
		return ErrInvalidSourceScopeProof
	}
	var linkSourceID, linkSourceSHA, linkAssertionSHA, linkSpanID, linkSpanSHA string
	var assertionSourceID, assertionSourceSHA, assertionProjectID, assertionAgreementID string
	var assertionVersion, spanStartByte, spanEndByte int
	var assertionPredicate, assertionValue, assertionValidFrom, assertionValidUntil, assertionSpanID string
	var assertionSupersedes, assertionOwnerValidation, assertionRecordedAt string
	err := tx.QueryRowContext(ctx, `SELECT link.source_id, link.source_sha256, link.assertion_sha256, link.span_id,
		link.span_sha256, assertion.project_id, assertion.agreement_id, assertion.predicate, assertion.value_text,
		assertion.valid_from, assertion.valid_until, COALESCE(assertion.supersedes_assertion_id, ''), assertion.owner_validation,
		assertion.evidence_span_id, assertion.source_id, assertion.source_sha256, assertion.version, assertion.recorded_at,
		span.start_byte, span.end_byte
		FROM synthetic_session_assertion_links AS link
		JOIN assertions AS assertion ON assertion.assertion_id=link.assertion_id AND assertion.version=link.assertion_version
		JOIN source_spans AS span ON span.span_id=link.span_id
		WHERE link.assertion_id=? AND link.assertion_version=?`, proof.AssertionID, proof.AssertionVersion).Scan(
		&linkSourceID, &linkSourceSHA, &linkAssertionSHA, &linkSpanID, &linkSpanSHA,
		&assertionProjectID, &assertionAgreementID, &assertionPredicate, &assertionValue,
		&assertionValidFrom, &assertionValidUntil, &assertionSupersedes, &assertionOwnerValidation,
		&assertionSpanID, &assertionSourceID, &assertionSourceSHA, &assertionVersion, &assertionRecordedAt,
		&spanStartByte, &spanEndByte)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidSourceScopeProof
		}
		return fmt.Errorf("%w: read exact linked assertion and span: %v", ErrLedgerUnavailable, err)
	}
	if linkSourceID != proof.SourceID || linkSourceSHA != proof.SourceSHA256 || linkSpanID != proof.SpanID || linkSpanSHA != proof.SpanSHA256 ||
		!isSHA256Hex(linkAssertionSHA) ||
		assertionOwnerValidation != "accepted_by_owner" || assertionSourceID != proof.SourceID || assertionSourceSHA != proof.SourceSHA256 ||
		assertionProjectID != proof.ProjectID || assertionAgreementID != proof.AgreementID || assertionValidFrom != proof.ValidFrom ||
		assertionValidUntil != proof.ValidUntil || assertionSpanID != proof.SpanID || linkSpanID != proof.SpanID ||
		assertionVersion != proof.AssertionVersion ||
		spanStartByte != proof.SpanStartByte || spanEndByte != proof.SpanEndByte {
		return ErrInvalidSourceScopeProof
	}
	recordedAt, err := time.Parse(time.RFC3339Nano, assertionRecordedAt)
	if err != nil {
		return ErrExecutionReceiptIntegrity
	}
	assertionDigest := sourceScopeAssertionDigestMaterial{
		ID: proof.AssertionID, ProjectID: assertionProjectID, AgreementID: assertionAgreementID,
		Predicate: assertionPredicate, Value: assertionValue, Version: assertionVersion,
		ValidFrom: assertionValidFrom, ValidUntil: assertionValidUntil, SupersedesAssertion: assertionSupersedes,
		OwnerValidation: assertionOwnerValidation, EvidenceSpanID: assertionSpanID, SourceID: assertionSourceID,
		SourceSHA256: assertionSourceSHA, RecordedAt: recordedAt,
	}
	encoded, err := json.Marshal(assertionDigest)
	if err != nil {
		return ErrLedgerUnavailable
	}
	digest := sha256.Sum256(encoded)
	if hex.EncodeToString(digest[:]) != proof.AssertionSHA256 {
		return ErrInvalidSourceScopeProof
	}
	return nil
}

func verifySourceScopeProofHistory(ctx context.Context, tx *sql.Tx) (int, int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT receipt.proof_receipt_id, receipt.scope_event_id,
		receipt.classified_source_id, receipt.classified_source_sha256,
		receipt.evidence_source_id, receipt.evidence_source_sha256,
		receipt.assertion_id, receipt.assertion_version, receipt.assertion_sha256,
		receipt.project_id, receipt.agreement_id, receipt.span_id, receipt.span_start_byte, receipt.span_end_byte,
		receipt.span_sha256, receipt.valid_from, receipt.valid_until, receipt.checked_at, receipt.proof_sha256,
		receipt.history_sequence, scope.source_id, scope.project_id, scope.agreement_id,
		COALESCE(classified_source.sha256, ''), COALESCE(evidence_source.sha256, ''),
		COALESCE(link.source_id, ''), COALESCE(link.source_sha256, ''),
		COALESCE(link.assertion_sha256, ''), COALESCE(link.span_id, ''), COALESCE(link.span_sha256, ''),
		COALESCE(assertion.project_id, ''), COALESCE(assertion.agreement_id, ''), COALESCE(assertion.predicate, ''),
		COALESCE(assertion.value_text, ''), COALESCE(assertion.version, 0), COALESCE(assertion.valid_from, ''),
		COALESCE(assertion.valid_until, ''), COALESCE(assertion.supersedes_assertion_id, ''),
		COALESCE(assertion.owner_validation, ''), COALESCE(assertion.evidence_span_id, ''),
		COALESCE(assertion.source_id, ''), COALESCE(assertion.source_sha256, ''), COALESCE(assertion.recorded_at, ''),
		COALESCE(span.start_byte, -1), COALESCE(span.end_byte, -1),
		COALESCE(history.event_kind, ''), COALESCE(history.entity_id, ''), COALESCE(history.detail_sha256, ''), COALESCE(history.occurred_at, '')
		FROM source_scope_proof_receipts AS receipt
		LEFT JOIN source_scope_events AS scope ON scope.scope_event_id=receipt.scope_event_id
		LEFT JOIN sources AS classified_source ON classified_source.source_id=receipt.classified_source_id
		LEFT JOIN sources AS evidence_source ON evidence_source.source_id=receipt.evidence_source_id
		LEFT JOIN synthetic_session_assertion_links AS link ON link.assertion_id=receipt.assertion_id AND link.assertion_version=receipt.assertion_version
		LEFT JOIN assertions AS assertion ON assertion.assertion_id=receipt.assertion_id AND assertion.version=receipt.assertion_version
		LEFT JOIN source_spans AS span ON span.span_id=receipt.span_id
		LEFT JOIN history_events AS history ON history.sequence=receipt.history_sequence
		ORDER BY receipt.history_sequence`)
	if err != nil {
		return 0, 0, ErrLedgerUnavailable
	}
	proofCount := 0
	for rows.Next() {
		var receipt SourceScopeProofReceipt
		var checkedAt string
		var sequence int64
		var scopeSourceID, scopeProjectID, scopeAgreementID, classifiedSourceSHA, evidenceSourceSHA string
		var linkSourceID, linkSourceSHA, linkAssertionSHA, linkSpanID, linkSpanSHA string
		var assertionProjectID, assertionAgreementID, assertionPredicate, assertionValue string
		var assertionVersion, assertionStart, assertionEnd int
		var assertionValidFrom, assertionValidUntil, assertionSupersedes, assertionOwner, assertionSpanID, assertionSourceID, assertionSourceSHA, assertionRecordedAt string
		var historyKind, historyEntity, historyDigest, historyAt string
		if err := rows.Scan(&receipt.ReceiptID, &receipt.ScopeEventID, &receipt.ClassifiedSourceID, &receipt.ClassifiedSourceSHA256,
			&receipt.EvidenceSourceID, &receipt.EvidenceSourceSHA256,
			&receipt.AssertionID, &receipt.AssertionVersion, &receipt.AssertionSHA256, &receipt.ProjectID, &receipt.AgreementID,
			&receipt.SpanID, &receipt.SpanStartByte, &receipt.SpanEndByte, &receipt.SpanSHA256, &receipt.ValidFrom,
			&receipt.ValidUntil, &checkedAt, &receipt.ProofSHA256, &sequence, &scopeSourceID, &scopeProjectID,
			&scopeAgreementID, &classifiedSourceSHA, &evidenceSourceSHA, &linkSourceID, &linkSourceSHA, &linkAssertionSHA, &linkSpanID, &linkSpanSHA,
			&assertionProjectID, &assertionAgreementID, &assertionPredicate, &assertionValue, &assertionVersion,
			&assertionValidFrom, &assertionValidUntil, &assertionSupersedes, &assertionOwner, &assertionSpanID,
			&assertionSourceID, &assertionSourceSHA, &assertionRecordedAt, &assertionStart, &assertionEnd,
			&historyKind, &historyEntity, &historyDigest, &historyAt); err != nil {
			_ = rows.Close()
			return 0, 0, ErrLedgerUnavailable
		}
		receipt.CheckedAt, err = time.Parse(time.RFC3339Nano, checkedAt)
		if err != nil {
			_ = rows.Close()
			return 0, 0, ErrExecutionReceiptIntegrity
		}
		proof := SourceScopeProof{
			ClassifiedSourceID: receipt.ClassifiedSourceID, ClassifiedSourceSHA256: receipt.ClassifiedSourceSHA256,
			AssertionID: receipt.AssertionID, AssertionVersion: receipt.AssertionVersion, AssertionSHA256: receipt.AssertionSHA256,
			ProjectID: receipt.ProjectID, AgreementID: receipt.AgreementID, SourceID: receipt.EvidenceSourceID,
			SourceSHA256: receipt.EvidenceSourceSHA256, SpanID: receipt.SpanID, SpanStartByte: receipt.SpanStartByte,
			SpanEndByte: receipt.SpanEndByte, SpanSHA256: receipt.SpanSHA256, ValidFrom: receipt.ValidFrom,
			ValidUntil: receipt.ValidUntil, CheckedAt: receipt.CheckedAt,
		}
		materialDigest, digestErr := digestJSON(sourceScopeProofMaterialFor(receipt.ScopeEventID, proof))
		recordedAt := checkedAt
		assertionTime, timeErr := time.Parse(time.RFC3339Nano, assertionRecordedAt)
		assertionMaterial := sourceScopeAssertionDigestMaterial{
			ID: receipt.AssertionID, ProjectID: assertionProjectID, AgreementID: assertionAgreementID,
			Predicate: assertionPredicate, Value: assertionValue, Version: assertionVersion,
			ValidFrom: assertionValidFrom, ValidUntil: assertionValidUntil, SupersedesAssertion: assertionSupersedes,
			OwnerValidation: assertionOwner, EvidenceSpanID: assertionSpanID, SourceID: assertionSourceID,
			SourceSHA256: assertionSourceSHA, RecordedAt: assertionTime,
		}
		assertionDigest, assertionDigestErr := digestJSON(assertionMaterial)
		if receipt.ReceiptID == "" || receipt.ScopeEventID == "" || receipt.ClassifiedSourceID != scopeSourceID ||
			receipt.ClassifiedSourceSHA256 != classifiedSourceSHA ||
			receipt.ProjectID != scopeProjectID || receipt.AgreementID != scopeAgreementID || receipt.EvidenceSourceID != linkSourceID ||
			receipt.EvidenceSourceID != assertionSourceID || receipt.EvidenceSourceSHA256 != evidenceSourceSHA ||
			receipt.EvidenceSourceSHA256 != linkSourceSHA || receipt.EvidenceSourceSHA256 != assertionSourceSHA || receipt.AssertionSHA256 != assertionDigest || receipt.AssertionID == "" ||
			assertionOwner != "accepted_by_owner" ||
			receipt.AssertionVersion != assertionVersion || receipt.ProjectID != assertionProjectID || receipt.AgreementID != assertionAgreementID ||
			receipt.SpanID != linkSpanID || receipt.SpanID != assertionSpanID || receipt.SpanSHA256 != linkSpanSHA ||
			receipt.SpanStartByte != assertionStart || receipt.SpanEndByte != assertionEnd || receipt.ValidFrom != assertionValidFrom ||
			receipt.ValidUntil != assertionValidUntil ||
			!isSHA256Hex(linkAssertionSHA) || !isSHA256Hex(receipt.ClassifiedSourceSHA256) || !isSHA256Hex(receipt.EvidenceSourceSHA256) || !isSHA256Hex(receipt.AssertionSHA256) ||
			!isSHA256Hex(receipt.SpanSHA256) || sequence <= 0 || digestErr != nil || materialDigest != receipt.ProofSHA256 ||
			timeErr != nil || assertionDigestErr != nil || historyKind != "source.scope.proof.recorded" ||
			historyEntity != receipt.ReceiptID || historyDigest != receipt.ProofSHA256 || historyAt != recordedAt {
			_ = rows.Close()
			return 0, 0, ErrExecutionReceiptIntegrity
		}
		proofCount++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, 0, ErrLedgerUnavailable
	}
	if err := rows.Close(); err != nil {
		return 0, 0, ErrLedgerUnavailable
	}
	var invalidRows *sql.Rows
	invalidRows, err = tx.QueryContext(ctx, `SELECT invalidation.invalidation_id, invalidation.proof_receipt_id,
		invalidation.reason, invalidation.invalidated_at, invalidation.evidence_sha256, invalidation.history_sequence,
		COALESCE(proof.proof_receipt_id, ''), COALESCE(history.event_kind, ''), COALESCE(history.entity_id, ''),
		COALESCE(history.detail_sha256, ''), COALESCE(history.occurred_at, '')
		FROM source_scope_proof_invalidations AS invalidation
		LEFT JOIN source_scope_proof_receipts AS proof ON proof.proof_receipt_id=invalidation.proof_receipt_id
		LEFT JOIN history_events AS history ON history.sequence=invalidation.history_sequence
		ORDER BY invalidation.history_sequence`)
	if err != nil {
		return 0, 0, ErrLedgerUnavailable
	}
	invalidationCount := 0
	for invalidRows.Next() {
		var invalidationID, receiptID, reason, invalidatedAt, evidenceSHA, historyKind, historyEntity, historyDigest, historyAt string
		var sequence int64
		var proofID string
		if err := invalidRows.Scan(&invalidationID, &receiptID, &reason, &invalidatedAt, &evidenceSHA, &sequence,
			&proofID, &historyKind, &historyEntity, &historyDigest, &historyAt); err != nil {
			_ = invalidRows.Close()
			return 0, 0, ErrLedgerUnavailable
		}
		at, parseErr := time.Parse(time.RFC3339Nano, invalidatedAt)
		material := sourceScopeProofInvalidationMaterial{
			Domain: "bhg.execution.source-scope-proof-invalidation", Version: 1,
			Invalidation: invalidationID, ReceiptID: receiptID, Reason: reason, Invalidated: at,
		}
		expected, digestErr := digestJSON(material)
		if _, ok := sourceScopeProofInvalidationReasons[reason]; !ok || invalidationID == "" || receiptID == "" || proofID != receiptID ||
			sequence <= 0 || parseErr != nil || digestErr != nil || !isSHA256Hex(evidenceSHA) || expected != evidenceSHA ||
			historyKind != "source.scope.proof.invalidated" || historyEntity != invalidationID ||
			historyDigest != evidenceSHA || historyAt != invalidatedAt {
			_ = invalidRows.Close()
			return 0, 0, ErrExecutionReceiptIntegrity
		}
		invalidationCount++
	}
	if err := invalidRows.Err(); err != nil {
		_ = invalidRows.Close()
		return 0, 0, ErrLedgerUnavailable
	}
	if err := invalidRows.Close(); err != nil {
		return 0, 0, ErrLedgerUnavailable
	}
	var orphaned int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM history_events AS history
		LEFT JOIN source_scope_proof_receipts AS proof ON proof.history_sequence=history.sequence
		LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.history_sequence=history.sequence
		WHERE (history.event_kind='source.scope.proof.recorded' AND proof.proof_receipt_id IS NULL)
		OR (history.event_kind='source.scope.proof.invalidated' AND invalidation.invalidation_id IS NULL)`).Scan(&orphaned); err != nil {
		return 0, 0, ErrLedgerUnavailable
	}
	if orphaned != 0 {
		return 0, 0, ErrExecutionReceiptIntegrity
	}
	return proofCount, invalidationCount, nil
}

// InvalidateSourceScopeProof appends a durable invalidation and revokes any
// exact draft approval made stale by the now-unscoped frontier. Replays are
// idempotent; failed persistence leaves the caller's scope-dependent action
// blocked.
func (l *Ledger) InvalidateSourceScopeProof(ctx context.Context, receiptID, reason string, invalidatedAt time.Time) error {
	if l == nil || l.db == nil || l.lock == nil || strings.TrimSpace(receiptID) == "" {
		return ErrLedgerUnavailable
	}
	if _, ok := sourceScopeProofInvalidationReasons[reason]; !ok {
		return ErrInvalidSourceScopeProof
	}
	if invalidatedAt.IsZero() {
		invalidatedAt = time.Now().UTC()
	}
	invalidatedAt = invalidatedAt.UTC()
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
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
	var existing string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(invalidation.invalidation_id, '')
		FROM source_scope_proof_receipts AS receipt
		LEFT JOIN source_scope_proof_invalidations AS invalidation ON invalidation.proof_receipt_id=receipt.proof_receipt_id
		WHERE receipt.proof_receipt_id=?`, receiptID).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSourceScopeProofNotFound
	}
	if err != nil {
		return ErrLedgerUnavailable
	}
	if existing != "" {
		return tx.Commit()
	}
	invalidationID, err := newExecutionID("ssi")
	if err != nil {
		return ErrLedgerUnavailable
	}
	material := sourceScopeProofInvalidationMaterial{
		Domain: "bhg.execution.source-scope-proof-invalidation", Version: 1,
		Invalidation: invalidationID, ReceiptID: receiptID, Reason: reason, Invalidated: invalidatedAt,
	}
	digest, err := digestJSON(material)
	if err != nil {
		return ErrLedgerUnavailable
	}
	sequence, err := appendLedgerHistory(ctx, tx, "source.scope.proof.invalidated", invalidationID, digest, invalidatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return ErrLedgerUnavailable
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO source_scope_proof_invalidations(
		invalidation_id, proof_receipt_id, reason, invalidated_at, evidence_sha256, history_sequence
	) VALUES (?, ?, ?, ?, ?, ?)`, invalidationID, receiptID, reason, invalidatedAt.Format(time.RFC3339Nano), digest, sequence); err != nil {
		return ErrLedgerUnavailable
	}
	if err := invalidateStaleApprovedDraftsTx(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return ErrLedgerUnavailable
	}
	return nil
}

var (
	ErrInvalidSourceScopeProof  = errors.New("invalid source scope proof")
	ErrSourceScopeProofNotFound = errors.New("source scope proof receipt was not found")
)
