package execution

import (
	"context"
	"errors"
)

func payPalOperationAccountIdentity(accountFingerprint string) string {
	if !isSHA256(accountFingerprint) {
		return ""
	}
	return "paypal-sandbox:" + accountFingerprint
}

// ReconcileUnknownPayPalDraft performs an owner-triggered, read-only search
// and exact readback for one already-recorded unknown Sandbox draft operation.
// It never retries invoice creation or sends, records, or deletes an invoice.
func (linker *PayPalSandboxIdentityLinker) ReconcileUnknownPayPalDraft(ctx context.Context, operationID string) (PayPalDraftReconciliationStatus, error) {
	if linker == nil || linker.Ledger == nil {
		return "", ErrLedgerUnavailable
	}
	quarantined, err := linker.Ledger.RestoreQuarantined(ctx)
	if err != nil {
		return "", ErrLedgerUnavailable
	}
	if quarantined {
		return "", ErrLedgerQuarantined
	}
	client, _, err := linker.clientForOwner(ctx)
	if err != nil {
		return "", err
	}
	defer client.clearTransientState()
	credentialFingerprint := client.credentialFingerprintValue()
	identity, err := linker.Ledger.latestPayPalSandboxAccountIdentity(ctx, credentialFingerprint)
	if err != nil {
		return "", err
	}
	if !isSHA256(identity.accountFingerprintSHA256) {
		return "", ErrPayPalAccountIdentityNotFound
	}
	scope, err := linker.Ledger.latestPayPalSandboxScopeCheck(ctx, credentialFingerprint)
	if err != nil {
		return "", err
	}
	if !scope.InvoiceRead {
		return "", ErrPayPalPermissionMissing
	}
	accountIdentity := payPalOperationAccountIdentity(identity.accountFingerprintSHA256)
	if accountIdentity == "" {
		return "", ErrPayPalAccountIdentityNotFound
	}
	_, err = linker.Ledger.reconcileUnknownOperation(ctx, client, operationID, accountIdentity)
	switch {
	case err == nil:
		return PayPalDraftReconciliationVerified, nil
	case errors.Is(err, ErrPayPalOutcomeUnknown):
		return PayPalDraftReconciliationUnknown, nil
	case errors.Is(err, ErrPayPalReconciliationReview), errors.Is(err, ErrPayPalReadbackMismatch):
		return PayPalDraftReconciliationReviewNeeded, nil
	default:
		return "", err
	}
}
