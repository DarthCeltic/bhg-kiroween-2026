package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"time"
)

var (
	ErrPayPalInvoiceReadCheckNotFound        = errors.New("no PayPal Sandbox invoice-read endpoint check exists for the current app credentials")
	ErrPayPalFirstPartyReadBindingIncomplete = errors.New("PayPal first-party seller/app read evidence is incomplete")
	payPalInvoiceReadCheckIDPattern          = regexp.MustCompile(`^pir_[a-f0-9]{32}$`)
)

// PayPalSandboxInvoiceReadCheckStatus contains only a bounded result from a
// synthetic-number search. It never returns invoice details or credentials.
type PayPalSandboxInvoiceReadCheckStatus struct {
	CheckID                     string    `json:"check_id"`
	CheckedAt                   time.Time `json:"checked_at"`
	EndpointAccessible          bool      `json:"endpoint_accessible"`
	ProbeMatchedExistingInvoice bool      `json:"probe_matched_existing_invoice"`
	EvidenceSHA256              string    `json:"evidence_sha256"`
	credentialFingerprintSHA256 string
	probeNumberSHA256           string
}

// CheckInvoiceReadEndpoint performs one owner-triggered read-only search using
// a randomly generated synthetic invoice number and retains a redacted receipt.
func (checker PayPalSandboxScopeChecker) CheckInvoiceReadEndpoint(ctx context.Context) (PayPalSandboxInvoiceReadCheckStatus, error) {
	if checker.Ledger == nil {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrLedgerUnavailable
	}
	quarantined, err := checker.Ledger.RestoreQuarantined(ctx)
	if err != nil {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrLedgerUnavailable
	}
	if quarantined {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrLedgerQuarantined
	}
	client, err := checker.client(ctx)
	if err != nil {
		return PayPalSandboxInvoiceReadCheckStatus{}, err
	}
	defer client.clearTransientState()
	credentialFingerprint := client.credentialFingerprintValue()
	scope, err := checker.Ledger.latestPayPalSandboxScopeCheck(ctx, credentialFingerprint)
	if err != nil {
		return PayPalSandboxInvoiceReadCheckStatus{}, err
	}
	if !scope.InvoiceRead {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrPayPalPermissionMissing
	}
	// This legacy route probes a random synthetic invoice number. It cannot
	// produce the exact owner-selected GET receipt required by the first-party
	// seller/app assessment, so keep it blocked until that full history-bound
	// evidence set already exists. The dedicated exact-ID GET flow must have a
	// separate preflight and receipt producer.
	readiness := checker.Ledger.readCurrentPayPalConnectedAccountPermissionForCredential(ctx,
		credentialFingerprint, FreshnessPolicy{
			ID: FreshnessPolicyID, IdentityMaxAge: 10 * time.Minute,
			ScopeMaxAge: 10 * time.Minute, PermissionMaxAge: 10 * time.Minute,
		}, time.Now().UTC())
	if readiness.FirstPartyReadBinding == nil || !readiness.FirstPartyReadBinding.ReadEvidenceSufficient {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrPayPalFirstPartyReadBindingIncomplete
	}
	return checker.checkAndRecordInvoiceReadEndpoint(ctx, client)
}

// LatestInvoiceReadEndpoint returns the newest local receipt for the currently
// configured Sandbox app credentials without making a provider request.
func (checker PayPalSandboxScopeChecker) LatestInvoiceReadEndpoint(ctx context.Context) (PayPalSandboxInvoiceReadCheckStatus, error) {
	if checker.Ledger == nil {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrLedgerUnavailable
	}
	client, err := checker.client(ctx)
	if err != nil {
		return PayPalSandboxInvoiceReadCheckStatus{}, err
	}
	defer client.clearTransientState()
	return checker.Ledger.latestPayPalSandboxInvoiceReadCheck(ctx, client.credentialFingerprintValue())
}

// checkAndRecordInvoiceReadEndpoint is the low-level transport and receipt
// helper. Owner-triggered callers must first pass the current first-party
// seller/app evidence preflight in CheckInvoiceReadEndpoint.
func (checker PayPalSandboxScopeChecker) checkAndRecordInvoiceReadEndpoint(ctx context.Context, client *paypalClient) (PayPalSandboxInvoiceReadCheckStatus, error) {
	if checker.Ledger == nil || client == nil {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrLedgerUnavailable
	}
	checkID, err := newExecutionID("pir")
	if err != nil {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrPayPalUnavailable
	}
	invoiceNumber := "BHGQ-" + checkID[len("pir_"):len("pir_")+20]
	probeDigest := sha256.Sum256([]byte(invoiceNumber))
	status := PayPalSandboxInvoiceReadCheckStatus{
		CheckID:                     checkID,
		credentialFingerprintSHA256: client.credentialFingerprintValue(),
		probeNumberSHA256:           hex.EncodeToString(probeDigest[:]),
	}
	status.EndpointAccessible, status.ProbeMatchedExistingInvoice, err = client.probeInvoiceReadEndpoint(ctx, invoiceNumber)
	if err != nil {
		return PayPalSandboxInvoiceReadCheckStatus{}, err
	}
	status.CheckedAt = time.Now().UTC()
	status.EvidenceSHA256 = payPalInvoiceReadCheckEvidenceDigest(status)
	if err := checker.Ledger.recordPayPalSandboxInvoiceReadCheck(ctx, status); err != nil {
		return PayPalSandboxInvoiceReadCheckStatus{}, err
	}
	return status, nil
}

