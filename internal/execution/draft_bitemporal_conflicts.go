package execution

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
)

const (
	maxDraftConflictAssertionsPerPredicate = 4096
	maxDraftEvidenceReferences             = 32
)

type selectedDraftAssertion struct {
	assertionID string
	version     int
	projectID   string
	agreementID string
	predicate   string
}

// rejectBitemporalDraftConflicts checks each selected operation scope using
// the evidence package's valid-time/as-known-at evaluator. Only synthetic
// assertions with verified session-link receipts are considered.
func rejectBitemporalDraftConflicts(ctx context.Context, tx *sql.Tx, operationID, validDate string, asKnownAt time.Time) error {
	if tx == nil || operationID == "" || asKnownAt.IsZero() {
		return ErrDraftNotReady
	}
	parsedDate, err := time.Parse("2006-01-02", validDate)
	if err != nil || parsedDate.Format("2006-01-02") != validDate {
		return ErrDraftNotReady
	}
	asKnownAt = asKnownAt.UTC()

	selectedRows, err := tx.QueryContext(ctx, `SELECT assertion.assertion_id, assertion.version,
		assertion.project_id, assertion.agreement_id, assertion.predicate
		FROM operation_evidence AS operation_evidence
		JOIN assertions AS assertion ON assertion.assertion_id=operation_evidence.assertion_id
			AND assertion.version=operation_evidence.assertion_version
		JOIN synthetic_session_assertion_links AS link ON link.assertion_id=assertion.assertion_id
			AND link.assertion_version=assertion.version
		WHERE operation_evidence.operation_id=? ORDER BY assertion.assertion_id`, operationID)
	if err != nil {
		return fmt.Errorf("read exact operation evidence for bitemporal conflict check: %w", ErrLedgerUnavailable)
	}
	selected := make([]selectedDraftAssertion, 0, 32)
	for selectedRows.Next() {
		var item selectedDraftAssertion
		if err := selectedRows.Scan(&item.assertionID, &item.version, &item.projectID, &item.agreementID, &item.predicate); err != nil {
			_ = selectedRows.Close()
			return fmt.Errorf("read selected draft assertion: %w", ErrLedgerUnavailable)
		}
		if len(selected) == maxDraftEvidenceReferences {
			_ = selectedRows.Close()
			return ErrDraftNotReady
		}
		selected = append(selected, item)
	}
	if err := selectedRows.Err(); err != nil {
		_ = selectedRows.Close()
		return fmt.Errorf("iterate selected draft assertions: %w", ErrLedgerUnavailable)
	}
	if err := selectedRows.Close(); err != nil {
		return fmt.Errorf("close selected draft assertions: %w", ErrLedgerUnavailable)
	}
	if len(selected) == 0 {
		return ErrDraftNotReady
	}

	checkedScopes := make(map[string]struct{}, len(selected))
	for _, item := range selected {
		predicateKey := syntheticPredicateKey(item.predicate)
		if predicateKey == "" {
			return ErrDraftNotReady
		}
		scopeKey := item.projectID + "\x00" + item.agreementID + "\x00" + predicateKey
		if _, ok := checkedScopes[scopeKey]; ok {
			continue
		}
		checkedScopes[scopeKey] = struct{}{}

		assertionRows, err := tx.QueryContext(ctx, `SELECT assertion.assertion_id, assertion.project_id,
			assertion.agreement_id, assertion.predicate, assertion.value_text, assertion.version,
			assertion.valid_from, assertion.valid_until, COALESCE(assertion.supersedes_assertion_id, ''),
			assertion.owner_validation, assertion.evidence_span_id, assertion.source_id,
			assertion.source_sha256, assertion.recorded_at
			FROM assertions AS assertion
			JOIN synthetic_session_assertion_links AS link ON link.assertion_id=assertion.assertion_id
				AND link.assertion_version=assertion.version
			WHERE assertion.project_id=? AND assertion.agreement_id=? AND assertion.predicate_key=?
			ORDER BY assertion.recorded_at, assertion.assertion_id LIMIT ?`,
			item.projectID, item.agreementID, predicateKey, maxDraftConflictAssertionsPerPredicate+1)
		if err != nil {
			return fmt.Errorf("read linked assertions for exact draft scope: %w", ErrLedgerUnavailable)
		}
		assertions := make([]evidence.Assertion, 0, 16)
		for assertionRows.Next() {
			var assertion evidence.Assertion
			var recordedAt string
			if err := assertionRows.Scan(&assertion.ID, &assertion.ProjectID, &assertion.AgreementID,
				&assertion.Predicate, &assertion.Value, &assertion.Version, &assertion.ValidFrom,
				&assertion.ValidUntil, &assertion.SupersedesAssertion, &assertion.OwnerValidation,
				&assertion.EvidenceSpanID, &assertion.SourceID, &assertion.SourceSHA256, &recordedAt); err != nil {
				_ = assertionRows.Close()
				return fmt.Errorf("read linked assertion version: %w", ErrLedgerUnavailable)
			}
			assertion.RecordedAt, err = time.Parse(time.RFC3339Nano, recordedAt)
			if err != nil {
				_ = assertionRows.Close()
				return fmt.Errorf("parse linked assertion recorded time: %w", ErrExecutionReceiptIntegrity)
			}
			assertions = append(assertions, assertion)
		}
		if err := assertionRows.Err(); err != nil {
			_ = assertionRows.Close()
			return fmt.Errorf("iterate linked assertions: %w", ErrLedgerUnavailable)
		}
		if err := assertionRows.Close(); err != nil {
			return fmt.Errorf("close linked assertions: %w", ErrLedgerUnavailable)
		}
		if len(assertions) > maxDraftConflictAssertionsPerPredicate {
			return fmt.Errorf("linked assertion scope exceeded bounded conflict scan: %w", ErrDraftNotReady)
		}

		result, err := evidence.AssertionsAsKnownAt(assertions, nil, evidence.AssertionKnowledgeQuery{
			Scope:     evidence.AssertionScope{ProjectID: item.projectID, AgreementID: item.agreementID},
			Predicate: item.predicate, ValidDate: validDate, AsKnownAt: asKnownAt,
		})
		if err != nil {
			return fmt.Errorf("evaluate draft evidence at valid/as-known cutoffs: %w", ErrDraftNotReady)
		}
		if !result.Conflict {
			for _, selectedAssertion := range selected {
				if selectedAssertion.projectID != item.projectID || selectedAssertion.agreementID != item.agreementID ||
					!strings.EqualFold(syntheticPredicateKey(selectedAssertion.predicate), predicateKey) {
					continue
				}
				current := false
				for _, claim := range result.Assertions {
					if claim.ID == selectedAssertion.assertionID && claim.Version == selectedAssertion.version {
						current = true
						break
					}
				}
				if !current {
					return staleDraftEvidenceError("supersession")
				}
			}
			continue
		}
		claims := make([]DraftEvidenceConflictReference, 0, len(result.Assertions))
		for _, claim := range result.Assertions {
			claims = append(claims, DraftEvidenceConflictReference{
				AssertionID: claim.ID, Version: claim.Version, SourceID: claim.SourceID, SourceSHA256: claim.SourceSHA256,
			})
		}
		details := DraftEvidenceConflict{
			OperationID: operationID, ProjectID: item.projectID, AgreementID: item.agreementID,
			Predicate: item.predicate, ValidDate: validDate, AsKnownAt: result.AsKnownAt,
			Claims: claims,
		}
		return &draftEvidenceStaleError{reason: "bitemporal_conflict", conflict: &details}
	}
	return nil
}

