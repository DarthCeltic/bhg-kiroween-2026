package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"
)

type draftReconciliationClient interface {
	searchInvoices(context.Context, paypalInvoiceSearchCriteria) (paypalInvoiceSearchResponse, error)
	showInvoice(context.Context, string) (paypalInvoice, error)
}

// PayPalDraftReconciliationStatus is the safe, user-facing outcome of a
// read-only reconciliation attempt. It never contains provider response data.
type PayPalDraftReconciliationStatus string

const (
	PayPalDraftReconciliationVerified     PayPalDraftReconciliationStatus = "verified"
	PayPalDraftReconciliationUnknown      PayPalDraftReconciliationStatus = "unknown"
	PayPalDraftReconciliationReviewNeeded PayPalDraftReconciliationStatus = "review_required"
)

// reconcileUnknownOperation resolves one operation to its sole current
// unknown attempt before calling the read-only PayPal search/read path.
func (l *Ledger) reconcileUnknownOperation(ctx context.Context, client draftReconciliationClient, operationID, accountIdentity string) (paypalInvoice, error) {
	if l == nil || l.db == nil || client == nil || !operationIDPattern.MatchString(operationID) || accountIdentity == "" {
		return paypalInvoice{}, ErrDraftNotReady
	}
	quarantined, err := l.RestoreQuarantined(ctx)
	if err != nil {
		return paypalInvoice{}, ErrLedgerUnavailable
	}
	if quarantined {
		return paypalInvoice{}, ErrLedgerQuarantined
	}
	rows, err := l.db.QueryContext(ctx, `
		SELECT attempt.attempt_id
		FROM execution_attempts AS attempt
		JOIN operations AS operation ON operation.operation_id = attempt.operation_id
		WHERE operation.operation_id = ?
		  AND operation.operation_type = 'invoice.draft.create'
		  AND operation.environment = 'sandbox'
		  AND operation.execution_status = 'unknown'
		  AND attempt.status = 'unknown'
		  AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='operation' AND entity_id=operation.operation_id)
		  AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='attempt' AND entity_id=attempt.attempt_id)
		ORDER BY attempt.linearization_sequence DESC, attempt.attempt_id DESC
		LIMIT 2`, operationID)
	if err != nil {
		return paypalInvoice{}, fmt.Errorf("find current unknown PayPal draft attempt: %w", ErrLedgerUnavailable)
	}
	defer rows.Close()
	var attemptID string
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return paypalInvoice{}, fmt.Errorf("read current unknown PayPal draft attempt: %w", ErrLedgerUnavailable)
		}
		return paypalInvoice{}, ErrDraftNotReady
	}
	if err := rows.Scan(&attemptID); err != nil {
		return paypalInvoice{}, fmt.Errorf("scan current unknown PayPal draft attempt: %w", ErrLedgerUnavailable)
	}
	if rows.Next() {
		return paypalInvoice{}, ErrDraftNotReady
	}
	if err := rows.Err(); err != nil {
		return paypalInvoice{}, fmt.Errorf("read current unknown PayPal draft attempt: %w", ErrLedgerUnavailable)
	}
	return l.reconcileUnknownDraft(ctx, client, attemptID, accountIdentity)
}