func payPalInvoiceReadCheckEvidenceDigest(status PayPalSandboxInvoiceReadCheckStatus) string {
	canonical := fmt.Sprintf("bhg/paypal-sandbox-invoice-read-check/v1\n%s\n%s\n%s\n%s\n%t\n%t\n%s",
		status.CheckID,
		status.credentialFingerprintSHA256,
		"sandbox",
		status.probeNumberSHA256,
		status.EndpointAccessible,
		status.ProbeMatchedExistingInvoice,
		status.CheckedAt.UTC().Format(time.RFC3339Nano),
	)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func (l *Ledger) recordPayPalSandboxInvoiceReadCheck(ctx context.Context, status PayPalSandboxInvoiceReadCheckStatus) error {
	if l == nil || l.db == nil || l.lock == nil {
		return ErrLedgerUnavailable
	}
	if !payPalInvoiceReadCheckIDPattern.MatchString(status.CheckID) || !isSHA256(status.credentialFingerprintSHA256) ||
		!isSHA256(status.probeNumberSHA256) || status.CheckedAt.IsZero() ||
		status.ProbeMatchedExistingInvoice && !status.EndpointAccessible ||
		status.EvidenceSHA256 != payPalInvoiceReadCheckEvidenceDigest(status) {
		return ErrPayPalUnavailable
	}
	quarantined, err := l.RestoreQuarantined(ctx)
	if err != nil {
		return fmt.Errorf("check execution ledger quarantine: %w", ErrLedgerUnavailable)
	}
	if quarantined {
		return ErrLedgerQuarantined
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin PayPal invoice-read receipt: %w", ErrLedgerUnavailable)
	}
	defer func() { _ = tx.Rollback() }()
	checkedAt := status.CheckedAt.UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(ctx, `INSERT INTO paypal_invoice_read_checks(
		check_id, environment, credential_fingerprint_sha256, probe_number_sha256,
		endpoint_accessible, probe_matched_existing_invoice, evidence_sha256, checked_at
	) VALUES (?, 'sandbox', ?, ?, ?, ?, ?, ?)`, status.CheckID, status.credentialFingerprintSHA256,
		status.probeNumberSHA256, boolAsSQLiteInt(status.EndpointAccessible), boolAsSQLiteInt(status.ProbeMatchedExistingInvoice),
		status.EvidenceSHA256, checkedAt)
	if err != nil {
		return fmt.Errorf("store PayPal invoice-read receipt: %w", ErrLedgerUnavailable)
	}
	if _, err := appendLedgerHistory(ctx, tx, "paypal.invoice_read_check_recorded", status.CheckID, status.EvidenceSHA256, checkedAt); err != nil {
		return fmt.Errorf("append PayPal invoice-read receipt history: %w", ErrLedgerUnavailable)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit PayPal invoice-read receipt: %w", ErrLedgerUnavailable)
	}
	return nil
}

func (l *Ledger) latestPayPalSandboxInvoiceReadCheck(ctx context.Context, credentialFingerprint string) (PayPalSandboxInvoiceReadCheckStatus, error) {
	if l == nil || l.db == nil || l.lock == nil || !isSHA256(credentialFingerprint) {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrLedgerUnavailable
	}
	quarantined, err := l.RestoreQuarantined(ctx)
	if err != nil {
		return PayPalSandboxInvoiceReadCheckStatus{}, fmt.Errorf("check execution ledger quarantine: %w", ErrLedgerUnavailable)
	}
	if quarantined {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrLedgerQuarantined
	}
	var status PayPalSandboxInvoiceReadCheckStatus
	var endpointAccessible, probeMatched int
	var checkedAt string
	if err := l.db.QueryRowContext(ctx, `SELECT check_id, probe_number_sha256, endpoint_accessible,
		probe_matched_existing_invoice, evidence_sha256, checked_at
		FROM paypal_invoice_read_checks WHERE environment='sandbox' AND credential_fingerprint_sha256=?
		ORDER BY checked_at DESC, check_id DESC LIMIT 1`, credentialFingerprint).Scan(
		&status.CheckID, &status.probeNumberSHA256, &endpointAccessible, &probeMatched, &status.EvidenceSHA256, &checkedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PayPalSandboxInvoiceReadCheckStatus{}, ErrPayPalInvoiceReadCheckNotFound
		}
		return PayPalSandboxInvoiceReadCheckStatus{}, fmt.Errorf("read latest PayPal invoice-read receipt: %w", err)
	}
	status.CheckedAt, err = time.Parse(time.RFC3339Nano, checkedAt)
	if err != nil || (endpointAccessible != 0 && endpointAccessible != 1) || (probeMatched != 0 && probeMatched != 1) ||
		!payPalInvoiceReadCheckIDPattern.MatchString(status.CheckID) || !isSHA256(status.probeNumberSHA256) {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrLedgerUnavailable
	}
	status.EndpointAccessible = endpointAccessible == 1
	status.ProbeMatchedExistingInvoice = probeMatched == 1
	status.credentialFingerprintSHA256 = credentialFingerprint
	if status.ProbeMatchedExistingInvoice && !status.EndpointAccessible || status.EvidenceSHA256 != payPalInvoiceReadCheckEvidenceDigest(status) {
		return PayPalSandboxInvoiceReadCheckStatus{}, ErrLedgerUnavailable
	}
	return status, nil
}
