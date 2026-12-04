package execution

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

func (l *Ledger) recordPayPalSandboxAccountIdentity(ctx context.Context, status PayPalSandboxAccountIdentityStatus, credentialFingerprint string) error {
	if l == nil || l.db == nil || l.lock == nil {
		return ErrLedgerUnavailable
	}
	if !payPalIdentityCheckIDPattern.MatchString(status.CheckID) || !isSHA256(credentialFingerprint) ||
		!isSHA256(status.accountFingerprintSHA256) || !validPayPalAccountType(status.AccountType) || status.CheckedAt.IsZero() ||
		status.AccountReference != payPalAccountReference(status.accountFingerprintSHA256) ||
		status.EvidenceSHA256 != payPalIdentityEvidenceDigest(status, credentialFingerprint) {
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
		return fmt.Errorf("begin PayPal identity receipt: %v: %w", err, ErrLedgerUnavailable)
	}
	defer func() { _ = tx.Rollback() }()
	checkedAt := status.CheckedAt.UTC().Format("2006-01-02T15:04:05.000000000Z")
	_, err = tx.ExecContext(ctx, `INSERT INTO paypal_account_identity_checks(
		check_id, environment, credential_fingerprint_sha256, account_fingerprint_sha256,
		account_type, verified_account, evidence_sha256, checked_at
	) VALUES (?, 'sandbox', ?, ?, ?, ?, ?, ?)`, status.CheckID, credentialFingerprint,
		status.accountFingerprintSHA256, status.AccountType, boolAsSQLiteInt(status.VerifiedAccount), status.EvidenceSHA256, checkedAt)
	if err != nil {
		return fmt.Errorf("store PayPal identity receipt: %v: %w", err, ErrLedgerUnavailable)
	}
	if _, err := appendLedgerHistory(ctx, tx, "paypal.account_identity_checked", status.CheckID, status.EvidenceSHA256, checkedAt); err != nil {
		return fmt.Errorf("append PayPal identity receipt history: %v: %w", err, ErrLedgerUnavailable)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit PayPal identity receipt: %v: %w", err, ErrLedgerUnavailable)
	}
	return nil
}

func (l *Ledger) latestPayPalSandboxAccountIdentity(ctx context.Context, credentialFingerprint string) (PayPalSandboxAccountIdentityStatus, error) {
	if l == nil || l.db == nil || l.lock == nil || !isSHA256(credentialFingerprint) {
		return PayPalSandboxAccountIdentityStatus{}, ErrLedgerUnavailable
	}
	quarantined, err := l.RestoreQuarantined(ctx)
	if err != nil {
		return PayPalSandboxAccountIdentityStatus{}, fmt.Errorf("check execution ledger quarantine: %w", err)
	}
	if quarantined {
		return PayPalSandboxAccountIdentityStatus{}, ErrLedgerQuarantined
	}
	var status PayPalSandboxAccountIdentityStatus
	var verified int
	var checkedAt string
	if err := l.db.QueryRowContext(ctx, `SELECT check_id, account_fingerprint_sha256, account_type,
		verified_account, evidence_sha256, checked_at FROM paypal_account_identity_checks
		WHERE environment='sandbox' AND credential_fingerprint_sha256=?
		ORDER BY checked_at DESC, check_id DESC LIMIT 1`, credentialFingerprint).Scan(
		&status.CheckID, &status.accountFingerprintSHA256, &status.AccountType, &verified, &status.EvidenceSHA256, &checkedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PayPalSandboxAccountIdentityStatus{}, ErrPayPalAccountIdentityNotFound
		}
		return PayPalSandboxAccountIdentityStatus{}, fmt.Errorf("read latest PayPal identity receipt: %w", err)
	}
	status.CheckedAt, err = time.Parse(time.RFC3339Nano, checkedAt)
	if err != nil || (verified != 0 && verified != 1) || !payPalIdentityCheckIDPattern.MatchString(status.CheckID) ||
		!isSHA256(status.accountFingerprintSHA256) || !validPayPalAccountType(status.AccountType) {
		return PayPalSandboxAccountIdentityStatus{}, ErrLedgerUnavailable
	}
	status.VerifiedAccount = verified == 1
	status.AccountReference = payPalAccountReference(status.accountFingerprintSHA256)
	if status.EvidenceSHA256 != payPalIdentityEvidenceDigest(status, credentialFingerprint) {
		return PayPalSandboxAccountIdentityStatus{}, ErrLedgerUnavailable
	}
	return status, nil
}
