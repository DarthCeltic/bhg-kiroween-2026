package execution

import (
	"context"
	"database/sql"
	"net/http"
	"time"
)

const payPalOperationProofEvidenceMaxAge = 10 * time.Minute

func (q *PayPalSandboxQualification) preflightOperationProof(ctx context.Context) (qualificationPreflight, error) {
	preflight, err := q.preflight(ctx)
	if err != nil {
		return preflight, err
	}
	if preflight.client == nil {
		return preflight, nil
	}

	// Local fake transports exercise the adapter contract only. Packaged
	// production clients must use current, owner-confirmed exact-ID read evidence.
	if preflight.client.testOnlyProviderTransport && q.allowExternalRequests {
		preflight.operationProofInvoiceReadID = preflight.read.CheckID
		preflight.readiness.Ready = len(preflight.readiness.Blockers) == 0
		return preflight, nil
	}

	owner, ownerErr := paypalOperationProofOwnerSessionFromContext(ctx)
	if ownerErr != nil || owner.session.OwnerID() != preflight.client.credentialOwnerID {
		preflight.readiness.Blockers = append(preflight.readiness.Blockers, "packaged_owner_session_required_for_operation_proof")
		preflight.readiness.Ready = false
		return preflight, nil
	}
	readReceipt, readErr := q.currentPayPalOperationProofReadReceipt(ctx, preflight)
	if readErr != nil || readReceipt == nil {
		preflight.readiness.Blockers = append(preflight.readiness.Blockers, "current_exact_invoice_read_receipt_missing_or_invalid")
		preflight.readiness.Ready = false
		return preflight, nil
	}

	preflight.operationProofInvoiceReadID = readReceipt.Reference.ReceiptID
	preflight.readiness.InvoiceReadCheckID = readReceipt.Reference.ReceiptID
	preflight.readiness.InvoiceReadAccessible = true
	preflight.readiness.InvoiceReadCollision = false
	preflight.readiness.Blockers = removePayPalOperationProofLegacyReadBlockers(preflight.readiness.Blockers)
	// Ordinary readiness keeps same-user process isolation unqualified. This
	// narrow action may proceed only because the current service-owned session
	// and verified broker peer were checked above, then are revalidated by the
	// per-request one-use capability. Neither this read receipt nor this path
	// upgrades the general isolation status or ordinary dispatch gates.
	preflight.readiness.Blockers = removePayPalOperationProofIsolationBlocker(preflight.readiness.Blockers)
	preflight.readiness.Ready = len(preflight.readiness.Blockers) == 0
	return preflight, nil
}

func removePayPalOperationProofIsolationBlocker(blockers []string) []string {
	result := blockers[:0]
	for _, blocker := range blockers {
		if blocker != "same_user_process_isolation_not_qualified" {
			result = append(result, blocker)
		}
	}
	return result
}

func removePayPalOperationProofLegacyReadBlockers(blockers []string) []string {
	result := blockers[:0]
	for _, blocker := range blockers {
		if blocker != "current_invoice_read_endpoint_receipt_missing_or_invalid" &&
			blocker != "clean_invoice_read_endpoint_probe_required" {
			result = append(result, blocker)
		}
	}
	return result
}

func (q *PayPalSandboxQualification) currentPayPalOperationProofReadReceipt(
	ctx context.Context,
	preflight qualificationPreflight,
) (*paypalFirstPartyInvoiceReadReceipt, error) {
	if q == nil || q.Ledger == nil || preflight.client == nil ||
		preflight.identity.accountFingerprintSHA256 == "" || preflight.identity.AccountType != "BUSINESS" ||
		!preflight.identity.VerifiedAccount || !preflight.scope.InvoiceRead || !preflight.scope.InvoiceManage {
		return nil, ErrPayPalExactInvoiceReadUnavailable
	}
	target := Target{
		Environment: SandboxEnvironment, AccountFingerprintSHA256: preflight.identity.accountFingerprintSHA256,
		CredentialFingerprintSHA256: preflight.client.credentialFingerprintValue(),
	}
	tx, err := q.Ledger.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, ErrPayPalExactInvoiceReadUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireAvailableLedger(ctx, q.Ledger); err != nil {
		return nil, err
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return nil, ErrExecutionReceiptIntegrity
	}
	identity, err := readCurrentPayPalIdentityEvidence(ctx, tx, target.CredentialFingerprintSHA256)
	if err != nil || identity == nil || identity.Reference.ReceiptID != preflight.identity.CheckID ||
		identity.AccountFingerprintSHA256 != target.AccountFingerprintSHA256 || !identity.VerifiedAccount || identity.Environment != SandboxEnvironment {
		return nil, ErrPayPalExactInvoiceReadAction
	}
	scope, err := readCurrentPayPalScopeEvidence(ctx, tx, target.CredentialFingerprintSHA256)
	if err != nil || scope == nil || scope.Reference.ReceiptID != preflight.scope.CheckID ||
		scope.Environment != SandboxEnvironment || !scope.InvoiceRead || !scope.InvoiceManage ||
		scope.AppIDFingerprintSHA256 != preflight.scope.AppIDFingerprintSHA256 {
		return nil, ErrPayPalExactInvoiceReadAction
	}
	dashboard, err := readCurrentPayPalDashboardReview(ctx, tx, target, *identity, *scope)
	if err != nil || dashboard == nil || dashboard.SellerAccountType != "BUSINESS" || !dashboard.InvoicingEnabled ||
		dashboard.AppIDFingerprint != scope.AppIDFingerprintSHA256 {
		return nil, ErrPayPalExactInvoiceReadAction
	}
	readReceipt, err := q.Ledger.readCurrentPayPalFirstPartyInvoiceReadReceipt(ctx, tx, target, dashboard, *identity, *scope)
	if err != nil || readReceipt == nil || !readReceipt.ReadOnly || readReceipt.State != PermissionGranted ||
		readReceipt.HTTPStatus != http.StatusOK || readReceipt.Method != http.MethodGet || readReceipt.Path != payPalExactInvoiceReadPath ||
		readReceipt.Environment != SandboxEnvironment || readReceipt.SellerAccountFingerprint != target.AccountFingerprintSHA256 ||
		readReceipt.CredentialFingerprint != target.CredentialFingerprintSHA256 ||
		readReceipt.AppIDFingerprint != scope.AppIDFingerprintSHA256 {
		return nil, ErrPayPalExactInvoiceReadUnavailable
	}
	now := q.now().UTC()
	identityDeadline, identityValid := freshnessDeadline(identity.CheckedAt, identity.ExpiresAt, payPalOperationProofEvidenceMaxAge)
	scopeDeadline, scopeValid := freshnessDeadline(scope.CheckedAt, scope.ExpiresAt, payPalOperationProofEvidenceMaxAge)
	dashboardDeadline, dashboardValid := freshnessDeadline(dashboard.ReviewedAt, &dashboard.ExpiresAt, payPalOperationProofEvidenceMaxAge)
	readDeadline, readValid := freshnessDeadline(readReceipt.CheckedAt, &readReceipt.ExpiresAt, payPalOperationProofEvidenceMaxAge)
	if !identityValid || !scopeValid || !dashboardValid || !readValid ||
		!now.Before(identityDeadline) || !now.Before(scopeDeadline) || !now.Before(dashboardDeadline) || !now.Before(readDeadline) ||
		identity.CheckedAt.After(now) || scope.CheckedAt.After(now) || dashboard.ReviewedAt.After(now) || readReceipt.CheckedAt.After(now) {
		return nil, ErrPayPalExactInvoiceReadAction
	}
	return readReceipt, nil
}