// reconcileUnknownDraft uses only PayPal's read-only search and show endpoints.
// It never repeats the draft-create POST.
func (l *Ledger) reconcileUnknownDraft(ctx context.Context, client draftReconciliationClient, attemptID, accountIdentity string) (paypalInvoice, error) {
	if l == nil || l.db == nil || client == nil || attemptID == "" || accountIdentity == "" {
		return paypalInvoice{}, ErrDraftNotReady
	}
	var dispatch frozenDraftDispatch
	var payload []byte
	var payloadSHA, storedAccount, attemptStatus, operationStatus, currencyCode string
	var currencyExponent int
	var totalMinor int64
	err := l.db.QueryRowContext(ctx, `
		SELECT attempt.operation_id, attempt.provider_request_id, attempt.invoice_number,
		       attempt.payload_sha256, attempt.decision_id, attempt.attempt_id,
		       operation.canonical_payload, operation.account_identity,
		       attempt.status, operation.execution_status, operation.currency_code,
		       operation.currency_exponent, operation.total_minor
		FROM execution_attempts AS attempt
		JOIN operations AS operation ON operation.operation_id = attempt.operation_id
		WHERE attempt.attempt_id = ?`, attemptID).Scan(
		&dispatch.OperationID, &dispatch.ProviderRequestID, &dispatch.InvoiceNumber,
		&payloadSHA, &dispatch.DecisionID, &dispatch.AttemptID, &payload,
		&storedAccount, &attemptStatus, &operationStatus, &currencyCode,
		&currencyExponent, &totalMinor,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return paypalInvoice{}, ErrDraftNotReady
	}
	if err != nil || attemptStatus != "unknown" || operationStatus != "unknown" || storedAccount != accountIdentity {
		return paypalInvoice{}, ErrDraftNotReady
	}
	dispatch.Payload = append([]byte(nil), payload...)
	dispatch.PayloadSHA256 = payloadSHA
	payloadDigest := sha256.Sum256(payload)
	if !operationIDPattern.MatchString(dispatch.OperationID) || dispatch.ProviderRequestID != dispatch.OperationID ||
		dispatch.AttemptID != attemptID || dispatch.InvoiceNumber != "BHG"+"-"+dispatch.OperationID[len("op_"):][:20] ||
		hex.EncodeToString(payloadDigest[:]) != payloadSHA || currencyExponent < 0 || currencyExponent > 3 || totalMinor <= 0 {
		return paypalInvoice{}, ErrDraftNotReady
	}
	expected, err := decodePayPalDraftPayload(payload, currencyCode, dispatch.InvoiceNumber)
	if err != nil {
		return paypalInvoice{}, ErrDraftNotReady
	}
	derivedTotal, err := payPalPayloadTotalMinor(expected, uint(currencyExponent))
	if err != nil || derivedTotal != totalMinor {
		return paypalInvoice{}, ErrDraftNotReady
	}
	totalAmount, err := formatMinorUnits(totalMinor, uint(currencyExponent))
	if err != nil {
		return paypalInvoice{}, ErrDraftNotReady
	}
	verification, err := l.VerifyExecutionReceiptChain(ctx)
	if err != nil {
		return paypalInvoice{}, err
	}
	if !verification.Verified || verification.TerminalAttemptsWithoutReceipts != 0 {
		return paypalInvoice{}, ErrExecutionReceiptIntegrity
	}
	reconciliation, err := client.searchInvoices(ctx, paypalInvoiceSearchCriteria{
		InvoiceNumber:  dispatch.InvoiceNumber,
		RecipientEmail: expected.PrimaryRecipients[0].BillingInfo.EmailAddress,
		CurrencyCode:   currencyCode,
		TotalAmount:    totalAmount,
	})
	if err != nil {
		_ = l.recordSearchFailure(ctx, dispatch)
		return paypalInvoice{}, ErrPayPalOutcomeUnknown
	}
	state, providerID, providerStatus := classifyPayPalSearch(reconciliation, dispatch.InvoiceNumber)
	if err := l.recordSearchObservation(ctx, dispatch, reconciliation, state, providerID, providerStatus); err != nil {
		return paypalInvoice{}, ErrPayPalOutcomeUnknown
	}
	if state == "no_match" {
		return paypalInvoice{}, ErrPayPalOutcomeUnknown
	}
	if state != "single_match" {
		return paypalInvoice{}, ErrPayPalReconciliationReview
	}
	invoice, err := client.showInvoice(ctx, providerID)
	if err != nil {
		_ = l.finishAttemptFrom(ctx, dispatch, "observed", "unknown", "readback.unknown", "invoice search matched but readback could not be completed")
		return invoice, ErrPayPalOutcomeUnknown
	}
	if err := comparePayPalReadback(payload, providerID, invoice); err != nil {
		if recordErr := l.recordReadbackObservation(ctx, dispatch, invoice, "mismatch"); recordErr != nil {
			_ = l.finishAttemptFrom(ctx, dispatch, "observed", "unknown", "readback.unknown", "mismatched readback could not be durably recorded")
			return invoice, ErrPayPalOutcomeUnknown
		}
		return invoice, ErrPayPalReadbackMismatch
	}
	if err := l.recordReadbackObservation(ctx, dispatch, invoice, "verified"); err != nil {
		_ = l.finishAttemptFrom(ctx, dispatch, "observed", "unknown", "readback.unknown", "verified readback could not be durably recorded")
		return invoice, ErrPayPalOutcomeUnknown
	}
	return invoice, nil
}

func decodePayPalDraftPayload(payload []byte, currencyCode, invoiceNumber string) (paypalDraftPayload, error) {
	var expected paypalDraftPayload
	if err := json.Unmarshal(payload, &expected); err != nil || len(expected.PrimaryRecipients) != 1 || len(expected.Items) == 0 ||
		expected.Detail.CurrencyCode != currencyCode || expected.Detail.InvoiceNumber != invoiceNumber ||
		!validPayPalEmail(expected.PrimaryRecipients[0].BillingInfo.EmailAddress) {
		return paypalDraftPayload{}, ErrDraftNotReady
	}
	return expected, nil
}

