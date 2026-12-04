package execution

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

type syntheticDraftAssertionVerifier struct{}

func (syntheticDraftAssertionVerifier) VerifyOwnerAssertion(_ context.Context, challenge string, assertion []byte) ([]byte, error) {
	if challenge == "" || string(assertion) != "synthetic-draft-owner-assertion" {
		return nil, errors.New("synthetic test assertion did not match the issued challenge")
	}
	return []byte("synthetic-test-credential-id"), nil
}

// syntheticDraftOwnerProof mints a real, one-use authority proof through the
// challenge store while substituting only a test verifier. It is test-only and
// cannot be linked into a product binary.
func syntheticDraftOwnerProof(ctx context.Context, ledger *Ledger, operationID string) (authority.VerifiedOwnerAction, error) {
	if ledger == nil || ledger.db == nil || ledger.lock == nil {
		return authority.VerifiedOwnerAction{}, ErrLedgerUnavailable
	}
	tx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		return authority.VerifiedOwnerAction{}, ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	op, err := loadOperation(ctx, tx, operationID)
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	bindings, err := loadCurrentEvidence(ctx, tx, operationID)
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	evidenceSHA, err := hashEvidenceBindings(bindings)
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	if err := tx.Commit(); err != nil {
		return authority.VerifiedOwnerAction{}, ErrLedgerUnavailable
	}
	action := authority.OwnerAction{
		ActionID:  "paypal-draft-approval:" + op.operationID,
		Operation: op.operationType, AccountIdentity: payPalOperationAccountReference(op.accountIdentity),
		PayloadSHA256: op.payloadSHA256, EvidenceSHA256: evidenceSHA,
		PolicyID: op.policyID, PolicyVersion: op.policyVersion,
	}
	store := authority.NewOwnerChallengeStore()
	challenge, err := store.Issue(action, 2*time.Minute)
	if err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	return store.VerifyAndConsume(ctx, challenge.ID, action,
		[]byte("synthetic-draft-owner-assertion"), syntheticDraftAssertionVerifier{})
}

func syntheticDraftApprovalBindingValidator(ctx context.Context, tx *sql.Tx, operation storedOperation) error {
	if tx == nil || operation.operationType != "invoice.draft.create" || operation.environment != "sandbox" ||
		!strings.HasPrefix(operation.accountIdentity, "paypal-sandbox:") {
		return ErrApprovalRejected
	}
	var syntheticOnly int
	if err := tx.QueryRowContext(ctx, `SELECT synthetic_only_confirmed FROM operations WHERE operation_id=?`, operation.operationID).Scan(&syntheticOnly); err != nil || syntheticOnly != 1 {
		return ErrApprovalRejected
	}
	return nil
}
