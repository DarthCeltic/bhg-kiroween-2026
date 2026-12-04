package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var payPalScopeCheckIDPattern = regexp.MustCompile(`^psc_[a-f0-9]{32}$`)

// PayPalSandboxScopeStatus contains only the permission facts needed by the
// workbench. It never includes credentials, tokens, raw OAuth scopes, or the
// client credential fingerprint stored with the local receipt.
type PayPalSandboxScopeStatus struct {
	CheckID        string    `json:"check_id"`
	CheckedAt      time.Time `json:"checked_at"`
	InvoiceRead    bool      `json:"invoice_read"`
	InvoiceManage  bool      `json:"invoice_manage"`
	EvidenceSHA256 string    `json:"evidence_sha256"`

	credentialFingerprintSHA256 string
}

// PayPalSandboxScopeChecker checks app permissions by requesting a short-lived
// token from PayPal Sandbox. It records an immutable local observation and
// does not call an invoice endpoint. App scopes do not prove merchant identity.
type PayPalSandboxScopeChecker struct {
	Ledger             *Ledger
	OwnerID            string
	CredentialProvider PayPalSandboxCredentialProvider
	RedirectURI        string
}

func (checker PayPalSandboxScopeChecker) Check(ctx context.Context) (PayPalSandboxScopeStatus, error) {
	if checker.Ledger == nil {
		return PayPalSandboxScopeStatus{}, ErrLedgerUnavailable
	}
	quarantined, err := checker.Ledger.RestoreQuarantined(ctx)
	if err != nil {
		return PayPalSandboxScopeStatus{}, ErrLedgerUnavailable
	}
	if quarantined {
		return PayPalSandboxScopeStatus{}, ErrLedgerQuarantined
	}
	client, err := checker.client(ctx)
	if err != nil {
		return PayPalSandboxScopeStatus{}, err
	}
	defer client.clearTransientState()
	return checker.checkAndRecord(ctx, client)
}

func (checker PayPalSandboxScopeChecker) checkAndRecord(ctx context.Context, client *paypalClient) (PayPalSandboxScopeStatus, error) {
	defer client.clearTransientState()
	status, err := checkPayPalSandboxScopes(ctx, client)
	if err != nil {
		return PayPalSandboxScopeStatus{}, err
	}
	status.credentialFingerprintSHA256 = client.credentialFingerprintValue()
	status.EvidenceSHA256 = payPalScopeEvidenceDigest(status, status.credentialFingerprintSHA256)
	if err := checker.Ledger.recordPayPalSandboxScopeCheck(ctx, status); err != nil {
		return PayPalSandboxScopeStatus{}, err
	}
	return status, nil
}

// Latest returns the newest scope observation for the currently configured
// Sandbox app credentials without making a provider request.
func (checker PayPalSandboxScopeChecker) Latest(ctx context.Context) (PayPalSandboxScopeStatus, error) {
	if checker.Ledger == nil {
		return PayPalSandboxScopeStatus{}, ErrLedgerUnavailable
	}
	client, err := checker.client(ctx)
	if err != nil {
		return PayPalSandboxScopeStatus{}, err
	}
	defer client.clearTransientState()
	fingerprint := client.credentialFingerprintValue()
	return checker.Ledger.latestPayPalSandboxScopeCheck(ctx, fingerprint)
}

func (checker PayPalSandboxScopeChecker) client(ctx context.Context) (*paypalClient, error) {
	if checker.CredentialProvider == nil {
		return newPayPalSandboxFromEnvironment()
	}
	if checker.RedirectURI != "" {
		client, _, err := newPayPalSandboxFromCredentialProviderAt(ctx, checker.OwnerID, checker.CredentialProvider, checker.RedirectURI)
		return client, err
	}
	client, _, err := newPayPalSandboxFromCredentialProvider(ctx, checker.OwnerID, checker.CredentialProvider)
	return client, err
}

func checkPayPalSandboxScopes(ctx context.Context, client *paypalClient) (PayPalSandboxScopeStatus, error) {
	_, scopes, err := client.bearerTokenWithScope(ctx)
	if err != nil {
		return PayPalSandboxScopeStatus{}, err
	}
	checkID, err := newExecutionID("psc")
	if err != nil {
		return PayPalSandboxScopeStatus{}, ErrPayPalUnavailable
	}
	return PayPalSandboxScopeStatus{
		CheckID:       checkID,
		CheckedAt:     time.Now().UTC(),
		InvoiceRead:   hasPayPalScope(scopes, paypalInvoiceRead),
		InvoiceManage: hasPayPalScope(scopes, paypalInvoiceReadWrite),
	}, nil
}

func paypalCredentialFingerprint(clientID string) string {
	digest := sha256.Sum256([]byte("bhg/paypal-sandbox-client-id/v1\n" + strings.TrimSpace(clientID)))
	return hex.EncodeToString(digest[:])
}