func payPalPayloadTotalMinor(payload paypalDraftPayload, exponent uint) (int64, error) {
	var total int64
	for _, item := range payload.Items {
		unitMinor, err := parseFixedMinorUnits(item.UnitAmount.Value, exponent)
		if err != nil || item.UnitAmount.CurrencyCode != payload.Detail.CurrencyCode {
			return 0, ErrDraftNotReady
		}
		quantity, err := strconv.ParseInt(item.Quantity, 10, 64)
		if err != nil || quantity <= 0 || unitMinor > math.MaxInt64/quantity {
			return 0, ErrDraftNotReady
		}
		lineTotal := unitMinor * quantity
		if lineTotal > math.MaxInt64-total {
			return 0, ErrDraftNotReady
		}
		total += lineTotal
	}
	if total <= 0 {
		return 0, ErrDraftNotReady
	}
	return total, nil
}

func classifyPayPalSearch(response paypalInvoiceSearchResponse, invoiceNumber string) (state, providerID, providerStatus string) {
	if response.TotalItems == 0 && response.TotalPages == 0 && len(response.Items) == 0 {
		return "no_match", "", ""
	}
	if response.TotalItems > 1 || response.TotalPages > 1 || len(response.Items) > 1 {
		return "multiple_matches", "", ""
	}
	if response.TotalItems != 1 || response.TotalPages != 1 || len(response.Items) != 1 {
		return "invalid_match", "", ""
	}
	item := response.Items[0]
	if !providerIDPattern.MatchString(item.ID) || item.Detail.InvoiceNumber != invoiceNumber {
		return "invalid_match", "", ""
	}
	return "single_match", item.ID, item.Status
}

func (l *Ledger) recordSearchObservation(ctx context.Context, dispatch frozenDraftDispatch, response paypalInvoiceSearchResponse, state, providerID, providerStatus string) error {
	if state != "no_match" && state != "single_match" && state != "multiple_matches" && state != "invalid_match" {
		return ErrDraftNotReady
	}
	digestText := response.ResponseSHA256
	if digestText == "" {
		body, err := json.Marshal(response)
		if err != nil {
			return ErrPayPalOutcomeUnknown
		}
		digest := sha256.Sum256(body)
		digestText = hex.EncodeToString(digest[:])
	} else {
		digest, err := hex.DecodeString(digestText)
		if err != nil || len(digest) != sha256.Size || hex.EncodeToString(digest) != digestText {
			return ErrPayPalOutcomeUnknown
		}
	}
	observationID, err := newExecutionID("obs")
	if err != nil {
		return ErrPayPalOutcomeUnknown
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return ErrPayPalOutcomeUnknown
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_observations(
		observation_id, attempt_id, observation_kind, provider_invoice_id, provider_status, response_sha256, observed_at
	) VALUES (?, ?, 'search_result', ?, ?, ?, ?)`, observationID, dispatch.AttemptID, providerID, providerStatus, digestText, now); err != nil {
		return ErrPayPalOutcomeUnknown
	}
	if state == "single_match" {
		if err := updateAttemptAndOperationFrom(ctx, tx, dispatch, "unknown", "observed", now); err != nil {
			return ErrPayPalOutcomeUnknown
		}
	}
	if state == "multiple_matches" || state == "invalid_match" {
		if err := updateAttemptAndOperationFrom(ctx, tx, dispatch, "unknown", "mismatch", now); err != nil {
			return ErrPayPalOutcomeUnknown
		}
	}
	historySequence, err := appendLedgerHistory(ctx, tx, "provider.search_"+state, dispatch.AttemptID, digestText, now)
	if err != nil {
		return ErrPayPalOutcomeUnknown
	}
	if state == "multiple_matches" || state == "invalid_match" {
		if err := createExecutionReceipt(ctx, tx, dispatch, "mismatch", historySequence, now); err != nil {
			return ErrPayPalOutcomeUnknown
		}
	}
	if err := tx.Commit(); err != nil {
		return ErrPayPalOutcomeUnknown
	}
	return nil
}

func (l *Ledger) recordSearchFailure(ctx context.Context, dispatch frozenDraftDispatch) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	detail := sha256.Sum256([]byte("read-only invoice search unavailable"))
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := appendLedgerHistory(ctx, tx, "provider.search_unavailable", dispatch.AttemptID, hex.EncodeToString(detail[:]), now); err != nil {
		return err
	}
	return tx.Commit()
}