// AssessPayPalDraftEvidenceAt performs a read-only conflict assessment for one
// persisted synthetic draft operation. The caller supplies both cutoffs
// explicitly; asKnownAt must come from a trusted server clock, never from
// request data used to authorize an action. An overlapping conflict returns a
// DraftEvidenceConflict that can be extracted with DraftEvidenceConflictFromError.
// The assessment does not approve, reserve, or dispatch the operation.
func (l *Ledger) AssessPayPalDraftEvidenceAt(ctx context.Context, operationID, validDate string, asKnownAt time.Time) error {
	if l == nil || l.db == nil || l.lock == nil || !operationIDPattern.MatchString(operationID) {
		return ErrLedgerUnavailable
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin read-only draft evidence assessment: %w", ErrLedgerUnavailable)
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureLedgerUsable(ctx, tx); err != nil {
		return err
	}
	if _, err := verifyExecutionReceiptChainTx(ctx, tx); err != nil {
		return fmt.Errorf("verify ledger and evidence receipts before conflict assessment: %w", ErrExecutionReceiptIntegrity)
	}
	operation, err := loadOperation(ctx, tx, operationID)
	if err != nil || operation.operationType != "invoice.draft.create" || operation.environment != "sandbox" {
		return ErrDraftNotReady
	}
	operationDate, ok := invoiceDateFromPayload(operation.payload)
	if !ok || operationDate != validDate {
		return ErrDraftNotReady
	}
	bindings, err := loadCurrentEvidence(ctx, tx, operationID)
	if err != nil || !evidenceCoversInvoiceDate(bindings, validDate) {
		return ErrDraftNotReady
	}
	if err := rejectBitemporalDraftConflicts(ctx, tx, operationID, validDate, asKnownAt); err != nil {
		return err
	}
	return nil
}