func payPalScopeEvidenceDigest(status PayPalSandboxScopeStatus, credentialFingerprint string) string {
	canonical := fmt.Sprintf("bhg/paypal-sandbox-scope-check/v1\n%s\n%s\n%s\n%t\n%t\n%s",
		status.CheckID,
		credentialFingerprint,
		"sandbox",
		status.InvoiceRead,
		status.InvoiceManage,
		status.CheckedAt.UTC().Format(time.RFC3339Nano),
	)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func (l *Ledger) recordPayPalSandboxScopeCheck(ctx context.Context, status PayPalSandboxScopeStatus) error {
	if l == nil || l.db == nil || l.lock == nil {
		return ErrLedgerUnavailable
	}
	if !payPalScopeCheckIDPattern.MatchString(status.CheckID) || !isSHA256(status.credentialFingerprintSHA256) ||
		status.CheckedAt.IsZero() || status.EvidenceSHA256 != payPalScopeEvidenceDigest(status, status.credentialFingerprintSHA256) {
		return ErrPayPalUnavailable
	}
	quarantined, err := l.RestoreQuarantined(ctx)
	if err != nil {
		return fmt.Errorf("check execution ledger quarantine: %v: %w", err, ErrLedgerUnavailable)
	}
	if quarantined {
		return ErrLedgerQuarantined
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin PayPal scope receipt: %v: %w", err, ErrLedgerUnavailable)
	}
	defer func() { _ = tx.Rollback() }()
	checkedAt := status.CheckedAt.UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(ctx, `INSERT INTO paypal_scope_checks(
		check_id, environment, credential_fingerprint_sha256, invoice_read, invoice_manage, evidence_sha256, checked_at
	) VALUES (?, 'sandbox', ?, ?, ?, ?, ?)`, status.CheckID, status.credentialFingerprintSHA256,
		boolAsSQLiteInt(status.InvoiceRead), boolAsSQLiteInt(status.InvoiceManage), status.EvidenceSHA256, checkedAt)
	if err != nil {
		return fmt.Errorf("store PayPal scope receipt: %v: %w", err, ErrLedgerUnavailable)
	}
	if _, err := appendLedgerHistory(ctx, tx, "paypal.scope_check_recorded", status.CheckID, status.EvidenceSHA256, checkedAt); err != nil {
		return fmt.Errorf("append PayPal scope receipt history: %v: %w", err, ErrLedgerUnavailable)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit PayPal scope receipt: %v: %w", err, ErrLedgerUnavailable)
	}
	return nil
}

func (l *Ledger) latestPayPalSandboxScopeCheck(ctx context.Context, credentialFingerprint string) (PayPalSandboxScopeStatus, error) {
	if l == nil || l.db == nil || l.lock == nil {
		return PayPalSandboxScopeStatus{}, ErrLedgerUnavailable
	}
	if !isSHA256(credentialFingerprint) {
		return PayPalSandboxScopeStatus{}, ErrLedgerUnavailable
	}
	quarantined, err := l.RestoreQuarantined(ctx)
	if err != nil {
		return PayPalSandboxScopeStatus{}, fmt.Errorf("check execution ledger quarantine: %w", err)
	}
	if quarantined {
		return PayPalSandboxScopeStatus{}, ErrLedgerQuarantined
	}
	var status PayPalSandboxScopeStatus
	var invoiceRead, invoiceManage int
	var checkedAt string
	if err := l.db.QueryRowContext(ctx, `SELECT check_id, invoice_read, invoice_manage, evidence_sha256, checked_at
		FROM paypal_scope_checks WHERE environment='sandbox' AND credential_fingerprint_sha256=?
		ORDER BY checked_at DESC, check_id DESC LIMIT 1`, credentialFingerprint).Scan(
		&status.CheckID, &invoiceRead, &invoiceManage, &status.EvidenceSHA256, &checkedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PayPalSandboxScopeStatus{}, ErrPayPalScopeCheckNotFound
		}
		return PayPalSandboxScopeStatus{}, fmt.Errorf("read latest PayPal scope receipt: %w", err)
	}
	status.CheckedAt, err = time.Parse(time.RFC3339Nano, checkedAt)
	if err != nil || (invoiceRead != 0 && invoiceRead != 1) || (invoiceManage != 0 && invoiceManage != 1) {
		return PayPalSandboxScopeStatus{}, ErrLedgerUnavailable
	}
	status.InvoiceRead = invoiceRead == 1
	status.InvoiceManage = invoiceManage == 1
	status.credentialFingerprintSHA256 = credentialFingerprint
	if !payPalScopeCheckIDPattern.MatchString(status.CheckID) || status.EvidenceSHA256 != payPalScopeEvidenceDigest(status, credentialFingerprint) {
		return PayPalSandboxScopeStatus{}, ErrLedgerUnavailable
	}
	return status, nil
}

func isSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && strings.ToLower(value) == value
}

func boolAsSQLiteInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
